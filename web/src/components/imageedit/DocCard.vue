<script setup lang="ts">
// 操作栏最上面的"一键处理"（M31-4，Mockup doclite-image-oneclick.html；OpsPanel 用）：
//   - 没加时是一个大按钮（点了马上算，按现在的背景保留），下面一句做什么和"背景保留"（四档 + 滑杆，点之前就能设，记住上次的）；
//   - 加上了展开成清单：摆正、纠斜、裁边、纸边外补纸色和页边清理、去装订孔、去书脊阴影，每一步写这次做了什么（上次应用的预览里
//     一键处理的 parts；没测出东西是灰的"没有"），各有开关（关掉 = 操作 doc 的 skip），裁边那一行有"调整"（调整裁边，
//     useOpsEditor 的 startRecrop），最下面是背景保留（改它是改那一行）；"去掉"去掉一键处理。改参数都等"应用"。
//   改流程时只有"一键处理"大按钮不能点（加步骤用流程按钮的规则），流程里已经有的一键处理照样能调。
// 截图脚本用的属性：ops-doc（大按钮）、ops-doc-card、ops-doc-done、ops-doc-remove、doc-part（data-name、data-on）、doc-part-text、
// doc-part-switch（data-name）、ops-recrop、ops-doc-keep、ops-doc-keep-value、ops-doc-keep-preset（data-keep）、ops-doc-keep-slider。
import { useLocalStorage } from '@vueuse/core'
import { computed, ref, watch } from 'vue'

import { Switch } from '@/components/ui/switch'
import { type Box, DOC_PARTS, type DocPartName } from '@/lib/image-edit'

import { cropText, DOC_ACTION, docKeep, docPartText, docSkip, flattenText, KEEP_PRESETS, parseKeep, withDocKeep, withDocPart } from './ops-panel-rules'
import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{
  ed: OpsEditor
  /** 都不能点（没打开、正在算、框选、正在保存）。 */
  disabled: boolean
  /** 正在改流程：大按钮不能点。 */
  editing: boolean
}>()
const ed = props.ed

/** 一键处理那一行（加上了时）。 */
const docRow = computed(() => ed.rows.value.find((r) => r.op.type === 'doc') ?? null)

/** 上次应用的预览里一键处理的结果（每一步的 parts）。 */
const docResult = computed(() => ed.shownResult('doc'))
function partOf(name: string) {
  return docResult.value?.parts?.find((p) => p.name === name)
}
function cropDone(): string {
  const s = ed.shown.value
  return s ? cropText(s.settings_after.crop as Box | undefined, s.preview) : '裁好了'
}
/** 清单的每一行：开没开、写什么。 */
const docParts = computed(() => {
  const skip = docSkip(docRow.value?.op)
  return DOC_PARTS.map((p) => {
    const on = !skip.includes(p.name)
    return { ...p, on, ...docPartText(p.name, on, partOf(p.name), cropDone) }
  })
})
/** 做了几步（上次应用的结果里 applied 的）。 */
const docDone = computed(() => docResult.value?.parts?.filter((p) => p.status === 'applied').length ?? 0)

/** 点"一键处理"：按现在的背景保留加上（确认动作，马上算）。 */
function runDoc() {
  void ed.act({ type: 'doc', flatten: 100 - keep.value })
}
/** "去掉"：去掉一键处理那一行（等"应用"）。 */
function removeDoc() {
  if (docRow.value) ed.removeRow(docRow.value.key)
}
function togglePart(name: DocPartName, on: boolean) {
  const r = docRow.value
  if (r) ed.updateRow(r.key, withDocPart(r.op, name, on))
}

/**
 * "背景保留"（M29-3；M30-4 起点一键处理之前就能设；M31-4 加四档）：没加一键处理时是点它时用的值，记住上次设的（存在本机）；
 * 加上了时改它是改那一行（等"应用"），那一行的值跟着显示。拖滑杆时只改显示，松手才算。
 */
const savedKeep = useLocalStorage('doclite.image.doc-keep', docKeep(undefined), { serializer: { read: parseKeep, write: String } })
const keep = ref(savedKeep.value)
watch(
  () => docRow.value?.op,
  (op) => {
    if (op) keep.value = docKeep(op)
  },
)
function setKeep(v: number) {
  keep.value = v
  savedKeep.value = v
  const r = docRow.value
  if (r && docKeep(r.op) !== v) ed.updateRow(r.key, withDocKeep(r.op, v))
}
const flattenNote = computed(() => flattenText(keep.value, docRow.value ? partOf('flatten') : undefined))
</script>

<template>
  <div :class="{ 'rounded-[10px] shadow-[inset_0_0_0_1px_var(--border)]': docRow }" :data-testid="docRow ? 'ops-doc-card' : undefined">
    <template v-if="docRow">
      <div class="flex items-center gap-1.5 border-b px-2.5 py-2">
        <span class="font-semibold">{{ DOC_ACTION.label }}</span>
        <span v-if="docResult" class="text-xs text-muted-foreground" data-testid="ops-doc-done">做了 {{ docDone }} 步</span>
        <span class="flex-1" />
        <button type="button" class="text-xs font-medium text-primary hover:opacity-70 disabled:opacity-40" :disabled="props.disabled" data-testid="ops-doc-remove" @click="removeDoc()">去掉</button>
      </div>
      <div
        v-for="p in docParts"
        :key="p.name"
        class="flex min-h-[34px] items-center gap-2 border-b px-2.5 py-1.5"
        data-testid="doc-part"
        :data-name="p.name"
        :data-on="p.on ? 'true' : undefined"
      >
        <div class="min-w-0 flex-1" :class="{ 'opacity-45': !p.on }">
          <div>{{ p.label }}</div>
          <div class="text-xs" :class="p.none ? 'text-faint' : 'text-muted-foreground'" data-testid="doc-part-text">{{ p.text }}</div>
        </div>
        <button
          v-if="p.name === 'crop' && p.on"
          type="button"
          class="shrink-0 text-xs font-medium text-primary hover:opacity-70 disabled:opacity-40"
          :disabled="props.disabled"
          title="中间显示裁之前的整页，拖边、拖角改裁的范围"
          data-testid="ops-recrop"
          @click="ed.startRecrop()"
        >调整</button>
        <Switch
          :model-value="p.on"
          :disabled="props.disabled"
          :aria-label="p.label"
          data-testid="doc-part-switch"
          :data-name="p.name"
          @update:model-value="(v: boolean) => togglePart(p.name, v)"
        />
      </div>
    </template>
    <template v-else>
      <button
        type="button"
        class="h-9 w-full rounded-[9px] bg-primary text-[14px] font-semibold text-primary-foreground enabled:hover:opacity-90 disabled:opacity-40"
        :disabled="props.disabled || props.editing"
        data-testid="ops-doc"
        @click="runDoc()"
      >{{ DOC_ACTION.label }}</button>
      <p class="mt-1.5 text-xs leading-snug text-muted-foreground">{{ DOC_ACTION.what }}做完列出每一步，不要的可以单独关掉。</p>
    </template>
    <div :class="docRow ? 'px-2.5 pt-2 pb-2.5' : 'mt-2'" data-testid="ops-doc-keep">
      <div class="flex items-center gap-2" :class="{ 'text-xs text-muted-foreground': !docRow }">
        <span>{{ docRow ? '背景平滑 · 背景保留' : '背景保留' }}</span>
        <span class="flex-1" />
        <span class="tabular-nums" :class="{ 'font-semibold': docRow }" data-testid="ops-doc-keep-value">{{ keep }}%</span>
      </div>
      <div class="mt-1.5 grid grid-cols-4 gap-1">
        <button
          v-for="k in KEEP_PRESETS"
          :key="k.keep"
          type="button"
          class="h-6 rounded-[6px] text-xs disabled:opacity-40"
          :class="keep === k.keep ? 'bg-primary text-primary-foreground' : 'bg-fill hover:bg-fill-strong'"
          :disabled="props.disabled"
          data-testid="ops-doc-keep-preset"
          :data-keep="k.keep"
          @click="setKeep(k.keep)"
        >{{ k.label }}</button>
      </div>
      <input
        type="range"
        min="0"
        max="100"
        step="5"
        aria-label="背景保留"
        class="mt-2 h-[3px] w-full accent-primary"
        :value="keep"
        :disabled="props.disabled"
        data-testid="ops-doc-keep-slider"
        @input="keep = Number(($event.target as HTMLInputElement).value)"
        @change="setKeep(Number(($event.target as HTMLInputElement).value))"
      />
      <p v-if="docRow" class="mt-1 text-xs text-faint">{{ flattenNote || '100% 是原样；越往左，阴影、底灰越往这页纸的颜色拉平（不刷白）' }}</p>
    </div>
  </div>
</template>
