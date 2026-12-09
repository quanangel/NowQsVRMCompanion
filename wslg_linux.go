//go:build linux

package main

import "os"

// WSLg 的 Weston(RDP) 后端对 GTK4 原生 Wayland 窗口存在几何/命中测试失同步：
// 渲染表面与 Windows 侧 rail 矩形错位（可见按钮点不中）、hide 后 rail 残留，
// 表现为「弹窗关不掉/点击落空」。XWayland(X11) 路径在 WSLg 下几何/命中/hide 均稳定，
// 且透明合成正常（实测 VRM 透明与面板开关均正确）。
// 仅 WSLg（/mnt/wslg 挂载点存在）默认切 X11；真机 Wayland（GNOME 等）保持原生后端。
// 用户显式设置 GDK_BACKEND 时不覆盖（逃生门）。
func init() {
	st, err := os.Stat("/mnt/wslg")
	if err != nil || !st.IsDir() {
		return
	}
	if os.Getenv("GDK_BACKEND") == "" {
		_ = os.Setenv("GDK_BACKEND", "x11")
	}
	// WSLg 无 GPU 设备权限（/dev/dri 拒绝）：软件渲染 + 禁 DMABUF/合成器，
	// 避免 WebKitGTK GPU 路径崩溃/白窗（与既往 WSLg 实测脚本一致）。
	for k, v := range map[string]string{
		"WEBKIT_DISABLE_DMABUF_RENDERER":  "1",
		"WEBKIT_DISABLE_COMPOSITING_MODE": "1",
		"LIBGL_ALWAYS_SOFTWARE":           "1",
	} {
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
