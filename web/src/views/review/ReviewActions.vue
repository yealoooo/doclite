<script setup lang="ts">
// 审核台图下方的操作区（M2-6；M17-4 改版，requirements 5.8"审核台"）：位置固定的两个按钮"驳回 R""通过 A"，点"驳回"
// 在按钮上方弹出原因列表；不是待审时同一个位置显示状态（已通过 + 撤回通过、已驳回 + 原因、历史）。
//
// - 驳回原因只能从项目的原因列表（review-settings）里选（Q4）：内置的 8 个是代码，显示中文；项目自定义的原样显示。
//   至少选一个；选了"其他"（other）时说明必填；说明去掉首尾空白后最多 500 个字（按字符算，和 server 一样），
//   不能有控制字符（换行、制表符可以）。不合规则时在面板里提示，不发请求。
// - 面板平时收起；R 或点"驳回"打开（Q3）。打开时：1–9 勾选第几个原因、Tab 到说明框、Enter 确认（说明框里
//   Shift+Enter 换行，输入法组字时的 Enter 不算）、Esc 取消。按键由页面统一绑定，调这里暴露的方法（`toggleIndex`、
//   `focusComment`、`confirm`、`cancel`）。
// - 当前文件不是待审时：我通过的、现在仍是这一行结论的（is_current）给"撤回通过"（Q8）；驳回的不能撤回（本期不做
//   撤回驳回）；is_current 为 false 的只是历史，不给任何操作。
// - 换了文件或分配（file_id、assignment_id 变了）、文件不再待审（包括驳回、通过成功之后）、Esc 取消时，收起面板、
//   清空勾选和说明。
// 截图脚本用的属性：data-testid=review-actions（data-file-id、data-panel：open / closed、data-can-act）；面板 reject-panel；
// 原因 data-testid=reject-reason（data-code、data-index、data-checked）；说明 reject-comment；确认 reject-confirm；
// 取消 reject-cancel；提示 reject-error；按钮 review-approve、review-reject、review-reopen；状态 review-state-note。
import { CheckIcon } from '@lucide/vue'
import { computed, nextTick, ref, watch } from 'vue'

import type { MyReviewItem } from '@/api/types'
import { OTHER_REJECT_REASON, rejectReasonLabel, rejectReasonsText } from '@/lib/reject-reasons'
import { CONTROL_EXCEPT_NEWLINE } from '@/lib/validate'

const props = defineProps<{
  item: MyReviewItem | null
  /** 项目的驳回原因（null：还在取，或取失败了）。 */
  reasons: string[] | null
  /** 取驳回原因失败的原因（显示"重试"）。 */
  reasonsError: string | null
  commentMax: number
  /** 现在能不能通过、驳回（待审、请求不在途、原图不在加载中）。 */
  canAct: boolean
  /** 这个文件的请求在途。 */
  busy: boolean
  /** server 返回的驳回错误（400 invalid_input 等），显示在面板里。 */
  serverError: string | null
  /** 这一行审的是哪一版（M12-3：通过后被修图、恢复过，审的不是当前版本）；不知道时 null。 */
  reviewedVersion?: number | null
  /** 这一行驳回时选的原因（已驳回的显示）；不知道时 null。 */
  rejectedReasons?: string[] | null
}>()

const emit = defineEmits<{
  approve: []
  reject: [payload: { reasons: string[]; comment: string | null }]
  reopen: []
  retryReasons: []
  /** 用户要打开驳回面板（点"驳回"）：由页面决定要不要先确认（只看了封面时），再调 `openPanel()`。 */
  openRequest: []
}>()

const open = ref(false)
const selected = ref<string[]>([])
const comment = ref('')
const localError = ref<string | null>(null)
const commentEl = ref<HTMLTextAreaElement | null>(null)
const panelEl = ref<HTMLElement | null>(null)

const isOpenItem = computed(() => props.item?.status === 'open')
const canReopen = computed(
  () =>
    !!props.item &&
    props.item.status === 'done' &&
    props.item.result === 'approved' &&
    props.item.is_current &&
    props.item.review_status === 'approved',
)

// 换了文件，或者同一个文件换了一行分配（驳回后重扫回来是新的一行）：收起面板、清空勾选和说明（验收第 1 轮：
// 同一个文件"回来"之后还留着上一轮的原因，按 Enter 会用它们再驳回一次）。
watch(
  () => `${props.item?.file_id ?? ''}|${props.item?.assignment_id ?? ''}`,
  () => reset(),
)

/** 说明的字数（按字符，和 server 的 chars().count() 一样）。 */
const commentChars = computed(() => Array.from(comment.value.trim()).length)
const needsComment = computed(() => selected.value.includes(OTHER_REJECT_REASON))

function openPanel() {
  if (!isOpenItem.value || !props.canAct) return
  open.value = true
  localError.value = null
  void nextTick(() => panelEl.value?.focus({ preventScroll: true }))
}

function close() {
  open.value = false
  localError.value = null
}

/** 收起面板，清空勾选和说明（提交成功、换了文件或分配、不再待审时）；不动焦点。 */
function reset() {
  close()
  selected.value = []
  comment.value = ''
}

/** 取消（Esc）：同 reset，另外让焦点离开面板。 */
function cancel() {
  reset()
  ;(document.activeElement as HTMLElement | null)?.blur?.()
}

function toggle(code: string) {
  const i = selected.value.indexOf(code)
  selected.value = i >= 0 ? selected.value.filter((c) => c !== code) : [...selected.value, code]
  localError.value = null
}

/** 1–9：勾选或取消第 index 个原因（从 0 数）。 */
function toggleIndex(index: number) {
  const code = props.reasons?.[index]
  if (!open.value || !code) return
  toggle(code)
}

/** 点"驳回"：没开就请页面打开，开着就取消。 */
function onRejectClick() {
  if (open.value) cancel()
  else emit('openRequest')
}

function focusComment() {
  if (!open.value) return
  commentEl.value?.focus()
}

function validate(): string | null {
  if (selected.value.length === 0) return '至少选一个驳回原因'
  const text = comment.value.trim()
  if (needsComment.value && !text) return '选了“其他”要写说明'
  if (Array.from(text).length > props.commentMax) return `说明最多 ${props.commentMax} 个字（现在 ${Array.from(text).length} 个）`
  if (CONTROL_EXCEPT_NEWLINE.test(text)) return '说明里不能有控制字符'
  return null
}

function confirm() {
  if (!open.value || props.busy || !props.canAct) return
  const err = validate()
  if (err) {
    // 焦点不动（键盘用户按提示 Tab 进说明框；在说明框里按的 Enter 焦点本来就在那里）。
    localError.value = err
    return
  }
  const text = comment.value.trim()
  // 原因按项目列表里的顺序发（看着整齐；server 不在乎顺序）。
  const order = props.reasons ?? []
  const reasons = [...selected.value].sort((a, b) => order.indexOf(a) - order.indexOf(b))
  emit('reject', { reasons, comment: text || null })
}

function isOpen() {
  return open.value && isOpenItem.value
}

// 文件不再是待审了（驳回、通过成功，批量通过了它，刷新后变了）：收起面板，清空勾选和说明。
watch(isOpenItem, (v) => {
  if (!v) reset()
})

function isComment(el: EventTarget | null) {
  return !!el && el === commentEl.value
}

defineExpose({ openPanel, close, reset, cancel, toggleIndex, focusComment, confirm, isOpen, isComment })

const errorText = computed(() => localError.value ?? (open.value ? props.serverError : null))

/** 不是待审时显示的状态（灰字）；warn 是要人留意的那一半（橙色）。 */
const stateNote = computed<{ text: string; warn?: string } | null>(() => {
  const it = props.item
  if (!it || it.status === 'open') return null
  const what = it.result === 'approved' ? '已通过' : it.result === 'rejected' ? '已驳回' : '已审'
  if (!it.is_current) return { text: `${what} · 后来被撤回或改派` }
  if (it.result === 'approved') {
    if (it.review_status !== 'approved') return { text: '已通过 · 后来被撤回' }
    const v = props.reviewedVersion ?? it.version_no
    return v !== it.version_no ? { text: '已通过', warn: `审的是 v${v}，当前 v${it.version_no}` } : { text: '已通过' }
  }
  if (it.result === 'rejected') {
    return { text: props.rejectedReasons?.length ? `已驳回 · ${rejectReasonsText(props.rejectedReasons)}` : '已驳回' }
  }
  return null
})
</script>

<template>
  <div
    v-if="props.item"
    class="flex h-[52px] shrink-0 items-center justify-center gap-2"
    data-testid="review-actions"
    :data-file-id="props.item.file_id"
    :data-panel="open ? 'open' : 'closed'"
    :data-can-act="props.canAct ? 'true' : 'false'"
  >
    <!-- 待审：驳回、通过 -->
    <template v-if="isOpenItem">
      <div class="relative">
        <button
          type="button"
          class="pill text-destructive"
          :class="open ? 'bg-fill-strong' : 'bg-white'"
          :disabled="!props.canAct || props.busy"
          data-testid="review-reject"
          @mousedown.prevent
          @click="onRejectClick()"
        >
          驳回<kbd>R</kbd>
        </button>
        <!-- 原因列表：在"驳回"上方弹出 -->
        <div
          v-if="open"
          ref="panelEl"
          tabindex="-1"
          class="absolute right-0 bottom-[calc(100%+10px)] z-30 flex w-[264px] flex-col rounded-xl bg-popover/95 p-1.5 shadow-overlay outline-none backdrop-blur-2xl"
          data-testid="reject-panel"
        >
          <p v-if="!props.reasons && props.reasonsError" class="px-2.5 py-1.5 text-xs text-destructive" data-testid="reject-reasons-error">
            取不到原因列表：{{ props.reasonsError }}
            <button type="button" class="ml-1 underline" @mousedown.prevent @click="emit('retryReasons')">重试</button>
          </p>
          <p v-else-if="!props.reasons" class="px-2.5 py-1.5 text-xs text-muted-foreground">正在取原因列表…</p>
          <button
            v-for="(code, i) in props.reasons ?? []"
            :key="code"
            type="button"
            tabindex="-1"
            class="flex items-center rounded-md px-2.5 py-1.5 text-left text-sm hover:bg-fill"
            data-testid="reject-reason"
            :data-code="code"
            :data-index="i + 1"
            :data-checked="selected.includes(code) ? 'true' : 'false'"
            :aria-pressed="selected.includes(code)"
            @mousedown.prevent
            @click="toggle(code)"
          >
            <span class="w-[18px] shrink-0 text-2xs text-faint">{{ i < 9 ? i + 1 : '' }}</span>
            <span class="min-w-0 flex-1 truncate">{{ rejectReasonLabel(code) }}</span>
            <CheckIcon v-if="selected.includes(code)" class="size-3.5 shrink-0 text-primary" :stroke-width="3" />
          </button>
          <div class="relative m-1.5">
            <textarea
              ref="commentEl"
              v-model="comment"
              rows="2"
              class="block w-full resize-none rounded-[7px] bg-fill px-2.5 py-1.5 text-sm outline-none placeholder:text-muted-foreground"
              :placeholder="needsComment ? '说明（必填）' : '说明'"
              data-testid="reject-comment"
            />
            <span v-if="commentChars > props.commentMax" class="absolute right-2 bottom-1 text-2xs text-destructive">
              {{ commentChars }}/{{ props.commentMax }}
            </span>
          </div>
          <p v-if="errorText" class="px-2.5 pb-1.5 text-xs text-destructive" data-testid="reject-error">{{ errorText }}</p>
          <div class="mx-1.5 mb-1.5 flex gap-1.5">
            <button type="button" class="h-[30px] flex-1 rounded-[7px] bg-fill text-sm font-medium hover:bg-fill-strong" data-testid="reject-cancel" @mousedown.prevent @click="cancel()">
              取消
            </button>
            <button
              type="button"
              class="h-[30px] flex-1 rounded-[7px] bg-destructive text-sm font-medium text-white disabled:opacity-40"
              :disabled="props.busy || !props.canAct"
              data-testid="reject-confirm"
              @mousedown.prevent
              @click="confirm()"
            >
              驳回
            </button>
          </div>
        </div>
      </div>
      <button
        type="button"
        class="pill min-w-[150px] bg-primary text-white shadow-[0_2px_8px_color-mix(in_srgb,var(--primary)_30%,transparent)]"
        :disabled="!props.canAct || props.busy || open"
        data-testid="review-approve"
        @mousedown.prevent
        @click="emit('approve')"
      >
        通过<kbd>A</kbd>
      </button>
    </template>

    <!-- 已审、历史：只显示状态；我通过的、仍然有效的可以撤回 -->
    <template v-else-if="stateNote">
      <span class="text-sm text-muted-foreground" data-testid="review-state-note">
        {{ stateNote.text }}<span v-if="stateNote.warn" class="text-warn"> · {{ stateNote.warn }}</span>
      </span>
      <button
        v-if="canReopen"
        type="button"
        class="pill bg-white"
        :disabled="props.busy"
        data-testid="review-reopen"
        @mousedown.prevent
        @click="emit('reopen')"
      >
        撤回通过
      </button>
    </template>
  </div>
</template>

<style scoped>
.pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 36px;
  padding: 0 22px;
  border-radius: 18px;
  font-size: 14px;
  font-weight: 500;
  white-space: nowrap;
  box-shadow: var(--shadow-float);
}
.pill:disabled {
  opacity: 0.4;
}
.pill:active:not(:disabled) {
  opacity: 0.8;
}
.pill kbd {
  font: inherit;
  font-size: 11px;
  opacity: 0.55;
}
</style>
