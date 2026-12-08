import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { FileBatchResponse, FileImageItem } from '@/api/types'
import { api } from '@/test/request'

import { IMAGE_INFO_CACHE_LIMIT, IMAGE_INFO_DEBOUNCE_MS, useImageInfoStore } from './image-info'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const BATCH = 'POST /api/files/batch'
const MIN = 60_000

function item(id: string, expiresInMs = 60 * MIN): FileImageItem {
  return { file_id: id, url_expires_at: new Date(Date.now() + expiresInMs).toISOString() } as FileImageItem
}

/** 每次 batch 的 id（按先后）。 */
function batches(): string[][] {
  return api.calls(BATCH).map((c) => (c.opts.body as { file_ids: string[] }).file_ids)
}

function answerAll(expiresInMs?: number, missing: readonly string[] = []) {
  api.on(BATCH, (opts) => {
    const ids = (opts.body as { file_ids: string[] }).file_ids
    return { items: ids.filter((id) => !missing.includes(id)).map((id) => item(id, expiresInMs)), missing: ids.filter((id) => missing.includes(id)) }
  })
}

const ids = (prefix: string, n: number) => Array.from({ length: n }, (_, i) => `${prefix}${i}`)

beforeEach(() => {
  vi.useFakeTimers({ now: new Date(2026, 11, 9, 10, 0, 0) })
  setActivePinia(createPinia())
  api.reset()
})
afterEach(() => vi.useRealTimers())

describe('image info store', () => {
  it('debounces visible ranges and only fetches what is still visible', async () => {
    answerAll()
    const s = useImageInfoStore()
    s.setVisible('grid', ['a', 'b'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS - 10)
    s.setVisible('grid', ['c'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS - 10)
    expect(batches()).toEqual([])
    await vi.advanceTimersByTimeAsync(10)
    expect(batches()).toEqual([['c']])
    expect(s.get('c')?.file_id).toBe('c')
  })

  it('merges requested ids with visible ones and splits into 500-id chunks', async () => {
    answerAll()
    const s = useImageInfoStore()
    s.setVisible('grid', ids('v', 700))
    s.request(ids('r', 500))
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    expect(batches().map((b) => b.length)).toEqual([500, 500, 200])
    expect(new Set(batches().flat()).size).toBe(1200)
  })

  it('does not refetch cached or missing ids, and drops missing ones', async () => {
    answerAll(undefined, ['gone'])
    const s = useImageInfoStore()
    s.setVisible('grid', ['a', 'gone'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    s.setVisible('grid', ['a', 'gone'])
    s.request(['a', 'gone'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    expect(batches()).toEqual([['a', 'gone']])
    expect(s.isMissing('gone')).toBe(true)
    expect(s.get('gone')).toBeUndefined()
  })

  it('refetches visible items shortly before their URL expires', async () => {
    answerAll(30 * MIN)
    const s = useImageInfoStore()
    s.setVisible('grid', ['a'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    await vi.advanceTimersByTimeAsync(19 * MIN)
    expect(batches()).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(2 * MIN)
    expect(batches()).toHaveLength(2)
  })

  it('fetches again when invalidated while the request was in flight', async () => {
    let release!: () => void
    api.on(BATCH, (opts) => {
      const ids = (opts.body as { file_ids: string[] }).file_ids
      return new Promise<FileBatchResponse>((ok) => (release = () => ok({ items: ids.map((id) => item(id)), missing: [] })))
    })
    const s = useImageInfoStore()
    s.setVisible('grid', ['a'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    s.invalidate(['a'])
    release()
    await vi.advanceTimersByTimeAsync(0)
    expect(s.get('a')).toBeDefined()
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    expect(batches()).toEqual([['a'], ['a']])
  })

  it('evicts least recently used entries above the cap but keeps visible ones', async () => {
    answerAll()
    const s = useImageInfoStore()
    const old = ids('o', IMAGE_INFO_CACHE_LIMIT)
    s.request(old)
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    await vi.advanceTimersByTimeAsync(MIN)
    s.setVisible('grid', ['o0'])
    s.request(['new'])
    await vi.advanceTimersByTimeAsync(IMAGE_INFO_DEBOUNCE_MS)
    expect(s.get('new')).toBeDefined()
    expect(s.get('o0')).toBeDefined()
    const kept = old.filter((id) => s.get(id)).length
    expect(kept + 1).toBe(Math.floor(IMAGE_INFO_CACHE_LIMIT * 0.9))
    expect(s.get('o1')).toBeUndefined()
  })
})
