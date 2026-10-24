package llm

import "vrm-companion/settings"

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ModelInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Delta 是流式输出事件负载，经 Events("llm:delta") 发送给前端。
type Delta struct {
	RequestID string `json:"requestId"`
	Provider  string `json:"provider"`
	Kind      string `json:"kind"` // local | cloud
	Content   string `json:"content"`
	Done      bool   `json:"done"`
	Error     string `json:"error,omitempty"`
}

type ChatRequest struct {
	Messages []Message `json:"messages"`
	Model    string    `json:"model,omitempty"`
}

type GatewayState struct {
	ActiveProvider   string                    `json:"activeProvider"`
	ActiveKind       string                    `json:"activeKind"`
	OfflineOnly      bool                      `json:"offlineOnly"`
	Providers        []settings.ProviderConfig `json:"providers"`
	FallbackProvider string                    `json:"fallbackProvider"`
}
