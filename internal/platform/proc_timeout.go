package platform

import (
	"bytes"
	"os/exec"
	"time"

	"nowqsvrmcompanion/i18n"
)

// OutputWithTimeout 限时取命令输出。PowerShell 的 Get-Clipboard / 语音枚举可能被
// 占用剪贴板的进程或慢加载无限阻塞，exec.Cmd.Output() 无上下文会永久泄漏绑定 goroutine。
// 超时强杀并返回错误（与 synthSAPI 的看门狗一致），让 UI 快速失败而非假死。
func OutputWithTimeout(cmd *exec.Cmd, d time.Duration) ([]byte, error) {
	var buf bytes.Buffer
	cmd.Stdout = &buf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return buf.Bytes(), err
	case <-time.After(d):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
		return nil, i18n.E("err.cmdTimeout", d)
	}
}
