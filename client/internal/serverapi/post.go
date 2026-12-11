package serverapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

// errStalled：发送图片时 60 秒没有进展（取消请求的原因，连不上的说法里照它说）。
var errStalled = CancelReason("上传中断：60 秒没有进展")

// stallTimeout：发送图片时这么久没有进展就断开重来；stallTick 是看门狗多久看一次（测试里调小）。
var (
	stallTimeout = 60 * time.Second
	stallTick    = time.Second
)

// Multipart 是一个 multipart 的 POST（上传、重扫、存成新文件、本机图片的处理）。
type Multipart struct {
	// Expect 是要发到的服务器；Path 在 /api/ 下。
	Expect string
	Path   string
	// Content 是图片的内容（进度数的、看卡住没有的就是它）；Assemble 把它拼成完整的请求体（长度 Length，类型 ContentType）。
	Content     io.Reader
	Assemble    func(io.Reader) io.Reader
	Length      int64
	ContentType string
	// Progress（可为 nil）收已发出的图片字节数。
	Progress func(sent int64)
}

// PostMultipart 发 m：发送图片时 60 秒没有进展就断开（errStalled）。返回 2xx 的响应体；错误同 [Client.Do]。
func (c *Client) PostMultipart(ctx context.Context, m Multipart) (json.RawMessage, error) {
	var out json.RawMessage
	err := m.send(ctx, func(ctx context.Context, r Request) error {
		_, err := c.Do(ctx, r, &out)
		return err
	})
	return out, err
}

// send 把 m 组成请求交给 do 发（do 用给它的 ctx）：发送图片时 60 秒没有进展就取消（原因 errStalled）。
func (m Multipart) send(ctx context.Context, do func(context.Context, Request) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	pr := &progressReader{r: m.Content, progress: m.Progress}
	pr.touch()
	// 看门狗：网络卡住时 Transport 停在写请求体上，读文件的 Read 不再被调用。
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(stallTick)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if !pr.sending() {
					continue
				}
				if time.Since(pr.last()) > stallTimeout {
					cancel(errStalled)
					return
				}
			}
		}
	}()

	// 整个请求体读到末尾才算发完：Assemble 拼的请求体读够图片的字节数就不再读它（multipart 的 exactReader），
	// progressReader 自己看不到 EOF；不这样的话等响应超过 stallTimeout 也会被当成卡住断开。
	body := &endReader{r: m.Assemble(pr), end: pr.done}
	err := do(ctx, Request{Method: http.MethodPost, Path: m.Path, Expect: m.Expect, Body: body, Length: m.Length,
		ContentType: m.ContentType})
	pr.done()
	return err
}

// progressReader 数已发出的图片字节数，记下最后一次有进展的时间。
type progressReader struct {
	r        io.Reader
	progress func(int64)

	mu       sync.Mutex
	sent     int64
	lastAt   time.Time
	finished bool
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.mu.Lock()
		p.sent += int64(n)
		p.lastAt = time.Now()
		sent := p.sent
		p.mu.Unlock()
		if p.progress != nil {
			p.progress(sent)
		}
	}
	if err == io.EOF {
		p.done()
	}
	return n, err
}

func (p *progressReader) touch() {
	p.mu.Lock()
	p.lastAt = time.Now()
	p.mu.Unlock()
}

func (p *progressReader) last() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastAt
}

// sending：图片还没发完（发完以后等响应不算卡住，由 ResponseHeaderTimeout 管）。
func (p *progressReader) sending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.finished
}

func (p *progressReader) done() {
	p.mu.Lock()
	p.finished = true
	p.mu.Unlock()
}

// endReader 读到 EOF 时调用 end。
type endReader struct {
	r   io.Reader
	end func()
}

func (e *endReader) Read(b []byte) (int, error) {
	n, err := e.r.Read(b)
	if err == io.EOF {
		e.end()
	}
	return n, err
}
