// 版本对比调壳的部分（三个命令、处理记录的缓存）；结果的类型、几步的写法、形状和对齐在 lib/compare.ts，命令的约定也写在那里。

import { shellHas } from '@/lib/client'
import type { CompareDiff, CompareInfo, VersionHistory } from '@/lib/compare'
import { invoke } from '@/lib/wails'

/** 有版本对比的三个命令：在客户端里（能力 imageops）。浏览器里为 false。 */
export function versionCompareAvailable(): boolean {
  return shellHas('imageops')
}

export function fetchHistory(fileId: string) {
  return invoke<VersionHistory>('imageops_history', { fileId })
}

export function fetchCompare(fileId: string, left: string, right: string) {
  return invoke<CompareInfo>('imageops_compare', { fileId, left, right })
}

export function fetchDiff(fileId: string, left: string, right: string) {
  return invoke<CompareDiff>('imageops_diff', { fileId, left, right })
}

/** 同一个文件同一个当前版本的处理记录，这次会话里记住（审核台翻页时不重复问）。 */
const historyCache = new Map<string, Promise<VersionHistory>>()
const HISTORY_CACHE_MAX = 200

/** 取处理记录（按 fileId + 当前版本记住；失败的不记）。 */
export function cachedHistory(fileId: string, currentSnapshotId: string): Promise<VersionHistory> {
  const key = `${fileId}|${currentSnapshotId}`
  let p = historyCache.get(key)
  if (!p) {
    if (historyCache.size >= HISTORY_CACHE_MAX) historyCache.delete(historyCache.keys().next().value!)
    p = fetchHistory(fileId)
    p.catch(() => historyCache.delete(key))
    historyCache.set(key, p)
  }
  return p
}
