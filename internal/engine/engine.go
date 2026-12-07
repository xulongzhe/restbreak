// Package engine 是工作/休息的状态机：只算时间，不画界面、不碰系统。
// 时间全部由调用方喂进来，所以能在任何平台上被完整测试。
package engine

import (
	"time"

	"github.com/xulongzhe/restbreak/internal/config"
)

// Phase 是当前处于哪个阶段。
type Phase int

const (
	PhaseWork Phase = iota
	PhaseBreak
	PhasePaused
)

func (p Phase) String() string {
	switch p {
	case PhaseWork:
		return "工作中"
	case PhaseBreak:
		return "休息中"
	case PhasePaused:
		return "已暂停"
	}
	return "未知"
}

// Event 是 Tick 需要界面做出反应的事情。
type Event int

const (
	EvNone Event = iota
	// EvPrewarn 表示快要休息了，弹个托盘气泡预告一下。
	EvPrewarn
	// EvBreakStart 表示锁屏开始，界面要立刻铺遮罩。
	EvBreakStart
	// EvBreakEnd 表示休息结束，界面要撤掉遮罩。
	EvBreakEnd
)

// Engine 持有计时状态。
type Engine struct {
	cfg        config.Config
	phase      Phase
	phaseStart time.Time
	prewarned  bool
	pausedTo   time.Time
}

// New 创建引擎。初始状态是「工作刚开始」。
func New(cfg config.Config, now time.Time) *Engine {
	return &Engine{cfg: cfg, phase: PhaseWork, phaseStart: now}
}

// SetConfig 换用新设置。工作中途改时长时保留已过去的部分，不从头计时。
func (e *Engine) SetConfig(cfg config.Config) {
	e.cfg = cfg
}

// Config 返回当前使用的设置。
func (e *Engine) Config() config.Config { return e.cfg }

// Phase 返回当前阶段。
func (e *Engine) Phase() Phase { return e.phase }

// Deadline 返回当前阶段的结束时刻。
func (e *Engine) Deadline() time.Time {
	switch e.phase {
	case PhaseWork:
		return e.phaseStart.Add(time.Duration(e.cfg.WorkMinutes) * time.Minute)
	case PhaseBreak:
		return e.phaseStart.Add(time.Duration(e.cfg.BreakMinutes) * time.Minute)
	case PhasePaused:
		return e.pausedTo
	}
	return e.phaseStart
}

// Remaining 返回当前阶段还剩多久，不会是负数。
func (e *Engine) Remaining(now time.Time) time.Duration {
	d := e.Deadline().Sub(now)
	if d < 0 {
		return 0
	}
	return d
}

// Idle 是调用方测到的连续无键鼠输入时长。
type Idle time.Duration

// Tick 推进状态机并返回本次需要处理的第一个事件（一次只返回一个，
// 免得「预告」和「开始休息」在同一拍里同时触发导致气泡和遮罩抢焦点）。
func (e *Engine) Tick(now time.Time, idle Idle) Event {
	switch e.phase {
	case PhasePaused:
		if !now.Before(e.pausedTo) {
			e.phase = PhaseWork
			e.phaseStart = now
			e.prewarned = false
			return EvNone
		}
		return EvNone

	case PhaseWork:
		// 人早就不在电脑前了，这段时间本来就算休息，工作计时归零重新开始。
		if e.cfg.IdleResetMin > 0 && idle >= Idle(time.Duration(e.cfg.IdleResetMin)*time.Minute) {
			e.phaseStart = now
			e.prewarned = false
			return EvNone
		}
		// 先判到期，再判预告：进程被挂起很久后醒来时，
		// 应该直接进休息，而不是先闪一个「马上要休息了」。
		if !now.Before(e.Deadline()) {
			e.startBreak(now)
			return EvBreakStart
		}
		if e.cfg.PrewarnOn && e.cfg.PrewarnSecond > 0 && !e.prewarned {
			warn := time.Duration(e.cfg.PrewarnSecond) * time.Second
			if e.Deadline().Sub(now) <= warn {
				e.prewarned = true
				return EvPrewarn
			}
		}
		return EvNone

	case PhaseBreak:
		if !now.Before(e.Deadline()) {
			e.startWork(now)
			return EvBreakEnd
		}
		return EvNone
	}
	return EvNone
}

// StartBreakNow 立刻进入休息（托盘菜单「立即休息」）。
func (e *Engine) StartBreakNow(now time.Time) {
	e.startBreak(now)
}

// EndBreakNow 立刻结束休息（输对密码后调用）。
func (e *Engine) EndBreakNow(now time.Time) {
	e.startWork(now)
}

// Pause 暂停定时器 d 时长，暂停期间既不锁屏也不计时。
func (e *Engine) Pause(now time.Time, d time.Duration) {
	e.phase = PhasePaused
	e.pausedTo = now.Add(d)
}

// Resume 取消暂停，从完整的工作时长重新开始。
func (e *Engine) Resume(now time.Time) {
	e.startWork(now)
}

func (e *Engine) startBreak(now time.Time) {
	e.phase = PhaseBreak
	e.phaseStart = now
	e.prewarned = false
}

func (e *Engine) startWork(now time.Time) {
	e.phase = PhaseWork
	e.phaseStart = now
	e.prewarned = false
}

// Countdown 管锁屏前那几声「嘀」的节奏：最后 5 秒里每秒响一次，
// 同一秒不重复响。放在这里是因为它是纯时间逻辑，能单独测。
type Countdown struct {
	last int
}

// BeepBefore 是提前响提示音的秒数。
const BeepBefore = 5

// Next 返回这一拍该响的「还剩几秒」，第二个返回值 false 表示不响。
func (c *Countdown) Next(remaining time.Duration) (int, bool) {
	if remaining <= 0 || remaining > BeepBefore*time.Second {
		c.last = 0
		return 0, false
	}
	// 向上取整：还剩 4.7 秒时算「4 秒档」，一秒只响一次。
	sec := int((remaining + time.Second - 1) / time.Second)
	if sec == c.last {
		return 0, false
	}
	c.last = sec
	return sec, true
}

// Reset 清掉进度，下一次从 5 秒重新喊。
func (c *Countdown) Reset() { c.last = 0 }
