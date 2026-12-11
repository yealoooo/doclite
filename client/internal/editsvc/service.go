// Package editsvc 是客户端的修图服务（requirements 5.12；约定见 client/BRIDGE.md 的"修图""图像处理的操作""批量处理"
// "版本对比"）。M31 起图像处理（预览、生成、自动检测）都在服务端，这里只发请求、留结果：单页预览（preview.go）、按操作列表预览和
// 保存（ops.go）、服务端的能力（models.go）、这一组本机图片和输出文件夹（local.go）、批量处理（batch.go，执行器在
// internal/editbatch）、版本对比（versions.go，在本机比两版的图）。
//
// 依赖都由调用方传进来（[Config]）：带会话的 server 客户端、本机图片缓存、内存预算、发事件的函数。
// 不依赖 Wails：桥命令在 internal/shell 里接上（参数解出来交给这里，结果原样交回），devshell 直接用它。失败时的错误都是
// 给页面的 *bridge.Error（kind、code、message）。
package editsvc

import (
	"log/slog"
	"path/filepath"

	"doclite/client/internal/editbatch"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// Config 是修图服务的依赖。
type Config struct {
	// DataDir 是数据目录（批次记录在它下面的 imageedit/batches）。
	DataDir string
	Log     *slog.Logger
	// API 带会话发请求给 server（和页面共用会话）。
	API *serverapi.Client
	// Images 取原图、切块（版本对比用；只认来源记录）。
	Images *imagecache.Service
	// Memory 是进程共用的内存预算（缩略图、版本对比）。
	Memory *membudget.Budget
	// Emit 发事件给页面（imageedit:batch、imageedit:progress、imageops:drop；可为 nil），可能在别的协程里调用。
	Emit func(name string, data any)
}

// Service 是修图服务。可以并发用。
type Service struct {
	log    *slog.Logger
	api    *serverapi.Client
	images *imagecache.Service
	memory *membudget.Budget
	// env 读本机图片的文件头、版本对比时解码（不装模型：像素上限同上传，内存预算是 memory）。
	env  *imageedit.Env
	emit func(name string, data any)

	// batch 是批量处理的执行器；记录目录建不了时为 nil，batchErr 是原因。
	batch    *editbatch.Executor
	batchErr error
	// edit 是预览（服务端回的预览图留几张）；ops 是这一组本机图片、输出文件夹、版本差异的缓存和保存。
	edit *editState
	ops  *opsState
}

// New 建修图服务和批量处理的执行器（读出批次记录）。执行器建不了时服务照常能用，批量的命令报"批量修图不可用"。
func New(cfg Config) *Service {
	s := &Service{log: cfg.Log, api: cfg.API, images: cfg.Images, memory: cfg.Memory, emit: cfg.Emit,
		env:  imageedit.NewEnv(imageedit.EnvConfig{Memory: cfg.Memory, MaxPixels: imagehdr.DefaultMaxPixels}),
		edit: &editState{},
		ops: &opsState{local: map[string]*localImage{},
			dirs: map[string]string{}},
	}
	if s.emit == nil {
		s.emit = func(string, any) {}
	}
	s.batch, s.batchErr = editbatch.New(editbatch.Config{
		Dir: batchesDir(cfg.DataDir), Log: s.log, API: s.api, Images: s.images, Server: s.api.Server,
		Memory: s.memory,
		Emit:   func(ev editbatch.Event) { s.emit("imageedit:batch", ev) },
	})
	if s.batchErr != nil {
		s.log.Error("批量修图的记录目录用不了", "err", s.batchErr)
	}
	return s
}

// batchesDir 是批次记录的目录。
func batchesDir(dataDir string) string { return filepath.Join(dataDir, "imageedit", "batches") }

// Shutdown：退出时暂停正在跑的一批、写好记录。
func (s *Service) Shutdown() {
	if s.batch != nil {
		s.batch.Shutdown()
	}
}

// ServerChanged：换了服务器地址。正在跑的一批暂停；这一组本机图片、算过的版本差异是原来那个服务器的，清掉。
func (s *Service) ServerChanged(server string) {
	if s.batch != nil {
		s.batch.ServerChanged(server)
	}
	s.ops.clearLocal()
	s.ops.diffs.clear()
}

// LoggedOut：退出登录，见 [Service.endSession]。
func (s *Service) LoggedOut() { s.endSession() }

// LoggedIn：登录成功，userID 是登录的用户。换了用户（和上次登录成功的不一样）时同 [Service.endSession]；同一个用户会话过期后
// 重新登录不算：暂停着的批可以继续。
func (s *Service) LoggedIn(userID string) {
	o := s.ops
	o.mu.Lock()
	changed := o.userID != "" && userID != o.userID
	o.userID = userID
	o.mu.Unlock()
	if changed {
		s.endSession()
	}
}

// endSession：退出登录、换了用户。这一组本机图片、选过的输出文件夹、算过的版本差异都清掉，不存盘的批取消并丢弃。
func (s *Service) endSession() {
	o := s.ops
	o.clearLocal()
	o.diffs.clear()
	o.mu.Lock()
	o.dirs, o.dirOrder = map[string]string{}, nil
	o.mu.Unlock()
	if s.batch != nil {
		s.batch.DropVolatile()
	}
}
