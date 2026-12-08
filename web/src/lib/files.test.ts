import { describe, expect, it } from 'vitest'

import type { FileLog, SnapshotItem } from '@/api/types'

import {
  formatBytes,
  formatSpec,
  isEdited,
  isEditedSnapshot,
  logActionLabel,
  logSummary,
  reviewedVersionNote,
  snapshotLabel,
} from './files'

const snap = (s: Partial<SnapshotItem>) => s as SnapshotItem
const log = (action: string, detail: Record<string, unknown>) => ({ action, detail }) as FileLog

describe('edited', () => {
  it.each([
    [{ edited: false, snapshot_type: 'edit' }, false],
    [{ edited: true, snapshot_type: 'original' }, true],
    [{ snapshot_type: 'edit' }, true],
    [{ snapshot_type: 'restore' }, true],
    [{ snapshot_type: 'rescan' }, false],
  ] as const)('isEdited prefers the server flag, falls back to type: %j', (item, want) => {
    expect(isEdited(item as Parameters<typeof isEdited>[0])).toBe(want)
  })

  it('isEditedSnapshot compares content with the base version', () => {
    const base = snap({ snapshot_id: 'a', content_sha256: 'x' })
    expect(isEditedSnapshot([base, snap({ snapshot_id: 'b', base_snapshot_id: 'a', content_sha256: 'y' })])).toBe(true)
    expect(isEditedSnapshot([base, snap({ snapshot_id: 'b', base_snapshot_id: 'a', content_sha256: 'x' })])).toBe(false)
    expect(isEditedSnapshot([base])).toBe(false)
    expect(isEditedSnapshot(null)).toBe(false)
  })
})

describe('reviewedVersionNote', () => {
  const review = (at: string) => ({ reviewed_at: at }) as SnapshotItem['review']
  const snaps = [
    snap({ snapshot_id: 'a', version_no: 1, review: review('2026-01-01T00:00:00Z') }),
    snap({ snapshot_id: 'b', version_no: 2, review: review('2026-02-01T00:00:00Z') }),
    snap({ snapshot_id: 'c', version_no: 3 }),
  ]
  it('names the latest reviewed version when it is not the current one', () => {
    expect(reviewedVersionNote(snaps, 'approved')).toBe('审的是 v2，当前 v3')
  })
  it.each([
    ['pending status', snaps, 'pending'],
    ['current version reviewed', [...snaps.slice(0, 2)], 'rejected'],
    ['no snapshots', [], 'approved'],
  ])('null for %s', (_n, s, status) => {
    expect(reviewedVersionNote(s, status)).toBeNull()
  })
})

describe('formatting', () => {
  it.each([
    [null, '—'],
    [1023, '1023 B'],
    [1024, '1.0 KB'],
    [1536 * 1024, '1.5 MB'],
    [200 * 1024 * 1024, '200 MB'],
    [3 * 1024 ** 5, '3072 TB'],
  ])('formatBytes(%j) → %s', (n, s) => {
    expect(formatBytes(n)).toBe(s)
  })

  it('formatSpec leaves out missing parts', () => {
    expect(formatSpec({ width_px: 10, height_px: 20, dpi: 300, color_mode: 'gray' })).toBe('10×20 · 300 dpi · 灰度')
    expect(formatSpec({ width_px: null, height_px: null, dpi: null, color_mode: 'bw' }, false)).toBe('DPI 未知')
  })
})

describe('version and log labels', () => {
  it.each([
    [{ snapshot_type: 'restore', restored_from: 2 }, '恢复为 v2'],
    [{ snapshot_type: 'restore', edit_ops: { source_version_no: 4 } }, '恢复为 v4'],
    [{ snapshot_type: 'edit', edit_ops: { image_flow: { flow_name: '清理背景' } } }, '自动处理（清理背景）'],
    [{ snapshot_type: 'edit', edit_ops: {} }, '修图'],
    [{ snapshot_type: 'weird' }, 'weird'],
  ])('snapshotLabel %j', (s, label) => {
    expect(snapshotLabel(s)).toBe(label)
  })

  it('logActionLabel names auto-processing edits by flow', () => {
    expect(logActionLabel('edit', { image_flow: { flow_name: 'F' } })).toBe('自动处理（F）')
    expect(logActionLabel('edit')).toBe('修图')
    expect(logActionLabel('mystery')).toBe('mystery')
  })
})

describe('logSummary', () => {
  it.each([
    ['upload with rename', log('upload', { folder_path: 'P/盒1', upload_name: 'a.jpg', file_name: 'a(1).jpg' }), '上传到 /P/盒1（原名 a.jpg，重名改为 a(1).jpg）'],
    ['rescan auto-assigned', log('rescan', { version_no: 2, review_round: 2, reviewer: '李四' }), '新版本 v2，第 2 轮审核，自动分给 李四'],
    ['rescan reviewer gone', log('rescan', { version_no: 2, review_round: 2, skipped_reviewer: '李四' }), '新版本 v2，第 2 轮审核，李四 已不能再审这个项目，改为待分配'],
    ['edit without reassignment keeps status', log('edit', { version_no: 3, review_status: 'approved' }), '新版本 v3，审核状态不变（通过）'],
    ['restore', log('restore', { from_version_no: 1, version_no: 4, review_status: 'pending' }), '恢复为 v1，新版本 v4，审核状态不变（待审）'],
    ['reject', log('reject', { reasons: ['blur', '自定义'], comment: '重扫', version_no: 1, review_round: 1 }), '原因：模糊、自定义 · 说明：重扫 · v1 · 第 1 轮'],
    ['batch approve', log('approve', { version_no: 2, batch: true }), 'v2 · 批量通过'],
    ['reopen', log('reopen', { reviewer: '王五' }), '重新分给 王五'],
    ['move with rename', log('move', { from_path: 'A', to_path: '/B', renamed_from: 'x.jpg', file_name: 'x(1).jpg' }), '/A → /B（重名，x.jpg 改为 x(1).jpg）'],
    ['link without archive number', log('link', { item_no: 3, page_no: 2, review_status: 'approved' }), '挂到 第 3 件 第 2 页 · 当时审核：通过'],
    ['unlink of a deleted item', log('unlink', { archive_no: 'A-1', item_deleted: true, page_no: 5 }), '条目已删除，从 A-1 移出（原第 5 页）'],
    ['unknown action', log('mystery', { x: 1 }), ''],
  ])('%s', (_n, l, text) => {
    expect(logSummary(l)).toBe(text)
  })
})
