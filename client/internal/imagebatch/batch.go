// Package imagebatch 是批量修图的执行器（requirements 5.12"图像处理页"；约定见 client/BRIDGE.md 的"批量处理"和
// "图像处理的操作"）：
//
//   - 一批是一组页（≤ 2000；项目里的页或本机图片）和一个操作列表（imaging/imageops），去向是原位置、文件夹或本机文件夹
//     （[Executor.StartOps]）。同一时间只跑一批（处理或撤销），一批里同时最多处理 [Workers] 页；每页：取当前版本（壳自己带
//     会话发 GET snapshots，同时记进图片的来源记录）→ 按操作列表合成参数、在缩小图上自动测（imageops.Compose）→ 从原图全尺寸
//     生成、编码、封面 → 按去向交出去（原位置是 POST edit，带 batch_id 和开始时读到的版本号）。
//   - 内存和修图窗口的保存、封面、切块共用一个预算（[Config.Engine] 的，Generate 里排队等），一页单独就超预算才算
//     too_large。修图窗口的保存不受批量影响。
//   - 批次记录存客户端数据目录（[Config.Dir]，一批一个 JSON 文件，写临时文件再改名），最多留最近 [MaxBatches] 批。
//     启动时 running → paused（closed）、处理中的页 → pending、undoing → undo_paused。
//   - 401 → 暂停（auth_required）；换服务器地址 → 暂停（server_changed）；退出时暂停（closed）、把记录写好。
//   - 撤销：done 的页 POST restore（恢复到这一页处理前的版本，expected_version_no 是这一批生成的版本号）。
//
// 记录不是每变一次就写盘（一批 2000 页时每次要写几百 KB）：页的变化最多每 [saveEvery] 写一次，开始、暂停、结束、退出时
// 立即写。没来得及写的页靠 server 上的记录补回来：重新处理时发现当前版本就是这一批生成的（edit_ops.batch_id），直接算
// done；撤销时 409 而当前版本是恢复到处理前那一版的 restore，算撤销成功。
package imagebatch

import (
	"encoding/json"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
)

// 批次的状态。
const (
	StateRunning    = "running"
	StatePaused     = "paused"
	StateFinished   = "finished"
	StateUndoing    = "undoing"
	StateUndoPaused = "undo_paused"
	StateUndone     = "undone"
)

// 暂停的原因。
const (
	PauseUser          = "user"
	PauseClosed        = "closed"
	PauseAuthRequired  = "auth_required"
	PauseServerChanged = "server_changed"
)

// 页的状态。
const (
	PagePending    = "pending"
	PageProcessing = "processing"
	PageDone       = "done"
	PageSkipped    = "skipped"
	PageFailed     = "failed"
)

// 跳过的原因。
const (
	ReasonUnchanged         = "unchanged"          // 参数没有变化
	ReasonChanged           = "changed"            // 处理期间这一页出了新版本（409 conflict）
	ReasonDeleted           = "deleted"            // 文件已删除（404）
	ReasonTooLarge          = "too_large"          // 图太大，不能在本机修
	ReasonUnsupported       = "unsupported"        // 原图解不了
	ReasonSourceUnavailable = "source_unavailable" // 原图取不到
	ReasonDuplicate         = "duplicate"          // 存成新文件：server 说内容重复（M17）
)

// 去向（M17，BRIDGE.md 的 Dest）。
const (
	DestInplace = "inplace" // 原位置：每页一个 edit 新版本
	DestFolder  = "folder"  // 当新文件传到一个文件夹
	DestLocal   = "local"   // 写到本机文件夹
)

// Dest 是一批的去向。给页面的写法（snake_case）：inplace `{type}`，folder `{type, folder_id}`，local `{type, path}`。
type Dest struct {
	Type     string `json:"type"`
	FolderID string `json:"folder_id,omitempty"`
	// Path 是本机的输出文件夹（local）。
	Path string `json:"path,omitempty"`
}

// OpNote 是一页上测不了、跳过的一种操作（M19-6，BRIDGE.md 的 BatchPage.unavailable：现在只有找不了印章时的 seal）。
type OpNote struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

// Output 是一页存成的新文件（M17）：folder 是新文件的 id，local 是写出的路径。
type Output struct {
	FileID *string `json:"file_id"`
	Path   *string `json:"path"`
}

// 撤销的结果。
const (
	UndoDone    = "done"
	UndoSkipped = "skipped"
	UndoFailed  = "failed"
)

// Version 是一页的一个版本。
type Version struct {
	SnapshotID string `json:"snapshot_id"`
	VersionNo  int64  `json:"version_no"`
}

// PageError 是失败的原因（server 的错误码和说明，或壳的错误码）。
type PageError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Page 是一批里的一页（BRIDGE.md 的 BatchPage），也是记录里的写法。
type Page struct {
	// FileID：来源是本机图片时为空，LocalID 是它的编号（M17）。Name 是这一页的文件名（imageops 开的批才有）。
	FileID  string  `json:"file_id"`
	LocalID *string `json:"local_id"`
	Name    *string `json:"name"`
	State   string  `json:"state"`
	// Before 是开始处理这一页时的当前版本；After 是这一批生成的版本（done）。
	Before *Version `json:"before"`
	After  *Version `json:"after"`
	// Settings 是这一页保存的 settings（done）。
	Settings *imageedit.Settings `json:"settings"`
	Reason   *string             `json:"reason"`
	// Error：failed 时是处理的错误；Undo 是 failed 时是撤销的错误。
	Error *PageError `json:"error"`
	Undo  *string    `json:"undo"`
	// Output 是存成的新文件（去向是 folder、local 的 done）。
	Output *Output `json:"output"`
	// Unavailable 是这一页上测不了、跳过的操作（M19-6；只在 done、skipped 的页上有，每种操作一项，没有为 nil）。
	Unavailable []OpNote `json:"unavailable"`
	UpdatedAt   int64    `json:"updated_at"`
	// Attempted 只在记录里（给页面的 BatchPage 不带）：这一页派出去处理过。撤销时这样的页即使记录不是 done 也要查一次
	// server 上有没有这一批的 edit（edit 传上去了、记录没记成 done：退出、被杀、响应丢了）。在发 edit 之前写盘
	// （attemptedSaved：写盘的记录里已经有它）。
	Attempted      bool `json:"attempted,omitempty"`
	attemptedSaved bool
	// localPath 是本机图片的路径（只在内存里：来源是本机的批次不存盘）。
	localPath string
}

// Batch 是一批的记录（存在 Config.Dir/<batch_id>.json）。
type Batch struct {
	BatchID   string `json:"batch_id"`
	ProjectID string `json:"project_id"`
	ServerURL string `json:"server_url"`
	Label     string `json:"label"`
	// Dest 是去向（M17；之前的记录没有，读出来当 inplace）。OpList 是操作列表（[Executor.StartOps] 开的批总有，可以是空的；
	// 为 nil 的是旧版本客户端用 imageedit_batch_start 开的批，记录里是另一套参数 ops，读出来不认：只能撤销，见 [Batch.legacy]）。
	// Current 是带【手动】的操作生效的那一页在 Pages 里的下标（没有为 nil）。
	Dest         Dest          `json:"dest"`
	OpList       []imageops.Op `json:"op_list"`
	Current      *int          `json:"current,omitempty"`
	State        string        `json:"state"`
	PausedReason *string       `json:"paused_reason"`
	CreatedAt    int64         `json:"created_at"`
	FinishedAt   *int64        `json:"finished_at"`
	UndoneAt     *int64        `json:"undone_at"`
	Pages        []*Page       `json:"pages"`
}

// volatile：去向是 folder、local 的批次不存盘、不能撤销（BRIDGE.md）。
func (b *Batch) volatile() bool { return b.Dest.Type != DestInplace }

// legacy：旧版本客户端用 imageedit_batch_start（2026-12-09 删了）开的批，记录里没有操作列表。撤销只用各页处理前后的版本，照常能撤销；
// 继续处理不行（那套参数这个客户端不再认）。
func (b *Batch) legacy() bool { return b.OpList == nil }

// Counts 是各状态的页数。
type Counts struct {
	Total       int `json:"total"`
	Pending     int `json:"pending"`
	Processing  int `json:"processing"`
	Done        int `json:"done"`
	Skipped     int `json:"skipped"`
	Failed      int `json:"failed"`
	UndoDone    int `json:"undo_done"`
	UndoSkipped int `json:"undo_skipped"`
	UndoFailed  int `json:"undo_failed"`
}

// Status 是 BRIDGE.md 的 BatchStatus（imageedit_batch_* 的结果、imageedit:batch 事件的 batch）。
type Status struct {
	BatchID      string        `json:"batch_id"`
	ProjectID    string        `json:"project_id"`
	ServerURL    string        `json:"server_url"`
	Label        string        `json:"label"`
	Dest         Dest          `json:"dest"`
	OpList       []imageops.Op `json:"op_list"`
	State        string        `json:"state"`
	PausedReason *string       `json:"paused_reason"`
	Counts       Counts        `json:"counts"`
	CreatedAt    int64         `json:"created_at"`
	FinishedAt   *int64        `json:"finished_at"`
	UndoneAt     *int64        `json:"undone_at"`
	// Pages 只在要时带（按 fileIds 的顺序）。
	Pages []Page `json:"pages,omitempty"`
}

// Event 是 imageedit:batch 事件：页的状态变了时带这一页，批次本身变了时 Page 为 nil。
type Event struct {
	Batch Status `json:"batch"`
	Page  *Page  `json:"page"`
}

func (b *Batch) counts() Counts {
	c := Counts{Total: len(b.Pages)}
	for _, p := range b.Pages {
		switch p.State {
		case PagePending:
			c.Pending++
		case PageProcessing:
			c.Processing++
		case PageDone:
			c.Done++
		case PageSkipped:
			c.Skipped++
		case PageFailed:
			c.Failed++
		}
		if p.Undo != nil {
			switch *p.Undo {
			case UndoDone:
				c.UndoDone++
			case UndoSkipped:
				c.UndoSkipped++
			case UndoFailed:
				c.UndoFailed++
			}
		}
	}
	return c
}

// status 是批次的快照（调用方持有 Executor.mu）。
func (b *Batch) status(pages bool) Status {
	st := Status{BatchID: b.BatchID, ProjectID: b.ProjectID, ServerURL: b.ServerURL, Label: b.Label,
		Dest: b.Dest, OpList: b.OpList,
		State: b.State, PausedReason: copyStr(b.PausedReason), Counts: b.counts(), CreatedAt: b.CreatedAt,
		FinishedAt: copyInt(b.FinishedAt), UndoneAt: copyInt(b.UndoneAt)}
	if pages {
		st.Pages = make([]Page, len(b.Pages))
		for i, p := range b.Pages {
			st.Pages[i] = p.clone()
		}
	}
	return st
}

// clone 复制一页（发事件、给页面时用，之后工作协程还会改原来的）。
func (p *Page) clone() Page {
	c := *p
	if p.Before != nil {
		v := *p.Before
		c.Before = &v
	}
	if p.After != nil {
		v := *p.After
		c.After = &v
	}
	if p.Settings != nil {
		raw, _ := json.Marshal(p.Settings)
		var st imageedit.Settings
		_ = json.Unmarshal(raw, &st)
		c.Settings = &st
	}
	c.Reason, c.Undo = copyStr(p.Reason), copyStr(p.Undo)
	c.Attempted, c.attemptedSaved, c.localPath = false, false, ""
	c.LocalID, c.Name = copyStr(p.LocalID), copyStr(p.Name)
	if p.Error != nil {
		e := *p.Error
		c.Error = &e
	}
	return c
}

func copyStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyInt(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func str(s string) *string { return &s }
