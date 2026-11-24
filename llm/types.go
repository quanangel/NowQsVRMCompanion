package llm

import (
	"encoding/json"

	"nowqsvrmcompanion/settings"
)

type Message struct {
	Role    string   `json:"role"`
	Content string   `json:"content,omitempty"`
	Images  []string `json:"images,omitempty"` // data URL（OpenAI）或 base64（Ollama），由 provider 转换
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
	Messages  []Message `json:"messages"`
	Model     string    `json:"model,omitempty"`
	RequestID string    `json:"requestId,omitempty"` // 前端生成，用于跨窗口流式事件过滤；为空时网关自动生成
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

// ToolEvent 是工具执行过程事件（经 Events("llm:tool") 推送）。
type ToolEvent struct {
	ID         string `json:"id"`
	RequestID  string `json:"requestId,omitempty"` // 所属对话请求，供前端跨窗口过滤
	Phase      string `json:"phase"`               // start | done | error
	Kind       string `json:"kind"`                // skill | plugin | tool
	Name       string `json:"name"`
	Arguments  string `json:"arguments,omitempty"`
	Result     string `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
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
