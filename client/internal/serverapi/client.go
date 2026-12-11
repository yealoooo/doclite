package serverapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Session 是和页面共用的会话（internal/proxy 的 Proxy）：当前的服务器、有没有会话 Cookie；给请求加上壳的请求头和
// Cookie（返回罐所属的服务器），记下响应里的 Set-Cookie。
type Session interface {
	Server() string
	HasSession() bool
	Attach(hr *http.Request) (server string, err error)
	Absorb(server string, resp *http.Response)
}

// Client 带会话发请求。可以并发用。
type Client struct {
	sess Session
	http *http.Client
	// retryWait 是 [Client.UploadData] 每次重试前等的时间（个数就是最多重试几次）；默认 uploadDataBackoff。
	retryWait []time.Duration
}

// DefaultTransport 是 [New] 的传输：上传原图可能要很久，不设总时限，等响应头最多 10 分钟（server 收完还要传 S3）；
// 发送时 60 秒没有进展算中断（见 [Client.PostMultipart]）。
var DefaultTransport = TransportOptions{DialTimeout: 10 * time.Second, MaxIdleConnsPerHost: 4,
	ResponseHeaderTimeout: 10 * time.Minute}

// ImagingTimeout 是请服务端处理一张图（"应用"以外：保存修图、存成新文件、本机图片的处理）最多等多久：服务端等处理的名额最多约
// 5 分钟，再加上生成和传图。修图服务、批量处理共用。
const ImagingTimeout = 10 * time.Minute

// New 建客户端（传输是 [DefaultTransport]）。
func New(sess Session) *Client { return NewWithTransport(sess, DefaultTransport) }

// NewWithTransport 建客户端，传输按 o（不设总时限）。
func NewWithTransport(sess Session, o TransportOptions) *Client {
	return &Client{sess: sess, http: NewHTTPClient(o, 0), retryWait: uploadDataBackoff}
}

// SetRetryWait 换 [Client.UploadData] 重试前等的时间（测试里用 0，不真等；个数就是最多重试几次）。
func (c *Client) SetRetryWait(waits ...time.Duration) { c.retryWait = waits }

// Server 是当前服务器。
func (c *Client) Server() string { return c.sess.Server() }

// HasSession：有没有会话 Cookie。
func (c *Client) HasSession() bool { return c.sess.HasSession() }

// maxJSONResponse：JSON 响应默认的上限。
const maxJSONResponse = 4 << 20

// Request 是一次请求。
type Request struct {
	Method string
	// Path 在 /api/ 下（壳自己拼）。
	Path string
	// Expect 不为空时，罐所属的服务器不是它就不发（[ErrServerChanged]）。
	Expect      string
	Body        io.Reader
	Length      int64
	ContentType string
	// MaxResponse 是响应体最多读多少（0 是 4 MB）。
	MaxResponse int64
}

// Send 带会话发一个请求、读完响应体：任何状态都返回状态码和响应体。没发出去时是 [ErrNoServer]、[ErrServerChanged]；
// 连不上、读响应体时中断返回原始的错误（[Client.Do] 换成 [NetError]）。
func (c *Client) Send(ctx context.Context, r Request) (int, []byte, error) {
	status, data, _, err := c.send(ctx, r)
	return status, data, err
}

// 请求在哪一步出的错（[Client.Do] 按它换成给人看的说法）。
type failStage int

const (
	failBefore failStage = iota // 没发出去
	failSend                    // 连不上、发送中断、等响应超时
	failRead                    // 读响应体时中断
)

func (c *Client) send(ctx context.Context, r Request) (status int, data []byte, stage failStage, err error) {
	resp, stage, err := c.open(ctx, r)
	if err != nil {
		return 0, nil, stage, err
	}
	defer resp.Body.Close()
	limit := r.MaxResponse
	if limit <= 0 {
		limit = maxJSONResponse
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return resp.StatusCode, nil, failRead, err
	}
	return resp.StatusCode, data, failBefore, nil
}

// open 带会话发 r，返回响应（调用方读完、关掉 Body）；出错时 stage 是哪一步（同 [Client.send]）。
func (c *Client) open(ctx context.Context, r Request) (*http.Response, failStage, error) {
	server := c.sess.Server()
	if server == "" {
		return nil, failBefore, ErrNoServer
	}
	if r.Expect != "" && r.Expect != server {
		return nil, failBefore, ErrServerChanged
	}
	hr, err := http.NewRequestWithContext(ctx, r.Method, server+r.Path, r.Body)
	if err != nil {
		return nil, failBefore, err
	}
	if r.Body != nil {
		hr.ContentLength = r.Length
		hr.Header.Set("Content-Type", r.ContentType)
	}
	hr.Header.Set("Accept", "application/json")
	// 加不上会话（罐在这期间换了服务器、清空了）也是服务器换了。
	if attached, err := c.sess.Attach(hr); err != nil || attached != server {
		return nil, failBefore, ErrServerChanged
	}
	resp, err := c.http.Do(hr)
	if err != nil {
		return nil, failSend, err
	}
	c.sess.Absorb(server, resp)
	return resp, failBefore, nil
}

// requestError 把 send、open 的错误换成 [Client.Do] 的：连不上、中途断开是 *NetError，没发出去的原样。
func requestError(ctx context.Context, stage failStage, err error) error {
	switch stage {
	case failSend:
		return &NetError{Msg: DescribeRequestError(ctx, err), Err: err}
	case failRead:
		return &NetError{Msg: "读取服务器的响应时连接中断", Err: err}
	}
	return err
}

// Do 发一个请求：2xx 时响应体解进 out（可为 nil），否则是 *APIError；连不上、中途断开是 *NetError；没发出去时同 [Client.Send]。
func (c *Client) Do(ctx context.Context, r Request, out any) (int, error) {
	status, data, err := c.doRaw(ctx, r)
	if err != nil {
		return status, err
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return status, fmt.Errorf("服务器的响应格式不对：%w", err)
		}
	}
	return status, nil
}

func jsonBody(v any) (io.Reader, int64) {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b), int64(len(b))
}

// GetJSON 带会话发 GET，返回 2xx 的响应体（≤ 4 MB）。批量处理、单页预览、版本对比用它取 `GET /api/files/{fid}/snapshots`。
// expect 是要发到的服务器。失败时是 *APIError（server 拒绝）、*NetError（连不上）或服务器换了（[ServerChanged]）。
func (c *Client) GetJSON(ctx context.Context, expect, path string) (json.RawMessage, error) {
	var out json.RawMessage
	_, err := c.Do(ctx, Request{Method: http.MethodGet, Path: path, Expect: expect}, &out)
	return out, err
}

// PostJSON 带会话发 POST JSON（同 [Client.GetJSON]），撤销批量用它发 `POST /api/files/{fid}/restore`。
func (c *Client) PostJSON(ctx context.Context, expect, path string, body any) (json.RawMessage, error) {
	r, n := jsonBody(body)
	var out json.RawMessage
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: path, Expect: expect, Body: r, Length: n,
		ContentType: "application/json"}, &out)
	return out, err
}

// doRaw 同 [Client.Do]，2xx 时原样返回响应体（不解 JSON）。
func (c *Client) doRaw(ctx context.Context, r Request) (int, []byte, error) {
	status, data, stage, err := c.send(ctx, r)
	if err != nil {
		return status, nil, requestError(ctx, stage, err)
	}
	if status < 200 || status > 299 {
		return status, nil, parseAPIError(status, data)
	}
	return status, data, nil
}

// LoginPath、LogoutPath 是登录、退出的接口（会话代理、图片缓存的来源记录、修图在登录、退出时要特别处理）。
const (
	LoginPath  = "/api/auth/login"
	LogoutPath = "/api/auth/logout"
)
