package apitest

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"doclite/server/internal/app"
	"doclite/server/internal/file"
	"doclite/server/internal/imaging"
	"doclite/server/internal/platform/jobs"
)

// 文件夹自动处理（requirements 5.14"文件夹自动处理"，M20-2a）：文件夹的设置（自己的、跟上级、不自动处理）、上传和重扫后后台任务
// image_flow 按流程存成新版本、没做的步骤、跳过、不用处理、结果的统计、删在用的流程。图像接口不配推理库（修图模型、版面模型都用不了：
// 文字增强记 unavailable）。

type folderSetting struct {
	FolderID uuid.UUID  `json:"folder_id"`
	Mode     string     `json:"mode"`
	FlowID   *uuid.UUID `json:"flow_id"`
	FlowName *string    `json:"flow_name"`
}

type folderFlowList struct {
	Items []struct {
		FolderID uuid.UUID  `json:"folder_id"`
		FlowID   *uuid.UUID `json:"flow_id"`
		FlowName *string    `json:"flow_name"`
	} `json:"items"`
}

type missingStep struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type flowRuns struct {
	Flow *struct {
		FlowID       uuid.UUID `json:"flow_id"`
		FlowName     string    `json:"flow_name"`
		FromFolderID uuid.UUID `json:"from_folder_id"`
	} `json:"flow"`
	Counts struct {
		Queued, Done, Unchanged, Missing, Skipped, Failed int
	} `json:"counts"`
	Items []struct {
		FileID     uuid.UUID     `json:"file_id"`
		RunID      uuid.UUID     `json:"run_id"`
		Status     string        `json:"status"`
		Missing    []missingStep `json:"missing"`
		Reason     *string       `json:"reason"`
		FinishedAt *string       `json:"finished_at"`
		Current    bool          `json:"current"`
	} `json:"items"`
}

func setFolderFlow(c *Client, folderID uuid.UUID, mode string, flowID *uuid.UUID) *Response {
	c.t.Helper()
	body := map[string]any{"mode": mode}
	if flowID != nil {
		body["flow_id"] = *flowID
	}
	return c.Put("/api/folders/"+folderID.String()+"/image-flow", body)
}

func folderRuns(c *Client, folderID uuid.UUID) flowRuns {
	c.t.Helper()
	return Decode[flowRuns](c.Get("/api/folders/" + folderID.String() + "/image-flow-runs").Expect(http.StatusOK))
}

func createFlow(c *Client, name, steps string) imageFlow {
	c.t.Helper()
	return Decode[imageFlow](c.Post("/api/image-flows", map[string]any{"flow_name": name, "steps": json.RawMessage(steps)}).
		Expect(http.StatusCreated))
}

// newAutoEnv 是能上传、执行后台任务（不马上启动，start 启动）的审核测试环境；图像接口不配推理库，同时处理 2 张（和执行器一样）。
// 返回的 tmp 是 TMP_DIR。
func newAutoEnv(t *testing.T, code string, opts ...func(*app.Options)) (e *reviewEnv, start func(), tmp string) {
	t.Helper()
	tmp = t.TempDir()
	env := NewEnv(t, func(a *app.Options) {
		a.Upload = file.Options{TmpDir: tmp}
		a.Jobs = jobs.Options{Concurrency: 2, Heartbeat: 300 * time.Millisecond, RetryBackoff: 200 * time.Millisecond,
			PollInterval: 100 * time.Millisecond}
		a.Imaging = imaging.Options{Concurrency: 2}
		for _, o := range opts {
			o(a)
		}
	})
	env.UseS3()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		env.App.StopBackground(ctx)
	})
	start = func() {
		t.Helper()
		if err := env.App.StartBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return reviewEnvOn(t, env, code), start, tmp
}

// waitRuns 等到没有排队的处理记录（最多 2 分钟）。
func waitRuns(t *testing.T, env *Env) {
	t.Helper()
	if !eventually(t, 2*time.Minute, func() bool {
		return QueryValue[int](env, `SELECT count(*) FROM image_flow_runs WHERE status = 'queued'`) == 0
	}) {
		t.Fatal("等了 2 分钟，处理记录还在排队")
	}
}

// uploadScan 由扫描员上传一张内容唯一的彩色"扫描件"（scan-stamp.jpg：1240×1754，正的、没有书脊阴影）。
func (e *reviewEnv) uploadScan(folderID uuid.UUID, name string) ingestResponse {
	e.t.Helper()
	return e.uploadSample(folderID, name, "scans/scan-stamp.jpg")
}

// uploadSample 由扫描员上传 server/testdata/samples 里的一个样本（加注释让内容唯一）。
func (e *reviewEnv) uploadSample(folderID uuid.UUID, name, sample string) ingestResponse {
	e.t.Helper()
	data := unique(sampleBytes(e.t, sample), e.p.ProjectCode+"-"+name+"-"+uuid.NewString())
	return Decode[ingestResponse](e.scan.Upload(folderID, name, data, nil).Expect(http.StatusCreated))
}

type runRow struct {
	Status  string
	Missing []missingStep
	Reason  *string
	Result  *uuid.UUID
}

// runsOf 是一页的处理记录（按先后）。
func (e *reviewEnv) runsOf(fileID uuid.UUID) []runRow {
	e.t.Helper()
	rows, err := e.Pool.Query(e.t.Context(), `SELECT status, missing, reason, result_snapshot_id FROM image_flow_runs
WHERE file_id = $1 ORDER BY id`, fileID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []runRow
	for rows.Next() {
		var r runRow
		if err := rows.Scan(&r.Status, &r.Missing, &r.Reason, &r.Result); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (e *reviewEnv) versionOf(fileID uuid.UUID) int {
	e.t.Helper()
	return QueryValue[int](e.Env, `SELECT max(version_no) FROM file_snapshots WHERE file_id = $1`, fileID)
}

// TestImageFlowAuto：上传、重扫进自动处理的文件夹（自己设的、跟上级的）的页由后台任务按流程处理——存成 edit 新版本（edit_ops 带
// steps 和 image_flow、有封面、日志带 image_flow、操作人是上传的人）、没做的步骤记下（测不出的 nothing、做不了的 unavailable 带原因）；
// 一步都没做成的不存新版本（unchanged）；不自动处理的文件夹不建任务；开始时已审（通过、驳回）、中间被修过、流程已删除的跳过；
// 结果接口的统计。
func TestImageFlowAuto(t *testing.T) {
	t.Parallel()
	e, start, tmp := newAutoEnv(t, "AUTO")
	admin := e.admin
	f1Steps := `[{"type":"rotate","by":90},{"type":"spine"},{"type":"text_enhance","level":"small"}]`
	f1 := createFlow(admin, "转正文字", f1Steps)
	f2 := createFlow(admin, "摆正去书脊", `[{"type":"orient"},{"type":"spine"}]`)
	f3 := createFlow(admin, "变灰", `[{"type":"grayscale"}]`)

	root := e.p.RootFolderID
	auto := mkdir(admin, root, "自动")
	sub := mkdir(admin, auto.ID, "下级")
	off := mkdir(admin, auto.ID, "不处理")
	other := mkdir(admin, root, "别的")
	plain := mkdir(admin, root, "不用处理")
	gone := mkdir(admin, root, "流程删了")
	setFolderFlow(admin, auto.ID, "flow", &f1.ID).Expect(http.StatusOK)
	setFolderFlow(admin, off.ID, "none", nil).Expect(http.StatusOK)
	setFolderFlow(admin, plain.ID, "flow", &f2.ID).Expect(http.StatusOK)
	setFolderFlow(admin, gone.ID, "flow", &f3.ID).Expect(http.StatusOK)

	// 执行器还没启动：先上传，再把几页弄成该跳过的样子。
	a1 := e.uploadScan(auto.ID, "a1.jpg")
	s1 := e.uploadScan(sub.ID, "s1.jpg")
	n1 := e.uploadScan(off.ID, "n1.jpg")
	o1 := e.uploadScan(other.ID, "o1.jpg")
	p1 := e.uploadScan(plain.ID, "p1.jpg")
	p2 := e.uploadSample(plain.ID, "p2.jpg", "scans/scan-photo.jpg") // 照片页：测不出方向
	ap := e.uploadScan(auto.ID, "ap.jpg")
	ed := e.uploadScan(auto.ID, "ed.jpg")
	rj := e.uploadScan(auto.ID, "rj.jpg")
	g1 := e.uploadScan(gone.ID, "g1.jpg")
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM background_jobs WHERE job_type = 'image_flow' AND status = 'queued'
  AND max_attempts = 8 AND created_by = $1`, e.scanID); n != 8 {
		t.Fatalf("排队的 image_flow 任务 %d 个，期望 8（不自动处理的两页不建）", n)
	}
	e.assign(e.rv1ID, ap.FileID, rj.FileID)
	approve(e.rv1, ap.FileID).Expect(http.StatusOK)
	reject(e.rv1, rj.FileID).Expect(http.StatusOK)
	e.edited(admin, ed.FileID, "1", editOps)
	setFolderFlow(admin, gone.ID, "none", nil).Expect(http.StatusOK)
	admin.Delete("/api/image-flows/" + f3.ID.String()).Expect(http.StatusNoContent)

	start()
	waitRuns(t, e.Env)

	e.Step(t, "a1 存成新版本", func(t *testing.T) {
		// a1：存成 v2（edit），右转 90° 之后是横的；edit_ops 同客户端另加 image_flow；有封面；日志带 image_flow，操作人是扫描员。
		runs := e.runsOf(a1.FileID)
		if len(runs) != 1 || runs[0].Status != "done" || runs[0].Result == nil || runs[0].Reason != nil {
			t.Fatalf("a1 的处理记录：%+v", runs)
		}
		// 只记要人看的：没找到书脊阴影不记，文字增强做不了（模型用不了）记下、带原因。
		m := runs[0].Missing
		if len(m) != 1 || m[0].Type != "text_enhance" || m[0].Status != "unavailable" || m[0].Reason == "" {
			t.Errorf("a1 没做的步骤：%+v", m)
		}
		var snapType string
		var w, h int
		var cover *string
		var ops struct {
			Engine   string          `json:"engine"`
			Settings json.RawMessage `json:"settings"`
			Steps    []missingStep   `json:"steps"`
			Flow     struct {
				FlowID   uuid.UUID `json:"flow_id"`
				FlowName string    `json:"flow_name"`
				RunID    uuid.UUID `json:"run_id"`
			} `json:"image_flow"`
		}
		var createdBy uuid.UUID
		var versionNo int
		if err := e.Pool.QueryRow(t.Context(), `SELECT snapshot_type, version_no, width_px, height_px, cover_key, edit_ops, created_by
	FROM file_snapshots WHERE id = $1`, *runs[0].Result).Scan(&snapType, &versionNo, &w, &h, &cover, &ops, &createdBy); err != nil {
			t.Fatal(err)
		}
		runID := QueryValue[uuid.UUID](e.Env, `SELECT id FROM image_flow_runs WHERE file_id = $1`, a1.FileID)
		if snapType != "edit" || versionNo != 2 || w != 1754 || h != 1240 || cover == nil || createdBy != e.scanID ||
			ops.Engine == "" || !strings.Contains(strings.ReplaceAll(string(ops.Settings), " ", ""), `"rotate":90`) || len(ops.Steps) != 3 ||
			ops.Steps[0] != (missingStep{Type: "rotate", Status: "applied"}) || ops.Steps[1].Status != "nothing" ||
			ops.Steps[2].Status != "unavailable" || ops.Flow.FlowID != f1.ID || ops.Flow.FlowName != "转正文字" || ops.Flow.RunID != runID {
			t.Errorf("a1 的新版本：%s v%d %d×%d 封面 %v 操作人 %v edit_ops %+v %s", snapType, versionNo, w, h, cover, createdBy, ops, ops.Settings)
		}
		log := e.lastLog(a1.FileID, "edit")
		if flow, _ := log["image_flow"].(map[string]any); flow["flow_name"] != "转正文字" || flow["flow_id"] != f1.ID.String() {
			t.Errorf("a1 的日志：%v", log)
		}
		if op := QueryValue[uuid.UUID](e.Env, `SELECT operator_id FROM file_logs WHERE file_id = $1 AND action = 'edit'`, a1.FileID); op != e.scanID {
			t.Errorf("a1 日志的操作人：%v", op)
		}
		if s, _ := e.status(a1.FileID); s != "unassigned" {
			t.Errorf("a1 的审核状态：%s", s)
		}
	})

	e.Step(t, "s1 跟上级", func(t *testing.T) {
		// s1：跟上级（"自动"的流程），同样存成 v2。
		if r := e.runsOf(s1.FileID); len(r) != 1 || r[0].Status != "done" || e.versionOf(s1.FileID) != 2 {
			t.Errorf("s1：%+v v%d", r, e.versionOf(s1.FileID))
		}
	})

	e.Step(t, "不处理的没有记录", func(t *testing.T) {
		// n1（明确不自动处理）、o1（根文件夹没有设置）：没有处理记录。
		for _, id := range []uuid.UUID{n1.FileID, o1.FileID} {
			if r := e.runsOf(id); len(r) != 0 || e.versionOf(id) != 1 {
				t.Errorf("不自动处理的页：%+v", r)
			}
		}
	})

	e.Step(t, "没做成的记 unchanged", func(t *testing.T) {
		// p1、p2：一步都没做成、参数没变：不存新版本，记 unchanged。p1 方向已经是正的、没有书脊阴影：没有要人看的；p2（照片页）测不出
		// 方向：记下 orient nothing。
		if r := e.runsOf(p1.FileID); len(r) != 1 || r[0].Status != "unchanged" || r[0].Result != nil || len(r[0].Missing) != 0 ||
			e.versionOf(p1.FileID) != 1 {
			t.Errorf("p1：%+v v%d", r, e.versionOf(p1.FileID))
		}
		if r := e.runsOf(p2.FileID); len(r) != 1 || r[0].Status != "unchanged" || len(r[0].Missing) != 1 ||
			r[0].Missing[0] != (missingStep{Type: "orient", Status: "nothing"}) || e.versionOf(p2.FileID) != 1 {
			t.Errorf("p2：%+v v%d", r, e.versionOf(p2.FileID))
		}
	})

	e.Step(t, "跳过的", func(t *testing.T) {
		// 跳过的：已通过、中间修过、已驳回、流程删了。
		for _, c := range []struct {
			name string
			id   uuid.UUID
			why  string
			v    int
		}{
			{"已通过", ap.FileID, "审核通过", 1},
			{"中间修过", ed.FileID, "被改过", 2},
			{"已驳回", rj.FileID, "驳回", 1},
			{"流程删了", g1.FileID, "“变灰”已删除", 1},
		} {
			r := e.runsOf(c.id)
			if len(r) != 1 || r[0].Status != "skipped" || r[0].Reason == nil || !strings.Contains(*r[0].Reason, c.why) ||
				e.versionOf(c.id) != c.v {
				t.Errorf("%s：%+v v%d", c.name, r, e.versionOf(c.id))
			}
		}
		if n := QueryValue[int](e.Env, `SELECT count(*) FROM background_jobs WHERE job_type = 'image_flow' AND status <> 'done'`); n != 0 {
			t.Errorf("还有 %d 个 image_flow 任务没完成", n)
		}
	})

	e.Step(t, "重扫后再处理", func(t *testing.T) {
		// 重扫被驳回的那一页：新版本入库时建任务，处理后存成 v3。
		data := unique(sampleBytes(t, "scans/scan-stamp.jpg"), "AUTO-rj-rescan")
		rescan(e.scan, rj.FileID, "rj.jpg", data).Expect(http.StatusCreated)
		waitRuns(t, e.Env)
		if r := e.runsOf(rj.FileID); len(r) != 2 || r[1].Status != "done" || e.versionOf(rj.FileID) != 3 {
			t.Errorf("重扫后：%+v v%d", r, e.versionOf(rj.FileID))
		}
	})

	e.Step(t, "文件夹的结果", func(t *testing.T) {
		// 结果：文件夹里直接放着的页各自最近的一条；items 只列有没做的步骤、跳过、失败的。
		res := folderRuns(e.rv1, auto.ID)
		if res.Flow == nil || res.Flow.FlowID != f1.ID || res.Flow.FlowName != "转正文字" || res.Flow.FromFolderID != auto.ID {
			t.Errorf("自动 的 flow：%+v", res.Flow)
		}
		c := res.Counts
		if c.Queued != 0 || c.Done != 2 || c.Unchanged != 0 || c.Missing != 2 || c.Skipped != 2 || c.Failed != 0 || len(res.Items) != 4 {
			t.Errorf("自动 的统计：%+v %d 项", c, len(res.Items))
		}
		for _, it := range res.Items {
			if it.FinishedAt == nil || (it.Status == "skipped") != (it.Reason != nil) {
				t.Errorf("自动 的一项：%+v", it)
			}
			// 中间修过的那页现在的版本不是触发的那一版：current false；其余的还是。
			if it.Current != (it.FileID != ed.FileID) {
				t.Errorf("自动 的一项 current：%+v", it)
			}
		}
		if res := folderRuns(e.rv1, sub.ID); res.Flow == nil || res.Flow.FromFolderID != auto.ID || res.Counts.Done != 1 {
			t.Errorf("下级：%+v %+v", res.Flow, res.Counts)
		}
		if res := folderRuns(e.rv1, off.ID); res.Flow != nil || res.Counts.Done != 0 || len(res.Items) != 0 {
			t.Errorf("不处理：%+v %+v", res.Flow, res.Counts)
		}
		if res := folderRuns(e.rv1, plain.ID); res.Flow == nil || res.Counts.Unchanged != 2 || res.Counts.Missing != 1 || len(res.Items) != 1 ||
			res.Items[0].FileID != p2.FileID {
			t.Errorf("不用处理：%+v %+v", res.Flow, res.Counts)
		}
		if res := folderRuns(e.rv1, root); res.Flow != nil || len(res.Items) != 0 {
			t.Errorf("根文件夹：%+v", res)
		}
	})

	e.Step(t, "临时文件都删了", func(t *testing.T) {
		// 临时文件（取下来的原图、存新版本时的图）都删了。
		if left, _ := os.ReadDir(filepath.Join(tmp, "imageflow")); len(left) != 0 {
			t.Errorf("临时原图没删：%v", left)
		}
		if left := uploadTmpFiles(t, tmp); len(left) != 0 {
			t.Errorf("上传的临时文件没删：%v", left)
		}
	})
}

// TestImageFlowFolders：文件夹的设置（自己的流程、跟上级、不自动处理；参数、流程不存在、项目授权）、列表、审计；GET image-flows 的
// folder_count；删在用的流程 409 带 details.folders。
func TestImageFlowFolders(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "FLOWF")
	admin := e.admin
	f1 := createFlow(admin, "流程一", `[{"type":"deskew"},{"type":"crop_auto","mode":"cut"}]`)
	f2 := createFlow(admin, "流程二", `[{"type":"whiten","level":"small"}]`)
	root := e.p.RootFolderID
	a := mkdir(admin, root, "甲")
	b := mkdir(admin, a.ID, "乙")
	list := func() map[uuid.UUID]*uuid.UUID {
		t.Helper()
		out := map[uuid.UUID]*uuid.UUID{}
		for _, it := range Decode[folderFlowList](e.rv1.Get(e.url("/folder-image-flows")).Expect(http.StatusOK)).Items {
			out[it.FolderID] = it.FlowID
		}
		return out
	}
	if l := list(); len(l) != 0 {
		t.Fatalf("一开始：%v", l)
	}

	// 参数：mode 不对、flow 缺 flow_id、流程不存在 400。
	setFolderFlow(admin, a.ID, "auto", nil).ExpectError(http.StatusBadRequest, "invalid_input")
	setFolderFlow(admin, a.ID, "flow", nil).ExpectError(http.StatusBadRequest, "invalid_input")
	missing := uuid.New()
	setFolderFlow(admin, a.ID, "flow", &missing).ExpectError(http.StatusBadRequest, "invalid_input")
	setFolderFlow(admin, uuid.New(), "none", nil).ExpectError(http.StatusNotFound, "not_found")
	// 有 image.flows 但进不了这个项目 403；授权后可以。
	mgrFlows := e.As("image.flows")
	setFolderFlow(mgrFlows, a.ID, "flow", &f1.ID).ExpectError(http.StatusForbidden, "forbidden")
	e.GrantProject(e.p.ID, e.mgrID, e.rv1ID, e.rv2ID, e.scanID, e.PersonaID("image.flows"))

	got := Decode[folderSetting](setFolderFlow(mgrFlows, a.ID, "flow", &f1.ID).Expect(http.StatusOK))
	if got.FolderID != a.ID || got.Mode != "flow" || got.FlowID == nil || *got.FlowID != f1.ID || got.FlowName == nil || *got.FlowName != "流程一" {
		t.Fatalf("设流程：%+v", got)
	}
	// 下级跟上级：结果接口的 flow 来自"甲"。
	if r := folderRuns(e.rv1, b.ID); r.Flow == nil || r.Flow.FlowID != f1.ID || r.Flow.FromFolderID != a.ID {
		t.Errorf("乙跟上级：%+v", r.Flow)
	}
	got = Decode[folderSetting](setFolderFlow(admin, b.ID, "none", nil).Expect(http.StatusOK))
	if got.Mode != "none" || got.FlowID != nil || got.FlowName != nil {
		t.Errorf("不自动处理：%+v", got)
	}
	if r := folderRuns(e.rv1, b.ID); r.Flow != nil {
		t.Errorf("乙不自动处理：%+v", r.Flow)
	}
	setFolderFlow(admin, root, "flow", &f2.ID).Expect(http.StatusOK)
	if l := list(); len(l) != 3 || *l[a.ID] != f1.ID || l[b.ID] != nil || *l[root] != f2.ID {
		t.Errorf("列表：%v", l)
	}
	// 一样的设置再设一次：不审计。
	setFolderFlow(admin, root, "flow", &f2.ID).Expect(http.StatusOK)
	// 跟上级：删掉行；乙又跟上级（甲的流程一）。
	got = Decode[folderSetting](setFolderFlow(admin, b.ID, "inherit", nil).Expect(http.StatusOK))
	if got.Mode != "inherit" || got.FlowID != nil {
		t.Errorf("跟上级：%+v", got)
	}
	if r := folderRuns(e.rv1, b.ID); r.Flow == nil || r.Flow.FlowID != f1.ID {
		t.Errorf("乙又跟上级：%+v", r.Flow)
	}
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM audit_logs WHERE target_type = 'folder' AND action = 'image_flow'
  AND project_id = $1`, e.p.ID); n != 4 {
		t.Errorf("审计 %d 条，期望 4", n)
	}

	// folder_count；删在用的流程 409，details.folders 写项目名和文件夹路径。
	counts := map[uuid.UUID]int{}
	var flows struct {
		Items []struct {
			ID          uuid.UUID `json:"id"`
			FolderCount *int      `json:"folder_count"`
		} `json:"items"`
	}
	e.rv1.Get("/api/image-flows").Expect(http.StatusOK).JSON(&flows)
	for _, it := range flows.Items {
		if it.FolderCount == nil {
			t.Fatalf("没有 folder_count：%+v", it)
		}
		counts[it.ID] = *it.FolderCount
	}
	if counts[f1.ID] != 1 || counts[f2.ID] != 1 {
		t.Errorf("folder_count：%v", counts)
	}
	var conflict struct {
		Details struct {
			Folders []struct {
				ProjectID   uuid.UUID `json:"project_id"`
				ProjectName string    `json:"project_name"`
				FolderID    uuid.UUID `json:"folder_id"`
				FolderPath  string    `json:"folder_path"`
			} `json:"folders"`
		} `json:"details"`
	}
	admin.Delete("/api/image-flows/"+f1.ID.String()).ExpectError(http.StatusConflict, "invalid_state").JSON(&conflict)
	if fs := conflict.Details.Folders; len(fs) != 1 || fs[0].ProjectID != e.p.ID || fs[0].ProjectName != e.p.ProjectName ||
		fs[0].FolderID != a.ID || !strings.HasSuffix(fs[0].FolderPath, "/甲") {
		t.Errorf("在用的文件夹：%+v", conflict.Details.Folders)
	}
	// 文件夹删了就不算在用。
	admin.Delete("/api/folders/" + a.ID.String()).Expect(http.StatusNoContent)
	admin.Delete("/api/image-flows/" + f1.ID.String()).Expect(http.StatusNoContent)
	setFolderFlow(admin, root, "none", nil).Expect(http.StatusOK)
	admin.Delete("/api/image-flows/" + f2.ID.String()).Expect(http.StatusNoContent)
}

// TestImageFlowFailed：处理不了的页（生成要的内存超过图像接口的预算）不重试：任务 failed，处理记录 failed、原因同任务的错误，
// 结果接口算进 failed、列在 items 里；不存新版本，临时原图删了。
func TestImageFlowFailed(t *testing.T) {
	t.Parallel()
	e, start, tmp := newAutoEnv(t, "AUTOF", func(a *app.Options) { a.Imaging.MemoryBytes = 1 << 20 })
	f := createFlow(e.admin, "去书脊", `[{"type":"spine"}]`)
	setFolderFlow(e.admin, e.box.ID, "flow", &f.ID).Expect(http.StatusOK)
	p := e.uploadScan(e.box.ID, "big.jpg")
	start()
	waitRuns(t, e.Env)
	r := e.runsOf(p.FileID)
	if len(r) != 1 || r[0].Status != "failed" || r[0].Reason == nil || !strings.Contains(*r[0].Reason, "太大") || e.versionOf(p.FileID) != 1 {
		t.Fatalf("处理记录：%+v v%d", r, e.versionOf(p.FileID))
	}
	if st := QueryValue[string](e.Env, `SELECT status || ':' || attempts FROM background_jobs WHERE job_type = 'image_flow'`); st != "failed:1" {
		t.Errorf("任务：%s", st)
	}
	res := folderRuns(e.rv1, e.box.ID)
	if res.Counts.Failed != 1 || len(res.Items) != 1 || res.Items[0].Status != "failed" || res.Items[0].Reason == nil {
		t.Errorf("结果：%+v", res)
	}
	if left, _ := os.ReadDir(filepath.Join(tmp, "imageflow")); len(left) != 0 {
		t.Errorf("临时原图没删：%v", left)
	}
}

// TestImageFlowBusy：图像接口的名额满了时后台任务等着（不是 busy 失败、不算一次执行；等名额本身见 imaging 的单元测试
// TestAcquireWait）；名额还回来后接着做完，任务只执行了 1 次。等的时候处理接口照旧不等、回 503 busy。
func TestImageFlowBusy(t *testing.T) {
	t.Parallel()
	e, start, _ := newAutoEnv(t, "AUTOB", func(a *app.Options) { a.Imaging.Concurrency = 1 })
	f := createFlow(e.admin, "右转", `[{"type":"rotate","by":90}]`)
	setFolderFlow(e.admin, e.box.ID, "flow", &f.ID).Expect(http.StatusOK)
	lease, err := e.Env.App.Imaging.Acquire(0) // 占着唯一的名额
	if err != nil {
		t.Fatal(err)
	}
	p := e.uploadScan(e.box.ID, "p.jpg")
	start()
	if !eventually(t, time.Minute, func() bool {
		return QueryValue[string](e.Env, `SELECT status FROM background_jobs WHERE job_type = 'image_flow'`) == "running"
	}) {
		t.Fatal("任务一直没开始执行")
	}
	processReq(e.rv1, "", `[]`, sampleBytes(t, "jpeg-gray.jpg")).ExpectError(http.StatusServiceUnavailable, "busy")
	lease.Release()
	waitRuns(t, e.Env)
	if r := e.runsOf(p.FileID); len(r) != 1 || r[0].Status != "done" || e.versionOf(p.FileID) != 2 {
		t.Fatalf("处理记录：%+v v%d", r, e.versionOf(p.FileID))
	}
	if st := QueryValue[string](e.Env, `SELECT status || ':' || attempts FROM background_jobs WHERE job_type = 'image_flow'`); st != "done:1" {
		t.Errorf("任务：%s", st)
	}
}
