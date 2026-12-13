//go:build !windows && (!linux || !cgo)

package window

// 记录 127：mac 挂起/无 cgo 平台无显示器查询实现；fullscreen 退化为普通尺寸夹取。
func monitorUnderCursor() (int, int, int, int, bool) { return 0, 0, 0, 0, false }
