<script setup lang="ts">
// 编辑器右边的操作栏（requirements 5.12"编辑器"，Mockup doclite-image-review-redesign.html）：最上面是处理流程的按钮（M20-1，
// 服务器上显示为按钮的流程，预置的"清理背景"（M23-2）在第一个；取不到时只有内置的清理背景。一次加上几步，见 useOpsEditor 的
// applyFlow；做不了的那几步按各自按钮的规则跳过，客户端太旧做不了的也跳过）、三组动作按钮（校正、清理、颜色）、
// 三个滑杆（角度、亮度、对比度，两头有 − / + 微调）、"本次操作"（每行可以改参数、删掉）、底部"全部还原""历史版本"。没有开关，不显示以前做过什么。
// 原地编辑器（ImageEditor）和 /image 用同一个，状态在 useOpsEditor。
//
// - 处理流程（M20-1，Mockup doclite-image-flows.html）：manageFlows（/image、有菜单 image.flows）且取到了服务器的流程时，流程按钮
//   右边有"···"：把本次操作存为流程…（FlowSaveSheet；没有能存的行、正在改流程时置灰）、管理流程…（FlowManageSheet：开关显示为按钮、
//   改、删除）。"改"在这一页上进入改流程（顶上的一条在 /image 的 FlowEditBanner）：操作行就是流程的几步，校正几步排在前面、按住
//   ⋮⋮ 拖动排先后（把手能聚焦，按 ↑ ↓ 上移、下移；拖到一半被打断不改），清理和调颜色的几步按引擎的固定顺序排、不能拖；要在图上画的行标
//   "不存进流程"。改流程时流程按钮、历史版本、"管理流程…"不能点（免得和自己正在改的撞上）。
// - file：正在修的是项目里的哪一页（本机图片不给）。给了才有"历史版本"和保存后果那一句（已驳回的回去再审、锁定的件会标记）：
//   这里取它的 snapshots 和归类信息。历史版本里点一版在中间看它（imageedit_preview），"恢复为当前"调 restore 接口。
// - 有没保存的操作时进历史版本先确认放弃。
// - 历史版本（M22-2，客户端有能力 imageops5）：每版的几步（imageops_history）；中间正在看的那一版一步一行，指着一步在图上亮出位置
//   （imageops_compare(上一版, 这一版) 的 right marks，按版本记住），点一下放大过去；每版的"对比"发 compare（它和它的上一版），
//   编辑器里打开对比。
// - 做不了的按钮置灰，说明气泡（title）写原因：1 位黑白的图不能去书脊阴影、去底色、锐化、文字增强；不是彩色的图不能印章增强；
//   文字增强另要文字检测模型（imageops_models 说用不了时写它给的原因）。印章增强、文字增强要能力 imageops2，没有就不显示。
//   印章增强只加深服务器找到的章（M19-6，能力 imageops3）：本机图片做不了；项目里的页进来时问一次 imageops_seals，还没回答、
//   说不能时置灰、写原因；能点时说明气泡写"只加深印章"。文字增强照常能点。行上：印章增强没找到章标"这一页没找到章"，测不了标原因；
//   去书脊阴影没找到（M21-3，能力 imageops4 的客户端才给出）标"这一页没找到书脊阴影"。
// - 局部处理（M22-3，客户端有能力 imageops6；没有时这些都不显示）：文字增强、去噪、锐化和亮度、对比度的滑杆那一行下面有"整页 / 框选"，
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
import { ChevronLeftIcon, EllipsisIcon, GripVerticalIcon, MinusIcon, PlusIcon, XIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, shallowRef, watch } from 'vue'
import { toast } from 'vue-sonner'

import { getFileCatalog } from '@/api/catalog'
import { getFileSnapshots, restoreFile } from '@/api/files'
import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import type { ImageFlow } from '@/api/image-flows'
import type { CatalogPlacement, EditResponse, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import {
  type CompareVersion,
  fetchCompare,
  fetchHistory,
  imageOps5Available,
  markShape,
  shapesBounds,
  type VersionSteps,
} from '@/lib/compare'
import { EDIT_NOTE } from '@/lib/edit-note'
import {
  ADJUST_MAX,
  angleText,
  type CropMode,
  DESKEW_MAX,
  DESKEW_STEP,
  type EditTarget,
  editShellErrorText,
  fetchSealsStatus,
  imageOps2Available,
  imageOps3Available,
  imageOps6Available,
  isAreaOp,
  isAreaType,
  isLevelOp,
  isManualOp,
  type Level,
  LEVEL_LABEL,
  LEVELS,
  MODELS_UNAVAILABLE,
  type ModelsStatus,
  modelsStatus,
  nothingText,
  type Op,
  OP_CAUTION,
  opLabel,
  previewSnapshot,
  SEAL_TIP,
  SEALS_CHECKING,
  SEALS_LOCAL,
  SEALS_UNAVAILABLE,
  type SealsStatus,
  signedText,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
} from '@/lib/imageedit'
import { COLOR_ORDER, flowSteps, flowTip, isGeoOp, stepRows } from '@/lib/imageflow'
import { useImageFlowsStore } from '@/stores/image-flows'
import { useImageInfoStore } from '@/stores/image-info'

import EditVersions from './EditVersions.vue'
import FlowManageSheet from './FlowManageSheet.vue'
import FlowSaveSheet from './FlowSaveSheet.vue'
import type { FlowStep, OpRow, OpsEditor, SliderKind } from './useOpsEditor'

const props = defineProps<{
  ed: OpsEditor
  /** 正在修的项目里的页；本机图片为 null。 */
  file?: EditTarget | null
  /** 正在保存：都不能点。 */
  disabled?: boolean
  /** 能存、管理、改处理流程（M20-1：/image，有菜单 image.flows）。 */
  manageFlows?: boolean
}>()
const emit = defineEmits<{
  /** 恢复了旧版本（出了新版本）。 */
  restored: [event: { fileId: string; result: EditResponse }]
  /** 对比两版（M22-2，编辑器里打开对比）。 */
  compare: [left: SnapshotItem, right: SnapshotItem, snapshots: SnapshotItem[]]
}>()

const ed = props.ed
const images = useImageInfoStore()

const off = computed(() => !ed.ready.value || ed.busy.value || !!ed.frame.value || !!props.disabled)

// ---------- 动作按钮 ----------

interface Action {
  key: string
  label: string
  /** 点了做什么：一个操作，或进框选。 */
  op?: Op
  frame?: 'crop' | 'erase' | 'photos' | 'seals'
  /** 说明气泡（能点时）。 */
  tip?: string
  /** 1 位黑白的原图做不了。 */
  noBw?: boolean
  /** 只对彩色的原图（灰度、1 位黑白的做不了）。 */
  colorOnly?: boolean
  /** 要文字检测模型。 */
  model?: boolean
  /** 要能力 imageops2（M18），没有就不显示。 */
  ops2?: boolean
  /** 要服务器找章（M19-6；客户端有能力 imageops3 时）：本机图片、服务器说不能时做不了。 */
  seals?: boolean
  /** 要能力 imageops6（M22-3，局部处理），没有就不显示。 */
  ops6?: boolean
}
const GROUPS: { title: string; actions: Action[]; slider?: SliderKind[] }[] = [
  {
    title: '校正',
    actions: [
      { key: 'rotate-left', label: '左转', op: { type: 'rotate', by: 270 } },
      { key: 'rotate-right', label: '右转', op: { type: 'rotate', by: 90 } },
      { key: 'orient', label: '自动摆正', op: { type: 'orient' } },
      { key: 'deskew', label: '自动纠斜', op: { type: 'deskew' } },
      { key: 'crop_auto', label: '去黑边', op: { type: 'crop_auto', mode: 'cut' } },
      { key: 'crop', label: '裁剪…', frame: 'crop' },
      { key: 'dewarp', label: '展平书页', op: { type: 'dewarp' } },
      { key: 'spine', label: '去书脊阴影', op: { type: 'spine' }, noBw: true },
    ],
    slider: ['angle'],
  },
  {
    title: '清理',
    actions: [
      { key: 'holes', label: '去装订孔', op: { type: 'holes' } },
      { key: 'erase', label: '擦除…', frame: 'erase' },
      { key: 'photo_boxes', label: '照片框…', frame: 'photos', noBw: true, ops6: true, tip: '画、删照片框：框里不拉白，黑白时框里用网点' },
      { key: 'despeckle', label: '去噪', op: { type: 'despeckle', level: 'medium' } },
      { key: 'whiten', label: '去底色', op: { type: 'whiten', level: 'medium' }, noBw: true },
    ],
  },
  {
    title: '颜色',
    actions: [
      { key: 'grayscale', label: '灰度', op: { type: 'grayscale' } },
      { key: 'binarize', label: '黑白', op: { type: 'binarize', threshold: 0 } },
      { key: 'sharpen', label: '锐化', op: { type: 'sharpen', level: 'medium' }, noBw: true },
      { key: 'seal', label: '印章增强', op: { type: 'seal', level: 'medium' }, colorOnly: true, ops2: true, seals: true },
      { key: 'seal_boxes', label: '章框…', frame: 'seals', colorOnly: true, ops2: true, ops6: true, tip: '画、删章框：印章增强只加深框里的' },
      { key: 'text_enhance', label: '文字增强', op: { type: 'text_enhance', level: 'medium' }, noBw: true, model: true, ops2: true },
    ],
    slider: ['brightness', 'contrast'],
  },
]
const ops2 = imageOps2Available()
/** 客户端有局部处理（M22-3）。 */
const ops6 = imageOps6Available()
const groups = GROUPS.map((g) => ({ ...g, actions: g.actions.filter((a) => (ops2 || !a.ops2) && (ops6 || !a.ops6)) }))
const BW_REASON = '黑白图做不了'
const GRAY_REASON = '灰度图做不了'

/** 修图用的模型能不能用（文字增强要它）：进来时问一次，还没回来时为 null。 */
const models = shallowRef<ModelsStatus | null>(null)
if (ops2) void modelsStatus().then((m) => (models.value = m))

/** 印章增强找章要服务器（M19-6）：进来时问一次能不能找（壳现问服务器），还没回来时为 null。 */
const sealsByServer = imageOps3Available()
const seals = shallowRef<SealsStatus | null>(null)
if (sealsByServer) void fetchSealsStatus().then((s) => (seals.value = s))
/** 正在修的是本机图片（不连服务器找印章）。 */
const localSource = computed(() => !!ed.source.value && 'localId' in ed.source.value)

/** 这个按钮为什么做不了（null：能做）。 */
function offReason(a: Action): string | null {
  if (a.noBw && ed.bwOriginal.value) return BW_REASON
  if (a.colorOnly && ed.nonColorOriginal.value) return ed.original.value?.preview.color_mode === 'bw' ? BW_REASON : GRAY_REASON
  if (a.model) {
    const m = models.value
    if (!m) return '正在检查文字检测模型…'
    if (!m.available) return m.reason || MODELS_UNAVAILABLE
  }
  if (a.seals && sealsByServer) {
    if (localSource.value) return SEALS_LOCAL
    const s = seals.value
    if (!s) return SEALS_CHECKING
    if (!s.available) return s.reason || SEALS_UNAVAILABLE
  }
  return null
}

/** 按钮的说明气泡：做不了时写原因；印章增强能点时写它只加深印章（M19-6）。 */
function tip(a: Action): string | undefined {
  return offReason(a) ?? (a.seals && sealsByServer ? SEAL_TIP : a.tip)
}

/** 因为原图的颜色做不了的按钮，操作栏底下写一句（照片框…、章框… 跟着去底色、印章增强，不另写）。 */
const colorNote = computed(() => {
  const bw = ed.bwOriginal.value
  if (!bw && !ed.nonColorOriginal.value) return ''
  const names = groups
    .flatMap((g) => g.actions)
    .filter((a) => !a.ops6 && ((a.noBw && bw) || (a.colorOnly && ed.nonColorOriginal.value)))
  return `${bw ? '黑白图' : '灰度图'}：${names.map((a) => a.label).join('、')}做不了`
})

function run(a: Action) {
  if (a.frame) ed.startFrame(a.frame)
  else if (a.op) void ed.act({ ...a.op })
}

// ---------- 处理流程（M20-1） ----------

const flows = useImageFlowsStore()
// 打开编辑器、进 /image 时取一次（取不到时只有内置的清理背景）。
void flows.load()

const ALL_ACTIONS = GROUPS.flatMap((g) => g.actions)
/** 流程里有这个客户端做不了的操作（旧客户端没有那个按钮）。 */
const CLIENT_OLD_REASON = '这个版本的客户端做不了'

/** 流程的一步为什么做不了（null：能做）：同那个按钮的；客户端没有那个按钮的做不了。亮度对比度是滑杆，总能做。 */
function stepOff(op: Op): string | null {
  if (op.type === 'adjust') return null
  const a = ALL_ACTIONS.find((x) => x.op?.type === op.type)
  if (!a || (a.ops2 && !ops2) || (a.ops6 && !ops6)) return CLIENT_OLD_REASON
  return offReason(a)
}

/** 流程按钮一行两个，单数时最后一个占整行（只有一个时和原来的清理背景一样整行宽）。 */
function flowWide(k: number): boolean {
  const n = flows.buttons.length
  return n % 2 === 1 && k === n - 1
}

const editing = computed(() => !!ed.flowEdit.value)

function runFlow(f: ImageFlow) {
  const steps: FlowStep[] = f.steps.flatMap((op, group) => {
    const why = stepOff(op)
    return stepRows(op).map((r) => ({ op: r.op, off: why, group, ...(r.slot ? { slot: r.slot } : {}) }))
  })
  void ed.applyFlow(f.flow_name, steps)
}

/** "···"：/image、有权限、取到了服务器的流程（旧服务器只有内置的清理背景，不能存、管理）。 */
const canManage = computed(() => !!props.manageFlows && flows.ready)
const canSaveFlow = computed(() => ed.ready.value && !editing.value && flowSteps(ed.ops.value).steps.length > 0)
const flowSaveOpen = ref(false)
const flowManageOpen = ref(false)

/** "改"：在这一页上进入改流程。客户端做不了其中某一步时不进（预览不了）。 */
function editFlow(f: ImageFlow) {
  const bad = f.steps.filter((op) => op.type !== 'adjust' && stepOff(op) === CLIENT_OLD_REASON)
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

/** 要显示的行和它在 ed.rows 里的下标（预览的结果按下标对应）。 */
const listRows = computed(() => {
  const all = ed.rows.value.map((r, i) => ({ r, i }))
  if (!editing.value) return all
  const rank = (op: Op) => {
    const k = COLOR_ORDER.indexOf(op.type)
    return isManualOp(op) || k < 0 ? COLOR_ORDER.length : k
  }
  const geo = all.filter((x) => isGeoOp(x.r.op))
  const rest = all.filter((x) => !isGeoOp(x.r.op)).sort((a, b) => rank(a.r.op) - rank(b.r.op))
  return [...geo, ...rest]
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
  let to = drag.before
  drag.key = null
  drag.before = -1
  if (key === null) return
  const from = geoKeys.value.indexOf(key)
  if (from < 0) return
  if (to > from) to--
  moveGeo(key, to)
}
/** 把校正的一行挪到第 to 个（校正几行里）。 */
function moveGeo(key: number, to: number) {
  const keys = [...geoKeys.value]
  const from = keys.indexOf(key)
  if (from < 0 || to < 0 || to >= keys.length || to === from) return
  keys.splice(from, 1)
  keys.splice(to, 0, key)
  ed.reorderRows(keys)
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
/** 拖动时放下去的位置画一条线：在第几个校正行的上面（最后一个时画在它下面）。 */
function dropLine(key: number): 'top' | 'bottom' | null {
  if (drag.key === null) return null
  const keys = geoKeys.value
  const k = keys.indexOf(key)
  const from = keys.indexOf(drag.key)
  if (drag.before === from || drag.before === from + 1) return null
  if (k === drag.before) return 'top'
  if (drag.before === keys.length && k === keys.length - 1) return 'bottom'
  return null
}

const SLIDERS: Record<SliderKind, { label: string; max: number; step: number }> = {
  angle: { label: '角度', max: DESKEW_MAX, step: DESKEW_STEP },
  brightness: { label: '亮度', max: ADJUST_MAX, step: 1 },
  contrast: { label: '对比度', max: ADJUST_MAX, step: 1 },
}
/** 滑杆两头的 − / +：每点一下走一格（角度 0.1°，亮度、对比度 1），连着点算一步（鼠标移出这一行后再点是新的一步）。 */
function nudge(kind: SliderKind, dir: -1 | 1) {
  ed.setSlider(kind, ed.sliderValue(kind) + dir * SLIDERS[kind].step)
}
const NUDGE_CLASS =
  'flex size-5 shrink-0 items-center justify-center rounded-[6px] bg-fill text-muted-foreground hover:bg-fill-strong hover:text-foreground active:bg-black/15 disabled:pointer-events-none disabled:opacity-40'
function sliderText(kind: SliderKind): string {
  const v = ed.sliderValue(kind)
  return kind === 'angle' ? angleText(v) : signedText(v)
}

// ---------- 本次操作 ----------

function rowValue(r: OpRow): string {
  const op = r.op
  if (op.type === 'deskew_by') return angleText(op.angle)
  if (op.type === 'adjust') return 'boxes' in op ? '' : signedText(r.slot === 'contrast' ? op.contrast : op.brightness)
  if (op.type === 'erase') return `${op.boxes.length} 处`
  if (op.type === 'photo_boxes' || op.type === 'seal_boxes') {
    return [op.add?.length ? `加 ${op.add.length} 个` : '', op.remove?.length ? `删 ${op.remove.length} 个` : ''].filter(Boolean).join('、')
  }
  return ''
}
/** 这一行在眼前这张图上没起作用（/image 换了一页时）：写在行下面。印章增强没找到章、找不了（M19-6），没找到书脊阴影（M21-3）另说。 */
function rowNote(r: OpRow, index: number): string {
  const note = statusNote(r, index)
  if (!editing.value || !isManualOp(r.op)) return note
  return note ? `${note} · 不存进流程` : '不存进流程'
}
function statusNote(r: OpRow, index: number): string {
  const st = ed.rowStatus(index)
  if (st === 'nothing') return r.op.type === 'seal' || r.op.type === 'spine' ? nothingText(r.op.type, null) : '这一页没有'
  if (st === 'not_applicable') return '这一页用不上'
  if (st === 'unavailable') return `这一页测不了：${ed.rowReason(index) || SEALS_UNAVAILABLE}`
  return ''
}
function rowLabel(r: OpRow): string {
  if (r.op.type === 'adjust') return 'boxes' in r.op ? '亮度对比度 · 框选' : r.slot === 'contrast' ? '对比度' : '亮度'
  return opLabel(r.op)
}

// ---------- 局部处理（M22-3） ----------

/** 这一行下面有"整页 / 框选"或框选的范围：文字增强、去噪、锐化，亮度、对比度（滑杆的那一行，或框选的亮度对比度）。 */
function areaLine(r: OpRow): boolean {
  return ops6 && isAreaType(r.op.type)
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
const ADJUST_KINDS = ['brightness', 'contrast'] as const
function adjustValue(r: OpRow, kind: 'brightness' | 'contrast'): number {
  return r.op.type === 'adjust' ? r.op[kind] : 0
}
function setAdjust(r: OpRow, kind: 'brightness' | 'contrast', el: HTMLInputElement) {
  ed.setAreaAdjust(r.key, kind, Number(el.value))
  // 改不了（两个都是 0）、夹到范围里的：框里写回这一行现在的值。
  const now = ed.rows.value.find((x) => x.key === r.key)
  el.value = String(now ? adjustValue(now, kind) : 0)
}

/** 照片框、章框的个数（最近的预览；客户端没给 boxes 时为 null）。 */
const photoCount = computed(() => ed.shown.value?.boxes?.photos.length ?? null)
const sealCount = computed(() => ed.shown.value?.boxes?.seals.length ?? null)
/** 去底色、黑白那一行写照片框（1 位黑白的原图没有照片框）。 */
function photoLine(r: OpRow): boolean {
  return ops6 && (r.op.type === 'whiten' || r.op.type === 'binarize') && !ed.bwOriginal.value
}
function photoText(r: OpRow): string {
  const n = photoCount.value
  if (n === null) return '照片框'
  if (!n) return '没有照片框'
  return `照片框 ${n} 个 · ${r.op.type === 'binarize' ? '框里用网点' : '框里不拉白'}`
}
function sealText(): string {
  const n = sealCount.value
  return n === null ? '章框' : n ? `章框 ${n} 个` : '没有章框'
}
function setLevel(r: OpRow, level: Level) {
  if (isLevelOp(r.op)) ed.updateRow(r.key, { ...r.op, level })
}
function setMode(r: OpRow, mode: CropMode) {
  if (r.op.type === 'crop' || r.op.type === 'crop_auto') ed.updateRow(r.key, { ...r.op, mode })
}
const MODES: { key: CropMode; label: string }[] = [
  { key: 'cut', label: '裁掉' },
  { key: 'fill', label: '涂白' },
]
/** 黑白：自动 ↔ 手动（手动从这次预览的阈值起：自动时是整页一个阈值的等价值，实际按局部定）。 */
function setThresholdMode(r: OpRow, index: number, manual: boolean) {
  if (r.op.type !== 'binarize' || r.op.threshold > 0 === manual) return
  const used = ed.shown.value?.results[index]?.value
  ed.updateRow(r.key, { type: 'binarize', threshold: manual ? Math.max(THRESHOLD_MIN, Math.min(THRESHOLD_MAX, Math.round(used ?? 128))) : 0 })
}
function setThreshold(r: OpRow, raw: string) {
  const v = Math.round(Number(raw))
  if (r.op.type !== 'binarize' || !Number.isFinite(v)) return
  ed.updateRow(r.key, { type: 'binarize', threshold: Math.max(THRESHOLD_MIN, Math.min(THRESHOLD_MAX, v)) }, true)
}

// ---------- 这一页的版本、在哪个件里 ----------

const snapshots = ref<SnapshotItem[] | null>(null)
const placement = ref<CatalogPlacement | null>(null)
let loadSeq = 0

async function loadFile() {
  const my = ++loadSeq
  const fid = props.file?.file_id
  if (!fid) {
    snapshots.value = null
    placement.value = null
    return
  }
  try {
    const [snaps, cat] = await Promise.all([
      getFileSnapshots(fid, HANDLE_ALL),
      // 只用来说"件上会标…"，取不到就不说。
      getFileCatalog(fid, HANDLE_ALL).then(
        (r) => r.placement,
        () => null,
      ),
    ])
    if (my !== loadSeq) return
    snapshots.value = snaps.snapshots
    placement.value = cat
    if (pane.value === 'versions') void loadHistory()
  } catch {
    if (my === loadSeq) snapshots.value = null
  }
}

/** 客户端有版本对比（M22-2）：每版的几步、位置、对比。 */
const rich = imageOps5Available()
const history = shallowRef<Map<string, VersionSteps> | null>(null)
/** 每一版的位置（它和它的上一版比；按 snapshot_id 记住）。 */
const marksCache = new Map<string, Promise<CompareVersion | null>>()

const pane = ref<'ops' | 'versions'>('ops')
const viewing = ref<string | null>(null)

watch(
  () => props.file?.file_id ?? null,
  () => {
    snapshots.value = null
    placement.value = null
    pane.value = 'ops'
    viewing.value = null
    history.value = null
    marksCache.clear()
    void loadFile()
  },
  { immediate: true },
)
// 重新读了这张图（保存、恢复、批量处理完）：版本也重取。
watch(
  () => ed.original.value,
  (o) => {
    if (o && snapshots.value && props.file) void loadFile()
  },
)

// 编辑器不再显示历史版本了（重新读了这张图、换了页、加了操作……）：列表里也不再标"正在看"。
watch(
  () => ed.versionView.value,
  (v, old) => {
    if (!v && old) viewing.value = null
  },
)

const current = computed(() => snapshots.value?.[snapshots.value.length - 1] ?? null)

/** 最近一次驳回它的审核人。 */
const rejecter = computed(() => {
  let best: SnapshotItem | null = null
  for (const s of snapshots.value ?? []) {
    if (s.review?.result === 'rejected' && (!best || s.review.reviewed_at > best.review!.reviewed_at)) best = s
  }
  return best?.review?.reviewer_name ?? null
})

/** 保存会改变什么（状态，不是操作说明）。 */
const afterText = computed(() => {
  const f = props.file
  if (!f) return []
  const out: string[] = []
  if (f.review_status === 'rejected') {
    const round = f.review_round ? `（第 ${f.review_round + 1} 轮）` : ''
    out.push(rejecter.value ? `保存后回到 ${rejecter.value} 那里重新审核${round}` : `保存后回去重新审核${round}`)
  }
  if (placement.value?.item_status === 'locked') out.push('件上会标"锁定后有新版本"')
  return out
})

// ---------- 历史版本 ----------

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

function openVersions() {
  const go = () => {
    ed.clearOps()
    void ed.reload()
    pane.value = 'versions'
    void loadHistory()
  }
  if (ed.dirty.value) confirm('放弃没保存的操作？', '', '放弃', go)
  else {
    pane.value = 'versions'
    void loadHistory()
  }
}

function closeVersions() {
  pane.value = 'ops'
  viewing.value = null
  ed.viewVersion(null)
  hoverStep.value = null
  pickedStep.value = null
}

// ---------- 历史版本的几步、位置（M22-2） ----------

/** 亮着的那一步（中间正在看的那一版的第几步）：指着的，或者点过的。 */
const hoverStep = ref<number | null>(null)
const pickedStep = ref<number | null>(null)
const activeStep = computed(() => hoverStep.value ?? pickedStep.value)
let historySeq = 0

async function loadHistory() {
  const fid = props.file?.file_id
  if (!rich || !fid) return
  const my = ++historySeq
  try {
    const h = await fetchHistory(fid)
    if (my === historySeq && props.file?.file_id === fid) history.value = new Map(h.versions.map((v) => [v.snapshot_id, v]))
  } catch {
    // 取不到就不写几步（历史版本照常）。
    if (my === historySeq) history.value = null
  }
}

/** 中间正在显示的那一版（点了一版看的是它，否则是当前版本）。 */
const expanded = computed(() => viewing.value ?? current.value?.snapshot_id ?? null)

/** 某一版的上一版（按版本号）。 */
function previousOf(s: SnapshotItem): SnapshotItem | null {
  const list = snapshots.value ?? []
  const i = list.findIndex((x) => x.snapshot_id === s.snapshot_id)
  return i > 0 ? list[i - 1]! : null
}

function marksOf(s: SnapshotItem): Promise<CompareVersion | null> {
  const fid = props.file?.file_id
  const prev = previousOf(s)
  if (!fid || !prev) return Promise.resolve(null)
  let p = marksCache.get(s.snapshot_id)
  if (!p) {
    p = fetchCompare(fid, prev.snapshot_id, s.snapshot_id).then(
      (c) => c.versions.find((v) => v.snapshot_id === s.snapshot_id) ?? null,
      () => {
        marksCache.delete(s.snapshot_id)
        return null
      },
    )
    marksCache.set(s.snapshot_id, p)
  }
  return p
}

/** 把第 index 步的位置画上（没有位置的只亮列表里的那一行）；返回它的外框。 */
async function showStep(s: SnapshotItem, index: number) {
  const v = await marksOf(s)
  if (activeStep.value !== index || expanded.value !== s.snapshot_id) return null
  const marks = v?.steps[index]?.marks.right ?? []
  ed.versionMarks.value = marks.length ? marks.map((m) => markShape(m, 'strong')) : null
  return shapesBounds(marks)
}

function onHoverStep(s: SnapshotItem, index: number | null) {
  if (s.snapshot_id !== expanded.value) return
  hoverStep.value = index
  const i = activeStep.value
  if (i === null) {
    ed.versionMarks.value = null
    return
  }
  void showStep(s, i)
}

async function onFocusStep(s: SnapshotItem, index: number) {
  if (s.snapshot_id !== expanded.value) return
  pickedStep.value = index
  const box = await showStep(s, index)
  if (box) ed.requestFocus(box)
}

// 中间换了一版：亮着的一步作废。
watch(expanded, () => {
  hoverStep.value = null
  pickedStep.value = null
  ed.versionMarks.value = null
})

function onCompare(s: SnapshotItem) {
  const prev = previousOf(s)
  if (prev && snapshots.value) emit('compare', prev, s, snapshots.value)
}

let viewSeq = 0
async function viewVersion(s: SnapshotItem) {
  const fid = props.file?.file_id
  if (!fid) return
  const my = ++viewSeq
  if (viewing.value === s.snapshot_id || s.snapshot_id === current.value?.snapshot_id) {
    viewing.value = null
    ed.viewVersion(null)
    return
  }
  viewing.value = s.snapshot_id
  try {
    const p = await previewSnapshot(fid, s.snapshot_id)
    if (my === viewSeq && viewing.value === s.snapshot_id) ed.viewVersion(p)
  } catch (e) {
    if (my !== viewSeq) return
    viewing.value = null
    toast.error(editShellErrorText(e), EDIT_NOTE)
  }
}

const restoring = ref<string | null>(null)

function askRestore(s: SnapshotItem) {
  const f = props.file
  if (!f || restoring.value) return
  const round = f.review_round ? `（第 ${f.review_round + 1} 轮）` : ''
  const note = f.review_status === 'rejected' ? `这一页已驳回，恢复后回去重新审核${round}。` : ''
  confirm(`把 v${s.version_no} 恢复为当前版本？`, note, '恢复', () => doRestore(s))
}

async function doRestore(s: SnapshotItem) {
  const fid = props.file?.file_id
  const cur = current.value
  if (!fid || !cur) return
  restoring.value = s.snapshot_id
  try {
    const res = await restoreFile(fid, { snapshot_id: s.snapshot_id, expected_version_no: cur.version_no }, HANDLE_ALL)
    images.invalidate([fid])
    toast.success(`已恢复，新版本 v${res.version_no}`, EDIT_NOTE)
    viewing.value = null
    emit('restored', { fileId: fid, result: res })
    await ed.reload({ fresh: true })
  } catch (e) {
    if (isApiError(e, 'conflict')) toast.error(e.message || '这一页已经有新版本，请重新打开', EDIT_NOTE)
    else if (isApiError(e, 'invalid_state')) toast.info('这一版已经是当前版本了', EDIT_NOTE)
    else if (!handledGlobally(e)) toast.error(errorMessage(e), EDIT_NOTE)
    void loadFile()
    void ed.reload({ fresh: true })
  } finally {
    restoring.value = null
  }
}
</script>

<template>
  <aside
    class="ui-inspector overflow-hidden! text-[13px]"
    data-testid="ops-panel"
    :data-pane="pane"
    :data-busy="ed.busy.value ? 'true' : undefined"
    :data-flow-edit="ed.flowEdit.value?.flow_name"
  >
    <template v-if="pane === 'ops'">
      <div class="min-h-0 flex-1 overflow-y-auto px-4 py-3.5">
        <div class="flex gap-[5px]">
          <div class="grid min-w-0 flex-1 grid-cols-2 gap-[5px]">
            <button
              v-for="(f, k) in flows.buttons"
              :key="f.id"
              type="button"
              class="h-[27px] min-w-0 truncate rounded-[7px] bg-fill px-1.5 font-medium text-primary enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:opacity-40"
              :class="{ 'col-span-2': flowWide(k) }"
              :disabled="off || editing"
              :title="editing ? '正在改流程' : flowTip(f.steps)"
              data-testid="ops-flow"
              :data-name="f.flow_name"
              :data-preset="f.is_preset ? 'true' : undefined"
              :data-flow-id="f.id"
              @click="runFlow(f)"
            >{{ f.flow_name }}</button>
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
        <template v-for="g in groups" :key="g.title">
          <h4>{{ g.title }}</h4>
          <div class="mb-1 grid grid-cols-2 gap-[5px]">
            <button
              v-for="a in g.actions"
              :key="a.key"
              type="button"
              class="h-[27px] rounded-[7px] bg-fill text-foreground enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:opacity-40"
              :disabled="off || !!offReason(a)"
              :title="tip(a)"
              data-testid="op-btn"
              :data-op="a.key"
              @click="run(a)"
            >{{ a.label }}</button>
          </div>
          <div v-for="k in g.slider ?? []" :key="k" class="flex min-h-[30px] items-center gap-1.5" @pointerleave="ed.endSlider()">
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
        <p v-if="colorNote" class="mt-1 text-xs text-faint" data-testid="ops-color-note">{{ colorNote }}</p>

        <h4>{{ editing ? '流程的步骤' : '本次操作' }}</h4>
        <p v-if="editing" class="-mt-0.5 mb-1 text-xs text-faint" data-testid="flow-edit-note">校正几步按住 ⋮⋮ 拖动（或按 ↑ ↓）排先后；清理和调颜色按固定顺序做</p>
        <div v-if="!ed.rows.value.length" class="py-1.5 text-faint" data-testid="ops-empty">还没有操作</div>
        <div v-else ref="listEl" data-testid="ops-list">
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
            <div v-else-if="ops6 && r.op.type === 'seal'" class="flex min-h-[26px] items-center gap-2 pb-1 text-xs">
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
          :can-compare="rich"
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
