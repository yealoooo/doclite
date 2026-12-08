// Package bridge 是页面和壳之间的约定（client/BRIDGE.md）里两边共用的小类型：命令失败时交给页面的错误 [Error]，
// 参数里的 UUID [ID]。叶子包：会话代理、修图服务、批量执行器都用它，彼此不必互相引用。
package bridge

// Error 是命令失败时交给页面的错误，页面收到的是 `{kind, message}`（web/src/lib/shell.ts 的 ShellError），
// 有的命令另给 `code`（见 client/BRIDGE.md 各命令）。
type Error struct {
	// Kind：not_configured（还没配置服务器）、invalid_request（参数不对）、network（连不上、中途断开）、
	// internal（壳内部出错）、unsupported（这个版本的壳还没有这个功能）。
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// Code 是更细的错误码（界面按它给特定的提示，例如修图的 too_large）；没有时不写。
	Code string `json:"code,omitempty"`
	// Detail 是只写进日志的细节（原始错误，可能带本机路径），不给页面。
	Detail string `json:"-"`
}

func (e *Error) Error() string { return e.Kind + ": " + e.Message }

// 错误种类。
const (
	KindNotConfigured  = "not_configured"
	KindInvalidRequest = "invalid_request"
	KindNetwork        = "network"
	KindInternal       = "internal"
	KindUnsupported    = "unsupported"
)

// New 是带错误码的错误。
func New(kind, code, msg string) *Error { return &Error{Kind: kind, Code: code, Message: msg} }

// Invalid 是带错误码的 invalid_request（界面按 code 给特定的提示）。
func Invalid(code, msg string) *Error { return New(KindInvalidRequest, code, msg) }

// InvalidRequest 是参数不对的错误。
func InvalidRequest(msg string) *Error { return &Error{Kind: KindInvalidRequest, Message: msg} }

// NotConfigured 是还没配置服务器的错误。
func NotConfigured() *Error {
	return &Error{Kind: KindNotConfigured, Message: "还没有配置服务器地址"}
}

// Network 是连不上服务器、连接中断的错误。
func Network(msg string) *Error { return &Error{Kind: KindNetwork, Message: msg} }

// Internal 是壳内部出错。
func Internal(msg string) *Error { return &Error{Kind: KindInternal, Message: msg} }

// InternalDetail 是壳内部出错：页面只看到一句概括，原始错误（可能带本机路径）只写进日志（Bridge.Invoke 记）。
func InternalDetail(summary string, err error) *Error {
	e := &Error{Kind: KindInternal, Message: summary + "（详情见客户端日志）"}
	if err != nil {
		e.Detail = err.Error()
	}
	return e
}
