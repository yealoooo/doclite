<script setup lang="ts">
// 图像处理页 /image（requirements 5.12"图像处理页 /image"，M17，Mockup doclite-image-review-redesign.html）：一个图片编辑器，
// 在一页上做好，再决定用到哪些页、存到哪里。只在客户端里、有能力 imageops 时可用：浏览器里提示"请在客户端中使用"，客户端
// 没有这项能力提示升级。
//
// - 左：来源栏（可收起），顶上切"项目 / 本机"。项目：文件夹树（行尾是直接放的页数），点一个文件夹 = 它整个子树的页
//   （useSubtreePages，最多 2000 页），当前文件夹在地址栏 `?folder=`；本机："选择文件…""选择文件夹…"（系统对话框，
//   imageops_pick_local），读不了的列出来写原因。栏底是保存到原位置的最近一次批量和"撤销"。
// - 中：大图（EditCanvas）和下面一排缩略图（FilmStrip）。点一页 = 看它、对它做操作；Ctrl/⌘、Shift 多选，"全选"。操作只在
//   当前这一页上预览；换一页时这一串操作留着（在新的一页上预览），手画的框和手拖的角度只用于画它的那一页，换页前先确认去掉。
// - 右：编辑器的操作栏（OpsPanel，和原地编辑器同一个）。有菜单 image.flows 时操作栏有"···"（存为流程、管理流程，M20-1）；
//   改流程时大图顶上一条（FlowEditBanner），工具栏的"保存…"不能点。
// - 工具栏：收起来源、标题、来源名和页数、撤销、重做、原图、"保存…"（落下 SaveSheet：范围、保存到）。保存 = 开始一批
//   （imageops_batch_start，状态在 useImageBatch）：按钮变成"12 / 38"，可以暂停、继续；缩略图上打 ✓、失败的标红；做完后
//   一排缩略图上面写完成、跳过、失败各几页，失败的可以重试，"详情"里列出跳过的原因和失败的错误；某页找不了印章（M19-6）时
//   这一页照常做完、印章增强那一步跳过，写"印章增强没做 n 页"，"详情"里写原因。
//   保存到原位置的一批开始后这一串操作就算用掉了：当前页处理完（或整批做完、换了页）时重新读这一页、清空操作。
// - 从 /files 多选后"修图"过来（history.state 带着选中的页）时预先选好那几页。
// - 换文件夹、换来源、离开页面：有操作先确认放弃；本机的图离开、换来源时清掉（imageops_local_clear）。
// - 实时：订阅项目的 SSE（folders.changed、files.changed）：去抖后重取受影响的文件夹和图片信息，刷新树。
// 截图脚本用的属性：data-testid=image-page（data-mode：browser、old-client、shell；data-source：project、local；data-list：idle、
// loading、ready、error；data-count；data-batch：批次的 state）；image-browser-notice、image-client-old；image-source-toggle、
// image-source-panel、image-source-kind（data-kind）；tree-folder-count（data-folder-id）；local-pick-files、local-pick-folder、
// local-skipped（local-skipped-item）、local-truncated；image-path；image-undo、image-redo、image-hold-original、image-save、
// image-progress、image-pause、image-resume、image-paused-reason；film-bar：film-count、film-select-all、image-truncated、
// image-result（data-done、data-skipped、data-failed；image-unavailable）、image-retry、image-details；image-recent（data-state）、recent-undo、
// recent-resume、recent-details；batch-details（batch-detail-row：data-kind）；image-empty。
import { LoaderCircleIcon, MonitorIcon, PanelLeftIcon, Redo2Icon, Undo2Icon } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import { getFolder } from '@/api/folders'
import { isApiError } from '@/api/http'
import type { EditResponse, FolderItem, ProjectEvent, ReviewStatus } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import FolderTree from '@/components/files/FolderTree.vue'
import EditCanvas from '@/components/imageedit/EditCanvas.vue'
import FlowEditBanner from '@/components/imageedit/FlowEditBanner.vue'
import OpsPanel from '@/components/imageedit/OpsPanel.vue'
import { useOpsEditor } from '@/components/imageedit/useOpsEditor'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useFolderTree } from '@/composables/useFolderTree'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { CLIENT_TOO_OLD, isShell, SHELL_ONLY } from '@/lib/client'
import {
  type BatchSource,
  type Dest,
  batchErrorText,
  batchPageKey,
  batchTime,
  HANDOFF_STATE_KEY,
  pausedReasonText,
  skipReasonText,
  unavailableSummary,
  unavailableText,
} from '@/lib/imagebatch'
import {
  clearLocal,
  type EditTarget,
  editShellErrorText,
  imageEditAvailable,
  isManualOp,
  LOCAL_SKIP_LABEL,
  type LocalPick,
  onLocalDrop,
  pickLocal,
  takeDrop,
  type Source,
} from '@/lib/imageedit'
import { useImageInfoStore } from '@/stores/image-info'
import { useProjectStore } from '@/stores/project'
import { useSessionStore } from '@/stores/session'

import FilmStrip, { type FilmItem, type FilmMark } from './FilmStrip.vue'
import SaveSheet, { type ScopeKey, type ScopeOption } from './SaveSheet.vue'
import { useImageBatch } from './useImageBatch'
import { LOAD_CAP, useSubtreePages } from './useSubtreePages'

const project = useProjectStore()
const session = useSessionStore()
/** 能存、管理、改处理流程（M20-1）。 */
const manageFlows = computed(() => session.menuCodes.has('image.flows'))
const images = useImageInfoStore()
const route = useRoute()
const router = useRouter()

const inShell = isShell()
/** 能用（壳里、有能力 imageops）。 */
const available = imageEditAvailable()
const mode = !inShell ? 'browser' : available ? 'shell' : 'old-client'

const tree = useFolderTree()
const sub = useSubtreePages()
const ed = useOpsEditor({ keepNothing: true })

// ---------- 确认框（放弃操作、撤销批量） ----------

const ask = reactive({ open: false, title: '', description: '', confirmText: '确定', destructive: false, resolve: null as null | ((ok: boolean) => void) })

function confirm(title: string, opts: { description?: string; confirmText?: string; destructive?: boolean } = {}): Promise<boolean> {
  ask.resolve?.(false)
  return new Promise((resolve) =>
    Object.assign(ask, { open: true, title, description: opts.description ?? '', confirmText: opts.confirmText ?? '确定', destructive: !!opts.destructive, resolve }),
  )
}
function answer(ok: boolean) {
  const r = ask.resolve
  ask.resolve = null
  ask.open = false
  r?.(ok)
}
watch(
  () => ask.open,
  (o) => {
    if (!o) answer(false)
  },
)

/** 要丢掉这一串操作之前：有操作先确认。 */
function confirmDiscard(): Promise<boolean> {
  if (!ed.dirty.value || opsUsed.value) return Promise.resolve(true)
  if (ed.flowEdit.value) {
    return confirm('放弃正在改的流程？', { description: `"${ed.flowEdit.value.flow_name}"没保存的修改会丢掉，这一页原来的操作也不留。`, confirmText: '放弃', destructive: true })
  }
  return confirm('放弃这次的操作？', { confirmText: '放弃', destructive: true })
}

// ---------- 来源 ----------

type SourceKind = 'project' | 'local'
const srcKind = ref<SourceKind>('project')
const srcOpen = ref(true)
const local = shallowRef<LocalPick | null>(null)
const picking = ref(false)

/** 丢掉这一串操作、当前页和选择（换文件夹、换来源）。 */
function resetPages() {
  opsUsed.value = false
  // 上一批的结果是上一个来源的：做完了的不再显示（还在跑的照常显示进度）。
  if (!liveActive.value) sessionBatchId.value = null
  currentKey.value = null
  selected.value = new Set()
  anchor = null
  void ed.open(null)
}

function dropLocal() {
  if (!local.value) return
  local.value = null
  void clearLocal().catch(() => null)
}

async function switchKind(kind: SourceKind) {
  if (kind === srcKind.value || !(await confirmDiscard())) return
  resetPages()
  if (kind === 'project') dropLocal()
  srcKind.value = kind
}

async function pickLocalImages(pickMode: 'files' | 'folder') {
  if (picking.value || !(await confirmDiscard())) return
  picking.value = true
  try {
    const r = await pickLocal(pickMode)
    if (r.cancelled) return
    resetPages()
    local.value = r
  } catch (e) {
    toast.error(editShellErrorText(e))
  } finally {
    picking.value = false
  }
}

/** 从系统拖进来的图片、文件夹（M17-10）：同"选择文件…"，换成这一组。批量进行中不收。 */
async function takeDropped() {
  if (picking.value) return
  if (liveActive.value) {
    toast.info('批量处理还在进行，做完再拖进来')
    return
  }
  if (!(await confirmDiscard())) return
  picking.value = true
  try {
    const r = await takeDrop()
    if (r.cancelled) return
    resetPages()
    if (srcKind.value !== 'local') srcKind.value = 'local'
    local.value = r
    if (!r.items.length) toast.info('拖进来的里面没有能处理的图片')
  } catch (e) {
    toast.error(editShellErrorText(e))
  } finally {
    picking.value = false
  }
}
let stopDrop: (() => void) | null = null
if (mode === 'shell') {
  void onLocalDrop(() => void takeDropped())
    .then((stop) => {
      if (alive) stopDrop = stop
      else stop()
    })
    .catch(() => null)
}

// ---------- 项目：当前文件夹 ----------

const folderQuery = computed(() => (typeof route.query.folder === 'string' ? route.query.folder : null))
const detail = ref<FolderItem | null>(null)
let lastProjectId: string | null = null
let adopting = false
let openSeq = 0
let alive = true
let folderConfirmed = false

/** /files 多选后"修图"带过来的页：那个文件夹列出来后选好。 */
let handoff: { folderId: string; ids: string[] } | null = null

function readHandoff(folderId: string) {
  const ids = (window.history.state as Record<string, unknown> | null)?.[HANDOFF_STATE_KEY]
  handoff = Array.isArray(ids) && ids.every((x) => typeof x === 'string') ? { folderId, ids: ids as string[] } : null
}

async function openFolder(id: string | null) {
  const my = ++openSeq
  if (srcKind.value === 'project') resetPages()
  if (detail.value?.id !== id) detail.value = null
  if (!id) {
    handoff = null
    void sub.load(null)
    return
  }
  readHandoff(id)
  void sub.load(id)
  try {
    const d = await getFolder(id, ['not_found', 'forbidden'])
    if (my !== openSeq || !alive) return
    if (d.project_id !== project.current?.id) {
      // 别的项目里的文件夹（例如从别处带过来的链接）：能进就切过去。
      const other = project.projects.find((x) => x.id === d.project_id)
      if (other) {
        adopting = true
        project.select(other.id)
      } else await router.replace({ query: {} })
      return
    }
    detail.value = d
    // 展开祖先和它自己（看得到下级文件夹和它们的页数）。
    void tree.revealPath(d).then(() => {
      if (my === openSeq && !tree.expanded.value.includes(d.id)) tree.expanded.value = [...tree.expanded.value, d.id]
    })
  } catch (e) {
    if (my !== openSeq || !alive) return
    if (isApiError(e, 'not_found')) toast.error('文件夹不存在或已被删除')
    await router.replace({ query: {} })
  }
}

async function selectFolder(id: string) {
  if (id === folderQuery.value || !(await confirmDiscard())) return
  // 已经确认过了：路由守卫不再问一次。
  folderConfirmed = true
  await router.push({ query: { folder: id } })
}

/** 文件夹的路径（批次的说明）：根下面的各级，用 / 连接；根是项目名。最多 200 字（太长保留后面的）。 */
const folderLabel = computed(() => {
  const d = detail.value
  const p = project.current
  if (!d || !p) return ''
  const s = d.parent_id ? [...d.ancestors.slice(1).map((a) => a.folder_name), d.folder_name].join('/') : p.project_name
  return s.length > 200 ? `…${s.slice(-199)}` : s
})

// ---------- 一排页、当前页、选择 ----------

interface PageItem extends FilmItem {
  review_status?: ReviewStatus
  review_round?: number
}

const items = computed<PageItem[]>(() => {
  if (srcKind.value === 'local') return (local.value?.items ?? []).map((it) => ({ key: it.local_id, name: it.name, localId: it.local_id }))
  return sub.rows.value
    .filter((r) => !images.isMissing(r.file.file_id))
    .map((r) => ({ key: r.file.file_id, name: r.file.file_name, fileId: r.file.file_id, review_status: r.file.review_status, review_round: r.file.review_round }))
})
const itemByKey = computed(() => new Map(items.value.map((it) => [it.key, it])))
const unit = computed(() => (srcKind.value === 'local' ? '张' : '页'))
const listState = computed(() => (srcKind.value === 'local' ? (local.value ? 'ready' : 'idle') : sub.state.value))

const currentKey = ref<string | null>(null)
const selected = shallowRef<ReadonlySet<string>>(new Set())
let anchor: string | null = null
const current = computed(() => (currentKey.value ? (itemByKey.value.get(currentKey.value) ?? null) : null))
const selectedItems = computed(() => items.value.filter((it) => selected.value.has(it.key)))

// 列出来以后：带过来的页预先选好；否则看第一页。删掉的页不再算选中、不再是当前页。
watch([items, listState], ([list, st]) => {
  if (st !== 'ready') return
  if (srcKind.value === 'project' && handoff && handoff.folderId === sub.rootId.value) {
    const want = new Set(handoff.ids)
    const picked = list.filter((it) => want.has(it.key))
    handoff = null
    if (picked.length) {
      selected.value = new Set(picked.map((it) => it.key))
      currentKey.value = picked[0]!.key
      anchor = currentKey.value
      return
    }
  }
  const present = itemByKey.value
  if ([...selected.value].some((k) => !present.has(k))) selected.value = new Set([...selected.value].filter((k) => present.has(k)))
  if (!currentKey.value || !present.has(currentKey.value)) {
    currentKey.value = list[0]?.key ?? null
    anchor = currentKey.value
    if (currentKey.value && !selected.value.size) selected.value = new Set([currentKey.value])
  }
})

/**
 * 保存到原位置的一批开始了：这一串操作已经用掉。当前页处理完、整批做完、换了页时重新读当前页并清空操作（在那之前
 * 画面留着处理后的样子，操作栏不能点）。
 */
const opsUsed = ref(false)

function sourceOf(it: PageItem | null): Source | null {
  return it ? (it.fileId ? { fileId: it.fileId } : { localId: it.localId! }) : null
}

function reopenCurrent() {
  opsUsed.value = false
  void ed.open(sourceOf(current.value))
}

watch(currentKey, () => {
  if (opsUsed.value) reopenCurrent()
  else void ed.switchSource(sourceOf(current.value))
})

async function pick(key: string, mods: { toggle: boolean; range: boolean }) {
  if (mods.range && anchor) {
    const list = items.value
    const a = list.findIndex((it) => it.key === anchor)
    const b = list.findIndex((it) => it.key === key)
    if (a >= 0 && b >= 0) {
      const next = new Set(selected.value)
      for (const it of list.slice(Math.min(a, b), Math.max(a, b) + 1)) next.add(it.key)
      selected.value = next
    }
    return
  }
  if (mods.toggle) {
    const next = new Set(selected.value)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    selected.value = next
    anchor = key
    return
  }
  if (key !== currentKey.value) {
    if (!opsUsed.value && ed.hasManual()) {
      const ok = await confirm('换一页会去掉手画的框和手拖的角度', { description: '它们只用于画它的那一页；其余的操作留着。', confirmText: '换页' })
      if (!ok) return
      ed.dropManual()
    }
    currentKey.value = key
  }
  selected.value = new Set([key])
  anchor = key
}

function selectAll() {
  selected.value = new Set(items.value.map((it) => it.key))
}

/** 操作栏要的"正在修的页"（本机图片没有）。 */
const editTarget = computed<EditTarget | null>(() => {
  const it = current.value
  return it?.fileId ? { file_id: it.fileId, file_name: it.name, review_status: it.review_status, review_round: it.review_round } : null
})

function onRestored(e: { fileId: string; result: EditResponse }) {
  const f = sub.folderOf.value.get(e.fileId)
  if (f) void sub.refresh([f])
}

// ---------- 批量 ----------

const batch = useImageBatch({
  projectId: () => project.currentId,
  enabled: available,
  onPagesChanged(pages) {
    // 处理完、撤销完的页：封面、版本号变了，一起重取；当前页重新读。
    const ids = pages.map((p) => p.file_id).filter(Boolean)
    if (ids.length) {
      images.invalidate(ids)
      images.request(ids.filter((id) => itemByKey.value.has(id)))
    }
    const cur = currentKey.value
    if (!cur || !pages.some((p) => batchPageKey(p) === cur) || !current.value?.fileId) return
    if (opsUsed.value || !ed.dirty.value) reopenCurrent()
  },
})

/** 这一次进页面开始的那一批。 */
const sessionBatchId = ref<string | null>(null)
const live = computed(() => {
  const s = batch.live.status.value
  if (!s) return null
  // 以前留下的一批只在没做完时显示（可以继续）；接上的见下面。
  return s.batch_id === sessionBatchId.value || s.state === 'running' || s.state === 'paused' ? s : null
})
const liveActive = computed(() => live.value?.state === 'running' || live.value?.state === 'paused')

// 不是这一次进页面开始的一批（关掉客户端再打开后继续的、离开页面时还在跑的）也接上，做完后标记和详情还在：还在进行的
// 直接接上；刚做完的（10 分钟内）要有页在现在这一排里。
const ADOPT_FINISHED_MS = 10 * 60_000
const livePagesHere = computed(() => {
  for (const k of batch.live.pages.keys()) if (itemByKey.value.has(k)) return true
  return false
})
watch(
  [() => batch.live.status.value, livePagesHere],
  ([s, here]) => {
    if (!s || s.batch_id === sessionBatchId.value) return
    const active = s.state === 'running' || s.state === 'paused'
    const fresh = s.state === 'finished' && here && s.finished_at !== null && Date.now() - s.finished_at < ADOPT_FINISHED_MS
    if (active || fresh) sessionBatchId.value = s.batch_id
  },
  { immediate: true },
)
const liveProgress = computed(() => {
  const c = live.value?.counts
  return c ? `${c.done + c.skipped + c.failed} / ${c.total}` : ''
})

function mark(key: string): FilmMark | null {
  const s = live.value
  if (!s || s.state === 'undoing' || s.state === 'undo_paused' || s.state === 'undone') return null
  const p = batch.live.pages.get(key)
  if (!p || p.state === 'pending') return null
  return p.state
}

// 整批做完了：保存到原位置的，当前页还没重新读就现在读。
watch(
  () => live.value?.state,
  (st) => {
    if (st === 'finished' && opsUsed.value) reopenCurrent()
  },
)

const saveOpen = ref(false)
const scopes = computed<ScopeOption[]>(() => {
  const cur = current.value
  if (!cur) return []
  const rejected = (list: PageItem[]) => list.filter((it) => it.review_status === 'rejected').length
  const out: ScopeOption[] = [{ key: 'one', label: `这一${unit.value}`, count: 1, rejected: rejected([cur]) }]
  const sel = selectedItems.value
  if (sel.length > 1) out.push({ key: 'selected', label: `选中的 ${sel.length} ${unit.value}`, count: sel.length, rejected: rejected(sel) })
  if (items.value.length > 1) out.push({ key: 'all', label: `全部 ${items.value.length} ${unit.value}`, count: items.value.length, rejected: rejected(items.value) })
  return out
})
const hasManual = computed(() => ed.rows.value.some((r) => isManualOp(r.op)))
const canSave = computed(() => !!current.value && ed.ready.value && !ed.busy.value && !ed.frame.value && !liveActive.value && !opsUsed.value && !ed.flowEdit.value)

function openSave() {
  if (canSave.value) saveOpen.value = true
}

async function startBatch(choice: { scope: ScopeKey; dest: Dest }) {
  const p = project.current
  const cur = current.value
  if (!p || !cur || batch.acting.value) return
  const list = choice.scope === 'one' ? [cur] : choice.scope === 'selected' ? selectedItems.value : items.value
  const sources: BatchSource[] = list.map((it) => (it.fileId ? { fileId: it.fileId, name: it.name } : { localId: it.localId! }))
  const at = list.findIndex((it) => it.key === cur.key)
  const label = srcKind.value === 'project' ? folderLabel.value || p.project_name : `本机图片 ${items.value.length} 张`
  try {
    const s = await batch.start({ projectId: p.id, label, sources, ops: ed.ops.value, current: at >= 0 ? at : null, dest: choice.dest })
    sessionBatchId.value = s.batch_id
    saveOpen.value = false
    if (choice.dest.type === 'inplace') {
      opsUsed.value = true
      // 已经做完了（很快的一批，事件比这里早到）。
      if (batch.live.status.value?.state === 'finished') reopenCurrent()
    }
  } catch (e) {
    toast.error(batchErrorText(e))
  }
}

async function batchAct(run: () => Promise<unknown>) {
  try {
    await run()
  } catch (e) {
    toast.error(batchErrorText(e))
  }
}

// 最近一次批量（保存到原位置的）和撤销。
const recent = computed(() => batch.recent.status.value)
const recentCanUndo = computed(() => {
  const r = recent.value
  return !!r && (r.state === 'finished' || r.state === 'paused') && r.counts.processing === 0 && r.counts.done > 0
})

async function undoRecent() {
  const r = recent.value
  if (!r) return
  const ok = await confirm('撤销最近一次批量？', { description: `${r.counts.done} 页恢复到处理之前的那一版；之后又改过的页不动。`, confirmText: '撤销' })
  if (ok) await batchAct(batch.undo)
}

// 详情：跳过的原因、失败的错误、测不了跳过的操作（M19-6：找不了印章时的印章增强）、撤销时没动的页。
const details = reactive({ open: false, which: 'live' as 'live' | 'recent' })
interface DetailRow {
  key: string
  name: string
  kind: 'failed' | 'skipped' | 'unavailable' | 'undo_skipped' | 'undo_failed'
  text: string
}
const detailRows = computed<DetailRow[]>(() => {
  const t = details.which === 'live' ? batch.live : batch.recent
  const out: DetailRow[] = []
  let i = 0
  for (const [key, p] of t.pages) {
    i++
    const name = p.name ?? itemByKey.value.get(key)?.name ?? `第 ${i} 页`
    if (details.which === 'recent') {
      if (p.undo === 'skipped') out.push({ key, name, kind: 'undo_skipped', text: '之后又改过，没动' })
      else if (p.undo === 'failed') out.push({ key, name, kind: 'undo_failed', text: p.error?.message ?? '撤销失败' })
    } else if (p.state === 'failed') out.push({ key, name, kind: 'failed', text: p.error?.message ?? '失败' })
    else if (p.state === 'skipped') {
      const note = unavailableText(p)
      out.push({ key, name, kind: 'skipped', text: note ? `${skipReasonText(p.reason)}（${note}）` : skipReasonText(p.reason) })
    } else if (p.state === 'done' && p.unavailable?.length) out.push({ key, name, kind: 'unavailable', text: unavailableText(p) })
  }
  return out.sort((a, b) => (a.kind === b.kind ? 0 : a.kind.endsWith('failed') ? -1 : 1))
})
/** 这一批里测不了、跳过了操作的页（M19-6）。 */
const liveUnavailable = computed(() => unavailableSummary(batch.live.pages.values()))
function showDetails(which: 'live' | 'recent') {
  Object.assign(details, { open: true, which })
}
/** 下载到本机的一批写到了哪个文件夹。 */
const liveDestText = computed(() => {
  const s = live.value
  if (!s || s.state !== 'finished') return ''
  if (!s.counts.done) return ''
  if (s.dest.type === 'local') return `已存到 ${s.dest.path}`
  if (s.dest.type === 'folder') return '已存到项目文件夹'
  return ''
})

// ---------- 实时事件 ----------

const pendingFolders = new Set<string>()
const pendingFiles = new Set<string>()
let pendingFull = false
const events = useEventBatch(applyEvents, { burstMaxWaitMs: 3000 })

function onEvent(e: ProjectEvent) {
  if (e.type === 'resync') pendingFull = true
  else if (e.type === 'folders.changed' || e.type === 'files.changed') {
    e.folder_ids?.forEach((id) => pendingFolders.add(id))
    e.file_ids?.forEach((id) => pendingFiles.add(id))
  } else return
  events.schedule()
}

async function applyEvents() {
  if (pendingFull) {
    pendingFull = false
    pendingFolders.clear()
    pendingFiles.clear()
    images.invalidate()
    await Promise.all([sub.refresh(sub.loadedIds()), tree.refreshShown()])
    return
  }
  const folders = new Set(pendingFolders)
  const files = [...pendingFiles]
  pendingFolders.clear()
  pendingFiles.clear()
  if (files.length) {
    images.invalidate(files)
    images.request(files.filter((id) => itemByKey.value.has(id)))
    for (const id of files) {
      const f = sub.folderOf.value.get(id)
      if (f) folders.add(f)
    }
  }
  await Promise.all([sub.refresh(folders), tree.refresh(folders)])
}

useProjectStream(() => (available ? project.currentId : null), {
  onEvent,
  onOpen: (first) => {
    if (!first) {
      pendingFull = true
      events.schedule()
    }
  },
})

// ---------- 换项目、换文件夹、离开 ----------

watch(
  [() => project.current?.id ?? null, folderQuery],
  async ([pid, q]) => {
    const p = project.current
    if (!pid || !p) {
      lastProjectId = null
      return
    }
    if (pid !== lastProjectId) {
      const switchedByUser = lastProjectId !== null && !adopting
      lastProjectId = pid
      adopting = false
      tree.reset({ id: p.root_folder_id, folder_name: p.project_name })
      sessionBatchId.value = null
      if (switchedByUser && q) {
        await router.replace({ query: {} })
        return
      }
    }
    await openFolder(q)
  },
  { immediate: true },
)

onBeforeRouteLeave(() => confirmDiscard())
// 同一页里换文件夹（地址栏的 folder 变了）：树上点的已经确认过；后退、前进在这里问。
onBeforeRouteUpdate((to, from) => {
  if (to.query.folder === from.query.folder || folderConfirmed) {
    folderConfirmed = false
    return true
  }
  return confirmDiscard()
})

onMounted(() => {
  void project.ensureLoaded()
})
onBeforeUnmount(() => {
  alive = false
  stopDrop?.()
  dropLocal()
})

// 开着对话框、菜单时编辑器的键不管（操作栏里存为流程、管理流程的面板和删除确认、"···"菜单也是：空格是点开关、按钮，M20-1）。
function modalOpen(): boolean {
  return !!document.querySelector('[role=dialog], [role=alertdialog], [role=menu]')
}
ed.bindKeys({ enabled: () => mode === 'shell' && !ask.open && !saveOpen.value && !details.open && !modalOpen(), onSave: openSave })
</script>

<template>
  <div
    class="flex min-h-0 flex-1 flex-col"
    data-testid="image-page"
    :data-mode="mode"
    :data-source="srcKind"
    :data-list="listState"
    :data-count="items.length"
    :data-batch="live?.state"
  >
    <header class="relative flex h-[52px] shrink-0 items-center gap-2.5 border-b px-4">
      <Button
        v-if="mode === 'shell'"
        variant="ghost"
        size="icon"
        class="-ml-1.5"
        title="来源"
        :aria-pressed="srcOpen"
        data-testid="image-source-toggle"
        @click="srcOpen = !srcOpen"
      ><PanelLeftIcon /></Button>
      <h1 class="shrink-0 text-[15px] font-semibold">图像处理</h1>
      <span v-if="mode === 'shell' && listState === 'ready'" class="min-w-0 truncate text-muted-foreground" data-testid="image-path">
        {{ srcKind === 'local' ? '本机' : (detail?.folder_name ?? '') }} · {{ items.length }} {{ unit }}
      </span>
      <div class="flex-1" />
      <template v-if="mode === 'shell' && project.current">
        <div class="absolute top-1/2 left-1/2 flex -translate-x-1/2 -translate-y-1/2 items-center">
          <Button variant="ghost" size="icon" title="撤销" :disabled="!ed.canUndo.value || ed.busy.value || opsUsed" data-testid="image-undo" @click="ed.undo()"><Undo2Icon /></Button>
          <Button variant="ghost" size="icon" title="重做" :disabled="!ed.canRedo.value || ed.busy.value || opsUsed" data-testid="image-redo" @click="ed.redo()"><Redo2Icon /></Button>
        </div>
        <span v-if="live?.state === 'paused'" class="text-xs text-muted-foreground" data-testid="image-paused-reason">{{ pausedReasonText(live.paused_reason) }}</span>
        <Button
          variant="ghost"
          :aria-pressed="ed.holding.value"
          :disabled="!ed.ready.value || !ed.dirty.value"
          data-testid="image-hold-original"
          @pointerdown="ed.hold(true)"
          @pointerup="ed.hold(false)"
          @pointerleave="ed.hold(false)"
        >原图</Button>
        <template v-if="liveActive">
          <Button v-if="live?.state === 'running'" variant="outline" :disabled="!!batch.acting.value" data-testid="image-pause" @click="batchAct(batch.pause)">暂停</Button>
          <Button v-else variant="outline" :disabled="!!batch.acting.value" data-testid="image-resume" @click="batchAct(batch.resume)">继续</Button>
          <Button disabled class="tabular-nums disabled:opacity-100" data-testid="image-progress">
            <LoaderCircleIcon v-if="live?.state === 'running'" class="animate-spin" />{{ liveProgress }}
          </Button>
        </template>
        <Button v-else :disabled="!canSave" data-testid="image-save" @click="openSave()">保存…</Button>
      </template>
    </header>

    <!-- 浏览器里 -->
    <div v-if="mode === 'browser'" class="flex flex-1 items-start justify-center p-6">
      <div class="mt-10 flex items-center gap-2 text-sm text-muted-foreground" data-testid="image-browser-notice">
        <MonitorIcon class="size-4" />图像处理{{ SHELL_ONLY }}
      </div>
    </div>

    <!-- 客户端没有这项能力 -->
    <div v-else-if="mode === 'old-client'" class="flex flex-1 items-start justify-center p-6">
      <div class="mt-10 text-sm text-muted-foreground" data-testid="image-client-old">{{ CLIENT_TOO_OLD }}</div>
    </div>

    <div v-else-if="!project.current" class="flex flex-1 items-center justify-center p-6 text-sm text-muted-foreground">
      <LoaderCircleIcon v-if="project.state === 'loading' || project.state === 'idle'" class="size-4 animate-spin" />
      <span v-else>没有可进入的项目</span>
    </div>

    <div v-else class="image-drop relative flex min-h-0 flex-1" data-file-drop-target="image-local">
      <!-- 左：来源 -->
      <aside v-show="srcOpen" class="flex w-[216px] shrink-0 flex-col border-r bg-sidebar/60" data-testid="image-source-panel">
        <div class="ui-seg sm mx-3 mt-3 mb-2.5 w-auto!" role="radiogroup" aria-label="来源">
          <button type="button" role="radio" class="flex-1" :aria-checked="srcKind === 'project'" data-testid="image-source-kind" data-kind="project" @click="switchKind('project')">项目</button>
          <button type="button" role="radio" class="flex-1" :aria-checked="srcKind === 'local'" data-testid="image-source-kind" data-kind="local" @click="switchKind('local')">本机</button>
        </div>
        <div v-if="srcKind === 'project'" class="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
          <FolderTree :tree="tree" :selected-id="folderQuery" @select="selectFolder">
            <template #suffix="{ folder: f, selected: on }">
              <small v-if="f.file_count >= 0" class="shrink-0 text-xs" :class="on ? 'text-white/85' : 'text-faint'" data-testid="tree-folder-count" :data-folder-id="f.id">{{ f.file_count }}</small>
            </template>
          </FolderTree>
        </div>
        <div v-else class="flex min-h-0 flex-1 flex-col gap-1.5 px-3 pb-2">
          <Button variant="outline" :disabled="picking" data-testid="local-pick-files" @click="pickLocalImages('files')">选择文件…</Button>
          <Button variant="outline" :disabled="picking" data-testid="local-pick-folder" @click="pickLocalImages('folder')">选择文件夹…</Button>
          <template v-if="local">
            <p v-if="local.truncated" class="mt-1 text-xs text-warn" data-testid="local-truncated">选了 {{ local.truncated }} 张，只放前 {{ LOAD_CAP }} 张</p>
            <template v-if="local.skipped.length">
              <p class="mt-1 text-xs text-muted-foreground">{{ local.skipped.length }} 个没放进来</p>
              <ul class="min-h-0 flex-1 overflow-y-auto text-xs" data-testid="local-skipped">
                <li v-for="(s, i) in local.skipped" :key="i" class="py-0.5" data-testid="local-skipped-item">
                  <div class="truncate" :title="s.name">{{ s.name }}</div>
                  <div class="text-faint">{{ LOCAL_SKIP_LABEL[s.reason] ?? s.reason }}</div>
                </li>
              </ul>
            </template>
          </template>
        </div>

        <!-- 最近一次批量（保存到原位置的） -->
        <div v-if="recent" class="shrink-0 border-t px-3 py-2.5 text-xs" data-testid="image-recent" :data-state="recent.state">
          <div class="text-faint">最近一次批量 · {{ batchTime(recent.created_at) }}</div>
          <div class="mt-0.5 truncate" :title="recent.label">{{ recent.label }}</div>
          <div class="mt-0.5 text-muted-foreground">
            <template v-if="recent.state === 'undoing'">正在撤销 {{ recent.counts.undo_done + recent.counts.undo_skipped + recent.counts.undo_failed }} / {{ recent.counts.done }}</template>
            <template v-else-if="recent.state === 'undo_paused'">撤销停下了</template>
            <template v-else-if="recent.state === 'undone'">
              已撤销 {{ recent.counts.undo_done }} 页<template v-if="recent.counts.undo_skipped"> · {{ recent.counts.undo_skipped }} 页没动</template
              ><template v-if="recent.counts.undo_failed"> · {{ recent.counts.undo_failed }} 页失败</template>
            </template>
            <template v-else>完成 {{ recent.counts.done }} · 跳过 {{ recent.counts.skipped }}<template v-if="recent.counts.failed"> · 失败 {{ recent.counts.failed }}</template></template>
          </div>
          <div class="mt-1 flex gap-3 empty:hidden">
            <button v-if="recentCanUndo" type="button" class="font-medium text-primary hover:opacity-70 disabled:opacity-40" :disabled="!!batch.acting.value" data-testid="recent-undo" @click="undoRecent()">撤销</button>
            <button
              v-if="recent.state === 'undo_paused' || (recent.state === 'undone' && recent.counts.undo_failed > 0)"
              type="button"
              class="font-medium text-primary hover:opacity-70 disabled:opacity-40"
              :disabled="!!batch.acting.value"
              data-testid="recent-resume"
              @click="batchAct(recent.state === 'undone' ? batch.undo : batch.resumeUndo)"
            >{{ recent.state === 'undone' ? '再撤销失败的' : '继续' }}</button>
            <button
              v-if="recent.counts.undo_skipped + recent.counts.undo_failed > 0"
              type="button"
              class="font-medium text-primary hover:opacity-70"
              data-testid="recent-details"
              @click="showDetails('recent')"
            >详情</button>
          </div>
        </div>
      </aside>

      <!-- 中：大图和一排缩略图 -->
      <section class="flex min-w-0 flex-1 flex-col bg-muted">
        <EditCanvas :ed="ed">
          <template #empty>
            <div class="absolute inset-0 flex items-center justify-center text-sm text-muted-foreground" data-testid="image-empty">
              <LoaderCircleIcon v-if="listState === 'loading'" class="size-5 animate-spin" />
              <span v-else-if="listState === 'error'" class="text-destructive">{{ sub.error.value }}</span>
              <span v-else-if="listState === 'ready'">这里没有图片</span>
              <span v-else>{{ srcKind === 'local' ? '还没有选图片' : '还没有选文件夹' }}</span>
            </div>
          </template>
          <template #overlay>
            <FlowEditBanner :ed="ed" />
          </template>
        </EditCanvas>
        <template v-if="items.length">
          <div class="flex h-7 shrink-0 items-center gap-3 px-4 text-xs text-muted-foreground" data-testid="film-bar">
            <span class="shrink-0" data-testid="film-count">选中 {{ selectedItems.length }} {{ unit }}</span>
            <span v-if="srcKind === 'project' && sub.truncated.value" class="shrink-0 text-warn" data-testid="image-truncated">超过 {{ LOAD_CAP }} 页，只放前 {{ LOAD_CAP }} 页</span>
            <template v-if="live && live.state === 'finished'">
              <span
                class="min-w-0 truncate"
                :title="liveDestText || undefined"
                data-testid="image-result"
                :data-done="live.counts.done"
                :data-skipped="live.counts.skipped"
                :data-failed="live.counts.failed"
              >
                完成 {{ live.counts.done }}<template v-if="live.counts.skipped"> · 跳过 {{ live.counts.skipped }}</template
                ><template v-if="live.counts.failed"> · <span class="text-destructive">失败 {{ live.counts.failed }}</span></template>
                <template v-if="liveUnavailable.count"> · <span data-testid="image-unavailable">{{ liveUnavailable.label }}没做 {{ liveUnavailable.count }} 页</span></template>
                <template v-if="liveDestText"> · {{ liveDestText }}</template>
              </span>
              <button v-if="live.counts.failed" type="button" class="shrink-0 font-medium text-primary hover:opacity-70 disabled:opacity-40" :disabled="!!batch.acting.value" data-testid="image-retry" @click="batchAct(batch.retryFailed)">重试失败的</button>
              <button v-if="live.counts.failed + live.counts.skipped + liveUnavailable.count" type="button" class="shrink-0 font-medium text-primary hover:opacity-70" data-testid="image-details" @click="showDetails('live')">详情</button>
            </template>
            <span class="flex-1" />
            <button type="button" class="shrink-0 font-medium text-primary hover:opacity-70" data-testid="film-select-all" @click="selectAll()">全选</button>
          </div>
          <FilmStrip :items="items" :current-key="currentKey" :selected="selected" :mark="mark" @pick="pick" />
        </template>
      </section>

      <!-- 右：操作栏 -->
      <OpsPanel :ed="ed" :file="editTarget" :disabled="opsUsed" :manage-flows="manageFlows" @restored="onRestored" />
    </div>

    <SaveSheet
      v-if="project.current"
      v-model:open="saveOpen"
      :kind="srcKind"
      :scopes="scopes"
      :default-scope="selectedItems.length > 1 ? 'selected' : 'one'"
      :has-ops="ed.dirty.value"
      :has-manual="hasManual"
      :project="project.current"
      :folder-id="folderQuery"
      :starting="batch.acting.value === 'start'"
      @save="startBatch"
    />

    <Dialog v-model:open="details.open">
      <DialogContent class="grid-cols-[minmax(0,1fr)] gap-3 sm:max-w-[440px]" data-testid="batch-details">
        <DialogHeader>
          <DialogTitle>{{ details.which === 'live' ? (liveUnavailable.count ? '跳过、失败和没做完的' : '跳过和失败的') : '撤销时没动的' }}</DialogTitle>
          <DialogDescription class="sr-only">每页的原因</DialogDescription>
        </DialogHeader>
        <ul class="max-h-[50vh] overflow-y-auto">
          <li v-for="r in detailRows" :key="r.key" class="ui-row min-h-9!" data-testid="batch-detail-row" :data-kind="r.kind">
            <span class="min-w-0 flex-1 truncate" :title="r.name">{{ r.name }}</span>
            <span class="max-w-[70%] shrink-0 text-right text-xs" :class="r.kind.endsWith('failed') ? 'text-destructive' : 'text-muted-foreground'">{{ r.text }}</span>
          </li>
        </ul>
      </DialogContent>
    </Dialog>

    <ConfirmDialog
      v-model:open="ask.open"
      :title="ask.title"
      :description="ask.description || undefined"
      :confirm-text="ask.confirmText"
      :destructive="ask.destructive"
      @confirm="answer(true)"
    />
  </div>
</template>
