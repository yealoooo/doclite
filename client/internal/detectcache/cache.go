// Package detectcache 是图像处理的自动检测结果的缓存（M17，client/BRIDGE.md"图像处理的操作"）：按"来源 + 测之前的几何
// 参数"记，单页预览、单页保存、批量共用一个，同一个来源、同样的前几个操作，自动测的结果稳定、不重测。操作列表的合成在
// imaging/imageops。
package detectcache

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"doclite/imaging/imageedit"
)

// Cache 留着最近若干个来源的自动检测结果，按"来源 + 测之前的几何参数"记（BRIDGE.md：同一个来源、同样的前几个操作，自动测
// 的结果要稳定；界面每次都发完整的 ops，拖滑块时前面的自动项不重测）。结果很小（角度、框、网格），不留图。可以并发用。
type Cache struct {
	mu      sync.Mutex
	max     int
	order   []string // 最近用的在后
	sources map[string]*sourceCache
}

type sourceCache struct {
	mu   sync.Mutex
	vals map[string]any
}

// NewCache 建一个最多留 max 个来源的缓存。
func NewCache(max int) *Cache {
	return &Cache{max: max, sources: map[string]*sourceCache{}}
}

// Detector 给 d 包一层：测过的（同一个 key、同样的几何参数）直接用上次的结果。key 是来源（项目里的页是文件和原图快照，
// 本机图片是它的编号）；c 为 nil 时就是 d。
func (c *Cache) Detector(key string, d imageedit.Detector) imageedit.Detector {
	if c == nil {
		return d
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	sc := c.sources[key]
	if sc == nil {
		sc = &sourceCache{vals: map[string]any{}}
		c.sources[key] = sc
	} else {
		c.order = slices.DeleteFunc(c.order, func(k string) bool { return k == key })
	}
	c.order = append(c.order, key)
	for len(c.order) > c.max {
		delete(c.sources, c.order[0])
		c.order = c.order[1:]
	}
	return &cachedDetector{sc: sc, d: d}
}

type cachedDetector struct {
	sc *sourceCache
	d  imageedit.Detector
}

// memo 取或算一个结果（同一个来源的检测一个一个做）。
func memo[T any](c *cachedDetector, key string, detect func() T) T {
	c.sc.mu.Lock()
	defer c.sc.mu.Unlock()
	if v, ok := c.sc.vals[key]; ok {
		return v.(T)
	}
	v := detect()
	c.sc.vals[key] = v
	return v
}

func gridKey(dw *imageedit.Dewarp) string {
	if dw == nil {
		return "-"
	}
	raw, _ := json.Marshal(dw)
	return string(raw)
}

type orientResult struct {
	rotate int
	ok     bool
}

type skewResult struct {
	angle float64
	ok    bool
}

func (c *cachedDetector) DetectOrient() (int, bool) {
	r := memo(c, "orient", func() orientResult {
		rot, ok := c.d.DetectOrient()
		return orientResult{rot, ok}
	})
	return r.rotate, r.ok
}

func (c *cachedDetector) DetectDeskew(deg int) (float64, bool) {
	r := memo(c, fmt.Sprintf("deskew/%d", deg), func() skewResult {
		a, ok := c.d.DetectDeskew(deg)
		return skewResult{a, ok}
	})
	return r.angle, r.ok
}

func (c *cachedDetector) DetectDewarp(deg int, angle float64) *imageedit.Dewarp {
	dw := memo(c, fmt.Sprintf("dewarp/%d/%v", deg, angle), func() *imageedit.Dewarp { return c.d.DetectDewarp(deg, angle) })
	if dw == nil {
		return nil
	}
	return &imageedit.Dewarp{Cols: dw.Cols, Rows: dw.Rows, DY: slices.Clone(dw.DY)}
}

func (c *cachedDetector) DetectCrop(deg int, angle float64, dw *imageedit.Dewarp) *imageedit.Crop {
	crop := memo(c, fmt.Sprintf("crop/%d/%v/%s", deg, angle, gridKey(dw)), func() *imageedit.Crop {
		return c.d.DetectCrop(deg, angle, dw)
	})
	if crop == nil {
		return nil
	}
	v := *crop
	return &v
}

func (c *cachedDetector) DetectHoles(deg int, angle float64, dw *imageedit.Dewarp) []imageedit.EraseBox {
	return slices.Clone(memo(c, fmt.Sprintf("holes/%d/%v/%s", deg, angle, gridKey(dw)), func() []imageedit.EraseBox {
		return c.d.DetectHoles(deg, angle, dw)
	}))
}

// DetectSeals 不缓存，直接问 d（M19-3：客户端的引擎环境还没有印章检测器，总是 SealsNoDetector；M19-6 接服务端的检测时再定
// 怎么按原图缓存）。
func (c *cachedDetector) DetectSeals(deg int) imageedit.SealResult { return c.d.DetectSeals(deg) }
