//go:build !windows

package main

func cursorPos() (int, int, bool) {
	return 0, 0, false
}
