package websearch

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

// WebSearchResult 是一条联网搜索结果。
type WebSearchResult struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Snippet   string `json:"snippet"`
	Published string `json:"published,omitempty"`
}

// WebSearchService 使用 Bing RSS 做轻量联网搜索，无需 Playwright/Chrome。
type WebSearchService struct {
	cfg  *settings.Config
	save func()
	mu   sync.Mutex
	http *http.Client

	flightMu sync.Mutex
	flight   map[string]*searchFlight // 防重入：相同查询并发时共享一次请求
}

type searchFlight struct {
	done    chan struct{}
	results []WebSearchResult
	err     error
}

func NewWebSearchService(cfg *settings.Config, save func()) *WebSearchService {
	return &WebSearchService{
		cfg:  cfg,
		save: save,
		http: &http.Client{Timeout: 20 * time.Second},
	}
}

func (s *WebSearchService) Enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings.RLock()
	defer settings.RUnlock()
	return s.cfg.WebSearch.Enabled
}

func (s *WebSearchService) SetEnabled(on bool) {
	s.mu.Lock()
	settings.Lock()
	s.cfg.WebSearch.Enabled = on
	settings.Unlock()
	s.mu.Unlock()
	s.save()
}

// Search 查询 Bing RSS，返回标题、链接、摘要。
func (s *WebSearchService) Search(query string, maxResults int) ([]WebSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, i18n.E("err.webQueryEmpty")
	}
	if !s.Enabled() {
		return nil, i18n.E("err.webDisabled")
	}
	if maxResults <= 0 {
		maxResults = 5
	}
	if maxResults > 10 {
		maxResults = 10
	}

	// 相同查询已在途（命令面板连点 / 工具与手动并发）：等待并共享结果，不重复请求 Bing。
	key := fmt.Sprintf("%d|%s", maxResults, q)
	s.flightMu.Lock()
	if f, ok := s.flight[key]; ok {
		s.flightMu.Unlock()
		<-f.done
		return f.results, f.err
	}
	f := &searchFlight{done: make(chan struct{})}
	if s.flight == nil {
		s.flight = map[string]*searchFlight{}
	}
	s.flight[key] = f
	s.flightMu.Unlock()

	f.results, f.err = s.doSearch(q, maxResults)

	s.flightMu.Lock()
	delete(s.flight, key)
	s.flightMu.Unlock()
	close(f.done)
	return f.results, f.err
}

func (s *WebSearchService) doSearch(q string, maxResults int) ([]WebSearchResult, error) {
	endpoint := "https://www.bing.com/search?format=rss&q=" + url.QueryEscape(q)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0 Safari/537.36")
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml, */*")
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, i18n.E("err.webFailed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.E("err.webStatus", resp.StatusCode)
	}

	var feed struct {
		Channel struct {
			Items []struct {
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				Description string `xml:"description"`
				PubDate     string `xml:"pubDate"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, i18n.E("err.webParse", err)
	}
	out := make([]WebSearchResult, 0, maxResults)
	for _, item := range feed.Channel.Items {
		title := cleanSearchText(item.Title)
		link := strings.TrimSpace(item.Link)
		if title == "" || link == "" {
			continue
		}
		out = append(out, WebSearchResult{
			Title:     title,
			URL:       link,
			Snippet:   cleanSearchText(item.Description),
			Published: strings.TrimSpace(item.PubDate),
		})
		if len(out) >= maxResults {
			break
		}
	}
	if len(out) == 0 {
		return nil, i18n.E("err.webNoResults")
	}
	return out, nil
}

// ToolBridge 是 toolBridge 的跨包桥（仅供宿主 LLMService 调用；包级函数不进 bindings）。
func ToolBridge(s *WebSearchService) ([]llm.ToolDef, llm.ToolExecutor) {
	return s.toolBridge()
}

// toolBridge 暴露 web_search 工具（单轮工具调用即可拿到结果）。
func (s *WebSearchService) toolBridge() ([]llm.ToolDef, llm.ToolExecutor) {
	if !s.Enabled() {
		return nil, nil
	}
	params, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": i18n.T("web.toolParamQuery"),
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": i18n.T("web.toolParamCount"),
			},
		},
		"required": []string{"query"},
	})
	exec := func(name string, args json.RawMessage) (string, error) {
		if name != "web_search" {
			return "", i18n.E("err.unknownWebTool", name)
		}
		var bag struct {
			Query      string `json:"query"`
			MaxResults int    `json:"max_results"`
		}
		if err := json.Unmarshal(args, &bag); err != nil {
			return "", i18n.E("err.argsParse", err)
		}
		results, err := s.Search(bag.Query, bag.MaxResults)
		if err != nil {
			return "", err
		}
		return formatWebResults(bag.Query, results), nil
	}
	return []llm.ToolDef{{
		Name:        "web_search",
		Description: i18n.T("web.toolDesc"),
		Parameters:  json.RawMessage(params),
	}}, exec
}

var searchTagRE = regexp.MustCompile(`(?s)<[^>]*>`)

var webSearchHints = []string{
	"搜索", "搜一下", "搜一搜", "搜搜", "查一下", "查查", "联网", "上网",
	"最新", "新闻", "今天", "今日", "现在", "实时", "近期", "最近",
	"股价", "比分", "天气", "版本", "发布", "更新",
	"search", "look up", "look it up", "latest", "news", "current", "today", "weather",
	"recent", "real-time", "stock price", "score", "release", "update", "version",
}

// NeedsWebSearch 只在用户明确需要实时/外部信息时才注入搜索工具，避免每次对话都走工具路径。
func NeedsWebSearch(messages []llm.Message) bool {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != "user" {
			continue
		}
		text := strings.ToLower(messages[i].Content)
		for _, hint := range webSearchHints {
			if strings.Contains(text, strings.ToLower(hint)) {
				return true
			}
		}
		return false
	}
	return false
}

func cleanSearchText(s string) string {
	s = html.UnescapeString(s)
	s = searchTagRE.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func formatWebResults(query string, results []WebSearchResult) string {
	var b strings.Builder
	b.WriteString(i18n.T("web.resultsHead"))
	b.WriteString(query)
	b.WriteString("\n")
	for i, r := range results {
		b.WriteString(i18n.T("web.resultLine", i+1, r.Title, r.URL, r.Snippet))
	}
	return b.String()
}
