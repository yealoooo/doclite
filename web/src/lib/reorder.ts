// 拖动排先后（composables/useDragReorder）的纯规则：挪到第几个、放下的位置画线。改流程时的校正几行、管理流程里的流程都用。

/** 把一行挪到第 to 个：新的先后（挪不了、没动时为 null）。 */
export function moveKey<K>(keys: readonly K[], key: K, to: number): K[] | null {
  const from = keys.indexOf(key)
  if (from < 0 || to < 0 || to >= keys.length || to === from) return null
  const next = [...keys]
  next.splice(from, 1)
  next.splice(to, 0, key)
  return next
}

/** 拖到第 before 个的上面放下：挪到第几个（拿走它自己以后）。 */
export function dropIndex(from: number, before: number): number {
  return before > from ? before - 1 : before
}

/** 拖动时放下去的位置画一条线：在第几行的上面（最后一个时画在它下面）；放下不动的位置不画。 */
export function dropLine<K>(keys: readonly K[], key: K, dragKey: K | null, before: number): 'top' | 'bottom' | null {
  if (dragKey === null) return null
  const k = keys.indexOf(key)
  const from = keys.indexOf(dragKey)
  if (before === from || before === from + 1) return null
  if (k === before) return 'top'
  if (before === keys.length && k === keys.length - 1) return 'bottom'
  return null
}
