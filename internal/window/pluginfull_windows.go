//go:build windows

package window

import (
	"unsafe"

	"golang.org/x/sys/windows"

	"nowqsvrmcompanion/internal/platform"
)

// 记录 127：全屏插件子页落位——光标所在显示器矩形（物理像素，进程 PMv2 感知）。
// 光标位置复用 internal/platform 的 platform.CursorPos（gaze_windows.go winPoint/procGetCursorPos 同源）。
var (
	pluginUser32       = windows.NewLazySystemDLL("user32.dll")
	procMonitorFromPt  = pluginUser32.NewProc("MonitorFromPoint")
	procGetMonitorInfo = pluginUser32.NewProc("GetMonitorInfoW")
)

type winRect struct{ Left, Top, Right, Bottom int32 }
type winMonitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

func monitorUnderCursor() (int, int, int, int, bool) {
	cx, cy, ok := platform.CursorPos()
	if !ok {
		return 0, 0, 0, 0, false
	}
	// POINT 按值传参（x64 单寄存器打包）；MONITOR_DEFAULTTONEAREST=2
	h, _, _ := procMonitorFromPt.Call(uintptr(uint32(cx))|uintptr(uint32(cy))<<32, 2)
	if h == 0 {
		return 0, 0, 0, 0, false
	}
	mi := winMonitorInfo{CbSize: uint32(unsafe.Sizeof(winMonitorInfo{}))}
	if r, _, _ := procGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return 0, 0, 0, 0, false
	}
	return int(mi.RcMonitor.Left), int(mi.RcMonitor.Top),
		int(mi.RcMonitor.Right - mi.RcMonitor.Left), int(mi.RcMonitor.Bottom - mi.RcMonitor.Top), true
}
