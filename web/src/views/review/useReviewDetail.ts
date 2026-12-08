// 审核台当前文件的版本和审核记录（`GET /api/files/{fid}/snapshots`、`/reviews`，ReviewView 用）：换文件后停一下再取
// （快速翻页时中间那几张不取），只认最后一次的结果；按 C 时还没取到就马上取（ensure）。

import { computed, reactive, type Ref, watch } from 'vue'

import { getFileSnapshots } from '@/api/files'
import { errorMessage, HANDLE_ALL, isApiError } from '@/api/http'
import { getFileReviews } from '@/api/reviews'
import type { FileReviews, SnapshotItem } from '@/api/types'
import { latestOnly } from '@/lib/latest-only'

/** 换文件之后停多久再取。 */
export const DETAIL_SETTLE_MS = 120

export interface ReviewDetail {
  fileId: string | null
  snapshots: SnapshotItem[] | null
  reviews: FileReviews | null
  state: 'idle' | 'loading' | 'ready' | 'error'
  error: string | null
}

/** onGone：文件没了、不能看了（404、403），列表也该刷新它。 */
export function useReviewDetail(currentId: Readonly<Ref<string | null>>, onGone: (fileId: string) => void) {
  const detail = reactive<ReviewDetail>({ fileId: null, snapshots: null, reviews: null, state: 'idle', error: null })
  const req = latestOnly()
  let timer: ReturnType<typeof setTimeout> | null = null
  let inFlight: Promise<void> | null = null
  let disposed = false

  function clearTimer() {
    if (timer) clearTimeout(timer)
    timer = null
  }

  /** 取这个文件的版本和审核记录；quiet：同一个文件时不先清空（刷新时界面不闪）。 */
  function load(fileId: string, quiet = false): Promise<void> {
    if (disposed) return Promise.resolve()
    const isLatest = req.next()
    if (!quiet || detail.fileId !== fileId) {
      Object.assign(detail, { fileId, snapshots: null, reviews: null, state: 'loading', error: null })
    }
    inFlight = (async () => {
      try {
        const [snaps, revs] = await Promise.all([getFileSnapshots(fileId, HANDLE_ALL), getFileReviews(fileId, HANDLE_ALL)])
        if (!isLatest()) return
        Object.assign(detail, { snapshots: snaps.snapshots, reviews: revs, state: 'ready', error: null })
      } catch (e) {
        if (!isLatest()) return
        if (detail.state !== 'ready') {
          detail.state = 'error'
          detail.error = errorMessage(e)
        }
        if (isApiError(e) && (e.status === 404 || e.status === 403)) onGone(fileId)
      }
    })()
    return inFlight
  }

  watch(currentId, (fid) => {
    clearTimer()
    req.cancel()
    Object.assign(detail, { fileId: fid, snapshots: null, reviews: null, state: fid ? 'loading' : 'idle', error: null })
    inFlight = null
    if (!fid) return
    timer = setTimeout(() => {
      timer = null
      void load(fid)
    }, DETAIL_SETTLE_MS)
  })

  /** 等这个文件的详情取好（还在停顿里就马上取）。 */
  async function ensure(fileId: string) {
    if (detail.fileId === fileId && detail.state === 'ready') return
    if (timer) {
      clearTimer()
      await load(fileId)
      return
    }
    if (inFlight) await inFlight
    if (detail.fileId === fileId && detail.state !== 'ready') await load(fileId)
  }

  /** 详情是不是当前文件的。 */
  const forCurrent = computed(() => detail.fileId === currentId.value)

  /** 页面卸载：不再取，在途的结果不用。 */
  function dispose() {
    disposed = true
    clearTimer()
    req.cancel()
  }

  return { detail, forCurrent, load, ensure, dispose }
}
