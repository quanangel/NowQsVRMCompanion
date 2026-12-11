//go:build !linux

package platform

import "os"

// 非 linux：stderr 保持原样（终端/IDE 可见），无需原生输出重定向。
func RedirectNativeOutput(_ *os.File) {}
