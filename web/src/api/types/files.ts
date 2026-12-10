// 接口类型：文件目录：浏览、搜索、快照、图片信息、实时事件；整理和上传。

import type { ItemStatus } from './catalog'

// ---------- 文件目录 ----------

/** 审核状态（design §2.2）。 */
export type ReviewStatus = 'unassigned' | 'pending' | 'approved' | 'rejected'

/** 颜色模式（design §4.3）：黑白（1 位）、灰度、彩色。 */
export type ColorMode = 'bw' | 'gray' | 'color'

/** 祖先链里的一个文件夹。 */
export interface FolderAncestor {
  id: string
  folder_name: string
  path_code: string
}

/** `GET /api/folders/{id}`：文件夹本身和祖先链（面包屑）。 */
export interface FolderItem {
  id: string
  project_id: string
  /** null 表示项目的根文件夹。 */
  parent_id: string | null
  folder_name: string
  /** 备注（原件位置等）。 */
  remark: string | null
  path_code: string
  created_at: string
  updated_at: string
  /** 从根文件夹到父文件夹，不含自己；根文件夹的为空数组。 */
  ancestors: FolderAncestor[]
  /** 文件夹自己的归档信息（是某个未删除条目的来源时才有）。 */
  archive?: FolderArchive | null
}

/** 封存状态：sealed 已封存（不能改结构，可以重扫）、modifying 修改中（解除了封存，改完要重新归档）。 */
export type SourceStatus = 'sealed' | 'modifying'

/**
 * 文件夹的归档信息（requirements 5.5、5.9）：这个文件夹是哪个未删除条目的来源。`GET folders/{id}`、children 的
 * 每个子文件夹、新建和修改文件夹的响应都带；不是来源时为 null。
 */
export interface FolderArchive {
  item_id: string
  item_no: number
  archive_no: string | null
  title: string
  category_id: string
  /** 条目所在节点的名称链（不含根）。 */
  category_names: string[]
  status: ItemStatus
  locked: boolean
  source_status: SourceStatus
  /** 修改中时：谁、何时解除的封存，原因（选填）；sealed 时都是 null。 */
  unsealed_by: string | null
  unsealed_by_name: string | null
  unsealed_at: string | null
  unseal_reason: string | null
}

/** 409 `folder_archived` 的 details：第一个封存的文件夹和它的条目，folder_ids 是这次碰到的全部封存的文件夹。 */
export interface FolderArchivedDetails {
  folder_id: string
  folder_name: string
  item_id: string
  item_no: number
  archive_no: string | null
  title: string
  category_id: string
  category_names: string[]
  locked: boolean
  folder_ids: string[]
}

/** children 里的一个子文件夹。 */
export interface SubfolderEntry {
  id: string
  folder_name: string
  remark: string | null
  path_code: string
  /** 未删除的直接子文件夹数。 */
  folder_count: number
  /** 未删除的直接文件数。 */
  file_count: number
  /** 归档信息：是某个未删除条目的来源时才有。 */
  archive?: FolderArchive | null
}

/** children 里的一个文件（`folder_files` 的一行）。 */
export interface FileEntry {
  folder_file_id: string
  file_id: string
  file_name: string
  sort_no: number
  review_status: ReviewStatus
  review_round: number
  /** 当前版本号。 */
  version_no: number
  /** 是否已归类。 */
  cataloged: boolean
  created_at: string
}

/** `GET /api/folders/{id}/children`：都按 sort_no、名称排序，不分页，不带图片地址。 */
export interface FolderChildren {
  folders: SubfolderEntry[]
  files: FileEntry[]
}

/** `GET /api/folders/{id}/search` 的一项。 */
export interface FolderSearchHit {
  folder_file_id: string
  file_id: string
  file_name: string
  folder_id: string
  /** 所在文件夹的路径（含根，如"项目名/盒 1/件 3"）。 */
  folder_path: string
  sort_no: number
}

/** `GET /api/folders/{id}/search`：truncated 表示不止 limit 个，只返回了前 limit 个。 */
export interface FolderSearchResult {
  items: FolderSearchHit[]
  truncated: boolean
}

/** 生成不了图片 URL 的原因（存储停用、密钥解不开、签名失败）。 */
export interface UrlError {
  /** `storage_unavailable`、`secret_unreadable`、`presign_failed`。 */
  code: string
  message: string
}

/** 快照的规格和图片地址（batch、snapshots 共用的字段）。 */
export interface SnapshotImageFields {
  snapshot_id: string
  version_no: number
  width_px: number | null
  height_px: number | null
  dpi: number | null
  color_mode: ColorMode | null
  file_size: number
  mime_type: string
  /** 小写 hex。 */
  content_sha256: string
  /** 没有封面、或生成不了 URL 时为 null。 */
  cover_url: string | null
  /** 生成不了 URL 时为 null。 */
  original_url: string | null
  url_expires_at: string | null
  /** 只在生成不了 URL 时出现。 */
  url_error?: UrlError
}

/** `POST /api/files/batch` 的一项：文件当前版本的信息和图片地址（design §4.4）。 */
export interface FileImageItem extends SnapshotImageFields {
  file_id: string
  project_id: string
  /** 当前版本的类型：`original`、`rescan`、`copy`、`edit`、`restore`。 */
  snapshot_type?: string
  /**
   * 已修图（requirements 5.12）：当前版本的内容和它的原图不一样（有原图、sha 和原图的不同）。original、rescan、
   * copy、恢复成原始扫描件的（含撤销批量）为 false；修图出来的、恢复成某个修图版本的为 true。旧 server 没有这个字段，
   * 界面退回按 snapshot_type 判断（lib/files.ts 的 isEdited）。
   */
  edited?: boolean
}

export interface FileBatchResponse {
  /** 按请求里的顺序（去重后）。 */
  items: FileImageItem[]
  /** 不存在、无权访问、已删除（含所在文件夹已删除）的 file_id。 */
  missing: string[]
}

/** `GET /api/files/{fid}/snapshots` 的一个版本。 */
export interface SnapshotItem extends SnapshotImageFields {
  /** `original`、`rescan`、`copy`、`edit`、`restore`。 */
  snapshot_type: string
  /** original、rescan 时上传的原始文件名。 */
  upload_name: string | null
  created_at: string
  created_by: string | null
  /** 创建人现在的显示名；null 表示系统自动处理。 */
  created_by_name: string | null
  storage_profile_id: string
  storage_profile_name: string
  /** 原图的完整 key。 */
  storage_key: string
  /**
   * 这一版的"原图"（requirements 5.12）：edit、restore 的是修图时用的那一版；original、rescan、copy 的为 null
   * （自己就是原图）。壳修图时从它按全部参数生成。
   */
  base_snapshot_id: string | null
  /** 上一版：edit 是修图时的当前版本，restore 是被恢复的那一版；其余为 null。 */
  parent_snapshot_id: string | null
  /**
   * 修图参数：edit 的是 `{engine, settings, batch_id?}`；restore 的是 `{source_snapshot_id, source_version_no,
   * settings?}`；copy 的是 `{source_file_id, source_snapshot_id}`；其余为 null。
   */
  edit_ops: Record<string, unknown> | null
  /** 审过这一版的最近一次结果；没审过为 null。 */
  review: SnapshotReview | null
}

/** snapshots 每一版的 `review`：审过这一版的最近一次结果。 */
export interface SnapshotReview {
  result: 'approved' | 'rejected'
  reject_reasons: string[]
  comment: string | null
  reviewer_id: string
  /** 审核人现在的显示名。 */
  reviewer_name: string
  reviewed_at: string
}

export interface FileSnapshots {
  file_id: string
  project_id: string
  /** 按版本号从小到大。 */
  snapshots: SnapshotItem[]
}

/** `GET /api/files/{fid}/logs` 的一条日志。 */
export interface FileLog {
  id: number
  /** design §2.4 的 action：upload、rescan、rename、move、copy、delete、assign_review…… */
  action: string
  operator_id: string
  /** 操作人现在的显示名。 */
  operator_name: string
  /** 当时的名字等，字段按 action 不同（见 roadmap M1-7、M1-8 的后续须知）。 */
  detail: Record<string, unknown>
  created_at: string
}

export interface FileLogs {
  file_id: string
  /** 新的在前。 */
  logs: FileLog[]
}

/** 实时事件（`GET /api/projects/{pid}/stream` 每条 data 的 JSON）。 */
export interface ProjectEvent {
  /**
   * `folders.changed`、`files.changed`、`resync`；还有 `catalog.changed`、`export.changed`、`image_flows.changed`
   * （处理流程变了：全局的，发给每个项目的通道，不带 id）。
   */
  type: string
  project_id: string
  folder_ids?: string[]
  file_ids?: string[]
  /** `catalog.changed`：涉及的归类节点（没带 item_ids 时当作子树的根）。 */
  category_ids?: string[]
  /** `catalog.changed`：变了的条目；超过 500 个时不带。 */
  item_ids?: string[]
  /** `export.changed`：变了的导出任务（新建、取消、开始、进度、完成、失败、重试……）。 */
  task_ids?: string[]
}

// ---------- 文件目录的整理和上传 ----------

/** `POST /api/folders` 的请求体。`if_exists: 'return'` 时遇到同名返回已有的文件夹（200），否则 409 `conflict`。 */
export interface CreateFolderBody {
  parent_id: string
  folder_name: string
  remark?: string | null
  if_exists?: 'return'
}

/** `PATCH /api/folders/{id}` 的请求体：不传的字段不改；remark 传 `""` 清空；parent_id 是移动。 */
export interface UpdateFolderBody {
  folder_name?: string
  remark?: string
  parent_id?: string
}

/** `PATCH /api/folder-files/{id}` 的响应。 */
export interface FolderFileUpdated {
  folder_file_id: string
  file_id: string
  folder_id: string
  file_name: string
  sort_no: number
  /** 移动时目标文件夹里有同名文件、自动改了名。 */
  renamed: boolean
}

/** `POST /api/folder-files/{id}/copy` 的响应（201）。 */
export interface FolderFileCopied {
  folder_file_id: string
  /** 新文件的 file_id。 */
  file_id: string
  snapshot_id: string
  folder_id: string
  file_name: string
  sort_no: number
  renamed: boolean
}

/** `POST /api/folder-files:move` 的一项（按原文件夹 path_code、sort_no、名字依次排到目标末尾）。 */
export interface FolderFileMoved {
  folder_file_id: string
  file_id: string
  folder_id: string
  file_name: string
  sort_no: number
  /** 本来就在目标文件夹里的为 false。 */
  moved: boolean
  renamed: boolean
}

export interface FolderFilesMoved {
  items: FolderFileMoved[]
}

/**
 * `POST /api/folders/{id}/files` 的响应（design §4.3、roadmap M1-7）：新建 201；
 * 同一文件夹里已有 upload_name 和 sha 都相同的文件（之前已上传过）200，是已有文件现在的信息。
 */
export interface IngestResponse {
  file_id: string
  snapshot_id: string
  folder_file_id: string
  file_name: string
  /** 入库后的名字和这次的原始文件名不同（重名自动改名，或之前上传后被人改过名）。 */
  renamed: boolean
  sort_no: number
  version_no: number
  width_px: number | null
  height_px: number | null
  dpi: number | null
  color_mode: ColorMode | null
  file_size: number
  has_cover: boolean
  warnings: string[]
}

/** 409 `duplicate_content` 的 details：项目里已有的相同内容的文件。 */
export interface DuplicateContentDetails {
  file_id: string
  /** 从根文件夹起用 `/` 连接。 */
  folder_path: string
  file_name: string
}
