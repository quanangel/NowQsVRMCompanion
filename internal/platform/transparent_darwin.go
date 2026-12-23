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
	// 记录 213：透明无边框窗口关闭系统窗口阴影——macOS 26 会沿透明 NSWindow
	// 矩形边缘画出一圈黑色描边/阴影（面板 10px 透明边距外露的「黑框」），
	// 圆角卡片视觉由 CSS 负责，不依赖原生阴影。
	[window setHasShadow:NO];
	[s appendFormat:@" content=%s", NSStringFromClass([[window contentView] class]).UTF8String];
	for (NSView* v in [[window contentView] subviews]) {
		[s appendFormat:@" sub=%s", NSStringFromClass([v class]).UTF8String];
	}
	return strdup([s UTF8String]);
}
*/
import "C"

import (
	"log"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// HookMacTransparency 在窗口加载/显示完成后复查+强制透明，并把诊断写入 app.log。
// 记录 212：移除记录 126 临时注入的页面左下角绿色诊断浮层（根因已闭环），
// 仅保留日志诊断，避免生产界面出现调试 HUD。
// 记录 213：面板窗口（设置/插件/技能/对话/翻译/命令面板/插件页）同样依赖透明
// 外边距呈现圆角与阴影；仅设 Mac.Backdrop 在 macOS 26 仍会露出黑色矩形底，
// 因此所有透明面板创建后都调用本钩子强制 WKWebView/NSWindow 透明。
// 注意：darwin dispatchOnMainThread 恒走 CFRunLoopPerformBlock（主线程内联不执行），
// 故事件回调（主线程）内不可 InvokeSync——统一从 goroutine 发起，cgo 放在主线程闭包内执行。
func HookMacTransparency(win *application.WebviewWindow, label string) {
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
				log.Printf("mac transparency diag (%s/%s): %s", label, tag, r)
			})
		}()
	}
	win.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(_ *application.WindowEvent) {
		report("nav")
	})
	win.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		report("show")
	})
	go func() {
		time.Sleep(2 * time.Second)
		report("boot")
	}()
}
