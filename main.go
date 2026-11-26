package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIcon []byte

func main() {
	cfg, err := settings.Load()
	if err != nil {
		log.Printf("加载配置失败，使用默认配置: %v", err)
		cfg = settings.Default()
	}
	saveCfg := func() {
		if err := settings.Save(cfg); err != nil {
			log.Printf("保存配置失败: %v", err)
		}
	}

	modelsDir := filepath.Join(settings.ConfigDir(), "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		log.Printf("创建模型目录失败: %v", err)
	}

	if cfg.Autostart {
		_ = setAutostart(true) // 刷新启动项里的可执行文件路径
	}

	pluginsDir := filepath.Join(settings.ConfigDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		log.Printf("创建插件目录失败: %v", err)
	}
	skillsDir := filepath.Join(settings.ConfigDir(), "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		log.Printf("创建技能目录失败: %v", err)
	}

	var appRef *application.App
	gateway := llm.NewGateway(&cfg.LLM, saveCfg, func(name string, data any) {
		if appRef != nil {
			appRef.Event.Emit(name, data)
		}
	})

	llmSvc := &LLMService{gw: gateway}
	winSvc := &WindowService{}
	voiceSvc := &VoiceService{cfg: cfg}
	cfgSvc := NewConfigService(cfg, saveCfg, modelsDir)
	shortcutSvc := NewShortcutService(winSvc, cfg, saveCfg)
	asrSvc := NewAsrService(cfg, gateway)
	pluginSvc := NewPluginService(nil, cfg, saveCfg, pluginsDir)
	pluginSvc.win = winSvc
	pluginSvc.shortcuts = shortcutSvc
	shortcutSvc.plugins = pluginSvc
	skillSvc := NewSkillService(cfg, saveCfg, skillsDir)
	webSearchSvc := NewWebSearchService(cfg, saveCfg)
	sessionSvc := NewSessionService(settings.ConfigDir())
	clipboardSvc := &ClipboardService{}
	searchSvc := NewSearchService()

	app := application.New(application.Options{
		Name:        "NowQsVRMCompanion",
		Description: "VRM 桌面伴侣 Agent",
		Services: []application.Service{
			application.NewService(llmSvc),
			application.NewService(winSvc),
			application.NewService(voiceSvc),
			application.NewService(cfgSvc),
			application.NewService(shortcutSvc),
			application.NewService(asrSvc),
			application.NewService(pluginSvc),
			application.NewService(skillSvc),
			application.NewService(webSearchSvc),
			application.NewService(sessionSvc),
			application.NewService(clipboardSvc),
			application.NewService(searchSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	appRef = app
	winSvc.app = app
	winSvc.cfg = cfg
	winSvc.save = saveCfg
	voiceSvc.app = app
	shortcutSvc.app = app
	pluginSvc.app = app
	llmSvc.plugins = pluginSvc
	llmSvc.skills = skillSvc
	llmSvc.web = webSearchSvc
	gateway.SetHook(pluginSvc.DispatchEvent)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		pluginSvc.DispatchStartup()
	}()
	go func() {
		time.Sleep(3 * time.Second)
		searchSvc.Warmup()
	}()

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "companion",
		Title:                      "NowQsVRMCompanion",
		Width:                      cfg.Window.Width,
		Height:                     cfg.Window.Height,
		Frameless:                  true,
		AlwaysOnTop:                cfg.UI.MainAlwaysOnTop,
		DisableResize:              true,
		DefaultContextMenuDisabled: true,
		BackgroundType:             application.BackgroundTypeTransparent,
		Windows: application.WindowsWindow{
			HiddenOnTaskbar:                   true,
			DisableFramelessWindowDecorations: true,
			WindowDidMoveDebounceMS:           400,
		},
		URL: "/",
	})
	winSvc.win = win
	if cfg.UI.ClickThrough {
		win.SetIgnoreMouseEvents(true)
	}

	if cfg.Window.X != 0 || cfg.Window.Y != 0 {
		win.SetPosition(cfg.Window.X, cfg.Window.Y)
	}

	win.OnWindowEvent(events.Common.WindowDidMove, func(e *application.WindowEvent) {
		x, y := win.Position()
		settings.Lock()
		cfg.Window.X = x
		cfg.Window.Y = y
		settings.Unlock()
		saveCfg()
	})

	trayMenu := application.NewMenu()
	trayMenu.Add("显示 / 隐藏").OnClick(func(ctx *application.Context) {
		winSvc.ToggleVisible()
	})
	trayMenu.Add("打开对话").OnClick(func(ctx *application.Context) {
		winSvc.ShowChat()
	})
	trayMenu.Add("命令面板").OnClick(func(ctx *application.Context) {
		winSvc.ShowPalette()
	})
	trayMenu.Add("打开设置").OnClick(func(ctx *application.Context) {
		winSvc.ShowSettings()
	})
	trayMenu.Add("插件管理").OnClick(func(ctx *application.Context) {
		winSvc.ShowPlugins()
	})
	trayMenu.Add("技能管理").OnClick(func(ctx *application.Context) {
		winSvc.ShowSkills()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("切换 本地/云端 通道").OnClick(func(ctx *application.Context) {
		state := gateway.GetState()
		target := "cloud"
		if state.ActiveKind == "cloud" {
			target = "local"
		}
		if err := gateway.SetChannel(target); err != nil {
			log.Printf("切换通道失败: %v", err)
		} else {
			app.Event.Emit("ui:channel-changed", gateway.GetState())
			app.Event.Emit("config:changed", struct{}{})
		}
	})
	trayMenu.Add("开启 / 关闭 点击穿透").OnClick(func(ctx *application.Context) {
		winSvc.SetClickThrough(!winSvc.IsClickThrough())
	})
	trayMenu.Add("重置位置").OnClick(func(ctx *application.Context) {
		app.Event.Emit("ui:reset-position")
	})
	trayMenu.AddSeparator()
	trayMenu.Add("退出").OnClick(func(ctx *application.Context) {
		app.Quit()
	})

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("NowQsVRMCompanion · 双击显示/隐藏")
	tray.SetMenu(trayMenu)
	tray.OnDoubleClick(func() {
		winSvc.ToggleVisible()
	})

	startGazeLoop(app, win)
	startIdleLoop(app, cfg)
	shortcutSvc.ApplyShortcuts()

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
	pluginSvc.StopAll()
}
