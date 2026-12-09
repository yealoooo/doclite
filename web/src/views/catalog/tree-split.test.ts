import { describe, expect, it } from 'vitest'

import { parseTreeSplit, resizeTree, TREE_DEFAULT, TREE_MAX, toggleTree } from './tree-split'

describe('parseTreeSplit', () => {
  it.each([
    { name: 'nothing stored', raw: null, want: { size: TREE_DEFAULT, last: TREE_DEFAULT } },
    { name: 'broken JSON', raw: '{', want: { size: TREE_DEFAULT, last: TREE_DEFAULT } },
    { name: 'not an object', raw: '"x"', want: { size: TREE_DEFAULT, last: TREE_DEFAULT } },
    { name: 'a normal value', raw: '{"size":0.3,"last":0.3}', want: { size: 0.3, last: 0.3 } },
    { name: 'collapsed keeps the last height', raw: '{"size":0,"last":0.55}', want: { size: 0, last: 0.55 } },
    { name: 'too tall is capped', raw: '{"size":2,"last":2}', want: { size: TREE_MAX, last: TREE_MAX } },
    { name: 'negative counts as collapsed', raw: '{"size":-1,"last":0.3}', want: { size: 0, last: 0.3 } },
    { name: 'collapsed without a last height', raw: '{"size":0,"last":0}', want: { size: 0, last: TREE_DEFAULT } },
  ])('$name', ({ raw, want }) => {
    expect(parseTreeSplit(raw)).toEqual(want)
  })
})

describe('toggleTree', () => {
  it('collapses and comes back to the same height', () => {
    const open = { size: 0.3, last: 0.3 }
    const closed = toggleTree(open)
    expect(closed.size).toBe(0)
    expect(toggleTree(closed)).toEqual(open)
  })

  it('opens to the default when there is no last height', () => {
    expect(toggleTree({ size: 0, last: 0 }).size).toBe(TREE_DEFAULT)
  })
})

describe('resizeTree', () => {
  const start = { size: 0.4, last: 0.4 }

  it('follows the splitter', () => {
    expect(resizeTree(start, 250, 1000)).toEqual({ size: 0.25, last: 0.25 })
  })

  it('collapses when dragged almost to the top and remembers the height before', () => {
    expect(resizeTree(start, 10, 1000)).toEqual({ size: 0, last: 0.4 })
  })

  it('caps at the maximum', () => {
    expect(resizeTree(start, 990, 1000).size).toBe(TREE_MAX)
  })

  it('ignores a pane without height', () => {
    expect(resizeTree(start, 100, 0)).toBe(start)
  })
})
