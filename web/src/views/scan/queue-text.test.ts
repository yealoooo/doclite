import { describe, expect, it } from 'vitest'

import type { QueueItem } from '@/lib/scan-queue'

import { duplicateOf, errorText, progressPercent, statusText } from '@/views/scan/queue-text'

const item = (q: Partial<QueueItem>) =>
  ({ status: 'queued', attempts: 0, next_attempt_at: null, error_code: null, error_message: null, warnings: [], duplicate_of: null, ...q }) as QueueItem

describe('queue item status', () => {
  const NOW = 1_000_000

  it.each([
    ['plain queued', item({}), '排队'],
    ['retry later', item({ attempts: 2, next_attempt_at: NOW + 4500 }), '第 2 次失败，5 秒后重试'],
    ['retry due', item({ attempts: 1, next_attempt_at: NOW - 1 }), '第 1 次失败，正在重试'],
    ['waiting on a locked file', item({ status: 'waiting', error_code: 'file_locked' }), '等待写入完成 · 文件被其他程序占用'],
    ['uploading without progress', item({ status: 'uploading' }), '准备上传（预检、生成封面）'],
    ['failed with server message', item({ status: 'failed', error_code: 'x', error_message: '服务器说的' }), '服务器说的'],
    ['failed with local code', item({ status: 'failed', error_code: 'network' }), '连不上服务器'],
  ])('%s', (_n, q, text) => {
    expect(statusText(q, null, NOW)).toBe(text)
  })

  it('errorText passes unknown codes through and has a default', () => {
    expect(errorText({ error_code: 'weird', error_message: null })).toBe('weird')
    expect(errorText({ error_code: null, error_message: null })).toBe('失败')
  })

  it.each([
    ['done', item({ status: 'done' }), null, 100],
    ['duplicate', item({ status: 'duplicate' }), null, 100],
    ['uploading half', item({ status: 'uploading' }), { id: 1, sent: 50, size: 100 }, 50],
    ['uploading zero size', item({ status: 'uploading' }), { id: 1, sent: 50, size: 0 }, 0],
    ['over-reported', item({ status: 'uploading' }), { id: 1, sent: 150, size: 100 }, 100],
    ['queued', item({}), { id: 1, sent: 50, size: 100 }, 0],
  ])('progressPercent %s', (_n, q, p, pct) => {
    expect(progressPercent(q, p)).toBe(pct)
  })

  it('duplicateOf joins the folder path and name', () => {
    expect(duplicateOf(item({ duplicate_of: { folder_path: 'P/盒 1/', file_name: 'a.jpg' } }))).toBe('P/盒 1/a.jpg')
    expect(duplicateOf(item({ duplicate_of: { file_name: 'a.jpg' } }))).toBe('a.jpg')
    expect(duplicateOf(item({ duplicate_of: { folder_path: 'P' } }))).toBeNull()
  })
})
