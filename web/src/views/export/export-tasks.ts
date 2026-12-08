// 导出任务列表的规则（useExportTasks、useChangeCounts 用）：任务的先后、按建立时间插进列表、按并发上限跑、
// 交付后变更该什么时候重取。

import type { ExportTask } from '@/api/types'

/** 新的在前：建立时间倒序，同一时刻按 id 倒序（和 server 的 keyset 一致）。a 比 b 新时返回负数。 */
export function newerFirst(a: ExportTask, b: ExportTask): number {
  const ta = Date.parse(a.created_at)
  const tb = Date.parse(b.created_at)
  if (ta !== tb) return tb - ta
  return a.id < b.id ? 1 : a.id > b.id ? -1 : 0
}

/**
 * 用接口返回的任务更新列表：认识的原地换掉；不认识的（别的窗口刚建的）按建立时间插进去，比已加载的最后一个还早而后面
 * 还有没加载的（hasMore）时不插，等"加载更多"。返回新的列表，不用改时返回 null。
 */
export function upsertTask(list: ExportTask[], t: ExportTask, hasMore: boolean): ExportTask[] | null {
  const i = list.findIndex((x) => x.id === t.id)
  if (i >= 0) {
    const copy = list.slice()
    copy[i] = t
    return copy
  }
  const last = list[list.length - 1]
  if (hasMore && last && newerFirst(t, last) > 0) return null
  const at = list.findIndex((x) => newerFirst(t, x) < 0)
  const copy = list.slice()
  copy.splice(at < 0 ? copy.length : at, 0, t)
  return copy
}

/** 按并发上限跑完一组异步任务。 */
export async function pool<T>(items: T[], limit: number, fn: (item: T) => Promise<void>) {
  let next = 0
  const workers = Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (next < items.length) await fn(items[next++]!)
  })
  await Promise.all(workers)
}

// ---------- 交付后变更什么时候重取（规则是审查第 1 轮总控定的） ----------

/** 对话框：最后一条事件过去多久再重取。 */
export const CHANGES_DEBOUNCE_MS = 400
/** 对话框：标成过时后最多等多久（连续的事件不会让它一直推迟）。 */
export const CHANGES_MAX_WAIT_MS = 1500
/** 对话框：两轮之间至少隔多久。 */
export const CHANGES_FAST_MIN_INTERVAL_MS = 2000
/** 列表行：离上次取过至少多久才重取（总控定的 20 秒）。 */
export const CHANGES_ROW_MIN_INTERVAL_MS = 20_000

/** 一个任务的计数现在的样子（ChangesEntry 里排期要用的几项）。 */
export interface ChangesTiming {
  state: 'loading' | 'ready' | 'error'
  stale: boolean
  fetchedAt: number
  staleAt: number
  retryAt: number
}

export interface ChangesClock {
  now: number
  /** 回到前台：过时、出错的都马上取（不受间隔限制）。 */
  catchUp: boolean
  /** 对话框开着、或者这个任务自己有事件：按对话框的速度。 */
  fast: boolean
  /** 最近一条作废事件的时间。 */
  lastEventAt: number
  /** 上一轮对话框速度的重取开始的时间。 */
  lastFastRoundAt: number
}

/**
 * 这个要用的任务什么时候该取（null：现在不用取）：没取过的马上取；取失败的按退避时间（回到前台时马上）；过时的，对话框
 * 去抖（最后一条事件后 400 ms、标成过时后最多 1.5 秒，两轮至少隔 2 秒），列表行离上次取过至少 20 秒。
 */
export function changesDueAt(e: ChangesTiming | undefined, c: ChangesClock): number | null {
  if (!e) return c.now
  if (e.state === 'loading') return null
  if (e.state === 'error') return c.catchUp ? c.now : e.retryAt
  if (!e.stale) return null
  if (c.catchUp) return c.now
  if (c.fast) {
    const debounced = Math.min(c.lastEventAt + CHANGES_DEBOUNCE_MS, e.staleAt + CHANGES_MAX_WAIT_MS)
    return Math.max(debounced, c.lastFastRoundAt + CHANGES_FAST_MIN_INTERVAL_MS)
  }
  return Math.max(e.fetchedAt + CHANGES_ROW_MIN_INTERVAL_MS, e.staleAt + CHANGES_DEBOUNCE_MS)
}
