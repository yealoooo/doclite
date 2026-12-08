// 接口类型：存储配置和存储迁移。

// ---------- 存储配置 ----------

/** 存储状态：active 可读写、readonly 只读（不再写入新文件）、disabled 停用。 */
export type StorageStatus = 'active' | 'readonly' | 'disabled'

/** `/api/system/storage-profiles` 的一条存储配置。永远不含 secret_key。 */
export interface StorageProfileItem {
  id: string
  profile_name: string
  storage_type: 's3'
  /** server 访问 S3 的地址（规整过，没有末尾的 `/`）。 */
  endpoint: string
  /** 工作站访问 S3 的地址；null 表示和 endpoint 相同。 */
  public_endpoint: string | null
  bucket: string
  region: string
  /** 空字符串或以 `/` 结尾。 */
  path_prefix: string
  access_key: string
  /** 总是 true：secret_key 已保存（不返回）。 */
  has_secret: boolean
  /** 当前 MASTER_KEY 能解开保存的 secret_key；false 时要重新填写密钥。 */
  secret_readable: boolean
  force_path_style: boolean
  url_expire_hours: number
  status: StorageStatus
  is_default: boolean
  remark: string | null
  /** 有文件存在这个存储里：不能停用（可以改只读）。 */
  in_use: boolean
  /** 能删除：不是默认、没有被任何数据引用。 */
  deletable: boolean
  /** 存在这里的快照个数（按快照统计，恢复、复制的快照也算）。 */
  snapshot_count: number
  /** 这些快照的 file_size 之和（字节，不算封面）。 */
  snapshot_bytes: number
  created_at: string
  updated_at: string
  /** 这个存储最近一次迁出（摘要：没有 remaining、failures）；没有迁过为 null。 */
  migration: StorageMigration | null
  /** 正在往这个存储迁入的迁移（排队中、执行中；摘要）；没有为 null。 */
  incoming_migration: StorageMigration | null
}

// ---------- 存储迁移 ----------

/** 迁移的状态（后台任务的状态）：queued 排队中（attempts > 0 时是等待重试）、running、done、failed、canceled。 */
export type StorageMigrationStatus = 'queued' | 'running' | 'done' | 'failed' | 'canceled'

/** 核对不一致、没有迁的原因。 */
export type StorageMigrationFailureCode =
  | 'source_missing'
  | 'cover_missing'
  | 'sha256_mismatch'
  | 'size_mismatch'
  | 'verify_failed'
  | 'inconsistent'

/** 失败清单里的一个快照（名字、位置是失败时的）。 */
export interface StorageMigrationFailedSnapshot {
  snapshot_id: string
  file_id: string
  version_no: number
  project_code: string | null
  file_name: string | null
  /** 从项目的根文件夹起，`/` 连接。 */
  folder_path: string | null
  file_deleted: boolean
}

/** 核对不一致、没有迁的一个对象和引用它的快照。 */
export interface StorageMigrationFailure {
  /** 源存储里的原图 key。 */
  storage_key: string
  reason_code: StorageMigrationFailureCode
  reason: string
  /** 引用这个对象的快照（最多列 20 个）；snapshot_count 是总数。 */
  snapshots: StorageMigrationFailedSnapshot[]
  snapshot_count: number
  failed_at: string
}

/** `…/{id}/migrate` 的一次迁移。数量都按快照算（几个快照共用一个对象时对象只复制一次）。 */
export interface StorageMigration {
  id: string
  source_profile_id: string
  source_profile_name: string
  target_profile_id: string
  target_profile_name: string
  status: StorageMigrationStatus
  /** 执行中已经要求取消（正在停下，之后变成 canceled）。 */
  cancel_requested: boolean
  /** 要迁的快照数（迁移期间复制出来一起迁的会让它变大）；完成时 = migrated + failed。 */
  total: number
  migrated: number
  /** 核对不一致、没有改位置的快照数；failed_objects 是它们用到的对象数。 */
  failed: number
  failed_objects: number
  attempts: number
  max_attempts: number
  error_message: string | null
  created_by: string
  created_by_name: string | null
  created_at: string
  started_at: string | null
  finished_at: string | null
  /** 源存储里现在还有的快照数（只在详情 `GET …/migrate` 里；为 0 时可以停用源存储）。 */
  remaining?: number
  /** 失败清单（只在详情里，按对象，最多 200 个）。 */
  failures?: StorageMigrationFailure[]
  /** 失败清单没列全（只在详情里有意义；列表里的摘要总是 false）。 */
  failures_truncated: boolean
}

/** 连接测试的结论。 */
export type ConnectionTestResultCode =
  | 'ok'
  | 'unreachable'
  | 'auth_failed'
  | 'bucket_not_found'
  | 'secret_unreadable'
  | 'other'

/** public_endpoint 的检查（只在测试成功、而且 public_endpoint 和 endpoint 不同时才有）。 */
export interface PublicEndpointCheck {
  result: 'ok' | 'unreachable' | 'rejected'
  message: string
  http_status: number | null
  elapsed_ms: number
}

/** `POST …/test`、`POST …/{id}/test` 的响应。连接失败也是 200，结论在 result 里。 */
export interface ConnectionTestResult {
  ok: boolean
  result: ConnectionTestResultCode
  /** 给人看的中文说明。 */
  message: string
  /** 排查用的简短摘要（HTTP 状态码、S3 错误码……）；成功时为 null。 */
  detail: string | null
  elapsed_ms: number
  public_endpoint_check: PublicEndpointCheck | null
}
