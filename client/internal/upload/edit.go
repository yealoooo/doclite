package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"strconv"
	"time"

	"doclite/client/internal/proxy"
)

// 修图的上传（requirements 5.12，M12-2）：壳从原图生成修好的图（内存里），带会话 multipart 发到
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
	Error         *RescanFailure
	CoverRejected *string
	Attempts      int
}

// editBody 是请求体除修好的图以外的部分（前面几个字段和 file 的段头、结尾）。
func editBody(in EditInput) (prefix, suffix []byte, contentType string, err error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range [][2]string{
		{"expected_version_no", strconv.FormatInt(in.ExpectedVersionNo, 10)},
		{"edit_ops", string(in.EditOps)},
		{"content_sha256", in.SHA256},
	} {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, nil, "", err
		}
	}
	if in.Cover != nil {
		part, err := w.CreatePart(fileHeader("cover", "cover.jpg", "image/jpeg"))
		if err != nil {
			return nil, nil, "", err
		}
		if _, err := part.Write(in.Cover); err != nil {
			return nil, nil, "", err
		}
	}
	if _, err := w.CreatePart(fileHeader("file", in.FileName, "application/octet-stream")); err != nil {
		return nil, nil, "", err
	}
	return buf.Bytes(), []byte("\r\n--" + w.Boundary() + "--\r\n"), w.FormDataContentType(), nil
}

// Edit 把修好的图传到 fileID（server 是要传到的服务器）。progress 收已发出的图片字节数（最多每 200 毫秒一次，
// 最后一次是全部）。返回的 error 只有 [UserError]（服务器地址换了）和组请求体失败；server 的回答在 EditUpload 里。
func (c *Client) Edit(ctx context.Context, server, fileID string, in EditInput, progress func(sent, size int64)) (*EditUpload, error) {
	out := &EditUpload{}
	size := int64(len(in.Data))
	for {
		out.Attempts++
		prefix, suffix, ct, err := editBody(in)
		if err != nil {
			return nil, err
		}
		var last time.Time
		progress(0, size)
		raw, err := c.send(ctx, server, "/api/files/"+fileID+"/edit", bytes.NewReader(in.Data), func(r io.Reader) io.Reader {
			return io.MultiReader(bytes.NewReader(prefix), r, bytes.NewReader(suffix))
		}, int64(len(prefix))+size+int64(len(suffix)), ct, func(sent int64) {
			if now := time.Now(); now.Sub(last) >= rescanProgressEvery && sent < size {
				last = now
				progress(sent, size)
			}
		})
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
			out.Error = &RescanFailure{Status: ae.Status, Code: ae.Code, Message: ae.Message, Details: ae.Details}
			return out, nil
		}
		if errors.Is(err, proxy.ErrServerChanged) || errors.Is(err, errNoServer) {
			return nil, &UserError{"服务器地址换了，没有上传"}
		}
		msg := err.Error()
		var ne *NetError
		if errors.As(err, &ne) {
			if me := c.probeSession(ctx, server); me != nil {
				out.Error = &RescanFailure{Status: me.Status, Code: me.Code, Message: me.Message, Details: me.Details}
				return out, nil
			}
			msg = ne.Msg
		}
		out.Error = &RescanFailure{Status: 0, Code: ErrCodeNetwork, Message: msg}
		return out, nil
	}
}
