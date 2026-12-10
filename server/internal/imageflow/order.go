package imageflow

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/audit"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/xslices"
)

// Reorder 把未删除的流程排成 ids 的先后（操作栏上流程按钮的先后，"管理流程…"里拖动排）。ids 要正好是未删除的全部流程、
// 各一次：空、重复、超过 httpx.MaxBatchIDs 个 400 `invalid_input`；和现在的不一致（别人刚加了、删了）409 `conflict`。
// 返回排好的列表（同 List）。
//
// 挪动了的流程（现在的先后里不在最长递增子序列上的，拖一个就是一个）每个写一条审计（action reorder，detail
// `{flow_name, before: {position}, after: {position}}`，position 从 1 起）；没有变化时不写库、不审计、不发事件。
func (s *Service) Reorder(ctx context.Context, operatorID uuid.UUID, ids []uuid.UUID) ([]Flow, error) {
	if len(ids) == 0 {
		return nil, httpx.InvalidField("flow_ids", "flow_ids 不能为空")
	}
	if len(ids) > httpx.MaxBatchIDs {
		return nil, httpx.InvalidField("flow_ids", "flow_ids 最多 %d 个", httpx.MaxBatchIDs)
	}
	if len(xslices.Unique(ids)) != len(ids) {
		return nil, httpx.InvalidField("flow_ids", "flow_ids 里有重复的")
	}
	var out []Flow
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := lockLiveFlows(ctx, tx); err != nil {
			return err
		}
		cur, err := listFlows(ctx, tx)
		if err != nil {
			return err
		}
		moves, err := orderMoves(cur, ids)
		if err != nil {
			return err
		}
		if len(moves) == 0 {
			out = cur
			return nil
		}
		if err := setOrder(ctx, tx, ids); err != nil {
			return err
		}
		entries := make([]audit.Entry, len(moves))
		for i, m := range moves {
			entries[i] = audit.Entry{
				OperatorID: audit.Operator(operatorID), TargetType: audit.TargetImageFlow, TargetID: m.ID, Action: "reorder",
				Detail: map[string]any{"flow_name": m.FlowName, "before": map[string]any{"position": m.From}, "after": map[string]any{"position": m.To}},
			}
		}
		if err := audit.Write(ctx, tx, entries...); err != nil {
			return err
		}
		ev.Add(events.ImageFlowsChanged())
		out, err = listFlows(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// orderMove 是排序时挪动了的一个流程：从第 From 个到第 To 个（从 1 起）。
type orderMove struct {
	ID       uuid.UUID
	FlowName string
	From, To int
}

// orderMoves：按 ids 排 cur（现在的先后）时挪动了哪些（最长递增子序列以外的）。ids 和 cur 不是同一组（个数不同、有 cur 里
// 没有的）时 409 `conflict`。ids 已经去过重。
func orderMoves(cur []Flow, ids []uuid.UUID) ([]orderMove, error) {
	changed := httpx.Conflict("", "处理流程有变化（可能别人刚加了或删了流程），请刷新后再排")
	if len(cur) != len(ids) {
		return nil, changed
	}
	pos := make(map[uuid.UUID]int, len(ids))
	for i, id := range ids {
		pos[id] = i + 1
	}
	to := make([]int, len(cur)) // 现在的先后里，每个流程的新位置
	for i, f := range cur {
		p, ok := pos[f.ID]
		if !ok {
			return nil, changed
		}
		to[i] = p
	}
	keep := xslices.LongestIncreasing(to)
	var moves []orderMove
	for i, f := range cur {
		if !keep[i] {
			moves = append(moves, orderMove{ID: f.ID, FlowName: f.FlowName, From: i + 1, To: to[i]})
		}
	}
	return moves, nil
}
