import { describe, expect, it } from 'vitest'

import { MAX_SCOPE_IDS } from '@/api/export'
import type { ExportNotReadyItem, ExportPrecheck } from '@/api/types'

import {
  addItems,
  looksLikePrecheck,
  manualScopeFrom,
  MAX_LABEL_LOOKUPS,
  OCR_CHECKING,
  ocrBlockedReason,
  precheckBody,
  reasonSummary,
  shortIssue,
  submitState,
  withPlaceholders,
} from './new-export-rules'

const pre = (over: Partial<ExportPrecheck> = {}) =>
  ({
    scope_ids: [],
    resubmit_of: null,
    item_count: 3,
    page_count: 30,
    ready_item_count: 3,
    ready_page_count: 30,
    not_ready_count: 0,
    page_limit_exceeded: false,
    reason_counts: { source_modifying: 0, not_locked: 0, no_archive_no: 0, no_pages: 0, pages_not_approved: 0 },
    not_ready: [],
    ...over,
  }) as ExportPrecheck

describe('precheckBody', () => {
  const base = { resubmitOf: null, entries: [{ id: 'c1', label: null }], format: 'pdf' as const, onlyApproved: true }
  it('sends the chosen nodes', () => {
    expect(precheckBody({ ...base, mode: 'category' })).toEqual({ scope_type: 'category', scope_ids: ['c1'], export_format: 'pdf', only_approved: true })
  })
  it('lets the server work out a resubmit scope', () => {
    expect(precheckBody({ ...base, mode: 'resubmit', resubmitOf: 't1' })).toEqual({ resubmit_of: 't1', export_format: 'pdf', only_approved: true })
  })
  it.each([
    ['an empty scope', { ...base, mode: 'item' as const, entries: [] }],
    ['a resubmit without a task', { ...base, mode: 'resubmit' as const }],
  ])('skips %s', (_name, s) => {
    expect(precheckBody(s)).toBeNull()
  })
})

it('writes placeholders past the lookup limit or without the category tree', () => {
  const list = Array.from({ length: MAX_LABEL_LOOKUPS + 1 }, (_, i) => ({ id: `id-${String(i).padStart(10, '0')}`, label: null }))
  const out = withPlaceholders(list, '条目', true)
  expect(out[0]!.label).toBeNull()
  expect(out[MAX_LABEL_LOOKUPS]!.label).toBe('条目 id-00000…')
  expect(withPlaceholders([{ id: 'abcdefghij', label: null }], '归类节点', false)[0]!.label).toBe('归类节点 abcdefgh…')
  expect(withPlaceholders([{ id: 'x', label: '已有' }], '条目', false)[0]!.label).toBe('已有')
})

describe('submitState', () => {
  it.each<[string, ExportPrecheck | null, boolean, boolean, { label: string; disabled: boolean; onlyReady: boolean }]>([
    ['while the precheck runs', null, false, true, { label: '正在预检…', disabled: true, onlyReady: false }],
    ['with an outdated result', pre(), false, false, { label: '导出', disabled: true, onlyReady: false }],
    ['with an empty scope', pre({ item_count: 0 }), true, false, { label: '范围里没有条目', disabled: true, onlyReady: false }],
    ['with nothing ready', pre({ ready_item_count: 0 }), true, false, { label: '没有可以导出的条目', disabled: true, onlyReady: false }],
    ['over the page limit', pre({ page_limit_exceeded: true }), true, false, { label: '超过单个任务的页数上限', disabled: true, onlyReady: false }],
    ['with some not ready', pre({ not_ready_count: 1, ready_item_count: 2 }), true, false, { label: '只导出就绪的 2 件', disabled: false, onlyReady: true }],
    ['with all ready', pre(), true, false, { label: '导出 3 件 · 30 页', disabled: false, onlyReady: false }],
  ])('%s', (_name, p, fresh, loading, want) => {
    expect(submitState(p, fresh, loading)).toEqual(want)
  })

  it('waits for the text recognition check and stays off when the server cannot recognize text', () => {
    const ready = { label: '导出 3 件 · 30 页', disabled: false, onlyReady: false }
    expect(submitState(pre(), true, false, { state: 'ready', available: true })).toEqual(ready)
    expect(submitState(pre(), true, false, { state: 'loading' })).toEqual({ ...ready, label: OCR_CHECKING, disabled: true })
    expect(submitState(pre(), true, false, { state: 'ready', available: false })).toEqual({ ...ready, disabled: true })
    expect(submitState(pre(), true, false, { state: 'error', message: '网络断了' })).toEqual({ ...ready, disabled: true })
  })
})

it('double-layer pdf can be picked only when the server says it can recognize text', () => {
  expect(ocrBlockedReason({ state: 'ready', available: true })).toBeNull()
  expect(ocrBlockedReason({ state: 'ready', available: false, reason: '没有文字识别模型文件' })).toContain('没有文字识别模型文件')
  expect(ocrBlockedReason({ state: 'ready', available: false })).toContain('版本太旧')
  expect(ocrBlockedReason({ state: 'loading' })).toBeNull()
  expect(ocrBlockedReason({ state: 'error', message: '网络断了' })).toContain('网络断了')
})

it('summarizes reasons in a fixed order and skips empty ones', () => {
  const p = pre({ reason_counts: { source_modifying: 0, not_locked: 2, no_archive_no: 0, no_pages: 1, pages_not_approved: 0 } })
  expect(reasonSummary(p).map((r) => r.code)).toEqual(['not_locked', 'no_pages'])
  expect(reasonSummary(null)).toEqual([])
})

it('lists at most five example pages per item', () => {
  const pages = Array.from({ length: 6 }, (_, i) => ({ page_no: i + 1, file_id: `f${i}`, file_name: '', review_status: 'pending' as const }))
  const it_ = { reasons: [{ code: 'pages_not_approved', message: '', pages, count: 8 }, { code: 'not_locked', message: '' }] } as unknown as ExportNotReadyItem
  const s = shortIssue(it_)
  expect(s.match(/第 \d 页/g)).toHaveLength(5)
  expect(s).toContain(' 等 8 页')
})

it('recognizes a precheck in a 409 detail', () => {
  expect(looksLikePrecheck(pre())).toBe(true)
  expect(looksLikePrecheck({ ids: [] })).toBe(false)
  expect(looksLikePrecheck(null)).toBe(false)
})

it('adds picked items without duplicates', () => {
  const out = addItems([{ id: 'a', label: 'A' }], [{ id: 'a', label: 'A2' }, { id: 'b', label: 'B', sub: 's' }])
  expect(out).toEqual([{ id: 'a', label: 'A' }, { id: 'b', label: 'B', sub: 's' }])
})

describe('manualScopeFrom', () => {
  it('starts from the resubmit items', () => {
    const m = manualScopeFrom(pre({ resubmit_of: 't1', scope_ids: ['i1', 'i2'] }))
    expect(m.items.map((e) => e.id)).toEqual(['i1', 'i2'])
    expect(m.notice).toBe('')
  })
  it('caps a large resubmit and says so', () => {
    const ids = Array.from({ length: MAX_SCOPE_IDS + 1 }, (_, i) => `i${i}`)
    const m = manualScopeFrom(pre({ resubmit_of: 't1', scope_ids: ids }))
    expect(m.items).toHaveLength(MAX_SCOPE_IDS)
    expect(m.notice).not.toBe('')
  })
  it('starts empty without a resubmit precheck', () => {
    expect(manualScopeFrom(pre({ scope_ids: ['i1'] })).items).toEqual([])
  })
})
