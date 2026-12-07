<script setup lang="ts">
// "把本次操作存为流程…"（M20-1，requirements 5.14"处理流程"，Mockup doclite-image-flows.html）：名字、会存的几步（先校正、按点的
// 先后，再清理和调颜色、按引擎的固定顺序；见 lib/imageflow 的 flowSteps）、哪几行不存（要在每页上画的）、"显示为按钮"开关（默认开）。
// "存"发 POST image-flows：重名（409）、名字或步骤不对（400）写在面板里；存好后重取流程列表（显示为按钮的马上出现在操作栏上）。
// 截图脚本用的属性：data-testid=flow-save-sheet；flow-save-name、flow-save-error（data-field）、flow-save-geo、flow-save-color
// （flow-save-step：data-type）、flow-save-skip、flow-save-button（开关）、flow-save-confirm、flow-save-cancel。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import { createImageFlow } from '@/api/image-flows'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { EDIT_NOTE } from '@/lib/edit-note'
import type { Op } from '@/lib/imageedit'
import { FLOW_NAME_MAX, flowNameError, flowSteps, isGeoOp, stepLabel, stepValue } from '@/lib/imageflow'
import { isComposingKey } from '@/lib/utils'
import { useImageFlowsStore } from '@/stores/image-flows'

const props = defineProps<{
  /** 这一页现在的操作（按先后）。 */
  ops: Op[]
}>()
const open = defineModel<boolean>('open', { required: true })

const flows = useImageFlowsStore()

const name = ref('')
const showButton = ref(true)
const saving = ref(false)
const error = ref<{ field: string | null; text: string } | null>(null)

/** 打开时的那一串（面板开着时操作不会变，记一下免得跟着变）。 */
const result = ref(flowSteps([]))
watch(open, (v) => {
  if (!v) return
  result.value = flowSteps(props.ops)
  name.value = ''
  showButton.value = true
  error.value = null
})

const geo = computed(() => result.value.steps.filter(isGeoOp))
const color = computed(() => result.value.steps.filter((op) => !isGeoOp(op)))
const skip = computed(() => {
  const out: string[] = []
  if (result.value.manual.length) out.push(`${result.value.manual.join('、')}要在每页上画，不存进流程`)
  if (result.value.other.length) out.push(`${result.value.other.join('、')}不存进流程`)
  return out
})

// 改了名字：重名、名字不对的提示去掉。
watch(name, () => {
  if (error.value?.field === 'flow_name') error.value = null
})

const trimmed = computed(() => name.value.trim())
const canSave = computed(() => !!trimmed.value && [...trimmed.value].length <= FLOW_NAME_MAX && result.value.steps.length > 0 && !saving.value)

function onEnter(e: KeyboardEvent) {
  if (isComposingKey(e)) return
  e.preventDefault()
  void submit()
}

async function submit() {
  if (!canSave.value) return
  saving.value = true
  error.value = null
  try {
    const f = await createImageFlow({ flow_name: trimmed.value, steps: result.value.steps, show_button: showButton.value }, HANDLE_ALL)
    toast.success(`已存为流程"${f.flow_name}"`, EDIT_NOTE)
    open.value = false
    await flows.load()
  } catch (e) {
    if (handledGlobally(e)) return
    const nameError = flowNameError(e)
    error.value = nameError ? { field: 'flow_name', text: nameError } : { field: isApiError(e, 'invalid_input') ? 'steps' : null, text: errorMessage(e) }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="grid-cols-[minmax(0,1fr)] gap-3 sm:max-w-[400px]" data-testid="flow-save-sheet">
      <DialogHeader>
        <DialogTitle>存为流程</DialogTitle>
        <DialogDescription class="sr-only">起个名字，存下这几步</DialogDescription>
      </DialogHeader>

      <label class="flex flex-col gap-1.5">
        <span class="text-xs text-muted-foreground">名称</span>
        <Input
          v-model="name"
          :maxlength="FLOW_NAME_MAX"
          placeholder="例如：图纸处理"
          :aria-invalid="error?.field === 'flow_name' || undefined"
          data-testid="flow-save-name"
          @keydown.enter="onEnter"
        />
      </label>
      <p v-if="error?.field === 'flow_name'" class="-mt-1.5 text-xs text-destructive" data-testid="flow-save-error" data-field="flow_name">{{ error.text }}</p>

      <div class="rounded-[8px] bg-muted px-3 py-2">
        <template v-if="geo.length">
          <div class="text-[11px] font-semibold text-muted-foreground">先校正（按点的先后）</div>
          <ol data-testid="flow-save-geo">
            <li v-for="(op, k) in geo" :key="op.type" class="flex min-h-[26px] items-center gap-2" data-testid="flow-save-step" :data-type="op.type">
              <span class="w-4 shrink-0 text-right text-xs text-faint tabular-nums">{{ k + 1 }}</span>
              <span>{{ stepLabel(op) }}</span>
              <span class="flex-1" />
              <span class="text-xs text-muted-foreground">{{ stepValue(op) }}</span>
            </li>
          </ol>
        </template>
        <template v-if="color.length">
          <div class="text-[11px] font-semibold text-muted-foreground" :class="{ 'mt-1.5': geo.length }">再清理和调颜色</div>
          <ul data-testid="flow-save-color">
            <li v-for="op in color" :key="op.type" class="flex min-h-[26px] items-center gap-2" data-testid="flow-save-step" :data-type="op.type">
              <span class="w-4 shrink-0" />
              <span>{{ stepLabel(op) }}</span>
              <span class="flex-1" />
              <span class="text-xs text-muted-foreground">{{ stepValue(op) }}</span>
            </li>
          </ul>
        </template>
        <p v-if="!result.steps.length" class="py-1 text-faint">没有能存的操作</p>
      </div>
      <p v-if="skip.length" class="-mt-1 px-0.5 text-xs text-muted-foreground" data-testid="flow-save-skip">
        <template v-for="(t, k) in skip" :key="k"><br v-if="k" />{{ t }}</template>
      </p>
      <p v-if="error && error.field !== 'flow_name'" class="text-xs text-destructive" data-testid="flow-save-error" :data-field="error.field ?? undefined">{{ error.text }}</p>

      <label class="flex cursor-pointer items-center gap-2.5 px-0.5">
        <Switch v-model="showButton" data-testid="flow-save-button" />
        <span>显示为按钮</span>
      </label>

      <DialogFooter>
        <Button variant="outline" data-testid="flow-save-cancel" @click="open = false">取消</Button>
        <Button :disabled="!canSave" data-testid="flow-save-confirm" @click="submit()">
          <LoaderCircleIcon v-if="saving" class="animate-spin" />存
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
