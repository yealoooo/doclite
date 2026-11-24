package imageedit

// 版面检测（M19-3 找印章，M21-3 加了找照片）：调用方给的 [LayoutDetector]（服务端是版面模型，客户端带会话调服务端的检测接口）
// 在预览的缩小图上找印章、照片，框换回原图转正后的全尺寸坐标（settings.seals、settings.photos 的坐标系）。同一张图上要找的几样
// 一次找完：服务端只跑一次版面模型，客户端只发一个请求。

// LayoutDetector 找版面上的印章、照片：调用方建 [Env] 时给（服务端用版面模型，客户端带会话调服务端的检测接口；可为 nil：不找，
// 印章增强照 M18 按颜色、背景白化照旧）。它是单独的接口，不放进 [Models]（那是本机的模型）。实现可以并发调用。
type LayoutDetector interface {
	// DetectLayout 在 img 上找 want 里的几样。img 是预览的缩小图（长边不超过 PreviewLongEdge）按这一页的 settings.rotate 转过、
	// 没纠斜的图（检测接口是只按文件里的方向转正的预览），是共用的，不能改。问了的每样各给一个结果：框是 img 的像素、带分数
	// （顺序不限）；测不了（模型用不了、连不上服务端……）时 OK 为 false，Reason 是给人看的原因（中文、不带路径）。没有时 OK 为
	// true、没有框。没问的是零值。
	DetectLayout(img *Raster, want LayoutWant) LayoutFound
}

// LayoutWant 是要找哪几样。
type LayoutWant struct {
	Seals  bool // 印章（印章增强、文字增强用）
	Photos bool // 照片（背景白化、去噪点用，M21-3）
}

// LayoutFound 是 [LayoutDetector.DetectLayout] 的结果。
type LayoutFound struct {
	Seals, Photos FoundSet
}

// FoundSet 是一样东西的检测结果（见 [LayoutDetector.DetectLayout]）。
type FoundSet struct {
	OK     bool
	Reason string
	Boxes  []FoundBox
}

// LayoutResult 是 [Detector.DetectLayout] 的结果：问了的每样各一个（没问的是零值，Status 为空）。
type LayoutResult struct {
	Seals  SealResult
	Photos PhotoResult
}

// PhotoResult 是照片的检测结果：写法同 [SealResult]（Boxes 是照片框，最多 MaxPhotos 个，可以直接当 settings.photos）。
type PhotoResult = SealResult

// DetectLayout 在缩小图按 deg 转过、没纠斜的图上用 [Env] 的版面检测器找 want 里的几样（一次找完），框换回原图转正后的全尺寸坐标
// （[sealsToOriginal]；印章留分数高的 MaxSeals 个，照片 MaxPhotos 个）。没给检测器时问了的都是 SealsNoDetector，测不了的是
// SealsUnavailable（带原因）。
func (d *previewDetector) DetectLayout(deg int, want LayoutWant) LayoutResult {
	var out LayoutResult
	ld := d.p.env.layout
	switch {
	case !want.Seals && !want.Photos:
		return out
	case ld == nil:
		if want.Seals {
			out.Seals.Status = SealsNoDetector
		}
		if want.Photos {
			out.Photos.Status = SealsNoDetector
		}
		return out
	}
	img, _ := d.geometry(deg, 0, nil, false)
	found := ld.DetectLayout(img, want)
	result := func(f FoundSet, limit int, what string) SealResult {
		if !f.OK {
			reason := f.Reason
			if reason == "" {
				reason = what + "检测没有给出结果"
			}
			return SealResult{Status: SealsUnavailable, Reason: reason}
		}
		return SealResult{Status: SealsDetected,
			Boxes: sealsToOriginal(f.Boxes, deg, d.p.Img.W, d.p.Img.H, d.p.Info.Width, d.p.Info.Height, limit)}
	}
	if want.Seals {
		out.Seals = result(found.Seals, MaxSeals, "印章")
	}
	if want.Photos {
		out.Photos = result(found.Photos, MaxPhotos, "照片")
	}
	return out
}

// ---- 检测接口：印章、照片在哪（M19-4、M21-3） ----

// BoxDetection 是检测接口里一样东西（印章或照片）的结果（[Preview.DetectLayout]）。
type BoxDetection struct {
	// Status 同 [SealResult.Status]：SealsNoDetector、SealsUnavailable 或 SealsDetected。
	Status string
	// Items：SealsDetected 时找到的框和分数，分数高的在前，印章最多 MaxSeals 个、照片最多 MaxPhotos 个；没有时是空的（不是 nil）。
	Items []ScoredBox
	// Reason：SealsUnavailable 时给人看的原因。
	Reason string
}

// LayoutDetection 是 [Preview.DetectLayout] 的结果：问了的才有。
type LayoutDetection struct {
	Seals, Photos *BoxDetection
}

// DetectLayout 用 [Env] 的版面检测器在这张预览图上找 want 里的几样（服务端的检测接口用，M19-4、M21-3；一次找完）：图只按文件里的
// 方向转正（不再按参数转），框换回原图转正后的全尺寸坐标、带分数（换算、取前几个同合成时的 [Detector.DetectLayout]）。没给检测器
// 时问了的都是 SealsNoDetector，测不了的是 SealsUnavailable（带原因）。
func (p *Preview) DetectLayout(want LayoutWant) LayoutDetection {
	var out LayoutDetection
	if !want.Seals && !want.Photos {
		return out
	}
	var found LayoutFound
	ld := p.env.layout
	if ld != nil {
		found = ld.DetectLayout(p.Img, want)
	}
	result := func(f FoundSet, limit int, what string) *BoxDetection {
		switch {
		case ld == nil:
			return &BoxDetection{Status: SealsNoDetector}
		case !f.OK:
			reason := f.Reason
			if reason == "" {
				reason = what + "检测没有给出结果"
			}
			return &BoxDetection{Status: SealsUnavailable, Reason: reason}
		}
		return &BoxDetection{Status: SealsDetected,
			Items: scoredSealsToOriginal(f.Boxes, 0, p.Img.W, p.Img.H, p.Info.Width, p.Info.Height, limit)}
	}
	if want.Seals {
		out.Seals = result(found.Seals, MaxSeals, "印章")
	}
	if want.Photos {
		out.Photos = result(found.Photos, MaxPhotos, "照片")
	}
	return out
}
