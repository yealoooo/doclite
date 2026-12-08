import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/api/http'
import type { ExportTask } from '@/api/types'
import { api } from '@/test/request'

import { useExportTasks } from './useExportTasks'

vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const task = (id: string, at = '2026-01-01T00:00:00Z', over: Partial<ExportTask> = {}) =>
  ({ id, project_id: 'p1', created_at: at, status: 'running', ...over }) as ExportTask

/** 一个可以手动回答的请求。 */
function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

describe('useExportTasks', () => {
  beforeEach(() => {
    api.reset()
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('fetches a changed task at most once a second', async () => {
    const list = useExportTasks(() => 'p1')
    api.on('GET /api/export-tasks/t1', () => task('t1'))
    list.refreshTasks(['t1'])
    await vi.advanceTimersByTimeAsync(100)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(1)
    list.refreshTasks(['t1'])
    list.refreshTasks(['t1'])
    await vi.advanceTimersByTimeAsync(500)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(600)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(2)
    expect(list.tasks.value.map((t) => t.id)).toEqual(['t1'])
    list.dispose()
  })

  it('retries a failed fetch with backoff and drops a deleted task', async () => {
    const list = useExportTasks(() => 'p1')
    api.on('GET /api/projects/p1/export-tasks', () => ({ items: [task('t1')], next_cursor: null }))
    await list.load()
    api.on('GET /api/export-tasks/t1', () => {
      throw new Error('502')
    })
    list.refreshTasks(['t1'])
    await vi.advanceTimersByTimeAsync(100)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1900)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(200)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(2)
    api.on('GET /api/export-tasks/t1', () => {
      throw new ApiError(404, 'not_found', '没有这个任务')
    })
    await vi.advanceTimersByTimeAsync(5000)
    expect(api.calls('GET /api/export-tasks/t1')).toHaveLength(3)
    expect(list.tasks.value).toEqual([])
    list.dispose()
  })

  it('keeps a task fetched after the list request was sent', async () => {
    const list = useExportTasks(() => 'p1')
    const reply = deferred<unknown>()
    api.on('GET /api/projects/p1/export-tasks', () => reply.promise)
    const loading = list.load()
    await vi.advanceTimersByTimeAsync(10)
    api.on('GET /api/export-tasks/t1', () => task('t1', '2026-01-01T00:00:00Z', { status: 'done' }))
    api.on('GET /api/export-tasks/t9', () => task('t9', '2026-01-09T00:00:00Z'))
    list.refreshTasks(['t1', 't9'])
    await vi.advanceTimersByTimeAsync(100)
    reply.resolve({ items: [task('t1')], next_cursor: null })
    await loading
    expect(list.tasks.value.map((t) => [t.id, t.status])).toEqual([
      ['t9', 'running'],
      ['t1', 'done'],
    ])
    list.dispose()
  })

  it('drops a "load more" answer from before a project switch', async () => {
    let pid = 'p1'
    const list = useExportTasks(() => pid)
    api.on('GET /api/projects/p1/export-tasks', () => ({ items: [task('t1')], next_cursor: 'c1' }))
    await list.load()
    const more = deferred<unknown>()
    api.on('GET /api/projects/p1/export-tasks', () => more.promise)
    const loadingMore = list.loadMore()
    pid = 'p2'
    list.reset()
    more.resolve({ items: [task('t0')], next_cursor: null })
    await loadingMore
    expect(list.tasks.value).toEqual([])
    expect(list.loadingMore.value).toBe(false)
    list.dispose()
  })
})
