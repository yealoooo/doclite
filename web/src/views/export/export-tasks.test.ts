import { describe, expect, it } from 'vitest'

import type { ExportTask } from '@/api/types'

import { type ChangesClock, changesDueAt, type ChangesTiming, newerFirst, upsertTask } from './export-tasks'

const task = (id: string, at: string, over: Partial<ExportTask> = {}) => ({ id, created_at: at, status: 'done', ...over }) as ExportTask
const ids = (list: ExportTask[] | null) => list?.map((t) => t.id)

describe('task order', () => {
  it('puts newer first and breaks ties by id', () => {
    const list = [task('a', '2026-01-01T00:00:00Z'), task('c', '2026-01-02T00:00:00Z'), task('b', '2026-01-02T00:00:00Z')]
    expect(ids(list.sort(newerFirst))).toEqual(['c', 'b', 'a'])
  })

  const list = [task('t3', '2026-01-03T00:00:00Z'), task('t1', '2026-01-01T00:00:00Z')]

  it.each<[string, ExportTask, boolean, string[] | undefined]>([
    ['replaces a known task in place', task('t1', '2026-01-01T00:00:00Z', { status: 'failed' }), false, ['t3', 't1']],
    ['inserts a new task by creation time', task('t2', '2026-01-02T00:00:00Z'), true, ['t3', 't2', 't1']],
    ['puts the newest at the top', task('t4', '2026-01-04T00:00:00Z'), true, ['t4', 't3', 't1']],
    ['appends an older task when everything is loaded', task('t0', '2025-12-31T00:00:00Z'), false, ['t3', 't1', 't0']],
    ['leaves an older task to "load more"', task('t0', '2025-12-31T00:00:00Z'), true, undefined],
  ])('%s', (_name, t, hasMore, want) => {
    expect(ids(upsertTask(list, t, hasMore))).toEqual(want)
  })
})

describe('changesDueAt', () => {
  const clock: ChangesClock = { now: 100_000, catchUp: false, fast: false, lastEventAt: 99_000, lastFastRoundAt: 0 }
  const ready: ChangesTiming = { state: 'ready', stale: false, fetchedAt: 90_000, staleAt: 0, retryAt: 0 }
  const stale: ChangesTiming = { ...ready, stale: true, staleAt: 98_000 }

  it.each<[string, ChangesTiming | undefined, Partial<ChangesClock>, number | null]>([
    ['never fetched: now', undefined, {}, 100_000],
    ['in flight: not again', { ...ready, state: 'loading' }, {}, null],
    ['fresh: not again', ready, {}, null],
    ['failed: at the retry time', { ...ready, state: 'error', retryAt: 105_000 }, {}, 105_000],
    ['failed, page back in front: now', { ...ready, state: 'error', retryAt: 105_000 }, { catchUp: true }, 100_000],
    ['stale row: 20 s after the last fetch', stale, {}, 110_000],
    ['stale dialog: 400 ms after the last event', stale, { fast: true }, 99_400],
    ['stale dialog under constant events: at most 1.5 s after going stale', stale, { fast: true, lastEventAt: 99_900 }, 99_500],
    ['stale dialog: at least 2 s between rounds', stale, { fast: true, lastFastRoundAt: 99_000 }, 101_000],
    ['stale, page back in front: now', stale, { catchUp: true }, 100_000],
  ])('%s', (_name, e, c, want) => {
    expect(changesDueAt(e, { ...clock, ...c })).toBe(want)
  })
})
