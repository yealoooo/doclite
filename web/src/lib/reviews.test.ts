import { describe, expect, it } from 'vitest'

import type { FileReviewRow } from '@/api/types'

import { rejectReasonsText } from './reject-reasons'
import { resultForSnapshot, reviewerProblemsText, reviewRowLabel } from './reviews'

describe('review labels', () => {
  it('translates builtin reject reasons and keeps custom ones', () => {
    expect(rejectReasonsText(['blur', '页码不对', 'other'])).toBe('模糊、页码不对、其他')
    expect(rejectReasonsText(null)).toBe('')
  })

  it('translates reviewer problems and passes unknown ones through', () => {
    expect(reviewerProblemsText(['disabled', 'new_problem'])).toBe('已停用、new_problem')
  })

  it.each([
    [{ status: 'open', result: null }, '待审'],
    [{ status: 'cancelled', result: null }, '已取消'],
    [{ status: 'done', result: 'approved' }, '通过'],
    [{ status: 'done', result: 'rejected' }, '驳回'],
  ] as const)('reviewRowLabel %j', (row, label) => {
    expect(reviewRowLabel(row as Pick<FileReviewRow, 'status' | 'result'>)).toBe(label)
  })

  it('resultForSnapshot takes the latest finished row of that snapshot', () => {
    const rows = [
      { reviewer_id: 'r1', snapshot_id: 's1', status: 'done', result: 'rejected' },
      { reviewer_id: 'r2', snapshot_id: 's1', status: 'done', result: 'approved' },
      { reviewer_id: 'r3', snapshot_id: 's1', status: 'open', result: null },
      { reviewer_id: 'r4', snapshot_id: 's2', status: 'done', result: 'rejected' },
    ] as unknown as FileReviewRow[]
    expect(resultForSnapshot(rows, 's1')?.reviewer_id).toBe('r2')
    expect(resultForSnapshot(rows, 's3')).toBeNull()
  })
})
