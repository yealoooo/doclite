package upload

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"doclite/imaging/cover"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/membudget"
)

// 封面的情况（队列项的 cover_status、重扫结果的 cover.status）。
const (
	CoverIncluded     = "included"
	CoverNotGenerated = "not_generated"
	CoverRejected     = "rejected"
)

// Cover 是生成封面的结果。Data 为 nil 表示没生成，Reason 是原因（给人看）。
type Cover struct {
	Data   []byte
	Reason string
	MS     int64
}

// coverSlot：同时只生成一张封面（解码大图的内存峰值只有一份）。内存预算管的是各处加起来不超过上限，不管个数：没有它时上传队列的
// 两组、重扫件、图像处理页的一屏缩略图会在预算内同时解几张大图，抢走切块、修图的预算和 CPU。
var coverSlot = make(chan struct{}, 1)

var errCoverCanceled = errors.New("已取消，没有生成封面")

// MakeCover 给本机图片生成封面（规格和编码在 imaging/cover：长边 400 的 JPEG，≤ 256 KiB）。生成不了（格式解不了、超过内存上限、文件读不了、ctx 取消了）时 Data 为 nil，
// 不报错：封面可以缺，不能因封面丢页。整张解码的内存按 imgdecode 的 DecodeMemory 估，占 mem（和切块、修图共用进程的
// 那一个预算）：单张超过预算的不生成，预算不够时等别的解码做完。
func MakeCover(ctx context.Context, mem *membudget.Budget, path string) Cover {
	return MakeThumb(ctx, mem, path, cover.LongEdge)
}

// MakeThumb 同 [MakeCover]，长边是 longEdge（本机图片的缩略图，长边 360）。
func MakeThumb(ctx context.Context, mem *membudget.Budget, path string, longEdge int) Cover {
	started := time.Now()
	data, err := makeCover(ctx, mem, path, longEdge)
	ms := time.Since(started).Milliseconds()
	if err != nil {
		return Cover{Reason: err.Error(), MS: ms}
	}
	return Cover{Data: data, MS: ms}
}

func makeCover(ctx context.Context, mem *membudget.Budget, path string, longEdge int) (data []byte, err error) {
	defer func() {
		// 编码器碰到意外时不应该把壳带崩（解码的 panic 由 imgdecode 兜住）。
		if r := recover(); r != nil {
			data, err = nil, fmt.Errorf("生成封面出错：%v", r)
		}
	}()
	src, err := imgdecode.Open(path, imagehdr.DefaultMaxPixels)
	if err != nil {
		return nil, err
	}
	need := src.DecodeMemory()
	if need > mem.Limit() {
		sw, sh := src.Info.StoredSize()
		return nil, fmt.Errorf("图片太大（%d×%d），整张解码约要 %d MB，超过生成封面的内存上限 %d MB", sw, sh, need>>20,
			mem.Limit()>>20)
	}
	select {
	case coverSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, errCoverCanceled
	}
	defer func() { <-coverSlot }()
	if mem.Acquire(ctx, need) != nil {
		return nil, errCoverCanceled
	}
	defer mem.Release(need)
	img, err := src.Decode(ctx)
	if err != nil {
		return nil, err
	}
	data, err = cover.EncodeLongEdge(img, src.Info.Orientation, longEdge)
	if need > 64<<20 {
		// 整张解码占的内存尽快还给系统（壳是常驻的；img 之后不再用）。
		debug.FreeOSMemory()
	}
	return data, err
}
