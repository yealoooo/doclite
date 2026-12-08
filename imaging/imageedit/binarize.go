package imageedit

// 二值化（requirements 5.12）：在前面几步之后的亮度上（开了二值化的彩色图在清理一开始
// 就按 0.299/0.587/0.114 转了灰度，红章会变黑），结果只有黑（0）白（255）。
//
// 手动（threshold 1–255）：整页一个阈值，亮度 < 阈值的黑、其余白。
//
// 自动（threshold 0）：按局部定。原来的做法是整页一个阈值（Otsu，不低于纸面亮度——亮度的中位数——的 3/4），真实扫描件上灰底的
// 地图、折缝阴影、灰色复印的图纸、照片变成大块黑。现在：
//  1. 每个像素按纸色归一（[estimatePaper]，和去噪点、背景白化同一个估法：发黄、发灰、阴影都跟着走，纸面变成 255），得到 n；
//  2. 整页的阈值 tp：在 n 上按原来的算法算（Otsu，不低于中位数的 3/4）；
//  3. 局部的阈值 T：以这个像素为中心、半径 binRadiusMM（2 mm）的窗口（图边上截断）里 n 的 Sauvola 阈值（k = 0.2，R = 128：
//     T = m·(1 + k·(s/R − 1))，m、s 是窗口里 n 的平均、标准差）；
//  4. 黑：n 低于 tp 和 T，而且 3×3 的平均 vb 满足 2·vb − 255 也低于 tp 和 T（即 vb < (min(tp, T) + 255)/2：孤立一个像素的黑点
//     不要，细笔画不断、不加粗）；或者成片深色：窗口的平均 < binDarkMean、n < binDarkPix（图表的深色柱子、黑边不被掏空——大块
//     深色的中间标准差小，Sauvola 的阈值比平均还低）。
//
// 纸色归一去掉了阴影、灰底（浅灰的底归一后接近纸），Sauvola 只把比周围明显暗的当字，所以灰底上的字、阴影里的字都清楚，大片的灰
// 不变黑。自动时返回的阈值仍是整页一个阈值的等价值（原来的算法在亮度上算的数，界面切到手动时从它开始），实际按局部定。
//
// 照片框（photos；自动、手动都做）：框（裁到图内）里用误差扩散的点表现深浅，不按阈值切成大块的黑白。按纸色归一后
// ≥ ditherPaper 的当白（框比照片大一圈，框里夹着的纸和框外一样白），Floyd–Steinberg 误差扩散（7、3、5、1），蛇形扫描（偶数行
// 从左到右、奇数行从右到左），≥ 128 白、否则黑。大照片（框的面积超过 ditherBigMM2 平方毫米，约 150 cm²，大于约 A6）的点是
// 1/ditherDotDPI 英寸见方（300 dpi 全尺寸是 2×2 像素，缩小的预览上是 1 像素：先把一块取平均再扩散，整块写同一个值），不然是 1 像素：
// 真实扫描件上整页照片逐像素扩散的 G4 文件比原 JPEG 大 3 倍（6.2 MB 比 1.9 MB），2×2 的点约 1.8 MB。框外不受影响（不用照片框外
// 的过渡带）。
//
// 1 位黑白的原图：自动也是整页一个阈值，照片框里不加点（原图本来就是黑白的，结果和原图一样；按局部定会去掉孤立的点）。
//
// 逐像素的运算全是整数（Sauvola 的比较写成整数、整数平方根）；整页阈值的 Otsu、窗口半径、点的大小用到浮点，都是普通的 IEEE 运算
// （没有可能被合成 FMA 的乘加），不同电脑上一样。按行分段并行，每个像素的结果只取决于输入：同一组参数在不同电脑上结果一样。

import (
	"math"
	"math/bits"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	// binRadiusMM：自动二值化的窗口半径（毫米，至少 2 像素；窗口是 (2·半径 + 1) 像素见方，图边上截断）。
	binRadiusMM = 2.0
	// binDarkMean、binDarkPix：窗口里 n 的平均 < binDarkMean 而且这个像素的 n < binDarkPix 的算黑（成片深色）。
	binDarkMean = 110
	binDarkPix  = 150
	// ditherPaper：照片框里按纸色归一后 ≥ 它的当白。
	ditherPaper = 236
	// ditherBigMM2、ditherDotDPI：照片框的面积超过 ditherBigMM2 平方毫米时点是 1/ditherDotDPI 英寸见方。
	ditherBigMM2 = 15000
	ditherDotDPI = 150
)

// binarize 就地二值化灰度图 r（算法见文件开头）：threshold 0 = 自动，1–255 = 手动；mm 是这张图上每毫米的像素数，photos 是照片框
// （nil：没有）。返回整页一个阈值：手动是 threshold，自动是等价值（切到手动时的起点）。1 位黑白的原图用 [binarizeGlobal]。
func binarize(r *raster.Raster, threshold int, mm float64, photos *photoZones) int {
	var n []byte // 按纸色归一后的亮度，要在改 r 之前算
	if threshold == 0 || photos != nil {
		n = paperNorm(r, mm, photos)
	}
	t := threshold
	if threshold == 0 {
		t = globalThreshold(r.Pix)
		binarizeLocal(r, n, mm)
	} else {
		binarizeGlobal(r, threshold)
	}
	if photos != nil {
		dither(r, n, mm, photos)
	}
	return t
}

// globalThreshold 是整页一个阈值：Otsu，但不低于中位数 × autoPaper/256。
func globalThreshold(g []byte) int {
	h := raster.Histogram(g)
	return max(raster.Otsu(h), (raster.Percentile(h, 0.5)*autoPaper+128)>>8)
}

// binarizeGlobal 就地按整页一个阈值二值化：亮度 < 阈值的黑、其余白。threshold 0 用 [globalThreshold]。返回用的阈值。
func binarizeGlobal(r *raster.Raster, threshold int) int {
	t := threshold
	if t == 0 {
		t = globalThreshold(r.Pix)
	}
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		row := r.Pix[y0*r.W : y1*r.W]
		for i, v := range row {
			if int(v) < t {
				row[i] = 0
			} else {
				row[i] = 255
			}
		}
	})
	return t
}

// paperNorm 是灰度图 r 每个像素按纸色归一后的值（[norm]；纸色同背景白化，[estimatePaper]，和照片框重叠的格子由框外补上）。
func paperNorm(r *raster.Raster, mm float64, photos *photoZones) []byte {
	base := estimatePaper(r, mm, false, photos).rows(r.W, r.H)
	n := make([]byte, len(r.Pix))
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		br := base.clone()
		for y := y0; y < y1; y++ {
			b := br.at(y)
			out := n[y*r.W : (y+1)*r.W]
			for x, v := range r.Pix[y*r.W : (y+1)*r.W] {
				out[x] = norm(v, b[x])
			}
		}
	})
	return n
}

// binarizeLocal 按 n（按纸色归一后的亮度）定每个像素的黑白（自动，算法见文件开头），写进 r.Pix。窗口里的和 S、平方和 Q 用列和
// 滑动算：每段行自己从头建一组列和（每列窗口里那几行的和、平方和），逐行加上新进来的一行、减去出去的一行，每个像素再横着滑；和都是
// 精确的整数，结果和怎么分段无关。
//
// Sauvola（k = 0.2，R = 128）写成整数：N 是窗口的像素数，D = N·Q − S²，sd = ⌊√D⌋（N 倍的标准差），
// T = (S/N)·(0.8 + (sd/N)/640) = S·(512·N + sd) / (640·N²)，所以"x 低于 T"就是 640·N²·x < S·(512·N + sd)。int64 不会溢出：
// 窗口半径最多 round(2 mm × 4800/25.4) = 378 像素（maxAlgorithmDPI），N ≤ 757² = 573049；sd ≤ 127.5·N，两边都不超过
// 255·640·N² ≈ 5.4e16，N·Q ≤ 255²·N² ≈ 2.1e16（int64 到 9.2e18）。
func binarizeLocal(r *raster.Raster, n []byte, mm float64) {
	w, h := r.W, r.H
	tp := int64(globalThreshold(n))
	rad := max(2, int(math.Round(binRadiusMM*mm)))
	parallel.For(h, parallel.MinRows, func(y0, y1 int) {
		colS := make([]int32, w) // 每列窗口里那几行的和（最多 757·255）
		colQ := make([]int32, w) // 平方和（最多 757·255² ≈ 4.9e7）
		lo := max(0, y0-rad)
		hi := lo // 列和里是 [lo, hi) 这几行
		add := func(y int, sign int32) {
			for x, v := range n[y*w : (y+1)*w] {
				colS[x] += sign * int32(v)
				colQ[x] += sign * int32(v) * int32(v)
			}
		}
		for y := y0; y < y1; y++ {
			for ; hi < min(h, y+rad+1); hi++ {
				add(hi, 1)
			}
			for ; lo < y-rad; lo++ {
				add(lo, -1)
			}
			rows := int64(hi - lo)
			var S, Q int64
			xl, xh := 0, 0 // 窗口里是 [xl, xh) 这几列
			out := r.Pix[y*w : (y+1)*w]
			for x, v := range n[y*w : (y+1)*w] {
				for ; xh < min(w, x+rad+1); xh++ {
					S += int64(colS[xh])
					Q += int64(colQ[xh])
				}
				for ; xl < x-rad; xl++ {
					S -= int64(colS[xl])
					Q -= int64(colQ[xl])
				}
				N, vi := rows*int64(xh-xl), int64(v)
				black := false
				switch {
				case vi < binDarkPix && S < binDarkMean*N: // 成片深色
					black = true
				case vi < tp:
					a, b := 640*N*N, S*(512*N+isqrt(N*Q-S*S))
					if a*vi < b {
						u := int64(2*box3(n, w, h, x, y) - 255)
						black = u < tp && a*u < b
					}
				}
				if black {
					out[x] = 0
				} else {
					out[x] = 255
				}
			}
		}
	})
}

// box3 是 n 在 (x, y) 的 3×3（图边上截断）的平均，四舍五入。
func box3(n []byte, w, h, x, y int) int {
	s, c := 0, 0
	for yy := max(0, y-1); yy <= min(h-1, y+1); yy++ {
		for _, v := range n[yy*w+max(0, x-1) : yy*w+min(w, x+2)] {
			s += int(v)
			c++
		}
	}
	return (s + c/2) / c
}

// isqrt 是 ⌊√d⌋（d ≤ 0 是 0）：牛顿法，从不小于 √d 的 2 的幂往下走，整数运算。
func isqrt(d int64) int64 {
	if d <= 1 {
		return max(d, 0)
	}
	x := int64(1) << ((bits.Len64(uint64(d)) + 1) / 2)
	for {
		y := (x + d/x) >> 1
		if y >= x {
			return x
		}
		x = y
	}
}

// dither 把照片框里的像素换成误差扩散的点（算法见文件开头），写进 r.Pix：n 是按纸色归一后的亮度（框外不看）。误差 ×16 存在两行
// 缓冲里（这一行、下一行，两头各多一格），读的时候四舍五入。几个框重叠时后面的框盖住前面的。
func dither(r *raster.Raster, n []byte, mm float64, photos *photoZones) {
	w, h := r.W, r.H
	for _, b := range photos.boxes {
		x0, y0, x1, y1 := max(0, b[0]), max(0, b[1]), min(w, b[2]), min(h, b[3])
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		blk := 1 // 点的边长（像素）
		if float64((x1-x0)*(y1-y0)) > ditherBigMM2*mm*mm {
			blk = max(1, int(math.Round(mm*25.4/ditherDotDPI)))
		}
		bw, bh := (x1-x0+blk-1)/blk, (y1-y0+blk-1)/blk
		cur, next := make([]int32, bw+2), make([]int32, bw+2)
		for by := 0; by < bh; by++ {
			clear(next)
			ya, yb := y0+by*blk, min(y1, y0+(by+1)*blk)
			d := 1 // 蛇形：偶数行从左到右，奇数行从右到左
			if by%2 == 1 {
				d = -1
			}
			for k := 0; k < bw; k++ {
				bx := k
				if d < 0 {
					bx = bw - 1 - k
				}
				xa, xb := x0+bx*blk, min(x1, x0+(bx+1)*blk)
				var sum, cnt int32
				for y := ya; y < yb; y++ {
					for _, v := range n[y*w+xa : y*w+xb] {
						if v >= ditherPaper {
							v = 255
						}
						sum += int32(v)
						cnt++
					}
				}
				v := (sum+cnt/2)/cnt + (cur[bx+1]+8)>>4
				o := byte(0)
				if v >= 128 {
					o = 255
				}
				for y := ya; y < yb; y++ {
					row := r.Pix[y*w+xa : y*w+xb]
					for i := range row {
						row[i] = o
					}
				}
				e := v - int32(o)
				cur[bx+1+d] += 7 * e
				next[bx+1-d] += 3 * e
				next[bx+1] += 5 * e
				next[bx+1+d] += e
			}
			cur, next = next, cur
		}
	}
}

// AutoInk 按"黑白"的自动做法（binarize.threshold 0，没有照片框）分墨和纸（比两版的差异用）：ink 为 true 是墨；norm 是按纸色归一后的亮度（纸 255）。
// 不改 pix。
func AutoInk(pix []byte, w, h int, mm float64) (ink []bool, norm []byte) {
	norm = paperNorm(&raster.Raster{W: w, H: h, Ch: 1, Pix: pix}, mm, nil)
	out := &raster.Raster{W: w, H: h, Ch: 1, Pix: make([]byte, w*h)}
	binarizeLocal(out, norm, mm)
	ink = make([]bool, w*h)
	for i, v := range out.Pix {
		ink[i] = v == 0
	}
	return ink, norm
}

// PaperNorm 是灰度图 r 按纸色归一后的亮度（纸 255；没有照片框）。mm 是每毫米的像素数（[PxPerMM]）。
func PaperNorm(r *raster.Raster, mm float64) []byte { return paperNorm(r, mm, nil) }
