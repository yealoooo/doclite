package imgdecode

import (
	"os"

	"doclite/imaging/imagehdr"
)

// DecodeEstimate 是只整张解码、再按行转换或缩小时内存峰值的估算（字节）：（解码出来的图 + TIFF 读条带的缓冲）×2 + 余量。
// ×2 是 Go 的垃圾回收留的余量（堆涨到存活数据的两倍才回收）和解码器读条带时缓冲逐步变大留下的旧缓冲。调用方按它占内存预算
// （imaging/membudget），整张处理的另加自己的那部分（见 [Source.DecodeBytes]）。
func (s *Source) DecodeEstimate() int64 {
	decoded, raw := s.DecodeBytes()
	return 2*(decoded+raw) + 16<<20
}

// pixelCount 是像素总数（封顶 2⁴⁰：没有像素上限时乘上每像素的字节数也不溢出，照样远超预算）。
func pixelCount(info imagehdr.Info) int64 {
	return min(int64(info.Width)*int64(info.Height), 1<<40)
}

// DecodeBytes 是整张解码时同时存活的数据（字节）：decoded 是解码出来的图，raw 是 TIFF 读一个条带的缓冲（最多整张）。
// 解码出来的每像素字节数按 Go 的解码器：JPEG 灰度 1、彩色 YCbCr 最多 3；PNG 灰度 1（16 位 2）、调色板 1、其余 RGBA 4
// （16 位 8）；TIFF 黑白和灰度 1（16 位 2）、彩色 RGBA 4（16 位 RGBA64 8），条带缓冲是 样本数 × 位数 ÷ 8。JPEG 压缩的
// TIFF 也是这样：整张 RGBA 或 CMYK，加上一个条带的解码结果——最多是整张 YCbCr 每像素 3 字节，算在 raw 里；只有一个
// 条带的 YCbCr、灰度直接用解码结果，更省。位深从 PNG 的 IHDR、TIFF 的第一个 IFD 读，读不出来按最大的估。BMP 不超过
// 8 位的（黑白、灰度一定是）是调色板 1，其余按 RGBA 4；GIF 是调色板 1；WebP 按无损的估：解码器内部每像素 4 字节（算在
// raw 里）+ NRGBA 4（有损的 YCbCr 加透明度更少）。
func (s *Source) DecodeBytes() (decoded, raw int64) {
	info := s.Info
	px := pixelCount(info)
	switch info.Format {
	case imagehdr.JPEG:
		decoded = px * 3
		if info.ColorMode == imagehdr.ColorGray {
			decoded = px
		}
	case imagehdr.PNG:
		depth, colorType := 16, 6
		if f, err := os.Open(s.Path); err == nil {
			var ihdr [26]byte
			if _, err := f.ReadAt(ihdr[:], 0); err == nil {
				depth, colorType = int(ihdr[24]), int(ihdr[25])
			}
			f.Close()
		}
		bytes := int64(max(1, depth/8))
		switch colorType {
		case 0:
			decoded = px * bytes
		case 3:
			decoded = px
		default:
			decoded = px * 4 * bytes
		}
	case imagehdr.TIFF:
		bits, samples, ok := s.TIFFSamples()
		if !ok {
			bits, samples = 16, 4
		}
		bytes := int64(max(1, bits/8))
		raw = px * int64(samples) * int64(bits) / 8
		decoded = px * 4 * bytes
		if info.ColorMode == imagehdr.ColorBW || info.ColorMode == imagehdr.ColorGray {
			decoded = px * bytes
		}
	case imagehdr.BMP:
		decoded = px * 4
		if info.ColorMode == imagehdr.ColorBW || info.ColorMode == imagehdr.ColorGray {
			decoded = px
		}
	case imagehdr.GIF:
		decoded = px
	case imagehdr.WebP:
		decoded, raw = px*4, px*4
	}
	return decoded, raw
}
