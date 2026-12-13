//go:build linux || darwin

package platform

import (
	"os/exec"
	"runtime"
	"syscall"
)

// CmdHandle 是 ProcessHandle 的 exec.Cmd 实现。
type CmdHandle struct {
	Cmd *exec.Cmd
}

func (h *CmdHandle) Wait() error { return h.Cmd.Wait() }

func (h *CmdHandle) Kill() error {
	if h.Cmd.Process == nil {
		return nil
	}
	// StartProcess 设置了 Setpgid：优先杀整个进程组，避免 sh 管道等子进程成为孤儿。
	if err := syscall.Kill(-h.Cmd.Process.Pid, syscall.SIGKILL); err == nil {
		return nil
	}
	return h.Cmd.Process.Kill()
}

// StartProcess 启动命令并把 text 写入其 stdin（与 Windows 版语义一致）。
// Setpgid 让进程自成组长，Kill 时可连同子进程一并回收。
func StartProcess(cmd *exec.Cmd, text string) (ProcessHandle, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		_, _ = stdin.Write([]byte(text))
		_ = stdin.Close()
	}()
	return &CmdHandle{Cmd: cmd}, nil
}

func OpenPath(path string) error {
	return exec.Command(openCmd(), path).Start()
}

func OpenFile(path string) error {
	return exec.Command(openCmd(), path).Start()
}

func openCmd() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}
