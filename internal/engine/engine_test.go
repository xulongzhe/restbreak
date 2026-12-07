package engine

import (
	"testing"
	"time"

	"github.com/xulongzhe/restbreak/internal/config"
)

func testConfig(work, brk, prewarn, idle int) config.Config {
	c := config.Default()
	c.WorkMinutes = work
	c.BreakMinutes = brk
	c.PrewarnSecond = prewarn
	c.IdleResetMin = idle
	return c
}

func at(minutes float64) time.Time {
	return time.Unix(1_700_000_000, 0).Add(time.Duration(minutes * float64(time.Minute)))
}

func TestWorkToBreakToWork(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	if e.Phase() != PhaseWork {
		t.Fatalf("初始应该是工作阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(0)); got != 45*time.Minute {
		t.Fatalf("初始剩余应该是 45 分钟，实际 %v", got)
	}
	// 44 分钟时还在工作，不该有任何事件。
	if ev := e.Tick(at(44), 0); ev != EvNone {
		t.Fatalf("还没到时间不该触发事件，实际 %v", ev)
	}
	// 到点进休息。
	if ev := e.Tick(at(45), 0); ev != EvBreakStart {
		t.Fatalf("到点应该开始休息，实际 %v", ev)
	}
	if e.Phase() != PhaseBreak {
		t.Fatalf("应该处于休息阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(46)); got != 4*time.Minute {
		t.Fatalf("休息一分钟后应该还剩 4 分钟，实际 %v", got)
	}
	// 休息期间反复 Tick 只触发一次。
	for i := 0; i < 3; i++ {
		if ev := e.Tick(at(47), 0); ev != EvNone {
			t.Fatalf("休息期间不该再触发事件，实际 %v", ev)
		}
	}
	// 休息结束。
	if ev := e.Tick(at(50), 0); ev != EvBreakEnd {
		t.Fatalf("休息到点该结束，实际 %v", ev)
	}
	if e.Phase() != PhaseWork {
		t.Fatalf("应该回到工作阶段，实际 %v", e.Phase())
	}
	if got := e.Remaining(at(50)); got != 45*time.Minute {
		t.Fatalf("新一轮应该是完整的 45 分钟，实际 %v", got)
	}
}

func TestPrewarnFiresOnceBeforeBreak(t *testing.T) {
	e := New(testConfig(45, 5, 30, 0), at(0))
	if ev := e.Tick(at(44), 0); ev != EvNone {
		t.Fatalf("离休息还有 1 分钟，不该预告，实际 %v", ev)
	}
	if ev := e.Tick(at(44.5), 0); ev != EvPrewarn {
		t.Fatalf("离休息还有 30 秒，应该预告，实际 %v", ev)
	}
	if ev := e.Tick(at(44.6), 0); ev != EvNone {
		t.Fatalf("预告只该弹一次，实际又弹了 %v", ev)
	}
	if ev := e.Tick(at(45), 0); ev != EvBreakStart {
		t.Fatalf("到点照常开始休息，实际 %v", ev)
	}
}

func TestPrewarnDisabled(t *testing.T) {
	e := New(testConfig(45, 5, 30, 0), at(0))
	cfg := e.Config()
	cfg.PrewarnOn = false
	e.SetConfig(cfg)
	if ev := e.Tick(at(44.9), 0); ev != EvNone {
		t.Fatalf("关掉预告后不该再弹气泡，实际 %v", ev)
	}
}

func TestLongSuspendGoesStraightToBreak(t *testing.T) {
	// 电脑休眠一整晚再唤醒：应该直接进休息，而不是先补一个预告气泡。
	e := New(testConfig(45, 5, 30, 0), at(0))
	if ev := e.Tick(at(600), 0); ev != EvBreakStart {
		t.Fatalf("长时间挂起后应该直接开始休息，实际 %v", ev)
	}
}

func TestIdleResetsWorkTimer(t *testing.T) {
	e := New(testConfig(45, 5, 30, 5), at(0))
	idle := Idle(5 * time.Minute)
	// 干了 20 分钟然后离开 5 分钟，工作计时应该从这一刻重新算。
	if ev := e.Tick(at(20), idle); ev != EvNone {
		t.Fatalf("空闲重置不该产生事件，实际 %v", ev)
	}
	if got := e.Remaining(at(20)); got != 45*time.Minute {
		t.Fatalf("空闲后应该重新计满 45 分钟，实际 %v", got)
	}
	// 差一点点的空闲不算。
	if ev := e.Tick(at(60), Idle(4*time.Minute)); ev != EvNone {
		t.Fatalf("4 分钟空闲不该重置，实际 %v", ev)
	}
	if got := e.Remaining(at(60)); got != 5*time.Minute {
		t.Fatalf("没触发重置时剩余应该照常递减到 5 分钟，实际 %v", got)
	}
}

func TestIdleResetDisabled(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	if ev := e.Tick(at(44), Idle(30*time.Minute)); ev != EvNone {
		t.Fatalf("关掉空闲豁免后不该产生事件，实际 %v", ev)
	}
	if got := e.Remaining(at(44)); got != time.Minute {
		t.Fatalf("关掉空闲豁免后计时应该照常走，实际 %v", got)
	}
}

func TestPauseHoldsTimerAndResumes(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	e.Pause(at(10), 50*time.Minute) // 暂停到第 60 分钟
	if e.Phase() != PhasePaused {
		t.Fatalf("应该进入暂停，实际 %v", e.Phase())
	}
	// 已经越过原本第 45 分钟的休息点，但暂停期内不该锁屏。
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
	e := New(testConfig(45, 5, 30, 0), at(0))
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
	if ev := e.Tick(at(48.6), 0); ev != EvPrewarn {
		t.Fatalf("新一轮应该重新预告，实际 %v", ev)
	}
}

func TestSetConfigKeepsElapsedTime(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	e.Tick(at(20), 0)
	// 干了 20 分钟后把工作时长改成 30 分钟，应该还剩 10 分钟，而不是重新数 30 分钟。
	e.SetConfig(testConfig(30, 5, 0, 0))
	if got := e.Remaining(at(20)); got != 10*time.Minute {
		t.Fatalf("改设置后应该保留已过去的时间，实际剩余 %v", got)
	}
	// 改短到比已过的还少，应该立刻到期而不是显示负数。
	e.SetConfig(testConfig(10, 5, 0, 0))
	if got := e.Remaining(at(20)); got != 0 {
		t.Fatalf("剩余时间不该是负数，实际 %v", got)
	}
	if ev := e.Tick(at(20), 0); ev != EvBreakStart {
		t.Fatalf("超时后应该立刻开始休息，实际 %v", ev)
	}
}

func TestRemainingNeverNegative(t *testing.T) {
	e := New(testConfig(45, 5, 0, 0), at(0))
	if got := e.Remaining(at(1000)); got != 0 {
		t.Fatalf("剩余时间不该是负数，实际 %v", got)
	}
}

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
