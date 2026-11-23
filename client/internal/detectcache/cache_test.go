package detectcache

import (
	"encoding/json"
	"reflect"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
)

// fakeDetector 是假的检测器：记下被问了几次。
type fakeDetector struct {
	orient int
	skew   float64
	crop   *imageedit.Crop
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
	return imageedit.SealResult{Status: imageedit.SealsNoDetector}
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
