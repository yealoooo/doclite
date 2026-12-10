import { describe, expect, it } from 'vitest'

import { MAX_SCOPE_IDS } from '@/api/export'
import type { ExportTask } from '@/api/types'

import { cancelText, reexportDraft, resubmitDraft, rowWants, taskCounts } from './export-view-rules'

const task = (id: string, over: Partial<ExportTask> = {}) =>
  ({ id, status: 'done', scope_type: 'category', resubmit_of: null, scope_ids: ['c1'], scope_categories: [], export_format: 'pdf', only_approved: true, ...over }) as ExportTask

describe('rowWants', () => {
  const tasks = new Map([
    ['done', task('done')],
    ['run', task('run', { status: 'running', scope_type: 'item' })],
    ['held', task('held')],
    ['resub', task('resub', { scope_type: 'item', resubmit_of: 'x' })],
  ])

  it('wants counts for visible done tasks and labels for item scopes that are not resubmits', () => {
    expect(rowWants(tasks, ['done', 'run', 'held', 'resub', 'gone'], ['held'])).toEqual({ release: [], want: ['done', 'resub'], labels: ['run'] })
  })

  it('releases rows that scrolled away, stopped being done or left the list', () => {
    const changed = new Map(tasks).set('done', task('done', { status: 'failed' }))
    expect(rowWants(changed, ['done'], ['done', 'held', 'gone']).release).toEqual(['done', 'held', 'gone'])
  })
})

describe('reexportDraft', () => {
  it('keeps the node names of a category scope', () => {
    const t = task('t', { export_format: 'images', scope_categories: [{ id: 'c1', category_names: ['文书', '2025'] }, { id: 'root', category_names: [] }] as ExportTask['scope_categories'] })
    expect(reexportDraft(t)).toEqual({
      draft: { mode: 'category', ids: ['c1'], resubmitOf: null, format: 'images', onlyApproved: true },
      labels: { c1: '文书 / 2025', root: '整个项目（全部）' },
    })
  })

  it('reuses an item scope as is', () => {
    expect(reexportDraft(task('t', { scope_type: 'item', export_format: 'ofd', only_approved: false }))).toEqual({
      draft: { mode: 'item', ids: ['c1'], resubmitOf: null, format: 'pdf', onlyApproved: false },
    })
  })

  it('refuses a scope over the manual limit', () => {
    const r = reexportDraft(task('t', { scope_ids: Array.from({ length: MAX_SCOPE_IDS + 1 }, (_, i) => `i${i}`) }))
    expect('error' in r).toBe(true)
  })
})

it('keeps the double-layer pdf format when exporting again or resubmitting', () => {
  const t = task('t', { scope_type: 'item', export_format: 'pdf_ocr' })
  expect(reexportDraft(t)).toMatchObject({ draft: { format: 'pdf_ocr' } })
  expect(resubmitDraft(t).format).toBe('pdf_ocr')
})

it('resubmits with the source options', () => {
  expect(resubmitDraft(task('t', { export_format: 'images', only_approved: false }))).toEqual({
    mode: 'resubmit',
    ids: [],
    resubmitOf: 't',
    format: 'images',
    onlyApproved: false,
  })
})

it('counts running and queued tasks', () => {
  expect(taskCounts([task('a', { status: 'running' }), task('b', { status: 'queued' }), task('c', { status: 'queued' }), task('d')])).toEqual({ running: 1, queued: 2 })
})

it.each([
  [null, ''],
  [task('t', { status: 'running' }), '正在生成'],
  [task('t', { status: 'queued' }), '还没开始执行'],
])('cancel text %#', (t, start) => {
  expect(cancelText(t).startsWith(start)).toBe(true)
})
