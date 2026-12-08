//go:build windows

package win32

import "github.com/xulongzhe/restbreak/internal/icon"

// MakeTrayIcon 现场画一个托盘图标：蓝色圆底 + 两根白色竖杠（暂停/休息的意思）。
// 好处是这个图标和 exe 上那个是同一份代码画的，不会两边不一致。
//
// 返回的句柄如果是自己建的，调用方负责 DestroyIcon；退回系统自带图标时不能销毁它，
// 所以同时返回 owned 告诉调用方这个句柄归不归自己管。
func MakeTrayIcon(size int) (ico HICON, owned bool) {
	if size <= 0 {
		size = 32
	}
	// 系统要的是图标里的「图像数据」，不是完整的 .ico 文件。
	// 完整 .ico 前面有文件头（目录项之后才是图像），整块喂进去会被当成坏的位图头，
	// 返回 0 —— 托盘就什么也显示不出来。
	if h := CreateIconFromResourceEx(icon.DIB(size)); h != 0 {
		return h, true
	}
	// 自建图标失败也要有东西显示：退回系统自带的应用程序图标。
	// 托盘少个图标用户还能用菜单，托盘空着程序就彻底失联了。
	if h := LoadIcon(IDI_APPLICATION); h != 0 {
		return h, false
	}
	return 0, false
}

// LoadAppIcon 取标题栏、任务栏用的那个程序图标。
//
// 这里必须按「小图标」的真实尺寸去取，不能用 LoadIcon 抓整容量的大图：
// 256×256 的图缩到标题栏那十几像素，系统是临时算的，边缘全是台阶。
// 交给系统的尺寸越接近它要用的尺寸，画出来越干净。
//
// 返回的句柄由系统托管，不用也不该销毁。
func LoadAppIcon(size int) HICON {
	if size <= 0 {
		size = TrayIconSize()
	}
	// 资源号 1 是 assets/app.rc 里写死的。
	if h := LoadIconSized(MakeIntResource(appIconResourceID), size); h != 0 {
		return h
	}
	if h, owned := MakeTrayIcon(size); owned {
		return h
	}
	return 0
}

// appIconResourceID 是 exe 里图标的资源号，必须和 assets/app.rc 保持一致。
const appIconResourceID = 1

// TrayIconSize 问系统托盘图标该画多大。
//
// 这个程序声明了每显示器 DPI 感知，所以系统返回的是当前缩放下的真实像素尺寸：
// 100% 缩放是 16，125% 是 20，150% 是 24，200% 是 32。
//
// 按这个尺寸 1:1 画出来，系统就不需要缩放，边缘才是干净的 ——
// 之前固定画 32×32 再让系统缩到 16，非整数比缩放会出锯齿。
func TrayIconSize() int {
	n := int(GetSystemMetrics(SM_CXSMICON))
	if n < 16 {
		n = 16
	}
	if n > 64 {
		n = 64
	}
	return n
}

// MakeTrayRing 画一个带环形进度的托盘图标。
// remaining 是「还剩多少」（0 到 1），state 决定颜色。
func MakeTrayRing(size int, remaining float64, state icon.RingState) HICON {
	if size <= 0 {
		size = 32
	}
	if h := CreateIconFromResourceSize(icon.DIRring(size, remaining, state), size); h != 0 {
		return h
	}
	if h, _ := MakeTrayIcon(size); h != 0 {
		return h
	}
	return 0
}
