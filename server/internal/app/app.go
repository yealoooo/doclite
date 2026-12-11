// Package app 组装各模块、注册路由、启动和优雅退出。
//
// 新模块接入：在 New 里建它的 Service、Handler，调 Handler.Routes(api, gate) 注册路由。
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/server/internal/audit"
	"doclite/server/internal/auth"
	"doclite/server/internal/catalog"
	"doclite/server/internal/config"
	"doclite/server/internal/export"
	"doclite/server/internal/file"
	"doclite/server/internal/folder"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/imageflow"
	"doclite/server/internal/license"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/jobs"
	"doclite/server/internal/project"
	"doclite/server/internal/review"
	"doclite/server/internal/role"
	"doclite/server/internal/storage"
	"doclite/server/internal/user"
)

// Version 是 server 的版本，构建时可以用 -ldflags "-X doclite/server/internal/app.Version=…" 覆盖。
var Version = "0.1.0"

// Options 是组装用的配置（从 config.Config 来；测试里直接给）。
type Options struct {
	SessionTTL     time.Duration
	CookieSecure   bool
	Password       auth.PasswordParams // 零值表示用 auth.DefaultPasswordParams
	ClientVersions config.ClientVersions
	// MasterKey 是主密钥（加密存储配置的 secret_key），必填。
	MasterKey config.MasterKey
	// Stream 是实时通道的保活、复核间隔；零值用默认的 15 秒、60 秒（测试里调短）。
	Stream events.StreamOptions
	// Upload 是上传的配置（TMP_DIR、MAX_UPLOAD_BYTES、MAX_IMAGE_PIXELS，都要给；默认值由 config 定）。导出、存储迁移、
	// 处理流程的临时目录也在 TMP_DIR 下。
	Upload file.Options
	// Jobs 是后台任务执行器的配置（JOB_CONCURRENCY；心跳、重试间隔只给测试调小）。Concurrency 为 0 时
	// StartBackground 什么都不启动（测试默认如此，要执行导出的测试自己设）。
	Jobs jobs.Options
	// ExportCleanupInterval 是导出物到期清理的间隔，只给测试调；零值 10 分钟。
	ExportCleanupInterval time.Duration
	// ExportPartSize 是导出物分片上传每片的大小，只给测试调小；零值按导出物的预计大小算（至少 8 MiB）。
	ExportPartSize int64
	// License 是许可证：PublicKey 为空时不检查（开发构建）。Run 里用编进程序的公钥，测试注入测试公钥。
	License license.Options
	// StorageMigrate 是存储迁移执行的配置（每页取几个对象、几个并行），只给测试调；TmpDir 总是 Upload.TmpDir。
	StorageMigrate storage.MigrateOptions
	// ImageAPI 是图像接口的配置：零值不加载推理库和模型（测试默认如此，各项能力不可用）。
	ImageAPI imageapi.Options
	// OCRCacheBytes 是导出双层 PDF 的识别结果缓存的上限（OCR_CACHE_MB）；零值不缓存。
	OCRCacheBytes int64
}

// App 是组装好的 server。
type App struct {
	log     *slog.Logger
	handler http.Handler
	api     *httpx.Router // 注册的接口和访问规则（单元测试对照）

	Auth     *auth.Service
	Users    *user.Service
	Roles    *role.Service
	Projects *project.Service
	Storage  *storage.Service
	// Events 是项目的实时事件总线（server 退出时 Close，结束所有 SSE 连接）。
	Events *events.Bus

	Folders *folder.Service
	Files   *file.Service
	// Reviews 是审核分配、审核、重扫。
	Reviews *review.Service
	// Exports 是导出；Jobs 是后台任务执行器（导出在里面执行）。
	Exports *export.Service
	Jobs    *jobs.Executor
	// License 是许可证；处理请求之前要调 InitLicense。
	License *license.Service
	// Migrations 是存储迁移（后台任务 storage_migrate）。
	Migrations *storage.Migrator
	// ImageAPI 是图像接口（推理库、模型、引擎的运行环境、同时处理的个数和内存预算、能力查询、检测）。
	ImageAPI *imageapi.Service
	// ImageEditor 是服务端按操作列表生成修图（edit-ops、preview-ops、files:from-ops；文件夹自动处理也用它）。
	ImageEditor *imageflow.Editor

	cleanupEvery time.Duration
	stopCleanup  context.CancelFunc
	cleanupDone  chan struct{}
}

// New 组装各模块。数据库迁移要在这之前执行（Run 里先迁移）。
func New(pool *pgxpool.Pool, opts Options, log *slog.Logger) (*App, error) {
	if opts.MasterKey == (config.MasterKey{}) {
		return nil, errors.New("app: 没有设置主密钥（MASTER_KEY）")
	}
	if opts.Upload.TmpDir == "" || opts.Upload.MaxUploadBytes <= 0 || opts.Upload.MaxImagePixels <= 0 {
		return nil, errors.New("app: 没有给上传的配置（TMP_DIR、MAX_UPLOAD_BYTES、MAX_IMAGE_PIXELS）")
	}
	a := &App{log: log, cleanupEvery: opts.ExportCleanupInterval}
	if a.cleanupEvery <= 0 {
		a.cleanupEvery = 10 * time.Minute
	}
	if err := a.wire(pool, opts); err != nil {
		return nil, err
	}
	a.api = a.routes(pool, opts)
	a.handler = httpx.Logging(log)(rootHandler(a.api, opts.ClientVersions))
	return a, nil
}

// wire 建各模块的 Service，把后台任务（导出、存储迁移、按流程处理）登记到执行器。
func (a *App) wire(pool *pgxpool.Pool, opts Options) error {
	log, tmp := a.log, opts.Upload.TmpDir
	var err error
	a.Auth, err = auth.NewService(pool, auth.Options{
		SessionTTL:   opts.SessionTTL,
		CookieSecure: opts.CookieSecure,
		Password:     opts.Password,
	})
	if err != nil {
		return err
	}
	a.Roles = role.NewService(pool, a.Auth)
	a.Users = user.NewService(pool, a.Auth, a.Roles)
	a.Events = events.NewBus()
	a.Projects = project.NewService(pool, a.Events, a.Auth)
	a.Storage = storage.NewService(pool, opts.MasterKey)
	a.Folders = folder.NewService(pool, a.Events, a.Auth, a.Storage, review.CancelOpenAssignments)
	a.Files = file.NewService(pool, a.Events, a.Auth, a.Storage, a.Folders, opts.Upload)
	a.Reviews = review.NewService(pool, a.Events, a.Auth, a.Folders, a.Files)
	a.Jobs = jobs.New(pool, opts.Jobs, log)
	// 图像接口：推理库和模型（含文字识别）在后台加载，加载不了只记日志、那一项不可用。导出双层 PDF 用它识别。
	a.ImageAPI = imageapi.NewService(opts.ImageAPI, log)
	a.ImageAPI.Start()
	a.Exports = export.NewService(pool, a.Events, a.Storage, a.Jobs, export.Options{TmpDir: tmp, PartSize: opts.ExportPartSize,
		OCR: a.ImageAPI, OCRCacheBytes: opts.OCRCacheBytes}, log)
	a.Jobs.Register(export.JobType, a.Exports.JobHandler())
	// 后台任务的临时目录由执行后台任务的进程在启动时清。
	a.Jobs.ClearDirOnStart(export.TmpDir(tmp))
	a.License = license.NewService(pool, a.Auth, opts.License)
	a.Auth.SetLicense(a.License)
	// 存储迁移：后台任务 storage_migrate。
	migrateOpts := opts.StorageMigrate
	migrateOpts.TmpDir = tmp
	a.Migrations = storage.NewMigrator(a.Storage, a.Jobs, migrateOpts, log)
	a.Jobs.Register(storage.MigrateJobType, a.Migrations.JobHandler())
	a.Jobs.ClearDirOnStart(storage.MigrateTmpDir(tmp))
	// 服务端按操作生成修图（edit-ops、preview-ops、files:from-ops）；文件夹自动处理：上传、重扫入库时建后台任务 image_flow，
	// 调图像接口按流程生成、经保存修图存成新版本。
	a.ImageEditor = imageflow.NewEditor(imageflow.EditorDeps{Pool: pool, Storage: a.Storage, Files: a.Files, Reviews: a.Reviews,
		ImageAPI: a.ImageAPI, TmpDir: tmp, Log: log})
	auto := imageflow.NewAuto(a.ImageEditor, a.Events, a.Jobs)
	a.Files.SetAutoFlow(auto)
	a.Jobs.Register(imageflow.JobType, auto.JobHandler())
	a.Jobs.ClearDirOnStart(imageflow.TmpDir(tmp))
	return nil
}

// routes 注册全部接口和各自的访问规则。
func (a *App) routes(pool *pgxpool.Pool, opts Options) *httpx.Router {
	gate := auth.NewGate(a.Auth)
	api := httpx.NewRouter()
	api.Handle("GET /api/health", gate.Public(), health)
	auth.NewHandler(a.Auth).Routes(api, gate)
	user.NewHandler(a.Users).Routes(api, gate)
	role.NewHandler(a.Roles).Routes(api, gate)
	project.NewHandler(a.Projects, opts.Stream).Routes(api, gate)
	storage.NewHandler(a.Storage).Routes(api, gate)
	catalog.NewHandler(catalog.NewService(pool, a.Events)).Routes(api, gate)
	folder.NewHandler(a.Folders).Routes(api, gate)
	file.NewHandler(a.Files).Routes(api, gate)
	review.NewHandler(a.Reviews).Routes(api, gate)
	export.NewHandler(a.Exports).Routes(api, gate)
	license.NewHandler(a.License).Routes(api, gate)
	audit.NewHandler(audit.NewService(pool)).Routes(api, gate)
	storage.NewMigrateHandler(a.Migrations).Routes(api, gate)
	imageapi.NewHandler(a.ImageAPI, a.Files).Routes(api, gate)
	imageflow.NewHandler(imageflow.NewService(pool, a.Events, a.Files)).Routes(api, gate)
	imageflow.NewEditHandler(a.ImageEditor, a.Files).Routes(api, gate)
	return api
}

// rootHandler：/api 的最外层是客户端版本检查（先于鉴权）。server 只提供接口（requirements 1.3：界面由 web 模块单独
// 提供），/api 以外的路径一律 JSON 404。
func rootHandler(api http.Handler, versions config.ClientVersions) http.Handler {
	apiHandler := auth.ClientVersionCheck(versions)(api)
	root := http.NewServeMux()
	root.Handle("/api", apiHandler)
	root.Handle("/api/", apiHandler)
	root.Handle("/", httpx.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
		return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "接口不存在")
	}))
	return root
}

// StartBackground 启动后台任务执行器（清导出的临时目录 → 把上次执行中的放回队列）和导出物的到期清理。
// JOB_CONCURRENCY 为 0 时都不启动（导出一直排队，过期的导出物也不删）。
func (a *App) StartBackground(ctx context.Context) error {
	if !a.Jobs.Enabled() {
		a.log.Warn("JOB_CONCURRENCY=0：这个进程不执行后台任务（导出会一直排队），也不做导出物的到期清理")
		return nil
	}
	if err := a.Jobs.Start(ctx); err != nil {
		return err
	}
	cctx, cancel := context.WithCancel(context.Background())
	a.stopCleanup = cancel
	a.cleanupDone = make(chan struct{})
	go func() {
		defer close(a.cleanupDone)
		a.Exports.RunCleanup(cctx, a.cleanupEvery)
	}()
	return nil
}

// StopBackground 优雅退出后台任务：不再领取，执行中的导出停下、放回队列（不算一次尝试）；停止到期清理。最多等到 ctx
// 结束。
func (a *App) StopBackground(ctx context.Context) {
	a.Jobs.Stop(ctx)
	if a.stopCleanup != nil {
		a.stopCleanup()
		select {
		case <-a.cleanupDone:
		case <-ctx.Done():
		}
		a.stopCleanup = nil
	}
}

// Handler 是整个 server 的 http.Handler（含请求日志）。
func (a *App) Handler() http.Handler { return a.handler }

// EnsureInitialAdmin 首次启动时建初始管理员（库里没有用户时）。
func (a *App) EnsureInitialAdmin(ctx context.Context, admin *config.InitAdmin) error {
	if admin == nil {
		return a.Users.EnsureInitialAdmin(ctx, "", "", "", false, a.log)
	}
	return a.Users.EnsureInitialAdmin(ctx, admin.Username, admin.DisplayName, admin.Password, true, a.log)
}

// InitLicense 生成 install_id（首次启动）、读导入的许可证并验签。要在处理请求之前调用。
func (a *App) InitLicense(ctx context.Context) error {
	if err := a.License.Reload(ctx); err != nil {
		return err
	}
	if a.License.Dev() {
		a.log.Warn("开发构建（没有编进许可证公钥）：不检查许可证")
	} else {
		v, err := a.License.Get(ctx)
		if err != nil {
			return err
		}
		a.log.Info("许可证", "status", v.Status, "install_id", v.InstallID)
	}
	return nil
}

// EnsureInitialStorage 首次启动时按 S3_* 登记默认存储（库里没有存储配置时）。
func (a *App) EnsureInitialStorage(ctx context.Context, init *config.InitialStorage) error {
	return a.Storage.EnsureInitial(ctx, init, a.log)
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// health 是 `GET /api/health`：进程活着就返回 200，不用登录，不检查客户端版本。
func health(w http.ResponseWriter, _ *http.Request) error {
	httpx.WriteJSON(w, http.StatusOK, healthResponse{Status: "ok", Version: Version})
	return nil
}
