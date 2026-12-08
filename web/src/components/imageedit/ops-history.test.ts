import { describe, expect, it } from 'vitest'

import type { Op } from '@/lib/image-edit'

import { EMPTY_HISTORY, type OpsHistory, pushStep, redoStep, rollbackStep, stripManual, undoStep } from './ops-history'
import type { OpRow } from './ops-rules'

const GRAY: OpRow = { key: 1, op: { type: 'grayscale' } }
const HOLES: OpRow = { key: 2, op: { type: 'holes' } }
const ERASE: OpRow = { key: 3, op: { type: 'erase', boxes: [{ x: 0, y: 0, w: 1, h: 1 }] } as Op }

const types = (rows: OpRow[]) => rows.map((r) => r.op.type)

describe('ops history', () => {
  it('undoes and redoes, and a new step clears redo', () => {
    let h = pushStep(EMPTY_HISTORY, [GRAY])
    h = pushStep(h, [GRAY, HOLES])
    h = undoStep(h)!
    expect(types(h.rows)).toEqual(['grayscale'])
    h = redoStep(h)!
    expect(types(h.rows)).toEqual(['grayscale', 'holes'])
    h = undoStep(h)!
    h = pushStep(h, [])
    expect(h.future).toEqual([])
    expect(redoStep(h)).toBeNull()
  })

  it('merges a slider drag into one undo step', () => {
    let h = pushStep(EMPTY_HISTORY, [GRAY])
    h = pushStep(h, [HOLES], true)
    expect(h.past).toHaveLength(1)
    expect(types(undoStep(h)!.rows)).toEqual([])
  })

  it('has nothing to undo or roll back at the start', () => {
    expect(undoStep(EMPTY_HISTORY)).toBeNull()
    expect(rollbackStep(EMPTY_HISTORY)).toBeNull()
  })

  it('rolls back without offering a redo', () => {
    const h = rollbackStep(pushStep(EMPTY_HISTORY, [GRAY]))!
    expect(h.rows).toEqual([])
    expect(h.future).toEqual([])
  })

  it('strips hand-drawn rows everywhere and merges steps that became the same', () => {
    const h: OpsHistory = { rows: [GRAY, ERASE, HOLES], past: [[], [GRAY], [GRAY, ERASE]], future: [[ERASE]] }
    const s = stripManual(h)
    expect(types(s.rows)).toEqual(['grayscale', 'holes'])
    expect(s.past.map(types)).toEqual([[], ['grayscale']])
    expect(s.future.map(types)).toEqual([[]])
  })

  it('drops the last undo step when it now looks the same as the current rows', () => {
    const s = stripManual({ rows: [GRAY, ERASE], past: [[], [GRAY]], future: [] })
    expect(types(s.rows)).toEqual(['grayscale'])
    expect(s.past.map(types)).toEqual([[]])
  })
})
