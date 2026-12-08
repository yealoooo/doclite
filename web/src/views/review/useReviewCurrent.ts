// 审核台的"当前这一张"（ReviewView 用）：列表来了选哪张、当前这张被拿掉后看哪张、上一张下一张、审完跳到下一张待审、
// 预取的下一张。列表是 useMyReviews 的一部分，测试里换成假的。

import { computed, type Ref, watch } from 'vue'

import type { MyReviewItem } from '@/api/types'

import { nextPendingAfter as nextPending } from './review-gate'
import type { ListState } from './useMyReviews'

type Src<T> = { readonly value: T }

/** 用到的列表（useMyReviews 返回值的一部分）。 */
export interface CurrentList {
  items: Src<readonly MyReviewItem[]>
  state: Src<ListState>
  indexOf: Src<ReadonlyMap<string, number>>
  hasMore: Src<boolean>
  counts: Src<{ open: number } | null>
  get(fileId: string | null | undefined): MyReviewItem | undefined
  /** 加载下一页，返回有没有进展。 */
  loadMore(): Promise<boolean>
}

/** 审完之后跳到了哪：moved 跳到了下一张待审；unloaded 后面还有没加载出来的；done 都审完了；null 用户已经换了页。 */
export type JumpResult = 'moved' | 'unloaded' | 'done' | null

/** 打开时已加载的都审过了：最多往后取这么多页找第一张待审。 */
const SEEK_PAGES = 20

export function useReviewCurrent(list: CurrentList, currentId: Ref<string | null>, busyIds: ReadonlySet<string>) {
  /** 换了范围之后的第一批数据：当前文件不在里面时选第一个待审的（而不是"原来位置上的那个"）。 */
  let pickFresh = true
  /** 当前文件在列表里的位置（它被拿掉时，选同一个位置上的那个，即原来的下一个）。 */
  let lastIndex = 0
  let disposed = false

  const items = computed(() => list.items.value)
  const current = computed(() => list.get(currentId.value) ?? null)
  const currentIndex = computed(() => (currentId.value ? (list.indexOf.value.get(currentId.value) ?? -1) : -1))

  watch(
    () => [items.value, list.state.value] as const,
    ([list_, state]) => {
      if (state !== 'ready') return
      const id = currentId.value
      const i = id ? list.indexOf.value.get(id) : undefined
      if (i !== undefined) {
        lastIndex = i
        pickFresh = false
        return
      }
      if (!list_.length) {
        currentId.value = null
        return
      }
      if (pickFresh || !id) {
        pickFresh = false
        const first = list_.find((it) => it.status === 'open')
        goTo((first ?? list_[0]!).file_id)
        // 已加载的都审过了、后面还有没加载的待审：接着往后取，找到第一张待审。
        if (!first) void seekFirstPending()
        return
      }
      // 当前文件不在了（改派走了、删了）：看原来位置上的那个。
      goTo(list_[Math.min(lastIndex, list_.length - 1)]!.file_id)
    },
  )

  /** 换了范围（项目、文件夹）：下一批数据来了选第一张待审。 */
  function rescope() {
    pickFresh = true
  }

  /** 看这一页（缩略图那一排自己跟着滚到它）。 */
  function goTo(fileId: string) {
    currentId.value = fileId
    const i = list.indexOf.value.get(fileId)
    if (i !== undefined) lastIndex = i
  }

  /** 打开时已加载的那些都审过了：往后一页一页取，直到出现待审的（最多 SEEK_PAGES 页），跳过去。用户自己换了页就停。 */
  async function seekFirstPending() {
    const from = currentId.value
    for (let n = 0; n < SEEK_PAGES; n++) {
      if (disposed || currentId.value !== from || !list.hasMore.value || !(list.counts.value?.open ?? 0)) return
      const progressed = await list.loadMore()
      if (currentId.value !== from) return
      const first = items.value.find((it) => it.status === 'open')
      if (first) {
        goTo(first.file_id)
        return
      }
      if (!progressed) return
    }
  }

  /** 上一张、下一张（到底了先加载下一页）。 */
  async function step(delta: number) {
    const n = items.value.length
    if (!n) return
    let i = currentIndex.value
    if (i < 0) {
      goTo(items.value[0]!.file_id)
      return
    }
    let j = i + delta
    if (j >= n && list.hasMore.value) {
      const from = currentId.value
      await list.loadMore()
      if (currentId.value !== from) return
      i = currentIndex.value
      j = i + delta
    }
    j = Math.max(0, Math.min(items.value.length - 1, j))
    if (j !== i) goTo(items.value[j]!.file_id)
  }

  /** 下一张待审（规则见 review-gate 的 nextPendingAfter；后面还有页没加载时 null，由 jumpAfterReview 先加载）。 */
  function nextPendingAfter(fileId: string): string | null {
    return nextPending(items.value, list.indexOf.value.get(fileId) ?? -1, list.hasMore.value, busyIds)
  }

  /**
   * 通过、驳回之后跳到下一张待审；已加载的都审完了而后面还有页，先加载（没有进展——失败、正在整体重拉——就停下，
   * 不空转，审查第 1 轮）。
   */
  async function jumpAfterReview(fileId: string): Promise<JumpResult> {
    if (currentId.value !== fileId) return null
    let next = nextPendingAfter(fileId)
    while (!next && list.hasMore.value) {
      const progressed = await list.loadMore()
      if (currentId.value !== fileId) return null
      next = nextPendingAfter(fileId)
      if (!progressed) break
    }
    if (next) {
      goTo(next)
      return 'moved'
    }
    return list.hasMore.value ? 'unloaded' : 'done'
  }

  /** 预取：当前这张的下一张（A 会跳到的那张；当前不是待审时是列表里的下一个）。 */
  const nextTarget = computed(() => {
    const cur = current.value
    if (!cur) return null
    if (cur.status === 'open') return nextPendingAfter(cur.file_id)
    return items.value[currentIndex.value + 1]?.file_id ?? null
  })

  /** 页面卸载：在途的往后找不再继续。 */
  function dispose() {
    disposed = true
  }

  return { current, currentIndex, goTo, step, rescope, jumpAfterReview, nextTarget, dispose }
}
