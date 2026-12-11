package serverapi

// 服务端的"应用"、处理（M31）：响应是 multipart/mixed 两段，先 JSON，后图。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
)

// maxMixedImage 是 multipart/mixed 响应里图那一段最多收多少（全尺寸的图也装得下）；JSON 那一段同 JSON 响应（4 MB）。
const maxMixedImage = 512 << 20

// PostJSONMixed 带会话发 POST，请求体是 v 的 JSON，响应是 multipart/mixed 两段：第一段 JSON 原样给 head，第二段是图。
// 2xx 以外是 *APIError；连不上、中途断开是 *NetError；服务器换了同 [Client.GetJSON]。
func (c *Client) PostJSONMixed(ctx context.Context, expect, path string, v any) (head json.RawMessage, data []byte, err error) {
	body, n := jsonBody(v)
	return c.doMixed(ctx, Request{Method: http.MethodPost, Path: path, Expect: expect, Body: body, Length: n,
		ContentType: "application/json"})
}

// PostFileMixed 同 [Client.PostJSONMixed]，请求体是 multipart/form-data：fields 按序各一个文本字段，最后是 image（本机文件
// filePath，边读边发、不读进内存；60 秒没有进展算中断）。本机文件打不开时是 [ErrLocalFile]（没有发）。
func (c *Client) PostFileMixed(ctx context.Context, expect, path string, fields [][2]string, filePath string) (head json.RawMessage, data []byte, err error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("%w：%w", ErrLocalFile, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("%w：%w", ErrLocalFile, err)
	}
	body, err := newBody(fields, nil, "image", filepath.Base(filePath), st.Size())
	if err != nil {
		return nil, nil, err
	}
	m := Multipart{Expect: expect, Path: path, Content: f, Assemble: body.Reader, Length: body.Length, ContentType: body.ContentType}
	err = m.send(ctx, func(ctx context.Context, r Request) error {
		head, data, err = c.doMixed(ctx, r)
		return err
	})
	return head, data, err
}

// doMixed 发 r，直接从响应体里一段一段读 multipart/mixed（不先把整个响应读进内存）。
func (c *Client) doMixed(ctx context.Context, r Request) (json.RawMessage, []byte, error) {
	resp, stage, err := c.open(ctx, r)
	if err != nil {
		return nil, nil, requestError(ctx, stage, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponse))
		if err != nil {
			return nil, nil, requestError(ctx, failRead, err)
		}
		return nil, nil, parseAPIError(resp.StatusCode, data)
	}
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return nil, nil, errors.New("服务器的响应格式不对（不是 multipart/mixed）")
	}
	mr := multipart.NewReader(resp.Body, params["boundary"])
	head, err := readPart(ctx, mr, maxJSONResponse)
	if err != nil {
		return nil, nil, err
	}
	data, err := readPart(ctx, mr, maxMixedImage)
	if err != nil {
		return nil, nil, err
	}
	if _, err := mr.NextPart(); err != io.EOF {
		return nil, nil, errors.New("服务器的响应格式不对（应是 JSON 和图两段）")
	}
	return head, data, nil
}

// readPart 读下一段，最多 limit 字节：超过时是明确的错误（不截断）。
func readPart(ctx context.Context, mr *multipart.Reader, limit int64) ([]byte, error) {
	p, err := mr.NextPart()
	if err == io.EOF {
		return nil, errors.New("服务器的响应格式不对（应是 JSON 和图两段）")
	}
	if err != nil {
		return nil, mixedReadError(ctx, err)
	}
	b, err := io.ReadAll(io.LimitReader(p, limit+1))
	if err != nil {
		return nil, mixedReadError(ctx, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("服务器的响应超过客户端收的上限（%d MB）", limit>>20)
	}
	return b, nil
}

// mixedReadError：读的时候连接断了、超时、取消是 *NetError（同 [Client.Do]），其余是格式不对。
func mixedReadError(ctx context.Context, err error) error {
	var ne net.Error
	if ctx.Err() != nil || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &ne) {
		return requestError(ctx, failRead, err)
	}
	return fmt.Errorf("服务器的响应格式不对：%w", err)
}
