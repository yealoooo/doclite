// 跟着"当前文件"取的一份数据（文件详情栏的快照和日志、归类信息、文件日志共用）：
// - 换文件、`refresh()` 变了以后去抖 FILE_LOAD_DELAY_MS 再取（方向键、Shift 选择、快速翻页时不连发）；
// - 换了文件（或没有文件）：马上清空，在途的请求作废；同一个文件刷新时先保留旧的内容；
// - 晚到的、已经不是当前文件的结果丢掉；失败时不留旧内容，只留错误。
import { onScopeDispose, ref, shallowRef, watch } from 'vue'

import { errorMessage } from '@/api/http'
import { latestOnly } from '@/lib/latest-only'

export const FILE_LOAD_DELAY_MS = 150

export interface FileLoadOptions<T> {
  /** 当前文件；null 时清空。 */
  fileId: () => string | null
  /** 变了就重新取（同一个文件），例如 SSE 的刷新计数。 */
  refresh: () => unknown
  fetch: (fileId: string) => Promise<T>
  /** 失败时的说明（默认 errorMessage）。 */
  errorText?: (e: unknown) => string
  /** 开始取时先清掉上次的错误（默认 true；false 时刷新期间错误照旧显示，取到结果再换）。 */
  clearErrorOnStart?: boolean
}

export function useFileLoad<T>(opts: FileLoadOptions<T>) {
  const data = shallowRef<T | null>(null)
  /** data 属于哪个文件。 */
  const loadedFor = ref<string | null>(null)
  const loading = ref(false)
  const error = ref<string | null>(null)
  const req = latestOnly()
  let timer: ReturnType<typeof setTimeout> | null = null
  const clearErrorOnStart = opts.clearErrorOnStart ?? true

  function reset() {
    req.cancel()
    data.value = null
    loadedFor.value = null
    loading.value = false
    error.value = null
  }

  async function load(fileId: string) {
    const isLatest = req.next()
    loading.value = true
    if (clearErrorOnStart) error.value = null
    try {
      const res = await opts.fetch(fileId)
      if (!isLatest() || opts.fileId() !== fileId) return
      data.value = res
      loadedFor.value = fileId
      error.value = null
    } catch (e) {
      if (!isLatest() || opts.fileId() !== fileId) return
      data.value = null
      loadedFor.value = null
      error.value = (opts.errorText ?? errorMessage)(e)
    } finally {
      if (isLatest()) loading.value = false
    }
  }

  watch(
    () => [opts.fileId(), opts.refresh()] as const,
    ([fileId], old) => {
      if (timer) clearTimeout(timer)
      if (!fileId || old?.[0] !== fileId) reset()
      if (!fileId) return
      loading.value = true
      timer = setTimeout(() => void load(fileId), FILE_LOAD_DELAY_MS)
    },
    { immediate: true },
  )
  onScopeDispose(() => {
    if (timer) clearTimeout(timer)
    req.cancel()
  })

  return { data, loadedFor, loading, error }
}
