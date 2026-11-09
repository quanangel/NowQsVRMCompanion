package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// HistoryItem 持久化的对话条目（简化字段，不含运行时状态）。
type HistoryItem struct {
	Role     string `json:"role"`
	Text     string `json:"text"`
	Provider string `json:"provider,omitempty"`
	Kind     string `json:"kind,omitempty"`
	TS       int64  `json:"ts"`
}

// HistoryService 负责对话历史的本地持久化（history.json）。
type HistoryService struct {
	path string
	max  int
}

func NewHistoryService(dir string) *HistoryService {
	return &HistoryService{path: filepath.Join(dir, "history.json"), max: 200}
}

func (h *HistoryService) Load() ([]HistoryItem, error) {
	data, err := os.ReadFile(h.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []HistoryItem{}, nil
		}
		return nil, fmt.Errorf("读取历史失败: %w", err)
	}
	var items []HistoryItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("解析历史失败: %w", err)
	}
	return items, nil
}

func (h *HistoryService) Save(items []HistoryItem) error {
	clean := make([]HistoryItem, 0, len(items))
	for _, it := range items {
		if it.Text == "" {
			continue
		}
		if it.TS == 0 {
			it.TS = time.Now().UnixMilli()
		}
		clean = append(clean, it)
	}
	if len(clean) > h.max {
		clean = clean[len(clean)-h.max:]
	}

	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.path)
}

func (h *HistoryService) Clear() error {
	if err := os.Remove(h.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
