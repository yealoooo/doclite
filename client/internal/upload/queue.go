package upload

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"doclite/client/internal/serverapi"
	"doclite/imaging/membudget"
)

// Events 是队列发给页面的事件（internal/shell 用 Wails 的事件发出去，名字见 web/src/lib/scan-queue.ts）。
// 实现不能阻塞，也不能回调 Queue（可能在 Queue 的锁外、但在工作协程里调用）。
type Events interface {
	// ItemChanged：upload:item（新的或更新的项）。
	ItemChanged(it *Item)
	// ItemRemoved：upload:item-removed（热文件夹的文件在上传前不见了）。
	ItemRemoved(id int64)
	// Progress：upload:progress（约 250 毫秒一次）。
	Progress(id, sent, size int64)
	// StateChanged：upload:state（统计、暂停、正在传的组数变了）。
	StateChanged(st QueueStatus)
	// AuthRequired：upload:auth-required（401，队列暂停）。
	AuthRequired()
	// UpgradeRequired：upload:upgrade-required（426，队列暂停）。
	UpgradeRequired(details json.RawMessage)
	// HotfolderChanged：hotfolder:state。
	HotfolderChanged(st HotStatus)
}

// maxGroups：最多同时上传几个子文件夹（requirements 第 6 节：≤ 2 个子文件夹并行，同一子文件夹串行）。
const maxGroups = 2

// stateDebounce：统计变化后合并这么久再发 upload:state。
const stateDebounce = 250 * time.Millisecond

// Queue 是上传队列的调度：同一组（服务器 + 目标文件夹 + 子路径）按文件名自然顺序串行，最多 maxGroups 组同时传，
// 组之间先发现的先传；401、426 时整个队列暂停（只在内存里，重新登录、upload_resume、重启壳后继续）。
type Queue struct {
	store *Store
	api   *serverapi.Client
	// mem 是生成封面时整张解码占的内存预算（[MakeCover]；和切块、修图共用进程的那一个）。
	mem *membudget.Budget
	log *slog.Logger
	ev  Events

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	mu sync.Mutex
	// paused 是整个队列暂停的原因；nil 表示没暂停。
	paused *Pause
	// running：正在上传的组 → 项。
	running map[string]int64
	// inactive：被暂停的来源（热文件夹没在运行时有 hotfolder），它们的项不参与调度。
	inactive map[string]bool
	// netTrouble：出现过"连不上服务器"类的错误；之后第一次有文件入库时，把等这类错误重试的项提前到现在。
	netTrouble bool
	// last 是最近一次算出的整体状态（托盘用，不为每次刷新查库）。
	last       QueueStatus
	stateTimer *time.Timer
	started    bool
	// known 是热文件夹运行时记着的已入队文件（hotfolder.go）；删掉热文件夹的行时从里面拿掉，文件再出现时重新入队。
	known *knownPaths
}

// NewQueue 建调度器（还没开始，见 [Queue.Start]）：api 发请求（和页面共用会话），mem 是生成封面的内存预算。热文件夹这个来源
// 一开始是暂停的（热文件夹开始运行时打开）。
func NewQueue(store *Store, api *serverapi.Client, mem *membudget.Budget, log *slog.Logger, ev Events) *Queue {
	ctx, cancel := context.WithCancel(context.Background())
	return &Queue{
		store: store, api: api, mem: mem, log: log, ev: ev,
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1),
		running:  map[string]int64{},
		inactive: map[string]bool{SourceHotfolder: true},
		last:     QueueStatus{PausedSources: []string{}},
	}
}

// Start 开始调度。
func (q *Queue) Start() {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	q.started = true
	q.mu.Unlock()
	q.wg.Add(2)
	go q.loop()
	go q.purgeLoop()
	q.markDirty()
}

// purgeAfter：已入库、内容重复的项结束这么久以后，本地文件也不在了，就从库里删掉（库只增不减）。
// purgeEvery：多久清理一次（壳常驻托盘，可能几周不退出）。
const (
	purgeAfter = 30 * 24 * time.Hour
	purgeEvery = 24 * time.Hour
)

// purgeLoop 启动时清理一次，之后每 purgeEvery 一次。
func (q *Queue) purgeLoop() {
	defer q.wg.Done()
	t := time.NewTicker(purgeEvery)
	defer t.Stop()
	for {
		q.purge()
		select {
		case <-q.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// purge 删掉早就结束、本地文件已经不在了的项。
func (q *Queue) purge() {
	purged, err := q.store.purgeFinished(q.ctx, nowMS()-purgeAfter.Milliseconds())
	if err != nil {
		if q.ctx.Err() == nil {
			q.log.Warn("上传队列：清理早已结束的项失败", "err", err)
		}
		return
	}
	if len(purged) == 0 {
		return
	}
	for _, p := range purged {
		q.forgetKnown(p.Source, p.PathKey)
	}
	q.log.Info("上传队列：清理了早已结束、本地文件也不在了的项", "count", len(purged))
	q.markDirty()
}

// setKnown 记下热文件夹运行时的已入队文件（停下时传 nil）。
func (q *Queue) setKnown(k *knownPaths) {
	q.mu.Lock()
	q.known = k
	q.mu.Unlock()
}

// forgetKnown：热文件夹的一行被删掉了，下次扫描时这个文件（如果又出现）重新入队。
func (q *Queue) forgetKnown(source, pathKey string) {
	if source != SourceHotfolder {
		return
	}
	q.mu.Lock()
	k := q.known
	q.mu.Unlock()
	if k != nil {
		k.forget(pathKey)
	}
}

// Stop 停止调度，最多等 timeout 让正在传的停下来（没传完的下次启动时从头再来：库里"上传中"回到"排队"）。
func (q *Queue) Stop(timeout time.Duration) {
	q.cancel()
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		q.log.Warn("上传队列没能在时限内停下")
	}
}

// Wake 让调度器马上看一次有没有可以开始的项。
func (q *Queue) Wake() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) loop() {
	defer q.wg.Done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		q.schedule()
		select {
		case <-q.ctx.Done():
			return
		case <-q.wake:
		case <-t.C:
		}
	}
}

func groupKey(it *Item) string {
	return it.ServerURL + "\x00" + it.TargetFolderID + "\x00" + RelKey(it.RelDir)
}

func (q *Queue) activeSourcesLocked() []string {
	var out []string
	for _, src := range []string{SourceHotfolder, SourceManual} {
		if !q.inactive[src] {
			out = append(out, src)
		}
	}
	return out
}

// schedule 取各组的队首，能开始的（排队、到了重试时间、这一组没在传）开始传，直到占满 maxGroups。
func (q *Queue) schedule() {
	q.mu.Lock()
	if q.paused != nil || len(q.running) >= maxGroups || q.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	sources := q.activeSourcesLocked()
	q.mu.Unlock()
	server := q.api.Server()
	if server == "" {
		return
	}
	heads, err := q.store.Heads(q.ctx, server, sources)
	if err != nil {
		if q.ctx.Err() == nil {
			q.log.Error("上传队列：取队首失败", "err", err)
		}
		return
	}
	now := nowMS()
	for _, h := range heads {
		if h.Status != StatusQueued {
			continue
		}
		if h.NextAttemptAt != nil && *h.NextAttemptAt > now {
			// 系统时间往回调过：下次重试时间比"现在 + 5 分钟"还晚的按 5 分钟算。
			if limit := now + maxRetryDelay.Milliseconds(); *h.NextAttemptAt > limit {
				h.NextAttemptAt = int64Ptr(limit)
				q.save(h)
			}
			continue
		}
		key := groupKey(h)
		q.mu.Lock()
		if q.paused != nil || len(q.running) >= maxGroups {
			q.mu.Unlock()
			return
		}
		if _, busy := q.running[key]; busy {
			q.mu.Unlock()
			continue
		}
		if !q.api.HasSession() {
			q.mu.Unlock()
			// 没有会话 Cookie（没登录、退出了、到期了）：不发请求，直接按 401 暂停。
			q.pause(PauseAuth, "登录已失效，上传已暂停。重新登录后自动继续", nil)
			return
		}
		q.running[key] = h.ID
		q.mu.Unlock()
		q.wg.Add(1)
		go q.work(key, h)
	}
}

func (q *Queue) work(key string, it *Item) {
	defer func() {
		q.mu.Lock()
		delete(q.running, key)
		q.mu.Unlock()
		q.wg.Done()
		q.markDirty()
		q.Wake()
	}()
	q.process(it)
}

// pause 暂停整个队列（401 会话失效、426 版本太低）。已经暂停时不重复发事件。
func (q *Queue) pause(reason, message string, details json.RawMessage) {
	q.mu.Lock()
	if q.paused != nil && q.paused.Reason == reason {
		q.mu.Unlock()
		return
	}
	q.paused = &Pause{Reason: reason, Message: message, Details: details, Since: nowMS()}
	q.mu.Unlock()
	q.log.Warn("上传队列暂停", "reason", reason)
	if reason == PauseAuth {
		q.ev.AuthRequired()
	} else {
		q.ev.UpgradeRequired(details)
	}
	q.markDirty()
}

// Resume 清除暂停（upload_resume）。
func (q *Queue) Resume(ctx context.Context) QueueStatus {
	q.mu.Lock()
	was := q.paused
	q.paused = nil
	q.mu.Unlock()
	if was != nil {
		q.log.Info("上传队列继续", "was", was.Reason)
		q.Wake()
	}
	st := q.Status(ctx)
	q.ev.StateChanged(st)
	return st
}

// LoginSucceeded：页面登录成功了（会话代理看到 POST /api/auth/login 成功），401 引起的暂停自动继续。
func (q *Queue) LoginSucceeded() {
	q.mu.Lock()
	resumed := q.paused != nil && q.paused.Reason == PauseAuth
	if resumed {
		q.paused = nil
	}
	q.mu.Unlock()
	if resumed {
		q.log.Info("重新登录了，上传队列继续")
		q.markDirty()
		q.Wake()
	}
}

// setSourceActive 打开或暂停一个来源（热文件夹开始、暂停）。
func (q *Queue) setSourceActive(source string, active bool) {
	q.mu.Lock()
	q.inactive[source] = !active
	q.mu.Unlock()
	q.markDirty()
	q.Wake()
}

// Status 算出整体状态（查一次统计）。
func (q *Queue) Status(ctx context.Context) QueueStatus {
	server := q.api.Server()
	var stats Stats
	if server != "" {
		var err error
		if stats, err = q.store.Stats(ctx, server); err != nil {
			q.log.Error("上传队列：统计失败", "err", err)
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	st := QueueStatus{Stats: stats, Running: len(q.running), PausedSources: []string{}}
	if server != "" {
		st.ServerURL = strPtr(server)
	}
	if q.paused != nil {
		p := *q.paused
		st.Paused = &p
	}
	for _, src := range []string{SourceHotfolder, SourceManual} {
		if q.inactive[src] {
			st.PausedSources = append(st.PausedSources, src)
		}
	}
	q.last = st
	return st
}

// LastStatus 是最近一次算出的整体状态（不查库，托盘用）。
func (q *Queue) LastStatus() QueueStatus {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.last
}

// markDirty：统计可能变了，合并 250 毫秒内的变化再发一次 upload:state。
func (q *Queue) markDirty() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stateTimer != nil {
		return
	}
	q.stateTimer = time.AfterFunc(stateDebounce, func() {
		q.mu.Lock()
		q.stateTimer = nil
		q.mu.Unlock()
		if q.ctx.Err() != nil {
			return
		}
		q.ev.StateChanged(q.Status(q.ctx))
	})
}

// save 写回一项并发 upload:item。写库失败只记日志（下次调度、扫描会再处理）。
func (q *Queue) save(it *Item) {
	if err := q.store.update(context.Background(), it); err != nil {
		q.log.Error("上传队列：写回失败", "id", it.ID, "err", err)
		return
	}
	q.ev.ItemChanged(it)
	q.markDirty()
}

func (q *Queue) remove(it *Item) {
	if err := q.store.Delete(context.Background(), it.ID); err != nil {
		q.log.Error("上传队列：删除失败", "id", it.ID, "err", err)
		return
	}
	q.forgetKnown(it.Source, PathKey(it.LocalPath))
	q.ev.ItemRemoved(it.ID)
	q.markDirty()
}

// Recent 是 upload_recent：当前服务器最近发现的项。
func (q *Queue) Recent(ctx context.Context, limit int, statuses []Status) ([]*Item, error) {
	server := q.api.Server()
	if server == "" {
		return []*Item{}, nil
	}
	limit = min(max(limit, 1), 1000)
	items, err := q.store.Recent(ctx, server, limit, statuses)
	if items == nil {
		items = []*Item{}
	}
	return items, err
}

// RetryFailed 让失败的项重新开始（ids 为空时是全部）：热文件夹的回到"等待写入完成"重新判定，上传按钮的回到排队。
// 返回重试的个数。
func (q *Queue) RetryFailed(ctx context.Context, ids []int64) (int, error) {
	server := q.api.Server()
	if server == "" {
		return 0, nil
	}
	var items []*Item
	err := q.store.inTx(ctx, func(tx *Store) error {
		var err error
		if items, err = tx.Failed(ctx, server, ids); err != nil {
			return err
		}
		for _, it := range items {
			status := StatusQueued
			if it.Source == SourceHotfolder {
				status = StatusWaiting
			}
			resetResult(it, status)
			if err := tx.update(ctx, it); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, it := range items {
		q.ev.ItemChanged(it)
	}
	if len(items) > 0 {
		q.markDirty()
		q.Wake()
	}
	return len(items), nil
}

// resetResult 清掉上一次的结果和错误，重新开始（sha、文件夹、封面都重新来）。
func resetResult(it *Item, status Status) {
	it.Status = status
	it.Attempts = 0
	it.NextAttemptAt = nil
	it.SHA256 = nil
	it.FolderID = nil
	it.FileID = nil
	it.ServerFileName = nil
	it.SortNo = nil
	it.CoverStatus = nil
	it.CoverReason = nil
	it.ErrorCode = nil
	it.ErrorMessage = nil
	it.Warnings = []string{}
	it.DuplicateOf = nil
	it.FinishedAt = nil
}

// LocalFile 是找到的一个本机文件。
type LocalFile struct {
	Path    string
	RelDir  string
	Size    int64
	MtimeNS int64
}

// Skipped 是 pick_and_enqueue_upload 没加入队列的文件。
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// reasonUploading 是 upsert 因为正在上传没加入的原因（热文件夹不把这时的大小和修改时间记成已入队，见 hotScan.enqueue）。
const reasonUploading = "正在上传"

// upsert 把一个本机文件放进队列（在 tx 里）：同一个服务器下一个本地路径只有一行。没有就新加；大小和修改时间没变
// 不重传；变了当新内容（重置这一行，server 上按同名自动改名）。返回加入（或重新开始）的项；没加入时 reason 是原因。
func upsert(ctx context.Context, tx *Store, server, source string, f LocalFile, target string) (*Item, string, error) {
	status := StatusQueued
	if source == SourceHotfolder {
		status = StatusWaiting
	}
	old, err := tx.findByPath(ctx, server, f.Path)
	if err != nil {
		return nil, "", err
	}
	if old == nil {
		it := &Item{Source: source, ServerURL: server, LocalPath: f.Path, FileName: filepath.Base(f.Path), RelDir: f.RelDir,
			TargetFolderID: target, Size: f.Size, MtimeNS: f.MtimeNS, Status: status, Warnings: []string{}}
		return it, "", tx.insert(ctx, it)
	}
	unchanged := old.Size == f.Size && old.MtimeNS == f.MtimeNS
	switch {
	case old.Status == StatusUploading:
		// 正在传：传的时候会核对大小和修改时间，变了自己回到等待。
		return nil, reasonUploading, nil
	case unchanged && source == SourceHotfolder:
		return nil, "没有变化", nil
	case unchanged && (old.Status == StatusWaiting || old.Status == StatusQueued):
		return nil, "已经在上传队列里", nil
	case unchanged && (old.Status == StatusDone || old.Status == StatusDuplicate):
		return nil, "已经上传过（文件没有改动）", nil
	}
	// 变了（新内容），或者上传按钮重新选了失败的文件：按这次的目标从头再来。
	old.Source, old.FileName, old.RelDir, old.TargetFolderID = source, filepath.Base(f.Path), f.RelDir, target
	old.Size, old.MtimeNS = f.Size, f.MtimeNS
	resetResult(old, status)
	return old, "", tx.update(ctx, old)
}

// enqueue 把一批本机文件放进队列（一个事务；出错时整批不加），之后逐项发 upload:item（页面的列表靠它更新）。
func (q *Queue) enqueue(ctx context.Context, server, source string, files []LocalFile, target string) (added []*Item, skipped []Skipped, err error) {
	err = q.store.inTx(ctx, func(tx *Store) error {
		for _, f := range files {
			it, reason, err := upsert(ctx, tx, server, source, f, target)
			if err != nil {
				return err
			}
			if it == nil {
				skipped = append(skipped, Skipped{Path: f.Path, Reason: reason})
				continue
			}
			added = append(added, it)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, it := range added {
		q.ev.ItemChanged(it)
	}
	if len(added) > 0 {
		q.markDirty()
		q.Wake()
	}
	return added, skipped, nil
}

// Enqueue 把上传按钮选的文件加入队列（直接排队），传到 target（选文件夹时 RelDir 是相对路径，逐层建子文件夹）。
func (q *Queue) Enqueue(ctx context.Context, files []LocalFile, target string) (added []int64, skipped []Skipped, err error) {
	items, skipped, err := q.enqueue(ctx, q.api.Server(), SourceManual, files, target)
	if err != nil {
		return nil, nil, err
	}
	added = make([]int64, 0, len(items))
	for _, it := range items {
		added = append(added, it.ID)
	}
	if skipped == nil {
		skipped = []Skipped{}
	}
	return added, skipped, nil
}
