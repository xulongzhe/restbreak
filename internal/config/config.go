// Package config 负责用户配置的默认值、校验与读写。
// 这里只有纯逻辑，不碰 Win32，方便在 Linux 上跑测试。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// 各字段的合法区间。超出区间一律拒绝，不做静默截断——截断会让用户以为设置生效了。
const (
	MinWorkMinutes   = 1
	MaxWorkMinutes   = 600
	MinBreakMinutes  = 1
	MaxBreakMinutes  = 120
	MaxPrewarnSecond = 300
	MaxIdleMinutes   = 120
)

// Config 是持久化到 config.json 的全部设置。
type Config struct {
	WorkMinutes   int    `json:"work_minutes"`
	BreakMinutes  int    `json:"break_minutes"`
	PrewarnSecond int    `json:"prewarn_second"`
	PrewarnOn     bool   `json:"prewarn_on"`
	IdleResetMin  int    `json:"idle_reset_min"`
	AutoStart     bool   `json:"auto_start"`
	PasswordHash  string `json:"password_hash,omitempty"`
	PasswordSalt  string `json:"password_salt,omitempty"`
	Iterations    int    `json:"iterations,omitempty"`
}

// Default 返回首次运行时使用的配置。密码字段为空，由首次运行向导补齐。
func Default() Config {
	return Config{
		WorkMinutes:   45,
		BreakMinutes:  5,
		PrewarnSecond: 30,
		PrewarnOn:     true,
		IdleResetMin:  5,
		AutoStart:     false,
	}
}

// Validate 检查配置是否可用。返回的错误信息会直接显示给用户，所以写成人话。
func (c Config) Validate() error {
	if c.WorkMinutes < MinWorkMinutes || c.WorkMinutes > MaxWorkMinutes {
		return fmt.Errorf("工作时长必须在 %d 到 %d 分钟之间，当前是 %d", MinWorkMinutes, MaxWorkMinutes, c.WorkMinutes)
	}
	if c.BreakMinutes < MinBreakMinutes || c.BreakMinutes > MaxBreakMinutes {
		return fmt.Errorf("休息时长必须在 %d 到 %d 分钟之间，当前是 %d", MinBreakMinutes, MaxBreakMinutes, c.BreakMinutes)
	}
	if c.PrewarnSecond < 0 || c.PrewarnSecond > MaxPrewarnSecond {
		return fmt.Errorf("提前提示必须在 0 到 %d 秒之间，当前是 %d", MaxPrewarnSecond, c.PrewarnSecond)
	}
	if c.IdleResetMin < 0 || c.IdleResetMin > MaxIdleMinutes {
		return fmt.Errorf("空闲豁免必须在 0 到 %d 分钟之间，当前是 %d", MaxIdleMinutes, c.IdleResetMin)
	}
	return nil
}

// HasPassword 表示是否已经设过密码。没密码就等于没锁，所以启动时会强制补设。
func (c Config) HasPassword() bool {
	return c.PasswordHash != "" && c.PasswordSalt != ""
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
