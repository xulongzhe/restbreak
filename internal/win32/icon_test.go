//go:build windows

package win32

import "testing"

// 这组测试只留「系统到底认不认」这一条。
//
// 图标数据的格式（ICO 结构、DIB 头）挪到 internal/icon 里测了，
// 那边不需要 Windows，跑得快，也能在 CI 的 Linux 机器上跑。
// 但「格式对」不等于「系统收」—— 之前踩过这个坑：把整个 .ico 文件喂进去，
// 文件本身合法，系统却返回空句柄，托盘一片空白。所以这里必须真调一次系统接口。

// TestMakeTrayIconReturnsHandle 直接问系统「这个图标能不能用」。
func TestMakeTrayIconReturnsHandle(t *testing.T) {
	ico, owned := MakeTrayIcon(32)
	if ico == 0 {
		t.Fatal("系统没能建出托盘图标，句柄是 0 —— 托盘会一片空白")
	}
	if owned {
		DestroyIcon(ico)
	}
}

// TestMakeTrayIconSizeZeroStillWorks 参数不合法时也不能让程序没有图标可用。
func TestMakeTrayIconSizeZeroStillWorks(t *testing.T) {
	ico, owned := MakeTrayIcon(0) // 0 会退回默认尺寸
	if ico == 0 {
		t.Fatal("尺寸参数为 0 时也应该拿到一个能用的图标")
	}
	if owned {
		DestroyIcon(ico)
	}
}

// TestCreateIconFromGarbageReturnsZero 确认坏数据会失败。
//
// 这条是反向验证：如果这个接口对任何垃圾都返回非 0，那上面两条测试就形同虚设，
// 之前那个「整个 .ico 喂进去」的 bug 也永远测不出来。
func TestCreateIconFromGarbageReturnsZero(t *testing.T) {
	if h := CreateIconFromResourceEx([]byte{1, 2, 3, 4, 5, 6, 7, 8}); h != 0 {
		DestroyIcon(h)
		t.Fatal("垃圾数据不该建出图标，接口行为变了，上限测试需要重新审视")
	}
}
