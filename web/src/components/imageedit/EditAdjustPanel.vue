<script setup lang="ts">
// 修图窗口"调整"页签的参数（ImageEditDialog 用；requirements 5.12，Mockup doclite-image-editor.html 第 3 节），按生效顺序三组：
// - 校正：旋转（左转、右转、180°、自动；已有裁剪框、擦除框时框跟着转）、纠斜（−15～15，0.1 一档；自动）、弯曲矫正（M14：自动、清除）、
//   擦除（M13：框选、找装订孔、清除）、裁剪（框选、自动去黑边、清除；裁掉 / 涂白）。
// - 清理（M12-5）：书脊阴影（M14，开关）、去噪点、背景白化（开关加小 / 中 / 大）。
// - 颜色（M13）：亮度、对比度（−100～100 的滑块，拖动停下后刷新预览）、灰度、锐化（M14，开关加小 / 中 / 大）、二值化（开关加
//   自动 / 手动；手动时 1–255 的滑块；自动时写预览给的阈值；开着就提示红章会变黑；和灰度都开时提示以二值化为准）。
// 原图的颜色决定几项开不开一样：不能开（已经开着的可以关），行里写明：灰度要彩色原图（"原图不是彩色的"）；书脊阴影、背景白化、
// 锐化在 1 位黑白的原图上没有效果（"原图是黑白的"，client/BRIDGE.md）。客户端旧（去噪点、背景白化、二值化报 not_supported_yet）时
// 有档的几项和二值化禁用，提示升级客户端。
// "自动"（转正、纠斜、弯曲矫正、去黑边、找装订孔）见 useEditDetect：测的时候整个面板不能改；弯曲矫正自动重测时不锁，只挡要在
// 矫正后的图上测的几项。测出来的写进参数（auto: true 的只用来显示"自动"）：
// - 转正：给的是这一页应该的 rotate，和现在的不同就按差值转（框跟着转），提示"已自动转正（转了 180°）"；相同"方向是正的"；测不出提示。
// - 纠斜：测出的角度写进 deskew（auto: true）；|角度| < 0.3 提示"已经是正的"并清掉纠斜；测不出提示。手动拖就去掉 auto。
// - 弯曲矫正：拿到网格就开上（"已拉直（自动）"），grid 为 null 提示没找到弯曲的文字行、原来的不动；"清除"关掉。
// - 去黑边：框写进 crop（方式用现在选的；auto: true）；没找到提示。框选、换方式以外手动改框就去掉 auto。
// - 找装订孔：找到的换掉 auto 的擦除框、手动的保留（合起来超过 30 个时多出的不要），进入框选擦除让人看、删不对的；没找到提示。
// 参数改了发 update:settings（整个替换）；进出框选发 frame。
// 截图脚本用的属性：edit-rotate-left/right/180、edit-rotate-auto、edit-deskew（range）、edit-deskew-value、edit-deskew-auto、
// edit-deskew-nudge（data-step：-0.1、0.1）、edit-deskew-reset；edit-dewarp-auto、edit-dewarp-clear、edit-dewarp-status（data-state：on、
// redetecting）、edit-dewarp-note；edit-erase-toggle、edit-erase-holes、edit-erase-clear、edit-erase-status、edit-erase-hint、
// edit-erase-note；edit-crop-toggle、edit-crop-auto、edit-crop-clear、edit-crop-mode（data-mode）、edit-crop-hint；edit-auto-note（EditNote）；
// edit-clean（data-unsupported）、edit-clean-op（data-op：despeckle、whiten、binarize；data-on）、edit-clean-level（data-op、data-level）；
// edit-spine（data-on）、edit-spine-note；edit-bw-note（data-op：spine、whiten、sharpen）；edit-color、edit-adjust（data-op：brightness、
// contrast；range）、edit-adjust-value（data-op）、edit-adjust-reset（data-op）、edit-gray（data-on）、edit-gray-note、edit-gray-binarize；
// edit-sharpen（data-on）、edit-sharpen-level（data-level）、edit-sharpen-note；edit-binarize-mode（data-mode：auto、manual）、
// edit-binarize-threshold（range）、edit-binarize-value、edit-binarize-auto、edit-binarize-warn、edit-clean-old。
import { CropIcon, EraserIcon, LoaderCircleIcon, RotateCcwIcon, RotateCwIcon } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'

import type { ColorMode } from '@/api/types'
import {
  ADJUST_MAX,
  angleText,
  BINARIZE_WARN,
  clampAdjust,
  clampThreshold,
  CLEAN_LEVELS,
  type CleanLevel,
  CLEANUP_TOO_OLD,
  cleanupUnsupported,
  type CropMode,
  DESKEW_MAX,
  DESKEW_MIN,
  DESKEW_STEP,
  DEWARP_NOTE,
  type EditAdjust,
  type EditRotate,
  type EditSettings,
  ERASE_MAX,
  ERASE_NOTE,
  type EraseBox,
  eraseText,
  GRAY_BINARIZE_NOTE,
  LEVEL_LABEL,
  normalizeDewarp,
  rotateBox,
  roundAngle,
  SHARPEN_NOTE,
  signedText,
  SPINE_NOTE,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
  turnText,
} from '@/lib/imageedit'

import EditNote from './EditNote.vue'
import type { EditDetector } from './useEditDetect'

const props = defineProps<{
  settings: EditSettings
  /** 能改参数：没在保存、恢复、点了"自动"在测。 */
  editable: boolean
  detect: EditDetector
  cropping: boolean
  erasing: boolean
  /** 新框的方式（还没有框时选的裁掉 / 涂白）。 */
  cropMode: CropMode
  /** 原图的颜色（灰度、黑白时有几项开不开一样）。 */
  baseColor: ColorMode | null
  /** 二值化的自动阈值：预览按现在的参数算出来的（还没算出来为 null）。 */
  autoThreshold: number | null
  /** 旋转 rotate 度之后的全尺寸（框跟着转用；不知道时为 null）。 */
  sizeAt: (rotate: number) => { w: number; h: number } | null
}>()

const emit = defineEmits<{
  'update:settings': [settings: EditSettings]
  'update:cropMode': [mode: CropMode]
  /** 进出框选：crop 框选裁剪、erase 框选擦除（两者互斥），null 都不。 */
  frame: [mode: 'crop' | 'erase' | null]
}>()

function update(patch: Partial<EditSettings>) {
  emit('update:settings', { ...props.settings, ...patch })
}

// ---------- 旋转、纠斜 ----------

/** 再转 delta 度：裁剪框、擦除框跟着转（不知道转之前的尺寸时去掉）。 */
function rotated(delta: number): EditSettings {
  const s = props.settings
  const old = s.rotate ?? 0
  const next = (((old + delta) % 360) + 360) % 360
  const size = s.crop || s.erase?.length ? props.sizeAt(old) : null
  const crop = s.crop && size ? rotateBox(s.crop, size.w, size.h, delta) : null
  const erase = s.erase?.length && size ? s.erase.map((b) => rotateBox(b, size.w, size.h, delta)) : null
  const out: EditSettings = { ...s, crop, erase }
  if (next) out.rotate = next as EditRotate
  else delete out.rotate
  return out
}

function rotateBy(delta: number) {
  if (props.editable) emit('update:settings', rotated(delta))
}

const deskewAngle = computed<number>({
  get: () => props.settings.deskew?.angle ?? 0,
  set: (v) => {
    const a = roundAngle(Number(v) || 0)
    update({ deskew: a === 0 ? null : { angle: a } })
  },
})

function nudgeDeskew(d: number) {
  if (props.editable) deskewAngle.value = deskewAngle.value + d
}

/** 自动转正（M13）：壳给的是这一页应该的 rotate，和现在的不同就按差值转（框跟着转）。 */
async function autoOrient() {
  const r = await props.detect.run('orient')
  if (!r) return
  const want = r.orient?.rotate
  if (want == null) {
    props.detect.setNote('orient', '测不出方向（空白页、照片、以表格为主、竖排的测不出），可以手动转', 'warn')
    return
  }
  const delta = (((want - (props.settings.rotate ?? 0)) % 360) + 360) % 360
  if (!delta) {
    props.detect.setNote('orient', '方向是正的，不用转', 'info')
    return
  }
  emit('update:settings', rotated(delta))
  props.detect.setNote('orient', `已自动转正（${turnText(delta)}）`, 'info')
}

async function autoDeskew() {
  const r = await props.detect.run('deskew')
  if (!r) return
  const a = r.deskew?.angle
  if (a == null) {
    props.detect.setNote('deskew', '测不出倾斜角度（空白页、照片、没有成行的字），可以手动拖', 'warn')
    return
  }
  if (Math.abs(a) < DESKEW_MIN) {
    update({ deskew: null })
    props.detect.setNote('deskew', `已经是正的（测出 ${angleText(roundAngle(a))}），不用纠斜`, 'info')
    return
  }
  const angle = roundAngle(a)
  update({ deskew: { angle, auto: true } })
  props.detect.setNote('deskew', `自动测出 ${angleText(angle)}，可以再拖`, 'info')
}

// ---------- 弯曲矫正（M14） ----------

/** "自动"：拿到网格就开上；测不出（没有弯的行、行本来就直）提示，原来的不动。 */
async function autoDewarp() {
  const r = await props.detect.run('dewarp')
  if (!r) return
  const grid = normalizeDewarp(r.dewarp?.grid)
  if (!grid) {
    props.detect.setNote('dewarp', props.settings.dewarp ? '没找到弯曲的文字行，原来的矫正不变' : '没找到弯曲的文字行，不用矫正', 'warn')
    return
  }
  props.detect.setDewarp(grid)
}

function clearDewarp() {
  if (props.editable) props.detect.setDewarp(null)
}

// ---------- 擦除（M13）、裁剪 ----------

const eraseCount = computed(() => props.settings.erase?.length ?? 0)

function toggleErase() {
  if (props.editable) emit('frame', props.erasing ? null : 'erase')
}

function toggleCrop() {
  if (props.editable) emit('frame', props.cropping ? null : 'crop')
}

function clearErase() {
  if (props.editable) update({ erase: null })
}

function clearCrop() {
  if (props.editable) update({ crop: null })
}

function setCropMode(m: CropMode) {
  if (!props.editable) return
  emit('update:cropMode', m)
  const c = props.settings.crop
  if (c && c.mode !== m) update({ crop: { ...c, mode: m } })
}

async function autoCrop() {
  const r = await props.detect.run('crop')
  if (!r) return
  if (!r.crop) {
    props.detect.setNote('crop', '没找到黑边（纸边外没有明显的深色边），裁剪不变', 'warn')
    return
  }
  const { x, y, w, h } = r.crop
  update({ crop: { x, y, w, h, mode: props.settings.crop?.mode ?? props.cropMode, auto: true } })
  props.detect.setNote('crop', `自动框住纸面 ${w}×${h}，可以再框选调整`, 'info')
}

/** 找装订孔（M13）：找到的换掉 auto 的框、手动的保留，进入框选擦除让人看、删不对的。 */
async function findHoles() {
  const r = await props.detect.run('holes')
  if (!r) return
  const holes = r.holes ?? []
  if (!holes.length) {
    props.detect.setNote('erase', '没找到装订孔（靠近纸边、排成一排的圆孔），擦除不变', 'warn')
    return
  }
  const manual = (props.settings.erase ?? []).filter((b) => !b.auto)
  const found: EraseBox[] = holes.slice(0, Math.max(0, ERASE_MAX - manual.length)).map(({ x, y, w, h }) => ({ x, y, w, h, auto: true }))
  update({ erase: [...manual, ...found] })
  emit('frame', 'erase')
  const dropped = holes.length - found.length
  props.detect.setNote(
    'erase',
    dropped
      ? `找到 ${holes.length} 个装订孔：框满 ${ERASE_MAX} 个，多出的 ${dropped} 个没框`
      : `找到 ${holes.length} 个装订孔，已框出，不对的可以删掉`,
    dropped ? 'warn' : 'info',
  )
}

// ---------- 清理、颜色 ----------

/** 有档的几项：去噪点、背景白化（M12-5）、锐化（M14，在颜色一组里）。 */
type LevelOp = 'despeckle' | 'whiten' | 'sharpen'
/** 开关打开时用的档（选过的记住）；锐化默认小。 */
const levels = reactive<Record<LevelOp, CleanLevel>>({ despeckle: 'medium', whiten: 'medium', sharpen: 'small' })
const DEFAULT_THRESHOLD = 128
const binMode = ref<'auto' | 'manual'>('auto')
/** 手动的阈值（切到手动时从自动算出来的阈值开始）。 */
const manualThreshold = ref(DEFAULT_THRESHOLD)

// 读进来的参数（打开、保存后）：开关打开时用的档、二值化的方式跟着它。
watch(
  [() => props.settings.despeckle, () => props.settings.whiten, () => props.settings.sharpen, () => props.settings.binarize?.threshold],
  ([ds, wh, sh, t]) => {
    if (ds) levels.despeckle = ds
    if (wh) levels.whiten = wh
    if (sh) levels.sharpen = sh
    if (t == null) return
    binMode.value = t === 0 ? 'auto' : 'manual'
    if (t > 0) manualThreshold.value = t
  },
  { immediate: true },
)

/** 有档的几项、二值化能改：能改参数、客户端有清理几项。 */
const cleanEditable = computed(() => props.editable && !cleanupUnsupported.value)

/** 按原图的颜色开不开一样的几项：灰度要彩色原图；书脊阴影、背景白化、锐化在 1 位黑白的原图上没有效果。 */
const noEffect = computed(() => {
  const c = props.baseColor
  return { grayscale: c === 'gray' || c === 'bw', spine: c === 'bw', whiten: c === 'bw', sharpen: c === 'bw' }
})
type BaseOp = keyof typeof noEffect.value
/** 这一项因为原图不能开（已经开着的可以关）。 */
function blocked(op: BaseOp): boolean {
  return noEffect.value[op] && !props.settings[op]
}

function toggleLevel(op: LevelOp) {
  if (!cleanEditable.value || (op !== 'despeckle' && blocked(op))) return
  update({ [op]: props.settings[op] ? null : levels[op] })
}

function pickLevel(op: LevelOp, lv: CleanLevel) {
  if (!cleanEditable.value || (op !== 'despeckle' && blocked(op))) return
  levels[op] = lv
  update({ [op]: lv })
}

/** 书脊阴影（M14）、灰度（M13）：开关。 */
function toggleSwitch(op: 'spine' | 'grayscale') {
  if (!props.editable || blocked(op)) return
  update({ [op]: props.settings[op] ? null : true })
}

function toggleBinarize() {
  if (!cleanEditable.value) return
  update({ binarize: props.settings.binarize ? null : { threshold: binMode.value === 'manual' ? manualThreshold.value : 0 } })
}

function setBinarizeMode(m: 'auto' | 'manual') {
  if (!cleanEditable.value) return
  if (m === 'manual' && binMode.value === 'auto' && props.autoThreshold != null) manualThreshold.value = props.autoThreshold
  binMode.value = m
  update({ binarize: { threshold: m === 'auto' ? 0 : manualThreshold.value } })
}

/** 手动阈值的滑块：拖动时只改参数，停下后才刷新预览（同纠斜）。 */
const thresholdValue = computed<number>({
  get: () => props.settings.binarize?.threshold || manualThreshold.value,
  set: (v) => {
    const t = clampThreshold(Number(v) || manualThreshold.value)
    manualThreshold.value = t
    binMode.value = 'manual'
    update({ binarize: { threshold: t } })
  },
})

function setAdjust(k: keyof EditAdjust, v: number) {
  const cur = props.settings.adjust ?? { brightness: 0, contrast: 0 }
  const next = { ...cur, [k]: clampAdjust(v) }
  update({ adjust: next.brightness || next.contrast ? next : null })
}

/** 亮度、对比度的滑块：拖动时只改参数，停下后才刷新预览（同纠斜）。 */
const adjustModels = {
  brightness: computed<number>({ get: () => props.settings.adjust?.brightness ?? 0, set: (v) => setAdjust('brightness', Number(v)) }),
  contrast: computed<number>({ get: () => props.settings.adjust?.contrast ?? 0, set: (v) => setAdjust('contrast', Number(v)) }),
}

const BW_NOTE = '原图是黑白的'
</script>

<template>
  <div>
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
          <LoaderCircleIcon v-if="detect.detecting === 'orient'" class="size-3.5 animate-spin" />自动
        </button>
      </div>
      <EditNote item="orient" :note="detect.notes.orient" class="-mt-0.5 mb-1 pl-10" />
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
          <LoaderCircleIcon v-if="detect.detecting === 'deskew'" class="size-3.5 animate-spin" />自动
        </button>
        <button
          v-for="d in [-DESKEW_STEP, DESKEW_STEP]"
          :key="d"
          type="button"
          class="tool"
          :disabled="!editable"
          :title="d < 0 ? '逆时针 0.1°' : '顺时针 0.1°'"
          data-testid="edit-deskew-nudge"
          :data-step="d"
          @click="nudgeDeskew(d)"
        >{{ d < 0 ? '−' : '+' }}0.1°</button>
        <button type="button" class="tool ghost" :disabled="!editable || !deskewAngle" data-testid="edit-deskew-reset" @click="deskewAngle = 0">归零</button>
      </div>
      <EditNote item="deskew" :note="detect.notes.deskew" class="-mt-0.5 mb-1 pl-10" />
      <div class="row">
        <span class="lab">弯曲矫正</span>
        <button
          type="button"
          class="tool"
          :disabled="!editable || !detect.dewarpReady"
          title="测文字行的弯曲，把弯的行拉直"
          data-testid="edit-dewarp-auto"
          @click="autoDewarp()"
        >
          <LoaderCircleIcon v-if="detect.detecting === 'dewarp'" class="size-3.5 animate-spin" />自动
        </button>
        <span
          v-if="settings.dewarp"
          class="hint"
          data-testid="edit-dewarp-status"
          :data-state="detect.dewarpReady ? 'on' : 'redetecting'"
        >{{ detect.dewarpReady ? '已拉直（自动）' : '正在重测…' }}</span>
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
      <EditNote item="dewarp" :note="detect.notes.dewarp" class="mt-0.5" />
      <p class="hint mt-0.5 mb-1.5 leading-relaxed" data-testid="edit-dewarp-note">{{ DEWARP_NOTE }}</p>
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
          :disabled="!editable || !detect.dewarpReady"
          title="找靠近纸边、排成一排的装订孔，框出来擦掉"
          data-testid="edit-erase-holes"
          @click="findHoles()"
        >
          <LoaderCircleIcon v-if="detect.detecting === 'holes'" class="size-3.5 animate-spin" />找装订孔
        </button>
        <button type="button" class="tool ghost ml-auto" :disabled="!editable || !eraseCount" data-testid="edit-erase-clear" @click="clearErase()">
          清除
        </button>
      </div>
      <EditNote item="erase" :note="detect.notes.erase" class="mt-0.5" />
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
          :disabled="!editable || !detect.dewarpReady"
          title="找纸张边缘，框住纸面（裁掉或涂白外面的黑边）"
          data-testid="edit-crop-auto"
          @click="autoCrop()"
        >
          <LoaderCircleIcon v-if="detect.detecting === 'crop'" class="size-3.5 animate-spin" />自动去黑边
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
      <EditNote item="crop" :note="detect.notes.crop" class="mt-0.5" />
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
          :disabled="!editable || blocked('spine')"
          data-testid="edit-spine"
          :data-on="!!settings.spine"
          @click="toggleSwitch('spine')"
        />
        <span class="lab wide">书脊阴影</span>
        <span v-if="noEffect.spine" class="hint ml-auto" data-testid="edit-bw-note" data-op="spine">{{ BW_NOTE }}</span>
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
          :disabled="!cleanEditable || (op === 'whiten' && blocked(op))"
          data-testid="edit-clean-op"
          :data-op="op"
          :data-on="!!settings[op]"
          @click="toggleLevel(op)"
        />
        <span class="lab wide">{{ op === 'despeckle' ? '去噪点' : '背景白化' }}</span>
        <span v-if="op === 'whiten' && noEffect.whiten" class="hint ml-auto" data-testid="edit-bw-note" :data-op="op">{{ BW_NOTE }}</span>
        <span v-else class="seg ml-auto" role="radiogroup" :aria-label="op === 'despeckle' ? '去噪点的强度' : '背景白化的强度'">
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
          :disabled="!editable || blocked('grayscale')"
          data-testid="edit-gray"
          :data-on="!!settings.grayscale"
          @click="toggleSwitch('grayscale')"
        />
        <span class="lab wide">灰度</span>
        <span v-if="noEffect.grayscale" class="hint ml-auto" data-testid="edit-gray-note">原图不是彩色的</span>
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
          :disabled="!cleanEditable || blocked('sharpen')"
          data-testid="edit-sharpen"
          :data-on="!!settings.sharpen"
          @click="toggleLevel('sharpen')"
        />
        <span class="lab wide">锐化</span>
        <span v-if="noEffect.sharpen" class="hint ml-auto" data-testid="edit-bw-note" data-op="sharpen">{{ BW_NOTE }}</span>
        <span v-else class="seg ml-auto" role="radiogroup" aria-label="锐化的强度">
          <button
            v-for="lv in CLEAN_LEVELS"
            :key="lv"
            type="button"
            role="radio"
            :aria-checked="settings.sharpen === lv"
            :class="{ on: settings.sharpen === lv }"
            :disabled="!cleanEditable"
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
  </div>
</template>
