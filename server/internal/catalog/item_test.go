package catalog

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestItemUpdateAudit(t *testing.T) {
	cat1, cat2 := uuid.New(), uuid.New()
	base := itemRow{CategoryID: cat1, ItemNo: 3, ArchiveNo: strPtr("A-0003"), Title: "旧题名",
		ExtraFields: map[string]any{"author": "张三", "secret": "内部"}}
	asJSON := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	for _, c := range []struct {
		name       string
		edit       func(r *itemRow)
		conflict   map[string]any
		action     string
		wantBefore string
		wantAfter  string
	}{
		{"没变", func(*itemRow) {}, nil, "update", `{}`, `{}`},
		{"题名和著录项（删掉的 key 记 null）", func(r *itemRow) {
			r.Title = "新题名"
			r.ExtraFields = map[string]any{"author": "李四"}
		}, nil, "update",
			`{"extra_fields":{"author":"张三","secret":"内部"},"title":"旧题名"}`,
			`{"extra_fields":{"author":"李四","secret":null},"title":"新题名"}`},
		{"改件号，档号跟着变", func(r *itemRow) { r.ItemNo, r.ArchiveNo = 5, strPtr("A-0005") }, nil, "update",
			`{"archive_no":"A-0003","item_no":3}`, `{"archive_no":"A-0005","item_no":5}`},
		{"移到别的节点，档号撞了留空", func(r *itemRow) { r.CategoryID, r.ItemNo, r.ArchiveNo = cat2, 1, nil },
			map[string]any{"archive_no": "B-0001"}, "move",
			`{"archive_no":"A-0003","category_id":"` + cat1.String() + `","category_path":"甲","item_no":3}`,
			`{"archive_no":null,"archive_no_conflict":{"archive_no":"B-0001"},"category_id":"` + cat2.String() +
				`","category_path":"乙","item_no":1}`},
	} {
		after := base
		after.ExtraFields = map[string]any{"author": "张三", "secret": "内部"}
		c.edit(&after)
		action, b, a := itemUpdateAudit(&base, &after, "甲", "乙", c.conflict)
		if action != c.action || asJSON(b) != c.wantBefore || asJSON(a) != c.wantAfter {
			t.Errorf("%s：%s\n  改前 %s\n  改后 %s", c.name, action, asJSON(b), asJSON(a))
		}
	}
}

// 改条目要带正整数的 row_version；件号要在 1–maxItemNo。
func TestCheckItemPatch(t *testing.T) {
	v := func(n int) *int { return &n }
	tests := []struct {
		name string
		in   ItemPatch
		bad  bool
	}{
		{"正常", ItemPatch{RowVersion: v(1)}, false},
		{"缺 row_version", ItemPatch{}, true},
		{"row_version 是 0", ItemPatch{RowVersion: v(0)}, true},
		{"row_version 是负数", ItemPatch{RowVersion: v(-1)}, true},
		{"件号 0", ItemPatch{RowVersion: v(1), ItemNo: v(0)}, true},
		{"件号最大", ItemPatch{RowVersion: v(1), ItemNo: v(maxItemNo)}, false},
		{"件号超出", ItemPatch{RowVersion: v(1), ItemNo: v(maxItemNo + 1)}, true},
	}
	for _, tt := range tests {
		if err := checkItemPatch(tt.in); (err != nil) != tt.bad {
			t.Errorf("%s：%v", tt.name, err)
		}
	}
}
