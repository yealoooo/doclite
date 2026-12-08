package bridge

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// ID 是命令参数里的 UUID（文件、快照、项目、文件夹的 id）：解 JSON 时转成小写、核对一次是不是 UUID。不是 UUID 时解析照样
// 成功（[ID.Valid] 为 false）：报哪句错由命令定，和别的参数的核对顺序不变。写法照页面给的（只转小写，不改成规范写法）。
type ID struct {
	s     string
	valid bool
}

// UnmarshalJSON 接受 JSON 字符串；null 时不变（同 string 字段）。
func (id *ID) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*id = ParseID(s)
	return nil
}

// ParseID 把 s 转成小写的 ID。
func ParseID(s string) ID {
	s = strings.ToLower(s)
	_, err := uuid.Parse(s)
	return ID{s: s, valid: err == nil}
}

// String 是小写的 id（没给时为空）。
func (id ID) String() string { return id.s }

// Valid：是 UUID。
func (id ID) Valid() bool { return id.valid }

// Empty：没给（或给的是空串）。
func (id ID) Empty() bool { return id.s == "" }
