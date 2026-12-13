//go:build !windows && !linux && !darwin

package clipboard

import (
	"os/exec"
)

// 其余平台的保底桩：读取剪贴板降级为空输出。
func clipboardReadCmd() *exec.Cmd {
	return exec.Command("sh", "-c", `true`)
}
