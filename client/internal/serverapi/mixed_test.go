package serverapi

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"testing"
)

// 本机图片随请求传（字段按序、图在最后，Content-Length 是准的），响应的两段分开给；本机文件打不开时不发、是 ErrLocalFile；
// 只有一段的响应是格式不对。
func TestPostFileMixed(t *testing.T) {
	parts := 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mr, err := r.MultipartReader()
		if err != nil || r.ContentLength <= 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var names []string
		var image []byte
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			b, _ := io.ReadAll(p)
			names = append(names, p.FormName())
			if p.FormName() == "image" {
				image = b
			}
		}
		mw := multipart.NewWriter(w)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
		pw, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json"}})
		_, _ = io.WriteString(pw, `{"fields":"`+names[0]+","+names[1]+`"}`)
		if parts == 2 {
			pw, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"image/jpeg"}})
			_, _ = pw.Write(image)
		}
		_ = mw.Close()
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, []byte("IMAGE"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(fakeSession{server: srv.URL})
	ctx := context.Background()
	head, data, err := c.PostFileMixed(ctx, srv.URL, "/api/imaging/process", [][2]string{{"ops", "[]"}}, path)
	if err != nil || string(head) != `{"fields":"ops,image"}` || string(data) != "IMAGE" {
		t.Fatalf("head=%s data=%q err=%v", head, data, err)
	}
	if _, _, err := c.PostFileMixed(ctx, srv.URL, "/x", nil, filepath.Join(t.TempDir(), "没有.jpg")); !errors.Is(err, ErrLocalFile) {
		t.Fatalf("文件打不开应 ErrLocalFile：%v", err)
	}
	parts = 1
	if _, _, err := c.PostFileMixed(ctx, srv.URL, "/api/imaging/process", [][2]string{{"ops", "[]"}}, path); err == nil {
		t.Fatal("只有一段的响应应当出错")
	}
}
