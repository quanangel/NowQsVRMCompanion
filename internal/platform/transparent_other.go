//go:build !linux || !cgo

package platform

// 非 Linux（或 CGO 关闭）平台无需 GTK CSS 补偿；空实现保持 main.go 调用点跨平台。
func ApplyLinuxTransparentCSS() {}
