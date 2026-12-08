import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'

import type { ExportChanges } from '@/api/types'
import { api } from '@/test/request'

import { useChangeCounts } from './useChangeCounts'

vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const CHANGES = (id: string) => `GET /api/export-tasks/${id}/changes`

function setup() {
  const visible = ref(true)
  const scope = effectScope()
  const c = scope.run(() => useChangeCounts(() => 'p1', visible))!
  api.on(CHANGES('t1'), () => ({ changed_count: 1 }) as ExportChanges)
  return { c, visible, scope, calls: () => api.calls(CHANGES('t1')).length }
}

describe('useChangeCounts', () => {
  beforeEach(() => {
    api.reset()
    vi.useFakeTimers()
  })
  afterEach(() => vi.useRealTimers())

  it('fetches once a row is visible and caches the count', async () => {
    const { c, calls } = setup()
    const release = c.want('t1', 'row')
    await vi.advanceTimersByTimeAsync(50)
    expect(calls()).toBe(1)
    expect(c.entries.get('t1')?.state).toBe('ready')
    release()
    c.want('t1', 'row')
    await vi.advanceTimersByTimeAsync(1000)
    expect(calls()).toBe(1)
    c.dispose()
  })

  it('refetches a stale row only 20 s after the last fetch', async () => {
    const { c, calls } = setup()
    c.want('t1', 'row')
    await vi.advanceTimersByTimeAsync(50)
    c.invalidate()
    expect(c.entries.get('t1')?.stale).toBe(true)
    await vi.advanceTimersByTimeAsync(19_000)
    expect(calls()).toBe(1)
    await vi.advanceTimersByTimeAsync(1000)
    expect(calls()).toBe(2)
    c.dispose()
  })

  it('refetches for an open dialog 400 ms after the last event', async () => {
    const { c, calls } = setup()
    c.want('t1', 'dialog')
    await vi.advanceTimersByTimeAsync(50)
    await vi.advanceTimersByTimeAsync(2000)
    c.invalidate()
    await vi.advanceTimersByTimeAsync(300)
    c.invalidate()
    await vi.advanceTimersByTimeAsync(300)
    expect(calls()).toBe(1)
    await vi.advanceTimersByTimeAsync(150)
    expect(calls()).toBe(2)
    c.dispose()
  })

  it('pauses while the page is hidden and catches up when it is back', async () => {
    const { c, visible, calls } = setup()
    c.want('t1', 'row')
    await vi.advanceTimersByTimeAsync(50)
    visible.value = false
    await nextTick()
    c.invalidate()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(calls()).toBe(1)
    visible.value = true
    await nextTick()
    await vi.advanceTimersByTimeAsync(50)
    expect(calls()).toBe(2)
    c.dispose()
  })

  it('keeps the old count on failure and retries after 5 s', async () => {
    const { c, calls } = setup()
    c.want('t1', 'row')
    await vi.advanceTimersByTimeAsync(50)
    api.on(CHANGES('t1'), () => {
      throw new Error('502')
    })
    c.reload('t1')
    await vi.advanceTimersByTimeAsync(10)
    const e = c.entries.get('t1')!
    expect([e.state, e.data?.changed_count]).toEqual(['error', 1])
    await vi.advanceTimersByTimeAsync(4900)
    expect(calls()).toBe(2)
    await vi.advanceTimersByTimeAsync(200)
    expect(calls()).toBe(3)
    c.dispose()
  })
})
