<script setup lang="ts">
// 审核分配页的 ⓘ 详情栏（requirements 5.13；默认收起）：选中一个文件时显示它现在的状态、审核人、每一轮的分配
// （`GET /api/files/{fid}/reviews`，含已取消的）和操作日志。分配、改派、撤回通过在工具栏和选择栏（ReviewAssignView）。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import { errorMessage, HANDLE_ALL } from '@/api/http'
import { getFileReviews } from '@/api/reviews'
import type { FileEntry, FileReviews } from '@/api/types'
import FileCover from '@/components/files/FileCover.vue'
import FileLogList from '@/components/files/FileLogList.vue'
import { reviewStatusOf } from '@/lib/files'
import { formatDateTime } from '@/lib/format'
import { latestOnly } from '@/lib/latest-only'
import { rejectReasonLabel } from '@/lib/reject-reasons'
import { reviewRowLabel } from '@/lib/reviews'
import { useImageInfoStore } from '@/stores/image-info'

const props = defineProps<{
  selectedFiles: FileEntry[]
  /** 变了就重新取选中文件的分配和日志。 */
  refreshToken: number
  canSeeLogs: boolean
}>()

const images = useImageInfoStore()

// ---------- 选中一个文件：分配记录 ----------

const single = computed(() => (props.selectedFiles.length === 1 ? props.selectedFiles[0]! : null))
const reviews = ref<FileReviews | null>(null)
const reviewsFor = ref<string | null>(null)
const reviewsLoading = ref(false)
const reviewsError = ref<string | null>(null)
let timer: ReturnType<typeof setTimeout> | null = null
const reviewsReq = latestOnly()

async function loadReviews(fileId: string) {
  const isLatest = reviewsReq.next()
  reviewsLoading.value = true
  reviewsError.value = null
  try {
    const res = await getFileReviews(fileId, HANDLE_ALL)
    if (!isLatest() || single.value?.file_id !== fileId) return
    reviews.value = res
    reviewsFor.value = fileId
  } catch (e) {
    if (!isLatest() || single.value?.file_id !== fileId) return
    reviews.value = null
    reviewsFor.value = null
    reviewsError.value = errorMessage(e)
  } finally {
    if (isLatest()) reviewsLoading.value = false
  }
}

watch(
  () => [single.value?.file_id ?? null, single.value?.review_status, props.refreshToken] as const,
  ([fileId], old) => {
    if (timer) clearTimeout(timer)
    if (!fileId || old?.[0] !== fileId) {
      reviewsReq.cancel()
      reviews.value = null
      reviewsFor.value = null
      reviewsError.value = null
      reviewsLoading.value = false
    }
    if (!fileId) return
    images.request([fileId])
    reviewsLoading.value = true
    timer = setTimeout(() => void loadReviews(fileId), 150)
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  if (timer) clearTimeout(timer)
  reviewsReq.cancel()
})

const current = computed(() => (reviews.value && reviewsFor.value === single.value?.file_id ? reviews.value : null))
/** 文件现在的状态：分配记录取到了用它（更新），否则用列表里的。 */
const status = computed(() => current.value?.review_status ?? single.value?.review_status ?? 'unassigned')
const openRow = computed(() => current.value?.reviews.find((r) => r.status === 'open') ?? null)
/** 每一轮的分配，新的在前（含已取消的）。 */
const history = computed(() => (current.value ? [...current.value.reviews].reverse() : []))
/** 最近一次有结论的那一行（按分配的先后，最新的在后）。 */
const lastDone = computed(() =>
  current.value ? [...current.value.reviews].reverse().find((r) => r.status === 'done') : undefined,
)
/**
 * 审核人一栏（审查第 1 轮：只在文件现在就是这个状态时写"通过：某人""驳回：某人"）：
 * 待审写 open 那一行的审核人；通过、驳回写最近一次给出这个结论的人；待分配写"现在没有分给谁"。
 */
const reviewerLine = computed<{ label: string; name: string | null } | null>(() => {
  const cur = current.value
  if (!cur) return null
  if (openRow.value) return { label: '审核人', name: openRow.value.reviewer_name }
  const done = lastDone.value
  if (status.value === 'approved' && done?.result === 'approved') return { label: '通过', name: done.reviewer_name }
  if (status.value === 'rejected' && done?.result === 'rejected') return { label: '驳回', name: done.reviewer_name }
  if (status.value === 'unassigned') return { label: '现在没有分给谁', name: null }
  return { label: '审核人', name: '—' }
})
</script>

<template>
  <aside class="ui-inspector px-4 py-3.5" data-testid="assign-panel">
    <template v-if="single">
      <div class="flex flex-col gap-3" data-testid="single-file" :data-file-id="single.file_id">
        <div class="flex gap-3">
          <FileCover
            :file-id="single.file_id"
            :info="images.get(single.file_id)"
            class="w-[52px] shrink-0"
            @broken="images.reportBroken(single.file_id)"
          />
          <div class="min-w-0 flex-1">
            <div class="font-medium [overflow-wrap:anywhere] text-foreground" data-testid="single-file-name">{{ single.file_name }}</div>
            <div class="mt-1 text-xs text-muted-foreground">
              <span
                :class="status === 'rejected' ? 'text-destructive' : ''"
                data-testid="single-file-status"
                :data-status="status"
              >{{ reviewStatusOf(status).label }}</span>
              · v{{ current?.version_no ?? single.version_no }} · 第 {{ current?.review_round ?? single.review_round }} 轮
            </div>
            <div class="mt-0.5 text-xs text-muted-foreground" data-testid="single-file-reviewer">
              <template v-if="reviewerLine">
                {{ reviewerLine.label }}<template v-if="reviewerLine.name">：<span class="text-foreground">{{ reviewerLine.name }}</span></template>
              </template>
              <LoaderCircleIcon v-else-if="reviewsLoading" class="inline size-3 animate-spin" />
            </div>
          </div>
        </div>

        <p v-if="reviewsError" class="text-xs text-destructive">{{ reviewsError }}</p>

        <div v-if="history.length" data-testid="review-history">
          <h4>分配和审核</h4>
          <ol class="flex flex-col gap-1">
            <li
              v-for="r in history"
              :key="r.assignment_id"
              class="flex flex-wrap items-baseline gap-x-1.5 text-xs"
              :class="r.status === 'cancelled' ? 'text-faint line-through' : 'text-foreground'"
              data-testid="review-row"
              :data-status="r.status"
              :data-result="r.result ?? ''"
            >
              <span class="font-medium">{{ r.reviewer_name }}</span>
              <span>{{ reviewRowLabel(r) }}</span>
              <span v-if="r.version_no" class="text-muted-foreground">v{{ r.version_no }}</span>
              <span v-if="r.reject_reasons.length" class="text-destructive">{{ r.reject_reasons.map(rejectReasonLabel).join('、') }}</span>
              <span class="ml-auto text-2xs text-muted-foreground">{{ formatDateTime(r.reviewed_at ?? r.assigned_at) }}</span>
            </li>
          </ol>
        </div>

        <FileLogList v-if="props.canSeeLogs" :file-id="single.file_id" :refresh-token="props.refreshToken" title="操作日志" />
        <p v-else class="text-xs text-muted-foreground">看操作日志需要「文件目录」菜单</p>
      </div>
    </template>
    <p v-else class="py-10 text-center text-xs text-faint" data-testid="assign-panel-empty">
      {{ props.selectedFiles.length ? `选中 ${props.selectedFiles.length} 页` : '没有选中文件' }}
    </p>
  </aside>
</template>
