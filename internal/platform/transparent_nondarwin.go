//go:build !darwin || !cgo

package platform

import "github.com/wailsapp/wails/v3/pkg/application"

// 非 mac 平台无 WKWebView 透明诊断需求；空实现保持调用点跨平台。
func HookMacTransparency(_ *application.WebviewWindow, _ string) {}
