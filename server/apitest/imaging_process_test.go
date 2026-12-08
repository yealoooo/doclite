package apitest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
	"doclite/imaging/membudget"
	"doclite/server/internal/app"
	"doclite/server/internal/imaging"
)

// 处理接口 POST imaging/process（requirements 5.14、第 8 节；M19-5）：settings（可选）、ops、image → multipart/mixed 两段（JSON、图）。
//
// 结果和在测试里直接用 imaging 生成的（客户端的做法：Prelim → Generate，Prepare 里 Compose，带【手动】的都做）逐字节一样，
// 用的是 server 自己的引擎环境（env.App.Imaging.Env()：同一组修图模型、同一个印章检测器）。默认跑法用假的印章检测器
// （imaging.Options.Layout），要版面模型的 TestImagingProcessSeals 从 LAYOUT_MODEL_PATH 找模型，没有就跳过。

// processed 是处理接口的响应：JSON 段（edit_ops、results 留原文，方便逐字节比）和图。
type processed struct {
	EditOps json.RawMessage `json:"edit_ops"`
	Results json.RawMessage `json:"results"`
	Output  struct {
		MIME   string `json:"mime"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"output"`
	Image     []byte
	ImageType string
}

// opResult 是 results 里的一项。
type opResult struct {
	Status string   `json:"status"`
	Value  *float64 `json:"value"`
	Reason string   `json:"reason"`
}

func (p processed) results(t *testing.T) []opResult {
	t.Helper()
	var r []opResult
	if err := json.Unmarshal(p.Results, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// settings 是 edit_ops.settings 的原文（engine 总是现在的）。
func (p processed) settings(t *testing.T) string {
	t.Helper()
	var eo struct {
		Engine   string          `json:"engine"`
		Settings json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(p.EditOps, &eo); err != nil || eo.Engine != imageedit.Engine {
		t.Fatalf("edit_ops：%s", p.EditOps)
	}
	return string(eo.Settings)
}

// processReq 发处理请求：settings 为空时不带这个字段。
func processReq(c *Client, settings, ops string, img []byte) *Response {
	c.t.Helper()
	var parts []part
	if settings != "" {
		parts = append(parts, textPart("settings", settings))
	}
	return processParts(c, append(parts, textPart("ops", ops), filePart("image", img))...)
}

func processParts(c *Client, parts ...part) *Response {
	c.t.Helper()
	body, ct := multipartBody(c.t, parts...)
	return c.PostRaw("/api/imaging/process", ct, body)
}

// decodeProcessed 用 mime/multipart 拆 200 的响应：正好两段，先 JSON 后图。
func decodeProcessed(t *testing.T, res *Response) processed {
	t.Helper()
	res.Expect(http.StatusOK)
	mt, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" || params["boundary"] == "" {
		t.Fatalf("Content-Type：%q", res.Header.Get("Content-Type"))
	}
	mr := multipart.NewReader(bytes.NewReader(res.Body), params["boundary"])
	var out processed
	p, err := mr.NextPart()
	if err != nil || p.Header.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("第一段：%v %v", err, p.Header)
	}
	if err := json.NewDecoder(p).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if p, err = mr.NextPart(); err != nil {
		t.Fatalf("第二段：%v", err)
	}
	out.ImageType = p.Header.Get("Content-Type")
	if out.Image, err = io.ReadAll(p); err != nil {
		t.Fatal(err)
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("应当只有两段：%v", err)
	}
	return out
}

// directProcess 在测试里直接用 imaging 生成（客户端的做法：Prelim → Generate，Prepare 里 Compose，带【手动】的都做；binarize
// 的 value 是全尺寸上算的阈值）：返回图、edit_ops、results 的 JSON。
func directProcess(t *testing.T, env *imageedit.Env, data []byte, settings, ops string) ([]byte, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "orig")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var cur imageedit.Settings
	if settings != "" {
		var err error
		if cur, err = imageedit.ParseSettings(json.RawMessage(settings)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := imageops.Parse(json.RawMessage(ops))
	if err != nil {
		t.Fatal(err)
	}
	var results []imageops.Result
	p, err := env.Generate(context.Background(), path, imageops.Prelim(cur, list), imageedit.GenerateOptions{
		Prepare: func(pv *imageedit.Preview) (imageedit.Settings, error) {
			st, res, err := imageops.Compose(cur, list, true, pv.Info.Width, pv.Info.Height, pv.Info.ColorMode, pv.Detector())
			results = res
			return st, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, op := range list {
		if op.Type == imageops.TypeBinarize && p.Settings.Binarize != nil {
			v := float64(p.Threshold)
			results[i].Value = &v
		}
	}
	editOps, err := imageedit.EditOps(p.Settings, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	return p.Data, string(editOps), string(res)
}

// checkSame：处理接口的结果和直接用 imaging 生成的逐字节一样（图、edit_ops、results），output 和图的文件头对得上；返回的参数原样
// 当 settings、ops 传 [] 再处理，出同一张图、同样的 edit_ops，results 是 []。
func checkSame(t *testing.T, c *Client, env *imageedit.Env, name string, data []byte, settings, ops string) processed {
	t.Helper()
	got := decodeProcessed(t, processReq(c, settings, ops, data))
	img, editOps, results := directProcess(t, env, data, settings, ops)
	if !bytes.Equal(got.Image, img) || string(got.EditOps) != editOps || string(got.Results) != results {
		t.Fatalf("%s：和直接用 imaging 生成的不一样：\n接口 %s %s（%d 字节）\n直接 %s %s（%d 字节）", name, got.EditOps, got.Results,
			len(got.Image), editOps, results, len(img))
	}
	info, err := imagehdr.Parse(bytes.NewReader(got.Image), int64(len(got.Image)), 0)
	if err != nil || info.Format.MIME() != got.Output.MIME || got.ImageType != got.Output.MIME || info.Width != got.Output.Width ||
		info.Height != got.Output.Height {
		t.Errorf("%s：output %+v、图 %q，文件头 %+v %v", name, got.Output, got.ImageType, info, err)
	}
	again := decodeProcessed(t, processReq(c, got.settings(t), "[]", data))
	if !bytes.Equal(again.Image, got.Image) || string(again.EditOps) != string(got.EditOps) || string(again.Results) != "[]" {
		t.Errorf("%s：按返回的参数重新处理不一样：%s %s", name, again.EditOps, again.Results)
	}
	return got
}

// TestImagingProcess（有修图模型、假的印章检测器）：彩色、灰度、1 位黑白的几页，自动的、手动的操作（旋转、摆正、纠斜、去黑边、
// 去装订孔、去底色、去噪、印章增强、文字增强、裁剪、擦除、锐化、二值化，M22-3 起还有局部处理：settings 里的 areas、框选的操作），
// 结果和直接用 imaging 生成的逐字节一样，返回的参数能原样
// 再生成同一张图；自动的按样本上已知的结果测出来；测不出的记 nothing；格式、ICC、EXIF 同客户端保存；临时文件都删了。
func TestImagingProcess(t *testing.T) {
	t.Parallel()
	fake := &fakeLayout{found: []imageedit.FoundBox{{X: 700, Y: 1200, W: 320, H: 300, Score: 0.9}},
		photos: []imageedit.FoundBox{{X: 100, Y: 150, W: 200, H: 260, Score: 0.8}}}
	env, tmp := newImagingEnv(t, "", func(o *app.Options) {
		o.Imaging = imaging.Options{RuntimeDir: t.TempDir(), Layout: fake}
	})
	c := env.As("image")
	caps := Decode[imagingCaps](c.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if e := caps.EditModels; !*e.Available {
		if strings.Contains(e.Reason, "没有这个系统") {
			t.Skip(e.Reason)
		}
		t.Fatalf("修图模型应当能用：%+v", e)
	}
	ie := env.App.Imaging.Env()
	near := func(v *float64, want float64) bool { return v != nil && math.Abs(*v-want) <= 0.3 }

	for _, tc := range []struct {
		name, sample, settings, ops, mime string
		check                             func(r []opResult, settings string) bool
	}{
		{"彩色盖章页：清理、印章、文字增强、手画的框", "scans/scan-stamp.jpg", "",
			`[{"type":"orient"},{"type":"holes"},{"type":"whiten","level":"medium"},{"type":"despeckle","level":"small"},` +
				`{"type":"seal","level":"medium"},{"type":"text_enhance","level":"medium"},` +
				`{"type":"erase","boxes":[{"x":40,"y":40,"w":60,"h":30}]},{"type":"crop","x":20,"y":20,"w":1200,"h":1700,"mode":"fill"}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				// 已经是正的（value 0）、没有装订孔；章框是假检测器给的。
				return r[0].Status == "nothing" && near(r[0].Value, 0) && r[1].Status == "nothing" && r[4].Status == "applied" &&
					r[5].Status == "applied" && r[6].Status == "applied" && r[7].Status == "applied" &&
					strings.Contains(st, `"seals":[{"x":700,"y":1200,"w":320,"h":300}],"photos":[{"x":100,"y":150,"w":200,"h":260}]`)
			}},
		{"彩色歪页：纠斜、旋转、手拖角度、亮度", "scans/scan-skew.jpg", "",
			`[{"type":"deskew"},{"type":"rotate","by":90},{"type":"deskew_by","angle":0.5},{"type":"adjust","brightness":10,"contrast":-5}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				return r[0].Status == "applied" && near(r[0].Value, -4.7) && strings.Contains(st, `"rotate":90`)
			}},
		{"彩色黑底板：纠斜、去黑边", "scans/scan-border.jpg", `{"despeckle":"small"}`,
			`[{"type":"deskew"},{"type":"crop_auto","mode":"cut"},{"type":"grayscale"}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				return r[0].Status == "applied" && near(r[0].Value, -3.4) && r[1].Status == "applied" &&
					strings.Contains(st, `"despeckle":"small"`)
			}},
		{"彩色：装订孔、锐化", "scans/scan-holes.jpg", "",
			`[{"type":"holes"},{"type":"crop_auto","mode":"fill"},{"type":"sharpen","level":"small"}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				return r[0].Status == "applied" && strings.Contains(st, `"auto":true`)
			}},
		{"彩色横放：自动摆正", "scans/scan-sideways.jpg", "", `[{"type":"orient"},{"type":"deskew"}]`,
			"image/jpeg", func(r []opResult, _ string) bool { return r[0].Status == "applied" && near(r[0].Value, 270) }},
		{"灰度淡字黑底板：模型纠斜、去黑边、印章增强不适用", "scans/scan-faint-board.jpg", "",
			`[{"type":"deskew"},{"type":"crop_auto","mode":"cut"},{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"},` +
				`{"type":"whiten","level":"small"}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				return r[0].Status == "applied" && near(r[0].Value, -1.5) && r[1].Status == "applied" && r[2].Status == "not_applicable" &&
					r[3].Status == "applied" && !strings.Contains(st, "seals")
			}},
		{"灰度 TIFF：转、去噪、二值化（自动阈值）", "tiff-none-gray8.tif", "",
			`[{"type":"rotate","by":270},{"type":"despeckle","level":"medium"},{"type":"binarize","threshold":0}]`,
			"image/tiff", func(r []opResult, _ string) bool {
				return r[2].Status == "applied" && r[2].Value != nil && *r[2].Value > 0
			}},
		{"1 位黑白：转、擦除、裁剪，去底色和文字增强不适用", "png-1bit.png", "",
			`[{"type":"rotate","by":90},{"type":"erase","boxes":[{"x":100,"y":100,"w":200,"h":80}]},` +
				`{"type":"crop","x":50,"y":60,"w":3000,"h":2000,"mode":"cut"},{"type":"whiten","level":"small"},` +
				`{"type":"text_enhance","level":"small"},{"type":"despeckle","level":"small"}]`,
			"image/tiff", func(r []opResult, st string) bool {
				return r[3].Status == "not_applicable" && r[4].Status == "not_applicable" && r[5].Status == "applied" &&
					!strings.Contains(st, "whiten")
			}},
		{"带 ICC、EXIF 的彩色页：锐化", "scans/scan-blur.jpg", "", `[{"type":"sharpen","level":"medium"}]`,
			"image/jpeg", func(r []opResult, _ string) bool { return r[0].Status == "applied" }},
		// 局部处理（M22-3）：settings 里带 areas，框选的锐化、文字增强在右转之后的图上画，框换回原图转正后的坐标加进 areas。
		{"淡字页：局部处理", "scans/scan-faint.jpg",
			`{"areas":{"adjust":[{"x":200,"y":300,"w":600,"h":400,"brightness":-20,"contrast":15}]}}`,
			`[{"type":"rotate","by":90},{"type":"sharpen","level":"large","boxes":[{"x":100,"y":200,"w":500,"h":300}]},` +
				`{"type":"text_enhance","level":"medium","boxes":[{"x":300,"y":100,"w":600,"h":400}]}]`,
			"image/jpeg", func(r []opResult, st string) bool {
				return r[1].Status == "applied" && r[2].Status == "applied" && strings.Contains(st,
					`"areas":{"text_enhance":[{"x":100,"y":854,"w":400,"h":600,"level":"medium"}],`+
						`"sharpen":[{"x":200,"y":1154,"w":300,"h":500,"level":"large"}],`+
						`"adjust":[{"x":200,"y":300,"w":600,"h":400,"brightness":-20,"contrast":15}]}`)
			}},
	} {
		data := sampleBytes(t, tc.sample)
		fake.runs()
		got := checkSame(t, c, ie, tc.name, data, tc.settings, tc.ops)
		if got.Output.MIME != tc.mime || !tc.check(got.results(t), got.settings(t)) {
			t.Errorf("%s：%s %s %+v", tc.name, got.EditOps, got.Results, got.Output)
		}
		// 印章增强、背景白化都有的这一页：每次合成只问一次版面模型、两样一起（接口一次，测试里直接生成一次；按返回的参数再处理
		// 时已经有框，不再问）。
		if runs := fake.runs(); tc.sample == "scans/scan-stamp.jpg" &&
			(len(runs) != 2 || runs[0] != (imageedit.LayoutWant{Seals: true, Photos: true}) || runs[1] != runs[0]) {
			t.Errorf("%s：问版面模型 %v", tc.name, runs)
		}
		if tc.sample == "scans/scan-blur.jpg" && (!bytes.Contains(got.Image, []byte("ICC_PROFILE")) ||
			!bytes.Contains(got.Image, []byte("Doclite Test"))) {
			t.Errorf("%s：结果应当带原图的 ICC 和 EXIF", tc.name)
		}
	}

	// 测不出：照片页摆正、找装订孔、展平书页、去黑边都是 nothing（摆正的 value 是 null：测不出，不是"已经是正的"）；印章检测器
	// 没找到章时印章增强 nothing、不写进参数。
	fake.mu.Lock()
	fake.found = nil
	fake.mu.Unlock()
	got := checkSame(t, c, ie, "测不出", sampleBytes(t, "scans/scan-photo.jpg"), "",
		`[{"type":"orient"},{"type":"holes"},{"type":"dewarp"},{"type":"crop_auto","mode":"cut"}]`)
	for i, r := range got.results(t) {
		if r.Status != "nothing" || r.Value != nil {
			t.Errorf("照片页第 %d 个操作：%+v", i+1, r)
		}
	}
	got = checkSame(t, c, ie, "没有章", sampleBytes(t, "scans/scan-stamp.jpg"), "", `[{"type":"seal","level":"medium"}]`)
	if r := got.results(t); r[0].Status != "nothing" || got.settings(t) != `{"rotate":0}` {
		t.Errorf("没有章：%s %s", got.EditOps, got.Results)
	}
	// 书脊阴影（M21-3）：平的页上找不到，记 nothing、不写进参数；书页的阴影找得到。
	got = checkSame(t, c, ie, "没有书脊阴影", sampleBytes(t, "scans/scan-stamp.jpg"), "", `[{"type":"spine"}]`)
	if r := got.results(t); r[0].Status != "nothing" || got.settings(t) != `{"rotate":0}` {
		t.Errorf("没有书脊阴影：%s %s", got.EditOps, got.Results)
	}
	got = checkSame(t, c, ie, "书脊阴影", sampleBytes(t, "scans/scan-book.jpg"), "", `[{"type":"spine"}]`)
	if r := got.results(t); r[0].Status != "applied" || got.settings(t) != `{"rotate":0,"spine":true}` {
		t.Errorf("书脊阴影：%s %s", got.EditOps, got.Results)
	}
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// TestImagingProcessErrors（没配推理库：修图模型、印章检测都用不了）：文字增强、印章增强那一步 unavailable（带原因）、不写进参数，
// 整张照常出图（和没有文字增强时直接生成的一样）；起点参数里有文字增强时 503 model_unavailable。参数、操作、字段、图的错误；
// 同时处理的满了 503 busy 带 Retry-After；临时文件都删了。
func TestImagingProcessErrors(t *testing.T) {
	t.Parallel()
	env, tmp := newImagingEnv(t, "", func(o *app.Options) { o.Imaging.Concurrency = 1 })
	c := env.As("review")
	ie := env.App.Imaging.Env()
	stamp := sampleBytes(t, "scans/scan-stamp.jpg")

	// 模型用不了：文字增强、印章增强 unavailable，其余照常。
	got := decodeProcessed(t, processReq(c, `{"whiten":"small"}`,
		`[{"type":"text_enhance","level":"medium"},{"type":"despeckle","level":"small"},{"type":"seal","level":"medium"},{"type":"deskew"}]`, stamp))
	img, editOps, results := directProcess(t, ie, stamp, `{"whiten":"small"}`,
		`[{"type":"despeckle","level":"small"},{"type":"seal","level":"medium"},{"type":"deskew"}]`)
	want := `[{"status":"unavailable","value":null,"reason":"没有文字检测模型，不能做文字增强"},` + results[1:]
	if !bytes.Equal(got.Image, img) || string(got.EditOps) != editOps || string(got.Results) != want {
		t.Fatalf("模型用不了：%s %s，应为 %s %s", got.EditOps, got.Results, editOps, want)
	}
	if r := got.results(t); r[2].Status != "unavailable" || r[2].Reason != "没有配置推理库目录" || strings.Contains(string(got.EditOps), "seal") ||
		strings.Contains(string(got.EditOps), "text_enhance") {
		t.Errorf("印章增强：%s %s", got.EditOps, got.Results)
	}
	res := processReq(c, `{"text_enhance":"small"}`, `[]`, stamp).ExpectError(http.StatusServiceUnavailable, "model_unavailable")
	if res.Header.Get("Retry-After") != "" || !strings.Contains(string(res.Body), "没有文字检测模型") {
		t.Errorf("起点参数里有文字增强：%s", res.Body)
	}

	// 参数、操作的错：400 invalid_input，details.field 是哪个字段；不认识的参数键列在 details.unknown。
	res = processReq(c, `{"rotate":0,"zoom":2,"crop":{"x":0,"y":0,"w":10,"h":10,"mode":"cut","r":1}}`, `[]`, stamp).
		ExpectError(http.StatusBadRequest, "invalid_input")
	if !bytes.Contains(res.Body, []byte(`"details":{"field":"settings","unknown":["crop.r","zoom"]}`)) ||
		!strings.Contains(string(res.Body), "crop.r、zoom") {
		t.Errorf("不认识的参数键：%s", res.Body)
	}
	for _, tc := range []struct {
		name, settings, ops, field string
	}{
		{"参数取值不对", `{"rotate":45}`, `[]`, "settings"},
		{"参数不是对象", `[1]`, `[]`, "settings"},
		{"参数超过 32 KiB", `{"rotate":0` + strings.Repeat(" ", 32<<10) + `}`, `[]`, "settings"},
		{"参数里的框出了图", `{"crop":{"x":0,"y":0,"w":5000,"h":10,"mode":"cut"}}`, `[]`, "settings"},
		{"操作不是数组", "", `{}`, "ops"},
		{"不认识的操作", "", `[{"type":"zoom"}]`, "ops"},
		{"操作缺字段", "", `[{"type":"rotate"}]`, "ops"},
		{"操作超过 16 KiB", "", `[` + strings.Repeat(" ", 16<<10) + `]`, "ops"},
		{"手画的框出了图", "", `[{"type":"crop","x":0,"y":0,"w":5000,"h":10,"mode":"cut"}]`, "ops"},
	} {
		res := processReq(c, tc.settings, tc.ops, stamp).ExpectError(http.StatusBadRequest, "invalid_input")
		if !bytes.Contains(res.Body, []byte(`"details":{"field":"`+tc.field+`"}`)) {
			t.Errorf("%s：%s", tc.name, res.Body)
		}
	}
	// 参数超过 4 KiB、不到 32 KiB 照收（M22-1）。
	if got := decodeProcessed(t, processReq(c, `{"rotate":90`+strings.Repeat(" ", 8<<10)+`}`, `[]`, stamp)); !strings.Contains(string(got.EditOps), `"rotate":90`) {
		t.Errorf("8 KiB 的参数：%s", got.EditOps)
	}

	// 字段：缺、顺序不对、重复、多余、不是 multipart。settings 可以不带（上面已经有）。
	for _, tc := range []struct {
		name  string
		parts []part
		field string
	}{
		{"缺 ops", []part{textPart("settings", `{}`), filePart("image", stamp)}, "ops"},
		{"只有图", []part{filePart("image", stamp)}, "ops"},
		{"缺 image", []part{textPart("ops", `[]`)}, "image"},
		{"先 ops 后 settings", []part{textPart("ops", `[]`), textPart("settings", `{}`), filePart("image", stamp)}, "settings"},
		{"settings 两次", []part{textPart("settings", `{}`), textPart("settings", `{}`), textPart("ops", `[]`), filePart("image", stamp)}, "settings"},
		{"image 后面还有", []part{textPart("ops", `[]`), filePart("image", stamp), textPart("ops", `[]`)}, "image"},
		{"不认识的字段", []part{textPart("ops", `[]`), filePart("file", stamp)}, "file"},
	} {
		res := processParts(c, tc.parts...).ExpectError(http.StatusBadRequest, "invalid_input")
		if !bytes.Contains(res.Body, []byte(`"details":{"field":"`+tc.field+`"}`)) {
			t.Errorf("%s：%s", tc.name, res.Body)
		}
	}
	c.Post("/api/imaging/process", map[string]any{"ops": []any{}}).ExpectError(http.StatusBadRequest, "invalid_input")

	// 图：坏的、多页 400 invalid_image；不是图片 415。
	processReq(c, "", `[]`, stamp[:len(stamp)/3]).ExpectError(http.StatusBadRequest, "invalid_image")
	processReq(c, "", `[]`, sampleBytes(t, "tiff-multipage-2p.tif")).ExpectError(http.StatusBadRequest, "invalid_image")
	processReq(c, "", `[]`, []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n1 0 obj\n<<>>\nendobj\n")).
		ExpectError(http.StatusUnsupportedMediaType, "unsupported_media_type")

	// 同时处理的满了（IMAGING_CONCURRENCY=1）：503 busy、Retry-After；还回去就能做。
	lease, err := env.App.Imaging.Acquire(0)
	if err != nil {
		t.Fatal(err)
	}
	res = processReq(c, "", `[]`, stamp).ExpectError(http.StatusServiceUnavailable, "busy")
	if ra := res.Header.Get("Retry-After"); ra != "3" {
		t.Errorf("Retry-After：%q", ra)
	}
	lease.Release()
	decodeProcessed(t, processReq(c, "", `[]`, stamp))
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// TestImagingProcessLimits：超过 MAX_UPLOAD_BYTES 413；像素超过 MAX_IMAGE_PIXELS 400 invalid_image；生成要的内存（和 Generate 自己
// 占预算的同一个数）超过整个预算 413——预算定在小图和大图之间：小图照常处理，大图 413。
func TestImagingProcessLimits(t *testing.T) {
	t.Parallel()
	small, big := sampleBytes(t, "gif-single.gif"), sampleBytes(t, "jpeg-progressive.jpg") // 40×56；595×842
	ops := `[{"type":"whiten","level":"small"}]`
	ns, nb := processNeed(t, small, ops), processNeed(t, big, ops)
	if ns >= nb {
		t.Fatalf("小图要的内存 %d 不比大图的 %d 小", ns, nb)
	}
	env, tmp := newImagingEnv(t, "", func(o *app.Options) {
		o.Upload.MaxUploadBytes = 150 << 10
		o.Upload.MaxImagePixels = 1 << 20
		o.Imaging.MemoryBytes = (ns + nb) / 2
	})
	c := env.As("scan")
	processReq(c, "", ops, sampleBytes(t, "scans/scan-stamp.jpg")).ExpectError(http.StatusRequestEntityTooLarge, "payload_too_large") // 183 KB
	processReq(c, "", ops, sampleBytes(t, "png-1bit.png")).ExpectError(http.StatusBadRequest, "invalid_image")                        // 2480×3508
	got := decodeProcessed(t, processReq(c, "", ops, small))
	if got.Output.Width != 40 || got.Output.Height != 56 || got.Output.MIME != "image/png" {
		t.Errorf("小图：%+v", got.Output)
	}
	res := processReq(c, "", ops, big).ExpectError(http.StatusRequestEntityTooLarge, "payload_too_large")
	if !strings.Contains(string(res.Body), "内存") {
		t.Errorf("大图：%s", res.Body)
	}
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// processNeed 是 data 这张图按 ops 处理要占的内存（处理接口按它占预算）。
func processNeed(t *testing.T, data []byte, ops string) int64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := imageops.Parse(json.RawMessage(ops))
	if err != nil {
		t.Fatal(err)
	}
	job, err := imageops.NewJob(imageedit.NewEnv(imageedit.EnvConfig{Memory: membudget.New(1 << 40)}), path, imageedit.Settings{}, list)
	if err != nil {
		t.Fatal(err)
	}
	return job.Need()
}

// TestImagingProcessSeals（要版面模型）：盖章页的印章增强、文字增强找到一个章、框在章上，写进 seals，结果和直接用 imaging 生成的
// 一样；章涂掉之后（只剩红头）印章增强 nothing、不写进参数，同时开了文字增强时写 `seals: []`。
func TestImagingProcessSeals(t *testing.T) {
	t.Parallel()
	model := os.Getenv("LAYOUT_MODEL_PATH")
	if model == "" {
		t.Skip("没设 LAYOUT_MODEL_PATH（版面模型不在仓库里，见 server/models/README.md）")
	}
	if _, err := os.Stat(model); err != nil {
		t.Skipf("没有版面模型文件：%v", err)
	}
	env, tmp := newImagingEnv(t, model)
	c := env.As("files")
	ie := env.App.Imaging.Env()

	stamp := sampleBytes(t, "scans/scan-stamp.jpg")
	got := checkSame(t, c, ie, "盖章页", stamp, "", `[{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"}]`)
	var st struct {
		Seals []sealItem `json:"seals"`
	}
	if err := json.Unmarshal([]byte(got.settings(t)), &st); err != nil {
		t.Fatal(err)
	}
	want := sealItem{X: 740, Y: 1272, W: 291, H: 286} // 同 TestImagingSeals（放宽 8% 之后的）
	if r := got.results(t); r[0].Status != "applied" || r[1].Status != "applied" || len(st.Seals) != 1 {
		t.Fatalf("盖章页：%s %s", got.EditOps, got.Results)
	}
	if b := st.Seals[0]; math.Abs(float64(b.X-want.X)) > 15 || math.Abs(float64(b.Y-want.Y)) > 15 ||
		math.Abs(float64(b.X+b.W-want.X-want.W)) > 15 || math.Abs(float64(b.Y+b.H-want.Y-want.H)) > 15 {
		t.Errorf("章框 %+v，应在 %+v 附近", b, want)
	}

	page := decodeJPEG(t, stamp)
	draw.Draw(page, image.Rect(want.X-20, want.Y-20, want.X+want.W+20, want.Y+want.H+20), image.White, image.Point{}, draw.Src)
	noSeal := encodeJPEG(t, page)
	got = decodeProcessed(t, processReq(c, "", `[{"type":"seal","level":"medium"}]`, noSeal))
	if r := got.results(t); r[0].Status != "nothing" || got.settings(t) != `{"rotate":0}` {
		t.Errorf("只剩红头、只开印章增强：%s %s", got.EditOps, got.Results)
	}
	got = decodeProcessed(t, processReq(c, "", `[{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"}]`, noSeal))
	if r := got.results(t); r[0].Status != "nothing" || r[1].Status != "applied" ||
		got.settings(t) != `{"rotate":0,"text_enhance":"small","seals":[]}` {
		t.Errorf("只剩红头、两个都开：%s %s", got.EditOps, got.Results)
	}
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// pngBytes 编码 img；ppm > 0 时在 IHDR 后面插 pHYs（每米的像素数，两个方向一样）。
func pngBytes(t *testing.T, img image.Image, ppm uint32) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if ppm == 0 {
		return b
	}
	data := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, ppm), ppm)
	chunk := binary.BigEndian.AppendUint32(nil, 9)
	chunk = append(append(chunk, "pHYs"...), append(data, 1)...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append(append(append([]byte{}, b[:33]...), chunk...), b[33:]...)
}

// TestImagingProcessHostile（M19-5 审查）：离谱的输入有界——写着上千万 dpi 的图开锐化、去噪点很快做完（算法的 DPI 封顶，写进结果
// 的 DPI 照抄）；800 万×3 的图带弯曲矫正网格，估算算上每列的缓冲，超过整个预算 413（以前估 347 MB、实际用 778 MB）；
// 200 万行高、20 个一样的整图章框开印章增强照常做完。客户端连着不读响应：写不出去超过空闲时间就断开，名额还回来。
func TestImagingProcessHostile(t *testing.T) {
	t.Parallel()
	env, tmp := newImagingEnv(t, "", func(o *app.Options) {
		o.Imaging.Concurrency = 1
		o.Imaging.WriteIdle = time.Second
	})
	c := env.As("image")

	page := image.NewGray(image.Rect(0, 0, 600, 600))
	for i := range page.Pix {
		page.Pix[i] = byte(200 + (i*7919)%41)
		if (i/600)%12 < 2 {
			page.Pix[i] = 40
		}
	}
	start := time.Now()
	got := decodeProcessed(t, processReq(c, "",
		`[{"type":"sharpen","level":"large"},{"type":"despeckle","level":"large"},{"type":"whiten","level":"large"}]`,
		pngBytes(t, page, 400_000_000))) // 1016 万 dpi
	info, err := imagehdr.Parse(bytes.NewReader(got.Image), int64(len(got.Image)), 0)
	if err != nil || info.DPI != 10_160_000 || time.Since(start) > 10*time.Second {
		t.Errorf("离谱的 DPI：%+v %v，用了 %v", info, err, time.Since(start))
	}

	wide := image.NewGray(image.Rect(0, 0, 8_000_000, 3))
	for i := range wide.Pix {
		wide.Pix[i] = byte(200 + i%40)
	}
	res := processReq(c, `{"dewarp":{"cols":2,"rows":2,"dy":[10,0,0,-10]}}`, `[]`, pngBytes(t, wide, 0)).
		ExpectError(http.StatusRequestEntityTooLarge, "payload_too_large")
	if !strings.Contains(string(res.Body), "内存") {
		t.Errorf("极宽的图带弯曲矫正：%s", res.Body)
	}

	tall := image.NewRGBA(image.Rect(0, 0, 3, 2_000_000))
	for i := range tall.Pix {
		tall.Pix[i] = []byte{236, 228, 205, 255}[i%4]
	}
	seals, _ := json.Marshal(map[string]any{"seal": "medium", "seals": slices.Repeat([]map[string]int{{"x": 0, "y": 0, "w": 3, "h": 2_000_000}}, 20)})
	got = decodeProcessed(t, processReq(c, string(seals), `[]`, pngBytes(t, tall, 0)))
	if got.Output.Height != 2_000_000 {
		t.Errorf("极高的图：%+v", got.Output)
	}

	// 慢读：一张约 20 MB 的结果（灰度噪点 PNG），连上发完请求只读响应头，之后不读。
	noise := image.NewGray(image.Rect(0, 0, 5000, 4000))
	x := uint32(1)
	for i := range noise.Pix {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		noise.Pix[i] = byte(x)
	}
	body, ct := multipartBody(t, textPart("ops", `[]`), filePart("image", pngBytes(t, noise, 0)))
	req, err := http.NewRequest(http.MethodPost, env.URL+"/api/imaging/process", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", ct)
	for _, ck := range c.hc.Jar.Cookies(req.URL) {
		req.AddCookie(ck)
	}
	conn, err := net.Dial("tcp", req.URL.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
	br := bufio.NewReaderSize(conn, 4096)
	resp, err := http.ReadResponse(br, req)
	if err != nil || resp.StatusCode != http.StatusOK || resp.ContentLength < 16<<20 {
		t.Fatalf("响应头：%v %+v", err, resp)
	}
	// 处理完了、正在写：名额占着；写不出去 1 秒后断开，名额还回来。
	deadline := time.Now().Add(30 * time.Second)
	for {
		l, err := env.App.Imaging.Acquire(0)
		if err == nil {
			l.Release()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("客户端不读响应，名额一直没还回来")
		}
		time.Sleep(100 * time.Millisecond)
	}
	// 服务端已经断开：读完缓冲里的就结束，不到 Content-Length。
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	n, _ := io.Copy(io.Discard, resp.Body)
	if n >= resp.ContentLength {
		t.Errorf("连接应当被断开：读到 %d 字节，Content-Length %d", n, resp.ContentLength)
	}
	// 之后照常能处理。
	decodeProcessed(t, processReq(c, "", `[]`, pngBytes(t, page, 0)))
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}
