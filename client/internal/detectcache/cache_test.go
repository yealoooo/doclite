package detectcache

import (
	"encoding/json"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
	"doclite/imaging/raster"
)

// fakeDetector 是假的检测器：记下被问了几次。seals、photos 是找印章、照片的结果（没给时是"没有检测器"），asked 是每次 DetectLayout
// 问了什么；noSpine 时找不到书脊阴影。
type fakeDetector struct {
	orient  int
	skew    float64
	crop    *imageedit.Crop
	seals   *imageedit.FindResult
	photos  *imageedit.FindResult
	noSpine bool
	asked   []raster.LayoutWant
	calls   map[string]int
}

func (f *fakeDetector) count(k string) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[k]++
}

func (f *fakeDetector) DetectOrient() (int, bool)        { f.count("orient"); return f.orient, true }
func (f *fakeDetector) DetectDeskew(int) (float64, bool) { f.count("deskew"); return f.skew, true }
func (f *fakeDetector) DetectDewarp(int, float64) *imageedit.Dewarp {
	f.count("dewarp")
	return nil
}
func (f *fakeDetector) DetectCrop(int, float64, *imageedit.Dewarp) *imageedit.Crop {
	f.count("crop")
	v := *f.crop
	return &v
}
func (f *fakeDetector) DetectHoles(int, float64, *imageedit.Dewarp) []imageedit.EraseBox {
	f.count("holes")
	return nil
}
func (f *fakeDetector) DetectLayout(_ int, want raster.LayoutWant) imageedit.LayoutResult {
	f.asked = append(f.asked, want)
	pick := func(p *imageedit.FindResult) imageedit.FindResult {
		if p == nil {
			return imageedit.FindResult{Status: imageedit.FindNoDetector}
		}
		r := *p
		r.Boxes = slices.Clone(r.Boxes)
		return r
	}
	var out imageedit.LayoutResult
	if want.Seals {
		f.count("seals")
		out.Seals = pick(f.seals)
	}
	if want.Photos {
		f.count("photos")
		out.Photos = pick(f.photos)
	}
	return out
}
func (f *fakeDetector) DetectSpine(imageedit.Settings) bool { f.count("spine"); return !f.noSpine }

// seals 是 d 找印章的结果（只问印章）。
func seals(d imageedit.AutoDetector, deg int) imageedit.FindResult {
	return d.DetectLayout(deg, raster.LayoutWant{Seals: true}).Seals
}

func compose(t *testing.T, ops string, d imageedit.AutoDetector) imageedit.Settings {
	t.Helper()
	list, err := imageops.Parse(json.RawMessage(ops))
	if err != nil {
		t.Fatal(err)
	}
	st, _, err := imageops.Compose(imageedit.Settings{}, list, true, 1000, 1400, imagehdr.ColorColor, d)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// 检测结果按来源 + 几何参数缓存：同样的前缀不重测，结果一样；换一个来源另算。
func TestCache(t *testing.T) {
	c := NewCache(2)
	d := &fakeDetector{skew: 1.2, orient: 90, crop: &imageedit.Crop{X: 3, Y: 4, W: 500, H: 600}}
	ops := `[{"type":"orient"},{"type":"deskew"},{"type":"crop_auto","mode":"cut"}]`
	a := compose(t, ops, c.Detector("p1", d))
	b := compose(t, ops, c.Detector("p1", d))
	b.Crop.X = 999 // 改返回的结果不影响缓存
	b = compose(t, ops, c.Detector("p1", d))
	if !reflect.DeepEqual(a, b) || d.calls["orient"] != 1 || d.calls["deskew"] != 1 || d.calls["crop"] != 1 {
		t.Fatalf("同一个来源应当只测一次：%v", d.calls)
	}
	compose(t, ops, c.Detector("p2", d))
	compose(t, ops, c.Detector("p3", d)) // p1 被挤掉
	compose(t, ops, c.Detector("p1", d))
	if d.calls["orient"] != 4 {
		t.Fatalf("换来源、被挤掉后要重测：%v", d.calls)
	}
	var none *Cache
	if none.Detector("x", d) != imageedit.AutoDetector(d) {
		t.Fatal("没有缓存时就是原来的检测器")
	}
}

// 找印章（M19-6）：按来源 + 转角缓存，测成了的（有章、没有章）一直记着，测不了的记 UnavailableTTL（M21-3 审查），没有检测器的
// 下一次再问；没有章时仍是空的（合成写 seals: []）。本机图片在设了 SetLocal 时不问检测器；没设时照旧问。
func TestCacheSeals(t *testing.T) {
	c := NewCache(4)
	d := &fakeDetector{seals: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{{Box: raster.Box{X: 1, Y: 2, W: 3, H: 4}}}}}
	a := seals(c.Detector("p1", d), 0)
	a.Boxes[0].X = 99 // 改返回的结果不影响缓存
	b := seals(c.Detector("p1", d), 0)
	if d.calls["seals"] != 1 || b.Status != imageedit.FindDetected || b.Boxes[0].Box != (raster.Box{X: 1, Y: 2, W: 3, H: 4}) {
		t.Fatalf("同一张原图同一个转角只测一次：%d 次，%+v", d.calls["seals"], b)
	}
	seals(c.Detector("p1", d), 90)
	if d.calls["seals"] != 2 {
		t.Fatalf("换了转角要再测：%d 次", d.calls["seals"])
	}

	d.seals = &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{}}
	for range 2 {
		if r := seals(c.Detector("p2", d), 0); r.Boxes == nil || len(r.Boxes) != 0 {
			t.Fatalf("没有章应是空的、不是 nil：%#v", r.Boxes)
		}
	}
	if d.calls["seals"] != 3 {
		t.Fatalf("没有章也记下：%d 次", d.calls["seals"])
	}

	d.seals = &imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: "服务器正忙"}
	for range 2 {
		if r := seals(c.Detector("p3", d), 0); r.Status != imageedit.FindUnavailable || r.Reason != "服务器正忙" {
			t.Fatalf("测不了：%+v", r)
		}
	}
	if d.calls["seals"] != 4 {
		t.Fatalf("测不了的记 UnavailableTTL：%d 次", d.calls["seals"])
	}

	// 本机图片：没设时照旧问检测器（没装检测器的客户端，结果同 M18）；没有检测器的不记。
	d.seals = nil
	for range 2 {
		seals(c.LocalDetector("local/x", d), 0)
	}
	if r := seals(c.LocalDetector("local/x", d), 0); r.Status != imageedit.FindNoDetector || d.calls["seals"] != 7 {
		t.Fatalf("没设时本机图片照旧问：%+v，%d 次", r, d.calls["seals"])
	}
	c.SetLocal("本机图片不连服务器找印章", "本机图片不连服务器找照片")
	if r := seals(c.LocalDetector("local/x", d), 0); r.Status != imageedit.FindUnavailable || r.Reason != "本机图片不连服务器找印章" ||
		d.calls["seals"] != 7 {
		t.Fatalf("设了以后本机图片不问检测器：%+v，%d 次", r, d.calls["seals"])
	}
	// 项目里的页不受影响；本机图片的别的检测照常缓存。
	c.LocalDetector("local/x", d).DetectOrient()
	c.LocalDetector("local/x", d).DetectOrient()
	if d.calls["orient"] != 1 {
		t.Fatalf("本机图片的别的检测照常缓存：%d 次", d.calls["orient"])
	}
	var none *Cache
	if none.LocalDetector("x", d) != imageedit.AutoDetector(d) {
		t.Fatal("没有缓存时就是原来的检测器")
	}
}

// 合成：只开文字增强、找印章测成了没有章时写 seals: []；测不了时印章增强记 unavailable、不写进参数。
func TestCacheSealsCompose(t *testing.T) {
	c := NewCache(4)
	d := &fakeDetector{seals: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{}}}
	st := compose(t, `[{"type":"text_enhance","level":"medium"}]`, c.Detector("p1", d))
	st = compose(t, `[{"type":"text_enhance","level":"medium"}]`, c.Detector("p1", d)) // 第二次从缓存来
	if st.Seals == nil || len(st.Seals) != 0 || d.calls["seals"] != 1 {
		t.Fatalf("seals 应为 []：%#v，测了 %d 次", st.Seals, d.calls["seals"])
	}
	c.SetLocal("本机图片不连服务器找印章", "本机图片不连服务器找照片")
	list, _ := imageops.Parse(json.RawMessage(`[{"type":"seal","level":"large"}]`))
	st, res, err := imageops.Compose(imageedit.Settings{}, list, true, 1000, 1400, imagehdr.ColorColor, c.LocalDetector("local/y", d))
	if err != nil || st.Seal != nil || st.Seals != nil || res[0].Status != imageops.StatusUnavailable || res[0].Reason != "本机图片不连服务器找印章" {
		t.Fatalf("本机图片的印章增强：%+v %+v %v", st, res, err)
	}
}

// 找照片（M21-3）：同印章，按来源 + 转角各自缓存、只记测成了的；章和照片一起要时，已经记着的不再问，没记着的几样一次问；本机图片
// 不问检测器（测不了）。
func TestCachePhotos(t *testing.T) {
	c := NewCache(4)
	box := []imageedit.ScoredBox{{Box: raster.Box{X: 5, Y: 6, W: 70, H: 80}}}
	d := &fakeDetector{seals: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{}},
		photos: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: box}}
	both := raster.LayoutWant{Seals: true, Photos: true}
	r := c.Detector("p1", d).DetectLayout(0, both)
	r.Photos.Boxes[0].X = 99 // 改返回的结果不影响缓存
	r = c.Detector("p1", d).DetectLayout(0, both)
	if len(d.asked) != 1 || d.asked[0] != both || !reflect.DeepEqual(r.Photos.Boxes, box) || r.Seals.Boxes == nil {
		t.Fatalf("一起问、只问一次：%v %+v", d.asked, r)
	}
	// 只记着印章：一起要时只问照片。
	seals(c.Detector("p2", d), 0)
	c.Detector("p2", d).DetectLayout(0, both)
	if len(d.asked) != 3 || d.asked[2] != (raster.LayoutWant{Photos: true}) {
		t.Fatalf("已经记着的不再问：%v", d.asked)
	}
	// 测不了的记 UnavailableTTL。
	d.photos = &imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: "服务器正忙"}
	for range 2 {
		if r := c.Detector("p3", d).DetectLayout(0, raster.LayoutWant{Photos: true}); r.Photos.Status != imageedit.FindUnavailable {
			t.Fatalf("测不了：%+v", r)
		}
	}
	if d.calls["photos"] != 3 {
		t.Fatalf("测不了的记 UnavailableTTL：问了 %d 次", d.calls["photos"])
	}
	c.SetLocal("本机图片不连服务器找印章", "本机图片不连服务器找照片")
	if r := c.LocalDetector("local/z", d).DetectLayout(0, both); r.Photos.Status != imageedit.FindUnavailable ||
		r.Seals.Status != imageedit.FindUnavailable || len(d.asked) != 4 {
		t.Fatalf("本机图片不问检测器：%+v %v", r, d.asked)
	}
	// 合成：本机图片的背景白化照常做、不写 photos。
	list, _ := imageops.Parse(json.RawMessage(`[{"type":"whiten","level":"medium"}]`))
	st, res, err := imageops.Compose(imageedit.Settings{}, list, true, 1000, 1400, imagehdr.ColorColor, c.LocalDetector("local/z", d))
	if err != nil || st.Whiten == nil || st.Photos != nil || res[0].Status != imageops.StatusApplied || res[0].Reason != "" {
		t.Fatalf("本机图片的背景白化：%+v %+v %v", st, res, err)
	}
}

// 书脊阴影（M21-3）：按生成到书脊阴影之前的几何参数缓存，同样的参数只找一次，换了裁剪框重找。
func TestCacheSpine(t *testing.T) {
	c := NewCache(4)
	d := &fakeDetector{noSpine: true}
	st := imageedit.Settings{Rotate: 90, Crop: &imageedit.Crop{X: 1, Y: 2, W: 300, H: 400, Mode: imageedit.CropCut}}
	for range 2 {
		if c.Detector("p1", d).DetectSpine(st) {
			t.Fatal("应当找不到")
		}
	}
	st.Despeckle = new(string) // 书脊阴影之后的几项不影响
	c.Detector("p1", d).DetectSpine(st)
	if d.calls["spine"] != 1 {
		t.Fatalf("同样的参数只找一次：%d 次", d.calls["spine"])
	}
	st.Crop.W = 299
	c.Detector("p1", d).DetectSpine(st)
	if d.calls["spine"] != 2 {
		t.Fatalf("换了裁剪框要重找：%d 次", d.calls["spine"])
	}
}

// 测不了的结果（M21-3 审查）：过了 UnavailableTTL、或者 Forget（登录、退出、换服务器）以后重新问；测成了的不受影响。
func TestCacheUnavailableTTL(t *testing.T) {
	c := NewCache(4)
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	down := &imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: "连不上"}
	d := &fakeDetector{seals: down, photos: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{}}}
	both := raster.LayoutWant{Seals: true, Photos: true}
	c.Detector("p", d).DetectLayout(0, both)
	now = now.Add(UnavailableTTL - time.Second)
	c.Detector("p", d).DetectLayout(0, both)
	if len(d.asked) != 1 {
		t.Fatalf("没过期时不再问：%v", d.asked)
	}
	now = now.Add(2 * time.Second)
	c.Detector("p", d).DetectLayout(0, both)
	if len(d.asked) != 2 || d.asked[1] != (raster.LayoutWant{Seals: true}) {
		t.Fatalf("过期以后只重问测不了的那样：%v", d.asked)
	}
	c.Forget()
	c.Detector("p", d).DetectLayout(0, both)
	if len(d.asked) != 3 || d.asked[2] != (raster.LayoutWant{Seals: true}) {
		t.Fatalf("Forget 以后重问：%v", d.asked)
	}
}

// slowLayout 是要等放行才回答的版面检测器（别的检测立刻回答）：数被问了几次。
type slowLayout struct {
	fakeDetector
	started chan struct{}
	release chan struct{}
	layouts atomic.Int32
}

func (s *slowLayout) DetectLayout(deg int, want raster.LayoutWant) imageedit.LayoutResult {
	s.layouts.Add(1)
	s.started <- struct{}{}
	<-s.release
	return imageedit.LayoutResult{Seals: imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{{Box: raster.Box{X: 1, Y: 1, W: 2, H: 2}}}},
		Photos: imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.ScoredBox{}}}
}

// 问服务端时（M21-3 审查）：不占着这个来源的锁——同一来源别的检测照常做；同时要同一样的等这一次的结果，不再问一次。
func TestCacheLayoutInFlight(t *testing.T) {
	c := NewCache(4)
	joined := make(chan struct{}, 1)
	c.onWait = func() { joined <- struct{}{} }
	s := &slowLayout{fakeDetector: fakeDetector{skew: 1.5}, started: make(chan struct{}, 1), release: make(chan struct{})}
	both := raster.LayoutWant{Seals: true, Photos: true}
	results := make(chan imageedit.LayoutResult, 2)
	go func() { results <- c.Detector("p", s).DetectLayout(0, both) }()
	<-s.started
	done := make(chan float64)
	go func() { a, _ := c.Detector("p", s).DetectDeskew(0); done <- a }()
	select {
	case a := <-done:
		if a != 1.5 {
			t.Errorf("纠斜：%v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("问服务端时同一来源的别的检测被挡住了")
	}
	go func() { results <- c.Detector("p", s).DetectLayout(0, raster.LayoutWant{Photos: true}) }()
	<-joined // 它排上了正在做的那一次
	close(s.release)
	r1, r2 := <-results, <-results
	if s.layouts.Load() != 1 {
		t.Fatalf("同时要同一样的应当只问一次：%d 次", s.layouts.Load())
	}
	for _, r := range []imageedit.LayoutResult{r1, r2} {
		if r.Photos.Status != imageedit.FindDetected || r.Photos.Boxes == nil {
			t.Errorf("结果：%+v", r)
		}
	}
}
