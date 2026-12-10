package ocr

import (
	"context"
	"fmt"
	"runtime/debug"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/raster"
)

// 内存（docs/design-models-ocr.md 6.1 的实测；常驻的两个模型不算在内）：一页同时存活的数据 = 给的图（全尺寸）+ 去章的副本
// （彩色时按有章算）+ 缩小图（预览、检测）+ 检测的输入和概率图 + 识别一批的输入和输出，按 ×2 算（Go 的垃圾回收留的余量）；
// 推理库跑模型的中间结果不归 Go 管，单算：检测和输入的像素数成正比（detModelBytesPerPixel），识别和一批的宽度成正比。

const (
	// detModelBytesPerPixel：检测模型跑一次，推理库另占的内存约是输入像素数的这么多倍（不用内存池时实测约 580：A4 一页另占约
	// 1.3 GB，其中检测约 1.05 GB）。
	detModelBytesPerPixel = 600
	// recModelBytesPerColumn：识别一批，推理库另占的内存约是 批大小 × 批宽度 的这么多倍（按一批 16 行比 6 行峰值多约 1.8 GB 估的，
	// 每行宽按 recMaxWidth 算，偏大）。
	recModelBytesPerColumn = 60 << 10
	// fixedSlack 是固定的余量（16 MB，同 imgdecode）。
	fixedSlack = 16 << 20
)

// Memory 是识别一张 w×h、ch 个通道的图（[Engine.Recognize]，图已经在内存里）另占的内存的估算（字节）。
func (e *Engine) Memory(w, h, ch int) int64 {
	px := int64(w) * int64(h)
	work := px * int64(ch) // 去章的副本
	sc := e.detScale(w, h)
	small := int64(float64(w)*sc+1) * int64(float64(h)*sc+1) * 3 // 检测用的缩小图（整张，转过的再一份）
	edge := int64(e.opt.DetLongEdge)
	det := small / 3 // 一次推理的像素：整张，或分块时的一块
	if det > detWholeFactor*edge*edge {
		det = edge * edge
	}
	pv := int64(previewLongEdge) * int64(previewLongEdge) * 3
	goBytes := work + pv + 2*small + det*(3+3*4+4+1) // 缩小图、一块、输入、概率图、DB 的标记
	batch := int64(e.opt.RecBatch) * recMaxWidth
	goBytes = max(goBytes, work+batch*recHeight*3*4)
	return 2*goBytes + fixedSlack + det*detModelBytesPerPixel + batch*recModelBytesPerColumn/int64(recHeight)
}

// FileMemory 是 [Engine.RecognizeFile] 识别 info 这张图要的内存（解码 + [Engine.Memory]；调用方自己占预算时用它）。
func (e *Engine) FileMemory(src *imgdecode.Source) int64 {
	ch := channels(src.Info)
	return src.DecodeMemory() + 2*int64(src.Info.Width)*int64(src.Info.Height)*int64(ch) + e.Memory(src.Info.Width, src.Info.Height, ch)
}

// channels 是解码成几个通道：灰度、黑白的图 1 个（不用去章），其余 3 个。
func channels(info imagehdr.Info) int {
	if info.ColorMode == imagehdr.ColorGray || info.ColorMode == imagehdr.ColorBW {
		return 1
	}
	return 3
}

// RecognizeFile 读 path 的图（同 imgdecode：JPEG、PNG、TIFF、BMP、GIF、WebP，像素不超过 [Options.MaxPixels]），按文件里的方向
// 转正后识别（[Engine.Recognize]）。给了 [Options.Memory] 时先在里面按 [Engine.FileMemory] 等着占（超过整个预算的报错）。
// 解不了时是 *imgdecode.Error。
func (e *Engine) RecognizeFile(ctx context.Context, path string) (*Result, error) {
	src, err := imgdecode.Open(path, e.opt.MaxPixels)
	if err != nil {
		return nil, err
	}
	if b := e.opt.Memory; b != nil {
		need := e.FileMemory(src)
		if need > b.Limit() {
			return nil, fmt.Errorf("这张图太大（%d×%d），识别约要 %d MB 内存，超过上限 %d MB", src.Info.Width, src.Info.Height, need>>20, b.Limit()>>20)
		}
		if err := b.Acquire(ctx, need); err != nil {
			return nil, err
		}
		defer func() {
			debug.FreeOSMemory()
			b.Release(need)
		}()
	}
	img, err := src.Decode(ctx)
	if err != nil {
		return nil, err
	}
	ch := channels(src.Info)
	w, h, pix, err := imgdecode.Pixels(ctx, img, ch, src.Info.Orientation)
	if err != nil {
		return nil, err
	}
	img = nil
	return e.Recognize(ctx, &raster.Raster{W: w, H: h, Ch: ch, Pix: pix})
}
