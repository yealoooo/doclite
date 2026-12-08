package review

import (
	"testing"
)

func TestParseEditForm(t *testing.T) {
	const ops = `{"settings":{"rotate":90},"batch_id":"b1"}`
	for _, c := range []struct {
		name, version, ops string
		ok                 bool
	}{
		{"合法", " 2 ", ops, true},
		{"版本号是 0", "0", ops, false},
		{"版本号不是数字", "x", ops, false},
		{"edit_ops 不是对象", "1", `[1]`, false},
		{"edit_ops 不是 JSON", "1", `{`, false},
		{"没有 settings", "1", `{"engine":"x"}`, false},
		{"settings 不是对象", "1", `{"settings":[1]}`, false},
		{"\\u0000", "1", `{"settings":{"note":"a\u0000"}}`, false},
		{"不成对的高代理项", "1", `{"settings":{"note":"\ud800x"}}`, false},
		{"单独的低代理项", "1", `{"settings":{},"x":"\udc00"}`, false},
		{"成对的代理项可以", "1", `{"settings":{"note":"😀"}}`, true},
		{"转义的反斜杠后面的 u 不算", "1", `{"settings":{"note":"\\u0000"}}`, true},
	} {
		got, err := parseEditForm(map[string]string{"expected_version_no": c.version, "edit_ops": c.ops})
		if (err == nil) != c.ok {
			t.Errorf("%s：%v", c.name, err)
		}
		if c.name == "合法" && (got.ExpectedVersionNo != 2 || got.BatchID != "b1" || string(got.EditOps) != ops) {
			t.Errorf("合法：%+v", got)
		}
	}
}
