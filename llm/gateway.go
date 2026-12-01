package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/secrets"
	"nowqsvrmcompanion/settings"
)

// Gateway 是 LLM 网关：统一 Bindings 入口、Provider 注册/切换、故障降级。
type Gateway struct {
	mu        sync.RWMutex
	cfg       *settings.LLMSettings
	providers map[string]ChatProvider
	emit      func(name string, data any)
	save      func()
	hook      func(name string, payload map[string]any)
	seq       atomic.Int64

	healthMu sync.Mutex
	health   map[string]healthEntry // Health 往返缓存，避免每条消息都探测一次

	finals    map[string]string // 请求完整回复（最近 64 条），流结束后供前端权威取回
	finalsSeq []string
}

type healthEntry struct {
	ok bool
	at time.Time
}

const healthTTL = 30 * time.Second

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
	g.healthMu.Lock()
	g.health = map[string]healthEntry{}
	g.healthMu.Unlock()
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

// SetHook 注册事件钩子（用于插件 chat.reply 等事件）。
func (g *Gateway) SetHook(fn func(name string, payload map[string]any)) {
	g.mu.Lock()
	g.hook = fn
	g.mu.Unlock()
}

func (g *Gateway) dispatch(name string, payload map[string]any) {
	g.mu.RLock()
	fn := g.hook
	g.mu.RUnlock()
	if fn != nil {
		go fn(name, payload)
	}
}

// rememberFinal 记录请求的完整回复（保留最近 64 条）。流式事件仅作实时展示，
// 前端在流结束后经 ReplyText 取回权威全文兜底，保证最终文本完整一致。
func (g *Gateway) rememberFinal(rid, text string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.finals == nil {
		g.finals = map[string]string{}
	}
	if _, ok := g.finals[rid]; !ok {
		g.finalsSeq = append(g.finalsSeq, rid)
	}
	g.finals[rid] = text
	for len(g.finalsSeq) > 64 {
		delete(g.finals, g.finalsSeq[0])
		g.finalsSeq = g.finalsSeq[1:]
	}
}

// FinalText 返回请求的完整回复（流结束后取回兜底；未知请求返回空串）。
func (g *Gateway) FinalText(rid string) string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.finals[rid]
}

// Chat 阻塞式流式对话：delta 经 Events("llm:delta") 推送，结束后发 Done。
func (g *Gateway) Chat(req ChatRequest) error {
	prov, err := g.pick()
	if err != nil {
		return err
	}
	rid := req.RequestID
	if rid == "" {
		rid = fmt.Sprintf("req-%d", g.seq.Add(1))
	}
	kind := string(prov.Kind())
	g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: "", Done: false})
	// 流式超时保护：整体上限 10 分钟 + 空闲（无 token）2 分钟即中断，
	// 避免服务器卡死导致对话永久挂起（http.Client 不设 Timeout，否则会切断正常长流）。
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	idle := time.AfterFunc(2*time.Minute, cancel)
	defer idle.Stop()
	var sb strings.Builder
	streamErr := prov.ChatStream(ctx, req, "", func(content string) {
		idle.Reset(2 * time.Minute)
		sb.WriteString(content)
		g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: content, Done: false})
	})
	errStr := ""
	if streamErr != nil {
		errStr = streamErr.Error()
		g.invalidateHealth(prov.ID())
	}
	g.rememberFinal(rid, sb.String())
	g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: "", Done: true, Error: errStr})
	if streamErr == nil {
		g.dispatch("chat.reply", map[string]any{"text": sb.String(), "provider": prov.ID(), "kind": kind})
	}
	return streamErr
}

// ToolExecutor 由插件层提供：执行一次工具调用并返回文本结果。
type ToolExecutor func(name string, args json.RawMessage) (string, error)

// ChatWithTools 非流式工具调用（一次工具轮次）：模型请求工具 → 宿主执行 → 带结果再请求 → 输出。
func (g *Gateway) ChatWithTools(req ChatRequest, tools []ToolDef, exec ToolExecutor) error {
	prov, err := g.pick()
	if err != nil {
		return err
	}
	tp, ok := prov.(ToolProvider)
	if !ok || len(tools) == 0 || exec == nil {
		return g.Chat(req)
	}

	rid := req.RequestID
	if rid == "" {
		rid = fmt.Sprintf("req-%d", g.seq.Add(1))
	}
	kind := string(prov.Kind())
	emit := func(content string) {
		g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: content, Done: false})
	}
	done := func(errStr string) {
		g.emit("llm:delta", Delta{RequestID: rid, Provider: prov.ID(), Kind: kind, Content: "", Done: true, Error: errStr})
	}

	emit("")
	// 工具路径用独立超时；任一步失败/超时则回退普通流式对话，避免对话卡死。
	toolCtx, cancelTool := context.WithTimeout(context.Background(), 90*time.Second)
	res, err := tp.ChatOnce(toolCtx, req, tools)
	cancelTool()
	if err != nil {
		log.Printf("[tools] first tool request failed, falling back to plain chat: %v", err)
		g.invalidateHealth(prov.ID())
		g.emit("llm:fallback", map[string]any{"reason": err.Error()})
		return g.Chat(req)
	}

	content := res.Content
	if len(res.ToolCalls) > 0 {
		notes := make([]string, 0, len(res.ToolCalls))
		for i, call := range res.ToolCalls {
			toolID := fmt.Sprintf("%s-tool-%d", rid, i)
			kind := "plugin"
			switch call.Name {
			case "use_skill":
				kind = "skill"
			case "web_search":
				kind = "web"
			}
			started := time.Now()
			g.emit("llm:tool", ToolEvent{
				ID:        toolID,
				RequestID: rid,
				Phase:     "start",
				Kind:      kind,
				Name:      call.Name,
				Arguments: call.Arguments,
			})
			out, e := exec(call.Name, json.RawMessage(call.Arguments))
			elapsed := time.Since(started).Milliseconds()
			if e != nil {
				out = i18n.T("llm.toolExecFailed") + e.Error()
				g.emit("llm:tool", ToolEvent{
					ID:         toolID,
					RequestID:  rid,
					Phase:      "error",
					Kind:       kind,
					Name:       call.Name,
					Arguments:  call.Arguments,
					Error:      e.Error(),
					DurationMs: elapsed,
				})
			} else {
				preview := out
				if r := []rune(preview); len(r) > 4000 {
					preview = string(r[:4000]) + "…"
				}
				g.emit("llm:tool", ToolEvent{
					ID:         toolID,
					RequestID:  rid,
					Phase:      "done",
					Kind:       kind,
					Name:       call.Name,
					Arguments:  call.Arguments,
					Result:     preview,
					DurationMs: elapsed,
				})
			}
			if r := []rune(out); len(r) > 12000 {
				out = string(r[:12000]) + "…"
			}
			notes = append(notes, i18n.T("llm.toolResultNote", call.Name, out))
		}
		msgs := append([]Message{}, req.Messages...)
		msgs = append(msgs, Message{
			Role:    "system",
			Content: i18n.T("llm.toolResultsPrompt") + strings.Join(notes, "\n"),
		})
		secondCtx, cancelSecond := context.WithTimeout(context.Background(), 90*time.Second)
		res2, err2 := tp.ChatOnce(secondCtx, ChatRequest{Messages: msgs, Model: req.Model}, nil)
		cancelSecond()
		if err2 != nil {
			log.Printf("[tools] tool result backfill failed, falling back to plain chat: %v", err2)
			g.invalidateHealth(prov.ID())
			g.emit("llm:fallback", map[string]any{"reason": err2.Error()})
			return g.Chat(req)
		}
		content = res2.Content
	}

	runes := []rune(content)
	for i := 0; i < len(runes); i += 48 {
		end := i + 48
		if end > len(runes) {
			end = len(runes)
		}
		emit(string(runes[i:end]))
	}
	g.rememberFinal(rid, content)
	done("")
	g.dispatch("chat.reply", map[string]any{"text": content, "provider": prov.ID(), "kind": kind})
	return nil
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
			lastErr = i18n.E("err.providerNotRegistered", id)
			continue
		}
		if g.healthy(p) {
			return p, nil
		}
		lastErr = i18n.E("err.providerUnreachable", id)
	}
	return nil, i18n.E("err.noProvider", lastErr)
}

// healthy 带 TTL 缓存的 Health 探测：命中缓存时省掉一次 HTTP 往返；
// 流式/工具请求失败会 invalidateHealth，使下一条消息重新探测并触发回落。
func (g *Gateway) healthy(p ChatProvider) bool {
	id := p.ID()
	g.healthMu.Lock()
	e, ok := g.health[id]
	g.healthMu.Unlock()
	if ok && time.Since(e.at) < healthTTL {
		return e.ok
	}
	res := p.Health(context.Background())
	g.healthMu.Lock()
	if g.health == nil {
		g.health = map[string]healthEntry{}
	}
	g.health[id] = healthEntry{ok: res, at: time.Now()}
	g.healthMu.Unlock()
	return res
}

func (g *Gateway) invalidateHealth(id string) {
	g.healthMu.Lock()
	delete(g.health, id)
	g.healthMu.Unlock()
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
		return i18n.E("err.unknownProvider", id)
	}
	settings.Lock()
	g.cfg.ActiveProvider = id
	settings.Unlock()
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
		return i18n.E("err.noKindProvider", kind)
	}
	return g.SetProvider(target)
}

// SetOfflineOnly 隐私锁：开启后云端永久禁用。
func (g *Gateway) SetOfflineOnly(b bool) {
	g.mu.Lock()
	settings.Lock()
	g.cfg.OfflineOnly = b
	settings.Unlock()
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
		return nil, i18n.E("err.unknownProvider", providerID)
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
	}
	g.mu.Lock()
	if pc.APIKey == "" || pc.APIKey == "encrypted" {
		// 未修改密钥：保留原加密值（在锁内读取，避免与并发保存竞争）
		settings.RLock()
		for _, old := range g.cfg.Providers {
			if old.ID == pc.ID {
				pc.APIKey = old.APIKey
				break
			}
		}
		settings.RUnlock()
	}
	settings.Lock()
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
	settings.Unlock()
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
