//go:build !windows

// 这个程序只做 Windows 桌面的事（截屏、置顶窗口、键盘钩子、托盘），
// 在其他系统上编译是为了让 go vet / go test 能跑，实际不干活。
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "休息提醒只能在 Windows 上运行。")
	os.Exit(1)
}
