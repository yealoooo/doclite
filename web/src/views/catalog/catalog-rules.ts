// 归类页（CatalogView）的小规则：改地址栏、能不能归档到某个节点、件的简称、顶栏档号规则的说明。

import { MAX_ARCHIVE_FOLDERS } from '@/api/catalog'
import type { CatalogSettings } from '@/api/types'
import {
  describeArchiveNoTemplate,
  formatItemNo,
  renderArchiveNo,
  SAMPLE_CODES,
  type TemplateParseResult,
} from '@/lib/catalog'

/**
 * 改地址栏的一部分（其余的保留）：值为 null 或空串的删掉；没有节点时也不留件。只保留字符串值（数组形式的参数去掉）。
 */
export function patchQuery(query: Record<string, unknown>, patch: Record<string, string | null>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(query)) if (typeof v === 'string') out[k] = v
  for (const [k, v] of Object.entries(patch)) {
    if (v) out[k] = v
    else delete out[k]
  }
  if (!out.category) delete out.item
  return out
}

/** 归档到一个节点之前的检查：不能归到顶层、一次最多 MAX_ARCHIVE_FOLDERS 个文件夹。没问题时返回 null。 */
export function archiveTargetProblem(
  categoryId: string,
  rootId: string | null,
  folderCount: number,
): { level: 'info' | 'error'; text: string } | null {
  if (categoryId === rootId) return { level: 'info', text: '不能归档到顶层，请放到一个归类节点上' }
  if (folderCount > MAX_ARCHIVE_FOLDERS)
    return { level: 'error', text: `一次最多归档 ${MAX_ARCHIVE_FOLDERS} 个文件夹，选中了 ${folderCount} 个` }
  return null
}

/** 件的简称（"办公室 0003"）：在顶层或节点不知道时是"第 0003 件"。 */
export function itemLabel(nodeName: string | null, itemNo: number, width: number): string {
  const no = formatItemNo(itemNo, width)
  return nodeName ? `${nodeName} ${no}` : `第 ${no} 件`
}

/** "修改中 n 件"清单里点"重新归档"时对话框的标题：节点名 + 补零的件号；没有节点名时件号不补零。 */
export function modifyingResealLabel(it: { category_names: string[]; item_no: number }, width: number): string {
  const node = it.category_names[it.category_names.length - 1]
  return node ? `${node} ${formatItemNo(it.item_no, width)}` : `第 ${it.item_no} 件`
}

/** 顶栏的档号规则：模板的中文写法；解析不了时原样显示（页面另有错误提示）。 */
export function templateLabel(settings: CatalogSettings | null, parsed: TemplateParseResult | null): string {
  return parsed?.ok ? describeArchiveNoTemplate(parsed.template) : (settings?.archive_no_template ?? '')
}

/** 顶栏档号规则的悬停说明：示例、补零、原始模板、锁定要求。 */
export function templateHint(settings: CatalogSettings | null, parsed: TemplateParseResult | null): string {
  if (!settings) return ''
  const lines: string[] = []
  if (parsed?.ok) {
    lines.push(`档号规则：${describeArchiveNoTemplate(parsed.template)}`)
    lines.push(`例如：${renderArchiveNo(parsed.template, SAMPLE_CODES, 1).value}`)
    if (parsed.template.itemNoWidth) lines.push(`件号 ${parsed.template.itemNoWidth} 位，不足补 0`)
  }
  lines.push(`项目设置里的档号模板：${settings.archive_no_template}`)
  if (settings.lock_requires_approved) lines.push('锁定要求全部页审核通过')
  return lines.join('\n')
}
