<script setup lang="ts">
// 对比视图（M2-4，用户决定 Q2）：同一个文件的两个版本（一般左边是上一轮被驳回的版本，右边是当前版本）。
// - side：左右并排，缩放和平移联动：以"为准的一侧"（leader）为准，另一侧跟着动。只有真实的输入才换 leader：
//   在某一侧按下鼠标（拖动）、滚轮，或者调下面的操作方法（工具栏、键盘，按 viewSide 那一侧）；鼠标只是划过不换
//   （M2-4 审查第 1 轮：点"100%"后鼠标划进另一侧，原来为准的一侧的动画会被截断）。换 leader 时先把旧 leader 的
//   目标值（动画的终点，不是动画进行到一半的值）同步给新 leader，接着在新 leader 上操作。
// - toggle：两张叠在同一个位置，只显示一张，`toggleSide()` 在两张之间切换（位置、缩放不变），方便看出差别。
// - 两侧角标写版本号和那一轮的驳回原因（数据由页面传进来：M2-6 用 M2-2 的审核记录，/files 里用文件日志）。
// - 两张原图同时加载（对比时允许，Q2）；每侧是一个 ImageViewer，各自显示加载、失败、太大的提示。
//   `status` 事件带上是哪一侧，页面据此重取过期的图片信息。
// - 操作方法同 ImageViewer（对为准的一侧做，另一侧联动），另有 setMode、toggleMode、showSide、toggleSide。
//   键盘由页面绑定（M2-6）。
//
// 版本对比（M22-2，能力 imageops5，requirements 5.12"处理记录和版本对比"）：给了 align（左边那版的像素 → 右边那版的像素）时
// 两侧按换算联动（不给就是上面的老样子）。还是两个看图控件，各自加载、各自的提示，只是摆法和联动不同：
// - side：并排，两边同步放大、移动：另一侧的中心是这一侧中心换过去的点，1 个原图像素在两边一样大（不是同一张原图时按 DPI），不转角。
// - swipe、onion、diff：两个控件叠在一起（右边那版在上面，底是透明的），左边那版的视口按换算转角、平移，放大到原图像素也叠得准
//   （OpenSeadragon 的视口能转任意角度）。滑动：右边那版的画布裁掉中间那条线左边的部分（拖线，swipe 0～1）；洋葱皮：右边那版的
//   画布调透明度（opacity，1 时下面的不画）；差异：只显示右边那版（变灰），上面画差异的框。叠着时下面那版不显示提示（quiet）。
// - nudgeable（不是同一张原图，滑动、洋葱皮里）：在图上拖动不平移，改成挪左边那版（`nudge` 事件，右边那版的像素），页面改了 align 再联动。
// - 图上的位置（layers）：并排时画在各自的图上，叠着时画在右边那版上（MarksSvg，按各自的视口换到屏幕上）。
// - focus(side, rect)：放大到一处（那一版全尺寸的像素）。
// 截图脚本用的属性：data-testid=compare-viewer，data-mode（side、toggle；M22-2 另有 swipe、onion、diff）、data-showing（left、right）、
// data-aligned（有 align 时）、data-swipe、data-opacity；两侧 data-testid=compare-pane、data-side；compare-swipe-handle。
import { ArrowLeftRightIcon } from '@lucide/vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, type StyleValue, watch } from 'vue'

import { type Align, applyAlign, focusSpan, invertAlign, type Shape } from '@/lib/compare'
import { rejectReasonsText } from '@/lib/reject-reasons'
import type { ViewerImageInfo } from '@/lib/viewer/load-original'
import { OpenSeadragon, type OsdViewer } from '@/lib/viewer/osd'

import ImageViewer, { type ViewerStatus, type ViewerView } from './ImageViewer.vue'
import MarksSvg, { type Matrix } from './MarksSvg.vue'

export interface CompareSide {
  info: ViewerImageInfo | null | undefined
  /** 角标上的版本号。 */
  versionNo: number
  /** 角标上的说明，例如"上一轮"、"当前"。 */
  label?: string
  /** 那一轮的驳回原因（内置的传代码，例如 blur；项目自定义的传中文）；没有驳回时不传。 */
  rejectReasons?: readonly string[] | null
  /** 那一轮驳回的说明。 */
  rejectComment?: string | null
}

export type CompareMode = 'side' | 'toggle' | 'swipe' | 'onion' | 'diff'
export type CompareSideKey = 'left' | 'right'

const props = defineProps<{
  fileId: string
  left: CompareSide
  right: CompareSide
  /** M22-2：左边那版的像素 → 右边那版的像素（不给：老样子，按视口原样联动）。 */
  align?: Align | null
  /** M22-2：画在两边图上的位置（各自那一版的像素）。 */
  layers?: { left: readonly Shape[]; right: readonly Shape[] } | null
  /** M22-2 洋葱皮：右边那版的不透明度（0～1）。 */
  opacity?: number
  /** M22-2：在图上拖动是挪左边那版（手动对齐），不是平移。 */
  nudgeable?: boolean
}>()

const mode = defineModel<CompareMode>('mode', { default: 'side' })
/** toggle 模式下显示哪一侧。 */
const showing = defineModel<CompareSideKey>('showing', { default: 'right' })
/** M22-2 滑动：中间那条线的位置（0～1，从左边数）。 */
const swipe = defineModel<number>('swipe', { default: 0.5 })

const emit = defineEmits<{
  status: [side: CompareSideKey, status: ViewerStatus]
  /** 视图变了（并排时取右侧，同位切换时取显示的那一侧；两侧联动，缩放比例按各自原图的像素算）。 */
  view: [view: ViewerView]
  download: [side: CompareSideKey]
  /** M22-2 手动对齐：左边那版挪了多少（右边那版的像素）。 */
  nudge: [dx: number, dy: number]
}>()

const rootEl = ref<HTMLElement | null>(null)
const leftRef = ref<InstanceType<typeof ImageViewer> | null>(null)
const rightRef = ref<InstanceType<typeof ImageViewer> | null>(null)

const both = () => [leftRef.value, rightRef.value].filter((v): v is InstanceType<typeof ImageViewer> => !!v)

/** 两个控件叠在一起的看法（M22-2）。 */
const stacked = computed(() => mode.value === 'swipe' || mode.value === 'onion' || mode.value === 'diff')

// ---------- 联动 ----------

/** 以哪一侧为准（最近一次真实输入的那一侧；toggle 模式下是显示的那一侧）。 */
let leader: CompareSideKey = 'right'
const cleanups: (() => void)[] = []

function osdOf(side: CompareSideKey): OsdViewer | null {
  return (side === 'left' ? leftRef.value : rightRef.value)?.viewer() ?? null
}

function otherSide(side: CompareSideKey): CompareSideKey {
  return side === 'left' ? 'right' : 'left'
}

/** 那一版全尺寸的宽高（看图控件的坐标就是它）。 */
function sizeOf(side: CompareSideKey): { w: number; h: number } {
  const info = (side === 'left' ? props.left : props.right).info
  return { w: info?.width_px ?? 0, h: info?.height_px ?? 0 }
}

/**
 * 把一侧的缩放、中心、旋转原样同步到另一侧（立即，不动画）。`current` 为 true 时取这一侧此刻的值（联动时每一帧
 * 跟着动画走），false 时取动画的目标值（换 leader、同位切换时，免得把动画截在半路）。有 align 时按换算（见文件开头）。
 */
function syncFrom(side: CompareSideKey, current = true) {
  const a = osdOf(side)
  const b = osdOf(otherSide(side))
  if (!a || !b) return
  const m = props.align
  const wa = sizeOf(side).w
  const wb = sizeOf(otherSide(side)).w
  if (m && wa && wb) {
    syncMapped(a, b, side === 'left' ? m : invertAlign(m), wa, wb, current)
    return
  }
  const rotation = a.viewport.getRotation(current)
  if (Math.abs(b.viewport.getRotation(true) - rotation) > 0.01) b.viewport.setRotation(rotation, true)
  b.viewport.zoomTo(a.viewport.getZoom(current), undefined, true)
  b.viewport.panTo(a.viewport.getCenter(current), true)
}

/**
 * 按换算联动（m：a 那一版的像素 → b 那一版的像素）：b 的中心是 a 的中心换过去的点；1 个 a 像素在屏幕上和它换过去的 m.scale 个
 * b 像素一样长；叠着时 b 多转 −m.rotation 度（a 里的东西转过去和 b 的方向一样），并排时两边转角一样。
 */
function syncMapped(a: OsdViewer, b: OsdViewer, m: Align, wa: number, wb: number, current: boolean) {
  const cwa = a.viewport.getContainerSize().x
  const cwb = b.viewport.getContainerSize().x
  if (!cwa || !cwb) return
  const c = a.viewport.getCenter(current)
  const [x, y] = applyAlign(m, c.x * wa, c.y * wa)
  const rotation = a.viewport.getRotation(current) - (stacked.value ? m.rotation : 0)
  const zoom = (a.viewport.getZoom(current) * (cwa / cwb) * (wb / wa)) / (m.scale || 1)
  if (Math.abs(b.viewport.getRotation(true) - rotation) > 0.001) b.viewport.setRotation(rotation, true)
  b.viewport.zoomTo(zoom, undefined, true)
  b.viewport.panTo(new OpenSeadragon.Point(x / wb, y / wb), true)
}

let resyncFrame = 0
/**
 * 有 align 时：跟着的一侧自己变了（刚加载完回到适合窗口、窗口大小变了），下一帧按为准的一侧此刻的值改回来（取此刻的值，
 * 为准的一侧正在动画时和它每一帧的联动一样，不会来回跳；值一样时 OpenSeadragon 不再发 viewport-change，不会循环）。
 */
function scheduleResync() {
  if (resyncFrame) return
  resyncFrame = requestAnimationFrame(() => {
    resyncFrame = 0
    syncFrom(leader, true)
  })
}

// ---------- 图上的位置：每一侧的视口换到屏幕 ----------

const matrices = shallowRef<{ left: Matrix | null; right: Matrix | null }>({ left: null, right: null })

/** 这一侧的图像素 → 这一侧看图控件里的像素（随缩放、平移、旋转变）。 */
function matrixOf(side: CompareSideKey): Matrix | null {
  const v = osdOf(side)
  const { w } = sizeOf(side)
  if (!v || !w) return null
  const vp = v.viewport
  const p = (x: number, y: number) => vp.pixelFromPoint(new OpenSeadragon.Point(x / w, y / w), true)
  const o = p(0, 0)
  const px = p(w, 0)
  const py = p(0, w)
  return [(px.x - o.x) / w, (px.y - o.y) / w, (py.x - o.x) / w, (py.y - o.y) / w, o.x, o.y]
}

function updateMatrix(side: CompareSideKey) {
  if (!props.layers) return
  matrices.value = { ...matrices.value, [side]: matrixOf(side) }
}

function link() {
  for (const side of ['left', 'right'] as const) {
    const v = osdOf(side)
    if (!v) continue
    const handler = () => {
      if (leader === side) syncFrom(side)
      else if (props.align) scheduleResync()
      updateMatrix(side)
    }
    const onResize = () => updateMatrix(side)
    v.addHandler('viewport-change', handler)
    v.addHandler('resize', onResize)
    v.addHandler('animation-finish', onResize)
    cleanups.push(() => {
      v.removeHandler('viewport-change', handler)
      v.removeHandler('resize', onResize)
      v.removeHandler('animation-finish', onResize)
    })
    updateMatrix(side)
  }
  const r = osdOf('right')
  if (r) {
    const onDrag = (e: { delta: OpenSeadragon.Point; preventDefaultAction: boolean }) => {
      if (!props.nudgeable || !stacked.value) return
      e.preventDefaultAction = true
      const vp = r.viewport
      const w = sizeOf('right').w
      const cw = vp.getContainerSize().x
      if (!w || !cw) return
      // 屏幕上挪的距离 → 右边那版的像素：除以 1 个像素在屏幕上的长度，转回视口的角度。
      const s = (vp.getZoom(true) * cw) / w
      const rad = (vp.getRotation(true) * Math.PI) / 180
      const dx = (Math.cos(rad) * e.delta.x + Math.sin(rad) * e.delta.y) / s
      const dy = (-Math.sin(rad) * e.delta.x + Math.cos(rad) * e.delta.y) / s
      emit('nudge', dx, dy)
    }
    r.addHandler('canvas-drag', onDrag as never)
    cleanups.push(() => r.removeHandler('canvas-drag', onDrag as never))
  }
}

/** 换为准的一侧：先把旧 leader 的目标值同步给新的一侧（旧的一侧还在动画也不截断，两侧都停在终点）。 */
function setLeader(side: CompareSideKey) {
  if (side === leader) return
  syncFrom(leader, false)
  leader = side
}

/** 某一侧有真实的输入（按下鼠标、滚轮）：以这一侧为准。toggle 模式下一直是显示的那一侧。 */
function lead(side: CompareSideKey) {
  if (mode.value === 'toggle') return
  setLeader(side)
}

watch([mode, showing], () => {
  if (mode.value === 'toggle') {
    // 显示的那一侧为准；切换前把它的视图（目标值）同步给另一侧，切过去时位置不变。
    setLeader(showing.value)
  }
  const v = (viewSide() === 'left' ? leftRef.value : rightRef.value)?.getView()
  if (v) emit('view', v)
})

// 有 align 时：换了看法（并排 ↔ 叠着，转角不一样）、换算变了（手动对齐），按右边那版重新联动。
watch(
  () => [mode.value, props.align] as const,
  () => {
    if (!props.align) return
    if (stacked.value) leader = 'right'
    void nextTick(() => syncFrom(leader, false))
  },
)

/** 工具栏显示哪一侧的视图：并排时取右侧（当前版本），同位切换时取显示的那一侧。 */
function viewSide(): CompareSideKey {
  return mode.value === 'toggle' ? showing.value : 'right'
}

function onSideView(side: CompareSideKey, v: ViewerView) {
  if (side === viewSide()) emit('view', v)
}

onMounted(() => {
  void nextTick(link)
})
// 位置是后来才有的（对齐信息晚到）：先按现在的视口算一次。
watch(
  () => !!props.layers,
  (on) => {
    if (!on) return
    updateMatrix('left')
    updateMatrix('right')
  },
)
onBeforeUnmount(() => {
  for (const c of cleanups) c()
  cleanups.length = 0
  if (resyncFrame) cancelAnimationFrame(resyncFrame)
})

// ---------- 对外的方法 ----------
// 缩放、旋转只对"为准的一侧"（并排时右侧，同位切换时显示的一侧）做，另一侧跟着联动；两侧原图的像素不同时
// （例如 150 DPI 和 300 DPI），100% 按为准的一侧算。

function primary(): InstanceType<typeof ImageViewer> | null {
  const side = viewSide()
  setLeader(side)
  return side === 'left' ? leftRef.value : rightRef.value
}

function fit() {
  primary()?.fit()
}
function actualSize() {
  primary()?.actualSize()
}
function toggleFit() {
  primary()?.toggleFit()
}
function zoomIn() {
  primary()?.zoomIn()
}
function zoomOut() {
  primary()?.zoomOut()
}
function rotateLeft() {
  primary()?.rotateLeft()
}
function rotateRight() {
  primary()?.rotateRight()
}
function resetRotation() {
  primary()?.resetRotation()
}
function setMode(m: CompareMode) {
  mode.value = m
}
function toggleMode() {
  mode.value = mode.value === 'side' ? 'toggle' : 'side'
}
function showSide(side: CompareSideKey) {
  if (mode.value === 'toggle') syncFrom(showing.value, false)
  showing.value = side
}
/** toggle 模式下切换显示的一侧（side 模式下先切到 toggle）。 */
function toggleSide() {
  if (mode.value !== 'toggle') {
    mode.value = 'toggle'
    return
  }
  showSide(showing.value === 'left' ? 'right' : 'left')
}
function getView(): ViewerView | null {
  return (viewSide() === 'left' ? leftRef.value : rightRef.value)?.getView() ?? null
}
function reload() {
  for (const v of both()) v.reload()
}

/**
 * 放大到一处（side 那一版全尺寸的像素）：两个方向各留一些边（[focusSpan]），不比"适合窗口"小（几个框离得远时只是移过去）。
 * 缩放 1 = 图宽占满可见的宽，所以看到的宽是 w / zoom、高是 w / zoom × 容器的高宽比。
 */
function focus(side: CompareSideKey, r: { x: number; y: number; w: number; h: number }) {
  const v = osdOf(side)
  const { w } = sizeOf(side)
  if (!v || !w) return
  if (side !== leader) setLeader(side)
  const vp = v.viewport
  const cs = vp.getContainerSize()
  const aspect = cs.x ? cs.y / cs.x : 1
  const zoom = Math.min(w / focusSpan(r.w, w), (w * aspect) / focusSpan(r.h, w))
  vp.panTo(new OpenSeadragon.Point((r.x + r.w / 2) / w, (r.y + r.h / 2) / w))
  vp.zoomTo(Math.max(zoom, vp.getHomeZoom()))
  vp.applyConstraints()
}

defineExpose({
  fit,
  actualSize,
  toggleFit,
  zoomIn,
  zoomOut,
  rotateLeft,
  rotateRight,
  resetRotation,
  setMode,
  toggleMode,
  showSide,
  toggleSide,
  getView,
  reload,
  focus,
})

// ---------- 摆法 ----------

function reasonsOf(side: CompareSide): string {
  return rejectReasonsText(side.rejectReasons)
}

const sides = computed(() => [
  { key: 'left' as const, side: props.left },
  { key: 'right' as const, side: props.right },
])

function paneClass(key: CompareSideKey) {
  if (mode.value === 'side') return 'relative flex-1'
  if (mode.value === 'toggle') return ['absolute inset-0', showing.value === key ? 'z-10' : 'invisible z-0']
  if (key === 'right') return 'absolute inset-0 z-10'
  return ['absolute inset-0 z-0', mode.value === 'diff' ? 'invisible' : '']
}

/** 叠着时右边那版的画布：滑动裁掉线左边的，洋葱皮调透明度，差异变灰；左边那版洋葱皮全不透明时不画。 */
function canvasStyle(key: CompareSideKey): StyleValue {
  if (!stacked.value) return undefined
  if (key === 'left') return mode.value === 'onion' && (props.opacity ?? 0.5) >= 1 ? { opacity: 0 } : undefined
  if (mode.value === 'swipe') return { clipPath: `inset(0 0 0 ${(swipe.value * 100).toFixed(2)}%)` }
  if (mode.value === 'onion') return { opacity: props.opacity ?? 0.5 }
  return { filter: 'grayscale(1)', opacity: 0.5 }
}

/** 这一侧的图上画什么：并排时各画各的，叠着时只画在右边那版上。 */
function layerOf(key: CompareSideKey): readonly Shape[] {
  const l = props.layers
  if (!l) return []
  if (stacked.value && key === 'left') return []
  return key === 'left' ? l.left : l.right
}

/** 角标：老样子一直有；M22-2 只在并排时有（叠着时页面在上面写"v1 ← 拖动 → v4"之类）。 */
const showLabels = computed(() => !props.align || mode.value === 'side')

// ---------- 滑动的线 ----------

let swipeDrag = false
function onSwipeDown(e: PointerEvent) {
  if (e.button !== 0) return
  swipeDrag = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  onSwipeMove(e)
  e.preventDefault()
}
function onSwipeMove(e: PointerEvent) {
  if (!swipeDrag || !rootEl.value) return
  const r = rootEl.value.getBoundingClientRect()
  if (r.width) swipe.value = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width))
}
function onSwipeUp(e: PointerEvent) {
  swipeDrag = false
  ;(e.currentTarget as HTMLElement).releasePointerCapture?.(e.pointerId)
}

const alignAttr = computed(() => {
  const m = props.align
  return m ? [m.a, m.b, m.c, m.d, m.e, m.f].map((v) => v.toFixed(4)).join(',') : undefined
})
</script>

<template>
  <div
    ref="rootEl"
    class="relative flex min-h-0 min-w-0 flex-1 bg-canvas"
    :class="mode === 'side' ? 'gap-px' : ''"
    data-testid="compare-viewer"
    :data-mode="mode"
    :data-showing="showing"
    :data-aligned="alignAttr"
    :data-swipe="mode === 'swipe' ? swipe.toFixed(3) : undefined"
    :data-opacity="mode === 'onion' ? (props.opacity ?? 0.5).toFixed(2) : undefined"
  >
    <div
      v-for="{ key, side } in sides"
      :key="key"
      class="min-h-0 min-w-0"
      :class="paneClass(key)"
      data-testid="compare-pane"
      :data-side="key"
      @pointerdown.capture="lead(key)"
      @wheel.capture="lead(key)"
    >
      <ImageViewer
        :ref="(el) => (key === 'left' ? (leftRef = el as never) : (rightRef = el as never))"
        class="size-full"
        :class="stacked && key === 'right' ? 'bg-transparent!' : ''"
        :file-id="props.fileId"
        :info="side.info"
        :canvas-style="canvasStyle(key)"
        :quiet="stacked && key === 'left'"
        @status="(s) => emit('status', key, s)"
        @view="(v) => onSideView(key, v)"
        @download="emit('download', key)"
      >
        <MarksSvg
          v-if="layerOf(key).length"
          :matrix="matrices[key]"
          :width="sizeOf(key).w"
          :height="sizeOf(key).h"
          :shapes="layerOf(key)"
          :data-side="key"
        />
        <div
          v-if="showLabels"
          class="pointer-events-none absolute top-2 left-2 flex max-w-[calc(100%-1rem)] flex-col items-start gap-1"
          data-testid="compare-label"
          :data-side="key"
        >
          <span
            class="rounded px-1.5 font-mono text-xs leading-5 font-medium shadow-outline"
            :class="key === 'right' ? 'bg-foreground text-background' : 'bg-background text-foreground'"
          >v{{ side.versionNo }}<template v-if="side.label"> · {{ side.label }}</template></span>
          <span
            v-if="side.rejectReasons?.length"
            class="max-w-full text-xs leading-5 text-destructive ring-1 ring-destructive/15"
            data-testid="compare-reasons"
          >驳回：{{ reasonsOf(side) }}</span>
          <span
            v-if="side.rejectComment"
            class="line-clamp-2 max-w-full rounded bg-background/90 px-1.5 text-2xs leading-4 text-muted-foreground"
          >{{ side.rejectComment }}</span>
        </div>
      </ImageViewer>
    </div>

    <!-- 滑动：中间那条线（拖它） -->
    <div
      v-if="mode === 'swipe'"
      class="absolute top-0 bottom-0 z-20 w-5 -translate-x-1/2 cursor-ew-resize touch-none"
      :style="{ left: `${swipe * 100}%` }"
      data-testid="compare-swipe-handle"
      :data-pos="swipe.toFixed(3)"
      @pointerdown="onSwipeDown"
      @pointermove="onSwipeMove"
      @pointerup="onSwipeUp"
      @pointercancel="onSwipeUp"
    >
      <div class="absolute inset-y-0 left-1/2 w-[3px] -translate-x-1/2 bg-white shadow-[0_0_0_0.5px_rgba(0,0,0,0.2)]" />
      <div class="absolute inset-y-0 left-1/2 w-[1.5px] -translate-x-1/2 bg-primary" />
      <div class="absolute top-1/2 left-1/2 flex size-7 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full bg-background text-primary shadow-float">
        <ArrowLeftRightIcon class="size-3.5" />
      </div>
    </div>

    <button
      v-if="mode === 'toggle'"
      type="button"
      class="absolute top-2 left-1/2 z-20 flex -translate-x-1/2 items-center gap-1 rounded-md bg-background/95 px-2 py-1 text-xs shadow-float hover:bg-background"
      data-testid="compare-toggle-side"
      @click="toggleSide()"
    >
      <ArrowLeftRightIcon class="size-3.5" />
      切换到 v{{ showing === 'left' ? props.right.versionNo : props.left.versionNo }}
    </button>
  </div>
</template>
