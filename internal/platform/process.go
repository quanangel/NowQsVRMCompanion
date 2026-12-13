package platform

// ProcessHandle 是 StartProcess 返回的进程句柄（各平台实现：Windows 直接杀进程，
// Unix 先杀进程组再回退单进程）。voice 域的 TTS/ASR 与会话进程共用。
type ProcessHandle interface {
	Kill() error
	Wait() error
}
