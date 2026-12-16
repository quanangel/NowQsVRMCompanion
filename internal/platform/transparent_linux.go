//go:build linux && cgo && !gtk3

package platform

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

// Wails beta.34 的 GTK4 路径 setTransparent() 为空实现：window 节点保留主题
// 背景色（浅色 #F6F5F4），整窗不透明，VRM 透明背景失效（GTK3 路径有 rgba
// visual + app_paintable，GTK4 二者皆无）。此处注入 display 级 CSS 覆盖，
// 优先级 APPLICATION 高于 THEME，清掉窗口/容器背景让合成器透出桌面。
static void applyTransparentCSS(void) {
	static gboolean applied = FALSE;
	if (applied) return;
	applied = TRUE;
	GtkCssProvider *p = gtk_css_provider_new();
	gtk_css_provider_load_from_string(p,
		"window, window.background, #webview-box, webkitwebview { background-color: transparent; background-image: none; box-shadow: none; }");
	gtk_style_context_add_provider_for_display(gdk_display_get_default(),
		GTK_STYLE_PROVIDER(p), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
	g_object_unref(p);
}
*/
import "C"

func ApplyLinuxTransparentCSS() { C.applyTransparentCSS() }
