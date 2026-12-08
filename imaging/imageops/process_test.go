package imageops_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"doclite/imaging/cover"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// procModels 是假的修图模型（处理用）：方向测不出；文字检测给一个横贯上半页的框（textOK 为 false 时"没有跑出结果"）；
// unavailable 不为空时用不了。
type procModels struct {
	unavailable string
	textOK      bool
}

func (m *procModels) Available() (bool, string) { return m.unavailable == "", m.unavailable }

func (m *procModels) Orient(*raster.Raster) (int, float64, bool) { return 0, 0, false }

func (m *procModels) TextBoxes(img *raster.Raster) ([]raster.TextBox, bool) {
	if !m.textOK {
		return nil, false
	}
	x0, x1, y0, y1 := float64(img.W)*0.1, float64(img.W)*0.9, float64(img.H)*0.25, float64(img.H)*0.35
	return []raster.TextBox{{Pts: [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, Score: 0.9}}, true
}

// procPage 写一张 w×h 的彩色页（PNG）：发黄的纸、上半页几行灰字（淡的、深的）、右下一个红章。
func procPage(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			col := color.RGBA{236, 228, 205, 255}
			switch {
			case y > h/4 && y < h*35/100 && (y/6)%3 == 0 && x > w/10 && x < w*9/10:
				col = color.RGBA{150, 148, 140, 255} // 淡字
				if x < w/2 {
					col = color.RGBA{30, 30, 32, 255}
				}
			case (x-w*7/10)*(x-w*7/10)+(y-h*8/10)*(y-h*8/10) <= (w/10)*(w/10):
				col = color.RGBA{205, 50, 50, 255} // 红章
			}
			img.SetRGBA(x, y, col)
		}
	}
	path := filepath.Join(t.TempDir(), "page.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func procEnv(m imageedit.Models, seals imageedit.LayoutDetector, limit int64) *imageedit.Env {
	return imageedit.NewEnv(imageedit.EnvConfig{Models: m, Layout: seals, Memory: membudget.New(limit), MaxPixels: imagehdr.DefaultMaxPixels})
}

// direct 是"客户端的做法"：imageops.Prelim → Generate，Prepare 里 imageops.Compose（带【手动】的都做）；返回生成的图和合成的结果。
func direct(t *testing.T, env *imageedit.Env, path string, cur imageedit.Settings, ops []imageops.Op) (*imageedit.Product, []imageops.Result) {
	t.Helper()
	var results []imageops.Result
	p, err := env.Generate(context.Background(), path, imageops.Prelim(cur, ops), imageedit.GenerateOptions{
		Prepare: func(pv *imageedit.Preview) (imageedit.Settings, error) {
			st, res, err := imageops.Compose(cur, ops, true, pv.Info.Width, pv.Info.Height, pv.Info.ColorMode, pv.Detector())
			results = res
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, results
}

func run(t *testing.T, env *imageedit.Env, path string, cur imageedit.Settings, ops []imageops.Op) *imageops.Processed {
	t.Helper()
	j, err := imageops.NewJob(env, path, cur, ops)
	if err != nil {
		t.Fatal(err)
	}
	p, err := j.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func resultsJSON(r []imageops.Result) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// 按操作列表生成：结果和"客户端的做法"（imageops.Prelim → Generate，Prepare 里 imageops.Compose）逐字节一样，参数、每步的结果也一样
// （binarize 的 value 是阈值）；Need 就是 Generate 占预算的数（预算正好够能做，少一个字节 too_large）；合成后的参数原样
// 当起点、操作为空再生成，出同一张图。
func TestProcess(t *testing.T) {
	path := procPage(t, 600, 800)
	seals := &testkit.RedSeals{}
	models := &procModels{textOK: true}
	env := procEnv(models, seals, 1<<30)
	for _, ops := range []string{
		`[{"type":"rotate","by":90},{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"},` +
			`{"type":"whiten","level":"small"},{"type":"crop","x":10,"y":20,"w":700,"h":500,"mode":"cut"},` +
			`{"type":"erase","boxes":[{"x":5,"y":5,"w":20,"h":20}]},{"type":"deskew_by","angle":1.5}]`,
		`[{"type":"orient"},{"type":"deskew"},{"type":"crop_auto","mode":"fill"},{"type":"holes"},{"type":"despeckle","level":"large"},` +
			`{"type":"binarize","threshold":0}]`,
		`[]`,
	} {
		list := mustParse(t, ops)
		want, wantRes := direct(t, env, path, imageedit.Settings{}, list)
		got := run(t, env, path, imageedit.Settings{}, list)
		for i, op := range list {
			if op.Type == imageops.TypeBinarize {
				v := float64(want.Threshold)
				wantRes[i].Value = &v
			}
		}
		if !bytes.Equal(got.Data, want.Data) || !reflect.DeepEqual(got.Settings, want.Settings) ||
			resultsJSON(got.Results) != resultsJSON(wantRes) {
			t.Errorf("%s：和客户端的做法不一样：%+v %s，应为 %+v %s", ops, got.Settings, resultsJSON(got.Results), want.Settings,
				resultsJSON(wantRes))
		}
		if strings.Contains(ops, "seal") && (len(got.Settings.Seals) == 0 || got.Settings.TextEnhance == nil || got.Settings.Seal == nil ||
			strings.Contains(resultsJSON(got.Results), "nothing")) {
			t.Errorf("印章增强、文字增强应当都做了、写了章框：%+v %s", got.Settings, resultsJSON(got.Results))
		}
		if strings.Contains(ops, "binarize") && (got.Results[5].Value == nil || *got.Results[5].Value == 0) {
			t.Errorf("binarize 的 value：%s", resultsJSON(got.Results))
		}
		// 合成后的参数原样当起点、操作为空：同一张图。
		again := run(t, env, path, got.Settings, nil)
		if !bytes.Equal(again.Data, got.Data) || !reflect.DeepEqual(again.Settings, got.Settings) || len(again.Results) != 0 {
			t.Errorf("%s：按返回的参数重新生成不一样：%+v", ops, again.Settings)
		}
	}
	if seals.Got == [2]int{} {
		t.Error("印章检测器没有被调用")
	}

	// Need 就是 Generate 占的数。
	list := mustParse(t, `[{"type":"text_enhance","level":"medium"},{"type":"deskew"}]`)
	j, err := imageops.NewJob(env, path, imageedit.Settings{}, list)
	if err != nil {
		t.Fatal(err)
	}
	if j.Info().Width != 600 || j.Info().Height != 800 {
		t.Errorf("Info：%+v", j.Info())
	}
	exact, err := imageops.NewJob(procEnv(models, seals, j.Memory()), path, imageedit.Settings{}, list)
	if err != nil {
		t.Fatal(err)
	}
	// 顺带出封面：从生成的图做，尺寸按生成的图；不另占预算。
	exact.WithCover()
	if p, err := exact.Run(context.Background()); err != nil {
		t.Errorf("预算正好是 Need：%v", err)
	} else if info, herr := imagehdr.Parse(bytes.NewReader(p.Cover), int64(len(p.Cover)), 0); herr != nil || p.CoverErr != nil ||
		info.Format != imagehdr.JPEG || [2]int{info.Width, info.Height} != coverSize(p.Width, p.Height) {
		t.Errorf("封面：%+v %v %v", info, herr, p.CoverErr)
	}
	short, _ := imageops.NewJob(procEnv(models, seals, j.Memory()-1), path, imageedit.Settings{}, list)
	var ie *imageedit.Error
	if _, err := short.Run(context.Background()); !errors.As(err, &ie) || ie.Code != imageedit.CodeTooLarge || ie.Need != j.Memory() {
		t.Errorf("预算比 Need 少一个字节：%v", err)
	}
}

// 模型用不了：文字增强记 unavailable（原因同生成时的 model_unavailable）、不写进参数、不为它找印章，整张照常出图，和
// 没有这一步时一样；模型说能用、生成时才出错的，去掉它重做一次；起点参数里本来就有文字增强时报 model_unavailable；1 位黑白的
// 原图照旧是 not_applicable；印章检测器测不了时印章增强 unavailable。
func TestProcessModelUnavailable(t *testing.T) {
	path := procPage(t, 600, 800)
	ops := mustParse(t, `[{"type":"text_enhance","level":"medium"},{"type":"whiten","level":"small"},{"type":"seal","level":"small"}]`)
	without := mustParse(t, `[{"type":"whiten","level":"small"},{"type":"seal","level":"small"}]`)
	for _, tc := range []struct {
		name   string
		models imageedit.Models
		reason string
	}{
		{"没装模型", nil, "没有文字检测模型，不能做文字增强"},
		{"加载不了", &procModels{unavailable: "推理库加载不了"}, "文字检测模型用不了：推理库加载不了，不能做文字增强"},
		{"生成时出错", &procModels{}, "文字检测模型没有跑出结果，不能做文字增强"},
	} {
		seals := &testkit.RedSeals{}
		env := procEnv(tc.models, seals, 1<<30)
		got := run(t, env, path, imageedit.Settings{}, ops)
		want, wantRes := direct(t, procEnv(tc.models, &testkit.RedSeals{}, 1<<30), path, imageedit.Settings{}, without)
		if r := got.Results[0]; r.Status != imageops.StatusUnavailable || r.Reason != tc.reason || r.Value != nil {
			t.Errorf("%s：文字增强 %+v", tc.name, r)
		}
		if !bytes.Equal(got.Data, want.Data) || !reflect.DeepEqual(got.Settings, want.Settings) ||
			resultsJSON(got.Results[1:]) != resultsJSON(wantRes) || got.Settings.TextEnhance != nil {
			t.Errorf("%s：应和没有文字增强时一样：%+v %s", tc.name, got.Settings, resultsJSON(got.Results))
		}
	}
	// 只有文字增强、模型用不了：不为它找印章、不写 seals。
	seals := &testkit.RedSeals{}
	got := run(t, procEnv(nil, seals, 1<<30), path, imageedit.Settings{}, mustParse(t, `[{"type":"text_enhance","level":"small"}]`))
	if seals.Got != [2]int{} || got.Settings.Seals != nil || got.Results[0].Status != imageops.StatusUnavailable {
		t.Errorf("只有文字增强：找了印章 %v，参数 %+v", seals.Got, got.Settings)
	}
	// 起点里有文字增强：生不成图。模型用不了（没装、加载不了）的 imageops.NewJob 就报（不占内存、不解码）；生成时才出错的 Run 报。
	var ie *imageedit.Error
	for _, m := range []imageedit.Models{nil, &procModels{unavailable: "推理库加载不了"}} {
		if _, err := imageops.NewJob(procEnv(m, nil, 1<<30), path, imageedit.Settings{TextEnhance: testkit.Ptr("small")}, ops); !errors.As(err, &ie) ||
			ie.Code != imageedit.CodeModelUnavailable || !strings.Contains(ie.Msg, "不能做文字增强") {
			t.Errorf("起点里有文字增强、模型 %v：%v", m, err)
		}
	}
	j, err := imageops.NewJob(procEnv(&procModels{}, nil, 1<<30), path, imageedit.Settings{TextEnhance: testkit.Ptr("small")}, ops)
	if err != nil {
		t.Fatal(err)
	}
	need := j.Memory()
	if _, err := j.Run(context.Background()); !errors.As(err, &ie) || ie.Code != imageedit.CodeModelUnavailable {
		t.Errorf("起点里有文字增强、生成时出错：%v", err)
	}
	// 重做之后 Need 不变（生成时才出错的、ops 里的文字增强）。
	j, _ = imageops.NewJob(procEnv(&procModels{}, nil, 1<<30), path, imageedit.Settings{}, ops)
	if need = j.Memory(); need == 0 {
		t.Fatal("Need 是 0")
	}
	if p, err := j.Run(context.Background()); err != nil || p.Results[0].Status != imageops.StatusUnavailable || j.Memory() != need {
		t.Errorf("重做：%v，Need %d → %d", err, need, j.Memory())
	}
	// 1 位黑白：not_applicable（不是 unavailable）。
	bw := run(t, procEnv(nil, nil, 1<<30), filepath.Join("..", "testdata", "samples", "bmp-1bit.bmp"), imageedit.Settings{}, ops)
	if bw.Results[0].Status != imageops.StatusNotApplicable || bw.Results[1].Status != imageops.StatusNotApplicable || bw.Output.Format != imagehdr.TIFF ||
		!bw.Output.Bilevel {
		t.Errorf("1 位黑白：%s %+v", resultsJSON(bw.Results), bw.Output)
	}
	// 印章检测器测不了。
	down := run(t, procEnv(nil, downSeals{}, 1<<30), path, imageedit.Settings{}, without)
	if r := down.Results[1]; r.Status != imageops.StatusUnavailable || r.Reason != "没有版面模型" || down.Settings.Seal != nil {
		t.Errorf("印章检测测不了：%s %+v", resultsJSON(down.Results), down.Settings)
	}
	// 合成出错时说的是原来的第几个操作（跳过的文字增强也算）。
	j, _ = imageops.NewJob(procEnv(nil, nil, 1<<30), path, imageedit.Settings{},
		mustParse(t, `[{"type":"text_enhance","level":"small"},{"type":"crop","x":0,"y":0,"w":601,"h":10,"mode":"cut"}]`))
	var oe *imageops.Error
	if _, err := j.Run(context.Background()); !errors.As(err, &oe) || !strings.Contains(oe.Msg, "第 2 个操作") {
		t.Errorf("手画的框出了图：%v", err)
	}
	// ctx 结束：canceled。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	j, _ = imageops.NewJob(procEnv(nil, nil, 1<<30), path, imageedit.Settings{}, without)
	if _, err := j.Run(ctx); !errors.As(err, &ie) || ie.Code != imageedit.CodeCanceled {
		t.Errorf("取消了：%v", err)
	}
}

// downSeals 是测不了的版面检测器。
type downSeals struct{}

func (downSeals) DetectLayout(*raster.Raster, raster.LayoutWant) raster.LayoutFound {
	down := raster.FoundSet{Reason: "没有版面模型"}
	return raster.LayoutFound{Seals: down, Photos: down}
}

// countLayout 是数调用次数的版面检测器：章框是给它的图上偏红的像素的外接框，照片框是左上角一块（都只是为了有结果）。
type countLayout struct{ calls atomic.Int32 }

func (c *countLayout) DetectLayout(img *raster.Raster, want raster.LayoutWant) raster.LayoutFound {
	c.calls.Add(1)
	out := raster.LayoutFound{Seals: raster.FoundSet{OK: want.Seals}, Photos: raster.FoundSet{OK: want.Photos}}
	if want.Photos {
		out.Photos.Boxes = []raster.FoundBox{{X: 5, Y: 5, W: float64(img.W) / 5, H: float64(img.H) / 5, Score: 0.9}}
	}
	if want.Seals {
		out.Seals.Boxes = []raster.FoundBox{{X: float64(img.W) * 0.6, Y: float64(img.H) * 0.7, W: float64(img.W) / 5, H: float64(img.H) / 5, Score: 0.8}}
	}
	return out
}

// 先在缩小图上把检测做完（服务端处理接口等版面模型时不占着整张的预约）：PreDetect 之后 Run 不再问版面检测器，生成的图、
// 参数、结果和直接 Run 的逐字节一样；开了二值化的彩色原图按灰度读缩小图（和生成时一样）。NeedsLayout 只在可能要找章、照片时说要。
func TestJobPreDetect(t *testing.T) {
	path := procPage(t, 600, 800)
	for _, raw := range []string{
		`[{"type":"seal","level":"medium"},{"type":"whiten","level":"medium"},{"type":"deskew"},{"type":"spine"},{"type":"text_enhance","level":"small"}]`,
		`[{"type":"whiten","level":"small"},{"type":"binarize","threshold":0}]`,
	} {
		ops := mustParse(t, raw)
		lay := &countLayout{}
		env := procEnv(&procModels{textOK: true}, lay, 1<<30)
		want := run(t, env, path, imageedit.Settings{}, ops)
		j, err := imageops.NewJob(env, path, imageedit.Settings{}, ops)
		if err != nil || !j.NeedsLayout() {
			t.Fatalf("%s：%v %v", raw, err, j.NeedsLayout())
		}
		pv, err := env.LoadWorkPreview(context.Background(), path, j.Initial())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw, "binarize") != (pv.Img.Ch == 1) {
			t.Errorf("%s：缩小图 %d 个通道", raw, pv.Img.Ch)
		}
		j.PreDetect(pv)
		before := lay.calls.Load()
		got, err := j.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if lay.calls.Load() != before || before == 0 {
			t.Errorf("%s：PreDetect 问了 %d 次，Run 又问了 %d 次", raw, before, lay.calls.Load()-before)
		}
		if !bytes.Equal(got.Data, want.Data) || !reflect.DeepEqual(got.Settings, want.Settings) || !reflect.DeepEqual(got.Results, want.Results) {
			t.Errorf("%s：和直接 Run 的不一样：%+v / %+v", raw, got.Settings, want.Settings)
		}
	}
	for _, tc := range []struct {
		ops  string
		cur  imageedit.Settings
		want bool
	}{
		{`[{"type":"sharpen","level":"small"}]`, imageedit.Settings{}, false},
		{`[{"type":"whiten","level":"small"}]`, imageedit.Settings{Photos: []imageedit.PhotoBox{}}, false},
		{`[{"type":"seal","level":"small"}]`, imageedit.Settings{Seals: []imageedit.SealBox{}}, false},
		{`[{"type":"text_enhance","level":"small"}]`, imageedit.Settings{}, true},
		{`[{"type":"binarize","threshold":0}]`, imageedit.Settings{}, true},
		{`[{"type":"binarize","threshold":0}]`, imageedit.Settings{Photos: []imageedit.PhotoBox{}}, false},
	} {
		j, err := imageops.NewJob(procEnv(&procModels{textOK: true}, &countLayout{}, 1<<30), path, tc.cur, mustParse(t, tc.ops))
		if err != nil || j.NeedsLayout() != tc.want {
			t.Errorf("%s：NeedsLayout %v，应为 %v（%v）", tc.ops, j.NeedsLayout(), tc.want, err)
		}
	}
}

func coverSize(w, h int) [2]int {
	cw, ch := cover.Size(w, h)
	return [2]int{cw, ch}
}

// mustParse 是 imageops.Parse 过的操作列表（不对时测试失败）。
func mustParse(t *testing.T, s string) []imageops.Op {
	t.Helper()
	ops, err := imageops.Parse(json.RawMessage(s))
	if err != nil {
		t.Fatalf("Parse(%s)：%v", s, err)
	}
	return ops
}
