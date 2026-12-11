import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Op, OpsPreview, OpStatus } from '@/lib/image-edit'
import { shell } from '@/test/wails'
import { toast } from '@/test/toast'

import type { FlowStep } from './ops-rules'
import { useOpsEditor } from './useOpsEditor'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/lib/wails', () => import('@/test/wails'))

/** 这些类型的操作在这张图上的结果（没写的都是 applied）。 */
let outcome: Partial<Record<Op['type'], OpStatus>> = {}

/** 几种操作写的参数项不叫它自己的名字（同壳的合成）。 */
const SETTING: Partial<Record<Op['type'], string>> = { holes: 'erase', orient: 'rotate', rotate: 'rotate', crop_auto: 'crop' }

/** 假的预览：每个 applied 的操作写进它的参数项（同一项后面的覆盖前面的）。 */
function fakePreview(ops: Op[]): OpsPreview {
  const settings: Record<string, unknown> = {}
  const results = ops.map((op) => {
    const status = outcome[op.type] ?? 'applied'
    if (status === 'applied') settings[SETTING[op.type] ?? op.type] = op
    return { status, value: null }
  })
  const preview = { url: 'x', width: 100, height: 100, full_width: 1000, full_height: 1000, output_width: 1000, output_height: 1000, format: 'jpeg', color_mode: 'color', dpi: 300 } as const
  return { version_no: 1, snapshot_id: 's', changed: ops.length > 0, settings_before: {}, settings_after: settings, results, preview }
}

/** 发给壳的最后一次预览的操作类型。 */
function lastPreviewTypes(): string[] {
  const all = shell.argsOf('imageops_preview')
  return (all[all.length - 1]!.ops as Op[]).map((o) => o.type)
}

const GRAY: Op = { type: 'grayscale' }
const ORIENT: Op = { type: 'orient' }
const HOLES: Op = { type: 'holes' }

async function opened(opts: { keepNothing?: boolean } = {}) {
  const ed = useOpsEditor(opts)
  await ed.open({ fileId: 'f1' })
  expect(ed.ready.value).toBe(true)
  return ed
}

const types = (ed: ReturnType<typeof useOpsEditor>) => ed.rows.value.map((r) => r.op.type)
const settle = () => vi.advanceTimersByTimeAsync(500)

beforeEach(() => {
  vi.useFakeTimers()
  shell.reset()
  outcome = {}
  shell.handle('imageops_preview', (args) => fakePreview(args.ops as Op[]))
})
afterEach(() => vi.useRealTimers())

describe('act', () => {
  it('records an applied op and shows its preview', async () => {
    const ed = await opened()
    await expect(ed.act(GRAY)).resolves.toBe(true)
    expect(types(ed)).toEqual(['grayscale'])
    expect(ed.stale.value).toBe(false)
    expect(ed.canUndo.value).toBe(true)
  })

  it.each([
    { name: 'auto op found nothing', status: 'nothing' as const },
    { name: 'not applicable to this image', status: 'not_applicable' as const },
    { name: 'cannot be measured', status: 'unavailable' as const },
  ])('skips with a toast when $name', async ({ status }) => {
    const ed = await opened()
    outcome = { orient: status }
    await expect(ed.act(ORIENT)).resolves.toBe(false)
    expect(ed.rows.value).toEqual([])
    expect(toast.info).toHaveBeenCalledOnce()
  })

  it('skips when the settings would not change', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    await expect(ed.act(GRAY)).resolves.toBe(false)
    expect(types(ed)).toEqual(['grayscale'])
    expect(toast.info).toHaveBeenCalledWith('灰度：已经是这样了', expect.anything())
  })

  it('keepNothing records a found-nothing row once (batch use)', async () => {
    const ed = await opened({ keepNothing: true })
    outcome = { orient: 'nothing' }
    await expect(ed.act(ORIENT)).resolves.toBe(true)
    await expect(ed.act(ORIENT)).resolves.toBe(false)
    expect(types(ed)).toEqual(['orient'])
    expect(ed.rowStatus(0)).toBe('nothing')
  })

  it('does nothing before the image is open', async () => {
    const ed = useOpsEditor()
    await expect(ed.act(GRAY)).resolves.toBe(false)
    expect(shell.calls).toEqual([])
  })
})

describe('sliders', () => {
  it('keep one row each, one undo step per release; zero removes the row', async () => {
    const ed = await opened()
    ed.setSlider('brightness', 10)
    ed.setSlider('brightness', 20)
    ed.setSlider('contrast', 5)
    expect(ed.rows.value.map((r) => r.slot)).toEqual(['brightness', 'contrast'])
    expect(ed.sliderValue('brightness')).toBe(20)
    ed.setSlider('brightness', 0)
    expect(ed.rows.value.map((r) => r.slot)).toEqual(['contrast'])
    ed.undo()
    expect(ed.sliderValue('brightness')).toBe(20)
    ed.undo()
    ed.undo()
    expect(ed.sliderValue('brightness')).toBe(10)
    ed.undo()
    expect(ed.rows.value).toEqual([])
  })

  it('compute on release and mark the row being computed', async () => {
    const ed = await opened()
    const before = shell.calls.length
    ed.setSlider('angle', 1.23)
    expect(ed.stale.value).toBe(true)
    expect(ed.changing.value).toBe(ed.rows.value[0]!.key)
    await settle()
    expect(shell.calls.length).toBe(before + 1)
    expect(ed.stale.value).toBe(false)
    expect(lastPreviewTypes()).toEqual(['deskew_by'])
  })
})

describe('changes compute right away', () => {
  it('a level change computes the new list', async () => {
    const ed = await opened()
    await ed.act({ type: 'despeckle', level: 'medium' })
    const before = shell.calls.length
    ed.updateRow(ed.rows.value[0]!.key, { type: 'despeckle', level: 'large' })
    await settle()
    expect(shell.calls.length).toBe(before + 1)
    expect(shell.argsOf('imageops_preview').at(-1)!.ops).toEqual([{ type: 'despeckle', level: 'large' }])
    expect(ed.stale.value).toBe(false)
  })

  it('changes made while computing only compute the latest', async () => {
    const ed = await opened()
    await ed.act({ type: 'despeckle', level: 'medium' })
    // 每次预览要 100 ms：第一次在算的时候又改了两次。
    shell.handle('imageops_preview', (args) => new Promise((ok) => setTimeout(() => ok(fakePreview(args.ops as Op[])), 100)))
    const before = shell.argsOf('imageops_preview').length
    const key = ed.rows.value[0]!.key
    ed.updateRow(key, { type: 'despeckle', level: 'small' })
    await vi.advanceTimersByTimeAsync(10)
    ed.updateRow(key, { type: 'despeckle', level: 'medium' })
    ed.updateRow(key, { type: 'despeckle', level: 'large' })
    await settle()
    const levels = shell
      .argsOf('imageops_preview')
      .slice(before)
      .map((a) => (a.ops as { level: string }[])[0]!.level)
    expect(levels).toEqual(['small', 'large'])
    expect(ed.stale.value).toBe(false)
    expect(ed.rowStatus(0)).toBe('applied')
  })

  it('removing rows and resetting compute right away', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    await ed.act(HOLES)
    ed.removeRows([ed.rows.value[0]!.key])
    await settle()
    expect(lastPreviewTypes()).toEqual(['holes'])
    ed.resetAll()
    await settle()
    expect(lastPreviewTypes()).toEqual([])
    expect(ed.stale.value).toBe(false)
  })

  it('keeps the results of unchanged rows while computing', async () => {
    const ed = await opened({ keepNothing: true })
    outcome = { orient: 'nothing' }
    await ed.act(ORIENT)
    await ed.act(HOLES)
    ed.updateRow(ed.rows.value[1]!.key, GRAY)
    expect(ed.stale.value).toBe(true)
    expect(ed.rowStatus(0)).toBe('nothing')
    expect(ed.rowStatus(1)).toBeNull()
    await settle()
    expect(ed.rowStatus(1)).toBe('applied')
  })

  it('a frame waits for the latest preview before drawing', async () => {
    const ed = await opened()
    ed.setSlider('brightness', 10)
    const p = ed.startFrame('crop')
    expect(ed.frame.value).toBeNull()
    await settle()
    await p
    expect(ed.frame.value).toBe('crop')
    expect(ed.stale.value).toBe(false)
  })
})

describe('adjust crop', () => {
  it('replaces the adjusted crop instead of adding another', async () => {
    const ed = await opened()
    await ed.startRecrop()
    expect(ed.frame.value).toBe('crop')
    await ed.confirmFrame()
    expect(types(ed)).toEqual(['crop'])
    await ed.startRecrop()
    ed.cropRect.value = { x: 10, y: 10, w: 50, h: 50 }
    await ed.confirmFrame()
    await settle()
    expect(types(ed)).toEqual(['crop'])
    expect(ed.rows.value[0]!.op).toMatchObject({ type: 'crop', whole: true, x: 100, w: 500 })
    expect(ed.stale.value).toBe(false)
  })
})

describe('frames on a row', () => {
  it('changing an erase range replaces that row\'s boxes', async () => {
    const ed = await opened()
    await ed.act({ type: 'erase', boxes: [{ x: 0, y: 0, w: 100, h: 100 }] })
    await ed.startEraseEdit(ed.rows.value[0]!.key)
    expect(ed.frame.value).toBe('erase')
    expect(ed.frameBoxes.value).toHaveLength(1)
    ed.addBox({ x: 50, y: 50, w: 10, h: 10 })
    await ed.confirmFrame()
    await settle()
    expect(types(ed)).toEqual(['erase'])
    expect(ed.rows.value[0]!.op).toMatchObject({ type: 'erase', boxes: [{ x: 0, y: 0, w: 100, h: 100 }, { x: 500, y: 500, w: 100, h: 100 }] })
  })

  it('area on the page brightness and contrast makes one row with both values, and back', async () => {
    const ed = await opened()
    ed.setSlider('brightness', 10)
    ed.setSlider('contrast', 5)
    await settle()
    await ed.startAreaFrame(ed.rows.value[0]!.key)
    ed.addBox({ x: 10, y: 10, w: 10, h: 10 })
    await ed.confirmFrame()
    expect(ed.rows.value.map((r) => r.op)).toEqual([{ type: 'adjust', brightness: 10, contrast: 5, boxes: [{ x: 100, y: 100, w: 100, h: 100 }] }])
    ed.setPageScope(ed.rows.value[0]!.key)
    expect(ed.rows.value.map((r) => r.slot)).toEqual(['brightness', 'contrast'])
    expect(ed.sliderValue('contrast')).toBe(5)
  })
})

describe('undo and redo', () => {
  it('walk the history, compute right away, and a new change clears redo', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    await ed.act(HOLES)
    ed.undo()
    expect(types(ed)).toEqual(['grayscale'])
    await settle()
    expect(lastPreviewTypes()).toEqual(['grayscale'])
    ed.redo()
    expect(types(ed)).toEqual(['grayscale', 'holes'])
    await settle()
    expect(lastPreviewTypes()).toEqual(['grayscale', 'holes'])
    ed.undo()
    ed.removeRows([ed.rows.value[0]!.key])
    expect(ed.rows.value).toEqual([])
    expect(ed.canRedo.value).toBe(false)
    await settle()
    expect(lastPreviewTypes()).toEqual([])
  })
})

describe('applyFlow', () => {
  const step = (op: Op, off: string | null = null): FlowStep => ({ op, off })

  it('adds only the steps that do something, as one undo step', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    outcome = { orient: 'nothing' }
    await expect(ed.applyFlow('清理', [step(GRAY), step(ORIENT), step(HOLES), step({ type: 'sharpen', level: 'medium' }, '黑白图做不了')])).resolves.toBe(true)
    expect(types(ed)).toEqual(['grayscale', 'holes'])
    expect(toast.info).toHaveBeenLastCalledWith(expect.stringMatching(/^清理：做了 1 步；没做：.*自动摆正.*锐化（黑白图做不了）/), expect.anything())
    ed.undo()
    expect(types(ed)).toEqual(['grayscale'])
  })

  it('reports when everything was already there', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    await expect(ed.applyFlow('流程', [step(GRAY)])).resolves.toBe(false)
    expect(toast.info).toHaveBeenLastCalledWith('流程：已经是这样了', expect.anything())
  })
})

describe('flow editing', () => {
  it('swaps in the flow steps and restores the page ops afterwards', async () => {
    const ed = await opened()
    await ed.act(GRAY)
    expect(ed.startFlowEdit({ id: 'fl', flow_name: '流程', updated_at: '' }, [{ op: HOLES }, { op: ORIENT }])).toBe(true)
    expect(types(ed)).toEqual(['holes', 'orient'])
    expect(ed.canUndo.value).toBe(false)
    expect(ed.dirty.value).toBe(true)
    ed.reorderRows([ed.rows.value[1]!.key, ed.rows.value[0]!.key])
    expect(types(ed)).toEqual(['orient', 'holes'])
    await settle()
    expect(lastPreviewTypes()).toEqual(['orient', 'holes'])
    ed.endFlowEdit()
    expect(ed.flowEdit.value).toBeNull()
    expect(types(ed)).toEqual(['grayscale'])
    expect(ed.canUndo.value).toBe(true)
  })

  it('refuses to start while a frame is open', async () => {
    const ed = await opened()
    await ed.startFrame('crop')
    expect(ed.startFlowEdit({ id: 'fl', flow_name: '流程', updated_at: '' }, [{ op: HOLES }])).toBe(false)
  })
})
