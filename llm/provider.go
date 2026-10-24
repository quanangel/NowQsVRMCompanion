package llm

import "context"

type ProviderKind string

const (
	KindLocal ProviderKind = "local"
	KindCloud ProviderKind = "cloud"
)

// ChatProvider 是所有 LLM 服务（本地/云端）的统一抽象。
type ChatProvider interface {
	ID() string
	Kind() ProviderKind
	ListModels(ctx context.Context) ([]ModelInfo, error)
	ChatStream(ctx context.Context, req ChatRequest, model string, onDelta func(string)) error
	Health(ctx context.Context) bool
}
