package imageedit

import (
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// shadowBand 在横版页 r 上画翻页处的阴影带：第 x 列从 y0(x) 开始，先慢慢暗下去（10 行，250 → 180），再是 8 行 140 的
// 谷底，4 行亮回 240，之后是这一页的纸（240）一直到 pageY。y0 从左到右往下斜 10 像素（略弯也行）。
func shadowBand(r *raster.Raster, pageY int) {
	for x := 0; x < r.W; x++ {
		y := 35 + x*10/r.W
		for k := 0; k < 10; k++ {
			testkit.Rect(r, x, y+k, x+1, y+k+1, byte(250-k*7), byte(250-k*7), byte(250-k*7))
		}
		testkit.Rect(r, x, y+10, x+1, y+18, 140, 140, 140)
		for k, v := range []byte{170, 200, 225, 238} {
			testkit.Rect(r, x, y+18+k, x+1, y+19+k, v, v, v)
		}
		testkit.Rect(r, x, y+22, x+1, pageY, 240, 240, 240)
	}
}

// 相邻页的边：横版页顶上露出上一页（很白的纸，上一页表格的下沿连着图边、页码），再是翻页处的阴影带，然后是这一页。
// 上边裁在阴影带靠正文的一侧，不切到这一页的字；左右下不动。
func TestDetectCropAdjacentPage(t *testing.T) {
	const w, h = 1400, 1000
	page := func() *raster.Raster {
		r := testkit.Plain(w, h, 252, 252, 252)
		testkit.TextPage(r, 0, 120, w, h-120, 5)
		shadowBand(r, 120)
		testkit.Rect(r, 100, 6, 1300, 9, 30, 30, 30) // 上一页表格的下沿，竖线连到图边
		for x := 100; x <= 1300; x += 150 {
			testkit.Rect(r, x, 0, x+2, 9, 30, 30, 30)
		}
		testkit.Rect(r, 690, 15, 710, 28, 40, 40, 40) // 上一页的页码
		return r
	}
	x0, y0, x1, y1, ok := detectCrop(page(), nil)
	// 阴影带的里沿（亮回 0.9 倍纸面）：右头最靠里，35 + 9 + 20 = 64；这一页的字从 120 + 90 开始。
	if !ok || y0 < 64 || y0 > 120 || x0 != 0 || x1 != w || y1 != h {
		t.Fatalf("相邻页的边：框 (%d,%d)-(%d,%d) %v", x0, y0, x1, y1, ok)
	}

	// 阴影带上有这一页的竖线穿过（灰带在这一页里面，是折痕、底纹）：不裁。
	crossed := page()
	for x := 300; x <= 1100; x += 400 {
		testkit.Rect(crossed, x, 30, x+2, 400, 30, 30, 30)
	}
	if _, y0, _, _, ok := detectCrop(crossed, nil); ok && y0 > 0 {
		t.Fatalf("竖线穿过的灰带不该裁：y0 = %d", y0)
	}
}

// 表格外框靠着图边（细、很黑、连着竖线）：不当成细黑线、灰带裁掉。
func TestDetectCropTableFrame(t *testing.T) {
	const w, h = 1400, 1000
	r := testkit.Plain(w, h, 245, 245, 245)
	testkit.TextPage(r, 0, 60, w, h-60, 9)
	testkit.Rect(r, 50, 25, 1350, 28, 25, 25, 25) // 表格上框，离图边 25 像素
	for x := 50; x <= 1350; x += 130 {
		testkit.Rect(r, x, 25, x+3, 900, 25, 25, 25)
	}
	if x0, y0, x1, y1, ok := detectCrop(r, nil); ok && y0 > 0 {
		t.Fatalf("表格外框不该裁：框 (%d,%d)-(%d,%d)", x0, y0, x1, y1)
	}
}

// 细黑线：右边隔着 20 像素白框有一条 2 像素宽的黑线（扫描床露出来的），顶上卷角处黑的一头宽（往下变窄）：
// 裁到黑线里面，卷角的黑也裁掉；不切到字。
func TestDetectCropThinLine(t *testing.T) {
	const w, h = 1000, 1400
	r := testkit.Plain(w, h, 252, 252, 252)
	testkit.TextPage(r, 0, 0, w-22, h, 3)
	testkit.Rect(r, w-22, 0, w-20, h, 15, 15, 15)
	for y := 0; y < 120; y++ { // 卷角：顶上 30 像素宽，到第 120 行变没
		testkit.Rect(r, w-22-30*(120-y)/120, y, w-22, y+1, 15, 15, 15)
	}
	x0, y0, x1, y1, ok := detectCrop(r, nil)
	if !ok || x1 > w-22-30 || x1 < w-22-30-8 || x0 != 0 || y0 != 0 || y1 != h {
		t.Fatalf("细黑线：框 (%d,%d)-(%d,%d) %v", x0, y0, x1, y1, ok)
	}
}
