package shell

import (
	"context"
	"strings"

	"doclite/client/internal/appdata"
	"doclite/client/internal/bridge"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
)

// 取图协议、本机图片缓存、大图切块（实现在 internal/imagecache、internal/tiles）在壳里的接线（切块和封面、修图共用
// s.memory 的内存预算）：
//   - 取图挂在资产服务器上（imagecache.Prefix，和页面同源，见 assets.go）；
//   - 会话代理的每个响应交给缓存记来源（batch、snapshots；登录、退出、换服务器清空）；
//   - 命令 cache_stats、cache_clear、cache_set_limit、prepare_tiles。

// openImages 打开缓存、接上会话代理（会话代理的每个响应交给缓存记来源）。
func (s *Shell) openImages() {
	s.images = imagecache.New(imagecache.Config{
		Dir:    appdata.ImageCacheDir(s.cfg.DataDir),
		Log:    s.log,
		Server: s.proxy.Server,
		Memory: s.memory,
	})
	s.proxy.Observe(func(req *proxy.Request, status int, body []byte) {
		s.images.Observe(s.proxy.Server(), req.Method, req.Path, status, body)
	})
}

// registerImageCommands 登记缓存和切块的命令。
func (s *Shell) registerImageCommands(c commands) {
	handle(c, "cache_stats", func(context.Context, noArgs) (any, error) { return s.images.Stats(), nil })

	handle(c, "cache_clear", func(_ context.Context, a struct {
		ProjectID *string `json:"projectId"`
	}) (any, error) {
		pid := ""
		if a.ProjectID != nil {
			pid = strings.ToLower(strings.TrimSpace(*a.ProjectID))
			if !imagecache.IsUUID(pid) {
				return nil, bridge.InvalidRequest("projectId 不是项目 id")
			}
		}
		return s.images.Clear(pid), nil
	})

	handle(c, "cache_set_limit", func(_ context.Context, a struct {
		LimitBytes *int64 `json:"limitBytes"`
	}) (any, error) {
		if a.LimitBytes == nil || *a.LimitBytes < imagecache.MinLimit || *a.LimitBytes > imagecache.MaxLimit {
			return nil, bridge.InvalidRequest("上限要在 100 MB 到 1 TB 之间")
		}
		if !s.images.SetLimit(*a.LimitBytes) {
			return nil, bridge.Internal("本机图片缓存不可用，改不了上限")
		}
		return s.images.Stats(), nil
	})

	handle(c, "prepare_tiles", func(_ context.Context, a struct {
		FileID     string `json:"fileId"`
		SnapshotID string `json:"snapshotId"`
	}) (any, error) {
		res, ok := s.images.PrepareTiles(a.FileID, a.SnapshotID)
		if !ok {
			return nil, bridge.InvalidRequest("这张图不在客户端的来源记录里（图片信息要先经 batch 或 snapshots 接口取得）")
		}
		return res, nil
	})
}
