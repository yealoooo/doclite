<script setup lang="ts">
// 编辑器中间的大图（requirements 5.12"编辑器"）：显示壳给的预览图（<img>，同源地址），适合窗口、放大缩小（按钮、滚轮），
// 放大后拖动平移。框选裁剪时在图上拖出一个框（拖角调整、拖框移动）；框选擦除时在空白处拖出新框（可以连续拖多个），拖框移动、
// 拖角调整，框角上的 × 删掉，点一下选中（Delete / Backspace 删它，由编辑器管）。拖的时候只在这里画，松手才交出去。
// 坐标都是预览图的像素，换算成全尺寸像素由 useOpsEditor 做。
// 局部处理：框选（boxing 'area'）和擦除一样画多个框，框外压暗；改照片框、章框（'photos'、'seals'）另画现有的框（fixed，
// 斜的画成斜的），框外压暗，框上的标签（"照片 · 不拉白""章"）带 ✕ 删掉，拖现有的框的角 = 删掉它、加一个新的横平竖直的框
// （松手时交出去），空白处拖出新的框；新画的框同擦除框（拖框移动、拖角调整、标签上的 ✕ 删掉）。
// 历史版本里指着一步：marks 是这一步的位置（看到的这一版全尺寸的像素，fullWidth 是它的宽），画在图上（MarksSvg）；
// focusRect 放大到一处（预览图的像素）。
// 截图脚本用的属性：data-testid=edit-stage（data-cropping、data-erasing、data-boxing：area、photos、seals；data-scale）；edit-preview-img；
// crop-box（data-x/y/w/h，预览像素）；erase-box（data-index、data-selected、data-x/y/w/h，预览像素；正在拖出的新框 data-index="new"）、
// erase-remove（data-index）；框选、改照片框章框时新画的框是 frame-box（同 erase-box）、frame-box-remove（data-index），现有的框是
// frame-mark（data-index、data-shape、data-x/y/w/h 外接矩形）、frame-mark-remove（data-index），标签 frame-label，压暗的那一层 frame-dim。
import { useResizeObserver } from '@vueuse/core'
import { computed, ref, watch } from 'vue'

import MarksSvg, { type Matrix } from '@/components/viewer/MarksSvg.vue'
import { focusSpan, type Shape } from '@/lib/compare'

import type { StageMark, StageRect } from './stage-geometry'

/** 画多个框的框选：擦除、框选（局部处理）、改照片框、改章框。 */
export type BoxingMode = 'erase' | 'area' | 'photos' | 'seals'

const props = defineProps<{
  src: string | null
  /** 预览图的像素尺寸。 */
  width: number
  height: number
  /** 正在框选裁剪。 */
  cropping: boolean
  /** 裁剪框（预览图的像素）；cropping 时才显示。 */
  crop: StageRect | null
  /** 正在画多个框（和框选裁剪互斥）：擦除、框选、改照片框、改章框。 */
  boxing?: BoxingMode | null
  /** 画的框（预览图的像素）；boxing 时才显示。 */
  boxes?: StageRect[]
  /** 选中的框（boxes 的下标）。 */
  selected?: number | null
  /** 改照片框、章框时现有的框（预览图的像素；removed 的、corners 为 null 的不画）。 */
  fixed?: readonly StageMark[]
  /** 照片框、章框上的标签（"照片 · 不拉白""章"）。 */
  tag?: string
  /** 历史版本里指着的一步的位置（看到的这一版全尺寸的像素）。 */
  marks?: readonly Shape[] | null
  /** 看到的这一版全尺寸的宽高（marks 的坐标系）。 */
  fullWidth?: number
  fullHeight?: number
  /** 顶上留出这么多屏幕像素（框选时的说明条盖在上面，图和框上的标签放在它下面）。 */
  topInset?: number
  /** 对比（M31-4）：处理前的图（盖在左边 split 那么宽，缩放、平移跟着大图），null 不对比。 */
  under?: string | null
  /** 对比的分界（0～1，图的宽度的比例）。 */
  split?: number
}>()

const emit = defineEmits<{
  'update:crop': [rect: StageRect]
  /** 拖出一个新的框。 */
  'add-box': [rect: StageRect]
  /** 移动、调整了第 index 个框。 */
  'update-box': [index: number, rect: StageRect]
  /** 删掉第 index 个框。 */
  'remove-box': [index: number]
  /** 点了第 index 个框（null：点在空白处）。 */
  select: [index: number | null]
  /** 删掉第 index 个现有的框。 */
  'remove-fixed': [index: number]
  /** 拖了第 index 个现有的框的角：rect 是拖成的新框。 */
  'resize-fixed': [index: number, rect: StageRect]
  /** 缩放比例（屏幕像素 / 预览图像素）。 */
  scale: [s: number]
  /** 拖了对比的分界线。 */
  'update:split': [v: number]
}>()

const wrap = ref<HTMLElement | null>(null)
/** 拖对比的分界线（按住线上的圆钮）。 */
function splitDown(e: PointerEvent) {
  if (e.button !== 0) return
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
}
function splitMove(e: PointerEvent) {
  const el = e.currentTarget as HTMLElement
  if (!el.hasPointerCapture(e.pointerId) || !wrap.value) return
  const b = wrap.value.getBoundingClientRect()
  if (b.width > 0) emit('update:split', Math.max(0, Math.min(1, (e.clientX - b.left) / b.width)))
}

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
  const top = props.topInset ?? 0
  if (!w || !h || !props.width || !props.height) return
  const k = Math.max(MIN, Math.min((w - PAD * 2) / props.width, (h - top - PAD * 2) / props.height))
  s.value = k
  tx.value = (w - props.width * k) / 2
  ty.value = top + (h - top - props.height * k) / 2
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
  const top = props.topInset ?? 0
  const fitScale = Math.min((w - PAD * 2) / props.width, (h - top - PAD * 2) / props.height)
  const want = Math.min((w - PAD * 2) / focusSpan(r.w, props.width), (h - top - PAD * 2) / focusSpan(r.h, props.width))
  const next = Math.max(MIN, Math.min(MAX, Math.max(want, fitScale)))
  s.value = next
  tx.value = w / 2 - (r.x + r.w / 2) * next
  ty.value = top + (h - top) / 2 - (r.y + r.h / 2) * next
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
// 进出框选（说明条出现、消失）：适合窗口时重新适合，让图让开说明条。
watch(
  () => props.topInset ?? 0,
  () => {
    if (fitted.value) fit()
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
  | { kind: 'fixed-resize'; index: number; corner: string; rect: StageRect }

let drag: Drag | null = null
/** 正在拖的框（index null 是新框；fixed 是正在拖角的现有的框）：松手前只在这里画。 */
const draft = ref<{ index: number | null; fixed?: number; rect: StageRect } | null>(null)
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
  if (props.boxing && props.width && props.height) {
    const p = toImage(e)
    const target = e.target as HTMLElement | null
    const idx = Number(target?.closest<HTMLElement>('[data-box]')?.dataset.box ?? NaN)
    const fixedIdx = Number(target?.closest<HTMLElement>('[data-fixed]')?.dataset.fixed ?? NaN)
    const list = props.boxes ?? []
    // 现有的框的角：拖成一个新的框（松手时交出去）。
    const f = Number.isInteger(fixedIdx) ? fixedShown.value.find((x) => x.index === fixedIdx) : undefined
    if (handle && f) {
      drag = { kind: 'fixed-resize', index: f.index, corner: handle, rect: { ...f.rect } }
      emit('select', null)
      draft.value = null
      box.value.setPointerCapture(e.pointerId)
      e.preventDefault()
      return
    }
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
  } else if (d.kind === 'box-resize' || d.kind === 'fixed-resize') {
    const c = d.rect
    const fx = d.corner.includes('w') ? c.x + c.w : c.x
    const fy = d.corner.includes('n') ? c.y + c.h : c.y
    const r = rectOf(fx, fy, p.x, p.y)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) draft.value = d.kind === 'box-resize' ? { index: d.index, rect: r } : { index: null, fixed: d.index, rect: r }
  } else if (d.kind === 'new') {
    const r = rectOf(d.ox, d.oy, p.x, p.y)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) emit('update:crop', r)
  } else if (d.kind === 'move') {
    const x = Math.max(0, Math.min(props.width - d.rect.w, d.rect.x + p.x - d.ox))
    const y = Math.max(0, Math.min(props.height - d.rect.h, d.rect.y + p.y - d.oy))
    emit('update:crop', { ...d.rect, x, y })
  } else {
    // 拖的那个角（或边）跟着鼠标，对面不动；拖边时另一个方向不变（M29-2 加了四条边的中点）。
    const c = d.rect
    let [x0, y0, x1, y1] = [c.x, c.y, c.x + c.w, c.y + c.h]
    if (d.corner.includes('w')) x0 = p.x
    if (d.corner.includes('e')) x1 = p.x
    if (d.corner.includes('n')) y0 = p.y
    if (d.corner.includes('s')) y1 = p.y
    const r = rectOf(x0, y0, x1, y1)
    if (r.w >= MIN_BOX && r.h >= MIN_BOX) emit('update:crop', r)
  }
}

function onUp(e: PointerEvent) {
  const d = draft.value
  drag = null
  draft.value = null
  box.value?.releasePointerCapture(e.pointerId)
  if (!d || !props.boxing) return
  if (d.fixed !== undefined) emit('resize-fixed', d.fixed, d.rect)
  else if (d.index === null) emit('add-box', d.rect)
  else emit('update-box', d.index, d.rect)
}

/** 画的框：拖着的那个画拖到的位置，正在拖出的新框（含拖角的现有的框）画在最后。 */
const shownBoxes = computed(() => {
  if (!props.boxing) return []
  const d = draft.value
  const list: { key: string; rect: StageRect; index: number | null }[] = (props.boxes ?? []).map((b, i) => ({
    key: String(i),
    rect: d && d.index === i ? d.rect : b,
    index: i,
  }))
  if (d && d.index === null) list.push({ key: 'new', rect: d.rect, index: null })
  return list
})

/** 现有的框（改照片框、章框）：没删掉的、在图上的；正在拖角的那个不画（画成新框）。rect 是外接矩形。 */
const fixedShown = computed(() => {
  if (props.boxing !== 'photos' && props.boxing !== 'seals') return []
  const out: { index: number; corners: [number, number][]; shape: 'box' | 'polygon'; rect: StageRect }[] = []
  ;(props.fixed ?? []).forEach((m, index) => {
    if (m.removed || !m.corners || draft.value?.fixed === index) return
    const xs = m.corners.map((c) => c[0])
    const ys = m.corners.map((c) => c[1])
    const x = Math.min(...xs)
    const y = Math.min(...ys)
    out.push({ index, corners: m.corners, shape: m.shape, rect: { x, y, w: Math.max(...xs) - x, h: Math.max(...ys) - y } })
  })
  return out
})

/** 框外压暗（框选、改照片框章框；擦除不压暗）：挖掉的是画的框和现有的框。 */
const dimHoles = computed(() => {
  if (!props.boxing || erasing.value) return []
  const rect = (r: StageRect) => `${r.x},${r.y} ${r.x + r.w},${r.y} ${r.x + r.w},${r.y + r.h} ${r.x},${r.y + r.h}`
  return [...fixedShown.value.map((f) => f.corners.map((c) => c.join(',')).join(' ')), ...shownBoxes.value.map((b) => rect(b.rect))]
})
const dimId = `frame-dim-${Math.random().toString(36).slice(2, 10)}`

/** 擦除：框里浅蓝、不压暗，testid 照旧是 erase-box（框选、改照片框章框时是 frame-box）。 */
const erasing = computed(() => props.boxing === 'erase')
/** 照片框、章框的框上有标签（带 ✕）；擦除、框选的框角上是圆的 ×。 */
const tagged = computed(() => props.boxing === 'photos' || props.boxing === 'seals')

function boxStyle(r: StageRect, sel: boolean) {
  return {
    left: `${r.x}px`,
    top: `${r.y}px`,
    width: `${r.w}px`,
    height: `${r.h}px`,
    borderWidth: `${sel ? line.value * 2 : line.value}px`,
  }
}

/** 照片框、章框的标签：贴在框的左上角上面，字的大小不随缩放变。 */
const tagStyle = computed(() => {
  const k = 1 / s.value
  return { bottom: `calc(100% + ${3 * k}px)`, left: `${-line.value}px`, fontSize: `${12 * k}px`, lineHeight: `${18 * k}px`, padding: `0 ${4 * k}px 0 ${7 * k}px`, borderRadius: `${4 * k}px`, gap: `${4 * k}px` }
})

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
/** 裁剪框的把手：四个角和四条边的中点。 */
const CROP_HANDLES = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'] as const
const CURSOR: Record<string, string> = { nw: 'nwse-resize', se: 'nwse-resize', ne: 'nesw-resize', sw: 'nesw-resize', n: 'ns-resize', s: 'ns-resize', e: 'ew-resize', w: 'ew-resize' }
function knobStyle(c: string) {
  const k = knob.value
  const pos: Record<string, string> = {}
  if (c.includes('n')) pos.top = `${-k / 2}px`
  else if (c.includes('s')) pos.bottom = `${-k / 2}px`
  else pos.top = `calc(50% - ${k / 2}px)`
  if (c.includes('w')) pos.left = `${-k / 2}px`
  else if (c.includes('e')) pos.right = `${-k / 2}px`
  else pos.left = `calc(50% - ${k / 2}px)`
  return { width: `${k}px`, height: `${k}px`, ...pos, cursor: CURSOR[c] }
}
</script>

<template>
  <div
    ref="box"
    class="relative min-h-0 flex-1 touch-none overflow-hidden select-none"
    :class="props.cropping || props.boxing ? 'cursor-crosshair' : 'cursor-grab active:cursor-grabbing'"
    data-testid="edit-stage"
    :data-cropping="props.cropping ? 'true' : undefined"
    :data-erasing="props.boxing === 'erase' ? 'true' : undefined"
    :data-boxing="props.boxing && props.boxing !== 'erase' ? props.boxing : undefined"
    :data-scale="s.toFixed(3)"
    @wheel.prevent="onWheel"
    @pointerdown="onDown"
    @pointermove="onMove"
    @pointerup="onUp"
    @pointercancel="onUp"
  >
    <div v-if="props.src" ref="wrap" class="absolute top-0 left-0 origin-top-left" :style="wrapStyle">
      <img
        :src="props.src"
        alt=""
        draggable="false"
        class="block size-full bg-white shadow-[0_1px_3px_rgba(0,0,0,0.1),0_10px_30px_rgba(0,0,0,0.1)]"
        data-testid="edit-preview-img"
      />
      <template v-if="props.under">
        <img
          :src="props.under"
          alt=""
          draggable="false"
          class="absolute inset-0 size-full bg-muted object-contain"
          :style="{ clipPath: `inset(0 ${(1 - (props.split ?? 0.5)) * 100}% 0 0)` }"
          data-testid="edit-compare-under"
        />
        <div
          class="absolute top-0 bottom-0 bg-primary"
          :style="{ left: `${(props.split ?? 0.5) * 100}%`, width: `${2 / s}px`, marginLeft: `${-1 / s}px` }"
          data-testid="edit-compare-divider"
          :data-split="(props.split ?? 0.5).toFixed(2)"
        >
          <span
            class="absolute top-1/2 left-1/2 flex -translate-1/2 cursor-ew-resize items-center justify-center rounded-full border-2 border-primary bg-white font-semibold text-primary"
            :style="{ width: `${28 / s}px`, height: `${28 / s}px`, fontSize: `${12 / s}px` }"
            data-testid="edit-compare-handle"
            @pointerdown.stop="splitDown"
            @pointermove.stop="splitMove"
            @pointerup.stop
          >⇆</span>
        </div>
      </template>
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
          v-for="c in CROP_HANDLES"
          :key="c"
          class="absolute rounded-[2px] bg-primary"
          :style="knobStyle(c)"
          :data-handle="c"
        />
      </div>
      <svg
        v-if="dimHoles.length || fixedShown.length"
        class="pointer-events-none absolute top-0 left-0 overflow-visible"
        :width="props.width"
        :height="props.height"
        :viewBox="`0 0 ${props.width} ${props.height}`"
        data-testid="frame-dim"
      >
        <defs>
          <mask :id="dimId" maskUnits="userSpaceOnUse" x="0" y="0" :width="props.width" :height="props.height">
            <rect x="0" y="0" :width="props.width" :height="props.height" fill="white" />
            <polygon v-for="(h, i) in dimHoles" :key="i" :points="h" fill="black" />
          </mask>
        </defs>
        <rect x="0" y="0" :width="props.width" :height="props.height" fill="rgba(0,0,0,0.25)" :mask="`url(#${dimId})`" />
        <polygon
          v-for="f in fixedShown"
          :key="f.index"
          :points="f.corners.map((c) => c.join(',')).join(' ')"
          fill="none"
          style="stroke: var(--primary)"
          stroke-width="2"
          vector-effect="non-scaling-stroke"
        />
      </svg>
      <div
        v-for="f in fixedShown"
        :key="`fixed-${f.index}`"
        class="absolute"
        :style="{ left: `${f.rect.x}px`, top: `${f.rect.y}px`, width: `${f.rect.w}px`, height: `${f.rect.h}px` }"
        data-testid="frame-mark"
        :data-fixed="f.index"
        :data-index="f.index"
        :data-shape="f.shape"
        :data-x="Math.round(f.rect.x)"
        :data-y="Math.round(f.rect.y)"
        :data-w="Math.round(f.rect.w)"
        :data-h="Math.round(f.rect.h)"
      >
        <i v-for="c in CORNERS" :key="c" class="absolute rounded-[2px] bg-primary" :style="knobStyle(c)" :data-handle="c" />
        <span class="absolute flex items-center bg-primary font-semibold whitespace-nowrap text-white" :style="tagStyle" data-testid="frame-label">
          {{ props.tag }}
          <button
            type="button"
            class="leading-none text-white/90 hover:text-white"
            title="删掉这个框"
            data-testid="frame-mark-remove"
            :data-index="f.index"
            @pointerdown.stop
            @click.stop="emit('remove-fixed', f.index)"
          >✕</button>
        </span>
      </div>
      <div
        v-for="b in shownBoxes"
        :key="b.key"
        class="absolute border-solid border-primary"
        :class="erasing ? 'bg-primary/15' : ''"
        :style="boxStyle(b.rect, b.index !== null && b.index === props.selected)"
        :data-testid="erasing ? 'erase-box' : 'frame-box'"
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
          <span v-if="tagged" class="absolute flex items-center bg-primary font-semibold whitespace-nowrap text-white" :style="tagStyle" data-testid="frame-label">
            {{ props.tag }}
            <button
              type="button"
              class="leading-none text-white/90 hover:text-white"
              title="删掉这个框"
              data-testid="frame-box-remove"
              :data-index="b.index"
              @pointerdown.stop
              @click.stop="emit('remove-box', b.index)"
            >✕</button>
          </span>
          <button
            v-else
            type="button"
            class="absolute flex items-center justify-center rounded-full bg-primary leading-none text-white shadow"
            :style="removeStyle"
            title="删掉这个框"
            :data-testid="erasing ? 'erase-remove' : 'frame-box-remove'"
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
