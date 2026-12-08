// 接口类型：归类：设置、看板、归类节点、档案条目、整个文件夹归档。

import type { FolderArchive, ReviewStatus, SourceStatus } from './files'
import type { ReviewStatusCounts } from './reviews'

// ---------- 归类：设置、看板矩阵、文件挂在哪个条目 ----------

/** 档案条目的状态（只有两种）：draft 未锁定、locked 已锁定。 */
export type ItemStatus = 'draft' | 'locked'

/** 著录项的类型（用户决定 Q1）。 */
export type ItemFieldType = 'text' | 'date' | 'enum'

/** 一个著录项（catalog-settings 返回的，补上了默认值；能原样写回 settings.item_fields）。 */
export interface ItemFieldDef {
  key: string
  label: string
  type: ItemFieldType
  required: boolean
  /** enum 的选项；其他类型为空数组。 */
  options: string[]
  /** text 的最大字符数（没设时 500）；其他类型为 null。 */
  max_length: number | null
  /** 新建条目时的默认值；没有时为 null。 */
  default: string | null
}

/** `GET /api/projects/{pid}/catalog-settings`（能进项目即可）：归类要用的项目设置（补上了默认值）和几个规则。 */
export interface CatalogSettings {
  archive_no_template: string
  /** 库里存的模板解析不了时的说明；正常为 null。 */
  archive_no_template_error: string | null
  /** 模板用到的节点类型，按模板里的顺序。 */
  archive_no_levels: string[]
  item_fields: ItemFieldDef[]
  lock_requires_approved: boolean
  require_locked_item: boolean
  category_types: string[]
  category_code_max_chars: number
  /** 归类编码里不能有的可见字符（当前模板的分隔符、花括号、`\ / : * ? " < > |`）。 */
  category_code_forbidden_chars: string[]
  category_name_max_chars: number
  date_formats: string[]
}

/** 归类树的一个节点（`GET /api/projects/{pid}/archive-categories?parent_id=`，catalog 菜单）。 */
export interface ArchiveCategory {
  id: string
  project_id: string
  parent_id: string | null
  path_code: string
  /** root、fonds、category、year、retention、org、custom。 */
  category_type: string
  category_code: string
  category_name: string
  sort_no: number
  /** 未删除的直接子节点数。 */
  child_count: number
  /** 子树里（含自己）未删除的条目数。 */
  item_count: number
  created_at: string
}

/** `GET /api/projects/{pid}/archive-categories?parent_id=`：父节点本身和它的直接子节点。 */
export interface ArchiveCategoryList {
  parent: ArchiveCategory
  items: ArchiveCategory[]
}

/** 按归档状态的文件数（页数）；`cataloged = unlocked + locked`。 */
export interface CatalogColumnCounts {
  /** 未归档。 */
  uncataloged: number
  /** 已归档未锁定（含修改中）。 */
  unlocked: number
  /** 已锁定。 */
  locked: number
  cataloged: number
  total: number
}

/**
 * 按件的计数（2026-10-19）：来源文件夹（`archive_items.source_folder_id`）在这一组里的未删除条目。子树的计数算来源
 * 文件夹在子树里的件，`direct_counts` 算来源文件夹就是这个文件夹本身的件。
 */
export interface CatalogItemCounts {
  /** 已归档的件数。 */
  total: number
  /** 其中已锁定的。 */
  locked: number
  /** 其中修改中的（来源文件夹解除了封存）。 */
  modifying: number
  /** 可导出的件数：和导出预检勾"只导出审核通过的"时的"就绪"相同（不在修改中、要求锁定时已锁定、档号不空、≥ 1 页、全部页通过）。 */
  exportable: number
  /** 可导出的件的页数。 */
  exportable_pages: number
}

/** catalog-summary 的一组计数（一个文件夹整棵子树、直接放的文件或一个子文件夹的子树）。 */
export interface CatalogCounts {
  /** 文件数（页数）。 */
  total: number
  /** 按审核状态的页数，和 review-summary 的 counts 相同。 */
  review: ReviewStatusCounts
  /** 按归档状态的页数。 */
  catalog: CatalogColumnCounts
  /** 按件。 */
  items: CatalogItemCounts
}

/** catalog-summary 的 children：未删除的子文件夹，各自整棵子树的计数。 */
export interface CatalogSummaryChild {
  folder_id: string
  folder_name: string
  /** 未删除的直接子文件夹数（同文件目录 children 的 folder_count）。 */
  folder_count: number
  /** 它自己的归档信息（同文件目录 children 的 archive）；没归档为 null。 */
  archive: FolderArchive | null
  counts: CatalogCounts
}

/** `GET /api/projects/{pid}/catalog-summary?folder_id=`（dashboard）：不传 folder_id 是根文件夹（整个项目）。 */
export interface CatalogSummary {
  folder_id: string
  folder_name: string
  parent_id: string | null
  /** 项目设置 `export.require_locked_item`（缺省 true）。 */
  require_locked_item: boolean
  counts: CatalogCounts
  direct_counts: CatalogCounts
  /** 按 sort_no、名称排。 */
  children: CatalogSummaryChild[]
}

/** 一个文件挂在哪个条目。界面上按 Q10 只显示档号（为空时"第 n 件"）、题名、第几页。 */
export interface CatalogPlacement {
  item_id: string
  item_no: number
  /** 缺某一级编码时为 null。 */
  archive_no: string | null
  title: string
  /** 条目里的页序。 */
  page_no: number
  item_status: ItemStatus
  category_id: string
  /** 条目所在归类节点的名称链，不含根节点。 */
  category_names: string[]
  /** `category_names` 用 `/` 连接，只作显示用。 */
  category_path: string
}

/** `GET /api/files/{fid}/catalog`（能进项目即可）。 */
export interface FileCatalog {
  file_id: string
  project_id: string
  /** 没归档时为 null。 */
  placement: CatalogPlacement | null
}

/** `POST /api/projects/{pid}/catalog-placements` 的响应。 */
export interface CatalogPlacements {
  items: { file_id: string; placement: CatalogPlacement | null }[]
  missing: string[]
}

// ---------- 归类：归类节点的写接口、档案条目 ----------

/** `PATCH /api/projects/{pid}/archive-categories/{id}` 的响应：节点加这次重算的结果。 */
export interface UpdatedArchiveCategory extends ArchiveCategory {
  /** 这次档号变了的条目数。 */
  renumbered: number
  /** 重算后因为撞号档号留空的条目数。 */
  archive_no_conflicts: number
}

/** 条目里各审核状态的页数。 */
export interface ItemPageCounts {
  unassigned: number
  pending: number
  approved: number
  rejected: number
}

/** 档号为空的原因（详情接口读的时候算，不存）。 */
export interface ArchiveNoReason {
  /** incomplete 缺级、conflict 撞号、not_generated 生成得出但还没写进来、template_invalid 模板解析不了。 */
  code: string
  message: string
  /** incomplete：祖先链上缺的级别（fonds、category……，模板顺序）。 */
  missing?: string[]
  /** conflict、not_generated：按现在的模板生成得出的档号。 */
  archive_no?: string
  /** conflict：占着这个档号的条目。 */
  conflict_item_id?: string
  conflict_category_id?: string
  conflict_item_no?: number
}

/** 著录项的问题（`field_issues`、400 `invalid_input` 的 `details.fields`）；key 是 `title` 时指题名。 */
export interface FieldIssue {
  key: string
  message: string
}

/** 条目的一页（详情的 pages，按页号排；图片照旧经 batch 取）。 */
export interface ArchiveItemPage {
  file_id: string
  page_no: number
  file_name: string
  folder_id: string
  /** 所在文件夹的路径（从项目根文件夹起用 `/` 连接）。 */
  folder_path: string
  review_status: ReviewStatus
  review_round: number
  /** 当前版本号。 */
  version_no: number
  /** 条目已锁定，而且这一页的当前版本是锁定之后出的。 */
  new_version_after_lock: boolean
}

/** 列表里的一个条目（`GET /api/archive-categories/{id}/items`）。 */
export interface ArchiveItemSummary {
  id: string
  category_id: string
  item_no: number
  /** 缺级、撞号时为 null（列表只显示空档号，原因看详情）。 */
  archive_no: string | null
  title: string
  status: ItemStatus
  row_version: number
  page_count: number
  page_counts: ItemPageCounts
  locked_at: string | null
  new_version_after_lock: boolean
  updated_at: string
  /** 来源文件夹：名称、从项目根起用 / 连接的路径、是否已被删除（修改中删掉了）。 */
  source_folder_id: string
  source_folder_name: string
  source_folder_path: string
  source_folder_deleted: boolean
  source_status: SourceStatus
  /** 修改中时：谁、何时解除的封存，原因；sealed 时都是 null。 */
  unsealed_by: string | null
  unsealed_by_name: string | null
  unsealed_at: string | null
  unseal_reason: string | null
}

/** `GET /api/archive-categories/{id}/items` 的响应（keyset 分页，`total`、`counts` 不受分页影响）。 */
export interface ArchiveItemList {
  category_id: string
  /** 直接放在这个节点里的未删除条目数。 */
  total: number
  /** draft 未锁定（其中 modifying 个修改中）、locked 已锁定。 */
  counts: { draft: number; locked: number; modifying: number }
  items: ArchiveItemSummary[]
  next_cursor: string | null
}

/** 条目详情（`GET /api/archive-items/{id}`；新建、修改、状态动作也返回它）。 */
export interface ArchiveItem extends ArchiveItemSummary {
  project_id: string
  /** 所在归类节点的名称路径（从根节点起用 `/` 连接）。 */
  category_path: string
  archive_no_reason: ArchiveNoReason | null
  /** 库里存的全部著录项（key → 字符串），含不在选项里的旧值、设置里已经没有的。 */
  extra_fields: Record<string, unknown>
  /** 存着的值和现在的设置对不上的。 */
  field_issues: FieldIssue[]
  created_by: string
  created_at: string
  updated_by: string | null
  pages: ArchiveItemPage[]
}

/** `PATCH /api/archive-items/{id}` 的请求体；不传的字段不改。 */
export interface UpdateArchiveItemBody {
  row_version: number
  title?: string
  /** 按 key 合并：给了的 key 改成新值（null 或空串清空），没给的不动。 */
  extra_fields?: Record<string, string | null>
  category_id?: string
  item_no?: number
}

/** `POST /api/projects/{pid}/archive-items:lock` 的响应。 */
export interface LockItemsResult {
  locked: number
  /** 原来就锁定了、跳过的个数。 */
  skipped: number
  item_ids: string[]
}

/** `POST /api/projects/{pid}/archive-items:renumber` 的响应。 */
export interface RenumberResult {
  /** 范围：这个节点的子树（整个项目时是根节点）。 */
  category_id: string
  renumbered: number
  skipped_locked: number
  archive_no_conflicts: number
}

// ---------- 整个文件夹归档、解除封存、重新归档 ----------

/** 归档预览（或归档结果）里的一件。 */
export interface ArchivePlanItem {
  folder_id: string
  folder_name: string
  /** 从项目根起用 / 连接。 */
  folder_path: string
  title: string
  page_count: number
  item_no: number
  /** 预览按模板算（不查撞号）；缺级时 null。 */
  archive_no: string | null
  /** 归档后新建的条目（预览时 null）。 */
  item_id: string | null
}

/**
 * 跳过的原因：archived 已归档、has_subfolders 含下级文件夹、empty 空文件夹、too_many_pages 超过 2000 页、file_cataloged
 * 文件夹里有文件还在别的条目里（item 是那一件）。
 */
export type ArchiveSkipReason = 'archived' | 'has_subfolders' | 'empty' | 'too_many_pages' | 'file_cataloged'

export interface ArchiveSkip {
  folder_id: string
  folder_name: string
  folder_path: string
  reason: ArchiveSkipReason
  message: string
  page_count: number
  subfolder_count: number
  /** archived：已经归档成的那一件；file_cataloged：文件所在的那一件。 */
  item: {
    item_id: string
    item_no: number
    archive_no: string | null
    title: string
    category_id: string
    category_names: string[]
  } | null
}

/** `POST archive-categories/{id}/items:from-folders` 的响应（dry_run 是预览）；409 `invalid_state` 的 details 也是它。 */
export interface ArchiveResult {
  category_id: string
  dry_run: boolean
  items: ArchivePlanItem[]
  skipped: ArchiveSkip[]
  /** 被当成上级的文件夹（盒子）自己直接放的文件：不会归档（提示用）。 */
  loose_files?: { folder_id: string; folder_name: string; folder_path: string; file_count: number }[]
}

/** 项目里一件修改中的条目（`GET /api/projects/{pid}/archive-items:modifying`）。 */
export interface ModifyingItem {
  item_id: string
  item_no: number
  archive_no: string | null
  title: string
  category_id: string
  /** 所在节点的名称链（不含根）。 */
  category_names: string[]
  source_folder_id: string
  source_folder_name: string
  /** 从项目根起用 / 连接。 */
  source_folder_path: string
  unsealed_by: string | null
  unsealed_by_name: string | null
  unsealed_at: string | null
  unseal_reason: string | null
  row_version: number
}

/** `GET /api/projects/{pid}/archive-items:modifying`：最多 500 件（按解除封存的时间倒序），total 是真实总数。 */
export interface ModifyingList {
  items: ModifyingItem[]
  total: number
}

/** 重新归档对比里的一页（added 是在现在的第几页，removed 是原来的第几页）。 */
export interface ResealPage {
  file_id: string
  file_name: string
  page_no: number
  folder_path: string
  deleted: boolean
  review_status: ReviewStatus
  version_no: number
}

export interface ResealMove {
  file_id: string
  file_name: string
  from_page: number
  to_page: number
}

/** `GET archive-items/{id}/reseal-preview`：原页数、现页数，新增、去掉、调序；problem 是现在不能重新归档的原因。 */
export interface ResealPreview {
  item_id: string
  row_version: number
  status: ItemStatus
  source_status: SourceStatus
  folder_id: string
  folder_name: string
  folder_path: string
  old_page_count: number
  new_page_count: number
  changed: boolean
  added: ResealPage[]
  removed: ResealPage[]
  moved: ResealMove[]
  problem: {
    code: 'folder_deleted' | 'has_subfolders' | 'empty' | 'too_many_pages' | 'file_cataloged'
    message: string
    items?: CatalogedElsewhere[]
  } | null
}

/**
 * 409 `file_cataloged` 的 details 里的一项：要挂的文件已经挂在别的条目里（一个文件只能在一个条目里，Q3）。
 * 字段和 placements 一样，只是没有 `category_path`、多了 `file_id`。
 */
export interface CatalogedElsewhere {
  file_id: string
  item_id: string
  category_id: string
  /** 条目所在归类节点的名称链，从根节点的下一级起。 */
  category_names: string[]
  item_no: number
  archive_no: string | null
  title: string
  page_no: number
  item_status: ItemStatus
}
