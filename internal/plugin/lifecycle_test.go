package plugin

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nowqsvrmcompanion/internal/shortcut"
	"nowqsvrmcompanion/settings"
)

// TestMain 让测试二进制兼作假插件进程：子进程带 NOWQS_FAKE_PLUGIN=<日志文件> 启动时
// 进入 runFakePlugin 模拟 JSON-RPC 插件（initialize/event/command.invoke），不跑测试。
func TestMain(m *testing.M) {
	if logPath := os.Getenv("NOWQS_FAKE_PLUGIN"); logPath != "" {
		runFakePlugin(logPath)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakePlugin(logPath string) {
	id := os.Getenv("VRC_PLUGIN_ID")
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		os.Exit(1)
	}
	defer f.Close()
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil || len(req.ID) == 0 {
			continue
		}
		entry := id + " " + req.Method
		if req.Method == "event" && req.Params.Name != "" {
			entry += " " + req.Params.Name
		}
		_, _ = f.WriteString(entry + "\n")
		result := `{"ok":true}`
		if req.Method == "command.invoke" {
			result = `{"text":"ok"}`
		}
		_, _ = os.Stdout.WriteString(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", string(req.ID), result))
	}
}

type updatedCall struct {
	id       string
	title    string
	hasPanel bool
}

type fakeWinHooks struct {
	mu      sync.Mutex
	updated []updatedCall
	removed []string
}

func (f *fakeWinHooks) NotifyPluginUpdated(id, title string, hasPanel bool) {
	f.mu.Lock()
	f.updated = append(f.updated, updatedCall{id, title, hasPanel})
	f.mu.Unlock()
}

func (f *fakeWinHooks) NotifyPluginRemoved(id string) {
	f.mu.Lock()
	f.removed = append(f.removed, id)
	f.mu.Unlock()
}

func (f *fakeWinHooks) updatedSnapshot() []updatedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]updatedCall(nil), f.updated...)
}

func (f *fakeWinHooks) removedSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removed...)
}

type fakeShortcuts struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeShortcuts) ApplyShortcuts() []shortcut.ShortcutStatus {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return nil
}

func (f *fakeShortcuts) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func newLifecycleTestService(t *testing.T) (*PluginService, *settings.Config, string, *fakeWinHooks, *fakeShortcuts) {
	t.Helper()
	dir := t.TempDir()
	cfg := &settings.Config{}
	s := &PluginService{
		cfg:       cfg,
		dir:       dir,
		marketDir: t.TempDir(),
		plugins:   map[string]*loadedPlugin{},
		save:      func() {},
	}
	hooks := &fakeWinHooks{}
	sc := &fakeShortcuts{}
	s.winHooks = hooks
	s.shortcuts = sc
	s.discover()
	return s, cfg, dir, hooks, sc
}

// manifestWithEntry 生成测试用清单：entry.command 固定为传入命令（可为测试二进制自身）。
func manifestWithEntry(t *testing.T, id, version, command, cmdName string, events []string, panel bool) string {
	t.Helper()
	contributes := map[string]any{
		"commands": []map[string]string{{"name": cmdName, "description": "test command"}},
	}
	if len(events) > 0 {
		contributes["events"] = events
	}
	if panel {
		contributes["ui"] = map[string]any{
			"panel": map[string]any{"title": "Test Panel", "entry": "ui/index.html", "width": 400, "height": 500},
		}
	}
	m := map[string]any{
		"schemaVersion": 1,
		"id":            id,
		"name":          map[string]string{"zh": "测试插件", "en": "Test Plugin"},
		"version":       version,
		"apiVersion":    "1",
		"description":   map[string]string{"zh": "中文描述", "en": "English description"},
		"entry":         map[string]any{"command": command},
		"contributes":   contributes,
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return string(data)
}

func writePluginDir(t *testing.T, dir, id, manifest, html string) {
	t.Helper()
	p := filepath.Join(dir, id)
	if err := os.MkdirAll(filepath.Join(p, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "ui", "index.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFileString(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func processPID(rt *pluginRuntime) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.cmd == nil || rt.cmd.Process == nil {
		return 0
	}
	return rt.cmd.Process.Pid
}

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", desc)
}

func assertNoTempDirs(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("leftover temp entry: %s", e.Name())
		}
	}
}

func TestUpdateKeepsOtherRuntimeAndRestartsTarget(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "fake.log")
	t.Setenv("NOWQS_FAKE_PLUGIN", logPath)

	s, _, dir, hooks, sc := newLifecycleTestService(t)
	writePluginDir(t, dir, "test.a", manifestWithEntry(t, "test.a", "1.0.0", exe, "hello-a", nil, true), "<html>v1</html>")
	writePluginDir(t, dir, "test.b", manifestWithEntry(t, "test.b", "1.0.0", exe, "hello-b", nil, true), "<html>b</html>")
	s.discover()
	defer s.StopAll()

	if _, err := s.InvokeCommand("hello-a", ""); err != nil {
		t.Fatalf("invoke a: %v", err)
	}
	if _, err := s.InvokeCommand("hello-b", ""); err != nil {
		t.Fatalf("invoke b: %v", err)
	}

	oldPlA := s.plugins["test.a"]
	plB := s.plugins["test.b"]
	if oldPlA == nil || oldPlA.rt == nil || plB == nil || plB.rt == nil {
		t.Fatal("both plugins should be running after invoke")
	}
	rtAold := oldPlA.rt
	rtB := plB.rt
	pidAold := processPID(rtAold)
	pidB := processPID(rtB)

	// 更新 A 到 v2，并声明 app.startup：重启后的新进程应补发启动事件
	v2 := makeZipBytes(t, map[string]string{
		"manifest.json": manifestWithEntry(t, "test.a", "2.0.0", exe, "hello-a", []string{"app.startup"}, true),
		"ui/index.html": "<html>v2</html>",
	})
	if _, err := s.InstallZipBase64("a.zip", base64.StdEncoding.EncodeToString(v2)); err != nil {
		t.Fatalf("install a v2: %v", err)
	}

	// 其他插件：登记对象、运行时对象、进程 pid 全部保持不变
	if s.plugins["test.b"] != plB || plB.rt != rtB || !rtB.isAlive() {
		t.Fatal("other plugin runtime should stay untouched after updating target")
	}
	if got := processPID(rtB); got != pidB {
		t.Fatalf("other plugin pid changed: %d -> %d", pidB, got)
	}

	// 目标插件：登记对象换成新版本，旧运行时已停，新运行时异步拉起且 pid 变化
	plA := s.plugins["test.a"]
	if plA == nil || plA == oldPlA || plA.info.Version != "2.0.0" {
		t.Fatalf("target plugin not reloaded: %+v", plA)
	}
	if rtAold.isAlive() {
		t.Fatal("old runtime of target plugin should be stopped")
	}
	waitFor(t, 10*time.Second, "target runtime restarted with new pid", func() bool {
		return plA.rt != nil && plA.rt.isAlive() && processPID(plA.rt) != pidAold
	})
	waitFor(t, 5*time.Second, "app.startup dispatched to updated plugin", func() bool {
		return strings.Contains(readFileString(logPath), "test.a event app.startup")
	})

	if got := hooks.updatedSnapshot(); len(got) != 1 || got[0].id != "test.a" || got[0].title != plA.info.Name || !got[0].hasPanel {
		t.Fatalf("window hooks updated = %+v", got)
	}
	if got := hooks.removedSnapshot(); len(got) != 0 {
		t.Fatalf("window hooks removed = %+v", got)
	}
	if got := sc.count(); got != 1 {
		t.Fatalf("ApplyShortcuts calls = %d, want 1", got)
	}
	assertNoTempDirs(t, dir)

	running := map[string]bool{}
	for _, info := range s.ListPlugins() {
		running[info.ID] = info.Running
		if info.ID == "test.a" && info.Version != "2.0.0" {
			t.Fatalf("list a version = %s", info.Version)
		}
	}
	if !running["test.a"] || !running["test.b"] {
		t.Fatalf("running flags after update: %+v", running)
	}
}

func TestFreshInstallDispatchesStartupAndRefreshesShortcuts(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "fake.log")
	t.Setenv("NOWQS_FAKE_PLUGIN", logPath)

	s, _, dir, hooks, sc := newLifecycleTestService(t)
	defer s.StopAll()

	zipBytes := makeZipBytes(t, map[string]string{
		"manifest.json": manifestWithEntry(t, "test.c", "1.0.0", exe, "hello-c", []string{"app.startup"}, true),
		"ui/index.html": "<html>c</html>",
	})
	if _, err := s.InstallZipBase64("c.zip", base64.StdEncoding.EncodeToString(zipBytes)); err != nil {
		t.Fatalf("install c: %v", err)
	}
	if got := hooks.updatedSnapshot(); len(got) != 1 || got[0].id != "test.c" || !got[0].hasPanel {
		t.Fatalf("window hooks updated = %+v", got)
	}
	if got := sc.count(); got != 1 {
		t.Fatalf("ApplyShortcuts calls = %d, want 1", got)
	}
	waitFor(t, 10*time.Second, "fresh install startup dispatched", func() bool {
		return strings.Contains(readFileString(logPath), "test.c event app.startup")
	})
	list := s.ListPlugins()
	if len(list) != 1 || list[0].ID != "test.c" || !list[0].Running {
		t.Fatalf("list after fresh install: %+v", list)
	}
	assertNoTempDirs(t, dir)
}

func TestSwapFailureRollsBackOldVersion(t *testing.T) {
	s, _, dir, hooks, sc := newLifecycleTestService(t)
	writePluginDir(t, dir, "test.a", manifestWithEntry(t, "test.a", "1.0.0", "missing-cmd", "hello-a", nil, true), "<html>v1</html>")
	s.discover()

	oldRename := fsRename
	oldDelay := fsRetryDelay
	oldAttempts := fsRetryAttempts
	fsRetryAttempts = 3
	fsRetryDelay = time.Millisecond
	defer func() {
		fsRename = oldRename
		fsRetryDelay = oldDelay
		fsRetryAttempts = oldAttempts
	}()
	target := filepath.Join(dir, "test.a")
	fsRename = func(from, to string) error {
		if strings.HasSuffix(from, ".install") && to == target {
			return errors.New("simulated rename failure")
		}
		return os.Rename(from, to)
	}

	v2 := makeZipBytes(t, map[string]string{
		"manifest.json": manifestWithEntry(t, "test.a", "2.0.0", "missing-cmd", "hello-a", nil, true),
		"ui/index.html": "<html>v2</html>",
	})
	if _, err := s.InstallZipBase64("a.zip", base64.StdEncoding.EncodeToString(v2)); err == nil {
		t.Fatal("install should fail when staging→target rename fails")
	}

	// 旧版本文件与登记保持可用
	if got := s.plugins["test.a"]; got == nil || got.info.Version != "1.0.0" {
		t.Fatalf("old plugin entry should remain: %+v", got)
	}
	if got := readFileString(filepath.Join(target, "ui", "index.html")); !strings.Contains(got, "v1") {
		t.Fatalf("old html should be restored, got %q", got)
	}
	if got := readFileString(filepath.Join(target, "manifest.json")); !strings.Contains(got, "1.0.0") {
		t.Fatalf("old manifest should be restored, got %q", got)
	}
	assertNoTempDirs(t, dir)
	if len(hooks.updatedSnapshot()) != 0 || sc.count() != 0 {
		t.Fatalf("hooks/shortcuts should not fire on failed install: %+v calls=%d", hooks.updatedSnapshot(), sc.count())
	}
}

func TestStopTimeoutAbortsReplace(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "fake.log")
	t.Setenv("NOWQS_FAKE_PLUGIN", logPath)

	s, _, dir, hooks, sc := newLifecycleTestService(t)
	writePluginDir(t, dir, "test.a", manifestWithEntry(t, "test.a", "1.0.0", exe, "hello-a", nil, true), "<html>v1</html>")
	s.discover()
	defer s.StopAll()
	if _, err := s.InvokeCommand("hello-a", ""); err != nil {
		t.Fatalf("invoke a: %v", err)
	}
	plA := s.plugins["test.a"]
	if plA == nil || plA.rt == nil || !plA.rt.isAlive() {
		t.Fatal("plugin should be running before update")
	}

	oldWait := waitRuntimeExit
	waitRuntimeExit = func(done <-chan struct{}, timeout time.Duration) bool { return false }
	defer func() { waitRuntimeExit = oldWait }()

	v2 := makeZipBytes(t, map[string]string{
		"manifest.json": manifestWithEntry(t, "test.a", "2.0.0", exe, "hello-a", nil, true),
		"ui/index.html": "<html>v2</html>",
	})
	if _, err := s.InstallZipBase64("a.zip", base64.StdEncoding.EncodeToString(v2)); err == nil {
		t.Fatal("install should fail when stopping the old runtime times out")
	}

	// 停止超时中止替换：旧版本文件与登记保留，不触发 hook/快捷键，不留临时目录
	if got := s.plugins["test.a"]; got != plA || got.info.Version != "1.0.0" {
		t.Fatalf("old plugin entry should remain: %+v", got)
	}
	if got := readFileString(filepath.Join(dir, "test.a", "ui", "index.html")); !strings.Contains(got, "v1") {
		t.Fatalf("old html should stay intact, got %q", got)
	}
	if got := readFileString(filepath.Join(dir, "test.a", "manifest.json")); !strings.Contains(got, "1.0.0") {
		t.Fatalf("old manifest should stay intact, got %q", got)
	}
	if len(hooks.updatedSnapshot()) != 0 || sc.count() != 0 {
		t.Fatalf("hooks/shortcuts should not fire on aborted update: %+v calls=%d", hooks.updatedSnapshot(), sc.count())
	}
	assertNoTempDirs(t, dir)

	// 停止超时后旧运行时已标记停止，下一次调用应自动重新拉起旧版本
	if _, err := s.InvokeCommand("hello-a", ""); err != nil {
		t.Fatalf("invoke old version after aborted update: %v", err)
	}
	if got := s.plugins["test.a"]; got == nil || got.rt == nil || !got.rt.isAlive() {
		t.Fatal("old runtime should be restarted after aborted update")
	}
}

func TestUninstallRemovesOnlyTargetAndHandlesRenameFailure(t *testing.T) {
	s, cfg, dir, hooks, sc := newLifecycleTestService(t)
	writePluginDir(t, dir, "test.a", manifestWithEntry(t, "test.a", "1.0.0", "missing-cmd", "hello-a", nil, false), "<html>a</html>")
	writePluginDir(t, dir, "test.b", manifestWithEntry(t, "test.b", "1.0.0", "missing-cmd", "hello-b", nil, false), "<html>b</html>")
	s.discover()
	cfg.Plugins.Config = map[string]map[string]string{"test.a": {"k": "v"}}
	plB := s.plugins["test.b"]

	if err := s.UninstallPlugin("test.a"); err != nil {
		t.Fatalf("uninstall a: %v", err)
	}
	if _, ok := s.plugins["test.a"]; ok {
		t.Fatal("test.a should be removed from registry")
	}
	if s.plugins["test.b"] != plB {
		t.Fatal("test.b registry entry should be untouched")
	}
	if _, err := os.Stat(filepath.Join(dir, "test.a")); !os.IsNotExist(err) {
		t.Fatalf("test.a dir should be removed: %v", err)
	}
	if got := hooks.removedSnapshot(); len(got) != 1 || got[0] != "test.a" {
		t.Fatalf("removed hooks = %+v", got)
	}
	if sc.count() != 1 {
		t.Fatalf("ApplyShortcuts calls = %d, want 1", sc.count())
	}
	if cfg.Plugins.Config["test.a"]["k"] != "v" {
		t.Fatal("plugin config should be preserved on uninstall")
	}
	assertNoTempDirs(t, dir)

	// 再次安装后模拟改名失败（句柄占用）：卸载应报错且插件保持可用
	zipBytes := makeZipBytes(t, map[string]string{
		"manifest.json": manifestWithEntry(t, "test.a", "1.0.0", "missing-cmd", "hello-a", nil, false),
		"ui/index.html": "<html>a</html>",
	})
	if _, err := s.InstallZipBase64("a.zip", base64.StdEncoding.EncodeToString(zipBytes)); err != nil {
		t.Fatalf("reinstall a: %v", err)
	}
	oldRename := fsRename
	oldDelay := fsRetryDelay
	oldAttempts := fsRetryAttempts
	fsRetryAttempts = 2
	fsRetryDelay = time.Millisecond
	fsRename = func(from, to string) error {
		if from == filepath.Join(dir, "test.a") {
			return errors.New("simulated lock")
		}
		return os.Rename(from, to)
	}
	defer func() {
		fsRename = oldRename
		fsRetryDelay = oldDelay
		fsRetryAttempts = oldAttempts
	}()
	if err := s.UninstallPlugin("test.a"); err == nil {
		t.Fatal("uninstall should fail when rename fails")
	}
	if _, ok := s.plugins["test.a"]; !ok {
		t.Fatal("plugin should stay registered when uninstall fails")
	}
	if _, err := os.Stat(filepath.Join(dir, "test.a", "manifest.json")); err != nil {
		t.Fatalf("plugin files should stay intact: %v", err)
	}
	if got := hooks.removedSnapshot(); len(got) != 1 {
		t.Fatalf("removed hooks after failed uninstall = %+v", got)
	}
}

func TestSweepPluginTempDirsRestoresOrCleans(t *testing.T) {
	s, _, dir, _, _ := newLifecycleTestService(t)
	writePluginDir(t, dir, "test.x", manifestWithEntry(t, "test.x", "1.0.0", "missing-cmd", "hello-x", nil, false), "<html>x</html>")
	// .test.x.old：目标存在 → 删除
	stale := filepath.Join(dir, ".test.x.old")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "junk.txt"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	// .test.y.old：目标缺失 → 恢复为 test.y
	backup := filepath.Join(dir, ".test.y.old")
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "manifest.json"), []byte(manifestWithEntry(t, "test.y", "1.0.0", "missing-cmd", "hello-y", nil, false)), 0o644); err != nil {
		t.Fatal(err)
	}
	// .test.z.install：残留暂存 → 删除
	staging := filepath.Join(dir, ".test.z.install")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	s.discover()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf(".test.x.old should be cleaned: %v", err)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf(".test.z.install should be cleaned: %v", err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf(".test.y.old should be renamed back: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "test.y", "manifest.json")); err != nil {
		t.Fatalf("test.y should be restored: %v", err)
	}
	ids := map[string]bool{}
	for _, info := range s.ListPlugins() {
		ids[info.ID] = true
	}
	if !ids["test.x"] || !ids["test.y"] {
		t.Fatalf("restored plugins missing: %+v", ids)
	}
}
