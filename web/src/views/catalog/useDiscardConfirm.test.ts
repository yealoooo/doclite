import { describe, expect, it } from 'vitest'
import { nextTick } from 'vue'

import { useDiscardConfirm } from './useDiscardConfirm'

describe('useDiscardConfirm', () => {
  it('passes without asking when nothing is dirty', async () => {
    const d = useDiscardConfirm(() => false)
    await expect(d.confirm()).resolves.toBe(true)
    expect(d.ask.open).toBe(false)
  })

  it.each([
    { name: 'confirming discards', act: (d: ReturnType<typeof useDiscardConfirm>) => d.resolve(true), want: true },
    { name: 'closing the dialog keeps the edits', act: (d: ReturnType<typeof useDiscardConfirm>) => (d.ask.open = false), want: false },
    { name: 'unmounting keeps the edits', act: (d: ReturnType<typeof useDiscardConfirm>) => d.dispose(), want: false },
  ])('$name', async ({ act, want }) => {
    const d = useDiscardConfirm(() => true)
    const answer = d.confirm()
    expect(d.ask.open).toBe(true)
    await nextTick()
    act(d)
    await nextTick()
    await expect(answer).resolves.toBe(want)
  })

  it('answers an earlier question with no when asked again', async () => {
    const d = useDiscardConfirm(() => true)
    const first = d.confirm()
    const second = d.confirm()
    await expect(first).resolves.toBe(false)
    d.resolve(true)
    await expect(second).resolves.toBe(true)
  })
})
