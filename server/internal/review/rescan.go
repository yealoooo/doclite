package review

import (
	"context"
	"maps"
	"strconv"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/file"
	"doclite/server/internal/folder"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
)

// 重扫（requirements 5.6、5.8）：`POST /api/files/{fid}/rescan`，请求格式同上传（file.Service.Receive）。修图、恢复旧版本
// （5.12，edit.go）也走这里的 [Service.addVersion]：
//
//  1. 同一个文件的重扫、修图、恢复串行：进程内按 file_id 的互斥（硬性规则 16），包住"定版本号 → 传 S3 → 写库"；
//  2. 预判（不加锁）：重扫不是已驳回 409 invalid_state（details 带现在的审核状态和当前版本：上一次重扫已经成功，或者
//     刚被修图、恢复旧版本后回去审核了）；修图、恢复的当前版本号不是
//     expected_version_no 409 conflict；记下当前版本号 v；
//  3. 事务外把原图和封面传到默认存储，key 是 v+1（重扫先查重：和项目里别的文件（当前版本或它的原图）或自己的当前版本
//     内容相同 409 duplicate_content，和自己更早的版本相同放行）；恢复不传对象；
//  4. 短事务：文件树共享锁 → files 行 → 重读：已删除 404、同第 2 步的检查 → 存储配置行（重扫另拿内容锁、复查重；恢复
//     另拿内容锁、重读被恢复的那一版）→ 追加快照 →（重扫）按文件夹生效的流程建处理任务 →（已驳回时）轮次 +1、
//     分回最近一次驳回它的人（不能再审时 → 待分配、日志记 skipped_reviewer）→ 记日志；
//  5. 提交后发 files.changed（建了处理任务时叫醒后台任务执行器）。写库失败留下的对象只记警告（孤儿对象）。
//
// 断网重试不适用于重扫：成功之后文件已经不是已驳回，重试得到 409 invalid_state；修图重试得到 409 conflict。

// VersionResponse 是存了新版本（重扫、修图、恢复）的响应（201）：字段同上传（file_name 不变，renamed 总是 false），另加
// 所在文件夹、审核状态、之后的轮次和分给的审核人（没分配时为 null）。
type VersionResponse struct {
	file.IngestResponse
	FolderID     uuid.UUID  `json:"folder_id"`
	ReviewStatus string     `json:"review_status"`
	ReviewRound  int        `json:"review_round"`
	ReviewerID   *uuid.UUID `json:"reviewer_id"`
}

// newVersion 是给一个文件追加一版的一种做法（重扫、修图、恢复），由 [Service.addVersion] 执行。
type newVersion struct {
	// action 是日志的 action。
	action string
	// expected 是要求的当前版本号；0 表示用预判时读到的（重扫）。
	expected int
	// check 在预判（不加锁）和锁住 files 行重读之后各调一次：状态、当前版本号是不是 want。
	check func(ctx context.Context, q db.Querier, f *fileState, want int) error
	// stage 在事务外把新版本的对象传到存储；恢复不传对象，为 nil。
	stage func(ctx context.Context, version int) (*file.Staged, error)
	// insert 在事务里（check 之后）拿存储配置行（和内容锁）、插入新快照（版本号 f.VersionNo + 1）并返回它。
	insert func(ctx context.Context, tx pgx.Tx, f *fileState, st *file.Staged) (*file.Snapshot, error)
	// detail 是日志 detail 里另加的项（insert 里还可以往里加）。
	detail map[string]any
	// inserted（可为 nil）在插入新快照之后、改审核状态之前调用（同一个事务；f.Status 是插入前的审核状态）：返回错误时整个回滚。
	inserted func(ctx context.Context, tx pgx.Tx, f *fileState, snap *file.Snapshot) error
	// auto：按页所在文件夹生效的流程建处理任务（文件夹自动处理：只有重扫）。
	auto bool
}

// addVersion 按 nv 给文件追加一版（步骤见本文件开头；项目授权已经查过）。ctx 要已经脱离请求的取消（context.WithoutCancel）。
func (s *Service) addVersion(ctx context.Context, userID, projectID, fileID uuid.UUID, nv newVersion) (*VersionResponse, error) {
	unlock := s.versions.Lock(fileID)
	defer unlock()

	want, err := s.precheckVersion(ctx, projectID, fileID, nv)
	if err != nil {
		return nil, err
	}
	v := &versionWrite{userID: userID, projectID: projectID, fileID: fileID, nv: nv, want: want}
	if nv.stage != nil {
		if v.staged, err = nv.stage(ctx, want+1); err != nil {
			return nil, err
		}
	}

	var out *VersionResponse
	queued := false
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		var err error
		out, queued, err = s.writeVersion(ctx, tx, ev, v)
		return err
	})
	if err != nil {
		if v.staged != nil {
			v.staged.Orphans(ctx)
		}
		return nil, err
	}
	if queued {
		s.files.WakeAuto()
	}
	return out, nil
}

// precheckVersion 是不加锁的预判（第 2 步）：文件不在 404，nv.check 不通过照它的错；返回要求的当前版本号。
func (s *Service) precheckVersion(ctx context.Context, projectID, fileID uuid.UUID, nv newVersion) (int, error) {
	pre, err := rereadFiles(ctx, s.pool, projectID, []uuid.UUID{fileID})
	if err != nil {
		return 0, err
	}
	if len(pre) == 0 {
		return 0, errFileNotFound
	}
	want := nv.expected
	if want == 0 {
		want = pre[0].VersionNo
	}
	if err := nv.check(ctx, s.pool, pre[0], want); err != nil {
		return 0, err
	}
	return want, nil
}

// versionWrite 是 addVersion 在事务里要写的一版：want 是要求的当前版本号，staged 是事务外传好的对象（恢复为 nil）。
type versionWrite struct {
	userID, projectID, fileID uuid.UUID
	nv                        newVersion
	want                      int
	staged                    *file.Staged
}

// writeVersion 是第 4 步的短事务：锁文件、重读复查、插入快照、建处理任务、改审核状态、记日志、加事件；queued：建了处理任务。
func (s *Service) writeVersion(ctx context.Context, tx pgx.Tx, ev *events.Pending, v *versionWrite) (*VersionResponse, bool, error) {
	projectID, fileID, nv := v.projectID, v.fileID, v.nv
	locked, err := s.lockFiles(ctx, tx, projectID, []uuid.UUID{fileID})
	if err != nil {
		return nil, false, err
	}
	f := locked.byID[fileID]
	if f == nil {
		return nil, false, errFileNotFound
	}
	if err := nv.check(ctx, tx, f, v.want); err != nil {
		return nil, false, err
	}
	snap, err := nv.insert(ctx, tx, f, v.staged)
	if err != nil {
		return nil, false, err
	}
	if nv.inserted != nil {
		if err := nv.inserted(ctx, tx, f, snap); err != nil {
			return nil, false, err
		}
	}
	queued := false
	if nv.auto {
		if queued, err = s.files.EnqueueAuto(ctx, tx, file.NewVersion{ProjectID: projectID, FolderID: f.FolderID,
			FileID: fileID, SnapshotID: snap.ID, VersionNo: snap.VersionNo, CreatedBy: v.userID}); err != nil {
			return nil, false, err
		}
	}
	ra, err := s.reviewAfterVersion(ctx, tx, projectID, f)
	if err != nil {
		return nil, false, err
	}
	if err := s.withPaths(ctx, tx, []*fileState{f}); err != nil {
		return nil, false, err
	}
	if err := file.WriteLogs(ctx, tx, file.Log{ProjectID: projectID, FileID: fileID, Action: nv.action,
		OperatorID: v.userID, Detail: ra.logDetail(f, snap, nv.detail)}); err != nil {
		return nil, false, err
	}
	r := file.SnapshotResponse(snap)
	r.FolderFileID, r.FileName, r.SortNo = f.FolderFileID, f.FileName, f.SortNo
	out := &VersionResponse{IngestResponse: r, FolderID: f.FolderID, ReviewStatus: ra.status, ReviewRound: ra.round,
		ReviewerID: ra.reviewer}
	ev.Add(filesChanged(projectID, []*fileState{f}))
	return out, queued, nil
}

// versionReview 是存了新版本之后的审核状态、轮次、审核人（没分配为 nil）；back 是分回去的情况（不是从已驳回来的为 nil）。
type versionReview struct {
	status   string
	round    int
	reviewer *uuid.UUID
	back     *backTo
}

// reviewAfterVersion：已驳回的文件存了新版本后轮次 +1、分回最近一次驳回它的人（不能再审时 → 待分配），写审核状态和轮次；
// 别的状态不变。
func (s *Service) reviewAfterVersion(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, f *fileState) (versionReview, error) {
	out := versionReview{status: f.Status, round: f.Round}
	if f.Open != nil {
		out.reviewer = &f.Open.ReviewerID
	}
	if f.Status != folder.ReviewRejected {
		return out, nil
	}
	last, err := latestResult(ctx, tx, f.FileID, resultRejected)
	if err != nil {
		return out, err
	}
	next, err := s.reassignBack(ctx, tx, projectID, f, last)
	if err != nil {
		return out, err
	}
	out = versionReview{status: next.status, round: f.Round + 1, reviewer: next.reviewerID, back: next}
	return out, s.folders.SetReviewStatusAndRound(ctx, tx, f.FileID, out.status, out.round)
}

// logDetail 是新版本那条日志的 detail：文件夹、文件、版本号、之后的轮次和审核状态，加上 extra（做法另加的项）和分回去的情况。
func (v versionReview) logDetail(f *fileState, snap *file.Snapshot, extra map[string]any) map[string]any {
	d := map[string]any{"folder": f.FolderName, "folder_path": f.FolderPath, "file_name": f.FileName,
		"version_no": snap.VersionNo, "review_round": v.round, "review_status": v.status}
	maps.Copy(d, extra)
	if v.back != nil {
		v.back.describe(d)
	}
	return d
}

// Rescan 把收好的重扫件追加为文件的新版本（rescan 快照、轮次 +1、分回审核人；项目授权已经查过）。ctx 要已经脱离
// 请求的取消（context.WithoutCancel）。
func (s *Service) Rescan(ctx context.Context, userID, projectID, fileID uuid.UUID, u *file.Upload) (*VersionResponse, error) {
	return s.addVersion(ctx, userID, projectID, fileID, newVersion{
		action: file.ActionRescan,
		check: func(_ context.Context, _ db.Querier, f *fileState, want int) error {
			return checkRescannable(f, want)
		},
		stage: func(ctx context.Context, version int) (*file.Staged, error) {
			if err := s.files.FindDuplicate(ctx, s.pool, projectID, u.SHA256, &fileID); err != nil {
				return nil, err
			}
			return s.files.Stage(ctx, projectID, fileID, version, u)
		},
		insert: func(ctx context.Context, tx pgx.Tx, _ *fileState, st *file.Staged) (*file.Snapshot, error) {
			if err := s.files.Lock(ctx, tx, projectID, st); err != nil {
				return nil, err
			}
			if err := s.files.FindDuplicate(ctx, tx, projectID, u.SHA256, &fileID); err != nil {
				return nil, err
			}
			snap := st.Snapshot(file.SnapshotRescan, userID)
			return snap, file.InsertSnapshot(ctx, tx, snap)
		},
		detail: map[string]any{"upload_name": u.FileName},
		auto:   true,
	})
}

// NotRejectedDetails 是重扫 409 invalid_state 的 details：文件现在的审核状态和当前版本。离开"已驳回"的除了重扫，还有
// 修图、恢复旧版本（requirements 5.12），客户端据此区分"上一次重扫已经成功"（当前版本是 rescan）和"刚被修图、恢复后回去
// 审核了"（edit、restore）。
type NotRejectedDetails struct {
	ReviewStatus string `json:"review_status"`
	VersionNo    int    `json:"version_no"`
	SnapshotType string `json:"snapshot_type"`
}

// checkRescannable：不是已驳回 409 invalid_state；当前版本号不是 version 409 conflict。
func checkRescannable(f *fileState, version int) error {
	if f.Status != folder.ReviewRejected {
		return httpx.InvalidState("文件现在不是已驳回的，不需要重扫（可能上一次重扫已经成功，或者刚被修图、恢复旧版本后回去" +
			"审核了），请刷新").WithDetails(NotRejectedDetails{ReviewStatus: f.Status, VersionNo: f.VersionNo,
			SnapshotType: f.SnapshotType})
	}
	if f.VersionNo != version {
		return httpx.Conflict("", "文件的版本刚刚变了（现在是 v"+strconv.Itoa(f.VersionNo)+"），请刷新后重试").Tagged(ErrVersionChanged)
	}
	return nil
}

// keyedMutex 是按 file_id 的进程内互斥：没人持有、也没人在等的 id 不占内存。零值可用。
type keyedMutex struct {
	mu sync.Mutex
	m  map[uuid.UUID]*keyedEntry
}

type keyedEntry struct {
	mu   sync.Mutex
	refs int
}

// Lock 拿 id 的锁，返回解锁函数。
func (k *keyedMutex) Lock(id uuid.UUID) (unlock func()) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[uuid.UUID]*keyedEntry{}
	}
	e := k.m[id]
	if e == nil {
		e = &keyedEntry{}
		k.m[id] = e
	}
	e.refs++
	k.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(k.m, id)
		}
		k.mu.Unlock()
	}
}
