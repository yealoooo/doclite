<script setup lang="ts">
// 编辑器右边的操作栏（requirements 5.12"编辑器"，M33 起按 Mockup doclite-image-panel-slim.html；272px，说明全在气泡里）：
//   - 没处理时（没有操作、没在改流程）：一键处理大按钮（点了马上算，按记住的背景保留）；"流程"（标题右边"管理"= 管理流程…，
//     能管理流程时才有）和流程按钮（FlowButtons）；"+ 单项处理"弹出工具板（OpsTools）。
//   - 处理过以后："这页做了"的清单（改流程时是"流程的步骤"），一行一项、按执行的先后（OpsRow；整页的亮度、对比度并成一项），
//     参数在各自那一行上，改了马上算（useOpsEditor）；没有一键处理时标题右边有"一键处理"（点了加上）；清单下面"+ 添加处理"弹出
//     工具板（最上面另有流程）。工具板里选了"微调角度""亮度对比度"时清单里先出现那一项的滑杆（drafts，只在界面上；值为 0 不算
//     操作），× 去掉；换了图、全部还原时清掉。
//   - 底部：保存后的后果一行（ⓘ，已驳回的回去再审、锁定的件会标记；整句也在气泡里）；"全部还原 · 存为流程（能管理流程时；没有
//     能存的行、正在改流程时置灰）· 历史版本"。
// 原地编辑器（ImageEditor）和 /image 用同一个，状态在 useOpsEditor；按钮、行上的字、气泡等规则在 ops-panel-rules，这一页的版本
// （历史版本、恢复、保存的后果）在 useEditVersions。
//
// - 处理流程（Mockup doclite-image-flows.html）：manageFlows（/image、有菜单 image.flows）且取到了服务器的流程时，"流程"标题右边
//   有"管理"（FlowManageSheet：开关显示为按钮、改、删除），底部有"存为流程"（FlowSaveSheet）。"改"在这一页上进入改流程（顶上的一条
//   在 /image 的 FlowEditBanner）：操作行就是流程的几步，校正几步排在前面、按住 ⋮⋮ 拖动排先后（useDragReorder；把手能聚焦，按 ↑ ↓
//   上移、下移；拖到一半被打断不改），清理和调颜色的几步按引擎的固定顺序排、不能拖；要在图上画的行气泡里写"不存进流程"。改流程时
//   流程按钮、一键处理、历史版本、"管理"不能点（免得和自己正在改的撞上）。
// - file：正在修的是项目里的哪一页（本机图片不给）。给了才有"历史版本"和保存后果那一句：这里取它的 snapshots 和归类信息。
//   历史版本里点一版在中间看它（imageedit_preview），"恢复为当前"调 restore 接口；有没保存的操作时进历史版本先确认放弃。
// - 历史版本：每版的几步（imageops_history）；中间正在看的那一版一步一行，指着一步在图上亮出位置
//   （imageops_compare(上一版, 这一版) 的 right marks，按版本记住），点一下放大过去；每版的"对比"发 compare（它和它的上一版），
//   编辑器里打开对比。
// - 说明气泡（OpsBubble，什么时候弹出见 useHoverBubble；这里把 enter、leave 提供给里面的组件）：指着按钮、流程、清单的一行、
//   保存后果那一行时弹出，写做什么、这一行的结果、提醒、做不了的原因；键盘聚焦时也弹。
// - 做不了的工具置灰，气泡写原因：1 位黑白的图不能去书脊阴影、去底色、锐化、文字增强；不是彩色的图不能印章增强；
//   文字增强另要文字检测模型（imageops_models 说用不了时写它给的原因）。印章增强只加深服务器找到的章：本机图片做不了；
//   进来时问一次 imageops_seals，还没回答、说不能时置灰、写原因。
// 截图脚本用的属性：data-testid=ops-panel（data-pane：ops、versions；data-busy；data-flow-edit：正在改的流程名；data-ops：各行的
// type:status）；ops-doc（没处理时的一键处理大按钮）、ops-doc-link（清单标题右边的一键处理）、ops-flow-manage（流程的"管理"）、
// ops-heading、ops-list；ops-after；ops-reset、ops-save-flow、ops-versions、versions-back；工具板见 OpsTools，流程按钮见 FlowButtons，
// 清单的行见 OpsRow，历史版本里的见 EditVersions。
import { ChevronLeftIcon, InfoIcon } from '@lucide/vue'
import { useLocalStorage } from '@vueuse/core'
import { computed, provide, reactive, ref, shallowRef, watch } from 'vue'
import { toast } from 'vue-sonner'

import type { ImageFlow } from '@/api/image-flows'
import type { EditResponse, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { useDragReorder } from '@/composables/useDragReorder'
import { EDIT_NOTE } from '@/lib/edit-note'
import { type EditTarget, type ModelsStatus, opLabel, type SealsStatus } from '@/lib/image-edit'
import { fetchSealsStatus, modelsStatus } from '@/lib/image-edit-bridge'
import { flowSteps, isGeoOp, stepRows } from '@/lib/image-flow'
import { useImageFlowsStore } from '@/stores/image-flows'

import EditVersions from './EditVersions.vue'
import FlowButtons from './FlowButtons.vue'
import FlowManageSheet from './FlowManageSheet.vue'
import FlowSaveSheet from './FlowSaveSheet.vue'
import OpsBubble from './OpsBubble.vue'
import {
  type Action,
  actionBubble,
  actionOffReason,
  actionOn,
  type Bubble,
  clientOldSteps,
  DOC_ACTION,
  docKeep,
  flowStepsOf,
  panelItems,
  parseKeep,
  type SliderTool,
} from './ops-panel-rules'
import OpsRow from './OpsRow.vue'
import OpsTools from './OpsTools.vue'
import { useEditVersions } from './useEditVersions'
import { BUBBLE_HOST, bubbleHint, useHoverBubble } from './useHoverBubble'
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

// ---------- 工具 ----------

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
}))

/** 这个按钮为什么做不了（null：能做）。 */
function offReason(a: Action): string | null {
  return actionOffReason(a, actionCtx.value)
}

/** 工具板里选了、还没拖过的滑杆（微调角度、亮度对比度）：清单里先出现那一项。换了图时清掉。 */
const drafts = ref(new Set<SliderTool>())
watch(
  () => ed.source.value,
  () => (drafts.value = new Set()),
)
function dropDraft(t: SliderTool) {
  const next = new Set(drafts.value)
  next.delete(t)
  drafts.value = next
}

function isOn(a: Action): boolean {
  return actionOn(a, ed.rows.value, drafts.value)
}

/** 工具板里选了一项：滑杆的两项在清单里出现，别的同原来的动作按钮（要在图上画的进框选）。 */
function pick(a: Action) {
  if (a.slider) drafts.value = new Set(drafts.value).add(a.slider)
  else if (a.frame) void ed.startFrame(a.frame)
  else if (a.op) void ed.act({ ...a.op })
}

// ---------- 说明气泡 ----------

const panelEl = ref<HTMLElement>()
const { hover, shown: bubbleShown, enter, leave, hide: hideBubble } = useHoverBubble<() => Bubble>()
const host = { enter, leave }
provide(BUBBLE_HOST, host)
const hint = bubbleHint(host)
const bubble = computed<Bubble | null>(() => hover.value?.target() ?? null)

// ---------- 一键处理 ----------

/** 背景保留（M29-3、M30-4）：记住上次设的（本机），点一键处理时按它；一键处理那一行上改了也记成它。 */
const savedKeep = useLocalStorage('doclite.image.doc-keep', docKeep(undefined), { serializer: { read: parseKeep, write: String } })
const hasDoc = computed(() => ed.rows.value.some((r) => r.op.type === 'doc'))

function runDoc() {
  void ed.act({ type: 'doc', flatten: 100 - savedKeep.value })
}

// ---------- 处理流程 ----------

const flows = useImageFlowsStore()
// 打开编辑器、进 /image 时取一次（取不到时只有内置的清理背景）。
void flows.load()

const editing = computed(() => !!ed.flowEdit.value)

function runFlow(f: ImageFlow) {
  void ed.applyFlow(f.flow_name, flowStepsOf(f.steps, offReason))
}

/** 管理、存为流程：/image、有权限、取到了服务器的流程（旧服务器只有内置的清理背景，不能存、管理）。 */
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

/** 现在能进改流程：有一页打开着、没在算、没在框选、没在保存，也没在改别的流程（改流程时"管理"本身不能点）。 */
const canEditFlow = computed(() => ed.ready.value && !ed.busy.value && !ed.frame.value && !props.disabled && !editing.value)

// ---------- 这页做了 ----------

/** 清单的各项（改流程时校正的在前）。 */
const items = computed(() => panelItems(ed.rows.value, editing.value, drafts.value))
/** 有清单（处理过、改流程、工具板里选了滑杆）；没有时是没处理的样子。 */
const listed = computed(() => editing.value || items.value.length > 0)

/** 校正几行的先后（显示的先后，就是 ed.rows 里的先后）：按住把手拖动、按 ↑ ↓ 排。 */
const geoKeys = computed(() => items.value.flatMap((x) => (x.kind === 'op' && isGeoOp(x.r.op) ? [x.r.key] : [])))
const dnd = useDragReorder({ keys: () => geoKeys.value, rows: '[data-geo]', disabled: () => off.value, reorder: (keys) => ed.reorderRows(keys) })

function resetAll() {
  drafts.value = new Set()
  ed.resetAll()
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
      <div class="min-h-0 flex-1 overflow-y-auto px-4 pt-3.5 pb-4" @scroll="hideBubble()">
        <template v-if="!listed">
          <button
            type="button"
            class="h-[38px] w-full rounded-[9px] bg-primary text-[14px] font-semibold text-primary-foreground enabled:hover:opacity-90 disabled:opacity-40"
            :disabled="off"
            data-testid="ops-doc"
            v-bind="hint(() => actionBubble(DOC_ACTION, null, false))"
            @click="runDoc()"
          >{{ DOC_ACTION.label }}</button>
          <div class="mt-[18px] mb-1.5 flex h-[22px] items-center text-xs font-semibold text-muted-foreground">
            流程<span class="flex-1" />
            <button
              v-if="canManage"
              type="button"
              class="text-xs font-medium text-primary hover:opacity-70 disabled:opacity-40"
              :disabled="!!props.disabled"
              data-testid="ops-flow-manage"
              @click="flowManageOpen = true"
            >管理</button>
          </div>
          <FlowButtons :disabled="off" :editing="editing" @run="runFlow" />
          <div class="mt-2">
            <OpsTools
              label="单项处理"
              :with-flows="false"
              :can-manage="canManage"
              :editing="editing"
              :disabled="off"
              :off-reason="offReason"
              :is-on="isOn"
              @pick="pick"
              @closed="hideBubble()"
            />
          </div>
        </template>
        <template v-else>
          <div class="mb-1 flex h-[22px] items-center text-xs font-semibold text-muted-foreground" data-testid="ops-heading">
            {{ editing ? '流程的步骤' : '这页做了' }}<span class="flex-1" />
            <button
              v-if="!hasDoc"
              type="button"
              class="text-xs font-medium text-primary hover:opacity-70 disabled:opacity-40"
              :disabled="off || editing"
              data-testid="ops-doc-link"
              v-bind="hint(() => actionBubble(DOC_ACTION, null, false))"
              @click="runDoc()"
            >{{ DOC_ACTION.label }}</button>
          </div>
          <div :ref="dnd.listEl" data-testid="ops-list">
            <OpsRow
              v-for="it in items"
              :key="it.key"
              :ed="ed"
              :item="it"
              :off="off"
              :editing="editing"
              :dnd="dnd"
              @drop-draft="dropDraft"
              @keep="(v) => (savedKeep = v)"
            />
          </div>
          <OpsTools
            label="添加处理"
            with-flows
            :can-manage="canManage"
            :editing="editing"
            :disabled="off"
            :off-reason="offReason"
            :is-on="isOn"
            @pick="pick"
            @flow="runFlow"
            @manage="flowManageOpen = true"
            @closed="hideBubble()"
          />
        </template>
      </div>
      <div
        v-if="afterText.length"
        class="flex shrink-0 items-center gap-1.5 border-t px-4 py-[7px] text-xs text-muted-foreground"
        tabindex="0"
        data-testid="ops-after"
        v-bind="hint(() => ({ title: '保存以后', what: afterText.join('；') }))"
      >
        <InfoIcon class="size-3.5 shrink-0" />
        <span class="truncate">{{ afterText.join('；') }}</span>
      </div>
      <div class="flex shrink-0 items-center gap-3.5 border-t px-4 py-2.5">
        <button type="button" class="font-medium text-primary hover:opacity-70 disabled:opacity-40" :disabled="off || !ed.dirty.value" data-testid="ops-reset" @click="resetAll()">全部还原</button>
        <button
          v-if="canManage"
          type="button"
          class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
          :disabled="!canSaveFlow || !!props.disabled"
          data-testid="ops-save-flow"
          @click="flowSaveOpen = true"
        >存为流程</button>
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
