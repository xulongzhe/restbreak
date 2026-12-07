//go:build windows

package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm               = windows.NewLazySystemDLL("winmm.dll")
	pPlaySound          = winmm.NewProc("PlaySoundW")
	pGetTickCount64     = kernel32.NewProc("GetTickCount64")
	pCallWindowProc     = user32.NewProc("CallWindowProcW")
	pAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
)

// PlaySound 的标志位。
const (
	SND_SYNC      = 0x0000
	SND_ASYNC     = 0x0001
	SND_NODEFAULT = 0x0002
	SND_MEMORY    = 0x0004
	SND_NOSTOP    = 0x0010
)

// PlaySoundMemory 播放内存里的 WAV 数据，立即返回，不阻塞。
//
// 注意：异步播放期间这块内存必须一直有效，所以调用方要保证 data 不被回收
// （实际做法是把它存进一个长期存在的变量里）。
func PlaySoundMemory(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	r, _, _ := pPlaySound.Call(uintptr(unsafe.Pointer(&data[0])), 0,
		SND_MEMORY|SND_ASYNC|SND_NODEFAULT)
	return r != 0
}

// GetTickCount64 返回系统启动以来的毫秒数。用它和 GetLastInputInfo 比较，
// 就能知道用户多久没碰键鼠。
func GetTickCount64() uint64 {
	r, _, _ := pGetTickCount64.Call()
	return uint64(r)
}

func CallWindowProc(oldProc uintptr, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := pCallWindowProc.Call(oldProc, uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r
}

// AdjustWindowRectEx 根据客户区大小算出窗口外框大小（带标题栏、边框）。
func AdjustWindowRectEx(r *RECT, style uint32, menu bool, exStyle uint32) bool {
	m := uintptr(0)
	if menu {
		m = 1
	}
	ret, _, _ := pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(r)), uintptr(style), m, uintptr(exStyle))
	return ret != 0
}
