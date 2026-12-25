package updater

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApplyReplaceFileSuccess(t *testing.T) {
	root := t.TempDir()
	installDir := filepath.Join(root, "app")
	target := filepath.Join(installDir, "NowQsVRMCompanion.exe")
	payloadDir := filepath.Join(root, "updates", "0.112.0")
	payload := filepath.Join(payloadDir, "NowQsVRMCompanion.exe")
	writeTestFile(t, target, "old-binary")
	writeTestFile(t, payload, "new-binary")
	sum, err := fileSHA256(payload)
	if err != nil {
		t.Fatal(err)
	}
	plan := &applyPlan{
		Version:       applyPlanVersion,
		ParentPID:     os.Getpid(),
		Kind:          applyKindReplaceFile,
		Payload:       payload,
		PayloadSHA256: sum,
		Target:        target,
		Backup:        target + ".old",
		Launch:        target,
	}
	if err := validateApplyPlan(plan); err != nil {
		t.Fatalf("plan should be valid: %v", err)
	}
	var launchedExe string
	var launchedArgs []string
	err = applyPlanNow(plan, func(exe string, args []string) error {
		launchedExe, launchedArgs = exe, args
		return nil
	})
	if err != nil {
		t.Fatalf("applyPlanNow: %v", err)
	}
	if got := readTestFile(t, target); got != "new-binary" {
		t.Fatalf("target content = %q", got)
	}
	if got := readTestFile(t, plan.Backup); got != "old-binary" {
		t.Fatalf("backup content = %q", got)
	}
	if launchedExe != target || len(launchedArgs) != 0 {
		t.Fatalf("launch = %q %v", launchedExe, launchedArgs)
	}
	if _, err := os.Stat(payload); !os.IsNotExist(err) {
		t.Fatalf("payload should be removed after success: %v", err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func TestApplyReplaceFileRejectsHashMismatch(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "app.exe")
	payload := filepath.Join(root, "payload.exe")
	writeTestFile(t, target, "old-binary")
	writeTestFile(t, payload, "tampered-binary")
	plan := &applyPlan{
		Version:       applyPlanVersion,
		ParentPID:     os.Getpid(),
		Kind:          applyKindReplaceFile,
		Payload:       payload,
		PayloadSHA256: strings.Repeat("0", 64),
		Target:        target,
		Backup:        target + ".old",
		Launch:        target,
	}
	launched := false
	if err := applyPlanNow(plan, func(string, []string) error { launched = true; return nil }); err == nil {
		t.Fatal("hash mismatch should fail")
	}
	if launched {
		t.Fatal("launch must not happen on hash mismatch")
	}
	if got := readTestFile(t, target); got != "old-binary" {
		t.Fatalf("target must stay untouched, got %q", got)
	}
	if _, err := os.Stat(plan.Backup); !os.IsNotExist(err) {
		t.Fatalf("backup must not exist on pre-check failure: %v", err)
	}
}

func TestApplyReplaceFileRollbackOnCopyFailure(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "app.exe")
	payload := filepath.Join(root, "payload.exe")
	writeTestFile(t, target, "old-binary")
	writeTestFile(t, payload, "new-binary")
	sum, _ := fileSHA256(payload)
	// 在目标临时文件位置放一个非空目录，迫使 os.Remove/复制失败，触发回滚。
	writeTestFile(t, filepath.Join(target+".update-new", "blocker"), "x")
	plan := &applyPlan{
		Version:       applyPlanVersion,
		ParentPID:     os.Getpid(),
		Kind:          applyKindReplaceFile,
		Payload:       payload,
		PayloadSHA256: sum,
		Target:        target,
		Backup:        target + ".old",
		Launch:        target,
	}
	launched := false
	if err := applyPlanNow(plan, func(string, []string) error { launched = true; return nil }); err == nil {
		t.Fatal("copy failure should return error")
	}
	if launched {
		t.Fatal("launch must not happen after failed copy")
	}
	if got := readTestFile(t, target); got != "old-binary" {
		t.Fatalf("rollback did not restore old binary, got %q", got)
	}
	if _, err := os.Stat(plan.Backup); !os.IsNotExist(err) {
		t.Fatalf("backup should be moved back to target: %v", err)
	}
}

func TestApplyReplaceFileRollbackOnLaunchFailure(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "app.exe")
	payload := filepath.Join(root, "payload.exe")
	writeTestFile(t, target, "old-binary")
	writeTestFile(t, payload, "new-binary")
	sum, _ := fileSHA256(payload)
	plan := &applyPlan{
		Version:       applyPlanVersion,
		ParentPID:     os.Getpid(),
		Kind:          applyKindReplaceFile,
		Payload:       payload,
		PayloadSHA256: sum,
		Target:        target,
		Backup:        target + ".old",
		Launch:        target,
	}
	err := applyPlanNow(plan, func(string, []string) error { return os.ErrPermission })
	if err == nil {
		t.Fatal("launch failure should return error")
	}
	if got := readTestFile(t, target); got != "old-binary" {
		t.Fatalf("rollback did not restore old binary, got %q", got)
	}
	if _, err := os.Stat(plan.Backup); !os.IsNotExist(err) {
		t.Fatalf("backup should be moved back to target: %v", err)
	}
	if got := readTestFile(t, payload); got != "new-binary" {
		t.Fatalf("payload should remain after rollback, got %q", got)
	}
}

func TestApplyReplaceAppSuccessAndRollback(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "NowQsVRMCompanion.app")
	payload := filepath.Join(root, "stage", "NowQsVRMCompanion.app")
	writeTestFile(t, filepath.Join(target, "Contents", "Info.plist"), "old-plist")
	writeTestFile(t, filepath.Join(target, "Contents", "MacOS", "NowQsVRMCompanion"), "old-bin")
	writeTestFile(t, filepath.Join(payload, "Contents", "Info.plist"), "new-plist")
	writeTestFile(t, filepath.Join(payload, "Contents", "MacOS", "NowQsVRMCompanion"), "new-bin")
	plan := &applyPlan{
		Version:   applyPlanVersion,
		ParentPID: os.Getpid(),
		Kind:      applyKindReplaceApp,
		Payload:   payload,
		Target:    target,
		Backup:    target + ".old",
		Launch:    target,
	}
	if err := validateApplyPlan(plan); err != nil {
		t.Fatalf("valid app plan rejected: %v", err)
	}
	var launchedExe string
	var launchedArgs []string
	if err := applyPlanNow(plan, func(exe string, args []string) error {
		launchedExe, launchedArgs = exe, args
		return nil
	}); err != nil {
		t.Fatalf("applyReplaceApp: %v", err)
	}
	if got := readTestFile(t, filepath.Join(target, "Contents", "Info.plist")); got != "new-plist" {
		t.Fatalf("new app not activated: %q", got)
	}
	if got := readTestFile(t, filepath.Join(plan.Backup, "Contents", "Info.plist")); got != "old-plist" {
		t.Fatalf("old app not kept as backup: %q", got)
	}
	if launchedExe != "open" || len(launchedArgs) != 1 || launchedArgs[0] != target {
		t.Fatalf("unexpected launch: %q %v", launchedExe, launchedArgs)
	}

	// 启动失败：回滚到旧 .app。
	root2 := t.TempDir()
	target2 := filepath.Join(root2, "NowQsVRMCompanion.app")
	payload2 := filepath.Join(root2, "stage", "NowQsVRMCompanion.app")
	writeTestFile(t, filepath.Join(target2, "Contents", "Info.plist"), "old2")
	writeTestFile(t, filepath.Join(payload2, "Contents", "Info.plist"), "new2")
	plan2 := &applyPlan{
		Version:   applyPlanVersion,
		ParentPID: os.Getpid(),
		Kind:      applyKindReplaceApp,
		Payload:   payload2,
		Target:    target2,
		Backup:    target2 + ".old",
		Launch:    target2,
	}
	if err := applyPlanNow(plan2, func(string, []string) error { return os.ErrPermission }); err == nil {
		t.Fatal("launch failure should error")
	}
	if got := readTestFile(t, filepath.Join(target2, "Contents", "Info.plist")); got != "old2" {
		t.Fatalf("app rollback failed: %q", got)
	}
	if _, err := os.Stat(plan2.Backup); !os.IsNotExist(err) {
		t.Fatalf("backup should be moved back: %v", err)
	}
}

func TestValidateApplyPlan(t *testing.T) {
	root := t.TempDir()
	abs := func(name string) string { return filepath.Join(root, name) }
	base := func() *applyPlan {
		return &applyPlan{
			Version:       applyPlanVersion,
			ParentPID:     123,
			Kind:          applyKindReplaceFile,
			Payload:       abs("payload"),
			PayloadSHA256: strings.Repeat("a", 64),
			Target:        abs("target"),
			Backup:        abs("target.old"),
			Launch:        abs("target"),
		}
	}
	if err := validateApplyPlan(base()); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	cases := []struct {
		name string
		fn   func(*applyPlan)
	}{
		{"nil", func(p *applyPlan) { *p = applyPlan{} }},
		{"version", func(p *applyPlan) { p.Version = 2 }},
		{"parentPID", func(p *applyPlan) { p.ParentPID = 0 }},
		{"kind", func(p *applyPlan) { p.Kind = "delete" }},
		{"relative", func(p *applyPlan) { p.Target = "relative/target" }},
		{"root", func(p *applyPlan) { p.Target = string(filepath.Separator) }},
		{"payloadEqTarget", func(p *applyPlan) { p.Payload = p.Target }},
		{"backupEqTarget", func(p *applyPlan) { p.Backup = p.Target }},
		{"badHash", func(p *applyPlan) { p.PayloadSHA256 = "abc" }},
	}
	for _, tc := range cases {
		p := base()
		tc.fn(p)
		if err := validateApplyPlan(p); err == nil {
			t.Errorf("case %s: expected validation error", tc.name)
		}
	}
	if err := validateApplyPlan(nil); err == nil {
		t.Fatal("nil plan should error")
	}
}

func TestPrepareMacApp(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "mac.zip")
	writeMacZip(t, zipPath, "0.112.0", true)
	stageDir := filepath.Join(root, "stage")
	app, err := prepareMacApp(zipPath, stageDir, "0.112.0")
	if err != nil {
		t.Fatalf("prepareMacApp: %v", err)
	}
	if app != stageDir {
		t.Fatalf("stage path = %q", app)
	}
	if st, err := os.Stat(filepath.Join(stageDir, "Contents", "MacOS", "NowQsVRMCompanion")); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("mac executable missing after extract: %v", err)
	}
	if got := readTestFile(t, filepath.Join(stageDir, "Contents", "Info.plist")); !strings.Contains(got, "0.112.0") {
		t.Fatalf("unexpected plist: %q", got)
	}

	// 版本不匹配：报错并清理暂存目录。
	writeMacZip(t, zipPath, "0.111.0", true)
	stage2 := filepath.Join(root, "stage2")
	if _, err := prepareMacApp(zipPath, stage2, "0.112.0"); err == nil {
		t.Fatal("version mismatch should error")
	}
	if _, err := os.Stat(stage2); !os.IsNotExist(err) {
		t.Fatalf("stage dir should be cleaned on mismatch: %v", err)
	}

	// 缺少 .app 结构。
	writeMacZip(t, zipPath, "0.112.0", false)
	if _, err := prepareMacApp(zipPath, filepath.Join(root, "stage3"), "0.112.0"); err == nil {
		t.Fatal("missing bundle should error")
	}
}

func writeMacZip(t *testing.T, path, version string, withApp bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	base := "NowQsVRMCompanion.app/Contents/"
	if withApp {
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
<key>CFBundleVersion</key><string>` + version + `</string>
</dict></plist>`
		for name, content := range map[string]string{
			base + "Info.plist":              plist,
			base + "MacOS/NowQsVRMCompanion": "#!/bin/sh\necho ok\n",
		} {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		w, _ := zw.Create("readme.txt")
		_, _ = w.Write([]byte("no app"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunApplyIfRequestedArgs(t *testing.T) {
	if handled, code := RunApplyIfRequested(nil); handled || code != 0 {
		t.Fatalf("no args should not be handled: handled=%v code=%d", handled, code)
	}
	if handled, code := RunApplyIfRequested([]string{"--apply-update"}); !handled || code == 0 {
		t.Fatalf("missing plan should be handled with error code: handled=%v code=%d", handled, code)
	}
	if handled, code := RunApplyIfRequested([]string{"--apply-update", "--apply-plan", filepath.Join(t.TempDir(), "missing.json")}); !handled || code == 0 {
		t.Fatalf("missing plan file should fail: handled=%v code=%d", handled, code)
	}
}
