<script setup lang="ts">
// 图像处理页右栏的批量面板（M12-4，requirements 5.12"图像处理页"，Mockup 第 2 节右栏）：
// - 各项一个开关，按生效顺序：校正一组：旋转（左转 / 右转 / 180° / 自动转正，四选一；自动转正发 orient: true，不发 rotate）、
//   自动纠斜、弯曲矫正（M14，dewarp: true，每页自己测）、去装订孔（M13，holes: true）、去黑边（裁掉 / 涂白）；清理一组（M12-5，
//   默认都关）：书脊阴影（M14，spine: true）、去噪点、背景白化（小 / 中 / 大，选中的页都写成同一档）；颜色一组（M13，默认都关）：
//   亮度对比度（开关加两个 −100～100 的数字框，开着时两项不能都是 0）、灰度、锐化（M14，小 / 中 / 大，sharpen；和去噪点、背景白化
//   同一种写法）、二值化（M12-5 放在清理里，M13 挪到这里；自动：每页自己算阈值；手动：同一个阈值 1–255，数字框；开着就提示红章
//   会变黑、慎用）。M14 的三项默认关。客户端旧（去噪点、背景白化、二值化报 not_supported_yet）时有档的几项和二值化关掉、禁用，
//   提示升级客户端。只改打开的项，每页原来的其他参数保留（灰度只写彩色的页，书脊阴影、背景白化、锐化不写 1 位黑白的页：开不开
//   一样，client/BRIDGE.md）。选中的页里有已驳回的写"其中 n 页已驳回，处理后回去再审"。
// - 预览选中的前 3 页：`imageedit_batch_preview`（处理前后并排），翻页、刷新；开关变了停 300 毫秒自动重取；superseded 忽略；
//   changed: false 写"这一页不会变"。
// - "开始处理 n 页"：`imageedit_batch_start`（label 是文件夹路径）。一批最多 2000 页；有一批在处理、撤销时不能开始；上一批
//   暂停着没做完时先确认（开始新的一批后上一批不再显示，也不能继续、撤销了）。
// 截图脚本用的属性：data-testid=batch-panel（data-ops：JSON）；batch-op（data-op：rotate、deskew、dewarp、holes、crop、spine、despeckle、
// whiten、adjust、grayscale、sharpen、binarize；data-on）、batch-rotate（data-value：270、90、180、auto）、batch-crop-mode（data-mode）；
// batch-clean（data-unsupported）、batch-clean-level（data-op：despeckle、whiten；data-level）；batch-color、batch-adjust（data-op：brightness、contrast；数字框）、
// batch-adjust-zero、batch-gray-binarize；batch-sharpen-level（data-level）、batch-sharpen-note；batch-binarize-mode（data-mode：auto、manual）、batch-binarize-threshold（数字框）、
// batch-binarize-auto、batch-binarize-warn、batch-clean-old；batch-rejected；batch-preview（data-state：idle、loading、ready、error；
// data-file-id、data-changed）、batch-preview-prev/next/refresh、batch-preview-unchanged、batch-preview-pos；batch-start（data-reason）。
import { ChevronLeftIcon, ChevronRightIcon, LoaderCircleIcon, PlayIcon, RefreshCwIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import {
  ADJUST_MAX,
  BINARIZE_WARN,
  clampAdjust,
  clampThreshold,
  CLEAN_LEVELS,
  type CleanLevel,
  CLEANUP_TOO_OLD,
  cleanupUnsupported,
  GRAY_BINARIZE_NOTE,
  LEVEL_LABEL,
  noteCleanupUnsupported,
  SHARPEN_NOTE,
  shellErrorCode,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
} from '@/lib/imageedit'
import {
  afterSummary,
  type BatchOps,
  type BatchPreview,
  batchErrorText,
  batchPreview,
  isUnsupported,
  MAX_BATCH_PAGES,
  rememberBatchNames,
} from '@/lib/imagebatch'

import type { ImageBatch } from './useImageBatch'
import type { PageRow } from './useSubtreePages'

const props = defineProps<{
  batch: ImageBatch
  projectId: string
  /** 选中的页，按显示的顺序。 */
  rows: PageRow[]
  /** 文件夹路径（批次的说明）。 */
  label: string
}>()

const emit = defineEmits<{ started: [] }>()

// ---------- 开关 ----------

const rotateOn = ref(false)
/** 'auto' 是自动转正（M13）。 */
const rotate = ref<90 | 180 | 270 | 'auto'>(90)
const deskewOn = ref(true)
// 弯曲矫正、书脊阴影（M14）：默认都关。
const dewarpOn = ref(false)
const spineOn = ref(false)
// 去装订孔、颜色一组（M13）：默认都关。
const holesOn = ref(false)
const cropOn = ref(true)
const cropMode = ref<'cut' | 'fill'>('cut')
/** 有档的几项：去噪点、背景白化（M12-5）、锐化（M14，在颜色一组里）。 */
type LevelOp = 'despeckle' | 'whiten' | 'sharpen'
// 清理（M12-5）、锐化（M14）：默认都关；锐化默认小。
const cleanOn = reactive<Record<LevelOp | 'binarize', boolean>>({ despeckle: false, whiten: false, sharpen: false, binarize: false })
const levels = reactive<Record<LevelOp, CleanLevel>>({ despeckle: 'medium', whiten: 'medium', sharpen: 'small' })
const binMode = ref<'auto' | 'manual'>('auto')
const threshold = ref(128)
const adjustOn = ref(false)
const adjustVal = reactive({ brightness: 0, contrast: 0 })
const grayOn = ref(false)

/** 亮度对比度开着、两项都是 0（不能开始）。 */
const adjustZero = computed(() => adjustOn.value && !clampAdjust(adjustVal.brightness) && !clampAdjust(adjustVal.contrast))

const ops = computed<BatchOps>(() => {
  const o: BatchOps = {}
  if (rotateOn.value && rotate.value === 'auto') o.orient = true
  else if (rotateOn.value && rotate.value !== 'auto') o.rotate = rotate.value
  if (deskewOn.value) o.deskew = true
  if (dewarpOn.value) o.dewarp = true
  if (holesOn.value) o.holes = true
  if (cropOn.value) o.crop = { mode: cropMode.value }
  if (spineOn.value) o.spine = true
  if (cleanOn.despeckle) o.despeckle = levels.despeckle
  if (cleanOn.whiten) o.whiten = levels.whiten
  if (adjustOn.value && !adjustZero.value) o.adjust = { brightness: clampAdjust(adjustVal.brightness), contrast: clampAdjust(adjustVal.contrast) }
  if (grayOn.value) o.grayscale = true
  if (cleanOn.sharpen) o.sharpen = levels.sharpen
  if (cleanOn.binarize) o.binarize = { threshold: binMode.value === 'auto' ? 0 : clampThreshold(Number(threshold.value) || 128) }
  return o
})
const hasOps = computed(() => Object.keys(ops.value).length > 0)

/** 改了亮度、对比度的数字就打开这一项；离开时规整到 −100～100。 */
function onAdjustInput() {
  adjustOn.value = true
}
function fixAdjust() {
  adjustVal.brightness = clampAdjust(adjustVal.brightness)
  adjustVal.contrast = clampAdjust(adjustVal.contrast)
}

function pickRotate(v: 90 | 180 | 270 | 'auto') {
  rotate.value = v
  rotateOn.value = true
}
function pickCropMode(m: 'cut' | 'fill') {
  cropMode.value = m
  cropOn.value = true
}
function toggleClean(op: LevelOp | 'binarize') {
  if (!cleanupUnsupported.value) cleanOn[op] = !cleanOn[op]
}
function pickLevel(op: LevelOp, lv: CleanLevel) {
  if (cleanupUnsupported.value) return
  levels[op] = lv
  cleanOn[op] = true
}
function pickBinMode(m: 'auto' | 'manual') {
  if (cleanupUnsupported.value) return
  binMode.value = m
  cleanOn.binarize = true
}
/** 数字框离开时规整到 1–255。 */
function fixThreshold() {
  threshold.value = clampThreshold(Number(threshold.value) || 128)
}

// 客户端没有三个清理项（这里或修图窗口里碰到过）：关掉。
watch(
  cleanupUnsupported,
  (v) => {
    if (v) Object.assign(cleanOn, { despeckle: false, whiten: false, sharpen: false, binarize: false })
  },
  { immediate: true },
)

const rejected = computed(() => props.rows.filter((r) => r.file.review_status === 'rejected').length)

// ---------- 预览前 3 页 ----------

const targets = computed(() => props.rows.slice(0, 3))
const pos = ref(0)
watch(
  () => targets.value.length,
  (n) => {
    if (pos.value >= n) pos.value = Math.max(0, n - 1)
  },
)
const target = computed(() => targets.value[pos.value] ?? null)

const preview = ref<BatchPreview | null>(null)
/** 取到的预览是哪一页、哪组开关的。 */
const previewKey = ref<string | null>(null)
const previewError = ref<string | null>(null)
/** 出错的是哪一页、哪组开关的。 */
const errorKey = ref<string | null>(null)
let previewSeq = 0
let previewTimer: ReturnType<typeof setTimeout> | null = null

const wantKey = computed(() => (target.value && hasOps.value ? JSON.stringify([target.value.file.file_id, ops.value]) : null))

async function loadPreview() {
  const t = target.value
  const key = wantKey.value
  if (!t || !key) return
  const my = ++previewSeq
  loading.value = true
  try {
    const p = await batchPreview(t.file.file_id, ops.value)
    if (my !== previewSeq) return
    preview.value = p
    previewKey.value = key
    errorKey.value = null
  } catch (e) {
    if (my !== previewSeq || shellErrorCode(e) === 'superseded') return
    // 客户端没有三个清理项：上面的 watch 把它们关掉，按剩下的开关重取。
    if (noteCleanupUnsupported(e)) return
    errorKey.value = key
    previewError.value = isUnsupported(e) ? '这个版本的客户端没有批量预览，请升级客户端' : batchErrorText(e)
  } finally {
    if (my === previewSeq) loading.value = false
  }
}

const loading = ref(false)
/** 现在这一页、这组开关的预览：没有要预览的 idle，取到了 ready，出错了 error，否则在取（含停顿等待）。 */
const previewState = computed<'idle' | 'loading' | 'ready' | 'error'>(() => {
  const k = wantKey.value
  if (!k) return 'idle'
  if (previewKey.value === k) return 'ready'
  if (errorKey.value === k) return 'error'
  return 'loading'
})

function schedulePreview(delay = 300) {
  if (previewTimer) clearTimeout(previewTimer)
  previewTimer = setTimeout(() => {
    previewTimer = null
    void loadPreview()
  }, delay)
}

watch(
  wantKey,
  (k) => {
    if (!k) {
      previewSeq++
      loading.value = false
      return
    }
    if (k !== previewKey.value) schedulePreview(previewKey.value ? 300 : 0)
  },
  { immediate: true },
)

/** 刷新：同一页同一组开关也重取。 */
function refreshPreview() {
  previewKey.value = null
  errorKey.value = null
  schedulePreview(0)
}
onBeforeUnmount(() => {
  if (previewTimer) clearTimeout(previewTimer)
  previewSeq++
})

/** 显示的预览是现在这一页、这组开关的。 */
const shown = computed(() => (preview.value && previewKey.value === wantKey.value ? preview.value : null))

// ---------- 开始 ----------

const st = computed(() => props.batch.status.value)
const startReason = computed(() => {
  if (adjustZero.value) return '亮度、对比度不能都是 0（不调就关掉这一项）'
  if (!hasOps.value) return '先打开至少一项处理'
  if (!props.rows.length) return '先在中间选要处理的页'
  if (props.rows.length > MAX_BATCH_PAGES) return `一批最多 ${MAX_BATCH_PAGES} 页，现在选了 ${props.rows.length} 页`
  if (!props.label) return '正在读取文件夹的信息…'
  const s = st.value?.state
  if (s === 'running') return '正在处理上一批，等它做完（或暂停）再开始'
  if (s === 'undoing') return '正在撤销上一批，等它做完再开始'
  return null
})

const askNew = ref(false)
const unfinished = computed(() => {
  const s = st.value
  if (!s || (s.state !== 'paused' && s.state !== 'undo_paused')) return null
  return s
})
const askText = computed(() => {
  const s = unfinished.value
  if (!s) return ''
  const left = s.state === 'paused' ? `还有 ${s.counts.pending + s.counts.failed} 页没做完` : '撤销还没做完'
  return `上一批（${s.label}）暂停着，${left}。开始新的一批后，上一批就不在这里显示了，也不能再继续或撤销（这台电脑上的记录还留着）。`
})

function onStart() {
  if (startReason.value || props.batch.acting.value) return
  if (unfinished.value) {
    askNew.value = true
    return
  }
  void doStart()
}

async function doStart() {
  askNew.value = false
  const rows = props.rows.slice()
  const names: Record<string, string> = {}
  for (const r of rows) names[r.file.file_id] = r.folderPath ? `${r.folderPath}/${r.file.file_name}` : r.file.file_name
  try {
    const s = await props.batch.start({ projectId: props.projectId, label: props.label, fileIds: rows.map((r) => r.file.file_id), ops: { ...ops.value } })
    rememberBatchNames(s.batch_id, names)
    emit('started')
  } catch (e) {
    noteCleanupUnsupported(e)
    toast.error(`没有开始：${batchErrorText(e)}`)
  }
}
</script>

<template>
  <div class="image-batch flex flex-col gap-2" data-testid="batch-panel" :data-ops="JSON.stringify(ops)">
    <h4 class="text-xs font-semibold tracking-wide text-muted-foreground">批量处理选中的 {{ props.rows.length }} 页</h4>

    <div class="grp">
      <h5>校正</h5>
      <div class="row">
        <button type="button" class="sw" :class="{ on: rotateOn }" role="switch" :aria-checked="rotateOn" data-testid="batch-op" data-op="rotate" :data-on="rotateOn" @click="rotateOn = !rotateOn" />
        <span class="lab narrow">旋转</span>
        <span class="seg tight" role="radiogroup" aria-label="旋转">
          <button
            v-for="v in ([270, 90, 180, 'auto'] as const)"
            :key="v"
            type="button"
            role="radio"
            :aria-checked="rotateOn && rotate === v"
            :class="{ on: rotateOn && rotate === v }"
            :title="v === 'auto' ? '每页看文字的方向自己转正，测不出的页不转' : undefined"
            data-testid="batch-rotate"
            :data-value="v"
            @click="pickRotate(v)"
          >{{ v === 270 ? '左转' : v === 90 ? '右转' : v === 180 ? '180°' : '自动转正' }}</button>
        </span>
      </div>
      <div class="row">
        <button type="button" class="sw" :class="{ on: deskewOn }" role="switch" :aria-checked="deskewOn" data-testid="batch-op" data-op="deskew" :data-on="deskewOn" @click="deskewOn = !deskewOn" />
        <span class="lab">自动纠斜</span>
        <span class="val">每页自己测，小于 0.3° 不动</span>
      </div>
      <div class="row">
        <button type="button" class="sw" :class="{ on: dewarpOn }" role="switch" :aria-checked="dewarpOn" data-testid="batch-op" data-op="dewarp" :data-on="dewarpOn" @click="dewarpOn = !dewarpOn" />
        <span class="lab">弯曲矫正</span>
        <span class="val">每页自己测，测不出的不矫正</span>
      </div>
      <div class="row">
        <button type="button" class="sw" :class="{ on: holesOn }" role="switch" :aria-checked="holesOn" data-testid="batch-op" data-op="holes" :data-on="holesOn" @click="holesOn = !holesOn" />
        <span class="lab">去装订孔</span>
        <span class="val">每页自己找，填成纸色</span>
      </div>
      <div class="row">
        <button type="button" class="sw" :class="{ on: cropOn }" role="switch" :aria-checked="cropOn" data-testid="batch-op" data-op="crop" :data-on="cropOn" @click="cropOn = !cropOn" />
        <span class="lab">去黑边</span>
        <span class="seg" role="radiogroup" aria-label="去黑边的方式">
          <button
            v-for="m in (['cut', 'fill'] as const)"
            :key="m"
            type="button"
            role="radio"
            :aria-checked="cropOn && cropMode === m"
            :class="{ on: cropOn && cropMode === m }"
            data-testid="batch-crop-mode"
            :data-mode="m"
            @click="pickCropMode(m)"
          >{{ m === 'cut' ? '裁掉' : '涂白' }}</button>
        </span>
      </div>
    </div>
    <div class="grp" data-testid="batch-clean" :data-unsupported="cleanupUnsupported ? 'true' : undefined">
      <h5>清理</h5>
      <div class="row">
        <button type="button" class="sw" :class="{ on: spineOn }" role="switch" :aria-checked="spineOn" data-testid="batch-op" data-op="spine" :data-on="spineOn" @click="spineOn = !spineOn" />
        <span class="lab">书脊阴影</span>
        <span class="val">靠书脊发暗的一条提亮</span>
      </div>
      <div v-for="op in (['despeckle', 'whiten'] as const)" :key="op" class="row">
        <button
          type="button"
          class="sw"
          :class="{ on: cleanOn[op] }"
          role="switch"
          :aria-checked="cleanOn[op]"
          :aria-label="op === 'despeckle' ? '去噪点' : '背景白化'"
          :disabled="cleanupUnsupported"
          data-testid="batch-op"
          :data-op="op"
          :data-on="cleanOn[op]"
          @click="toggleClean(op)"
        />
        <span class="lab">{{ op === 'despeckle' ? '去噪点' : '背景白化' }}</span>
        <span class="seg" role="radiogroup" :aria-label="op === 'despeckle' ? '去噪点的强度' : '背景白化的强度'">
          <button
            v-for="lv in CLEAN_LEVELS"
            :key="lv"
            type="button"
            role="radio"
            :aria-checked="cleanOn[op] && levels[op] === lv"
            :class="{ on: cleanOn[op] && levels[op] === lv }"
            :disabled="cleanupUnsupported"
            data-testid="batch-clean-level"
            :data-op="op"
            :data-level="lv"
            @click="pickLevel(op, lv)"
          >{{ LEVEL_LABEL[lv] }}</button>
        </span>
      </div>
      <p v-if="cleanupUnsupported" class="mt-1 text-xs leading-relaxed text-destructive" data-testid="batch-clean-old">{{ CLEANUP_TOO_OLD }}</p>
    </div>
    <div class="grp" data-testid="batch-color">
      <h5>颜色</h5>
      <div class="row">
        <button type="button" class="sw" :class="{ on: adjustOn }" role="switch" :aria-checked="adjustOn" data-testid="batch-op" data-op="adjust" :data-on="adjustOn" @click="adjustOn = !adjustOn" />
        <span class="lab">亮度对比度</span>
        <span class="val">−100～100，0 是不变</span>
      </div>
      <div class="row pl-[34px]">
        <span class="flex items-center gap-1.5">
          <template v-for="op in (['brightness', 'contrast'] as const)" :key="op">
            <span class="hint shrink-0">{{ op === 'brightness' ? '亮度' : '对比度' }}</span>
            <input
              v-model.number="adjustVal[op]"
              type="number"
              :min="-ADJUST_MAX"
              :max="ADJUST_MAX"
              step="1"
              class="h-6 w-14 rounded-md border bg-background px-1.5 font-mono text-xs"
              :aria-label="op === 'brightness' ? '亮度' : '对比度'"
              data-testid="batch-adjust"
              :data-op="op"
              @input="onAdjustInput"
              @change="fixAdjust"
            />
          </template>
        </span>
      </div>
      <p v-if="adjustZero" class="hint pl-[34px] text-destructive" data-testid="batch-adjust-zero">两项不能都是 0（不调就关掉这一项）</p>
      <div class="row">
        <button type="button" class="sw" :class="{ on: grayOn }" role="switch" :aria-checked="grayOn" data-testid="batch-op" data-op="grayscale" :data-on="grayOn" @click="grayOn = !grayOn" />
        <span class="lab">灰度</span>
        <span class="val">彩色的页转成灰度，红章变灰</span>
      </div>
      <div class="row">
        <button
          type="button"
          class="sw"
          :class="{ on: cleanOn.sharpen }"
          role="switch"
          :aria-checked="cleanOn.sharpen"
          aria-label="锐化"
          :disabled="cleanupUnsupported"
          data-testid="batch-op"
          data-op="sharpen"
          :data-on="cleanOn.sharpen"
          @click="toggleClean('sharpen')"
        />
        <span class="lab">锐化</span>
        <span class="seg" role="radiogroup" aria-label="锐化的强度">
          <button
            v-for="lv in CLEAN_LEVELS"
            :key="lv"
            type="button"
            role="radio"
            :aria-checked="cleanOn.sharpen && levels.sharpen === lv"
            :class="{ on: cleanOn.sharpen && levels.sharpen === lv }"
            :disabled="cleanupUnsupported"
            data-testid="batch-sharpen-level"
            :data-level="lv"
            @click="pickLevel('sharpen', lv)"
          >{{ LEVEL_LABEL[lv] }}</button>
        </span>
      </div>
      <p v-if="cleanOn.sharpen" class="hint pl-[34px]" data-testid="batch-sharpen-note">{{ SHARPEN_NOTE }}</p>
      <div class="row">
        <button
          type="button"
          class="sw"
          :class="{ on: cleanOn.binarize }"
          role="switch"
          :aria-checked="cleanOn.binarize"
          aria-label="二值化"
          :disabled="cleanupUnsupported"
          data-testid="batch-op"
          data-op="binarize"
          :data-on="cleanOn.binarize"
          @click="toggleClean('binarize')"
        />
        <span class="lab">二值化</span>
        <span class="seg" role="radiogroup" aria-label="二值化的阈值">
          <button
            v-for="m in (['auto', 'manual'] as const)"
            :key="m"
            type="button"
            role="radio"
            :aria-checked="cleanOn.binarize && binMode === m"
            :class="{ on: cleanOn.binarize && binMode === m }"
            :disabled="cleanupUnsupported"
            data-testid="batch-binarize-mode"
            :data-mode="m"
            @click="pickBinMode(m)"
          >{{ m === 'auto' ? '自动阈值' : '手动' }}</button>
        </span>
      </div>
      <template v-if="cleanOn.binarize">
        <div v-if="binMode === 'manual'" class="row pl-[34px]">
          <span class="hint shrink-0">阈值</span>
          <input
            v-model.number="threshold"
            type="number"
            :min="THRESHOLD_MIN"
            :max="THRESHOLD_MAX"
            step="1"
            class="h-6 w-16 rounded-md border bg-background px-1.5 font-mono text-xs"
            aria-label="二值化的阈值"
            data-testid="batch-binarize-threshold"
            @change="fixThreshold"
          />
          <span class="hint min-w-0" title="亮度低于阈值的算黑">1–255，每页用同一个</span>
        </div>
        <p v-else class="hint pl-[34px]" data-testid="batch-binarize-auto">
          每页自己算阈值{{ shown?.after.binarize_threshold != null ? `（预览这一页 ${shown.after.binarize_threshold}）` : '' }}
        </p>
        <p class="mt-1 pl-[34px] text-xs text-warn" data-testid="batch-binarize-warn">{{ BINARIZE_WARN }}</p>
      </template>
      <p v-if="grayOn && cleanOn.binarize" class="mt-1 pl-[34px] text-xs text-muted-foreground" data-testid="batch-gray-binarize">{{ GRAY_BINARIZE_NOTE }}</p>
    </div>
    <p class="hint leading-relaxed" data-testid="batch-only-on">
      只改打开的项，页上原来的其他设置保留（比如以前手动裁过的页，裁剪不变）。方向、纠斜测不出，找不到装订孔、黑边的页，这一项不变；弯曲矫正测不出、本来就直的页不矫正；原来矫正过弯曲的页转了方向、纠斜时重测；书脊阴影找不到阴影的页不变；黑白的页不做书脊阴影、背景白化、锐化。
    </p>
    <p v-if="rejected" class="rounded-md bg-destructive-soft px-2.5 py-1.5 text-xs text-destructive" data-testid="batch-rejected">
      其中 {{ rejected }} 页已驳回，处理后回去再审
    </p>

    <!-- 预览 -->
    <div
      class="grp"
      data-testid="batch-preview"
      :data-state="previewState"
      :data-file-id="target?.file.file_id"
      :data-changed="shown ? String(shown.changed) : undefined"
    >
      <h5>预览 <span class="hint font-normal">选中的前 3 页</span></h5>
      <template v-if="!target">
        <p class="hint py-4 text-center">先在中间选要处理的页</p>
      </template>
      <template v-else-if="!hasOps">
        <p class="hint py-4 text-center">先打开至少一项处理</p>
      </template>
      <template v-else>
        <div class="grid grid-cols-2 gap-1.5">
          <div v-for="side in (['before', 'after'] as const)" :key="side">
            <div class="relative flex aspect-[1/1.414] items-center justify-center overflow-hidden rounded-[3px] bg-white shadow-outline">
              <img v-if="shown" :src="shown[side].url" alt="" class="size-full object-contain" draggable="false" :data-testid="`batch-preview-${side}`" />
              <LoaderCircleIcon v-else-if="previewState === 'loading'" class="size-4 animate-spin text-muted-foreground" />
            </div>
            <p class="mt-0.5 truncate text-center text-2xs text-muted-foreground" :title="side === 'after' && shown ? afterSummary(shown) : undefined">
              <template v-if="side === 'before'">{{ target.file.file_name }} 处理前</template>
              <template v-else>处理后{{ shown ? `（${afterSummary(shown)}）` : '' }}</template>
            </p>
          </div>
        </div>
        <p v-if="shown && !shown.changed" class="mt-1 rounded bg-muted px-2 py-1 text-xs text-muted-foreground" data-testid="batch-preview-unchanged">
          这一页不会变（参数没有变化），处理时会跳过
        </p>
        <p v-if="previewState === 'error'" class="mt-1 text-xs text-destructive" data-testid="batch-preview-error">{{ previewError }}</p>
      </template>
      <div class="row mt-1.5">
        <button type="button" class="tool" :disabled="pos <= 0" aria-label="上一页" data-testid="batch-preview-prev" @click="pos--">
          <ChevronLeftIcon class="size-3.5" />
        </button>
        <span class="hint font-mono" data-testid="batch-preview-pos">{{ targets.length ? pos + 1 : 0 }} / {{ targets.length }}</span>
        <button type="button" class="tool" :disabled="pos >= targets.length - 1" aria-label="下一页" data-testid="batch-preview-next" @click="pos++">
          <ChevronRightIcon class="size-3.5" />
        </button>
        <span class="flex-1" />
        <button type="button" class="tool" :disabled="!target || !hasOps || loading" data-testid="batch-preview-refresh" @click="refreshPreview()">
          <RefreshCwIcon class="size-3" :class="loading ? 'animate-spin' : ''" />刷新预览
        </button>
      </div>
    </div>

    <Button
      class="w-full"
      :disabled="!!startReason || !!props.batch.acting.value"
      :title="startReason ?? undefined"
      data-testid="batch-start"
      :data-reason="startReason ?? undefined"
      @click="onStart"
    >
      <LoaderCircleIcon v-if="props.batch.acting.value === 'start'" class="animate-spin" /><PlayIcon v-else />开始处理 {{ props.rows.length }} 页
    </Button>
    <p v-if="startReason && props.rows.length" class="hint text-center" :class="props.rows.length > MAX_BATCH_PAGES ? 'text-destructive' : ''" data-testid="batch-start-reason">
      {{ startReason }}
    </p>

    <ConfirmDialog v-model:open="askNew" title="开始新的一批？" :description="askText" confirm-text="开始新的一批" @confirm="doStart" />
  </div>
</template>
