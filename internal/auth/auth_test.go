package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashAndVerify(t *testing.T) {
	hash, salt, iter, err := Hash("hunter2")
	if err != nil {
		t.Fatalf("哈希失败：%v", err)
	}
	if iter != Iterations {
		t.Fatalf("迭代次数应该是 %d，实际 %d", Iterations, iter)
	}
	if !Verify("hunter2", hash, salt, iter) {
		t.Fatal("正确的密码应该通过校验")
	}
	if Verify("hunter3", hash, salt, iter) {
		t.Fatal("错误的密码不该通过校验")
	}
	if strings.Contains(hash, "hunter2") {
		t.Fatal("哈希串里不能出现明文密码")
	}
}

func TestHashUsesRandomSalt(t *testing.T) {
	h1, s1, _, err := Hash("samepassword")
	if err != nil {
		t.Fatal(err)
	}
	h2, s2, _, err := Hash("samepassword")
	if err != nil {
		t.Fatal(err)
	}
	if s1 == s2 {
		t.Fatal("两次哈希应该用不同的随机盐")
	}
	if h1 == h2 {
		t.Fatal("同样的密码配不同的盐应该得到不同的哈希")
	}
}

func TestHashRejectsShortPassword(t *testing.T) {
	if _, _, _, err := Hash("abc"); err == nil {
		t.Fatal("3 位密码应该被拒绝")
	}
	if _, _, _, err := Hash(""); err == nil {
		t.Fatal("空密码应该被拒绝")
	}
	if _, _, _, err := Hash("abcd"); err != nil {
		t.Fatalf("4 位密码应该被接受，却报了 %v", err)
	}
}

func TestVerifyRejectsGarbage(t *testing.T) {
	cases := []struct {
		name, hash, salt string
		iter             int
	}{
		{"空哈希", "", "c2FsdA==", Iterations},
		{"空盐", "aGFzaA==", "", Iterations},
		{"迭代为0", "aGFzaA==", "c2FsdA==", 0},
		{"哈希不是base64", "!!!", "c2FsdA==", Iterations},
		{"盐不是base64", "aGFzaA==", "!!!", Iterations},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if Verify("whatever", c.hash, c.salt, c.iter) {
				t.Fatal("坏掉的凭据不该让任何密码通过")
			}
		})
	}
}

func TestLimiterBackoff(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	var l Limiter

	// 前两次失败不罚，避免手滑之后要干等。
	if wait := l.RecordFailure(base); wait != 0 {
		t.Fatalf("第一次失败不该有等待，实际 %v", wait)
	}
	if wait := l.RecordFailure(base); wait != 0 {
		t.Fatalf("第二次失败不该有等待，实际 %v", wait)
	}
	if wait := l.RecordFailure(base); wait != 5*time.Second {
		t.Fatalf("第三次失败应该等 5 秒，实际 %v", wait)
	}
	if got := l.Waited(base); got != 5*time.Second {
		t.Fatalf("等待期内应该报 5 秒，实际 %v", got)
	}
	if got := l.Waited(base.Add(5 * time.Second)); got != 0 {
		t.Fatalf("等够时间后应该放行，实际还要 %v", got)
	}
	if wait := l.RecordFailure(base); wait != 5*time.Second {
		t.Fatalf("第四次失败应该等 5 秒，实际 %v", wait)
	}
	if wait := l.RecordFailure(base); wait != 30*time.Second {
		t.Fatalf("第五次失败应该等 30 秒，实际 %v", wait)
	}
	if wait := l.RecordFailure(base); wait != 2*time.Minute {
		t.Fatalf("第六次失败应该等 2 分钟，实际 %v", wait)
	}
	// 再错也不该无限增长，一直按最后一档算。
	if wait := l.RecordFailure(base); wait != 2*time.Minute {
		t.Fatalf("继续失败应该保持 2 分钟，实际 %v", wait)
	}
	if l.Fails() != 7 {
		t.Fatalf("失败次数应该是 7，实际 %d", l.Fails())
	}
}

func TestLimiterReset(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	var l Limiter
	for i := 0; i < 3; i++ {
		l.RecordFailure(base)
	}
	if l.Waited(base) == 0 {
		t.Fatal("连错三次之后应该处于等待期")
	}
	l.Reset()
	if got := l.Waited(base); got != 0 {
		t.Fatalf("重置之后不该再等待，实际 %v", got)
	}
	if l.Fails() != 0 {
		t.Fatalf("重置之后失败次数应该归零，实际 %d", l.Fails())
	}
}
