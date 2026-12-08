import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'

import { ApiError } from '@/api/http'
import type { ArchiveItem, ArchiveItemList, ArchiveItemSummary } from '@/api/types'
import { api } from '@/test/request'

import { applyItemToRows, ITEM_PAGE, useItemList } from './useItemList'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const row = (id: string, itemNo: number, over: Partial<ArchiveItemSummary> = {}) =>
  ({ id, item_no: itemNo, category_id: 'c', status: 'draft', source_status: 'sealed', title: id, ...over }) as ArchiveItemSummary
const detail = (r: ArchiveItemSummary, over: Partial<ArchiveItem> = {}) => ({ ...r, category_path: 'x', ...over }) as ArchiveItem

describe('applyItemToRows', () => {
  const rows = [row('a', 1), row('b', 2), row('c', 3)]
  const counts = { draft: 3, locked: 0, modifying: 0 }

  it('ignores items that are not listed', () => {
    expect(applyItemToRows(rows, counts, detail(row('z', 9)), 'c')).toBeNull()
  })

  it('drops an item that moved to another category', () => {
    const res = applyItemToRows(rows, counts, detail(rows[1]!, { category_id: 'other' }), 'c')!
    expect(res.moved).toBe(true)
    expect(res.rows.map((r) => r.id)).toEqual(['a', 'c'])
    expect(res.counts).toBe(counts)
  })

  it('copies only the summary fields from the detail', () => {
    const res = applyItemToRows(rows, counts, detail(rows[0]!, { title: 'new' }), 'c')!
    expect(res.rows[0]!.title).toBe('new')
    expect('category_path' in res.rows[0]!).toBe(false)
  })

  it('re-sorts when the item number changed', () => {
    const res = applyItemToRows(rows, counts, detail(rows[0]!, { item_no: 5 }), 'c')!
    expect(res.rows.map((r) => r.id)).toEqual(['b', 'c', 'a'])
  })

  it.each([
    { name: 'locked', over: { status: 'locked' as const }, want: { draft: 2, locked: 1, modifying: 0 } },
    { name: 'unsealed', over: { source_status: 'modifying' as const }, want: { draft: 3, locked: 0, modifying: 1 } },
    { name: 'unchanged', over: { title: 't' }, want: counts },
  ])('adjusts counts when $name', ({ over, want }) => {
    expect(applyItemToRows(rows, counts, detail(rows[0]!, over), 'c')!.counts).toEqual(want)
  })
})

describe('useItemList', () => {
  const ITEMS = (cid: string) => `GET /api/archive-categories/${cid}/items`
  const page = (ids: string[], next: string | null): ArchiveItemList => ({
    category_id: 'c',
    total: 1000,
    counts: { draft: 1, locked: 0, modifying: 0 },
    items: ids.map((id, i) => row(id, i + 1)),
    next_cursor: next,
  })
  const ids = (prefix: string, n: number) => Array.from({ length: n }, (_, i) => `${prefix}${i}`)

  let category: ReturnType<typeof ref<string | null>>
  let gone: string[]
  function setup() {
    category = ref<string | null>('c')
    gone = []
    return useItemList({ categoryId: () => category.value ?? null, onGone: (id) => gone.push(id) })
  }

  beforeEach(() => api.reset())

  it('reloads as many rows as were already scrolled into view', async () => {
    const list = setup()
    api.on(ITEMS('c'), (opts) => {
      const q = opts.query as { cursor?: string | null }
      return q.cursor ? page(ids('m', ITEM_PAGE), null) : page(ids('r', ITEM_PAGE), 'p2')
    })
    await list.loadList()
    await list.loadMore()
    expect(list.items.value).toHaveLength(2 * ITEM_PAGE)
    api.sent.length = 0
    await list.loadList()
    expect(list.items.value).toHaveLength(2 * ITEM_PAGE)
    expect(api.calls(ITEMS('c')).map((c) => (c.opts.query as { limit: number }).limit)).toEqual([2 * ITEM_PAGE, ITEM_PAGE])
    expect(list.listState.value).toBe('ready')
    expect(list.loadedOnce()).toBe(true)
  })

  it('drops a response when a newer load started or the category changed', async () => {
    const list = setup()
    const replies: ((v: ArchiveItemList) => void)[] = []
    api.on(ITEMS('c'), () => new Promise<ArchiveItemList>((r) => replies.push(r)))
    const first = list.loadList()
    const second = list.loadList()
    replies[1]!(page(['new'], null))
    replies[0]!(page(['old'], null))
    await Promise.all([first, second])
    expect(list.items.value.map((i) => i.id)).toEqual(['new'])

    const third = list.loadList()
    category.value = 'd'
    replies[2]!(page(['other'], null))
    await third
    expect(list.items.value.map((i) => i.id)).toEqual(['new'])
  })

  it('drops a load-more page when a reload started meanwhile', async () => {
    const list = setup()
    api.on(ITEMS('c'), () => page(['a'], 'p2'))
    await list.loadList()
    let replyMore!: (v: ArchiveItemList) => void
    api.on(ITEMS('c'), (opts) =>
      (opts.query as { cursor?: string }).cursor ? new Promise<ArchiveItemList>((r) => (replyMore = r)) : page(['a', 'b'], null),
    )
    const more = list.loadMore()
    await list.loadList()
    replyMore(page(['stale'], null))
    await more
    expect(list.items.value.map((i) => i.id)).toEqual(['a', 'b'])
  })

  it('reports a deleted category and keeps rows on other errors', async () => {
    const list = setup()
    api.on(ITEMS('c'), () => page(['a'], null))
    await list.loadList()
    api.on(ITEMS('c'), () => {
      throw new ApiError(500, 'internal', 'boom')
    })
    await list.loadList()
    expect([list.listState.value, list.items.value.length]).toEqual(['ready', 1])
    api.on(ITEMS('c'), () => {
      throw new ApiError(404, 'not_found', 'gone')
    })
    await list.loadList()
    expect(gone).toEqual(['c'])
  })

  it('shows an error when the first load fails', async () => {
    const list = setup()
    api.on(ITEMS('c'), () => {
      throw new ApiError(500, 'internal', 'boom')
    })
    await list.loadList()
    expect(list.listState.value).toBe('error')
    expect(list.listError.value).not.toBe('')
  })

  it('reloads after patching in an item that moved away', async () => {
    const list = setup()
    api.on(ITEMS('c'), () => page(['a', 'b'], null))
    await list.loadList()
    api.sent.length = 0
    list.patchRow(detail(row('a', 1), { category_id: 'elsewhere' }))
    expect(list.items.value.map((i) => i.id)).toEqual(['b'])
    expect(api.calls(ITEMS('c'))).toHaveLength(1)
  })
})
