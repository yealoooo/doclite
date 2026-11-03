<script setup lang="ts">
// 修图窗口（M12-3，requirements 5.12"修图窗口"，Mockup doclite-image-editor.html 第 3 节）：/files 右键"修图…"和看原图的
// "修图"、/review 的"修图"和键 E、/scan 待重扫的"修图"打开的都是它。只在客户端里、有能力 imageedit 时可用（入口先判断，
// lib/imageedit.ts 的 imageEditAvailable）。
//
// - 打开一页：取 snapshots（壳因此记下各版本的来源）和归类信息（在不在锁定的件里）。当前版本 = 最后一个；原图 = 它的
//   base_snapshot_id（为空就是它自己）；参数从当前版本的 edit_ops.settings 读（修过的页接着改）。参数和当前版本一样时
//   不能保存。
// - 左边预览：壳给的预览图（imageedit_preview，长边约 2400 的缩小图上算）。参数变了停 200 毫秒再取（拖滑块停下后刷新）；
//   请求一个接一个发（同一种只留最新的），所以不会被壳判为 superseded（判了也忽略）。按住空格（或按住标题栏的按钮）
//   看原图（原图不加任何调整的预览）；适合窗口、放大缩小、拖动。框选裁剪时预览停在裁剪之前（beforeCrop），框的坐标
//   按 full_width / full_height 换算成全尺寸像素。
// - "调整"：按生效顺序，校正一组：旋转（左转、右转、180°、自动；已有裁剪框、擦除框时框跟着转）、纠斜（−15～15，0.1 一档）、
//   弯曲矫正（M14：自动、清除）、擦除（M13：框选、找装订孔、清除）、裁剪（框选、清除、裁掉 / 涂白）；清理一组（M12-5）：书脊阴影
//   （M14，开关）、去噪点、背景白化（各一个开关加小 / 中 / 大）；颜色一组（M13）：亮度、对比度（−100～100 的滑块，同纠斜，停下后
//   刷新预览）、灰度（原图不是彩色的禁用）、锐化（M14，开关加小 / 中 / 大）、二值化（M12-5 放在清理里，M13 挪到这里；开关加
//   自动 / 手动；手动时 1–255 的滑块；自动时写预览给的 binarize_threshold；开着就提示红章会变黑、慎用；和灰度都开时提示以二值化
//   为准）。客户端旧（去噪点、背景白化、二值化报 not_supported_yet）时三项退回这一页原来的、禁用，提示升级客户端。下面"保存后"
//   写新版本号和参数摘要、格式和 DPI（预览结果的 format、color_mode、dpi：黑白的结果 M14 起是 TIFF G4，彩色原图开了灰度写"灰度"）、
//   尺寸、审核状态会怎样、锁定的件会怎样。
// - 弯曲矫正（M14）："自动"：detect ['dewarp']（按现在的旋转、纠斜），拿到网格就开上（"已拉直（自动）"），grid 为 null 提示没找到
//   弯曲的文字行、原来的不动；"清除"关掉。网格是在某个方向、纠斜上测的（dewarpBasis）：开着时转了方向（按钮、自动转正）、改了
//   纠斜（滑块停下、自动），停 300 毫秒后自动重测一次（detect ['dewarp']），测出就换上，测不出、出错就关掉并提示。重测完之前
//   预览不按旧网格取（停在上一张、显示"正在更新预览"），不能保存，找黑边、装订孔先不测。
// - 擦除框能用键盘删（M14）：框选擦除时，选中的擦除框（最后点过、拖过的，EditStage 的 selectedBox）按 Delete / Backspace 删掉，
//   同点 ×；焦点在输入框、滑块、下拉框里时不删。
// - 擦除（M13）："框选"进入擦除模式（和框选裁剪互斥）：预览停在擦除、裁剪之前（beforeCrop），画出所有擦除框；在图上拖出新框
//   （可以连续拖多个），拖框移动、拖角调整（调过的找装订孔的框算手动的），框角上的 × 删掉；最多 30 个，满了提示。"找装订孔"：
//   detect ['holes']（按现在的旋转、纠斜），找到的换掉 auto 的框、手动的保留（合起来超过 30 个时多出的不要），进入擦除模式让人
//   看、删不对的；没找到提示、擦除不变。一直写明只擦污渍、黑线、装订孔，批注、印章和字不要擦。
// - 旋转的"自动"（M13）：detect ['orient']，给的是这一页应该的 rotate：和现在的不同就按差值转（框跟着转，同左转右转），提示
//   "已自动转正（转了 180°）"；相同提示"方向是正的"；测不出（null）提示测不出方向。
// - "自动"（M12-4，纠斜滑块旁）：imageedit_detect detect ['deskew']，在按现在的旋转转过、没纠斜的图上测；测出的角度写进
//   settings（auto: true，摘要里写"（自动）"）；测不出提示"测不出倾斜角度"；|角度| < 0.3 提示"已经是正的"并清掉纠斜。
//   "自动去黑边"（裁剪一栏）：detect ['crop']，按现在的旋转、纠斜找纸面，框写进 settings.crop（方式用现在选的，没选是裁掉；
//   auto: true）；没找到提示"没找到黑边"。手动拖滑块、框选就去掉 auto（换裁掉 / 涂白、旋转不算改框）。客户端旧（没有这条命令）
//   提示升级客户端。
// - 保存（按钮、Ctrl/⌘+S）：imageedit_save（expectedVersionNo 是打开时的当前版本号），显示进度和错误：409 conflict
//   "这一页已经有新版本（vN），请重新打开再修"（要重新打开才能再存）；too_large "这张图太大，不能在本机修"；busy 等照常。
//   closeOnSave（从审核台打开）保存后关窗；其他入口留在这一页，可以上一页、下一页（有没保存的修改先确认放弃）。
// - "版本"：从新到旧（EditVersions），点一版在预览里看它（那一版不加调整的预览）；"恢复为当前"：POST files/{fid}/restore
//   （已驳回的页先提示恢复后会回去再审），恢复后参数换成恢复出来的那一版的。
// 截图脚本用的属性：data-testid=image-edit（data-file-id、data-state、data-version（打开时的当前版本号）、data-dirty、
// data-save（idle、saving、done、failed）、data-preview（ready、loading、error）、data-showing（adjust、original、version））；
// edit-save、edit-close、edit-prev、edit-next、edit-hold-original；edit-tab（data-tab）；edit-rotate-left/right/180、
// edit-deskew（range）、edit-deskew-value、edit-deskew-auto、edit-crop-toggle、edit-crop-auto、edit-crop-clear、edit-crop-mode（data-mode）、
// edit-rotate-auto、edit-erase-toggle、edit-erase-holes、edit-erase-clear、edit-erase-status、edit-erase-hint、edit-erase-note；
// edit-dewarp-auto、edit-dewarp-clear、edit-dewarp-status（data-state：on、redetecting）、edit-dewarp-desc；
// edit-auto-note（data-item：orient、deskew、dewarp、erase、crop；data-tone）；edit-clean（data-unsupported）、edit-clean-op（data-op：
// despeckle、whiten、binarize；data-on）、edit-clean-level（data-op、data-level）；edit-spine（data-on）、edit-spine-note；edit-color、
// edit-adjust（data-op：brightness、contrast；range）、edit-adjust-value（data-op）、edit-adjust-reset（data-op）、edit-gray（data-on）、
// edit-gray-note、edit-gray-binarize；edit-sharpen（data-on）、edit-sharpen-level（data-level）、edit-sharpen-note；
// edit-binarize-mode（data-mode：auto、manual）、edit-binarize-threshold（range）、edit-binarize-value、edit-binarize-auto、
// edit-binarize-warn、edit-clean-old；edit-after（保存后）、
// edit-after-version、edit-after-format、edit-after-review、edit-after-lock；edit-message（data-tone）、edit-reopen、edit-progress。
import { ChevronLeftIcon, ChevronRightIcon, CropIcon, EraserIcon, LoaderCircleIcon, MinusIcon, PlusIcon, RotateCcwIcon, RotateCwIcon } from '@lucide/vue'
import { useEventListener } from '@vueuse/core'
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, reactive, ref, shallowReactive, watch } from 'vue'
import { toast } from 'vue-sonner'

import { getFileCatalog } from '@/api/catalog'
import { getFileSnapshots, restoreFile } from '@/api/files'
import { ApiError, errorMessage, failResponse, HANDLE_ALL, isApiError, toastOpError } from '@/api/http'
import type { CatalogPlacement, EditResponse, ReviewStatus, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { placementNo } from '@/lib/catalog'
import { colorModeLabel, reviewStatusOf, snapshotTypeLabel } from '@/lib/files'
import { isShellError } from '@/lib/shell'
import {
  ADJUST_MAX,
  angleText,
  BINARIZE_WARN,
  bridgeSettings,
  clampThreshold,
  CLEAN_LEVELS,
  type CleanLevel,
  CLEANUP_TOO_OLD,
  cleanupUnsupported,
  clampAdjust,
  type CropMode,
  DESKEW_MAX,
  DESKEW_MIN,
  DESKEW_STEP,
  DEWARP_NOTE,
  EDIT_PHASE_LABEL,
  type DetectItem,
  type EditAdjust,
  type EditPhase,
  type EditPreview,
  type EditRotate,
  type EditSettings,
  type EditTarget,
  detectEdit,
  editShellErrorText,
  ERASE_MAX,
  ERASE_NOTE,
  type EraseBox,
  eraseText,
  formatText,
  GRAY_BINARIZE_NOTE,
  LEVEL_LABEL,
  normalizeDewarp,
  normalizeSettings,
  noteCleanupUnsupported,
  type PreviewArgs,
  previewEdit,
  rotateBox,
  rotatedSize,
  roundAngle,
  sameSettings,
  saveEdit,
  settingsSummary,
  SHARPEN_NOTE,
  shellErrorCode,
  signedText,
  SPINE_NOTE,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
  turnText,
} from '@/lib/imageedit'
import { useImageInfoStore } from '@/stores/image-info'

import EditStage, { type StageRect } from './EditStage.vue'
import EditVersions from './EditVersions.vue'

const props = withDefaults(
  defineProps<{
    /** 可以上一页、下一页的那些页（按列表的顺序）。打开时记下这份顺序，之后列表变了（例如修完离开待重扫列表）也照旧翻。 */
    files: EditTarget[]
    /** 打开时修哪一页。 */
    fileId: string | null
    /** 保存（或恢复）成功后关窗（从审核台打开）。 */
    closeOnSave?: boolean
  }>(),
  { closeOnSave: false },
)
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{
  /** 出了新版本（修图保存、恢复旧版本）。 */
  saved: [event: { fileId: string; kind: 'edit' | 'restore'; result: EditResponse }]
}>()

const images = useImageInfoStore()

// ---------- 列表和当前这一页 ----------

const order = ref<EditTarget[]>([])
const fileId = ref<string | null>(null)
const index = computed(() => order.value.findIndex((f) => f.file_id === fileId.value))
const target = computed(() => {
  const id = fileId.value
  if (!id) return null
  return props.files.find((f) => f.file_id === id) ?? order.value[index.value] ?? null
})
/** 这次保存、恢复之后的审核状态（列表那边可能还没刷新）。 */
const statusAfter = shallowReactive(new Map<string, { review_status: ReviewStatus; review_round: number }>())
const reviewStatus = computed<ReviewStatus | null>(
  () => (fileId.value ? statusAfter.get(fileId.value)?.review_status : undefined) ?? target.value?.review_status ?? null,
)
const reviewRound = computed<number | null>(
  () => (fileId.value ? statusAfter.get(fileId.value)?.review_round : undefined) ?? target.value?.review_round ?? null,
)

// ---------- 载入一页 ----------

type LoadState = 'idle' | 'loading' | 'ready' | 'error'
const loadState = ref<LoadState>('idle')
const loadError = ref<string | null>(null)
const snapshots = ref<SnapshotItem[] | null>(null)
const placement = ref<CatalogPlacement | null>(null)
/** 换一页、关窗时加一：之前的请求、预览结果作废。 */
let fileGen = 0
let loadSeq = 0

const current = computed(() => snapshots.value?.[snapshots.value.length - 1] ?? null)
const baseSid = computed(() => (current.value ? (current.value.base_snapshot_id ?? current.value.snapshot_id) : null))
const base = computed(() => snapshots.value?.find((s) => s.snapshot_id === baseSid.value) ?? current.value)
/** 当前版本的参数（打开时、保存后）。 */
const initial = ref<EditSettings>({})
const settings = ref<EditSettings>({})
const dirty = computed(() => loadState.value === 'ready' && !sameSettings(settings.value, initial.value))

const tab = ref<'adjust' | 'versions'>('adjust')
const cropping = ref(false)
/** 框选擦除（M13，和框选裁剪互斥）。 */
const erasing = ref(false)
/** 新框的方式（还没有框时选的裁掉 / 涂白）。 */
const cropMode = ref<CropMode>('cut')
/** 预览里在看哪一版（版本页签点的）；null 是调整后的效果。 */
const viewSid = ref<string | null>(null)
const spaceHeld = ref(false)

/** 方向、纠斜的写法：弯曲矫正的网格是在哪个方向、纠斜角度上测的（M14）。 */
function geomKey(s: EditSettings): string {
  return JSON.stringify([s.rotate ?? 0, s.deskew?.angle ?? 0])
}
/** 现在的弯曲矫正网格是按哪个 geomKey 测的（读进来的参数按它自己的）；没开为 null。 */
const dewarpBasis = ref<string | null>(null)
/** 开着弯曲矫正、方向或纠斜变了：网格对不上了，要重测（重测完之前不取预览、不能保存）。 */
const dewarpStale = computed(() => !!settings.value.dewarp && dewarpBasis.value !== geomKey(settings.value))

function clone(s: EditSettings): EditSettings {
  return JSON.parse(JSON.stringify(s)) as EditSettings
}

function resetFile() {
  fileGen++
  pending.clear()
  if (adjustTimer) clearTimeout(adjustTimer)
  adjustTimer = null
  if (dewarpTimer) clearTimeout(dewarpTimer)
  dewarpTimer = null
  dewarpBasis.value = null
  snapshots.value = null
  placement.value = null
  initial.value = {}
  settings.value = {}
  adjust.value = null
  adjustError.value = null
  original.value = null
  originalError.value = null
  version.value = null
  versionError.value = null
  viewSid.value = null
  cropping.value = false
  erasing.value = false
  cropMode.value = 'cut'
  spaceHeld.value = false
  tab.value = 'adjust'
  detecting.value = null
  autoNote.orient = null
  autoNote.deskew = null
  autoNote.dewarp = null
  autoNote.erase = null
  autoNote.crop = null
  Object.assign(levels, { despeckle: 'medium', whiten: 'medium', sharpen: 'small' })
  binMode.value = 'auto'
  manualThreshold.value = DEFAULT_THRESHOLD
  lastThreshold.value = null
  Object.assign(save, { state: 'idle', phase: null, sent: 0, size: 0, message: null, tone: 'info', conflict: false })
}

/** 载入一页（参数换成当前版本的）。keep：同一页刷新（保存、恢复之后），预览先留着。 */
async function loadFile(fid: string | null, opts: { keep?: boolean } = {}) {
  if (!opts.keep) {
    resetFile()
    fileId.value = fid
    loadState.value = fid ? 'loading' : 'idle'
    loadError.value = null
  }
  if (!fid) return
  const my = ++loadSeq
  const gen = fileGen
  const oldBase = baseSid.value
  try {
    const [snaps, cat] = await Promise.all([
      getFileSnapshots(fid, HANDLE_ALL),
      // 只用来说"在锁定的件里"，取不到就不说。
      getFileCatalog(fid, HANDLE_ALL).then(
        (r) => r.placement,
        () => null,
      ),
    ])
    if (my !== loadSeq || gen !== fileGen) return
    snapshots.value = snaps.snapshots
    placement.value = cat
    initial.value = normalizeSettings(current.value?.edit_ops?.settings)
    // 保存之后也换成壳规整、server 存下的那一份（和刚才的一样时预览不用重取）。
    settings.value = clone(initial.value)
    // 读进来的网格就是按这一版的方向、纠斜测的。
    dewarpBasis.value = initial.value.dewarp ? geomKey(initial.value) : null
    cropping.value = false
    erasing.value = false
    loadState.value = 'ready'
    loadError.value = null
    if (baseSid.value !== oldBase || !original.value) {
      original.value = null
      requestOriginal()
    }
  } catch (e) {
    if (my !== loadSeq || gen !== fileGen) return
    if (!opts.keep) {
      loadState.value = 'error'
      loadError.value = isApiError(e, 'not_found') ? '这一页已不存在（可能刚被删除）' : errorMessage(e)
    } else toastOpError(e, `刷新这一页失败：${errorMessage(e)}`)
  }
}

// ---------- 预览 ----------

type Kind = 'original' | 'version' | 'adjust'
interface Job {
  kind: Kind
  gen: number
  args: PreviewArgs
  key: string
  rotate: number
}
interface Shown {
  preview: EditPreview
  key: string
  beforeCrop: boolean
  rotate: number
}

/** 调整后的效果（框选时是裁剪之前的）。 */
const adjust = ref<Shown | null>(null)
const adjustError = ref<string | null>(null)
/** 原图（不加调整）。 */
const original = ref<EditPreview | null>(null)
const originalError = ref<string | null>(null)
/** 版本页签点的那一版。 */
const version = ref<{ sid: string; preview: EditPreview } | null>(null)
const versionError = ref<string | null>(null)

const pending = new Map<Kind, Job>()
let pumping = false

/** 一个接一个发：先原图、再版本、最后调整（同一种只留最新的）。 */
async function pump() {
  if (pumping) return
  pumping = true
  try {
    for (;;) {
      const job = pending.get('original') ?? pending.get('version') ?? pending.get('adjust')
      if (!job) break
      pending.delete(job.kind)
      if (job.gen !== fileGen) continue
      try {
        const p = await previewEdit(job.args)
        if (job.gen !== fileGen) continue
        if (job.kind === 'adjust') {
          adjust.value = { preview: p, key: job.key, beforeCrop: !!job.args.beforeCrop, rotate: job.rotate }
          adjustError.value = null
          if (!job.args.beforeCrop) lastThreshold.value = { key: job.key, value: p.binarize_threshold ?? null }
        } else if (job.kind === 'original') {
          original.value = p
          originalError.value = null
        } else {
          version.value = { sid: job.args.snapshotId, preview: p }
          versionError.value = null
        }
      } catch (e) {
        if (job.gen !== fileGen || shellErrorCode(e) === 'superseded') continue
        // 客户端没有三个清理项：退回这一页原来的（重新取预览），不报错。
        if (job.kind === 'adjust' && noteCleanupUnsupported(e) && revertCleanup()) continue
        const text = editShellErrorText(e)
        if (job.kind === 'adjust') adjustError.value = text
        else if (job.kind === 'original') originalError.value = text
        else versionError.value = text
      }
    }
  } finally {
    pumping = false
  }
}

function enqueue(kind: Kind, args: PreviewArgs, key: string, rotate = 0) {
  pending.set(kind, { kind, gen: fileGen, args, key, rotate })
  void pump()
}

function requestOriginal() {
  const fid = fileId.value
  const sid = baseSid.value
  if (!fid || !sid || pending.has('original')) return
  enqueue('original', { fileId: fid, snapshotId: sid, settings: {} }, sid)
}

function requestVersion(sid: string) {
  const fid = fileId.value
  if (!fid) return
  if (version.value?.sid === sid) return
  versionError.value = null
  enqueue('version', { fileId: fid, snapshotId: sid, settings: {} }, sid)
}

/** 正在框选（裁剪或擦除）：预览停在擦除、裁剪之前。 */
const framing = computed(() => cropping.value || erasing.value)

/** 调整预览要的参数：框选时停在擦除、裁剪之前（框不影响画面，去掉；框选裁剪、擦除之间切换不用重取）。 */
function adjustArgs(): { args: PreviewArgs; key: string; rotate: number } | null {
  const fid = fileId.value
  const sid = baseSid.value
  // 弯曲矫正在重测：不按旧网格取（停在上一张预览，"正在更新预览"）。
  if (loadState.value !== 'ready' || !fid || !sid || dewarpStale.value) return null
  const f = framing.value
  const s = bridgeSettings(f ? { ...settings.value, crop: null, erase: null } : settings.value)
  const key = JSON.stringify([sid, s, f])
  return { args: { fileId: fid, snapshotId: sid, settings: s, ...(f ? { beforeCrop: true } : {}) }, key, rotate: settings.value.rotate ?? 0 }
}

const adjustKey = computed(() => adjustArgs()?.key ?? null)
/** 参数变了停这么久再取预览（拖滑块时只在停下后取）。 */
const ADJUST_SETTLE_MS = 200
let adjustTimer: ReturnType<typeof setTimeout> | null = null

watch(adjustKey, (k) => {
  if (adjustTimer) clearTimeout(adjustTimer)
  adjustTimer = null
  if (!k || k === adjust.value?.key) return
  // 刚打开（还没有预览）时马上取。
  const delay = adjust.value ? ADJUST_SETTLE_MS : 0
  adjustTimer = setTimeout(() => {
    adjustTimer = null
    const a = adjustArgs()
    if (a && a.key !== adjust.value?.key) enqueue('adjust', a.args, a.key, a.rotate)
  }, delay)
})

/** 预览里现在显示的是什么。 */
const showing = computed<'original' | 'version' | 'adjust'>(() => (spaceHeld.value ? 'original' : viewSid.value ? 'version' : 'adjust'))
const shownPreview = computed<EditPreview | null>(() => {
  if (showing.value === 'original') return original.value
  if (showing.value === 'version') return version.value?.sid === viewSid.value ? version.value!.preview : null
  return adjust.value?.preview ?? null
})
const shownError = computed(() =>
  showing.value === 'original' ? originalError.value : showing.value === 'version' ? versionError.value : adjustError.value,
)
/** 预览在更新（参数变了、新预览还没到）。 */
const previewStale = computed(() => {
  if (showing.value === 'original') return !original.value
  if (showing.value === 'version') return version.value?.sid !== viewSid.value
  return dewarpStale.value || (!!adjustKey.value && adjustKey.value !== adjust.value?.key)
})
const previewState = computed(() => (shownError.value && previewStale.value ? 'error' : previewStale.value ? 'loading' : 'ready'))

// ---------- 裁剪框（预览像素 ↔ 全尺寸像素） ----------

/** 现在的预览能用来框选：裁剪之前的、旋转和现在的参数一样。 */
const cropPreview = computed(() => {
  const a = adjust.value
  if (!cropping.value || showing.value !== 'adjust' || !a?.beforeCrop || a.rotate !== (settings.value.rotate ?? 0)) return null
  return a.preview
})

const stageCrop = computed<StageRect | null>(() => {
  const p = cropPreview.value
  const c = settings.value.crop
  if (!p || !c) return null
  const kx = p.width / p.full_width
  const ky = p.height / p.full_height
  return { x: c.x * kx, y: c.y * ky, w: c.w * kx, h: c.h * ky }
})

/** 预览像素的框 → 全尺寸像素（夹在图内、至少 1 像素）。 */
function toFull(r: StageRect, p: EditPreview): { x: number; y: number; w: number; h: number } {
  const kx = p.full_width / p.width
  const ky = p.full_height / p.height
  const x = Math.max(0, Math.min(p.full_width - 1, Math.round(r.x * kx)))
  const y = Math.max(0, Math.min(p.full_height - 1, Math.round(r.y * ky)))
  const w = Math.max(1, Math.min(p.full_width - x, Math.round(r.w * kx)))
  const h = Math.max(1, Math.min(p.full_height - y, Math.round(r.h * ky)))
  return { x, y, w, h }
}

function onStageCrop(r: StageRect) {
  const p = cropPreview.value
  if (!p) return
  settings.value = { ...settings.value, crop: { ...toFull(r, p), mode: settings.value.crop?.mode ?? cropMode.value } }
}

// ---------- 擦除框（M13；坐标系同裁剪框） ----------

/** 现在的预览能用来框选擦除：擦除、裁剪之前的，旋转和现在的参数一样。 */
const erasePreview = computed(() => {
  const a = adjust.value
  if (!erasing.value || showing.value !== 'adjust' || !a?.beforeCrop || a.rotate !== (settings.value.rotate ?? 0)) return null
  return a.preview
})

const stageBoxes = computed<(StageRect & { auto?: boolean })[]>(() => {
  const p = erasePreview.value
  if (!p) return []
  const kx = p.width / p.full_width
  const ky = p.height / p.full_height
  return (settings.value.erase ?? []).map((b) => ({ x: b.x * kx, y: b.y * ky, w: b.w * kx, h: b.h * ky, ...(b.auto ? { auto: true } : {}) }))
})

const eraseCount = computed(() => settings.value.erase?.length ?? 0)

function setErase(list: EraseBox[]) {
  settings.value = { ...settings.value, erase: list.length ? list : null }
  viewSid.value = null
}

function onAddBox(r: StageRect) {
  const p = erasePreview.value
  if (!p || !editable.value) return
  const list = settings.value.erase ?? []
  if (list.length >= ERASE_MAX) {
    setNote('erase', `最多 ${ERASE_MAX} 个框，已经满了：删掉几个再框`, 'warn')
    return
  }
  setErase([...list, toFull(r, p)])
}

/** 移动、调整一个框：找装订孔的框调过就算手动的。 */
function onUpdateBox(i: number, r: StageRect) {
  const p = erasePreview.value
  const list = [...(settings.value.erase ?? [])]
  if (!p || !editable.value || !list[i]) return
  list[i] = toFull(r, p)
  setErase(list)
}

function onRemoveBox(i: number) {
  const list = [...(settings.value.erase ?? [])]
  if (!editable.value || !list[i]) return
  list.splice(i, 1)
  setErase(list)
}

/** 旋转 rotate 度之后（纠斜不改尺寸）的全尺寸：有同样旋转的预览就用它的，否则按原图的宽高算。 */
function fullSize(rotate: number): { w: number; h: number } | null {
  const a = adjust.value
  if (a && a.rotate === rotate) return { w: a.preview.full_width, h: a.preview.full_height }
  const b = base.value
  if (b?.width_px && b.height_px) return rotatedSize(b.width_px, b.height_px, rotate)
  return null
}

// ---------- 调整 ----------

const busy = computed(() => save.state === 'saving' || !!restoring.value)
/** 能改参数：没在保存、恢复、自动测。 */
const editable = computed(() => loadState.value === 'ready' && !busy.value && !save.conflict && !detecting.value)

function rotateBy(delta: number) {
  if (!editable.value) return
  const s = settings.value
  const old = s.rotate ?? 0
  const next = (((old + delta) % 360) + 360) % 360
  // 裁剪框、擦除框跟着转（不知道转之前的尺寸时去掉）。
  const size = s.crop || s.erase?.length ? fullSize(old) : null
  const crop = s.crop && size ? rotateBox(s.crop, size.w, size.h, delta) : null
  const erase = s.erase?.length && size ? s.erase.map((b) => rotateBox(b, size.w, size.h, delta)) : null
  const out: EditSettings = { ...s, crop, erase }
  if (next) out.rotate = next as EditRotate
  else delete out.rotate
  settings.value = out
  viewSid.value = null
}

const deskewAngle = computed<number>({
  get: () => settings.value.deskew?.angle ?? 0,
  set: (v) => {
    const a = roundAngle(Number(v) || 0)
    settings.value = { ...settings.value, deskew: a === 0 ? null : { angle: a } }
    viewSid.value = null
  },
})

function nudgeDeskew(d: number) {
  if (editable.value) deskewAngle.value = deskewAngle.value + d
}

function toggleCrop() {
  if (!editable.value) return
  cropping.value = !cropping.value
  if (cropping.value) erasing.value = false
  viewSid.value = null
}

function toggleErase() {
  if (!editable.value) return
  erasing.value = !erasing.value
  if (erasing.value) cropping.value = false
  viewSid.value = null
}

function clearErase() {
  if (!editable.value) return
  setErase([])
}

function clearCrop() {
  if (!editable.value) return
  settings.value = { ...settings.value, crop: null }
}

function setCropMode(m: CropMode) {
  if (!editable.value) return
  cropMode.value = m
  const c = settings.value.crop
  if (c && c.mode !== m) settings.value = { ...settings.value, crop: { ...c, mode: m } }
}

watch(
  () => settings.value.crop?.mode,
  (m) => {
    if (m) cropMode.value = m
  },
)

// ---------- 自动（M12-4） ----------

/** 正在测哪一项（弯曲矫正自动重测时也是 dewarp）。 */
const detecting = ref<DetectItem | null>(null)
/** 能点找黑边、装订孔、弯曲矫正的"自动"：能改参数、弯曲矫正不在等重测（这几项要在矫正后的图上测）。 */
const detectable = computed(() => editable.value && !dewarpStale.value)
type NoteItem = 'orient' | 'deskew' | 'dewarp' | 'erase' | 'crop'
interface AutoNote {
  text: string
  tone: 'info' | 'warn' | 'error'
  /** 测的时候的参数：参数又变了（手动拖、框选、旋转）就不再显示。 */
  key: string
}
const autoNote = reactive<Record<NoteItem, AutoNote | null>>({ orient: null, deskew: null, dewarp: null, erase: null, crop: null })

function noteKey(item: NoteItem, s: EditSettings): string {
  const c = s.crop
  switch (item) {
    case 'orient':
      return JSON.stringify([s.rotate ?? 0])
    case 'deskew':
      return JSON.stringify([s.rotate ?? 0, s.deskew ?? null])
    case 'dewarp':
      return JSON.stringify([s.rotate ?? 0, s.deskew?.angle ?? 0, s.dewarp ?? null])
    case 'erase':
      return JSON.stringify([s.rotate ?? 0, s.deskew?.angle ?? 0, (s.erase ?? []).map((b) => [b.x, b.y, b.w, b.h])])
    default:
      return JSON.stringify([s.rotate ?? 0, s.deskew?.angle ?? 0, c ? [c.x, c.y, c.w, c.h] : null])
  }
}

function setNote(item: NoteItem, text: string, tone: AutoNote['tone']) {
  autoNote[item] = { text, tone, key: noteKey(item, settings.value) }
}

function shownNote(item: NoteItem) {
  const n = autoNote[item]
  return n?.key === noteKey(item, settings.value) ? n : null
}
const orientNote = computed(() => shownNote('orient'))
const deskewNote = computed(() => shownNote('deskew'))
const dewarpNote = computed(() => shownNote('dewarp'))
const eraseNote = computed(() => shownNote('erase'))
const cropNote = computed(() => shownNote('crop'))

function detectErrorText(e: unknown): string {
  if (isShellError(e) && e.kind === 'unsupported') return '这个版本的客户端没有自动检测，请升级客户端'
  return editShellErrorText(e)
}

/**
 * 自动测：壳只用 rotate、deskew、dewarp（找黑边、装订孔在弯曲矫正之后的图上找）。测的项和提示的项一样（holes 的提示在 erase 上）。
 * 弯曲矫正等重测时不测找黑边、装订孔、弯曲矫正（按钮也禁用）。
 */
async function runDetect(item: DetectItem) {
  const noteItem: NoteItem = item === 'holes' ? 'erase' : item
  const fid = fileId.value
  const sid = baseSid.value
  if (!editable.value || !fid || !sid || detecting.value) return null
  if (item !== 'orient' && item !== 'deskew' && dewarpStale.value) return null
  const gen = fileGen
  const s = settings.value
  detecting.value = item
  try {
    const r = await detectEdit({
      fileId: fid,
      snapshotId: sid,
      settings: bridgeSettings({ rotate: s.rotate, deskew: s.deskew, dewarp: s.dewarp }),
      detect: [item],
    })
    return gen === fileGen ? r : null
  } catch (e) {
    if (gen === fileGen) setNote(noteItem, detectErrorText(e), 'error')
    return null
  } finally {
    if (gen === fileGen) detecting.value = null
  }
}

/** 自动转正（M13）：壳给的是这一页应该的 rotate，和现在的不同就按差值转（框跟着转）。 */
async function autoOrient() {
  const r = await runDetect('orient')
  if (!r) return
  const want = r.orient?.rotate
  if (want == null) {
    setNote('orient', '测不出方向（空白页、照片、以表格为主、竖排的测不出），可以手动转', 'warn')
    return
  }
  const delta = (((want - (settings.value.rotate ?? 0)) % 360) + 360) % 360
  viewSid.value = null
  if (!delta) {
    setNote('orient', '方向是正的，不用转', 'info')
    return
  }
  rotateBy(delta)
  setNote('orient', `已自动转正（${turnText(delta)}）`, 'info')
}

async function autoDeskew() {
  const r = await runDetect('deskew')
  if (!r) return
  const a = r.deskew?.angle
  if (a == null) {
    setNote('deskew', '测不出倾斜角度（空白页、照片、没有成行的字），可以手动拖', 'warn')
    return
  }
  viewSid.value = null
  if (Math.abs(a) < DESKEW_MIN) {
    settings.value = { ...settings.value, deskew: null }
    setNote('deskew', `已经是正的（测出 ${angleText(roundAngle(a))}），不用纠斜`, 'info')
    return
  }
  const angle = roundAngle(a)
  settings.value = { ...settings.value, deskew: { angle, auto: true } }
  setNote('deskew', `自动测出 ${angleText(angle)}，可以再拖`, 'info')
}

// ---------- 弯曲矫正（M14） ----------

/** "自动"：拿到网格就开上；测不出（没有弯的行、行本来就直）提示，原来的不动。 */
async function autoDewarp() {
  const s = settings.value
  const basis = geomKey(s)
  const r = await runDetect('dewarp')
  if (!r) return
  const grid = r.dewarp?.grid ? normalizeDewarp(r.dewarp.grid) : null
  viewSid.value = null
  if (!grid) {
    setNote('dewarp', settings.value.dewarp ? '没找到弯曲的文字行，原来的矫正不变' : '没找到弯曲的文字行，不用矫正', 'warn')
    return
  }
  settings.value = { ...settings.value, dewarp: grid }
  dewarpBasis.value = basis
}

function clearDewarp() {
  if (!editable.value) return
  settings.value = { ...settings.value, dewarp: null }
  dewarpBasis.value = null
  viewSid.value = null
}

/** 方向、纠斜停下这么久再重测（拖纠斜滑块时只在停下后测）。 */
const DEWARP_SETTLE_MS = 300
let dewarpTimer: ReturnType<typeof setTimeout> | null = null

function scheduleRedetect(delay = DEWARP_SETTLE_MS) {
  if (dewarpTimer) clearTimeout(dewarpTimer)
  dewarpTimer = setTimeout(() => {
    dewarpTimer = null
    void redetectDewarp()
  }, delay)
}

/** 网格对不上了（转了方向、改了纠斜）：按现在的方向、纠斜重测一次，测出就换上，测不出、出错就关掉。 */
async function redetectDewarp() {
  const fid = fileId.value
  const sid = baseSid.value
  // 别的检测、保存占着：等它完了（下面的 watch 再排）。
  if (!dewarpStale.value || !fid || !sid || detecting.value || busy.value || save.conflict || loadState.value !== 'ready') return
  const gen = fileGen
  const s = settings.value
  const key = geomKey(s)
  const old = dewarpBasis.value ? (JSON.parse(dewarpBasis.value) as [number, number]) : null
  const what = !old || old[0] !== (s.rotate ?? 0) ? '转了方向' : '改了纠斜'
  const off = (text: string, tone: AutoNote['tone']) => {
    settings.value = { ...settings.value, dewarp: null }
    dewarpBasis.value = null
    setNote('dewarp', text, tone)
  }
  detecting.value = 'dewarp'
  try {
    const r = await detectEdit({ fileId: fid, snapshotId: sid, settings: bridgeSettings({ rotate: s.rotate, deskew: s.deskew }), detect: ['dewarp'] })
    // 测的时候不能改参数（editable 为 false），换了页、关了窗就不要了。
    if (gen !== fileGen || !settings.value.dewarp || geomKey(settings.value) !== key) return
    const grid = r.dewarp?.grid ? normalizeDewarp(r.dewarp.grid) : null
    if (!grid) {
      off(`${what}，弯曲矫正测不出，已关掉`, 'warn')
      return
    }
    settings.value = { ...settings.value, dewarp: grid }
    dewarpBasis.value = key
    setNote('dewarp', `${what}，弯曲矫正已重测`, 'info')
  } catch (e) {
    if (gen !== fileGen || !settings.value.dewarp || geomKey(settings.value) !== key) return
    off(`${what}，弯曲矫正没能重测，已关掉：${detectErrorText(e)}`, 'error')
  } finally {
    if (gen === fileGen) detecting.value = null
  }
}

async function autoCrop() {
  const r = await runDetect('crop')
  if (!r) return
  if (!r.crop) {
    setNote('crop', '没找到黑边（纸边外没有明显的深色边），裁剪不变', 'warn')
    return
  }
  const { x, y, w, h } = r.crop
  viewSid.value = null
  settings.value = { ...settings.value, crop: { x, y, w, h, mode: settings.value.crop?.mode ?? cropMode.value, auto: true } }
  setNote('crop', `自动框住纸面 ${w}×${h}，可以再框选调整`, 'info')
}

/** 找装订孔（M13）：找到的换掉 auto 的框、手动的保留，进入擦除模式让人看、删不对的。 */
async function findHoles() {
  const r = await runDetect('holes')
  if (!r) return
  const holes = r.holes ?? []
  if (!holes.length) {
    setNote('erase', '没找到装订孔（靠近纸边、排成一排的圆孔），擦除不变', 'warn')
    return
  }
  const manual = (settings.value.erase ?? []).filter((b) => !b.auto)
  const room = Math.max(0, ERASE_MAX - manual.length)
  const found = holes.slice(0, room).map(({ x, y, w, h }) => ({ x, y, w, h, auto: true }))
  setErase([...manual, ...found])
  cropping.value = false
  erasing.value = true
  const dropped = holes.length - found.length
  setNote(
    'erase',
    dropped
      ? `找到 ${holes.length} 个装订孔：框满 ${ERASE_MAX} 个，多出的 ${dropped} 个没框`
      : `找到 ${holes.length} 个装订孔，已框出，不对的可以删掉`,
    dropped ? 'warn' : 'info',
  )
}

// ---------- 清理：去噪点、背景白化、二值化（M12-5） ----------

/** 三项能改：能改参数、客户端有这三项。 */
const cleanEditable = computed(() => editable.value && !cleanupUnsupported.value)
/** 有档的几项：去噪点、背景白化（M12-5）、锐化（M14，在颜色一组里）。 */
type LevelOp = 'despeckle' | 'whiten' | 'sharpen'
/** 开关打开时用的档（选过的记住）；锐化默认小。 */
const levels = reactive<Record<LevelOp, CleanLevel>>({ despeckle: 'medium', whiten: 'medium', sharpen: 'small' })
/** 这一项能改：锐化是 M14 加的，不跟着"客户端没有清理三项"禁用。 */
function levelEditable(op: LevelOp): boolean {
  return op === 'sharpen' ? editable.value : cleanEditable.value
}
const DEFAULT_THRESHOLD = 128
const binMode = ref<'auto' | 'manual'>('auto')
/** 手动的阈值（切到手动时从自动算出来的阈值开始）。 */
const manualThreshold = ref(DEFAULT_THRESHOLD)
/** 最近一次不是框选时的调整预览：哪组参数、二值化实际用的阈值。 */
const lastThreshold = ref<{ key: string; value: number | null } | null>(null)

function toggleLevel(op: LevelOp) {
  if (!levelEditable(op)) return
  settings.value = { ...settings.value, [op]: settings.value[op] ? null : levels[op] }
  viewSid.value = null
}

function pickLevel(op: LevelOp, lv: CleanLevel) {
  if (!levelEditable(op)) return
  levels[op] = lv
  settings.value = { ...settings.value, [op]: lv }
  viewSid.value = null
}

function toggleBinarize() {
  if (!cleanEditable.value) return
  const on = !!settings.value.binarize
  settings.value = { ...settings.value, binarize: on ? null : { threshold: binMode.value === 'manual' ? manualThreshold.value : 0 } }
  viewSid.value = null
}

function setBinarizeMode(m: 'auto' | 'manual') {
  if (!cleanEditable.value) return
  if (m === 'manual' && binMode.value === 'auto' && autoThreshold.value != null) manualThreshold.value = autoThreshold.value
  binMode.value = m
  settings.value = { ...settings.value, binarize: { threshold: m === 'auto' ? 0 : manualThreshold.value } }
  viewSid.value = null
}

/** 手动阈值的滑块：拖动时只改参数，停下后才刷新预览（同纠斜）。 */
const thresholdValue = computed<number>({
  get: () => settings.value.binarize?.threshold || manualThreshold.value,
  set: (v) => {
    const t = clampThreshold(Number(v) || manualThreshold.value)
    manualThreshold.value = t
    binMode.value = 'manual'
    settings.value = { ...settings.value, binarize: { threshold: t } }
    viewSid.value = null
  },
})

/** 自动阈值：预览按现在的参数算出来的（还没算出来为 null）。 */
const autoThreshold = computed(() => {
  const sid = baseSid.value
  if (!sid || settings.value.binarize?.threshold !== 0) return null
  const key = JSON.stringify([sid, bridgeSettings(settings.value), false])
  return lastThreshold.value?.key === key ? lastThreshold.value.value : null
})

// 换一页、保存后读进来的参数：开关打开时用的档、二值化的方式跟着它。
watch(
  [() => settings.value.despeckle, () => settings.value.whiten, () => settings.value.sharpen, () => settings.value.binarize?.threshold],
  ([ds, wh, sh, t]) => {
    if (ds) levels.despeckle = ds
    if (wh) levels.whiten = wh
    if (sh) levels.sharpen = sh
    if (t == null) return
    binMode.value = t === 0 ? 'auto' : 'manual'
    if (t > 0) manualThreshold.value = t
  },
)

/** 客户端没有三个清理项：退回这一页原来的。原来就有（新客户端修过的页）时不动，返回 false（照常报错）。 */
function revertCleanup(): boolean {
  const i = initial.value
  const s = settings.value
  if ((s.despeckle ?? null) === (i.despeckle ?? null) && (s.whiten ?? null) === (i.whiten ?? null) && (s.binarize?.threshold ?? null) === (i.binarize?.threshold ?? null)) {
    return false
  }
  settings.value = { ...s, despeckle: i.despeckle ?? null, whiten: i.whiten ?? null, binarize: i.binarize ? { ...i.binarize } : null }
  adjustError.value = null
  return true
}

/** 书脊阴影（M14，清理一组的第一项）。 */
function toggleSpine() {
  if (!editable.value) return
  settings.value = { ...settings.value, spine: settings.value.spine ? null : true }
  viewSid.value = null
}

// ---------- 颜色：亮度、对比度、灰度（M13）、锐化（M14，档在上面的 levels 里；二值化在上面） ----------

function setAdjust(k: keyof EditAdjust, v: number) {
  const cur = settings.value.adjust ?? { brightness: 0, contrast: 0 }
  const next = { ...cur, [k]: clampAdjust(v) }
  settings.value = { ...settings.value, adjust: next.brightness || next.contrast ? next : null }
  viewSid.value = null
}

/** 亮度、对比度的滑块：拖动时只改参数，停下后才刷新预览（同纠斜）。 */
const brightness = computed<number>({
  get: () => settings.value.adjust?.brightness ?? 0,
  set: (v) => setAdjust('brightness', Number(v)),
})
const contrast = computed<number>({
  get: () => settings.value.adjust?.contrast ?? 0,
  set: (v) => setAdjust('contrast', Number(v)),
})
const adjustModels = { brightness, contrast }

/** 原图不是彩色的（灰度、黑白）：灰度开不开一样，禁用（已经开着的可以关）。 */
const baseNotColor = computed(() => base.value?.color_mode === 'gray' || base.value?.color_mode === 'bw')

function toggleGray() {
  if (!editable.value || (baseNotColor.value && !settings.value.grayscale)) return
  settings.value = { ...settings.value, grayscale: settings.value.grayscale ? null : true }
  viewSid.value = null
}

/** 保存后的尺寸：裁掉时是框的大小，否则是旋转、纠斜之后的全尺寸。 */
const outputSize = computed(() => {
  const c = settings.value.crop
  if (c && c.mode === 'cut') return { w: c.w, h: c.h }
  return fullSize(settings.value.rotate ?? 0)
})

// ---------- 保存后会怎样 ----------

const nextVersion = computed(() => (current.value ? current.value.version_no + 1 : null))
const summary = computed(() => settingsSummary(settings.value))
/** 格式、DPI 取调整预览的结果（和参数里的裁剪无关）。 */
const outInfo = computed(() => adjust.value?.preview ?? null)

/** 上次驳回它的审核人（当前版本审过的结果，或最近一次驳回）。 */
const rejecter = computed(() => {
  const list = snapshots.value ?? []
  let best: SnapshotItem | null = null
  for (const s of list) {
    if (s.review?.result === 'rejected' && (!best || s.review.reviewed_at > best.review!.reviewed_at)) best = s
  }
  return best?.review?.reviewer_name ?? null
})

/** 最近审过的那一版（"审的是 v2"）。 */
const reviewedVersion = computed(() => {
  let best: SnapshotItem | null = null
  for (const s of snapshots.value ?? []) {
    if (s.review && (!best || s.review.reviewed_at > best.review!.reviewed_at)) best = s
  }
  return best?.version_no ?? null
})

function reviewAfterText(): string {
  const st = reviewStatus.value
  const round = reviewRound.value
  const n = nextVersion.value
  switch (st) {
    case 'rejected': {
      const r = round ? `（第 ${round + 1} 轮）` : ''
      return rejecter.value ? `保存后会回到 ${rejecter.value} 那里重新审核${r}` : `保存后回去重新审核${r}，分给上次驳回它的审核人`
    }
    case 'pending':
      return '待审，不变（正在审的人会看到新版本）'
    case 'unassigned':
      return '待分配，不变'
    case 'approved':
      return `已通过，不变；审核信息会写"审的是 v${reviewedVersion.value ?? current.value?.version_no ?? '?'}，当前 v${n ?? '?'}"`
    default:
      return ''
  }
}

const lockText = computed(() => {
  const p = placement.value
  if (!p || p.item_status !== 'locked') return null
  return `在已锁定的件「${placementNo(p)}」里：件上会标"锁定后有新版本"`
})

// ---------- 保存 ----------

type SaveState = 'idle' | 'saving' | 'done' | 'failed'
const save = reactive({
  state: 'idle' as SaveState,
  phase: null as EditPhase | null,
  sent: 0,
  size: 0,
  message: null as string | null,
  tone: 'info' as 'info' | 'ok' | 'error',
  /** 这一页在打开之后有了新版本：要重新打开才能再存、再恢复。 */
  conflict: false,
})

const canSave = computed(() => editable.value && dirty.value && !dewarpStale.value)
const saveHint = computed(() => {
  if (loadState.value !== 'ready') return null
  if (save.conflict) return '请先重新打开这一页'
  if (!dirty.value) return '参数和当前版本一样，不用保存'
  if (dewarpStale.value) return '正在按新的方向、纠斜重测弯曲矫正，测完再保存'
  return null
})

watch(dirty, (d) => {
  // 保存成功的提示：又改了参数就收起。
  if (d && save.state === 'done') Object.assign(save, { state: 'idle', message: null })
})

/** server 的拒绝（壳原样交回的 error）→ ApiError：401、403 forbidden、426 走全局处理，和普通请求一样。 */
function apiErrorOf(fid: string, e: { status: number; code: string; message: string; details: unknown } | null): ApiError {
  const err = e ?? { status: 0, code: 'internal', message: '客户端没有返回结果', details: null }
  if (err.status > 0) {
    return failResponse(`/api/files/${fid}/edit`, err.status, JSON.stringify({ code: err.code, message: err.message, details: err.details }), {
      handle: HANDLE_ALL,
    })
  }
  return new ApiError(0, err.code || 'network', err.message || '无法连接服务器')
}

/** 保存、恢复失败的提示。conflict、连不上（不知道存没存上）都要重新打开。 */
function failText(err: ApiError): { text: string; reopen: boolean } {
  if (err.code === 'conflict') return { text: err.message || '这一页已经有新版本，请重新打开再修', reopen: true }
  if (err.status === 0) return { text: '无法连接服务器，不知道这次有没有保存上去：请重新打开这一页看看有没有新版本', reopen: true }
  if (err.code === 'not_found') return { text: '这一页已不存在（可能刚被删除）', reopen: false }
  if (err.status === 413) return { text: '修好的图太大，服务器不收（超过上传上限）', reopen: false }
  return { text: err.message, reopen: false }
}

async function doSave() {
  if (!canSave.value) return
  const fid = fileId.value
  const cur = current.value
  const sid = baseSid.value
  if (!fid || !cur || !sid) return
  const gen = fileGen
  Object.assign(save, { state: 'saving', phase: null, sent: 0, size: 0, message: null, tone: 'info' })
  try {
    const out = await saveEdit(
      { fileId: fid, snapshotId: sid, expectedVersionNo: cur.version_no, settings: bridgeSettings(settings.value) },
      (p) => {
        if (gen === fileGen) Object.assign(save, { phase: p.phase, sent: p.sent, size: p.size })
      },
    )
    if (gen !== fileGen) return
    if (out.result) {
      await onNewVersion(fid, out.result as unknown as EditResponse, 'edit')
      return
    }
    const f = failText(apiErrorOf(fid, out.error))
    Object.assign(save, { state: 'failed', message: f.text, tone: 'error', conflict: f.reopen })
  } catch (e) {
    if (gen !== fileGen) return
    noteCleanupUnsupported(e)
    Object.assign(save, { state: 'failed', message: editShellErrorText(e), tone: 'error' })
  }
}

/** 出了新版本：通知调用方、刷新封面；从审核台打开的关窗，否则留在这一页（参数换成新的当前版本的）。 */
async function onNewVersion(fid: string, res: EditResponse, kind: 'edit' | 'restore') {
  statusAfter.set(fid, { review_status: res.review_status, review_round: res.review_round })
  images.invalidate([fid])
  emit('saved', { fileId: fid, kind, result: res })
  const text = kind === 'edit' ? `已保存为新版本 v${res.version_no}` : `已恢复，新版本 v${res.version_no}`
  if (props.closeOnSave) {
    Object.assign(save, { state: 'idle', message: null })
    toast.success(text)
    open.value = false
    return
  }
  Object.assign(save, { state: 'done', message: text, tone: 'ok', phase: null })
  await loadFile(fid, { keep: true })
}

function reopen() {
  if (fileId.value) void loadFile(fileId.value)
}

const progressText = computed(() => {
  if (save.state !== 'saving') return ''
  if (!save.phase) return '正在准备…'
  const label = EDIT_PHASE_LABEL[save.phase]
  if (save.phase === 'uploading' && save.size > 0) return `${label} ${Math.min(100, Math.round((save.sent / save.size) * 100))}%`
  return `${label}…`
})
const progressPct = computed(() => {
  if (save.state !== 'saving' || !save.phase) return 0
  const order: EditPhase[] = ['downloading', 'decoding', 'rendering', 'cover', 'encoding', 'uploading']
  const i = order.indexOf(save.phase)
  const up = save.phase === 'uploading' && save.size > 0 ? save.sent / save.size : 0
  return Math.round(((i + up) / order.length) * 100)
})

// ---------- 恢复旧版本 ----------

const restoring = ref<string | null>(null)
const restoreAsk = reactive({ open: false, snap: null as SnapshotItem | null })

function askRestore(s: SnapshotItem) {
  if (busy.value || save.conflict) return
  restoreAsk.snap = s
  restoreAsk.open = true
}

const restoreText = computed(() => {
  const s = restoreAsk.snap
  if (!s) return ''
  const parts = [`会再加一个新版本 v${nextVersion.value ?? '?'}，内容和 v${s.version_no} 一样（不复制图片），以后还可以再恢复。`]
  if (reviewStatus.value === 'rejected') {
    const r = reviewRound.value ? `（第 ${reviewRound.value + 1} 轮）` : ''
    parts.push(`这一页已驳回：恢复后会回去重新审核${r}${rejecter.value ? `，回到 ${rejecter.value} 那里` : ''}。`)
  }
  if (lockText.value) parts.push('所在的件已锁定，件上会标"锁定后有新版本"。')
  if (dirty.value) parts.push('没保存的调整会放弃。')
  return parts.join('')
})

async function doRestore() {
  const s = restoreAsk.snap
  const fid = fileId.value
  const cur = current.value
  if (!s || !fid || !cur || restoring.value) return
  const gen = fileGen
  restoring.value = s.snapshot_id
  try {
    const res = await restoreFile(fid, { snapshot_id: s.snapshot_id, expected_version_no: cur.version_no }, HANDLE_ALL)
    restoreAsk.open = false
    if (gen !== fileGen) return
    viewSid.value = null
    await onNewVersion(fid, res, 'restore')
  } catch (e) {
    restoreAsk.open = false
    if (gen !== fileGen) return
    if (isApiError(e, 'conflict')) {
      Object.assign(save, { state: 'failed', message: e.message, tone: 'error', conflict: true })
    } else if (isApiError(e, 'invalid_state')) {
      toast.info('这一版已经是当前版本了，已刷新')
      void loadFile(fid, { keep: true })
    } else if (isApiError(e, 'not_found')) {
      toast.error('这一页或这一版已不存在，已刷新')
      void loadFile(fid)
    } else toastOpError(e, errorMessage(e))
  } finally {
    restoring.value = null
  }
}

// ---------- 版本页签 ----------

function onViewVersion(sid: string) {
  if (viewSid.value === sid) {
    viewSid.value = null
    return
  }
  viewSid.value = sid
  cropping.value = false
  erasing.value = false
  requestVersion(sid)
}

watch(tab, (t) => {
  if (t === 'adjust') viewSid.value = null
  else {
    cropping.value = false
    erasing.value = false
  }
})

const viewing = computed(() => (viewSid.value ? (snapshots.value?.find((s) => s.snapshot_id === viewSid.value) ?? null) : null))

// ---------- 翻页、关窗（没保存的修改先确认） ----------

const discard = reactive({ open: false, title: '', action: null as null | (() => void) })

function guard(title: string, action: () => void) {
  if (busy.value) {
    toast.info('正在保存，等保存完再操作')
    return
  }
  if (dirty.value) {
    Object.assign(discard, { open: true, title, action })
    return
  }
  action()
}

function onDiscard() {
  const a = discard.action
  discard.open = false
  discard.action = null
  a?.()
}

function go(delta: number) {
  const i = index.value + delta
  const next = order.value[i]
  if (i < 0 || !next) return
  guard('放弃没保存的修改，去看别的页？', () => void loadFile(next.file_id))
}

function requestClose() {
  guard('放弃没保存的修改，关闭修图窗口？', () => {
    open.value = false
  })
}

// ---------- 键盘：按住空格看原图、Ctrl/⌘+S 保存 ----------

function holdOriginal(on: boolean) {
  spaceHeld.value = on && loadState.value === 'ready'
  if (spaceHeld.value && !original.value && !originalError.value) requestOriginal()
}

useEventListener(document, 'keydown', (e: KeyboardEvent) => {
  if (!open.value || restoreAsk.open || discard.open) return
  if ((e.ctrlKey || e.metaKey) && !e.altKey && (e.key === 's' || e.key === 'S' || e.code === 'KeyS')) {
    e.preventDefault()
    if (!e.repeat) void doSave()
    return
  }
  if (e.key === ' ' || e.code === 'Space') {
    const t = e.target as HTMLElement | null
    if (t && (t.tagName === 'TEXTAREA' || (t.tagName === 'INPUT' && (t as HTMLInputElement).type === 'text'))) return
    e.preventDefault()
    if (e.repeat) return
    holdOriginal(true)
    return
  }
  // 框选擦除时 Delete / Backspace 删掉选中的擦除框（M14）；焦点在输入框、滑块、下拉框里时不删。
  if ((e.key === 'Delete' || e.key === 'Backspace') && !e.ctrlKey && !e.metaKey && !e.altKey) {
    const t = e.target as HTMLElement | null
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) return
    const i = erasePreview.value ? (stageRef.value?.selectedBox() ?? null) : null
    if (i === null || !editable.value) return
    e.preventDefault()
    onRemoveBox(i)
  }
})
useEventListener(document, 'keyup', (e: KeyboardEvent) => {
  if (e.key === ' ' || e.code === 'Space') holdOriginal(false)
})
useEventListener(window, 'blur', () => holdOriginal(false))

// ---------- 缩放 ----------

const stageRef = ref<InstanceType<typeof EditStage> | null>(null)
const stageScale = ref(1)
/** 相对全尺寸的显示比例。 */
const zoomText = computed(() => {
  const p = shownPreview.value
  if (!p || !p.full_width) return '—'
  const fullW = showing.value === 'adjust' && !adjust.value?.beforeCrop && settings.value.crop?.mode === 'cut' ? settings.value.crop.w : p.full_width
  return `${Math.max(1, Math.round(((stageScale.value * p.width) / (fullW || p.width)) * 100))}%`
})

// ---------- 显示 ----------

const title = computed(() => {
  const t = target.value
  if (!t) return '修图'
  return t.page_no ? `第 ${t.page_no} 页 · ${t.file_name}` : t.file_name
})
const subtitle = computed(() => {
  const c = current.value
  if (!c) return ''
  const st = reviewStatus.value ? ` · ${reviewStatusOf(reviewStatus.value).label}` : ''
  return `当前 v${c.version_no} ${snapshotTypeLabel(c.snapshot_type)}${st}`
})

const statusLine = computed(() => {
  if (showing.value === 'original') {
    const b = base.value
    return b ? `原图 v${b.version_no} · ${b.width_px ?? '?'}×${b.height_px ?? '?'} · ${b.dpi != null ? `${b.dpi} dpi` : 'DPI 未知'} · ${colorModeLabel(b.color_mode)}` : '原图'
  }
  if (showing.value === 'version') {
    const v = viewing.value
    return v
      ? `v${v.version_no} ${snapshotTypeLabel(v.snapshot_type)} · ${v.width_px ?? '?'}×${v.height_px ?? '?'} · ${v.dpi != null ? `${v.dpi} dpi` : 'DPI 未知'} · ${colorModeLabel(v.color_mode)}`
      : ''
  }
  const o = outputSize.value
  const i = outInfo.value
  return [
    o ? `${o.w}×${o.h}` : '',
    i ? (i.dpi != null ? `${i.dpi} dpi` : 'DPI 未知') : '',
    i ? colorModeLabel(i.color_mode) : '',
  ]
    .filter(Boolean)
    .join(' · ')
})

const showingLabel = computed(() => {
  if (showing.value === 'original') return '原图（没有调整）'
  if (showing.value === 'version' && viewing.value) return `正在看 v${viewing.value.version_no}（${snapshotTypeLabel(viewing.value.snapshot_type)}）`
  if (cropping.value) return '框选裁剪：拖出要保留的范围'
  if (erasing.value) return '框选擦除：拖出要擦的地方，可以连续拖多个'
  return null
})

const after = computed(() => {
  const i = outInfo.value
  return {
    version: `新版本 v${nextVersion.value ?? '?'}（修图）：${summary.value}`,
    format: i
      ? [
          formatText(i.format, i.color_mode, base.value?.mime_type),
          // 彩色原图开了灰度：存成灰度（颜色取预览给的）。
          i.color_mode === 'gray' && base.value?.color_mode !== 'gray' ? '灰度' : '',
          i.dpi != null ? `DPI 保持 ${i.dpi}` : 'DPI 未知（原图没写）',
          outputSize.value ? `${outputSize.value.w}×${outputSize.value.h}` : '',
        ]
          .filter(Boolean)
          .join(' · ')
      : '正在取预览…',
    review: reviewAfterText(),
  }
})

// ---------- 弯曲矫正的自动重测（M14；放在这里：要用到上面的 busy、save） ----------

// 开着时方向、纠斜变了：停下 300 毫秒后重测（又变了就重新等）。
watch(
  () => (dewarpStale.value ? geomKey(settings.value) : null),
  (k) => {
    if (dewarpTimer) clearTimeout(dewarpTimer)
    dewarpTimer = null
    if (k) scheduleRedetect()
  },
)
// 当时别的检测、保存占着：它们完了再等一会儿测（自动转正、自动纠斜测完还要改参数）。
watch([detecting, busy], ([d, b]) => {
  if (!d && !b && dewarpStale.value && !dewarpTimer) scheduleRedetect()
})

// ---------- 打开、关上（放在最后：立即执行时要用到上面的变量） ----------

// 第一次打开时组件才渲染（调用方 v-if、异步加载），这时 open 已经是 true：立即执行一次。
watch(
  open,
  (v) => {
    if (v) {
      order.value = [...props.files]
      statusAfter.clear()
      void loadFile(props.fileId)
    } else {
      resetFile()
      fileId.value = null
      loadState.value = 'idle'
    }
  },
  { immediate: true },
)
</script>

<template>
  <DialogRoot :open="open" @update:open="(v) => (v ? (open = true) : requestClose())">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-50 bg-black/50" />
      <DialogContent
        class="fixed inset-3 z-50 flex flex-col overflow-hidden rounded-xl bg-[#2b2b29] text-[#eee] shadow-overlay outline-none"
        data-testid="image-edit"
        :data-file-id="fileId ?? undefined"
        :data-state="loadState"
        :data-version="current?.version_no"
        :data-dirty="dirty ? 'true' : undefined"
        :data-save="save.state"
        :data-preview="previewState"
        :data-showing="showing"
        @open-auto-focus.prevent
        @escape-key-down.prevent="requestClose()"
        @pointer-down-outside.prevent
        @interact-outside.prevent
      >
        <!-- 标题栏 -->
        <div class="flex h-12 shrink-0 items-center gap-2.5 bg-[#1f1f1d] px-3.5 text-sm">
          <DialogTitle class="min-w-0 truncate font-semibold" data-testid="edit-title">{{ title }}</DialogTitle>
          <DialogDescription class="shrink-0 text-xs text-[#a9a9a2]" data-testid="edit-subtitle">{{ subtitle }}</DialogDescription>
          <button
            type="button"
            class="edit-btn ghost"
            :disabled="index <= 0 || busy"
            data-testid="edit-prev"
            @click="go(-1)"
          >
            <ChevronLeftIcon class="size-4" />上一页
          </button>
          <button
            type="button"
            class="edit-btn ghost"
            :disabled="index < 0 || index >= order.length - 1 || busy"
            data-testid="edit-next"
            @click="go(1)"
          >
            下一页<ChevronRightIcon class="size-4" />
          </button>
          <span class="flex-1" />
          <button
            type="button"
            class="edit-btn"
            :class="{ on: spaceHeld }"
            :disabled="loadState !== 'ready'"
            title="按住空格（或按住这个按钮）看原图，松开回到调整后的效果"
            data-testid="edit-hold-original"
            @pointerdown.prevent="holdOriginal(true)"
            @pointerup="holdOriginal(false)"
            @pointerleave="holdOriginal(false)"
          >
            按住 <kbd class="edit-kbd">空格</kbd> 看原图
          </button>
          <button type="button" class="edit-btn ghost" :disabled="busy" data-testid="edit-close" @click="requestClose()">
            {{ dirty ? '放弃' : '关闭' }}
          </button>
          <button
            type="button"
            class="edit-btn pri"
            :disabled="!canSave"
            :title="saveHint ?? '从原图按全部参数生成，作为这一页的新版本'"
            data-testid="edit-save"
            @click="doSave()"
          >
            <LoaderCircleIcon v-if="save.state === 'saving'" class="size-3.5 animate-spin" />
            保存为新版本 <kbd class="edit-kbd pri">Ctrl S</kbd>
          </button>
        </div>

        <div class="flex min-h-0 flex-1">
          <!-- 左：预览 -->
          <section class="relative flex min-w-0 flex-1 flex-col">
            <div v-if="loadState === 'loading'" class="flex flex-1 items-center justify-center gap-2 text-sm text-[#a9a9a2]">
              <LoaderCircleIcon class="size-4 animate-spin" />正在取这一页的各个版本…
            </div>
            <div v-else-if="loadState === 'error'" class="flex flex-1 flex-col items-center justify-center gap-3 text-sm">
              <p class="text-red-300" data-testid="edit-load-error">{{ loadError }}</p>
              <button type="button" class="edit-btn" @click="reopen()">重试</button>
            </div>
            <template v-else-if="loadState === 'ready'">
              <EditStage
                ref="stageRef"
                :src="shownPreview?.url ?? null"
                :width="shownPreview?.width ?? 0"
                :height="shownPreview?.height ?? 0"
                :cropping="!!cropPreview"
                :crop="stageCrop"
                :erasing="!!erasePreview"
                :boxes="stageBoxes"
                @update:crop="onStageCrop"
                @add-box="onAddBox"
                @update-box="onUpdateBox"
                @remove-box="onRemoveBox"
                @scale="(s) => (stageScale = s)"
              >
                <div class="absolute top-3 left-3.5 flex items-center gap-1.5" @pointerdown.stop>
                  <button type="button" class="edit-btn" data-testid="edit-fit" @click="stageRef?.fit()">适合窗口</button>
                  <button type="button" class="edit-btn" title="缩小" data-testid="edit-zoom-out" @click="stageRef?.zoomOut()">
                    <MinusIcon class="size-3.5" />
                  </button>
                  <span class="w-12 text-center font-mono text-2xs text-[#ddd]" data-testid="edit-zoom">{{ zoomText }}</span>
                  <button type="button" class="edit-btn" title="放大" data-testid="edit-zoom-in" @click="stageRef?.zoomIn()">
                    <PlusIcon class="size-3.5" />
                  </button>
                </div>
                <div
                  v-if="showingLabel"
                  class="pointer-events-none absolute top-3 left-1/2 -translate-x-1/2 rounded-full bg-black/60 px-3 py-1 text-xs"
                  data-testid="edit-showing"
                >
                  {{ showingLabel }}
                </div>
                <div
                  v-if="previewState !== 'ready'"
                  class="pointer-events-none absolute right-3.5 top-3 flex items-center gap-1.5 rounded-full bg-black/60 px-3 py-1 text-xs"
                  :class="previewState === 'error' ? 'text-red-300' : 'text-[#ddd]'"
                  data-testid="edit-preview-state"
                >
                  <template v-if="previewState === 'error'">{{ shownError }}</template>
                  <template v-else><LoaderCircleIcon class="size-3.5 animate-spin" />正在更新预览…</template>
                </div>
              </EditStage>
              <div class="flex h-8 shrink-0 items-center gap-3 px-3.5 text-xs text-[#a9a9a2]" data-testid="edit-statusbar">
                <span class="font-mono">{{ statusLine }}</span>
                <span class="h-3 w-px bg-[#555]" />
                <span>调整中显示的是缩小预览，保存时用原图生成</span>
              </div>
            </template>
          </section>

          <!-- 右：调整、版本 -->
          <aside class="flex w-[320px] shrink-0 flex-col border-l border-[#111] bg-background text-foreground">
            <div class="flex shrink-0 gap-0.5 border-b px-3 pt-1" role="tablist">
              <button
                v-for="t in (['adjust', 'versions'] as const)"
                :key="t"
                type="button"
                role="tab"
                :aria-selected="tab === t"
                class="-mb-px border-b-2 px-2.5 py-2 text-sm"
                :class="tab === t ? 'border-foreground font-semibold text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'"
                data-testid="edit-tab"
                :data-tab="t"
                @click="tab = t"
              >
                {{ t === 'adjust' ? '调整' : `版本（${snapshots?.length ?? '…'}）` }}
              </button>
            </div>

            <div class="min-h-0 flex-1 overflow-y-auto p-3">
              <template v-if="loadState !== 'ready'">
                <p class="text-xs text-muted-foreground">{{ loadState === 'error' ? '' : '正在读取…' }}</p>
              </template>

              <!-- 调整 -->
              <template v-else-if="tab === 'adjust'">
                <div class="grp">
                  <h5>校正<span class="ml-1 font-normal text-muted-foreground">（按这个顺序生效）</span></h5>
                  <div class="row">
                    <span class="lab">旋转</span>
                    <button type="button" class="tool" :disabled="!editable" data-testid="edit-rotate-left" @click="rotateBy(270)">
                      <RotateCcwIcon class="size-3.5" />左转
                    </button>
                    <button type="button" class="tool" :disabled="!editable" data-testid="edit-rotate-right" @click="rotateBy(90)">
                      <RotateCwIcon class="size-3.5" />右转
                    </button>
                    <button type="button" class="tool" :disabled="!editable" data-testid="edit-rotate-180" @click="rotateBy(180)">180°</button>
                    <button
                      type="button"
                      class="tool"
                      :disabled="!editable"
                      title="看文字的方向，自动转正（倒置、横放的页）"
                      data-testid="edit-rotate-auto"
                      @click="autoOrient()"
                    >
                      <LoaderCircleIcon v-if="detecting === 'orient'" class="size-3.5 animate-spin" />自动
                    </button>
                  </div>
                  <p
                    v-if="orientNote"
                    class="hint -mt-0.5 mb-1 pl-10 leading-relaxed"
                    :class="{ 'text-warn': orientNote.tone === 'warn', 'text-destructive': orientNote.tone === 'error' }"
                    data-testid="edit-auto-note"
                    data-item="orient"
                    :data-tone="orientNote.tone"
                  >{{ orientNote.text }}</p>
                  <div class="row">
                    <span class="lab">纠斜</span>
                    <input
                      v-model.number="deskewAngle"
                      type="range"
                      :min="-DESKEW_MAX"
                      :max="DESKEW_MAX"
                      :step="DESKEW_STEP"
                      :disabled="!editable"
                      class="min-w-0 flex-1 accent-info"
                      aria-label="纠斜角度"
                      data-testid="edit-deskew"
                    />
                    <span class="w-12 text-right font-mono text-xs text-muted-foreground" title="正数顺时针" data-testid="edit-deskew-value">{{ angleText(deskewAngle) }}</span>
                  </div>
                  <div class="row">
                    <span class="lab" />
                    <button
                      type="button"
                      class="tool"
                      :disabled="!editable"
                      title="测文字行的倾斜，自动纠正"
                      data-testid="edit-deskew-auto"
                      @click="autoDeskew()"
                    >
                      <LoaderCircleIcon v-if="detecting === 'deskew'" class="size-3.5 animate-spin" />自动
                    </button>
                    <button type="button" class="tool" :disabled="!editable" title="逆时针 0.1°" @click="nudgeDeskew(-DESKEW_STEP)">−0.1°</button>
                    <button type="button" class="tool" :disabled="!editable" title="顺时针 0.1°" @click="nudgeDeskew(DESKEW_STEP)">+0.1°</button>
                    <button type="button" class="tool ghost" :disabled="!editable || !deskewAngle" data-testid="edit-deskew-reset" @click="deskewAngle = 0">归零</button>
                  </div>
                  <p
                    v-if="deskewNote"
                    class="hint -mt-0.5 mb-1 pl-10 leading-relaxed"
                    :class="{ 'text-warn': deskewNote.tone === 'warn', 'text-destructive': deskewNote.tone === 'error' }"
                    data-testid="edit-auto-note"
                    data-item="deskew"
                    :data-tone="deskewNote.tone"
                  >{{ deskewNote.text }}</p>
                  <div class="row">
                    <span class="lab">弯曲矫正</span>
                    <button
                      type="button"
                      class="tool"
                      :disabled="!detectable"
                      title="测文字行的弯曲，把弯的行拉直"
                      data-testid="edit-dewarp-auto"
                      @click="autoDewarp()"
                    >
                      <LoaderCircleIcon v-if="detecting === 'dewarp'" class="size-3.5 animate-spin" />自动
                    </button>
                    <span
                      v-if="settings.dewarp"
                      class="hint"
                      data-testid="edit-dewarp-status"
                      :data-state="dewarpStale ? 'redetecting' : 'on'"
                    >{{ dewarpStale ? '正在重测…' : '已拉直（自动）' }}</span>
                    <button
                      type="button"
                      class="tool ghost ml-auto"
                      :disabled="!editable || !settings.dewarp"
                      data-testid="edit-dewarp-clear"
                      @click="clearDewarp()"
                    >
                      清除
                    </button>
                  </div>
                  <p
                    v-if="dewarpNote"
                    class="hint mt-0.5 leading-relaxed"
                    :class="{ 'text-warn': dewarpNote.tone === 'warn', 'text-destructive': dewarpNote.tone === 'error' }"
                    data-testid="edit-auto-note"
                    data-item="dewarp"
                    :data-tone="dewarpNote.tone"
                  >{{ dewarpNote.text }}</p>
                  <p class="hint mt-0.5 mb-1.5 leading-relaxed" data-testid="edit-dewarp-desc">{{ DEWARP_NOTE }}</p>
                  <div class="row">
                    <span class="lab">擦除</span>
                    <button
                      type="button"
                      class="tool"
                      :class="{ on: erasing }"
                      :disabled="!editable"
                      data-testid="edit-erase-toggle"
                      @click="toggleErase()"
                    >
                      <EraserIcon class="size-3.5" />{{ erasing ? '框选好了' : '框选' }}
                    </button>
                    <button
                      type="button"
                      class="tool"
                      :disabled="!detectable"
                      title="找靠近纸边、排成一排的装订孔，框出来擦掉"
                      data-testid="edit-erase-holes"
                      @click="findHoles()"
                    >
                      <LoaderCircleIcon v-if="detecting === 'holes'" class="size-3.5 animate-spin" />找装订孔
                    </button>
                    <button type="button" class="tool ghost ml-auto" :disabled="!editable || !eraseCount" data-testid="edit-erase-clear" @click="clearErase()">
                      清除
                    </button>
                  </div>
                  <p
                    v-if="eraseNote"
                    class="hint mt-0.5 leading-relaxed"
                    :class="{ 'text-warn': eraseNote.tone === 'warn', 'text-destructive': eraseNote.tone === 'error' }"
                    data-testid="edit-auto-note"
                    data-item="erase"
                    :data-tone="eraseNote.tone"
                  >{{ eraseNote.text }}</p>
                  <p v-if="erasing" class="hint mt-1 leading-relaxed" data-testid="edit-erase-hint">
                    在图上拖出要擦的地方，可以连续拖多个；拖框移动、拖角调整，点框角上的 × 或按 <kbd class="kbd-inline">Delete</kbd> 删掉选中的框。已框 {{ eraseCount }} 处（最多 {{ ERASE_MAX }} 处）。
                  </p>
                  <p v-else-if="eraseCount" class="hint mt-1" data-testid="edit-erase-status">{{ eraseText(settings.erase) }}</p>
                  <p class="mt-1 mb-1.5 text-xs leading-relaxed text-warn" data-testid="edit-erase-note">{{ ERASE_NOTE }}</p>
                  <div class="row">
                    <span class="lab">裁剪</span>
                    <button
                      type="button"
                      class="tool"
                      :class="{ on: cropping }"
                      :disabled="!editable"
                      data-testid="edit-crop-toggle"
                      @click="toggleCrop()"
                    >
                      <CropIcon class="size-3.5" />{{ cropping ? '框选好了' : '框选' }}
                    </button>
                    <button
                      type="button"
                      class="tool"
                      :disabled="!detectable"
                      title="找纸张边缘，框住纸面（裁掉或涂白外面的黑边）"
                      data-testid="edit-crop-auto"
                      @click="autoCrop()"
                    >
                      <LoaderCircleIcon v-if="detecting === 'crop'" class="size-3.5 animate-spin" />自动去黑边
                    </button>
                    <button type="button" class="tool ghost ml-auto" :disabled="!editable || !settings.crop" data-testid="edit-crop-clear" @click="clearCrop()">
                      清除
                    </button>
                  </div>
                  <div class="row">
                    <span class="lab" />
                    <span class="seg" role="radiogroup" aria-label="框外怎么处理">
                      <button
                        v-for="m in (['cut', 'fill'] as const)"
                        :key="m"
                        type="button"
                        role="radio"
                        :aria-checked="cropMode === m"
                        :class="{ on: cropMode === m }"
                        :disabled="!editable"
                        data-testid="edit-crop-mode"
                        :data-mode="m"
                        @click="setCropMode(m)"
                      >{{ m === 'cut' ? '裁掉' : '涂白' }}</button>
                    </span>
                    <span class="hint">{{ cropMode === 'cut' ? '框外裁掉' : '框外涂白，尺寸不变' }}</span>
                  </div>
                  <p
                    v-if="cropNote"
                    class="hint mt-0.5 leading-relaxed"
                    :class="{ 'text-warn': cropNote.tone === 'warn', 'text-destructive': cropNote.tone === 'error' }"
                    data-testid="edit-auto-note"
                    data-item="crop"
                    :data-tone="cropNote.tone"
                  >{{ cropNote.text }}</p>
                  <p v-if="cropping" class="hint mt-1 leading-relaxed" data-testid="edit-crop-hint">
                    在图上拖出要保留的范围，拖四个角调整、拖框移动。{{ cropMode === 'cut' ? '框外裁掉。' : '框外涂白，尺寸不变。' }}
                  </p>
                  <p v-else-if="settings.crop" class="hint mt-1">
                    框：{{ settings.crop.w }}×{{ settings.crop.h }}（{{ settings.crop.mode === 'fill' ? '框外涂白' : '框外裁掉' }}{{ settings.crop.auto ? '，自动' : '' }}）
                  </p>
                </div>

                <div class="grp" data-testid="edit-clean" :data-unsupported="cleanupUnsupported ? 'true' : undefined">
                  <h5>清理</h5>
                  <div class="row">
                    <button
                      type="button"
                      class="sw"
                      :class="{ on: !!settings.spine }"
                      role="switch"
                      :aria-checked="!!settings.spine"
                      aria-label="书脊阴影"
                      :disabled="!editable"
                      data-testid="edit-spine"
                      :data-on="!!settings.spine"
                      @click="toggleSpine()"
                    />
                    <span class="lab wide">书脊阴影</span>
                  </div>
                  <p class="hint -mt-0.5 mb-1.5 leading-relaxed" data-testid="edit-spine-note">{{ SPINE_NOTE }}</p>
                  <div v-for="op in (['despeckle', 'whiten'] as const)" :key="op" class="row">
                    <button
                      type="button"
                      class="sw"
                      :class="{ on: !!settings[op] }"
                      role="switch"
                      :aria-checked="!!settings[op]"
                      :aria-label="op === 'despeckle' ? '去噪点' : '背景白化'"
                      :disabled="!cleanEditable"
                      data-testid="edit-clean-op"
                      :data-op="op"
                      :data-on="!!settings[op]"
                      @click="toggleLevel(op)"
                    />
                    <span class="lab wide">{{ op === 'despeckle' ? '去噪点' : '背景白化' }}</span>
                    <span class="seg ml-auto" role="radiogroup" :aria-label="op === 'despeckle' ? '去噪点的强度' : '背景白化的强度'">
                      <button
                        v-for="lv in CLEAN_LEVELS"
                        :key="lv"
                        type="button"
                        role="radio"
                        :aria-checked="settings[op] === lv"
                        :class="{ on: settings[op] === lv }"
                        :disabled="!cleanEditable"
                        data-testid="edit-clean-level"
                        :data-op="op"
                        :data-level="lv"
                        @click="pickLevel(op, lv)"
                      >{{ LEVEL_LABEL[lv] }}</button>
                    </span>
                  </div>
                  <p v-if="cleanupUnsupported" class="mt-1 text-xs leading-relaxed text-destructive" data-testid="edit-clean-old">{{ CLEANUP_TOO_OLD }}</p>
                </div>

                <div class="grp" data-testid="edit-color">
                  <h5>颜色</h5>
                  <div v-for="op in (['brightness', 'contrast'] as const)" :key="op" class="row">
                    <span class="lab wide">{{ op === 'brightness' ? '亮度' : '对比度' }}</span>
                    <input
                      v-model.number="adjustModels[op].value"
                      type="range"
                      :min="-ADJUST_MAX"
                      :max="ADJUST_MAX"
                      step="1"
                      :disabled="!editable"
                      class="min-w-0 flex-1 accent-info"
                      :aria-label="op === 'brightness' ? '亮度' : '对比度'"
                      data-testid="edit-adjust"
                      :data-op="op"
                    />
                    <span class="w-9 text-right font-mono text-xs text-muted-foreground" data-testid="edit-adjust-value" :data-op="op">{{ signedText(adjustModels[op].value) }}</span>
                    <button
                      type="button"
                      class="tool ghost"
                      :disabled="!editable || !adjustModels[op].value"
                      data-testid="edit-adjust-reset"
                      :data-op="op"
                      @click="adjustModels[op].value = 0"
                    >归零</button>
                  </div>
                  <div class="row">
                    <button
                      type="button"
                      class="sw"
                      :class="{ on: !!settings.grayscale }"
                      role="switch"
                      :aria-checked="!!settings.grayscale"
                      aria-label="灰度"
                      :disabled="!editable || (baseNotColor && !settings.grayscale)"
                      data-testid="edit-gray"
                      :data-on="!!settings.grayscale"
                      @click="toggleGray()"
                    />
                    <span class="lab wide">灰度</span>
                    <span v-if="baseNotColor" class="hint ml-auto" data-testid="edit-gray-note">原图不是彩色的</span>
                    <span v-else class="hint ml-auto">彩色转成灰度，红章变灰</span>
                  </div>
                  <div class="row">
                    <button
                      type="button"
                      class="sw"
                      :class="{ on: !!settings.sharpen }"
                      role="switch"
                      :aria-checked="!!settings.sharpen"
                      aria-label="锐化"
                      :disabled="!editable"
                      data-testid="edit-sharpen"
                      :data-on="!!settings.sharpen"
                      @click="toggleLevel('sharpen')"
                    />
                    <span class="lab wide">锐化</span>
                    <span class="seg ml-auto" role="radiogroup" aria-label="锐化的强度">
                      <button
                        v-for="lv in CLEAN_LEVELS"
                        :key="lv"
                        type="button"
                        role="radio"
                        :aria-checked="settings.sharpen === lv"
                        :class="{ on: settings.sharpen === lv }"
                        :disabled="!editable"
                        data-testid="edit-sharpen-level"
                        :data-level="lv"
                        @click="pickLevel('sharpen', lv)"
                      >{{ LEVEL_LABEL[lv] }}</button>
                    </span>
                  </div>
                  <p class="hint -mt-0.5 mb-1 leading-relaxed" data-testid="edit-sharpen-note">{{ SHARPEN_NOTE }}</p>
                  <div class="row">
                    <button
                      type="button"
                      class="sw"
                      :class="{ on: !!settings.binarize }"
                      role="switch"
                      :aria-checked="!!settings.binarize"
                      aria-label="二值化"
                      :disabled="!cleanEditable"
                      data-testid="edit-clean-op"
                      data-op="binarize"
                      :data-on="!!settings.binarize"
                      @click="toggleBinarize()"
                    />
                    <span class="lab wide">二值化</span>
                    <span class="seg ml-auto" role="radiogroup" aria-label="二值化的阈值">
                      <button
                        v-for="m in (['auto', 'manual'] as const)"
                        :key="m"
                        type="button"
                        role="radio"
                        :aria-checked="!!settings.binarize && binMode === m"
                        :class="{ on: !!settings.binarize && binMode === m }"
                        :disabled="!cleanEditable"
                        data-testid="edit-binarize-mode"
                        :data-mode="m"
                        @click="setBinarizeMode(m)"
                      >{{ m === 'auto' ? '自动' : '手动' }}</button>
                    </span>
                  </div>
                  <template v-if="settings.binarize">
                    <div v-if="binMode === 'manual'" class="row pl-8">
                      <span class="lab wide text-muted-foreground">阈值</span>
                      <input
                        v-model.number="thresholdValue"
                        type="range"
                        :min="THRESHOLD_MIN"
                        :max="THRESHOLD_MAX"
                        step="1"
                        :disabled="!cleanEditable"
                        class="min-w-0 flex-1 accent-info"
                        aria-label="二值化的阈值"
                        data-testid="edit-binarize-threshold"
                      />
                      <span class="w-9 text-right font-mono text-xs text-muted-foreground" title="亮度低于阈值的算黑" data-testid="edit-binarize-value">{{ thresholdValue }}</span>
                    </div>
                    <p v-else class="hint pl-8" data-testid="edit-binarize-auto">
                      自动{{ autoThreshold != null ? `（阈值 ${autoThreshold}）` : '' }}
                    </p>
                    <p class="mt-1 pl-8 text-xs text-warn" data-testid="edit-binarize-warn">{{ BINARIZE_WARN }}</p>
                  </template>
                  <p v-if="settings.grayscale && settings.binarize" class="mt-1 pl-8 text-xs text-muted-foreground" data-testid="edit-gray-binarize">{{ GRAY_BINARIZE_NOTE }}</p>
                </div>

                <div class="grp" data-testid="edit-after">
                  <h5>保存后</h5>
                  <p class="text-[12.5px] text-foreground" data-testid="edit-after-version">{{ after.version }}</p>
                  <p class="hint" data-testid="edit-after-format">格式：{{ after.format }}</p>
                  <p v-if="after.review" class="hint" data-testid="edit-after-review">审核状态：{{ after.review }}</p>
                  <p v-if="lockText" class="hint text-sealed" data-testid="edit-after-lock">{{ lockText }}</p>
                  <template v-if="save.state === 'saving'">
                    <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-muted" data-testid="edit-progress">
                      <b class="block h-full bg-info transition-[width]" :style="{ width: `${progressPct}%` }" />
                    </div>
                    <p class="hint">{{ progressText }}</p>
                  </template>
                  <div
                    v-if="save.message"
                    class="mt-2 rounded-md px-2.5 py-1.5 text-xs leading-relaxed"
                    :class="save.tone === 'error' ? 'bg-destructive-soft text-destructive' : save.tone === 'ok' ? 'bg-ok-soft text-ok' : 'bg-muted'"
                    data-testid="edit-message"
                    :data-tone="save.tone"
                  >
                    {{ save.message }}
                    <button
                      v-if="save.conflict"
                      type="button"
                      class="ml-1 font-medium underline"
                      data-testid="edit-reopen"
                      @click="reopen()"
                    >重新打开</button>
                  </div>
                  <p v-else-if="saveHint && save.state !== 'saving'" class="hint mt-1" data-testid="edit-save-hint">{{ saveHint }}</p>
                </div>
                <p class="hint leading-relaxed">再次打开修过的页，这里显示的是上次的设置，可以接着改（还是从原图重新生成，不会越修越糊）。</p>
              </template>

              <!-- 版本 -->
              <template v-else>
                <EditVersions
                  v-if="snapshots"
                  :snapshots="snapshots"
                  :viewing="viewSid"
                  :restoring="restoring"
                  :disabled="busy || save.conflict"
                  @view="onViewVersion"
                  @restore="askRestore"
                />
                <div
                  v-if="save.message && save.tone === 'error'"
                  class="mt-2 rounded-md bg-destructive-soft px-2.5 py-1.5 text-xs leading-relaxed text-destructive"
                  data-testid="edit-message"
                  :data-tone="save.tone"
                >
                  {{ save.message }}
                  <button v-if="save.conflict" type="button" class="ml-1 font-medium underline" data-testid="edit-reopen" @click="reopen()">重新打开</button>
                </div>
                <p class="hint mt-2 leading-relaxed">
                  点一版在左边看它。恢复 = 再加一个新版本，内容和那一版一样（不复制图片）。
                </p>
              </template>
            </div>
          </aside>
        </div>

        <ConfirmDialog
          v-model:open="restoreAsk.open"
          :title="`把 v${restoreAsk.snap?.version_no ?? ''} 恢复为当前？`"
          :description="restoreText"
          confirm-text="恢复为当前"
          :loading="!!restoring"
          @confirm="doRestore"
        />
        <ConfirmDialog
          v-model:open="discard.open"
          :title="discard.title"
          description="调整过的参数还没有保存为新版本，放弃后这一页不变。"
          confirm-text="放弃修改"
          destructive
          @confirm="onDiscard"
        />
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.edit-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid #4a4a46;
  background: #3a3a37;
  color: #eee;
  font-size: 12.5px;
  white-space: nowrap;
}
.edit-btn:hover:not(:disabled) {
  background: #45453f;
}
.edit-btn.ghost {
  background: transparent;
  border-color: transparent;
  color: #bdbdb6;
}
.edit-btn.ghost:hover:not(:disabled) {
  color: #fff;
  background: #33332f;
}
.edit-btn.pri {
  background: #fff;
  border-color: #fff;
  color: #1c1c1a;
  font-weight: 500;
}
.edit-btn.on {
  outline: 2px solid #60a5fa;
  outline-offset: 1px;
}
.edit-btn:disabled {
  opacity: 0.45;
}
.edit-kbd {
  font: 11px var(--font-mono);
  border: 1px solid #555;
  border-bottom-width: 2px;
  border-radius: 4px;
  padding: 0 4px;
  background: #3a3a37;
  color: #ddd;
}
.kbd-inline {
  font: 11px var(--font-mono);
  border: 1px solid var(--border);
  border-bottom-width: 2px;
  border-radius: 4px;
  padding: 0 3px;
  background: var(--muted);
}
.edit-kbd.pri {
  background: #f1f0ec;
  border-color: #ccc;
  color: #555;
}
.grp {
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 9px 10px;
  margin-bottom: 8px;
}
.grp h5 {
  font-size: 13px;
  font-weight: 600;
  margin: 0 0 6px;
}
.row {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  margin: 5px 0;
}
.row .lab {
  min-width: 34px;
  color: var(--foreground);
}
.row .lab.wide {
  min-width: 56px;
}
.sw {
  position: relative;
  flex: none;
  width: 26px;
  height: 15px;
  border-radius: 8px;
  background: #d6d5cf;
}
.sw::after {
  content: '';
  position: absolute;
  top: 2px;
  left: 2px;
  width: 11px;
  height: 11px;
  border-radius: 50%;
  background: #fff;
  transition: left 0.12s;
}
.sw.on {
  background: var(--info);
}
.sw.on::after {
  left: 13px;
}
.sw:disabled {
  opacity: 0.45;
}
/* 放在 components 层里：不分层的样式总是盖过 Tailwind 的工具类，带颜色的提示（hint text-warn、text-destructive、
   text-sealed）会显示成灰色（M12-6）。 */
@layer components {
  .hint {
    font-size: 12px;
    color: var(--muted-foreground);
  }
}
.tool {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 24px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--background);
  font-size: 12px;
  white-space: nowrap;
}
.tool:hover:not(:disabled) {
  background: var(--muted);
}
.tool.ghost {
  border-color: transparent;
  color: var(--muted-foreground);
}
.tool.on {
  outline: 2px solid var(--info);
  outline-offset: 1px;
}
.tool:disabled {
  opacity: 0.45;
}
.seg {
  display: inline-flex;
  background: var(--muted);
  border-radius: 6px;
  padding: 2px;
}
.seg button {
  font-size: 12px;
  padding: 1px 8px;
  border-radius: 4px;
  color: var(--muted-foreground);
}
.seg button.on {
  background: var(--background);
  color: var(--foreground);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.06);
}
.seg button:disabled {
  opacity: 0.45;
}
</style>
