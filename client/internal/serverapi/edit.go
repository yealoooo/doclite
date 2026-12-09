package serverapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// 修图的上传（requirements 5.12）：壳从原图生成修好的图（内存里），带会话 multipart 发到
// `POST /api/files/{fid}/edit`，字段按序各一次：expected_version_no、edit_ops、content_sha256、cover（可选）、
// file（最后）。和重扫件一样：400 invalid_cover 去掉封面重传一次；连不上时先问一次 /api/me（会话失效、要升级、
// 许可证挡住就报那个错误）；server 的其他拒绝（409 conflict 这一页已经有新版本……）原样交回，不重试。

// EditInput 是一次修图上传的内容。
type EditInput struct {
	ExpectedVersionNo int64
	// EditOps 是 edit_ops 的 JSON（`{"engine","settings","batch_id"?}`）。
	EditOps []byte
	SHA256  string
	// Cover 为 nil 表示不带封面。
	Cover []byte
	// FileName 是 file 字段的文件名（server 不存，用 v.<ext>）；Data 是修好的图。
	FileName string
	Data     []byte
}

// EditUpload 是修图上传的结果：Result 是 server 的 201 响应（原样），Error 是 server 的拒绝（status 0 表示连不上）；
// 两个只有一个。CoverRejected 是 server 不收封面时它的说明（去掉封面重传了）。
type EditUpload struct {
	Result        json.RawMessage
	Error         *Failure
	CoverRejected *string
	Attempts      int
}

// editProgressEvery：上传进度最多每 200 毫秒报一次。
const editProgressEvery = 200 * time.Millisecond

// Edit 把修好的图传到 fileID（server 是要传到的服务器）。progress 收已发出的图片字节数（最多每 200 毫秒一次，
// 最后一次是全部）。返回的 error 只有服务器地址换了（[ServerChanged]）和组请求体失败；server 的回答在 EditUpload 里。
func (c *Client) Edit(ctx context.Context, server, fileID string, in EditInput, progress func(sent, size int64)) (*EditUpload, error) {
	out := &EditUpload{}
	size := int64(len(in.Data))
	for {
		out.Attempts++
		body, err := newBody([][2]string{
			{"expected_version_no", strconv.FormatInt(in.ExpectedVersionNo, 10)},
			{"edit_ops", string(in.EditOps)},
			{"content_sha256", in.SHA256},
		}, in.Cover, in.FileName, size)
		if err != nil {
			return nil, err
		}
		var last time.Time
		progress(0, size)
		raw, err := c.PostMultipart(ctx, Multipart{Expect: server, Path: "/api/files/" + fileID + "/edit",
			Content: bytes.NewReader(in.Data), Assemble: body.Reader, Length: body.Length, ContentType: body.ContentType,
			Progress: func(sent int64) {
				if now := time.Now(); now.Sub(last) >= editProgressEvery && sent < size {
					last = now
					progress(sent, size)
				}
			}})
		if err == nil {
			progress(size, size)
			out.Result = raw
			return out, nil
		}
		var ae *APIError
		if errors.As(err, &ae) {
			if ae.Code == "invalid_cover" && in.Cover != nil {
				in.Cover = nil
				msg := ae.Message
				out.CoverRejected = &msg
				continue
			}
			out.Error = ae.Failure()
			return out, nil
		}
		if ServerChanged(err) {
			return nil, err
		}
		msg := err.Error()
		var ne *NetError
		if errors.As(err, &ne) {
			if me := c.ProbeSession(ctx, server); me != nil {
				out.Error = me.Failure()
				return out, nil
			}
			msg = ne.Msg
		}
		out.Error = &Failure{Status: 0, Code: CodeNetwork, Message: msg}
		return out, nil
	}
}
