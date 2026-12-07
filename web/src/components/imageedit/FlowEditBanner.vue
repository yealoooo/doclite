<script setup lang="ts">
// 改流程时大图顶上的一条（M20-1，requirements 5.14"处理流程"，Mockup doclite-image-flows.html）："改流程 · 名字"（名字可以改）、
// "取消""保存流程"。操作行就是流程的几步（useOpsEditor 的 startFlowEdit，操作栏里改）。
// - 保存流程：能存的几步（lib/imageflow 的 flowSteps：校正几步按现在的先后，清理和调颜色按固定顺序）和名字 PATCH 回去，带读到的
//   updated_at；一步都没有时不能存。存好后回到进来之前这一页的操作，重取流程列表；要在图上画的行没存，提示里说一句。
// - 409：重名写在这一条下面，接着改；别人刚改过（或删了）提示没存、重取列表、退出改流程（重新"改"再来）。
// - 取消：回到进来之前这一页的操作。
// 截图脚本用的属性：data-testid=flow-edit-banner（data-flow-id）；flow-edit-name、flow-edit-error、flow-edit-cancel、flow-edit-save。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import { updateImageFlow } from '@/api/image-flows'
import { Button } from '@/components/ui/button'
import { EDIT_NOTE } from '@/lib/edit-note'
import { FLOW_NAME_MAX, flowNameError, flowSteps } from '@/lib/imageflow'
import { isComposingKey } from '@/lib/utils'
import { useImageFlowsStore } from '@/stores/image-flows'

import type { OpsEditor } from './useOpsEditor'

const props = defineProps<{ ed: OpsEditor }>()
const ed = props.ed
const flows = useImageFlowsStore()

const target = computed(() => ed.flowEdit.value)
const name = ref('')
const error = ref<string | null>(null)
const saving = ref(false)

watch(
  () => target.value?.id,
  () => {
    name.value = target.value?.flow_name ?? ''
    error.value = null
  },
  { immediate: true },
)

watch(name, () => (error.value = null))

const result = computed(() => flowSteps(ed.ops.value))
const canSave = computed(() => !!name.value.trim() && result.value.steps.length > 0 && ed.ready.value && !ed.busy.value && !ed.frame.value && !saving.value)

function onEnter(e: KeyboardEvent) {
  if (isComposingKey(e)) return
  e.preventDefault()
  void save()
}

async function save() {
  const t = target.value
  if (!t || !canSave.value) return
  saving.value = true
  error.value = null
  const r = result.value
  try {
    const f = await updateImageFlow(t.id, { flow_name: name.value.trim(), steps: r.steps, expected_updated_at: t.updated_at }, HANDLE_ALL)
    const skipped = [...r.manual, ...r.other]
    toast.success(`流程"${f.flow_name}"已保存${skipped.length ? `；${skipped.join('、')}没存进流程` : ''}`, EDIT_NOTE)
    ed.endFlowEdit()
    await flows.load()
  } catch (e) {
    if (handledGlobally(e)) return
    const nameError = flowNameError(e)
    if (nameError) error.value = nameError
    else if (isApiError(e, 'conflict') || isApiError(e, 'not_found')) {
      toast.error('没保存：这个流程在你改的时候被别人改过或删了。已重新载入，请重新打开"改"再改', EDIT_NOTE)
      ed.endFlowEdit()
      await flows.load()
    } else toast.error(errorMessage(e), EDIT_NOTE)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div
    v-if="target && !ed.frame.value"
    class="absolute top-3 left-1/2 z-10 flex -translate-x-1/2 flex-col items-center gap-1"
    data-testid="flow-edit-banner"
    :data-flow-id="target.id"
  >
    <div class="flex items-center gap-2 rounded-[10px] bg-background/90 py-1.5 pr-1.5 pl-3 text-sm shadow-[0_0_0_0.5px_rgba(0,0,0,0.1),0_4px_16px_rgba(0,0,0,0.12)] backdrop-blur">
      <span class="shrink-0 text-muted-foreground">改流程 ·</span>
      <input
        v-model="name"
        class="h-7 w-52 rounded-md bg-fill px-2 font-medium outline-none focus-visible:ring-3 focus-visible:ring-ring/40"
        :maxlength="FLOW_NAME_MAX"
        aria-label="流程的名字"
        data-testid="flow-edit-name"
        @keydown.enter="onEnter"
      />
      <Button variant="outline" size="sm" :disabled="saving" data-testid="flow-edit-cancel" @click="ed.endFlowEdit()">取消</Button>
      <Button size="sm" :disabled="!canSave" data-testid="flow-edit-save" @click="save()">
        <LoaderCircleIcon v-if="saving" class="animate-spin" />保存流程
      </Button>
    </div>
    <p v-if="error" class="rounded-md bg-background/90 px-2.5 py-1 text-xs text-destructive" data-testid="flow-edit-error">{{ error }}</p>
  </div>
</template>
