package layoutdetect

import (
	"encoding/json"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"doclite/client/internal/proxy"
	"doclite/imaging/imageedit"
)

// fakeServer 是假的服务端：能力查询、检测接口的回答由测试定，记下各被问了几次、检测问的 what（没设 wantWhat 时应是 seals）。
type fakeServer struct {
	caps        func(w http.ResponseWriter) // nil：能找印章（没有照片：M21-3 之前的服务端）
	detect      func(w http.ResponseWriter, img *imageedit.Raster)
	wantWhat    string
	capsCalls   atomic.Int32
	detectCalls atomic.Int32
	t           *testing.T
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Client-Type") != "desktop" || !strings.Contains(r.Header.Get("Cookie"), "doclite_session=") {
		f.t.Errorf("%s %s：没带客户端头或会话", r.Method, r.URL.Path)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/imaging/capabilities":
		f.capsCalls.Add(1)
		if f.caps != nil {
			f.caps(w)
			return
		}
		writeJSON(w, 200, map[string]any{"engine": "doclite-client/2", "edit_models": map[string]any{"available": true},
			"detectors": []any{map[string]any{"name": "seals", "available": true, "model": "PP-DocLayoutV3"}}})
	case "POST /api/imaging/detect":
		f.detectCalls.Add(1)
		mr, err := r.MultipartReader()
		if err != nil {
			f.t.Fatalf("检测请求不是 multipart：%v", err)
		}
		what, _ := mr.NextPart()
		want := f.wantWhat
		if want == "" {
			want = "seals"
		}
		if b, _ := io.ReadAll(what); what.FormName() != "what" || string(b) != want {
			f.t.Errorf("第一段应是 what=%s：%s=%s", want, what.FormName(), b)
		}
		part, _ := mr.NextPart()
		if part.FormName() != "image" || part.FileName() != "seals.jpg" {
			f.t.Fatalf("第二段应是 image（seals.jpg）：%s %s", part.FormName(), part.FileName())
		}
		pic, err := jpeg.Decode(part)
		if err != nil {
			f.t.Fatalf("送的图不是 JPEG：%v", err)
		}
		b := pic.Bounds()
		f.detect(w, &imageedit.Raster{W: b.Dx(), H: b.Dy()})
	default:
		writeJSON(w, 404, map[string]any{"code": "not_found", "message": "没有这个接口"})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// setup 起假的服务端，建登录了的会话代理和检测器。
func setup(t *testing.T, f *fakeServer) (*Detector, *proxy.Jar) {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	jar := proxy.OpenJar("", srv.URL)
	jar.Apply(srv.URL, []string{"doclite_session=abc; Path=/"}, time.Now())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(proxy.New("0.9.0", jar, log), log), jar
}

func page(w, h int) *imageedit.Raster {
	return &imageedit.Raster{W: w, H: h, Ch: 3, Pix: make([]byte, w*h*3)}
}

// findSeals 只问印章。
func findSeals(d *Detector, img *imageedit.Raster) ([]imageedit.FoundBox, bool, string) {
	f := d.DetectLayout(img, imageedit.LayoutWant{Seals: true}).Seals
	return f.Boxes, f.OK, f.Reason
}

func sealsOK(items ...map[string]any) func(http.ResponseWriter, *imageedit.Raster) {
	return func(w http.ResponseWriter, img *imageedit.Raster) {
		writeJSON(w, 200, map[string]any{"width": img.W, "height": img.H, "results": map[string]any{
			"seals": map[string]any{"status": "ok", "model": "PP-DocLayoutV3", "items": items}}})
	}
}

// 找到了：框是送去的图的像素、分数照抄；能力只问一次（之后用记下的）。
func TestDetectFound(t *testing.T) {
	f := &fakeServer{detect: sealsOK(map[string]any{"x": 10, "y": 20, "w": 30, "h": 40, "score": 0.9})}
	d, _ := setup(t, f)
	for range 2 {
		found, ok, reason := findSeals(d, page(200, 300))
		if !ok || reason != "" || len(found) != 1 || found[0] != (imageedit.FoundBox{X: 10, Y: 20, W: 30, H: 40, Score: 0.9}) {
			t.Fatalf("找到 %+v（%v，%q）", found, ok, reason)
		}
	}
	if f.capsCalls.Load() != 1 || f.detectCalls.Load() != 2 {
		t.Fatalf("能力问了 %d 次、检测 %d 次，应为 1、2", f.capsCalls.Load(), f.detectCalls.Load())
	}
	// 没有章：ok、空的。
	f.detect = sealsOK()
	if found, ok, _ := findSeals(d, page(200, 300)); !ok || len(found) != 0 {
		t.Fatalf("没有章：%+v %v", found, ok)
	}
	// 服务端说的宽高和送的不一样（不会，保险起见）：按比例换。
	f.detect = func(w http.ResponseWriter, img *imageedit.Raster) {
		writeJSON(w, 200, map[string]any{"width": img.W * 2, "height": img.H * 2, "results": map[string]any{
			"seals": map[string]any{"status": "ok", "items": []any{map[string]any{"x": 10, "y": 20, "w": 30, "h": 40, "score": 0.5}}}}})
	}
	if found, ok, _ := findSeals(d, page(200, 300)); !ok || found[0] != (imageedit.FoundBox{X: 5, Y: 10, W: 15, H: 20, Score: 0.5}) {
		t.Fatalf("按比例换：%+v", found)
	}
}

// 测不了的几种情况：原因、不传图的不传图。
func TestDetectUnavailable(t *testing.T) {
	cases := []struct {
		name     string
		caps     func(http.ResponseWriter)
		detect   func(http.ResponseWriter, *imageedit.Raster)
		reason   string
		uploaded bool
	}{
		{name: "服务端没有模型", caps: func(w http.ResponseWriter) {
			writeJSON(w, 200, map[string]any{"detectors": []any{map[string]any{"name": "seals", "available": false, "reason": "没有版面模型文件"}}})
		}, reason: "服务器上找印章用不了：没有版面模型文件"},
		{name: "能力里没有 seals", caps: func(w http.ResponseWriter) { writeJSON(w, 200, map[string]any{"detectors": []any{}}) },
			reason: ReasonNoFeature},
		{name: "旧服务端", caps: func(w http.ResponseWriter) { writeJSON(w, 404, map[string]any{"code": "not_found"}) },
			reason: ReasonOldServer},
		{name: "能力查询 401", caps: func(w http.ResponseWriter) { writeJSON(w, 401, map[string]any{"code": "unauthorized"}) },
			reason: ReasonNoLogin},
		{name: "这一项用不了", detect: func(w http.ResponseWriter, img *imageedit.Raster) {
			writeJSON(w, 200, map[string]any{"width": img.W, "height": img.H, "results": map[string]any{
				"seals": map[string]any{"status": "unavailable", "reason": "模型还在加载", "items": []any{}}}})
		}, reason: "服务器上找印章用不了：模型还在加载", uploaded: true},
		{name: "忙", detect: func(w http.ResponseWriter, _ *imageedit.Raster) {
			writeJSON(w, 503, map[string]any{"code": "busy", "message": "图像接口正忙"})
		}, reason: ReasonBusy, uploaded: true},
		{name: "不收这张图", detect: func(w http.ResponseWriter, _ *imageedit.Raster) {
			writeJSON(w, 413, map[string]any{"code": "payload_too_large", "message": "太大了"})
		}, reason: "服务器不收这张图：太大了", uploaded: true},
		{name: "检测 401", detect: func(w http.ResponseWriter, _ *imageedit.Raster) {
			writeJSON(w, 401, map[string]any{"code": "unauthorized"})
		}, reason: ReasonNoLogin, uploaded: true},
		{name: "服务端出错", detect: func(w http.ResponseWriter, _ *imageedit.Raster) {
			writeJSON(w, 500, map[string]any{"code": "internal"})
		}, reason: "服务器没能找印章（HTTP 500）", uploaded: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeServer{caps: c.caps, detect: c.detect}
			d, _ := setup(t, f)
			found, ok, reason := findSeals(d, page(100, 140))
			if ok || found != nil || reason != c.reason {
				t.Fatalf("得到 %+v %v %q，应为测不了、%q", found, ok, reason, c.reason)
			}
			if got := f.detectCalls.Load() > 0; got != c.uploaded {
				t.Fatalf("传没传图：%v，应为 %v", got, c.uploaded)
			}
		})
	}
}

// 旧服务端、没有模型（确定的回答）记下来：之后不再问能力、不传图；Forget 之后重新问。连不上、401 不记。
func TestCapsRemembered(t *testing.T) {
	f := &fakeServer{caps: func(w http.ResponseWriter) { writeJSON(w, 404, map[string]any{"code": "not_found"}) }}
	d, _ := setup(t, f)
	for range 3 {
		if _, ok, reason := findSeals(d, page(50, 50)); ok || reason != ReasonOldServer {
			t.Fatalf("旧服务端：%v %q", ok, reason)
		}
	}
	if f.capsCalls.Load() != 1 || f.detectCalls.Load() != 0 {
		t.Fatalf("能力问了 %d 次、检测 %d 次，应为 1、0", f.capsCalls.Load(), f.detectCalls.Load())
	}
	// imageops_seals 总是现问；Forget（登录、退出、换服务器）之后找印章也重新问。
	f.caps = nil
	if ok, reason := d.Status(t.Context()); !ok || reason != "" {
		t.Fatalf("Status：%v %q", ok, reason)
	}
	f.detect = sealsOK()
	if _, ok, _ := findSeals(d, page(50, 50)); !ok || f.capsCalls.Load() != 2 {
		t.Fatalf("Status 问到能找之后：%v，能力问了 %d 次", ok, f.capsCalls.Load())
	}
	d.Forget()
	if _, ok, _ := findSeals(d, page(50, 50)); !ok || f.capsCalls.Load() != 3 {
		t.Fatalf("Forget 之后：%v，能力问了 %d 次", ok, f.capsCalls.Load())
	}
	// 401 不记：下一次再问。
	f.caps = func(w http.ResponseWriter) { writeJSON(w, 401, map[string]any{"code": "unauthorized"}) }
	d.Forget()
	for range 2 {
		findSeals(d, page(50, 50))
	}
	if f.capsCalls.Load() != 5 {
		t.Fatalf("401 不该记下：能力问了 %d 次，应为 5", f.capsCalls.Load())
	}
}

// 没配置服务器、没登录：不发请求；连不上、超时：给人看的原因。
func TestDetectNoSession(t *testing.T) {
	f := &fakeServer{detect: sealsOK()}
	d, jar := setup(t, f)
	jar.Apply(jar.Server(), []string{"doclite_session=; Max-Age=0; Path=/"}, time.Now())
	if _, ok, reason := findSeals(d, page(50, 50)); ok || reason != ReasonNoLogin {
		t.Fatalf("没登录：%v %q", ok, reason)
	}
	if ok, reason := d.Status(t.Context()); ok || reason != ReasonNoLogin {
		t.Fatalf("没登录时 Status：%v %q", ok, reason)
	}
	jar.Reset("")
	if _, ok, reason := findSeals(d, page(50, 50)); ok || reason != ReasonNoServer {
		t.Fatalf("没配置服务器：%v %q", ok, reason)
	}
	if f.capsCalls.Load()+f.detectCalls.Load() != 0 {
		t.Fatal("没登录、没配置服务器时不该发请求")
	}

	// 连不上（端口上没有服务）。
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	jar.Reset(url)
	jar.Apply(url, []string{"doclite_session=abc; Path=/"}, time.Now())
	if _, ok, reason := findSeals(d, page(50, 50)); ok || !strings.HasPrefix(reason, "连不上服务器，不能找印章：") {
		t.Fatalf("连不上：%v %q", ok, reason)
	}
}

// 服务端一直不回答：到时限算超时。
func TestDetectTimeout(t *testing.T) {
	release := make(chan struct{})
	f := &fakeServer{detect: func(w http.ResponseWriter, _ *imageedit.Raster) {
		<-release
		writeJSON(w, 200, map[string]any{})
	}}
	d, _ := setup(t, f)
	t.Cleanup(func() { close(release) }) // 在关假 server 之前放走卡着的请求
	d.timeout = 100 * time.Millisecond
	if _, ok, reason := findSeals(d, page(50, 50)); ok || reason != ReasonTimeout {
		t.Fatalf("超时：%v %q", ok, reason)
	}
}

// layoutCaps 是新服务端的能力（印章、照片都能找）。
func layoutCaps(w http.ResponseWriter) {
	writeJSON(w, 200, map[string]any{"detectors": []any{
		map[string]any{"name": "seals", "available": true}, map[string]any{"name": "photos", "available": true}}})
}

// 找照片（M21-3）：章和照片一起要时一个请求（what=seals,photos），各给各的；只要照片时 what=photos；能力里没有照片（旧服务端）时
// 不问照片（问了整个请求 400），印章照样找；照片用不了时只有照片测不了。
func TestDetectPhotos(t *testing.T) {
	both := imageedit.LayoutWant{Seals: true, Photos: true}
	f := &fakeServer{caps: layoutCaps, wantWhat: "seals,photos", detect: func(w http.ResponseWriter, img *imageedit.Raster) {
		writeJSON(w, 200, map[string]any{"width": img.W, "height": img.H, "results": map[string]any{
			"seals":  map[string]any{"status": "ok", "items": []any{}},
			"photos": map[string]any{"status": "ok", "items": []any{map[string]any{"x": 10, "y": 20, "w": 30, "h": 40, "score": 0.9}}}}})
	}}
	d, _ := setup(t, f)
	r := d.DetectLayout(page(200, 300), both)
	if !r.Seals.OK || r.Seals.Boxes == nil || len(r.Seals.Boxes) != 0 || !r.Photos.OK ||
		!reflect.DeepEqual(r.Photos.Boxes, []imageedit.FoundBox{{X: 10, Y: 20, W: 30, H: 40, Score: 0.9}}) || f.detectCalls.Load() != 1 {
		t.Fatalf("一起找：%+v，检测 %d 次", r, f.detectCalls.Load())
	}
	f.wantWhat = "photos"
	if r := d.DetectLayout(page(200, 300), imageedit.LayoutWant{Photos: true}); !r.Photos.OK || r.Seals.OK || len(r.Photos.Boxes) != 1 {
		t.Fatalf("只找照片：%+v", r)
	}

	// 旧服务端（能力里只有 seals）：只问印章，照片测不了、不传 photos。
	f = &fakeServer{detect: sealsOK(map[string]any{"x": 1, "y": 2, "w": 3, "h": 4, "score": 0.5})}
	d, _ = setup(t, f)
	r = d.DetectLayout(page(100, 100), both)
	if !r.Seals.OK || len(r.Seals.Boxes) != 1 || r.Photos.OK || r.Photos.Reason != ReasonNoPhotos || f.detectCalls.Load() != 1 {
		t.Fatalf("旧服务端：%+v", r)
	}
	if r := d.DetectLayout(page(100, 100), imageedit.LayoutWant{Photos: true}); r.Photos.OK || f.detectCalls.Load() != 1 {
		t.Fatalf("旧服务端只要照片时不传图：%+v，检测 %d 次", r, f.detectCalls.Load())
	}

	// 照片用不了：能力里写着；或检测结果里这一项 unavailable。
	f = &fakeServer{caps: func(w http.ResponseWriter) {
		writeJSON(w, 200, map[string]any{"detectors": []any{map[string]any{"name": "seals", "available": true},
			map[string]any{"name": "photos", "available": false, "reason": "没有版面模型文件"}}})
	}, detect: sealsOK()}
	d, _ = setup(t, f)
	if r := d.DetectLayout(page(100, 100), both); !r.Seals.OK || r.Photos.OK || r.Photos.Reason != "服务器上找照片用不了：没有版面模型文件" {
		t.Fatalf("照片用不了：%+v", r)
	}
	f = &fakeServer{caps: layoutCaps, wantWhat: "seals,photos", detect: func(w http.ResponseWriter, img *imageedit.Raster) {
		writeJSON(w, 200, map[string]any{"width": img.W, "height": img.H, "results": map[string]any{
			"seals":  map[string]any{"status": "ok", "items": []any{}},
			"photos": map[string]any{"status": "unavailable", "reason": "模型还在加载", "items": []any{}}}})
	}}
	d, _ = setup(t, f)
	if r := d.DetectLayout(page(100, 100), both); !r.Seals.OK || r.Photos.OK || r.Photos.Reason != "服务器上找照片用不了：模型还在加载" {
		t.Fatalf("这一项用不了：%+v", r)
	}
	// 服务器正忙：两样都测不了。
	f.detect = func(w http.ResponseWriter, _ *imageedit.Raster) { writeJSON(w, 503, map[string]any{"code": "busy"}) }
	if r := d.DetectLayout(page(100, 100), both); r.Seals.OK || r.Photos.OK || r.Seals.Reason != ReasonBusy ||
		r.Photos.Reason != "服务器正忙，这次没找照片（稍后再试）" {
		t.Fatalf("忙（各说各的）：%+v", r)
	}
}

// 连不上、超时（M21-3 审查）：同一个服务器 failTTL 以内不再发请求，直接测不了、原因同上一次（只找照片时说"照片"）；能力查询（界面
// 现问）不看它，问通了就清掉；Forget 也清掉。别的错（401、忙）不记。
func TestNetFailRemembered(t *testing.T) {
	var hang atomic.Bool
	hang.Store(true)
	release := make(chan struct{})
	f := &fakeServer{caps: layoutCaps, wantWhat: "seals,photos", detect: func(w http.ResponseWriter, img *imageedit.Raster) {
		if hang.Load() {
			<-release // 卡住，直到测试放走
		}
		writeJSON(w, 200, map[string]any{"width": img.W, "height": img.H, "results": map[string]any{
			"seals": map[string]any{"status": "ok", "items": []any{}}, "photos": map[string]any{"status": "ok", "items": []any{}}}})
	}}
	d, _ := setup(t, f)
	t.Cleanup(func() {
		if hang.Load() {
			close(release)
		}
	})
	d.timeout = 100 * time.Millisecond
	both := imageedit.LayoutWant{Seals: true, Photos: true}
	if r := d.DetectLayout(page(50, 50), both); r.Seals.Reason != ReasonTimeout || r.Photos.Reason != "找照片超时（15 秒），这次没找" {
		t.Fatalf("超时：%+v", r)
	}
	calls := f.detectCalls.Load()
	if r := d.DetectLayout(page(50, 50), imageedit.LayoutWant{Photos: true}); r.Photos.OK ||
		r.Photos.Reason != "找照片超时（15 秒），这次没找" || f.detectCalls.Load() != calls {
		t.Fatalf("记着超时时不该再发请求：%+v，检测 %d 次", r, f.detectCalls.Load()-calls)
	}
	hang.Store(false)
	close(release)
	if ok, _ := d.Status(t.Context()); !ok {
		t.Fatal("能力查询应当现问")
	}
	if r := d.DetectLayout(page(50, 50), both); !r.Seals.OK || !r.Photos.OK || f.detectCalls.Load() != calls+1 {
		t.Fatalf("问通了之后照常找：%+v", r)
	}
	// 连不上（端口上没有服务）同样记下；Forget 清掉。
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	f2 := &fakeServer{detect: sealsOK()}
	d2, jar := setup(t, f2)
	jar.Reset(url)
	jar.Apply(url, []string{"doclite_session=abc; Path=/"}, time.Now())
	first := d2.DetectLayout(page(50, 50), imageedit.LayoutWant{Seals: true}).Seals.Reason
	if !strings.HasPrefix(first, "连不上服务器，不能找印章：") || d2.failed(url) == "" {
		t.Fatalf("连不上：%q", first)
	}
	if r := d2.DetectLayout(page(50, 50), imageedit.LayoutWant{Photos: true}); !strings.HasPrefix(r.Photos.Reason, "连不上服务器，不能找照片：") {
		t.Fatalf("记着的原因按照片说：%q", r.Photos.Reason)
	}
	d2.Forget()
	if d2.failed(url) != "" {
		t.Fatal("Forget 之后应当清掉")
	}
}
