// 归类页两栏上半部分目录树的高度（TreeSplit 用）：占这一栏（树、分隔条、路径、内容）高度的比例，0 是收起（只剩路径和
// 内容）。按栏记在本机（localStorage，像侧栏收起那样），读不到、写坏了按默认值。
// - `size`：现在的比例，0 到 TREE_MAX；`last`：最近一次展开时的比例（收起后点按钮、双击分隔条恢复到它）。
// - 拖分隔条时树矮于 TREE_SNAP_PX 就算收起。

import { useLocalStorage } from '@vueuse/core'

/** 默认占 40%。 */
export const TREE_DEFAULT = 0.4
/** 最多占 80%，下面的内容至少留一些。 */
export const TREE_MAX = 0.8
/** 拖到比这还矮（像素）就收起。 */
export const TREE_SNAP_PX = 40

export interface TreeSplit {
  size: number
  last: number
}

const DEFAULT_SPLIT: TreeSplit = { size: TREE_DEFAULT, last: TREE_DEFAULT }

function clamp(v: number): number {
  return Math.min(TREE_MAX, Math.max(0, v))
}

/** localStorage 里的值（`{"size":0.4,"last":0.4}`）；读不懂的按默认值。 */
export function parseTreeSplit(raw: string | null): TreeSplit {
  if (!raw) return { ...DEFAULT_SPLIT }
  try {
    const v = JSON.parse(raw) as Partial<TreeSplit> | null
    const size = typeof v?.size === 'number' && Number.isFinite(v.size) ? clamp(v.size) : TREE_DEFAULT
    const last = typeof v?.last === 'number' && Number.isFinite(v.last) && v.last > 0 ? clamp(v.last) : TREE_DEFAULT
    return { size, last: size > 0 ? size : last }
  } catch {
    return { ...DEFAULT_SPLIT }
  }
}

/** 一键收起、展开：展开时回到上次的高度。 */
export function toggleTree(s: TreeSplit): TreeSplit {
  if (s.size > 0) return { size: 0, last: s.size }
  return { size: s.last > 0 ? s.last : TREE_DEFAULT, last: s.last > 0 ? s.last : TREE_DEFAULT }
}

/** 拖分隔条：树拖到 `px` 高，这一栏高 `totalPx`；太矮算收起（`last` 留着拖之前的高度）。 */
export function resizeTree(start: TreeSplit, px: number, totalPx: number): TreeSplit {
  if (totalPx <= 0) return start
  if (px < TREE_SNAP_PX) return { size: 0, last: start.size > 0 ? start.size : start.last }
  const size = clamp(px / totalPx)
  return { size, last: size }
}

/** 这一栏记在本机的树高（`pane` 是栏的名字）。 */
export function useTreeSplit(pane: string) {
  return useLocalStorage<TreeSplit>(`doclite.catalog.tree.${pane}`, { ...DEFAULT_SPLIT }, {
    serializer: { read: parseTreeSplit, write: (v) => JSON.stringify(v) },
  })
}
