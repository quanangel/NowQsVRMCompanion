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
