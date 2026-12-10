package imageflow

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"doclite/server/internal/platform/httpx"
)

func TestOrderMovesListsOnlyMovedFlows(t *testing.T) {
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cur := []Flow{{ID: a, FlowName: "A"}, {ID: b, FlowName: "B"}, {ID: c, FlowName: "C"}, {ID: d, FlowName: "D"}}

	// 没变：没有挪动的。
	if m, err := orderMoves(cur, []uuid.UUID{a, b, c, d}); err != nil || len(m) != 0 {
		t.Fatalf("没变：%v %v", m, err)
	}
	// 把 D 拖到最前：只有 D 挪了，从第 4 个到第 1 个。
	m, err := orderMoves(cur, []uuid.UUID{d, a, b, c})
	if err != nil || len(m) != 1 || m[0].ID != d || m[0].From != 4 || m[0].To != 1 || m[0].FlowName != "D" {
		t.Fatalf("拖 D 到最前：%+v %v", m, err)
	}
}

func TestOrderMovesRejectsDifferentSet(t *testing.T) {
	a, b, x := uuid.New(), uuid.New(), uuid.New()
	cur := []Flow{{ID: a}, {ID: b}}
	for name, ids := range map[string][]uuid.UUID{
		"少了一个": {a},
		"多了一个": {a, b, x},
		"换了一个": {a, x},
	} {
		_, err := orderMoves(cur, ids)
		var he *httpx.Error
		if !errors.As(err, &he) || he.Code != httpx.CodeConflict {
			t.Errorf("%s：期望 409 conflict，实际 %v", name, err)
		}
	}
}
