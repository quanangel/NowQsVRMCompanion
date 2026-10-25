//go:build !windows

package main

func systemIdleSeconds() float64 {
	return 0
}
