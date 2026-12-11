//go:build darwin && cgo

package platform

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>

// 记录 126：mac 透明运行时诊断+强制补偿。Wails 创建期已调 drawsBackground=NO，
// 但真机仍白底；此处主线程复查各层实际状态并再强制一次，返回诊断串供
// 终端日志与界面浮层展示（截图即可回传根因）。调用方 free。
static char* macTransparencyDiag(void* nsWindow) {
	NSWindow* window = (NSWindow*)nsWindow;
	NSMutableString* s = [NSMutableString string];
	[s appendFormat:@"os=%@", [[NSProcessInfo processInfo] operatingSystemVersionString]];
	[s appendFormat:@" opaque=%d", [window isOpaque]];
	[s appendFormat:@" winA=%.2f", [[window backgroundColor] alphaComponent]];
	WKWebView* webView = nil;
	@try {
		webView = (WKWebView*)[window valueForKey:@"webView"];
	} @catch (NSException* e) {
		[s appendFormat:@" wvKVC=ERR:%@", e.reason];
	}
	if (webView == nil) {
		[s appendString:@" wv=nil"];
	} else {
		@try {
			[s appendFormat:@" dbBefore=%@", [webView valueForKey:@"drawsBackground"]];
		} @catch (NSException* e) {
			[s appendString:@" dbRead=ERR"];
		}
		@try {
			[webView setValue:@NO forKey:@"drawsBackground"];
			[s appendString:@" dbSet=ok"];
		} @catch (NSException* e) {
			[s appendFormat:@" dbSet=ERR:%@", e.reason];
		}
		@try {
			[s appendFormat:@" dbAfter=%@", [webView valueForKey:@"drawsBackground"]];
		} @catch (NSException* e) {
			[s appendString:@" dbRead2=ERR"];
		}
		[s appendFormat:@" dbSel=%d", [webView respondsToSelector:@selector(setDrawsBackground:)]];
		// 兜底：drawsBackground 键若失效，改清私有 backgroundColor（绘制源）
		@try {
			[webView setValue:[NSColor clearColor] forKey:@"backgroundColor"];
			[s appendString:@" bgSet=ok"];
		} @catch (NSException* e) {
			[s appendFormat:@" bgSet=ERR:%@", e.reason];
		}
		for (NSView* v in [webView subviews]) {
			[s appendFormat:@" wvsub=%s", NSStringFromClass([v class]).UTF8String];
			if (v.layer) {
				[s appendFormat:@"/a=%.2f", CGColorGetAlpha(v.layer.backgroundColor)];
			}
		}
		if (@available(macOS 12.0, *)) {
			webView.underPageBackgroundColor = [NSColor clearColor];
			[s appendString:@" under=clear"];
		}
		[s appendFormat:@" wvLayer=%d", webView.wantsLayer];
		if (webView.layer) {
			[s appendFormat:@" layerA=%.2f", CGColorGetAlpha(webView.layer.backgroundColor)];
		}
	}
	[window setOpaque:NO];
	[window setBackgroundColor:[NSColor clearColor]];
	[s appendFormat:@" content=%s", NSStringFromClass([[window contentView] class]).UTF8String];
	for (NSView* v in [[window contentView] subviews]) {
		[s appendFormat:@" sub=%s", NSStringFromClass([v class]).UTF8String];
	}
	return strdup([s UTF8String]);
}
*/
import "C"

import (
	"fmt"
	"log"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// HookMacTransparency 在主窗加载完成后复查+强制透明，并把诊断显示在界面浮层。
// 注意：darwin dispatchOnMainThread 恒走 CFRunLoopPerformBlock（主线程内联不执行），
// 故事件回调（主线程）内不可 InvokeSync——统一从 goroutine 发起，cgo 与 ExecJS
// 都放在主线程闭包内执行。
func HookMacTransparency(win *application.WebviewWindow) {
	report := func(tag string) {
		go func() {
			application.InvokeSync(func() {
				p := win.NativeWindow()
				r := "native=nil"
				if p != nil {
					cs := C.macTransparencyDiag(p)
					r = C.GoString(cs)
					C.free(unsafe.Pointer(cs))
				}
				log.Printf("mac transparency diag (%s): %s", tag, r)
				showMacDiag(win, r)
			})
		}()
	}
	win.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(_ *application.WindowEvent) {
		report("nav")
	})
	go func() {
		time.Sleep(2 * time.Second)
		report("boot")
	}()
}

// showMacDiag 注入左下角诊断浮层（临时排障用，根因闭环后移除）。
func showMacDiag(win *application.WebviewWindow, report string) {
	js := fmt.Sprintf(`(function(){var d=document.getElementById('nowqs-diag');if(!d){d=document.createElement('div');d.id='nowqs-diag';d.style.cssText='position:fixed;left:8px;bottom:8px;z-index:999;background:rgba(0,0,0,0.78);color:#7CFC00;font:11px/1.5 monospace;padding:6px 8px;border-radius:8px;max-width:92%%;white-space:pre-wrap;pointer-events:none';document.body.appendChild(d);}d.textContent=%q;})()`, report)
	win.ExecJS(js)
}
