//go:build !windows

package platform

func systemIdleSeconds() float64 {
	return 0
}
