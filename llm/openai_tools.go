package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
)

// ChatOnce 非流式调用（支持 tools），用于工具调用第一阶段。
func (p *OpenAICompatProvider) ChatOnce(ctx context.Context, req ChatRequest, tools []ToolDef) (ChatResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = p.model
	}

	body := map[string]any{
		"model":    model,
		"messages": openAIMessages(req.Messages),
		"stream":   false,
	}
	if len(tools) > 0 {
		body["tools"] = toolPayload(tools)
		body["tool_choice"] = "auto"
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ChatResult{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return ChatResult{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(hreq)
	if err != nil {
		return ChatResult{}, i18n.E("err.cloudRequest", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ChatResult{}, i18n.E("err.cloudStatus", resp.StatusCode, truncate(string(buf), 200))
	}

	var data struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ChatResult{}, err
	}

	out := ChatResult{}
	if len(data.Choices) > 0 {
		msg := data.Choices[0].Message
		out.Content = msg.Content
		for _, tc := range msg.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, ToolCall{Name: tc.Function.Name, Arguments: tc.Function.Arguments})
		}
	}
	return out, nil
}
