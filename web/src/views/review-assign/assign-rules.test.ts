import { beforeEach, describe, expect, it, vi } from 'vitest'

import { MAX_REVIEW_FOLDER_FILES } from '@/api/reviews'
import type { FileEntry, ProjectEvent, ReviewStatus } from '@/api/types'
import { collectEvents, RESYNC } from '@/lib/project-events'
import { api } from '@/test/request'

import {
  assignRefreshOf,
  assignScope,
  bulkDoneText,
  bulkFailedText,
  countByStatus,
  folderOpenReviewers,
  inChunks,
  reassignableFor,
  reopenableOf,
  type Tally,
} from './assign-rules'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const file = (id: string, review_status: ReviewStatus) => ({ file_id: id, review_status }) as FileEntry
const ev = (type: string, extra: Partial<ProjectEvent> = {}): ProjectEvent => ({ type, project_id: 'p', ...extra })

beforeEach(() => api.reset())

describe('selection rules', () => {
  it('counts files by review status', () => {
    expect(countByStatus([file('a', 'pending'), file('b', 'pending'), file('c', 'approved')])).toEqual({
      all: 3,
      unassigned: 0,
      pending: 2,
      approved: 1,
      rejected: 0,
    })
  })

  it('reassigns only pending files not already with the target (unknown reviewer counts)', () => {
    const open = new Map([['a', { reviewerId: 'r1', assignmentId: 'x' }]])
    const sel = [file('a', 'pending'), file('b', 'pending'), file('c', 'approved')]
    expect(reassignableFor(sel, open, 'r1').map((f) => f.file_id)).toEqual(['b'])
    expect(reassignableFor(sel, open, 'r2').map((f) => f.file_id)).toEqual(['a', 'b'])
    expect(reassignableFor(sel, null, 'r1').map((f) => f.file_id)).toEqual(['a', 'b'])
  })

  it.each([
    { sel: [file('a', 'approved')], want: 'a' },
    { sel: [file('a', 'rejected')], want: null },
    { sel: [file('a', 'approved'), file('b', 'approved')], want: null },
  ])('reopens only a single approved file ($sel.length selected → $want)', ({ sel, want }) => {
    expect(reopenableOf(sel)?.file_id ?? null).toBe(want)
  })

  it.each([
    { selected: 3, unassigned: 50, want: { mode: 'files', count: 3, tooMany: false } },
    { selected: 0, unassigned: 50, want: { mode: 'folder', count: 50, tooMany: false } },
    { selected: 0, unassigned: undefined, want: { mode: 'folder', count: 0, tooMany: false } },
    { selected: 0, unassigned: MAX_REVIEW_FOLDER_FILES + 1, want: { mode: 'folder', count: MAX_REVIEW_FOLDER_FILES + 1, tooMany: true } },
    { selected: 1, unassigned: MAX_REVIEW_FOLDER_FILES + 1, want: { mode: 'files', count: 1, tooMany: false } },
  ])('assigns by $want.mode ($selected selected, $unassigned unassigned)', ({ selected, unassigned, want }) => {
    expect(assignScope(selected, unassigned)).toEqual(want)
  })
})

describe('folderOpenReviewers', () => {
  const KEY = 'GET /api/projects/p/review-assignments'
  const row = (file: string, folder: string) => ({ file_id: file, folder_id: folder, reviewer_id: `r-${file}`, assignment_id: `x-${file}` })

  it('pages until a subfolder shows up', async () => {
    const pages: Record<string, unknown> = {
      first: { items: [row('a', 'F'), row('b', 'F')], next_cursor: 'c1' },
      c1: { items: [row('c', 'F'), row('d', 'SUB')], next_cursor: 'c2' },
    }
    api.on(KEY, (opts) => pages[(opts.query as { cursor?: string | null }).cursor ?? 'first'])
    const map = await folderOpenReviewers('p', 'F', () => true)
    expect([...map!.keys()]).toEqual(['a', 'b', 'c'])
    expect(map!.get('a')).toEqual({ reviewerId: 'r-a', assignmentId: 'x-a' })
    expect(api.calls(KEY)).toHaveLength(2)
  })

  it('gives up when no longer wanted', async () => {
    api.on(KEY, () => ({ items: [row('a', 'F')], next_cursor: 'c1' }))
    expect(await folderOpenReviewers('p', 'F', () => false)).toBeNull()
    expect(api.calls(KEY)).toHaveLength(1)
  })
})

describe('bulk assign and reassign', () => {
  it('works in chunks and keeps what was done before a failure', async () => {
    const ids = Array.from({ length: 1200 }, (_, i) => `f${i}`)
    const tally: Tally = { done: 0, changed: 0, skipped: 0 }
    let calls = 0
    const call = async (part: string[]) => {
      if (++calls === 3) throw new Error('down')
      return { n: part.length }
    }
    await expect(inChunks(ids, call, (r) => ({ changed: r.n - 1, skipped: 1 }), tally)).rejects.toThrow('down')
    expect(tally).toEqual({ done: 1000, changed: 998, skipped: 2 })
  })

  it.each([
    { kind: 'assign', t: { done: 5, changed: 5, skipped: 0 }, result: '已分配 5 个给 张三', description: undefined },
    { kind: 'assign', t: { done: 5, changed: 3, skipped: 2 }, result: '已分配 3 个给 张三，跳过了 2 个（不是待分配的）', description: expect.stringContaining('跳过的不是待分配的文件') },
    { kind: 'reassign', t: { done: 5, changed: 4, skipped: 1 }, result: '已改派 4 个给 张三，跳过了 1 个（已经分给他的，或刚被审完、改派）', description: undefined },
  ] as const)('describes a finished $kind ($t.skipped skipped)', ({ kind, t, result, description }) => {
    const text = bulkDoneText(kind, '张三', t)
    expect(text.result).toBe(result)
    expect(text.description).toEqual(description)
  })

  it.each([
    { kind: 'assign', t: { done: 0, changed: 0, skipped: 0 }, result: null, partial: undefined },
    { kind: 'assign', t: { done: 500, changed: 498, skipped: 2 }, result: '已处理 500 个（分配给 张三 498 个、跳过 2 个），之后失败：断网', partial: '前 500 个已处理（分配 498 个、跳过 2 个），后面的没有分配' },
    { kind: 'reassign', t: { done: 500, changed: 500, skipped: 0 }, result: '已处理 500 个（改派给 张三 500 个、跳过 0 个），之后失败：断网', partial: '前 500 个已处理（改派 500 个），后面的没有改派' },
  ] as const)('describes a $kind failing after $t.done', ({ kind, t, result, partial }) => {
    expect(bulkFailedText(kind, '张三', t, '断网')).toEqual(partial ? { result, partial } : { result })
  })
})

describe('assignRefreshOf', () => {
  const view = { folderId: 'F', fileIds: ['a', 'b'], detailFileId: 'a' as string | null }

  it.each([
    { name: 'a file in the list', events: [ev('files.changed', { file_ids: ['a'], folder_ids: ['F'] })], list: true, detail: true, structure: false },
    { name: 'another file in this folder', events: [ev('files.changed', { file_ids: ['z'], folder_ids: ['F'] })], list: true, detail: false, structure: false },
    { name: 'a file elsewhere', events: [ev('files.changed', { file_ids: ['z'], folder_ids: ['G'] })], list: false, detail: false, structure: false },
    { name: 'an oversized event on this folder', events: [ev('files.changed', { folder_ids: ['F'] })], list: true, detail: true, structure: false },
    { name: 'a moved subfolder', events: [ev('folders.changed', { folder_ids: ['G'] })], list: false, detail: false, structure: true },
  ])('$name', ({ events, list, detail, structure }) => {
    const r = assignRefreshOf(collectEvents(events), view)
    expect({ list: r.list, detail: r.detail, structure: r.structure }).toEqual({ list, detail, structure })
  })

  it('refreshes counts along the touched folders and invalidates changed files', () => {
    const r = assignRefreshOf(collectEvents([ev('files.changed', { file_ids: ['a'], folder_ids: ['F'] }), ev('folders.changed', { folder_ids: ['G'] })]), view)
    expect([...r.folders]).toEqual(['F', 'G'])
    expect([...r.treeFolders]).toEqual(['G'])
    expect([...r.invalidate]).toEqual(['a'])
  })

  it('touches nothing without a current folder', () => {
    const r = assignRefreshOf(collectEvents([RESYNC, ev('files.changed', { file_ids: ['a'], folder_ids: ['F'] })]), { ...view, folderId: null })
    expect([r.list, r.detail]).toEqual([false, false])
  })
})
