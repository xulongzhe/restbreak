//go:build windows

package winui

import (
	"fmt"

	"github.com/xulongzhe/restbreak/internal/win32"
)

// Monitor 是一块屏幕的物理像素矩形。
type Monitor struct {
	Rect    win32.RECT
	Primary bool
	Name    string
}

// EnumMonitors 枚举所有屏幕，主屏排在最前面。
func EnumMonitors() []Monitor {
	var out []Monitor
	_ = win32.EnumDisplayMonitors(func(h win32.HMONITOR, r win32.RECT) bool {
		mi, ok := win32.GetMonitorInfo(h)
		if !ok {
			return true
		}
		out = append(out, Monitor{
			Rect:    mi.RcMonitor,
			Primary: mi.DwFlags&win32.MONITORINFOF_PRIMARY != 0,
		})
		return true
	})
	// 主屏挪到第一个：状态条只画在主屏上，副屏保持干净。
	for i, m := range out {
		if m.Primary && i > 0 {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	if len(out) == 0 {
		// 理论上不会发生。真发生了就当成一块主屏，别让程序崩掉。
		w := win32.GetSystemMetrics(0)
		h := win32.GetSystemMetrics(1)
		out = []Monitor{{Rect: win32.RECT{Left: 0, Top: 0, Right: w, Bottom: h}, Primary: true}}
	}
	return out
}

// shot 是某块屏幕在某一刻的静态画面。它躺在内存里，不落盘。
type shot struct {
	dc  win32.HDC
	bmp win32.HBITMAP
	old win32.HGDIOBJ
	w   int32
	h   int32
}

// capture 把整块屏幕抓成一张位图。
// 用物理像素 1:1 抓，贴回去时也是 1:1，所以画面不糊、不缩放。
func capture(r win32.RECT) (*shot, error) {
	w, h := r.Width(), r.Height()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("屏幕尺寸异常：%dx%d", w, h)
	}
	screen := win32.GetDC(0)
	if screen == 0 {
		return nil, fmt.Errorf("取不到屏幕设备上下文")
	}
	defer win32.ReleaseDC(0, screen)

	mem := win32.CreateCompatibleDC(screen)
	if mem == 0 {
		return nil, fmt.Errorf("建不了内存画布")
	}
	bmp := win32.CreateCompatibleBitmap(screen, w, h)
	if bmp == 0 {
		win32.DeleteDC(mem)
		return nil, fmt.Errorf("建不了屏幕位图")
	}
	old := win32.SelectObject(mem, win32.HGDIOBJ(bmp))
	if !win32.BitBlt(mem, 0, 0, w, h, screen, r.Left, r.Top, win32.SRCCOPY) {
		win32.SelectObject(mem, old)
		win32.DeleteObject(win32.HGDIOBJ(bmp))
		win32.DeleteDC(mem)
		return nil, fmt.Errorf("抓屏失败（坐标 %d,%d %dx%d）", r.Left, r.Top, w, h)
	}
	return &shot{dc: mem, bmp: bmp, old: old, w: w, h: h}, nil
}

// free 释放这张截图占用的系统资源。不释放会漏 GDI 句柄，反复休息几十次后画不出东西。
func (s *shot) free() {
	if s == nil {
		return
	}
	if s.dc != 0 {
		if s.old != 0 {
			win32.SelectObject(s.dc, s.old)
		}
		win32.DeleteDC(s.dc)
		s.dc = 0
	}
	if s.bmp != 0 {
		win32.DeleteObject(win32.HGDIOBJ(s.bmp))
		s.bmp = 0
	}
}
