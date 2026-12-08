import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { computed, effectScope, nextTick, ref, shallowRef } from 'vue'

import type { MyReviewItem } from '@/api/types'

import type { ListState } from './useMyReviews'
import { useReviewCurrent } from './useReviewCurrent'

/** 'o' 待审、'x' 审过的；file_id 按全局顺序 f0、f1……。 */
function rows(pattern: string, from = 0): MyReviewItem[] {
  return [...pattern].map((c, i) => ({ file_id: `f${from + i}`, status: c === 'o' ? 'open' : 'done' }) as MyReviewItem)
}

/** 假的列表：pages[0] 先加载，loadMore 一页一页往后加；stuck 时 loadMore 没有进展。 */
function fakeList(pages: string[]) {
  let next = 0
  const all = pages.map((p) => {
    const r = rows(p, next)
    next += p.length
    return r
  })
  const items = shallowRef<MyReviewItem[]>([])
  const state = ref<ListState>('loading')
  const loaded = ref(0)
  const stuck = ref(false)
  const indexOf = computed(() => new Map(items.value.map((it, i) => [it.file_id, i])))
  const list = {
    items,
    state,
    indexOf,
    hasMore: computed(() => loaded.value < all.length),
    counts: computed(() => ({ open: all.flat().filter((r) => r.status === 'open').length })),
    get: (id: string | null | undefined) => (id ? items.value[indexOf.value.get(id) ?? -1] : undefined),
    async loadMore() {
      await Promise.resolve()
      if (stuck.value || loaded.value >= all.length) return false
      items.value = [...items.value, ...all[loaded.value++]!]
      return true
    },
    /** 第一页到了。 */
    arrive() {
      items.value = [...all[0]!]
      loaded.value = 1
      state.value = 'ready'
    },
    review(id: string) {
      items.value = items.value.map((it) => (it.file_id === id ? { ...it, status: 'done' } : it))
    },
    stuck,
  }
  return list
}

let scope = effectScope()
afterEach(() => {
  scope.stop()
  scope = effectScope()
})

async function setup(pages: string[], busy: ReadonlySet<string> = new Set()) {
  const list = fakeList(pages)
  const currentId = ref<string | null>(null)
  const nav = scope.run(() => useReviewCurrent(list, currentId, busy))!
  list.arrive()
  await nextTick()
  await flushPromises()
  return { list, currentId, nav }
}

describe('useReviewCurrent', () => {
  it.each([
    { name: 'picks the first pending file of a fresh list', pages: ['xxox'], want: 'f2' },
    { name: 'falls back to the first file when nothing is pending', pages: ['xx'], want: 'f0' },
    { name: 'seeks through unloaded pages for the first pending file', pages: ['xx', 'xx', 'xo'], want: 'f5' },
  ])('$name', async ({ pages, want }) => {
    const { currentId } = await setup(pages)
    expect(currentId.value).toBe(want)
  })

  it('shows the file at the same position when the current one leaves the list', async () => {
    const { list, currentId, nav } = await setup(['oooo'])
    nav.goTo('f1')
    list.items.value = list.items.value.filter((it) => it.file_id !== 'f1')
    await nextTick()
    expect(currentId.value).toBe('f2')
  })

  it('clears the current file when the list becomes empty', async () => {
    const { list, currentId } = await setup(['oo'])
    list.items.value = []
    await nextTick()
    expect(currentId.value).toBeNull()
  })

  it('picks the first pending file again after a rescope', async () => {
    const { list, currentId, nav } = await setup(['oxo'])
    nav.goTo('f2')
    nav.rescope()
    list.items.value = rows('xo', 10)
    await nextTick()
    expect(currentId.value).toBe('f11')
  })

  it('steps forward into the next page and stops at the ends', async () => {
    const { currentId, nav } = await setup(['oo', 'oo'])
    nav.goTo('f1')
    await nav.step(1)
    expect(currentId.value).toBe('f2')
    await nav.step(-5)
    expect(currentId.value).toBe('f0')
  })

  it.each([
    { name: 'moves to the next pending file', pages: ['ooxo'], reviewed: 'f0', want: 'moved', current: 'f1' },
    { name: 'loads more pages to find the next pending file', pages: ['ox', 'xx', 'xo'], reviewed: 'f0', want: 'moved', current: 'f5' },
    { name: 'reports all done', pages: ['ox'], reviewed: 'f0', want: 'done', current: 'f0' },
  ])('after a review: $name', async ({ pages, reviewed, want, current }) => {
    const { list, currentId, nav } = await setup(pages)
    list.review(reviewed)
    expect(await nav.jumpAfterReview(reviewed)).toBe(want)
    expect(currentId.value).toBe(current)
  })

  it('reports unloaded pages when loading more makes no progress', async () => {
    const { list, nav } = await setup(['ox', 'xo'])
    list.review('f0')
    list.stuck.value = true
    expect(await nav.jumpAfterReview('f0')).toBe('unloaded')
  })

  it('does not jump when the user already moved on', async () => {
    const { list, currentId, nav } = await setup(['oox', 'oo'])
    list.review('f0')
    nav.goTo('f2')
    expect(await nav.jumpAfterReview('f0')).toBeNull()
    expect(currentId.value).toBe('f2')
  })

  it('prefetches the next pending file, skipping busy ones; for a reviewed file the next in the list', async () => {
    const { nav } = await setup(['ooxo'], new Set(['f1']))
    expect(nav.nextTarget.value).toBe('f3')
    nav.goTo('f2')
    expect(nav.nextTarget.value).toBe('f3')
  })
})
