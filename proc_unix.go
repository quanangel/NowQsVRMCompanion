//go:build linux || darwin

package main

import (
	"os/exec"
	"runtime"
	"syscall"
)

type cmdHandle struct {
	cmd *exec.Cmd
}

func (h *cmdHandle) Wait() error { return h.cmd.Wait() }

func (h *cmdHandle) Kill() error {
	if h.cmd.Process == nil {
		return nil
	}
	// startProcess 设置了 Setpgid：优先杀整个进程组，避免 sh 管道等子进程成为孤儿。
	if err := syscall.Kill(-h.cmd.Process.Pid, syscall.SIGKILL); err == nil {
		return nil
	}
	return h.cmd.Process.Kill()
}

// startProcess 启动命令并把 text 写入其 stdin（与 Windows 版语义一致）。
// Setpgid 让进程自成组长，Kill 时可连同子进程一并回收。
func startProcess(cmd *exec.Cmd, text string) (processHandle, error) {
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
	return &cmdHandle{cmd: cmd}, nil
}

func openPath(path string) error {
	return exec.Command(openCmd(), path).Start()
}

func openFile(path string) error {
	return exec.Command(openCmd(), path).Start()
}

func openCmd() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}
