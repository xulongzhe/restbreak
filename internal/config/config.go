// Package config 负责用户配置的默认值、校验与读写。
// 这里只有纯逻辑，不碰 Win32，方便在 Linux 上跑测试。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 各字段的合法区间，单位都是分钟。超出区间一律拒绝，不做静默截断——截断会让用户以为设置生效了。
//
// 时长按分钟存，允许小数（0.5 就是半分钟），但内部统一用秒，避免浮点误差累积到计时上。
const (
	MinWorkMinutes   = 0.1
	MaxWorkMinutes   = 600
	MinBreakMinutes  = 0.1
	MaxBreakMinutes  = 120
	MaxPrewarnMinute = 5
	MaxIdleMinutes   = 120
)

// Config 是持久化到 config.json 的全部设置。
//
// 时长字段都以分钟为单位、允许小数，可以直接手改配置文件。
type Config struct {
	WorkMinutes  float64 `json:"work_minutes"`
	BreakMinutes float64 `json:"break_minutes"`
	// WorkWindows 是工作时段。空表示全天都算工作时段（老配置就是这么工作的）。
	WorkWindows   []WorkWindow `json:"work_windows,omitempty"`
	PrewarnMinute float64      `json:"prewarn_minute"`
	PrewarnOn     bool         `json:"prewarn_on"`
	IdleResetMin  float64      `json:"idle_reset_min"`
	AutoStart     bool         `json:"auto_start"`
	// TrayHinted 表示已经提示过「图标在托盘里」，只提示一次。
	TrayHinted bool `json:"tray_hinted,omitempty"`
}

// WorkWindow 是一段工作时间，比如 09:00 到 12:00。
// 用 "HH:MM" 字符串存，是因为用户可能会直接打开配置文件改，
// 存成「第几分钟」这种数字对人很不友好。
type WorkWindow struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// 一天的分钟数。
const minutesPerDay = 24 * 60

// parseClock 把 "09:00" 解析成当天的第几分钟。接受 "9:00" 这种写法。
func parseClock(s string) (int, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// formatClock 把当天的第几分钟写回 "HH:MM"。
func formatClock(minute int) string {
	minute = ((minute % minutesPerDay) + minutesPerDay) % minutesPerDay
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// Bounds 返回这段工作时间的起止（当天第几分钟）。
// 第二个返回值 false 表示写法有问题。
func (w WorkWindow) Bounds() (from, to int, ok bool) {
	from, ok1 := parseClock(w.From)
	to, ok2 := parseClock(w.To)
	if !ok1 || !ok2 || from == to {
		return 0, 0, false
	}
	return from, to, true
}

// Contains 判断某个时刻是否落在这段工作时间内。
// 起止精确到分钟：09:00-12:00 包含 11:59，不包含 12:00。
func (w WorkWindow) Contains(t time.Time) bool {
	from, to, ok := w.Bounds()
	if !ok {
		return false
	}
	now := t.Hour()*60 + t.Minute()
	if from < to {
		return now >= from && now < to
	}
	// 跨午夜，比如 22:00-02:00：前半段在当天，后半段在第二天凌晨。
	return now >= from || now < to
}

// String 返回 "09:00-12:00" 这种可读写法。
func (w WorkWindow) String() string {
	return w.From + "-" + w.To
}

// Validate 检查这一段写得对不对，错误信息直接给用户看。
func (w WorkWindow) Validate() error {
	from, to, ok := w.Bounds()
	if !ok {
		return fmt.Errorf("工作时段「%s」看不懂，应该写成 09:00-12:00 这样", w.String())
	}
	if from == to {
		return fmt.Errorf("工作时段「%s」的起止时间一样，等于没设", w.String())
	}
	return nil
}

// InAnyWindow 判断某个时刻是否在任何一段工作时间内。
// 没设工作时段（列表为空）就表示全天都算，这样老配置的行为不变。
func InAnyWindow(t time.Time, windows []WorkWindow) bool {
	if len(windows) == 0 {
		return true
	}
	for _, w := range windows {
		if w.Contains(t) {
			return true
		}
	}
	return false
}

// NextWindowStart 找出下一次进入工作时间的时刻。已经在内就返回 t 本身。
// 第二个返回值 false 表示没设工作时段（等于全天都在工作时间内）。
func NextWindowStart(t time.Time, windows []WorkWindow) (time.Time, bool) {
	if len(windows) == 0 {
		return t, false
	}
	if InAnyWindow(t, windows) {
		return t, true
	}
	// 最多往后看两天：每天都有的时段，两天内一定碰得到。
	nowMinute := t.Hour()*60 + t.Minute()
	base := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	best := time.Time{}
	for day := 0; day <= 1; day++ {
		for _, w := range windows {
			from, _, ok := w.Bounds()
			if !ok {
				continue
			}
			cand := base.AddDate(0, 0, day).Add(time.Duration(from) * time.Minute)
			if day == 0 && from <= nowMinute {
				continue // 今天这个点已经过去了
			}
			if best.IsZero() || cand.Before(best) {
				best = cand
			}
		}
	}
	if best.IsZero() {
		return t, false
	}
	return best, true
}

// ParseWorkWindows 解析用户输入的工作时段，比如 "09:00-12:00, 13:30-18:00"。
// 逗号、分号、换行都当分隔符；中文冒号和中文逗号也认，用户用中文输入法很常见。
// 空字符串表示不限时段。
func ParseWorkWindows(s string) ([]WorkWindow, error) {
	s = strings.NewReplacer(
		"，", ",", "；", ",", ";", ",",
		"：", ":", "～", "~", "—", "-", "－", "-",
		"\n", ",", "\r", ",",
	).Replace(s)

	var out []WorkWindow
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		sep := strings.IndexAny(item, "-~")
		if sep < 0 {
			return nil, fmt.Errorf("「%s」里少了中间的横杠，应该写成 09:00-12:00 这样", item)
		}
		w := WorkWindow{
			From: strings.TrimSpace(item[:sep]),
			To:   strings.TrimSpace(item[sep+1:]),
		}
		if err := w.Validate(); err != nil {
			return nil, err
		}
		// 统一写成补零的两位，配置文件里看起来整齐。
		from, to, _ := w.Bounds()
		w.From, w.To = formatClock(from), formatClock(to)
		out = append(out, w)
	}
	return out, nil
}

// FormatWorkWindows 把工作时段写回一行文字，给设置窗显示用。
func FormatWorkWindows(windows []WorkWindow) string {
	parts := make([]string, 0, len(windows))
	for _, w := range windows {
		parts = append(parts, w.String())
	}
	return strings.Join(parts, ", ")
}

// Default 返回首次运行时使用的配置。
func Default() Config {
	return Config{
		WorkMinutes:   45,
		BreakMinutes:  5,
		PrewarnMinute: 0.5,
		PrewarnOn:     true,
		IdleResetMin:  5,
		AutoStart:     false,
	}
}

// Dur 用来把「分钟」换算成 time.Duration，四舍五入到整秒。
// 到秒就够了：再细的差别人感觉不到，而秒是整数，计时不会越走越偏。
func Dur(minutes float64) time.Duration {
	return time.Duration(math.Round(minutes*60)) * time.Second
}

// FormatMinutes 把分钟数写成给人看的文字：整数就写「5」，有零头就写「0.5」「1.25」。
func FormatMinutes(minutes float64) string {
	return strconv.FormatFloat(minutes, 'f', -1, 64)
}

// 各时长字段是不是正数。Validate 和界面共用，免得两处判断口径不一致。
func (c Config) WorkPositive() bool  { return c.WorkMinutes > 0 }
func (c Config) BreakPositive() bool { return c.BreakMinutes > 0 }
func (c Config) PrewarnPositive() bool {
	return c.PrewarnMinute > 0
}

// Validate 检查配置是否可用。返回的错误信息会直接显示给用户，所以写成人话。
func (c Config) Validate() error {
	if c.WorkMinutes < MinWorkMinutes || c.WorkMinutes > MaxWorkMinutes {
		return fmt.Errorf("工作时长必须在 %s 到 %d 分钟之间，当前是 %s",
			FormatMinutes(MinWorkMinutes), MaxWorkMinutes, FormatMinutes(c.WorkMinutes))
	}
	if c.BreakMinutes < MinBreakMinutes || c.BreakMinutes > MaxBreakMinutes {
		return fmt.Errorf("休息时长必须在 %s 到 %d 分钟之间，当前是 %s",
			FormatMinutes(MinBreakMinutes), MaxBreakMinutes, FormatMinutes(c.BreakMinutes))
	}
	if c.PrewarnMinute < 0 || c.PrewarnMinute > MaxPrewarnMinute {
		return fmt.Errorf("提前提示必须在 0 到 %d 分钟之间，当前是 %s", MaxPrewarnMinute, FormatMinutes(c.PrewarnMinute))
	}
	if c.IdleResetMin < 0 || c.IdleResetMin > MaxIdleMinutes {
		return fmt.Errorf("空闲豁免必须在 0 到 %d 分钟之间，当前是 %s", MaxIdleMinutes, FormatMinutes(c.IdleResetMin))
	}
	for i, w := range c.WorkWindows {
		if err := w.Validate(); err != nil {
			return fmt.Errorf("第 %d 段工作时段有问题：%w", i+1, err)
		}
	}
	return nil
}

// Load 读取配置文件。文件不存在时返回默认值且 exists=false，不算错误。
func Load(path string) (cfg Config, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), false, nil
	}
	if err != nil {
		return Default(), false, err
	}
	cfg = Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), true, fmt.Errorf("配置文件 %s 内容损坏：%w", path, err)
	}
	return cfg, true, nil
}

// Save 先写临时文件再改名，避免写到一半断电留下半个文件。
func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DefaultPath 返回 %APPDATA%\RestBreak\config.json。
// 刻意不放在 exe 旁边：装进 Program Files 后那里没有写权限。
func DefaultPath(appDataDir string) string {
	return filepath.Join(appDataDir, "RestBreak", "config.json")
}
