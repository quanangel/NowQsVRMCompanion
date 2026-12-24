//go:build darwin && cgo

package window

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <math.h>

// 记录 218：全屏插件子页（选区覆盖层）落位——光标所在显示器矩形（逻辑点）。
// 坐标约定与 Wails screen_darwin.go / windowSetPosition 一致：主屏左上角为原点、
// Y 向下、单位为逻辑点（Retina 由 WebView 自身按 backingScaleFactor 渲染）。
static int monitorRect(int* x, int* y, int* w, int* h) {
	@autoreleasepool {
		NSArray<NSScreen*>* screens = [NSScreen screens];
		if (screens.count == 0) return 0;
		NSScreen* primary = screens.firstObject;
		if (primary == nil) return 0;
		CGFloat primaryH = primary.frame.size.height;
		NSPoint mouse = [NSEvent mouseLocation];
		CGFloat mx = mouse.x;
		CGFloat my = primaryH - mouse.y;
		NSScreen* pick = nil;
		for (NSScreen* s in screens) {
			NSRect f = s.frame;
			CGFloat top = primaryH - (f.origin.y + f.size.height);
			if (mx >= f.origin.x && my >= top && mx < f.origin.x + f.size.width && my < top + f.size.height) {
				pick = s;
				break;
			}
		}
		if (pick == nil) pick = primary;
		NSRect f = pick.frame;
		*x = (int)llround(f.origin.x);
		*y = (int)llround(primaryH - (f.origin.y + f.size.height));
		*w = (int)llround(f.size.width);
		*h = (int)llround(f.size.height);
		return 1;
	}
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
