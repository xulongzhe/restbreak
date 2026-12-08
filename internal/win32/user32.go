//go:build windows

package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	msimg32  = windows.NewLazySystemDLL("msimg32.dll")
)

var (
	pRegisterClassEx     = user32.NewProc("RegisterClassExW")
	pCreateWindowEx      = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pGetMessage          = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pSendMessage         = user32.NewProc("SendMessageW")
	pPostMessage         = user32.NewProc("PostMessageW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pBeginPaint          = user32.NewProc("BeginPaint")
	pEndPaint            = user32.NewProc("EndPaint")
	pInvalidateRect      = user32.NewProc("InvalidateRect")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pSetTimer            = user32.NewProc("SetTimer")
	pKillTimer           = user32.NewProc("KillTimer")
	pSetWindowsHookEx    = user32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx      = user32.NewProc("CallNextHookEx")
	pGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	pGetLastInputInfo    = user32.NewProc("GetLastInputInfo")
	pEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	pGetDC               = user32.NewProc("GetDC")
	pReleaseDC           = user32.NewProc("ReleaseDC")
	pGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtr    = user32.NewProc("GetWindowLongPtrW")
	pGetWindowText       = user32.NewProc("GetWindowTextW")
	pSetWindowText       = user32.NewProc("SetWindowTextW")
	pMessageBox          = user32.NewProc("MessageBoxW")
	pIsDialogMessage     = user32.NewProc("IsDialogMessageW")
	pSetFocus            = user32.NewProc("SetFocus")
	pEnableWindow        = user32.NewProc("EnableWindow")
	pDrawText            = user32.NewProc("DrawTextW")
	pCreateIconFromRes   = user32.NewProc("CreateIconFromResourceEx")
	pDestroyIcon         = user32.NewProc("DestroyIcon")
	pLoadCursor          = user32.NewProc("LoadCursorW")
	pLoadIcon            = user32.NewProc("LoadIconW")
	pLoadImage           = user32.NewProc("LoadImageW")
	pSetProcessDpiAware  = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	pRegisterHotKey      = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey    = user32.NewProc("UnregisterHotKey")
	pSetCapture          = user32.NewProc("SetCapture")
	pReleaseCapture      = user32.NewProc("ReleaseCapture")
	pGetSystemMenu       = user32.NewProc("GetSystemMenu")
	pFillRect            = user32.NewProc("FillRect")
	pScreenToClient      = user32.NewProc("ScreenToClient")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pGetSysColor         = user32.NewProc("GetSysColor")

	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pCreateFont             = gdi32.NewProc("CreateFontW")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	pGetStockObject         = gdi32.NewProc("GetStockObject")
	pGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")
	pAlphaBlend             = msimg32.NewProc("AlphaBlend")

	pShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")

	pGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
)

// --- 窗口与消息循环 ---

func RegisterClassEx(wc *WNDCLASSEXW) ATOM {
	wc.CbSize = uint32(unsafe.Sizeof(*wc))
	r, _, _ := pRegisterClassEx.Call(ptr(unsafe.Pointer(wc)))
	return ATOM(r)
}

func CreateWindowEx(exStyle uint32, class, title string, style uint32, x, y, w, h int32, parent HWND, menu HMENU, inst HINSTANCE) HWND {
	cp, _ := windows.UTF16PtrFromString(class)
	tp, _ := windows.UTF16PtrFromString(title)
	r, _, _ := pCreateWindowEx.Call(
		uintptr(exStyle), ptr(unsafe.Pointer(cp)), ptr(unsafe.Pointer(tp)),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		uintptr(parent), uintptr(menu), uintptr(inst), 0)
	return HWND(r)
}

func DefWindowProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := pDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r
}

// GetMessage 返回 false 表示收到 WM_QUIT，应该退出循环。
func GetMessage(msg *MSG, hwnd HWND) bool {
	r, _, _ := pGetMessage.Call(ptr(unsafe.Pointer(msg)), uintptr(hwnd), 0, 0)
	return int32(r) > 0
}

func TranslateMessage(msg *MSG)  { pTranslateMessage.Call(ptr(unsafe.Pointer(msg))) }
func DispatchMessage(msg *MSG)   { pDispatchMessage.Call(ptr(unsafe.Pointer(msg))) }
func PostQuitMessage(code int32) { pPostQuitMessage.Call(uintptr(code)) }

func DestroyWindow(hwnd HWND) bool {
	r, _, _ := pDestroyWindow.Call(uintptr(hwnd))
	return r != 0
}

func SendMessage(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := pSendMessage.Call(uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r
}

func PostMessage(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	r, _, _ := pPostMessage.Call(uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r != 0
}

func ShowWindow(hwnd HWND, cmd int32) bool {
	r, _, _ := pShowWindow.Call(uintptr(hwnd), uintptr(cmd))
	return r != 0
}

func SetWindowPos(hwnd, insertAfter HWND, x, y, cx, cy int32, flags uint32) bool {
	r, _, _ := pSetWindowPos.Call(uintptr(hwnd), uintptr(insertAfter),
		uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
	return r != 0
}

func SetForegroundWindow(hwnd HWND) bool {
	r, _, _ := pSetForegroundWindow.Call(uintptr(hwnd))
	return r != 0
}

func GetForegroundWindow() HWND {
	r, _, _ := pGetForegroundWindow.Call()
	return HWND(r)
}

func GetCursorPos(p *POINT) bool {
	r, _, _ := pGetCursorPos.Call(ptr(unsafe.Pointer(p)))
	return r != 0
}

func BeginPaint(hwnd HWND, ps *PAINTSTRUCT) HDC {
	r, _, _ := pBeginPaint.Call(uintptr(hwnd), ptr(unsafe.Pointer(ps)))
	return HDC(r)
}

func EndPaint(hwnd HWND, ps *PAINTSTRUCT) {
	pEndPaint.Call(uintptr(hwnd), ptr(unsafe.Pointer(ps)))
}

func InvalidateRect(hwnd HWND, rect *RECT, erase bool) bool {
	var rp uintptr
	if rect != nil {
		rp = ptr(unsafe.Pointer(rect))
	}
	e := uintptr(0)
	if erase {
		e = 1
	}
	r, _, _ := pInvalidateRect.Call(uintptr(hwnd), rp, e)
	return r != 0
}

func GetClientRect(hwnd HWND, rect *RECT) bool {
	r, _, _ := pGetClientRect.Call(uintptr(hwnd), ptr(unsafe.Pointer(rect)))
	return r != 0
}

// SetTimer 的回调为 0 时，系统会往 hwnd 发 WM_TIMER。
func SetTimer(hwnd HWND, id uintptr, elapseMs uint32) uintptr {
	r, _, _ := pSetTimer.Call(uintptr(hwnd), id, uintptr(elapseMs), 0)
	return r
}

func KillTimer(hwnd HWND, id uintptr) { pKillTimer.Call(uintptr(hwnd), id) }

func SetWindowLongPtr(hwnd HWND, index int32, val uintptr) uintptr {
	r, _, _ := pSetWindowLongPtr.Call(uintptr(hwnd), uintptr(index), val)
	return r
}

func GetWindowLongPtr(hwnd HWND, index int32) uintptr {
	r, _, _ := pGetWindowLongPtr.Call(uintptr(hwnd), uintptr(index))
	return r
}

func GetWindowText(hwnd HWND) string {
	buf := make([]uint16, 512)
	pGetWindowText.Call(uintptr(hwnd), ptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return GoString(buf)
}

func SetWindowText(hwnd HWND, s string) {
	p, _ := windows.UTF16PtrFromString(s)
	pSetWindowText.Call(uintptr(hwnd), ptr(unsafe.Pointer(p)))
}

func MessageBox(hwnd HWND, text, caption string, flags uint32) int32 {
	tp, _ := windows.UTF16PtrFromString(text)
	cp, _ := windows.UTF16PtrFromString(caption)
	r, _, _ := pMessageBox.Call(uintptr(hwnd), ptr(unsafe.Pointer(tp)), ptr(unsafe.Pointer(cp)), uintptr(flags))
	return int32(r)
}

func IsDialogMessage(hwnd HWND, msg *MSG) bool {
	r, _, _ := pIsDialogMessage.Call(uintptr(hwnd), ptr(unsafe.Pointer(msg)))
	return r != 0
}

func SetFocus(hwnd HWND) HWND {
	r, _, _ := pSetFocus.Call(uintptr(hwnd))
	return HWND(r)
}

func EnableWindow(hwnd HWND, enable bool) {
	e := uintptr(0)
	if enable {
		e = 1
	}
	pEnableWindow.Call(uintptr(hwnd), e)
}

func DrawText(hdc HDC, text string, rect *RECT, format uint32) int32 {
	p, err := windows.UTF16FromString(text)
	if err != nil {
		return 0
	}
	r, _, _ := pDrawText.Call(uintptr(hdc), ptr(unsafe.Pointer(&p[0])), uintptr(int32(len(p)-1)),
		ptr(unsafe.Pointer(rect)), uintptr(format))
	return int32(r)
}

// CreateIconFromResourceEx 从内存里的图标数据建一个图标句柄。
// 图标格式是标准 .ico（一个 32 位 DIB，Vista 之后的系统都认）。
func CreateIconFromResourceEx(data []byte) HICON {
	return CreateIconFromResourceSize(data, 0)
}

// CreateIconFromResourceSize 建图标，并指明想要多大。
//
// 明确告诉系统尺寸，它就会按这个尺寸去准备像素，而不是事后再缩一遍。
// size 传 0 表示用位图头里写的原尺寸。
func CreateIconFromResourceSize(data []byte, size int) HICON {
	if len(data) == 0 {
		return 0
	}
	r, _, _ := pCreateIconFromRes.Call(ptr(unsafe.Pointer(&data[0])), uintptr(len(data)),
		1, 0x00030000, uintptr(size), uintptr(size), LR_DEFAULTCOLOR)
	return HICON(r)
}

func DestroyIcon(icon HICON) { pDestroyIcon.Call(uintptr(icon)) }

func LoadCursor(id uintptr) HCURSOR {
	r, _, _ := pLoadCursor.Call(0, id)
	return HCURSOR(r)
}

func LoadIcon(id uintptr) HICON {
	r, _, _ := pLoadIcon.Call(0, id)
	return HICON(r)
}

// LoadIconSized 从 exe 里取指定边长的图标。
//
// 和 LoadIcon 的区别：LoadIcon 只会拿资源里最大的那张（256×256），
// 塞进标题栏这种十几像素的位置时由系统临时缩小，边缘就是台阶。
// 这里明确告诉系统「我要 size×size 的」，系统会挑尺寸最接近的那张来用，
// 缩放比例干净得多。
//
// 返回的句柄由系统托管，调用方不要销毁。
func LoadIconSized(id uintptr, size int) HICON {
	if size <= 0 {
		return LoadIcon(id)
	}
	// LR_SHARED：资源管理器、标题栏、任务栏会反复要同一个图标，
	// 不加这个标志每次都新建一份，是不必要的开销。
	const (
		imageIcon = 1
		lrShared  = 0x00008000
	)
	r, _, _ := pLoadImage.Call(0, id, imageIcon, uintptr(size), uintptr(size), lrShared)
	return HICON(r)
}

// SetProcessDpiAwareV2 让程序按物理像素工作，截图不糊、坐标不糊。
// Win10 1703 之前的系统没有这个函数，失败就算了，程序仍能跑（只是高分屏下会糊）。
func SetProcessDpiAwareV2() bool {
	if err := pSetProcessDpiAware.Find(); err != nil {
		return false
	}
	r, _, _ := pSetProcessDpiAware.Call(dpiAwarenessPerMonitorV2)
	return r != 0
}

func GetDpiForWindow(hwnd HWND) uint32 {
	if err := pGetDpiForWindow.Find(); err != nil {
		return 96
	}
	r, _, _ := pGetDpiForWindow.Call(uintptr(hwnd))
	if r == 0 {
		return 96
	}
	return uint32(r)
}

func RegisterHotKey(hwnd HWND, id int32, mods, vk uint32) bool {
	r, _, _ := pRegisterHotKey.Call(uintptr(hwnd), uintptr(id), uintptr(mods), uintptr(vk))
	return r != 0
}

func UnregisterHotKey(hwnd HWND, id int32) {
	pUnregisterHotKey.Call(uintptr(hwnd), uintptr(id))
}

func GetAsyncKeyState(vk int32) bool {
	r, _, _ := pGetAsyncKeyState.Call(uintptr(vk))
	return int16(r) < 0
}

// GetSysColor 取系统配色，参数是 COLOR_ 开头的编号。
// 用系统的颜色，深色模式下窗口才不会一块白一块黑。
func GetSysColor(index int32) uint32 {
	r, _, _ := pGetSysColor.Call(uintptr(index))
	return uint32(r)
}

func GetSystemMetrics(index int32) int32 {
	r, _, _ := pGetSystemMetrics.Call(uintptr(index))
	return int32(r)
}

func FillRect(hdc HDC, rect *RECT, brush HBRUSH) int32 {
	r, _, _ := pFillRect.Call(uintptr(hdc), ptr(unsafe.Pointer(rect)), uintptr(brush))
	return int32(r)
}

func GetWindowRect(hwnd HWND, rect *RECT) bool {
	r, _, _ := pGetWindowRect.Call(uintptr(hwnd), ptr(unsafe.Pointer(rect)))
	return r != 0
}

func SetCapture(hwnd HWND) HWND {
	r, _, _ := pSetCapture.Call(uintptr(hwnd))
	return HWND(r)
}

func ReleaseCapture() { pReleaseCapture.Call() }

// --- 菜单 ---

func CreatePopupMenu() HMENU {
	r, _, _ := pCreatePopupMenu.Call()
	return HMENU(r)
}

func AppendMenu(menu HMENU, flags uint32, id uintptr, text string) {
	p, _ := windows.UTF16PtrFromString(text)
	pAppendMenu.Call(uintptr(menu), uintptr(flags), id, ptr(unsafe.Pointer(p)))
}

func DestroyMenu(menu HMENU) { pDestroyMenu.Call(uintptr(menu)) }

// TrackPopupMenu 返回用户选中的菜单项 id。
func TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32 {
	r, _, _ := pTrackPopupMenu.Call(uintptr(menu), uintptr(flags), uintptr(x), uintptr(y),
		0, uintptr(hwnd), 0)
	return int32(r)
}

// --- 显示器 ---

// EnumDisplayMonitors 回调的 Go 形态。
type MonitorEnumFunc func(hMon HMONITOR, rect RECT) bool

func EnumDisplayMonitors(fn MonitorEnumFunc) error {
	cb := windows.NewCallback(func(hMon, hdc, lprc, data uintptr) uintptr {
		// 不读 lprc：显示器矩形从 GetMonitorInfo 拿更准，
		// 少一次「把系统给的指针转回 Go 指针」也更安全。
		if fn(HMONITOR(hMon), RECT{}) {
			return 1
		}
		return 0
	})
	r, _, err := pEnumDisplayMonitors.Call(0, 0, cb, 0)
	if r == 0 {
		return err
	}
	return nil
}

func MonitorFromPoint(pt POINT) HMONITOR {
	// 0x00000002 = MONITOR_DEFAULTTONEAREST，点不在任何屏幕上时给最近的。
	r, _, _ := pMonitorFromPoint.Call(uintptr(uint64(uint32(pt.X))|uint64(uint32(pt.Y))<<32), 2)
	return HMONITOR(r)
}

func GetMonitorInfo(hMon HMONITOR) (MONITORINFO, bool) {
	mi := MONITORINFO{CbSize: uint32(unsafe.Sizeof(MONITORINFO{}))}
	r, _, _ := pGetMonitorInfo.Call(uintptr(hMon), ptr(unsafe.Pointer(&mi)))
	return mi, r != 0
}

// --- 屏幕 ---

func GetDC(hwnd HWND) HDC {
	r, _, _ := pGetDC.Call(uintptr(hwnd))
	return HDC(r)
}

func ReleaseDC(hwnd HWND, hdc HDC) { pReleaseDC.Call(uintptr(hwnd), uintptr(hdc)) }

// GetLastInputInfo 返回「距离上次键鼠输入过了多久」。
func GetLastInputInfo() (uint32, bool) {
	li := LASTINPUTINFO{CbSize: uint32(unsafe.Sizeof(LASTINPUTINFO{}))}
	r, _, _ := pGetLastInputInfo.Call(ptr(unsafe.Pointer(&li)))
	return li.DwTime, r != 0
}

func GetModuleHandle() HINSTANCE {
	r, _, _ := pGetModuleHandle.Call(0)
	return HINSTANCE(r)
}

// RegisterWindowMessage 注册一条自定义的系统广播消息，返回消息号。
// 名字固定时，同一台机器上的所有程序拿到的号都一样，这是程序间约定俗成的通知方式。
func RegisterWindowMessage(name string) uint32 {
	p := user32.NewProc("RegisterWindowMessageW")
	np, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := p.Call(uintptr(unsafe.Pointer(np)))
	return uint32(r)
}
