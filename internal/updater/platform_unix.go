//go:build unix

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// waitForProcessExit 轮询等待旧主进程退出（Linux/macOS 无 WaitForSingleObject）。
func waitForProcessExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if processGone(pid) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("parent process %d did not exit in %s", pid, timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func processGone(pid int) bool {
	if pid <= 0 {
		return true
	}
	err := syscall.Kill(pid, 0)
	if err == syscall.ESRCH {
		return true
	}
	if err != nil && err != syscall.EPERM {
		return true
	}
	// Linux 下已退出但尚未被父进程回收的僵尸进程仍能被 kill(pid, 0) 命中，需检查 /proc 状态。
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
			s := string(raw)
			if idx := strings.LastIndexByte(s, ')'); idx >= 0 && idx+2 < len(s) {
				switch s[idx+2] {
				case 'Z', 'X', 'x':
					return true
				}
			}
		}
	}
	return false
}

// startDetached 以新会话启动辅助进程/新版本，避免随父进程进程组退出。
func startDetached(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
