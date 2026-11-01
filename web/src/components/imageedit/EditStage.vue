<script setup lang="ts">
// 修图窗口左边的预览（M12-3，requirements 5.12）：显示壳给的预览图（<img>，同源地址），适合窗口、放大缩小（按钮、滚轮），
// 放大后拖动平移；框选裁剪时在图上拖出框（拖角调整、拖框移动）。坐标都是预览图的像素，换算成全尺寸像素由修图窗口做。
// 截图脚本用的属性：data-testid=edit-stage（data-cropping、data-scale）；edit-preview-img；crop-box（data-x/y/w/h，预览像素）。
import { useResizeObserver } from '@vueuse/core'
import { computed, ref, watch } from 'vue'

export interface StageRect {
  x: number
  y: number
  w: number
  h: number
}

const props = defineProps<{
  src: string | null
  /** 预览图的像素尺寸。 */
  width: number
  height: number
  /** 正在框选裁剪。 */
  cropping: boolean
  /** 裁剪框（预览图的像素）；cropping 时才显示。 */
  crop: StageRect | null
}>()

const emit = defineEmits<{
  'update:crop': [rect: StageRect]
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

defineExpose({ fit, zoomIn, zoomOut })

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

let drag: Drag | null = null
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
  if (props.cropping && props.width && props.height) {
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
  if (d.kind === 'new') {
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
  drag = null
  box.value?.releasePointerCapture(e.pointerId)
}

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
    boxShadow: `0 0 0 ${99999}px rgba(0, 0, 0, 0.45)`,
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
    :class="props.cropping ? 'cursor-crosshair' : 'cursor-grab active:cursor-grabbing'"
    data-testid="edit-stage"
    :data-cropping="props.cropping ? 'true' : undefined"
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
        class="block size-full bg-white shadow-[0_4px_18px_rgba(0,0,0,0.4)]"
        data-testid="edit-preview-img"
      />
      <div
        v-if="props.cropping && props.crop"
        class="absolute border-dashed border-sky-400"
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
          class="absolute rounded-[2px] bg-sky-400"
          :style="knobStyle(c)"
          :data-handle="c"
        />
      </div>
    </div>
    <slot />
  </div>
</template>
