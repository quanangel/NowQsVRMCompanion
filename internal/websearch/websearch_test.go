package websearch

import (
	"strings"
	"testing"

	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

func TestWebSearchHelpers(t *testing.T) {
	if got := cleanSearchText("  <b>Hello</b> &amp;   world  "); got != "Hello & world" {
		t.Fatalf("cleanSearchText = %q", got)
	}
	out := formatWebResults("测试", []WebSearchResult{
		{Title: "A", URL: "https://a", Snippet: "aa"},
		{Title: "B", URL: "https://b", Snippet: "bb"},
	})
	if !strings.Contains(out, "1. A") || !strings.Contains(out, "URL: https://b") || !strings.Contains(out, "测试") {
		t.Fatalf("formatWebResults = %q", out)
	}
}

func TestWebSearchToolBridgeToggle(t *testing.T) {
	cfg := settings.Default()
	svc := NewWebSearchService(cfg, func() {})

	if !svc.Enabled() {
		t.Fatal("web search should default to enabled")
	}
	defs, exec := svc.toolBridge()
	if len(defs) != 1 || defs[0].Name != "web_search" || exec == nil {
		t.Fatalf("unexpected bridge: %+v", defs)
	}

	svc.SetEnabled(false)
	if defs, exec := svc.toolBridge(); len(defs) != 0 || exec != nil {
		t.Fatalf("disabled bridge should be nil: %+v", defs)
	}
	if _, err := svc.Search("test", 5); err == nil {
		t.Fatal("search should fail when disabled")
	}
}

func TestNeedsWebSearch(t *testing.T) {
	if !NeedsWebSearch([]llm.Message{{Role: "user", Content: "帮我搜索一下今天 AI 新闻"}}) {
		t.Fatal("should detect 搜索/今天/新闻")
	}
	if !NeedsWebSearch([]llm.Message{{Role: "user", Content: "what's the latest OpenClaw version?"}}) {
		t.Fatal("should detect latest")
	}
	if NeedsWebSearch([]llm.Message{{Role: "user", Content: "帮我写一个图片提示词"}}) {
		t.Fatal("prompt writing should not trigger web search")
	}
}
