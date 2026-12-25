package settings

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestVoiceLegacyMigration(t *testing.T) {
	legacy := []byte(`{"ttsEnabled":true,"volume":100,"voiceName":"Microsoft Huihui Desktop"}`)
	var vs VoiceSettings
	if err := json.Unmarshal(legacy, &vs); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	vs.Normalize()

	if vs.SAPI.VoiceName != "Microsoft Huihui Desktop" {
		t.Fatalf("legacy voiceName not migrated: %q", vs.SAPI.VoiceName)
	}
	if vs.Provider != "sapi" {
		t.Fatalf("provider default: %q", vs.Provider)
	}
	if vs.Volume != 100 {
		t.Fatalf("volume: %d", vs.Volume)
	}
	if vs.OpenAI.Model != "tts-1" || vs.OpenAI.Voice != "alloy" {
		t.Fatalf("openai defaults: %+v", vs.OpenAI)
	}
	if vs.Voicevox.URL != "http://127.0.0.1:50021" {
		t.Fatalf("voicevox default url: %q", vs.Voicevox.URL)
	}
}

func TestVoiceNewSchema(t *testing.T) {
	data := []byte(`{"ttsEnabled":false,"provider":"voicevox","volume":60,"sapi":{"voiceName":"A"},"openai":{"baseUrl":"http://x","apiKey":"enc","model":"m","voice":"v"},"voicevox":{"url":"http://y","styleId":3,"styleName":"z"}}`)
	var vs VoiceSettings
	if err := json.Unmarshal(data, &vs); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	vs.Normalize()
	if vs.Provider != "voicevox" || vs.Volume != 60 || vs.SAPI.VoiceName != "A" || vs.Voicevox.StyleID != 3 {
		t.Fatalf("unexpected: %+v", vs)
	}
}

func TestPersonaNormalize(t *testing.T) {
	var p PersonaSettings
	p.Normalize()
	if p.Name != DefaultPersonaName || p.Personality != DefaultPersonaPersonality {
		t.Fatalf("empty persona should fall back to defaults: %+v", p)
	}

	p = PersonaSettings{Name: "  阿伴  ", Personality: "你活泼爱笑。", Extra: " 喜欢晴天 "}
	p.Normalize()
	if p.Name != "阿伴" || p.Extra != "喜欢晴天" {
		t.Fatalf("trim failed: %+v", p)
	}

	long := make([]rune, 5000)
	for i := range long {
		long[i] = '伴'
	}
	p = PersonaSettings{Name: string(long), Personality: string(long), Extra: string(long)}
	p.Normalize()
	if len([]rune(p.Name)) != 20 || len([]rune(p.Personality)) != 300 || len([]rune(p.Extra)) != 2000 {
		t.Fatalf("rune limits not applied: %d %d %d", len([]rune(p.Name)), len([]rune(p.Personality)), len([]rune(p.Extra)))
	}
}

func TestUIChatTopmostAndChatWindowDefaults(t *testing.T) {
	cfg := Default()
	if cfg.UI.ChatAlwaysOnTop {
		t.Fatal("chat window should default to not always-on-top")
	}
	if cfg.UI.MainAlwaysOnTop || cfg.UI.ClickThrough {
		t.Fatalf("main window should default to not always-on-top without click-through: %+v", cfg.UI)
	}
	if cfg.ChatWindow.Width != 0 || cfg.ChatWindow.Height != 0 {
		t.Fatalf("chat geometry should default to zero (unsaved): %+v", cfg.ChatWindow)
	}
	// 旧配置缺字段时保留默认值（Load 以 Default 为基底合并）。
	if err := json.Unmarshal([]byte(`{"ui":{"openAtCursor":false}}`), cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if cfg.UI.ChatAlwaysOnTop || cfg.UI.MainAlwaysOnTop || cfg.UI.OpenAtCursor || cfg.UI.ClickThrough {
		t.Fatalf("legacy ui merge failed: %+v", cfg.UI)
	}
	// 显式置顶仍需保留，不被默认值覆盖。
	cfg = Default()
	if err := json.Unmarshal([]byte(`{"ui":{"chatAlwaysOnTop":true,"mainAlwaysOnTop":true}}`), cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !cfg.UI.ChatAlwaysOnTop || !cfg.UI.MainAlwaysOnTop {
		t.Fatalf("explicit topmost flags should be preserved: %+v", cfg.UI)
	}
}

func TestUIThemeNormalize(t *testing.T) {
	cfg := Default()
	if cfg.UI.Theme != "light" {
		t.Fatalf("theme should default to light: %q", cfg.UI.Theme)
	}
	u := UISettings{Theme: "dark"}
	u.Normalize()
	if u.Theme != "dark" {
		t.Fatalf("dark should be kept: %q", u.Theme)
	}
	for _, bad := range []string{"", "blue", "LIGHT"} {
		u = UISettings{Theme: bad}
		u.Normalize()
		if u.Theme != "light" {
			t.Fatalf("invalid theme %q should fall back to light: %q", bad, u.Theme)
		}
	}
}

func TestUILanguageNormalize(t *testing.T) {
	cfg := Default()
	if cfg.UI.Language != "auto" {
		t.Fatalf("language should default to auto: %q", cfg.UI.Language)
	}
	for _, ok := range []string{"zh", "en", "auto"} {
		u := UISettings{Language: ok}
		u.Normalize()
		if u.Language != ok {
			t.Fatalf("%q should be kept: %q", ok, u.Language)
		}
	}
	for _, bad := range []string{"", "fr", "ZH", "zh-CN"} {
		u := UISettings{Language: bad}
		u.Normalize()
		if u.Language != "auto" {
			t.Fatalf("invalid language %q should fall back to auto: %q", bad, u.Language)
		}
	}
}

func TestPluginToolbarAndShortcutSettings(t *testing.T) {
	var p PluginSettings
	if p.ShowInToolbar("demo.echo") {
		t.Fatal("toolbar should default to hidden")
	}
	p.SetShowInToolbar("demo.echo", true)
	if !p.ShowInToolbar("demo.echo") {
		t.Fatal("toolbar should be shown after enabling")
	}
	p.SetShowInToolbar("demo.echo", false)
	if p.ShowInToolbar("demo.echo") {
		t.Fatal("toolbar should be hidden after disabling")
	}

	if p.Shortcut("demo.echo") != "" {
		t.Fatal("shortcut should default to empty")
	}
	p.SetShortcut("demo.echo", "  Ctrl+Alt+9  ")
	if got := p.Shortcut("demo.echo"); got != "Ctrl+Alt+9" {
		t.Fatalf("shortcut not trimmed: %q", got)
	}
	p.SetShortcut("demo.echo", "  ")
	if p.Shortcut("demo.echo") != "" {
		t.Fatal("blank shortcut should clear binding")
	}
}

func TestPluginActionShortcutSettings(t *testing.T) {
	var p PluginSettings
	if v, ok := p.ActionShortcut("nowqs.screen", "region"); ok || v != "" {
		t.Fatal("unset action shortcut should report no override")
	}
	p.SetActionShortcut("nowqs.screen", "region", "  Ctrl+Alt+A  ")
	if v, ok := p.ActionShortcut("nowqs.screen", "region"); !ok || v != "Ctrl+Alt+A" {
		t.Fatalf("override not stored/trimmed: %q ok=%v", v, ok)
	}
	// 空串=解绑覆盖，仍须 ok=true 以区别于 manifest 默认值
	p.SetActionShortcut("nowqs.screen", "region", " ")
	if v, ok := p.ActionShortcut("nowqs.screen", "region"); !ok || v != "" {
		t.Fatalf("blank override should unbind but stay present: %q ok=%v", v, ok)
	}
	if _, ok := p.ActionShortcut("nowqs.screen", "panel"); ok {
		t.Fatal("other actions should stay untouched")
	}
}

func isolateConfigDir(t *testing.T) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	t.Setenv("APPDATA", base)
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
}

func writeConfigJSON(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(ConfigPath(), []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestWindowDefaultsOpen(t *testing.T) {
	cfg := Default()
	if !cfg.Window.Open {
		t.Fatal("main window should default to open")
	}
	if cfg.Window.Width != 400 || cfg.Window.Height != 640 {
		t.Fatalf("main window default size: %dx%d", cfg.Window.Width, cfg.Window.Height)
	}
	if cfg.Window.Positioned {
		t.Fatal("main window should not be positioned by default")
	}
	if cfg.ChatWindow.Open {
		t.Fatal("chat window should not auto-open by default")
	}
	if cfg.Windows.Settings.Open || cfg.Windows.Plugins.Open || cfg.Windows.Skills.Open ||
		cfg.Windows.Translate.Open || cfg.Windows.Palette.Open {
		t.Fatal("panels should not auto-open by default")
	}
}

func TestWindowLegacyConfigCompatibility(t *testing.T) {
	isolateConfigDir(t)
	// 旧配置没有 open / positioned 字段，也没有 windows 对象。
	writeConfigJSON(t, `{
		"window": {"x": 916, "y": 159, "width": 400, "height": 640},
		"chatWindow": {"x": 10, "y": 20, "width": 860, "height": 680},
		"ui": {"openAtCursor": true}
	}`)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Window.Open {
		t.Fatal("legacy config must keep main window open")
	}
	if cfg.Window.X != 916 || cfg.Window.Y != 159 || cfg.Window.Positioned {
		t.Fatalf("legacy main geometry: %+v", cfg.Window)
	}
	if cfg.ChatWindow.Open {
		t.Fatal("legacy chat window must not auto-open")
	}
	if cfg.ChatWindow.X != 10 || cfg.ChatWindow.Y != 20 || cfg.ChatWindow.Width != 860 || cfg.ChatWindow.Height != 680 {
		t.Fatalf("legacy chat geometry: %+v", cfg.ChatWindow)
	}
	if cfg.Windows.Settings.Open || cfg.Windows.Translate.Open || cfg.Windows.Palette.Open {
		t.Fatal("legacy missing windows block must default to closed")
	}
}

func TestWindowExplicitStatePreservedAndRoundTrip(t *testing.T) {
	isolateConfigDir(t)
	writeConfigJSON(t, `{
		"window": {"x": 0, "y": 0, "width": 400, "height": 640, "open": false, "positioned": true},
		"chatWindow": {"x": 0, "y": 0, "width": 860, "height": 680, "open": true, "positioned": true},
		"windows": {
			"settings": {"x": 11, "y": 22, "width": 420, "height": 620, "open": true, "positioned": true},
			"plugins": {"x": 33, "y": 44, "width": 460, "height": 640, "open": false, "positioned": true},
			"translate": {"open": true},
			"pluginPanels": {
				"demo": {"x": 100, "y": 120, "width": 420, "height": 520, "open": true, "positioned": true, "pluginId": "demo", "title": "演示面板"}
			},
			"pluginPages": {
				"demo|page|edit|1": {"x": 50, "y": 60, "width": 500, "height": 600, "open": true, "positioned": true, "pluginId": "demo", "page": "page", "kind": "edit", "id": "1", "title": "编辑", "chrome": false, "fullscreen": true}
			},
			"pluginSettings": {
				"demo": {"x": 70, "y": 80, "width": 420, "height": 560, "open": true, "positioned": true, "pluginId": "demo", "title": "演示"}
			}
		}
	}`)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Window.Open || !cfg.Window.Positioned {
		t.Fatalf("explicit main hidden/positioned must be preserved: %+v", cfg.Window)
	}
	if !cfg.ChatWindow.Open || !cfg.ChatWindow.Positioned || cfg.ChatWindow.X != 0 || cfg.ChatWindow.Y != 0 {
		t.Fatalf("explicit chat position (0,0) must be preserved: %+v", cfg.ChatWindow)
	}
	if !cfg.Windows.Settings.Open || cfg.Windows.Settings.X != 11 || cfg.Windows.Settings.Y != 22 {
		t.Fatalf("settings state: %+v", cfg.Windows.Settings)
	}
	if cfg.Windows.Plugins.Open || cfg.Windows.Plugins.X != 33 {
		t.Fatalf("plugins state: %+v", cfg.Windows.Plugins)
	}
	if !cfg.Windows.Translate.Open {
		t.Fatal("translate open state should be preserved")
	}
	panel := cfg.Windows.PluginPanels["demo"]
	if !panel.Open || panel.X != 100 || panel.Y != 120 || panel.Width != 420 || panel.Height != 520 ||
		panel.PluginID != "demo" || panel.Title != "演示面板" {
		t.Fatalf("plugin panel state: %+v", panel)
	}
	page := cfg.Windows.PluginPages["demo|page|edit|1"]
	if !page.Open || page.PluginID != "demo" || page.Page != "page" || page.Kind != "edit" || page.ID != "1" ||
		page.Chrome == nil || *page.Chrome || !page.Fullscreen || page.Title != "编辑" {
		t.Fatalf("plugin page state: %+v", page)
	}
	ps := cfg.Windows.PluginSettings["demo"]
	if !ps.Open || ps.X != 70 || ps.Title != "演示" {
		t.Fatalf("plugin settings state: %+v", ps)
	}

	// 保存后再读取，显式 open=false 与 positioned=true 必须落盘并保留。
	if err := Save(cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(ConfigPath())
	if err != nil {
		t.Fatalf("read saved: %v", err)
	}
	if strings.Contains(string(raw), `"positioned":false`) {
		t.Fatal("false positioned should be omitted")
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Window.Open || !reloaded.Window.Positioned || reloaded.ChatWindow.Open != true ||
		!reloaded.Windows.Settings.Open || reloaded.Windows.Plugins.Open {
		t.Fatalf("round-trip window state mismatch: window=%+v chat=%+v windows=%+v",
			reloaded.Window, reloaded.ChatWindow, reloaded.Windows)
	}
}

func TestUpdateSettingsDefaultsAndMerge(t *testing.T) {
	cfg := Default()
	if !cfg.Updates.AutoCheck {
		t.Fatal("auto update check should default to enabled")
	}
	if cfg.Updates.LastAutoCheckAt != "" {
		t.Fatalf("lastAutoCheckAt should default empty: %q", cfg.Updates.LastAutoCheckAt)
	}

	// 旧配置没有 updates 字段：合并后保持默认开启。
	isolateConfigDir(t)
	writeConfigJSON(t, `{"ui":{"theme":"dark"}}`)
	loaded, err := Load()
	if err != nil {
		t.Fatalf("load legacy config: %v", err)
	}
	if !loaded.Updates.AutoCheck {
		t.Fatal("legacy config missing updates block must keep autoCheck=true")
	}

	// 显式关闭与上次检查时间必须保留。
	isolateConfigDir(t)
	writeConfigJSON(t, `{"updates":{"autoCheck":false,"lastAutoCheckAt":"2026-12-25T12:00:00Z"}}`)
	loaded, err = Load()
	if err != nil {
		t.Fatalf("load updates config: %v", err)
	}
	if loaded.Updates.AutoCheck || loaded.Updates.LastAutoCheckAt != "2026-12-25T12:00:00Z" {
		t.Fatalf("explicit update settings not preserved: %+v", loaded.Updates)
	}

	// 保存后重新读取保持一致。
	loaded.Updates.AutoCheck = true
	loaded.Updates.LastAutoCheckAt = "2026-12-26T01:02:03Z"
	if err := Save(loaded); err != nil {
		t.Fatalf("save: %v", err)
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reloaded.Updates.AutoCheck || reloaded.Updates.LastAutoCheckAt != "2026-12-26T01:02:03Z" {
		t.Fatalf("updates round-trip mismatch: %+v", reloaded.Updates)
	}
}

func TestMarketSourcesDefaultsAndLegacyConfig(t *testing.T) {
	cfg := Default()
	if len(cfg.Plugins.MarketSources) != 1 {
		t.Fatalf("default market sources: %+v", cfg.Plugins.MarketSources)
	}
	src := cfg.Plugins.MarketSources[0]
	if src.ID != OfficialMarketSourceID || src.URL != OfficialMarketURL || !src.Enabled {
		t.Fatalf("default official source: %+v", src)
	}
	if cfg.Plugins.AutoCheckUpdates {
		t.Fatal("autoCheckUpdates should default to false")
	}

	// 旧配置没有 plugins.marketSources 字段：应保留默认官方源。
	isolateConfigDir(t)
	writeConfigJSON(t, `{"plugins":{"disabled":["x"],"toolsEnabled":true}}`)
	loaded, err := Load()
	if err != nil {
		t.Fatalf("load legacy: %v", err)
	}
	if len(loaded.Plugins.MarketSources) != 1 || loaded.Plugins.MarketSources[0].URL != OfficialMarketURL {
		t.Fatalf("legacy config should get default official source: %+v", loaded.Plugins.MarketSources)
	}
	if !loaded.Plugins.ToolsEnabled || !loaded.Plugins.IsDisabled("x") {
		t.Fatalf("legacy plugin settings lost: %+v", loaded.Plugins)
	}

	// 显式空数组表示用户删除了全部源，加载时不得自动补回官方源。
	isolateConfigDir(t)
	writeConfigJSON(t, `{"plugins":{"marketSources":[],"autoCheckUpdates":true}}`)
	loaded, err = Load()
	if err != nil {
		t.Fatalf("load empty sources: %v", err)
	}
	if loaded.Plugins.MarketSources == nil || len(loaded.Plugins.MarketSources) != 0 {
		t.Fatalf("explicit empty marketSources must stay empty: %+v", loaded.Plugins.MarketSources)
	}
	if !loaded.Plugins.AutoCheckUpdates {
		t.Fatal("explicit autoCheckUpdates must be preserved")
	}
}

func TestMarketSourcesLegacyOfficialURLMigrates(t *testing.T) {
	isolateConfigDir(t)
	writeConfigJSON(t, `{"plugins":{"marketSources":[{"id":"official","name":"官方","url":"http://git.nowqs.top/NowQs/vrm-companion-plugin/raw/branch/main/market/index.json","enabled":true},{"id":"src-1","name":"第三方","url":"https://example.com/market/index.json","enabled":false}],"autoCheckUpdates":true}}`)
	loaded, err := Load()
	if err != nil {
		t.Fatalf("load legacy market source: %v", err)
	}
	if len(loaded.Plugins.MarketSources) != 2 {
		t.Fatalf("market sources count: %+v", loaded.Plugins.MarketSources)
	}
	official := loaded.Plugins.MarketSources[0]
	if official.ID != OfficialMarketSourceID || official.URL != OfficialMarketURL || official.Name != "官方" || !official.Enabled {
		t.Fatalf("legacy official source should migrate to GitHub: %+v", official)
	}
	custom := loaded.Plugins.MarketSources[1]
	if custom.URL != "https://example.com/market/index.json" || custom.Enabled {
		t.Fatalf("custom source must stay unchanged: %+v", custom)
	}
	if !loaded.Plugins.AutoCheckUpdates {
		t.Fatal("explicit autoCheckUpdates must be preserved")
	}
}

func TestMarketSourcesRoundTrip(t *testing.T) {
	isolateConfigDir(t)
	cfg := Default()
	cfg.Plugins.MarketSources = []MarketSource{
		{ID: OfficialMarketSourceID, Name: "官方", URL: OfficialMarketURL, Enabled: true},
		{ID: "src-1", Name: "第三方", URL: "https://example.com/market/index.json", Enabled: false},
	}
	cfg.Plugins.AutoCheckUpdates = true
	if err := Save(cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	reloaded, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(reloaded.Plugins.MarketSources) != 2 || !reloaded.Plugins.AutoCheckUpdates {
		t.Fatalf("round-trip market settings mismatch: %+v", reloaded.Plugins)
	}
	if reloaded.Plugins.MarketSources[1].Name != "第三方" || reloaded.Plugins.MarketSources[1].Enabled {
		t.Fatalf("custom source mismatch: %+v", reloaded.Plugins.MarketSources[1])
	}
}
