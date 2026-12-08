package imageflow

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/server/internal/file"
	"doclite/server/internal/imaging"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/jobs"
	"doclite/server/internal/review"
	"doclite/server/internal/storage"
)

// 文件夹自动处理的后台任务（requirements 5.14"文件夹自动处理"，M20-2；硬性规则 11、13 的例外）：
//
//   - 建：上传、重扫的新版本入库时，在同一个事务里按页所在文件夹生效的流程记一行处理记录（image_flow_runs，queued）、建一个后台
//     任务 image_flow（payload {run_id}，每页一个，max_attempts 8），提交后叫醒执行器（[Auto.Enqueue]、[Auto.Wake]，经
//     file.Service 的 AutoFlow 接口）；
//   - 做（run.go）：开始时再查，页已删除、流程已删除、当前版本不再是触发的那一版、审核已经有结果（已通过、已驳回）的跳过（skipped，
//     记原因）；否则从 S3 取这一版的原图到临时文件（TMP_DIR/imageflow），调图像接口的 imaging.Service.Process（起点是空的参数：
//     触发的只会是上传、重扫的版本；名额、内存预约等着占，不算一次失败），顺带出封面；生成完只把图收进临时文件，还掉名额之后再存：
//     一步都没做成、参数也没变的不存新版本（unchanged）；否则经 review.Service.Edit 存成新版本（edit 快照，edit_ops 同客户端另加
//     image_flow、不超过 32 KiB，操作人是触发的那一版的上传人，日志带 image_flow），处理记录在同一个事务里改成 done；存的时候版本对不上
//     （刚好有人修了）、审核刚有结果的跳过。没做的步骤（nothing、not_applicable、unavailable）记进处理记录的 missing；
//   - 重试：取原图、写库、存储换了（storage_changed）、5xx、处理超时；
//   - 失败：图解不了、太大、参数太长等不再重试的，和重试 8 次还没成的，执行器把任务改成 failed，处理记录同一个事务里改成 failed（原因是
//     任务的 error_message）；
//   - 加锁：存版本同修图（文件树 → files 行 → 存储配置行），之后 job 行 → 处理记录行（和执行器改状态的顺序一样）；
//   - 事件：存了新版本时 Edit 发 files.changed；没存新版本（unchanged、skipped、failed）时另发这一页的 files.changed（界面刷新结果）。

// JobType 是 background_jobs.job_type。
const JobType = "image_flow"

const (
	// jobMaxAttempts：可以重试的失败最多执行这么多次（requirements 5.14；名额满了是等着，不算失败）。
	jobMaxAttempts = 8
	// jobPriority：和导出一起排队时导出先领（同存储迁移）。
	jobPriority = -1
)

// Auto 是文件夹自动处理：入库时建任务（实现 file.AutoFlow）、执行后台任务（[Auto.JobHandler]）。
type Auto struct {
	pool    *pgxpool.Pool
	bus     *events.Bus
	jobs    *jobs.Executor
	storage *storage.Service
	files   *file.Service
	reviews *review.Service
	imaging *imaging.Service
	tmpDir  string
	log     *slog.Logger

	// failed 是 Settled 里改成失败的任务（job id → run id），提交后 Notify 发事件。
	failed sync.Map
}

var _ file.AutoFlow = (*Auto)(nil)

// AutoDeps 是 [NewAuto] 要的各模块。
type AutoDeps struct {
	Pool    *pgxpool.Pool
	Bus     *events.Bus
	Jobs    *jobs.Executor
	Storage *storage.Service
	Files   *file.Service
	Reviews *review.Service
	Imaging *imaging.Service
	// TmpDir 是 TMP_DIR：原图取到 TmpDir/imageflow 下，用完就删（执行器启动时清上次留下的，[Auto.SweepTmp]）。
	TmpDir string
	Log    *slog.Logger
}

// NewAuto 建 Auto。app 里还要 Files.SetAutoFlow(auto)、Register(JobType, auto.JobHandler())、OnStart(auto.SweepTmp)。
func NewAuto(d AutoDeps) *Auto {
	log := d.Log
	if log == nil {
		log = slog.Default()
	}
	tmp := d.TmpDir
	if tmp == "" {
		tmp = filepath.Join(os.TempDir(), "doclite") // 同上传的默认
	}
	return &Auto{pool: d.Pool, bus: d.Bus, jobs: d.Jobs, storage: d.Storage, files: d.Files, reviews: d.Reviews,
		imaging: d.Imaging, tmpDir: filepath.Join(tmp, "imageflow"), log: log}
}

// Enqueue 在上传、重扫入库的事务里：页所在文件夹生效的流程不为空时记处理记录、建后台任务，返回 true。
func (a *Auto) Enqueue(ctx context.Context, tx pgx.Tx, v file.NewVersion) (bool, error) {
	return enqueueRun(ctx, tx, db.NewID(), db.NewID(), v)
}

// Wake 叫醒后台任务执行器（建了任务的事务提交之后）。
func (a *Auto) Wake() { a.jobs.Wake() }

// SweepTmp 清上次留下的临时原图（执行器启动时）。
func (a *Auto) SweepTmp() {
	entries, err := os.ReadDir(a.tmpDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(a.tmpDir, e.Name())); err != nil {
			a.log.Warn("清理处理流程的临时目录失败", "path", filepath.Join(a.tmpDir, e.Name()), "error", err)
		}
	}
}

// JobHandler 是在执行器里的 Handler（app 里 Register(JobType, …)）。
func (a *Auto) JobHandler() jobs.Handler { return &runner{a: a} }

type runner struct{ a *Auto }

var _ jobs.Handler = (*runner)(nil)

// payload 是 image_flow 任务的 payload。
type payload struct {
	RunID uuid.UUID `json:"run_id"`
}

func parsePayload(raw []byte) (uuid.UUID, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return uuid.Nil, err
	}
	return p.RunID, nil
}

// Claimed：不用改什么（处理记录在做完时才改）。
func (r *runner) Claimed(context.Context, pgx.Tx, *jobs.Job) error { return nil }

// CancelRequested：处理任务不能取消。
func (r *runner) CancelRequested(context.Context, db.Querier, *jobs.Job) (bool, error) {
	return false, nil
}

// Settled：任务改成 failed 时处理记录也改成失败（原因是任务的 error_message），记下这个任务（提交后 Notify 发这一页的
// files.changed）。重试、放回队列不用做什么。
func (r *runner) Settled(ctx context.Context, tx pgx.Tx, job *jobs.Job, to jobs.Status) error {
	if to != jobs.Failed {
		return nil
	}
	runID, err := parsePayload(job.Payload)
	if err != nil {
		return nil // payload 坏了的（不会出现）：没有处理记录可改
	}
	if err := failRun(ctx, tx, runID, job.ID); err != nil {
		return err
	}
	r.a.failed.Store(job.ID, runID)
	return nil
}

// Notify（状态变了、事务提交之后）：Settled 记下的失败的任务，按提交了的库（任务、处理记录都是 failed）发这一页的 files.changed；
// Settled 的事务没提交成的不发。
func (r *runner) Notify(job *jobs.Job) {
	v, ok := r.a.failed.LoadAndDelete(job.ID)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var projectID, fileID, folderID uuid.UUID
	err := r.a.pool.QueryRow(ctx, `SELECT r.project_id, r.file_id, COALESCE(ff.folder_id, r.folder_id)
FROM image_flow_runs r
JOIN background_jobs j ON j.id = $2 AND j.status = 'failed'
LEFT JOIN folder_files ff ON ff.file_id = r.file_id
WHERE r.id = $1 AND r.status = 'failed'`, v.(uuid.UUID), job.ID).Scan(&projectID, &fileID, &folderID)
	if err != nil {
		if !db.IsNoRows(err) {
			r.a.log.Warn("处理流程：失败后查这一页在哪失败，没发事件", "job_id", job.ID, "error", err)
		}
		return
	}
	r.a.bus.Publish(events.FilesChanged(projectID, []uuid.UUID{folderID}, []uuid.UUID{fileID}))
}
