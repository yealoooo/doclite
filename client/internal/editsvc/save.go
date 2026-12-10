package editsvc

// 保存的结果（imageops_save 用）：M30-1 起项目里的页由 server 生成（POST /api/files/{fid}/edit-ops，见 ops.go 的 opsSave），
// 这里是结果的写法（同原来客户端生成、上传时的，界面不用改）。

import (
	"encoding/json"

	"doclite/client/internal/serverapi"
	"doclite/client/internal/upload"
)

// EditTimings 是保存的各阶段耗时（毫秒）：M30-1 起服务端生成，都是 0（只看 elapsed_ms）。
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
