package imageops

import (
	"encoding/json"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/raster"
)

// memoDetector 记下检测的结果（按方法和参数），再问同样的直接给记下的（给出去的是副本）；没记下的问 d（d 为 nil 时当没有检测器、
// 测不出）。[Job.PreDetect] 在预览上先合成一遍记下来，[Job.Run] 合成时用：两次合成的预览逐像素一样、参数一样，问的检测也一样，
// 结果和直接检测逐字节一样（服务端处理接口等版面模型时不占着整张的内存预约）。不并发用。
type memoDetector struct {
	d    imageedit.AutoDetector
	vals map[string]any
}

func memoize[T any](m *memoDetector, key string, detect func(imageedit.AutoDetector) T, clone func(T) T) T {
	if v, ok := m.vals[key]; ok {
		return clone(v.(T))
	}
	var v T
	if m.d != nil {
		v = detect(m.d)
	}
	if m.vals == nil {
		m.vals = map[string]any{}
	}
	m.vals[key] = clone(v)
	return v
}

func same[T any](v T) T { return v }

func keyOf(name string, args ...any) string {
	raw, _ := json.Marshal(args)
	return name + string(raw)
}

type orientMemo struct {
	rot int
	ok  bool
}

type skewMemo struct {
	angle float64
	ok    bool
}

func (m *memoDetector) DetectOrient() (int, bool) {
	r := memoize(m, "orient", func(d imageedit.AutoDetector) orientMemo {
		rot, ok := d.DetectOrient()
		return orientMemo{rot, ok}
	}, same)
	return r.rot, r.ok
}

func (m *memoDetector) DetectDeskew(deg int) (float64, bool) {
	r := memoize(m, keyOf("deskew", deg), func(d imageedit.AutoDetector) skewMemo {
		a, ok := d.DetectDeskew(deg)
		return skewMemo{a, ok}
	}, same)
	return r.angle, r.ok
}

func cloneDewarp(dw *imageedit.Dewarp) *imageedit.Dewarp {
	if dw == nil {
		return nil
	}
	return &imageedit.Dewarp{Cols: dw.Cols, Rows: dw.Rows, DY: slices.Clone(dw.DY)}
}

func (m *memoDetector) DetectDewarp(deg int, angle float64) *imageedit.Dewarp {
	return memoize(m, keyOf("dewarp", deg, angle), func(d imageedit.AutoDetector) *imageedit.Dewarp {
		return d.DetectDewarp(deg, angle)
	}, cloneDewarp)
}

func (m *memoDetector) DetectCrop(deg int, angle float64, dw *imageedit.Dewarp) *imageedit.Crop {
	return memoize(m, keyOf("crop", deg, angle, dw), func(d imageedit.AutoDetector) *imageedit.Crop {
		return d.DetectCrop(deg, angle, dw)
	}, func(c *imageedit.Crop) *imageedit.Crop {
		if c == nil {
			return nil
		}
		v := *c
		return &v
	})
}

func (m *memoDetector) DetectHoles(deg int, angle float64, dw *imageedit.Dewarp) []imageedit.EraseBox {
	return memoize(m, keyOf("holes", deg, angle, dw), func(d imageedit.AutoDetector) []imageedit.EraseBox {
		return d.DetectHoles(deg, angle, dw)
	}, slices.Clone[[]imageedit.EraseBox])
}

func (m *memoDetector) DetectLayout(deg int, want raster.LayoutWant) imageedit.LayoutResult {
	return memoize(m, keyOf("layout", deg, want), func(d imageedit.AutoDetector) imageedit.LayoutResult {
		return d.DetectLayout(deg, want)
	}, func(r imageedit.LayoutResult) imageedit.LayoutResult {
		return imageedit.LayoutResult{Seals: cloneFind(r.Seals), Photos: cloneFind(r.Photos)}
	})
}

// cloneFind 复制一份（框是 nil 还是 nil、空的还是空的：合成按它写 seals: []、photos: []）。
func cloneFind(r imageedit.FindResult) imageedit.FindResult {
	if r.Boxes != nil {
		r.Boxes = append(make([]imageedit.ScoredBox, 0, len(r.Boxes)), r.Boxes...)
	}
	return r
}

func (m *memoDetector) DetectSpine(st imageedit.Settings) bool {
	return memoize(m, keyOf("spine", st.Rotate, st.Deskew, st.Dewarp, st.Erase, st.Crop), func(d imageedit.AutoDetector) bool {
		return d.DetectSpine(st)
	}, same)
}

var _ imageedit.AutoDetector = (*memoDetector)(nil)
