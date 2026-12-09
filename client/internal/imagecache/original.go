package imagecache

import "context"

// 修图（internal/editsvc）取原图：和取图地址、切块一样只认来源记录，先查缓存，没有就用记录里的
// 预签名 URL 下载（同一张的并发请求共用一次下载），校验大小和 sha256。

// Original 是取到的原图：本机文件（缓存里的，或没存进缓存的临时文件）。用完调 Release（临时文件在最后一个使用者用完
// 后删掉）。
type Original struct {
	Path    string
	Release func()
}

// Known：这个快照在来源记录里，而且有原图地址。
func (s *Service) Known(fileID, snapshotID string) bool {
	_, ok := s.originalSource(fileID, snapshotID)
	return ok
}

// originalSource 是一个快照的来源记录：id 不是 UUID、不在来源记录里、没有原图地址时 ok 为 false。
func (s *Service) originalSource(fileID, snapshotID string) (Source, bool) {
	fid, ok1 := normUUID(fileID)
	sid, ok2 := normUUID(snapshotID)
	if !ok1 || !ok2 {
		return Source{}, false
	}
	src, ok := s.lookup(fid, sid)
	return src, ok && src.OriginalURL != ""
}

// FetchOriginal 取一个快照的原图。不在来源记录里（或没有原图地址）时 ok 为 false。ctx 先取消时返回 ctx 的错误
// （下载照常做完，存进缓存）。
func (s *Service) FetchOriginal(ctx context.Context, fileID, snapshotID string) (o *Original, ok bool, err error) {
	src, found := s.originalSource(fileID, snapshotID)
	if !found {
		return nil, false, nil
	}
	path, release, hit, herr := s.original(ctx, src)
	s.count(hit)
	if herr != nil {
		if herr.Status >= 500 {
			s.c.errors.Add(1)
		}
		return nil, true, herr
	}
	if path == "" {
		return nil, true, ctx.Err()
	}
	return &Original{Path: path, Release: release}, true, nil
}
