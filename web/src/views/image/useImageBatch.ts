// 图像处理页的批次状态（M12-4，client/BRIDGE.md"自动检测、批量处理"）：进入页面、换项目时取
// `imageedit_batch_status {projectId, pages: true}`（这个服务器上这个项目最近开始的一批），之后跟着事件 `imageedit:batch` 更新：
// 批次本身（state、counts）和变了的那一页。别的项目的事件不管；来了一批新的（batch_id 不同）就重新取一次带页的状态。
//
// - support：checking → ok；客户端没有这些命令（M12-2、M12-3 的客户端）→ unsupported（页面提示升级客户端）。
// - 每页处理完（done）、撤销完（undo done）：攒一会儿（最多 800 毫秒）一起交给 onPagesChanged，页面据此重取这几页的图片信息
//   （封面、版本号），不每页一请求。
// - 暂停、继续、重试失败的、撤销、开始：调命令，用返回的状态更新；正在调时 acting 是哪一个。

import { onScopeDispose, ref, shallowReactive, watch } from 'vue'

import {
  type BatchEvent,
  type BatchOps,
  type BatchPage,
  type BatchStatus,
  batchErrorText,
  batchPause,
  batchResume,
  batchStart,
  batchStatus,
  batchUndo,
  isUnsupported,
  onBatchEvent,
} from '@/lib/imagebatch'

export type BatchAction = 'start' | 'pause' | 'resume' | 'retry' | 'undo'

/** 页的变化攒这么久再交给页面。 */
const CHANGED_FLUSH_MS = 800

export function useImageBatch(opts: { projectId: () => string | null; enabled: boolean; onPagesChanged?: (fileIds: string[]) => void }) {
  const support = ref<'checking' | 'ok' | 'unsupported' | 'off'>(opts.enabled ? 'checking' : 'off')
  const status = ref<BatchStatus | null>(null)
  /** 这一批的页：file_id → 页。 */
  const pages = shallowReactive(new Map<string, BatchPage>())
  /** 页的顺序（开始时 fileIds 的顺序）。 */
  const order = ref<string[]>([])
  const loadError = ref<string | null>(null)
  const acting = ref<BatchAction | null>(null)

  let seq = 0
  let loading = false
  let eventsWhileLoading = false

  function setStatus(s: BatchStatus | null, withPages: boolean) {
    if (!s) {
      status.value = null
      pages.clear()
      order.value = []
      return
    }
    const { pages: list, ...rest } = s
    status.value = rest
    if (withPages && list) {
      pages.clear()
      for (const p of list) pages.set(p.file_id, p)
      order.value = list.map((p) => p.file_id)
    }
  }

  async function reload() {
    const pid = opts.projectId()
    if (!opts.enabled || !pid) {
      setStatus(null, true)
      return
    }
    const my = ++seq
    loading = true
    eventsWhileLoading = false
    try {
      const s = await batchStatus(pid, true)
      if (my !== seq) return
      support.value = 'ok'
      loadError.value = null
      setStatus(s, true)
    } catch (e) {
      if (my !== seq) return
      if (isUnsupported(e)) support.value = 'unsupported'
      else {
        support.value = 'ok'
        loadError.value = `读本机的批量记录失败：${batchErrorText(e)}`
      }
    } finally {
      if (my === seq) {
        loading = false
        // 取的时候来过事件：取到的可能比事件旧，再取一次。
        if (eventsWhileLoading) void reload()
      }
    }
  }

  // ---------- 事件 ----------

  const changed = new Set<string>()
  let changedTimer: ReturnType<typeof setTimeout> | null = null
  function noteChanged(id: string) {
    changed.add(id)
    changedTimer ??= setTimeout(() => {
      changedTimer = null
      const ids = [...changed]
      changed.clear()
      if (ids.length) opts.onPagesChanged?.(ids)
    }, CHANGED_FLUSH_MS)
  }

  function onEvent(e: BatchEvent) {
    const pid = opts.projectId()
    if (!e?.batch || e.batch.project_id !== pid) return
    if (loading) eventsWhileLoading = true
    const cur = status.value
    if (!cur || cur.batch_id !== e.batch.batch_id) {
      // 来了一批新的（或之前没有）：旧的批次的迟到事件不管。
      if (!cur || e.batch.created_at >= cur.created_at) void reload()
      return
    }
    setStatus(e.batch, false)
    const p = e.page
    if (p) {
      const old = pages.get(p.file_id)
      if (!old || p.updated_at >= old.updated_at) pages.set(p.file_id, p)
      if (!old) order.value = [...order.value, p.file_id]
      if ((p.state === 'done' && old?.state !== 'done') || (p.undo === 'done' && old?.undo !== 'done')) noteChanged(p.file_id)
    }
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
      if (s && s.batch_id === status.value?.batch_id) setStatus(s, !!s.pages)
      return s
    } finally {
      acting.value = null
    }
  }

  /** 开始一批：成功后取一次带页的状态（每页从 pending 开始）。 */
  async function start(args: { projectId: string; label: string; fileIds: string[]; ops: BatchOps }) {
    const s = await act('start', () => batchStart(args))
    setStatus(s, !!s.pages)
    if (!s.pages) {
      pages.clear()
      for (const id of args.fileIds) pages.set(id, emptyPage(id))
      order.value = [...args.fileIds]
    }
    void reload()
    return s
  }

  function need(): string {
    const id = status.value?.batch_id
    if (!id) throw new Error('没有批次')
    return id
  }

  return {
    support,
    status,
    pages,
    order,
    loadError,
    acting,
    reload,
    start,
    pause: () => act('pause', () => batchPause(need())),
    resume: () => act('resume', () => batchResume(need())),
    retryFailed: () => act('retry', () => batchResume(need(), true)),
    undo: () => act('undo', () => batchUndo(need())),
  }
}

function emptyPage(fileId: string): BatchPage {
  return { file_id: fileId, state: 'pending', before: null, after: null, settings: null, reason: null, error: null, undo: null, updated_at: 0 }
}

export type ImageBatch = ReturnType<typeof useImageBatch>
