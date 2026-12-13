package session

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"nowqsvrmcompanion/i18n"
)

// SessionSummary 是会话列表中的一条摘要。
type SessionSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Preview   string `json:"preview"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Count     int    `json:"count"`
}

// Session 是一段独立保存的对话。
type Session struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	CreatedAt int64         `json:"createdAt"`
	UpdatedAt int64         `json:"updatedAt"`
	Messages  []HistoryItem `json:"messages"`
}

// SessionList 是会话列表 + 当前会话 ID。
type SessionList struct {
	Current  string           `json:"current"`
	Sessions []SessionSummary `json:"sessions"`
}

type sessionFile struct {
	Current  string    `json:"current"`
	Sessions []Session `json:"sessions"`
}

// SessionService 负责多会话持久化（sessions.json）。
type SessionService struct {
	dir         string
	path        string
	legacyPath  string
	max         int
	maxSessions int

	mu    sync.Mutex
	cache *sessionFile // 内存缓存：所有读写经 s.mu 串行，避免每次操作全量读盘+解析
}

func NewSessionService(dir string) *SessionService {
	return &SessionService{
		dir:         dir,
		path:        filepath.Join(dir, "sessions.json"),
		legacyPath:  filepath.Join(dir, "history.json"),
		max:         400,
		maxSessions: 100,
	}
}

func newSessionID() string {
	return fmt.Sprintf("%x", time.Now().UnixNano())
}

// loadLocked 优先返回内存缓存（含图片附件的 sessions.json 可能很大，
// 每条消息保存都全量读盘+解析代价高）；缓存失效时回退磁盘读取。
func (s *SessionService) loadLocked() sessionFile {
	if s.cache == nil {
		f := s.readDiskLocked()
		s.cache = &f
	}
	return *s.cache
}

func (s *SessionService) readDiskLocked() sessionFile {
	data, err := os.ReadFile(s.path)
	if err == nil {
		var f sessionFile
		if json.Unmarshal(data, &f) == nil {
			if f.Sessions == nil {
				f.Sessions = []Session{}
			}
			return f
		}
		// JSON 损坏：先备份原始字节，避免后续保存静默覆盖导致历史全部丢失。
		log.Printf("[session] sessions.json parse failed; backing up and rebuilding")
		s.preserveBadFile(data)
	} else if !os.IsNotExist(err) {
		// 瞬时读取失败（占用/权限）：不可当作空文件直接覆盖，先尝试移存原文件。
		log.Printf("[session] read sessions.json failed: %v", err)
		s.preserveBadFile(nil)
		return sessionFile{Sessions: []Session{}}
	}

	// 首次运行：把旧的单会话 history.json 迁移为第一个会话。
	legacy, lerr := NewHistoryService(s.dir).Load()
	if lerr != nil || len(legacy) == 0 {
		return sessionFile{Sessions: []Session{}}
	}
	now := time.Now().UnixMilli()
	id := newSessionID()
	f := sessionFile{
		Current: id,
		Sessions: []Session{{
			ID:        id,
			Title:     deriveSessionTitle(legacy),
			CreatedAt: now,
			UpdatedAt: now,
			Messages:  legacy,
		}},
	}
	_ = s.saveLocked(f)
	return f
}

// preserveBadFile 在 sessions.json 损坏或不可读时保留一份备份，供用户恢复。
// data 非空表示已读到字节（解析失败）；data 为空表示读取失败，尝试把原文件移走。
func (s *SessionService) preserveBadFile(data []byte) {
	backup := s.path + ".corrupt"
	if data != nil {
		if err := os.WriteFile(backup, data, 0o600); err != nil {
			log.Printf("[session] backup corrupt sessions.json failed: %v", err)
		} else {
			log.Printf("[session] backed up corrupt file to %s", backup)
		}
		return
	}
	if err := os.Rename(s.path, backup); err != nil {
		log.Printf("[session] cannot move unreadable sessions.json: %v", err)
	} else {
		log.Printf("[session] moved unreadable file to %s", backup)
	}
}

func (s *SessionService) saveLocked(f sessionFile) error {
	if err := s.writeDiskLocked(f); err != nil {
		// 写失败：调用方可能已改动与旧缓存共享的底层数组，失效缓存避免内存/磁盘不一致。
		s.cache = nil
		return err
	}
	s.cache = &f
	return nil
}

func (s *SessionService) writeDiskLocked(f sessionFile) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// pruneSessions 限制会话总数，淘汰最久未更新的会话（永不淘汰当前会话）。
func (s *SessionService) pruneSessions(f *sessionFile) {
	if s.maxSessions <= 0 || len(f.Sessions) <= s.maxSessions {
		return
	}
	idx := make([]int, 0, len(f.Sessions))
	for i := range f.Sessions {
		if f.Sessions[i].ID != f.Current {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return f.Sessions[idx[a]].UpdatedAt < f.Sessions[idx[b]].UpdatedAt
	})
	drop := len(f.Sessions) - s.maxSessions
	removed := make(map[int]bool, drop)
	for k := 0; k < drop && k < len(idx); k++ {
		removed[idx[k]] = true
	}
	kept := f.Sessions[:0]
	for i := range f.Sessions {
		if !removed[i] {
			kept = append(kept, f.Sessions[i])
		}
	}
	f.Sessions = kept
}

// List 返回按更新时间倒序的会话摘要。
func (s *SessionService) List() (SessionList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	out := SessionList{Current: f.Current, Sessions: make([]SessionSummary, 0, len(f.Sessions))}
	for _, it := range f.Sessions {
		out.Sessions = append(out.Sessions, summarizeSession(it))
	}
	sort.SliceStable(out.Sessions, func(i, j int) bool {
		if out.Sessions[i].UpdatedAt != out.Sessions[j].UpdatedAt {
			return out.Sessions[i].UpdatedAt > out.Sessions[j].UpdatedAt
		}
		return out.Sessions[i].CreatedAt > out.Sessions[j].CreatedAt
	})
	return out, nil
}

// Get 读取一个会话。
func (s *SessionService) Get(id string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	for _, it := range f.Sessions {
		if it.ID == id {
			return copySession(it), nil
		}
	}
	return Session{}, i18n.E("err.sessionNotFound", id)
}

// Create 新建空会话并设为当前会话。
func (s *SessionService) Create(title string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	now := time.Now().UnixMilli()
	if strings.TrimSpace(title) == "" {
		title = i18n.T("session.newTitle")
	}
	it := Session{
		ID:        newSessionID(),
		Title:     strings.TrimSpace(title),
		CreatedAt: now,
		UpdatedAt: now,
		Messages:  []HistoryItem{},
	}
	f.Sessions = append(f.Sessions, it)
	f.Current = it.ID
	s.pruneSessions(&f)
	if err := s.saveLocked(f); err != nil {
		return Session{}, err
	}
	return copySession(it), nil
}

// Save 保存当前会话消息；id 为空或不存在时自动创建并返回新 ID。
func (s *SessionService) Save(id string, messages []HistoryItem) (string, error) {
	clean := cleanHistory(messages, s.max)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()

	idx := -1
	for i := range f.Sessions {
		if f.Sessions[i].ID == id {
			idx = i
			break
		}
	}
	now := time.Now().UnixMilli()
	if idx < 0 {
		it := Session{
			ID:        newSessionID(),
			Title:     deriveSessionTitle(clean),
			CreatedAt: now,
			UpdatedAt: now,
			Messages:  clean,
		}
		f.Sessions = append(f.Sessions, it)
		f.Current = it.ID
		s.pruneSessions(&f)
		if err := s.saveLocked(f); err != nil {
			return "", err
		}
		return it.ID, nil
	}

	it := &f.Sessions[idx]
	it.Messages = clean
	it.UpdatedAt = now
	if it.Title == "" || isDefaultSessionTitle(it.Title) {
		if title := deriveSessionTitle(clean); title != "" {
			it.Title = title
		}
	}
	f.Current = it.ID
	if err := s.saveLocked(f); err != nil {
		return "", err
	}
	return it.ID, nil
}

// SetCurrent 切换当前会话。
func (s *SessionService) SetCurrent(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	found := false
	for _, it := range f.Sessions {
		if it.ID == id {
			found = true
			break
		}
	}
	if !found {
		return i18n.E("err.sessionNotFound", id)
	}
	f.Current = id
	return s.saveLocked(f)
}

// Rename 重命名会话。
func (s *SessionService) Rename(id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return i18n.E("err.titleEmpty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	for i := range f.Sessions {
		if f.Sessions[i].ID == id {
			f.Sessions[i].Title = title
			f.Sessions[i].UpdatedAt = time.Now().UnixMilli()
			return s.saveLocked(f)
		}
	}
	return i18n.E("err.sessionNotFound", id)
}

// Delete 删除会话；若删除的是当前会话，自动切到最近更新的会话。
func (s *SessionService) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	idx := -1
	for i := range f.Sessions {
		if f.Sessions[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return i18n.E("err.sessionNotFound", id)
	}
	f.Sessions = append(f.Sessions[:idx], f.Sessions[idx+1:]...)
	if f.Current == id {
		f.Current = ""
		best := int64(-1)
		for _, it := range f.Sessions {
			if it.UpdatedAt > best {
				best = it.UpdatedAt
				f.Current = it.ID
			}
		}
	}
	return s.saveLocked(f)
}

// ClearAll 删除所有会话（以及旧的 history.json）。
func (s *SessionService) ClearAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	// 主文件已删：无论旧文件删除成败都须失效缓存，免下次 Save 把会话复活回磁盘
	s.cache = nil
	if err := os.Remove(s.legacyPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func cleanHistory(items []HistoryItem, max int) []HistoryItem {
	out := make([]HistoryItem, 0, len(items))
	for _, it := range items {
		// 纯附件（如只发图片）或仅含工具记录的消息也要保留，避免持久化与模型所见不一致。
		if strings.TrimSpace(it.Text) == "" && len(it.Attachments) == 0 && len(it.Activities) == 0 {
			continue
		}
		if it.TS == 0 {
			it.TS = time.Now().UnixMilli()
		}
		out = append(out, it)
	}
	if max > 0 && len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

func summarizeSession(it Session) SessionSummary {
	preview := ""
	if len(it.Messages) > 0 {
		preview = strings.TrimSpace(it.Messages[len(it.Messages)-1].Text)
		if r := []rune(preview); len(r) > 60 {
			preview = string(r[:60]) + "…"
		}
	}
	return SessionSummary{
		ID:        it.ID,
		Title:     it.Title,
		Preview:   preview,
		CreatedAt: it.CreatedAt,
		UpdatedAt: it.UpdatedAt,
		Count:     len(it.Messages),
	}
}

func deriveSessionTitle(items []HistoryItem) string {
	for _, it := range items {
		if it.Role != "user" {
			continue
		}
		title := strings.TrimSpace(strings.Split(strings.Split(it.Text, "\n")[0], "\r")[0])
		if title == "" {
			continue
		}
		if r := []rune(title); len(r) > 32 {
			title = string(r[:32]) + "…"
		}
		return title
	}
	return i18n.T("session.newTitle")
}

// isDefaultSessionTitle 判定占位标题（宿主/前端两种语言默认名），首条消息后自动命名用。
func isDefaultSessionTitle(title string) bool {
	switch title {
	case i18n.Raw("zh", "session.newTitle"), i18n.Raw("en", "session.newTitle"),
		i18n.Raw("zh", "session.newTitleAlt"), i18n.Raw("en", "session.newTitleAlt"):
		return true
	}
	return false
}

func copySession(it Session) Session {
	out := it
	out.Messages = append([]HistoryItem(nil), it.Messages...)
	if out.Messages == nil {
		out.Messages = []HistoryItem{}
	}
	return out
}
