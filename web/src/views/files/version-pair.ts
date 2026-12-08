// 看原图里"版本历史"对比哪两版（OriginalViewerDialog 用）：没指定时左边是上一轮被驳回的版本（文件日志里最近一条 reject
// 的 version_no，比当前小），没有驳回记录时取前一个版本，右边是当前版本；指定了就是那两版。两侧的驳回原因取自文件日志。
// 角标是"v<n> · 类型"，当前版本加"· 当前"。

import type { FileLog, SnapshotItem } from '@/api/types'
import type { CompareSide } from '@/components/viewer/CompareViewer.vue'
import { snapshotLabel } from '@/lib/files'
import type { ViewerImageInfo } from '@/lib/viewer/load-original'

/** 一版 → 对比的一侧。日志新的在前：同一个版本被驳回多次（撤回通过后再驳回）时取最近一次。 */
export function compareSideOf(s: SnapshotItem, label: string, logs: FileLog[]): CompareSide {
  const r = logs.find((l) => l.action === 'reject' && l.detail.version_no === s.version_no)
  const reasons = Array.isArray(r?.detail.reasons) ? (r.detail.reasons as unknown[]).map(String) : null
  const comment = typeof r?.detail.comment === 'string' ? r.detail.comment : null
  return { info: s as ViewerImageInfo, versionNo: s.version_no, label, rejectReasons: reasons, rejectComment: comment }
}

/**
 * 对比的两侧（list 按版本号从小到大，最后一个是当前版本）；对比不了时返回说明。pair 是指定的两个 snapshot_id（左、右）。
 */
export function versionPair(
  list: SnapshotItem[],
  logs: FileLog[],
  pair?: readonly [string, string],
): { left: CompareSide; right: CompareSide } | string {
  const cur = list[list.length - 1]
  if (!cur || list.length < 2) return '这个文件只有一个版本，没有可以对比的'
  const label = (s: SnapshotItem) => `${snapshotLabel(s)}${s.snapshot_id === cur.snapshot_id ? ' · 当前' : ''}`
  const side = (s: SnapshotItem) => compareSideOf(s, label(s), logs)
  if (pair) {
    const l = list.find((s) => s.snapshot_id === pair[0])
    const r = list.find((s) => s.snapshot_id === pair[1])
    if (!l || !r) return '取不到选的版本，请重新打开对比'
    return { left: side(l), right: side(r) }
  }
  const lastReject = logs.find(
    (l) => l.action === 'reject' && typeof l.detail.version_no === 'number' && l.detail.version_no < cur.version_no,
  )
  const prevNo = (lastReject?.detail.version_no as number | undefined) ?? cur.version_no - 1
  const prev = list.find((s) => s.version_no === prevNo) ?? list[list.length - 2]!
  return { left: side(prev), right: side(cur) }
}

/** 当前这张和前后各一张（前后两张先取好图片信息，切换时不用等）。i 是当前这张在列表里的位置（-1：不在列表里）。 */
export function neighbourIds(files: { file_id: string }[], id: string, i: number): string[] {
  const ids = [id]
  if (i > 0) ids.push(files[i - 1]!.file_id)
  if (i >= 0 && i < files.length - 1) ids.push(files[i + 1]!.file_id)
  return ids
}
