//go:build !darwin || !cgo

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// 非 mac 平台无 WKWebView 透明诊断需求；空实现保持 main.go 调用点跨平台。
func hookMacTransparency(_ *application.WebviewWindow) {}
