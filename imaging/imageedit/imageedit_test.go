package imageedit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/membudget"
)

// 样本目录（imaging/testdata/samples，清单见它的 README.md）。
const samplesDir = "../testdata/samples"

// testEnv 是测试用的运行环境：内存预算 1.5 GiB（同客户端），像素上限同上传；m 为 nil 时没有模型。
func testEnv(m Models, log *slog.Logger) *Env {
	return NewEnv(EnvConfig{Models: m, Log: log, Memory: membudget.New(3 << 29), MaxPixels: imagehdr.DefaultMaxPixels})
}

// plainEnv 是没有模型的运行环境。
var plainEnv = testEnv(nil, nil)

// gradient 是一张 w×h 的测试图，每个像素的值各不相同（按位置算），用来核对像素搬到了哪里。
func gradient(w, h, ch int) *Raster {
	r := newRaster(w, h, ch)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for c := 0; c < ch; c++ {
				r.Pix[(y*w+x)*ch+c] = byte(y*w + x + c*7)
			}
		}
	}
	return r
}

func px(r *Raster, x, y, c int) byte { return r.Pix[(y*r.W+x)*r.Ch+c] }

// 几何：旋转后的尺寸和像素位置（顺时针）、转四次回到原样；纠斜不改尺寸、转出去的角补白；裁剪的坐标
// （裁掉、涂白、按比例换算到预览图上），裁剪框要在旋转、纠斜之后的图内。
func TestGeometry(t *testing.T) {
	src := gradient(5, 3, 3)
	for _, tc := range []struct {
		deg    int
		w, h   int
		pick   func(x, y int) (int, int) // 目标 (x, y) 来自原图的哪个像素
		gw, gh int
	}{
		{90, 3, 5, func(x, y int) (int, int) { return y, 3 - 1 - x }, 3, 5},
		{180, 5, 3, func(x, y int) (int, int) { return 5 - 1 - x, 3 - 1 - y }, 5, 3},
		{270, 3, 5, func(x, y int) (int, int) { return 5 - 1 - y, x }, 3, 5},
	} {
		got := rotate(src, tc.deg)
		if got.W != tc.w || got.H != tc.h {
			t.Fatalf("转 %d°：%d×%d，应为 %d×%d", tc.deg, got.W, got.H, tc.w, tc.h)
		}
		if gw, gh := GeometrySize(5, 3, tc.deg); gw != tc.gw || gh != tc.gh {
			t.Fatalf("GeometrySize(%d°) = %d×%d", tc.deg, gw, gh)
		}
		for y := 0; y < got.H; y++ {
			for x := 0; x < got.W; x++ {
				sx, sy := tc.pick(x, y)
				for c := 0; c < 3; c++ {
					if px(got, x, y, c) != px(src, sx, sy, c) {
						t.Fatalf("转 %d°：(%d,%d) 应来自原图 (%d,%d)", tc.deg, x, y, sx, sy)
					}
				}
			}
		}
	}
	// 顺时针 90°：原图左上角到右上角。
	if r := rotate(src, 90); px(r, r.W-1, 0, 0) != px(src, 0, 0, 0) {
		t.Fatal("顺时针 90° 后原图的左上角应在右上角")
	}
	r := src
	for range 4 {
		r = rotate(r, 90)
	}
	if !bytes.Equal(r.Pix, src.Pix) {
		t.Fatal("转四次 90° 应回到原样")
	}

	// 纠斜：全黑的图转 10°，尺寸不变，四个角补白，中间仍是黑的；正数是顺时针（右边往下）。
	black := newRaster(200, 100, 1)
	d := deskew(black, 10)
	if d.W != 200 || d.H != 100 {
		t.Fatalf("纠斜后 %d×%d，应不变", d.W, d.H)
	}
	for _, p := range [][2]int{{0, 0}, {199, 0}, {0, 99}, {199, 99}} {
		if px(d, p[0], p[1], 0) != 255 {
			t.Fatalf("纠斜后角 %v 应补白", p)
		}
	}
	if px(d, 100, 50, 0) != 0 {
		t.Fatal("纠斜后中间应仍是黑的")
	}
	// 一条横线（第 50 行）顺时针转 5°：右边那头往下、左边往上。
	line := newRaster(200, 101, 1)
	for i := range line.Pix {
		line.Pix[i] = 255
	}
	for x := 0; x < 200; x++ {
		line.Pix[50*200+x] = 0
	}
	darkest := func(r *Raster, x int) int {
		best, by := 256, -1
		for y := 0; y < r.H; y++ {
			if v := int(px(r, x, y, 0)); v < best {
				best, by = v, y
			}
		}
		return by
	}
	rl := deskew(line, 5)
	if l, rr := darkest(rl, 20), darkest(rl, 180); !(l < 50 && rr > 50) {
		t.Fatalf("顺时针 5° 后横线左边应在上（%d）、右边在下（%d）", l, rr)
	}

	// 裁剪：坐标是旋转之后的。5×3 转 90° 是 3×5，框 (1, 2, 2×3) 裁掉 → 2×3，涂白 → 3×5 框外白。
	st := Settings{Rotate: 90, Crop: &Crop{X: 1, Y: 2, W: 2, H: 3, Mode: CropCut}}
	if err := st.Check(5, 3); err != nil {
		t.Fatal(err)
	}
	rot := rotate(src, 90)
	info := imagehdr.Info{Width: 5, Height: 3}
	cutImg, _, _ := plainEnv.Render(src, st, info, false)
	if cutImg.W != 2 || cutImg.H != 3 {
		t.Fatalf("裁掉后 %d×%d，应为 2×3", cutImg.W, cutImg.H)
	}
	if px(cutImg, 0, 0, 1) != px(rot, 1, 2, 1) || px(cutImg, 1, 2, 2) != px(rot, 2, 4, 2) {
		t.Fatal("裁掉后的像素不对")
	}
	if w, h := st.OutputSize(5, 3); w != 2 || h != 3 {
		t.Fatalf("OutputSize = %d×%d", w, h)
	}
	if before, _, _ := plainEnv.Render(src, st, info, true); before.W != 3 || before.H != 5 {
		t.Fatal("停在裁剪之前应是旋转后的整张")
	}
	st.Crop.Mode = CropFill
	filled, _, _ := plainEnv.Render(src, st, info, false)
	if filled.W != 3 || filled.H != 5 || px(filled, 0, 0, 0) != 255 || px(filled, 1, 2, 0) != px(rot, 1, 2, 0) {
		t.Fatal("涂白应尺寸不变、框外白、框内不变")
	}
	if !bytes.Equal(src.Pix, gradient(5, 3, 3).Pix) {
		t.Fatal("Render 不能改动输入")
	}
	// 框超出旋转之后的图（3×5）。
	if err := (Settings{Rotate: 90, Crop: &Crop{X: 0, Y: 3, W: 3, H: 3, Mode: CropCut}}).Check(5, 3); err == nil {
		t.Fatal("框超出旋转后的图应报错")
	}
	if err := (Settings{Crop: &Crop{X: 0, Y: 0, W: 5, H: 3, Mode: CropCut}}).Check(5, 3); err != nil {
		t.Fatal("整张的框应可以：", err)
	}

	// 预览：A4 300 DPI 缩到长边 2400；全尺寸的框按比例换算到预览图（左上下整、右下上整）。
	if w, h := PreviewSize(2480, 3508, 2400); w != 1697 || h != 2400 {
		t.Fatalf("PreviewSize = %d×%d", w, h)
	}
	if w, h := PreviewSize(800, 600, 2400); w != 800 || h != 600 {
		t.Fatal("小图不放大")
	}
	x0, y0, x1, y1 := scaleRect(&Crop{X: 101, Y: 201, W: 300, H: 400}, 500, 1000, 1000, 2000)
	if x0 != 50 || y0 != 100 || x1 != 201 || y1 != 301 {
		t.Fatalf("换算到预览图的框 (%d,%d)-(%d,%d)", x0, y0, x1, y1)
	}
	// 缩小：按面积取平均，2×2 变 1×1 是四个的平均。
	sq := &Raster{W: 2, H: 2, Ch: 1, Pix: []byte{0, 100, 200, 255}}
	if s := downscale(sq, 1, 1); s.Pix[0] != 139 {
		t.Fatalf("缩小后 %d，应为 139", s.Pix[0])
	}
}

// 参数（requirements 5.12）：合法的解析出来、规整（空的 erase、0 的 adjust、位移全是 0 的 dewarp、false 的 grayscale、spine 和
// null 不写）后写成 edit_ops；不认识的键、超出范围的值、个数超了是 invalid_settings；不认识的键列得出来（UnknownSettingsKeys）。
func TestParseSettings(t *testing.T) {
	const engine = `{"engine":"doclite-client/3","settings":`
	for _, tc := range []struct{ raw, settings string }{
		{`{"rotate":90,"deskew":{"angle":-3.2,"auto":true},"crop":{"x":120,"y":80,"w":4700,"h":6850,"mode":"cut","auto":true},` +
			`"despeckle":null,"whiten":null,"binarize":null}`,
			`{"rotate":90,"deskew":{"angle":-3.2,"auto":true},"crop":{"x":120,"y":80,"w":4700,"h":6850,"mode":"cut","auto":true}}`},
		{`{"despeckle":"small","whiten":"large","seal":"medium","text_enhance":"small","binarize":{"threshold":0}}`,
			`{"rotate":0,"despeckle":"small","whiten":"large","seal":"medium","text_enhance":"small","binarize":{"threshold":0}}`},
		{`{"rotate":0,"sharpen":"medium"}`, `{"rotate":0,"sharpen":"medium"}`},
		{`{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},{"x":3100,"y":5200,"w":400,"h":120}],` +
			`"adjust":{"brightness":10,"contrast":20},"grayscale":true}`,
			`{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},{"x":3100,"y":5200,"w":400,"h":120}],` +
				`"adjust":{"brightness":10,"contrast":20},"grayscale":true}`},
		{`{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,"dy":[40,0,-12,25,0,-30]},` +
			`"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}`,
			`{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,"dy":[40,0,-12,25,0,-30]},` +
				`"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}`},
		{`{"erase":[],"adjust":{"brightness":0,"contrast":0},"grayscale":false}`, `{"rotate":0}`},
		{`{"dewarp":{"cols":2,"rows":2,"dy":[0,0,0,0]},"spine":false}`, `{"rotate":0}`},
		{`{"dewarp":null,"spine":null}`, `{"rotate":0}`},
	} {
		st, err := ParseSettings(json.RawMessage(tc.raw))
		if err != nil {
			t.Errorf("%.60s：%v", tc.raw, err)
			continue
		}
		if ops, _ := EditOps(st, nil, ""); string(ops) != engine+tc.settings+"}" {
			t.Errorf("%.60s：edit_ops = %s", tc.raw, ops)
		}
	}
	if ops, _ := EditOps(Settings{}, nil, "0199c3aa-0000-7000-8000-000000000001"); string(ops) !=
		engine+`{"rotate":0},"batch_id":"0199c3aa-0000-7000-8000-000000000001"}` {
		t.Errorf("带 batch_id 的 edit_ops = %s", ops)
	}

	grid := func(cols, rows, n int, v string) string {
		return `{"dewarp":{"cols":` + strconv.Itoa(cols) + `,"rows":` + strconv.Itoa(rows) + `,"dy":[` +
			strings.TrimSuffix(strings.Repeat(v+",", n), ",") + `]}}`
	}
	for _, raw := range []string{
		`null`, `{"rotate":45}`, `{"deskew":{"angle":15.5}}`,
		`{"crop":{"x":0,"y":0,"w":0,"h":10,"mode":"cut"}}`, `{"crop":{"x":0,"y":0,"w":5,"h":10,"mode":"trim"}}`,
		`{"rotate":0,"sharpen":true}`, `{"sharpen":"huge"}`, `{"despeckle":"huge"}`, `{"whiten":"Medium"}`, `{"seal":"max"}`,
		`{"text_enhance":"max"}`, `{"binarize":{"threshold":256}}`, `{"binarize":{"t":0}}`,
		`{"erase":[` + strings.Repeat(`{"x":0,"y":0,"w":1,"h":1},`, MaxErase) + `{"x":0,"y":0,"w":1,"h":1}]}`,
		`{"erase":[{"x":0,"y":0,"w":0,"h":1}]}`, `{"erase":[{"x":-1,"y":0,"w":5,"h":1}]}`, `{"erase":{"x":0}}`,
		`{"adjust":{"brightness":101,"contrast":0}}`, `{"adjust":{"brightness":0,"contrast":-101}}`,
		`{"adjust":{"brightness":1.5,"contrast":0}}`, `{"adjust":{"gamma":1}}`, `{"grayscale":1}`,
		grid(1, 2, 2, "0"), grid(26, 2, 52, "1"), grid(2, 26, 52, "1"), grid(15, 14, 210, "1"), grid(3, 2, 5, "1"),
		grid(2, 2, 4, "1001"), grid(2, 2, 4, "-1001"), grid(2, 2, 4, "1.5"), `{"dewarp":{"cols":2,"rows":2}}`,
		`{"dewarp":{"cols":2,"rows":2,"dy":[1,2,3,4],"auto":true}}`, `{"spine":1}`, `{"spine":"true"}`,
	} {
		_, err := ParseSettings(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidSettings {
			t.Errorf("%.70s：%v，应为 invalid_settings", raw, err)
		}
	}

	// UnknownSettingsKeys：列出 ParseSettings 不认识的键（顶层的、里面的带路径），排序、去重；大小写同 encoding/json；
	// 认识的、不是合法 JSON 的是 nil。
	for raw, want := range map[string]string{
		`{"rotate":90,"Deskew":{"angle":1},"crop":{"x":1,"y":1,"w":2,"h":2,"mode":"cut"},"seals":[]}`:         "",
		`{"rotate":90,"zoom":2,"blur":"x","crop":{"x":1,"y":1,"w":2,"h":2,"mode":"cut","rotation":3}}`:        "blur crop.rotation zoom",
		`{"erase":[{"x":1,"y":1,"w":2,"h":2,"z":1},{"x":1,"y":1,"w":2,"h":2,"z":2}],"seals":[{"x":1,"r":2}]}`: "erase[].z seals[].r",
		`{"binarize":{"t":0},"dewarp":{"cols":2,"rows":2,"dy":[0,0,0,0],"k":1},"adjust":5}`:                   "binarize.t dewarp.k",
		`{"rotate":`: "",
		`[1,2]`:      "",
	} {
		if got := strings.Join(UnknownSettingsKeys(json.RawMessage(raw)), " "); got != want {
			t.Errorf("%s：不认识的键 %q，应为 %q", raw, got, want)
		}
		if _, err := ParseSettings(json.RawMessage(raw)); want != "" && err == nil {
			t.Errorf("%s：ParseSettings 应当拒绝", raw)
		}
	}
}

// 输出格式和 DPI：每种原图生成一次（带旋转、纠斜、裁剪），用 imagehdr 读回来核对格式、颜色、尺寸、DPI
// （照抄原图，原图没写的不写）、不带方向，再用 imgdecode 解一遍（客户端看图、切块用的解码器认得）。
func TestOutput(t *testing.T) {
	for _, tc := range []struct {
		file   string
		format imagehdr.Format
		color  imagehdr.ColorMode
	}{
		{"jpeg-exif6.jpg", imagehdr.JPEG, imagehdr.ColorColor},   // 方向 6：写进像素
		{"jpeg-gray.jpg", imagehdr.JPEG, imagehdr.ColorGray},     // 灰度仍是灰度
		{"jpeg-cmyk.jpg", imagehdr.JPEG, imagehdr.ColorColor},    // CMYK → RGB
		{"tiff-lzw-rgb.tif", imagehdr.TIFF, imagehdr.ColorColor}, // TIFF → TIFF（Deflate）
		{"tiff-none-gray8.tif", imagehdr.TIFF, imagehdr.ColorGray},
		{"tiff-g4-1bit.tif", imagehdr.TIFF, imagehdr.ColorBW}, // 1 位 → 1 位 TIFF G4（M14）
		{"png-1bit.png", imagehdr.TIFF, imagehdr.ColorBW},
		{"bmp-1bit.bmp", imagehdr.TIFF, imagehdr.ColorBW},
		{"png-alpha.png", imagehdr.PNG, imagehdr.ColorColor}, // 透明铺白
		{"bmp-gray4.bmp", imagehdr.PNG, imagehdr.ColorGray},
		{"bmp-rgb24.bmp", imagehdr.PNG, imagehdr.ColorColor},
		{"gif-single.gif", imagehdr.PNG, imagehdr.ColorColor}, // 没有 DPI
		{"webp-lossy-alpha.webp", imagehdr.PNG, imagehdr.ColorColor},
	} {
		path := filepath.Join(samplesDir, tc.file)
		src, err := plainEnv.Open(path)
		if err != nil {
			t.Fatalf("%s：%v", tc.file, err)
		}
		w, h := src.Info.Width, src.Info.Height
		st := Settings{Rotate: 90, Deskew: &Deskew{Angle: 2.5},
			Crop: &Crop{X: h / 10, Y: w / 10, W: h / 2, H: w / 2, Mode: CropCut}}
		var cover image.Image
		p, err := plainEnv.Generate(context.Background(), path, st, GenerateOptions{Cover: func(img image.Image) { cover = img }})
		if err != nil {
			t.Fatalf("%s：%v", tc.file, err)
		}
		info, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
		if err != nil {
			t.Fatalf("%s：生成的图读不出文件头：%v", tc.file, err)
		}
		if info.Format != tc.format || info.ColorMode != tc.color || p.Output.Format != tc.format ||
			p.Output.ColorMode() != tc.color {
			t.Errorf("%s：生成 %s %s（Output %+v），应为 %s %s", tc.file, info.Format, info.ColorMode, p.Output,
				tc.format, tc.color)
		}
		if info.Width != h/2 || info.Height != w/2 || p.Width != h/2 || p.Height != w/2 || info.Orientation != 1 {
			t.Errorf("%s：生成 %d×%d 方向 %d，应为 %d×%d 方向 1", tc.file, info.Width, info.Height, info.Orientation, h/2, w/2)
		}
		if info.DPI != src.Info.DPI || p.DPI != src.Info.DPI {
			t.Errorf("%s：DPI %d，原图 %d", tc.file, info.DPI, src.Info.DPI)
		}
		if b := cover.Bounds(); b.Dx() != h/2 || b.Dy() != w/2 {
			t.Errorf("%s：给封面的图 %v", tc.file, b)
		}
		dec, err := imgdecode.Open(writeTemp(t, p.Data), 0)
		if err == nil {
			_, err = dec.Decode(context.Background())
		}
		if err != nil {
			t.Errorf("%s：生成的图解不了：%v", tc.file, err)
		}
	}
}

// 1 位黑白的原图纠斜后仍是纯黑白（边上的灰色重新阈值）。
func TestBilevelStaysBilevel(t *testing.T) {
	p, err := plainEnv.Generate(context.Background(), filepath.Join(samplesDir, "bmp-1bit.bmp"),
		Settings{Deskew: &Deskew{Angle: 7}}, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	src, err := imgdecode.Open(writeTemp(t, p.Data), 0)
	if err != nil {
		t.Fatal(err)
	}
	img, err := src.Decode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g, ok := img.(*image.Gray)
	if !ok {
		t.Fatalf("1 位 TIFF 应解成 *image.Gray，是 %T", img)
	}
	for _, v := range g.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("有灰色像素 %d", v)
		}
	}
}

// 同一组参数生成两次，结果逐字节一样（JPEG、并行压缩的 TIFF、1 位 TIFF G4）；预览也一样。
func TestDeterministic(t *testing.T) {
	st := Settings{Rotate: 270, Deskew: &Deskew{Angle: -3.2}, Crop: &Crop{X: 30, Y: 40, W: 500, H: 300, Mode: CropFill}}
	for _, f := range []string{"jpeg-exif6.jpg", "tiff-lzw-rgb.tif", "bmp-1bit.bmp"} {
		path := filepath.Join(samplesDir, f)
		s := st
		if f == "bmp-1bit.bmp" {
			s.Crop = &Crop{X: 2, Y: 3, W: 20, H: 30, Mode: CropFill}
		}
		a, err := plainEnv.Generate(context.Background(), path, s, GenerateOptions{})
		if err != nil {
			t.Fatalf("%s：%v", f, err)
		}
		b, err := plainEnv.Generate(context.Background(), path, s, GenerateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.Data, b.Data) {
			t.Fatalf("%s：两次生成的结果不一样", f)
		}
	}
	pv, err := plainEnv.LoadPreview(context.Background(), filepath.Join(samplesDir, "jpeg-exif6.jpg"), 800)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Img.W != 566 || pv.Img.H != 800 || pv.Info.Width != 1240 || pv.Info.Height != 1754 {
		t.Fatalf("预览的缩小图 %d×%d（原图 %d×%d）", pv.Img.W, pv.Img.H, pv.Info.Width, pv.Info.Height)
	}
	r1, _, err := pv.Render(st, false)
	if err != nil {
		t.Fatal(err)
	}
	r2, _, _ := pv.Render(st, false)
	if !bytes.Equal(r1.Pix, r2.Pix) || r1.W != 800 || r1.H != 566 {
		t.Fatalf("预览两次不一样，或尺寸 %d×%d 不对", r1.W, r1.H)
	}
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// PreviewEstimate（M19-4，服务端在读图之前按它另占自己的预算）就是 LoadPreview 占内存预算的数：预算比它少一个字节时 too_large、
// Need 是它；正好够时读得出来。彩色带方向、灰度、黑白、TIFF 的样本都试。
func TestPreviewEstimate(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"jpeg-exif6.jpg", "jpeg-gray.jpg", "png-1bit.png", "tiff-lzw-rgb.tif"} {
		path := filepath.Join(samplesDir, name)
		src, err := plainEnv.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		need := src.PreviewEstimate()
		_, err = NewEnv(EnvConfig{Memory: membudget.New(need - 1)}).LoadPreview(ctx, path, PreviewLongEdge)
		var ee *Error
		if !errors.As(err, &ee) || ee.Code != CodeTooLarge || ee.Need != need {
			t.Errorf("%s：预算少一个字节：%v，应为 too_large、要 %d", name, err, need)
		}
		if _, err := NewEnv(EnvConfig{Memory: membudget.New(need)}).LoadPreview(ctx, path, PreviewLongEdge); err != nil {
			t.Errorf("%s：预算正好够：%v", name, err)
		}
	}
}

// 极宽、极高的图缩到预览大小（M19-4 审查：3000 万×1 的灰度 PNG 实测是估算的 2.46 倍）：缩小实际分配的（除了输出的图）不超过
// 估算里算的和边长成正比的那份（downscaleBuffers）；普通大小的图那份只有几百 KB，在固定余量里（估算不变）。
func TestDownscaleBuffers(t *testing.T) {
	for _, c := range []struct{ w, h, ch int }{{2_000_000, 1, 1}, {1, 2_000_000, 1}, {1_000_000, 3, 3}, {4000, 6000, 3}} {
		r := newRaster(c.w, c.h, c.ch)
		tw, th := PreviewSize(c.w, c.h, PreviewLongEdge)
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		out := downscale(r, tw, th)
		runtime.ReadMemStats(&m1)
		got := int64(m1.TotalAlloc-m0.TotalAlloc) - int64(len(out.Pix))
		want := downscaleBuffers(c.w, c.h, c.ch)
		if got > want+64<<10 { // 64 KiB：goroutine 之类的零碎
			t.Errorf("%d×%d×%d：缩小分配了 %d 字节，估算 %d", c.w, c.h, c.ch, got, want)
		}
	}
	if b := downscaleBuffers(4000, 6000, 3); b > 1<<20 {
		t.Errorf("普通的图：%d 字节", b)
	}
	if b := downscaleBuffers(2400, 1600, 3); b != 0 {
		t.Errorf("不用缩小：%d", b)
	}
}
