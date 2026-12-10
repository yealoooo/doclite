package layoutdetect

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"doclite/client/internal/proxy"
)

// fakeServer 是假的服务端能力查询：回答由测试定，记下被问了几次。
type fakeServer struct {
	caps      func(w http.ResponseWriter) // nil：能找印章、修图模型能用
	capsCalls atomic.Int32
	t         *testing.T
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Client-Type") != "desktop" || !strings.Contains(r.Header.Get("Cookie"), "doclite_session=") {
		f.t.Errorf("%s %s：没带客户端头或会话", r.Method, r.URL.Path)
	}
	if r.Method+" "+r.URL.Path != "GET /api/imaging/capabilities" {
		writeJSON(w, 404, map[string]any{"code": "not_found", "message": "没有这个接口"})
		return
	}
	f.capsCalls.Add(1)
	if f.caps != nil {
		f.caps(w)
		return
	}
	writeJSON(w, 200, map[string]any{"engine": "doclite-client/2", "edit_models": map[string]any{"available": true},
		"detectors": []any{map[string]any{"name": "seals", "available": true, "model": "PP-DocLayoutV3"}}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// setup 起假的服务端，建登录了的会话代理和检测器。
func setup(t *testing.T, f *fakeServer) (*Remote, *proxy.Jar) {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	jar := proxy.OpenJar("", srv.URL)
	jar.Apply(srv.URL, []string{"doclite_session=abc; Path=/"}, time.Now())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(proxy.New("0.9.0", jar, log), log), jar
}

// 能力查询：能找印章、修图模型能用；旧服务端（404）都不能、带原因；服务端说模型用不了时带它的原因。
func TestStatusAndModels(t *testing.T) {
	f := &fakeServer{}
	d, _ := setup(t, f)
	if ok, reason := d.Status(t.Context()); !ok || reason != "" {
		t.Fatalf("印章：%v %q", ok, reason)
	}
	if ok, reason := d.Models(t.Context()); !ok || reason != "" {
		t.Fatalf("修图模型：%v %q", ok, reason)
	}
	f.caps = func(w http.ResponseWriter) {
		writeJSON(w, 200, map[string]any{"edit_models": map[string]any{"available": false, "reason": "推理库加载失败"}, "detectors": []any{}})
	}
	if ok, reason := d.Models(t.Context()); ok || reason != "服务器的修图模型用不了：推理库加载失败" {
		t.Fatalf("模型用不了：%v %q", ok, reason)
	}
	if ok, reason := d.Status(t.Context()); ok || reason != reasonNoFeature {
		t.Fatalf("没有印章：%v %q", ok, reason)
	}
	f.caps = func(w http.ResponseWriter) { writeJSON(w, 404, map[string]any{"code": "not_found"}) }
	if ok, reason := d.Status(t.Context()); ok || reason != reasonOldServer {
		t.Fatalf("旧服务端：%v %q", ok, reason)
	}
	if ok, reason := d.Models(t.Context()); ok || reason != reasonNoModels {
		t.Fatalf("旧服务端的模型：%v %q", ok, reason)
	}
}

// 没配置服务器、没登录：不发请求，给人看的原因。
func TestStatusNoSession(t *testing.T) {
	f := &fakeServer{}
	d, jar := setup(t, f)
	jar.Apply(jar.Server(), []string{"doclite_session=; Max-Age=0; Path=/"}, time.Now())
	if ok, reason := d.Status(t.Context()); ok || reason != reasonNoLogin {
		t.Fatalf("没登录：%v %q", ok, reason)
	}
	jar.Reset("")
	if ok, reason := d.Status(t.Context()); ok || reason != ReasonNoServer {
		t.Fatalf("没配置服务器：%v %q", ok, reason)
	}
	if f.capsCalls.Load() != 0 {
		t.Fatal("没登录、没配置服务器时不该发请求")
	}
}
