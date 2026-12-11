//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

type lastInputInfo struct {
	CbSize uint32
	DwTime uint32
}

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetTickCount     = kernel32.NewProc("GetTickCount")
	procGetLastInputInfo = user32.NewProc("GetLastInputInfo")
)

// systemIdleSeconds 返回距最后一次键鼠输入经过的秒数。
func systemIdleSeconds() float64 {
	var lii lastInputInfo
	lii.CbSize = uint32(unsafe.Sizeof(lii))
	r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if r == 0 {
		return 0
	}
	tick, _, _ := procGetTickCount.Call()
	ms := uint32(tick) - lii.DwTime // 自然处理 32 位回绕
	return float64(ms) / 1000
}
