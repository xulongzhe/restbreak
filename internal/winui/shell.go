//go:build windows

package winui

import (
	"sync"

	"golang.org/x/sys/windows"

	"github.com/xulongzhe/restbreak/internal/win32"
)

// uiScale 返回系统缩放比例（96 DPI 记为 1.0）。
// 界面尺寸全部乘这个数，125%、150% 缩放下按钮和文字才不会挤在一起。
func uiScale() float64 {
	screen := win32.GetDC(0)
	if screen == 0 {
		return 1
	}
	defer win32.ReleaseDC(0, screen)
	dpi := win32.GetDeviceCaps(screen, win32.LOGPIXELSY)
	if dpi <= 0 {
		return 1
	}
	return float64(dpi) / 96.0
}

// centerOnScreen 算出让 w×h 的窗口居中显示的位置。
// 优先放在鼠标所在的那块屏幕上，多屏用户点了副屏，窗口就出现在副屏。
func centerOnScreen(w, h int32) (int32, int32) {
	var pt win32.POINT
	if !win32.GetCursorPos(&pt) {
		return (win32.GetSystemMetrics(0) - w) / 2, (win32.GetSystemMetrics(1) - h) / 2
	}
	mon := win32.MonitorFromPoint(pt)
	mi, ok := win32.GetMonitorInfo(mon)
	if !ok {
		return (win32.GetSystemMetrics(0) - w) / 2, (win32.GetSystemMetrics(1) - h) / 2
	}
	wa := mi.RcWork
	return wa.Left + (wa.Width()-w)/2, wa.Top + (wa.Height()-h)/2
}

// editHooks 记下某个输入框被子类化之前的窗口过程，以及回车/ESC 要做什么。
type editHooks struct {
	old   uintptr
	enter func()
	esc   func()
}

var (
	editHookMu   sync.Mutex
	editHooksMap = map[win32.HWND]*editHooks{}
)

// subclassEdit 接管输入框的按键，让回车提交、ESC 取消。
// 系统原生输入框不会自己处理回车，不接管的话用户按回车什么都不会发生。
func subclassEdit(hwnd win32.HWND, enter, esc func()) {
	if hwnd == 0 {
		return
	}
	h := &editHooks{enter: enter, esc: esc}
	h.old = win32.GetWindowLongPtr(hwnd, win32.GWLP_WNDPROC)
	editHookMu.Lock()
	editHooksMap[hwnd] = h
	editHookMu.Unlock()

	cb := windows.NewCallback(func(hw, msg, wparam, lparam uintptr) uintptr {
		h := lookupEditHooks(win32.HWND(hw))
		if h == nil {
			return win32.DefWindowProc(win32.HWND(hw), uint32(msg), wparam, lparam)
		}
		if uint32(msg) == win32.WM_KEYDOWN {
			switch uint32(wparam) {
			case win32.VK_RETURN:
				if h.enter != nil {
					h.enter()
					return 0
				}
			case win32.VK_ESCAPE:
				if h.esc != nil {
					h.esc()
					return 0
				}
			}
		}
		return win32.CallWindowProc(h.old, win32.HWND(hw), uint32(msg), wparam, lparam)
	})
	win32.SetWindowLongPtr(hwnd, win32.GWLP_WNDPROC, cb)
}

func lookupEditHooks(hwnd win32.HWND) *editHooks {
	editHookMu.Lock()
	defer editHookMu.Unlock()
	return editHooksMap[hwnd]
}
