import { expect, it } from 'vitest'

import type { ExportTaskFile } from '@/api/types'

import { itemRowsOf } from './task-file-rows'

const page = (seq: number, version: number, size = 10) =>
  ({ seq, item_id: `i${seq}`, item_no: seq, archive_no: null, title: '', version_no: version, file_size: size }) as ExportTaskFile

it('groups pages into items with sizes and versions', () => {
  const rows = itemRowsOf([page(1, 1), page(1, 1), page(2, 2), page(2, 3), page(2, 2)], false)
  expect(rows.map((r) => [r.seq, r.pages, r.bytes, r.versions, r.firstIndex, r.partial])).toEqual([
    [1, 2, 20, 'v1', 0, false],
    [2, 3, 30, 'v2×2 v3×1', 2, false],
  ])
})

it('marks only the last item as partial while more pages are coming', () => {
  const rows = itemRowsOf([page(1, 1), page(2, 1)], true)
  expect(rows.map((r) => r.partial)).toEqual([false, true])
  expect(itemRowsOf([], true)).toEqual([])
})
