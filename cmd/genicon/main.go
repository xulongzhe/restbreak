// Command genicon 生成程序图标文件。
//
// 图标不是手画的图片，而是用代码算出来的（和托盘图标同一份画法），
// 所以仓库里不需要保存设计源文件，改颜色改形状都只改 internal/icon 里的几行。
//
// 用法：go run ./cmd/genicon -o assets/app.ico
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/xulongzhe/restbreak/internal/icon"
)

func main() {
	out := flag.String("o", "assets/app.ico", "输出的 .ico 文件路径")
	flag.Parse()

	data := icon.ICO(icon.Sizes)
	if len(data) == 0 {
		fmt.Fprintln(os.Stderr, "生成图标失败：结果为空")
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "建目录失败：%v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "写文件失败：%v\n", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s（%d 字节，尺寸 %v）\n", *out, len(data), icon.Sizes)
}
