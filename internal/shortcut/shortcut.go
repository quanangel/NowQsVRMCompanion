package shortcut

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/internal/window"
	"nowqsvrmcompanion/settings"
)

// ShortcutStatus 描述一个快捷键的注册结果。
type ShortcutStatus struct {
	Action      string `json:"action"`
	Accelerator string `json:"accelerator"`
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
}

// PluginTarget 描述一个插件快捷键目标（由 plugin 域映射，经 main 注入）。
type PluginTarget struct {
	ID          string
	Action      string // 空=默认动作；否则为 manifest 声明的动作 id
	Label       string
	Accelerator string
}

// ShortcutService 管理全局快捷键（注册/撤销/持久化）。
type ShortcutService struct {
	app        *application.App
	win        *window.WindowService
	cfg        *settings.Config
	save       func()
	mu         sync.Mutex
	fireMu     sync.Mutex
	lastFire   map[string]time.Time
	lastStatus []ShortcutStatus
	// 记录 151：Wayland portal 绑定失败待重试（ErrorHandler 标记，主窗获焦补偿）。
	portalRetry   bool
	portalRetryAt time.Time

	// PluginTargets/RunPluginAction 由 main 装配注入（避免 shortcut→plugin 包依赖）。
	PluginTargets   func() []PluginTarget
	RunPluginAction func(id, action string)
	// NotePortalError 由宿主 ErrorHandler 调用（记录 151）。
	NotePortalError func(error)
	// OnMainFocus 主窗获焦钩子（记录 151）。
	OnMainFocus func()
}

// LastShortcutStatuses 返回最近一次注册的结果（只读，用于启动时提示冲突）。
func (s *ShortcutService) LastShortcutStatuses() []ShortcutStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ShortcutStatus, len(s.lastStatus))
	copy(out, s.lastStatus)
	return out
}

func NewShortcutService(win *window.WindowService, cfg *settings.Config, save func()) *ShortcutService {
	s := &ShortcutService{win: win, cfg: cfg, save: save}
	s.NotePortalError = s.notePortalError
	s.OnMainFocus = s.onMainFocus
	return s
}

// Attach 由 main 装配期注入应用（避免导出方法进 bindings）。
func Attach(s *ShortcutService, app *application.App) { s.app = app }

// ApplyShortcuts 按当前配置（重新）注册全部快捷键，返回每个动作的结果。
func (s *ShortcutService) ApplyShortcuts() []ShortcutStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apply()
}

// SaveShortcuts 保存配置并立即重注册。
func (s *ShortcutService) SaveShortcuts(sc settings.ShortcutSettings) ([]ShortcutStatus, error) {
	sc.Normalize()
	s.mu.Lock()
	settings.Lock()
	s.cfg.Shortcuts = sc
	settings.Unlock()
	s.save()
	s.mu.Unlock()
	return s.ApplyShortcuts(), nil
}

// ResetShortcuts 恢复默认快捷键并立即重注册。
func (s *ShortcutService) ResetShortcuts() ([]ShortcutStatus, error) {
	s.mu.Lock()
	settings.Lock()
	s.cfg.Shortcuts = settings.Default().Shortcuts
	settings.Unlock()
	s.save()
	s.mu.Unlock()
	return s.ApplyShortcuts(), nil
}

// guard 对同一动作做 500ms 防抖，避免按键重复触发造成状态抖动。
func (s *ShortcutService) guard(action string, fn func()) func() {
	return func() {
		s.fireMu.Lock()
		if s.lastFire == nil {
			s.lastFire = map[string]time.Time{}
		}
		if t, ok := s.lastFire[action]; ok && time.Since(t) < 500*time.Millisecond {
			s.fireMu.Unlock()
			return
		}
		s.lastFire[action] = time.Now()
		s.fireMu.Unlock()
		fn()
	}
}

func (s *ShortcutService) apply() []ShortcutStatus {
	_ = s.app.GlobalShortcut.UnregisterAll()

	sc := s.cfg.Shortcuts
	sc.Normalize()
	if !sc.Enabled {
		return []ShortcutStatus{}
	}

	var out []ShortcutStatus
	// 记录 151：Wayland portal 后端两大约束——
	// ①CreateSession 需 app id（进程 cgroup 须 app-*.scope，仅桌面双击启动才有）；
	//   SSH/终端启动无 app id→NotAllowed，且 Wails worker 一次性（sync.Once）死亡后
	//   永不恢复→此时干脆不 Register，保住 worker 并落明确状态。
	// ②BindShortcuts 走系统授权弹窗，仅焦点 app 可弹→启动即注册必被拒；
	//   失败经 ErrorHandler→notePortalError 标记，主窗获焦时 onMainFocus 重试。
	portalBlocked := waylandSession() && !portalAppIDPresent()
	if portalBlocked {
		log.Printf("[shortcut] wayland portal: no app-id cgroup (desktop launch required); registration skipped")
	}
	register := func(action, accel string, fn func()) {
		if accel == "" {
			return
		}
		if portalBlocked {
			out = append(out, ShortcutStatus{Action: action, Accelerator: accel, OK: false,
				Error: "Wayland 全局快捷键需桌面双击启动（portal 需 app id）；SSH/终端启动不支持"})
			return
		}
		err := s.app.GlobalShortcut.Register(accel, fn)
		status := ShortcutStatus{Action: action, Accelerator: accel, OK: err == nil}
		if err != nil {
			status.Error = err.Error()
		}
		out = append(out, status)
	}

	register("toggleVisible", sc.ToggleVisible, s.guard("toggleVisible", func() {
		s.win.ToggleVisible()
	}))

	register("openChat", sc.OpenChat, s.guard("openChat", func() {
		s.win.ToggleChat()
	}))

	register("openTranslate", sc.OpenTranslate, s.guard("openTranslate", func() {
		s.win.ToggleTranslate()
	}))

	register("openSettings", sc.OpenSettings, s.guard("openSettings", func() {
		s.win.ShowSettings()
	}))

	register("toggleClickThrough", sc.ToggleClickThrough, s.guard("toggleClickThrough", func() {
		if window.MainWindow(s.win) == nil {
			return
		}
		s.win.SetClickThrough(!s.win.IsClickThrough())
	}))

	register("voiceInput", sc.VoiceInput, s.guard("voiceInput", func() {
		s.win.Show()
		s.app.Event.Emit("ui:voice-input", struct{}{})
	}))

	register("palette", sc.Palette, s.guard("palette", func() {
		s.win.TogglePalette()
	}))

	register("translateClipboard", sc.TranslateClipboard, s.guard("translateClipboard", func() {
		s.app.Event.Emit("ui:translate-clipboard", struct{}{})
	}))

	// 插件专属快捷键：默认动作（有面板打开面板，否则首个命令）+ 声明的动作快捷键。
	if s.PluginTargets != nil {
		for _, t := range s.PluginTargets() {
			target := t
			key := "plugin:" + target.ID
			if target.Action != "" {
				key += ":" + target.Action
			}
			register(key, target.Accelerator, s.guard(key, func() {
				// 同步执行：窗口操作须在主线程（Wails 建窗后台 goroutine 静默失败）；
				// 命令 RPC 在 runAction 内部自行起 goroutine，不阻塞主线程。
				if s.RunPluginAction != nil {
					s.RunPluginAction(target.ID, target.Action)
				}
			}))
		}
	}

	if waylandSession() && !portalBlocked && len(out) > 0 {
		log.Printf("[shortcut] wayland portal: app-id present, %d shortcuts requested (bind dialog may need focus retry)", len(out))
	}
	if len(out) > 0 {
		failures := make([]string, 0)
		for _, st := range out {
			if !st.OK {
				failures = append(failures, fmt.Sprintf("%s(%s)", st.Action, st.Accelerator))
			}
		}
		if len(failures) > 0 {
			// 仅记录，前端通过返回值展示
			log.Printf("[shortcut] register failed: %s", strings.Join(failures, ", "))
		}
	}
	s.lastStatus = out
	return out
}

// notePortalError 由宿主 ErrorHandler 钩子调用（记录 151）：Wails portal 后端的
// register() 恒返回 nil（异步绑定），真实失败只走 app.handleError（默认 Logger 为
// io.Discard，静默吞掉）。这里标记待重试；用户主动取消（response 1）不自动重试
// （设置页可手动重注册），其余失败（弹窗被拒 response 2 / 会话失败）等主窗获焦补偿。
func (s *ShortcutService) notePortalError(err error) {
	msg := err.Error()
	if !strings.Contains(msg, "global shortcuts:") {
		return
	}
	s.mu.Lock()
	s.portalRetry = !strings.Contains(msg, "response 1")
	s.mu.Unlock()
}

// onMainFocus 主窗获焦钩子（记录 151）：portal 授权弹窗仅焦点 app 可弹，
// 启动时绑定被拒后在此补偿重试（3s 冷却防抖，避免焦点抖动连环弹窗）。
func (s *ShortcutService) onMainFocus() {
	s.mu.Lock()
	retry := s.portalRetry && time.Since(s.portalRetryAt) >= 3*time.Second
	if retry {
		s.portalRetry = false
		s.portalRetryAt = time.Now()
	}
	s.mu.Unlock()
	if retry {
		log.Printf("[shortcut] main window focused; retrying portal bind")
		s.ApplyShortcuts()
	}
}

// waylandSession 与 Wails isWaylandSession 同口径（XDG_SESSION_TYPE 优先，
// 否则 WAYLAND_DISPLAY），保证门控与后端选择一致（X11 走 XGrabKey 不受影响）。
func waylandSession() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	switch strings.ToLower(os.Getenv("XDG_SESSION_TYPE")) {
	case "wayland":
		return true
	case "x11":
		return false
	}
	return os.Getenv("WAYLAND_DISPLAY") != ""
}

// portalAppIDPresent 检查进程 cgroup 是否 app-*.scope（GNOME 桌面双击启动）或
// snap.*.scope——xdg-desktop-portal 据此解析 app id；GlobalShortcuts CreateSession
// 无 app id 直接 NotAllowed（实机 SSH 探针实证），且 Wails worker 一次性死亡。
func portalAppIDPresent() bool {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, ".scope") &&
			(strings.Contains(line, "/app-") || strings.Contains(line, "/snap.")) {
			return true
		}
	}
	return false
}
