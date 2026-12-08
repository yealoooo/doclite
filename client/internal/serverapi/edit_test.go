package serverapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 修图上传：multipart 的字段按序各一次（expected_version_no、edit_ops、content_sha256、cover、file），
// server 不收封面时去掉封面重传，409 conflict 原样交回、不重试。
func TestEditUpload(t *testing.T) {
	var orders []string
	reply := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files/f1/edit" || r.Method != http.MethodPost {
			reply(w, 404, `{"code":"not_found","message":"x"}`)
			return
		}
		mr, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		var names []string
		values := map[string]string{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Error(err)
				return
			}
			b, _ := io.ReadAll(p)
			names = append(names, p.FormName())
			values[p.FormName()] = string(b)
			if p.FormName() == "file" && p.FileName() != "v.jpg" {
				t.Errorf("file 的文件名是 %q", p.FileName())
			}
		}
		orders = append(orders, strings.Join(names, ","))
		switch {
		case values["expected_version_no"] != "3" || values["edit_ops"] != `{"engine":"e","settings":{"rotate":90}}` ||
			values["content_sha256"] != "abc" || values["file"] != "IMAGE":
			t.Errorf("字段的值不对：%v", values)
		case values["cover"] == "BADCOVER":
			reply(w, 400, `{"code":"invalid_cover","message":"封面不对"}`)
		case r.Header.Get("X-Version") == "conflict":
			reply(w, 409, `{"code":"conflict","message":"这一页已经有新版本（v4），请重新打开再修","details":{"version_no":4}}`)
		default:
			reply(w, 201, `{"file_id":"f1","version_no":4}`)
		}
	}))
	defer srv.Close()
	c := New(fakeSession{server: srv.URL})
	in := EditInput{ExpectedVersionNo: 3, EditOps: []byte(`{"engine":"e","settings":{"rotate":90}}`), SHA256: "abc",
		Cover: []byte("BADCOVER"), FileName: "v.jpg", Data: []byte("IMAGE")}
	var last int64
	out, err := c.Edit(context.Background(), srv.URL, "f1", in, func(sent, size int64) { last = sent })
	if err != nil {
		t.Fatal(err)
	}
	if out.Error != nil || string(out.Result) != `{"file_id":"f1","version_no":4}` || out.Attempts != 2 ||
		out.CoverRejected == nil || last != 5 {
		t.Fatalf("结果不对：%+v（error %+v）", out, out.Error)
	}
	if len(orders) != 2 || orders[0] != "expected_version_no,edit_ops,content_sha256,cover,file" ||
		orders[1] != "expected_version_no,edit_ops,content_sha256,file" {
		t.Fatalf("字段顺序：%v", orders)
	}

	// 409 原样交回，只发一次。
	orders = nil
	in.Cover = nil
	c.http.Transport = headerTransport{base: c.http.Transport, key: "X-Version", value: "conflict"}
	out, err = c.Edit(context.Background(), srv.URL, "f1", in, func(int64, int64) {})
	if err != nil {
		t.Fatal(err)
	}
	if out.Result != nil || out.Error == nil || out.Error.Status != 409 || out.Error.Code != "conflict" ||
		string(out.Error.Details) != `{"version_no":4}` || len(orders) != 1 {
		t.Fatalf("409 应原样交回：%+v %+v", out, out.Error)
	}
}

// headerTransport 给每个请求加一个头（测试里让 server 回 409）。
type headerTransport struct {
	base       http.RoundTripper
	key, value string
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(h.key, h.value)
	return h.base.RoundTrip(r)
}

// fakeSession 是测试用的会话：服务器固定，有会话，不加 Cookie。
type fakeSession struct{ server string }

func (f fakeSession) Server() string                       { return f.server }
func (f fakeSession) HasSession() bool                     { return true }
func (f fakeSession) Attach(*http.Request) (string, error) { return f.server, nil }
func (f fakeSession) Absorb(string, *http.Response)        {}
