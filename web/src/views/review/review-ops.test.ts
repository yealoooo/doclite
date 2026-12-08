import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/api/http'
import { api } from '@/test/request'

import { batchFailure, reopenErrorText, reviewFailure, seenSnapshots } from './review-ops'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const err = (status: number, code: string, details?: unknown) => new ApiError(status, code, `server: ${code}`, details)

beforeEach(() => api.reset())

describe('reviewFailure', () => {
  it.each([
    { e: err(403, 'not_assignee'), kind: 'refresh', newVersion: false },
    { e: err(409, 'invalid_state'), kind: 'refresh', newVersion: false },
    { e: err(409, 'conflict'), kind: 'refresh', newVersion: true },
    { e: err(400, 'invalid_input'), kind: 'input', text: 'server: invalid_input' },
    { e: err(500, 'internal'), kind: 'other', text: 'server: internal' },
    { e: new Error('offline'), kind: 'other', text: 'offline' },
  ])('$e.message → $kind', ({ e, kind, newVersion, text }) => {
    const f = reviewFailure(e, 'a.jpg')
    expect(f.kind).toBe(kind)
    if (f.kind === 'refresh') {
      expect(f.newVersion).toBe(newVersion)
      expect(f.text).toContain('「a.jpg」')
    } else expect(f.text).toBe(text)
  })
})

describe('reopenErrorText', () => {
  it.each([
    { e: err(409, 'invalid_state'), want: '这个文件已经不是"通过"了（可能刚被撤回），已刷新' },
    { e: err(403, 'not_assignee'), want: '只能撤回自己通过的' },
    { e: err(500, 'internal'), want: 'server: internal' },
  ])('$e.code', ({ e, want }) => {
    expect(reopenErrorText(e)).toBe(want)
  })
})

describe('batchFailure', () => {
  it.each([
    { name: 'new versions name the pages', e: err(409, 'conflict', { ids: ['a', 'b'] }), kind: 'conflict', text: '有 2 页刚有了新版本，请看过再通过（整批没有通过，列表已刷新）' },
    { name: 'without ids says a few', e: err(409, 'conflict'), kind: 'conflict', text: '有 几 页刚有了新版本，请看过再通过（整批没有通过，列表已刷新）' },
    { name: 'pages no longer pending', e: err(409, 'invalid_state', { ids: ['a'] }), kind: 'refused', text: '有 1 个文件已经不是待审了（可能刚被审过、改派或撤回），整批没有通过，列表已刷新' },
    { name: 'deleted pages', e: err(404, 'not_found'), kind: 'refused', text: '有 几 个文件已不存在（可能刚被删除或移走），整批没有通过，列表已刷新' },
  ])('$name', ({ e, kind, text }) => {
    expect(batchFailure(e)).toMatchObject({ kind, text })
  })

  it.each([err(500, 'internal'), err(400, 'invalid_input'), new Error('offline')])('leaves other errors to the caller (%s)', (e) => {
    expect(batchFailure(e)).toBeNull()
  })
})

describe('seenSnapshots', () => {
  const BATCH = 'POST /api/files/batch'

  it('fetches only the versions not known yet', async () => {
    api.on(BATCH, (opts) => ({ items: (opts.body as { file_ids: string[] }).file_ids.map((id) => ({ file_id: id, snapshot_id: `${id}-new` })), missing: [] }))
    const got = await seenSnapshots(['a', 'b'], (id) => (id === 'a' ? 'a-seen' : undefined))
    expect(got).toEqual({ a: 'a-seen', b: 'b-new' })
    expect(api.calls(BATCH).map((c) => c.opts.body)).toEqual([{ file_ids: ['b'] }])
  })

  it('sends no versions when a page is gone', async () => {
    api.on(BATCH, () => ({ items: [], missing: ['b'] }))
    expect(await seenSnapshots(['a', 'b'], (id) => (id === 'a' ? 'a-seen' : undefined))).toBeUndefined()
  })

  it('does not ask when every version is known', async () => {
    expect(await seenSnapshots(['a'], () => 's')).toEqual({ a: 's' })
    expect(api.sent).toEqual([])
  })
})
