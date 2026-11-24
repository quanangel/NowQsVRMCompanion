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

	"nowqsvrmcompanion/settings"
)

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
		return nil, fmt.Errorf("Ollama 不可达: %w", err)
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
			return fmt.Errorf("Ollama 没有可用模型，请先 ollama pull")
		}
		m = list[0].ID
	}
	msgs := ollamaMessages(req.Messages)
	payload, err := json.Marshal(map[string]any{
		"model":    m,
		"messages": msgs,
		"stream":   true,
		"think":    false,
	})
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("Ollama 请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		buf := new(bytes.Buffer)
		buf.ReadFrom(resp.Body)
		return fmt.Errorf("Ollama 返回 %d: %s", resp.StatusCode, truncate(buf.String(), 200))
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
