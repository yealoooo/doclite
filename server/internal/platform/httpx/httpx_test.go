package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var pass = Access{Middleware: func(h http.Handler) http.Handler { return h }}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Code string }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("错误体不是 JSON：%q", rec.Body.String())
	}
	return body.Code
}

func TestRouterFallback(t *testing.T) {
	rt := NewRouter()
	rt.Handle("GET /api/health", pass, func(w http.ResponseWriter, _ *http.Request) error {
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	})
	for _, c := range []struct {
		method, path string
		status       int
		code         string
	}{
		{"GET", "/api/health", 200, ""},
		{"GET", "/api/nope", 404, CodeNotFound},
		{"POST", "/api/health", 405, CodeMethodNotAllowed},
	} {
		rec := httptest.NewRecorder()
		rt.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.status {
			t.Errorf("%s %s：%d，期望 %d", c.method, c.path, rec.Code, c.status)
			continue
		}
		if c.code != "" {
			if got := errorCode(t, rec); got != c.code || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
				t.Errorf("%s %s：%s %q，期望 JSON 的 %s", c.method, c.path, got, rec.Header().Get("Content-Type"), c.code)
			}
		}
	}
}

func TestRouterRules(t *testing.T) {
	rt := NewRouter()
	var order []string
	mark := func(name string) Middleware {
		return func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { order = append(order, name); h.ServeHTTP(w, r) })
		}
	}
	a := Access{Middleware: mark("access"), Rule: Rule{Menus: []string{"files", "scan"}, Project: true}}
	rt.Handle("POST /api/x", a.WrappedBy(mark("outer")), func(http.ResponseWriter, *http.Request) error { return nil })
	rt.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/x", nil))
	if strings.Join(order, ",") != "outer,access" {
		t.Errorf("中间件的顺序：%v", order)
	}
	if got := rt.Rules()["POST /api/x"].String(); got != "files|scan +project" {
		t.Errorf("记下的规则：%s", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("没给访问控制应 panic")
		}
	}()
	rt.Handle("GET /api/y", Access{}, func(http.ResponseWriter, *http.Request) error { return nil })
}

func TestReadJSON(t *testing.T) {
	for _, c := range []struct {
		name, contentType, body string
		status                  int
	}{
		{"合法", "application/json; charset=utf-8", `{"a":1}`, 0},
		{"Content-Type 不对", "text/plain", `{"a":1}`, 400},
		{"没有 Content-Type", "", `{"a":1}`, 400},
		{"空", "application/json", "  ", 400},
		{"不是 JSON", "application/json", "{", 400},
		{"类型不对", "application/json", `{"a":"x"}`, 400},
		{"太大", "application/json", strings.Repeat(" ", maxJSONBody+1), 413},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(c.body))
		if c.contentType != "" {
			r.Header.Set("Content-Type", c.contentType)
		}
		var dst struct{ A int }
		err := ReadJSON(r, &dst)
		if c.status == 0 {
			if err != nil || dst.A != 1 {
				t.Errorf("%s：%v %+v", c.name, err, dst)
			}
			continue
		}
		he, ok := AsError(err)
		if !ok || he.Status != c.status {
			t.Errorf("%s：%v，期望 %d", c.name, err, c.status)
		}
	}
}
