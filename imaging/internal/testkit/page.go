package testkit

import (
	"math/rand"

	"doclite/imaging/raster"
)

// 合成的页：引擎各步的测试画在上面。颜色 col 是每像素的字节（灰度 1 个，RGB 3 个）。

// Plain 是 w×h、整张是 col 的图。
func Plain(w, h int, col ...byte) *raster.Raster {
	r := raster.New(w, h, len(col))
	Rect(r, 0, 0, w, h, col...)
	return r
}

// Rect 把 [x0, x1)×[y0, y1) 涂成 col。
func Rect(r *raster.Raster, x0, y0, x1, y1 int, col ...byte) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			copy(r.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], col)
		}
	}
}

// Disk 画一个直径 d 像素的实心圆点（中心 cx, cy），颜色 col（灰度只用第一个）。
func Disk(r *raster.Raster, cx, cy, d float64, col ...byte) {
	rad := d / 2
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			if (float64(x)+0.5-cx)*(float64(x)+0.5-cx)+(float64(y)+0.5-cy)*(float64(y)+0.5-cy) <= rad*rad {
				copy(r.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], col)
			}
		}
	}
}

// Gradient 是一张 w×h 的图，每个像素的值各不相同（按位置算），用来核对像素搬到了哪里。
func Gradient(w, h, ch int) *raster.Raster {
	r := raster.New(w, h, ch)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			for c := 0; c < ch; c++ {
				r.Pix[(y*w+x)*ch+c] = byte(y*w + x + c*7)
			}
		}
	}
	return r
}

// WithBorder 在 r 四周加 n 像素、亮度 v 的边。
func WithBorder(r *raster.Raster, n int, v byte) *raster.Raster {
	out := raster.New(r.W+2*n, r.H+2*n, r.Ch)
	for i := range out.Pix {
		out.Pix[i] = v
	}
	for y := 0; y < r.H; y++ {
		copy(out.Pix[((y+n)*out.W+n)*r.Ch:], r.Pix[y*r.W*r.Ch:(y+1)*r.W*r.Ch])
	}
	return out
}

// Hanzi 在灰度图 r 上 (x, y) 处画一个 22×22 的"字"：几道细横（2 像素）、粗竖（3 像素），像宋体。
func Hanzi(r *raster.Raster, x, y int, rng *rand.Rand) {
	for k := 0; k < 2+rng.Intn(2); k++ {
		yy := y + 2 + rng.Intn(18)
		Rect(r, x+rng.Intn(5), yy, x+17+rng.Intn(5), yy+2, 20)
	}
	for k := 0; k < 2; k++ {
		xx := x + 3 + rng.Intn(15)
		Rect(r, xx, y+rng.Intn(4), xx+3, y+19+rng.Intn(3), 20)
	}
}

// DocPage 画一页横排的"公文"：一行行字，字距 4、行距 16，每隔几个字是一个标点（字格左下的小块）。
// vertical 时排成竖排：一列列从上往下，标点在字格右上（竖排的写法）。
func DocPage(vertical bool, seed int64) *raster.Raster {
	r := Plain(620, 860, 245)
	rng := rand.New(rand.NewSource(seed))
	for line := 0; line < 18; line++ {
		for cell := 0; cell < 22; cell++ {
			x, y := 40+cell*26, 60+line*40
			if vertical {
				x, y = 560-line*30, 60+cell*26
			}
			if cell > 0 && cell%7 == 3 {
				if vertical {
					Rect(r, x+16, y+1, x+21, y+6, 20)
				} else {
					Rect(r, x+1, y+17, x+6, y+22, 20)
				}
				continue
			}
			Hanzi(r, x, y, rng)
		}
	}
	return r
}

// TextPage 画一页"文字"：w×h 的纸（亮度 245）上一行行小黑块（像字，大小、笔画随机），左上角在 (ox, oy)，画在 canvas 上。
func TextPage(canvas *raster.Raster, ox, oy, w, h int, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	set := func(x, y int, v byte) {
		x, y = ox+x, oy+y
		if x >= 0 && y >= 0 && x < canvas.W && y < canvas.H {
			for c := 0; c < canvas.Ch; c++ {
				canvas.Pix[(y*canvas.W+x)*canvas.Ch+c] = v
			}
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			set(x, y, 245)
		}
	}
	const glyph, pitch, lineH = 18, 22, 44
	margin := w / 8
	for y := h / 10; y+glyph < h*85/100; y += lineH {
		end := w - margin - rng.Intn(w/5)
		for x := margin; x+glyph < end; x += pitch {
			for k := 0; k < 3+rng.Intn(3); k++ { // 几笔横竖
				if rng.Intn(2) == 0 {
					yy, x0, x1 := rng.Intn(glyph), rng.Intn(glyph/2), glyph/2+rng.Intn(glyph/2)
					for xx := x0; xx < x1; xx++ {
						set(x+xx, y+yy, 25)
						set(x+xx, y+yy+1, 25)
					}
				} else {
					xx, y0, y1 := rng.Intn(glyph), rng.Intn(glyph/2), glyph/2+rng.Intn(glyph/2)
					for yy := y0; yy < y1; yy++ {
						set(x+xx, y+yy, 25)
						set(x+xx+1, y+yy, 25)
					}
				}
			}
		}
	}
	// 贴近纸边的页码
	for yy := h - 30; yy < h-18; yy++ {
		for xx := w/2 - 20; xx < w/2+20; xx++ {
			set(xx, yy, 30)
		}
	}
}
