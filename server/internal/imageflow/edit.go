package imageflow

// 修图的正式生成在服务端（M30-1，用户 2026-12-11："参数在客户端调，实际处理在服务端"）：客户端调参数、在缩小图上看预览，点"完成"时
// 把打开时的版本号和操作列表发过来，这里读当前版本（参数是合成的起点）和它的原图、按操作合成和生成全尺寸的新版本和封面
// （图像接口 imageapi.Service.Process，同文件夹自动处理），经保存修图同一条路存（review.Service.Edit：审核状态、件的标记、日志、事件
// 都一样）。参数和当前版本一样时不存，返回 changed: false。
//
//	POST /api/files/{fid}/edit-ops {expected_version_no, ops, batch_id?} → 201 {changed: true, version, image, cover, edit_ops, results, elapsed_ms}
//	                                                                     → 200 {changed: false, edit_ops, results, elapsed_ms}
//
// batch_id（M30-2，客户端的批量存到原位置时带，≤ 64 字符）写进 edit_ops.batch_id 和日志（撤销、续做时认"这一批生成的版本"）；
// results 和 ops 一一对应（同预览的 results：applied、nothing、not_applicable、unavailable 带原因）。
//
// 错误：菜单 403 → 项目 404 / 403 → 参数 400（ops 不对 invalid_input、details.field 是 ops）→ 文件不在 404、版本不对 409 conflict →
// 图像接口的错（同 POST /api/imaging/process：忙、超时 503 busy，太大 413，原图解不了 415 / 400）。
//
// 读完请求以后不受客户端断开影响（同 POST /api/files/{fid}/edit 收完请求体之后）：生成、存版本做完，客户端重连后看到新版本。

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// editTimeout 是服务端生成一页修图最长多久（含等图像接口的名额）：同时有批量、自动处理在跑时排队。
const editTimeout = 5 * time.Minute

// EditInput 是 POST /api/files/{fid}/edit-ops 的请求。
type EditInput struct {
	ExpectedVersionNo int             `json:"expected_version_no"`
	Ops               json.RawMessage `json:"ops"`
	BatchID           string          `json:"batch_id,omitempty"`
}

// EditImage 是生成的新版本的图（同客户端保存时报的）。
type EditImage struct {
	Format    string `json:"format"`
	MimeType  string `json:"mime_type"`
	ColorMode string `json:"color_mode"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	DPI       *int   `json:"dpi"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

// EditOutcome 是服务端生成修图的结果。Cover：generated（带上了封面）、not_generated（生成不了或不合规，存成没有封面的版本）。
type EditOutcome struct {
	Changed   bool                    `json:"changed"`
	Version   *review.VersionResponse `json:"version,omitempty"`
	Image     *EditImage              `json:"image,omitempty"`
	Cover     string                  `json:"cover,omitempty"`
	EditOps   json.RawMessage         `json:"edit_ops"`
	Results   []imageops.Result       `json:"results"`
	ElapsedMS int64                   `json:"elapsed_ms"`
}

// EditByOps 在服务端按操作列表生成一页修图、存成新版本（见文件开头；项目授权已经查过）。ctx 要已经脱离请求的取消。
func (a *Auto) EditByOps(ctx context.Context, userID, projectID, fileID uuid.UUID, in EditInput) (*EditOutcome, error) {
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
	if err := a.reviews.CheckEditable(ctx, projectID, fileID, in.ExpectedVersionNo); err != nil {
		return nil, err
	}
	cur, err := file.Current(ctx, a.pool, fileID)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, httpx.NotFound("文件不存在")
	}
	before, _, err := settingsOf(cur.EditOps)
	if err != nil {
		return nil, err
	}
	orig, err := file.SnapshotOf(ctx, a.pool, fileID, cur.OriginalID())
	if err != nil {
		return nil, err
	}
	if orig == nil {
		return nil, errors.New("找不到这一页的原图（内部错误）")
	}
	path, err := a.fetchObject(ctx, orig.StorageProfileID, orig.StorageKey)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(ctx, editTimeout)
	defer cancel()
	out := &EditOutcome{}
	var upload *file.Upload
	defer func() { upload.Close() }()
	err = a.imageAPI.Process(ctx, path, before, ops, imageapi.ProcessOptions{Wait: true, Cover: true},
		func(p *imageops.Processed) error {
			_ = os.Remove(path)
			raw, err := imageedit.EditOps(p.Settings, imageops.Steps(ops, p.Results), in.BatchID)
			if err != nil {
				return err
			}
			out.EditOps, out.Results = raw, p.Results
			if imageedit.Same(before, p.Settings) {
				return nil
			}
			if len(raw) > review.MaxEditOpsBytes {
				return httpx.Invalid("处理后的参数太长（%d 字节，上限 %d），存不了", len(raw), review.MaxEditOpsBytes)
			}
			u, err := a.files.ReceiveImage(bytes.NewReader(p.Data))
			if err != nil {
				return err
			}
			upload, out.Cover = u, "not_generated"
			switch {
			case p.CoverErr != nil:
				a.log.Warn("修图：封面没生成，存成没有封面的版本", "file_id", fileID, "error", p.CoverErr)
			case p.Cover != nil:
				if err := file.ValidateCover(p.Cover, u.Info); err != nil {
					a.log.Warn("修图：生成的封面不合规，存成没有封面的版本", "file_id", fileID, "error", err)
				} else {
					u.Cover, out.Cover = p.Cover, "generated"
				}
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if upload == nil {
		out.ElapsedMS = time.Since(started).Milliseconds()
		return out, nil
	}
	form := review.EditForm{ExpectedVersionNo: in.ExpectedVersionNo, EditOps: out.EditOps}
	if in.BatchID != "" {
		form.BatchID = in.BatchID
	}
	v, err := a.reviews.Edit(ctx, userID, projectID, fileID, form, upload)
	if err != nil {
		return nil, err
	}
	info := upload.Info
	out.Changed, out.Version = true, v
	out.Image = &EditImage{Format: string(info.Format), MimeType: info.Format.MIME(), ColorMode: string(info.ColorMode),
		Width: info.Width, Height: info.Height, Size: upload.Size, SHA256: hex.EncodeToString(upload.SHA256)}
	if info.DPI > 0 {
		dpi := info.DPI
		out.Image.DPI = &dpi
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	a.log.Info("修图已在服务端生成", "file_id", fileID, "version_no", v.VersionNo, "bytes", upload.Size, "ms", out.ElapsedMS)
	return out, nil
}

// settingsOf 是一版的修图参数（edit_ops.settings；原图、重扫、复制没有，是空的）。这个服务端不认识的写法（更新的引擎写的）409：
// 先升级服务器再修。
func settingsOf(raw []byte) (st imageedit.Settings, has bool, err error) {
	var ops struct {
		Settings json.RawMessage `json:"settings"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ops); err != nil {
			return imageedit.Settings{}, false, err
		}
	}
	if len(ops.Settings) == 0 || string(ops.Settings) == "null" {
		return imageedit.Settings{}, false, nil
	}
	if st, err = imageedit.ParseSettings(ops.Settings); err != nil {
		return imageedit.Settings{}, false, httpx.NewError(http.StatusConflict, "invalid_state", "这一页现在的参数这个服务器读不了（"+err.Error()+"），请先升级服务器")
	}
	return st, true, nil
}

// PreviewInput 是 POST /api/files/{fid}/preview-ops 的请求（M31-2）。
type PreviewInput struct {
	Ops        json.RawMessage `json:"ops"`
	BeforeCrop bool            `json:"before_crop"`
	// SnapshotID 不为空时看这一页的这个版本本来的样子（历史版本里点一版）：用它存着的图、不带参数，ops 要是 []。
	SnapshotID *uuid.UUID `json:"snapshot_id"`
}

// PreviewByOps 是项目里的页的"应用"（M31-2）：读当前版本（参数是起点）和原图，在缩小图上按 ops 合成、生成预览，不存（imageapi.Service.Preview）。
func (a *Auto) PreviewByOps(ctx context.Context, fileID uuid.UUID, in PreviewInput) (*imageapi.PreviewResult, []byte, error) {
	ops, err := imageops.Parse(in.Ops)
	if err != nil {
		return nil, nil, httpx.InvalidField("ops", "%s", err.Error())
	}
	cur, err := file.Current(ctx, a.pool, fileID)
	if err != nil {
		return nil, nil, err
	}
	if cur == nil {
		return nil, nil, httpx.NotFound("文件不存在")
	}
	before, has, err := settingsOf(cur.EditOps)
	if err != nil {
		return nil, nil, err
	}
	src, err := a.previewSource(ctx, fileID, cur, in, len(ops))
	if err != nil {
		return nil, nil, err
	}
	if in.SnapshotID != nil {
		cur, before, has = src, imageedit.Settings{}, false
	}
	path, err := a.fetchObject(ctx, src.StorageProfileID, src.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	defer os.Remove(path)
	res, data, err := a.imageAPI.Preview(ctx, path, before, has, ops, in.BeforeCrop)
	if err != nil {
		return nil, nil, err
	}
	sid, no := cur.ID.String(), cur.VersionNo
	res.VersionNo, res.SnapshotID = &no, &sid
	return res, data, nil
}

// previewSource 是预览用的图：平时是当前版本的原图；看某个版本（in.SnapshotID）时是那个版本存着的图（不能带操作）。
func (a *Auto) previewSource(ctx context.Context, fileID uuid.UUID, cur *file.Snapshot, in PreviewInput, nOps int) (*file.Snapshot, error) {
	id := cur.OriginalID()
	if in.SnapshotID != nil {
		if nOps > 0 {
			return nil, httpx.InvalidField("ops", "看某个版本时 ops 要是 []")
		}
		id = *in.SnapshotID
	}
	snap, err := file.SnapshotOf(ctx, a.pool, fileID, id)
	switch {
	case err != nil:
		return nil, err
	case snap == nil && in.SnapshotID != nil:
		return nil, httpx.NotFound("这一页没有这个版本")
	case snap == nil:
		return nil, errors.New("找不到这一页的原图（内部错误）")
	}
	return snap, nil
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
	res, data, err := h.auto.PreviewByOps(r.Context(), fid, in)
	if err != nil {
		return imageapi.HTTPError(w, r, err)
	}
	return h.auto.imageAPI.WritePreview(w, r, res, data)
}

// EditHandler 是服务端生成修图的接口（菜单同保存修图：image、files、scan、review 之一）。
type EditHandler struct {
	auto  *Auto
	files *file.Service
}

// NewEditHandler 建 EditHandler。
func NewEditHandler(auto *Auto, files *file.Service) *EditHandler {
	return &EditHandler{auto: auto, files: files}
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
	out, err := h.auto.EditByOps(ctx, auth.Current(ctx).UserID, auth.ProjectID(ctx), fid, in)
	if err != nil {
		return imageapi.HTTPError(w, r, err)
	}
	status := http.StatusOK
	if out.Changed {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
	return nil
}
