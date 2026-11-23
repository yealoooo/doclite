package detectcache

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
)

// fakeDetector 是假的检测器：记下被问了几次。seals 是找印章的结果（没给时是"没有检测器"）。
type fakeDetector struct {
	orient int
	skew   float64
	crop   *imageedit.Crop
	seals  *imageedit.SealResult
	calls  map[string]int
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
func (f *fakeDetector) DetectSeals(int) imageedit.SealResult {
	f.count("seals")
	if f.seals == nil {
		return imageedit.SealResult{Status: imageedit.SealsNoDetector}
	}
	r := *f.seals
	r.Boxes = slices.Clone(r.Boxes)
	return r
}

func compose(t *testing.T, ops string, d imageedit.Detector) imageedit.Settings {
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
	if none.Detector("x", d) != imageedit.Detector(d) {
		t.Fatal("没有缓存时就是原来的检测器")
	}
}

// 找印章（M19-6）：按来源 + 转角缓存，只记测成了的（有章、没有章），测不了、没有检测器的下一次再问；没有章时仍是空的
// （合成写 seals: []）。本机图片在设了 SetLocalSeals 时不问检测器；没设时照旧问。
func TestCacheSeals(t *testing.T) {
	c := NewCache(4)
	d := &fakeDetector{seals: &imageedit.SealResult{Status: imageedit.SealsDetected, Boxes: []imageedit.SealBox{{X: 1, Y: 2, W: 3, H: 4}}}}
	a := c.Detector("p1", d).DetectSeals(0)
	a.Boxes[0].X = 99 // 改返回的结果不影响缓存
	b := c.Detector("p1", d).DetectSeals(0)
	if d.calls["seals"] != 1 || b.Status != imageedit.SealsDetected || b.Boxes[0] != (imageedit.SealBox{X: 1, Y: 2, W: 3, H: 4}) {
		t.Fatalf("同一张原图同一个转角只测一次：%d 次，%+v", d.calls["seals"], b)
	}
	c.Detector("p1", d).DetectSeals(90)
	if d.calls["seals"] != 2 {
		t.Fatalf("换了转角要再测：%d 次", d.calls["seals"])
	}

	d.seals = &imageedit.SealResult{Status: imageedit.SealsDetected, Boxes: []imageedit.SealBox{}}
	for range 2 {
		if r := c.Detector("p2", d).DetectSeals(0); r.Boxes == nil || len(r.Boxes) != 0 {
			t.Fatalf("没有章应是空的、不是 nil：%#v", r.Boxes)
		}
	}
	if d.calls["seals"] != 3 {
		t.Fatalf("没有章也记下：%d 次", d.calls["seals"])
	}

	d.seals = &imageedit.SealResult{Status: imageedit.SealsUnavailable, Reason: "服务器正忙"}
	for range 2 {
		if r := c.Detector("p3", d).DetectSeals(0); r.Status != imageedit.SealsUnavailable || r.Reason != "服务器正忙" {
			t.Fatalf("测不了：%+v", r)
		}
	}
	if d.calls["seals"] != 5 {
		t.Fatalf("测不了的不记：%d 次", d.calls["seals"])
	}

	// 本机图片：没设时照旧问检测器（没装检测器的客户端，结果同 M18）。
	d.seals = nil
	if r := c.LocalDetector("local/x", d).DetectSeals(0); r.Status != imageedit.SealsNoDetector || d.calls["seals"] != 6 {
		t.Fatalf("没设时本机图片照旧问：%+v，%d 次", r, d.calls["seals"])
	}
	c.SetLocalSeals("本机图片不连服务器找印章")
	if r := c.LocalDetector("local/x", d).DetectSeals(0); r.Status != imageedit.SealsUnavailable || r.Reason != "本机图片不连服务器找印章" ||
		d.calls["seals"] != 6 {
		t.Fatalf("设了以后本机图片不问检测器：%+v，%d 次", r, d.calls["seals"])
	}
	// 项目里的页不受影响；本机图片的别的检测照常缓存。
	c.LocalDetector("local/x", d).DetectOrient()
	c.LocalDetector("local/x", d).DetectOrient()
	if d.calls["orient"] != 1 {
		t.Fatalf("本机图片的别的检测照常缓存：%d 次", d.calls["orient"])
	}
	var none *Cache
	if none.LocalDetector("x", d) != imageedit.Detector(d) {
		t.Fatal("没有缓存时就是原来的检测器")
	}
}

// 合成：只开文字增强、找印章测成了没有章时写 seals: []；测不了时印章增强记 unavailable、不写进参数。
func TestCacheSealsCompose(t *testing.T) {
	c := NewCache(4)
	d := &fakeDetector{seals: &imageedit.SealResult{Status: imageedit.SealsDetected, Boxes: []imageedit.SealBox{}}}
	st := compose(t, `[{"type":"text_enhance","level":"medium"}]`, c.Detector("p1", d))
	st = compose(t, `[{"type":"text_enhance","level":"medium"}]`, c.Detector("p1", d)) // 第二次从缓存来
	if st.Seals == nil || len(st.Seals) != 0 || d.calls["seals"] != 1 {
		t.Fatalf("seals 应为 []：%#v，测了 %d 次", st.Seals, d.calls["seals"])
	}
	c.SetLocalSeals("本机图片不连服务器找印章")
	list, _ := imageops.Parse(json.RawMessage(`[{"type":"seal","level":"large"}]`))
	st, res, err := imageops.Compose(imageedit.Settings{}, list, true, 1000, 1400, imagehdr.ColorColor, c.LocalDetector("local/y", d))
	if err != nil || st.Seal != nil || st.Seals != nil || res[0].Status != imageops.StatusUnavailable || res[0].Reason != "本机图片不连服务器找印章" {
		t.Fatalf("本机图片的印章增强：%+v %+v %v", st, res, err)
	}
}
