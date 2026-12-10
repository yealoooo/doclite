package imageflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/file"
	"doclite/server/internal/folder"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/jobs"
	"doclite/server/internal/review"
	"doclite/server/internal/storage"
)

// 跳过的原因（给人看，写进 image_flow_runs.reason）。
const (
	whyGone     = "这一页已删除"
	whyChanged  = "处理前这一页被改过（修图、恢复或重扫），没有按流程处理"
	whyApproved = "这一页已经审核通过，没有自动处理"
	whyRejected = "这一页已经被驳回，没有自动处理"
	whyDone     = "已经处理过了"
)

// errReviewed：存新版本时（锁住之后）发现审核刚有了结果。
var errReviewed = errors.New("审核已经有结果")

// Run 执行一次（见 auto.go 开头）。
func (r *runner) Run(ctx context.Context, job *jobs.Job, _ *jobs.Run) error {
	a := r.a
	runID, err := parsePayload(job.Payload)
	if err != nil {
		return fmt.Errorf("处理流程的后台任务不对（内部错误）：%v", err)
	}
	st, err := loadRun(ctx, a.pool, runID)
	if err != nil {
		return jobs.Retry(err)
	}
	if st == nil {
		return fmt.Errorf("找不到处理记录 %s（内部错误）", runID)
	}
	if why := skipReason(st); why != "" {
		return a.finish(ctx, job, st, runSkipped, nil, why)
	}
	ops, err := imageops.Parse(st.Steps)
	if err != nil {
		return fmt.Errorf("流程“%s”的步骤不对：%v", st.FlowName, err)
	}
	path, err := a.fetch(ctx, st)
	if err != nil {
		return jobs.Retry(err)
	}
	defer os.Remove(path)

	// 起点总是空的参数：触发的那一版只会是上传的原图或重扫件（requirements 5.14），都没有参数。
	var cur imageedit.Settings
	// deliver 里只把结果留下来、生成的图写进临时文件（还占着图像接口的名额和内存预约），存版本在 Process 返回、名额还掉之后。
	var out *result
	err = a.imageAPI.Process(ctx, path, cur, ops, imageapi.ProcessOptions{Wait: true, Cover: true},
		func(p *imageops.Processed) error {
			_ = os.Remove(path) // 原图用完了
			res, err := a.keep(st, ops, cur, p)
			out = res
			return err
		})
	if out != nil && out.upload != nil {
		defer out.upload.Close()
	}
	if err != nil {
		return processError(err)
	}
	return a.save(ctx, job, st, out)
}

// skipReason：开始时就该跳过的原因；不用跳过为空。已经不是 queued 的（不会出现）也走这里：finishRun 只改 queued 的，等于只把
// 任务记完。
func skipReason(st *runState) string {
	switch {
	case st.Status != runQueued:
		return whyDone
	case st.Gone:
		return whyGone
	case st.FlowDeleted:
		return fmt.Sprintf("流程“%s”已删除，没有处理", st.FlowName)
	case st.CurVersionNo != st.SourceVersionNo:
		return whyChanged
	case st.ReviewStatus == folder.ReviewApproved:
		return whyApproved
	case st.ReviewStatus == folder.ReviewRejected:
		return whyRejected
	}
	return ""
}

// fetch 把触发的那一版的原图从存储取到临时文件，返回路径（调用方删）。
func (a *Auto) fetch(ctx context.Context, st *runState) (string, error) {
	return a.fetchObject(ctx, st.StorageProfileID, st.StorageKey)
}

// fetchObject 把存储 profile 上的对象 key 取到临时文件，返回路径（调用方删）。
func (a *Auto) fetchObject(ctx context.Context, profile uuid.UUID, key string) (string, error) {
	if err := os.MkdirAll(a.tmpDir, 0o755); err != nil {
		return "", fmt.Errorf("建处理流程的临时目录：%w", err)
	}
	c, err := a.storage.Client(ctx, profile)
	if err != nil {
		return "", err
	}
	rc, err := c.Get(ctx, key)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	f, err := os.CreateTemp(a.tmpDir, "orig-*")
	if err != nil {
		return "", fmt.Errorf("建临时文件：%w", err)
	}
	_, err = io.Copy(f, rc)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("从存储取原图：%w", err)
	}
	return f.Name(), nil
}

// processError 把图像接口的错误换成任务的结果：超时重试（多半是服务器忙，仍受 max_attempts 限制）；ctx 结束（退出）原样（执行器
// 放回队列）；其余（图解不了、太大、参数不对）不再重试，原因写进处理记录。名额、预约是等着占的，不会忙。
func processError(err error) error {
	var tl *imageapi.TooLargeError
	var ee *imageedit.Error
	var oe *imageops.Error
	switch {
	case errors.Is(err, imageapi.ErrTimeout):
		return jobs.Retry(errors.New("处理超时（超过时限没做完），服务器可能正忙"))
	case errors.As(err, &tl):
		return errors.New(tl.Error())
	case errors.As(err, &oe):
		return errors.New("按流程合成出错：" + oe.Msg)
	case errors.As(err, &ee):
		if ee.Code == imageedit.CodeCanceled {
			return err
		}
		return errors.New("处理不了：" + ee.Msg)
	}
	return err
}

// result 是 deliver 里留下来的：没做的步骤；要存新版本时另有 edit_ops 和收好的图（临时文件，带封面）。
type result struct {
	missing []Missing
	// upload 为 nil：不用存新版本（unchanged）。
	upload  *file.Upload
	editOps []byte
}

// flowEditOps 是处理流程存的新版本的 edit_ops：同客户端保存（imageedit.EditOps 的 engine、settings、steps），另加 image_flow。
type flowEditOps struct {
	Engine    string             `json:"engine"`
	Settings  imageedit.Settings `json:"settings"`
	Steps     []imageedit.Step   `json:"steps,omitempty"`
	ImageFlow flowRef            `json:"image_flow"`
}

type flowRef struct {
	FlowID   uuid.UUID `json:"flow_id"`
	FlowName string    `json:"flow_name"`
	RunID    uuid.UUID `json:"run_id"`
}

// keep 在 Process 的 deliver 里（p 只在这期间有效）：一步都没做成、参数也没变的只记没做的步骤；否则拼好 edit_ops（超过上限不存，
// 失败）、把生成的图收进临时文件（file.Service.ReceiveImage，读文件头），封面合规就带上。返回的 upload 不为 nil 时调用方 Close。
func (a *Auto) keep(st *runState, ops []imageops.Op, cur imageedit.Settings, p *imageops.Processed) (*result, error) {
	out := &result{missing: missingSteps(ops, p.Results)}
	if !anyApplied(p.Results) && sameSettings(p.Settings, cur) {
		return out, nil
	}
	editOps, err := json.Marshal(flowEditOps{Engine: imageedit.Engine, Settings: p.Settings, Steps: imageops.Steps(ops, p.Results),
		ImageFlow: flowRef{FlowID: st.FlowID, FlowName: st.FlowName, RunID: st.ID}})
	if err != nil {
		return nil, err
	}
	if len(editOps) > review.MaxEditOpsBytes {
		return nil, fmt.Errorf("处理后的参数太长（%d 字节，上限 %d），存不了", len(editOps), review.MaxEditOpsBytes)
	}
	u, err := a.files.ReceiveImage(bytes.NewReader(p.Data))
	if err != nil {
		if e, ok := httpx.AsError(err); ok {
			return nil, errors.New("处理后的图存不了：" + e.Message)
		}
		return nil, jobs.Retry(err)
	}
	switch {
	case p.CoverErr != nil:
		a.log.Warn("处理流程：封面没生成，存成没有封面的版本", "run_id", st.ID, "error", p.CoverErr)
	case p.Cover != nil:
		if err := file.ValidateCover(p.Cover, u.Info); err != nil {
			a.log.Warn("处理流程：生成的封面不合规，存成没有封面的版本", "run_id", st.ID, "error", err)
		} else {
			u.Cover = p.Cover
		}
	}
	out.upload, out.editOps = u, editOps
	return out, nil
}

// missingSteps：要人看的没做的步骤（requirements 5.14"没做的步骤"），按流程的先后——自动摆正、自动纠斜测不出（nothing 且 value 为
// null，同界面 nothingText 的"测不出这一页的方向""测不出倾斜"）和做不了的（unavailable，带原因）。这一页本来就没有、已经是正的不算：
// nothing 带 value 的（已经是正的）、没找到黑边、装订孔、书脊阴影、章、本来就是平的，和所有 not_applicable 都不记。
func missingSteps(ops []imageops.Op, results []imageops.Result) []Missing {
	out := []Missing{}
	for i, op := range ops {
		if i >= len(results) {
			break
		}
		res := results[i]
		undetected := res.Status == imageops.StatusNothing && res.Value == nil &&
			(op.Type == imageops.TypeOrient || op.Type == imageops.TypeDeskew)
		if undetected || res.Status == imageops.StatusUnavailable {
			out = append(out, Missing{Type: op.Type, Status: res.Status, Reason: res.Reason})
		}
	}
	return out
}

func anyApplied(results []imageops.Result) bool {
	for _, r := range results {
		if r.Status == imageops.StatusApplied {
			return true
		}
	}
	return false
}

func sameSettings(x, y imageedit.Settings) bool {
	a, err1 := json.Marshal(x)
	b, err2 := json.Marshal(y)
	return err1 == nil && err2 == nil && bytes.Equal(a, b)
}

// save 在图像接口的名额还掉之后记结果：不用存新版本的记 unchanged；否则经保存修图存成新版本（done，处理记录和任务在同一个事务里
// 记完）。存的时候版本对不上、页刚删了、审核刚有结果的跳过；存储换了（storage_changed）、5xx、写库和 S3 出错的重试。
func (a *Auto) save(ctx context.Context, job *jobs.Job, st *runState, res *result) error {
	if res.upload == nil {
		return a.finish(ctx, job, st, runUnchanged, res.missing, "")
	}
	operator := job.CreatedBy
	if st.CreatedBy != nil {
		operator = *st.CreatedBy
	}
	reviewed := ""
	_, err := a.reviews.Edit(ctx, operator, st.ProjectID, st.FileID, review.EditForm{
		ExpectedVersionNo: st.SourceVersionNo,
		EditOps:           res.editOps,
		Detail:            map[string]any{"image_flow": map[string]any{"flow_id": st.FlowID, "flow_name": st.FlowName}},
		OnInsert: func(ctx context.Context, tx pgx.Tx, status string, snap *file.Snapshot) error {
			if status == folder.ReviewApproved || status == folder.ReviewRejected {
				reviewed = status
				return errReviewed
			}
			// 加锁顺序同执行器改状态：job 行 → 处理记录行。
			if err := jobs.MarkDone(ctx, tx, job); err != nil {
				return err
			}
			return finishRun(ctx, tx, st.ID, runDone, &snap.ID, res.missing, "")
		},
	}, res.upload)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errReviewed):
		why := whyApproved
		if reviewed == folder.ReviewRejected {
			why = whyRejected
		}
		return a.finish(ctx, job, st, runSkipped, nil, why)
	case errors.Is(err, jobs.ErrLost):
		return err
	case errors.Is(err, review.ErrFileGone):
		return a.finish(ctx, job, st, runSkipped, nil, whyGone)
	case errors.Is(err, review.ErrVersionChanged):
		return a.finish(ctx, job, st, runSkipped, nil, whyChanged)
	case errors.Is(err, storage.ErrStorageChanged), errors.Is(err, storage.ErrSecretUnreadable):
		// 默认存储变了、存储的密钥解不开（服务端配置问题，修好后能成）：重试。
		return jobs.Retry(err)
	}
	// 其余的：参数之类的接口错误重试也没用，直接失败；写库、S3 出错重试。
	if e, ok := httpx.AsError(err); ok {
		return errors.New("存新版本失败：" + e.Message)
	}
	return jobs.Retry(err)
}

// finish 在一个事务里把任务记完、处理记录改成 status（不存新版本：unchanged、skipped；已经不是 queued 的不改），提交后发这一页的
// files.changed（界面刷新结果）。
func (a *Auto) finish(ctx context.Context, job *jobs.Job, st *runState, status string, missing []Missing, reason string) error {
	err := a.bus.InTx(ctx, a.pool, func(tx pgx.Tx, ev *events.Pending) error {
		if err := jobs.MarkDone(ctx, tx, job); err != nil {
			return err
		}
		if err := finishRun(ctx, tx, st.ID, status, nil, missing, reason); err != nil {
			return err
		}
		ev.Add(events.FilesChanged(st.ProjectID, []uuid.UUID{st.CurFolderID}, []uuid.UUID{st.FileID}))
		return nil
	})
	if err != nil && !errors.Is(err, jobs.ErrLost) {
		return jobs.Retry(err)
	}
	return err
}
