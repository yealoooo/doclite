// "本次操作"的撤销、重做（纯函数）：rows 是现在的这一串，past、future 是撤销、重做能回到的。useOpsEditor 用。
// 没变的数组原样返回（同一个引用），调用方写回 shallowRef 时不会白触发。

import { isManualOp } from '@/lib/image-edit'

import { keyOf, type OpRow } from './ops-rules'

export interface OpsHistory {
  rows: OpRow[]
  past: OpRow[][]
  future: OpRow[][]
}

export const EMPTY_HISTORY: OpsHistory = { rows: [], past: [], future: [] }

/** 改成 next：现在的这一串进撤销（merge：同一次拖滑杆，不另算一步），重做清空。 */
export function pushStep(h: OpsHistory, next: OpRow[], merge = false): OpsHistory {
  return { rows: next, past: merge ? h.past : [...h.past, h.rows], future: [] }
}

/** 撤销一步（没有能撤销的时为 null）。 */
export function undoStep(h: OpsHistory): OpsHistory | null {
  if (!h.past.length) return null
  return { rows: h.past[h.past.length - 1]!, past: h.past.slice(0, -1), future: [...h.future, h.rows] }
}

/** 重做一步（没有能重做的时为 null）。 */
export function redoStep(h: OpsHistory): OpsHistory | null {
  if (!h.future.length) return null
  return { rows: h.future[h.future.length - 1]!, past: [...h.past, h.rows], future: h.future.slice(0, -1) }
}

/** 退回上一步、不进重做（框对不上现在的图时）；没有上一步时为 null。 */
export function rollbackStep(h: OpsHistory): OpsHistory | null {
  if (!h.past.length) return null
  return { rows: h.past[h.past.length - 1]!, past: h.past.slice(0, -1), future: h.future }
}

/**
 * 去掉手画的框和手拖的角度（换页时：它们只用于画它的那一页），撤销、重做里的也去掉。去掉后相邻两步一样的并成一步，撤销的最后
 * 一步和现在的一样时也去掉（撤销了看不出变化）。
 */
export function stripManual(h: OpsHistory): OpsHistory {
  const strip = (list: OpRow[]) => list.filter((r) => !isManualOp(r.op))
  const dedupe = (lists: OpRow[][]) => {
    const out: OpRow[][] = []
    for (const l of lists.map(strip)) if (!out.length || keyOf(out[out.length - 1]!) !== keyOf(l)) out.push(l)
    return out
  }
  const rows = strip(h.rows)
  return {
    rows,
    past: dedupe(h.past).filter((l, i, a) => i < a.length - 1 || keyOf(l) !== keyOf(rows)),
    future: dedupe(h.future),
  }
}
