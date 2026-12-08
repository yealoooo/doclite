import { describe, expect, it } from 'vitest'

import type { FileEntry, SubfolderEntry } from '@/api/types'

import { deletePlan, movePlan, remainingAfterDelete, type SelectionKind, selectionKind, uploadResultText } from './file-action-rules'

const file = (id: string): FileEntry => ({
  folder_file_id: `ff-${id}`,
  file_id: id,
  file_name: `${id}.jpg`,
  sort_no: 1,
  review_status: 'pending',
  review_round: 1,
  version_no: 1,
  cataloged: false,
  created_at: '2026-01-01T00:00:00Z',
})
const folder = (id: string, over: Partial<SubfolderEntry> = {}): SubfolderEntry => ({
  id,
  folder_name: id,
  remark: null,
  path_code: '00001.00002.',
  folder_count: 0,
  file_count: 0,
  ...over,
})

it.each<[number, number, SelectionKind]>([
  [0, 0, 'none'],
  [1, 0, 'file'],
  [3, 0, 'files'],
  [0, 1, 'folder'],
  [0, 2, 'folders'],
  [1, 1, 'mixed'],
])('%i files and %i folders are %s', (f, d, kind) => {
  expect(selectionKind(f, d)).toBe(kind)
})

describe('movePlan', () => {
  it('moves selected files anywhere but the current folder', () => {
    const plan = movePlan('files', [file('a'), file('b')], [], 'cur')
    expect(plan).toMatchObject({ what: 'files', title: '把 2 个文件移动到…', exclude: [], disabledIds: ['cur'] })
  })

  it('keeps a folder out of its own subtree', () => {
    const plan = movePlan('folder', [], [folder('d', { path_code: '00001.00007.' })], 'cur')
    expect(plan).toMatchObject({ what: 'folder', title: '把文件夹「d」移动到…', exclude: [{ path_code: '00001.00007.' }] })
  })

  it.each<[SelectionKind, string | null]>([
    ['folders', '文件夹一次只能移动一个，请只选一个文件夹'],
    ['mixed', '文件夹和文件要分开移动：文件可以多选一起移，文件夹一次移一个'],
    ['none', null],
  ])('%s gives a hint instead', (kind, hint) => {
    expect(movePlan(kind, [file('a')], [folder('d'), folder('e')], 'cur')).toBe(hint)
  })
})

describe('deletePlan', () => {
  it.each([
    [folder('d', { folder_count: 2, file_count: 5 }), '它里面的 2 个子文件夹、5 个文件（以及更深的各层）会一起删除。'],
    [folder('d'), '这是一个空文件夹。'],
  ])('describes what goes with folder %#', (f, start) => {
    const plan = deletePlan('folder', [], [f])
    expect(typeof plan === 'object' && plan?.description.startsWith(start)).toBe(true)
  })

  it.each([
    [[file('a')], '删除「a.jpg」？'],
    [[file('a'), file('b')], '删除选中的 2 个文件？'],
  ])('titles a file deletion %#', (files, title) => {
    expect(deletePlan(files.length === 1 ? 'file' : 'files', files, [])).toMatchObject({ title, folder: null })
  })

  it('refuses several folders with a hint', () => {
    expect(deletePlan('folders', [], [folder('d'), folder('e')])).toBe('文件夹一次只能删除一个，请只选一个文件夹')
  })
})

it('keeps only the files after a failed batch', () => {
  const files = [file('a'), file('b'), file('c')]
  const rest = remainingAfterDelete(files, 2)
  expect(rest.files.map((f) => f.file_id)).toEqual(['c'])
  expect(rest.title).toBe('删除剩下的 1 个文件？')
})

describe('uploadResultText', () => {
  it('reports added files and the first skipped reason', () => {
    const t = uploadResultText({ added: [1, 2], skipped: [{ reason: '不是图片' }, { reason: '太大' }] }, '盒 1')
    expect(t).toEqual({ success: true, title: '已加入上传队列：2 个文件，传到「盒 1」', description: '上传进度在「扫描上传」页查看；跳过 2 个（不是图片 等）' })
  })

  it('says nothing was added', () => {
    expect(uploadResultText({ added: [], skipped: [{ reason: '不是图片' }] }, '盒 1')).toEqual({
      success: false,
      title: '没有加入上传队列的文件；跳过 1 个（不是图片）',
    })
  })
})
