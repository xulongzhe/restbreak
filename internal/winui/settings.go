//go:build windows

package winui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/xulongzhe/restbreak/internal/auth"
	"github.com/xulongzhe/restbreak/internal/config"
	"github.com/xulongzhe/restbreak/internal/win32"
)

const (
	settingsClassName = "RestBreakSettings"
	idWorkEdit        = 401
	idBreakEdit       = 402
	idPrewarnEdit     = 403
	idIdleEdit        = 404
	idAutoCheck       = 405
	idPwdBtn          = 406
	idSaveBtn         = 407
	idCancelBtn       = 408
	idNoteLbl         = 409
)

// 复选框消息。
const (
	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1
)

var settingsClassAtom win32.ATOM

// settingsWin 是设置窗口。用系统原生控件，不引第三方界面库。
type settingsWin struct {
	app       *App
	hwnd      win32.HWND
	firstRun  bool
	edWork    win32.HWND
	edBreak   win32.HWND
	edPrewarn win32.HWND
	edIdle    win32.HWND
	cbAuto    win32.HWND
	btnPwd    win32.HWND
	lblNote   win32.HWND
	font      win32.HFONT
}

// openSettings 打开设置窗。firstRun 为真时是首次使用，必须先设密码。
func (a *App) openSettings(firstRun bool) {
	if a.settings != nil && a.settings.hwnd != 0 {
		win32.ShowWindow(a.settings.hwnd, win32.SW_SHOW)
		win32.ForceForeground(a.settings.hwnd)
		return
	}
	// 休息中不让改设置：不然「改一下工作时长」就成了绕过锁的捷径。
	if a.ov != nil && a.ov.Active() {
		win32.MessageBox(a.tray, "休息结束后才能改设置。\n如果需要提前结束，按 Ctrl+Alt+U 输入密码。",
			"休息提醒", win32.MB_OK|win32.MB_ICONINFORMATION|win32.MB_TOPMOST)
		return
	}
	s := &settingsWin{app: a, firstRun: firstRun}
	if err := s.create(); err != nil {
		win32.MessageBox(0, "打不开设置窗口："+err.Error(), "休息提醒",
			win32.MB_OK|win32.MB_ICONERROR|win32.MB_TOPMOST)
		return
	}
	a.settings = s
}

func (s *settingsWin) create() error {
	a := s.app
	if settingsClassAtom == 0 {
		wc := win32.WNDCLASSEXW{
			LpfnWndProc:   newWndProc(s.handleMessage),
			HInstance:     win32.GetModuleHandle(),
			HCursor:       win32.LoadCursor(win32.IDC_ARROW),
			HbrBackground: win32.HBRUSH(win32.COLOR_BTNFACE + 1),
			LpszClassName: strPtr(settingsClassName),
		}
		if atom := win32.RegisterClassEx(&wc); atom == 0 {
			return fmt.Errorf("注册设置窗口类失败")
		} else {
			settingsClassAtom = atom
		}
	}

	scale := uiScale()
	cw, ch := int32(440*scale), int32(400*scale)
	style := uint32(win32.WS_POPUP | win32.WS_CAPTION | win32.WS_SYSMENU | win32.WS_CLIPCHILDREN)
	exStyle := uint32(win32.WS_EX_TOPMOST | win32.WS_EX_CONTROLPARENT)
	r := win32.RECT{Right: cw, Bottom: ch}
	win32.AdjustWindowRectEx(&r, style, false, exStyle)

	title := "休息提醒 · 设置"
	if s.firstRun {
		title = "休息提醒 · 首次使用"
	}
	x, y := centerOnScreen(r.Width(), r.Height())
	s.hwnd = win32.CreateWindowEx(exStyle, settingsClassName, title, style,
		x, y, r.Width(), r.Height(), 0, 0, win32.GetModuleHandle())
	if s.hwnd == 0 {
		return fmt.Errorf("创建设置窗口失败")
	}

	inst := win32.GetModuleHandle()
	s.font = win32.CreateFont(int32(-16*scale), 400, "Microsoft YaHei")
	pad := int32(24 * scale)
	rowH := int32(30 * scale)
	gap := int32(14 * scale)
	labelW := int32(230 * scale)
	editW := int32(110 * scale)
	editX := pad + labelW + int32(16*scale)
	if editX+editW > cw-pad {
		editW = cw - pad - editX
	}
	y0 := pad

	mkLabel := func(text string, yy int32) win32.HWND {
		return win32.CreateWindowEx(0, "STATIC", text,
			win32.WS_CHILD|win32.WS_VISIBLE|win32.SS_LEFT|win32.SS_NOPREFIX,
			pad, yy, labelW, rowH, s.hwnd, 0, inst)
	}
	mkEdit := func(id int, yy int32) win32.HWND {
		return win32.CreateWindowEx(win32.WS_EX_CLIENTEDGE, "EDIT", "",
			win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.ES_AUTOHSCROLL,
			editX, yy, editW, rowH, s.hwnd, win32.HMENU(id), inst)
	}

	rows := []struct {
		label string
		id    int
		value int
	}{
		{"工作时长（分钟）", idWorkEdit, a.cfg.WorkMinutes},
		{"休息时长（分钟）", idBreakEdit, a.cfg.BreakMinutes},
		{"提前多少秒提示", idPrewarnEdit, a.cfg.PrewarnSecond},
		{"空闲多久算离开（0=关）", idIdleEdit, a.cfg.IdleResetMin},
	}
	var edits []win32.HWND
	for i, row := range rows {
		yy := y0 + int32(i)*(rowH+gap)
		mkLabel(row.label, yy)
		e := mkEdit(row.id, yy)
		win32.SetWindowText(e, strconv.Itoa(row.value))
		edits = append(edits, e)
	}
	s.edWork, s.edBreak, s.edPrewarn, s.edIdle = edits[0], edits[1], edits[2], edits[3]

	yAuto := y0 + int32(len(rows))*(rowH+gap) + int32(4*scale)
	s.cbAuto = win32.CreateWindowEx(0, "BUTTON", "开机自动启动",
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|0x00000003, // BS_AUTOCHECKBOX
		pad, yAuto, cw-2*pad, rowH, s.hwnd, win32.HMENU(idAutoCheck), inst)
	if a.cfg.AutoStart {
		win32.SendMessage(s.cbAuto, bmSetCheck, bstChecked, 0)
	}

	yPwd := yAuto + rowH + int32(10*scale)
	s.btnPwd = win32.CreateWindowEx(0, "BUTTON", s.passwordButtonText(),
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.BS_PUSHBUTTON,
		pad, yPwd, int32(150*scale), rowH, s.hwnd, win32.HMENU(idPwdBtn), inst)

	yNote := yPwd + rowH + int32(10*scale)
	s.lblNote = win32.CreateWindowEx(0, "STATIC", s.noteText(),
		win32.WS_CHILD|win32.WS_VISIBLE|win32.SS_LEFT|win32.SS_NOPREFIX,
		pad, yNote, cw-2*pad, int32(40*scale), s.hwnd, win32.HMENU(idNoteLbl), inst)

	btnW, btnH := int32(110*scale), int32(34*scale)
	btnY := ch - pad - btnH
	saveText := "保存"
	if s.firstRun {
		saveText = "开始使用"
	}
	save := win32.CreateWindowEx(0, "BUTTON", saveText,
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.BS_DEFPUSHBUTTON,
		cw-pad-btnW*2-int32(12*scale), btnY, btnW, btnH,
		s.hwnd, win32.HMENU(idSaveBtn), inst)
	cancel := win32.CreateWindowEx(0, "BUTTON", "取消",
		win32.WS_CHILD|win32.WS_VISIBLE|win32.WS_TABSTOP|win32.BS_PUSHBUTTON,
		cw-pad-btnW, btnY, btnW, btnH,
		s.hwnd, win32.HMENU(idCancelBtn), inst)

	all := append(edits, s.cbAuto, s.btnPwd, s.lblNote, save, cancel)
	for _, c := range all {
		win32.SendMessage(c, win32.WM_SETFONT, uintptr(s.font), 1)
	}
	for _, e := range edits {
		subclassEdit(e, s.save, s.close)
	}

	win32.ShowWindow(s.hwnd, win32.SW_SHOW)
	win32.ForceForeground(s.hwnd)
	win32.SetFocus(s.edWork)
	return nil
}

func (s *settingsWin) passwordButtonText() string {
	if s.app.cfg.HasPassword() {
		return "修改密码…"
	}
	return "设置密码…"
}

func (s *settingsWin) noteText() string {
	if !s.app.cfg.HasPassword() {
		return "还没设密码。没有密码，休息时就没法提前结束，所以必须先设一个。"
	}
	if s.firstRun {
		return "密码用于提前结束休息和退出程序。"
	}
	return ""
}

func (s *settingsWin) handleMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case win32.WM_COMMAND:
		switch win32.LOWORD(wparam) {
		case idSaveBtn, win32.IDOK:
			s.save()
			return 0, true
		case idCancelBtn, win32.IDCANCEL:
			s.close()
			return 0, true
		case idPwdBtn:
			s.changePassword()
			return 0, true
		}
	case win32.WM_CLOSE:
		s.close()
		return 0, true
	}
	return 0, false
}

func (s *settingsWin) close() {
	if s.firstRun && !s.app.cfg.HasPassword() {
		// 首次使用没设密码就关窗口，等于程序什么都不会做，不如直接退出。
		if win32.MessageBox(s.hwnd, "还没设置密码，程序不会开始计时。要退出吗？",
			"休息提醒", win32.MB_YESNO|win32.MB_ICONQUESTION) == win32.IDYES {
			s.app.quit()
			return
		}
		return
	}
	win32.DestroyWindow(s.hwnd)
	s.hwnd = 0
	if s.app.settings == s {
		s.app.settings = nil
	}
	if s.font != 0 {
		win32.DeleteObject(win32.HGDIOBJ(s.font))
		s.font = 0
	}
}

func (s *settingsWin) save() {
	a := s.app
	work, err := s.readInt(s.edWork, "工作时长")
	if err != nil {
		return
	}
	brk, err := s.readInt(s.edBreak, "休息时长")
	if err != nil {
		return
	}
	prewarn, err := s.readInt(s.edPrewarn, "提前提示")
	if err != nil {
		return
	}
	idle, err := s.readInt(s.edIdle, "空闲豁免")
	if err != nil {
		return
	}

	cfg := a.cfg
	cfg.WorkMinutes = work
	cfg.BreakMinutes = brk
	cfg.PrewarnSecond = prewarn
	cfg.IdleResetMin = idle
	cfg.AutoStart = win32.SendMessage(s.cbAuto, bmGetCheck, 0, 0) == bstChecked

	if err := cfg.Validate(); err != nil {
		win32.MessageBox(s.hwnd, err.Error(), "填的数字不对",
			win32.MB_OK|win32.MB_ICONWARNING)
		return
	}
	if !cfg.HasPassword() {
		win32.MessageBox(s.hwnd, "请先点「设置密码…」，没有密码就没法在休息时提前结束。",
			"还没有密码", win32.MB_OK|win32.MB_ICONWARNING)
		return
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		win32.MessageBox(s.hwnd, "保存失败："+err.Error(), "休息提醒",
			win32.MB_OK|win32.MB_ICONERROR)
		return
	}
	a.cfg = cfg
	a.eng.SetConfig(cfg)
	a.applyAutoStart(cfg.AutoStart)
	a.updateTooltip()
	s.firstRun = false
	s.close()
}

func (s *settingsWin) readInt(hwnd win32.HWND, name string) (int, error) {
	text := strings.TrimSpace(win32.GetWindowText(hwnd))
	v, err := strconv.Atoi(text)
	if err != nil {
		win32.MessageBox(s.hwnd, name+"要填数字，不能是「"+text+"」。", "填的数字不对",
			win32.MB_OK|win32.MB_ICONWARNING)
		win32.SetFocus(hwnd)
		return 0, err
	}
	return v, nil
}

func (s *settingsWin) changePassword() {
	a := s.app
	if a.cfg.HasPassword() {
		if _, ok := a.prompt("修改密码", "先输入当前的密码", true, a.verifyPassword); !ok {
			return
		}
	}
	newPw, ok := a.prompt("设置密码", "输入新密码（至少 4 位）", true,
		func(v string) (bool, string) {
			if len([]rune(v)) < auth.MinPasswordLen {
				return false, fmt.Sprintf("至少要 %d 位", auth.MinPasswordLen)
			}
			return true, ""
		})
	if !ok {
		return
	}
	confirm, ok := a.prompt("确认密码", "再输入一次新密码", true,
		func(v string) (bool, string) {
			if v != newPw {
				return false, "两次输入不一致"
			}
			return true, ""
		})
	if !ok {
		return
	}
	_ = confirm

	hash, salt, iter, err := auth.Hash(newPw)
	if err != nil {
		win32.MessageBox(s.hwnd, "密码没存下来："+err.Error(), "休息提醒",
			win32.MB_OK|win32.MB_ICONERROR)
		return
	}
	a.cfg.PasswordHash = hash
	a.cfg.PasswordSalt = salt
	a.cfg.Iterations = iter
	if err := config.Save(a.cfgPath, a.cfg); err != nil {
		win32.MessageBox(s.hwnd, "密码没存下来："+err.Error(), "休息提醒",
			win32.MB_OK|win32.MB_ICONERROR)
		return
	}
	a.limit.Reset()
	win32.SetWindowText(s.btnPwd, s.passwordButtonText())
	win32.SetWindowText(s.lblNote, s.noteText())
	win32.MessageBox(s.hwnd, "密码已保存。别忘了。", "休息提醒",
		win32.MB_OK|win32.MB_ICONINFORMATION)
}
