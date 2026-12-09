package imageedit

// 印章增强（requirements 5.14）：背景白化之后、亮度对比度之前，把印章（红为主，蓝、紫也算）的颜色加深。只动"比周围的
// 纸更偏红（或蓝、紫）"的像素，提高饱和度、压暗；黑字、深灰（没有颜色倾向）和章压在字上的地方（深而色度低）不动；只改已经有
// 颜色的像素、不往外扩，不补画章的线条。没有固定的颜色门槛，都是相对这一页的纸：
//
//  1. 纸色：同背景白化（在这一步的输入上重新估；照片里浅色的部分不当纸，[estimatePaper]）。每个像素各通道除以纸色（归一：
//     纸面是 255），发黄的纸不会被当成偏红；
//  2. 色度 C = 归一后三个通道的最大减最小，和原像素三个通道的最大减最小，取小的（[sealChroma]：发黄的纸上不透明的灰
//     （墨粉、铅笔）按纸色归一后会偏蓝，原像素上却是灰的；印章是半透明的、叠在纸上，两种算法都有颜色）。起点 lo 跟着这一页的
//     杂色走：归一后亮度 ≥ sealBrightLuma 的像素（纸面，淡章也在里面，但只占一小部分）色度的 80% 分位（纸面的杂色、JPEG 的
//     色斑）× 2 + 4，限制在 sealLoMin～sealLoMax；lo + sealRamp 以上算满。淡章（发粉，色度二三十）也分得出，纸上的杂色不算；
//  3. 色相：红、品红、紫、蓝（210°～360°～8°）算满，190°～210°、8°～16° 逐渐减到 0；橙、黄、绿、青（黄斑、锈斑、肤色、草地）
//     不算；
//  4. 深浅：归一后最大的通道 ≤ sealDarkLo 的（黑字、深灰、章压在字上的地方）不算，到 sealDarkHi 逐渐算满。
//
// 三项相乘是这个像素"是印章"的程度 w（0～256）。增强：把吸的墨（255 − 归一后的值）三个通道按同一个倍数加重（色相不变，
// 饱和度高了、也暗了一点）；倍数按最深的通道吸了多少墨 a 定：a → 255·(1 − (1 − a/255)^k)（k 轻 2、中 3、重 4），淡章放大约
// k 倍，本来就深的章主要是更饱和、不会压成黑红。按 w 和原来的混合；改的量按纸色换算回去加到原像素上，w = 0 的像素一个字节
// 都不变。
//
// 红头文件的红色标题、蓝色的签字、照片里红蓝紫的部分也按同样的方法加深（按颜色分的必然结果，界面写"会改变原貌"）。只对 RGB
// 图做（灰度、1 位黑白的原图不做；开了二值化的图一开始就转灰度，也不做）。全是整数（查表、定点数），按行并行，同样的输入
// 结果逐字节一样。参数是在合成的公文扫描件上调的，拿到真实扫描件后重调。

import (
	"sync"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	sealBrightLuma = 200 // 归一后亮度不低于它的像素算纸面（估杂色用）
	sealLoMin      = 8   // 色度起点的下限、上限
	sealLoMax      = 24
	sealRamp       = 24  // 色度从起点到算满的宽度
	sealDarkLo     = 90  // 归一后最大的通道不超过它的不算（深的），到 sealDarkHi 算满
	sealDarkHi     = 140 //
	// 同时开了背景白化时，色度（[sealChroma]）超过 sealKeepLo、色相像印章的像素不拉白，再多 sealKeepRamp 算满（[whitenRaster]）。
	sealKeepLo   = 6
	sealKeepRamp = 16
)

// sealPower 是各档的 k（见 [sealGain]）。
var sealPower = map[string]int{"small": 2, "medium": 3, "large": 4}

// sealGain 是各档按"最深的通道吸了多少墨" a（255 − 归一后最小的通道，0～255）查的放大倍数（×256）：
// a' = 255·(1 − (1 − a/255)^k)，倍数 = a'/a。淡的放大得多（约 k 倍），本来就深的放大得少（a 接近 255 时接近 1）。
var sealGain = func() map[string]*[256]int32 {
	out := map[string]*[256]int32{}
	for name, k := range sealPower {
		var g [256]int32
		den := int64(1)
		for range k - 1 {
			den *= 255
		}
		for a := 1; a < 256; a++ {
			v := int64(255 - a)
			num := int64(1)
			for range k {
				num *= v
			}
			light := (num + den/2) / den // 255·(v/255)^k，四舍五入
			g[a] = int32(((255-light)*256 + int64(a)/2) / int64(a))
		}
		g[0] = 256
		out[name] = &g
	}
	return out
}()

// sealHue 是色相（0～1536，一圈 1536，红是 0）的权重 0～256：210°～360°～8° 算满，190°～210°、8°～16° 线性过渡。
var sealHue = hueWeights(811, 896, 34, 68) // 190°、210°、8°、16°

// hueWeights 是色相（[hue6]，一圈 1536）的权重表 0～256：from1～360°～red1 算满，from0～from1、red1～red0 线性过渡。
func hueWeights(from0, from1, red1, red0 int) *[1537]int32 {
	var w [1537]int32
	for h := range w {
		switch {
		case h >= from1 || h <= red1:
			w[h] = 256
		case h > from0 && h < from1:
			w[h] = int32((h - from0) * 256 / (from1 - from0))
		case h > red1 && h < red0:
			w[h] = int32((red0 - h) * 256 / (red0 - red1))
		}
	}
	return &w
}

// hue6 是归一后的颜色的色相（0～1536，红 0、绿 512、蓝 1024）；mx 是三个通道里最大的，c 是最大减最小（> 0）。
func hue6(r, g, b, mx, c int) int {
	switch mx {
	case r:
		h := (g - b) * 256 / c
		if h < 0 {
			h += 1536
		}
		return h
	case g:
		return 512 + (b-r)*256/c
	}
	return 1024 + (r-g)*256/c
}

// sealChroma 是印章增强用的色度：归一后的 n0、n1、n2 和原像素 p 各自三个通道的最大减最小，取小的。
func sealChroma(p []byte, n0, n1, n2 int) int {
	return min(max(n0, n1, n2)-min(n0, n1, n2), int(max(p[0], p[1], p[2]))-int(min(p[0], p[1], p[2])))
}

// sealEnhance 就地增强印章（算法见文件开头）。r 是 RGB 图，mm 是每毫米的像素数。zones 是章框（seals.go）：不为 nil 时
// 只改框里的像素（纸色、色度起点仍在整张上估，框里的结果和按颜色时一样），框是空的什么都不改；nil 时整张按颜色。
func sealEnhance(r *raster.Raster, level string, mm float64, zones *sealZones) {
	if r.Ch != 3 || zones.empty() {
		return
	}
	base := estimatePaper(r, mm, true, nil).rows(r.W, r.H)
	lo := sealChromaFloor(r, base)
	gain := sealGain[level]
	whole := [][2]int{{0, r.W}}
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		br := base.clone()
		for y := y0; y < y1; y++ {
			spans := whole
			if zones != nil {
				if spans = zones.row(y); len(spans) == 0 {
					continue
				}
			}
			b := br.at(y)
			row := r.Pix[y*r.W*3 : (y+1)*r.W*3]
			for _, sp := range spans {
				sealRow(row, b, sp[0], sp[1], lo, gain)
			}
		}
	})
}

// sealRow 增强一行（纸色 b）里 [x0, x1) 的像素（[sealEnhance]）。
func sealRow(row []byte, b []int32, x0, x1, lo int, gain *[256]int32) {
	for x := x0; x < x1; x++ {
		p := row[x*3 : x*3+3]
		n0, n1, n2 := int(norm(p[0], b[x*4])), int(norm(p[1], b[x*4+1])), int(norm(p[2], b[x*4+2]))
		mx := max(n0, n1, n2)
		c := sealChroma(p, n0, n1, n2)
		if c <= lo || mx <= sealDarkLo {
			continue
		}
		w := sealHue[hue6(n0, n1, n2, mx, mx-min(n0, n1, n2))]
		w = w * int32(min(256, (c-lo)*256/sealRamp)) >> 8
		w = w * int32(min(256, (mx-sealDarkLo)*256/(sealDarkHi-sealDarkLo))) >> 8
		if w == 0 {
			continue
		}
		g := int64(gain[255-min(n0, n1, n2)]) // ×256
		for k, v := range [3]int{n0, n1, n2} {
			ink := int64(255 - v)
			d := (ink - min(255, ink*g>>8)) * int64(w) * int64(b[x*4+k]) // 归一后改的量（变暗为负）× 256 × 纸色（×16）
			p[k] = byte(min(255, max(0, int64(p[k])+roundDiv(d, 256*255*16))))
		}
	}
}

// sealChromaFloor 是色度的起点 lo（见文件开头第 2 条）：纸面像素色度的 80% 分位 × 2 + 4，限制在 sealLoMin～sealLoMax。
func sealChromaFloor(r *raster.Raster, base *bgRows) int {
	var hist [256]int64
	var mu sync.Mutex
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		var h [256]int64
		br := base.clone()
		for y := y0; y < y1; y++ {
			b := br.at(y)
			row := r.Pix[y*r.W*3 : (y+1)*r.W*3]
			for x := 0; x < r.W; x++ {
				n0, n1, n2 := norm(row[x*3], b[x*4]), norm(row[x*3+1], b[x*4+1]), norm(row[x*3+2], b[x*4+2])
				if int(raster.Luma(n0, n1, n2)) >= sealBrightLuma {
					h[sealChroma(row[x*3:x*3+3], int(n0), int(n1), int(n2))]++
				}
			}
		}
		mu.Lock()
		for i, v := range h {
			hist[i] += v
		}
		mu.Unlock()
	})
	var total int64
	for _, v := range hist {
		total += v
	}
	q, acc := 0, int64(0)
	for i, v := range hist {
		acc += v
		if acc*5 >= total*4 {
			q = i
			break
		}
	}
	return min(sealLoMax, max(sealLoMin, 2*q+4))
}
