package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"vrm-companion/llm"
	"vrm-companion/settings"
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

	app := application.New(application.Options{
		Name:        "vrm-companion",
		Description: "VRM 桌面伴侣 Agent",
		Services: []application.Service{
			application.NewService(llmSvc),
			application.NewService(winSvc),
			application.NewService(voiceSvc),
			application.NewService(cfgSvc),
			application.NewService(shortcutSvc),
			application.NewService(asrSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	appRef = app
	winSvc.app = app
	winSvc.cfg = cfg
	voiceSvc.app = app
	shortcutSvc.app = app

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "companion",
		Title:                      "VRM Companion",
		Width:                      cfg.Window.Width,
		Height:                     cfg.Window.Height,
		Frameless:                  true,
		AlwaysOnTop:                true,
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

	settingsWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "settings",
		Title:                      "设置 · VRM Companion",
		Width:                      420,
		Height:                     620,
		Frameless:                  true,
		AlwaysOnTop:                true,
		DisableResize:              true,
		DefaultContextMenuDisabled: true,
		BackgroundType:             application.BackgroundTypeTransparent,
		Hidden:                     true,
		Windows: application.WindowsWindow{
			HiddenOnTaskbar:                   true,
			DisableFramelessWindowDecorations: true,
			WindowDidMoveDebounceMS:           400,
		},
		URL: "/?window=settings",
	})
	winSvc.settingsWin = settingsWin

	panelWindows := application.WindowsWindow{
		HiddenOnTaskbar:                   true,
		DisableFramelessWindowDecorations: true,
		WindowDidMoveDebounceMS:           400,
	}
	chatWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "chat",
		Title:                      "对话 · VRM Companion",
		Width:                      420,
		Height:                     520,
		MinWidth:                   320,
		MinHeight:                  320,
		Frameless:                  true,
		AlwaysOnTop:                true,
		DefaultContextMenuDisabled: true,
		BackgroundType:             application.BackgroundTypeTransparent,
		Hidden:                     true,
		Windows:                    panelWindows,
		URL:                        "/?window=chat",
	})
	translateWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "translate",
		Title:                      "翻译 · VRM Companion",
		Width:                      440,
		Height:                     480,
		MinWidth:                   320,
		MinHeight:                  300,
		Frameless:                  true,
		AlwaysOnTop:                true,
		DefaultContextMenuDisabled: true,
		BackgroundType:             application.BackgroundTypeTransparent,
		Hidden:                     true,
		Windows:                    panelWindows,
		URL:                        "/?window=translate",
	})
	winSvc.chatWin = chatWin
	winSvc.translateWin = translateWin

	if cfg.Window.X != 0 || cfg.Window.Y != 0 {
		win.SetPosition(cfg.Window.X, cfg.Window.Y)
	}

	win.OnWindowEvent(events.Common.WindowDidMove, func(e *application.WindowEvent) {
		x, y := win.Position()
		cfg.Window.X = x
		cfg.Window.Y = y
		saveCfg()
	})

	trayMenu := application.NewMenu()
	trayMenu.Add("显示 / 隐藏").OnClick(func(ctx *application.Context) {
		winSvc.ToggleVisible()
	})
	trayMenu.Add("打开对话").OnClick(func(ctx *application.Context) {
		winSvc.ShowChat()
	})
	trayMenu.Add("打开设置").OnClick(func(ctx *application.Context) {
		winSvc.ShowSettings()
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
		win.SetIgnoreMouseEvents(!win.IsIgnoreMouseEvents())
		app.Event.Emit("ui:click-through-changed", win.IsIgnoreMouseEvents())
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
	tray.SetTooltip("VRM 桌面伴侣 · 双击显示/隐藏")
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
}
