import { describe, expect, it } from 'vitest'

import type { FileReviewRow, SnapshotItem } from '@/api/types'

import { defaultComparePair, previousRejection, rejectionForSnapshot } from './review-file'

const row = (snapshot_id: string | null, status: string, result: string | null) => ({ snapshot_id, status, result }) as FileReviewRow
const snap = (id: string) => ({ snapshot_id: id }) as SnapshotItem

describe('previousRejection', () => {
  it('takes the latest non-cancelled rejection of another snapshot', () => {
    const rows = [row('s1', 'done', 'rejected'), row('s2', 'cancelled', 'rejected'), row('s3', 'done', 'rejected'), row('s4', 'open', null)]
    expect(previousRejection(rows, 's4')).toBe(rows[2])
    expect(previousRejection(rows, 's3')).toBe(rows[0])
  })

  it('is null on the first round or when the last round was not a rejection', () => {
    expect(previousRejection([row('s1', 'open', null)], 's1')).toBeNull()
    expect(previousRejection([row('s1', 'done', 'approved')], 's2')).toBeNull()
  })
})

describe('rejectionForSnapshot', () => {
  it('only counts finished rejections of that snapshot', () => {
    const rows = [row('s1', 'done', 'rejected'), row('s1', 'cancelled', 'rejected'), row('s2', 'done', 'rejected')]
    expect(rejectionForSnapshot(rows, 's1')).toBe(rows[0])
    expect(rejectionForSnapshot(rows, 's9')).toBeNull()
  })
})

describe('defaultComparePair', () => {
  const snaps = [snap('a'), snap('b'), snap('c')]
  it.each([
    ['previous rejected version on the left', row('a', 'done', 'rejected'), 'a'],
    ['falls back to the previous version', null, 'b'],
    ['rejection of the current version is ignored', row('c', 'done', 'rejected'), 'b'],
    ['rejected version no longer listed', row('x', 'done', 'rejected'), 'b'],
  ])('%s', (_n, prev, left) => {
    expect(defaultComparePair(snaps, prev)).toEqual({ left: snap(left), right: snap('c') })
  })

  it('needs two versions', () => {
    expect(defaultComparePair([snap('a')], null)).toBeNull()
  })
})
