//go:build windows

package win32

import (
	"encoding/binary"
	"math"
)

// MakeTrayIcon 现场画一个托盘图标：蓝色圆底 + 两根白色竖杠（暂停/休息的意思）。
// 好处是仓库里不用放二进制资源文件，换颜色改一行就行。
func MakeTrayIcon(size int) HICON {
	if size <= 0 {
		size = 32
	}
	return CreateIconFromResourceEx(buildICO(size))
}

// 图标配色。
var (
	iconBlue  = [3]float64{0x2F, 0x6F, 0xEB}
	iconWhite = [3]float64{0xFF, 0xFF, 0xFF}
)

// buildICO 生成 32 位带 alpha 的 .ico 字节流。
func buildICO(size int) []byte {
	px := make([]byte, size*size*4) // BGRA，自顶向下
	const ss = 4                    // 每个像素 4x4 采样，边缘就不会有锯齿
	cx, cy := float64(size)/2, float64(size)/2
	radius := float64(size) * 0.48
	// 两根竖杠的位置（按比例，换个尺寸也不会变形）。
	barW := float64(size) * 0.11
	barH := float64(size) * 0.42
	barGap := float64(size) * 0.07
	barTop := cy - barH/2

	inCircle := func(x, y float64) bool {
		dx, dy := x-cx, y-cy
		return math.Hypot(dx, dy) <= radius
	}
	inBar := func(x, y float64) bool {
		if y < barTop || y > barTop+barH {
			return false
		}
		left := cx - barGap/2 - barW
		right := cx + barGap/2
		return (x >= left && x <= left+barW) || (x >= right && x <= right+barW)
	}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var circleHits, barHits int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/ss
					fy := float64(y) + (float64(sy)+0.5)/ss
					if inCircle(fx, fy) {
						circleHits++
						if inBar(fx, fy) {
							barHits++
						}
					}
				}
			}
			if circleHits == 0 {
				continue // 完全在圆外：保持全透明
			}
			alpha := float64(circleHits) / (ss * ss)
			whiteMix := float64(barHits) / float64(circleHits)
			r := iconBlue[0]*(1-whiteMix) + iconWhite[0]*whiteMix
			g := iconBlue[1]*(1-whiteMix) + iconWhite[1]*whiteMix
			b := iconBlue[2]*(1-whiteMix) + iconWhite[2]*whiteMix
			i := (y*size + x) * 4
			px[i+0] = byte(b)
			px[i+1] = byte(g)
			px[i+2] = byte(r)
			px[i+3] = byte(alpha * 255)
		}
	}

	// ICO 文件头：1 个图标的目录 + 图像数据。
	const dirSize = 6 + 16
	w, h := size, size
	// BITMAPINFOHEADER 里高度要写成 2 倍（颜色位图 + 掩码位图各占一份）。
	const biSize = 40
	maskRow := ((w + 31) / 32) * 4 // 1bpp 掩码每行按 4 字节对齐
	dataSize := biSize + w*h*4 + maskRow*h

	buf := make([]byte, dirSize+dataSize)
	le := binary.LittleEndian
	// ICONDIR
	le.PutUint16(buf[0:], 0)
	le.PutUint16(buf[2:], 1) // 1 = 图标
	le.PutUint16(buf[4:], 1) // 共 1 张
	// ICONDIRENTRY（宽高写 0 表示 256）
	buf[6] = byte(w)
	buf[7] = byte(h)
	buf[8] = 0
	buf[9] = 0
	le.PutUint16(buf[10:], 1)  // 平面数
	le.PutUint16(buf[12:], 32) // 每像素位数
	le.PutUint32(buf[14:], uint32(dataSize))
	le.PutUint32(buf[18:], dirSize)

	img := buf[dirSize:]
	le.PutUint32(img[0:], biSize)
	le.PutUint32(img[4:], uint32(w))
	le.PutUint32(img[8:], uint32(h*2))
	le.PutUint16(img[12:], 1)
	le.PutUint16(img[14:], 32)
	le.PutUint32(img[16:], 0) // BI_RGB
	le.PutUint32(img[20:], uint32(w*h*4))
	// 颜色位图按行倒着存（DIB 是左下角优先）。
	base := biSize
	for y := 0; y < h; y++ {
		src := (h - 1 - y) * w * 4
		copy(img[base+y*w*4:], px[src:src+w*4])
	}
	// 掩码区全 0：alpha 通道已经表达了透明度，掩码只在很老的系统上有用。
	return buf
}
