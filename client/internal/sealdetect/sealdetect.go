// Package sealdetect 是客户端的印章检测器（M19-6；约定见 client/BRIDGE.md"图像处理的操作"的"找印章"）：实现共用模块的
// imageedit.SealDetector，带会话调服务端的检测接口（POST /api/imaging/detect，what=seals）找章框，合成操作时记进参数的
// seals（imaging/imageops），以后重新生成不再连服务端。
//
//   - 装在进程级的引擎环境里（internal/editenv 的 NewEnvWithSeals）。引擎环境是启动时建的，服务器地址和会话会变：每次调用时
//     取会话代理当前的服务器和 Cookie 罐（请求头同页面，响应的 Set-Cookie 照样记）。
//   - 送的图是交给它的预览缩小图，编码成 JPEG 质量 90（同一张图字节一样，比 PNG 小几倍）；服务端返回的框是这张图的像素。
//   - 检测器接口没有 ctx：一次最多 [Timeout]。
//   - 每次找之前先看最近一次能力查询的结果（[Detector.Status]，同一个服务器、[capsTTL] 以内；登录、退出、换服务器时 [Detector.Forget]）：
//     服务端说不能、旧服务端（404）时直接测不了，不传图。
//   - 测不了时返回给人看的原因（不带路径、令牌），日志记一条。
package sealdetect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"doclite/client/internal/proxy"
	"doclite/imaging/imageedit"
)

const (
	// Timeout 是找一次印章的总时限（连上、问能力、传图、排队、找；服务端一页约 0.6～2 秒，忙时直接 503）。
	Timeout = 30 * time.Second
	// JPEGQuality 是送去的图的 JPEG 质量。
	JPEGQuality = 90
	// capsTTL：能力查询的结果留多久（只留确定的回答：能、不能、旧服务端）。
	capsTTL = 5 * time.Minute
	// maxResponse：检测、能力查询的响应最多读多少（都是很小的 JSON）。
	maxResponse = 1 << 20
)

// 给人看的原因（BRIDGE.md"找印章"的实现说明）。
const (
	ReasonNoServer  = "还没有配置服务器，不能找印章"
	ReasonNoLogin   = "没有登录（或登录已过期），不能找印章"
	ReasonOldServer = "服务器的版本太旧，不能找印章"
	ReasonNoFeature = "服务器没有找印章的功能"
	ReasonForbidden = "这个账号没有权限找印章"
	ReasonBusy      = "服务器正忙，这次没找印章（稍后再试）"
	ReasonTimeout   = "找印章超时（30 秒），这次没找"
	// ReasonLocal：本机图片不连服务端找印章（不问检测器，internal/detectcache 直接给）。
	ReasonLocal = "本机图片不连服务器找印章"
	// ReasonNoDetector：客户端没装印章检测器（imageops_seals 的回答；正常的壳、devshell 都装着）。
	ReasonNoDetector = "这个客户端不能找印章"
	reasonServerSide = "服务器上找印章用不了"
	reasonChanged    = "服务器地址换了，这次没找印章"
)

// Detector 带会话调服务端找印章。可以并发用。
type Detector struct {
	sess    *proxy.Proxy
	http    *http.Client
	log     *slog.Logger
	timeout time.Duration

	mu   sync.Mutex
	caps *capsEntry
}

// capsEntry 是最近一次确定的能力查询结果。
type capsEntry struct {
	server string
	at     time.Time
	ok     bool
	reason string
}

// New 建检测器：sess 是和页面共用的会话代理。
func New(sess *proxy.Proxy, log *slog.Logger) *Detector {
	tr := &http.Transport{
		Proxy:                 nil, // 内网直连 server，不走系统代理（同会话代理）
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 0,
	}
	return &Detector{
		sess: sess, log: log, timeout: Timeout,
		http: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// Forget 丢掉记下的能力（登录、退出、换服务器时：下一次找之前重新问）。
func (d *Detector) Forget() {
	d.mu.Lock()
	d.caps = nil
	d.mu.Unlock()
}

// Status 是 imageops_seals：现问服务端现在能不能找印章（不能时 reason 是给人看的原因）。确定的回答记下来，找印章时先看它。
func (d *Detector) Status(ctx context.Context) (ok bool, reason string) {
	ctx, cancel := context.WithTimeout(ctx, d.timeout+5*time.Second) // 服务端后台还在加载时最多等 30 秒才回答
	defer cancel()
	return d.queryCaps(ctx)
}

// cachedCaps 是 server 上记下的能力（没有、过期了为 nil）。
func (d *Detector) cachedCaps(server string) *capsEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c := d.caps; c != nil && c.server == server && time.Since(c.at) < capsTTL {
		v := *c
		return &v
	}
	return nil
}

func (d *Detector) rememberCaps(server string, ok bool, reason string) {
	d.mu.Lock()
	d.caps = &capsEntry{server: server, at: time.Now(), ok: ok, reason: reason}
	d.mu.Unlock()
}

// queryCaps 带会话问 GET /api/imaging/capabilities。确定的回答（能、不能、旧服务端）记下来；连不上、没登录、服务端出错时
// 不记。
func (d *Detector) queryCaps(ctx context.Context) (ok bool, reason string) {
	server := d.sess.Server()
	switch {
	case server == "":
		return false, ReasonNoServer
	case !d.sess.HasSession():
		return false, ReasonNoLogin
	}
	status, body, err := d.do(ctx, server, http.MethodGet, "/api/imaging/capabilities", nil, "")
	if err != nil {
		return false, d.netReason(ctx, err)
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		d.rememberCaps(server, false, ReasonOldServer)
		return false, ReasonOldServer
	default:
		return false, statusReason(status, "回答能不能找印章")
	}
	var caps struct {
		Detectors []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"detectors"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		return false, "服务器的回答格式不对，不能找印章"
	}
	ok, reason = false, ReasonNoFeature
	for _, c := range caps.Detectors {
		if c.Name == "seals" {
			ok, reason = c.Available, ""
			if !ok {
				reason = serverSide(c.Reason)
			}
		}
	}
	d.rememberCaps(server, ok, reason)
	return ok, reason
}

// DetectSeals 实现 imageedit.SealDetector：把 img 编码成 JPEG，带会话交给服务端的检测接口找印章。框是 img 的像素。
func (d *Detector) DetectSeals(img *imageedit.Raster) ([]imageedit.FoundSeal, bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
	defer cancel()
	started := time.Now()
	found, reason, status := d.detect(ctx, img)
	if reason != "" {
		d.log.Info("找印章：测不了", "reason", reason, "status", status, "ms", time.Since(started).Milliseconds())
		return nil, false, reason
	}
	d.log.Debug("找印章", "seals", len(found), "ms", time.Since(started).Milliseconds())
	return found, true, ""
}

// detect 是 DetectSeals 的过程；测不了时 reason 不为空，status 是服务端的 HTTP 状态（没发出去为 0）。
func (d *Detector) detect(ctx context.Context, img *imageedit.Raster) (found []imageedit.FoundSeal, reason string, status int) {
	server := d.sess.Server()
	switch {
	case server == "":
		return nil, ReasonNoServer, 0
	case !d.sess.HasSession():
		return nil, ReasonNoLogin, 0
	}
	if caps := d.cachedCaps(server); caps == nil {
		if ok, reason := d.queryCaps(ctx); !ok {
			return nil, reason, 0
		}
	} else if !caps.ok {
		return nil, caps.reason, 0
	}
	if img == nil || img.W < 1 || img.H < 1 {
		return []imageedit.FoundSeal{}, "", 0
	}
	body, contentType, err := encodeRequest(img)
	if err != nil {
		d.log.Warn("找印章：编码送去的图出错", "err", err)
		return nil, "客户端没能准备要送的图，这次没找印章", 0
	}
	status, data, err := d.do(ctx, server, http.MethodPost, "/api/imaging/detect", body, contentType)
	if err != nil {
		return nil, d.netReason(ctx, err), 0
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		d.rememberCaps(server, false, ReasonOldServer)
		return nil, ReasonOldServer, status
	case http.StatusServiceUnavailable:
		return nil, ReasonBusy, status
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		if msg := apiMessage(data); msg != "" {
			return nil, "服务器不收这张图：" + msg, status
		}
		return nil, fmt.Sprintf("服务器不收这张图（HTTP %d）", status), status
	default:
		return nil, statusReason(status, "找印章"), status
	}
	var res struct {
		Width   int `json:"width"`
		Height  int `json:"height"`
		Results struct {
			Seals *struct {
				Status string `json:"status"`
				Reason string `json:"reason"`
				Items  []struct {
					X     float64 `json:"x"`
					Y     float64 `json:"y"`
					W     float64 `json:"w"`
					H     float64 `json:"h"`
					Score float64 `json:"score"`
				} `json:"items"`
			} `json:"seals"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &res); err != nil || res.Results.Seals == nil || res.Width < 1 || res.Height < 1 {
		return nil, "服务器的回答格式不对，这次没找印章", status
	}
	s := res.Results.Seals
	if s.Status != "ok" {
		return nil, serverSide(s.Reason), status
	}
	// 框是送去的这张图的像素；宽高对不上（不会，保险起见）时按比例换。
	fx, fy := float64(img.W)/float64(res.Width), float64(img.H)/float64(res.Height)
	found = make([]imageedit.FoundSeal, 0, len(s.Items))
	for _, it := range s.Items {
		found = append(found, imageedit.FoundSeal{X: it.X * fx, Y: it.Y * fy, W: it.W * fx, H: it.H * fy, Score: it.Score})
	}
	return found, "", status
}

// do 带会话发一个请求，读完响应（最多 maxResponse）。罐所属的服务器已经不是 server 时不发。
func (d *Detector) do(ctx context.Context, server, method, path string, body []byte, contentType string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	hr, err := http.NewRequestWithContext(ctx, method, server+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		hr.ContentLength = int64(len(body))
		hr.Header.Set("Content-Type", contentType)
	}
	hr.Header.Set("Accept", "application/json")
	attached, err := d.sess.Attach(hr)
	if err != nil {
		return 0, nil, err
	}
	if attached != server {
		return 0, nil, errServerChanged
	}
	resp, err := d.http.Do(hr)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	d.sess.Absorb(server, resp)
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

var errServerChanged = errors.New("服务器地址换了")

// netReason 是请求没有回答时给人看的原因：超时、服务器换了、连不上。
func (d *Detector) netReason(ctx context.Context, err error) string {
	var pe *proxy.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ReasonTimeout
	case errors.Is(err, errServerChanged):
		return reasonChanged
	case errors.As(err, &pe) && pe.Kind == proxy.KindNotConfigured:
		return ReasonNoServer
	case errors.As(err, &pe):
		return pe.Message
	}
	return "连不上服务器，不能找印章：" + proxy.DescribeNetError(err)
}

// statusReason 是服务端回了别的状态时给人看的原因：401 没登录，403 没权限，其余写 HTTP 状态。what 是在做什么。
func statusReason(status int, what string) string {
	switch status {
	case http.StatusUnauthorized:
		return ReasonNoLogin
	case http.StatusForbidden:
		return ReasonForbidden
	case http.StatusServiceUnavailable:
		return ReasonBusy
	}
	return fmt.Sprintf("服务器没能%s（HTTP %d）", what, status)
}

// serverSide 是服务端说用不了时给人看的原因（带服务端的原因）。
func serverSide(reason string) string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return reasonServerSide
	}
	return reasonServerSide + "：" + reason
}

// apiMessage 是服务端错误体 `{code, message}` 里的 message（没有为空）。
func apiMessage(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	return strings.TrimSpace(e.Message)
}

// encodeRequest 组检测请求：multipart 依次 what=seals、image（img 编成 JPEG，文件名 seals.jpg）。
func encodeRequest(img *imageedit.Raster) ([]byte, string, error) {
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, img.Image(), &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("what", "seals"); err != nil {
		return nil, "", err
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="image"; filename="seals.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	w, err := mw.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := w.Write(pic.Bytes()); err != nil {
		return nil, "", err
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}
