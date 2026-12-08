package imageedit

import (
	"bytes"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// lineBox 是中心 (cx, cy)、长 l、高 h、长边方向 deg（度，y 向下，正数往右下斜）的文字框。
func lineBox(cx, cy, l, h, deg float64) raster.TextBox {
	rad := deg * math.Pi / 180
	ux, uy := math.Cos(rad)*l/2, math.Sin(rad)*l/2
	vx, vy := -math.Sin(rad)*h/2, math.Cos(rad)*h/2
	return raster.TextBox{Pts: [4][2]float64{
		{cx - ux - vx, cy - uy - vy}, {cx + ux - vx, cy + uy - vy}, {cx + ux + vx, cy + uy + vy}, {cx - ux + vx, cy - uy + vy},
	}, Score: 0.9}
}

// lines 是 n 行方向 deg 的文字框（竖排时 deg 接近 ±90）。
func lines(n int, deg float64) []raster.TextBox {
	var out []raster.TextBox
	for i := range n {
		out = append(out, lineBox(450, 150+float64(i)*45, 600, 30, deg))
	}
	return out
}

// table 是表格里的短框：5 列 × 8 行（框是正的，同模型对短字给的），中心排在歪 deg 的格子上。
func table(deg float64) []raster.TextBox {
	var out []raster.TextBox
	rad := deg * math.Pi / 180
	for r := range 8 {
		for c := range 5 {
			x, y := float64(c)*150-300, float64(r)*50-200
			out = append(out, lineBox(450+x*math.Cos(rad)-y*math.Sin(rad), 600+x*math.Sin(rad)+y*math.Cos(rad), 30, 24, 0))
		}
	}
	return out
}

// withScore 把框的分数都换成 score。
func withScore(boxes []raster.TextBox, score float64) []raster.TextBox {
	out := slices.Clone(boxes)
	for i := range out {
		out[i].Score = score
	}
	return out
}

// 从文字框测倾斜：横排的行、竖排的列、表格里的短框（连线）都测得出；只有一行、方向乱的测不出。只有文字行的结果
// 才可能有把握，连线的没有；分数不到 0.7 的短框不参与连线，文字行不看这个门槛。
func TestTextSkew(t *testing.T) {
	scattered := []raster.TextBox{}
	for i, d := range []float64{-8, -3, 0, 4, 9, 12} {
		scattered = append(scattered, lineBox(450, 150+float64(i)*45, 600, 30, d))
	}
	for _, tc := range []struct {
		name              string
		boxes             []raster.TextBox
		angle             float64
		ok, strong, lines bool
	}{
		{"横排往右上斜 2°", lines(10, -2), 2, true, true, true},
		{"竖排", lines(8, 88.5), 1.5, true, true, true},
		{"表格", table(1), -1, true, false, false},
		{"两行", lines(2, 1.2), -1.2, true, false, true},
		{"一行", lines(1, 1), 0, false, false, false},
		{"方向乱", scattered, 0, false, false, false},
		{"没有字", nil, 0, false, false, false},
		{"表格、分数 0.7", withScore(table(1), 0.7), -1, true, false, false},
		{"表格、分数 0.69（误找的小块）", withScore(table(1), 0.69), 0, false, false, false},
		{"文字行分数低照旧", withScore(lines(10, -2), 0.45), 2, true, true, true},
	} {
		got := textSkew(tc.boxes)
		if got.OK != tc.ok || got.Strong != tc.strong || (tc.ok && (got.FromLines != tc.lines || math.Abs(got.Angle-tc.angle) > 0.05)) {
			t.Errorf("%s：%+v，应为 %.1f（%v、%v、%v）", tc.name, got, tc.angle, tc.ok, tc.strong, tc.lines)
		}
	}
}

// 纠斜的判定：文字框测不出用投影法的，投影法测不出用文字框的；一致用投影法的；不一致时文字框有把握才用它的；
// 没把握的文字行（至少 3 行）差 2° 以上时测不出，连线的不否决。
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
		{"一致", 1.3, true, textSkewResult{Angle: 1.7, N: 9, OK: true, Strong: true, FromLines: true}, 1.3, true, false},
		{"不一致、文字框有把握", 1.3, true, textSkewResult{Angle: -0.2, N: 9, OK: true, Strong: true, FromLines: true}, -0.2, true, true},
		{"不一致、文字框没把握", 1.3, true, textSkewResult{Angle: -0.2, N: 2, OK: true, FromLines: true}, 1.3, true, true},
		{"差 2° 以上、文字行没把握", 4, true, textSkewResult{Angle: 0, N: 13, OK: true, FromLines: true}, 0, false, true},
		{"差 2° 以上、只有连线", 4, true, textSkewResult{Angle: 0, N: 13, OK: true}, 4, true, true},
	} {
		a, ok, mix := chooseSkew(tc.angle, tc.ok, tc.ts)
		if a != tc.want || ok != tc.wantOK || mix != tc.mix {
			t.Errorf("%s：%.1f %v %v，应为 %.1f %v %v", tc.name, a, ok, mix, tc.want, tc.wantOK, tc.mix)
		}
	}
}

// 文字框的来源：连线的结果只在投影法测不出时用，测得出时不盖过它（只有两三行短横条的页上，模型在框线、
// 噪点上找到几个低分的小块，连线一致地斜 12°）；低分的小块不参与连线；文字行有把握时照旧盖过投影法。
func TestChooseSkewSources(t *testing.T) {
	// 4 个小块排在斜 12° 的一条线上。
	var blobs []raster.TextBox
	for i := range 4 {
		blobs = append(blobs, lineBox(300+float64(i)*120, 400+float64(i)*120*math.Tan(12*math.Pi/180), 30, 26, 0))
	}
	for _, tc := range []struct {
		name   string
		angle  float64
		ok     bool
		boxes  []raster.TextBox
		want   float64
		wantOK bool
	}{
		{"连线、投影法测得出", 1.3, true, table(1), 1.3, true},
		{"连线、投影法测不出", 0, false, table(1), -1, true},
		{"连线斜 12°、投影法测得出", 2, true, withScore(blobs, 0.8), 2, true},
		{"低分小块、投影法测得出", 2, true, withScore(blobs, 0.5), 2, true},
		{"低分小块、投影法测不出", 0, false, withScore(blobs, 0.5), 0, false},
		{"文字行有把握", -0.5, true, lines(10, -2), 2, true},
	} {
		a, ok, _ := chooseSkew(tc.angle, tc.ok, textSkew(tc.boxes))
		if ok != tc.wantOK || (ok && math.Abs(a-tc.want) > 0.05) {
			t.Errorf("%s：%.1f %v，应为 %.1f %v", tc.name, a, ok, tc.want, tc.wantOK)
		}
	}
}

// 自动纠斜接上文字检测（假模型）：模型和投影法按 [chooseSkew] 取；投影法测不出的空白页用模型的；没装、模型不可用
// 用投影法；一个 AutoDetector 上先纠斜再去黑边只跑一次模型。
func TestDetectDeskewWithModels(t *testing.T) {
	page := testkit.Plain(900, 1250, 245, 245, 245)
	testkit.TextPage(page, 0, 0, 900, 1250, 7)
	skewed := deskew(page, -3) // 投影法测出 3.0
	blank := testkit.Plain(900, 1250, 240)
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	for _, tc := range []struct {
		name   string
		model  *fakeModels
		img    *raster.Raster
		want   float64
		wantOK bool
		logged bool
	}{
		{"没装模型", nil, skewed, 3, true, false},
		{"模型不可用", &fakeModels{}, skewed, 3, true, false},
		{"一致用投影法的", &fakeModels{boxes: lines(12, -3.2), boxesOK: true}, skewed, 3, true, false},
		{"不一致、模型有把握", &fakeModels{boxes: lines(12, 1), boxesOK: true}, skewed, -1, true, true},
		{"不一致、模型没把握", &fakeModels{boxes: lines(2, 1), boxesOK: true}, skewed, 3, true, true},
		{"不一致、只有连线", &fakeModels{boxes: table(1), boxesOK: true}, skewed, 3, true, true},
		{"投影法测不出", &fakeModels{boxes: lines(6, -2), boxesOK: true}, blank, 2, true, false},
		{"都测不出", &fakeModels{boxesOK: true}, blank, 0, false, false},
	} {
		logs.Reset()
		pv := &Preview{env: fakeEnv(tc.model, log), Img: tc.img}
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

// 自动去黑边接上文字检测（假模型）：框切进文字框（超过它短边的一半）时往外推到包住它；只碰到文字框四周的一圈不推；
// 没装、模型不可用照旧。纠斜之后的图上的框由没纠斜的图上的转过去。
func TestDetectCropWithModels(t *testing.T) {
	canvas := testkit.Plain(960, 1290, 20, 20, 20)
	testkit.TextPage(canvas, 60, 40, 900, 1250, 11)
	pv := &Preview{env: plainEnv, Img: canvas}
	pv.Info.Width, pv.Info.Height = canvas.W, canvas.H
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
		{"切进文字框", &fakeModels{boxes: []raster.TextBox{deep, shallow}, boxesOK: true}, 20},
		{"只碰到四周的一圈", &fakeModels{boxes: []raster.TextBox{shallow}, boxesOK: true}, old.X},
	} {
		pv.env = fakeEnv(tc.model, nil)
		c := pv.Detector().DetectCrop(0, 0, nil)
		if c == nil || c.X != tc.x || c.Y != old.Y || c.X+c.W != old.X+old.W || c.Y+c.H != old.Y+old.H {
			t.Errorf("%s：框 %+v，左边应为 %d（其余同 %+v）", tc.name, c, tc.x, *old)
		}
	}
	// 绕画布中心转：顺时针 90° 把中心右边的点转到中心下边。
	b := rotateBoxes([]raster.TextBox{{Pts: [4][2]float64{{580, 645}, {580, 645}, {580, 645}, {580, 645}}}}, 90, 960, 1290)[0]
	if p := b.Pts[0]; math.Abs(p[0]-480) > 1e-9 || math.Abs(p[1]-745) > 1e-9 {
		t.Errorf("转过去的点 %v，应为 (480, 745)", p)
	}
}
