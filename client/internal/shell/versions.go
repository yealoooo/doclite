package shell

// M22-2：版本对比的三个命令（能力 imageops）（约定见 client/BRIDGE.md"版本对比"）：
//   - imageops_history、imageops_compare：每次现读 GET snapshots（带会话，读到的记进来源记录），按参数比（imaging/imageops），不取图；
//   - imageops_diff：同 imageops_compare，再取两版的图（本机缓存，没有就下载；整张解码超过内存预算的用切块里合适的一层），缩到约
//     400 万像素按 imaging/versions 比，每处配上可能是哪一步（versions.Explain）。算过的两版记最近 keepDiffs 对，换服务器、退出登录、
//     换了用户时清掉。和预览、保存共用内存预算（按预算排队），不占"同时只做一个"（busy）。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/imaging/imageedit"
	"doclite/imaging/raster"
	"doclite/imaging/versions"
)

// keepDiffs：记住最近几对算过的差异。
const keepDiffs = 16

func (s *Shell) registerVersionCommands() {
	handle(s, "imageops_history", func(ctx context.Context, a struct {
		FileID string `json:"fileId"`
	}) (any, error) {
		vs, err := s.readVersions(ctx, a.FileID)
		if err != nil {
			return nil, err
		}
		h, err := versions.History(vs.list)
		if err != nil {
			return nil, versionsError(err)
		}
		return h, nil
	})

	handle(s, "imageops_compare", func(ctx context.Context, a versionPair) (any, error) {
		_, info, err := s.compareVersions(ctx, a)
		if err != nil {
			return nil, err
		}
		return info, nil
	})

	handle(s, "imageops_diff", func(ctx context.Context, a versionPair) (any, error) {
		started := time.Now()
		vs, info, err := s.compareVersions(ctx, a)
		if err != nil {
			return nil, err
		}
		if !info.Aligned {
			return nil, editErr(proxy.KindInvalidRequest, "not_aligned", "两版不是同一张原图修出来的（重扫、复制来的），对不齐，不能算差异")
		}
		res, cached, err := s.ops.diffs.do(ctx, info.Left.SnapshotID+"/"+info.Right.SnapshotID, func() (*versions.CompareDiff, error) {
			return s.computeDiff(vs.fileID, info, vs.dpi[info.Right.SnapshotID])
		})
		if err != nil {
			return nil, err
		}
		out := *res
		out.Cached, out.ElapsedMS = cached, time.Since(started).Milliseconds()
		if !cached {
			s.log.Info("版本对比：算了差异", "file_id", vs.fileID, "left", info.Left.VersionNo, "right", info.Right.VersionNo,
				"regions", len(out.Regions), "ms", out.ElapsedMS)
		}
		return &out, nil
	})
}

// versionPair 是 imageops_compare、imageops_diff 的参数。
type versionPair struct {
	FileID string `json:"fileId"`
	Left   string `json:"left"`
	Right  string `json:"right"`
}

// pageVersions 是现读的一页的全部版本。
type pageVersions struct {
	fileID string
	list   []versions.Version
	dpi    map[string]int // 快照 id → DPI（没有为 0）
}

// readVersions 带会话现读一页的全部版本（GET snapshots，读到的记进来源记录，取图要用）。
func (s *Shell) readVersions(ctx context.Context, fileID string) (*pageVersions, error) {
	fid := strings.ToLower(fileID)
	if _, err := uuid.Parse(fid); err != nil {
		return nil, proxy.InvalidRequest("文件 id 不对")
	}
	server := s.proxy.Server()
	if server == "" {
		return nil, proxy.NotConfigured()
	}
	if s.edit.batch == nil {
		return nil, proxy.InternalDetail("批量修图不可用", s.edit.batchErr)
	}
	snaps, err := s.edit.batch.Snapshots(ctx, server, fid)
	if err != nil {
		return nil, snapshotsError(ctx, err)
	}
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.ToLower(*p)
	}
	num := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	out := &pageVersions{fileID: fid, dpi: map[string]int{}}
	for _, sn := range snaps.Snapshots {
		id := strings.ToLower(sn.SnapshotID)
		out.list = append(out.list, versions.Version{SnapshotID: id, VersionNo: sn.VersionNo, Type: sn.SnapshotType,
			Base: deref(sn.BaseSnapshotID), Parent: deref(sn.ParentSnapshotID), Width: num(sn.WidthPx), Height: num(sn.HeightPx),
			EditOps: sn.EditOps})
		out.dpi[id] = num(sn.DPI)
	}
	return out, nil
}

// compareVersions 是 imageops_compare：现读版本、比参数。
func (s *Shell) compareVersions(ctx context.Context, a versionPair) (*pageVersions, *versions.CompareInfo, error) {
	left, right := strings.ToLower(a.Left), strings.ToLower(a.Right)
	if _, err := uuid.Parse(left); err != nil {
		return nil, nil, proxy.InvalidRequest("left 不对（要是快照 id）")
	}
	if _, err := uuid.Parse(right); err != nil {
		return nil, nil, proxy.InvalidRequest("right 不对（要是快照 id）")
	}
	vs, err := s.readVersions(ctx, a.FileID)
	if err != nil {
		return nil, nil, err
	}
	info, err := versions.Compare(vs.list, left, right)
	if err != nil {
		return nil, nil, versionsError(err)
	}
	return vs, info, nil
}

// versionsError 把比参数的错误换成给页面的。
func versionsError(err error) error {
	var ie *imageedit.Error
	switch {
	case errors.Is(err, versions.ErrVersionNotFound):
		return editErr(proxy.KindInvalidRequest, "not_found", "left、right 要是这一页的版本")
	case errors.As(err, &ie):
		return editErr(proxy.KindInvalidRequest, ie.Code, ie.Msg)
	}
	return proxy.InternalDetail("比版本出错", err)
}

// computeDiff 取两版的图、比、配上可能是哪一步（不跟页面的调用一起取消：算完记下，再问直接给）。dpi 是右边那版的 DPI。
func (s *Shell) computeDiff(fid string, info *versions.CompareInfo, dpi int) (res *versions.CompareDiff, err error) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("比差异时出错", "file_id", fid, "panic", r)
			res, err = nil, proxy.Internal("比差异时出错（详情见客户端日志）")
		}
	}()
	if info.Left.SnapshotID == info.Right.SnapshotID {
		return versions.Explain(info, versions.Changes{}), nil // 同一版：没有差异
	}
	ctx, cancel := context.WithTimeout(context.Background(), editTimeout)
	defer cancel()
	lg, rg := info.Geometries()
	lw, lh := lg.Size()
	rw, rh := rg.Size()
	scale := versions.DiffScale(lw, lh, rw, rh)
	var sides [2]versions.DiffSide
	var errs [2]error
	var wg sync.WaitGroup
	for i, side := range []struct {
		sid string
		geo *imageedit.Geometry
	}{{info.Left.SnapshotID, lg}, {info.Right.SnapshotID, rg}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sides[i], errs[i] = s.loadDiffSide(ctx, fid, side.sid, side.geo, scale)
		}()
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	r := sides[1].Img
	need := versions.DiffMemory(r.W, r.H)
	if need > s.memory.Limit() {
		return nil, editErr(proxy.KindInvalidRequest, imageedit.CodeTooLarge, "这两版太大，不能在本机比差异")
	}
	if err := s.memory.Acquire(ctx, need); err != nil {
		return nil, editErr(proxy.KindInvalidRequest, "canceled", "已取消或超时")
	}
	found := versions.Diff(sides[0], sides[1], dpi)
	s.memory.Release(need)
	return versions.Explain(info, found), nil
}

// loadDiffSide 取一版的图、按 scale 缩成灰度。整张解码超过内存预算时用切块里合适的一层（imagecache.WithTileLevel）。
func (s *Shell) loadDiffSide(ctx context.Context, fid, sid string, g *imageedit.Geometry, scale float64) (versions.DiffSide, error) {
	ow, oh := g.Size()
	tw, th := versions.DiffSize(ow, oh, scale)
	orig, ok, err := s.images.FetchOriginal(ctx, fid, sid)
	if !ok {
		return versions.DiffSide{}, editErr(proxy.KindInvalidRequest, "source_unavailable",
			"这一版的图取不到（存储停用、地址生成不了，或不在客户端的来源记录里）")
	}
	if err != nil {
		return versions.DiffSide{}, diffSourceError(err)
	}
	defer orig.Release()
	src, err := s.engine.Open(orig.Path)
	if err != nil {
		return versions.DiffSide{}, editError(err)
	}
	if src.Info.Width != ow || src.Info.Height != oh {
		s.log.Warn("版本对比：图的尺寸和参数算出的不一样", "snapshot_id", sid, "image", fmt.Sprintf("%d×%d", src.Info.Width,
			src.Info.Height), "geometry", fmt.Sprintf("%d×%d", ow, oh))
	}
	if src.ScaledMemory(tw, th) <= s.engine.MemoryLimit() {
		img, err := versions.LoadScaled(ctx, src, tw, th)
		if err != nil {
			return versions.DiffSide{}, editError(err)
		}
		return versions.DiffSide{DiffImage: img, Geo: g}, nil
	}
	var img versions.DiffImage
	ok, err = s.images.WithTileLevel(ctx, fid, sid, tw, th, func(w, h int, pix []byte) {
		img = versions.ScaleForDiff(&raster.Raster{W: w, H: h, Ch: 1, Pix: pix}, tw, th)
	})
	switch {
	case !ok:
		return versions.DiffSide{}, editErr(proxy.KindInvalidRequest, "source_unavailable", "这一版的图取不到（不在客户端的来源记录里）")
	case err != nil:
		return versions.DiffSide{}, diffSourceError(err)
	}
	s.log.Info("版本对比：大图用切块的一层", "snapshot_id", sid, "size", fmt.Sprintf("%d×%d", img.Img.W, img.Img.H))
	return versions.DiffSide{DiffImage: img, Geo: g}, nil
}

// diffSourceError：取图的错误。取不到（存储连不上、地址过期、内容对不上）是 source_unavailable，太大是 too_large，其余同修图。
func diffSourceError(err error) error {
	var oe *imagecache.OriginalError
	if errors.As(err, &oe) && (oe.Status == http.StatusBadGateway || oe.Status == http.StatusServiceUnavailable) {
		return editErr(proxy.KindInvalidRequest, "source_unavailable", "这一版的图取不到："+oe.Message)
	}
	return editError(err)
}

// diffCache 是算过的差异（最近 keepDiffs 对，新的在前）和正在算的（同一对同时只算一次）。
type diffCache struct {
	mu      sync.Mutex
	gen     uint64 // clear 一次加一：清掉之前开始算的不再记下
	entries []diffEntry
	flights map[string]*diffFlight
}

type diffEntry struct {
	key string
	res *versions.CompareDiff
}

type diffFlight struct {
	done chan struct{}
	res  *versions.CompareDiff
	err  error
}

// clear 清掉记下的（换服务器、退出登录、换了用户）。
func (c *diffCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.entries = nil
}

// do 是记下的那一对（cached 为 true），没有就算（同一对正在算时等它）。ctx 先取消时返回 canceled，算的照样算完、记下。
func (c *diffCache) do(ctx context.Context, key string, compute func() (*versions.CompareDiff, error)) (
	res *versions.CompareDiff, cached bool, err error) {
	c.mu.Lock()
	for i, e := range c.entries {
		if e.key == key {
			copy(c.entries[1:i+1], c.entries[:i])
			c.entries[0] = e
			c.mu.Unlock()
			return e.res, true, nil
		}
	}
	f := c.flights[key]
	if f == nil {
		if c.flights == nil {
			c.flights = map[string]*diffFlight{}
		}
		f = &diffFlight{done: make(chan struct{})}
		c.flights[key] = f
		gen := c.gen
		go func() {
			res, err := compute()
			c.mu.Lock()
			delete(c.flights, key)
			if err == nil && c.gen == gen {
				c.entries = append([]diffEntry{{key: key, res: res}}, c.entries...)
				if len(c.entries) > keepDiffs {
					c.entries = c.entries[:keepDiffs]
				}
			}
			f.res, f.err = res, err
			c.mu.Unlock()
			close(f.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return f.res, false, f.err
	case <-ctx.Done():
		return nil, false, editErr(proxy.KindInvalidRequest, "canceled", "已取消")
	}
}
