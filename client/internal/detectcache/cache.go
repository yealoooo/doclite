// Package detectcache 是图像处理的自动检测结果的缓存（M17，client/BRIDGE.md"图像处理的操作"）：按"来源 + 测之前的几何
// 参数"记，单页预览、单页保存、批量共用一个，同一个来源、同样的前几个操作，自动测的结果稳定、不重测。操作列表的合成在
// imaging/imageops。
//
// 找印章（M19-6，BRIDGE.md"找印章"）也在这里按原图缓存：要连服务端，同一张原图（同一个转角）只测一次，测不了的不记；本机图片
// 不连服务端（[Cache.SetLocalSeals]）。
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
	// localSeals 不为空时，本机图片找印章一律测不了、原因是它（[Cache.SetLocalSeals]）。
	localSeals string
}

type sourceCache struct {
	mu   sync.Mutex
	vals map[string]any
}

// NewCache 建一个最多留 max 个来源的缓存。
func NewCache(max int) *Cache {
	return &Cache{max: max, sources: map[string]*sourceCache{}}
}

// SetLocalSeals 设本机图片找印章的结果（M19-6）：客户端的引擎环境装了走服务端的印章检测器时，本机图片不连服务端
// （BRIDGE.md"找印章"），找印章一律测不了、原因是 reason，不问检测器。不设（没装印章检测器）时本机图片和项目里的页一样
// 问检测器（得到"没有检测器"，照 M18）。在开始用之前设。
func (c *Cache) SetLocalSeals(reason string) {
	c.mu.Lock()
	c.localSeals = reason
	c.mu.Unlock()
}

// Detector 给 d 包一层：测过的（同一个 key、同样的几何参数）直接用上次的结果。key 是来源（项目里的页是文件和原图快照，
// 本机图片是它的编号；本机图片用 [Cache.LocalDetector]）；c 为 nil 时就是 d。
func (c *Cache) Detector(key string, d imageedit.Detector) imageedit.Detector {
	return c.detector(key, d, false)
}

// LocalDetector 同 Detector，来源是本机图片（M19-6：找印章不连服务端，见 [Cache.SetLocalSeals]）。
func (c *Cache) LocalDetector(key string, d imageedit.Detector) imageedit.Detector {
	return c.detector(key, d, true)
}

func (c *Cache) detector(key string, d imageedit.Detector, local bool) imageedit.Detector {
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
	cd := &cachedDetector{sc: sc, d: d}
	if local {
		cd.noSeals = c.localSeals
	}
	return cd
}

type cachedDetector struct {
	sc *sourceCache
	d  imageedit.Detector
	// noSeals 不为空时找印章不问 d，直接测不了、原因是它（本机图片）。
	noSeals string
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

// DetectSeals 找印章（M19-6）：按来源（原图）+ 送去的图的转角记，只记测成了的（有章、没有章）；测不了（unavailable）、没有
// 检测器的不记，下一次再问。转角在键里：版面模型要正的图，同一张原图按不同的转角送过去结果可能略有不同（BRIDGE.md"找印章"的
// 实现说明）。本机图片（noSeals）不问检测器。同一个来源的检测一个一个做，所以预览、保存、批量同时要同一页的章框时只问一次。
func (c *cachedDetector) DetectSeals(deg int) imageedit.SealResult {
	if c.noSeals != "" {
		return imageedit.SealResult{Status: imageedit.SealsUnavailable, Reason: c.noSeals}
	}
	key := fmt.Sprintf("seals/%d", deg)
	c.sc.mu.Lock()
	defer c.sc.mu.Unlock()
	if v, ok := c.sc.vals[key]; ok {
		return cloneSeals(v.(imageedit.SealResult))
	}
	r := c.d.DetectSeals(deg)
	if r.Status == imageedit.SealsDetected {
		c.sc.vals[key] = cloneSeals(r)
	}
	return r
}

// cloneSeals 复制一份（改返回的框不影响缓存；没有章时仍是空的、不是 nil：合成时写 seals: []）。
func cloneSeals(r imageedit.SealResult) imageedit.SealResult {
	if r.Boxes != nil {
		r.Boxes = append(make([]imageedit.SealBox, 0, len(r.Boxes)), r.Boxes...)
	}
	return r
}
