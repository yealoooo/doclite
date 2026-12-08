package imageedit

// 照片框（requirements 5.12、5.14）：settings.photos 记着照片在哪，背景白化、去噪点按它保住照片（真实件上背景白化按约 3 mm
// 的格子估纸色，照片里浅的部分——人脸、浅色的底——被当成纸，照片被拉白），二值化（黑白）在框里用误差扩散的点（按阈值
// 切成黑白，照片变成大块的黑）。
//
// 写法、坐标系、换算同章框（seals.go）：原图按文件里的方向转正后的全尺寸整数像素，最多 MaxPhotos 个；不写（nil）= 没测过，`[]` =
// 测过、没有照片，这两种生成的结果一样（和没有这一项时逐字节一样）。框由版面检测器找（[AutoDetector.DetectLayout]，合成时记下了背景
// 白化或二值化、参数里还没有 photos、原图不是 1 位黑白时找一次）。生成时框换到这一步的图上（[Settings.zoneBoxes]，同章框），有框时：
//   - 纸色（[estimatePaper]）：和框重叠的格子当作"不知道"，由框外四周的纸色一圈圈补上（照片里的颜色不当纸）；
//   - 背景白化（[whitenRaster]）：框里的像素只按（补上的）纸色各通道归一，不走曲线、不按颜色另算——照片的深浅、颜色不变，只跟着
//     整页一起去掉纸的发黄；框里和纸一样亮的像素（框里夹着的一圈纸、照片的高光）照常白化，再暗一点的逐渐过渡到只归一
//     （[photoKeep]），框里的纸和框外一样白；框外 photoFeatherMM 以内从"只归一"逐渐过渡到"照常白化"，框边上没有接缝；
//   - 去噪点（[despeckle]）：要填的点、斑碰到框（连同填色时带上的一圈）就不填，框里一个像素都不改；
//   - 二值化（[binarize]，binarize.go；自动、手动都是）：框里按纸色归一后用误差扩散的点（Floyd–Steinberg，大照片用大一点的点），
//     框里和纸一样亮的当白；框外照常，不用框外的过渡带。

import (
	"math"
	"slices"

	"doclite/imaging/imagehdr"
	"doclite/imaging/raster"
)

// PhotoBox 是一个照片框（settings.photos 的一项）：写法见 [raster.Box]（同章框）。
type PhotoBox = raster.Box

// MaxPhotos 是照片框的个数上限：当初 edit_ops 的上限是 4 KiB，30 个擦除框、200 个点的网格、20 个章框和别的各项都写满
// （坐标 4 位数、带 batch_id）是 3932 字节，照片框一个 38 字节，4 个正好放得下。现在上限是 32 KiB，照片框也能手画，
// 放宽到 10 个（找照片也留前 10 个；写满的大小见 seals_test.go 的 TestEditOpsSize）。
const MaxPhotos = 10

// photoFeatherMM：照片框外这么宽的一圈从只按纸色归一逐渐过渡到照常白化（毫米，按原图 DPI 换算）。
const photoFeatherMM = 1.0

// photoPaperLo、photoPaperHi：照片框里按纸色归一后亮度 ≥ photoPaperHi 的像素（和纸一样亮）照常白化，≤ photoPaperLo 的只归一，
// 之间逐渐过渡（[photoKeep]）。纸色是格子里亮度 90% 分位以上的平均，纸面归一后多在 245～255；真实件的证件照里亮于 232 的不到 2%
// （白领子、高光），框里夹着的纸九成亮于 240。
const (
	photoPaperLo = 232
	photoPaperHi = 248
)

// validPhotos 校验 settings.photos：最多 MaxPhotos 个，x、y 不是负数，宽高大于 0（超出图的生成时不算，这里不查）。
func validPhotos(photos []PhotoBox) error {
	if len(photos) > MaxPhotos {
		return invalid("照片框最多 %d 个，现在是 %d 个", MaxPhotos, len(photos))
	}
	for _, b := range photos {
		if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 {
			return invalid("照片框不对（x、y 不能是负数，宽高要大于 0）")
		}
	}
	return nil
}

// samePhotos：两组照片框生成的结果一样（不看先后；没有框的 nil 和空的一样）。
func samePhotos(a, b []PhotoBox) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return a != nil && b != nil && sameBoxSet(a, b)
}

// photoZones 是照片框在某一步的图上的位置（[Settings.photoZonesAt]）：框 [x0, y0, x1, y1)，ramp 是框外过渡的像素数（背景白化用）。
// nil 表示没有照片框（白化、去噪点、二值化照旧）。
type photoZones struct {
	boxes [][4]int
	ramp  int
}

// photoZonesAt 把 st.Photos 换到这一步的图上（同 [Settings.sealZonesAt]：w×h 是旋转、纠斜、弯曲矫正之后、擦除和裁剪之前的图，
// 结果是裁掉之后的图上的框），mm 是这张图上每毫米的像素数。没有框、框都在图外时返回 nil。
func (st Settings) photoZonesAt(info imagehdr.Info, w, h int, mm float64) *photoZones {
	if len(st.Photos) == 0 {
		return nil
	}
	boxes, _, _ := st.zoneBoxes(st.Photos, info, w, h)
	if len(boxes) == 0 {
		return nil
	}
	return &photoZones{boxes: boxes, ramp: max(1, int(math.Round(photoFeatherMM*mm)))}
}

// weights 把第 y 行每个像素保住照片的程度（0～256：0 照常白化，256 只按纸色归一）写进 out（长是图宽）：框里是 256；框外离框
// d 个像素（1 ≤ d ≤ ramp，横竖取大的）的是 (2·(ramp − d) + 1)·128 / ramp，再远是 0；几个框重叠的取大的。过渡放在框外：版面
// 模型的框常常比照片小一点，照片边上露出框的一两毫米也逐渐保住，框外的纸归一后本来就接近白（混进去也是白的）。这一行没有框
// （连同过渡）时不动 out、返回 false。
func (z *photoZones) weights(y int, out []int32) bool {
	hit := false
	for _, b := range z.boxes {
		dy := max(b[1]-y, y-(b[3]-1), 0)
		if dy > z.ramp {
			continue
		}
		if !hit {
			clear(out)
			hit = true
		}
		for x := max(0, b[0]-z.ramp); x < min(len(out), b[2]+z.ramp); x++ {
			d := max(dy, b[0]-x, x-(b[2]-1))
			w := int32(256)
			if d > 0 {
				w = int32((2*(z.ramp-d) + 1) * 128 / z.ramp)
			}
			out[x] = max(out[x], w)
		}
	}
	return hit
}

// touches：[x0, x1]×[y0, y1]（含两头）和哪个框有重叠。z 为 nil 时总是 false。
func (z *photoZones) touches(x0, y0, x1, y1 int) bool {
	if z == nil {
		return false
	}
	return slices.ContainsFunc(z.boxes, func(b [4]int) bool { return x0 < b[2] && b[0] <= x1 && y0 < b[3] && b[1] <= y1 })
}

// cells 标出和框有重叠的纸色格子（边长 cell 像素，gx × gy 个，按 [gy][gx] 排）。
func (z *photoZones) cells(cell, gx, gy int) []bool {
	out := make([]bool, gx*gy)
	for _, b := range z.boxes {
		for j := b[1] / cell; j <= min(gy-1, (b[3]-1)/cell); j++ {
			for i := b[0] / cell; i <= min(gx-1, (b[2]-1)/cell); i++ {
				out[j*gx+i] = true
			}
		}
	}
	return out
}
