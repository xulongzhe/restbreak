package icon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"math"
	"testing"
)

// 这组测试盯的是图标数据格式。
//
// 之前踩过的坑：把整个 .ico 文件喂给系统建图标，系统要的是文件里的图像数据，
// 结果图标句柄是 0，托盘图标加不上，程序在跑但用户完全找不到入口。
// 那一次在 Wine 里测不出来（Wine 收下了空图标），所以格式必须在这里锁死。

func TestICOLayoutIsValid(t *testing.T) {
	data := ICOOne(32)
	if len(data) < DirSize {
		t.Fatalf("图标数据太短：%d 字节", len(data))
	}
	le := binary.LittleEndian
	if r := le.Uint16(data[0:]); r != 0 {
		t.Fatalf("ICONDIR 保留字段应该是 0，实际 %d", r)
	}
	if typ := le.Uint16(data[2:]); typ != 1 {
		t.Fatalf("类型应该是 1（图标），实际 %d", typ)
	}
	if count := le.Uint16(data[4:]); count != 1 {
		t.Fatalf("应该只含 1 张图，实际 %d", count)
	}
	if w := data[6]; w != 32 {
		t.Fatalf("目录项宽度应该是 32，实际 %d", w)
	}
	if h := data[7]; h != 32 {
		t.Fatalf("目录项高度应该是 32，实际 %d", h)
	}
	if planes := le.Uint16(data[10:]); planes != 1 {
		t.Fatalf("平面数应该是 1，实际 %d", planes)
	}
	if bits := le.Uint16(data[12:]); bits != 32 {
		t.Fatalf("位深应该是 32，实际 %d", bits)
	}
	// 目录项声明的长度和偏移必须和实际一致，否则系统会按错的位置去读。
	size := le.Uint32(data[14:])
	offset := le.Uint32(data[18:])
	if int(offset) != DirSize {
		t.Fatalf("图像数据应该从第 %d 字节开始，实际声明为 %d", DirSize, offset)
	}
	if int(offset)+int(size) != len(data) {
		t.Fatalf("偏移 %d + 长度 %d 应该正好等于总长 %d", offset, size, len(data))
	}
}

func TestDIBHeader(t *testing.T) {
	// 交给系统建托盘图标的就是这一块，不是整个 .ico 文件。
	dib := DIB(32)
	le := binary.LittleEndian
	if biSize := le.Uint32(dib[0:]); biSize != 40 {
		t.Fatalf("应该以 40 字节的 BITMAPINFOHEADER 开头，实际 %d", biSize)
	}
	if w := le.Uint32(dib[4:]); w != 32 {
		t.Fatalf("位图宽度应该是 32，实际 %d", w)
	}
	// 高度必须是两倍：颜色区 + 透明掩码区各一份。
	if h := le.Uint32(dib[8:]); h != 64 {
		t.Fatalf("位图高度应该是 64（两倍），实际 %d", h)
	}
	if planes := le.Uint16(dib[12:]); planes != 1 {
		t.Fatalf("平面数应该是 1，实际 %d", planes)
	}
	if bits := le.Uint16(dib[14:]); bits != 32 {
		t.Fatalf("位深应该是 32，实际 %d", bits)
	}
	// 总长度 = 头 + 像素 + 掩码。少算掩码区系统会读到越界。
	maskRow := ((32 + 31) / 32) * 4
	want := 40 + 32*32*4 + maskRow*32
	if len(dib) != want {
		t.Fatalf("DIB 应该是 %d 字节，实际 %d", want, len(dib))
	}
}

func TestDIBRowsAreFlipped(t *testing.T) {
	// 图标位图是左下角优先，和屏幕上看到的上下相反。
	// 写反了图标会上下颠倒 —— 一个圆上下颠倒看不出来，
	// 但两根竖杠的位置能看出来，这里用顶点像素验证。
	dib := DIB(32)
	base := 40
	// DIB 的第一行对应图像的最后一行（y=31），那一行只有极少数像素不透明。
	total := 0
	for i := 0; i < 32; i++ {
		if dib[base+i*4+3] > 0 {
			total++
		}
	}
	// 最底下一行最多只有圆周附近几个像素，绝不可能是整行实心。
	if total > 8 {
		t.Fatalf("DIB 第一行不透明像素太多（%d 个），行序可能没翻过来", total)
	}
}

func TestDrawHasVisiblePixels(t *testing.T) {
	px := Draw(32)
	opaque := 0
	for i := 0; i < 32*32; i++ {
		if px[i*4+3] > 0 {
			opaque++
		}
	}
	if opaque == 0 {
		t.Fatal("整个图标全透明，托盘上会看不见")
	}
	if opaque == 32*32 {
		t.Fatal("整个图标全不透明，圆形背景外面应该有透明区域")
	}
	// 实心圆底：圆心必须是填满的（这里取不到圆心是因为有可能正压在竖杠上，
	// 所以取圆心稍偏左的位置，避开中间那两根杠）。
	if a := px[(16*32+11)*4+3]; a != 255 {
		t.Fatalf("实心圆底应该是填满的，圆心附近 alpha=%d", a)
	}
	// 四个角必须完全透明，否则在托盘上就是个难看的方块。
	for _, p := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}} {
		if a := px[(p[1]*32+p[0])*4+3]; a != 0 {
			t.Fatalf("角落 (%d,%d) 应该透明，实际 alpha=%d", p[0], p[1], a)
		}
	}
}

func TestDrawBarsAreWhite(t *testing.T) {
	// 两根竖杠应该是白的，圆底是蓝的。
	// 取左边那根杠的中间，和圆内靠左的纯底色对比。
	px := Draw(32)
	at := func(x, y int) (byte, byte, byte) {
		i := (y*32 + x) * 4
		return px[i+2], px[i+1], px[i] // BGRA → RGB
	}
	// (14,16) 落在左杠中心，(6,16) 落在环的左边上。
	r, g, b := at(14, 16)
	if r < 200 || g < 200 || b < 200 {
		t.Fatalf("左杠应该是白色，实际 RGB=(%d,%d,%d)", r, g, b)
	}
	r2, g2, b2 := at(6, 16)
	if b2 < 150 || r2 > 120 {
		t.Fatalf("环上应该是蓝色，实际 RGB=(%d,%d,%d)", r2, g2, b2)
	}
}

func TestAllSizesGenerate(t *testing.T) {
	// 每个尺寸都要能生成，且 DIB 头里写的宽度要对得上。
	for _, size := range []int{16, 24, 32, 48, 64, 256} {
		dib := DIB(size)
		le := binary.LittleEndian
		if got := le.Uint32(dib[4:]); int(got) != size {
			t.Fatalf("%d 尺寸的 DIB 宽度写成了 %d", size, got)
		}
		px := Draw(size)
		if len(px) != size*size*4 {
			t.Fatalf("%d 尺寸的像素数量不对：%d", size, len(px))
		}
	}
}

func TestMultiSizeICO(t *testing.T) {
	sizes := []int{256, 16, 48, 32} // 故意乱序，函数内部应该排好
	data := ICO(sizes)
	le := binary.LittleEndian
	if count := le.Uint16(data[4:]); count != 4 {
		t.Fatalf("应该有 4 张图，实际 %d", count)
	}
	// 目录项必须按尺寸从小到大，系统按这个顺序挑。
	wantOrder := []int{16, 32, 48, 256}
	prevOffset := 0
	for i, want := range wantOrder {
		e := 6 + i*16
		w := int(data[e])
		if want == 256 {
			if w != 0 {
				t.Fatalf("256 那张的宽度字节应该写 0，实际 %d", w)
			}
		} else if w != want {
			t.Fatalf("第 %d 张应该是 %d 像素，实际 %d", i, want, w)
		}
		size := int(le.Uint32(data[e+8:]))
		offset := int(le.Uint32(data[e+12:]))
		if offset+size > len(data) {
			t.Fatalf("第 %d 张的数据越界：偏移 %d 长度 %d，总共才 %d", i, offset, size, len(data))
		}
		if i > 0 && offset <= prevOffset {
			t.Fatalf("第 %d 张的数据偏移 %d 没有接在前一张之后", i, offset)
		}
		prevOffset = offset
	}
}

func TestBigSizeUsesPNG(t *testing.T) {
	// 256 用 PNG 存，否则单张就 256 KB。
	data := ICO([]int{256})
	le := binary.LittleEndian
	offset := int(le.Uint32(data[6+12:]))
	payload := data[offset:]
	if !bytes.HasPrefix(payload, []byte("\x89PNG")) {
		t.Fatal("256×256 那张应该用 PNG 压缩，实际不是 PNG 数据")
	}
	// 解一遍，确认是张能用的图，不是坏流。
	img, err := png.Decode(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("PNG 解不开：%v", err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("PNG 尺寸应该是 256×256，实际 %dx%d", b.Dx(), b.Dy())
	}
	// 透明度也要在：四个角应该全透明。
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("PNG 左上角应该透明，实际 alpha=%d", a)
	}
}

func TestICODefaultSizesWhenEmpty(t *testing.T) {
	data := ICO(nil)
	le := binary.LittleEndian
	if count := le.Uint16(data[4:]); int(count) != len(Sizes) {
		t.Fatalf("不传尺寸时应该用默认那套（%d 张），实际 %d 张", len(Sizes), count)
	}
}

func TestNormalizeDropsBadSizes(t *testing.T) {
	got := normalize([]int{32, 0, -5, 999, 32, 16})
	want := []int{16, 32}
	if len(got) != len(want) {
		t.Fatalf("应该只剩 %v，实际 %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("应该剩 %v，实际 %v", want, got)
		}
	}
}

// --- 环形进度条 ---

// ringPixels 取某一圈上若干采样点的 alpha 和非灰度，用来判断哪一段是彩色。
func ringColors(t *testing.T, remaining float64, state RingState) (colored, grayish int) {
	t.Helper()
	size := 64
	px := DrawRing(size, remaining, state)
	cx, cy := float64(size)/2, float64(size)/2
	outer := float64(size)/2 - float64(size)*0.04
	thick := float64(size) * 0.17
	r := outer - thick/2
	for deg := 0; deg < 360; deg += 2 {
		rad := (float64(deg) - 90) * math.Pi / 180
		x := int(cx + r*math.Cos(rad))
		y := int(cy + r*math.Sin(rad))
		if x < 0 || y < 0 || x >= size || y >= size {
			continue
		}
		i := (y*size + x) * 4
		if px[i+3] == 0 {
			continue
		}
		// 灰的三通道接近，彩色的差得远。
		b, g, rr := float64(px[i]), float64(px[i+1]), float64(px[i+2])
		if math.Abs(b-g) < 12 && math.Abs(g-rr) < 12 {
			grayish++
		} else {
			colored++
		}
	}
	return colored, grayish
}

func TestRingShowsProgress(t *testing.T) {
	full, none := ringColors(t, 1, RingWork)
	if none != 0 {
		t.Fatalf("整圈都该是亮色时不该有灰段，实际 %d 个灰点", none)
	}
	if full < 100 {
		t.Fatalf("满圈采样点太少（%d），测不出东西", full)
	}

	halfFill, halfGray := ringColors(t, 0.5, RingWork)
	if halfFill == 0 || halfGray == 0 {
		t.Fatalf("半圈应该一半亮一半灰，实际亮=%d 灰=%d", halfFill, halfGray)
	}
	// 允许采样误差，但两边不该差太多。
	if diff := halfFill - halfGray; diff > 20 || diff < -20 {
		t.Fatalf("半圈时亮灰应该大致相等，实际亮=%d 灰=%d", halfFill, halfGray)
	}

	_, allGray := ringColors(t, 0, RingWork)
	if allGray < 100 {
		t.Fatalf("剩余为 0 时应该整圈变灰，实际只 %d 个灰点", allGray)
	}
}

func TestRingColorByState(t *testing.T) {
	// 快该休息时换成琥珀色：红绿通道应比蓝通道高。
	size := 64
	px := DrawRing(size, 0.08, RingWork) // 剩余不足 15%，该换成琥珀色
	cx, cy := float64(size)/2, float64(size)/2
	outer := float64(size)/2 - float64(size)*0.04
	thick := float64(size) * 0.17
	r := outer - thick/2
	// 取 12 点偏一点的位置（进度方向上是「剩余」那一段）。
	x := int(cx + r*0.3)
	y := int(cy - r*0.95)
	i := (y*size + x) * 4
	b, g, rr := float64(px[i]), float64(px[i+1]), float64(px[i+2])
	if rr < 200 || g < 130 || b > 80 {
		t.Fatalf("剩余不足时应该是琥珀色，实际 RGB=(%.0f,%.0f,%.0f)", rr, g, b)
	}

	// 剩余充足时是蓝色：蓝通道最高。
	px2 := DrawRing(size, 1, RingWork)
	i2 := (y*size + x) * 4
	b2, g2, r2 := float64(px2[i2]), float64(px2[i2+1]), float64(px2[i2+2])
	if b2 < 180 || r2 > 120 {
		t.Fatalf("剩余充足时应该是蓝色，实际 RGB=(%.0f,%.0f,%.0f)", r2, g2, b2)
	}

	// 休息中是绿色：绿通道最高。
	px3 := DrawRing(size, 1, RingBreak)
	b3, g3, r3 := float64(px3[i2]), float64(px3[i2+1]), float64(px3[i2+2])
	if g3 < 120 || g3 <= r3 || g3 <= b3 {
		t.Fatalf("休息中应该是绿色，实际 RGB=(%.0f,%.0f,%.0f)", r3, g3, b3)
	}
}

func TestRingCenterIsHole(t *testing.T) {
	// 环中间必须是空的，否则就成了实心圆，看不出还剩多少。
	size := 64
	px := DrawRing(size, 1, RingWork)
	// 圆心偏一点，避开中间那两根白竖杠。
	x, y := size/2-10, size/2
	i := (y*size + x) * 4
	if px[i+3] != 0 {
		t.Fatalf("环中间应该是空的，实际 alpha=%d", px[i+3])
	}
}

func TestRingCornersTransparent(t *testing.T) {
	px := DrawRing(32, 1, RingWork)
	for _, p := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}} {
		i := (p[1]*32 + p[0]) * 4
		if px[i+3] != 0 {
			t.Fatalf("角落 (%d,%d) 应该透明，实际 alpha=%d", p[0], p[1], px[i+3])
		}
	}
}

func TestRingSizesAndBounds(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 48} {
		for _, rem := range []float64{-0.5, 0, 0.37, 1, 1.7} {
			px := DrawRing(size, rem, RingWork)
			if len(px) != size*size*4 {
				t.Fatalf("%d 尺寸、剩余 %v 时像素数量不对：%d", size, rem, len(px))
			}
			// 越界的 remaining 要被夹住，不能画出一个空图标。
			nonzero := 0
			for i := 0; i < size*size; i++ {
				if px[i*4+3] > 0 {
					nonzero++
				}
			}
			if nonzero == 0 {
				t.Fatalf("%d 尺寸、剩余 %v 时画出来是全透明的", size, rem)
			}
		}
	}
}

func TestDIRringHeader(t *testing.T) {
	dib := DIRring(32, 0.6, RingWork)
	le := binary.LittleEndian
	if biSize := le.Uint32(dib[0:]); biSize != 40 {
		t.Fatalf("应该是 40 字节位图头，实际 %d", biSize)
	}
	if w := le.Uint32(dib[4:]); w != 32 {
		t.Fatalf("宽度应该是 32，实际 %d", w)
	}
	if h := le.Uint32(dib[8:]); h != 64 {
		t.Fatalf("高度应该是两倍 64，实际 %d", h)
	}
}
