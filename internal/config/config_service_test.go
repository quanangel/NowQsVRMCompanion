package config

import (
	"testing"

	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/settings"
)

func TestConfigServicePersonaRoundtrip(t *testing.T) {
	cfg := settings.Default()
	saves := 0
	svc := NewConfigService(cfg, func() { saves++ }, t.TempDir())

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

func TestEffectiveLanguage(t *testing.T) {
	cfg := settings.Default()
	svc := NewConfigService(cfg, func() {}, t.TempDir())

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
