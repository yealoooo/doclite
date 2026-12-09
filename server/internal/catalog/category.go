package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/audit"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/platform/pathcode"
	"doclite/server/internal/project"
)

// 归类节点（requirements 5.9"节点"）：
//   - 类型 fonds、category、year、retention、org、custom（root 只在建项目时建）；同一链可以有多层同类型；
//   - 编码 1–32 字，规则见 names.ValidateCategoryCode（分隔符来自当前模板），只在新建和改编码时校验；同一层按编码
//     判重（区分大小写，409 `conflict`）；名称去首尾空白 1–100 字，不能有控制字符，同层可重名；
//   - 根节点不能改名、改编码、改类型、移动、删除（409 `invalid_state`），原样提交按没有变化处理；
//   - 移动、改编码、改类型：归类树排他锁；子树里有锁定的条目 409 `item_locked`；否则同一个事务里重算子树里未锁定
//     条目的档号（numbering.go 的 renumberSubtree），撞号的留空；移进自己的子树 409 `tree_cycle`；
//   - 删除：软删除整棵子树（排他锁），子树里还有未删除的条目 409 `category_not_empty`；
//   - 新建子节点的 path_code 由父节点 last_child_no 原子分配，不回收，每层 ≤ 99999（409 `tree_full`）；
//     sort_no 是父节点下的序号（新建、移入的排在最后）；
//   - 审计 archive_category：create、update、move、delete、renumber（按新模板重新生成），detail 的节点状态是
//     {category_name, category_code, category_type, path_code, parent_id, category_path}，只放变了的；
//   - 事件 catalog.changed：新建 [新节点, 父节点]；修改 [自己, 原父节点, 新父节点]、item_ids 是档号变了的条目；
//     删除 [父节点, 删掉的节点…]。

// CategoryList 是 `GET /api/projects/{pid}/archive-categories?parent_id=`：父节点本身和它的直接子节点。
type CategoryList struct {
	Parent Category   `json:"parent"`
	Items  []Category `json:"items"`
}

// UpdatedCategory 是修改节点的响应：节点加这次重算的结果。
type UpdatedCategory struct {
	Category
	// Renumbered 是这次档号变了的条目数。
	Renumbered int `json:"renumbered"`
	// ArchiveNoConflicts 是重算后因为撞号档号留空的条目数。
	ArchiveNoConflicts int `json:"archive_no_conflicts"`
}

// ListCategories 是 parentID（nil 是根节点）的直接子节点。父节点不在这个项目里或已删除 404。
func (s *Service) ListCategories(ctx context.Context, projectID uuid.UUID, parentID *uuid.UUID) (*CategoryList, error) {
	var out *CategoryList
	err := db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		var parent *catRow
		var err error
		if parentID == nil {
			parent, err = rootCategory(ctx, tx, projectID)
		} else {
			parent, err = getCategory(ctx, tx, projectID, *parentID)
		}
		if err != nil {
			return err
		}
		if parent == nil {
			return errCategoryNotFound
		}
		pv, err := categoryView(ctx, tx, parent.ID)
		if err != nil {
			return err
		}
		items, err := childCategories(ctx, tx, parent.ID)
		if err != nil {
			return err
		}
		out = &CategoryList{Parent: pv, Items: items}
		return nil
	})
	return out, err
}

// CategoryInput 是新建节点的输入。ParentID 为 nil 时建在根节点下。
type CategoryInput struct {
	ParentID     *uuid.UUID `json:"parent_id"`
	CategoryType string     `json:"category_type"`
	CategoryCode string     `json:"category_code"`
	CategoryName string     `json:"category_name"`
}

func codeConflict(code string) error {
	return httpx.Conflict("", fmt.Sprintf("同一层已有编码为“%s”的节点（区分大小写），请换一个编码", code))
}

var errTreeFull = httpx.Conflict(httpx.CodeTreeFull, fmt.Sprintf("这一层的节点已经到上限（%d 个，编码不回收），请换一个上级节点", pathcode.MaxChildNo))

// categoryState 是审计里节点的状态。
func categoryState(c *catRow, path string) map[string]any {
	var parent any
	if c.ParentID != nil {
		parent = c.ParentID.String()
	}
	return map[string]any{"category_name": c.CategoryName, "category_code": c.CategoryCode, "category_type": c.CategoryType,
		"path_code": c.PathCode, "parent_id": parent, "category_path": path}
}

// CreateCategory 新建节点。
func (s *Service) CreateCategory(ctx context.Context, operatorID, projectID uuid.UUID, in CategoryInput) (*Category, error) {
	if err := checkCategoryType(in.CategoryType); err != nil {
		return nil, err
	}
	name, err := normalizeCategoryName(in.CategoryName)
	if err != nil {
		return nil, err
	}
	st, err := loadSettings(ctx, s.pool, projectID)
	if err != nil {
		return nil, err
	}
	if err := names.ValidateCategoryCode(in.CategoryCode, st.separators()); err != nil {
		return nil, httpx.Invalid("%s", err.Error())
	}
	var out Category
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := project.LockCatalogTree(ctx, tx, projectID, false); err != nil {
			return err
		}
		parentID := in.ParentID
		if parentID == nil {
			root, err := rootCategory(ctx, tx, projectID)
			if err != nil {
				return err
			}
			if root == nil {
				return errCategoryNotFound
			}
			parentID = &root.ID
		}
		locked, err := lockCategories(ctx, tx, projectID, *parentID)
		if err != nil {
			return err
		}
		parent := locked[*parentID]
		if parent == nil || parent.Deleted {
			return httpx.NotFound("上级归类节点")
		}
		if dup, err := siblingWithCode(ctx, tx, parent.ID, in.CategoryCode, uuid.Nil); err != nil {
			return err
		} else if dup != uuid.Nil {
			return codeConflict(in.CategoryCode)
		}
		path, childNo, ok, err := allocChildPath(ctx, tx, parent.ID)
		if err != nil {
			return err
		}
		if !ok {
			return errTreeFull
		}
		c := &catRow{ID: db.NewID(), ProjectID: projectID, ParentID: &parent.ID, PathCode: path, CategoryType: in.CategoryType, CategoryCode: in.CategoryCode,
			CategoryName: name, SortNo: childNo}
		if err := insertCategory(ctx, tx, c); err != nil {
			if db.UniqueViolation(err, "ux_archive_categories_code") {
				return codeConflict(in.CategoryCode)
			}
			return err
		}
		ch, err := categoryChain(ctx, tx, projectID, path)
		if err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(operatorID),
			TargetType: audit.TargetArchiveCategory, TargetID: c.ID, Action: "create",
			Detail: map[string]any{"after": categoryState(c, ch.path())}}); err != nil {
			return err
		}
		if out, err = categoryView(ctx, tx, c.ID); err != nil {
			return err
		}
		ev.Add(events.CatalogChanged(projectID, []uuid.UUID{c.ID, parent.ID}, nil))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// CategoryPatch 是修改节点的输入；nil 表示不改，和现在一样的当作没给。
type CategoryPatch struct {
	CategoryName *string    `json:"category_name"`
	CategoryCode *string    `json:"category_code"`
	CategoryType *string    `json:"category_type"`
	ParentID     *uuid.UUID `json:"parent_id"`
}

// categoryDiff 是修改后的值和变了哪些。
type categoryDiff struct {
	name, code, typ                    string
	parentID                           uuid.UUID
	nameChanged, codeChanged, typeChgd bool
	move                               bool
}

func (d categoryDiff) any() bool       { return d.nameChanged || d.codeChanged || d.typeChgd || d.move }
func (d categoryDiff) exclusive() bool { return d.codeChanged || d.typeChgd || d.move }

// diffCategory 校验修改（400），算出变了哪些；根节点有变化 409 `invalid_state`。
func diffCategory(cur *catRow, in CategoryPatch, st *settings) (categoryDiff, error) {
	d := categoryDiff{name: cur.CategoryName, code: cur.CategoryCode, typ: cur.CategoryType}
	if in.CategoryName != nil && strings.TrimSpace(*in.CategoryName) != cur.CategoryName {
		n, err := normalizeCategoryName(*in.CategoryName)
		if err != nil {
			return d, err
		}
		d.name, d.nameChanged = n, true
	}
	if in.CategoryCode != nil && *in.CategoryCode != cur.CategoryCode {
		if err := names.ValidateCategoryCode(*in.CategoryCode, st.separators()); err != nil {
			return d, httpx.Invalid("%s", err.Error())
		}
		d.code, d.codeChanged = *in.CategoryCode, true
	}
	if in.CategoryType != nil && *in.CategoryType != cur.CategoryType {
		if err := checkCategoryType(*in.CategoryType); err != nil {
			return d, err
		}
		d.typ, d.typeChgd = *in.CategoryType, true
	}
	if in.ParentID != nil && (cur.ParentID == nil || *in.ParentID != *cur.ParentID) {
		d.parentID, d.move = *in.ParentID, true
	}
	if cur.ParentID == nil && d.any() {
		return d, httpx.InvalidState("根节点不能改名、改编码、改类型或移动（它的名称和编码跟着项目）")
	}
	return d, nil
}

// changes 是触发重算档号的变化（审计的 cause.changes）。
func (d categoryDiff) changes() []string {
	var out []string
	if d.move {
		out = append(out, "move")
	}
	if d.codeChanged {
		out = append(out, "category_code")
	}
	if d.typeChgd {
		out = append(out, "category_type")
	}
	return out
}

// UpdateCategory 改名、改编码、改类型、移动。改编码、类型、移动（exclusive）拿归类树排他锁并重算子树的档号，只改名拿共享锁。
func (s *Service) UpdateCategory(ctx context.Context, operatorID, projectID, id uuid.UUID, in CategoryPatch) (*UpdatedCategory, error) {
	st, err := loadSettings(ctx, s.pool, projectID)
	if err != nil {
		return nil, err
	}
	cur, err := getCategory(ctx, s.pool, projectID, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errCategoryNotFound
	}
	d, err := diffCategory(cur, in, st)
	if err != nil {
		return nil, err
	}
	if !d.any() {
		v, err := categoryView(ctx, s.pool, id)
		if err != nil {
			return nil, err
		}
		return &UpdatedCategory{Category: v}, nil
	}
	exclusive := d.exclusive()

	var out *UpdatedCategory
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		node, locked, err := lockForCategoryUpdate(ctx, tx, cur, d, exclusive)
		if err != nil {
			return err
		}
		// 锁住之后按最新的值重新算一遍（拿锁之前别人可能改过）。
		d, err := diffCategory(node, in, st)
		if err != nil {
			return err
		}
		if !d.any() {
			v, err := categoryView(ctx, tx, id)
			out = &UpdatedCategory{Category: v}
			return err
		}
		if d.exclusive() && !exclusive {
			return httpx.Conflict("", "节点刚被别人修改过，请刷新后再试")
		}
		var newParent *catRow
		if d.move {
			newParent = locked[d.parentID]
		}
		u := &categoryUpdate{projectID: projectID, operatorID: operatorID, node: node, newParent: newParent, d: d, st: st,
			exclusive: exclusive}
		out, err = u.write(ctx, tx, ev)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// categoryUpdate 是锁住、按最新的值重新比较之后的一次修改：node 是锁住的节点，newParent 是移动的目标（不移动为 nil）。
type categoryUpdate struct {
	projectID, operatorID uuid.UUID
	node, newParent       *catRow
	d                     categoryDiff
	st                    *settings
	exclusive             bool
}

// write 检查、写节点，exclusive 时重算子树的档号，写审计，加 catalog.changed 事件，返回响应。
func (u *categoryUpdate) write(ctx context.Context, tx pgx.Tx, ev *events.Pending) (*UpdatedCategory, error) {
	projectID, node, d, id := u.projectID, u.node, u.d, u.node.ID
	if err := checkCategoryUpdate(ctx, tx, projectID, node, u.newParent, d, u.exclusive); err != nil {
		return nil, err
	}
	beforeChain, err := categoryChain(ctx, tx, projectID, node.PathCode)
	if err != nil {
		return nil, err
	}
	after, err := writeCategoryUpdate(ctx, tx, projectID, node, u.newParent, d)
	if err != nil {
		return nil, err
	}
	var rr renumberResult
	if u.exclusive {
		rr, err = renumberSubtree(ctx, tx, renumberScope{ProjectID: projectID, OperatorID: u.operatorID, Path: after.PathCode,
			Settings: u.st, Cause: map[string]any{"category_id": id, "changes": d.changes()}, What: "修改节点的编码、类型或位置"})
		if err != nil {
			return nil, err
		}
	}
	afterChain, err := categoryChain(ctx, tx, projectID, after.PathCode)
	if err != nil {
		return nil, err
	}
	action, bs, as := categoryUpdateAudit(node, after, beforeChain.path(), afterChain.path(), rr)
	if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(u.operatorID),
		TargetType: audit.TargetArchiveCategory, TargetID: id, Action: action,
		Detail: map[string]any{"before": bs, "after": as}}); err != nil {
		return nil, err
	}
	v, err := categoryView(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	catIDs := []uuid.UUID{id, *node.ParentID}
	if d.move {
		catIDs = append(catIDs, u.newParent.ID)
	}
	ev.Add(events.CatalogChanged(projectID, catIDs, rr.Changed))
	return &UpdatedCategory{Category: v, Renumbered: len(rr.Changed), ArchiveNoConflicts: rr.Conflicts}, nil
}

// lockForCategoryUpdate 拿归类树锁（exclusive 时排他），锁住节点、它现在的上级、要移去的节点的行，返回锁住的节点和全部锁住的行。
func lockForCategoryUpdate(ctx context.Context, tx pgx.Tx, cur *catRow, d categoryDiff, exclusive bool) (*catRow,
	map[uuid.UUID]*catRow, error) {
	if err := project.LockCatalogTree(ctx, tx, cur.ProjectID, exclusive); err != nil {
		return nil, nil, err
	}
	ids := []uuid.UUID{cur.ID}
	if cur.ParentID != nil {
		ids = append(ids, *cur.ParentID)
	}
	if d.move {
		ids = append(ids, d.parentID)
	}
	locked, err := lockCategories(ctx, tx, cur.ProjectID, ids...)
	if err != nil {
		return nil, nil, err
	}
	node := locked[cur.ID]
	if node == nil || node.Deleted {
		return nil, nil, errCategoryNotFound
	}
	return node, locked, nil
}

// checkCategoryUpdate 在锁内检查修改能不能做：移动的目标节点要在、不能是自己或下级（409 tree_cycle）；改编码、类型、移动时
// 子树里不能有已锁定的条目（409 item_locked；exclusive 是拿锁时按的，锁内重算的 d 可能不再要排他）；改编码、移动后同一上级
// 下编码不能重复。newParent 不移动时为 nil。
func checkCategoryUpdate(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, node, newParent *catRow, d categoryDiff,
	exclusive bool) error {
	parentID := *node.ParentID
	if d.move {
		if newParent == nil || newParent.Deleted {
			return httpx.NotFound("目标归类节点")
		}
		if strings.HasPrefix(newParent.PathCode, node.PathCode) {
			return httpx.Conflict(httpx.CodeTreeCycle, "不能把节点移到它自己或它下面的节点里")
		}
		parentID = newParent.ID
	}
	if exclusive {
		n, ex, err := subtreeItems(ctx, tx, projectID, node.PathCode, "locked")
		if err != nil {
			return err
		}
		if n > 0 {
			return httpx.Conflict(httpx.CodeItemLocked, fmt.Sprintf(
				"「%s」下面（含下级节点）有 %d 个已锁定的条目（例如「%s」第 %d 件），不能移动、改编码或改类型；先解锁这些条目",
				node.CategoryName, n, ex.CategoryName, ex.ItemNo))
		}
	}
	if d.codeChanged || d.move {
		if dup, err := siblingWithCode(ctx, tx, parentID, d.code, node.ID); err != nil {
			return err
		} else if dup != uuid.Nil {
			return codeConflict(d.code)
		}
	}
	return nil
}

// writeCategoryUpdate 写节点行：名称、编码、类型；移动时在新上级下分配 path_code、整棵子树改过去。返回改后的节点。
func writeCategoryUpdate(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, node, newParent *catRow, d categoryDiff) (*catRow, error) {
	after := *node
	after.CategoryName, after.CategoryCode, after.CategoryType = d.name, d.code, d.typ
	if d.move {
		path, childNo, ok, err := allocChildPath(ctx, tx, newParent.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errTreeFull
		}
		if err := moveSubtreePaths(ctx, tx, projectID, node.PathCode, path); err != nil {
			return nil, err
		}
		after.PathCode, after.ParentID, after.SortNo = path, &newParent.ID, childNo
	}
	if err := updateCategoryRow(ctx, tx, &after); err != nil {
		if db.UniqueViolation(err, "ux_archive_categories_code") {
			return nil, codeConflict(d.code)
		}
		return nil, err
	}
	return &after, nil
}

// categoryUpdateAudit 是改节点的审计：动作（换了上级是 move，其余 update），改前、改后只留变了的项，改后另带重算了几件
// （renumbered）和撞号留空的件数（archive_no_conflicts，有才写）。
func categoryUpdateAudit(before, after *catRow, beforePath, afterPath string, rr renumberResult) (action string, b, a map[string]any) {
	b, a = categoryState(before, beforePath), categoryState(after, afterPath)
	for k, v := range b {
		if v == a[k] {
			delete(b, k)
			delete(a, k)
		}
	}
	a["renumbered"] = len(rr.Changed)
	if rr.Conflicts > 0 {
		a["archive_no_conflicts"] = rr.Conflicts
	}
	action = "update"
	if _, moved := b["parent_id"]; moved {
		action = "move"
	}
	return action, b, a
}

// DeleteCategory 软删除节点的整棵子树。
func (s *Service) DeleteCategory(ctx context.Context, operatorID, projectID, id uuid.UUID) error {
	cur, err := getCategory(ctx, s.pool, projectID, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return errCategoryNotFound
	}
	if cur.ParentID == nil {
		return httpx.InvalidState("根节点不能删除")
	}
	return s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := project.LockCatalogTree(ctx, tx, projectID, true); err != nil {
			return err
		}
		locked, err := lockCategories(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		node := locked[id]
		if node == nil || node.Deleted {
			return errCategoryNotFound
		}
		n, ex, err := subtreeItems(ctx, tx, projectID, node.PathCode, "")
		if err != nil {
			return err
		}
		if n > 0 {
			return httpx.Conflict("category_not_empty", fmt.Sprintf(
				"「%s」下面（含下级节点）还有 %d 个条目（例如「%s」第 %d 件「%s」），不能删除；先把这些条目删除或移走",
				node.CategoryName, n, ex.CategoryName, ex.ItemNo, titleOrPlaceholder(ex.Title)))
		}
		ch, err := categoryChain(ctx, tx, projectID, node.PathCode)
		if err != nil {
			return err
		}
		deleted, err := softDeleteSubtree(ctx, tx, projectID, node.PathCode)
		if err != nil {
			return err
		}
		if err := audit.Write(ctx, tx, audit.Entry{ProjectID: &projectID, OperatorID: audit.Operator(operatorID),
			TargetType: audit.TargetArchiveCategory, TargetID: id, Action: "delete",
			Detail: map[string]any{"before": categoryState(node, ch.path()),
				"after": map[string]any{"deleted_categories": len(deleted)}}}); err != nil {
			return err
		}
		ev.Add(events.CatalogChanged(projectID, append([]uuid.UUID{*node.ParentID}, deleted...), nil))
		return nil
	})
}
