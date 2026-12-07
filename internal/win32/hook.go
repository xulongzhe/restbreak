//go:build windows

package win32

import (
	"sync/atomic"

	"golang.org/x/sys/windows"
)

// 低级键盘钩子。它在系统把按键送到任何窗口之前拿到按键，
// 返回 1 表示「这个键我吃了」，于是开始菜单、Alt+Tab、Alt+F4 都不会响应。
//
// 有一个例外：Ctrl+Alt+Del 是内核级的安全注意序列，用户态程序在设计上拦不住。
// 所以任务管理器永远能结束本进程 —— 这是刻意保留的逃生门，不是漏洞。
//
// 实现上刻意不去解析系统递进来的按键结构体：只要修饰键按着就吃掉这一下，
// 靠 GetAsyncKeyState 判断状态。这样既躲开了「回调里读指针」这类崩溃风险，
// 逻辑也更好懂 —— 休息时按住 Alt/Ctrl 干什么都没用，松开才能打字。
type KeyboardHook struct {
	handle  HHOOK
	cb      uintptr
	blockOn atomic.Bool
}

// HookLog 是留给排查用的日志出口：拦截到按键时打一行。
// 默认是空的，只有开了调试开关才会写，否则一天下来会把日志刷爆。
var HookLog func(reason string)

// InstallKeyboardHook 装上挂钩。
func InstallKeyboardHook() (*KeyboardHook, error) {
	h := &KeyboardHook{}
	h.cb = windows.NewCallback(func(nCode, wParam, lParam uintptr) uintptr {
		if int32(nCode) < 0 {
			r, _, _ := pCallNextHookEx.Call(0, nCode, wParam, lParam)
			return r
		}
		if h.blockOn.Load() {
			if reason, block := keyBlockReason(); block {
				if HookLog != nil {
					HookLog(reason)
				}
				return 1 // 吃掉，不再往下传
			}
		}
		r, _, _ := pCallNextHookEx.Call(0, nCode, wParam, lParam)
		return r
	})
	handle, _, err := pSetWindowsHookEx.Call(WH_KEYBOARD_LL, h.cb, uintptr(GetModuleHandle()), 0)
	if handle == 0 {
		return nil, err
	}
	h.handle = HHOOK(handle)
	return h, nil
}

// SetBlocking 开关拦截。只在遮罩期间打开，平时完全不干扰用户。
func (h *KeyboardHook) SetBlocking(on bool) { h.blockOn.Store(on) }

// Blocking 返回当前是否在拦截。
func (h *KeyboardHook) Blocking() bool { return h.blockOn.Load() }

func (h *KeyboardHook) Remove() {
	if h.handle != 0 {
		pUnhookWindowsHookEx.Call(uintptr(h.handle))
		h.handle = 0
	}
}

// ShouldBlockKey 是拦截规则本体，返回 true 表示吃掉这次按键：
//   - 单按 Win，以及任何按住 Win 的组合（开始菜单、Win 系列快捷键）
//   - 任何按住 Alt 的组合（Alt+Tab、Alt+F4、Alt+Esc、Alt+空格）
//   - Ctrl+Esc（开始菜单）、Ctrl+Shift+*（任务管理器是 Ctrl+Shift+Esc）
//
// 例外是 Ctrl+Alt+U —— 那是提前结束休息自己的热键，必须放行。
func keyBlockReason() (string, bool) {
	if GetAsyncKeyState(VK_LWIN) || GetAsyncKeyState(VK_RWIN) {
		return "按住 Win 键", true
	}
	alt := GetAsyncKeyState(VK_MENU)
	ctrl := GetAsyncKeyState(VK_CONTROL)
	shift := GetAsyncKeyState(VK_SHIFT)

	if ctrl && alt && GetAsyncKeyState(VK_U) {
		return "", false // 自己的解锁热键，放行
	}
	if alt {
		return "按住 Alt 键", true
	}
	if ctrl && (shift || GetAsyncKeyState(VK_ESCAPE)) {
		return "Ctrl+Shift 或 Ctrl+Esc", true
	}
	return "", false
}
