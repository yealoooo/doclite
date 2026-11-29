<script setup lang="ts">
// 编辑器中间的大图（requirements 5.12"编辑器"）：显示壳给的预览图（<img>，同源地址），适合窗口、放大缩小（按钮、滚轮），
// 放大后拖动平移。框选裁剪时在图上拖出一个框（拖角调整、拖框移动）；框选擦除时在空白处拖出新框（可以连续拖多个），拖框移动、
// 拖角调整，框角上的 × 删掉，点一下选中（Delete / Backspace 删它，由编辑器管）。拖的时候只在这里画，松手才交出去。
// 坐标都是预览图的像素，换算成全尺寸像素由 useOpsEditor 做。
// 历史版本里指着一步（M22-2）：marks 是这一步的位置（看到的这一版全尺寸的像素，fullWidth 是它的宽），画在图上（MarksSvg）；
// focusRect 放大到一处（预览图的像素）。
// 截图脚本用的属性：data-testid=edit-stage（data-cropping、data-erasing、data-scale）；edit-preview-img；crop-box（data-x/y/w/h，
// 预览像素）；erase-box（data-index、data-selected、data-x/y/w/h，预览像素；正在拖出的新框 data-index="new"）、
// erase-remove（data-index）。
import { useResizeObserver } from '@vueuse/core'
import { computed, ref, watch } from 'vue'

import MarksSvg, { type Matrix } from '@/components/viewer/MarksSvg.vue'
import { focusSpan, type Shape } from '@/lib/compare'

import type { StageRect } from './useOpsEditor'

const props = defineProps<{
  src: string | null
  /** 预览图的像素尺寸。 */
  width: number
  height: number
  /** 正在框选裁剪。 */
  cropping: boolean
  /** 裁剪框（预览图的像素）；cropping 时才显示。 */
  crop: StageRect | null
  /** 正在框选擦除（M13，和框选裁剪互斥）。 */
  erasing?: boolean
  /** 擦除框（预览图的像素）；erasing 时才显示。 */
  boxes?: StageRect[]
  /** 选中的擦除框（boxes 的下标）。 */
  selected?: number | null
  /** 历史版本里指着的一步的位置（M22-2；看到的这一版全尺寸的像素）。 */
  marks?: readonly Shape[] | null
  /** 看到的这一版全尺寸的宽高（marks 的坐标系）。 */
  fullWidth?: number
  fullHeight?: number
}>()

const emit = defineEmits<{
  'update:crop': [rect: StageRect]
  /** 拖出一个新的擦除框。 */
  'add-box': [rect: StageRect]
  /** 移动、调整了第 index 个擦除框。 */
  'update-box': [index: number, rect: StageRect]
  /** 删掉第 index 个擦除框。 */
  'remove-box': [index: number]
  /** 点了第 index 个擦除框（null：点在空白处）。 */
  select: [index: number | null]
  /** 缩放比例（屏幕像素 / 预览图像素）。 */
  scale: [s: number]
}>()

const box = ref<HTMLElement | null>(null)
const s = ref(1)
const tx = ref(0)
const ty = ref(0)
/** 现在是"适合窗口"（窗口、图片尺寸变了时跟着重新适合）。 */
const fitted = ref(true)
const PAD = 24
const MIN = 0.05
const MAX = 8

function size() {
  const el = box.value
  return el ? { w: el.clientWidth, h: el.clientHeight } : { w: 0, h: 0 }
}

function fit() {
  const { w, h } = size()
  if (!w || !h || !props.width || !props.height) return
  const k = Math.max(MIN, Math.min((w - PAD * 2) / props.width, (h - PAD * 2) / props.height))
  s.value = k
  tx.value = (w - props.width * k) / 2
  ty.value = (h - props.height * k) / 2
  fitted.value = true
}

function zoomAt(factor: number, cx?: number, cy?: number) {
  const { w, h } = size()
  const px = cx ?? w / 2
  const py = cy ?? h / 2
  const next = Math.max(MIN, Math.min(MAX, s.value * factor))
  const r = next / s.value
  tx.value = px - (px - tx.value) * r
  ty.value = py - (py - ty.value) * r
  s.value = next
  fitted.value = false
}

function zoomIn() {
  zoomAt(1.25)
}
function zoomOut() {
  zoomAt(1 / 1.25)
}

/** 放大到一处（预览图的像素）：两个方向各留一些边（[focusSpan]），不比"适合窗口"小（几个框离得远时只是移过去）。 */
function focusRect(r: StageRect) {
  const { w, h } = size()
  if (!w || !h || !props.width || !props.height) return
  const fitScale = Math.min((w - PAD * 2) / props.width, (h - PAD * 2) / props.height)
  const want = Math.min((w - PAD * 2) / focusSpan(r.w, props.width), (h - PAD * 2) / focusSpan(r.h, props.width))
  const next = Math.max(MIN, Math.min(MAX, Math.max(want, fitScale)))
  s.value = next
  tx.value = w / 2 - (r.x + r.w / 2) * next
  ty.value = h / 2 - (r.y + r.h / 2) * next
  fitted.value = false
}

defineExpose({ fit, zoomIn, zoomOut, focusRect })

/** marks 的坐标（全尺寸像素）→ 这一层的像素。 */
const marksMatrix = computed<Matrix | null>(() => {
  if (!props.fullWidth || !props.width) return null
  const k = (s.value * props.width) / props.fullWidth
  return [k, 0, 0, k, tx.value, ty.value]
})

useResizeObserver(box, () => {
  if (fitted.value) fit()
})
// 预览图换了尺寸（旋转、裁掉、进出框选）：适合窗口时重新适合；放大着时保持中心不动、按宽度换算比例。
watch(
  () => [props.width, props.height] as const,
  ([w], old) => {
    if (fitted.value || !old?.[0]) {
      fit()
      return
    }
    const { w: bw, h: bh } = size()
    const cx = (bw / 2 - tx.value) / s.value / old[0]
    const cy = (bh / 2 - ty.value) / s.value / (old[1] || 1)
    s.value = Math.max(MIN, Math.min(MAX, (s.value * old[0]) / (w || 1)))
    tx.value = bw / 2 - cx * props.width * s.value
    ty.value = bh / 2 - cy * props.height * s.value
  },
)
watch(s, (v) => emit('scale', v), { immediate: true })

function onWheel(e: WheelEvent) {
  const el = box.value
  if (!el) return
  const r = el.getBoundingClientRect()
  zoomAt(e.deltaY < 0 ? 1.1 : 1 / 1.1, e.clientX - r.left, e.clientY - r.top)
}

// ---------- 拖动：平移、框选 ----------

type Drag =
  | { kind: 'pan'; x: number; y: number; tx: number; ty: number }
  | { kind: 'new'; ox: number; oy: number }
  | { kind: 'move'; ox: number; oy: number; rect: StageRect }
  | { kind: 'resize'; corner: string; rect: StageRect }
  | { kind: 'box-new'; ox: number; oy: number }
  | { kind: 'box-move'; index: number; ox: number; oy: number; rect: StageRect }
  | { kind: 'box-resize'; index: number; corner: string; rect: StageRect }

let drag: Drag | null = null
/** 正在拖的擦除框（index null 是新框）：松手前只在这里画。 */
const draft = ref<{ index: number | null; rect: StageRect } | null>(null)
/** 框最小几个预览像素。 */
const MIN_BOX = 4

/** 屏幕坐标 → 预览图像素（夹在图内）。 */
function toImage(e: PointerEvent): { x: number; y: number } {
  const r = box.value!.getBoundingClientRect()
  const x = (e.clientX - r.left - tx.value) / s.value
  const y = (e.clientY - r.top - ty.value) / s.value
  return { x: Math.max(0, Math.min(props.width, x)), y: Math.max(0, Math.min(props.height, y)) }
}

function rectOf(ax: number, ay: number, bx: number, by: number): StageRect {
  return { x: Math.min(ax, bx), y: Math.min(ay, by), w: Math.abs(bx - ax), h: Math.abs(by - ay) }
}

function onDown(e: PointerEvent) {
  if (e.button !== 0 || !box.value) return
  const handle = (e.target as HTMLElement | null)?.closest<HTMLElement>('[data-handle]')?.dataset.handle
  if (props.erasing && props.width && props.height) {
    const p = toImage(e)
    const idx = Number((e.target as HTMLElement | null)?.closest<HTMLElement>('[data-box]')?.dataset.box ?? NaN)
    const list = props.boxes ?? []
    // 点在框上（含叠在一起的，取最上面的）：拖角调整、拖框移动；空白处拖出新框。
    let hit = Number.isInteger(idx) && list[idx] ? idx : -1
    if (hit < 0) {
      for (let i = list.length - 1; i >= 0; i--) {
        const b = list[i]!
        if (p.x >= b.x && p.x <= b.x + b.w && p.y >= b.y && p.y <= b.y + b.h) {
          hit = i
          break
        }
      }
    }
    if (hit >= 0 && handle) drag = { kind: 'box-resize', index: hit, corner: handle, rect: { ...list[hit]! } }
    else if (hit >= 0) drag = { kind: 'box-move', index: hit, ox: p.x, oy: p.y, rect: { ...list[hit]! } }
    else drag = { kind: 'box-new', ox: p.x, oy: p.y }
    // 点在框上就选中它；点空白处不再选中（拖出新框后编辑器选中新框）。
    emit('select', hit >= 0 ? hit : null)
    draft.value = null
  } else if (props.cropping && props.width && props.height) {
    const p = toImage(e)
    const c = props.crop
    if (handle && c) drag = { kind: 'resize', corner: handle, rect: { ...c } }
    else if (c && p.x >= c.x && p.x <= c.x + c.w && p.y >= c.y && p.y <= c.y + c.h) drag = { kind: 'move', ox: p.x, oy: p.y, rect: { ...c } }
    else drag = { kind: 'new', ox: p.x, oy: p.y }
  } else {
    drag = { kind: 'pan', x: e.clientX, y: e.clientY, tx: tx.value, ty: ty.value }
  }
  box.value.setPointerCapture(e.pointerId)
  e.preventDefault()
}

function onMove(e: PointerEvent) {
  const d = drag
  if (!d) return
  if (d.kind === 'pan') {
    tx.value = d.tx + e.clientX - d.x
    ty.value = d.ty + e.clientY - d.y
    fitted.value = false
    return
  }
  const p = toImage(e)
  if (d.kind === 'box-new') {
    const r = rectOf(d.ox, d.oy, p.x, p.y)
    draft.value = r.w >= MIN_BOX && r.h >= MIN_BOX ? { index: null, rect: r } : null
  } else if (d.kind === 'box-move') {
    const x = Math.max(0, Math.min(props.width - d.rect.w, d.rect.x + p.x - d.ox))
    const y = Math.max(0, Math.min(props.height - d.rect.h, d.rect.y + p.y - d.oy))
    draft.value = { index: d.index, rect: { x, y, w: d.rect.w, h: d.rect.h } }
  } else if (d.kind === 'box-resize') {
    const c = d.rect
    const fx = d.corner.includes('w') ? c.x + c.w : c.x
    const fy = d.corner.includes('n') ? c.y + c.h : c.y
    const r = rectOf(fx, fy, p.x, p.y)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) draft.value = { index: d.index, rect: r }
  } else if (d.kind === 'new') {
    const r = rectOf(d.ox, d.oy, p.x, p.y)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) emit('update:crop', r)
  } else if (d.kind === 'move') {
    const x = Math.max(0, Math.min(props.width - d.rect.w, d.rect.x + p.x - d.ox))
    const y = Math.max(0, Math.min(props.height - d.rect.h, d.rect.y + p.y - d.oy))
    emit('update:crop', { ...d.rect, x, y })
  } else {
    const c = d.rect
    // 拖的那个角跟着鼠标，对角不动。
    const fx = d.corner.includes('w') ? c.x + c.w : c.x
    const fy = d.corner.includes('n') ? c.y + c.h : c.y
    const r = rectOf(fx, fy, p.x, p.y)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) emit('update:crop', r)
  }
}

function onUp(e: PointerEvent) {
  const d = draft.value
  drag = null
  draft.value = null
  box.value?.releasePointerCapture(e.pointerId)
  if (!d || !props.erasing) return
  if (d.index === null) emit('add-box', d.rect)
  else emit('update-box', d.index, d.rect)
}

/** 擦除框：拖着的那个画拖到的位置，正在拖出的新框画在最后。 */
const shownBoxes = computed(() => {
  if (!props.erasing) return []
  const d = draft.value
  const list: { key: string; rect: StageRect; index: number | null }[] = (props.boxes ?? []).map((b, i) => ({
    key: String(i),
    rect: d && d.index === i ? d.rect : b,
    index: i,
  }))
  if (d && d.index === null) list.push({ key: 'new', rect: d.rect, index: null })
  return list
})

function boxStyle(r: StageRect, sel: boolean) {
  return {
    left: `${r.x}px`,
    top: `${r.y}px`,
    width: `${r.w}px`,
    height: `${r.h}px`,
    borderWidth: `${sel ? line.value * 2 : line.value}px`,
  }
}

/** × 放在框的右上角外面（不和角上的把手重叠）。 */
const removeStyle = computed(() => {
  const k = 16 / s.value
  return { width: `${k}px`, height: `${k}px`, top: `${-k - 3 / s.value}px`, right: `${-k - 3 / s.value}px`, fontSize: `${12 / s.value}px` }
})

const wrapStyle = computed(() => ({
  width: `${props.width}px`,
  height: `${props.height}px`,
  transform: `translate(${tx.value}px, ${ty.value}px) scale(${s.value})`,
}))

/** 框的线宽、角的大小按缩放反算，屏幕上看起来不变。 */
const line = computed(() => 1.5 / s.value)
const knob = computed(() => 10 / s.value)
const cropStyle = computed(() => {
  const c = props.crop
  if (!c) return {}
  return {
    left: `${c.x}px`,
    top: `${c.y}px`,
    width: `${c.w}px`,
    height: `${c.h}px`,
    borderWidth: `${line.value}px`,
    boxShadow: `0 0 0 ${99999}px rgba(0, 0, 0, 0.35)`,
  }
})
const CORNERS = ['nw', 'ne', 'sw', 'se'] as const
function knobStyle(c: string) {
  const k = knob.value
  return {
    width: `${k}px`,
    height: `${k}px`,
    [c.includes('n') ? 'top' : 'bottom']: `${-k / 2}px`,
    [c.includes('w') ? 'left' : 'right']: `${-k / 2}px`,
    cursor: c === 'nw' || c === 'se' ? 'nwse-resize' : 'nesw-resize',
  }
}
</script>

<template>
  <div
    ref="box"
    class="relative min-h-0 flex-1 touch-none overflow-hidden select-none"
    :class="props.cropping || props.erasing ? 'cursor-crosshair' : 'cursor-grab active:cursor-grabbing'"
    data-testid="edit-stage"
    :data-cropping="props.cropping ? 'true' : undefined"
    :data-erasing="props.erasing ? 'true' : undefined"
    :data-scale="s.toFixed(3)"
    @wheel.prevent="onWheel"
    @pointerdown="onDown"
    @pointermove="onMove"
    @pointerup="onUp"
    @pointercancel="onUp"
  >
    <div v-if="props.src" class="absolute top-0 left-0 origin-top-left" :style="wrapStyle">
      <img
        :src="props.src"
        alt=""
        draggable="false"
        class="block size-full bg-white shadow-[0_1px_3px_rgba(0,0,0,0.1),0_10px_30px_rgba(0,0,0,0.1)]"
        data-testid="edit-preview-img"
      />
      <div
        v-if="props.cropping && props.crop"
        class="absolute border-dashed border-primary"
        :style="cropStyle"
        data-testid="crop-box"
        :data-x="Math.round(props.crop.x)"
        :data-y="Math.round(props.crop.y)"
        :data-w="Math.round(props.crop.w)"
        :data-h="Math.round(props.crop.h)"
      >
        <i
          v-for="c in CORNERS"
          :key="c"
          class="absolute rounded-[2px] bg-primary"
          :style="knobStyle(c)"
          :data-handle="c"
        />
      </div>
      <div
        v-for="b in shownBoxes"
        :key="b.key"
        class="absolute border-solid border-primary bg-primary/15"
        :style="boxStyle(b.rect, b.index !== null && b.index === props.selected)"
        data-testid="erase-box"
        :data-box="b.index ?? undefined"
        :data-index="b.index ?? 'new'"
        :data-selected="b.index !== null && b.index === props.selected ? 'true' : undefined"
        :data-x="Math.round(b.rect.x)"
        :data-y="Math.round(b.rect.y)"
        :data-w="Math.round(b.rect.w)"
        :data-h="Math.round(b.rect.h)"
      >
        <template v-if="b.index !== null">
          <i
            v-for="c in CORNERS"
            :key="c"
            class="absolute rounded-[2px] bg-primary"
            :style="knobStyle(c)"
            :data-handle="c"
          />
          <button
            type="button"
            class="absolute flex items-center justify-center rounded-full bg-primary leading-none text-white shadow"
            :style="removeStyle"
            title="删掉这个框"
            data-testid="erase-remove"
            :data-index="b.index"
            @pointerdown.stop
            @click.stop="emit('remove-box', b.index)"
          >×</button>
        </template>
      </div>
    </div>
    <MarksSvg
      v-if="props.src && props.marks?.length"
      :matrix="marksMatrix"
      :width="props.fullWidth ?? 0"
      :height="props.fullHeight ?? 0"
      :shapes="props.marks"
      data-testid="edit-marks"
    />
    <slot />
  </div>
</template>
