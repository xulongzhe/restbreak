//go:build windows

// 休息提醒：到点把屏幕「冻结」在当前画面上，逼人离开椅子歇一会儿。
// 冻结原理是截屏加一层置顶全屏窗口，不是真的锁屏，桌面本身没有任何改动。
package main

import (
	"os"

	"github.com/xulongzhe/restbreak/internal/winui"
)

func main() {
	os.Exit(winui.Run())
}
