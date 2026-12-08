// 新建导出的预检（NewExportPanel 用）：范围、格式、选项一变就重新预检（去抖 250 ms，只认最后一次）；项目里有了变化
// （`refreshToken` 加一：files.changed、catalog.changed）时静默重跑，两次之间至少 20 秒，标签页在后台时不跑、回到前台补跑
// 一次。静默重跑期间保留上一次的结果、按钮照常可用，失败也保留结果、只标一句。输入变了而预检没跑完、
// 和现在的输入对不上（`fresh` 为 false）时不能建任务。

import { computed, onScopeDispose, ref, watch } from 'vue'

import { errorMessage } from '@/api/http'
import type { ExportPrecheck, ExportPrecheckBody } from '@/api/types'
import { latestOnly } from '@/lib/latest-only'

/** 输入变了之后等多久再预检。 */
export const PRECHECK_DEBOUNCE_MS = 250
/** 项目里有了变化时，两次预检之间至少隔多久。 */
export const EVENT_PRECHECK_MIN_INTERVAL_MS = 20_000

export interface PrecheckDeps {
  /** 预检的请求体（null：范围是空的，不预检）。 */
  body: () => ExportPrecheckBody | null
  fetch: (body: ExportPrecheckBody) => Promise<ExportPrecheck>
  /** 标签页在前台。 */
  pageVisible: () => boolean
  /** 项目里有了变化时加一。 */
  refreshToken: () => number
  /** 输入变了（新的预检排上了）。 */
  onInputChange?: () => void
  /** 预检成功。 */
  onSuccess?: () => void
  /** 预检失败的说明（默认 errorMessage）。 */
  errorText?: (e: unknown) => string
}

export function usePrecheck(deps: PrecheckDeps) {
  const bodyKey = computed(() => {
    const b = deps.body()
    return b ? JSON.stringify(b) : ''
  })
  const precheck = ref<ExportPrecheck | null>(null)
  /** 预检结果对应的输入（和 bodyKey 不一样说明输入变了，要重新预检）。 */
  const precheckKey = ref('')
  const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const error = ref('')
  /** 静默重跑在路上（结果照常显示）。 */
  const refreshing = ref(false)
  /** 静默重跑失败的说明（结果保留）。 */
  const refreshError = ref('')
  const fresh = computed(() => state.value === 'ready' && !!precheck.value && precheckKey.value === bodyKey.value)

  const req = latestOnly()
  let timer: ReturnType<typeof setTimeout> | null = null
  /** 上一次发出预检的时间（事件触发的重跑按它限流）。 */
  let lastAt = 0

  /** 跑一次预检。`quiet`：输入没变、只是项目里有了变化的重跑（还没有能用的结果时照常跑）。 */
  async function run(opts: { quiet?: boolean } = {}) {
    timer = null
    lastAt = Date.now()
    eventDirty = false
    const b = deps.body()
    const key = bodyKey.value
    const isLatest = req.next()
    if (!b) {
      precheck.value = null
      precheckKey.value = ''
      state.value = 'idle'
      return
    }
    const quiet = !!opts.quiet && fresh.value
    if (quiet) refreshing.value = true
    else {
      state.value = 'loading'
      error.value = ''
    }
    refreshError.value = ''
    try {
      const res = await deps.fetch(b)
      if (!isLatest()) return
      precheck.value = res
      precheckKey.value = key
      state.value = 'ready'
      deps.onSuccess?.()
    } catch (e) {
      if (!isLatest()) return
      if (quiet) {
        refreshError.value = errorMessage(e)
        return
      }
      state.value = 'error'
      error.value = (deps.errorText ?? errorMessage)(e)
      precheck.value = null
      precheckKey.value = ''
    } finally {
      if (isLatest()) refreshing.value = false
    }
  }

  function schedule(delay = PRECHECK_DEBOUNCE_MS) {
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => void run(), delay)
  }

  watch(
    bodyKey,
    () => {
      deps.onInputChange?.()
      schedule()
    },
    { immediate: true },
  )

  /** 建任务时 server 409 带回的最新预检（输入没变时用它更新结果）。 */
  function accept(p: ExportPrecheck, key: string) {
    if (key !== bodyKey.value) return
    precheck.value = p
    precheckKey.value = key
    state.value = 'ready'
  }

  // ---------- 项目里有了变化：静默重跑 ----------

  let eventTimer: ReturnType<typeof setTimeout> | null = null
  /** 上次预检之后项目里有了变化。 */
  let eventDirty = false
  const hasResult = () => state.value === 'ready' || state.value === 'error'

  function scheduleEventRun() {
    if (eventTimer || !eventDirty || !deps.pageVisible()) return
    const wait = Math.max(300, lastAt + EVENT_PRECHECK_MIN_INTERVAL_MS - Date.now())
    eventTimer = setTimeout(() => {
      eventTimer = null
      if (!eventDirty || !deps.pageVisible()) return
      if (hasResult()) void run({ quiet: true })
    }, wait)
  }

  watch(deps.refreshToken, () => {
    eventDirty = true
    scheduleEventRun()
  })

  watch(deps.pageVisible, (v) => {
    if (eventTimer) clearTimeout(eventTimer)
    eventTimer = null
    if (!v || !eventDirty) return
    // 回到前台：后台期间有过变化，补跑一次（不受 20 秒限制）。
    if (hasResult()) void run({ quiet: true })
  })

  onScopeDispose(() => {
    req.cancel()
    if (timer) clearTimeout(timer)
    if (eventTimer) clearTimeout(eventTimer)
    eventTimer = null
  })

  return { bodyKey, precheck, precheckKey, state, error, refreshing, refreshError, fresh, run, accept }
}
