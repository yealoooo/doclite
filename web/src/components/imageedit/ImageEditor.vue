<script setup lang="ts">
// 原地的编辑器（requirements 5.12"编辑器""入口"，Mockup doclite-image-review-redesign.html）：/files 的"修图…"、看原图的
// "修图"、/scan 待重扫的"修图"、/review 的"修图"和键 E 进的都是它。不是弹窗：盖住所在页的内容区（挂到外壳的 #page-main 上），
// 工具栏"取消 · 文件名 · 撤销 重做 · 原图 · 完成"，中间大图，右边操作栏（OpsPanel）。调用方 v-if 着用，只在客户端里、有能力
// imageops 时进（入口先判断，lib/image-edit-bridge.ts 的 imageEditAvailable）。
//
// - 打开看到的是这一页现在的样子；操作只记在"本次操作"里，点"完成"（Ctrl/⌘+S）才存成新版本（imageops_save，expectedVersionNo
//   是打开时读到的版本号）。没有操作时"完成"等于取消。完成、取消后发 close，回到进来的地方。还有改了没应用的参数时不能完成
//   （按钮置灰，Ctrl/⌘+S 提示先应用或放弃）：存的要是预览过的。
// - 409 conflict："这一页已经有新版本（vN），请重新打开再修"，什么都不存，要"重新打开"才能接着修；too_large 等照常提示。
// - files 不止一页时（/files）工具栏有 ‹ ›：换一页接着修；有没保存的操作先确认放弃。离开页面（点别的菜单）同样先确认。
// - 历史版本里恢复了旧版本也发 saved（kind: restore），留在编辑器里。
// - 历史版本里的"对比"：盖住编辑器打开版本对比（VersionCompare，同审核台、看原图的），返回按钮
//   "‹ 编辑器"（或 Esc）回到历史版本；对比开着时编辑器的键不管。
// 截图脚本用的属性：data-testid=image-editor（data-file-id、data-version（打开时的版本号）、data-dirty、data-save：idle、saving、
// conflict）；edit-cancel、edit-prev、edit-next、edit-title、edit-undo、edit-redo、edit-hold-original、edit-done、edit-progress、
// edit-message、edit-reopen；画布见 EditCanvas，操作栏见 OpsPanel。
import { ChevronLeftIcon, ChevronRightIcon, LoaderCircleIcon, Redo2Icon, Undo2Icon } from '@lucide/vue'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { toast } from 'vue-sonner'

import { getFileSnapshots } from '@/api/files'
import { ApiError, failResponse, HANDLE_ALL } from '@/api/http'
import type { EditResponse, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { Button } from '@/components/ui/button'
import VersionCompare from '@/components/viewer/VersionCompare.vue'
import { useConfirmDialog } from '@/composables/useConfirmDialog'
import { useSnapshotCompare } from '@/composables/useSnapshotCompare'
import { openOriginal } from '@/lib/original'
import type { ViewerImageInfo } from '@/lib/viewer/load-original'
import { EDIT_PHASE_LABEL, type EditPhase, editShellErrorText, type EditTarget } from '@/lib/image-edit'
import { EDIT_NOTE } from '@/lib/edit-note'
import { saveOps } from '@/lib/image-edit-bridge'
import { useImageInfoStore } from '@/stores/image-info'

import EditCanvas from './EditCanvas.vue'
import { PENDING_BLOCKED } from './edit-texts'
import OpsPanel from './OpsPanel.vue'
import { useOpsEditor } from './useOpsEditor'

const props = defineProps<{
  /** 可以 ‹ › 的那些页（按列表的顺序）；只有一页时没有 ‹ ›。打开时记下这份顺序。 */
  files: EditTarget[]
  /** 打开时修哪一页。 */
  fileId: string
}>()
const emit = defineEmits<{
  /** 完成、取消：回到进来的地方。 */
  close: []
  /** 出了新版本（完成、恢复旧版本）。 */
  saved: [event: { fileId: string; kind: 'edit' | 'restore'; result: EditResponse }]
}>()

const images = useImageInfoStore()
const ed = useOpsEditor()

const order = ref<EditTarget[]>([...props.files])
const fileId = ref(props.fileId)
const index = computed(() => order.value.findIndex((f) => f.file_id === fileId.value))
/** 这次恢复之后的审核状态（列表那边可能还没刷新）。 */
const statusAfter = reactive(new Map<string, Pick<EditTarget, 'review_status' | 'review_round'>>())
const target = computed<EditTarget | null>(() => {
  const t = props.files.find((f) => f.file_id === fileId.value) ?? order.value[index.value]
  return t ? { ...t, ...statusAfter.get(t.file_id) } : null
})

const save = reactive({ state: 'idle' as 'idle' | 'saving' | 'conflict', phase: null as EditPhase | null, sent: 0, size: 0, message: null as string | null })

function openFile(id: string) {
  fileId.value = id
  Object.assign(save, { state: 'idle', phase: null, sent: 0, size: 0, message: null })
  void ed.open({ fileId: id })
}
onMounted(() => {
  // 进来时焦点还在下面那一页的按钮上：空格会再点它一次。
  ;(document.activeElement as HTMLElement | null)?.blur?.()
  openFile(props.fileId)
})

// ---------- 完成 ----------

const progressText = computed(() => {
  if (save.state !== 'saving') return ''
  if (!save.phase) return '正在准备'
  const label = EDIT_PHASE_LABEL[save.phase]
  return save.phase === 'uploading' && save.size > 0 ? `${label} ${Math.min(100, Math.round((save.sent / save.size) * 100))}%` : label
})

/** server 的拒绝（壳原样交回的 error）→ ApiError：401、403、426 走全局处理，和普通请求一样。 */
function apiErrorOf(fid: string, e: { status: number; code: string; message: string; details: unknown } | null): ApiError {
  const err = e ?? { status: 0, code: 'internal', message: '客户端没有返回结果', details: null }
  if (err.status > 0) {
    return failResponse(`/api/files/${fid}/edit`, err.status, JSON.stringify({ code: err.code, message: err.message, details: err.details }), {
      handle: HANDLE_ALL,
    })
  }
  return new ApiError(0, err.code || 'network', err.message || '无法连接服务器')
}

async function done() {
  if (save.state !== 'idle' || ed.busy.value || ed.frame.value) return
  if (ed.pending.value) {
    toast.info(PENDING_BLOCKED, EDIT_NOTE)
    return
  }
  if (!ed.dirty.value) {
    emit('close')
    return
  }
  const fid = fileId.value
  const version = ed.original.value?.version_no
  if (!ed.ready.value || version == null) return
  Object.assign(save, { state: 'saving', phase: null, sent: 0, size: 0, message: null })
  try {
    const out = await saveOps({ fileId: fid, expectedVersionNo: version, ops: ed.ops.value }, (p) => Object.assign(save, { phase: p.phase, sent: p.sent, size: p.size }))
    if (out.result) {
      const res = out.result as unknown as EditResponse
      images.invalidate([fid])
      emit('saved', { fileId: fid, kind: 'edit', result: res })
      toast.success(`已保存为新版本 v${res.version_no}`)
      emit('close')
      return
    }
    if (!out.error) {
      // 合成的参数和当前版本一样：什么都不用存。
      toast.info('和当前版本一样，没有保存')
      emit('close')
      return
    }
    const err = apiErrorOf(fid, out.error)
    if (err.code === 'conflict') {
      Object.assign(save, { state: 'conflict', message: err.message || '这一页已经有新版本，请重新打开再修' })
      return
    }
    save.state = 'idle'
    save.message =
      err.status === 0
        ? '无法连接服务器，不知道这次有没有保存上去'
        : err.status === 413
          ? '修好的图太大，服务器不收'
          : err.code === 'not_found'
            ? '这一页已不存在'
            : err.message
  } catch (e) {
    save.state = 'idle'
    save.message = editShellErrorText(e)
  }
}

// 又做了操作：上次保存失败的提示收起。
watch(
  () => ed.rows.value,
  () => {
    if (save.state === 'idle') save.message = null
  },
)

function onRestored(e: { fileId: string; result: EditResponse }) {
  statusAfter.set(e.fileId, { review_status: e.result.review_status, review_round: e.result.review_round })
  Object.assign(save, { state: 'idle', message: null })
  emit('saved', { fileId: e.fileId, kind: 'restore', result: e.result })
}

// ---------- 取消、换页、离开（有操作先确认） ----------

const { ask: discard, confirm: askDiscard, answer } = useConfirmDialog({ title: '' })

function confirmDiscard(title: string): Promise<boolean> {
  return ed.dirty.value ? askDiscard({ title }) : Promise.resolve(true)
}

async function cancel() {
  if (save.state === 'saving') return
  if (await confirmDiscard('放弃这次的操作？')) emit('close')
}

async function go(delta: number) {
  const next = order.value[index.value + delta]
  if (save.state === 'saving' || !next) return
  if (await confirmDiscard('放弃这次的操作，换一页？')) openFile(next.file_id)
}

onBeforeRouteLeave(async () => {
  if (save.state === 'saving') return false
  return confirmDiscard('放弃这次的操作？')
})

// ---------- 对比 ----------

const cmp = useSnapshotCompare({
  refetch: (fid) => getFileSnapshots(fid, HANDLE_ALL).then((r) => r.snapshots, () => null),
  onStale: (fid) => images.reportBroken(fid),
})

/** 打开两版的对比（历史版本里的"对比"、对比里换两版）。 */
function openCompare(left: SnapshotItem, right: SnapshotItem, snapshots: SnapshotItem[]) {
  const fid = fileId.value
  const cur = snapshots[snapshots.length - 1]?.snapshot_id
  const side = (s: SnapshotItem) => ({ info: s as ViewerImageInfo, versionNo: s.version_no, label: s.snapshot_id === cur ? '当前' : '' })
  void cmp.open(async () => ({ fileId: fid, left: side(left), right: side(right), snapshots }))
}

function pickCompare(l: string, r: string) {
  const list = cmp.pair.value?.snapshots
  const left = list?.find((s) => s.snapshot_id === l)
  const right = list?.find((s) => s.snapshot_id === r)
  if (list && left && right) openCompare(left, right, list)
}

watch(fileId, () => cmp.close())

ed.bindKeys({ enabled: () => !discard.open && save.state !== 'saving' && !cmp.active.value, onSave: () => void done() })
</script>

<template>
  <Teleport to="#page-main">
    <div
      class="absolute inset-0 z-30 flex flex-col bg-background"
      data-testid="image-editor"
      :data-file-id="fileId"
      :data-version="ed.original.value?.version_no ?? undefined"
      :data-dirty="ed.dirty.value ? 'true' : undefined"
      :data-save="save.state"
    >
      <header class="relative flex h-[52px] shrink-0 items-center gap-2.5 border-b px-4">
        <Button variant="outline" :disabled="save.state === 'saving'" data-testid="edit-cancel" @click="cancel()">取消</Button>
        <template v-if="order.length > 1">
          <span class="flex items-center">
            <Button variant="ghost" size="icon" title="上一页" :disabled="index <= 0 || save.state === 'saving'" data-testid="edit-prev" @click="go(-1)"><ChevronLeftIcon /></Button>
            <Button variant="ghost" size="icon" title="下一页" :disabled="index >= order.length - 1 || save.state === 'saving'" data-testid="edit-next" @click="go(1)"><ChevronRightIcon /></Button>
          </span>
        </template>
        <h1 class="min-w-0 truncate text-[15px] font-semibold" data-testid="edit-title">{{ target?.file_name }}</h1>
        <span v-if="order.length > 1" class="shrink-0 text-muted-foreground tabular-nums">{{ index + 1 }} / {{ order.length }}</span>
        <div class="flex-1" />
        <div class="absolute top-1/2 left-1/2 flex -translate-x-1/2 -translate-y-1/2 items-center">
          <Button variant="ghost" size="icon" title="撤销" :disabled="!ed.canUndo.value || ed.busy.value || save.state !== 'idle'" data-testid="edit-undo" @click="ed.undo()"><Undo2Icon /></Button>
          <Button variant="ghost" size="icon" title="重做" :disabled="!ed.canRedo.value || ed.busy.value || save.state !== 'idle'" data-testid="edit-redo" @click="ed.redo()"><Redo2Icon /></Button>
        </div>
        <span v-if="save.state === 'saving'" class="flex items-center gap-1.5 text-xs text-muted-foreground" data-testid="edit-progress">
          <LoaderCircleIcon class="size-3.5 animate-spin" />{{ progressText }}
        </span>
        <span v-else-if="save.message" class="line-clamp-3 max-w-[36%] text-xs leading-[15px] break-words text-destructive" :title="save.message" data-testid="edit-message">{{ save.message }}</span>
        <Button v-if="save.state === 'conflict'" variant="outline" data-testid="edit-reopen" @click="openFile(fileId)">重新打开</Button>
        <Button
          variant="ghost"
          :aria-pressed="ed.holding.value"
          :disabled="!ed.ready.value || !ed.dirty.value"
          data-testid="edit-hold-original"
          @pointerdown="ed.hold(true)"
          @pointerup="ed.hold(false)"
          @pointerleave="ed.hold(false)"
        >原图</Button>
        <Button
          :disabled="save.state !== 'idle' || ed.state.value === 'loading' || ed.busy.value || ed.pending.value"
          :title="ed.pending.value ? PENDING_BLOCKED : undefined"
          data-testid="edit-done"
          @click="done()"
        >完成</Button>
      </header>
      <div class="flex min-h-0 flex-1">
        <EditCanvas :ed="ed" />
        <OpsPanel :ed="ed" :file="target" :disabled="save.state !== 'idle'" @restored="onRestored" @compare="openCompare" />
      </div>
      <div v-if="cmp.active.value" class="absolute inset-0 z-20 flex bg-background" data-testid="edit-compare">
        <VersionCompare
          v-if="cmp.pair.value"
          :cmp="cmp"
          back-label="编辑器"
          :title="target?.file_name"
          key-v
          key-esc
          @close="cmp.close()"
          @pick="pickCompare"
          @status="(_side, s) => cmp.onSideStatus(s)"
          @download="async (side) => openOriginal(await cmp.sideOriginal(side))"
        />
        <div v-else class="flex flex-1 flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
          <LoaderCircleIcon v-if="cmp.loading.value" class="size-4 animate-spin" />
          <span v-if="cmp.error.value" class="text-destructive">{{ cmp.error.value }}</span>
          <Button variant="outline" size="sm" data-testid="compare-back" @click="cmp.close()">返回编辑器</Button>
        </div>
      </div>
      <ConfirmDialog v-model:open="discard.open" :title="discard.title" confirm-text="放弃" destructive @confirm="answer(true)" />
    </div>
  </Teleport>
</template>
