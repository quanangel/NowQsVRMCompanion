package i18n

import (
	"errors"
	"fmt"
	"testing"
)

// TestCatalogParity zh/en 键集合必须一致，避免切换语言后回退漏译。
func TestCatalogParity(t *testing.T) {
	zh, en := catalog["zh"], catalog["en"]
	for k := range zh {
		if _, ok := en[k]; !ok {
			t.Errorf("en missing key %q", k)
		}
	}
	for k := range en {
		if _, ok := zh[k]; !ok {
			t.Errorf("zh missing key %q", k)
		}
	}
}

// TestFormatVerbs 两语言同一键的占位符数量/顺序须一致（%w 计为动词）。
func TestFormatVerbs(t *testing.T) {
	for k, zs := range catalog["zh"] {
		es := catalog["en"][k]
		if verbSeq(zs) != verbSeq(es) {
			t.Errorf("key %q verb mismatch: zh=%q en=%q", k, zs, es)
		}
	}
}

func verbSeq(s string) string {
	out := ""
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '%' {
			if s[i+1] == '%' {
				i++
				continue
			}
			out += string(s[i+1])
		}
	}
	return out
}

func TestResolverFallback(t *testing.T) {
	SetResolver(nil)
	if Lang() != "zh" {
		t.Fatalf("nil resolver should fall back to zh, got %q", Lang())
	}
	SetResolver(func() string { return "en" })
	defer SetResolver(nil)
	if Lang() != "en" {
		t.Fatalf("resolver en not honored")
	}
	if got := T("tray.quit"); got != "Quit" {
		t.Fatalf("T(en) = %q", got)
	}
	SetResolver(func() string { return "fr" })
	if Lang() != "zh" {
		t.Fatalf("unknown language should fall back to zh")
	}
}

func TestMissingKeyFallback(t *testing.T) {
	SetResolver(func() string { return "en" })
	defer SetResolver(nil)
	if got := T("no.such.key"); got != "no.such.key" {
		t.Fatalf("missing key should return itself, got %q", got)
	}
}

func TestErrorWrap(t *testing.T) {
	SetResolver(nil)
	base := errors.New("boom")
	err := E("err.historyRead", base)
	if !errors.Is(err, base) {
		t.Fatal("E must preserve error chain via %w")
	}
	if err.Error() != fmt.Sprintf("读取历史失败: %v", base) {
		t.Fatalf("unexpected zh error text: %q", err.Error())
	}
}

func TestNoArgsRaw(t *testing.T) {
	SetResolver(nil)
	// 无 args 时不做 Sprintf，含 % 的文本也原样返回。
	if got := T("web.toolParamCount"); got != "返回结果数量 1-10，默认 5" {
		t.Fatalf("T no-args = %q", got)
	}
}