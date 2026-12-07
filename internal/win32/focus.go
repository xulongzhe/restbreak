//go:build windows

package win32

import "unsafe"

var (
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
	pGetCurrentProcessId      = kernel32.NewProc("GetCurrentProcessId")
	pAttachThreadInput        = user32.NewProc("AttachThreadInput")
	pBringWindowToTop         = user32.NewProc("BringWindowToTop")
	pAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

// 32 位窗口消息里 wParam 常常拆成低 16 位存控件 id、高 16 位存通知码。
func LOWORD(v uintptr) uint32 { return uint32(v) & 0xFFFF }
func HIWORD(v uintptr) uint32 { return uint32(v>>16) & 0xFFFF }

// MakeIntResource 把整数 id 转成系统要的「资源指针」形式。
func MakeIntResource(id uintptr) uintptr { return id }

func WindowThreadID(hwnd HWND) uint32 {
	r, _, _ := pGetWindowThreadProcessId.Call(uintptr(hwnd), 0)
	return uint32(r)
}

func WindowProcessID(hwnd HWND) uint32 {
	var pid uint32
	pGetWindowThreadProcessId.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&pid)))
	return pid
}

func CurrentThreadID() uint32 {
	r, _, _ := pGetCurrentThreadId.Call()
	return uint32(r)
}

func CurrentProcessID() uint32 {
	r, _, _ := pGetCurrentProcessId.Call()
	return uint32(r)
}

// ForceForeground 把窗口抢到最前面并拿到键盘焦点。
//
// 直接调 SetForegroundWindow 会被系统拒绝（后台进程不许抢前台），
// 所以先把自己的输入队列临时挂到当前前台线程上再抢 —— 这是 Windows 上
// 让「后台程序的窗口一定能拿到焦点」的常规做法。
func ForceForeground(hwnd HWND) {
	if hwnd == 0 {
		return
	}
	pBringWindowToTop.Call(uintptr(hwnd))
	fg := GetForegroundWindow()
	myThread := CurrentThreadID()
	fgThread := WindowThreadID(fg)
	if fgThread != 0 && fgThread != myThread {
		pAttachThreadInput.Call(uintptr(myThread), uintptr(fgThread), 1)
		SetForegroundWindow(hwnd)
		SetFocus(hwnd)
		pAttachThreadInput.Call(uintptr(myThread), uintptr(fgThread), 0)
		return
	}
	SetForegroundWindow(hwnd)
	SetFocus(hwnd)
}
