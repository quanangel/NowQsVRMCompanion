package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"nowqsvrmcompanion/settings"
)

func TestEnsureMissingRuntime(t *testing.T) {
	m := &pluginManifest{}
	m.Entry.Command = "nowqs-definitely-missing-runtime-xyz"
	r := &pluginRuntime{dir: t.TempDir(), manifest: m}
	err := r.ensure()
	if err == nil {
		t.Fatal("entry.command 不存在应报错")
	}
	// 应命中友好指引（含命令名与 Node.js 安装提示），而非裸 exec 错误串
	if !strings.Contains(err.Error(), "nowqs-definitely-missing-runtime-xyz") || !strings.Contains(err.Error(), "Node.js") {
		t.Fatalf("应返回运行时缺失友好指引: %v", err)
	}
}

func TestMergePathAndFindExecutable(t *testing.T) {
	sep := string(os.PathListSeparator)
	got := mergePath(strings.Join([]string{"/usr/bin", "/bin"}, sep), []string{"/bin", "/usr/local/bin", "/opt/homebrew/bin", ""})
	want := strings.Join([]string{"/usr/bin", "/bin", "/usr/local/bin", "/opt/homebrew/bin"}, sep)
	if got != want {
		t.Fatalf("mergePath = %q, want %q", got, want)
	}
	if got := mergePath("", []string{"/usr/local/bin"}); got != "/usr/local/bin" {
		t.Fatalf("mergePath empty base = %q", got)
	}

	dir := t.TempDir()
	if p := findExecutableInDirs("nowqs-missing-bin", []string{dir}); p != "" {
		t.Fatalf("missing executable should return empty, got %q", p)
	}
	file := filepath.Join(dir, "node")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p := findExecutableInDirs("node", []string{dir}); p != file {
		t.Fatalf("findExecutableInDirs = %q, want %q", p, file)
	}
}

func TestHandlePluginRequestNotifyPermission(t *testing.T) {
	s := &PluginService{}
	r := &pluginRuntime{manifest: &pluginManifest{}}

	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"x"}`)); err == nil {
		t.Fatal("未声明 notify 权限应报错")
	}

	r.manifest.Permissions = []string{"notify"}
	res, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"x","speak":true}`))
	if err != nil {
		t.Fatalf("有权限应成功: %v", err)
	}
	if m, ok := res.(map[string]any); !ok || m["ok"] != true {
		t.Fatalf("result 应为 ok:true, got %v", res)
	}

	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"  "}`)); err == nil {
		t.Fatal("空 text 应报错")
	}
	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, err := s.handlePluginRequest(r, "bogus", nil); err == nil {
		t.Fatal("未知宿主方法应报错")
	}
	if _, err := s.handlePluginRequest(r, "ping", nil); err != nil {
		t.Fatalf("ping 应成功: %v", err)
	}
}

func TestHandlePluginRequestOpen(t *testing.T) {
	s := &PluginService{}
	r := &pluginRuntime{manifest: &pluginManifest{}}

	// 未声明 UI 面板的插件不允许 open
	if _, err := s.handlePluginRequest(r, "open", json.RawMessage(`{"page":"pin"}`)); err == nil {
		t.Fatal("未声明 ui.panel 应报错")
	}

	var m pluginManifest
	if err := json.Unmarshal([]byte(`{"contributes":{"ui":{"panel":{"title":"t"}}}}`), &m); err != nil {
		t.Fatal(err)
	}
	r.manifest = &m

	if _, err := s.handlePluginRequest(r, "open", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, err := s.handlePluginRequest(r, "open", json.RawMessage(`{"kind":"shot"}`)); err == nil {
		t.Fatal("缺少 page 应报错")
	}
	// 窗口服务不可用（无 app）时应报错而非 panic
	if _, err := s.handlePluginRequest(r, "open", json.RawMessage(`{"page":"pin","id":"s1"}`)); err == nil {
		t.Fatal("win 为 nil 应报错")
	}
}

func TestHandlePluginRequestTranslate(t *testing.T) {
	s := &PluginService{}
	r := &pluginRuntime{manifest: &pluginManifest{}}

	if _, err := s.handlePluginRequest(r, "translate", json.RawMessage(`{"text":"hello"}`)); err == nil {
		t.Fatal("未声明 translate 权限应报错")
	}

	r.manifest.Permissions = []string{"translate"}
	if _, err := s.handlePluginRequest(r, "translate", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, err := s.handlePluginRequest(r, "translate", json.RawMessage(`{"text":"  "}`)); err == nil {
		t.Fatal("空 text 应报错")
	}
	// 窗口服务不可用（无 app）时应报错而非 panic
	if _, err := s.handlePluginRequest(r, "translate", json.RawMessage(`{"text":"hello"}`)); err == nil {
		t.Fatal("win 为 nil 应报错")
	}
}

func TestManifestKeepAlive(t *testing.T) {
	var m pluginManifest
	if err := json.Unmarshal([]byte(`{"keepAlive":true}`), &m); err != nil || !m.KeepAlive {
		t.Fatalf("keepAlive 应解析为 true: %v %+v", err, m)
	}
	var m2 pluginManifest
	if err := json.Unmarshal([]byte(`{}`), &m2); err != nil || m2.KeepAlive {
		t.Fatal("缺省 keepAlive 应为 false")
	}
}

func TestManifestPlatforms(t *testing.T) {
	var m pluginManifest
	if err := json.Unmarshal([]byte(`{"platforms":["windows"]}`), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Platforms) != 1 || m.Platforms[0] != "windows" {
		t.Fatalf("platforms 解析错误: %+v", m.Platforms)
	}
	var m2 pluginManifest
	if err := json.Unmarshal([]byte(`{}`), &m2); err != nil || m2.Platforms != nil {
		t.Fatal("缺省 platforms 应为 nil（全平台）")
	}
}

func TestPlatformSupported(t *testing.T) {
	cases := []struct {
		platforms []string
		goos      string
		want      bool
	}{
		{nil, "windows", true},
		{[]string{}, "linux", true},
		{[]string{"windows"}, "windows", true},
		{[]string{"windows"}, "linux", false},
		{[]string{"windows"}, "darwin", false},
		{[]string{"linux", "darwin"}, "linux", true},
		{[]string{"linux", "darwin"}, "darwin", true},
		{[]string{"linux", "darwin"}, "windows", false},
		{[]string{" Windows "}, "windows", true},
		{[]string{"WINDOWS"}, "windows", true},
		{[]string{"freebsd"}, "linux", false},
	}
	for _, c := range cases {
		if got := platformSupported(c.platforms, c.goos); got != c.want {
			t.Errorf("platformSupported(%v, %q) = %v, want %v", c.platforms, c.goos, got, c.want)
		}
	}
}

// TestDiscoverPlatformGate 验证 discover 级平台门禁接线：不匹配平台的插件仍列出但标记
// plugin.errPlatform，其命令不暴露；无 platforms 声明的插件正常加载。跨平台可跑。
func TestDiscoverPlatformGate(t *testing.T) {
	dir := t.TempDir()
	other := "linux"
	if runtime.GOOS == "linux" {
		other = "windows"
	}
	writePlugin := func(name, manifest string) {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin("gated", `{"schemaVersion":1,"id":"t.gated","name":"Gated","version":"1.0.0","apiVersion":"1","platforms":["`+other+`"],"entry":{"command":"node","args":["p.js"]},"contributes":{"commands":[{"name":"gated_cmd","description":"x"}]}}`)
	writePlugin("open", `{"schemaVersion":1,"id":"t.open","name":"Open","version":"1.0.0","apiVersion":"1","entry":{"command":"node","args":["p.js"]},"contributes":{"commands":[{"name":"open_cmd","description":"x"}]}}`)

	s := &PluginService{cfg: &settings.Config{}, dir: dir}
	s.discoverLocked()

	gated := s.plugins["t.gated"]
	if gated == nil {
		t.Fatal("平台不匹配的插件仍应列出（管理窗可见）")
	}
	if !gated.hasError() || gated.errKey != "plugin.errPlatform" {
		t.Fatalf("gated errKey = %q, want plugin.errPlatform", gated.errKey)
	}
	open := s.plugins["t.open"]
	if open == nil || open.hasError() {
		t.Fatalf("无 platforms 声明的插件应正常加载: %+v", open)
	}
	for _, c := range s.GetCommands() {
		if c.Name == "gated_cmd" {
			t.Fatal("平台不匹配插件的命令不应暴露")
		}
	}
}

func TestLocalTextParse(t *testing.T) {
	var a localText
	if err := json.Unmarshal([]byte(`"纯文本"`), &a); err != nil {
		t.Fatal(err)
	}
	if a.Get("zh") != "纯文本" || a.Get("en") != "纯文本" || a.Base() != "纯文本" {
		t.Fatalf("纯字符串应作语言中立基线: %+v", a)
	}
	var b localText
	if err := json.Unmarshal([]byte(`{"zh":"中","en":"E"}`), &b); err != nil {
		t.Fatal(err)
	}
	if b.Get("zh") != "中" || b.Get("en") != "E" {
		t.Fatalf("双语对象解析错误: %+v", b)
	}
	var c localText
	if err := json.Unmarshal([]byte(`{"en":"Only"}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Get("zh") != "Only" || c.Base() != "Only" {
		t.Fatalf("缺 zh 应回退 en: %+v", c)
	}
	var d localText
	if err := json.Unmarshal([]byte(`{"zh":"只有中"}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Get("en") != "只有中" {
		t.Fatalf("缺 en 应回退 zh: %+v", d)
	}
	var e localText
	if err := json.Unmarshal([]byte(`123`), &e); err == nil {
		t.Fatal("非字符串/对象应报错")
	}

	// 落盘再读回应保留双语（市场索引缓存会序列化索引）。
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var rt localText
	if err := json.Unmarshal(data, &rt); err != nil {
		t.Fatal(err)
	}
	if rt.zh != "中" || rt.en != "E" || rt.Get("zh") != "中" || rt.Get("en") != "E" {
		t.Fatalf("localText JSON 往返丢字段: json=%s got=%+v", data, rt)
	}
}

func TestFillDisplayBilingual(t *testing.T) {
	src := `{
	  "id":"t.demo","name":{"zh":"演示","en":"Demo"},
	  "description":{"zh":"中文描述","en":"English desc"},
	  "contributes":{
	    "commands":[{"name":"go","usage":{"zh":"/go 文本","en":"/go text"},"description":{"zh":"做某事","en":"Do something"}}],
	    "shortcuts":[{"id":"a1","name":{"zh":"动作一","en":"Action One"},"command":"go","default":"Ctrl+Alt+G"}],
	    "ui":{
	      "toolbar":[{"label":{"zh":"演","en":"D"},"title":{"zh":"演示面板","en":"Demo Panel"},"panel":true}],
	      "panel":{"title":{"zh":"演示 · 面板","en":"Demo · Panel"},"entry":"ui/index.html","width":400,"height":500}
	    }
	  },
	  "config":{"prefix":{"type":"string","label":{"zh":"前缀","en":"Prefix"},"description":{"zh":"加在前面","en":"Prepended"},"default":"x"}}
	}`
	var m pluginManifest
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	info := PluginInfo{
		ID:              m.ID,
		Panel:           &PluginPanelInfo{PluginID: m.ID, Entry: "ui/index.html", Width: 400, Height: 500},
		ShortcutActions: []PluginShortcutAction{{ID: "a1", Accelerator: "Ctrl+Alt+G", Default: "Ctrl+Alt+G"}},
		ConfigFields:    []PluginConfigFieldEntry{{Key: "prefix", Type: "string", Default: "x"}},
	}
	fillDisplay(&info, &m, "zh")
	if info.Name != "演示" || info.Description != "中文描述" {
		t.Fatalf("zh 名称/描述错误: %+v", info)
	}
	if len(info.Commands) != 1 || info.Commands[0].Usage != "/go 文本" || info.Commands[0].Description != "做某事" {
		t.Fatalf("zh 命令错误: %+v", info.Commands)
	}
	if len(info.Toolbar) != 1 || info.Toolbar[0].Label != "演" || info.Toolbar[0].Title != "演示面板" || !info.Toolbar[0].Panel {
		t.Fatalf("zh 工具栏错误: %+v", info.Toolbar)
	}
	if info.Panel == nil || info.Panel.Title != "演示 · 面板" || info.Panel.Entry != "ui/index.html" {
		t.Fatalf("zh 面板标题错误: %+v", info.Panel)
	}
	if info.ShortcutActions[0].Name != "动作一" || info.ShortcutActions[0].Accelerator != "Ctrl+Alt+G" {
		t.Fatalf("zh 快捷键动作错误: %+v", info.ShortcutActions)
	}
	if info.ConfigFields[0].Label != "前缀" || info.ConfigFields[0].Description != "加在前面" {
		t.Fatalf("zh 配置标签错误: %+v", info.ConfigFields)
	}

	zhCmds, zhPanel, zhTb := info.Commands, info.Panel, info.Toolbar
	fillDisplay(&info, &m, "en")
	if info.Name != "Demo" || info.Commands[0].Description != "Do something" || info.Panel.Title != "Demo · Panel" {
		t.Fatalf("en 解析错误: %+v", info)
	}
	if info.ShortcutActions[0].Name != "Action One" || info.ConfigFields[0].Label != "Prefix" {
		t.Fatalf("en 快捷键/配置错误: %+v", info)
	}
	// 旧切片/指针不被就地修改（ListPlugins 共享数组在锁外被 Wails marshal，runAction 锁外持有 Panel）
	if zhCmds[0].Usage != "/go 文本" || zhPanel.Title != "演示 · 面板" || zhTb[0].Label != "演" {
		t.Fatal("fillDisplay 不得就地修改旧切片/指针")
	}
	if info.Panel == zhPanel {
		t.Fatal("Panel 应换新指针")
	}
}

func TestManifestPlainStringCompat(t *testing.T) {
	var m pluginManifest
	src := `{"id":"old","name":"旧插件","contributes":{"commands":[{"name":"c","usage":"/c","description":"描述"}],"ui":{"panel":{"title":"旧面板"}}}}`
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	info := PluginInfo{ID: "old", Panel: &PluginPanelInfo{PluginID: "old"}}
	fillDisplay(&info, &m, "en")
	if info.Name != "旧插件" || info.Commands[0].Description != "描述" || info.Panel.Title != "旧面板" {
		t.Fatalf("旧纯字符串清单应在 en 下原样显示: %+v", info)
	}
	// 面板标题缺省回退插件名
	var m2 pluginManifest
	if err := json.Unmarshal([]byte(`{"id":"p","name":{"zh":"名","en":"Name"},"contributes":{"ui":{"panel":{}}}}`), &m2); err != nil {
		t.Fatal(err)
	}
	info2 := PluginInfo{ID: "p", Panel: &PluginPanelInfo{PluginID: "p"}}
	fillDisplay(&info2, &m2, "en")
	if info2.Panel.Title != "Name" {
		t.Fatalf("面板标题缺省应回退插件名: %+v", info2.Panel)
	}
}

// TestGetCommandsDisabledGate 验证命令面板/Agent 的命令暴露门控（记录 154）：
// 禁用插件的命令不暴露、重新启用后恢复；Hidden 命令永不暴露；禁用不影响其他插件；
// InvokeCommand 同样拒绝禁用插件命令（前端残留时的双保险）。跨平台可跑。
func TestGetCommandsDisabledGate(t *testing.T) {
	dir := t.TempDir()
	writePlugin := func(name, manifest string) {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePlugin("alpha", `{"schemaVersion":1,"id":"t.alpha","name":"Alpha","version":"1.0.0","apiVersion":"1","entry":{"command":"node","args":["p.js"]},"contributes":{"commands":[{"name":"alpha_cmd","description":"x"},{"name":"alpha_hidden","description":"h","hidden":true}]}}`)
	writePlugin("beta", `{"schemaVersion":1,"id":"t.beta","name":"Beta","version":"1.0.0","apiVersion":"1","entry":{"command":"node","args":["p.js"]},"contributes":{"commands":[{"name":"beta_cmd","description":"x"}]}}`)

	cfg := &settings.Config{}
	s := &PluginService{cfg: cfg, dir: dir}
	s.discoverLocked()

	has := func(name string) bool {
		for _, c := range s.GetCommands() {
			if c.Name == name {
				return true
			}
		}
		return false
	}
	if !has("alpha_cmd") || !has("beta_cmd") {
		t.Fatal("启用插件的命令应暴露")
	}
	if has("alpha_hidden") {
		t.Fatal("Hidden 命令不应进命令面板")
	}

	cfg.Plugins.SetDisabled("t.alpha", true)
	if has("alpha_cmd") {
		t.Fatal("禁用插件的命令不应暴露（命令面板/Agent）")
	}
	if !has("beta_cmd") {
		t.Fatal("禁用单个插件不应影响其他插件")
	}
	if _, err := s.InvokeCommand("alpha_cmd", ""); err == nil {
		t.Fatal("InvokeCommand 应拒绝禁用插件的命令")
	}

	cfg.Plugins.SetDisabled("t.alpha", false)
	if !has("alpha_cmd") {
		t.Fatal("重新启用后命令应恢复")
	}
}
