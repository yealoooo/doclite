import { describe, expect, it } from 'vitest'

import type { ViewerStatus } from '@/components/viewer/ImageViewer.vue'

import { actionHint, canAct, type CompareState, compareNotSide, type GateInput, nextPendingAfter, type Seen, seenOf } from './review-gate'

describe('seenOf', () => {
  it.each<[ViewerStatus['phase'], ViewerStatus['cover'], Seen]>([
    ['ready', 'none', 'original'],
    ['too_large', 'loaded', 'cover'],
    ['unsupported', 'failed', 'none'],
    ['failed', 'loaded', 'cover-confirm'],
    ['failed', 'loading', 'none'],
    ['loading', 'loaded', 'loading'],
  ])('%s with cover %s → %s', (phase, cover, seen) => {
    expect(seenOf({ phase, cover })).toBe(seen)
  })

  it('treats a missing status as loading', () => {
    expect(seenOf(null)).toBe('loading')
  })
})

const NO_COMPARE: CompareState = { sides: null, rich: false, mode: 'side', showing: 'right' }
const base: GateInput = { item: { status: 'open' }, busy: false, info: { snapshot_id: 'cur' }, compare: NO_COMPARE, seen: 'original' }
const gate = (over: Partial<GateInput>, compare: Partial<CompareState> = {}): GateInput => ({ ...base, ...over, compare: { ...NO_COMPARE, ...compare } })

describe('review gate', () => {
  it.each<{ name: string; g: GateInput; can: boolean; hint: string | null; warn?: boolean }>([
    { name: 'original shown', g: base, can: true, hint: null },
    { name: 'only the cover, original too large', g: gate({ seen: 'cover' }), can: true, hint: null },
    { name: 'only the cover after a failure (confirm first)', g: gate({ seen: 'cover-confirm' }), can: true, hint: null },
    { name: 'still loading', g: gate({ seen: 'loading' }), can: false, hint: '原图加载中' },
    { name: 'nothing shown', g: gate({ seen: 'none' }), can: false, hint: '没看到这一版，不能审', warn: true },
    { name: 'already reviewed', g: gate({ item: { status: 'done' } }), can: false, hint: null },
    { name: 'request in flight', g: gate({ busy: true }), can: false, hint: '正在提交…' },
    { name: 'no image info yet', g: gate({ info: undefined }), can: false, hint: null },
    { name: 'side by side, current on the right', g: gate({}, { sides: ['old', 'cur'] }), can: true, hint: null },
    { name: 'old compare without current', g: gate({}, { sides: ['cur', 'old'] }), can: false, hint: '右边不是当前版本，退出对比再审', warn: true },
    { name: 'rich compare with current on the left', g: gate({}, { sides: ['cur', 'old'], rich: true }), can: true, hint: null },
    { name: 'rich compare without current', g: gate({}, { sides: ['a', 'b'], rich: true }), can: false, hint: '当前版不在对比里：把一边选成当前版，或退出对比再审', warn: true },
    { name: 'toggle showing the old side', g: gate({}, { sides: ['old', 'cur'], mode: 'toggle', showing: 'left' }), can: false, hint: '正在看上一轮，切回当前版本再审', warn: true },
  ])('$name', ({ g, can, hint, warn }) => {
    expect(canAct(g)).toBe(can)
    const h = actionHint(g)
    expect(h?.text ?? null).toBe(hint)
    expect(!!h?.warn).toBe(!!warn)
  })

  it('asks to switch back to side by side only in the rich compare', () => {
    expect(compareNotSide({ sides: ['a', 'b'], rich: true, mode: 'onion', showing: 'right' })).toBe(true)
    expect(compareNotSide({ sides: ['a', 'b'], rich: true, mode: 'side', showing: 'right' })).toBe(false)
    expect(compareNotSide({ sides: ['a', 'b'], rich: false, mode: 'toggle', showing: 'right' })).toBe(false)
  })
})

describe('nextPendingAfter', () => {
  const rows = (s: string) => [...s].map((c, i) => ({ file_id: `f${i}`, status: c === 'o' ? 'open' : 'done' }) as const)
  const none = new Set<string>()

  it.each([
    { name: 'next open after the current one', list: 'ooxo', at: 1, more: false, busy: none, want: 'f3' },
    { name: 'wraps to skipped ones when everything is loaded', list: 'oxxx', at: 2, more: false, busy: none, want: 'f0' },
    { name: 'never itself', list: 'xoxx', at: 1, more: false, busy: none, want: null },
    { name: 'does not wrap while more pages are unloaded', list: 'oxxx', at: 2, more: true, busy: none, want: null },
    { name: 'skips files with a request in flight', list: 'xooo', at: 0, more: false, busy: new Set(['f1']), want: 'f2' },
  ])('$name', ({ list, at, more, busy, want }) => {
    expect(nextPendingAfter(rows(list), at, more, busy)).toBe(want)
  })
})
