package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHistoryLoad(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryService(dir)

	// 文件不存在（首次运行）返回空列表。
	items, err := h.Load()
	if err != nil || len(items) != 0 {
		t.Fatalf("empty load: %v %d", err, len(items))
	}

	raw := `[{"role":"user","text":"你好"},{"role":"assistant","text":"你好呀","provider":"ollama","kind":"local"}]`
	if err := os.WriteFile(filepath.Join(dir, "history.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err = h.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(items) != 2 || items[1].Text != "你好呀" || items[1].Kind != "local" {
		t.Fatalf("unexpected items: %+v", items)
	}
}

func TestHistoryLoadCorrupt(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryService(dir)
	if err := os.WriteFile(filepath.Join(dir, "history.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Load(); err == nil {
		t.Fatal("corrupt history should return error")
	}
}
