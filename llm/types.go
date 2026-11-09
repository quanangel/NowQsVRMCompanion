package llm

import (
	"encoding/json"

	"vrm-companion/settings"
)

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

// ToolDef 提供给模型的工具定义（JSON Schema 参数）。
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolCall 模型请求执行的一次工具调用。
type ToolCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON 对象字符串
}

// ChatResult 非流式结果。
type ChatResult struct {
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"toolCalls"`
}

type GatewayState struct {
	ActiveProvider   string                    `json:"activeProvider"`
	ActiveKind       string                    `json:"activeKind"`
	OfflineOnly      bool                      `json:"offlineOnly"`
	Providers        []settings.ProviderConfig `json:"providers"`
	FallbackProvider string                    `json:"fallbackProvider"`
}
