<script setup lang="ts">
// 扫描上传页 /scan（M1-13；布局 M17-5b，requirements 5.13）。工具栏中间"上传 / 待重扫 n"切换（地址栏 `?tab=rescan`）。
//
// 上传（在壳里）：
// - 队列因 401 暂停：提示重新登录（登录成功后壳自动继续，M1-9）；因 426 暂停：显示升级提示。工具栏下的一条。
// - 顶上一条热文件夹（HotFolderCard）："监控这个文件夹 → 存到 · 监控中 · 暂停 / 开始"，下面一行灰字（原件位置、
//   扫描参数建议、监控方式）。点"监控这个文件夹"选监控目录（系统对话框），点"存到"选目标文件夹（FolderPicker，可以新建）。
// - 一行计数：等待写入完成、排队、上传中、已入库、内容重复已跳过、失败；点一项只看这种状态的文件，再点一次取消。
// - 文件列表（QueueList）：大小、进度、状态、低 DPI 提示、无封面标记，失败项可以重试；有失败的时计数那一行右边"全部重试"。
// 数据来自壳的上传队列命令和事件（useUploadQueue）。不做：同时运行多个热文件夹。
// 在浏览器里（只是开发工具）：只提示"请在客户端中使用"。
//
// 待重扫（M2-7，RescanList；壳和浏览器里都有）：驳回的页、原件位置、驳回原因，"修图"和"上传重扫件"
// （壳里走 `pick_and_rescan`，不进上传队列）。
import { LoaderCircleIcon, MonitorIcon } from '@lucide/vue'
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import PageHeader from '@/components/app/PageHeader.vue'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import type { SegmentedOption } from '@/components/ui/segmented/Segmented.vue'
import { useUploadQueue } from '@/composables/useUploadQueue'
import { SHELL_ONLY } from '@/lib/client'
import { type HotFolderStatus, type ItemStatus, type QueueItem, uploadResume, uploadRetryFailed } from '@/lib/scan-queue'
import { openExternal, shellErrorMessage } from '@/lib/shell'
import { useProjectStore } from '@/stores/project'
import { useSessionStore } from '@/stores/session'
import { useShellStore } from '@/stores/shell'

import HotFolderCard from './HotFolderCard.vue'
import QueueList from './QueueList.vue'
import RescanList from './RescanList.vue'
import { STATUS_TILES } from './status'

const shell = useShellStore()
const session = useSessionStore()
const project = useProjectStore()
const router = useRouter()
const route = useRoute()

/** 上传还是待重扫（记在地址栏：`/scan?tab=rescan`）。 */
type Tab = 'upload' | 'rescan'
const tab = computed<Tab>({
  get: () => (route.query.tab === 'rescan' ? 'rescan' : 'upload'),
  set: (v) => void router.replace({ query: v === 'rescan' ? { tab: 'rescan' } : {} }),
})
/** 待重扫的总数（RescanList 报上来的）。 */
const rescanTotal = ref<number | null>(null)
const tabs = computed<SegmentedOption<Tab>[]>(() => [
  { value: 'upload', label: '上传', testid: 'scan-tab-upload' },
  { value: 'rescan', label: '待重扫', count: rescanTotal.value || null, testid: 'scan-tab-rescan' },
])
const inShell = shell.inShell
/** 客户端有上传队列和热文件夹（客户端比网页旧、没有这项能力时提示升级客户端）。 */
const queueAvailable = inShell && shell.has('upload')

// ---------- 壳里 ----------

const q = queueAvailable
  ? useUploadQueue({
      onAuthRequired: () => toast.warning('登录已失效，上传已暂停。重新登录后自动继续。', { id: 'upload-auth' }),
    })
  : null

const paused = computed(() => q?.status.value?.paused ?? null)
const stats = computed(() => q?.status.value?.stats ?? null)

/** 热文件夹卡片调命令时用（命令期间收到过事件就不用返回值覆盖，见 useUploadQueue）。 */
function applyHotfolder(run: () => Promise<HotFolderStatus>) {
  return q ? q.withHotfolder(run) : run()
}

/** 会话失效：清掉页面的登录状态，去登录页；登录成功后回到这里，壳自动让队列继续。 */
async function relogin() {
  session.clear()
  await router.replace({ name: 'login', query: { redirect: '/scan' } })
}

const upgrade = computed(() => {
  const d = paused.value?.reason === 'upgrade_required' ? (paused.value.details ?? {}) : null
  if (!d) return null
  const s = (v: unknown) => (typeof v === 'string' && v ? v : null)
  return {
    client: s(d.client_version) ?? shell.clientVersion ?? '—',
    min: s(d.min_version),
    latest: s(d.latest_version),
    url: s(d.download_url),
  }
})

async function download() {
  if (!upgrade.value?.url) return
  try {
    await openExternal(upgrade.value.url)
  } catch (e) {
    toast.error(`打开下载地址失败：${shellErrorMessage(e)}`)
  }
}

const resuming = ref(false)
async function resume() {
  if (!q || resuming.value) return
  resuming.value = true
  try {
    await q.withStatus(uploadResume)
  } catch (e) {
    toast.error(`继续失败：${shellErrorMessage(e)}`)
  } finally {
    resuming.value = false
  }
}

function toggleFilter(s: ItemStatus) {
  if (!q) return
  q.filter.value = q.filter.value === s ? null : s
}

const retrying = ref(new Set<number>())
async function retryOne(item: QueueItem) {
  if (retrying.value.has(item.id)) return
  retrying.value = new Set([...retrying.value, item.id])
  try {
    const n = await uploadRetryFailed([item.id])
    if (n === 0) toast.info('这个文件已经不是失败状态了')
  } catch (e) {
    toast.error(`重试失败：${shellErrorMessage(e)}`)
  } finally {
    const next = new Set(retrying.value)
    next.delete(item.id)
    retrying.value = next
  }
}

const retryingAll = ref(false)
async function retryAll() {
  if (retryingAll.value) return
  retryingAll.value = true
  try {
    const n = await uploadRetryFailed()
    toast.success(n > 0 ? `已重新排队 ${n} 个失败的文件` : '没有失败的文件')
  } catch (e) {
    toast.error(`重试失败：${shellErrorMessage(e)}`)
  } finally {
    retryingAll.value = false
  }
}

const filterLabel = computed(() => STATUS_TILES.find((t) => t.status === q?.filter.value)?.label ?? null)

onMounted(() => {
  // 每次进来都重新取项目列表：热文件夹上的扫描参数建议（M11-5）可能刚在项目设置里改过。
  if (inShell) void project.refresh()
})
</script>

<template>
  <div
    class="flex min-h-0 flex-1 flex-col"
    data-testid="scan-page"
    :data-mode="inShell ? 'shell' : 'browser'"
    :data-state="q?.state.value ?? 'browser'"
    :data-tab="tab"
  >
    <PageHeader>
      <template #center>
        <Segmented v-model="tab" :options="tabs" label="上传还是待重扫" />
      </template>
    </PageHeader>

    <!-- ===== 上传 ===== -->
    <div v-show="tab === 'upload'" class="flex min-h-0 flex-1 flex-col">
      <!-- 浏览器：热文件夹只能在客户端里用 -->
      <div v-if="!inShell" class="flex flex-1 items-start justify-center p-6">
        <div class="mt-10 flex items-center gap-2 text-muted-foreground" data-testid="scan-browser-notice">
          <MonitorIcon class="size-4" />扫描上传（热文件夹）{{ SHELL_ONLY }}
        </div>
      </div>

      <!-- 壳里，但客户端没有上传队列（比网页旧） -->
      <div v-else-if="!queueAvailable" class="flex flex-1 items-start justify-center p-6">
        <div class="mt-10 text-center" role="alert" data-testid="scan-client-old">
          <div class="font-medium text-warn">这个版本的客户端没有上传队列和热文件夹</div>
          <div class="mt-1 text-muted-foreground">请升级桌面客户端（当前版本 <span class="font-mono">{{ shell.clientVersion ?? '—' }}</span>）。</div>
        </div>
      </div>

      <!-- 壳里 -->
      <template v-else-if="q">
        <!-- 401：重新登录后继续 -->
        <div
          v-if="paused?.reason === 'auth_required'"
          class="flex min-h-9 shrink-0 items-center gap-2 border-b px-5 py-1 text-xs"
          role="alert"
          data-testid="paused-auth"
        >
          <span class="shrink-0 font-medium text-warn">登录已失效，上传已暂停</span>
          <span class="min-w-0 flex-1 truncate text-muted-foreground">重新登录后自动继续，没传完的文件不会丢，也不会重复</span>
          <Button size="xs" variant="outline" data-testid="paused-relogin" @click="relogin">重新登录</Button>
        </div>

        <!-- 426：客户端要升级 -->
        <div
          v-else-if="upgrade"
          class="flex min-h-9 shrink-0 items-center gap-2 border-b px-5 py-1 text-xs"
          role="alert"
          data-testid="paused-upgrade"
        >
          <span class="shrink-0 font-medium text-destructive">客户端版本过低，上传已暂停</span>
          <span class="min-w-0 flex-1 truncate text-muted-foreground">
            当前版本 <span class="font-mono">{{ upgrade.client }}</span>，服务器要求至少
            <span class="font-mono">{{ upgrade.min ?? '—' }}</span>
            <template v-if="upgrade.latest">（最新 <span class="font-mono">{{ upgrade.latest }}</span>）</template>；装好新版本后没传完的文件会接着传
          </span>
          <Button v-if="upgrade.url" size="xs" variant="outline" data-testid="paused-download" @click="download">下载新版本</Button>
          <Button size="xs" variant="outline" :disabled="resuming" title="服务器已调低最低版本时用" @click="resume">再试一次</Button>
        </div>

        <div v-if="q.state.value === 'error'" class="flex min-h-9 shrink-0 items-center gap-2 border-b px-5 py-1 text-xs text-destructive" role="alert">
          <span class="min-w-0 flex-1 truncate">读不到上传队列：{{ q.loadError.value }}</span>
          <Button size="xs" variant="outline" @click="q.load()">重试</Button>
        </div>

        <HotFolderCard :hotfolder="q.hotfolder.value" :queue="q.status.value" :apply="applyHotfolder" />

        <!-- 一行计数（点一项只看这种状态的文件，再点取消） -->
        <div class="ui-row head shrink-0 gap-1 px-3.5" data-testid="queue-stats">
          <button
            v-for="t in STATUS_TILES"
            :key="t.status"
            type="button"
            class="flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 transition-colors hover:bg-fill"
            :class="q.filter.value === t.status ? 'bg-fill-strong text-foreground' : ''"
            :aria-pressed="q.filter.value === t.status"
            :data-testid="`tile-${t.status}`"
            :title="q.filter.value === t.status ? '显示全部' : `只看「${t.label}」的`"
            @click="toggleFilter(t.status)"
          >
            {{ t.label }}
            <span
              class="font-medium tabular-nums"
              :class="t.status === 'failed' && (stats?.failed ?? 0) > 0 ? 'text-destructive' : 'text-foreground'"
              data-testid="tile-count"
            >{{ stats ? stats[t.status] : '—' }}</span>
            <span v-if="t.status === 'queued' && (stats?.retrying ?? 0) > 0" class="text-warn">{{ stats!.retrying }} 个等重试</span>
          </button>
          <div class="flex-1" />
          <LoaderCircleIcon v-if="q.listLoading.value" class="size-3.5 animate-spin" />
          <Button
            v-if="(stats?.failed ?? 0) > 0"
            size="xs"
            variant="outline"
            class="mr-1.5"
            :disabled="retryingAll"
            data-testid="retry-all"
            @click="retryAll"
          >
            全部重试
          </Button>
        </div>

        <!-- 文件：新的在上面；最多 200 个，上传中和失败的另外都显示 -->
        <div class="min-h-0 flex-1 overflow-y-auto">
          <QueueList
            v-if="q.rows.value.length > 0"
            :rows="q.rows.value"
            :progress-of="q.progressOf"
            :now="q.now.value"
            :retrying="retrying"
            @retry="retryOne"
          />
          <div v-else class="flex h-40 items-center justify-center text-muted-foreground" data-testid="queue-empty">
            <template v-if="q.state.value === 'loading' || q.state.value === 'idle'">
              <LoaderCircleIcon class="mr-2 size-4 animate-spin" />正在读取上传队列…
            </template>
            <template v-else-if="q.filter.value">没有「{{ filterLabel }}」的文件</template>
            <template v-else>还没有文件</template>
          </div>
        </div>
      </template>
    </div>

    <!-- ===== 待重扫（M2-7，壳和浏览器都有）：一直挂着（总数、实时刷新），切到"上传"时只是藏起来 ===== -->
    <RescanList v-show="tab === 'rescan'" @total="rescanTotal = $event" />
  </div>
</template>
