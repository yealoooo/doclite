import { describe, expect, it } from 'vitest'

import { SseParser } from './sse'

function feed(...chunks: string[]) {
  const p = new SseParser()
  return chunks.flatMap((c) => p.push(c))
}

describe('SseParser', () => {
  it.each([
    ['LF', 'event: a\ndata: x\n\n'],
    ['CRLF', 'event: a\r\ndata: x\r\n\r\n'],
    ['CR', 'event: a\rdata: x\r\r'],
  ])('dispatches on a blank line with %s line ends', (_name, text) => {
    expect(feed(text)).toEqual([{ event: 'a', data: 'x', id: '' }])
  })

  it('treats CRLF split across chunks as one line end', () => {
    expect(feed('data: x\r', '\n', '\r', '\n')).toEqual([{ event: 'message', data: 'x', id: '' }])
    // 拆开的 \r\n 后面紧跟着空行（\r\n）：仍然只是一个事件，不多派发、不丢。
    expect(feed('data: a\r', '\n\r\ndata: b\n\n')).toEqual([
      { event: 'message', data: 'a', id: '' },
      { event: 'message', data: 'b', id: '' },
    ])
  })

  it('keeps the CR marker across empty chunks', () => {
    expect(feed('data: x\r', '', '\n\n')).toEqual([{ event: 'message', data: 'x', id: '' }])
  })

  it('joins multi-line data, strips one leading space, drops the BOM', () => {
    expect(feed('﻿data:  a\ndata:b\n\n')).toEqual([{ event: 'message', data: ' a\nb', id: '' }])
  })

  it('ignores comments, unknown fields, retry and empty data', () => {
    expect(feed(': keepalive\n\nretry: 10\nfoo: bar\n\nevent: x\n\n')).toEqual([])
  })

  it('keeps the last id across events and ignores ids with NUL', () => {
    expect(feed('id: 1\ndata: a\n\nid: 2\0\ndata: b\n\n')).toEqual([
      { event: 'message', data: 'a', id: '1' },
      { event: 'message', data: 'b', id: '1' },
    ])
  })

  it('resets the event type after each dispatch', () => {
    expect(feed('event: a\ndata: 1\n\ndata: 2\n\n').map((e) => e.event)).toEqual(['a', 'message'])
  })

  it('drops a half event left at the end of the stream', () => {
    expect(feed('data: a\n\ndata: b\n')).toHaveLength(1)
  })

  it('handles events split mid-field', () => {
    expect(feed('ev', 'ent: a\nda', 'ta: x', '\n', '\n')).toEqual([{ event: 'a', data: 'x', id: '' }])
  })
})
