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
	// EvIdleReset 表示因为人离开太久，本轮工作计时清零了。
	EvIdleReset
	// EvWindowEnd 表示已经走出工作时段，本轮计时清零并暂停。
	EvWindowEnd
)

// minLostProgress 是「丢了这点进度才值得提醒」的门槛。
// 只丢了几秒钟也弹个框说「重新计时」，纯属打扰，没有任何信息量。
const minLostProgress = time.Minute

// Engine 持有计时状态。
type Engine struct {
	cfg        config.Config
	phase      Phase
	phaseStart time.Time
	// accrued 是本轮工作已经累计的时长。注意它不是「开始到现在过了多久」，
	// 而是「工作时段内真正过了多久」—— 下班时间、人离开的时间都不算。
	accrued   time.Duration
	lastTick  time.Time
	prewarned bool
	pausedTo  time.Time
	// resetNotified 记下「这一轮清零已经提醒过了」。
	// 人不回来，每秒都会走到清零那一支，没有这个标记就会每秒弹一次。
	resetNotified bool
}

// maxGap 是两次 Tick 之间最多认多长的间隔。
//
// 正常情况计时器一秒叫一次，间隔接近一秒。如果间隔远超这个数，说明系统挂起过、
// 或者消息循环被卡住了。这种情况下宁可按上限少记，也不要把睡觉的几小时算成工作。
const maxGap = 2 * time.Minute

// New 创建引擎。初始状态是「工作刚开始」。
func New(cfg config.Config, now time.Time) *Engine {
	return &Engine{cfg: cfg, phase: PhaseWork, phaseStart: now, lastTick: now}
}

// SetConfig 换用新设置。工作中途改时长时保留已累计的部分，不从头计时。
func (e *Engine) SetConfig(cfg config.Config) {
	e.cfg = cfg
}

// Config 返回当前使用的设置。
func (e *Engine) Config() config.Config { return e.cfg }

// Phase 返回当前阶段。
func (e *Engine) Phase() Phase { return e.phase }

// workLimit 返回这一轮工作要累计多久才算到点。
func (e *Engine) workLimit() time.Duration {
	return config.Dur(e.cfg.WorkMinutes)
}

// InWorkWindow 判断这个时刻是否在用户设定的工作时段内。
// 没设工作时段时永远返回 true（等于全天上班）。
func (e *Engine) InWorkWindow(t time.Time) bool {
	return config.InAnyWindow(t, e.cfg.WorkWindows)
}

// NextWorkStart 返回下一次进入工作时段的时刻。没设工作时段时第二个返回值为 false。
func (e *Engine) NextWorkStart(t time.Time) (time.Time, bool) {
	return config.NextWindowStart(t, e.cfg.WorkWindows)
}

// Deadline 返回休息阶段或暂停阶段结束的时刻。
// 工作阶段没有「几点几分到点」这种东西了 —— 到点取决于中间离开过多久，
// 得看 Remaining，不能看墙上时间。
func (e *Engine) Deadline() time.Time {
	switch e.phase {
	case PhaseBreak:
		return e.phaseStart.Add(config.Dur(e.cfg.BreakMinutes))
	case PhasePaused:
		return e.pausedTo
	}
	return e.phaseStart
}

// Remaining 返回当前阶段还剩多久，不会是负数。
func (e *Engine) Remaining(now time.Time) time.Duration {
	var d time.Duration
	switch e.phase {
	case PhaseWork:
		d = e.workLimit() - e.accrued
	case PhaseBreak, PhasePaused:
		d = e.Deadline().Sub(now)
	default:
		d = 0
	}
	if d < 0 {
		return 0
	}
	return d
}

// Accrued 返回本轮工作已经累计的时长，供界面显示。
func (e *Engine) Accrued() time.Duration { return e.accrued }

// Idle 是调用方测到的连续无键鼠输入时长。
type Idle time.Duration

// Tick 推进状态机并返回本次需要处理的第一个事件（一次只返回一个，
// 免得「预告」和「开始休息」在同一拍里同时触发导致气泡和遮罩抢焦点）。
func (e *Engine) Tick(now time.Time, idle Idle) Event {
	switch e.phase {
	case PhasePaused:
		if !now.Before(e.pausedTo) {
			e.startWork(now)
			return EvNone
		}
		return EvNone

	case PhaseWork:
		return e.tickWork(now, idle)

	case PhaseBreak:
		if !now.Before(e.Deadline()) {
			e.startWork(now)
			return EvBreakEnd
		}
		return EvNone
	}
	return EvNone
}

// tickWork 是工作阶段的每一拍：累计时长，判断是不是该休息了。
func (e *Engine) tickWork(now time.Time, idle Idle) Event {
	gap := now.Sub(e.lastTick)
	// 时钟往后跳（对时、手动改时间）就当作没经过时间。
	if gap < 0 {
		gap = 0
	}
	// 超过上限的间隔只认这么多：系统挂起、消息循环卡住的时候，
	// 那段时间人根本不在电脑前，不该算成工作。
	if gap > maxGap {
		gap = maxGap
	}
	e.lastTick = now

	// 不在工作时间段：完全不累计，而且本轮清零。
	// 回来上班时从完整的 WorkMinutes 重新开始 —— 下班这段时间本身就是休息。
	if !e.InWorkWindow(now) {
		lost := e.accrued
		e.clearWork()
		if lost >= minLostProgress && !e.resetNotified {
			e.resetNotified = true
			return EvWindowEnd
		}
		return EvNone
	}

	// 人早就不在电脑前了，这段时间也算休息，同样清零。
	if e.cfg.IdleResetMin > 0 && idle >= Idle(config.Dur(e.cfg.IdleResetMin)) {
		lost := e.accrued
		e.clearWork()
		if lost >= minLostProgress && !e.resetNotified {
			e.resetNotified = true
			return EvIdleReset
		}
		return EvNone
	}

	// 回到正常累计：清掉提醒标记，下次再清零时可以再提醒一次。
	e.resetNotified = false
	e.accrued += gap
	limit := e.workLimit()
	if e.accrued >= limit {
		e.startBreak(now)
		return EvBreakStart
	}
	if e.cfg.PrewarnOn && e.cfg.PrewarnMinute > 0 && !e.prewarned {
		warn := config.Dur(e.cfg.PrewarnMinute)
		if limit-e.accrued <= warn {
			e.prewarned = true
			return EvPrewarn
		}
	}
	return EvNone
}

// clearWork 把本轮累计清零。连续清零不会触发事件，所以重复调用没关系。
func (e *Engine) clearWork() {
	e.accrued = 0
	e.prewarned = false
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
	e.lastTick = now
}

// Resume 取消暂停，从完整的工作时长重新开始。
func (e *Engine) Resume(now time.Time) {
	e.startWork(now)
}

func (e *Engine) startBreak(now time.Time) {
	e.phase = PhaseBreak
	e.phaseStart = now
	e.accrued = 0
	e.lastTick = now
	e.prewarned = false
	e.resetNotified = false
}

func (e *Engine) startWork(now time.Time) {
	e.phase = PhaseWork
	e.phaseStart = now
	e.accrued = 0
	e.lastTick = now
	e.prewarned = false
	e.resetNotified = false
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
