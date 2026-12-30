package window

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nowqsvrmcompanion/settings"
)

func newPluginLifecycleWindowService() (*WindowService, *settings.Config) {
	cfg := &settings.Config{}
	cfg.Windows.PluginPanels = map[string]settings.PluginWindowState{
		"test.a": {
			PluginID:     "test.a",
			Title:        "Old A",
			WindowConfig: settings.WindowConfig{Open: true, Width: 400, Height: 500},
		},
	}
	cfg.Windows.PluginPages = map[string]settings.PluginWindowState{
		"test.a|edit|note|1": {PluginID: "test.a", Page: "edit", Kind: "note", ID: "1", WindowConfig: settings.WindowConfig{Open: true}},
		"test.b|edit|note|2": {PluginID: "test.b", Page: "edit", Kind: "note", ID: "2", WindowConfig: settings.WindowConfig{Open: true}},
	}
	cfg.Windows.PluginSettings = map[string]settings.PluginWindowState{
		"test.a": {PluginID: "test.a", Title: "Old A", WindowConfig: settings.WindowConfig{Open: true}},
	}
	s := &WindowService{
		cfg:                cfg,
		save:               func() {},
		pluginPanels:       map[string]*application.WebviewWindow{},
		pluginPages:        map[string]*application.WebviewWindow{"test.a|edit|note|1": nil, "test.b|edit|note|2": nil},
		pluginSettings:     map[string]*application.WebviewWindow{},
		pluginSettingsBase: map[string]string{"test.a": "Old A"},
	}
	return s, cfg
}

func TestNotifyPluginRemovedClosesOnlyTargetWindows(t *testing.T) {
	s, cfg := newPluginLifecycleWindowService()

	s.NotifyPluginRemoved("test.a")

	if cfg.Windows.PluginPanels["test.a"].Open {
		t.Fatal("plugin panel should be marked closed after removal")
	}
	if cfg.Windows.PluginPanels["test.a"].Width != 400 || cfg.Windows.PluginPanels["test.a"].Height != 500 {
		t.Fatalf("panel geometry should be preserved for reinstall: %+v", cfg.Windows.PluginPanels["test.a"])
	}
	if cfg.Windows.PluginSettings["test.a"].Open {
		t.Fatal("plugin settings window should be marked closed after removal")
	}
	if cfg.Windows.PluginPages["test.a|edit|note|1"].Open {
		t.Fatal("target plugin pages should be marked closed")
	}
	if !cfg.Windows.PluginPages["test.b|edit|note|2"].Open {
		t.Fatal("other plugin pages must stay open")
	}
	if _, ok := s.pluginPages["test.a|edit|note|1"]; ok {
		t.Fatal("target plugin page window should be removed from map")
	}
	if _, ok := s.pluginPages["test.b|edit|note|2"]; !ok {
		t.Fatal("other plugin page window must stay in map")
	}
	if _, ok := s.pluginSettingsBase["test.a"]; ok {
		t.Fatal("settings title base should be cleared after removal")
	}
}

func TestNotifyPluginUpdatedRefreshesTitlesAndClosesPages(t *testing.T) {
	s, cfg := newPluginLifecycleWindowService()

	s.NotifyPluginUpdated("test.a", "New A", true)

	if cfg.Windows.PluginPanels["test.a"].Title != "New A" || !cfg.Windows.PluginPanels["test.a"].Open {
		t.Fatalf("panel title/open after update: %+v", cfg.Windows.PluginPanels["test.a"])
	}
	if cfg.Windows.PluginSettings["test.a"].Title != "New A" || !cfg.Windows.PluginSettings["test.a"].Open {
		t.Fatalf("settings title/open after update: %+v", cfg.Windows.PluginSettings["test.a"])
	}
	if s.pluginSettingsBase["test.a"] != "New A" {
		t.Fatalf("settings title base = %q", s.pluginSettingsBase["test.a"])
	}
	if cfg.Windows.PluginPages["test.a|edit|note|1"].Open {
		t.Fatal("target plugin pages should be closed on update")
	}
	if !cfg.Windows.PluginPages["test.b|edit|note|2"].Open {
		t.Fatal("other plugin pages must stay open on update")
	}

	// 新版本不再声明面板：面板窗口关闭并标记 Open=false
	s.NotifyPluginUpdated("test.a", "New A", false)
	if cfg.Windows.PluginPanels["test.a"].Open {
		t.Fatal("panel should be closed when updated plugin no longer declares a panel")
	}
	if _, ok := s.pluginPanels["test.a"]; ok {
		t.Fatal("panel window should be removed from map when plugin has no panel")
	}
}
