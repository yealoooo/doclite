package serverapi

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 图片发完以后在等响应，不算卡住：server 收完请求体后过了好几个 stallTimeout 才回，上传照样成功。
// （请求体里图片那段读够字节数就不再读它，看门狗要看整个请求体读完。）
func TestPostMultipartWaitingForResponseIsNotStalled(t *testing.T) {
	oldTimeout, oldTick := stallTimeout, stallTick
	stallTimeout, stallTick = 20*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { stallTimeout, stallTick = oldTimeout, oldTick })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		time.Sleep(10 * stallTimeout) // 模拟 server 收完以后处理得久
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	data := []byte("IMAGE")
	b, err := NewBody("a.jpg", "", nil, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := New(fakeSession{server: srv.URL}).PostMultipart(context.Background(), Multipart{Expect: srv.URL,
		Path: "/api/folders/x/files", Content: bytes.NewReader(data), Assemble: b.Reader, Length: b.Length,
		ContentType: b.ContentType})
	if err != nil || string(out) != `{"ok":true}` {
		t.Fatalf("out=%s err=%v", out, err)
	}
}

// fakeSession 是测试用的会话：服务器固定，有会话，不加 Cookie。
type fakeSession struct{ server string }

func (f fakeSession) Server() string                       { return f.server }
func (f fakeSession) HasSession() bool                     { return true }
func (f fakeSession) Attach(*http.Request) (string, error) { return f.server, nil }
func (f fakeSession) Absorb(string, *http.Response)        {}
