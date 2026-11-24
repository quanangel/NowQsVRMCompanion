package llm

import (
	"context"
	"encoding/json"
	"testing"

	"nowqsvrmcompanion/settings"
)

type fakeToolProvider struct {
	calls int
	name  string
}

func (f *fakeToolProvider) ID() string                  { return "fake" }
func (f *fakeToolProvider) Kind() ProviderKind          { return KindLocal }
func (f *fakeToolProvider) Health(context.Context) bool { return true }
func (f *fakeToolProvider) ListModels(context.Context) ([]ModelInfo, error) {
	return nil, nil
}
func (f *fakeToolProvider) ChatStream(context.Context, ChatRequest, string, func(string)) error {
	return nil
}
func (f *fakeToolProvider) ChatOnce(_ context.Context, _ ChatRequest, tools []ToolDef) (ChatResult, error) {
	f.calls++
	if len(tools) > 0 {
		return ChatResult{
			ToolCalls: []ToolCall{{Name: f.name, Arguments: `{"name":"find-skills"}`}},
		}, nil
	}
	return ChatResult{Content: "最终回答"}, nil
}

func TestChatWithToolsEmitsToolEvents(t *testing.T) {
	provider := &fakeToolProvider{name: "use_skill"}
	g := &Gateway{
		cfg:       &settings.LLMSettings{ActiveProvider: "fake"},
		providers: map[string]ChatProvider{"fake": provider},
	}
	var events []ToolEvent
	g.emit = func(name string, data any) {
		if name == "llm:tool" {
			events = append(events, data.(ToolEvent))
		}
	}

	exec := func(name string, args json.RawMessage) (string, error) {
		if name != "use_skill" {
			t.Fatalf("unexpected tool: %s", name)
		}
		return "技能正文", nil
	}
	if err := g.ChatWithTools(ChatRequest{Messages: []Message{{Role: "user", Content: "hi"}}},
		[]ToolDef{{Name: "use_skill", Description: "test"}}, exec); err != nil {
		t.Fatalf("chat: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(events), events)
	}
	if events[0].Phase != "start" || events[0].Kind != "skill" || events[0].Name != "use_skill" {
		t.Fatalf("start event: %+v", events[0])
	}
	if events[1].Phase != "done" || events[1].Result != "技能正文" || events[1].DurationMs < 0 {
		t.Fatalf("done event: %+v", events[1])
	}
}
