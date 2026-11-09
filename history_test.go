package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHistorySaveLoadClear(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryService(dir)

	items := []HistoryItem{
		{Role: "user", Text: "你好"},
		{Role: "assistant", Text: "你好呀", Provider: "ollama", Kind: "local"},
		{Role: "assistant", Text: ""},
	}
	if err := h.Save(items); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "history.json")); err != nil {
		t.Fatalf("history.json missing: %v", err)
	}

	loaded, err := h.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("want 2 items (empty text skipped), got %d", len(loaded))
	}
	if loaded[1].Text != "你好呀" || loaded[1].Kind != "local" {
		t.Fatalf("unexpected item: %+v", loaded[1])
	}

	if err := h.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	empty, err := h.Load()
	if err != nil || len(empty) != 0 {
		t.Fatalf("after clear: %v %d", err, len(empty))
	}
}

func TestHistoryTrim(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryService(dir)
	h.max = 3

	items := []HistoryItem{{Text: "1"}, {Text: "2"}, {Text: "3"}, {Text: "4"}}
	if err := h.Save(items); err != nil {
		t.Fatal(err)
	}
	loaded, _ := h.Load()
	if len(loaded) != 3 || loaded[0].Text != "2" || loaded[2].Text != "4" {
		t.Fatalf("trim wrong: %+v", loaded)
	}
}