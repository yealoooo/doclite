// 导出页的数据：任务列表、按事件只重拉变了的任务、"交付后变更 n"的按需计数（useChangeCounts）、条目范围的第一件档号
// （useFirstItemLabels）。
//
// - **列表**：`GET /api/projects/{pid}/export-tasks`，最新的在前，keyset 分页（每页 50，滚到底加载更多）。
// - **按任务重拉**（`export.changed {task_ids}`）：只取这些任务（`GET /api/export-tasks/{id}`）。同时最多一轮，跑的过程中
//   新来的 id 并到下一轮；同一个任务一秒最多取一次（进度事件每秒最多一次，再多也只是重复）。不认识的任务（别的窗口
//   刚建的）按建立时间插进列表。
//   - 取失败（不是 404）的放回去按退避重试：2、5、10 秒，最多 3 次；错误不弹提示。
//   - 和整页重新加载的先后：列表响应回来时，比列表请求晚发出的单个结果优先，不在响应里的（列表请求
//     之后才建的）插回去；比最近一次已应用的列表请求发出得早的单个结果不再用（列表更新）。
// - 交付后变更 n、条目范围的标题：见 useChangeCounts.ts、useFirstItemLabels.ts。

import { useDocumentVisibility } from '@vueuse/core'
import { computed, ref } from 'vue'

import { getExportTask, listExportTasks, MAX_TASKS_PAGE } from '@/api/export'
import { errorMessage, HANDLE_ALL, isApiError } from '@/api/http'
import type { ExportTask } from '@/api/types'
import { latestOnly } from '@/lib/latest-only'

import { pool, upsertTask } from './export-tasks'
import { useChangeCounts } from './useChangeCounts'
import { useFirstItemLabels } from './useFirstItemLabels'

const PAGE_SIZE = 50
/** 同一个任务两次重拉之间至少隔多久。 */
const TASK_MIN_INTERVAL_MS = 1000
/** 单个任务重拉失败后的重试间隔（最多这么多次）。 */
const TASK_RETRY_MS = [2000, 5000, 10_000]
/** 一轮里同时最多取几个任务。 */
const TASK_CONCURRENCY = 4

export function useExportTasks(projectId: () => string | null) {
  const tasks = ref<ExportTask[]>([])
  const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const error = ref('')
  const nextCursor = ref<string | null>(null)
  const loadingMore = ref(false)
  const loadMoreError = ref<string | null>(null)
  /** 列表请求：换项目、整页重新加载时之前在途的作废（"加载更多"跟着发出时的那一次列表）。 */
  const listReq = latestOnly()
  let listIsCurrent = listReq.next()
  let alive = true
  // 标签页在前台：切到后台时暂停按事件的重取，回到前台时补取一次。
  const visibility = useDocumentVisibility()
  const pageVisible = computed(() => visibility.value !== 'hidden')

  /** 单个取回来的任务和发出请求的时间（整页重新加载时，比列表请求晚发出的以它为准）。 */
  const fetched = new Map<string, { task: ExportTask; startedAt: number }>()
  /** 最近一次已应用的列表请求是什么时候发出的。 */
  let appliedListAt = 0

  // 按任务重拉的状态（下面用）。
  const pending = new Set<string>()
  const lastFetch = new Map<string, number>()
  const retries = new Map<string, { n: number; at: number }>()
  let timer: ReturnType<typeof setTimeout> | null = null
  let running = false

  function reset() {
    listIsCurrent = listReq.next()
    tasks.value = []
    nextCursor.value = null
    loadingMore.value = false
    state.value = 'idle'
    error.value = ''
    loadMoreError.value = null
    pending.clear()
    lastFetch.clear()
    retries.clear()
    fetched.clear()
    appliedListAt = 0
    if (timer) clearTimeout(timer)
    timer = null
  }

  /** 第一页（整页重新加载时，取回已经加载过的个数，最多 200）。 */
  async function load(): Promise<void> {
    const pid = projectId()
    if (!pid) {
      reset()
      return
    }
    const isLatest = (listIsCurrent = listReq.next())
    if (!tasks.value.length) state.value = 'loading'
    const startedAt = Date.now()
    const limit = Math.min(MAX_TASKS_PAGE, Math.max(PAGE_SIZE, tasks.value.length))
    try {
      const res = await listExportTasks(pid, { limit }, HANDLE_ALL)
      if (!isLatest() || !alive) return
      appliedListAt = startedAt
      const inResponse = new Set(res.items.map((t) => t.id))
      tasks.value = res.items.map((t) => {
        const f = fetched.get(t.id)
        return f && f.startedAt > startedAt ? f.task : t
      })
      nextCursor.value = res.next_cursor
      loadMoreError.value = null
      state.value = 'ready'
      error.value = ''
      // 列表请求发出之后才建的（单个取回来的），响应里没有：插回去。
      for (const [id, f] of fetched) {
        if (!inResponse.has(id) && f.startedAt > startedAt && f.task.project_id === pid) upsert(f.task)
      }
    } catch (e) {
      if (!isLatest() || !alive) return
      error.value = errorMessage(e)
      if (!tasks.value.length) state.value = 'error'
    }
  }

  async function loadMore() {
    const pid = projectId()
    const cursor = nextCursor.value
    if (!pid || !cursor || loadingMore.value) return
    const isCurrent = listIsCurrent
    loadingMore.value = true
    try {
      const res = await listExportTasks(pid, { limit: PAGE_SIZE, cursor }, HANDLE_ALL)
      if (!isCurrent() || !alive) return
      const have = new Set(tasks.value.map((t) => t.id))
      tasks.value = [...tasks.value, ...res.items.filter((t) => !have.has(t.id))]
      nextCursor.value = res.next_cursor
      loadMoreError.value = null
    } catch (e) {
      if (isCurrent()) loadMoreError.value = errorMessage(e)
    } finally {
      if (isCurrent()) loadingMore.value = false
    }
  }

  /** 用接口返回的任务更新列表（建任务、取消的响应、单个重拉）。 */
  function upsert(t: ExportTask) {
    if (t.project_id !== projectId()) return
    // 不认识的（别的窗口刚建的）按建立时间插进去；比已加载的都早而后面还有没加载的，等"加载更多"。
    const next = upsertTask(tasks.value, t, !!nextCursor.value)
    if (next) tasks.value = next
  }

  function remove(id: string) {
    tasks.value = tasks.value.filter((t) => t.id !== id)
  }

  // ---------- 按任务重拉（export.changed） ----------

  function refreshTasks(ids: Iterable<string>) {
    for (const id of ids) pending.add(id)
    schedule(100)
  }

  function dueAt(id: string): number {
    return Math.max((lastFetch.get(id) ?? 0) + TASK_MIN_INTERVAL_MS, retries.get(id)?.at ?? 0)
  }

  function schedule(delay: number) {
    if (timer || running || !pending.size) return
    timer = setTimeout(() => void runRound(), delay)
  }

  async function runRound() {
    timer = null
    if (running) return
    const pid = projectId()
    if (!pid || !alive) {
      pending.clear()
      return
    }
    const now = Date.now()
    const ready = [...pending].filter((id) => dueAt(id) <= now)
    if (!ready.length) {
      const soonest = Math.min(...[...pending].map(dueAt))
      if (soonest < Infinity) timer = setTimeout(() => void runRound(), Math.max(50, soonest - now))
      return
    }
    ready.forEach((id) => pending.delete(id))
    running = true
    try {
      await pool(ready, TASK_CONCURRENCY, async (id) => {
        const startedAt = Date.now()
        lastFetch.set(id, startedAt)
        try {
          const t = await getExportTask(id, HANDLE_ALL)
          if (!alive || projectId() !== pid) return
          retries.delete(id)
          // 比已经用上的列表请求还早发出的，列表里的更新，不用它。
          if (startedAt < appliedListAt) return
          fetched.set(id, { task: t, startedAt })
          upsert(t)
        } catch (e) {
          if (!alive || projectId() !== pid) return
          if (isApiError(e, 'not_found')) {
            retries.delete(id)
            remove(id)
            return
          }
          // 网关抖动、server 重启：退避后再取，最多 3 次；再不行等下一条事件或重连时的整页刷新。
          const r = retries.get(id) ?? { n: 0, at: 0 }
          if (r.n < TASK_RETRY_MS.length) {
            retries.set(id, { n: r.n + 1, at: Date.now() + TASK_RETRY_MS[r.n]! })
            pending.add(id)
          } else retries.delete(id)
        }
      })
    } finally {
      running = false
      if (alive && pending.size) {
        const soonest = Math.min(...[...pending].map(dueAt))
        schedule(Math.max(100, soonest - Date.now()))
      }
    }
  }

  function dispose() {
    alive = false
    listReq.cancel()
    if (timer) clearTimeout(timer)
    timer = null
    changes.dispose()
    labels.dispose()
  }

  const changes = useChangeCounts(projectId, pageVisible)
  const labels = useFirstItemLabels(projectId)

  return {
    tasks,
    state,
    error,
    nextCursor,
    loadingMore,
    loadMoreError,
    pageVisible,
    load,
    loadMore,
    reset: () => {
      reset()
      changes.clear()
      labels.clear()
    },
    upsert,
    refreshTasks,
    changes,
    labels,
    dispose,
  }
}
