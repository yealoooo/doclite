import { describe, expect, it } from 'vitest'

import type { SnapshotItem } from '@/api/types'
import { type Op, OP_CAUTION, type OpResult } from '@/lib/image-edit'

import {
  ACTION_GROUPS,
  DOC_ACTION,
  DOC_FLATTEN,
  docKeep,
  cropText,
  docBubble,
  docPartText,
  panelItems,
  rowBubble,
  rowCaution,
  rowDim,
  withDocKeep,
  type Action,
  type ActionContext,
  actionBubble,
  actionOffReason,
  actionOn,
  BW_REASON,
  CLIENT_OLD_REASON,
  clientOldSteps,
  flowBubble,
  flowStepsOf,
  GRAY_REASON,
  lastRejecter,
  listRowsOf,
  ON_NOTE,
  parseKeep,
  previousOf,
  rowNote,
  rowValue,
  saveAfterText,
} from './ops-panel-rules'
import type { OpRow } from './ops-rules'

const action = (key: string): Action => ACTION_GROUPS.flatMap((g) => g.actions).find((a) => a.key === key)!
const OK: ActionContext = { bw: false, nonColor: false, colorMode: 'color', models: { available: true }, seals: { available: true } } as ActionContext

describe('action buttons', () => {
  it.each([
    { key: 'whiten', ctx: { bw: true }, want: BW_REASON },
    { key: 'seal', ctx: { nonColor: true, colorMode: 'gray' as const }, want: GRAY_REASON },
    { key: 'seal_boxes', ctx: { nonColor: true, colorMode: 'bw' as const }, want: BW_REASON },
    { key: 'text_enhance', ctx: { models: null }, want: '正在检查文字检测模型…' },
    { key: 'text_enhance', ctx: { models: { available: false, reason: '缺模型' } }, want: '缺模型' },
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

  it('the slider tools are on once their row is in the list, even before it is dragged', () => {
    const rows: OpRow[] = [{ key: 1, op: { type: 'adjust', brightness: 0, contrast: 4 }, slot: 'contrast' }]
    expect(actionOn(action('adjust'), rows)).toBe(true)
    expect(actionOn(action('angle'), rows)).toBe(false)
    expect(actionOn(action('angle'), rows, new Set(['angle']))).toBe(true)
  })

  it('the board has three per row of every tool, the sliders included', () => {
    const keys = ACTION_GROUPS.flatMap((g) => g.actions.map((a) => a.key))
    expect(keys).toContain('angle')
    expect(keys).toContain('adjust')
    expect(new Set(keys).size).toBe(keys.length)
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

  it('values show photo and seal box edits; slider values are on the sliders', () => {
    expect(rowValue({ key: 1, op: { type: 'adjust', brightness: 5, contrast: -3 }, slot: 'contrast' })).toBe('')
    expect(rowValue({ key: 1, op: { type: 'photo_boxes', add: [{ x: 0, y: 0, w: 1, h: 1 }], remove: [] } })).toBe('加 1 个')
  })

  it('cautions are dots with the text in the bubble; rows that did nothing are grey', () => {
    expect(rowCaution({ type: 'dewarp' })).toContain('变形')
    expect(rowCaution({ type: 'sharpen', level: 'medium' })).toBe(OP_CAUTION.sharpen)
    expect(rowCaution({ type: 'holes' })).toBeUndefined()
    expect(rowDim('nothing')).toBe(true)
    expect(rowDim('applied')).toBe(false)
    const b = rowBubble({ key: 1, op: { type: 'seal', level: 'medium' } }, '这一页没找到章', '章框 0 个')
    expect(b).toMatchObject({ title: '印章增强', more: '这一页没找到章\n章框 0 个', caution: OP_CAUTION.seal })
  })
})

describe('the list of what this page had done', () => {
  const B = (key: number, v: number): OpRow => ({ key, op: { type: 'adjust', brightness: v, contrast: 0 }, slot: 'brightness' })
  const C = (key: number, v: number): OpRow => ({ key, op: { type: 'adjust', brightness: 0, contrast: v }, slot: 'contrast' })

  it('merges page brightness and contrast into one item where the first one was', () => {
    const rows: OpRow[] = [B(1, 5), { key: 2, op: { type: 'grayscale' } }, C(3, 4), { key: 4, op: { type: 'deskew_by', angle: 1 } }]
    const items = panelItems(rows, false, new Set())
    expect(items.map((x) => x.kind)).toEqual(['adjust', 'op', 'angle'])
    expect(items[0]).toMatchObject({ kind: 'adjust', parts: [rows[0], rows[2]] })
    expect(items[2]).toMatchObject({ kind: 'angle', r: rows[3], i: 3 })
  })

  it('shows the chosen sliders that were not dragged yet at the end', () => {
    const rows: OpRow[] = [{ key: 2, op: { type: 'grayscale' } }]
    expect(panelItems(rows, false, new Set(['angle', 'adjust'])).map((x) => x.kind)).toEqual(['op', 'adjust', 'angle'])
    expect(panelItems([B(1, 5)], false, new Set(['adjust'])).map((x) => x.kind)).toEqual(['adjust'])
    expect(panelItems([], false, new Set())).toEqual([])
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

describe('one-click', () => {
  it('changes the background keep', () => {
    const op: Op = { type: 'doc', flatten: 30 }
    expect(withDocKeep(op, 70)).toEqual({ type: 'doc', flatten: 30 })
    expect(withDocKeep(op, 100)).toEqual({ type: 'doc', flatten: 0 })
  })

  it('says how much was cropped in mm when the image has a DPI, else pixels', () => {
    const p = { full_width: 2480, full_height: 3508, dpi: 300 } as Parameters<typeof cropText>[1]
    expect(cropText({ x: 106, y: 35, w: 2480 - 106 - 71, h: 3508 - 35 }, p)).toBe('裁掉上 3、左 9、右 6 mm')
    expect(cropText({ x: 10, y: 0, w: 2470, h: 3508 }, { ...p, dpi: null })).toBe('裁掉左 10 像素')
    expect(cropText({ x: 0, y: 0, w: 2480, h: 3508 }, p)).toBe('纸边就是图边，没裁')
  })

  it('writes what each one-click step did, none when it found nothing', () => {
    const crop = () => '裁掉上 3 mm'
    expect(docPartText('orient', { name: 'orient', status: 'applied', value: 90 }, crop)).toEqual({ text: '转了 90°', none: false })
    expect(docPartText('orient', { name: 'orient', status: 'nothing', value: null }, crop).none).toBe(true)
    expect(docPartText('deskew', { name: 'deskew', status: 'applied', value: -1.24 }, crop).text).toBe('纠了 1.2°')
    expect(docPartText('crop', { name: 'crop', status: 'applied', value: null }, crop).text).toBe('裁掉上 3 mm')
    expect(docPartText('holes', undefined, crop).none).toBe(true)
  })

  it('the one-click bubble lists what was done and what was not', () => {
    const crop = () => '裁掉上 3 mm'
    const parts = [
      { name: 'orient', status: 'applied', value: 90 },
      { name: 'deskew', status: 'applied', value: 1.2 },
      { name: 'crop', status: 'applied', value: null },
      { name: 'edge', status: 'nothing', value: null },
      { name: 'holes', status: 'nothing', value: null },
      { name: 'spine', status: 'applied', value: null },
      { name: 'flatten', status: 'nothing', value: null },
    ] as NonNullable<OpResult['parts']>
    const b = docBubble({ type: 'doc', skip: ['spine'] }, { status: 'applied', value: null, parts }, crop)
    expect(b.what).toBe('做了：摆正：转了 90°；纠斜：纠了 1.2°；裁边：裁掉上 3 mm')
    expect(b.more).toContain('去装订孔（没有）')
    expect(b.more).toContain('去书脊阴影（关掉了）')
    expect(b.more).toContain('背景平滑')
    expect(docBubble({ type: 'doc' }, null, crop).what).toBe(DOC_ACTION.what)
  })

  it.each([
    { raw: '40', want: 40 },
    { raw: '0', want: 0 },
    { raw: '100', want: 100 },
    { raw: '101', want: 100 - DOC_FLATTEN },
    { raw: '-5', want: 100 - DOC_FLATTEN },
    { raw: '12.5', want: 100 - DOC_FLATTEN },
    { raw: '', want: 100 - DOC_FLATTEN },
    { raw: 'abc', want: 100 - DOC_FLATTEN },
    { raw: null, want: 100 - DOC_FLATTEN },
  ])('remembered background keep $raw reads as $want', ({ raw, want }) => {
    expect(parseKeep(raw)).toBe(want)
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
