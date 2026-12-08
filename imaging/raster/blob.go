package raster

// Blob 是一个 8 连通块：外接框 [X0, X1]×[Y0, Y1]（含）、像素数 N；Pix 是各像素的下标（y·w + x，按走到的顺序；只在
// [Blobs] 要的时候给）。
type Blob struct {
	X0, Y0, X1, Y1 int
	N              int
	Pix            []int32
}

// Blobs 给 mask（w×h）里的 8 连通块算外接框和像素数（按第一个像素的扫描顺序）。withPix 时带上各像素的下标（按走到的顺序）。
func Blobs(mask []bool, w, h int, withPix bool) []Blob {
	var out []Blob
	var pix []int32
	var visit func(i int)
	if withPix {
		visit = func(i int) { pix = append(pix, int32(i)) }
	}
	EachBlob(mask, w, h, visit, func(b Blob) bool {
		b.Pix, pix = pix, nil
		out = append(out, b)
		return true
	})
	return out
}

// EachBlob 逐个走 mask（w×h）里的 8 连通块（按第一个像素的扫描顺序，块里深度优先，邻居按先上后下、先左后右）：走到每个
// 像素时调 visit（可为 nil，参数是下标 y·w + x），一块走完时调 done（外接框、像素数，不带 Pix）；done 返回 false 时不再往下走。
func EachBlob(mask []bool, w, h int, visit func(i int), done func(b Blob) bool) {
	seen := make([]bool, len(mask))
	var stack []int32
	for start, d := range mask {
		if !d || seen[start] {
			continue
		}
		b := Blob{X0: start % w, Y0: start / w, X1: start % w, Y1: start / w}
		stack = append(stack[:0], int32(start))
		seen[start] = true
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			b.N++
			x, y := i%w, i/w
			if visit != nil {
				visit(i)
			}
			b.X0, b.X1 = min(b.X0, x), max(b.X1, x)
			b.Y0, b.Y1 = min(b.Y0, y), max(b.Y1, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					if j := ny*w + nx; mask[j] && !seen[j] {
						seen[j] = true
						stack = append(stack, int32(j))
					}
				}
			}
		}
		if !done(b) {
			return
		}
	}
}
