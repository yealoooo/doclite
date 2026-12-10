import { describe, expect, it } from 'vitest'

import type { ExportTask } from '@/api/types'

import {
  isExpired,
  isWaitingRetry,
  type NewExportDraft,
  newExportQuery,
  ocrBlockedReason,
  parseNewExportQuery,
  progressPercent,
  progressText,
  scopeTitle,
} from './export'

const ID1 = '11111111-2222-3333-4444-555555555555'
const ID2 = 'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee'

describe('task state', () => {
  it.each([
    [{ status: 'queued', attempts: 1, error_message: 'boom' }, true],
    [{ status: 'queued', attempts: 0, error_message: 'boom' }, false],
    [{ status: 'queued', attempts: 2, error_message: null }, false],
    [{ status: 'running', attempts: 1, error_message: 'boom' }, false],
  ])('isWaitingRetry %j', (t, want) => {
    expect(isWaitingRetry(t as Pick<ExportTask, 'status' | 'attempts' | 'error_message'>)).toBe(want)
  })

  it.each([
    [{ expired: true, expires_at: null }, false],
    [{ expired: false, expires_at: '2026-01-01T00:00:00Z' }, true],
    [{ expired: false, expires_at: '2027-01-01T00:00:00Z' }, false],
    [{ expired: false, expires_at: 'garbage' }, false],
    [{ expired: false, expires_at: null }, false],
  ])('isExpired %j (expired flag wins)', (t, byTime) => {
    const now = Date.parse('2026-06-01T00:00:00Z')
    expect(isExpired(t as Pick<ExportTask, 'expired' | 'expires_at'>, now)).toBe(t.expired || byTime)
  })

  it.each([
    [0, 0, 0],
    [1, 3, 33],
    [5, 3, 100],
    [-1, 3, 0],
  ])('progressPercent %i/%i → %i (clamped)', (done, total, pct) => {
    expect(progressPercent({ progress_done: done, progress_total: total })).toBe(pct)
  })
})

describe('scopeTitle', () => {
  const task = (t: Partial<ExportTask>) => ({ resubmit_of: null, scope_type: 'item', scope_ids: [], scope_categories: [], item_count: 0, ...t }) as ExportTask
  it.each([
    ['resubmit', task({ resubmit_of: 'x', item_count: 3 }), null, '补交 3 件'],
    ['one category', task({ scope_type: 'category', scope_ids: ['a'], scope_categories: [{ category_names: ['全宗A', '2024'] }] as ExportTask['scope_categories'] }), null, '全宗A · 2024'],
    ['root category', task({ scope_type: 'category', scope_ids: ['a'], scope_categories: [{ category_names: [] }] as unknown as ExportTask['scope_categories'] }), null, '全部'],
    ['several categories', task({ scope_type: 'category', scope_ids: ['a', 'b'], scope_categories: [{ category_names: ['A'] }, { category_names: ['B'] }] as ExportTask['scope_categories'] }), null, 'A 等 2 个分类'],
    ['items with first known', task({ scope_ids: ['a', 'b'] }), 'X-0001', 'X-0001 等 2 件'],
    ['single item', task({ scope_ids: ['a'] }), 'X-0001', 'X-0001'],
    ['items unknown', task({ scope_ids: ['a', 'b'] }), null, '2 件条目'],
  ])('%s', (_n, t, first, title) => {
    expect(scopeTitle(t, first)).toBe(title)
  })
})

describe('new export query', () => {
  it('parses ids, drops invalid and duplicate ones, keeps defaults', () => {
    expect(parseNewExportQuery({ new: 'item', ids: `${ID1},bad,${ID1},${ID2}` })).toEqual({
      mode: 'item',
      ids: [ID1, ID2],
      resubmitOf: null,
      format: 'pdf',
      onlyApproved: true,
    })
  })

  it('resubmit wins and needs a uuid', () => {
    expect(parseNewExportQuery({ resubmit: ID1, new: '1', format: 'images', approved: '0' })).toMatchObject({
      mode: 'resubmit',
      resubmitOf: ID1,
      format: 'images',
      onlyApproved: false,
    })
    expect(parseNewExportQuery({ resubmit: 'nope' })).toBeNull()
  })

  it('is null when not creating', () => {
    expect(parseNewExportQuery({})).toBeNull()
  })

  it.each<NewExportDraft>([
    { mode: 'category', ids: [ID1, ID2], resubmitOf: null, format: 'images', onlyApproved: false },
    { mode: 'item', ids: [ID1], resubmitOf: null, format: 'pdf', onlyApproved: true },
    { mode: 'item', ids: [ID1], resubmitOf: null, format: 'pdf_ocr', onlyApproved: true },
    { mode: 'resubmit', ids: [], resubmitOf: ID1, format: 'pdf', onlyApproved: true },
  ])('round-trips %j', (draft) => {
    expect(parseNewExportQuery(newExportQuery(draft))).toEqual(draft)
  })

  it('an empty draft is new=1 and parses as an empty category scope', () => {
    expect(newExportQuery({ mode: 'category' })).toEqual({ new: '1' })
    expect(parseNewExportQuery({ new: '1' })).toMatchObject({ mode: 'category', ids: [] })
  })
})

describe('double-layer pdf', () => {
  it('can be picked only when the server says it can recognize text', () => {
    expect(ocrBlockedReason({ state: 'ready', available: true })).toBeNull()
    expect(ocrBlockedReason({ state: 'ready', available: false, reason: '没有文字识别模型文件' })).toContain('没有文字识别模型文件')
    expect(ocrBlockedReason({ state: 'ready', available: false })).toContain('版本太旧')
    expect(ocrBlockedReason({ state: 'loading' })).toBeNull()
    expect(ocrBlockedReason({ state: 'error', message: '网络断了' })).toContain('网络断了')
  })

  it('shows the recognizing stage in front of the page progress', () => {
    expect(progressText({ progress_done: 3, progress_total: 10, progress_stage: 'ocr' })).toBe('识别文字 3 / 10 页')
    expect(progressText({ progress_done: 3, progress_total: 10, progress_stage: null })).toBe('3 / 10 页')
    expect(progressText({ progress_done: 3, progress_total: 10 })).toBe('3 / 10 页')
  })
})
