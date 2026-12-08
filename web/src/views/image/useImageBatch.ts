// 图像处理页的批次状态（client/BRIDGE.md"图像处理的操作""自动检测、批量处理"）。两份：
// - live：这个项目最近开始的一批（不管去向），带每页的状态——工具栏的进度、暂停继续、一排缩略图上的 ✓ 和失败标记、失败重试；
// - recent：保存到原位置的最近一批（`inplaceOnly`），带每页——来源栏底部的"最近一次批量"和撤销。
// 进入页面、换项目时各取一次，之后跟着事件 `imageedit:batch` 更新（批次本身和变了的那一页）；来了一批不认识的就重新取。
// 每页处理完、撤销完：攒一会儿（最多 800 毫秒）一起交给 onPagesChanged（页面重取这几页的图片信息、预览）。

import { onScopeDispose, ref, shallowReactive, shallowRef, watch } from 'vue'

import {
  batchErrorText,
  type BatchEvent,
  type BatchPage,
  batchPageKey,
  batchPause,
  batchResume,
  batchStart,
  type BatchStatus,
  batchStatus,
  batchUndo,
  onBatchEvent,
} from '@/lib/image-batch'
import { latestOnly } from '@/lib/latest-only'

export type BatchAction = 'start' | 'pause' | 'resume' | 'retry' | 'undo'

/** 页的变化攒这么久再交给页面。 */
const CHANGED_FLUSH_MS = 800

function tracker() {
  const status = shallowRef<BatchStatus | null>(null)
  /** 这一批的页：键（file_id 或 local_id）→ 页。 */
  const pages = shallowReactive(new Map<string, BatchPage>())
  function set(s: BatchStatus | null) {
    if (!s) {
      status.value = null
      pages.clear()
      return
    }
    const { pages: list, ...rest } = s
    if (list || status.value?.batch_id !== s.batch_id) {
      pages.clear()
      for (const p of list ?? []) pages.set(batchPageKey(p), p)
    }
    status.value = rest
  }
  /** 事件：是这一批的就更新，返回这一页是不是刚做完（或刚撤销完）。 */
  function apply(e: BatchEvent): boolean {
    if (status.value?.batch_id !== e.batch.batch_id) return false
    status.value = e.batch
    const p = e.page
    if (!p) return false
    const key = batchPageKey(p)
    const old = pages.get(key)
    if (!old || p.updated_at >= old.updated_at) pages.set(key, p)
    return (p.state === 'done' && old?.state !== 'done') || (p.undo === 'done' && old?.undo !== 'done')
  }
  return { status, pages, set, apply }
}

export function useImageBatch(opts: { projectId: () => string | null; enabled: boolean; onPagesChanged?: (pages: BatchPage[]) => void }) {
  const live = tracker()
  const recent = tracker()
  const loadError = ref<string | null>(null)
  const acting = ref<BatchAction | null>(null)

  const loadReq = latestOnly()
  let loading = false
  let eventsWhileLoading = false

  async function reload() {
    const pid = opts.projectId()
    const isLatest = loadReq.next()
    if (!opts.enabled || !pid) {
      live.set(null)
      recent.set(null)
      return
    }
    loading = true
    eventsWhileLoading = false
    try {
      const [a, b] = await Promise.all([batchStatus(pid, { pages: true }), batchStatus(pid, { pages: true, inplaceOnly: true })])
      if (!isLatest()) return
      loadError.value = null
      live.set(a)
      recent.set(b)
    } catch (e) {
      if (isLatest()) loadError.value = batchErrorText(e)
    } finally {
      if (isLatest()) {
        loading = false
        // 取的时候来过事件：取到的可能比事件旧，再取一次。
        if (eventsWhileLoading) void reload()
      }
    }
  }

  // ---------- 事件 ----------

  const changed = new Map<string, BatchPage>()
  let changedTimer: ReturnType<typeof setTimeout> | null = null
  function noteChanged(p: BatchPage) {
    changed.set(batchPageKey(p), p)
    changedTimer ??= setTimeout(() => {
      changedTimer = null
      const list = [...changed.values()]
      changed.clear()
      if (list.length) opts.onPagesChanged?.(list)
    }, CHANGED_FLUSH_MS)
  }

  function onEvent(e: BatchEvent) {
    if (!e?.batch || e.batch.project_id !== opts.projectId()) return
    if (loading) eventsWhileLoading = true
    const known = live.status.value?.batch_id === e.batch.batch_id || recent.status.value?.batch_id === e.batch.batch_id
    if (!known) {
      void reload()
      return
    }
    const a = live.apply(e)
    const b = recent.apply(e)
    if ((a || b) && e.page) noteChanged(e.page)
  }

  let unlisten: (() => void) | null = null
  let disposed = false
  if (opts.enabled) {
    onBatchEvent(onEvent).then(
      (off) => {
        if (disposed) off()
        else unlisten = off
      },
      () => null,
    )
  }
  onScopeDispose(() => {
    disposed = true
    unlisten?.()
    if (changedTimer) clearTimeout(changedTimer)
  })

  watch(opts.projectId, () => void reload(), { immediate: true })

  // ---------- 命令 ----------

  async function act(kind: BatchAction, run: () => Promise<BatchStatus>): Promise<BatchStatus> {
    acting.value = kind
    try {
      const s = await run()
      if (live.status.value?.batch_id === s.batch_id) live.set({ ...s, pages: s.pages })
      if (recent.status.value?.batch_id === s.batch_id) recent.set({ ...s, pages: s.pages })
      return s
    } finally {
      acting.value = null
    }
  }

  /** 开始一批：成功后重新取一次带页的状态。 */
  async function start(args: Parameters<typeof batchStart>[0]) {
    const s = await act('start', () => batchStart(args))
    live.set(s)
    await reload()
    return s
  }

  function need(t: ReturnType<typeof tracker>): string {
    const id = t.status.value?.batch_id
    if (!id) throw new Error('没有批次')
    return id
  }

  return {
    live,
    recent,
    loadError,
    acting,
    reload,
    start,
    pause: () => act('pause', () => batchPause(need(live))),
    resume: () => act('resume', () => batchResume(need(live))),
    retryFailed: () => act('retry', () => batchResume(need(live), true)),
    undo: () => act('undo', () => batchUndo(need(recent))),
    /** 撤销停下了（登录失效、关过客户端）：接着撤销。 */
    resumeUndo: () => act('resume', () => batchResume(need(recent))),
  }
}

export type ImageBatch = ReturnType<typeof useImageBatch>
