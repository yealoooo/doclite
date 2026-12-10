// 导出页的规则（从 ExportView 抽出来，组件只接线）：可视区里的行要哪些计数和标题、重新导出和补交带什么进新建面板、
// 进行中和排队的个数、取消时怎么说。

import { MAX_SCOPE_IDS } from '@/api/export'
import type { ExportFormat, ExportTask } from '@/api/types'
import type { NewExportDraft } from '@/lib/export'

/**
 * 可视区里的行该登记什么：done 的任务要"交付后变更 n"（want），不再可见、不再是 done、不在列表里的放掉（release）；
 * 条目范围（不是补交）的任务要第一件的档号（labels）。held 是现在登记着的。
 */
export function rowWants(
  tasks: ReadonlyMap<string, Pick<ExportTask, 'status' | 'scope_type' | 'resubmit_of'>>,
  visible: Iterable<string>,
  held: Iterable<string>,
): { release: string[]; want: string[]; labels: string[] } {
  const shown = new Set(visible)
  const release: string[] = []
  const kept = new Set<string>()
  for (const id of held) {
    if (tasks.get(id)?.status === 'done' && shown.has(id)) kept.add(id)
    else release.push(id)
  }
  const want: string[] = []
  const labels: string[] = []
  for (const id of shown) {
    const t = tasks.get(id)
    if (!t) continue
    if (t.status === 'done' && !kept.has(id)) want.push(id)
    if (t.scope_type === 'item' && !t.resubmit_of) labels.push(id)
  }
  return { release, want, labels }
}

/** 任务的格式（重新导出、补交沿用它；认不得的当 PDF）。 */
function formatOf(t: ExportTask): ExportFormat {
  return t.export_format === 'images' || t.export_format === 'pdf_ocr' ? t.export_format : 'pdf'
}

/**
 * 按原来的范围重新导出（过期、失败、取消的）：节点范围带上名称链。超过手选范围上限的（只有补交的任务会超过，server 按
 * 交付后变更算）不能重新导出，返回说明。
 */
export function reexportDraft(t: ExportTask): { draft: NewExportDraft; labels?: Record<string, string> } | { error: string; hint: string } {
  if (t.scope_ids.length > MAX_SCOPE_IDS) {
    return {
      error: `这次补交有 ${t.scope_ids.length.toLocaleString()} 件，超过手选范围的上限 ${MAX_SCOPE_IDS.toLocaleString()} 件`,
      hint: '请在原任务的交付后变更里点"只补交有变更的"重新补交。',
    }
  }
  const base = { ids: t.scope_ids, resubmitOf: null, format: formatOf(t), onlyApproved: t.only_approved }
  if (t.scope_type !== 'category') return { draft: { mode: 'item', ...base } }
  const labels: Record<string, string> = {}
  for (const c of t.scope_categories) labels[c.id] = c.category_names.length ? c.category_names.join(' / ') : '整个项目（全部）'
  return { draft: { mode: 'category', ...base }, labels }
}

/** 补交这个任务的交付后变更（格式和"只导出审核通过的"沿用它）。 */
export function resubmitDraft(t: ExportTask): NewExportDraft {
  return { mode: 'resubmit', ids: [], resubmitOf: t.id, format: formatOf(t), onlyApproved: t.only_approved }
}

/** 地址栏 `?resubmit=<任务>` 进来时沿用源任务的格式和"只导出审核通过的"。 */
export function withSourceOptions(draft: NewExportDraft, src: ExportTask): NewExportDraft {
  return { ...draft, format: formatOf(src), onlyApproved: src.only_approved }
}

export function taskCounts(tasks: ExportTask[]): { running: number; queued: number } {
  const c = { running: 0, queued: 0 }
  for (const t of tasks) {
    if (t.status === 'running') c.running++
    else if (t.status === 'queued') c.queued++
  }
  return c
}

/** 取消确认框的说明。 */
export function cancelText(t: ExportTask | null): string {
  if (!t) return ''
  return t.status === 'running'
    ? '正在生成，取消后会停下并删掉已生成的部分（清理要几秒，期间显示"正在清理"）。'
    : '还没开始执行，取消后不会生成导出物。任务和明细会保留。'
}
