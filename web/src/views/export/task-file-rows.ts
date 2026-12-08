// 导出明细"按件"的行（TaskFilesDialog 用）：明细按件的序号、页号排好，连着的同一个序号是一件；每件的页数、大小、
// 用到的版本（只有一个版本写"v3"，几个版本写"v2×3 v3×1"），第一页在明细里的位置（点一行跳到"按页"）。
// 还没取完时最后一件可能不全（页数标"≥"）。

import type { ExportTaskFile } from '@/api/types'

export interface ItemRow {
  seq: number
  item_id: string
  item_no: number
  archive_no: string | null
  title: string
  pages: number
  bytes: number
  versions: string
  firstIndex: number
  partial: boolean
}

export function itemRowsOf(files: ExportTaskFile[], more: boolean): ItemRow[] {
  const rows: ItemRow[] = []
  const versions = new Map<number, Map<number, number>>()
  files.forEach((f, i) => {
    let r = rows[rows.length - 1]
    if (!r || r.seq !== f.seq) {
      r = { seq: f.seq, item_id: f.item_id, item_no: f.item_no, archive_no: f.archive_no, title: f.title, pages: 0, bytes: 0, versions: '', firstIndex: i, partial: false }
      rows.push(r)
      versions.set(f.seq, new Map())
    }
    r.pages++
    r.bytes += f.file_size
    const v = versions.get(f.seq)!
    v.set(f.version_no, (v.get(f.version_no) ?? 0) + 1)
  })
  for (const r of rows) {
    const v = versions.get(r.seq)!
    r.versions = [...v.entries()].sort((a, b) => a[0] - b[0]).map(([no, n]) => (v.size === 1 ? `v${no}` : `v${no}×${n}`)).join(' ')
  }
  const last = rows[rows.length - 1]
  if (last && more) last.partial = true
  return rows
}
