package export

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"

	"doclite/imaging/ocr"
	"doclite/server/internal/export/bundle"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/jobs"
)

// 双层 PDF 的识别（requirements 5.11"双层 PDF"、5.14，docs/design-models-ocr.md 6.5、6.7）：导出任务逐页按（内容 sha256，识别版本）
// 查本机磁盘上的缓存（ocr_cache.go），没有才识别、存进缓存；缓存只留最近用到的（OCR_CACHE_MB），重复导出时命中的不重认。
//
//   - 开始生成之前看一次哪些内容缓存里没有，按页序在后台识别它们（几个并行 = OCR_CONCURRENCY；整个 server 同时识别几页、内存预算由
//     图像接口管）：S3 流式读到临时文件、边读边核对大小和 sha256 → imageapi.Service.Recognize → 存缓存。写 PDF 时到了哪页就等哪页的
//     结果，后面的页在写 PDF 的同时接着认；
//   - 同一内容同时只认一次（几个导出要同一页时，后来的用先认的那个的结果，进程内的锁；规则 16）；
//   - 认不了的页（解码不了、太大、推理出错）记成识别失败（不存，下次导出重认），照常写图、不带文字层，不算导出失败；读原图失败（可以
//     重试）、取消、退出时不存，已经存下的留着；原图和快照对不上时不认（写 PDF 时整个导出照常按原图有问题失败）；
//   - 进度照常按页（写进 PDF 的页数）；还有页在认的时候任务的 progress_stage 是 "ocr"（界面写"识别文字 n/m"），认完了变回 null。
//     阶段只在这个进程的内存里（单 server 进程，规则 16），变的时候发 export.changed。

// Recognizer 是导出双层 PDF 用的文字识别（imageapi.Service）。
type Recognizer interface {
	// OCRVersion 是现在的识别版本（等后台加载最多到 ctx 结束）；用不了时是 *imageapi.OCRUnavailableError。
	OCRVersion(ctx context.Context) (string, error)
	// OCRConcurrency 是同时识别几页。
	OCRConcurrency() int
	// Recognize 认 path 这张图。
	Recognize(ctx context.Context, path string) (*ocr.Result, error)
}

// ocrLoadWait：建任务、开始执行时最多等模型后台加载多久（同能力查询）。
const ocrLoadWait = 30 * time.Second

// codeModelUnavailable 是建双层 PDF 任务时识别用不了的错误码（503，同图像处理接口的 model_unavailable）。
const codeModelUnavailable = "model_unavailable"

// ocrVersion 是现在的识别版本；用不了时是 *imageapi.OCRUnavailableError。
func (s *Service) ocrVersion(ctx context.Context) (string, error) {
	if s.ocr == nil {
		return "", &imageapi.OCRUnavailableError{Reason: "没有配置文字识别"}
	}
	ctx, cancel := context.WithTimeout(ctx, ocrLoadWait)
	defer cancel()
	return s.ocr.OCRVersion(ctx)
}

// checkOCR：建双层 PDF 任务时识别要能用，不能用 503 model_unavailable（界面先看能力查询的 ocr，一般选不了）。
func (s *Service) checkOCR(ctx context.Context) error {
	_, err := s.ocrVersion(ctx)
	var ue *imageapi.OCRUnavailableError
	if errors.As(err, &ue) {
		return httpx.NewError(http.StatusServiceUnavailable, codeModelUnavailable,
			"服务器上的文字识别用不了（"+ue.Reason+"），不能导出双层 PDF")
	}
	return err
}

// runOCRVersion 是执行时的识别版本：还在加载时可以重试，别的原因用不了时失败（不重试）。
func (s *Service) runOCRVersion(ctx context.Context) (string, error) {
	v, err := s.ocrVersion(ctx)
	var ue *imageapi.OCRUnavailableError
	switch {
	case err == nil:
		return v, nil
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case errors.As(err, &ue) && ue.Loading:
		return "", jobs.Retry(err)
	case errors.As(err, &ue):
		return "", fmt.Errorf("服务器上的文字识别用不了（%s），不能导出双层 PDF", ue.Reason)
	}
	return "", err
}

// ocrWait 是一个要识别的内容：认完（或出错、取消）时关 done；text 是结果（含识别失败），err 是读原图失败这类要整个导出重试的错误。
type ocrWait struct {
	page bundle.Page
	done chan struct{}
	text bundle.PageText
	err  error
}

// textLayers 是一次执行的 bundle.TextLayers：后台按页序识别缓存里没有的内容，Text 等到这一页的结果。
type textLayers struct {
	s       *Service
	src     bundle.PageSource
	version string
	pending map[[32]byte]*ocrWait
	stop    context.CancelFunc
	wg      sync.WaitGroup
	closed  sync.Once
}

var _ bundle.TextLayers = (*textLayers)(nil)

// startOCR 看哪些内容缓存里没有、开始在后台识别它们（有的记成刚用到）。用完调 close（停下后台的识别、等它们退出、缓存降到上限以下）。
// stage 在开始认、认完时各调一次。
func (s *Service) startOCR(ctx context.Context, j *bundle.Job, src bundle.PageSource, version string, stage func(on bool)) *textLayers {
	t := &textLayers{s: s, src: src, version: version, pending: map[[32]byte]*ocrWait{}}
	var todo []*ocrWait
	for _, it := range j.Items {
		for _, p := range it.Pages {
			if _, seen := t.pending[p.SHA256]; seen {
				continue
			}
			if s.ocrCache.touch(version, p.SHA256) {
				t.pending[p.SHA256] = nil
				continue
			}
			w := &ocrWait{page: p, done: make(chan struct{})}
			t.pending[p.SHA256] = w
			todo = append(todo, w)
		}
	}
	wctx, cancel := context.WithCancel(ctx)
	t.stop = cancel
	if len(todo) == 0 {
		return t
	}
	stage(true)
	next := make(chan *ocrWait)
	go func() {
		defer close(next)
		for _, w := range todo {
			select {
			case next <- w:
			case <-wctx.Done():
				return
			}
		}
	}()
	workers := min(max(1, s.ocr.OCRConcurrency()), len(todo))
	var left sync.WaitGroup
	for range workers {
		t.wg.Add(1)
		left.Add(1)
		go func() {
			defer t.wg.Done()
			defer left.Done()
			for w := range next {
				w.text, w.err = s.recognizeSafe(wctx, version, w.page, src)
				close(w.done)
			}
		}()
	}
	t.wg.Add(1)
	go func() { // 都认完（或停下）时阶段变回去；close 也等它，任务记完成之前阶段已经清了
		defer t.wg.Done()
		left.Wait()
		stage(false)
	}()
	return t
}

// close 停下后台的识别（还没认的不认了）、等它们退出（阶段也清了），再把缓存降到上限以下。可以调几次。
func (t *textLayers) close() {
	t.closed.Do(func() {
		t.stop()
		t.wg.Wait()
		t.s.ocrCache.trim()
	})
}

// Text 是这一页的文字层：在认的等它认完（拿到以后就不留着了，免得几万页的结果都在内存里；同样内容再出现时照下面从缓存读）；
// 开始时缓存里有的从缓存读，读不到（这期间被别的导出挤掉了）就现在认（不显示识别阶段）。只在写 PDF 的那个协程里调。
func (t *textLayers) Text(ctx context.Context, p bundle.Page) (bundle.PageText, error) {
	if w := t.pending[p.SHA256]; w != nil {
		select {
		case <-w.done:
		case <-ctx.Done():
			return bundle.PageText{}, ctx.Err()
		}
		delete(t.pending, p.SHA256)
		return w.text, w.err
	}
	if pt, ok := t.s.ocrCache.get(t.version, p.SHA256); ok {
		return pt, nil
	}
	return t.s.recognizeSafe(ctx, t.version, p, t.src)
}

// recognizeSafe 是 [Service.recognizeOnce]，识别时 panic（一页图让识别库出了内部错误）不让整个 server 崩：这一页记成识别失败，
// Error 日志带堆栈。
func (s *Service) recognizeSafe(ctx context.Context, version string, p bundle.Page, src bundle.PageSource) (pt bundle.PageText, err error) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("导出：识别这一页时出错（内部错误），记成识别失败", "file_id", p.FileID, "snapshot_id", p.SnapshotID,
				"panic", r, "stack", string(debug.Stack()))
			pt, err = bundle.PageText{Status: bundle.TextFailed}, nil
		}
	}()
	return s.recognizeOnce(ctx, version, p, src)
}

// ocrRun 是正在认的一个内容：认完时关 done，text、err 同 ocrWait。
type ocrRun struct {
	done chan struct{}
	text bundle.PageText
	err  error
}

// recognizeOnce 认一页（同一内容同时只认一次：别的导出正在认的等它的结果）并存进缓存（识别失败的不存）。返回的错误是读原图失败
// （可以重试）或取消。
func (s *Service) recognizeOnce(ctx context.Context, version string, p bundle.Page, src bundle.PageSource) (bundle.PageText, error) {
	key := version + "/" + hex.EncodeToString(p.SHA256[:])
	var mine *ocrRun
	for mine == nil {
		s.ocrMu.Lock()
		other, busy := s.ocrBusy[key]
		if !busy {
			mine = &ocrRun{done: make(chan struct{}), text: bundle.PageText{Status: bundle.TextFailed}} // panic 时等的人拿到识别失败
			s.ocrBusy[key] = mine
		}
		s.ocrMu.Unlock()
		if !busy {
			break
		}
		select { // 别的导出正在认这个内容：用它的结果（它出错、取消了就自己认）
		case <-other.done:
			if other.err == nil {
				return other.text, nil
			}
		case <-ctx.Done():
			return bundle.PageText{}, ctx.Err()
		}
	}
	defer func() {
		s.ocrMu.Lock()
		delete(s.ocrBusy, key)
		s.ocrMu.Unlock()
		close(mine.done)
	}()
	if pt, ok := s.ocrCache.get(version, p.SHA256); ok {
		mine.text = pt
		return pt, nil
	}
	mine.text, mine.err = s.recognizeFetched(ctx, version, p, src)
	return mine.text, mine.err
}

// recognizeFetched 读原图、认、存缓存。
func (s *Service) recognizeFetched(ctx context.Context, version string, p bundle.Page, src bundle.PageSource) (bundle.PageText, error) {
	failed := bundle.PageText{Status: bundle.TextFailed}
	path, ok, err := s.fetchForOCR(ctx, p, src)
	if err != nil {
		return failed, err
	}
	if !ok { // 原图和快照对不上：不认（写图时整个导出会失败）
		return failed, nil
	}
	defer os.Remove(path)
	res, err := s.ocr.Recognize(ctx, path)
	if ctx.Err() != nil {
		return failed, ctx.Err()
	}
	if err != nil {
		var ue *imageapi.OCRUnavailableError
		if errors.As(err, &ue) && ue.Loading {
			return failed, jobs.Retry(err)
		}
		s.log.Warn("导出：这一页识别失败，不带文字层", "file_id", p.FileID, "snapshot_id", p.SnapshotID, "error", err)
		return failed, nil
	}
	page := pageOf(res)
	s.ocrCache.put(version, p.SHA256, page)
	return page.text(), nil
}

// fetchForOCR 把原图读到临时文件（导出的临时目录下），边读边核对大小和 sha256；对不上时 ok 为 false（不认）。
func (s *Service) fetchForOCR(ctx context.Context, p bundle.Page, src bundle.PageSource) (path string, ok bool, err error) {
	if err := os.MkdirAll(s.tmpDir, 0o755); err != nil {
		return "", false, jobs.Retry(fmt.Errorf("建临时目录失败：%w", err))
	}
	f, err := os.CreateTemp(s.tmpDir, "ocr-*")
	if err != nil {
		return "", false, jobs.Retry(fmt.Errorf("建临时文件失败：%w", err))
	}
	defer func() {
		f.Close()
		if !ok {
			os.Remove(f.Name())
		}
	}()
	rc, err := src.Open(ctx, p)
	if err != nil {
		return "", false, jobs.Retry(fmt.Errorf("读原图失败：%w", err))
	}
	defer rc.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(rc, p.Size+1))
	if err != nil {
		return "", false, jobs.Retry(fmt.Errorf("读原图失败：%w", err))
	}
	if n != p.Size || [32]byte(h.Sum(nil)) != p.SHA256 {
		return "", false, nil
	}
	return f.Name(), true, nil
}

// setStage 记下任务现在是不是在识别文字，发 export.changed。
func (s *Service) setStage(projectID, taskID uuid.UUID, on bool) {
	if on {
		s.stages.Store(taskID, stageOCR)
	} else {
		s.stages.Delete(taskID)
	}
	s.events.Publish(events.ExportChanged(projectID, taskID))
}

// stageOCR 是任务的 progress_stage：还有页在识别文字。
const stageOCR = "ocr"

// stageOf 是任务现在的 progress_stage（没有时 nil）。
func (s *Service) stageOf(taskID uuid.UUID) *string {
	if v, ok := s.stages.Load(taskID); ok {
		st := v.(string)
		return &st
	}
	return nil
}
