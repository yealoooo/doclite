package imageedit

import (
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 自动转正：画的横排页正、倒、转 90°、270°（再歪 3°）都测对；空白页、竖排测不出。
func TestOrient(t *testing.T) {
	page := testkit.DocPage(false, 1)
	for _, tc := range []struct{ stored, want int }{{0, 0}, {90, 270}, {180, 180}, {270, 90}} {
		img := deskew(raster.Rotate(page, tc.stored), 3)
		got, ok := detectOrient(img)
		if !ok || got != tc.want {
			_, v, _ := orientDetail(img)
			t.Errorf("存的图是正的转 %d°：测出 %d（%v，票 %+v），应为 %d", tc.stored, got, ok, v, tc.want)
		}
	}
	if got, ok := detectOrient(testkit.Plain(620, 860, 240)); ok {
		t.Errorf("空白页不该测出：%d", got)
	}
	vert := testkit.DocPage(true, 2)
	for _, deg := range []int{0, 90, 180, 270} {
		if got, ok := detectOrient(raster.Rotate(vert, deg)); ok {
			t.Errorf("竖排转 %d° 不该测出：%d", deg, got)
		}
	}
}
