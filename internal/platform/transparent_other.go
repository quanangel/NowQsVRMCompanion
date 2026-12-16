//go:build !linux || !cgo || gtk3

package platform

// 非 Linux（或 CGO 关闭、或 GTK3 构建）平台无需 GTK4 CSS 补偿：
// GTK3 路径的 Wails setTransparent() 自带 rgba visual + app_paintable，窗口可正常透明。
// 空实现保持 main.go 调用点跨平台。
func ApplyLinuxTransparentCSS() {}
