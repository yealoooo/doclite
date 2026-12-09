package apitest

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"
)

// 审核测试的支撑：一个能上传的项目、两个审核员、一个负责人、一个扫描员（都授权了这个项目）和一个文件夹。

type reviewEnv struct {
	*Env
	admin   *Client
	p       projectDetail
	mgr     *Client
	rv1     *Client
	rv2     *Client
	scan    *Client
	mgrID   uuid.UUID
	rv1ID   uuid.UUID
	rv2ID   uuid.UUID
	scanID  uuid.UUID
	box     folderItem
	counter int
}

func newReviewEnv(t *testing.T, code string) *reviewEnv {
	t.Helper()
	env, _ := newUploadEnv(t)
	return reviewEnvOn(t, env, code)
}

// reviewEnvOn 同 [newReviewEnv]，用调用方建好的、能上传的环境（默认存储已经设好）。
func reviewEnvOn(t *testing.T, env *Env, code string) *reviewEnv {
	t.Helper()
	e := &reviewEnv{Env: env, admin: env.Admin(), p: env.CreateProject(code)}
	e.mgrID = env.CreateUser("mgr", "manager")
	e.rv1ID = env.CreateUser("rv1", "reviewer")
	e.rv2ID = env.CreateUser("rv2", "reviewer")
	e.scanID = env.CreateUser("scan1", "scanner")
	env.GrantProject(e.p.ID, e.mgrID, e.rv1ID, e.rv2ID, e.scanID)
	e.mgr = env.Login("mgr", DefaultPassword)
	e.rv1 = env.Login("rv1", DefaultPassword)
	e.rv2 = env.Login("rv2", DefaultPassword)
	e.scan = env.Login("scan1", DefaultPassword)
	e.box = mkdir(e.admin, e.p.RootFolderID, "盒 1")
	return e
}

// upload 由扫描员往文件夹里上传一个内容唯一的 300 DPI 的 G4 TIFF（小，不算"DPI 不足"）。
func (e *reviewEnv) upload(folderID uuid.UUID, name string) ingestResponse {
	e.t.Helper()
	e.counter++
	data := unique(sampleBytes(e.t, "tiff-g4-1bit.tif"), e.p.ProjectCode+"-"+name+"-"+strconv.Itoa(e.counter))
	return Decode[ingestResponse](e.scan.Upload(folderID, name, data, nil).Expect(http.StatusCreated))
}

type assignResult struct {
	Assigned int         `json:"assigned"`
	Skipped  int         `json:"skipped"`
	FileIDs  []uuid.UUID `json:"file_ids"`
}

func (e *reviewEnv) url(path string) string { return "/api/projects/" + e.p.ID.String() + path }

// assign 由负责人按文件分配给 reviewer，要求 200。
func (e *reviewEnv) assign(reviewer uuid.UUID, fileIDs ...uuid.UUID) assignResult {
	e.t.Helper()
	return Decode[assignResult](e.mgr.Post(e.url("/review-assignments"),
		map[string]any{"reviewer_id": reviewer, "file_ids": fileIDs}).Expect(http.StatusOK))
}

// reviewed 是审核的响应。
type reviewedFile struct {
	FileID       uuid.UUID `json:"file_id"`
	FolderID     uuid.UUID `json:"folder_id"`
	AssignmentID uuid.UUID `json:"assignment_id"`
	Result       string    `json:"result"`
	ReviewStatus string    `json:"review_status"`
	SnapshotID   uuid.UUID `json:"snapshot_id"`
	VersionNo    int       `json:"version_no"`
	ReviewRound  int       `json:"review_round"`
	ReviewedAt   string    `json:"reviewed_at"`
}

// review 发审核请求（不检查结果）。
func review(c *Client, fileID uuid.UUID, body map[string]any) *Response {
	c.t.Helper()
	return c.Post("/api/files/"+fileID.String()+"/review", body)
}

func approve(c *Client, fileID uuid.UUID) *Response {
	c.t.Helper()
	return review(c, fileID, map[string]any{"result": "approved"})
}

func reject(c *Client, fileID uuid.UUID, reasons ...string) *Response {
	c.t.Helper()
	if reasons == nil {
		reasons = []string{"blur"}
	}
	return review(c, fileID, map[string]any{"result": "rejected", "reject_reasons": reasons})
}

// fileReviewsView 是 `GET /api/files/{fid}/reviews`：文件现在的审核状态、轮次和全部分配。
type fileReviewsView struct {
	ReviewStatus string `json:"review_status"`
	ReviewRound  int    `json:"review_round"`
	Reviews      []struct {
		AssignmentID  uuid.UUID  `json:"assignment_id"`
		ReviewerID    uuid.UUID  `json:"reviewer_id"`
		Status        string     `json:"status"`
		Result        *string    `json:"result"`
		SnapshotID    *uuid.UUID `json:"snapshot_id"`
		RejectReasons []string   `json:"reject_reasons"`
		Comment       *string    `json:"comment"`
	} `json:"reviews"`
}

// fileReviews 读文件的审核状态和分配（以管理员身份）。
func (e *reviewEnv) fileReviews(fileID uuid.UUID) fileReviewsView {
	e.t.Helper()
	return Decode[fileReviewsView](e.admin.Get("/api/files/" + fileID.String() + "/reviews").Expect(http.StatusOK))
}

// openReviewers 是 open 的分配的审核人（正常时至多一个）。
func (v fileReviewsView) openReviewers() []uuid.UUID {
	var out []uuid.UUID
	for _, r := range v.Reviews {
		if r.Status == "open" {
			out = append(out, r.ReviewerID)
		}
	}
	return out
}

// openReviewer 是 open 的那一行的审核人；没有为 uuid.Nil。
func (v fileReviewsView) openReviewer() uuid.UUID {
	if o := v.openReviewers(); len(o) > 0 {
		return o[0]
	}
	return uuid.Nil
}

// lastLog 是文件最近一条 action 日志的 detail。
func (e *reviewEnv) lastLog(fileID uuid.UUID, action string) map[string]any {
	e.t.Helper()
	logs := fileLogs(e.Env, fileID)
	for i := len(logs) - 1; i >= 0; i-- {
		if logs[i].Action == action {
			return logs[i].Detail
		}
	}
	e.t.Fatalf("文件 %s 没有 %s 日志", fileID, action)
	return nil
}

// rescanResponse 是重扫的响应。
type rescanResponse struct {
	ingestResponse
	FolderID     uuid.UUID  `json:"folder_id"`
	ReviewStatus string     `json:"review_status"`
	ReviewRound  int        `json:"review_round"`
	ReviewerID   *uuid.UUID `json:"reviewer_id"`
}

// rescan 上传重扫件（file_name、file）。
func rescan(c *Client, fileID uuid.UUID, name string, data []byte) *Response {
	c.t.Helper()
	body, ct := multipartBody(c.t, textPart("file_name", name), filePart("file", data))
	return c.PostRaw("/api/files/"+fileID.String()+"/rescan", ct, body)
}

// fileIn 建一个处在 state 的文件（审核人 rv1）。
func (e *reviewEnv) fileIn(state, name string) ingestResponse {
	e.t.Helper()
	f := e.upload(e.box.ID, name)
	if state == "unassigned" {
		return f
	}
	e.assign(e.rv1ID, f.FileID)
	switch state {
	case "approved":
		approve(e.rv1, f.FileID).Expect(http.StatusOK)
	case "rejected":
		reject(e.rv1, f.FileID).Expect(http.StatusOK)
	}
	return f
}

type idsDetails struct {
	Details struct {
		IDs []uuid.UUID `json:"ids"`
	} `json:"details"`
}

// detailIDs 是错误体的 details.ids。
func detailIDs(r *Response) []uuid.UUID { return Decode[idsDetails](r).Details.IDs }
