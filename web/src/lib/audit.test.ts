import { describe, expect, it } from 'vitest'

import type { AuditLog } from '@/api/types'

import { actionLabel, actionOptions, describe as describeLog, detailRows, formatValue, knownNames, objectName } from './audit'

const ID = '0123456789abcdef-rest'
const log = (target_type: string, action: string, detail: Record<string, unknown>, extra: Partial<AuditLog> = {}) =>
  ({ id: 1, created_at: '', target_type, target_id: ID, action, detail, project_name: null, ...extra }) as AuditLog

describe('labels', () => {
  it('uses per-type overrides, then the generic name, then the raw action', () => {
    expect(actionLabel('delete', 'archive_item')).toBe('撤销归档')
    expect(actionLabel('delete', 'role')).toBe('删除')
    expect(actionLabel('delete')).toBe('删除')
    expect(actionLabel('teleport', 'role')).toBe('teleport')
  })

  it('lists actions of one type, or all actions once', () => {
    expect(actionOptions('export_task').map((o) => o.label)).toEqual(['新建导出', '取消导出', '下载导出物'])
    const all = actionOptions(null).map((o) => o.value)
    expect(new Set(all).size).toBe(all.length)
    expect(all).toContain('storage_migrate')
  })
})

describe('formatValue', () => {
  it.each([
    ['x', null, '（空）'],
    ['x', '', '（空）'],
    ['x', true, '是'],
    ['status', 'disabled', '停用'],
    ['category_type', 'item', '条目'],
    ['edition', 'standard', '标准版'],
    ['roles', ['a', 'b'], 'a、b'],
    ['roles', [], '（无）'],
    ['x', { a: 1 }, '{"a":1}'],
    ['note', 'free text', 'free text'],
  ])('%s=%j → %s', (key, v, text) => {
    expect(formatValue(key, v)).toBe(text)
  })

  it('formats *_at as local time and leaves non-dates alone', () => {
    expect(formatValue('expires_at', '2026-01-02T03:04:05Z')).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
    expect(formatValue('expires_at', 'soon')).toBe('soon')
  })

  it('writes flow steps in order with their parameter', () => {
    const text = formatValue('steps', [{ type: 'deskew' }, { type: 'despeckle', level: 'large' }])
    expect(text.split(' → ')).toHaveLength(2)
    expect(text).toContain('（重）')
  })
})

describe('objectName', () => {
  it.each([
    ['user with both names', log('user', 'update', { before: { username: 'old' }, after: { username: 'zs', display_name: '张三' } }), '张三（zs）'],
    ['after wins over before', log('role', 'update', { before: { role_name: '旧' }, after: { role_name: '新' } }), '新'],
    ['folder falls back to last path segment', log('folder', 'move', { after: { folder_path: '根/盒 1/补扫' } }), '补扫'],
    ['item without archive number', log('archive_item', 'update', { after: { item_no: 3, title: 'T' } }), '第 3 件'],
    ['snapshot with version', log('file_snapshot', 'storage_migrate', { file_name: 'a.jpg', version_no: 2 }), 'a.jpg v2'],
    ['unknown → short id', log('user', 'update', {}), '#01234567'],
  ])('%s', (_n, l, name) => {
    expect(objectName(l).name).toBe(name)
  })

  it('borrows the name from another record of the same object', () => {
    const named = log('role', 'update', { after: { role_name: '扫描员' } })
    const anonymous = log('role', 'update', { after: { description: 'x' } })
    expect(objectName(anonymous, knownNames([anonymous, named])).name).toBe('扫描员')
  })

  it('puts the path and id in the title', () => {
    expect(objectName(log('folder', 'move', { after: { folder_path: 'a/b' } })).title).toBe(`a/b\nid ${ID}`)
  })
})

describe('detailRows', () => {
  it('merges before/after keys and lists other keys separately', () => {
    const { changes, others } = detailRows(log('user', 'update', { before: { status: 'active' }, after: { status: 'disabled', display_name: 'X' }, source: 'x' }))
    expect(changes).toEqual([
      expect.objectContaining({ key: 'status', before: '启用', after: '停用' }),
      expect.objectContaining({ key: 'display_name', before: '（空）', after: 'X' }),
    ])
    expect(others.map((o) => o.key)).toEqual(['source'])
  })

  it('has no before column when the record has no before', () => {
    expect(detailRows(log('user', 'create', { after: { username: 'u' } })).changes[0]!.before).toBeUndefined()
  })

  it('folds folder auto-processing into one row', () => {
    const { changes } = detailRows(log('folder', 'image_flow', { before: { mode: 'inherit' }, after: { mode: 'flow', flow_name: '清理' } }))
    expect(changes).toEqual([{ key: 'image_flow', label: '自动处理', before: '跟上级', after: '清理' }])
  })
})

describe('describe', () => {
  it.each([
    ['revoked sessions', log('user', 'disable', { after: { revoked_sessions: 2 } }), '强制下线 2 个会话'],
    ['no sessions revoked', log('user', 'disable', { after: { revoked_sessions: 0 } }), ''],
    ['folder delete excludes itself from the count', log('folder', 'delete', { before: { folder_count: 3, file_count: 5 } }), '连同 2 个子文件夹、5 个文件'],
    ['empty folder delete', log('folder', 'delete', { before: { folder_count: 1 } }), ''],
    ['reseal', log('archive_item', 'reseal', { before: { page_count: 3 }, after: { page_count: 4 }, added: [1], removed: [], moved: [1, 2] }), '3 页 → 4 页（新增 1、去掉 0、调序 2）'],
    ['plain delete says nothing', log('role', 'delete', { before: { role_name: 'x' } }), ''],
    ['flow reorder', log('image_flow', 'reorder', { flow_name: 'Y', before: { position: 3 }, after: { position: 1 } }), '按钮的先后：第 3 个 → 第 1 个'],
    ['double-layer pdf export', log('export_task', 'create', { after: { export_format: 'pdf_ocr', item_count: 2, page_count: 9 } }), '双层 PDF，2 件 9 页'],
  ])('%s', (_n, l, text) => {
    expect(describeLog(l)).toBe(text)
  })

  it('lists changed fields of other updates, hiding internal keys', () => {
    const l = log('archive_category', 'update', { before: { category_name: 'a', parent_id: 'p' }, after: { category_name: 'b' } })
    expect(describeLog(l)).toMatch(/^改了：[^、]+$/)
  })
})
