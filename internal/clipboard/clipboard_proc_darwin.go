//go:build darwin

package clipboard

import (
	"os/exec"
)

// clipboardReadCmd 读取剪贴板文本（UTF-8 输出）。
func clipboardReadCmd() *exec.Cmd {
	return exec.Command("pbpaste")
}
