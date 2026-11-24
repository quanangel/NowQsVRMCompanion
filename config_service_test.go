package main

import (
	"testing"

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
