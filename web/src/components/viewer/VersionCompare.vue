<script setup lang="ts">
// 版本对比（M22-2，客户端有能力 imageops5 时；requirements 5.12"处理记录和版本对比"，Mockup doclite-version-compare.html 第 2 版）：
// 审核台（C）、文件目录"看原图"、编辑器的历史版本共用这一个。没有 imageops5 的客户端、浏览器里页面照旧用 CompareViewer 的并排和同位切换。
//
// - 上面一行：返回（backLabel，例如"‹ 编辑器"）、标题、四种看法（并排、滑动、洋葱皮、差异）、选两版（v3 → v4；pick 事件，页面重新打开）。
// - 中间：CompareViewer（按 imageops_compare 的 transform 对齐；不是同一张原图的、对齐信息取不到的先把两张的中心对上，滑动、洋葱皮里
//   拖动图、调角度手动对齐，"还原"，只为了看、不保存）。下面一行按看法放：适合、洋葱皮的滑杆（V 在两版之间切换）、手动对齐的角度、
//   差异的图例和"上一处 / 下一处"。展平过的（approximate）写"展平过，叠着看只能大致对上"。
// - 右边"处理记录"（M22-6 改版，设计稿 doclite-compare-sidebar.html）：上面一张小卡片（v1 → v2，不是同一张原图的标"重扫""复制"，
//   同一张原图修出来的标"改了 n 步"（起了作用的几步），一两行说明）；下面按版本竖排成时间线，两头都列（小的那版标"对比起点"，
//   imageops_compare 的 versions 不含它，从 snapshots 补上；当前版本标"当前"），每版"人 · 时间"（今年的不写年份，悬停看完整时间），
//   下面是那一版的几步（按参数推出的标出来）或者灰底小条（没有几步时）；"显示位置"开关；指着一步亮出位置（别的变淡），点一下放大过去。
// - 差异：看法换成"差异"时算（cmp.loadDiff），算的时候写"正在算差异…"，出错写原因；图上编号的框（多了蓝、少了红），一处处看时
//   上面写"第 2 处 · 少了 · 可能是：去底色（v2 · 整页） · 看看有没有丢字"，右边亮出那一步；不是同一张原图时置灰。
// - 键：keyV 时 V（洋葱皮里两版之间切换，别的看法先换成洋葱皮、显示左边那版）；keyEsc 时 Esc 返回。审核台自己绑键（调 pressV）。
// 截图脚本用的属性：data-testid=version-compare（data-mode、data-geo：off、loading、ready、error；data-aligned、data-approximate、
// data-diff：idle、loading、ready、error）；compare-back、compare-title、compare-mode-side/swipe/onion/diff（aria-checked、disabled、title）、
// compare-pick-left、compare-pick-right；compare-tag；compare-bar（data-mode）、compare-fit、compare-opacity、compare-angle、
// compare-angle-value、compare-reset、compare-approximate、compare-geo-error、compare-diff-legend（data-more、data-less）、
// compare-diff-prev、compare-diff-next、compare-diff-pos、compare-diff-loading、compare-diff-error、compare-quiet、compare-region
// （data-index、data-kind、data-faint）；处理记录 compare-steps、compare-show-marks（aria-checked）、compare-summary（data-pill）、
// compare-steps-caption、compare-version（data-version、data-start）、compare-current、compare-start、compare-who、
// compare-step（data-key、data-type、data-change、data-on、data-marks）、compare-no-steps、compare-inferred；图上的见 MarksSvg。
import { useEventListener } from '@vueuse/core'
import { ChevronLeftIcon, ChevronRightIcon, LoaderCircleIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, watch } from 'vue'

import type { SnapshotItem } from '@/api/types'
import { NativeSelect } from '@/components/ui/native-select'
import type { SnapshotCompare } from '@/composables/useSnapshotCompare'
import {
  type Align,
  alignOf,
  angleFixed,
  causeKey,
  causeText,
  type CompareVersion,
  diffShapes,
  manualAlign,
  noStepsText,
  refLabel,
  type Shape,
  shapesBounds,
  stepKey,
  stepShapes,
  stepText,
} from '@/lib/compare'
import { snapshotLabel } from '@/lib/files'
import { formatDateTime, formatShortDateTime } from '@/lib/format'
import { isEditable } from '@/lib/utils'

import CompareViewer, { type CompareMode, type CompareSideKey } from './CompareViewer.vue'
import type { ViewerStatus, ViewerView } from './ImageViewer.vue'

const props = defineProps<{
  cmp: SnapshotCompare
  /** 返回按钮的字（"编辑器""审核"）；不给就没有返回按钮。 */
  backLabel?: string
  title?: string
  /** 自己绑 V（洋葱皮里切换）。 */
  keyV?: boolean
  /** 自己绑 Esc（返回）。 */
  keyEsc?: boolean
}>()

const emit = defineEmits<{
  close: []
  /** 换两版（页面按这两版重新打开）。 */
  pick: [left: string, right: string]
  status: [side: CompareSideKey, status: ViewerStatus]
  view: [view: ViewerView]
  download: [side: CompareSideKey]
}>()

const cmp = props.cmp
const viewerRef = ref<InstanceType<typeof CompareViewer> | null>(null)
const pair = computed(() => cmp.pair.value!)
const geo = computed(() => cmp.geo.value)
const info = computed(() => (geo.value.state === 'ready' ? geo.value.info : null))
const versions = computed<CompareVersion[]>(() => info.value?.versions ?? [])
const aligned = computed(() => !!info.value?.aligned && !!info.value.transform)
/** 没有换算：不是同一张原图，或者对齐信息取不到（先把中心对上，可以手动对齐）。 */
const manual = computed(() => geo.value.state === 'error' || (geo.value.state === 'ready' && !aligned.value))
const leftNo = computed(() => pair.value.left.versionNo)
const rightNo = computed(() => pair.value.right.versionNo)

// ---------- 看法 ----------

const MODES: { key: Exclude<CompareMode, 'toggle'>; label: string }[] = [
  { key: 'side', label: '并排' },
  { key: 'swipe', label: '滑动' },
  { key: 'onion', label: '洋葱皮' },
  { key: 'diff', label: '差异' },
]

/** 这种看法为什么不能用（null：能用）。 */
function modeOff(k: CompareMode): string | null {
  if (k === 'side') return null
  if (geo.value.state === 'loading') return '正在取对齐信息…'
  if (k !== 'diff') return null
  if (geo.value.state === 'error') return `取不到对齐信息，不能算差异：${geo.value.error}`
  if (!aligned.value) return '两次扫描对不齐，不能算差异'
  return null
}

function setMode(k: CompareMode) {
  if (modeOff(k)) return
  cmp.mode.value = k
}

const mode = computed(() => cmp.mode.value)
const stackedMode = computed(() => mode.value === 'swipe' || mode.value === 'onion' || mode.value === 'diff')

// ---------- 对齐 ----------

const nudge = reactive({ dx: 0, dy: 0, angle: 0 })
const opacity = ref(0.5)
const swipe = ref(0.5)

const align = computed<Align>(() => {
  const i = info.value
  if (i?.aligned && i.transform) return alignOf(i.transform, i.rotation)
  const size = (s: typeof pair.value.left) => ({ width: s.info?.width_px ?? 0, height: s.info?.height_px ?? 0, dpi: s.info?.dpi ?? null })
  return manualAlign(size(pair.value.left), size(pair.value.right), { ...nudge })
})

function onNudge(dx: number, dy: number) {
  nudge.dx += dx
  nudge.dy += dy
}
function resetNudge() {
  Object.assign(nudge, { dx: 0, dy: 0, angle: 0 })
}
function setAngle(raw: string) {
  const v = Math.round(Number(raw) * 10) / 10
  if (Number.isFinite(v)) nudge.angle = Math.max(-10, Math.min(10, v))
}

// ---------- 处理记录、位置 ----------

const showMarks = ref(true)
/** 指着的一步。 */
const hover = ref<string | null>(null)
/** 点过的一步、差异里看的那一处的"可能是"。 */
const picked = ref<string | null>(null)
const highlight = computed(() => hover.value ?? picked.value)

const hasMarks = computed(() => versions.value.some((v) => v.steps.some((s) => s.marks.left.length || s.marks.right.length)))

/** 差异里看的第几处（从 1 数，0 是没在看哪一处）。 */
const region = ref(0)
const diffResult = computed(() => (cmp.diff.value.state === 'ready' ? cmp.diff.value.result : null))
const regions = computed(() => diffResult.value?.regions ?? [])
const currentRegion = computed(() => (region.value ? (regions.value[region.value - 1] ?? null) : null))

const layers = computed<{ left: Shape[]; right: Shape[] } | null>(() => {
  if (mode.value === 'diff') return diffResult.value ? { left: [], right: diffShapes(regions.value, region.value) } : null
  if (!showMarks.value || !hasMarks.value) return null
  return {
    left: mode.value === 'side' ? stepShapes(versions.value, 'left', highlight.value, true) : [],
    right: stepShapes(versions.value, 'right', highlight.value),
  }
})

watch(mode, () => {
  region.value = 0
  picked.value = null
})

function snapshotOf(sid: string): SnapshotItem | undefined {
  return pair.value.snapshots?.find((s) => s.snapshot_id === sid)
}

const currentSid = computed(() => {
  const list = pair.value.snapshots
  return list?.length ? list[list.length - 1]!.snapshot_id : null
})

/** 点一步：放大到它的位置（右边那版上有就看右边的，没有就切到并排看左边的）。 */
async function focusStep(v: CompareVersion, index: number) {
  const s = v.steps[index]
  if (!s) return
  const right = shapesBounds(s.marks.right)
  const left = right ? null : shapesBounds(s.marks.left)
  // 换看法会清掉亮着的一步，先换再亮；摆法变了，等看图控件按新的大小摆好再放大（不然会被"适合窗口"盖掉）。
  if ((right && mode.value === 'diff') || (left && mode.value !== 'side')) {
    setMode('side')
    await nextTick()
    await new Promise((r) => setTimeout(r, 150))
  }
  picked.value = stepKey(v.version_no, index)
  if (right) viewerRef.value?.focus('right', right)
  else if (left) viewerRef.value?.focus('left', left)
}

// ---------- 处理记录：小卡片和时间线（M22-6） ----------

const loNo = computed(() => Math.min(leftNo.value, rightNo.value))
const hiNo = computed(() => Math.max(leftNo.value, rightNo.value))

/** 时间线上的一版：imageops_compare 的 versions（不含小的那版）前面补上对比起点（从 snapshots 取，没有几步）。 */
interface TimelineNode {
  version: CompareVersion
  start: boolean
}

const nodes = computed<TimelineNode[]>(() => {
  if (!info.value || loNo.value === hiNo.value) return []
  const list: TimelineNode[] = versions.value.map((v) => ({ version: v, start: false }))
  if (versions.value[0]?.version_no !== loNo.value) {
    const s = pair.value.snapshots?.find((x) => x.version_no === loNo.value)
      ?? [pair.value.left.info, pair.value.right.info].find((x) => x?.version_no === loNo.value)
    if (s) {
      const type = (s as Partial<SnapshotItem>).snapshot_type ?? 'original'
      list.unshift({
        start: true,
        version: {
          snapshot_id: s.snapshot_id,
          version_no: s.version_no,
          snapshot_type: type as CompareVersion['snapshot_type'],
          base_snapshot_id: '',
          parent_version_no: null,
          restored_from: null,
          inferred: false,
          steps: [],
        },
      })
    }
  } else list[0]!.start = true
  return list
})

/** 时间线上一版的类型（恢复的写"恢复为 vN"，对比起点的从 snapshots 取 edit_ops）。 */
function nodeLabel(v: CompareVersion): string {
  const s = snapshotOf(v.snapshot_id)
  return snapshotLabel({ snapshot_type: v.snapshot_type, edit_ops: s?.edit_ops ?? null, restored_from: v.restored_from })
}

function whoOf(v: CompareVersion): { text: string; title: string } | null {
  const s = snapshotOf(v.snapshot_id)
  if (!s) return null
  const who = s.created_by_name ?? '系统'
  return { text: `${who} · ${formatShortDateTime(s.created_at)}`, title: `${who} ${formatDateTime(s.created_at)}` }
}

/** 改了几步：起了作用的（没找到、用不上、测不了的不算；恢复的版本列的是被恢复那一版的几步，不再算一遍）。 */
const changedCount = computed(() =>
  versions.value.reduce((n, v) => (v.snapshot_type === 'restore' ? n : n + v.steps.filter((s) => !stepText(s).muted).length), 0),
)

/** 不是同一张原图时为什么：中间最后一版换了原图的是重扫还是复制来的。 */
const newBase = computed<'rescan' | 'copy' | null>(() => {
  for (let i = versions.value.length - 1; i >= 0; i--) {
    const t = versions.value[i]!.snapshot_type
    if (t === 'rescan' || t === 'copy') return t
  }
  return null
})

/** 小卡片：右上角的小标签和一两行说明。 */
const summary = computed<{ pill: { text: string; tone: string } | null; lines: string[] }>(() => {
  const g = geo.value
  if (g.state === 'loading') return { pill: null, lines: ['正在取处理记录…'] }
  if (g.state === 'error') return { pill: null, lines: [`取不到处理记录：${g.error}`] }
  if (g.state !== 'ready') return { pill: null, lines: [] }
  if (leftNo.value === rightNo.value) return { pill: null, lines: ['两边是同一版'] }
  if (!aligned.value) {
    const drag = '滑动、洋葱皮里可以拖动图来对齐。'
    if (newBase.value === 'rescan') return { pill: { text: '重扫', tone: 'orange' }, lines: [`换了一张新扫描件，和 v${loNo.value} 不是同一张图，看不了差异。`, drag] }
    if (newBase.value === 'copy') return { pill: { text: '复制', tone: 'orange' }, lines: [`是复制来的，和 v${loNo.value} 不是同一张图，看不了差异。`, drag] }
    return { pill: { text: '原图不同', tone: 'orange' }, lines: [`v${loNo.value}、v${hiNo.value} 不是同一张原图修出来的，看不了差异。`, drag] }
  }
  return { pill: { text: `改了 ${changedCount.value} 步`, tone: 'blue' }, lines: ['指着一步看它在图上哪里，点一下放大过去。'] }
})

// ---------- 差异 ----------

function go(delta: number) {
  const n = regions.value.length
  if (!n) return
  region.value = delta > 0 ? (region.value % n) + 1 : ((region.value - 2 + n) % n) + 1
  const r = regions.value[region.value - 1]!
  picked.value = causeKey(r, versions.value)
  viewerRef.value?.focus('right', r)
}

const quietText = computed(() =>
  (diffResult.value?.quiet ?? []).map((q) => `${refLabel(q, versions.value)}（v${q.version_no}）`).join('、'),
)

function fit() {
  region.value = 0
  picked.value = null
  viewerRef.value?.fit()
}

// ---------- 选两版 ----------

const options = computed(() =>
  (pair.value.snapshots ?? []).map((s) => ({
    sid: s.snapshot_id,
    text: `v${s.version_no} · ${snapshotLabel(s)}${s.snapshot_id === currentSid.value ? ' · 当前' : ''}`,
  })),
)
const leftSid = computed({
  get: () => pair.value.left.info?.snapshot_id ?? '',
  set: (v: string) => emit('pick', v, rightSid.value),
})
const rightSid = computed({
  get: () => pair.value.right.info?.snapshot_id ?? '',
  set: (v: string) => emit('pick', leftSid.value, v),
})

// ---------- 键、对外的方法 ----------

/** V：洋葱皮里在两版之间切换；别的看法先换成洋葱皮、显示左边那版。 */
function pressV() {
  if (mode.value !== 'onion') {
    if (modeOff('onion')) return
    cmp.mode.value = 'onion'
    opacity.value = 0
    return
  }
  opacity.value = opacity.value >= 0.5 ? 0 : 1
}

useEventListener(document, 'keydown', (e: KeyboardEvent) => {
  if (e.defaultPrevented || e.repeat || e.ctrlKey || e.metaKey || e.altKey || isEditable(e.target)) return
  if (document.querySelector('[role=alertdialog][data-state=open], [role=menu][data-state=open]')) return
  if (props.keyV && (e.key === 'v' || e.key === 'V' || e.code === 'KeyV')) {
    e.preventDefault()
    pressV()
  } else if (props.keyEsc && e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  }
})

defineExpose({
  fit: () => fit(),
  actualSize: () => viewerRef.value?.actualSize(),
  toggleFit: () => viewerRef.value?.toggleFit(),
  zoomIn: () => viewerRef.value?.zoomIn(),
  zoomOut: () => viewerRef.value?.zoomOut(),
  rotateLeft: () => viewerRef.value?.rotateLeft(),
  rotateRight: () => viewerRef.value?.rotateRight(),
  resetRotation: () => viewerRef.value?.resetRotation(),
  getView: () => viewerRef.value?.getView() ?? null,
  reload: () => viewerRef.value?.reload(),
  pressV,
  setMode,
})

const LEGEND = 'inline-block size-2.5 rounded-[3px]'

/** 滑杆松手后不留着焦点（审核台的方向键是翻页）。 */
function blurTarget(e: Event) {
  ;(e.target as HTMLElement | null)?.blur()
}
</script>

<template>
  <div
    class="flex min-h-0 min-w-0 flex-1 flex-col bg-canvas"
    data-testid="version-compare"
    :data-mode="mode"
    :data-geo="geo.state"
    :data-aligned="geo.state === 'ready' ? String(aligned) : undefined"
    :data-approximate="info?.approximate ? 'true' : undefined"
    :data-diff="cmp.diff.value.state"
  >
    <!-- 返回、标题、四种看法、选两版 -->
    <header class="relative flex h-11 shrink-0 items-center gap-2 border-b bg-background px-3">
      <button
        v-if="props.backLabel"
        type="button"
        class="inline-flex h-7 items-center gap-0.5 rounded-md pr-2 pl-1 font-medium text-primary hover:bg-fill"
        data-testid="compare-back"
        @mousedown.prevent
        @click="emit('close')"
      >
        <ChevronLeftIcon class="size-4" />{{ props.backLabel }}
      </button>
      <span v-if="props.title" class="min-w-0 truncate text-sm font-semibold" data-testid="compare-title">{{ props.title }}</span>
      <div class="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2">
        <div class="ui-seg sm" role="radiogroup" aria-label="对比方式">
          <button
            v-for="m in MODES"
            :key="m.key"
            type="button"
            role="radio"
            :aria-checked="mode === m.key"
            :disabled="!!modeOff(m.key)"
            :title="modeOff(m.key) ?? undefined"
            :data-testid="`compare-mode-${m.key}`"
            @mousedown.prevent
            @click="setMode(m.key)"
          >{{ m.label }}</button>
        </div>
      </div>
      <span class="flex-1" />
      <template v-if="options.length > 1">
        <NativeSelect v-model="leftSid" size="sm" class="max-w-44" aria-label="左边的版本" data-testid="compare-pick-left">
          <option v-for="o in options" :key="o.sid" :value="o.sid">{{ o.text }}</option>
        </NativeSelect>
        <span class="text-faint">→</span>
        <NativeSelect v-model="rightSid" size="sm" class="max-w-44" aria-label="右边的版本" data-testid="compare-pick-right">
          <option v-for="o in options" :key="o.sid" :value="o.sid">{{ o.text }}</option>
        </NativeSelect>
      </template>
    </header>

    <div class="flex min-h-0 flex-1">
      <div class="relative flex min-w-0 flex-1 flex-col">
        <!-- 叠着看时上面写看的是什么；差异时写看到第几处、可能是哪一步 -->
        <div
          v-if="stackedMode"
          class="shrink-0 px-4 pt-2 pb-1.5 text-center text-xs font-medium text-muted-foreground"
          data-testid="compare-tag"
        >
          <template v-if="mode === 'swipe'"><b class="text-foreground">v{{ leftNo }}</b> ← 拖动 → <b class="text-foreground">v{{ rightNo }}</b></template>
          <template v-else-if="mode === 'onion'">
            <template v-if="manual">两次扫描，按参数对不齐：<b class="text-foreground">拖动图</b>、调角度对齐（只为了看，不保存）</template>
            <template v-else><b class="text-foreground">v{{ leftNo }}</b> 和 <b class="text-foreground">v{{ rightNo }}</b> 叠在一起</template>
          </template>
          <template v-else-if="currentRegion">
            <span
              :class="currentRegion.kind === 'more' ? 'text-primary' : 'text-destructive'"
              data-testid="compare-region"
              :data-index="region"
              :data-kind="currentRegion.kind"
              :data-faint="currentRegion.faint ? 'true' : undefined"
            >第 {{ region }} 处 · {{ currentRegion.kind === 'more' ? '多了' : '少了' }}</span>
            <span class="font-normal"> · 可能是：{{ causeText(currentRegion, versions) }}</span>
            <b v-if="currentRegion.faint" class="text-destructive"> · 看看有没有丢字</b>
          </template>
          <template v-else>
            <span>v{{ rightNo }} 上亮出比 v{{ leftNo }} 多了、少了的字和痕迹</span>
            <span v-if="quietText" class="block font-normal" data-testid="compare-quiet">整页的、摆正裁边的不标：{{ quietText }}</span>
          </template>
        </div>

        <div class="relative flex min-h-0 flex-1">
          <CompareViewer
            ref="viewerRef"
            v-model:mode="cmp.mode.value"
            v-model:showing="cmp.showing.value"
            v-model:swipe="swipe"
            :file-id="pair.fileId"
            :left="pair.left"
            :right="pair.right"
            :align="align"
            :layers="layers"
            :opacity="opacity"
            :nudgeable="manual && (mode === 'swipe' || mode === 'onion')"
            @nudge="onNudge"
            @status="(side, s) => emit('status', side, s)"
            @view="(v) => emit('view', v)"
            @download="(side) => emit('download', side)"
          />
          <div
            v-if="mode === 'diff' && cmp.diff.value.state === 'loading'"
            class="pointer-events-none absolute top-3 left-1/2 z-30 flex -translate-x-1/2 items-center gap-2 rounded-full bg-background/95 px-3 py-1.5 text-xs shadow-float"
            data-testid="compare-diff-loading"
          >
            <LoaderCircleIcon class="size-3.5 animate-spin text-muted-foreground" />正在算差异…
          </div>
          <div
            v-else-if="mode === 'diff' && cmp.diff.value.state === 'error'"
            class="absolute top-3 left-1/2 z-30 flex max-w-[80%] -translate-x-1/2 items-center gap-2 rounded-full bg-background/95 py-1 pr-1.5 pl-3 text-xs text-destructive shadow-float"
            data-testid="compare-diff-error"
          >
            <span class="truncate">算不了差异：{{ cmp.diff.value.error }}</span>
            <button type="button" class="hint-btn" @click="cmp.loadDiff()">重试</button>
          </div>
        </div>

        <!-- 下面一行：按看法放 -->
        <div class="flex h-11 shrink-0 items-center justify-center gap-3 px-4 text-xs text-muted-foreground" data-testid="compare-bar" :data-mode="mode">
          <template v-if="mode === 'side'">
            <span>两边同步放大、移动<template v-if="manual"> · 两次扫描，位置不一样</template></span>
          </template>
          <template v-else-if="mode === 'onion'">
            <b class="text-foreground">v{{ leftNo }}</b>
            <input
              type="range"
              min="0"
              max="100"
              :value="Math.round(opacity * 100)"
              class="h-[3px] w-48 accent-primary"
              aria-label="透明度"
              data-testid="compare-opacity"
              @input="opacity = Number(($event.target as HTMLInputElement).value) / 100"
              @change="blurTarget"
            />
            <b class="text-foreground">v{{ rightNo }}</b>
            <span class="text-faint">按 V 切换</span>
          </template>
          <template v-else-if="mode === 'swipe' && !manual">
            <span>已按 v{{ rightNo }} 对齐</span>
          </template>
          <template v-if="(mode === 'swipe' || mode === 'onion') && manual">
            <span>拖动图对齐</span>
            <span>角度</span>
            <input
              type="range"
              min="-10"
              max="10"
              step="0.1"
              :value="nudge.angle"
              class="h-[3px] w-28 accent-primary"
              aria-label="角度"
              data-testid="compare-angle"
              @input="setAngle(($event.target as HTMLInputElement).value)"
              @change="blurTarget"
            />
            <span class="w-10 text-foreground tabular-nums" data-testid="compare-angle-value">{{ nudge.angle > 0 ? '+' : '' }}{{ angleFixed(nudge.angle) }}</span>
            <button type="button" class="hint-btn" data-testid="compare-reset" @mousedown.prevent @click="resetNudge()">还原</button>
          </template>
          <span v-if="(mode === 'swipe' || mode === 'onion') && info?.approximate" class="text-warn" data-testid="compare-approximate">展平过，叠着看只能大致对上</span>
          <template v-if="mode === 'diff' && diffResult">
            <span class="inline-flex items-center gap-1.5" data-testid="compare-diff-legend" :data-more="diffResult.more" :data-less="diffResult.less">
              <i :class="LEGEND" class="bg-primary" />多了 {{ diffResult.more }}
              <span class="text-faint">·</span>
              <i :class="LEGEND" class="bg-destructive" />少了 {{ diffResult.less }}
              <span v-if="diffResult.truncated" class="text-faint">（只列面积大的 50 处）</span>
            </span>
            <span class="flex items-center">
              <button type="button" class="hint-btn px-1.5!" :disabled="!regions.length" title="上一处" data-testid="compare-diff-prev" @mousedown.prevent @click="go(-1)"><ChevronLeftIcon class="size-3.5" /></button>
              <span class="min-w-14 text-center tabular-nums" data-testid="compare-diff-pos">{{ region ? `${region} / ${regions.length}` : regions.length ? '下一处' : '没有差异' }}</span>
              <button type="button" class="hint-btn px-1.5!" :disabled="!regions.length" title="下一处" data-testid="compare-diff-next" @mousedown.prevent @click="go(1)"><ChevronRightIcon class="size-3.5" /></button>
            </span>
          </template>
          <span v-if="geo.state === 'error' && mode !== 'diff'" class="max-w-[40%] truncate text-warn" :title="geo.error ?? undefined" data-testid="compare-geo-error">取不到对齐信息：{{ geo.error }}</span>
          <button type="button" class="hint-btn" data-testid="compare-fit" @mousedown.prevent @click="fit()">适合</button>
        </div>
      </div>

      <!-- 右边：处理记录 -->
      <aside class="ui-inspector px-3.5 pt-3 pb-4 text-[13px]" data-testid="compare-steps">
        <div class="flex items-center gap-2">
          <span class="font-semibold">处理记录</span>
          <span class="flex-1" />
          <template v-if="hasMarks && mode !== 'diff'">
            <span class="text-xs text-muted-foreground">显示位置</span>
            <button
              type="button"
              role="switch"
              :aria-checked="showMarks"
              class="relative h-[18px] w-[30px] shrink-0 rounded-full transition-colors"
              :class="showMarks ? 'bg-primary' : 'bg-[#d1d1d6]'"
              data-testid="compare-show-marks"
              @mousedown.prevent
              @click="showMarks = !showMarks"
            >
              <span class="absolute top-[2px] size-[14px] rounded-full bg-white shadow transition-[left]" :class="showMarks ? 'left-[14px]' : 'left-[2px]'" />
            </button>
          </template>
        </div>
        <!-- 小卡片：v1 → v2，重扫 / 改了 n 步，一两行说明 -->
        <div
          v-if="summary.lines.length"
          class="mt-2.5 rounded-[10px] px-3 py-2.5 shadow-[0_0_0_0.5px_var(--border)]"
          data-testid="compare-summary"
          :data-pill="summary.pill?.text"
        >
          <div class="flex items-center gap-1.5 text-sm font-semibold">
            v{{ loNo }}<span class="font-normal text-faint">→</span>v{{ hiNo }}
            <span class="flex-1" />
            <span v-if="summary.pill" class="ui-pill" :class="summary.pill.tone">{{ summary.pill.text }}</span>
          </div>
          <p class="mt-1 text-xs leading-[1.55] text-muted-foreground" data-testid="compare-steps-caption">
            <template v-for="(line, i) in summary.lines" :key="i"><br v-if="i" />{{ line }}</template>
          </p>
        </div>
        <!-- 时间线：两头的版本都列（小的那版是对比起点），当前版本标"当前" -->
        <div v-if="nodes.length" class="mt-3.5">
          <div
            v-for="(n, ni) in nodes"
            :key="n.version.snapshot_id"
            class="relative pb-3.5 pl-[22px]"
            data-testid="compare-version"
            :data-version="n.version.version_no"
            :data-start="n.start ? 'true' : undefined"
          >
            <span v-if="ni < nodes.length - 1" class="absolute top-[14px] -bottom-0.5 left-[6px] w-[1.5px] bg-border" />
            <span
              class="absolute top-[5px] left-[1px] size-3 rounded-full"
              :class="n.version.snapshot_id === currentSid ? 'bg-primary' : 'bg-background shadow-[inset_0_0_0_2px_var(--faint)]'"
            />
            <div class="flex min-w-0 items-center gap-1.5">
              <b class="shrink-0 font-semibold">v{{ n.version.version_no }}</b>
              <span class="min-w-0 truncate" :title="nodeLabel(n.version)">{{ nodeLabel(n.version) }}</span>
              <span class="flex-1" />
              <span v-if="n.version.snapshot_id === currentSid" class="ui-pill blue" data-testid="compare-current">当前</span>
              <span v-if="n.start" class="ui-pill" data-testid="compare-start">对比起点</span>
            </div>
            <div v-if="whoOf(n.version)" class="mt-px truncate text-xs text-muted-foreground" :title="whoOf(n.version)!.title" data-testid="compare-who">
              {{ whoOf(n.version)!.text }}
            </div>
            <div v-if="n.version.steps.length" class="-mx-2 mt-1.5">
              <div
                v-for="(s, i) in n.version.steps"
                :key="i"
                class="flex cursor-pointer items-center gap-2 rounded-[7px] px-2 py-1.5"
                :class="[highlight === stepKey(n.version.version_no, i) ? 'bg-fill' : 'hover:bg-fill', stepText(s).removed ? 'text-[#b25f00]' : '']"
                data-testid="compare-step"
                :data-key="stepKey(n.version.version_no, i)"
                :data-type="s.type"
                :data-change="s.change"
                :data-on="highlight === stepKey(n.version.version_no, i) ? 'true' : undefined"
                :data-marks="s.marks.left.length + s.marks.right.length"
                @mouseenter="hover = stepKey(n.version.version_no, i)"
                @mouseleave="hover = null"
                @click="focusStep(n.version, i)"
              >
                <span
                  class="flex size-[18px] shrink-0 items-center justify-center rounded-full text-[11px] font-semibold"
                  :class="highlight === stepKey(n.version.version_no, i) ? (stepText(s).removed ? 'bg-[#ff9500] text-white' : 'bg-primary text-white') : 'bg-fill-strong text-muted-foreground'"
                >{{ i + 1 }}</span>
                <span class="min-w-0 truncate">{{ stepText(s).label }}</span>
                <span class="ml-auto shrink-0 text-xs whitespace-nowrap" :class="stepText(s).muted ? 'text-faint' : 'text-muted-foreground'">{{ stepText(s).value }}</span>
              </div>
            </div>
            <div
              v-else-if="!n.start"
              class="mt-1.5 rounded-[7px] bg-fill px-2 py-1.5 text-xs text-muted-foreground"
              data-testid="compare-no-steps"
            >{{ noStepsText(n.version) }}</div>
            <p v-if="n.version.inferred" class="pt-1 text-2xs text-faint" data-testid="compare-inferred">以前存的，按参数推出，没有先后</p>
          </div>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.hint-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 24px;
  padding: 0 10px;
  border-radius: 12px;
  background: var(--fill);
  color: var(--foreground);
  font-weight: 500;
}
.hint-btn:hover:not(:disabled) {
  background: var(--fill-strong);
}
.hint-btn:disabled {
  opacity: 0.4;
}
</style>
