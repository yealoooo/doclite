package layout

import (
	"math"

	"doclite/imaging/imageedit"
)

// 预处理（模型自带的 inference.yml）：整张缩到 inputSize×inputSize（不保持比例，interp 2 = OpenCV 的 INTER_CUBIC）→ 每个像素
// ÷255（mean 0、std 1）→ CHW，按 RGB（PaddleX 读图用 RGB）。缩放照 OpenCV 的双三次（a = −0.75，像素中心对齐，边上的像素往外
// 复制，缩小时也只取 4×4 个点、不先平均），先横向、再纵向，最后四舍五入到 0～255 的整数（OpenCV 输出的是 8 位图）。灰度图三个
// 通道一样。

const cubicA = -0.75

// cubicTaps 是长度 src 缩放到 dst 时每个输出位置取的 4 个源下标（已夹在图内）和权重。
func cubicTaps(src, dst int) ([][4]int, [][4]float32) {
	idx := make([][4]int, dst)
	wt := make([][4]float32, dst)
	scale := float64(src) / float64(dst)
	for i := range dst {
		f := (float64(i)+0.5)*scale - 0.5
		s := int(math.Floor(f))
		t := f - float64(s)
		w := [4]float64{
			((cubicA*(t+1)-5*cubicA)*(t+1)+8*cubicA)*(t+1) - 4*cubicA,
			((cubicA+2)*t-(cubicA+3))*t*t + 1,
			((cubicA+2)*(1-t)-(cubicA+3))*(1-t)*(1-t) + 1,
			0,
		}
		w[3] = 1 - w[0] - w[1] - w[2]
		for k := range 4 {
			idx[i][k] = min(max(s-1+k, 0), src-1)
			wt[i][k] = float32(w[k])
		}
	}
	return idx, wt
}

// inputTensor 把 img（1 或 3 通道）缩到 size×size，返回模型的输入（[3, size, size]，0～1）。
func inputTensor(img *imageedit.Raster, size int) []float32 {
	xi, xw := cubicTaps(img.W, size)
	yi, yw := cubicTaps(img.H, size)
	ch := img.Ch
	// 横向：每行 img.W → size，结果 [H][size][ch]。
	tmp := make([]float32, img.H*size*ch)
	for y := range img.H {
		row := img.Pix[y*img.W*ch : (y+1)*img.W*ch]
		out := tmp[y*size*ch : (y+1)*size*ch]
		for x := range size {
			for c := range ch {
				var v float32
				for k := range 4 {
					v += float32(row[xi[x][k]*ch+c]) * xw[x][k]
				}
				out[x*ch+c] = v
			}
		}
	}
	// 纵向：每列 img.H → size，四舍五入、夹到 0～255，÷255，写成 CHW。
	plane := size * size
	in := make([]float32, 3*plane)
	for y := range size {
		for x := range size {
			for c := range ch {
				var v float32
				for k := range 4 {
					v += tmp[(yi[y][k]*size+x)*ch+c] * yw[y][k]
				}
				q := float32(math.Round(float64(min(max(v, 0), 255)))) / 255
				if ch == 1 {
					in[y*size+x], in[plane+y*size+x], in[2*plane+y*size+x] = q, q, q
				} else {
					in[c*plane+y*size+x] = q
				}
			}
		}
	}
	return in
}
