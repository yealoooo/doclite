// 修图（requirements 5.12"编辑器"，M17；约定见 client/BRIDGE.md 的"图像处理的操作（能力 imageops）"）：界面只维护一串操作
// （用户在这张图上依次点的动作），每次把完整的一串发给壳；壳把它们叠到这一页当前的参数上、自动的自己测、仍然从原图生成。
// 只在客户端里、有能力 imageops 时可用。
//
// - 预览 `imageops_preview {source, ops}`：合成 + 在缩小图（长边约 2400）上画；`ops: []` 是打开时的样子（"原图"按钮）。
//   `results` 和 ops 一一对应：`nothing` 是自动的没测出东西，`not_applicable` 是对这张图没有意义。
// - 保存一页 `imageops_save {fileId, expectedVersionNo, ops}`：壳重读当前版本、合成、生成、上传 edit；进度是事件 `imageedit:progress`。
// - 看某个旧版本 `imageedit_preview {fileId, snapshotId, settings: {}}`（历史版本里点一版）。
// - 本机图片 `imageops_pick_local`、`imageops_local_clear`，输出文件夹 `imageops_pick_output_dir`（/image 用）。
// - 框（裁剪、擦除）的坐标是做这个操作时看到的那张图上的全尺寸整数像素（预览给的 output_width × output_height）。
// - 印章增强、文字增强（M18）要能力 imageops2（旧客户端不认这两个操作，不显示按钮）；文字增强要文字检测模型，能不能用问
//   `imageops_models`（modelsStatus）。
// - 印章增强只加深服务器找到的章（M19-6，能力 imageops3）：本机图片不连服务器找印章；项目里的页能不能找问 `imageops_seals`
//   （fetchSealsStatus，打开编辑器、进 /image 时现问）。测出没有章是 nothing（"这一页没找到章"），测不了是 unavailable（带原因）。
// - 局部处理（M22-3，能力 imageops6；BRIDGE"局部处理"）：文字增强、去噪、锐化、亮度对比度可以带 `boxes`（框选，只处理框里的）；
//   `photo_boxes`、`seal_boxes` 手画、删照片框和章框（add 是看到的图上的像素，remove 是预览结果 `boxes` 里原样的原图坐标）。
//   预览结果的 `boxes` 是现有的照片框、章框、框选的框在这张预览上的位置。

import type { ReviewStatus } from '@/api/types'
import type { Mark } from '@/lib/compare'
import { CLIENT_TOO_OLD, isShell, SHELL_ONLY, shellHas } from '@/lib/client'
import { isShellError } from '@/lib/shell'
import { invoke, listen } from '@/lib/wails'

/** 编辑器要修的一页（各入口从列表里给）：审核状态、轮次用来写"保存后"的那一句，拿不到就不写。 */
export interface EditTarget {
  file_id: string
  file_name: string
  review_status?: ReviewStatus | null
  review_round?: number | null
}

export type CropMode = 'cut' | 'fill'
export type Level = 'small' | 'medium' | 'large'
export const LEVELS: readonly Level[] = ['small', 'medium', 'large']
export const LEVEL_LABEL: Record<Level, string> = { small: '轻', medium: '中', large: '重' }

export interface Box {
  x: number
  y: number
  w: number
  h: number
}

/** 一个操作（client/BRIDGE.md 的 Op）。 */
export type Op =
  | { type: 'rotate'; by: 90 | 270 }
  | { type: 'orient' }
  | { type: 'deskew' }
  | { type: 'deskew_by'; angle: number }
  | { type: 'crop_auto'; mode: CropMode }
  | ({ type: 'crop'; mode: CropMode } & Box)
  | { type: 'dewarp' }
  | { type: 'spine' }
  | { type: 'holes' }
  | { type: 'erase'; boxes: Box[] }
  | { type: LevelOpType; level: Level }
  | { type: AreaLevelOpType; level: Level; boxes: Box[] }
  | { type: 'grayscale' }
  | { type: 'binarize'; threshold: number }
  | { type: 'adjust'; brightness: number; contrast: number }
  | { type: 'adjust'; brightness: number; contrast: number; boxes: Box[] }
  | { type: 'photo_boxes' | 'seal_boxes'; add?: Box[]; remove?: Box[] }

export type OpType = Op['type']

/** 带轻 / 中 / 重的操作（seal：印章增强，text_enhance：文字增强，M18，要能力 imageops2）。 */
export type LevelOpType = 'despeckle' | 'whiten' | 'seal' | 'text_enhance' | 'sharpen'
export type LevelOp = Extract<Op, { level: Level }>

export function isLevelOp(op: Op): op is LevelOp {
  return 'level' in op
}

/** 可以框选的操作（M22-3，能力 imageops6）：带档的三种和亮度对比度。 */
export type AreaLevelOpType = 'despeckle' | 'text_enhance' | 'sharpen'
export type AreaOpType = AreaLevelOpType | 'adjust'
export const AREA_TYPES: readonly AreaOpType[] = ['text_enhance', 'despeckle', 'sharpen', 'adjust']

export function isAreaType(type: string): type is AreaOpType {
  return (AREA_TYPES as readonly string[]).includes(type)
}

/** 框选的那四种操作（带 boxes 的）。 */
export type AreaOp = Extract<Op, { boxes: Box[] }> & { type: AreaOpType }

export function isAreaOp(op: Op): op is AreaOp {
  return isAreaType(op.type) && 'boxes' in op
}

/** 手画的框和手拖的角度（M22-3 起还有框选、手画和删的照片框章框）：批量时只用于当前这一页。 */
export function isManualOp(op: Op): boolean {
  return op.type === 'crop' || op.type === 'erase' || op.type === 'deskew_by' || op.type === 'photo_boxes' || op.type === 'seal_boxes' || isAreaOp(op)
}

/** 改看到的图的几何的操作（转角、纠斜、展平、裁掉）：它们后面的框换算不一样。 */
export function changesGeometry(op: Op): boolean {
  switch (op.type) {
    case 'rotate':
    case 'orient':
    case 'deskew':
    case 'deskew_by':
    case 'dewarp':
      return true
    case 'crop':
    case 'crop_auto':
      return op.mode === 'cut'
    default:
      return false
  }
}

/** 一批最多几个操作（壳同样限制）。 */
export const MAX_OPS = 50
/** 角度滑杆的范围和一档。 */
export const DESKEW_MAX = 15
export const DESKEW_STEP = 0.1
/** 亮度、对比度的范围。 */
export const ADJUST_MAX = 100
/** 擦除框合起来最多几个。 */
export const ERASE_MAX = 30
/** 框选的框四种合起来最多几个、照片框最多几个、章框最多几个（M22-3）。 */
export const AREAS_MAX = 30
export const PHOTOS_MAX = 10
export const SEALS_MAX = 20
/** 黑白手动阈值的范围（0 是自动）。 */
export const THRESHOLD_MIN = 1
export const THRESHOLD_MAX = 255

export type Source = { fileId: string } | { localId: string }

/** 预览图（同 `imageedit_preview` 的结果）。 */
export interface EditPreview {
  url: string
  /** 预览图的像素尺寸。 */
  width: number
  height: number
  full_width: number
  full_height: number
  /** 保存时生成的图的尺寸 = 看到的这张图的全尺寸（框的坐标系）。 */
  output_width: number
  output_height: number
  format: 'jpeg' | 'png' | 'tiff'
  color_mode: 'bw' | 'gray' | 'color'
  dpi: number | null
  binarize_threshold?: number | null
}

export type OpStatus = 'applied' | 'nothing' | 'not_applicable' | 'unavailable'

/** 预览里一个操作的结果：unavailable（M19-6，找不了印章时的印章增强）带 reason。 */
export interface OpResult {
  status: OpStatus
  value: number | null
  reason?: string
}

/** `imageops_preview` 的结果。 */
export interface OpsPreview {
  /** 读到的当前版本号（本机图片为 null）。 */
  version_no: number | null
  snapshot_id: string | null
  changed: boolean
  settings_before: Record<string, unknown>
  settings_after: Record<string, unknown>
  results: OpResult[]
  preview: EditPreview
  /** 现有的框在这张预览上的位置（M22-3，能力 imageops6；更早的客户端没有）。 */
  boxes?: PreviewBoxes
}

/** 参数里的一个框（原图坐标）和它在预览对应的全尺寸输出上的位置（整个裁掉了的为 null）。 */
export interface PreviewBox {
  box: Box
  mark: Mark | null
}

export interface PreviewBoxes {
  /** 和 settings_after.photos 一一对应。 */
  photos: PreviewBox[]
  /** 和 settings_after.seals 一一对应。 */
  seals: PreviewBox[]
  areas: (PreviewBox & { type: AreaOpType; level?: Level; brightness?: number; contrast?: number })[]
}

/** `imageops_save` 的结果。 */
export interface OpsSaveOutcome {
  /** false：合成的参数和当前版本一样，什么都没传（result、error 都是 null）。 */
  changed: boolean
  result: Record<string, unknown> | null
  error: { status: number; code: string; message: string; details: unknown } | null
}

export type EditPhase = 'downloading' | 'decoding' | 'rendering' | 'cover' | 'encoding' | 'uploading'

/** 事件 `imageedit:progress`。 */
export interface EditProgress {
  file_id: string
  phase: EditPhase
  sent: number
  size: number
}

export const EDIT_PHASE_LABEL: Record<EditPhase, string> = {
  downloading: '正在取原图',
  decoding: '正在解码',
  rendering: '正在生成',
  cover: '正在生成封面',
  encoding: '正在编码',
  uploading: '正在上传',
}

// ---------- 能不能用 ----------

/** 这里能修图：在客户端里、客户端有能力 imageops。 */
export function imageEditAvailable(): boolean {
  return shellHas('imageops')
}

/** 不能修图时给人看的话：浏览器里"请在客户端中使用"，客户端太旧"请升级客户端"。 */
export function imageEditUnavailableText(): string {
  return isShell() ? CLIENT_TOO_OLD : SHELL_ONLY
}

/** 客户端认印章增强、文字增强（能力 imageops2，M18）。 */
export function imageOps2Available(): boolean {
  return shellHas('imageops2')
}

/** 客户端认局部处理（能力 imageops6，M22-3）：框选、改照片框、改章框。 */
export function imageOps6Available(): boolean {
  return shellHas('imageops6')
}

/** `imageops_models` 的结果：修图用的模型在这台电脑上能不能用，用不了时 reason 是给人看的原因。 */
export interface ModelsStatus {
  available: boolean
  reason: string | null
}

/** 模型用不了、又没说原因（或问不了）时说什么。 */
export const MODELS_UNAVAILABLE = '这台电脑上用不了文字检测模型'

let models: Promise<ModelsStatus> | null = null

/**
 * 修图用的模型能不能用（文字增强要文字检测模型）。第一次调用要等模型加载完（可能一两秒），结果在这次会话里留着；
 * 调用失败（unsupported 等）当成用不了。
 */
export function modelsStatus(): Promise<ModelsStatus> {
  models ??= invoke<ModelsStatus>('imageops_models').then(
    (r) => ({ available: r?.available === true, reason: r?.reason || null }),
    () => ({ available: false, reason: null }),
  )
  return models
}

/** 客户端的印章增强用服务器找的章框（能力 imageops3，M19-6）：要问 `imageops_seals`，本机图片做不了。 */
export function imageOps3Available(): boolean {
  return shellHas('imageops3')
}

/** `imageops_seals` 的结果：现在能不能找印章（服务器这一头），不能时 reason 是给人看的原因。 */
export interface SealsStatus {
  available: boolean
  reason: string | null
}

/** 印章增强按钮的说明（M19-6）。 */
export const SEAL_TIP = '只加深印章'
/** 本机图片做不了印章增强时说什么（同壳的说法）。 */
export const SEALS_LOCAL = '本机图片不连服务器找印章'
/** 还没问到能不能找印章时说什么。 */
export const SEALS_CHECKING = '正在问服务器能不能找印章…'
/** 不能找印章、又没说原因（或问不了）时说什么。 */
export const SEALS_UNAVAILABLE = '现在不能找印章'

/** 问一次现在能不能找印章（壳每次都现问服务器，不在整个运行期记死）。调用失败（unsupported 等）当成不能。 */
export function fetchSealsStatus(): Promise<SealsStatus> {
  return invoke<SealsStatus>('imageops_seals').then(
    (r) => ({ available: r?.available === true, reason: r?.reason || null }),
    () => ({ available: false, reason: null }),
  )
}

// ---------- 桥 ----------

/**
 * 预览。fresh：让壳重读这一页的当前版本（它平时把读到的留 10 秒）——界面自己调接口出了新版本（恢复旧版本）之后的第一次
 * 预览带上，不然看到的还是旧的那一版。
 */
export function previewOps(source: Source, ops: Op[], fresh = false) {
  return invoke<OpsPreview>('imageops_preview', fresh ? { source, ops, fresh: true } : { source, ops })
}

/** 保存一页：壳生成、上传，期间的 `imageedit:progress` 转给 onProgress。命令本身失败时抛出 ShellError（带 code）。 */
export async function saveOps(
  args: { fileId: string; expectedVersionNo: number; ops: Op[] },
  onProgress: (p: EditProgress) => void = () => {},
): Promise<OpsSaveOutcome> {
  const unlisten = await listen<EditProgress>('imageedit:progress', (p) => {
    if (p.file_id === args.fileId) onProgress(p)
  }).catch(() => null)
  try {
    return await invoke<OpsSaveOutcome>('imageops_save', { ...args })
  } finally {
    unlisten?.()
  }
}

/** 某个版本本来的样子（历史版本里点一版）。 */
export function previewSnapshot(fileId: string, snapshotId: string) {
  return invoke<EditPreview>('imageedit_preview', { fileId, snapshotId, settings: {} })
}

export type LocalSkipReason = 'unsupported' | 'corrupt' | 'too_large' | 'not_image'

export interface LocalItem {
  local_id: string
  name: string
  size: number
  width: number
  height: number
  dpi: number | null
  color_mode: 'bw' | 'gray' | 'color'
  mime_type: string
}

/** `imageops_pick_local` 的结果。 */
export interface LocalPick {
  cancelled: boolean
  items: LocalItem[]
  skipped: { name: string; reason: LocalSkipReason }[]
  /** 选中的超过 2000 张时是总数。 */
  truncated: number | null
}

export const LOCAL_SKIP_LABEL: Record<LocalSkipReason, string> = {
  unsupported: '格式不支持（多页、动图或少见的编码）',
  corrupt: '文件读不了',
  too_large: '图太大',
  not_image: '不是图片',
}

/** 系统对话框选本机图片（多个文件，或一个文件夹里直接放的）。 */
export function pickLocal(mode: 'files' | 'folder') {
  return invoke<LocalPick>('imageops_pick_local', { mode })
}

/** 取走拖进图像处理页的本机图片（事件 `imageops:drop` 之后调；文件夹换成直接放在里面的文件）。没有时 `cancelled`。 */
export function takeDrop() {
  return invoke<LocalPick>('imageops_take_drop')
}

/** 有文件从系统拖进了图像处理页（落点是写了 `data-file-drop-target="image-local"` 的元素）。返回取消订阅的函数。 */
export function onLocalDrop(handler: () => void) {
  return listen<{ count: number }>('imageops:drop', () => handler())
}

export function clearLocal() {
  return invoke<null>('imageops_local_clear')
}

/** 本机图片的缩略图地址。 */
export function localThumbSrc(localId: string): string {
  return `/shell/img/local/${localId}.jpg`
}

/** 系统对话框选本机的输出文件夹。 */
export function pickOutputDir() {
  return invoke<{ cancelled: boolean; dir_token: string | null; path: string | null }>('imageops_pick_output_dir')
}

/** 壳的错误码（cause.code）。 */
export function shellErrorCode(e: unknown): string | null {
  return isShellError(e) && typeof e.code === 'string' ? e.code : null
}

/** 预览、保存的命令失败时给人看的话。 */
export function editShellErrorText(e: unknown): string {
  const code = shellErrorCode(e)
  if (code === 'too_large') return '这张图太大，不能在本机修'
  if (code === 'model_unavailable') return (isShellError(e) && e.message) || MODELS_UNAVAILABLE
  if (code === 'busy') return '正在保存另一页，等它保存完再试'
  if (code === 'not_found') return '客户端里没有这张图的记录，请重新打开'
  if (code === 'invalid_ops') return '这一步做不了：框对不上现在的图，或操作太多'
  if (code === 'download_failed') return `取不到原图：${isShellError(e) ? e.message : String(e)}`
  if (isShellError(e)) return e.message
  return e instanceof Error ? e.message : String(e)
}

// ---------- 显示 ----------

/** 角度的写法：−3.2°（负数用减号）。 */
export function angleText(a: number): string {
  const v = Math.abs(a).toFixed(1).replace(/\.0$/, '')
  return `${a < 0 ? '−' : ''}${v}°`
}

/** 亮度、对比度的写法：+20、−10、0。 */
export function signedText(v: number): string {
  return v > 0 ? `+${v}` : v < 0 ? `−${-v}` : '0'
}

const OP_LABEL: Record<Exclude<OpType, 'rotate' | 'adjust'>, string> = {
  orient: '自动摆正',
  deskew: '自动纠斜',
  deskew_by: '角度',
  crop_auto: '去黑边',
  crop: '裁剪',
  dewarp: '展平书页',
  spine: '去书脊阴影',
  holes: '去装订孔',
  erase: '擦除',
  despeckle: '去噪',
  whiten: '去底色',
  seal: '印章增强',
  text_enhance: '文字增强',
  sharpen: '锐化',
  grayscale: '灰度',
  binarize: '黑白',
  photo_boxes: '照片框',
  seal_boxes: '章框',
}

/** 一种操作的名字（批量结果里写"印章增强没做"用）。 */
export function opTypeLabel(type: string): string {
  if (type === 'rotate') return '旋转'
  if (type === 'adjust') return '亮度对比度'
  return OP_LABEL[type as keyof typeof OP_LABEL] ?? type
}

/** "本次操作"里一行的名字。 */
export function opLabel(op: Op): string {
  if (op.type === 'rotate') return op.by === 90 ? '右转' : '左转'
  if (op.type === 'adjust') return 'boxes' in op ? '亮度对比度' : op.contrast && !op.brightness ? '对比度' : '亮度'
  return OP_LABEL[op.type]
}

/** 自动的操作没测出东西时说什么：value 不为 null 是测出来了、和现在一样；为 null 是测不出。 */
export function nothingText(type: OpType, value: number | null): string {
  switch (type) {
    case 'orient':
      return value === null ? '测不出这一页的方向' : '方向已经是正的'
    case 'deskew':
      return value === null ? '测不出倾斜' : '已经是正的'
    case 'crop_auto':
      return '没找到黑边'
    case 'holes':
      return '没找到装订孔'
    case 'dewarp':
      return '没有成行的字，或本来就是平的'
    case 'seal':
      return '这一页没找到章'
    case 'spine':
      return '这一页没找到书脊阴影'
    default:
      return '没有可做的'
  }
}

/** 做了这个操作要留意的后果（requirements 5.12 的"界面写明""提示慎用"）。 */
export const OP_CAUTION: Partial<Record<OpType, string>> = {
  binarize: '红章会变黑',
  erase: '只擦污渍、黑线、装订孔，批注、印章和字不要擦',
  sharpen: '会改变原貌',
  seal: '会改变原貌',
  text_enhance: '会改变原貌',
}
