import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'

import { ApiError } from '@/api/http'
import { api } from '@/test/request'

import { DETAIL_SETTLE_MS, useReviewDetail } from './useReviewDetail'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

/** 登记一个文件的版本和审核记录；gate 给了时等它 resolve 才回答。 */
function answer(fid: string, gate?: Promise<void>) {
  api.on(`GET /api/files/${fid}/snapshots`, async () => {
    await gate
    return { snapshots: [{ snapshot_id: `${fid}-v1` }] }
  })
  api.on(`GET /api/files/${fid}/reviews`, async () => {
    await gate
    return { reviews: [] }
  })
}

const fetched = () => api.sent.filter((s) => s.key.endsWith('/snapshots')).map((s) => s.path.split('/')[3])

let scope = effectScope()
beforeEach(() => {
  vi.useFakeTimers()
  api.reset()
})
afterEach(() => {
  scope.stop()
  scope = effectScope()
  vi.useRealTimers()
})

function setup() {
  const currentId = ref<string | null>(null)
  const onGone = vi.fn()
  const d = scope.run(() => useReviewDetail(currentId, onGone))!
  return { currentId, onGone, d }
}

describe('useReviewDetail', () => {
  it('fetches only the file the user settles on', async () => {
    answer('a')
    answer('b')
    const { currentId, d } = setup()
    currentId.value = 'a'
    await nextTick()
    await vi.advanceTimersByTimeAsync(DETAIL_SETTLE_MS - 10)
    currentId.value = 'b'
    await nextTick()
    expect(d.detail.state).toBe('loading')
    await vi.advanceTimersByTimeAsync(DETAIL_SETTLE_MS)
    expect(fetched()).toEqual(['b'])
    expect(d.detail).toMatchObject({ fileId: 'b', state: 'ready' })
    expect(d.detail.snapshots?.[0]?.snapshot_id).toBe('b-v1')
  })

  it('drops the answer for a file the user already left', async () => {
    let release!: () => void
    answer('a', new Promise((r) => (release = r)))
    const { currentId, d } = setup()
    currentId.value = 'a'
    await nextTick()
    await vi.advanceTimersByTimeAsync(DETAIL_SETTLE_MS)
    currentId.value = 'b'
    await nextTick()
    release()
    await vi.advanceTimersByTimeAsync(0)
    expect(d.detail).toMatchObject({ fileId: 'b', state: 'loading', snapshots: null })
  })

  it('fetches at once when the detail is needed before the pause ends', async () => {
    answer('a')
    const { currentId, d } = setup()
    currentId.value = 'a'
    await nextTick()
    await d.ensure('a')
    expect(d.detail.state).toBe('ready')
    await vi.advanceTimersByTimeAsync(DETAIL_SETTLE_MS)
    expect(fetched()).toEqual(['a'])
  })

  it.each([
    { name: 'a deleted file is reported as gone', status: 404, code: 'not_found', gone: true },
    { name: 'a server failure is only shown', status: 500, code: 'internal', gone: false },
  ])('$name', async ({ status, code, gone }) => {
    answer('a')
    api.on('GET /api/files/a/snapshots', () => {
      throw new ApiError(status, code, '出错了')
    })
    const { onGone, d } = setup()
    await d.load('a')
    expect(d.detail).toMatchObject({ state: 'error', error: '出错了' })
    expect(onGone).toHaveBeenCalledTimes(gone ? 1 : 0)
  })

  it('keeps the shown detail when a quiet refresh fails', async () => {
    answer('a')
    const { d } = setup()
    await d.load('a')
    api.on('GET /api/files/a/reviews', () => {
      throw new ApiError(503, 'unavailable', '忙')
    })
    await d.load('a', true)
    expect(d.detail).toMatchObject({ state: 'ready', error: null })
  })

  it('stops fetching after dispose', async () => {
    answer('a')
    const { currentId, d } = setup()
    currentId.value = 'a'
    await nextTick()
    d.dispose()
    await vi.advanceTimersByTimeAsync(DETAIL_SETTLE_MS)
    expect(fetched()).toEqual([])
  })
})
