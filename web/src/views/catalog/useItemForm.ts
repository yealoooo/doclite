// 件详情（ItemDetail）的著录表单：题名和著录项的表单值、改了哪些（保存时只提交改过的项）、本地校验、409 之后的合并。
//
// - 著录项按 catalog-settings 的 item_fields；设置里已经删掉、库里还存着的著录项（orphanKeys）只能保留或清空；
// - 合并（mergeLatest）：没改过的项换成最新的值，改过的项保留，两边都改了的项记进 theirs（"别人改成了…"）。

import { computed, reactive, ref } from 'vue'

import type { ArchiveItem, FieldIssue, ItemFieldDef } from '@/api/types'
import { checkFieldValue, checkTitle, storedFieldText, TITLE_KEY } from '@/lib/catalog'

import type { FormBase } from './item-rules'

export function useItemForm(defs: () => ItemFieldDef[], locked: () => boolean) {
  /** 表单是从哪个版本开始编辑的；保存时带这个 row_version。 */
  const base = ref<FormBase | null>(null)
  const title = ref('')
  /** 著录项的表单值（设置里的和设置里已经没有、库里还存着的都在这里）。 */
  const values = reactive<Record<string, string>>({})
  /** 每一项开始编辑时的表单值（判断改没改过）。 */
  const initial = ref<Record<string, string>>({})
  /** 设置里已经没有、用户点了"清空"的著录项。 */
  const cleared = ref<Set<string>>(new Set())
  /** 每一项的错误（本地校验和 server 的 details.fields；`title` 是题名）。 */
  const errors = ref<Record<string, string>>({})
  /** 合并时两边都改了的项：key → 别人改成的值。 */
  const theirs = ref<Record<string, string>>({})

  /** 库里存着、设置里已经没有的著录项（按库里的顺序）。 */
  const orphanKeys = computed(() => {
    const known = new Set(defs().map((d) => d.key))
    return Object.keys(base.value?.extra ?? {}).filter((k) => !known.has(k))
  })

  /** 改过的著录项（只提交这些）：key → 新值（空串、清空为 null）。 */
  const changedExtra = computed(() => {
    const out: Record<string, string | null> = {}
    for (const d of defs()) {
      const v = (values[d.key] ?? '').trim()
      if (v !== (initial.value[d.key] ?? '').trim()) out[d.key] = v || null
    }
    for (const k of cleared.value) out[k] = null
    return out
  })
  const titleChanged = computed(() => !!base.value && title.value.trim() !== base.value.title.trim())
  /** 表单有改动（不管锁没锁）。 */
  const hasEdits = computed(() => titleChanged.value || Object.keys(changedExtra.value).length > 0)
  /** 有没保存的修改（已锁定的表单只读，不算）。 */
  const dirty = computed(() => !locked() && hasEdits.value)

  /** 表单换成这个版本（keepErrors：保留各项上的错误标记）。 */
  function reset(it: ArchiveItem, opts: { keepErrors?: boolean } = {}) {
    base.value = { row_version: it.row_version, title: it.title, extra: { ...it.extra_fields } }
    title.value = it.title
    for (const k of Object.keys(values)) delete values[k]
    const init: Record<string, string> = {}
    for (const d of defs()) init[d.key] = storedFieldText(it.extra_fields[d.key])
    for (const k of Object.keys(it.extra_fields)) if (!(k in init)) init[k] = storedFieldText(it.extra_fields[k])
    Object.assign(values, init)
    initial.value = init
    cleared.value = new Set()
    if (!opts.keepErrors) errors.value = {}
    theirs.value = {}
  }

  function defOf(key: string): ItemFieldDef | undefined {
    return defs().find((d) => d.key === key)
  }

  /** 本地校验改过的项（草稿规则：类型和格式）。 */
  function validateChanged(): Record<string, string> {
    const out: Record<string, string> = {}
    if (titleChanged.value) {
      const why = checkTitle(title.value.trim())
      if (why) out[TITLE_KEY] = why
    }
    for (const [k, v] of Object.entries(changedExtra.value)) {
      const d = defOf(k)
      if (!d || v === null) continue
      const why = checkFieldValue(d, v)
      if (why) out[k] = why
    }
    return out
  }

  /** 必填（含题名）为空的（必填在锁定时才查）。 */
  function missingRequired(): Record<string, string> {
    const out: Record<string, string> = {}
    if (!title.value.trim()) out[TITLE_KEY] = '题名不能为空'
    for (const d of defs()) if (d.required && !(values[d.key] ?? '').trim()) out[d.key] = `${d.label}不能为空`
    return out
  }

  function labelOf(key: string): string {
    return key === TITLE_KEY ? '题名' : (defOf(key)?.label ?? key)
  }

  /** server 标出的著录错误：每项取第一条。 */
  function setFieldErrors(list: FieldIssue[]) {
    const map: Record<string, string> = {}
    for (const f of list) map[f.key] ??= f.message
    errors.value = map
  }

  /** 别人改过（409）之后载入最新的：没改过的项换成最新的，改过的保留，两边都改了的标出来。返回给人看的说明。 */
  function mergeLatest(latest: ArchiveItem): string {
    const mineTitle = title.value
    const mine = { ...values }
    const startTitle = base.value?.title ?? ''
    const start = { ...initial.value }
    const userChangedTitle = titleChanged.value
    const userChanged = new Set(Object.keys(changedExtra.value))
    const keepCleared = new Set(cleared.value)
    reset(latest)
    const both: Record<string, string> = {}
    if (userChangedTitle) {
      title.value = mineTitle
      if (latest.title.trim() !== startTitle.trim() && latest.title.trim() !== mineTitle.trim()) both[TITLE_KEY] = latest.title
    }
    for (const k of userChanged) {
      if (keepCleared.has(k)) continue
      const now = storedFieldText(latest.extra_fields[k])
      values[k] = mine[k] ?? ''
      if (now.trim() !== (start[k] ?? '').trim() && now.trim() !== (mine[k] ?? '').trim()) both[k] = now
    }
    cleared.value = new Set([...keepCleared].filter((k) => k in latest.extra_fields))
    theirs.value = both
    const kept = [...(userChangedTitle ? [TITLE_KEY] : []), ...userChanged].map(labelOf)
    return (
      `别人在你编辑时修改了这个条目，已载入最新的第 ${latest.row_version} 版。` +
      (kept.length ? `你改过的${kept.join('、')}还在表单里，` : '') +
      (Object.keys(both).length ? `其中${Object.keys(both).map(labelOf).join('、')}别人也改了（见各项下面），` : '') +
      '请核对后再保存。'
    )
  }

  function clearOrphan(key: string) {
    cleared.value = new Set([...cleared.value, key])
  }
  function keepOrphan(key: string) {
    const next = new Set(cleared.value)
    next.delete(key)
    cleared.value = next
  }

  /** 一项改了：清掉它的错误。 */
  function onInput(key: string) {
    if (errors.value[key]) {
      const next = { ...errors.value }
      delete next[key]
      errors.value = next
    }
  }

  /** 著录表单里一项改了：写进表单值，清掉它的错误。 */
  function onField(key: string, value: string) {
    values[key] = value
    onInput(key)
  }

  return {
    base,
    title,
    values,
    initial,
    cleared,
    errors,
    theirs,
    orphanKeys,
    changedExtra,
    titleChanged,
    hasEdits,
    dirty,
    reset,
    validateChanged,
    missingRequired,
    setFieldErrors,
    mergeLatest,
    clearOrphan,
    keepOrphan,
    onInput,
    onField,
  }
}
