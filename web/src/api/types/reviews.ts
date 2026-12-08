// 接口类型：审核分配、待重扫和重扫件、审核工作台。

import type { IngestResponse, ReviewStatus } from './files'
import type { ProjectStatus } from './projects'

// ---------- 审核分配 ----------

/** 按审核状态的计数（review-summary）。 */
export interface ReviewStatusCounts {
  unassigned: number
  pending: number
  approved: number
  rejected: number
  total: number
}

/** `GET /api/projects/{pid}/review-summary?folder_id=` 的 children：未删除的子文件夹，各自整棵子树的计数。 */
export interface ReviewSummaryChild {
  folder_id: string
  folder_name: string
  counts: ReviewStatusCounts
}

/** `GET /api/projects/{pid}/review-summary?folder_id=`（review_assign）：不传 folder_id 是根文件夹（整个项目）。 */
export interface ReviewSummary {
  folder_id: string
  folder_name: string
  parent_id: string | null
  /** 这个文件夹整棵子树。 */
  counts: ReviewStatusCounts
  /** 直接放在里面的文件。 */
  direct_counts: ReviewStatusCounts
  /** 按 sort_no、名称排。 */
  children: ReviewSummaryChild[]
}

/** `GET /api/projects/{pid}/reviewers` 的一项：能分给的人（启用、有 review 菜单、能进这个项目）。 */
export interface ProjectReviewer {
  id: string
  username: string
  display_name: string
  /** 他在这个项目里未删除文件上的 open 分配个数（待办）。 */
  open: number
}

export interface ProjectReviewers {
  project_id: string
  /** 按显示名、用户名排，不分页。 */
  reviewers: ProjectReviewer[]
}

/** 审核人不能再审这个项目的原因。 */
export type ReviewerProblem = 'disabled' | 'no_review_menu' | 'no_project_access'

/** review-assignments 的 reviewers：范围（folder_id）里有 open 分配的审核人（不受 reviewer_id 筛选影响）。 */
export interface AssignmentReviewer {
  reviewer_id: string
  username: string
  display_name: string
  open: number
  can_review: boolean
  /** 为空即 can_review。 */
  problems: ReviewerProblem[]
}

/** review-assignments 的一项：一个 open 分配。 */
export interface OpenAssignment {
  /** file_reviews 的 id，直接用于单个改派。 */
  assignment_id: string
  file_id: string
  folder_file_id: string
  folder_id: string
  /** 从项目根文件夹起用 `/` 连接。 */
  folder_path: string
  file_name: string
  sort_no: number
  review_round: number
  reviewer_id: string
  reviewer_name: string
  reviewer_can_review: boolean
  assigned_by: string
  assigned_at: string
}

/** `GET /api/projects/{pid}/review-assignments?folder_id=&reviewer_id=&limit=&cursor=`（review_assign）。 */
export interface OpenAssignments {
  /** 符合 folder_id、reviewer_id 的 open 分配总数。 */
  total: number
  reviewers: AssignmentReviewer[]
  /** 按所在文件夹 path_code、sort_no、file_id 排。 */
  items: OpenAssignment[]
  next_cursor: string | null
}

/** `GET /api/files/{fid}/reviews` 的一行（含已取消的，按 id 升序）。 */
export interface FileReviewRow {
  assignment_id: string
  reviewer_id: string
  reviewer_name: string
  assigned_by: string
  assigned_by_name: string
  assigned_at: string
  /** `open`、`done`、`cancelled`。 */
  status: string
  /** `approved`、`rejected`；没审的为 null。 */
  result: string | null
  snapshot_id: string | null
  /** 所审快照的版本号；没审的为 null。 */
  version_no: number | null
  reject_reasons: string[]
  comment: string | null
  reviewed_at: string | null
}

/** `GET /api/files/{fid}/reviews`（review 或 review_assign）。 */
export interface FileReviews {
  file_id: string
  project_id: string
  folder_id: string
  review_status: ReviewStatus
  review_round: number
  /** 当前版本号。 */
  version_no: number
  reviews: FileReviewRow[]
}

/** `POST /api/projects/{pid}/review-assignments` 的响应。 */
export interface AssignResult {
  assigned: number
  /** 跳过的（不是待分配的）；按文件夹分配时是子树里不是待分配的文件数。 */
  skipped: number
  /** 这次分配了的文件。 */
  file_ids: string[]
}

/** `POST /api/review-assignments/{id}/reassign` 的响应。 */
export interface ReassignOneResult {
  assignment_id: string
  file_id: string
  folder_id: string
  reviewer_id: string
  from_reviewer_id: string
  /** 原来就分给这个人时为 false（不写日志、不发事件）。 */
  changed: boolean
}

/** `POST /api/projects/{pid}/review-assignments:reassign` 的响应。 */
export interface ReassignResult {
  reassigned: number
  skipped: number
  file_ids: string[]
}

/** `POST /api/files/{fid}/reopen` 的响应：重新分给的审核人；原审核人不能再审时为 null（改为待分配）。 */
export interface ReopenResult {
  file_id: string
  folder_id: string
  review_status: ReviewStatus
  review_round: number
  assignment_id: string | null
  reviewer_id: string | null
}

// ---------- 待重扫和重扫件（M2-2 的 rescans、M1-7 的重扫接口；M2-7 用） ----------

/** 最近一次驳回（rescans 的 `last_reject`）。 */
export interface LastReject {
  assignment_id: string
  reviewer_id: string
  /** 审核人现在的显示名。 */
  reviewer_name: string
  /** 驳回原因：内置的是代码（blur 等，用 `rejectReasonLabel` 翻成中文），项目自定义的是中文。 */
  reasons: string[]
  comment: string | null
  /** 驳回时审的快照和它的版本号。 */
  snapshot_id: string
  version_no: number
  reviewed_at: string
}

/** `GET /api/projects/{pid}/rescans` 的一项：一个已驳回、等重扫的文件。 */
export interface RescanItem {
  file_id: string
  folder_file_id: string
  folder_id: string
  folder_name: string
  /** 从项目根文件夹起用 `/` 连接（含根文件夹的名字）。 */
  folder_path: string
  /** 直接所在文件夹的备注（原件位置）。 */
  folder_remark: string | null
  file_name: string
  sort_no: number
  review_round: number
  /** 当前版本号。 */
  version_no: number
  /** 找不到驳回记录时为 null。 */
  last_reject: LastReject | null
}

/** `GET /api/projects/{pid}/rescans`（scan 或 files）：按文件夹 path_code、sort_no 排序，keyset 分页。 */
export interface RescanList {
  /** 范围里已驳回的文件总数（角标）。 */
  total: number
  items: RescanItem[]
  next_cursor: string | null
}

/**
 * `POST /api/files/{fid}/rescan` 的响应（201）：字段同上传，另加所在文件夹、审核状态（重新分给了最近一次驳回它的
 * 审核人是 pending；那个人已不能再审这个项目时 unassigned）、重扫后的轮次和分给的审核人（没分配时为 null）。
 */
export interface RescanResponse extends IngestResponse {
  folder_id: string
  review_status: ReviewStatus
  review_round: number
  reviewer_id: string | null
}

/** 重扫 409 `invalid_state` 的 details：文件现在的审核状态和当前版本。 */
export interface RescanStateDetails {
  review_status: ReviewStatus
  version_no: number
  /** 当前版本的类型：rescan 是上一次重扫已经成功；edit、restore 是刚被修图、恢复后回去审核了。 */
  snapshot_type: string
}

/**
 * `POST /api/files/{fid}/edit`、`POST /api/files/{fid}/restore` 的响应（201）：同重扫（图片信息 + 所在文件夹、
 * 审核状态、轮次、分给的审核人）。edit 由壳上传（`imageedit_save` 的 result），restore 由界面直接调。
 */
export type EditResponse = RescanResponse

// ---------- 审核工作台（M2-1 的审核写接口、M2-2 的"我的审核"；M2-6 用） ----------

/** `GET /api/me/reviews` 的 `state`：all（缺省）、open（待审）、approved（我通过的）、rejected（我驳回的）。 */
export type MyReviewState = 'all' | 'open' | 'approved' | 'rejected'

/** 我的审核的计数（每个文件算一次；不受 state、low_dpi 影响，受 folder_id 影响）。 */
export interface MyReviewCounts {
  all: number
  open: number
  approved: number
  rejected: number
  /** 当前版本的 dpi 低于 `low_dpi_threshold`（读不出的不算），和其他几种交叉。 */
  low_dpi: number
}

/** 有我的审核的文件夹（文件直接所在的文件夹），按文件夹先序排。 */
export interface MyReviewFolder {
  folder_id: string
  folder_name: string
  /** 从项目根文件夹起用 `/` 连接。 */
  folder_path: string
  counts: MyReviewCounts
}

/** 我能进的其他项目里的待审个数（只列大于 0 的）。 */
export interface OtherProjectOpen {
  project_id: string
  /** 已归档的项目照样能审（design §1.6）。 */
  status: ProjectStatus
  open: number
}

/** 我的审核的一行：文件和最近一次分给我、没有取消的那一行分配。 */
export interface MyReviewItem {
  /** file_reviews 的 id。 */
  assignment_id: string
  file_id: string
  folder_file_id: string
  folder_id: string
  /** 从项目根文件夹起用 `/` 连接。 */
  folder_path: string
  file_name: string
  sort_no: number
  review_round: number
  /** 文件现在的审核状态。 */
  review_status: ReviewStatus
  /** 当前版本号和它的 dpi（读不出时为 null）。 */
  version_no: number
  dpi: number | null
  assigned_at: string
  /** 那一行分配：open（待审）或 done（已审）。 */
  status: 'open' | 'done'
  /** 那一行的结果；open 时为 null。 */
  result: 'approved' | 'rejected' | null
  reviewed_at: string | null
  /** 这一行是不是这个文件现在有效的那一行；false 时只是历史（不给撤回通过等操作）。 */
  is_current: boolean
}

/** `GET /api/me/reviews?project_id=&folder_id=&state=&low_dpi=&limit=&cursor=`（review）。 */
export interface MyReviews {
  project_id: string
  /** "DPI 不足"的界限（200）。 */
  low_dpi_threshold: number
  counts: MyReviewCounts
  folders: MyReviewFolder[]
  /** 其他项目的待审合计（页头提示）。 */
  other_projects_open: number
  /** 按项目编码排。 */
  other_projects: OtherProjectOpen[]
  /** 这一页（符合 state、low_dpi），按文件夹 path_code、sort_no、file_id 排。 */
  items: MyReviewItem[]
  /** null 表示没有下一页。 */
  next_cursor: string | null
}

/** `POST /api/files/{fid}/review` 的请求体。 */
export interface ReviewBody {
  result: 'approved' | 'rejected'
  /** 驳回时至少一个，只能从项目的原因列表里选；通过时不带。 */
  reject_reasons?: string[]
  /** 最多 500 字；选了 `other` 时必填。 */
  comment?: string | null
  /** 看到的快照；不是当前版本时 409 `conflict`。 */
  snapshot_id?: string
}

/** `POST /api/files/{fid}/review` 的响应（批量通过的每一项也是它）。 */
export interface ReviewedFile {
  file_id: string
  folder_id: string
  /** 写了结果的那一行分配。 */
  assignment_id: string
  result: 'approved' | 'rejected'
  review_status: ReviewStatus
  /** 审的快照（当前版本）。 */
  snapshot_id: string
  version_no: number
  review_round: number
  reviewed_at: string
}

/** `POST /api/projects/{pid}/reviews:approve` 的响应。 */
export interface ApproveManyResult {
  approved: number
  /** 按所在文件夹 path_code、sort_no 排。 */
  items: ReviewedFile[]
}

/** `GET /api/projects/{pid}/review-settings`（能进项目即可）。 */
export interface ReviewSettings {
  /** 内置的 8 个是代码（blur、skew……，前端翻成中文），项目自定义的直接是中文。 */
  reject_reasons: string[]
  rescan_reassign: string
  /** 说明最多多少个字符（500）。 */
  comment_max_chars: number
  /** 选中的文件一次最多多少个（500）。 */
  max_batch_files: number
  max_folder_files: number
}
