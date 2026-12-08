package auth

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"doclite/server/internal/platform/httpx"
)

// SessionCookie 是会话 Cookie 的名字。
const SessionCookie = "doclite_session"

// Gate 生成接口的访问控制中间件（硬性规则 10：每个接口声明自己需要的菜单码，中间件统一校验）：
//
//	r.Handle("GET /api/health", gate.Public(), h.health)                 // 不用登录
//	r.Handle("GET /api/me", gate.Login(), h.me)                          // 登录即可
//	r.Handle("GET /api/system/users", gate.AnyMenu(MenuSystemUsers), …)  // 有其中一个菜单即可
//
// 没登录或会话失效 401 `unauthorized`；菜单不够 403 `forbidden`。菜单检查在解析参数之前
// （requirements 第 4 节的检查顺序：菜单 403 → 项目 404/403 → 参数 400 → …）。
// 项目授权（能不能进这个项目）用 [Gate.InProject] 套在菜单检查外面，见 project.go。
type Gate struct {
	svc   *Service
	fixed *Principal // 只在 NewTestGate 建的 Gate 里有：不查会话，一律当作这个用户
}

// NewGate 建 Gate。
func NewGate(svc *Service) *Gate { return &Gate{svc: svc} }

// NewTestGate 建一个不查会话的 Gate：每个请求都当作 p 登录（菜单照样检查）。只给别的包的单元测试用 httptest 测
// handler、不连库；InProject 要查库，不能用。
func NewTestGate(p *Principal) *Gate { return &Gate{fixed: p} }

// NewTestPrincipal 建测试用的登录用户，有 menus 这些菜单。
func NewTestPrincipal(menus ...string) *Principal {
	m := make(map[string]bool, len(menus))
	for _, c := range menus {
		m[c] = true
	}
	return &Principal{UserID: uuid.Must(uuid.NewV7()), Username: "test", DisplayName: "测试", menus: m}
}

type principalKey struct{}

// Current 取当前登录的用户。只能在 Login、AnyMenu 保护的 handler 里用。
func Current(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// Public 不检查登录。
func (g *Gate) Public() httpx.Access {
	return httpx.Access{
		Middleware: func(next http.Handler) http.Handler { return next },
		Rule:       httpx.Rule{Public: true},
	}
}

// Login 要求登录。
func (g *Gate) Login() httpx.Access {
	return httpx.Access{Middleware: g.require(nil)}
}

// AnyMenu 要求有 codes 里的任意一个菜单。
func (g *Gate) AnyMenu(codes ...string) httpx.Access {
	if len(codes) == 0 {
		panic("auth: AnyMenu 至少要一个菜单码")
	}
	return httpx.Access{Middleware: g.require(codes), Rule: httpx.Rule{Menus: codes}}
}

// require 认出当前用户（没登录 401），menus 不空时还要有其中一个菜单（否则 403）。
func (g *Gate) require(menus []string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := g.authenticate(r)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			if len(menus) > 0 && !slices.ContainsFunc(menus, p.HasMenu) {
				httpx.WriteError(w, r, httpx.Forbidden())
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// authenticate 按会话 Cookie 认出当前用户；测试用的 Gate（[NewTestGate]）直接给固定的用户。
func (g *Gate) authenticate(r *http.Request) (*Principal, error) {
	if g.fixed != nil {
		return g.fixed, nil
	}
	return g.svc.Authenticate(r.Context(), SessionToken(r))
}

// WithPrincipal 把登录的用户放进 context（Gate 用；别的包的单元测试也拿它造"已登录"的请求）。
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// SessionToken 取请求 Cookie 里的会话令牌；没有时为空。
func SessionToken(r *http.Request) string {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// setSessionCookie 下发会话 Cookie：HttpOnly、SameSite=Lax、Path=/，Max-Age 等于会话有效期，Secure 按配置。
func setSessionCookie(w http.ResponseWriter, token string, ttl time.Duration, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// clearSessionCookie 让浏览器删掉会话 Cookie（同名同属性、空值、Max-Age=0）。
func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}
