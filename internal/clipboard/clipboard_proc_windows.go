//go:build windows

package clipboard

import (
	"os/exec"
	"syscall"

	"nowqsvrmcompanion/internal/platform"
)

// clipboardReadCmd 读取剪贴板文本（UTF-8 输出）。
func clipboardReadCmd() *exec.Cmd {
	script := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-Clipboard -Raw`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: platform.CreateNoWindow}
	return cmd
}
