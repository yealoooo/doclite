import { describe, expect, it } from 'vitest'

import type { SnapshotItem } from '@/api/types'
import { type Op, OP_CAUTION, SEALS_LOCAL, signedText } from '@/lib/image-edit'

import {
  ACTION_GROUPS,
  DOC_ACTION,
  DOC_FLATTEN,
  docKeep,
  cropText,
  docPartText,
  withDocKeep,
  withDocPart,
  type Action,
  type ActionContext,
  actionBubble,
  actionOffReason,
  actionOn,
  BW_REASON,
  CLIENT_OLD_REASON,
  clientOldSteps,
  colorNote,
  dropIndex,
  dropLine,
  flowBubble,
  flowStepsOf,
  GRAY_REASON,
  lastRejecter,
  listRowsOf,
  moveKey,
  ON_NOTE,
  previousOf,
  rowNote,
  rowValue,
  saveAfterText,
} from './ops-panel-rules'
import type { OpRow } from './ops-rules'

const action = (key: string): Action => ACTION_GROUPS.flatMap((g) => g.actions).find((a) => a.key === key)!
const OK: ActionContext = { bw: false, nonColor: false, colorMode: 'color', models: { available: true }, seals: { available: true }, local: false } as ActionContext

describe('action buttons', () => {
  it.each([
    { key: 'whiten', ctx: { bw: true }, want: BW_REASON },
    { key: 'seal', ctx: { nonColor: true, colorMode: 'gray' as const }, want: GRAY_REASON },
    { key: 'seal_boxes', ctx: { nonColor: true, colorMode: 'bw' as const }, want: BW_REASON },
    { key: 'text_enhance', ctx: { models: null }, want: '正在检查文字检测模型…' },
    { key: 'text_enhance', ctx: { models: { available: false, reason: '缺模型' } }, want: '缺模型' },
    { key: 'seal', ctx: { local: true }, want: SEALS_LOCAL },
    { key: 'seal', ctx: { seals: { available: false, reason: '服务器没有版面模型' } }, want: '服务器没有版面模型' },
    { key: 'grayscale', ctx: { bw: true, nonColor: true }, want: null },
  ])('$key with $ctx is off: $want', ({ key, ctx, want }) => {
    expect(actionOffReason(action(key), { ...OK, ...ctx } as ActionContext)).toBe(want)
  })

  it('every button explains what it does in its bubble', () => {
    for (const a of ACTION_GROUPS.flatMap((g) => g.actions)) expect(a.what, a.key).not.toBe('')
  })

  it('bubbles tag drawing tools, carry cautions and say why a button is off', () => {
    expect(actionBubble(action('crop'), null, false)).toMatchObject({ title: '裁剪', tag: '在图上画' })
    expect(actionBubble(action('seal'), null, false).caution).toBe(OP_CAUTION.seal)
    expect(actionBubble(action('erase'), null, false).caution).toBe(OP_CAUTION.erase)
    expect(actionBubble(action('dewarp'), null, false).caution).toContain('变形')
    expect(actionBubble(action('seal'), BW_REASON, false).off).toBe(BW_REASON)
    expect(actionBubble(action('whiten'), null, true).more).toContain(ON_NOTE)
    expect(actionBubble(action('whiten'), BW_REASON, true).more).not.toContain(ON_NOTE)
  })

  it('a button is on when this edit has a row of its kind; rotating never is', () => {
    const rows: OpRow[] = [
      { key: 1, op: { type: 'rotate', by: 90 } },
      { key: 2, op: { type: 'whiten', level: 'large' } },
      { key: 3, op: { type: 'seal_boxes', add: [] } },
    ]
    expect(['rotate-right', 'whiten', 'seal_boxes', 'seal', 'crop'].map((k) => actionOn(action(k), rows))).toEqual([false, true, true, false, false])
  })

  it('flow bubbles show the steps, and say so while a flow is being edited', () => {
    expect(flowBubble('清理背景', '一次做：去噪\n测不出的跳过', false)).toMatchObject({ what: '一次做：去噪', more: '测不出的跳过', off: undefined })
    expect(flowBubble('清理背景', '一次做：去噪', true).off).toBe('正在改流程')
  })

  it('lists the buttons the original colors rule out, without the frame tools', () => {
    expect(colorNote(false, false)).toBe('')
    expect(colorNote(true, true)).toBe('黑白图：去书脊阴影、去底色、锐化、印章增强、文字增强做不了')
    expect(colorNote(false, true)).toBe('灰度图：印章增强做不了')
  })
})

describe('flow steps', () => {
  const unknown = { type: 'future_op' } as unknown as Op

  it('mark steps the buttons cannot do and split brightness and contrast into one group', () => {
    const steps = flowStepsOf([{ type: 'whiten', level: 'medium' }, { type: 'adjust', brightness: 5, contrast: 5 }, unknown], (a) => (a.noBw ? BW_REASON : null))
    expect(steps.map((s) => [s.op.type, s.off, s.group, s.slot])).toEqual([
      ['whiten', BW_REASON, 0, undefined],
      ['adjust', null, 1, 'brightness'],
      ['adjust', null, 1, 'contrast'],
      ['future_op', CLIENT_OLD_REASON, 2, undefined],
    ])
  })

  it('find the steps this client has no button for', () => {
    expect(clientOldSteps([{ type: 'grayscale' }, unknown])).toEqual([unknown])
  })
})

describe('rows while editing a flow', () => {
  const rows: OpRow[] = [
    { key: 1, op: { type: 'grayscale' } },
    { key: 2, op: { type: 'orient' } },
    { key: 3, op: { type: 'erase', boxes: [] } },
    { key: 4, op: { type: 'despeckle', level: 'small' } },
    { key: 5, op: { type: 'holes' } },
  ]

  it('put geometry first in their order and the rest in engine order, manual last', () => {
    expect(listRowsOf(rows, true).map((x) => x.r.key)).toEqual([2, 5, 4, 1, 3])
    expect(listRowsOf(rows, false).map((x) => x.i)).toEqual([0, 1, 2, 3, 4])
  })

  it.each([
    { name: 'down one', key: 1, to: 1, want: [2, 1, 3] },
    { name: 'to the top', key: 3, to: 0, want: [3, 1, 2] },
    { name: 'out of range', key: 1, to: 3, want: null },
    { name: 'in place', key: 2, to: 1, want: null },
  ])('move a key $name', ({ key, to, want }) => {
    expect(moveKey([1, 2, 3], key, to)).toEqual(want)
  })

  it('drop below itself lands one place earlier', () => {
    expect(dropIndex(0, 2)).toBe(1)
    expect(dropIndex(2, 0)).toBe(0)
  })

  it.each([
    { name: 'no drag', drag: null, before: 0, key: 1, want: null },
    { name: 'in place', drag: 1, before: 1, key: 2, want: null },
    { name: 'above a row', drag: 3, before: 0, key: 1, want: 'top' },
    { name: 'after the last', drag: 1, before: 3, key: 3, want: 'bottom' },
  ])('drop line: $name', ({ drag, before, key, want }) => {
    expect(dropLine([1, 2, 3], key, drag, before)).toBe(want)
  })
})

describe('row text', () => {
  it.each([
    { name: 'seal found nothing', op: { type: 'seal', level: 'medium' } as Op, status: 'nothing' as const, editing: false, want: '这一页没找到章' },
    { name: 'auto op found nothing', op: { type: 'holes' } as Op, status: 'nothing' as const, editing: false, want: '这一页没有' },
    { name: 'cannot be measured', op: { type: 'seal', level: 'medium' } as Op, status: 'unavailable' as const, editing: false, want: '这一页测不了：断网' },
    { name: 'manual row in a flow', op: { type: 'erase', boxes: [] } as Op, status: 'applied' as const, editing: true, want: '不存进流程' },
    { name: 'applied', op: { type: 'holes' } as Op, status: 'applied' as const, editing: true, want: '' },
  ])('note: $name', ({ op, status, editing, want }) => {
    expect(rowNote(op, status, '断网', editing)).toBe(want)
  })

  it('values show the slider value and box counts', () => {
    expect(rowValue({ key: 1, op: { type: 'adjust', brightness: 5, contrast: -3 }, slot: 'contrast' })).toBe(signedText(-3))
    expect(rowValue({ key: 1, op: { type: 'photo_boxes', add: [{ x: 0, y: 0, w: 1, h: 1 }], remove: [] } })).toBe('加 1 个')
  })
})

describe('save consequences and versions', () => {
  const snap = (id: string, review?: { result: 'rejected' | 'approved'; reviewed_at: string; reviewer_name: string }) => ({ snapshot_id: id, review }) as unknown as SnapshotItem
  const list = [snap('a', { result: 'rejected', reviewed_at: '2026-01-01', reviewer_name: '甲' }), snap('b', { result: 'rejected', reviewed_at: '2026-02-01', reviewer_name: '乙' }), snap('c')]

  it('say who reviews again and that a locked item gets marked', () => {
    const f = { file_id: 'f', file_name: 'x', review_status: 'rejected' as const, review_round: 2 }
    expect(saveAfterText(f, '乙', { item_status: 'locked' } as never)).toEqual(['保存后回到 乙 那里重新审核（第 3 轮）', '件上会标"锁定后有新版本"'])
    expect(saveAfterText({ ...f, review_status: 'approved' as never }, null, null)).toEqual([])
    expect(saveAfterText(null, null, null)).toEqual([])
  })

  it('name the latest reviewer who rejected it', () => {
    expect(lastRejecter(list)).toBe('乙')
    expect(lastRejecter(null)).toBeNull()
  })

  it('find the version before', () => {
    expect(previousOf(list, 'c')?.snapshot_id).toBe('b')
    expect(previousOf(list, 'a')).toBeNull()
  })
})

describe('one-click and fine adjust', () => {
  it('turning a one-click step off and on keeps the skip list in checklist order', () => {
    let op: Op = { type: 'doc', flatten: 30 }
    op = withDocPart(op, 'crop', false)
    op = withDocPart(op, 'orient', false)
    expect(op).toEqual({ type: 'doc', flatten: 30, skip: ['orient', 'crop'] })
    op = withDocPart(withDocPart(op, 'orient', true), 'crop', true)
    expect(op).toEqual({ type: 'doc', flatten: 30 })
    expect(withDocKeep(op, 70)).toEqual({ type: 'doc', flatten: 30 })
    expect(withDocKeep(op, 100)).toEqual({ type: 'doc', flatten: 0 })
  })

  it('says how much was cropped in mm when the image has a DPI, else pixels', () => {
    const p = { full_width: 2480, full_height: 3508, dpi: 300 } as Parameters<typeof cropText>[1]
    expect(cropText({ x: 106, y: 35, w: 2480 - 106 - 71, h: 3508 - 35 }, p)).toBe('裁掉上 3、左 9、右 6 mm')
    expect(cropText({ x: 10, y: 0, w: 2470, h: 3508 }, { ...p, dpi: null })).toBe('裁掉左 10 像素')
    expect(cropText({ x: 0, y: 0, w: 2480, h: 3508 }, p)).toBe('纸边就是图边，没裁')
  })

  it('writes what each one-click step did, greyed when it found nothing', () => {
    const crop = () => '裁掉上 3 mm'
    expect(docPartText('orient', { name: 'orient', status: 'applied', value: 90 }, crop)).toEqual({ text: '转了 90°', none: false })
    expect(docPartText('orient', { name: 'orient', status: 'nothing', value: null }, crop).none).toBe(true)
    expect(docPartText('deskew', { name: 'deskew', status: 'applied', value: -1.24 }, crop).text).toBe('纠了 1.2°')
    expect(docPartText('crop', { name: 'crop', status: 'applied', value: null }, crop).text).toBe('裁掉上 3 mm')
    expect(docPartText('holes', undefined, crop)).toEqual({ text: '点"应用"后显示', none: true })
  })

  it('background keep is 100 minus the flatten strength, default from the engine', () => {
    expect(docKeep({ type: 'doc' })).toBe(100 - DOC_FLATTEN)
    expect(docKeep({ type: 'doc', flatten: 0 })).toBe(100)
    expect(docKeep({ type: 'doc', flatten: 80 })).toBe(20)
    expect(docKeep(undefined)).toBe(100 - DOC_FLATTEN)
  })

  it('a flow may hold the one-click step', () => {
    expect(flowStepsOf([DOC_ACTION.op!], () => null)[0]!.off).toBeNull()
    expect(clientOldSteps([{ type: 'doc' }])).toEqual([])
  })
})
