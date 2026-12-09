package file

import (
	"strings"
	"testing"
)

// 上传的字段顺序：lead 必填按顺序各一次，content_sha256、cover 可选，file 必填且最后。
func TestFieldOrder(t *testing.T) {
	lead := []TextField{{Name: "expected_version_no"}, {Name: "edit_ops"}}
	tests := []struct {
		name   string
		fields []string
		err    string // 空：合规
	}{
		{"齐全", []string{"expected_version_no", "edit_ops", "content_sha256", "cover", "file"}, ""},
		{"可选的不带", []string{"expected_version_no", "edit_ops", "file"}, ""},
		{"不认识", []string{"expected_version_no", "x"}, "不认识的字段"},
		{"重复", []string{"expected_version_no", "expected_version_no"}, "重复或顺序不对"},
		{"倒序", []string{"expected_version_no", "edit_ops", "cover", "content_sha256"}, "重复或顺序不对"},
		{"跳过必填", []string{"expected_version_no", "file"}, "缺少字段 edit_ops"},
		{"缺必填", []string{"expected_version_no"}, "缺少字段 edit_ops"},
		{"缺原图", []string{"expected_version_no", "edit_ops", "cover"}, "缺少原图"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fo := newFieldOrder(lead)
			var err error
			for _, f := range tc.fields {
				if _, err = fo.Accept(f); err != nil {
					break
				}
			}
			if err == nil {
				err = completeUpload(fo)
			}
			switch {
			case tc.err == "" && err != nil:
				t.Fatalf("应该合规：%v", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Fatalf("应该报「%s」：%v", tc.err, err)
			}
		})
	}
}
