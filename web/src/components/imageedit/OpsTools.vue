<script setup lang="ts">
// 工具板（Mockup doclite-image-panel-slim.html）："+ 单项处理"（没处理时）、"+ 添加处理"（清单下面）点了在操作栏左边弹出、盖在图上：
// 有操作时最上面是流程（标题右边"管理"，同没处理时），下面校正、清理、颜色三组按钮（一行三个）。选一项就关掉、做它（同原来的
// 动作按钮：要在图上画的进框选；微调角度、亮度对比度在清单里出现那一行的滑杆）。加上了的变蓝（再点照旧"已经是这样了"），做不了的
// 变灰，原因在气泡里（气泡在工具板左边）。Esc、点外面关掉。
// 截图脚本用的属性：ops-tools（"+"按钮，data-open）、ops-tools-board（工具板）、op-btn（data-op；data-on：加上了）、
// ops-flow-manage（流程的"管理"），流程按钮见 FlowButtons。
import { PlusIcon } from '@lucide/vue'
import { ref } from 'vue'

import type { ImageFlow } from '@/api/image-flows'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

import FlowButtons from './FlowButtons.vue'
import { ACTION_GROUPS, type Action, actionBubble } from './ops-panel-rules'
import { useBubbleHint } from './useHoverBubble'

const props = defineProps<{
  /** 按钮上的字：单项处理、添加处理。 */
  label: string
  /** 最上面列出流程（有操作时）。 */
  withFlows: boolean
  /** 有"管理"（能管理流程时）。 */
  canManage: boolean
  /** 正在改流程：流程按钮、"管理"不能点。 */
  editing: boolean
  /** 都不能点（没打开、正在测、框选、正在保存）。 */
  disabled: boolean
  offReason: (a: Action) => string | null
  isOn: (a: Action) => boolean
}>()
const emit = defineEmits<{
  pick: [action: Action]
  flow: [flow: ImageFlow]
  manage: []
  /** 关掉了（指着里面的气泡要收起）。 */
  closed: []
}>()

const open = ref(false)
const hint = useBubbleHint()

function setOpen(v: boolean) {
  open.value = v
  if (!v) emit('closed')
}
function pick(a: Action) {
  setOpen(false)
  emit('pick', a)
}
function runFlow(f: ImageFlow) {
  setOpen(false)
  emit('flow', f)
}
/** 打开时焦点放在工具板上（不放在第一个按钮上：不然一打开就弹它的气泡），Tab 进去。 */
function focusBoard(e: Event) {
  e.preventDefault()
  ;(e.target as HTMLElement | null)?.focus?.()
}
function manage() {
  setOpen(false)
  emit('manage')
}
</script>

<template>
  <Popover :open="open" @update:open="setOpen">
    <PopoverTrigger as-child>
      <button
        type="button"
        class="mt-2.5 flex h-8 w-full items-center justify-center gap-1 rounded-[8px] border border-dashed border-black/20 font-medium text-primary hover:border-transparent hover:bg-primary/10 disabled:opacity-40 aria-expanded:border-transparent aria-expanded:bg-primary/10"
        :disabled="props.disabled"
        data-testid="ops-tools"
        :data-open="open ? 'true' : undefined"
      ><PlusIcon class="size-3.5" />{{ props.label }}</button>
    </PopoverTrigger>
    <PopoverContent
      side="left"
      align="center"
      :side-offset="24"
      :collision-padding="8"
      class="max-h-(--reka-popover-content-available-height) w-[300px] bg-popover backdrop-blur-none gap-0 overflow-y-auto px-3.5 pt-3 pb-3.5 text-[13px]"
      data-bubble-zone
      data-testid="ops-tools-board"
      @open-auto-focus="focusBoard"
    >
      <template v-if="props.withFlows">
        <div class="mb-1.5 flex items-center text-[11.5px] font-semibold text-muted-foreground">
          流程<span class="flex-1" />
          <button
            v-if="props.canManage"
            type="button"
            class="text-xs font-medium text-primary hover:opacity-70 disabled:opacity-40"
            :disabled="props.editing"
            data-testid="ops-flow-manage"
            @click="manage()"
          >管理</button>
        </div>
        <FlowButtons :disabled="props.disabled" :editing="props.editing" @run="runFlow" />
      </template>
      <template v-for="(g, n) in ACTION_GROUPS" :key="g.title">
        <div class="mb-1.5 text-[11.5px] font-semibold text-muted-foreground" :class="n || props.withFlows ? 'mt-3' : ''">{{ g.title }}</div>
        <div class="grid grid-cols-3 gap-[5px]">
          <span v-for="a in g.actions" :key="a.key" class="flex min-w-0" v-bind="hint(() => actionBubble(a, props.offReason(a), props.isOn(a)))">
            <button
              type="button"
              class="h-7 w-full min-w-0 truncate rounded-[7px] px-1 enabled:active:bg-black/15 disabled:pointer-events-none disabled:opacity-35"
              :class="props.isOn(a) ? 'bg-primary/10 font-medium text-primary enabled:hover:bg-primary/15' : 'bg-fill text-foreground enabled:hover:bg-fill-strong'"
              :disabled="props.disabled || !!props.offReason(a)"
              data-testid="op-btn"
              :data-op="a.key"
              :data-on="props.isOn(a) ? 'true' : undefined"
              @click="pick(a)"
            >{{ a.label }}</button>
          </span>
        </div>
      </template>
    </PopoverContent>
  </Popover>
</template>
