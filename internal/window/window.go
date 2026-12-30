package window

import (
	"encoding/base64"
	"fmt"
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
	"nowqsvrmcompanion/settings"
)

// Attach 由 main 装配期注入应用/配置（避免 SetApp 导出方法进 bindings）。
func Attach(s *WindowService, app *application.App, cfg *settings.Config, save func()) {
	s.app = app
	s.cfg = cfg
	s.save = save
}

// SetMainWindow 注入主窗（main 创建窗后调用），并挂接位置/尺寸持久化（记录 177）。
func SetMainWindow(s *WindowService, win *application.WebviewWindow) {
	s.mu.Lock()
	s.win = win
	s.mu.Unlock()
	if win != nil {
		s.watchPanelGeometry("main", win)
	}
}

// MainWindow 返回主窗（仅供 shortcut 域读取鼠标穿透/显示状态，不走 bindings）。
func MainWindow(s *WindowService) *application.WebviewWindow {
	return s.win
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
	pluginSettingsBase map[string]string      // 插件设置窗标题基底（插件名，数据不译）
	pluginPageDefault  map[string]bool        // 子页面窗使用宿主默认标题的键（语言切换时重写）
	geomTimers         map[string]*time.Timer // 记录 177：各窗口几何变更防抖落盘定时器
	closing            bool                   // 记录 177：退出快照后不再接受防抖落盘
	paletteHideTimer   *time.Timer            // 记录 151：失焦宽限自隐定时器（Wayland 焦点异步）
	pendingTranslate   string
}

// panelState 返回宿主内置窗口对应的持久化状态指针（调用方须持 cfg 锁或确认无并发写入）。
func panelState(cfg *settings.Config, name string) *settings.WindowConfig {
	if cfg == nil {
		return nil
	}
	switch name {
	case "main":
		return &cfg.Window
	case "chat":
		return &cfg.ChatWindow
	case "settings":
		return &cfg.Windows.Settings
	case "plugins":
		return &cfg.Windows.Plugins
	case "skills":
		return &cfg.Windows.Skills
	case "translate":
		return &cfg.Windows.Translate
	case "palette":
		return &cfg.Windows.Palette
	}
	return nil
}

func (s *WindowService) readPanelState(name string) settings.WindowConfig {
	settings.RLock()
	defer settings.RUnlock()
	if st := panelState(s.cfg, name); st != nil {
		return *st
	}
	return settings.WindowConfig{}
}

// positionVisibleOnScreens 判断窗口矩形 (x,y,w,h) 是否与某块显示器有足够重叠（至少 120x60 逻辑像素）。
// 空显示器列表（平台尚未缓存）视为可见，保持原行为不做限制。
func positionVisibleOnScreens(x, y, w, h int, screens []*application.Screen) bool {
	if len(screens) == 0 {
		return true
	}
	if w <= 0 {
		w = 320
	}
	if h <= 0 {
		h = 240
	}
	for _, sc := range screens {
		if sc == nil {
			continue
		}
		r := sc.Bounds
		if r.Width <= 0 || r.Height <= 0 {
			r = sc.WorkArea
		}
		if r.Width <= 0 || r.Height <= 0 {
			continue
		}
		overlapX := min(x+w, r.X+r.Width) - max(x, r.X)
		overlapY := min(y+h, r.Y+r.Height) - max(y, r.Y)
		if overlapX >= 120 && overlapY >= 60 {
			return true
		}
	}
	return false
}

// windowPositionVisible 按当前显示器布局校验窗口位置是否仍可见。
func (s *WindowService) windowPositionVisible(x, y, w, h int) bool {
	if s.app == nil || s.app.Screen == nil {
		return true
	}
	return positionVisibleOnScreens(x, y, w, h, s.app.Screen.GetAll())
}

// applyWindowPosition 将已记录的位置写入创建参数（创建期定位避免 Show 前 SetPosition 无效/闪烁）。
// legacyXY 兼容旧配置仅有 x/y 非零才算保存过位置的语义。
// 记录 225：保存位置落在所有显示器之外（Windows 最小化停靠坐标被误存、或副屏已断开）时忽略，
// 让窗口回落到默认居中定位，避免重建后出现在屏幕外表现为「无法打开」。
func (s *WindowService) applyWindowPosition(opts *application.WebviewWindowOptions, st settings.WindowConfig, legacyXY bool) {
	if !(st.Positioned || (legacyXY && (st.X != 0 || st.Y != 0))) {
		return
	}
	if !s.windowPositionVisible(st.X, st.Y, opts.Width, opts.Height) {
		log.Printf("ignore off-screen saved position name=%s x=%d y=%d w=%d h=%d", opts.Name, st.X, st.Y, opts.Width, opts.Height)
		return
	}
	opts.InitialPosition = application.WindowXY
	opts.X = st.X
	opts.Y = st.Y
}

func panelSize(st settings.WindowConfig, width, height int) (int, int) {
	if st.Width > 0 {
		width = st.Width
	}
	if st.Height > 0 {
		height = st.Height
	}
	return width, height
}

func (s *WindowService) persistState(mut func(cfg *settings.Config)) {
	if s.cfg == nil {
		return
	}
	settings.Lock()
	if mut != nil {
		mut(s.cfg)
	}
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
}

// setPanelOpen 记录宿主窗口开启状态（仅在变化时落盘）。
func (s *WindowService) setPanelOpen(name string, open bool) {
	if s.cfg == nil {
		return
	}
	changed := false
	settings.Lock()
	if st := panelState(s.cfg, name); st != nil && st.Open != open {
		st.Open = open
		changed = true
	}
	settings.Unlock()
	if changed && s.save != nil {
		s.save()
	}
}

// stopGeometryTimer 取消指定窗口尚未触发的几何防抖保存。
func (s *WindowService) stopGeometryTimer(key string) {
	s.mu.Lock()
	if t := s.geomTimers[key]; t != nil {
		t.Stop()
		delete(s.geomTimers, key)
	}
	s.mu.Unlock()
}

// scheduleGeometrySave 防抖保存窗口位置/尺寸（拖拽期间事件密集，400ms 静默后落盘一次）。
func (s *WindowService) scheduleGeometrySave(key string, win *application.WebviewWindow, apply func(*settings.Config, int, int, int, int)) {
	if win == nil || apply == nil {
		return
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	if s.geomTimers == nil {
		s.geomTimers = map[string]*time.Timer{}
	}
	if t := s.geomTimers[key]; t != nil {
		t.Stop()
	}
	s.geomTimers[key] = time.AfterFunc(400*time.Millisecond, func() {
		s.mu.Lock()
		closing := s.closing
		delete(s.geomTimers, key)
		s.mu.Unlock()
		if closing {
			return
		}
		s.captureWindowGeometry(win, apply)
	})
	s.mu.Unlock()
}

func (s *WindowService) captureWindowGeometry(win *application.WebviewWindow, apply func(*settings.Config, int, int, int, int)) {
	if win == nil || s.cfg == nil || apply == nil {
		return
	}
	// 记录 225：Windows 最小化时窗口会被系统停到 -32000 附近（高 DPI 换算后约 -21333），
	// 并触发 WM_MOVE/WindowDidMove；若照常落盘，下次重建窗口会落在屏幕外（表现为打不开）。
	if win.IsMinimised() {
		return
	}
	x, y := win.Position()
	ww, wh := win.Size()
	if ww <= 0 || wh <= 0 {
		return
	}
	if !s.windowPositionVisible(x, y, ww, wh) {
		return
	}
	settings.Lock()
	apply(s.cfg, x, y, ww, wh)
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
}

// watchPanelGeometry 为宿主内置窗口挂接移动/缩放持久化（记录 177）。
func (s *WindowService) watchPanelGeometry(name string, win *application.WebviewWindow) {
	key := "panel:" + name
	apply := func(cfg *settings.Config, x, y, ww, wh int) {
		st := panelState(cfg, name)
		if st == nil {
			return
		}
		st.X, st.Y = x, y
		st.Width, st.Height = ww, wh
		st.Positioned = true
	}
	fire := func(*application.WindowEvent) { s.scheduleGeometrySave(key, win, apply) }
	win.OnWindowEvent(events.Common.WindowDidMove, fire)
	win.OnWindowEvent(events.Common.WindowDidResize, fire)
}

func pluginPanelApply(id string) func(*settings.Config, int, int, int, int) {
	return func(cfg *settings.Config, x, y, ww, wh int) {
		st, ok := cfg.Windows.PluginPanels[id]
		if !ok {
			return
		}
		st.X, st.Y, st.Width, st.Height, st.Positioned = x, y, ww, wh, true
		cfg.Windows.PluginPanels[id] = st
	}
}

func pluginPageApply(key string) func(*settings.Config, int, int, int, int) {
	return func(cfg *settings.Config, x, y, ww, wh int) {
		st, ok := cfg.Windows.PluginPages[key]
		if !ok {
			return
		}
		st.X, st.Y, st.Width, st.Height, st.Positioned = x, y, ww, wh, true
		cfg.Windows.PluginPages[key] = st
	}
}

func pluginSettingsApply(id string) func(*settings.Config, int, int, int, int) {
	return func(cfg *settings.Config, x, y, ww, wh int) {
		st, ok := cfg.Windows.PluginSettings[id]
		if !ok {
			return
		}
		st.X, st.Y, st.Width, st.Height, st.Positioned = x, y, ww, wh, true
		cfg.Windows.PluginSettings[id] = st
	}
}

func boolPtr(v bool) *bool { return &v }

func (s *WindowService) panelDefaults() application.WindowsWindow {
	// 记录 207：除主窗外，设置/插件/技能/对话/翻译/命令面板与插件窗口都在任务栏显示，
	// 便于用户切换与管理；主窗作为桌面宠物仍由 main.go 的 HiddenOnTaskbar 隐藏。
	return application.WindowsWindow{
		HiddenOnTaskbar:                   false,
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
// 记录 177：创建时按持久化状态恢复尺寸与位置；隐藏窗口下次打开同样落在上次位置。
func (s *WindowService) ensureWindow(name string) *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := s.readPanelState(name)
	if st.Positioned && !s.windowPositionVisible(st.X, st.Y, st.Width, st.Height) {
		// 记录 225：已落盘的屏幕外坐标（如最小化停靠坐标）直接作废，位置与尺寸回落默认值。
		log.Printf("ignore off-screen saved geometry panel=%s x=%d y=%d w=%d h=%d", name, st.X, st.Y, st.Width, st.Height)
		st = settings.WindowConfig{}
	}
	var target **application.WebviewWindow
	var opts application.WebviewWindowOptions

	switch name {
	case "settings":
		target = &s.settingsWin
		w, h := panelSize(st, 420, 620)
		opts = application.WebviewWindowOptions{
			Name: "settings", Title: i18n.T("win.settings"),
			Width: w, Height: h, Frameless: true, AlwaysOnTop: false,
			DisableResize: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=settings",
		}
	case "plugins":
		target = &s.pluginsWin
		w, h := panelSize(st, 720, 660)
		opts = application.WebviewWindowOptions{
			Name: "plugins", Title: i18n.T("win.plugins"),
			Width: w, Height: h, MinWidth: 480, MinHeight: 420,
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugins",
		}
	case "skills":
		target = &s.skillsWin
		w, h := panelSize(st, 460, 640)
		opts = application.WebviewWindowOptions{
			Name: "skills", Title: i18n.T("win.skills"),
			Width: w, Height: h, MinWidth: 360, MinHeight: 400,
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=skills",
		}
	case "chat":
		target = &s.chatWin
		w, h := panelSize(st, 860, 680)
		opts = application.WebviewWindowOptions{
			Name: "chat", Title: i18n.T("win.chat"),
			Width: w, Height: h, MinWidth: 600, MinHeight: 480,
			Frameless: true, AlwaysOnTop: s.chatTopmost(), DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=chat",
		}
	case "translate":
		target = &s.translateWin
		w, h := panelSize(st, 440, 480)
		opts = application.WebviewWindowOptions{
			Name: "translate", Title: i18n.T("win.translate"),
			Width: w, Height: h, MinWidth: 320, MinHeight: 300,
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=translate",
		}
	case "palette":
		target = &s.paletteWin
		w, h := panelSize(st, 520, 420)
		opts = application.WebviewWindowOptions{
			Name: "palette", Title: i18n.T("win.palette"),
			Width: w, Height: h,
			Frameless: true, AlwaysOnTop: false, DisableResize: true, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=palette",
		}
	default:
		return nil
	}
	s.applyWindowPosition(&opts, st, name == "chat")

	if *target != nil {
		return *target
	}
	if s.app == nil {
		return nil
	}
	win := s.app.Window.NewWithOptions(opts)
	// 记录 213：macOS 面板窗口需与主窗一样强制 WKWebView/NSWindow 透明，
	// 否则 10px 外边距与圆角外露出的 WebView 底是黑色矩形（设置等弹窗黑框）。
	platform.HookMacTransparency(win, "panel:"+name)
	*target = win
	s.watchPanelGeometry(name, win)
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
	return win
}

// SetClickThrough 设置主窗口鼠标穿透并持久化（设置页/快捷键/命令面板/托盘共用同一状态）。
func (s *WindowService) SetClickThrough(on bool) {
	settings.Lock()
	s.cfg.UI.ClickThrough = on
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
	platform.SetMainClickThrough(on)
	if s.win != nil {
		s.win.SetIgnoreMouseEvents(on)
	}
	if runtime.GOOS == "linux" && s.app != nil {
		application.InvokeSync(platform.RefreshMainHitRegion)
	}
	if s.app != nil {
		s.app.Event.Emit("ui:click-through-changed", on)
		s.app.Event.Emit("config:changed", struct{}{})
	}
}

// SetMainHitMask 接收主窗口交互掩码（base64 位图，行优先低位优先，1=可接收鼠标）。
// 记录 191：前端按模型轮廓与可见控件生成，宿主据此让透明区域鼠标穿透。
func (s *WindowService) SetMainHitMask(cols, rows int, data string) error {
	if s.win == nil {
		return fmt.Errorf("main window not ready")
	}
	if cols <= 0 || rows <= 0 || cols > 512 || rows > 512 {
		return fmt.Errorf("invalid hit mask size %dx%d", cols, rows)
	}
	want := (cols*rows + 7) / 8
	bits, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return fmt.Errorf("invalid hit mask encoding: %w", err)
	}
	if len(bits) != want {
		return fmt.Errorf("invalid hit mask length %d, want %d", len(bits), want)
	}
	platform.SetMainHitMask(cols, rows, bits)
	if runtime.GOOS == "linux" && s.app != nil {
		application.InvokeSync(platform.RefreshMainHitRegion)
	}
	return nil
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
	platform.SetMainClickThrough(ct)
	if main != nil {
		main.SetAlwaysOnTop(mainOn)
		main.SetIgnoreMouseEvents(ct)
	}
	if runtime.GOOS == "linux" && s.app != nil {
		application.InvokeSync(platform.RefreshMainHitRegion)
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

// IsClickThrough 返回手动整窗穿透配置（而非瞬时的透明区域自动穿透样式）。
func (s *WindowService) IsClickThrough() bool {
	settings.RLock()
	defer settings.RUnlock()
	return s.cfg != nil && s.cfg.UI.ClickThrough
}

func (s *WindowService) Hide() {
	if s.win != nil {
		s.win.Hide()
	}
	s.setPanelOpen("main", false)
}

func (s *WindowService) Show() {
	if s.win != nil {
		s.win.Show()
	}
	s.setPanelOpen("main", true)
}

func (s *WindowService) ToggleVisible() {
	if s.win == nil {
		return
	}
	if s.win.IsVisible() {
		s.Hide()
	} else {
		s.Show()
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
	s.setPanelOpen("settings", true)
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
	s.setPanelOpen("settings", false)
}

func (s *WindowService) ToggleSettings() {
	if w := s.panelWin("settings"); w != nil && w.IsVisible() {
		s.HideSettings()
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
	s.setPanelOpen("plugins", true)
}

func (s *WindowService) HidePlugins() {
	if w := s.panelWin("plugins"); w != nil {
		w.Hide()
	}
	s.setPanelOpen("plugins", false)
}

func (s *WindowService) TogglePlugins() {
	if w := s.panelWin("plugins"); w != nil && w.IsVisible() {
		s.HidePlugins()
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
	s.setPanelOpen("skills", true)
}

func (s *WindowService) HideSkills() {
	if w := s.panelWin("skills"); w != nil {
		w.Hide()
	}
	s.setPanelOpen("skills", false)
}

func (s *WindowService) ToggleSkills() {
	if w := s.panelWin("skills"); w != nil && w.IsVisible() {
		s.HideSkills()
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
	chatSt := s.cfg.ChatWindow
	settings.RUnlock()
	switch {
	case atCursor:
		s.placeNearCursor(w)
	case chatSt.Positioned || chatSt.X != 0 || chatSt.Y != 0:
		w.SetPosition(chatSt.X, chatSt.Y)
	default:
		w.Center()
	}
	w.Show()
	w.Focus()
	s.setPanelOpen("chat", true)
	s.emitPanel("chat", true)
}

func (s *WindowService) HideChat() {
	if w := s.panelWin("chat"); w != nil {
		w.Hide()
	}
	s.setPanelOpen("chat", false)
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
	s.setPanelOpen("translate", false)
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
// 参数用基础类型，避免 window 包反向依赖 plugin 包（plugin→window 单向）。
func (s *WindowService) ShowPluginPanel(pluginID, title string, width, height int) {
	s.showPluginPanel(pluginID, title, width, height, true)
}

func (s *WindowService) showPluginPanel(pluginID, title string, width, height int, focus bool) {
	if pluginID == "" || s.app == nil {
		return
	}
	settings.RLock()
	st := settings.PluginWindowState{}
	if s.cfg != nil {
		if saved, ok := s.cfg.Windows.PluginPanels[pluginID]; ok {
			st = saved
		}
	}
	settings.RUnlock()
	if st.Positioned && !s.windowPositionVisible(st.X, st.Y, st.Width, st.Height) {
		// 记录 225：屏幕外保存坐标（Windows 最小化停靠）作废，回落默认位置与尺寸。
		log.Printf("ignore off-screen saved geometry plugin-panel=%s x=%d y=%d w=%d h=%d", pluginID, st.X, st.Y, st.Width, st.Height)
		st = settings.PluginWindowState{}
	}
	if st.Width > 0 {
		width = st.Width
	}
	if st.Height > 0 {
		height = st.Height
	}
	if width < 260 {
		width = 420
	}
	if height < 260 {
		height = 520
	}
	if strings.TrimSpace(title) == "" {
		title = st.Title
	}
	if strings.TrimSpace(title) == "" {
		title = pluginID
	}
	s.mu.Lock()
	if s.pluginPanels == nil {
		s.pluginPanels = map[string]*application.WebviewWindow{}
	}
	win := s.pluginPanels[pluginID]
	if win == nil {
		opts := application.WebviewWindowOptions{
			Name: "plugin-" + pluginID, Title: title,
			Width: width, Height: height, MinWidth: 260, MinHeight: 260,
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugin-panel&plugin=" + url.QueryEscape(pluginID),
		}
		s.applyWindowPosition(&opts, st.WindowConfig, false)
		win = s.app.Window.NewWithOptions(opts)
		platform.HookMacTransparency(win, "plugin-panel:"+pluginID)
		s.pluginPanels[pluginID] = win
		key := "plugin-panel:" + pluginID
		apply := pluginPanelApply(pluginID)
		fire := func(*application.WindowEvent) { s.scheduleGeometrySave(key, win, apply) }
		win.OnWindowEvent(events.Common.WindowDidMove, fire)
		win.OnWindowEvent(events.Common.WindowDidResize, fire)
	}
	s.mu.Unlock()

	win.Show()
	if focus {
		win.Focus()
	}
	s.persistState(func(cfg *settings.Config) {
		if cfg.Windows.PluginPanels == nil {
			cfg.Windows.PluginPanels = map[string]settings.PluginWindowState{}
		}
		cur := cfg.Windows.PluginPanels[pluginID]
		cur.PluginID = pluginID
		if strings.TrimSpace(title) != "" {
			cur.Title = title
		}
		cur.Width = width
		cur.Height = height
		cur.Open = true
		cfg.Windows.PluginPanels[pluginID] = cur
	})
	s.emitPanel("plugin:"+pluginID, true)
}

func (s *WindowService) HidePluginPanel(id string) {
	s.mu.Lock()
	win := s.pluginPanels[id]
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginPanels[id]; ok {
			st.Open = false
			cfg.Windows.PluginPanels[id] = st
		}
	})
	s.emitPanel("plugin:"+id, false)
}

// TogglePluginPanel 面板快捷键开关：可见则隐藏，否则打开/聚焦。
func (s *WindowService) TogglePluginPanel(pluginID, title string, width, height int) {
	if pluginID == "" || s.app == nil {
		return
	}
	s.mu.Lock()
	win := s.pluginPanels[pluginID]
	visible := win != nil && win.IsVisible()
	s.mu.Unlock()
	if visible {
		s.HidePluginPanel(pluginID)
		return
	}
	s.ShowPluginPanel(pluginID, title, width, height)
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
	return s.showPluginPage(pluginID, page, kind, id, title, width, height, chrome, fullscreen, false)
}

func (s *WindowService) showPluginPage(pluginID, page, kind, id, title string, width, height int, chrome bool, fullscreen bool, restore bool) PluginPageBounds {
	bounds := PluginPageBounds{}
	// 记录 134：Wayland 判定不能只看 WAYLAND_DISPLAY（SSH/systemd 拉起可能缺它，GDK 仍探 socket）。
	wayland := os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
	log.Printf("ShowPluginPage plugin=%s page=%s fullscreen=%v wayland=%v restore=%v", pluginID, page, fullscreen, wayland, restore)
	if pluginID == "" || page == "" || s.app == nil {
		return bounds
	}
	key := pluginPageKey(pluginID, page, kind, id)
	settings.RLock()
	st := settings.PluginWindowState{}
	hasState := false
	if s.cfg != nil {
		st, hasState = s.cfg.Windows.PluginPages[key]
	}
	settings.RUnlock()
	if hasState && st.Positioned && !s.windowPositionVisible(st.X, st.Y, st.Width, st.Height) {
		// 记录 225：屏幕外保存坐标（Windows 最小化停靠）作废，回落默认位置与尺寸。
		log.Printf("ignore off-screen saved geometry plugin-page=%s x=%d y=%d w=%d h=%d", key, st.X, st.Y, st.Width, st.Height)
		st = settings.PluginWindowState{}
		hasState = false
	}
	if hasState {
		if restore && st.Chrome != nil {
			chrome = *st.Chrome
		}
		if st.Width > 0 {
			width = st.Width
		}
		if st.Height > 0 {
			height = st.Height
		}
	}
	if fullscreen {
		if restore && hasState && st.Positioned && width > 0 && height > 0 {
			bounds = PluginPageBounds{X: st.X, Y: st.Y, W: width, H: height}
		} else {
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
	key = pluginPageKey(pluginID, page, kind, id)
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
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            pageURL,
		}
		s.applyWindowPosition(&opts, st.WindowConfig, false)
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
		platform.HookMacTransparency(win, "plugin-page:"+key)
		s.pluginPages[key] = win
		// 记录 136：黑屏取证链——宿主页 load/show 事件落 app.log，与插件 ui 日志
		// （capture-debug.log）对照判「webview→宿主前端→srcdoc iframe」链断点。
		win.OnWindowEvent(events.Linux.WindowLoadFinished, func(*application.WindowEvent) {
			log.Printf("pluginpage load finished key=%s", key)
		})
		win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
			log.Printf("pluginpage show key=%s", key)
		})
		geomTimerKey := "plugin-page:" + key
		apply := pluginPageApply(key)
		fire := func(*application.WindowEvent) { s.scheduleGeometrySave(geomTimerKey, win, apply) }
		win.OnWindowEvent(events.Common.WindowDidMove, fire)
		win.OnWindowEvent(events.Common.WindowDidResize, fire)
	}
	s.mu.Unlock()
	win.Show()
	if !restore {
		win.Focus()
	}
	if fullscreen && bounds.W > 0 {
		// 记录 134：Wayland 合成器禁止客户端定位，退而全屏（创建期 StartState 已落位，
		// 此处对复用窗口兜底）；X11/Windows 按光标显示器矩形 SetPosition。
		if wayland {
			win.Fullscreen()
		} else {
			win.SetPosition(bounds.X, bounds.Y)
		}
	}
	s.persistState(func(cfg *settings.Config) {
		if cfg.Windows.PluginPages == nil {
			cfg.Windows.PluginPages = map[string]settings.PluginWindowState{}
		}
		cur := cfg.Windows.PluginPages[key]
		cur.PluginID = pluginID
		cur.Page = page
		cur.Kind = kind
		cur.ID = id
		cur.Title = strings.TrimSpace(title)
		cur.Chrome = boolPtr(chrome)
		cur.Fullscreen = fullscreen
		cur.Width = width
		cur.Height = height
		cur.Open = true
		cfg.Windows.PluginPages[key] = cur
	})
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
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginPages[key]; ok {
			st.Open = false
			cfg.Windows.PluginPages[key] = st
		}
	})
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
	s.stopGeometryTimer("plugin-page:" + key)
	if win != nil {
		win.Close()
		// 记录 146：Wayland beta.34 Close() 仅异步 emit WindowClosing，偶发不真正销毁窗口
		// （recbar 工具栏 AlwaysOnTop 残留挡后续录屏＋页轮询 post close 死循环；实机 18 个
		// WebKitWebProcess 堆积佐证）。Hide 兜底保证立即不可见；Close 异步销毁成功时 Hide 因
		// isDestroyed 早退无副作用。select/edit/pin 等子页同受益。
		win.Hide()
	}
	// 保留几何与元数据（Open=false 不自动恢复），下次同键打开仍落在上次位置。
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginPages[key]; ok {
			st.Open = false
			cfg.Windows.PluginPages[key] = st
		}
	})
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
	s.showPluginSettings(id, title, true)
}

// TogglePluginSettings 设置窗口开关：可见则隐藏，否则打开/聚焦。
func (s *WindowService) TogglePluginSettings(id, title string) {
	if id == "" || s.app == nil {
		return
	}
	s.mu.Lock()
	win := s.pluginSettings[id]
	visible := win != nil && win.IsVisible()
	s.mu.Unlock()
	if visible {
		s.HidePluginSettings(id)
		return
	}
	s.ShowPluginSettings(id, title)
}

func (s *WindowService) showPluginSettings(id, title string, focus bool) {
	if id == "" || s.app == nil {
		return
	}
	settings.RLock()
	st := settings.PluginWindowState{}
	if s.cfg != nil {
		if saved, ok := s.cfg.Windows.PluginSettings[id]; ok {
			st = saved
		}
	}
	settings.RUnlock()
	if st.Positioned && !s.windowPositionVisible(st.X, st.Y, st.Width, st.Height) {
		// 记录 225：屏幕外保存坐标（Windows 最小化停靠）作废，回落默认位置与尺寸。
		log.Printf("ignore off-screen saved geometry plugin-settings=%s x=%d y=%d w=%d h=%d", id, st.X, st.Y, st.Width, st.Height)
		st = settings.PluginWindowState{}
	}
	width, height := panelSize(st.WindowConfig, 420, 560)
	winTitle := strings.TrimSpace(title)
	if winTitle == "" {
		winTitle = strings.TrimSpace(st.Title)
	}
	if winTitle == "" {
		winTitle = id
	}
	s.mu.Lock()
	if s.pluginSettings == nil {
		s.pluginSettings = map[string]*application.WebviewWindow{}
	}
	win := s.pluginSettings[id]
	if win == nil {
		if s.pluginSettingsBase == nil {
			s.pluginSettingsBase = map[string]string{}
		}
		s.pluginSettingsBase[id] = winTitle
		opts := application.WebviewWindowOptions{
			Name: "plugin-settings-" + id, Title: i18n.T("win.pluginSettings", winTitle),
			Width: width, Height: height, MinWidth: 320, MinHeight: 360,
			Frameless: true, AlwaysOnTop: false, DefaultContextMenuDisabled: true, Hidden: true,
			BackgroundType: application.BackgroundTypeTransparent,
			Windows:        s.panelDefaults(),
			Mac:            s.macDefaults(),
			URL:            "/?window=plugin-settings&plugin=" + url.QueryEscape(id),
		}
		s.applyWindowPosition(&opts, st.WindowConfig, false)
		win = s.app.Window.NewWithOptions(opts)
		platform.HookMacTransparency(win, "plugin-settings:"+id)
		s.pluginSettings[id] = win
		key := "plugin-settings:" + id
		apply := pluginSettingsApply(id)
		fire := func(*application.WindowEvent) { s.scheduleGeometrySave(key, win, apply) }
		win.OnWindowEvent(events.Common.WindowDidMove, fire)
		win.OnWindowEvent(events.Common.WindowDidResize, fire)
	}
	s.mu.Unlock()

	win.Show()
	if focus {
		win.Focus()
	}
	s.persistState(func(cfg *settings.Config) {
		if cfg.Windows.PluginSettings == nil {
			cfg.Windows.PluginSettings = map[string]settings.PluginWindowState{}
		}
		cur := cfg.Windows.PluginSettings[id]
		cur.PluginID = id
		cur.Title = winTitle
		cur.Width = width
		cur.Height = height
		cur.Open = true
		cfg.Windows.PluginSettings[id] = cur
	})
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
		s.persistState(func(cfg *settings.Config) {
			if st, ok := cfg.Windows.PluginSettings[id]; ok {
				st.Title = name
				cfg.Windows.PluginSettings[id] = st
			}
		})
	}
}

func (s *WindowService) HidePluginSettings(id string) {
	s.mu.Lock()
	win := s.pluginSettings[id]
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginSettings[id]; ok {
			st.Open = false
			cfg.Windows.PluginSettings[id] = st
		}
	})
}

// closePluginPages 关闭并销毁某插件的全部子页面窗口（更新/卸载时旧版编辑状态不可复用）。
func (s *WindowService) closePluginPages(pluginID string) {
	prefix := pluginID + "|"
	type pageWin struct {
		key string
		win *application.WebviewWindow
	}
	var list []pageWin
	s.mu.Lock()
	for key, w := range s.pluginPages {
		if strings.HasPrefix(key, prefix) {
			list = append(list, pageWin{key, w})
			delete(s.pluginPages, key)
			delete(s.pluginPageDefault, key)
		}
	}
	s.mu.Unlock()
	for _, pw := range list {
		s.stopGeometryTimer("plugin-page:" + pw.key)
		if pw.win != nil {
			pw.win.Close()
			pw.win.Hide()
		}
		key := pw.key
		s.persistState(func(cfg *settings.Config) {
			if st, ok := cfg.Windows.PluginPages[key]; ok {
				st.Open = false
				cfg.Windows.PluginPages[key] = st
			}
		})
		s.emitPanel("plugin:"+key, false)
	}
}

// NotifyPluginUpdated 插件安装/更新后联动已打开的插件窗口（由 plugin 包经接口调用，不持 plugin 锁）：
// 子页面窗口（可能携带旧版编辑状态）全部关闭销毁；面板与设置窗保留，由前端收到
// plugins:changed 载荷后自行重载内容；新版本不再声明面板时关闭面板窗口；标题按新清单刷新。
func (s *WindowService) NotifyPluginUpdated(id, title string, hasPanel bool) {
	if id == "" {
		return
	}
	s.closePluginPages(id)
	s.mu.Lock()
	panelWin := s.pluginPanels[id]
	settingsWin := s.pluginSettings[id]
	if title != "" {
		if s.pluginSettingsBase == nil {
			s.pluginSettingsBase = map[string]string{}
		}
		s.pluginSettingsBase[id] = title
	}
	if !hasPanel && panelWin != nil {
		delete(s.pluginPanels, id)
	}
	s.mu.Unlock()
	if !hasPanel && panelWin != nil {
		s.stopGeometryTimer("plugin-panel:" + id)
		panelWin.Close()
		panelWin.Hide()
		s.emitPanel("plugin:"+id, false)
	}
	if settingsWin != nil && title != "" {
		settingsWin.SetTitle(i18n.T("win.pluginSettings", title))
	}
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginPanels[id]; ok {
			if title != "" {
				st.Title = title
			}
			if !hasPanel {
				st.Open = false
			}
			cfg.Windows.PluginPanels[id] = st
		}
		if st, ok := cfg.Windows.PluginSettings[id]; ok {
			if title != "" {
				st.Title = title
			}
			cfg.Windows.PluginSettings[id] = st
		}
	})
}

// NotifyPluginRemoved 插件卸载后销毁其面板、全部子页面与设置窗口，并持久化 Open=false
// （保留几何位置便于重装后回到原处）。
func (s *WindowService) NotifyPluginRemoved(id string) {
	if id == "" {
		return
	}
	s.closePluginPages(id)
	s.mu.Lock()
	panelWin := s.pluginPanels[id]
	delete(s.pluginPanels, id)
	settingsWin := s.pluginSettings[id]
	delete(s.pluginSettings, id)
	delete(s.pluginSettingsBase, id)
	s.mu.Unlock()
	if panelWin != nil {
		s.stopGeometryTimer("plugin-panel:" + id)
		panelWin.Close()
		panelWin.Hide()
		s.emitPanel("plugin:"+id, false)
	}
	if settingsWin != nil {
		s.stopGeometryTimer("plugin-settings:" + id)
		settingsWin.Close()
		settingsWin.Hide()
	}
	s.persistState(func(cfg *settings.Config) {
		if st, ok := cfg.Windows.PluginPanels[id]; ok {
			st.Open = false
			cfg.Windows.PluginPanels[id] = st
		}
		if st, ok := cfg.Windows.PluginSettings[id]; ok {
			st.Open = false
			cfg.Windows.PluginSettings[id] = st
		}
	})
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
	s.setPanelOpen("palette", true)
	s.emitPanel("palette", true)
}

func (s *WindowService) HidePalette() {
	s.cancelPaletteAutoHide()
	if w := s.panelWin("palette"); w != nil {
		w.Hide()
	}
	s.setPanelOpen("palette", false)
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
			s.setPanelOpen("palette", false)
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
	s.setPanelOpen(name, true)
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

// winSnapshot 退出快照时读取到的单个窗口几何与可见性。
type winSnapshot struct {
	x, y, w, h int
	visible    bool
	ok         bool
}

func readWinSnapshot(win *application.WebviewWindow) winSnapshot {
	if win == nil {
		return winSnapshot{}
	}
	visible := win.IsVisible()
	// 记录 225：最小化窗口读到的是系统停靠坐标（屏幕外），只保留开启状态，几何沿用上次有效记录。
	if win.IsMinimised() {
		return winSnapshot{visible: visible}
	}
	x, y := win.Position()
	w, h := win.Size()
	if w <= 0 || h <= 0 {
		return winSnapshot{visible: visible}
	}
	return winSnapshot{x: x, y: y, w: w, h: h, visible: visible, ok: true}
}

// applyWinSnapshot 将快照写入持久化状态。未显示窗口读不到真实坐标时保留已有记录。
func applyWinSnapshot(st *settings.WindowConfig, g winSnapshot) {
	if st == nil {
		return
	}
	st.Open = g.visible
	if !g.ok {
		return
	}
	if !g.visible && g.x == 0 && g.y == 0 && (!st.Positioned || st.X != 0 || st.Y != 0) {
		return
	}
	st.X, st.Y = g.x, g.y
	st.Width, st.Height = g.w, g.h
	st.Positioned = true
}

// Snapshot 退出前刷新所有已创建窗口的位置、尺寸与开启状态并落盘（记录 177）。
// 由 app.OnShutdown 在主线程调用，早于窗口销毁。
func (s *WindowService) Snapshot() {
	if s.cfg == nil {
		return
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.closing = true
	for k, t := range s.geomTimers {
		if t != nil {
			t.Stop()
		}
		delete(s.geomTimers, k)
	}
	if s.paletteHideTimer != nil {
		s.paletteHideTimer.Stop()
		s.paletteHideTimer = nil
	}
	mainWin := s.win
	panels := map[string]*application.WebviewWindow{
		"settings":  s.settingsWin,
		"plugins":   s.pluginsWin,
		"skills":    s.skillsWin,
		"chat":      s.chatWin,
		"translate": s.translateWin,
		"palette":   s.paletteWin,
	}
	pluginPanels := make(map[string]*application.WebviewWindow, len(s.pluginPanels))
	for id, w := range s.pluginPanels {
		pluginPanels[id] = w
	}
	pluginPages := make(map[string]*application.WebviewWindow, len(s.pluginPages))
	for key, w := range s.pluginPages {
		pluginPages[key] = w
	}
	pluginSettings := make(map[string]*application.WebviewWindow, len(s.pluginSettings))
	for id, w := range s.pluginSettings {
		pluginSettings[id] = w
	}
	s.mu.Unlock()

	mainSnap := readWinSnapshot(mainWin)
	panelSnaps := make(map[string]winSnapshot, len(panels))
	for name, w := range panels {
		if w != nil {
			panelSnaps[name] = readWinSnapshot(w)
		}
	}
	pluginPanelSnaps := make(map[string]winSnapshot, len(pluginPanels))
	for id, w := range pluginPanels {
		if w != nil {
			pluginPanelSnaps[id] = readWinSnapshot(w)
		}
	}
	pluginPageSnaps := make(map[string]winSnapshot, len(pluginPages))
	for key, w := range pluginPages {
		if w != nil {
			pluginPageSnaps[key] = readWinSnapshot(w)
		}
	}
	pluginSettingSnaps := make(map[string]winSnapshot, len(pluginSettings))
	for id, w := range pluginSettings {
		if w != nil {
			pluginSettingSnaps[id] = readWinSnapshot(w)
		}
	}

	settings.Lock()
	if mainWin != nil {
		applyWinSnapshot(&s.cfg.Window, mainSnap)
	}
	for name, snap := range panelSnaps {
		applyWinSnapshot(panelState(s.cfg, name), snap)
	}
	for id, snap := range pluginPanelSnaps {
		if st, ok := s.cfg.Windows.PluginPanels[id]; ok {
			applyWinSnapshot(&st.WindowConfig, snap)
			s.cfg.Windows.PluginPanels[id] = st
		}
	}
	for key, snap := range pluginPageSnaps {
		if st, ok := s.cfg.Windows.PluginPages[key]; ok {
			applyWinSnapshot(&st.WindowConfig, snap)
			s.cfg.Windows.PluginPages[key] = st
		}
	}
	for id, snap := range pluginSettingSnaps {
		if st, ok := s.cfg.Windows.PluginSettings[id]; ok {
			applyWinSnapshot(&st.WindowConfig, snap)
			s.cfg.Windows.PluginSettings[id] = st
		}
	}
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
	log.Printf("window snapshot saved mainVisible=%v panels=%d pluginPanels=%d pluginPages=%d pluginSettings=%d",
		mainSnap.visible, len(panelSnaps), len(pluginPanelSnaps), len(pluginPageSnaps), len(pluginSettingSnaps))
}

// RestoreWindows 启动后按上次退出状态恢复各面板与插件窗口（记录 177）。
// 恢复时按保存的位置/尺寸落位，不应用 openAtCursor/中心定位等临时定位策略。
func (s *WindowService) RestoreWindows() {
	if s.cfg == nil || s.app == nil {
		return
	}
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return
	}

	type panelSpec struct {
		name string
		open bool
		emit bool
	}
	settings.RLock()
	specs := []panelSpec{
		{"settings", s.cfg.Windows.Settings.Open, false},
		{"plugins", s.cfg.Windows.Plugins.Open, false},
		{"skills", s.cfg.Windows.Skills.Open, false},
		{"chat", s.cfg.ChatWindow.Open, true},
		{"translate", s.cfg.Windows.Translate.Open, true},
		{"palette", s.cfg.Windows.Palette.Open, true},
	}
	type pluginPanelSpec struct {
		id, title     string
		width, height int
	}
	var panelList []pluginPanelSpec
	for id, st := range s.cfg.Windows.PluginPanels {
		if st.Open {
			panelList = append(panelList, pluginPanelSpec{id, st.Title, st.Width, st.Height})
		}
	}
	type pluginPageSpec struct {
		pluginID, page, kind, id, title string
		width, height                   int
		chrome, fullscreen              bool
	}
	var pageList []pluginPageSpec
	for _, st := range s.cfg.Windows.PluginPages {
		if !st.Open || st.PluginID == "" || st.Page == "" {
			continue
		}
		chrome := true
		if st.Chrome != nil {
			chrome = *st.Chrome
		}
		pageList = append(pageList, pluginPageSpec{st.PluginID, st.Page, st.Kind, st.ID, st.Title, st.Width, st.Height, chrome, st.Fullscreen})
	}
	type pluginSettingsSpec struct {
		id, title string
	}
	var settingList []pluginSettingsSpec
	for id, st := range s.cfg.Windows.PluginSettings {
		if st.Open {
			title := st.Title
			if title == "" {
				title = st.PluginID
			}
			settingList = append(settingList, pluginSettingsSpec{id, title})
		}
	}
	settings.RUnlock()

	for _, sp := range specs {
		if !sp.open {
			continue
		}
		w := s.ensureWindow(sp.name)
		if w == nil {
			continue
		}
		w.Show()
		s.setPanelOpen(sp.name, true)
		if sp.emit {
			s.emitPanel(sp.name, true)
		}
		log.Printf("window restore %s", sp.name)
	}
	for _, p := range panelList {
		s.showPluginPanel(p.id, p.title, p.width, p.height, false)
	}
	for _, p := range pageList {
		s.showPluginPage(p.pluginID, p.page, p.kind, p.id, p.title, p.width, p.height, p.chrome, p.fullscreen, true)
	}
	for _, p := range settingList {
		s.showPluginSettings(p.id, p.title, false)
	}
}
