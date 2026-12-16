//go:build linux && cgo && gtk3

package window

/*
#cgo pkg-config: gtk+-3.0 gdk-x11-3.0 x11
#include <gtk/gtk.h>
#include <gdk/gdkx.h>
#include <X11/Xlib.h>

// GTK3 构建（-tags gtk3，用于只有 GTK3/WebKit2GTK 4.0 的旧发行版如 Debian 10 buster）：
// 与 pluginfull_linux.go（GTK4）同语义——光标所在显示器矩形（逻辑像素）。
// X11 经 XQueryPointer 取全局物理坐标命中显示器；Wayland 无全局指针 API，退回首显示器。
// GTK3 的 gdk_display_get_monitor() 返回 transfer-none（display 持有），不可 unref。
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
	int n = gdk_display_get_n_monitors(d);
	if (n <= 0) return FALSE;
	GdkMonitor* pick = NULL;
	for (int i = 0; i < n; i++) {
		GdkMonitor* m = gdk_display_get_monitor(d, i);
		if (!m) continue;
		GdkRectangle r;
		gdk_monitor_get_geometry(m, &r);
		int sf = gdk_monitor_get_scale_factor(m);
		if (sf < 1) sf = 1;
		if (have && px >= r.x && py >= r.y && px < r.x + r.width * sf && py < r.y + r.height * sf) {
			pick = m;
			break;
		}
	}
	if (!pick) pick = gdk_display_get_monitor(d, 0);
	if (!pick) return FALSE;
	GdkRectangle r;
	gdk_monitor_get_geometry(pick, &r);
	*x = r.x; *y = r.y; *w = r.width; *h = r.height;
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
