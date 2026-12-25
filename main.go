package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/agent"
	"nowqsvrmcompanion/internal/clipboard"
	"nowqsvrmcompanion/internal/config"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/internal/plugin"
	"nowqsvrmcompanion/internal/search"
	"nowqsvrmcompanion/internal/session"
	"nowqsvrmcompanion/internal/shortcut"
	"nowqsvrmcompanion/internal/skill"
	"nowqsvrmcompanion/internal/updater"
	"nowqsvrmcompanion/internal/voice"
	"nowqsvrmcompanion/internal/websearch"
	"nowqsvrmcompanion/internal/window"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

func main() {
	// 记录 135：曾默认 GSK_RENDERER=gl / WEBKIT_DISABLE_DMABUF_RENDERER=1 绕全屏黑屏，
	// 实机复测无效（gl 另致 Intel+NVIDIA 双显卡机 MESA DRI2 失败）→回滚随系统默认；
	// 黑屏改由创建期全屏（services.go StartState）+ 选区 canvas opacity 破 opaque region 治。
	// 记录 138：远程黑取证闭环＝RustDesk 客户端捕获缺陷（本机 VAAPI/dmabuf 硬件栈坏，
	// Intel+NVIDIA 无驱动，其 hwcodec 日志实锤）；本地/portal 单发/mutter 持续录屏三路径
	// 合成均正常（24 变体 harness 全红）。dmabuf 禁用实验无效→回滚，app 无 bug（DEVELOPMENT 138）。
	// 记录 131：双击启动无终端，崩溃/退出无从取证→落盘 app.log（applog.go）；
	// linux 另把原生 stdout/stderr 重定向入日志（GTK/WebKit 崩溃输出可取证）。
	logFile := platform.SetupAppLog()
	if logFile != nil {
		defer logFile.Close()
		platform.RedirectNativeOutput(logFile)
	}
	log.Printf("nowqs build-135 applog exe=%s args=%v", os.Args[0], os.Args[1:])
	log.Printf("env DISPLAY=%q WAYLAND_DISPLAY=%q XDG_RUNTIME_DIR=%q XDG_SESSION_TYPE=%q GDK_BACKEND=%q GSK_RENDERER=%q GDK_DEBUG=%q WEBKIT_DISABLE_DMABUF_RENDERER=%q",
		os.Getenv("DISPLAY"), os.Getenv("WAYLAND_DISPLAY"), os.Getenv("XDG_RUNTIME_DIR"),
		os.Getenv("XDG_SESSION_TYPE"), os.Getenv("GDK_BACKEND"), os.Getenv("GSK_RENDERER"), os.Getenv("GDK_DEBUG"), os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER"))
	// mac 真机排障标记：终端运行时可见，确证跑的是含透明修复的构建（记录 126）。
	if runtime.GOOS == "darwin" {
		log.Printf("nowqs build-126 mac-transparent-fix (Mac.Backdrop=transparent + private_mac_apis)")
	}
	// 主程序更新辅助模式：旧主进程退出后由独立副本完成替换并重启新版本，不初始化窗口/配置。
	if handled, code := updater.RunApplyIfRequested(os.Args[1:]); handled {
		if logFile != nil {
			_ = logFile.Close()
		}
		os.Exit(code)
	}
	cfg, err := settings.Load()
	if err != nil {
		log.Printf("load config failed, using defaults: %v", err)
		cfg = settings.Default()
	}
	saveCfg := func() {
		if err := settings.Save(cfg); err != nil {
			log.Printf("save config failed: %v", err)
		}
	}

	modelsDir := filepath.Join(settings.ConfigDir(), "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		log.Printf("create models dir failed: %v", err)
	}
	motionsDir := filepath.Join(settings.ConfigDir(), "motions")
	if err := os.MkdirAll(motionsDir, 0o755); err != nil {
		log.Printf("create motions dir failed: %v", err)
	}

	if cfg.Autostart {
		_ = platform.SetAutostart(true) // 刷新启动项里的可执行文件路径
	}

	pluginsDir := filepath.Join(settings.ConfigDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		log.Printf("create plugins dir failed: %v", err)
	}
	skillsDir := filepath.Join(settings.ConfigDir(), "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		log.Printf("create skills dir failed: %v", err)
	}

	var appRef *application.App
	gateway := llm.NewGateway(&cfg.LLM, saveCfg, func(name string, data any) {
		if appRef != nil {
			appRef.Event.Emit(name, data)
		}
	})

	winSvc := &window.WindowService{}
	voiceSvc := voice.NewVoiceService(cfg)
	cfgSvc := config.NewConfigService(cfg, saveCfg, modelsDir, motionsDir)
	i18n.SetResolver(cfgSvc.EffectiveLanguage)
	shortcutSvc := shortcut.NewShortcutService(winSvc, cfg, saveCfg)
	asrSvc := voice.NewAsrService(cfg, gateway)
	pluginSvc := plugin.NewPluginService(cfg, saveCfg, pluginsDir)
	skillSvc := skill.NewSkillService(cfg, saveCfg, skillsDir, builtinSkillsFS)
	webSearchSvc := websearch.NewWebSearchService(cfg, saveCfg)
	llmSvc := agent.NewLLMService(gateway, pluginSvc, skillSvc, webSearchSvc)
	sessionSvc := session.NewSessionService(settings.ConfigDir())
	clipboardSvc := &clipboard.ClipboardService{}
	searchSvc := search.NewSearchService()
	updateSvc := updater.NewService(cfg, saveCfg)

	app := application.New(application.Options{
		Name:        "NowQsVRMCompanion",
		Description: "VRM desktop companion agent",
		// 记录 151：Wails 默认 Logger 是 io.Discard——portal 快捷键绑定失败等内部
		// 错误被静默吞掉（实机 app.log 零痕迹）。统一落 app.log，并通知快捷键
		// 服务标记「主窗获焦时补偿重试」（Wayland 授权弹窗仅焦点 app 可弹）。
		ErrorHandler: func(err error) {
			log.Printf("wails error: %v", err)
			shortcutSvc.NotePortalError(err)
		},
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
			application.NewService(updateSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	appRef = app
	window.Attach(winSvc, app, cfg, saveCfg)
	voiceSvc.App = app
	shortcut.Attach(shortcutSvc, app)
	updater.Attach(updateSvc, func(name string, data any) {
		app.Event.Emit(name, data)
	}, func() {
		app.Quit()
	})
	plugin.Attach(pluginSvc, app, winSvc, shortcutSvc)
	shortcutSvc.PluginTargets = func() []shortcut.PluginTarget {
		targets := plugin.ShortcutTargets(pluginSvc)
		out := make([]shortcut.PluginTarget, len(targets))
		for i, t := range targets {
			out[i] = shortcut.PluginTarget{ID: t.ID, Action: t.Action, Label: t.Label, Accelerator: t.Accelerator}
		}
		return out
	}
	shortcutSvc.RunPluginAction = func(id, action string) {
		plugin.RunShortcutAction(pluginSvc, id, action)
	}
	gateway.SetHook(pluginSvc.DispatchEvent)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		pluginSvc.DispatchStartup()
	}()
	// 记录 212：macOS 启动即预热搜索索引会遍历 ~/Desktop、~/Documents、~/Downloads，
	// 触发系统 TCC「访问桌面/文稿/下载文件夹」权限弹窗；darwin 改为首次搜索时按需建立
	// 索引（Search() 在未加载时自行 Refresh），Windows/Linux 仍保持启动预热。
	if runtime.GOOS != "darwin" {
		go func() {
			time.Sleep(3 * time.Second)
			searchSvc.Warmup()
		}()
	}

	// 记录 177：主窗按持久化状态恢复尺寸/位置与开启状态。
	// 旧配置缺 open 字段时 Default 的 Open=true 在 Unmarshal 中保留，主窗仍默认显示。
	mainW, mainH := cfg.Window.Width, cfg.Window.Height
	if mainW <= 0 {
		mainW = 400
	}
	if mainH <= 0 {
		mainH = 640
	}
	mainOpts := application.WebviewWindowOptions{
		Name:                       "companion",
		Title:                      "NowQsVRMCompanion",
		Width:                      mainW,
		Height:                     mainH,
		Frameless:                  true,
		AlwaysOnTop:                cfg.UI.MainAlwaysOnTop,
		DisableResize:              true,
		DefaultContextMenuDisabled: true,
		Hidden:                     !cfg.Window.Open,
		BackgroundType:             application.BackgroundTypeTransparent,
		Windows: application.WindowsWindow{
			HiddenOnTaskbar:                   true,
			DisableFramelessWindowDecorations: true,
			WindowDidMoveDebounceMS:           400,
		},
		// macOS：darwin 后端忽略 BackgroundType，透明须显式 Mac.Backdrop；
		// 构建带 private_mac_apis tag（见 scripts/build-mac-cross.sh）。
		Mac: application.MacWindow{Backdrop: application.MacBackdropTransparent},
		URL: "/",
	}
	if cfg.Window.Positioned || cfg.Window.X != 0 || cfg.Window.Y != 0 {
		mainOpts.InitialPosition = application.WindowXY
		mainOpts.X = cfg.Window.X
		mainOpts.Y = cfg.Window.Y
	}
	win := app.Window.NewWithOptions(mainOpts)
	window.SetMainWindow(winSvc, win)
	if cfg.UI.ClickThrough {
		win.SetIgnoreMouseEvents(true)
	}
	// 记录 191：主窗透明区域自动穿透（前端上报交互掩码；手动整窗穿透仍由 ClickThrough 控制）。
	platform.SetMainClickThrough(cfg.UI.ClickThrough)
	platform.StartMainHitRegion(win)

	// 记录 126：mac 真机白底排障——运行时诊断+强制透明（其他平台空实现）。
	platform.HookMacTransparency(win, "main")

	// 记录 131：主窗 show/hide 落日志——排查「主界面退出但子界面还在」（区分隐藏/崩溃/残留）。
	win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		log.Printf("main window show")
		// Linux GTK4：Wails setTransparent() 为空实现，window 节点保留主题背景色→整窗不透明。
		// 窗口显示后在主线程注入 display 级 CSS 清背景（transparent_linux.go；其他平台空实现）。
		if runtime.GOOS == "linux" {
			application.InvokeSync(platform.ApplyLinuxTransparentCSS)
			application.InvokeSync(platform.RefreshMainHitRegion)
		}
	})
	win.OnWindowEvent(events.Common.WindowHide, func(*application.WindowEvent) {
		log.Printf("main window hide")
	})
	// 记录 151：主窗获焦→补偿重试 Wayland portal 快捷键绑定（授权弹窗仅焦点 app 可弹，
	// 启动即注册必被拒；失败经 ErrorHandler→notePortalError 标记后在此重试）。
	win.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		shortcutSvc.OnMainFocus()
	})

	// 托盘菜单按当前语言构建；语言切换时经 SetMenu 重建（Wails 支持重设）。
	buildTrayMenu := func() *application.Menu {
		m := application.NewMenu()
		m.Add(i18n.T("tray.showHide")).OnClick(func(ctx *application.Context) {
			winSvc.ToggleVisible()
		})
		m.Add(i18n.T("tray.openChat")).OnClick(func(ctx *application.Context) {
			winSvc.ShowChat()
		})
		m.Add(i18n.T("tray.palette")).OnClick(func(ctx *application.Context) {
			winSvc.ShowPalette()
		})
		m.Add(i18n.T("tray.openSettings")).OnClick(func(ctx *application.Context) {
			winSvc.ShowSettings()
		})
		m.Add(i18n.T("tray.plugins")).OnClick(func(ctx *application.Context) {
			winSvc.ShowPlugins()
		})
		m.Add(i18n.T("tray.skills")).OnClick(func(ctx *application.Context) {
			winSvc.ShowSkills()
		})
		m.AddSeparator()
		m.Add(i18n.T("tray.toggleChannel")).OnClick(func(ctx *application.Context) {
			state := gateway.GetState()
			target := "cloud"
			if state.ActiveKind == "cloud" {
				target = "local"
			}
			if err := gateway.SetChannel(target); err != nil {
				log.Printf("switch channel failed: %v", err)
			} else {
				app.Event.Emit("ui:channel-changed", gateway.GetState())
				app.Event.Emit("config:changed", struct{}{})
			}
		})
		m.Add(i18n.T("tray.clickThrough")).OnClick(func(ctx *application.Context) {
			winSvc.SetClickThrough(!winSvc.IsClickThrough())
		})
		m.Add(i18n.T("tray.resetPos")).OnClick(func(ctx *application.Context) {
			app.Event.Emit("ui:reset-position")
		})
		m.AddSeparator()
		m.Add(i18n.T("tray.quit")).OnClick(func(ctx *application.Context) {
			log.Printf("quit requested via tray")
			app.Quit()
		})
		return m
	}

	tray := app.SystemTray.New()
	if runtime.GOOS == "windows" {
		tray.SetIcon(trayIconICO)
	} else {
		tray.SetIcon(trayIconPNG)
	}
	tray.SetTooltip(i18n.T("tray.tooltip"))
	tray.SetMenu(buildTrayMenu())
	tray.OnDoubleClick(func() {
		winSvc.ToggleVisible()
	})

	// 语言切换：重建托盘/窗口标题，重解析插件清单双语文案，向运行中插件广播，并通知前端刷新。
	cfgSvc.SetLanguageChangeHook(func() {
		tray.SetTooltip(i18n.T("tray.tooltip"))
		tray.SetMenu(buildTrayMenu())
		winSvc.RefreshTitles()
		pluginSvc.RefreshLanguage()
		pluginSvc.BroadcastLanguage()
		app.Event.Emit("config:changed", struct{}{})
	})

	platform.StartGazeLoop(app, win)
	platform.StartIdleLoop(app, cfg)
	shortcutSvc.ApplyShortcuts()

	// 记录 177：退出前快照全部窗口位置/尺寸/开启状态；启动后按快照恢复面板与插件窗口。
	app.OnShutdown(winSvc.Snapshot)
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			// 等窗口子系统与显示器缓存就绪后再重建面板窗口。
			time.Sleep(300 * time.Millisecond)
			winSvc.RestoreWindows()
		}()
		go func() {
			// 启动后延迟自动检查更新：默认开启、每 24 小时最多一次，失败静默。
			time.Sleep(5 * time.Second)
			updateSvc.AutoCheck()
		}()
	})

	runErr := app.Run()
	// 记录 131：退出原因落日志（正常退出/错误），双击场景事后可查。
	log.Printf("==== app exit pid=%d err=%v ====", os.Getpid(), runErr)
	pluginSvc.StopAll()
	if runErr != nil {
		os.Exit(1)
	}
}
