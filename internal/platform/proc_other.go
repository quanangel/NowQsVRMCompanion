//go:build !windows && !linux && !darwin

package platform

import (
	"os/exec"
)

// 其余平台（如 *BSD）的保底桩：功能降级但不阻塞编译。

// CmdHandle 是 ProcessHandle 的 exec.Cmd 实现。
type CmdHandle struct {
	Cmd *exec.Cmd
}

func (h *CmdHandle) Wait() error { return h.Cmd.Wait() }

func (h *CmdHandle) Kill() error {
	if h.Cmd.Process != nil {
		return h.Cmd.Process.Kill()
	}
	return nil
}

func StartProcess(cmd *exec.Cmd, text string) (ProcessHandle, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &CmdHandle{Cmd: cmd}, nil
}

func OpenPath(path string) error {
	return exec.Command("xdg-open", path).Start()
}

func OpenFile(path string) error {
	return exec.Command("xdg-open", path).Start()
}
