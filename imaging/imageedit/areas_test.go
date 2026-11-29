package imageedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
)

// 局部处理的参数（M22-3）：校验（整数、宽高、四种合起来最多 30 个、档、亮度对比度的范围和不能都是 0、不认识的键）和规整（空的组去掉、
// 全空是 nil、不写）；照片框最多 10 个。
func TestAreasSettings(t *testing.T) {
	st, err := ParseSettings(json.RawMessage(`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}],"text_enhance":[],` +
		`"adjust":[{"x":0,"y":0,"w":9,"h":9,"brightness":-100,"contrast":0}]}}`))
	if err != nil || st.Areas == nil || len(st.Areas.Sharpen) != 1 || st.Areas.TextEnhance != nil || len(st.Areas.Adjust) != 1 {
		t.Fatalf("%v %+v", err, st.Areas)
	}
	if b, _ := json.Marshal(st); string(b) != `{"rotate":0,"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}],`+
		`"adjust":[{"x":0,"y":0,"w":9,"h":9,"brightness":-100,"contrast":0}]}}` {
		t.Errorf("规整后的写法：%s", b)
	}
	for _, raw := range []string{`{"areas":{}}`, `{"areas":null}`, `{"areas":{"despeckle":[],"adjust":[]}}`} {
		st, err := ParseSettings(json.RawMessage(raw))
		if b, _ := json.Marshal(st); err != nil || st.Areas != nil || string(b) != `{"rotate":0}` {
			t.Errorf("%s：全空的 areas 应规整成不写：%v %s", raw, err, b)
		}
	}
	many := `{"areas":{"despeckle":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1,"level":"large"},`, 15) +
		`{"x":1,"y":1,"w":1,"h":1,"level":"large"}],"adjust":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1,"brightness":1,"contrast":0},`, 14) +
		`{"x":1,"y":1,"w":1,"h":1,"brightness":1,"contrast":0}]}}` // 16 + 15 = 31 个
	for _, raw := range []string{
		many,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":0,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":-1,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":1.5,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"huge"}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small","z":1}]}}`,
		`{"areas":{"whiten":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":0,"contrast":0}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":101,"contrast":0}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":1,"contrast":0,"level":"small"}]}}`,
		`{"photos":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, MaxPhotos) + `{"x":1,"y":1,"w":1,"h":1}]}`,
	} {
		var ie *Error
		if _, err := ParseSettings(json.RawMessage(raw)); !errors.As(err, &ie) || ie.Code != CodeInvalidSettings {
			t.Errorf("%.60s…：应当是 invalid_settings，得到 %v", raw, err)
		}
	}
	if keys := UnknownSettingsKeys(json.RawMessage(`{"areas":{"sharpen":[{"x":1,"z":2}],"whiten":[]}}`)); strings.Join(keys, ",") !=
		"areas.sharpen[].z,areas.whiten" {
		t.Errorf("不认识的键：%v", keys)
	}
	if _, err := ParseSettings(json.RawMessage(`{"photos":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, MaxPhotos-1) +
		`{"x":1,"y":1,"w":1,"h":1}]}`)); err != nil || MaxPhotos != 10 {
		t.Errorf("照片框 %d 个：%v", MaxPhotos, err)
	}
	// 框选的框算在 Same 里（先后也算：亮度对比度后面的盖住前面的）；没有 areas 和全空的一样。
	a := Settings{Areas: &Areas{Adjust: []AreaAdjust{{X: 1, Y: 1, W: 5, H: 5, Brightness: 10}, {X: 2, Y: 2, W: 5, H: 5, Contrast: 10}}}}
	b := a.Clone()
	if !Same(a, b) || Same(a, Settings{}) || !Same(Settings{}, Settings{Areas: &Areas{}}) {
		t.Error("Same 里的 areas")
	}
	b.Areas.Adjust[0], b.Areas.Adjust[1] = b.Areas.Adjust[1], b.Areas.Adjust[0]
	if Same(a, b) || a.Areas.Adjust[0].Brightness != 10 {
		t.Error("亮度对比度的框换了先后不一样；Clone 要复制 areas")
	}
}

// areaPage 是一张 150 dpi 的灰度"文字页"（锐化有东西可改）。
func areaPage(w, h int) (*Raster, imagehdr.Info) {
	r := newRaster(w, h, 1)
	textPage(r, 0, 0, w, h, 7)
	return r, imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorGray}
}

// render 是 env 按 st 在 src 上生成（出错就停）。
func render(t *testing.T, env *Env, src *Raster, st Settings, info imagehdr.Info) *Raster {
	t.Helper()
	out, _, err := env.Render(src, st, info, false)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// 锐化、亮度对比度的框边（M22-3）：框外逐字节不变（整页开着时同整页的），框边往里 min(2 mm, 短边 / 4) 单调地加到全强度，全强度的地方
// 和整页开那一档逐字节一样（档取大的、亮度对比度相加）；叠住的亮度对比度按后面的；只用一个线程算的结果一样。
func TestAreaRamp(t *testing.T) {
	const w, h = 320, 260
	src, info := areaPage(w, h)
	box := Box{X: 60, Y: 50, W: 160, H: 120}
	ramp := 2 * 150 / 25.4        // 2 mm（150 dpi）约 11.8 像素，短边 / 4 = 30
	full := func(x, y int) bool { // 离框边超过过渡的宽：全强度
		return float64(x)+0.5 >= float64(box.X)+ramp && float64(x)+0.5 <= float64(box.X+box.W)-ramp &&
			float64(y)+0.5 >= float64(box.Y)+ramp && float64(y)+0.5 <= float64(box.Y+box.H)-ramp
	}
	inBox := func(x, y int) bool { return x >= box.X && x < box.X+box.W && y >= box.Y && y < box.Y+box.H }
	check := func(name string, got, outside, inside *Raster) {
		t.Helper()
		bad := 0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := y*w + x
				v, o, n := got.Pix[i], outside.Pix[i], inside.Pix[i]
				switch {
				case !inBox(x, y) && v != o, full(x, y) && v != n, v < min(o, n) || v > max(o, n):
					bad++
				}
			}
		}
		if bad > 0 {
			t.Errorf("%s：%d 个像素不对（框外要同框外的、全强度的同框里那一档的、过渡里在两者之间）", name, bad)
		}
	}
	lv := func(name string) *string { return level(name) }
	sharpBox := &Areas{Sharpen: []AreaLevel{{X: box.X, Y: box.Y, W: box.W, H: box.H, Level: "large"}}}
	large := render(t, plainEnv, src, Settings{Sharpen: lv("large")}, info)
	small := render(t, plainEnv, src, Settings{Sharpen: lv("small")}, info)
	check("锐化：只有框", render(t, plainEnv, src, Settings{Areas: sharpBox}, info), src, large)
	check("锐化：整页小、框里大", render(t, plainEnv, src, Settings{Sharpen: lv("small"), Areas: sharpBox}, info), small, large)
	if got := render(t, plainEnv, src, Settings{Sharpen: lv("large"), Areas: sharpBox}, info); !bytes.Equal(got.Pix, large.Pix) {
		t.Error("框的档不比整页的大：和整页一样")
	}

	// 亮度对比度：平的灰（128）上框边往里单调变亮；整页 +10、框里 +40 → 框里是 +50；后面的框盖住前面的。
	flat := plain(w, h, 128)
	adj := func(b, c int) *Raster {
		return render(t, plainEnv, flat, Settings{Adjust: &Adjust{Brightness: b, Contrast: c}}, info)
	}
	boxes := &Areas{Adjust: []AreaAdjust{{X: box.X, Y: box.Y, W: box.W, H: box.H, Brightness: 40},
		{X: 150, Y: 100, W: 120, H: 120, Brightness: -40, Contrast: 20}}}
	got := render(t, plainEnv, flat, Settings{Adjust: &Adjust{Brightness: 10}, Areas: boxes}, info)
	page, first, second := adj(10, 0), adj(50, 0), adj(-30, 20)
	y := 80 // 只在第一个框里的一行
	prev := page.Pix[y*w]
	for x := 0; x < 150; x++ {
		v := got.Pix[y*w+x]
		if v < prev || (x < box.X && v != page.Pix[y*w+x]) || (x >= box.X+12 && v != first.Pix[y*w+x]) {
			t.Fatalf("第 %d 列：%d（前一列 %d），框外应是 %d、全强度 %d", x, v, prev, page.Pix[y*w+x], first.Pix[y*w+x])
		}
		prev = v
	}
	if mid := got.Pix[y*w+box.X+6]; mid <= page.Pix[0] || mid >= first.Pix[0] {
		t.Errorf("框边往里 6 像素应在过渡里：%d", mid)
	}
	if v := got.Pix[160*w+200]; v != second.Pix[0] {
		t.Errorf("两个框叠住、都是全强度的地方按后面的：%d，应是 %d", v, second.Pix[0])
	}
	if v := got.Pix[250*w+300]; v != page.Pix[0] {
		t.Errorf("框外照整页：%d", v)
	}

	// 只用一个线程（多线程只按行分工）：四种都有的结果一样，同一组参数两次也一样。
	fm := &fakeModels{boxes: []TextBox{lineBox(160, 120, 300, 40, 0)}, boxesOK: true}
	env := fakeEnv(fm, nil)
	all := Settings{Despeckle: lv("small"), Areas: &Areas{TextEnhance: []AreaLevel{{X: 40, Y: 60, W: 200, H: 100, Level: "large"}},
		Despeckle: []AreaLevel{{X: 10, Y: 10, W: 200, H: 200, Level: "large"}}, Sharpen: sharpBox.Sharpen, Adjust: boxes.Adjust}}
	a := render(t, env, src, all, info)
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	if b := render(t, env, src, all, info); !bytes.Equal(a.Pix, b.Pix) {
		t.Error("只用一个线程算的不一样")
	}
}

// 去噪点只去整个在框里的点（M22-3）：框里的孤立小点去掉，框外的、跨在框边上的不动，框外一个字节都不变；整页没开去噪点也做。
func TestAreaDespeckle(t *testing.T) {
	const w, h = 600, 400
	src := plain(w, h, 225)
	info := imagehdr.Info{Width: w, Height: h, DPI: 300, ColorMode: imagehdr.ColorGray}
	box := Box{X: 100, Y: 100, W: 200, H: 150}
	rect(src, 150, 150, 153, 153, 30) // A：框里
	rect(src, 450, 150, 453, 153, 30) // B：框外
	rect(src, 299, 200, 302, 203, 30) // C：跨在框的右边上
	rect(src, 200, 100, 203, 103, 30) // D：框里、贴着上边（去它要改的一圈碰到框外）
	page := render(t, plainEnv, src, Settings{Despeckle: level("medium")}, info)
	for _, p := range [][2]int{{151, 151}, {451, 151}, {300, 201}, {201, 101}} {
		if page.Pix[p[1]*w+p[0]] < 200 {
			t.Fatalf("整页去噪点应去掉 (%d, %d) 的点", p[0], p[1])
		}
	}
	got := render(t, plainEnv, src, Settings{Areas: &Areas{Despeckle: []AreaLevel{{X: box.X, Y: box.Y, W: box.W, H: box.H,
		Level: "medium"}}}}, info)
	if got.Pix[151*w+151] < 200 {
		t.Error("框里的点应去掉")
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x < box.X || x >= box.X+box.W || y < box.Y || y >= box.Y+box.H) && got.Pix[y*w+x] != src.Pix[y*w+x] {
				t.Fatalf("框外 (%d, %d) 变了", x, y)
			}
		}
	}
	if got.Pix[201*w+299] != 30 || got.Pix[101*w+201] != 30 {
		t.Error("跨在框边上的点、要改的一圈碰到框外的点不动")
	}
}

// 框换到这一步的图上（M22-3）：转角、纠斜、展平、裁掉、预览的缩小图上，框里（离框边超过 1 个原图像素）的像素都改了、框外的都没改——
// 和 [Geometry]（M22-2 的换算，浮点）把像素中心换回原图的结果对得上；纠斜过的图上框是斜的（改了的像素比外接框少得多）。
func TestAreaGeometry(t *testing.T) {
	const W, H = 400, 300
	box := Box{X: 120, Y: 80, W: 140, H: 100}
	info := imagehdr.Info{Width: W, Height: H, DPI: 150, ColorMode: imagehdr.ColorGray}
	full := plain(W, H, 128)
	small := downscale(full, 200, 150)
	grid := &Dewarp{Cols: 3, Rows: 3, DY: []int{80, -60, 120, 0, 90, -40, -100, 30, 60}}
	for _, tc := range []struct {
		name  string
		img   *Raster
		st    Settings
		slant bool
	}{
		{"不动", full, Settings{}, false},
		{"右转", full, Settings{Rotate: 90}, false},
		{"转 180", full, Settings{Rotate: 180}, false},
		{"左转、裁掉", full, Settings{Rotate: 270, Crop: &Crop{X: 30, Y: 60, W: 250, H: 300, Mode: CropCut}}, false},
		{"纠斜", full, Settings{Deskew: &Deskew{Angle: 12}}, true},
		{"右转、纠斜、展平、裁掉", full, Settings{Rotate: 90, Deskew: &Deskew{Angle: -7}, Dewarp: grid,
			Crop: &Crop{X: 20, Y: 30, W: 260, H: 330, Mode: CropCut}}, true},
		{"涂白", full, Settings{Crop: &Crop{X: 100, Y: 50, W: 200, H: 200, Mode: CropFill}}, false},
		{"预览：左转、纠斜、裁掉", small, Settings{Rotate: 270, Deskew: &Deskew{Angle: 9},
			Crop: &Crop{X: 30, Y: 40, W: 240, H: 330, Mode: CropCut}}, true},
	} {
		st := tc.st
		st.Areas = &Areas{Adjust: []AreaAdjust{{X: box.X, Y: box.Y, W: box.W, H: box.H, Brightness: 60}}}
		before := render(t, plainEnv, tc.img, tc.st, info)
		out := render(t, plainEnv, tc.img, st, info)
		g := NewGeometry(st, W, H)
		gw, gh := GeometrySize(W, H, st.Rotate)
		pgw, pgh := GeometrySize(tc.img.W, tc.img.H, st.Rotate)
		ox, oy := 0, 0
		if c := st.Crop; c != nil && c.Mode == CropCut {
			ox, oy, _, _ = scaleRect(c, pgw, pgh, gw, gh)
		}
		fx, fy := float64(gw)/float64(pgw), float64(gh)/float64(pgh)
		tol := 1.0 + 2*max(fx, fy) - 2 // 全尺寸 1 个像素，缩小图上 2 个像素
		bad, changed, x0, y0, x1, y1 := 0, 0, out.W, out.H, -1, -1
		for y := 0; y < out.H; y++ {
			for x := 0; x < out.W; x++ {
				v := Point{X: (float64(x+ox) + 0.5) * fx, Y: (float64(y+oy) + 0.5) * fy}
				p, ok := g.SettingsToOriginal(v)
				d := min(p.X-float64(box.X), float64(box.X+box.W)-p.X, p.Y-float64(box.Y), float64(box.Y+box.H)-p.Y)
				hit := out.Pix[y*out.W+x] != before.Pix[y*out.W+x]
				if hit {
					changed++
					x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				}
				if ok && ((d > tol && !hit) || (d < -tol && hit)) {
					bad++
				}
			}
		}
		if bad > 0 || changed == 0 {
			t.Errorf("%s：%d 个像素和换算对不上（改了 %d 个）", tc.name, bad, changed)
		}
		if area := (x1 - x0 + 1) * (y1 - y0 + 1); tc.slant && changed*10 > area*9 {
			t.Errorf("%s：纠斜过的框应是斜的：改了 %d 个像素，外接框 %d", tc.name, changed, area)
		}
	}
}

// 文字增强的框（M22-3，假模型给字行）：只改框里字行的笔画，框外（含框外那段字行）一个字节都不变，全强度的地方和整页开那一档一样；
// 整页开着时框外同整页的；整页没开、只有框也要模型（用不了是 model_unavailable）。
func TestAreaTextEnhance(t *testing.T) {
	const w, h = 600, 400
	src := plain(w, h, 238, 234, 222)
	rect(src, 60, 90, 72, 110, 40, 40, 42)      // 框外的黑字
	rect(src, 200, 90, 212, 110, 180, 177, 168) // 框里的淡字
	rect(src, 262, 90, 276, 110, 180, 177, 168) // 跨在框边上的淡字
	info := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorColor}
	fm := &fakeModels{boxes: []TextBox{lineBox(300, 100, 520, 60, 0)}, boxesOK: true}
	env := fakeEnv(fm, nil)
	box := Box{X: 150, Y: 60, W: 120, H: 90}
	areas := &Areas{TextEnhance: []AreaLevel{{X: box.X, Y: box.Y, W: box.W, H: box.H, Level: "large"}}}
	large := render(t, env, src, Settings{TextEnhance: level("large")}, info)
	small := render(t, env, src, Settings{TextEnhance: level("small")}, info)
	for _, c := range []struct {
		name    string
		st      Settings
		outside *Raster
	}{
		{"只有框", Settings{Areas: areas}, src},
		{"整页小、框里大", Settings{TextEnhance: level("small"), Areas: areas}, small},
	} {
		got := render(t, env, src, c.st, info)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := (y*w + x) * 3
				in := x >= box.X && x < box.X+box.W && y >= box.Y && y < box.Y+box.H
				if !in && !bytes.Equal(got.Pix[i:i+3], c.outside.Pix[i:i+3]) {
					t.Fatalf("%s：框外 (%d, %d) 应同框外的", c.name, x, y)
				}
			}
		}
		if lumaAt(got, 206, 100) != lumaAt(large, 206, 100) || lumaAt(got, 206, 100) >= lumaAt(src, 206, 100) {
			t.Errorf("%s：框里的淡字应和整页 large 一样深：%d、%d", c.name, lumaAt(got, 206, 100), lumaAt(large, 206, 100))
		}
	}
	noModel := fakeEnv(&fakeModels{unavailable: "没装"}, nil)
	var ie *Error
	if _, _, err := noModel.Render(src, Settings{Areas: areas}, info, false); !errors.As(err, &ie) || ie.Code != CodeModelUnavailable {
		t.Errorf("只有框也要模型：%v", err)
	}
	// 1 位黑白的原图不做文字增强、锐化（框的也不做，也不要模型）。
	bw := plain(w, h, 255)
	bwInfo := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorBW}
	st := Settings{Areas: &Areas{TextEnhance: areas.TextEnhance, Sharpen: []AreaLevel{{X: 0, Y: 0, W: w, H: h, Level: "large"}}}}
	if out, _, err := noModel.Render(bw, st, bwInfo, false); err != nil || !bytes.Equal(out.Pix, bw.Pix) {
		t.Errorf("1 位黑白：%v", err)
	}
}
