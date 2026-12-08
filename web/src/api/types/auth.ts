// 接口类型：登录、用户、角色、菜单，和分页的通用形状 Page。

import type { LicenseNotice } from './license'

/** `GET /api/me`、`POST /api/auth/login` 的响应。 */
export interface Me {
  id: string
  username: string
  display_name: string
  status: 'active' | 'disabled'
  /** 按 role_code 排序。 */
  roles: { role_code: string; role_name: string }[]
  /** 许可证的提醒（快到期、已到期、没导入、无效），只给有 system.license 菜单的人；没有时不出现。 */
  license_notice?: LicenseNotice | null
}

/** `GET /api/me/menus` 的一项（不含分组本身）。 */
export interface MyMenu {
  menu_code: string
  /** 上级分组，例如 `system.users` 的是 `system`。 */
  parent_code: string | null
  menu_name: string
  route_path: string | null
  sort_no: number
}

/** 用户列表和详情里的一个角色。 */
export interface UserRole {
  id: string
  role_code: string
  role_name: string
}

/** `/api/system/users` 的用户。 */
export interface UserItem {
  id: string
  username: string
  display_name: string
  status: 'active' | 'disabled'
  last_login_at: string | null
  created_at: string
  updated_at: string
  roles: UserRole[]
}

export interface Page<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

/** `/api/system/roles` 的角色。 */
export interface RoleItem {
  id: string
  role_code: string
  role_name: string
  description: string | null
  /** 内置角色不能删除；admin 的菜单不能改。 */
  is_builtin: boolean
  /** 按菜单 sort_no 排序。 */
  menu_codes: string[]
  /** 拥有这个角色的用户数（含已停用的）。 */
  user_count: number
  created_at: string
  updated_at: string
}

/** `GET /api/system/menus` 的一项（含分组）。 */
export interface MenuItem {
  menu_code: string
  parent_code: string | null
  menu_name: string
  menu_type: 'group' | 'menu'
  route_path: string | null
  sort_no: number
}
