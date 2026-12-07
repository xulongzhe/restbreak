//go:build windows

package winui

import (
	"fmt"
	"os"
	"runtime/debug"

	"golang.org/x/sys/windows"

	"github.com/xulongzhe/restbreak/internal/win32"
)

// strPtr 把 Go 字符串转成系统要的宽字符串指针。用于注册窗口类的类名。
func strPtr(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}
	return p
}

// wndHandler 处理一条窗口消息。第二个返回值表示「我处理了」，false 就走系统默认处理。
type wndHandler func(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool)

// newWndProc 把 Go 函数包装成系统能调用的窗口过程。
//
// 两个必须做的事：
//  1. recover —— Go 的 panic 如果跨过系统回调边界会直接杀掉进程。
//  2. 未处理的消息一律交给 DefWindowProc，否则窗口会失去拖动、关闭等默认行为。
func newWndProc(h wndHandler) uintptr {
	return windows.NewCallback(func(hwnd, msg, wparam, lparam uintptr) (ret uintptr) {
		defer func() {
			if r := recover(); r != nil {
				logf("窗口过程 panic：%v\n%s", r, debug.Stack())
				ret = win32.DefWindowProc(win32.HWND(hwnd), uint32(msg), wparam, lparam)
			}
		}()
		if out, handled := h(win32.HWND(hwnd), uint32(msg), wparam, lparam); handled {
			return out
		}
		return win32.DefWindowProc(win32.HWND(hwnd), uint32(msg), wparam, lparam)
	})
}

// logf 往 stderr 写一行。程序是 GUI 子系统、没有控制台窗口，
// 所以同时尽量写进数据目录下的日志文件（由 initLog 决定）。
func logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if logFile != nil {
		logFile.WriteString(msg + "\n")
	}
	if os.Getenv("RESTBREAK_DEBUG") != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
}

var logFile *os.File

func initLog(path string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err == nil {
		logFile = f
	}
}

func closeLog() {
	if logFile != nil {
		logFile.Close()
		logFile = nil
	}
}

var _ = fmt.Sprintf
