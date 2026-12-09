package folder

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/catalog"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/platform/xslices"
	"doclite/server/internal/project"
)

// 文件的整理（id 是 folder_files 的 id）：改名、移动、复制、删除、批量移动、批量删除（requirements 5.5）。
// 加锁：文件树共享锁 → files 行（id 升序）→ 锁住之后重读 folder_files → folders 行（id 升序）→（复制时）源存储配置行。
// 锁住 folders 行之后做封存检查（catalog.SealedCheck：改名查所在的文件夹，移动查源和目标，复制查目标，删除查所在的
// 文件夹），再查已归类。
// 只改 folder_files（硬性规则 3）；文件的操作写 file_logs（detail 存当时的名字和文件夹路径）；提交后发 files.changed。

// FileUpdated 是 `PATCH /api/folder-files/{id}` 的响应。
type FileUpdated struct {
	FolderFileID uuid.UUID `json:"folder_file_id"`
	FileID       uuid.UUID `json:"file_id"`
	FolderID     uuid.UUID `json:"folder_id"`
	FileName     string    `json:"file_name"`
	SortNo       int       `json:"sort_no"`
	// Renamed：移动时目标文件夹里有同名文件、自动改了名。
	Renamed bool `json:"renamed"`
}

// FileInput 是修改文件的输入；nil 表示不改。
type FileInput struct {
	FileName *string    `json:"file_name"`
	FolderID *uuid.UUID `json:"folder_id"`
}

// lockFolderFiles 在事务里锁住这些文件的 files 行（id 升序），再重读 folder_files（未删除，所在文件夹、项目也未删除）。
// 不在这个项目里的当作不存在。
func lockFolderFiles(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*folderFileRow, error) {
	pre, err := liveFolderFiles(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	fileIDs := make([]uuid.UUID, 0, len(pre))
	for _, e := range pre {
		fileIDs = append(fileIDs, e.FileID)
	}
	if err := file.LockFiles(ctx, tx, fileIDs); err != nil {
		return nil, err
	}
	cur, err := liveFolderFiles(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for id, e := range cur {
		if e.ProjectID != projectID {
			delete(cur, id)
		}
	}
	return cur, nil
}

// lockOneFolderFile 拿文件树共享锁、锁住这个文件，不在（已删除、不在这个项目）404。
func lockOneFolderFile(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID) (*folderFileRow, error) {
	if err := project.LockFileTree(ctx, tx, projectID, false); err != nil {
		return nil, err
	}
	es, err := lockFolderFiles(ctx, tx, projectID, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	e := es[id]
	if e == nil {
		return nil, errFileNotFound
	}
	return e, nil
}

// UpdateFile 改名（撞名 409 conflict）或移动到本项目的另一个文件夹（撞名自动改名，排到末尾）；同时改名和移动时新名字
// 在目标里撞名 409，日志先 rename 后 move。没有变化时不写库、不发事件。
func (s *Service) UpdateFile(ctx context.Context, userID, projectID, id uuid.UUID, in FileInput) (*FileUpdated, error) {
	if in.FileName != nil {
		if err := names.ValidateFileName(*in.FileName); err != nil {
			return nil, httpx.Invalid("%s", err.Error())
		}
	}
	var out *FileUpdated
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		e, err := lockOneFolderFile(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		out = &FileUpdated{FolderFileID: e.ID, FileID: e.FileID, FolderID: e.FolderID, FileName: e.FileName, SortNo: e.SortNo}
		var newName *string
		var destID *uuid.UUID
		if in.FileName != nil && *in.FileName != e.FileName {
			newName = in.FileName
		}
		if in.FolderID != nil && *in.FolderID != e.FolderID {
			destID = in.FolderID
		}
		if newName == nil && destID == nil {
			return nil
		}
		src, dest, paths, err := lockUpdateFolders(ctx, tx, projectID, e, destID, newName != nil)
		if err != nil {
			return err
		}
		mc := moveContext{projectID: projectID, userID: userID, dest: dest, paths: paths}
		name, sortNo, renamed, logs, err := placeUpdatedFile(ctx, tx, mc, e, src, newName, destID != nil)
		if err != nil {
			return err
		}
		out.Renamed = renamed
		if err := updateFolderFile(ctx, tx, e.ID, dest.ID, name, sortNo); err != nil {
			if db.UniqueViolation(err, "ux_folder_files_name") {
				return fileNameConflict(name)
			}
			return err
		}
		if err := file.WriteLogs(ctx, tx, logs...); err != nil {
			return err
		}
		out.FolderID, out.FileName, out.SortNo = dest.ID, name, sortNo
		ev.Add(events.FilesChanged(projectID, []uuid.UUID{src.ID, dest.ID}, []uuid.UUID{e.FileID}))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lockUpdateFolders 锁住文件所在的文件夹和（destID 不为 nil 时）目标文件夹，做封存检查（移动查源和目标，改名查所在的
// 文件夹），返回源、目标（不移动时就是源）和它们的路径。目标不在这个项目或已删除 404。
func lockUpdateFolders(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, e *folderFileRow, destID *uuid.UUID,
	rename bool) (src, dest *folderRow, paths map[uuid.UUID]string, err error) {
	lockIDs := []uuid.UUID{e.FolderID}
	if destID != nil {
		lockIDs = append(lockIDs, *destID)
	}
	locked, err := lockFolders(ctx, tx, lockIDs...)
	if err != nil {
		return nil, nil, nil, err
	}
	src = locked[e.FolderID]
	dest = src
	if destID != nil {
		dest = locked[*destID]
		if dest == nil || dest.Deleted || dest.ProjectID != projectID {
			return nil, nil, nil, errTargetNotFound
		}
		if err := catalog.SealedCheck(ctx, tx, "移入移出文件", src.ID, dest.ID); err != nil {
			return nil, nil, nil, err
		}
	}
	if rename {
		if err := catalog.SealedCheck(ctx, tx, "给里面的文件改名", src.ID); err != nil {
			return nil, nil, nil, err
		}
	}
	paths, err = file.FolderPaths(ctx, tx, lockIDs)
	if err != nil {
		return nil, nil, nil, err
	}
	return src, dest, paths, nil
}

// placeUpdatedFile 定改名、移动之后的名字和排序号，返回要写的日志（先 rename 后 move）：改名时新名字在目标里撞名 409；
// 只移动时撞名自动改名（renamed）；移动的排到目标末尾。
func placeUpdatedFile(ctx context.Context, tx pgx.Tx, mc moveContext, e *folderFileRow, src *folderRow, newName *string,
	move bool) (name string, sortNo int, renamed bool, logs []file.Log, err error) {
	name, sortNo = e.FileName, e.SortNo
	if newName != nil {
		taken, err := nameTaken(ctx, tx, mc.dest.ID, *newName, e.ID)
		if err != nil {
			return "", 0, false, nil, err
		}
		if taken {
			return "", 0, false, nil, fileNameConflict(*newName)
		}
		logs = append(logs, file.Log{ProjectID: mc.projectID, FileID: e.FileID, Action: file.ActionRename, OperatorID: mc.userID,
			Detail: map[string]any{"from": e.FileName, "to": *newName, "folder": src.FolderName, "folder_path": mc.paths[src.ID]}})
		name = *newName
	}
	if move {
		if newName == nil {
			if name, err = freeName(ctx, tx, mc.dest.ID, e.FileName); err != nil {
				return "", 0, false, nil, err
			}
			renamed = name != e.FileName
		}
		if sortNo, err = nextSortNo(ctx, tx, mc.dest.ID); err != nil {
			return "", 0, false, nil, err
		}
		logs = append(logs, mc.log(e, src, name, renamed))
	}
	return name, sortNo, renamed, logs, nil
}

// moveContext 是写移动日志要的：谁、在哪个项目里、移到哪个文件夹，源和目标文件夹的路径。
type moveContext struct {
	projectID, userID uuid.UUID
	dest              *folderRow
	paths             map[uuid.UUID]string
}

// log 是把 e 从 src 移到目标、名字成了 name 的 move 日志（renamed：撞名自动改了名）。
func (mc moveContext) log(e *folderFileRow, src *folderRow, name string, renamed bool) file.Log {
	d := map[string]any{"from": src.FolderName, "to": mc.dest.FolderName, "from_path": mc.paths[src.ID],
		"to_path": mc.paths[mc.dest.ID], "file_name": name}
	if renamed {
		d["renamed_from"] = e.FileName
	}
	return file.Log{ProjectID: mc.projectID, FileID: e.FileID, Action: file.ActionMove, OperatorID: mc.userID, Detail: d}
}

// FileCopied 是复制的响应（201）。
type FileCopied struct {
	FolderFileID uuid.UUID `json:"folder_file_id"`
	// FileID 是新文件的 file_id。
	FileID     uuid.UUID `json:"file_id"`
	SnapshotID uuid.UUID `json:"snapshot_id"`
	FolderID   uuid.UUID `json:"folder_id"`
	FileName   string    `json:"file_name"`
	SortNo     int       `json:"sort_no"`
	Renamed    bool      `json:"renamed"`
}

// CopyFile 复制文件到 folderID（nil 表示原文件夹，只在本项目内）：新 file_id，v1 类型 copy，复用源文件当前快照的对象
// （不复制字节）；新文件待分配、自动改名、排末尾；只在新文件上记 copy 日志。源存储已停用 409 storage_unavailable。
func (s *Service) CopyFile(ctx context.Context, userID, projectID, id uuid.UUID, folderID *uuid.UUID) (*FileCopied, error) {
	var out *FileCopied
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		e, err := lockOneFolderFile(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		dest, err := lockCopyTarget(ctx, tx, projectID, e, folderID)
		if err != nil {
			return err
		}
		src, err := file.Current(ctx, tx, e.FileID)
		if err != nil {
			return err
		}
		if src == nil {
			return errFileNotFound
		}
		slot, err := s.claimIn(ctx, tx, dest, e.FileName)
		if err != nil {
			return err
		}
		if src, err = s.lockCopySource(ctx, tx, projectID, e.FileID, src); err != nil {
			return err
		}
		srcInfo, err := file.FolderInfos(ctx, tx, []uuid.UUID{e.FolderID})
		if err != nil {
			return err
		}
		srcFolder := srcInfo[e.FolderID]
		newFileID := db.NewID()
		snapID, err := file.InsertCopy(ctx, tx, newFileID, src, userID)
		if err != nil {
			return err
		}
		ffID, err := s.AddFile(ctx, tx, slot, newFileID, userID, file.Log{ProjectID: projectID, FileID: newFileID,
			Action: file.ActionCopy, OperatorID: userID, Detail: map[string]any{"source_file_id": e.FileID,
				"source_snapshot_id": src.ID, "source_file_name": e.FileName, "source_folder": srcFolder.Name,
				"source_folder_path": srcFolder.Path, "file_name": slot.FileName, "folder": slot.FolderName,
				"folder_path": slot.FolderPath}})
		if err != nil {
			return err
		}
		out = &FileCopied{FolderFileID: ffID, FileID: newFileID, SnapshotID: snapID, FolderID: dest.ID, FileName: slot.FileName,
			SortNo: slot.SortNo, Renamed: slot.Renamed}
		ev.Add(events.FilesChanged(projectID, []uuid.UUID{dest.ID}, []uuid.UUID{newFileID}))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lockCopyTarget 锁住复制的目标文件夹（folderID 为 nil 时是原文件夹）并做封存检查；不在这个项目或已删除 404。
func lockCopyTarget(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, e *folderFileRow, folderID *uuid.UUID) (*folderRow, error) {
	targetID := e.FolderID
	if folderID != nil {
		targetID = *folderID
	}
	locked, err := lockFolders(ctx, tx, targetID)
	if err != nil {
		return nil, err
	}
	dest := locked[targetID]
	if dest == nil || dest.Deleted || dest.ProjectID != projectID {
		return nil, errTargetNotFound
	}
	if err := catalog.SealedCheck(ctx, tx, "复制文件进去", dest.ID); err != nil {
		return nil, err
	}
	return dest, nil
}

// lockCopySource 锁住源快照所在的存储配置行（停用了 409）和内容锁，返回锁内重读的源快照。
func (s *Service) lockCopySource(ctx context.Context, tx pgx.Tx, projectID, fileID uuid.UUID, src *file.Snapshot) (*file.Snapshot, error) {
	if err := s.storage.LockForReuse(ctx, tx, src.StorageProfileID); err != nil {
		return nil, err
	}
	// 存储迁移改快照位置时拿同一把内容锁：锁内重读源快照，要么拿到迁移之后的位置，要么迁移等这次复制提交后
	// 把新快照一起改掉，不会留下一个指向已经迁走的位置的新快照。重读到的存储变了（刚迁到可读写的目标存储）再查一次它
	// 没有停用（FOR KEY SHARE，和插入快照时外键检查拿的锁一样，不挡别的事务）。
	if err := project.LockContent(ctx, tx, projectID, src.ContentSHA256); err != nil {
		return nil, err
	}
	moved, err := file.Current(ctx, tx, fileID)
	if err != nil {
		return nil, err
	}
	if moved == nil {
		return nil, errFileNotFound
	}
	if moved.StorageProfileID != src.StorageProfileID {
		if err := s.storage.LockForReuse(ctx, tx, moved.StorageProfileID); err != nil {
			return nil, err
		}
	}
	return moved, nil
}

// DeleteFolderFile 软删除一个文件：所在文件夹封存 409 folder_archived；已归类的 409 file_cataloged（修改中的条目的页
// 除外）；取消进行中的分配；记 delete。
func (s *Service) DeleteFolderFile(ctx context.Context, userID, projectID, id uuid.UUID) error {
	return s.deleteFolderFiles(ctx, userID, projectID, []uuid.UUID{id}, false)
}

// deleteFolderFiles 删除这些文件（一个事务）：有不在的整体 404（bulk 时 details.ids），有已归类的整体 409 file_cataloged。
func (s *Service) deleteFolderFiles(ctx context.Context, userID, projectID uuid.UUID, ids []uuid.UUID, bulk bool) error {
	return s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := project.LockFileTree(ctx, tx, projectID, false); err != nil {
			return err
		}
		es, err := lockFolderFiles(ctx, tx, projectID, ids)
		if err != nil {
			return err
		}
		if missing := missingOf(ids, es); len(missing) > 0 {
			if !bulk {
				return errFileNotFound
			}
			return httpx.NotFoundIDs("有 "+strconv.Itoa(len(missing))+" 个文件不存在或已删除（可能刚被别人删除），请刷新后重试", missing)
		}
		entries := ordered(ids, es)
		fileIDs := make([]uuid.UUID, len(entries))
		for i, e := range entries {
			fileIDs[i] = e.FileID
		}
		folderIDs := uniqueFolders(entries)
		locked, err := lockFolders(ctx, tx, folderIDs...)
		if err != nil {
			return err
		}
		if err := catalog.SealedCheck(ctx, tx, "删除里面的文件", folderIDs...); err != nil {
			return err
		}
		cataloged, err := catalogedAmong(ctx, tx, fileIDs)
		if err != nil {
			return err
		}
		if len(cataloged) > 0 {
			return catalogedError(entries, cataloged, bulk)
		}
		paths, err := file.FolderPaths(ctx, tx, folderIDs)
		if err != nil {
			return err
		}
		if _, err := softDeleteFolderFiles(ctx, tx, ids, userID); err != nil {
			return err
		}
		if err := s.cancelAssignments(ctx, tx, fileIDs); err != nil {
			return err
		}
		logs := make([]file.Log, len(entries))
		for i, e := range entries {
			logs[i] = file.Log{ProjectID: projectID, FileID: e.FileID, Action: file.ActionDelete, OperatorID: userID,
				Detail: map[string]any{"file_name": e.FileName, "folder": locked[e.FolderID].FolderName, "folder_path": paths[e.FolderID]}}
		}
		if err := file.WriteLogs(ctx, tx, logs...); err != nil {
			return err
		}
		ev.Add(events.FilesChanged(projectID, folderIDs, fileIDs))
		return nil
	})
}

func catalogedError(entries []*folderFileRow, cataloged []uuid.UUID, bulk bool) error {
	set := map[uuid.UUID]bool{}
	for _, id := range cataloged {
		set[id] = true
	}
	var ids []uuid.UUID
	var names []string
	for _, e := range entries {
		if set[e.FileID] {
			ids = append(ids, e.ID)
			names = append(names, "「"+e.FileName+"」")
		}
	}
	if !bulk {
		return httpx.Conflict(httpx.CodeFileCataloged, "文件"+names[0]+"已归类，不能删除")
	}
	example := strings.Join(names[:min(len(names), 3)], "、")
	return httpx.Conflict(httpx.CodeFileCataloged, "有 "+strconv.Itoa(len(ids))+" 个文件已归类（"+example+"），不能删除").
		WithDetails(map[string]any{"ids": ids})
}

// BulkScope 是批量操作的文件：ids 去重后都在同一个项目里，用户能进这个项目。
type BulkScope struct {
	ProjectID uuid.UUID
	IDs       []uuid.UUID
}

// ResolveBulk 检查批量操作的 ids（folder_files 的 id）：空或超过 500 个 400；不在同一项目 400；进不了项目 403；
// 有不存在、已删除的 404（details.ids）。
func (s *Service) ResolveBulk(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (*BulkScope, error) {
	if len(ids) == 0 {
		return nil, httpx.Invalid("ids 不能为空")
	}
	if len(ids) > httpx.MaxBatchIDs {
		return nil, httpx.Invalid("一次最多 %d 个文件", httpx.MaxBatchIDs)
	}
	ids = xslices.Unique(ids)
	es, err := liveFolderFiles(ctx, s.pool, ids)
	if err != nil {
		return nil, err
	}
	projects := map[uuid.UUID]bool{}
	var pid uuid.UUID
	for _, e := range es {
		projects[e.ProjectID] = true
		pid = e.ProjectID
	}
	if len(projects) > 1 {
		return nil, httpx.Invalid("批量操作的文件要在同一个项目里")
	}
	if len(projects) == 1 {
		if err := s.auth.CheckProjectAccess(ctx, userID, pid); err != nil {
			return nil, err
		}
	}
	if missing := missingOf(ids, es); len(missing) > 0 {
		return nil, httpx.NotFoundIDs("有 "+strconv.Itoa(len(missing))+" 个文件不存在或已删除（可能刚被别人删除），请刷新后重试", missing)
	}
	return &BulkScope{ProjectID: pid, IDs: ids}, nil
}

// DeleteFolderFiles 批量删除（≤ 500 个，一个事务）：有已归类的整体不做，409 file_cataloged（details.ids）。
func (s *Service) DeleteFolderFiles(ctx context.Context, userID uuid.UUID, scope *BulkScope) error {
	return s.deleteFolderFiles(ctx, userID, scope.ProjectID, scope.IDs, true)
}

// FileMoved 是批量移动的一项。
type FileMoved struct {
	FolderFileID uuid.UUID `json:"folder_file_id"`
	FileID       uuid.UUID `json:"file_id"`
	FolderID     uuid.UUID `json:"folder_id"`
	FileName     string    `json:"file_name"`
	SortNo       int       `json:"sort_no"`
	// Moved：本来就在目标文件夹里的为 false。
	Moved   bool `json:"moved"`
	Renamed bool `json:"renamed"`
}

// MoveResult 是批量移动的响应。
type MoveResult struct {
	Items []FileMoved `json:"items"`
}

// MoveFiles 批量移动到 folderID（≤ 500 个，一个事务）：按原文件夹 path_code、sort_no、名字依次排到目标末尾，
// 撞名自动改名；目标不在这个项目或已删除 404。
func (s *Service) MoveFiles(ctx context.Context, userID uuid.UUID, scope *BulkScope, folderID uuid.UUID) (*MoveResult, error) {
	projectID := scope.ProjectID
	out := &MoveResult{Items: []FileMoved{}}
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := project.LockFileTree(ctx, tx, projectID, false); err != nil {
			return err
		}
		es, err := lockFolderFiles(ctx, tx, projectID, scope.IDs)
		if err != nil {
			return err
		}
		if missing := missingOf(scope.IDs, es); len(missing) > 0 {
			return httpx.NotFoundIDs("有 "+strconv.Itoa(len(missing))+" 个文件不存在或已删除（可能刚被别人删除），请刷新后重试", missing)
		}
		entries := ordered(scope.IDs, es)
		slices.SortStableFunc(entries, compareForMove)
		locked, mc, err := lockMoveFolders(ctx, tx, projectID, entries, folderID)
		if err != nil {
			return err
		}
		mc.userID = userID
		used, sortNo, err := folderNames(ctx, tx, mc.dest.ID)
		if err != nil {
			return err
		}
		plan := planMoves(mc, entries, locked, used, sortNo)
		out.Items = plan.items
		if err := moveFolderFiles(ctx, tx, mc.dest.ID, plan.moves); err != nil {
			if db.UniqueViolation(err, "ux_folder_files_name") {
				return httpx.Conflict("", "目标文件夹里有重名的文件（不区分大小写），请刷新后重试")
			}
			return err
		}
		if err := file.WriteLogs(ctx, tx, plan.logs...); err != nil {
			return err
		}
		if len(plan.movedFiles) > 0 {
			ev.Add(events.FilesChanged(projectID, plan.changedFolders, plan.movedFiles))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// compareForMove 是批量移动排到目标末尾的先后：原文件夹 path_code、sort_no、名字、id。
func compareForMove(a, b *folderFileRow) int {
	if c := strings.Compare(a.FolderPathCode, b.FolderPathCode); c != 0 {
		return c
	}
	if a.SortNo != b.SortNo {
		return a.SortNo - b.SortNo
	}
	if c := strings.Compare(a.FileName, b.FileName); c != 0 {
		return c
	}
	return strings.Compare(a.ID.String(), b.ID.String())
}

// lockMoveFolders 锁住源文件夹和目标文件夹（目标不在这个项目或已删除 404），有要移出的时对源和目标做封存检查，
// 返回锁住的文件夹和写日志用的目标、路径（userID 由调用方填）。
func lockMoveFolders(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, entries []*folderFileRow,
	folderID uuid.UUID) (map[uuid.UUID]*folderRow, moveContext, error) {
	folderIDs := append(uniqueFolders(entries), folderID)
	locked, err := lockFolders(ctx, tx, folderIDs...)
	if err != nil {
		return nil, moveContext{}, err
	}
	dest := locked[folderID]
	if dest == nil || dest.Deleted || dest.ProjectID != projectID {
		return nil, moveContext{}, errTargetNotFound
	}
	var touched []uuid.UUID
	for _, e := range entries {
		if e.FolderID != dest.ID {
			touched = append(touched, e.FolderID)
		}
	}
	if len(touched) > 0 {
		if err := catalog.SealedCheck(ctx, tx, "移入移出文件", append(touched, dest.ID)...); err != nil {
			return nil, moveContext{}, err
		}
	}
	paths, err := file.FolderPaths(ctx, tx, folderIDs)
	if err != nil {
		return nil, moveContext{}, err
	}
	return locked, moveContext{projectID: projectID, dest: dest, paths: paths}, nil
}

// movePlan 是批量移动要写的：每项的结果、要改的 folder_files、日志、事件里的文件和文件夹。
type movePlan struct {
	items          []FileMoved
	moves          []fileMove
	logs           []file.Log
	movedFiles     []uuid.UUID
	changedFolders []uuid.UUID
}

// planMoves 按 entries 的顺序排到目标末尾（从 sortNo 起），撞名的按 used 自动改名；本来就在目标里的不动。
func planMoves(mc moveContext, entries []*folderFileRow, locked map[uuid.UUID]*folderRow, used map[string]bool,
	sortNo int) *movePlan {
	p := &movePlan{items: []FileMoved{}, changedFolders: []uuid.UUID{mc.dest.ID}}
	for _, e := range entries {
		if e.FolderID == mc.dest.ID {
			p.items = append(p.items, FileMoved{FolderFileID: e.ID, FileID: e.FileID, FolderID: e.FolderID,
				FileName: e.FileName, SortNo: e.SortNo})
			continue
		}
		name := pickFreeName(used, e.FileName)
		renamed := name != e.FileName
		p.moves = append(p.moves, fileMove{ID: e.ID, Name: name, SortNo: sortNo})
		p.logs = append(p.logs, mc.log(e, locked[e.FolderID], name, renamed))
		p.items = append(p.items, FileMoved{FolderFileID: e.ID, FileID: e.FileID, FolderID: mc.dest.ID, FileName: name,
			SortNo: sortNo, Moved: true, Renamed: renamed})
		p.movedFiles = append(p.movedFiles, e.FileID)
		p.changedFolders = append(p.changedFolders, e.FolderID)
		sortNo++
	}
	return p
}

func missingOf(ids []uuid.UUID, es map[uuid.UUID]*folderFileRow) []uuid.UUID {
	var out []uuid.UUID
	for _, id := range ids {
		if es[id] == nil {
			out = append(out, id)
		}
	}
	return out
}

func ordered(ids []uuid.UUID, es map[uuid.UUID]*folderFileRow) []*folderFileRow {
	out := make([]*folderFileRow, 0, len(ids))
	for _, id := range ids {
		if e := es[id]; e != nil {
			out = append(out, e)
		}
	}
	return out
}

func uniqueFolders(entries []*folderFileRow) []uuid.UUID {
	var out []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, e := range entries {
		if !seen[e.FolderID] {
			seen[e.FolderID] = true
			out = append(out, e.FolderID)
		}
	}
	return out
}
