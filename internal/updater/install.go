package updater

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/updatemeta"
	"nowqsvrmcompanion/internal/zipx"
)

const (
	applyKindReplaceFile = "replace-file"
	applyKindReplaceApp  = "replace-app"

	applyPlanVersion = 1
	applyPlanMaxSize = 1 << 20
)

// applyPlan 是交给退出后的辅助进程执行的替换计划（落盘到用户配置目录）。
type applyPlan struct {
	Version       int    `json:"version"`
	ParentPID     int    `json:"parentPid"`
	Kind          string `json:"kind"`
	Payload       string `json:"payload"`
	PayloadSHA256 string `json:"payloadSha256,omitempty"`
	Target        string `json:"target"`
	Backup        string `json:"backup"`
	Launch        string `json:"launch"`
}

// InstallUpdate 准备替换并启动辅助进程，随后请求主程序退出。
// 仅 staged 且 AutoInstall=true 时可用；手动安装形态由前端引导打开目录/执行命令。
func (s *Service) InstallUpdate() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	st := s.st
	asset := s.asset
	manifest := s.manifest
	plan := s.plan
	staged := s.stagedPath
	s.mu.Unlock()

	if st.Status != StatusStaged || staged == "" || asset == nil || manifest == nil {
		return i18n.E("err.updateNotStaged")
	}
	if !st.AutoInstall {
		return i18n.E("err.updateManualOnly")
	}
	target := strings.TrimSpace(plan.TargetPath)
	if target == "" || !filepath.IsAbs(target) {
		return s.failInstall(i18n.E("err.updateStage", os.ErrInvalid))
	}

	job := applyPlan{
		Version:   applyPlanVersion,
		ParentPID: os.Getpid(),
		Payload:   staged,
		Target:    filepath.Clean(target),
		Backup:    filepath.Clean(target) + ".old",
		Launch:    filepath.Clean(target),
	}
	switch {
	case s.target.OS == "darwin":
		stagedApp, err := prepareMacApp(staged, filepath.Join(s.configDir, updatesDirName, "mac-stage-"+manifest.Version), manifest.Version)
		if err != nil {
			return s.failInstall(i18n.E("err.updateMacStage", err))
		}
		job.Kind = applyKindReplaceApp
		job.Payload = stagedApp
	case plan.AssetKind == updatemeta.KindExe || plan.AssetKind == updatemeta.KindLinuxBinary:
		if !samePath(job.Target, s.target.Executable) {
			return s.failInstall(i18n.E("err.updateStage", os.ErrPermission))
		}
		job.Kind = applyKindReplaceFile
		job.PayloadSHA256 = asset.SHA256
	case plan.AssetKind == updatemeta.KindAppImage:
		if !samePath(job.Target, s.target.AppImage) {
			return s.failInstall(i18n.E("err.updateStage", os.ErrPermission))
		}
		job.Kind = applyKindReplaceFile
		job.PayloadSHA256 = asset.SHA256
	default:
		return s.failInstall(i18n.E("err.updateStage", os.ErrInvalid))
	}

	if job.Kind == applyKindReplaceFile {
		sum, err := fileSHA256(job.Payload)
		if err != nil || sum != asset.SHA256 {
			return s.failInstall(i18n.E("err.updateHashMismatch"))
		}
	}
	if err := validateApplyPlan(&job); err != nil {
		return s.failInstall(i18n.E("err.updateStage", err))
	}
	updatesDir := filepath.Join(s.configDir, updatesDirName)
	if err := os.MkdirAll(updatesDir, 0o700); err != nil {
		return s.failInstall(i18n.E("err.updateStage", err))
	}
	planPath := filepath.Join(updatesDir, "apply-"+s.now().UTC().Format("20060102T150405.000000000")+".json")
	raw, err := json.MarshalIndent(&job, "", "  ")
	if err != nil {
		return s.failInstall(i18n.E("err.updateStage", err))
	}
	if err := os.WriteFile(planPath, raw, 0o600); err != nil {
		return s.failInstall(i18n.E("err.updateStage", err))
	}

	s.updateState(func(x *State) {
		x.Status = StatusApplying
		x.Error = ""
		x.Progress = 1
	})
	start := s.startApply
	if start == nil {
		start = s.startApplyHelper
	}
	if err := start(planPath); err != nil {
		_ = os.Remove(planPath)
		return s.failInstall(i18n.E("err.updateApply", err))
	}
	// 给事件/RPC 返回留出时间，再走正常退出流程触发窗口快照并让辅助进程替换。
	go func() {
		time.Sleep(350 * time.Millisecond)
		if s.quit != nil {
			s.quit()
		}
	}()
	return nil
}

func (s *Service) failInstall(err error) error {
	s.updateState(func(x *State) {
		x.Status = StatusError
		x.Error = err.Error()
	})
	return err
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == "" || b == "" || a == "." || b == "." {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// prepareMacApp 解压校验通过的 macOS zip 到更新临时目录并核对 Info.plist 版本，返回可替换的 .app 目录。
func prepareMacApp(zipPath, stageDir, version string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	base := ""
	for _, f := range zr.File {
		name := strings.TrimPrefix(path.Clean(f.Name), "./")
		idx := strings.Index(strings.ToLower(name), ".app/contents/info.plist")
		if idx < 0 {
			continue
		}
		candidate := name[:idx+len(".app")]
		if candidate == path.Base(candidate) && !strings.Contains(candidate, "..") {
			base = candidate
			break
		}
	}
	if base == "" {
		return "", i18n.E("err.updateMacBundleMissing")
	}
	if err := os.RemoveAll(stageDir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return "", err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()
	if err := zipx.Extract(&zr.Reader, base, stageDir); err != nil {
		return "", err
	}
	execBin := filepath.Join(stageDir, "Contents", "MacOS", "NowQsVRMCompanion")
	st, err := os.Stat(execBin)
	if err != nil || !st.Mode().IsRegular() {
		return "", i18n.E("err.updateMacBundleMissing")
	}
	if err := os.Chmod(execBin, 0o755); err != nil {
		return "", err
	}
	plistData, err := os.ReadFile(filepath.Join(stageDir, "Contents", "Info.plist"))
	if err != nil {
		return "", err
	}
	short := plistStringValue(plistData, "CFBundleShortVersionString")
	bundleVer := plistStringValue(plistData, "CFBundleVersion")
	if short != version && bundleVer != version {
		return "", i18n.E("err.updateMacVersionMismatch", version, short)
	}
	cleanup = false
	return stageDir, nil
}

var (
	plistStringRe = regexp.MustCompile(`(?s)<key>\s*%s\s*</key>\s*<string>([^<]*)</string>`)
)

// plistStringValue 从 XML plist 中读取指定 key 的字符串值（不依赖 macOS 专用工具）。
func plistStringValue(data []byte, key string) string {
	re := regexp.MustCompile(strings.Replace(plistStringRe.String(), "%s", regexp.QuoteMeta(key), 1))
	m := re.FindSubmatch(data)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

func validateApplyPlan(p *applyPlan) error {
	if p == nil || p.Version != applyPlanVersion {
		return i18n.E("err.updateApplyPlan")
	}
	if p.ParentPID <= 0 {
		return i18n.E("err.updateApplyPlan")
	}
	if p.Kind != applyKindReplaceFile && p.Kind != applyKindReplaceApp {
		return i18n.E("err.updateApplyPlan")
	}
	for _, raw := range []string{p.Payload, p.Target, p.Backup, p.Launch} {
		if raw == "" || !filepath.IsAbs(raw) {
			return i18n.E("err.updateApplyPlan")
		}
		clean := filepath.Clean(raw)
		if clean == string(filepath.Separator) || clean == "." {
			return i18n.E("err.updateApplyPlan")
		}
	}
	if samePath(p.Payload, p.Target) || samePath(p.Backup, p.Target) || samePath(p.Payload, p.Backup) {
		return i18n.E("err.updateApplyPlan")
	}
	if p.Kind == applyKindReplaceFile && len(p.PayloadSHA256) != 64 {
		return i18n.E("err.updateApplyPlan")
	}
	return nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// startApplyHelper 复制当前可执行文件到更新目录作为独立辅助进程，并携带计划路径启动。
// 复制后即使当前进程退出/旧文件被改名，辅助进程仍能继续执行替换与重启。
func (s *Service) startApplyHelper(planPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	updatesDir := filepath.Join(s.configDir, updatesDirName)
	if err := os.MkdirAll(updatesDir, 0o700); err != nil {
		return err
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	// 上一次更新遗留的辅助进程副本已不再需要，复制新副本前尽力清理，避免每次更新多占一份程序体积。
	if old, err := filepath.Glob(filepath.Join(updatesDir, "apply-helper-*")); err == nil {
		for _, p := range old {
			_ = os.Remove(p)
		}
	}
	helper := filepath.Join(updatesDir, "apply-helper-"+s.now().UTC().Format("20060102T150405.000000000")+ext)
	if err := copyFileSync(exe, helper, 0o755); err != nil {
		return err
	}
	return startDetached(helper, []string{"--apply-update", "--apply-plan", planPath})
}
