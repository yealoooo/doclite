package serverapi

import (
	"bytes"
	"io"
	"mime/multipart"
	"slices"
	"strings"
	"testing"
)

// multipart：字段按序各一次 file_name、content_sha256、cover（可选）、file；Content-Length 和实际字节数一致；
// 文件比说好的短报 ErrFileChanged。
func TestMultipartBody(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	file := bytes.Repeat([]byte("0123456789"), 10000)
	for _, cover := range [][]byte{[]byte("\xFF\xD8cover\xFF\xD9"), nil} {
		b, err := NewBody(`盒 "001"\IMG_1.jpg`, sha, cover, int64(len(file)))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(b.Reader(bytes.NewReader(file)))
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(data)) != b.Length {
			t.Fatalf("Content-Length %d，实际 %d", b.Length, len(data))
		}
		_, params, _ := strings.Cut(b.ContentType, "boundary=")
		mr := multipart.NewReader(bytes.NewReader(data), params)
		var names []string
		values := map[string][]byte{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			v, _ := io.ReadAll(p)
			names = append(names, p.FormName())
			values[p.FormName()] = v
		}
		want := []string{"file_name", "content_sha256", "cover", "file"}
		if cover == nil {
			want = []string{"file_name", "content_sha256", "file"}
		}
		if !slices.Equal(names, want) {
			t.Fatalf("字段顺序 %v，应为 %v", names, want)
		}
		if string(values["file_name"]) != `盒 "001"\IMG_1.jpg` || string(values["content_sha256"]) != sha ||
			!bytes.Equal(values["cover"], cover) || !bytes.Equal(values["file"], file) {
			t.Fatal("字段内容不对")
		}
	}
	b, _ := NewBody("a.jpg", sha, nil, 100)
	if _, err := io.ReadAll(b.Reader(bytes.NewReader(make([]byte, 60)))); err != ErrFileChanged {
		t.Fatalf("文件变短了应该报 ErrFileChanged，实际 %v", err)
	}
}
