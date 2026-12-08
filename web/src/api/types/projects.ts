// 接口类型：项目和项目授权。

import type { ColorMode } from './files'

// ---------- 项目和项目授权 ----------

/** 项目状态：active 进行中、archived 已归档（只是标记，项目切换器默认不显示，不限制写入）。 */
export type ProjectStatus = 'active' | 'archived'

/** `GET /api/projects` 的一项：当前用户能进的未删除项目（含已归档的），按编码排序。 */
export interface MyProject {
  id: string
  project_code: string
  project_name: string
  status: ProjectStatus
  /** 根文件夹：文件目录、热文件夹从这里开始。 */
  root_folder_id: string
  /** 扫描参数建议（项目设置 settings.scan_hint；扫描页显示，只是提示）。 */
  scan_hint: ScanHint
}

/** 扫描参数建议的格式。 */
export type ScanFormat = 'jpeg' | 'png' | 'tiff' | 'bmp' | 'gif' | 'webp'

/** 扫描参数建议：没设的项为 null。 */
export interface ScanHint {
  color_mode: ColorMode | null
  /** 100–1200。 */
  dpi: number | null
  format: ScanFormat | null
}

/** `GET /api/system/projects` 列表里的一个项目。 */
export interface ProjectItem {
  id: string
  project_code: string
  project_name: string
  description: string | null
  status: ProjectStatus
  root_folder_id: string
  /** 个人授权的人数（含已停用的用户）。 */
  member_count: number
  /** 授权的角色数。 */
  role_count: number
  created_by: string
  created_at: string
  updated_at: string
}

/** 授权里的一个人。已停用的用户仍留在授权里。 */
export interface AccessUser {
  id: string
  username: string
  display_name: string
  status: 'active' | 'disabled'
}

/** 授权里的一个角色。 */
export interface AccessRole {
  id: string
  role_code: string
  role_name: string
}

/** `GET/PUT /api/projects/{pid}/access` 的响应。 */
export interface ProjectAccess {
  /** 个人授权，按登录名排序。 */
  users: AccessUser[]
  /** 角色授权，内置角色在前。 */
  roles: AccessRole[]
}

/** `/api/system/projects/{id}` 的项目详情。 */
export interface ProjectDetail extends ProjectAccess {
  id: string
  project_code: string
  project_name: string
  description: string | null
  status: ProjectStatus
  /** 补上了默认值的 settings（design §2.5）。 */
  settings: Record<string, unknown>
  root_folder_id: string
  category_root_id: string
  created_by: string
  created_at: string
  updated_at: string
}

/** 选人候选里的一个用户。 */
export interface CandidateUser extends AccessUser {
  /** 用户拥有的角色 id。 */
  role_ids: string[]
}

/** `GET /api/system/projects/access-candidates`：全部用户（精简信息）和全部角色。 */
export interface AccessCandidates {
  users: CandidateUser[]
  roles: AccessRole[]
}
