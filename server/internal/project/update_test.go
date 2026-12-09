package project

import (
	"encoding/json"
	"slices"
	"testing"
)

// 修改项目只把真的变了的项写进审计（settings 按规范形式比较，键的顺序不算变化）。
func TestProjectChangeApply(t *testing.T) {
	str := func(s string) *string { return &s }
	before := &projectRow{ProjectName: "旧名", Description: str("说明"), Status: "active",
		Settings: []byte(`{"a":1,"b":2}`)}
	cases := []struct {
		name string
		c    projectChange
		want []string // 审计 after 里的键
	}{
		{"nothing", projectChange{}, nil},
		{"same values", projectChange{name: str("旧名"), desc: str("说明"), setDesc: true, status: str("active"),
			settings: json.RawMessage(`{"b":2,"a":1}`)}, nil},
		{"rename", projectChange{name: str("新名")}, []string{"project_name"}},
		{"clear description", projectChange{setDesc: true}, []string{"description"}},
		{"status and settings", projectChange{status: str("archived"), settings: json.RawMessage(`{"a":2}`)},
			[]string{"settings", "status"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			after, b, a := tc.c.apply(before)
			var keys []string
			for k := range a {
				keys = append(keys, k)
				if _, ok := b[k]; !ok {
					t.Errorf("before 里缺 %s", k)
				}
			}
			slices.Sort(keys)
			if !slices.Equal(keys, tc.want) {
				t.Fatalf("变了的项 %v，应为 %v", keys, tc.want)
			}
			if len(a) == 0 && (after.ProjectName != before.ProjectName || after.Status != before.Status) {
				t.Errorf("没变却改了行：%+v", after)
			}
		})
	}
	if before.ProjectName != "旧名" {
		t.Fatal("apply 不能改 before")
	}
}
