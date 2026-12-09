package auth

import "strings"

// 菜单码，和迁移里 menus 的初始数据一致（requirements 第 4 节）。
// 新增菜单时：写一个新迁移插入 menus，同时给 admin 角色插入 role_menus（admin 的菜单在界面上不能改），
// 再在这里加常量。
const (
	MenuDashboard      = "dashboard"
	MenuFiles          = "files"
	MenuScan           = "scan"
	MenuImage          = "image"       // 图像处理（修图，迁移 0009）
	MenuImageFlows     = "image.flows" // 管理处理流程（迁移 0010；挂在 image 下、没有路由）
	MenuReview         = "review"
	MenuReviewAssign   = "review_assign"
	MenuCatalog        = "catalog"
	MenuExport         = "export"
	MenuSystemUsers    = "system.users"
	MenuSystemRoles    = "system.roles"
	MenuSystemProjects = "system.projects"
	MenuSystemStorage  = "system.storage"
	MenuSystemLicense  = "system.license"
	MenuSystemAudit    = "system.audit"
)

// AdminRoleCode 是内置的系统管理员角色。
const AdminRoleCode = "admin"

// BuiltinRoleCodes 是内置角色在列表里的顺序（requirements 第 4 节的表）。
var BuiltinRoleCodes = []string{AdminRoleCode, "manager", "scanner", "reviewer", "cataloger"}

// BuiltinRoleOrder 是角色列表（角色表别名 r）的 ORDER BY：内置角色按 [BuiltinRoleCodes] 在前，自建角色按创建时间。
// param 是传 BuiltinRoleCodes 的参数位置，如 "$2"。
func BuiltinRoleOrder(param string) string {
	return `ORDER BY array_position(` + param + `::text[], r.role_code) NULLS LAST, r.created_at, r.id`
}

// systemMenuPrefix 是系统管理菜单的前缀（防提权规则只管这类菜单）。
const systemMenuPrefix = "system."

// IsSystemMenu 判断是不是系统管理菜单（`system.` 开头）。
func IsSystemMenu(code string) bool { return strings.HasPrefix(code, systemMenuPrefix) }

// Menu 是一个菜单（`menus` 的一行）。
type Menu struct {
	MenuCode   string  `json:"menu_code"`
	ParentCode *string `json:"parent_code"`
	MenuName   string  `json:"menu_name"`
	MenuType   string  `json:"menu_type"`
	RoutePath  *string `json:"route_path"`
	SortNo     int     `json:"sort_no"`
}
