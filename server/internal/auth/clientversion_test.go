package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"doclite/server/internal/config"
	"doclite/server/internal/platform/semver"
)

func TestClientVersionCheck(t *testing.T) {
	minV, _ := semver.Parse("1.2.0")
	latest, _ := semver.Parse("1.3.0")
	cv := config.ClientVersions{MinVersion: &minV, LatestVersion: &latest, DownloadURL: "http://srv/dl"}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, c := range []struct {
		name    string
		cv      config.ClientVersions
		path    string
		version string // 空：不带请求头
		status  int
		code    string
	}{
		{"没配置最低版本：不看请求头", config.ClientVersions{}, "/api/me", "abc", 204, ""},
		{"不带请求头（浏览器）", cv, "/api/me", "", 204, ""},
		{"低于最低版本", cv, "/api/me", "1.1.9", 426, "client_upgrade_required"},
		{"预发布版低于正式版", cv, "/api/auth/login", "1.2.0-beta.1", 426, "client_upgrade_required"},
		{"不是 semver", cv, "/api/me", "abc", 400, "invalid_client_version"},
		{"太长", cv, "/api/me", strings.Repeat("1", 65), 400, "invalid_client_version"},
		{"等于最低版本", cv, "/api/me", "1.2.0", 204, ""},
		{"高于最低版本", cv, "/api/me", " 2.0.0 ", 204, ""},
		{"/api 本身也检查", cv, "/api", "0.1.0", 426, "client_upgrade_required"},
		{"health 不检查", cv, "/api/health", "0.1.0", 204, ""},
		{"shell 不检查", cv, "/api/shell/latest", "0.1.0", 204, ""},
		{"/api 以外不检查", cv, "/", "0.1.0", 204, ""},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		if c.version != "" {
			r.Header.Set("X-Client-Version", c.version)
		}
		rec := httptest.NewRecorder()
		ClientVersionCheck(c.cv)(next).ServeHTTP(rec, r)
		var body struct {
			Code    string
			Message string
			Details *upgradeDetails
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.status || body.Code != c.code {
			t.Errorf("%s：%d %s，期望 %d %s", c.name, rec.Code, body.Code, c.status, c.code)
		}
		if c.name == "太长" && strings.Contains(body.Message, c.version) {
			t.Errorf("太长的版本号不应原样写进错误信息：%s", body.Message)
		}
		if c.version == "1.1.9" {
			d := body.Details
			if d == nil || d.ClientVersion != "1.1.9" || d.MinVersion != "1.2.0" || d.LatestVersion == nil ||
				*d.LatestVersion != "1.3.0" || d.DownloadURL == nil || *d.DownloadURL != "http://srv/dl" {
				t.Errorf("426 的 details：%+v", d)
			}
		}
	}
}
