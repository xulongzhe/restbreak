//go:build windows

package winui

import (
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/xulongzhe/restbreak/internal/win32"
)

// 界面库（Fyne）要显卡支持 OpenGL 2.1 以上。远程桌面、没装显卡驱动的虚拟机里
// 往往只有 1.1，它起不来会直接把整个进程带走 —— 连托盘都来不及建。
//
// 所以先探一下：能跑就用 Fyne，不能跑就退回系统自带的窗口。
var (
	opengl32 = windows.NewLazySystemDLL("opengl32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")

	pChoosePixelFormat = gdi32.NewProc("ChoosePixelFormat")
	pSetPixelFormat    = gdi32.NewProc("SetPixelFormat")

	pWglCreateContext = opengl32.NewProc("wglCreateContext")
	pWglMakeCurrent   = opengl32.NewProc("wglMakeCurrent")
	pWglDeleteContext = opengl32.NewProc("wglDeleteContext")
	pGlGetString      = opengl32.NewProc("glGetString")
)

const (
	pfdDrawToWindow = 0x00000004
	pfdSupportGL    = 0x00000020
	pfdDoubleBuffer = 0x00000001
	glVersion       = 0x1F02
)

// PIXELFORMATDESCRIPTOR 的布局必须和 Windows SDK 一致。
type pixelFormatDescriptor struct {
	NSize           uint16
	NVersion        uint16
	DwFlags         uint32
	IPixelType      byte
	CColorBits      byte
	CRedBits        byte
	CGreenBits      byte
	CBlueBits       byte
	CAlphaBits      byte
	CAccumBits      byte
	CAccumRedBits   byte
	CAccumGreenBits byte
	CAccumBlueBits  byte
	CAccumAlphaBits byte
	CDepthBits      byte
	CStencilBits    byte
	CAuxBuffers     byte
	ILayerType      byte
	BReserved       byte
	DwLayerMask     uint32
	DwVisibleMask   uint32
	DwDamageMask    uint32
}

// probeOpenGL 建一个隐藏窗口和临时的 GL 上下文，看版本够不够 2.1。
func probeOpenGL() bool {
	hwnd := win32.CreateWindowEx(0, "STATIC", "", win32.WS_POPUP, 0, 0, 1, 1,
		0, 0, win32.GetModuleHandle())
	if hwnd == 0 {
		return false
	}
	defer win32.DestroyWindow(hwnd)

	hdc := win32.GetDC(hwnd)
	if hdc == 0 {
		return false
	}
	defer win32.ReleaseDC(hwnd, hdc)

	pfd := pixelFormatDescriptor{
		NSize:      uint16(unsafe.Sizeof(pixelFormatDescriptor{})),
		NVersion:   1,
		DwFlags:    pfdDrawToWindow | pfdSupportGL | pfdDoubleBuffer,
		CColorBits: 32,
		CDepthBits: 24,
	}
	format, _, _ := pChoosePixelFormat.Call(uintptr(hdc), uintptr(unsafe.Pointer(&pfd)))
	if format == 0 {
		return false
	}
	if r, _, _ := pSetPixelFormat.Call(uintptr(hdc), format, uintptr(unsafe.Pointer(&pfd))); r == 0 {
		return false
	}

	ctx, _, _ := pWglCreateContext.Call(uintptr(hdc))
	if ctx == 0 {
		return false
	}
	defer pWglDeleteContext.Call(ctx)

	if r, _, _ := pWglMakeCurrent.Call(uintptr(hdc), ctx); r == 0 {
		return false
	}
	defer pWglMakeCurrent.Call(0, 0)

	ver, _, _ := pGlGetString.Call(glVersion)
	if ver == 0 {
		return false
	}
	text := windows.BytePtrToString((*byte)(unsafePtr(ver)))
	return glVersionAtLeast(text, 2, 1)
}

// glVersionAtLeast 判断 "4.6.0 NVIDIA ..." 这种版本串是否不低于 major.minor。
func glVersionAtLeast(s string, major, minor int) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	parts := strings.SplitN(s, " ", 2)[0]
	nums := strings.Split(parts, ".")
	if len(nums) < 2 {
		return false
	}
	maj, err1 := strconv.Atoi(nums[0])
	min, err2 := strconv.Atoi(nums[1])
	if err1 != nil || err2 != nil {
		return false
	}
	if maj != major {
		return maj > major
	}
	return min >= minor
}

// unsafePtr 把系统返回的地址转成指针。这块内存不在 Go 堆上，转换是安全的。
func unsafePtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}
