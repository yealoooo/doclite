package serverapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
)

// maxMixedResponse 是 multipart/mixed 响应（JSON + 图）最多读多少：全尺寸的图也装得下。
const maxMixedResponse = 512 << 20

// PostMixed 带会话发 POST（body 的类型是 contentType），响应是 multipart/mixed 两段（M31：服务端的"应用"、处理）：第一段 JSON 原样给
// head，第二段是图。2xx 以外是 *APIError；连不上是 *NetError；服务器换了同 [Client.GetJSON]。
func (c *Client) PostMixed(ctx context.Context, expect, path, contentType string, body []byte) (head json.RawMessage, data []byte, err error) {
	var respType string
	_, raw, err := c.doRaw(ctx, Request{Method: http.MethodPost, Path: path, Expect: expect, Body: bytes.NewReader(body),
		Length: int64(len(body)), ContentType: contentType, MaxResponse: maxMixedResponse, RespType: &respType})
	if err != nil {
		return nil, nil, err
	}
	_, params, err := mime.ParseMediaType(respType)
	if err != nil || params["boundary"] == "" {
		return nil, nil, errors.New("服务器的响应格式不对（不是 multipart/mixed）")
	}
	mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	var parts [][]byte
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, errors.New("服务器的响应格式不对：" + err.Error())
		}
		b, err := io.ReadAll(p)
		if err != nil {
			return nil, nil, err
		}
		parts = append(parts, b)
	}
	if len(parts) != 2 {
		return nil, nil, errors.New("服务器的响应格式不对（应是 JSON 和图两段）")
	}
	return parts[0], parts[1], nil
}

// PostJSONMixed 同 [Client.PostMixed]，请求体是 v 的 JSON。
func (c *Client) PostJSONMixed(ctx context.Context, expect, path string, v any) (json.RawMessage, []byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return c.PostMixed(ctx, expect, path, "application/json", b)
}
