// Package folder 是文件目录（requirements 5.5）：文件夹树（parent_id + path_code）和整理（新建、改名、备注、移动、删除
// 文件夹；文件的改名、移动、复制、删除和批量移动、删除）、文件夹内调序（order.go）、子树里按文件名搜（search.go）。
//
// 表：folders、folder_files（界面上的"文件"：位置、名字、sort_no、审核状态）。文件目录只管位置和名字（硬性规则 3）：
// 移动、改名只改这两张表，对象、快照、审核、归类不动。
//
// 规则：
//   - 名称 1–255 字，不含 \ / : * ? " < > |、控制字符，首尾不空白、不以点结尾、不是 Windows 保留名（platform/names）；
//     老名字移动、复制时不重校验；
//   - 重名（同文件夹、不分大小写、不算已删除）：明确改名撞名 409 conflict；上传、移动、复制文件撞名自动改为
//     "名字 (n).扩展名"；新建、移动文件夹撞名 409（新建带 if_exists: "return" 时返回已有的）；
//   - 文件的 sort_no = 目标文件夹未删除文件的 max + 1（锁住文件夹行之后取）；
//   - 根文件夹不能改名、移动、删除（409 root_folder_locked），可改备注；移进自己的子树 409 tree_cycle；
//     目标不在这个项目或已删除 404；
//   - 删除是软删除：删文件夹连子树；已归类的文件不能删（409 file_cataloged；修改中的条目的页除外，它们在重新归档时
//     移出）；取消进行中的分配；每个文件记 delete；
//   - 封存（requirements 5.5，2026-10-19）：是某个未删除条目的来源、且条目不在修改中的文件夹不能改结构：往里上传、
//     复制进去、移入移出文件、删除里面的文件、给里面的文件改名、在里面建子文件夹（含把文件夹移进去）、它本身改名、移动、
//     删除，一律 409 folder_archived（catalog.SealedCheck，在锁住文件夹行之后查，为什么见 catalog/seal.go 的"加锁"）；
//     改备注可以；上级文件夹不封存；批量操作碰到一个就整体不做；
//   - 加锁（requirements 3.6）：文件树锁（建、改名文件夹、文件的操作共享；移动文件夹、删子树排他）→ files 行（id 升序）
//     → folders 行（id 升序）→ 存储配置行；
//   - 文件夹的变更写审计（target_type folder），文件的操作写 file_logs；没有实际变化不写库、不审计、不发事件；
//   - 提交后发 folders.changed、files.changed。
//
// 给上传（internal/file）用的 ProjectOf、ClaimSlot、CheckUpload、AddFile、PreviewName 实现 file.Folders。
// 给审核（internal/review）用的 SetReviewStatus、QueueReviewStatus、SetReviewStatusAndRound 改 folder_files 的审核状态和
// 轮次（review_state.go）。
package folder

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/server/internal/audit"
	"doclite/server/internal/auth"
	"doclite/server/internal/catalog"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/platform/pathcode"
	"doclite/server/internal/project"
	"doclite/server/internal/storage"
)

const maxRemarkChars = 500

var (
	errFolderNotFound = httpx.NotFound("文件夹")
	errTargetNotFound = httpx.NotFound("目标文件夹")
	errFileNotFound   = httpx.NotFound("文件")
	errRootLocked     = httpx.Conflict(httpx.CodeRootFolderLocked, "根文件夹不能改名、移动或删除（名称跟着项目名称走），备注可以改")
)

// Service 是文件目录的业务规则。
type Service struct {
	pool    *pgxpool.Pool
	events  *events.Bus
	auth    *auth.Service
	storage *storage.Service
	// cancelAssignments 在删除文件的事务里取消这些文件进行中的分配（review.CancelOpenAssignments；review 引用本包，
	// 这里不能反过来引用它）。
	cancelAssignments CancelAssignments
}

// CancelAssignments 在调用方的事务里取消这些文件进行中的分配。
type CancelAssignments func(ctx context.Context, q db.Querier, fileIDs []uuid.UUID) error

// NewService 建 Service。
func NewService(pool *pgxpool.Pool, bus *events.Bus, authSvc *auth.Service, storageSvc *storage.Service,
	cancelAssignments CancelAssignments) *Service {
	return &Service{pool: pool, events: bus, auth: authSvc, storage: storageSvc, cancelAssignments: cancelAssignments}
}

var _ file.Folders = (*Service)(nil)

// ProjectOf 是文件夹所在的项目；文件夹不存在或已删除 404（项目已删除由项目授权检查报 404）。
func (s *Service) ProjectOf(ctx context.Context, folderID uuid.UUID) (uuid.UUID, error) {
	pid, ok, err := liveFolderProject(ctx, s.pool, folderID)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, errFolderNotFound
	}
	return pid, nil
}

// ProjectOfFolderFile 是文件（folder_files 的 id）所在的项目；不存在、已删除（含所在文件夹）404。
func (s *Service) ProjectOfFolderFile(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	es, err := liveFolderFiles(ctx, s.pool, []uuid.UUID{id})
	if err != nil {
		return uuid.Nil, err
	}
	e := es[id]
	if e == nil {
		return uuid.Nil, errFileNotFound
	}
	return e.ProjectID, nil
}

// Item 是 `GET /api/folders/{id}` 等的响应：文件夹本身和祖先链（面包屑）。
type Item struct {
	ID         uuid.UUID  `json:"id"`
	ProjectID  uuid.UUID  `json:"project_id"`
	ParentID   *uuid.UUID `json:"parent_id"`
	FolderName string     `json:"folder_name"`
	Remark     *string    `json:"remark"`
	PathCode   string     `json:"path_code"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	// Ancestors 从根文件夹到父文件夹，不含自己；根文件夹的为空。
	Ancestors []Ancestor `json:"ancestors"`
	// Archive 是自己的归档信息（是某个未删除条目的来源时；否则为 null）。
	Archive *catalog.FolderArchive `json:"archive"`
}

// readItem 在 q 上读未删除的文件夹和祖先链；不存在或已删除 404。
func readItem(ctx context.Context, q db.Querier, id uuid.UUID) (*Item, error) {
	f, err := getFolder(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if f == nil || f.Deleted {
		return nil, errFolderNotFound
	}
	as, err := ancestors(ctx, q, f.ProjectID, f.PathCode)
	if err != nil {
		return nil, err
	}
	arch, err := catalog.FolderArchives(ctx, q, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	return &Item{ID: f.ID, ProjectID: f.ProjectID, ParentID: f.ParentID, FolderName: f.FolderName, Remark: f.Remark,
		PathCode: f.PathCode, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt, Ancestors: as, Archive: arch[id]}, nil
}

// Get 读文件夹和祖先链。
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Item, error) {
	var out *Item
	err := db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = readItem(ctx, tx, id)
		return err
	})
	return out, err
}

// Children 是 `GET /api/folders/{id}/children` 的响应：都按 sort_no、名称排序，不分页，不带图片地址。
type Children struct {
	Folders []SubfolderEntry `json:"folders"`
	Files   []FileEntry      `json:"files"`
}

// Children 列出未删除的直接子文件夹和文件（同一个快照）。
func (s *Service) Children(ctx context.Context, id uuid.UUID) (*Children, error) {
	out := &Children{}
	err := db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		f, err := getFolder(ctx, tx, id)
		if err != nil {
			return err
		}
		if f == nil || f.Deleted {
			return errFolderNotFound
		}
		if out.Folders, err = listSubfolders(ctx, tx, id); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.Folders))
		for i, c := range out.Folders {
			ids[i] = c.ID
		}
		arch, err := catalog.FolderArchives(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out.Folders {
			out.Folders[i].Archive = arch[out.Folders[i].ID]
		}
		out.Files, err = listFiles(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func validFolderName(name string) error {
	if err := names.ValidateFolderName(name); err != nil {
		return httpx.Invalid("%s", err.Error())
	}
	return nil
}

func nameConflict(name string) error {
	return httpx.Conflict("", "同一个文件夹里已有名为「"+name+"」的文件夹（不区分大小写）")
}

// CreateInput 是新建文件夹的输入。
type CreateInput struct {
	ParentID   uuid.UUID `json:"parent_id"`
	FolderName string    `json:"folder_name"`
	Remark     *string   `json:"remark"`
	// IfExists 为 "return" 时遇到同名返回已有的文件夹（created 为 false），否则 409 conflict。
	IfExists string `json:"if_exists"`
}

// Create 新建子文件夹。检查顺序：上级文件夹不存在 404 → 项目授权 403 → 名称、备注 400 → 同名 409 / 编号用完 409 tree_full。
func (s *Service) Create(ctx context.Context, userID uuid.UUID, in CreateInput) (*Item, bool, error) {
	pid, remark, err := s.checkCreate(ctx, userID, in)
	if err != nil {
		return nil, false, err
	}
	var out *Item
	created := false
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		parent, err := lockCreateParent(ctx, tx, pid, in.ParentID)
		if err != nil {
			return err
		}
		sib, err := siblingNamed(ctx, tx, parent.ID, in.FolderName, uuid.Nil)
		if err != nil {
			return err
		}
		if sib != nil {
			if in.IfExists == "return" {
				out, err = readItem(ctx, tx, sib.ID)
				return err
			}
			return nameConflict(in.FolderName)
		}
		f, err := insertChild(ctx, tx, userID, parent, in.FolderName, remark)
		if err != nil {
			return err
		}
		if out, err = readItem(ctx, tx, f.ID); err != nil {
			return err
		}
		created = true
		ev.Add(events.FoldersChanged(pid, f.ID, parent.ID))
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// checkCreate 按 Create 的顺序检查输入和授权，返回项目和整理过的备注。
func (s *Service) checkCreate(ctx context.Context, userID uuid.UUID, in CreateInput) (uuid.UUID, *string, error) {
	if in.IfExists != "" && in.IfExists != "return" {
		return uuid.Nil, nil, httpx.Invalid(`if_exists 只能是 "return"`)
	}
	if in.ParentID == uuid.Nil {
		return uuid.Nil, nil, httpx.Invalid("缺少 parent_id")
	}
	pid, err := s.ProjectOf(ctx, in.ParentID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if err := s.auth.CheckProjectAccess(ctx, userID, pid); err != nil {
		return uuid.Nil, nil, err
	}
	if err := validFolderName(in.FolderName); err != nil {
		return uuid.Nil, nil, err
	}
	remark, err := names.OptionalText(in.Remark, maxRemarkChars, "备注")
	if err != nil {
		return uuid.Nil, nil, httpx.Invalid("%s", err)
	}
	return pid, remark, nil
}

// lockCreateParent 拿文件树共享锁、锁住上级文件夹（不在这个项目或已删除 404）并做封存检查。
func lockCreateParent(ctx context.Context, tx pgx.Tx, pid, parentID uuid.UUID) (*folderRow, error) {
	if err := project.LockFileTree(ctx, tx, pid, false); err != nil {
		return nil, err
	}
	return lockOpenFolder(ctx, tx, pid, parentID, httpx.NotFound("上级文件夹"), "在里面新建文件夹")
}

// lockOpenFolder 锁住文件夹行（FOR NO KEY UPDATE），不在这个项目里或已删除时返回 notFound；锁住之后做封存检查
// （what 是被挡住的操作）。调用方要已经拿了文件树锁。
func lockOpenFolder(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID, notFound error, what string) (*folderRow, error) {
	locked, err := lockFolders(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	f := locked[id]
	if !f.liveIn(projectID) {
		return nil, notFound
	}
	if err := catalog.SealedCheck(ctx, tx, what, f.ID); err != nil {
		return nil, err
	}
	return f, nil
}

// insertChild 在 parent 下分配编号、插入新文件夹（撞名 409）并写审计。
func insertChild(ctx context.Context, tx pgx.Tx, userID uuid.UUID, parent *folderRow, name string, remark *string) (*folderRow, error) {
	pid := parent.ProjectID
	ppath, n, err := allocateChild(ctx, tx, parent.ID)
	if err != nil {
		return nil, err
	}
	code, err := childPath(ppath, n)
	if err != nil {
		return nil, err
	}
	f := &folderRow{ID: db.NewID(), ProjectID: pid, ParentID: &parent.ID, FolderName: name, PathCode: code, Remark: remark}
	if err := insertFolder(ctx, tx, f, n, userID); err != nil {
		if db.UniqueViolation(err, "ux_folders_name") {
			return nil, nameConflict(name)
		}
		return nil, err
	}
	path, err := file.FolderPath(ctx, tx, f.ID)
	if err != nil {
		return nil, err
	}
	after := map[string]any{"folder_name": f.FolderName, "folder_path": path, "parent_id": parent.ID, "path_code": code}
	if remark != nil {
		after["remark"] = *remark
	}
	if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &pid, OperatorID: audit.Operator(userID),
		TargetType: audit.TargetFolder, TargetID: f.ID, Action: "create", Detail: map[string]any{"after": after}}); err != nil {
		return nil, err
	}
	return f, nil
}

// UpdateInput 是修改文件夹的输入；nil 表示不改。Remark 传空串表示清空；ParentID 是移动（等于现在的父文件夹时不移动）。
type UpdateInput struct {
	FolderName *string    `json:"folder_name"`
	Remark     *string    `json:"remark"`
	ParentID   *uuid.UUID `json:"parent_id"`
}

// Update 改名、改备注、移动（项目 projectID 的授权已经查过）。没有变化时不写审计、不发事件。
func (s *Service) Update(ctx context.Context, userID, projectID, id uuid.UUID, in UpdateInput) (*Item, error) {
	if in.FolderName != nil {
		if err := validFolderName(*in.FolderName); err != nil {
			return nil, err
		}
	}
	var remark *string
	if in.Remark != nil {
		var err error
		if remark, err = names.OptionalText(in.Remark, maxRemarkChars, "备注"); err != nil {
			return nil, httpx.Invalid("%s", err)
		}
	}
	var out *Item
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		f, locked, err := lockForUpdate(ctx, tx, projectID, id, in.ParentID)
		if err != nil {
			return err
		}
		ch := planFolderUpdate(f, in, remark)
		if f.ParentID == nil && (ch.rename || ch.move) {
			return errRootLocked
		}
		var target *folderRow
		if ch.move {
			target = locked[*in.ParentID]
		}
		if err := checkFolderUpdate(ctx, tx, projectID, f, ch, target); err != nil {
			return err
		}
		if !ch.any() {
			out, err = readItem(ctx, tx, id)
			return err
		}
		oldParent := f.ParentID
		before, after, err := applyFolderUpdate(ctx, tx, projectID, f, ch, target)
		if err != nil {
			return err
		}
		action := "update"
		if ch.move {
			action = "move"
		}
		if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(userID),
			TargetType: audit.TargetFolder, TargetID: id, Action: action,
			Detail: map[string]any{"before": before, "after": after}}); err != nil {
			return err
		}
		changed := []uuid.UUID{id}
		if oldParent != nil {
			changed = append(changed, *oldParent)
		}
		if ch.move {
			changed = append(changed, target.ID)
		}
		ev.Add(events.FoldersChanged(projectID, changed...))
		out, err = readItem(ctx, tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// lockForUpdate 拿文件树锁（移动拿排他锁：子树换编码，requirements 3.6；改名、改备注拿共享锁），再锁文件夹、它的上级和
// 要移去的文件夹的行。返回锁住的文件夹和全部锁住的行。
func lockForUpdate(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID, newParent *uuid.UUID) (*folderRow,
	map[uuid.UUID]*folderRow, error) {
	if err := project.LockFileTree(ctx, tx, projectID, newParent != nil); err != nil {
		return nil, nil, err
	}
	cur, err := getFolder(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	if !cur.liveIn(projectID) {
		return nil, nil, errFolderNotFound
	}
	lockIDs := []uuid.UUID{id}
	if cur.ParentID != nil {
		lockIDs = append(lockIDs, *cur.ParentID)
	}
	if newParent != nil {
		lockIDs = append(lockIDs, *newParent)
	}
	locked, err := lockFolders(ctx, tx, lockIDs...)
	if err != nil {
		return nil, nil, err
	}
	f := locked[id]
	if f == nil || f.Deleted {
		return nil, nil, errFolderNotFound
	}
	return f, locked, nil
}

// folderChange 是修改文件夹实际要变的：新名字、新备注，改没改名、备注，移不移动（移到现在的上级不算）。
type folderChange struct {
	name                       string
	remark                     *string
	rename, remarkChange, move bool
}

func (c folderChange) any() bool { return c.rename || c.remarkChange || c.move }

// planFolderUpdate 按锁住的文件夹 f 算要变的（remark 是规整后的备注）。
func planFolderUpdate(f *folderRow, in UpdateInput, remark *string) folderChange {
	c := folderChange{name: f.FolderName, remark: remark}
	if in.FolderName != nil {
		c.name = *in.FolderName
	}
	c.rename = c.name != f.FolderName
	c.remarkChange = in.Remark != nil && !names.SameOptional(remark, f.Remark)
	c.move = in.ParentID != nil && (f.ParentID == nil || *in.ParentID != *f.ParentID)
	return c
}

// checkFolderUpdate 在锁内检查：移去的文件夹要在这个项目里、不能是自己或下级（409 tree_cycle）；改名、移动时文件夹不能
// 封存，移进去的文件夹也不能封存（409 folder_archived）；新的上级下不能有同名的（409）。target 不移动时为 nil。
func checkFolderUpdate(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, f *folderRow, ch folderChange, target *folderRow) error {
	if ch.move {
		if !target.liveIn(projectID) {
			return errTargetNotFound
		}
		if pathcode.InSubtree(target.PathCode, f.PathCode) {
			return httpx.Conflict(httpx.CodeTreeCycle, "不能把文件夹移到它自己或它下面的子文件夹里")
		}
	}
	if !ch.rename && !ch.move {
		return nil
	}
	what := "改名"
	if ch.move {
		what = "移动"
	}
	if err := catalog.SealedCheck(ctx, tx, what, f.ID); err != nil {
		return err
	}
	destParent := f.ParentID
	if ch.move {
		if err := catalog.SealedCheck(ctx, tx, "把文件夹移进去", target.ID); err != nil {
			return err
		}
		destParent = &target.ID
	}
	sib, err := siblingNamed(ctx, tx, *destParent, ch.name, f.ID)
	if err != nil {
		return err
	}
	if sib != nil {
		return nameConflict(ch.name)
	}
	return nil
}

// applyFolderUpdate 写文件夹行（移动时在 target 下分配编码、整棵子树换过去），返回审计的改前、改后（只有变了的项；改名、
// 移动另带层级路径）。f 改成改后的值。
func applyFolderUpdate(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, f *folderRow, ch folderChange,
	target *folderRow) (before, after map[string]any, err error) {
	oldPath, err := file.FolderPath(ctx, tx, f.ID)
	if err != nil {
		return nil, nil, err
	}
	before, after = map[string]any{}, map[string]any{}
	sortNo := 0
	if ch.move {
		ppath, n, err := allocateChild(ctx, tx, target.ID)
		if err != nil {
			return nil, nil, err
		}
		code, err := childPath(ppath, n)
		if err != nil {
			return nil, nil, err
		}
		if err := rebaseSubtree(ctx, tx, projectID, f.PathCode, code); err != nil {
			return nil, nil, err
		}
		before["parent_id"], after["parent_id"] = f.ParentID, target.ID
		before["path_code"], after["path_code"] = f.PathCode, code
		f.ParentID, f.PathCode, sortNo = &target.ID, code, n
	}
	if ch.rename {
		before["folder_name"], after["folder_name"] = f.FolderName, ch.name
		f.FolderName = ch.name
	}
	if ch.remarkChange {
		before["remark"], after["remark"] = f.Remark, ch.remark
		f.Remark = ch.remark
	}
	if err := updateFolder(ctx, tx, f, sortNo); err != nil {
		if db.UniqueViolation(err, "ux_folders_name") {
			return nil, nil, nameConflict(ch.name)
		}
		return nil, nil, err
	}
	if ch.rename || ch.move {
		newPath, err := file.FolderPath(ctx, tx, f.ID)
		if err != nil {
			return nil, nil, err
		}
		before["folder_path"], after["folder_path"] = oldPath, newPath
	}
	return before, after, nil
}

// maxDeleteFiles 是删除文件夹时子树里最多的文件数（未删除的）：删子树要拿文件树排他锁，整个项目的上传、审核都要等它，
// 所以一次删的不能太多，多了让用户先分批删子文件夹（和审核按文件夹分配的上限相同）。
const maxDeleteFiles = 10000

var errTooManyToDelete = httpx.Invalid("文件夹里（含子文件夹）的文件超过 %d 个，不能一次删除，请先分批删除它的子文件夹", maxDeleteFiles)

// Delete 软删除文件夹和整棵子树（项目 projectID 的授权已经查过）。子树里的文件超过 maxDeleteFiles 个 400（拿排他锁之前
// 先数一次，锁住之后再看一次）；文件夹本身封存 409 folder_archived；子树里有已归类的文件（修改中的条目的页除外）
// 409 file_cataloged，什么都不改；否则子树里的文件夹和文件都打上 deleted_at，进行中的分配改成 cancelled，每个文件记一条 delete。
func (s *Service) Delete(ctx context.Context, userID, projectID, id uuid.UUID) error {
	// 不加锁先数：太多的不用去排排他锁的队。
	if f, err := getFolder(ctx, s.pool, id); err != nil {
		return err
	} else if f.liveIn(projectID) && f.ParentID != nil {
		n, err := subtreeLiveFileCount(ctx, s.pool, projectID, f.PathCode, maxDeleteFiles+1)
		if err != nil {
			return err
		}
		if n > maxDeleteFiles {
			return errTooManyToDelete
		}
	}
	return s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		f, err := lockForDelete(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		folderIDs, err := subtreeLiveFolderIDs(ctx, tx, projectID, f.PathCode)
		if err != nil {
			return err
		}
		locked, err := lockFolders(ctx, tx, folderIDs...)
		if err != nil {
			return err
		}
		paths, err := file.FolderPaths(ctx, tx, folderIDs)
		if err != nil {
			return err
		}
		if err := softDeleteFolders(ctx, tx, folderIDs, userID); err != nil {
			return err
		}
		deleted, err := softDeleteFilesIn(ctx, tx, folderIDs, userID)
		if err != nil {
			return err
		}
		deletedIDs := make([]uuid.UUID, len(deleted))
		logs := make([]file.Log, len(deleted))
		for i, d := range deleted {
			deletedIDs[i] = d.FileID
			logs[i] = file.Log{ProjectID: projectID, FileID: d.FileID, Action: file.ActionDelete, OperatorID: userID,
				Detail: map[string]any{"file_name": d.FileName, "folder": locked[d.FolderID].FolderName, "folder_path": paths[d.FolderID]}}
		}
		if err := s.cancelAssignments(ctx, tx, deletedIDs); err != nil {
			return err
		}
		if err := file.WriteLogs(ctx, tx, logs...); err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(userID),
			TargetType: audit.TargetFolder, TargetID: id, Action: "delete",
			Detail: map[string]any{"before": map[string]any{"folder_name": f.FolderName, "folder_path": paths[id],
				"folder_count": len(folderIDs), "file_count": len(deleted)}}}); err != nil {
			return err
		}
		ev.Add(events.FoldersChanged(projectID, append([]uuid.UUID{*f.ParentID}, folderIDs...)...))
		if len(deleted) > 0 {
			ev.Add(events.FilesChanged(projectID, folderIDs, deletedIDs))
		}
		return nil
	})
}

// lockForDelete 拿文件树排他锁、检查文件夹能不能删：不是根、没封存（文件树排他锁挡住了归档、重新归档，它们拿共享锁，不用
// 再锁文件夹行）；再按 id 升序锁住子树里文件的 files 行，之后检查已归类（撤销归档锁同一行，并发也不漏）。
func lockForDelete(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID) (*folderRow, error) {
	if err := project.LockFileTree(ctx, tx, projectID, true); err != nil {
		return nil, err
	}
	f, err := getFolder(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !f.liveIn(projectID) {
		return nil, errFolderNotFound
	}
	if f.ParentID == nil {
		return nil, errRootLocked
	}
	if err := catalog.SealedCheck(ctx, tx, "删除", id); err != nil {
		return nil, err
	}
	fileIDs, err := subtreeLiveFileIDs(ctx, tx, projectID, f.PathCode)
	if err != nil {
		return nil, err
	}
	if len(fileIDs) > maxDeleteFiles {
		return nil, errTooManyToDelete
	}
	if err := file.LockFiles(ctx, tx, fileIDs); err != nil {
		return nil, err
	}
	cataloged, err := catalogedAmong(ctx, tx, fileIDs)
	if err != nil {
		return nil, err
	}
	if len(cataloged) > 0 {
		example, err := fileNameOf(ctx, tx, cataloged[0])
		if err != nil {
			return nil, err
		}
		return nil, httpx.Conflict(httpx.CodeFileCataloged, "文件夹里有 "+strconv.Itoa(len(cataloged))+" 个已归类的文件（例如「"+example+
			"」），不能删除")
	}
	return f, nil
}
