package imageedit

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
)

// 文字增强（M18-4b，假模型给框）：框外一个字节都不变、框里的纸不变；框里的字变深，淡字变深得多、档越重越深；蓝色的笔画色相
// 不变、更饱和，灰的仍是灰的；框里的红章（印章色）连同挨着它的一圈不动；同样的输入两次结果一样，不改输入。
func TestTextEnhance(t *testing.T) {
	const w, h = 600, 400
	src := plain(w, h, 238, 234, 222)
	rect(src, 60, 90, 72, 110, 40, 40, 42)       // 框 A 里的黑字
	rect(src, 200, 90, 212, 110, 180, 177, 168)  // 框 A 里的淡字
	rect(src, 400, 90, 412, 110, 205, 70, 75)    // 框 A 里的红章笔画
	rect(src, 413, 95, 430, 100, 150, 150, 150)  // 挨着红章的灰笔画
	rect(src, 100, 240, 112, 260, 120, 140, 200) // 框 B 里的蓝字
	rect(src, 200, 330, 212, 350, 180, 177, 168) // 框外的淡字
	orig := bytes.Clone(src.Pix)
	info := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorColor}
	fm := &fakeModels{boxes: []TextBox{lineBox(300, 100, 520, 60, 0), lineBox(300, 250, 520, 60, 0)}, boxesOK: true}
	env := fakeEnv(fm, nil)
	same := func(out *Raster, x0, y0, x1, y1 int) bool {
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
		out, _, err := env.Render(src, Settings{TextEnhance: level(lv)}, info, false)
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
		again, _, _ := env.Render(src, Settings{TextEnhance: level(lv)}, info, false)
		if !bytes.Equal(out.Pix, again.Pix) {
			t.Errorf("%s：两次结果不一样", lv)
		}
	}
	// 灰度图同样做（一个通道）。
	g := plain(w, h, 230)
	rect(g, 200, 90, 212, 110, 175)
	if out, _, err := env.Render(g, Settings{TextEnhance: level("medium")}, imagehdr.Info{Width: w, Height: h, DPI: 150,
		ColorMode: imagehdr.ColorGray}, false); err != nil || out.Pix[100*w+206] >= 175 || out.Pix[100*w+150] != 230 {
		t.Fatalf("灰度图：%v", err)
	}
}

// 模型用不了（没装、加载失败、出错）时开了文字增强是 model_unavailable（原因写进 message）；1 位黑白的原图不做、不要模型；
// 没开文字增强不受影响。
func TestTextEnhanceModelUnavailable(t *testing.T) {
	src := plain(300, 200, 240, 240, 240)
	info := imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorColor}
	st := Settings{TextEnhance: level("medium")}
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
		// TextEnhanceAvailable（M19-5）：生成之前就知道，话和生成时一样（"出错"的那种只有生成时才知道）。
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
		if _, _, err := env.Render(src, Settings{Whiten: level("small")}, info, false); err != nil {
			t.Errorf("%s：没开文字增强也出错了：%v", tc.name, err)
		}
	}
	bw := plain(300, 200, 255)
	rect(bw, 50, 50, 60, 60, 0)
	out, _, err := plainEnv.Render(bw, st, imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorBW}, false)
	if err != nil || !bytes.Equal(out.Pix, bw.Pix) {
		t.Fatalf("1 位黑白的原图：%v", err)
	}
}
