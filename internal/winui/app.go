//go:build windows

package winui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/xulongzhe/restbreak/internal/auth"
	"github.com/xulongzhe/restbreak/internal/config"
	"github.com/xulongzhe/restbreak/internal/engine"
	"github.com/xulongzhe/restbreak/internal/sound"
	"github.com/xulongzhe/restbreak/internal/win32"
)

// 自定义消息。都发给托盘那个隐藏窗口。
const (
	wmTray       = win32.WM_APP + 1 // 托盘图标的鼠标事件
	wmAskEnd     = win32.WM_APP + 2 // 请求「提前结束休息」（会先要密码）
	wmEndBreak   = win32.WM_APP + 3 // 确认结束休息，撤遮罩
	wmOverlayAsk = win32.WM_APP + 4 // 点了遮罩上的状态条（托盘不可用时的兜底路径）
)

const (
	idTimerTick   = 2
	idHotkeyEnd   = 1
	menuBreakNow  = 101
	menuPause     = 102
	menuSettings  = 103
	menuExit      = 104
	pauseDuration = 30 * time.Minute
)

const trayClassName = "RestBreakTray"

// App 是整个程序的状态：配置、计时器、遮罩、托盘、键盘钩子。
// 除了日志，所有操作都发生在 UI 线程（主线程）上。
type App struct {
	cfg     config.Config
	cfgPath string
	logPath string

	eng    *engine.Engine
	ov     *Overlay
	hook   *win32.KeyboardHook
	limit  auth.Limiter
	tray   win32.HWND
	trayCb uintptr
	nid    win32.NOTIFYICONDATAW
	icon   win32.HICON

	settings   *settingsWin
	promptOpen bool
	countdown  engine.Countdown // 锁屏前那几声「嘀」的节奏
	quitting   bool
}

// 播放中的音频数据必须一直有引用，否则被垃圾回收后喇叭会读到野内存。
var soundKeep []byte

// Run 是程序入口，返回进程退出码。
func Run() int {
	// 界面代码必须固定在同一个系统线程上，否则窗口和消息循环会错位。
	runtime.LockOSThread()

	win32.SetProcessDpiAwareV2()

	release, ok, err := win32.SingleInstance("RestBreak.SingleInstance")
	if err != nil {
		logf("创建互斥量失败：%v", err)
	}
	if !ok {
		win32.MessageBox(0, "休息提醒已经在运行了，请看右下角的托盘图标。", "休息提醒",
			win32.MB_OK|win32.MB_ICONINFORMATION|win32.MB_TOPMOST)
		return 0
	}
	if release != nil {
		defer release()
	}

	a := &App{cfgPath: configPath()}
	a.logPath = filepath.Join(filepath.Dir(a.cfgPath), "restbreak.log")
	initLog(a.logPath)
	defer closeLog()

	if err := a.loadConfig(); err != nil {
		win32.MessageBox(0, err.Error(), "休息提醒", win32.MB_OK|win32.MB_ICONERROR|win32.MB_TOPMOST)
		return 1
	}
	return a.run()
}

// configPath 返回配置文件位置。RESTBREAK_CFG 只给自动化测试用，
// 让测试能指到临时目录，不去碰用户真正的配置。
func configPath() string {
	if p := os.Getenv("RESTBREAK_CFG"); p != "" {
		return p
	}
	return config.DefaultPath(appDataDir())
}

func appDataDir() string {
	if d := os.Getenv("APPDATA"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return d
	}
	return "."
}

func (a *App) loadConfig() error {
	cfg, exists, err := config.Load(a.cfgPath)
	if err != nil {
		// 配置文件坏了不能让程序起不来：留个备份，用默认值继续。
		backup := a.cfgPath + ".broken"
		_ = os.Rename(a.cfgPath, backup)
		logf("配置读取失败（已备份到 %s）：%v", backup, err)
		cfg = config.Default()
		exists = false
	}
	a.cfg = cfg
	logf("配置：%s（已存在=%v）", a.cfgPath, exists)
	return nil
}

func (a *App) run() int {
	a.eng = engine.New(a.cfg, time.Now())
	a.ov = newOverlay(a)

	if err := a.createTray(); err != nil {
		// 托盘图标失败不退出：定时和遮罩照样能用，只是没有菜单入口。
		logf("托盘图标创建失败，程序继续运行：%v", err)
	}
	defer a.removeTray()

	if os.Getenv("RESTBREAK_DEBUG") != "" {
		win32.HookLog = func(reason string) { logf("拦截按键：%s", reason) }
	}
	hook, err := win32.InstallKeyboardHook()
	if err != nil {
		logf("键盘钩子安装失败（无密码时鼠标仍可用）：%v", err)
	} else {
		a.hook = hook
		defer hook.Remove()
	}

	if !win32.RegisterHotKey(a.tray, idHotkeyEnd, win32.MOD_CONTROL|win32.MOD_ALT|win32.MOD_NOREPEAT, win32.VK_U) {
		logf("Ctrl+Alt+U 热键注册失败，可能被别的程序占用了")
	}
	defer win32.UnregisterHotKey(a.tray, idHotkeyEnd)

	// RESTBREAK_SMOKE 只在自动化冒烟测试里用：启动后立刻进入休息，
	// 好让没有 Windows 机器的环境也能截图确认遮罩铺对了。
	smoke := os.Getenv("RESTBREAK_SMOKE") != ""

	a.updateTooltip()
	if !a.cfg.HasPassword() && !smoke {
		// 没密码就等于没锁，所以首次运行先把设置窗打开，逼着设一个。
		a.openSettings(true)
	}
	if a.tray != 0 {
		win32.SetTimer(a.tray, idTimerTick, 1000)
	}

	if smoke {
		if !a.cfg.HasPassword() {
			if h, salt, iters, err := auth.Hash("1234"); err == nil {
				a.cfg.PasswordHash, a.cfg.PasswordSalt, a.cfg.Iterations = h, salt, iters
			}
		}
		a.eng.StartBreakNow(time.Now())
		a.startBreak()
		logf("冒烟模式：已进入休息，屏幕数=%d", a.ov.Count())
	}

	var msg win32.MSG
	for win32.GetMessage(&msg, 0) {
		if s := a.settings; s != nil && s.hwnd != 0 && win32.IsDialogMessage(s.hwnd, &msg) {
			continue
		}
		win32.TranslateMessage(&msg)
		win32.DispatchMessage(&msg)
	}

	if a.ov != nil {
		a.ov.Hide()
	}
	return 0
}

// --- 托盘 ---

func (a *App) createTray() error {
	inst := win32.GetModuleHandle()
	a.trayCb = newWndProc(a.handleTrayMessage)
	wc := win32.WNDCLASSEXW{
		LpfnWndProc:   a.trayCb,
		HInstance:     inst,
		HCursor:       win32.LoadCursor(win32.IDC_ARROW),
		LpszClassName: strPtr(trayClassName),
	}
	if win32.RegisterClassEx(&wc) == 0 {
		return fmt.Errorf("注册托盘窗口类失败")
	}
	a.tray = win32.CreateWindowEx(0, trayClassName, "休息提醒", win32.WS_OVERLAPPED,
		0, 0, 0, 0, 0, 0, inst)
	if a.tray == 0 {
		return fmt.Errorf("创建托盘窗口失败")
	}
	a.icon = win32.MakeTrayIcon(32)
	a.nid = win32.NOTIFYICONDATAW{
		HWnd:             a.tray,
		UID:              1,
		UFlags:           win32.NIF_MESSAGE | win32.NIF_ICON | win32.NIF_TIP,
		UCallbackMessage: wmTray,
		HIcon:            a.icon,
	}
	a.nid.SetTooltip("休息提醒")
	if !win32.ShellNotifyIcon(win32.NIM_ADD, &a.nid) {
		return fmt.Errorf("系统拒绝了托盘图标")
	}
	return nil
}

func (a *App) removeTray() {
	win32.ShellNotifyIcon(win32.NIM_DELETE, &a.nid)
	if a.icon != 0 {
		win32.DestroyIcon(a.icon)
		a.icon = 0
	}
}

func (a *App) handleTrayMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case wmTray:
		switch uint32(lparam) {
		case win32.WM_RBUTTONUP, win32.WM_LBUTTONUP:
			a.showTrayMenu()
			return 0, true
		}
	case wmAskEnd:
		a.RequestEarlyEnd()
		return 0, true
	case wmEndBreak:
		a.endBreak()
		return 0, true
	case win32.WM_HOTKEY:
		a.RequestEarlyEnd()
		return 0, true
	case win32.WM_TIMER:
		if wparam == idTimerTick {
			a.tick()
			return 0, true
		}
	}
	return 0, false
}

func (a *App) showTrayMenu() {
	m := win32.CreatePopupMenu()
	if m == 0 {
		return
	}
	defer win32.DestroyMenu(m)

	win32.AppendMenu(m, win32.MF_STRING|win32.MF_GRAYED, 0, a.statusText())
	win32.AppendMenu(m, win32.MF_SEPARATOR, 0, "")

	if a.ov.Active() {
		win32.AppendMenu(m, win32.MF_STRING, menuBreakNow, "结束休息…")
	} else if a.eng.Phase() == engine.PhasePaused {
		win32.AppendMenu(m, win32.MF_STRING, menuBreakNow, "继续计时")
	} else {
		win32.AppendMenu(m, win32.MF_STRING, menuBreakNow, "立即休息")
	}

	if a.eng.Phase() == engine.PhasePaused {
		win32.AppendMenu(m, win32.MF_STRING, menuPause, "取消暂停")
	} else {
		win32.AppendMenu(m, win32.MF_STRING, menuPause, "暂停 30 分钟")
	}
	win32.AppendMenu(m, win32.MF_SEPARATOR, 0, "")
	win32.AppendMenu(m, win32.MF_STRING, menuSettings, "设置…")
	win32.AppendMenu(m, win32.MF_STRING, menuExit, "退出")

	var pt win32.POINT
	win32.GetCursorPos(&pt)
	// 这两步是托盘菜单的经典补救：不先抢前台，菜单点外面不会消失。
	win32.SetForegroundWindow(a.tray)
	id := win32.TrackPopupMenu(m, win32.TPM_RETURNCMD|win32.TPM_RIGHTBUTTON|win32.TPM_LEFTALIGN,
		pt.X, pt.Y, a.tray)
	win32.PostMessage(a.tray, win32.WM_NULL, 0, 0)

	switch id {
	case menuBreakNow:
		a.menuBreakOrResume()
	case menuPause:
		a.menuPauseOrResume()
	case menuSettings:
		a.openSettings(false)
	case menuExit:
		a.menuExit()
	}
}

func (a *App) menuBreakOrResume() {
	switch {
	case a.ov.Active():
		a.RequestEarlyEnd()
	case a.eng.Phase() == engine.PhasePaused:
		a.eng.Resume(time.Now())
		a.updateTooltip()
	default:
		a.eng.StartBreakNow(time.Now())
		a.startBreak()
	}
}

func (a *App) menuPauseOrResume() {
	if a.eng.Phase() == engine.PhasePaused {
		a.eng.Resume(time.Now())
	} else {
		// 暂停期间如果正盖着遮罩，先撤掉，否则「暂停」看着像卡死。
		if a.ov.Active() {
			a.ov.Hide()
		}
		a.eng.Pause(time.Now(), pauseDuration)
	}
	a.countdown.Reset()
	a.updateTooltip()
}

func (a *App) menuExit() {
	if a.cfg.HasPassword() {
		if _, ok := a.prompt("退出休息提醒", "退出前请输入密码", true, a.verifyPassword); !ok {
			return
		}
	}
	a.quit()
}

func (a *App) quit() {
	logf("程序退出")
	a.quitting = true
	if a.ov.Active() {
		a.ov.Hide()
	}
	a.removeTray()
	win32.PostQuitMessage(0)
}

// --- 每秒一拍 ---

func (a *App) tick() {
	if a.quitting {
		return
	}
	now := time.Now()

	// 没设密码时完全不锁屏：否则用户会被自己锁在外面，还没法提前结束。
	if !a.cfg.HasPassword() {
		a.updateTooltip()
		return
	}

	ev := a.eng.Tick(now, a.idle())

	// 锁屏前的倒计时提示音：最后 5 秒每秒一声，最后一秒换个更高的音。
	if a.eng.Phase() == engine.PhaseWork && !a.ov.Active() {
		if sec, ok := a.countdown.Next(a.eng.Remaining(now)); ok {
			a.playSound(sound.Countdown(sec))
		}
	} else {
		a.countdown.Reset()
	}

	switch ev {
	case engine.EvPrewarn:
		a.balloon("马上要休息了", fmt.Sprintf("%d 秒后屏幕会冻结", a.cfg.PrewarnSecond))
	case engine.EvBreakStart:
		a.startBreak()
	case engine.EvBreakEnd:
		a.endBreak()
	}
	a.updateTooltip()
}

func (a *App) startBreak() {
	a.countdown.Reset()
	if err := a.ov.Show(); err != nil {
		logf("遮罩没铺好：%v", err)
	}
	a.updateTooltip()
}

func (a *App) endBreak() {
	if a.ov.Active() {
		// 先响一声，再撤遮罩：让人知道界面是自己回来的，不是程序崩了。
		a.playSound(sound.Unlock())
		a.ov.Hide()
	}
	if a.eng.Phase() == engine.PhaseBreak {
		a.eng.EndBreakNow(time.Now())
	}
	a.countdown.Reset()
	a.updateTooltip()
}

// requestEndViaMessage 用消息而不是直接调用去发起「提前结束」，
// 避免在遮罩自己的消息处理里把遮罩窗口销毁掉。
func (a *App) requestEndViaMessage() {
	if a.tray != 0 {
		win32.PostMessage(a.tray, wmAskEnd, 0, 0)
		return
	}
	if hw := a.ov.PrimaryHwnd(); hw != 0 {
		win32.PostMessage(hw, wmOverlayAsk, 0, 0)
	}
}

// RequestEarlyEnd 处理「提前结束休息」：先在遮罩之上弹密码框，验过才撤。
func (a *App) RequestEarlyEnd() {
	if !a.ov.Active() || a.promptOpen {
		return
	}
	if !a.cfg.HasPassword() {
		a.endBreak()
		return
	}
	_, ok := a.prompt("提前结束休息", "请输入密码，然后继续工作", true, a.verifyPassword)
	logf("提前结束：密码校验%v", ok)
	if ok {
		a.endBreak()
	}
}

// verifyPassword 是密码校验的统一入口，所有要密码的动作都走它，
// 这样试错退避的计数是共享的（否则换个入口就能绕过退避）。
func (a *App) verifyPassword(pw string) (bool, string) {
	if d := a.limit.Waited(time.Now()); d > 0 {
		return false, fmt.Sprintf("先等 %d 秒再试", int(d.Seconds()+0.5))
	}
	if auth.Verify(pw, a.cfg.PasswordHash, a.cfg.PasswordSalt, a.cfg.Iterations) {
		a.limit.Reset()
		return true, ""
	}
	wait := a.limit.RecordFailure(time.Now())
	if wait > 0 {
		return false, fmt.Sprintf("密码不对，等 %d 秒再试", int(wait.Seconds()+0.5))
	}
	return false, "密码不对"
}

// --- 杂项 ---

func (a *App) playSound(data []byte) {
	soundKeep = data
	win32.PlaySoundMemory(data)
}

// idle 返回用户连续多久没碰键鼠。
func (a *App) idle() engine.Idle {
	dwTime, ok := win32.GetLastInputInfo()
	if !ok {
		return 0
	}
	now := uint32(win32.GetTickCount64())
	return engine.Idle(time.Duration(now-dwTime) * time.Millisecond)
}

func (a *App) statusText() string {
	now := time.Now()
	switch {
	case a.ov.Active():
		return "休息中，还剩 " + formatShort(a.eng.Remaining(now))
	case a.eng.Phase() == engine.PhasePaused:
		return "已暂停，还剩 " + formatShort(a.eng.Remaining(now))
	default:
		return "工作中，下次休息还有 " + formatShort(a.eng.Remaining(now))
	}
}

func formatShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	if sec >= 60 {
		return fmt.Sprintf("%d 分 %d 秒", sec/60, sec%60)
	}
	return fmt.Sprintf("%d 秒", sec)
}

func (a *App) updateTooltip() {
	if a.tray == 0 {
		return
	}
	text := "休息提醒 · " + a.statusText()
	a.nid.UFlags = win32.NIF_TIP
	a.nid.SetTooltip(text)
	win32.ShellNotifyIcon(win32.NIM_MODIFY, &a.nid)
}

func (a *App) balloon(title, text string) {
	if a.tray == 0 {
		return
	}
	a.nid.UFlags = win32.NIF_INFO
	a.nid.DwInfoFlags = win32.NIIF_INFO
	a.nid.SetBalloon(title, text)
	win32.ShellNotifyIcon(win32.NIM_MODIFY, &a.nid)
	a.nid.UFlags = win32.NIF_TIP
}

func (a *App) applyAutoStart(on bool) {
	const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		logf("打开自启注册表项失败：%v", err)
		return
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("RestBreak"); err != nil && err != registry.ErrNotExist {
			logf("删除自启项失败：%v", err)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		logf("取不到自己的路径，自启设置跳过：%v", err)
		return
	}
	if err := k.SetStringValue("RestBreak", `"`+exe+`"`); err != nil {
		logf("写入自启项失败：%v", err)
	}
}
