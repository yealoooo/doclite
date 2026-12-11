<script setup lang="ts">
// "这页做了"清单的一项（OpsPanel 用；Mockup doclite-image-panel-slim.html）：名字（这一页没起作用的是灰的，有提醒的旁边一个橙色
// 小点）、参数（轻 / 中 / 重、裁掉 / 涂白、黑白的自动 / 手动和阈值）、正在算时转圈、×（悬停或键盘聚焦这一项才出现）；下面是这一项的
// 第二行：
//   - 一键处理：只露"裁边 [调整]"（调整裁边，useOpsEditor 的 startRecrop）和"背景保留"滑杆（0～100%，松手算，改了也记成下次点一键
//     处理用的值）；做了哪几步、没做哪几步在气泡里；
//   - 微调角度、亮度对比度：滑杆（松手算）；还没拖过（值为 0，不算操作）时也显示，× 去掉；
//   - 能框选的（去噪、锐化、文字增强、亮度对比度）："整页 · 只框一块"或"只处理框里 n 处 · 改范围 · 整页"；
//   - 擦除、照片框、章框："n 处 · 改范围"。
// 说明（做什么、这一页没有、测不了的原因、改流程时"不存进流程"、照片框章框几个）、提醒都在气泡里。改流程时校正几步前面有拖动的把手
// （拖动的说明在把手的气泡里）。
// 截图脚本用的属性：op-row（data-type、data-index、data-status、data-area：框选的行是 true、data-geo）、op-drag（data-key）、op-caution、
// op-value、op-busy、op-level（data-level）、op-mode（data-mode）、op-threshold-mode（data-mode）、op-threshold、op-remove；
// op-scope（data-scope：page、area）、op-area-count、op-area-edit；op-boxes、op-boxes-edit；ops-recrop；滑杆见 SliderLine（op-slider、
// slider-value，data-kind：angle、brightness、contrast，一键处理的背景保留是 keep）。
import { LoaderCircleIcon, XIcon } from '@lucide/vue'
import { computed } from 'vue'

import type { DragReorder } from '@/composables/useDragReorder'
import {
  ADJUST_MAX,
  angleText,
  type Box,
  type CropMode,
  DESKEW_MAX,
  DESKEW_STEP,
  isAreaOp,
  isAreaType,
  isLevelOp,
  type Level,
  LEVEL_LABEL,
  LEVELS,
  type Op,
  signedText,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
} from '@/lib/image-edit'
import { isGeoOp } from '@/lib/image-flow'

import DragHandle from './DragHandle.vue'
import {
  ADJUST_KINDS,
  type Bubble,
  clampThreshold,
  cropText,
  docBubble,
  docKeep,
  DRAG_BUBBLE,
  MODES,
  type PanelItem,
  photoText,
  rowBubble,
  rowCaution,
  rowDim,
  rowLabel,
  rowNote,
  rowValue,
  sealText,
  SLIDERS,
  type SliderTool,
  sliderToolBubble,
  withDocKeep,
} from './ops-panel-rules'
import type { OpRow } from './ops-rules'
import SliderLine from './SliderLine.vue'
import { useBubbleHint } from './useHoverBubble'
import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{
  ed: OpsEditor
  item: PanelItem
  /** 都不能点（没打开、正在测、框选、正在保存）。 */
  off: boolean
  /** 正在改流程。 */
  editing: boolean
  dnd: DragReorder<number>
}>()
const emit = defineEmits<{
  /** 去掉还没拖过的滑杆那一项。 */
  dropDraft: [tool: SliderTool]
  /** 一键处理的背景保留改了（记住，下次点一键处理用）。 */
  keep: [value: number]
}>()
const ed = props.ed
const hint = useBubbleHint()

/** 这一项的那一行（一键处理、别的操作、拖过的微调角度）。 */
const row = computed<OpRow | null>(() => (props.item.kind === 'adjust' ? null : props.item.r))
const index = computed(() => (props.item.kind === 'adjust' ? -1 : props.item.i))
const op = computed<Op | null>(() => row.value?.op ?? null)
const status = computed(() => (index.value >= 0 ? ed.rowStatus(index.value) : null))
const keys = computed(() => (props.item.kind === 'adjust' ? props.item.parts.map((r) => r.key) : row.value ? [row.value.key] : []))
const type = computed(() => (props.item.kind === 'angle' ? 'deskew_by' : props.item.kind === 'adjust' ? 'adjust' : op.value!.type))
const geo = computed(() => props.editing && !!op.value && isGeoOp(op.value))
const spinning = computed(() => ed.stale.value && ed.changing.value !== null && keys.value.includes(ed.changing.value))

const label = computed(() => {
  if (props.item.kind === 'angle') return '微调角度'
  if (props.item.kind === 'adjust') return '亮度对比度'
  return op.value!.type === 'doc' ? '一键处理' : rowLabel(row.value!)
})

/** 一键处理裁掉了多少（气泡用）。 */
function cropDone(): string {
  const s = ed.shown.value
  return s ? cropText(s.settings_after.crop as Box | undefined, s.preview) : '裁好了'
}

const bubble = (): Bubble => {
  const it = props.item
  if (it.kind === 'adjust' || (it.kind === 'angle' && !it.r)) return sliderToolBubble(it.kind === 'adjust' ? 'adjust' : 'angle')
  const r = it.r!
  if (r.op.type === 'doc') return docBubble(r.op, ed.rowResult(it.i), cropDone)
  const note = rowNote(r.op, status.value, ed.rowReason(it.i), props.editing)
  let extra = ''
  if ((r.op.type === 'whiten' || r.op.type === 'binarize') && !ed.bwOriginal.value) extra = photoText(r.op.type, ed.shown.value?.boxes?.photos.length ?? null)
  else if (r.op.type === 'seal') extra = sealText(ed.shown.value?.boxes?.seals.length ?? null)
  return rowBubble(r, note, extra)
}

function remove() {
  if (keys.value.length) ed.removeRows(keys.value)
  if (props.item.kind !== 'op') emit('dropDraft', props.item.kind)
}

// ---------- 参数 ----------

function setLevel(level: Level) {
  const o = op.value
  if (o && isLevelOp(o) && o.level !== level) ed.updateRow(row.value!.key, { ...o, level })
}
function setMode(mode: CropMode) {
  const o = op.value
  if ((o?.type === 'crop' || o?.type === 'crop_auto') && o.mode !== mode) ed.updateRow(row.value!.key, { ...o, mode })
}
/** 黑白：自动 ↔ 手动（手动从这次预览的阈值起：自动时是整页一个阈值的等价值，实际按局部定）。 */
function setThresholdMode(manual: boolean) {
  const o = op.value
  if (o?.type !== 'binarize' || o.threshold > 0 === manual) return
  const used = ed.rowResult(index.value)?.value
  ed.updateRow(row.value!.key, { type: 'binarize', threshold: manual ? clampThreshold(used ?? 128) : 0 })
}
function setThreshold(raw: string) {
  const v = Math.round(Number(raw))
  if (op.value?.type !== 'binarize' || !Number.isFinite(v)) return
  ed.updateRow(row.value!.key, { type: 'binarize', threshold: clampThreshold(v) })
}

// ---------- 一键处理 ----------

function setKeep(v: number) {
  const o = op.value!
  emit('keep', v)
  if (docKeep(o) !== v) ed.updateRow(row.value!.key, withDocKeep(o, v))
}

// ---------- 框选、框 ----------

/** 能框选的：整页 / 只框一块。 */
const scoped = computed(() => (props.item.kind === 'adjust' ? true : !!op.value && isAreaType(op.value.type)))
const area = computed(() => !!op.value && isAreaOp(op.value))
const areaCount = computed(() => (op.value && isAreaOp(op.value) ? op.value.boxes.length : 0))
/** 整页的亮度对比度还没拖过（两个都是 0）：不能只框一块。 */
const noAdjust = computed(() => props.item.kind === 'adjust' && !props.item.parts.length)

function toArea() {
  const key = keys.value[0]
  if (key !== undefined) void ed.startAreaFrame(key)
}

/** 擦除、照片框、章框的第二行："n 处 · 改范围"。 */
const boxes = computed(() => {
  const o = op.value
  if (o?.type === 'erase') return { n: o.boxes.length, edit: () => ed.startEraseEdit(row.value!.key) }
  const b = ed.shown.value?.boxes
  if (o?.type === 'photo_boxes') return { n: b?.photos.length ?? null, edit: () => ed.startFrame('photos') }
  if (o?.type === 'seal_boxes') return { n: b?.seals.length ?? null, edit: () => ed.startFrame('seals') }
  return null
})

// ---------- 滑杆 ----------

function adjustValue(kind: 'brightness' | 'contrast'): number {
  const o = op.value
  if (o?.type === 'adjust' && 'boxes' in o) return o[kind]
  return ed.sliderValue(kind)
}
function setAdjust(kind: 'brightness' | 'contrast', v: number) {
  const o = op.value
  if (o?.type === 'adjust' && 'boxes' in o) ed.setAreaAdjust(row.value!.key, kind, v)
  else ed.setSlider(kind, v)
}
const LINK = 'font-medium text-primary hover:opacity-70 disabled:opacity-40'
</script>

<template>
  <div
    class="group border-b last:border-b-0"
    :class="{
      'opacity-50': row && props.dnd.dragging.value === row.key,
      'shadow-[inset_0_2px_0_var(--primary)]': row && props.dnd.lineOf(row.key) === 'top',
      'shadow-[inset_0_-2px_0_var(--primary)]': row && props.dnd.lineOf(row.key) === 'bottom',
    }"
    data-testid="op-row"
    :data-type="type"
    :data-index="index >= 0 ? index : undefined"
    :data-status="status ?? undefined"
    :data-area="area ? 'true' : undefined"
    :data-geo="geo ? 'true' : undefined"
  >
    <div class="flex min-h-9 items-center gap-1.5" v-bind="hint(bubble)">
      <DragHandle
        v-if="geo"
        :dnd="props.dnd"
        :item="row!.key"
        class="-ml-1"
        :disabled="props.off"
        data-testid="op-drag"
        :data-key="row!.key"
        v-bind="hint(() => DRAG_BUBBLE)"
      />
      <span class="shrink-0 font-medium" :class="{ 'text-faint': rowDim(status) }">{{ label }}</span>
      <span v-if="op && rowCaution(op)" class="size-1.5 shrink-0 rounded-full bg-warn" data-testid="op-caution" />
      <span v-if="row && rowValue(row)" class="truncate text-xs text-muted-foreground tabular-nums" data-testid="op-value">{{ rowValue(row) }}</span>
      <span class="flex-1" />
      <LoaderCircleIcon v-if="spinning" class="size-3.5 shrink-0 animate-spin text-muted-foreground" data-testid="op-busy" />
      <span v-if="op && isLevelOp(op)" class="ui-seg sm">
        <button
          v-for="l in LEVELS"
          :key="l"
          type="button"
          :class="{ on: op.level === l }"
          :disabled="props.off"
          data-testid="op-level"
          :data-level="l"
          @click="setLevel(l)"
        >{{ LEVEL_LABEL[l] }}</button>
      </span>
      <span v-else-if="op?.type === 'crop' || op?.type === 'crop_auto'" class="ui-seg sm">
        <button
          v-for="m in MODES"
          :key="m.key"
          type="button"
          :class="{ on: op.mode === m.key }"
          :disabled="props.off"
          data-testid="op-mode"
          :data-mode="m.key"
          @click="setMode(m.key)"
        >{{ m.label }}</button>
      </span>
      <template v-else-if="op?.type === 'binarize'">
        <input
          v-if="op.threshold > 0"
          type="number"
          class="h-6 w-11 rounded-md bg-fill px-1.5 text-right text-xs tabular-nums outline-none"
          :min="THRESHOLD_MIN"
          :max="THRESHOLD_MAX"
          :value="op.threshold"
          :disabled="props.off"
          aria-label="阈值"
          data-testid="op-threshold"
          @change="setThreshold(($event.target as HTMLInputElement).value)"
        />
        <span class="ui-seg sm">
          <button type="button" :class="{ on: op.threshold === 0 }" :disabled="props.off" data-testid="op-threshold-mode" data-mode="auto" @click="setThresholdMode(false)">自动</button>
          <button type="button" :class="{ on: op.threshold > 0 }" :disabled="props.off" data-testid="op-threshold-mode" data-mode="manual" @click="setThresholdMode(true)">手动</button>
        </span>
      </template>
      <button
        type="button"
        class="-mr-1 flex size-5 shrink-0 items-center justify-center rounded text-faint opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 hover:text-foreground disabled:opacity-0"
        :disabled="props.off"
        :aria-label="`去掉${label}`"
        data-testid="op-remove"
        @click="remove()"
      ><XIcon class="size-3" /></button>
    </div>

    <div v-if="op?.type === 'doc'" class="pb-2">
      <div class="flex h-[30px] items-center text-xs text-muted-foreground">
        <span>裁边</span>
        <span class="flex-1" />
        <button type="button" :class="LINK" :disabled="props.off" data-testid="ops-recrop" @click="ed.startRecrop()">调整</button>
      </div>
      <SliderLine
        label="背景保留"
        kind="keep"
        :value="docKeep(op)"
        :min="0"
        :max="100"
        :step="5"
        :format="(v) => `${v}%`"
        :disabled="props.off"
        @commit="setKeep"
      />
    </div>

    <div v-else-if="props.item.kind === 'angle'" class="pb-1.5">
      <SliderLine
        :label="SLIDERS.angle.label"
        kind="angle"
        :value="ed.sliderValue('angle')"
        :min="-DESKEW_MAX"
        :max="DESKEW_MAX"
        :step="DESKEW_STEP"
        :format="angleText"
        :disabled="props.off"
        @commit="(v) => ed.setSlider('angle', v)"
      />
    </div>

    <div v-else-if="type === 'adjust'">
      <SliderLine
        v-for="k in ADJUST_KINDS"
        :key="k"
        :label="SLIDERS[k].label"
        :kind="k"
        :value="adjustValue(k)"
        :min="-ADJUST_MAX"
        :max="ADJUST_MAX"
        :step="1"
        :format="signedText"
        :disabled="props.off"
        @commit="(v) => setAdjust(k, v)"
      />
    </div>

    <div v-if="scoped" class="-mt-0.5 flex items-center gap-2 pb-2 text-xs text-muted-foreground">
      <template v-if="area">
        <span class="tabular-nums" data-testid="op-area-count">只处理框里 {{ areaCount }} 处</span>
        <button type="button" :class="LINK" :disabled="props.off" data-testid="op-area-edit" @click="toArea()">改范围</button>
        <span class="flex-1" />
        <button type="button" :class="LINK" :disabled="props.off" data-testid="op-scope" data-scope="page" @click="ed.setPageScope(row!.key)">整页</button>
      </template>
      <template v-else>
        <span>整页</span>
        <span class="flex-1" />
        <button type="button" :class="LINK" :disabled="props.off || noAdjust" data-testid="op-scope" data-scope="area" @click="toArea()">只框一块</button>
      </template>
    </div>
    <div v-else-if="boxes" class="-mt-0.5 flex items-center gap-2 pb-2 text-xs text-muted-foreground">
      <span class="tabular-nums" data-testid="op-boxes">{{ boxes.n === null ? '' : `${boxes.n} 处` }}</span>
      <span class="flex-1" />
      <button type="button" :class="LINK" :disabled="props.off" data-testid="op-boxes-edit" @click="boxes.edit()">改范围</button>
    </div>
  </div>
</template>
