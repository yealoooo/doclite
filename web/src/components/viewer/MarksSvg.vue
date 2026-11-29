<script setup lang="ts">
// 画在图上的位置（M22-2，requirements 5.12"图上画什么"）：几步的框（加的、改的蓝色，去掉的橙色）、裁剪留下的部分（外面画斜线）、
// 展平的网格点、差异的编号框（多了蓝、少了红）。形状的坐标是那一版全尺寸图上的像素，matrix 把它换到这一层的像素
// （看图控件按视口算，编辑器按缩放和平移算）；都在屏幕坐标里画，线宽、点、编号的大小不随缩放变。只画、不接鼠标。
// 截图脚本用的属性：data-testid=marks-layer（data-count）；mark-shape（data-kind、data-tone、data-emphasis）；diff-box（data-index、
// data-kind、data-current）。
import { computed } from 'vue'

import type { Shape } from '@/lib/compare'

/** 图像素 → 这一层的像素：x' = a·x + c·y + e，y' = b·x + d·y + f。 */
export type Matrix = [a: number, b: number, c: number, d: number, e: number, f: number]

const props = defineProps<{
  matrix: Matrix | null
  /** 这一版全尺寸图的宽高（裁剪的斜线画在图里、留下的部分外面）。 */
  width: number
  height: number
  shapes: readonly Shape[]
}>()

const TONE = { blue: '#007aff', orange: '#ff9500', red: '#ff3b30' } as const

/** 斜线的图案（同一页上可能有几层，各用各的 id）。 */
const hatchId = `marks-hatch-${Math.random().toString(36).slice(2, 10)}`

interface Drawn {
  key: number
  shape: Shape
  color: string
  opacity: number
  fillOpacity: number
  strokeWidth: number
  points: string
  outside?: string
  dots?: [number, number][]
  label?: { x: number; y: number }
}

const drawn = computed<Drawn[]>(() => {
  const m = props.matrix
  if (!m) return []
  const map = (x: number, y: number): [number, number] => [m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]]
  const poly = (pts: [number, number][]) => pts.map(([x, y]) => map(x, y).map((v) => v.toFixed(1)).join(',')).join(' ')
  const path = (pts: [number, number][]) => `M${pts.map(([x, y]) => map(x, y).map((v) => v.toFixed(1)).join(' ')).join('L')}Z`
  return props.shapes.map((s, key) => {
    const strong = s.emphasis === 'strong'
    const dim = s.emphasis === 'dim'
    const out: Drawn = {
      key,
      shape: s,
      color: TONE[s.tone],
      opacity: dim ? (s.kind === 'diff' ? 0.45 : 0.25) : 1,
      fillOpacity: strong ? 0.2 : s.kind === 'diff' ? 0.12 : 0.06,
      strokeWidth: strong ? 3 : dim ? 1.5 : 2,
      points: '',
    }
    if (s.kind === 'box' || s.kind === 'diff') {
      const [[x0, y0] = [0, 0], [x1, y1] = [0, 0]] = s.points
      const corners: [number, number][] = [
        [x0, y0],
        [x1, y0],
        [x1, y1],
        [x0, y1],
      ]
      out.points = poly(corners)
      if (s.kind === 'diff') {
        const [lx, ly] = map(x0, y0)
        out.label = { x: lx, y: ly }
      }
    } else if (s.kind === 'polygon' || s.kind === 'keep') {
      out.points = poly(s.points)
      if (s.kind === 'keep') {
        const frame: [number, number][] = [
          [0, 0],
          [props.width, 0],
          [props.width, props.height],
          [0, props.height],
        ]
        out.outside = `${path(frame)}${path(s.points)}`
      }
    } else if (s.kind === 'grid') {
      out.dots = s.points.map(([x, y]) => map(x, y))
    }
    return out
  })
})
</script>

<template>
  <svg class="pointer-events-none absolute inset-0 size-full overflow-visible" data-testid="marks-layer" :data-count="props.shapes.length">
    <defs>
      <pattern :id="hatchId" width="8" height="8" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
        <rect width="8" height="8" fill="rgba(0,0,0,0.14)" />
        <line x1="0" y1="0" x2="0" y2="8" stroke="rgba(255,255,255,0.75)" stroke-width="3" />
      </pattern>
    </defs>
    <g
      v-for="d in drawn"
      :key="d.key"
      :opacity="d.opacity"
      :data-testid="d.shape.kind === 'diff' ? 'diff-box' : 'mark-shape'"
      :data-kind="d.shape.kind === 'diff' ? undefined : d.shape.kind"
      :data-tone="d.shape.tone"
      :data-emphasis="d.shape.emphasis"
      :data-index="d.shape.label"
      :data-current="d.shape.kind === 'diff' && d.shape.emphasis === 'strong' ? 'true' : undefined"
    >
      <template v-if="d.shape.kind === 'keep'">
        <path :d="d.outside" :fill="`url(#${hatchId})`" fill-rule="evenodd" />
        <polygon :points="d.points" fill="none" :stroke="d.color" :stroke-width="d.strokeWidth" />
      </template>
      <template v-else-if="d.shape.kind === 'grid'">
        <circle v-for="(p, i) in d.dots" :key="i" :cx="p[0]" :cy="p[1]" :r="d.shape.emphasis === 'strong' ? 3 : 2.2" :fill="d.color" />
      </template>
      <template v-else>
        <polygon
          :points="d.points"
          :fill="d.color"
          :fill-opacity="d.fillOpacity"
          :stroke="d.color"
          :stroke-width="d.strokeWidth"
          :stroke-dasharray="d.shape.dashed ? '7 5' : undefined"
          stroke-linejoin="round"
        />
        <template v-if="d.label">
          <circle :cx="d.label.x" :cy="d.label.y" r="10" :fill="d.shape.emphasis === 'strong' ? d.color : '#fff'" :stroke="d.color" stroke-width="1.5" />
          <text
            :x="d.label.x"
            :y="d.label.y + 4"
            text-anchor="middle"
            font-size="11.5"
            font-weight="600"
            :fill="d.shape.emphasis === 'strong' ? '#fff' : d.color"
          >{{ d.shape.label }}</text>
        </template>
      </template>
    </g>
  </svg>
</template>
