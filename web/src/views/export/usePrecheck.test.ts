import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'

import type { ExportPrecheck, ExportPrecheckBody } from '@/api/types'

import { EVENT_PRECHECK_MIN_INTERVAL_MS, PRECHECK_DEBOUNCE_MS, usePrecheck } from './usePrecheck'

const result = (n: number) => ({ ready_item_count: n }) as ExportPrecheck

function setup() {
  const ids = ref<string[]>(['c1'])
  const visible = ref(true)
  const token = ref(0)
  const replies: { body: ExportPrecheckBody; resolve: (p: ExportPrecheck) => void; reject: (e: unknown) => void }[] = []
  const fetch = vi.fn(
    (body: ExportPrecheckBody) => new Promise<ExportPrecheck>((resolve, reject) => replies.push({ body, resolve, reject })),
  )
  const scope = effectScope()
  const p = scope.run(() =>
    usePrecheck({
      body: () => (ids.value.length ? { scope_type: 'category', scope_ids: ids.value, export_format: 'pdf' } : null),
      fetch,
      pageVisible: () => visible.value,
      refreshToken: () => token.value,
    }),
  )!
  return { p, ids, visible, token, fetch, replies, scope }
}

describe('usePrecheck', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('prechecks once after the input settles and uses only the latest answer', async () => {
    const { p, ids, fetch, replies } = setup()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    expect(fetch).toHaveBeenCalledOnce()
    ids.value = ['c2']
    await nextTick()
    expect(p.fresh.value).toBe(false)
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    replies[1]!.resolve(result(2))
    replies[0]!.resolve(result(1))
    await vi.advanceTimersByTimeAsync(0)
    expect(p.precheck.value?.ready_item_count).toBe(2)
    expect(p.fresh.value).toBe(true)
  })

  it('reruns quietly on project changes, at most every 20 s, keeping the result', async () => {
    const { p, token, fetch, replies } = setup()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    replies[0]!.resolve(result(1))
    await vi.advanceTimersByTimeAsync(0)
    token.value++
    await nextTick()
    await vi.advanceTimersByTimeAsync(EVENT_PRECHECK_MIN_INTERVAL_MS - 1000)
    expect(fetch).toHaveBeenCalledOnce()
    await vi.advanceTimersByTimeAsync(1000)
    expect(fetch).toHaveBeenCalledTimes(2)
    expect([p.refreshing.value, p.fresh.value, p.state.value]).toEqual([true, true, 'ready'])
    replies[1]!.reject(new Error('502'))
    await vi.advanceTimersByTimeAsync(0)
    expect(p.precheck.value?.ready_item_count).toBe(1)
    expect(p.refreshError.value).not.toBe('')
  })

  it('waits for the page to be visible, then catches up at once', async () => {
    const { token, visible, fetch, replies } = setup()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    replies[0]!.resolve(result(1))
    await vi.advanceTimersByTimeAsync(0)
    visible.value = false
    await nextTick()
    token.value++
    await nextTick()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(fetch).toHaveBeenCalledOnce()
    visible.value = true
    await nextTick()
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('clears the result when the scope becomes empty', async () => {
    const { p, ids, replies } = setup()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    replies[0]!.resolve(result(1))
    await vi.advanceTimersByTimeAsync(0)
    ids.value = []
    await nextTick()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    expect([p.precheck.value, p.state.value]).toEqual([null, 'idle'])
  })

  it('takes a 409 precheck only for the same input', async () => {
    const { p, ids } = setup()
    const key = p.bodyKey.value
    p.accept(result(5), key)
    expect([p.state.value, p.fresh.value]).toEqual(['ready', true])
    ids.value = ['c9']
    p.accept(result(6), key)
    expect(p.precheck.value?.ready_item_count).toBe(5)
  })

  it('drops answers after it is disposed', async () => {
    const { p, scope, replies } = setup()
    await vi.advanceTimersByTimeAsync(PRECHECK_DEBOUNCE_MS)
    scope.stop()
    replies[0]!.resolve(result(1))
    await vi.advanceTimersByTimeAsync(0)
    expect(p.precheck.value).toBeNull()
  })
})
