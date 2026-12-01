package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/settings"
)

// ShortcutStatus 描述一个快捷键的注册结果。
type ShortcutStatus struct {
	Action      string `json:"action"`
	Accelerator string `json:"accelerator"`
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
}

// ShortcutService 管理全局快捷键（注册/撤销/持久化）。
type ShortcutService struct {
	app        *application.App
	win        *WindowService
	plugins    *PluginService
	cfg        *settings.Config
	save       func()
	mu         sync.Mutex
	fireMu     sync.Mutex
	lastFire   map[string]time.Time
	lastStatus []ShortcutStatus
}

// LastShortcutStatuses 返回最近一次注册的结果（只读，用于启动时提示冲突）。
func (s *ShortcutService) LastShortcutStatuses() []ShortcutStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ShortcutStatus, len(s.lastStatus))
	copy(out, s.lastStatus)
	return out
}

func NewShortcutService(win *WindowService, cfg *settings.Config, save func()) *ShortcutService {
	return &ShortcutService{win: win, cfg: cfg, save: save}
}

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
	register := func(action, accel string, fn func()) {
		if accel == "" {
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
		if s.win.win == nil {
			return
		}
		s.win.SetClickThrough(!s.win.win.IsIgnoreMouseEvents())
	}))

	register("voiceInput", sc.VoiceInput, s.guard("voiceInput", func() {
		if s.win.win != nil {
			s.win.win.Show()
		}
		s.app.Event.Emit("ui:voice-input", struct{}{})
	}))

	register("palette", sc.Palette, s.guard("palette", func() {
		s.win.TogglePalette()
	}))

	register("translateClipboard", sc.TranslateClipboard, s.guard("translateClipboard", func() {
		s.app.Event.Emit("ui:translate-clipboard", struct{}{})
	}))

	// 插件专属快捷键：默认动作（有面板打开面板，否则首个命令）+ 声明的动作快捷键。
	if s.plugins != nil {
		for _, t := range s.plugins.shortcutTargets() {
			target := t
			key := "plugin:" + target.ID
			if target.Action != "" {
				key += ":" + target.Action
			}
			register(key, target.Accelerator, s.guard(key, func() {
				// 同步执行：窗口操作须在主线程（Wails 建窗后台 goroutine 静默失败）；
				// 命令 RPC 在 runAction 内部自行起 goroutine，不阻塞主线程。
				s.plugins.runShortcutAction(target.ID, target.Action)
			}))
		}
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
