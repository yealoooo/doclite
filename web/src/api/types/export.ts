// 接口类型：导出。

import type { ItemStatus } from './catalog'
import type { ReviewStatus } from './files'

// ---------- 导出 ----------

/** 导出格式：PDF（每件一个 PDF）、双层 PDF（同 PDF，每页叠一层识别出的文字，M27）和原图包（每件一个文件夹）；OFD 以后的版本才有。 */
export type ExportFormat = 'pdf' | 'pdf_ocr' | 'images'

/** 导出任务的状态（`export_tasks.status`）。 */
export type ExportTaskStatus = 'queued' | 'running' | 'done' | 'failed' | 'canceled'

/** 预检、建任务的范围：`scope_ids`（带 `scope_type`）和 `resubmit_of`（补交一个已完成任务的交付后变更）二选一。 */
export interface ExportScopeBody {
  scope_type?: 'category' | 'item'
  /** 1–5000 个，都要是这个项目里未删除的节点或条目。 */
  scope_ids?: string[]
  /** 补交：一个已完成的导出任务的 id，范围是它的交付后变更里有变更、没删除的条目。 */
  resubmit_of?: string
}

/** 预检的请求体（建任务另加 `only_ready`）。 */
export interface ExportPrecheckBody extends ExportScopeBody {
  export_format: ExportFormat
  /** 只导出审核通过的（不传是 true）。 */
  only_approved?: boolean
}

export interface CreateExportTaskBody extends ExportPrecheckBody {
  /** 只导出就绪的（不传是 false：有不就绪的条目时 409）。 */
  only_ready?: boolean
}

/** 不就绪原因里举例的一页。 */
export interface ExportPageRef {
  page_no: number
  file_id: string
  file_name: string
  review_status: ReviewStatus
}

/** 一个条目不能导出的原因：source_modifying、not_locked、no_archive_no、no_pages、pages_not_approved。 */
export interface ExportNotReadyReason {
  code: string
  /** 给人看的说明，例如"有 2 页不是审核通过（第 2 页：待审；第 3 页：驳回）"。 */
  message: string
  /** not_locked：条目现在的状态。 */
  item_status?: ItemStatus
  /** pages_not_approved：不是通过的页数。 */
  count?: number
  /** pages_not_approved：前 5 页。 */
  pages?: ExportPageRef[]
}

/** 预检里不能导出的条目（按导出顺序）。 */
export interface ExportNotReadyItem {
  item_id: string
  category_id: string
  /** 所在节点的名称链（不含根节点）。 */
  category_names: string[]
  item_no: number
  archive_no: string | null
  title: string
  status: ItemStatus
  page_count: number
  reasons: ExportNotReadyReason[]
}

/** 各原因涉及的件数（一件可以有几种原因）。 */
export interface ExportReasonCounts {
  /** 来源文件夹修改中。 */
  source_modifying: number
  not_locked: number
  no_archive_no: number
  no_pages: number
  pages_not_approved: number
}

/**
 * `POST /api/projects/{pid}/export-tasks:precheck` 的响应；建任务 409 `invalid_state` 的 `details` 也是它。
 * `not_ready` 最多列 500 件（`not_ready_truncated`），件数和 `reason_counts` 是全部的。
 */
export interface ExportPrecheck {
  scope_type: 'category' | 'item'
  /** 补交时是算出来的条目。 */
  scope_ids: string[]
  resubmit_of: string | null
  export_format: ExportFormat
  only_approved: boolean
  require_locked_item: boolean
  item_count: number
  page_count: number
  ready_item_count: number
  ready_page_count: number
  not_ready_count: number
  not_ready_page_count: number
  reason_counts: ExportReasonCounts
  not_ready: ExportNotReadyItem[]
  not_ready_truncated: boolean
  /** 一个任务最多导出多少页（20 万）。 */
  max_page_count: number
  /** 要导出的页数超过上限：不能建任务，要按分类分批导出。 */
  page_limit_exceeded: boolean
  page_limit_message: string | null
}

/** 任务范围里一个节点的名称链（`scope_type = category` 时；根节点是空数组）。 */
export interface ExportScopeCategory {
  id: string
  category_names: string[]
}

/** 导出任务（列表、详情、建任务、取消的响应）。 */
export interface ExportTask {
  id: string
  project_id: string
  scope_type: 'category' | 'item'
  scope_ids: string[]
  scope_categories: ExportScopeCategory[]
  /** 补交自哪个任务。 */
  resubmit_of: string | null
  export_format: string
  only_approved: boolean
  only_ready: boolean
  require_locked_item: boolean
  status: ExportTaskStatus
  /** 任务已取消、执行器还在清理（删已上传的部分）。 */
  cleaning_up: boolean
  /** 冻结的件数、页数。 */
  item_count: number
  page_count: number
  /** `only_ready` 时跳过的不就绪件数。 */
  skipped_item_count: number
  progress_done: number
  progress_total: number
  /** 执行中的阶段：`ocr` 是双层 PDF 还有页在识别文字（M27-2；旧服务端没有这个字段）。 */
  progress_stage?: 'ocr' | null
  attempts: number
  max_attempts: number
  /** 失败的原因；排队重试时是"第 n 次执行失败，x 后自动重试：……"。可能有几十行（问题页清单）。 */
  error_message: string | null
  output_size: number | null
  /** 导出物的到期时间（之后自动删除，任务和明细保留）。 */
  expires_at: string | null
  expired: boolean
  created_by: string
  created_by_name: string | null
  created_at: string
  started_at: string | null
  finished_at: string | null
}

/** `GET /api/projects/{pid}/export-tasks`：最新的在前，keyset 分页。 */
export interface ExportTaskList {
  items: ExportTask[]
  next_cursor: string | null
}

/** 明细的一页（冻结时的件号、档号、题名和快照）。 */
export interface ExportTaskFile {
  /** 条目在导出里的序号（1 起）。 */
  seq: number
  item_id: string
  item_no: number
  archive_no: string | null
  title: string
  page_no: number
  file_id: string
  snapshot_id: string
  version_no: number
  mime_type: string
  file_size: number
  /** 小写十六进制。 */
  content_sha256: string
  upload_name: string | null
  /** 文件现在的名字。 */
  file_name: string | null
}

/** `GET /api/export-tasks/{id}/files`：按序号、页号，keyset 分页（limit 1–2000）。 */
export interface ExportTaskFiles {
  export_task_id: string
  item_count: number
  page_count: number
  items: ExportTaskFile[]
  next_cursor: string | null
}

/** 交付后变更原因里举例的一页。 */
export interface ExportChangePage {
  file_id: string
  file_name: string | null
  exported_page_no?: number
  page_no?: number
  exported_version_no?: number
  version_no?: number
  review_status?: ReviewStatus
  to_item_id?: string
  to_item_no?: number
  to_archive_no?: string
}

/** 著录的变化（`item_changed`）：label 是导出时的著录项名称。 */
export interface ExportFieldChange {
  key: string
  label: string
  before: unknown
  after: unknown
}

/** 交付后变更的一种原因。 */
export interface ExportChangeReason {
  /** new_version、pages_removed、pages_moved、pages_reordered、pages_added、not_approved、item_changed、item_deleted。 */
  code: string
  message: string
  count?: number
  pages?: ExportChangePage[]
  fields?: ExportFieldChange[]
}

/** 有变更的一件（件号、档号、题名、节点是导出时的，`now` 是现在的）。 */
export interface ExportChangedItem {
  seq: number
  item_id: string
  category_id: string
  category_names: string[]
  item_no: number
  archive_no: string | null
  title: string
  deleted: boolean
  now: { item_no: number; archive_no: string | null; title: string; status: ItemStatus } | null
  reasons: ExportChangeReason[]
}

/** `GET /api/export-tasks/{id}/changes`（只对 done 的任务）。 */
export interface ExportChanges {
  export_task_id: string
  only_approved: boolean
  item_count: number
  changed_count: number
  /** 每种原因的件数。 */
  reason_counts: Record<string, number>
  /** 有变更、没删除的条目（全部，按导出顺序）："只补交有变更的 n 件"就是它们。 */
  resubmit_item_ids: string[]
  /** 最多 500 件。 */
  items: ExportChangedItem[]
  truncated: boolean
}

/** `GET /api/export-tasks/{id}/download`：预签名地址，浏览器直接从 S3 下载。 */
export interface ExportDownload {
  url: string
  file_name: string
  size: number
  expires_at: string | null
  url_expires_at: string
}
