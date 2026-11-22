package imageedit

import (
	"bytes"
	"log/slog"
	"math"
	"strings"
	"testing"
)

// lineBox 是中心 (cx, cy)、长 l、高 h、长边方向 deg（度，y 向下，正数往右下斜）的文字框。
func lineBox(cx, cy, l, h, deg float64) TextBox {
	rad := deg * math.Pi / 180
	ux, uy := math.Cos(rad)*l/2, math.Sin(rad)*l/2
	vx, vy := -math.Sin(rad)*h/2, math.Cos(rad)*h/2
	return TextBox{Pts: [4][2]float64{
		{cx - ux - vx, cy - uy - vy}, {cx + ux - vx, cy + uy - vy}, {cx + ux + vx, cy + uy + vy}, {cx - ux + vx, cy - uy + vy},
	}, Score: 0.9}
}

// lines 是 n 行方向 deg 的文字框（竖排时 deg 接近 ±90）。
func lines(n int, deg float64) []TextBox {
	var out []TextBox
	for i := range n {
		out = append(out, lineBox(450, 150+float64(i)*45, 600, 30, deg))
	}
	return out
}

// 从文字框测倾斜（M18-2）：横排的行、竖排的列、表格里的短框（连线）都测得出；只有一行、方向乱的测不出。
func TestTextSkew(t *testing.T) {
	// 表格：5 列 × 8 行的短框（框是正的，同模型对短字给的），中心排在歪 1° 的格子上。
	var table []TextBox
	rad := 1.0 * math.Pi / 180
	for r := range 8 {
		for c := range 5 {
			x, y := float64(c)*150-300, float64(r)*50-200
			table = append(table, lineBox(450+x*math.Cos(rad)-y*math.Sin(rad), 600+x*math.Sin(rad)+y*math.Cos(rad), 30, 24, 0))
		}
	}
	scattered := []TextBox{}
	for i, d := range []float64{-8, -3, 0, 4, 9, 12} {
		scattered = append(scattered, lineBox(450, 150+float64(i)*45, 600, 30, d))
	}
	for _, tc := range []struct {
		name       string
		boxes      []TextBox
		angle      float64
		ok, strong bool
	}{
		{"横排往右上斜 2°", lines(10, -2), 2, true, true},
		{"竖排", lines(8, 88.5), 1.5, true, true},
		{"表格", table, -1, true, true},
		{"两行", lines(2, 1.2), -1.2, true, false},
		{"一行", lines(1, 1), 0, false, false},
		{"方向乱", scattered, 0, false, false},
		{"没有字", nil, 0, false, false},
	} {
		got := textSkew(tc.boxes)
		if got.OK != tc.ok || got.Strong != tc.strong || (tc.ok && math.Abs(got.Angle-tc.angle) > 0.05) {
			t.Errorf("%s：%+v，应为 %.1f（%v、%v）", tc.name, got, tc.angle, tc.ok, tc.strong)
		}
	}
}

// 纠斜的判定（M18-2）：文字框测不出用投影法的，投影法测不出用文字框的；一致用投影法的；不一致时文字框有把握才用它的。
func TestChooseSkew(t *testing.T) {
	for _, tc := range []struct {
		name        string
		angle       float64
		ok          bool
		ts          textSkewResult
		want        float64
		wantOK, mix bool
	}{
		{"文字框测不出", 1.3, true, textSkewResult{}, 1.3, true, false},
		{"都测不出", 0, false, textSkewResult{}, 0, false, false},
		{"投影法测不出", 0, false, textSkewResult{Angle: -2.1, N: 2, OK: true}, -2.1, true, false},
		{"一致", 1.3, true, textSkewResult{Angle: 1.7, N: 9, OK: true, Strong: true}, 1.3, true, false},
		{"不一致、文字框有把握", 1.3, true, textSkewResult{Angle: -0.2, N: 9, OK: true, Strong: true}, -0.2, true, true},
		{"不一致、文字框没把握", 1.3, true, textSkewResult{Angle: -0.2, N: 2, OK: true}, 1.3, true, true},
	} {
		a, ok, mix := chooseSkew(tc.angle, tc.ok, tc.ts)
		if a != tc.want || ok != tc.wantOK || mix != tc.mix {
			t.Errorf("%s：%.1f %v %v，应为 %.1f %v %v", tc.name, a, ok, mix, tc.want, tc.wantOK, tc.mix)
		}
	}
}

// 自动纠斜接上文字检测（M18-2，假模型）：模型和投影法按 [chooseSkew] 取；投影法测不出的空白页用模型的；没装、模型不可用
// 用投影法；一个 Detector 上先纠斜再去黑边只跑一次模型。
func TestDetectDeskewWithModels(t *testing.T) {
	defer SetModels(nil, nil)
	page := fillRaster(900, 1250, 3, 245)
	textPage(page, 0, 0, 900, 1250, 7)
	skewed := deskew(page, -3) // 投影法测出 3.0
	blank := plain(900, 1250, 240)
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	for _, tc := range []struct {
		name   string
		model  *fakeModels
		img    *Raster
		want   float64
		wantOK bool
		logged bool
	}{
		{"没装模型", nil, skewed, 3, true, false},
		{"模型不可用", &fakeModels{}, skewed, 3, true, false},
		{"一致用投影法的", &fakeModels{boxes: lines(12, -3.2), boxesOK: true}, skewed, 3, true, false},
		{"不一致、模型有把握", &fakeModels{boxes: lines(12, 1), boxesOK: true}, skewed, -1, true, true},
		{"不一致、模型没把握", &fakeModels{boxes: lines(2, 1), boxesOK: true}, skewed, 3, true, true},
		{"投影法测不出", &fakeModels{boxes: lines(6, -2), boxesOK: true}, blank, 2, true, false},
		{"都测不出", &fakeModels{boxesOK: true}, blank, 0, false, false},
	} {
		logs.Reset()
		if tc.model == nil {
			SetModels(nil, nil)
		} else {
			SetModels(tc.model, log)
		}
		pv := &Preview{Img: tc.img}
		pv.Info.Width, pv.Info.Height = tc.img.W, tc.img.H
		det := pv.Detector()
		got, ok := det.DetectDeskew(0)
		if ok != tc.wantOK || (ok && math.Abs(got-tc.want) > 0.05) {
			t.Errorf("%s：测出 %.1f（%v），应为 %.1f（%v）", tc.name, got, ok, tc.want, tc.wantOK)
		}
		if has := strings.Contains(logs.String(), "文字框和投影法测得不一样"); has != tc.logged {
			t.Errorf("%s：日志 %q", tc.name, logs.String())
		}
		det.DetectCrop(0, got, nil)
		if tc.model != nil && tc.model.textCalls != 1 {
			t.Errorf("%s：模型跑了 %d 次", tc.name, tc.model.textCalls)
		}
	}
}

// 自动去黑边接上文字检测（M18-2，假模型）：框切进文字框（超过它短边的一半）时往外推到包住它；只碰到文字框四周的一圈不推；
// 没装、模型不可用照旧。纠斜之后的图上的框由没纠斜的图上的转过去。
func TestDetectCropWithModels(t *testing.T) {
	defer SetModels(nil, nil)
	canvas := fillRaster(960, 1290, 3, 20)
	textPage(canvas, 60, 40, 900, 1250, 11)
	pv := &Preview{Img: canvas}
	pv.Info.Width, pv.Info.Height = canvas.W, canvas.H
	SetModels(nil, nil)
	old := pv.Detector().DetectCrop(0, 0, nil)
	if old == nil || old.X < 60 || old.X > 72 {
		t.Fatalf("没有模型时的框 %+v", old)
	}
	deep := lineBox(210, 500, 380, 30, 0)                      // x 20–400：切进去 40 多
	shallow := lineBox(float64(old.X)-10+190, 600, 380, 30, 0) // 只伸出去 10（< 15）
	for _, tc := range []struct {
		name  string
		model *fakeModels
		x     int
	}{
		{"模型不可用", &fakeModels{}, old.X},
		{"切进文字框", &fakeModels{boxes: []TextBox{deep, shallow}, boxesOK: true}, 20},
		{"只碰到四周的一圈", &fakeModels{boxes: []TextBox{shallow}, boxesOK: true}, old.X},
	} {
		SetModels(tc.model, nil)
		c := pv.Detector().DetectCrop(0, 0, nil)
		if c == nil || c.X != tc.x || c.Y != old.Y || c.X+c.W != old.X+old.W || c.Y+c.H != old.Y+old.H {
			t.Errorf("%s：框 %+v，左边应为 %d（其余同 %+v）", tc.name, c, tc.x, *old)
		}
	}
	// 绕画布中心转：顺时针 90° 把中心右边的点转到中心下边。
	b := rotateBoxes([]TextBox{{Pts: [4][2]float64{{580, 645}, {580, 645}, {580, 645}, {580, 645}}}}, 90, 960, 1290)[0]
	if p := b.Pts[0]; math.Abs(p[0]-480) > 1e-9 || math.Abs(p[1]-745) > 1e-9 {
		t.Errorf("转过去的点 %v，应为 (480, 745)", p)
	}
}
