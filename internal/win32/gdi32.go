//go:build windows

package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func CreateCompatibleDC(hdc HDC) HDC {
	r, _, _ := pCreateCompatibleDC.Call(uintptr(hdc))
	return HDC(r)
}

func CreateCompatibleBitmap(hdc HDC, w, h int32) HBITMAP {
	r, _, _ := pCreateCompatibleBitmap.Call(uintptr(hdc), uintptr(w), uintptr(h))
	return HBITMAP(r)
}

// CreateDIBSection 建一张可以直接写像素的位图，返回位图句柄和像素首地址。
// 屏幕截图和半透明遮罩都用它。
func CreateDIBSection(hdc HDC, w, h int32, bitCount uint16) (HBITMAP, unsafe.Pointer, error) {
	bi := BITMAPINFO{
		BmiHeader: BITMAPINFOHEADER{
			BiSize:        uint32(unsafe.Sizeof(BITMAPINFOHEADER{})),
			BiWidth:       w,
			BiHeight:      h, // 必须为正：我们要自顶向下方便写像素
			BiPlanes:      1,
			BiBitCount:    bitCount,
			BiCompression: BI_RGB,
		},
	}
	var bits unsafe.Pointer
	r, _, err := pCreateDIBSection.Call(uintptr(hdc), ptr(unsafe.Pointer(&bi)),
		DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if r == 0 {
		return 0, nil, err
	}
	return HBITMAP(r), bits, nil
}

func SelectObject(hdc HDC, obj HGDIOBJ) HGDIOBJ {
	r, _, _ := pSelectObject.Call(uintptr(hdc), uintptr(obj))
	return HGDIOBJ(r)
}

func DeleteObject(obj HGDIOBJ) bool {
	if obj == 0 {
		return false
	}
	r, _, _ := pDeleteObject.Call(uintptr(obj))
	return r != 0
}

func DeleteDC(hdc HDC) bool {
	r, _, _ := pDeleteDC.Call(uintptr(hdc))
	return r != 0
}

func BitBlt(dst HDC, dx, dy, w, h int32, src HDC, sx, sy int32, rop uint32) bool {
	r, _, _ := pBitBlt.Call(uintptr(dst), uintptr(dx), uintptr(dy), uintptr(w), uintptr(h),
		uintptr(src), uintptr(sx), uintptr(sy), uintptr(rop))
	return r != 0
}

// CreateFont 建字体。height 为负表示按字符高度算（推荐）。
func CreateFont(height int32, weight int32, face string) HFONT {
	fp, _ := windows.UTF16PtrFromString(face)
	r, _, _ := pCreateFont.Call(
		uintptr(height), 0, 0, 0, uintptr(weight),
		0, 0, 0, // 斜体 / 下划线 / 删除线
		1,       // 字符集 ANSI_CHARSET，中文由系统字体链接兜底
		0, 0, 5, // 输出精度 / 裁剪精度 / 质量 CLEARTYPE
		0, ptr(unsafe.Pointer(fp)))
	return HFONT(r)
}

func SetTextColor(hdc HDC, color uint32) uint32 {
	r, _, _ := pSetTextColor.Call(uintptr(hdc), uintptr(color))
	return uint32(r)
}

func SetBkMode(hdc HDC, mode int32) int32 {
	r, _, _ := pSetBkMode.Call(uintptr(hdc), uintptr(mode))
	return int32(r)
}

func CreateSolidBrush(color uint32) HBRUSH {
	r, _, _ := pCreateSolidBrush.Call(uintptr(color))
	return HBRUSH(r)
}

func GetStockObject(index int32) HGDIOBJ {
	r, _, _ := pGetStockObject.Call(uintptr(index))
	return HGDIOBJ(r)
}

func GetDeviceCaps(hdc HDC, index int32) int32 {
	r, _, _ := pGetDeviceCaps.Call(uintptr(hdc), uintptr(index))
	return int32(r)
}

// AlphaBlend 把源 DC 的内容按半透明方式画到目标上。这里用来整体压暗截图。
func AlphaBlend(dst HDC, dx, dy, dw, dh int32, src HDC, sx, sy, sw, sh int32, alpha byte) bool {
	bf := BLENDFUNCTION{
		BlendOp:             AC_SRC_OVER,
		SourceConstantAlpha: alpha,
		AlphaFormat:         0,
	}
	r, _, _ := pAlphaBlend.Call(uintptr(dst), uintptr(dx), uintptr(dy), uintptr(dw), uintptr(dh),
		uintptr(src), uintptr(sx), uintptr(sy), uintptr(sw), uintptr(sh),
		uintptr(*(*uint32)(unsafe.Pointer(&bf))))
	return r != 0
}

// RGB 把三个分量拼成系统要的 COLORREF（0x00BBGGRR，注意是反的）。
func RGB(r, g, b byte) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}
