// 按住把手拖动排先后（改流程时的校正几行、管理流程里的流程）：拖的时候按指针的高度算放在第几行的上面、画一条线，松手才交出新的
// 先后；拖到一半被打断（pointercancel、丢了指针捕获）不改。把手上按 ↑ ↓ 上移、下移一格，焦点留在这个把手上。
// 列表的元素挂到返回的 listEl 上，rows 选出参与排的行（和 keys 一一对应、同样的先后）；把手用 components/imageedit/DragHandle。
// 规则（挪到第几个、画线）在 lib/reorder。

import { nextTick, ref, shallowRef } from 'vue'

import { dropIndex, dropLine, moveKey } from '@/lib/reorder'

export function useDragReorder<K>(o: {
  /** 现在的先后。 */
  keys: () => readonly K[]
  /** listEl 里参与排的行（CSS 选择器）。 */
  rows: string
  /** 不能拖（正在算、正在存）。 */
  disabled: () => boolean
  /** 新的先后（变了才调）。 */
  reorder: (keys: K[]) => void | Promise<void>
}) {
  const listEl = ref<HTMLElement | null>(null)
  /** 正在拖的那一行。 */
  const dragging = shallowRef<K | null>(null)
  /** 放在第几行的上面（行数：放在最后）。 */
  const before = ref(-1)

  function moveTo(key: K, to: number) {
    const next = moveKey(o.keys(), key, to)
    return next ? o.reorder(next) : undefined
  }

  function start(e: PointerEvent, key: K) {
    if (o.disabled() || e.button !== 0) return
    e.preventDefault()
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    dragging.value = key
    before.value = o.keys().indexOf(key)
  }
  function abort() {
    dragging.value = null
    before.value = -1
  }
  function move(e: PointerEvent) {
    if (dragging.value === null || !listEl.value) return
    const els = [...listEl.value.querySelectorAll<HTMLElement>(o.rows)]
    let at = els.length
    for (let k = 0; k < els.length; k++) {
      const b = els[k]!.getBoundingClientRect()
      if (e.clientY < b.top + b.height / 2) {
        at = k
        break
      }
    }
    before.value = at
  }
  function end() {
    const key = dragging.value
    const at = before.value
    abort()
    if (key === null) return
    const from = o.keys().indexOf(key)
    if (from >= 0) void moveTo(key, dropIndex(from, at))
  }
  /** 把手上按 ↑ ↓。 */
  async function keydown(e: KeyboardEvent, key: K) {
    const dir = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
    if (!dir || o.disabled()) return
    e.preventDefault()
    const el = e.currentTarget as HTMLElement
    await moveTo(key, o.keys().indexOf(key) + dir)
    // 行按 key 复用，挪动 DOM 时把手丢了焦点：放回去。
    await nextTick()
    el.focus()
  }
  /** 这一行上要画的线。 */
  function lineOf(key: K): 'top' | 'bottom' | null {
    return dropLine(o.keys(), key, dragging.value, before.value)
  }

  return { listEl, dragging, start, move, end, abort, keydown, lineOf }
}

export type DragReorder<K> = ReturnType<typeof useDragReorder<K>>
