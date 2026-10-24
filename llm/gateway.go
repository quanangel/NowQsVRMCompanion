package llm

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"vrm-companion/secrets"
	"vrm-companion/settings"
)

// Gateway 是 LLM 网关：统一 Bindings 入口、Provider 注册/切换、故障降级。
type Gateway struct {
	mu        sync.RWMutex
	cfg       *settings.LLMSettings
	providers map[string]ChatProvider
	emit      func(name string, data any)
	save      func()
	seq       atomic.Int64
}

func NewGateway(cfg *settings.LLMSettings, save func(), emit func(string, any)) *Gateway {
	g := &Gateway{
		cfg:       cfg,
		providers: map[string]ChatProvider{},
		emit:      emit,
		save:      save,
	}
	g.reload()
	return g
}

func (g *Gateway) reload() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.providers = map[string]ChatProvider{}
	for _, pc := range g.cfg.Providers {
		switch pc.Kind {
		case "local":
			g.providers[pc.ID] = NewOllamaProvider(pc)
		case "cloud":
			p, err := NewOpenAICompatProvider(pc)
			if err != nil {
				continue
			}
			g.providers[pc.ID] = p
		}
	}
}

// Chat 阻塞式流式对话：delta 经 Events("llm:delta") 推送，结束后发 Done。
func (g *Gateway) Chat(req ChatRequest) error {
	prov, err := g.pick()
	if err != nil {
		return err
	}
	rid := fmt.Sprintf("req-%d", g.seq.Add(1))
	kind := string(prov.Kind())
	g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: "", Done: false})
	streamErr := prov.ChatStream(context.Background(), req, "", func(content string) {
		g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: content, Done: false})
	})
	errStr := ""
	if streamErr != nil {
		errStr = streamErr.Error()
	}
	g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: "", Done: true, Error: errStr})
	return streamErr
}

// pick 选择 provider：active 不可达时按配置降级 fallback（offlineOnly 时只用本地）。
func (g *Gateway) pick() (ChatProvider, error) {
	g.mu.RLock()
	active := g.cfg.ActiveProvider
	fallback := g.cfg.FallbackProvider
	offline := g.cfg.OfflineOnly
	g.mu.RUnlock()

	candidates := []string{active}
	if !offline && fallback != "" && fallback != active {
		candidates = append(candidates, fallback)
	}
	var lastErr error
	for _, id := range candidates {
		g.mu.RLock()
		p, ok := g.providers[id]
		g.mu.RUnlock()
		if !ok {
			lastErr = fmt.Errorf("provider %s 未注册", id)
			continue
		}
		if p.Health(context.Background()) {
			return p, nil
		}
		lastErr = fmt.Errorf("provider %s 不可达", id)
	}
	return nil, fmt.Errorf("无可用 LLM provider: %w", lastErr)
}

// GetState 返回网关状态（API Key 脱敏）。
func (g *Gateway) GetState() GatewayState {
	g.mu.RLock()
	defer g.mu.RUnlock()
	state := GatewayState{
		ActiveProvider:   g.cfg.ActiveProvider,
		FallbackProvider: g.cfg.FallbackProvider,
		OfflineOnly:      g.cfg.OfflineOnly,
		Providers:        make([]settings.ProviderConfig, 0, len(g.cfg.Providers)),
	}
	for _, pc := range g.cfg.Providers {
		pc.APIKey = maskKey(pc.APIKey)
		state.Providers = append(state.Providers, pc)
	}
	if p, ok := g.providers[g.cfg.ActiveProvider]; ok {
		state.ActiveKind = string(p.Kind())
	}
	return state
}

// SetProvider 手动切换 active provider。
func (g *Gateway) SetProvider(id string) error {
	g.mu.Lock()
	if _, ok := g.providers[id]; !ok {
		g.mu.Unlock()
		return fmt.Errorf("未知 provider: %s", id)
	}
	g.cfg.ActiveProvider = id
	g.mu.Unlock()
	g.save()
	return nil
}

// SetChannel 一键切换 本地/云端 通道。
func (g *Gateway) SetChannel(kind string) error {
	g.mu.RLock()
	var target string
	for id, p := range g.providers {
		if string(p.Kind()) == kind {
			target = id
			break
		}
	}
	g.mu.RUnlock()
	if target == "" {
		return fmt.Errorf("没有 kind=%s 的 provider", kind)
	}
	return g.SetProvider(target)
}

// SetOfflineOnly 隐私锁：开启后云端永久禁用。
func (g *Gateway) SetOfflineOnly(b bool) {
	g.mu.Lock()
	g.cfg.OfflineOnly = b
	g.mu.Unlock()
	g.save()
}

// ListModels 列出指定 provider（默认 active）的模型。
func (g *Gateway) ListModels(providerID string) ([]ModelInfo, error) {
	g.mu.RLock()
	if providerID == "" {
		providerID = g.cfg.ActiveProvider
	}
	prov, ok := g.providers[providerID]
	g.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("未知 provider: %s", providerID)
	}
	return prov.ListModels(context.Background())
}

// SaveProvider 更新 provider 配置（API Key 以明文传入，加密后落盘）。
func (g *Gateway) SaveProvider(pc settings.ProviderConfig) error {
	if pc.APIKey != "" && pc.APIKey != "encrypted" {
		enc, err := secrets.Encrypt(pc.APIKey)
		if err != nil {
			return err
		}
		pc.APIKey = enc
	} else {
		// 未修改密钥：保留原加密值
		for _, old := range g.cfg.Providers {
			if old.ID == pc.ID {
				pc.APIKey = old.APIKey
				break
			}
		}
	}
	g.mu.Lock()
	found := false
	for i := range g.cfg.Providers {
		if g.cfg.Providers[i].ID == pc.ID {
			g.cfg.Providers[i] = pc
			found = true
			break
		}
	}
	if !found {
		g.cfg.Providers = append(g.cfg.Providers, pc)
	}
	g.mu.Unlock()
	g.reload()
	g.save()
	return nil
}

// ResolveCloud 返回指定云端 provider 的解密 baseURL / apiKey，供 TTS 等模块复用（不暴露给前端）。
func (g *Gateway) ResolveCloud(id string) (baseURL, apiKey string, ok bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	p, exists := g.providers[id]
	if !exists {
		return "", "", false
	}
	oc, isOC := p.(*OpenAICompatProvider)
	if !isOC {
		return "", "", false
	}
	return oc.base, oc.apiKey, true
}

func maskKey(cipherB64 string) string {
	if cipherB64 == "" {
		return ""
	}
	return "encrypted"
}
