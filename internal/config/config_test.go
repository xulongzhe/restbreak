package config

import (
	"os"
	"path/filepath"
	"testing"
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
		{"预告为负", func(c *Config) { c.PrewarnSecond = -1 }},
		{"预告超上限", func(c *Config) { c.PrewarnSecond = MaxPrewarnSecond + 1 }},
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
		PrewarnSecond: 0,
		IdleResetMin:  0, // 0 表示关闭空闲豁免，是合法值
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("边界值应该合法，却报了 %v", err)
	}
	cfg.WorkMinutes = MaxWorkMinutes
	cfg.BreakMinutes = MaxBreakMinutes
	cfg.PrewarnSecond = MaxPrewarnSecond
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
	if cfg != Default() {
		t.Fatalf("应该拿到默认配置，实际拿到 %+v", cfg)
	}
}

func TestSaveThenLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	want := Default()
	want.WorkMinutes = 25
	want.BreakMinutes = 8
	want.PasswordHash = "abc"
	want.PasswordSalt = "def"
	want.Iterations = 1000
	if err := Save(path, want); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists {
		t.Fatalf("读取失败：err=%v exists=%v", err, exists)
	}
	if got != want {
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

func TestHasPassword(t *testing.T) {
	cfg := Default()
	if cfg.HasPassword() {
		t.Fatal("默认配置不该有密码")
	}
	cfg.PasswordHash = "h"
	cfg.PasswordSalt = "s"
	if !cfg.HasPassword() {
		t.Fatal("哈希和盐都在时应该认为已设密码")
	}
	cfg.PasswordSalt = ""
	if cfg.HasPassword() {
		t.Fatal("只有一半的凭据不能算已设密码")
	}
}
