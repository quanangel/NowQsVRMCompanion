//go:build windows

package platform

import (
	"os/exec"

	"golang.org/x/sys/windows"

	"nowqsvrmcompanion/i18n"
)

// CreateNoWindow 供各域构造无窗口控制台进程（voice/clipboard 的 PowerShell 命令共用）。
const CreateNoWindow = 0x08000000

// CmdHandle 是 ProcessHandle 的 exec.Cmd 实现（Windows 直接杀单进程）。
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

// StartProcess 启动命令并把 text 写入其 stdin。
func StartProcess(cmd *exec.Cmd, text string) (ProcessHandle, error) {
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
	return shellOpen(path)
}

// OpenFile 用系统默认程序打开文件。
// 使用 ShellExecuteW 而非 cmd /c start：后者不会转义 cmd.exe 元字符，
// 形如 "a&calc.exe" 的合法文件名会被当作命令分隔符执行任意命令（命令注入）。
func OpenFile(path string) error {
	return shellOpen(path)
}

// shellOpen 通过 shell32.ShellExecuteW 以默认关联打开文件/目录，不经过 cmd.exe。
func shellOpen(path string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return i18n.E("err.openFailed", err)
	}
	return nil
}
