<script setup lang="ts">
// 编辑器中间的画布（requirements 5.12"编辑器"）：大图（EditStage）、右下角的缩放、框选时顶上的"取消 / 确定"、正在算和出错的状态。
// 原地编辑器（ImageEditor）和 /image 用同一个，状态在 useOpsEditor。
// 截图脚本用的属性：data-testid=edit-canvas（data-state：idle、loading、ready、error；data-preview：ready、loading、error；
// data-showing：ops、original、version；data-frame：crop、erase）；frame-bar、frame-confirm、frame-cancel；edit-zoom-in、
// edit-zoom-out、edit-zoom-fit；edit-error、edit-retry。
// 历史版本里指着一步（M22-2）：ed.versionMarks 画在图上，ed.focusRequest 放大过去（都是看到的这一版全尺寸的像素）。
import { LoaderCircleIcon, MinusIcon, PlusIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'

import { Button } from '@/components/ui/button'

import EditStage from './EditStage.vue'
import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{ ed: OpsEditor }>()
const ed = props.ed

const stage = ref<InstanceType<typeof EditStage> | null>(null)
const scale = ref(1)
/** 相对全尺寸的显示比例。 */
const zoomText = computed(() => {
  const p = ed.display.value
  if (!p || !p.output_width) return ''
  return `${Math.max(1, Math.round(((scale.value * p.width) / p.output_width) * 100))}%`
})
const showing = computed(() => (ed.versionView.value ? 'version' : ed.holding.value ? 'original' : 'ops'))
const previewState = computed(() => (ed.previewError.value ? 'error' : ed.stale.value || ed.busy.value ? 'loading' : 'ready'))

// 放大到一处：全尺寸的像素换成预览图的像素。
watch(
  () => ed.focusRequest.value,
  (r) => {
    const p = ed.display.value
    if (!r || !p || !p.output_width || !p.output_height) return
    const kx = p.width / p.output_width
    const ky = p.height / p.output_height
    stage.value?.focusRect({ x: r.x * kx, y: r.y * ky, w: r.w * kx, h: r.h * ky })
  },
)
</script>

<template>
  <div
    class="relative flex min-h-0 min-w-0 flex-1 flex-col bg-muted"
    data-testid="edit-canvas"
    :data-state="ed.state.value"
    :data-preview="previewState"
    :data-showing="showing"
    :data-frame="ed.frame.value ?? undefined"
  >
    <EditStage
      ref="stage"
      :src="ed.display.value?.url ?? null"
      :width="ed.display.value?.width ?? 0"
      :height="ed.display.value?.height ?? 0"
      :cropping="ed.frame.value === 'crop'"
      :crop="ed.cropRect.value"
      :erasing="ed.frame.value === 'erase'"
      :boxes="ed.eraseBoxes.value"
      :selected="ed.selectedBox.value"
      :marks="ed.versionMarks.value"
      :full-width="ed.display.value?.output_width ?? 0"
      :full-height="ed.display.value?.output_height ?? 0"
      @update:crop="(r) => (ed.cropRect.value = r)"
      @add-box="ed.addBox"
      @update-box="ed.updateBox"
      @remove-box="ed.removeBox"
      @select="(i) => (ed.selectedBox.value = i)"
      @scale="(s) => (scale = s)"
    />

    <div v-if="ed.state.value === 'loading'" class="pointer-events-none absolute inset-0 flex items-center justify-center text-muted-foreground">
      <LoaderCircleIcon class="size-5 animate-spin" />
    </div>
    <div v-else-if="ed.state.value === 'error'" class="absolute inset-0 flex flex-col items-center justify-center gap-3 text-sm" data-testid="edit-error">
      <span class="text-destructive">{{ ed.error.value }}</span>
      <Button variant="outline" size="sm" data-testid="edit-retry" @click="ed.reload()">重试</Button>
    </div>
    <slot v-else-if="ed.state.value === 'idle'" name="empty" />

    <div
      v-if="ed.frame.value"
      class="absolute top-3 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-[10px] bg-background/90 py-1.5 pr-1.5 pl-3 text-sm shadow-[0_0_0_0.5px_rgba(0,0,0,0.1),0_4px_16px_rgba(0,0,0,0.12)] backdrop-blur"
      data-testid="frame-bar"
    >
      <span class="text-muted-foreground">{{ ed.frame.value === 'crop' ? '裁剪' : `擦除 ${ed.eraseBoxes.value.length} 处` }}</span>
      <Button variant="outline" size="sm" data-testid="frame-cancel" @click="ed.cancelFrame()">取消</Button>
      <Button size="sm" :disabled="!ed.frameReady.value" data-testid="frame-confirm" @click="ed.confirmFrame()">确定</Button>
    </div>

    <p
      v-if="ed.ready.value && ed.previewError.value"
      class="absolute bottom-3 left-3 max-w-[60%] rounded-md bg-background/90 px-2.5 py-1 text-xs text-destructive"
      data-testid="edit-preview-error"
    >{{ ed.previewError.value }}</p>

    <div
      v-if="ed.display.value"
      class="absolute right-3 bottom-3 flex items-center rounded-[8px] bg-background/90 text-xs text-muted-foreground shadow-[0_0_0_0.5px_rgba(0,0,0,0.1)] backdrop-blur"
    >
      <LoaderCircleIcon v-if="previewState === 'loading'" class="ml-2 size-3.5 animate-spin" />
      <Button variant="ghost" size="icon-xs" title="缩小" data-testid="edit-zoom-out" @click="stage?.zoomOut()"><MinusIcon /></Button>
      <button type="button" class="min-w-10 px-1 text-center tabular-nums hover:text-foreground" title="适合窗口" data-testid="edit-zoom-fit" @click="stage?.fit()">
        {{ zoomText }}
      </button>
      <Button variant="ghost" size="icon-xs" title="放大" data-testid="edit-zoom-in" @click="stage?.zoomIn()"><PlusIcon /></Button>
    </div>
  </div>
</template>
