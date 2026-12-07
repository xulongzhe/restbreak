//go:build windows

package winui

import (
	"fmt"

	"github.com/xulongzhe/restbreak/internal/win32"
)

const (
	promptClassName = "RestBreakPrompt"
	idPromptEdit    = 301
	idPromptOK      = 302
	idPromptCancel  = 303
	idPromptErr     = 304
	idPromptMsg     = 305
)

var promptClassAtom win32.ATOM

// promptWin 是一个小小的模态输入框：用来输密码、确认密码。
// 它比遮罩窗口更新，所以会显示在遮罩之上。
type promptWin struct {
	app      *App
	hwnd     win32.HWND
	edit     win32.HWND
	lblErr   win32.HWND
	font     win32.HFONT
	validate func(string) (bool, string)
	done     bool
	ok       bool
	value    string
}

// prompt 弹出输入框并等用户处理完，返回值是输入内容和是否确认。
// 它内部跑一个嵌套的消息循环，所以调用它的地方看起来就像在等一个普通函数返回。
func (a *App) prompt(title, message string, password bool, validate func(string) (bool, string)) (string, bool) {
	p := &promptWin{app: a, validate: validate}
	if err := p.create(title, message, password); err != nil {
		logf("弹不出输入框：%v", err)
		return "", false
	}
	a.promptOpen = true
	defer func() { a.promptOpen = false }()

	// 有输入框时先把设置窗禁用，避免两个窗口同时被操作。
	if s := a.settings; s != nil && s.hwnd != 0 {
		win32.EnableWindow(s.hwnd, false)
		defer win32.EnableWindow(s.hwnd, true)
	}

	var msg win32.MSG
	for !p.done {
		if !win32.GetMessage(&msg, 0) {
			// 收到退出消息：交还给外层循环，别把消息吞掉。
			win32.PostQuitMessage(int32(msg.WParam))
			break
		}
		if win32.IsDialogMessage(p.hwnd, &msg) {
			continue
		}
		win32.TranslateMessage(&msg)
		win32.DispatchMessage(&msg)
	}
	win32.DestroyWindow(p.hwnd)
	return p.value, p.ok
}

func (p *promptWin) create(title, message string, password bool) error {
	if promptClassAtom == 0 {
		wc := win32.WNDCLASSEXW{
			LpfnWndProc:   newWndProc(p.handleMessage),
			HInstance:     win32.GetModuleHandle(),
			HCursor:       win32.LoadCursor(win32.IDC_ARROW),
			HbrBackground: win32.HBRUSH(win32.COLOR_BTNFACE + 1),
			LpszClassName: strPtr(promptClassName),
		}
		if atom := win32.RegisterClassEx(&wc); atom == 0 {
			return fmt.Errorf("注册输入框窗口类失败")
		} else {
			promptClassAtom = atom
		}
	}

	scale := uiScale()
	cw, ch := int32(440*scale), int32(210*scale)
	w, h := cw, ch
	style := uint32(win32.WS_POPUP | win32.WS_CAPTION | win32.WS_SYSMENU | win32.WS_CLIPCHILDREN)
	exStyle := uint32(win32.WS_EX_TOPMOST | win32.WS_EX_DLGMODALFRAME | win32.WS_EX_CONTROLPARENT)
	r := win32.RECT{Right: cw, Bottom: ch}
	win32.AdjustWindowRectEx(&r, style, false, exStyle)
	w, h = r.Width(), r.Height()

	x, y := centerOnScreen(w, h)
	p.hwnd = win32.CreateWindowEx(exStyle, promptClassName, title, style,
		x, y, w, h, 0, 0, win32.GetModuleHandle())
	if p.hwnd == 0 {
		return fmt.Errorf("创建输入框失败")
	}

	inst := win32.GetModuleHandle()
	p.font = win32.CreateFont(int32(-16*scale), 400, "Microsoft YaHei")
	lbl := win32.CreateWindowEx(0, "STATIC", message,
		win32.WS_CHILD|win32.WS_VISIBLE|win32.SS_LEFT|win32.SS_NOPREFIX,
		int32(24*scale), int32(22*scale), cw-int32(48*scale), int32(26*scale),
		p.hwnd, win32.HMENU(idPromptMsg), inst)
	editStyle := uint32(win32.WS_CHILD | win32.WS_VISIBLE | win32.WS_TABSTOP | win32.ES_AUTOHSCROLL | win32.WS_BORDER)
	if password {
		editStyle |= win32.ES_PASSWORD
	}
	p.edit = win32.CreateWindowEx(win32.WS_EX_CLIENTEDGE, "EDIT", "",
		editStyle,
		int32(24*scale), int32(58*scale), cw-int32(48*scale), int32(30*scale),
		p.hwnd, win32.HMENU(idPromptEdit), inst)
	p.lblErr = win32.CreateWindowEx(0, "STATIC", "",
		win32.WS_CHILD|win32.WS_VISIBLE|win32.SS_LEFT|win32.SS_NOPREFIX,
		int32(24*scale), int32(96*scale), cw-int32(48*scale), int32(24*scale),
		p.hwnd, win32.HMENU(idPromptErr), inst)

	btnW, btnH := int32(110*scale), int32(34*scale)
	btnY := ch - int32(24*scale) - btnH
	ok := win32.CreateWindowEx(0, "BUTTON", "确定",
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.BS_DEFPUSHBUTTON,
		cw-int32(24*scale)-btnW*2-int32(12*scale), btnY, btnW, btnH,
		p.hwnd, win32.HMENU(idPromptOK), inst)
	cancel := win32.CreateWindowEx(0, "BUTTON", "取消",
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.BS_PUSHBUTTON,
		cw-int32(24*scale)-btnW, btnY, btnW, btnH,
		p.hwnd, win32.HMENU(idPromptCancel), inst)

	for _, c := range []win32.HWND{lbl, p.edit, p.lblErr, ok, cancel} {
		win32.SendMessage(c, win32.WM_SETFONT, uintptr(p.font), 1)
	}
	subclassEdit(p.edit, p.submit, p.cancel)

	win32.ShowWindow(p.hwnd, win32.SW_SHOW)
	win32.ForceForeground(p.hwnd)
	win32.SetFocus(p.edit)
	return nil
}

func (p *promptWin) handleMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case win32.WM_COMMAND:
		switch win32.LOWORD(wparam) {
		case idPromptOK, win32.IDOK:
			p.submit()
			return 0, true
		case idPromptCancel, win32.IDCANCEL:
			p.cancel()
			return 0, true
		}
	case win32.WM_CLOSE:
		p.cancel()
		return 0, true
	case win32.WM_CTLCOLORSTATIC:
		// 错误提示用红色，并且不要自己的底色（露出父窗口的背景）。
		if win32.HWND(lparam) == p.lblErr {
			win32.SetTextColor(win32.HDC(wparam), win32.RGB(200, 40, 40))
			win32.SetBkMode(win32.HDC(wparam), win32.TRANSPARENT)
			return uintptr(win32.GetStockObject(win32.NULL_BRUSH)), true
		}
	}
	return 0, false
}

func (p *promptWin) submit() {
	value := win32.GetWindowText(p.edit)
	if p.validate != nil {
		if ok, msg := p.validate(value); !ok {
			win32.SetWindowText(p.lblErr, msg)
			win32.SetWindowText(p.edit, "")
			win32.SetFocus(p.edit)
			return
		}
	}
	p.value = value
	p.ok = true
	p.done = true
}

func (p *promptWin) cancel() {
	p.ok = false
	p.done = true
}
