package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"doclite/server/internal/auth"
	"doclite/server/internal/config"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/semver"
)

// routeRules 是每个接口的访问规则（硬性规则 10）："方法 路径 规则"，规则是 `public`（不用登录）、`login`（登录即可）
// 或 `菜单1|菜单2`（有其中一个即可），后面带 ` +project` 的还要能进资源所在的项目（不存在 404、进不了 403）。
// 内置角色各有哪些菜单是迁移里的数据，由 API 测试 TestBuiltinRoleMenus 管；admin 有全部菜单。
// 加接口、改权限时同步改这里。
const routeRules = `
	GET    /api/archive-categories/{id}/items                catalog +project
	POST   /api/archive-categories/{id}/items:from-folders   catalog +project
	GET    /api/archive-items/{id}                           catalog +project
	PATCH  /api/archive-items/{id}                           catalog +project
	DELETE /api/archive-items/{id}                           catalog +project
	POST   /api/archive-items/{id}/lock                      catalog +project
	POST   /api/archive-items/{id}/reseal                    catalog +project
	GET    /api/archive-items/{id}/reseal-preview            catalog +project
	POST   /api/archive-items/{id}/unlock                    catalog +project
	POST   /api/archive-items/{id}/unseal                    catalog +project
	POST   /api/auth/login                                   public
	POST   /api/auth/logout                                  public
	GET    /api/export-tasks/{id}                            export +project
	POST   /api/export-tasks/{id}/cancel                     export +project
	GET    /api/export-tasks/{id}/changes                    export +project
	GET    /api/export-tasks/{id}/download                   export +project
	GET    /api/export-tasks/{id}/files                      export +project
	POST   /api/files/batch                                  login
	GET    /api/files/{fid}/catalog                          login +project
	POST   /api/files/{fid}/edit                             image|files|scan|review +project
	POST   /api/files/{fid}/edit-ops                         image|files|scan|review +project
	POST   /api/files/{fid}/preview-ops                      image|files|scan|review +project
	POST   /api/folders/{id}/files:from-ops                  scan|files +project
	GET    /api/files/{fid}/logs                             files +project
	POST   /api/files/{fid}/reopen                           review|review_assign +project
	POST   /api/files/{fid}/rescan                           scan|files +project
	POST   /api/files/{fid}/restore                          image|files|scan|review +project
	POST   /api/files/{fid}/review                           review +project
	GET    /api/files/{fid}/reviews                          review|review_assign +project
	GET    /api/files/{fid}/snapshots                        login
	PATCH  /api/folder-files/{id}                            files +project
	DELETE /api/folder-files/{id}                            files +project
	POST   /api/folder-files/{id}/copy                       files +project
	POST   /api/folder-files:delete                          files
	POST   /api/folder-files:move                            files
	POST   /api/folders                                      scan|files
	GET    /api/folders/{id}                                 scan|files +project
	PATCH  /api/folders/{id}                                 files +project
	DELETE /api/folders/{id}                                 files +project
	GET    /api/folders/{id}/children                        scan|files +project
	POST   /api/folders/{id}/files                           scan|files +project
	POST   /api/folders/{id}/files:check                     scan|files +project
	PUT    /api/folders/{id}/image-flow                      image.flows +project
	GET    /api/folders/{id}/image-flow-runs                 image +project
	PUT    /api/folders/{id}/order                           files +project
	GET    /api/folders/{id}/search                          scan|files +project
	GET    /api/health                                       public
	GET    /api/image-flows                                  login
	POST   /api/image-flows                                  image.flows
	PUT    /api/image-flows/order                            image.flows
	PATCH  /api/image-flows/{id}                             image.flows
	DELETE /api/image-flows/{id}                             image.flows
	GET    /api/imaging/capabilities                         image|files|scan|review|export
	POST   /api/imaging/detect                               image|files|scan|review
	POST   /api/imaging/preview                              image|files|scan|review
	POST   /api/imaging/process                              image|files|scan|review
	GET    /api/me                                           login
	GET    /api/me/menus                                     login
	GET    /api/me/reviews                                   review
	GET    /api/projects                                     login
	GET    /api/projects/{pid}/access                        system.projects
	PUT    /api/projects/{pid}/access                        system.projects
	GET    /api/projects/{pid}/archive-categories            catalog +project
	POST   /api/projects/{pid}/archive-categories            catalog +project
	PATCH  /api/projects/{pid}/archive-categories/{id}       catalog +project
	DELETE /api/projects/{pid}/archive-categories/{id}       catalog +project
	POST   /api/projects/{pid}/archive-items:lock            catalog +project
	GET    /api/projects/{pid}/archive-items:modifying       catalog +project
	POST   /api/projects/{pid}/archive-items:renumber        catalog +project
	POST   /api/projects/{pid}/catalog-placements            login +project
	GET    /api/projects/{pid}/catalog-settings              login +project
	GET    /api/projects/{pid}/catalog-summary               dashboard +project
	GET    /api/projects/{pid}/export-tasks                  export +project
	POST   /api/projects/{pid}/export-tasks                  export +project
	POST   /api/projects/{pid}/export-tasks:precheck         export +project
	GET    /api/projects/{pid}/folder-image-flows            image +project
	GET    /api/projects/{pid}/rescans                       scan|files +project
	GET    /api/projects/{pid}/review-assignments            review_assign +project
	POST   /api/projects/{pid}/review-assignments            review_assign +project
	POST   /api/projects/{pid}/review-assignments:reassign   review_assign +project
	GET    /api/projects/{pid}/review-settings               login +project
	GET    /api/projects/{pid}/review-summary                review_assign +project
	GET    /api/projects/{pid}/reviewers                     review_assign +project
	POST   /api/projects/{pid}/reviews:approve               review +project
	GET    /api/projects/{pid}/stream                        login +project
	POST   /api/review-assignments/{id}/reassign             review_assign +project
	GET    /api/system/audit-logs                            system.audit
	GET    /api/system/audit-logs/filter-options             system.audit
	GET    /api/system/license                               system.license
	PUT    /api/system/license                               system.license
	GET    /api/system/menus                                 system.roles
	GET    /api/system/projects                              system.projects
	POST   /api/system/projects                              system.projects
	GET    /api/system/projects/access-candidates            system.projects
	GET    /api/system/projects/{id}                         system.projects
	PATCH  /api/system/projects/{id}                         system.projects
	DELETE /api/system/projects/{id}                         system.projects
	GET    /api/system/roles                                 system.roles|system.users
	POST   /api/system/roles                                 system.roles
	GET    /api/system/roles/{id}                            system.roles
	PATCH  /api/system/roles/{id}                            system.roles
	DELETE /api/system/roles/{id}                            system.roles
	PUT    /api/system/roles/{id}/menus                      system.roles
	GET    /api/system/storage-profiles                      system.storage
	POST   /api/system/storage-profiles                      system.storage
	POST   /api/system/storage-profiles/test                 system.storage
	GET    /api/system/storage-profiles/{id}                 system.storage
	PATCH  /api/system/storage-profiles/{id}                 system.storage
	DELETE /api/system/storage-profiles/{id}                 system.storage
	GET    /api/system/storage-profiles/{id}/migrate         system.storage
	POST   /api/system/storage-profiles/{id}/migrate         system.storage
	POST   /api/system/storage-profiles/{id}/migrate/cancel  system.storage
	POST   /api/system/storage-profiles/{id}/set-default     system.storage
	POST   /api/system/storage-profiles/{id}/test            system.storage
	GET    /api/system/users                                 system.users
	POST   /api/system/users                                 system.users
	GET    /api/system/users/{id}                            system.users
	PATCH  /api/system/users/{id}                            system.users
	POST   /api/system/users/{id}/disable                    system.users
	POST   /api/system/users/{id}/enable                     system.users
	POST   /api/system/users/{id}/reset-password             system.users
	PUT    /api/system/users/{id}/roles                      system.users
`

// newTestApp 组装一个不连库的 App：只看路由、用不到数据库的请求（客户端版本、未知路径、健康检查）。
func newTestApp(t *testing.T, opts Options) *App {
	t.Helper()
	mk, err := config.ParseMasterKey("AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=")
	if err != nil {
		t.Fatal(err)
	}
	opts.MasterKey = mk
	opts.Upload = file.Options{TmpDir: t.TempDir(), MaxUploadBytes: config.DefaultMaxUploadBytes, MaxImagePixels: config.DefaultMaxImagePixels}
	opts.Password = auth.PasswordParams{Memory: 64, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}
	a, err := New(nil, opts, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestRootRouting：客户端版本检查在最外层（先于鉴权）；/api 以外、/api 下没有的路径都是 JSON 404。
func TestRootRouting(t *testing.T) {
	minV, _ := semver.Parse("1.2.0")
	a := newTestApp(t, Options{ClientVersions: config.ClientVersions{MinVersion: &minV}})
	for _, c := range []struct {
		method, path, version string
		status                int
		code                  string
	}{
		{"GET", "/api/health", "0.1.0", 200, ""},
		{"GET", "/api/me", "1.1.0", 426, "client_upgrade_required"},
		{"POST", "/api/auth/login", "1.1.0", 426, "client_upgrade_required"},
		{"GET", "/api", "", 404, "not_found"},
		{"GET", "/api/nope", "", 404, "not_found"},
		{"POST", "/api/health", "", 405, "method_not_allowed"},
		{"GET", "/", "0.1.0", 404, "not_found"},
		{"GET", "/index.html", "", 404, "not_found"},
		{"POST", "/login", "", 404, "not_found"},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.version != "" {
			r.Header.Set("X-Client-Version", c.version)
		}
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, r)
		var body struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.status || body.Code != c.code {
			t.Errorf("%s %s：%d %s，期望 %d %s", c.method, c.path, rec.Code, body.Code, c.status, c.code)
		}
	}
}

func TestRouteRules(t *testing.T) {
	// 只注册路由、不处理请求，用不到数据库。
	a := newTestApp(t, Options{})
	want := map[string]string{}
	for _, line := range strings.Split(routeRules, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) < 3 {
			t.Fatalf("对照表的行写错了：%q", line)
		}
		want[f[0]+" "+f[1]] = strings.Join(f[2:], " ")
	}
	got := map[string]string{}
	for pattern, rule := range a.api.Rules() {
		got[pattern] = rule.String()
	}
	var diff []string
	for p, g := range got {
		if w, ok := want[p]; !ok {
			diff = append(diff, "对照表里没有："+p+"（实际 "+g+"）")
		} else if w != g {
			diff = append(diff, p+"：对照表 "+w+"，实际 "+g)
		}
	}
	for p := range want {
		if _, ok := got[p]; !ok {
			diff = append(diff, "没有注册："+p)
		}
	}
	sort.Strings(diff)
	for _, d := range diff {
		t.Error(d)
	}
}
