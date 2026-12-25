package updater

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	applyParentWaitTimeout = 60 * time.Second
)

// RunApplyIfRequested 在主程序入口最早期调用：命中 `--apply-update --apply-plan <file>`
// 时作为退出后的辅助进程完成替换并重启新版本，返回 handled=true 与进程退出码。
func RunApplyIfRequested(args []string) (bool, int) {
	apply := false
	planPath := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--apply-update":
			apply = true
		case args[i] == "--apply-plan":
			if i+1 < len(args) {
				planPath = args[i+1]
				i++
			}
		case strings.HasPrefix(args[i], "--apply-plan="):
			planPath = strings.TrimPrefix(args[i], "--apply-plan=")
		}
	}
	if !apply && planPath == "" {
		return false, 0
	}
	if !apply || planPath == "" {
		log.Printf("[updater] apply helper missing --apply-update/--apply-plan")
		return true, 2
	}
	log.Printf("[updater] apply helper start pid=%d plan=%s", os.Getpid(), planPath)
	code := runApply(planPath)
	log.Printf("[updater] apply helper exit code=%d", code)
	return true, code
}

func runApply(planPath string) int {
	raw, err := os.ReadFile(planPath)
	if err != nil {
		log.Printf("[updater] apply read plan failed: %v", err)
		return 1
	}
	if len(raw) > applyPlanMaxSize {
		log.Printf("[updater] apply plan too large (%d bytes)", len(raw))
		return 1
	}
	var p applyPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		log.Printf("[updater] apply parse plan failed: %v", err)
		return 1
	}
	if err := validateApplyPlan(&p); err != nil {
		log.Printf("[updater] apply invalid plan: %v", err)
		return 1
	}
	log.Printf("[updater] apply waiting parent pid=%d kind=%s target=%s", p.ParentPID, p.Kind, p.Target)
	if err := waitForProcessExit(p.ParentPID, applyParentWaitTimeout); err != nil {
		log.Printf("[updater] apply wait parent failed: %v", err)
		return 1
	}
	if err := applyPlanNow(&p, startDetached); err != nil {
		log.Printf("[updater] apply failed (old version kept/rolled back): %v", err)
		return 1
	}
	_ = os.Remove(planPath)
	return 0
}

// applyPlanNow 执行实际替换并启动新版本；失败时尽量回滚旧版本。
// launch 可注入用于测试（生产为 startDetached）。
func applyPlanNow(p *applyPlan, launch func(string, []string) error) error {
	switch p.Kind {
	case applyKindReplaceFile:
		return applyReplaceFile(p, launch)
	case applyKindReplaceApp:
		return applyReplaceApp(p, launch)
	default:
		return fmt.Errorf("unknown apply kind %q", p.Kind)
	}
}

func applyReplaceFile(p *applyPlan, launch func(string, []string) error) error {
	sum, err := fileSHA256(p.Payload)
	if err != nil {
		return fmt.Errorf("hash payload: %w", err)
	}
	if sum != p.PayloadSHA256 {
		return fmt.Errorf("payload sha256 mismatch")
	}
	if err := os.RemoveAll(p.Backup); err != nil {
		return fmt.Errorf("remove stale backup: %w", err)
	}
	if err := os.Rename(p.Target, p.Backup); err != nil {
		return fmt.Errorf("move current binary to backup: %w", err)
	}
	tmp := p.Target + ".update-new"
	_ = os.Remove(tmp)
	if err := copyFileSync(p.Payload, tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		rollbackFile(p.Backup, p.Target)
		return fmt.Errorf("copy new binary: %w", err)
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		rollbackFile(p.Backup, p.Target)
		return fmt.Errorf("chmod new binary: %w", err)
	}
	if err := os.Rename(tmp, p.Target); err != nil {
		_ = os.Remove(tmp)
		rollbackFile(p.Backup, p.Target)
		return fmt.Errorf("activate new binary: %w", err)
	}
	if err := launch(p.Launch, nil); err != nil {
		rollbackFile(p.Backup, p.Target)
		return fmt.Errorf("launch new binary: %w", err)
	}
	_ = os.Remove(p.Payload)
	_ = os.Remove(filepath.Dir(p.Payload))
	log.Printf("[updater] replaced binary target=%s backup=%s", p.Target, p.Backup)
	return nil
}

func applyReplaceApp(p *applyPlan, launch func(string, []string) error) error {
	if st, err := os.Stat(filepath.Join(p.Payload, "Contents", "Info.plist")); err != nil || st.IsDir() {
		return fmt.Errorf("staged app bundle is invalid")
	}
	if err := os.RemoveAll(p.Backup); err != nil {
		return fmt.Errorf("remove stale backup: %w", err)
	}
	if err := os.Rename(p.Target, p.Backup); err != nil {
		return fmt.Errorf("move current app to backup: %w", err)
	}
	if err := os.Rename(p.Payload, p.Target); err != nil {
		// 跨卷时退化为复制后删除；仍失败则回滚旧 .app。
		if copyErr := copyDirSync(p.Payload, p.Target); copyErr != nil {
			_ = os.RemoveAll(p.Target)
			rollbackDir(p.Backup, p.Target)
			return fmt.Errorf("move new app: %w", err)
		}
		_ = os.RemoveAll(p.Payload)
	}
	if err := launch("open", []string{p.Launch}); err != nil {
		rollbackDir(p.Backup, p.Target)
		return fmt.Errorf("launch new app: %w", err)
	}
	log.Printf("[updater] replaced app target=%s backup=%s", p.Target, p.Backup)
	return nil
}

func rollbackFile(backup, target string) {
	_ = os.Remove(target)
	if err := os.Rename(backup, target); err != nil {
		log.Printf("[updater] rollback file failed backup=%s target=%s: %v", backup, target, err)
	}
}

func rollbackDir(backup, target string) {
	_ = os.RemoveAll(target)
	if err := os.Rename(backup, target); err != nil {
		log.Printf("[updater] rollback app failed backup=%s target=%s: %v", backup, target, err)
	}
}
