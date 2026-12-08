package upload

import (
	"context"
	"errors"
	"os"

	"doclite/client/internal/serverapi"
)

// fileUpload 是把一个本机文件传上去（上传队列、重扫件）。
type fileUpload struct {
	// Expect 是要传到的服务器；Path 是 `/api/folders/{id}/files` 或 `/api/files/{fid}/rescan`。
	Expect string
	Path   string
	// File 是本机文件；FileName、SHA256、Size 是它的文件名、sha256、字节数。
	File     string
	FileName string
	SHA256   string
	Size     int64
	// Cover 为 nil 表示不带封面。
	Cover []byte
	// Progress（可为 nil）在发送原图的过程中被调用（已发出的原图字节数）。
	Progress func(sent int64)
}

// sendFile 把一个本机文件按 multipart（file_name、content_sha256、cover?、file）流式发出去。文件在发送过程中变短了返回
// [serverapi.ErrFileChanged]；读不了是 *localError；其余同 [serverapi.Client.Do]。
func sendFile(ctx context.Context, api *serverapi.Client, u fileUpload) (*serverapi.Ingested, error) {
	body, err := serverapi.NewBody(u.FileName, u.SHA256, u.Cover, u.Size)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(u.File)
	if err != nil {
		return nil, &localError{code: ErrCodeFileUnreadable, err: err}
	}
	defer f.Close()

	out, err := api.PostMultipart(ctx, serverapi.Multipart{Expect: u.Expect, Path: u.Path, Content: f, Assemble: body.Reader,
		Length: body.Length, ContentType: body.ContentType, Progress: u.Progress})
	if err != nil {
		if errors.Is(err, serverapi.ErrFileChanged) {
			return nil, serverapi.ErrFileChanged
		}
		return nil, err
	}
	return serverapi.ParseIngested(out)
}

// sendDroppingCover 是 [sendFile]；server 不收封面（400 invalid_cover）时去掉封面再传一次（封面可以缺，不能因封面丢页；
// 不算重试次数），dropped 收到 server 的说明。上传队列和重扫件共用。
func sendDroppingCover(ctx context.Context, api *serverapi.Client, u fileUpload, dropped func(msg string)) (*serverapi.Ingested, error) {
	for {
		ing, err := sendFile(ctx, api, u)
		var ae *serverapi.APIError
		if err != nil && u.Cover != nil && errors.As(err, &ae) && ae.Code == "invalid_cover" {
			u.Cover = nil
			dropped(ae.Message)
			continue
		}
		return ing, err
	}
}

// localError 是本机文件的问题（读不了、不见了、变了）。
type localError struct {
	code string
	err  error
}

func (e *localError) Error() string { return e.err.Error() }
func (e *localError) Unwrap() error { return e.err }
