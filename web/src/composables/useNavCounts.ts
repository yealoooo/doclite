// 侧栏菜单后面的两个数（M17，requirements 5.13"外壳"）：
// - "审核"后面：当前项目里我的待审数（`GET /api/me/reviews?project_id=&limit=1` 的 counts.open，有 review 菜单才取）；
// - "审核分配"后面：当前项目的待分配数（`GET /api/projects/{pid}/review-summary` 的 counts.unassigned，有
//   review_assign 菜单才取）。
// 取不到（没有项目、没有菜单、请求失败）就是 null，侧栏不显示；0 也不显示。
//
// 什么时候重取：换项目、换页（页面没开实时连接时只有这个时机）、当前页面的实时连接收到 `files.changed`、`resync`
// （旁听，不另开连接，见 useProjectStream 的 onProjectEvent）。都经过 useEventBatch 合批：最后一次起 1 秒、最多等
// 3 秒，连续不断有事件时（上传、批量操作）最多 10 秒一次；上一轮没回来不叠加。

import { computed, onScopeDispose, ref, watch } from 'vue'
import { useRoute } from 'vue-router'

import { HANDLE_ALL, request } from '@/api/http'
import type { MyReviews, ReviewSummary } from '@/api/types'
import { onProjectEvent, useEventBatch } from '@/composables/useProjectStream'
import { useProjectStore } from '@/stores/project'
import { useSessionStore } from '@/stores/session'

export function useNavCounts() {
  const session = useSessionStore()
  const project = useProjectStore()
  const route = useRoute()

  /** 菜单码 → 数；没有或取不到的不在里面。 */
  const review = ref<number | null>(null)
  const assign = ref<number | null>(null)
  const counts = computed<Record<string, number | null>>(() => ({ review: review.value, review_assign: assign.value }))

  /** 失败不提示、403 不走全局处理（侧栏的数只是顺带显示）。 */
  const quiet = { handle: HANDLE_ALL, quiet403: true } as const

  async function load() {
    const pid = project.currentId
    const wantReview = !!pid && session.menuCodes.has('review')
    const wantAssign = !!pid && session.menuCodes.has('review_assign')
    if (!wantReview) review.value = null
    if (!wantAssign) assign.value = null
    await Promise.all([
      wantReview &&
        request<MyReviews>('/api/me/reviews', { query: { project_id: pid, limit: 1 }, ...quiet }).then(
          (r) => {
            if (project.currentId === pid) review.value = r.counts.open
          },
          () => {
            if (project.currentId === pid) review.value = null
          },
        ),
      wantAssign &&
        request<ReviewSummary>(`/api/projects/${pid}/review-summary`, quiet).then(
          (r) => {
            if (project.currentId === pid) assign.value = r.counts.unassigned
          },
          () => {
            if (project.currentId === pid) assign.value = null
          },
        ),
    ])
  }

  const batch = useEventBatch(load, { debounceMs: 1000, maxWaitMs: 3000, burstMaxWaitMs: 10_000 })

  // 换项目、菜单变了：马上取（旧项目的数先清掉）。
  watch(
    () => [project.currentId, session.menuCodes.has('review'), session.menuCodes.has('review_assign')] as const,
    () => {
      review.value = null
      assign.value = null
      batch.cancel()
      void load()
    },
    { immediate: true },
  )
  watch(() => route.path, batch.schedule)
  const off = onProjectEvent((e) => {
    if (e.project_id !== project.currentId) return
    if (e.type === 'files.changed' || e.type === 'resync') batch.schedule()
  })
  onScopeDispose(off)

  return { counts }
}
