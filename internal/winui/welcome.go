//go:build windows

package winui

import (
	"fmt"

	"github.com/xulongzhe/restbreak/internal/config"
	"github.com/xulongzhe/restbreak/internal/win32"
)

// 欢迎窗：程序启动时在屏幕上显示一下，告诉用户「我起来了，图标在这儿」。
//
// 为什么要它：这个程序启动后只在通知区域留一个图标，别的什么都没有。
// 双击 exe 之后屏幕上一点反应都没有，用户会以为没打开、又双击一次。
//
// 几个刻意的设计：
//   - 用系统配色而不是写死颜色，深色模式下不会突兀。
//   - 不会自己消失：什么时候关由用户决定，他点「知道了」或者关掉才走。
//   - 不带任何输入框。它只负责报到，改设置点按钮进设置窗。

const welcomeClassName = "RestBreakWelcome"

// 取消置顶用的定时器编号，以及「在最前面站多久」。
//
// 时间太短用户还没抬眼它就躲到后面了，太长又成了挡路的。
// 2 秒够看清卡片上写了什么，剩下的交给用户自己切窗口。
const (
	idWelcomeDropTop = 1
	welcomeDropTopMs = 2000
)

// 按钮编号。用自绘按钮，所以编号由我们自己发。
const (
	idWelcomeSettings = 501
	idWelcomeOK       = 502
)

// 配色。R/G/B 是正常写法，具体到系统那套反序的数值由 win32.RGB 处理。
var (
	colText   = [3]byte{0x1A, 0x1A, 0x1A}
	colSubtle = [3]byte{0x6B, 0x6B, 0x6B}
	colAccent = [3]byte{0x2F, 0x6F, 0xEB}
	colLine   = [3]byte{0xE3, 0xE3, 0xE3}
)

// 按钮在客户区里的位置，画的时候和点的时候都要用，所以算一次存下来。
type welcomeHit struct {
	rect win32.RECT
	id   int
}

type welcomeUI struct {
	app  *App
	hwnd win32.HWND

	fontTitle win32.HFONT
	fontBody  win32.HFONT
	fontSmall win32.HFONT
	fontBtn   win32.HFONT

	scale float64
	hits  []welcomeHit // 可点的区域：只有两个按钮

	// hoverID 是鼠标当前停在上面的按钮编号，-1 表示没停在任何按钮上。
	// 靠它决定按钮要不要画成按下前的浅色底。
	hoverID int

	text, sub, meta string
}

// showWelcome 弹出欢迎窗。已经在显示就只是把它重新提到前面。
//
// 这个函数必须在后台线程（托盘窗口所在的那个）上调用：它建窗口要求同一个线程。
func (a *App) showWelcome() {
	if a.welcome != nil {
		win32.ShowWindow(a.welcome.hwnd, win32.SW_SHOW)
		win32.SetWindowPos(a.welcome.hwnd, win32.HWND(win32.HWND_TOPMOST), 0, 0, 0, 0,
			win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE)
		return
	}
	w := &welcomeUI{app: a, hoverID: -1, scale: uiScale()}
	cfg := a.cfg
	w.text = "休息提醒已经启动"
	w.sub = "以后它会一直待在这儿，到点提醒你休息。"
	w.meta = fmt.Sprintf("工作 %s 分钟 · 休息 %s 分钟",
		config.FormatMinutes(cfg.WorkMinutes), config.FormatMinutes(cfg.BreakMinutes))
	if len(cfg.WorkWindows) > 0 {
		w.meta += " · 只在 " + config.FormatWorkWindows(cfg.WorkWindows) + " 计时"
	}
	if err := w.create(); err != nil {
		// 欢迎窗只是「打个招呼」，建不出来不能影响正事，记一笔就算了。
		logf("欢迎窗没建出来：%v", err)
		return
	}
	a.welcome = w
}

func (w *welcomeUI) create() error {
	inst := win32.GetModuleHandle()
	wc := win32.WNDCLASSEXW{
		LpfnWndProc: newWndProc(w.handleMessage),
		HInstance:   inst,
		HIcon:       win32.LoadAppIcon(0),
		// 小图标单独给一份：窗口标题栏、Alt+Tab 用的是它。
		// 只给大图标的话，系统会把大图临时缩到十几像素，边缘就糊。
		HIconSm: win32.LoadAppIcon(win32.TrayIconSize()),
		HCursor: win32.LoadCursor(win32.IDC_ARROW),
		// 背景自己画，避免窗口一出现先闪一下系统灰底。
		LpszClassName: strPtr(welcomeClassName),
	}
	if win32.RegisterClassEx(&wc) == 0 {
		return fmt.Errorf("注册欢迎窗窗口类失败")
	}

	s := w.scale
	cw, ch := int32(420*s), int32(212*s)
	// 无边框弹出窗：圆角自己画，看起来像一张卡片而不是一个程序窗体。
	style := uint32(win32.WS_POPUP | win32.WS_CLIPCHILDREN)
	exStyle := uint32(win32.WS_EX_TOOLWINDOW)
	x, y := centerOnScreen(cw, ch)
	// 稍微往上挪一点：视觉重心在中间偏上更舒服。
	y -= ch / 6

	w.hwnd = win32.CreateWindowEx(exStyle, welcomeClassName, "休息提醒", style,
		x, y, cw, ch, 0, 0, inst)
	if w.hwnd == 0 {
		return fmt.Errorf("创建欢迎窗失败")
	}

	w.fontTitle = win32.CreateFont(int32(-22*s), 600, "Microsoft YaHei")
	w.fontBody = win32.CreateFont(int32(-15*s), 400, "Microsoft YaHei")
	w.fontSmall = win32.CreateFont(int32(-13*s), 400, "Microsoft YaHei")
	w.fontBtn = win32.CreateFont(int32(-14*s), 400, "Microsoft YaHei")

	// 两个按钮靠右下角排，和 Windows 对话框的习惯一致（确定的在最右）。
	pad := int32(24 * s)
	btnH := int32(32 * s)
	btnOKW := int32(84 * s)
	btnSetW := int32(112 * s)
	btnY := ch - pad - btnH
	okX := cw - pad - btnOKW
	setX := okX - int32(10*s) - btnSetW

	w.hits = []welcomeHit{
		{rect: win32.RECT{Left: setX, Top: btnY, Right: setX + btnSetW, Bottom: btnY + btnH}, id: idWelcomeSettings},
		{rect: win32.RECT{Left: okX, Top: btnY, Right: okX + btnOKW, Bottom: btnY + btnH}, id: idWelcomeOK},
	}

	win32.ShowWindow(w.hwnd, win32.SW_SHOW)
	// 一露面先置顶：用户刚双击完 exe，得马上看见它。
	// 但不一直压在上面——过一会儿降回普通层，用户切到别的窗口后
	// 它就该乖乖被盖住，而不是赖在最前面挡着干活。
	win32.SetWindowPos(w.hwnd, win32.HWND(win32.HWND_TOPMOST), 0, 0, 0, 0,
		win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE)
	win32.SetTimer(w.hwnd, idWelcomeDropTop, welcomeDropTopMs)
	return nil
}

func (w *welcomeUI) handleMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case win32.WM_ERASEBKGND:
		// 背景在 WM_PAINT 里一次画完，这里说「画好了」，避免闪。
		return 1, true
	case win32.WM_PAINT:
		w.paint()
		return 0, true
	case win32.WM_MOUSEMOVE:
		w.onMouseMove(win32.POINT{X: int32(win32.LOWORD(lparam)), Y: int32(win32.HIWORD(lparam))})
		return 0, true
	case win32.WM_LBUTTONUP:
		w.onClick(win32.POINT{X: int32(win32.LOWORD(lparam)), Y: int32(win32.HIWORD(lparam))})
		return 0, true
	case win32.WM_TIMER:
		if wparam == idWelcomeDropTop {
			// 只降这一次，降完这个定时器就没用了。
			win32.KillTimer(w.hwnd, idWelcomeDropTop)
			win32.SetWindowPos(w.hwnd, win32.HWND(win32.HWND_NOTOPMOST), 0, 0, 0, 0,
				win32.SWP_NOMOVE|win32.SWP_NOSIZE|win32.SWP_NOACTIVATE)
			return 0, true
		}
	case win32.WM_CLOSE:
		w.close()
		return 0, true
	}
	return 0, false
}

// --- 交互 ---

func (w *welcomeUI) onMouseMove(pt win32.POINT) {
	id := w.hitTest(pt)
	if id != w.hoverID {
		w.hoverID = id
		win32.InvalidateRect(w.hwnd, nil, false)
	}
}

func (w *welcomeUI) onClick(pt win32.POINT) {
	switch w.hitTest(pt) {
	case idWelcomeSettings:
		a := w.app
		w.close()
		a.openSettings(false)
	case idWelcomeOK:
		w.close()
	}
}

func (w *welcomeUI) hitTest(pt win32.POINT) int {
	for _, h := range w.hits {
		if pt.X >= h.rect.Left && pt.X < h.rect.Right &&
			pt.Y >= h.rect.Top && pt.Y < h.rect.Bottom {
			return h.id
		}
	}
	return -1
}

func (w *welcomeUI) close() {
	if w.hwnd == 0 {
		return
	}
	// 先清空指针：DestroyWindow 会同步回调到 WM_DESTROY 之前就把句柄干掉，
	// 留着旧值容易在别处误用。
	hwnd := w.hwnd
	w.hwnd = 0
	win32.DestroyWindow(hwnd)
	for _, f := range []win32.HFONT{w.fontTitle, w.fontBody, w.fontSmall, w.fontBtn} {
		if f != 0 {
			win32.DeleteObject(win32.HGDIOBJ(f))
		}
	}
	w.fontTitle, w.fontBody, w.fontSmall, w.fontBtn = 0, 0, 0, 0
	if w.app.welcome == w {
		w.app.welcome = nil
	}
}

// --- 绘制 ---

func (w *welcomeUI) paint() {
	var ps win32.PAINTSTRUCT
	hdc := win32.BeginPaint(w.hwnd, &ps)
	if hdc == 0 {
		return
	}
	defer win32.EndPaint(w.hwnd, &ps)

	var rc win32.RECT
	win32.GetClientRect(w.hwnd, &rc)
	s := w.scale

	bg := win32.GetSysColor(win32.COLOR_WINDOW)
	brush := win32.CreateSolidBrush(bg)
	win32.FillRect(hdc, &rc, brush)
	win32.DeleteObject(win32.HGDIOBJ(brush))

	win32.SetBkMode(hdc, win32.TRANSPARENT)

	pad := int32(24 * s)

	// 标题
	titleRect := win32.RECT{Left: pad, Top: int32(22 * s), Right: rc.Right - pad, Bottom: int32(54 * s)}
	win32.SelectObject(hdc, win32.HGDIOBJ(w.fontTitle))
	win32.SetTextColor(hdc, win32.RGB(colText[0], colText[1], colText[2]))
	win32.DrawText(hdc, w.text, &titleRect, win32.DT_LEFT|win32.DT_SINGLELINE|win32.DT_NOPREFIX)

	// 说明
	subRect := win32.RECT{Left: pad, Top: int32(58 * s), Right: rc.Right - pad, Bottom: int32(84 * s)}
	win32.SelectObject(hdc, win32.HGDIOBJ(w.fontBody))
	win32.SetTextColor(hdc, win32.RGB(colSubtle[0], colSubtle[1], colSubtle[2]))
	win32.DrawText(hdc, w.sub, &subRect, win32.DT_LEFT|win32.DT_SINGLELINE|win32.DT_NOPREFIX)

	// 分隔线，把「说明」和「数字」分开。窗格里留白靠这个撑住层次。
	lineY := int32(96 * s)
	line := win32.RECT{Left: pad, Top: lineY, Right: rc.Right - pad, Bottom: lineY + 1}
	lineBrush := win32.CreateSolidBrush(win32.RGB(colLine[0], colLine[1], colLine[2]))
	win32.FillRect(hdc, &line, lineBrush)
	win32.DeleteObject(win32.HGDIOBJ(lineBrush))

	// 当前设置
	metaRect := win32.RECT{Left: pad, Top: int32(106 * s), Right: rc.Right - pad, Bottom: int32(128 * s)}
	win32.SelectObject(hdc, win32.HGDIOBJ(w.fontSmall))
	win32.SetTextColor(hdc, win32.RGB(colSubtle[0], colSubtle[1], colSubtle[2]))
	win32.DrawText(hdc, w.meta, &metaRect, win32.DT_LEFT|win32.DT_SINGLELINE|win32.DT_NOPREFIX)

	// 按钮
	for _, h := range w.hits {
		switch h.id {
		case idWelcomeSettings, idWelcomeOK:
			primary := h.id == idWelcomeOK
			w.paintButton(hdc, h, primary)
		}
	}

	// 圆角边框。没有标题栏的窗口，全靠这一圈线告诉眼睛「到这里是程序」。
	w.paintFrame(hdc, rc)
}

func (w *welcomeUI) paintButton(hdc win32.HDC, h welcomeHit, primary bool) {
	r := h.rect
	hover := w.hoverID == h.id

	var fill uint32
	var textCol uint32
	switch {
	case primary:
		fill = win32.RGB(colAccent[0], colAccent[1], colAccent[2])
		if hover {
			fill = win32.RGB(colAccent[0]-0x10, colAccent[1]-0x10, colAccent[2]-0x10)
		}
		textCol = win32.RGB(0xFF, 0xFF, 0xFF)
	default:
		fill = win32.GetSysColor(win32.COLOR_BTNFACE)
		if hover {
			// 悬停时压深一点，深浅模式都能看出反馈。
			fill = win32.RGB(colLine[0], colLine[1], colLine[2])
		}
		textCol = win32.RGB(colText[0], colText[1], colText[2])
	}

	brush := win32.CreateSolidBrush(fill)
	win32.FillRect(hdc, &r, brush)
	win32.DeleteObject(win32.HGDIOBJ(brush))

	label := "知道了"
	if !primary {
		label = "打开设置"
	}
	win32.SetBkMode(hdc, win32.TRANSPARENT)
	win32.SelectObject(hdc, win32.HGDIOBJ(w.fontBtn))
	win32.SetTextColor(hdc, textCol)
	textRect := r
	win32.DrawText(hdc, label, &textRect,
		win32.DT_CENTER|win32.DT_VCENTER|win32.DT_SINGLELINE|win32.DT_NOPREFIX)
}

func (w *welcomeUI) paintFrame(hdc win32.HDC, rc win32.RECT) {
	// 用逐条细线画的方框。圆角靠系统给弹出窗自带的圆角（Win11），
	// 矩形边框在这里只负责收边，不会和圆角打架。
	edge := win32.CreateSolidBrush(win32.RGB(colLine[0], colLine[1], colLine[2]))
	defer win32.DeleteObject(win32.HGDIOBJ(edge))
	lines := []win32.RECT{
		{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: rc.Top + 1},
		{Left: rc.Left, Top: rc.Bottom - 1, Right: rc.Right, Bottom: rc.Bottom},
		{Left: rc.Left, Top: rc.Top, Right: rc.Left + 1, Bottom: rc.Bottom},
		{Left: rc.Right - 1, Top: rc.Top, Right: rc.Right, Bottom: rc.Bottom},
	}
	for i := range lines {
		win32.FillRect(hdc, &lines[i], edge)
	}
}
