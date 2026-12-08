import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { FileReviewRow, FileReviews, MyReviewItem, MyReviews } from '@/api/types'
import { api } from '@/test/request'

import { myRowFrom, type ReviewScope, useMyReviews } from './useMyReviews'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const LIST = 'GET /api/me/reviews'
const SCOPE: ReviewScope = { projectId: 'p', folderId: null, state: 'all', lowDpi: false }

const item = (id: string): MyReviewItem => ({ file_id: id, folder_id: 'a', status: 'open', result: null }) as MyReviewItem
function page(ids: string[], next: string | null): MyReviews {
  return {
    project_id: 'p',
    low_dpi_threshold: 200,
    counts: { all: 9, open: 9, approved: 0, rejected: 0, low_dpi: 0 },
    folders: [],
    other_projects_open: 0,
    other_projects: [],
    items: ids.map(item),
    next_cursor: next,
  }
}

/** 按 cursor 回答；gates 里有这个 cursor 时等它 resolve。 */
function answer(pages: Record<string, MyReviews>, gates: Record<string, Promise<void>> = {}) {
  api.on(LIST, async (opts) => {
    const cursor = (opts.query as { cursor?: string }).cursor ?? 'first'
    await gates[cursor]
    return pages[cursor]
  })
}

beforeEach(() => api.reset())

describe('useMyReviews', () => {
  it('drops a next page that comes back after a reload', async () => {
    let release!: () => void
    answer({ first: page(['a', 'b'], 'c1'), c1: page(['c'], null) }, { c1: new Promise((r) => (release = r)) })
    const list = useMyReviews(() => SCOPE, () => 'me')
    await list.reset()
    const more = list.loadMore()
    const reload = list.reload()
    release()
    expect(await more).toBe(false)
    await reload
    expect(list.items.value.map((i) => i.file_id)).toEqual(['a', 'b'])
    expect(list.nextCursor.value).toBe('c1')
  })

  it('keeps paging on reload until the viewed file is back in the list', async () => {
    answer({ first: page(['a', 'b'], 'c1'), c1: page(['c', 'd'], null) })
    const list = useMyReviews(() => SCOPE, () => 'me', () => 'd')
    await list.reset()
    await list.reload()
    expect(list.items.value.map((i) => i.file_id)).toEqual(['a', 'b', 'c', 'd'])
  })

  it('ignores answers after dispose', async () => {
    let release!: () => void
    answer({ first: page(['a'], null) }, { first: new Promise((r) => (release = r)) })
    const list = useMyReviews(() => SCOPE, () => 'me')
    const loading = list.reset()
    list.dispose()
    release()
    await loading
    expect(list.items.value).toEqual([])
    expect(list.state.value).toBe('loading')
  })
})

describe('myRowFrom', () => {
  const row = (id: string, reviewer: string, status: FileReviewRow['status'], result: string | null = null) =>
    ({ assignment_id: id, reviewer_id: reviewer, status, result }) as FileReviewRow
  const reviews = (...rows: FileReviewRow[]): FileReviews => ({ folder_id: 'a', review_round: 2, review_status: 'pending', version_no: 3, reviews: rows }) as FileReviews

  it.each([
    { name: 'my open row', rows: [row('x1', 'me', 'done', 'rejected'), row('x2', 'me', 'open')], want: { assignment_id: 'x2', status: 'open', result: null, is_current: true } },
    { name: 'my last row after it moved on', rows: [row('x1', 'me', 'done', 'approved'), row('x2', 'other', 'open')], want: { assignment_id: 'x1', status: 'done', result: 'approved', is_current: false } },
    { name: 'skips my cancelled rows', rows: [row('x1', 'me', 'done', 'rejected'), row('x2', 'me', 'cancelled')], want: { assignment_id: 'x1', status: 'done', result: 'rejected', is_current: false } },
  ])('$name', ({ rows, want }) => {
    expect(myRowFrom(reviews(...rows), 'me', item('f'))).toMatchObject(want)
  })

  it('returns null when the file was taken away from me', () => {
    expect(myRowFrom(reviews(row('x1', 'me', 'cancelled'), row('x2', 'other', 'open')), 'me', item('f'))).toBeNull()
  })
})
