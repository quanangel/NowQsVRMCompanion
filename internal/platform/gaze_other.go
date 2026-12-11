//go:build !windows

package platform

func CursorPos() (int, int, bool) {
	return 0, 0, false
}
