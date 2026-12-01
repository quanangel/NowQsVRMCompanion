//go:build !windows

package main

// systemLanguage 非 Windows 平台无 GetUserDefaultUILanguage，回退英文。
func systemLanguage() string { return "en" }
