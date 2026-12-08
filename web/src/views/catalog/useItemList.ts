// 归类页右栏的件列表（CatalogView 用）：按当前节点取列表（已经往下翻过的取回同样多，滚动位置不变）、往下翻、
// 用打开的件的详情更新列表里的一行（计数跟着改）。节点没了（404）交给页面处理。

import { ref } from 'vue'

import { listArchiveItems, MAX_ITEMS_PAGE } from '@/api/catalog'
import { errorMessage, HANDLE_ALL, isApiError } from '@/api/http'
import type { ArchiveItem, ArchiveItemList, ArchiveItemSummary } from '@/api/types'
import { latestOnly } from '@/lib/latest-only'

/** 一次取的件数。 */
export const ITEM_PAGE = 500

export type ItemCounts = ArchiveItemList['counts']

/**
 * 用详情更新列表里的这一行：没在列表里返回 null；不在这个节点里了（moved）就去掉这一行（页面再重取列表）；
 * 改了件号按件号重新排；状态、来源状态变了计数跟着改。
 */
export function applyItemToRows(
  rows: readonly ArchiveItemSummary[],
  counts: ItemCounts,
  it: ArchiveItem,
  listCategoryId: string | null,
): { rows: ArchiveItemSummary[]; counts: ItemCounts; moved: boolean } | null {
  const i = rows.findIndex((x) => x.id === it.id)
  if (i < 0) return null
  const old = rows[i]!
  if (it.category_id !== listCategoryId) return { rows: rows.filter((x) => x.id !== it.id), counts, moved: true }
  // 详情是摘要的超集：按列表行有的字段从详情里取。
  const row: Record<string, unknown> = { ...old }
  for (const k of Object.keys(old)) row[k] = it[k as keyof ArchiveItem]
  const next = [...rows]
  next[i] = row as unknown as ArchiveItemSummary
  if (old.item_no !== it.item_no) next.sort((a, b) => a.item_no - b.item_no || (a.id < b.id ? -1 : 1))
  let c = counts
  if (old.status !== it.status || old.source_status !== it.source_status) {
    c = { ...counts }
    c[old.status] = Math.max(0, c[old.status] - 1)
    c[it.status] += 1
    if (old.source_status === 'modifying') c.modifying = Math.max(0, c.modifying - 1)
    if (it.source_status === 'modifying') c.modifying += 1
  }
  return { rows: next, counts: c, moved: false }
}

export interface ItemListDeps {
  /** 当前节点（地址栏的 category）。 */
  categoryId: () => string | null
  /** 取列表时节点不存在了（404）。 */
  onGone: (categoryId: string) => void
}

export function useItemList(deps: ItemListDeps) {
  const items = ref<ArchiveItemSummary[]>([])
  const listTotal = ref(0)
  const listCounts = ref<ItemCounts>({ draft: 0, locked: 0, modifying: 0 })
  const nextCursor = ref<string | null>(null)
  const listState = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const listError = ref('')
  const loadingMore = ref(false)
  const loadMoreError = ref<string | null>(null)
  /** 列表属于哪个节点。 */
  let listCategoryId: string | null = null
  let loadedOnce = false
  const listReq = latestOnly()
  /** 最近一次取列表的"还是最新的吗"：往下翻只在它之后没有重取时用结果（往下翻不作废在途的重取）。 */
  let lastList = listReq.next()

  /** 没有节点、换项目：清空。 */
  function clear() {
    items.value = []
    listState.value = 'idle'
  }

  /** 要打开一个节点：换了节点时先清空、显示加载中（同一个节点保留现在的行）。 */
  function prepare(id: string) {
    if (listCategoryId === id) return
    items.value = []
    listState.value = 'loading'
  }

  /** 重新取列表；已经往下翻过的，取回同样多（滚动位置不变）。 */
  async function loadList() {
    const cid = deps.categoryId()
    if (!cid) return
    const isLatest = (lastList = listReq.next())
    const want = listCategoryId === cid ? Math.max(ITEM_PAGE, items.value.length) : ITEM_PAGE
    try {
      const collected: ArchiveItemSummary[] = []
      let cursor: string | null = null
      let total = 0
      let counts = { draft: 0, locked: 0, modifying: 0 }
      for (;;) {
        const limit = Math.min(MAX_ITEMS_PAGE, Math.max(ITEM_PAGE, want - collected.length))
        const res = await listArchiveItems(cid, { limit, cursor }, ['not_found'])
        if (!isLatest() || deps.categoryId() !== cid) return
        collected.push(...res.items)
        total = res.total
        counts = res.counts
        cursor = res.next_cursor
        if (!cursor || collected.length >= want) break
      }
      listCategoryId = cid
      items.value = collected
      listTotal.value = total
      listCounts.value = counts
      nextCursor.value = cursor
      listState.value = 'ready'
      loadMoreError.value = null
      loadedOnce = true
    } catch (e) {
      if (!isLatest()) return
      if (isApiError(e, 'not_found')) {
        deps.onGone(cid)
        return
      }
      if (listCategoryId === cid && items.value.length) return
      listState.value = 'error'
      listError.value = errorMessage(e)
    }
  }

  async function loadMore() {
    const cid = deps.categoryId()
    const cursor = nextCursor.value
    if (!cid || !cursor || loadingMore.value || listCategoryId !== cid) return
    const isLatest = lastList
    loadingMore.value = true
    try {
      const res = await listArchiveItems(cid, { limit: ITEM_PAGE, cursor }, HANDLE_ALL)
      if (!isLatest() || deps.categoryId() !== cid) return
      const have = new Set(items.value.map((i) => i.id))
      items.value = [...items.value, ...res.items.filter((i) => !have.has(i.id))]
      nextCursor.value = res.next_cursor
      listTotal.value = res.total
      listCounts.value = res.counts
      loadMoreError.value = null
    } catch (e) {
      if (isLatest()) loadMoreError.value = errorMessage(e)
    } finally {
      loadingMore.value = false
    }
  }

  /** 用详情更新列表里的这一行（计数跟着改）；不在这个节点里了就去掉，再重取列表。 */
  function patchRow(it: ArchiveItem) {
    const res = applyItemToRows(items.value, listCounts.value, it, listCategoryId)
    if (!res) return
    items.value = res.rows
    if (res.moved) {
      void loadList()
      return
    }
    listCounts.value = res.counts
  }

  /** 从列表里去掉一件（撤销归档、件没了）。 */
  function removeRow(id: string) {
    items.value = items.value.filter((x) => x.id !== id)
  }

  return {
    items,
    listTotal,
    listCounts,
    nextCursor,
    listState,
    listError,
    loadingMore,
    loadMoreError,
    clear,
    prepare,
    loadList,
    loadMore,
    patchRow,
    removeRow,
    /** 列表取到过（第一次连上实时通道时要不要补刷）。 */
    loadedOnce: () => loadedOnce,
    /** 作废在途的（卸载）。 */
    cancel: () => listReq.cancel(),
  }
}
