package apitest

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// RoleID 按 role_code 查角色 id。
func (e *Env) RoleID(code string) uuid.UUID {
	e.t.Helper()
	return QueryValue[uuid.UUID](e, "SELECT id FROM roles WHERE role_code = $1", code)
}

// UserID 按登录名查用户 id。
func (e *Env) UserID(username string) uuid.UUID {
	e.t.Helper()
	return QueryValue[uuid.UUID](e, "SELECT id FROM users WHERE lower(username) = lower($1)", username)
}

// CreateRole 用管理员建一个自建角色，返回 id。
func (e *Env) CreateRole(code string, menus ...string) uuid.UUID {
	e.t.Helper()
	if menus == nil {
		menus = []string{}
	}
	return e.Admin().Post("/api/system/roles", map[string]any{
		"role_code": code, "role_name": code, "menu_codes": menus,
	}).Expect(http.StatusCreated).ID()
}

// CreateUser 用管理员建一个用户（密码 DefaultPassword），角色按 role_code 给出，返回 id。
func (e *Env) CreateUser(username string, roleCodes ...string) uuid.UUID {
	e.t.Helper()
	ids := []uuid.UUID{}
	for _, c := range roleCodes {
		ids = append(ids, e.RoleID(c))
	}
	return e.Admin().Post("/api/system/users", map[string]any{
		"username": username, "display_name": username, "password": DefaultPassword, "role_ids": ids,
	}).Expect(http.StatusCreated).ID()
}

// persona 是权限表里的一列：一个专门的用户和他已登录的客户端。
type persona struct {
	userID uuid.UUID
	client *Client
}

var builtinRoles = map[string]bool{"admin": true, "manager": true, "scanner": true, "reviewer": true, "cataloger": true}

// As 返回某类用户的已登录客户端（同一个 Env 里复用）：
//   - 内置角色码（admin、manager、scanner、reviewer、cataloger）：有这一个内置角色的用户；
//   - `none`：没有任何角色的用户；
//   - 其他写法是菜单码，多个用 `+` 连起来（`system.users`、`catalog+review_assign`）：
//     有一个只含这些菜单的自建角色的用户。
func (e *Env) As(name string) *Client {
	e.t.Helper()
	e.mu.Lock()
	p := e.personas[name]
	e.mu.Unlock()
	if p != nil {
		return p.client
	}
	username := personaCode(name)
	var id uuid.UUID
	switch {
	case builtinRoles[name]:
		id = e.CreateUser(username, name)
	case name == "none":
		id = e.CreateUser(username)
	default:
		e.CreateRole(username, strings.Split(name, "+")...)
		id = e.CreateUser(username, username)
	}
	p = &persona{userID: id, client: e.Login(username, DefaultPassword)}
	e.mu.Lock()
	e.personas[name] = p
	e.mu.Unlock()
	return p.client
}

// PersonaID 是 As(name) 那个用户的 id。
func (e *Env) PersonaID(name string) uuid.UUID {
	e.t.Helper()
	e.As(name)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.personas[name].userID
}

// personaCode 把列名变成合法的角色码和登录名（`^[a-z][a-z0-9_]{0,31}$`）。
func personaCode(name string) string {
	code := "p_" + strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, strings.ToLower(name))
	if len(code) > 32 {
		code = "p_" + shaHex([]byte(name))[:16]
	}
	return code
}

// manyIDs 是 n 个随机 id（批量接口的个数上限用）。
func manyIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.New()
	}
	return ids
}
