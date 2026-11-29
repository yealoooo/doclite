package imageops

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// 合成和照片框（M21-3，假检测器）：记下了背景白化或二值化（M21-4）、参数里还没有 photos、原图不是 1 位黑白时找一次；找到了写进 photos，没有照片写
// `[]`，测不了、没有检测器不写（背景白化照常 applied、不带原因）；起点已经有 photos 不再找；同时要找章时只问一次；找的时候用最后的
// 方向。
func TestComposePhotos(t *testing.T) {
	boxes := []imageedit.PhotoBox{{X: 120, Y: 200, W: 300, H: 380}}
	found := &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: boxes}
	none := &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.PhotoBox{}}
	down := &imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: "服务器正忙"}
	sealBox := []imageedit.Box{{X: 600, Y: 900, W: 100, H: 100}}
	seals := &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: sealBox}
	for _, tc := range []struct {
		name    string
		cur     imageedit.Settings
		ops     string
		mode    imagehdr.ColorMode
		photos  *imageedit.FindResult
		calls   int // 问照片的次数
		layout  int // 调 DetectLayout 的次数
		want    []imageedit.PhotoBox
		results []string
	}{
		{"找到了", imageedit.Settings{}, `[{"type":"whiten","level":"medium"}]`, imagehdr.ColorColor, found, 1, 1, boxes,
			[]string{"applied"}},
		{"没有照片", imageedit.Settings{}, `[{"type":"whiten","level":"small"}]`, imagehdr.ColorColor, none, 1, 1,
			[]imageedit.PhotoBox{}, []string{"applied"}},
		{"测不了", imageedit.Settings{}, `[{"type":"whiten","level":"small"}]`, imagehdr.ColorColor, down, 1, 1, nil,
			[]string{"applied"}},
		{"没有检测器", imageedit.Settings{}, `[{"type":"whiten","level":"small"}]`, imagehdr.ColorColor, nil, 1, 1, nil,
			[]string{"applied"}},
		{"灰度图也找", imageedit.Settings{}, `[{"type":"whiten","level":"large"}]`, imagehdr.ColorGray, found, 1, 1, boxes,
			[]string{"applied"}},
		{"1 位黑白不找", imageedit.Settings{}, `[{"type":"whiten","level":"large"}]`, imagehdr.ColorBW, found, 0, 0, nil,
			[]string{"not_applicable"}},
		{"起点已经有框", imageedit.Settings{Photos: boxes}, `[{"type":"whiten","level":"large"}]`, imagehdr.ColorColor, none, 0, 0,
			boxes, []string{"applied"}},
		{"起点测过没有", imageedit.Settings{Photos: []imageedit.PhotoBox{}}, `[{"type":"whiten","level":"large"}]`,
			imagehdr.ColorColor, found, 0, 0, []imageedit.PhotoBox{}, []string{"applied"}},
		{"起点开着白化、这次没点", imageedit.Settings{Whiten: str("medium")}, `[{"type":"despeckle","level":"small"}]`,
			imagehdr.ColorColor, found, 0, 0, nil, []string{"applied"}},
		{"章和照片一起找", imageedit.Settings{}, `[{"type":"seal","level":"medium"},{"type":"whiten","level":"medium"}]`,
			imagehdr.ColorColor, found, 1, 1, boxes, []string{"applied", "applied"}},
		{"二值化也找", imageedit.Settings{}, `[{"type":"binarize","threshold":0}]`, imagehdr.ColorGray, found, 1, 1, boxes,
			[]string{"applied"}},
		{"1 位黑白的二值化不找", imageedit.Settings{}, `[{"type":"binarize","threshold":0}]`, imagehdr.ColorBW, found, 0, 0, nil,
			[]string{"applied"}},
	} {
		d := &fakeDetector{photos: tc.photos, seals: seals}
		st, res := compose(t, tc.cur, tc.ops, true, tc.mode, d)
		if d.calls["photos"] != tc.calls || d.calls["layout"] != tc.layout {
			t.Errorf("%s：问照片 %d 次、调了 %d 次，应为 %d、%d", tc.name, d.calls["photos"], d.calls["layout"], tc.calls, tc.layout)
		}
		if !reflect.DeepEqual(st.Photos, tc.want) {
			t.Errorf("%s：photos = %#v，应为 %#v", tc.name, st.Photos, tc.want)
		}
		for i, r := range res {
			if r.Status != tc.results[i] || r.Reason != "" {
				t.Errorf("%s：第 %d 个操作 %+v，应为 %s", tc.name, i+1, r, tc.results[i])
			}
		}
		if tc.name == "章和照片一起找" && (d.calls["seals"] != 1 || !reflect.DeepEqual(st.Seals, sealBox)) {
			t.Errorf("%s：章 %v（问了 %d 次）", tc.name, st.Seals, d.calls["seals"])
		}
		raw, _ := imageedit.EditOps(st, "")
		if has := strings.Contains(string(raw), `"photos"`); has != (tc.want != nil) {
			t.Errorf("%s：edit_ops %s", tc.name, raw)
		}
	}
	d := &fakeDetector{photos: found}
	compose(t, imageedit.Settings{}, `[{"type":"whiten","level":"small"},{"type":"rotate","by":270}]`, true, imagehdr.ColorColor, d)
	if d.sealDeg != 270 {
		t.Errorf("应当在最后的方向（270）上找，得到 %d", d.sealDeg)
	}
	// 批量（BatchOps）的背景白化、二值化每页同样找。
	for _, ops := range []imageedit.Ops{{Whiten: str("medium")}, {Binarize: &imageedit.Binarize{}}} {
		m := imageedit.Merge(imageedit.Settings{}, ops, w, h, imagehdr.ColorColor, &fakeDetector{photos: found})
		if !reflect.DeepEqual(m.Photos, boxes) {
			t.Errorf("批量：photos = %v", m.Photos)
		}
	}
	if m := imageedit.Merge(imageedit.Settings{}, imageedit.Ops{Whiten: str("medium")}, w, h, imagehdr.ColorColor,
		&fakeDetector{photos: down}); m.Photos != nil || m.Whiten == nil {
		t.Errorf("批量测不了：%+v", m)
	}
}

// 书脊阴影的"没找到"（M21-3）：按最后的参数（这里是之后的旋转、去黑边）找；找不到记 nothing、不写进参数（保持起点的：起点开着的照旧
// 开着）；找得到照旧 applied；起点开着、这次又点的同样找；1 位黑白照旧 not_applicable、不找。
func TestComposeSpine(t *testing.T) {
	crop := func(int, float64) *imageedit.Crop { return &imageedit.Crop{X: 10, Y: 10, W: 500, H: 600} }
	for _, tc := range []struct {
		name    string
		cur     imageedit.Settings
		mode    imagehdr.ColorMode
		noSpine bool
		spine   bool
		result  string
		calls   int
	}{
		{"找到了", imageedit.Settings{}, imagehdr.ColorColor, false, true, "applied", 1},
		{"没找到", imageedit.Settings{}, imagehdr.ColorColor, true, false, "nothing", 1},
		{"起点开着、没找到", imageedit.Settings{Spine: true}, imagehdr.ColorColor, true, true, "nothing", 1},
		{"起点开着、找到了", imageedit.Settings{Spine: true}, imagehdr.ColorGray, false, true, "applied", 1},
		{"1 位黑白", imageedit.Settings{}, imagehdr.ColorBW, false, false, "not_applicable", 0},
	} {
		d := &fakeDetector{noSpine: tc.noSpine, crop: crop}
		st, res := compose(t, tc.cur, `[{"type":"spine"},{"type":"rotate","by":90},{"type":"crop_auto","mode":"cut"}]`, true, tc.mode, d)
		if st.Spine != tc.spine || res[0].Status != tc.result || d.calls["spine"] != tc.calls {
			t.Errorf("%s：spine %v、%s、找了 %d 次", tc.name, st.Spine, res[0].Status, d.calls["spine"])
		}
		if tc.calls > 0 && (d.spineSt.Rotate != 90 || d.spineSt.Crop == nil || d.spineSt.Crop.W != 500) {
			t.Errorf("%s：应当按最后的参数找，收到 %+v", tc.name, d.spineSt)
		}
	}
	// 没点书脊阴影时不找。
	d := &fakeDetector{noSpine: true}
	if st, _ := compose(t, imageedit.Settings{Spine: true}, `[{"type":"whiten","level":"small"}]`, true, imagehdr.ColorColor, d); !st.Spine ||
		d.calls["spine"] != 0 {
		t.Errorf("没点书脊阴影：%v %v", st.Spine, d.calls)
	}
}

// photoSource 是假的版面检测器：在给它的图上找明显偏绿的像素，外接框当一张照片（分数 0.9），另给 6 个分数低的小框；记下被问了什么。
type photoSource struct {
	got  [2]int
	want []imageedit.LayoutWant
}

func (s *photoSource) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	s.got = [2]int{img.W, img.H}
	s.want = append(s.want, want)
	out := imageedit.LayoutFound{Seals: imageedit.FoundSet{OK: want.Seals}}
	if !want.Photos {
		return out
	}
	x0, y0, x1, y1 := img.W, img.H, -1, -1
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			if p := img.Pix[(y*img.W+x)*3:]; int(p[1])-int(p[0]) > 60 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	var boxes []imageedit.FoundBox
	for i := range imageedit.MaxPhotos + 2 { // 比上限多：按分数留前 MaxPhotos 个
		boxes = append(boxes, imageedit.FoundBox{X: float64(i * 3), Y: 1, W: 2, H: 2, Score: 0.01 * float64(i)})
	}
	boxes = append(boxes, imageedit.FoundBox{X: float64(x0), Y: float64(y0), W: float64(x1 - x0 + 1), H: float64(y1 - y0 + 1), Score: 0.9})
	out.Photos = imageedit.FoundSet{OK: true, Boxes: boxes}
	return out
}

// 从真的预览上找照片（M21-3）：同章框——转过 90° 的缩小图给检测器，框换回原图转正后的全尺寸坐标、按分数留 MaxPhotos 个；
// 同时开了印章增强只问一次（两样一起）；生成的图里照片没被拉白。
func TestComposePhotosFromPreview(t *testing.T) {
	const W, H = 600, 800
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := range H {
		for x := range W {
			c := color.RGBA{232, 224, 196, 255}
			if x >= 150 && x < 330 && y >= 200 && y < 440 { // 偏绿的"照片"：[150, 330)×[200, 440)
				c = color.RGBA{150, 222, 150, 255}
			}
			img.Set(x, y, c)
		}
	}
	path := writePNG(t, img)
	ops := parse(t, `[{"type":"rotate","by":90},{"type":"seal","level":"medium"},{"type":"whiten","level":"medium"}]`)
	src := &photoSource{}
	env := imageedit.NewEnv(imageedit.EnvConfig{Layout: src, Memory: membudget.New(1 << 30)})
	pv, err := env.LoadPreview(context.Background(), path, 300) // 225×300
	if err != nil {
		t.Fatal(err)
	}
	st, res, err := Compose(imageedit.Settings{}, ops, true, W, H, pv.Info.ColorMode, pv.Detector())
	if err != nil || res[2].Status != StatusApplied {
		t.Fatalf("%v %v", err, res)
	}
	if src.got != [2]int{300, 225} || len(src.want) != 1 || src.want[0] != (imageedit.LayoutWant{Seals: true, Photos: true}) {
		t.Errorf("应当问一次、两样一起，给转过 90° 的缩小图：%v %v", src.got, src.want)
	}
	if len(st.Photos) != imageedit.MaxPhotos {
		t.Fatalf("应留 %d 个框，得到 %v", imageedit.MaxPhotos, st.Photos)
	}
	near := func(a, b int) bool { return a-b <= 6 && b-a <= 6 } // 缩小图上边上的像素混了纸色，差几个像素
	if b := st.Photos[0]; !near(b.X, 150) || !near(b.Y, 200) || !near(b.X+b.W, 330) || !near(b.Y+b.H, 440) {
		t.Errorf("换回来的框 %+v，应在 (150,200)–(330,440) 附近", b)
	}
	p, err := env.Generate(context.Background(), path, Prelim(imageedit.Settings{}, ops), imageedit.GenerateOptions{
		Prepare: func(pv *imageedit.Preview) (imageedit.Settings, error) {
			st, _, err := Compose(imageedit.Settings{}, ops, true, W, H, pv.Info.ColorMode, pv.Detector())
			return st, err
		},
	})
	if err != nil || len(p.Settings.Photos) != imageedit.MaxPhotos {
		t.Fatalf("生成：%v %+v", err, p)
	}
}

// writePNG 把 img 存成测试临时目录里的 PNG，返回路径。
func writePNG(t *testing.T, img image.Image) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "page.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return path
}
