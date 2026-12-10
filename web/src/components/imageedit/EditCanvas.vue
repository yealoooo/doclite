<script setup lang="ts">
// 编辑器中间的画布（requirements 5.12"编辑器"）：大图（EditStage）、右下角的缩放、框选时顶上的"取消 / 确定"、正在算和出错的状态。
// 原地编辑器（ImageEditor）和 /image 用同一个，状态在 useOpsEditor。
// 截图脚本用的属性：data-testid=edit-canvas（data-state：idle、loading、ready、error；data-preview：ready、loading、error；
// data-showing：ops、original、version；data-frame：crop、erase、area、photos、seals）；frame-bar（data-kind 同 data-frame）、frame-note、
// frame-confirm、frame-cancel；edit-zoom-in、edit-zoom-out、edit-zoom-fit；edit-error、edit-retry。
// 历史版本里指着一步：ed.versionMarks 画在图上，ed.focusRequest 放大过去（都是看到的这一版全尺寸的像素）。
// 插槽 overlay：盖在图上的（/image 改流程时顶上的一条）。
// 局部处理：框选、改照片框、改章框时顶上一条说明（"文字增强 · 框选：在图上拖出范围…"）加"取消""好了"。
// 编辑器的提示（"清理背景：做了 4 步"等）出在这块区域的底部中间、缩放条上面（lib/edit-note）：在的时候把自己的位置写进 editNoteSpot。
// 对比（M31-4，Mockup doclite-image-oneclick.html）：左上角"处理后 / 对比"，对比时处理前的图（打开时的样子）盖在左边，拖中间的竖线
// 看任意位置；按住空格照旧看整张原图。改了参数还没应用时顶上一条提示（ed.pending）。
// 截图脚本另用：edit-view（data-view：single、split）、edit-view-btn（data-view）、edit-pending-note。
import { LoaderCircleIcon, MinusIcon, PlusIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

import { Button } from '@/components/ui/button'
import { editNoteSpot } from '@/lib/edit-note'
import { type AreaOpType, opTypeLabel } from '@/lib/image-edit'

import EditStage from './EditStage.vue'
import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{ ed: OpsEditor }>()
const ed = props.ed

/** 框选（局部处理）时说明里写只处理什么。 */
const AREA_HINT: Record<AreaOpType, string> = {
  text_enhance: '只处理框里的字行',
  despeckle: '只去整个在框里的点',
  sharpen: '只锐化框里的，框边渐变过渡',
  adjust: '只调框里的，框边渐变过渡',
}

/** 框选、改照片框章框时顶上的说明：标题（粗一点）和怎么做。 */
const frameNote = computed(() => {
  const f = ed.frame.value
  if (f === 'area') {
    const t = ed.areaTarget.value?.type ?? 'text_enhance'
    return { title: `${opTypeLabel(t)} · 框选`, hint: `在图上拖出范围，可以画多个，${AREA_HINT[t]}` }
  }
  if (f === 'photos') return { title: '照片框', hint: '框里不拉白，黑白时框里用网点。拖角改大小，空白处拖出新的框' }
  if (f === 'seals') return { title: '章框', hint: '印章增强只加深框里的。找漏了拖出来，找错了点 ✕ 删掉' }
  return null
})

/** 照片框、章框上的标签：照片框在开着黑白（没开去底色）时写"用网点"。 */
const frameTag = computed(() => {
  if (ed.frame.value === 'seals') return '章'
  const after = ed.shown.value?.settings_after
  return after?.binarize && !after.whiten ? '照片 · 用网点' : '照片 · 不拉白'
})

/** 框选时顶上的说明条（top-3、最多两行）占的高度：图和框上的标签放在它下面（整页的照片框的标签原来被它盖住、✕ 点不到）。 */
const FRAME_BAR_INSET = 72

// 编辑器的提示跟着这块区域：大小变了（窗口、两边面板、侧栏）就重新写位置，关掉时清掉（只清自己写的）。
const root = ref<HTMLElement | null>(null)
const owner = Symbol('edit-canvas')
function placeNotes() {
  const el = root.value
  if (!el) return
  const b = el.getBoundingClientRect()
  editNoteSpot.value = { owner, left: b.left, width: b.width, bottom: document.documentElement.clientHeight - b.bottom }
}
let resize: ResizeObserver | null = null
onMounted(() => {
  resize = new ResizeObserver(placeNotes)
  if (root.value) resize.observe(root.value)
  placeNotes()
})
onBeforeUnmount(() => {
  resize?.disconnect()
  if (editNoteSpot.value?.owner === owner) editNoteSpot.value = null
})

const stage = ref<InstanceType<typeof EditStage> | null>(null)
const scale = ref(1)
/** 相对全尺寸的显示比例。 */
const zoomText = computed(() => {
  const p = ed.display.value
  if (!p || !p.output_width) return ''
  return `${Math.max(1, Math.round(((scale.value * p.width) / p.output_width) * 100))}%`
})
const showing = computed(() => (ed.versionView.value ? 'version' : ed.holding.value ? 'original' : 'ops'))

/** 处理后 / 对比。 */
const view = ref<'single' | 'split'>('single')
const split = ref(0.5)
/** 对比时盖在左边的处理前的图：只在看处理后的结果时（不框选、不看历史版本、不按着空格）。 */
const under = computed(() =>
  view.value === 'split' && showing.value === 'ops' && !ed.frame.value ? (ed.original.value?.preview.url ?? null) : null,
)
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
    ref="root"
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
      :boxing="ed.frame.value && ed.frame.value !== 'crop' ? ed.frame.value : null"
      :boxes="ed.frameBoxes.value"
      :selected="ed.selectedBox.value"
      :fixed="ed.frameMarks.value"
      :tag="frameTag"
      :marks="ed.versionMarks.value"
      :full-width="ed.display.value?.output_width ?? 0"
      :full-height="ed.display.value?.output_height ?? 0"
      :top-inset="ed.frame.value ? FRAME_BAR_INSET : 0"
      :under="under"
      :split="split"
      @update:crop="(r) => (ed.cropRect.value = r)"
      @add-box="ed.addBox"
      @update-box="ed.updateBox"
      @remove-box="ed.removeBox"
      @remove-fixed="ed.removeMark"
      @resize-fixed="ed.resizeMark"
      @select="(i) => (ed.selectedBox.value = i)"
      @scale="(s) => (scale = s)"
      @update:split="(v) => (split = v)"
    />

    <div
      v-if="ed.ready.value && !ed.frame.value && !ed.versionView.value"
      class="absolute top-3 left-3 flex items-center gap-2"
      data-testid="edit-view"
      :data-view="view"
    >
      <span class="ui-seg sm bg-background/90 backdrop-blur">
        <button type="button" :class="{ on: view === 'single' }" data-testid="edit-view-btn" data-view="single" @click="view = 'single'">处理后</button>
        <button type="button" :class="{ on: view === 'split' }" data-testid="edit-view-btn" data-view="split" @click="view = 'split'">对比</button>
      </span>
      <span v-if="under" class="rounded-md bg-background/90 px-1.5 text-xs text-muted-foreground">左边处理前、右边处理后，拖中间的竖线</span>
    </div>
    <div
      v-if="ed.pending.value && !ed.frame.value"
      class="absolute top-3 left-1/2 -translate-x-1/2 rounded-[8px] bg-warn-soft px-2.5 py-1 text-xs text-warn shadow-[0_0_0_0.5px_rgba(0,0,0,0.1)]"
      data-testid="edit-pending-note"
    >图上还是改之前的效果，点"应用"（或回车）看新的</div>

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
      :data-kind="ed.frame.value"
    >
      <span v-if="frameNote" class="max-w-[560px] text-muted-foreground" data-testid="frame-note">
        <span class="font-medium text-foreground">{{ frameNote.title }}</span>：{{ frameNote.hint }}
      </span>
      <span v-else class="text-muted-foreground" data-testid="frame-note">{{ ed.frame.value === 'crop' ? (ed.recrop.value ? '调整裁边：拖边、拖角，或重新拖一个框' : '裁剪') : `擦除 ${ed.frameBoxes.value.length} 处` }}</span>
      <Button variant="outline" size="sm" data-testid="frame-cancel" @click="ed.cancelFrame()">取消</Button>
      <Button size="sm" :disabled="!ed.frameReady.value" data-testid="frame-confirm" @click="ed.confirmFrame()">{{ frameNote ? '好了' : '确定' }}</Button>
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

    <slot name="overlay" />
  </div>
</template>
