<script setup lang="ts">
// "管理流程…"（requirements 5.14"处理流程"，Mockup doclite-image-flows.html）：每个流程一行——把手 ⋮⋮（按住拖动、或按 ↑ ↓
// 排按钮的先后，放下马上 PUT image-flows/order，先按拖好的显示；没成时提示、重取）、名字（预置的标"预置"）、
// "显示为按钮"开关（拨了马上 PATCH）、"改"（关掉面板，在当前这一页上进入改流程，由操作栏做）、"删除"（预置的没有；先确认）。
// 409 conflict（别人刚改过、删了）时提示、重取列表。
// 有文件夹用它自动处理的写"n 个文件夹在用"；删在用的流程，服务器回 409 invalid_state 带 details.folders 时确认框里改成
// 列出那些文件夹（项目名、路径）、说明先改掉再删。
// 别人改了流程时列表跟着刷新（stores/image-flows 收到实时事件后重取）。
// 截图脚本用的属性：data-testid=flow-manage-sheet；flow-row（data-name、data-preset、data-flow-id）、flow-drag（把手）、flow-in-use（data-count）、
// flow-switch、flow-edit、flow-delete；flow-in-use-folders（flow-in-use-folder）；flow-manage-done。
import { GripVerticalIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref } from 'vue'
import { toast } from 'vue-sonner'

import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import { deleteImageFlow, type FlowInUseFolder, type ImageFlow, reorderImageFlows, updateImageFlow } from '@/api/image-flows'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Switch } from '@/components/ui/switch'
import { EDIT_NOTE } from '@/lib/edit-note'
import { flowTip } from '@/lib/image-flow'
import { useImageFlowsStore } from '@/stores/image-flows'

import { dropIndex, dropLine as dropLineOf, moveKey } from './ops-panel-rules'

const props = defineProps<{
  /** 现在能进改流程（有一页打开着、没在保存）。 */
  canEdit: boolean
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ edit: [flow: ImageFlow] }>()

const flows = useImageFlowsStore()
const list = computed(() => flows.items ?? [])
const pending = ref<string | null>(null)

function failed(e: unknown, what: string) {
  if (handledGlobally(e)) return
  if (isApiError(e, 'conflict') || isApiError(e, 'not_found')) toast.error(`${what}没成：这个流程刚被别人改过或删了，已重新载入`, EDIT_NOTE)
  else toast.error(errorMessage(e), EDIT_NOTE)
}

async function setButton(f: ImageFlow, on: boolean) {
  if (pending.value) return
  pending.value = f.id
  try {
    await updateImageFlow(f.id, { show_button: on, expected_updated_at: f.updated_at }, HANDLE_ALL)
  } catch (e) {
    failed(e, on ? '显示为按钮' : '不显示为按钮')
  } finally {
    await flows.load()
    pending.value = null
  }
}

// ---------- 排先后：按住把手拖动，或在把手上按 ↑ ↓ ----------

const drag = reactive({ id: null as string | null, before: -1 })
const listEl = ref<HTMLElement | null>(null)
const ordering = ref(false)
const ids = computed(() => list.value.map((f) => f.id))

function dragStart(e: PointerEvent, id: string) {
  if (ordering.value || e.button !== 0) return
  e.preventDefault()
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  drag.id = id
  drag.before = ids.value.indexOf(id)
}
/** 拖到一半被打断（pointercancel、丢了指针捕获）：不改。 */
function dragAbort() {
  drag.id = null
  drag.before = -1
}
function dragMove(e: PointerEvent) {
  if (drag.id === null || !listEl.value) return
  const rows = [...listEl.value.querySelectorAll<HTMLElement>('[data-testid=flow-row]')]
  let before = rows.length
  for (let k = 0; k < rows.length; k++) {
    const b = rows[k]!.getBoundingClientRect()
    if (e.clientY < b.top + b.height / 2) {
      before = k
      break
    }
  }
  drag.before = before
}
function dragEnd() {
  const id = drag.id
  const before = drag.before
  dragAbort()
  if (id === null) return
  const from = ids.value.indexOf(id)
  if (from >= 0) void moveTo(id, dropIndex(from, before))
}
/** 键盘：把手上按 ↑ ↓ 上移、下移一格（焦点留在这个把手上）。 */
async function dragKey(e: KeyboardEvent, id: string) {
  const dir = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0
  if (!dir || ordering.value) return
  e.preventDefault()
  await moveTo(id, ids.value.indexOf(id) + dir)
  await nextTick()
  listEl.value?.querySelector<HTMLElement>(`[data-testid=flow-drag][data-flow-id="${id}"]`)?.focus()
}
function dropLine(id: string): 'top' | 'bottom' | null {
  return dropLineOf(ids.value, id, drag.id, drag.before)
}

/** 把一个流程挪到第 to 个：先按挪好的显示，再存；没成时提示、重取。 */
async function moveTo(id: string, to: number) {
  const next = moveKey(ids.value, id, to)
  if (!next || ordering.value) return
  const byId = new Map(list.value.map((f) => [f.id, f]))
  flows.setItems(next.map((k) => byId.get(k)!))
  ordering.value = true
  try {
    flows.setItems((await reorderImageFlows(next, HANDLE_ALL)).items)
  } catch (e) {
    if (handledGlobally(e)) {
      // 全局处理过了（会话失效等）。
    } else if (isApiError(e, 'conflict')) toast.error('排先后没成：流程刚被别人加了或删了，已重新载入', EDIT_NOTE)
    else toast.error(errorMessage(e), EDIT_NOTE)
    await flows.load()
  } finally {
    ordering.value = false
  }
}

const ask = reactive({ open: false, flow: null as ImageFlow | null, loading: false, inUse: null as FlowInUseFolder[] | null })
function askDelete(f: ImageFlow) {
  Object.assign(ask, { open: true, flow: f, loading: false, inUse: null })
}

/** 409 的 details.folders（有文件夹在用）；没有为 null。 */
function inUseOf(e: unknown): FlowInUseFolder[] | null {
  if (!isApiError(e, 'invalid_state')) return null
  const list = (e.details as { folders?: unknown } | null)?.folders
  return Array.isArray(list) && list.length ? (list as FlowInUseFolder[]) : null
}

/** 在用的文件夹：项目名 · 路径（folder_path 从根文件夹起，根文件夹换成项目名）。 */
function pathText(f: FlowInUseFolder): string {
  const rest = f.folder_path.split('/').filter(Boolean).slice(1).join('/')
  return `${f.project_name} · /${rest}`
}

async function doDelete() {
  const f = ask.flow
  if (!f) return
  // 在用、不能删：确认框里列出来了，"好的"只是关掉。
  if (ask.inUse) {
    ask.open = false
    return
  }
  ask.loading = true
  let keep = false
  try {
    await deleteImageFlow(f.id, HANDLE_ALL)
    toast.success(`已删除流程"${f.flow_name}"`, EDIT_NOTE)
  } catch (e) {
    const inUse = inUseOf(e)
    if (inUse) {
      ask.inUse = inUse
      keep = true
    } else if (isApiError(e, 'invalid_state')) toast.error(e.message, EDIT_NOTE)
    else failed(e, '删除')
  } finally {
    await flows.load()
    ask.loading = false
    if (!keep) {
      ask.open = false
      ask.flow = null
    }
  }
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="grid-cols-[minmax(0,1fr)] gap-3 sm:max-w-[440px]" data-testid="flow-manage-sheet">
      <DialogHeader>
        <DialogTitle>处理流程</DialogTitle>
        <DialogDescription class="sr-only">显示为按钮、改、删除</DialogDescription>
      </DialogHeader>
      <ul ref="listEl" class="max-h-[55vh] overflow-y-auto">
        <li
          v-for="f in list"
          :key="f.id"
          class="ui-row min-h-10! gap-2!"
          :class="{
            'opacity-50': drag.id === f.id,
            'shadow-[inset_0_2px_0_var(--primary)]': dropLine(f.id) === 'top',
            'shadow-[inset_0_-2px_0_var(--primary)]': dropLine(f.id) === 'bottom',
          }"
          data-testid="flow-row"
          :data-name="f.flow_name"
          :data-preset="f.is_preset ? 'true' : undefined"
          :data-flow-id="f.id"
        >
          <button
            type="button"
            class="-ml-1 flex shrink-0 cursor-grab touch-none items-center rounded text-faint hover:text-foreground active:cursor-grabbing disabled:opacity-40"
            :disabled="ordering || list.length < 2"
            title="拖动排按钮的先后（或按 ↑ ↓）"
            aria-label="排先后：按 ↑ ↓ 上移、下移"
            data-testid="flow-drag"
            :data-flow-id="f.id"
            @pointerdown="dragStart($event, f.id)"
            @pointermove="dragMove"
            @pointerup="dragEnd"
            @pointercancel="dragAbort"
            @lostpointercapture="dragAbort"
            @keydown="dragKey($event, f.id)"
          ><GripVerticalIcon class="size-3.5" /></button>
          <span class="min-w-0 truncate" :title="flowTip(f.steps)">{{ f.flow_name }}</span>
          <span v-if="f.is_preset" class="shrink-0 text-xs text-faint">预置</span>
          <span v-if="f.folder_count" class="shrink-0 text-xs text-faint" data-testid="flow-in-use" :data-count="f.folder_count">{{ f.folder_count }} 个文件夹在用</span>
          <span class="flex-1" />
          <Switch
            :model-value="f.show_button"
            :disabled="pending === f.id"
            title="显示为按钮"
            aria-label="显示为按钮"
            data-testid="flow-switch"
            @update:model-value="(v: boolean) => setButton(f, v)"
          />
          <Button variant="ghost" size="sm" :disabled="!props.canEdit" :title="props.canEdit ? '在这一页上改' : '先选一页'" data-testid="flow-edit" @click="emit('edit', f)">改</Button>
          <Button v-if="!f.is_preset" variant="ghost" size="sm" class="text-destructive hover:text-destructive" data-testid="flow-delete" @click="askDelete(f)">删除</Button>
          <!-- 预置的没有删除：占着同样的宽度，开关、"改"上下对齐。 -->
          <Button v-else variant="ghost" size="sm" class="invisible" tabindex="-1" aria-hidden="true">删除</Button>
        </li>
      </ul>
      <p class="text-xs text-faint">开关是"显示为按钮"；按住 ⋮⋮ 拖动（或按 ↑ ↓）排按钮的先后；"改"在当前这一页上看着效果改</p>
      <DialogFooter>
        <Button data-testid="flow-manage-done" @click="open = false">好了</Button>
      </DialogFooter>
      <ConfirmDialog
        v-model:open="ask.open"
        :title="ask.inUse ? `流程&quot;${ask.flow?.flow_name ?? ''}&quot;有 ${ask.inUse.length} 个文件夹在用，不能删除` : `删除流程&quot;${ask.flow?.flow_name ?? ''}&quot;？`"
        :description="ask.inUse ? '先在图像处理的文件夹上右键，把这些文件夹的自动处理改成别的流程或不自动处理，再删。' : '已经按它存下的版本不受影响。'"
        :confirm-text="ask.inUse ? '好的' : '删除'"
        :destructive="!ask.inUse"
        :hide-cancel="!!ask.inUse"
        :loading="ask.loading"
        @confirm="doDelete"
      >
        <ul v-if="ask.inUse" class="max-h-48 overflow-y-auto text-sm" data-testid="flow-in-use-folders">
          <li v-for="u in ask.inUse" :key="u.folder_id" class="truncate py-0.5" :title="pathText(u)" data-testid="flow-in-use-folder">{{ pathText(u) }}</li>
        </ul>
      </ConfirmDialog>
    </DialogContent>
  </Dialog>
</template>
