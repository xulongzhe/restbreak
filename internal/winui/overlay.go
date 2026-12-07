//go:build windows

package winui

import (
	"fmt"
	"time"

	"github.com/xulongzhe/restbreak/internal/win32"
)

const (
	idTimerCountdown = 1

	// 压暗程度：0 = 不压，255 = 全黑。35% 只让画面稍微暗一点，
	// 一眼看不出「屏幕被人接管了」，但又能感觉到状态变了。
	dimAlpha = 90

	// 提示条尺寸，以 1920 宽的屏幕为基准，其他分辨率按比例缩放。
	barWidthDp  = 420
	barHeightDp = 46
	barMarginDp = 14
)

// barAtTop 为 false 时提示条跑到底部。
const barAtTop = true

var overlayClassAtom win32.ATOM

// overlayPane 是一块屏幕上的遮罩窗口。
type overlayPane struct {
	hwnd win32.HWND
	mon  Monitor
	img  *shot // 锁屏那一刻的静态画面
}

// Overlay 是所有屏幕遮罩的集合。
//
// 原理：先把每块屏幕抓成一张位图，再用置顶全屏窗口把这张位图原样贴上。
// 于是屏幕看起来「卡住」了 —— 桌面本身没被改动，撤掉窗口就原样回来。
//
// 画面上只多一条窄窄的状态条（倒计时 + 提示），不糊大字、不挡内容，
// 旁边的人扫一眼不会立刻发现屏幕被接管了。
type Overlay struct {
	app     *App
	panes   []*overlayPane
	primary *overlayPane
	byHwnd  map[win32.HWND]*overlayPane

	fontBar  win32.HFONT
	barBrush win32.HBRUSH
	dimBrush win32.HBRUSH

	dimDC  win32.HDC
	dimBmp win32.HBITMAP
	active bool
}

func newOverlay(app *App) *Overlay {
	return &Overlay{app: app, byHwnd: map[win32.HWND]*overlayPane{}}
}

// Count 返回当前铺了几块屏幕的遮罩，用于日志和自检。
func (o *Overlay) Count() int { return len(o.panes) }

// Active 表示现在是否正盖着遮罩。
func (o *Overlay) Active() bool { return o.active }

// PrimaryHwnd 返回主屏遮罩窗口的句柄。
func (o *Overlay) PrimaryHwnd() win32.HWND {
	if o.primary == nil {
		return 0
	}
	return o.primary.hwnd
}

// Show 开始冻结。返回的 error 只用于日志：某块屏幕抓不到不该影响其他屏幕休息。
func (o *Overlay) Show() error {
	if o.active {
		return nil
	}
	monitors := EnumMonitors()

	// 必须先抓图再建窗口，否则抓到的是自己刚铺上的遮罩。
	var failed []string
	shots := make([]*shot, 0, len(monitors))
	for _, m := range monitors {
		s, err := capture(m.Rect)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%d,%d 区域：%v", m.Rect.Left, m.Rect.Top, err))
			shots = append(shots, nil)
			continue
		}
		shots = append(shots, s)
	}

	if err := o.registerClass(); err != nil {
		for _, s := range shots {
			s.free()
		}
		return err
	}

	for i, m := range monitors {
		o.addPane(m, shots[i])
	}
	if o.primary == nil {
		for _, s := range shots {
			s.free()
		}
		o.hideResources()
		return fmt.Errorf("一块屏幕都没盖住")
	}

	o.makeFonts()
	o.makeDim()

	// 键盘拦截和置顶抢前台。
	if o.app.hook != nil {
		o.app.hook.SetBlocking(true)
	}
	win32.ForceForeground(o.primary.hwnd)
	for _, p := range o.panes {
		win32.SetWindowPos(p.hwnd, win32.HWND(win32.HWND_TOPMOST), 0, 0, 0, 0,
			win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE|win32.SWP_SHOWWINDOW)
	}
	win32.SetTimer(o.primary.hwnd, idTimerCountdown, 1000)
	o.active = true
	logf("遮罩已铺开：%d 块屏幕，主屏 %dx%d", len(o.panes),
		o.primary.mon.Rect.Width(), o.primary.mon.Rect.Height())

	if len(failed) > 0 {
		return fmt.Errorf("有屏幕没能冻结：%v", failed)
	}
	return nil
}

// addPane 在一块屏幕上铺遮罩。传进来的截图已经被抓好了。
func (o *Overlay) addPane(m Monitor, s *shot) *overlayPane {
	p := &overlayPane{mon: m, img: s}
	p.hwnd = win32.CreateWindowEx(
		win32.WS_EX_TOPMOST|win32.WS_EX_TOOLWINDOW|win32.WS_EX_CONTROLPARENT,
		overlayClassName, "休息中",
		win32.WS_POPUP|win32.WS_VISIBLE|win32.WS_CLIPCHILDREN,
		m.Rect.Left, m.Rect.Top, m.Rect.Width(), m.Rect.Height(),
		0, 0, win32.GetModuleHandle())
	if p.hwnd == 0 {
		s.free()
		return nil
	}
	o.panes = append(o.panes, p)
	o.byHwnd[p.hwnd] = p
	if m.Primary || o.primary == nil {
		o.primary = p
	}
	return p
}

// refill 处理休息期间插拔显示器：新插上的屏幕补一层遮罩，
// 拔掉的屏幕把对应窗口收掉。不这样做的话，新屏幕会明晃晃地露在遮罩外面。
func (o *Overlay) refill() {
	if !o.active {
		return
	}
	monitors := EnumMonitors()
	key := func(r win32.RECT) [2]int32 { return [2]int32{r.Left, r.Top} }

	live := make(map[[2]int32]bool, len(monitors))
	for _, m := range monitors {
		live[key(m.Rect)] = true
	}

	kept := o.panes[:0]
	for _, p := range o.panes {
		if live[key(p.mon.Rect)] {
			kept = append(kept, p)
			continue
		}
		win32.DestroyWindow(p.hwnd)
		p.img.free()
		delete(o.byHwnd, p.hwnd)
		if o.primary == p {
			o.primary = nil
		}
	}
	o.panes = kept

	covered := make(map[[2]int32]bool, len(o.panes))
	for _, p := range o.panes {
		covered[key(p.mon.Rect)] = true
	}
	for _, m := range monitors {
		if covered[key(m.Rect)] {
			continue
		}
		// 只抓新屏幕那块区域：其他屏幕已经被自己的遮罩盖着，抓了也没用。
		s, err := capture(m.Rect)
		if err != nil {
			logf("新屏幕冻不住（%d,%d）：%v", m.Rect.Left, m.Rect.Top, err)
			continue
		}
		o.addPane(m, s)
	}

	if o.primary == nil {
		if len(o.panes) == 0 {
			o.Hide()
			return
		}
		o.primary = o.panes[0]
		// 原来那块屏被拔了，计时器得挂到新的主屏窗口上，否则倒计时不再刷新。
		win32.SetTimer(o.primary.hwnd, idTimerCountdown, 1000)
		win32.ForceForeground(o.primary.hwnd)
	}
	o.Repaint()
	logf("显示器变化后重新铺遮罩：%d 块屏幕", len(o.panes))
}

// Hide 撤掉遮罩，桌面立刻回到原样。
func (o *Overlay) Hide() {
	if !o.active {
		return
	}
	o.active = false
	if o.primary != nil {
		win32.KillTimer(o.primary.hwnd, idTimerCountdown)
	}
	for _, p := range o.panes {
		win32.DestroyWindow(p.hwnd)
		p.img.free()
		delete(o.byHwnd, p.hwnd)
	}
	o.panes = nil
	o.primary = nil
	o.hideResources()
	if o.app.hook != nil {
		o.app.hook.SetBlocking(false)
	}
}

// Repaint 重画所有屏幕。每秒一次，只为了更新倒计时数字。
func (o *Overlay) Repaint() {
	for _, p := range o.panes {
		win32.InvalidateRect(p.hwnd, nil, false)
	}
}

// KeepOnTop 把遮罩重新按回最前面。
// 有些程序（播放器、游戏启动器）会自己抢顶层，隔一秒按一次就够了。
func (o *Overlay) KeepOnTop() {
	if !o.active || o.primary == nil {
		return
	}
	fg := win32.GetForegroundWindow()
	if fg != 0 && win32.WindowProcessID(fg) == win32.CurrentProcessID() {
		return // 前台还是我们自己的窗口（比如密码框），别抢回来
	}
	for _, p := range o.panes {
		win32.SetWindowPos(p.hwnd, win32.HWND(win32.HWND_TOPMOST), 0, 0, 0, 0,
			win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE|win32.SWP_SHOWWINDOW)
	}
	win32.ForceForeground(o.primary.hwnd)
}

const overlayClassName = "RestBreakFreezeOverlay"

func (o *Overlay) registerClass() error {
	if overlayClassAtom != 0 {
		return nil
	}
	wc := win32.WNDCLASSEXW{
		Style:         0,
		LpfnWndProc:   o.proc(),
		HInstance:     win32.GetModuleHandle(),
		HCursor:       win32.LoadCursor(win32.IDC_ARROW),
		LpszClassName: strPtr(overlayClassName),
	}
	if atom := win32.RegisterClassEx(&wc); atom == 0 {
		return fmt.Errorf("注册遮罩窗口类失败")
	} else {
		overlayClassAtom = atom
	}
	return nil
}

// proc 是所有遮罩窗口共用的窗口过程。窗口句柄到 pane 的对应关系查表得到。
func (o *Overlay) proc() uintptr {
	return newWndProc(o.handleMessage)
}

func (o *Overlay) handleMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	p := o.byHwnd[hwnd]
	switch msg {
	case win32.WM_PAINT:
		var ps win32.PAINTSTRUCT
		hdc := win32.BeginPaint(hwnd, &ps)
		if p != nil && hdc != 0 {
			o.draw(p, hdc)
		}
		win32.EndPaint(hwnd, &ps)
		return 0, true
	case win32.WM_ERASEBKGND:
		return 1, true
	case win32.WM_DISPLAYCHANGE:
		// 休息中插拔显示器 / 改分辨率：系统会广播这条消息，按新布局补齐遮罩。
		o.refill()
		return 0, true
	case win32.WM_TIMER:
		if wparam == idTimerCountdown {
			o.Repaint()
			o.KeepOnTop()
			return 0, true
		}
	case win32.WM_LBUTTONUP:
		// 点状态条 = 想提前结束，去要密码。
		if p != nil && p == o.primary && o.hitBar(p, lparam) {
			o.app.requestEndViaMessage()
			return 0, true
		}
	case wmOverlayAsk:
		o.app.RequestEarlyEnd()
		return 0, true
	}
	return 0, false
}

// --- 绘制 ---

// scaleOf 返回某块屏幕的绘制缩放：以 1920 宽为 1.0，夹在 0.6 到 1.6 之间，
// 免得 8K 屏上一条字大得像广告牌。
func scaleOf(w int32) float64 {
	s := float64(w) / 1920.0
	if s < 0.6 {
		s = 0.6
	}
	if s > 1.6 {
		s = 1.6
	}
	return s
}

// barRect 算出状态条在这块屏幕客户区里的位置。
func barRect(w, h int32, scale float64) win32.RECT {
	bw := int32(float64(barWidthDp) * scale)
	bh := int32(float64(barHeightDp) * scale)
	margin := int32(float64(barMarginDp) * scale)
	left := (w - bw) / 2
	top := margin
	if !barAtTop {
		top = h - margin - bh
	}
	return win32.RECT{Left: left, Top: top, Right: left + bw, Bottom: top + bh}
}

// draw 把一个 pane 画出来：静态画面 + 轻微压暗 + 顶部状态条。
func (o *Overlay) draw(p *overlayPane, hdc win32.HDC) {
	w, h := p.mon.Rect.Width(), p.mon.Rect.Height()
	if p.img != nil {
		w, h = p.img.w, p.img.h
		win32.BitBlt(hdc, 0, 0, w, h, p.img.dc, 0, 0, win32.SRCCOPY)
	} else {
		r := win32.RECT{Right: w, Bottom: h}
		win32.FillRect(hdc, &r, win32.HBRUSH(win32.GetStockObject(4)))
	}
	if o.dimDC != 0 {
		if !win32.AlphaBlend(hdc, 0, 0, w, h, o.dimDC, 0, 0, 1, 1, dimAlpha) {
			// 混合失败也不能让屏幕一片白：退回纯黑覆盖，字还能看见。
			r := win32.RECT{Right: w, Bottom: h}
			win32.FillRect(hdc, &r, o.blackBrush())
		}
	}
	// 状态条只出现在主屏上，副屏保持干净。
	if p != o.primary {
		return
	}

	scale := scaleOf(w)
	bar := barRect(w, h, scale)
	win32.FillRect(hdc, &bar, o.barBrush)

	inner := bar
	pad := int32(18 * scale)
	inner.Left += pad
	inner.Right -= pad
	if o.fontBar != 0 {
		win32.SelectObject(hdc, win32.HGDIOBJ(o.fontBar))
		win32.SetBkMode(hdc, win32.TRANSPARENT)
		win32.SetTextColor(hdc, win32.RGB(238, 240, 246))
		win32.DrawText(hdc, "休息中 · 还剩 "+formatDur(o.app.eng.Remaining(time.Now())), &inner,
			win32.DT_LEFT|win32.DT_SINGLELINE|win32.DT_VCENTER|win32.DT_NOPREFIX)
		win32.SetTextColor(hdc, win32.RGB(150, 156, 170))
		win32.DrawText(hdc, "Ctrl+Alt+U 提前结束", &inner,
			win32.DT_RIGHT|win32.DT_SINGLELINE|win32.DT_VCENTER|win32.DT_NOPREFIX)
	}
}

// hitBar 判断鼠标是不是点在状态条上。lparam 里是客户区坐标。
func (o *Overlay) hitBar(p *overlayPane, lparam uintptr) bool {
	x := int32(int16(win32.LOWORD(lparam)))
	y := int32(int16(win32.HIWORD(lparam)))
	w, h := p.mon.Rect.Width(), p.mon.Rect.Height()
	if p.img != nil {
		w, h = p.img.w, p.img.h
	}
	r := barRect(w, h, scaleOf(w))
	return x >= r.Left && x <= r.Right && y >= r.Top && y <= r.Bottom
}

func formatDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	// 向上取整到秒，免得最后一秒显示 "00:00" 却还没解锁。
	sec := int((d + time.Second - 1) / time.Second)
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func (o *Overlay) makeFonts() {
	scale := scaleOf(o.primary.mon.Rect.Width())
	o.fontBar = win32.CreateFont(int32(-20*scale), 500, "Microsoft YaHei")
}

func (o *Overlay) makeDim() {
	screen := win32.GetDC(0)
	defer win32.ReleaseDC(0, screen)
	bmp, bits, err := win32.CreateDIBSection(screen, 1, 1, 32)
	if err != nil || bits == nil {
		return
	}
	// 1x1 的纯黑像素，贴的时候按需拉伸并整体调透明度。
	px := (*[4]byte)(bits)
	px[0], px[1], px[2], px[3] = 0, 0, 0, 255
	dc := win32.CreateCompatibleDC(screen)
	if dc == 0 {
		win32.DeleteObject(win32.HGDIOBJ(bmp))
		return
	}
	win32.SelectObject(dc, win32.HGDIOBJ(bmp))
	o.dimDC, o.dimBmp = dc, bmp
	o.barBrush = win32.CreateSolidBrush(win32.RGB(26, 30, 40))
}

func (o *Overlay) blackBrush() win32.HBRUSH {
	if o.dimBrush == 0 {
		o.dimBrush = win32.CreateSolidBrush(win32.RGB(20, 22, 28))
	}
	return o.dimBrush
}

func (o *Overlay) hideResources() {
	if o.dimDC != 0 {
		win32.DeleteDC(o.dimDC)
		o.dimDC = 0
	}
	if o.dimBmp != 0 {
		win32.DeleteObject(win32.HGDIOBJ(o.dimBmp))
		o.dimBmp = 0
	}
	if o.barBrush != 0 {
		win32.DeleteObject(win32.HGDIOBJ(o.barBrush))
		o.barBrush = 0
	}
	if o.dimBrush != 0 {
		win32.DeleteObject(win32.HGDIOBJ(o.dimBrush))
		o.dimBrush = 0
	}
	if o.fontBar != 0 {
		win32.DeleteObject(win32.HGDIOBJ(o.fontBar))
		o.fontBar = 0
	}
}
