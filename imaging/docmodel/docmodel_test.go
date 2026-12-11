package docmodel

import (
	"errors"
	"fmt"
	_ "image/jpeg"
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/infer"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

var testModels *Models

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "docmodel-test-")
	if err != nil {
		panic(err)
	}
	testModels = New(dir, nil)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// models 是加载好的模型；这个平台没有嵌入推理库时跳过（有库却加载失败算失败）。
func models(t *testing.T) *Models {
	t.Helper()
	if err := testModels.Warm(); err != nil {
		if errors.Is(err, infer.ErrNotEmbedded) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	return testModels
}

// loadRaster 读 testdata 里的样本，转成 RGB 的 Raster。
func loadRaster(t *testing.T, name string) *raster.Raster {
	return testkit.LoadRaster(t, "testdata/"+name)
}

// rotateCW 把 r 顺时针转 deg（90 的倍数）。
func rotateCW(r *raster.Raster, deg int) *raster.Raster {
	out := r
	for k := 0; k < deg/90; k++ {
		src := out
		out = &raster.Raster{W: src.H, H: src.W, Ch: src.Ch, Pix: make([]byte, len(src.Pix))}
		for y := 0; y < src.H; y++ {
			for x := 0; x < src.W; x++ {
				dx, dy := src.H-1-y, x
				copy(out.Pix[(dy*out.W+dx)*src.Ch:][:src.Ch], src.Pix[(y*src.W+x)*src.Ch:][:src.Ch])
			}
		}
	}
	return out
}

// orientFixedInput 是方向模型的一个固定输入（1×3×orientCrop×orientCrop，伪随机的图案，−1～1）。
func orientFixedInput() []float32 {
	in := make([]float32, 3*orientCrop*orientCrop)
	for i := range in {
		in[i] = float32(i*7919%2000)/1000 - 1
	}
	return in
}

// 推理库和模型的对接：同一个固定输入（伪随机的图案），输出是四个方向的概率（和为 1），最大的是记录的那个；在录的平台
// （macOS arm64）上和记录的值一致（对接层、函数表的位置出错时对不上）。别的平台的浮点、指令集可能有细微差别，只比哪个最大。
func TestOrientFixedInput(t *testing.T) {
	m := models(t)
	in := orientFixedInput()
	probs, dims, err := m.orient.Run(in, []int64{1, 3, orientCrop, orientCrop})
	if err != nil {
		t.Fatal(err)
	}
	// 2026-11-22 用推理库 1.32.0（macOS arm64）跑出来的。
	want := []float32{0.69116485, 0.027595332, 0.2546987, 0.026541082}
	if len(dims) != 2 || dims[0] != 1 || dims[1] != 4 || len(probs) != len(want) {
		t.Fatalf("输出 %v %v", dims, probs)
	}
	var sum float64
	for _, p := range probs {
		sum += float64(p)
	}
	if math.Abs(sum-1) > 1e-3 || argmax(probs) != argmax(want) {
		t.Fatalf("输出 %v（和 %.4f），记录的是 %v", probs, sum, want)
	}
	if !recordedPlatform() {
		return
	}
	for i := range want {
		if math.Abs(float64(probs[i]-want[i])) > 1e-4 {
			t.Fatalf("输出 %v，记录的是 %v", probs, want)
		}
	}
}

// recordedPlatform：模型输出的记录值是在这个平台上跑出来的（macOS arm64）。
func recordedPlatform() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

func argmax(v []float32) int {
	best := 0
	for i, x := range v {
		if x > v[best] {
			best = i
		}
	}
	return best
}

// 推理层按名字跑（infer.Session.RunNamed）：模型的输入输出列得出来；和 Run 的结果逐位一样；名字、类型不对时报错。
func TestRunNamed(t *testing.T) {
	m := models(t)
	ins, outs := m.orient.Inputs(), m.orient.Outputs()
	if len(ins) != 1 || ins[0].Name != "x" || ins[0].Type != infer.Float32 || len(ins[0].Shape) != 4 || len(outs) != 1 ||
		outs[0].Type != infer.Float32 {
		t.Fatalf("输入 %+v，输出 %+v", ins, outs)
	}
	in := orientFixedInput()
	shape := []int64{1, 3, orientCrop, orientCrop}
	want, _, err := m.orient.Run(in, shape)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.orient.RunNamed(map[string]infer.Tensor{"x": {Shape: shape, Float32: in}}, outs[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !slices.Equal(got[0].Float32, want) || !slices.Equal(got[0].Shape, []int64{1, 4}) {
		t.Fatalf("按名字跑：%+v，Run 的是 %v", got, want)
	}
	for _, bad := range []map[string]infer.Tensor{
		{"y": {Shape: shape, Float32: in}},
		{"x": {Shape: shape, Int64: make([]int64, len(in))}},
		{"x": {Shape: []int64{1, 3, orientCrop}, Float32: in}},
	} {
		if _, err := m.orient.RunNamed(bad); err == nil {
			t.Errorf("%v 应该报错", bad)
		}
	}
	if _, err := m.orient.RunNamed(map[string]infer.Tensor{"x": {Shape: shape, Float32: in}}, "no_such_output"); err == nil {
		t.Error("没有的输出应该报错")
	}
}

// 会话的选项（几个线程、不用内存池、线程不空转）不改结果：和默认的会话逐位一样。
func TestSessionOptionsSameResult(t *testing.T) {
	m := models(t)
	rt, err := infer.Open(m.dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := rt.NewSessionWith(docOriModel, infer.SessionOptions{Threads: 2, LowMemory: true, NoSpin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in, shape := orientFixedInput(), []int64{1, 3, orientCrop, orientCrop}
	want, _, err := m.orient.Run(in, shape)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Run(in, shape)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%v %v，默认的 %v", got, err, want)
	}
}

// 方向：一张正的合成扫描件按四个方向转，都测对、把握够；空白页没把握。
func TestOrient(t *testing.T) {
	m := models(t)
	page := loadRaster(t, "scan-stamp.jpg")
	for _, stored := range []int{0, 90, 180, 270} {
		rot, conf, ok := m.Orient(rotateCW(page, stored))
		if want := (360 - stored) % 360; !ok || rot != want || conf < 0.85 {
			t.Errorf("正的页顺时针转 %d° 存着：测出 %d（%.3f，%v），应为 %d", stored, rot, conf, ok, want)
		}
	}
	if _, conf, ok := m.Orient(testkit.Plain(600, 850, 240)); !ok || conf > 0.5 {
		t.Errorf("空白页：把握 %.3f（%v），应很低", conf, ok)
	}
	if _, _, ok := m.Orient(&raster.Raster{W: 40, H: 56, Ch: 1, Pix: make([]byte, 40*56)}); ok {
		t.Error("太小的图不该测")
	}
}

// 多看几块：宽页两头有字、中间空白（像图纸两头的说明）时中间一块没把握，多看几块后四个方向都测对、把握够。
func TestOrientTiles(t *testing.T) {
	m := models(t)
	page := loadRaster(t, "scan-stamp.jpg")
	if page.Ch != 3 {
		t.Fatalf("样本应是 RGB，读出 %d 个通道", page.Ch)
	}
	wide := testkit.Plain(page.W*3, page.H, 245, 245, 245)
	row := page.W * page.Ch
	for y := range page.H {
		src := page.Pix[y*row : (y+1)*row]
		copy(wide.Pix[y*wide.W*wide.Ch:], src)
		copy(wide.Pix[((y+1)*wide.W-page.W)*wide.Ch:], src)
	}
	for _, stored := range []int{0, 90, 180, 270} {
		img := rotateCW(wide, stored)
		w, h := orientScaled(img, orientShort)
		if _, conf, err := m.orientVote(orientInput(img, w, h, (w-orientCrop)/2, (h-orientCrop)/2)); err != nil || conf >= raster.OrientSure {
			t.Fatalf("转 %d°：中间一块的把握 %.3f（%v），这个样本应该没把握", stored, conf, err)
		}
		rot, conf, ok := m.Orient(img)
		if want := (360 - stored) % 360; !ok || rot != want || conf < 0.85 {
			t.Errorf("转 %d°：测出 %d（%.3f，%v），应为 %d", stored, rot, conf, ok, want)
		}
	}
}

// 铺块：一块放得下时一块；否则从 0 到 n − 224 均匀、两头对称。
func TestOrientGrid(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want []int
	}{{100, []int{0}}, {224, []int{0}}, {300, []int{0, 76}}, {512, []int{0, 144, 288}}, {724, []int{0, 166, 333, 500}}} {
		if got := orientGrid(tc.n); !slices.Equal(got, tc.want) {
			t.Errorf("%d：%v，应为 %v", tc.n, got, tc.want)
		}
	}
}

// 输入转 90°（四个方向一起看）：顺时针，左上角转到右上角、左下角转到左上角（每个通道一样）；转四次回到原样。
func TestRotateCHW(t *testing.T) {
	const s = orientCrop
	in := make([]float32, 3*s*s)
	for i := range in {
		in[i] = float32(i)
	}
	out := rotateCHW(in)
	for c := range 3 {
		o := c * s * s
		if out[o+s-1] != in[o] || out[o] != in[o+(s-1)*s] {
			t.Errorf("通道 %d：右上角 %v、左上角 %v，应为原来的左上角 %v、左下角 %v", c, out[o+s-1], out[o], in[o], in[o+(s-1)*s])
		}
	}
	if !slices.Equal(rotateCHW(rotateCHW(rotateCHW(out))), in) {
		t.Error("转四次应回到原样")
	}
}

// 并发（批量处理几页同时测）：结果和单独测的一样。
func TestOrientConcurrent(t *testing.T) {
	m := models(t)
	pages := []*raster.Raster{}
	page := loadRaster(t, "scan-stamp.jpg")
	for _, deg := range []int{0, 90, 180, 270} {
		pages = append(pages, rotateCW(page, deg))
	}
	want := make([]float64, len(pages))
	for i, p := range pages {
		_, want[i], _ = m.Orient(p)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := range len(pages) {
				i := (g + k) % len(pages)
				if _, conf, ok := m.Orient(pages[i]); !ok || conf != want[i] {
					errs <- fmt.Sprintf("第 %d 页：%.6f（%v），单独测是 %.6f", i, conf, ok, want[i])
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// Models 是引擎要的模型。
var _ imageedit.Models = (*Models)(nil)
