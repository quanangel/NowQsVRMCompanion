package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ChatOnce 非流式调用（支持 tools）；Ollama 的 arguments 是对象，需转成 JSON 字符串。
func (p *OllamaProvider) ChatOnce(ctx context.Context, req ChatRequest, tools []ToolDef) (ChatResult, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}
	if model == "" {
		list, err := p.ListModels(ctx)
		if err != nil {
			return ChatResult{}, err
		}
		if len(list) == 0 {
			return ChatResult{}, fmt.Errorf("Ollama 没有可用模型，请先 ollama pull")
		}
		model = list[0].ID
	}

	msgs := ollamaMessages(req.Messages)
	body := map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   false,
		"think":    false,
	}
	if len(tools) > 0 {
		body["tools"] = toolPayload(tools)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ChatResult{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return ChatResult{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(hreq)
	if err != nil {
		return ChatResult{}, fmt.Errorf("Ollama 请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ChatResult{}, fmt.Errorf("Ollama 返回 %d: %s", resp.StatusCode, truncate(string(buf), 200))
	}

	var data struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ChatResult{}, err
	}

	out := ChatResult{Content: data.Message.Content}
	for _, tc := range data.Message.ToolCalls {
		args := "{}"
		if len(tc.Function.Arguments) > 0 {
			if v := strings.TrimSpace(string(tc.Function.Arguments)); v != "" {
				args = v
			}
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{Name: tc.Function.Name, Arguments: args})
	}
	return out, nil
}
