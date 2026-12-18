package settings

import (
	"encoding/json"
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
