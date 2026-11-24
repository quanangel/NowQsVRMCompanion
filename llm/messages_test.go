package llm

import "testing"

func TestOpenAIMessagesWithImages(t *testing.T) {
	msgs := openAIMessages([]Message{
		{Role: "user", Content: "看图", Images: []string{"data:image/png;base64,AAA"}},
		{Role: "assistant", Content: "好"},
	})
	if len(msgs) != 2 {
		t.Fatalf("len = %d", len(msgs))
	}
	parts, ok := msgs[0]["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("unexpected content: %#v", msgs[0]["content"])
	}
	if parts[1].(map[string]any)["type"] != "image_url" {
		t.Fatalf("missing image part: %#v", parts)
	}
}

func TestOllamaMessagesStripDataURL(t *testing.T) {
	msgs := ollamaMessages([]Message{{Role: "user", Content: "", Images: []string{"data:image/png;base64,AAA"}}})
	imgs, ok := msgs[0]["images"].([]string)
	if !ok || len(imgs) != 1 || imgs[0] != "AAA" {
		t.Fatalf("unexpected images: %#v", msgs[0]["images"])
	}
}

func TestHasAndStripHistoryImages(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: "旧图", Images: []string{"OLD"}},
		{Role: "assistant", Content: "答"},
		{Role: "user", Content: "当前", Images: []string{"NEW"}},
	}
	if !hasHistoryImages(msgs) {
		t.Fatal("should detect history image")
	}
	out := stripHistoryImages(msgs)
	if len(out[0].Images) != 0 {
		t.Fatalf("history image not stripped: %#v", out[0].Images)
	}
	if len(out[2].Images) != 1 || out[2].Images[0] != "NEW" {
		t.Fatalf("current-turn image must be kept: %#v", out[2].Images)
	}
	// 原消息不被修改。
	if len(msgs[0].Images) != 1 {
		t.Fatal("stripHistoryImages mutated input")
	}
	// 仅当前轮带图 → 不算历史图片。
	if hasHistoryImages([]Message{{Role: "user", Images: []string{"X"}}}) {
		t.Fatal("single current-turn image is not history")
	}
	if hasHistoryImages(nil) {
		t.Fatal("empty messages have no history images")
	}
}
