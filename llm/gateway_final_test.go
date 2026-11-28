package llm

import (
	"fmt"
	"testing"

	"nowqsvrmcompanion/settings"
)

func TestGatewayFinalText(t *testing.T) {
	g := NewGateway(&settings.LLMSettings{}, func() {}, nil)

	if got := g.FinalText("nope"); got != "" {
		t.Fatalf("未知请求应返回空串, got %q", got)
	}

	g.rememberFinal("r1", "hello world")
	if got := g.FinalText("r1"); got != "hello world" {
		t.Fatalf("应取回完整回复, got %q", got)
	}
	g.rememberFinal("r1", "updated")
	if got := g.FinalText("r1"); got != "updated" {
		t.Fatalf("同请求应覆盖, got %q", got)
	}

	// 超过 64 条淘汰最旧
	for i := 0; i < 70; i++ {
		g.rememberFinal(fmt.Sprintf("k%d", i), "v")
	}
	if got := g.FinalText("r1"); got != "" {
		t.Fatalf("最旧记录应被淘汰, got %q", got)
	}
	if got := g.FinalText("k69"); got != "v" {
		t.Fatalf("最新记录应保留, got %q", got)
	}
	if len(g.finals) > 64 {
		t.Fatalf("finals 应不超过 64 条, got %d", len(g.finals))
	}
}