<script setup lang="ts">
// "分配给…""改派给…"点开的浮层里的名单（M17-5，requirements 5.13）：可以分给的人（reviewers 接口：启用、有「审核」菜单、
// 能进这个项目）和各自的待办数，点一个人就执行；当前文件夹里有待审、但已不能再审的人排在下面，标红写原因、不能点。
// 上面一行（默认插槽）由页面写这次操作的范围；`blocked` 有值时整份名单不能点（原因由页面写在插槽里）。
import { LoaderCircleIcon } from '@lucide/vue'

import type { AssignmentReviewer, ProjectReviewer } from '@/api/types'
import { reviewerProblemsText } from '@/lib/reviews'

const props = defineProps<{
  /** null：还在加载。 */
  reviewers: ProjectReviewer[] | null
  /** 当前文件夹子树里有 open 分配、但已不能再审的人。 */
  problemReviewers?: AssignmentReviewer[]
  /** 整份名单不能点（没有可分配的、超过上限、正在执行）。 */
  blocked?: boolean
  /** 某个人不能点的原因（例如"已在审"）；null 是能点。 */
  disabledReason?: (r: ProjectReviewer) => string | null
}>()

const emit = defineEmits<{ pick: [reviewer: ProjectReviewer] }>()
</script>

<template>
  <div class="flex flex-col" data-testid="reviewer-picker">
    <div v-if="$slots.default" class="px-2.5 pt-1.5 pb-2 text-xs leading-relaxed text-muted-foreground">
      <slot />
    </div>
    <div v-if="!props.reviewers" class="flex items-center gap-2 px-2.5 py-2 text-xs text-muted-foreground">
      <LoaderCircleIcon class="size-3.5 animate-spin" />正在加载…
    </div>
    <p v-else-if="props.reviewers.length === 0" class="px-2.5 py-2 text-xs leading-relaxed text-muted-foreground" data-testid="reviewer-empty">
      没有可以分给的人。审核人要启用、有「审核」菜单、能进这个项目。
    </p>
    <div v-else class="flex max-h-72 flex-col overflow-y-auto" data-testid="reviewer-list">
      <button
        v-for="r in props.reviewers"
        :key="r.id"
        type="button"
        class="flex items-center gap-2 rounded-md px-2.5 py-1.5 text-left hover:bg-fill disabled:pointer-events-none disabled:opacity-45"
        :disabled="props.blocked || !!props.disabledReason?.(r)"
        :title="r.username"
        data-testid="reviewer-row"
        :data-reviewer-id="r.id"
        :data-username="r.username"
        :data-open="r.open"
        @click="emit('pick', r)"
      >
        <span class="min-w-0 flex-1 truncate text-foreground">{{ r.display_name }}</span>
        <span class="shrink-0 text-xs text-muted-foreground tabular-nums" data-testid="reviewer-open">
          {{ props.disabledReason?.(r) ?? `待办 ${r.open}` }}
        </span>
      </button>
    </div>
    <div v-if="props.problemReviewers?.length" class="mt-1 border-t pt-1" data-testid="reviewer-problems">
      <div
        v-for="p in props.problemReviewers"
        :key="p.reviewer_id"
        class="flex items-center gap-2 px-2.5 py-1.5 text-destructive"
        data-testid="reviewer-problem"
        :data-username="p.username"
      >
        <span class="min-w-0 flex-1 truncate">{{ p.display_name }}</span>
        <span class="shrink-0 text-xs">{{ reviewerProblemsText(p.problems) }} · 待审 {{ p.open }}</span>
      </div>
    </div>
  </div>
</template>
