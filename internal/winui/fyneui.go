//go:build windows

package winui

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/xulongzhe/restbreak/internal/config"
	"github.com/xulongzhe/restbreak/internal/icon"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// fyneUI 是所有看得见的窗口：设置窗和提示框。
//
// 它跑在主线程上（Fyne 要求），托盘、遮罩、键盘钩子、计时跑在另一个线程上。
// 两边来往只有两条路：
//   - 后台线程要动界面：fyne.Do(...)
//   - 界面要动后台状态：PostMessage 到托盘窗口，后台线程收到再处理
//
// 这样引擎和配置始终只被后台线程改，不用到处加锁。
type fyneUI struct {
	app      *App
	fa       fyne.App
	keep     fyne.Window // 不显示的窗口，用来撑住 Fyne 的事件循环
	settings *settingsUI
}

func newFyneUI(a *App) *fyneUI {
	fa := app.NewWithID("com.xulongzhe.restbreak")
	// 窗口左上角、任务栏上那个小图标用这张。
	//
	// 这里必须给小图，不能给 256 的大图：界面库是原样把图交给系统的，
	// 不挑尺寸也不预先缩小。给 256 的话，标题栏那个十几像素的位置
	// 只能由系统硬缩十几倍，细节全丢，看上去糊成一团。
	// 32 是标题栏图标在常见缩放下的上限，交这个尺寸系统不用再缩。
	// 不设的话窗口会显示界面库自己的 logo，和 exe 上那个对不上。
	fa.SetIcon(fyne.NewStaticResource("app.png", icon.PNG(32)))
	u := &fyneUI{app: a, fa: fa}
	// Fyne 在最后一个窗口关掉时就会退出。这个程序的窗口都是按需开、
	// 用完就关，所以留一个永远不显示的窗口把事件循环撑住。
	u.keep = fa.NewWindow("")
	u.keep.Resize(fyne.NewSize(1, 1))
	return u
}

func (u *fyneUI) run() { u.fa.Run() }

func (u *fyneUI) quit() { u.fa.Quit() }

// parent 返回弹提示框时挂在哪个窗口上。
func (u *fyneUI) parent() fyne.Window {
	if u.settings != nil {
		return u.settings.win
	}
	return u.keep
}

func (u *fyneUI) showError(msg string) {
	dialog.ShowError(fmt.Errorf("%s", msg), u.parent())
}

// --- 设置窗 ---

type settingsUI struct {
	u        *fyneUI
	win      fyne.Window
	firstRun bool

	work, brk, prewarn, idle *widget.Entry
	windows                  *widget.Entry
	auto                     *widget.Check
	errLbl                   *widget.Label
}

func (u *fyneUI) showSettings(firstRun bool) {
	if s := u.settings; s != nil {
		s.win.RequestFocus()
		return
	}

	a := u.app
	cfg := a.snapshot()

	s := &settingsUI{u: u, firstRun: firstRun}
	title := "休息提醒 · 设置"
	if firstRun {
		title = "休息提醒 · 首次使用"
	}
	s.win = u.fa.NewWindow(title)

	// 四个时长都按分钟填，允许小数（0.5 就是半分钟）。
	mkEntry := func(v float64) *widget.Entry {
		e := widget.NewEntry()
		e.SetText(config.FormatMinutes(v))
		return e
	}
	s.windows = widget.NewEntry()
	s.windows.SetText(config.FormatWorkWindows(cfg.WorkWindows))
	s.windows.SetPlaceHolder("留空表示全天都算，比如 09:00-12:00, 13:30-18:00")

	s.work = mkEntry(cfg.WorkMinutes)
	s.brk = mkEntry(cfg.BreakMinutes)
	s.prewarn = mkEntry(cfg.PrewarnMinute)
	s.idle = mkEntry(cfg.IdleResetMin)

	s.auto = widget.NewCheck("开机自动启动", nil)
	s.auto.SetChecked(cfg.AutoStart)

	s.errLbl = widget.NewLabel("")
	s.errLbl.Wrapping = fyne.TextWrapWord
	s.errLbl.Importance = widget.DangerImportance

	// 标签只留最短的说法，详细的解释放在输入框下面一行，用淡一点的颜色。
	rows := []struct {
		label string
		input fyne.CanvasObject
		help  string // 输入框下面那行说明
	}{
		{"工作时长", s.work,
			"连续工作多久算一轮，到点就提醒你休息。单位是分钟，可填 0.1 到 600；要半分钟就写 0.5。"},
		{"休息时长", s.brk,
			"每轮休息要持续多久。这段时间屏幕会锁住，结束前不能改设置。单位是分钟，可填 0.1 到 120；要半分钟就写 0.5。"},
		{"提前提示", s.prewarn,
			"休息开始前多久先响一声，让你把手上的事收个尾。单位是分钟，可填 0 到 5，比如 0.5 就是提前半分钟，填 0 就是不提前提示。"},
		{"空闲算离开", s.idle,
			"多久没碰键鼠就当你在忙别的，计时重新开始。单位是分钟，可填小数，填 0 表示关掉这个功能。"},
		{"工作时段", s.windows,
			"只在指定的时间段里计时，其余时间不打扰你。写法像 09:00-12:00，多段用逗号隔开。"},
	}

	// 左栏这一列定个宽度，各行的输入框才对齐在同一条竖线上。
	const labelColWidth float32 = 110

	lines := make([]fyne.CanvasObject, 0, len(rows))
	for _, row := range rows {
		// 每行都要新做一块占位，同一个控件不能同时出现在好几个地方。
		ruler := canvas.NewRectangle(color.Transparent)
		ruler.SetMinSize(fyne.NewSize(labelColWidth, 0))
		head := container.NewStack(ruler, widget.NewLabel(row.label))

		hint := widget.NewLabel(row.help)
		hint.Wrapping = fyne.TextWrapWord
		// 用正常文字色而不是「淡色」：淡色在浅色主题下是接近纯白的灰，
		// 白底上几乎看不见。主次靠位置区分——它在输入框下面，一看就是解释。
		hint.Importance = widget.MediumImportance
		// 和输入框左边对齐：留出标签那一栏的宽度。
		gap := canvas.NewRectangle(color.Transparent)
		gap.SetMinSize(fyne.NewSize(labelColWidth, 0))
		hintLine := container.NewBorder(nil, nil, gap, nil, hint)

		lines = append(lines, container.NewVBox(
			container.NewBorder(nil, nil, head, nil, row.input),
			hintLine,
		))
	}

	saveText := "保存"
	if firstRun {
		saveText = "开始使用"
	}
	saveBtn := widget.NewButton(saveText, s.save)
	saveBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("取消", func() { s.win.Close() })

	s.win.SetContent(container.NewVBox(
		container.NewVBox(lines...),
		s.auto,
		s.errLbl,
		widget.NewSeparator(),
		container.NewHBox(cancelBtn, saveBtn),
	))
	s.win.Resize(fyne.NewSize(560, 460))
	s.win.CenterOnScreen()
	s.win.SetOnClosed(func() {
		if u.settings == s {
			u.settings = nil
		}
	})

	u.settings = s
	s.win.Show()
}

// save 在 Fyne 线程上做校验，真正的落盘和应用交给后台线程。
func (s *settingsUI) save() {
	s.errLbl.SetText("")

	read := func(e *widget.Entry, name string) (float64, bool) {
		text := strings.TrimSpace(e.Text)
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			s.errLbl.SetText(name + "要填数字，可以是小数（比如 0.5），不能是「" + text + "」。")
			return 0, false
		}
		return v, true
	}
	work, ok := read(s.work, "工作时长")
	if !ok {
		return
	}
	brk, ok := read(s.brk, "休息时长")
	if !ok {
		return
	}
	prewarn, ok := read(s.prewarn, "提前提示")
	if !ok {
		return
	}
	idle, ok := read(s.idle, "空闲算离开")
	if !ok {
		return
	}

	// 工作时段留空表示不限时段。
	windows, err := config.ParseWorkWindows(s.windows.Text)
	if err != nil {
		s.errLbl.SetText(err.Error())
		return
	}

	cfg := s.u.app.snapshot()
	cfg.WorkWindows = windows
	cfg.WorkMinutes = work
	cfg.BreakMinutes = brk
	cfg.PrewarnMinute = prewarn
	cfg.IdleResetMin = idle
	cfg.AutoStart = s.auto.Checked

	if err := cfg.Validate(); err != nil {
		s.errLbl.SetText(err.Error())
		return
	}
	s.u.app.postApplyConfig(cfg)
}

// cfgApplied 由后台线程在保存成功后调用（已经切到 Fyne 线程）。
func (u *fyneUI) cfgApplied() {
	if u.settings != nil {
		u.settings.win.Close()
	}
}

func (u *fyneUI) cfgFailed(msg string) {
	if u.settings != nil {
		u.settings.errLbl.SetText("保存失败：" + msg)
		return
	}
	u.showError("保存失败：" + msg)
}
