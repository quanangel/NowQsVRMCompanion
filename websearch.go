package main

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
		return nil, fmt.Errorf("搜索关键词不能为空")
	}
	if !s.Enabled() {
		return nil, fmt.Errorf("联网搜索已关闭")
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
		return nil, fmt.Errorf("联网搜索失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("搜索服务返回 %d", resp.StatusCode)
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
		return nil, fmt.Errorf("解析搜索结果失败: %w", err)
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
		return nil, fmt.Errorf("没有找到搜索结果")
	}
	return out, nil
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
				"description": "搜索关键词，尽量具体",
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "返回结果数量 1-10，默认 5",
			},
		},
		"required": []string{"query"},
	})
	exec := func(name string, args json.RawMessage) (string, error) {
		if name != "web_search" {
			return "", fmt.Errorf("未知搜索工具: %s", name)
		}
		var bag struct {
			Query      string `json:"query"`
			MaxResults int    `json:"max_results"`
		}
		if err := json.Unmarshal(args, &bag); err != nil {
			return "", fmt.Errorf("参数解析失败: %w", err)
		}
		results, err := s.Search(bag.Query, bag.MaxResults)
		if err != nil {
			return "", err
		}
		return formatWebResults(bag.Query, results), nil
	}
	return []llm.ToolDef{{
		Name:        "web_search",
		Description: "联网搜索最新信息（Bing）。用于新闻、实时数据、最新文档、事实核查等超出模型知识范围的问题。",
		Parameters:  json.RawMessage(params),
	}}, exec
}

var searchTagRE = regexp.MustCompile(`(?s)<[^>]*>`)

var webSearchHints = []string{
	"搜索", "搜一下", "搜一搜", "搜搜", "查一下", "查查", "联网", "上网",
	"最新", "新闻", "今天", "今日", "现在", "实时", "近期", "最近",
	"股价", "比分", "天气", "版本", "发布", "更新",
	"search", "look up", "latest", "news", "current", "today", "weather",
}

// needsWebSearch 只在用户明确需要实时/外部信息时才注入搜索工具，避免每次对话都走工具路径。
func needsWebSearch(messages []llm.Message) bool {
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
	b.WriteString("Bing 搜索结果：")
	b.WriteString(query)
	b.WriteString("\n")
	for i, r := range results {
		b.WriteString(fmt.Sprintf("\n%d. %s\nURL: %s\n摘要: %s\n", i+1, r.Title, r.URL, r.Snippet))
	}
	return b.String()
}
