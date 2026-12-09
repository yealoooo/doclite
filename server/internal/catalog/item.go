package catalog

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/audit"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/project"
)

// 档案条目（requirements 5.9"条目"，只做"件"）：
//   - 条目只能由整个文件夹归档产生（archive.go）；不能新建空条目、不能单独挂页（用户 2026-10-19）；
//   - PATCH：改题名、著录（按 key 合并）、移到别的节点（件号取目标的 max+1，同时带 item_no 就用它）、改件号
//     （1–999999999，节点里已占，含已删除的，409 `conflict`）；移动、改件号时用当前模板重算档号，只有显式改件号时
//     撞号 409；没有实际变化不写库；封存、修改中都可以改，著录只查格式（必填在锁定时查）；
//   - 删除 = 撤销归档：软删除，件号不回收；页一并移出（每页一条 unlink，带 item_deleted，见 pages.go），来源文件夹
//     回到未归档；
//   - 已锁定的条目改著录、移动、改件号、删除 409 `item_locked`；每个成功的动作 row_version + 1 并审计；
//     PATCH、状态动作带 row_version，不一致 409 `conflict`；删除可以在查询参数里带。
//   - 审计 archive_item：update、move、delete，detail {before, after} 只放变了的（title、extra_fields 里变了
//     的 key、category_id、category_path、item_no、archive_no），撞号时 after 带 archive_no_conflict。

const (
	// maxItemNo 是件号的上限。
	maxItemNo = 999_999_999
	// defaultItemLimit、maxItemLimit 是条目列表每页的个数。
	defaultItemLimit = 500
	maxItemLimit     = 2000
)

// Item 是条目详情（新建、修改、状态动作也返回它）。
type Item struct {
	ItemSummary
	ProjectID uuid.UUID `json:"project_id"`
	// CategoryPath 是所在节点的名称路径（从根节点起用 `/` 连接）。
	CategoryPath    string           `json:"category_path"`
	ArchiveNoReason *ArchiveNoReason `json:"archive_no_reason"`
	// ExtraFields 是库里存的全部著录项（含不在选项里的旧值、设置里已经没有的）。
	ExtraFields map[string]any `json:"extra_fields"`
	// FieldIssues 是存着的值里和现在的设置对不上的。
	FieldIssues []FieldIssue `json:"field_issues"`
	CreatedBy   uuid.UUID    `json:"created_by"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedBy   *uuid.UUID   `json:"updated_by"`
	Pages       []Page       `json:"pages"`
}

// readItem 读未删除条目的详情；没有 404。
func readItem(ctx context.Context, q db.Querier, st *settings, id uuid.UUID) (*Item, error) {
	r, sum, err := itemDetail(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errItemNotFound
	}
	ch, err := categoryChain(ctx, q, r.ProjectID, r.CategoryPath)
	if err != nil {
		return nil, err
	}
	out := &Item{ItemSummary: sum, ProjectID: r.ProjectID, CategoryPath: ch.path(), ExtraFields: r.ExtraFields,
		FieldIssues: st.fieldIssues(r.ExtraFields), CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedBy: r.UpdatedBy}
	if r.ArchiveNo == nil {
		if out.ArchiveNoReason, err = emptyReason(ctx, q, st, r.ProjectID, r.ID, ch, r.ItemNo); err != nil {
			return nil, err
		}
	}
	if out.Pages, err = itemPages(ctx, q, id, sum.LockedAt); err != nil {
		return nil, err
	}
	return out, nil
}

// GetItem 是条目详情（在一个只读快照里读）。
func (s *Service) GetItem(ctx context.Context, projectID, id uuid.UUID) (*Item, error) {
	st, err := loadSettings(ctx, s.pool, projectID)
	if err != nil {
		return nil, err
	}
	var out *Item
	err = db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		out, err = readItem(ctx, tx, st, id)
		return err
	})
	return out, err
}

// ItemList 是 `GET /api/archive-categories/{id}/items`（keyset 分页，total、counts 不受分页影响）。
type ItemList struct {
	CategoryID uuid.UUID     `json:"category_id"`
	Total      int           `json:"total"`
	Counts     StatusCounts  `json:"counts"`
	Items      []ItemSummary `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// parseCursor 解析 `<item_no>_<id>`；空串是从头开始。
func parseCursor(v string) (*int, uuid.UUID, error) {
	if v == "" {
		return nil, uuid.Nil, nil
	}
	bad := httpx.Invalid("cursor 不合法，请用上一页响应里的 next_cursor")
	noText, idText, ok := strings.Cut(v, "_")
	if !ok {
		return nil, uuid.Nil, bad
	}
	no, err := strconv.Atoi(noText)
	if err != nil {
		return nil, uuid.Nil, bad
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return nil, uuid.Nil, bad
	}
	return &no, id, nil
}

// ListItems 是直接放在节点里的未删除条目（不含下级节点），按件号、id 排。
func (s *Service) ListItems(ctx context.Context, projectID, categoryID uuid.UUID, limit int, cursor string) (*ItemList, error) {
	afterNo, afterID, err := parseCursor(cursor)
	if err != nil {
		return nil, err
	}
	var out *ItemList
	err = db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		cat, err := getCategory(ctx, tx, projectID, categoryID)
		if err != nil {
			return err
		}
		if cat == nil {
			return errCategoryNotFound
		}
		total, counts, err := countItems(ctx, tx, categoryID)
		if err != nil {
			return err
		}
		items, err := listItemSummaries(ctx, tx, categoryID, afterNo, afterID, limit+1)
		if err != nil {
			return err
		}
		out = &ItemList{CategoryID: categoryID, Total: total, Counts: counts, Items: items}
		if len(items) > limit {
			out.Items = items[:limit]
			last := out.Items[limit-1]
			next := fmt.Sprintf("%d_%s", last.ItemNo, last.ID)
			out.NextCursor = &next
		}
		return nil
	})
	return out, err
}

// reserveArchiveNo 在共享归类树锁下按模板生成条目的档号，拿这个档号的咨询锁后查占用：h 是占着它的（except 以外的）
// 未删除条目，没有为 nil。缺级时 no 为空串（不拿锁、不查）。st.tmpl 不能为 nil。
func reserveArchiveNo(ctx context.Context, tx pgx.Tx, st *settings, projectID, except uuid.UUID, ch chain, itemNo int) (no string,
	h *holder, err error) {
	no, _ = render(st.tmpl, ch, itemNo)
	if no == "" {
		return "", nil, nil
	}
	if err := lockArchiveNo(ctx, tx, projectID, no); err != nil {
		return "", nil, err
	}
	h, err = archiveNoHolder(ctx, tx, projectID, no, except)
	return no, h, err
}

// assignArchiveNo 给条目生成档号（[reserveArchiveNo]），被别的条目占着就留空，返回撞了谁（审计用）。缺级时为空、
// conflict 也为空。
func assignArchiveNo(ctx context.Context, tx pgx.Tx, st *settings, projectID, except uuid.UUID, ch chain, itemNo int) (*string, map[string]any, error) {
	no, h, err := reserveArchiveNo(ctx, tx, st, projectID, except, ch, itemNo)
	if err != nil || no == "" {
		return nil, nil, err
	}
	if h != nil {
		return nil, map[string]any{"archive_no": no, "item_id": h.ID}, nil
	}
	return &no, nil, nil
}

// ItemPatch 是修改条目的输入（`PATCH /api/archive-items/{id}` 的请求体）；nil 表示不改。RowVersion 必填。
type ItemPatch struct {
	RowVersion *int    `json:"row_version"`
	Title      *string `json:"title"`
	// ExtraFields 按 key 合并（nil 或空串清空）；nil map 表示不改著录项。
	ExtraFields map[string]any `json:"extra_fields"`
	CategoryID  *uuid.UUID     `json:"category_id"`
	ItemNo      *int           `json:"item_no"`
}

var (
	errMissingRowVersion = httpx.Invalid("缺少 row_version（用读到的条目里的 row_version）")
	errBadRowVersion     = httpx.Invalid("row_version 要是正整数（用读到的条目里的 row_version）")
)

func checkRowVersion(v int) error {
	if v <= 0 {
		return errBadRowVersion
	}
	return nil
}

func staleVersion(current int) error {
	return httpx.Conflict("", fmt.Sprintf("条目刚被别人修改过（现在是第 %d 版），请重新载入后再操作", current))
}

func titleOrPlaceholder(t string) string {
	if t == "" {
		return "未填题名"
	}
	return t
}

// UpdateItem 改题名、著录、移到别的节点、改件号。
func (s *Service) UpdateItem(ctx context.Context, operatorID, id uuid.UUID, in ItemPatch) (*Item, error) {
	if err := checkItemPatch(in); err != nil {
		return nil, err
	}
	cur, err := getItem(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errItemNotFound
	}
	u := &itemUpdate{projectID: cur.ProjectID, operatorID: operatorID, in: in, cur: cur}
	if u.st, err = loadSettings(ctx, s.pool, u.projectID); err != nil {
		return nil, err
	}
	if in.CategoryID != nil && *in.CategoryID != cur.CategoryID {
		if u.target, err = getCategory(ctx, s.pool, u.projectID, *in.CategoryID); err != nil {
			return nil, err
		}
		if u.target == nil {
			return nil, httpx.NotFound("目标归类节点")
		}
	}

	var out *Item
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		r, cat, err := u.lock(ctx, tx)
		if err != nil {
			return err
		}
		after := *r
		fieldsChanged, err := u.applyFields(r, &after)
		if err != nil {
			return err
		}
		afterChain, conflict, err := u.place(ctx, tx, r, &after, cat)
		if err != nil {
			return err
		}
		if !fieldsChanged && after.CategoryID == r.CategoryID && after.ItemNo == r.ItemNo && names.SameOptional(after.ArchiveNo, r.ArchiveNo) {
			out, err = readItem(ctx, tx, u.st, id) // 没有变化
			return err
		}
		if err := u.write(ctx, tx, r, &after, afterChain, conflict); err != nil {
			return err
		}
		if out, err = readItem(ctx, tx, u.st, id); err != nil {
			return err
		}
		ev.Add(events.CatalogChanged(u.projectID, []uuid.UUID{after.CategoryID, r.CategoryID}, []uuid.UUID{id}))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// checkItemPatch 校验修改条目的参数（400）。
func checkItemPatch(in ItemPatch) error {
	if in.RowVersion == nil {
		return errMissingRowVersion
	}
	if err := checkRowVersion(*in.RowVersion); err != nil {
		return err
	}
	if in.ItemNo != nil && (*in.ItemNo < 1 || *in.ItemNo > maxItemNo) {
		return httpx.Invalid("件号要是 1–%d 的整数", maxItemNo)
	}
	return nil
}

// itemUpdate 是一次修改条目在事务外读好的：项目设置、改之前读到的条目 cur、要移去的节点 target（不移动为 nil）。
type itemUpdate struct {
	projectID, operatorID uuid.UUID
	in                    ItemPatch
	st                    *settings
	cur                   *itemRow
	target                *catRow
}

// lock 按顺序加锁并检查：归类树锁（共享）→ 节点行（移动锁目标节点，改件号锁所在节点：同一个节点里分配和检查件号的事务
// 串行）→ 条目行（锁定的不能改、版本要对）。返回锁住的条目和节点（不用锁节点时为 nil）。
func (u *itemUpdate) lock(ctx context.Context, tx pgx.Tx) (*itemRow, *catRow, error) {
	if err := project.LockCatalogTree(ctx, tx, u.projectID, false); err != nil {
		return nil, nil, err
	}
	var cat *catRow
	lockID := uuid.Nil
	switch {
	case u.target != nil:
		lockID = u.target.ID
	case u.in.ItemNo != nil:
		lockID = u.cur.CategoryID
	}
	if lockID != uuid.Nil {
		var err error
		if cat, err = lockLiveCategory(ctx, tx, u.projectID, lockID, httpx.NotFound("目标归类节点")); err != nil {
			return nil, nil, err
		}
	}
	r, err := lockItem(ctx, tx, u.cur.ID)
	if err != nil {
		return nil, nil, err
	}
	if r == nil || r.Deleted {
		return nil, nil, errItemNotFound
	}
	if r.Status == statusLocked {
		return nil, nil, errLockedEdit("修改")
	}
	if r.RowVersion != *u.in.RowVersion || r.CategoryID != u.cur.CategoryID {
		return nil, nil, staleVersion(r.RowVersion)
	}
	return r, cat, nil
}

// applyFields 把题名、著录的修改写进 after，返回变了没有。
func (u *itemUpdate) applyFields(r, after *itemRow) (bool, error) {
	if u.in.Title == nil && u.in.ExtraFields == nil {
		return false, nil
	}
	t, f, issues := u.st.applyEdits(r.Title, r.ExtraFields, edits{Title: u.in.Title, Fields: u.in.ExtraFields})
	if len(issues) > 0 {
		return false, fieldsError(issues)
	}
	after.Title, after.ExtraFields = t, f
	return t != r.Title || !sameFields(f, r.ExtraFields), nil
}

// place 算移动、改件号之后的节点、件号和档号（写进 after）：显式给的件号要没人用过（含已删除的），否则取节点里的下一个；
// 显式改件号时档号撞了 409，自动分配的撞了留空、返回撞了谁（conflict）。不移动也不改件号时什么都不做（afterChain 为空）。
func (u *itemUpdate) place(ctx context.Context, tx pgx.Tx, r, after *itemRow, cat *catRow) (chain, map[string]any, error) {
	moving := u.target != nil
	explicitNo := u.in.ItemNo != nil && (moving || *u.in.ItemNo != r.ItemNo)
	if !moving && !explicitNo {
		return nil, nil, nil
	}
	if moving {
		after.CategoryID, after.CategoryPath = cat.ID, cat.PathCode
	}
	if explicitNo {
		after.ItemNo = *u.in.ItemNo
		if err := checkItemNoFree(ctx, tx, after.CategoryID, after.ItemNo, r.ID); err != nil {
			return nil, nil, err
		}
	} else {
		var err error
		if after.ItemNo, err = nextItemNo(ctx, tx, after.CategoryID); err != nil {
			return nil, nil, err
		}
		if after.ItemNo > maxItemNo {
			return nil, nil, httpx.InvalidState(fmt.Sprintf("目标节点里的件号已经用到 %d，不能再移进条目", maxItemNo))
		}
	}
	if u.st.tmpl == nil {
		what := "改件号"
		if moving {
			what = "移动条目"
		}
		return nil, nil, u.st.templateInvalid(what)
	}
	afterChain, err := categoryChain(ctx, tx, u.projectID, after.CategoryPath)
	if err != nil {
		return nil, nil, err
	}
	if !explicitNo {
		var conflict map[string]any
		after.ArchiveNo, conflict, err = assignArchiveNo(ctx, tx, u.st, u.projectID, r.ID, afterChain, after.ItemNo)
		return afterChain, conflict, err
	}
	no, h, err := reserveArchiveNo(ctx, tx, u.st, u.projectID, r.ID, afterChain, after.ItemNo)
	if err != nil {
		return nil, nil, err
	}
	if no == "" {
		after.ArchiveNo = nil // 缺级
		return afterChain, nil, nil
	}
	if h != nil {
		return nil, nil, httpx.Conflict("", fmt.Sprintf("改了件号之后档号“%s”和已有的条目（第 %d 件，%s）重复，请换一个件号",
			no, h.ItemNo, titleOrPlaceholder(h.Title)))
	}
	after.ArchiveNo = &no
	return afterChain, nil, nil
}

// checkItemNoFree：节点 categoryID 里的件号 itemNo 没被（except 以外的）条目用过，已删除的也算用过（件号不回收）。
func checkItemNoFree(ctx context.Context, tx pgx.Tx, categoryID uuid.UUID, itemNo int, except uuid.UUID) error {
	u, err := itemNoTaken(ctx, tx, categoryID, itemNo, except)
	if err != nil {
		return err
	}
	if u != nil && u.Deleted {
		return httpx.Conflict("", fmt.Sprintf("这个归类节点里的第 %d 件以前用过（条目已删除，件号不回收），请换一个件号", itemNo))
	}
	if u != nil {
		return httpx.Conflict("", fmt.Sprintf("这个归类节点里已有第 %d 件（%s），请换一个件号", itemNo, titleOrPlaceholder(u.Title)))
	}
	return nil
}

// write 写条目行和审计（移动时审计带前后的层级路径）。
func (u *itemUpdate) write(ctx context.Context, tx pgx.Tx, r, after *itemRow, afterChain chain, conflict map[string]any) error {
	if err := updateItemRow(ctx, tx, after, u.operatorID); err != nil {
		return err
	}
	var beforePath string
	if after.CategoryID != r.CategoryID {
		beforeChain, err := categoryChain(ctx, tx, u.projectID, r.CategoryPath)
		if err != nil {
			return err
		}
		beforePath = beforeChain.path()
	}
	action, b, a := itemUpdateAudit(r, after, beforePath, afterChain.path(), conflict)
	return audit.Write(ctx, tx, audit.Entry{ProjectID: &u.projectID, OperatorID: audit.Operator(u.operatorID),
		TargetType: audit.TargetArchiveItem, TargetID: r.ID, Action: action,
		Detail: map[string]any{"before": b, "after": a}})
}

// itemUpdateAudit 是改条目的审计：动作（移到别的节点是 move，其余 update）和改前、改后变了的项（题名、著录项按 key、
// 节点和层级路径、件号、档号）。beforePath、afterPath 是移动前后的层级路径（没移动时不用）；conflict 是自动分配的档号撞了
// 时记下的（没有为 nil），写在改后里。
func itemUpdateAudit(before, after *itemRow, beforePath, afterPath string, conflict map[string]any) (action string,
	b, a map[string]any) {
	b, a = map[string]any{}, map[string]any{}
	if after.Title != before.Title {
		b["title"], a["title"] = before.Title, after.Title
	}
	if fb, fa := fieldDiff(before.ExtraFields, after.ExtraFields); len(fa) > 0 {
		b["extra_fields"], a["extra_fields"] = fb, fa
	}
	action = "update"
	if after.CategoryID != before.CategoryID {
		action = "move"
		b["category_id"], a["category_id"] = before.CategoryID, after.CategoryID
		b["category_path"], a["category_path"] = beforePath, afterPath
	}
	if after.ItemNo != before.ItemNo {
		b["item_no"], a["item_no"] = before.ItemNo, after.ItemNo
	}
	if !names.SameOptional(after.ArchiveNo, before.ArchiveNo) {
		b["archive_no"], a["archive_no"] = before.ArchiveNo, after.ArchiveNo
	}
	if conflict != nil {
		a["archive_no_conflict"] = conflict
	}
	return action, b, a
}

// DeleteItem 撤销归档：软删除条目，页一并移出（每页一条 unlink，带 item_deleted），来源文件夹回到未归档。
// 只有未锁定的可以（封存、修改中都行）。rowVersion 为 nil 时不核对版本。projectID 是条目所在的项目（中间件已经查过）。
func (s *Service) DeleteItem(ctx context.Context, operatorID, projectID, id uuid.UUID, rowVersion *int) error {
	if rowVersion != nil {
		if err := checkRowVersion(*rowVersion); err != nil {
			return err
		}
	}
	return s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		r, err := lockedLiveItem(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if r.Status == statusLocked {
			return errLockedEdit("撤销归档")
		}
		if rowVersion != nil && r.RowVersion != *rowVersion {
			return staleVersion(r.RowVersion)
		}
		// 一并移出（不变量：已删除的条目没有挂接行）；没有页时不拿文件树锁。
		pages, err := removeAllPages(ctx, tx, projectID, operatorID, r)
		if err != nil {
			return err
		}
		ch, err := categoryChain(ctx, tx, projectID, r.CategoryPath)
		if err != nil {
			return err
		}
		if err := softDeleteItem(ctx, tx, id, operatorID); err != nil {
			return err
		}
		before := map[string]any{"category_id": r.CategoryID, "category_path": ch.path(),
			"item_no": r.ItemNo, "archive_no": r.ArchiveNo, "title": r.Title, "status": r.Status,
			"source_status": r.SourceStatus, "page_count": len(pages.Plan.Unlinked)}
		paths, err := file.FolderPaths(ctx, tx, []uuid.UUID{*r.SourceFolderID})
		if err != nil {
			return err
		}
		before["source_folder_id"], before["source_folder_path"] = *r.SourceFolderID, paths[*r.SourceFolderID]
		if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(operatorID),
			TargetType: audit.TargetArchiveItem, TargetID: id, Action: "delete",
			Detail: map[string]any{"before": before}}); err != nil {
			return err
		}
		ev.Add(pages.filesEvent(projectID)...)
		ev.Add(events.FoldersChanged(projectID, sourceIDs(r)...))
		ev.Add(events.CatalogChanged(projectID, []uuid.UUID{r.CategoryID}, []uuid.UUID{id}))
		return nil
	})
}
