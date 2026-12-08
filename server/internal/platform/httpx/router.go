package httpx

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// HandlerFunc 是接口的处理函数：出错时返回 error，由 [Router] 统一输出错误体。
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Middleware 包一层 http.Handler。
type Middleware func(http.Handler) http.Handler

// Rule 是一个接口声明的访问规则（硬性规则 10），路由表记下来，单元测试拿它和对照表比。
type Rule struct {
	// Public：不用登录。
	Public bool
	// Menus：有其中任意一个菜单即可；空（且不是 Public）表示登录即可。
	Menus []string
	// Project：还要能进路径里的资源所在的项目（auth.Gate.InProject）。
	Project bool
}

// String 是规则的紧凑写法：`public`、`login`、`menu1|menu2`，要检查项目授权的后面加 ` +project`。
func (r Rule) String() string {
	s := "login"
	switch {
	case r.Public:
		s = "public"
	case len(r.Menus) > 0:
		s = strings.Join(r.Menus, "|")
	}
	if r.Project {
		s += " +project"
	}
	return s
}

// Access 是接口的访问控制：中间件和它声明的规则。由 auth.Gate 的 Public()、Login()、AnyMenu(…)、InProject(…) 生成。
type Access struct {
	Middleware Middleware
	Rule       Rule
}

// WrappedBy 在访问控制外面再套一层中间件（outer 先执行），规则不变。
func (a Access) WrappedBy(outer Middleware) Access {
	inner := a.Middleware
	a.Middleware = func(h http.Handler) http.Handler { return outer(inner(h)) }
	return a
}

// Router 是 `/api` 的路由表，基于标准库 ServeMux 的"方法 + 路径"模式（`GET /api/users/{id}`）。
//
//   - 注册时必须给出访问控制（硬性规则 10：每个接口声明自己需要的菜单码）：auth.Gate 的
//     Public()、Login()、AnyMenu(…)。没给中间件直接 panic，启动时就能发现漏写。
//   - 没有匹配的路径返回 JSON 404 `not_found`；路径对但方法不对返回 JSON 405 `method_not_allowed`。
type Router struct {
	mux   *http.ServeMux
	rules map[string]Rule
}

// NewRouter 建一个空路由表。
func NewRouter() *Router {
	return &Router{mux: http.NewServeMux(), rules: map[string]Rule{}}
}

// Handle 注册一个接口。pattern 形如 `GET /api/system/users/{id}`；access 是访问控制。
func (rt *Router) Handle(pattern string, access Access, h HandlerFunc) {
	if access.Middleware == nil {
		panic("httpx: 接口 " + pattern + " 没有声明访问控制（Public / Login / AnyMenu）")
	}
	rt.mux.Handle(pattern, access.Middleware(h))
	rt.rules[pattern] = Rule{Public: access.Rule.Public, Menus: slices.Clone(access.Rule.Menus), Project: access.Rule.Project}
}

// Rules 是注册过的接口和各自的访问规则（pattern → 规则）。
func (rt *Router) Rules() map[string]Rule {
	return rt.rules
}

// ServeHTTP 实现 http.Handler。
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if _, pattern := rt.mux.Handler(r); pattern == "" {
		// 没有匹配的路由：ServeMux 会写纯文本的 404 或 405（带 Allow 头），改写成统一的错误体。
		rt.mux.ServeHTTP(&jsonFallbackWriter{ResponseWriter: w}, r)
		return
	}
	rt.mux.ServeHTTP(w, r)
}

// ServeHTTP 让 HandlerFunc 实现 http.Handler：返回的错误写成错误体。
func (h HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		WriteError(w, r, err)
	}
}

// jsonFallbackWriter 把 ServeMux 自己写的 404、405 纯文本换成 JSON 错误体。
type jsonFallbackWriter struct {
	http.ResponseWriter
	replaced bool
}

func (w *jsonFallbackWriter) WriteHeader(status int) {
	var body errorBody
	switch status {
	case http.StatusNotFound:
		body = errorBody{Code: CodeNotFound, Message: "接口不存在"}
	case http.StatusMethodNotAllowed:
		body = errorBody{Code: CodeMethodNotAllowed, Message: "这个接口不支持该请求方法"}
	default:
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.replaced = true
	h := w.Header()
	h.Del("X-Content-Type-Options")
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.ResponseWriter.WriteHeader(status)
	data, _ := json.Marshal(body)
	_, _ = w.ResponseWriter.Write(data)
}

func (w *jsonFallbackWriter) Write(b []byte) (int, error) {
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}
