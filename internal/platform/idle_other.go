//go:build !windows && (!linux || !cgo)

package platform

func systemIdleSeconds() float64 {
	return 0
}
