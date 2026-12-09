package catalog

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

// 改节点的审计：只留变了的项；换了上级是 move；改后带重算件数，撞号的有才写。
func TestCategoryUpdateAudit(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	before := &catRow{ParentID: &p1, PathCode: "00001.00001.", CategoryType: "year", CategoryCode: "2020", CategoryName: "2020 年"}
	renamed := *before
	renamed.CategoryName = "二〇二〇年"
	action, b, a := categoryUpdateAudit(before, &renamed, "根/2020 年", "根/二〇二〇年", renumberResult{})
	if action != "update" || len(b) != 2 || b["category_name"] != "2020 年" || a["category_path"] != "根/二〇二〇年" ||
		a["renumbered"] != 0 || a["archive_no_conflicts"] != nil {
		t.Errorf("改名：%s %v %v", action, b, a)
	}

	moved := *before
	moved.ParentID, moved.PathCode = &p2, "00001.00002.00001."
	action, b, a = categoryUpdateAudit(before, &moved, "根/2020 年", "根/文书/2020 年",
		renumberResult{Changed: []uuid.UUID{uuid.New()}, Conflicts: 1})
	if action != "move" || b["parent_id"] != p1.String() || a["parent_id"] != p2.String() || a["renumbered"] != 1 ||
		a["archive_no_conflicts"] != 1 || b["category_name"] != nil {
		t.Errorf("移动：%s %v %v", action, b, a)
	}
}

func TestCategoryDiffChanges(t *testing.T) {
	tests := []struct {
		d    categoryDiff
		want []string
	}{
		{categoryDiff{nameChanged: true}, nil},
		{categoryDiff{codeChanged: true}, []string{"category_code"}},
		{categoryDiff{move: true, codeChanged: true, typeChanged: true}, []string{"move", "category_code", "category_type"}},
	}
	for _, tc := range tests {
		if got := tc.d.changes(); !slices.Equal(got, tc.want) {
			t.Errorf("%+v：%v", tc.d, got)
		}
	}
}
