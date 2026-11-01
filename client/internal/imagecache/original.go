package imagecache

import (
	"context"
	"fmt"
)

// 修图（M12-2，internal/shell 的 imageedit.go）取原图：和取图地址、切块一样只认来源记录，先查缓存，没有就用记录里的
// 预签名 URL 下载（同一张的并发请求共用一次下载），校验大小和 sha256。

// OriginalError 是取原图失败：Status、Code 同取图地址（422 too_large；502 upstream、integrity；503 unavailable；
// 500 io），Message 是给人看的说明。
type OriginalError struct {
	Status  int
	Code    string
	Message string
}

func (e *OriginalError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Original 是取到的原图：本机文件（缓存里的，或没存进缓存的临时文件）。用完调 Release（临时文件在最后一个使用者用完
// 后删掉）。
type Original struct {
	Path    string
	Source  Source
	Hit     bool
	Release func()
}

// Known：这个快照在来源记录里，而且有原图地址。
func (s *Service) Known(fileID, snapshotID string) bool {
	fid, ok1 := normUUID(fileID)
	sid, ok2 := normUUID(snapshotID)
	if !ok1 || !ok2 {
		return false
	}
	src, ok := s.lookup(fid, sid)
	return ok && src.OriginalURL != ""
}

// FetchOriginal 取一个快照的原图。不在来源记录里（或没有原图地址）时 ok 为 false。ctx 先取消时返回 ctx 的错误
// （下载照常做完，存进缓存）。
func (s *Service) FetchOriginal(ctx context.Context, fileID, snapshotID string) (o *Original, ok bool, err error) {
	fid, ok1 := normUUID(fileID)
	sid, ok2 := normUUID(snapshotID)
	if !ok1 || !ok2 {
		return nil, false, nil
	}
	src, found := s.lookup(fid, sid)
	if !found || src.OriginalURL == "" {
		return nil, false, nil
	}
	path, release, hit, herr := s.original(ctx, src)
	s.count(hit)
	if herr != nil {
		if herr.status >= 500 {
			s.c.errors.Add(1)
		}
		return nil, true, &OriginalError{Status: herr.status, Code: herr.code, Message: herr.message}
	}
	if path == "" {
		return nil, true, ctx.Err()
	}
	return &Original{Path: path, Source: src, Hit: hit, Release: release}, true, nil
}
