//go:build windows

package winui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows/registry"

	"github.com/xulongzhe/restbreak/internal/config"
	"github.com/xulongzhe/restbreak/internal/engine"
	"github.com/xulongzhe/restbreak/internal/icon"
	"github.com/xulongzhe/restbreak/internal/sound"
	"github.com/xulongzhe/restbreak/internal/win32"
)

// 自定义消息。都发给托盘那个隐藏窗口。
const (
	wmTray        = win32.WM_APP + 1 // 托盘图标的鼠标事件
	wmAskEnd      = win32.WM_APP + 2 // 请求「提前结束休息」
	wmEndBreak    = win32.WM_APP + 3 // 确认结束休息，撤遮罩
	wmOverlayAsk  = win32.WM_APP + 4 // 点了遮罩上的状态条（托盘不可用时的兜底路径）
	wmApplyConfig = win32.WM_APP + 5 // Fyne 线程交回一份改好的配置
	wmQuitApp     = win32.WM_APP + 6 // Fyne 线程发来的「退出程序」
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

// App 是整个程序的状态。配置、引擎、遮罩这些只在后台线程上动；
// Fyne 那边要读配置就调 snapshot，要改就发消息过来。
type App struct {
	cfg       config.Config
	cfgPath   string
	logPath   string
	cfgExists bool // 启动时配置文件是否已经存在（用来判断是不是第一次运行）

	eng    *engine.Engine
	ov     *Overlay
	hook   *win32.KeyboardHook
	tray   win32.HWND
	trayCb uintptr
	nid    win32.NOTIFYICONDATAW
	icon   win32.HICON
	// iconOwned 表示托盘图标是我们自己建的（可以销毁），还是借的系统图标。
	iconOwned bool
	// taskbarCreated 是系统广播「任务栏重建了」用的消息号，见 readdTray。
	taskbarCreated uint32

	// 窗口（Fyne）在主线程，托盘/遮罩/钩子/计时在后台线程。
	fyne    *fyneUI
	welcome *welcomeUI

	// 配置的读写跨了两个线程，读的人拿快照，写的人发消息。
	cfgMu      sync.Mutex
	pendingCfg *config.Config

	countdown engine.Countdown // 锁屏前那几声「嘀」的节奏
	quitting  bool

	// ringStep 是当前托盘图标上画的进度档位（0-100）。
	// 只在档位变化时才重画图标：一秒重画一次既费资源，托盘还会闪。
	ringStep int
	ringOK   bool
	// trayIconSize 是系统托盘图标的实际像素尺寸（随 DPI 变）。32 位机器上是 16-32。
	trayIconSize int
}

// ringLog 记上次写进日志的档位；debugRing 由调试开关控制，
// 正常用的时候一个周期会刷上百行，没必要。
var (
	ringLog   = -1
	debugRing = os.Getenv("RESTBREAK_DEBUG") != ""
)

// 播放中的音频数据必须一直有引用，否则被垃圾回收后喇叭会读到野内存。
var soundKeep []byte

// Run 是程序入口，返回进程退出码。
func Run() int {
	// 主线程留给 Fyne：它要求窗口和事件循环都待在同一个线程上。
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

	// 界面库要显卡支持，远程桌面、老虚拟机里常常起不来，而且它起不来会把
	// 整个进程带走，所以起之前先探一下。
	if !probeOpenGL() {
		win32.MessageBox(0, "这台机器的显卡不支持程序需要的图形功能（OpenGL 2.1），界面无法显示。",
			"休息提醒", win32.MB_OK|win32.MB_ICONERROR|win32.MB_TOPMOST)
		return 1
	}

	a.fyne = newFyneUI(a)
	go a.runService()

	a.fyne.run()
	return 0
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
	a.cfgExists = exists
	logf("配置：%s（已存在=%v）", a.cfgPath, exists)
	return nil
}

func (a *App) runService() {
	// 托盘窗口、遮罩窗口、键盘钩子都要固定在这个线程上。
	runtime.LockOSThread()

	a.eng = engine.New(a.cfg, time.Now())
	a.ov = newOverlay(a)

	if err := a.createTray(); err != nil {
		// 托盘图标失败不退出：定时和遮罩照样能用，只是没有菜单入口。
		// 但用户会完全看不到这个程序，所以要弹个框告诉他。
		logf("托盘图标创建失败：%v", err)
		win32.MessageBox(0, "托盘图标没建出来："+err.Error()+"\n\n程序还在跑，但找不到入口。",
			"休息提醒", win32.MB_OK|win32.MB_ICONERROR|win32.MB_TOPMOST)
	}
	defer a.removeTray()

	if os.Getenv("RESTBREAK_DEBUG") != "" {
		win32.HookLog = func(reason string) { logf("拦截按键：%s", reason) }
	}
	hook, err := win32.InstallKeyboardHook()
	if err != nil {
		logf("键盘钩子安装失败（鼠标点不到下面的程序，但键盘拦不住）：%v", err)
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

	// 启动时打个招呼。这个程序的全部存在感就是通知区域里一个图标，
	// 不吭声的话用户双击完 exe 会以为没打开，然后再双击一次。
	// 冒烟模式下不弹：自动化测试要的是纯净的遮罩画面。
	if !smoke {
		a.showWelcome()
	}

	// Windows 11 默认把新图标收进 ^ 折叠区，光有欢迎窗还不够：
	// 得再单独说一次图标藏哪儿了。只提示第一次。
	if a.tray != 0 && !a.cfg.TrayHinted && !smoke {
		a.balloon("休息提醒已启动", "图标在右下角。找不到就点一下 ^ 展开，里面就是。")
		a.cfg.TrayHinted = true
		_ = config.Save(a.cfgPath, a.cfg)
	}

	if a.tray != 0 {
		win32.SetTimer(a.tray, idTimerTick, 1000)
	}

	if smoke {
		a.eng.StartBreakNow(time.Now())
		a.startBreak()
		logf("冒烟模式：已进入休息，屏幕数=%d", a.ov.Count())
	}

	var msg win32.MSG
	for win32.GetMessage(&msg, 0) {
		win32.TranslateMessage(&msg)
		win32.DispatchMessage(&msg)
	}

	if a.ov != nil {
		a.ov.Hide()
	}
	// 消息循环结束说明程序要退了。Fyne 那边也要收，主线程的 Run 才会返回。
	fyne.Do(func() { a.fyne.quit() })
}

// --- 托盘 ---

func (a *App) createTray() error {
	inst := win32.GetModuleHandle()
	a.trayCb = newWndProc(a.handleTrayMessage)
	wc := win32.WNDCLASSEXW{
		LpfnWndProc:   a.trayCb,
		HInstance:     inst,
		HIcon:         win32.LoadAppIcon(0),
		HIconSm:       win32.LoadAppIcon(win32.TrayIconSize()),
		HCursor:       win32.LoadCursor(win32.IDC_ARROW),
		LpszClassName: strPtr(trayClassName),
	}
	if win32.RegisterClassEx(&wc) == 0 {
		return fmt.Errorf("注册托盘窗口类失败")
	}
	a.taskbarCreated = win32.RegisterWindowMessage("TaskbarCreated")
	a.tray = win32.CreateWindowEx(0, trayClassName, "休息提醒", win32.WS_OVERLAPPED,
		0, 0, 0, 0, 0, 0, inst)
	if a.tray == 0 {
		return fmt.Errorf("创建托盘窗口失败")
	}
	// 按系统托盘的实际尺寸画，避免被缩放（缩放就是锯齿的来源）。
	a.trayIconSize = win32.TrayIconSize()
	a.icon, a.iconOwned = win32.MakeTrayIcon(a.trayIconSize)
	a.ringStep = -1 // -1 表示还没画过进度环，第一次刷新一定会画
	if a.icon == 0 {
		return fmt.Errorf("连系统自带图标都取不到")
	}
	a.nid = win32.NOTIFYICONDATAW{
		HWnd:             a.tray,
		UID:              1,
		UFlags:           win32.NIF_MESSAGE | win32.NIF_ICON | win32.NIF_TIP,
		UCallbackMessage: wmTray,
		HIcon:            a.icon,
	}
	a.nid.SetTooltip("休息提醒")
	if !win32.ShellNotifyIcon(win32.NIM_ADD, &a.nid) {
		return fmt.Errorf("系统拒绝了托盘图标（图标句柄 %d）", a.icon)
	}
	logf("托盘图标已加入：句柄 %d，自建=%v，按系统尺寸 %d×%d 绘制",
		a.icon, a.iconOwned, a.trayIconSize, a.trayIconSize)
	return nil
}

func (a *App) removeTray() {
	win32.ShellNotifyIcon(win32.NIM_DELETE, &a.nid)
	// 只有自己建的图标才能销毁。系统自带的那个是共用的，销毁它会影响别人。
	if a.icon != 0 && a.iconOwned {
		win32.DestroyIcon(a.icon)
	}
	a.icon = 0
	a.iconOwned = false
}

// updateTrayRing 按当前剩余时间重画托盘图标上的进度环。
//
// 两个刻意的取舍：
//   - 只有档位（百分比）变了才重画。每秒都重画会让托盘图标一直闪，而且白耗资源。
//   - 每次重画都要销毁旧图标。旧的不销毁就是每秒漏一个图标句柄，
//     一天下来会把进程的 GDI 额度用光，那时候窗口都画不出来了。
func (a *App) updateTrayRing() {
	if a.tray == 0 {
		return
	}
	remaining, state := a.ringProgress()
	step := int(remaining * 100)
	if step < 0 {
		step = 0
	}
	if step > 100 {
		step = 100
	}
	// 休息/暂停状态固定，档位相同也要跟着变色，所以把状态也编进比较里。
	key := step
	if state == icon.RingBreak {
		key = 1000
	} else if state == icon.RingPaused {
		key = 2000
	}
	if a.ringOK && key == a.ringStep {
		return
	}

	// 尺寸如果变了（换了显示器、改了缩放比例），跟着重画。
	if n := win32.TrayIconSize(); n != a.trayIconSize {
		logf("托盘图标尺寸变了：%d → %d", a.trayIconSize, n)
		a.trayIconSize = n
		a.ringOK = false // 强制重画
	}
	h := win32.MakeTrayRing(a.trayIconSize, remaining, state)
	if h == 0 {
		return // 画不出来就保持原样，别把托盘搞空
	}
	a.nid.UFlags = win32.NIF_ICON
	a.nid.HIcon = h
	if !win32.ShellNotifyIcon(win32.NIM_MODIFY, &a.nid) {
		// 换图标失败就把新建的这个扔掉，避免泄漏。
		win32.DestroyIcon(h)
		a.nid.HIcon = a.icon
		a.nid.UFlags = win32.NIF_TIP
		return
	}
	// 新的换上了，才能销毁旧的。
	if a.icon != 0 && a.iconOwned {
		win32.DestroyIcon(a.icon)
	}
	a.icon, a.iconOwned = h, true
	if debugRing && (!a.ringOK || ringLog != key) {
		logf("托盘进度环：剩余 %d%%，状态 %v", step, state)
		ringLog = key
	}
	a.ringStep, a.ringOK = key, true
	a.nid.UFlags = win32.NIF_MESSAGE | win32.NIF_ICON | win32.NIF_TIP
}

// ringProgress 算出托盘图标该显示的剩余比例和状态。
func (a *App) ringProgress() (float64, icon.RingState) {
	now := time.Now()
	if a.ov != nil && a.ov.Active() {
		return 1, icon.RingBreak
	}
	switch a.eng.Phase() {
	case engine.PhaseBreak:
		return 1, icon.RingBreak
	case engine.PhasePaused:
		return 1, icon.RingPaused
	}
	if !a.eng.InWorkWindow(now) {
		return 1, icon.RingPaused
	}
	total := config.Dur(a.cfg.WorkMinutes)
	if total <= 0 {
		return 1, icon.RingWork
	}
	rem := a.eng.Remaining(now)
	return float64(rem) / float64(total), icon.RingWork
}

// readdTray 把图标重新加回托盘。
//
// 资源管理器重启（或崩溃后自动重启）时，托盘上所有图标都会消失，而且不会自己回来。
// 这时系统会向所有顶层窗口广播一条叫 TaskbarCreated 的消息，收到就重新加一次。
// 这是托盘程序的标准做法，少了这一步，用户重启一次资源管理器就再也找不到图标了。
func (a *App) readdTray() {
	if a.tray == 0 || a.icon == 0 {
		return
	}
	a.nid.UFlags = win32.NIF_MESSAGE | win32.NIF_ICON | win32.NIF_TIP
	if win32.ShellNotifyIcon(win32.NIM_ADD, &a.nid) {
		logf("资源管理器重启后，托盘图标已重新加回")
		a.updateTooltip()
	} else {
		logf("资源管理器重启后，托盘图标没能加回去")
	}
}

func (a *App) handleTrayMessage(hwnd win32.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	if a.taskbarCreated != 0 && msg == a.taskbarCreated {
		a.readdTray()
		return 0, true
	}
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
	case wmApplyConfig:
		a.applyPendingConfig()
		return 0, true
	case wmQuitApp:
		a.quit()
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
	a.quit()
}

func (a *App) quit() {
	logf("程序退出")
	a.quitting = true
	if a.ov.Active() {
		a.ov.Hide()
	}
	if a.welcome != nil {
		a.welcome.close()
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
		a.balloon("马上要休息了", fmt.Sprintf("%s后屏幕会冻结", formatShort(config.Dur(a.cfg.PrewarnMinute))))
	case engine.EvBreakStart:
		a.startBreak()
	case engine.EvBreakEnd:
		a.endBreak()
	case engine.EvIdleReset:
		logf("计时清零（离开太久），已发提示")
		// 人离开太久，刚才攒的进度清了。必须说一声：
		// 否则他回来发现「怎么一直不提醒休息」，会以为程序坏了。
		a.balloon("计时重新开始",
			fmt.Sprintf("你超过 %s 分钟没碰键鼠，这段算休息。工作计时从 0 重新算，还差 %s。",
				config.FormatMinutes(a.cfg.IdleResetMin), formatShort(a.eng.Remaining(now))))
	case engine.EvWindowEnd:
		logf("计时清零（走出工作时段），已发提示")
		a.balloon("不在工作时段了", "计时暂停。回到工作时段后，工作计时会从 0 重新算。")
	}
	a.updateTooltip()
	a.updateTrayRing()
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

// RequestEarlyEnd 处理「提前结束休息」：直接把遮罩撤掉。
func (a *App) RequestEarlyEnd() {
	if !a.ov.Active() {
		return
	}
	logf("提前结束休息")
	a.endBreak()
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
	case !a.eng.InWorkWindow(now):
		// 不在工作时段：明确告诉用户「现在不算」，否则他会以为程序坏了。
		if next, ok := a.eng.NextWorkStart(now); ok {
			return "不在工作时段，" + formatClockTime(next) + " 开始计时"
		}
		return "不在工作时段"
	default:
		return "工作中，下次休息还有 " + formatShort(a.eng.Remaining(now))
	}
}

// formatClockTime 把时刻写成「今天 13:30」或「明天 09:00」。
func formatClockTime(t time.Time) string {
	now := time.Now()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute())
	case t.Year() == now.Year() && t.YearDay() == now.YearDay()+1:
		return fmt.Sprintf("明天 %02d:%02d", t.Hour(), t.Minute())
	default:
		return fmt.Sprintf("%d月%d日 %02d:%02d", t.Month(), t.Day(), t.Hour(), t.Minute())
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

// --- Fyne 界面这边发来的请求 ---

// openSettings 打开设置窗。窗口在 Fyne 线程上建，这里只负责把请求递过去。
func (a *App) openSettings(firstRun bool) {
	// 休息中不让改设置：不然「改一下工作时长」就成了绕过锁的捷径。
	if a.ov != nil && a.ov.Active() {
		win32.MessageBox(a.tray, "休息结束后才能改设置。\n想提前结束，按 Ctrl+Alt+U 或者点一下顶部那条状态条。",
			"休息提醒", win32.MB_OK|win32.MB_ICONINFORMATION|win32.MB_TOPMOST)
		return
	}
	fyne.Do(func() { a.fyne.showSettings(firstRun) })
}

// snapshot 给 Fyne 线程一份当前配置的副本。
func (a *App) snapshot() config.Config {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.cfg
}

// postApplyConfig 由 Fyne 线程调用：把改好的配置交给后台线程落盘并生效。
func (a *App) postApplyConfig(cfg config.Config) {
	a.cfgMu.Lock()
	a.pendingCfg = &cfg
	a.cfgMu.Unlock()
	win32.PostMessage(a.tray, wmApplyConfig, 0, 0)
}

func (a *App) applyPendingConfig() {
	a.cfgMu.Lock()
	cfg := a.pendingCfg
	a.pendingCfg = nil
	a.cfgMu.Unlock()
	if cfg == nil {
		return
	}

	if err := config.Save(a.cfgPath, *cfg); err != nil {
		msg := err.Error()
		fyne.Do(func() { a.fyne.cfgFailed(msg) })
		return
	}
	a.cfgMu.Lock()
	a.cfg = *cfg
	a.cfgMu.Unlock()

	a.eng.SetConfig(*cfg)
	a.applyAutoStart(cfg.AutoStart)
	a.updateTooltip()
	fyne.Do(func() { a.fyne.cfgApplied() })
}

// postQuit 由 Fyne 线程调用：退出的收尾（撤托盘、撤遮罩）要在后台线程做。
func (a *App) postQuit() {
	win32.PostMessage(a.tray, wmQuitApp, 0, 0)
}
