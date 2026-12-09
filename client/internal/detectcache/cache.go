// Package detectcache 是图像处理的自动检测结果的缓存（client/BRIDGE.md"图像处理的操作"）：按"来源 + 测之前的几何
// 参数"记，单页预览、单页保存、批量共用一个，同一个来源、同样的前几个操作，自动测的结果稳定、不重测。操作列表的合成在
// imaging/imageops。
//
// 找印章（BRIDGE.md"找印章"）、找照片也在这里按原图缓存：要连服务端，同一张原图（同一个转角）只测一次；测不了的
// 只记 [unavailableTTL]（服务器卡住时拖滑块、改档、撤销不用每次都等），登录、退出、换服务器时作废（[Cache.Forget]）；
// 问服务端时不占着这个来源的锁，同时要同一样的等同一次的结果。本机图片不连服务端（[Cache.SetLocal]）。合成时找书脊阴影
// 按"来源 + 生成到书脊阴影之前的参数"记。
package detectcache

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/raster"
)

// unavailableTTL：找印章、照片测不了的结果按来源记这么久，期间同一页再要直接给它，不再问服务端。30 秒：一次编辑里接着拖滑块、
// 换档、撤销都在这里面（每次都问的话，服务器卡住、模型出错时每次都要等到超时、重新上传）；过了再问，服务器好了就好了（印章增强
// 测不了时用户隔一会儿再点一次就是重新问）。
const unavailableTTL = 30 * time.Second

// Cache 留着最近若干个来源的自动检测结果，按"来源 + 测之前的几何参数"记（BRIDGE.md：同一个来源、同样的前几个操作，自动测
// 的结果要稳定；界面每次都发完整的 ops，拖滑块时前面的自动项不重测）。结果很小（角度、框、网格），不留图。可以并发用。
type Cache struct {
	mu      sync.Mutex
	max     int
	order   []string // 最近用的在后
	sources map[string]*sourceCache
	// local 不为空时，本机图片找印章、照片一律测不了、原因是它（[Cache.SetLocal]）。
	local localReasons
	// gen 是 [Cache.Forget] 的次数：记着的测不了的结果是更早的就不算。
	gen uint64
	now func() time.Time
	// onWait（测试用，可为 nil）：一次版面检测要等别人正在做的那一次时，开始等之前调用。
	onWait func()
}

// localReasons 是本机图片找印章、照片测不了的原因。
type localReasons struct{ seals, photos string }

type sourceCache struct {
	mu   sync.Mutex
	vals map[string]any
	// flights 是正在问服务端的版面检测（键同 vals：seals/转角、photos/转角）：同时要同一样的等它的结果，不再问一次。
	flights map[string]*layoutFlight
}

// layoutFlight 是一次正在做的版面检测：做完关 done，结果在 res。
type layoutFlight struct {
	done chan struct{}
	res  imageedit.LayoutResult
}

// layoutEntry 是记着的一样东西（印章或照片）的结果：测成了的一直留着；测不了的到 until 为止、而且是第 gen 次 Forget 之后记的才算。
type layoutEntry struct {
	res   imageedit.FindResult
	until time.Time
	gen   uint64
}

// New 建一个最多留 max 个来源的缓存。
func New(max int) *Cache {
	return &Cache{max: max, sources: map[string]*sourceCache{}, now: time.Now}
}

// SetLocal 设本机图片找印章、照片的结果：客户端的引擎环境装了走服务端的版面检测器时，本机图片不连服务端
// （BRIDGE.md"找印章""找照片"），一律测不了、原因是 seals、photos（照片的不给人看），不问检测器。不设（没装检测器）时本机图片和
// 项目里的页一样问检测器（得到"没有检测器"，印章增强按颜色）。在开始用之前设。
func (c *Cache) SetLocal(seals, photos string) {
	c.mu.Lock()
	c.local = localReasons{seals, photos}
	c.mu.Unlock()
}

// Forget 作废记着的测不了的结果（登录、退出、换服务器时：之后再要就重新问服务端）。测成了的照旧留着。
func (c *Cache) Forget() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gen++
	c.mu.Unlock()
}

// fresh 是 e 现在还算不算：测成了的一直算，测不了的要没过期、没被 Forget 作废。
func (c *Cache) fresh(e layoutEntry) bool {
	if e.res.Status == imageedit.FindDetected {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return e.gen == c.gen && c.now().Before(e.until)
}

// unavailableEntry 是现在记下的一个测不了的结果。
func (c *Cache) unavailableEntry(r imageedit.FindResult) layoutEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return layoutEntry{res: r, until: c.now().Add(unavailableTTL), gen: c.gen}
}

// PageKey、LocalKey 是来源的键：项目里的页是文件和原图快照，本机图片是它的编号。单页预览、保存、批量用同一个键，
// 才共用测过的结果。
func PageKey(fileID, base string) string { return fileID + "/" + base }

func LocalKey(localID string) string { return "local/" + localID }

// Detector 给 d 包一层：测过的（同一个 key、同样的几何参数）直接用上次的结果。key 是来源（[PageKey]；本机图片用
// [Cache.LocalDetector]）；c 为 nil 时就是 d。
func (c *Cache) Detector(key string, d imageedit.AutoDetector) imageedit.AutoDetector {
	return c.detector(key, d, false)
}

// LocalDetector 同 Detector，来源是本机图片（找印章、照片不连服务端，见 [Cache.SetLocal]）。
func (c *Cache) LocalDetector(key string, d imageedit.AutoDetector) imageedit.AutoDetector {
	return c.detector(key, d, true)
}

func (c *Cache) detector(key string, d imageedit.AutoDetector, local bool) imageedit.AutoDetector {
	if c == nil {
		return d
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	sc := c.sources[key]
	if sc == nil {
		sc = &sourceCache{vals: map[string]any{}, flights: map[string]*layoutFlight{}}
		c.sources[key] = sc
	} else {
		c.order = slices.DeleteFunc(c.order, func(k string) bool { return k == key })
	}
	c.order = append(c.order, key)
	for len(c.order) > c.max {
		delete(c.sources, c.order[0])
		c.order = c.order[1:]
	}
	cd := &cachedDetector{cache: c, sc: sc, d: d}
	if local {
		cd.local = c.local
	}
	return cd
}

type cachedDetector struct {
	cache *Cache
	sc    *sourceCache
	d     imageedit.AutoDetector
	// local 不为空时找印章、照片不问 d，直接测不了、原因是它（本机图片）。
	local localReasons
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

// DetectLayout 找印章、照片：按来源（原图）+ 送去的图的转角各自记。测成了的（有、没有）一直留着；测不了的留
// [unavailableTTL]（[Cache.Forget] 时作废）；没有检测器的不记。没记着的几样一次问 d（一个请求），问的时候不占着这个来源的锁
// （别的检测照常做），同时要同一样的等这一次的结果。转角在键里：版面模型要正的图，同一张原图按不同的转角送过去结果可能略有不同
// （BRIDGE.md"找印章"的实现说明）。本机图片（local）不问检测器。
func (c *cachedDetector) DetectLayout(deg int, want raster.LayoutWant) imageedit.LayoutResult {
	var out imageedit.LayoutResult
	if c.local != (localReasons{}) {
		if want.Seals {
			out.Seals = imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: c.local.seals}
		}
		if want.Photos {
			out.Photos = imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: c.local.photos}
		}
		return out
	}
	parts := []*layoutPart{
		{want: want.Seals, key: fmt.Sprintf("seals/%d", deg), res: &out.Seals,
			pick: func(r imageedit.LayoutResult) imageedit.FindResult { return r.Seals }},
		{want: want.Photos, key: fmt.Sprintf("photos/%d", deg), res: &out.Photos,
			pick: func(r imageedit.LayoutResult) imageedit.FindResult { return r.Photos }},
	}
	c.sc.mu.Lock()
	mine := c.claimLayoutLocked(parts)
	c.sc.mu.Unlock()
	if mine != nil {
		c.askLayout(deg, parts, mine)
	}
	if c.cache.onWait != nil && slices.ContainsFunc(parts, func(p *layoutPart) bool { return p.wait != nil }) {
		c.cache.onWait()
	}
	for _, p := range parts {
		if p.wait != nil {
			<-p.wait.done
			*p.res = cloneFind(p.pick(p.wait.res))
		}
	}
	return out
}

// layoutPart 是 DetectLayout 里的一样（印章或照片）：要不要、键、结果放哪、从一次检测的结果里取哪一样、这次要不要问检测器、
// 要等的别人正在做的那次。
type layoutPart struct {
	want bool
	key  string
	res  *imageedit.FindResult
	pick func(imageedit.LayoutResult) imageedit.FindResult
	ask  bool
	wait *layoutFlight
}

// claimLayoutLocked（持 c.sc.mu）看 parts 里要的几样：记着的直接填结果；别人正在问的记下要等的那次；其余的这次去问
// （ask），登记成同一次检测返回（都不用问时返回 nil）。
func (c *cachedDetector) claimLayoutLocked(parts []*layoutPart) *layoutFlight {
	sc := c.sc
	var mine *layoutFlight
	for _, p := range parts {
		if !p.want {
			continue
		}
		if v, ok := sc.vals[p.key]; ok && c.cache.fresh(v.(layoutEntry)) {
			*p.res = cloneFind(v.(layoutEntry).res)
		} else if f := sc.flights[p.key]; f != nil {
			p.wait = f
		} else {
			if mine == nil {
				mine = &layoutFlight{done: make(chan struct{})}
			}
			p.ask = true
			sc.flights[p.key] = mine
		}
	}
	return mine
}

// askLayout 一次问检测器 parts（[印章, 照片]）里要问的几样（不占着这个来源的锁），填结果、按 DetectLayout 的规则记下，再让等这一次
// （mine）的接着做。
func (c *cachedDetector) askLayout(deg int, parts []*layoutPart, mine *layoutFlight) {
	sc := c.sc
	r := c.d.DetectLayout(deg, raster.LayoutWant{Seals: parts[0].ask, Photos: parts[1].ask})
	mine.res = r
	sc.mu.Lock()
	for _, p := range parts {
		if !p.ask {
			continue
		}
		got := p.pick(r)
		*p.res = cloneFind(got)
		delete(sc.flights, p.key)
		switch got.Status {
		case imageedit.FindDetected:
			sc.vals[p.key] = layoutEntry{res: cloneFind(got)}
		case imageedit.FindUnavailable:
			sc.vals[p.key] = c.cache.unavailableEntry(cloneFind(got))
		}
	}
	sc.mu.Unlock()
	close(mine.done)
}

// DetectSpine 找书脊阴影：按生成到书脊阴影之前的几何参数（旋转、纠斜、弯曲矫正、擦除、裁剪）记。
func (c *cachedDetector) DetectSpine(st imageedit.Settings) bool {
	raw, _ := json.Marshal(struct {
		Rotate int
		Deskew *imageedit.Deskew
		Dewarp *imageedit.Dewarp
		Erase  []imageedit.EraseBox
		Crop   *imageedit.Crop
	}{st.Rotate, st.Deskew, st.Dewarp, st.Erase, st.Crop})
	return memo(c, "spine/"+string(raw), func() bool { return c.d.DetectSpine(st) })
}

// cloneFind 复制一份（改返回的框不影响缓存；没有时仍是空的、不是 nil：合成时写 seals: []、photos: []）。
func cloneFind(r imageedit.FindResult) imageedit.FindResult {
	if r.Boxes != nil {
		r.Boxes = append(make([]imageedit.ScoredBox, 0, len(r.Boxes)), r.Boxes...)
	}
	return r
}
