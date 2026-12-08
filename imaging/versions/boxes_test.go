package versions

import (
	"encoding/json"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/raster"
)

// 预览结果的 boxes：照片框、章框一一对应，局部处理的框按文字增强、去噪点、锐化、亮度对比度的顺序；右转、裁掉之后的图上是
// box，纠斜过的是 polygon，裁掉了的为 null。
func TestBoxesOn(t *testing.T) {
	const w, h = 1000, 1400
	st := imageedit.Settings{Rotate: 90, Crop: &imageedit.Crop{X: 400, Y: 0, W: 1000, H: 900, Mode: imageedit.CropCut},
		Photos: []raster.Box{{X: 100, Y: 100, W: 50, H: 40}, {X: 900, Y: 1300, W: 50, H: 50}},
		Seals:  []raster.Box{},
		Areas: &imageedit.Areas{Adjust: []imageedit.AreaAdjust{{X: 1, Y: 2, W: 3, H: 4, Brightness: 5}},
			Sharpen: []imageedit.AreaLevel{{X: 10, Y: 20, W: 30, H: 40, Level: "small"}}}}
	b := BoxesOn(st, w, h)
	raw, _ := json.Marshal(b)
	// 右转：原图 (x, y) → (1400 − y, x)，再减去裁掉的 400；第二个照片框转过去在 x < 100，裁掉了（null）。
	if want := `{"photos":[{"box":{"x":100,"y":100,"w":50,"h":40},"mark":{"shape":"box","removed":false,` +
		`"points":[[860,100],[900,150]]}},{"box":{"x":900,"y":1300,"w":50,"h":50},"mark":null}],"seals":[],` +
		`"areas":[{"box":{"x":10,"y":20,"w":30,"h":40},"mark":{"shape":"box","removed":false,"points":[[940,10],[980,40]]},` +
		`"type":"sharpen","level":"small"},{"box":{"x":1,"y":2,"w":3,"h":4},"mark":{"shape":"box","removed":false,` +
		`"points":[[994,1],[998,4]]},"type":"adjust","brightness":5,"contrast":0}]}`; string(raw) != want {
		t.Errorf("boxes：%s", raw)
	}
	st = imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 3}, Crop: &imageedit.Crop{X: 0, Y: 0, W: 500, H: 500, Mode: imageedit.CropCut},
		Photos: []raster.Box{{X: 100, Y: 100, W: 50, H: 40}, {X: 800, Y: 1200, W: 50, H: 50}}}
	b = BoxesOn(st, w, h)
	if m := b.Photos[0].Mark; m == nil || m.Shape != ShapePolygon || len(m.Points) != 4 || b.Photos[1].Mark != nil {
		t.Errorf("纠斜、裁掉：%+v %+v", b.Photos[0].Mark, b.Photos[1].Mark)
	}
	if empty, _ := json.Marshal(BoxesOn(imageedit.Settings{}, w, h)); string(empty) != `{"photos":[],"seals":[],"areas":[]}` {
		t.Errorf("没有框：%s", empty)
	}
}
