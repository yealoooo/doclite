// 审核台在壳里给下一张提前切块（ReviewView 用）：当前这张的分块描述取到了（开始画块，或已经画完）再给下一张切，
// 不和当前这张抢切块名额；每个版本只切一次，失败的（不在来源记录里、信息过期）之后还可以再切。

import { ref, watch } from 'vue'

import type { ViewerStatus } from '@/components/viewer/ImageViewer.vue'

export interface PrepareSource {
  current: string | null
  /** 当前这张原图的状态（还没到时 null）。 */
  phase: ViewerStatus['phase'] | null
  step: ViewerStatus['step'] | null
  /** 下一张（A 会跳到的那张）。 */
  next: string | null
  /** 下一张的图片信息（还没取到时 undefined）。 */
  nextInfo: { snapshot_id: string; original_url?: string | null } | undefined
}

/** 记住切过的版本最多这么多个，多了清空重记。 */
const PREPARED_MAX = 1000

/** enabled：在壳里（有本机切块）；prepare：切块（image-cache 的 prepareTiles）。 */
export function usePrepareNext(
  source: () => PrepareSource,
  enabled: () => boolean,
  prepare: (info: { file_id: string; snapshot_id: string }) => Promise<unknown>,
) {
  const prepared = new Set<string>()
  /** 最近一次提前切好的 file_id（截图脚本看 data-prepared）。 */
  const lastPrepared = ref<string | null>(null)

  watch(
    () => {
      const s = source()
      return [s.current, s.phase, s.step, s.next, s.nextInfo] as const
    },
    ([cur, ph, st, next, nextInfo]) => {
      if (!enabled() || !cur || !next) return
      if (ph !== 'ready' && !(ph === 'loading' && st === 'render')) return
      if (!nextInfo) return
      if (!nextInfo.original_url || prepared.has(nextInfo.snapshot_id)) return
      if (prepared.size > PREPARED_MAX) prepared.clear()
      prepared.add(nextInfo.snapshot_id)
      prepare({ file_id: next, snapshot_id: nextInfo.snapshot_id })
        .then(() => {
          lastPrepared.value = next
        })
        .catch(() => {
          // 只是提前切块，看到它时照常切。
          prepared.delete(nextInfo.snapshot_id)
        })
    },
  )

  return lastPrepared
}
