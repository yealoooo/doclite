package editsvc

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
)

// 能力查询：能找印章、修图模型能用；服务端说用不了时带它的原因；旧服务端（404）都不能；没配置服务器、没登录时不发请求。
func TestCapabilities(t *testing.T) {
	var caps func(w http.ResponseWriter) // nil：都能用
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Client-Type") != "desktop" || !strings.Contains(r.Header.Get("Cookie"), "doclite_session=") ||
			r.URL.Path != "/api/imaging/capabilities" {
			t.Errorf("%s %s：没带客户端头、会话，或问错了接口", r.Method, r.URL.Path)
		}
		calls.Add(1)
		if caps != nil {
			caps(w)
			return
		}
		writeJSON(w, 200, map[string]any{"edit_models": map[string]any{"available": true},
			"detectors": []any{map[string]any{"name": "seals", "available": true}}})
	}))
	defer srv.Close()
	jar := proxy.OpenJar("", srv.URL)
	jar.Apply(srv.URL, []string{"doclite_session=abc; Path=/"}, time.Now())
	s := &Service{api: serverapi.New(proxy.New("0.9.0", jar, slog.New(slog.DiscardHandler)))}
	reason := func(a Availability) string {
		if a.Available {
			return ""
		}
		return *a.Reason
	}
	check := func(name, models, seals string) {
		t.Helper()
		if m, sl := reason(s.Models(t.Context())), reason(s.Seals(t.Context())); m != models || sl != seals {
			t.Errorf("%s：模型 %q、印章 %q，要 %q、%q", name, m, sl, models, seals)
		}
	}
	check("都能用", "", "")
	caps = func(w http.ResponseWriter) {
		writeJSON(w, 200, map[string]any{"edit_models": map[string]any{"available": false, "reason": "推理库加载失败"}, "detectors": []any{}})
	}
	check("服务端说用不了", "服务器的修图模型用不了：推理库加载失败", "服务器没有找印章的功能")
	caps = func(w http.ResponseWriter) { writeJSON(w, 404, map[string]any{"code": "not_found"}) }
	check("旧服务端", "服务器的版本太旧，不能用服务器的修图模型", "服务器的版本太旧，不能找印章")

	n := calls.Load()
	jar.Apply(srv.URL, []string{"doclite_session=; Max-Age=0; Path=/"}, time.Now())
	check("没登录", "没有登录（或登录已过期），不能用服务器的修图模型", "没有登录（或登录已过期），不能找印章")
	jar.Reset("")
	check("没配置服务器", "还没有配置服务器，不能用服务器的修图模型", "还没有配置服务器，不能找印章")
	if calls.Load() != n {
		t.Fatal("没登录、没配置服务器时不该发请求")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
