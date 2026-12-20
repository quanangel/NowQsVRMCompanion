//go:build windows

package platform

import (
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var (
	procGetClientRect         = user32.NewProc("GetClientRect")
	procClientToScreen        = user32.NewProc("ClientToScreen")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procIsIconic              = user32.NewProc("IsIconic")
	procSetLayeredWindowAttrs = user32.NewProc("SetLayeredWindowAttributes")
	mainHitLoopOnce           sync.Once
)

type winClientRect struct{ Left, Top, Right, Bottom int32 }

const (
	lwaAlpha            = 0x00000002
	mainHitPollInterval = 16 * time.Millisecond
)

// StartMainHitRegion 保存主窗并启动光标轮询：透明格动态打开整窗 WS_EX_TRANSPARENT，
// 移回角色/控件格时恢复交互。Windows 的 HTTRANSPARENT 只对同线程窗口生效，
// 跨进程穿透需要 layered + WS_EX_TRANSPARENT，因此采用全局光标轮询切换。
func StartMainHitRegion(win *application.WebviewWindow) {
	if win == nil {
		return
	}
	storeMainHitWindow(win)
	mainHitLoopOnce.Do(func() {
		go mainHitLoop(win)
	})
}

func SetMainHitMask(cols, rows int, bits []byte) {
	storeMainHitMask(cols, rows, bits)
}

func SetMainClickThrough(on bool) {
	storeMainClickThrough(on)
}

func RefreshMainHitRegion() {}

func mainHitLoop(win *application.WebviewWindow) {
	ticker := time.NewTicker(mainHitPollInterval)
	defer ticker.Stop()

	lastIgnore := false
	for range ticker.C {
		raw := win.NativeWindow()
		if raw == nil {
			continue
		}
		hwnd := uintptr(raw)

		// 默认保持可交互（不残留整窗穿透）；仅当手动穿透开启，或光标正落在
		// 主窗透明格内时，才切换到 WS_EX_LAYERED|WS_EX_TRANSPARENT。
		desired := loadMainClickThrough()
		if !desired {
			visible, _, _ := procIsWindowVisible.Call(hwnd)
			iconic, _, _ := procIsIconic.Call(hwnd)
			if visible != 0 && iconic == 0 {
				var rc winClientRect
				ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
				if ok != 0 {
					width := int(rc.Right - rc.Left)
					height := int(rc.Bottom - rc.Top)
					var origin winPoint
					okOrigin, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
					if okOrigin != 0 && width > 0 && height > 0 {
						cx, cy, okCursor := CursorPos()
						if okCursor {
							lx := cx - int(origin.X)
							ly := cy - int(origin.Y)
							if lx >= 0 && ly >= 0 && lx < width && ly < height {
								allow, ready := mainHitAllows(lx, ly, width, height)
								if ready && !allow {
									desired = true
								}
							}
						}
					}
				}
			}
		}
		if desired == lastIgnore {
			continue
		}
		win.SetIgnoreMouseEvents(desired)
		if desired {
			// Wails 只设置 WS_EX_LAYERED|WS_EX_TRANSPARENT；缺少 layered 属性时
			// 跨进程 hit-test 不会穿透，需补一次 LWA_ALPHA。
			procSetLayeredWindowAttrs.Call(hwnd, 0, 255, lwaAlpha)
		}
		lastIgnore = desired
	}
}
