//go:build linux && cgo

package platform

/*
#cgo pkg-config: x11
#cgo LDFLAGS: -ldl
#include <X11/Xlib.h>
#include <dlfcn.h>
#include <string.h>

static Display* nowqs_display = NULL;
static void* nowqs_xss_lib = NULL;
static int nowqs_xss_checked = 0;

typedef struct {
	Window window;
	int state;
	int kind;
	unsigned long til_or_since;
	unsigned long idle;
	unsigned long eventMask;
} NowQsScreenSaverInfo;

typedef int (*nowqs_qext_fn)(Display*, int*, int*);
typedef int (*nowqs_qinfo_fn)(Display*, Window, NowQsScreenSaverInfo*);

static nowqs_qext_fn nowqs_xss_qext = NULL;
static nowqs_qinfo_fn nowqs_xss_qinfo = NULL;

// 记录 202：XInitThreads 必须在任何 Xlib 调用之前执行。GTK/GDK 启动阶段会先
// XGetDefault 并创建 XrmDatabase；若此处等到首次打开第二连接才懒初始化线程锁，
// 此前创建的 XrmDatabase.linfo.lock 从未初始化（malloc 垃圾值），随后 XInitThreads
// 打开全局 _XLockMutex_fn，主线程下一次 XGetDefault/XrmQGetResource 便会去锁该垃圾
// 指针而 SIGSEGV（目标机寄存器 r0=0x6d610065）。用构造函数在进程启动、任何 Go/GTK
// 初始化之前完成 XInitThreads，确保之后所有 Display/XrmDatabase 的锁都被正确创建。
__attribute__((constructor))
static void nowqs_x11_init_threads(void) {
	XInitThreads();
}

// nowqs_x11_display 打开并复用一个 X11 连接；调用方须持有 x11Mu。
static Display* nowqs_x11_display(void) {
	if (nowqs_display) return nowqs_display;
	nowqs_display = XOpenDisplay(NULL);
	return nowqs_display;
}

// nowqs_x11_cursor_pos 读取 X11 根窗口上的全局光标（物理像素）。
static int nowqs_x11_cursor_pos(int* x, int* y) {
	Display* d = nowqs_x11_display();
	if (!d) return 0;
	Window root = DefaultRootWindow(d);
	Window rr, cr;
	int rx = 0, ry = 0, wx = 0, wy = 0;
	unsigned int mask = 0;
	if (!XQueryPointer(d, root, &rr, &cr, &rx, &ry, &wx, &wy, &mask)) return 0;
	*x = rx;
	*y = ry;
	return 1;
}

// nowqs_x11_idle_ms 经 MIT-SCREEN-SAVER 扩展读取系统空闲毫秒；失败返回 -1。
// 部分发行版（如 Debian 10 buster）只装了运行时库 libXss.so.1 而没有 -dev
// 头文件与 libXss.so 符号链接，故用 dlopen/dlsym 动态解析，不新增构建依赖。
static long nowqs_x11_idle_ms(void) {
	Display* d = nowqs_x11_display();
	if (!d) return -1;
	if (!nowqs_xss_checked) {
		nowqs_xss_checked = 1;
		nowqs_xss_lib = dlopen("libXss.so.1", RTLD_LAZY | RTLD_LOCAL);
		if (nowqs_xss_lib) {
			nowqs_xss_qext = (nowqs_qext_fn)dlsym(nowqs_xss_lib, "XScreenSaverQueryExtension");
			nowqs_xss_qinfo = (nowqs_qinfo_fn)dlsym(nowqs_xss_lib, "XScreenSaverQueryInfo");
		}
	}
	if (!nowqs_xss_qext || !nowqs_xss_qinfo) return -1;
	int ev = 0, err = 0;
	if (!nowqs_xss_qext(d, &ev, &err)) return -1;
	NowQsScreenSaverInfo info;
	memset(&info, 0, sizeof(info));
	if (!nowqs_xss_qinfo(d, DefaultRootWindow(d), &info)) return -1;
	return (long)info.idle;
}
*/
import "C"

import "sync"

// x11Mu 串行化本包对共享 X11 Display 的访问：Xlib 线程锁已由 C 构造函数在
// 进程启动时初始化（记录 202），且同一 Display 不能跨线程同时操作。
var x11Mu sync.Mutex

// CursorPos 返回全局光标（X11 根窗口物理像素）。
func CursorPos() (int, int, bool) {
	x11Mu.Lock()
	defer x11Mu.Unlock()
	var x, y C.int
	if C.nowqs_x11_cursor_pos(&x, &y) == 0 {
		return 0, 0, false
	}
	return int(x), int(y), true
}

// systemIdleSeconds 返回距最后一次键鼠输入的秒数（X11 MIT-SCREEN-SAVER 空闲计时）。
func systemIdleSeconds() float64 {
	x11Mu.Lock()
	ms := C.nowqs_x11_idle_ms()
	x11Mu.Unlock()
	if ms < 0 {
		return 0
	}
	return float64(ms) / 1000
}
