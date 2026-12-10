package apitest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"doclite/imaging/ocr"
	"doclite/server/internal/app"
	"doclite/server/internal/export"
	"doclite/server/internal/imageapi"
)

// fakeOCR 是假的识别器（不用 130 MB 的模型）：按内容记认了几次；failOnce 里的内容第一次认失败，panics 里的每次都 panic；
// gate 不为 nil 时第一次认要等它关上。
type fakeOCR struct {
	mu       sync.Mutex
	calls    map[string]int
	failOnce map[string]bool
	panics   map[string]bool
	gate     chan struct{}
}

func (f *fakeOCR) Version() string { return "fake-ocr/1" }

func (f *fakeOCR) RecognizeFile(ctx context.Context, path string) (*ocr.Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	f.mu.Lock()
	f.calls[key]++
	n, fail, gate, boom := f.calls[key], f.failOnce[key], f.gate, f.panics[key]
	f.gate = nil
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if boom {
		panic("识别库出错（测试）")
	}
	if fail && n == 1 {
		return nil, errors.New("推理出错（测试）")
	}
	return &ocr.Result{Engine: "fake-ocr/1", Width: 100, Height: 50, Lines: []ocr.Line{
		{Quad: [4][2]float64{{10, 10}, {90, 10}, {90, 20}, {10, 20}}, Text: "档案文字", Score: 0.95, Bounds: []int{0, 250, 500, 750, 1000}},
	}}, nil
}

func (f *fakeOCR) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

type imagingCapsOCR struct {
	OCR struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
		Version   string `json:"version"`
	} `json:"ocr"`
}

// TestExportPDFOCR：双层 PDF（假的识别器）。能力查询报能用 → 导出：认没认过的页（认的时候任务的 progress_stage 是 "ocr"），
// 存进识别结果缓存（本机磁盘）；认失败的页照常导出、不带文字层，清单.csv 的"文字层"写"识别失败"、不进缓存 → 同样内容再导出：缓存里有的
// 不重认，上次失败的重认。
func TestExportPDFOCR(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{})
	fake := &fakeOCR{calls: map[string]int{}, failOnce: map[string]bool{}, panics: map[string]bool{}, gate: gate}
	var cacheDir string
	e := newExportEnv(t, "EXO", func(o *exportOpts) {
		o.app = func(a *app.Options) {
			a.ImageAPI = imageapi.Options{Recognizer: fake}
			a.OCRCacheBytes = 1 << 20
			cacheDir = export.OCRCacheDir(a.Upload.TmpDir)
		}
	})
	caps := Decode[imagingCapsOCR](e.mgr.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if !caps.OCR.Available || caps.OCR.Version != "fake-ocr/1" {
		t.Fatalf("能力：%+v", caps)
	}
	ids := e.approvedPages(3, "ocr")
	it := e.lockedItem(e.org.ID, "双层", ids...)
	body := map[string]any{"scope_type": "item", "scope_ids": []uuid.UUID{it.ID}, "export_format": "pdf_ocr"}
	var first exportTask
	var rows []taskFile

	e.Step(t, "第一次导出", func(t *testing.T) {
		first = e.createTask(body)
		rows = e.files(first.ID, 10)
		fake.mu.Lock()
		fake.failOnce[rows[2].ContentSHA256] = true
		fake.mu.Unlock()
		e.start()
		e.waitTask(first.ID, 30*time.Second, "进入识别文字", func(t exportTask) bool {
			return t.ProgressStage != nil && *t.ProgressStage == "ocr"
		})
		close(gate)
		first = e.waitDone(first.ID)
		if first.ProgressStage != nil || first.ProgressDone != 3 || fake.total() != 3 {
			t.Fatalf("任务：%+v，认了 %d 次", first, fake.total())
		}
		manifest, pdf := e.downloadOCR(first, it)
		if strings.Join(manifest[0][9:], ",") != "文字层" || manifest[1][9] != "有" || manifest[2][9] != "有" || manifest[3][9] != "识别失败" {
			t.Fatalf("清单：%v", manifest)
		}
		if !bytes.Contains(pdf, []byte("/Identity-H")) || !bytes.Contains(pdf, []byte("/FontFile2")) {
			t.Fatal("PDF 里没有文字层的字体")
		}
		if got := ocrCached(cacheDir, rows); got != "有,有,没有" {
			t.Fatalf("缓存：%s", got)
		}
	})

	e.Step(t, "再导出", func(t *testing.T) {
		second := e.waitDone(e.createTask(body).ID)
		if fake.total() != 4 || fake.count(rows[2].ContentSHA256) != 2 {
			t.Fatalf("认过的不该重认、失败的要重认：认了 %d 次", fake.total())
		}
		manifest, _ := e.downloadOCR(second, it)
		if manifest[3][9] != "有" {
			t.Fatalf("清单：%v", manifest)
		}
		if got := ocrCached(cacheDir, rows); got != "有,有,有" {
			t.Fatalf("缓存：%s", got)
		}
	})

	e.Step(t, "缓存被删了", func(t *testing.T) {
		// 缓存只是缓存：删了（或被挤掉了）再导出就重认，结果一样。
		if err := os.RemoveAll(cacheDir); err != nil {
			t.Fatal(err)
		}
		third := e.waitDone(e.createTask(body).ID)
		manifest, _ := e.downloadOCR(third, it)
		if fake.total() != 7 || manifest[1][9] != "有" || manifest[3][9] != "有" || ocrCached(cacheDir, rows) != "有,有,有" {
			t.Fatalf("认了 %d 次，清单 %v", fake.total(), manifest)
		}
	})

	e.Step(t, "识别时 panic", func(t *testing.T) {
		// 识别库出了内部错误（panic）：server 不崩，这一页记成识别失败（不进缓存），导出照常完成。
		id := e.approvedPages(1, "boom")[0]
		sha := QueryValue[string](e.Env, `SELECT encode(content_sha256, 'hex') FROM file_snapshots WHERE file_id = $1`, id)
		fake.mu.Lock()
		fake.panics[sha] = true
		fake.mu.Unlock()
		boom := e.lockedItem(e.org.ID, "出错", id)
		tk := e.waitDone(e.createTask(map[string]any{"scope_type": "item", "scope_ids": []uuid.UUID{boom.ID}, "export_format": "pdf_ocr"}).ID)
		manifest, _ := e.downloadOCR(tk, boom)
		if manifest[1][9] != "识别失败" || ocrCached(cacheDir, []taskFile{{ContentSHA256: sha}}) != "没有" {
			t.Fatalf("清单 %v", manifest)
		}
	})
}

// TestExportPDFOCRShared：两个导出同时要同一页（还没进缓存）：只认一次，后来的等先认的结果，两个导出都带文字层。
func TestExportPDFOCRShared(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{})
	fake := &fakeOCR{calls: map[string]int{}, failOnce: map[string]bool{}, panics: map[string]bool{}, gate: gate}
	e := newExportEnv(t, "EXS", func(o *exportOpts) {
		o.app = func(a *app.Options) {
			a.ImageAPI = imageapi.Options{Recognizer: fake}
			a.OCRCacheBytes = 1 << 20
		}
	})
	it := e.lockedItem(e.org.ID, "同一页", e.approvedPages(1, "shared")...)
	body := map[string]any{"scope_type": "item", "scope_ids": []uuid.UUID{it.ID}, "export_format": "pdf_ocr"}
	a, b := e.createTask(body), e.createTask(body)
	e.start()
	inOCR := func(t exportTask) bool { return t.ProgressStage != nil && *t.ProgressStage == "ocr" }
	e.waitTask(a.ID, 30*time.Second, "进入识别文字", inOCR)
	e.waitTask(b.ID, 30*time.Second, "进入识别文字", inOCR)
	close(gate)
	for _, tk := range []exportTask{e.waitDone(a.ID), e.waitDone(b.ID)} {
		manifest, _ := e.downloadOCR(tk, it)
		if manifest[1][9] != "有" {
			t.Fatalf("清单：%v", manifest)
		}
	}
	if n := fake.total(); n != 1 {
		t.Fatalf("同一页认了 %d 次", n)
	}
}

// downloadOCR 下载导出物，返回清单.csv 的行和这一件的 PDF。
func (e *exportEnv) downloadOCR(tk exportTask, it itemView) ([][]string, []byte) {
	e.t.Helper()
	dl := Decode[downloadInfo](e.mgr.Get("/api/export-tasks/" + tk.ID.String() + "/download").Expect(http.StatusOK))
	status, _, data := fetch(e.t, dl.URL)
	if status != http.StatusOK {
		e.t.Fatalf("下载 %d", status)
	}
	entries, _ := zipEntries(e.t, data)
	return manifestRows(e.t, entries["清单.csv"]), entries[str(it.ArchiveNo)+".pdf"]
}

// ocrCached 是这些页的内容在识别结果缓存里有没有（按页序，逗号连起来）。
func ocrCached(dir string, rows []taskFile) string {
	var out []string
	for _, r := range rows {
		_, err := os.Stat(filepath.Join(dir, url.PathEscape("fake-ocr/1"), r.ContentSHA256[:2], r.ContentSHA256+".json.gz"))
		out = append(out, map[bool]string{true: "有", false: "没有"}[err == nil])
	}
	return strings.Join(out, ",")
}

// TestExportPDFOCRUnavailable：服务器上没有识别模型：能力查询报不能用、写原因，建双层 PDF 任务 503 model_unavailable；PDF 照常能建。
func TestExportPDFOCRUnavailable(t *testing.T) {
	t.Parallel()
	e := newExportEnv(t, "EXU")
	caps := Decode[imagingCapsOCR](e.mgr.Get("/api/imaging/capabilities").Expect(http.StatusOK))
	if caps.OCR.Available || caps.OCR.Reason == "" {
		t.Fatalf("能力：%+v", caps)
	}
	body := e.exportReady("没模型", 1)
	body["export_format"] = "pdf_ocr"
	e.mgr.Post(e.url("/export-tasks"), body).ExpectError(http.StatusServiceUnavailable, "model_unavailable")
	body["export_format"] = "pdf"
	e.createTask(body)
}

func (f *fakeOCR) count(sha string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[sha]
}
