package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"doclite/server/internal/platform/httpx"
)

func TestGateMenus(t *testing.T) {
	g := NewTestGate(NewTestPrincipal(MenuScan))
	var seen *Principal
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = Current(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	for _, c := range []struct {
		name   string
		access httpx.Access
		status int
	}{
		{"不用登录", g.Public(), 204},
		{"登录即可", g.Login(), 204},
		{"有其中一个菜单", g.AnyMenu(MenuFiles, MenuScan), 204},
		{"菜单不够", g.AnyMenu(MenuFiles), 403},
	} {
		seen = nil
		rec := httptest.NewRecorder()
		c.access.Middleware(ok).ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))
		if rec.Code != c.status {
			t.Errorf("%s：%d，期望 %d", c.name, rec.Code, c.status)
		}
		if c.status == 204 && c.name != "不用登录" && (seen == nil || !seen.HasMenu(MenuScan)) {
			t.Errorf("%s：handler 里取不到登录的用户", c.name)
		}
	}
}

func TestSessionCookieFlags(t *testing.T) {
	for _, secure := range []bool{false, true} {
		rec := httptest.NewRecorder()
		setSessionCookie(rec, "tok", 2*time.Hour, secure)
		ck := rec.Result().Cookies()[0]
		if ck.Name != SessionCookie || ck.Value != "tok" || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode ||
			ck.Path != "/" || ck.MaxAge != 7200 || ck.Secure != secure {
			t.Errorf("secure=%v：%+v", secure, ck)
		}
		rec = httptest.NewRecorder()
		clearSessionCookie(rec, secure)
		ck = rec.Result().Cookies()[0]
		if ck.Value != "" || ck.MaxAge >= 0 || ck.Secure != secure || !ck.HttpOnly {
			t.Errorf("删 Cookie secure=%v：%+v", secure, ck)
		}
	}
}
