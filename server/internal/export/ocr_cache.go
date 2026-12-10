package export

import (
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"doclite/imaging/ocr"
	"doclite/server/internal/export/bundle"
)

// 双层 PDF 的识别结果缓存（用户 2026-12-10：不进数据库，放 server 本机磁盘，只留热数据；docs/design-models-ocr.md 6.5）。
//
//   - 位置：TMP_DIR/ocr-cache/<识别版本>/<sha256 前两位>/<sha256>.json.gz，一页内容一个文件，只存有字、没字的结果（识别失败的不存，
//     下次导出重认）；
//   - 用到（导出时命中）就把文件的修改时间改成现在；每次双层 PDF 导出完把总大小降到上限（OCR_CACHE_MB，默认 500）以下，
//     从最久没用到的删起（按占的磁盘块算；这个进程从启动起没存过新的就不用看）；上限为 0 时不缓存，启动时删掉已有的；
//   - 缓存丢了、删了、换了版本只是下次导出重认，结果一样。

// OCRCacheDir 是 TMP_DIR 下识别结果缓存的目录（启动时不清）。
func OCRCacheDir(tmpRoot string) string { return filepath.Join(tmpRoot, "ocr-cache") }

// ocrCache 是识别结果的磁盘缓存。
type ocrCache struct {
	dir     string
	max     int64 // 字节；<= 0 时不缓存
	log     *slog.Logger
	mu      sync.Mutex  // trim 一次一个
	changed atomic.Bool // 上次 trim 以后存过新的（启动时为 true：上限可能调小了）
}

// newOCRCache 建缓存；上限为 0（不缓存）时删掉以前留下的。
func newOCRCache(dir string, max int64, log *slog.Logger) *ocrCache {
	c := &ocrCache{dir: dir, max: max, log: log}
	c.changed.Store(true)
	if max <= 0 {
		if err := os.RemoveAll(dir); err != nil {
			log.Warn("导出：不缓存识别结果，删以前的缓存失败", "dir", dir, "error", err)
		}
	}
	return c
}

// ocrLine 是缓存文件里的一行。
type ocrLine struct {
	Q        [8]float64 `json:"q"`           // 四个角：x0,y0,…,x3,y3（沿阅读方向的左上、右上、右下、左下，像素，一位小数）
	T        string     `json:"t"`           // 文字
	S        int        `json:"s"`           // 把握 × 100
	C        []int      `json:"c"`           // 每个字沿 q0→q1 方向的边界（千分位，字数 + 1 个）
	Vertical bool       `json:"v,omitempty"` // 竖排
}

// ocrPage 是缓存文件的内容：一页的识别结果。
type ocrPage struct {
	Status   bundle.TextStatus `json:"status"` // text（有字）或 empty（没字）
	Width    int               `json:"w"`      // 坐标系：存着的图按 EXIF 转正后的全尺寸
	Height   int               `json:"h"`
	Rotation int               `json:"rotation"` // 内容要顺时针转多少度才正（识别前临时转正，存着的图不动）
	Lines    []ocrLine         `json:"lines"`    // 按阅读顺序
}

// round1 保留一位小数（像素）。
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// pageOf 是识别结果存进缓存的样子。
func pageOf(res *ocr.Result) *ocrPage {
	lines := make([]ocrLine, 0, len(res.Lines))
	for _, l := range res.Lines {
		var q [8]float64
		for i, p := range l.Quad {
			q[2*i], q[2*i+1] = round1(p[0]), round1(p[1])
		}
		lines = append(lines, ocrLine{Q: q, T: l.Text, S: int(math.Round(l.Score * 100)), C: l.Bounds, Vertical: l.Vertical})
	}
	return &ocrPage{Status: statusOf(res), Width: res.Width, Height: res.Height, Rotation: res.Rotation, Lines: lines}
}

// statusOf 是识别结果的状态：有字（至少一个不是空白的字）或没字。
func statusOf(res *ocr.Result) bundle.TextStatus {
	for _, l := range res.Lines {
		if strings.TrimSpace(l.Text) != "" {
			return bundle.TextOK
		}
	}
	return bundle.TextEmpty
}

// text 是这一页的文字层。
func (p *ocrPage) text() bundle.PageText {
	pt := bundle.PageText{Status: p.Status, Width: p.Width, Height: p.Height}
	for _, l := range p.Lines {
		var quad [4][2]float64
		for i := range quad {
			quad[i] = [2]float64{l.Q[2*i], l.Q[2*i+1]}
		}
		pt.Lines = append(pt.Lines, bundle.TextLine{Quad: quad, Text: l.T, Bounds: l.C})
	}
	return pt
}

func (c *ocrCache) path(engine string, sha [32]byte) string {
	h := hex.EncodeToString(sha[:])
	return filepath.Join(c.dir, url.PathEscape(engine), h[:2], h+".json.gz")
}

// touch：缓存里有这一页时把它记成刚用到，返回 true。
func (c *ocrCache) touch(engine string, sha [32]byte) bool {
	if c.max <= 0 {
		return false
	}
	now := time.Now()
	return os.Chtimes(c.path(engine, sha), now, now) == nil
}

// get 读一页（没有、读不了时 ok 为 false；读不了的删掉）。
func (c *ocrCache) get(engine string, sha [32]byte) (bundle.PageText, bool) {
	if c.max <= 0 {
		return bundle.PageText{}, false
	}
	path := c.path(engine, sha)
	f, err := os.Open(path)
	if err != nil {
		return bundle.PageText{}, false
	}
	defer f.Close()
	var p ocrPage
	zr, err := gzip.NewReader(f)
	if err == nil {
		var data []byte
		if data, err = io.ReadAll(zr); err == nil { // 读到底才核对 gzip 的校验和
			err = json.Unmarshal(data, &p)
		}
	}
	if err != nil || (p.Status != bundle.TextOK && p.Status != bundle.TextEmpty) || p.Width <= 0 || p.Height <= 0 {
		c.log.Warn("导出：识别结果缓存文件坏了，删掉重认", "path", path, "error", err)
		_ = os.Remove(path)
		return bundle.PageText{}, false
	}
	return p.text(), true
}

// put 存一页（先写临时文件再改名，几个导出同时存同一页也不会读到半个文件）；存不下只记日志。
func (c *ocrCache) put(engine string, sha [32]byte, p *ocrPage) {
	if c.max <= 0 {
		return
	}
	path := c.path(engine, sha)
	if err := writeGzipJSON(path, p); err != nil {
		c.log.Warn("导出：存识别结果缓存失败（下次导出重认）", "path", path, "error", err)
		return
	}
	c.changed.Store(true)
}

func writeGzipJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), tmpPrefix+"*")
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	err = json.NewEncoder(zw).Encode(v)
	if err == nil {
		err = zw.Close()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// tmpPrefix 是还在写的缓存文件（写完改名）；staleTmp 以后还在的是进程被强杀留下的。
const (
	tmpPrefix = ".tmp-"
	staleTmp  = time.Hour
)

// diskSize 是文件占的磁盘大小（按 4 KiB 的块取整：小文件也占一整块）。
func diskSize(n int64) int64 { return (n + 4095) &^ 4095 }

// trim 把缓存的总大小降到上限以下，从最久没用到（修改时间最早）的删起；上次 trim 以后没存过新的不用看。
// 还在写的临时文件不算、不删，留下超过 staleTmp 的删掉。
func (c *ocrCache) trim() {
	if c.max <= 0 || !c.changed.Swap(false) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	type entry struct {
		path string
		size int64
		mod  time.Time
	}
	var all []entry
	var total int64
	_ = filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), tmpPrefix) {
			if time.Since(info.ModTime()) > staleTmp {
				_ = os.Remove(path)
			}
			return nil
		}
		all = append(all, entry{path, diskSize(info.Size()), info.ModTime()})
		total += diskSize(info.Size())
		return nil
	})
	if total <= c.max {
		return
	}
	slices.SortFunc(all, func(a, b entry) int { return a.mod.Compare(b.mod) })
	removed := 0
	for _, e := range all {
		if total <= c.max {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
			removed++
		}
	}
	c.log.Info("导出：识别结果缓存超过上限，删掉最久没用到的", "removed", removed, "size_kb", total>>10, "max_mb", c.max>>20)
}
