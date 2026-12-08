import { describe, expect, it } from 'vitest'

import type { FolderItem } from '@/api/types'
import { type BatchPage, type BatchStatus, HANDOFF_STATE_KEY, skipReasonText } from '@/lib/image-batch'

import {
  ADOPT_FINISHED_MS,
  batchDetailRows,
  filmMark,
  folderPathLabel,
  handoffOf,
  isSelfOrAncestor,
  liveDestText,
  newerVersionOf,
  type PageItem,
  recentCanUndo,
  saveScopes,
  shouldAdopt,
  visibleLive,
} from './image-view-rules'

const NOW = 1_000_000_000

function status(over: Partial<BatchStatus> = {}): BatchStatus {
  const counts = { total: 3, pending: 0, processing: 0, done: 2, skipped: 0, failed: 1, undo_done: 0, undo_skipped: 0, undo_failed: 0 }
  return { batch_id: 'b1', project_id: 'p', label: '', dest: { type: 'inplace' }, state: 'finished', paused_reason: null, counts, created_at: 0, finished_at: NOW - 1000, undone_at: null, ...over }
}

function page(over: Partial<BatchPage>): BatchPage {
  return { file_id: '', local_id: null, name: null, state: 'done', before: null, after: null, output: null, reason: null, error: null, undo: null, updated_at: 0, ...over }
}

const item = (key: string, rejected = false): PageItem => ({ key, name: key, fileId: key, ...(rejected ? { review_status: 'rejected' as const } : {}) })

describe('pages and source', () => {
  it('labels a folder by its path below the root, or the project name for the root', () => {
    const sub = { parent_id: 'r', folder_name: '卷二', ancestors: [{ folder_name: '根' }, { folder_name: '2024' }] } as FolderItem
    expect(folderPathLabel(sub, '项目')).toBe('2024/卷二')
    expect(folderPathLabel({ ...sub, parent_id: null, ancestors: [] }, '项目')).toBe('项目')
    expect(folderPathLabel(null, '项目')).toBe('')
    expect(folderPathLabel({ ...sub, folder_name: 'x'.repeat(300) }, '项目')).toHaveLength(200)
  })

  it.each([
    { name: 'page ids', state: { [HANDOFF_STATE_KEY]: ['a', 'b'] }, want: { folderId: 'f', ids: ['a', 'b'] } },
    { name: 'no state', state: null, want: null },
    { name: 'not strings', state: { [HANDOFF_STATE_KEY]: [1] }, want: null },
  ])('reads handed-off pages: $name', ({ state, want }) => {
    expect(handoffOf(state, 'f')).toEqual(want)
  })

  it('offers this page, the selection and all pages, counting rejected ones', () => {
    const all = [item('a', true), item('b'), item('c', true)]
    expect(saveScopes(all[0]!, all.slice(0, 2), all, '页')).toEqual([
      { key: 'one', label: '这一页', count: 1, rejected: 1 },
      { key: 'selected', label: '选中的 2 页', count: 2, rejected: 1 },
      { key: 'all', label: '全部 3 页', count: 3, rejected: 2 },
    ])
    expect(saveScopes(all[0]!, [all[0]!], [all[0]!], '张').map((s) => s.key)).toEqual(['one'])
    expect(saveScopes(null, [], all, '页')).toEqual([])
  })
})

describe('batches', () => {
  it('show an old batch only while it can still go on', () => {
    expect(visibleLive(status({ state: 'finished' }), null)).toBeNull()
    expect(visibleLive(status({ state: 'paused' }), null)?.batch_id).toBe('b1')
    expect(visibleLive(status({ state: 'finished' }), 'b1')?.batch_id).toBe('b1')
  })

  it.each([
    { name: 'a running batch', s: status({ state: 'running' }), here: false, want: true },
    { name: 'a just finished batch with pages here', s: status(), here: true, want: true },
    { name: 'a just finished batch elsewhere', s: status(), here: false, want: false },
    { name: 'a batch finished long ago', s: status({ finished_at: NOW - ADOPT_FINISHED_MS - 1 }), here: true, want: false },
    { name: 'the batch already shown', s: status({ state: 'running', batch_id: 'mine' }), here: true, want: false },
  ])('adopt $name: $want', ({ s, here, want }) => {
    expect(shouldAdopt(s, 'mine', here, NOW)).toBe(want)
  })

  it('mark pages only after they started and not while undoing', () => {
    expect(filmMark(status(), page({ state: 'failed' }))).toBe('failed')
    expect(filmMark(status(), page({ state: 'pending' }))).toBeNull()
    expect(filmMark(status({ state: 'undoing' }), page({ state: 'done' }))).toBeNull()
    expect(filmMark(null, page({ state: 'done' }))).toBeNull()
  })

  it('can undo a finished batch with done pages and nothing in flight', () => {
    expect(recentCanUndo(status())).toBe(true)
    expect(recentCanUndo(status({ state: 'running' }))).toBe(false)
    expect(recentCanUndo(status({ counts: { ...status().counts, processing: 1 } }))).toBe(false)
    expect(recentCanUndo(null)).toBe(false)
  })

  it('say where a finished download went', () => {
    expect(liveDestText(status({ dest: { type: 'local', path: 'D:/out' } }))).toBe('已存到 D:/out')
    expect(liveDestText(status({ dest: { type: 'folder', folder_id: 'f' } }))).toBe('已存到项目文件夹')
    expect(liveDestText(status())).toBe('')
    expect(liveDestText(status({ state: 'running', dest: { type: 'local', path: 'x' } }))).toBe('')
  })

  it('list failures first in the details, with names from the strip', () => {
    const pages: [string, BatchPage][] = [
      ['a', page({ state: 'skipped', reason: 'unchanged' })],
      ['b', page({ state: 'failed', error: { code: 'x', message: '坏了' } })],
      ['c', page({ state: 'done', unavailable: [{ type: 'seal', reason: '断网' }] })],
      ['d', page({ state: 'done' })],
    ]
    const rows = batchDetailRows(pages, 'live', (k) => (k === 'a' ? '第一张' : undefined))
    expect(rows.map((r) => [r.key, r.kind])).toEqual([
      ['b', 'failed'],
      ['a', 'skipped'],
      ['c', 'unavailable'],
    ])
    expect(rows[1]).toMatchObject({ name: '第一张', text: skipReasonText('unchanged') })
    expect(rows[0]!.name).toBe('第 2 页')
  })

  it('list pages the undo left alone for the recent batch', () => {
    const rows = batchDetailRows([['a', page({ undo: 'skipped' })], ['b', page({ undo: 'failed' })], ['c', page({ undo: 'done' })]], 'recent', () => undefined)
    expect(rows.map((r) => r.kind)).toEqual(['undo_failed', 'undo_skipped'])
  })
})

describe('folders and versions', () => {
  const parents: Record<string, string> = { c: 'b', b: 'a' }
  it.each([
    { id: 'c', of: 'c', want: true },
    { id: 'a', of: 'c', want: true },
    { id: 'c', of: 'a', want: false },
    { id: 'a', of: null, want: false },
  ])('$id is self or ancestor of $of: $want', ({ id, of, want }) => {
    expect(isSelfOrAncestor(id, of, (x) => parents[x])).toBe(want)
  })

  const base = { fileId: 'f', have: 2, source: { fileId: 'f' }, now: 3, waiting: false }
  it.each([
    { name: 'a newer version', o: {}, want: 'f:3' },
    { name: 'the same version', o: { now: 2 }, want: null },
    { name: 'no image info yet', o: { now: undefined }, want: null },
    { name: 'the editor is busy', o: { waiting: true }, want: null },
    { name: 'another page open', o: { source: { fileId: 'g' } }, want: null },
    { name: 'a local image', o: { have: null, source: { localId: 'l' } }, want: null },
  ])('notices $name', ({ o, want }) => {
    expect(newerVersionOf({ ...base, ...o })?.key ?? null).toBe(want)
  })
})
