package editsvc

// 图像处理的操作（能力 imageops；约定见 client/BRIDGE.md 的"图像处理的操作"）：界面给一串操作，服务端叠到这一页当前的参数上
// （imaging/imageops，单页预览、单页保存、批量同一份）、自动的自己测、生成（M31）。来源除了项目里的页，还可以是这一组本机图片
// （local.go：图随请求传给服务端）。壳只在本机校验操作列表（不对的不发）、留预览图、交回结果。

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"doclite/client/internal/bridge"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageops"
)

// opsState 是 imageops 的状态：这一组本机图片、选过的输出文件夹、版本差异的缓存。
type opsState struct {
	mu         sync.Mutex
	local      map[string]*localImage
	thumbBytes int64
	// dropped 是拖进图像处理页、页面还没取走的路径。
	dropped []string
	// dirs 是选过的输出文件夹（编号 → 路径），dirOrder 是先后。
	dirs     map[string]string
	dirOrder []string
	// userID 是上次登录成功的用户（换了用户时丢掉不存盘的批）。
	userID string
	// diffs 是算过的版本差异（versions.go）。
	diffs diffCache
	// saving：正在保存一页（[Service.OpsSave] 同时只做一个）。
	saving atomic.Bool
}

// Source 是 imageops_preview 的 source、imageops_batch_start 的 sources 的一项（BRIDGE.md 的 Source / BatchSource）：
// 项目里的页（fileId），或这一组本机图片里的一张（localId）。
type Source struct {
	FileID  bridge.ID `json:"fileId"`
	LocalID string    `json:"localId"`
	Name    string    `json:"name"`
}

// oneOf：fileId、localId 正好给了一个。
func (src Source) oneOf() bool { return src.FileID.Empty() != (src.LocalID == "") }

// OpsPreviewRequest 是 imageops_preview 的参数（旧的 fresh 不再有：页面带了也不看）。
type OpsPreviewRequest struct {
	Source Source `json:"source"`
	// Ops 是操作列表（JSON，imaging/imageops）。
	Ops json.RawMessage `json:"ops"`
	// BeforeCrop：画停在擦除、裁剪之前的整张（调整裁边时看的图，同 imageedit_preview 的 beforeCrop；M29-2）。
	BeforeCrop bool `json:"beforeCrop"`
}

// OpsPreview 是 imageops_preview：服务端合成 + 画预览（连续请求只保证最后一个）。结果是服务端回的 JSON（BRIDGE.md 的
// OpsPreview）原样，只在 preview 里填上 url。
func (s *Service) OpsPreview(ctx context.Context, r OpsPreviewRequest) (json.RawMessage, error) {
	res, err := s.opsPreview(ctx, r)
	if err != nil {
		return nil, opsError(err)
	}
	return res, nil
}

func (s *Service) opsPreview(ctx context.Context, r OpsPreviewRequest) (json.RawMessage, error) {
	if _, err := imageops.Parse(r.Ops); err != nil { // 先在本机校验（不对的不发）
		return nil, err
	}
	if !r.Source.oneOf() {
		return nil, bridge.InvalidRequest("source 要么是 fileId，要么是 localId")
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.opsPreview)
	defer done()
	server := s.api.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	head, data, err := s.serverPreview(ctx, server, r)
	if err != nil {
		return nil, previewError(ctx, err)
	}
	if !e.latest(&e.opsPreview, gen) {
		return nil, errSuperseded
	}
	var res map[string]json.RawMessage
	if err := json.Unmarshal(head, &res); err != nil || res == nil {
		return nil, bridge.InternalDetail("服务器的响应格式不对", err)
	}
	if res["preview"], err = e.withURL(res["preview"], data); err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

// serverPreview 发"应用"（M31-3：预览在服务端算）：项目里的页 POST /api/files/{fid}/preview-ops（服务端读当前版本和原图）；本机图片
// POST /api/imaging/preview，图随请求传（边读边发，服务端不存）。返回 JSON（同 OpsPreview，没有 url）和预览图。
func (s *Service) serverPreview(ctx context.Context, server string, r OpsPreviewRequest) (json.RawMessage, []byte, error) {
	if r.Source.LocalID == "" {
		body := map[string]any{"ops": r.Ops, "before_crop": r.BeforeCrop}
		return s.api.PostJSONMixed(ctx, server, "/api/files/"+r.Source.FileID.String()+"/preview-ops", body)
	}
	img := s.ops.localImage(r.Source.LocalID)
	if img == nil {
		return nil, nil, errNoLocalImage
	}
	fields := [][2]string{{"ops", string(r.Ops)}}
	if r.BeforeCrop {
		fields = append(fields, [2]string{"before_crop", "true"})
	}
	head, data, err := s.api.PostFileMixed(ctx, server, "/api/imaging/preview", fields, img.path)
	if errors.Is(err, serverapi.ErrLocalFile) {
		return nil, nil, bridge.Invalid("io", "读不了这张本机图片（可能被移走或改动了）")
	}
	return head, data, err
}

// previewError 把"应用"的错误换成给页面的：服务端说 ops 不对（400 invalid_input，details.field 是 ops）是 invalid_ops，别的同取
// snapshots 的（[snapshotsError]：server 的其他拒绝带它的 code，比如 413 payload_too_large、万一还有的 503 busy）。
func previewError(ctx context.Context, err error) error {
	var be *bridge.Error
	if errors.As(err, &be) {
		return err
	}
	var ae *serverapi.APIError
	if errors.As(err, &ae) && ae.Code == "invalid_input" {
		var d struct {
			Field string `json:"field"`
		}
		if json.Unmarshal(ae.Details, &d) == nil && d.Field == "ops" {
			return bridge.Invalid(imageops.CodeInvalidOps, ae.Message)
		}
	}
	return snapshotsError(ctx, err)
}

// OpsSaveRequest 是 imageops_save 的参数。
type OpsSaveRequest struct {
	FileID bridge.ID `json:"fileId"`
	// ExpectedVersionNo 是打开时的当前版本号。
	ExpectedVersionNo int64           `json:"expectedVersionNo"`
	Ops               json.RawMessage `json:"ops"`
}

// OpsSaveOutcome 是 imageops_save 的结果（BRIDGE.md）：changed 是服务端存了新版本；存了时 result 是新版本（server 响应里的
// version，原样）；server 拒绝时 error 是它的错误（原样，连不上 status 0、code network）；参数没变时 result、error 都是 null。
type OpsSaveOutcome struct {
	Changed bool               `json:"changed"`
	Result  json.RawMessage    `json:"result"`
	Error   *serverapi.Failure `json:"error"`
}

// OpsSave 是 imageops_save（M30-1 起生成在服务端）：在本机校验 ops 后把打开时的版本号和操作列表发给 server
// （POST /api/files/{fid}/edit-ops），服务端读当前版本和原图、合成、生成新版本和封面、存好。版本不对（409 conflict）、参数不对这些
// server 的拒绝原样放进结果的 error。同时只保存一页。不跟页面的调用一起取消（同重扫件）：页面重载了也做完。期间发一次
// imageedit:progress（phase processing）。
func (s *Service) OpsSave(r OpsSaveRequest) (*OpsSaveOutcome, error) {
	if !r.FileID.Valid() {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	if r.ExpectedVersionNo < 1 {
		return nil, bridge.InvalidRequest("expectedVersionNo 要是打开时的当前版本号")
	}
	if _, err := imageops.Parse(r.Ops); err != nil {
		return nil, opsError(err)
	}
	if !s.ops.saving.CompareAndSwap(false, true) {
		return nil, bridge.Invalid("busy", "正在保存另一页，请等它保存完")
	}
	defer s.ops.saving.Store(false)
	server := s.api.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	started := time.Now()
	fid := r.FileID.String()
	s.emit("imageedit:progress", map[string]any{"file_id": fid, "phase": "processing", "sent": 0, "size": 0})
	ctx, cancel := context.WithTimeout(context.Background(), serverapi.ImagingTimeout)
	defer cancel()
	body := map[string]any{"expected_version_no": r.ExpectedVersionNo, "ops": r.Ops}
	resp, err := s.api.PostJSON(ctx, server, "/api/files/"+fid+"/edit-ops", body)
	var ae *serverapi.APIError
	var ne *serverapi.NetError
	switch {
	case serverapi.ServerChanged(err):
		return nil, bridge.InvalidRequest("服务器地址换了，没有保存")
	case errors.As(err, &ae):
		s.log.Info("修图没有保存（服务端拒绝）", "file_id", fid, "status", ae.Status, "code", ae.Code)
		return &OpsSaveOutcome{Error: ae.Failure()}, nil
	case errors.As(err, &ne):
		s.log.Info("修图没有保存（连不上服务器）", "file_id", fid, "reason", ne.Msg)
		return &OpsSaveOutcome{Error: &serverapi.Failure{Code: serverapi.CodeNetwork, Message: ne.Msg}}, nil
	case err != nil:
		return nil, bridge.InternalDetail("保存修图出错", err)
	}
	var res struct {
		Changed bool            `json:"changed"`
		Version json.RawMessage `json:"version"`
	}
	if err := json.Unmarshal(resp, &res); err != nil || (res.Changed && len(res.Version) == 0) {
		return nil, bridge.InternalDetail("服务器的响应格式不对", err)
	}
	out := &OpsSaveOutcome{Changed: res.Changed}
	var v struct {
		VersionNo int64 `json:"version_no"`
		FileSize  int64 `json:"file_size"`
	}
	if res.Changed {
		out.Result = res.Version
		_ = json.Unmarshal(res.Version, &v)
	}
	s.log.Info("修图已保存（服务端生成）", "file_id", fid, "changed", res.Changed, "version_no", v.VersionNo,
		"bytes", v.FileSize, "ms", time.Since(started).Milliseconds())
	return out, nil
}
