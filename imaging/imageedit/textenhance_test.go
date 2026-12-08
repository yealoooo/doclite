package imageedit

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 文字增强（假模型给框）：框外一个字节都不变、框里的纸不变；框里的字变深，淡字变深得多、档越重越深；蓝色的笔画色相
// 不变、更饱和，灰的仍是灰的；框里的红章（印章色）连同挨着它的一圈不动；同样的输入两次结果一样，不改输入。
func TestTextEnhance(t *testing.T) {
	const w, h = 600, 400
	src := testkit.Plain(w, h, 238, 234, 222)
	testkit.Rect(src, 60, 90, 72, 110, 40, 40, 42)       // 框 A 里的黑字
	testkit.Rect(src, 200, 90, 212, 110, 180, 177, 168)  // 框 A 里的淡字
	testkit.Rect(src, 400, 90, 412, 110, 205, 70, 75)    // 框 A 里的红章笔画
	testkit.Rect(src, 413, 95, 430, 100, 150, 150, 150)  // 挨着红章的灰笔画
	testkit.Rect(src, 100, 240, 112, 260, 120, 140, 200) // 框 B 里的蓝字
	testkit.Rect(src, 200, 330, 212, 350, 180, 177, 168) // 框外的淡字
	orig := bytes.Clone(src.Pix)
	info := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorColor}
	fm := &fakeModels{boxes: []raster.TextBox{lineBox(300, 100, 520, 60, 0), lineBox(300, 250, 520, 60, 0)}, boxesOK: true}
	env := fakeEnv(fm, nil)
	same := func(out *raster.Raster, x0, y0, x1, y1 int) bool {
		for y := y0; y < y1; y++ {
			if !bytes.Equal(out.Pix[(y*w+x0)*3:(y*w+x1)*3], orig[(y*w+x0)*3:(y*w+x1)*3]) {
				return false
			}
		}
		return true
	}
	dark0, faint0 := lumaAt(src, 66, 100), lumaAt(src, 206, 100)
	h0, s0 := hueSat(src, 106, 250)
	prev := faint0
	for _, lv := range []string{"small", "medium", "large"} {
		out, _, err := env.Render(src, Settings{TextEnhance: testkit.Ptr(lv)}, info, false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(src.Pix, orig) {
			t.Fatal("输入不能改")
		}
		for _, c := range []struct {
			name           string
			x0, y0, x1, y1 int
		}{
			{"框 A 上面", 0, 0, w, 60},
			{"两个框之间", 0, 140, w, 210},
			{"框 B 下面（含框外的淡字）", 0, 290, w, h},
			{"框 A 左边", 0, 60, 30, 140},
			{"框 A 里的纸", 90, 70, 180, 130},
			{"框 B 里的纸", 130, 220, 500, 280},
			{"框 A 里的红章和挨着它的", 390, 70, 415, 130},
		} {
			if !same(out, c.x0, c.y0, c.x1, c.y1) {
				t.Errorf("%s：%s 应一个字节都不变", lv, c.name)
			}
		}
		dark, faint := lumaAt(out, 66, 100), lumaAt(out, 206, 100)
		if faint >= prev || dark > dark0 || faint0-faint <= 2*(dark0-dark) {
			t.Errorf("%s：黑字 %d → %d，淡字 %d → %d（上一档 %d）：字要变深、淡字变深得多、档越重越深", lv, dark0, dark, faint0, faint, prev)
		}
		prev = faint
		if p := out.Pix[(97*w+425)*3:]; max(p[0], p[1], p[2])-min(p[0], p[1], p[2]) > 2 || p[0] >= 150 {
			t.Errorf("%s：发黄的纸上灰的笔画 (150,150,150) → %v，应更深、仍是灰的", lv, p[:3])
		}
		hh, ss := hueSat(out, 106, 250)
		if math.Abs(hh-h0) > 2 || ss <= s0 || lumaAt(out, 106, 250) >= lumaAt(src, 106, 250) {
			t.Errorf("%s：蓝字色相 %.1f → %.1f、饱和度 %.2f → %.2f，应色相不变、更饱和、更深", lv, h0, hh, s0, ss)
		}
		again, _, _ := env.Render(src, Settings{TextEnhance: testkit.Ptr(lv)}, info, false)
		if !bytes.Equal(out.Pix, again.Pix) {
			t.Errorf("%s：两次结果不一样", lv)
		}
	}
	// 灰度图同样做（一个通道）。
	g := testkit.Plain(w, h, 230)
	testkit.Rect(g, 200, 90, 212, 110, 175)
	if out, _, err := env.Render(g, Settings{TextEnhance: testkit.Ptr("medium")}, imagehdr.Info{Width: w, Height: h, DPI: 150,
		ColorMode: imagehdr.ColorGray}, false); err != nil || out.Pix[100*w+206] >= 175 || out.Pix[100*w+150] != 230 {
		t.Fatalf("灰度图：%v", err)
	}
}

// 文字增强：文字行压着一条又深又窄的折缝阴影（两边各约 15 mm 逐渐暗下去，最深处纸面只有六成；背景白化的纸色跟不上）时，阴影里的纸面
// 不当成墨压暗（原来整个框压暗成深色方块），框里离阴影远的淡字照常加深。
func TestTextEnhanceShadow(t *testing.T) {
	const w, h = 600, 400
	src := testkit.Plain(w, h, 238, 234, 222)
	fold := func(x int) float64 { return 1 - 0.4*math.Exp(-math.Abs(float64(x)-300)/30) }
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := src.Pix[(y*w+x)*3:]
			for c := 0; c < 3; c++ {
				p[c] = byte(math.Round(float64(p[c]) * fold(x)))
			}
		}
	}
	testkit.Rect(src, 100, 90, 112, 110, 180, 177, 168) // 框里离阴影远的淡字
	testkit.Rect(src, 292, 92, 296, 108, 60, 60, 60)    // 阴影里的一笔
	info := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorColor}
	env := fakeEnv(&fakeModels{boxes: []raster.TextBox{lineBox(300, 100, 520, 60, 0)}, boxesOK: true}, nil)
	out, _, err := env.Render(src, Settings{TextEnhance: testkit.Ptr("medium")}, info, false)
	if err != nil {
		t.Fatal(err)
	}
	// 阴影里的纸面（笔画外）：平均最多暗 2 级，单个像素最多暗 6 级。
	var sum, n, worst int
	for y := 75; y < 125; y++ {
		for x := 280; x < 320; x++ {
			if x >= 290 && x < 298 && y >= 90 && y < 110 {
				continue
			}
			d := lumaAt(src, x, y) - lumaAt(out, x, y)
			sum, n, worst = sum+d, n+1, max(worst, d)
		}
	}
	if sum > 2*n || worst > 6 {
		t.Errorf("阴影里的纸面被压暗了：平均 %.1f 级，最多 %d 级", float64(sum)/float64(n), worst)
	}
	if a, b := lumaAt(src, 106, 100), lumaAt(out, 106, 100); a-b < 20 {
		t.Errorf("离阴影远的淡字 %d → %d，应照常加深", a, b)
	}
	if a, b := lumaAt(src, 294, 100), lumaAt(out, 294, 100); b > a {
		t.Errorf("阴影里的笔画 %d → %d，不能变浅", a, b)
	}
}

// 模型用不了（没装、加载失败、出错）时开了文字增强是 model_unavailable（原因写进 message）；1 位黑白的原图不做、不要模型；
// 没开文字增强不受影响。
func TestTextEnhanceModelUnavailable(t *testing.T) {
	src := testkit.Plain(300, 200, 240, 240, 240)
	info := imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorColor}
	st := Settings{TextEnhance: testkit.Ptr("medium")}
	for _, tc := range []struct {
		name  string
		model *fakeModels
		msg   string
	}{
		{"没装", nil, "没有文字检测模型"},
		{"加载失败", &fakeModels{unavailable: "推理库加载不了（要 macOS 14 以上）"}, "要 macOS 14 以上"},
		{"出错", &fakeModels{}, "没有跑出结果"},
	} {
		env := fakeEnv(tc.model, nil)
		_, _, err := env.Render(src, st, info, false)
		var ie *Error
		if !errors.As(err, &ie) || ie.Code != CodeModelUnavailable || !strings.Contains(ie.Msg, tc.msg) ||
			ie.NoModels != (tc.model == nil) {
			t.Errorf("%s：%v，应是 model_unavailable（含 %q）", tc.name, err, tc.msg)
		}
		// TextEnhanceAvailable：生成之前就知道，话和生成时一样（"出错"的那种只有生成时才知道）。
		ok, reason := env.TextEnhanceAvailable()
		if tc.model != nil && tc.model.unavailable == "" {
			if !ok || reason != "" {
				t.Errorf("%s：TextEnhanceAvailable = %v %q", tc.name, ok, reason)
			}
		} else if ok || reason != ie.Msg {
			t.Errorf("%s：TextEnhanceAvailable = %v %q，应为 false %q", tc.name, ok, reason, ie.Msg)
		}
		if _, _, err := (&Preview{env: env, Img: src, Info: info}).Render(st, false); !errors.As(err, &ie) || ie.Code != CodeModelUnavailable {
			t.Errorf("%s（预览）：%v", tc.name, err)
		}
		if _, _, err := env.Render(src, Settings{Whiten: testkit.Ptr("small")}, info, false); err != nil {
			t.Errorf("%s：没开文字增强也出错了：%v", tc.name, err)
		}
	}
	bw := testkit.Plain(300, 200, 255)
	testkit.Rect(bw, 50, 50, 60, 60, 0)
	out, _, err := plainEnv.Render(bw, st, imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorBW}, false)
	if err != nil || !bytes.Equal(out.Pix, bw.Pix) {
		t.Fatalf("1 位黑白的原图：%v", err)
	}
}
