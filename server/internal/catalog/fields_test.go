package catalog

import (
	"slices"
	"strings"
	"testing"

	"doclite/server/internal/project"
)

// testFieldSettings 是著录校验用的设置：责任者（必填、≤10）、文号（≤5）、日期、密级（选项）、备注（默认 500）。
func testFieldSettings() *settings {
	return newSettings(project.ParseSettings([]byte(`{"item_fields":[
		{"key":"author","label":"责任者","type":"text","required":true,"max_length":10},
		{"key":"doc_no","label":"文号","type":"text","max_length":5},
		{"key":"doc_date","label":"日期","type":"date","required":true},
		{"key":"secret","label":"密级","type":"enum","options":["公开","内部","秘密"],"default":"内部"},
		{"key":"remark","label":"备注","type":"text"}]}`)))
}

func TestApplyEditsChecksFormat(t *testing.T) {
	s := testFieldSettings()
	str := func(v string) *string { return &v }
	cases := []struct {
		name   string
		title  *string
		fields map[string]any
		keys   []string // 为空表示通过
		msg    string
	}{
		{"题名超长", str(strings.Repeat("题", 1001)), nil, []string{"title"}, "题名最长 1000 个字符"},
		{"题名换行", str("第一行\n第二行"), nil, []string{"title"}, "题名不能有控制字符"},
		{"题名 1000 字", str(strings.Repeat("题", 1000)), nil, nil, ""},
		{"文本超长", nil, map[string]any{"doc_no": "123456"}, []string{"doc_no"}, "文号最长 5 个字符"},
		{"文本控制字符", nil, map[string]any{"remark": "a\x07b"}, []string{"remark"}, "备注不能有控制字符"},
		{"文本换行可以", nil, map[string]any{"remark": "第一行\n第二行"}, nil, ""},
		{"文本默认最长 500", nil, map[string]any{"remark": strings.Repeat("字", 501)}, []string{"remark"}, "备注最长 500 个字符"},
		{"日期不存在", nil, map[string]any{"doc_date": "2025-02-30"}, []string{"doc_date"}, "日期不是合法的日期"},
		{"日期格式不对", nil, map[string]any{"doc_date": "2025/03"}, []string{"doc_date"}, "日期不是合法的日期"},
		{"闰年的 2 月 29 日", nil, map[string]any{"doc_date": "2024-02-29"}, nil, ""},
		{"年月", nil, map[string]any{"doc_date": "2025-03"}, nil, ""},
		{"不在选项里", nil, map[string]any{"secret": "绝密"}, []string{"secret"}, "密级只能从选项里选（公开、内部、秘密）"},
		{"不是字符串", nil, map[string]any{"author": 5}, []string{"author"}, "责任者要是字符串"},
		{"设置里没有", nil, map[string]any{"nope": "x"}, []string{"nope"}, "项目设置里没有著录项“nope”"},
		{"设置里没有的可以清空", nil, map[string]any{"nope": nil}, nil, ""},
		{"空串清空", nil, map[string]any{"doc_no": " "}, nil, ""},
		{"一次列全：题名、设置里的顺序、未知的在后", str("a\tb"), map[string]any{"nope": "x", "secret": "x", "doc_no": "123456"},
			[]string{"title", "doc_no", "secret", "nope"}, "题名不能有控制字符"},
	}
	for _, tc := range cases {
		_, _, issues := s.applyEdits("旧题名", map[string]any{"doc_no": "123"}, edits{Title: tc.title, Fields: tc.fields})
		var keys []string
		for _, is := range issues {
			keys = append(keys, is.Key)
		}
		if !slices.Equal(keys, tc.keys) || (len(issues) > 0 && !strings.Contains(issues[0].Message, tc.msg)) {
			t.Errorf("%s：%+v", tc.name, issues)
		}
	}
}

func TestApplyEditsMerges(t *testing.T) {
	s := testFieldSettings()
	title := " 新题名 "
	stored := map[string]any{"doc_no": "123", "remark": "旧备注", "gone": "设置里已经没有"}
	gotTitle, merged, issues := s.applyEdits("旧题名", stored, edits{Title: &title, Fields: map[string]any{
		"doc_no": nil, "doc_date": " 2025-03 ", "gone": "设置里已经没有"}})
	want := map[string]any{"doc_date": "2025-03", "remark": "旧备注", "gone": "设置里已经没有"}
	if len(issues) != 0 || gotTitle != "新题名" || !sameFields(merged, want) || stored["doc_no"] != "123" {
		t.Fatalf("合并：%q %v %+v（原 map %v）", gotTitle, merged, issues, stored)
	}
}
