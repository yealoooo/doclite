// 件详情（ItemDetail）的规则：拿到 server 的新版本时表单怎么办、锁定前还差什么、件号输入、件的简称、页给 FileGrid 的格子。

import type { ArchiveItem, ArchiveItemPage } from '@/api/types'
import { type Entry, fileKey } from '@/components/files/entries'
import { formatItemNo, MAX_ITEM_NO } from '@/lib/catalog'

/** 表单是从哪个版本开始编辑的（row_version、题名、著录项）；保存时带这个 row_version。 */
export interface FormBase {
  row_version: number
  title: string
  extra: Record<string, unknown>
}

/** 条目的题名、著录项和表单开始编辑时的一样（别人只动了状态、页、件号这些）：表单的修改照样能直接套在新版本上。 */
export function sameFields(it: Pick<ArchiveItem, 'title' | 'extra_fields'>, b: Pick<FormBase, 'title' | 'extra'>): boolean {
  return it.title === b.title && JSON.stringify(it.extra_fields) === JSON.stringify(b.extra)
}

/**
 * 拿到 server 的新版本（fresh）时表单怎么办：
 * - stale：慢回来的旧结果（比现在显示的版本旧，例如保存之前发出的 GET），不用；版本相同照样用（页的审核状态、
 *   版本号变了不改 row_version）；
 * - reset-lost-edits：有没保存的修改，别人把它锁定了：表单换成新的，修改作废（提示一次）；
 * - reset：强制（自己保存、动作之后）、没有修改、新版本已锁定、还没有表单：表单整个换掉；
 * - advance-base：别人只动了状态、页这些（著录还是开始编辑时的样子）：修改留在表单里，基础版本跟着前进；
 * - keep-form：别人改了著录：表单保留（页面提示别人改过）。
 * force 时不判断 stale。edits 是表单有没有改动（不管锁没锁）。
 */
export type FreshAction = 'stale' | 'reset-lost-edits' | 'reset' | 'advance-base' | 'keep-form'

export function freshAction(o: {
  shown: ArchiveItem | null
  fresh: ArchiveItem
  edits: boolean
  base: FormBase | null
  force: boolean
}): FreshAction {
  const { shown, fresh, edits, base, force } = o
  if (!force && shown && shown.id === fresh.id && fresh.row_version < shown.row_version) return 'stale'
  const freshLocked = fresh.status === 'locked'
  // 已锁定的表单不算有修改（只读）。
  if (!force && edits && shown?.status !== 'locked' && freshLocked) return 'reset-lost-edits'
  if (force || !edits || freshLocked || !base) return 'reset'
  if (fresh.row_version > base.row_version && sameFields(fresh, base)) return 'advance-base'
  return 'keep-form'
}

/** 锁定前在本地预判还差什么（requirements 5.9"锁定前置"）；最终以 server 为准。 */
export function lockBlockers(
  it: Pick<ArchiveItem, 'source_status' | 'page_count' | 'archive_no' | 'page_counts'>,
  lockRequiresApproved: boolean,
): string[] {
  const out: string[] = []
  if (it.source_status === 'modifying') out.push('修改中，先重新归档')
  if (it.page_count === 0) out.push('没有页')
  if (!it.archive_no) out.push('没有档号')
  const notApproved = it.page_count - it.page_counts.approved
  if (lockRequiresApproved && notApproved > 0) out.push(`还有 ${notApproved} 页没有审核通过（项目设置要求全部页通过）`)
  return out
}

/** 件号输入框：1–MAX_ITEM_NO 的整数，否则返回错误。 */
export function parseItemNo(text: string): { ok: true; value: number } | { ok: false; error: string } {
  const n = Number(text.trim())
  if (!Number.isInteger(n) || n < 1 || n > MAX_ITEM_NO) return { ok: false, error: `件号要是 1–${MAX_ITEM_NO} 的整数` }
  return { ok: true, value: n }
}

/**
 * 件的简称（"办公室 0003"），对话框标题用：节点名取页面给的名称路径的最后一段，没给时从 server 的 category_path
 * （根名/…/节点名）拆；在顶层时是"第 0003 件"。
 */
export function itemShortName(
  it: Pick<ArchiveItem, 'category_path' | 'item_no'>,
  categoryLabel: string | null | undefined,
  width: number,
): string {
  const node = (categoryLabel ?? it.category_path.split('/').slice(1).join(' / ')).split(' / ').pop()
  const no = formatItemNo(it.item_no, width)
  return node ? `${node} ${no}` : `第 ${no} 件`
}

/** 页（只读，来自来源文件夹）：给 FileGrid 的小格子用，"#n"就是页号。 */
export function pageEntries(pages: readonly ArchiveItemPage[]): Entry[] {
  return pages.map((p) => ({
    kind: 'file',
    key: fileKey(p.file_id),
    file: {
      folder_file_id: '',
      file_id: p.file_id,
      file_name: p.file_name,
      sort_no: p.page_no,
      review_status: p.review_status,
      review_round: p.review_round,
      version_no: p.version_no,
      cataloged: false,
      created_at: '',
    },
  }))
}
