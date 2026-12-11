//go:build linux

package platform

import "os"

// WSLg 的 Weston(RDP) 后端对 GTK4 原生 Wayland 窗口存在几何/命中测试失同步：
// 渲染表面与 Windows 侧 rail 矩形错位（可见按钮点不中）、hide 后 rail 残留，
// 表现为「弹窗关不掉/点击落空」。XWayland(X11) 路径在 WSLg 下几何/命中/hide 均稳定。
// 仅 WSLg（/mnt/wslg 挂载点存在）默认切 X11；真机 Wayland（GNOME 等）保持原生后端。
// 用户显式设置 GDK_BACKEND 时不覆盖（逃生门）。
//
// 记录 130：X11 下 GSK 的 GL 渲染器（llvmpipe 软件 GL / 部分真机 X11）输出不透明
// 缓冲，整窗蒙灰/黑罩（VRM 透明失效）。GTK4 强制 cairo 渲染器的正确开关是
// GSK_RENDERER=cairo（129 误用 GDK_DEBUG=gl-disable，GTK 4.22 报 Unrecognized 实为
// no-op）。凡 effective backend 为 X11（WSLg 或真机 X11 会话）默认 cairo；Wayland 保持 GL。
func init() {
	wslg := false
	if st, err := os.Stat("/mnt/wslg"); err == nil && st.IsDir() {
		wslg = true
	}
	if wslg && os.Getenv("GDK_BACKEND") == "" {
		_ = os.Setenv("GDK_BACKEND", "x11")
		// 记录 153：强制 X11 渲染须同步会话类型——否则 Wails isWaylandSession 仍按
		// WAYLAND_DISPLAY（WSLg 恒设 wayland-0）选 portal 快捷键后端，而 WSLg 无 GNOME
		// portal GlobalShortcuts/进程无 app id（cgroup /non-systemd）→151 门控跳过→
		// 快捷键失效（渲染走 X11、快捷键却走 portal 的后端错配）。XDG_SESSION_TYPE=x11
		// 令快捷键走 XGrabKey，与实际 X11 渲染后端一致。仅 WSLg 强制 X11 且会话类型空时设；
		// 真机 Wayland（XDG_SESSION_TYPE=wayland）/用户显式 GDK_BACKEND 不受影响。
		if os.Getenv("XDG_SESSION_TYPE") == "" {
			_ = os.Setenv("XDG_SESSION_TYPE", "x11")
		}
	}
	if wslg {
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
	// X11（含 WSLg 与真机 X11 会话）强制 cairo 保留 alpha；用户显式 GSK_RENDERER 不覆盖。
	backend := os.Getenv("GDK_BACKEND")
	isX11 := backend == "x11" || (backend == "" && os.Getenv("XDG_SESSION_TYPE") == "x11")
	if isX11 && os.Getenv("GSK_RENDERER") == "" {
		_ = os.Setenv("GSK_RENDERER", "cairo")
	}
}
