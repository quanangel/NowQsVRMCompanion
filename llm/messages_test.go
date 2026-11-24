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
