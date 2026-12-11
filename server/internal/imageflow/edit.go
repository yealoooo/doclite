package imageflow

// 修图的正式生成在服务端（M30-1，用户 2026-12-11："参数在客户端调，实际处理在服务端"）：客户端调参数、在缩小图上看预览，点"完成"时
// 把打开时的版本号和操作列表发过来，这里读当前版本（参数是合成的起点）和它的原图、按操作合成和生成全尺寸的新版本和封面
// （图像接口 imageapi.Service.Process，同文件夹自动处理），经保存修图同一条路存（review.Service.Edit：审核状态、件的标记、日志、事件
// 都一样）。参数和当前版本一样（imageedit.Same）时不存，返回 changed: false。
//
//	POST /api/files/{fid}/edit-ops {expected_version_no, ops, batch_id?} → 201 {changed: true, version, edit_ops, results, elapsed_ms}
//	                                                                     → 200 {changed: false, edit_ops, results, elapsed_ms}
//
// version 同 POST /api/files/{fid}/edit 的响应（新版本的规格、有没有封面都在里面）。batch_id（M30-2，客户端的批量存到原位置时带，
// ≤ 64 字符）写进 edit_ops.batch_id 和日志（撤销、续做时认"这一批生成的版本"）；results 和 ops 一一对应（同预览的 results：applied、
// nothing、not_applicable、unavailable 带原因）。
//
// 错误：菜单 403 → 项目 404 / 403 → 参数 400（ops 不对 invalid_input、details.field 是 ops）→ 文件不在 404、版本不对 409 conflict、
// 现在的参数这个服务端读不了 409 invalid_state → 图像接口的错（imageapi.MapError：名额、内存等着占，等加处理超过
// imageapi.RequestTimeout 503 busy，太大 413，原图解不了 415 / 400）。
//
// 读完请求以后不受客户端断开影响（同 POST /api/files/{fid}/edit 收完请求体之后）：生成、存版本做完，客户端重连后看到新版本。

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/auth"
	"doclite/server/internal/file"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/review"
)

// EditInput 是 POST /api/files/{fid}/edit-ops 的请求。
type EditInput struct {
	ExpectedVersionNo int             `json:"expected_version_no"`
	Ops               json.RawMessage `json:"ops"`
	BatchID           string          `json:"batch_id,omitempty"`
}

// EditOutcome 是服务端生成修图的结果；Version 是存下的新版本（没变化时没有）。
type EditOutcome struct {
	Changed   bool                    `json:"changed"`
	Version   *review.VersionResponse `json:"version,omitempty"`
	EditOps   json.RawMessage         `json:"edit_ops"`
	Results   []imageops.Result       `json:"results"`
	ElapsedMS int64                   `json:"elapsed_ms"`
}

// EditByOps 在服务端按操作列表生成一页修图、存成新版本（见文件开头；项目授权已经查过）。ctx 要已经脱离请求的取消。
func (e *Editor) EditByOps(ctx context.Context, userID, projectID, fileID uuid.UUID, in EditInput) (*EditOutcome, error) {
	started := time.Now()
	if in.ExpectedVersionNo < 1 {
		return nil, httpx.InvalidField("expected_version_no", "expected_version_no 要是正整数（打开修图时的当前版本号）")
	}
	ops, err := imageops.Parse(in.Ops)
	if err != nil {
		return nil, httpx.InvalidField("ops", "%s", err.Error())
	}
	if len(in.BatchID) > 64 {
		return nil, httpx.InvalidField("batch_id", "batch_id 太长（最多 64 个字符）")
	}
	if err := e.reviews.CheckEditable(ctx, projectID, fileID, in.ExpectedVersionNo); err != nil {
		return nil, err
	}
	src, err := e.loadSource(ctx, fileID)
	if err != nil {
		return nil, err
	}
	defer os.Remove(src.path)

	ctx, cancel := context.WithTimeout(ctx, imageapi.RequestTimeout)
	defer cancel()
	out := &EditOutcome{}
	var upload *file.Upload
	defer func() { upload.Close() }()
	err = e.imageAPI.Process(ctx, src.path, src.settings, ops, imageapi.ProcessOptions{Wait: true, Cover: true},
		func(p *imageops.Processed) error {
			_ = os.Remove(src.path)
			raw, err := imageedit.EditOps(p.Settings, imageops.Steps(ops, p.Results), in.BatchID)
			if err != nil {
				return err
			}
			out.EditOps, out.Results = raw, p.Results
			if imageedit.Same(src.settings, p.Settings) {
				return nil
			}
			if len(raw) > review.MaxEditOpsBytes {
				return httpx.Invalid("处理后的参数太长（%d 字节，上限 %d），存不了", len(raw), review.MaxEditOpsBytes)
			}
			upload, err = e.receiveProcessed(p, "file_id", fileID)
			return err
		})
	if err != nil {
		return nil, err
	}
	if upload != nil {
		form := review.EditForm{ExpectedVersionNo: in.ExpectedVersionNo, EditOps: out.EditOps}
		if in.BatchID != "" { // BatchID 是 any：空的不能写成 ""（日志里会多出 batch_id）
			form.BatchID = in.BatchID
		}
		if out.Version, err = e.reviews.Edit(ctx, userID, projectID, fileID, form, upload); err != nil {
			return nil, err
		}
		out.Changed = true
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	if out.Changed {
		e.log.Info("修图已在服务端生成", "file_id", fileID, "version_no", out.Version.VersionNo, "bytes", upload.Size, "ms", out.ElapsedMS)
	}
	return out, nil
}

// PreviewInput 是 POST /api/files/{fid}/preview-ops 的请求（M31-2）。
type PreviewInput struct {
	Ops        json.RawMessage `json:"ops"`
	BeforeCrop bool            `json:"before_crop"`
	// SnapshotID 不为空时看这一页的这个版本本来的样子（历史版本里点一版）：用它存着的图、不带参数，ops 要是 []。
	SnapshotID *uuid.UUID `json:"snapshot_id"`
}

// PreviewByOps 是项目里的页的"应用"（M31-2）：读当前版本（参数是起点）和原图，在缩小图上按 ops 合成、生成预览，不存
// （imageapi.Service.Preview，名额等着占，同 edit-ops）。看某个版本（SnapshotID）时用那一版存着的图、不带参数。
func (e *Editor) PreviewByOps(ctx context.Context, fileID uuid.UUID, in PreviewInput) (*imageapi.PreviewResult, []byte, error) {
	ops, err := imageops.Parse(in.Ops)
	if err != nil {
		return nil, nil, httpx.InvalidField("ops", "%s", err.Error())
	}
	var shown *file.Snapshot // 结果里的 version_no、snapshot_id 写的那一版
	var path string
	var start imageedit.Settings
	hasPrior := false
	if in.SnapshotID != nil {
		if len(ops) > 0 {
			return nil, nil, httpx.InvalidField("ops", "看某个版本时 ops 要是 []")
		}
		if shown, err = file.SnapshotOf(ctx, e.pool, fileID, *in.SnapshotID); err != nil {
			return nil, nil, err
		}
		if shown == nil {
			return nil, nil, httpx.NotFound("这一页没有这个版本")
		}
		if path, err = e.fetchObject(ctx, shown.StorageProfileID, shown.StorageKey); err != nil {
			return nil, nil, err
		}
	} else {
		src, err := e.loadSource(ctx, fileID)
		if err != nil {
			return nil, nil, err
		}
		shown, path, start, hasPrior = src.cur, src.path, src.settings, src.has
	}
	defer os.Remove(path)
	ctx, cancel := context.WithTimeout(ctx, imageapi.RequestTimeout)
	defer cancel()
	res, data, err := e.imageAPI.Preview(ctx, path, start, hasPrior, ops, in.BeforeCrop)
	if err != nil {
		return nil, nil, err
	}
	sid, no := shown.ID.String(), shown.VersionNo
	res.VersionNo, res.SnapshotID = &no, &sid
	return res, data, nil
}

// EditHandler 是服务端按操作生成修图的接口（edit-ops、preview-ops 菜单同保存修图：image、files、scan、review 之一；files:from-ops
// 同上传：scan、files）。
type EditHandler struct {
	ed    *Editor
	files *file.Service
}

// NewEditHandler 建 EditHandler。
func NewEditHandler(ed *Editor, files *file.Service) *EditHandler {
	return &EditHandler{ed: ed, files: files}
}

// Routes 注册路由。
func (h *EditHandler) Routes(r *httpx.Router, g *auth.Gate) {
	editors := g.AnyMenu(auth.MenuImage, auth.MenuFiles, auth.MenuScan, auth.MenuReview)
	r.Handle("POST /api/files/{fid}/edit-ops", g.InProject(editors, auth.ByPath("fid", h.files.ProjectOfFile)), h.edit)
	r.Handle("POST /api/files/{fid}/preview-ops", g.InProject(editors, auth.ByPath("fid", h.files.ProjectOfFile)), h.preview)
	// 批量存成新文件（M30-3）：菜单同上传（scan、files）。
	scanOrFiles := g.AnyMenu(auth.MenuScan, auth.MenuFiles)
	r.Handle("POST /api/folders/{id}/files:from-ops", g.InProject(scanOrFiles, auth.ByPath("id", h.files.ProjectOfFolder)), h.toFolder)
}

func (h *EditHandler) edit(w http.ResponseWriter, r *http.Request) error {
	fid, err := httpx.PathUUID(r, "fid")
	if err != nil {
		return err
	}
	var in EditInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		return err
	}
	ctx := context.WithoutCancel(r.Context())
	out, err := h.ed.EditByOps(ctx, auth.Current(ctx).UserID, auth.ProjectID(ctx), fid, in)
	if err != nil {
		return imageapi.MapError(w, r, err)
	}
	status := http.StatusOK
	if out.Changed {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
	return nil
}

func (h *EditHandler) preview(w http.ResponseWriter, r *http.Request) error {
	fid, err := httpx.PathUUID(r, "fid")
	if err != nil {
		return err
	}
	var in PreviewInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		return err
	}
	res, data, err := h.ed.PreviewByOps(r.Context(), fid, in)
	if err != nil {
		return imageapi.MapError(w, r, err)
	}
	return imageapi.WritePreview(w, r, res, data)
}
