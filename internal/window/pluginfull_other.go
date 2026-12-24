//go:build !windows && ((!linux && !darwin) || !cgo)

package window

// 记录 127：无显示器查询实现的平台/无 cgo 构建；fullscreen 退化为普通尺寸夹取。
// 记录 218：macOS cgo 构建改由 pluginfull_darwin.go 提供 NSScreen 查询，故排除 darwin && cgo。
func monitorUnderCursor() (int, int, int, int, bool) { return 0, 0, 0, 0, false }
