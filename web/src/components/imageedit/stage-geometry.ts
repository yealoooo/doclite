// 框的坐标换算（纯函数）：预览图的像素 ↔ 看到的这张图的全尺寸像素。useOpsEditor 的框选用，EditStage 画框用这里的类型。
// 框的坐标系是看到的这张图（output_width × output_height），预览图是它缩小后的样子（width × height）。

import type { Mark } from '@/lib/compare'
import type { Box, EditPreview } from '@/lib/image-edit'

/** 预览图上的框（预览图的像素）。 */
export interface StageRect {
  x: number
  y: number
  w: number
  h: number
}

/** 改照片框、章框时现有的一个框。 */
export interface StageMark {
  /** 参数里的原图坐标（删掉时原样放进 remove）。 */
  box: Box
  /** 在预览图上的四个角（预览图的像素）；整个裁掉了的为 null（不画，照样算个数）。 */
  corners: [number, number][] | null
  /** 换到这张图上还是横平竖直的（box），还是斜的（polygon）。 */
  shape: 'box' | 'polygon'
  removed: boolean
}

type Size = Pick<EditPreview, 'width' | 'height' | 'output_width' | 'output_height'>

/** 预览像素的框 → 看到的这张图的全尺寸像素（夹在图内、至少 1 像素）。 */
export function toFull(r: StageRect, p: Size): Box {
  const kx = p.output_width / p.width
  const ky = p.output_height / p.height
  const x = Math.max(0, Math.min(p.output_width - 1, Math.round(r.x * kx)))
  const y = Math.max(0, Math.min(p.output_height - 1, Math.round(r.y * ky)))
  return { x, y, w: Math.max(1, Math.min(p.output_width - x, Math.round(r.w * kx))), h: Math.max(1, Math.min(p.output_height - y, Math.round(r.h * ky))) }
}

/** 全尺寸像素的框 → 预览像素。 */
export function toStage(b: Box, p: Size): StageRect {
  const kx = p.width / p.output_width
  const ky = p.height / p.output_height
  return { x: b.x * kx, y: b.y * ky, w: b.w * kx, h: b.h * ky }
}

/** 预览结果里一个框的位置（全尺寸输出上）→ 预览图上的四个角。 */
export function markCorners(m: Mark | null, p: Size): Pick<StageMark, 'corners' | 'shape'> {
  const kx = p.width / p.output_width
  const ky = p.height / p.output_height
  if (m?.shape === 'box' && m.points.length >= 2) {
    const [[x0, y0], [x1, y1]] = m.points as [[number, number], [number, number]]
    const c: [number, number][] = [
      [x0, y0],
      [x1, y0],
      [x1, y1],
      [x0, y1],
    ]
    return { corners: c.map(([x, y]) => [x * kx, y * ky]), shape: 'box' }
  }
  if (m?.shape === 'polygon' && m.points.length >= 3) return { corners: m.points.map(([x, y]) => [x * kx, y * ky]), shape: 'polygon' }
  return { corners: null, shape: 'box' }
}

/** 调整裁边时看的图（beforeCrop 的预览）：框的坐标系是裁之前的整页（full_width × full_height），按它换算（[toFull]、[toStage]）。 */
export function wholeOf<T extends Size & Pick<EditPreview, 'full_width' | 'full_height'>>(p: T): T {
  return { ...p, output_width: p.full_width, output_height: p.full_height }
}
