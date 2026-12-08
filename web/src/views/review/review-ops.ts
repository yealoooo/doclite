// 审核台提交审核出错时怎么办、批量通过带的版本（ReviewView 用）。

import { batchFiles } from '@/api/files'
import { errorMessage, HANDLE_ALL, isApiError } from '@/api/http'

/**
 * 通过、驳回失败：
 * - refresh：not_assignee、invalid_state、conflict（刚有了新版本，newVersion 为 true，要重取图片信息），提示后刷新这个文件和整个列表；
 * - input：invalid_input（驳回原因、说明不合规则），写在驳回面板里；
 * - other：其余的，照常提示。
 */
export type ReviewFailure =
  | { kind: 'refresh'; text: string; newVersion: boolean }
  | { kind: 'input'; text: string }
  | { kind: 'other'; text: string }

export function reviewFailure(e: unknown, fileName: string): ReviewFailure {
  const name = `「${fileName}」`
  if (isApiError(e, 'not_assignee')) return { kind: 'refresh', text: `${name}已经不是分给你的了（可能刚被改派给别人），列表已刷新`, newVersion: false }
  if (isApiError(e, 'invalid_state')) return { kind: 'refresh', text: `${name}的审核状态刚刚变了（可能已被审过、撤回或删除），列表已刷新`, newVersion: false }
  if (isApiError(e, 'conflict')) return { kind: 'refresh', text: `${name}刚有了新版本（重扫或修图），请看过新版本再审`, newVersion: true }
  if (isApiError(e, 'invalid_input')) return { kind: 'input', text: e.message }
  return { kind: 'other', text: errorMessage(e) }
}

/** 撤回通过失败的提示。 */
export function reopenErrorText(e: unknown): string {
  if (isApiError(e, 'invalid_state')) return '这个文件已经不是"通过"了（可能刚被撤回），已刷新'
  if (isApiError(e, 'not_assignee')) return '只能撤回自己通过的'
  return errorMessage(e)
}

const BATCH_REASONS: Record<string, string> = {
  not_found: '已不存在（可能刚被删除或移走）',
  invalid_state: '已经不是待审了（可能刚被审过、改派或撤回）',
  not_assignee: '已经不是分给你的了（可能刚被改派）',
}

/**
 * 批量通过整批被拒：conflict（有页的当前版本不是看到的那一版：刚被修图、恢复或重扫，ids 是这几页）、refused（有页已经不能通过），
 * 都要关掉确认框、刷新列表；别的错误 null（照常提示）。
 */
export type BatchFailure = { kind: 'conflict'; text: string; ids: string[] } | { kind: 'refused'; text: string }

export function batchFailure(e: unknown): BatchFailure | null {
  if (!isApiError(e)) return null
  const ids = (e.details as { ids?: string[] } | undefined)?.ids ?? []
  const n = ids.length || '几'
  if (e.code === 'conflict') return { kind: 'conflict', text: `有 ${n} 页刚有了新版本，请看过再通过（整批没有通过，列表已刷新）`, ids }
  const reason = BATCH_REASONS[e.code]
  if (reason) return { kind: 'refused', text: `有 ${n} 个文件${reason}，整批没有通过，列表已刷新` }
  return null
}

/**
 * 每页看到的版本（批量通过的 snapshot_ids）：图片信息里的当前版本（缩略图的封面、查看器用的就是它，known）；没取过的
 * （没滚到过）现在取一次。有页已经取不到（刚被删除）时不带 snapshot_ids（server 要求一一对应），让 server 照旧报 404。
 */
export async function seenSnapshots(ids: string[], known: (fileId: string) => string | undefined): Promise<Record<string, string> | undefined> {
  const out: Record<string, string> = {}
  const missing: string[] = []
  for (const id of ids) {
    const sid = known(id)
    if (sid) out[id] = sid
    else missing.push(id)
  }
  if (missing.length) {
    const res = await batchFiles(missing, HANDLE_ALL)
    for (const it of res.items) out[it.file_id] = it.snapshot_id
  }
  return ids.every((id) => out[id]) ? out : undefined
}
