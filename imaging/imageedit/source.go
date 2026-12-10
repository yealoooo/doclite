package imageedit

import (
	"context"
	"errors"
	"image"
	"math"
	"runtime"
	"runtime/debug"
	"time"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/imgencode"
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// 解码、内存预算：
//   - 解码用 imgdecode（客户端的封面、切块也用它），读像素、转正、铺白用 imgdecode.Pixels；
//   - 整张处理的内存按文件头估（[Source.GenerateMemory]），占 [Env] 的内存预算（客户端和封面、切块共用一个）：单张超过上限的
//     不做（too_large，错误里带要的和上限，调用方可以用自己的说法），预算不够时等别的做完；
//   - 大图在各阶段之间主动回收一次：估算按"同时存活的数据 ×2"算，不回收的话 Go 的堆会涨得更高。

// bigImage：估算超过它的图在阶段之间主动回收内存。
const bigImage = 64 << 20

// Source 是读过文件头的原图。
type Source struct {
	env *Env
	src *imgdecode.Source
	// Info 是文件头（宽高是转正后的）。
	Info imagehdr.Info
}

// Open 读原图的文件头（像素总数不超过 [EnvConfig.MaxPixels]）。
func (e *Env) Open(path string) (*Source, error) {
	src, err := imgdecode.Open(path, e.maxPixels)
	if err != nil {
		return nil, decodeError(err)
	}
	return &Source{env: e, src: src, Info: src.Info}, nil
}

// estimate 是全尺寸按 st 生成、输出成 out 时内存峰值的估算（字节）。几个阶段同时存活的数据（px 是像素数，
// P = px × 处理时的通道数，R = px × 输出的通道数；只有开了灰度的彩色原图 P ≠ R）：解码（解出来的图 + TIFF 条带的缓冲，同
// imgdecode 的 DecodeMemory）→ 转正（解出来的图 + P）→ 旋转、纠斜、弯曲矫正、擦除、裁剪（每步 2P：上一步的图和这一步的，上一步的
// 做完就放掉，见 [Env.Render]；没转的图擦除前复制一份）→ 书脊阴影（2P，同下）→ 清理、亮度对比度、灰度、锐化（开了任何一项：上一步的图 +
// 自己的一份，2P；去噪点另有每像素 4 字节的块号，锐化另有每像素 1 字节：彩色的亮度，或灰度在复制过的图上另写的新图；二值化
// 另有每像素 1 字节：按纸色归一后的亮度；文字增强另有每像素 2 字节（笔画深浅、挨着印章色）和给模型的缩小图，
// 模型自己的内存 textModelMem 不归 Go 的垃圾回收管，单算、不 ×2；局部处理的去噪点、锐化另有框附近裁出来的几块，
// [Settings.areaBuffers]；文字增强、去噪点的框同开了这一项）
// → 编码：R 加输出（约 R；彩色 JPEG 就地换成 YCbCr），PNG 彩色另要一份 RGBA（4·px），TIFF 是 R 加各条带和拼好的文件
// （约 2R；封面直接读 R，不复制）。取最大的
// 那段 ×2（Go 的垃圾回收留的余量）+ 16 MB，和边长成正比的缓冲超出 16 MB 的部分另加。
func (s *Source) estimate(out imgencode.Output, st Settings) int64 {
	px := min(int64(s.Info.Width)*int64(s.Info.Height), 1<<40)
	work := px * int64(workChannels(s.Info, st))
	r := px * int64(out.Channels())
	encode := r + r
	switch {
	case out.Format == imagehdr.TIFF && !out.Bilevel:
		encode = r + 2*r
	case out.Format == imagehdr.PNG && !out.Gray:
		encode = r + 4*px + r
	}
	geo := 2 * work
	var clean, model int64
	if st.hasCleanup() {
		clean = 2 * work
		if st.Despeckle != nil {
			clean += 4 * px
		}
		if st.Binarize != nil {
			clean += px
		}
		clean += st.areaBuffers(s.Info, workChannels(s.Info, st)) // 局部处理裁出来的几块
		text := st.textOn() && !isBilevelSource(s.Info)
		if text {
			clean += 2*px + textSmallMax
			model = textModelMem
		}
		// 锐化读上一步的图写新图：彩色另有一份亮度；灰度的新图就是"自己的一份"，前面几项已经复制过一份时另算。
		if st.Sharpen != nil && !isBilevelSource(s.Info) && (work > px || st.Despeckle != nil || st.Whiten != nil || st.Flatten != nil ||
			st.Seal != nil || text || st.Adjust != nil || st.Binarize != nil) {
			clean += px
		}
	}
	// 和边长成正比的缓冲（弯曲矫正每行每列的插值记录、锐化每段的模糊缓冲；逐行取纸色、二值化每段的列和）：正常的页只有几百 KB 到几 MB，在固定余量里；极宽、极高的图超出余量的部分另加（同 ×2）。旋转之后的尺寸是上限（裁掉
	// 只会更小）。几步不同时用这些缓冲，取大的。
	gw, gh := GeometrySize(s.Info.Width, s.Info.Height, st.Rotate)
	var lines int64
	if d := st.Dewarp; d != nil {
		lines = dewarpBuffers(gw, gh, d.Cols)
	}
	if st.Sharpen != nil && !isBilevelSource(s.Info) {
		lines = max(lines, sharpenBuffers(gw, gh, *st.Sharpen, s.Info.DPI))
	}
	if st.Areas != nil && !isBilevelSource(s.Info) {
		for _, a := range st.Areas.Sharpen { // 框里的锐化裁出来的一块不比整张大
			lines = max(lines, sharpenBuffers(gw, gh, a.Level, s.Info.DPI))
		}
	}
	if st.despeckleOn() || st.Whiten != nil || st.Flatten != nil || st.Seal != nil || st.textOn() || st.Binarize != nil {
		lines = max(lines, paperRowBuffers(gw, gh, st.Binarize != nil))
	}
	return max(s.src.DecodeMemory()+2*work, 2*max(geo, encode, clean)+16<<20+model+imgdecode.BeyondSlack(2*lines))
}

// textSmallMax 是文字增强给模型的缩小图最多占的内存（长边 PreviewLongEdge，按正方形、3 通道算）；textModelMem 是文字检测模型
// 跑一次另占的（推理库约 65 MB，输入输出约 12 MB，同 prepareExtra 里的估计）。
const (
	textSmallMax = PreviewLongEdge * PreviewLongEdge * 3
	textModelMem = 80 << 20
)

// GenerateMemory 是 [Env.Generate] 按初始参数 st 生成这张图时占 [Env] 的内存预算用的数（字节）：[Source.GenerateMemory]，withPrepare
// 时（给了 GenerateOptions.Prepare）另加预览的缩小图和自动检测的临时数据。调用方另有自己的预算、要在生成之前先占好时用（服务端的
// 处理接口）。
func (s *Source) GenerateMemory(st Settings, withPrepare bool) int64 {
	need := s.estimate(OutputFor(s.Info, st), st)
	if withPrepare {
		need += prepareExtra + s.downscaleExtra(workChannels(s.Info, st))
	}
	return need
}

// PreviewMemory 是 [Env.LoadPreview] 读这张图时内存峰值的估算（字节，就是它占 [Env] 的内存预算用的数）：调用方另有自己的预算、
// 要在读图之前先占好时用（服务端的检测接口）。
func (s *Source) PreviewMemory() int64 { return s.WorkPreviewMemory(Settings{}) }

// WorkPreviewMemory 是 [Env.LoadWorkPreview] 按 st 读这张图时内存峰值的估算（字节）。
func (s *Source) WorkPreviewMemory(st Settings) int64 {
	return s.previewMemory(workChannels(s.Info, st))
}

// previewMemory 是解码后缩成预览用的缩小图时内存峰值的估算：解码、转正同 [Source.estimate]，缩小图很小；缩小时每行每列一份的缓冲
// 超过余量的另加（[Source.downscaleExtra]）。
func (s *Source) previewMemory(ch int) int64 {
	px := min(int64(s.Info.Width)*int64(s.Info.Height), 1<<40)
	return s.src.DecodeMemory() + 2*px*int64(ch) + 16<<20 + s.downscaleExtra(ch)
}

// downscaleExtra 是缩到预览大小（长边 PreviewLongEdge）时和边长成正比的缓冲（[downscaleBuffers]）超出余量的部分（×2，同别的估算）。
// 一般几百 KB，只有极宽、极高的图（边长上百万像素）才超出余量（[imgdecode.Slack]）。
func (s *Source) downscaleExtra(ch int) int64 {
	return imgdecode.BeyondSlack(2 * downscaleBuffers(s.Info.Width, s.Info.Height, ch))
}

// downscaleBuffers 是 w×h、ch 个通道的图缩到预览大小时（[raster.Downscale]）和边长成正比的缓冲：每个并行的分段一行累加（宽 × 通道 ×
// 4 字节，同 parallelFor 最多 8 段）、两个方向的权重（一共约 w + h + tw + th 个，每个 4 字节，按缩小后的像素分成小块，分配时按
// 大小档向上取整，多算 1/8）和每个缩小后像素的记录。不用缩小时是 0。
func downscaleBuffers(w, h, ch int) int64 {
	tw, th := previewSize(w, h, PreviewLongEdge)
	return downscaleBuffersTo(w, h, ch, tw, th)
}

// downscaleBuffersTo 同 [downscaleBuffers]，缩到 tw×th。
func downscaleBuffersTo(w, h, ch, tw, th int) int64 {
	if tw >= w && th >= h {
		return 0
	}
	workers := parallel.MaxSegments(th)
	return workers*int64(w)*int64(ch)*4 + 4*int64(w+h+tw+th)*9/8 + raster.SpanBytes*int64(tw+th)
}

// tooLarge 是超过内存预算的错误（带上宽高、要的和上限，调用方可以换成自己的说法）。
func (s *Source) tooLarge(need int64) *Error {
	limit := s.env.memory.Limit()
	err := errorf(CodeTooLarge, "这张图太大（%d×%d），处理约要 %d MB 内存，超过上限 %d MB", s.Info.Width, s.Info.Height,
		need>>20, limit>>20)
	err.Width, err.Height, err.Need, err.Limit = s.Info.Width, s.Info.Height, need, limit
	return err
}

// acquire 占内存预算 need（超过整个预算的报 too_large；ctx 先取消时报 canceled）。big：need 超过 bigImage（阶段之间主动回收
// 内存）。用完调 release：big 时先把内存还给系统（调用方是常驻的），再还预算。
func (s *Source) acquire(ctx context.Context, need int64) (release func(), big bool, err error) {
	if need > s.env.memory.Limit() {
		return nil, false, s.tooLarge(need)
	}
	if s.env.memory.Acquire(ctx, need) != nil {
		return nil, false, errorf(CodeCanceled, "已取消")
	}
	big = need > bigImage
	return func() {
		if big {
			debug.FreeOSMemory()
		}
		s.env.memory.Release(need)
	}, big, nil
}

// decode 整张解码、转正、铺白，ch 个通道。调用方已经占好内存预算。
func (s *Source) decode(ctx context.Context, ch int, big bool) (*raster.Raster, error) {
	img, err := s.src.Decode(ctx)
	if err != nil {
		return nil, decodeError(err)
	}
	w, h, pix, err := imgdecode.Pixels(ctx, img, ch, s.Info.Orientation)
	if err != nil {
		return nil, decodeError(err)
	}
	if w != s.Info.Width || h != s.Info.Height {
		return nil, errorf(string(imgdecode.KindCorrupt), "转正后是 %d×%d，文件头算出的是 %d×%d", w, h, s.Info.Width, s.Info.Height)
	}
	if big {
		runtime.GC()
	}
	return &raster.Raster{W: w, H: h, Ch: ch, Pix: pix}, nil
}

// decodeError 把 imgdecode 的错误换成引擎的错误（码就是它的 Kind）。
func decodeError(err error) error {
	var de *imgdecode.Error
	if errors.As(err, &de) {
		if de.Kind == imgdecode.KindCanceled {
			return errorf(CodeCanceled, "已取消或超时")
		}
		return &Error{Code: string(de.Kind), Msg: de.Msg}
	}
	return &Error{Code: string(imgdecode.KindIO), Msg: err.Error()}
}

// Product 是全尺寸生成的结果。
type Product struct {
	Data   []byte
	Output imgencode.Output
	// Settings 是生成用的参数（有 GenerateOptions.Prepare 时是它返回的）。
	Settings Settings
	// Width、Height 是生成的图的尺寸；DPI 是写进去的（0 表示没写）。
	Width, Height, DPI int
	// Threshold 是二值化的阈值（没开为 0；自动时是整页一个阈值的等价值，实际按局部定，见 binarize.go）。
	Threshold int
	// 各阶段的耗时：解码（含转正）、生成、编码（毫秒）。
	DecodeMS, RenderMS, EncodeMS int64
}

// Phase 是生成的阶段（进度用）。
const (
	PhaseDecoding  = "decoding"
	PhaseRendering = "rendering"
	PhaseEncoding  = "encoding"
	PhaseCover     = "cover"
)

// GenerateOptions 是全尺寸生成的选项。
type GenerateOptions struct {
	// Progress 在每个阶段开始时调用（可为 nil）。
	Progress func(phase string)
	// Cover 在生成之后、编码之前调用，拿到生成的图（灰度 *image.Gray、彩色 *imgdecode.RGB，都不复制像素，只在调用期间
	// 有效：编码彩色 JPEG 时就地改掉；1 位黑白输出时是二值化后的灰度图），这时还占着内存预算（客户端用它生成封面）。可为 nil。
	Cover func(img image.Image)
	// Prepare（可为 nil）在解码之后、生成之前调用，拿到预览用的缩小图（长边 PreviewLongEdge，和 [Env.LoadPreview] 得到的
	// 逐像素一样，所以在它上面自动测的结果和修图窗口里一样），返回最终的参数（批量处理：合成、自动测）。返回错误时不再生成
	// （批量里"参数没有变化"用它跳过）。返回的参数的输出格式、处理的通道数要和 st 一样，st 没开清理（去噪点、背景白化、
	// 印章增强、亮度对比度、灰度、锐化、二值化）时它也不能开，st 没开去噪点时它也不能开，st 的 areas 里没有的那一组它也不能有
	// （输出格式、内存预算按 st 定；批量要先把这几项合进 st，见 imageops.Prelim）。
	Prepare func(pv *Preview) (Settings, error)
}

// PreviewLongEdge 是预览用的缩小图的长边（修图窗口的预览、自动检测都在它上面）。
const PreviewLongEdge = 2400

// prepareExtra 是 Prepare 另占的内存：缩小图（长边 2400，最多 3 通道，约 12 MB）和自动检测的临时数据（转正、纠斜、
// 弯曲矫正、去黑边、找装订孔依次做，一步做完才做下一步；最多的是纠斜时跑文字检测模型：推理库约 65 MB、输入输出约
// 12 MB，其次是转正：灰度、几张掩码、两个方向转过的掩码，一共分配约 66 MB；[Preview.Detector] 另留着上一次转过、纠斜、
// 矫正的缩小图和图外掩码，约 16 MB）。
const prepareExtra = 112 << 20

// PreviewWorkExtra 是在预览的缩小图上做合成里的自动检测时另占的内存（同 Prepare 另占的，见 prepareExtra）：调用方在缩小图上先做
// 检测时（服务端处理接口，[Env.LoadWorkPreview]），预约留缩小图本身加上它。
const PreviewWorkExtra = prepareExtra

// Generate 从原图全尺寸生成（保存用）：读文件头 → 核对参数 → 占内存预算 → 解码、转正 → 按参数生成 → 编码。
func (e *Env) Generate(ctx context.Context, path string, st Settings, opt GenerateOptions) (*Product, error) {
	progress := func(phase string) {
		if opt.Progress != nil {
			opt.Progress(phase)
		}
	}
	s, err := e.Open(path)
	if err != nil {
		return nil, err
	}
	if err := st.Check(s.Info.Width, s.Info.Height); err != nil {
		return nil, err
	}
	out := OutputFor(s.Info, st)
	need := s.GenerateMemory(st, opt.Prepare != nil)
	release, big, err := s.acquire(ctx, need)
	if err != nil {
		return nil, err
	}
	defer release()

	progress(PhaseDecoding)
	t := time.Now()
	r, err := s.decode(ctx, workChannels(s.Info, st), big)
	if err != nil {
		return nil, err
	}
	p := &Product{Output: out, DPI: s.Info.DPI, DecodeMS: since(t)}

	progress(PhaseRendering)
	t = time.Now()
	if opt.Prepare != nil {
		tw, th := previewSize(r.W, r.H, PreviewLongEdge)
		next, err := opt.Prepare(&Preview{env: e, Img: raster.Downscale(r, tw, th), Info: s.Info})
		if err != nil {
			return nil, err
		}
		if OutputFor(s.Info, next) != out || workChannels(s.Info, next) != r.Ch ||
			(next.hasCleanup() && !st.hasCleanup()) || (next.Despeckle != nil && st.Despeckle == nil) ||
			next.areaKinds()&^st.areaKinds() != 0 {
			return nil, invalid("自动处理不能改输出格式、不能另开清理的几项")
		}
		if err := next.Check(s.Info.Width, s.Info.Height); err != nil {
			return nil, err
		}
		st = next
	}
	p.Settings = st
	if r, p.Threshold, err = e.Render(r, st, s.Info, false); err != nil {
		return nil, err
	}
	if out.Bilevel {
		threshold(r) // 生成的图归 Generate 所有，可以就地改
	}
	p.RenderMS = since(t)
	if big {
		runtime.GC()
	}

	if opt.Cover != nil {
		progress(PhaseCover)
		opt.Cover(view(r))
	}
	progress(PhaseEncoding)
	t = time.Now()
	data, err := imgencode.Encode(r, out, p.DPI, imgdecode.ReadMeta(path, s.Info.Format))
	if err != nil {
		return nil, &Error{Code: string(imgdecode.KindIO), Msg: err.Error()}
	}
	p.Data, p.Width, p.Height, p.EncodeMS = data, r.W, r.H, since(t)
	return p, nil
}

func since(t time.Time) int64 { return time.Since(t).Milliseconds() }

// Preview 是预览用的原图：解码一次、缩到长边不超过 longEdge 留在内存里，拖滑块时每次在它上面按同一套算法算。
// 由 [Env.LoadPreview]（或 [GenerateOptions.Prepare]）给出，自动检测、预览用建它的 Env。
type Preview struct {
	env *Env
	// Img 是转正、铺白、缩小后的原图。
	Img *raster.Raster
	// Info 是原图的文件头（宽高是转正后的全尺寸）。
	Info imagehdr.Info
	// LoadMS 是解码、缩小的耗时。
	LoadMS int64
}

// LoadPreview 解码原图、缩到长边不超过 longEdge（按面积取平均）。占内存预算（同 [Env.Generate]）。
func (e *Env) LoadPreview(ctx context.Context, path string, longEdge int) (*Preview, error) {
	return e.loadPreview(ctx, path, longEdge, Settings{})
}

// LoadWorkPreview 同 [Env.LoadPreview]（长边 PreviewLongEdge），但按 st 生成时的通道数解码（开了二值化的彩色原图读成灰度）：和
// [Env.Generate] 按 st 生成时交给 [GenerateOptions.Prepare] 的缩小图逐像素一样。服务端的处理接口先在它上面把合成里的检测做完、
// 再按整张占内存生成（等版面模型时不占着整张的预约）。内存估算是 [Source.WorkPreviewMemory]。
func (e *Env) LoadWorkPreview(ctx context.Context, path string, st Settings) (*Preview, error) {
	return e.loadPreview(ctx, path, PreviewLongEdge, st)
}

func (e *Env) loadPreview(ctx context.Context, path string, longEdge int, st Settings) (*Preview, error) {
	t := time.Now()
	s, err := e.Open(path)
	if err != nil {
		return nil, err
	}
	ch := workChannels(s.Info, st)
	need := s.previewMemory(ch)
	release, big, err := s.acquire(ctx, need)
	if err != nil {
		return nil, err
	}
	defer release()
	r, err := s.decode(ctx, ch, big)
	if err != nil {
		return nil, err
	}
	tw, th := previewSize(r.W, r.H, longEdge)
	r = raster.Downscale(r, tw, th)
	return &Preview{env: e, Img: r, Info: s.Info, LoadMS: since(t)}, nil
}

// previewSize 是 w×h 缩到长边不超过 longEdge 的尺寸（四舍五入，至少 1；本来就不超过时不变）。
func previewSize(w, h, longEdge int) (int, int) {
	long := max(w, h)
	if long <= longEdge {
		return w, h
	}
	f := float64(longEdge) / float64(long)
	return max(1, int(math.Round(float64(w)*f))), max(1, int(math.Round(float64(h)*f)))
}

// Render 在预览图上按参数算（裁剪框从全尺寸换算过来，清理的尺寸按缩小的比例换算；beforeCrop 时停在裁剪之前）。
// 不改 p.Img。第二个返回值是二值化的阈值（同 [Env.Render]）。文字增强在缩小图上找文字行（同 [Env.Render]）。
func (p *Preview) Render(st Settings, beforeCrop bool) (*raster.Raster, int, error) {
	if err := st.Check(p.Info.Width, p.Info.Height); err != nil {
		return nil, 0, err
	}
	return p.env.Render(p.Img, st, p.Info, beforeCrop)
}
