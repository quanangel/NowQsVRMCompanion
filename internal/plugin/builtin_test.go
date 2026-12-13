package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"nowqsvrmcompanion/settings"
)

func TestSeedBuiltinPlugins(t *testing.T) {
	dir := t.TempDir()
	cfg := &settings.Config{}
	saved := 0
	s := &PluginService{cfg: cfg, save: func() { saved++ }, dir: dir, builtinFS: os.DirFS(filepath.Join("..", ".."))}

	s.seedBuiltins()
	for _, id := range []string{"demo.echo", "nowqs.notes", "nowqs.screen", "plugin-template"} {
		if _, err := os.Stat(filepath.Join(dir, id, "manifest.json")); err != nil {
			t.Fatalf("内置插件 %s 未播种: %v", id, err)
		}
		if !cfg.Plugins.IsSeeded(id) {
			t.Fatalf("%s 缺 seeded 标记", id)
		}
	}
	if saved == 0 {
		t.Fatal("播种后应调用 save 持久化标记")
	}

	// 删除后重跑：seeded 标记阻止自动恢复（与技能同语义）
	if err := os.RemoveAll(filepath.Join(dir, "demo.echo")); err != nil {
		t.Fatal(err)
	}
	s.seedBuiltins()
	if _, err := os.Stat(filepath.Join(dir, "demo.echo")); !os.IsNotExist(err) {
		t.Fatal("已删除的内置插件不应自动恢复")
	}
}

func TestSeedBuiltinPluginsKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	// 用户手工安装/修改过的插件：不覆盖，仅记录标记
	echoDir := filepath.Join(dir, "demo.echo")
	if err := os.MkdirAll(echoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := []byte(`{"schemaVersion":1,"id":"demo.echo"}`)
	if err := os.WriteFile(filepath.Join(echoDir, "manifest.json"), custom, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &settings.Config{}
	s := &PluginService{cfg: cfg, save: func() {}, dir: dir, builtinFS: os.DirFS(filepath.Join("..", ".."))}
	s.seedBuiltins()
	got, err := os.ReadFile(filepath.Join(echoDir, "manifest.json"))
	if err != nil || string(got) != string(custom) {
		t.Fatal("已有 manifest 不应被覆盖")
	}
	if !cfg.Plugins.IsSeeded("demo.echo") {
		t.Fatal("已有安装也应记录 seeded 标记")
	}
	// 其余插件正常播种
	if _, err := os.Stat(filepath.Join(dir, "nowqs.notes", "plugin.js")); err != nil {
		t.Fatalf("其余插件应播种: %v", err)
	}
}
