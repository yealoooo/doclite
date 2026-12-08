package imageedit

import (
	"context"
	"runtime/debug"

	"doclite/imaging/imgdecode"
	"doclite/imaging/raster"
)

// ScaledMemory 是 [Source.LoadScaled] 读这张图、缩到 tw×th 时内存峰值的估算（字节，就是它占 [Env] 的内存预算用的数）：解码（同
// imgdecode 的 DecodeMemory）+ 转正成灰度（×2）+ 余量，缩小时和边长成正比的缓冲超出余量的另加。
func (s *Source) ScaledMemory(tw, th int) int64 {
	px := min(int64(s.Info.Width)*int64(s.Info.Height), 1<<40)
	return s.src.DecodeMemory() + 2*px + 16<<20 +
		imgdecode.BeyondSlack(2*downscaleBuffersTo(s.Info.Width, s.Info.Height, 1, tw, th))
}

// LoadScaled 整张解码、转正成灰度、缩到 tw×th（不放大）：按面积取平均的一张（img）和每个像素取覆盖区域里最暗的一张（dark；
// 不用缩小时两张都是解码出来的图）。占内存预算（[Source.ScaledMemory]；超过整个预算的报 too_large）。比差异用（imaging/versions）。
func (s *Source) LoadScaled(ctx context.Context, tw, th int) (img, dark *raster.Raster, err error) {
	need := s.ScaledMemory(tw, th)
	if err := s.acquire(ctx, need); err != nil {
		return nil, nil, err
	}
	defer s.release(need)
	big := need > bigImage
	if big {
		defer debug.FreeOSMemory()
	}
	r, err := s.decode(ctx, 1, big)
	if err != nil {
		return nil, nil, err
	}
	tw, th = min(tw, r.W), min(th, r.H)
	return raster.Downscale(r, tw, th), raster.DownscaleDarkest(r, tw, th), nil
}
