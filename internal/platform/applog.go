package platform

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// 记录 130：双击启动无终端，崩溃/退出无从取证。落盘 app.log（追加）供事后诊断。
// 路径：<UserConfigDir>/NowQsVRMCompanion/app.log。日志同时保留 stderr（终端可见）。
// 超过 4MB 轮转为 app.log.1（仅留一代，防长期运行膨胀）。
func SetupAppLog() *os.File {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	dir = filepath.Join(dir, "NowQsVRMCompanion")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	p := filepath.Join(dir, "app.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 4<<20 {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	log.Printf("==== app start pid=%d ====", os.Getpid())
	return f
}
