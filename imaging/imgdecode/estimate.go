package imgdecode

import (
	"os"

	"doclite/imaging/imagehdr"
)

// Slack 是估算里固定的余量（16 MB）。和边长成正比、每行每列一份的缓冲（PNG 解码的两行、BMP 的一行、缩小时的累加行和权重……）
// 平常只有几十到几百 KB，算在它里面；极宽、极高的图（边长上百万像素）这些缓冲会超过它，超出的部分用 [BeyondSlack] 另加
// （M19-4：3000 万×1 的灰度 PNG 原来估少了一半多）。
const Slack = 16 << 20

// BeyondSlack 是 n 字节超出 [Slack] 的部分（没超出是 0）。
func BeyondSlack(n int64) int64 { return max(0, n-Slack) }

// DecodeEstimate 是只整张解码、再按行转换或缩小时内存峰值的估算（字节）：（解码出来的图 + 解码器的临时数据）×2 + 余量，
// 解码器每行一份的缓冲超过余量的另加（[BeyondSlack]，同样 ×2）。×2 是 Go 的垃圾回收留的余量（堆涨到存活数据的两倍才回收）
// 和解码器读条带时缓冲逐步变大留下的旧缓冲。调用方按它占内存预算（imaging/membudget），整张处理的另加自己的那部分（见
// [Source.DecodeBytes]）。
func (s *Source) DecodeEstimate() int64 {
	decoded, raw, lines := s.decodeParts()
	return 2*(decoded+raw) + Slack + BeyondSlack(2*lines)
}

// pixelCount 是像素总数（封顶 2⁴⁰：没有像素上限时乘上每像素的字节数也不溢出，照样远超预算）。
func pixelCount(info imagehdr.Info) int64 {
	return min(int64(info.Width)*int64(info.Height), 1<<40)
}

// DecodeBytes 是整张解码时同时存活的数据（字节）：decoded 是解码出来的图，raw 是解码器的临时数据（TIFF 读一个条带的缓冲，
// 最多整张；渐进式 JPEG 的系数），解码完就放掉。
// 解码出来的每像素字节数按 Go 的解码器：JPEG 灰度 1、彩色 YCbCr 最多 3；PNG 灰度 1（16 位 2；带 tRNS 的灰度解成 NRGBA 4、
// 16 位 NRGBA64 8）、调色板 1、其余 RGBA 4（16 位 8）；TIFF 黑白和灰度 1（16 位 2）、彩色 RGBA 4（16 位 RGBA64 8），条带缓冲是
// 样本数 × 位数 ÷ 8。JPEG 压缩的 TIFF 也是这样：整张 RGBA 或 CMYK，加上一个条带的解码结果——最多是整张 YCbCr 每像素 3 字节，
// 算在 raw 里；只有一个条带的 YCbCr、灰度直接用解码结果，更省。渐进式 JPEG（M19-4）另把整张的系数留到最后：每个分量每个样本
// 一个 int32（按不抽样算，4:4:4 时正好），算在 raw 里；4 个分量（CMYK）的最后还要从 YCbCr 加 K 另拼出一份 CMYK，raw 再加每像素
// 5 字节（基线的 CMYK 不改：×2 的余量够）。位深、颜色类型、tRNS、SOF 从文件头读（imagehdr.ReadCoding、TIFF 的第一个 IFD），读
// 不出来按最大的估。BMP 不超过 8 位的（黑白、灰度一定是）是调色板 1，其余按 RGBA 4；GIF 是调色板 1；WebP 按无损的估：解码器内部
// 每像素 4 字节（算在 raw 里）+ NRGBA 4（有损的 YCbCr 加透明度更少）。
func (s *Source) DecodeBytes() (decoded, raw int64) {
	decoded, raw, _ = s.decodeParts()
	return decoded, raw
}

// decodeParts 是 [Source.DecodeBytes] 加上 lines：解码器每行一份的缓冲（PNG 当前行和上一行，BMP 一行；一般很小，见 [Slack]）。
func (s *Source) decodeParts() (decoded, raw, lines int64) {
	info := s.Info
	px := pixelCount(info)
	w := int64(info.Width)
	switch info.Format {
	case imagehdr.JPEG:
		decoded = px * 3
		if info.ColorMode == imagehdr.ColorGray {
			decoded = px
		}
		c, err := s.coding()
		if err != nil {
			c = imagehdr.Coding{Progressive: true, Components: 4}
		}
		if c.Progressive {
			comps := int64(min(max(c.Components, 1), 4))
			raw = px * 4 * comps
			if comps == 4 {
				raw += px * 5
			}
		}
	case imagehdr.PNG:
		c, err := s.coding()
		if err != nil {
			c = imagehdr.Coding{Depth: 16, ColorType: 6}
		}
		bytes := int64(max(1, c.Depth/8))
		switch c.ColorType {
		case 0:
			decoded = px * bytes
			if c.Transparency {
				decoded = px * 4 * bytes
			}
		case 3:
			decoded = px
		default:
			decoded = px * 4 * bytes
		}
		// 两行原始数据：每像素的样本数按颜色类型（0 灰度 1、2 RGB 3、3 调色板 1、4 灰度 + alpha 2、6 RGBA 4），各加一个过滤字节。
		samples := int64(4)
		switch c.ColorType {
		case 0, 3:
			samples = 1
		case 2:
			samples = 3
		case 4:
			samples = 2
		}
		lines = 2 * (1 + (w*samples*int64(max(c.Depth, 1))+7)/8)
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
		lines = 4 * w
	case imagehdr.GIF:
		decoded = px
	case imagehdr.WebP:
		decoded, raw = px*4, px*4
	}
	return decoded, raw, lines
}

// coding 读文件头里和解码内存有关的几项（JPEG 的 SOF、PNG 的 IHDR 和 tRNS）。
func (s *Source) coding() (imagehdr.Coding, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return imagehdr.Coding{}, err
	}
	defer f.Close()
	return imagehdr.ReadCoding(f, s.Size)
}
