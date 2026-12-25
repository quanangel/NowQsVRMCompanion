package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nowqsvrmcompanion/internal/appmeta"
	"nowqsvrmcompanion/internal/updatemeta"
	"nowqsvrmcompanion/settings"
)

type assetSpec struct {
	os   string
	arch string
	kind string
	name string
}

type manifestServer struct {
	t            *testing.T
	srv          *httptest.Server
	mu           sync.Mutex
	manifest     []byte
	assets       map[string][]byte
	fetches      int
	failManifest bool
	failAsset    bool
}

func newManifestServer(t *testing.T) *manifestServer {
	t.Helper()
	ms := &manifestServer{t: t, assets: map[string][]byte{}}
	ms.srv = httptest.NewServer(http.HandlerFunc(ms.handle))
	t.Cleanup(ms.srv.Close)
	return ms
}

func (m *manifestServer) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case r.URL.Path == "/latest.json":
		m.fetches++
		if m.failManifest {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(m.manifest)
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		if m.failAsset {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/assets/")
		data, ok := m.assets[name]
		if !ok {
			http.Error(w, "missing", http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

func (m *manifestServer) fetchCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fetches
}

func (m *manifestServer) setFailManifest(fail bool) {
	m.mu.Lock()
	m.failManifest = fail
	m.mu.Unlock()
}

func (m *manifestServer) setFailAsset(fail bool) {
	m.mu.Lock()
	m.failAsset = fail
	m.mu.Unlock()
}

func (m *manifestServer) setAssetData(name string, data []byte) {
	m.mu.Lock()
	m.assets[name] = data
	m.mu.Unlock()
}

func (m *manifestServer) setManifest(version string, files map[string][]byte, specs []assetSpec) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setManifestLocked(version, files, specs, "", nil)
}

func (m *manifestServer) setManifestWithMin(version string, files map[string][]byte, specs []assetSpec, minAppVersion string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setManifestLocked(version, files, specs, minAppVersion, nil)
}

func (m *manifestServer) setManifestLocked(version string, files map[string][]byte, specs []assetSpec, minAppVersion string, mutate func(*updatemeta.Manifest)) {
	assets := make([]updatemeta.Asset, 0, len(specs))
	for _, sp := range specs {
		data := files[sp.name]
		sum := sha256.Sum256(data)
		assets = append(assets, updatemeta.Asset{
			OS:     sp.os,
			Arch:   sp.arch,
			Kind:   sp.kind,
			Name:   sp.name,
			URL:    m.srv.URL + "/assets/" + sp.name,
			Size:   int64(len(data)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		m.assets[sp.name] = data
	}
	man := updatemeta.Manifest{
		SchemaVersion: updatemeta.SchemaVersion,
		Version:       version,
		PublishedAt:   "2026-12-26T00:00:00Z",
		Channel:       updatemeta.ChannelStable,
		PageURL:       m.srv.URL + "/releases/tag/v" + version,
		MinAppVersion: minAppVersion,
		Notes:         updatemeta.Notes{Zh: "中文更新说明", En: "English release notes"},
		Assets:        assets,
	}
	if mutate != nil {
		mutate(&man)
	}
	raw, err := json.Marshal(&man)
	if err != nil {
		m.t.Fatalf("marshal manifest: %v", err)
	}
	m.manifest = raw
}

func (m *manifestServer) manifestURL() string {
	return m.srv.URL + "/latest.json"
}

func nextTestVersion(t *testing.T) string {
	t.Helper()
	v, err := updatemeta.ParseStableVersion(appmeta.Version)
	if err != nil {
		t.Fatalf("appmeta.Version invalid: %v", err)
	}
	return updatemeta.Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}.String()
}

type testHarness struct {
	t         *testing.T
	svc       *Service
	cfg       *settings.Config
	configDir string
	mu        sync.Mutex
	saves     int
	emits     []State
	quitCh    chan struct{}
	quitOnce  sync.Once
	planPath  string
}

func newTestHarness(t *testing.T, ms *manifestServer, target Target, cfg *settings.Config, now func() time.Time) *testHarness {
	t.Helper()
	if cfg == nil {
		cfg = settings.Default()
	}
	if now == nil {
		now = time.Now
	}
	h := &testHarness{
		t:         t,
		cfg:       cfg,
		configDir: t.TempDir(),
		quitCh:    make(chan struct{}),
	}
	opts := Options{
		Config:        cfg,
		Save:          func() { h.mu.Lock(); h.saves++; h.mu.Unlock() },
		ConfigDir:     h.configDir,
		ManifestURL:   ms.manifestURL(),
		AllowLoopback: true,
		Target:        target,
		HTTPClient:    ms.srv.Client(),
		Now:           now,
		CanWriteDir:   func(string) bool { return true },
		Emit: func(name string, data any) {
			if name != updateStateEvent {
				return
			}
			st, ok := data.(State)
			if !ok {
				return
			}
			h.mu.Lock()
			h.emits = append(h.emits, st)
			h.mu.Unlock()
		},
		Quit: func() { h.quitOnce.Do(func() { close(h.quitCh) }) },
		startApply: func(planPath string) error {
			h.mu.Lock()
			h.planPath = planPath
			h.mu.Unlock()
			return nil
		},
	}
	h.svc = NewServiceWithOptions(opts)
	return h
}

func (h *testHarness) saveCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.saves
}

func (h *testHarness) states() []State {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]State, len(h.emits))
	copy(out, h.emits)
	return out
}

func (h *testHarness) appliedPlanPath() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.planPath
}

func (h *testHarness) waitQuit() {
	h.t.Helper()
	select {
	case <-h.quitCh:
	case <-time.After(3 * time.Second):
		h.t.Fatal("InstallUpdate did not request quit")
	}
}

func TestServiceCheckDownloadAndApplyFile(t *testing.T) {
	ms := newManifestServer(t)
	next := nextTestVersion(t)
	files := map[string][]byte{"NowQsVRMCompanion.exe": []byte("new-exe-content-123")}
	ms.setManifest(next, files, []assetSpec{{"windows", "amd64", updatemeta.KindExe, "NowQsVRMCompanion.exe"}})

	installDir := t.TempDir()
	target := filepath.Join(installDir, "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old-exe-content")

	fixedNow := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, func() time.Time { return fixedNow })

	st := h.svc.CheckUpdate(true)
	if st.Status != StatusAvailable || st.LatestVersion != next || st.CurrentVersion != appmeta.Version {
		t.Fatalf("check state: %+v", st)
	}
	if st.NotesZh != "中文更新说明" || st.NotesEn != "English release notes" {
		t.Fatalf("notes not propagated: %+v", st)
	}
	if st.AssetKind != updatemeta.KindExe || st.AssetName != "NowQsVRMCompanion.exe" || st.AssetSize != int64(len(files["NowQsVRMCompanion.exe"])) || st.AssetSHA256 == "" {
		t.Fatalf("asset metadata: %+v", st)
	}
	if !st.AutoInstall || st.ManualOnly || st.Progress != 0 || st.InstallCommand != "" {
		t.Fatalf("asset flags: %+v", st)
	}
	if st.LastCheckAt != fixedNow.Format(time.RFC3339) || h.cfg.Updates.LastAutoCheckAt != st.LastCheckAt {
		t.Fatalf("lastCheckAt mismatch: state=%q cfg=%q", st.LastCheckAt, h.cfg.Updates.LastAutoCheckAt)
	}
	if h.saveCount() == 0 {
		t.Fatal("check attempt should persist config")
	}
	if h.cfg.Updates.AutoCheck != true {
		t.Fatal("autoCheck should remain enabled by default")
	}
	states := h.states()
	if len(states) < 2 || states[0].Status != StatusChecking || states[len(states)-1].Status != StatusAvailable {
		t.Fatalf("unexpected emitted states: %+v", states)
	}

	if err := h.svc.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate: %v", err)
	}
	st = h.svc.GetUpdateState()
	if st.Status != StatusStaged || st.Progress != 1 || st.DownloadedBytes != st.AssetSize || st.Error != "" {
		t.Fatalf("staged state: %+v", st)
	}
	stagedPath := filepath.Join(h.configDir, "updates", next, "NowQsVRMCompanion.exe")
	if got := readTestFile(t, stagedPath); got != "new-exe-content-123" {
		t.Fatalf("staged file content: %q", got)
	}
	if _, err := os.Stat(stagedPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part should be gone after staging: %v", err)
	}

	if err := h.svc.InstallUpdate(); err != nil {
		t.Fatalf("InstallUpdate: %v", err)
	}
	if st = h.svc.GetUpdateState(); st.Status != StatusApplying {
		t.Fatalf("state should be applying: %+v", st)
	}
	h.waitQuit()

	planPath := h.appliedPlanPath()
	if planPath == "" {
		t.Fatal("startApply did not receive plan path")
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read plan: %v", err)
	}
	var plan applyPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("parse plan: %v", err)
	}
	if err := validateApplyPlan(&plan); err != nil {
		t.Fatalf("generated plan invalid: %v", err)
	}
	if plan.Kind != applyKindReplaceFile || plan.Payload != stagedPath || plan.PayloadSHA256 != st.AssetSHA256 ||
		plan.Target != filepath.Clean(target) || plan.Backup != filepath.Clean(target)+".old" || plan.Launch != filepath.Clean(target) {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if plan.ParentPID != os.Getpid() {
		t.Fatalf("parent pid = %d, want %d", plan.ParentPID, os.Getpid())
	}

	var launchedExe string
	if err := applyPlanNow(&plan, func(exe string, args []string) error {
		launchedExe = exe
		return nil
	}); err != nil {
		t.Fatalf("simulate helper apply: %v", err)
	}
	if launchedExe != target {
		t.Fatalf("launched %q, want %q", launchedExe, target)
	}
	if got := readTestFile(t, target); got != "new-exe-content-123" {
		t.Fatalf("target after apply: %q", got)
	}
	if got := readTestFile(t, target+".old"); got != "old-exe-content" {
		t.Fatalf("backup after apply: %q", got)
	}
	foundStaged, foundApplying := false, false
	for _, s := range h.states() {
		if s.Status == StatusStaged {
			foundStaged = true
		}
		if s.Status == StatusApplying {
			foundApplying = true
		}
	}
	if !foundStaged || !foundApplying {
		t.Fatalf("missing staged/applying events: %+v", h.states())
	}
}

func TestServiceDownloadFailures(t *testing.T) {
	next := nextTestVersion(t)
	const assetName = "NowQsVRMCompanion.exe"
	specs := []assetSpec{{"windows", "amd64", updatemeta.KindExe, assetName}}

	t.Run("hash mismatch", func(t *testing.T) {
		ms := newManifestServer(t)
		files := map[string][]byte{assetName: []byte("good")}
		ms.setManifest(next, files, specs)
		ms.setAssetData(assetName, []byte("evil")) // 同长度不同内容 → 哈希失败
		target := filepath.Join(t.TempDir(), assetName)
		writeTestFile(t, target, "old")
		h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
		if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
			t.Fatalf("check: %+v", st)
		}
		if err := h.svc.DownloadUpdate(); err == nil {
			t.Fatal("hash mismatch should fail")
		}
		st := h.svc.GetUpdateState()
		if st.Status != StatusError || st.Error == "" {
			t.Fatalf("error state: %+v", st)
		}
		dir := filepath.Join(h.configDir, "updates", next)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			t.Fatalf("no file should remain after failed verification, found %s", e.Name())
		}
		if got := readTestFile(t, target); got != "old" {
			t.Fatalf("target must stay untouched: %q", got)
		}

		// 修复远端数据后，从 error 状态重试下载应成功。
		ms.setAssetData(assetName, []byte("good"))
		if err := h.svc.DownloadUpdate(); err != nil {
			t.Fatalf("retry download: %v", err)
		}
		if st := h.svc.GetUpdateState(); st.Status != StatusStaged {
			t.Fatalf("retry state: %+v", st)
		}
	})

	t.Run("too large", func(t *testing.T) {
		ms := newManifestServer(t)
		files := map[string][]byte{assetName: []byte("12345678")}
		ms.setManifestLocked(next, files, specs, "", func(m *updatemeta.Manifest) {
			m.Assets[0].Size = 4 // 实际返回 8 字节，超过清单大小
		})
		target := filepath.Join(t.TempDir(), assetName)
		writeTestFile(t, target, "old")
		h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
		if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
			t.Fatalf("check: %+v", st)
		}
		if err := h.svc.DownloadUpdate(); err == nil {
			t.Fatal("oversized download should fail")
		}
		if st := h.svc.GetUpdateState(); st.Status != StatusError || st.Error == "" {
			t.Fatalf("error state: %+v", st)
		}
	})

	t.Run("size mismatch", func(t *testing.T) {
		ms := newManifestServer(t)
		files := map[string][]byte{assetName: []byte("1234")}
		ms.setManifestLocked(next, files, specs, "", func(m *updatemeta.Manifest) {
			m.Assets[0].Size = 8 // 实际只返回 4 字节
		})
		target := filepath.Join(t.TempDir(), assetName)
		writeTestFile(t, target, "old")
		h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
		if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
			t.Fatalf("check: %+v", st)
		}
		if err := h.svc.DownloadUpdate(); err == nil {
			t.Fatal("short download should fail")
		}
		if st := h.svc.GetUpdateState(); st.Status != StatusError || st.Error == "" {
			t.Fatalf("error state: %+v", st)
		}
	})

	t.Run("http error", func(t *testing.T) {
		ms := newManifestServer(t)
		files := map[string][]byte{assetName: []byte("good")}
		ms.setManifest(next, files, specs)
		ms.setFailAsset(true)
		target := filepath.Join(t.TempDir(), assetName)
		writeTestFile(t, target, "old")
		h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
		if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
			t.Fatalf("check: %+v", st)
		}
		if err := h.svc.DownloadUpdate(); err == nil {
			t.Fatal("HTTP 404 should fail")
		}
		if st := h.svc.GetUpdateState(); st.Status != StatusError || !strings.Contains(st.Error, "404") {
			t.Fatalf("error state: %+v", st)
		}
	})
}

func TestServiceAutoCheckThrottleAndManualForce(t *testing.T) {
	ms := newManifestServer(t)
	next := nextTestVersion(t)
	files := map[string][]byte{"NowQsVRMCompanion.exe": []byte("new")}
	specs := []assetSpec{{"windows", "amd64", updatemeta.KindExe, "NowQsVRMCompanion.exe"}}
	ms.setManifest(next, files, specs)
	target := filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old")

	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, func() time.Time { return now })

	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 1 {
		t.Fatalf("first auto check fetches = %d", got)
	}
	if st := h.svc.GetUpdateState(); st.Status != StatusAvailable || st.LatestVersion != next {
		t.Fatalf("auto check state: %+v", st)
	}
	if h.cfg.Updates.LastAutoCheckAt != now.Format(time.RFC3339) {
		t.Fatalf("lastAutoCheckAt = %q", h.cfg.Updates.LastAutoCheckAt)
	}

	// 24 小时内不再自动检查。
	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 1 {
		t.Fatalf("throttled auto check should not fetch, got %d", got)
	}
	now = now.Add(23 * time.Hour)
	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 1 {
		t.Fatalf("23h auto check should not fetch, got %d", got)
	}
	now = now.Add(1 * time.Hour)
	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 2 {
		t.Fatalf("24h auto check should fetch, got %d", got)
	}

	// 关闭自动检查后，即使超过 24 小时也不自动请求。
	if err := h.svc.SetAutoCheck(false); err != nil {
		t.Fatalf("SetAutoCheck: %v", err)
	}
	if h.cfg.Updates.AutoCheck || h.svc.GetUpdateState().AutoCheck {
		t.Fatal("autoCheck should be disabled")
	}
	now = now.Add(48 * time.Hour)
	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 2 {
		t.Fatalf("disabled auto check should not fetch, got %d", got)
	}

	// 手动检查强制刷新：不受关闭与节流影响。
	statesBefore := len(h.states())
	if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
		t.Fatalf("manual check state: %+v", st)
	}
	if got := ms.fetchCount(); got != 3 {
		t.Fatalf("manual check fetches = %d", got)
	}
	if len(h.states()) <= statesBefore {
		t.Fatal("manual check should emit events")
	}
	next2 := nextTestVersion2(t)
	ms.setManifest(next2, map[string][]byte{"NowQsVRMCompanion.exe": []byte("newer")}, specs)
	if st := h.svc.CheckUpdate(true); st.LatestVersion != next2 || st.Status != StatusAvailable {
		t.Fatalf("manual force refresh state: %+v", st)
	}
	if got := ms.fetchCount(); got != 4 {
		t.Fatalf("force refresh fetches = %d", got)
	}
}

func nextTestVersion2(t *testing.T) string {
	t.Helper()
	v, err := updatemeta.ParseStableVersion(appmeta.Version)
	if err != nil {
		t.Fatalf("appmeta.Version invalid: %v", err)
	}
	return updatemeta.Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 2}.String()
}

func TestServiceAutoCheckSilentFailureAndManualError(t *testing.T) {
	ms := newManifestServer(t)
	ms.setFailManifest(true)
	target := filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old")
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, func() time.Time { return now })

	h.svc.AutoCheck()
	if got := ms.fetchCount(); got != 1 {
		t.Fatalf("auto fetch count = %d", got)
	}
	st := h.svc.GetUpdateState()
	if st.Status != StatusIdle || st.Error != "" {
		t.Fatalf("auto failure must be silent, got %+v", st)
	}
	if len(h.states()) != 0 {
		t.Fatalf("auto failure must not emit state events: %+v", h.states())
	}
	if h.cfg.Updates.LastAutoCheckAt == "" {
		t.Fatal("auto check attempt should still be recorded for throttling")
	}

	st = h.svc.CheckUpdate(true)
	if st.Status != StatusError || st.Error == "" {
		t.Fatalf("manual failure state: %+v", st)
	}
	if got := ms.fetchCount(); got != 2 {
		t.Fatalf("manual fetch count = %d", got)
	}

	// 恢复服务且清单版本等于当前版本 → up_to_date，清理旧更新信息。
	ms.setFailManifest(false)
	ms.setManifest(appmeta.Version, map[string][]byte{"NowQsVRMCompanion.exe": []byte("same")}, []assetSpec{{"windows", "amd64", updatemeta.KindExe, "NowQsVRMCompanion.exe"}})
	st = h.svc.CheckUpdate(true)
	if st.Status != StatusUpToDate || st.LatestVersion != appmeta.Version || st.Error != "" {
		t.Fatalf("up-to-date state: %+v", st)
	}
	if st.NotesZh != "" || st.NotesEn != "" || st.AssetName != "" || st.DownloadDir != "" {
		t.Fatalf("up-to-date state should clear update details: %+v", st)
	}
}

func TestServiceManualInstallDebAndNoAsset(t *testing.T) {
	next := nextTestVersion(t)
	files := map[string][]byte{"NowQsVRMCompanion.deb": []byte("deb-package-bytes")}
	specs := []assetSpec{{"linux", "amd64", updatemeta.KindDeb, "NowQsVRMCompanion.deb"}}

	t.Run("deb download and manual command", func(t *testing.T) {
		ms := newManifestServer(t)
		ms.setManifest(next, files, specs)
		h := newTestHarness(t, ms, Target{
			OS:         "linux",
			Arch:       "amd64",
			Executable: "/usr/local/bin/NowQsVRMCompanion",
			OSRelease:  "ID=ubuntu\nID_LIKE=debian\n",
		}, nil, nil)
		st := h.svc.CheckUpdate(true)
		if st.Status != StatusAvailable || st.AssetKind != updatemeta.KindDeb || st.AssetName != "NowQsVRMCompanion.deb" {
			t.Fatalf("deb check state: %+v", st)
		}
		if st.AutoInstall || st.ManualOnly {
			t.Fatalf("deb should download then require manual install: %+v", st)
		}
		if err := h.svc.DownloadUpdate(); err != nil {
			t.Fatalf("DownloadUpdate: %v", err)
		}
		st = h.svc.GetUpdateState()
		staged := filepath.Join(h.configDir, "updates", next, "NowQsVRMCompanion.deb")
		if st.Status != StatusStaged || !strings.Contains(st.InstallCommand, `sudo apt install "`+staged+`"`) {
			t.Fatalf("deb staged state: %+v", st)
		}
		if got := readTestFile(t, staged); got != "deb-package-bytes" {
			t.Fatalf("staged deb content: %q", got)
		}
		if err := h.svc.InstallUpdate(); err == nil {
			t.Fatal("manual-only install should be rejected")
		}
		if st = h.svc.GetUpdateState(); st.Status != StatusStaged {
			t.Fatalf("manual install rejection must keep staged state: %+v", st)
		}
	})

	t.Run("no matching asset for arch", func(t *testing.T) {
		ms := newManifestServer(t)
		ms.setManifest(next, files, specs) // 只有 amd64，无 armhf
		h := newTestHarness(t, ms, Target{
			OS:         "linux",
			Arch:       "arm",
			Executable: "/usr/local/bin/NowQsVRMCompanion",
			OSRelease:  "ID=debian\n",
		}, nil, nil)
		st := h.svc.CheckUpdate(true)
		if st.Status != StatusAvailable || !st.ManualOnly || st.AssetName != "" || st.AutoInstall {
			t.Fatalf("no-asset state: %+v", st)
		}
		if st.PageURL == "" {
			t.Fatal("page URL should be set for manual download")
		}
		if err := h.svc.DownloadUpdate(); err == nil {
			t.Fatal("download without asset should fail")
		}
		if st = h.svc.GetUpdateState(); st.Status != StatusError || st.Error == "" {
			t.Fatalf("no-asset download error state: %+v", st)
		}
	})
}

func TestServiceMinAppVersionForcesManual(t *testing.T) {
	ms := newManifestServer(t)
	next := nextTestVersion(t)
	files := map[string][]byte{"NowQsVRMCompanion.exe": []byte("new")}
	ms.setManifestWithMin(next, files, []assetSpec{{"windows", "amd64", updatemeta.KindExe, "NowQsVRMCompanion.exe"}}, "99.0.0")
	target := filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old")
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
	st := h.svc.CheckUpdate(true)
	if st.Status != StatusAvailable || !st.ManualOnly || st.AssetName != "" || st.AutoInstall {
		t.Fatalf("outdated app should be guided to release page: %+v", st)
	}
}

func TestServiceMacStagingAndPlan(t *testing.T) {
	next := nextTestVersion(t)
	root := t.TempDir()
	zipPath := filepath.Join(root, "mac.zip")
	writeMacZip(t, zipPath, next, true)
	zipData, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	ms := newManifestServer(t)
	ms.setManifest(next, map[string][]byte{"NowQsVRMCompanion-macos-universal.zip": zipData}, []assetSpec{{"darwin", "universal", updatemeta.KindMacZip, "NowQsVRMCompanion-macos-universal.zip"}})

	appPath := filepath.Join(root, "NowQsVRMCompanion.app")
	exe := filepath.Join(appPath, "Contents", "MacOS", "NowQsVRMCompanion")
	writeTestFile(t, exe, "old-mac-binary")
	h := newTestHarness(t, ms, Target{OS: "darwin", Arch: "arm64", Executable: exe}, nil, nil)

	st := h.svc.CheckUpdate(true)
	if st.Status != StatusAvailable || st.AssetKind != updatemeta.KindMacZip || !st.AutoInstall || st.ManualOnly {
		t.Fatalf("mac check state: %+v", st)
	}
	if err := h.svc.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate: %v", err)
	}
	if err := h.svc.InstallUpdate(); err != nil {
		t.Fatalf("InstallUpdate: %v", err)
	}
	h.waitQuit()
	planPath := h.appliedPlanPath()
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read plan: %v", err)
	}
	var plan applyPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("parse plan: %v", err)
	}
	if err := validateApplyPlan(&plan); err != nil {
		t.Fatalf("invalid mac plan: %v", err)
	}
	if plan.Kind != applyKindReplaceApp {
		t.Fatalf("mac plan kind = %q", plan.Kind)
	}
	if !samePath(plan.Target, appPath) || !samePath(plan.Launch, appPath) {
		t.Fatalf("mac plan target/launch = %q / %q, want %q", plan.Target, plan.Launch, appPath)
	}
	if plan.Backup != filepath.Clean(plan.Target)+".old" {
		t.Fatalf("mac plan backup = %q", plan.Backup)
	}
	plist, err := os.ReadFile(filepath.Join(plan.Payload, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("staged app Info.plist missing: %v", err)
	}
	if !strings.Contains(string(plist), "<string>"+next+"</string>") {
		t.Fatalf("staged app version mismatch: %s", plist)
	}
	if _, err := os.Stat(filepath.Join(plan.Payload, "Contents", "MacOS", "NowQsVRMCompanion")); err != nil {
		t.Fatalf("staged app executable missing: %v", err)
	}
}

func TestServiceMacVersionMismatchRejected(t *testing.T) {
	next := nextTestVersion(t)
	root := t.TempDir()
	zipPath := filepath.Join(root, "mac.zip")
	writeMacZip(t, zipPath, "0.0.1", true) // zip 内版本与清单不一致
	zipData, _ := os.ReadFile(zipPath)
	ms := newManifestServer(t)
	ms.setManifest(next, map[string][]byte{"NowQsVRMCompanion-macos-universal.zip": zipData}, []assetSpec{{"darwin", "universal", updatemeta.KindMacZip, "NowQsVRMCompanion-macos-universal.zip"}})
	appPath := filepath.Join(root, "NowQsVRMCompanion.app")
	exe := filepath.Join(appPath, "Contents", "MacOS", "NowQsVRMCompanion")
	writeTestFile(t, exe, "old")
	h := newTestHarness(t, ms, Target{OS: "darwin", Arch: "arm64", Executable: exe}, nil, nil)
	if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
		t.Fatalf("check: %+v", st)
	}
	if err := h.svc.DownloadUpdate(); err != nil {
		t.Fatalf("download: %v", err)
	}
	if err := h.svc.InstallUpdate(); err == nil {
		t.Fatal("mismatched mac bundle should be rejected")
	}
	if st := h.svc.GetUpdateState(); st.Status != StatusError || st.Error == "" {
		t.Fatalf("error state: %+v", st)
	}
	if h.appliedPlanPath() != "" {
		t.Fatal("helper must not be started on version mismatch")
	}
}

func TestServiceSetAutoCheckPersists(t *testing.T) {
	ms := newManifestServer(t)
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")}, nil, nil)
	before := h.saveCount()
	if err := h.svc.SetAutoCheck(false); err != nil {
		t.Fatalf("SetAutoCheck(false): %v", err)
	}
	if h.cfg.Updates.AutoCheck || h.svc.GetUpdateState().AutoCheck {
		t.Fatal("autoCheck should be false")
	}
	if h.saveCount() <= before {
		t.Fatal("SetAutoCheck should save config")
	}
	if err := h.svc.SetAutoCheck(true); err != nil {
		t.Fatalf("SetAutoCheck(true): %v", err)
	}
	if !h.cfg.Updates.AutoCheck || !h.svc.GetUpdateState().AutoCheck {
		t.Fatal("autoCheck should be true")
	}
}

func TestServiceDismissUpdate(t *testing.T) {
	ms := newManifestServer(t)
	next := nextTestVersion(t)
	ms.setManifest(next, map[string][]byte{"NowQsVRMCompanion.exe": []byte("new")}, []assetSpec{{"windows", "amd64", updatemeta.KindExe, "NowQsVRMCompanion.exe"}})
	target := filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old")
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: target}, nil, nil)
	if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable {
		t.Fatalf("check: %+v", st)
	}
	h.svc.DismissUpdate()
	if st := h.svc.GetUpdateState(); st.Status != StatusIdle || st.Error != "" {
		t.Fatalf("dismissed state: %+v", st)
	}
	// 手动检查可以再次发现同一版本。
	if st := h.svc.CheckUpdate(true); st.Status != StatusAvailable || st.LatestVersion != next {
		t.Fatalf("re-check after dismiss: %+v", st)
	}
}

func TestServiceInstallRejectsNotStaged(t *testing.T) {
	ms := newManifestServer(t)
	h := newTestHarness(t, ms, Target{OS: "windows", Arch: "amd64", Executable: filepath.Join(t.TempDir(), "NowQsVRMCompanion.exe")}, nil, nil)
	if err := h.svc.InstallUpdate(); err == nil {
		t.Fatal("install before staging should fail")
	}
}
