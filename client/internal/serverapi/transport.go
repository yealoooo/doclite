// Package serverapi 是壳自己发给 server 的请求（上传队列、重扫件、修图的保存、批量处理、版面检测、版本对比）：和页面共用会话
// （同一个服务器、同一个 Cookie 罐、同一套请求头，见 [Session]），错误分成 server 的拒绝 [APIError]、连不上 [NetError]、
// 服务器地址换了 [ErrServerChanged]。连 server、存储的 HTTP 传输只有一个工厂 [NewTransport]：内网直连，不走 http_proxy。
package serverapi

import (
	"net"
	"net/http"
	"time"
)

// TransportOptions 是 [NewTransport] 的可调部分；其余固定：不走系统代理，保活 30 秒，空闲连接留 90 秒，TLS 握手最多 10 秒。
type TransportOptions struct {
	// DialTimeout：连上最多等多久。
	DialTimeout time.Duration
	// MaxIdleConnsPerHost：每个主机最多留几个空闲连接。
	MaxIdleConnsPerHost int
	// ResponseHeaderTimeout：发完请求后等响应头最多多久（0 不限）。
	ResponseHeaderTimeout time.Duration
	// DisableCompression：不让 Go 自动加 Accept-Encoding: gzip 再解压（流式转发、要原样字节时用）。
	DisableCompression bool
}

// NewTransport 建连 server 或存储的传输。都在内网：直连，不看 http_proxy 等环境变量（开发机上开着系统代理）。
func NewTransport(o TransportOptions) *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: o.DialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConnsPerHost:   o.MaxIdleConnsPerHost,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: o.ResponseHeaderTimeout,
		DisableCompression:    o.DisableCompression,
	}
}

// noRedirect：server 的接口不跳转，跳转了按原样交回。
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// NewHTTPClient 是用 [NewTransport] 的、不跟随跳转的客户端；timeout 是总时限（0 不限）。
func NewHTTPClient(o TransportOptions, timeout time.Duration) *http.Client {
	return &http.Client{Transport: NewTransport(o), Timeout: timeout, CheckRedirect: noRedirect}
}
