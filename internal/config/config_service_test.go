package config

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/settings"
)

func TestConfigServicePersonaRoundtrip(t *testing.T) {
	cfg := settings.Default()
	saves := 0
	svc := NewConfigService(cfg, func() { saves++ }, t.TempDir(), t.TempDir())

	// 默认人设随 GetView 下发。
	view := svc.GetView()
	if view.Persona.Name != settings.DefaultPersonaName {
		t.Fatalf("default persona name: %q", view.Persona.Name)
	}

	svc.SavePersona(settings.PersonaSettings{Name: " 阿伴 ", Personality: "你活泼爱笑。", Extra: "喜欢晴天"})
	view = svc.GetView()
	if view.Persona.Name != "阿伴" || view.Persona.Personality != "你活泼爱笑。" || view.Persona.Extra != "喜欢晴天" {
		t.Fatalf("persona roundtrip: %+v", view.Persona)
	}
	if saves != 1 {
		t.Fatalf("save callback count: %d", saves)
	}

	// 空值回退默认。
	svc.SavePersona(settings.PersonaSettings{})
	view = svc.GetView()
	if view.Persona.Name != settings.DefaultPersonaName || view.Persona.Personality != settings.DefaultPersonaPersonality {
		t.Fatalf("empty persona should reset to defaults: %+v", view.Persona)
	}
}

func TestMotionModels(t *testing.T) {
	cfg := settings.Default()
	modelsDir, motionsDir := t.TempDir(), t.TempDir()
	svc := NewConfigService(cfg, func() {}, modelsDir, motionsDir)

	// 目录为空：返回空列表而非错误。
	names, err := svc.ListMotionModels()
	if err != nil || len(names) != 0 {
		t.Fatalf("empty motions: %v %v", names, err)
	}

	for _, name := range []string{"wave.vrma", "nod.VRMA", "ignore.txt"} {
		if err := os.WriteFile(filepath.Join(motionsDir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names, err = svc.ListMotionModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "nod.VRMA" || names[1] != "wave.vrma" {
		t.Fatalf("motion list: %v", names)
	}

	data, err := svc.ReadMotionModel("wave.vrma")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(data)
	if string(raw) != "wave.vrma" {
		t.Fatalf("motion content: %q", raw)
	}

	// 扩展名/目录穿越门禁。
	if _, err := svc.ReadMotionModel("../secret.vrma"); err == nil {
		t.Fatal("path traversal should fail")
	}
	if _, err := svc.ReadMotionModel("wave.vrm"); err == nil {
		t.Fatal("non-vrma should fail")
	}
}

func TestEffectiveLanguage(t *testing.T) {
	cfg := settings.Default()
	svc := NewConfigService(cfg, func() {}, t.TempDir(), t.TempDir())

	// 默认 auto → 按系统 UI 语言解析（仅 zh/en 两种结果）。
	sys := platform.SystemLanguage()
	if sys != "zh" && sys != "en" {
		t.Fatalf("platform.SystemLanguage should resolve to zh/en: %q", sys)
	}
	if got := svc.EffectiveLanguage(); got != sys {
		t.Fatalf("auto should resolve to system language %q: %q", sys, got)
	}

	// 显式 zh/en 优先于系统；SaveUI 归一化后随 GetView 下发。
	for _, lang := range []string{"zh", "en"} {
		svc.SaveUI(settings.UISettings{Language: lang})
		if got := svc.EffectiveLanguage(); got != lang {
			t.Fatalf("explicit %q should win: %q", lang, got)
		}
		if got := svc.GetView().UI.Language; got != lang {
			t.Fatalf("GetView language: %q", got)
		}
	}

	// 非法值归一化为 auto，回到系统解析。
	svc.SaveUI(settings.UISettings{Language: "fr"})
	if got := svc.GetView().UI.Language; got != "auto" {
		t.Fatalf("invalid language should normalize to auto: %q", got)
	}
	if got := svc.EffectiveLanguage(); got != sys {
		t.Fatalf("auto fallback should resolve to %q: %q", sys, got)
	}
}

func TestAppInfo(t *testing.T) {
	cfg := settings.Default()
	modelsDir, motionsDir := t.TempDir(), t.TempDir()
	svc := NewConfigService(cfg, func() {}, modelsDir, motionsDir)
	info := svc.GetAppInfo()
	if info.Version == "" || info.PluginAPI != "1" {
		t.Fatalf("missing version/api: %+v", info)
	}
	if info.Platform == "" || info.Arch == "" || info.GoVersion == "" || info.WailsVersion == "" {
		t.Fatalf("missing runtime info: %+v", info)
	}
	if info.ConfigDir == "" || info.LogPath == "" || info.PluginsDir == "" {
		t.Fatalf("missing dirs: %+v", info)
	}
	if info.ModelsDir != modelsDir || info.MotionsDir != motionsDir {
		t.Fatalf("dirs mismatch: %+v", info)
	}
}

func TestOpenURLRejectsUntrusted(t *testing.T) {
	svc := NewConfigService(settings.Default(), func() {}, t.TempDir(), t.TempDir())
	for _, raw := range []string{
		"",
		"http://github.com/quanangel/NowQsVRMCompanion",
		"https://evil.example/quanangel/NowQsVRMCompanion",
		"https://github.com/quanangel/OtherRepo",
		"https://github.com/quanangel/NowQsVRMCompanionEvil",
		"javascript:alert(1)",
	} {
		if err := svc.OpenURL(raw); err == nil {
			t.Fatalf("OpenURL(%q) should be rejected", raw)
		}
	}
}
