// 审核的显示文字：审核人不能再审的原因、一个文件的分配行的状态。驳回原因的显示名在 lib/reject-reasons.ts。

import type { FileReviewRow, ReviewerProblem } from '@/api/types'

const PROBLEM_LABELS: Record<ReviewerProblem, string> = {
  disabled: '已停用',
  no_review_menu: '没有审核菜单',
  no_project_access: '已不能进入这个项目',
}

/** 审核人不能再审这个项目的原因（review-assignments 的 `problems`）。 */
function reviewerProblemLabel(problem: string): string {
  return PROBLEM_LABELS[problem as ReviewerProblem] ?? problem
}

/** 几个原因连成一句：`已停用、已不能进入这个项目`。 */
export function reviewerProblemsText(problems: readonly string[]): string {
  return problems.map(reviewerProblemLabel).join('、')
}

/** 一个文件的分配行（files/{fid}/reviews）的状态文字。 */
export function reviewRowLabel(row: Pick<FileReviewRow, 'status' | 'result'>): string {
  if (row.status === 'open') return '待审'
  if (row.status === 'cancelled') return '已取消'
  if (row.result === 'approved') return '通过'
  if (row.result === 'rejected') return '驳回'
  return row.status
}

/** 审这个快照的最近一条有结果的行（行按分配的先后；"版本和审核"时间线上写通过、驳回）。 */
export function resultForSnapshot(rows: readonly FileReviewRow[], snapshotId: string): FileReviewRow | null {
  for (let i = rows.length - 1; i >= 0; i--) {
    const r = rows[i]!
    if (r.snapshot_id === snapshotId && r.status === 'done' && r.result) return r
  }
  return null
}
