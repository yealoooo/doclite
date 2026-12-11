// 新建导出面板的规则（从 NewExportPanel 抽出来，组件只接线）：范围怎么写进预检、名称的占位、按钮写什么能不能点、
// 双层 PDF 能不能选、不就绪的原因怎么汇总、补交改手选时带上哪些。

import { MAX_SCOPE_IDS } from '@/api/export'
import type { ExportFormat, ExportNotReadyItem, ExportPrecheck, ExportPrecheckBody } from '@/api/types'
import { NOT_READY_LABEL, NOT_READY_ORDER } from '@/lib/export'
import { reviewStatusOf } from '@/lib/files'

export type ScopeMode = 'category' | 'item' | 'resubmit'

export interface ScopeEntry {
  id: string
  /** 节点：从顶层起的名称路径（根节点是"整个项目"）；条目：档号或"第 n 件"。还没取到时为 null。 */
  label: string | null
  /** 条目的题名和所在节点。 */
  sub?: string
}

/** 逐个取名称最多取这么多个（每个一两次请求）；更多的只显示 id 的前几位，预检照常按全部的 id。 */
export const MAX_LABEL_LOOKUPS = 30

/** 不去取名称的（超过前 30 个、或者不能用归类树）先写成"<what> id 的前 8 位…"。 */
export function withPlaceholders(list: ScopeEntry[], what: string, canLookUp: boolean): ScopeEntry[] {
  return list.map((e, i) => (e.label === null && (i >= MAX_LABEL_LOOKUPS || !canLookUp) ? { ...e, label: `${what} ${e.id.slice(0, 8)}…` } : e))
}

/** 预检的请求体；范围还是空的时 null（不预检）。补交时范围由 server 算，不传 scope_ids。 */
export function precheckBody(s: {
  mode: ScopeMode
  resubmitOf: string | null
  entries: ScopeEntry[]
  format: ExportFormat
  onlyApproved: boolean
}): ExportPrecheckBody | null {
  if (s.mode === 'resubmit') {
    return s.resubmitOf ? { resubmit_of: s.resubmitOf, export_format: s.format, only_approved: s.onlyApproved } : null
  }
  const ids = s.entries.map((e) => e.id)
  if (!ids.length) return null
  return { scope_type: s.mode, scope_ids: ids, export_format: s.format, only_approved: s.onlyApproved }
}

export interface SubmitState {
  label: string
  disabled: boolean
  /** 有不就绪的：建任务时带 only_ready。 */
  onlyReady: boolean
}

// ---------- 双层 PDF ----------

/** 服务器能不能识别文字（能力查询的 `ocr`）：还在问、问到了（旧服务端没有这一项时 `available` 是 false）、问不了。 */
export type OcrCapability =
  | { state: 'loading' }
  | { state: 'ready'; available: boolean; reason?: string }
  | { state: 'error'; message: string }

/** "双层 PDF"不能选的原因（说明气泡里写）；能选、还在问时 null（还在问时能选，导出按钮等问完，见 [OCR_CHECKING]）。 */
export function ocrBlockedReason(c: OcrCapability): string | null {
  switch (c.state) {
    case 'loading':
      return null
    case 'error':
      return `问不到服务器能不能识别文字：${c.message}`
  }
  if (c.available) return null
  return `服务器上的文字识别用不了：${c.reason || '服务器版本太旧'}`
}

/** 选了双层 PDF、还在问服务器能不能识别文字时导出按钮上的字（状态，不是操作说明）。 */
export const OCR_CHECKING = '正在确认服务器能否识别文字…'

/**
 * "开始导出"按钮：预检结果和现在的输入对得上才能点；有不就绪的是"只导出就绪的 n 件"。ocr：选了双层 PDF 时服务器能不能
 * 识别文字（别的格式 null）——还在问时按钮写状态、等问完；用不了时禁用（格式会改回 PDF，格子置灰写原因）。
 */
export function submitState(p: ExportPrecheck | null, fresh: boolean, loading: boolean, ocr: OcrCapability | null = null): SubmitState {
  const s = precheckSubmit(p, fresh, loading)
  if (!ocr) return s
  if (ocr.state === 'loading') return { ...s, disabled: true, label: OCR_CHECKING }
  return ocrBlockedReason(ocr) ? { ...s, disabled: true } : s
}

function precheckSubmit(p: ExportPrecheck | null, fresh: boolean, loading: boolean): SubmitState {
  if (!fresh || !p) return { label: loading ? '正在预检…' : '导出', disabled: true, onlyReady: false }
  if (p.item_count === 0) return { label: '范围里没有条目', disabled: true, onlyReady: false }
  if (p.ready_item_count === 0) return { label: '没有可以导出的条目', disabled: true, onlyReady: false }
  if (p.page_limit_exceeded) return { label: '超过单个任务的页数上限', disabled: true, onlyReady: false }
  if (p.not_ready_count > 0) return { label: `只导出就绪的 ${p.ready_item_count.toLocaleString()} 件`, disabled: false, onlyReady: true }
  return { label: `导出 ${p.ready_item_count.toLocaleString()} 件 · ${p.ready_page_count.toLocaleString()} 页`, disabled: false, onlyReady: false }
}

/** 每种不就绪原因的件数（按固定顺序，没有的不列）。 */
export function reasonSummary(p: ExportPrecheck | null): { code: string; text: string }[] {
  if (!p) return []
  return NOT_READY_ORDER.filter((k) => p.reason_counts[k] > 0).map((k) => ({ code: k, text: `${p.reason_counts[k]} 件${NOT_READY_LABEL[k]}` }))
}

/** 一件的问题写成一行（Mockup 的"0012 第 3 页：待审 · 第 5 页：驳回"）：举例的页最多 5 页，多了写"等 n 页"。 */
export function shortIssue(it: ExportNotReadyItem): string {
  const parts = it.reasons.map((r) => {
    if (r.code === 'pages_not_approved' && r.pages?.length) {
      const shown = r.pages.slice(0, 5).map((p) => `第 ${p.page_no} 页：${reviewStatusOf(p.review_status).label}`)
      const more = (r.count ?? 0) > shown.length ? ` 等 ${r.count} 页` : ''
      return shown.join(' · ') + more
    }
    return NOT_READY_LABEL[r.code] ?? r.message
  })
  return parts.join(' · ')
}

/** 建任务 409 `invalid_state` 的 details 是不是一份预检（建任务之前别人改了数据）。 */
export function looksLikePrecheck(d: unknown): d is ExportPrecheck {
  return !!d && typeof d === 'object' && 'ready_item_count' in d && 'not_ready' in d
}

/** 条目选择器选好的加进范围：已有的不重复，最多 5000 件。 */
export function addItems(items: ScopeEntry[], picked: ScopeEntry[]): ScopeEntry[] {
  const have = new Set(items.map((e) => e.id))
  const add = picked.filter((p) => !have.has(p.id)).map((p) => ({ id: p.id, label: p.label, sub: p.sub }))
  return [...items, ...add].slice(0, MAX_SCOPE_IDS)
}

/** 补交改为手选范围：用预检算出来的条目（有的话）作为起点，超过 5000 件时截断并说明。 */
export function manualScopeFrom(p: ExportPrecheck | null): { items: ScopeEntry[]; notice: string } {
  const ids = p?.resubmit_of ? p.scope_ids : []
  return {
    items: ids.slice(0, MAX_SCOPE_IDS).map((id) => ({ id, label: null })),
    notice:
      ids.length > MAX_SCOPE_IDS
        ? `补交的条目有 ${ids.length.toLocaleString()} 件，手选范围最多 ${MAX_SCOPE_IDS.toLocaleString()} 件，只带上了前 ${MAX_SCOPE_IDS.toLocaleString()} 件；全部补交请关掉面板，在原任务的交付后变更里点"只补交有变更的"。`
        : '',
  }
}
