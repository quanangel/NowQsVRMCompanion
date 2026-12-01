package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/secrets"
	"nowqsvrmcompanion/settings"
)

// OpenAICompatProvider 云端 OpenAI 兼容 API：POST {baseURL}/v1/chat/completions（SSE）。
// 一个实现覆盖 OpenAI / DeepSeek / Moonshot / 智谱 / 硅基流动 / LM Studio。
type OpenAICompatProvider struct {
	id     string
	base   string
	apiKey string // 已解密的明文，仅存在于内存
	model  string
	client *http.Client
}

// NewOpenAICompatProvider 构造时将加密存储的 API Key 解密进内存。
func NewOpenAICompatProvider(cfg settings.ProviderConfig) (*OpenAICompatProvider, error) {
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.openai.com"
	}
	plain, err := secrets.Decrypt(cfg.APIKey)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", cfg.ID, err)
	}
	return &OpenAICompatProvider{
		id:     cfg.ID,
		base:   strings.TrimRight(base, "/"),
		apiKey: plain,
		model:  cfg.Model,
		client: &http.Client{},
	}, nil
}

func (p *OpenAICompatProvider) ID() string         { return p.id }
func (p *OpenAICompatProvider) Kind() ProviderKind { return KindCloud }

func (p *OpenAICompatProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, i18n.E("err.cloudUnreachable", err)
	}
	defer resp.Body.Close()
	var data struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, len(data.Data))
	for _, m := range data.Data {
		models = append(models, ModelInfo{ID: m.ID, Name: m.ID})
	}
	return models, nil
}

func (p *OpenAICompatProvider) ChatStream(ctx context.Context, req ChatRequest, model string, onDelta func(string)) error {
	m := req.Model
	if m == "" {
		m = p.model
	}
	if m == "" {
		return i18n.E("err.cloudNoModel")
	}
	payload, err := json.Marshal(map[string]any{
		"model":    m,
		"messages": openAIMessages(req.Messages),
		"stream":   true,
	})
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return i18n.E("err.cloudRequest", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf := new(bytes.Buffer)
		buf.ReadFrom(resp.Body)
		return i18n.E("err.cloudStatus", resp.StatusCode, truncate(buf.String(), 200))
	}
	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	for {
		line, err := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				return nil
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error,omitempty"`
			}
			if jsonErr := json.Unmarshal([]byte(data), &chunk); jsonErr == nil {
				if chunk.Error != nil {
					return i18n.E("err.cloudError", chunk.Error.Message)
				}
				if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
					onDelta(chunk.Choices[0].Delta.Content)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (p *OpenAICompatProvider) Health(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/v1/models", nil)
	if err != nil {
		return false
	}
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body) // 排空 body 以复用连接
	// 401/403（密钥失效）/5xx 视为不健康，触发云端→本地回落。
	return resp.StatusCode == http.StatusOK
}
