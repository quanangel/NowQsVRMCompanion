package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionCreateSaveListDelete(t *testing.T) {
	dir := t.TempDir()
	svc := NewSessionService(dir)

	s, err := svc.Create("")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if s.Title != "新对话" || s.ID == "" {
		t.Fatalf("unexpected session: %+v", s)
	}

	msgs := []HistoryItem{
		{Role: "user", Text: "帮我写周报"},
		{Role: "assistant", Text: "好的，先告诉我本周完成事项"},
	}
	id, err := svc.Save(s.ID, msgs)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if id != s.ID {
		t.Fatalf("save id = %q, want %q", id, s.ID)
	}

	got, err := svc.Get(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(got.Messages) != 2 || got.Messages[0].Text != "帮我写周报" {
		t.Fatalf("unexpected messages: %+v", got.Messages)
	}
	if got.Title != "帮我写周报" {
		t.Fatalf("auto title = %q", got.Title)
	}

	list, err := svc.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list.Current != id || len(list.Sessions) != 1 || list.Sessions[0].Count != 2 {
		t.Fatalf("unexpected list: %+v", list)
	}

	if err := svc.Rename(id, "周报草稿"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	got, _ = svc.Get(id)
	if got.Title != "周报草稿" {
		t.Fatalf("rename result: %q", got.Title)
	}

	if err := svc.Delete(id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ = svc.List()
	if len(list.Sessions) != 0 || list.Current != "" {
		t.Fatalf("after delete: %+v", list)
	}
}

func TestSessionSaveCreatesAndClearAll(t *testing.T) {
	dir := t.TempDir()
	svc := NewSessionService(dir)
	id, err := svc.Save("", []HistoryItem{{Role: "user", Text: "你好"}, {Role: "assistant", Text: "你好呀"}})
	if err != nil || id == "" {
		t.Fatalf("save: %v id=%q", err, id)
	}
	if err := svc.SetCurrent(id); err != nil {
		t.Fatalf("set current: %v", err)
	}
	if err := svc.ClearAll(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	list, _ := svc.List()
	if len(list.Sessions) != 0 {
		t.Fatalf("sessions after clear: %+v", list)
	}
}

func TestSessionMigratesLegacyHistory(t *testing.T) {
	dir := t.TempDir()
	legacy := `[{"role":"user","text":"旧对话标题"},{"role":"assistant","text":"旧回复"}]`
	if err := os.WriteFile(filepath.Join(dir, "history.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewSessionService(dir)
	list, err := svc.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Sessions) != 1 || list.Current == "" {
		t.Fatalf("migration failed: %+v", list)
	}
	got, err := svc.Get(list.Current)
	if err != nil || len(got.Messages) != 2 || got.Title != "旧对话标题" {
		t.Fatalf("migrated session: %+v %v", got, err)
	}
}
