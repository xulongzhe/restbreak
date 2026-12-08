package engine

import (
	"testing"
	"time"

	"github.com/xulongzhe/restbreak/internal/config"
)

// 参数单位都是分钟，可以是小数。
func testConfig(work, brk, prewarn, idle float64) config.Config {
	c := config.Default()
	c.WorkMinutes = work
	c.BreakMinutes = brk
	c.PrewarnMinute = prewarn
	c.IdleResetMin = idle
	return c
}

// withWindows 给配置加上工作时段，写法如 "09:00-12:00"。
func withWindows(c config.Config, spec string) config.Config {
	w, err := config.ParseWorkWindows(spec)
	if err != nil {
		panic(err)
	}
	c.WorkWindows = w
	return c
}

func at(minutes float64) time.Time {
	return time.Unix(1_700_000_000, 0).Add(time.Duration(minutes * float64(time.Minute)))
}

// clock 构造某天某个时刻（本地时区），工作时段判断要用它。
func clock(hour, minute int) time.Time {
	return time.Date(2026, 3, 2, hour, minute, 0, 0, time.Local)
}

// advance 从 from 开始按 step 一步步推进到 to，收集期间出现的所有事件。
//
// 必须小步推进：每拍最多只认 maxGap 的间隔，直接跳到一小时后什么都不会发生。
// 这也正好模拟真实情况 —— 计时器本来就是一秒叫一次。
func advance(e *Engine, from, to time.Time, step time.Duration, idle Idle) []Event {
	var evs []Event
	for t := from.Add(step); !t.After(to); t = t.Add(step) {
		if ev := e.Tick(t, idle); ev != EvNone {
			evs = append(evs, ev)
		}
	}
	return evs
}

func TestWorkToBreakToWork(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	if e.Phase() != PhaseWork {
		t.Fatalf("初始应该是工作阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(0)); got != 45*time.Minute {
		t.Fatalf("初始剩余应该是 45 分钟，实际 %v", got)
	}

	evs := advance(e, at(0), at(45), time.Minute, 0)
	if len(evs) != 1 || evs[0] != EvBreakStart {
		t.Fatalf("45 分钟里应该只发生一次「开始休息」，实际 %v", evs)
	}
	if e.Phase() != PhaseBreak {
		t.Fatalf("应该处于休息阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(46)); got != 4*time.Minute {
		t.Fatalf("休息一分钟后应该还剩 4 分钟，实际 %v", got)
	}

	// 休息期间反复 Tick 不重复触发。
	evs = advance(e, at(46), at(49), time.Minute, 0)
	if len(evs) != 0 {
		t.Fatalf("休息期间不该再触发事件，实际 %v", evs)
	}

	// 休息到点结束。
	evs = advance(e, at(49), at(50), time.Minute, 0)
	if len(evs) != 1 || evs[0] != EvBreakEnd {
		t.Fatalf("休息到点应该结束一次，实际 %v", evs)
	}
	if e.Phase() != PhaseWork {
		t.Fatalf("应该回到工作阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(50)); got != 45*time.Minute {
		t.Fatalf("新一轮应该是完整的 45 分钟，实际 %v", got)
	}
}

func TestPrewarnFiresOnceThenBreak(t *testing.T) {
	e := New(testConfig(45, 5, 0.5, 0), at(0))
	evs := advance(e, at(0), at(45), time.Second, 0)

	// 应该正好两个事件：先预告，再开始休息。
	if len(evs) != 2 {
		t.Fatalf("应该只有「预告」和「开始休息」两个事件，实际 %v", evs)
	}
	if evs[0] != EvPrewarn {
		t.Fatalf("第一个事件应该是预告，实际 %v", evs[0])
	}
	if evs[1] != EvBreakStart {
		t.Fatalf("第二个事件应该是开始休息，实际 %v", evs[1])
	}
}

func TestFractionalMinutes(t *testing.T) {
	// 工作时长 0.5 分钟 = 30 秒，休息 0.2 分钟 = 12 秒，提前 0.1 分钟 = 6 秒。
	e := New(testConfig(0.5, 0.2, 0.1, 0.5), at(0))
	if got := e.Remaining(at(0)); got != 30*time.Second {
		t.Fatalf("0.5 分钟工作时长应该剩 30 秒，实际 %v", got)
	}

	evs := advance(e, at(0), at(0.5), time.Second, 0)
	if len(evs) != 2 || evs[0] != EvPrewarn || evs[1] != EvBreakStart {
		t.Fatalf("30 秒里应该先预告再休息，实际 %v", evs)
	}
	if got := e.Remaining(at(0.5)); got != 12*time.Second {
		t.Fatalf("0.2 分钟休息应该剩 12 秒，实际 %v", got)
	}

	// 空闲豁免 0.5 分钟：离开 30 秒以上就清零。
	advance(e, at(0.5), at(1), time.Second, 0)
	advance(e, at(1), at(1.5), time.Second, Idle(30*time.Second))
	if got := e.Remaining(at(1.5)); got != 30*time.Second {
		t.Fatalf("空闲超过 0.5 分钟后应该重新计满 30 秒，实际 %v", got)
	}
}

func TestPrewarnDisabled(t *testing.T) {
	cfg := testConfig(45, 5, 0.5, 0)
	cfg.PrewarnOn = false
	e := New(cfg, at(0))
	evs := advance(e, at(0), at(45), time.Second, 0)
	if len(evs) != 1 || evs[0] != EvBreakStart {
		t.Fatalf("关掉预告后只该有「开始休息」，实际 %v", evs)
	}
}

func TestLongSuspendDoesNotCountAsWork(t *testing.T) {
	// 电脑休眠一整晚再唤醒：这段间隔不该被算成工作，醒了也不该立刻锁屏。
	e := New(testConfig(45, 5, 0.5, 0), at(0))
	if ev := e.Tick(at(600), 0); ev != EvNone {
		t.Fatalf("挂起十小时醒来不该立刻休息，实际 %v", ev)
	}
	// 最多只认 maxGap 那么长，所以还剩将近完整的 45 分钟。
	if got := e.Remaining(at(600)); got != 45*time.Minute-maxGap {
		t.Fatalf("挂起后应该只少记 %v，实际剩余 %v", maxGap, got)
	}
}

func TestClockGoingBackwardsIsIgnored(t *testing.T) {
	// 手动改系统时间、或对时把钟往回拨：不该变成负数或瞬间到点。
	e := New(testConfig(45, 5, 0, 0), at(10))
	e.Tick(at(30), 0)
	before := e.Accrued()
	if ev := e.Tick(at(5), 0); ev != EvNone {
		t.Fatalf("时间往回跳不该触发事件，实际 %v", ev)
	}
	if e.Accrued() != before {
		t.Fatalf("时间往回跳不该改变已累计的时长，之前 %v 之后 %v", before, e.Accrued())
	}
}

func TestIdleResetsWorkTimer(t *testing.T) {
	e := New(testConfig(45, 5, 0, 5), at(0))
	// 先正常干 20 分钟。
	advance(e, at(0), at(20), time.Minute, 0)
	if got := e.Remaining(at(20)); got != 25*time.Minute {
		t.Fatalf("干 20 分钟后应该还剩 25 分钟，实际 %v", got)
	}

	// 然后离开 5 分钟：这段不算工作，回来时重新开始。
	advance(e, at(20), at(30), time.Minute, Idle(5*time.Minute))
	if got := e.Remaining(at(30)); got != 45*time.Minute {
		t.Fatalf("空闲超过阈值后应该重新计满 45 分钟，实际 %v", got)
	}

	// 差一点点的空闲不算数。
	advance(e, at(30), at(31), time.Minute, Idle(4*time.Minute))
	if got := e.Remaining(at(31)); got != 44*time.Minute {
		t.Fatalf("4 分钟空闲不该重置，计满 45 分钟后应该剩 44 分钟，实际 %v", got)
	}
}

func TestIdleResetDisabled(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	advance(e, at(0), at(44), time.Minute, Idle(30*time.Minute))
	if got := e.Remaining(at(44)); got != time.Minute {
		t.Fatalf("关掉空闲豁免后应该照常计时，剩 1 分钟，实际 %v", got)
	}
}

func TestPauseHoldsTimerAndResumes(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	advance(e, at(0), at(10), time.Minute, 0)

	e.Pause(at(10), 50*time.Minute) // 暂停到第 60 分钟
	if e.Phase() != PhasePaused {
		t.Fatalf("应该进入暂停，实际 %v", e.Phase())
	}
	// 暂停期内不该锁屏，也不该继续累计。
	if ev := e.Tick(at(47), 0); ev != EvNone {
		t.Fatalf("暂停期间不该锁屏，实际 %v", ev)
	}
	if e.Phase() != PhasePaused {
		t.Fatalf("暂停还没到期，应该继续保持暂停，实际 %v", e.Phase())
	}

	e.Tick(at(60), 0) // 到点自动恢复
	if e.Phase() != PhaseWork {
		t.Fatalf("暂停到期应该回到工作阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(60)); got != 45*time.Minute {
		t.Fatalf("恢复后应该重新计满 45 分钟，实际 %v", got)
	}
}

func TestStartBreakNowAndFinishEarly(t *testing.T) {
	e := New(testConfig(45, 5, 0.5, 0), at(0))
	e.StartBreakNow(at(3))
	if e.Phase() != PhaseBreak {
		t.Fatalf("应该立刻进入休息，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(3)); got != 5*time.Minute {
		t.Fatalf("休息时长应该是 5 分钟，实际 %v", got)
	}
	e.EndBreakNow(at(4))
	if e.Phase() != PhaseWork {
		t.Fatalf("提前结束后应该回到工作，实际 %v", e.Phase())
	}
	// 提前结束之后，预告要重新计。
	evs := advance(e, at(4), at(49), time.Second, 0)
	if len(evs) != 2 || evs[0] != EvPrewarn {
		t.Fatalf("新一轮应该重新预告再休息，实际 %v", evs)
	}
}

func TestSetConfigKeepsAccruedTime(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	advance(e, at(0), at(20), time.Minute, 0)
	// 干了 20 分钟后把工作时长改成 30 分钟，应该还剩 10 分钟，而不是重新数 30 分钟。
	e.SetConfig(testConfig(30, 5, 0, 0))
	if got := e.Remaining(at(20)); got != 10*time.Minute {
		t.Fatalf("改设置后应该保留已累计的时间，实际剩余 %v", got)
	}
	// 改短到比已累计的还少，应该立刻到期而不是显示负数。
	e.SetConfig(testConfig(10, 5, 0, 0))
	if got := e.Remaining(at(20)); got != 0 {
		t.Fatalf("剩余时间不该是负数，实际 %v", got)
	}
	if ev := e.Tick(at(20), 0); ev != EvBreakStart {
		t.Fatalf("超时后应该立刻开始休息，实际 %v", ev)
	}
}

// --- 工作时段 ---

func TestOutsideWindowDoesNotAccrue(t *testing.T) {
	// 工作时段 09:00-12:00，下午一点到两点一直开着程序，不该累计任何时间。
	cfg := withWindows(testConfig(45, 5, 0, 0), "09:00-12:00")
	e := New(cfg, clock(13, 0))
	evs := advance(e, clock(13, 0), clock(14, 0), time.Minute, 0)
	if len(evs) != 0 {
		t.Fatalf("工作时间之外不该触发任何事件，实际 %v", evs)
	}
	if e.Accrued() != 0 {
		t.Fatalf("工作时间之外不该累计时间，实际累计了 %v", e.Accrued())
	}
	if got := e.Remaining(clock(14, 0)); got != 45*time.Minute {
		t.Fatalf("工作时间之外剩余时间应该保持满额，实际 %v", got)
	}
}

func TestInsideWindowAccrues(t *testing.T) {
	cfg := withWindows(testConfig(45, 5, 0, 0), "09:00-12:00")
	e := New(cfg, clock(9, 0))
	evs := advance(e, clock(9, 0), clock(9, 30), time.Minute, 0)
	if len(evs) != 0 {
		t.Fatalf("还不到 45 分钟，不该触发事件，实际 %v", evs)
	}
	if got := e.Remaining(clock(9, 30)); got != 15*time.Minute {
		t.Fatalf("工作时段内干 30 分钟，应该还剩 15 分钟，实际 %v", got)
	}
}

func TestLeavingWindowResetsProgress(t *testing.T) {
	// 09:00-09:40 之间干了一会儿，之后离开工作时段：本轮清零。
	cfg := withWindows(testConfig(45, 5, 0, 0), "09:00-09:40, 14:00-18:00")
	e := New(cfg, clock(9, 0))
	// 一路连续推进，中间不停：停太久会被「间隔上限」截断，那样测的就不是时段逻辑了。
	advance(e, clock(9, 0), clock(9, 39), time.Minute, 0)
	if got := e.Remaining(clock(9, 39)); got != 6*time.Minute {
		t.Fatalf("工作 39 分钟应该还剩 6 分钟，实际 %v", got)
	}

	// 跨过下班时间点 09:40，累计清零。
	advance(e, clock(9, 39), clock(9, 45), time.Minute, 0)
	if e.Accrued() != 0 {
		t.Fatalf("离开工作时段后应该清零，实际累计 %v", e.Accrued())
	}

	// 下午回来上班，从完整的 45 分钟重新开始。
	advance(e, clock(9, 45), clock(14, 1), time.Minute, 0)
	// 14:00 和 14:01 两拍各记一分钟，所以剩 43 分钟。
	if got := e.Remaining(clock(14, 1)); got != 43*time.Minute {
		t.Fatalf("下午上班应该从头开始计时，14:01 时剩 43 分钟，实际 %v", got)
	}
}

func TestWindowBoundaryIsExact(t *testing.T) {
	// 09:00-12:00 的边界：11:59 算在内，12:00 不算。
	w, err := config.ParseWorkWindows("09:00-12:00")
	if err != nil {
		t.Fatal(err)
	}
	if !config.InAnyWindow(clock(9, 0), w) {
		t.Fatal("09:00 应该算在工作时间内")
	}
	if !config.InAnyWindow(clock(11, 59), w) {
		t.Fatal("11:59 应该算在工作时间内")
	}
	if config.InAnyWindow(clock(12, 0), w) {
		t.Fatal("12:00 应该已经下班")
	}
	if config.InAnyWindow(clock(8, 59), w) {
		t.Fatal("08:59 还没上班")
	}
}

func TestMultipleWindowsEachCountSeparately(t *testing.T) {
	// 两段工作时段，中间隔了一个大空档。空档本身算休息，所以第二段从零开始。
	cfg := withWindows(testConfig(20, 5, 0, 0), "09:00-10:00, 11:00-12:00")
	e := New(cfg, clock(9, 0))

	advance(e, clock(9, 0), clock(9, 10), time.Minute, 0)
	if got := e.Remaining(clock(9, 10)); got != 10*time.Minute {
		t.Fatalf("第一段干 10 分钟应该还剩 10 分钟，实际 %v", got)
	}

	// 连续推进跨过第一段结束，进入两段之间的空档。
	advance(e, clock(9, 10), clock(10, 5), time.Minute, 0)
	if e.Accrued() != 0 {
		t.Fatalf("两段之间应该清零，实际累计 %v", e.Accrued())
	}

	advance(e, clock(10, 5), clock(11, 1), time.Minute, 0)
	// 11:00 和 11:01 两拍各记一分钟，所以剩 18 分钟。
	if got := e.Remaining(clock(11, 1)); got != 18*time.Minute {
		t.Fatalf("第二段应该从头开始计时，11:01 时剩 18 分钟，实际 %v", got)
	}
}

func TestNoWindowsMeansAllDay(t *testing.T) {
	// 不设工作时段就是全天，行为和原来一样。
	e := New(testConfig(45, 5, 0, 0), clock(3, 0))
	advance(e, clock(3, 0), clock(3, 10), time.Minute, 0)
	if got := e.Remaining(clock(3, 10)); got != 35*time.Minute {
		t.Fatalf("没设工作时段时凌晨也该计时，实际剩余 %v", got)
	}
}

func TestOvernightWindow(t *testing.T) {
	// 22:00-02:00 这种跨午夜的班。
	cfg := withWindows(testConfig(45, 5, 0, 0), "22:00-02:00")
	w := cfg.WorkWindows
	for _, tc := range []struct {
		h, m int
		want bool
	}{
		{21, 59, false}, {22, 0, true}, {23, 30, true},
		{0, 30, true}, {1, 59, true}, {2, 0, false}, {12, 0, false},
	} {
		if got := config.InAnyWindow(clock(tc.h, tc.m), w); got != tc.want {
			t.Errorf("%02d:%02d 是否在 22:00-02:00 内：想要 %v，实际 %v",
				tc.h, tc.m, tc.want, got)
		}
	}

	e := New(cfg, clock(22, 0))
	advance(e, clock(22, 0), clock(22, 20), time.Minute, 0)
	if got := e.Remaining(clock(22, 20)); got != 25*time.Minute {
		t.Fatalf("夜班干 20 分钟应该还剩 25 分钟，实际 %v", got)
	}
}

func TestNextWorkStartTellsWhenToComeBack(t *testing.T) {
	w, err := config.ParseWorkWindows("09:00-12:00, 13:30-18:00")
	if err != nil {
		t.Fatal(err)
	}
	// 午休时间：下一次上班是 13:30。
	got, ok := config.NextWindowStart(clock(12, 30), w)
	if !ok {
		t.Fatal("应该能算出下一次上班时间")
	}
	want := clock(13, 30)
	if !got.Equal(want) {
		t.Fatalf("12:30 时下一次上班应该是 13:30，实际 %v", got)
	}
	// 下班之后：要等到第二天 09:00。
	got, _ = config.NextWindowStart(clock(20, 0), w)
	if got.Day() != clock(20, 0).AddDate(0, 0, 1).Day() || got.Hour() != 9 {
		t.Fatalf("20:00 时下一次上班应该是第二天 09:00，实际 %v", got)
	}
	// 已经在上班时间内：返回当前时刻。
	got, _ = config.NextWindowStart(clock(10, 0), w)
	if !got.Equal(clock(10, 0)) {
		t.Fatalf("已经在上班时间内时应该返回当前时刻，实际 %v", got)
	}
}

// --- 倒计时提示音的节奏 ---

func TestCountdownBeepsEachSecond(t *testing.T) {
	var c Countdown
	// 还早，不响。
	if _, ok := c.Next(60 * time.Second); ok {
		t.Fatal("还剩一分钟时不该响提示音")
	}
	// 进入最后 5 秒：5、4、3、2、1 各响一次。
	for _, rem := range []time.Duration{
		5 * time.Second, 4 * time.Second, 3 * time.Second,
		2 * time.Second, time.Second,
	} {
		if _, ok := c.Next(rem); !ok {
			t.Fatalf("还剩 %v 时应该响一声", rem)
		}
	}
	// 同一秒内反复调用只响一次（每秒一拍，不会重复）。
	if _, ok := c.Next(time.Second); ok {
		t.Fatal("同一秒内不该重复响")
	}
	// 到点后不再响。
	if _, ok := c.Next(0); ok {
		t.Fatal("已经到点就不该再响")
	}
	// 重置后新一轮从 5 秒重新开始。
	c.Reset()
	if sec, ok := c.Next(5 * time.Second); !ok || sec != 5 {
		t.Fatalf("重置后应该重新响 5 秒档，实际 sec=%d ok=%v", sec, ok)
	}
}

func TestCountdownResetsAfterLongGap(t *testing.T) {
	var c Countdown
	if _, ok := c.Next(5 * time.Second); !ok {
		t.Fatal("5 秒时应该响")
	}
	// 中途被暂停或时间跳走了：计数要归零，不能等回到 5 秒档时不响。
	c.Next(30 * time.Second)
	if sec, ok := c.Next(5 * time.Second); !ok || sec != 5 {
		t.Fatalf("中断之后应该重新响，实际 sec=%d ok=%v", sec, ok)
	}
}

// --- 计时清零时的提醒 ---

func TestIdleResetNotifiesOnce(t *testing.T) {
	e := New(testConfig(45, 5, 0, 5), at(0))
	// 先正常干 10 分钟，攒下能「丢」的进度。
	advance(e, at(0), at(10), time.Minute, 0)

	// 人离开了：第一拍就该提醒一次。
	first := e.Tick(at(11), Idle(6*time.Minute))
	if first != EvIdleReset {
		t.Fatalf("离开超过阈值应该提醒一次，实际 %v", first)
	}

	// 人还没回来，后面每秒都走清零那一支，但不能再弹 —— 否则就是每秒一个气泡。
	for i := 0; i < 30; i++ {
		if ev := e.Tick(at(11).Add(time.Duration(i)*time.Second), Idle(6*time.Minute)); ev != EvNone {
			t.Fatalf("同一段离开期间只该提醒一次，第 %d 秒又弹了 %v", i, ev)
		}
	}

	// 人回来了，重新累计；再离开一次应该能再提醒。
	advance(e, at(12), at(20), time.Minute, 0)
	if ev := e.Tick(at(21), Idle(6*time.Minute)); ev != EvIdleReset {
		t.Fatalf("第二次离开应该再提醒一次，实际 %v", ev)
	}
}

func TestIdleResetSilentWhenNothingToLose(t *testing.T) {
	e := New(testConfig(45, 5, 0, 5), at(0))
	// 刚开始干不到一分钟人就走了：没什么进度可丢，不用专门通知。
	if ev := e.Tick(at(1), Idle(6*time.Minute)); ev != EvNone {
		t.Fatalf("几乎没攒下进度时不该打扰，实际 %v", ev)
	}
}

func TestWindowEndNotifiesOnce(t *testing.T) {
	cfg := withWindows(testConfig(45, 5, 0, 0), "09:00-10:00")
	e := New(cfg, clock(9, 30))
	advance(e, clock(9, 30), clock(9, 59), time.Minute, 0)

	// 走出工作时段的那一拍提醒一次。
	if ev := e.Tick(clock(10, 0), 0); ev != EvWindowEnd {
		t.Fatalf("走出工作时段应该提醒一次，实际 %v", ev)
	}
	// 之后整晚都在时段外，每秒都清零，但不能反复弹。
	for i := 1; i <= 20; i++ {
		if ev := e.Tick(clock(10, 0).Add(time.Duration(i)*time.Minute), 0); ev != EvNone {
			t.Fatalf("时段外只该提醒一次，第 %d 分钟又弹了 %v", i, ev)
		}
	}
}

func TestWindowEndSilentWhenNothingToLose(t *testing.T) {
	// 早上开机时就在时段外，本来就没在计时，不用通知。
	cfg := withWindows(testConfig(45, 5, 0, 0), "09:00-10:00")
	e := New(cfg, clock(20, 0))
	if ev := e.Tick(clock(20, 1), 0); ev != EvNone {
		t.Fatalf("时段外启动不该弹提示，实际 %v", ev)
	}
}

func TestResetNotificationSurvivesPause(t *testing.T) {
	// 暂停再恢复之后，提醒状态要清干净，不能因为之前提醒过就再也不提醒。
	e := New(testConfig(45, 5, 0, 5), at(0))
	advance(e, at(0), at(10), time.Minute, 0)
	e.Tick(at(11), Idle(6*time.Minute)) // 提醒一次
	e.Pause(at(12), 10*time.Minute)
	e.Tick(at(25), 0) // 暂停到期自动恢复
	advance(e, at(25), at(35), time.Minute, 0)
	if ev := e.Tick(at(36), Idle(6*time.Minute)); ev != EvIdleReset {
		t.Fatalf("恢复之后再次离开应该重新提醒，实际 %v", ev)
	}
}
