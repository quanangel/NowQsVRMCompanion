package agent

import (
	"encoding/json"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/plugin"
	"nowqsvrmcompanion/internal/skill"
	"nowqsvrmcompanion/internal/websearch"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

// LLMService 是暴露给前端的 LLM 网关入口（Bindings）。
type LLMService struct {
	gw      *llm.Gateway
	plugins *plugin.PluginService
	skills  *skill.SkillService
	web     *websearch.WebSearchService
}

// NewLLMService 构造 LLM 网关入口（工具桥依赖已构造的插件/技能/联网搜索服务）。
func NewLLMService(gw *llm.Gateway, plugins *plugin.PluginService, skills *skill.SkillService, web *websearch.WebSearchService) *LLMService {
	return &LLMService{gw: gw, plugins: plugins, skills: skills, web: web}
}

func (s *LLMService) Chat(req llm.ChatRequest) error {
	// 带图片的对话直接走普通流式路径：视觉模型不需要工具，避免模型误选插件/技能。
	if hasRecentImages(req.Messages) {
		return s.gw.Chat(req)
	}

	var tools []llm.ToolDef
	var execs []llm.ToolExecutor
	seen := map[string]bool{}
	addBridge := func(defs []llm.ToolDef, exec llm.ToolExecutor) {
		if exec == nil || len(defs) == 0 {
			return
		}
		added := false
		for _, def := range defs {
			if seen[def.Name] {
				continue
			}
			seen[def.Name] = true
			tools = append(tools, def)
			added = true
		}
		if added {
			execs = append(execs, exec)
		}
	}
	if s.plugins != nil {
		defs, exec := s.plugins.ToolBridge()
		addBridge(defs, exec)
	}
	if s.skills != nil {
		defs, exec := skill.ToolBridge(s.skills)
		addBridge(defs, exec)
	}
	if s.web != nil && websearch.NeedsWebSearch(req.Messages) {
		defs, exec := websearch.ToolBridge(s.web)
		addBridge(defs, exec)
	}
	if len(tools) == 0 {
		return s.gw.Chat(req)
	}

	exec := func(name string, args json.RawMessage) (string, error) {
		var lastErr error
		for _, fn := range execs {
			out, err := fn(name, args)
			if err == nil {
				return out, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = i18n.E("err.unknownTool", name)
		}
		return "", lastErr
	}
	return s.gw.ChatWithTools(req, tools, exec)
}

// hasRecentImages 判断最近几条消息是否带图片（用于视觉轮次绕过工具调用）。
func hasRecentImages(messages []llm.Message) bool {
	start := len(messages) - 6
	if start < 0 {
		start = 0
	}
	for _, m := range messages[start:] {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

func (s *LLMService) ListModels(providerID string) ([]llm.ModelInfo, error) {
	return s.gw.ListModels(providerID)
}

// ReplyText 取回请求的完整回复：流式事件仅作实时展示，
// 前端在流结束后以此兜底，保证最终文本完整一致。
func (s *LLMService) ReplyText(requestID string) string {
	return s.gw.FinalText(requestID)
}

func (s *LLMService) GetState() llm.GatewayState {
	return s.gw.GetState()
}

func (s *LLMService) SetProvider(id string) error {
	return s.gw.SetProvider(id)
}

func (s *LLMService) SetChannel(kind string) error {
	return s.gw.SetChannel(kind)
}

func (s *LLMService) SetOfflineOnly(b bool) {
	s.gw.SetOfflineOnly(b)
}

func (s *LLMService) SaveProvider(pc settings.ProviderConfig) error {
	return s.gw.SaveProvider(pc)
}
