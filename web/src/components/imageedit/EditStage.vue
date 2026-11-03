<script setup lang="ts">
// 修图窗口左边的预览（M12-3，requirements 5.12）：显示壳给的预览图（<img>，同源地址），适合窗口、放大缩小（按钮、滚轮），
// 放大后拖动平移；框选裁剪时在图上拖出框（拖角调整、拖框移动）。框选擦除（M13）时画出所有擦除框，在空白处拖出新框（可以
// 连续拖多个），拖框移动、拖角调整，框角上的 × 删掉；拖的时候只在这里画，松手才交给修图窗口（一次拖动改一次参数）。
// 最后点过、拖过（含刚拖出来）的擦除框是"选中的"（M14，框线加粗），修图窗口按 Delete / Backspace 删它（selectedBox()）；
// 点空白处、框的个数变了（删了、找装订孔换了、清除）、退出框选时不再选中。
// 坐标都是预览图的像素，换算成全尺寸像素由修图窗口做。
// 截图脚本用的属性：data-testid=edit-stage（data-cropping、data-erasing、data-scale）；edit-preview-img；crop-box（data-x/y/w/h，
// 预览像素）；erase-box（data-index、data-auto、data-selected、data-x/y/w/h，预览像素；正在拖出的新框 data-index="new"）、
// erase-remove（data-index）。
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
  /** 正在框选擦除（M13，和框选裁剪互斥）。 */
  erasing?: boolean
  /** 擦除框（预览图的像素）；erasing 时才显示。auto 的是找装订孔找到的。 */
  boxes?: (StageRect & { auto?: boolean })[]
}>()

const emit = defineEmits<{
  'update:crop': [rect: StageRect]
  /** 拖出一个新的擦除框。 */
  'add-box': [rect: StageRect]
  /** 移动、调整了第 index 个擦除框。 */
  'update-box': [index: number, rect: StageRect]
  /** 删掉第 index 个擦除框。 */
  'remove-box': [index: number]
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

// ---------- 选中的擦除框（M14：键盘删） ----------

/** 最后点过、拖过的擦除框（props.boxes 的下标）。 */
const selected = ref<number | null>(null)
/** 刚拖出一个新框交给修图窗口：框多了一个时选中它（满了没加上就不选）。 */
let addPending = false

watch(
  () => props.boxes?.length ?? 0,
  (n, old) => {
    selected.value = addPending && n === old + 1 ? n - 1 : null
    addPending = false
  },
)
watch(
  () => props.erasing,
  (on) => {
    if (!on) selected.value = null
  },
)

/** 选中的擦除框的下标（没有、不在框选擦除时为 null）。 */
function selectedBox(): number | null {
  const i = selected.value
  return props.erasing && i !== null && i < (props.boxes?.length ?? 0) ? i : null
}

defineExpose({ fit, zoomIn, zoomOut, selectedBox })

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
    // 点在框上就选中它；点空白处不再选中（拖出新框后选中新框）。
    selected.value = hit >= 0 ? hit : null
    addPending = false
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
  if (d.index === null) {
    addPending = true
    emit('add-box', d.rect)
  } else emit('update-box', d.index, d.rect)
}

/** 擦除框：拖着的那个画拖到的位置，正在拖出的新框画在最后。 */
const shownBoxes = computed(() => {
  if (!props.erasing) return []
  const d = draft.value
  const list: { key: string; rect: StageRect; auto: boolean; index: number | null }[] = (props.boxes ?? []).map((b, i) => ({
    key: String(i),
    rect: d && d.index === i ? d.rect : b,
    auto: !!b.auto && !(d && d.index === i),
    index: i,
  }))
  if (d && d.index === null) list.push({ key: 'new', rect: d.rect, auto: false, index: null })
  return list
})

function boxStyle(r: StageRect, auto: boolean, sel: boolean) {
  return {
    left: `${r.x}px`,
    top: `${r.y}px`,
    width: `${r.w}px`,
    height: `${r.h}px`,
    borderWidth: `${sel ? line.value * 2 : line.value}px`,
    borderColor: sel ? (auto ? '#b45309' : '#be185d') : auto ? '#f59e0b' : '#f472b6',
    background: auto ? 'rgba(245, 158, 11, 0.22)' : 'rgba(244, 114, 182, 0.2)',
    // 选中的框（Delete / Backspace 删的是它）：框线加粗、颜色加深，外面再描一圈虚线。
    outline: sel ? `${line.value}px dashed ${auto ? '#b45309' : '#be185d'}` : undefined,
    outlineOffset: sel ? `${line.value * 2}px` : undefined,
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
      <div
        v-for="b in shownBoxes"
        :key="b.key"
        class="absolute border-solid"
        :style="boxStyle(b.rect, b.auto, b.index !== null && b.index === selectedBox())"
        data-testid="erase-box"
        :data-box="b.index ?? undefined"
        :data-index="b.index ?? 'new'"
        :data-auto="b.auto ? 'true' : undefined"
        :data-selected="b.index !== null && b.index === selectedBox() ? 'true' : undefined"
        :data-x="Math.round(b.rect.x)"
        :data-y="Math.round(b.rect.y)"
        :data-w="Math.round(b.rect.w)"
        :data-h="Math.round(b.rect.h)"
      >
        <template v-if="b.index !== null">
          <i
            v-for="c in CORNERS"
            :key="c"
            class="absolute rounded-[2px]"
            :class="b.auto ? 'bg-amber-500' : 'bg-pink-400'"
            :style="knobStyle(c)"
            :data-handle="c"
          />
          <button
            type="button"
            class="absolute flex items-center justify-center rounded-full leading-none text-white shadow"
            :class="b.auto ? 'bg-amber-500' : 'bg-pink-500'"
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
    <slot />
  </div>
</template>
