package imageedit

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

type fakeModels struct {
	rot   int
	conf  float64
	ok    bool
	calls int
	// 文字检测：TextBoxes 给的框和 ok，调了几次。
	boxes     []raster.TextBox
	boxesOK   bool
	textCalls int
	// unavailable 不为空时 Available 说用不了。
	unavailable string
}

func (f *fakeModels) Available() (bool, string) { return f.unavailable == "", f.unavailable }

func (f *fakeModels) Orient(*raster.Raster) (int, float64, bool) {
	f.calls++
	return f.rot, f.conf, f.ok
}

func (f *fakeModels) TextBoxes(*raster.Raster) ([]raster.TextBox, bool) {
	f.textCalls++
	return f.boxes, f.boxesOK
}

// fakeEnv 是装着假模型的运行环境（f 为 nil 时没有模型）。
func fakeEnv(f *fakeModels, log *slog.Logger) *Env {
	if f == nil {
		return testEnv(nil, log)
	}
	return testEnv(f, log)
}

// 自动摆正：方向模型把握够用模型的（和规则法不一样时记日志），把握不够、出错、没装用规则法；规则法测不出时模型
// 有把握也能测出。
func TestDetectOrientWithModels(t *testing.T) {
	page := raster.Rotate(testkit.DocPage(false, 1), 90) // 规则法测出 270
	blank := testkit.Plain(620, 860, 240)                // 规则法测不出
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	for _, tc := range []struct {
		name   string
		model  *fakeModels
		img    *raster.Raster
		want   int
		wantOK bool
		logged bool
	}{
		{"没装模型", nil, page, 270, true, false},
		{"模型和规则法一样", &fakeModels{rot: 270, conf: 0.92, ok: true}, page, 270, true, false},
		{"不一样用模型的", &fakeModels{rot: 90, conf: 0.92, ok: true}, page, 90, true, true},
		{"把握不够用规则法", &fakeModels{rot: 90, conf: 0.6, ok: true}, page, 270, true, false},
		{"模型不可用用规则法", &fakeModels{ok: false}, page, 270, true, false},
		{"规则法测不出、模型有把握", &fakeModels{rot: 180, conf: 0.9, ok: true}, blank, 180, true, false},
		{"都测不出", &fakeModels{rot: 180, conf: 0.3, ok: true}, blank, 0, false, false},
	} {
		logs.Reset()
		got, ok := (&Preview{env: fakeEnv(tc.model, log), Img: tc.img}).Detector().DetectOrient()
		if ok != tc.wantOK || (ok && got != tc.want) {
			t.Errorf("%s：测出 %d（%v），应为 %d（%v）", tc.name, got, ok, tc.want, tc.wantOK)
		}
		if tc.model != nil && tc.model.calls != 1 {
			t.Errorf("%s：模型调了 %d 次", tc.name, tc.model.calls)
		}
		if has := strings.Contains(logs.String(), "模型和规则法测得不一样"); has != tc.logged {
			t.Errorf("%s：日志 %q", tc.name, logs.String())
		}
	}
}
