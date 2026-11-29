package imageedit

import (
	"image"
	"math"
	"runtime"
	"slices"
	"sync"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
)

// Raster 是一张转正后、合成到白底的图：按行存，每像素 Ch 个字节（1 灰度、3 RGB），没有 alpha。
type Raster struct {
	W, H, Ch int
	Pix      []byte
}

func newRaster(w, h, ch int) *Raster {
	return &Raster{W: w, H: h, Ch: ch, Pix: make([]byte, w*h*ch)}
}

// clone 复制一份。
func (r *Raster) clone() *Raster {
	return &Raster{W: r.W, H: r.H, Ch: r.Ch, Pix: slices.Clone(r.Pix)}
}

// Image 换成 image.Image（编码 PNG、灰度 JPEG、预览用）：灰度是 *image.Gray（共用像素），RGB 是 *image.RGBA（复制一份）。
func (r *Raster) Image() image.Image {
	rect := image.Rect(0, 0, r.W, r.H)
	if r.Ch == 1 {
		return &image.Gray{Pix: r.Pix, Stride: r.W, Rect: rect}
	}
	out := image.NewRGBA(rect)
	parallelRows(r.H, func(y0, y1 int) {
		src, dst := r.Pix[y0*r.W*3:y1*r.W*3], out.Pix[y0*r.W*4:y1*r.W*4]
		for i, j := 0, 0; i < len(src); i, j = i+3, j+4 {
			dst[j], dst[j+1], dst[j+2], dst[j+3] = src[i], src[i+1], src[i+2], 255
		}
	})
	return out
}

// view 是不复制像素的 image.Image（交给调用方生成封面）：灰度 *image.Gray，RGB 是 *imgdecode.RGB。
func (r *Raster) view() image.Image {
	rect := image.Rect(0, 0, r.W, r.H)
	if r.Ch == 1 {
		return &image.Gray{Pix: r.Pix, Stride: r.W, Rect: rect}
	}
	return &imgdecode.RGB{Pix: r.Pix, Stride: r.W * 3, Rect: rect}
}

// parallelRows 把 [0, h) 按行分成几段并行处理（最多 8 个协程，每段至少 64 行）。每行的结果只取决于输入，
// 所以分几段都一样。
func parallelRows(h int, fn func(y0, y1 int)) {
	n := min(runtime.GOMAXPROCS(0), 8, (h+63)/64)
	if n <= 1 {
		fn(0, h)
		return
	}
	chunk := (h + n - 1) / n
	var wg sync.WaitGroup
	for y0 := 0; y0 < h; y0 += chunk {
		y1 := min(h, y0+chunk)
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(y0, y1)
		}()
	}
	wg.Wait()
}

// rotate 顺时针转 deg 度（0、90、180、270）。0 度原样返回 r。
func rotate(r *Raster, deg int) *Raster {
	w, h, ch := r.W, r.H, r.Ch
	// 目标图的 (X, Y) 取原图下标 base + X*sx + Y*sy 的像素（以像素计）：
	//   90  原图 (x, y) → (h−1−y, x)，所以 (X, Y) ← (Y, h−1−X)
	//   180 (X, Y) ← (w−1−X, h−1−Y)
	//   270 原图 (x, y) → (y, w−1−x)，所以 (X, Y) ← (w−1−Y, X)
	var base, sx, sy, ow, oh int
	switch deg {
	case 90:
		base, sx, sy, ow, oh = (h-1)*w, -w, 1, h, w
	case 180:
		base, sx, sy, ow, oh = h*w-1, -1, -w, w, h
	case 270:
		base, sx, sy, ow, oh = w-1, w, -1, h, w
	default:
		return r
	}
	out := newRaster(ow, oh, ch)
	src, dst := r.Pix, out.Pix
	parallelRows(oh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			p, o := base+y*sy, y*ow*ch
			if ch == 1 {
				for x := 0; x < ow; x++ {
					dst[o+x] = src[p]
					p += sx
				}
				continue
			}
			for x := 0; x < ow; x++ {
				q := p * 3
				dst[o], dst[o+1], dst[o+2] = src[q], src[q+1], src[q+2]
				o += 3
				p += sx
			}
		}
	})
	return out
}

// deskewFrac 是纠斜时三角函数的定点精度（2^20）：一行 10 万像素累计的位置误差也只有约 0.1 像素。
const deskewFrac = 20

// deskew 绕画布中心顺时针转 angle 度（双线性插值），画布尺寸不变，转出去的部分补白。angle 为 0 时原样返回 r。
//
// 只在开头算一次 cos、sin 并换成定点数，之后全是整数运算（不同电脑、不同 CPU 上结果一样）：目标像素 (x, y) 的中心
// 相对画布中心是 (dx, dy) = (x + ½ − w/2, y + ½ − h/2)，取原图 (cos·dx + sin·dy, −sin·dx + cos·dy) 处的值
// （再加上 ((w−1)/2, (h−1)/2) 换成像素下标）。四个邻点里超出原图的算白色，所以边上是半个像素的过渡。
func deskew(r *Raster, angle float64) *Raster {
	if angle == 0 {
		return r
	}
	rad := angle * math.Pi / 180
	c := int64(math.Round(math.Cos(rad) * (1 << deskewFrac)))
	s := int64(math.Round(math.Sin(rad) * (1 << deskewFrac)))
	w, h, ch := r.W, r.H, r.Ch
	out := newRaster(w, h, ch)
	src, dst := r.Pix, out.Pix
	stride := w * ch
	// 坐标先是 2^(deskewFrac+1) 倍（dx、dy 用 2 倍的整数表示），再右移成 16.16 的定点数。
	const shift = deskewFrac + 1 - 16
	at := func(x, y, k int) int32 {
		if x < 0 || y < 0 || x >= w || y >= h {
			return 255
		}
		return int32(src[y*stride+x*ch+k])
	}
	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dx2, dy2 := int64(1-w), int64(2*y+1-h)
			sx := c*dx2 + s*dy2 + int64(w-1)<<deskewFrac
			sy := -s*dx2 + c*dy2 + int64(h-1)<<deskewFrac
			o := y * stride
			for x := 0; x < w; x, o = x+1, o+ch {
				fx, fy := sx>>shift, sy>>shift
				sx += 2 * c
				sy -= 2 * s
				ix, iy := int(fx>>16), int(fy>>16)
				wx, wy := int32(fx>>8)&0xff, int32(fy>>8)&0xff
				switch {
				case ix >= 0 && iy >= 0 && ix < w-1 && iy < h-1:
					i := iy*stride + ix*ch
					for k := 0; k < ch; k++ {
						top := int32(src[i+k])*(256-wx) + int32(src[i+ch+k])*wx
						bot := int32(src[i+stride+k])*(256-wx) + int32(src[i+stride+ch+k])*wx
						dst[o+k] = byte((top*(256-wy) + bot*wy + 1<<15) >> 16)
					}
				case ix < -1 || iy < -1 || ix >= w || iy >= h:
					for k := 0; k < ch; k++ {
						dst[o+k] = 255
					}
				default:
					for k := 0; k < ch; k++ {
						top := at(ix, iy, k)*(256-wx) + at(ix+1, iy, k)*wx
						bot := at(ix, iy+1, k)*(256-wx) + at(ix+1, iy+1, k)*wx
						dst[o+k] = byte((top*(256-wy) + bot*wy + 1<<15) >> 16)
					}
				}
			}
		}
	})
	return out
}

// cut 裁出 [x0, x1)×[y0, y1)（已在图内）。整张时原样返回 r。
func cut(r *Raster, x0, y0, x1, y1 int) *Raster {
	if x0 == 0 && y0 == 0 && x1 == r.W && y1 == r.H {
		return r
	}
	ch := r.Ch
	out := newRaster(x1-x0, y1-y0, ch)
	n := (x1 - x0) * ch
	for y := y0; y < y1; y++ {
		copy(out.Pix[(y-y0)*n:(y-y0+1)*n], r.Pix[(y*r.W+x0)*ch:])
	}
	return out
}

// fill 把 [x0, x1)×[y0, y1) 以外涂白，尺寸不变（复制一份，不改 r：r 可能是预览缓存着的缩小图）。
func fill(r *Raster, x0, y0, x1, y1 int) *Raster {
	ch := r.Ch
	out := newRaster(r.W, r.H, ch)
	stride := r.W * ch
	for i := range out.Pix {
		out.Pix[i] = 255
	}
	for y := y0; y < y1; y++ {
		copy(out.Pix[y*stride+x0*ch:y*stride+x1*ch], r.Pix[y*stride+x0*ch:])
	}
	return out
}

// threshold 把灰度图就地二值化（< 128 黑，其余白）：1 位黑白的原图纠斜后边上的灰色重新变回黑白。
func threshold(r *Raster) {
	for i, v := range r.Pix {
		if v < 128 {
			r.Pix[i] = 0
		} else {
			r.Pix[i] = 255
		}
	}
}

// Render 按固定顺序生成：旋转 → 纠斜 → 弯曲矫正 → 擦除 → 裁剪 / 涂白 → 书脊阴影 → 去噪点 → 背景白化 → 印章增强 → 文字增强 →
// 亮度对比度 → 灰度 → 锐化 → 二值化（弯曲矫正见 dewarp.go，擦除见 erase.go，书脊阴影见 spine.go，清理、印章增强、文字增强、
// 亮度对比度、灰度、锐化、二值化见 cleanup.go、seal.go、textenhance.go、adjust.go、sharpen.go、binarize.go）。r 是转正后的
// 原图（全尺寸，或预览用的缩小图），info 是原图的文件头（宽高是转正后的全尺寸）：
// 裁剪框、擦除框是全尺寸上的坐标，按比例换算到 r 上（r 是全尺寸时就是原值）；清理、擦除的尺寸按 info.DPI 和缩小的比例换算，
// 弯曲矫正的网格按比例；章框（M19-3）、照片框（M21-3）是原图转正后的坐标，换到裁剪之后的图上（[Settings.sealZonesAt]、
// [Settings.photoZonesAt]），局部处理的框（M22-3）也是，逐像素换回原图（areas.go）。beforeCrop 时停在
// 擦除、裁剪之前（修图窗口框选时看的图：转过、纠斜、弯曲矫正之后，不擦、不清理）。
// 不改 r（没有要做的时候原样返回 r）。框先用 [Settings.Check] 核对过。第二个返回值是二值化的阈值（没开为 0；自动时是整页一个阈值的
// 等价值，实际按局部定，见 binarize.go）。开了文字增强而 e 的文字检测模型用不了时返回 model_unavailable（[CodeModelUnavailable]）。
//
// 每一步生成新的一张时，上一步的图就不再引用（调用方也不再用 r 时可以回收），所以同时存活的最多是两张（[Source.Estimate]）；
// owned 记着当前的图是不是 Render 自己生成的（是才能就地改）。
func (e *Env) Render(r *Raster, st Settings, info imagehdr.Info, beforeCrop bool) (*Raster, int, error) {
	owned := false
	step := func(next *Raster) { // 这一步可能原样返回（没做），生成了新的一张才归 Render 所有
		if next != r {
			r, owned = next, true
		}
	}
	pw, ph := r.W, r.H // 旋转之前（局部处理的框按它换算，M22-3）
	step(rotate(r, st.Rotate))
	if d := st.Deskew; d != nil {
		step(deskew(r, d.Angle))
	}
	if d := st.Dewarp; d != nil {
		step(dewarp(r, d))
	}
	gw, gh := GeometrySize(info.Width, info.Height, st.Rotate)
	scale := float64(r.W) / float64(gw)
	if beforeCrop {
		return r, 0, nil
	}
	var seals *sealZones // 没有 seals、没开印章增强和文字增强时不用（nil：按颜色）
	if st.Seal != nil || st.textOn() {
		seals = st.sealZonesAt(info, r.W, r.H)
	}
	var photos *photoZones // 没有照片框、没开背景白化、去噪点、二值化时不用（nil：照旧）
	if st.Whiten != nil || st.despeckleOn() || st.Binarize != nil {
		photos = st.photoZonesAt(info, r.W, r.H, pxPerMM(info.DPI, scale))
	}
	var areas *areaMap // 局部处理的框（M22-3）；没有 areas 时是 nil（照原来的做）
	if st.Areas != nil {
		areas = st.areaMapAt(info, pw, ph)
	}
	r, owned = eraseCrop(r, owned, st, info, gw, gh, scale)
	if st.Spine && !isBilevelSource(info) {
		step(spineShadow(r, owned, pxPerMM(info.DPI, scale)))
	}
	if !st.hasCleanup() {
		return r, 0, nil
	}
	return e.cleanup(r, owned, st, info, scale, seals, photos, areas)
}

// eraseCrop 是 [Env.Render] 里的擦除、裁剪 / 涂白两步，结果就是书脊阴影这一步的输入（合成时找书脊阴影也用它，[Detector.DetectSpine]）。
// r 是旋转、纠斜、弯曲矫正之后的图（gw×gh 是它的全尺寸，scale 是缩小的比例），owned 是 r 能不能就地改；返回结果和它能不能就地改
// （没有要做的时候原样返回 r）。
func eraseCrop(r *Raster, owned bool, st Settings, info imagehdr.Info, gw, gh int, scale float64) (*Raster, bool) {
	step := func(next *Raster) {
		if next != r {
			r, owned = next, true
		}
	}
	if len(st.Erase) > 0 {
		if !owned {
			step(r.clone())
		}
		eraseBoxes(r, st.Erase, gw, gh, pxPerMM(info.DPI, scale), isBilevelSource(info))
	}
	if c := st.Crop; c != nil {
		x0, y0, x1, y1 := scaleRect(c, r.W, r.H, gw, gh)
		if c.Mode == CropCut {
			step(cut(r, x0, y0, x1, y1))
		} else {
			step(fill(r, x0, y0, x1, y1))
		}
	}
	return r, owned
}

// scaleRect 把全尺寸 gw×gh 上的裁剪框换算到 w×h 的图上：左上取下整、右下取上整（框里的内容不会少），
// 落在图内且至少 1 像素。w×h 就是 gw×gh 时是原值。
func scaleRect(c *Crop, w, h, gw, gh int) (x0, y0, x1, y1 int) {
	return scaleBox(c.X, c.Y, c.W, c.H, w, h, gw, gh)
}

// scaleBox 同 scaleRect（框是 x、y、bw、bh）。
func scaleBox(x, y, bw, bh, w, h, gw, gh int) (x0, y0, x1, y1 int) {
	x0 = int(int64(x) * int64(w) / int64(gw))
	y0 = int(int64(y) * int64(h) / int64(gh))
	x1 = int((int64(x+bw)*int64(w) + int64(gw) - 1) / int64(gw))
	y1 = int((int64(y+bh)*int64(h) + int64(gh) - 1) / int64(gh))
	x0, y0 = min(max(x0, 0), w-1), min(max(y0, 0), h-1)
	x1, y1 = min(max(x1, x0+1), w), min(max(y1, y0+1), h)
	return x0, y0, x1, y1
}

// downscale 把 r 缩小到 tw×th（不大于 r），按面积取平均：输出的每个像素是它覆盖的原图区域的平均值，权重是整数的
// 重叠长度，结果确定。先竖着把几行按权重累加，再横着累加。预览用（缩到长边约 2400）。
func downscale(r *Raster, tw, th int) *Raster {
	if tw >= r.W && th >= r.H {
		return r
	}
	ch := r.Ch
	xs, ys := spans(r.W, tw), spans(r.H, th)
	out := newRaster(tw, th, ch)
	total := uint64(r.W) * uint64(r.H)
	stride := r.W * ch
	parallelRows(th, func(y0, y1 int) {
		acc := make([]uint32, stride)
		for oy := y0; oy < y1; oy++ {
			clear(acc)
			sp := ys[oy]
			for k, wgt := range sp.w {
				row := r.Pix[(sp.first+k)*stride : (sp.first+k+1)*stride]
				for i, v := range row {
					acc[i] += uint32(v) * wgt
				}
			}
			o := oy * tw * ch
			for ox := 0; ox < tw; ox++ {
				sx := xs[ox]
				for c := 0; c < ch; c++ {
					var sum uint64
					for k, wgt := range sx.w {
						sum += uint64(acc[(sx.first+k)*ch+c]) * uint64(wgt)
					}
					out.Pix[o+ox*ch+c] = byte((sum + total/2) / total)
				}
			}
		}
	})
	return out
}

// span 是缩小后一个像素在原图一个方向上覆盖的范围：从 first 起的几个像素，各自的权重（重叠长度，合计 = 原图长度）。
type span struct {
	first int
	w     []uint32
}

// spanSize 是一个 span 本身占的字节（first 加切片头；内存估算用）。
const spanSize = 32

// spans：n 个像素缩成 m 个（m ≤ n）。原图第 i 个像素占 [i·m, (i+1)·m)，缩小后第 j 个占 [j·n, (j+1)·n)。权重一次分配到位
// （一共约 n + m 个，每个 4 字节）。
func spans(n, m int) []span {
	out := make([]span, m)
	for j := range out {
		lo, hi := j*n, (j+1)*n
		first := lo / m
		sp := span{first: first, w: make([]uint32, 0, (hi+m-1)/m-first)}
		for i := first; i*m < hi; i++ {
			sp.w = append(sp.w, uint32(min(hi, (i+1)*m)-max(lo, i*m)))
		}
		out[j] = sp
	}
	return out
}
