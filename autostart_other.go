//go:build !windows && !linux && !darwin

package main

func setAutostart(enabled bool) error { return nil }

func isAutostartEnabled() bool { return false }
