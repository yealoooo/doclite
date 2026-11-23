// 合成一张"扫歪了、带黑边"的彩色扫描页（JPEG）：给修图的截图脚本用，让客户端真的检测得出东西（自动纠斜测得出角度、
// 去黑边找得到纸边）。scan-pages.mjs 的页是端正、没有黑边的，自动的按钮在它们上面都是"没有可做的"。
//
// 黑色的底上一张发黄的纸（四周留黑边），整张纸连同上面的字行转 angle 度（正数顺时针）；字行是一段段深色的短横条。seal 时
// 右下角另盖一个红色的圆章（同 scan-pages.mjs 的章，跟着纸转；M19-6：服务端的版面模型认得出）。
// 同一个种子总是生成同样的字节；种子不同内容（sha）不同。封面按上传的规则（长边 400）用同一张图缩小。
//
//   import { makeSkewedPage } from './lib/skewed-page.mjs'
//   const p = makeSkewedPage({ seed: 'x#1', angle: -3 })   // → { jpeg: Buffer, cover: Buffer, width, height }
//   const s = makeSkewedPage({ seed: 'x#3', angle: 2, seal: true })                  // 带一个红章
//   const b = makeBwPage({ seed: 'x#2' })                  // → { png: Buffer, width, height }：1 位黑白的页

import { crc32, deflateSync } from 'node:zlib'

import jpeg from 'jpeg-js'

import { coverSize, sealMask } from './scan-pages.mjs'

function rng(seed) {
  let h = 0x811c9dc5
  for (const ch of Buffer.from(String(seed), 'utf8')) {
    h ^= ch
    h = Math.imul(h, 0x01000193)
  }
  let a = h >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** width × height 的 RGBA；border 是四周黑边占短边的比例。 */
export function makeSkewedPage({ seed, angle = -3, width = 1240, height = 1754, border = 0.07, seal = false }) {
  const rand = rng(seed)
  const data = Buffer.alloc(width * height * 4)
  const cx = width / 2
  const cy = height / 2
  const pw = width * (1 - border * 2)
  const ph = height * (1 - border * 2)
  const rad = (angle * Math.PI) / 180
  const cos = Math.cos(rad)
  const sin = Math.sin(rad)
  // 字行：纸面坐标里每 34 像素一行，每行若干个"词"。
  const lineGap = 34
  const lineH = 11
  const left = pw * 0.12
  const right = pw * 0.88
  const top = ph * 0.1
  const rows = Math.floor((ph * 0.8) / lineGap)
  const words = []
  for (let r = 0; r < rows; r++) {
    const list = []
    let x = left + (r % 7 === 0 ? 48 : 0)
    const end = r % 7 === 6 ? left + (right - left) * (0.3 + rand() * 0.5) : right
    while (x < end - 20) {
      const w = 18 + Math.floor(rand() * 60)
      list.push([x, Math.min(end, x + w)])
      x += w + 9 + Math.floor(rand() * 6)
    }
    words.push(list)
  }
  const onSeal = seal ? sealMask(pw * 0.74, ph * 0.84, pw * 0.1) : () => false
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      // 这一点在纸面坐标里的位置（纸转了 angle 度）。
      const dx = x - cx
      const dy = y - cy
      const u = dx * cos + dy * sin + pw / 2
      const v = -dx * sin + dy * cos + ph / 2
      let r = 22
      let g = 22
      let b = 24
      if (u >= 0 && u < pw && v >= 0 && v < ph) {
        r = 238
        g = 229
        b = 204
        const row = Math.floor((v - top) / lineGap)
        if (row >= 0 && row < rows && v - top - row * lineGap < lineH) {
          for (const [a, z] of words[row]) {
            if (u >= a && u < z) {
              r = g = b = 58
              break
            }
          }
        }
        if (onSeal(u, v)) {
          // 章盖在字上：红色压不过黑字（取暗的）。
          r = Math.min(r, 200)
          g = Math.min(g, 45)
          b = Math.min(b, 45)
        }
      }
      const i = (y * width + x) * 4
      data[i] = r
      data[i + 1] = g
      data[i + 2] = b
      data[i + 3] = 255
    }
  }
  const cs = coverSize(width, height)
  const cover = Buffer.alloc(cs.width * cs.height * 4)
  for (let y = 0; y < cs.height; y++) {
    for (let x = 0; x < cs.width; x++) {
      const sx = Math.min(width - 1, Math.floor(((x + 0.5) * width) / cs.width))
      const sy = Math.min(height - 1, Math.floor(((y + 0.5) * height) / cs.height))
      data.copy(cover, (y * cs.width + x) * 4, (sy * width + sx) * 4, (sy * width + sx) * 4 + 4)
    }
  }
  return {
    jpeg: Buffer.from(jpeg.encode({ data, width, height }, 90).data),
    cover: Buffer.from(jpeg.encode({ data: cover, width: cs.width, height: cs.height }, 75).data),
    width,
    height,
  }
}

function pngChunk(type, body) {
  const head = Buffer.alloc(8)
  head.writeUInt32BE(body.length, 0)
  head.write(type, 4, 'latin1')
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(Buffer.concat([head.subarray(4), body])) >>> 0, 0)
  return Buffer.concat([head, body, crc])
}

/** 一张 1 位黑白的页（PNG，位深 1 的灰度）：白底上几行黑色的"字"。种子不同内容不同。没有封面。 */
export function makeBwPage({ seed, width = 1240, height = 1754 }) {
  const rand = rng(seed)
  const stride = Math.ceil(width / 8)
  const raw = Buffer.alloc((stride + 1) * height, 0xff)
  const set = (x, y) => {
    raw[y * (stride + 1) + 1 + (x >> 3)] &= ~(0x80 >> (x & 7))
  }
  for (let y = 0; y < height; y++) raw[y * (stride + 1)] = 0
  for (let row = 0; row < 40; row++) {
    const y0 = 160 + row * 36
    let x = 150
    const end = row % 7 === 6 ? 500 + Math.floor(rand() * 400) : width - 150
    while (x < end - 20) {
      const w = 18 + Math.floor(rand() * 60)
      for (let y = y0; y < y0 + 11; y++) for (let k = x; k < Math.min(end, x + w); k++) set(k, y)
      x += w + 9 + Math.floor(rand() * 6)
    }
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 1 // 位深
  ihdr[9] = 0 // 灰度
  const png = Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', deflateSync(raw)),
    pngChunk('IEND', Buffer.alloc(0)),
  ])
  return { png, width, height }
}
