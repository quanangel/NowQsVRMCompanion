package session

import (
	"encoding/json"
	"os"
	"path/filepath"

	"nowqsvrmcompanion/i18n"
)

// HistoryItem 持久化的对话条目（简化字段，不含运行时状态）。
type HistoryItem struct {
	Role        string              `json:"role"`
	Text        string              `json:"text"`
	Provider    string              `json:"provider,omitempty"`
	Kind        string              `json:"kind,omitempty"`
	TS          int64               `json:"ts"`
	Activities  []HistoryActivity   `json:"activities,omitempty"`
	Attachments []HistoryAttachment `json:"attachments,omitempty"`
}

// HistoryAttachment 持久化的附件（图片保存 data URL，文本保存正文）。
type HistoryAttachment struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size,omitempty"`
	DataURL string `json:"dataUrl,omitempty"`
	Text    string `json:"text,omitempty"`
}

// HistoryActivity 持久化的工具/技能执行记录。
type HistoryActivity struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // skill | plugin | tool
	Name       string `json:"name"`
	Arguments  string `json:"arguments,omitempty"`
	Result     string `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
	Status     string `json:"status"` // running | done | error
	DurationMs int64  `json:"durationMs,omitempty"`
}

// HistoryService 负责读取旧版单会话历史（history.json），仅供迁移到 sessions.json。
type HistoryService struct {
	path string
}

func NewHistoryService(dir string) *HistoryService {
	return &HistoryService{path: filepath.Join(dir, "history.json")}
}

func (h *HistoryService) Load() ([]HistoryItem, error) {
	data, err := os.ReadFile(h.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []HistoryItem{}, nil
		}
		return nil, i18n.E("err.historyRead", err)
	}
	var items []HistoryItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, i18n.E("err.historyParse", err)
	}
	return items, nil
}
