// Package editsvc 是客户端的修图服务（requirements 5.12、第 6 节"修图引擎"；约定见 client/BRIDGE.md 的"修图"
// "图像处理的操作""批量处理""版本对比"）：单页预览（preview.go）、按操作列表预览和保存（ops.go、save.go）、这一组本机图片和
// 输出文件夹（local.go）、批量处理（batch.go，执行器在 internal/editbatch）、版本对比（versions.go）。
//
// 依赖都由调用方传进来（[Config]）：带会话的 server 客户端、本机图片缓存、修图引擎的环境、模型、版面检测器、发事件的函数。
// 不依赖 Wails：桥命令在 internal/shell 里接上（参数解出来交给这里，结果原样交回），devshell 直接用它。失败时的错误都是
// 给页面的 *bridge.Error（kind、code、message）。
package editsvc

import (
	"log/slog"
	"path/filepath"

	"doclite/client/internal/detectcache"
	"doclite/client/internal/editbatch"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/serverapi"
	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// Config 是修图服务的依赖。
type Config struct {
	// DataDir 是数据目录（批次记录在它下面的 imageedit/batches）。
	DataDir string
	Log     *slog.Logger
	// API 带会话发 snapshots、edit、restore、上传新文件（和页面共用会话）。
	API *serverapi.Client
	// Images 取原图、切块（只认来源记录）。
	Images *imagecache.Service
	// Memory 是进程共用的内存预算（缩略图、版本对比；Env 里也是它）。
	Memory *membudget.Budget
	// Env 是修图引擎的环境（模型、版面检测器、内存预算、像素上限）。
	Env *imageedit.Env
	// Models 是修图用的模型（imageops_models；可为 nil：这个客户端没有装模型）。
	Models *docmodel.Models
	// Layout 是版面检测器（找印章、照片；可为 nil）。
	Layout *layoutdetect.Remote
	// Emit 发事件给页面（imageedit:batch、imageedit:progress、imageops:drop；可为 nil），可能在别的协程里调用。
	Emit func(name string, data any)
}

// Service 是修图服务。可以并发用。
type Service struct {
	log    *slog.Logger
	api    *serverapi.Client
	images *imagecache.Service
	memory *membudget.Budget
	env    *imageedit.Env
	models *docmodel.Models
	layout *layoutdetect.Remote
	emit   func(name string, data any)

	// batch 是批量处理的执行器；记录目录建不了时为 nil，batchErr 是原因。
	batch    *editbatch.Executor
	batchErr error
	// edit 是预览用的缩小图、预览图和保存；ops 是这一组本机图片、输出文件夹、读到的当前版本、检测结果和版本差异的缓存。
	edit *editState
	ops  *opsState
}

// detectSources：检测结果留最近几个来源的。
const detectSources = 64

// New 建修图服务和批量处理的执行器（读出批次记录）。执行器建不了时服务照常能用，批量的命令报"批量修图不可用"。
func New(cfg Config) *Service {
	s := &Service{log: cfg.Log, api: cfg.API, images: cfg.Images, memory: cfg.Memory, env: cfg.Env, models: cfg.Models,
		layout: cfg.Layout, emit: cfg.Emit,
		edit: &editState{flights: map[string]*editFlight{}},
		ops: &opsState{detect: detectcache.NewCache(detectSources), local: map[string]*localImage{},
			dirs: map[string]string{}},
	}
	if s.emit == nil {
		s.emit = func(string, any) {}
	}
	if s.layout != nil {
		s.ops.detect.SetLocal(layoutdetect.ReasonLocal, layoutdetect.ReasonLocalPhotos) // 本机图片不连服务端找印章、照片
	}
	s.batch, s.batchErr = editbatch.New(editbatch.Config{
		Dir: batchesDir(cfg.DataDir), Log: s.log, API: s.api, Images: s.images, Server: s.api.Server,
		Detect: s.ops.detect, Changed: s.ops.forgetCurrent, Env: s.env,
		Emit: func(ev editbatch.Event) { s.emit("imageedit:batch", ev) },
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

// ServerChanged：换了服务器地址。正在跑的一批（属于原来的服务器）暂停；这一组本机图片、读到的当前版本、算过的版本差异、
// 记着的"这一页测不了印章、照片"、服务端能不能找印章照片的记录都是原来那个服务器的，清掉。
func (s *Service) ServerChanged(server string) {
	if s.batch != nil {
		s.batch.ServerChanged(server)
	}
	s.ops.clearLocal()
	s.ops.forgetCurrent("")
	s.ops.diffs.clear()
	s.ops.detect.Forget()
	if s.layout != nil {
		s.layout.Forget()
	}
}

// SessionChanged：登录、退出了（不论结果）。之后重新问服务端能不能找印章、照片，记着的测不了的结果作废。
func (s *Service) SessionChanged() {
	if s.layout != nil {
		s.layout.Forget()
	}
	s.ops.detect.Forget()
}

// LoggedOut：退出登录，见 [Service.EndSession]。
func (s *Service) LoggedOut() { s.EndSession() }

// LoggedIn：登录成功，userID 是登录的用户。换了用户（和上次登录成功的不一样）时同 [Service.EndSession]；同一个用户会话过期后
// 重新登录不算：暂停着的批可以继续。
func (s *Service) LoggedIn(userID string) {
	o := s.ops
	o.mu.Lock()
	changed := o.userID != "" && userID != o.userID
	o.userID = userID
	o.mu.Unlock()
	if changed {
		s.EndSession()
	}
}

// EndSession：退出登录、换了用户。这一组本机图片、选过的输出文件夹、读到的当前版本、算过的版本差异都清掉，不存盘的批取消并丢弃。
func (s *Service) EndSession() {
	o := s.ops
	o.clearLocal()
	o.forgetCurrent("")
	o.diffs.clear()
	o.mu.Lock()
	o.dirs, o.dirOrder = map[string]string{}, nil
	o.mu.Unlock()
	if s.batch != nil {
		s.batch.DropVolatile()
	}
}
