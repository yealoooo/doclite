package imageedit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"doclite/imaging/imagehdr"
)

// 擦除（M13）：框里填成周围的纸色（发黄、渐变的纸上按位置过渡，不是白块），框外不动、原图不动；1 位黑白填白；
// 框跟着旋转；框要在图内。
func TestErase(t *testing.T) {
	// 300×200 的纸：R 240，G、B 随位置渐变（发黄、光照不匀）；中间一块黑的（污渍）。
	paperAt := func(x, y int) [3]int { return [3]int{240, 230 - x/10, 200 - y/10} }
	src := newRaster(300, 200, 3)
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			p, c := src.Pix[(y*300+x)*3:], paperAt(x, y)
			if x >= 100 && x < 140 && y >= 60 && y < 100 {
				c = [3]int{20, 20, 20}
			}
			p[0], p[1], p[2] = byte(c[0]), byte(c[1]), byte(c[2])
		}
	}
	orig := append([]byte(nil), src.Pix...)
	info := imagehdr.Info{Width: 300, Height: 200, DPI: 300, ColorMode: imagehdr.ColorColor}
	st := Settings{Erase: []EraseBox{{X: 95, Y: 55, W: 50, H: 50}}}
	out, _, _ := plainEnv.Render(src, st, info, false)
	if !bytes.Equal(src.Pix, orig) {
		t.Fatal("擦除改了原图")
	}
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			p, want := out.Pix[(y*300+x)*3:], paperAt(x, y)
			in := x >= 95 && x < 145 && y >= 55 && y < 105
			for c := 0; c < 3; c++ {
				got := int(p[c])
				if !in && got != int(orig[(y*300+x)*3+c]) {
					t.Fatalf("框外 (%d,%d) 变了", x, y)
				}
				if in && (got < want[c]-3 || got > want[c]+3) {
					t.Fatalf("框里 (%d,%d) 通道 %d 是 %d，周围的纸色约 %d", x, y, c, got, want[c])
				}
			}
		}
	}
	if b, _, _ := plainEnv.Render(src, st, info, true); !bytes.Equal(b.Pix, orig) {
		t.Fatal("beforeCrop 应停在擦除之前")
	}
	// 贴着图边的框（左边没有环）、和文字挨着的框：仍是纸色。
	st = Settings{Erase: []EraseBox{{X: 0, Y: 50, W: 30, H: 40}}}
	out, _, _ = plainEnv.Render(src, st, info, false)
	if p := out.Pix[(70*300+5)*3:]; p[0] < 235 || p[1] < 224 || p[2] < 188 {
		t.Fatalf("贴边的框填成了 %v", p[:3])
	}
	// 1 位黑白的原图填白。
	bw := plain(60, 40, 255)
	rect(bw, 10, 10, 30, 30, 0)
	out, _, _ = plainEnv.Render(bw, Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 30, H: 30}}},
		imagehdr.Info{Width: 60, Height: 40, ColorMode: imagehdr.ColorBW}, false)
	if darkest(out, 0, 0, 60, 40) != 255 {
		t.Fatal("1 位黑白的原图应填白")
	}
	// 框跟着转（同裁剪框），转四次回到原样；框要在图内。
	cur := Settings{Rotate: 90, Erase: []EraseBox{{X: 10, Y: 20, W: 100, H: 200, Auto: true}, {X: 0, Y: 0, W: 5, H: 5}}}
	got := RotateSettings(cur, 90, 1000, 600)
	if got.Erase[0] != (EraseBox{X: 1000 - 220, Y: 10, W: 200, H: 100, Auto: true}) || cur.Erase[0].X != 10 {
		t.Fatalf("擦除框跟着转：%+v", got.Erase)
	}
	if err := got.Check(1000, 600); err != nil {
		t.Fatal(err)
	}
	back := cur
	for range 4 {
		back = RotateSettings(back, 90, 1000, 600)
	}
	if !Same(back, cur) {
		t.Fatalf("转四次应回到原样：%+v", back.Erase)
	}
	if err := (Settings{Erase: []EraseBox{{X: 590, Y: 0, W: 20, H: 5}}}).Check(600, 1000); err == nil {
		t.Fatal("出界的擦除框应报错")
	}
}

// 亮度对比度（M13）的查表；灰度在亮度对比度之后转；彩色开了灰度存成灰度图（JPEG、TIFF、PNG），预览也是灰度；
// 同一组参数生成两次结果一样。
func TestAdjustGray(t *testing.T) {
	id := adjustLUT(0, 0)
	for v := range id {
		if int(id[v]) != v {
			t.Fatalf("0、0 应不变：%d → %d", v, id[v])
		}
	}
	for _, tc := range []struct{ b, c, v, want int }{
		{0, 100, 128, 128}, {0, 100, 200, 255}, {0, 100, 100, 44}, // 对比度 ×3，以 128 为中心
		{0, -100, 228, 148}, {0, -100, 28, 108}, // ×0.2
		{50, 0, 100, 164}, {-100, 0, 100, 0}, {100, 0, 200, 255}, // 亮度 ±1.28 × b
		{10, 20, 240, 128 + 157 + 13}, // (240−128)×1.4 = 156.8 → 157，+13，到顶 255
	} {
		want := min(255, tc.want)
		if got := adjustLUT(tc.b, tc.c)[tc.v]; int(got) != want {
			t.Errorf("亮度 %d 对比度 %d：%d → %d，应为 %d", tc.b, tc.c, tc.v, got, want)
		}
	}
	src := plain(40, 30, 200, 60, 40)
	info := imagehdr.Info{Width: 40, Height: 30, ColorMode: imagehdr.ColorColor}
	out, _, _ := plainEnv.Render(src, Settings{Adjust: &Adjust{Brightness: 10, Contrast: 30}, Grayscale: true}, info, false)
	lut := adjustLUT(10, 30)
	if want := lumaOf(lut[200], lut[60], lut[40]); out.Ch != 1 || int(out.Pix[0]) != want {
		t.Fatalf("先调再转灰度：%d 通道、%d，应为 1 通道、%d", out.Ch, out.Pix[0], want)
	}

	gray := Settings{Grayscale: true, Adjust: &Adjust{Contrast: 20}, Erase: []EraseBox{{X: 2, Y: 3, W: 20, H: 20}}}
	for _, tc := range []struct {
		file   string
		format imagehdr.Format
		color  imagehdr.ColorMode
	}{
		{"jpeg-exif6.jpg", imagehdr.JPEG, imagehdr.ColorGray},
		{"tiff-lzw-rgb.tif", imagehdr.TIFF, imagehdr.ColorGray},
		{"png-alpha.png", imagehdr.PNG, imagehdr.ColorGray},
		{"jpeg-gray.jpg", imagehdr.JPEG, imagehdr.ColorGray},
		{"bmp-1bit.bmp", imagehdr.TIFF, imagehdr.ColorBW},
	} {
		path := filepath.Join(samplesDir, tc.file)
		p, err := plainEnv.Generate(context.Background(), path, gray, GenerateOptions{})
		if err != nil {
			t.Fatalf("%s：%v", tc.file, err)
		}
		hdr, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
		if err != nil || hdr.Format != tc.format || hdr.ColorMode != tc.color || p.Output.ColorMode() != tc.color {
			t.Errorf("%s：生成 %+v（%v），应为 %s %s", tc.file, hdr, err, tc.format, tc.color)
		}
		again, _ := plainEnv.Generate(context.Background(), path, gray, GenerateOptions{})
		if !bytes.Equal(p.Data, again.Data) {
			t.Errorf("%s：两次生成的结果不一样", tc.file)
		}
	}
	pv, err := plainEnv.LoadPreview(context.Background(), filepath.Join(samplesDir, "jpeg-exif6.jpg"), 800)
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _ := pv.Render(gray, false); r.Ch != 1 || pv.Img.Ch != 3 {
		t.Fatalf("开了灰度的预览应是灰度：%d 通道", r.Ch)
	}
	if OutputFor(pv.Info, gray).ColorMode() != imagehdr.ColorGray || pv.Info.ColorMode != imagehdr.ColorColor {
		t.Fatal("彩色原图开了灰度应存成灰度")
	}
}

// 参数（M13 的几项）：规整（空的 erase、0 的 adjust、false 的 grayscale 不写）、范围、个数。
func TestSettingsM13(t *testing.T) {
	st, err := ParseSettings(json.RawMessage(`{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},` +
		`{"x":3100,"y":5200,"w":400,"h":120}],"adjust":{"brightness":10,"contrast":20},"grayscale":true}`))
	if err != nil {
		t.Fatal(err)
	}
	ops, _ := EditOps(st, "")
	if string(ops) != `{"engine":"doclite-client/2","settings":{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},`+
		`{"x":3100,"y":5200,"w":400,"h":120}],"adjust":{"brightness":10,"contrast":20},"grayscale":true}}` {
		t.Fatalf("edit_ops = %s", ops)
	}
	st, err = ParseSettings(json.RawMessage(`{"erase":[],"adjust":{"brightness":0,"contrast":0},"grayscale":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if ops, _ = EditOps(st, ""); string(ops) != `{"engine":"doclite-client/2","settings":{"rotate":0}}` {
		t.Fatalf("规整后应不写：%s", ops)
	}
	many := `{"erase":[` + string(bytes.Repeat([]byte(`{"x":0,"y":0,"w":1,"h":1},`), 30)) + `{"x":0,"y":0,"w":1,"h":1}]}`
	for _, raw := range []string{
		many,
		`{"erase":[{"x":0,"y":0,"w":0,"h":1}]}`,
		`{"erase":[{"x":-1,"y":0,"w":5,"h":1}]}`,
		`{"erase":{"x":0}}`,
		`{"adjust":{"brightness":101,"contrast":0}}`,
		`{"adjust":{"brightness":0,"contrast":-101}}`,
		`{"adjust":{"brightness":1.5,"contrast":0}}`,
		`{"adjust":{"gamma":1}}`,
		`{"grayscale":1}`,
	} {
		_, err := ParseSettings(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidSettings {
			t.Errorf("%.60s：%v，应为 invalid_settings", raw, err)
		}
	}
}

// 每页的合并（M13 的几项）：自动转正（rotate 写成测出的，框跟着转；测不出不变）→ 纠斜（按测出的方向测）→ 去装订孔（按转过、
// 纠斜之后的图找；换掉原来 auto 的框、手动的保留、最多 30 个；没找到不变）→ 亮度对比度、灰度（原图不是彩色的不写）。
func TestMergeM13(t *testing.T) {
	cur := Settings{Rotate: 90, Crop: &Crop{X: 10, Y: 20, W: 100, H: 200, Mode: CropFill},
		Erase: []EraseBox{{X: 1, Y: 2, W: 3, H: 4}, {X: 50, Y: 60, W: 10, H: 10, Auto: true}}}
	got := Merge(cur, Ops{Orient: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{orient: 270, orientOK: true})
	want := RotateSettings(cur, 180, 1000, 600)
	if got.Rotate != 270 || !Same(got, want) || *got.Crop != *want.Crop || got.Erase[0] != want.Erase[0] {
		t.Fatalf("转正到 270°：%+v", got)
	}
	if got = Merge(cur, Ops{Orient: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{}); !Same(got, cur) {
		t.Fatalf("测不出方向应不变：%+v", got)
	}
	f := &fakeDetector{orient: 0, orientOK: true, angle: 2, angleOK: true,
		holes: []EraseBox{{X: 5, Y: 6, W: 7, H: 8, Auto: true}, {X: 900, Y: 6, W: 7, H: 8, Auto: true}}}
	got = Merge(cur, Ops{Orient: true, Deskew: true, Holes: true}, 1000, 600, imagehdr.ColorColor, f)
	manual := RotateSettings(cur, 270, 1000, 600).Erase[0]
	if len(f.calls) != 3 || f.calls[0] != "orient" || f.calls[1] != "deskew" || f.calls[2] != "holes" || f.holesDeg != 0 ||
		f.holesTilt != 2 || len(got.Erase) != 3 || got.Erase[0] != manual || got.Erase[1] != f.holes[0] || !got.Erase[2].Auto {
		t.Fatalf("转正、纠斜、去装订孔：%v %+v", f.calls, got.Erase)
	}
	if got = Merge(cur, Ops{Holes: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{}); !Same(got, cur) || !got.Erase[1].Auto {
		t.Fatalf("没找到孔应不变：%+v", got.Erase)
	}
	many := Settings{}
	for i := range 29 {
		many.Erase = append(many.Erase, EraseBox{X: i, Y: 0, W: 1, H: 1})
	}
	got = Merge(many, Ops{Holes: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{holes: f.holes})
	if len(got.Erase) != MaxErase || got.Erase[29] != f.holes[0] {
		t.Fatalf("合起来最多 30 个：%d", len(got.Erase))
	}

	ops := Ops{Adjust: &Adjust{Brightness: 5, Contrast: -10}, Grayscale: true}
	got = Merge(cur, ops, 1000, 600, imagehdr.ColorColor, &fakeDetector{})
	if *got.Adjust != *ops.Adjust || !got.Grayscale || !Same(WithCleanup(cur, ops, imagehdr.ColorColor), got) || Same(got, cur) {
		t.Fatalf("亮度对比度、灰度：%+v", got)
	}
	if got = Merge(cur, Ops{Grayscale: true}, 1000, 600, imagehdr.ColorGray, &fakeDetector{}); got.Grayscale || !Same(got, cur) {
		t.Fatal("原图不是彩色的页灰度不写（不算变化）")
	}

	// Same：擦除框不看先后、不看 auto；亮度对比度都是 0 同不调。
	a := Settings{Erase: []EraseBox{{X: 1, Y: 1, W: 2, H: 2, Auto: true}, {X: 5, Y: 5, W: 1, H: 1}}, Adjust: &Adjust{}}
	b := Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 1, H: 1}, {X: 1, Y: 1, W: 2, H: 2}}}
	if !Same(a, b) || Same(a, Settings{Erase: b.Erase[:1]}) || Same(b, Settings{Erase: b.Erase, Grayscale: true}) {
		t.Fatal("Same 不对")
	}

	// BatchOps 的写法。
	ops, err := ParseOps(json.RawMessage(`{"orient":true,"holes":true,"adjust":{"brightness":0,"contrast":30},"grayscale":true,"rotate":0}`))
	if err != nil || !ops.Orient || !ops.Holes || ops.Adjust.Contrast != 30 || !ops.Grayscale {
		t.Fatalf("ParseOps：%+v %v", ops, err)
	}
	if raw, _ := json.Marshal(ops); string(raw) != `{"orient":true,"holes":true,"adjust":{"brightness":0,"contrast":30},"grayscale":true}` {
		t.Fatalf("Ops 的 JSON：%s", raw)
	}
	for _, raw := range []string{
		`{"orient":true,"rotate":90}`,
		`{"adjust":{"brightness":0,"contrast":0}}`,
		`{"adjust":{"brightness":0,"contrast":120}}`,
		`{"orient":false,"holes":false,"grayscale":false}`,
		`{"holes":1}`,
	} {
		_, err := ParseOps(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidSettings {
			t.Errorf("%s：%v，应为 invalid_settings", raw, err)
		}
	}
}
