package main

import (
	"encoding/base64"
	"encoding/json"
	"log"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

// LLMService 是暴露给前端的 LLM 网关入口（Bindings）。
type LLMService struct {
	gw      *llm.Gateway
	plugins *PluginService
	skills  *SkillService
	web     *WebSearchService
}

func (s *LLMService) Chat(req llm.ChatRequest) error {
	// 带图片的对话直接走普通流式路径：视觉模型不需要工具，避免模型误选插件/技能。
	if hasRecentImages(req.Messages) {
		return s.gw.Chat(req)
	}

	var tools []llm.ToolDef
	var execs []llm.ToolExecutor
	seen := map[string]bool{}
	addBridge := func(defs []llm.ToolDef, exec llm.ToolExecutor) {
		if exec == nil || len(defs) == 0 {
			return
		}
		added := false
		for _, def := range defs {
			if seen[def.Name] {
				continue
			}
			seen[def.Name] = true
			tools = append(tools, def)
			added = true
		}
		if added {
			execs = append(execs, exec)
		}
	}
	if s.plugins != nil {
		defs, exec := s.plugins.ToolBridge()
		addBridge(defs, exec)
	}
	if s.skills != nil {
		defs, exec := s.skills.toolBridge()
		addBridge(defs, exec)
	}
	if s.web != nil && needsWebSearch(req.Messages) {
		defs, exec := s.web.toolBridge()
		addBridge(defs, exec)
	}
	if len(tools) == 0 {
		return s.gw.Chat(req)
	}

	exec := func(name string, args json.RawMessage) (string, error) {
		var lastErr error
		for _, fn := range execs {
			out, err := fn(name, args)
			if err == nil {
				return out, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = i18n.E("err.unknownTool", name)
		}
		return "", lastErr
	}
	return s.gw.ChatWithTools(req, tools, exec)
}

// hasRecentImages 判断最近几条消息是否带图片（用于视觉轮次绕过工具调用）。
func hasRecentImages(messages []llm.Message) bool {
	start := len(messages) - 6
	if start < 0 {
		start = 0
	}
	for _, m := range messages[start:] {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

func (s *LLMService) ListModels(providerID string) ([]llm.ModelInfo, error) {
	return s.gw.ListModels(providerID)
}

// ReplyText 取回请求的完整回复：流式事件仅作实时展示，
// 前端在流结束后以此兜底，保证最终文本完整一致。
func (s *LLMService) ReplyText(requestID string) string {
	return s.gw.FinalText(requestID)
}

func (s *LLMService) GetState() llm.GatewayState {
	return s.gw.GetState()
}

func (s *LLMService) SetProvider(id string) error {
	return s.gw.SetProvider(id)
}

func (s *LLMService) SetChannel(kind string) error {
	return s.gw.SetChannel(kind)
}

func (s *LLMService) SetOfflineOnly(b bool) {
	s.gw.SetOfflineOnly(b)
}

func (s *LLMService) SaveProvider(pc settings.ProviderConfig) error {
	return s.gw.SaveProvider(pc)
}

// WindowService 管理桌面窗口行为。
type WindowService struct {
	app                *application.App
	cfg                *settings.Config
	save               func()
	mu                 sync.Mutex
	win                *application.WebviewWindow
	settingsWin        *application.WebviewWindow
	pluginsWin         *application.WebviewWindow
	skillsWin          *application.WebviewWindow
	chatWin            *application.WebviewWindow
	translateWin       *application.WebviewWindow
	paletteWin         *application.WebviewWindow
	pluginPanels       map[string]*application.WebviewWindow
	pluginPages        map[string]*application.WebviewWindow
	pluginSettings     map[string]*application.WebviewWindow
	pluginSettingsBase map[string]string // 插件设置窗标题基底（插件名，数据不译）
	pluginPageDefault  map[string]bool   // 子页面窗使用宿主默认标题的键（语言切换时重写）
	chatGeomTimer      *time.Timer
	paletteHideTimer   *time.Timer // 记录 151：失焦宽限自隐定时器（Wayland 焦点异步）
	pendingTranslate   string
}

func (s *WindowService) panelDefaults() application.WindowsWindow {
	return application.WindowsWindow{
		HiddenOnTaskbar:                   true,
		DisableFramelessWindowDecorations: true,
		WindowDidMoveDebounceMS:           400,
	}
}

// macDefaults macOS 透明背景：Wails darwin 后端忽略 BackgroundType，透明与否仅由
// Mac.Backdrop 决定（默认 Normal 不透明）；且构建须带 private_mac_apis tag——
// WKWebView 无公开透明 API，默认构建 drawsBackground 设置是 no-op→白底。
func (s *WindowService) macDefaults() application.MacWindow {
	return application.MacWindow{Backdrop: application.MacBackdropTransparent}
}

// ensureWindow 懒创建面板窗口（首次打开时才创建 WebView，降低常驻内存）。
func (s *WindowService) ensureWindow(name string) *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	var target **application.WebviewWindow
	var opts application.WebviewWindowOptions

	switch name {
	case "settings":
		target = &s.settingsWin
		opts = application.WebviewWindowOptions{
			Name: "settings", Title: i18n.T("win.settings"),
			Width: 420, Height: 620, Frameless: true, AlwaysOnTop: true,
			DisableResize: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=settings",
		}
	case "plugins":
		target = &s.pluginsWin
		opts = application.WebviewWindowOptions{
			Name: "plugins", Title: i18n.T("win.plugins"),
			Width: 460, Height: 640, MinWidth: 360, MinHeight: 400,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugins",
		}
	case "skills":
		target = &s.skillsWin
		opts = application.WebviewWindowOptions{
			Name: "skills", Title: i18n.T("win.skills"),
			Width: 460, Height: 640, MinWidth: 360, MinHeight: 400,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=skills",
		}
	case "chat":
		target = &s.chatWin
		cw, ch := 860, 680
		settings.RLock()
		if s.cfg.ChatWindow.Width > 0 {
			cw = s.cfg.ChatWindow.Width
		}
		if s.cfg.ChatWindow.Height > 0 {
			ch = s.cfg.ChatWindow.Height
		}
		settings.RUnlock()
		opts = application.WebviewWindowOptions{
			Name: "chat", Title: i18n.T("win.chat"),
			Width: cw, Height: ch, MinWidth: 600, MinHeight: 480,
			Frameless: true, AlwaysOnTop: s.chatTopmost(), DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=chat",
		}
	case "translate":
		target = &s.translateWin
		opts = application.WebviewWindowOptions{
			Name: "translate", Title: i18n.T("win.translate"),
			Width: 440, Height: 480, MinWidth: 320, MinHeight: 300,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=translate",
		}
	case "palette":
		target = &s.paletteWin
		opts = application.WebviewWindowOptions{
			Name: "palette", Title: i18n.T("win.palette"),
			Width: 520, Height: 420,
			Frameless: true, AlwaysOnTop: true, DisableResize: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=palette",
		}
	default:
		return nil
	}

	if *target != nil {
		return *target
	}
	if s.app == nil {
		return nil
	}
	win := s.app.Window.NewWithOptions(opts)
	*target = win
	if name == "palette" {
		// 记录 151：Wayland 焦点异步授予——Show/Focus 后 WebKit 可能先报 focus-out，
		// 旧逻辑立即 Hide→「命令面板闪退」。改 800ms 宽限：期间重新获焦即取消；
		// 宽限到期仍失焦才自隐（X11 焦点即时，行为不变仅多 800ms 延迟）。
		win.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) {
			s.schedulePaletteAutoHide(win)
		})
		win.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
			s.cancelPaletteAutoHide()
		})
	}
	if name == "chat" {
		// 移动/缩放后持久化几何，重启恢复用户调整过的大小与位置。
		win.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { s.persistChatGeom(win) })
		win.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) { s.persistChatGeom(win) })
	}
	return win
}

// persistChatGeom 防抖保存对话窗口几何（拖拽期间事件密集，400ms 静默后落盘一次）。
func (s *WindowService) persistChatGeom(w *application.WebviewWindow) {
	s.mu.Lock()
	if s.chatGeomTimer != nil {
		s.chatGeomTimer.Stop()
	}
	s.chatGeomTimer = time.AfterFunc(400*time.Millisecond, func() {
		x, y := w.Position()
		ww, wh := w.Size()
		settings.Lock()
		s.cfg.ChatWindow = settings.WindowConfig{X: x, Y: y, Width: ww, Height: wh}
		settings.Unlock()
		if s.save != nil {
			s.save()
		}
	})
	s.mu.Unlock()
}

// SetClickThrough 设置主窗口鼠标穿透并持久化（设置页/快捷键/命令面板/托盘共用同一状态）。
func (s *WindowService) SetClickThrough(on bool) {
	settings.Lock()
	s.cfg.UI.ClickThrough = on
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
	if s.win != nil {
		s.win.SetIgnoreMouseEvents(on)
	}
	if s.app != nil {
		s.app.Event.Emit("ui:click-through-changed", on)
		s.app.Event.Emit("config:changed", struct{}{})
	}
}

// chatTopmost 读取对话置顶配置（调用方持 s.mu；锁顺序 服务锁→cfgMu）。
func (s *WindowService) chatTopmost() bool {
	settings.RLock()
	defer settings.RUnlock()
	return s.cfg.UI.ChatAlwaysOnTop
}

// mainUI 读取主窗口置顶与穿透配置（调用方持 s.mu；锁顺序 服务锁→cfgMu）。
func (s *WindowService) mainUI() (topmost bool, clickThrough bool) {
	settings.RLock()
	defer settings.RUnlock()
	return s.cfg.UI.MainAlwaysOnTop, s.cfg.UI.ClickThrough
}

// ApplyUI 按当前配置刷新窗口行为（对话置顶、主窗口置顶与穿透）；保存界面设置后由前端调用。
// 窗口未创建时无需处理——ensureWindow 创建时即读取配置。
func (s *WindowService) ApplyUI() {
	s.mu.Lock()
	win := s.chatWin
	main := s.win
	on := s.chatTopmost()
	mainOn, ct := s.mainUI()
	s.mu.Unlock()
	if win != nil {
		win.SetAlwaysOnTop(on)
	}
	if main != nil {
		main.SetAlwaysOnTop(mainOn)
		main.SetIgnoreMouseEvents(ct)
	}
	if s.app != nil {
		s.app.Event.Emit("ui:click-through-changed", ct)
	}
}

// RefreshTitles 按当前语言重写已创建窗口的标题（语言切换时调用）。
// 插件面板/子页面标题由前端 PluginPanelWindow 经 plugins:changed 按清单双语重解析；
// 插件设置窗基底经 RefreshPluginSettingsTitle 更新；此处仅宿主默认标题的子页面。
func (s *WindowService) RefreshTitles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settingsWin != nil {
		s.settingsWin.SetTitle(i18n.T("win.settings"))
	}
	if s.pluginsWin != nil {
		s.pluginsWin.SetTitle(i18n.T("win.plugins"))
	}
	if s.skillsWin != nil {
		s.skillsWin.SetTitle(i18n.T("win.skills"))
	}
	if s.chatWin != nil {
		s.chatWin.SetTitle(i18n.T("win.chat"))
	}
	if s.translateWin != nil {
		s.translateWin.SetTitle(i18n.T("win.translate"))
	}
	if s.paletteWin != nil {
		s.paletteWin.SetTitle(i18n.T("win.palette"))
	}
	for id, w := range s.pluginSettings {
		if w != nil {
			w.SetTitle(i18n.T("win.pluginSettings", s.pluginSettingsBase[id]))
		}
	}
	for key, w := range s.pluginPages {
		if w != nil && s.pluginPageDefault[key] {
			w.SetTitle(i18n.T("win.pluginPage"))
		}
	}
}

func (s *WindowService) IsClickThrough() bool {
	if s.win == nil {
		return false
	}
	return s.win.IsIgnoreMouseEvents()
}

func (s *WindowService) Hide() {
	if s.win != nil {
		s.win.Hide()
	}
}

func (s *WindowService) Show() {
	if s.win != nil {
		s.win.Show()
	}
}

func (s *WindowService) ToggleVisible() {
	if s.win == nil {
		return
	}
	if s.win.IsVisible() {
		s.win.Hide()
	} else {
		s.win.Show()
	}
}

func (s *WindowService) SetPosition(x, y int) {
	if s.win != nil {
		s.win.SetPosition(x, y)
	}
}

func (s *WindowService) GetPosition() (int, int) {
	if s.win == nil {
		return 0, 0
	}
	return s.win.Position()
}

func (s *WindowService) Center() {
	if s.win != nil {
		s.win.Center()
	}
}

// ShowSettings 打开独立的设置窗口（不影响主窗口/角色位置）。
func (s *WindowService) ShowSettings() {
	w := s.ensureWindow("settings")
	if w == nil {
		return
	}
	w.Show()
	w.Focus()
}

// panelWin 在锁内读取面板窗口指针（ensureWindow 在锁内写入，避免快捷键并发触发时的读写竞态）。
func (s *WindowService) panelWin(name string) *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch name {
	case "settings":
		return s.settingsWin
	case "plugins":
		return s.pluginsWin
	case "skills":
		return s.skillsWin
	case "chat":
		return s.chatWin
	case "translate":
		return s.translateWin
	case "palette":
		return s.paletteWin
	}
	return nil
}

func (s *WindowService) HideSettings() {
	if w := s.panelWin("settings"); w != nil {
		w.Hide()
	}
}

func (s *WindowService) ToggleSettings() {
	if w := s.panelWin("settings"); w != nil && w.IsVisible() {
		w.Hide()
		return
	}
	s.ShowSettings()
}

// ShowPlugins 打开独立的插件管理窗口。
func (s *WindowService) ShowPlugins() {
	w := s.ensureWindow("plugins")
	if w == nil {
		return
	}
	w.Show()
	w.Focus()
}

func (s *WindowService) HidePlugins() {
	if w := s.panelWin("plugins"); w != nil {
		w.Hide()
	}
}

func (s *WindowService) TogglePlugins() {
	if w := s.panelWin("plugins"); w != nil && w.IsVisible() {
		w.Hide()
		return
	}
	s.ShowPlugins()
}

// ShowSkills 打开独立的技能管理窗口。
func (s *WindowService) ShowSkills() {
	w := s.ensureWindow("skills")
	if w == nil {
		return
	}
	w.Show()
	w.Focus()
}

func (s *WindowService) HideSkills() {
	if w := s.panelWin("skills"); w != nil {
		w.Hide()
	}
}

func (s *WindowService) ToggleSkills() {
	if w := s.panelWin("skills"); w != nil && w.IsVisible() {
		w.Hide()
		return
	}
	s.ShowSkills()
}

// ShowChat 打开对话窗口：按设置定位（鼠标位置/上次位置），首次居中。
func (s *WindowService) ShowChat() {
	w := s.ensureWindow("chat")
	if w == nil {
		return
	}
	settings.RLock()
	atCursor := s.cfg.UI.OpenAtCursor
	px, py := s.cfg.ChatWindow.X, s.cfg.ChatWindow.Y
	settings.RUnlock()
	switch {
	case atCursor:
		s.placeNearCursor(w)
	case px != 0 || py != 0:
		w.SetPosition(px, py)
	default:
		w.Center()
	}
	w.Show()
	w.Focus()
	s.emitPanel("chat", true)
}

func (s *WindowService) HideChat() {
	if w := s.panelWin("chat"); w != nil {
		w.Hide()
	}
	s.emitPanel("chat", false)
}

func (s *WindowService) ToggleChat() {
	if w := s.panelWin("chat"); w != nil && w.IsVisible() {
		s.HideChat()
		return
	}
	s.ShowChat()
}

// ShowTranslate 打开翻译窗口（可选定位到鼠标位置）。
func (s *WindowService) ShowTranslate() { s.showPanel(s.ensureWindow("translate"), "translate") }

// RequestTranslate 打开翻译窗口并送入文本（剪贴板翻译 / 命令面板 / 插件屏幕翻译共用）。
// 翻译窗可能尚未完成首次加载而错过事件，故同时留存待取文本，TranslateWindow 挂载时经
// ConsumePendingTranslate 兜底获取。
func (s *WindowService) RequestTranslate(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.mu.Lock()
	s.pendingTranslate = text
	s.mu.Unlock()
	s.ShowTranslate()
	if s.app != nil {
		s.app.Event.Emit("translate:request", map[string]any{"text": text})
	}
}

// ConsumePendingTranslate 取走待翻译文本（一次性），供翻译窗挂载时兜底。
func (s *WindowService) ConsumePendingTranslate() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.pendingTranslate
	s.pendingTranslate = ""
	return t
}

func (s *WindowService) HideTranslate() {
	if w := s.panelWin("translate"); w != nil {
		w.Hide()
	}
	s.emitPanel("translate", false)
}

func (s *WindowService) ToggleTranslate() {
	if w := s.panelWin("translate"); w != nil && w.IsVisible() {
		s.HideTranslate()
		return
	}
	s.ShowTranslate()
}

// ShowPluginPanel 打开/聚焦插件 UI 面板窗口（沙箱 iframe 承载插件页面）。
func (s *WindowService) ShowPluginPanel(p *PluginPanelInfo) {
	if p == nil || s.app == nil {
		return
	}
	s.mu.Lock()
	if s.pluginPanels == nil {
		s.pluginPanels = map[string]*application.WebviewWindow{}
	}
	win := s.pluginPanels[p.PluginID]
	if win == nil {
		win = s.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "plugin-" + p.PluginID, Title: p.Title,
			Width: p.Width, Height: p.Height, MinWidth: 260, MinHeight: 260,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugin-panel&plugin=" + url.QueryEscape(p.PluginID),
		})
		s.pluginPanels[p.PluginID] = win
	}
	s.mu.Unlock()

	win.Show()
	win.Focus()
	s.emitPanel("plugin:"+p.PluginID, true)
}

func (s *WindowService) HidePluginPanel(id string) {
	s.mu.Lock()
	win := s.pluginPanels[id]
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
	s.emitPanel("plugin:"+id, false)
}

// TogglePluginPanel 面板快捷键开关：可见则隐藏，否则打开/聚焦。
func (s *WindowService) TogglePluginPanel(p *PluginPanelInfo) {
	if p == nil || s.app == nil {
		return
	}
	s.mu.Lock()
	win := s.pluginPanels[p.PluginID]
	visible := win != nil && win.IsVisible()
	s.mu.Unlock()
	if visible {
		s.HidePluginPanel(p.PluginID)
		return
	}
	s.ShowPluginPanel(p)
}

// SetPluginPanelTopmost 设置插件面板窗口置顶（面板 UI 的置顶开关，偏好由插件自行持久化）。
func (s *WindowService) SetPluginPanelTopmost(id string, on bool) {
	s.mu.Lock()
	win := s.pluginPanels[id]
	s.mu.Unlock()
	if win != nil {
		win.SetAlwaysOnTop(on)
	}
}

// DebugLog 记录 136：前端链取证入口——宿主 vue→srcdoc iframe 桥各环节落 app.log，
// 与插件 ui 日志（capture-debug.log）对照指认黑屏链断点（白名单曾吞 uiLog 致假阴性）。
func (s *WindowService) DebugLog(msg string) {
	log.Printf("ui-chain %s", msg)
}

// pluginPageKey 插件子页面窗口（编辑/单便签视图等）的唯一键。
func pluginPageKey(pluginID, page, kind, id string) string {
	return pluginID + "|" + page + "|" + kind + "|" + id
}

// PluginPageBounds 全屏子页窗口落位矩形（逻辑像素；open 响应回传插件供截屏坐标换算）。
type PluginPageBounds struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// monRect 主线程查询光标所在显示器的结果包装（InvokeSyncWithResult 单返回值约束）。
type monRect struct {
	x, y, w, h int
	ok         bool
}

// ShowPluginPage 打开插件子页面窗口（与面板同协议沙箱 iframe；同键复用聚焦）。
// width/height 传 0 时用默认 460x600；标题由调用方（面板桥）给出。
// chrome=false 隐藏标题栏/拖角（选区覆盖层等整窗 UI）；fullscreen=true 铺满光标所在
// 显示器（宿主按平台查询落位，Wayland 无法客户端定位时退全屏），返回落位矩形。
func (s *WindowService) ShowPluginPage(pluginID, page, kind, id, title string, width, height int, chrome bool, fullscreen bool) PluginPageBounds {
	bounds := PluginPageBounds{}
	// 记录 134：Wayland 判定不能只看 WAYLAND_DISPLAY（SSH/systemd 拉起可能缺它，GDK 仍探 socket）。
	wayland := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
	log.Printf("ShowPluginPage plugin=%s page=%s fullscreen=%v wayland=%v", pluginID, page, fullscreen, wayland)
	if pluginID == "" || page == "" || s.app == nil {
		return bounds
	}
	if fullscreen {
		// GDK/Win32 查询须主线程（linux cgo）；调用方均在非主线程 goroutine，InvokeSync 安全。
		r := application.InvokeSyncWithResult(func() monRect {
			x, y, w, h, ok := monitorUnderCursor()
			return monRect{x, y, w, h, ok}
		})
		if r.ok && r.w > 0 && r.h > 0 {
			bounds = PluginPageBounds{r.x, r.y, r.w, r.h}
			width, height = r.w, r.h
		}
	}
	if !fullscreen {
		if width <= 0 {
			width = 460
		}
		if height <= 0 {
			height = 600
		}
		if width < 260 {
			width = 260
		}
		if height < 260 {
			height = 260
		}
		if width > 1600 {
			width = 1600
		}
		if height > 1200 {
			height = 1200
		}
	}
	key := pluginPageKey(pluginID, page, kind, id)
	s.mu.Lock()
	if s.pluginPages == nil {
		s.pluginPages = map[string]*application.WebviewWindow{}
	}
	win := s.pluginPages[key]
	if win == nil {
		winTitle := strings.TrimSpace(title)
		if s.pluginPageDefault == nil {
			s.pluginPageDefault = map[string]bool{}
		}
		s.pluginPageDefault[key] = winTitle == ""
		if winTitle == "" {
			winTitle = i18n.T("win.pluginPage")
		}
		pageURL := "/?window=plugin-panel&plugin=" + url.QueryEscape(pluginID) +
			"&page=" + url.QueryEscape(page) + "&kind=" + url.QueryEscape(kind) + "&id=" + url.QueryEscape(id)
		if !chrome {
			pageURL += "&chrome=0"
		}
		opts := application.WebviewWindowOptions{
			Name: "pluginpage-" + pluginID + "-" + page + "-" + kind + "-" + id, Title: winTitle,
			Width: width, Height: height, MinWidth: 260, MinHeight: 260,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            pageURL,
		}
		if fullscreen && wayland {
			// 记录 135：创建期即全屏（StartState 在 setURL/show 前应用）——Show 后再切全屏
			// 会触发 Wayland swapchain 重建（实机 VK_SUBOPTIMAL 整窗黑）；创建期落位无重建。
			opts.StartState = application.WindowStateFullscreen
		}
		if fullscreen && runtime.GOOS == "linux" {
			// 记录 136：实锤黑屏根因＝WebKitGTK 透明底＋Wayland 加速合成整窗黑死
			// （页面 JS 完全不运行：ui 日志零行、Esc 无绑定、busy 卡死）；最小 harness
			// 全红恰因其 webview 默认不透明底，从未复现透明配置。选区覆盖层整幅铺
			// 冻结帧本无需透明→Linux 全屏子页改不透明深底；Windows/Mac 保持透明无回归。
			opts.BackgroundType = application.BackgroundTypeSolid
			opts.BackgroundColour = application.RGBA{Red: 14, Green: 17, Blue: 26, Alpha: 255}
		}
		win = s.app.Window.NewWithOptions(opts)
		s.pluginPages[key] = win
		// 记录 136：黑屏取证链——宿主页 load/show 事件落 app.log，与插件 ui 日志
		// （capture-debug.log）对照判「webview→宿主前端→srcdoc iframe」链断点。
		win.OnWindowEvent(events.Linux.WindowLoadFinished, func(*application.WindowEvent) {
			log.Printf("pluginpage load finished key=%s", key)
		})
		win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
			log.Printf("pluginpage show key=%s", key)
		})
	}
	s.mu.Unlock()
	win.Show()
	win.Focus()
	if fullscreen && bounds.W > 0 {
		// 记录 134：Wayland 合成器禁止客户端定位，退而全屏（创建期 StartState 已落位，
		// 此处对复用窗口兜底）；X11/Windows 按光标显示器矩形 SetPosition。
		if wayland {
			win.Fullscreen()
		} else {
			win.SetPosition(bounds.X, bounds.Y)
		}
	}
	s.emitPanel("plugin:"+key, true)
	return bounds
}

func (s *WindowService) HidePluginPage(pluginID, page, kind, id string) {
	key := pluginPageKey(pluginID, page, kind, id)
	s.mu.Lock()
	win := s.pluginPages[key]
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
	s.emitPanel("plugin:"+key, false)
}

// ClosePluginPage 关闭并销毁插件子页面窗口（下次打开重建，避免编辑表单残留旧状态）。
func (s *WindowService) ClosePluginPage(pluginID, page, kind, id string) {
	key := pluginPageKey(pluginID, page, kind, id)
	s.mu.Lock()
	win := s.pluginPages[key]
	delete(s.pluginPages, key)
	delete(s.pluginPageDefault, key)
	s.mu.Unlock()
	if win != nil {
		win.Close()
		// 记录 146：Wayland beta.34 Close() 仅异步 emit WindowClosing，偶发不真正销毁窗口
		// （recbar 工具栏 AlwaysOnTop 残留挡后续录屏＋页轮询 post close 死循环；实机 18 个
		// WebKitWebProcess 堆积佐证）。Hide 兜底保证立即不可见；Close 异步销毁成功时 Hide 因
		// isDestroyed 早退无副作用。select/edit/pin 等子页同受益。
		win.Hide()
	}
	s.emitPanel("plugin:"+key, false)
}

// SetPluginPageTopmost 设置插件子页面窗口置顶（编辑/视图窗口的置顶开关，不持久化）。
func (s *WindowService) SetPluginPageTopmost(pluginID, page, kind, id string, on bool) {
	key := pluginPageKey(pluginID, page, kind, id)
	s.mu.Lock()
	win := s.pluginPages[key]
	s.mu.Unlock()
	if win != nil {
		win.SetAlwaysOnTop(on)
	}
}

// SetPluginPageSize 设置插件子页面窗口尺寸（拖角调整大小；钳制范围与创建时一致）。
func (s *WindowService) SetPluginPageSize(pluginID, page, kind, id string, width, height int) {
	if width < 260 {
		width = 260
	}
	if height < 260 {
		height = 260
	}
	if width > 1600 {
		width = 1600
	}
	if height > 1200 {
		height = 1200
	}
	key := pluginPageKey(pluginID, page, kind, id)
	s.mu.Lock()
	win := s.pluginPages[key]
	s.mu.Unlock()
	if win != nil {
		win.SetSize(width, height)
	}
}

// ShowPluginSettings 打开单个插件的独立设置窗口（懒创建，每个插件一个）。
func (s *WindowService) ShowPluginSettings(id, title string) {
	if id == "" || s.app == nil {
		return
	}
	s.mu.Lock()
	if s.pluginSettings == nil {
		s.pluginSettings = map[string]*application.WebviewWindow{}
	}
	win := s.pluginSettings[id]
	if win == nil {
		winTitle := strings.TrimSpace(title)
		if winTitle == "" {
			winTitle = id
		}
		if s.pluginSettingsBase == nil {
			s.pluginSettingsBase = map[string]string{}
		}
		s.pluginSettingsBase[id] = winTitle
		win = s.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "plugin-settings-" + id, Title: i18n.T("win.pluginSettings", winTitle),
			Width: 420, Height: 560, MinWidth: 320, MinHeight: 360,
			Frameless: true, AlwaysOnTop: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugin-settings&plugin=" + url.QueryEscape(id),
		})
		s.pluginSettings[id] = win
	}
	s.mu.Unlock()

	win.Show()
	win.Focus()
}

// RefreshPluginSettingsTitle 语言切换时更新已打开插件设置窗的标题基底（插件名双语跟随）。
// 窗口未创建过则不动（下次 ShowPluginSettings 会传入当前语言的名称）。
func (s *WindowService) RefreshPluginSettingsTitle(id, name string) {
	s.mu.Lock()
	w := s.pluginSettings[id]
	if w != nil {
		if s.pluginSettingsBase == nil {
			s.pluginSettingsBase = map[string]string{}
		}
		s.pluginSettingsBase[id] = name
	}
	s.mu.Unlock()
	if w != nil {
		w.SetTitle(i18n.T("win.pluginSettings", name))
	}
}

func (s *WindowService) HidePluginSettings(id string) {
	s.mu.Lock()
	win := s.pluginSettings[id]
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
}

// ShowPalette 打开命令面板（鼠标所在屏幕居中）。
func (s *WindowService) ShowPalette() {
	w := s.ensureWindow("palette")
	if w == nil {
		return
	}
	s.cancelPaletteAutoHide()
	s.centerOnCursorScreen(w)
	w.Show()
	w.Focus()
	// 记录 151：Wayland 下 Show 后立即 Focus 可能早于窗口映射完成而被忽略，
	// 250ms 后补一次（仍可见才补，避免抢回用户已移走的焦点）。
	if runtime.GOOS == "linux" {
		time.AfterFunc(250*time.Millisecond, func() {
			if w.IsVisible() {
				w.Focus()
			}
		})
	}
	s.emitPanel("palette", true)
}

func (s *WindowService) HidePalette() {
	s.cancelPaletteAutoHide()
	if w := s.panelWin("palette"); w != nil {
		w.Hide()
	}
	s.emitPanel("palette", false)
}

// schedulePaletteAutoHide 失焦宽限自隐（记录 151）：800ms 内重新获焦则取消。
// 窗口已隐藏时不再武装（Hide 自身可能触发 focus-out，避免空转）。
func (s *WindowService) schedulePaletteAutoHide(w *application.WebviewWindow) {
	if !w.IsVisible() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paletteHideTimer != nil {
		s.paletteHideTimer.Stop()
	}
	log.Printf("palette lost focus, auto-hide armed (800ms grace)")
	s.paletteHideTimer = time.AfterFunc(800*time.Millisecond, func() {
		s.mu.Lock()
		s.paletteHideTimer = nil
		s.mu.Unlock()
		if w.IsVisible() {
			log.Printf("palette auto-hide (grace expired)")
			w.Hide()
			s.emitPanel("palette", false)
		}
	})
}

func (s *WindowService) cancelPaletteAutoHide() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paletteHideTimer != nil {
		s.paletteHideTimer.Stop()
		s.paletteHideTimer = nil
	}
}

func (s *WindowService) TogglePalette() {
	if w := s.panelWin("palette"); w != nil && w.IsVisible() {
		s.HidePalette()
		return
	}
	s.ShowPalette()
}

// centerOnCursorScreen 让窗口在鼠标所在屏幕居中（略靠上）。
func (s *WindowService) centerOnCursorScreen(w *application.WebviewWindow) {
	cx, cy, ok := platform.CursorPos()
	if !ok || s.app == nil {
		return
	}
	screen := s.app.Screen.ScreenNearestPhysicalPoint(application.Point{X: cx, Y: cy})
	if screen == nil {
		return
	}
	wW, wH := w.Size()
	if wW <= 0 || wH <= 0 {
		return
	}
	wa := screen.WorkArea
	x := wa.X + (wa.Width-wW)/2
	y := wa.Y + (wa.Height-wH)/2 - wH/12
	if y < wa.Y {
		y = wa.Y
	}
	w.SetPosition(x, y)
}

type PanelState struct {
	Name string `json:"name"`
	Open bool   `json:"open"`
}

func (s *WindowService) emitPanel(name string, open bool) {
	if s.app != nil {
		s.app.Event.Emit("ui:panel", PanelState{Name: name, Open: open})
	}
}

func (s *WindowService) showPanel(w *application.WebviewWindow, name string) {
	if w == nil {
		return
	}
	if s.cfg != nil {
		settings.RLock()
		openAtCursor := s.cfg.UI.OpenAtCursor
		settings.RUnlock()
		if openAtCursor {
			s.placeNearCursor(w)
		}
	}
	w.Show()
	w.Focus()
	s.emitPanel(name, true)
}

// placeNearCursor 把窗口移到鼠标附近（以窗口中心对准光标并限制在工作区内）。
func (s *WindowService) placeNearCursor(w *application.WebviewWindow) {
	cx, cy, ok := platform.CursorPos()
	if !ok {
		return
	}
	wW, wH := w.Size()
	if wW <= 0 || wH <= 0 {
		return
	}

	scale := 1.0
	waX, waY, waW, waH := 0, 0, 0, 0
	if sc, err := w.GetScreen(); err == nil && sc != nil {
		if sc.ScaleFactor > 0 {
			scale = float64(sc.ScaleFactor)
		}
		waX, waY, waW, waH = sc.WorkArea.X, sc.WorkArea.Y, sc.WorkArea.Width, sc.WorkArea.Height
	}

	x := int(float64(cx)/scale) - wW/2
	y := int(float64(cy)/scale) - wH/2
	if waW > 0 && waH > 0 {
		if x < waX {
			x = waX
		}
		if y < waY {
			y = waY
		}
		if x+wW > waX+waW {
			x = waX + waW - wW
		}
		if y+wH > waY+waH {
			y = waY + waH - wH
		}
	}
	w.SetPosition(x, y)
}

// VoiceInfo 描述一个已安装的 SAPI 语音。
type VoiceInfo struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// VoiceService 负责 TTS 语音合成（SAPI / OpenAI 兼容 / VOICEVOX），
// 音频以 WAV 事件交给主窗口播放（便于 AnalyserNode 驱动口型）。
type VoiceService struct {
	app          *application.App
	cfg          *settings.Config
	mu           sync.Mutex
	voices       []VoiceInfo
	voicesLoaded bool
}

type processHandle interface {
	Kill() error
	Wait() error
}

// SpeechAudioEvent 合成结果（base64 WAV），主窗口负责播放与口型。
type SpeechAudioEvent struct {
	Base64 string `json:"base64"`
	Mime   string `json:"mime"`
	Volume int    `json:"volume"`
}

// ListVoices 枚举已安装语音（缓存，refresh=true 强制刷新）。
func (v *VoiceService) ListVoices(refresh bool) ([]VoiceInfo, error) {
	v.mu.Lock()
	if v.voicesLoaded && !refresh {
		cached := v.voices
		v.mu.Unlock()
		return cached, nil
	}
	v.mu.Unlock()

	out, err := platform.OutputWithTimeout(listVoicesCmd(), 15*time.Second)
	if err != nil {
		return nil, i18n.E("err.listVoices", err)
	}
	list := parseVoices(out)

	v.mu.Lock()
	v.voices = list
	v.voicesLoaded = true
	v.mu.Unlock()
	return list, nil
}

// Speak 合成语音并通过 voice:audio 事件交给主窗口播放；播放前先发 voice:stop 打断上一条。
func (v *VoiceService) Speak(text string) error {
	if text == "" {
		return nil
	}
	settings.RLock()
	vs := v.cfg.Voice
	settings.RUnlock()
	vs.Normalize()
	log.Printf("[TTS] Speak provider=%s len=%d vol=%d", vs.Provider, len(text), vs.Volume)

	if v.app == nil {
		return i18n.E("err.appNotReady")
	}
	v.app.Event.Emit("voice:stop", struct{}{})

	data, err := v.synthesize(text, vs)
	if err != nil {
		log.Printf("[TTS] provider=%s failed: %v", vs.Provider, err)
		return err
	}
	if len(data) == 0 {
		return i18n.E("err.ttsEmpty")
	}
	log.Printf("[TTS] synthesized %d bytes", len(data))
	v.app.Event.Emit("voice:audio", SpeechAudioEvent{
		Base64: base64.StdEncoding.EncodeToString(data),
		Mime:   "audio/wav",
		Volume: vs.Volume,
	})
	return nil
}

func (v *VoiceService) synthesize(text string, vs settings.VoiceSettings) ([]byte, error) {
	switch vs.Provider {
	case "openai":
		return v.synthOpenAI(text, vs)
	case "voicevox":
		return v.synthVoicevox(text, vs)
	default:
		return v.synthSAPI(text, vs)
	}
}

// synthSAPI 用 System.Speech 把语音写成临时 WAV 文件后读回。
func (v *VoiceService) synthSAPI(text string, vs settings.VoiceSettings) ([]byte, error) {
	f, err := os.CreateTemp("", "vrm-tts-*.wav")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_ = f.Close()
	defer func() { _ = os.Remove(path) }()

	handle, err := startProcess(sapiSynthCmd(path, vs.SAPI.VoiceName, vs.Rate), text)
	if err != nil {
		return nil, i18n.E("err.sapiStart", err)
	}
	// 限时等待，避免 PowerShell/System.Speech 卡死导致 Speak 永久阻塞。
	done := make(chan error, 1)
	go func() { done <- handle.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, i18n.E("err.sapiSynth", err)
		}
	case <-time.After(60 * time.Second):
		_ = handle.Kill()
		return nil, i18n.E("err.sapiTimeout")
	}
	return os.ReadFile(path)
}

func (v *VoiceService) Stop() {
	if v.app != nil {
		v.app.Event.Emit("voice:stop", struct{}{})
	}
}
