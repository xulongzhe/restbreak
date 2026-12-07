// Package auth 负责密码哈希与试错退避。只存哈希，不存明文。
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"
)

// Iterations 是 PBKDF2 的迭代次数。20 万次在现代机器上约 100 毫秒，
// 用户感觉不到，但暴力猜密码的成本被抬高到没意义。
const Iterations = 200_000

// KeyLen 是派生密钥长度（字节）。
const KeyLen = 32

// MinPasswordLen 是密码最短长度。空密码等于没锁，所以硬性拒绝。
const MinPasswordLen = 4

// ErrPasswordTooShort 表示密码太短。
var ErrPasswordTooShort = errors.New("密码至少需要 4 位")

// Hash 生成随机盐并派生哈希。盐和哈希都用 base64 存成字符串，方便写进 JSON。
func Hash(password string) (hashB64, saltB64 string, iterations int, err error) {
	if len([]rune(password)) < MinPasswordLen {
		return "", "", 0, ErrPasswordTooShort
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", "", 0, err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, Iterations, KeyLen)
	if err != nil {
		return "", "", 0, err
	}
	return base64.StdEncoding.EncodeToString(key),
		base64.StdEncoding.EncodeToString(salt),
		Iterations, nil
}

// Verify 校验密码。用常数时间比较，避免按字节猜时间差。
func Verify(password, hashB64, saltB64 string, iterations int) bool {
	if hashB64 == "" || saltB64 == "" || iterations <= 0 {
		return false
	}
	want, err := base64.StdEncoding.DecodeString(hashB64)
	if err != nil {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// 退避阶梯：第 n 次错之后的等待时间。前两次不罚，免得手滑就等着。
// 下标是「第几次失败」，所以第 1、2 次都是 0。
var backoffSteps = []time.Duration{
	0,
	0,
	0,
	5 * time.Second,
	5 * time.Second,
	30 * time.Second,
	2 * time.Minute,
}

// Limiter 挡住连按猜测。纯逻辑，时间由调用方喂进来，方便测试。
type Limiter struct {
	fails    int
	lockedTo time.Time
}

// RecordFailure 记录一次失败，返回需要等待多久才能再试。
func (l *Limiter) RecordFailure(now time.Time) time.Duration {
	l.fails++
	if l.fails >= len(backoffSteps) {
		// 超过阶梯长度就一直按最后一档等，不封死，也不无限增长。
		l.lockedTo = now.Add(backoffSteps[len(backoffSteps)-1])
		return backoffSteps[len(backoffSteps)-1]
	}
	wait := backoffSteps[l.fails]
	if wait > 0 {
		l.lockedTo = now.Add(wait)
	}
	return wait
}

// Waited 返回还要等多久；0 表示现在就能试。
func (l *Limiter) Waited(now time.Time) time.Duration {
	if l.lockedTo.IsZero() || !now.Before(l.lockedTo) {
		return 0
	}
	return l.lockedTo.Sub(now)
}

// Reset 在密码校验成功后清空计数。
func (l *Limiter) Reset() {
	l.fails = 0
	l.lockedTo = time.Time{}
}

// Fails 返回当前连续失败次数，供测试和日志使用。
func (l *Limiter) Fails() int { return l.fails }
