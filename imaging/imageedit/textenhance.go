package imageedit

// 文字增强（requirements 5.14，M18-4b）：印章增强之后、亮度对比度之前，在文字检测模型（[Models.TextBoxes]）找到的文字行里，
// 把比纸暗的像素按这一档往更深拉（淡字变清楚）。文字行外的像素、行里的纸面一个字节都不变；不加粗、不补画笔画（只改已经比纸
// 暗的像素，一笔按同一个倍数加深吸的墨，轮廓不变）。
//
//  1. 文字行：模型在这一步的输入上跑。全尺寸生成时先按预览的比例缩小一份给它（[textModelScale]：和预览时模型看到的图一样大，
//     预览、保存找到的行差不多；模型自己再缩到长边 960）。每行一个旋转矩形，按比例换到这张图上（差不多是正方形的换成外接矩形），
//     长、宽各往外放宽短边的 textPad/256，像素中心落在矩形里的算这一行（定点数）。几行重叠的地方只算一次；
//  2. 纸色：同背景白化（[estimateBackground]，在这一步的输入上重新估，跟得上阴影、发黄）。吸墨 a = 255 − 按纸的亮度归一后的
//     亮度（纸面是 0，越暗越大）；
//  3. 门槛：a ≤ textGate（比纸暗不到 8%：纸面的杂色、JPEG 的色斑）不改；textGate 往上 textRamp 之间按比例逐渐加到全量（笔画边上
//     不出硬边）；
//  4. 印章色不算：红、品红、紫（260°～285° 逐渐算满，285°～360°～8° 全算，8°～20° 逐渐减到 0）、色度（同印章增强，[sealChroma]）
//     过了 textChromaLo 的像素按程度不加深（全算的一点不动），也不算进下面的 D；离这样的像素 textCoreMM 以内的也按它的程度不加深
//     （章的笔画边上颜色淡、JPEG 色度被平均掉的一圈）。印章几乎总是盖在落款的文字行上，环、星、章上的字一部分落在文字行的矩形里：
//     加深了会在章上出一块块方的深色。红章、红头的字要加深用印章增强。蓝、黑、灰、铅笔的字照常加深（压在章上、挨着章的笔画不动）。
//     参数里有章框时（M19-3，seals.go）只有框里的印章色这样不加深，框外的红、紫笔画（红头、红笔字）当普通的字加深（色相不变）；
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
// 一样。参数是在合成的扫描件上调的（M18-4b），拿到真实的淡字扫描件后重调。

import (
	"hash/maphash"
	"math"
	"slices"
	"sync"

	"doclite/imaging/imagehdr"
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

// textEnhance 就地做文字增强（算法见文件开头）。mm 是每毫米的像素数，scale 是 r 相对全尺寸的比例（[Env.Render]），info 是原图的
// 文件头（按它算预览的比例）。zones 是章框（M19-3）：不为 nil 时只有框里的印章色不加深，nil 时整张的印章色都不加深。
func (e *Env) textEnhance(r *Raster, level string, mm, scale float64, info imagehdr.Info, zones *sealZones) error {
	boxes, err := e.textLines(r, scale, info)
	if err != nil || len(boxes) == 0 {
		return err
	}
	spans := textSpans(boxes, r.W, r.H)
	bg := estimateBackground(r, mm).rows(r.W, r.H)
	rad := max(1, int(math.Round(textCoreMM*mm)))
	// inkAt 是第 y 行（纸色 b）第 x 个像素的吸墨 a 和按文字加深的程度 keep（0～256：印章色的小，文件开头第 4 条）。sealy：这个像素
	// 的印章色算不算（在章框里，或参数里没有章框）。
	inkAt := func(row []byte, b []int32, x int, sealy bool) (int, int) {
		if r.Ch == 1 {
			return 255 - int(norm(row[x], b[x])), 256
		}
		p := row[x*3 : x*3+3]
		a := 255 - int(norm(byte(lumaOf(p[0], p[1], p[2])), b[x*4+3]))
		if a <= textGate || !sealy {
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
	// 第一遍：文字行里比门槛深的像素的 a（印章色的按程度减掉）、印章色的程度（256 − keep）各自往左右各 rad 个像素取最大（core、
	// seal 是每行的结果，第二遍再往上下取最大）。
	core, seal := make([]byte, r.W*r.H), make([]byte, r.W*r.H)
	parallelRows(r.H, func(y0, y1 int) {
		br := bg.clone()
		for y := y0; y < y1; y++ {
			if len(spans[y]) == 0 {
				continue
			}
			b := br.at(y)
			row := r.Pix[y*r.W*r.Ch : (y+1)*r.W*r.Ch]
			out, sout := core[y*r.W:(y+1)*r.W], seal[y*r.W:(y+1)*r.W]
			zc := zones.cursor(y)
			for _, sp := range spans[y] {
				for x := sp[0]; x < sp[1]; x++ {
					a, keep := inkAt(row, b, x, zc.in(x))
					if a <= textGate {
						continue
					}
					x0, x1 := max(0, x-rad), min(r.W-1, x+rad)
					if v := byte(min(255, 256-keep)); v > 0 {
						for k := x0; k <= x1; k++ {
							sout[k] = max(sout[k], v)
						}
					}
					if a = a * keep >> 8; a <= textGate {
						continue
					}
					for k := x0; k <= x1; k++ {
						out[k] = max(out[k], byte(a))
					}
				}
			}
		}
	})
	// 第二遍：加深（每个像素只读 core、seal，只改自己）。
	gain := textGain[level]
	parallelRows(r.H, func(y0, y1 int) {
		br := bg.clone()
		for y := y0; y < y1; y++ {
			if len(spans[y]) == 0 {
				continue
			}
			b := br.at(y)
			row := r.Pix[y*r.W*r.Ch : (y+1)*r.W*r.Ch]
			ya, yb := max(0, y-rad), min(r.H-1, y+rad)
			zc := zones.cursor(y)
			for _, sp := range spans[y] {
				for x := sp[0]; x < sp[1]; x++ {
					a, keep := inkAt(row, b, x, zc.in(x))
					if a <= textGate {
						continue
					}
					d, sn := byte(a), byte(0) // 自己有多深是下限（有点像印章色的像素没算进 core）
					for yy := ya; yy <= yb; yy++ {
						d, sn = max(d, core[yy*r.W+x]), max(sn, seal[yy*r.W+x])
					}
					if keep = min(keep, 256-int(sn)); keep <= 0 {
						continue
					}
					w := int64(min(256, (a-textGate)*256/textRamp) * keep >> 8)
					g := 256 + (int64(gain[d])-256)*w>>8 // 这个像素的倍数（×256）
					if g <= 256 {
						continue
					}
					paper := [3]int32{b[x]} // ×16：灰度图只有亮度，RGB 图下面换成每个通道的
					if r.Ch == 3 {
						paper = [3]int32{b[x*4], b[x*4+1], b[x*4+2]}
						if l := b[x*4+3]; textChroma(row[x*3:x*3+3], [3]int32{l, l, l}) < textChroma(row[x*3:x*3+3], paper) {
							paper = [3]int32{l, l, l}
						}
					}
					for k := 0; k < r.Ch; k++ {
						ink := 255 - int64(norm(row[x*r.Ch+k], paper[k]))
						more := min(255, (ink*g+128)>>8) - ink // 归一后多吸的墨
						v := int64(row[x*r.Ch+k]) - roundDiv(more*int64(paper[k]), 255*16)
						row[x*r.Ch+k] = byte(max(0, v))
					}
				}
			}
		}
	})
	return nil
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
// model_unavailable 的话一样。调用方要在生成之前先知道时用（服务端的处理接口把这一步记 unavailable、照常出图，M19-5）。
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
func (e *Env) textLines(r *Raster, scale float64, info imagehdr.Info) ([]TextBox, error) {
	if err := e.textModelError(); err != nil {
		return nil, err
	}
	small := r
	if f := textModelScale(scale, info); f < 0.99 {
		small = downscale(r, max(1, int(math.Round(float64(r.W)*f))), max(1, int(math.Round(float64(r.H)*f))))
	}
	if min(small.W, small.H) < textMinSide {
		return nil, nil
	}
	boxes, ok := e.texts.boxes(e.models, small)
	if !ok {
		return nil, errorf(CodeModelUnavailable, "文字检测模型没有跑出结果，不能做文字增强")
	}
	sx, sy := float64(r.W)/float64(small.W), float64(r.H)/float64(small.H)
	out := make([]TextBox, len(boxes))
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
	boxes []TextBox
}

// boxes 同 m.TextBoxes(img)，同一张图直接用上次的结果。
func (c *textBoxCache) boxes(m Models, img *Raster) ([]TextBox, bool) {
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
func textSpans(boxes []TextBox, w, h int) [][][2]int {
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
func padBox(b TextBox, q *[4][2]int64) bool {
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
