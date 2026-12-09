package imageedit

// 文字增强（requirements 5.14；阴影里的纸面和门槛改过一次，引擎因此换成 doclite-client/3）：印章增强之后、亮度对比度之前，
// 在文字检测模型（[Models.TextBoxes]）找到的文字行里，把比纸暗的像素按这一档往更深拉（淡字变清楚）。文字行外的像素、行里的纸面一个
// 字节都不变；不加粗、不补画笔画（只改已经比纸暗的像素，一笔按同一个倍数加深吸的墨，轮廓不变）。
//
//  1. 文字行：模型在这一步的输入上跑。全尺寸生成时先按预览的比例缩小一份给它（[textModelScale]：和预览时模型看到的图一样大，
//     预览、保存找到的行差不多；模型自己再缩到长边 960）。每行一个旋转矩形，按比例换到这张图上（差不多是正方形的换成外接矩形），
//     长、宽各往外放宽短边的 textPad/256，像素中心落在矩形里的算这一行（定点数）。几行重叠的地方只算一次；
//  2. 纸色：同背景白化（[estimateBackground]，在这一步的输入上重新估，跟得上阴影、发黄）。背景白化的纸色是 3 mm 格子、平滑过的，
//     跟不上折缝这种又深又窄的阴影：阴影里的纸面比它暗二三成，整片都被当成墨，整个文字行的框压暗成深色方块（真实件 0002/0153
//     折缝里的字行、0001/0124 页码那一行）。所以文字行里再看局部纸面（[textLocal]，约 1 mm 的格子）：局部纸面加纸色的
//     textShadowSlack/256 还比纸色暗时，纸色按这个比例 ρ 压低（各通道同一个比例），阴影就不算墨了；不比纸色暗的地方（正常的纸、
//     纸色跟得上的阴影）和原来一样。吸墨 a = 255 − 按纸的亮度归一后的亮度（纸面是 0，越暗越大）；
//  3. 门槛：a ≤ 门槛（比纸暗不到 8%：纸面的杂色、JPEG 的色斑）不改；门槛往上 textRamp 之间按比例逐渐加到全量（笔画边上不出硬边）。
//     门槛是 textGate；纸色压低了的地方按压低的比例加 textShadowGate（暗下去的阴影里噪点相对纸面更大），还跟着纸面颗粒
//     抬高（格子里亮度的四分位距取 3×3 格里最小的，× textNoiseK/16 换算成吸墨；ρ 从 1 降到 textFade1/256 时逐渐全算）；ρ 从
//     textFade1/256 降到 textFade0/256 时加深的量逐渐减到 0（深的阴影里加深的多是颗粒，0002/0153 折缝里的字行）；
//  4. 印章色不算：红、品红、紫（260°～285° 逐渐算满，285°～360°～8° 全算，8°～20° 逐渐减到 0）、色度（同印章增强，[sealChroma]）
//     过了 textChromaLo 的像素按程度不加深（全算的一点不动），也不算进下面的 D；离这样的像素 textCoreMM 以内的也按它的程度不加深
//     （章的笔画边上颜色淡、JPEG 色度被平均掉的一圈）。印章几乎总是盖在落款的文字行上，环、星、章上的字一部分落在文字行的矩形里：
//     加深了会在章上出一块块方的深色。红章、红头的字要加深用印章增强。蓝、黑、灰、铅笔的字照常加深（压在章上、挨着章的笔画不动）。
//     参数里有章框时（seals.go）只有框里的印章色这样不加深，框外的红、紫笔画（红头、红笔字）当普通的字加深（色相不变）；
//     章框是空的时哪里都不算印章色；
//  5. 笔画的深浅 D：周围 textCoreMM（半径，方形窗口）里、文字行内比门槛深的 a 的最大值，就是这一笔最深的地方。同一笔的边缘和中间
//     D 一样，所以整笔按同一个倍数加深、轮廓不变；深字旁边的淡边 D 大、倍数小，不会被拉成粗黑边；
//  6. 倍数：把 D 拉到 D + (255 − D)·t（剩下的白去掉 t），倍数 = 新 D ÷ D，不超过上限：small t = 0.3、上限 2 倍；medium 0.5、3 倍；
//     large 0.7、4 倍。黑字（D ≈ 230）只深约 3%～7%，淡字（D ≈ 60）深约 2～3.3 倍；
//  7. 加深：每个通道按纸色各自归一，或者三个通道都按纸的亮度归一——取让这个像素更接近灰的那种（印在纸上、半透明的墨按纸色
//     归一是灰的；发黄的纸上不透明的灰（墨粉、铅笔）按纸色归一会偏蓝，按亮度归一才是灰的）；吸的墨（255 − 归一后的值）三个通道
//     乘同一个倍数（色相不变：灰的还是灰的，蓝字更饱和、更深，不变黑），多吸的墨按同一个纸色换算回去从原像素里减掉。灰度图只有
//     一个通道。
//
// 模型用不了（[Env] 没给模型、推理库加载失败）、模型出错时这一页生成不了：model_unavailable。1 位黑白的原图不做（开不开一样，也不要模型）。
// 逐像素的运算全是整数（查表、定点数），按行并行；模型在同一台电脑上对同样的输入给同样的框，所以同一台电脑上同样的输入结果逐字节
// 一样。参数是在合成的扫描件上调的；后来在真实扫描件（202 页）上加了第 2、3 条里阴影的部分：正常的文字页结果
// 基本不变（和原来不同的像素中位数 0.2%，看不出差别）。

import (
	"hash/maphash"
	"math"
	"slices"
	"sync"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	textGate   = 20  // 吸墨不超过它的不改（纸面）
	textRamp   = 20  // 从门槛往上这么多才按全量加深
	textCoreMM = 0.5 // 笔画的深浅取周围这么大（半径，毫米）里最深的
	textPad    = 26  // 文字行的矩形长、宽各往外放宽短边的 textPad/256
	textSquare = 384 // 长边不到短边的 textSquare/256 的框用外接矩形（[padBox]）
	// textMinSide：模型测不了短边不到这么多像素的图（docmodel 的 detMinSide），这么小的图不做。
	textMinSide = 32
	// textBoxCacheSize：最近几张图的文字行留着（预览时拖滑块、只改后面几步不重跑模型）。
	textBoxCacheSize = 8
	// 印章色（文件开头第 4 条）：色度过了 textChromaLo 开始算，再多 textChromaRamp 算满。
	textChromaLo   = 8
	textChromaRamp = 16
	// 局部纸面（文件开头第 2、3 条）：textLocalMM 的格子里亮度的中位数，取 3×3 格里最大的；比纸色暗的时候，纸面按它
	// 加纸色的 textShadowSlack/256 算（最多到纸色），门槛按变暗的比例加 textShadowGate（暗一半时门槛 20 → 50）。
	textLocalMM     = 1.0
	textShadowSlack = 16
	textShadowGate  = 60
	// 只有纸的格子：亮度的 90% 分位比中位数亮不到 max(textPaperSpread, 90% 分位 × textPaperSpreadQ/256)；用自己的中位数的
	// 格子不暗于这一页格子中位数的 90% 分位的 textOwnMin/256（[textLocal]）。
	textPaperSpread  = 8
	textPaperSpreadQ = 20
	textOwnMin       = 115
	// 局部纸面比 (2·textWide + 1)² 格里最亮的暗到 textInkRatio/256 以下时是粗的笔画（宽到 3×3 格里没有纸），用最亮的。
	textWide     = 3
	textInkRatio = 154
	// 深的阴影里噪点比字还显眼：局部纸面 / 纸色（256 的定点数）从 textFade1 降到 textFade0 时加深逐渐减到 0。
	textFade0 = 141
	textFade1 = 218
	// 纸面颗粒：格子里亮度的四分位距取 3×3 格里最小的，门槛至少是它 × textNoiseK/16 换算成吸墨（干净的纸四分位距 3～6，门槛不变；
	// 复印的灰底、书脊边的灰带 9～14）。
	textNoiseK = 56
)

// textSealHue 是色相（[hue6]，一圈 1536）算印章色的程度 0～256：285°～360°～8° 算满，260°～285°、8°～20° 线性过渡。
var textSealHue = func() *[1537]int32 {
	var w [1537]int32
	const (
		purple0, purple1 = 1109, 1216 // 260°、285°
		red1, red0       = 34, 85     // 8°、20°
	)
	for h := range w {
		switch {
		case h >= purple1 || h <= red1:
			w[h] = 256
		case h > purple0 && h < purple1:
			w[h] = int32((h - purple0) * 256 / (purple1 - purple0))
		case h > red1 && h < red0:
			w[h] = int32((red0 - h) * 256 / (red0 - red1))
		}
	}
	return &w
}()

// textLevel 是各档的 t（剩下的白去掉多少，/256）和倍数的上限（×256）。
var textLevel = map[string]struct{ t, cap int64 }{
	"small":  {77, 512},
	"medium": {128, 768},
	"large":  {179, 1024},
}

// textGain 是各档按笔画的深浅 D（0～255）查的倍数（×256）：(D + (255 − D)·t) ÷ D，不超过上限。
var textGain = func() map[string]*[256]int32 {
	out := map[string]*[256]int32{}
	for name, lv := range textLevel {
		var g [256]int32
		g[0] = int32(lv.cap)
		for d := int64(1); d < 256; d++ {
			target := d*256 + (255-d)*lv.t // ×256
			g[d] = int32(min(lv.cap, (target+d/2)/d))
		}
		out[name] = &g
	}
	return out
}()

// textEnhance 就地做文字增强（算法见文件开头）。level 是整页的档（nil：整页没开，只做局部处理的框里的），layers 是局部处理的框
// （[levelLayers]，已经和整页的档取大的；sg.areas 是它们的换算）：框里每个像素加深的倍数从整页那一档的按权重往框那一档的混
// （从小到大一层层混，框外不变）。sg.seals 是章框：不为 nil 时只有框里的印章色不加深，nil 时整张的印章色都不加深。
func (e *Env) textEnhance(r *raster.Raster, level *string, layers []*areaLayer, sg *stage) error {
	mm := sg.mm
	boxes, err := e.textLines(r, sg.scale, sg.info)
	if err != nil || len(boxes) == 0 || (level == nil && len(layers) == 0) {
		return err
	}
	spans := textSpans(boxes, r.W, r.H)
	tp := &textPass{r: r, zones: sg.seals, layers: layers}
	tp.bg = estimateBackground(r, mm).rows(r.W, r.H)
	tp.local = newTextLocal(r, spans, mm)
	tp.rad = max(1, int(math.Round(textCoreMM*mm)))
	// 两遍看的字行：整页没开时只看框附近的（第一遍多看 rad，框里的结果和看整张一样）。纸色、局部纸面照样按整张的字行算。
	spans1, spans2 := spans, spans
	if len(layers) > 0 {
		tp.roi = layersBound(layers)
	}
	if level == nil {
		roi, rad := tp.roi, tp.rad
		spans1 = clipSpans(spans, roi[0]-rad, roi[1]-rad, roi[2]+rad, roi[3]+rad)
		spans2 = clipSpans(spans, roi[0], roi[1], roi[2], roi[3])
	}
	tp.markCores(spans1)
	if level != nil {
		tp.gain = textGain[*level]
	}
	tp.gains = make([]*[256]int32, len(layers))
	for i, l := range layers {
		tp.gains[i] = textGain[l.level]
	}
	tp.deepen(spans2, sg.areas)
	return nil
}

// textPass 是一次文字增强两遍共用的：图、纸色（按行）、局部纸面、笔画往四周扩的半径 rad（像素）、章框（[stage.seals]）、
// 局部处理的框（layers，外接框 roi）和各档的倍数（gain 是整页的，nil：整页没开；gains 是各层框的）；core、seal 是第一遍的结果。
type textPass struct {
	r          *raster.Raster
	bg         *bgRows
	local      *textLocal
	rad        int
	zones      *sealZones
	layers     []*areaLayer
	roi        [4]int
	gain       *[256]int32
	gains      []*[256]int32
	core, seal []byte
}

// paperAt 把第 y 行的纸色 b（同 [bgRows.at]）在文字行里（这一遍看的 row）换成跟得上局部阴影的（文件开头第 2 条），每个
// 像素的门槛写进 gate（低 16 位）和加深的比例（高位，0～256：深的阴影里逐渐不加深）。
func (tp *textPass) paperAt(y int, row [][2]int, b []int32, gate []int32, lr *textLocalRow) {
	lr.at(y, row)
	nc := tp.r.Ch
	if nc == 3 {
		nc = 4
	}
	for _, sp := range row {
		for x := sp[0]; x < sp[1]; x++ {
			bl := b[x*nc+nc-1]
			p := min(bl, lr.v[x]+bl*textShadowSlack>>8)
			if p >= bl {
				gate[x] = textGate | 256<<16
				continue
			}
			rho := p * 256 / max(1, bl) // 局部纸面 / 纸色（256 的定点数）
			for k := 0; k < nc; k++ {
				b[x*nc+k] = max(16, b[x*nc+k]*rho>>8)
			}
			g := textGate + (256-rho)*textShadowGate>>8
			// 暗下去的地方纸面颗粒粗（四分位距大：书脊边、页边的灰带，复印的灰底）：门槛再跟着颗粒抬高，颗粒不当成淡字加深。
			// 局部纸面比纸色暗到 textFade1 时全算，不暗时不算（纸色跟得上的地方和原来一样）。
			noise := int32(int64(lr.n[x]) * textNoiseK * 255 / (16 * int64(max(16, p))))
			w := min(256, (256-rho)*256/(256-textFade1))
			g = max(g, textGate+max(0, noise-textGate)*w>>8)
			fade := min(256, max(0, (rho-textFade0)*256/(textFade1-textFade0)))
			gate[x] = g | fade<<16
		}
	}
}

// inkAt 是第 y 行（纸色 b）第 x 个像素的吸墨 a 和按文字加深的程度 keep（0～256：印章色的小，文件开头第 4 条）。sealy：这个像素
// 的印章色算不算（在章框里，或参数里没有章框）；gate 是这个像素的门槛。
func (tp *textPass) inkAt(row []byte, b []int32, x int, sealy bool, gate int) (int, int) {
	if tp.r.Ch == 1 {
		return 255 - int(norm(row[x], b[x])), 256
	}
	p := row[x*3 : x*3+3]
	a := 255 - int(norm(raster.Luma(p[0], p[1], p[2]), b[x*4+3]))
	if a <= gate || !sealy {
		return a, 256
	}
	n0, n1, n2 := int(norm(p[0], b[x*4])), int(norm(p[1], b[x*4+1])), int(norm(p[2], b[x*4+2]))
	c := sealChroma(p, n0, n1, n2)
	if c <= textChromaLo {
		return a, 256
	}
	mx := max(n0, n1, n2)
	hw := int(textSealHue[hue6(n0, n1, n2, mx, mx-min(n0, n1, n2))])
	return a, 256 - hw*min(256, (c-textChromaLo)*256/textChromaRamp)>>8
}

// markCores 是第一遍：文字行里比门槛深的像素的 a（印章色的按程度减掉）、印章色的程度（256 − keep）各自往左右各 rad 个像素取最大
// （core、seal 是每行的结果，第二遍再往上下取最大）。
func (tp *textPass) markCores(spans [][][2]int) {
	r, rad := tp.r, tp.rad
	tp.core, tp.seal = make([]byte, r.W*r.H), make([]byte, r.W*r.H)
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		br, lr, gate := tp.bg.clone(), tp.local.row(), make([]int32, r.W)
		for y := y0; y < y1; y++ {
			if len(spans[y]) == 0 {
				continue
			}
			b := br.at(y)
			tp.paperAt(y, spans[y], b, gate, lr)
			row := r.Pix[y*r.W*r.Ch : (y+1)*r.W*r.Ch]
			out, sout := tp.core[y*r.W:(y+1)*r.W], tp.seal[y*r.W:(y+1)*r.W]
			zc := tp.zones.cursor(y)
			for _, sp := range spans[y] {
				for x := sp[0]; x < sp[1]; x++ {
					gt := int(gate[x] & 0xffff)
					a, keep := tp.inkAt(row, b, x, zc.in(x), gt)
					if a <= gt {
						continue
					}
					x0, x1 := max(0, x-rad), min(r.W-1, x+rad)
					if v := byte(min(255, 256-keep)); v > 0 {
						for k := x0; k <= x1; k++ {
							sout[k] = max(sout[k], v)
						}
					}
					if a = a * keep >> 8; a <= gt {
						continue
					}
					for k := x0; k <= x1; k++ {
						out[k] = max(out[k], byte(a))
					}
				}
			}
		}
	})
}

// layerRow 是第二遍一个协程逐行算的各层框的权重（[areaLayer.weights]）：wts[i] 在 [lo[i], hi[i]) 里有效。
type layerRow struct {
	ar     *areaRow
	wts    [][]int32
	lo, hi []int
}

// newLayerRow 是一个协程用的 [layerRow]（没有框时不分配权重）。
func (tp *textPass) newLayerRow(areas *areaMap) *layerRow {
	n := len(tp.layers)
	lr := &layerRow{wts: make([][]int32, n), lo: make([]int, n), hi: make([]int, n)}
	if n > 0 {
		lr.ar = areas.row()
		for i := range lr.wts {
			lr.wts[i] = make([]int32, tp.r.W)
		}
	}
	return lr
}

// layerWeights 把第 y 行各层的权重算进 lw（roi 外的行都是 0）。
func (tp *textPass) layerWeights(lw *layerRow, y int) {
	roi := tp.roi
	clear(lw.lo)
	clear(lw.hi)
	if lw.ar != nil && y >= roi[1] && y < roi[3] {
		lw.ar.at(y, roi[0], roi[2])
		for i, l := range tp.layers {
			lw.lo[i], lw.hi[i] = l.weights(lw.ar, y, lw.wts[i])
		}
	}
}

// deepen 是第二遍：加深（每个像素只读 core、seal，只改自己）。框里每一层的权重逐行算。
func (tp *textPass) deepen(spans [][][2]int, areas *areaMap) {
	r := tp.r
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		br, lr, gate := tp.bg.clone(), tp.local.row(), make([]int32, r.W)
		lw := tp.newLayerRow(areas)
		for y := y0; y < y1; y++ {
			if len(spans[y]) == 0 {
				continue
			}
			b := br.at(y)
			tp.paperAt(y, spans[y], b, gate, lr)
			tp.layerWeights(lw, y)
			tp.deepenRow(y, spans[y], b, gate, lw)
		}
	})
}

// deepenRow 加深第 y 行（这一遍看的字行 spans，纸色 b，门槛 gate，各层的权重 lw）。
func (tp *textPass) deepenRow(y int, spans [][2]int, b, gate []int32, lw *layerRow) {
	r, rad := tp.r, tp.rad
	row := r.Pix[y*r.W*r.Ch : (y+1)*r.W*r.Ch]
	ya, yb := max(0, y-rad), min(r.H-1, y+rad)
	zc := tp.zones.cursor(y)
	for _, sp := range spans {
		for x := sp[0]; x < sp[1]; x++ {
			gt, fade := int(gate[x]&0xffff), int64(gate[x]>>16)
			a, keep := tp.inkAt(row, b, x, zc.in(x), gt)
			if a <= gt {
				continue
			}
			d, sn := byte(a), byte(0) // 自己有多深是下限（有点像印章色的像素没算进 core）
			for yy := ya; yy <= yb; yy++ {
				d, sn = max(d, tp.core[yy*r.W+x]), max(sn, tp.seal[yy*r.W+x])
			}
			if keep = min(keep, 256-int(sn)); keep <= 0 {
				continue
			}
			w := int64(min(256, (a-gt)*256/textRamp)*keep>>8) * fade >> 8
			g := int64(256) // 这个像素的倍数（×256）
			if tp.gain != nil {
				g = 256 + (int64(tp.gain[d])-256)*w>>8
			}
			for i := range tp.layers { // 框里往框那一档的倍数混
				if x >= lw.lo[i] && x < lw.hi[i] && lw.wts[i][x] > 0 {
					g = int64(mix(int32(g), int32(256+(int64(tp.gains[i][d])-256)*w>>8), lw.wts[i][x]))
				}
			}
			if g > 256 {
				darken(row, b, x, r.Ch, g)
			}
		}
	}
}

// darken 把一行里第 x 个像素（ch 个通道，纸色 b 同 [bgRows.at]）的墨按倍数 g（×256）加深：按纸色归一后多吸的墨换回原来的值减掉。
func darken(row []byte, b []int32, x, ch int, g int64) {
	paper := [3]int32{b[x]} // ×16：灰度图只有亮度，RGB 图下面换成每个通道的
	if ch == 3 {
		paper = [3]int32{b[x*4], b[x*4+1], b[x*4+2]}
		if l := b[x*4+3]; textChroma(row[x*3:x*3+3], [3]int32{l, l, l}) < textChroma(row[x*3:x*3+3], paper) {
			paper = [3]int32{l, l, l}
		}
	}
	for k := 0; k < ch; k++ {
		ink := 255 - int64(norm(row[x*ch+k], paper[k]))
		more := min(255, (ink*g+128)>>8) - ink // 归一后多吸的墨
		v := int64(row[x*ch+k]) - roundDiv(more*int64(paper[k]), 255*16)
		row[x*ch+k] = byte(max(0, v))
	}
}

// textLocal 是文字行附近的局部纸面亮度（文件开头第 2 条）：图分成 textLocalMM 的格子，有文字行的格子行（和上下各一行）
// 每格取亮度的中位数，再取 3×3 格里最大的（一个字、一笔里总有一格露着纸）。自己和上下左右四格都只有纸（90% 分位比中位数亮得
// 不多，平的阴影里也是）、又不太暗（textOwnMin：粗的黑笔画里面也是平的）时用自己的（取最大的在阴影最深的一条上偏亮，那一条会被
// 当成淡字压深）；比 7×7 格里最亮的暗到 textInkRatio/256 以下的是粗的笔画、不是阴影（阴影是逐渐暗下去的），用最亮的。没算的格子
// 是 −1。纸面颗粒是 3×3 格里亮度四分位距最小的。
type textLocal struct {
	cell, gx, gy int
	v, n         []int32 // 局部纸面亮度、纸面颗粒（四分位距）
	xi, xw       []int32 // 每列在格子中心之间的位置（同 [bgAxis]）
	yi, yw       []int32
}

func newTextLocal(r *raster.Raster, spans [][][2]int, mm float64) *textLocal {
	cell := max(2, int(math.Round(textLocalMM*mm)))
	c := measureTextCells(r, spans, cell)
	dark := c.ownMin()
	wide := c.widest()
	t := &textLocal{cell: cell, gx: c.gx, gy: c.gy, v: make([]int32, c.gx*c.gy), n: make([]int32, c.gx*c.gy)}
	c.fill(t, dark, wide)
	t.xi, t.xw = bgAxis(r.W, cell, c.gx)
	t.yi, t.yw = bgAxis(r.H, cell, c.gy)
	return t
}

// textCells 是 [newTextLocal] 按格子（gx × gy 格）量的：亮度的中位数、四分位距（没算的格子是 −1），只有纸（flat：90% 分位比
// 中位数亮得不多）。
type textCells struct {
	gx, gy   int
	med, iqr []int32
	flat     []bool
}

// measureTextCells 量有文字行的格子行（和上下各一行）的每一格。
func measureTextCells(r *raster.Raster, spans [][][2]int, cell int) *textCells {
	gx, gy := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	need := make([]bool, gy)
	for y, sp := range spans {
		if len(sp) > 0 {
			j := y / cell
			need[max(0, j-1)], need[j], need[min(gy-1, j+1)] = true, true, true
		}
	}
	c := &textCells{gx: gx, gy: gy, med: make([]int32, gx*gy), iqr: make([]int32, gx*gy), flat: make([]bool, gx*gy)}
	med, iqr, flat := c.med, c.iqr, c.flat
	parallel.For(gy, 4, func(j0, j1 int) {
		var hist [256]int32
		for j := j0; j < j1; j++ {
			for i := 0; i < gx; i++ {
				med[j*gx+i], iqr[j*gx+i] = -1, -1
			}
			if !need[j] {
				continue
			}
			y0, y1 := j*cell, min(r.H, (j+1)*cell)
			for i := 0; i < gx; i++ {
				x0, x1 := i*cell, min(r.W, (i+1)*cell)
				clear(hist[:])
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						hist[pixLuma(r, y*r.W+x)]++
					}
				}
				nn := int32((x1 - x0) * (y1 - y0))
				var q [4]int32 // 25%、50%、75%、90% 分位
				acc, k := int32(0), 0
				for v := range hist {
					for acc += hist[v]; k < 4 && acc*20 >= nn*[4]int32{5, 10, 15, 18}[k]; k++ {
						q[k] = int32(v)
					}
				}
				med[j*gx+i], iqr[j*gx+i] = q[1], q[2]-q[0]
				if (q[3]-q[1])*256 <= max(textPaperSpread*256, q[3]*textPaperSpreadQ) {
					flat[j*gx+i] = true
				}
			}
		}
	})
	return c
}

// ownMin：用自己的中位数的格子还不能太暗（不暗于这些格子中位数的 90% 分位的 textOwnMin/256）：粗的黑笔画里面也是平的。
func (tc *textCells) ownMin() int32 {
	var lv []int32
	for _, v := range tc.med {
		if v >= 0 {
			lv = append(lv, v)
		}
	}
	dark := int32(256)
	if len(lv) > 0 {
		dark = raster.Quantile(lv, 0.9) * textOwnMin >> 8
	}
	return dark
}

// widest 是 (2·textWide + 1)² 格里中位数最大的（可分离的最大值滤波）。
func (tc *textCells) widest() []int32 {
	gx, gy, med := tc.gx, tc.gy, tc.med
	wide, tmp := make([]int32, gx*gy), make([]int32, gx*gy)
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			m := int32(-1)
			for ii := max(0, i-textWide); ii <= min(gx-1, i+textWide); ii++ {
				m = max(m, med[j*gx+ii])
			}
			tmp[j*gx+i] = m
		}
	}
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			m := int32(-1)
			for jj := max(0, j-textWide); jj <= min(gy-1, j+textWide); jj++ {
				m = max(m, tmp[jj*gx+i])
			}
			wide[j*gx+i] = m
		}
	}
	return wide
}

// fill 定每格的局部纸面亮度和纸面颗粒（见 [textLocal]），写进 t.v、t.n。
func (tc *textCells) fill(t *textLocal, dark int32, wide []int32) {
	gx, gy, med, iqr, flat := tc.gx, tc.gy, tc.med, tc.iqr, tc.flat
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			c := j*gx + i
			m, q := int32(-1), int32(-1)
			own := flat[c] && med[c] >= dark // 自己和上下左右都只有纸：用自己的
			for jj := max(0, j-1); jj <= min(gy-1, j+1); jj++ {
				for ii := max(0, i-1); ii <= min(gx-1, i+1); ii++ {
					nb := jj*gx + ii
					m = max(m, med[nb])
					if v := iqr[nb]; v >= 0 && (q < 0 || v < q) {
						q = v
					}
					if (ii == i) != (jj == j) && !flat[nb] {
						own = false
					}
				}
			}
			if own {
				m = med[c]
			}
			if m*256 < wide[c]*textInkRatio { // 比旁边几毫米里的纸暗得多、边又陡的是粗的笔画，不是阴影：用旁边的纸
				m = wide[c]
			}
			t.v[c], t.n[c] = m, q
		}
	}
}

// textLocalRow 逐行给出局部纸面亮度（×16，同 [bgRows]），每个协程一个。
type textLocalRow struct {
	t    *textLocal
	v, n []int32
}

func (t *textLocal) row() *textLocalRow {
	return &textLocalRow{t: t, v: make([]int32, len(t.xi)), n: make([]int32, len(t.xi))}
}

// at 算第 y 行 spans 里每个像素的局部纸面和颗粒（×16；格子中心之间双线性插值；没算的格子当纸面 255、颗粒 0，就是不变）。
func (lr *textLocalRow) at(y int, spans [][2]int) {
	t := lr.t
	j0 := int(t.yi[y])
	j1, wy := min(j0+1, t.gy-1), t.yw[y]
	r0, r1 := t.v[j0*t.gx:(j0+1)*t.gx], t.v[j1*t.gx:(j1+1)*t.gx]
	n0, n1 := t.n[j0*t.gx:(j0+1)*t.gx], t.n[j1*t.gx:(j1+1)*t.gx]
	paper := func(v int32) int32 { // 没算的格子当 255
		if v < 0 {
			return 255 * 16
		}
		return v * 16
	}
	grain := func(v int32) int32 { // 没算的格子当 0
		return max(0, v) * 16
	}
	for _, sp := range spans {
		for x := sp[0]; x < sp[1]; x++ {
			i0 := int(t.xi[x])
			i1, wx := min(i0+1, t.gx-1), t.xw[x]
			top := paper(r0[i0])*(256-wx) + paper(r0[i1])*wx
			bot := paper(r1[i0])*(256-wx) + paper(r1[i1])*wx
			lr.v[x] = (top*(256-wy) + bot*wy + 1<<15) >> 16
			top = grain(n0[i0])*(256-wx) + grain(n0[i1])*wx
			bot = grain(n1[i0])*(256-wx) + grain(n1[i1])*wx
			lr.n[x] = (top*(256-wy) + bot*wy + 1<<15) >> 16
		}
	}
}

// clipSpans 是每一行的字行区间截到 [x0, x1)×[y0, y1) 里的（新的一份）。
func clipSpans(spans [][][2]int, x0, y0, x1, y1 int) [][][2]int {
	out := make([][][2]int, len(spans))
	for y := max(0, y0); y < min(len(spans), y1); y++ {
		for _, sp := range spans[y] {
			if a, b := max(sp[0], x0), min(sp[1], x1); a < b {
				out[y] = append(out[y], [2]int{a, b})
			}
		}
	}
	return out
}

// textChroma 是 RGB 像素 p 按纸色 paper（×16，每通道一个）归一后三个通道的最大减最小。
func textChroma(p []byte, paper [3]int32) int {
	n0, n1, n2 := norm(p[0], paper[0]), norm(p[1], paper[1]), norm(p[2], paper[2])
	return int(max(n0, n1, n2)) - int(min(n0, n1, n2))
}

// textModelScale 是给模型的图相对 r 要缩小的比例：预览的缩小图相对全尺寸的比例 ÷ r 相对全尺寸的比例。预览时约为 1（不缩），
// 全尺寸时是预览的比例。
func textModelScale(scale float64, info imagehdr.Info) float64 {
	long := max(info.Width, info.Height)
	if long <= 0 || !(scale > 0) {
		return 1
	}
	return min(1, float64(PreviewLongEdge)/float64(long)) / scale
}

// TextEnhanceAvailable 是这个 Env 能不能做文字增强（要文字检测模型；等模型加载完）：不能时 reason 是给人看的原因，和生成时报的
// model_unavailable 的话一样。调用方要在生成之前先知道时用（服务端的处理接口把这一步记 unavailable、照常出图）。
func (e *Env) TextEnhanceAvailable() (ok bool, reason string) {
	if err := e.textModelError(); err != nil {
		return false, err.Msg
	}
	return true, ""
}

// textModelError 是文字检测模型用不了时的 model_unavailable（能用时为 nil）。
func (e *Env) textModelError() *Error {
	if e.models == nil {
		err := errorf(CodeModelUnavailable, "没有文字检测模型，不能做文字增强")
		err.NoModels = true
		return err
	}
	if ok, reason := e.models.Available(); !ok {
		return errorf(CodeModelUnavailable, "文字检测模型用不了：%s，不能做文字增强", reason)
	}
	return nil
}

// textLines 是 r 上的文字行（坐标是 r 的像素）：模型用不了、出错时是 model_unavailable。
func (e *Env) textLines(r *raster.Raster, scale float64, info imagehdr.Info) ([]raster.TextBox, error) {
	if err := e.textModelError(); err != nil {
		return nil, err
	}
	small := r
	if f := textModelScale(scale, info); f < 0.99 {
		small = raster.Downscale(r, max(1, int(math.Round(float64(r.W)*f))), max(1, int(math.Round(float64(r.H)*f))))
	}
	if min(small.W, small.H) < textMinSide {
		return nil, nil
	}
	boxes, ok := e.texts.boxes(e.models, small)
	if !ok {
		return nil, errorf(CodeModelUnavailable, "文字检测模型没有跑出结果，不能做文字增强")
	}
	sx, sy := float64(r.W)/float64(small.W), float64(r.H)/float64(small.H)
	out := make([]raster.TextBox, len(boxes))
	for i, b := range boxes {
		out[i] = b.Scale(sx, sy)
	}
	return out, nil
}

// textBoxCache 留着最近几张图（按尺寸和像素的散列）上模型找到的文字行（最近用的在后面）。模型对同样的输入给同样的框，留着只是
// 不重跑。每个 [Env] 一个。
type textBoxCache struct {
	mu   sync.Mutex
	seed maphash.Seed
	list []textBoxEntry
}

type textBoxEntry struct {
	key   uint64
	boxes []raster.TextBox
}

// boxes 同 m.TextBoxes(img)，同一张图直接用上次的结果。
func (c *textBoxCache) boxes(m Models, img *raster.Raster) ([]raster.TextBox, bool) {
	var h maphash.Hash
	h.SetSeed(c.seed)
	h.Write([]byte{byte(img.Ch), byte(img.W), byte(img.W >> 8), byte(img.W >> 16), byte(img.H), byte(img.H >> 8), byte(img.H >> 16)})
	h.Write(img.Pix)
	key := h.Sum64()
	c.mu.Lock()
	for i, e := range c.list {
		if e.key == key {
			c.list = append(slices.Delete(c.list, i, i+1), e)
			c.mu.Unlock()
			return e.boxes, true
		}
	}
	c.mu.Unlock()
	boxes, ok := m.TextBoxes(img)
	if !ok {
		return nil, false
	}
	c.mu.Lock()
	if len(c.list) >= textBoxCacheSize {
		c.list = slices.Delete(c.list, 0, 1)
	}
	c.list = append(c.list, textBoxEntry{key: key, boxes: boxes})
	c.mu.Unlock()
	return boxes, true
}

// textSpans 把文字行（w×h 的图上的旋转矩形）换成每一行像素里落在文字行内的区间 [x0, x1)（几个文字行重叠的合并，按 x 排）。
// 矩形长、宽各往外放宽短边的 textPad/256；像素中心 (x + ½, y + ½) 落在矩形里（含边上）的算。坐标换成 1/16 像素的整数再算。
func textSpans(boxes []raster.TextBox, w, h int) [][][2]int {
	spans := make([][][2]int, h)
	for _, b := range boxes {
		var q [4][2]int64
		if !padBox(b, &q) {
			continue
		}
		ylo, yhi := q[0][1], q[0][1]
		for _, p := range q {
			ylo, yhi = min(ylo, p[1]), max(yhi, p[1])
		}
		for y := max(0, int(ceilDiv(ylo-8, 16))); y <= min(h-1, int(floorDiv(yhi-8, 16))); y++ {
			yc := int64(y)*16 + 8
			xl, xr := int64(math.MaxInt64), int64(math.MinInt64)
			for i := range q {
				a, c := q[i], q[(i+1)%4]
				if (yc < a[1] && yc < c[1]) || (yc > a[1] && yc > c[1]) {
					continue
				}
				if a[1] == c[1] {
					xl, xr = min(xl, a[0], c[0]), max(xr, a[0], c[0])
					continue
				}
				num, den := (c[0]-a[0])*(yc-a[1]), c[1]-a[1]
				if den < 0 {
					num, den = -num, -den
				}
				x := a[0] + floorDiv(num, den)
				xl, xr = min(xl, x), max(xr, x)
			}
			x0, x1 := max(0, int(ceilDiv(xl-8, 16))), min(w, int(floorDiv(xr-8, 16))+1)
			if xl <= xr && x0 < x1 {
				spans[y] = append(spans[y], [2]int{x0, x1})
			}
		}
	}
	for y, s := range spans {
		spans[y] = mergeSpans(s)
	}
	return spans
}

// padBox 把旋转矩形 b 的长、宽各往外放宽短边的 textPad/256，四个角换成 1/16 像素的整数写进 q。差不多是正方形的（长边不到短边的
// textSquare/256：一两个字、几个数字）方向不可靠（模型可能给出斜 45° 的框，切掉字的四个角），换成它的外接矩形再放宽。退化的
// （边长为 0、不是数）不要。
func padBox(b raster.TextBox, q *[4][2]int64) bool {
	ux, uy := b.Pts[1][0]-b.Pts[0][0], b.Pts[1][1]-b.Pts[0][1]
	vx, vy := b.Pts[3][0]-b.Pts[0][0], b.Pts[3][1]-b.Pts[0][1]
	lu, lv := math.Hypot(ux, uy), math.Hypot(vx, vy)
	if !(lu > 0 && lv > 0) || math.IsInf(lu+lv, 0) {
		return false
	}
	if max(lu, lv)*256 < textSquare*min(lu, lv) {
		x0, y0, x1, y1 := b.Bounds()
		b.Pts = [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
		ux, uy, vx, vy = x1-x0, 0, 0, y1-y0
		lu, lv = ux, vy
	}
	grow := 2 * min(lu, lv) * textPad / 256
	fu, fv := (1+grow/lu)/2, (1+grow/lv)/2
	var cx, cy float64
	for _, p := range b.Pts {
		cx, cy = cx+p[0]/4, cy+p[1]/4
	}
	for i, s := range [4][2]float64{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		x := cx + s[0]*fu*ux + s[1]*fv*vx
		y := cy + s[0]*fu*uy + s[1]*fv*vy
		q[i] = [2]int64{int64(math.Round(x * 16)), int64(math.Round(y * 16))}
	}
	return true
}

// floorDiv、ceilDiv 是向下、向上取整的整数除法（d > 0）。
func floorDiv(a, d int64) int64 {
	if a >= 0 {
		return a / d
	}
	return -((-a + d - 1) / d)
}

func ceilDiv(a, d int64) int64 { return -floorDiv(-a, d) }
