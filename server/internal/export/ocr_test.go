package export

import (
	"encoding/json"
	"testing"

	"doclite/imaging/ocr"
	"doclite/server/internal/export/bundle"
)

// 存进 ocr_results.lines 的写法：四个角摊平、一位小数，把握 × 100 取整，竖排才写 v；有字、没字按有没有不是空白的字分。
func TestOCRLines(t *testing.T) {
	res := &ocr.Result{Lines: []ocr.Line{
		{Quad: [4][2]float64{{1.04, 2.06}, {9, 2}, {9, 5}, {1, 5}}, Text: "档案", Score: 0.987, Bounds: []int{0, 500, 1000}},
		{Quad: [4][2]float64{{0, 0}, {0, 8}, {-2, 8}, {-2, 0}}, Text: "竖", Score: 0.5, Bounds: []int{0, 1000}, Vertical: true},
	}}
	b, err := json.Marshal(linesOf(res))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"q":[1,2.1,9,2,9,5,1,5],"t":"档案","s":99,"c":[0,500,1000]},{"q":[0,0,0,8,-2,8,-2,0],"t":"竖","s":50,"c":[0,1000],"v":true}]`
	if string(b) != want {
		t.Fatalf("lines：%s", b)
	}
	if statusOf(res) != bundle.TextOK || statusOf(&ocr.Result{Lines: []ocr.Line{{Text: " "}}}) != bundle.TextEmpty ||
		statusOf(&ocr.Result{}) != bundle.TextEmpty {
		t.Fatal("有字、没字分错了")
	}
}
