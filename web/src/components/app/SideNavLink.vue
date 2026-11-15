<script setup lang="ts">
// 侧栏的一项（M7-11；M17 按 requirements 5.13 改）：线性图标（强调色）+ 名字 + 可选的数（灰色，靠右）。侧栏收起时
// 只显示图标，悬停在右边提示名字（有数时一起提示）。给了 `to` 是路由链接，没给是按钮（点了发 click）。
import type { Component } from 'vue'
import { computed } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

const props = defineProps<{
  label: string
  icon: Component
  collapsed: boolean
  to?: RouteLocationRaw
  active?: boolean
  /** 名字后面的数（待审、待分配）；null、0 不显示。 */
  count?: number | null
  class?: string
}>()

const emit = defineEmits<{ click: [] }>()

// data-testid、data-menu 等放到链接或按钮上，不放到外面的 Tooltip 上。
defineOptions({ inheritAttrs: false })

const cls = computed(() =>
  cn(
    'flex items-center rounded-[7px] text-sm text-sidebar-foreground transition-colors hover:bg-fill',
    props.collapsed ? 'h-8 justify-center' : 'gap-2 px-2 py-1.5',
    props.active ? 'bg-sidebar-accent hover:bg-sidebar-accent' : '',
    props.class,
  ),
)
const shown = computed(() => (props.count ? props.count.toLocaleString() : ''))
</script>

<template>
  <Tooltip :disabled="!props.collapsed">
    <TooltipTrigger as-child>
      <component
        :is="props.to ? RouterLink : 'button'"
        :to="props.to"
        :type="props.to ? undefined : 'button'"
        :aria-label="props.collapsed ? props.label : undefined"
        :class="cls"
        v-bind="$attrs"
        @click="props.to ? undefined : emit('click')"
      >
        <component :is="props.icon" class="size-[18px] shrink-0 text-primary" :stroke-width="1.6" />
        <template v-if="!props.collapsed">
          <span class="truncate">{{ props.label }}</span>
          <span v-if="shown" class="ml-auto pl-1 text-xs text-faint tabular-nums" data-testid="nav-count">{{ shown }}</span>
        </template>
      </component>
    </TooltipTrigger>
    <TooltipContent side="right" :side-offset="8">{{ props.label }}{{ shown ? ` ${shown}` : '' }}</TooltipContent>
  </Tooltip>
</template>
