package export

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"doclite/imaging/ocr"
	"doclite/server/internal/export/bundle"
)

// 存进缓存的写法：四个角摊平、一位小数，只存写文字层要的（不存把握、竖排、转正的角度；以前存了的文件照样读）；有字、没字按有没有
// 不是空白的字分。
func TestOCRPage(t *testing.T) {
	res := &ocr.Result{Width: 10, Height: 20, Rotation: 90, Lines: []ocr.Line{
		{Quad: [4][2]float64{{1.04, 2.06}, {9, 2}, {9, 5}, {1, 5}}, Text: "档案", Score: 0.987, Bounds: []int{0, 500, 1000}},
		{Quad: [4][2]float64{{0, 0}, {0, 8}, {-2, 8}, {-2, 0}}, Text: "竖", Score: 0.5, Bounds: []int{0, 1000}, Vertical: true},
	}}
	b, err := json.Marshal(pageOf(res))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"status":"text","w":10,"h":20,"lines":[{"q":[1,2.1,9,2,9,5,1,5],"t":"档案","c":[0,500,1000]},` +
		`{"q":[0,0,0,8,-2,8,-2,0],"t":"竖","c":[0,1000]}]}`
	if string(b) != want {
		t.Fatalf("缓存：%s", b)
	}
	old := `{"status":"text","w":10,"h":20,"rotation":90,"lines":[{"q":[1,2.1,9,2,9,5,1,5],"t":"档案","s":99,"c":[0,500,1000]},` +
		`{"q":[0,0,0,8,-2,8,-2,0],"t":"竖","s":50,"c":[0,1000],"v":true}]}`
	var p ocrPage
	if err := json.Unmarshal([]byte(old), &p); err != nil || p.text().Width != 10 || len(p.text().Lines) != 2 {
		t.Fatalf("以前的缓存文件：%v %+v", err, p)
	}
	if statusOf(res) != bundle.TextOK || statusOf(&ocr.Result{Lines: []ocr.Line{{Text: " "}}}) != bundle.TextEmpty ||
		statusOf(&ocr.Result{}) != bundle.TextEmpty {
		t.Fatal("有字、没字分错了")
	}
}

func testCache(t *testing.T, max int64) *ocrCache {
	return newOCRCache(t.TempDir(), max, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// 存了能读回来；坏文件当没有并删掉；上限为 0 时不存，以前留下的删掉。
func TestOCRCacheGetPut(t *testing.T) {
	c := testCache(t, 1<<20)
	sha := [32]byte{1}
	if _, ok := c.get("v/1", sha); ok || c.touch("v/1", sha) {
		t.Fatal("空缓存不该有")
	}
	res := &ocr.Result{Width: 10, Height: 20, Lines: []ocr.Line{{Quad: [4][2]float64{{1, 1}, {9, 1}, {9, 5}, {1, 5}}, Text: "档", Bounds: []int{0, 1000}}}}
	c.put("v/1", sha, pageOf(res))
	pt, ok := c.get("v/1", sha)
	if !ok || pt.Status != bundle.TextOK || pt.Width != 10 || len(pt.Lines) != 1 || pt.Lines[0].Text != "档" || !c.touch("v/1", sha) {
		t.Fatalf("读回来：%+v %v", pt, ok)
	}
	if _, ok := c.get("v/2", sha); ok {
		t.Fatal("别的识别版本不该用")
	}
	if err := os.WriteFile(c.path("v/1", sha), []byte("坏了"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.get("v/1", sha); ok {
		t.Fatal("坏文件不该读出来")
	}
	if _, err := os.Stat(c.path("v/1", sha)); !os.IsNotExist(err) {
		t.Fatal("坏文件该删掉")
	}
	c.put("v/1", sha, pageOf(res))
	off := newOCRCache(c.dir, 0, c.log)
	if _, err := os.Stat(c.dir); !os.IsNotExist(err) {
		t.Fatal("上限为 0 时以前的缓存该删掉")
	}
	off.put("v/1", sha, pageOf(res))
	if _, ok := off.get("v/1", sha); ok {
		t.Fatal("上限为 0 时不缓存")
	}
}

// 超过上限时从最久没用到的删起（按占的磁盘块算），降到上限以下；刚用到的（touch）留着；还在写的临时文件不算不删，
// 留下很久的删掉；没存过新的不用看。
func TestOCRCacheTrim(t *testing.T) {
	c := testCache(t, 1<<40)
	page := &ocrPage{Status: bundle.TextEmpty, Width: 1, Height: 1, Lines: []ocrLine{}}
	old := time.Now().Add(-time.Hour)
	var size int64
	for i := range 5 {
		sha := [32]byte{byte(i)}
		c.put("v", sha, page)
		at := old.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(c.path("v", sha), at, at); err != nil {
			t.Fatal(err)
		}
		st, _ := os.Stat(c.path("v", sha))
		size = diskSize(st.Size())
	}
	writing, stale := filepath.Join(c.dir, tmpPrefix+"writing"), filepath.Join(c.dir, tmpPrefix+"stale")
	for _, f := range []string{writing, stale} {
		if err := os.WriteFile(f, make([]byte, 3*size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-2 * staleTmp)
	_ = os.Chtimes(stale, long, long)
	c.touch("v", [32]byte{0}) // 最早存的刚用到
	c.max = 2 * size
	c.trim()
	left := func() string {
		var names []string
		_ = filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				names = append(names, filepath.Base(p)[:7]) // 名字都比 7 长
			}
			return nil
		})
		slices.Sort(names)
		return strings.Join(names, ",")
	}
	if got := left(); got != ".tmp-wr,0000000,0400000" {
		t.Fatalf("留下的：%s", got)
	}
	c.max = size
	c.trim()
	if got := left(); got != ".tmp-wr,0000000,0400000" {
		t.Fatalf("没存过新的不该删：%s", got)
	}
}
