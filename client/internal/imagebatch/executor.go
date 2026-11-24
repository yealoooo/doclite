package imagebatch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"doclite/client/internal/appdata"
	"doclite/client/internal/detectcache"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
)

const (
	// Workers：一批里同时处理（或撤销）几页。
	Workers = 2
	// MaxBatches：记录最多留最近几批。
	MaxBatches = 20
	// MaxPages：一批最多几页。
	MaxPages = 2000
	// saveEvery：页的变化最多这么久写一次盘。
	saveEvery = 500 * time.Millisecond
	// shutdownWait：退出时等正在处理的页做完的时间。
	shutdownWait = 3 * time.Second
)

// 命令的错误码（BRIDGE.md）。
const (
	CodeBusy         = "busy"
	CodeNotFound     = "not_found"
	CodeInvalidState = "invalid_state"
	CodeInvalidDest  = "invalid_dest" // 来源和去向对不上（M17）
)

// Config 是执行器的依赖。
type Config struct {
	// Dir 是批次记录的目录（数据目录下的 imageedit/batches）。
	Dir string
	Log *slog.Logger
	// API 发 snapshots、edit、restore（和页面共用会话）。
	API *upload.Client
	// Images 取原图（只认来源记录），snapshots 的响应也交给它记来源。
	Images *imagecache.Service
	// Server 是当前配置的服务器。
	Server func() string
	// Emit 发 imageedit:batch 事件（可为 nil）。在单独的协程里按顺序调用。
	Emit func(Event)
	// Changed（可为 nil）：项目里的一页处理完或撤销完了（它的当前版本可能变了；壳用它作废读到的当前版本的缓存）。
	Changed func(fileID string)
	// Detect 是自动检测结果的缓存（操作列表、BatchOps 的合并都用，和单页预览、批量预览共用；可为 nil）。
	Detect *detectcache.Cache
	// Engine 是修图引擎的环境（和修图窗口共用进程的那一个：模型、内存预算）。
	Engine *imageedit.Env
}

// Executor 是批量修图的执行器。
type Executor struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	cond    *sync.Cond
	batches []*Batch // 按开始时间从早到晚
	run     *run
	dirty   map[*Batch]bool
	closed  bool
	// saveErrAt：上次记"记录写不了"的时间（写不了时每 0.5 秒重试，日志一分钟最多记一次）。
	saveErrAt time.Time

	events    *emitter
	stopSaver chan struct{}
	saverDone chan struct{}
}

// run 是正在处理（或撤销）的一批。stop：不再开始新的页（暂停了），正在做的做完就退出。
type run struct {
	b        *Batch
	undo     bool
	stop     bool
	inflight int
	busy     map[*Page]bool
	done     chan struct{}
}

func bridgeErr(code, msg string) *proxy.Error {
	return &proxy.Error{Kind: proxy.KindInvalidRequest, Code: code, Message: msg}
}

func nowMS() int64 { return time.Now().UnixMilli() }

// New 读出记录（启动时：running → paused（closed）、处理中的页 → pending、undoing → undo_paused），开始写盘、发事件的
// 协程。记录目录建不了时返回错误（批量不可用）。
func New(cfg Config) (*Executor, error) {
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &Executor{cfg: cfg, ctx: ctx, cancel: cancel, dirty: map[*Batch]bool{}, events: newEmitter(cfg.Emit),
		stopSaver: make(chan struct{}), saverDone: make(chan struct{})}
	e.cond = sync.NewCond(&e.mu)
	files, err := filepath.Glob(filepath.Join(cfg.Dir, "*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		var b Batch
		if err == nil {
			err = json.Unmarshal(data, &b)
		}
		if err != nil || b.BatchID == "" || filepath.Base(f) != b.BatchID+".json" {
			cfg.Log.Warn("批量修图的记录读不了，跳过", "file", filepath.Base(f), "err", err)
			continue
		}
		if b.Dest.Type == "" {
			b.Dest.Type = DestInplace // M17 之前的记录
		}
		fixed := false
		switch b.State {
		case StateRunning:
			b.State, b.PausedReason, fixed = StatePaused, str(PauseClosed), true
		case StateUndoing:
			b.State, b.PausedReason, fixed = StateUndoPaused, str(PauseClosed), true
		}
		for _, p := range b.Pages {
			if p.State == PageProcessing {
				p.State, fixed = PagePending, true
			}
			p.attemptedSaved = p.Attempted
		}
		e.batches = append(e.batches, &b)
		if fixed {
			e.dirty[&b] = true
		}
	}
	slices.SortStableFunc(e.batches, func(a, b *Batch) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) })
	e.mu.Lock()
	e.pruneLocked()
	e.saveDirtyLocked()
	e.mu.Unlock()
	go e.saver()
	return e, nil
}

// saver 每 saveEvery 把变了的记录写盘。
func (e *Executor) saver() {
	defer close(e.saverDone)
	t := time.NewTicker(saveEvery)
	defer t.Stop()
	for {
		select {
		case <-e.stopSaver:
			return
		case <-t.C:
			e.mu.Lock()
			e.saveDirtyLocked()
			e.mu.Unlock()
		}
	}
}

func (e *Executor) saveDirtyLocked() {
	for b := range e.dirty {
		e.saveLocked(b)
	}
}

// saveLocked 立即写一批的记录（写临时文件再改名）。写不了时记录在内存里照常用，标回 dirty（每 0.5 秒重试），返回错误。
func (e *Executor) saveLocked(b *Batch) error {
	delete(e.dirty, b)
	if b.volatile() {
		return nil
	}
	data, err := json.Marshal(b)
	if err == nil {
		err = appdata.WriteFileAtomic(filepath.Join(e.cfg.Dir, b.BatchID+".json"), data, 0o600)
	}
	if err != nil {
		e.dirty[b] = true
		if time.Since(e.saveErrAt) > time.Minute {
			e.saveErrAt = time.Now()
			e.cfg.Log.Error("批量修图的记录写不了（之后每 0.5 秒重试）", "batch_id", b.BatchID, "err", err)
		}
		return err
	}
	for _, p := range b.Pages {
		if p.Attempted {
			p.attemptedSaved = true
		}
	}
	return nil
}

// pruneLocked 只留最近 MaxBatches 批（正在跑的那一批不删）。先淘汰不存盘的（去向是 folder、local：已经做完的优先，再是停着的），
// 都没有了才删最早的存盘记录——不因为不存盘的批把 inplace 批的记录（撤销要用）挤掉。
func (e *Executor) pruneLocked() {
	running := func(b *Batch) bool { return e.run != nil && e.run.b == b }
	for len(e.batches) > MaxBatches {
		i := slices.IndexFunc(e.batches, func(b *Batch) bool { return b.volatile() && b.State == StateFinished && !running(b) })
		if i < 0 {
			i = slices.IndexFunc(e.batches, func(b *Batch) bool { return b.volatile() && !running(b) })
		}
		if i < 0 {
			i = slices.IndexFunc(e.batches, func(b *Batch) bool { return !running(b) })
		}
		if i < 0 {
			return
		}
		b := e.batches[i]
		e.batches = slices.Delete(e.batches, i, i+1)
		delete(e.dirty, b)
		if b.volatile() {
			continue
		}
		if err := os.Remove(filepath.Join(e.cfg.Dir, b.BatchID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			e.cfg.Log.Warn("删旧的批量修图记录失败", "batch_id", b.BatchID, "err", err)
		}
	}
}

// visible：这一批属于现在的服务器；写到本机的批（local）不连 server，换了服务器地址照样查得到、能继续。
func visible(b *Batch, server string) bool {
	return b.Dest.Type == DestLocal || (server != "" && b.ServerURL == server)
}

// findLocked 按 id 找当前服务器上的一批（或写到本机的批）。
func (e *Executor) findLocked(id string) (*Batch, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	server := e.cfg.Server()
	for _, b := range e.batches {
		if b.BatchID == id && visible(b, server) {
			return b, nil
		}
	}
	if server == "" {
		return nil, proxy.NotConfigured()
	}
	return nil, bridgeErr(CodeNotFound, "本机没有这一批的记录（批次记录只在跑这一批的电脑上，最多留最近 20 批）")
}

// Start 开始一批（imageedit_batch_start）：核对参数、记下记录、在后台按顺序处理，立即返回。
func (e *Executor) Start(projectID, label string, fileIDs []string, rawOps json.RawMessage) (*Status, error) {
	ops, err := imageedit.ParseOps(rawOps)
	if err != nil {
		var ie *imageedit.Error
		if errors.As(err, &ie) {
			return nil, bridgeErr(ie.Code, ie.Msg)
		}
		return nil, err
	}
	pid := strings.ToLower(projectID)
	if _, err := uuid.Parse(pid); err != nil {
		return nil, proxy.InvalidRequest("projectId 不是项目 id")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(label)); n < 1 || n > 200 {
		return nil, proxy.InvalidRequest("label 要有 1–200 个字")
	}
	if len(fileIDs) < 1 || len(fileIDs) > MaxPages {
		return nil, proxy.InvalidRequest("一批要有 1–2000 页")
	}
	seen := map[string]bool{}
	pages := make([]*Page, 0, len(fileIDs))
	now := nowMS()
	for _, f := range fileIDs {
		fid := strings.ToLower(f)
		if _, err := uuid.Parse(fid); err != nil {
			return nil, proxy.InvalidRequest("fileIds 里有不是文件 id 的")
		}
		if seen[fid] {
			return nil, proxy.InvalidRequest("fileIds 里有重复的文件")
		}
		seen[fid] = true
		pages = append(pages, &Page{FileID: fid, State: PagePending, UpdatedAt: now})
	}

	return e.startBatch(&Batch{ProjectID: pid, Label: label, Ops: ops, Dest: Dest{Type: DestInplace}, Pages: pages}, nil)
}

// startBatch 记下一批、开始在后台处理（b 的 id、服务器、状态、开始时间由它填）。before（可为 nil）在确定要开始（没有别的批
// 在跑）之后、派第一页之前调用。
func (e *Executor) startBatch(b *Batch, before func()) (*Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	server := e.cfg.Server()
	if server == "" && b.Dest.Type != DestLocal {
		return nil, proxy.NotConfigured()
	}
	if e.closed {
		return nil, proxy.Internal("客户端正在退出")
	}
	if e.run != nil {
		return nil, bridgeErr(CodeBusy, "已经有一批在处理或撤销，等它做完或暂停后再开始新的")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, proxy.InternalDetail("生成批次 id 失败", err)
	}
	b.BatchID, b.ServerURL, b.State, b.CreatedAt = id.String(), server, StateRunning, nowMS()
	// 记录写不了就不开始（不然退出后这一批的记录、撤销都没了）。
	if err := e.saveLocked(b); err != nil {
		delete(e.dirty, b)
		return nil, proxy.InternalDetail("批量处理的记录写不了，没有开始", err)
	}
	if before != nil {
		before()
	}
	e.batches = append(e.batches, b)
	e.startRunLocked(b, false)
	e.pruneLocked()
	e.cfg.Log.Info("批量修图：开始", "batch_id", b.BatchID, "pages", len(b.Pages), "dest", b.Dest.Type, "ops", b.Ops,
		"op_list", len(b.OpList))
	e.batchChangedLocked(b)
	st := b.status(false)
	return &st, nil
}

// Status 是这个服务器上 projectID 这个项目最近开始的一批（没有为 nil）。projectID 为空时是不属于项目的批（M17：本机图片
// 写到本机、开始时没给项目的）。
func (e *Executor) Status(projectID string, pages bool) (*Status, error) {
	return e.StatusOf(projectID, pages, false)
}

// StatusOf 同 [Executor.Status]；inplaceOnly 时只找去向是原位置的（界面的"最近一次批量"和撤销）。
func (e *Executor) StatusOf(projectID string, pages, inplaceOnly bool) (*Status, error) {
	pid := strings.ToLower(projectID)
	if _, err := uuid.Parse(pid); err != nil && pid != "" {
		return nil, proxy.InvalidRequest("projectId 不是项目 id")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	server := e.cfg.Server()
	var latest *Batch
	for _, b := range e.batches {
		if visible(b, server) && b.ProjectID == pid && !(inplaceOnly && b.Dest.Type != DestInplace) {
			latest = b
		}
	}
	if latest == nil && server == "" {
		return nil, proxy.NotConfigured()
	}
	if latest == nil {
		return nil, nil
	}
	st := latest.status(pages)
	return &st, nil
}

// Pause 暂停：不再开始新的页，正在处理的做完。已经停着的原样返回。
func (e *Executor) Pause(id string) (*Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, err := e.findLocked(id)
	if err != nil {
		return nil, err
	}
	e.pauseLocked(b, PauseUser)
	st := b.status(false)
	return &st, nil
}

// pauseLocked：处理中 → paused、撤销中 → undo_paused（reason），正在跑的不再开始新的页。别的状态不动。
func (e *Executor) pauseLocked(b *Batch, reason string) {
	switch b.State {
	case StateRunning:
		b.State = StatePaused
	case StateUndoing:
		b.State = StateUndoPaused
	default:
		return
	}
	b.PausedReason = str(reason)
	if r := e.run; r != nil && r.b == b {
		r.stop = true
		e.cond.Broadcast()
	}
	e.cfg.Log.Info("批量修图：暂停", "batch_id", b.BatchID, "reason", reason)
	e.saveLocked(b)
	e.batchChangedLocked(b)
}

// Resume 继续处理 pending 的页；retryFailed 时 failed 的也重做。
func (e *Executor) Resume(id string, retryFailed bool) (*Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, err := e.findLocked(id)
	if err != nil {
		return nil, err
	}
	switch b.State {
	case StateUndoing, StateUndoPaused, StateUndone:
		return nil, bridgeErr(CodeInvalidState, "这一批已经在撤销或撤销过了，不能再继续处理")
	case StateFinished:
		// 做完的只能重做失败的页。
		if !retryFailed || b.counts().Failed == 0 {
			return nil, bridgeErr(CodeInvalidState, "这一批已经做完了，没有失败的页要重做")
		}
	}
	if e.closed {
		return nil, proxy.Internal("客户端正在退出")
	}
	r := e.run
	if r != nil && r.b != b {
		return nil, bridgeErr(CodeBusy, "已经有另一批在处理或撤销")
	}
	if retryFailed {
		for _, p := range b.Pages {
			if p.State == PageFailed {
				p.State, p.Error, p.UpdatedAt = PagePending, nil, nowMS()
			}
		}
	}
	b.State, b.PausedReason, b.FinishedAt = StateRunning, nil, nil
	if r != nil {
		r.stop = false
		e.cond.Broadcast()
	} else {
		e.startRunLocked(b, false)
	}
	e.cfg.Log.Info("批量修图：继续", "batch_id", b.BatchID, "retry_failed", retryFailed)
	e.saveLocked(b)
	e.batchChangedLocked(b)
	st := b.status(false)
	return &st, nil
}

// Undo 撤销这一批：done 的页恢复到处理前的版本（再调一次只重做撤销失败的）。
func (e *Executor) Undo(id string) (*Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, err := e.findLocked(id)
	if err != nil {
		return nil, err
	}
	r := e.run
	switch {
	case b.volatile():
		return nil, bridgeErr(CodeInvalidState, "存成新文件、写到本机的批次不能撤销")
	case b.State == StateRunning || b.State == StateUndoing:
		return nil, bridgeErr(CodeInvalidState, "这一批还在处理或撤销，先暂停")
	case r != nil && r.b == b && !r.undo:
		return nil, bridgeErr(CodeInvalidState, "这一批还有页在处理，等它们做完再撤销")
	case b.State == StateUndone && b.counts().UndoFailed == 0:
		return nil, bridgeErr(CodeInvalidState, "这一批已经撤销了")
	case r != nil && r.b != b:
		return nil, bridgeErr(CodeBusy, "已经有另一批在处理或撤销")
	case e.closed:
		return nil, proxy.Internal("客户端正在退出")
	}
	for _, p := range b.Pages {
		if p.Undo != nil && *p.Undo == UndoFailed {
			p.Undo, p.Error, p.UpdatedAt = nil, nil, nowMS()
		}
	}
	b.State, b.PausedReason, b.UndoneAt = StateUndoing, nil, nil
	if r != nil {
		r.stop = false
		e.cond.Broadcast()
	} else {
		e.startRunLocked(b, true)
	}
	e.cfg.Log.Info("批量修图：撤销", "batch_id", b.BatchID)
	e.saveLocked(b)
	e.batchChangedLocked(b)
	st := b.status(false)
	return &st, nil
}

// ServerChanged：换了服务器地址，正在跑的那一批（属于原来的服务器）暂停。
func (e *Executor) ServerChanged(server string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r := e.run; r != nil && r.b.ServerURL != server && r.b.Dest.Type != DestLocal {
		e.pauseLocked(r.b, PauseServerChanged)
	}
}

// DropVolatile：退出登录、换了用户时，不存盘的批（去向是 folder、local）取消并丢弃：不再开始新的页，正在处理的页做完手上
// 这一步就停，之后这些批查不到、不能继续。存盘的 inplace 批不动（401 时照常暂停，重新登录后可以继续、撤销）。
func (e *Executor) DropVolatile() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, b := range e.batches {
		if b.volatile() {
			e.pauseLocked(b, PauseAuthRequired)
			delete(e.dirty, b)
		}
	}
	e.batches = slices.DeleteFunc(e.batches, (*Batch).volatile)
}

// Shutdown 退出：正在跑的那一批暂停（closed），等正在处理的页做完（最多 3 秒，之后取消），处理中的页回到 pending，
// 记录写盘。之后执行器不再接受命令。
func (e *Executor) Shutdown() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	r := e.run
	if r != nil {
		e.pauseLocked(r.b, PauseClosed)
	}
	e.mu.Unlock()
	if r != nil {
		select {
		case <-r.done:
		case <-time.After(shutdownWait):
		}
	}
	e.cancel()
	e.mu.Lock()
	for _, b := range e.batches {
		for _, p := range b.Pages {
			if p.State == PageProcessing {
				p.State = PagePending
				e.dirty[b] = true
			}
		}
	}
	e.saveDirtyLocked()
	e.mu.Unlock()
	close(e.stopSaver)
	<-e.saverDone
	e.events.close()
}

// startRunLocked 开始处理（或撤销）一批：在后台协程里按顺序派页，同时最多 Workers 页。
func (e *Executor) startRunLocked(b *Batch, undo bool) {
	r := &run{b: b, undo: undo, busy: map[*Page]bool{}, done: make(chan struct{})}
	e.run = r
	go e.loop(r)
}

func (r *run) next() *Page {
	for _, p := range r.b.Pages {
		if r.busy[p] {
			continue
		}
		if !r.undo && p.State == PagePending {
			return p
		}
		// 撤销：done 的页，和派出去过、记录却不是 done 的页（先查 server 上有没有这一批的 edit）。
		if r.undo && p.Undo == nil && (p.State == PageDone || p.Attempted) {
			return p
		}
	}
	return nil
}

func (e *Executor) loop(r *run) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for {
		if !r.stop && r.inflight < Workers {
			if p := r.next(); p != nil {
				r.busy[p] = true
				r.inflight++
				if !r.undo {
					p.State, p.UpdatedAt, p.Attempted = PageProcessing, nowMS(), true
					e.pageChangedLocked(r.b, p)
				}
				go e.work(r, p)
				continue
			}
		}
		if r.inflight == 0 {
			if !r.stop {
				now := nowMS()
				if r.undo {
					r.b.State, r.b.UndoneAt = StateUndone, &now
				} else {
					r.b.State, r.b.FinishedAt = StateFinished, &now
				}
				c := r.b.counts()
				e.cfg.Log.Info("批量修图：做完", "batch_id", r.b.BatchID, "state", r.b.State, "done", c.Done,
					"skipped", c.Skipped, "failed", c.Failed, "undo_done", c.UndoDone, "undo_skipped", c.UndoSkipped,
					"undo_failed", c.UndoFailed)
				e.batchChangedLocked(r.b)
			}
			e.run = nil
			e.saveLocked(r.b)
			close(r.done)
			return
		}
		e.cond.Wait()
	}
}

// work 处理（或撤销）一页，结果记进记录。
func (e *Executor) work(r *run, p *Page) {
	e.mu.Lock()
	b := r.b
	job := pageJob{batchID: b.BatchID, projectID: b.ProjectID, server: b.ServerURL, ops: b.Ops, fileID: p.FileID,
		verify: r.undo && p.State != PageDone, opList: b.OpList, dest: b.Dest, localPath: p.localPath}
	job.manual = b.Current != nil && *b.Current < len(b.Pages) && b.Pages[*b.Current] == p
	if p.LocalID != nil {
		job.localID = *p.LocalID
	}
	if p.Name != nil {
		job.name = *p.Name
	}
	if b.Dest.Type == DestFolder && !r.undo {
		job.uploadTurn = func() bool { return e.uploadTurn(r, p) }
	}
	job.beforeUpload = func() {
		e.mu.Lock()
		if !p.attemptedSaved {
			_ = e.saveLocked(b)
		}
		e.mu.Unlock()
	}
	if p.Before != nil {
		v := *p.Before
		job.before = &v
	}
	if p.After != nil {
		v := *p.After
		job.after = &v
	}
	e.mu.Unlock()

	var out outcome
	func() {
		defer func() {
			if v := recover(); v != nil {
				e.cfg.Log.Error("批量修图出错", "batch_id", job.batchID, "file_id", job.fileID, "panic", v)
				out = failed("shell_internal", "客户端内部出错（详情见客户端日志）")
			}
		}()
		if r.undo {
			out = e.undoPage(job)
		} else {
			out = e.processPage(job)
		}
	}()

	if e.cfg.Changed != nil && job.fileID != "" {
		e.cfg.Changed(job.fileID)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(r.busy, p)
	r.inflight--
	if out.pause != "" {
		e.pauseLocked(b, out.pause)
	}
	now := nowMS()
	if rec := out.recovered; rec != nil { // 撤销时查到这一页其实已经有这一批的 edit：补成 done
		p.State, p.Before, p.After, p.Settings, p.Reason, p.Error = PageDone, rec.before, rec.after, rec.settings, nil, nil
	}
	switch {
	case r.undo && out.notAttempted:
		p.Attempted = false // 查过了，server 上没有这一批的 edit，不用撤销
	case r.undo && out.pause == "":
		p.Undo, p.Error = str(out.undo), out.err
	case !r.undo && (out.pause != "" || out.requeue):
		p.State = PagePending
	case !r.undo:
		p.State, p.Error, p.Settings = out.state, out.err, out.settings
		p.Reason = nil
		if out.reason != "" {
			p.Reason = str(out.reason)
		}
		if out.before != nil {
			p.Before = out.before
		}
		p.After, p.Output, p.Unavailable = out.after, out.output, out.unavailable
	}
	p.UpdatedAt = now
	if out.pause == "" {
		e.cfg.Log.Debug("批量修图：一页", "batch_id", b.BatchID, "file_id", p.FileID, "undo", r.undo, "state", p.State,
			"reason", out.reason, "error", out.err)
	}
	e.pageChangedLocked(b, p)
	e.cond.Broadcast()
}

// uploadTurn（去向是 folder）：等轮到 p 上传——这一批里排在它前面的页都有了结果（传完、跳过、失败）才轮到它，新文件在
// 文件夹里的先后就和来源一致（生成、编码照样同时做 Workers 页，只有预检和上传一页一页来）。前面有正在处理的页就等它；
// 前面有回到 pending 却还没派出去的页（它那一步遇到暂停，或者刚点了"重试失败的"）时返回 false：p 也回到 pending，让前面的
// 先做，之后重新生成。已经传完的页不动，所以重试的页排在它们后面。
func (e *Executor) uploadTurn(r *run, p *Page) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for {
		ahead := false
		for _, q := range r.b.Pages {
			if q == p {
				break
			}
			if r.busy[q] {
				ahead = true
				break
			}
			if q.State == PagePending {
				return false
			}
		}
		if !ahead {
			return true
		}
		e.cond.Wait()
	}
}

// pageChangedLocked：一页变了，过一会儿写盘，发事件。
func (e *Executor) pageChangedLocked(b *Batch, p *Page) {
	e.dirty[b] = true
	c := p.clone()
	e.events.push(Event{Batch: b.status(false), Page: &c})
}

func (e *Executor) batchChangedLocked(b *Batch) {
	e.events.push(Event{Batch: b.status(false)})
}

// emitter 在单独的协程里按顺序发事件（不在持锁时调页面的事件）。
type emitter struct {
	emit func(Event)
	mu   sync.Mutex
	q    []Event
	wake chan struct{}
	done chan struct{}
}

func newEmitter(emit func(Event)) *emitter {
	em := &emitter{emit: emit, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go em.loop()
	return em
}

func (em *emitter) push(ev Event) {
	if em.emit == nil {
		return
	}
	em.mu.Lock()
	em.q = append(em.q, ev)
	em.mu.Unlock()
	select {
	case em.wake <- struct{}{}:
	default:
	}
}

func (em *emitter) loop() {
	for {
		select {
		case <-em.wake:
		case <-em.done:
			return
		}
		em.mu.Lock()
		q := em.q
		em.q = nil
		em.mu.Unlock()
		for _, ev := range q {
			em.emit(ev)
		}
	}
}

func (em *emitter) close() { close(em.done) }
