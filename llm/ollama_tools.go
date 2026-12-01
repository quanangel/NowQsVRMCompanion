package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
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
			return ChatResult{}, i18n.E("err.ollamaNoModels")
		}
		model = list[0].ID
	}

	msgs := ollamaMessages(req.Messages)
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	resp, err := p.postChat(ctx, model, msgs, false, tools)
	if err != nil {
		return ChatResult{}, err
	}
	if resp.StatusCode == http.StatusInternalServerError && hasHistoryImages(req.Messages) {
		resp.Body.Close()
		resp, err = p.retryWithoutHistoryImages(ctx, req, model, false, tools)
		if err != nil {
			return ChatResult{}, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ChatResult{}, i18n.E("err.ollamaStatus", resp.StatusCode, truncate(string(buf), 200))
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
