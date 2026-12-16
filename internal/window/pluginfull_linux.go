//go:build linux && cgo && !gtk3

package window

/*
#cgo pkg-config: gtk4 gtk4-x11
#include <gtk/gtk.h>
#include <gdk/x11/gdkx.h>
#include <X11/Xlib.h>

// 记录 127：全屏插件子页（选区覆盖层）落位——光标所在显示器矩形（逻辑像素）。
// X11 经 XQueryPointer 取全局物理坐标命中显示器（scale>1 时矩形乘 scale 比较）；
// Wayland 无全局指针 API（合成器安全模型），退回首显示器。须主线程调用。
static gboolean monitorRect(int* x, int* y, int* w, int* h) {
	GdkDisplay* d = gdk_display_get_default();
	if (!d) return FALSE;
	int px = 0, py = 0;
	gboolean have = FALSE;
	if (GDK_IS_X11_DISPLAY(d)) {
		Display* xd = gdk_x11_display_get_xdisplay(d);
		Window root = DefaultRootWindow(xd);
		Window rr, cr;
		int rx, ry, wx, wy;
		unsigned int mask;
		if (XQueryPointer(xd, root, &rr, &cr, &rx, &ry, &wx, &wy, &mask)) {
			px = rx; py = ry; have = TRUE;
		}
	}
	GListModel* mons = gdk_display_get_monitors(d);
	guint n = g_list_model_get_n_items(mons);
	if (n == 0) return FALSE;
	GdkMonitor* pick = NULL;
	for (guint i = 0; i < n; i++) {
		GdkMonitor* m = GDK_MONITOR(g_list_model_get_item(mons, i));
		GdkRectangle r;
		gdk_monitor_get_geometry(m, &r);
		int sf = gdk_monitor_get_scale_factor(m);
		if (sf < 1) sf = 1;
		if (have && px >= r.x && py >= r.y && px < r.x + r.width * sf && py < r.y + r.height * sf) {
			pick = m;
			break;
		}
		g_object_unref(m);
	}
	if (!pick) pick = GDK_MONITOR(g_list_model_get_item(mons, 0));
	// mons 为 transfer-none（display 持有，见 Gdk-4.0.gir），不可 unref；
	// 131 及以前误 unref 致悬垂，下次查询 G_IS_LIST_MODEL 断言刷屏后 SIGABRT/SIGSEGV（记录 132）。
	// g_list_model_get_item 为 transfer-full，取出的 GdkMonitor 须各自 unref。
	if (!pick) return FALSE;
	GdkRectangle r;
	gdk_monitor_get_geometry(pick, &r);
	*x = r.x; *y = r.y; *w = r.width; *h = r.height;
	g_object_unref(pick);
	return TRUE;
}
*/
import "C"

func monitorUnderCursor() (int, int, int, int, bool) {
	var x, y, w, h C.int
	if C.monitorRect(&x, &y, &w, &h) == 0 {
		return 0, 0, 0, 0, false
	}
	return int(x), int(y), int(w), int(h), true
}
