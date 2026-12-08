//go:build windows

// Package win32 是对 Windows 系统 API 的一层薄封装。
// 全部用 syscall 直接调系统 DLL，不依赖 cgo，也不依赖任何第三方界面库。
package win32

import (
	"golang.org/x/sys/windows"
)

// 句柄类型。全部是系统返回的不透明整数，包一层只为读代码时知道在指什么。
type (
	HWND      windows.Handle
	HDC       windows.Handle
	HBITMAP   windows.Handle
	HMENU     windows.Handle
	HICON     windows.Handle
	HCURSOR   windows.Handle
	HBRUSH    windows.Handle
	HFONT     windows.Handle
	HGDIOBJ   windows.Handle
	HHOOK     windows.Handle
	HMONITOR  windows.Handle
	HINSTANCE windows.Handle
	HKEY      windows.Handle
	ATOM      uint16
)

// 常用常量。数值来自 Windows SDK 的 winuser.h / wingdi.h，改名只是为了好读。
const (
	IDC_ARROW       = 32512
	IDC_HAND        = 32649
	IDI_APPLICATION = 32512
)

// 窗口消息。
const (
	WM_NULL           = 0x0000
	WM_CREATE         = 0x0001
	WM_DESTROY        = 0x0002
	WM_SIZE           = 0x0005
	WM_PAINT          = 0x000F
	WM_CLOSE          = 0x0010
	WM_QUIT           = 0x0012
	WM_ERASEBKGND     = 0x0014
	WM_SHOWWINDOW     = 0x0018
	WM_SETTINGCHANGE  = 0x001A
	WM_ACTIVATEAPP    = 0x001C
	WM_SETFONT        = 0x0030
	WM_GETFONT        = 0x0031
	WM_COMMAND        = 0x0111
	WM_TIMER          = 0x0113
	WM_KEYDOWN        = 0x0100
	WM_KEYUP          = 0x0101
	WM_SYSKEYDOWN     = 0x0104
	WM_CTLCOLOREDIT   = 0x0133
	WM_CTLCOLORSTATIC = 0x0138
	WM_MOUSEMOVE      = 0x0200
	WM_LBUTTONDOWN    = 0x0201
	WM_LBUTTONUP      = 0x0202
	WM_RBUTTONDOWN    = 0x0204
	WM_RBUTTONUP      = 0x0205
	WM_HOTKEY         = 0x0312
	WM_DPICHANGED     = 0x02E0
	WM_DISPLAYCHANGE  = 0x007E
	WM_APP            = 0x8000
)

// 窗口样式。
const (
	WS_OVERLAPPED   = 0x00000000
	WS_POPUP        = 0x80000000
	WS_CHILD        = 0x40000000
	WS_MINIMIZE     = 0x20000000
	WS_VISIBLE      = 0x10000000
	WS_DISABLED     = 0x08000000
	WS_CLIPSIBLINGS = 0x04000000
	WS_CLIPCHILDREN = 0x02000000
	WS_CAPTION      = 0x00C00000
	WS_SYSMENU      = 0x00080000
	WS_THICKFRAME   = 0x00040000
	WS_MINIMIZEBOX  = 0x00020000
	WS_MAXIMIZEBOX  = 0x00010000
	WS_BORDER       = 0x00800000
	WS_TABSTOP      = 0x00010000
	WS_GROUP        = 0x00020000
)

// 扩展窗口样式。
const (
	WS_EX_TOPMOST       = 0x00000008
	WS_EX_TOOLWINDOW    = 0x00000080
	WS_EX_CLIENTEDGE    = 0x00000200
	WS_EX_DLGMODALFRAME = 0x00000001
	WS_EX_APPWINDOW     = 0x00040000
	WS_EX_CONTROLPARENT = 0x00010000
	WS_EX_NOACTIVATE    = 0x08000000
)

// 按钮与输入框样式。
const (
	BS_PUSHBUTTON    = 0x00000000
	BS_DEFPUSHBUTTON = 0x00000001
	ES_LEFT          = 0x0000
	ES_PASSWORD      = 0x0020
	ES_AUTOHSCROLL   = 0x0080
	ES_NUMBER        = 0x2000
	SS_LEFT          = 0x0000
	SS_CENTER        = 0x0001
	SS_NOPREFIX      = 0x0080
)

// ShowWindow 命令。
const (
	SW_HIDE = 0
	SW_SHOW = 5
)

// SetWindowPos 参数。
const (
	HWND_TOPMOST      = ^uintptr(0) // (HWND)-1
	HWND_NOTOPMOST    = ^uintptr(1) // (HWND)-2
	SWP_NOSIZE        = 0x0001
	SWP_NOMOVE        = 0x0002
	SWP_NOACTIVATE    = 0x0010
	SWP_SHOWWINDOW    = 0x0040
	SWP_NOOWNERZORDER = 0x0200
)

// GetWindowLongPtr 下标。
const (
	GWLP_WNDPROC  = -4
	GWLP_USERDATA = -21
	GWL_EXSTYLE   = -20
	GWL_STYLE     = -16
)

// 输入相关。
const (
	WH_KEYBOARD_LL = 2
	WM_KEYUP_      = 0x0101
	LLKHF_UP       = 0x80
	VK_LWIN        = 0x5B
	VK_RWIN        = 0x5C
	VK_TAB         = 0x09
	VK_ESCAPE      = 0x1B
	VK_F4          = 0x73
	VK_MENU        = 0x12 // Alt
	VK_CONTROL     = 0x11
	VK_SHIFT       = 0x10
	VK_RETURN      = 0x0D
	VK_APPS        = 0x5D
	VK_U           = 0x55
	MOD_ALT        = 0x0001
	MOD_CONTROL    = 0x0002
	MOD_SHIFT      = 0x0004
	MOD_NOREPEAT   = 0x4000
	SM_CMONITORS   = 80
	// 小图标的标准尺寸（托盘、标题栏用的就是这个）。
	// 高 DPI 下会变成 20、24 甚至 32，所以要问系统，不能写死。
	SM_CXSMICON       = 49
	SM_CYSMICON       = 50
	MDT_EFFECTIVE_DPI = 0
)

// 菜单参数。
const (
	MF_STRING       = 0x0000
	MF_SEPARATOR    = 0x0800
	MF_GRAYED       = 0x0001
	MF_CHECKED      = 0x0008
	MF_DEFAULT      = 0x1000
	TPM_LEFTALIGN   = 0x0000
	TPM_RIGHTBUTTON = 0x0002
	TPM_BOTTOMALIGN = 0x0020
	TPM_RETURNCMD   = 0x0100
)

// 托盘图标。
const (
	NIM_ADD                 = 0x00000000
	NIM_MODIFY              = 0x00000001
	NIM_DELETE              = 0x00000002
	NIF_MESSAGE             = 0x00000001
	NIF_ICON                = 0x00000002
	NIF_TIP                 = 0x00000004
	NIF_INFO                = 0x00000010
	NIIF_INFO               = 0x00000001
	NIIF_USER               = 0x00000004
	NIIF_RESPECT_QUIET_TIME = 0x00000080
)

// 位图与绘制。
const (
	SRCCOPY          = 0x00CC0020
	BLACKNESS        = 0x00000042
	BI_RGB           = 0
	DIB_RGB_COLORS   = 0
	AC_SRC_OVER      = 0
	TRANSPARENT      = 1
	LR_DEFAULTCOLOR  = 0x00000000
	DEFAULT_GUI_FONT = 17
	NULL_BRUSH       = 5
	NULL_PEN         = 8
	LOGPIXELSY       = 90
	// 窗口类背景色编号。系统规定要 +1 才是画刷句柄值。
	COLOR_BTNFACE = 15
	COLOR_WINDOW  = 5
	DT_LEFT       = 0x0000
	DT_CENTER     = 0x0001
	DT_RIGHT      = 0x0002
	DT_VCENTER    = 0x0004
	DT_WORDBREAK  = 0x0010
	DT_SINGLELINE = 0x0020
	DT_NOPREFIX   = 0x0800
	DT_CALCRECT   = 0x0400
)

// 消息框类型。
const (
	MB_OK              = 0x00000000
	MB_OKCANCEL        = 0x00000001
	MB_YESNO           = 0x00000004
	MB_ICONERROR       = 0x00000010
	MB_ICONQUESTION    = 0x00000020
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_TOPMOST         = 0x00040000
	MB_SETFOREGROUND   = 0x00010000
	IDOK               = 1
	IDCANCEL           = 2
	IDYES              = 6
	IDNO               = 7
)

// DPI 感知上下文。-4 = 每显示器 v2，Win10 1703 起支持。
const dpiAwarenessPerMonitorV2 = ^uintptr(3)
