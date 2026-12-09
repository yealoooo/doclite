package imageedit

// 弯曲矫正（requirements 5.12）：书页靠近书脊弯起来、文字行成了弧线时，按一张位移网格只上下挪像素，把行拉直
// （书脊旁被压窄的字不展宽）。画布尺寸不变，挪出图的地方补白（同纠斜补的角）。
//
// 网格（settings.dewarp，[Dewarp]）：cols × rows 个点均匀铺满旋转、纠斜之后的图，第一个点在左上角、最后一个在右下角，
// dy 按行排，是这个点上下挪的距离（图高的万分之一）。生成的图上 (x, y) 取纠斜后的图上 (x, y + D(x, y) × 图高 / 10000)
// 的像素（正数从下面取，内容往上挪）。D 在网格点之间用 Catmull-Rom 三次样条插值（先竖着、再横着；两端外面各补一个按直线
// 延长的点，所以没有折角，只有两个点时就是直线），像素的位置按像素中心算：第 x 列在网格上的坐标是 (x + ½) / 宽 × (cols − 1)。
// 预览（缩小图）和保存（全尺寸）同一套算法，网格按比例。全是整数：权重是 2^14 的定点数，位移是 2^16 的定点像素，取像素按
// 1/256 像素做竖直方向的线性插值（只上下挪，所以双线性就是竖着的两点插值），图外的算白——同一个网格在哪台电脑上结果都一样。
//
// 检测（[detectDewarp]，长边 2400 的缩小图上，在转过、纠斜之后的图上测）：宁可测不出，不把没弯的页拉坏。
//  1. 取字同自动纠斜（[textMask]、只留字大小的连通块），字高 em 取连通块高度的 dewarpEmQ 分位；很小的块（噪点、阴影里的斑）
//     不要。块不到 dewarpMinBlobs 个、墨超过 dewarpMaxInk%、em 不到 dewarpMinEm 像素（字太小，行中心量不准）测不出。
//  2. 连成行：每行像素里相隔不超过 dewarpSmear 个 em 的墨连起来（横着抹），8 连通分块；太厚（每列厚度的中位数 >
//     dewarpMaxThick 个 em：几行连在一起、竖排、图）的块不算。块里每列的上沿、下沿按 1 个 em 一段取中位数，中点是这一段的
//     行中心（太薄的列——标点、一横——不算）。被标点隔开的几段（相隔不到 dewarpLink 个 em、接口处的中心差不到 dewarpLinkDY
//     个 em）连成一行。每段再用前后各 2 段的直线拟合平滑（离得远的段先去掉，行末弯得急的地方不会被拉平）。短于 dewarpMinLen
//     个 em、或不到最长那行 dewarpMinFrac 的行不用（表格里一格格的字、标题、段末的短行）。
//  3. 去掉整页的倾斜（[dewarpDetilt]：各行局部斜率最集中的值），每行的目标高度 T 取它各段中心的中位数，位移 = 中心 − T。
//  4. 拟合网格：网格点的值用最小二乘拟合各行的位移（基函数就是生成时的插值），加上相邻网格点二阶差分（平滑）和一阶差分
//     （没有字的地方——书脊旁、两页之间——平着延续）的惩罚；有字的范围（最左、最右的段，最上、最下的行）外面的相邻网格点之间
//     一阶差分的惩罚是 dewarpHoldOut（拉平，页边不外推：原来按二阶差分顺着往外延，平扫的页上页边被挪 1～2 mm、
//     表格页的角被拉起 2% 图高）；稳健：残差超过 dewarpOutlierK 倍均方根的去掉再拟合，共三遍。
//     拟合完把不超过 dewarpMaxTilt（0.3°）的倾斜加回去（矫正后的行是水平的）；更歪的不加，网格里随 x 线性变的部分（倾斜估得
//     不准剩下的）也去掉：只拉弯、不拉斜，不然竖笔画被错切、字成斜体。
//  5. 测不出（null，[dewarpDetail] 给出是哪一条）：行不到 dewarpMinLines；相邻行的间距不在 dewarpMinPitch～dewarpMaxPitch 个
//     em（竖排的字排整齐了也连成"行"但只隔一个字距；表格、照片的纹路隔得远）；离群的超过 dewarpMaxOutliers%；有邻行的行不到
//     dewarpMinPaired%；用上下邻行预测的位移误差超过位移的 dewarpMaxNeighbor 倍（相邻行弯得不一样：手写、图案）；残差超过弯曲
//     幅度的 dewarpMaxResidual 倍；行本来就直：弯曲幅度（拟合值去掉平面 a + b·x + c·y——倾斜、整体挪动和缩放——之后的
//     dewarpBendPct% 分位）< dewarpMinBend（图高的万分之一），或不到 dewarpMinBendEm 个 em（真实的平扫页上行中心有
//     0.1～0.15 em 的起伏，原来 12 页被当成弯的）。
//
// 检测用浮点（最小二乘、Cholesky 分解），arm64 上编译器会把乘加融合成一条指令（FMA），x86 上不会，所以不同 CPU 上临界的页
// 可能差一点（测得出、测不出，或网格差 1）；保存时按记下的网格生成（整数），是确定的。
//
// 参数是在合成的书页扫描件上调的；后来在用户的真实扫描件（一卷档案 202 页，都是平扫的）上加了页边不外推、
// dewarpMinBendEm，提高了 dewarpMinEm。弯的书页还没有真实样本。

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// Dewarp 是弯曲矫正的位移网格（settings.dewarp）：Cols × Rows 个点，DY 按行排（Rows × Cols 个），单位是图高的万分之一。
type Dewarp struct {
	Cols int   `json:"cols"`
	Rows int   `json:"rows"`
	DY   []int `json:"dy"`
}

// 网格的限制（BRIDGE.md）。
const (
	minDewarpGrid   = 2
	maxDewarpGrid   = 25
	maxDewarpPoints = 200
	maxDewarpDY     = 1000
)

// 检测时网格的大小：横着密（书脊旁弯得急），竖着疏（行的弯法沿书脊方向变得慢）。
const (
	dewarpCols = 25
	dewarpRows = 8
)

// 检测的参数（见文件开头）。
const (
	// 取字（1）
	dewarpEmQ      = 0.80 // 字高 em 是字块高度的这个分位
	dewarpEmMinPix = 6    // 算字高的块至少这么多像素
	// dewarpMinEm：em 至少这么多像素（字太小测不出：行中心差 1 像素就是 0.15 em，量不准）。从 5 提高：超长折页缩到长边
	// 2400 后字高 7 像素，误测成弯的。
	dewarpMinEm    = 8
	dewarpMinBlobs = 50  // 字块至少这么多个
	dewarpMaxInk   = 30  // 墨最多占全图的这个百分比
	dewarpMinBlob  = 0.2 // 连行的块（外接框的长边）至少这么多个 em（更小的是噪点、阴影里的斑）

	// 连成行（2）
	dewarpSmear         = 1.5  // 横着抹：相隔不超过这么多个 em 的墨连起来
	dewarpMaxBandEm     = 12   // 抹过的块最高这么多个 em（再加 8 像素的余量）：更高的是图、表格
	dewarpMaxThick      = 1.8  // 行的中位厚度最多这么多个 em
	dewarpMinColThick   = 0.5  // 一列的厚度至少这么多个 em 才算行的上下沿（更薄的是标点、一横）
	dewarpMinColCover   = 3    // 一段里至少 1/这么多 的列有上下沿
	dewarpLink          = 4.0  // 同一行被隔开的两段最多相隔这么多个 em
	dewarpLinkDY        = 0.45 // 接上的两段在接口处的中心最多差这么多个 em
	dewarpSmoothSpan    = 2    // 平滑每段用前后各这么多段的直线拟合
	dewarpSmoothDrop    = 0.12 // 平滑时偏离直线超过这么多个 em 的段（标点、一横）去掉，最多去 dewarpSmoothMaxDrop 个
	dewarpSmoothMaxDrop = 2
	dewarpMinLen        = 8   // 行至少这么多个 em 长（段数）
	dewarpMinFrac       = 0.3 // 行至少是最长的那行的这么多
	dewarpMinLines      = 5   // 至少这么多行

	// 去掉倾斜（3）：各行相隔 dewarpSlopeGap 段的局部斜率，按 dewarpSlopeStep 一格、两边各 dewarpSlopeBins 格（±0.3）做直方图，
	// ±dewarpSlopeSmooth 格三角平滑后的峰，再取峰两边 dewarpSlopeWin 以内的平均。
	dewarpSlopeGap    = 2
	dewarpSlopeBins   = 300
	dewarpSlopeStep   = 0.001
	dewarpSlopeSmooth = 3
	dewarpSlopeWin    = 0.004

	// 拟合（4）
	dewarpSmoothX      = 0.005  // 横向二阶差分的惩罚（相对每个网格点平均的观测数）
	dewarpSmoothY      = 0.05   // 竖向二阶差分的惩罚
	dewarpHold         = 0.0005 // 一阶差分的惩罚（没有字的地方往外延续）
	dewarpHoldOut      = 0.3    // 有字的范围外（页边、行的两头外面、第一行上面、最后一行下面）一阶差分的惩罚：拉平，不外推
	dewarpFitPasses    = 3      // 稳健拟合的遍数
	dewarpOutlierK     = 3      // 残差超过这么多倍均方根的算离群
	dewarpOutlierFloor = 0.15   // 离群的残差至少这么多个 em

	// 能不能用（5）
	dewarpPitchLook    = 4    // 量行距时往上最多看这么多行
	dewarpPitchOverlap = 4    // 量行距的两行横向至少重叠这么多个 em
	dewarpMinPitch     = 1.3  // 相邻行的间距至少这么多个 em（竖排的字排得整齐时也能连成"行"，但只隔一个字距）
	dewarpMaxPitch     = 3.0  // 最多这么多个 em（成段的正文；表格里一行行的格子、照片里的纹路隔得远）
	dewarpMaxOutliers  = 10   // 离群的观测最多这个百分比
	dewarpMinPaired    = 60   // 有邻行的行至少这个百分比
	dewarpNeighborGap  = 2.5  // 邻行最多隔这么多个行距
	dewarpNeighborOver = 0.5  // 邻行横向重叠至少是较短那行的这么多
	dewarpMaxNeighbor  = 0.8  // 用邻行预测位移的误差最多是位移的这么多倍（相邻行弯得一样；手写、图案不一样）
	dewarpMaxResidual  = 0.35 // 残差的均方根最多是弯曲幅度的这么多倍
	dewarpBendPct      = 99   // 弯曲幅度取偏离的这个百分位
	dewarpMinBend      = 12   // 弯曲幅度（去掉倾斜、整体挪动之后的最大偏离）至少这么多（图高的万分之一）
	dewarpMinBendEm    = 0.25 // 弯曲幅度还要至少是字高的这么多倍（平扫的页行中心的起伏有 0.1～0.15 em，不算弯）
	// dewarpMaxTilt：测出的整页倾斜不超过这么多度才加回网格（纠斜之后剩下的、批量里不到 0.3° 不纠的）。
	dewarpMaxTilt = DeskewMin
)

// 测不出的原因（[dewarpDetail] 给出，测试里看是哪一条挡的）。
const (
	dewarpNoText     = "图太小或整张太暗"
	dewarpFewBlobs   = "字块太少"
	dewarpTooMuchInk = "墨太多"
	dewarpTinyText   = "字太小"
	dewarpFewLines   = "成行的字太少"
	dewarpBadPitch   = "行距不对（竖排、表格、照片）"
	dewarpOutliers   = "离群的观测太多"
	dewarpUnpaired   = "有邻行的行太少"
	dewarpStraight   = "行本来就直"
	dewarpPoorFit    = "拟合的残差太大"
	dewarpUneven     = "相邻行弯得不一样（手写、图案）"
	dewarpNoSolve    = "拟合解不出"
)

// validate 核对网格的形状和取值（BRIDGE.md）。
func (d *Dewarp) validate() error {
	if d.Cols < minDewarpGrid || d.Cols > maxDewarpGrid || d.Rows < minDewarpGrid || d.Rows > maxDewarpGrid {
		return invalid("弯曲矫正的网格要是 2–25 列、2–25 行，不能是 %d×%d", d.Cols, d.Rows)
	}
	if d.Cols*d.Rows > maxDewarpPoints {
		return invalid("弯曲矫正的网格最多 %d 个点，现在是 %d×%d", maxDewarpPoints, d.Cols, d.Rows)
	}
	if len(d.DY) != d.Cols*d.Rows {
		return invalid("弯曲矫正的网格要有 %d×%d = %d 个位移，现在是 %d 个", d.Cols, d.Rows, d.Cols*d.Rows, len(d.DY))
	}
	for _, v := range d.DY {
		if v < -maxDewarpDY || v > maxDewarpDY {
			return invalid("弯曲矫正的位移要在 −1000 到 1000 之间（图高的万分之一）")
		}
	}
	return nil
}

// zero：位移全是 0（同不矫正）。
func (d *Dewarp) zero() bool {
	for _, v := range d.DY {
		if v != 0 {
			return false
		}
	}
	return true
}

// Equal：两个网格一样（nil 和 nil 一样）。
func (d *Dewarp) Equal(o *Dewarp) bool {
	if d == nil || o == nil {
		return d == o
	}
	return d.Cols == o.Cols && d.Rows == o.Rows && slices.Equal(d.DY, o.DY)
}

func (d *Dewarp) clone() *Dewarp {
	if d == nil {
		return nil
	}
	return &Dewarp{Cols: d.Cols, Rows: d.Rows, DY: slices.Clone(d.DY)}
}

// dewarpFrac 是插值权重的定点精度（2^14）。
const dewarpFrac = 14

// dewarpCubic 是 Catmull-Rom 样条在 t（0 ≤ t < 2^14，定点数）处四个点（k−1、k、k+1、k+2）的权重，2^14 的定点数，和正好是
// 2^14：w0 = (−t³ + 2t² − t)/2，w1 = (3t³ − 5t² + 2)/2，w2 = (−3t³ + 4t² + t)/2，w3 = (t³ − t²)/2。
func dewarpCubic(t int64) [4]int64 {
	const T = int64(1) << dewarpFrac
	t2, t3 := t*t, t*t*t
	den := 2 * T * T
	w0 := roundDiv(-t3+2*t2*T-t*T*T, den)
	w2 := roundDiv(-3*t3+4*t2*T+t*T*T, den)
	w3 := roundDiv(t3-t2*T, den)
	return [4]int64{w0, T - w0 - w2 - w3, w2, w3}
}

// dewarpTap 是一个像素在一个方向上用到的网格点：从 base 起的 4 个（下标已经限制在网格内），各自的权重（2^14 的定点数）。
// 两端外面补的点（按直线延长：p(−1) = 2p(0) − p(1)）折算到网格内的点上。
type dewarpTap struct {
	base int
	w    [4]int64
}

// dewarpTaps 是 n 个像素在 nodes 个网格点上的插值权重（第 x 个像素在网格上的坐标是 (x + ½) / n × (nodes − 1)）。
func dewarpTaps(n, nodes int) []dewarpTap {
	out := make([]dewarpTap, n)
	for x := range out {
		s := (int64(2*x+1) * int64(nodes-1) << dewarpFrac) / int64(2*n)
		k := int(s >> dewarpFrac)
		wn := dewarpCubic(s & (1<<dewarpFrac - 1)) // 网格点 k−1、k、k+1、k+2
		// 出界的两个点按直线延长折算到里面：p(−1) = 2p(0) − p(1)，p(nodes) = 2p(nodes−1) − p(nodes−2)。
		if k-1 < 0 {
			wn[1] += 2 * wn[0]
			wn[2] -= wn[0]
			wn[0] = 0
		}
		if k+2 > nodes-1 {
			wn[2] += 2 * wn[3]
			wn[1] -= wn[3]
			wn[3] = 0
		}
		base := max(0, k-1)
		var w [4]int64
		for j, v := range wn {
			if node := k - 1 + j; node >= 0 && node <= nodes-1 {
				w[node-base] += v
			}
		}
		out[x] = dewarpTap{base: base, w: w}
	}
	return out
}

// node 是 base+j 限制在网格内的下标（权重为 0 的槽可能越界）。
func (t *dewarpTap) node(j, nodes int) int { return min(t.base+j, nodes-1) }

// dewarpBuffers 是 w×h 的图按 cols 列的网格弯曲矫正（[dewarp]）时除了输出的图以外的缓冲一共的字节，内存估算用（
// 极宽、极高的图上它比图本身大得多）：每列一个插值记录（40 字节）和展平的网格点、权重（16 + 32 字节），每行一个插值记录（40 字节），
// 每段（最多 8 段同时）一行源图位置（每列 8 字节）和各列的位移（每列网格 8 字节）。
func dewarpBuffers(w, h, cols int) int64 {
	workers := parallel.MaxSegments(h)
	return 88*int64(w) + 40*int64(h) + workers*(8*int64(w)+8*int64(cols))
}

// dewarp 按网格 d 上下挪像素（见文件开头），画布尺寸不变，挪出图的地方补白。返回新的一张，不改 r。
func dewarp(r *raster.Raster, d *Dewarp) *raster.Raster {
	w, h, ch := r.W, r.H, r.Ch
	xt, yt := dewarpTaps(w, d.Cols), dewarpTaps(h, d.Rows)
	// 横向的插值每行都一样：每列的 4 个网格点（限制在网格内，权重为 0 的也照乘）和权重展平成 [x·4 + j]。
	xn := make([]int32, 4*w)
	xw := make([]int64, 4*w)
	for x := range xt {
		for j := 0; j < 4; j++ {
			xn[4*x+j], xw[4*x+j] = int32(xt[x].node(j, d.Cols)), xt[x].w[j]
		}
	}
	out := raster.New(w, h, ch)
	stride := w * ch
	parallel.For(h, parallel.MinRows, func(y0, y1 int) {
		col := make([]int64, d.Cols)
		sy := make([]int64, w)
		for y := y0; y < y1; y++ {
			// 竖着插值：各列网格点在这一行的位移，换成 2^16 的定点像素（图高的万分之一 × 图高 / 10000）。
			ty := &yt[y]
			for i := range col {
				var v int64
				for j := 0; j < 4; j++ {
					if ty.w[j] != 0 {
						v += ty.w[j] * int64(d.DY[ty.node(j, d.Rows)*d.Cols+i])
					}
				}
				col[i] = roundDiv(v*int64(h)*4, 10000) // 2^14 → 2^16
			}
			// 再横着插值：这一行每个像素取的源图位置（16.16 的定点数）。
			for x := range sy {
				k := 4 * x
				dq := xw[k]*col[xn[k]] + xw[k+1]*col[xn[k+1]] + xw[k+2]*col[xn[k+2]] + xw[k+3]*col[xn[k+3]]
				sy[x] = int64(y)<<16 + (dq+1<<(dewarpFrac-1))>>dewarpFrac
			}
			dewarpRow(out.Pix[y*stride:(y+1)*stride], r.Pix, sy, h, ch)
		}
	})
	return out
}

// dewarpRow 生成一行 dst：第 x 个像素取源图 src（高 h、每像素 ch 个字节）第 x 列、第 sy[x] 行（16.16 的定点数）的值，竖着
// 按 1/256 像素线性插值，图外（含上下边外的半个像素）算白。
func dewarpRow(dst, src []byte, sy []int64, h, ch int) {
	stride := len(dst)
	for x, s := range sy {
		iy := int(s >> 16)
		wy := int32(s>>8) & 0xff
		o := x * ch
		out := dst[o : o+ch : o+ch]
		switch {
		case iy >= 0 && iy < h-1:
			i := iy*stride + o
			a, b := src[i:i+ch:i+ch], src[i+stride:i+stride+ch:i+stride+ch]
			for k := range out {
				out[k] = byte((int32(a[k])*(256-wy) + int32(b[k])*wy + 128) >> 8)
			}
		case iy < -1 || iy >= h:
			for k := range out {
				out[k] = 255
			}
		default: // 上下边上：图外的一行算白
			i := iy*stride + o
			for k := range out {
				a, b := int32(255), int32(255)
				if iy >= 0 {
					a = int32(src[i+k])
				}
				if iy+1 < h {
					b = int32(src[i+stride+k])
				}
				out[k] = byte((a*(256-wy) + b*wy + 128) >> 8)
			}
		}
	}
}

// ---- 检测 ----

// dewarpLine 是一行文字：各段（1 个 em 宽）的横坐标（段中心）和行中心。
type dewarpLine struct {
	xs, ys []float64
	t      float64 // 目标高度（各段中心的中位数）
}

// detectDewarp 测 r（转过、纠斜之后的缩小图）上文字行的弯曲，返回网格；测不出、行本来就直时为 nil。
func detectDewarp(r *raster.Raster) *Dewarp {
	d, _ := dewarpDetail(r)
	return d
}

// dewarpDetail 同 detectDewarp，另给出测不出的原因（文件开头的 5，测出时为空）。
func dewarpDetail(r *raster.Raster) (*Dewarp, string) {
	lines, em, why := dewarpLines(r)
	if why != "" {
		return nil, why
	}
	if len(lines) < dewarpMinLines {
		return nil, dewarpFewLines
	}
	return dewarpGrid(lines, em, r.W, r.H)
}

// dewarpPiece 是抹过的墨的一块（连成行之前）：横向范围 [x0, x1]，各段的横坐标和行中心。
type dewarpPiece struct {
	x0, x1 int
	xs, ys []float64
}

// dewarpLines 取字、连成行（见文件开头的 1、2）。第二个返回值是 em（字高），第三个是测不出的原因。
func dewarpLines(r *raster.Raster) ([]dewarpLine, float64, string) {
	w, h := r.W, r.H
	if w < 64 || h < 64 {
		return nil, 0, dewarpNoText
	}
	glyph, em, why := dewarpGlyphs(r)
	if why != "" {
		return nil, 0, why
	}
	band := smearRows(glyph, w, h, int(dewarpSmear*em))
	lines := linkPieces(dewarpPieces(band, w, h, em), em)
	return longLines(lines), em, ""
}

// dewarpGlyphs 取字：文字的墨分块，按块高定 em（字高），很小的块（噪点、阴影里的斑）不要（不连行）。字太少、墨太多、字太小时
// 给出测不出的原因。
func dewarpGlyphs(r *raster.Raster) (glyph []bool, em float64, why string) {
	w, h := r.W, r.H
	dark, ok := textMask(r)
	if !ok {
		return nil, 0, dewarpNoText
	}
	blobs := glyphBlobs(dark, w, h, max(8, max(w, h)/25))
	var heights []int64
	n := 0
	for _, c := range blobs {
		n += c.N
		if c.N >= dewarpEmMinPix {
			heights = append(heights, int64(c.Y1-c.Y0+1))
		}
	}
	if len(heights) < dewarpMinBlobs {
		return nil, 0, dewarpFewBlobs
	}
	if n*100 > w*h*dewarpMaxInk {
		return nil, 0, dewarpTooMuchInk
	}
	em = float64(raster.Quantile(heights, dewarpEmQ))
	if em < dewarpMinEm {
		return nil, 0, dewarpTinyText
	}
	glyph = make([]bool, w*h)
	for _, c := range blobs {
		if float64(max(c.X1-c.X0, c.Y1-c.Y0)+1) >= dewarpMinBlob*em {
			for _, i := range c.Pix {
				glyph[i] = true
			}
		}
	}
	return glyph, em, ""
}

// smearRows 横着抹：同一行像素里相隔不超过 gap 个像素的墨连起来。
func smearRows(glyph []bool, w, h, gap int) []bool {
	band := make([]bool, w*h)
	for y := 0; y < h; y++ {
		row, out := glyph[y*w:(y+1)*w], band[y*w:(y+1)*w]
		last := -1
		for x, d := range row {
			if !d {
				continue
			}
			if last >= 0 && x-last-1 <= gap {
				for k := last + 1; k < x; k++ {
					out[k] = true
				}
			}
			out[x] = true
			last = x
		}
	}
	return band
}

// dewarpPieces 把抹过的每一块切成段（[dewarpBandPiece]）：打标签时直接记下每列的上沿、下沿（top、bot 是整张图的列，一块做完就还原）。
func dewarpPieces(band []bool, w, h int, em float64) []dewarpPiece {
	var pieces []dewarpPiece
	bw := max(2, int(math.Round(em)))
	top, bot := make([]int, w), make([]int, w)
	for i := range top {
		top[i], bot[i] = h, -1
	}
	raster.EachBlob(band, w, h, func(i int) {
		x, y := i%w, i/w
		top[x], bot[x] = min(top[x], y), max(bot[x], y)
	}, func(c raster.Blob) bool {
		ct, cb := top[c.X0:c.X1+1], bot[c.X0:c.X1+1]
		if pc, ok := dewarpBandPiece(c, ct, cb, bw, em); ok {
			pieces = append(pieces, pc)
		}
		for i := range ct {
			ct[i], cb[i] = h, -1
		}
		return true
	})
	return pieces
}

// linkPieces 把同一行被隔开的几段连起来：按左端排序，接在右端相隔不到 dewarpLink 个 em、接口处中心差不多的那一段后面。
// 太短的行不要，行中心抹平（[dewarpSmooth]）。
func linkPieces(pieces []dewarpPiece, em float64) []dewarpLine {
	slices.SortFunc(pieces, func(a, b dewarpPiece) int { return a.x0 - b.x0 })
	used := make([]bool, len(pieces))
	var lines []dewarpLine
	for i := range pieces {
		if used[i] {
			continue
		}
		used[i] = true
		cur := pieces[i]
		xs, ys := slices.Clone(cur.xs), slices.Clone(cur.ys)
		end := cur.x1
		for {
			best, bd := -1, math.Inf(1)
			ey := ys[len(ys)-1]
			for j := range pieces {
				p := pieces[j]
				if used[j] || p.x0 <= end || float64(p.x0-end) > dewarpLink*em {
					continue
				}
				if d := math.Abs(p.ys[0] - ey); d <= dewarpLinkDY*em && d < bd {
					best, bd = j, d
				}
			}
			if best < 0 {
				break
			}
			used[best] = true
			xs = append(xs, pieces[best].xs...)
			ys = append(ys, pieces[best].ys...)
			end = pieces[best].x1
		}
		if len(xs) < dewarpMinLen {
			continue
		}
		ys = dewarpSmooth(xs, ys, em)
		lines = append(lines, dewarpLine{xs: xs, ys: ys, t: raster.Median(ys)})
	}
	return lines
}

// longLines 只留长的行（至少是最长的那行的 dewarpMinFrac）：表格里一格一格的字、标题、段末的短行不用。就地过滤。
func longLines(lines []dewarpLine) []dewarpLine {
	long := 0.0
	for _, l := range lines {
		long = max(long, l.xs[len(l.xs)-1]-l.xs[0])
	}
	keep := lines[:0]
	for _, l := range lines {
		if l.xs[len(l.xs)-1]-l.xs[0] >= dewarpMinFrac*long {
			keep = append(keep, l)
		}
	}
	return keep
}

// dewarpBandPiece 把抹过的一块（外接框 c，每列的上沿 top、下沿 bot，没有墨的列 bot 是 −1）按 bw（1 个 em）一段切开，
// 取每段各列上沿、下沿的中位数，中点是这一段的行中心。太宽太高（图、表格）、太厚（几行连在一起、竖排）的块、不到两段的
// 不要。
func dewarpBandPiece(c raster.Blob, top, bot []int, bw int, em float64) (dewarpPiece, bool) {
	cw := c.X1 - c.X0 + 1
	if cw < 2*bw || c.Y1-c.Y0+1 > dewarpMaxBandEm*int(em)+8 {
		return dewarpPiece{}, false
	}
	var thick []int64
	for i := range top {
		if bot[i] >= 0 {
			thick = append(thick, int64(bot[i]-top[i]+1))
		}
	}
	if float64(raster.Median(thick)) > dewarpMaxThick*em {
		return dewarpPiece{}, false
	}
	pc := dewarpPiece{x0: c.X0, x1: c.X1}
	var ts, bs []int64
	for b0 := 0; b0+bw/2 < cw; b0 += bw {
		ts, bs = ts[:0], bs[:0]
		for i := b0; i < min(cw, b0+bw); i++ {
			if bot[i] >= 0 && float64(bot[i]-top[i]+1) >= dewarpMinColThick*em {
				ts = append(ts, int64(top[i]))
				bs = append(bs, int64(bot[i]))
			}
		}
		if len(ts)*dewarpMinColCover < bw {
			continue
		}
		pc.xs = append(pc.xs, float64(c.X0+b0)+float64(min(bw, cw-b0))/2)
		pc.ys = append(pc.ys, float64(raster.Median(ts)+raster.Median(bs)+1)/2)
	}
	return pc, len(pc.xs) >= 2
}

// dewarpSmooth 平滑一行各段的中心：每段用前后各 dewarpSmoothSpan 段的直线拟合（最小二乘）在这一段上的值；拟合的残差超过
// dewarpSmoothDrop 个 em 的段（标点、一横这种偏上偏下的）去掉最离谱的一个再拟合，最多去 dewarpSmoothMaxDrop 个。用直线而不是
// 中位数：行末弯得急的地方不会被拉平。xs 是各段的横坐标。
func dewarpSmooth(xs, v []float64, em float64) []float64 {
	n := len(v)
	out := make([]float64, n)
	var idx []int
	for i := range v {
		idx = idx[:0]
		for j := max(0, i-dewarpSmoothSpan); j < min(n, i+dewarpSmoothSpan+1); j++ {
			idx = append(idx, j)
		}
		for drop := 0; ; drop++ {
			a, b := dewarpLineFit(xs, v, idx, xs[i])
			worst, wd := -1, dewarpSmoothDrop*em
			for k, j := range idx {
				if d := math.Abs(v[j] - (a + b*(xs[j]-xs[i]))); d > wd {
					worst, wd = k, d
				}
			}
			if worst < 0 || drop == dewarpSmoothMaxDrop || len(idx) <= 3 {
				out[i] = a
				break
			}
			idx = append(idx[:worst], idx[worst+1:]...)
		}
	}
	return out
}

// dewarpLineFit 是 (xs[j], v[j])（j ∈ idx）的最小二乘直线 v = a + b·(x − x0)。
func dewarpLineFit(xs, v []float64, idx []int, x0 float64) (a, b float64) {
	var sx, sy, sxx, sxy float64
	k := float64(len(idx))
	for _, j := range idx {
		x := xs[j] - x0
		sx += x
		sy += v[j]
		sxx += x * x
		sxy += x * v[j]
	}
	if den := k*sxx - sx*sx; den > 0 {
		b = (k*sxy - sx*sy) / den
	}
	return (sy - b*sx) / k, b
}

// dewarpWeights 同 dewarpCubic（浮点，检测时拟合用）：网格坐标 s（0 ≤ s ≤ nodes − 1）处各网格点的权重（两端外面的点按
// 直线延长折算到里面，同 dewarpTaps）。返回第一个点的下标（可能是 −1，权重为 0）和 4 个权重。
func dewarpWeights(s float64, nodes int) (base int, w [4]float64) {
	k := min(int(s), nodes-2)
	t := s - float64(k)
	t2, t3 := t*t, t*t*t
	w = [4]float64{(-t3 + 2*t2 - t) / 2, (3*t3 - 5*t2 + 2) / 2, (-3*t3 + 4*t2 + t) / 2, (t3 - t2) / 2}
	if k-1 < 0 {
		w[1] += 2 * w[0]
		w[2] -= w[0]
		w[0] = 0
	}
	if k+2 > nodes-1 {
		w[2] += 2 * w[3]
		w[1] -= w[3]
		w[3] = 0
	}
	return k - 1, w
}

// dewarpObs 是一个观测：某一行的一段，网格上用到的 16 个点和权重，位移 d（图高的万分之一）。
type dewarpObs struct {
	idx [16]int
	wt  [16]float64
	d   float64
	x   float64 // 测的那张图上的横坐标、目标高度（像素）
	y   float64
	out bool // 离群（拟合时不用）
}

// dewarpStats 是拟合的结果（判断能不能用，见文件开头的 5）。
type dewarpStats struct {
	obs, used int     // 观测数、去掉离群后用的
	pitch     float64 // 相邻行的间距（中位数，em 的倍数）
	res       float64 // 残差的均方根（图高的万分之一）
	bend      float64 // 网格去掉平面（倾斜、整体的上下挪和缩放）之后的最大偏离（同上，在有字的地方取）
	bendEm    float64 // 同 bend，按字高 em 算
	pairs     int     // 有邻行的行数
	nbErr     float64 // 用邻行预测的误差的均方根（图高的万分之一）
	nbSig     float64 // 位移的均方根
}

// reject 是拟合的结果不能用的原因（能用时为空）。lines 是行数。
func (st *dewarpStats) reject(lines int) string {
	switch {
	case st.pitch < dewarpMinPitch || st.pitch > dewarpMaxPitch:
		return dewarpBadPitch
	case st.used*100 < st.obs*(100-dewarpMaxOutliers):
		return dewarpOutliers
	case st.pairs*100 < lines*dewarpMinPaired:
		return dewarpUnpaired
	case st.bend < dewarpMinBend || st.bendEm < dewarpMinBendEm:
		return dewarpStraight
	case st.res > dewarpMaxResidual*st.bend:
		return dewarpPoorFit
	case st.nbErr > dewarpMaxNeighbor*st.nbSig:
		return dewarpUneven
	}
	return ""
}

// dewarpNeighbors：相邻行的弯法一致吗。每行用上下最近的邻行（横向重叠够、间距不超过 dewarpNeighborGap 个行距 pitchPx）的
// 位移预测（两边都有时按高度线性插值），返回有邻行的行数、预测误差和位移的均方根（图高的万分之一）。lines 按 t 排好。
func dewarpNeighbors(lines []dewarpLine, pitchPx float64, h int) (int, float64, float64) {
	at := func(l dewarpLine, x float64) (float64, bool) {
		if x < l.xs[0] || x > l.xs[len(l.xs)-1] {
			return 0, false
		}
		k, _ := slices.BinarySearch(l.xs, x)
		if k == 0 {
			return l.ys[0] - l.t, true
		}
		f := (x - l.xs[k-1]) / (l.xs[k] - l.xs[k-1])
		return l.ys[k-1] + f*(l.ys[k]-l.ys[k-1]) - l.t, true
	}
	overlap := func(a, b dewarpLine) bool {
		lo, hi := max(a.xs[0], b.xs[0]), min(a.xs[len(a.xs)-1], b.xs[len(b.xs)-1])
		return hi-lo >= dewarpNeighborOver*min(a.xs[len(a.xs)-1]-a.xs[0], b.xs[len(b.xs)-1]-b.xs[0])
	}
	pairs := 0
	var e2, s2 float64
	n := 0
	for i, l := range lines {
		prev, next := -1, -1
		for j := i - 1; j >= 0 && l.t-lines[j].t <= dewarpNeighborGap*pitchPx; j-- {
			if overlap(lines[j], l) {
				prev = j
				break
			}
		}
		for j := i + 1; j < len(lines) && lines[j].t-l.t <= dewarpNeighborGap*pitchPx; j++ {
			if overlap(lines[j], l) {
				next = j
				break
			}
		}
		if prev < 0 && next < 0 {
			continue
		}
		pairs++
		for k, x := range l.xs {
			d := l.ys[k] - l.t
			var pp, pn float64
			okp, okn := false, false
			if prev >= 0 {
				pp, okp = at(lines[prev], x)
			}
			if next >= 0 {
				pn, okn = at(lines[next], x)
			}
			var pred float64
			switch {
			case okp && okn:
				f := (l.t - lines[prev].t) / (lines[next].t - lines[prev].t)
				pred = pp + f*(pn-pp)
			case okp:
				pred = pp
			case okn:
				pred = pn
			default:
				continue
			}
			e2 += (d - pred) * (d - pred)
			s2 += d * d
			n++
		}
	}
	if n == 0 {
		return pairs, 0, 0
	}
	u := 10000 / float64(h)
	return pairs, math.Sqrt(e2/float64(n)) * u, math.Sqrt(s2/float64(n)) * u
}

// dewarpGrid 由各行的位移拟合网格并判断能不能用（见文件开头的 4、5），第二个返回值是测不出的原因。w×h 是测的那张图的尺寸。
func dewarpGrid(lines []dewarpLine, em float64, w, h int) (*Dewarp, string) {
	g, st, why := dewarpFit(lines, em, w, h)
	if why == "" {
		why = st.reject(len(lines))
	}
	if why != "" {
		return nil, why
	}
	d := &Dewarp{Cols: dewarpCols, Rows: dewarpRows, DY: make([]int, len(g))}
	for i, v := range g {
		d.DY[i] = max(-maxDewarpDY, min(maxDewarpDY, int(math.Round(v))))
	}
	if d.zero() {
		return nil, dewarpStraight
	}
	return d, ""
}

// dewarpFit 是拟合本身：网格的值（浮点）和统计；行距量不出、解不出时第三个返回值是原因。
func dewarpFit(lines []dewarpLine, em float64, w, h int) ([]float64, dewarpStats, string) {
	f := &dewarpFitter{em: em, w: w, h: h}
	lines, tilt := dewarpDetilt(lines, w)
	if !f.pitch(lines) {
		return nil, f.st, dewarpBadPitch
	}
	data := f.observations(lines)
	f.st.obs = len(data)
	g, ok := f.robust(data, f.span(lines))
	if !ok {
		return nil, f.st, dewarpNoSolve
	}
	pl, planeOK := f.bend(g, data)
	f.retilt(g, tilt, pl, planeOK)
	return g, f.st, ""
}

// dewarpFitter 是 [dewarpFit] 一次拟合的输入（em、图的宽高；网格是 dewarpCols × dewarpRows）和统计。
type dewarpFitter struct {
	em   float64
	w, h int
	st   dewarpStats
}

// pitch 量行距：按高度排，相邻两行（横向有重叠的）的间距的中位数，再看相邻行（[dewarpNeighbors]）。竖排的字排得整齐时也连成
// "行"，但行距只有字距。量不出时返回 false。
func (f *dewarpFitter) pitch(lines []dewarpLine) bool {
	em := f.em
	byT := slices.Clone(lines)
	slices.SortFunc(byT, func(a, b dewarpLine) int { return cmp.Compare(a.t, b.t) })
	var pitches []float64
	for i := 1; i < len(byT); i++ {
		for j := i - 1; j >= 0 && j >= i-dewarpPitchLook; j-- {
			a, b := byT[j], byT[i]
			if min(a.xs[len(a.xs)-1], b.xs[len(b.xs)-1])-max(a.xs[0], b.xs[0]) > dewarpPitchOverlap*em {
				pitches = append(pitches, (b.t-a.t)/em)
				break
			}
		}
	}
	if len(pitches) == 0 {
		return false
	}
	f.st.pitch = raster.Median(pitches)
	f.st.pairs, f.st.nbErr, f.st.nbSig = dewarpNeighbors(byT, em*f.st.pitch, f.h)
	return true
}

// observations 是拟合的数据：每一段的行中心相对目标高度的偏离（图高的万分之几），落在网格上 4×4 个点的权重。
func (f *dewarpFitter) observations(lines []dewarpLine) []dewarpObs {
	cols, rows := dewarpCols, dewarpRows
	w, H := f.w, float64(f.h)
	var data []dewarpObs
	for _, l := range lines {
		v := (l.t + 0.5) / H * float64(rows-1)
		by, wy := dewarpWeights(min(max(v, 0), float64(rows-1)), rows)
		for k, x := range l.xs {
			u := (x + 0.5) / float64(w) * float64(cols-1)
			bx, wx := dewarpWeights(min(max(u, 0), float64(cols-1)), cols)
			o := dewarpObs{d: (l.ys[k] - l.t) / H * 10000, x: x, y: l.t}
			for j := 0; j < 4; j++ {
				for i := 0; i < 4; i++ {
					yy, xx := min(max(by+j, 0), rows-1), min(max(bx+i, 0), cols-1)
					o.idx[j*4+i] = yy*cols + xx
					o.wt[j*4+i] = wy[j] * wx[i]
				}
			}
			data = append(data, o)
		}
	}
	return data
}

// span 是有字的范围（网格坐标）：各行最左、最右一段的横坐标，最上、最下一行的目标高度。范围外的网格点拉平（[dewarpSolve]）。
func (f *dewarpFitter) span(lines []dewarpLine) dewarpSpan {
	cols, rows := dewarpCols, dewarpRows
	w, H := f.w, float64(f.h)
	span := dewarpSpan{ulo: math.Inf(1), uhi: math.Inf(-1), vlo: math.Inf(1), vhi: math.Inf(-1)}
	for _, l := range lines {
		span.ulo = min(span.ulo, (l.xs[0]+0.5)/float64(w)*float64(cols-1))
		span.uhi = max(span.uhi, (l.xs[len(l.xs)-1]+0.5)/float64(w)*float64(cols-1))
		span.vlo = min(span.vlo, (l.t+0.5)/H*float64(rows-1))
		span.vhi = max(span.vhi, (l.t+0.5)/H*float64(rows-1))
	}
	return span
}

// dewarpFitted 是网格 g 在一个数据点上的拟合值。
func dewarpFitted(g []float64, o *dewarpObs) float64 {
	f := 0.0
	for p := 0; p < 16; p++ {
		f += o.wt[p] * g[o.idx[p]]
	}
	return f
}

// robust 稳健拟合：拟合 → 去掉残差超过 dewarpOutlierK 倍均方根（至少 dewarpOutlierFloor 个 em）的 → 再拟合，共 dewarpFitPasses 遍。
// 解不出时返回 false。
func (f *dewarpFitter) robust(data []dewarpObs, span dewarpSpan) ([]float64, bool) {
	cols, rows := dewarpCols, dewarpRows
	var g []float64
	floor := dewarpOutlierFloor * f.em / float64(f.h) * 10000
	for pass := 0; pass < dewarpFitPasses; pass++ {
		var ok bool
		if g, ok = dewarpSolve(data, cols, rows, span); !ok {
			return nil, false
		}
		var ss float64
		used := 0
		for i := range data {
			if !data[i].out {
				r := dewarpFitted(g, &data[i]) - data[i].d
				ss += r * r
				used++
			}
		}
		rms := math.Sqrt(ss / float64(max(1, used)))
		if pass == dewarpFitPasses-1 {
			f.st.used, f.st.res = used, rms
			break
		}
		for i := range data {
			data[i].out = math.Abs(dewarpFitted(g, &data[i])-data[i].d) > max(dewarpOutlierK*rms, floor)
		}
	}
	return g, true
}

// bend 量弯曲的幅度：拟合值去掉平面 a + b·x + c·y（倾斜、整体挪动和缩放不算弯）之后的最大偏离（dewarpBendPct% 分位，有字的地方）。
// 返回平面的系数（planeOK 为假时解不出平面，不量）。
func (f *dewarpFitter) bend(g []float64, data []dewarpObs) (pl []float64, planeOK bool) {
	w, H := f.w, float64(f.h)
	var m [3][4]float64
	vals := make([]float64, len(data))
	for i := range data {
		o := &data[i]
		vals[i] = dewarpFitted(g, o)
		row := [3]float64{1, o.x / float64(w), o.y / H}
		for a := 0; a < 3; a++ {
			for b := 0; b < 3; b++ {
				m[a][b] += row[a] * row[b]
			}
			m[a][3] += row[a] * vals[i]
		}
	}
	A := make([]float64, 9)
	bv := make([]float64, 3)
	for a := 0; a < 3; a++ {
		for b := 0; b < 3; b++ {
			A[a*3+b] = m[a][b]
		}
		A[a*3+a] += 1e-9
		bv[a] = m[a][3]
	}
	pl, planeOK = dewarpCholesky(A, bv, 3)
	if planeOK {
		dev := make([]float64, len(data))
		for i := range data {
			o := &data[i]
			dev[i] = math.Abs(vals[i] - (pl[0] + pl[1]*o.x/float64(w) + pl[2]*o.y/H))
		}
		slices.Sort(dev)
		f.st.bend = dev[len(dev)*dewarpBendPct/100]
		f.st.bendEm = f.st.bend * H / 10000 / f.em
	}
	return pl, planeOK
}

// retilt 把不超过 dewarpMaxTilt 的倾斜加回网格 g（矫正后的行是水平的）：网格点 i 在 x = i / (cols − 1) × 宽 − ½ 处（插值能原样
// 还原直线）。更歪的（没纠斜的页）不加：加回去是竖直方向的错切，竖笔画跟着斜了、字成了斜体——只拉弯，不拉斜；倾斜估得不准
// 剩下的一点也会被拟合进网格，同样去掉（拟合值的平面 pl 里随 x 变的部分）。
func (f *dewarpFitter) retilt(g []float64, tilt float64, pl []float64, planeOK bool) {
	cols := dewarpCols
	w, H := f.w, float64(f.h)
	for i := range g {
		x := float64(i%cols)/float64(cols-1)*float64(w) - 0.5
		switch {
		case math.Abs(math.Atan(tilt))*180/math.Pi <= dewarpMaxTilt:
			g[i] += tilt * (x - float64(w)/2) / H * 10000
		case planeOK:
			g[i] -= pl[1] * (x - float64(w)/2) / float64(w)
		}
	}
}

// dewarpDetilt 去掉整页的倾斜：倾斜取各行相隔 dewarpSlopeGap 段的局部斜率最集中的地方（直方图的峰，弯的地方斜率散开、
// 不影响峰），每行的中心减去 斜率 × (x − 图宽/2)，目标高度重取中位数。判断弯不弯、相邻行一不一样都在去掉倾斜之后看（纯粹的
// 倾斜不算弯）；拟合出的网格再把不超过 dewarpMaxTilt 的倾斜加回去（批量里纠斜之后剩下的不到 0.3° 一起拉平）。返回新的一份
// 和斜率。
func dewarpDetilt(lines []dewarpLine, w int) ([]dewarpLine, float64) {
	var slopes []float64
	for _, l := range lines {
		for k := dewarpSlopeGap; k < len(l.xs); k++ {
			slopes = append(slopes, (l.ys[k]-l.ys[k-dewarpSlopeGap])/(l.xs[k]-l.xs[k-dewarpSlopeGap]))
		}
	}
	if len(slopes) == 0 {
		return lines, 0
	}
	s, xc := dewarpSlopeMode(slopes), float64(w)/2
	out := make([]dewarpLine, len(lines))
	for i, l := range lines {
		ys := make([]float64, len(l.ys))
		for k := range ys {
			ys[k] = l.ys[k] - s*(l.xs[k]-xc)
		}
		out[i] = dewarpLine{xs: l.xs, ys: ys, t: raster.Median(ys)}
	}
	return out, s
}

// dewarpSlopeMode 是斜率最集中的地方：按 dewarpSlopeStep 一格、两边各 dewarpSlopeBins 格的直方图，±dewarpSlopeSmooth 格
// 三角形平滑后的峰，再取峰两边 dewarpSlopeWin 以内的平均。
func dewarpSlopeMode(v []float64) float64 {
	const n = 2*dewarpSlopeBins + 1
	var hist [n]float64
	for _, x := range v {
		if i := int(math.Round(x/dewarpSlopeStep)) + n/2; i >= 0 && i < n {
			hist[i]++
		}
	}
	best, bv := n/2, -1.0
	for i := range hist {
		sm := 0.0
		for k := -dewarpSlopeSmooth; k <= dewarpSlopeSmooth; k++ {
			if j := i + k; j >= 0 && j < n {
				sm += hist[j] * float64(dewarpSlopeSmooth+1-max(k, -k))
			}
		}
		if sm > bv {
			best, bv = i, sm
		}
	}
	peak := float64(best-n/2) * dewarpSlopeStep
	sum, cnt := 0.0, 0
	for _, x := range v {
		if math.Abs(x-peak) <= dewarpSlopeWin {
			sum += x
			cnt++
		}
	}
	if cnt == 0 {
		return peak
	}
	return sum / float64(cnt)
}

// dewarpSpan 是有字的范围（网格坐标：横着 [ulo, uhi]、竖着 [vlo, vhi]）。
type dewarpSpan struct{ ulo, uhi, vlo, vhi float64 }

// outX、outY：网格点 a、a+1 之间整段在有字的范围外面（横着、竖着）。
func (s dewarpSpan) outX(a int) bool { return float64(a+1) <= s.ulo || float64(a) >= s.uhi }
func (s dewarpSpan) outY(a int) bool { return float64(a+1) <= s.vlo || float64(a) >= s.vhi }

// dewarpSolve 是网格的最小二乘：观测（不算离群的）加上平滑的惩罚（见文件开头的 4）；span 外的相邻网格点之间按 dewarpHoldOut
// 拉平（页边、行的两头外面不外推）。
func dewarpSolve(data []dewarpObs, cols, rows int, span dewarpSpan) ([]float64, bool) {
	n := cols * rows
	A := make([]float64, n*n)
	b := make([]float64, n)
	used := 0
	for k := range data {
		o := &data[k]
		if o.out {
			continue
		}
		used++
		for p := 0; p < 16; p++ {
			if o.wt[p] == 0 {
				continue
			}
			b[o.idx[p]] += o.wt[p] * o.d
			for q := 0; q < 16; q++ {
				A[o.idx[p]*n+o.idx[q]] += o.wt[p] * o.wt[q]
			}
		}
	}
	// 惩罚按每个网格点平均的观测数缩放（观测多时数据说了算）。
	scale := float64(used) / float64(n)
	add := func(lam float64, idx []int, coef []float64) {
		for p, ip := range idx {
			for q, iq := range idx {
				A[ip*n+iq] += lam * scale * coef[p] * coef[q]
			}
		}
	}
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			i := y*cols + x
			if x+2 < cols {
				add(dewarpSmoothX, []int{i, i + 1, i + 2}, []float64{1, -2, 1})
			}
			if y+2 < rows {
				add(dewarpSmoothY, []int{i, i + cols, i + 2*cols}, []float64{1, -2, 1})
			}
			if x+1 < cols {
				lam := dewarpHold
				if span.outX(x) {
					lam = dewarpHoldOut
				}
				add(lam, []int{i, i + 1}, []float64{1, -1})
			}
			if y+1 < rows {
				lam := dewarpHold
				if span.outY(y) {
					lam = dewarpHoldOut
				}
				add(lam, []int{i, i + cols}, []float64{1, -1})
			}
		}
	}
	return dewarpCholesky(A, b, n)
}

// dewarpCholesky 用 Cholesky 分解解对称正定的 A·x = b（A 是 n×n，按行存，会被改掉）。
func dewarpCholesky(A, b []float64, n int) ([]float64, bool) {
	for j := 0; j < n; j++ {
		s := A[j*n+j]
		for k := 0; k < j; k++ {
			s -= A[j*n+k] * A[j*n+k]
		}
		if s <= 1e-12 {
			return nil, false
		}
		d := math.Sqrt(s)
		A[j*n+j] = d
		for i := j + 1; i < n; i++ {
			s := A[i*n+j]
			for k := 0; k < j; k++ {
				s -= A[i*n+k] * A[j*n+k]
			}
			A[i*n+j] = s / d
		}
	}
	x := slices.Clone(b)
	for i := 0; i < n; i++ {
		s := x[i]
		for k := 0; k < i; k++ {
			s -= A[i*n+k] * x[k]
		}
		x[i] = s / A[i*n+i]
	}
	for i := n - 1; i >= 0; i-- {
		s := x[i]
		for k := i + 1; k < n; k++ {
			s -= A[k*n+i] * x[k]
		}
		x[i] = s / A[i*n+i]
	}
	return x, true
}
