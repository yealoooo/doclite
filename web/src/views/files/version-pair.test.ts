import { describe, expect, it } from 'vitest'

import type { FileLog, SnapshotItem } from '@/api/types'

import { neighbourIds, versionPair } from './version-pair'

const snap = (no: number): SnapshotItem => ({ snapshot_id: `s${no}`, version_no: no, snapshot_type: no === 1 ? 'upload' : 'rescan' }) as SnapshotItem
const reject = (no: number, reasons?: string[]): FileLog =>
  ({ id: no, action: 'reject', operator_id: 'u', operator_name: 'u', created_at: '', detail: { version_no: no, reasons, comment: '糊了' } }) as FileLog

describe('versionPair', () => {
  const list = [snap(1), snap(2), snap(3), snap(4)]

  it.each<[string, FileLog[], number]>([
    ['compares with the last rejected version', [reject(2, ['blur'])], 2],
    ['falls back to the previous version without rejections', [], 3],
    ['ignores rejections of the current version', [reject(4)], 3],
  ])('%s', (_name, logs, left) => {
    const p = versionPair(list, logs)
    if (typeof p === 'string') throw new Error(p)
    expect([p.left.versionNo, p.right.versionNo]).toEqual([left, 4])
    expect(p.right.label).toMatch(/· 当前$/)
  })

  it('carries the reject reasons onto the side', () => {
    const p = versionPair(list, [reject(2, ['blur'])])
    if (typeof p === 'string') throw new Error(p)
    expect(p.left.rejectReasons).toEqual(['blur'])
    expect(p.left.rejectComment).toBe('糊了')
    expect(p.right.rejectReasons).toBeNull()
  })

  it('uses the chosen pair', () => {
    const p = versionPair(list, [], ['s1', 's3'])
    if (typeof p === 'string') throw new Error(p)
    expect([p.left.versionNo, p.right.versionNo]).toEqual([1, 3])
  })

  it.each<[string, SnapshotItem[], readonly [string, string] | undefined, string]>([
    ['one version', [snap(1)], undefined, '这个文件只有一个版本，没有可以对比的'],
    ['unknown pair', [snap(1), snap(2)], ['s1', 's9'], '取不到选的版本，请重新打开对比'],
  ])('explains why it cannot compare: %s', (_name, l, pair, msg) => {
    expect(versionPair(l, [], pair)).toBe(msg)
  })
})

it.each([
  [0, ['a', 'b']],
  [1, ['b', 'a', 'c']],
  [2, ['c', 'b']],
  [-1, ['z']],
])('prefetches neighbours of position %i', (i, ids) => {
  const files = [{ file_id: 'a' }, { file_id: 'b' }, { file_id: 'c' }]
  expect(neighbourIds(files, i < 0 ? 'z' : files[i]!.file_id, i)).toEqual(ids)
})
