import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, reactive } from 'vue'

import { type PrepareSource, usePrepareNext } from './usePrepareNext'

let scope = effectScope()
afterEach(() => {
  scope.stop()
  scope = effectScope()
})

function setup(over: Partial<PrepareSource> = {}, prepare = vi.fn(async () => {})) {
  const src = reactive<PrepareSource>({ current: 'f1', phase: 'loading', step: 'tiles', next: 'f2', nextInfo: { snapshot_id: 's2', original_url: 'u' }, ...over })
  const enabled = { value: true }
  const last = scope.run(() => usePrepareNext(() => src, () => enabled.value, prepare))!
  return { src, last, prepare, enabled }
}

describe('usePrepareNext', () => {
  it.each([
    { name: 'tiles still being cut', phase: 'loading', step: 'tiles', want: 0 },
    { name: 'drawing tiles', phase: 'loading', step: 'render', want: 1 },
    { name: 'drawn', phase: 'ready', step: null, want: 1 },
    { name: 'failed', phase: 'failed', step: null, want: 0 },
  ] as const)('prepares the next page only once the current one is $name → $want', async ({ phase, step, want }) => {
    const { src, prepare } = setup({ phase: null, step: null })
    Object.assign(src, { phase, step })
    await nextTick()
    expect(prepare).toHaveBeenCalledTimes(want)
  })

  it('prepares each version once and reports the last prepared file', async () => {
    const { src, prepare, last } = setup()
    src.phase = 'ready'
    await nextTick()
    await flushPromises()
    expect(last.value).toBe('f2')
    src.current = 'f0'
    await nextTick()
    expect(prepare).toHaveBeenCalledTimes(1)
  })

  it('tries again after a failure', async () => {
    const prepare = vi.fn().mockRejectedValueOnce(new Error('no source')).mockResolvedValue(undefined)
    const { src, last } = setup({}, prepare)
    src.phase = 'ready'
    await nextTick()
    await flushPromises()
    expect(last.value).toBeNull()
    src.current = 'f0'
    await nextTick()
    await flushPromises()
    expect(prepare).toHaveBeenCalledTimes(2)
    expect(last.value).toBe('f2')
  })

  it('does nothing outside the shell or without an original', async () => {
    const { src, prepare, enabled } = setup()
    enabled.value = false
    src.phase = 'ready'
    await nextTick()
    enabled.value = true
    src.nextInfo = { snapshot_id: 's3', original_url: null }
    await nextTick()
    expect(prepare).not.toHaveBeenCalled()
  })
})
