//go:build !windows && (!linux || !cgo)

package platform

func CursorPos() (int, int, bool) {
	return 0, 0, false
}
