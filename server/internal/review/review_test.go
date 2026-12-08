package review

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckInput(t *testing.T) {
	settings := &Settings{RejectReasons: []string{"模糊", "倾斜", "other"}}
	text := func(s string) *string { return &s }
	for _, c := range []struct {
		name        string
		in          ReviewInput
		ok          bool
		wantReasons []string
		wantComment string
	}{
		{"通过", ReviewInput{Result: "approved"}, true, []string{}, ""},
		{"result 不对", ReviewInput{Result: "maybe"}, false, nil, ""},
		{"通过不能带原因", ReviewInput{Result: "approved", RejectReasons: []string{"模糊"}}, false, nil, ""},
		{"不在项目列表里", ReviewInput{Result: "rejected", RejectReasons: []string{"blur"}}, false, nil, ""},
		{"区分大小写", ReviewInput{Result: "rejected", RejectReasons: []string{"Other"}, Comment: text("x")}, false, nil, ""},
		{"驳回没有原因", ReviewInput{Result: "rejected"}, false, nil, ""},
		{"驳回原因是空列表", ReviewInput{Result: "rejected", RejectReasons: []string{}}, false, nil, ""},
		{"选了其他要写说明", ReviewInput{Result: "rejected", RejectReasons: []string{"other"}}, false, nil, ""},
		{"个数（重复的也算）超过列表长度",
			ReviewInput{Result: "rejected", RejectReasons: []string{"模糊", "模糊", "other", "other"}, Comment: text("x")}, false, nil, ""},
		{"说明太长", ReviewInput{Result: "approved", Comment: text(strings.Repeat("长", MaxCommentChars+1))}, false, nil, ""},
		{"说明有控制字符", ReviewInput{Result: "approved", Comment: text("a\x07b")}, false, nil, ""},
		{"去重、说明去掉首尾空白", ReviewInput{Result: "rejected", RejectReasons: []string{"other", "模糊", "other"},
			Comment: text("  第二行\n有折痕 ")}, true, []string{"other", "模糊"}, "第二行\n有折痕"},
	} {
		reasons, comment, err := checkInput(&c.in, settings)
		if !c.ok {
			if err == nil {
				t.Errorf("%s：应 400", c.name)
			}
			continue
		}
		got := ""
		if comment != nil {
			got = *comment
		}
		if err != nil || !slices.Equal(reasons, c.wantReasons) || got != c.wantComment {
			t.Errorf("%s：%v %q %v", c.name, reasons, got, err)
		}
	}
}
