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
// 查 ocr_results，没有（或上次识别失败）才识别、存下，同样内容的页以后再导出不重认。
//
//   - 开始生成之前查一次哪些内容还没有结果，按页序在后台识别它们（几个并行 = OCR_CONCURRENCY；整个 server 同时识别几页、内存预算由
//     图像接口管）：S3 流式读到临时文件、边读边核对大小和 sha256 → imageapi.Service.Recognize → 存表。写 PDF 时到了哪页就等哪页的结果，
//     后面的页在写 PDF 的同时接着认；
//   - 同一内容同时只认一次（几个导出要同一页时，后来的等先认的那个，进程内的锁；规则 16）；
//   - 认不了的页（解码不了、太大、推理出错）记成识别失败，照常写图、不带文字层，不算导出失败；读原图失败（可以重试）、取消、退出时不存，
//     已经存下的留着；原图和快照对不上时不认（写 PDF 时整个导出照常按原图有问题失败）；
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

// ocrWait 是一个要识别的内容：认完（或出错、取消）时关 done，err 是读原图失败这类要整个导出重试的错误。
type ocrWait struct {
	page bundle.Page
	done chan struct{}
	err  error
}

// textLayers 是一次执行的 bundle.TextLayers：后台按页序识别没有结果的内容，Text 等到这一页的结果后从表里读。
type textLayers struct {
	s       *Service
	version string
	pending map[[32]byte]*ocrWait
	stop    context.CancelFunc
	wg      sync.WaitGroup
	closed  sync.Once
}

var _ bundle.TextLayers = (*textLayers)(nil)

// startOCR 查哪些内容还没有结果、开始在后台识别它们。用完调 close（停下后台的识别、等它们退出）。stage 在开始认、认完时各调一次。
// since 是导出任务建的时间：这之后存下的识别失败也算有结果（同一个任务重试、几个导出同时要同一页时不反复重认，下一次导出再认）。
func (s *Service) startOCR(ctx context.Context, j *bundle.Job, src bundle.PageSource, version string, since time.Time,
	stage func(on bool)) (*textLayers, error) {
	var order []*ocrWait
	seen := map[[32]byte]bool{}
	var shas [][]byte
	for _, it := range j.Items {
		for _, p := range it.Pages {
			if !seen[p.SHA256] {
				seen[p.SHA256] = true
				shas = append(shas, p.SHA256[:])
				order = append(order, &ocrWait{page: p, done: make(chan struct{})})
			}
		}
	}
	known, err := ocrKnown(ctx, s.pool, version, shas, since)
	if err != nil {
		return nil, retryDB(ctx, "读识别结果", err)
	}
	t := &textLayers{s: s, version: version, pending: map[[32]byte]*ocrWait{}}
	var todo []*ocrWait
	for _, w := range order {
		if !known[w.page.SHA256] {
			todo = append(todo, w)
			t.pending[w.page.SHA256] = w
		}
	}
	wctx, cancel := context.WithCancel(ctx)
	t.stop = cancel
	if len(todo) == 0 {
		return t, nil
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
				w.err = s.recognizeSafe(wctx, version, since, w.page, src)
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
	return t, nil
}

// close 停下后台的识别（还没认的不认了）、等它们退出（阶段也清了）。可以调几次。
func (t *textLayers) close() {
	t.closed.Do(func() {
		t.stop()
		t.wg.Wait()
	})
}

// Text 等这一页的识别结果、从表里读。
func (t *textLayers) Text(ctx context.Context, p bundle.Page) (bundle.PageText, error) {
	if w := t.pending[p.SHA256]; w != nil {
		select {
		case <-w.done:
		case <-ctx.Done():
			return bundle.PageText{}, ctx.Err()
		}
		if w.err != nil {
			return bundle.PageText{}, w.err
		}
	}
	pt, ok, err := ocrPageText(ctx, t.s.pool, p.SHA256, t.version)
	if err != nil {
		return bundle.PageText{}, err
	}
	if !ok { // 原图和快照对不上没认（写图时整个导出会失败）
		return bundle.PageText{Status: bundle.TextFailed}, nil
	}
	return pt, nil
}

// recognizeSafe 是 [Service.recognizeOnce]，识别时 panic（一页图让识别库出了内部错误）不让整个 server 崩：这一页记成识别失败
// （原因"内部错误"），Error 日志带堆栈。
func (s *Service) recognizeSafe(ctx context.Context, version string, since time.Time, p bundle.Page, src bundle.PageSource) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("导出：识别这一页时出错（内部错误），记成识别失败", "file_id", p.FileID, "snapshot_id", p.SnapshotID,
				"panic", r, "stack", string(debug.Stack()))
			err = saveOCR(ctx, s.pool, &ocrRecord{SHA256: p.SHA256, Engine: version, Status: bundle.TextFailed,
				Error: fmt.Sprintf("内部错误：%v", r)})
		}
	}()
	return s.recognizeOnce(ctx, version, since, p, src)
}

// recognizeOnce 认一页（同一内容同时只认一次）并存下；已经有结果的（含 since 之后存的识别失败）不认。返回的错误是读原图、读写库
// 失败（可以重试）或取消。
func (s *Service) recognizeOnce(ctx context.Context, version string, since time.Time, p bundle.Page, src bundle.PageSource) error {
	key := version + "/" + hex.EncodeToString(p.SHA256[:])
	var mine chan struct{}
	for mine == nil {
		s.ocrMu.Lock()
		busy, ok := s.ocrBusy[key]
		if !ok {
			mine = make(chan struct{})
			s.ocrBusy[key] = mine
			s.ocrMu.Unlock()
			break
		}
		s.ocrMu.Unlock()
		select { // 别的导出正在认这个内容：等它认完再看表
		case <-busy:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() {
		s.ocrMu.Lock()
		delete(s.ocrBusy, key)
		s.ocrMu.Unlock()
		close(mine)
	}()
	known, err := ocrKnown(ctx, s.pool, version, [][]byte{p.SHA256[:]}, since)
	if err != nil || known[p.SHA256] {
		return err
	}
	path, ok, err := s.fetchForOCR(ctx, p, src)
	if err != nil || !ok {
		return err
	}
	defer os.Remove(path)
	start := time.Now()
	res, err := s.ocr.Recognize(ctx, path)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rec := &ocrRecord{SHA256: p.SHA256, Engine: version, Duration: time.Since(start)}
	if err != nil {
		var ue *imageapi.OCRUnavailableError
		if errors.As(err, &ue) && ue.Loading {
			return jobs.Retry(err)
		}
		s.log.Warn("导出：这一页识别失败，不带文字层", "file_id", p.FileID, "snapshot_id", p.SnapshotID, "error", err)
		rec.Status, rec.Error = bundle.TextFailed, err.Error()
	} else {
		rec.Status, rec.Result = statusOf(res), res
	}
	return saveOCR(ctx, s.pool, rec)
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
