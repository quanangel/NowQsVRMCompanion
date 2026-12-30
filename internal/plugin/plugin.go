package plugin

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/internal/shortcut"
	"nowqsvrmcompanion/internal/window"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/secrets"
	"nowqsvrmcompanion/settings"
)

// ---------- 对外模型 ----------

type PluginCommand struct {
	Name        string `json:"name"`
	Usage       string `json:"usage"`
	Description string `json:"description"`
	// Hidden 命令仅供插件 UI 桥 invoke（内部协议命令），不进命令面板/LLM 工具。
	Hidden bool `json:"hidden"`
}

type PluginInfo struct {
	ID              string                   `json:"id"`
	Name            string                   `json:"name"`
	Version         string                   `json:"version"`
	Description     string                   `json:"description"`
	Enabled         bool                     `json:"enabled"`
	Running         bool                     `json:"running"`
	ShowInToolbar   bool                     `json:"showInToolbar"`
	Shortcut        string                   `json:"shortcut"`
	ShortcutActions []PluginShortcutAction   `json:"shortcutActions"`
	Commands        []PluginCommand          `json:"commands"`
	Toolbar         []PluginToolbarItem      `json:"toolbar"`
	Panel           *PluginPanelInfo         `json:"panel"`
	ConfigFields    []PluginConfigFieldEntry `json:"configFields"`
	Config          map[string]string        `json:"config"`
	Error           string                   `json:"error"`
}

// PluginChangeEvent 是 plugins:changed 事件的载荷：区分安装/更新/卸载目标插件，
// 供插件窗口与前端按需刷新。字段为空表示语言刷新或手动重载等全量刷新。
type PluginChangeEvent struct {
	ID      string `json:"id,omitempty"`
	Action  string `json:"action,omitempty"` // installed / updated / uninstalled
	Version string `json:"version,omitempty"`
}

// PluginCommandEntry 供命令面板/Agent 使用的扁平化命令。
type PluginCommandEntry struct {
	PluginID    string `json:"pluginId"`
	PluginName  string `json:"pluginName"`
	Name        string `json:"name"`
	Usage       string `json:"usage"`
	Description string `json:"description"`
}

// PluginToolbarItem 插件声明的工具栏按钮。
type PluginToolbarItem struct {
	PluginID string `json:"pluginId"`
	Label    string `json:"label"`
	Title    string `json:"title"`
	Command  string `json:"command"`
	Panel    bool   `json:"panel"`
}

// PluginShortcutAction 插件声明的动作快捷键（manifest.contributes.shortcuts）。
type PluginShortcutAction struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Accelerator string `json:"accelerator"`
	Default     string `json:"default"`
}

// pluginShortcutDecl 是 manifest 中动作快捷键的声明。
type pluginShortcutDecl struct {
	ID      string    `json:"id"`
	Name    localText `json:"name"`
	Command string    `json:"command"`
	Args    string    `json:"args"`
	Panel   bool      `json:"panel"`
	Default string    `json:"default"`
}

// pluginShortcutTarget 用于向 ShortcutService 描述插件快捷键。
type ShortcutTarget struct {
	ID          string
	Action      string // 空=默认动作；否则为 manifest 声明的动作 id
	Label       string
	Accelerator string
}

// PluginPanelInfo 插件声明的 UI 面板。
type PluginPanelInfo struct {
	PluginID string `json:"pluginId"`
	Title    string `json:"title"`
	Entry    string `json:"entry"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// PluginConfigFieldEntry 插件配置项（由 manifest.config 生成）。
type PluginConfigFieldEntry struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Default     string   `json:"default"`
	Secret      bool     `json:"secret"`
	Options     []string `json:"options"`
}

type PluginResult struct {
	Text  string `json:"text"`
	Speak bool   `json:"speak"`
}

// ---------- 清单与运行时 ----------

// localText 清单双语文案：兼容纯字符串（视为语言中立基线，zh/en 下同样显示）
// 与 {"zh":…,"en":…} 对象。缺失语言回退另一语言；两者皆缺为空串。
type localText struct {
	zh string
	en string
}

func (t *localText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		t.zh, t.en = s, ""
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	t.zh, t.en = m["zh"], m["en"]
	return nil
}

// MarshalJSON 保留双语字段（市场索引缓存落盘再读回时不能丢名称/描述/更新日志）。
// zh/en 均空时输出 {}，与 UnmarshalJSON 的 map 分支往返一致。
func (t localText) MarshalJSON() ([]byte, error) {
	m := map[string]string{}
	if t.zh != "" {
		m["zh"] = t.zh
	}
	if t.en != "" {
		m["en"] = t.en
	}
	return json.Marshal(m)
}

// Get 取指定语言文案：en 缺回退 zh，zh 缺回退 en。
func (t localText) Get(lang string) string {
	if lang == "en" {
		if t.en != "" {
			return t.en
		}
		return t.zh
	}
	if t.zh != "" {
		return t.zh
	}
	return t.en
}

// Base 取基线文案（zh 优先），用于非空校验等与语言无关的判断。
func (t localText) Base() string {
	if t.zh != "" {
		return t.zh
	}
	return t.en
}

// pluginCommandDecl 是 manifest 中命令的声明（usage/description 双语）。
type pluginCommandDecl struct {
	Name        string    `json:"name"`
	Usage       localText `json:"usage"`
	Description localText `json:"description"`
	Hidden      bool      `json:"hidden"`
}

type pluginConfigField struct {
	Type        string    `json:"type"`
	Label       localText `json:"label"`
	Description localText `json:"description"`
	Default     string    `json:"default"`
	Secret      bool      `json:"secret"`
	Options     []string  `json:"options"`
}

type pluginManifest struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Name          localText `json:"name"`
	Version       string    `json:"version"`
	APIVersion    string    `json:"apiVersion"`
	Description   localText `json:"description"`
	Entry         struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"entry"`
	Permissions []string `json:"permissions"`
	KeepAlive   bool     `json:"keepAlive"`
	// Platforms 可选：声明支持的操作系统（windows/linux/darwin）；缺省=全平台。
	// 不匹配当前系统时插件在管理窗可见但标记错误，命令/工具栏/快捷键/事件均不生效。
	Platforms   []string                     `json:"platforms"`
	Config      map[string]pluginConfigField `json:"config"`
	Contributes struct {
		Commands  []pluginCommandDecl  `json:"commands"`
		Events    []string             `json:"events"`
		Shortcuts []pluginShortcutDecl `json:"shortcuts"`
		UI        struct {
			Toolbar []struct {
				Label   localText `json:"label"`
				Title   localText `json:"title"`
				Command string    `json:"command"`
				Panel   bool      `json:"panel"`
			} `json:"toolbar"`
			Panel *struct {
				Title  localText `json:"title"`
				Entry  string    `json:"entry"`
				Width  int       `json:"width"`
				Height int       `json:"height"`
			} `json:"panel"`
		} `json:"ui"`
	} `json:"contributes"`
}

// platformSupported 判断清单 platforms 声明是否覆盖当前系统。
// 空声明=全平台；匹配忽略大小写与首尾空白（windows/linux/darwin）。纯函数便于单测。
func platformSupported(platforms []string, goos string) bool {
	if len(platforms) == 0 {
		return true
	}
	for _, p := range platforms {
		if strings.EqualFold(strings.TrimSpace(p), goos) {
			return true
		}
	}
	return false
}

// fillDisplay 按 lang 把清单双语文案（名称/描述/命令/工具栏/面板标题/配置标签/快捷键动作名）
// 重建进 info。所有切片全新分配、Panel 换新指针：ListPlugins 返回的共享数组在锁外被 Wails
// marshal，runAction 也在锁外持有 Panel 指针，就地改旧对象会竞态。语言切换经 RefreshLanguage 重跑。
func fillDisplay(info *PluginInfo, m *pluginManifest, lang string) {
	info.Name = m.Name.Get(lang)
	info.Description = m.Description.Get(lang)

	cmds := make([]PluginCommand, 0, len(m.Contributes.Commands))
	for _, c := range m.Contributes.Commands {
		cmds = append(cmds, PluginCommand{Name: c.Name, Usage: c.Usage.Get(lang), Description: c.Description.Get(lang), Hidden: c.Hidden})
	}
	info.Commands = cmds

	tb := make([]PluginToolbarItem, 0, len(m.Contributes.UI.Toolbar))
	for _, t := range m.Contributes.UI.Toolbar {
		cmdName := strings.TrimSpace(t.Command)
		if cmdName == "" && !t.Panel {
			continue
		}
		label := t.Label.Get(lang)
		title := t.Title.Get(lang)
		if title == "" {
			title = label
		}
		tb = append(tb, PluginToolbarItem{PluginID: info.ID, Label: label, Title: title, Command: cmdName, Panel: t.Panel})
	}
	info.Toolbar = tb

	if info.Panel != nil && m.Contributes.UI.Panel != nil {
		p := *info.Panel
		p.Title = m.Contributes.UI.Panel.Title.Get(lang)
		if p.Title == "" {
			p.Title = info.Name
		}
		info.Panel = &p
	}

	if len(info.ShortcutActions) > 0 {
		sa := make([]PluginShortcutAction, len(info.ShortcutActions))
		copy(sa, info.ShortcutActions)
		for i := range sa {
			for _, sc := range m.Contributes.Shortcuts {
				if sc.ID == sa[i].ID {
					sa[i].Name = sc.Name.Get(lang)
					break
				}
			}
		}
		info.ShortcutActions = sa
	}

	if len(info.ConfigFields) > 0 {
		cf := make([]PluginConfigFieldEntry, len(info.ConfigFields))
		copy(cf, info.ConfigFields)
		for i := range cf {
			if f, ok := m.Config[cf[i].Key]; ok {
				cf[i].Label = f.Label.Get(lang)
				cf[i].Description = f.Description.Get(lang)
			}
		}
		info.ConfigFields = cf
	}
}

type rpcRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	// 插件→宿主主动请求（如 notify）：带 method、id 不在 pending 中。
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

type pluginRuntime struct {
	dir      string
	manifest *pluginManifest
	svc      *PluginService

	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	job     processJob
	alive   bool
	nextID  int64
	pending map[int64]chan rpcResponse
	stderr  safeBuffer
	lastUse time.Time
	config  map[string]string
	gen     uint64 // 进程代数：区分新旧 readLoop，防止重启后旧 goroutine 误杀新进程状态
}

// safeBuffer 并发安全且限长的缓冲区。exec 的 stderr 拷贝 goroutine 不持 r.mu 写入，
// 故需独立锁；仅保留最近 8KB，避免无限增长并把陈旧错误带入新一轮失败信息。
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if b.buf.Len() > 8192 {
		s := b.buf.Bytes()
		tail := append([]byte(nil), s[len(s)-8192:]...)
		b.buf.Reset()
		b.buf.Write(tail)
	}
	return len(p), nil
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *safeBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

type loadedPlugin struct {
	info     PluginInfo
	manifest *pluginManifest
	dir      string
	rt       *pluginRuntime
	errKey   string // 清单错误目录键（ListPlugins 时按当前语言渲染，语言切换免重扫）
	errArgs  []any
}

// hasError 清单是否有错（启用/工具/事件分发共用的判定）。
func (pl *loadedPlugin) hasError() bool { return pl.errKey != "" }

// errText 按当前语言渲染清单错误。
func (pl *loadedPlugin) errText() string {
	if pl.errKey == "" {
		return ""
	}
	return i18n.T(pl.errKey, pl.errArgs...)
}

// pluginPrimaryAction 是插件在主界面/快捷键上的默认动作。
type pluginPrimaryAction struct {
	Panel   bool
	Command string
	Args    string
}

// primaryAction 按工具栏第一条声明决定默认动作；没有声明时退回面板或首个命令。
func (pl *loadedPlugin) primaryAction() pluginPrimaryAction {
	if len(pl.info.Toolbar) > 0 {
		first := pl.info.Toolbar[0]
		if first.Panel && pl.info.Panel != nil {
			return pluginPrimaryAction{Panel: true}
		}
		if cmd := strings.TrimSpace(first.Command); cmd != "" {
			return pluginPrimaryAction{Command: cmd}
		}
	}
	if pl.info.Panel != nil {
		return pluginPrimaryAction{Panel: true}
	}
	if len(pl.info.Commands) > 0 {
		return pluginPrimaryAction{Command: pl.info.Commands[0].Name}
	}
	return pluginPrimaryAction{}
}

// primaryButtonLabel 取插件第一个工具栏按钮的文字，缺省用插件名首字。
func (pl *loadedPlugin) primaryButtonLabel() string {
	if len(pl.info.Toolbar) > 0 {
		if label := strings.TrimSpace(pl.info.Toolbar[0].Label); label != "" {
			return label
		}
	}
	runes := []rune(strings.TrimSpace(pl.info.Name))
	if len(runes) > 0 {
		return string(runes[0])
	}
	return i18n.T("plugin.fallbackLabel")
}

// PluginService 负责插件发现、按需启动、命令调用与状态持久化。
type PluginService struct {
	app  *application.App
	win  *window.WindowService
	cfg  *settings.Config
	save func()
	dir  string

	shortcuts ShortcutRefresher
	winHooks  PluginWindowHooks

	mu      sync.Mutex
	plugins map[string]*loadedPlugin
	order   []string

	// 插件市场（记录 179）：操作串行锁与索引缓存目录。
	marketMu  sync.Mutex
	marketDir string
}

// NewPluginService 构造插件服务。示例插件已拆分到独立仓库，不再内置播种（记录 178）。
func NewPluginService(cfg *settings.Config, save func(), dir string) *PluginService {
	s := &PluginService{
		cfg:       cfg,
		save:      save,
		dir:       dir,
		plugins:   map[string]*loadedPlugin{},
		marketDir: filepath.Join(settings.ConfigDir(), "plugin-market"),
	}
	s.discover()
	go s.reapLoop()
	return s
}

// Attach 由 main 装配期注入应用与跨域服务（避免导出方法进 bindings）。
func Attach(s *PluginService, app *application.App, win *window.WindowService, shortcuts *shortcut.ShortcutService) {
	s.app = app
	s.win = win
	if win != nil {
		s.winHooks = win
	} else {
		s.winHooks = nil
	}
	if shortcuts != nil {
		s.shortcuts = shortcuts
	} else {
		s.shortcuts = nil
	}
}

// discover 扫描插件目录（锁内调用）。
func (s *PluginService) discover() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.discoverLocked()
}

func (s *PluginService) discoverLocked() {
	// 停止已有运行时
	for _, pl := range s.plugins {
		if pl.rt != nil {
			_ = pl.rt.stopChecked()
		}
	}
	s.plugins = map[string]*loadedPlugin{}
	s.order = nil
	// 清理上次安装/更新/卸载中断遗留的 .install/.old 临时目录（.old 在目标缺失时先恢复）。
	s.sweepPluginTempDirs()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[plugin] read plugins dir failed: %v", err)
		}
		return
	}

	seenCommands := map[string]string{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		pluginDir := filepath.Join(s.dir, entry.Name())
		if pl := s.loadPluginDirLocked(entry.Name(), pluginDir, seenCommands); pl != nil {
			s.plugins[pl.info.ID] = pl
			s.order = append(s.order, pl.info.ID)
		}
	}
	sort.Strings(s.order)
}

// loadPluginDirLocked 读取单个插件目录并构建登记对象（不修改 s.plugins/s.order）。
// seenCommands 跨插件累计命令归属用于冲突检测；返回 nil 表示目录不是有效插件。
func (s *PluginService) loadPluginDirLocked(dirName, pluginDir string, seenCommands map[string]string) *loadedPlugin {
	data, err := os.ReadFile(filepath.Join(pluginDir, "manifest.json"))
	if err != nil {
		return nil
	}
	var m pluginManifest
	if err := json.Unmarshal(data, &m); err != nil {
		log.Printf("[plugin] %s manifest parse failed: %v", dirName, err)
		return nil
	}
	var errKey string
	var errArgs []any
	info := PluginInfo{
		ID:            m.ID,
		Version:       m.Version,
		Enabled:       !s.cfg.Plugins.IsDisabled(m.ID),
		ShowInToolbar: s.cfg.Plugins.ShowInToolbar(m.ID),
		Shortcut:      s.cfg.Plugins.Shortcut(m.ID),
	}
	if info.ID == "" || m.Entry.Command == "" || m.APIVersion == "" || m.APIVersion != "1" {
		errKey = "plugin.errManifest"
		if info.ID == "" {
			info.ID = dirName
		}
	}
	if errKey == "" && !platformSupported(m.Platforms, runtime.GOOS) {
		errKey, errArgs = "plugin.errPlatform", []any{strings.Join(m.Platforms, "/")}
	}
	for _, cmd := range m.Contributes.Commands {
		if other, ok := seenCommands[cmd.Name]; ok {
			errKey, errArgs = "plugin.errCmdConflict", []any{cmd.Name, other}
			break
		}
		seenCommands[cmd.Name] = info.ID
	}

	if m.Contributes.UI.Panel != nil {
		p := m.Contributes.UI.Panel
		entry := strings.TrimSpace(p.Entry)
		if entry == "" {
			entry = "ui/index.html"
		}
		w, h := p.Width, p.Height
		if w < 260 {
			w = 420
		}
		if h < 260 {
			h = 520
		}
		info.Panel = &PluginPanelInfo{
			PluginID: info.ID,
			Entry:    entry,
			Width:    w,
			Height:   h,
		}
	}

	seenActions := map[string]bool{}
	for _, sc := range m.Contributes.Shortcuts {
		if strings.TrimSpace(sc.ID) == "" || strings.TrimSpace(sc.Name.Base()) == "" {
			errKey = "plugin.errShortcutDecl"
			break
		}
		if seenActions[sc.ID] {
			errKey, errArgs = "plugin.errShortcutDup", []any{sc.ID}
			break
		}
		seenActions[sc.ID] = true
		if sc.Panel && info.Panel == nil {
			errKey, errArgs = "plugin.errShortcutNoPanel", []any{sc.ID}
			break
		}
		if cmd := strings.TrimSpace(sc.Command); cmd != "" {
			found := false
			for _, c := range m.Contributes.Commands {
				if c.Name == cmd {
					found = true
					break
				}
			}
			if !found {
				errKey, errArgs = "plugin.errShortcutUnknownCmd", []any{sc.ID, cmd}
				break
			}
		}
		accel := sc.Default
		if v, ok := s.cfg.Plugins.ActionShortcut(m.ID, sc.ID); ok {
			accel = v
		}
		info.ShortcutActions = append(info.ShortcutActions, PluginShortcutAction{
			ID: sc.ID, Accelerator: accel, Default: sc.Default,
		})
	}

	saved := s.cfg.Plugins.Values(info.ID)
	keys := make([]string, 0, len(m.Config))
	for k := range m.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	info.Config = map[string]string{}
	for _, k := range keys {
		f := m.Config[k]
		info.ConfigFields = append(info.ConfigFields, PluginConfigFieldEntry{
			Key:     k,
			Type:    f.Type,
			Default: f.Default,
			Secret:  f.Secret,
			Options: f.Options,
		})
		v := ""
		if saved != nil {
			v = saved[k]
		}
		if v == "" {
			v = f.Default
		}
		if f.Secret && v != "" {
			v = "encrypted"
		}
		info.Config[k] = v
	}

	fillDisplay(&info, &m, i18n.Lang())
	return &loadedPlugin{info: info, manifest: &m, dir: pluginDir, errKey: errKey, errArgs: errArgs}
}

// ListPlugins 返回插件列表（含启用状态与错误信息）。
func (s *PluginService) ListPlugins() []PluginInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PluginInfo, 0, len(s.order))
	for _, id := range s.order {
		pl := s.plugins[id]
		info := pl.info
		info.Error = pl.errText()
		info.Enabled = !s.cfg.Plugins.IsDisabled(id) && !pl.hasError()
		info.Running = pl.rt != nil && pl.rt.isAlive()
		info.ShowInToolbar = s.cfg.Plugins.ShowInToolbar(id)
		info.Shortcut = s.cfg.Plugins.Shortcut(id)
		info.ShortcutActions = append(info.ShortcutActions[:0:0], info.ShortcutActions...) // 克隆 backing 数组：Wails 在锁外 marshal，免与并发写共享数组竞态
		for i := range info.ShortcutActions {
			if v, ok := s.cfg.Plugins.ActionShortcut(id, info.ShortcutActions[i].ID); ok {
				info.ShortcutActions[i].Accelerator = v
			}
		}
		out = append(out, info)
	}
	return out
}

// SetEnabled 启用/禁用插件（禁用时停止其进程）。
func (s *PluginService) SetEnabled(id string, enabled bool) error {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok {
		s.mu.Unlock()
		return i18n.E("err.pluginNotFound", id)
	}
	if !enabled && pl.rt != nil {
		pl.rt.stop()
	}
	settings.Lock()
	s.cfg.Plugins.SetDisabled(id, !enabled)
	settings.Unlock()
	s.mu.Unlock()

	s.save()
	s.emitChanged()
	if s.shortcuts != nil {
		s.shortcuts.ApplyShortcuts()
	}
	return nil
}

// SetPluginUI 保存插件的主界面按钮组显示开关和专属快捷键。
func (s *PluginService) SetPluginUI(id string, showInToolbar bool, shortcut string) ([]shortcut.ShortcutStatus, error) {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok {
		s.mu.Unlock()
		return nil, i18n.E("err.pluginNotFound", id)
	}
	if showInToolbar && len(pl.info.Toolbar) == 0 {
		s.mu.Unlock()
		return nil, i18n.E("err.pluginNoToolbar", id)
	}
	shortcut = strings.TrimSpace(shortcut)
	settings.Lock()
	s.cfg.Plugins.SetShowInToolbar(id, showInToolbar)
	s.cfg.Plugins.SetShortcut(id, shortcut)
	settings.Unlock()
	pl.info.ShowInToolbar = showInToolbar
	pl.info.Shortcut = shortcut
	s.mu.Unlock()

	s.save()
	s.emitChanged()
	if s.shortcuts != nil {
		return s.shortcuts.ApplyShortcuts(), nil
	}
	return nil, nil
}

// runShortcutAction 执行插件声明的动作快捷键；面板动作为开关（再按关闭）。
// actionID 空=默认动作（工具栏按钮同路径）。
func (s *PluginService) runShortcutAction(id, actionID string) {
	s.runAction(id, actionID, true)
}

func (s *PluginService) runAction(id, actionID string, togglePanel bool) {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok || pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
		s.mu.Unlock()
		return
	}
	action := pl.primaryAction()
	if actionID != "" {
		action = pluginPrimaryAction{}
		for _, sc := range pl.manifest.Contributes.Shortcuts {
			if sc.ID == actionID {
				action = pluginPrimaryAction{Panel: sc.Panel, Command: strings.TrimSpace(sc.Command), Args: sc.Args}
				break
			}
		}
	}
	panel := pl.info.Panel
	s.mu.Unlock()

	if action.Panel {
		if panel == nil {
			return
		}
		if togglePanel {
			s.win.TogglePluginPanel(panel.PluginID, panel.Title, panel.Width, panel.Height)
			return
		}
		if err := s.OpenPanel(id); err != nil && s.app != nil {
			s.app.Event.Emit("ui:plugin-toast", map[string]any{"text": i18n.T("toast.panelFailed", err.Error())})
		}
		return
	}
	if action.Command == "" {
		return
	}

	go func() {
		res, err := s.InvokeCommand(action.Command, action.Args)
		if s.app != nil {
			if err != nil {
				s.app.Event.Emit("ui:plugin-toast", map[string]any{"text": i18n.T("toast.cmdFailed", err.Error())})
				return
			}
			text := strings.TrimSpace(res.Text)
			if text != "" {
				s.app.Event.Emit("ui:chat-reply", map[string]any{"text": text})
				s.app.Event.Emit("chat:append", map[string]any{"text": text, "speak": res.Speak})
			}
		}
	}()
}

// shortcutTargets 返回已启用插件配置的全局快捷键（默认动作+声明的动作快捷键）。
func (s *PluginService) shortcutTargets() []ShortcutTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ShortcutTarget, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
			continue
		}
		accel := s.cfg.Plugins.Shortcut(id)
		if accel != "" {
			out = append(out, ShortcutTarget{ID: id, Label: pl.info.Name, Accelerator: accel})
		}
		for _, sc := range pl.manifest.Contributes.Shortcuts {
			accel := sc.Default
			if v, ok := s.cfg.Plugins.ActionShortcut(id, sc.ID); ok {
				accel = v
			}
			if accel == "" {
				continue
			}
			out = append(out, ShortcutTarget{ID: id, Action: sc.ID, Label: pl.info.Name + "·" + sc.Name.Get(i18n.Lang()), Accelerator: accel})
		}
	}
	return out
}

// ShortcutTargets 返回插件快捷键目标（供 main 桥接给 ShortcutService，包级函数不进 bindings）。
func ShortcutTargets(s *PluginService) []ShortcutTarget { return s.shortcutTargets() }

// RunShortcutAction 执行插件动作快捷键（供 main 桥接给 ShortcutService，包级函数不进 bindings）。
func RunShortcutAction(s *PluginService, id, actionID string) { s.runShortcutAction(id, actionID) }

// SetPluginActionShortcuts 保存插件声明的动作快捷键覆盖（空串=解绑），立即重注册。
func (s *PluginService) SetPluginActionShortcuts(id string, values map[string]string) ([]shortcut.ShortcutStatus, error) {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok {
		s.mu.Unlock()
		return nil, i18n.E("err.pluginNotFound", id)
	}
	decls := map[string]bool{}
	for _, sc := range pl.manifest.Contributes.Shortcuts {
		decls[sc.ID] = true
	}
	for k := range values {
		if !decls[k] {
			s.mu.Unlock()
			return nil, i18n.E("err.pluginNoAction", id, k)
		}
	}
	settings.Lock()
	for k, v := range values {
		s.cfg.Plugins.SetActionShortcut(id, k, v)
	}
	settings.Unlock()
	for i := range pl.info.ShortcutActions {
		if v, ok := values[pl.info.ShortcutActions[i].ID]; ok {
			pl.info.ShortcutActions[i].Accelerator = strings.TrimSpace(v)
		}
	}
	s.mu.Unlock()

	s.save()
	s.emitChanged()
	if s.shortcuts != nil {
		return s.shortcuts.ApplyShortcuts(), nil
	}
	return nil, nil
}

// Reload 重新扫描插件目录。
func (s *PluginService) Reload() []PluginInfo {
	s.discover()
	s.emitChanged()
	if s.shortcuts != nil {
		s.shortcuts.ApplyShortcuts()
	}
	return s.ListPlugins()
}

func (s *PluginService) OpenPluginsDir() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return platform.OpenPath(s.dir)
}

// GetCommands 返回所有启用插件的命令（扁平）。
func (s *PluginService) GetCommands() []PluginCommandEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PluginCommandEntry, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
			continue
		}
		for _, cmd := range pl.info.Commands {
			if cmd.Hidden {
				continue
			}
			out = append(out, PluginCommandEntry{
				PluginID:    id,
				PluginName:  pl.info.Name,
				Name:        cmd.Name,
				Usage:       cmd.Usage,
				Description: cmd.Description,
			})
		}
	}
	return out
}

// InvokeCommand 执行插件命令（按需启动进程）。
func (s *PluginService) InvokeCommand(command string, args string) (PluginResult, error) {
	name := strings.TrimPrefix(strings.TrimSpace(command), "/")
	if name == "" {
		return PluginResult{}, i18n.E("err.cmdEmpty")
	}

	s.mu.Lock()
	var target *loadedPlugin
	var cmdInfo PluginCommand
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
			continue
		}
		for _, c := range pl.info.Commands {
			if strings.EqualFold(c.Name, name) {
				target = pl
				cmdInfo = c
				break
			}
		}
		if target != nil {
			break
		}
	}
	s.mu.Unlock()

	if target == nil {
		return PluginResult{}, i18n.E("err.unknownCmd", name)
	}

	if err := s.ensureRunning(target); err != nil {
		return PluginResult{}, err
	}

	raw, err := target.rt.call("command.invoke", map[string]any{
		"name": cmdInfo.Name,
		"args": map[string]any{"text": args, "raw": args},
	}, 30*time.Second)
	if err != nil {
		return PluginResult{}, err
	}

	var out PluginResult
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			out.Text = strings.TrimSpace(string(raw))
		}
	}
	return out, nil
}

// GetToolbarItems 返回启用且被用户允许显示在主界面按钮组的插件按钮。
// 每个插件最多返回 1 个按钮（取第一条 toolbar 声明），避免同一插件占用多个位置。
func (s *PluginService) GetToolbarItems() []PluginToolbarItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PluginToolbarItem, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) || !s.cfg.Plugins.ShowInToolbar(id) {
			continue
		}
		if len(pl.info.Toolbar) == 0 {
			continue
		}
		first := pl.info.Toolbar[0]
		item := PluginToolbarItem{
			PluginID: id,
			Label:    pl.primaryButtonLabel(),
			Title:    strings.TrimSpace(first.Title),
			Command:  first.Command,
			Panel:    first.Panel,
		}
		if item.Title == "" {
			if first.Panel && pl.info.Panel != nil {
				item.Title = i18n.T("toolbar.openPanel", pl.info.Panel.Title)
			} else {
				item.Title = pl.info.Name
			}
		}
		out = append(out, item)
	}
	return out
}

// SavePluginConfig 保存插件配置（secret 字段用 DPAPI 加密，留空保持原值）。
func (s *PluginService) SavePluginConfig(id string, values map[string]string) error {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok {
		s.mu.Unlock()
		return i18n.E("err.pluginNotFound", id)
	}
	old := s.cfg.Plugins.Values(id)
	next := map[string]string{}
	for key, f := range pl.manifest.Config {
		v := strings.TrimSpace(values[key])
		if f.Secret {
			if v == "" || v == "encrypted" {
				if old != nil {
					next[key] = old[key]
				}
				continue
			}
			enc, err := secrets.Encrypt(v)
			if err != nil {
				s.mu.Unlock()
				return i18n.E("err.encryptConfig", err)
			}
			next[key] = enc
			continue
		}
		next[key] = v
	}
	settings.Lock()
	s.cfg.Plugins.SetValues(id, next)
	settings.Unlock()
	if pl.rt != nil {
		pl.rt.stop()
	}
	s.mu.Unlock()

	s.save()
	s.emitChanged()
	return nil
}

// decryptConfig 解密插件 secret 配置，供 initialize 传入。
func (s *PluginService) decryptConfig(m *pluginManifest) map[string]string {
	settings.RLock()
	defer settings.RUnlock()
	saved := s.cfg.Plugins.Values(m.ID)
	out := map[string]string{}
	for key, f := range m.Config {
		v := ""
		if saved != nil {
			v = saved[key]
		}
		if v == "" {
			v = f.Default
		}
		if f.Secret && v != "" && v != "encrypted" {
			if plain, err := secrets.Decrypt(v); err == nil {
				v = plain
			} else {
				v = ""
			}
		}
		out[key] = v
	}
	return out
}

func (s *PluginService) hasEvent(id, name string) bool {
	pl, ok := s.plugins[id]
	if !ok || pl.manifest == nil {
		return false
	}
	for _, e := range pl.manifest.Contributes.Events {
		if e == name {
			return true
		}
	}
	return false
}

// ToolsEnabled 是否允许插件命令作为 LLM 工具。
func (s *PluginService) ToolsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Plugins.ToolsEnabled
}

// SetToolsEnabled 切换工具调用（非流式）。
func (s *PluginService) SetToolsEnabled(on bool) {
	s.mu.Lock()
	settings.Lock()
	s.cfg.Plugins.ToolsEnabled = on
	settings.Unlock()
	s.mu.Unlock()
	s.save()
	s.emitChanged()
}

// ToolBridge 生成插件命令对应的工具定义与执行器。
func (s *PluginService) ToolBridge() ([]llm.ToolDef, llm.ToolExecutor) {
	s.mu.Lock()
	if !s.cfg.Plugins.ToolsEnabled {
		s.mu.Unlock()
		return nil, nil
	}
	tools := make([]llm.ToolDef, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) {
			continue
		}
		for _, cmd := range pl.info.Commands {
			if cmd.Hidden {
				continue
			}
			desc := cmd.Description
			if desc == "" {
				desc = cmd.Usage
			}
			tools = append(tools, llm.ToolDef{
				Name:        cmd.Name,
				Description: desc,
				Parameters:  json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"text":{"type":"string","description":%q}},"required":["text"]}`, i18n.T("plugin.toolParamDesc"))),
			})
		}
	}
	s.mu.Unlock()

	if len(tools) == 0 {
		return nil, nil
	}

	exec := func(name string, args json.RawMessage) (string, error) {
		text := ""
		var bag map[string]any
		if err := json.Unmarshal(args, &bag); err == nil {
			if v, ok := bag["text"].(string); ok {
				text = v
			} else if b, err := json.Marshal(bag); err == nil {
				text = string(b)
			}
		}
		res, err := s.InvokeCommand(name, text)
		if err != nil {
			return "", err
		}
		return res.Text, nil
	}
	return tools, exec
}

// hasPermission 检查清单是否声明了某权限。
func hasPermission(pl *pluginManifest, perm string) bool {
	for _, p := range pl.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

// handlePluginRequest 处理插件→宿主的主动请求。
// notify：托盘气泡式 toast + 可选追加到对话（可朗读），用于提醒等主动通知；
// 需在 manifest.permissions 声明 "notify"。ping：仅保活回执。
// translate：把文本送入翻译窗口（需声明 "translate" 权限）。
func (s *PluginService) handlePluginRequest(r *pluginRuntime, method string, params json.RawMessage) (any, error) {
	switch method {
	case "ping":
		return map[string]any{"ok": true}, nil
	case "notify":
		if !hasPermission(r.manifest, "notify") {
			return nil, i18n.E("err.permNotify")
		}
		var p struct {
			Text  string `json:"text"`
			Speak bool   `json:"speak"`
			Chat  *bool  `json:"chat"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, i18n.E("err.notifyParams", err)
		}
		text := strings.TrimSpace(p.Text)
		if text == "" {
			return nil, i18n.E("err.notifyNoText")
		}
		if s.app != nil {
			s.app.Event.Emit("ui:plugin-toast", map[string]any{"text": text})
			if p.Chat == nil || *p.Chat {
				s.app.Event.Emit("chat:append", map[string]any{"text": text, "speak": p.Speak})
			}
		}
		return map[string]any{"ok": true}, nil
	case "open":
		// 插件主动打开自己的子页面窗口（截屏完成后自动贴图等）；须声明 UI 面板。
		if r.manifest.Contributes.UI.Panel == nil {
			return nil, i18n.E("err.openNoPanel")
		}
		var p struct {
			Page       string `json:"page"`
			Kind       string `json:"kind"`
			ID         string `json:"id"`
			Title      string `json:"title"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			Chrome     *bool  `json:"chrome"`
			Fullscreen bool   `json:"fullscreen"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, i18n.E("err.openParams", err)
		}
		if strings.TrimSpace(p.Page) == "" {
			return nil, i18n.E("err.openNoPage")
		}
		if s.win == nil {
			return nil, i18n.E("err.winSvc")
		}
		b := s.win.ShowPluginPage(r.manifest.ID, p.Page, p.Kind, p.ID, p.Title, p.Width, p.Height, p.Chrome == nil || *p.Chrome, p.Fullscreen)
		return map[string]any{"ok": true, "x": b.X, "y": b.Y, "w": b.W, "h": b.H}, nil
	case "translate":
		// 插件把文本送入翻译窗口（屏幕翻译：OCR 识别后经现有 LLM 翻译链）。
		if !hasPermission(r.manifest, "translate") {
			return nil, i18n.E("err.permTranslate")
		}
		var p struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, i18n.E("err.translateParams", err)
		}
		if strings.TrimSpace(p.Text) == "" {
			return nil, i18n.E("err.translateNoText")
		}
		if s.win == nil {
			return nil, i18n.E("err.winSvc")
		}
		s.win.RequestTranslate(p.Text)
		return map[string]any{"ok": true}, nil
	default:
		return nil, i18n.E("err.unknownHostMethod", method)
	}
}

// BeforeSend 依次调用订阅 chat.before_send 的插件（单个 300ms 超时），返回可能被改写的文本。
func (s *PluginService) BeforeSend(text string) (string, error) {
	current := text
	s.mu.Lock()
	ids := make([]string, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) || !s.hasEvent(id, "chat.before_send") {
			continue
		}
		ids = append(ids, id)
	}
	s.mu.Unlock()

	for _, id := range ids {
		s.mu.Lock()
		pl := s.plugins[id]
		s.mu.Unlock()
		if pl == nil {
			continue
		}
		if err := s.ensureRunning(pl); err != nil {
			log.Printf("[plugin] before_send start failed %s: %v", id, err)
			continue
		}
		raw, err := pl.rt.call("event", map[string]any{
			"name":    "chat.before_send",
			"payload": map[string]any{"text": current},
		}, 300*time.Millisecond)
		if err != nil || len(raw) == 0 {
			continue
		}
		var res struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &res) == nil && strings.TrimSpace(res.Text) != "" {
			current = res.Text
		}
	}
	return current, nil
}

// DispatchEvent 向正在运行且订阅了该事件的插件广播（异步，2s 超时）。
func (s *PluginService) DispatchEvent(name string, payload map[string]any) {
	s.mu.Lock()
	targets := make([]*pluginRuntime, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) || !s.hasEvent(id, name) {
			continue
		}
		if pl.rt != nil && pl.rt.isAlive() {
			targets = append(targets, pl.rt)
		}
	}
	s.mu.Unlock()

	for _, rt := range targets {
		go func(rt *pluginRuntime) {
			_, _ = rt.call("event", map[string]any{"name": name, "payload": payload}, 2*time.Second)
		}(rt)
	}
}

// RefreshLanguage 语言切换时按当前生效语言重解析清单双语文案（名称/描述/命令/工具栏/
// 面板标题/配置标签/快捷键动作名），更新已打开插件设置窗的标题基底，并发 plugins:changed
// 让前端重载列表/工具栏/命令面板/面板标题。须在 BroadcastLanguage 之前调用。
func (s *PluginService) RefreshLanguage() {
	lang := i18n.Lang()
	s.mu.Lock()
	names := make(map[string]string, len(s.plugins))
	for id, pl := range s.plugins {
		if pl.manifest == nil {
			continue
		}
		fillDisplay(&pl.info, pl.manifest, lang)
		names[id] = pl.info.Name
	}
	s.mu.Unlock()
	if s.win != nil {
		for id, name := range names {
			s.win.RefreshPluginSettingsTitle(id, name)
		}
	}
	s.emitChanged()
}

// BroadcastLanguage 向全部运行中插件广播 ui.language-changed（不受订阅限制，
// 插件可忽略；keepAlive 插件据此实时刷新自身文案）。
func (s *PluginService) BroadcastLanguage() {
	lang := i18n.Lang()
	s.mu.Lock()
	targets := make([]*pluginRuntime, 0)
	for _, pl := range s.plugins {
		if pl.rt != nil && pl.rt.isAlive() {
			targets = append(targets, pl.rt)
		}
	}
	s.mu.Unlock()
	for _, rt := range targets {
		go func(rt *pluginRuntime) {
			_, _ = rt.call("event", map[string]any{
				"name":    "ui.language-changed",
				"payload": map[string]any{"language": lang},
			}, 2*time.Second)
		}(rt)
	}
}

// DispatchStartup 启动订阅了 app.startup 的插件并发送启动事件。
func (s *PluginService) DispatchStartup() {
	s.mu.Lock()
	items := make([]*loadedPlugin, 0)
	for _, id := range s.order {
		pl := s.plugins[id]
		if pl.hasError() || s.cfg.Plugins.IsDisabled(id) || !s.hasEvent(id, "app.startup") {
			continue
		}
		items = append(items, pl)
	}
	s.mu.Unlock()

	for _, pl := range items {
		if err := s.ensureRunning(pl); err != nil {
			log.Printf("[plugin] startup failed %s: %v", pl.info.ID, err)
			continue
		}
		go func(pl *loadedPlugin) {
			_, _ = pl.rt.call("event", map[string]any{
				"name":    "app.startup",
				"payload": map[string]any{"version": "0.30"},
			}, 2*time.Second)
		}(pl)
	}
}

// ReadPanelHTML 返回插件面板页面内容（供沙箱 iframe 的 srcdoc 使用，单文件 HTML）。
func (s *PluginService) ReadPanelHTML(id string) (html string, err error) {
	// 记录 136：黑屏取证链——srcdoc 供给环节落 app.log（与窗口 load/ui 日志对照判链断点）
	defer func() { log.Printf("ReadPanelHTML plugin=%s bytes=%d err=%v", id, len(html), err) }()
	s.mu.Lock()
	pl, ok := s.plugins[id]
	var entry string
	disabled := false
	if ok {
		disabled = s.cfg.Plugins.IsDisabled(id) || pl.hasError()
		if pl.info.Panel != nil {
			entry = pl.info.Panel.Entry
		}
	}
	var dir string
	if ok {
		dir = pl.dir
	}
	s.mu.Unlock()

	if !ok {
		return "", i18n.E("err.pluginNotFound", id)
	}
	if disabled {
		return "", i18n.E("plugin.errDisabledOrErr")
	}
	if entry == "" {
		return "", i18n.E("plugin.errNoPanel")
	}

	rel := path.Clean("/" + strings.TrimPrefix(entry, "/"))
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || strings.Contains(rel, "..") {
		return "", i18n.E("plugin.errPanelPath")
	}
	target := filepath.Join(dir, filepath.FromSlash(rel))
	if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(dir)+string(os.PathSeparator)) {
		return "", i18n.E("plugin.errPanelPath")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", i18n.E("plugin.errPanelRead", err)
	}
	if len(data) > 4<<20 {
		return "", i18n.E("plugin.errPanelTooBig")
	}
	return string(data), nil
}

// OpenPanel 打开插件声明的 UI 面板。
func (s *PluginService) OpenPanel(id string) error {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	var panel *PluginPanelInfo
	disabled := false
	if ok {
		panel = pl.info.Panel
		disabled = s.cfg.Plugins.IsDisabled(id) || pl.hasError()
	}
	s.mu.Unlock()

	if !ok {
		return i18n.E("err.pluginNotFound", id)
	}
	if disabled {
		return i18n.E("plugin.errDisabledOrErr")
	}
	if panel == nil {
		return i18n.E("plugin.errNoPanelManifest")
	}
	if s.win == nil {
		return i18n.E("err.winSvc")
	}
	s.win.ShowPluginPanel(panel.PluginID, panel.Title, panel.Width, panel.Height)
	return nil
}

// TogglePanel 切换插件声明的 UI 面板：可见则关闭，否则打开/聚焦。
func (s *PluginService) TogglePanel(id string) error {
	s.mu.Lock()
	pl, ok := s.plugins[id]
	var panel *PluginPanelInfo
	disabled := false
	if ok {
		panel = pl.info.Panel
		disabled = s.cfg.Plugins.IsDisabled(id) || pl.hasError()
	}
	s.mu.Unlock()

	if !ok {
		return i18n.E("err.pluginNotFound", id)
	}
	if disabled {
		return i18n.E("plugin.errDisabledOrErr")
	}
	if panel == nil {
		return i18n.E("plugin.errNoPanelManifest")
	}
	if s.win == nil {
		return i18n.E("err.winSvc")
	}
	s.win.TogglePluginPanel(panel.PluginID, panel.Title, panel.Width, panel.Height)
	return nil
}

// StopAll 停止全部插件进程（应用退出时调用）。
func (s *PluginService) StopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pl := range s.plugins {
		if pl.rt != nil {
			pl.rt.stop()
		}
	}
}

func (s *PluginService) ensureRunning(pl *loadedPlugin) error {
	s.mu.Lock()
	if cur := s.plugins[pl.info.ID]; cur == nil {
		s.mu.Unlock()
		return i18n.E("err.pluginUnloaded", pl.info.ID)
	} else if cur != pl {
		pl = cur // Reload 已换对象：用当前登记对象，免在旧对象上启动不受 StopAll/reap 管的孤儿进程
	}
	if pl.rt == nil {
		pl.rt = &pluginRuntime{dir: pl.dir, manifest: pl.manifest, svc: s}
	}
	rt := pl.rt
	s.mu.Unlock()

	// 解密只取 cfgMu 读锁，放在服务锁外；config 写入用 rt 自己的锁
	// （ensure 在 r.mu 内读 config，避免跨锁读写竞态）。
	cfg := s.decryptConfig(pl.manifest)
	rt.mu.Lock()
	rt.config = cfg
	rt.mu.Unlock()
	// 进程启动 + initialize 握手（最长约 5s）只持 rt 自身锁，不再占用 s.mu，
	// 其余插件的列表/设置/调用不会被一个慢插件阻塞。
	return rt.ensure()
}

func (s *PluginService) emitChanged() {
	s.emitPluginChanged(PluginChangeEvent{})
}

// emitPluginChanged 发送插件变更事件；空载荷表示全量刷新（语言切换/手动重载）。
func (s *PluginService) emitPluginChanged(ev PluginChangeEvent) {
	if s.app != nil {
		s.app.Event.Emit("plugins:changed", ev)
	}
}

// reapLoop 空闲 5 分钟的插件进程自动回收（按需激活）。
func (s *PluginService) reapLoop() {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		for _, pl := range s.plugins {
			if pl.rt == nil {
				continue
			}
			pl.rt.mu.Lock()
			idle := pl.rt.alive && !pl.manifest.KeepAlive && time.Since(pl.rt.lastUse) > 5*time.Minute
			pl.rt.mu.Unlock()
			if idle {
				pl.rt.stop()
			}
		}
		s.mu.Unlock()
	}
}

// ---------- 运行时 ----------

// macExtraPluginPathDirs 是 macOS GUI 启动（Finder/LaunchServices）时 PATH 通常不含的
// 常见工具目录。Finder 启动的 app 只继承 launchd 的最小 PATH
// （/usr/bin:/bin:/usr/sbin:/sbin），Homebrew 与 nodejs.org 安装的 node 常位于
// /opt/homebrew/bin 或 /usr/local/bin，若不补充，按需启动插件时会误报找不到 node。
var macExtraPluginPathDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin", "/opt/local/sbin"}

// mergePath 把 extra 中尚未出现的目录追加到 base PATH 末尾。
func mergePath(base string, extra []string) string {
	parts := make([]string, 0, len(extra)+1)
	seen := map[string]bool{}
	if base != "" {
		for _, p := range strings.Split(base, string(os.PathListSeparator)) {
			if p != "" && !seen[p] {
				parts = append(parts, p)
				seen[p] = true
			}
		}
	}
	for _, p := range extra {
		if p != "" && !seen[p] {
			parts = append(parts, p)
			seen[p] = true
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// findExecutableInDirs 在按优先级排列的绝对目录中查找可执行文件。
func findExecutableInDirs(name string, dirs []string) string {
	for _, dir := range dirs {
		cand := filepath.Join(dir, name)
		fi, err := os.Stat(cand)
		if err != nil || fi.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && fi.Mode()&0111 == 0 {
			continue
		}
		return cand
	}
	return ""
}

// resolvePluginCommand 解析插件入口命令：先走常规 LookPath；在 macOS 上失败时回退到
// 常见 Node/Homebrew 目录，避免 GUI 启动宿主时因最小 PATH 找不到 node。
func resolvePluginCommand(name string) string {
	if name == "" || strings.ContainsRune(name, os.PathSeparator) || strings.ContainsRune(name, '/') {
		return name
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if runtime.GOOS != "darwin" {
		return name
	}
	if p := findExecutableInDirs(name, macExtraPluginPathDirs); p != "" {
		return p
	}
	return name
}

// pluginChildEnv 返回插件子进程环境；macOS 下把常见工具目录补进 PATH，
// 让插件内部 spawn 的 node/工具在 GUI 启动场景也可解析。
func pluginChildEnv() []string {
	env := os.Environ()
	if runtime.GOOS != "darwin" {
		return env
	}
	pathVal := mergePath(os.Getenv("PATH"), macExtraPluginPathDirs)
	replaced := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + pathVal
			replaced = true
			break
		}
	}
	if !replaced {
		env = append(env, "PATH="+pathVal)
	}
	return env
}

func (r *pluginRuntime) ensure() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.alive {
		return nil
	}
	// 旧进程已判死但未收尸（readLoop 只标 alive=false，不 Kill/Wait/关句柄）：先停旧收尸，
	// 免崩溃重启循环泄漏 job/进程/管道句柄；ErrTooLong 误判时旧进程仍活，同样强杀收尸。
	_ = r.stopLocked()
	r.stderr.Reset()
	r.gen++
	myGen := r.gen

	cmd := exec.Command(resolvePluginCommand(r.manifest.Entry.Command), r.manifest.Entry.Args...)
	cmd.Dir = r.dir
	cmd.Env = append(pluginChildEnv(),
		"VRC_PLUGIN_ID="+r.manifest.ID,
		"VRC_PLUGIN_DIR="+r.dir,
	)
	cmd.SysProcAttr = pluginSysProcAttr()
	cmd.Stderr = &r.stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		// entry.command 不在 PATH（如 Linux 未装 Node.js）：给出可操作的安装指引，
		// 而非裸 exec 错误串。
		if errors.Is(err, exec.ErrNotFound) {
			return i18n.E("err.pluginNoRuntime", r.manifest.Entry.Command)
		}
		return i18n.E("err.pluginStart", err)
	}

	job := newProcessJob()
	if err := job.assign(cmd.Process); err != nil {
		// 未能加入 Job Object：关闭句柄并置空，stopLocked 会退化为直接 Kill 进程，
		// 避免「job 非空但杀不掉进程」的孤儿进程。
		job.close()
		job = processJob{}
	}
	// 挂起创建：入 job 后恢复主线程，此后创建的子进程都在 job 内，KILL_ON_JOB_CLOSE 可一并回收。
	if err := resumeProcess(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		job.close()
		_ = stdin.Close()
		return i18n.E("err.pluginStart", err)
	}

	r.cmd = cmd
	r.stdin = stdin
	r.job = job
	r.pending = map[int64]chan rpcResponse{}
	r.alive = true
	r.lastUse = time.Now()

	go r.readLoop(stdout, myGen)

	// 握手
	if _, err := r.callLocked("initialize", map[string]any{
		"apiVersion":  "1",
		"pluginId":    r.manifest.ID,
		"permissions": r.manifest.Permissions,
		"dir":         r.dir,
		"config":      r.config,
		"language":    i18n.Lang(),
	}, 5*time.Second); err != nil {
		_ = r.stopLocked()
		detail := strings.TrimSpace(r.stderr.String())
		if runes := []rune(detail); len(runes) > 400 {
			detail = string(runes[:400])
		}
		return i18n.E("err.pluginInit", err, detail)
	}
	log.Printf("[plugin] %s started", r.manifest.ID)
	return nil
}

func (r *pluginRuntime) readLoop(stdout io.Reader, myGen uint64) {
	scanner := bufio.NewScanner(stdout)
	// 上限 16MB：截屏类插件经 command.invoke 回传整屏 base64 图片（1MB 不够）。
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			preview := string(line)
			if r := []rune(preview); len(r) > 120 {
				preview = string(r[:120])
			}
			log.Printf("[plugin] non-protocol output ignored: %s", preview)
			continue
		}
		r.mu.Lock()
		if r.gen != myGen {
			// 已启动新进程：这是旧进程的 readLoop，立即退出，避免污染新 pending/误标死亡。
			r.mu.Unlock()
			return
		}
		ch, ok := r.pending[resp.ID]
		if ok {
			delete(r.pending, resp.ID)
		}
		r.mu.Unlock()
		if ok {
			select {
			case ch <- resp:
			default:
			}
			continue
		}
		// 插件→宿主主动请求（notify/ping）：处理后回包，并视为活跃。
		if resp.Method != "" && r.svc != nil {
			result, err := r.svc.handlePluginRequest(r, resp.Method, resp.Params)
			out := rpcResponse{ID: resp.ID}
			if err != nil {
				out.Error = err.Error()
			} else {
				out.Result, _ = json.Marshal(result)
			}
			line, merr := json.Marshal(out)
			r.mu.Lock()
			if merr == nil && r.alive && r.stdin != nil {
				_, _ = r.stdin.Write(append(line, '\n'))
			}
			r.lastUse = time.Now()
			r.mu.Unlock()
		}
	}
	if err := scanner.Err(); err != nil {
		// 例如单行 >1MB 触发 bufio.ErrTooLong：记录原因，避免静默把活进程标记为退出。
		log.Printf("[plugin] %s output read error: %v", r.manifest.ID, err)
	}

	r.mu.Lock()
	if r.gen != myGen {
		r.mu.Unlock()
		return
	}
	r.alive = false
	for id, ch := range r.pending {
		select {
		case ch <- rpcResponse{ID: id, Error: i18n.T("err.pluginExited")}:
		default:
		}
	}
	r.pending = map[int64]chan rpcResponse{}
	r.mu.Unlock()
}

func (r *pluginRuntime) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.callLocked(method, params, timeout)
}

func (r *pluginRuntime) callLocked(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if !r.alive {
		return nil, i18n.E("err.pluginNotRunning")
	}
	r.nextID++
	id := r.nextID
	ch := make(chan rpcResponse, 1)
	r.pending[id] = ch

	line, err := json.Marshal(rpcRequest{ID: id, Method: method, Params: params})
	if err != nil {
		delete(r.pending, id)
		return nil, err
	}
	if _, err := r.stdin.Write(append(line, '\n')); err != nil {
		delete(r.pending, id)
		return nil, err
	}
	r.lastUse = time.Now()
	r.mu.Unlock()
	defer r.mu.Lock()

	select {
	case resp := <-ch:
		if resp.Error != "" {
			return nil, errors.New(resp.Error)
		}
		return resp.Result, nil
	case <-time.After(timeout):
		delete(r.pending, id)
		return nil, i18n.E("err.pluginTimeout", method)
	}
}

func (r *pluginRuntime) stop() {
	_ = r.stopChecked()
}

// stopChecked 停止插件进程并等待其退出；超时返回错误（更新/卸载据此中止文件替换）。
func (r *pluginRuntime) stopChecked() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopLocked()
}

func (r *pluginRuntime) isAlive() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.alive
}

// waitRuntimeExit 等待进程退出，返回是否在超时前退出（测试可替换以模拟超时）。
var waitRuntimeExit = func(done <-chan struct{}, timeout time.Duration) bool {
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (r *pluginRuntime) stopLocked() error {
	if !r.alive && r.cmd == nil {
		return nil
	}
	r.alive = false
	if r.stdin != nil {
		_ = r.stdin.Close()
	}
	var done chan struct{}
	if r.cmd != nil {
		done = make(chan struct{})
		go func(c *exec.Cmd) {
			_ = c.Wait()
			close(done)
		}(r.cmd)
		// 关闭 stdin 后给插件短暂优雅退出机会（刷新状态、释放文件句柄）。
		_ = waitRuntimeExit(done, 200*time.Millisecond)
	}
	if r.job.empty() {
		if r.cmd != nil && r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
	} else {
		r.job.close() // KILL_ON_JOB_CLOSE：连同子进程一起结束
	}
	var stopErr error
	if done != nil {
		if !waitRuntimeExit(done, 3*time.Second) {
			stopErr = i18n.E("err.pluginStopTimeout", r.manifest.ID)
		}
	}
	r.cmd = nil
	r.stdin = nil
	// 先失败在途 RPC 等待者再置空：否则 callLocked 的 select 等到完整超时（30s）才返回
	for id, ch := range r.pending {
		select {
		case ch <- rpcResponse{ID: id, Error: i18n.T("err.pluginExited")}:
		default:
		}
	}
	r.pending = nil
	return stopErr
}
