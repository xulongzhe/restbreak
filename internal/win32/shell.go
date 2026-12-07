//go:build windows

package win32

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ShellNotifyIcon(msg uint32, data *NOTIFYICONDATAW) bool {
	data.CbSize = uint32(unsafe.Sizeof(*data))
	r, _, _ := pShellNotifyIcon.Call(uintptr(msg), ptr(unsafe.Pointer(data)))
	return r != 0
}

// SetTooltip / SetBalloon 是托盘图标的两个常用填充动作，单独抽出来免得每次手写数组拷贝。
func (n *NOTIFYICONDATAW) SetTooltip(s string) {
	n.SzTip = [128]uint16{}
	copy(n.SzTip[:], windows.StringToUTF16(s))
}

func (n *NOTIFYICONDATAW) SetBalloon(title, text string) {
	n.SzInfoTitle = [64]uint16{}
	n.SzInfo = [256]uint16{}
	copy(n.SzInfoTitle[:], windows.StringToUTF16(title))
	copy(n.SzInfo[:], windows.StringToUTF16(text))
}

// SingleInstance 建一个命名互斥量。返回 false 表示已经有一个在跑了，
// 此时不应该再启动第二个（否则会有两套托盘图标、两个遮罩互相打架）。
func SingleInstance(name string) (release func(), ok bool, err error) {
	np, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, np)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, false, nil
		}
		return nil, false, err
	}
	// CreateMutex 在已存在时也会成功并返回 ERROR_ALREADY_EXISTS，这里再确认一次。
	if err := windows.GetLastError(); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return nil, false, nil
	}
	return func() { windows.CloseHandle(h) }, true, nil
}
