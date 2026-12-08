import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { type EffectScope, effectScope, ref } from 'vue'

import type { BatchPage, BatchStatus } from '@/lib/image-batch'
import { shell } from '@/test/wails'

import { useImageBatch } from './useImageBatch'

vi.mock('@/lib/wails', () => import('@/test/wails'))

function status(batch_id: string, project_id = 'p1', pages?: BatchPage[]): BatchStatus {
  const counts = { total: 1, pending: 1, processing: 0, done: 0, skipped: 0, failed: 0, undo_done: 0, undo_skipped: 0, undo_failed: 0 }
  return { batch_id, project_id, label: '', dest: { type: 'inplace' }, state: 'running', paused_reason: null, counts, created_at: 0, finished_at: null, undone_at: null, ...(pages ? { pages } : {}) }
}

function page(file_id: string, state: BatchPage['state'], updated_at: number): BatchPage {
  return { file_id, local_id: null, name: null, state, before: null, after: null, output: null, reason: null, error: null, undo: null, updated_at }
}

function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

let scope: EffectScope
beforeEach(() => {
  vi.useFakeTimers()
  shell.reset()
  scope = effectScope()
})
afterEach(() => {
  scope.stop()
  vi.useRealTimers()
})

describe('useImageBatch', () => {
  it('keeps the status of the project chosen last', async () => {
    const slow = deferred<BatchStatus>()
    shell.handle('imageedit_batch_status', (a) => (a.projectId === 'p1' ? slow.promise : status(`${a.projectId}-${a.inplaceOnly ? 'recent' : 'live'}`, 'p2')))
    const pid = ref('p1')
    const b = scope.run(() => useImageBatch({ projectId: () => pid.value, enabled: true }))!
    pid.value = 'p2'
    await flushPromises()
    slow.resolve(status('old'))
    await flushPromises()
    expect(b.live.status.value?.batch_id).toBe('p2-live')
    expect(b.recent.status.value?.batch_id).toBe('p2-recent')
  })

  it('loads again when an event came in while loading (the answer may be older than the event)', async () => {
    let answer: Promise<BatchStatus> | BatchStatus = status('b1')
    shell.handle('imageedit_batch_status', () => answer)
    const b = scope.run(() => useImageBatch({ projectId: () => 'p1', enabled: true }))!
    await flushPromises()
    const gate = deferred<BatchStatus>()
    answer = gate.promise
    void b.reload()
    shell.emit('imageedit:batch', { batch: { ...status('b1'), state: 'paused' }, page: null })
    answer = { ...status('b1'), state: 'paused' }
    gate.resolve(status('b1'))
    await flushPromises()
    expect(b.live.status.value?.state).toBe('paused')
    expect(shell.argsOf('imageedit_batch_status')).toHaveLength(6)
  })

  it('hands finished pages to the page in one go', async () => {
    shell.handle('imageedit_batch_status', (a) => (a.inplaceOnly ? null : status('b1', 'p1', [page('f1', 'pending', 0), page('f2', 'pending', 0)])))
    const onPagesChanged = vi.fn()
    const b = scope.run(() => useImageBatch({ projectId: () => 'p1', enabled: true, onPagesChanged }))!
    await flushPromises()
    shell.emit('imageedit:batch', { batch: status('b1'), page: page('f1', 'done', 2) })
    shell.emit('imageedit:batch', { batch: status('b1'), page: page('f1', 'processing', 1) })
    shell.emit('imageedit:batch', { batch: status('b1'), page: page('f2', 'done', 2) })
    expect(b.live.pages.get('f1')?.state).toBe('done')
    expect(onPagesChanged).not.toHaveBeenCalled()
    await vi.runAllTimersAsync()
    expect(onPagesChanged).toHaveBeenCalledOnce()
    expect(onPagesChanged.mock.calls[0]![0].map((p: BatchPage) => p.file_id)).toEqual(['f1', 'f2'])
  })
})
