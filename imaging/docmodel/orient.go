package docmodel

// 文档方向模型（PP-LCNet_x1_0_doc_ori）：整页分成 0、90、180、270 四类。
//
// 预处理照模型自带的 models/doc_ori.yml：短边缩到 256 → 中间裁 224×224 → 每个像素 ÷255、减均值、除标准差（ImageNet 的，
// 按 RGB）→ CHW，输入 [1, 3, 224, 224]。缩小用按面积取平均（官方用 OpenCV 的双线性；在样本上比过，四个方向的结果
// 一样、概率差不到 0.01）。中间裁会丢掉长边两头的内容（A4 竖页上下各约 15%），照官方的做（没把握时另看几块，见 Orient）。
// 通道按 RGB 还是 BGR，在样本上结果一样（扫描件基本是灰的），用 RGB。灰度图三个通道一样。
//
// 输出是四类的概率（模型里带了 softmax）。类 k 的意思是"图现在被顺时针转了 k×90°"（拿一张正的扫描件按四个方向各转
// 一次核对过），所以要顺时针再转 (4−k)×90° 才正。

import (
	"fmt"
	"math"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	orientShort = 256
	orientCrop  = 224
	// orientMinSide：短边不到这么多像素的图不测（太小，看不出字）。
	orientMinSide = 64
)

var (
	orientMean = [3]float32{0.485, 0.456, 0.406}
	orientStd  = [3]float32{0.229, 0.224, 0.225}
)

// Orient 测 img 应该顺时针转多少度才正，conf 是把握（[imageedit.Models]）。模型不可用、图太小、出错时 ok 为 false。
//
// 先看中间一块（[orientInput]，照官方的预处理）：四个方向一起看（[Models.orientVote]），把握 ≥ orientSure 就是它。不够时（图纸、
// 表格、字少的页：中间一块多是线条、空白）再多看几块（[Models.orientTiles]）：短边缩到 384、512 两档，各铺满 224×224 的块，
// 跳过空白的，每块同样四个方向一起看；有把握（≥ orientTileSure）的块里，说得最多的方向至少 orientTileVotes 块、且至少是说别的
// 方向的块数的 orientTileRatio 倍，才是它（把握是这几块的平均）；否则仍是中间那块的结果（没把握）。
//
// 真实扫描件（205 页各按四个方向转，820 次；M21-5a、M26-3）：只看中间一块时错的最高 0.65、测不出 85 次（A3 图纸 37、报告 33、
// 大蓝图 12、其他 3）；多看几块后测不出 16 次（A3 图纸全测对，剩空白页、3 张大蓝图），没有转错。单独一块会很有把握地错（图纸上
// 竖着标的字、角上转了 90° 的图签：一块最高 0.92），所以只看多数、要几块一致；有把握说错的块每页最多 2 块，说对的 3～10 块。
func (m *Models) Orient(img *raster.Raster) (int, float64, bool) {
	if m.Warm() != nil || img == nil || min(img.W, img.H) < orientMinSide || (img.Ch != 1 && img.Ch != 3) {
		return 0, 0, false
	}
	w, h := orientScaled(img, orientShort)
	deg, conf, err := m.orientVote(orientInput(img, w, h, (w-orientCrop)/2, (h-orientCrop)/2))
	if err != nil {
		m.log.Warn("方向模型出错", "err", err)
		return 0, 0, false
	}
	if conf >= orientSure {
		return deg, conf, true
	}
	if tdeg, tconf, ok := m.orientTiles(img); ok {
		return tdeg, tconf, true
	}
	return deg, conf, true
}

const (
	// orientSure：中间一块的把握到这么多就不再多看（同 imageedit 的 orientModelMin：调用方用模型结果的门槛）。
	orientSure = 0.7
	// orientTileMinStd：块的灰度（0～1）标准差不到这么多算空白，不跑（几乎空白的块会很有把握地说错）。
	orientTileMinStd = 0.05
	// orientTileSure、orientTileVotes、orientTileRatio：多看几块时，把握 ≥ orientTileSure 的块才算一票；说得最多的方向至少
	// orientTileVotes 票、至少是别的方向票数合计的 orientTileRatio 倍。真实扫描件上这几个数各放松一档（0.75、2 票、2 倍、
	// 标准差 0.04）都还没有转错的。
	orientTileSure  = 0.8
	orientTileVotes = 3
	orientTileRatio = 3
)

// orientTileShorts 是多看几块时缩到的短边（两档）。
var orientTileShorts = [...]int{384, 512}

// orientTiles 是多看几块（见 [Models.Orient]）：ok 为 false 是没有够格的结论（或者模型出错）。
func (m *Models) orientTiles(img *raster.Raster) (int, float64, bool) {
	type tile struct{ w, h, x, y int }
	var tiles []tile
	for _, short := range orientTileShorts {
		w, h := orientScaled(img, short)
		for _, y := range orientGrid(h) {
			for _, x := range orientGrid(w) {
				tiles = append(tiles, tile{w, h, x, y})
			}
		}
	}
	// 每块在协程里现算输入（同时只有几块的输入在内存里）；空白的块 degs 记 −1。
	degs := make([]int, len(tiles))
	confs := make([]float64, len(tiles))
	errs := make([]error, len(tiles))
	parallel.For(len(tiles), 1, func(i0, i1 int) {
		for i := i0; i < i1; i++ {
			t := tiles[i]
			in := orientInput(img, t.w, t.h, t.x, t.y)
			if inputStd(in) < orientTileMinStd {
				degs[i] = -1
				continue
			}
			degs[i], confs[i], errs[i] = m.orientVote(in)
		}
	})
	var votes [4]int
	var sum [4]float64
	for i, err := range errs {
		if err != nil {
			m.log.Warn("方向模型出错", "err", err)
			return 0, 0, false
		}
		if degs[i] >= 0 && confs[i] >= orientTileSure {
			votes[degs[i]/90]++
			sum[degs[i]/90] += confs[i]
		}
	}
	best := 0
	for a := 1; a < 4; a++ {
		if votes[a] > votes[best] {
			best = a
		}
	}
	others := votes[0] + votes[1] + votes[2] + votes[3] - votes[best]
	if votes[best] < orientTileVotes || votes[best] < orientTileRatio*others {
		return 0, 0, false
	}
	return best * 90, sum[best] / float64(votes[best]), true
}

// orientVote 是一块输入四个方向一起看：按不转、顺时针转 90°、180°、270° 各跑一次模型，每次的答案（概率最高的类）按转过的角度
// 换回原图的，同一个答案的概率加起来除以 4 就是把握；票最多的答案胜（票一样多时概率和大的）。四个方向都说是它、都很有把握时
// 把握接近模型的最高把握（约 0.92），方向之间说法不一的低（只有一个方向这么说的不到 0.25）。
func (m *Models) orientVote(in []float32) (int, float64, error) {
	var votes [4]int
	var sum [4]float64
	for k := range 4 { // 输入顺时针转了 k×90°
		probs, _, err := m.orient.Run(in, []int64{1, 3, orientCrop, orientCrop})
		if err != nil {
			return 0, 0, err
		}
		if len(probs) != 4 {
			return 0, 0, fmt.Errorf("方向模型的输出不对：%d 个数", len(probs))
		}
		top := 0
		for i, p := range probs {
			if p > probs[top] {
				top = i
			}
		}
		// 这一份要顺时针再转 (4 − top)×90° 才正；它是原图顺时针转了 k×90° 的，原图要转 (4 − top + k)×90°。
		a := (4 - top + k) % 4
		votes[a]++
		sum[a] += float64(probs[top])
		if k < 3 {
			in = rotateCHW(in)
		}
	}
	best := 0
	for a := 1; a < 4; a++ {
		if votes[a] > votes[best] || votes[a] == votes[best] && sum[a] > sum[best] {
			best = a
		}
	}
	return best * 90, sum[best] / 4, nil
}

// rotateCHW 把 orientCrop × orientCrop 的 CHW 输入顺时针转 90°（新的一份）：新图 (x, y) 处是原图 (y, S − 1 − x) 处的。
func rotateCHW(in []float32) []float32 {
	const s = orientCrop
	out := make([]float32, len(in))
	for c := range 3 {
		src, dst := in[c*s*s:(c+1)*s*s], out[c*s*s:(c+1)*s*s]
		for y := range s {
			for x := range s {
				dst[y*s+x] = src[(s-1-x)*s+y]
			}
		}
	}
	return out
}

// orientScaled 是 img 短边缩到 short 后的宽高。
func orientScaled(img *raster.Raster, short int) (int, int) {
	scale := float64(short) / float64(min(img.W, img.H))
	return int(math.Round(float64(img.W) * scale)), int(math.Round(float64(img.H) * scale))
}

// orientGrid 是长 n 的边上铺块的起点：n ≤ 224 时一块；否则 ⌈n / 224⌉ 块，从 0 到 n − 224 均匀分布（两头对称，图转 180° 时块的
// 位置不变）。
func orientGrid(n int) []int {
	if n <= orientCrop {
		return []int{0}
	}
	k := (n + orientCrop - 1) / orientCrop
	out := make([]int, k)
	for i := range k {
		out[i] = (n - orientCrop) * i / (k - 1)
	}
	return out
}

// inputStd 是输入（CHW）第一个通道还原成 0～1 后的标准差（块是不是空白）。
func inputStd(in []float32) float64 {
	plane := in[:orientCrop*orientCrop]
	var s, ss float64
	for _, x := range plane {
		v := float64(x*orientStd[0] + orientMean[0])
		s += v
		ss += v * v
	}
	n := float64(len(plane))
	mean := s / n
	return math.Sqrt(max(0, ss/n-mean*mean))
}

// orientInput 是 img 预处理之后的一块输入（CHW）：img 缩到 w×h 之后 (x0, y0) 起的 224×224 块（只算这一块），每个输出像素是它在
// 原图上覆盖的那块像素的平均（放大时就是最近的那个像素）。官方的预处理（短边缩到 256、中间裁）是 x0、y0 取居中。
func orientInput(img *raster.Raster, w, h, x0, y0 int) []float32 {
	// span 是缩小后的第 i 个像素在原图上覆盖的范围 [a, b)（至少一个像素）。
	span := func(i, src, dst int) (int, int) {
		a := i * src / dst
		return a, max(a+1, (i+1)*src/dst)
	}
	plane := orientCrop * orientCrop
	out := make([]float32, 3*plane)
	for y := 0; y < orientCrop; y++ {
		sy0, sy1 := span(y0+y, img.H, h)
		for x := 0; x < orientCrop; x++ {
			sx0, sx1 := span(x0+x, img.W, w)
			var sum [3]int
			for sy := sy0; sy < sy1; sy++ {
				row := img.Pix[(sy*img.W)*img.Ch:]
				for sx := sx0; sx < sx1; sx++ {
					if img.Ch == 1 {
						v := int(row[sx])
						sum[0] += v
						sum[1] += v
						sum[2] += v
						continue
					}
					p := row[sx*3 : sx*3+3]
					sum[0] += int(p[0])
					sum[1] += int(p[1])
					sum[2] += int(p[2])
				}
			}
			n := float32((sy1 - sy0) * (sx1 - sx0))
			for c := 0; c < 3; c++ {
				v := float32(sum[c]) / n / 255
				out[c*plane+y*orientCrop+x] = (v - orientMean[c]) / orientStd[c]
			}
		}
	}
	return out
}
