package apitest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
	"doclite/server/internal/app"
	"doclite/server/internal/file"
	"doclite/server/internal/imaging"
)

// 服务端图像接口（requirements 5.14、第 8 节；M19-4，M21-3 加了照片）：GET imaging/capabilities、POST imaging/detect。处理接口 POST imaging/process
// （M19-5）在 imaging_process_test.go。
//
// 要版面模型的测试（TestImagingSeals）从环境变量 LAYOUT_MODEL_PATH 找模型（模型文件不在仓库里，见 server/models/README.md），
// 没设或文件不在就跳过；其余的不要模型，总要跑（"找到了"的响应用假的检测器测：TestImagingDetectFound）。推理库解到各个测试自己的
// 临时目录（一个进程只加载一次）。

// TestPermsImaging 是图像接口的菜单权限：image、files、scan、review 任一（同修图），只有 catalog 的 403；不分项目；没登录 401
// （CheckPerms 另用没登录的客户端查每一行）。
func TestPermsImaging(t *testing.T) {
	t.Parallel()
	env := NewEnv(t)
	CheckPerms(t, env, `
	                                 admin manager scanner reviewer cataloger image files scan review catalog none
	GET    /api/imaging/capabilities   Y     Y       Y       Y        Y        Y     Y     Y    Y      -       -
	POST   /api/imaging/detect         Y     Y       Y       Y        Y        Y     Y     Y    Y      -       -
	POST   /api/imaging/process        Y     Y       Y       Y        Y        Y     Y     Y    Y      -       -
	`)
}

// 能力查询、检测的响应。
type (
	imagingCaps struct {
		Engine     string `json:"engine"`
		EditModels struct {
			Available *bool  `json:"available"`
			Reason    string `json:"reason"`
		} `json:"edit_models"`
		Detectors []struct {
			Name      string `json:"name"`
			Available *bool  `json:"available"`
			Reason    string `json:"reason"`
			Model     string `json:"model"`
		} `json:"detectors"`
	}
	sealItem struct {
		X, Y, W, H int
		Score      float64
	}
	detectItems struct {
		Status string     `json:"status"`
		Reason string     `json:"reason"`
		Model  string     `json:"model"`
		Items  []sealItem `json:"items"`
	}
	detectResult struct {
		Width   int `json:"width"`
		Height  int `json:"height"`
		Results struct {
			Seals  *detectItems `json:"seals"`
			Photos *detectItems `json:"photos"`
		} `json:"results"`
	}
)

// detect 发检测请求：what、image（图是 nil 时不带 image）。
func detect(c *Client, what string, img []byte) *Response {
	c.t.Helper()
	parts := []part{textPart("what", what)}
	if img != nil {
		parts = append(parts, filePart("image", img))
	}
	return detectParts(c, parts...)
}

func detectParts(c *Client, parts ...part) *Response {
	c.t.Helper()
	body, ct := multipartBody(c.t, parts...)
	return c.PostRaw("/api/imaging/detect", ct, body)
}

// newImagingEnv 是图像接口的测试环境：上传的临时目录是这个测试自己的（返回它，检查用完是否清空）；推理库解到测试自己的临时
// 目录，版面模型是 layoutModel（空的：不配置推理库，各项都不可用）。opts 改别的配置。
func newImagingEnv(t *testing.T, layoutModel string, opts ...func(*app.Options)) (*Env, string) {
	t.Helper()
	tmp := t.TempDir()
	env := NewEnv(t, func(o *app.Options) {
		o.Upload = file.Options{TmpDir: tmp}
		if layoutModel != "" {
			o.Imaging = imaging.Options{RuntimeDir: t.TempDir(), LayoutModel: layoutModel}
		}
		for _, f := range opts {
			f(o)
		}
	})
	return env, tmp
}

// TestImagingDetect：没有版面模型时——能力查询报 seals、photos 不可用和原因（修图模型照常能用）；检测照常读图、按 EXIF 方向报
// 转正后的宽高，问了的 seals、photos 是 unavailable 带原因，没问的不给，仍然 200。字段、坏图、格式、多页、TIFF 解压炸弹的错误；
// 同时处理的满了 503 busy 带 Retry-After；临时文件都删了。
func TestImagingDetect(t *testing.T) {
	t.Parallel()
	env, tmp := newImagingEnv(t, filepath.Join(t.TempDir(), "none.onnx"), func(o *app.Options) { o.Imaging.Concurrency = 1 })
	c := env.As("image")

	caps := Decode[imagingCaps](c.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if caps.Engine != "doclite-client/3" || len(caps.Detectors) != 2 {
		t.Fatalf("能力：%+v", caps)
	}
	for i, name := range []string{"seals", "photos"} {
		if s := caps.Detectors[i]; s.Name != name || s.Available == nil || *s.Available || s.Reason != "没有版面模型文件" ||
			s.Model != "PP-DocLayoutV3" {
			t.Errorf("%s：%+v", name, s)
		}
	}
	if e := caps.EditModels; e.Available == nil || !*e.Available {
		if !strings.Contains(e.Reason, "没有这个系统") {
			t.Errorf("修图模型应当能用：%+v", e)
		}
	}

	stamp := sampleBytes(t, "scans/scan-stamp.jpg")
	got := Decode[detectResult](detect(c, " seals , seals ", stamp).Expect(http.StatusOK))
	s := got.Results.Seals
	if got.Width != 1240 || got.Height != 1754 || s == nil || s.Status != "unavailable" || s.Reason != "没有版面模型文件" ||
		s.Model != "" || s.Items == nil || len(s.Items) != 0 || got.Results.Photos != nil {
		t.Fatalf("没有模型时检测：%+v", got)
	}
	got = Decode[detectResult](detect(c, "photos, seals", stamp).Expect(http.StatusOK))
	for _, r := range []*detectItems{got.Results.Seals, got.Results.Photos} {
		if r == nil || r.Status != "unavailable" || r.Reason != "没有版面模型文件" || r.Items == nil || len(r.Items) != 0 {
			t.Fatalf("没有模型时检测印章、照片：%+v", got)
		}
	}
	// 文件里存横的、EXIF 方向 6：宽高是转正后的。
	got = Decode[detectResult](detect(c, "seals", sampleBytes(t, "jpeg-exif6.jpg")).Expect(http.StatusOK))
	if got.Width != 1240 || got.Height != 1754 {
		t.Errorf("EXIF 转正：%d×%d，应为 1240×1754", got.Width, got.Height)
	}

	// 字段：不认识的检测、空的、缺字段、顺序不对、重复、多余、不是 multipart。
	res := detect(c, "seals,photos,faces", stamp).ExpectError(http.StatusBadRequest, "invalid_input")
	if !bytes.Contains(res.Body, []byte(`"details":{"field":"what","unknown":["faces"]}`)) {
		t.Errorf("不认识的检测：%s", res.Body)
	}
	res = detect(c, "faces, seals,faces", stamp).ExpectError(http.StatusBadRequest, "invalid_input")
	if !bytes.Contains(res.Body, []byte(`"unknown":["faces"]`)) {
		t.Errorf("不认识的检测重复时列一次：%s", res.Body)
	}
	res = detect(c, " , ", stamp).ExpectError(http.StatusBadRequest, "invalid_input")
	if !bytes.Contains(res.Body, []byte(`"details":{"field":"what"}`)) {
		t.Errorf("what 是空的：%s", res.Body)
	}
	for _, tc := range []struct {
		name  string
		parts []part
		field string
	}{
		{"缺 what", []part{filePart("image", stamp)}, "what"},
		{"缺 image", []part{textPart("what", "seals")}, "image"},
		{"先 image 后 what", []part{filePart("image", stamp), textPart("what", "seals")}, "what"},
		{"what 两次", []part{textPart("what", "seals"), textPart("what", "seals"), filePart("image", stamp)}, "what"},
		{"image 后面还有", []part{textPart("what", "seals"), filePart("image", stamp), textPart("what", "seals")}, "image"},
		{"不认识的字段", []part{textPart("what", "seals"), filePart("file", stamp)}, "file"},
	} {
		res := detectParts(c, tc.parts...).ExpectError(http.StatusBadRequest, "invalid_input")
		if !bytes.Contains(res.Body, []byte(`"details":{"field":"`+tc.field+`"}`)) {
			t.Errorf("%s：%s", tc.name, res.Body)
		}
	}
	c.Post("/api/imaging/detect", map[string]any{"what": "seals"}).ExpectError(http.StatusBadRequest, "invalid_input")
	res = detectParts(c, textPart("", "seals"), filePart("image", stamp)).ExpectError(http.StatusBadRequest, "invalid_input")
	if !strings.Contains(res.Code()+string(res.Body), "没有字段名") {
		t.Errorf("没有名字的段：%s", res.Body)
	}

	// 图：坏的（文件头对、数据截断，解不了；文件头就坏）、多页 400 invalid_image；不是图片 415（同上传）。
	detect(c, "seals", stamp[:len(stamp)/3]).ExpectError(http.StatusBadRequest, "invalid_image")
	detect(c, "seals", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)).ExpectError(http.StatusBadRequest, "invalid_image")
	detect(c, "seals", sampleBytes(t, "tiff-multipage-2p.tif")).ExpectError(http.StatusBadRequest, "invalid_image")
	detect(c, "seals", []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n1 0 obj\n<<>>\nendobj\n")).
		ExpectError(http.StatusUnsupportedMediaType, "unsupported_media_type")
	// TIFF 解压炸弹（M19-4 审查）：1 位黑白 2000×2000，一个 Deflate 条带解出每像素 8 字节（应有的 64 倍）——不解，400，不 500。
	detect(c, "seals", deflateBombTIFF(t, 2000, 2000)).ExpectError(http.StatusBadRequest, "invalid_image")

	// 同时处理的满了（IMAGING_CONCURRENCY=1，先占着唯一的名额）：503 busy、Retry-After；还回去就能做。
	lease, err := env.App.Imaging.Acquire(0)
	if err != nil {
		t.Fatal(err)
	}
	res = detect(c, "seals", stamp).ExpectError(http.StatusServiceUnavailable, "busy")
	if ra := res.Header.Get("Retry-After"); ra != "3" {
		t.Errorf("Retry-After：%q", ra)
	}
	lease.Release()
	detect(c, "seals", stamp).Expect(http.StatusOK)

	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// TestImagingLimits：超过 MAX_UPLOAD_BYTES 413；像素超过 MAX_IMAGE_PIXELS 400 invalid_image（同上传）；读这张图要的内存（读预览的
// 估算）超过整个预算（IMAGING_MEMORY_MB）413——预算定在小图和大图的估算之间：小图照常检测，大图 413。没配推理库时能力查询报原因。
func TestImagingLimits(t *testing.T) {
	t.Parallel()
	small, big := sampleBytes(t, "gif-single.gif"), sampleBytes(t, "jpeg-progressive.jpg") // 40×56；595×842 的渐进式 JPEG
	ls, lb := previewEstimate(t, small), previewEstimate(t, big)
	if ls >= lb {
		t.Fatalf("小图的估算 %d 不比大图的 %d 小", ls, lb)
	}
	env, tmp := newImagingEnv(t, "", func(o *app.Options) {
		o.Upload.MaxUploadBytes = 150 << 10
		o.Upload.MaxImagePixels = 1 << 20
		o.Imaging.MemoryBytes = (ls + lb) / 2
	})
	c := env.As("review")
	caps := Decode[imagingCaps](c.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if e, s, p := caps.EditModels, caps.Detectors[0], caps.Detectors[1]; *e.Available || e.Reason != "没有配置推理库目录" ||
		*s.Available || s.Reason != "没有配置推理库目录" || *p.Available || p.Reason != "没有配置推理库目录" {
		t.Errorf("没配推理库：%+v", caps)
	}
	detect(c, "seals", sampleBytes(t, "scans/scan-stamp.jpg")).ExpectError(http.StatusRequestEntityTooLarge, "payload_too_large") // 183 KB
	detect(c, "seals", sampleBytes(t, "png-1bit.png")).ExpectError(http.StatusBadRequest, "invalid_image")                        // 2480×3508
	got := Decode[detectResult](detect(c, "seals", small).Expect(http.StatusOK))
	if got.Width != 40 || got.Height != 56 || got.Results.Seals.Status != "unavailable" {
		t.Errorf("小图：%+v", got)
	}
	res := detect(c, "seals", big).ExpectError(http.StatusRequestEntityTooLarge, "payload_too_large")
	if !strings.Contains(string(res.Body), "内存") {
		t.Errorf("大图：%s", res.Body)
	}
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

// previewEstimate 是 data 这张图读预览要占的内存（检测接口按它占预算）。
func previewEstimate(t *testing.T, data []byte) int64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := imageedit.NewEnv(imageedit.EnvConfig{Memory: membudget.New(1 << 40)}).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return src.PreviewEstimate()
}

// fakeLayout 是假的版面检测器（imaging.Options.Layout）：记下给它的图的宽高、每次问了什么（数版面模型"跑"了几次），印章返回
// found，照片返回 photos。
type fakeLayout struct {
	mu     sync.Mutex
	got    [2]int
	calls  []imageedit.LayoutWant
	found  []imageedit.FoundBox
	photos []imageedit.FoundBox
}

func (f *fakeLayout) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = [2]int{img.W, img.H}
	f.calls = append(f.calls, want)
	var out imageedit.LayoutFound
	if want.Seals {
		out.Seals = imageedit.FoundSet{OK: true, Boxes: f.found}
	}
	if want.Photos {
		out.Photos = imageedit.FoundSet{OK: true, Boxes: f.photos}
	}
	return out
}

func (f *fakeLayout) size() [2]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.got
}

// runs 是到现在每次问了什么（取走，之后从头记）。
func (f *fakeLayout) runs() []imageedit.LayoutWant {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

// TestImagingDetectFound（不要模型，装假的检测器）："找到了"的响应：status ok、model；检测器拿到的是转正、缩到长边 2400 的预览，
// 框换回这张图的全尺寸坐标（左上取下整、右下取上整），分数三位小数、从高到低，最多 20 个，宽是 0 的不要。照片（M21-3）同一个写法，
// 最多 10 个（M22-3 起；原来 4 个）；印章、照片一起问时版面模型只跑一次。
func TestImagingDetectFound(t *testing.T) {
	t.Parallel()
	fake := &fakeLayout{}
	for i := range 25 {
		fake.found = append(fake.found, imageedit.FoundBox{X: 10.4 + float64(i)*50, Y: 100.6, W: 30.2, H: 40.9, Score: 0.5 + float64(i)*0.01 + 0.000123})
	}
	fake.found = append(fake.found, imageedit.FoundBox{X: 5, Y: 5, W: 0, H: 9, Score: 0.99})
	env, _ := newImagingEnv(t, "", func(o *app.Options) { o.Imaging.Layout = fake })
	c := env.As("files")
	caps := Decode[imagingCaps](c.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	for _, s := range caps.Detectors {
		if !*s.Available || s.Reason != "" {
			t.Errorf("装了检测器：%+v", s)
		}
	}

	res := detect(c, "seals", sampleBytes(t, "jpeg-rgb.jpg")).Expect(http.StatusOK) // 2480×3508
	got := Decode[detectResult](res)
	pw, ph := fake.size()[0], fake.size()[1]
	if pw != 1697 || ph != 2400 {
		t.Errorf("给检测器的预览 %d×%d，应为 1697×2400", pw, ph)
	}
	s := got.Results.Seals
	if got.Width != 2480 || got.Height != 3508 || s == nil || s.Status != "ok" || s.Model != "PP-DocLayoutV3" || s.Reason != "" ||
		len(s.Items) != 20 {
		t.Fatalf("%s", res.Body)
	}
	fx, fy := 2480/float64(pw), 3508/float64(ph)
	for k, it := range s.Items {
		f := fake.found[24-k] // 分数从高到低：i = 24, 23, …, 5
		want := sealItem{X: int(math.Floor(f.X * fx)), Y: int(math.Floor(f.Y * fy))}
		want.W, want.H = int(math.Ceil((f.X+f.W)*fx))-want.X, int(math.Ceil((f.Y+f.H)*fy))-want.Y
		want.Score = math.Round(f.Score*1000) / 1000
		if it != want {
			t.Errorf("第 %d 个：%+v，应为 %+v", k, it, want)
		}
	}
	if !bytes.Contains(res.Body, []byte(`"score":0.74}`)) || !bytes.Contains(res.Body, []byte(`"score":0.55}`)) {
		t.Errorf("分数应为三位小数：%s", res.Body)
	}
	// 文件里存横的、EXIF 方向 6：检测器拿到的是转正后的（竖的）。
	got = Decode[detectResult](detect(c, "seals", sampleBytes(t, "jpeg-exif6.jpg")).Expect(http.StatusOK))
	if size := fake.size(); got.Width != 1240 || got.Height != 1754 || size != [2]int{1240, 1754} {
		t.Errorf("EXIF 方向 6：%d×%d，检测器拿到 %v", got.Width, got.Height, size)
	}

	// 照片（M21-3）：what=photos 只问照片，结果同一个写法、最多 10 个（M22-3 起；原来 4 个）；what=seals,photos 版面模型只跑一次，两样都给。
	fake.mu.Lock()
	fake.photos = nil
	for i := range 12 {
		fake.photos = append(fake.photos, imageedit.FoundBox{X: 50 + float64(i%6)*200, Y: 300 + float64(i/6)*300, W: 150, H: 180, Score: 0.3 + float64(i)*0.05})
	}
	fake.mu.Unlock()
	fake.runs()
	got = Decode[detectResult](detect(c, "photos", sampleBytes(t, "scans/scan-photo.jpg")).Expect(http.StatusOK))
	if p := got.Results.Photos; got.Results.Seals != nil || p == nil || p.Status != "ok" || p.Model != "PP-DocLayoutV3" || len(p.Items) != 10 ||
		p.Items[0].Score != 0.85 || p.Items[9].Score != 0.4 {
		t.Fatalf("what=photos：%+v", got)
	}
	if runs := fake.runs(); len(runs) != 1 || runs[0] != (imageedit.LayoutWant{Photos: true}) {
		t.Errorf("what=photos：问了 %v", runs)
	}
	got = Decode[detectResult](detect(c, "seals,photos", sampleBytes(t, "scans/scan-photo.jpg")).Expect(http.StatusOK))
	if got.Results.Seals == nil || len(got.Results.Seals.Items) != 20 || got.Results.Photos == nil || len(got.Results.Photos.Items) != 10 {
		t.Fatalf("what=seals,photos：%+v", got)
	}
	if runs := fake.runs(); len(runs) != 1 || runs[0] != (imageedit.LayoutWant{Seals: true, Photos: true}) {
		t.Errorf("what=seals,photos 应当只跑一次版面模型，问了 %v", runs)
	}
}

// deflateBombTIFF 是 w×h 的 1 位黑白 TIFF，一个 Deflate 条带，解出来是 w×h×8 字节的 0（应有的 64 倍）。
func deflateBombTIFF(t *testing.T, w, h int) []byte {
	t.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write(make([]byte, w*h*8)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	const entries = 9
	b := le.AppendUint32([]byte("II*\x00"), 8)
	b = le.AppendUint16(b, entries)
	entry := func(tag, typ uint16, v uint32) {
		b = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(b, tag), typ), 1), v)
	}
	dataAt := uint32(8 + 2 + entries*12 + 4)
	entry(256, 4, uint32(w))
	entry(257, 4, uint32(h))
	entry(258, 3, 1)
	entry(259, 3, 8) // Deflate
	entry(262, 3, 0)
	entry(273, 4, dataAt)
	entry(277, 3, 1)
	entry(278, 4, uint32(h))
	entry(279, 4, uint32(z.Len()))
	b = le.AppendUint32(b, 0)
	return append(b, z.Bytes()...)
}

// TestImagingSeals（要版面模型）：能力查询报能用；合成的盖章页（红头文件，落款上压着红章）找到一个章、框在章上（红头不当成章）；
// 把章涂白之后一个也没有（只剩红头）；同一页存成横的、EXIF 方向 6，宽高和框按转正后的算。照片（M21-3）：照片页找到照片，盖章页没有。
func TestImagingSeals(t *testing.T) {
	t.Parallel()
	model := os.Getenv("LAYOUT_MODEL_PATH")
	if model == "" {
		t.Skip("没设 LAYOUT_MODEL_PATH（版面模型不在仓库里，见 server/models/README.md）")
	}
	if _, err := os.Stat(model); err != nil {
		t.Skipf("没有版面模型文件：%v", err)
	}
	env, tmp := newImagingEnv(t, model)
	c := env.As("scan")

	caps := Decode[imagingCaps](c.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if s := caps.Detectors[0]; !*s.Available || s.Reason != "" || s.Model != "PP-DocLayoutV3" || !*caps.EditModels.Available {
		t.Fatalf("能力：%+v", caps)
	}

	stamp := sampleBytes(t, "scans/scan-stamp.jpg")
	// 模型的框在 (760, 1292)–(1011, 1538)（imaging/layout 的测试在同一张图上记下的），分数 0.93 左右；每边放宽 8%（M19-6）是
	// (740, 1272)–(1031, 1558)。
	want := sealItem{X: 740, Y: 1272, W: 291, H: 286}
	check := func(name string, data []byte) {
		t.Helper()
		got := Decode[detectResult](detect(c, "seals", data).Expect(http.StatusOK))
		s := got.Results.Seals
		if got.Width != 1240 || got.Height != 1754 || s == nil || s.Status != "ok" || s.Reason != "" || s.Model != "PP-DocLayoutV3" ||
			len(s.Items) != 1 {
			t.Fatalf("%s：%+v", name, got)
		}
		b := s.Items[0]
		if math.Abs(float64(b.X-want.X)) > 15 || math.Abs(float64(b.Y-want.Y)) > 15 || math.Abs(float64(b.X+b.W-want.X-want.W)) > 15 ||
			math.Abs(float64(b.Y+b.H-want.Y-want.H)) > 15 || b.Score < 0.8 || b.Score > 1 {
			t.Errorf("%s：章框 %+v，应在 %+v 附近", name, b, want)
		}
	}
	check("盖章页", stamp)
	check("EXIF 方向 6", exifRotated(t, stamp))

	page := decodeJPEG(t, stamp)
	draw.Draw(page, image.Rect(want.X-20, want.Y-20, want.X+want.W+20, want.Y+want.H+20), image.White, image.Point{}, draw.Src)
	got := Decode[detectResult](detect(c, "seals", encodeJPEG(t, page)).Expect(http.StatusOK))
	if s := got.Results.Seals; s == nil || s.Status != "ok" || s.Items == nil || len(s.Items) != 0 {
		t.Fatalf("章涂掉以后（只剩红头）：%+v", got)
	}
	// 照片（M21-3）：照片页（合成的，照片占了大半页）找到一张照片、框盖住大半页；盖章页没有照片。印章、照片一起问。
	got = Decode[detectResult](detect(c, "seals,photos", sampleBytes(t, "scans/scan-photo.jpg")).Expect(http.StatusOK))
	if p := got.Results.Photos; p == nil || p.Status != "ok" || p.Model != "PP-DocLayoutV3" || len(p.Items) != 1 ||
		p.Items[0].W*p.Items[0].H < 1240*1754/2 || got.Results.Seals == nil || len(got.Results.Seals.Items) != 0 {
		t.Fatalf("照片页：%+v", got)
	}
	got = Decode[detectResult](detect(c, "photos", stamp).Expect(http.StatusOK))
	if p := got.Results.Photos; p == nil || p.Status != "ok" || p.Items == nil || len(p.Items) != 0 {
		t.Fatalf("盖章页不该有照片：%+v", got)
	}
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}

func decodeJPEG(t *testing.T, data []byte) *image.RGBA {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifRotated 把一张正的 JPEG 存成横的、带 EXIF 方向 6（显示时顺时针转 90°）：存的像素是原图逆时针转 90°，转正后和原图一样。
func exifRotated(t *testing.T, data []byte) []byte {
	t.Helper()
	up := decodeJPEG(t, data)
	w, h := up.Bounds().Dx(), up.Bounds().Dy()
	stored := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := range w {
		for x := range h {
			stored.Set(x, y, up.At(w-1-y, x).(color.RGBA)) // 顺时针转 90° 显示时，存的 (x, y) 在 (w−1−y, x)
		}
	}
	enc := encodeJPEG(t, stored)
	// APP1 Exif：大端的 TIFF 头，IFD0 只有一项 Orientation（0x0112，SHORT）= 6。
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	seg := append([]byte{0xFF, 0xE1, 0, 0}, append([]byte("Exif\x00\x00"), tiff...)...)
	binary.BigEndian.PutUint16(seg[2:], uint16(len(seg)-2))
	return append(append([]byte{0xFF, 0xD8}, seg...), enc[2:]...)
}
