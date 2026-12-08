package imageedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
)

// sealPage 是一张 150 dpi 的公文（600×800，发黄的纸）：顶上一条红头（红字的粗笔画），中间一行淡的红笔字和一个黑字，下面一行
// 黑字的横笔画从红章（中心 (420, 600)，圆环半径 60～70）上穿过。sealBoxAt 是红章的外接框。
func sealPage() *Raster {
	r := plain(600, 800, 240, 236, 226)
	rect(r, 60, 40, 540, 70, 200, 30, 35)      // 红头
	rect(r, 100, 190, 112, 210, 226, 150, 150) // 淡的红笔字
	rect(r, 140, 190, 152, 210, 225, 150, 150)
	rect(r, 200, 190, 212, 210, 60, 60, 62) // 黑字
	rect(r, 300, 596, 560, 604, 30, 30, 32) // 黑字的横笔画，穿过红章
	stampRing(r, 420, 600, 60, 70, [3]float64{205, 30, 40}, 0.95)
	return r
}

var sealBoxAt = SealBox{X: 348, Y: 528, W: 144, H: 144}

var sealInfo = imagehdr.Info{Width: 600, Height: 800, DPI: 150, ColorMode: imagehdr.ColorColor}

// diffOutside：out 和 ref（同尺寸的 RGB 图）在 z 以外有没有不一样的像素，返回第一个不一样的位置。
func diffOutside(out, ref *Raster, z *sealZones) (int, int, bool) {
	for y := 0; y < out.H; y++ {
		c := z.cursor(y)
		for x := 0; x < out.W; x++ {
			if c.in(x) {
				continue
			}
			i := (y*out.W + x) * out.Ch
			if !bytes.Equal(out.Pix[i:i+out.Ch], ref.Pix[i:i+out.Ch]) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

// 参数的 seals（M19-3）：不写和 null 是没测过（nil），`[]` 是测过、没有章（不是 nil，写回去还是 `[]`），框原样读写；超过 20 个、
// 负数、宽高不是正数、不认识的键不行；复制不丢"空的"；Same 只在开了印章增强或文字增强时比章框。
func TestSealsSettings(t *testing.T) {
	parse := func(raw string) Settings {
		t.Helper()
		st, err := ParseSettings(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s：%v", raw, err)
		}
		return st
	}
	ops := func(st Settings) string {
		b, err := EditOps(st, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, raw := range []string{`{"seal":"medium"}`, `{"seal":"medium","seals":null}`} {
		if st := parse(raw); st.Seals != nil || strings.Contains(ops(st), "seals") {
			t.Errorf("%s：应当没有 seals，得到 %v %s", raw, st.Seals, ops(st))
		}
	}
	empty := parse(`{"text_enhance":"small","seals":[]}`)
	if empty.Seals == nil || len(empty.Seals) != 0 || empty.Clone().Seals == nil {
		t.Fatalf("[] 应当是空的、不是 nil（复制也是）：%#v", empty.Seals)
	}
	if got := ops(empty); !strings.Contains(got, `"seals":[]`) {
		t.Errorf("[] 写回去应当还是 []：%s", got)
	}
	boxes := parse(`{"seal":"large","seals":[{"x":348,"y":528,"w":144,"h":144},{"x":0,"y":0,"w":5,"h":9000}]}`)
	want := []SealBox{sealBoxAt, {0, 0, 5, 9000}}
	if !reflect.DeepEqual(boxes.Seals, want) {
		t.Fatalf("框：%v", boxes.Seals)
	}
	var back struct{ Settings json.RawMessage }
	if err := json.Unmarshal([]byte(ops(boxes)), &back); err != nil || !reflect.DeepEqual(parse(string(back.Settings)), boxes) {
		t.Fatalf("写出去再读回来不一样：%s", ops(boxes))
	}
	many := make([]string, MaxSeals+1)
	for i := range many {
		many[i] = `{"x":1,"y":1,"w":1,"h":1}`
	}
	for _, bad := range []string{
		`{"seals":[` + strings.Join(many, ",") + `]}`,
		`{"seals":[{"x":-1,"y":0,"w":5,"h":5}]}`,
		`{"seals":[{"x":0,"y":0,"w":0,"h":5}]}`,
		`{"seals":[{"x":0,"y":0,"w":5,"h":-2}]}`,
		`{"seals":[{"x":0,"y":0,"w":5,"h":5,"score":0.9}]}`,
		`{"seals":{"x":0}}`,
	} {
		var ie *Error
		if _, err := ParseSettings(json.RawMessage(bad)); !errors.As(err, &ie) || ie.Code != CodeInvalidSettings {
			t.Errorf("%s 应当是 invalid_settings，得到 %v", bad, err)
		}
	}
	if _, err := ParseSettings(json.RawMessage(`{"seals":[` + strings.Join(many[1:], ",") + `]}`)); err != nil {
		t.Errorf("20 个框应当可以：%v", err)
	}
	// Same：开了印章增强时 nil、空的、框都不一样（框不看先后）；都没开时章框不影响结果。
	seal := Settings{Seal: level("medium")}
	withSeals := func(st Settings, s []SealBox) Settings { st.Seals = s; return st }
	if Same(seal, withSeals(seal, []SealBox{})) || Same(withSeals(seal, []SealBox{}), withSeals(seal, want)) {
		t.Error("开了印章增强：没有章框、空的、有框应当不一样")
	}
	if !Same(withSeals(seal, want), withSeals(seal, []SealBox{want[1], want[0]})) {
		t.Error("章框不看先后")
	}
	if !Same(Settings{Whiten: level("small")}, withSeals(Settings{Whiten: level("small")}, want)) {
		t.Error("没开印章增强、文字增强时章框不影响结果")
	}
	if Same(Settings{TextEnhance: level("small")}, withSeals(Settings{TextEnhance: level("small")}, []SealBox{})) {
		t.Error("开了文字增强：没有章框和空的不一样")
	}
}

// edit_ops ≤ 32 KiB（server 的上限，M22-1 起；原来 4 KiB）：每项都开到最多（30 个擦除框、200 个点的网格、20 个章框、4 个照片框，
// 坐标 4 位数、带 batch_id），再带最长的处理记录（50 项）也远放得下；不带处理记录时仍在原来的 4 KiB 以内（M21-3 定照片框 4 个时的
// 算法）。M22-3 起照片框 10 个、再加 30 个局部处理的框（最长的写法：亮度对比度 −100、−100）都写满，带不带处理记录各是多少
// （BRIDGE.md 的"写满约 … KB"按这里的数写）。
func TestEditOpsSize(t *testing.T) {
	st := Settings{Rotate: 270, Deskew: &Deskew{Angle: -14.9, Auto: true}, Spine: true, Grayscale: true,
		Crop:      &Crop{X: 1234, Y: 1234, W: 6789, H: 9876, Mode: CropFill, Auto: true},
		Despeckle: level("medium"), Whiten: level("medium"), Seal: level("medium"), TextEnhance: level("medium"),
		Sharpen: level("medium"), Adjust: &Adjust{Brightness: -100, Contrast: -100}, Binarize: &Binarize{Threshold: 255}}
	st.Dewarp = &Dewarp{Cols: 25, Rows: 8, DY: make([]int, 200)}
	for i := range st.Dewarp.DY {
		st.Dewarp.DY[i] = -1000
	}
	for range MaxErase {
		st.Erase = append(st.Erase, EraseBox{X: 9999, Y: 9999, W: 9999, H: 9999, Auto: true})
	}
	for range MaxSeals {
		st.Seals = append(st.Seals, SealBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	for range 4 {
		st.Photos = append(st.Photos, PhotoBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	const batch = "0199c3e0-0000-7000-8000-000000000000"
	steps := make([]Step, 50) // imageops.MaxOps 项，最长的种类和结果
	for i := range steps {
		steps[i] = Step{Type: "text_enhance", Status: "not_applicable"}
	}
	sizes := func(st Settings) (int, int) {
		b, err := EditOps(st, nil, batch)
		if err != nil {
			t.Fatal(err)
		}
		full, err := EditOps(st, steps, batch)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseSettings(mustSettingsJSON(t, b)); err != nil {
			t.Fatalf("写满的参数读不回来：%v", err)
		}
		return len(b), len(full)
	}
	b, full := sizes(st)
	if b > 4<<10 || full > 8<<10 {
		t.Fatalf("edit_ops %d 字节、带处理记录 %d 字节", b, full)
	}
	t.Logf("照片框 4 个：edit_ops 最大约 %d 字节，带处理记录 %d 字节", b, full)

	for len(st.Photos) < MaxPhotos {
		st.Photos = append(st.Photos, PhotoBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	st.Areas = &Areas{}
	for range MaxAreas {
		st.Areas.Adjust = append(st.Areas.Adjust, AreaAdjust{X: 9999, Y: 9999, W: 9999, H: 9999, Brightness: -100, Contrast: -100})
	}
	b, full = sizes(st)
	if full > 32<<10 {
		t.Fatalf("edit_ops %d 字节、带处理记录 %d 字节，超过 32 KiB", b, full)
	}
	t.Logf("照片框 10 个、局部处理的框 30 个：edit_ops 最大约 %d 字节，带处理记录 %d 字节（上限 32 KiB）", b, full)
}

// mustSettingsJSON 是 edit_ops 里的 settings。
func mustSettingsJSON(t *testing.T, editOps []byte) json.RawMessage {
	var v struct{ Settings json.RawMessage }
	if err := json.Unmarshal(editOps, &v); err != nil {
		t.Fatal(err)
	}
	return v.Settings
}

// 章框跟着几何走（M19-3）：旋转 90/180/270、纠斜、弯曲矫正、裁掉、涂白、几样一起，以及预览的缩小图上，换过去的框都包住红章的
// 每个红像素，而且不会大出很多。
func TestSealZonesFollowGeometry(t *testing.T) {
	src := plain(600, 800, 255, 255, 255)
	disk(src, 430, 610, 100, 210, 40, 40)
	box := SealBox{X: 380, Y: 560, W: 100, H: 100}
	grid := &Dewarp{Cols: 3, Rows: 3, DY: []int{80, -60, 120, 0, 90, -40, -100, 30, 60}}
	small := downscale(src, 300, 400)
	for _, tc := range []struct {
		name  string
		img   *Raster
		st    Settings
		slack int // 换过去的框比红章的外接框每边最多大这么多
	}{
		{"不动", src, Settings{}, 0},
		{"右转", src, Settings{Rotate: 90}, 0},
		{"转 180", src, Settings{Rotate: 180}, 0},
		{"左转", src, Settings{Rotate: 270}, 0},
		{"纠斜", src, Settings{Deskew: &Deskew{Angle: 4.5}}, 12},
		{"右转再纠斜", src, Settings{Rotate: 90, Deskew: &Deskew{Angle: -7}}, 16},
		{"弯曲矫正", src, Settings{Dewarp: grid}, 16}, // 按整个网格最大的位移（120 → 10 像素）加高
		{"裁掉", src, Settings{Crop: &Crop{X: 200, Y: 300, W: 300, H: 400, Mode: CropCut}}, 0},
		{"裁掉一半章", src, Settings{Crop: &Crop{X: 100, Y: 100, W: 340, H: 540, Mode: CropCut}}, 0},
		{"涂白", src, Settings{Crop: &Crop{X: 200, Y: 300, W: 300, H: 400, Mode: CropFill}}, 0},
		{"左转、纠斜、弯曲矫正、裁掉", src, Settings{Rotate: 270, Deskew: &Deskew{Angle: 3}, Dewarp: grid,
			Crop: &Crop{X: 150, Y: 50, W: 500, H: 500, Mode: CropCut}}, 22},
		{"预览：不动", small, Settings{}, 1},
		{"预览：右转、纠斜、裁掉", small, Settings{Rotate: 90, Deskew: &Deskew{Angle: 2.5},
			Crop: &Crop{X: 100, Y: 200, W: 600, H: 350, Mode: CropCut}}, 6},
	} {
		tc.st.Seals = []SealBox{box}
		geo, _, err := plainEnv.Render(tc.img, tc.st, sealInfo, true)
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := plainEnv.Render(tc.img, tc.st, sealInfo, false)
		if err != nil {
			t.Fatal(err)
		}
		z := tc.st.sealZonesAt(sealInfo, geo.W, geo.H)
		if z.h != out.H {
			t.Fatalf("%s：%d 行，图有 %d 行", tc.name, z.h, out.H)
		}
		rx0, ry0, rx1, ry1 := out.W, out.H, -1, -1 // 红像素的外接框
		for y := 0; y < out.H; y++ {
			c := z.cursor(y)
			for x := 0; x < out.W; x++ {
				if p := out.Pix[(y*out.W+x)*3:]; int(p[0])-int(p[1]) <= 100 {
					continue
				}
				rx0, ry0, rx1, ry1 = min(rx0, x), min(ry0, y), max(rx1, x), max(ry1, y)
				if !c.in(x) {
					t.Fatalf("%s：红像素 (%d, %d) 不在换过去的框里", tc.name, x, y)
				}
			}
		}
		if rx1 < 0 {
			t.Fatalf("%s：图上没有红章", tc.name)
		}
		zx0, zy0, zx1, zy1 := out.W, out.H, -1, -1
		for y := range z.h {
			for _, sp := range z.row(y) {
				zx0, zy0, zx1, zy1 = min(zx0, sp[0]), min(zy0, y), max(zx1, sp[1]-1), max(zy1, y)
			}
		}
		if rx0-zx0 > tc.slack || ry0-zy0 > tc.slack || zx1-rx1 > tc.slack || zy1-ry1 > tc.slack {
			t.Errorf("%s：框 (%d,%d)–(%d,%d) 比红章 (%d,%d)–(%d,%d) 大太多", tc.name, zx0, zy0, zx1, zy1, rx0, ry0, rx1, ry1)
		}
	}
	// 框在图外、空的：哪里都没有；没有 seals：nil（整张）。
	out := Settings{Seals: []SealBox{{X: 700, Y: 10, W: 50, H: 50}}}.sealZonesAt(sealInfo, 600, 800)
	if !out.empty() || !(Settings{Seals: []SealBox{}}).sealZonesAt(sealInfo, 600, 800).empty() {
		t.Error("图外的框、空的章框：哪里都不该有")
	}
	if (Settings{}).sealZonesAt(sealInfo, 600, 800) != nil {
		t.Error("没有 seals 应当是 nil")
	}
}

// 印章增强按章框（M19-3）：有框时框外一个字节都不变（红头、红笔字都不动），框里和按颜色时一样（红章加深）；`[]` 什么都不变；
// 没有 seals 照旧按颜色（红头也加深）。转过的图同样。
func TestSealEnhanceInsideBoxes(t *testing.T) {
	src := sealPage()
	orig := bytes.Clone(src.Pix)
	ring := [2]int{420, 600 + 65} // 环上（下边，不在黑字上）的点
	for _, rot := range []int{0, 90} {
		base := Settings{Rotate: rot}
		plainOut, _, _ := plainEnv.Render(src, base, sealInfo, false) // 只转，不增强
		byColor, _, _ := plainEnv.Render(src, Settings{Rotate: rot, Seal: level("medium")}, sealInfo, false)
		st := Settings{Rotate: rot, Seal: level("medium"), Seals: []SealBox{sealBoxAt}}
		out, _, err := plainEnv.Render(src, st, sealInfo, false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(src.Pix, orig) {
			t.Fatal("输入不能改")
		}
		z := st.sealZonesAt(sealInfo, out.W, out.H)
		if x, y, bad := diffOutside(out, plainOut, z); bad {
			t.Errorf("转 %d°：框外的 (%d, %d) 变了", rot, x, y)
		}
		if _, _, bad := diffOutside(byColor, plainOut, z); !bad {
			t.Errorf("转 %d°：按颜色时框外的红头应当也加深", rot)
		}
		if _, _, bad := diffOutside(out, byColor, invert(z, out.W)); bad {
			t.Errorf("转 %d°：框里应当和按颜色时一样", rot)
		}
		rx, ry := ring[0], ring[1]
		if rot == 90 {
			rx, ry = sealInfo.Height-1-ring[1], ring[0]
		}
		if lumaAt(out, rx, ry) >= lumaAt(plainOut, rx, ry) {
			t.Errorf("转 %d°：红章应当加深", rot)
		}
		none, _, _ := plainEnv.Render(src, Settings{Rotate: rot, Seal: level("large"), Seals: []SealBox{}}, sealInfo, false)
		if !bytes.Equal(none.Pix, plainOut.Pix) {
			t.Errorf("转 %d°：seals 是空的时印章增强应当什么都不变", rot)
		}
	}
}

// invert 是 z 以外的部分（w 宽）：diffOutside(…, invert(z)) 只看 z 里面。每行一段。
func invert(z *sealZones, w int) *sealZones {
	out := &sealZones{h: z.h}
	for y := range z.h {
		var row [][2]int
		x := 0
		for _, sp := range z.row(y) {
			if sp[0] > x {
				row = append(row, [2]int{x, sp[0]})
			}
			x = sp[1]
		}
		if x < w {
			row = append(row, [2]int{x, w})
		}
		out.ys, out.spans = append(out.ys, y), append(out.spans, row)
	}
	return out
}

// 背景白化 + 印章增强（M19-3）：有章框时"淡章不拉白"只在框里——框外的淡粉笔画和只开背景白化时一样被拉白，框里的淡章保住。
func TestWhitenSealKeepInsideBoxes(t *testing.T) {
	src := plain(600, 800, 236, 226, 196)
	rect(src, 100, 190, 112, 210, 236, 200, 180)                    // 框外的淡粉笔画
	stampRing(src, 420, 600, 60, 70, [3]float64{205, 30, 40}, 0.15) // 框里的淡章
	st := Settings{Whiten: level("medium"), Seal: level("medium"), Seals: []SealBox{sealBoxAt}}
	out, _, _ := plainEnv.Render(src, st, sealInfo, false)
	whitened, _, _ := plainEnv.Render(src, Settings{Whiten: level("medium")}, sealInfo, false)
	byColor, _, _ := plainEnv.Render(src, Settings{Whiten: level("medium"), Seal: level("medium")}, sealInfo, false)
	z := st.sealZonesAt(sealInfo, out.W, out.H)
	if x, y, bad := diffOutside(out, whitened, z); bad {
		t.Errorf("框外的 (%d, %d) 应当和只开背景白化时一样", x, y)
	}
	if _, s := hueSat(byColor, 106, 200); s < 0.05 {
		t.Fatalf("按颜色时框外的淡粉笔画应当保住（饱和度 %.2f），测试图不对", s)
	}
	if _, s := hueSat(out, 106, 200); s > 0.02 {
		t.Errorf("框外的淡粉笔画应当拉白，饱和度 %.2f", s)
	}
	if _, s := hueSat(out, 485, 600); s < 0.15 {
		t.Errorf("框里的淡章应当保住、加深，饱和度 %.2f", s)
	}
	if _, s := hueSat(whitened, 485, 600); s > 0.1 {
		t.Errorf("只开背景白化时淡章应当拉白，饱和度 %.2f（测试图不对）", s)
	}
}

// 文字增强按章框（M19-3，假模型给两行文字）：没有 seals 时红笔字、红章都不加深；有框时框外的淡红笔字加深（色相不变），框里的
// 红章一个字节都不变，框里的黑字照常加深；`[]` 时红笔字加深，章上落在文字行里的部分也加深。
func TestTextEnhanceSealBoxes(t *testing.T) {
	src := sealPage()
	fm := &fakeModels{boxes: []TextBox{lineBox(300, 200, 520, 60, 0), lineBox(300, 600, 560, 60, 0)}, boxesOK: true}
	env := fakeEnv(fm, nil)
	render := func(seals []SealBox) *Raster {
		t.Helper()
		out, _, err := env.Render(src, Settings{TextEnhance: level("medium"), Seals: seals}, sealInfo, false)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pen := [2]int{106, 200}
	h0, _ := hueSat(src, pen[0], pen[1])
	ringChanged := func(out *Raster) bool { // 文字行里的红章像素有没有变
		for y := 570; y < 630; y++ {
			for x := sealBoxAt.X; x < sealBoxAt.X+sealBoxAt.W; x++ {
				i := (y*600 + x) * 3
				if p := src.Pix[i:]; int(p[0])-int(p[1]) > 80 && !bytes.Equal(out.Pix[i:i+3], p[:3]) {
					return true
				}
			}
		}
		return false
	}
	absent := render(nil)
	if lumaAt(absent, pen[0], pen[1]) != lumaAt(src, pen[0], pen[1]) || ringChanged(absent) {
		t.Error("没有 seals：红笔字、红章都不该加深")
	}
	boxed := render([]SealBox{sealBoxAt})
	if l0, l := lumaAt(src, pen[0], pen[1]), lumaAt(boxed, pen[0], pen[1]); l >= l0-10 {
		t.Errorf("有框：框外的淡红笔字应当加深，亮度 %d → %d", l0, l)
	}
	if h, _ := hueSat(boxed, pen[0], pen[1]); math.Abs(math.Remainder(h-h0, 360)) > 6 {
		t.Errorf("有框：红笔字的色相 %.1f → %.1f，应当不变", h0, h)
	}
	if ringChanged(boxed) {
		t.Error("有框：框里的红章不该变")
	}
	if lumaAt(boxed, 320, 600) >= lumaAt(src, 320, 600) {
		t.Error("有框：框外的黑字应当照常加深")
	}
	none := render([]SealBox{})
	if lumaAt(none, pen[0], pen[1]) >= lumaAt(src, pen[0], pen[1])-10 || !ringChanged(none) {
		t.Error("seals 是空的：红笔字、章上落在文字行里的部分都应当加深")
	}
}

// fakeSeals 是假的版面检测器：在给它的图上找明显偏红的像素，外接框当一个章（分数 0.9），再加上 extra；照片是 photos；down 时
// 测不了（原因 fail）。
type fakeSeals struct {
	extra  []FoundBox
	photos []FoundBox
	down   bool
	fail   string
	got    [2]int // 给它的图的宽高
	want   []LayoutWant
}

func (f *fakeSeals) DetectLayout(img *Raster, want LayoutWant) LayoutFound {
	f.got = [2]int{img.W, img.H}
	f.want = append(f.want, want)
	var out LayoutFound
	if f.down {
		out.Seals.Reason, out.Photos.Reason = f.fail, f.fail
		return out
	}
	if want.Photos {
		out.Photos = FoundSet{OK: true, Boxes: f.photos}
	}
	if !want.Seals {
		return out
	}
	x0, y0, x1, y1 := img.W, img.H, -1, -1
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			if p := img.Pix[(y*img.W+x)*3:]; int(p[0])-int(p[1]) > 60 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	boxes := append([]FoundBox(nil), f.extra...)
	if x1 >= 0 {
		boxes = append(boxes, FoundBox{X: float64(x0), Y: float64(y0), W: float64(x1 - x0 + 1), H: float64(y1 - y0 + 1), Score: 0.9})
	}
	out.Seals = FoundSet{OK: true, Boxes: boxes}
	return out
}

// 在预览上找印章（M19-3）：缩小图按方向转过再给检测器，框换回原图转正后的全尺寸坐标（包住红章、差不多一样大），按分数取前
// 20 个，坏的框不要；没有检测器、测不了时说清楚。
func TestDetectSealsMapsBack(t *testing.T) {
	src := plain(600, 800, 255, 255, 255)
	disk(src, 430, 610, 100, 210, 40, 40) // 全尺寸的外接框 [380, 480)×[560, 660)
	small := downscale(src, 300, 400)
	var junk []FoundBox
	for i := range 25 {
		junk = append(junk, FoundBox{X: float64(i * 5), Y: 3, W: 4, H: 4, Score: 0.1 + float64(i)*0.01})
	}
	junk = append(junk, FoundBox{X: 1, Y: 1, W: 0, H: 5, Score: 1}, FoundBox{X: math.NaN(), Y: 1, W: 5, H: 5, Score: 1},
		FoundBox{X: 500, Y: 1, W: 5, H: 5, Score: 1}) // 宽是 0、不是数、整个在图外
	for _, deg := range []int{0, 90, 180, 270} {
		fs := &fakeSeals{extra: junk}
		env := NewEnv(EnvConfig{Layout: fs, Memory: plainEnv.memory})
		res := (&Preview{env: env, Img: small, Info: sealInfo}).Detector().DetectLayout(deg, LayoutWant{Seals: true}).Seals
		if res.Status != FindDetected || len(res.Boxes) != MaxSeals {
			t.Fatalf("转 %d°：%+v", deg, res)
		}
		if gw, gh := GeometrySize(300, 400, deg); fs.got != [2]int{gw, gh} {
			t.Errorf("转 %d°：给检测器的图 %v，应为 %d×%d", deg, fs.got, gw, gh)
		}
		b := res.Boxes[0]
		if b.X > 380 || b.Y > 560 || b.X+b.W < 480 || b.Y+b.H < 660 || b.X < 376 || b.Y < 556 || b.X+b.W > 484 || b.Y+b.H > 664 {
			t.Errorf("转 %d°：换回来的框 %+v，应包住 (380,560)–(480,660)、差不多一样大", deg, b)
		}
		for _, o := range res.Boxes[1:] { // 剩下 19 个是分数最高的那几个小框（i = 6～24）
			if o.W > 10 || o.H > 10 {
				t.Errorf("转 %d°：多出的框 %+v", deg, o)
			}
		}
	}
	// 分数从高到低，坏的框不要，最多 20 个。
	got := boxesToOriginal(junk, 0, 300, 400, 600, 800, MaxSeals)
	if len(got) != MaxSeals || got[0] != (SealBox{X: 240, Y: 6, W: 8, H: 8}) || got[19] != (SealBox{X: 50, Y: 6, W: 8, H: 8}) {
		t.Errorf("取前 20 个：%v", got)
	}
	if got := boxesToOriginal(nil, 0, 300, 400, 600, 800, MaxSeals); got == nil || len(got) != 0 {
		t.Errorf("没有章应当是空的、不是 nil：%#v", got)
	}
	for _, tc := range []struct {
		name   string
		sd     LayoutDetector
		status string
		reason string
	}{
		{"没有检测器", nil, FindNoDetector, ""},
		{"测不了", &fakeSeals{down: true, fail: "服务端没有版面模型"}, FindUnavailable, "服务端没有版面模型"},
		{"测不了、没说原因", &fakeSeals{down: true}, FindUnavailable, "印章检测没有给出结果"},
	} {
		env := NewEnv(EnvConfig{Layout: tc.sd, Memory: plainEnv.memory})
		res := (&Preview{env: env, Img: small, Info: sealInfo}).Detector().DetectLayout(0, LayoutWant{Seals: true}).Seals
		if res.Status != tc.status || res.Reason != tc.reason || res.Boxes != nil {
			t.Errorf("%s：%+v", tc.name, res)
		}
	}
}

// 检测接口的入口（M19-4）：在预览图（只按文件里的方向转正，不再转）上找，框换回原图转正后的全尺寸坐标、带分数、分数高的在前，
// 和合成时不转（deg 0）换回来的框一样；没有章是空的（不是 nil）；没有检测器、测不了时说清楚。
func TestPreviewDetectSeals(t *testing.T) {
	src := plain(600, 800, 255, 255, 255)
	disk(src, 430, 610, 100, 210, 40, 40) // 全尺寸的外接框 [380, 480)×[560, 660)
	small := downscale(src, 300, 400)
	fs := &fakeSeals{extra: []FoundBox{{X: 10, Y: 10, W: 4, H: 4, Score: 0.5}, {X: 1, Y: 1, W: 0, H: 5, Score: 1}}}
	pv := &Preview{env: NewEnv(EnvConfig{Layout: fs, Memory: plainEnv.memory}), Img: small, Info: sealInfo}
	res := pv.DetectLayout(LayoutWant{Seals: true}).Seals
	if fs.got != [2]int{300, 400} {
		t.Errorf("给检测器的图 %v，应为缩小图本身 300×400", fs.got)
	}
	if res.Status != FindDetected || res.Reason != "" || len(res.Items) != 2 || res.Items[0].Score != 0.9 ||
		res.Items[1] != (ScoredBox{Box{X: 20, Y: 20, W: 8, H: 8}, 0.5}) {
		t.Fatalf("%+v", res)
	}
	if b := res.Items[0].Box; b.X > 380 || b.Y > 560 || b.X+b.W < 480 || b.Y+b.H < 660 || b.X < 376 || b.Y < 556 ||
		b.X+b.W > 484 || b.Y+b.H > 664 {
		t.Errorf("换回来的框 %+v，应包住 (380,560)–(480,660)、差不多一样大", b)
	}
	if want := pv.Detector().DetectLayout(0, LayoutWant{Seals: true}).Seals.Boxes; len(want) != 2 || want[0] != res.Items[0].Box || want[1] != res.Items[1].Box {
		t.Errorf("和合成时不转的结果不一样：%+v，%+v", want, res.Items)
	}
	fs.extra = nil
	blank := &Preview{env: pv.env, Img: plain(300, 400, 255, 255, 255), Info: sealInfo}
	if r := blank.DetectLayout(LayoutWant{Seals: true}).Seals; r.Status != FindDetected || r.Items == nil || len(r.Items) != 0 {
		t.Errorf("没有章应当是空的、不是 nil：%#v", r)
	}
	for _, tc := range []struct {
		name   string
		sd     LayoutDetector
		status string
		reason string
	}{
		{"没有检测器", nil, FindNoDetector, ""},
		{"测不了", &fakeSeals{down: true, fail: "服务端没有版面模型"}, FindUnavailable, "服务端没有版面模型"},
		{"测不了、没说原因", &fakeSeals{down: true}, FindUnavailable, "印章检测没有给出结果"},
	} {
		env := NewEnv(EnvConfig{Layout: tc.sd, Memory: plainEnv.memory})
		if r := (&Preview{env: env, Img: small, Info: sealInfo}).DetectLayout(LayoutWant{Seals: true}).Seals; r.Status != tc.status || r.Reason != tc.reason ||
			r.Items != nil {
			t.Errorf("%s：%+v", tc.name, r)
		}
	}
}
