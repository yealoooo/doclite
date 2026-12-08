// 修过的页"比上一版：<几步>"（审核台图上方的小条，ReviewView 用）：换页后停一下再取处理记录（快速翻页时中间那几张
// 不取），按"文件 + 当前版本"记住；取不到时只写"修过"（null）。

import { computed, onScopeDispose, ref, watch } from 'vue'

import { stepsSummary, type VersionHistory } from '@/lib/compare'

export interface EditedSource {
  fileId: string | null
  snapshotId: string | null
  /** 这一页是修过的、要显示。 */
  on: boolean
}

/** fetchHistory：取处理记录（客户端里是 compare-bridge 的 cachedHistory）；settleMs：换页后停多久再取。 */
export function useEditedSteps(
  source: () => EditedSource,
  fetchHistory: (fileId: string, snapshotId: string) => Promise<Pick<VersionHistory, 'versions'>>,
  settleMs: number,
) {
  const steps = ref<{ key: string; text: string } | null>(null)
  let timer: ReturnType<typeof setTimeout> | null = null

  function clearTimer() {
    if (timer) clearTimeout(timer)
    timer = null
  }

  watch(
    () => {
      const s = source()
      return [s.fileId, s.snapshotId, s.on] as const
    },
    ([fid, sid, on]) => {
      clearTimer()
      if (!on || !fid || !sid) return
      const key = `${fid}|${sid}`
      if (steps.value?.key === key) return
      timer = setTimeout(() => {
        timer = null
        fetchHistory(fid, sid).then(
          (h) => {
            const v = h.versions.find((x) => x.snapshot_id === sid)
            if (v) steps.value = { key, text: stepsSummary(v) }
          },
          () => {
            // 取不到就只写"修过"。
          },
        )
      }, settleMs)
    },
    { immediate: true },
  )
  onScopeDispose(clearTimer)

  /** "比上一版"后面的几步（还没取到、取不到、不是当前这一版的时为 null）。 */
  return computed(() => {
    const e = steps.value
    const s = source()
    return e && e.key === `${s.fileId}|${s.snapshotId}` ? e.text : null
  })
}
