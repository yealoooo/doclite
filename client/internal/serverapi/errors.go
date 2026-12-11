package serverapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// APIError 是 server 返回的错误（错误体 `{code, message, details?}`）。
type APIError struct {
	Status  int
	Code    string
	Message string
	Details json.RawMessage
}

func (e *APIError) Error() string { return fmt.Sprintf("HTTP %d %s：%s", e.Status, e.Code, e.Message) }

// LicenseBlocked：403 `license_expired`、`license_missing`（服务器的许可证到期或没有有效的许可证，非管理员的请求被拒）。
// 和会话失效一样，不是这个请求本身的问题。
func (e *APIError) LicenseBlocked() bool {
	return e.Status == http.StatusForbidden && (e.Code == "license_expired" || e.Code == "license_missing")
}

// Failure 是交给页面的 server 的拒绝（重扫件、修图保存的结果里的 error；status 0 表示连不上服务器）。
type Failure struct {
	Status  int             `json:"status"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details"`
}

// Failure 是 e 交给页面的样子。
func (e *APIError) Failure() *Failure {
	return &Failure{Status: e.Status, Code: e.Code, Message: e.Message, Details: e.Details}
}

func parseAPIError(status int, data []byte) *APIError {
	var body struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details"`
	}
	e := &APIError{Status: status}
	if json.Unmarshal(data, &body) == nil && body.Code != "" {
		e.Code, e.Message, e.Details = body.Code, body.Message, body.Details
		if string(e.Details) == "null" {
			e.Details = nil
		}
		return e
	}
	e.Code = fmt.Sprintf("http_%d", status)
	e.Message = fmt.Sprintf("服务器返回 HTTP %d", status)
	return e
}

// NetError 是连不上服务器、请求中途断开、超时。Msg 是给人看的说法，Err 是原始的错误。
type NetError struct {
	Msg string
	Err error
}

func (e *NetError) Error() string { return e.Msg }
func (e *NetError) Unwrap() error { return e.Err }

// ErrNoServer：还没配置服务器，没有发。
var ErrNoServer = errors.New("还没有配置服务器地址")

// ErrServerChanged：发出去之前发现服务器换了（罐所属的服务器不是这个请求要去的那个），没有发。
var ErrServerChanged = errors.New("服务器地址换了")

// ErrLocalFile：要发的本机文件读不了（[Client.PostFileMixed]，没有发）。
var ErrLocalFile = errors.New("读不了本机文件")

// ServerChanged：err 是"服务器地址换了（或还没配置），没有发"。
func ServerChanged(err error) bool {
	return errors.Is(err, ErrServerChanged) || errors.Is(err, ErrNoServer)
}

// CancelReason 是调用方主动取消请求时给人看的原因：用 context.WithCancelCause 取消、原因是它时，[DescribeRequestError] 照它说。
type CancelReason string

func (r CancelReason) Error() string { return string(r) }

// DescribeRequestError 是请求没有回答时给人看的一句话：ctx 已经结束时是"请求已取消"（取消的原因是 [CancelReason] 时照它说），
// 否则同 [DescribeNetError]。
func DescribeRequestError(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		var r CancelReason
		if errors.As(context.Cause(ctx), &r) {
			return string(r)
		}
		return "请求已取消"
	}
	return DescribeNetError(err)
}

// DescribeNetError 把连不上的原因写成给人看的一句话（会话代理、壳自己发的请求、版面检测共用；不看 ctx 的见 [DescribeRequestError]）。
func DescribeNetError(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "连接服务器超时"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "找不到这个服务器（主机名不对，或网络不通）"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "actively refused"):
		return "服务器拒绝连接（服务没有运行，或端口不对）"
	case strings.Contains(msg, "no route to host"), strings.Contains(msg, "network is unreachable"):
		return "网络不通，连不到服务器"
	case strings.Contains(msg, "no such host"):
		return "找不到这个服务器（主机名不对，或网络不通）"
	case strings.Contains(msg, "connection reset"), strings.Contains(msg, "EOF"), strings.Contains(msg, "broken pipe"):
		return "和服务器的连接被断开"
	}
	return "无法连接服务器：" + msg
}

// CodeNetwork 是连不上服务器时 [Failure] 的 code（status 0）。
const CodeNetwork = "network"
