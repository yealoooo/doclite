package ocr

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"doclite/imaging/raster"
)

// 模型文件不在仓库里（model.go）：有模型的测试（model_test.go）从环境变量 OCR_MODELS_DIR 找（目录里放 PP-OCRv6_medium_det.onnx、
// PP-OCRv6_medium_rec.onnx），没设或文件不在就跳过。这个文件里的不要模型。

// 没有文件、大小不对、内容不对：报不可用和原因的代码（不用推理库）。
func TestOpenUnavailable(t *testing.T) {
	dir := t.TempDir()
	check := func(p Paths, code string) {
		t.Helper()
		_, err := Open(nil, p, Options{})
		var oe *Error
		if !errors.As(err, &oe) || oe.Code != code {
			t.Fatalf("%+v：%v，应为 %s", p, err, code)
		}
	}
	none := filepath.Join(dir, "none.onnx")
	check(Paths{Det: none, Rec: none}, CodeMissing)
	small := filepath.Join(dir, "small.onnx")
	if err := os.WriteFile(small, []byte("not a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(Paths{Det: small, Rec: small}, CodeMismatch)
	// 大小和 medium 检测一样、内容不对（稀疏文件，不占磁盘）。
	same := filepath.Join(dir, "same-size.onnx")
	f, err := os.Create(same)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(detModels[0].Size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	check(Paths{Det: same, Rec: same}, CodeMismatch)
}

// 字典：空白、18708 个字、空格，每条一个字；版本号按档位。
func TestDictionaryAndVersion(t *testing.T) {
	d := dictionary()
	if len(d) != 18710 || d[0] != "" || d[len(d)-1] != " " || d[1] != "!" {
		t.Fatalf("字典 %d 条，头 %q %q，尾 %q", len(d), d[0], d[1], d[len(d)-1])
	}
	if got := versionOf(detModels[0], recModels[0]); got != "pp-ocrv6-medium/1" {
		t.Errorf("medium + medium：%s", got)
	}
	if got := versionOf(detModels[0], recModels[1]); got != "pp-ocrv6-medium-det-small-rec/1" {
		t.Errorf("medium + small：%s", got)
	}
}

func near(a, b [2]float64) bool { return math.Abs(a[0]-b[0]) < 1e-9 && math.Abs(a[1]-b[1]) < 1e-9 }

// 框架的坐标：四个方向换过去再换回来不变；转 90° 后图的左上角到了右上角。
func TestFrameRoundTrip(t *testing.T) {
	const w, h = 300, 200
	p := [2]float64{10, 20}
	for _, rot := range []int{0, 90, 180, 270} {
		if got := fromFrame(toFrame(p, rot, w, h), rot, w, h); !near(got, p) {
			t.Errorf("%d°：%v", rot, got)
		}
	}
	if got := toFrame([2]float64{0, 0}, 90, w, h); !near(got, [2]float64{200, 0}) {
		t.Errorf("转 90° 后左上角在 %v", got)
	}
	if fw, fh := frameSize(w, h, 270); fw != h || fh != w {
		t.Errorf("转 270° 的尺寸 %d×%d", fw, fh)
	}
}

// 阅读方向：横的行按左上、右上、右下、左下；竖的行（高 ≥ 1.5 倍宽）从上往下读；页面倒着（180°）时四个角也倒过来。
func TestReadingQuad(t *testing.T) {
	const w, h = 1000, 1000
	horiz := quad{{500, 100}, {100, 100}, {100, 150}, {500, 150}} // 乱序给
	p := readingQuad(horiz, 0, w, h)
	if p.vertical || p.quad != (quad{{100, 100}, {500, 100}, {500, 150}, {100, 150}}) || p.top != [2]float64{100, 100} || p.width != 400 || p.height != 50 {
		t.Errorf("横的：%+v", p)
	}
	p = readingQuad(horiz, 180, w, h)
	if p.vertical || p.quad != (quad{{500, 150}, {100, 150}, {100, 100}, {500, 100}}) {
		t.Errorf("倒着的页上横的行：%+v", p)
	}
	col := quad{{100, 100}, {150, 100}, {150, 600}, {100, 600}}
	p = readingQuad(col, 0, w, h)
	if !p.vertical || p.quad != (quad{{150, 100}, {150, 600}, {100, 600}, {100, 100}}) {
		t.Errorf("竖的：%+v", p)
	}
	// 页面要顺时针转 90° 才正（内容被逆时针转过）：存着的图上竖的行，转正后是横的，从（存着的图上的）下往上读。
	p = readingQuad(col, 90, w, h)
	if p.vertical || !near(p.quad[0], [2]float64{100, 600}) || !near(p.quad[1], [2]float64{100, 100}) {
		t.Errorf("转 90° 的页上的行：%+v", p)
	}
}

// 排序：先上后左；同一行里（上下差不到半个行高）左边的在前。
func TestSortReading(t *testing.T) {
	tops := [][2]float64{{600, 105}, {100, 300}, {100, 100}, {120, 200}}
	heights := []float64{40, 40, 40, 40}
	if got := sortReading(tops, heights); !slices.Equal(got, []int{2, 0, 3, 1}) {
		t.Errorf("顺序 %v", got)
	}
}

// CTC 贪心解码：连着一样的并成一个、空白隔开的重复字保留；把握是每个字第一步的概率的平均；边界按时间步、不超出这一行。
func TestDecode(t *testing.T) {
	e := &Engine{dict: []string{"", "甲", "乙", " "}}
	// 8 步：甲 甲 空 甲 乙 空 空 空（这一行占整批宽度的一半：后 4 步是补的）。
	classes := []int{1, 1, 0, 1, 2, 0, 0, 0}
	probs := make([]float32, len(classes)*4)
	for t, c := range classes {
		for k := range 4 {
			probs[t*4+k] = 0.1
		}
		probs[t*4+c] = 0.9
	}
	probs[3*4+1] = 0.7
	got := e.decode(probs, len(classes), 4, 64, 128)
	if got.text != "甲甲乙" || math.Abs(got.score-(0.9+0.7+0.9)/3) > 1e-6 {
		t.Fatalf("%+v", got)
	}
	if len(got.bounds) != 4 || got.bounds[0] < 0 || got.bounds[3] > 1000 || !slices.IsSorted(got.bounds) {
		t.Errorf("边界 %v", got.bounds)
	}
	if empty := e.decode(make([]float32, 8*4), 8, 4, 64, 64); empty.text != "" || empty.bounds != nil {
		t.Errorf("全是空白：%+v", empty)
	}
}

// 字的边界：相邻两个字的中心的中点，两头按字距的一半，夹在 0～1000；一个字时按一个行高宽。
func TestCharBounds(t *testing.T) {
	if got := charBounds([]float64{0.25, 0.5, 0.75}, 480); !slices.Equal(got, []int{125, 375, 625, 875}) {
		t.Errorf("三个字：%v", got)
	}
	if got := charBounds([]float64{0.02, 0.98}, 480); got[0] != 0 || got[2] != 1000 {
		t.Errorf("贴边：%v", got)
	}
	if got := charBounds([]float64{0.5}, 96); !slices.Equal(got, []int{250, 750}) {
		t.Errorf("一个字：%v", got)
	}
}

// 去章：框里换成红通道的灰度，框外不动。
func TestRedToGray(t *testing.T) {
	r := raster.New(4, 1, 3)
	for i := range 4 {
		copy(r.Pix[i*3:], []byte{220, 40, 50})
	}
	redToGray(r, 1, 0, 3, 1)
	want := []byte{220, 40, 50, 220, 220, 220, 220, 220, 220, 220, 40, 50}
	if !slices.Equal(r.Pix, want) {
		t.Errorf("%v", r.Pix)
	}
}

// 裁行：一块颜色均匀的区域裁出来每个像素都是那个颜色（归一化后）；出了图的部分当白色。
func TestCropInto(t *testing.T) {
	img := raster.New(200, 100, 1)
	for i := range img.Pix {
		img.Pix[i] = 51 // (51/255 − 0.5) / 0.5 = −0.6
	}
	const w, stride = 96, 100
	dst := make([]float32, 3*recHeight*stride)
	cropInto(dst, stride, img, quad{{10, 10}, {190, 10}, {190, 90}, {10, 90}}, w)
	for c := range 3 {
		for y := range recHeight {
			for x := range stride {
				v, want := dst[c*recHeight*stride+y*stride+x], float32(-0.6)
				if x >= w {
					want = 0
				}
				if math.Abs(float64(v-want)) > 1e-5 {
					t.Fatalf("通道 %d (%d, %d)：%v，应为 %v", c, x, y, v, want)
				}
			}
		}
	}
	cropInto(dst, stride, img, quad{{-100, -100}, {-10, -100}, {-10, -10}, {-100, -10}}, w)
	if dst[0] != 1 {
		t.Errorf("图外：%v", dst[0])
	}
}

// 分块：不超过一块时一段；超过时每段一样长、首尾贴边、相邻至少重叠 overlap。
func TestTileSpans(t *testing.T) {
	if got := tileSpans(1500, 1600, 192); !slices.Equal(got, []span{{0, 1500}}) {
		t.Errorf("一块：%v", got)
	}
	for _, n := range []int{1601, 2326, 6666, 10490} {
		got := tileSpans(n, 1600, 192)
		if got[0].at != 0 || got[len(got)-1].at+got[len(got)-1].n != n {
			t.Errorf("%d：没有贴边 %v", n, got)
		}
		for i := 1; i < len(got); i++ {
			if got[i].n != 1600 || got[i-1].at+got[i-1].n-got[i].at < 192 {
				t.Errorf("%d：%v", n, got)
			}
		}
	}
}

// 检测的比例：A4 的长边缩到 DetLongEdge；比 A4 大的按 A4 的比例；小图不放大。
func TestDetScale(t *testing.T) {
	e := &Engine{opt: Options{DetLongEdge: 1600}}
	for _, tc := range []struct {
		w, h int
		want float64
	}{{2480, 3508, 1600.0 / 3508}, {5100, 3510, 1600.0 / 3508}, {1240, 1754, 1600.0 / 1754}, {800, 1000, 1}} {
		if got := e.detScale(tc.w, tc.h); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%d×%d：%v，应为 %v", tc.w, tc.h, got, tc.want)
		}
	}
}

// 块边切开的行并起来：两块上同一行的两段并成一个框；同一块上的、不在一条线上的、方向不同的不并；只在重叠里出现两次的短行并成一个。
func TestMergeTiles(t *testing.T) {
	box := func(x0, y0, x1, y1 float64, tile int) tileBox {
		return tileBox{q: quad{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, tile: tile}
	}
	got := mergeTiles([]tileBox{
		box(100, 100, 1600, 140, 1), box(1450, 101, 2300, 141, 2), // 同一行被切开
		box(1500, 300, 1580, 340, 1), box(1500, 300, 1580, 340, 2), // 重叠里的短行出现两次
		box(1500, 500, 1600, 540, 1), box(1550, 520, 2000, 560, 2), // 错开半行：不在一条线上
		box(1550, 700, 1600, 740, 1), box(1590, 600, 1630, 900, 2), // 方向不同
		box(10, 1000, 200, 1040, 1), box(150, 1000, 400, 1040, 1), // 同一块上的
	})
	if len(got) != 8 {
		t.Fatalf("并完 %d 个：%v", len(got), got)
	}
	x0, y0, x1, y1 := raster.TextBox{Pts: got[0].q}.Bounds()
	if math.Abs(x0-100) > 1 || math.Abs(x1-2300) > 1 || y0 < 99 || y1 > 142 {
		t.Errorf("并出来的行 %v", got[0].q)
	}
}
