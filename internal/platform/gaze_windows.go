//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

type winPoint struct {
	X int32
	Y int32
}

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	procGetCursorPos = user32.NewProc("GetCursorPos")
)

// CursorPos 返回全局光标（物理像素）。
func CursorPos() (int, int, bool) {
	var pt winPoint
	r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}
