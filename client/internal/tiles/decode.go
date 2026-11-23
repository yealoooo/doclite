package tiles

import (
	"context"
	"errors"
	"fmt"
	"image"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
)

// KindTimeout 是切得太久（ctx 到期）。其余的错误码就是 imgdecode 的 Kind：too_large（另外也表示超出内存或输出的
// 上限）、unsupported_format、unsupported、corrupt、io（读写本机文件出错）。imagecache 把它们作为 422 的 code 交给
// 页面（web/src/lib/viewer/load-original.ts 的 shellMessage）。
const KindTimeout imgdecode.Kind = "timeout"

// Error 是切块失败。除了 io，其余都是这个文件本身的问题，再试也一样。
type Error struct {
	Code    imgdecode.Kind
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Permanent：文件本身的问题（再试也一样），调用方可以记住、不再反复尝试。
func (e *Error) Permanent() bool { return e.Code != imgdecode.KindIO }

func fail(code imgdecode.Kind, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// decodeError 把 imgdecode 的错误换成切块的错误（取消就是超时：切块的 ctx 只有超时）。
func decodeError(err error) *Error {
	var de *imgdecode.Error
	if !errors.As(err, &de) {
		return fail(imgdecode.KindIO, "%v", err)
	}
	if de.Kind == imgdecode.KindCanceled {
		return timeoutError()
	}
	return &Error{Code: de.Kind, Message: de.Msg}
}

// Mode 是块的颜色：gray 灰度（JPEG）、rgb 彩色（JPEG）、bilevel 1 位黑白（PNG）。
type Mode string

const (
	ModeGray    Mode = "gray"
	ModeRGB     Mode = "rgb"
	ModeBilevel Mode = "bilevel"
)

// Plan 是读了文件头之后的切块计划：转正后的宽高、块的颜色和格式、整张解码大约要的内存。
type Plan struct {
	src  *imgdecode.Source
	info imagehdr.Info

	// Width、Height 是转正后的宽高（最高一级的尺寸）。
	Width, Height int
	Mode          Mode
	// Format 是块的扩展名：jpg 或 png。
	Format string
	// Estimate 是整张解码、转正、建金字塔时内存的峰值估算（字节）。
	Estimate int64
}

// NewPlan 读文件头（imaging/imagehdr，和 server 的那份同步的规则），算出切块计划。
func NewPlan(path string) (*Plan, error) {
	src, err := imgdecode.Open(path, 0)
	if err != nil {
		return nil, decodeError(err)
	}
	info := src.Info
	p := &Plan{src: src, info: info, Width: info.Width, Height: info.Height}
	switch info.ColorMode {
	case imagehdr.ColorBW:
		p.Mode, p.Format = ModeBilevel, "png"
	case imagehdr.ColorGray:
		p.Mode, p.Format = ModeGray, "jpg"
	default:
		p.Mode, p.Format = ModeRGB, "jpg"
	}
	p.Estimate = p.estimate()
	return p, nil
}

// channels 是金字塔每像素的字节数。
func (p *Plan) channels() int {
	if p.Mode == ModeRGB {
		return 3
	}
	return 1
}

// estimate 是切块时进程内存峰值的估算：同时存活的数据 ×2 + 余量。同时存活的是解码出来的图 + max（TIFF 读一个条带
// 的缓冲，转正后的那一份）+ 下一级；×2 是 Go 的垃圾回收留的余量（堆涨到存活数据的两倍才回收）和解码器读条带时
// 缓冲逐步变大留下的旧缓冲。实测 200 MB 的无压缩 RGB TIFF（7016×9921）进程峰值约 950 MB，估算约 990 MB。
func (p *Plan) estimate() int64 {
	decoded, raw := p.src.DecodeBytes()
	level0 := pixels(p.info) * int64(p.channels())
	return 2*(decoded+max(raw, level0)+level0/4) + 16<<20
}

// pixels 是像素总数（封顶 2⁴⁰：没有像素上限时乘上每像素的字节数也不溢出，照样远超预算）。
func pixels(info imagehdr.Info) int64 {
	return min(int64(info.Width)*int64(info.Height), 1<<40)
}

// decode 整张解码（imgdecode，文件里存的方向）。
func (p *Plan) decode(ctx context.Context) (image.Image, error) {
	img, err := p.src.Decode(ctx)
	if err != nil {
		return nil, decodeError(err)
	}
	return img, nil
}

func timeoutError() *Error { return fail(KindTimeout, "切块超时") }

// toLevel 把解码出来的图转成金字塔的最高一级：按方向转正，合成到白底，灰度和黑白 1 个通道、彩色 3 个通道
// （imgdecode.Pixels，和修图同一套读像素、转正的代码）。方向是 1、本来就是紧凑的灰度图时直接用它的像素，不再复制一份。
func toLevel(ctx context.Context, img image.Image, ch, orientation int) (*level, error) {
	w, h, pix, err := imgdecode.Pixels(ctx, img, ch, orientation)
	if err != nil {
		return nil, decodeError(err)
	}
	return &level{w: w, h: h, ch: ch, pix: pix}, nil
}
