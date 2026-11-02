package imageedit

import (
	"math/rand"
	"testing"
)

// hanzi 在 r 上 (x, y) 处画一个 22×22 的"字"：几道细横（2 像素）、粗竖（3 像素），像宋体。
func hanzi(r *Raster, x, y int, rng *rand.Rand) {
	for k := 0; k < 2+rng.Intn(2); k++ {
		yy := y + 2 + rng.Intn(18)
		rect(r, x+rng.Intn(5), yy, x+17+rng.Intn(5), yy+2, 20)
	}
	for k := 0; k < 2; k++ {
		xx := x + 3 + rng.Intn(15)
		rect(r, xx, y+rng.Intn(4), xx+3, y+19+rng.Intn(3), 20)
	}
}

// docPage 画一页横排的"公文"：一行行字，字距 4、行距 16，每隔几个字是一个标点（字格左下的小块）。
// vertical 时排成竖排：一列列从上往下，标点在字格右上（竖排的写法）。
func docPage(vertical bool, seed int64) *Raster {
	r := plain(620, 860, 245)
	rng := rand.New(rand.NewSource(seed))
	for line := 0; line < 18; line++ {
		for cell := 0; cell < 22; cell++ {
			x, y := 40+cell*26, 60+line*40
			if vertical {
				x, y = 560-line*30, 60+cell*26
			}
			if cell > 0 && cell%7 == 3 {
				if vertical {
					rect(r, x+16, y+1, x+21, y+6, 20)
				} else {
					rect(r, x+1, y+17, x+6, y+22, 20)
				}
				continue
			}
			hanzi(r, x, y, rng)
		}
	}
	return r
}

// 自动转正（M13）：画的横排页正、倒、转 90°、270°（再歪 3°）都测对；空白页、竖排测不出。
func TestOrient(t *testing.T) {
	page := docPage(false, 1)
	for _, tc := range []struct{ stored, want int }{{0, 0}, {90, 270}, {180, 180}, {270, 90}} {
		img := deskew(rotate(page, tc.stored), 3)
		got, ok := detectOrient(img)
		if !ok || got != tc.want {
			_, v, _ := orientDetail(img)
			t.Errorf("存的图是正的转 %d°：测出 %d（%v，票 %+v），应为 %d", tc.stored, got, ok, v, tc.want)
		}
	}
	if got, ok := detectOrient(plain(620, 860, 240)); ok {
		t.Errorf("空白页不该测出：%d", got)
	}
	vert := docPage(true, 2)
	for _, deg := range []int{0, 90, 180, 270} {
		if got, ok := detectOrient(rotate(vert, deg)); ok {
			t.Errorf("竖排转 %d° 不该测出：%d", deg, got)
		}
	}
}

// 找装订孔（M13）：黑底板上的纸，左边两个黑孔 → 两个框（盖住孔）；正文旁边的 ●、空心圆圈、只有一个孔都不算。
func TestHoles(t *testing.T) {
	const dpi = 150
	mm := pxPerMM(dpi, 1)
	page := func() *Raster {
		r := plain(1300, 1800, 25) // 黑底板
		rect(r, 50, 50, 1290, 1790, 240)
		textPage(r, 260, 250, 900, 1300, 5)
		rect(r, 50, 50, 1290, 250, 240)
		return r
	}
	hole := func(r *Raster, cx, cy float64) { disk(r, cx, cy, 6*mm, 25) }
	r := page()
	cy0, cy1 := 50+1740/2-40*mm, 50+1740/2+40*mm
	hole(r, 50+10*mm, cy0)
	hole(r, 50+10*mm, cy1)
	boxes := detectHoles(r, nil, mm)
	if len(boxes) != 2 {
		t.Fatalf("两个孔：找到 %v", boxes)
	}
	for i, cy := range []float64{cy0, cy1} {
		b, cx := boxes[i], 50+10*mm
		if float64(b[0]) > cx-3*mm-1 || float64(b[2]) < cx+3*mm+1 || float64(b[1]) > cy-3*mm-1 || float64(b[3]) < cy+3*mm+1 {
			t.Fatalf("框 %v 没盖住孔 (%.0f, %.0f)", b, cx, cy)
		}
	}
	// 干扰：只有一个孔；字旁边的 ●（离纸边 20 mm，紧挨着字）；空心圆圈。
	r = page()
	hole(r, 50+10*mm, cy0)
	for _, cy := range []float64{cy0 + 20*mm, cy1} {
		disk(r, 50+20*mm, cy, 4*mm, 20)
		rect(r, int(50+23*mm), int(cy-2*mm), int(50+60*mm), int(cy+2*mm), 30)
	}
	for _, cy := range []float64{cy0 - 30*mm, cy1 + 30*mm} {
		disk(r, 50+12*mm, cy, 6*mm, 25)
		disk(r, 50+12*mm, cy, 5*mm, 240)
	}
	if boxes := detectHoles(r, nil, mm); len(boxes) != 0 {
		t.Fatalf("不该找到孔：%v", boxes)
	}
}
