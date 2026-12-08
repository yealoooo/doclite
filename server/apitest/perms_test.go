package apitest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestAccessControl 是访问控制中间件本身（各接口要哪个菜单由单元测试 app.TestRouteRules 对照）：没登录 401、
// 菜单不够 403、admin 有全部菜单、菜单检查在参数解析之前；项目授权：先查菜单再查项目，项目不存在 404，进不了 403（路径给项目 id、给资源 id
// 的都一样），授权后放行。
func TestAccessControl(t *testing.T) {
	t.Parallel()
	env := NewEnv(t)
	env.Anon().Get("/api/me").ExpectError(http.StatusUnauthorized, "unauthorized")
	env.Anon().Get("/api/health").Expect(http.StatusOK)
	env.As("scanner").Get("/api/system/users").ExpectError(http.StatusForbidden, "forbidden")
	env.Admin().Get("/api/system/users").Expect(http.StatusOK)
	// 先查菜单再解析参数：路径参数不是 UUID，没菜单 403，有菜单 400。
	env.As("scanner").Get("/api/system/users/not-a-uuid").ExpectError(http.StatusForbidden, "forbidden")
	env.Admin().Get("/api/system/users/not-a-uuid").ExpectError(http.StatusBadRequest, "invalid_input")

	d := env.CreateProject("PA")
	cat := env.As("cataloger")
	categories := "/api/projects/" + d.ID.String() + "/archive-categories"
	items := "/api/archive-categories/" + d.CategoryRootID.String() + "/items"
	env.As("scanner").Get("/api/projects/"+uuid.NewString()+"/archive-categories").ExpectError(http.StatusForbidden, "forbidden")
	cat.Get("/api/projects/"+uuid.NewString()+"/archive-categories").ExpectError(http.StatusNotFound, "not_found")
	cat.Get("/api/archive-categories/"+uuid.NewString()+"/items").ExpectError(http.StatusNotFound, "not_found")
	cat.Get(categories).ExpectError(http.StatusForbidden, "forbidden")
	cat.Get(items).ExpectError(http.StatusForbidden, "forbidden")
	env.GrantProject(d.ID, env.PersonaID("cataloger"))
	cat.Get(categories).Expect(http.StatusOK)
	cat.Get(items).Expect(http.StatusOK)
	env.Admin().Get(categories).Expect(http.StatusOK)
}

// TestBuiltinRoleMenus：内置角色的菜单（requirements 第 4 节的表），多个角色取并集。
func TestBuiltinRoleMenus(t *testing.T) {
	t.Parallel()
	env := NewEnv(t)
	want := map[string]string{
		"manager":   "dashboard,files,scan,image,review,review_assign,catalog,export",
		"scanner":   "files,scan,image",
		"reviewer":  "files,image,review",
		"cataloger": "files,image,catalog",
		"none":      "",
	}
	for name, menus := range want {
		var got []myMenu
		env.As(name).Get("/api/me/menus").Expect(200).JSON(&got)
		var codes []string
		for _, m := range got {
			codes = append(codes, m.MenuCode)
		}
		if strings.Join(codes, ",") != menus {
			t.Errorf("%s 的菜单：%v，期望 %s", name, codes, menus)
		}
	}
	// 多个角色取并集，按 sort_no 排序，没有分组本身；system.* 带 parent_code。
	env.CreateUser("multi", "reviewer", "cataloger")
	env.CreateRole("ua", "system.users")
	env.CreateUser("multi2", "scanner", "ua")
	var got []myMenu
	env.Login("multi", DefaultPassword).Get("/api/me/menus").Expect(200).JSON(&got)
	if len(got) != 4 || got[0].MenuCode != "files" || got[1].MenuCode != "image" || got[2].MenuCode != "review" || got[3].MenuCode != "catalog" {
		t.Fatalf("并集：%+v", got)
	}
	env.Login("multi2", DefaultPassword).Get("/api/me/menus").Expect(200).JSON(&got)
	if len(got) != 4 || got[3].MenuCode != "system.users" || got[3].ParentCode == nil || *got[3].ParentCode != "system" ||
		got[3].RoutePath == nil || *got[3].RoutePath != "/system/users" || got[3].MenuName != "用户" {
		t.Fatalf("system.users：%+v", got)
	}
}
