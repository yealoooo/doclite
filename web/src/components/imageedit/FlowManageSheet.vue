<script setup lang="ts">
// "管理流程…"（M20-1，requirements 5.14"处理流程"，Mockup doclite-image-flows.html）：每个流程一行——名字（预置的标"预置"）、
// "显示为按钮"开关（拨了马上 PATCH）、"改"（关掉面板，在当前这一页上进入改流程，由操作栏做）、"删除"（预置的没有；先确认）。
// 409 conflict（别人刚改过、删了）时提示、重取列表。
// 截图脚本用的属性：data-testid=flow-manage-sheet；flow-row（data-name、data-preset、data-flow-id）、flow-switch、flow-edit、
// flow-delete；flow-manage-done。
import { computed, reactive, ref } from 'vue'
import { toast } from 'vue-sonner'

import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import { deleteImageFlow, type ImageFlow, updateImageFlow } from '@/api/image-flows'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Switch } from '@/components/ui/switch'
import { EDIT_NOTE } from '@/lib/edit-note'
import { flowTip } from '@/lib/imageflow'
import { useImageFlowsStore } from '@/stores/image-flows'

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

const ask = reactive({ open: false, flow: null as ImageFlow | null, loading: false })
function askDelete(f: ImageFlow) {
  Object.assign(ask, { open: true, flow: f, loading: false })
}
async function doDelete() {
  const f = ask.flow
  if (!f) return
  ask.loading = true
  try {
    await deleteImageFlow(f.id, HANDLE_ALL)
    toast.success(`已删除流程"${f.flow_name}"`, EDIT_NOTE)
  } catch (e) {
    if (isApiError(e, 'invalid_state')) toast.error(e.message, EDIT_NOTE)
    else failed(e, '删除')
  } finally {
    await flows.load()
    ask.loading = false
    ask.open = false
    ask.flow = null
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
      <ul class="max-h-[55vh] overflow-y-auto">
        <li
          v-for="f in list"
          :key="f.id"
          class="ui-row min-h-10! gap-2!"
          data-testid="flow-row"
          :data-name="f.flow_name"
          :data-preset="f.is_preset ? 'true' : undefined"
          :data-flow-id="f.id"
        >
          <span class="min-w-0 truncate" :title="flowTip(f.steps)">{{ f.flow_name }}</span>
          <span v-if="f.is_preset" class="shrink-0 text-xs text-faint">预置</span>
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
      <p class="text-xs text-faint">开关是"显示为按钮"；"改"在当前这一页上看着效果改</p>
      <DialogFooter>
        <Button data-testid="flow-manage-done" @click="open = false">好了</Button>
      </DialogFooter>
      <ConfirmDialog
        v-model:open="ask.open"
        :title="`删除流程&quot;${ask.flow?.flow_name ?? ''}&quot;？`"
        description="已经按它存下的版本不受影响。"
        confirm-text="删除"
        destructive
        :loading="ask.loading"
        @confirm="doDelete"
      />
    </DialogContent>
  </Dialog>
</template>
