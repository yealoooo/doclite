// 导出任务"交付后变更 n"的按需计数（useExportTasks 建，导出页的行和 TaskChangesDialog 用）。列表接口不带，每个任务单算
// 一次约 130 ms，所以：
// - 只对"要用的" done 任务调 `/changes`：行在可视区里（`want(id, 'row')`），或者对话框开着（`want(id, 'dialog')`）。
//   结果缓存；
// - 项目里有 `files.changed`、`catalog.changed` 时，缓存标成"可能过时"（`stale`）：对话框开着的那个去抖后重取，"3 秒内出现"
//   靠它；列表行离上次取过至少 20 秒才重取（看得到的才取），行上标"可能已过时"（排期规则见 export-tasks.ts 的 changesDueAt）；
// - 这个任务自己的事件（`export.changed`）按对话框的速度重取；
// - 取失败的保留旧值、行上标出来，按退避重试（5、15、30 秒），进入可视区、打开对话框、回到前台时马上重试；错误不弹提示；
// - 标签页在后台时暂停所有重取，回到前台时补取一次（不受 20 秒限制）。
// 同时最多一轮、每轮最多 2 个并发。

import { reactive, ref, watch } from 'vue'

import { getExportTaskChanges } from '@/api/export'
import { errorMessage, HANDLE_ALL } from '@/api/http'
import type { ExportChanges } from '@/api/types'

import { changesDueAt, pool } from './export-tasks'

export interface ChangesEntry {
  /** 最近一次取到的（取失败、过时的时候也保留）。 */
  data: ExportChanges | null
  /** loading：取着；ready：取到了；error：最近一次取失败了（data 可能是旧的）。 */
  state: 'loading' | 'ready' | 'error'
  /** 项目里有了变化，data 可能已过时，等重取。 */
  stale: boolean
  error: string
  /** 最近一次取（成功或失败）结束的时间。 */
  fetchedAt: number
  /** 标成过时的时间。 */
  staleAt: number
  /** 这个任务自己有事件：按对话框的速度重取。 */
  urgent: boolean
  /** 连续失败次数（成功清零）和下次重试的时间。 */
  failures: number
  retryAt: number
}

/** 取失败后的重试间隔。 */
const CHANGES_RETRY_MS = [5000, 15_000, 30_000]
const CHANGES_CONCURRENCY = 2

interface Want {
  rows: number
  dialog: number
}

export function useChangeCounts(projectId: () => string | null, pageVisible: { value: boolean }) {
  const entries = reactive(new Map<string, ChangesEntry>())
  /** 要用的任务：行在可视区里、对话框开着（引用计数，同一个任务可能同时被行和对话框用）。 */
  const wanted = new Map<string, Want>()
  let timer: ReturnType<typeof setTimeout> | null = null
  /** 最近一条作废事件的时间（对话框的去抖）。 */
  let lastEventAt = 0
  /** 上一轮对话框速度的重取开始的时间。 */
  let lastFastRoundAt = 0
  /** 回到前台：下一轮把过时、出错的都取一次（不受间隔限制）。 */
  let catchUp = false
  let running = false
  /** 代次：clear 时加一，之前在途的结果不用（只比较、不在发请求时加，不是 latestOnly 的"只认最后一次"）。 */
  let gen = 0
  let alive = true
  /** 测试用：总共发了几次 /changes。 */
  const requests = ref(0)

  function fast(id: string): boolean {
    return (wanted.get(id)?.dialog ?? 0) > 0 || !!entries.get(id)?.urgent
  }

  function dueAt(id: string, now: number): number | null {
    return changesDueAt(entries.get(id), { now, catchUp, fast: fast(id), lastEventAt, lastFastRoundAt })
  }

  function reschedule() {
    if (timer) clearTimeout(timer)
    timer = null
    if (!alive || running || !pageVisible.value) return
    const now = Date.now()
    let next = Infinity
    for (const id of wanted.keys()) {
      const d = dueAt(id, now)
      if (d !== null) next = Math.min(next, d)
    }
    if (next < Infinity) timer = setTimeout(() => void run(), Math.max(30, next - now))
  }

  /** 开始用这个任务的计数（行进入可视区、对话框打开）。取失败过的马上重试。返回释放函数。 */
  function want(id: string, kind: 'row' | 'dialog'): () => void {
    const w = wanted.get(id) ?? { rows: 0, dialog: 0 }
    if (kind === 'dialog') w.dialog++
    else w.rows++
    wanted.set(id, w)
    const e = entries.get(id)
    if (e?.state === 'error') e.retryAt = Date.now()
    reschedule()
    let released = false
    return () => {
      if (released) return
      released = true
      const cur = wanted.get(id)
      if (!cur) return
      if (kind === 'dialog') cur.dialog--
      else cur.rows--
      if (cur.dialog <= 0 && cur.rows <= 0) wanted.delete(id)
      reschedule()
    }
  }

  /**
   * 标成"可能过时"：给了 ids 只标这些（这个任务自己的事件，`urgent`：按对话框的速度重取），不给是全部
   * （files.changed、catalog.changed、重连）。
   */
  function invalidate(ids?: Iterable<string>, urgent = false) {
    const now = Date.now()
    lastEventAt = now
    for (const id of ids ?? [...entries.keys()]) {
      const e = entries.get(id)
      if (!e) continue
      if (!e.stale) {
        e.stale = true
        e.staleAt = now
      }
      if (urgent) e.urgent = true
    }
    reschedule()
  }

  /** 对话框里的"刷新"：马上重取。 */
  function reload(id: string) {
    const e = entries.get(id)
    if (e?.state === 'loading') return
    void fetchOne(id).finally(reschedule)
  }

  async function fetchOne(id: string) {
    const my = gen
    let e = entries.get(id)
    if (!e) {
      e = { data: null, state: 'loading', stale: false, error: '', fetchedAt: 0, staleAt: 0, urgent: false, failures: 0, retryAt: 0 }
      entries.set(id, e)
    } else {
      // 取的过程中又被标成过时的，回来之后仍是过时，下一轮再取。
      e.state = 'loading'
      e.stale = false
      e.urgent = false
    }
    requests.value++
    try {
      const data = await getExportTaskChanges(id, HANDLE_ALL)
      if (my !== gen) return
      const cur = entries.get(id)!
      cur.data = data
      cur.state = 'ready'
      cur.error = ''
      cur.failures = 0
      cur.fetchedAt = Date.now()
    } catch (err) {
      if (my !== gen) return
      const cur = entries.get(id)!
      cur.state = 'error'
      cur.error = errorMessage(err)
      cur.failures++
      cur.fetchedAt = Date.now()
      cur.retryAt = cur.fetchedAt + CHANGES_RETRY_MS[Math.min(cur.failures, CHANGES_RETRY_MS.length) - 1]!
    }
  }

  async function run() {
    timer = null
    if (running || !alive || !pageVisible.value || !projectId()) return
    const now = Date.now()
    const ids = [...wanted.keys()].filter((id) => {
      const d = dueAt(id, now)
      return d !== null && d <= now
    })
    catchUp = false
    if (!ids.length) return reschedule()
    if (ids.some(fast)) lastFastRoundAt = now
    running = true
    const my = gen
    try {
      await pool(ids, CHANGES_CONCURRENCY, fetchOne)
    } finally {
      if (my === gen) {
        running = false
        reschedule()
      }
    }
  }

  // 后台暂停（reschedule 不安排），回到前台补取一次。
  watch(
    () => pageVisible.value,
    (v) => {
      if (v) {
        catchUp = true
        reschedule()
      } else if (timer) {
        clearTimeout(timer)
        timer = null
      }
    },
  )

  function clear() {
    gen++
    entries.clear()
    if (timer) clearTimeout(timer)
    timer = null
    running = false
    catchUp = false
  }

  function dispose() {
    alive = false
    clear()
  }

  return { entries, want, invalidate, reload, clear, dispose, requests }
}
