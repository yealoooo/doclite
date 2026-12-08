// Package file 是文件：上传入库和预检（requirements 5.6）、看图（`files/batch`、`snapshots`，5.7）、文件日志（3.5）。
//
// 表：files（只有 id = file_id，硬性规则 1）、file_snapshots（只追加，硬性规则 2）、file_logs（硬性规则 9）。
// folders、folder_files 属于 internal/folder：上传时领位置、插入 folder_files 经 [Folders]（folder.Service 实现，
// app 里注入；folder 要用这里的 [LockFiles]、[WriteLogs]、[InsertCopy]，所以这个包不 import folder）。
//
// 给其他模块在自己的事务里用（像 audit.Write 一样是包级函数）：
//   - [LockFiles]：按 id 升序锁 files 行（每个文件的写锁，requirements 3.6）；
//   - [WriteLogs]：写 file_logs；
//   - [Current]、[CurrentOf]：文件的当前快照（max(version_no)）；
//   - [InsertCopy]：复制文件时新建 file_id 和 v1 copy 快照；[InsertSnapshot]：追加快照；[SnapshotOf]：文件的某一版；
//   - [FolderPaths]：文件夹的路径（只读）。
//
// 上传的流程见 upload.go；重扫（M3-1）复用 [Service.UploadBody]、[Service.Receive]、[Service.Stage]（传到存储）、
// [Service.Lock]（入库事务里的存储配置行和内容锁）、[Service.FindDuplicate]、[InsertSnapshot]。修图（M12，在 review）
// 另用 [Service.ReceiveForm]（字段不同）、[Service.LockStorage]（不拿内容锁）；恢复旧版本用 [Service.LockReuse]。
package file

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/server/internal/auth"
	"doclite/server/internal/config"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/storage"
)

// 默认值。
const (
	// DefaultIdleTimeout：上传的请求体这么久没收到数据按 400 invalid_input（requirements 5.6）。
	DefaultIdleTimeout = 60 * time.Second
)

// Options 是上传的配置。
type Options struct {
	// TmpDir 是临时目录（TMP_DIR）；原图边收边写到 TmpDir/uploads/upload-*.part。
	TmpDir string
	// MaxUploadBytes 是原图的大小上限（MAX_UPLOAD_BYTES），超过 413。
	MaxUploadBytes int64
	// MaxImagePixels 是像素总数上限（MAX_IMAGE_PIXELS），超过 400 invalid_image。
	MaxImagePixels int64
	// IdleTimeout 是请求体的空闲超时（测试里调短）。
	IdleTimeout time.Duration
}

func (o Options) withDefaults() Options {
	if o.TmpDir == "" {
		o.TmpDir = filepath.Join(os.TempDir(), "doclite")
	}
	if o.MaxUploadBytes <= 0 {
		o.MaxUploadBytes = config.DefaultMaxUploadBytes
	}
	if o.MaxImagePixels <= 0 {
		o.MaxImagePixels = config.DefaultMaxImagePixels
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = DefaultIdleTimeout
	}
	return o
}

// UploadDir 是放上传临时文件的目录。
func UploadDir(tmpDir string) string { return filepath.Join(tmpDir, "uploads") }

// Slot 是文件在文件夹里的位置：[Folders.ClaimSlot] 在事务里锁住文件夹行之后定下的名字和 sort_no。
type Slot struct {
	ProjectID uuid.UUID
	FolderID  uuid.UUID
	// FolderName、FolderPath 是文件夹现在的名字和从根文件夹起用 / 连接的路径（写日志用）。
	FolderName string
	FolderPath string
	// FileName 是入库后的名字：撞名时自动改为"名字 (n).扩展名"。
	FileName string
	// Renamed：FileName 和想要的名字不同。
	Renamed bool
	SortNo  int
}

// Folders 是文件夹模块给上传用的能力（folder.Service 实现）。
type Folders interface {
	// ProjectOf 是文件夹所在的项目；文件夹不存在或已删除 404。
	ProjectOf(ctx context.Context, folderID uuid.UUID) (uuid.UUID, error)
	// ClaimSlot 在事务里锁住目标文件夹行（不存在、已删除、不在这个项目 404；已封存 409 folder_archived），定下不重名的
	// 名字和 sort_no（= 文件夹里未删除文件的 max + 1）。调用方必须在同一个事务里用 AddFile 插入。
	ClaimSlot(ctx context.Context, tx pgx.Tx, projectID, folderID uuid.UUID, name string) (Slot, error)
	// CheckUpload 是传 S3 之前（不加锁）的检查：文件夹已封存 409 folder_archived（ClaimSlot 锁住文件夹行后还会查）。
	CheckUpload(ctx context.Context, folderID uuid.UUID) error
	// AddFile 按 slot 插入 folder_files（待分配），和文件日志 logs 一次往返写入，返回 folder_files 的 id。
	AddFile(ctx context.Context, tx pgx.Tx, slot Slot, fileID, createdBy uuid.UUID, logs ...Log) (uuid.UUID, error)
	// PreviewName 是现在上传到这个文件夹会得到的名字（不加锁，预检用）。
	PreviewName(ctx context.Context, folderID uuid.UUID, name string) (string, error)
}

// AutoFlow 是处理流程（internal/imageflow，M20-2，requirements 5.14"文件夹自动处理"）给上传、重扫用的：新版本入库的事务里按页所在
// 文件夹生效的流程记处理记录、建后台任务。app 里用 [Service.SetAutoFlow] 注入（imageflow 要引用 file、review，所以这里只认接口）。
type AutoFlow interface {
	// Enqueue 在入库的事务里调用：文件夹 v.FolderID 生效的流程不为空时记一行处理记录、建一个后台任务，返回 true。
	Enqueue(ctx context.Context, tx pgx.Tx, v NewVersion) (bool, error)
	// Wake 在事务提交之后调用（Enqueue 返回过 true 时）：叫醒后台任务执行器。
	Wake()
}

// NewVersion 是上传、重扫刚插入的新版本（[AutoFlow.Enqueue] 用）。
type NewVersion struct {
	ProjectID  uuid.UUID
	FolderID   uuid.UUID
	FileID     uuid.UUID
	SnapshotID uuid.UUID
	VersionNo  int
	// CreatedBy 是上传、重扫的人（处理后存新版本时记成操作人）。
	CreatedBy uuid.UUID
}

// Service 是文件的业务规则。
type Service struct {
	pool    *pgxpool.Pool
	events  *events.Bus
	auth    *auth.Service
	storage *storage.Service
	folders Folders
	opts    Options
	auto    AutoFlow
}

// SetAutoFlow 注入处理流程（app 里，处理请求之前）。没注入时上传、重扫不触发自动处理。
func (s *Service) SetAutoFlow(a AutoFlow) { s.auto = a }

// EnqueueAuto 在上传、重扫入库的事务里按页所在文件夹生效的流程建处理任务（见 [AutoFlow]）；建了返回 true，提交后要调
// [Service.WakeAuto]。
func (s *Service) EnqueueAuto(ctx context.Context, tx pgx.Tx, v NewVersion) (bool, error) {
	if s.auto == nil {
		return false, nil
	}
	return s.auto.Enqueue(ctx, tx, v)
}

// WakeAuto 在建了处理任务的事务提交之后叫醒后台任务执行器。
func (s *Service) WakeAuto() {
	if s.auto != nil {
		s.auto.Wake()
	}
}

// NewService 建 Service。
func NewService(pool *pgxpool.Pool, bus *events.Bus, authSvc *auth.Service, storageSvc *storage.Service,
	folders Folders, opts Options) *Service {
	return &Service{pool: pool, events: bus, auth: authSvc, storage: storageSvc, folders: folders, opts: opts.withDefaults()}
}
