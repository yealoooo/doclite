package layout

import (
	"errors"
	"image"
	"image/color"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/infer"
)

// 模型文件不在仓库里（model.go）：有模型的测试从环境变量 LAYOUT_MODEL_PATH 找（同服务端的配置项），没设或文件不在就跳过。
// 下面前几个测试不要模型。

// 没有文件、大小不对、内容不对：报不可用和原因（不用推理库）。
func TestOpenUnavailable(t *testing.T) {
	dir := t.TempDir()
	check := func(path, reason string) {
		t.Helper()
		_, err := Open(nil, path, Options{})
		var le *Error
		if !errors.As(err, &le) || le.Reason != reason {
			t.Fatalf("%s：%v，应为 %s", filepath.Base(path), err, reason)
		}
		if strings.Contains(le.Reason, dir) {
			t.Fatalf("原因里有路径：%s", le.Reason)
		}
	}
	check(filepath.Join(dir, "none.onnx"), ReasonMissing)
	small := filepath.Join(dir, "small.onnx")
	if err := os.WriteFile(small, []byte("not a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(small, ReasonMismatch)
	// 大小对、内容不对（稀疏文件，不占磁盘）。
	same := filepath.Join(dir, "same-size.onnx")
	f, err := os.Create(same)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(ModelSize); err != nil {
		t.Fatal(err)
	}
	f.Close()
	check(same, ReasonMismatch)
}

// 后处理：分数不够、类别不认识、空的框不要；框夹到图里；同一类重叠的只留分数高的，不同类的不算重叠。
func TestRegions(t *testing.T) {
	seal, text := float32(20), float32(22)
	rows := [][]float32{
		{text, 0.95, 10, 10, 500, 800, 0},
		{seal, 0.90, 300, 600, 420, 720, 1},
		{seal, 0.60, 305, 610, 425, 725, 2},   // 和上一个重叠：不要
		{text, 0.55, 300, 600, 420, 720, 3},   // 不同类：留着
		{seal, 0.20, 50, 50, 90, 90, 4},       // 分数不够
		{99, 0.99, 0, 0, 10, 10, 5},           // 类别不认识
		{seal, 0.80, -20, 900, 60, 1100, 6},   // 夹到图里
		{seal, 0.85, 100, 100, 100.5, 200, 7}, // 宽不到 1
	}
	var data []float32
	for _, r := range rows {
		data = append(data, r...)
	}
	got := regions(infer.Tensor{Shape: []int64{int64(len(rows)), 7}, Float32: data}, 600, 1000, 0.3)
	want := []Region{
		{"text", 0.95, 10, 10, 500, 800},
		{"seal", 0.90, 300, 600, 420, 720},
		{"seal", 0.80, 0, 900, 60, 1000},
		{"text", 0.55, 300, 600, 420, 720},
	}
	if len(got) != len(want) {
		t.Fatalf("得到 %+v", got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Label != w.Label || math.Abs(g.Score-w.Score) > 1e-6 || g.X0 != w.X0 || g.Y0 != w.Y0 || g.X1 != w.X1 || g.Y1 != w.Y1 {
			t.Errorf("第 %d 个：%+v，应为 %+v", i, g, w)
		}
	}
}

// 预处理：同样大小时不变（÷255）；一样颜色的图缩放后还是那个颜色；灰度图三个通道一样；双三次的权重加起来是 1。
func TestInputTensor(t *testing.T) {
	for _, n := range [][2]int{{2400, 800}, {800, 800}, {301, 800}, {5, 800}} {
		_, wt := cubicTaps(n[0], n[1])
		for i, w := range wt {
			if s := w[0] + w[1] + w[2] + w[3]; math.Abs(float64(s)-1) > 1e-5 {
				t.Fatalf("%v 第 %d 个的权重和 %v", n, i, s)
			}
		}
	}
	const size = 8
	src := &imageedit.Raster{W: size, H: size, Ch: 3, Pix: make([]byte, size*size*3)}
	for i := range src.Pix {
		src.Pix[i] = byte(i * 7)
	}
	in := inputTensor(src, size)
	for c := range 3 {
		for p := range size * size {
			if want := float32(src.Pix[p*3+c]) / 255; in[c*size*size+p] != want {
				t.Fatalf("同样大小时变了：通道 %d 像素 %d %v，应为 %v", c, p, in[c*size*size+p], want)
			}
		}
	}
	gray := &imageedit.Raster{W: 37, H: 91, Ch: 1, Pix: make([]byte, 37*91)}
	for i := range gray.Pix {
		gray.Pix[i] = 200
	}
	in = inputTensor(gray, 16)
	for i, v := range in {
		if v != float32(200)/255 {
			t.Fatalf("第 %d 个 %v", i, v)
		}
	}
}

// openModel 是加载好的模型；没有模型文件、这个平台没有推理库时跳过。
func openModel(t *testing.T) *Detector {
	t.Helper()
	path := os.Getenv("LAYOUT_MODEL_PATH")
	if path == "" {
		t.Skip("没设 LAYOUT_MODEL_PATH（版面模型不在仓库里）")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("没有版面模型文件：%v", err)
	}
	rt, err := infer.Open(t.TempDir())
	if err != nil {
		if strings.Contains(err.Error(), "没有") && strings.Contains(err.Error(), "推理库") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	d, err := Open(rt, path, Options{Threads: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// loadRaster 读 JPEG，转成 RGB 的 Raster。
func loadRaster(t *testing.T, path string) *imageedit.Raster {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	r := &imageedit.Raster{W: b.Dx(), H: b.Dy(), Ch: 3, Pix: make([]byte, b.Dx()*b.Dy()*3)}
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			i := (y*r.W + x) * 3
			r.Pix[i], r.Pix[i+1], r.Pix[i+2] = c.R, c.G, c.B
		}
	}
	return r
}

// 合成的盖章页（红头文件，落款上压着一个红章；同 docmodel 的测试样本）：找到一个章，框和 M19-2 记下的差不多；把章涂白之后
// 一个也没有（红头不当成章）。
func TestDetectSeals(t *testing.T) {
	d := openModel(t)
	img := loadRaster(t, filepath.Join("..", "docmodel", "testdata", "scan-stamp.jpg"))
	found := d.DetectLayout(img, imageedit.LayoutWant{Seals: true})
	seals := found.Seals.Boxes
	if !found.Seals.OK || len(seals) != 1 {
		t.Fatalf("找到 %+v，应为一个章", found)
	}
	s := seals[0]
	// M19-2 记下的模型的框：(760, 1292)–(1011, 1538)，分数 0.93；每边放宽 8%（M19-6）是 (740, 1272)–(1031, 1558)。
	if math.Abs(s.X-740) > 15 || math.Abs(s.Y-1272) > 15 || math.Abs(s.X+s.W-1031) > 15 || math.Abs(s.Y+s.H-1558) > 15 || s.Score < 0.8 {
		t.Fatalf("章框 %+v", s)
	}
	for y := int(s.Y); y < int(s.Y+s.H); y++ {
		for x := int(s.X); x < int(s.X+s.W); x++ {
			i := (y*img.W + x) * 3
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 255, 255, 255
		}
	}
	if f := d.DetectLayout(img, imageedit.LayoutWant{Seals: true}); !f.Seals.OK || len(f.Seals.Boxes) != 0 {
		t.Fatalf("章涂掉以后还找到 %+v", f.Seals)
	}
	if _, err := d.Detect(&imageedit.Raster{W: 1, H: 1, Ch: 3, Pix: make([]byte, 3)}, 0); err == nil {
		t.Fatal("太小的图应该报错")
	}
}

// 章框放宽：每边按框的宽、高放 SealMargin，超出图的部分裁掉，分数照旧。不要模型。
func TestWiden(t *testing.T) {
	got := widen(Region{Label: "seal", Score: 0.7, X0: 100, Y0: 200, X1: 200, Y1: 250}, 1000, 1000)
	if want := (imageedit.FoundBox{X: 92, Y: 196, W: 116, H: 58, Score: 0.7}); math.Abs(got.X-want.X) > 1e-9 || math.Abs(got.Y-want.Y) > 1e-9 ||
		math.Abs(got.W-want.W) > 1e-9 || math.Abs(got.H-want.H) > 1e-9 || got.Score != want.Score {
		t.Errorf("放宽：%+v，应为 %+v", got, want)
	}
	// 贴着图边：裁到图里。
	got = widen(Region{Label: "seal", Score: 0.5, X0: 2, Y0: 0, X1: 98, Y1: 50}, 100, 50)
	if got.X != 0 || got.Y != 0 || got.X+got.W != 100 || got.Y+got.H != 50 {
		t.Errorf("贴边：%+v", got)
	}
}

// 宽或高不到 2 像素的图（1×N 的图缩成的预览）：不跑模型，当没有章、没有照片（M19-4；原来报"印章检测出错"、每次记一条 Warn）。
// 没问的不给。不要模型。
func TestDetectSealsTiny(t *testing.T) {
	var d Detector // 没有会话：要是跑了模型就会出错
	both := imageedit.LayoutWant{Seals: true, Photos: true}
	for _, img := range []*imageedit.Raster{{W: 1, H: 2400, Ch: 3, Pix: make([]byte, 2400*3)}, {W: 2400, H: 1, Ch: 1, Pix: make([]byte, 2400)}} {
		if f := d.DetectLayout(img, both); !f.Seals.OK || !f.Photos.OK || len(f.Seals.Boxes)+len(f.Photos.Boxes) != 0 ||
			f.Seals.Reason+f.Photos.Reason != "" {
			t.Errorf("%d×%d：%+v", img.W, img.H, f)
		}
		if f := d.DetectLayout(img, imageedit.LayoutWant{Seals: true}); !f.Seals.OK || f.Photos.OK {
			t.Errorf("%d×%d 只问印章：%+v", img.W, img.H, f)
		}
		if f := d.DetectLayout(img, imageedit.LayoutWant{}); f.Seals.OK || f.Photos.OK {
			t.Errorf("%d×%d 什么都没问：%+v", img.W, img.H, f)
		}
	}
}

// 一次找两样（M21-3）：印章、照片一起问和分开问结果一样（只跑一次模型，各按各的门槛和规则分）。照片框由 photoBox 定（photoclass.go）。
func TestDetectLayoutBoth(t *testing.T) {
	d := openModel(t)
	img := loadRaster(t, filepath.Join("..", "docmodel", "testdata", "scan-stamp.jpg"))
	both := d.DetectLayout(img, imageedit.LayoutWant{Seals: true, Photos: true})
	seals := d.DetectLayout(img, imageedit.LayoutWant{Seals: true})
	photos := d.DetectLayout(img, imageedit.LayoutWant{Photos: true})
	if !both.Seals.OK || !both.Photos.OK || !reflect.DeepEqual(both.Seals, seals.Seals) || !reflect.DeepEqual(both.Photos, photos.Photos) ||
		seals.Photos.OK || photos.Seals.OK || len(both.Seals.Boxes) != 1 {
		t.Fatalf("一起问 %+v；只问印章 %+v；只问照片 %+v", both, seals, photos)
	}
}

// 照片框重叠、包含的并成外接框（审查后加的）：同一张照片模型给了两个交并比不到 0.5 的框，放大后几乎一样，只留一个；并出来的又和
// 别的重叠时接着并；不重叠的（只挨着边）照旧分开。
func TestMergeOverlaps(t *testing.T) {
	b := func(x, y, w, h, s float64) imageedit.FoundBox {
		return imageedit.FoundBox{X: x, Y: y, W: w, H: h, Score: s}
	}
	got := mergeOverlaps([]imageedit.FoundBox{
		b(100, 100, 200, 250, 0.9), b(110, 90, 200, 260, 0.95), // 同一张照片的两个框
		b(500, 100, 100, 100, 0.8), b(590, 190, 100, 100, 0.7), b(680, 280, 50, 50, 0.6), // 一串连着重叠的
		b(800, 100, 50, 50, 0.5), b(850, 100, 50, 50, 0.4), // 只挨着边
		b(40, 400, 300, 300, 0.3), b(100, 450, 50, 50, 0.31), // 包含
	})
	want := []imageedit.FoundBox{b(100, 90, 210, 260, 0.95), b(500, 100, 230, 230, 0.8), b(800, 100, 50, 50, 0.5),
		b(850, 100, 50, 50, 0.4), b(40, 400, 300, 300, 0.31)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %v\n应为 %v", got, want)
	}
	if got := mergeOverlaps(nil); got != nil {
		t.Errorf("没有框：%v", got)
	}
}

// fakeText 是假的文字检测：给 n 行（ok 为 false 时用不了），记下给它的图的尺寸。
type fakeText struct {
	n   int
	ok  bool
	got [2]int
}

func (f *fakeText) TextBoxes(img *imageedit.Raster) ([]imageedit.TextBox, bool) {
	f.got = [2]int{img.W, img.H}
	return make([]imageedit.TextBox, f.n), f.ok
}

// 照片框里的文字行（审查后加的）：在框里（裁下来）数，有 photoMaxTextLines 行以上的不算照片；不到的、没有文字检测、用不了的照旧。
func TestTooMuchText(t *testing.T) {
	img := &imageedit.Raster{W: 300, H: 200, Ch: 3, Pix: make([]byte, 300*200*3)}
	for _, tc := range []struct {
		f    *fakeText
		want bool
	}{{&fakeText{n: photoMaxTextLines, ok: true}, true}, {&fakeText{n: photoMaxTextLines - 1, ok: true}, false},
		{&fakeText{n: 40, ok: false}, false}} {
		if got := tooMuchText(img, 10.5, 20, 110.2, 120, tc.f); got != tc.want || tc.f.got != [2]int{101, 100} {
			t.Errorf("%+v：%v，裁下来的 %v", tc.f, got, tc.f.got)
		}
	}
	if tooMuchText(img, 10, 20, 110, 120, nil) {
		t.Error("没有文字检测时不查")
	}
}
