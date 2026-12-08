package imgdecode

import (
	"bufio"
	"compress/zlib"
	"io"
	"math"

	"golang.org/x/image/tiff/lzw"

	"doclite/imaging/internal/tifftag"
)

// 压缩条带的解压上限（TIFF 解压炸弹）。
//
// x/image/tiff 把每个条带（分块）解压进一个按需变大的缓冲，上限是"这块的像素数 × 8 字节"（按 RGBA64 算），不看这张图每像素
// 实际几位：1 位黑白图的一个 Deflate 条带能解出应有大小的 64 倍（280 KB 的文件、6000×6000：估算 177 MiB，堆峰值 930 MiB），
// 内存估算（按应有的字节，[Source.DecodeSizes]）就兜不住了。所以交给它之前，把 LZW、Deflate、PackBits 的每一块先流式解压一遍
// （丢掉，只数字节），超过应有的字节就按文件坏了拒收（KindCorrupt；server 的图像接口回 400 invalid_image）。
//
// 应有的字节按块的完整尺寸算，同 x/image/tiff 的分块：条带是整宽 × RowsPerStrip 行（最后一个条带可以合法地按满行写，超出图高），
// 分块是整个分块（包括图外补的部分）；每行 ⌈宽 × 每像素样本数 × 每样本位数 ÷ 8⌉ 字节，另留 1/16 加 64 KiB 的余量（多写了几个字节
// 的编码器）。只看超没超：解压出错、标签不全之类留给 x/image/tiff 自己报，正常的图交给它的东西和以前一模一样（解码结果不变）。
// CCITT 的解码器本来就只解出给定的行数，不用查；不压缩的按文件里的字节读，受上传的大小限制。

// 压缩方式（TIFF 的 Compression）。
const (
	compLZW        = 5
	compDeflate    = 8
	compDeflateOld = 32946
	compPackBits   = 32773
)

// inflateSlack 是解压上限在应有的字节之外另留的固定余量。
const inflateSlack = 64 << 10

// checkInflate 见上：comp 不是 LZW、Deflate、PackBits 时什么都不做。r 是整个文件（ctx 到期时读出错，这里不管，留给解码报）。
func (d *ifd) checkInflate(r io.ReaderAt, comp uint32) error {
	if comp != compLZW && comp != compDeflate && comp != compDeflateOld && comp != compPackBits {
		return nil
	}
	bad := false
	val := func(tag uint16, def uint32) int64 {
		v, err := d.uint(tag, def)
		bad = bad || err != nil
		return int64(v)
	}
	width, height := val(tifftag.ImageWidth, 0), val(tifftag.ImageLength, 0)
	bits, samples := min(val(tifftag.BitsPerSample, 1), 64), min(val(tifftag.SamplesPerPixel, 1), 64)
	offTag, cntTag := uint16(tifftag.StripOffsets), uint16(tifftag.StripByteCounts)
	blockW, blockH := width, height
	if _, tiled := d.entries[tifftag.TileWidth]; tiled {
		blockW, blockH = val(tifftag.TileWidth, 0), val(tifftag.TileLength, 0)
		offTag, cntTag = tifftag.TileOffsets, tifftag.TileByteCounts
	} else if rps := val(tifftag.RowsPerStrip, 0); rps > 0 && rps < height {
		blockH = rps
	}
	if bad || blockW <= 0 || blockH <= 0 || bits <= 0 || samples <= 0 {
		return nil // 留给 x/image/tiff 报
	}
	offsets, ok1, err1 := d.uints(offTag, maxBlocks)
	counts, ok2, err2 := d.uints(cntTag, maxBlocks)
	if !ok1 || !ok2 || err1 != nil || err2 != nil {
		return nil
	}
	want := satMul(satMul(blockW, samples*bits)/8+1, blockH) // 每行向上取整（多算的不到一行一字节）
	limit := want + want/16 + inflateSlack
	for i := range min(len(offsets), len(counts)) {
		n, _ := inflatedSize(io.NewSectionReader(r, int64(offsets[i]), int64(counts[i])), comp, limit+1)
		if n > limit {
			return corruptf("TIFF 的第 %d 个条带（分块）解压出来超过应有的 %d 字节，文件可能已损坏", i+1, want)
		}
	}
	return nil
}

// satMul 是 a×b（都不是负数），超过 2⁶⁰ 时取 2⁶⁰（只用来比大小，不会溢出）。
func satMul(a, b int64) int64 {
	const top = 1 << 60
	if a != 0 && b > top/a {
		return top
	}
	return min(a*b, top)
}

// inflatedSize 是 r（一块压缩的数据）解压出来有多少字节，最多数到 max。解压出错时返回已经数到的和错误。
func inflatedSize(r io.Reader, comp uint32, max int64) (int64, error) {
	var src io.Reader
	switch comp {
	case compLZW:
		lr := lzw.NewReader(r, lzw.MSB, 8) // 同 x/image/tiff
		defer lr.Close()
		src = lr
	case compDeflate, compDeflateOld:
		zr, err := zlib.NewReader(r)
		if err != nil {
			return 0, err
		}
		defer zr.Close()
		src = zr
	case compPackBits:
		return packBitsSize(bufio.NewReader(r), max)
	default:
		return 0, nil
	}
	return io.Copy(io.Discard, io.LimitReader(src, max))
}

// packBitsSize 数 PackBits 解出来有多少字节（最多数到 max；只读控制字节和要跳过的字面量，不展开重复段）。
func packBitsSize(br *bufio.Reader, max int64) (int64, error) {
	var n int64
	for n < max {
		b, err := br.ReadByte()
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		switch code := int(int8(b)); {
		case code >= 0: // 后面 code+1 个字节原样
			k, err := br.Discard(code + 1)
			n += int64(k)
			if err != nil {
				return n, err
			}
		case code == math.MinInt8: // 不做事
		default: // 下一个字节重复 1−code 次
			if _, err := br.ReadByte(); err != nil {
				return n, err
			}
			n += int64(1 - code)
		}
	}
	return n, nil
}
