package imageedit

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"slices"
	"testing"

	"doclite/imaging/imagehdr"
)

// textPage 画一页"文字"：w×h 的纸（亮度 245）上一行行小黑块（像字，大小、笔画随机），左上角在 (ox, oy)，画在 canvas 上。
func textPage(canvas *Raster, ox, oy, w, h int, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	set := func(x, y int, v byte) {
		x, y = ox+x, oy+y
		if x >= 0 && y >= 0 && x < canvas.W && y < canvas.H {
			for c := 0; c < canvas.Ch; c++ {
				canvas.Pix[(y*canvas.W+x)*canvas.Ch+c] = v
			}
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			set(x, y, 245)
		}
	}
	const glyph, pitch, lineH = 18, 22, 44
	margin := w / 8
	for y := h / 10; y+glyph < h*85/100; y += lineH {
		end := w - margin - rng.Intn(w/5)
		for x := margin; x+glyph < end; x += pitch {
			for k := 0; k < 3+rng.Intn(3); k++ { // 几笔横竖
				if rng.Intn(2) == 0 {
					yy, x0, x1 := rng.Intn(glyph), rng.Intn(glyph/2), glyph/2+rng.Intn(glyph/2)
					for xx := x0; xx < x1; xx++ {
						set(x+xx, y+yy, 25)
						set(x+xx, y+yy+1, 25)
					}
				} else {
					xx, y0, y1 := rng.Intn(glyph), rng.Intn(glyph/2), glyph/2+rng.Intn(glyph/2)
					for yy := y0; yy < y1; yy++ {
						set(x+xx, y+yy, 25)
						set(x+xx+1, y+yy, 25)
					}
				}
			}
		}
	}
	// 贴近纸边的页码
	for yy := h - 30; yy < h-18; yy++ {
		for xx := w/2 - 20; xx < w/2+20; xx++ {
			set(xx, yy, 30)
		}
	}
}

func fillRaster(w, h, ch int, v byte) *Raster {
	r := newRaster(w, h, ch)
	for i := range r.Pix {
		r.Pix[i] = v
	}
	return r
}

// 自动纠斜：画好的"文字"页转几个角度，测出的要在 0.15° 以内；空白页、照片样的图、太少的字测不出。
func TestDetectSkew(t *testing.T) {
	for _, a := range []float64{0, 0.4, 3.7, -6.2, 12} {
		page := fillRaster(900, 1250, 3, 245)
		textPage(page, 0, 0, 900, 1250, 7)
		skewed := deskew(page, -a) // 逆时针转 a 度：要顺时针转 a 度才正
		got, ok := detectSkew(skewed)
		if !ok || math.Abs(got-a) > 0.15 {
			t.Errorf("歪 %.1f°：测出 %.1f°（%v）", a, got, ok)
		}
	}
	// 歪得超出 ±15°：峰顶在范围的边上，不当成 15°（M21-2）。
	far := fillRaster(900, 1250, 3, 245)
	textPage(far, 0, 0, 900, 1250, 7)
	if a, ok := detectSkew(deskew(far, -19)); ok {
		t.Errorf("歪 19°（超出范围）不该测出：%.1f°", a)
	}
	blank := fillRaster(900, 1250, 1, 240)
	rng := rand.New(rand.NewSource(3))
	for i := range blank.Pix {
		blank.Pix[i] -= byte(rng.Intn(12))
	}
	for i := 0; i < 30; i++ { // 几个污点
		x, y := rng.Intn(890), rng.Intn(1240)
		for k := 0; k < 9; k++ {
			blank.Pix[(y+k/3)*900+x+k%3] = 40
		}
	}
	if a, ok := detectSkew(blank); ok {
		t.Errorf("空白页不该测出：%.1f°", a)
	}
	photo := fillRaster(900, 1250, 3, 200)
	for i := 0; i < 40; i++ { // 大小不一的深浅圆块
		cx, cy, rad, v := rng.Intn(900), rng.Intn(1250), 40+rng.Intn(200), byte(rng.Intn(200))
		for y := max(0, cy-rad); y < min(1250, cy+rad); y++ {
			for x := max(0, cx-rad); x < min(900, cx+rad); x++ {
				if (x-cx)*(x-cx)+(y-cy)*(y-cy) < rad*rad {
					i := (y*900 + x) * 3
					photo.Pix[i], photo.Pix[i+1], photo.Pix[i+2] = v, v/2, 255-v
				}
			}
		}
	}
	if a, ok := detectSkew(photo); ok {
		t.Errorf("照片样的图不该测出：%.1f°", a)
	}
}

// 自动去黑边：纸在黑底上（左、上有黑边）给框，框住纸面、不切到页码；纸歪着放在黑底板上、纠斜之后也能框住；没有黑边为 nil。
func TestDetectCrop(t *testing.T) {
	canvas := fillRaster(960, 1290, 3, 20)
	textPage(canvas, 60, 40, 900, 1250, 11)
	x0, y0, x1, y1, ok := detectCrop(canvas, nil)
	if !ok || x0 < 60 || x0 > 60+12 || y0 < 40 || y0 > 40+12 || x1 != 960 || y1 != 1290 {
		t.Fatalf("左、上黑边：框 (%d,%d)-(%d,%d) %v", x0, y0, x1, y1, ok)
	}
	if y1 < 40+1250-18 { // 页码在纸的最下面 18–30 像素
		t.Fatalf("切到了页码：y1 = %d", y1)
	}
	plain := fillRaster(900, 1250, 1, 245)
	textPage(plain, 0, 0, 900, 1250, 11)
	if _, _, _, _, ok := detectCrop(plain, nil); ok {
		t.Fatal("没有黑边不该给框")
	}

	// 纸逆时针转 4° 放在黑底板上：Preview 上先测角度，再按这个角度纠斜后找纸面（全尺寸就是这张图）。
	board := fillRaster(1100, 1450, 3, 25)
	paper := fillRaster(900, 1250, 3, 245)
	textPage(paper, 0, 0, 900, 1250, 5)
	rot := deskew(withBorder(paper, 100, 25), -4) // 先放在底板中间（边上 100 像素），整张转 4°，补白的角再涂黑
	for i := range rot.Pix {
		board.Pix[i] = rot.Pix[i]
	}
	m := outsideMask(board.W, board.H, -4, nil)
	for i, out := range m {
		if out {
			for c := 0; c < 3; c++ {
				board.Pix[i*3+c] = 25
			}
		}
	}
	pv := &Preview{env: plainEnv, Img: board}
	pv.Info.Width, pv.Info.Height = board.W, board.H
	det := pv.Detector()
	a, ok := det.DetectDeskew(0)
	if !ok || math.Abs(a-4) > 0.15 {
		t.Fatalf("底板上的纸：测出 %.1f°（%v）", a, ok)
	}
	c := det.DetectCrop(0, a, nil)
	// 纠斜之后纸在中间 (100, 100)–(1000, 1350)。
	if c == nil || c.X < 100 || c.X > 118 || c.Y < 100 || c.Y > 118 || c.X+c.W > 1000 || c.X+c.W < 982 ||
		c.Y+c.H > 1350 || c.Y+c.H < 1332 {
		t.Fatalf("底板上的纸：框 %+v", c)
	}
}

// 黑边和图边之间隔着一圈白框（扫描软件补的，M21-2）：照样找得到，框住纸面；黑条上压着页码（伸进纸面）时那条边不裁；
// 只有白框、没有黑条的不裁。
func TestDetectCropFrame(t *testing.T) {
	const w, h = 960, 1290
	page := func(glyph bool) *Raster {
		r := fillRaster(w, h, 3, 252)
		textPage(r, 26, 0, w-26, h-24, 11)
		rect(r, 12, 0, 26, h, 20, 20, 20)     // 左边：12 像素白框、14 像素黑条
		rect(r, 0, h-24, w, h-10, 20, 20, 20) // 下边：10 像素白框、14 像素黑条
		if glyph {
			rect(r, 470, h-60, 486, h-18, 20, 20, 20) // 页码压在下边的黑条上
		}
		return r
	}
	x0, y0, x1, y1, ok := detectCrop(page(false), nil)
	if !ok || x0 < 26 || x0 > 26+12 || y0 != 0 || x1 != w || y1 > h-24 || y1 < h-24-12 {
		t.Fatalf("隔着白框的黑条：框 (%d,%d)-(%d,%d) %v", x0, y0, x1, y1, ok)
	}
	x0, y0, x1, y1, ok = detectCrop(page(true), nil)
	if !ok || x0 < 26 || x0 > 26+12 || y1 != h {
		t.Fatalf("黑条上压着页码：框 (%d,%d)-(%d,%d) %v，下边应不裁", x0, y0, x1, y1, ok)
	}
	plain := fillRaster(w, h, 3, 252)
	textPage(plain, 12, 10, w-24, h-20, 11)
	if _, _, _, _, ok := detectCrop(plain, nil); ok {
		t.Fatal("只有白框不该给框")
	}
}

// withBorder 在 r 四周加 n 像素、亮度 v 的边。
func withBorder(r *Raster, n int, v byte) *Raster {
	out := fillRaster(r.W+2*n, r.H+2*n, r.Ch, v)
	for y := 0; y < r.H; y++ {
		copy(out.Pix[((y+n)*out.W+n)*r.Ch:], r.Pix[y*r.W*r.Ch:(y+1)*r.W*r.Ch])
	}
	return out
}

// fakeDetector 是合并用的假检测：记下调用时的参数。
type fakeDetector struct {
	angle     float64
	angleOK   bool
	box       *Crop
	calls     []string
	cropDeg   int
	cropTilt  float64
	orient    int
	orientOK  bool
	holes     []EraseBox
	holesDeg  int
	holesTilt float64
	grid      *Dewarp // DetectDewarp 的结果（M14）
	dewarpDeg int
	gridSeen  *Dewarp     // DetectCrop、DetectHoles 收到的网格
	noSpine   bool        // DetectSpine 找不到（M21-3）
	photos    PhotoResult // DetectLayout 的照片（M21-3；Status 为空：没有检测器）
}

func (f *fakeDetector) DetectDewarp(deg int, angle float64) *Dewarp {
	f.calls = append(f.calls, "dewarp")
	f.dewarpDeg = deg
	return f.grid.clone()
}

func (f *fakeDetector) DetectOrient() (int, bool) {
	f.calls = append(f.calls, "orient")
	return f.orient, f.orientOK
}

func (f *fakeDetector) DetectLayout(_ int, want LayoutWant) LayoutResult {
	f.calls = append(f.calls, "layout")
	var out LayoutResult
	if want.Seals {
		out.Seals.Status = SealsNoDetector
	}
	if want.Photos {
		out.Photos = f.photos
		if out.Photos.Status == "" {
			out.Photos.Status = SealsNoDetector
		}
	}
	return out
}

// DetectSpine：noSpine 时找不到书脊阴影（M21-3），否则找得到。
func (f *fakeDetector) DetectSpine(Settings) bool {
	f.calls = append(f.calls, "spine")
	return !f.noSpine
}

func (f *fakeDetector) DetectHoles(deg int, angle float64, dw *Dewarp) []EraseBox {
	f.calls = append(f.calls, "holes")
	f.gridSeen = dw
	f.holesDeg, f.holesTilt = deg, angle
	return append([]EraseBox(nil), f.holes...)
}

func (f *fakeDetector) DetectDeskew(deg int) (float64, bool) {
	f.calls = append(f.calls, "deskew")
	return f.angle, f.angleOK
}

func (f *fakeDetector) DetectCrop(deg int, angle float64, dw *Dewarp) *Crop {
	f.calls = append(f.calls, "crop")
	f.gridSeen = dw
	f.cropDeg, f.cropTilt = deg, angle
	if f.box == nil {
		return nil
	}
	c := *f.box
	return &c
}

// 每页的合并：转（框跟着转，同 web 的 rotateCrop）、自动纠斜（< 0.3° 不纠、测不出不变）、自动去黑边（找不到不变）、
// 去噪点、背景白化、二值化按 ops 写进去，只改打开的项；比较时不看 auto。
func TestMerge(t *testing.T) {
	// 原图 1000×600（转正后）。原来转了 90°（1000 宽变 600 宽）：W×H = 600×1000，框 (10, 20, 100, 200)。
	cur := Settings{Rotate: 90, Deskew: &Deskew{Angle: 2}, Crop: &Crop{X: 10, Y: 20, W: 100, H: 200, Mode: CropFill}}
	for _, tc := range []struct {
		delta int
		want  Crop
		rot   int
	}{
		{90, Crop{X: 1000 - 220, Y: 10, W: 200, H: 100, Mode: CropFill}, 180},
		{180, Crop{X: 600 - 110, Y: 1000 - 220, W: 100, H: 200, Mode: CropFill}, 270},
		{270, Crop{X: 20, Y: 600 - 110, W: 200, H: 100, Mode: CropFill}, 0},
	} {
		got := RotateSettings(cur, tc.delta, 1000, 600)
		if got.Rotate != tc.rot || *got.Crop != tc.want || got.Deskew.Angle != 2 {
			t.Errorf("再转 %d°：%+v %+v", tc.delta, got, *got.Crop)
		}
		if err := got.Check(1000, 600); err != nil {
			t.Errorf("再转 %d° 后框出界：%v", tc.delta, err)
		}
	}
	back := cur
	for i := 0; i < 4; i++ {
		back = RotateSettings(back, 90, 1000, 600)
	}
	if !Same(back, cur) || cur.Crop.X != 10 {
		t.Fatalf("转四次 90° 应回到原样（且不改原来的）：%+v", back)
	}

	// 只开自动纠斜：测出 0.2° → 不纠斜；测出 −3.4° → 记成具体数值、auto；测不出 → 不变。框不动。
	f := &fakeDetector{angle: 0.2, angleOK: true}
	got := Merge(cur, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, f)
	if got.Deskew != nil || *got.Crop != *cur.Crop || got.Rotate != 90 {
		t.Fatalf("0.2° 应不纠斜：%+v", got)
	}
	f = &fakeDetector{angle: -3.4, angleOK: true}
	got = Merge(cur, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, f)
	if got.Deskew == nil || got.Deskew.Angle != -3.4 || !got.Deskew.Auto || len(f.calls) != 1 {
		t.Fatalf("−3.4° 应纠斜：%+v %v", got, f.calls)
	}
	got = Merge(cur, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{})
	if !Same(got, cur) {
		t.Fatalf("测不出应不变：%+v", got)
	}

	// 转 + 自动纠斜 + 去黑边：去黑边在转过、纠斜之后的图上测（用这次测出的角度），框记成具体数值。
	f = &fakeDetector{angle: 1.5, angleOK: true, box: &Crop{X: 5, Y: 6, W: 500, H: 900}}
	got = Merge(cur, Ops{Rotate: 270, Deskew: true, Crop: &OpsCrop{Mode: CropCut}}, 1000, 600, imagehdr.ColorColor, f)
	if got.Rotate != 0 || got.Deskew.Angle != 1.5 || f.cropDeg != 0 || f.cropTilt != 1.5 ||
		*got.Crop != (Crop{X: 5, Y: 6, W: 500, H: 900, Mode: CropCut, Auto: true}) {
		t.Fatalf("转、纠斜、去黑边：%+v %+v", got, f)
	}
	// 去黑边找不到：框不变（跟着转过的）。
	got = Merge(cur, Ops{Rotate: 180, Crop: &OpsCrop{Mode: CropCut}}, 1000, 600, imagehdr.ColorColor, &fakeDetector{})
	if *got.Crop != (Crop{X: 490, Y: 780, W: 100, H: 200, Mode: CropFill}) {
		t.Fatalf("找不到黑边时框应不变：%+v", *got.Crop)
	}

	// 比较不看 auto；0° 和不纠斜一样。
	a := Settings{Deskew: &Deskew{Angle: 0}, Crop: &Crop{X: 1, Y: 2, W: 3, H: 4, Mode: CropCut, Auto: true}}
	b := Settings{Crop: &Crop{X: 1, Y: 2, W: 3, H: 4, Mode: CropCut}}
	if !Same(a, b) || Same(a, Settings{}) || Same(b, Settings{Rotate: 90, Crop: b.Crop}) {
		t.Fatal("Same 不对")
	}

	// 清理三项：按 ops 写进去（覆盖原来的档位），其他项不动；初始参数（WithCleanup）和合并的结果这三项一样。
	withClean := cur
	withClean.Whiten = level("small")
	ops := Ops{Despeckle: level("medium"), Whiten: level("large"), Binarize: &Binarize{Threshold: 0}}
	got = Merge(withClean, ops, 1000, 600, imagehdr.ColorColor, &fakeDetector{})
	if *got.Despeckle != "medium" || *got.Whiten != "large" || got.Binarize == nil || got.Binarize.Threshold != 0 ||
		*got.Crop != *cur.Crop || got.Rotate != 90 || *withClean.Whiten != "small" || Same(got, withClean) {
		t.Fatalf("清理三项的合并：%+v", got)
	}
	if init := WithCleanup(withClean, ops, imagehdr.ColorColor); !Same(init, got) {
		t.Fatalf("初始参数应和合并的结果一样：%+v", init)
	}
	if !Same(Merge(got, ops, 1000, 600, imagehdr.ColorColor, &fakeDetector{}), got) {
		t.Fatal("已经是这几项的页应不变（跳过）")
	}

	// BatchOps 的写法。
	ops, err := ParseOps(json.RawMessage(`{"rotate":270,"deskew":true,"crop":{"mode":"fill"},"despeckle":null}`))
	if err != nil || ops.Rotate != 270 || !ops.Deskew || ops.Crop.Mode != CropFill || ops.Despeckle != nil {
		t.Fatalf("ParseOps：%+v %v", ops, err)
	}
	ops, err = ParseOps(json.RawMessage(`{"despeckle":"small","whiten":"medium","binarize":{"threshold":128}}`))
	if err != nil || *ops.Despeckle != "small" || *ops.Whiten != "medium" || ops.Binarize.Threshold != 128 {
		t.Fatalf("ParseOps 清理三项：%+v %v", ops, err)
	}
	if raw, _ := json.Marshal(ops); string(raw) != `{"despeckle":"small","whiten":"medium","binarize":{"threshold":128}}` {
		t.Fatalf("Ops 的 JSON：%s", raw)
	}
	if raw, _ := json.Marshal(Ops{Deskew: true}); string(raw) != `{"deskew":true}` {
		t.Fatalf("Ops 的 JSON：%s", raw)
	}
	for raw, code := range map[string]string{
		`{}`:                      CodeInvalidSettings,
		`{"deskew":false}`:        CodeInvalidSettings,
		`{"rotate":45}`:           CodeInvalidSettings,
		`{"crop":{"mode":"x"}}`:   CodeInvalidSettings,
		`{"deskew":true,"x":1}`:   CodeInvalidSettings,
		`[]`:                      CodeInvalidSettings,
		`{"whiten":"huge"}`:       CodeInvalidSettings,
		`{"binarize":{"t":0}}`:    CodeInvalidSettings,
		`{"despeckle":null}`:      CodeInvalidSettings,
		`{"deskew":true} {"a":1}`: CodeInvalidSettings,
	} {
		_, err := ParseOps(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != code {
			t.Errorf("%s：%v，应为 %s", raw, err, code)
		}
	}
}

// 去黑边、找装订孔带弯曲矫正的网格（M14）：在矫正之后的图上找；矫正挪出图补的白（图外掩码）和图边一样算纸外的起点——
// 纸整个往下挪了，上边先是补的白、再是黑边，黑边照样找得到（不算补的白就找不到）；装订孔跟着挪。
func TestDetectWithGrid(t *testing.T) {
	down := &Dewarp{Cols: 2, Rows: 2, DY: []int{-300, -300, -300, -300}} // 内容往下挪图高的 3%
	canvas := fillRaster(900, 1310, 3, 25)
	textPage(canvas, 0, 60, 900, 1250, 11) // 只有上边有黑边
	pv := &Preview{env: plainEnv, Img: canvas}
	pv.Info.Width, pv.Info.Height = canvas.W, canvas.H
	det := pv.Detector()
	if c := det.DetectCrop(0, 0, nil); c == nil || c.Y < 60 || c.Y > 60+12 || c.X != 0 || c.H != 1310-c.Y {
		t.Fatalf("没矫正：框 %+v", c)
	}
	shift := 1310 * 3 / 100
	if c := det.DetectCrop(0, 0, down); c == nil || c.Y < 60+shift || c.Y > 60+shift+12 || c.X != 0 {
		t.Fatalf("矫正后：框 %+v", c)
	}
	r, outside := det.(*previewDetector).geometry(0, 0, down, true)
	if n := len(slices.DeleteFunc(slices.Clone(outside), func(b bool) bool { return !b })); n < shift*900 || n > (shift+1)*900 {
		t.Fatalf("图外掩码有 %d 个像素，应为上边 %d 行", n, shift)
	}
	if _, y0, _, _, ok := detectCrop(r, nil); ok && y0 > 0 {
		t.Fatalf("不算补的白也找到了上边的黑边（y0 = %d）：测试没测到图外掩码", y0)
	}

	// 装订孔（同 TestHoles 的页），矫正后跟着往下挪。
	const dpi = 150
	mm := pxPerMM(dpi, 1)
	page := plain(1300, 1800, 25)
	rect(page, 50, 50, 1290, 1790, 240)
	textPage(page, 260, 250, 900, 1300, 5)
	rect(page, 50, 50, 1290, 250, 240)
	cx, cys := 50+10*mm, []float64{50 + 1740/2 - 40*mm, 50 + 1740/2 + 40*mm}
	for _, cy := range cys {
		disk(page, cx, cy, 6*mm, 25)
	}
	pv = &Preview{env: plainEnv, Img: page}
	pv.Info.Width, pv.Info.Height, pv.Info.DPI = page.W, page.H, dpi
	boxes := pv.Detector().DetectHoles(0, 0, down)
	if len(boxes) != 2 {
		t.Fatalf("矫正后的装订孔：%+v", boxes)
	}
	for i, b := range boxes {
		cy := cys[i] + 1800*0.03
		if float64(b.X) > cx-3*mm || float64(b.X+b.W) < cx+3*mm || float64(b.Y) > cy-3*mm || float64(b.Y+b.H) < cy+3*mm || !b.Auto {
			t.Fatalf("框 %+v 没盖住挪过的孔 (%.0f, %.0f)", b, cx, cy)
		}
	}
}
