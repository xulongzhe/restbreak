package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatalf("默认配置本身应该合法，却报了 %v", err)
	}
}

func TestValidateRejectsOutOfRange(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*Config)
	}{
		{"工作时长为0", func(c *Config) { c.WorkMinutes = 0 }},
		{"工作时长超上限", func(c *Config) { c.WorkMinutes = MaxWorkMinutes + 1 }},
		{"休息时长为0", func(c *Config) { c.BreakMinutes = 0 }},
		{"休息时长超上限", func(c *Config) { c.BreakMinutes = MaxBreakMinutes + 1 }},
		{"预告为负", func(c *Config) { c.PrewarnMinute = -1 }},
		{"预告超上限", func(c *Config) { c.PrewarnMinute = MaxPrewarnMinute + 1 }},
		{"空闲豁免为负", func(c *Config) { c.IdleResetMin = -1 }},
		{"空闲豁免超上限", func(c *Config) { c.IdleResetMin = MaxIdleMinutes + 1 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := Default()
			c.mod(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("%s 应该被拒绝，却通过了", c.name)
			}
		})
	}
}

func TestValidateAllowsBoundaries(t *testing.T) {
	cfg := Config{
		WorkMinutes:   MinWorkMinutes,
		BreakMinutes:  MinBreakMinutes,
		PrewarnMinute: 0,
		IdleResetMin:  0, // 0 表示关闭空闲豁免，是合法值
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("边界值应该合法，却报了 %v", err)
	}
	cfg.WorkMinutes = MaxWorkMinutes
	cfg.BreakMinutes = MaxBreakMinutes
	cfg.PrewarnMinute = MaxPrewarnMinute
	cfg.IdleResetMin = MaxIdleMinutes
	if err := cfg.Validate(); err != nil {
		t.Fatalf("上边界应该合法，却报了 %v", err)
	}
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope", "config.json")
	cfg, exists, err := Load(path)
	if err != nil {
		t.Fatalf("文件不存在不该报错，却报了 %v", err)
	}
	if exists {
		t.Fatal("文件不存在时 exists 应该是 false")
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("应该拿到默认配置，实际拿到 %+v", cfg)
	}
}

func TestSaveThenLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Default()
	want.WorkMinutes = 25
	want.BreakMinutes = 8
	if err := Save(path, want); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists {
		t.Fatalf("读取失败：err=%v exists=%v", err, exists)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("读回来的内容和存进去的不一样\n存: %+v\n读: %+v", want, got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("临时文件应该已经被改名掉，不该残留")
	}
}

func TestSaveRejectsInvalid(t *testing.T) {
	cfg := Default()
	cfg.BreakMinutes = 0
	if err := Save(filepath.Join(t.TempDir(), "c.json"), cfg); err == nil {
		t.Fatal("非法配置不该被写进文件")
	}
}

func TestDurationsAcceptFractions(t *testing.T) {
	// 所有时长都允许小数分钟：内部统一换算成整秒。
	cases := []struct {
		minutes float64
		want    time.Duration
	}{
		{45, 45 * time.Minute},
		{0.5, 30 * time.Second},
		{1.25, 75 * time.Second},
		{0.01, time.Second}, // 不到半秒算 1 秒，不会变成 0
		{0.004, 0},
	}
	for _, c := range cases {
		if got := Dur(c.minutes); got != c.want {
			t.Fatalf("%v 分钟应该是 %v，实际 %v", c.minutes, c.want, got)
		}
	}
}

func TestFormatMinutes(t *testing.T) {
	cases := map[float64]string{45: "45", 0.5: "0.5", 1.25: "1.25", 0: "0"}
	for in, want := range cases {
		if got := FormatMinutes(in); got != want {
			t.Fatalf("%v 应该写成 %q，实际 %q", in, want, got)
		}
	}
}

func TestFractionalMinutesSurviveSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := Default()
	want.WorkMinutes = 0.5
	want.BreakMinutes = 0.2
	want.PrewarnMinute = 0.1
	want.IdleResetMin = 0.5
	if err := Save(path, want); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("小数分钟没存住\n存: %+v\n读: %+v", want, got)
	}
}

func TestLoadBrokenJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{这不是 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, exists, err := Load(path)
	if err == nil {
		t.Fatal("损坏的文件应该报错，而不是静默用默认值")
	}
	if !exists {
		t.Fatal("文件存在时 exists 应该是 true")
	}
}

func TestParseWorkWindows(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"单段", "09:00-12:00", []string{"09:00-12:00"}},
		{"两段", "09:00-12:00, 13:30-18:00", []string{"09:00-12:00", "13:30-18:00"}},
		{"段内空格", " 09:00 - 12:00 ", []string{"09:00-12:00"}},
		{"中文逗号", "09:00-12:00，13:30-18:00", []string{"09:00-12:00", "13:30-18:00"}},
		{"中文冒号", "09：00-12：00", []string{"09:00-12:00"}},
		{"分号分隔", "09:00-12:00; 13:30-18:00", []string{"09:00-12:00", "13:30-18:00"}},
		{"换行分隔", "09:00-12:00\n13:30-18:00", []string{"09:00-12:00", "13:30-18:00"}},
		{"波浪线", "09:00~12:00", []string{"09:00-12:00"}},
		{"单个数字小时", "9:00-12:00", []string{"09:00-12:00"}},
		{"跨午夜", "22:00-02:00", []string{"22:00-02:00"}},
		{"空字符串", "", nil},
		{"只有空格", "   ", nil},
		{"多余的逗号", "09:00-12:00,,", []string{"09:00-12:00"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseWorkWindows(c.in)
			if err != nil {
				t.Fatalf("「%s」应该能解析，却报了 %v", c.in, err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("「%s」应该有 %d 段，实际 %d 段：%v", c.in, len(c.want), len(got), got)
			}
			for i := range got {
				if got[i].String() != c.want[i] {
					t.Fatalf("第 %d 段应该是 %s，实际 %s", i+1, c.want[i], got[i].String())
				}
			}
		})
	}
}

func TestParseWorkWindowsRejectsBadInput(t *testing.T) {
	cases := []struct{ name, in string }{
		{"没有横杠", "09:00"},
		{"小时超范围", "25:00-26:00"},
		{"分钟超范围", "09:70-12:00"},
		{"不是时间", "上午-下午"},
		{"起止相同", "09:00-09:00"},
		{"缺了结束", "09:00-"},
		{"缺了开始", "-12:00"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ParseWorkWindows(c.in); err == nil {
				t.Fatalf("「%s」应该被拒绝，却通过了", c.in)
			}
		})
	}
}

func TestFormatWorkWindows(t *testing.T) {
	w, err := ParseWorkWindows("9:00-12:00，13:30-18:00")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatWorkWindows(w); got != "09:00-12:00, 13:30-18:00" {
		t.Fatalf("写回来应该是规范格式，实际 %q", got)
	}
	if got := FormatWorkWindows(nil); got != "" {
		t.Fatalf("没有工作时段时应该写回空字符串，实际 %q", got)
	}
	// 解析再格式化再解析，结果要稳定（用户可以反复保存）。
	again, err := ParseWorkWindows(FormatWorkWindows(w))
	if err != nil {
		t.Fatal(err)
	}
	if FormatWorkWindows(again) != FormatWorkWindows(w) {
		t.Fatalf("来回转换应该稳定，得到 %q", FormatWorkWindows(again))
	}
}

func TestValidateChecksWorkWindows(t *testing.T) {
	cfg := Default()
	cfg.WorkWindows = []WorkWindow{{From: "09:00", To: "09:00"}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("起止相同的工作时段应该被拒绝")
	}
	cfg.WorkWindows = []WorkWindow{{From: "09:00", To: "12:00"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("正常的工作时段应该通过，却报了 %v", err)
	}
}

func TestWorkWindowsSurviveSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := Default()
	want.WorkWindows, _ = ParseWorkWindows("09:00-12:00, 13:30-18:00")
	if err := Save(path, want); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.WorkWindows, want.WorkWindows) {
		t.Fatalf("工作时段没存住：想要 %v，实际 %v", want.WorkWindows, got.WorkWindows)
	}
}

func TestOldConfigWithoutWindowsMeansAllDay(t *testing.T) {
	// 老版本的配置文件里没有 work_windows 这一项，读进来应该是「不限时段」。
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"work_minutes":45,"break_minutes":5,"prewarn_second":30,"prewarn_on":true,"idle_reset_min":5}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, exists, err := Load(path)
	if err != nil || !exists {
		t.Fatalf("老配置应该能读，err=%v exists=%v", err, exists)
	}
	if len(cfg.WorkWindows) != 0 {
		t.Fatalf("老配置不该凭空多出工作时段，实际 %v", cfg.WorkWindows)
	}
	now := time.Date(2026, 3, 2, 3, 0, 0, 0, time.Local)
	if !InAnyWindow(now, cfg.WorkWindows) {
		t.Fatal("没设工作时段时应该全天都算工作时间")
	}
}
