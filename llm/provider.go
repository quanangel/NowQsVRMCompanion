package llm

import "context"

type ProviderKind string

const (
	KindLocal ProviderKind = "local"
	KindCloud ProviderKind = "cloud"
)

// ToolProvider 可选接口：支持非流式工具调用的 Provider。
type ToolProvider interface {
	ChatOnce(ctx context.Context, req ChatRequest, tools []ToolDef) (ChatResult, error)
}
type ChatProvider interface {
	ID() string
	Kind() ProviderKind
	ListModels(ctx context.Context) ([]ModelInfo, error)
	ChatStream(ctx context.Context, req ChatRequest, model string, onDelta func(string)) error
	Health(ctx context.Context) bool
}
