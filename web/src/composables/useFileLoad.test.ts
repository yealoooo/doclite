import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'

import { FILE_LOAD_DELAY_MS, useFileLoad } from './useFileLoad'

function setup(clearErrorOnStart?: boolean) {
  const fileId = ref<string | null>('f1')
  const token = ref(0)
  const replies: { id: string; resolve: (v: string) => void; reject: (e: unknown) => void }[] = []
  const fetch = vi.fn((id: string) => new Promise<string>((resolve, reject) => replies.push({ id, resolve, reject })))
  const scope = effectScope()
  const l = scope.run(() =>
    useFileLoad({ fileId: () => fileId.value, refresh: () => token.value, fetch, errorText: () => 'boom', clearErrorOnStart }),
  )!
  return { l, fileId, token, fetch, replies, scope }
}

describe('useFileLoad', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('waits for the selection to settle and drops answers for a file no longer shown', async () => {
    const { l, fileId, fetch, replies } = setup()
    fileId.value = 'f2'
    await nextTick()
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(['f2'])
    fileId.value = 'f3'
    await nextTick()
    replies[0]!.resolve('old')
    await vi.advanceTimersByTimeAsync(0)
    expect(l.data.value).toBeNull()
    expect(l.loading.value).toBe(true)
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    replies[1]!.resolve('new')
    await vi.advanceTimersByTimeAsync(0)
    expect([l.data.value, l.loadedFor.value, l.loading.value]).toEqual(['new', 'f3', false])
  })

  it('keeps the old content while refreshing the same file, and nothing after a failure', async () => {
    const { l, token, replies } = setup()
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    replies[0]!.resolve('v1')
    await vi.advanceTimersByTimeAsync(0)
    token.value++
    await nextTick()
    expect(l.data.value).toBe('v1')
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    replies[1]!.reject(new Error('x'))
    await vi.advanceTimersByTimeAsync(0)
    expect([l.data.value, l.loadedFor.value, l.error.value]).toEqual([null, null, 'boom'])
  })

  it.each([
    [true, null],
    [false, 'boom'],
  ] as const)('clearErrorOnStart %s: error while retrying is %s', async (clear, want) => {
    const { l, token, replies } = setup(clear)
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    replies[0]!.reject(new Error('x'))
    await vi.advanceTimersByTimeAsync(0)
    token.value++
    await nextTick()
    await vi.advanceTimersByTimeAsync(FILE_LOAD_DELAY_MS)
    expect(l.error.value).toBe(want)
  })
})
