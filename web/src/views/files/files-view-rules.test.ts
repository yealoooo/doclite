import { describe, expect, it } from 'vitest'

import type { FileEntry } from '@/api/types'
import { type Entry, fileKey, folderKey } from '@/components/files/entries'

import type { SelectionKind } from './file-action-rules'
import {
  detailTouched,
  FOLDER_SEALED_REASON,
  historyFileOf,
  historyStaysOn,
  locationOf,
  menuKindOf,
  pageNumbers,
  positionSavedText,
  rejectedCount,
  reorderBlockedReason,
  rescanFileOf,
  rescanTargetOf,
  SEALED_REASON,
  sealedCommandReason,
  searchQueryOf,
  selectionSummary,
  visibleFiles,
} from './files-view-rules'

const file = (id: string, over: Partial<FileEntry> = {}): FileEntry => ({
  folder_file_id: `ff-${id}`,
  file_id: id,
  file_name: `${id}.jpg`,
  sort_no: 1,
  review_status: 'pending',
  review_round: 1,
  version_no: 1,
  cataloged: false,
  created_at: '2026-01-01T00:00:00Z',
  ...over,
})
const fileEntry = (f: FileEntry): Entry => ({ kind: 'file', key: fileKey(f.file_id), file: f })
const folderEntry = (id: string): Entry => ({
  kind: 'folder',
  key: folderKey(id),
  folder: { id, folder_name: id, remark: null, path_code: '00001.', folder_count: 0, file_count: 0 },
})

describe('visibleFiles', () => {
  const files = [
    file('b', { file_name: 'b.jpg', sort_no: 1, review_status: 'rejected' }),
    file('a', { file_name: 'a.jpg', sort_no: 2 }),
    file('gone', { sort_no: 3, review_status: 'rejected' }),
  ]
  const missing = (id: string) => id === 'gone'

  it.each<[string, Parameters<typeof visibleFiles>[1], boolean, string[]]>([
    ['keeps scan order and drops missing files', 'scan', false, ['b', 'a']],
    ['sorts by name', 'name', false, ['a', 'b']],
    ['shows only rejected files when filtered', 'scan', true, ['b']],
  ])('%s', (_name, sort, rejectedOnly, ids) => {
    expect(visibleFiles(files, sort, rejectedOnly, missing).map((f) => f.file_id)).toEqual(ids)
  })

  it('counts rejected files that still exist', () => {
    expect(rejectedCount(files, missing)).toBe(1)
  })
})

it('numbers pages in scan order', () => {
  expect([...pageNumbers([file('x'), file('y')])]).toEqual([
    ['x', 1],
    ['y', 2],
  ])
})

it.each([
  [[{ folder_name: '项目' }], '/'],
  [[{ folder_name: '项目' }, { folder_name: '2025' }, { folder_name: '盒 1' }], '/2025/盒 1'],
])('location of %j is %s', (crumbs, loc) => {
  expect(locationOf(crumbs)).toBe(loc)
})

describe('reorderBlockedReason', () => {
  it.each([
    [{ sealed: true, searching: true, sort: 'name' as const }, SEALED_REASON],
    [{ sealed: false, searching: true, sort: 'scan' as const }, '搜索时不能调顺序'],
    [{ sealed: false, searching: false, sort: 'created' as const }, '按扫描顺序排列时才能调顺序（归档按扫描顺序排页）'],
    [{ sealed: false, searching: false, sort: 'scan' as const }, null],
  ])('%j → %s', (s, reason) => {
    expect(reorderBlockedReason(s)).toBe(reason)
  })
})

describe('sealedCommandReason', () => {
  it.each<{ name: string; sealed: boolean; kind: SelectionKind; folderSealed: boolean; cmd: 'rename' | 'delete' | 'copy'; want: string | null }>([
    { name: 'files in a sealed folder', sealed: true, kind: 'files', folderSealed: false, cmd: 'copy', want: SEALED_REASON },
    { name: 'a sealed subfolder cannot be renamed', sealed: false, kind: 'folder', folderSealed: true, cmd: 'rename', want: FOLDER_SEALED_REASON },
    { name: 'copy is not blocked by a sealed subfolder', sealed: false, kind: 'folder', folderSealed: true, cmd: 'copy', want: null },
    { name: 'a subfolder inside a sealed folder is judged by itself', sealed: true, kind: 'folder', folderSealed: false, cmd: 'delete', want: null },
    { name: 'nothing sealed', sealed: false, kind: 'file', folderSealed: false, cmd: 'delete', want: null },
  ])('$name', ({ name: _n, want, ...s }) => {
    expect(sealedCommandReason(s)).toBe(want)
  })
})

describe('selection-dependent actions', () => {
  const rejected = file('r', { review_status: 'rejected', version_no: 2 })
  it.each<[SelectionKind, FileEntry[], boolean, boolean]>([
    ['file', [rejected], true, true],
    ['file', [file('p')], false, false],
    ['files', [rejected, rejected], false, false],
  ])('%s %#: rescan %s, history %s', (kind, files, rescan, history) => {
    expect(!!rescanFileOf(kind, files)).toBe(rescan)
    expect(!!historyFileOf(kind, files)).toBe(history)
  })

  it('maps no selection to the blank-area menu', () => {
    expect(menuKindOf('none')).toBe('blank')
    expect(menuKindOf('mixed')).toBe('mixed')
  })
})

it.each([
  [[file('a')], 3, '已把「a.jpg」移到第 3 页'],
  [[file('a'), file('b')], 3, '已把 2 个文件移到第 3–4 页'],
])('position saved text %#', (files, n, text) => {
  expect(positionSavedText(files, n)).toBe(text)
})

it('builds a rescan target without the root folder in the path', () => {
  const f = file('r', { review_status: 'rejected', version_no: 3, review_round: 2 })
  expect(rescanTargetOf(f, { id: 'd', remark: '库房 1' }, '/2025/盒 1')).toMatchObject({
    folder_path: '2025/盒 1',
    folder_remark: '库房 1',
    version_no: 3,
    review_round: 2,
    last_reject: undefined,
  })
  expect(rescanTargetOf(f, { id: 'd', remark: null }, '/').folder_path).toBe('')
})

describe('detailTouched', () => {
  const focused = fileEntry(file('f1'))
  it.each([
    { name: 'event names the focused file', focused, files: ['f1'], folders: [], want: true },
    { name: 'event names other files only', focused, files: ['f2'], folders: ['d'], want: false },
    { name: 'oversized event touches the open folder', focused, files: [], folders: ['d'], want: true },
    { name: 'oversized event elsewhere', focused, files: [], folders: ['x'], want: false },
    { name: 'a folder is focused', focused: folderEntry('d'), files: [], folders: ['d'], want: false },
  ])('$name', ({ focused, files, folders, want }) => {
    expect(detailTouched({ focused, files: new Set(files), folders: new Set(folders), folderId: 'd' })).toBe(want)
  })
})

it.each([
  [{ back: '/files?folder=a' }, 'back', true],
  [{ back: '/catalog' }, 'back', false],
  [{ forward: '/files#x' }, 'forward', true],
  [null, 'back', false],
] as const)('history %j %s stays on the page: %s', (state, dir, want) => {
  expect(historyStaysOn(state, dir, '/files')).toBe(want)
})

it('trims the search text and caps it at 100 characters', () => {
  expect(searchQueryOf('  盒 1 ')).toBe('盒 1')
  expect(searchQueryOf('x'.repeat(120))).toHaveLength(100)
})

it('summarizes only files whose image info is known', () => {
  const info = new Map([
    ['a', { file_size: 100, dpi: 150, cover_url: null }],
    ['b', { file_size: 50, dpi: 300, cover_url: 'c' }],
  ])
  const s = selectionSummary([fileEntry(file('a')), fileEntry(file('b')), fileEntry(file('c')), folderEntry('d')], (id) => info.get(id))
  expect(s).toEqual({ bytes: 150, known: 2, lowDpi: 1, noCover: 1, folders: 1 })
})
