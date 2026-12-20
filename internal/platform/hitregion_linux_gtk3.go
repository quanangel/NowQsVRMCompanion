//go:build linux && cgo && gtk3

package platform

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <cairo.h>

// nowqs_apply_input_mask 在 GTK 主线程按交互掩码设置主窗输入形状（X11/Wayland 由 GDK 处理）。
// bits 为行优先位图；bits 为空或掩码全 0 时得到空输入区域（整窗穿透）。
static void nowqs_apply_input_mask(void *widget_ptr, const unsigned char *bits, int cols, int rows) {
	if (!widget_ptr) return;
	GdkWindow *gw = gtk_widget_get_window(GTK_WIDGET(widget_ptr));
	if (!gw) return;
	int W = gdk_window_get_width(gw);
	int H = gdk_window_get_height(gw);
	if (W <= 0 || H <= 0) return;

	cairo_region_t *region = cairo_region_create();
	if (bits != NULL && cols > 0 && rows > 0) {
		for (int y = 0; y < rows; y++) {
			int run = -1;
			for (int x = 0; x <= cols; x++) {
				int on = 0;
				if (x < cols) {
					int idx = y * cols + x;
					on = (bits[idx >> 3] >> (idx & 7)) & 1;
				}
				if (on) {
					if (run < 0) run = x;
				} else if (run >= 0) {
					cairo_rectangle_int_t r;
					long long x0 = (long long)run * W / cols;
					long long x1 = ((long long)x * W + cols - 1) / cols;
					long long y0 = (long long)y * H / rows;
					long long y1 = ((long long)(y + 1) * H + rows - 1) / rows;
					int rw = (int)(x1 - x0);
					int rh = (int)(y1 - y0);
					if (rw > 0 && rh > 0) {
						r.x = (int)x0;
						r.y = (int)y0;
						r.width = rw;
						r.height = rh;
						cairo_region_union_rectangle(region, &r);
					}
					run = -1;
				}
			}
		}
	}
	gdk_window_input_shape_combine_region(gw, region, 0, 0);
	cairo_region_destroy(region);
}

// nowqs_reset_input_mask 清除输入形状（恢复整窗可交互，用于前端尚未上报掩码时）。
static void nowqs_reset_input_mask(void *widget_ptr) {
	if (!widget_ptr) return;
	GdkWindow *gw = gtk_widget_get_window(GTK_WIDGET(widget_ptr));
	if (!gw) return;
	gdk_window_input_shape_combine_region(gw, NULL, 0, 0);
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// StartMainHitRegion 记录主窗；GTK 输入形状在窗口 show 与掩码更新时由 RefreshMainHitRegion 刷新。
func StartMainHitRegion(win *application.WebviewWindow) {
	storeMainHitWindow(win)
}

func SetMainHitMask(cols, rows int, bits []byte) {
	storeMainHitMask(cols, rows, bits)
}

func SetMainClickThrough(on bool) {
	storeMainClickThrough(on)
}

// RefreshMainHitRegion 须在 GTK 主线程调用（窗口 show 回调或 application.InvokeSync）。
func RefreshMainHitRegion() {
	win := loadMainHitWindow()
	if win == nil {
		return
	}
	ptr := win.NativeWindow()
	if ptr == nil {
		return
	}
	if loadMainClickThrough() {
		C.nowqs_apply_input_mask(ptr, nil, 0, 0)
		return
	}
	cols, rows, bits, ok := snapshotMainHitMask()
	if !ok {
		C.nowqs_reset_input_mask(ptr)
		return
	}
	if len(bits) == 0 {
		C.nowqs_apply_input_mask(ptr, nil, 0, 0)
		return
	}
	C.nowqs_apply_input_mask(ptr, (*C.uchar)(unsafe.Pointer(&bits[0])), C.int(cols), C.int(rows))
}
