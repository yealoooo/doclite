package imageedit

// 章框（requirements 5.12、5.14；docs/design-models-ocr.md 5.3）：settings.seals 记着印章在哪，印章增强、文字增强按它
// 分哪里是印章（只靠颜色分不开印章和红头、红笔字）。
//
// 框由调用方给的版面检测器（[LayoutDetector]，在 [Env] 里；同一个检测器也找照片，见 photos.go）找：合成操作列表时
// （imaging/imageops）有印章增强或文字增强、参数里还没有 seals 时，在预览的缩小图按这一页的旋转转正（没纠斜）之后的图上找
// （[AutoDetector.DetectLayout]），框换回原图转正后的全尺寸坐标、按分数取前 MaxSeals 个，记进参数。所以改角度、裁剪、撤销都不用重测，
// 重新生成也不再找。没给检测器时不找、不写 seals（印章增强按颜色）。
//
// 生成时（[Env.Render]）框从原图坐标换到印章增强这一步的图上（[Settings.sealZonesAt]）：旋转精确换；纠斜取转过的矩形的外接框
// （按引擎自己的纠斜：绕画布中心、画布尺寸不变，定点数；插值往外带半个像素，四边多 1 像素）；弯曲矫正按网格里最大的上下位移上下
// 各加高（多 1 像素）；再按比例换到
// 这张图上（同裁剪框、擦除框：左上取下整、右下取上整），减去裁掉的偏移，超出图的部分不要。有 seals 时，印章特有的处理都只在框里：
//   - 印章增强只加深框里的（[sealEnhance]，纸色、色度起点仍在整张上估，所以框里的结果和按颜色时一样）；
//   - 背景白化"开了印章增强时淡章不拉白"只在框里（[whitenRaster]）；
//   - 文字增强只有框里的印章色不加深（连同挨着它们 textCoreMM 的一圈），框外的红、紫笔画当普通的字加深（[Env.textEnhance]）。
// seals 是空的（`[]`）时哪里都不是框。没有 seals 时走原来的路，结果逐字节不变。全是整数（纠斜的三角函数换成定点数），同一组参数
// 在哪台电脑上结果都一样。

import (
	"cmp"
	"slices"

	"doclite/imaging/imagehdr"
	"doclite/imaging/raster"
)

// SealBox 是一个章框（settings.seals 的一项）：写法见 [raster.Box]。
type SealBox = raster.Box

// MaxSeals 是章框的个数上限（当初按 edit_ops ≤ 4 KiB 定的；现在 edit_ops 的上限是 32 KiB）。
const MaxSeals = 20

// validBoxes 校验章框、照片框（what）：最多 limit 个，x、y 不是负数，宽高大于 0（超出图的生成时不算，这里不查）。
func validBoxes(what string, boxes []raster.Box, limit int) error {
	if len(boxes) > limit {
		return invalid("%s最多 %d 个，现在是 %d 个", what, limit, len(boxes))
	}
	for _, b := range boxes {
		if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 {
			return invalid("%s不对（x、y 不能是负数，宽高要大于 0）", what)
		}
	}
	return nil
}

// ---- 生成：章框换到印章增强这一步的图上 ----

// sealZones 是章框在某一步的图上的位置：图的 h 行按框的上下边分成几段，同一段里各行落在框里的区间一样；spans[i] 是从第 ys[i] 行
// 到下一段之前各行的区间 [x0, x1)（按 x 排、不重叠，ys 升序、ys[0] = 0）。不按行存（极高的图上每行一个切片、相同的
// 20 个框每行 append 20 次，比图本身还大）：段数最多 2·MaxSeals + 1。nil 表示参数里没有 seals（按颜色、整张都算）。
type sealZones struct {
	h     int
	ys    []int
	spans [][][2]int
}

// row 是第 y 行落在框里的区间（y 在图外时为空）。
func (z *sealZones) row(y int) [][2]int {
	if y < 0 || y >= z.h || len(z.ys) == 0 {
		return nil
	}
	i, found := slices.BinarySearch(z.ys, y)
	if !found {
		i--
	}
	return z.spans[i]
}

// sealZonesAt 把 st.Seals 换到印章增强这一步的图上（算法见文件开头）。w×h 是 [Env.Render] 里旋转、纠斜、弯曲矫正之后、擦除和
// 裁剪之前的图的尺寸（全尺寸，或预览的缩小图），info 是原图的文件头（宽高是转正后的全尺寸）。st.Seals 为 nil 时返回 nil。
func (st Settings) sealZonesAt(info imagehdr.Info, w, h int) *sealZones {
	if st.Seals == nil {
		return nil
	}
	boxes, _, zh := st.zoneBoxes(st.Seals, info, w, h)
	cuts := []int{0, zh}
	for _, b := range boxes {
		cuts = append(cuts, b[1], b[3])
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	z := &sealZones{h: zh}
	for i := 0; i+1 < len(cuts); i++ {
		y := cuts[i]
		var s [][2]int
		for _, b := range boxes {
			if b[1] <= y && y < b[3] {
				s = append(s, [2]int{b[0], b[2]})
			}
		}
		z.ys = append(z.ys, y)
		z.spans = append(z.spans, mergeSpans(s))
	}
	return z
}

// empty：没有一个像素在框里（z 为 nil 时是整张，不算空）。
func (z *sealZones) empty() bool {
	if z == nil {
		return false
	}
	for _, s := range z.spans {
		if len(s) > 0 {
			return false
		}
	}
	return true
}

// cursor 是第 y 行的 [spanCursor]；z 为 nil（参数里没有 seals）时整行都算。
func (z *sealZones) cursor(y int) spanCursor {
	if z == nil {
		return spanCursor{all: true}
	}
	return spanCursor{sp: z.row(y)}
}

// spanCursor 依次（x 不减小）回答 x 在不在一行的区间里；all 时都在。
type spanCursor struct {
	sp  [][2]int
	k   int
	all bool
}

func (c *spanCursor) in(x int) bool {
	if c.all {
		return true
	}
	for c.k < len(c.sp) && c.sp[c.k][1] <= x {
		c.k++
	}
	return c.k < len(c.sp) && c.sp[c.k][0] <= x
}

// mergeSpans 把一行的区间 [x0, x1) 按 x 排、重叠和相接的合并（就地，返回结果）。
func mergeSpans(s [][2]int) [][2]int {
	if len(s) < 2 {
		return s
	}
	slices.SortFunc(s, func(p, q [2]int) int { return cmp.Compare(p[0], q[0]) })
	out := s[:1]
	for _, sp := range s[1:] {
		if last := &out[len(out)-1]; sp[0] <= last[1] {
			last[1] = max(last[1], sp[1])
		} else {
			out = append(out, sp)
		}
	}
	return out
}
