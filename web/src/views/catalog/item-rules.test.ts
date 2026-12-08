import { describe, expect, it } from 'vitest'

import type { ArchiveItem, ArchiveItemPage } from '@/api/types'
import { MAX_ITEM_NO } from '@/lib/catalog'

import { freshAction, type FormBase, itemShortName, lockBlockers, pageEntries, parseItemNo } from './item-rules'

const item = (over: Partial<ArchiveItem> = {}) =>
  ({ id: 'i', row_version: 5, status: 'draft', title: 't', extra_fields: { a: '1' }, ...over }) as ArchiveItem
const base = (over: Partial<FormBase> = {}): FormBase => ({ row_version: 5, title: 't', extra: { a: '1' }, ...over })

describe('freshAction', () => {
  it.each([
    { name: 'older version of the shown item', shown: item(), fresh: item({ row_version: 4 }), edits: false, force: false, want: 'stale' },
    { name: 'older version when forced', shown: item(), fresh: item({ row_version: 4 }), edits: false, force: true, want: 'reset' },
    { name: 'older version of another item', shown: item(), fresh: item({ id: 'j', row_version: 1 }), edits: false, force: false, want: 'reset' },
    { name: 'same version without edits', shown: item(), fresh: item(), edits: false, force: false, want: 'reset' },
    { name: 'locked by someone while editing', shown: item(), fresh: item({ row_version: 6, status: 'locked' }), edits: true, force: false, want: 'reset-lost-edits' },
    { name: 'still locked (form was read-only)', shown: item({ status: 'locked' }), fresh: item({ row_version: 6, status: 'locked' }), edits: true, force: false, want: 'reset' },
    { name: 'others changed only pages while editing', shown: item(), fresh: item({ row_version: 6 }), edits: true, force: false, want: 'advance-base' },
    { name: 'others changed the fields while editing', shown: item(), fresh: item({ row_version: 6, title: 'x' }), edits: true, force: false, want: 'keep-form' },
    { name: 'same version while editing', shown: item(), fresh: item(), edits: true, force: false, want: 'keep-form' },
    { name: 'own save while editing', shown: item(), fresh: item({ row_version: 6, title: 'x' }), edits: true, force: true, want: 'reset' },
  ])('$name → $want', ({ shown, fresh, edits, force, want }) => {
    expect(freshAction({ shown, fresh, edits, base: base(), force })).toBe(want)
  })

  it('resets when there is no form yet', () => {
    expect(freshAction({ shown: null, fresh: item(), edits: true, base: null, force: false })).toBe('reset')
  })
})

describe('lockBlockers', () => {
  const ready = { source_status: 'sealed', page_count: 2, archive_no: 'A-1', page_counts: { approved: 2 } } as ArchiveItem

  it.each([
    { name: 'ready', over: {}, requires: true, count: 0 },
    { name: 'modifying', over: { source_status: 'modifying' as const }, requires: true, count: 1 },
    { name: 'no pages and no archive number', over: { page_count: 0, archive_no: null, page_counts: { approved: 0 } }, requires: true, count: 2 },
    { name: 'unapproved pages when required', over: { page_counts: { approved: 1 } }, requires: true, count: 1 },
    { name: 'unapproved pages when not required', over: { page_counts: { approved: 1 } }, requires: false, count: 0 },
  ])('$name', ({ over, requires, count }) => {
    expect(lockBlockers({ ...ready, ...over } as ArchiveItem, requires)).toHaveLength(count)
  })
})

describe('parseItemNo', () => {
  it.each([
    { text: ' 12 ', want: 12 },
    { text: '0', want: null },
    { text: '1.5', want: null },
    { text: 'abc', want: null },
    { text: String(MAX_ITEM_NO + 1), want: null },
  ])('"$text"', ({ text, want }) => {
    const r = parseItemNo(text)
    expect(r.ok ? r.value : null).toBe(want)
  })
})

describe('itemShortName', () => {
  it.each([
    { name: 'from the tree label', label: '文书 / 办公室', path: 'root/文书/x', want: '办公室 0003' },
    { name: 'from the server path', label: null, path: 'root/文书/办公室', want: '办公室 0003' },
    { name: 'at the top level', label: null, path: 'root', want: '第 0003 件' },
  ])('$name', ({ label, path, want }) => {
    expect(itemShortName({ category_path: path, item_no: 3 }, label, 4)).toBe(want)
  })
})

it('pageEntries keeps page order and numbers', () => {
  const pages = [
    { file_id: 'f1', page_no: 1, file_name: 'a.jpg' },
    { file_id: 'f2', page_no: 2, file_name: 'b.jpg' },
  ] as ArchiveItemPage[]
  const entries = pageEntries(pages)
  expect(entries.map((e) => (e.kind === 'file' ? [e.file.file_id, e.file.sort_no] : null))).toEqual([
    ['f1', 1],
    ['f2', 2],
  ])
})
