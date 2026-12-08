package imagehdr

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// FuzzParse：任意字节都不能让读文件头 panic（服务端每次上传都调用它，没有 recover）。
// 种子是 testdata/encoding 的夹具；`go test -fuzz FuzzParse ./imagehdr/` 跑随机输入，平时只跑种子。
func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob("testdata/encoding/*")
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r := bytes.NewReader(b)
		n := int64(len(b))
		_, _ = Parse(r, n, 1<<26)
		_, _ = ParseUpload(r, n, 1<<26)
		_, _ = ReadCoding(r, n)
	})
}
