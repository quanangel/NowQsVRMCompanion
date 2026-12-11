//go:build linux

package platform

import (
	"log"
	"os"
	"syscall"
)

// 记录 130：linux 下把 stdout/stderr 也 dup2 到 app.log，捕获 GTK/WebKit 原生崩溃输出
// （双击无终端时唯一取证通道）。dup2 后 log 仅写文件，避免 MultiWriter 重复写。
func RedirectNativeOutput(f *os.File) {
	_ = syscall.Dup2(int(f.Fd()), 1)
	_ = syscall.Dup2(int(f.Fd()), 2)
	log.SetOutput(f)
}
