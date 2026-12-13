package skill

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nowqsvrmcompanion/settings"
)

func testSkillZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("demo/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("---\nname: Demo Skill\ndescription: 测试技能\nversion: 1.2.3\n---\n# 步骤\n1. 先回答用户\n2. 再给出建议\n"))
	w2, err := zw.Create("demo/extra.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w2.Write([]byte("resource"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSkillInstallUseAndDelete(t *testing.T) {
	cfg := settings.Default()
	cfg.Skills.Seeded = []string{"find-skills", "image-prompt", "web-search", "notes-todo"} // 跳过内置技能，保持断言简单
	svc := NewSkillService(cfg, func() {}, t.TempDir(), nil)

	raw := testSkillZip(t)
	id, err := svc.InstallZipBase64("demo.zip", base64.StdEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if id != "demo-skill" {
		t.Fatalf("id = %q, want demo-skill", id)
	}

	list := svc.ListSkills()
	if len(list) != 1 || list[0].Name != "Demo Skill" || list[0].Version != "1.2.3" || !list[0].Enabled {
		t.Fatalf("unexpected list: %+v", list)
	}

	prompt, err := svc.GetSkillPrompt("demo-skill")
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if !strings.Contains(prompt, "先回答用户") {
		t.Fatalf("prompt missing instructions: %q", prompt)
	}

	cfg.Skills.AutoUse = true
	defs, exec := svc.toolBridge()
	if len(defs) != 1 || defs[0].Name != "use_skill" || exec == nil {
		t.Fatalf("tool bridge: %+v", defs)
	}
	out, err := exec("use_skill", json.RawMessage(`{"name":"demo-skill"}`))
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !strings.Contains(out, "再给出建议") {
		t.Fatalf("exec output: %q", out)
	}

	if err := svc.SetEnabled(id, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.GetSkillPrompt(id); err == nil {
		t.Fatal("disabled skill should not be usable")
	}
	cfg.Skills.AutoUse = true
	if defs, _ := svc.toolBridge(); len(defs) != 0 {
		t.Fatalf("disabled skill exposed as tool: %+v", defs)
	}

	if err := svc.DeleteSkill(id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(svc.ListSkills()) != 0 {
		t.Fatal("skill still listed after delete")
	}
}

func TestParseSkillMarkdownFallback(t *testing.T) {
	front := parseSkillMarkdown([]byte("# 标题\n\n正文第一行\n更多内容"))
	if front.body == "" || !strings.Contains(front.body, "正文第一行") {
		t.Fatalf("unexpected fallback parse: %+v", front)
	}
}

func TestBuiltinFindSkillsSeeded(t *testing.T) {
	cfg := settings.Default()
	dir := t.TempDir()
	// 内置技能 FS 由根 embeds.go 注入；测试直接以仓库根为 FS 根（builtin-skills 在此）。
	svc := NewSkillService(cfg, func() {}, dir, os.DirFS(filepath.Join("..", "..")))

	list := svc.ListSkills()
	var found *SkillInfo
	for i := range list {
		if list[i].ID == "find-skills" {
			found = &list[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("builtin find-skills not seeded: %+v", list)
	}
	if !found.Enabled || !strings.Contains(found.Description, "discover") {
		t.Fatalf("unexpected builtin info: %+v", found)
	}
	prompt, err := svc.GetSkillPrompt("find-skills")
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if !strings.Contains(prompt, "NowQsVRMCompanion") || !strings.Contains(prompt, "skills.sh") {
		t.Fatalf("unexpected builtin prompt: %q", prompt)
	}
	if _, err := os.Stat(filepath.Join(dir, "find-skills", "scripts", "install-skill.sh")); err != nil {
		t.Fatalf("install script not seeded: %v", err)
	}
	if !cfg.Skills.IsSeeded("find-skills") {
		t.Fatal("seeded marker not set")
	}
	foundImagePrompt := false
	for _, sk := range list {
		if sk.ID == "image-prompt" {
			foundImagePrompt = true
			break
		}
	}
	if !foundImagePrompt {
		t.Fatalf("builtin image-prompt not seeded: %+v", list)
	}
	foundNotes := false
	for _, sk := range list {
		if sk.ID == "notes-todo" {
			foundNotes = true
		}
	}
	if !foundNotes {
		t.Fatalf("builtin notes-todo not seeded: %+v", list)
	}
	if err := svc.DeleteSkill("find-skills"); err != nil {
		t.Fatalf("delete builtin: %v", err)
	}
	svc2 := NewSkillService(cfg, func() {}, dir, nil)
	for _, sk := range svc2.ListSkills() {
		if sk.ID == "find-skills" {
			t.Fatal("deleted builtin should not be restored automatically")
		}
	}
}
