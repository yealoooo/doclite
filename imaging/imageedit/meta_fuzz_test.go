package imageedit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"doclite/imaging/imagehdr"
)

// FuzzReadMeta：任意字节都不能让读 ICC、EXIF panic。种子是 JPEG、TIFF 样本；`go test -fuzz FuzzReadMeta ./imageedit/`
// 跑随机输入，平时只跑种子。
func FuzzReadMeta(f *testing.F) {
	for _, pat := range []string{"../testdata/samples/*.jpg", "../testdata/samples/*.tif"} {
		files, _ := filepath.Glob(pat)
		for _, p := range files {
			b, err := os.ReadFile(p)
			if err != nil {
				f.Fatal(err)
			}
			f.Add(b, b[0] == 0xFF)
		}
	}
	f.Fuzz(func(t *testing.T, b []byte, jpeg bool) {
		format := imagehdr.TIFF
		if jpeg {
			format = imagehdr.JPEG
		}
		readMeta(bytes.NewReader(b), int64(len(b)), format)
	})
}
