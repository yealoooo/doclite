package imageops

import (
	"context"
	"errors"
	"image"
	"slices"

	"doclite/imaging/cover"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
)

// 按操作列表从原图生成（服务端的处理接口 POST imaging/process，M19-5；以后 M20 的处理流程也走它；requirements 5.14，
// docs/design-models-ocr.md 5.5）。做法同客户端的批量处理（client/internal/imagebatch 的 generateAndDeliver）：
// [Prelim] 定初始参数（输出格式、内存预算按它）→ imageedit.Env.Generate：解码、转正，在预览的缩小图上 [Compose]（Prepare）→
// 全尺寸生成、编码（格式、ICC、EXIF、DPI 同客户端保存）。差别：
//   - 带【手动】的操作都生效（manual = true，同客户端单页编辑）；
//   - 自动类的这张图自己测，检测器是缩小图的 Preview.Detector()（不缓存）；印章、照片用 Env 的版面检测器；
//   - 模型用不了时那一步记 unavailable、照常出图（见 [NewJob]）。
//
// 调用方先 [NewJob]（读文件头、定初始参数），按 [Job.Need] 占好自己的内存预算，再 [Job.Run]。合成时要版面检测（找印章、照片，
// [Job.NeedsLayout]）的，调用方可以先只按读预览的内存（[Job.PreviewNeed]）读缩小图（[imageedit.Env.LoadWorkPreview] 按 [Job.Initial]），
// [Job.PreDetect] 在它上面把检测做完，再按 Need 占整张的预算 Run：等版面模型（一次跑一个）时不占着整张的预约（M21-3 审查）。

// Job 是一次"按操作列表从原图生成"。不并发用。
type Job struct {
	env  *imageedit.Env
	path string
	src  *imageedit.Source
	cur  imageedit.Settings
	ops  []Op
	// noText 不为空时文字增强做不了（原因）：合成时跳过文字增强的操作（当作没有这一步），结果记 unavailable。
	noText string
	// initial 是 Generate 的初始参数（[Prelim]，跳过的操作不算）；need 是 [NewJob] 时按它算的、Generate 占的内存预算（重做时
	// 不变，见 [Job.Need]）。
	initial imageedit.Settings
	need    int64
	// memo 是 [Job.PreDetect] 记下的检测结果（没做过为 nil）。
	memo *memoDetector
	// cover：生成时顺带出封面（[Job.WithCover]）。
	cover bool
}

// Processed 是 [Job.Run] 的结果：生成的图（Product.Data，Settings 是合成后的参数，可以直接当 edit_ops 的 settings 存）和每个
// 操作的结果（和 ops 一一对应；binarize 的 Value 是阈值，自动时是整页一个阈值的等价值）。
type Processed struct {
	*imageedit.Product
	Results []Result
	// Cover 是从生成的图做的封面（cover.Encode；[Job.WithCover] 了才有）；做不了时为 nil，CoverErr 是原因（封面可以缺）。
	Cover    []byte
	CoverErr error
}

// NewJob 读 path 这张原图的文件头（像素上限同 Env）、定初始参数：cur 是它现在的参数（ParseSettings 过的；从原图开始时是零值），
// ops 是要做的操作（[Parse] 过的）。错误同 imageedit.Env.Open。
//
// 模型用不了时：
//   - 文字增强要文字检测模型（Env 的 Models）：原图不是 1 位黑白、ops 里有文字增强、模型用不了（[imageedit.Env.TextEnhanceAvailable]）
//     → 文字增强的操作（含框选的，M22-3）跳过（合成时当作没有这一步：不写进参数、不为它找印章），结果记 unavailable、原因同生成时的
//     model_unavailable；生成时模型才出错（"没有跑出结果"）也这样，去掉它重做一次（[Job.Run]）。cur 里本来就有文字增强（含 areas 的）时
//     生不成图：模型用不了（没装、加载不了）的 NewJob 就报 imageedit 的 model_unavailable（不用先占内存、解码、找印章），生成时
//     才出错的 [Job.Run] 报；
//   - 印章增强要 Env 的版面检测器（只在合成时找，[Compose]）：测不了时记 unavailable（M19-3）；背景白化、二值化的照片框也由它找，测不了
//     照常白化、二值化（M21-3、M21-4）；
//   - 自动摆正、纠斜、去黑边用模型更准，用不了时用规则法（同客户端），照常 applied / nothing；去装订孔、展平书页、去书脊阴影、
//     去噪点、背景白化、锐化等不用模型。
func NewJob(env *imageedit.Env, path string, cur imageedit.Settings, ops []Op) (*Job, error) {
	src, err := env.Open(path)
	if err != nil {
		return nil, err
	}
	j := &Job{env: env, path: path, src: src, cur: cur, ops: ops}
	if src.Info.ColorMode != imagehdr.ColorBW && (curText(cur) || slices.ContainsFunc(ops, isTextEnhance)) {
		if ok, reason := env.TextEnhanceAvailable(); !ok {
			if curText(cur) {
				return nil, &imageedit.Error{Code: imageedit.CodeModelUnavailable, Msg: reason}
			}
			j.noText = reason
		}
	}
	j.plan()
	j.need = j.src.GenerateEstimate(j.initial, true)
	return j, nil
}

func isTextEnhance(op Op) bool { return op.Type == TypeTextEnhance }

// curText：参数里开着文字增强（整页的，或局部处理的框，M22-3）。
func curText(st imageedit.Settings) bool {
	return st.TextEnhance != nil || st.Areas != nil && len(st.Areas.TextEnhance) > 0
}

// plan 按要做的操作（跳过的不算）定初始参数。
func (j *Job) plan() {
	ops := j.ops
	if j.noText != "" {
		ops = slices.DeleteFunc(slices.Clone(ops), isTextEnhance)
	}
	j.initial = Prelim(j.cur, ops)
}

// skip 是合成时跳过的操作：文字增强做不了时的文字增强（结果 unavailable）。带【手动】的操作都做（同单页编辑）。
func (j *Job) skip(op Op) (Result, bool) {
	return Result{Status: StatusUnavailable, Reason: j.noText}, j.noText != "" && isTextEnhance(op)
}

// Info 是原图的文件头（宽高是转正后的）。
func (j *Job) Info() imagehdr.Info { return j.src.Info }

// Initial 是生成的初始参数（[Prelim]）：[Job.PreDetect] 用的缩小图要按它读（[imageedit.Env.LoadWorkPreview]）。
func (j *Job) Initial() imageedit.Settings { return j.initial }

// NeedsLayout：合成时可能要版面检测（找印章：彩色原图、起点没有 seals、有印章增强、做得了的文字增强（含框选的）或改章框的；找照片：
// 不是 1 位黑白、起点没有 photos、有背景白化、二值化或改照片框的，M22-3）。宁可多说：说了要而合成时没用上，只是多读一次缩小图。
func (j *Job) NeedsLayout() bool {
	mode := j.src.Info.ColorMode
	has := func(typ string) bool {
		return slices.ContainsFunc(j.ops, func(op Op) bool { return op.Type == typ })
	}
	seals := mode == imagehdr.ColorColor && j.cur.Seals == nil &&
		(has(TypeSeal) || has(TypeTextEnhance) && j.noText == "" || has(TypeSealBoxes))
	photos := mode != imagehdr.ColorBW && j.cur.Photos == nil && (has(TypeWhiten) || has(TypeBinarize) || has(TypePhotoBoxes))
	return seals || photos
}

// PreviewNeed 是 [Job.PreDetect] 这一段占的内存（字节）：按 [Job.Initial] 读缩小图（[imageedit.Env.LoadWorkPreview]）的峰值，加上
// 在缩小图上做检测另占的 imageedit.PreviewWorkExtra。两段不同时，但小图读图的峰值比检测要的还小，分开算会少占，所以按和算（偏多）；
// 不超过整张生成的 [Job.Need]（它已经包括读图和同样的检测）。读完调用方把预约减到缩小图加 PreviewWorkExtra。
func (j *Job) PreviewNeed() int64 {
	return min(j.need, j.src.WorkPreviewEstimate(j.initial)+imageedit.PreviewWorkExtra)
}

// PreDetect 在 pv（按 [Job.Initial] 读的缩小图，和生成时交给合成的逐像素一样）上先合成一遍，把一路上的自动检测（版面检测、摆正、
// 纠斜……）的结果记下来；[Job.Run] 合成时直接用记下的（结果和直接检测一样），不再等版面模型。合成出错的不管（Run 时照样报）。
func (j *Job) PreDetect(pv *imageedit.Preview) {
	m := &memoDetector{d: pv.Detector()}
	_, _, _ = composeSkip(j.cur, j.ops, pv.Info.Width, pv.Info.Height, pv.Info.ColorMode, m, j.skip)
	m.d = nil // 缩小图用完就不再引用
	j.memo = m
}

// WithCover 让 [Job.Run] 顺带从生成的图（转正后的，编码之前）做封面（服务端的处理流程，M20-2：存新版本要封面），结果在
// [Processed.Cover]。封面只占几百 KB，不另算内存预算。
func (j *Job) WithCover() { j.cover = true }

// Need 是 [Job.Run] 占 Env 的内存预算用的数（字节；就是 Generate 自己占的那个）：调用方另有预算时先按它占好。总是 [NewJob] 时算的
// 那个数：[Job.Run] 去掉文字增强重做时 Generate 占的只会更少（不再算文字增强的那份）。
func (j *Job) Need() int64 { return j.need }

// Run 生成。错误：参数不对（cur 的框出了图）是 imageedit 的 invalid_settings；合成出错（手画的框出了图、交集为空、擦除框太多）
// 是 [*Error]；cur 里有文字增强而模型用不了是 model_unavailable；ctx 结束是 canceled（解码、转正时随时停；合成之前、之后各查
// 一次——合成里的自动检测、找印章和之后的生成、编码中途不停）；其余同 imageedit.Env.Generate。
func (j *Job) Run(ctx context.Context) (*Processed, error) {
	p, err := j.generate(ctx)
	var ie *imageedit.Error
	if err != nil && errors.As(err, &ie) && ie.Code == imageedit.CodeModelUnavailable && j.noText == "" &&
		!curText(j.cur) && slices.ContainsFunc(j.ops, isTextEnhance) {
		// 模型说能用、生成时才出错：去掉文字增强重做一次。
		j.noText = ie.Msg
		j.plan()
		p, err = j.generate(ctx)
	}
	return p, err
}

func (j *Job) generate(ctx context.Context) (*Processed, error) {
	var results []Result
	canceled := func() error {
		if ctx.Err() != nil {
			return &imageedit.Error{Code: imageedit.CodeCanceled, Msg: "已取消或超时"}
		}
		return nil
	}
	prepare := func(pv *imageedit.Preview) (imageedit.Settings, error) {
		if err := canceled(); err != nil {
			return imageedit.Settings{}, err
		}
		var d imageedit.Detector = pv.Detector()
		if j.memo != nil {
			j.memo.d, d = d, j.memo
		}
		st, res, err := composeSkip(j.cur, j.ops, pv.Info.Width, pv.Info.Height, pv.Info.ColorMode, d, j.skip)
		if j.memo != nil {
			j.memo.d = nil
		}
		if err != nil {
			return imageedit.Settings{}, err
		}
		if err := canceled(); err != nil {
			return imageedit.Settings{}, err
		}
		results = res
		return st, nil
	}
	opt := imageedit.GenerateOptions{Prepare: prepare}
	var thumb []byte
	var thumbErr error
	if j.cover {
		opt.Cover = func(img image.Image) { thumb, thumbErr = cover.Encode(img, 1) }
	}
	p, err := j.env.Generate(ctx, j.path, j.initial, opt)
	if err != nil {
		return nil, err
	}
	// binarize 的 value 是阈值（同客户端的预览；这里是全尺寸上算的；自动时是整页一个阈值的等价值，实际按局部定，M21-4）。
	if p.Settings.Binarize != nil {
		for i, op := range j.ops {
			if op.Type == TypeBinarize {
				v := float64(p.Threshold)
				results[i].Value = &v
			}
		}
	}
	return &Processed{Product: p, Results: results, Cover: thumb, CoverErr: thumbErr}, nil
}
