package editsvc

// 保存（imageops_save 用）：从原图全尺寸生成、编码、算 sha、生成封面，带会话上传 POST /api/files/{fid}/edit（同重扫件，server
// 的拒绝原样交回）。同时只做一个；期间发 imageedit:progress。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"time"

	"doclite/client/internal/bridge"
	"doclite/client/internal/serverapi"
	"doclite/client/internal/upload"
	"doclite/imaging/cover"
	"doclite/imaging/imageedit"
)

// EditTimings 是保存的各阶段耗时（毫秒）。
type EditTimings struct {
	DownloadMS int64 `json:"download_ms"`
	DecodeMS   int64 `json:"decode_ms"`
	RenderMS   int64 `json:"render_ms"`
	EncodeMS   int64 `json:"encode_ms"`
	CoverMS    int64 `json:"cover_ms"`
	UploadMS   int64 `json:"upload_ms"`
}

// EditSaveOutcome 是保存的结果（imageops_save 的结果里带着它，client/BRIDGE.md），照 pick_and_rescan 的写法：server 收下时
// result 是它的响应（原样），拒绝时 error 是它的错误（原样，连不上 status 0、code network）。
type EditSaveOutcome struct {
	Result    json.RawMessage     `json:"result"`
	Error     *serverapi.Failure  `json:"error"`
	Format    string              `json:"format"`
	MimeType  string              `json:"mime_type"`
	ColorMode string              `json:"color_mode"`
	Width     int                 `json:"width"`
	Height    int                 `json:"height"`
	DPI       *int                `json:"dpi"`
	Size      int64               `json:"size"`
	SHA256    string              `json:"sha256"`
	Cover     upload.CoverOutcome `json:"cover"`
	Attempts  int                 `json:"attempts"`
	EditOps   json.RawMessage     `json:"edit_ops"`
	Timings   EditTimings         `json:"timings"`
	ElapsedMS int64               `json:"elapsed_ms"`
}

// saveJob 是保存一页：从 sid（原图快照）按 settings 生成，作为 fid 的新版本传到 server（版本号要还是 expected）。steps 是处理记录。
type saveJob struct {
	server   string
	fid, sid string
	expected int64
	settings imageedit.Settings
	steps    []imageedit.Step
}

// save 是保存：取原图 → 生成、编码、封面 → sha256 → 上传。返回的 error 是本机这一侧做不了；server 的回答在结果里。
func (s *Service) save(j saveJob) (*EditSaveOutcome, error) {
	started := time.Now()
	progress := func(phase string, sent, size int64) {
		s.emit("imageedit:progress", map[string]any{"file_id": j.fid, "phase": phase, "sent": sent, "size": size})
	}
	ops, err := imageedit.EditOps(j.settings, j.steps, "")
	if err != nil {
		return nil, err
	}
	out := &EditSaveOutcome{EditOps: ops}

	progress("downloading", 0, 0)
	t := time.Now()
	orig, ok, err := s.images.FetchOriginal(context.Background(), j.fid, j.sid)
	if !ok {
		return nil, errEditNotFound
	}
	if err != nil {
		return nil, err
	}
	out.Timings.DownloadMS = time.Since(t).Milliseconds()

	ctx, cancel := context.WithTimeout(context.Background(), editTimeout)
	defer cancel()
	var coverData []byte
	out.Cover = upload.CoverOutcome{Status: upload.CoverNotGenerated}
	p, err := s.env.Generate(ctx, orig.Path, j.settings, imageedit.GenerateOptions{
		Progress: func(phase string) { progress(phase, 0, 0) },
		Cover: func(img image.Image) {
			t := time.Now()
			data, err := cover.Encode(img, 1)
			ms := time.Since(t).Milliseconds()
			out.Timings.CoverMS = ms
			if err != nil {
				reason := err.Error()
				out.Cover.Reason = &reason
				return
			}
			coverData = data
			out.Cover = upload.CoverOutcome{Status: upload.CoverIncluded, MS: &ms}
		},
	})
	orig.Release()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(p.Data)
	out.SHA256 = hex.EncodeToString(sum[:])
	out.Format, out.MimeType = string(p.Output.Format), p.Output.Format.MIME()
	out.ColorMode = string(p.Output.ColorMode())
	out.Width, out.Height, out.DPI, out.Size = p.Width, p.Height, dpiPtr(p.DPI), int64(len(p.Data))
	out.Timings.DecodeMS, out.Timings.RenderMS, out.Timings.EncodeMS = p.DecodeMS, p.RenderMS, p.EncodeMS

	t = time.Now()
	up, err := s.api.Edit(context.Background(), j.server, j.fid, serverapi.EditInput{
		ExpectedVersionNo: j.expected, EditOps: ops, SHA256: out.SHA256, Cover: coverData,
		FileName: "v." + p.Output.Format.Ext(), Data: p.Data,
	}, func(sent, size int64) { progress("uploading", sent, size) })
	if err != nil {
		if serverapi.ServerChanged(err) {
			return nil, bridge.InvalidRequest("服务器地址换了，没有上传")
		}
		return nil, err
	}
	s.ops.forgetCurrent(j.fid) // 这一页的当前版本变了（或 409：已经被别人改了）
	out.Timings.UploadMS = time.Since(t).Milliseconds()
	out.Result, out.Error, out.Attempts = up.Result, up.Error, up.Attempts
	if up.CoverRejected != nil {
		ms := out.Cover.MS
		out.Cover = upload.CoverOutcome{Status: upload.CoverRejected, Reason: up.CoverRejected, MS: ms}
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	return out, nil
}
