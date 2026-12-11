package platform

import "testing"

func TestParseLanguageTag(t *testing.T) {
	cases := map[string]string{
		"zh_CN.UTF-8": "zh",
		"zh-Hans-CN":  "zh",
		"ZH_TW":       "zh",
		"zh":          "zh",
		"en_US.UTF-8": "en",
		"en":          "en",
		"ja_JP":       "en",
		"C":           "en",
		"POSIX":       "en",
		"":            "en",
		"  zh_CN ":    "zh",
	}
	for in, want := range cases {
		if got := parseLanguageTag(in); got != want {
			t.Errorf("parseLanguageTag(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFirstQuoted(t *testing.T) {
	out := "(\n    \"zh-Hans-CN\",\n    \"en-CN\"\n)"
	if got := firstQuoted(out); got != "zh-Hans-CN" {
		t.Fatalf("firstQuoted = %q", got)
	}
	if got := firstQuoted("no quotes"); got != "" {
		t.Fatalf("firstQuoted = %q, want empty", got)
	}
	if got := firstQuoted("\"unterminated"); got != "" {
		t.Fatalf("firstQuoted = %q, want empty", got)
	}
}
