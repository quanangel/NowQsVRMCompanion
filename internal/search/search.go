package search

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/platform"
)

// SearchItem 是命令面板的一条应用/文件结果。
type SearchItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Path     string `json:"path"`
	Kind     string `json:"kind"` // app | file
	subKey   string // 副标题目录键（语言切换时重译；空=真实目录名不译）
	subRest  string // 键译名后的后缀（如 "/子目录"）
}

// searchRoot 描述一个待索引目录（Label 为副标题目录键）。
type searchRoot struct {
	Path  string
	Label string
}

// SearchService 索引开始菜单应用与常用目录文件，供命令面板搜索。
type SearchService struct {
	mu      sync.Mutex
	apps    []SearchItem
	files   []SearchItem
	loaded  bool
	loading bool
}

func NewSearchService() *SearchService { return &SearchService{} }

// Warmup 后台构建索引（启动后调用）。
func (s *SearchService) Warmup() {
	s.mu.Lock()
	need := !s.loaded && !s.loading
	if need {
		s.loading = true
	}
	s.mu.Unlock()
	if !need {
		return
	}
	apps, files := s.buildIndex()
	s.mu.Lock()
	s.apps, s.files = apps, files
	s.loaded = true
	s.loading = false
	s.mu.Unlock()
}

// Refresh 重建索引（同步）。
func (s *SearchService) Refresh() {
	s.mu.Lock()
	s.loading = true
	s.mu.Unlock()
	apps, files := s.buildIndex()
	s.mu.Lock()
	s.apps, s.files = apps, files
	s.loaded = true
	s.loading = false
	s.mu.Unlock()
}

// Search 返回匹配的应用与文件（最多 20 条）。
func (s *SearchService) Search(query string) []SearchItem {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchItem{}
	}
	s.mu.Lock()
	loaded := s.loaded
	s.mu.Unlock()
	if !loaded {
		s.Refresh()
	}

	s.mu.Lock()
	apps := append([]SearchItem(nil), s.apps...)
	files := append([]SearchItem(nil), s.files...)
	s.mu.Unlock()
	// 副标题按当前语言重译（索引可能建于另一种语言下）。
	for i := range apps {
		if apps[i].subKey != "" {
			apps[i].Subtitle = i18n.T(apps[i].subKey) + apps[i].subRest
		}
	}
	for i := range files {
		if files[i].subKey != "" {
			files[i].Subtitle = i18n.T(files[i].subKey) + files[i].subRest
		}
	}

	type scored struct {
		item  SearchItem
		score int
	}
	all := make([]scored, 0, len(apps)+len(files))
	for _, it := range apps {
		if sc := fuzzyScore(q, it.Title, it.Subtitle); sc > 0 {
			all = append(all, scored{it, sc + 5}) // 应用优先
		}
	}
	for _, it := range files {
		if sc := fuzzyScore(q, it.Title, it.Subtitle); sc > 0 {
			all = append(all, scored{it, sc})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return strings.ToLower(all[i].item.Title) < strings.ToLower(all[j].item.Title)
	})

	out := make([]SearchItem, 0, 20)
	for _, s := range all {
		out = append(out, s.item)
		if len(out) >= 20 {
			break
		}
	}
	return out
}

// OpenPath 用系统默认方式打开文件或目录。
func (s *SearchService) OpenPath(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return i18n.E("err.pathEmpty")
	}
	st, err := os.Stat(p)
	if err != nil {
		return i18n.E("err.targetMissing", err)
	}
	if st.IsDir() {
		return platform.OpenPath(p)
	}
	return platform.OpenFile(p)
}

func (s *SearchService) buildIndex() ([]SearchItem, []SearchItem) {
	return s.indexApps(), s.indexFiles()
}

func (s *SearchService) indexApps() []SearchItem {
	var roots []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		roots = append(roots, filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if programData := os.Getenv("PROGRAMDATA"); programData != "" {
		roots = append(roots, filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}

	seen := map[string]bool{}
	out := make([]SearchItem, 0, 256)
	for _, root := range roots {
		filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr == nil && strings.Count(rel, string(os.PathSeparator)) > 4 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".lnk") {
				return nil
			}
			name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			lower := strings.ToLower(name)
			if strings.Contains(lower, "uninstall") || strings.Contains(name, "卸载") || strings.Contains(lower, "readme") {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			sub := ""
			subKey := ""
			if relErr == nil {
				sub = filepath.Dir(rel)
				if sub == "." {
					subKey = "search.startMenu"
					sub = i18n.T(subKey)
				}
			}
			out = append(out, SearchItem{
				ID:       "app:" + path,
				Title:    name,
				Subtitle: sub,
				Path:     path,
				Kind:     "app",
				subKey:   subKey,
			})
			return nil
		})
	}
	return out
}

func (s *SearchService) indexFiles() []SearchItem {
	roots := knownFolders()
	seen := map[string]bool{}
	out := make([]SearchItem, 0, 1024)
	for _, r := range roots {
		if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
			continue
		}
		filepath.WalkDir(r.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			rel, relErr := filepath.Rel(r.Path, path)
			if relErr == nil && strings.Count(rel, string(os.PathSeparator)) > 3 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if strings.HasPrefix(name, ".") || strings.EqualFold(name, "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || strings.EqualFold(filepath.Ext(name), ".tmp") {
				return nil
			}
			lower := strings.ToLower(name)
			if lower == "desktop.ini" || lower == "thumbs.db" {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			sub := i18n.T(r.Label)
			subRest := ""
			if relErr == nil && filepath.Dir(rel) != "." {
				subRest = "/" + filepath.Dir(rel)
				sub += subRest
			}
			out = append(out, SearchItem{
				ID:       "file:" + path,
				Title:    name,
				Subtitle: sub,
				Path:     path,
				Kind:     "file",
				subKey:   r.Label,
				subRest:  subRest,
			})
			if len(out) >= 3000 {
				return filepath.SkipAll
			}
			return nil
		})
	}

	// 最近使用文件（.lnk 直接打开即到目标）
	recent := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Recent")
	if entries, err := os.ReadDir(recent); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
				continue
			}
			name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			out = append(out, SearchItem{
				ID:       "file:" + filepath.Join(recent, e.Name()),
				Title:    name,
				Subtitle: i18n.T("search.recent"),
				Path:     filepath.Join(recent, e.Name()),
				Kind:     "file",
				subKey:   "search.recent",
			})
			if len(out) >= 3200 {
				break
			}
		}
	}
	return out
}

// fuzzyScore 依次按前缀、包含、紧凑字符子序列打分。
func fuzzyScore(query, title, subtitle string) int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0
	}
	t := strings.ToLower(title)
	s := strings.ToLower(subtitle)
	switch {
	case strings.HasPrefix(t, q):
		return 100
	case strings.Contains(t, q):
		return 70
	case strings.Contains(s, q):
		return 40
	}
	return subsequenceScore(q, t)
}

// subsequenceScore 仅接受「紧凑」的字符子序列（跨度 ≤ 查询长度×2+2），
// 避免 chrome 之类短查询命中超长文件名。
func subsequenceScore(q, t string) int {
	if len(q) < 2 || len(t) < len(q) {
		return 0
	}
	limit := len(q)*2 + 2
	for i := 0; i+len(q) <= len(t); i++ {
		k := 0
		j := i
		for ; j < len(t); j++ {
			if t[j] == q[k] {
				k++
				if k == len(q) {
					break
				}
			}
		}
		if k == len(q) {
			span := j - i + 1
			if span <= limit {
				return 25 - (span - len(q))
			}
			return 0
		}
	}
	return 0
}
