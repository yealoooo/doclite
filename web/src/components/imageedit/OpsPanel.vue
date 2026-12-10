<script setup lang="ts">
// 编辑器右边的操作栏（requirements 5.12"编辑器"，M29-2 起按 Mockup doclite-image-scan.html）：从上到下
//   - 一键处理：一张卡片（操作 doc，内置的一整套处理；点一下加上、再点去掉，加上了打勾）；
//   - 一排：左转、右转、调整裁边（中间换成裁之前的整页，拖边、拖角改裁的范围，useOpsEditor 的 startRecrop）；
//   - 处理流程的按钮（服务器上显示为按钮的流程，预置的"清理背景"在第一个；取不到时只有内置的清理背景。一次加上几步，见
//     useOpsEditor 的 applyFlow；做不了的那几步按各自按钮的规则跳过，客户端太旧做不了的也跳过）；
//   - 细调（默认收起）：几何、清理、颜色三组，只列名字（三列小块，开着的是蓝的）；点一项，操作栏下面出它的说明（同说明气泡的
//     内容）和调节：没加上时"加上"（要在图上画的是"在图上画"），加上了是它那几行（改参数、删掉），滑杆就是滑杆；一次一项。
//     原来一直显示的"本次操作"列表没有了（改流程时下面是"流程的步骤"，全部列出）；
//   - 底部"全部还原""历史版本"。不显示以前做过什么。
// 原地编辑器（ImageEditor）和 /image 用同一个，状态在 useOpsEditor；按钮、行上的字等规则在 ops-panel-rules，这一页的版本
// （历史版本、恢复、保存的后果）在 useEditVersions。
//
// - 处理流程（Mockup doclite-image-flows.html）：manageFlows（/image、有菜单 image.flows）且取到了服务器的流程时，流程按钮
//   右边有"···"：把本次操作存为流程…（FlowSaveSheet；没有能存的行、正在改流程时置灰）、管理流程…（FlowManageSheet：开关显示为按钮、
//   改、删除）。"改"在这一页上进入改流程（顶上的一条在 /image 的 FlowEditBanner）：操作行就是流程的几步，校正几步排在前面、按住
//   ⋮⋮ 拖动排先后（把手能聚焦，按 ↑ ↓ 上移、下移；拖到一半被打断不改），清理和调颜色的几步按引擎的固定顺序排、不能拖；要在图上画的行标
//   "不存进流程"。改流程时流程按钮、历史版本、"管理流程…"不能点（免得和自己正在改的撞上）。
// - file：正在修的是项目里的哪一页（本机图片不给）。给了才有"历史版本"和保存后果那一句（已驳回的回去再审、锁定的件会标记）：
//   这里取它的 snapshots 和归类信息。历史版本里点一版在中间看它（imageedit_preview），"恢复为当前"调 restore 接口。
// - 有没保存的操作时进历史版本先确认放弃。
// - 历史版本：每版的几步（imageops_history）；中间正在看的那一版一步一行，指着一步在图上亮出位置
//   （imageops_compare(上一版, 这一版) 的 right marks，按版本记住），点一下放大过去；每版的"对比"发 compare（它和它的上一版），
//   编辑器里打开对比。
// - 说明气泡（OpsBubble，Mockup doclite-image-panel.html）：鼠标停在流程按钮、动作按钮、滑杆上约 0.3 秒，在操作栏左边弹出（已经弹着时
//   换一个立刻换），写做什么、可以调什么、提醒、做不了的原因；键盘聚焦时也弹。加上了的动作按钮（本次操作里有这一种的行）变蓝。
// - 做不了的按钮置灰，气泡写原因：1 位黑白的图不能去书脊阴影、去底色、锐化、文字增强；不是彩色的图不能印章增强；
//   文字增强另要文字检测模型（imageops_models 说用不了时写它给的原因）。
//   印章增强只加深服务器找到的章：本机图片做不了；项目里的页进来时问一次 imageops_seals，还没回答、
//   说不能时置灰、写原因；能点时气泡写它只加深找到的红章。文字增强照常能点。行上：印章增强没找到章标"这一页没找到章"，测不了标原因；
//   去书脊阴影没找到标"这一页没找到书脊阴影"。
// - 局部处理：文字增强、去噪、锐化和亮度、对比度的滑杆那一行下面有"整页 / 框选"，
//   选框选在图上拖框（useOpsEditor 的 startAreaFrame），框选的行写"n 处"和"改范围"；亮度、对比度那一行框选后变成"亮度对比度 · 框选"
//   一行，两个值都在这一行上改（不能都是 0）。去底色、黑白那一行写"照片框 n 个"和"改照片框"，印章增强那一行写"章框 n 个"和"改章框"
//   （n 是最近的预览的 boxes）；页上已经开着去底色、印章增强时点按钮是"已经是这样了"、没有那一行，所以工具里另有"照片框…"（1 位黑白的
//   原图做不了）、"章框…"（只对彩色的原图），进同一个框选。
// 截图脚本用的属性：data-testid=ops-panel（data-pane：ops、versions；data-busy；data-flow-edit：正在改的流程名）；ops-flow（流程按钮：
// data-name、data-preset、data-flow-id）、ops-flow-more（"···"）、flow-menu-save、flow-menu-manage、flow-edit-note、op-drag（拖动的把手）；op-btn（data-op；照片框…、章框… 是 photo_boxes、
// seal_boxes）；op-slider（data-kind）、slider-value（data-kind）；ops-list、ops-empty、op-row（data-type、data-index、data-status、
// data-area：框选的行是 true）、op-level（data-level）、op-mode（data-mode）、op-threshold-mode（data-mode）、op-threshold、op-remove、
// op-nothing（这一页没有 / 用不上）、op-caution；局部处理的 op-scope（data-scope：page、area；data-on）、op-area-count、op-area-edit、
// op-adjust-value（data-kind）、op-photos、op-photos-edit、op-seals、op-seals-edit；ops-color-note；ops-after；ops-reset、ops-versions、
// versions-back；历史版本里的见 EditVersions。
import { CheckIcon, ChevronLeftIcon, ChevronRightIcon, EllipsisIcon, GripVerticalIcon, MinusIcon, PlusIcon, XIcon } from '@lucide/vue'
import { computed, nextTick, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue'
import { toast } from 'vue-sonner'

import type { ImageFlow } from '@/api/image-flows'
import type { EditResponse, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EDIT_NOTE } from '@/lib/edit-note'
import {
  ADJUST_MAX,
  type CropMode,
  type EditTarget,
  isAreaOp,
  isAreaType,
  isLevelOp,
  type Level,
  LEVEL_LABEL,
  LEVELS,
  type ModelsStatus,
  type Op,
  OP_CAUTION,
  opLabel,
  type SealsStatus,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
} from '@/lib/image-edit'
import { fetchSealsStatus, modelsStatus } from '@/lib/image-edit-bridge'
import { flowSteps, flowTip, isGeoOp, stepRows } from '@/lib/image-flow'
import { useImageFlowsStore } from '@/stores/image-flows'

import EditVersions from './EditVersions.vue'
import FlowManageSheet from './FlowManageSheet.vue'
import FlowSaveSheet from './FlowSaveSheet.vue'
import OpsBubble from './OpsBubble.vue'
import {
  ACTION_GROUPS as GROUPS,
  type Action,
  actionBubble,
  actionOffReason,
  actionOn,
  DOC_ACTION,
  docKeep,
  ADJUST_KINDS,
  type Bubble,
  clampThreshold,
  clientOldSteps,
  colorNote as colorNoteOf,
  dropIndex,
  dropLine as dropLineOf,
  FINE_GROUPS,
  type FineItem,
  fineKey,
  fineLabel,
  fineOn,
  fineRow,
  flowBubble,
  flowStepsOf,
  flowWide as isFlowWide,
  listRowsOf,
  MODES,
  moveKey,
  photoText as photoTextOf,
  rowLabel,
  rowNote as rowNoteOf,
  rowValue,
  sealText as sealTextOf,
  sliderBubble,
  SLIDERS,
  sliderText as sliderTextOf,
} from './ops-panel-rules'
import type { OpRow, SliderKind } from './ops-rules'
import { useEditVersions } from './useEditVersions'
import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{
  ed: OpsEditor
  /** 正在修的项目里的页；本机图片为 null。 */
  file?: EditTarget | null
  /** 正在保存：都不能点。 */
  disabled?: boolean
  /** 能存、管理、改处理流程（/image，有菜单 image.flows）。 */
  manageFlows?: boolean
}>()
const emit = defineEmits<{
  /** 恢复了旧版本（出了新版本）。 */
  restored: [event: { fileId: string; result: EditResponse }]
  /** 对比两版（编辑器里打开对比）。 */
  compare: [left: SnapshotItem, right: SnapshotItem, snapshots: SnapshotItem[]]
}>()

const ed = props.ed

const off = computed(() => !ed.ready.value || ed.busy.value || !!ed.frame.value || !!props.disabled)

// ---------- 动作按钮 ----------

/** 修图用的模型能不能用（文字增强要它）：进来时问一次，还没回来时为 null。 */
const models = shallowRef<ModelsStatus | null>(null)
void modelsStatus().then((m) => (models.value = m))

/** 印章增强找章要服务器：进来时问一次能不能找（壳现问服务器），还没回来时为 null。 */
const seals = shallowRef<SealsStatus | null>(null)
void fetchSealsStatus().then((s) => (seals.value = s))

const actionCtx = computed(() => ({
  bw: ed.bwOriginal.value,
  nonColor: ed.nonColorOriginal.value,
  colorMode: ed.original.value?.preview.color_mode ?? null,
  models: models.value,
  seals: seals.value,
  // 正在修的是本机图片（不连服务器找印章）。
  local: !!ed.source.value && 'localId' in ed.source.value,
}))

/** 这个按钮为什么做不了（null：能做）。 */
function offReason(a: Action): string | null {
  return actionOffReason(a, actionCtx.value)
}

function isOn(a: Action): boolean {
  return actionOn(a, ed.rows.value)
}

// ---------- 说明气泡 ----------

type HoverTarget = { kind: 'action'; a: Action } | { kind: 'flow'; f: ImageFlow } | { kind: 'slider'; k: SliderKind }

const BUBBLE_DELAY = 300
const panelEl = ref<HTMLElement>()
/** 指着的按钮（还在等 BUBBLE_DELAY 时也有）；bubbleShown：气泡弹出来了。 */
const hover = shallowRef<{ target: HoverTarget; el: HTMLElement } | null>(null)
const bubbleShown = ref(false)
let showTimer: ReturnType<typeof setTimeout> | undefined
let hideTimer: ReturnType<typeof setTimeout> | undefined

/** 鼠标进来：等一会儿弹出；已经弹着时立刻换成这一个。focus：键盘聚焦，立刻弹。 */
function enter(target: HoverTarget, e: Event, focus = false) {
  clearTimeout(showTimer)
  clearTimeout(hideTimer)
  hover.value = { target, el: e.currentTarget as HTMLElement }
  if (bubbleShown.value || focus) bubbleShown.value = true
  else showTimer = setTimeout(() => (bubbleShown.value = true), BUBBLE_DELAY)
}

/** 鼠标出去：稍等一下再收（从一个按钮移到旁边的按钮时不闪）。 */
function leave() {
  clearTimeout(showTimer)
  clearTimeout(hideTimer)
  hideTimer = setTimeout(hideBubble, 80)
}

function hideBubble() {
  clearTimeout(showTimer)
  bubbleShown.value = false
  hover.value = null
}

onBeforeUnmount(() => {
  clearTimeout(showTimer)
  clearTimeout(hideTimer)
})

const bubble = computed<Bubble | null>(() => {
  const t = hover.value?.target
  if (!t) return null
  if (t.kind === 'flow') return flowBubble(t.f.flow_name, flowTip(t.f.steps), editing.value)
  if (t.kind === 'slider') return sliderBubble(t.k)
  return actionBubble(t.a, offReason(t.a), isOn(t.a))
})

const colorNote = computed(() => colorNoteOf(ed.bwOriginal.value, ed.nonColorOriginal.value))

function run(a: Action) {
  if (a.frame) ed.startFrame(a.frame)
  else if (a.op) void ed.act({ ...a.op })
}

// ---------- 一键处理、细调（M29-2，Mockup doclite-image-scan.html） ----------

/** 上面一排的左转、右转。 */
const ROTATES = GROUPS[0]!.actions.filter((a) => a.op?.type === 'rotate')

/** 一键处理那一行（加上了时）。卡片点一下加上、再点去掉。 */
const docRow = computed(() => ed.rows.value.find((r) => r.op.type === 'doc') ?? null)
function toggleDoc() {
  if (docRow.value) ed.removeRow(docRow.value.key)
  else void ed.act({ type: 'doc', flatten: 100 - keep.value })
}
/**
 * "背景保留"滑杆（M29-3；M30-4 起点一键处理之前就能设）：一直显示在卡片下面，点一键处理时按它；记住上次设的（换页、下次打开照旧，
 * 存在本机 localStorage）。已经加上了一键处理时，拖的时候只改显示，松手才改这一行（一步撤销）；那一行的值跟着显示。
 */
const KEEP_KEY = 'doclite.image.docKeep'
const keep = ref(savedKeep())
function savedKeep(): number {
  const raw = localStorage.getItem(KEEP_KEY)
  const v = Number(raw)
  return raw !== null && Number.isInteger(v) && v >= 0 && v <= 100 ? v : docKeep(undefined)
}
watch(docRow, (r) => {
  if (r) keep.value = docKeep(r.op)
})
function commitKeep() {
  localStorage.setItem(KEEP_KEY, String(keep.value))
  const r = docRow.value
  if (r && docKeep(r.op) !== keep.value) ed.updateRow(r.key, { type: 'doc', flatten: 100 - keep.value }, true)
}

/** 细调展开着（默认收起；改流程时展开）。 */
const fineOpen = ref(false)
/** 细调里选中的一项：在操作栏下面出它的说明和调节。 */
const picked = shallowRef<FineItem | null>(null)
function pick(it: FineItem) {
  picked.value = picked.value && fineKey(picked.value) === fineKey(it) ? null : it
}
const fineCount = computed(() => FINE_GROUPS.flatMap((g) => g.items).filter((it) => fineOn(it, ed.rows.value)).length)

const pickedBubble = computed<Bubble | null>(() => {
  const it = picked.value
  if (!it) return null
  return it.kind === 'slider' ? sliderBubble(it.k) : actionBubble(it.a, offReason(it.a), false)
})

// ---------- 处理流程 ----------

const flows = useImageFlowsStore()
// 打开编辑器、进 /image 时取一次（取不到时只有内置的清理背景）。
void flows.load()

function flowWide(k: number): boolean {
  return isFlowWide(k, flows.buttons.length)
}

const editing = computed(() => !!ed.flowEdit.value)

function runFlow(f: ImageFlow) {
  void ed.applyFlow(f.flow_name, flowStepsOf(f.steps, offReason))
}

/** "···"：/image、有权限、取到了服务器的流程（旧服务器只有内置的清理背景，不能存、管理）。 */
const canManage = computed(() => !!props.manageFlows && flows.ready)
const canSaveFlow = computed(() => ed.ready.value && !editing.value && flowSteps(ed.ops.value).steps.length > 0)
const flowSaveOpen = ref(false)
const flowManageOpen = ref(false)

/** "改"：在这一页上进入改流程。客户端做不了其中某一步时不进（预览不了）。 */
function editFlow(f: ImageFlow) {
  const bad = clientOldSteps(f.steps)
  if (bad.length) {
    toast.error(`这个版本的客户端做不了流程里的${bad.map((op) => opLabel(op)).join('、')}，请升级客户端后再改`, EDIT_NOTE)
    return
  }
  if (!canEditFlow.value) {
    toast.info(editing.value ? '正在改另一个流程，先保存或取消' : '先选一页、等它算完，再在它上面改流程', EDIT_NOTE)
    return
  }
  pane.value = 'ops'
  if (!ed.startFlowEdit({ id: f.id, flow_name: f.flow_name, updated_at: f.updated_at }, f.steps.flatMap((op) => stepRows(op)))) {
    toast.info('这一页正在算或正在框选，等一下再改', EDIT_NOTE)
    return
  }
  flowManageOpen.value = false
}

/** 现在能进改流程：有一页打开着、没在算、没在框选、没在保存，也没在改别的流程（改流程时"管理流程…"本身不能点）。 */
const canEditFlow = computed(() => ed.ready.value && !ed.busy.value && !ed.frame.value && !props.disabled && !editing.value)

// ---------- 改流程时的行：校正几步在前（能拖），清理和调颜色按固定顺序 ----------

/** 要显示的行和它在 ed.rows 里的下标（预览的结果按下标对应）：改流程时是全部（流程的步骤），平时是细调里选中的那一项的。 */
const listRows = computed(() => {
  const all = listRowsOf(ed.rows.value, editing.value)
  if (editing.value) return all
  const it = picked.value
  return it ? all.filter(({ r }) => fineRow(it, r)) : []
})
watch(editing, (on) => {
  if (on) fineOpen.value = true
})

const drag = reactive({ key: null as number | null, before: -1 })
const listEl = ref<HTMLElement | null>(null)

/** 校正几行的先后（显示的先后，就是 ed.rows 里的先后）。 */
const geoKeys = computed(() => listRows.value.filter((x) => isGeoOp(x.r.op)).map((x) => x.r.key))
function dragStart(e: PointerEvent, key: number) {
  if (off.value || e.button !== 0) return
  e.preventDefault()
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  drag.key = key
  drag.before = geoKeys.value.indexOf(key)
}
/** 拖到一半被打断（pointercancel、丢了指针捕获）：不改。 */
function dragAbort() {
  drag.key = null
  drag.before = -1
}
function dragMove(e: PointerEvent) {
  if (drag.key === null || !listEl.value) return
  const els = [...listEl.value.querySelectorAll<HTMLElement>('[data-geo]')]
  let before = els.length
  for (let k = 0; k < els.length; k++) {
    const b = els[k]!.getBoundingClientRect()
    if (e.clientY < b.top + b.height / 2) {
      before = k
      break
    }
  }
  drag.before = before
}
function dragEnd() {
  const key = drag.key
  const before = drag.before
  drag.key = null
  drag.before = -1
  if (key === null) return
  const from = geoKeys.value.indexOf(key)
  if (from < 0) return
  moveGeo(key, dropIndex(from, before))
}
/** 把校正的一行挪到第 to 个（校正几行里）。 */
function moveGeo(key: number, to: number) {
  const keys = moveKey(geoKeys.value, key, to)
  if (keys) ed.reorderRows(keys)
}
/** 键盘：把手上按 ↑ ↓ 上移、下移一格（焦点留在这个把手上）。 */
async function dragKey(e: KeyboardEvent, key: number) {
  const dir = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
  if (!dir || off.value) return
  e.preventDefault()
  moveGeo(key, geoKeys.value.indexOf(key) + dir)
  await nextTick()
  listEl.value?.querySelector<HTMLElement>(`[data-testid=op-drag][data-key="${key}"]`)?.focus()
}
function dropLine(key: number): 'top' | 'bottom' | null {
  return dropLineOf(geoKeys.value, key, drag.key, drag.before)
}

/** 滑杆两头的 − / +：每点一下走一格（角度 0.1°，亮度、对比度 1），连着点算一步（鼠标移出这一行后再点是新的一步）。 */
function nudge(kind: SliderKind, dir: -1 | 1) {
  ed.setSlider(kind, ed.sliderValue(kind) + dir * SLIDERS[kind].step)
}
const NUDGE_CLASS =
  'flex size-5 shrink-0 items-center justify-center rounded-[6px] bg-fill text-muted-foreground hover:bg-fill-strong hover:text-foreground active:bg-black/15 disabled:pointer-events-none disabled:opacity-40'
function sliderText(kind: SliderKind): string {
  return sliderTextOf(kind, ed.sliderValue(kind))
}

// ---------- 本次操作 ----------

function rowNote(r: OpRow, index: number): string {
  return rowNoteOf(r.op, ed.rowStatus(index), ed.rowReason(index), editing.value)
}

// ---------- 局部处理 ----------

/** 这一行下面有"整页 / 框选"或框选的范围：文字增强、去噪、锐化，亮度、对比度（滑杆的那一行，或框选的亮度对比度）。 */
function areaLine(r: OpRow): boolean {
  return isAreaType(r.op.type)
}
/** 框选的亮度对比度那一行（两个值都在行上改，没有"整页"）。 */
function areaAdjust(r: OpRow): boolean {
  return isAreaOp(r.op) && r.op.type === 'adjust'
}
function areaCount(r: OpRow): number {
  return isAreaOp(r.op) ? r.op.boxes.length : 0
}
/** 整页 ↔ 框选：切到框选在图上拖框（"好了"后这一行才带上框），切回整页去掉框。 */
function setScope(r: OpRow, area: boolean) {
  if (area) {
    if (!isAreaOp(r.op)) void ed.startAreaFrame(r.key)
    return
  }
  const op = r.op
  if (isAreaOp(op) && isLevelOp(op)) ed.updateRow(r.key, { type: op.type, level: op.level } as Op)
}
function adjustValue(r: OpRow, kind: 'brightness' | 'contrast'): number {
  return r.op.type === 'adjust' ? r.op[kind] : 0
}
function setAdjust(r: OpRow, kind: 'brightness' | 'contrast', el: HTMLInputElement) {
  ed.setAreaAdjust(r.key, kind, Number(el.value))
  // 改不了（两个都是 0）、夹到范围里的：框里写回这一行现在的值。
  const now = ed.rows.value.find((x) => x.key === r.key)
  el.value = String(now ? adjustValue(now, kind) : 0)
}

/** 去底色、黑白那一行写照片框（1 位黑白的原图没有照片框）。 */
function photoLine(r: OpRow): boolean {
  return (r.op.type === 'whiten' || r.op.type === 'binarize') && !ed.bwOriginal.value
}
/** 照片框、章框的个数（最近的预览；客户端没给 boxes 时为 null）。 */
function photoText(r: OpRow): string {
  return photoTextOf(r.op.type, ed.shown.value?.boxes?.photos.length ?? null)
}
function sealText(): string {
  return sealTextOf(ed.shown.value?.boxes?.seals.length ?? null)
}
function setLevel(r: OpRow, level: Level) {
  if (isLevelOp(r.op)) ed.updateRow(r.key, { ...r.op, level })
}
function setMode(r: OpRow, mode: CropMode) {
  if (r.op.type === 'crop' || r.op.type === 'crop_auto') ed.updateRow(r.key, { ...r.op, mode })
}
/** 黑白：自动 ↔ 手动（手动从这次预览的阈值起：自动时是整页一个阈值的等价值，实际按局部定）。 */
function setThresholdMode(r: OpRow, index: number, manual: boolean) {
  if (r.op.type !== 'binarize' || r.op.threshold > 0 === manual) return
  const used = ed.shown.value?.results[index]?.value
  ed.updateRow(r.key, { type: 'binarize', threshold: manual ? clampThreshold(used ?? 128) : 0 })
}
function setThreshold(r: OpRow, raw: string) {
  const v = Math.round(Number(raw))
  if (r.op.type !== 'binarize' || !Number.isFinite(v)) return
  ed.updateRow(r.key, { type: 'binarize', threshold: clampThreshold(v) }, true)
}

// ---------- 确认框 ----------

const ask = reactive({ open: false, title: '', description: '', confirmText: '确定', loading: false, action: null as null | (() => void | Promise<void>) })

function confirm(title: string, description: string, confirmText: string, action: () => void | Promise<void>) {
  Object.assign(ask, { open: true, title, description, confirmText, loading: false, action })
}
async function onConfirm() {
  const a = ask.action
  if (!a) return
  ask.loading = true
  try {
    await a()
  } finally {
    ask.loading = false
    ask.open = false
    ask.action = null
  }
}

// ---------- 这一页的版本（历史版本、保存的后果） ----------

const {
  snapshots,
  pane,
  viewing,
  history,
  restoring,
  expanded,
  activeStep,
  afterText,
  openVersions,
  closeVersions,
  viewVersion,
  askRestore,
  onHoverStep,
  onFocusStep,
  compare: onCompare,
} = useEditVersions({
  ed,
  file: () => props.file,
  confirm,
  onRestored: (e) => emit('restored', e),
  onCompare: (left, right, list) => emit('compare', left, right, list),
})
</script>

<template>
  <aside
    ref="panelEl"
    class="ui-inspector overflow-hidden! text-[13px]"
    data-testid="ops-panel"
    :data-pane="pane"
    :data-busy="ed.busy.value ? 'true' : undefined"
    :data-flow-edit="ed.flowEdit.value?.flow_name"
    :data-ops="ed.rows.value.map((r, i) => `${r.op.type}:${ed.rowStatus(i) ?? ''}`).join()"
  >
    <template v-if="pane === 'ops'">
      <div class="min-h-0 flex-1 overflow-y-auto px-4 py-3.5" @scroll="hideBubble()">
        <h4 class="mt-0!">一键处理</h4>
        <button
          type="button"
          class="block w-full rounded-[10px] px-2.5 py-2 text-left shadow-[inset_0_0_0_1px_var(--border)] enabled:hover:bg-fill disabled:opacity-40"
          :class="{ 'bg-primary/5 shadow-[inset_0_0_0_1.5px_var(--primary)]!': docRow }"
          :disabled="off || editing"
          data-testid="ops-doc"
          :data-on="docRow ? 'true' : undefined"
          @click="toggleDoc()"
        >
          <span class="flex items-center gap-1.5 font-semibold">{{ DOC_ACTION.label }}<CheckIcon v-if="docRow" class="ml-auto size-4 text-primary" /></span>
          <span class="mt-0.5 block text-xs leading-snug text-muted-foreground">{{ DOC_ACTION.what }}</span>
        </button>
        <div
          class="mt-1.5 flex items-center gap-2 px-0.5 text-xs"
          title="点一键处理之前先设好也行：越往左，阴影、深浅不匀、复印的底灰越往这页纸的颜色拉平（不刷白）；100% 是原样。记住上次设的"
          data-testid="ops-doc-keep"
        >
          <span class="shrink-0 text-muted-foreground">背景保留</span>
          <input
            v-model.number="keep"
            type="range"
            min="0"
            max="100"
            step="5"
            aria-label="背景保留"
            class="h-[3px] min-w-0 flex-1 accent-primary"
            :disabled="off || editing"
            data-testid="ops-doc-keep-slider"
            @change="commitKeep()"
          />
          <span class="w-9 text-right text-muted-foreground tabular-nums" data-testid="ops-doc-keep-value">{{ keep }}%</span>
        </div>
        <div class="mt-[5px] grid grid-cols-3 gap-[5px]">
          <button
            v-for="a in ROTATES"
            :key="a.key"
            type="button"
            class="h-[27px] rounded-[7px] bg-fill enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:opacity-40"
            :disabled="off"
            data-testid="op-btn"
            :data-op="a.key"
            @click="run(a)"
          >{{ a.label }}</button>
          <button
            type="button"
            class="h-[27px] rounded-[7px] bg-fill enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:opacity-40"
            :disabled="off"
            title="中间显示裁之前的整页，拖边、拖角改裁的范围"
            data-testid="ops-recrop"
            @click="ed.startRecrop()"
          >调整裁边</button>
        </div>
        <h4>处理流程</h4>
        <div class="flex gap-[5px]">
          <div class="grid min-w-0 flex-1 grid-cols-2 gap-[5px]">
            <span
              v-for="(f, k) in flows.buttons"
              :key="f.id"
              class="flex min-w-0"
              :class="{ 'col-span-2': flowWide(k) }"
              @pointerenter="enter({ kind: 'flow', f }, $event)"
              @pointerleave="leave()"
              @focusin="enter({ kind: 'flow', f }, $event, true)"
              @focusout="leave()"
            >
              <button
                type="button"
                class="h-[27px] w-full min-w-0 truncate rounded-[7px] bg-fill px-1.5 font-medium text-primary enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:pointer-events-none disabled:opacity-40"
                :disabled="off || editing"
                data-testid="ops-flow"
                :data-name="f.flow_name"
                :data-preset="f.is_preset ? 'true' : undefined"
                :data-flow-id="f.id"
                @click="runFlow(f)"
              >{{ f.flow_name }}</button>
            </span>
          </div>
          <DropdownMenu v-if="canManage">
            <DropdownMenuTrigger as-child>
              <button
                type="button"
                class="flex h-[27px] w-[30px] shrink-0 items-center justify-center rounded-[7px] bg-fill text-muted-foreground enabled:hover:bg-fill-strong enabled:hover:text-foreground disabled:opacity-40"
                :disabled="!!props.disabled"
                title="处理流程"
                aria-label="处理流程"
                data-testid="ops-flow-more"
              ><EllipsisIcon class="size-4" /></button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" class="min-w-52">
              <DropdownMenuItem :disabled="!canSaveFlow" data-testid="flow-menu-save" @select="flowSaveOpen = true">把本次操作存为流程…</DropdownMenuItem>
              <DropdownMenuItem :disabled="editing" data-testid="flow-menu-manage" @select="flowManageOpen = true">管理流程…</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
        <button
          type="button"
          class="mt-3.5 flex h-7 w-full items-center gap-1.5 border-t pt-2 text-left"
          data-testid="ops-fine"
          :data-open="fineOpen ? 'true' : undefined"
          @click="fineOpen = !fineOpen"
        >
          <span class="font-semibold">细调</span>
          <span class="text-xs text-faint">{{ fineCount ? `${fineCount} 项` : '一项项基础处理' }}</span>
          <span class="flex-1" />
          <ChevronRightIcon class="size-4 text-faint transition-transform" :class="{ 'rotate-90': fineOpen }" />
        </button>
        <template v-if="fineOpen">
          <template v-for="g in FINE_GROUPS" :key="g.title">
            <h4>{{ g.title }}</h4>
            <div class="grid grid-cols-3 gap-1">
              <button
                v-for="it in g.items"
                :key="fineKey(it)"
                type="button"
                class="h-[26px] min-w-0 truncate rounded-[7px] px-1 text-xs"
                :class="[
                  fineOn(it, ed.rows.value) ? 'bg-primary/10 font-medium text-primary hover:bg-primary/15' : 'bg-fill hover:bg-fill-strong',
                  { 'shadow-[inset_0_0_0_1.5px_var(--primary)]': picked && fineKey(picked) === fineKey(it), 'text-faint': it.kind === 'action' && !!offReason(it.a) },
                ]"
                data-testid="op-chip"
                :data-op="fineKey(it)"
                :data-on="fineOn(it, ed.rows.value) ? 'true' : undefined"
                :data-selected="picked && fineKey(picked) === fineKey(it) ? 'true' : undefined"
                @click="pick(it)"
              >{{ fineLabel(it) }}</button>
            </div>
          </template>
        <p v-if="colorNote" class="mt-1 text-xs text-faint" data-testid="ops-color-note">{{ colorNote }}</p>

          <p v-if="!picked && !editing" class="mt-2.5 rounded-lg border border-dashed px-2 py-1.5 text-center text-xs text-faint">点一项，在下面调</p>
        </template>
      </div>
      <div
        v-if="editing || (fineOpen && picked)"
        class="max-h-[55%] shrink-0 overflow-y-auto border-t px-4 py-2.5"
        data-testid="ops-tool"
        :data-op="!editing && picked ? fineKey(picked) : undefined"
      >
        <template v-if="!editing && picked && pickedBubble">
          <div class="flex items-center gap-2">
            <span class="text-[13px] font-semibold">{{ pickedBubble.title }}</span>
            <span v-if="pickedBubble.tag" class="rounded bg-fill px-1.5 text-[10.5px] text-muted-foreground">{{ pickedBubble.tag }}</span>
            <span class="flex-1" />
            <button type="button" class="-mr-1 rounded p-1 text-faint hover:text-foreground" aria-label="收起" data-testid="ops-tool-close" @click="picked = null"><XIcon class="size-3.5" /></button>
          </div>
          <p class="mt-0.5 text-xs text-muted-foreground">{{ pickedBubble.what }}</p>
          <p v-if="pickedBubble.more" class="mt-0.5 text-xs whitespace-pre-line text-faint">{{ pickedBubble.more }}</p>
          <p v-if="pickedBubble.caution" class="mt-0.5 text-xs text-warn">{{ pickedBubble.caution }}</p>
          <p v-if="pickedBubble.off" class="mt-0.5 text-xs text-destructive" data-testid="ops-tool-off">{{ pickedBubble.off }}</p>
          <template v-if="picked.kind === 'slider'">
              <div
                v-for="k in [picked.k]"
                :key="k"
                class="flex min-h-[30px] items-center gap-1.5"
                @pointerleave="ed.endSlider()"
              >
                <span class="w-12 shrink-0">{{ SLIDERS[k].label }}</span>
                <button
                  type="button"
                  :class="NUDGE_CLASS"
                  :disabled="off || ed.sliderValue(k) <= -SLIDERS[k].max"
                  :aria-label="`${SLIDERS[k].label}减小`"
                  data-testid="slider-minus"
                  :data-kind="k"
                  @click="nudge(k, -1)"
                ><MinusIcon class="size-3" /></button>
                <input
                  type="range"
                  :aria-label="SLIDERS[k].label"
                  class="h-[3px] min-w-0 flex-1 accent-primary"
                  :min="-SLIDERS[k].max"
                  :max="SLIDERS[k].max"
                  :step="SLIDERS[k].step"
                  :value="ed.sliderValue(k)"
                  :disabled="off"
                  data-testid="op-slider"
                  :data-kind="k"
                  @input="ed.setSlider(k, Number(($event.target as HTMLInputElement).value))"
                  @change="ed.endSlider()"
                />
                <button
                  type="button"
                  :class="NUDGE_CLASS"
                  :disabled="off || ed.sliderValue(k) >= SLIDERS[k].max"
                  :aria-label="`${SLIDERS[k].label}增大`"
                  data-testid="slider-plus"
                  :data-kind="k"
                  @click="nudge(k, 1)"
                ><PlusIcon class="size-3" /></button>
                <span class="w-10 text-right text-xs text-muted-foreground tabular-nums" data-testid="slider-value" :data-kind="k">{{ sliderText(k) }}</span>
              </div>
          </template>
          <button
            v-else-if="!listRows.length || picked.a.frame"
            type="button"
            class="mt-2 h-[27px] w-full rounded-[7px] bg-primary/10 font-medium text-primary enabled:hover:bg-primary/15 disabled:opacity-40"
            :disabled="off || !!offReason(picked.a)"
            data-testid="op-btn"
            :data-op="picked.a.key"
            @click="run(picked.a)"
          >{{ picked.a.frame ? '在图上画' : '加上' }}</button>
        </template>
        <h4 v-if="editing" class="mt-0!">流程的步骤</h4>
        <p v-if="editing" class="-mt-0.5 mb-1 text-xs text-faint" data-testid="flow-edit-note">校正几步按住 ⋮⋮ 拖动（或按 ↑ ↓）排先后；清理和调颜色按固定顺序做</p>
        <div v-if="editing && !listRows.length" class="py-1.5 text-faint" data-testid="ops-empty">还没有操作</div>
        <div v-if="listRows.length" ref="listEl" class="mt-1" data-testid="ops-list">
          <div
            v-for="{ r, i } in listRows"
            :key="r.key"
            class="border-b last:border-b-0"
            :class="{
              'opacity-50': drag.key === r.key,
              'shadow-[inset_0_2px_0_var(--primary)]': dropLine(r.key) === 'top',
              'shadow-[inset_0_-2px_0_var(--primary)]': dropLine(r.key) === 'bottom',
            }"
            data-testid="op-row"
            :data-type="r.op.type"
            :data-index="i"
            :data-status="ed.rowStatus(i) ?? undefined"
            :data-area="isAreaOp(r.op) ? 'true' : undefined"
            :data-geo="editing && isGeoOp(r.op) ? 'true' : undefined"
          >
            <div class="flex min-h-[30px] items-center gap-2">
              <button
                v-if="editing && isGeoOp(r.op)"
                type="button"
                class="-ml-1.5 flex shrink-0 cursor-grab touch-none items-center rounded text-faint hover:text-foreground active:cursor-grabbing disabled:opacity-40"
                :disabled="off"
                title="拖动排先后（或按 ↑ ↓）"
                aria-label="排先后：按 ↑ ↓ 上移、下移"
                data-testid="op-drag"
                :data-key="r.key"
                @pointerdown="dragStart($event, r.key)"
                @pointermove="dragMove"
                @pointerup="dragEnd"
                @pointercancel="dragAbort"
                @lostpointercapture="dragAbort"
                @keydown="dragKey($event, r.key)"
              ><GripVerticalIcon class="size-3.5" /></button>
              <span class="shrink-0">{{ rowLabel(r) }}</span>
              <span v-if="rowValue(r)" class="text-muted-foreground tabular-nums" data-testid="op-value">{{ rowValue(r) }}</span>
              <span class="flex-1" />
              <span v-if="isLevelOp(r.op)" class="ui-seg sm">
                <button
                  v-for="l in LEVELS"
                  :key="l"
                  type="button"
                  :class="{ on: r.op.level === l }"
                  :disabled="off"
                  data-testid="op-level"
                  :data-level="l"
                  @click="setLevel(r, l)"
                >{{ LEVEL_LABEL[l] }}</button>
              </span>
              <span v-else-if="r.op.type === 'crop' || r.op.type === 'crop_auto'" class="ui-seg sm">
                <button
                  v-for="m in MODES"
                  :key="m.key"
                  type="button"
                  :class="{ on: r.op.mode === m.key }"
                  :disabled="off"
                  data-testid="op-mode"
                  :data-mode="m.key"
                  @click="setMode(r, m.key)"
                >{{ m.label }}</button>
              </span>
              <template v-else-if="r.op.type === 'binarize'">
                <input
                  v-if="r.op.threshold > 0"
                  type="number"
                  class="h-6 w-12 rounded-md bg-fill px-1.5 text-right text-xs tabular-nums outline-none"
                  :min="THRESHOLD_MIN"
                  :max="THRESHOLD_MAX"
                  :value="r.op.threshold"
                  :disabled="off"
                  data-testid="op-threshold"
                  @change="setThreshold(r, ($event.target as HTMLInputElement).value)"
                />
                <span class="ui-seg sm">
                  <button type="button" :class="{ on: r.op.threshold === 0 }" :disabled="off" data-testid="op-threshold-mode" data-mode="auto" @click="setThresholdMode(r, i, false)">自动</button>
                  <button type="button" :class="{ on: r.op.threshold > 0 }" :disabled="off" data-testid="op-threshold-mode" data-mode="manual" @click="setThresholdMode(r, i, true)">手动</button>
                </span>
              </template>
              <button
                type="button"
                class="-mr-1 shrink-0 rounded p-1 text-faint hover:text-foreground disabled:opacity-40"
                :disabled="off"
                title="删掉这一步"
                aria-label="删掉这一步"
                data-testid="op-remove"
                @click="ed.removeRow(r.key)"
              ><XIcon class="size-3.5" /></button>
            </div>
            <div v-if="areaAdjust(r)" class="flex min-h-[28px] items-center gap-1.5 text-xs text-muted-foreground">
              <template v-for="k in ADJUST_KINDS" :key="k">
                <span :class="k === 'contrast' ? 'ml-2' : ''">{{ SLIDERS[k].label }}</span>
                <input
                  type="number"
                  class="h-6 w-14 rounded-md bg-fill px-1.5 text-right text-foreground tabular-nums outline-none"
                  :min="-ADJUST_MAX"
                  :max="ADJUST_MAX"
                  :value="adjustValue(r, k)"
                  :disabled="off"
                  :aria-label="`框里的${SLIDERS[k].label}`"
                  data-testid="op-adjust-value"
                  :data-kind="k"
                  @change="setAdjust(r, k, $event.target as HTMLInputElement)"
                />
              </template>
            </div>
            <div v-if="areaLine(r)" class="flex min-h-[28px] items-center gap-2 pb-1 text-xs">
              <span v-if="!areaAdjust(r)" class="ui-seg sm">
                <button
                  type="button"
                  :data-on="!isAreaOp(r.op) ? 'true' : undefined"
                  :disabled="off"
                  data-testid="op-scope"
                  data-scope="page"
                  @click="setScope(r, false)"
                >整页</button>
                <button
                  type="button"
                  :data-on="isAreaOp(r.op) ? 'true' : undefined"
                  :disabled="off"
                  data-testid="op-scope"
                  data-scope="area"
                  @click="setScope(r, true)"
                >框选</button>
              </span>
              <span v-if="isAreaOp(r.op)" class="text-muted-foreground tabular-nums" data-testid="op-area-count">{{ areaCount(r) }} 处</span>
              <span class="flex-1" />
              <button
                v-if="isAreaOp(r.op)"
                type="button"
                class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
                :disabled="off"
                data-testid="op-area-edit"
                @click="ed.startAreaFrame(r.key)"
              >改范围</button>
            </div>
            <div v-else-if="photoLine(r)" class="flex min-h-[26px] items-center gap-2 pb-1 text-xs">
              <span class="text-muted-foreground" data-testid="op-photos">{{ photoText(r) }}</span>
              <span class="flex-1" />
              <button
                type="button"
                class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
                :disabled="off"
                data-testid="op-photos-edit"
                @click="ed.startFrame('photos')"
              >改照片框</button>
            </div>
            <div v-else-if="r.op.type === 'seal'" class="flex min-h-[26px] items-center gap-2 pb-1 text-xs">
              <span class="text-muted-foreground" data-testid="op-seals">{{ sealText() }}</span>
              <span class="flex-1" />
              <button
                type="button"
                class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
                :disabled="off"
                data-testid="op-seals-edit"
                @click="ed.startFrame('seals')"
              >改章框</button>
            </div>
            <p v-if="rowNote(r, i) || OP_CAUTION[r.op.type]" class="-mt-0.5 flex gap-2 pb-1.5 text-xs">
              <span v-if="rowNote(r, i)" class="text-faint" data-testid="op-nothing">{{ rowNote(r, i) }}</span>
              <span v-if="OP_CAUTION[r.op.type]" class="text-warn" data-testid="op-caution">{{ OP_CAUTION[r.op.type] }}</span>
            </p>
          </div>
        </div>
      </div>
      <p v-if="afterText.length" class="border-t px-4 py-2 text-xs text-muted-foreground" data-testid="ops-after">
        <template v-for="(t, i) in afterText" :key="i"><br v-if="i" />{{ t }}</template>
      </p>
      <div class="flex shrink-0 items-center border-t px-4 py-2.5">
        <button type="button" class="font-medium text-primary hover:opacity-70 disabled:opacity-40" :disabled="off || !ed.dirty.value" data-testid="ops-reset" @click="ed.resetAll()">全部还原</button>
        <span class="flex-1" />
        <button
          v-if="props.file"
          type="button"
          class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
          :disabled="off || !snapshots || editing"
          data-testid="ops-versions"
          @click="openVersions()"
        >历史版本</button>
      </div>
    </template>

    <template v-else>
      <div class="flex shrink-0 items-center gap-1 px-2 pt-2.5">
        <button type="button" class="inline-flex h-7 items-center gap-0.5 rounded-md pr-2 pl-1 text-primary hover:bg-fill" data-testid="versions-back" @click="closeVersions()">
          <ChevronLeftIcon class="size-4" />操作
        </button>
      </div>
      <div class="min-h-0 flex-1 overflow-y-auto px-4 pb-3.5">
        <h4 class="mt-1!">历史版本</h4>
        <EditVersions
          v-if="snapshots"
          :snapshots="snapshots"
          :viewing="viewing"
          :restoring="restoring"
          :history="history"
          :expanded="expanded"
          :active-step="activeStep"
          @view="viewVersion"
          @restore="askRestore"
          @hover-step="onHoverStep"
          @focus-step="onFocusStep"
          @compare="onCompare"
        />
      </div>
    </template>

    <template v-if="canManage">
      <FlowSaveSheet v-model:open="flowSaveOpen" :ops="ed.ops.value" />
      <FlowManageSheet v-model:open="flowManageOpen" :can-edit="canEditFlow" @edit="editFlow" />
    </template>

    <OpsBubble v-if="bubbleShown && bubble && hover && pane === 'ops'" :bubble="bubble" :anchor="hover.el" :panel="panelEl ?? null" />

    <ConfirmDialog
      v-model:open="ask.open"
      :title="ask.title"
      :description="ask.description || undefined"
      :confirm-text="ask.confirmText"
      :loading="ask.loading"
      @confirm="onConfirm"
    />
  </aside>
</template>
