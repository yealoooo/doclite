package imageedit

// 清理（requirements 5.12）：裁剪之后按 去噪点 → 背景白化 →（印章增强，见 seal.go）→（文字增强，见
// textenhance.go）→（亮度对比度 → 灰度，见 adjust.go）→（锐化）→ 二值化的顺序做。预览（缩小图）和保存（全尺寸）
// 同一套算法，尺寸按毫米定、按原图 DPI（没有按 300）和缩小的比例换算成像素。逐像素的运算全是整数（查表、定点数），同一组参数
// 在不同电脑上结果一样。参数是在合成的公文扫描件上调的，拿到真实扫描件后重调下面的常量（后来加了去斑）。
//
// 纸色（[estimateBackground]，去噪点、背景白化共用；改成能跟上阴影时引擎版本换成 doclite-client/2）：图分成约 3 mm 的
// 格子，每格取亮度 90% 分位以上的像素的平均颜色。差不多全白（≥ 253）的像素过半的格子：这种格子占全图一半以上时纸本来就是白的
// （过曝、1 位黑白），算 255；否则是纠斜补的角、涂白的框外，不算。然后（[bgGrid]）：
//  1. 压在粗笔画上的格子取 3×3 里最亮的；但纸色是平的或直线渐变的、颜色像整页的纸的格子用自己的（阴影里取最亮的会抬高一格的
//     落差）；
//  2. 比周围 24 mm 内最亮的格子、或比整页的纸（格子亮度的 90% 分位）暗 25% 以上的（照片、大块深色）先不算；
//  3. 阴影接回来：从像整页的纸的格子一圈圈往外，逐渐暗下去、颜色不变的格子仍算纸（书脊、上下边、一边亮一边暗；照片、大块深色
//     的边是一下子暗下去的，接不进去）；
//  4. 不算的格子用相邻的格子一圈圈补上，再 3×3 平滑两遍（图外按直线外推一圈）；像纸的格子取平滑前后暗的那个（窄的暗带不被
//     旁边抬高）。
// 每个像素的纸色按格子中心双线性插值，图边上最外的格子中心以外按直线外推。所以纸色是局部的：发黄、发灰、光照不匀、斑驳、
// 阴影都跟着走。
//
// 去噪点（[despeckle]）：比纸色暗 20% 以上的像素算"墨"，按 8 连通分块。块的"芯"（比纸色和块里最暗的中间还暗的像素，
// 大致是肉眼看到的点，不受模糊的影响）的外接框的长边不超过这一档的尺寸（小 0.3 mm、中 0.6 mm、大 1.0 mm，多给 1 像素）
// 的块是候选。候选同时满足下面三条才去掉：
//   - 孤立：外接框四周 max(0.5 mm, 6 × 芯的长边) 以内没有"大块"（不是候选的墨：字、表格线、红章）——标点、笔画的点
//     离旁边的字不超过它自己的 6 倍（三号字的"·"0.6 mm、离字约 2.6 mm）；
//   - 不成对：外接框相距 2.5 倍长边以内、合起来超过这一档尺寸的另一个候选没有——"；"的点和逗号、"："的两个点留下；
//   - 不成串：同一行（或列）上、中心相距 10 倍长边以内、大小相差不到 2 倍的候选不到 2 个——省略号、点线、虚线留下。
// 去掉的块连同外面一圈像素填成它周围（外接框外第 3 圈、不是墨的像素）的平均颜色，就是纸色，发黄的纸上不留白点。
// 彩色图另去黄褐色的斑（[speckle.stains]，在去小墨点之前做，引擎换成 doclite-client/3）：真实件上约 1 mm 的霉斑、锈斑颜色浅，大部分比纸色暗
// 不到 20%，算墨的只有中间几个像素、还碎成几块，上面三条看到的是挨在一起的碎点（不孤立、成对），去不掉（0002/0168、0001/0006）。
// 这里按纸色归一后偏黄褐（G − B、R − B 都 ≥ stainYB）、比纸色暗 8% 以上的像素另外分块，外接框长边不超过这一档尺寸的 stainK 倍
// （中 1.5 mm）、最暗处比纸色暗 15% 以上、四周 max(1 mm, 3 × 长边) 以内没有别的墨（字、线、印章）和大的斑、周围是平的纸（四条边
// 平均亮度差不到 4%）的整块连同边上淡的一圈填成周围的颜色。黑、灰、蓝、红的字和标点不是黄褐色，靠着字的斑留着；202 页真实件上
// 去掉约 1500 处斑，没有碰到字和标点（满纸麻点的图纸上，密的一片和图上的网纹分不开，照旧不去）。
//
// 有照片框时（photos.go）：纸色里和框重叠的格子当作不知道（由框外的纸色补上），去噪点不改框里的像素，背景白化在框里只按
// 纸色归一（和纸一样亮的照常白化），二值化在框里用误差扩散的点（binarize.go）。没有照片框时去噪点、背景白化和原来逐字节一样。
//
// 背景白化（[whitenRaster]）：每个像素各通道除以纸色（归一，纸面变成 255），按这一档的曲线把浅色拉到白：归一后 ≥ 白点的
// 变 255，≤ 拐点的乘一个系数（压暗一点，字更黑），之间用三次 Hermite 曲线平滑接上（小：白点 242、拐点 190、不压暗；
// 中：230、165、×0.92；大：218、150、×0.84）。有颜色的像素（归一后各通道最大减最小 ≥ 56；24–56 之间按比例混合）
// 不走曲线：三个通道按纸色的亮度同一个比例拉亮，色相、饱和度不变——红章、红头、蓝色签字不变灰、不变粉、不变黑；
// 归一后亮度接近、超过白点的（纸上很浅的黄斑）不管有没有颜色都走曲线（所以很淡的章也会被拉白；同时开了印章增强时淡的红、
// 蓝、紫不拉白，留给印章增强）。灰度图只有曲线；1 位黑白的原图不白化。
//
// 二值化（[binarize]，binarize.go）：在前面几步之后的亮度上，手动是整页一个阈值，亮度 < 阈值的变黑、其余变白；自动按
// 纸色归一后用局部的阈值（Sauvola）定，照片框里用误差扩散的点（自动、手动都是）。彩色图先按 0.299/0.587/0.114 转灰度（和解码成灰度
// 同一个公式），红章会变黑。

import (
	"math"
	"slices"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// 档位：去噪点的尺寸（芯的外接框的长边，毫米）、背景白化的曲线（归一后的白点、拐点、拐点以下压暗到 /256）。
var (
	despeckleMM = map[string]float64{"small": 0.3, "medium": 0.6, "large": 1.0}
	whitenCurve = map[string]curve{"small": {242, 190, 256}, "medium": {230, 165, 236}, "large": {218, 150, 215}}
)

// curve 是背景白化的曲线：归一后 ≥ white 的变 255；≤ knee 的乘 dark/256（压暗，256 是不变）；之间是三次 Hermite。
type curve struct{ white, knee, dark int }

const (
	// defaultDPI：原图没写 DPI 时按它换算毫米。
	defaultDPI = 300

	// bgCellMM：纸色格子的边长（毫米）；bgValidMM、bgValidRatio：比周围 bgValidMM 内最亮的格子暗于 bgValidRatio/256 的
	// 格子不算纸；bgSaturated：亮度 ≥ 它的像素算"全白"（纠斜补的角、涂白的地方、过曝），一格里过半是全白的不算。
	bgCellMM     = 3.0
	bgValidMM    = 24.0
	bgValidRatio = 192
	bgSaturated  = 253
	// bgLinearTol：格子不比任何一对对边两格的平均暗 bgLinearTol/256 以上就用自己的值（纸色平的、直线渐变的地方）。
	bgLinearTol = 2
	// 阴影接回纸面（[growShadow]）：每一步暗下去的不超过前一步的 bgGrowRatio/2 倍加纸色的 bgGrowSlack/256，
	// 各通道按亮度归一后和前一格相差不到 bgGrowColor/256。
	bgGrowRatio = 3
	bgGrowSlack = 10
	bgGrowColor = 24
	// bgSourceRatio：亮度不低于整页的纸的 bgSourceRatio/256、颜色和整页的纸相差不到 bgPageColor/256 的格子才从它往外接阴影；
	// 颜色像整页的纸的格子才用 bgLinearTol 的规则。
	bgSourceRatio = 230
	bgPageColor   = 48

	// inkRatio：亮度 < 纸色 × inkRatio/256 的像素算墨（去噪点用）。
	inkRatio = 205
	// isolateMinMM、isolateK：候选外接框四周 max(isolateMinMM, isolateK × 长边) 以内没有大块才算孤立。
	isolateMinMM = 0.5
	isolateK     = 6
	// chainK、chainMin：中心相距 chainK × 长边以内、同一行或列上、大小相差不到 2 倍的候选有 chainMin 个就算成串。
	chainK   = 10
	chainMin = 2
	// pairK：两个候选的外接框相距不到 pairK × 较大的长边、合起来比这一档的尺寸大，算一个标点的两部分（"；""："）。
	pairK = 2.5
	// fillRing：填色取外接框外第几圈像素的平均。
	fillRing = 3
	// 黄褐色的斑（[speckle.stains]）：尺寸是这一档的 stainK 倍（外接框，含淡的一圈；中 1.5 mm）；按纸色归一后亮度在
	// [stainDark, stainLum) 之间、G − B 和 R − B 都 ≥ stainYB 的像素算斑；最暗处要比纸色暗 stainVisible；四周
	// max(stainGapMM, stainGapK × 长边) 以内没有别的墨和大的斑。
	stainK       = 2.5
	stainLum     = 235
	stainDark    = 110
	stainYB      = 16
	stainVisible = 38
	stainGapMM   = 1.0
	stainGapK    = 3
	stainSideTol = 10
	stainHalo    = 2
	// 去噪点的上限（密密麻麻的小点——网点、底纹、撒盐的噪点——每个点一条记录，检查范围按毫米放大，内存和时间都没有
	// 上界）。正常的页（字、标点、零星的噪点）离它们很远（见 [despeckle]）：
	//   - 墨块（分块时的临时块号）超过 像素数 / despeckleBlobArea 个：整页不去噪点；
	//   - 检查候选（算芯、看孤立、成串、成对）扫过的像素和比较的次数超过 像素数 × despeckleWorkPerPx：停下，剩下的候选不去。
	despeckleBlobArea  = 32
	despeckleWorkPerPx = 64

	// autoPaper：整页一个阈值（[globalThreshold]：自动二值化返回的阈值、按纸色归一后的整页阈值）不低于纸面亮度（亮度的中位数）
	// × autoPaper/256（Otsu 在浅色字上切得太低）。
	autoPaper = 192

	// chromaLo、chromaHi：归一后各通道最大减最小 ≤ chromaLo 算没有颜色（走曲线），≥ chromaHi 算有颜色（保持）。
	chromaLo = 24
	chromaHi = 56
	// lightGate：归一后亮度在 [白点 − lightGate, 白点] 之间的有颜色的像素逐渐也走曲线，≥ 白点的全走。
	lightGate = 16
)

// whitenLUT 是各档的曲线（归一后的值 → 输出）。
var whitenLUT = func() map[string]*[256]byte {
	out := map[string]*[256]byte{}
	for name, c := range whitenCurve {
		out[name] = curveLUT(c)
	}
	return out
}()

// curveLUT：v ≥ white → 255；v ≤ knee → v·dark/256；之间是三次 Hermite：起点 (knee, y0 = knee·dark/256) 斜率 dark/256，
// 终点 (white, 255) 斜率 0。设 a = v − knee、D = white − knee、t = a/D：
// out = (2t³ − 3t² + 1)·y0 + (t³ − 2t² + t)·D·dark/256 + (3t² − 2t³)·255，乘 256·D³ 后全是整数（四舍五入）。
func curveLUT(c curve) *[256]byte {
	var lut [256]byte
	D, K, dn := int64(c.white-c.knee), int64(c.knee), int64(c.dark)
	for v := range lut {
		switch {
		case v >= c.white:
			lut[v] = 255
		case v <= c.knee:
			lut[v] = byte((int64(v)*dn + 128) >> 8)
		default:
			a := int64(v) - K
			num := (2*a*a*a-3*a*a*D+D*D*D)*K*dn + (a*a*a-2*a*a*D+a*D*D)*D*dn + (3*a*a*D-2*a*a*a)*255*256
			den := 256 * D * D * D
			lut[v] = byte(min(255, (num+den/2)/den))
		}
	}
	return &lut
}

// hasCleanup：开了去噪点、背景白化、印章增强、文字增强、亮度对比度、灰度、锐化、二值化中的哪一项
// （裁剪之后的几步），或有局部处理的框。
func (st Settings) hasCleanup() bool {
	return st.Despeckle != nil || st.Whiten != nil || st.Flatten != nil || st.Seal != nil || st.TextEnhance != nil || st.Binarize != nil ||
		st.Adjust != nil || st.Grayscale || st.Sharpen != nil || st.Areas != nil
}

// PxPerMM 是图上每毫米的像素数：原图 DPI（没有按 300，超过 maxAlgorithmDPI 的按它）× 缩小的比例（全尺寸是 1）。
func PxPerMM(dpi int, scale float64) float64 {
	return float64(algorithmDPI(dpi)) / 25.4 * scale
}

// maxAlgorithmDPI 是算法按毫米换算像素时 DPI 的上限：文件里写的 DPI 不可信（PNG 的 pHYs 能写到上亿 dpi），按毫米定的
// 尺寸（锐化的 σ、去噪点的范围、文字增强的半径、纸色格子……）跟着放大，内存、时间都没有上界。真实的扫描件（档案 300–600 dpi，
// 平板扫描仪的光学分辨率最高 4800）都不超过它，结果不变；写进输出的 DPI 照抄原图，不受它影响。
const maxAlgorithmDPI = 4800

// algorithmDPI 是算法用的 DPI：没写（≤ 0）按 defaultDPI，超过 maxAlgorithmDPI 的按它。
func algorithmDPI(dpi int) int {
	if dpi <= 0 {
		return defaultDPI
	}
	return min(dpi, maxAlgorithmDPI)
}

// cleanup 按 st 在 r 上依次去噪点、背景白化、印章增强、文字增强、亮度对比度、灰度、
// 锐化、二值化，返回结果和二值化的阈值（没开为 0）。owned 为 false 时 r 不能改（是调用方的图，例如预览缓存着的
// 缩小图），要就地改时先复制一份（锐化自己读 r 写新图，不用先复制）。info 是原图的文件头（DPI、是不是 1 位黑白），scale 是缩小的
// 比例。1 位黑白的原图不白化、不做文字增强、不锐化。开了二值化的彩色图一开始就转灰度（原来的做法，之后几步都在灰度上做，
// 印章增强因此不做）；只开了灰度的彩色图在亮度对比度之后才转。只有文字增强会出错（模型用不了：model_unavailable）。seals 是
// 章框在这张图上的位置（nil：参数里没有 seals，按颜色），背景白化保住淡章、印章增强、文字增强不加深印章色都只在框里。
// photos 是照片框在这张图上的位置（nil：没有照片框，照旧），纸色、去噪点、背景白化按它保住照片（见文件开头），二值化在框里
// 用误差扩散的点（binarize.go）。areas 是局部处理的框换到这张图上的换算（areas.go；nil：参数里没有 areas）：去噪点、
// 文字增强、亮度对比度、锐化在各自那一步按框做。返回的阈值：手动是参数里的，自动是整页一个阈值的等价值（切到手动时的起点）。
func (e *Env) cleanup(r *raster.Raster, owned bool, st Settings, sg *stage) (*raster.Raster, int, error) {
	mm, bilevelSrc, photos := sg.mm, isBilevelSource(sg.info), sg.photos
	if st.Binarize != nil && r.Ch == 3 {
		r, owned = toGray(r), true
	}
	var boxes Areas // 局部处理的框（没有时是空的，下面各步照原来的做）
	if sg.areas != nil && st.Areas != nil {
		boxes = *st.Areas
	}
	whiten := st.Whiten != nil && !bilevelSrc
	flatten := st.Flatten != nil && !whiten && !bilevelSrc
	seal := st.Seal != nil && r.Ch == 3
	text := st.textOn() && !bilevelSrc
	despeck := st.despeckleOn()
	if !owned && (despeck || whiten || flatten || seal || text || st.adjustOn() || st.Binarize != nil) {
		r, owned = r.Clone(), true
	}
	if despeck || whiten || flatten {
		bg := estimatePaper(r, mm, false, photos)
		if st.Despeckle != nil {
			if why := despeckle(r, bg, despeckleMM[*st.Despeckle]*mm, mm, photos); why != "" && e.log != nil {
				e.log.Info("去噪点："+why, "w", r.W, "h", r.H)
			}
		}
		if len(boxes.Despeckle) > 0 {
			e.despeckleAreas(r, bg, st.Despeckle, boxes.Despeckle, sg)
		}
		if whiten {
			whitenRaster(r, bg, *st.Whiten, seal, sg, nil)
		} else if flatten {
			if fm := flattenOf(r, bg, *st.Flatten); fm != nil {
				whitenRaster(r, bg, flattenLevel, seal, sg, fm)
			}
		}
	}
	if seal {
		sealEnhance(r, *st.Seal, mm, sg.seals)
	}
	if text {
		var layers []*areaLayer
		if len(boxes.TextEnhance) > 0 {
			layers = levelLayers(st.TextEnhance, boxes.TextEnhance, sg.areas, textRampMM10)
		}
		if err := e.textEnhance(r, st.TextEnhance, layers, sg); err != nil {
			return nil, 0, err
		}
	}
	if len(boxes.Adjust) > 0 {
		adjustAreas(r, st.Adjust, boxes.Adjust, sg.areas)
	} else if a := st.Adjust; a != nil {
		applyLUT(r, adjustLUT(a.Brightness, a.Contrast))
	}
	if st.Grayscale && r.Ch == 3 {
		r, owned = toGray(r), true
	}
	if !bilevelSrc {
		if len(boxes.Sharpen) > 0 {
			r = sharpenAreas(r, owned, st.Sharpen, boxes.Sharpen, sg)
		} else if st.Sharpen != nil {
			r = sharpen(r, owned, *st.Sharpen, sg.info.DPI, sg.scale)
		}
	}
	t := 0
	if b := st.Binarize; b != nil {
		if bilevelSrc {
			t = binarizeGlobal(r, b.Threshold) // 原图本来就是黑白的：整页一个阈值，结果和原图一样（binarize.go）
		} else {
			t = binarize(r, b.Threshold, mm, photos)
		}
	}
	return r, t, nil
}

// toGray 把 RGB 转成灰度（新的一张）。
func toGray(r *raster.Raster) *raster.Raster {
	out := raster.New(r.W, r.H, 1)
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		for i := y0 * r.W; i < y1*r.W; i++ {
			p := r.Pix[i*3 : i*3+3]
			out.Pix[i] = raster.Luma(p[0], p[1], p[2])
		}
	})
	return out
}

// background 是估计出来的纸色：gx×gy 个格子（边长 cell 像素），每格每通道的值是 16 倍（插值用的精度）。
// 通道：灰度图 1 个（亮度）；RGB 图 4 个（R、G、B、亮度）。
type background struct {
	cell, gx, gy, nc int
	v                []int32 // [(gy·gx + gx) · nc + c]
	page             []int32 // 整页的纸色（×16，nc 个：灰度图是亮度，RGB 图是 R、G、B、亮度；[bgGrid.pagePaper]）
}

// 背景平滑（settings.flatten，M29-3）：按背景白化小档的曲线把纸面拉平，再染回整页的纸色，和原图按强度混合。
const (
	flattenLevel = "small"
	// flattenDarkPage：整页的纸比这个暗（照片、夜景、深色的图）时不做。
	flattenDarkPage = 140
	// flattenPaperPct：亮度到整页的纸的 80% 的像素不到这个百分比（大半是照片、深色的图，不是纸）时不做。
	flattenPaperPct = 50
)

// flattenMix 是背景平滑：白化的结果乘 tint/255（染回整页的纸色），再和原来的像素按 mix/256 混合。
type flattenMix struct {
	tint [3]int32
	mix  int32
}

// flattenOf：r 上强度 strength（1～100）的背景平滑；纸面太暗、大半不是纸、不知道整页的纸色时是 nil（不做）。
func flattenOf(r *raster.Raster, bg *background, strength int) *flattenMix {
	if bg == nil || len(bg.page) == 0 || bg.page[len(bg.page)-1] < flattenDarkPage*16 {
		return nil
	}
	gate := int(bg.page[len(bg.page)-1]) * 80 / 100 / 16
	step := max(1, min(r.W, r.H)/300) // 隔几个像素数一个，几万个就够
	paper, all := 0, 0
	for y := step / 2; y < r.H; y += step {
		for x := step / 2; x < r.W; x += step {
			all++
			if pixLuma(r, y*r.W+x) >= gate {
				paper++
			}
		}
	}
	if paper*100 < all*flattenPaperPct {
		return nil
	}
	f := &flattenMix{mix: int32(strength) * 256 / MaxFlatten}
	for k := range 3 {
		f.tint[k] = min(255, (bg.page[min(k, len(bg.page)-1)]+8)/16)
	}
	return f
}

// apply：通道 k 原来是 orig、白化成 white 时背景平滑的结果；f 为 nil 时就是 white（背景白化）。
func (f *flattenMix) apply(orig, white byte, k int) byte {
	if f == nil {
		return white
	}
	t := int32(white) * f.tint[k] / 255
	return byte(int32(orig) + (t-int32(orig))*f.mix/256)
}

// cellAt 是像素 (x, y) 所在格子的各通道（不插值）。
func (b *background) cellAt(x, y int) []int32 {
	c := min(y/b.cell, b.gy-1)*b.gx + min(x/b.cell, b.gx-1)
	return b.v[c*b.nc : c*b.nc+b.nc]
}

// paperGrid 是纸色格子的公共部分（清理的纸色 [estimateBackground]、书脊阴影的纸面亮度共用）：图分成 cell 像素的格子
// （gx × gy 个，按 [gy][gx] 排），每格数亮度。差不多全白（≥ bgSaturated）的像素占一半以上的格子是"全白"的：这种格子占全图
// 一半以上时纸本来就是白的（过曝、1 位黑白），算 255；否则是纠斜、弯曲矫正补的白、涂白的框外，不算（−1）。其余格子是不全白的
// 像素亮度的 90% 分位（字只占格子的一小部分）。each（可为 nil）在算出一格的分位之后调用（各行格子并行；c 是格子的下标，
// [x0, x1)×[y0, y1) 是它的范围，p 是分位）。
func paperGrid(r *raster.Raster, cell, gx, gy int, each func(c, x0, y0, x1, y1, p int)) []int {
	level := make([]int, gx*gy)
	saturated := make([]bool, gx*gy)
	parallel.For(gy, 4, func(j0, j1 int) {
		var hist [256]int32
		for j := j0; j < j1; j++ {
			for i := 0; i < gx; i++ {
				x0, y0 := i*cell, j*cell
				x1, y1 := min(r.W, x0+cell), min(r.H, y0+cell)
				clear(hist[:])
				total, sat := 0, 0
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						l := pixLuma(r, y*r.W+x)
						total++
						if l >= bgSaturated {
							sat++
						} else {
							hist[l]++
						}
					}
				}
				c := j*gx + i
				if 2*sat >= total {
					saturated[c] = true
					continue
				}
				// 非全白像素的 90% 分位
				want := int32((total - sat) - (total-sat)*9/10)
				p, acc := 0, int32(0)
				for v := bgSaturated - 1; v >= 0; v-- {
					acc += hist[v]
					if acc >= max(1, want) {
						p = v
						break
					}
				}
				level[c] = p
				if each != nil {
					each(c, x0, y0, x1, y1, p)
				}
			}
		}
	})
	nsat := 0
	for _, v := range saturated {
		if v {
			nsat++
		}
	}
	for c, v := range saturated {
		if v {
			if 2*nsat >= len(saturated) {
				level[c] = 255
			} else {
				level[c] = -1
			}
		}
	}
	return level
}

// estimateBackground 估计每个格子的纸色（算法见文件开头）。
func estimateBackground(r *raster.Raster, mm float64) *background {
	return estimatePaper(r, mm, false, nil)
}

// estimatePaper 同 [estimateBackground]。strict 时只把像整页的纸的格子（含接上来的阴影）当纸，照片里浅色的部分也用旁边的
// 纸色补（印章增强用：照片里每处都按周围的纸归一，不会一块按纸、一块按照片自己的颜色，出一块块的斑）。photos 不为 nil 时
// 和照片框重叠的格子当作不知道（同纠斜补的角），由框外的纸色补上。
func estimatePaper(r *raster.Raster, mm float64, strict bool, photos *photoZones) *background {
	cell := max(4, int(math.Round(bgCellMM*mm)))
	gx, gy := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	nc := 1
	if r.Ch == 3 {
		nc = 4
	}
	g := bgGrid{gx: gx, gy: gy, nc: nc}
	n := gx * gy
	val := make([]int32, n*nc) // 格子的纸色（×16）
	known := make([]bool, n)
	// 不全白的格子：亮度在 90% 分位以上（不算全白的）像素的平均颜色。
	level := paperGrid(r, cell, gx, gy, func(c, x0, y0, x1, y1, p int) {
		var sum [4]int64
		cnt := int64(0)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				k := y*r.W + x
				l := pixLuma(r, k)
				if l < p || l >= bgSaturated {
					continue
				}
				cnt++
				if r.Ch == 3 {
					q := r.Pix[k*3 : k*3+3]
					sum[0] += int64(q[0])
					sum[1] += int64(q[1])
					sum[2] += int64(q[2])
					sum[3] += int64(l)
				} else {
					sum[0] += int64(l)
				}
			}
		}
		for k := 0; k < nc; k++ {
			val[c*nc+k] = int32((sum[k]*16 + cnt/2) / cnt)
		}
		known[c] = true
	})
	// 全白的格子过半（paperGrid 给 255）：纸本来就是白的，全白的格子就是纸；不到一半的（−1）不算，用旁边的纸色补。
	for c, v := range level {
		if v == 255 {
			for k := 0; k < nc; k++ {
				val[c*nc+k] = 255 * 16
			}
			known[c] = true
		}
	}
	if photos != nil {
		for c, in := range photos.cells(cell, gx, gy) {
			known[c] = known[c] && !in
		}
	}
	page, pageColor := g.pagePaper(val, known)
	mx := g.robust(val, known, pageColor)
	paper := g.valid(mx, known, page)
	plain := g.growShadow(mx, known, paper, page, pageColor)
	if strict {
		paper = plain
	}
	g.fill(mx, slices.Clone(paper))
	g.smooth(mx, plain)
	return &background{cell: cell, gx: gx, gy: gy, nc: nc, v: mx, page: pageColor}
}

// bgGrid 是纸色格子（gx × gy 个，按 [gy][gx] 排，每格 nc 个值：灰度图是亮度，RGB 图是 R、G、B、亮度，都是 16 倍）上的几步。
type bgGrid struct{ gx, gy, nc int }

func (g bgGrid) lum(v []int32, c int) int32 { return v[c*g.nc+g.nc-1] }

func (g bgGrid) at(v []int32, c int) []int32 { return v[c*g.nc : c*g.nc+g.nc] }

// sameColor：两个颜色按亮度归一后各通道相差不到 tol/256（同一种纸，亮一点暗一点）。灰度图总是 true。
func (g bgGrid) sameColor(x, y []int32, tol int64) bool {
	if g.nc == 1 {
		return true
	}
	lx, ly := int64(x[3]), int64(y[3])
	for k := 0; k < 3; k++ {
		a, b := int64(x[k])*ly, int64(y[k])*lx
		if abs64(a-b)*256 > max(a, b)*tol {
			return false
		}
	}
	return true
}

// inside：(i, j) 在格子里。
func (g bgGrid) inside(i, j int) bool { return i >= 0 && j >= 0 && i < g.gx && j < g.gy }

// pagePaper 是整页的纸：有值的格子亮度的 90% 分位，和亮度不低于它的格子的平均颜色。
func (g bgGrid) pagePaper(v []int32, known []bool) (int32, []int32) {
	var lums []int32
	for c, k := range known {
		if k {
			lums = append(lums, g.lum(v, c))
		}
	}
	color := make([]int32, g.nc)
	if len(lums) == 0 {
		return 0, color
	}
	slices.Sort(lums)
	page := lums[len(lums)*9/10]
	var sum [4]int64
	cnt := int64(0)
	for c, k := range known {
		if k && g.lum(v, c) >= page {
			cnt++
			for i, x := range g.at(v, c) {
				sum[i] += int64(x)
			}
		}
	}
	for i := range color {
		color[i] = int32(sum[i] / cnt)
	}
	return page, color
}

// robust 处理压在粗笔画上的格子：取 3×3 里最亮的格子（带上它的颜色）。和整页的纸同色、纸色平的或直线渐变的格子（自己不比
// 任何一对对边两格的平均暗 bgLinearTol/256 以上）用自己的：阴影里取最亮的会抬高一格的落差。角上没有成对的对边
// 格子，改用往里两格的直线外推（几个方向里小的）。颜色不像纸的（照片）照旧取最亮的。
func (g bgGrid) robust(val []int32, known []bool, pageColor []int32) []int32 {
	gx, gy, nc := g.gx, g.gy, g.nc
	mx := make([]int32, len(val))
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			c := j*gx + i
			if !known[c] {
				continue
			}
			best := c
			for jj := j - 1; jj <= j+1; jj++ {
				for ii := i - 1; ii <= i+1; ii++ {
					if cc := jj*gx + ii; g.inside(ii, jj) && known[cc] && g.lum(val, cc) > g.lum(val, best) {
						best = cc
					}
				}
			}
			pair := int32(-1) // 对边两格亮度和的最大值（角上：往里两格外推的值的两倍，取小的）
			for _, d := range [4][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}} {
				a, b := (j+d[1])*gx+i+d[0], (j-d[1])*gx+i-d[0]
				if g.inside(i+d[0], j+d[1]) && g.inside(i-d[0], j-d[1]) && known[a] && known[b] {
					pair = max(pair, g.lum(val, a)+g.lum(val, b))
				}
			}
			if pair < 0 {
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					a, b := (j+d[1])*gx+i+d[0], (j+2*d[1])*gx+i+2*d[0]
					if g.inside(i+2*d[0], j+2*d[1]) && known[a] && known[b] {
						if e := 2 * (2*g.lum(val, a) - g.lum(val, b)); pair < 0 || e < pair {
							pair = max(0, e)
						}
					}
				}
			}
			if pair >= 0 && g.lum(val, c)*512 >= pair*(256-bgLinearTol) && g.sameColor(g.at(val, c), pageColor, bgPageColor) {
				best = c
			}
			copy(mx[c*nc:c*nc+nc], g.at(val, best))
		}
	}
	return mx
}

// valid 是算作纸的格子：有值、亮度不比周围 bgValidMM 内最亮的格子、也不比整页的纸 page 暗 25% 以上（照片、大块深色不算；
// 整页的纸是后来加的：大照片的中间离纸面超过 bgValidMM，周围最亮的也是照片）。阴影由 [bgGrid.growShadow] 接回来。
// 周围最亮的用可分离的最大值滤波（没有值的格子当 0）。
func (g bgGrid) valid(mx []int32, known []bool, page int32) []bool {
	gx, gy := g.gx, g.gy
	rad := max(1, int(math.Round(bgValidMM/bgCellMM)))
	rowMax := make([]int32, gx*gy)
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			var m int32
			for ii := max(0, i-rad); ii <= min(gx-1, i+rad); ii++ {
				if c := j*gx + ii; known[c] {
					m = max(m, g.lum(mx, c))
				}
			}
			rowMax[j*gx+i] = m
		}
	}
	paper := make([]bool, gx*gy)
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			m := page
			for jj := max(0, j-rad); jj <= min(gy-1, j+rad); jj++ {
				m = max(m, rowMax[jj*gx+i])
			}
			c := j*gx + i
			paper[c] = known[c] && g.lum(mx, c)*256 >= m*bgValidRatio
		}
	}
	return paper
}

// growShadow 把阴影接回纸面，就地改 paper。书脊、上下边、一边暗的页上阴影深处比周围最亮的暗得多，但是从纸面
// 逐渐暗下去的；照片、大块深色的边是一下子暗下去的。所以从纸面一圈圈往外接（上下左右）：这一步暗下去的不超过前一步（同一方向
// 再往外一格到这一格）的 bgGrowRatio/2 倍加上纸色的 bgGrowSlack/256，颜色和前一格同色（[bgGrid.sameColor]，bgGrowColor）。
// 起点只用像整页的纸的格子（亮度不低于 page 的 bgSourceRatio/256、和整页的纸同色）和接上来的格子：照片里浅色的部分（浅蓝的底、
// 人脸）虽然算纸，但不从它们往外接。每一圈只看上一圈的结果，和扫描的先后无关。返回像整页的纸的格子（起点和接上来的）。
func (g bgGrid) growShadow(v []int32, known, paper []bool, page int32, pageColor []int32) []bool {
	gx, gy := g.gx, g.gy
	lum := func(c int) int64 { return int64(g.lum(v, c)) }
	src := make([]bool, len(paper))
	for c, k := range paper {
		src[c] = k && lum(c)*256 >= int64(page)*bgSourceRatio && g.sameColor(g.at(v, c), pageColor, bgPageColor)
	}
	next := make([]bool, len(paper))
	for changed := true; changed; {
		changed = false
		copy(next, src)
		for j := 0; j < gy; j++ {
			for i := 0; i < gx; i++ {
				c := j*gx + i
				if src[c] || !known[c] {
					continue
				}
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					ni, nj := i-d[0], j-d[1] // 前一格（靠纸面那边）
					nb := nj*gx + ni
					if !g.inside(ni, nj) || !src[nb] {
						continue
					}
					var step0 int64
					if pi, pj := ni-d[0], nj-d[1]; g.inside(pi, pj) && known[pj*gx+pi] {
						step0 = max(0, lum(pj*gx+pi)-lum(nb))
					}
					if (lum(nb)-lum(c))*2 <= step0*bgGrowRatio+lum(nb)*bgGrowSlack/128 &&
						g.sameColor(g.at(v, c), g.at(v, nb), bgGrowColor) {
						next[c], changed = true, true
						break
					}
				}
			}
		}
		copy(src, next)
	}
	for c, k := range src {
		paper[c] = paper[c] || k
	}
	return src
}

// knownAround 是格子 (i, j) 周围 3×3 里（含自己）ok 的格子的个数和各通道的和。
func (g bgGrid) knownAround(mx []int32, ok []bool, i, j int) (sum [4]int64, cnt int64) {
	for jj := j - 1; jj <= j+1; jj++ {
		for ii := i - 1; ii <= i+1; ii++ {
			if cc := jj*g.gx + ii; g.inside(ii, jj) && ok[cc] {
				cnt++
				for k, x := range g.at(mx, cc) {
					sum[k] += int64(x)
				}
			}
		}
	}
	return sum, cnt
}

// fill：不算的格子用相邻（8 邻）算了的格子的平均一圈圈补上；一个都没有时是白色。ok 是算了的格子（会被改）。
func (g bgGrid) fill(mx []int32, ok []bool) {
	gx, gy, nc := g.gx, g.gy, g.nc
	if !slices.Contains(ok, true) {
		for i := range mx {
			mx[i] = 255 * 16
		}
		return
	}
	next := make([]bool, len(ok))
	for changed := true; changed; {
		changed = false
		copy(next, ok)
		for j := 0; j < gy; j++ {
			for i := 0; i < gx; i++ {
				c := j*gx + i
				if ok[c] {
					continue
				}
				if sum, cnt := g.knownAround(mx, ok, i, j); cnt > 0 {
					for k := 0; k < nc; k++ {
						mx[c*nc+k] = int32((sum[k] + cnt/2) / cnt)
					}
					next[c], changed = true, true
				}
			}
		}
		ok, next = next, ok
	}
}

// gridTap 是一个方向上第 i 格（可以在图外一格）由哪几格、按什么权重得到：图内是它自己；图外是 2 × 边上的 − 里面一格（只有一格时
// 就是边上的）。角外两个方向的权重相乘。
func gridTap(i, cnt int) (idx [2]int, w [2]int64, m int) {
	if i >= 0 && i < cnt {
		return [2]int{i}, [2]int64{1}, 1
	}
	a := min(max(i, 0), cnt-1)
	if b := 2*a - i; b >= 0 && b < cnt {
		return [2]int{a, b}, [2]int64{2, -1}, 2
	}
	return [2]int{a}, [2]int64{1}, 1
}

// box3 是格子 (i, j) 周围 3×3 各通道的和（图外的格子按 [gridTap] 外推）。
func (g bgGrid) box3(cur []int32, i, j int) (sum [4]int64) {
	for jj := j - 1; jj <= j+1; jj++ {
		ys, wy, my := gridTap(jj, g.gy)
		for ii := i - 1; ii <= i+1; ii++ {
			xs, wx, mxn := gridTap(ii, g.gx)
			for a := 0; a < my; a++ {
				for b := 0; b < mxn; b++ {
					wt := wy[a] * wx[b]
					for k, x := range g.at(cur, ys[a]*g.gx+xs[b]) {
						sum[k] += wt * int64(x)
					}
				}
			}
		}
	}
	return sum
}

// smooth 平滑两遍（3×3 平均；图外的一圈按直线外推：2 × 边上的格子 − 里面一格，渐变到图边不被抬高）。像整页的纸的格子（plain，
// 含接上来的阴影）再取平滑前后亮度小的那个：平滑只把纸色往暗里改，书脊最暗的那条这种窄的暗带不被旁边抬高（抬高了
// 纸面发灰，压低了只是更白）；别的格子（补出来的、照片里浅色的部分）用平滑后的。
func (g bgGrid) smooth(mx []int32, plain []bool) {
	gx, gy, nc := g.gx, g.gy, g.nc
	raw := slices.Clone(mx)
	cur, tmp := mx, make([]int32, len(mx))
	for range 2 {
		for j := 0; j < gy; j++ {
			for i := 0; i < gx; i++ {
				sum := g.box3(cur, i, j)
				for k := 0; k < nc; k++ {
					tmp[(j*gx+i)*nc+k] = int32(min(255*16, max(16, (sum[k]+4)/9)))
				}
			}
		}
		cur, tmp = tmp, cur
	}
	for c := range plain {
		if !plain[c] || g.lum(raw, c) >= g.lum(cur, c) {
			copy(mx[c*nc:c*nc+nc], g.at(cur, c))
		} else {
			copy(mx[c*nc:c*nc+nc], g.at(raw, c))
		}
	}
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// pixLuma 是第 k 个像素的亮度。
func pixLuma(r *raster.Raster, k int) int {
	if r.Ch == 1 {
		return int(r.Pix[k])
	}
	q := r.Pix[k*3 : k*3+3]
	return int(raster.Luma(q[0], q[1], q[2]))
}

// bgAxis 是一个方向上每个像素在格子中心之间的位置：左（上）边的格子 i0 和右（下）边格子的权重 w（0–256）。
// 格子中心在 (i + ½)·cell；两头外面按最近的格子。
func bgAxis(n, cell, cells int) (i0 []int32, w []int32) {
	i0, w = make([]int32, n), make([]int32, n)
	for x := 0; x < n; x++ {
		num := 2*x + 1 - cell // (x + ½ − cell/2)·2
		if num <= 0 {
			continue
		}
		i := num / (2 * cell)
		if i >= cells-1 {
			i0[x] = int32(cells - 1)
			continue
		}
		i0[x] = int32(i)
		w[x] = int32((num - i*2*cell) * 256 / (2 * cell))
	}
	return i0, w
}

// bgRows 逐行算每个像素的纸色（×16）：先按 y 在上下两行格子之间插值（rowCells，gx·nc 个），再按 x 插值。
type bgRows struct {
	bg       *background
	xi, xw   []int32
	yi, yw   []int32
	rowCells []int32
	px       []int32
}

func (b *background) rows(w, h int) *bgRows {
	xi, xw := bgAxisLinear(w, b.cell, b.gx)
	yi, yw := bgAxisLinear(h, b.cell, b.gy)
	return &bgRows{bg: b, xi: xi, xw: xw, yi: yi, yw: yw}
}

// bgAxisLinear 同 [bgAxis]，但最外面的格子中心外面（图边上半格）按最外两格的直线外推（阴影一直暗到图边时，
// 边上不按半格里面的纸色算，不留一条灰边）：低端 i0 = 0、w < 0，高端 i0 = cells − 2、w > 256。只有一格时不外推。
func bgAxisLinear(n, cell, cells int) (i0 []int32, w []int32) {
	i0, w = bgAxis(n, cell, cells)
	if cells < 2 {
		return i0, w
	}
	for x := 0; x < n; x++ {
		num := 2*x + 1 - cell
		switch {
		case num < 0:
			w[x] = int32(num * 256 / (2 * cell))
		case num/(2*cell) >= cells-1:
			i0[x] = int32(cells - 2)
			w[x] = int32((num - (cells-2)*2*cell) * 256 / (2 * cell))
		}
	}
	return i0, w
}

// at 返回第 y 行的纸色（每像素 nc 个，×16）。每个协程用自己的 bgRows（clone）。
func (br *bgRows) at(y int) []int32 {
	b := br.bg
	nc := b.nc
	if br.rowCells == nil {
		br.rowCells = make([]int32, b.gx*nc)
		br.px = make([]int32, len(br.xi)*nc)
	}
	j0 := int(br.yi[y])
	j1 := min(j0+1, b.gy-1)
	wy := br.yw[y]
	for i := 0; i < b.gx*nc; i++ {
		br.rowCells[i] = (b.v[j0*b.gx*nc+i]*(256-wy) + b.v[j1*b.gx*nc+i]*wy + 128) >> 8
	}
	for x := range br.xi {
		i0 := int(br.xi[x])
		i1 := min(i0+1, b.gx-1)
		wx := br.xw[x]
		for k := 0; k < nc; k++ {
			v := (br.rowCells[i0*nc+k]*(256-wx) + br.rowCells[i1*nc+k]*wx + 128) >> 8
			br.px[x*nc+k] = min(255*16, max(16, v)) // 图边上外推的可能出界
		}
	}
	return br.px
}

// paperRowBuffers 是 w×h 的图上逐行取纸色（[background.rows]：去噪点、背景白化、印章增强、文字增强、自动二值化用）时和边长成正比的
// 缓冲一共的字节，内存估算用（极宽很矮、极高很窄的图上它比图本身大得多）：每列、每行的插值位置和权重（各 8 字节），每段
// （最多 8 段同时）一行纸色（每列最多 4 个通道 × 4 字节）；二值化（binarize.go）每段另有一行列和、平方和（每列 8 字节）。
func paperRowBuffers(w, h int, binarize bool) int64 {
	workers := parallel.MaxSegments(h)
	per := 16 * int64(w)
	if binarize {
		per += 8 * int64(w)
	}
	return 8*int64(w) + 8*int64(h) + workers*per
}

func (br *bgRows) clone() *bgRows {
	return &bgRows{bg: br.bg, xi: br.xi, xw: br.xw, yi: br.yi, yw: br.yw}
}

// whitenRaster 就地按 level 这一档白化（算法见文件开头）。这一档的白点（whitenCurve 的 white）附近有颜色的像素逐渐也走曲线。
// 有颜色的像素三个通道按同一个比例（纸色的亮度）拉亮：色相、饱和度不变。keepSeal（同时开了印章增强）时淡的红、
// 蓝、紫（色相、色度同印章增强，色度 sealKeepLo 起、再多 sealKeepRamp 算满）不拉白：按纸色各通道归一（去掉纸的黄），留给
// 印章增强加深；没开印章增强时和原来一样（淡章照旧会被拉白）。参数里有章框时只在框里（sg.seals）保住淡章，nil 时整张。
// sg.photos 不为 nil 时照片框里只按纸色各通道归一（不走曲线、不按颜色另算），框外 photoFeatherMM 以内按 [photoZones.weights]
// 和照常白化的结果混合；框里和纸一样亮的像素照常白化（[photoKeep]）。
func whitenRaster(r *raster.Raster, bg *background, level string, keepSeal bool, sg *stage, fm *flattenMix) {
	lut, white, zones, photos := whitenLUT[level], whitenCurve[level].white, sg.seals, sg.photos
	base := bg.rows(r.W, r.H)
	nc := bg.nc
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		br := base.clone()
		var pw []int32 // 这一行保住照片的程度（photoZones.weights）
		if photos != nil {
			pw = make([]int32, r.W)
		}
		for y := y0; y < y1; y++ {
			b := br.at(y)
			inPhoto := photos != nil && photos.weights(y, pw)
			if r.Ch == 1 {
				row := r.Pix[y*r.W : (y+1)*r.W]
				for x, v := range row {
					n := norm(v, b[x])
					if inPhoto && pw[x] > 0 {
						row[x] = fm.apply(v, photoBlend(lut[n], n, photoKeep(pw[x], int(n))), 0)
						continue
					}
					row[x] = fm.apply(v, lut[n], 0)
				}
				continue
			}
			row := r.Pix[y*r.W*3 : (y+1)*r.W*3]
			zc := zones.cursor(y)
			for x := 0; x < r.W; x++ {
				p := row[x*3 : x*3+3]
				o := [3]byte{p[0], p[1], p[2]}
				n0, n1, n2 := norm(p[0], b[x*nc]), norm(p[1], b[x*nc+1]), norm(p[2], b[x*nc+2])
				c := int(max(n0, n1, n2)) - int(min(n0, n1, n2))
				var a int // 0 = 走曲线，256 = 保持归一后的颜色
				switch {
				case c <= chromaLo:
				case c >= chromaHi:
					a = 256
				default:
					a = (c - chromaLo) * 256 / (chromaHi - chromaLo)
				}
				if a > 0 {
					if l := int(raster.Luma(n0, n1, n2)); l >= white {
						a = 0
					} else if l > white-lightGate {
						a = a * (white - l) / lightGate
					}
				}
				var keep int // 淡章：0～256
				if keepSeal && zc.in(x) {
					if cs := sealChroma(p, int(n0), int(n1), int(n2)); cs > sealKeepLo {
						hw := sealHue[hue6(int(n0), int(n1), int(n2), int(max(n0, n1, n2)), c)]
						keep = int(hw) * min(256, (cs-sealKeepLo)*256/sealKeepRamp) >> 8
					}
				}
				wp := int32(0)
				if inPhoto && pw[x] > 0 {
					wp = photoKeep(pw[x], int(raster.Luma(n0, n1, n2)))
				}
				if a == 0 && keep == 0 && wp == 0 {
					p[0], p[1], p[2] = fm.apply(o[0], lut[n0], 0), fm.apply(o[1], lut[n1], 1), fm.apply(o[2], lut[n2], 2)
					continue
				}
				bl := b[x*nc+3]
				for k, n := range [3]byte{n0, n1, n2} {
					v := (int(norm(p[k], bl))*a + int(lut[n])*(256-a) + 128) >> 8
					v = (int(n)*keep + v*(256-keep) + 128) >> 8
					if wp > 0 {
						v = int(photoBlend(byte(v), n, wp))
					}
					p[k] = fm.apply(o[k], byte(v), k)
				}
			}
		}
	})
}

// photoBlend 是照片框里的白化结果：照常白化的 v 和只按纸色归一的 n 按 w（0～256，[photoKeep]）混合。
func photoBlend(v, n byte, w int32) byte {
	return byte((int32(n)*w + int32(v)*(256-w) + 128) >> 8)
}

// photoKeep 是照片框里一个像素只按纸色归一（不白化）的程度（0～256）：w 是它在框里的程度（[photoZones.weights]），l 是按纸色归一后的
// 亮度。和纸一样亮的（l ≥ photoPaperHi）照常白化，photoPaperLo 以下的保持只归一，之间逐渐过渡（输出跟着 l 连续变，不出台阶）：
// 照片框比照片大一圈，框里夹着的纸要和框外的纸一样白，不然整页白纸上显出一个淡淡的方框；照片的中间调、暗部、颜色不动，只有亮得
// 和纸差不多的那一点（证件照的白领子、高光）跟着纸变白。
func photoKeep(w int32, l int) int32 {
	switch {
	case l >= photoPaperHi:
		return 0
	case l > photoPaperLo:
		return w * int32(photoPaperHi-l) / (photoPaperHi - photoPaperLo)
	}
	return w
}

// norm 是 v 按纸色 bg16（×16）归一：v × 255 / 纸色，最多 255。
func norm(v byte, bg16 int32) byte {
	bg16 = max(bg16, 16)
	return byte(min(255, (int32(v)*255*16+bg16/2)/bg16))
}

// component 是去噪点时的一个墨块：外接框 [x0, x1]×[y0, y1]（含）、最暗的亮度、"芯"的外接框的长边（像素；只给候选算）。
type component struct {
	x0, y0, x1, y1 int32
	minL           int32
	size           int32
}

// despeckle 就地去噪点（算法见文件开头）。maxSize 是这一档的尺寸（像素，芯的外接框的长边不超过它的是候选），
// mm 是每毫米的像素数。墨块太多、检查的量太大时（despeckleBlobArea、despeckleWorkPerPx）不做或只做了一部分，返回原因（记日志用）。
// photos 不为 nil 时要填的点、斑碰到照片框（连同填色时带上的一圈）就不填：框里的像素一个都不改。
func despeckle(r *raster.Raster, bg *background, maxSize, mm float64, photos *photoZones) (skipped string) {
	return despeckleIn(r, bg, maxSize, mm, photos, nil)
}

// despeckleIn 同 [despeckle]，allow 不为 nil 时（局部处理）只去要改的像素（点连同外面一圈、斑连同它带上的一圈的外接框
// [x0, x1]×[y0, y1]，含两头）allow 说可以的。
func despeckleIn(r *raster.Raster, bg *background, maxSize, mm float64, photos *photoZones,
	allow func(x0, y0, x1, y1 int) bool) (skipped string) {
	w, h := r.W, r.H
	sp := &speckle{r: r, bg: bg, labels: make([]int32, w*h), mm: mm, photos: photos, allow: allow}
	if r.Ch == 3 { // 先去黄褐色的斑：斑中间的几个墨点不留给下面
		skipped = sp.stains(maxSize * stainK)
		clear(sp.labels)
	}
	comps, ok := labelInk(r, bg, sp.labels, max(1<<12, w*h/despeckleBlobArea))
	if !ok {
		return "墨块太多（网点、底纹或满是噪点），这一页不去噪点"
	}
	if why := sp.dots(comps, maxSize); why != "" {
		skipped = why
	}
	return skipped
}

// speckle 是一次去噪点（整页，或局部处理裁出来的一块）的公共数据：图、纸色、块号的缓冲（w × h）、每毫米的像素数、照片框（可为
// nil）和只许改哪些像素（allow，可为 nil：都可以；[despeckleIn]）。
type speckle struct {
	r      *raster.Raster
	bg     *background
	labels []int32
	mm     float64
	photos *photoZones
	allow  func(x0, y0, x1, y1 int) bool
}

// dots 去掉孤立的小墨点（算法见文件开头）。labels、comps 是 [labelInk] 的结果，去掉的点在 labels 里记成不是墨。
// 碰到照片框的点（[fillComponent] 改的是外接框外扩 1 像素）不去。
func (sp *speckle) dots(comps []component, maxSize float64) (skipped string) {
	r, bg, labels, photos, allow := sp.r, sp.bg, sp.labels, sp.photos, sp.allow
	w, h := r.W, r.H
	if len(comps) <= 1 {
		return ""
	}
	d := &dotCheck{sp: sp, comps: comps, limit: int32(math.Floor(maxSize + 1))}
	d.budget = int64(despeckleWorkPerPx)*int64(w)*int64(h) + 1<<20
	if !d.candidates() {
		return "要检查的小块太多，这一页不去噪点"
	}
	if len(d.list) == 0 {
		return
	}
	d.minGap = isolateMinMM * sp.mm
	d.fillBuckets()
	// 先看成串、再看成对（结果和先看成对一样：两者都只读候选的记录；网点、底纹里成串的一下就找到，省得逐个比成对）。
	for _, id := range d.list {
		if d.work > d.budget {
			return "要检查的小块太多，只去了一部分噪点"
		}
		c := comps[id]
		if d.isolated(id) && !d.chained(id) && !d.paired(id) &&
			!photos.touches(int(c.x0)-1, int(c.y0)-1, int(c.x1)+1, int(c.y1)+1) &&
			(allow == nil || allow(int(c.x0)-1, int(c.y0)-1, int(c.x1)+1, int(c.y1)+1)) {
			fillComponent(r, labels, id, c, bg)
		}
	}
	return ""
}

// dotCheck 是 [speckle.dots] 检查候选的状态：候选（cand、list；芯的长边不超过 limit），候选按中心放进的格子（边长 bucket，
// bw × bh 个），work 是扫过的像素和比较的次数（超过 budget 就停下）。
type dotCheck struct {
	sp             *speckle
	comps          []component
	cand           []bool
	list           []int32
	limit          int32
	minGap         float64
	bucket, bw, bh int
	buckets        map[int][]int32
	work, budget   int64
}

// candidates 找候选：芯（比纸色和块里最暗的中间还暗的像素，大致是肉眼看到的点）的外接框的长边不超过 maxSize（多给 1 像素，
// 像素取整）。整个块已经比 maxSize 大很多的不用算芯。超过 budget 时返回 false。
func (d *dotCheck) candidates() bool {
	comps := d.comps
	d.cand = make([]bool, len(comps))
	for id := 1; id < len(comps); id++ {
		c := &comps[id]
		if max(c.x1-c.x0, c.y1-c.y0)+1 > 2*d.limit+4 {
			continue
		}
		if d.work += int64(c.x1-c.x0+1) * int64(c.y1-c.y0+1); d.work > d.budget {
			return false
		}
		c.size = coreSize(d.sp.r, d.sp.labels, int32(id), c, d.sp.bg)
		if c.size <= d.limit {
			d.cand[id] = true
			d.list = append(d.list, int32(id))
		}
	}
	return true
}

// isolated：四周 max(minGap, isolateK × 芯的长边) 以内除了候选没有别的墨。
func (d *dotCheck) isolated(id int32) bool {
	w, h := d.sp.r.W, d.sp.r.H
	c := d.comps[id]
	g := int32(math.Ceil(max(d.minGap, float64(isolateK*c.size))))
	x0, y0 := max(0, c.x0-g), max(0, c.y0-g)
	x1, y1 := min(int32(w-1), c.x1+g), min(int32(h-1), c.y1+g)
	for y := y0; y <= y1; y++ {
		d.work += int64(x1 - x0 + 1)
		row := d.sp.labels[int(y)*w : int(y+1)*w]
		for x := x0; x <= x1; x++ {
			if l := row[x]; l > 0 && !d.cand[l] {
				return false
			}
		}
	}
	return true
}

// fillBuckets 把候选按中心放进格子（边长 = 最大的串的距离），找同一行或列上的相似的点用。
func (d *dotCheck) fillBuckets() {
	w, h := d.sp.r.W, d.sp.r.H
	d.bucket = max(1, int(chainK*d.limit))
	d.bw, d.bh = (w+d.bucket-1)/d.bucket, (h+d.bucket-1)/d.bucket
	d.buckets = map[int][]int32{}
	for _, id := range d.list {
		c := d.comps[id]
		cx, cy := int(c.x0+c.x1)/2, int(c.y0+c.y1)/2
		k := (cy/d.bucket)*d.bw + cx/d.bucket
		d.buckets[k] = append(d.buckets[k], id)
	}
}

// paired：旁边紧挨着另一个候选、合起来就不小了（"；"的点和逗号、"："的两个点）。
func (d *dotCheck) paired(id int32) bool {
	a := d.comps[id]
	bx, by := int(a.x0+a.x1)/2/d.bucket, int(a.y0+a.y1)/2/d.bucket
	for j := max(0, by-1); j <= min(d.bh-1, by+1); j++ {
		for i := max(0, bx-1); i <= min(d.bw-1, bx+1); i++ {
			d.work += int64(len(d.buckets[j*d.bw+i]))
			for _, o := range d.buckets[j*d.bw+i] {
				if o == id {
					continue
				}
				b := d.comps[o]
				gap := max(b.x0-a.x1, a.x0-b.x1, b.y0-a.y1, a.y0-b.y1) - 1
				if float64(gap) > pairK*float64(max(a.size, b.size)) {
					continue
				}
				if max(a.x1, b.x1)-min(a.x0, b.x0)+1 > d.limit || max(a.y1, b.y1)-min(a.y0, b.y0)+1 > d.limit {
					return true
				}
			}
		}
	}
	return false
}

// chained：同一行或列上附近有至少 chainMin 个大小相近的候选（网点、底纹、省略号）。
func (d *dotCheck) chained(id int32) bool {
	a := d.comps[id]
	aw, ah := a.x1-a.x0+1, a.y1-a.y0+1
	as := a.size
	acx, acy := a.x0+a.x1, a.y0+a.y1 // 2 倍的中心
	bx, by := int(acx/2)/d.bucket, int(acy/2)/d.bucket
	count := 0
	for j := max(0, by-1); j <= min(d.bh-1, by+1); j++ {
		for i := max(0, bx-1); i <= min(d.bw-1, bx+1); i++ {
			d.work += int64(len(d.buckets[j*d.bw+i]))
			for _, o := range d.buckets[j*d.bw+i] {
				if o == id {
					continue
				}
				b := d.comps[o]
				bw2, bh2 := b.x1-b.x0+1, b.y1-b.y0+1
				bs := b.size
				if as > 2*bs || bs > 2*as {
					continue
				}
				reach := 2 * chainK * max(as, bs) // 2 倍坐标里的距离
				dx, dy := abs32(acx-(b.x0+b.x1)), abs32(acy-(b.y0+b.y1))
				if dx > reach || dy > reach {
					continue
				}
				if dy <= max(ah, bh2)+1 || dx <= max(aw, bw2)+1 {
					count++
					if count >= chainMin {
						return true
					}
				}
			}
		}
	}
	return false
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// stains 去掉孤立的黄褐色的斑（彩色图；霉斑、锈斑）。真实件上约 1 mm 的霉斑颜色浅，大部分比纸色暗不到 20%，
// 墨只有斑中间几个像素、还碎成几块（0002/0168：最暗处是纸的 0.60～0.66，按纸色归一后 G − B、R − B 约 20～60），去小墨点的规则
// 看到的是挨在一起的碎点（不孤立、成对），去不掉。这里另找"斑"：按纸色归一后亮度在 stainDark～stainLum 之间、偏黄褐（G − B、
// R − B 都 ≥ stainYB，R 不比 G 低）的像素按 8 连通分块；块的外接框长边不超过 maxSize（这一档的尺寸 × stainK）、最暗处比纸色暗
// stainVisible 以上、四周 max(stainGapMM, stainGapK × 长边) 以内没有别的墨（字、线、印章，黑的、红的、蓝的都算）也没有大的斑、
// 周围是平的纸，就连同边上淡的一圈填成周围的颜色（[fillStain]）。黑、灰、蓝、红的字和标点不是黄褐色，碰不到；靠着字的斑留着。
// 在去小墨点之前做（斑中间的几个墨点先被当成小点填掉的话，剩下的一圈不够明显，斑就去不掉了）。bg 只用来按纸色归一；labels 是
// 全是 0 的缓冲（用完是乱的）。斑太多、检查的量太大时停下，返回原因。碰到照片框的斑（[fillStain] 改的是外接框外扩 H）不去。
func (sp *speckle) stains(maxSize float64) (skipped string) {
	r, bg, labels, mm, photos, allow := sp.r, sp.bg, sp.labels, sp.mm, sp.photos, sp.allow
	w, h := r.W, r.H
	// labels（全是 0 的缓冲）：斑记成 1 + 归一后的亮度，下面再编号；别的墨（比纸色暗 20% 以上）记成 −1。纸色用像素所在格子的
	// （不插值：这里只分哪儿是斑、哪儿是墨，省时间），比纸色暗不到 8% 的像素（绝大多数）只算一下亮度。
	parallel.For(h, parallel.MinRows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			j := min(y/bg.cell, bg.gy-1)
			row := labels[y*w : (y+1)*w]
			for x := 0; x < w; x++ {
				b := bg.v[(j*bg.gx+min(x/bg.cell, bg.gx-1))*4:][:4]
				p := r.Pix[(y*w+x)*3 : (y*w+x)*3+3]
				if l, ok := stainPixel(p, b); ok {
					row[x] = int32(1 + l)
				} else if l < 255 && int32(raster.Luma(p[0], p[1], p[2]))*16*256 < b[3]*inkRatio {
					row[x] = -1
				}
			}
		}
	})
	stains, ok := labelPositive(labels, w, h, max(1<<12, w*h/despeckleBlobArea))
	if !ok {
		return "黄褐色的斑太多，这一页不去斑"
	}
	limit := int32(math.Floor(maxSize + 1))
	minGap := stainGapMM * mm
	work, budget := int64(0), int64(despeckleWorkPerPx)*int64(w)*int64(h)+1<<20
	small := func(c component) bool { return max(c.x1-c.x0, c.y1-c.y0)+1 <= limit }
	for id := int32(1); id < int32(len(stains)); id++ {
		c := stains[id]
		if !small(c) {
			continue
		}
		// 够明显：最暗处（这里记的是归一后的亮度）比纸色暗 stainVisible 以上。
		if c.minL > 255-stainVisible {
			continue
		}
		g := int32(math.Ceil(max(minGap, float64(stainGapK*(max(c.x1-c.x0, c.y1-c.y0)+1)))))
		x0, y0 := max(0, c.x0-g), max(0, c.y0-g)
		x1, y1 := min(int32(w-1), c.x1+g), min(int32(h-1), c.y1+g)
		if work += int64(x1-x0+1) * int64(y1-y0+1); work > budget {
			return "要检查的斑太多，只去了一部分斑"
		}
		isolated := true
		for y := y0; y <= y1 && isolated; y++ {
			row := labels[int(y)*w : int(y+1)*w]
			for x := x0; x <= x1; x++ {
				if l := row[x]; l < 0 || (l > 0 && l != id && !small(stains[l])) {
					isolated = false
					break
				}
			}
		}
		if H := stainHaloOf(c); isolated &&
			!photos.touches(int(c.x0-H), int(c.y0-H), int(c.x1+H), int(c.y1+H)) &&
			(allow == nil || allow(int(c.x0-H), int(c.y0-H), int(c.x1+H), int(c.y1+H))) {
			fillStain(r, labels, id, c)
		}
	}
	return ""
}

// stainPixel：RGB 像素 p 按纸色 b（R、G、B、亮度，×16）归一后算不算黄褐色的斑（见 [speckle.stains]），l 是归一后的亮度。
func stainPixel(p []byte, b []int32) (l int, ok bool) {
	v := int32(raster.Luma(p[0], p[1], p[2]))
	if bl := max(b[3], 16); v*255*16+bl/2 >= stainLum*bl { // 同 norm(v, bl) ≥ stainLum，省掉除法（纸面上的像素都在这里返回）
		return 255, false
	}
	l = int(norm(byte(v), b[3]))
	if l < stainDark {
		return l, false
	}
	n0, n1, n2 := int(norm(p[0], b[0])), int(norm(p[1], b[1])), int(norm(p[2], b[2]))
	return l, n1-n2 >= stainYB && n0-n2 >= stainYB && n0 >= n1
}

// labelPositive 给 labels 里的正数像素按 8 连通编号（就地，块号从 1 起；负数、0 不动），返回每块的外接框和 minL（块里像素原来的
// 值 − 1 的最小值）。临时块号超过 maxBlobs 个时停下，ok 为 false。
func labelPositive(labels []int32, w, h, maxBlobs int) (comps []component, ok bool) {
	return labelRuns(labels, w, h, maxBlobs, math.MaxInt32, func(_ int, old int32) int32 { return old - 1 })
}

// labelRuns 给 labels（w × h）里的正数像素按 8 连通编号：两遍扫描加并查集，就地写成块号（从 1 起，按第一次出现的顺序；负数、0
// 不动），comps[id] 是块的外接框和 minL（块里各像素 val(下标, 原来的值) 的最小值，起点 minL0；comps[0] 不用）。临时块号超过
// maxBlobs 个时停下，ok 为 false。
func labelRuns(labels []int32, w, h, maxBlobs int, minL0 int32, val func(k int, old int32) int32) (comps []component, ok bool) {
	u := &runUnion{parent: []int32{0}, low: []int32{0}}
	for y := 0; y < h; y++ {
		if !u.labelRow(labels, w, y, maxBlobs, val) {
			return nil, false
		}
	}
	return u.compact(labels, w, h, minL0), true
}

// runUnion 是 [labelRuns] 第一遍的临时块号：并查集（parent）和每个临时块号的 minL（low）；0 不用。
type runUnion struct {
	parent, low []int32
}

func (u *runUnion) find(a int32) int32 {
	for u.parent[a] != a {
		u.parent[a] = u.parent[u.parent[a]]
		a = u.parent[a]
	}
	return a
}

// join 把邻居的块号 n（不是正数的不算）并进当前像素的块号 l（0 是还没有），返回并完的块号。
func (u *runUnion) join(l, n int32) int32 {
	if n <= 0 {
		return l
	}
	if l == 0 {
		return n
	}
	if a, b := u.find(l), u.find(n); a != b {
		if a > b {
			a, b = b, a
		}
		u.parent[b] = a
		return a
	}
	return l
}

// labelRow 是第一遍扫第 y 行：每个正数像素看左边和上面三个邻居，取它们的块号（并起来），都没有就开一个新的临时块号。
// 临时块号超过 maxBlobs 个时返回 false。
func (u *runUnion) labelRow(labels []int32, w, y, maxBlobs int, val func(k int, old int32) int32) bool {
	row := labels[y*w : (y+1)*w]
	var up []int32
	if y > 0 {
		up = labels[(y-1)*w : y*w]
	}
	for x := 0; x < w; x++ {
		if row[x] <= 0 {
			continue
		}
		v := val(y*w+x, row[x])
		var l int32
		if x > 0 {
			l = u.join(l, row[x-1])
		}
		if up != nil {
			if x > 0 {
				l = u.join(l, up[x-1])
			}
			l = u.join(l, up[x])
			if x < w-1 {
				l = u.join(l, up[x+1])
			}
		}
		if l == 0 {
			if len(u.parent) > maxBlobs {
				return false
			}
			l = int32(len(u.parent))
			u.parent, u.low = append(u.parent, l), append(u.low, v)
		}
		u.low[l] = min(u.low[l], v)
		row[x] = l
	}
	return true
}

// compact 是第二遍：压成连续的块号（并查集的根总是集合里最小的临时块号，所以块号按第一次出现的顺序），写回 labels，统计外接框。
func (u *runUnion) compact(labels []int32, w, h int, minL0 int32) []component {
	remap := make([]int32, len(u.parent))
	comps := []component{{}}
	for i := 1; i < len(u.parent); i++ {
		root := u.find(int32(i))
		if remap[root] == 0 {
			remap[root] = int32(len(comps))
			comps = append(comps, component{x0: math.MaxInt32, y0: math.MaxInt32, x1: -1, y1: -1, minL: minL0})
		}
		remap[i] = remap[root]
		c := &comps[remap[i]]
		c.minL = min(c.minL, u.low[i])
	}
	for y := 0; y < h; y++ {
		row := labels[y*w : (y+1)*w]
		for x, l := range row {
			if l <= 0 {
				continue
			}
			id := remap[l]
			row[x] = id
			c := &comps[id]
			c.x0, c.x1 = min(c.x0, int32(x)), max(c.x1, int32(x))
			c.y0, c.y1 = min(c.y0, int32(y)), max(c.y1, int32(y))
		}
	}
	return comps
}

// fillStain 把斑 id 填成周围的颜色：填的是外接框往外放宽 H = max(stainHalo, 长边 / 2) 的椭圆里不是墨、不是别的斑的像素（斑的边上
// 比纸色暗不到 8%、颜色淡，不算斑，也要一起填掉），颜色是外接框外第 H + fillRing 圈上不是墨、不是斑的像素的平均。周围不是平的纸
// （那一圈四条边的平均亮度最多差 stainSideTol/256：在页边的灰带、阴影的边上，填一块平均色会成一块浅的斑）、那一圈都是墨和斑时
// 不填，返回 false。labels 里墨是 −1、斑是正数（[speckle.stains]）。
func fillStain(r *raster.Raster, labels []int32, id int32, c component) bool {
	w, h := int32(r.W), int32(r.H)
	H := stainHaloOf(c)
	var sum [3]int64
	cnt := int64(0)
	side := func(x0, y0, x1, y1 int32) (int64, bool) { // 一条边上（含端点）不是墨、不是斑的像素的平均亮度
		var l, n int64
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				if x < 0 || y < 0 || x >= w || y >= h || labels[y*w+x] != 0 {
					continue
				}
				k := int(y*w+x) * 3
				for i := 0; i < 3; i++ {
					sum[i] += int64(r.Pix[k+i])
				}
				cnt++
				l += int64(raster.Luma(r.Pix[k], r.Pix[k+1], r.Pix[k+2]))
				n++
			}
		}
		if n == 0 {
			return 0, false
		}
		return l / n, true
	}
	g := H + fillRing
	x0, y0, x1, y1 := c.x0-g, c.y0-g, c.x1+g, c.y1+g
	lo, hi := int64(math.MaxInt64), int64(-1)
	for _, e := range [4][4]int32{{x0, y0, x1, y0}, {x0, y1, x1, y1}, {x0, y0 + 1, x0, y1 - 1}, {x1, y0 + 1, x1, y1 - 1}} {
		if l, ok := side(e[0], e[1], e[2], e[3]); ok {
			lo, hi = min(lo, l), max(hi, l)
		}
	}
	if cnt == 0 || (hi-lo)*256 > hi*stainSideTol {
		return false
	}
	var col [3]byte
	for i := range col {
		col[i] = byte((sum[i] + cnt/2) / cnt)
	}
	// 椭圆：中心是外接框的中心，半轴是外接框的一半加 H（2 倍坐标里算，整数）。
	cx, cy := c.x0+c.x1, c.y0+c.y1
	ax, ay := int64(c.x1-c.x0+1+2*H), int64(c.y1-c.y0+1+2*H)
	for y := max(0, c.y0-H); y <= min(h-1, c.y1+H); y++ {
		for x := max(0, c.x0-H); x <= min(w-1, c.x1+H); x++ {
			k := y*w + x
			if l := labels[k]; l != id && l != 0 {
				continue
			}
			dx, dy := int64(2*x+1-cx-1), int64(2*y+1-cy-1)
			if dx*dx*ay*ay+dy*dy*ax*ax > ax*ax*ay*ay {
				continue
			}
			copy(r.Pix[int(k)*3:int(k)*3+3], col[:])
			labels[k] = 0
		}
	}
	return true
}

// stainHaloOf 是 [fillStain] 在斑 c 的外接框外面带上的一圈的宽 H。
func stainHaloOf(c component) int32 { return max(stainHalo, (max(c.x1-c.x0, c.y1-c.y0)+2)/2) }

// labelInk 给墨（亮度 < 纸色 × inkRatio/256）按 8 连通分块：labels（全是 0 的缓冲，w × h）写成每个像素的块号（0 不是墨），comps[id] 是块的
// 外接框和 minL（块里最暗的亮度；comps[0] 不用）。块号按第一次出现的顺序（[labelRuns]）。临时块号超过 maxBlobs 个时停下，ok 为 false。
func labelInk(r *raster.Raster, bg *background, labels []int32, maxBlobs int) (comps []component, ok bool) {
	w, h := r.W, r.H
	base := bg.rows(w, h)
	nc := bg.nc
	// 先并行标出墨（1），再顺序编号。
	parallel.For(h, parallel.MinRows, func(y0, y1 int) {
		br := base.clone()
		for y := y0; y < y1; y++ {
			b := br.at(y)
			for x := 0; x < w; x++ {
				k := y*w + x
				if int32(pixLuma(r, k))*16*256 < b[x*nc+nc-1]*inkRatio {
					labels[k] = 1
				}
			}
		}
	})
	return labelRuns(labels, w, h, maxBlobs, 255, func(k int, _ int32) int32 { return int32(pixLuma(r, k)) })
}

// coreSize 是块 id 的"芯"的外接框的长边：块里亮度 ≤ （纸色 + 最暗的）/ 2 的像素。纸色取块中心所在格子的。
func coreSize(r *raster.Raster, labels []int32, id int32, c *component, bg *background) int32 {
	cell := bg.cellAt(int((c.x0+c.x1)/2), int((c.y0+c.y1)/2))
	paper := (cell[bg.nc-1] + 8) / 16
	mid := (paper + c.minL) / 2
	w := int32(r.W)
	x0, y0, x1, y1 := int32(math.MaxInt32), int32(math.MaxInt32), int32(-1), int32(-1)
	for y := c.y0; y <= c.y1; y++ {
		for x := c.x0; x <= c.x1; x++ {
			k := y*w + x
			if labels[k] == id && int32(pixLuma(r, int(k))) <= mid {
				x0, x1 = min(x0, x), max(x1, x)
				y0, y1 = min(y0, y), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return max(c.x1-c.x0, c.y1-c.y0) + 1
	}
	return max(x1-x0, y1-y0) + 1
}

// fillComponent 把块 id 和它外面一圈（8 邻、不是墨的像素）填成周围的颜色：外接框外第 fillRing 圈上不是墨的像素的
// 平均；那一圈都是墨（或在图外）时用纸色。填过的像素记成不是墨。
func fillComponent(r *raster.Raster, labels []int32, id int32, c component, bg *background) {
	w, h, ch := int32(r.W), int32(r.H), r.Ch
	var sum [3]int64
	cnt := int64(0)
	add := func(x, y int32) {
		if x < 0 || y < 0 || x >= w || y >= h || labels[y*w+x] != 0 {
			return
		}
		k := int(y*w+x) * ch
		for i := 0; i < ch; i++ {
			sum[i] += int64(r.Pix[k+i])
		}
		cnt++
	}
	x0, y0, x1, y1 := c.x0-fillRing, c.y0-fillRing, c.x1+fillRing, c.y1+fillRing
	for x := x0; x <= x1; x++ {
		add(x, y0)
		add(x, y1)
	}
	for y := y0 + 1; y < y1; y++ {
		add(x0, y)
		add(x1, y)
	}
	var col [3]byte
	if cnt > 0 {
		for i := 0; i < ch; i++ {
			col[i] = byte((sum[i] + cnt/2) / cnt)
		}
	} else {
		// 纸色：外接框中心所在格子的值
		cell := bg.cellAt(int((c.x0+c.x1)/2), int((c.y0+c.y1)/2))
		for i := 0; i < ch; i++ {
			col[i] = byte(min(255, (cell[i]+8)/16))
		}
	}
	near := func(x, y int32) bool {
		for dy := int32(-1); dy <= 1; dy++ {
			for dx := int32(-1); dx <= 1; dx++ {
				xx, yy := x+dx, y+dy
				if xx >= 0 && yy >= 0 && xx < w && yy < h && labels[yy*w+xx] == id {
					return true
				}
			}
		}
		return false
	}
	type pt struct{ x, y int32 }
	var halo []pt
	for y := max(0, c.y0-1); y <= min(h-1, c.y1+1); y++ {
		for x := max(0, c.x0-1); x <= min(w-1, c.x1+1); x++ {
			if l := labels[y*w+x]; l == id || (l == 0 && near(x, y)) {
				halo = append(halo, pt{x, y})
			}
		}
	}
	for _, p := range halo {
		k := int(p.y*w + p.x)
		copy(r.Pix[k*ch:k*ch+ch], col[:ch])
		labels[k] = 0
	}
}

// isBilevelSource：原图是 1 位黑白（不白化、不锐化、不做书脊阴影）。
func isBilevelSource(info imagehdr.Info) bool { return info.ColorMode == imagehdr.ColorBW }
