package imageedit

import (
	"bytes"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 一页旧纸（偏黄）：左上角一个斜的黑三角（纸边裁歪剩下的）、左边贴着纸边一条细灰道（复印的碳粉道）、中间和页边各几块"字"。
func edgePage(paper [3]byte) *raster.Raster {
	const w, h = 600, 800
	r := raster.New(w, h, 3)
	set := func(x, y int, c [3]byte) { copy(r.Pix[(y*w+x)*3:], c[:]) }
	for y := range h {
		for x := range w {
			set(x, y, paper)
		}
	}
	for x := range w / 2 { // 黑三角：左边深 30、到中间收成 0
		for y := 0; y < 30-x*30/(w/2); y++ {
			set(x, y, [3]byte{20, 20, 20})
		}
	}
	for y := 100; y < 700; y++ { // 碳粉道：离纸边 6～8 像素
		for x := 6; x < 9; x++ {
			set(x, y, [3]byte{90, 90, 90})
		}
	}
	glyph := func(x0, y0 int) {
		for y := y0; y < y0+14; y++ {
			for x := x0; x < x0+10; x++ {
				set(x, y, [3]byte{30, 30, 30})
			}
		}
	}
	for y := 200; y < 600; y += 40 {
		for x := 150; x < 450; x += 20 {
			glyph(x, y)
		}
	}
	glyph(30, 400) // 页边上的页码
	return r
}

func px3(r *raster.Raster, x, y int) [3]byte {
	i := (y*r.W + x) * 3
	return [3]byte{r.Pix[i], r.Pix[i+1], r.Pix[i+2]}
}

func near(a, b [3]byte, tol int) bool {
	for k := range 3 {
		if d := int(a[k]) - int(b[k]); d > tol || d < -tol {
			return false
		}
	}
	return true
}

func TestEdgeCleanFillsOutsideWithPaperColorAndKeepsInk(t *testing.T) {
	paper := [3]byte{232, 222, 196}
	src := edgePage(paper)
	orig := src.Clone()
	out := edgeClean(src, false, false)
	if !bytes.Equal(src.Pix, orig.Pix) {
		t.Fatal("不是自己的图不能就地改")
	}
	if c := px3(out, 5, 5); !near(c, paper, 12) {
		t.Fatalf("黑三角没补成纸色：%v", c)
	}
	if c := px3(out, 7, 400); !near(c, paper, 12) {
		t.Fatalf("碳粉道没去掉：%v", c)
	}
	if c := px3(out, 35, 405); c[0] > 60 {
		t.Fatalf("页边的字（页码）不该动：%v", c)
	}
	if c := px3(out, 300, 300); c != px3(orig, 300, 300) {
		t.Fatalf("中间的纸不该动：%v", c)
	}
	if c := px3(out, 155, 205); c != px3(orig, 155, 205) {
		t.Fatalf("中间的字不该动：%v", c)
	}
	again := edgeClean(orig.Clone(), true, false)
	if !bytes.Equal(again.Pix, out.Pix) {
		t.Fatal("同一张图两次结果要一样")
	}
}

func TestEdgeCleanLeavesDarkPagesAndBilevelMostlyAlone(t *testing.T) {
	dark := edgePage([3]byte{100, 95, 90}) // 照片、深色的图：只补纯黑
	out := edgeClean(dark.Clone(), true, false)
	if c := px3(out, 7, 400); c != px3(dark, 7, 400) {
		t.Fatalf("深色的图上不该提亮：%v", c)
	}
	if c := px3(out, 5, 5); c[0] < 50 {
		t.Fatalf("深色的图上纯黑的纸边外照样补：%v", c)
	}
	// 1 位黑白的：只补纸边外，补成白，不出现灰。
	bw := raster.New(200, 300, 1)
	for i := range bw.Pix {
		bw.Pix[i] = 255
	}
	for y := range 300 {
		for x := range 12 {
			bw.Pix[y*200+x] = 0
		}
	}
	out = edgeClean(bw, true, true)
	for _, v := range out.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("黑白的图上出现了灰：%d", v)
		}
	}
	if out.Pix[150*200+3] != 255 {
		t.Fatal("黑白的图上纸边外没补白")
	}
}

// 背景平滑：一边亮一边暗的旧纸（左边 150、右边 225），强度 100 时纸面拉到整页的纸色附近、不刷白，字照样比纸暗；强度越小越接近原图；
// 背景白化开着时不做。
func TestFlattenEvensPaperToPageColor(t *testing.T) {
	const w, h = 400, 300
	src := raster.New(w, h, 3)
	for y := range h {
		for x := range w {
			l := 150 + 75*x/(w-1)
			i := (y*w + x) * 3
			src.Pix[i], src.Pix[i+1], src.Pix[i+2] = byte(l), byte(l*95/100), byte(l*85/100)
		}
	}
	for y := 140; y < 160; y++ { // 一道字（暗处、亮处各一段）
		for x := 20; x < 380; x++ {
			if x < 60 || x > 340 {
				i := (y*w + x) * 3
				src.Pix[i], src.Pix[i+1], src.Pix[i+2] = 40, 38, 34
			}
		}
	}
	info := imagehdr.Info{Width: w, Height: h, ColorMode: imagehdr.ColorColor, DPI: 100}
	run := func(st Settings) *raster.Raster {
		out, _, err := testEnv(nil, nil).Render(src.Clone(), st, info, false)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	full := run(Settings{Flatten: testkit.Ptr(100)})
	dark, bright := px3(full, 100, 50), px3(full, 300, 50)
	if d := int(dark[0]) - int(bright[0]); d < -12 || d > 12 {
		t.Fatalf("纸面没拉平：暗处 %v 亮处 %v", dark, bright)
	}
	if bright[0] > 235 || bright[2] >= bright[0] {
		t.Fatalf("不该刷白、要留纸的黄：%v", bright)
	}
	if ink := px3(full, 30, 150); ink[0] > 120 {
		t.Fatalf("字被拉淡了：%v", ink)
	}
	half := run(Settings{Flatten: testkit.Ptr(30)})
	if h := px3(half, 100, 50); h[0] <= px3(src, 100, 50)[0] || h[0] >= dark[0] {
		t.Fatalf("强度 30 应在原图和拉满之间：%v（原 %v、满 %v）", h, px3(src, 100, 50), dark)
	}
	if w := run(Settings{Whiten: testkit.Ptr("small"), Flatten: testkit.Ptr(100)}); !bytes.Equal(w.Pix, run(Settings{Whiten: testkit.Ptr("small")}).Pix) {
		t.Fatal("开了背景白化时背景平滑不做")
	}
}

// 纸边外（左边的黑边）里面贴着一条灰带（复印的灰边）：灰带往纸色提亮，越靠纸边越多，紧挨着补过的纸边外那一列提满，不留一道没提亮的细线。
func TestEdgeCleanBrightensRightNextToFilledOutside(t *testing.T) {
	const w, h = 600, 800
	r := raster.New(w, h, 1)
	for y := range h {
		for x := range w {
			v := byte(230)
			switch {
			case x < 20:
				v = 15 // 黑边（纸边外）
			case x < 40:
				v = 205 // 灰带
			}
			r.Pix[y*w+x] = v
		}
	}
	out := edgeClean(r, false, false)
	for x := range 60 {
		if v := out.Pix[400*w+x]; v < 215 {
			t.Fatalf("x = %d 没提亮：%d", x, v)
		}
	}
	if edgeWeight(0, 48) != 1<<16 || edgeWeight(48, 48) != 0 || edgeWeight(1, 48) >= 1<<16 {
		t.Fatal("纸边上要提满、到页边一圈的里沿不动")
	}
}
