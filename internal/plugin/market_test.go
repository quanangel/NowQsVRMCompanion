package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nowqsvrmcompanion/settings"
)

func makeZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func manifestJSON(id, version string) string {
	return fmt.Sprintf(`{"schemaVersion":1,"id":%q,"name":{"zh":"测试插件","en":"Test Plugin"},"version":%q,"apiVersion":"1","description":{"zh":"中文描述","en":"English description"},"entry":{"command":"node","args":["plugin.js"]},"contributes":{"commands":[{"name":"hello","description":"hi"}]}}`, id, version)
}

func marketIndexJSON(entries ...map[string]any) []byte {
	idx := map[string]any{
		"schemaVersion": 1,
		"updatedAt":     "2026-12-19T00:00:00Z",
		"plugins":       entries,
	}
	data, _ := json.Marshal(idx)
	return data
}

func entryFor(id, version, download string, extra map[string]any) map[string]any {
	e := map[string]any{
		"id":          id,
		"name":        map[string]string{"zh": "测试插件", "en": "Test Plugin"},
		"version":     version,
		"apiVersion":  "1",
		"description": map[string]string{"zh": "中文描述", "en": "English description"},
		"author":      "NowQs",
		"platforms":   []string{},
		"tags":        []string{"test"},
		"ref":         "main",
		"subdir":      id,
		"download":    download,
		"changelog":   map[string]string{"zh": "更新说明", "en": "Changelog"},
	}
	for k, v := range extra {
		e[k] = v
	}
	return e
}

type marketFixture struct {
	mu          sync.Mutex
	index       []byte
	etag        string
	zips        map[string][]byte
	requests    int
	notModified int
	failIndex   bool
}

func (f *marketFixture) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		fail := f.failIndex
		index := f.index
		etag := f.etag
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if etag != "" {
			if r.Header.Get("If-None-Match") == etag {
				f.mu.Lock()
				f.notModified++
				f.mu.Unlock()
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(index)
	})
	mux.HandleFunc("/archive/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/archive/")
		f.mu.Lock()
		data, ok := f.zips[name]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	})
	return mux
}

func (f *marketFixture) setIndex(index []byte, etag string) {
	f.mu.Lock()
	f.index = index
	f.etag = etag
	f.mu.Unlock()
}

func (f *marketFixture) setZip(name string, data []byte) {
	f.mu.Lock()
	if f.zips == nil {
		f.zips = map[string][]byte{}
	}
	f.zips[name] = data
	f.mu.Unlock()
}

func newMarketTestService(t *testing.T, sources []settings.MarketSource) (*PluginService, *settings.Config, string, string) {
	t.Helper()
	pluginDir := t.TempDir()
	cacheDir := t.TempDir()
	cfg := &settings.Config{}
	cfg.Plugins.MarketSources = sources
	s := &PluginService{
		cfg:       cfg,
		dir:       pluginDir,
		marketDir: cacheDir,
		plugins:   map[string]*loadedPlugin{},
		save:      func() {},
	}
	s.discover()
	return s, cfg, pluginDir, cacheDir
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.2.0", -1},
		{"v1.2.0", "1.2", 0},
		{"1.10.0", "1.9.9", 1},
		{"0.5.0-beta", "0.5.0", 0},
		{"", "0.0.1", -1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseMarketIndexValidation(t *testing.T) {
	body := marketIndexJSON(
		map[string]any{"id": "ok.one", "name": "One", "version": "1.0.0", "apiVersion": "1", "subdir": "ok.one", "download": "/archive/main.zip"},
		map[string]any{"id": "bad id", "version": "1.0.0", "apiVersion": "1", "download": "/archive/main.zip"},
		map[string]any{"id": "bad.url", "version": "1.0.0", "apiVersion": "1", "download": "ftp://example.com/x.zip"},
		map[string]any{"id": "bad.sub", "version": "1.0.0", "apiVersion": "1", "subdir": "../escape", "download": "/archive/main.zip"},
		map[string]any{"id": "ok.one", "version": "2.0.0", "apiVersion": "1", "download": "/archive/main.zip"},
	)
	idx, err := parseMarketIndex(body, "http://example.com/repo/market/index.json")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(idx.Plugins) != 1 {
		t.Fatalf("expected 1 valid plugin, got %+v", idx.Plugins)
	}
	if idx.Plugins[0].Download != "http://example.com/archive/main.zip" {
		t.Fatalf("relative download should resolve against index URL: %q", idx.Plugins[0].Download)
	}
	if _, err := parseMarketIndex([]byte(`{"schemaVersion":2,"plugins":[]}`), "http://example.com/index.json"); err == nil {
		t.Fatal("unsupported schemaVersion should fail")
	}
	if _, err := parseMarketIndex([]byte(`not json`), "http://example.com/index.json"); err == nil {
		t.Fatal("invalid json should fail")
	}
}

func TestMarketFetchInstallUpdateUninstall(t *testing.T) {
	fx := &marketFixture{}
	fx.setZip("main.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.alpha/manifest.json": manifestJSON("test.alpha", "1.0.0"),
		"repo-main/test.alpha/plugin.js":     "// v1",
		"repo-main/test.other/manifest.json": manifestJSON("test.other", "1.0.0"),
		"repo-main/test.other/plugin.js":     "// other",
	}))
	fx.setZip("v2.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.alpha/manifest.json": manifestJSON("test.alpha", "1.1.0"),
		"repo-main/test.alpha/plugin.js":     "// v2",
	}))
	fx.setIndex(marketIndexJSON(entryFor("test.alpha", "1.0.0", "/archive/main.zip", map[string]any{"subdir": "test.alpha"})), `"v1"`)
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()

	s, cfg, pluginDir, _ := newMarketTestService(t, []settings.MarketSource{
		{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true},
	})
	cfg.Plugins.Config = map[string]map[string]string{"test.alpha": {"k": "v"}}

	view := s.GetMarketPlugins(false)
	if len(view.Sources) != 1 || !view.Sources[0].OK || view.Sources[0].FromCache || view.Sources[0].Count != 1 {
		t.Fatalf("source status: %+v", view.Sources)
	}
	if len(view.Plugins) != 1 {
		t.Fatalf("plugins: %+v", view.Plugins)
	}
	p := view.Plugins[0]
	if p.ID != "test.alpha" || p.Name != "测试插件" || p.Description != "中文描述" || p.Changelog != "更新说明" {
		t.Fatalf("localized plugin fields: %+v", p)
	}
	if p.SourceID != settings.OfficialMarketSourceID || p.SourceName != "官方插件市场" {
		t.Fatalf("source info: %+v", p)
	}
	if p.Installed || p.UpdateAvailable || !p.Compatible || len(p.Commands) != 0 {
		t.Fatalf("initial flags: %+v", p)
	}

	res, err := s.InstallFromMarket(settings.OfficialMarketSourceID, "test.alpha")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.ID != "test.alpha" || res.Version != "1.0.0" || res.Updated || res.PreviousVersion != "" {
		t.Fatalf("install result: %+v", res)
	}
	js, err := os.ReadFile(filepath.Join(pluginDir, "test.alpha", "plugin.js"))
	if err != nil || string(js) != "// v1" {
		t.Fatalf("installed plugin.js=%q err=%v", js, err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "test.other")); !os.IsNotExist(err) {
		t.Fatalf("archive sibling plugin should not be extracted: %v", err)
	}
	installedList := s.ListPlugins()
	if len(installedList) != 1 || installedList[0].ID != "test.alpha" || installedList[0].Version != "1.0.0" {
		t.Fatalf("installed list: %+v", installedList)
	}

	// 第二次拉取带 If-None-Match -> 304 回退缓存，FetchedAt 保持不变。
	firstFetchedAt := view.Sources[0].FetchedAt
	view2 := s.GetMarketPlugins(false)
	if !view2.Sources[0].OK || !view2.Sources[0].FromCache || view2.Sources[0].FetchedAt != firstFetchedAt {
		t.Fatalf("304 cache status: %+v", view2.Sources[0])
	}
	fx.mu.Lock()
	notModified := fx.notModified
	fx.mu.Unlock()
	if notModified == 0 {
		t.Fatal("second fetch should send If-None-Match and get 304")
	}
	if !view2.Plugins[0].Installed || view2.Plugins[0].InstalledVersion != "1.0.0" || view2.Plugins[0].UpdateAvailable {
		t.Fatalf("installed flags after install: %+v", view2.Plugins[0])
	}
	// 304 走磁盘缓存回读后，双语名称/描述/更新日志不能丢（否则前端退回显示插件 ID）。
	if view2.Plugins[0].Name != "测试插件" || view2.Plugins[0].Description != "中文描述" || view2.Plugins[0].Changelog != "更新说明" {
		t.Fatalf("304 cached localized fields lost: %+v", view2.Plugins[0])
	}

	// 发布新版本索引与归档 -> 检查更新 -> 更新。
	fx.setZip("v2.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.alpha/manifest.json": manifestJSON("test.alpha", "1.1.0"),
		"repo-main/test.alpha/plugin.js":     "// v2",
	}))
	fx.setIndex(marketIndexJSON(entryFor("test.alpha", "1.1.0", "/archive/v2.zip", map[string]any{"subdir": "test.alpha"})), `"v2"`)
	updView := s.CheckPluginUpdates()
	if len(updView.Plugins) != 1 || !updView.Plugins[0].UpdateAvailable || updView.Plugins[0].Version != "1.1.0" {
		t.Fatalf("check updates: %+v", updView.Plugins)
	}
	ures, err := s.UpdatePlugin(settings.OfficialMarketSourceID, "test.alpha")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !ures.Updated || ures.PreviousVersion != "1.0.0" || ures.Version != "1.1.0" {
		t.Fatalf("update result: %+v", ures)
	}
	js, _ = os.ReadFile(filepath.Join(pluginDir, "test.alpha", "plugin.js"))
	if string(js) != "// v2" {
		t.Fatalf("plugin.js after update=%q", js)
	}
	if _, err := s.UpdatePlugin(settings.OfficialMarketSourceID, "test.alpha"); err == nil || !strings.Contains(err.Error(), "1.1.0") {
		t.Fatalf("up-to-date update should fail with version: %v", err)
	}

	// 卸载：删除目录，但保留插件配置。
	if err := s.UninstallPlugin("test.alpha"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "test.alpha")); !os.IsNotExist(err) {
		t.Fatalf("plugin dir should be removed: %v", err)
	}
	if len(s.ListPlugins()) != 0 {
		t.Fatalf("plugins after uninstall: %+v", s.ListPlugins())
	}
	if cfg.Plugins.Config["test.alpha"]["k"] != "v" {
		t.Fatalf("plugin config should be preserved on uninstall: %+v", cfg.Plugins.Config)
	}
	if err := s.UninstallPlugin("test.alpha"); err == nil {
		t.Fatal("uninstalling missing plugin should fail")
	}
}

func TestMarketOfflineFallbackCache(t *testing.T) {
	fx := &marketFixture{}
	fx.setIndex(marketIndexJSON(entryFor("test.offline", "1.0.0", "/archive/main.zip", map[string]any{"subdir": "test.offline"})), `"v1"`)
	srv := httptest.NewServer(fx.handler())
	sources := []settings.MarketSource{{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true}}
	s, _, pluginDir, cacheDir := newMarketTestService(t, sources)

	view := s.GetMarketPlugins(false)
	if !view.Sources[0].OK || len(view.Plugins) != 1 || view.Sources[0].FromCache {
		t.Fatalf("online fetch failed: %+v", view)
	}
	// 关闭服务端后重新创建服务（验证磁盘缓存可跨进程回退）。
	srv.Close()
	s2 := &PluginService{cfg: &settings.Config{}, dir: pluginDir, marketDir: cacheDir, plugins: map[string]*loadedPlugin{}, save: func() {}}
	s2.cfg.Plugins.MarketSources = sources
	s2.discover()
	offline := s2.GetMarketPlugins(false)
	if len(offline.Sources) != 1 || !offline.Sources[0].OK || !offline.Sources[0].FromCache || offline.Sources[0].Error == "" {
		t.Fatalf("offline source status: %+v", offline.Sources)
	}
	if len(offline.Plugins) != 1 || offline.Plugins[0].ID != "test.offline" {
		t.Fatalf("offline plugins: %+v", offline.Plugins)
	}
	if offline.Plugins[0].Name != "测试插件" || offline.Plugins[0].Description != "中文描述" || offline.Plugins[0].Changelog != "更新说明" {
		t.Fatalf("offline cached localized fields lost: %+v", offline.Plugins[0])
	}
}

func TestMarketCacheLegacyVersionInvalidated(t *testing.T) {
	// 旧版缓存把 localText 写成了 {}（无 version 字段），读取时应作废并完整重新拉取。
	fx := &marketFixture{}
	fx.setIndex(marketIndexJSON(entryFor("test.legacy", "1.0.0", "/archive/main.zip", map[string]any{"subdir": "test.legacy"})), `"v1"`)
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	s, _, _, cacheDir := newMarketTestService(t, []settings.MarketSource{
		{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true},
	})
	legacy := map[string]any{
		"sourceUrl": srv.URL + "/index.json",
		"etag":      `"v1"`,
		"fetchedAt": "2026-12-19T00:00:00Z",
		"index": map[string]any{
			"schemaVersion": 1,
			"plugins": []map[string]any{{
				"id": "test.legacy", "name": map[string]any{}, "version": "1.0.0", "apiVersion": "1",
				"description": map[string]any{}, "changelog": map[string]any{},
				"download": srv.URL + "/archive/main.zip", "subdir": "test.legacy",
			}},
		},
	}
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(s.marketCachePath(settings.OfficialMarketSourceID), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	view := s.GetMarketPlugins(false)
	if len(view.Plugins) != 1 || view.Plugins[0].Name != "测试插件" || view.Plugins[0].Description != "中文描述" {
		t.Fatalf("legacy cache should be ignored and refetched: %+v", view.Plugins)
	}
	entry := s.readMarketCache(settings.OfficialMarketSourceID)
	if entry == nil || entry.Version != marketCacheVersion || entry.Index.Plugins[0].Name.Get("zh") != "测试插件" {
		t.Fatalf("rewritten cache entry: %+v dir=%s", entry, cacheDir)
	}
}

func TestMarketDisabledSourceAndFetchError(t *testing.T) {
	fx := &marketFixture{}
	fx.setIndex(marketIndexJSON(entryFor("test.x", "1.0.0", "/archive/main.zip", nil)), `"v1"`)
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	s, _, _, _ := newMarketTestService(t, []settings.MarketSource{
		{ID: "disabled", URL: srv.URL + "/index.json", Enabled: false},
		{ID: "broken", URL: srv.URL + "/missing-index.json", Enabled: true},
	})
	view := s.GetMarketPlugins(false)
	if len(view.Sources) != 2 {
		t.Fatalf("sources: %+v", view.Sources)
	}
	if view.Sources[0].Enabled || view.Sources[0].OK {
		t.Fatalf("disabled source should not be fetched: %+v", view.Sources[0])
	}
	if view.Sources[1].OK || view.Sources[1].Error == "" {
		t.Fatalf("broken source should report error: %+v", view.Sources[1])
	}
	if len(view.Plugins) != 0 {
		t.Fatalf("no plugins expected: %+v", view.Plugins)
	}
}

func TestMarketMergeDuplicates(t *testing.T) {
	idxA := func(version string) []byte {
		return marketIndexJSON(entryFor("dup.plugin", version, "/archive/a.zip", map[string]any{"subdir": "dup.plugin"}))
	}
	idxB := func(version string) []byte {
		return marketIndexJSON(entryFor("dup.plugin", version, "/archive/b.zip", map[string]any{"subdir": "dup.plugin"}))
	}
	fx := &marketFixture{}
	fx.setIndex(idxA("1.2.0"), "")
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	// 用同一服务的不同路径区分两个源需要两个 fixture；这里用路径前缀模拟两个独立索引。
	mux := http.NewServeMux()
	var mu sync.Mutex
	indexA := idxA("1.2.0")
	indexB := idxB("1.0.0")
	mux.HandleFunc("/a/index.json", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(indexA)
	})
	mux.HandleFunc("/b/index.json", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(indexB)
	})
	_ = srv
	srv2 := httptest.NewServer(mux)
	defer srv2.Close()

	s, _, _, _ := newMarketTestService(t, []settings.MarketSource{
		{ID: "custom", URL: srv2.URL + "/a/index.json", Enabled: true},
		{ID: settings.OfficialMarketSourceID, URL: srv2.URL + "/b/index.json", Enabled: true},
	})
	// 自定义源版本更高 -> 自定义源胜出。
	view := s.GetMarketPlugins(true)
	if len(view.Plugins) != 1 || view.Plugins[0].Version != "1.2.0" || view.Plugins[0].SourceID != "custom" {
		t.Fatalf("higher version should win: %+v", view.Plugins)
	}
	// 官方源版本更高 -> 官方源胜出。
	mu.Lock()
	indexA = idxA("0.9.0")
	indexB = idxB("1.0.0")
	mu.Unlock()
	view = s.GetMarketPlugins(true)
	if len(view.Plugins) != 1 || view.Plugins[0].Version != "1.0.0" || view.Plugins[0].SourceID != settings.OfficialMarketSourceID {
		t.Fatalf("higher official version should win: %+v", view.Plugins)
	}
	// 版本相同 -> 官方源优先（即使自定义源排序靠前）。
	mu.Lock()
	indexA = idxA("1.0.0")
	indexB = idxB("1.0.0")
	mu.Unlock()
	view = s.GetMarketPlugins(true)
	if len(view.Plugins) != 1 || view.Plugins[0].SourceID != settings.OfficialMarketSourceID {
		t.Fatalf("official should win version tie: %+v", view.Plugins)
	}
}

func TestMarketIncompatibleEntries(t *testing.T) {
	entries := []map[string]any{
		entryFor("test.api2", "1.0.0", "/archive/main.zip", map[string]any{"apiVersion": "2", "subdir": "test.api2"}),
		entryFor("test.plan9", "1.0.0", "/archive/main.zip", map[string]any{"platforms": []string{"plan9"}, "subdir": "test.plan9"}),
		entryFor("test.future", "1.0.0", "/archive/main.zip", map[string]any{"minAppVersion": "9.0.0", "subdir": "test.future"}),
		entryFor("test.ok", "1.0.0", "/archive/main.zip", map[string]any{"subdir": "test.ok"}),
	}
	fx := &marketFixture{}
	fx.setIndex(marketIndexJSON(entries...), "")
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	s, _, _, _ := newMarketTestService(t, []settings.MarketSource{
		{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true},
	})
	view := s.GetMarketPlugins(false)
	if len(view.Plugins) != 4 {
		t.Fatalf("plugins: %+v", view.Plugins)
	}
	byID := map[string]MarketPlugin{}
	for _, p := range view.Plugins {
		byID[p.ID] = p
	}
	for _, id := range []string{"test.api2", "test.plan9", "test.future"} {
		p := byID[id]
		if p.Compatible || p.IncompatibleReason == "" {
			t.Fatalf("%s should be incompatible: %+v", id, p)
		}
		if _, err := s.InstallFromMarket(settings.OfficialMarketSourceID, id); err == nil {
			t.Fatalf("install %s should fail", id)
		}
	}
	if !byID["test.ok"].Compatible || byID["test.ok"].IncompatibleReason != "" {
		t.Fatalf("test.ok should be compatible: %+v", byID["test.ok"])
	}
}

func TestMarketIncompatibleUpdateNotOffered(t *testing.T) {
	fx := &marketFixture{}
	fx.setZip("main.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.alpha/manifest.json": manifestJSON("test.alpha", "1.0.0"),
		"repo-main/test.alpha/plugin.js":     "// v1",
	}))
	fx.setIndex(marketIndexJSON(entryFor("test.alpha", "1.0.0", "/archive/main.zip", map[string]any{"subdir": "test.alpha"})), `"v1"`)
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	s, _, _, _ := newMarketTestService(t, []settings.MarketSource{
		{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true},
	})
	if _, err := s.InstallFromMarket(settings.OfficialMarketSourceID, "test.alpha"); err != nil {
		t.Fatalf("install: %v", err)
	}

	// 新版本要求更高宿主版本 -> 不兼容：已安装条目不应标记可更新。
	fx.setIndex(marketIndexJSON(entryFor("test.alpha", "1.1.0", "/archive/v2.zip", map[string]any{
		"minAppVersion": "9.0.0", "subdir": "test.alpha",
	})), `"v2"`)
	for _, view := range []MarketView{s.GetMarketPlugins(true), s.CheckPluginUpdates()} {
		if len(view.Plugins) != 1 {
			t.Fatalf("plugins: %+v", view.Plugins)
		}
		p := view.Plugins[0]
		if !p.Installed || p.InstalledVersion != "1.0.0" {
			t.Fatalf("installed flags: %+v", p)
		}
		if p.Compatible || p.IncompatibleReason == "" {
			t.Fatalf("entry should be incompatible: %+v", p)
		}
		if p.UpdateAvailable {
			t.Fatalf("incompatible entry must not offer update: %+v", p)
		}
	}
	if _, err := s.UpdatePlugin(settings.OfficialMarketSourceID, "test.alpha"); err == nil {
		t.Fatal("updating to an incompatible market entry should fail")
	}
}

func TestMarketInstallZipSafety(t *testing.T) {
	fx := &marketFixture{}
	fx.setZip("evil.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.evil/manifest.json": manifestJSON("test.evil", "1.0.0"),
		"repo-main/test.evil/plugin.js":     "// evil",
		"../../escaped.txt":                 "escape",
	}))
	fx.setZip("wrong.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.wrong/manifest.json": manifestJSON("test.other", "1.0.0"),
		"repo-main/test.wrong/plugin.js":     "// wrong",
	}))
	fx.setZip("version.zip", makeZipBytes(t, map[string]string{
		"repo-main/test.version/manifest.json": manifestJSON("test.version", "9.9.9"),
		"repo-main/test.version/plugin.js":     "// version mismatch",
	}))
	fx.setIndex(marketIndexJSON(
		entryFor("test.evil", "1.0.0", "/archive/evil.zip", map[string]any{"subdir": "test.evil"}),
		entryFor("test.wrong", "1.0.0", "/archive/wrong.zip", map[string]any{"subdir": "test.wrong"}),
		entryFor("test.version", "1.0.0", "/archive/version.zip", map[string]any{"subdir": "test.version"}),
	), "")
	srv := httptest.NewServer(fx.handler())
	defer srv.Close()
	s, _, pluginDir, cacheDir := newMarketTestService(t, []settings.MarketSource{
		{ID: settings.OfficialMarketSourceID, URL: srv.URL + "/index.json", Enabled: true},
	})
	if _, err := s.InstallFromMarket(settings.OfficialMarketSourceID, "test.evil"); err != nil {
		t.Fatalf("install evil zip: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "test.evil", "manifest.json")); err != nil {
		t.Fatalf("plugin manifest missing: %v", err)
	}
	for _, p := range []string{
		filepath.Join(filepath.Dir(pluginDir), "escaped.txt"),
		filepath.Join(pluginDir, "escaped.txt"),
		filepath.Join(cacheDir, "escaped.txt"),
		filepath.Join(cacheDir, "..", "escaped.txt"),
	} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("zip-slip file escaped to %s", p)
		}
	}
	if _, err := s.InstallFromMarket(settings.OfficialMarketSourceID, "test.wrong"); err == nil {
		t.Fatal("id mismatch should fail install")
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "test.wrong")); !os.IsNotExist(err) {
		t.Fatalf("failed install should not leave target dir: %v", err)
	}
	if _, err := s.InstallFromMarket(settings.OfficialMarketSourceID, "test.version"); err == nil || !strings.Contains(err.Error(), "9.9.9") {
		t.Fatalf("version mismatch should fail install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "test.version")); !os.IsNotExist(err) {
		t.Fatalf("version-mismatch install should not leave target dir: %v", err)
	}
}

// TestMarketLiveOfficial 默认跳过；设置 NOWQS_MARKET_LIVE=1 时访问真实官方市场源，
// 验证索引拉取、下载归档、按 subdir 安装与卸载整条链路（需外网）。
func TestMarketLiveOfficial(t *testing.T) {
	if os.Getenv("NOWQS_MARKET_LIVE") != "1" {
		t.Skip("set NOWQS_MARKET_LIVE=1 to run live market test")
	}
	s, _, pluginDir, _ := newMarketTestService(t, settings.DefaultMarketSources())
	view := s.GetMarketPlugins(true)
	if len(view.Sources) != 1 || !view.Sources[0].OK || view.Sources[0].FromCache {
		t.Fatalf("official source fetch failed: %+v", view.Sources)
	}
	if len(view.Plugins) == 0 {
		t.Fatalf("official market returned no plugins")
	}
	var target *MarketPlugin
	for i := range view.Plugins {
		p := view.Plugins[i]
		t.Logf("market: %s@%s compatible=%v source=%s", p.ID, p.Version, p.Compatible, p.SourceID)
		if target == nil && p.Compatible {
			cp := p
			target = &cp
		}
	}
	if target == nil {
		t.Fatal("no compatible plugin in official market")
	}
	res, err := s.InstallFromMarket(target.SourceID, target.ID)
	if err != nil {
		t.Fatalf("install %s: %v", target.ID, err)
	}
	if res.ID != target.ID || res.Version != target.Version {
		t.Fatalf("install result mismatch: %+v vs %+v", res, *target)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, target.ID, "manifest.json")); err != nil {
		t.Fatalf("installed manifest missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginDir, target.ID, "plugin.js")); err != nil {
		t.Fatalf("installed plugin.js missing: %v", err)
	}
	after := s.GetMarketPlugins(false)
	for _, p := range after.Plugins {
		if p.ID == target.ID && (!p.Installed || p.InstalledVersion != target.Version || p.UpdateAvailable) {
			t.Fatalf("installed flags after live install: %+v", p)
		}
	}
	if err := s.UninstallPlugin(target.ID); err != nil {
		t.Fatalf("uninstall %s: %v", target.ID, err)
	}
	if len(s.ListPlugins()) != 0 {
		t.Fatalf("plugins after live uninstall: %+v", s.ListPlugins())
	}
}

func TestMarketSourceManagement(t *testing.T) {
	s, cfg, _, _ := newMarketTestService(t, settings.DefaultMarketSources())

	if err := s.SaveMarketSettings([]MarketSourceInfo{{ID: "x", Name: "bad", URL: "ftp://example.com/index.json", Enabled: true}}, false); err == nil {
		t.Fatal("non-http source URL should be rejected")
	}
	if err := s.SaveMarketSettings([]MarketSourceInfo{{ID: "x", Name: "empty", URL: "  ", Enabled: true}}, false); err == nil {
		t.Fatal("empty source URL should be rejected")
	}

	// 新增空 ID 源自动分配 src-*；重复 URL 去重；名称与开关保留。
	err := s.SaveMarketSettings([]MarketSourceInfo{
		{ID: "", Name: " 我的源 ", URL: "https://example.com/market/index.json", Enabled: true},
		{ID: "", Name: "dup", URL: "https://example.com/market/index.json", Enabled: false},
	}, true)
	if err != nil {
		t.Fatalf("save sources: %v", err)
	}
	got := s.GetMarketSettings()
	if !got.AutoCheckUpdates || got.OfficialURL != settings.OfficialMarketURL || got.OfficialID != settings.OfficialMarketSourceID {
		t.Fatalf("market settings meta: %+v", got)
	}
	if len(got.Sources) != 1 {
		t.Fatalf("duplicate URL should be deduped: %+v", got.Sources)
	}
	src := got.Sources[0]
	if src.ID == "" || src.ID == settings.OfficialMarketSourceID || src.Name != "我的源" || !src.Enabled || src.Official || src.DisplayName != "我的源" {
		t.Fatalf("normalized source: %+v", src)
	}
	if cfg.Plugins.AutoCheckUpdates != true || len(cfg.Plugins.MarketSources) != 1 {
		t.Fatalf("saved config: %+v", cfg.Plugins)
	}

	many := make([]MarketSourceInfo, marketMaxSources+1)
	for i := range many {
		many[i] = MarketSourceInfo{ID: "", Name: "s", URL: fmt.Sprintf("https://example.com/%d/index.json", i), Enabled: true}
	}
	if err := s.SaveMarketSettings(many, false); err == nil {
		t.Fatal("too many sources should fail")
	}

	// 显式清空全部源 -> 保持空数组。
	if err := s.SaveMarketSettings(nil, false); err != nil {
		t.Fatalf("save empty: %v", err)
	}
	if cfg.Plugins.MarketSources == nil || len(cfg.Plugins.MarketSources) != 0 {
		t.Fatalf("explicit empty sources: %+v", cfg.Plugins.MarketSources)
	}
	if view := s.GetMarketPlugins(false); len(view.Sources) != 0 || len(view.Plugins) != 0 {
		t.Fatalf("empty source view: %+v", view)
	}

	// 恢复默认源。
	reset := s.ResetMarketSources()
	if len(reset.Sources) != 1 || reset.Sources[0].ID != settings.OfficialMarketSourceID || reset.Sources[0].URL != settings.OfficialMarketURL {
		t.Fatalf("reset sources: %+v", reset.Sources)
	}
}
