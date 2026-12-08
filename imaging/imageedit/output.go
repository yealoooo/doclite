package imageedit

import (
	"doclite/imaging/imagehdr"
	"doclite/imaging/imgencode"
)

// OutputFor 是原图（文件头）按参数 st 生成时的输出格式（规则见 imgencode）：开了二值化、原图是 1 位黑白是 1 位 TIFF G4；
// 开了灰度的彩色原图存成灰度（格式照原图的规则）。
func OutputFor(info imagehdr.Info, st Settings) imgencode.Output {
	if st.Binarize != nil || info.ColorMode == imagehdr.ColorBW {
		return imgencode.Output{Format: imagehdr.TIFF, Gray: true, Bilevel: true}
	}
	gray := info.ColorMode == imagehdr.ColorGray || st.Grayscale
	switch info.Format {
	case imagehdr.JPEG, imagehdr.TIFF:
		return imgencode.Output{Format: info.Format, Gray: gray}
	}
	return imgencode.Output{Format: imagehdr.PNG, Gray: gray}
}

// workChannels 是解码、处理时每像素的字节数：开了二值化的、灰度和黑白的原图 1；其余 3（开了灰度的彩色原图也按彩色
// 处理，到"灰度"这一步才转：背景白化、亮度对比度在彩色上做，和预览一样）。
func workChannels(info imagehdr.Info, st Settings) int {
	return OutputFor(info, Settings{Binarize: st.Binarize}).Channels()
}
