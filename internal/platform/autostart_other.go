//go:build !windows && !linux && !darwin

package platform

func SetAutostart(enabled bool) error { return nil }

func IsAutostartEnabled() bool { return false }
