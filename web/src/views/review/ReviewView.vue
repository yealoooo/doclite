<script setup lang="ts">
// 审核台 /review（M2-6；M17-4 改版，requirements 5.8"审核台"、Mockup doclite-image-review-redesign.html；菜单码 review）。
// 审核员只做一件事：看图 → 通过 / 驳回 → 下一张。
//
// 布局：
// - 中间是图，占满（M2-4 的 ImageViewer；按 C 换成 CompareViewer：左边是上一轮被驳回的版本，标出原因）。客户端里看当前
//   这张时给下一张提前切块（prepareTiles，M2-3）。图上方的小条只放状态：第 2 轮起"上次驳回 <原因>"和"对比"、"DPI 不足（n）"、
//   "只看了封面"、不能审的原因、对比时的"并排 / 切换 / 退出对比"。
// - 图正下方（位置不变）："驳回 R""通过 A"；点"驳回"在按钮上方弹出原因列表；不是待审时同一个位置显示状态（ReviewActions）。
// - 最下面一排缩略图（ReviewStrip）：当前范围里分给我的页（`GET /api/me/reviews`，useMyReviews，不带状态筛选），按原来的
//   顺序，审过的变淡并留在原位，点一张跳过去。
// - 工具栏：文件夹下拉（"全部"和有我的页的文件夹，带待审数；底下"其他项目还有 n 个待审"，点一个项目切过去）、进度
//   "已审 x / y"、缩放、旋转（只转视图）、"修图"、批量、详情 ⓘ、实时状态。范围跟随项目切换（Q12），可以缩到一个文件夹子树
//   （地址栏 `?folder=<id>`）。
// - 详情（默认收起，ⓘ 从右边滑出，ReviewDetail）：文件名、位置、规格的小标签，"版本和审核"时间线（M22-6：每版挂它的审核结果，
//   旧版本"和当前对比"，也可以勾两版；已取消的默认隐藏）、归类信息、下载原图。进对比时自动收起（ⓘ 还能打开），退出对比恢复。
// - 批量（工具栏的网格图标，ReviewBatch）：单独的缩略图视图，列出当前范围里的待审，点选、Shift 连选、"全选"、
//   "通过选中的"（Q9：最多 500 个，确认框写明个数）。
// is_current 为 false 的页（后来被撤回或改派，只是历史）只显示状态、不给撤回。
//
// 修图（requirements 5.12"入口"，M17）：工具栏"修图"和键 E 原地进入编辑器（ImageEditor，盖住这一页的内容区；只在客户端里、
// 有能力 imageops 时，否则提示"请在客户端中使用 / 请升级客户端"）；完成、取消后回到这一页，出了新版本（完成、恢复旧版本）时
// 这里重取图片信息、版本和审核记录，看的是新版本，可以直接按 A。编辑器开着时这一页的键盘不管。工具栏原来的 ⟲ ⟳ 只转视图、不保存，不变。
// 批量通过带上每页看到的版本（snapshot_ids，M12-1：图片信息里的当前版本，没取过的先取）；409 conflict（有页刚有了新版本）
// 提示"有 n 页刚有了新版本，请看过再通过"并刷新。
//
// 全键盘（Q3，document 上绑，见 onKeydown）：← → ↑ ↓ 上一张、下一张；A 通过并跳到下一张待审；E 修图；R 打开驳回面板
// （1–9 勾选原因、Tab 到说明框、Enter 确认、Esc 取消）；空格 适合窗口和 100% 切换；+ − 0 缩放；[ ] 向左、向右旋转
// （不保存）；C 打开或关闭对比；对比时 V 在同一位置切换看另一版（Q2 的"另给一个快捷键"，自定）；Esc 依次关面板、对比、
// 批量视图里的多选（再按一次回到看图）。批量视图里只认 Esc。
// 焦点在输入框时字母键不触发；按住不放的重复按键（e.repeat）一律忽略；带 Ctrl/⌘/Alt 的不处理（留给浏览器）。
// "同一张图的请求在途时不接受新的操作"：这个文件的审核请求在途时、原图还在加载时（M2-4 须知：status.phase 为
// loading），不能通过、驳回（翻页、缩放照常）。
// 审的必须是看到的那一版（验收第 1 轮，用户决定；design §4.4）：原图和封面都没显示出来时不能审；原图加载失败、
// 只显示了封面时先确认再审；原图太大或看不了、只显示了封面时可以审，画面上醒目标出"只看了封面"；对比时右边不是
// 当前版本、同位切换正在看左边（上一轮）时不能审（并排时第一次按 V 直接显示左边）。见下面的 seen、canAct。
// 版本对比（M22-2，客户端有能力 imageops5 时，cmp.rich）：对比换成 VersionCompare（并排、滑动、洋葱皮、差异，几步和位置），
// 当前版在两边之一就能审（不在时照旧不能审）；在滑动、洋葱皮、差异里按通过（A 或按钮）先切回并排、提示"再按一次 A"，不提交；V 交给它
// （洋葱皮里两版之间切换）。已修图的页（edited）图上方的小条写"修过 比上一版：<几步>"（imageops_history，按版本记住）和"对比"。
//
// 提交审核带上看到的 snapshot_id（batch 的当前版本）。403 `not_assignee`、409 `invalid_state`、409 `conflict` 时提示、
// 重新取这个文件并整体刷新列表；`conflict`（刚重扫出新版本）另外重取图片信息。通过、驳回成功后跳到下一张待审。
//
// 实时（useProjectStream，去抖 300 ms、最多等 1 秒）：`files.changed` 的 file_ids 在列表里的逐个刷新（被改派走的
// 从待办里消失），不在列表里的、只带 folder_ids 的（超过 500 个文件）按 useMyReviews 的规则核对计数或按文件夹整体重拉；
// `folders.changed`、`resync`、断线重连整体重拉。M3-7：详情栏的归类信息在当前这张的 `files.changed`、任何一条
// `catalog.changed` 和整体重拉时重新取（catalogRefresh）。
//
// 截图脚本用的属性：data-testid=review-page（data-list、data-stream、data-current、data-phase（当前原图的状态）、data-seen、
// data-busy、data-compare、data-mode（view / batch）、data-prepared（壳里最近一次提前切块的 file_id））；范围 review-scope
// （data-folder-id；下拉里 review-scope-all、review-scope-folder、review-refresh、other-projects（data-count）、other-project）；
// 进度 review-progress（data-all、data-open、data-approved、data-rejected、data-low-dpi）；小条 review-hint（里面
// viewer-prev-reject、review-compare、review-hint-low-dpi、review-cover-only、review-blocked、compare-mode-side、
// compare-mode-toggle、compare-close）；工具栏 viewer-zoom-out、viewer-zoom、viewer-zoom-in、viewer-rotate-left、
// viewer-rotate-right、review-edit、review-batch-open、review-info-toggle；详情栏 review-right；批量 batch-bar
// （data-selected、data-eligible）、batch-back、batch-select-all、batch-approve。
import {
  ChevronDownIcon,
  ChevronLeftIcon,
  InfoIcon,
  LayoutGridIcon,
  LoaderCircleIcon,
  MinusIcon,
  PlusIcon,
  RotateCcwIcon,
  RotateCwIcon,
} from '@lucide/vue'
import { useEventListener } from '@vueuse/core'
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowReactive, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import { batchFiles, getFileSnapshots } from '@/api/files'
import { getFolder } from '@/api/folders'
import { errorMessage, HANDLE_ALL, isApiError, toastOpError } from '@/api/http'
import {
  approveMany,
  getFileReviews,
  getReviewSettings,
  listMyReviews,
  MAX_APPROVE_FILE_IDS,
  reopenFile,
  submitReview,
} from '@/api/reviews'
import type { FileReviews, MyReviewFolder, MyReviewItem, ProjectEvent, ReviewSettings, SnapshotItem } from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import ImageEditor from '@/components/imageedit/ImageEditor.vue'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import CompareViewer, { type CompareSide, type CompareSideKey } from '@/components/viewer/CompareViewer.vue'
import VersionCompare from '@/components/viewer/VersionCompare.vue'
import ImageViewer, { type ViewerStatus, type ViewerView } from '@/components/viewer/ImageViewer.vue'
import { staleInfo } from '@/components/viewer/viewer-status'
import PageHeader from '@/components/app/PageHeader.vue'
import StreamStatus from '@/components/app/StreamStatus.vue'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { useSelection } from '@/composables/useSelection'
import { useSnapshotCompare } from '@/composables/useSnapshotCompare'
import { shellImages } from '@/lib/client'
import { cachedHistory, stepsSummary } from '@/lib/compare'
import { isEdited, snapshotLabel } from '@/lib/files'
import { type EditTarget, imageEditAvailable, imageEditUnavailableText } from '@/lib/imageedit'
import { prepareTiles } from '@/lib/image-cache'
import { currentOriginalUrl, openOriginal, urlFresh } from '@/lib/original'
import { rejectReasonsText } from '@/lib/reject-reasons'
import type { ViewerImageInfo } from '@/lib/viewer/load-original'
import { useImageInfoStore } from '@/stores/image-info'
import { useProjectStore } from '@/stores/project'
import { useSessionStore } from '@/stores/session'

import ReviewActions from './ReviewActions.vue'
import ReviewBatch from './ReviewBatch.vue'
import ReviewDetail from './ReviewDetail.vue'
import ReviewStrip from './ReviewStrip.vue'
import { defaultComparePair, previousRejection, rejectionForSnapshot } from './review-file'
import { REFRESH_FILES_MAX, useMyReviews } from './useMyReviews'
import { useReviewKeys } from './useReviewKeys'

const project = useProjectStore()
const session = useSessionStore()
const images = useImageInfoStore()
const route = useRoute()
const router = useRouter()

// ---------- 范围和列表 ----------

const folderScope = computed(() => (typeof route.query.folder === 'string' && route.query.folder ? route.query.folder : null))
/**
 * 刚在切换器里换了项目、地址栏里还是原来项目的文件夹（正在 router.replace 清掉）：这期间范围按整个项目算，免得拿
 * 新项目配旧文件夹去取，得到 404 和"文件夹不在当前项目里"的提示（审查第 1 轮）。
 */
const switchingProject = ref(false)

const list = useMyReviews(
  () =>
    project.current
      ? {
          projectId: project.current.id,
          folderId: switchingProject.value ? null : folderScope.value,
          // 不筛状态：审过的留在原位（变淡）。状态、DPI 不足这两个筛选 M17-4 去掉了，接口参数留着不用。
          state: 'all',
          lowDpi: false,
        }
      : null,
  () => session.me?.id ?? null,
  () => currentId.value,
)

/** 换了范围之后的第一批数据：当前文件不在里面时选第一个待审的（而不是"原来位置上的那个"）。 */
let pickFresh = true
let lastProjectId: string | null = null

// 范围里的文件夹不在这个项目里或已删除（404），或者地址栏里的 id 本身不对（400 invalid_input，验收第 1 轮）：
// 提示，回到整个项目。
watch(
  () => list.error.value,
  (e) => {
    if (!e || switchingProject.value) return
    if (folderScope.value && (isApiError(e, 'not_found') || isApiError(e, 'invalid_input'))) {
      toast.error(
        isApiError(e, 'invalid_input')
          ? '地址里的文件夹不对，已回到整个项目'
          : '这个文件夹不在当前项目里或已被删除，已回到整个项目',
      )
      void router.replace({ query: {} })
    }
  },
)

const items = computed(() => list.items.value)
/** 看图，还是批量视图。 */
const mode = ref<'view' | 'batch'>('view')
/** 详情栏开着没有（默认收起）。 */
const infoOpen = ref(false)
/** 当前范围里已经加载的待审（批量视图列的就是它们）。 */
const pendingItems = computed(() => items.value.filter((i) => i.status === 'open'))
/** 批量视图里选中的页。 */
const selection = useSelection(() => pendingItems.value.map((i) => i.file_id))
watch(pendingItems, () => selection.prune())

/**
 * 范围文件夹自己的名字和路径（验收第 1 轮：按各项路径的公共前缀算，范围是上层文件夹、文件都在同一个子文件夹里时会
 * 算成子文件夹）。有 files 或 scan 菜单时取 `GET /api/folders/{id}`（这个接口要这两个菜单之一；没有时调它会触发
 * 全局的 403 处理，所以不调）；否则这个文件夹里直接有分给我的文件时用 folders 里的名字，再不行写"所选文件夹"。
 */
const scopeFolderInfo = ref<{ id: string; name: string; path: string } | null>(null)
let scopeFolderSeq = 0
// 等"我的审核"按这个文件夹取成功了再取名字：说明它在当前项目里、能进（进不了项目的文件夹，folders 接口返回 403
// forbidden，会触发全局的无权处理）。
watch(
  () => list.loadedFolderId.value,
  async (id) => {
    const my = ++scopeFolderSeq
    if (!id) {
      scopeFolderInfo.value = null
      return
    }
    if (scopeFolderInfo.value?.id === id) return
    if (!(session.menuCodes.has('files') || session.menuCodes.has('scan'))) return
    try {
      const f = await getFolder(id, HANDLE_ALL)
      if (my !== scopeFolderSeq) return
      const name = f.parent_id ? f.folder_name : (project.current?.project_name ?? f.folder_name)
      const path = [...f.ancestors.map((a) => a.folder_name), f.folder_name].join('/')
      scopeFolderInfo.value = { id, name, path }
    } catch {
      // 只是名字，取不到就用下面的退路。
    }
  },
)

const scopeName = computed(() => {
  const id = folderScope.value
  if (!id) return null
  if (scopeFolderInfo.value?.id === id) return scopeFolderInfo.value.name
  return list.folderById.value.get(id)?.folder_name ?? '所选文件夹'
})

function scopeTo(folderId: string | null) {
  void router.push({ query: folderId ? { folder: folderId } : {} })
}

// ---------- 当前文件 ----------

const currentId = ref<string | null>(null)
/** 页面还在（卸载后在途的回调不再发请求）。 */
let alive = true
/** 审核请求在途的文件（同一张图的请求在途时不接受新的操作）。 */
const busyIds = shallowReactive(new Set<string>())
/** 当前文件在列表里的位置（它被拿掉时，选同一个位置上的那个，即原来的下一个）。 */
let lastIndex = 0
const current = computed(() => list.get(currentId.value) ?? null)
const currentIndex = computed(() => (currentId.value ? (list.indexOf.value.get(currentId.value) ?? -1) : -1))

watch(
  () => [items.value, list.state.value] as const,
  ([list_, state]) => {
    if (state !== 'ready') return
    const id = currentId.value
    const i = id ? list.indexOf.value.get(id) : undefined
    if (i !== undefined) {
      lastIndex = i
      pickFresh = false
      return
    }
    if (!list_.length) {
      currentId.value = null
      return
    }
    if (pickFresh || !id) {
      pickFresh = false
      const first = list_.find((it) => it.status === 'open')
      goTo((first ?? list_[0]!).file_id)
      // 已加载的都审过了、后面还有没加载的待审：接着往后取，找到第一张待审。
      if (!first) void seekFirstPending()
      return
    }
    // 当前文件不在了（改派走了、删了）：看原来位置上的那个。
    goTo(list_[Math.min(lastIndex, list_.length - 1)]!.file_id)
  },
)

/** 看这一页（缩略图那一排自己跟着滚到它）。 */
function goTo(fileId: string) {
  currentId.value = fileId
  const i = list.indexOf.value.get(fileId)
  if (i !== undefined) lastIndex = i
}

/** 打开时已加载的那些都审过了：往后一页一页取，直到出现待审的（最多 SEEK_PAGES 页），跳过去。用户自己换了页就停。 */
const SEEK_PAGES = 20
async function seekFirstPending() {
  const from = currentId.value
  for (let n = 0; n < SEEK_PAGES; n++) {
    if (!alive || currentId.value !== from || !list.hasMore.value || !(list.counts.value?.open ?? 0)) return
    const progressed = await list.loadMore()
    if (currentId.value !== from) return
    const first = items.value.find((it) => it.status === 'open')
    if (first) {
      goTo(first.file_id)
      return
    }
    if (!progressed) return
  }
}

/** 上一张、下一张（到底了先加载下一页）。 */
async function step(delta: number) {
  const n = items.value.length
  if (!n) return
  let i = currentIndex.value
  if (i < 0) {
    goTo(items.value[0]!.file_id)
    return
  }
  let j = i + delta
  if (j >= n && list.hasMore.value) {
    const from = currentId.value
    await list.loadMore()
    if (currentId.value !== from) return
    i = currentIndex.value
    j = i + delta
  }
  j = Math.max(0, Math.min(items.value.length - 1, j))
  if (j !== i) goTo(items.value[j]!.file_id)
}

function isPending(it: MyReviewItem) {
  return it.status === 'open'
}

function pendingIn(from: number, to: number): string | null {
  const list_ = items.value
  for (let k = from; k < to; k++) if (isPending(list_[k]!) && !busyIds.has(list_[k]!.file_id)) return list_[k]!.file_id
  return null
}

/**
 * 下一张待审：先从 fileId 之后找；后面没有而且也没有没加载的页了，才从头找跳过的（不含它自己）。后面还有页没加载时
 * 返回 null（由 jumpAfterReview 先加载，验收第 1 轮：不能先回绕到前面）。
 */
function nextPendingAfter(fileId: string): string | null {
  const i = list.indexOf.value.get(fileId) ?? -1
  const after = pendingIn(i + 1, items.value.length)
  if (after || list.hasMore.value) return after
  return pendingIn(0, Math.max(0, i))
}

/**
 * 通过、驳回之后跳到下一张待审；已加载的都审完了而后面还有页，先加载（没有进展——失败、正在整体重拉——就停下，
 * 不空转，审查第 1 轮）。
 */
async function jumpAfterReview(fileId: string) {
  if (currentId.value !== fileId) return
  let next = nextPendingAfter(fileId)
  while (!next && list.hasMore.value) {
    const progressed = await list.loadMore()
    if (currentId.value !== fileId) return
    next = nextPendingAfter(fileId)
    if (!progressed) break
  }
  if (next) goTo(next)
  else if (list.hasMore.value) toast.info('后面还有没加载出来的页', { id: 'all-done' })
  else toast.success(folderScope.value ? '这个文件夹里分给你的都审完了' : '分给你的都审完了', { id: 'all-done' })
}

/** 预取：当前这张的下一张（A 会跳到的那张；当前不是待审时是列表里的下一个）。 */
const nextTarget = computed(() => {
  const cur = current.value
  if (!cur) return null
  if (isPending(cur)) return nextPendingAfter(cur.file_id)
  return items.value[currentIndex.value + 1]?.file_id ?? null
})

// 当前这张和下一张的图片信息：登记成一个可见范围（和缩略图的可见范围分开），所以缩略图里这一张滚出视野之后，事件
// invalidate 时照样重取（重扫出新版本时查看器跟着换）、快过期时照样续、缓存满了也不淘汰（验收第 1 轮）。
// 下一张先取好信息，切过去时不用等 batch。
const CURRENT_OWNER = 'review-current'
watch(
  () => [currentId.value, nextTarget.value] as const,
  ([cur, next]) => {
    images.setVisible(
      CURRENT_OWNER,
      [cur, next].filter((x): x is string => !!x),
    )
  },
  { immediate: true },
)

const info = computed(() => (currentId.value ? images.get(currentId.value) : undefined))
const missing = computed(() => !!currentId.value && images.isMissing(currentId.value))
// batch 说不存在（删了、进不了项目）：重新取这个文件，从列表里拿掉。
watch(missing, (m) => {
  if (m && currentId.value) void list.refreshFiles([currentId.value])
})

// ---------- 审核设置 ----------

const settings = ref<ReviewSettings | null>(null)
/** 取驳回原因列表失败的原因（操作区显示，带"重试"；打开驳回面板时也会再取一次）。 */
const settingsError = ref<string | null>(null)
let settingsSeq = 0
async function loadSettings(pid: string) {
  const my = ++settingsSeq
  settings.value = null
  settingsError.value = null
  try {
    const res = await getReviewSettings(pid, HANDLE_ALL)
    if (my === settingsSeq) settings.value = res
  } catch (e) {
    if (my === settingsSeq) settingsError.value = errorMessage(e)
  }
}

// ---------- 当前文件的版本和审核记录 ----------

const detail = reactive({
  fileId: null as string | null,
  snapshots: null as SnapshotItem[] | null,
  reviews: null as FileReviews | null,
  state: 'idle' as 'idle' | 'loading' | 'ready' | 'error',
  error: null as string | null,
})
let detailSeq = 0
let detailTimer: ReturnType<typeof setTimeout> | null = null
let detailPromise: Promise<void> | null = null
/** 换文件之后停多久再取（快速翻页时中间那几张不取）。 */
const DETAIL_SETTLE_MS = 120

function loadDetail(fileId: string, quiet = false): Promise<void> {
  if (!alive) return Promise.resolve()
  const my = ++detailSeq
  if (!quiet || detail.fileId !== fileId) {
    detail.fileId = fileId
    detail.snapshots = null
    detail.reviews = null
    detail.state = 'loading'
    detail.error = null
  }
  detailPromise = (async () => {
    try {
      const [snaps, revs] = await Promise.all([getFileSnapshots(fileId, HANDLE_ALL), getFileReviews(fileId, HANDLE_ALL)])
      if (my !== detailSeq) return
      detail.snapshots = snaps.snapshots
      detail.reviews = revs
      detail.state = 'ready'
      detail.error = null
    } catch (e) {
      if (my !== detailSeq) return
      if (detail.state !== 'ready') {
        detail.state = 'error'
        detail.error = errorMessage(e)
      }
      // 文件没了、不能看了：列表也刷新这个文件。
      if (isApiError(e) && (e.status === 404 || e.status === 403)) void list.refreshFiles([fileId])
    }
  })()
  return detailPromise
}

watch(currentId, (fid) => {
  if (detailTimer) clearTimeout(detailTimer)
  detailTimer = null
  detailSeq++
  detail.fileId = fid
  detail.snapshots = null
  detail.reviews = null
  detail.state = fid ? 'loading' : 'idle'
  detail.error = null
  detailPromise = null
  if (!fid) return
  detailTimer = setTimeout(() => {
    detailTimer = null
    void loadDetail(fid)
  }, DETAIL_SETTLE_MS)
})

/** 等当前文件的详情取好（按 C 时还没取到就马上取）。 */
async function ensureDetail(fileId: string) {
  if (detail.fileId === fileId && detail.state === 'ready') return
  if (detailTimer) {
    clearTimeout(detailTimer)
    detailTimer = null
    await loadDetail(fileId)
    return
  }
  if (detailPromise) await detailPromise
  if (detail.fileId === fileId && detail.state !== 'ready') await loadDetail(fileId)
}

const detailForCurrent = computed(() => detail.fileId === currentId.value)
const currentSnapshotId = computed(
  () => info.value?.snapshot_id ?? detail.snapshots?.[detail.snapshots.length - 1]?.snapshot_id ?? null,
)
/** 当前这一行审的是哪一版（files/{fid}/reviews 里同一行分配的 version_no）。 */
const reviewedVersion = computed(() => {
  const it = current.value
  if (!it || !detailForCurrent.value || !detail.reviews) return null
  return detail.reviews.reviews.find((r) => r.assignment_id === it.assignment_id)?.version_no ?? null
})
const prevReject = computed(() =>
  detailForCurrent.value && detail.reviews ? previousRejection(detail.reviews.reviews, currentSnapshotId.value) : null,
)

// ---------- 查看器 ----------

const viewerRef = ref<InstanceType<typeof ImageViewer> | null>(null)
const compareRef = ref<InstanceType<typeof CompareViewer> | null>(null)
/** M22-2 的版本对比（客户端有能力 imageops5 时代替 compareRef）。 */
const richRef = ref<InstanceType<typeof VersionCompare> | null>(null)
const view = ref<ViewerView | null>(null)
/** 当前文件的原图状态（对比时取右侧，即当前版本那一侧）。 */
const viewerStatus = ref<{ fileId: string; status: ViewerStatus } | null>(null)

// 换文件的那一刻清掉（之后的状态事件才算这个文件的）；进出批量视图时查看器是重新建的，也清掉。
watch(
  [currentId, mode],
  () => {
    viewerStatus.value = null
  },
  { flush: 'sync' },
)

function onViewerStatus(s: ViewerStatus) {
  const fid = currentId.value
  if (!fid) return
  viewerStatus.value = { fileId: fid, status: s }
  if (staleInfo(s)) images.reportBroken(fid)
}

const phase = computed(() => (viewerStatus.value && viewerStatus.value.fileId === currentId.value ? viewerStatus.value.status.phase : null))
const loadStep = computed(() => (viewerStatus.value && viewerStatus.value.fileId === currentId.value ? viewerStatus.value.status.step : null))

/** 工具栏的操作发给当前显示的查看器。 */
function target() {
  if (!compare.value) return viewerRef.value
  return cmp.rich ? richRef.value : compareRef.value
}

// ---------- 对比（C） ----------

const cmp = useSnapshotCompare({
  refetch: async (fid) => {
    await loadDetail(fid, true)
    return detail.fileId === fid ? detail.snapshots : null
  },
  onStale: (fid) => images.reportBroken(fid),
})
const { pair: compare, mode: compareMode, showing: compareShowing, loading: compareLoading } = cmp
/** M22-2：对比是新的那一种（四种看法）。 */
const rich = cmp.rich
/** 对比的两个版本（左、右）。 */
const compareSids = computed(() => {
  const c = compare.value
  return c ? ([c.left.info?.snapshot_id ?? '', c.right.info?.snapshot_id ?? ''] as [string, string]) : null
})

function sideOf(s: SnapshotItem, label: string): CompareSide {
  const r = detail.reviews ? rejectionForSnapshot(detail.reviews.reviews, s.snapshot_id) : null
  return {
    info: s as ViewerImageInfo,
    versionNo: s.version_no,
    label,
    rejectReasons: r?.reject_reasons ?? null,
    rejectComment: r?.comment ?? null,
  }
}

/** 打开对比：不给 pair 时左边是上一轮被驳回的版本（没有时前一版），右边是当前版本。 */
function openCompare(pair?: [string, string]) {
  const fid = currentId.value
  if (!fid) return
  void cmp.open(async () => {
    await ensureDetail(fid)
    if (currentId.value !== fid) return null
    // 地址快过期了（页面开了很久）：重取一次版本（壳因此重新记下来源）。
    if (detail.snapshots?.some((s) => !urlFresh(s.url_expires_at))) await loadDetail(fid, true)
    if (currentId.value !== fid) return null
    const snaps = detail.snapshots
    if (!snaps) {
      toast.error('取不到这个文件的各个版本')
      return null
    }
    let left: SnapshotItem | undefined
    let right: SnapshotItem | undefined
    if (pair) {
      left = snaps.find((s) => s.snapshot_id === pair[0])
      right = snaps.find((s) => s.snapshot_id === pair[1])
    } else {
      const p = defaultComparePair(snaps, prevReject.value)
      left = p?.left
      right = p?.right
    }
    if (!left || !right) {
      toast.info('这个文件只有一个版本，没有可以对比的', { id: 'compare-single' })
      return null
    }
    const latest = snaps[snaps.length - 1]!
    // 角标是"v<n> · 类型"，当前版本再加"· 当前"（M22-6）；上一轮被驳回的看红色的"驳回 · 原因"。
    const labelOf = (s: SnapshotItem) => `${snapshotLabel(s)}${s.snapshot_id === latest.snapshot_id ? ' · 当前' : ''}`
    viewerStatus.value = null
    return {
      fileId: fid,
      left: sideOf(left, labelOf(left)),
      right: sideOf(right, labelOf(right)),
      snapshots: snaps,
    }
  })
}

/**
 * 对比时详情栏自动收起（M22-6：三栏太挤），点 ⓘ 还能打开；退出对比恢复进对比之前的样子。对比里换两版不算退出（active 一直是 true）。
 */
let infoBeforeCompare: boolean | null = null
watch(cmp.active, (on) => {
  if (on) {
    infoBeforeCompare = infoOpen.value
    infoOpen.value = false
  } else if (infoBeforeCompare !== null) {
    infoOpen.value = infoBeforeCompare
    infoBeforeCompare = null
  }
})

function closeCompare() {
  const had = !!compare.value
  cmp.close()
  if (had) viewerStatus.value = null
}

function toggleCompare() {
  if (compare.value || compareLoading.value) closeCompare()
  else openCompare()
}

watch(currentId, () => closeCompare())

/**
 * 对比时某一侧的状态：当前版本那一侧（老样子是右侧；M22-2 起当前版在左边时是左侧）算作当前文件的原图状态；地址过期时重取版本
 * （30 秒内最多一次）。
 */
function onCompareStatus(side: CompareSideKey, s: ViewerStatus) {
  const c = compare.value
  if (!c || c.fileId !== currentId.value) return
  const cur = info.value?.snapshot_id
  const currentSide: CompareSideKey = rich && c.right.info?.snapshot_id !== cur && c.left.info?.snapshot_id === cur ? 'left' : 'right'
  if (side === currentSide) viewerStatus.value = { fileId: c.fileId, status: s }
  cmp.onSideStatus(s)
}

// ---------- 壳里提前切块（M2-3） ----------

const prepared = new Set<string>()
const lastPrepared = ref<string | null>(null)

watch(
  () => [currentId.value, phase.value, loadStep.value, nextTarget.value, nextTarget.value ? images.get(nextTarget.value) : undefined] as const,
  ([cur, ph, st, next, nextInfo]) => {
    if (!shellImages() || !cur || !next) return
    // 当前这张的分块描述取到了（开始画块，或已经画完）再给下一张切，不和当前这张抢切块名额。
    if (ph !== 'ready' && !(ph === 'loading' && st === 'render')) return
    if (!nextInfo) return
    if (!nextInfo.original_url || prepared.has(nextInfo.snapshot_id)) return
    if (prepared.size > 1000) prepared.clear()
    prepared.add(nextInfo.snapshot_id)
    prepareTiles({ file_id: next, snapshot_id: nextInfo.snapshot_id })
      .then(() => {
        lastPrepared.value = next
      })
      .catch(() => {
        // 不在来源记录里（换了用户、信息过期）之类：只是提前切块，看到它时照常切。
        prepared.delete(nextInfo.snapshot_id)
      })
  },
)

// ---------- 通过、驳回、撤回通过、批量通过 ----------

const rejectError = ref<string | null>(null)
const actionsRef = ref<InstanceType<typeof ReviewActions> | null>(null)

watch(currentId, () => {
  rejectError.value = null
})

/**
 * 对比时右边显示的不是当前版本（在快照时间线上挑了两个旧版本，或对比期间重扫出了新版本）：这时不能审，审的必须是
 * 看到的那一版（审查第 1 轮）。M22-2 的对比：当前版不在两边之一时不能审。
 */
const compareHidesCurrent = computed(() => {
  const s = compareSids.value
  if (!s) return false
  const cur = info.value?.snapshot_id
  return rich ? s[0] !== cur && s[1] !== cur : s[1] !== cur
})
/** M22-2：在滑动、洋葱皮、差异里（当前版没有完整显示）。 */
const compareNotSide = computed(() => rich && !!compare.value && compareMode.value !== 'side')
/** 对比的同位切换正在显示左边（旧版本）：当前版本没在看，不能审（验收第 1 轮）。 */
const compareShowsOld = computed(() => !!compare.value && compareMode.value === 'toggle' && compareShowing.value === 'left')

/**
 * 当前这一版看到了什么（验收第 1 轮，用户决定；design §4.4"审核台"）：
 * - original：原图画出来了；
 * - cover：原图太大或看不了（too_large、unsupported），封面显示出来了：可以审，画面上醒目标出"只看了封面"；
 * - cover-confirm：原图加载失败（网络、502、503、tiles_failed、地址取不到……），封面显示出来了：可以审，但先确认；
 * - none：原图和封面都没显示出来：不能审；
 * - loading：原图还在加载（或者状态还没到）：不能审。
 */
type Seen = 'loading' | 'original' | 'cover' | 'cover-confirm' | 'none'
const seen = computed<Seen>(() => {
  const vs = viewerStatus.value
  if (!vs || vs.fileId !== currentId.value) return 'loading'
  const s = vs.status
  const coverShown = s.cover === 'loaded'
  switch (s.phase) {
    case 'ready':
      return 'original'
    case 'too_large':
    case 'unsupported':
      return coverShown ? 'cover' : 'none'
    case 'failed':
      return coverShown ? 'cover-confirm' : 'none'
    default:
      return 'loading'
  }
})

/** 能不能通过、驳回当前文件（见文件开头"同一张图的请求在途时不接受新的操作"和上面的 seen）。 */
const canAct = computed(() => {
  const it = current.value
  if (!it || !isPending(it) || busyIds.has(it.file_id)) return false
  if (!info.value?.snapshot_id || compareHidesCurrent.value || compareShowsOld.value) return false
  return seen.value === 'original' || seen.value === 'cover' || seen.value === 'cover-confirm'
})

/** 图上方小条里的一句：现在为什么不能审。warn：要人留意的（橙色），其余是灰字。 */
const actionHint = computed<{ text: string; warn?: boolean } | null>(() => {
  const it = current.value
  if (!it || !isPending(it)) return null
  if (busyIds.has(it.file_id)) return { text: '正在提交…' }
  if (!info.value) return null
  if (compareHidesCurrent.value) return { text: rich ? '当前版不在对比里：把一边选成当前版，或退出对比再审' : '右边不是当前版本，退出对比再审', warn: true }
  if (compareShowsOld.value) return { text: '正在看上一轮，切回当前版本再审', warn: true }
  if (seen.value === 'loading') return { text: '原图加载中' }
  if (seen.value === 'none') return { text: '没看到这一版，不能审', warn: true }
  return null
})

// 只看了封面（原图没显示出来）时，审之前先确认；同一个文件的同一版确认过一次就不再问。
const coverConfirm = reactive({ open: false, action: 'approve' as 'approve' | 'reject', key: '' })
let coverConfirmedKey = ''
const currentKey = () => `${currentId.value ?? ''}|${info.value?.snapshot_id ?? ''}`

function needCoverConfirm(): boolean {
  return seen.value === 'cover-confirm' && coverConfirmedKey !== currentKey()
}

/** A、"通过"按钮。 */
function requestApprove() {
  if (!canAct.value) return
  // M22-2：滑动、洋葱皮、差异里当前版没有完整显示，先切回并排，再按一次才通过。
  if (compareNotSide.value) {
    compareMode.value = 'side'
    toast.info('当前版完整显示时才能通过，再按一次 A', { id: 'compare-approve', position: 'bottom-center' }) // 放在下面、一行：顶上中间是对比的几种看法，两行时会压住"驳回""通过"（M22-4）
    return
  }
  if (needCoverConfirm()) {
    Object.assign(coverConfirm, { open: true, action: 'approve', key: currentKey() })
    return
  }
  void approve()
}

/** R、"驳回"按钮。 */
function requestReject() {
  if (!canAct.value) return
  if (needCoverConfirm()) {
    Object.assign(coverConfirm, { open: true, action: 'reject', key: currentKey() })
    return
  }
  openRejectPanel()
}

function onCoverConfirmed() {
  const { action, key } = coverConfirm
  coverConfirm.open = false
  // 确认框开着的时候换了文件或版本：不做。
  if (key !== currentKey()) return
  coverConfirmedKey = key
  if (action === 'approve') void approve()
  else openRejectPanel()
}

watch(currentKey, () => {
  if (coverConfirm.open) coverConfirm.open = false
})

// 对比期间当前版本变了（重扫出了新版本）：退出对比，看新版本。
watch(
  () => info.value?.snapshot_id ?? null,
  (sid, before) => {
    const c = compare.value
    if (!c || !sid || !before || sid === before) return
    if (c.fileId === currentId.value) {
      closeCompare()
      toast.info('这个文件刚有了新版本，已退出对比，请看新版本')
    }
  },
)

/** 审核错误：not_assignee、invalid_state、conflict 提示后刷新这个文件和整个列表。 */
async function onReviewError(e: unknown, it: MyReviewItem) {
  const name = `「${it.file_name}」`
  if (isApiError(e, 'not_assignee')) toast.error(`${name}已经不是分给你的了（可能刚被改派给别人），列表已刷新`, { id: `review-err-${it.file_id}` })
  else if (isApiError(e, 'invalid_state')) toast.error(`${name}的审核状态刚刚变了（可能已被审过、撤回或删除），列表已刷新`, { id: `review-err-${it.file_id}` })
  else if (isApiError(e, 'conflict')) {
    toast.error(`${name}刚有了新版本（重扫或修图），请看过新版本再审`, { id: `review-err-${it.file_id}` })
    images.invalidate([it.file_id])
  } else if (isApiError(e, 'invalid_input')) {
    rejectError.value = e.message
    toast.error(e.message)
    return
  } else {
    toastOpError(e, errorMessage(e))
    return
  }
  await list.refreshFiles([it.file_id])
  await list.reload()
  if (currentId.value === it.file_id) void loadDetail(it.file_id, true)
}

async function approve() {
  const it = current.value
  const sid = info.value?.snapshot_id
  if (!it || !sid || !canAct.value || needCoverConfirm() || compareNotSide.value) return
  const fid = it.file_id
  busyIds.add(fid)
  try {
    const res = await submitReview(fid, { result: 'approved', snapshot_id: sid }, HANDLE_ALL)
    list.applyReviewed(res)
    busyIds.delete(fid)
    await jumpAfterReview(fid)
  } catch (e) {
    await onReviewError(e, it)
  } finally {
    busyIds.delete(fid)
  }
}

async function reject(payload: { reasons: string[]; comment: string | null }) {
  const it = current.value
  const sid = info.value?.snapshot_id
  if (!it || !sid || !canAct.value || needCoverConfirm()) return
  const fid = it.file_id
  busyIds.add(fid)
  rejectError.value = null
  try {
    const res = await submitReview(
      fid,
      { result: 'rejected', reject_reasons: payload.reasons, comment: payload.comment, snapshot_id: sid },
      HANDLE_ALL,
    )
    list.applyReviewed(res)
    busyIds.delete(fid)
    // 提交成功：清空勾选和说明（这一行已经不是待审，面板也会因此清空；这里再明确清一次）。
    if (currentId.value === fid) actionsRef.value?.reset()
    await jumpAfterReview(fid)
  } catch (e) {
    await onReviewError(e, it)
  } finally {
    busyIds.delete(fid)
  }
}

function openRejectPanel() {
  if (!canAct.value) return
  if (settingsError.value && project.currentId) void loadSettings(project.currentId)
  actionsRef.value?.openPanel()
}

// 撤回通过（Q8）：只对我通过的、现在仍是这一行结论的（is_current）。
const confirmReopen = reactive({ open: false, loading: false, item: null as MyReviewItem | null })

function askReopen() {
  const it = current.value
  if (!it || it.result !== 'approved' || !it.is_current) return
  confirmReopen.item = it
  confirmReopen.open = true
}

async function doReopen() {
  const it = confirmReopen.item
  if (!it || confirmReopen.loading) return
  confirmReopen.loading = true
  busyIds.add(it.file_id)
  try {
    const res = await reopenFile(it.file_id, HANDLE_ALL)
    confirmReopen.open = false
    if (res.reviewer_id === session.me?.id) toast.success(`已撤回「${it.file_name}」的通过，回到你的待审`)
    else toast.success(`已撤回「${it.file_name}」的通过`)
  } catch (e) {
    toastOpError(
      e,
      isApiError(e, 'invalid_state')
        ? '这个文件已经不是"通过"了（可能刚被撤回），已刷新'
        : isApiError(e, 'not_assignee')
          ? '只能撤回自己通过的'
          : errorMessage(e),
    )
    if (isApiError(e) && e.status >= 400 && e.status < 500) confirmReopen.open = false
  } finally {
    confirmReopen.loading = false
    busyIds.delete(it.file_id)
    await list.refreshFiles([it.file_id])
    if (currentId.value === it.file_id) void loadDetail(it.file_id, true)
  }
}

// 批量通过（Q9）：批量视图里选中的待审，最多 500 个，一个事务。
const selectedItems = computed(() => pendingItems.value.filter((i) => selection.isSelected(i.file_id)))
const batchEligible = computed(() => selectedItems.value.filter((i) => !busyIds.has(i.file_id)))
const allSelected = computed(() => pendingItems.value.length > 0 && selection.count.value >= Math.min(pendingItems.value.length, MAX_APPROVE_FILE_IDS))

function openBatch() {
  closeCompare()
  selection.clear()
  mode.value = 'batch'
}

function closeBatch() {
  selection.clear()
  mode.value = 'view'
}

/** "全选"：已加载的待审都选上（一次最多通过 500 个，多了只选前 500 个）；已经全选时是取消。 */
function toggleSelectAll() {
  if (allSelected.value) {
    selection.clear()
    return
  }
  const ids = pendingItems.value.map((i) => i.file_id)
  if (ids.length > MAX_APPROVE_FILE_IDS) {
    selection.set(ids.slice(0, MAX_APPROVE_FILE_IDS))
    toast.info(`一次最多通过 ${MAX_APPROVE_FILE_IDS} 页，已选前 ${MAX_APPROVE_FILE_IDS} 页`, { id: 'batch-max' })
  } else selection.set(ids)
}
const confirmBatch = reactive({ open: false, loading: false, ids: [] as string[], skipped: 0 })

function askBatch() {
  const ids = batchEligible.value.map((i) => i.file_id)
  if (!ids.length) return
  if (ids.length > MAX_APPROVE_FILE_IDS) {
    toast.error(`一次最多通过 ${MAX_APPROVE_FILE_IDS} 页，现在选了 ${ids.length} 页`)
    return
  }
  confirmBatch.ids = ids
  confirmBatch.skipped = selectedItems.value.length - ids.length
  confirmBatch.open = true
}

const BATCH_REASONS: Record<string, string> = {
  not_found: '已不存在（可能刚被删除或移走）',
  invalid_state: '已经不是待审了（可能刚被审过、改派或撤回）',
  not_assignee: '已经不是分给你的了（可能刚被改派）',
}

async function doBatch() {
  const pid = project.currentId
  const ids = confirmBatch.ids
  if (!pid || !ids.length || confirmBatch.loading) return
  confirmBatch.loading = true
  for (const id of ids) busyIds.add(id)
  try {
    const res = await approveMany(pid, ids, await seenSnapshots(ids), HANDLE_ALL)
    for (const r of res.items) list.applyReviewed(r)
    confirmBatch.open = false
    selection.clear()
    toast.success(`已批量通过 ${res.approved} 个文件`)
    for (const id of ids) busyIds.delete(id)
    const cur = currentId.value
    if (cur && ids.includes(cur)) await jumpAfterReview(cur)
    // 这个范围里的待审都通过了：回去看图。
    if (!pendingItems.value.length && !list.hasMore.value) closeBatch()
  } catch (e) {
    if (isApiError(e, 'conflict')) {
      // M12-1：有页的当前版本不是看到的那一版（刚被修图、恢复或重扫）。
      const bad = (e.details as { ids?: string[] } | undefined)?.ids ?? []
      toast.error(`有 ${bad.length || '几'} 页刚有了新版本，请看过再通过（整批没有通过，列表已刷新）`)
      confirmBatch.open = false
      images.invalidate(bad.length ? bad : ids)
      for (const id of ids) busyIds.delete(id)
      await list.reload()
    } else if (isApiError(e) && BATCH_REASONS[e.code]) {
      const bad = (e.details as { ids?: string[] } | undefined)?.ids ?? []
      toast.error(`有 ${bad.length || '几'} 个文件${BATCH_REASONS[e.code]}，整批没有通过，列表已刷新`)
      confirmBatch.open = false
      await list.reload()
    } else {
      toastOpError(e, errorMessage(e))
      if (isApiError(e) && e.status >= 400 && e.status < 500) confirmBatch.open = false
    }
  } finally {
    confirmBatch.loading = false
    for (const id of ids) busyIds.delete(id)
  }
}

/**
 * 每页看到的版本（批量通过的 snapshot_ids）：图片信息里的当前版本（缩略图的封面、查看器用的就是它）；没取过的（没滚到过）
 * 现在取一次。有页已经取不到（刚被删除）时不带 snapshot_ids（server 要求一一对应），让 server 照旧报 404。
 */
async function seenSnapshots(ids: string[]): Promise<Record<string, string> | undefined> {
  const out: Record<string, string> = {}
  const missing: string[] = []
  for (const id of ids) {
    const sid = images.get(id)?.snapshot_id
    if (sid) out[id] = sid
    else missing.push(id)
  }
  if (missing.length) {
    const res = await batchFiles(missing, HANDLE_ALL)
    for (const it of res.items) out[it.file_id] = it.snapshot_id
  }
  return ids.every((id) => out[id]) ? out : undefined
}

// ---------- 修图（requirements 5.12"入口"） ----------

/** 正在编辑器里修的那一页（null：没进编辑器）。 */
const editTarget = ref<EditTarget | null>(null)

/** 工具栏"修图"、键 E：修当前这一页（完成、取消后回到这里）。 */
function openEdit() {
  const it = current.value
  if (!it || mode.value !== 'view') return
  if (!imageEditAvailable()) {
    toast.info(imageEditUnavailableText(), { id: 'edit-unavailable' })
    return
  }
  closeCompare()
  editTarget.value = { file_id: it.file_id, file_name: it.file_name, review_status: it.review_status, review_round: it.review_round }
}

/** 编辑器出了新版本：重取图片信息（查看器换成新版本）、版本和审核记录，缩略图那一排刷新这一页。 */
function onEdited(e: { fileId: string }) {
  images.invalidate([e.fileId])
  void list.refreshFiles([e.fileId])
  if (currentId.value === e.fileId) void loadDetail(e.fileId, true)
}

// ---------- 下载原图 ----------

/** 打开原图地址：不给 side 是当前版本（batch）；给了是对比里的某一侧。 */
async function downloadOriginal(side?: CompareSideKey) {
  const fid = currentId.value
  if (!fid) return
  await openOriginal(side ? await cmp.sideOriginal(side) : await currentOriginalUrl(fid))
}

// ---------- 键盘（Q3，键位和规则见 useReviewKeys.ts） ----------

const viewing = () => mode.value === 'view'
useReviewKeys({
  enabled: () => !!project.current && !editTarget.value,
  panel: () => actionsRef.value,
  viewer: () => (viewing() ? target() : null),
  step: (delta) => {
    if (viewing()) void step(delta)
  },
  approve: () => {
    if (viewing()) requestApprove()
  },
  openReject: () => {
    if (viewing()) requestReject()
  },
  edit: () => openEdit(),
  toggleCompare: () => {
    if (viewing()) toggleCompare()
  },
  // 并排时第一次按 V：切到同位切换，直接显示左边（上一轮）；之后在两边之间切换（验收第 1 轮）。
  toggleSide: () => {
    if (!compare.value) return
    // M22-2：洋葱皮里两版之间切换（别的看法先换成洋葱皮、显示左边那版）。
    if (rich) {
      richRef.value?.pressV()
      return
    }
    if (compareMode.value === 'side') {
      compareMode.value = 'toggle'
      compareShowing.value = 'left'
    } else compareRef.value?.toggleSide()
  },
  escape: () => {
    if (!viewing()) return () => (selection.count.value ? selection.clear() : closeBatch())
    if (compare.value || compareLoading.value) return () => closeCompare()
    return null
  },
})

// ---------- 实时事件 ----------

const pendingFiles = new Set<string>()
const pendingFolderOnly = new Set<string>()
let pendingFolders = false
let pendingFull = false
/** M3-7：收到 `catalog.changed`（档号、题名、页序可能变了），详情栏的归类信息要重新取。 */
let pendingCatalog = false
/** M3-7：详情栏"归类信息"的刷新令牌。 */
const catalogRefresh = ref(0)
const batch = useEventBatch(applyEvents)

function onEvent(e: ProjectEvent) {
  if (e.type === 'resync') pendingFull = true
  else if (e.type === 'files.changed') {
    if (e.file_ids?.length) e.file_ids.forEach((id) => pendingFiles.add(id))
    else e.folder_ids?.forEach((id) => pendingFolderOnly.add(id))
  } else if (e.type === 'folders.changed') pendingFolders = true
  else if (e.type === 'catalog.changed') pendingCatalog = true
  else return
  batch.schedule()
}

async function applyEvents() {
  if (!alive) return
  const full = pendingFull || pendingFolders
  const fileIds = [...pendingFiles]
  const folderOnly = [...pendingFolderOnly]
  pendingFull = false
  pendingFolders = false
  pendingFiles.clear()
  pendingFolderOnly.clear()
  const cur = currentId.value
  // 归类信息（详情栏）：catalog.changed 不带文件，任何一条都重新取当前这张的（一次 1 ms 左右）；当前这张的 files.changed
  // （挂接、移出）在下面和版本、审核记录一起刷新。
  if (pendingCatalog || full) catalogRefresh.value++
  pendingCatalog = false

  if (full) {
    images.invalidate()
    await list.reload()
    if (cur && currentId.value === cur) void loadDetail(cur, true)
    return
  }

  if (fileIds.length) images.invalidate(fileIds)
  const inList = fileIds.filter((id) => list.indexOf.value.has(id))
  if (inList.length > REFRESH_FILES_MAX) {
    await list.reload()
  } else if (inList.length) {
    const before = new Map(inList.map((id) => [id, list.get(id)!]))
    const need = await list.refreshFiles(inList)
    const gone = [...before.values()].filter((it) => it.status === 'open' && !list.indexOf.value.has(it.file_id))
    if (gone.length === 1) toast.info(`「${gone[0]!.file_name}」已不再分给你（改派给别人或被删除），已从待办里移除`)
    else if (gone.length > 1) toast.info(`${gone.length} 页待审已不再分给你（改派给别人或被删除），已从待办里移除`)
    if (need) await list.reload()
  }
  // 不在列表里的文件、只带文件夹的事件：可能有新分给我的，或者被筛掉的那几种变了。
  const myFolders = new Set(items.value.map((i) => i.folder_id))
  if (folderOnly.some((id) => myFolders.has(id))) {
    // 超过 500 个文件的事件没有 file_ids：按文件夹整体重拉。
    if (cur) images.invalidate(items.value.filter((i) => folderOnly.includes(i.folder_id)).map((i) => i.file_id))
    await list.reload()
  } else if (fileIds.length > inList.length || folderOnly.length) {
    list.checkCounts()
  }
  const curItem = cur ? list.get(cur) : null
  if (cur && currentId.value === cur && (fileIds.includes(cur) || (curItem && folderOnly.includes(curItem.folder_id)))) {
    void loadDetail(cur, true)
    catalogRefresh.value++
  }
}

const stream = useProjectStream(() => project.currentId, {
  onEvent,
  onOpen: (first) => {
    if (!first) {
      pendingFull = true
      batch.schedule()
    } else if (list.state.value === 'ready') {
      // 第一次连上时列表已经取好：加载和连接建立之间可能漏了事件，核对一次计数。
      list.checkCounts()
    }
  },
})

// 范围变了（项目、文件夹）：从第一页重新取。放在最后：immediate 的第一次调用要用到上面的变量。
watch(
  () => [project.currentId, folderScope.value] as const,
  async ([pid]) => {
    if (pid !== lastProjectId) {
      const switched = lastProjectId !== null
      lastProjectId = pid
      if (pid) void loadSettings(pid)
      if (switched) {
        currentId.value = null
        closeCompare()
        closeBatch()
        allFolders.value = null
        if (folderScope.value) {
          // 用户在切换器里换了项目：范围（文件夹）属于原来的项目，回到整个项目（地址变了会再进来一次）。
          // 换地址期间这个 watch 再进来时跳过（见下面），换完在这里取新项目的列表。
          switchingProject.value = true
          try {
            await router.replace({ query: {} })
          } finally {
            switchingProject.value = false
          }
          pickFresh = true
          await list.reset()
          return
        }
      }
    }
    if (switchingProject.value) return
    pickFresh = true
    await list.reset()
  },
  { immediate: true },
)

// 其他项目的待审数不随本项目的事件变：窗口重新拿到焦点时核对一次。
useEventListener(window, 'focus', () => {
  if (project.currentId) list.checkCounts()
})

onMounted(() => {
  void project.ensureLoaded()
})

onBeforeUnmount(() => {
  alive = false
  images.clearVisible(CURRENT_OWNER)
  list.dispose()
  if (detailTimer) clearTimeout(detailTimer)
  detailSeq++
})

// ---------- 显示 ----------

const otherProjectRows = computed(() =>
  list.otherProjects.value.map((p) => {
    const pr = project.projects.find((x) => x.id === p.project_id)
    return { ...p, code: pr?.project_code ?? '', name: pr?.project_name ?? '（未知项目）' }
  }),
)

// 文件夹下拉：没缩范围时就是这次列表带回来的（有我的页的文件夹）；缩到一个文件夹之后列表只带这个子树的，打开下拉时另取
// 一次整个项目的（只要 1 行）。
const allFolders = ref<{ folders: MyReviewFolder[]; open: number } | null>(null)
let allFoldersSeq = 0
async function onScopeMenu(open: boolean) {
  const pid = project.currentId
  if (!open || !pid || !folderScope.value) return
  const my = ++allFoldersSeq
  try {
    const res = await listMyReviews({ project_id: pid, limit: 1 }, HANDLE_ALL)
    if (my === allFoldersSeq && project.currentId === pid) allFolders.value = { folders: res.folders, open: res.counts.open }
  } catch {
    // 取不到就只列当前范围里的。
  }
}
const scopeFolders = computed(() => (folderScope.value && allFolders.value ? allFolders.value.folders : list.folders.value))
/** "全部"后面的数：整个项目里我的待审。 */
const projectOpen = computed(() => (folderScope.value ? (allFolders.value?.open ?? null) : (list.counts.value?.open ?? null)))
/** 文件夹的上一级路径（重名的文件夹靠它分清；最前面的项目根不写）。 */
function parentPath(f: MyReviewFolder): string {
  return f.folder_path.split('/').slice(1, -1).join(' / ')
}

/** 进度：当前范围里分给我的，审了多少。 */
const progress = computed(() => {
  const c = list.counts.value
  return c ? { done: c.all - c.open, all: c.all } : null
})
const currentLowDpi = computed(() => {
  const dpi = info.value?.dpi ?? current.value?.dpi
  return dpi != null && dpi < list.lowDpiThreshold.value ? dpi : null
})
/** 这一行驳回时选的原因（已驳回的页在按钮的位置显示）。 */
const rejectedReasons = computed(() => {
  const it = current.value
  if (!it || it.result !== 'rejected' || !detailForCurrent.value || !detail.reviews) return null
  return detail.reviews.reviews.find((r) => r.assignment_id === it.assignment_id)?.reject_reasons ?? null
})
const zoomText = computed(() => {
  if (!view.value || view.value.zoom == null || view.value.fitted) return '适合'
  return `${Math.round(view.value.zoom * 100)}%`
})
const showPrevReject = computed(() => !!prevReject.value && (current.value?.review_round ?? 1) > 1)

// ---------- 修过的页：比上一版做了什么（M22-2） ----------

/** 当前这一页是修过的（edited），客户端有版本对比。 */
const showEdited = computed(() => rich && !!currentId.value && isEdited(info.value))
const editedSteps = ref<{ key: string; text: string } | null>(null)
let editedTimer: ReturnType<typeof setTimeout> | null = null
watch(
  () => [currentId.value, info.value?.snapshot_id ?? null, showEdited.value] as const,
  ([fid, sid, on]) => {
    if (editedTimer) clearTimeout(editedTimer)
    editedTimer = null
    if (!on || !fid || !sid) return
    const key = `${fid}|${sid}`
    if (editedSteps.value?.key === key) return
    // 停一下再问（快速翻页时中间那几张不问）。
    editedTimer = setTimeout(() => {
      editedTimer = null
      cachedHistory(fid, sid).then(
        (h) => {
          const v = h.versions.find((x) => x.snapshot_id === sid)
          if (v) editedSteps.value = { key, text: stepsSummary(v) }
        },
        () => {
          // 取不到就只写"修过"。
        },
      )
    }, DETAIL_SETTLE_MS)
  },
  { immediate: true },
)
/** "比上一版：<几步>"（还没取到、取不到时为 null）。 */
const editedText = computed(() => {
  const e = editedSteps.value
  return e && e.key === `${currentId.value}|${info.value?.snapshot_id}` ? e.text : null
})
const coverOnly = computed(() => seen.value === 'cover' || seen.value === 'cover-confirm')
const reloadFailed = computed(() => list.state.value === 'ready' && !!list.error.value)
/** 图上方的小条有没有东西可放。 */
const hintVisible = computed(
  () =>
    !!currentId.value &&
    !missing.value &&
    ((!!compare.value && !rich) ||
      compareLoading.value ||
      (showEdited.value && !compare.value) ||
      showPrevReject.value ||
      currentLowDpi.value != null ||
      coverOnly.value ||
      !!actionHint.value ||
      !!view.value?.rotation ||
      reloadFailed.value),
)
</script>

<template>
  <div
    class="flex min-h-0 flex-1 flex-col"
    data-testid="review-page"
    :data-list="list.state.value"
    :data-stream="stream.state.value"
    :data-current="currentId ?? undefined"
    :data-phase="phase ?? undefined"
    :data-seen="seen"
    :data-busy="busyIds.size ? 'true' : undefined"
    :data-compare="compare ? 'on' : 'off'"
    :data-mode="mode"
    :data-prepared="lastPrepared ?? undefined"
  >
    <!-- 工具栏：看图 -->
    <PageHeader v-if="mode === 'view'" title="审核">
      <template v-if="project.current" #meta>
        <DropdownMenu @update:open="onScopeMenu">
          <DropdownMenuTrigger as-child>
            <button
              type="button"
              class="inline-flex h-7 max-w-64 shrink-0 items-center gap-1 rounded-[7px] bg-fill px-2.5 text-sm font-medium hover:bg-fill-strong"
              data-testid="review-scope"
              :data-folder-id="folderScope ?? undefined"
            >
              <span class="truncate">{{ scopeName ?? '全部' }}</span>
              <ChevronDownIcon class="size-3.5 shrink-0 text-muted-foreground" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" class="max-h-[70vh] w-72">
            <DropdownMenuItem data-testid="review-scope-all" :data-on="folderScope ? undefined : 'true'" @select="scopeTo(null)">
              <span class="min-w-0 flex-1 truncate" :class="folderScope ? '' : 'font-medium'">全部</span>
              <span class="shrink-0 text-xs text-muted-foreground tabular-nums">{{ projectOpen?.toLocaleString() ?? '' }}</span>
            </DropdownMenuItem>
            <DropdownMenuItem
              v-for="f in scopeFolders"
              :key="f.folder_id"
              :title="`/${f.folder_path}`"
              data-testid="review-scope-folder"
              :data-folder-id="f.folder_id"
              :data-open="f.counts.open"
              :data-all="f.counts.all"
              :data-on="f.folder_id === folderScope ? 'true' : undefined"
              @select="scopeTo(f.folder_id)"
            >
              <span class="min-w-0 flex-1 truncate">
                <span :class="f.folder_id === folderScope ? 'font-medium' : ''">{{ f.folder_name }}</span>
                <span v-if="parentPath(f)" class="ml-1.5 text-xs text-faint">{{ parentPath(f) }}</span>
              </span>
              <span class="shrink-0 text-xs tabular-nums" :class="f.counts.open ? 'text-muted-foreground' : 'text-faint'">{{ f.counts.open.toLocaleString() }}</span>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem data-testid="review-refresh" @select="list.reload()">刷新</DropdownMenuItem>
            <template v-if="list.otherOpen.value > 0">
              <DropdownMenuSeparator />
              <DropdownMenuLabel class="font-normal text-muted-foreground" data-testid="other-projects" :data-count="list.otherOpen.value">
                其他项目还有 {{ list.otherOpen.value.toLocaleString() }} 个待审
              </DropdownMenuLabel>
              <DropdownMenuItem v-for="p in otherProjectRows" :key="p.project_id" data-testid="other-project" @select="project.select(p.project_id)">
                <span class="min-w-0 flex-1 truncate">
                  {{ p.name }}<span class="ml-1.5 text-xs text-faint">{{ p.code }}<template v-if="p.status === 'archived'"> · 已归档</template></span>
                </span>
                <span class="shrink-0 text-xs text-muted-foreground tabular-nums">{{ p.open.toLocaleString() }}</span>
              </DropdownMenuItem>
            </template>
          </DropdownMenuContent>
        </DropdownMenu>
        <span
          v-if="progress"
          class="shrink-0 text-xs text-muted-foreground tabular-nums"
          data-testid="review-progress"
          :data-all="list.counts.value?.all"
          :data-open="list.counts.value?.open"
          :data-approved="list.counts.value?.approved"
          :data-rejected="list.counts.value?.rejected"
          :data-low-dpi="list.counts.value?.low_dpi"
        >
          已审 {{ progress.done.toLocaleString() }} / {{ progress.all.toLocaleString() }}
        </span>
      </template>
      <template v-if="project.current" #actions>
        <Button variant="ghost" size="icon" :disabled="!currentId" aria-label="缩小" data-testid="viewer-zoom-out" @mousedown.prevent @click="target()?.zoomOut()">
          <MinusIcon />
        </Button>
        <button
          type="button"
          class="h-7 w-11 shrink-0 rounded-[7px] text-center text-xs text-muted-foreground tabular-nums hover:bg-fill disabled:opacity-40"
          :disabled="!currentId"
          title="适合窗口 / 100%"
          data-testid="viewer-zoom"
          @mousedown.prevent
          @click="target()?.toggleFit()"
        >
          {{ zoomText }}
        </button>
        <Button variant="ghost" size="icon" :disabled="!currentId" aria-label="放大" data-testid="viewer-zoom-in" @mousedown.prevent @click="target()?.zoomIn()">
          <PlusIcon />
        </Button>
        <Button variant="ghost" size="icon" :disabled="!currentId" aria-label="向左转" title="向左转（只转视图）" data-testid="viewer-rotate-left" @mousedown.prevent @click="target()?.rotateLeft()">
          <RotateCcwIcon />
        </Button>
        <Button variant="ghost" size="icon" :disabled="!currentId" aria-label="向右转" title="向右转（只转视图）" data-testid="viewer-rotate-right" @mousedown.prevent @click="target()?.rotateRight()">
          <RotateCwIcon />
        </Button>
        <Button variant="outline" :disabled="!current" data-testid="review-edit" @mousedown.prevent @click="openEdit()">修图</Button>
        <Button variant="ghost" size="icon" :disabled="!pendingItems.length" aria-label="批量" title="批量" data-testid="review-batch-open" @mousedown.prevent @click="openBatch()">
          <LayoutGridIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          aria-label="详情"
          title="详情"
          :class="infoOpen ? 'bg-fill-strong text-primary' : ''"
          :aria-pressed="infoOpen"
          data-testid="review-info-toggle"
          @mousedown.prevent
          @click="infoOpen = !infoOpen"
        >
          <InfoIcon />
        </Button>
        <StreamStatus :state="stream.state.value" />
      </template>
    </PageHeader>

    <!-- 工具栏：批量 -->
    <header
      v-else
      class="flex h-[52px] shrink-0 items-center gap-2.5 border-b px-4"
      data-testid="batch-bar"
      :data-selected="selection.count.value"
      :data-eligible="batchEligible.length"
    >
      <Button variant="ghost" class="-ml-2 px-2" data-testid="batch-back" @mousedown.prevent @click="closeBatch()"><ChevronLeftIcon />审核</Button>
      <span class="text-xs text-muted-foreground tabular-nums">
        待审 {{ (list.counts.value?.open ?? pendingItems.length).toLocaleString() }} 页 · 选中 {{ selection.count.value.toLocaleString() }} 页
      </span>
      <div class="flex-1" />
      <Button variant="ghost" :disabled="!pendingItems.length" data-testid="batch-select-all" @mousedown.prevent @click="toggleSelectAll()">
        {{ allSelected ? '取消全选' : '全选' }}
      </Button>
      <Button :disabled="batchEligible.length === 0" data-testid="batch-approve" @mousedown.prevent @click="askBatch()">通过选中的</Button>
    </header>

    <!-- 项目还在加载 / 没有能进的项目 -->
    <div v-if="!project.current" class="flex flex-1 items-center justify-center p-6 text-sm text-muted-foreground">
      <span v-if="project.state === 'loading' || project.state === 'idle'" class="flex items-center gap-2">
        <LoaderCircleIcon class="size-4 animate-spin" />正在加载项目…
      </span>
      <div v-else class="max-w-sm text-center">
        <div class="text-base font-medium text-foreground">没有可进入的项目</div>
        <p class="mt-1">请联系管理员在「系统管理 › 项目」里给你授权，或在侧栏底部选择一个项目。</p>
      </div>
    </div>

    <!-- 批量：当前范围里的待审 -->
    <template v-else-if="mode === 'batch'">
      <ReviewBatch
        v-if="pendingItems.length"
        :items="pendingItems"
        :selection="selection"
        :has-more="list.hasMore.value"
        :loading-more="list.loadingMore.value"
        @load-more="list.autoLoadMore()"
      />
      <div v-else class="flex flex-1 items-center justify-center text-sm text-muted-foreground" data-testid="batch-empty">没有待审的页</div>
    </template>

    <div v-else class="flex min-h-0 flex-1">
      <!-- 图、驳回 / 通过、一排缩略图 -->
      <section class="relative flex min-w-0 flex-1 flex-col bg-canvas" data-testid="review-center">
        <div v-if="list.state.value === 'loading' || list.state.value === 'idle'" class="flex flex-1 items-center justify-center gap-2 text-sm text-muted-foreground">
          <LoaderCircleIcon class="size-4 animate-spin" />正在加载…
        </div>
        <div v-else-if="list.state.value === 'error'" class="flex flex-1 flex-col items-center justify-center gap-3 px-4 text-center text-sm">
          <p class="text-destructive">{{ errorMessage(list.error.value) }}</p>
          <Button variant="outline" @click="list.reset()">重试</Button>
        </div>
        <div
          v-else-if="!items.length"
          class="flex flex-1 flex-col items-center justify-center gap-1 px-6 text-center text-sm text-muted-foreground"
          data-testid="review-empty"
        >
          <span>{{ folderScope ? '这个文件夹里没有分给你的页' : '没有分给你的页' }}</span>
          <span v-if="list.otherOpen.value" class="text-xs">其他项目还有 {{ list.otherOpen.value.toLocaleString() }} 个待审</span>
          <span v-if="reloadFailed" class="text-xs text-destructive" data-testid="review-reload-error">
            刷新失败：{{ errorMessage(list.error.value) }}
            <button type="button" class="ml-1 underline" @click="list.reload()">重试</button>
          </span>
        </div>
        <template v-else>
          <div class="relative flex min-h-0 flex-1">
            <div v-if="!currentId" class="flex-1" />
            <div v-else-if="missing" class="flex flex-1 items-center justify-center text-sm text-muted-foreground">
              文件已不存在（可能刚被删除或移走）
            </div>
            <VersionCompare
              v-else-if="compare && rich"
              ref="richRef"
              :cmp="cmp"
              back-label="审核"
              @close="closeCompare()"
              @pick="(l, r) => openCompare([l, r])"
              @status="onCompareStatus"
              @view="(v) => (view = v)"
              @download="(side) => downloadOriginal(side)"
            />
            <CompareViewer
              v-else-if="compare"
              ref="compareRef"
              v-model:mode="compareMode"
              v-model:showing="compareShowing"
              :file-id="compare.fileId"
              :left="compare.left"
              :right="compare.right"
              @status="onCompareStatus"
              @view="(v) => (view = v)"
              @download="(side) => downloadOriginal(side)"
            />
            <ImageViewer
              v-else
              ref="viewerRef"
              class="min-w-0 flex-1"
              :file-id="currentId"
              :info="info"
              @status="onViewerStatus"
              @view="(v) => (view = v)"
              @download="downloadOriginal()"
            />

            <!-- 图上方的小条：只放状态（对比时两侧上方是各自的版本角标，小条挪到下面） -->
            <div
              v-if="hintVisible"
              class="absolute left-1/2 z-20 flex max-w-[calc(100%-2rem)] -translate-x-1/2 items-center gap-2.5 rounded-full bg-background/85 px-3 py-[3px] text-xs whitespace-nowrap text-muted-foreground shadow-float backdrop-blur-xl"
              :class="compare ? (rich ? 'bottom-14' : 'bottom-3') : 'top-3'"
              data-testid="review-hint"
            >
              <!-- 对比中：并排 / 切换、退出（M22-2 的对比这些在它自己的上面一行） -->
              <template v-if="compare && !rich">
                <div class="ui-seg sm -ml-2" role="radiogroup" aria-label="对比方式">
                  <button type="button" role="radio" :aria-checked="compareMode === 'side'" data-testid="compare-mode-side" @mousedown.prevent @click="compareMode = 'side'">
                    并排
                  </button>
                  <button type="button" role="radio" :aria-checked="compareMode === 'toggle'" data-testid="compare-mode-toggle" @mousedown.prevent @click="compareMode = 'toggle'">
                    切换<kbd class="font-sans text-2xs opacity-55">V</kbd>
                  </button>
                </div>
                <button type="button" class="hint-btn -mr-2" data-testid="compare-close" @mousedown.prevent @click="closeCompare()">
                  退出对比<kbd class="font-sans text-2xs opacity-55">C</kbd>
                </button>
              </template>
              <!-- 修过的页（M22-2）：比上一版做了什么；第 2 轮起：上次因为什么被驳回（Q2）。点"对比"或按 C -->
              <template v-else-if="!compare && ((showPrevReject && prevReject) || showEdited)">
                <span v-if="showEdited" class="min-w-0 truncate" data-testid="review-edited">
                  <b class="font-medium text-foreground">修过</b>
                  <span v-if="editedText" data-testid="review-edited-steps"> 比上一版：{{ editedText }}</span>
                </span>
                <span v-if="showPrevReject && prevReject" class="min-w-0 truncate" data-testid="viewer-prev-reject">
                  上次驳回 <b class="font-medium text-foreground">{{ rejectReasonsText(prevReject.reject_reasons) }}</b>
                </span>
                <button type="button" class="hint-btn -mr-2" data-testid="review-compare" @mousedown.prevent @click="openCompare()">
                  <LoaderCircleIcon v-if="compareLoading" class="size-3 animate-spin" />对比
                </button>
              </template>
              <span v-else-if="compareLoading">正在取各个版本…</span>
              <span v-if="currentLowDpi != null && !compare" class="text-warn" data-testid="review-hint-low-dpi">DPI 不足（{{ currentLowDpi }}）</span>
              <!-- 原图没显示出来、只看了封面（验收第 1 轮） -->
              <span
                v-if="coverOnly"
                class="text-warn"
                :title="seen === 'cover' ? '原图太大或看不了' : undefined"
                data-testid="review-cover-only"
                :data-seen="seen"
              >
                只看了封面<template v-if="seen === 'cover-confirm'"> · 原图没加载出来</template>
              </span>
              <span v-if="actionHint" :class="actionHint.warn ? 'text-warn' : ''" data-testid="review-blocked">{{ actionHint.text }}</span>
              <span v-if="view?.rotation" data-testid="viewer-rotation">已旋转 {{ view.rotation }}°</span>
              <!-- 整体重拉失败（缩略图里还是原来的内容）：带"重试"（另外会自动再试一次） -->
              <span v-if="reloadFailed" class="text-destructive" :title="errorMessage(list.error.value)" data-testid="review-reload-error">
                刷新失败
                <button type="button" class="ml-0.5 underline" @mousedown.prevent @click="list.reload()">重试</button>
              </span>
            </div>
          </div>

          <!-- 图正下方：驳回 / 通过（位置不变）；左边是这一页的名字和第几张 -->
          <div class="relative shrink-0">
            <span
              v-if="current"
              class="absolute top-1/2 left-4 max-w-[calc(50%-11rem)] -translate-y-1/2 truncate text-xs text-muted-foreground"
              :title="`/${current.folder_path}/${current.file_name}`"
              data-testid="review-file-label"
            >
              {{ current.file_name }}<template v-if="currentIndex >= 0"> · {{ (currentIndex + 1).toLocaleString() }} / {{ items.length.toLocaleString() }}{{ list.hasMore.value ? '+' : '' }}</template>
            </span>
            <ReviewActions
              ref="actionsRef"
              :item="current"
              :reasons="settings?.reject_reasons ?? null"
              :reasons-error="settingsError"
              :comment-max="settings?.comment_max_chars ?? 500"
              :can-act="canAct"
              :busy="!!current && busyIds.has(current.file_id)"
              :server-error="rejectError"
              :reviewed-version="reviewedVersion"
              :rejected-reasons="rejectedReasons"
              @approve="requestApprove()"
              @open-request="requestReject()"
              @reject="reject"
              @reopen="askReopen()"
              @retry-reasons="project.currentId && loadSettings(project.currentId)"
            />
            <div v-if="!current" class="h-[52px]" />
          </div>

          <!-- 最下面：当前范围里分给我的页 -->
          <ReviewStrip
            :items="items"
            :current-id="currentId"
            :low-dpi-threshold="list.lowDpiThreshold.value"
            :has-more="list.hasMore.value"
            :loading-more="list.loadingMore.value"
            :load-more-error="list.loadMoreError.value ? errorMessage(list.loadMoreError.value) : null"
            :busy-ids="busyIds"
            @activate="goTo"
            @load-more="list.autoLoadMore()"
            @retry-more="list.loadMore()"
          />
        </template>
      </section>

      <!-- 详情：默认收起，ⓘ 从右边滑出 -->
      <div class="shrink-0 overflow-hidden transition-[width] duration-200 ease-out" :style="{ width: infoOpen ? '272px' : '0' }">
        <aside v-if="infoOpen" class="ui-inspector h-full" data-testid="review-right">
          <ReviewDetail
            :item="current"
            :info="info"
            :snapshots="detailForCurrent ? detail.snapshots : null"
            :reviews="detailForCurrent ? detail.reviews : null"
            :state="detailForCurrent ? detail.state : 'loading'"
            :error="detail.error"
            :prev-reject="prevReject"
            :low-dpi-threshold="list.lowDpiThreshold.value"
            :comparing="compareSids"
            :catalog-refresh="catalogRefresh"
            @compare="(l, r) => openCompare([l, r])"
            @download="downloadOriginal()"
            @retry="currentId && loadDetail(currentId)"
          />
        </aside>
      </div>
    </div>

    <!-- 修图：原地的编辑器 -->
    <ImageEditor v-if="editTarget" :files="[editTarget]" :file-id="editTarget.file_id" @close="editTarget = null" @saved="onEdited" />
    <ConfirmDialog
      v-model:open="confirmBatch.open"
      :title="`批量通过 ${confirmBatch.ids.length} 个文件？`"
      :description="`${
        confirmBatch.skipped ? `另有 ${confirmBatch.skipped} 个正在提交，不处理。` : ''
      }每一页按你看到的版本记为通过，各记一条通过日志；任何一页已经不能通过（被改派、审过、删除、有了新版本）时整批都不做。之后可以逐个撤回通过。`"
      :confirm-text="`通过 ${confirmBatch.ids.length} 个`"
      :loading="confirmBatch.loading"
      @confirm="doBatch"
    />
    <ConfirmDialog
      v-model:open="coverConfirm.open"
      title="原图没加载出来，只看了封面，确定要审吗？"
      :description="`封面只有长边 400 像素，看不清细节。可以先在原图的提示里点“重试”，或者下载原图看过再审。确定要${
        coverConfirm.action === 'approve' ? '通过' : '驳回'
      }「${current?.file_name ?? ''}」吗？`"
      :confirm-text="coverConfirm.action === 'approve' ? '只看封面，确定通过' : '只看封面，去选驳回原因'"
      @confirm="onCoverConfirmed"
    />
    <ConfirmDialog
      v-model:open="confirmReopen.open"
      :title="`撤回「${confirmReopen.item?.file_name ?? ''}」的通过？`"
      description="文件回到待审核，重新分给你（你已不能再审这个项目时改为待分配）。撤回会记进文件的操作日志。"
      confirm-text="撤回通过"
      destructive
      :loading="confirmReopen.loading"
      @confirm="doReopen"
    />
  </div>
</template>

<style scoped>
.hint-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 9px;
  border-radius: 11px;
  background: var(--fill);
  color: var(--foreground);
  font-weight: 500;
}
.hint-btn:hover {
  background: var(--fill-strong);
}
</style>
