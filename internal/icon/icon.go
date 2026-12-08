// Package icon 画程序自己的图标，并打包成 Windows 的 .ico 文件。
//
// 这里只有纯计算和字节拼装，不碰任何系统接口，所以在 Linux 上也能跑，
// 生成 exe 图标这一步不需要 Windows。
package icon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Sizes 是打进 exe 图标里的尺寸集合。
//
// 每个尺寸都有具体用途，少一个就会在某个地方糊：
//   - 16/24：任务栏、标题栏、小图标视图
//   - 32：默认视图、托盘
//   - 48：中图标视图
//   - 64：大图标视图
//   - 256：超大图标视图、文件属性页
var Sizes = []int{16, 24, 32, 48, 64, 256}

// DirSize 是 .ico 文件头（6 字节）加一张图的目录项（16 字节）。
// 图像数据本身紧跟在这之后。
const DirSize = 6 + 16

// 图标配色。
var (
	blue  = [3]float64{0x2F, 0x6F, 0xEB} // 还剩很多
	green = [3]float64{0x1F, 0x9E, 0x5A} // 休息中
	amber = [3]float64{0xE8, 0x9B, 0x12} // 快该休息了
	// 「已经走掉」的那圈压得很暗：Windows 任务栏是深色底，
	// 暗环会融进背景，只剩亮的那段弧看得见 —— 这才是进度条该有的样子。
	// 用中等灰的话亮度和蓝太接近，一眼分不出哪段是「还剩」。
	gray  = [3]float64{0x3C, 0x3C, 0x3C}
	white = [3]float64{0xFF, 0xFF, 0xFF}
)

// RingState 决定环的颜色，让眼睛扫一下就知道现在是什么状态。
type RingState int

const (
	// RingWork 工作中：蓝环，剩得越少逆时针缩得越多。
	RingWork RingState = iota
	// RingBreak 休息中：绿环，固定画满。
	RingBreak
	// RingPaused 已暂停或不在工作时段：灰环，固定画满一格表示「没在走」。
	RingPaused
)

// warnBelow 是「快到点了」的阈值：剩余低于这个比例换成琥珀色。
const warnBelow = 0.15

// Draw 画出一张 size×size 的图标：蓝色实心圆底 + 两根白竖杠。
// 用在 exe 图标和窗口图标上 —— 那些地方要的是一个稳定的标志，不是实时进度。
//
// 为什么不用环形：环是托盘上表进度用的，标题栏和任务栏要是也用环，
// 两者长得一样，用户分不清哪个是「程序」、哪个是「还剩多少时间」。
// 实心圆底一眼就能认出来是个应用的标志。
func Draw(size int) []byte {
	if size <= 0 {
		size = 32
	}
	// 尺寸越小采样越密，圆的边缘才不会有台阶。
	ss := 4
	switch {
	case size <= 20:
		ss = 16
	case size <= 32:
		ss = 8
	}

	s := float64(size)
	cx, cy := s/2, s/2
	// 留一点边，实心圆贴着画布边缘会有被切掉的感觉。
	radius := s/2 - s*0.04

	// 两根竖杠的尺寸。小尺寸按整像素排（左杠 1 列、空 1 列、右杠 1 列），
	// 大尺寸按比例。理由和环形那版一样：1 像素宽的条经过超采样平均后
	// 只会变成半透明的灰，反而糊。
	barW := s * 0.11
	barH := s * 0.32
	barGap := s * 0.08
	smallColA, smallColB := -1, -1
	if size < 24 {
		mid := math.Round(cx)
		smallColA, smallColB = int(mid)-1, int(mid)+1
	}
	barLeft, barRight := cx-barGap/2-barW, cx+barGap/2
	barTop := cy - barH/2

	px := make([]byte, size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var hits int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/float64(ss)
					fy := float64(y) + (float64(sy)+0.5)/float64(ss)
					if math.Hypot(fx-cx, fy-cy) <= radius {
						hits++
					}
				}
			}
			alpha := float64(hits) / float64(ss*ss)
			rr, gg, bb := blue[0], blue[1], blue[2]

			onBar := false
			if size < 24 {
				inX := x == smallColA || x == smallColB
				inY := y >= int(barTop) && y < int(barTop+barH+0.5)
				onBar = inX && inY
			} else {
				fx := float64(x) + 0.5
				fy := float64(y) + 0.5
				inY := fy >= barTop && fy <= barTop+barH
				inX := (fx >= barLeft && fx <= barLeft+barW) || (fx >= barRight && fx <= barRight+barW)
				onBar = inX && inY
			}
			if onBar {
				rr, gg, bb = white[0], white[1], white[2]
				alpha = 1
			}
			if alpha <= 0 {
				continue
			}
			i := (y*size + x) * 4
			px[i+0] = byte(bb)
			px[i+1] = byte(gg)
			px[i+2] = byte(rr)
			px[i+3] = byte(alpha * 255)
		}
	}
	return px
}

// DrawRing 画环形进度条：remaining 是「还剩多少」（0 到 1），
// 剩余那段按 state 上色，已经走掉的那段是灰的。
//
// 环从 12 点方向顺时针画。用 4×4（小尺寸 8×8）超采样，边缘不会有锯齿。
func DrawRing(size int, remaining float64, state RingState) []byte {
	if size <= 0 {
		size = 32
	}
	if remaining < 0 {
		remaining = 0
	}
	if remaining > 1 {
		remaining = 1
	}
	// 小尺寸下环很窄（16px 的环只有 2~3 像素宽），采样点少了边缘就是台阶，
	// 所以尺寸越小采样越密。32px 以上 4×4 已经够，再密只是白费 CPU。
	ss := 4
	switch {
	case size <= 20:
		ss = 16
	case size <= 32:
		ss = 8
	}

	// 环的粗细：小图标上太细就看不见了，所以按尺寸夹一个范围。
	// 但 24px 以下要故意画薄一点：环内的洞就那么几像素，
	// 环占得越多，中间越没地方放两根竖杠。
	thick := float64(size) * 0.17
	if size < 24 {
		thick = float64(size) * 0.13
	}
	if thick < 1.8 {
		thick = 1.8
	}
	cx, cy := float64(size)/2, float64(size)/2
	outer := float64(size)/2 - float64(size)*0.04
	inner := outer - thick
	if inner < 0.5 {
		inner = 0.5
	}

	// 剩余部分的颜色。
	fill := blue
	switch state {
	case RingBreak:
		fill = green
	case RingPaused:
		fill = gray
	default:
		if remaining <= warnBelow {
			fill = amber
		}
	}

	// 中心那两根竖杠。所有尺寸都画 —— 这是「标志」和「进度环」唯一的区别。
	// 小图标上就算糊一点也得画：不画的话剩下的空心圈跟托盘那个进度环
	// 长得一模一样，用户分不出哪个是程序、哪个是剩余时间。
	//
	// 小尺寸不能照搬大尺寸的比例。16px 时按比例算出来的杠只有 1.4 像素宽、
	// 间距不到 1 像素，两根杠的边界会落在同一个像素上，糊成一坨。
	// 所以 24px 以下改用整像素排布：左杠占 1 列、空 1 列、右杠占 1 列。
	s := float64(size)
	barW := s * 0.09
	barH := s * 0.20
	barGap := s * 0.06
	barLeft, barRight := cx-barGap/2-barW, cx+barGap/2
	// 小尺寸下两根竖杠占哪两列，提前算好给绘制用（见下面的整像素分支）。
	smallBarColA, smallBarColB := -1, -1
	if size < 24 {
		barH = s * 0.26
		barW = 1
		barGap = 1
		// 以图标中心所在的那一列为界，左右各挪一列，中间空出来的那一列是缝。
		mid := math.Round(cx)
		barLeft = mid - 1.5
		barRight = mid + 0.5
		smallBarColA, smallBarColB = int(mid)-1, int(mid)+1
	}
	barTop := cy - barH/2

	px := make([]byte, size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var hits int
			var rr, gg, bb float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(x) + (float64(sx)+0.5)/float64(ss)
					fy := float64(y) + (float64(sy)+0.5)/float64(ss)
					dx, dy := fx-cx, fy-cy
					dist := math.Hypot(dx, dy)
					if dist > outer || dist < inner {
						continue
					}
					hits++
					// 角度：0 在 12 点方向，顺时针增加。
					ang := math.Atan2(dx, -dy) / (2 * math.Pi)
					if ang < 0 {
						ang += 1
					}
					if ang < remaining {
						rr += fill[0]
						gg += fill[1]
						bb += fill[2]
					} else {
						rr += gray[0]
						gg += gray[1]
						bb += gray[2]
					}
				}
			}
			var alpha float64
			if hits > 0 {
				alpha = float64(hits) / float64(ss*ss)
				rr /= float64(hits)
				gg /= float64(hits)
				bb /= float64(hits)
			}
			// 中心竖杠压在最上面。
			//
			// 小尺寸走另一条路：不参与超采样，按「这一列/行是不是杠」直接定。
			// 1 像素宽的条经过超采样平均后只会得到半灰，反而糊；
			// 直接按整像素填，才能保证两根杠各自是实色、中间的缝是干净的。
			onBar := false
			if size < 24 {
				inBarX := x == smallBarColA || x == smallBarColB
				inBarY := y >= int(barTop) && y < int(barTop+barH+0.5)
				onBar = inBarX && inBarY
			} else {
				var barHits int
				for sy := 0; sy < ss; sy++ {
					for sx := 0; sx < ss; sx++ {
						fx := float64(x) + (float64(sx)+0.5)/float64(ss)
						fy := float64(y) + (float64(sy)+0.5)/float64(ss)
						if fy < barTop || fy > barTop+barH {
							continue
						}
						if (fx >= barLeft && fx <= barLeft+barW) || (fx >= barRight && fx <= barRight+barW) {
							barHits++
						}
					}
				}
				if barHits > 0 {
					mix := float64(barHits) / float64(ss*ss)
					rr = rr*(1-mix) + white[0]*mix
					gg = gg*(1-mix) + white[1]*mix
					bb = bb*(1-mix) + white[2]*mix
					if mix > alpha {
						alpha = mix
					}
				}
			}
			if onBar {
				rr, gg, bb = white[0], white[1], white[2]
				alpha = 1
			}
			if alpha <= 0 {
				continue
			}
			i := (y*size + x) * 4
			px[i+0] = byte(bb)
			px[i+1] = byte(gg)
			px[i+2] = byte(rr)
			px[i+3] = byte(alpha * 255)
		}
	}
	return px
}

// DIB 返回 Windows 要的那块位图数据：BITMAPINFOHEADER + 像素 + 透明掩码。
//
// 这是系统接口真正吃的格式。注意它不是完整的 .ico 文件 ——
// 把整个 .ico 喂给系统建图标会返回空句柄，托盘上就什么都看不到。
func DIB(size int) []byte {
	return DIRicon(size, Draw(size))
}

// DIRring 和 DIB 一样，只是画的是环形进度。托盘每秒刷新用它。
func DIRring(size int, remaining float64, state RingState) []byte {
	if size <= 0 {
		size = 32
	}
	return DIRicon(size, DrawRing(size, remaining, state))
}

// DIRicon 把一份 size×size 的 BGRA 像素包成 Windows 图标要的位图数据。
// px 必须是自上而下排的（和 Draw 的返回一致）。
func DIRicon(size int, px []byte) []byte {
	if size <= 0 {
		size = 32
	}
	const biSize = 40
	maskRow := ((size + 31) / 32) * 4 // 1bpp 掩码每行按 4 字节对齐
	buf := make([]byte, biSize+size*size*4+maskRow*size)
	le := binary.LittleEndian

	le.PutUint32(buf[0:], biSize)
	le.PutUint32(buf[4:], uint32(size))
	// 高度写两倍：颜色区和高亮掩码区各占一份，这是图标位图的老规矩。
	le.PutUint32(buf[8:], uint32(size*2))
	le.PutUint16(buf[12:], 1)  // 平面数
	le.PutUint16(buf[14:], 32) // 每像素位数
	le.PutUint32(buf[16:], 0)  // BI_RGB，不压缩
	le.PutUint32(buf[20:], uint32(size*size*4))

	// DIB 的行是倒着存的（左下角优先），要翻过来。
	base := biSize
	for y := 0; y < size; y++ {
		src := (size - 1 - y) * size * 4
		copy(buf[base+y*size*4:], px[src:src+size*4])
	}

	// 透明掩码必须照着 alpha 写，不能留 0。
	//
	// 掩码是 1 位黑白的：1 = 这块地方不画（透明），0 = 画。
	// 留全 0 的意思是「每个像素都画」—— 等于告诉系统图标是个实心方块。
	// 32 位图标理论上该看 alpha 通道，但任务栏在用旧式路径渲染或者缩放时
	// 会退回读掩码，于是透明区域被画成黑边，看起来就是锯齿和脏边。
	maskBase := base + size*size*4
	for y := 0; y < size; y++ {
		srcRow := y * size * 4 // px 是自上而下，掩码也是自上而下按位填
		for x := 0; x < size; x++ {
			if px[srcRow+x*4+3] < 128 {
				// 该像素基本透明：掩码置 1。每行最左边的像素对应最高位。
				buf[maskBase+y*maskRow+x/8] |= 1 << uint(7-x%8)
			}
		}
	}
	return buf
}

// ICO 把若干尺寸打包成一个 .ico 文件。尺寸按从小到大排列，方便系统挑。
//
// 256×256 用 PNG 压缩存：这是 Vista 之后的通行做法，未压缩的那张要 256 KB。
// 小尺寸用未压缩位图，兼容性最好。
func ICO(sizes []int) []byte {
	if len(sizes) == 0 {
		sizes = Sizes
	}
	// 目录项必须按尺寸有序，顺便去掉重复。
	sizes = normalize(sizes)

	images := make([][]byte, len(sizes))
	for i, s := range sizes {
		if s >= 256 {
			images[i] = pngBytes(s)
		} else {
			images[i] = DIB(s)
		}
	}

	headerSize := 6 + 16*len(sizes)
	total := headerSize
	for _, img := range images {
		total += len(img)
	}

	buf := make([]byte, total)
	le := binary.LittleEndian
	// ICONDIR
	le.PutUint16(buf[0:], 0) // 保留字段
	le.PutUint16(buf[2:], 1) // 1 = 图标
	le.PutUint16(buf[4:], uint16(len(sizes)))

	offset := headerSize
	for i, s := range sizes {
		e := 6 + i*16
		// 目录项里宽高各一个字节，写 0 表示 256。
		if s >= 256 {
			buf[e+0], buf[e+1] = 0, 0
		} else {
			buf[e+0], buf[e+1] = byte(s), byte(s)
		}
		buf[e+2] = 0                // 调色板颜色数，真彩色写 0
		buf[e+3] = 0                // 保留
		le.PutUint16(buf[e+4:], 1)  // 平面数
		le.PutUint16(buf[e+6:], 32) // 每像素位数
		le.PutUint32(buf[e+8:], uint32(len(images[i])))
		le.PutUint32(buf[e+12:], uint32(offset))
		copy(buf[offset:], images[i])
		offset += len(images[i])
	}
	return buf
}

// ICOOne 只打包一个尺寸。托盘用不到，测试和临时排查方便。
func ICOOne(size int) []byte { return ICO([]int{size}) }

// pngBytes 把某个尺寸压成 PNG。
func pngBytes(size int) []byte {
	px := Draw(size)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			// Draw 出来是 BGRA，NRGBA 要的是 RGBA，这里顺手换序。
			img.SetNRGBA(x, y, colorFromBGRA(px[i], px[i+1], px[i+2], px[i+3]))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		// 理论上不会失败（只是写内存）。真失败就返回空，
		// 上层会得到一个没有大图的图标，小尺寸照样能用。
		return nil
	}
	return b.Bytes()
}

// normalize 排序并去重，把非法尺寸剔掉。
func normalize(sizes []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(sizes))
	for _, s := range sizes {
		if s <= 0 || s > 256 || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	// 尺寸就这几个，插入排序足够。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// colorFromBGRA 把 BGRA 四字节转成 color.NRGBA，单独抽出来免得在循环里塞一大堆字段。
func colorFromBGRA(b, g, r, a byte) color.NRGBA {
	return color.NRGBA{R: r, G: g, B: b, A: a}
}

// PNG 把某个尺寸的画成 PNG 字节流。
// 给界面上要「图片资源」的地方用（比如界面库要求传一张图当窗口图标）。
func PNG(size int) []byte { return pngBytes(size) }

// ICOOneRing 只打一个尺寸的环形进度图标，供预览和排查用。
func ICOOneRing(size int, remaining float64, state RingState) []byte {
	dib := DIRring(size, remaining, state)
	le := binary.LittleEndian
	buf := make([]byte, DirSize+len(dib))
	le.PutUint16(buf[0:], 0)
	le.PutUint16(buf[2:], 1)
	le.PutUint16(buf[4:], 1)
	if size >= 256 {
		buf[6], buf[7] = 0, 0
	} else {
		buf[6], buf[7] = byte(size), byte(size)
	}
	le.PutUint16(buf[10:], 1)
	le.PutUint16(buf[12:], 32)
	le.PutUint32(buf[14:], uint32(len(dib)))
	le.PutUint32(buf[18:], DirSize)
	copy(buf[DirSize:], dib)
	return buf
}
