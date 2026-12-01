package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/settings"
)

// ollamaNumCtx 显式请求的上下文窗口。Ollama 服务端默认 num_ctx 仅 4096，
// 人设+历史+工具定义很容易超限导致 400；这里统一提到 16384（模型支持范围内）。
const ollamaNumCtx = 16384

// OllamaProvider 本地 Ollama：/api/chat 流式（JSON Lines）+ /api/tags 列模型。
type OllamaProvider struct {
	id     string
	base   string
	model  string
	client *http.Client
}

func NewOllamaProvider(cfg settings.ProviderConfig) *OllamaProvider {
	base := cfg.BaseURL
	if base == "" {
		base = "http://localhost:11434"
	}
	return &OllamaProvider{
		id:     cfg.ID,
		base:   strings.TrimRight(base, "/"),
		model:  cfg.Model,
		client: &http.Client{},
	}
}

func (p *OllamaProvider) ID() string         { return p.id }
func (p *OllamaProvider) Kind() ProviderKind { return KindLocal }

func (p *OllamaProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, i18n.E("err.ollamaUnreachable", err)
	}
	defer resp.Body.Close()
	var data struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, len(data.Models))
	for _, m := range data.Models {
		models = append(models, ModelInfo{ID: m.Name, Name: m.Name})
	}
	return models, nil
}

func (p *OllamaProvider) ChatStream(ctx context.Context, req ChatRequest, model string, onDelta func(string)) error {
	m := req.Model
	if m == "" {
		m = p.model
	}
	if m == "" {
		list, err := p.ListModels(ctx)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return i18n.E("err.ollamaNoModels")
		}
		m = list[0].ID
	}
	msgs := ollamaMessages(req.Messages)
	resp, err := p.postChat(ctx, m, msgs, true, nil)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusInternalServerError && hasHistoryImages(req.Messages) {
		resp.Body.Close()
		resp, err = p.retryWithoutHistoryImages(ctx, req, m, true, nil)
		if err != nil {
			return err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf := new(bytes.Buffer)
		buf.ReadFrom(resp.Body)
		return i18n.E("err.ollamaStatus", resp.StatusCode, truncate(buf.String(), 200))
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var chunk struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Done bool `json:"done"`
		}
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			continue
		}
		if chunk.Message.Content != "" {
			onDelta(chunk.Message.Content)
		}
		if chunk.Done {
			break
		}
	}
	return scanner.Err()
}

func (p *OllamaProvider) Health(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/version", nil)
	if err != nil {
		return false
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body) // 排空 body 以复用连接
	return resp.StatusCode == http.StatusOK
}

// postChat 组装并发送 /api/chat 请求（流式/非流式、可选 tools 共用）。
func (p *OllamaProvider) postChat(ctx context.Context, model string, msgs []map[string]any, stream bool, tools []ToolDef) (*http.Response, error) {
	body := map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   stream,
		"think":    false,
		"options":  map[string]any{"num_ctx": ollamaNumCtx},
	}
	if len(tools) > 0 {
		body["tools"] = toolPayload(tools)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(hreq)
	if err != nil {
		return nil, i18n.E("err.ollamaRequest", err)
	}
	return resp, nil
}

// retryWithoutHistoryImages 在 500（服务端运行器崩溃，常见于视觉路径异常）时
// 丢弃历史轮次的图片、保留当前轮图片重试一次，让纯文本对话不被旧图片拖垮。
func (p *OllamaProvider) retryWithoutHistoryImages(ctx context.Context, req ChatRequest, model string, stream bool, tools []ToolDef) (*http.Response, error) {
	log.Printf("[ollama] 500 with history images; retrying without history images (current turn kept)")
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(1500 * time.Millisecond): // 给服务端留出重启运行器的时间
	}
	return p.postChat(ctx, model, ollamaMessages(stripHistoryImages(req.Messages)), stream, tools)
}

// hasHistoryImages 判断当前轮（最后一条）之外的消息是否带图片。
func hasHistoryImages(msgs []Message) bool {
	for i := 0; i < len(msgs)-1; i++ {
		if len(msgs[i].Images) > 0 {
			return true
		}
	}
	return false
}

// stripHistoryImages 去掉历史消息的图片，保留当前轮（最后一条）。
func stripHistoryImages(msgs []Message) []Message {
	out := make([]Message, len(msgs))
	copy(out, msgs)
	for i := 0; i < len(out)-1; i++ {
		out[i].Images = nil
	}
	return out
}
