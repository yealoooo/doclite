package bridge

import (
	"encoding/json"
	"testing"
)

// 参数里的 id：转小写、核对一次是不是 UUID；不是 UUID、没给、null 时解析照样成功（Valid 为 false）；不是字符串时解析失败
// （同 string 字段，命令报"参数格式不对"）。
func TestIDUnmarshal(t *testing.T) {
	for _, c := range []struct {
		in           string
		want         string
		valid, empty bool
	}{
		{`{"id":"0190A5B2-0000-7000-8000-0000000001A1"}`, "0190a5b2-0000-7000-8000-0000000001a1", true, false},
		{`{"id":"{0190a5b2-0000-7000-8000-0000000001a1}"}`, "{0190a5b2-0000-7000-8000-0000000001a1}", true, false},
		{`{"id":"nope"}`, "nope", false, false},
		{`{"id":""}`, "", false, true},
		{`{"id":null}`, "", false, true},
		{`{}`, "", false, true},
	} {
		var a struct {
			ID ID `json:"id"`
		}
		if err := json.Unmarshal([]byte(c.in), &a); err != nil || a.ID.String() != c.want || a.ID.Valid() != c.valid ||
			a.ID.Empty() != c.empty {
			t.Errorf("%s：%q valid=%v empty=%v %v", c.in, a.ID.String(), a.ID.Valid(), a.ID.Empty(), err)
		}
	}
	var a struct {
		ID ID `json:"id"`
	}
	if err := json.Unmarshal([]byte(`{"id":1}`), &a); err == nil {
		t.Error("不是字符串应解析失败")
	}
}
