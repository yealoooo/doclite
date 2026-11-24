// Package sealdetect 是客户端的版面检测器（M19-6 印章，M21-3 照片；约定见 client/BRIDGE.md"图像处理的操作"的"找印章""找照片"）：
// 实现共用模块的 imageedit.LayoutDetector，带会话调服务端的检测接口（POST /api/imaging/detect，what=seals、photos）找章框、照片框，
// 合成操作时记进参数的 seals、photos（imaging/imageops），以后重新生成不再连服务端。章和照片要一起找时只发一个请求
// （what=seals,photos，服务端只跑一次版面模型）。
//
//   - 装在进程级的引擎环境里（internal/editenv 的 NewEnvWithLayout）。引擎环境是启动时建的，服务器地址和会话会变：每次调用时
//     取会话代理当前的服务器和 Cookie 罐（请求头同页面，响应的 Set-Cookie 照样记）。
//   - 送的图是交给它的预览缩小图，编码成 JPEG 质量 90（同一张图字节一样，比 PNG 小几倍）；服务端返回的框是这张图的像素。
//   - 检测器接口没有 ctx：一次最多 [Timeout]。
//   - 每次找之前先看最近一次能力查询的结果（[Detector.Status]，同一个服务器、[capsTTL] 以内；登录、退出、换服务器时 [Detector.Forget]）：
//     服务端说不能、旧服务端（404）时直接测不了，不传图。能力里没列着照片（M21-3 之前的服务端）或照片用不了时不问照片——旧服务端
//     不认识 photos，问了整个请求 400，印章也找不了。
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
	"slices"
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
	// ReasonNoPhotos：能力里没有照片（M21-3 之前的服务端）。照片测不了的原因不给人看（背景白化照常做），只写日志。
	ReasonNoPhotos  = "服务器没有找照片的功能"
	ReasonForbidden = "这个账号没有权限找印章"
	ReasonBusy      = "服务器正忙，这次没找印章（稍后再试）"
	ReasonTimeout   = "找印章超时（30 秒），这次没找"
	// ReasonLocal：本机图片不连服务端找印章（不问检测器，internal/detectcache 直接给）。
	ReasonLocal = "本机图片不连服务器找印章"
	// ReasonNoDetector：客户端没装印章检测器（imageops_seals 的回答；正常的壳、devshell 都装着）。
	ReasonNoDetector = "这个客户端不能找印章"
	reasonChanged    = "服务器地址换了，这次没找印章"
)

// Detector 带会话调服务端找印章、照片。可以并发用。
type Detector struct {
	sess    *proxy.Proxy
	http    *http.Client
	log     *slog.Logger
	timeout time.Duration

	mu   sync.Mutex
	caps *capsEntry
}

// capsEntry 是最近一次确定的能力查询结果：印章、照片各能不能找（不能时 reason 是原因）。
type capsEntry struct {
	server        string
	at            time.Time
	seals, photos availability
}

type availability struct {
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

// Status 是 imageops_seals：现问服务端现在能不能找印章（不能时 reason 是给人看的原因）。确定的回答（连同能不能找照片）记下来，
// 找的时候先看它。
func (d *Detector) Status(ctx context.Context) (ok bool, reason string) {
	ctx, cancel := context.WithTimeout(ctx, d.timeout+5*time.Second) // 服务端后台还在加载时最多等 30 秒才回答
	defer cancel()
	caps, reason := d.queryCaps(ctx)
	if caps == nil {
		return false, reason
	}
	return caps.seals.ok, caps.seals.reason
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

func (d *Detector) rememberCaps(c capsEntry) {
	c.at = time.Now()
	d.mu.Lock()
	d.caps = &c
	d.mu.Unlock()
}

// queryCaps 带会话问 GET /api/imaging/capabilities：印章、照片各能不能找。确定的回答（能、不能、旧服务端）记下来、返回；连不上、
// 没登录、服务端出错时不记，返回 nil 和原因。
func (d *Detector) queryCaps(ctx context.Context) (*capsEntry, string) {
	server := d.sess.Server()
	switch {
	case server == "":
		return nil, ReasonNoServer
	case !d.sess.HasSession():
		return nil, ReasonNoLogin
	}
	status, body, err := d.do(ctx, server, http.MethodGet, "/api/imaging/capabilities", nil, "")
	if err != nil {
		return nil, d.netReason(ctx, err)
	}
	c := capsEntry{server: server}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		c.seals, c.photos = availability{reason: ReasonOldServer}, availability{reason: ReasonOldServer}
		d.rememberCaps(c)
		return &c, ""
	default:
		return nil, statusReason(status, "回答能不能找印章")
	}
	var caps struct {
		Detectors []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"detectors"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		return nil, "服务器的回答格式不对，不能找印章"
	}
	c.seals, c.photos = availability{reason: ReasonNoFeature}, availability{reason: ReasonNoPhotos}
	for _, k := range caps.Detectors {
		a := availability{ok: k.Available}
		switch k.Name {
		case kindSeals:
			if !a.ok {
				a.reason = serverSide("印章", k.Reason)
			}
			c.seals = a
		case kindPhotos:
			if !a.ok {
				a.reason = serverSide("照片", k.Reason)
			}
			c.photos = a
		}
	}
	d.rememberCaps(c)
	return &c, ""
}

// 检测接口的 what（能力查询的 detectors 里同样的名字）。
const (
	kindSeals  = "seals"
	kindPhotos = "photos"
)

// DetectLayout 实现 imageedit.LayoutDetector：把 img 编码成 JPEG，带会话交给服务端的检测接口找 want 里服务端能找的几样（一个请求）。
// 框是 img 的像素。
func (d *Detector) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	if !want.Seals && !want.Photos {
		return imageedit.LayoutFound{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
	defer cancel()
	started := time.Now()
	out, status := d.detect(ctx, img, want)
	ms := time.Since(started).Milliseconds()
	for _, k := range []struct {
		name  string
		asked bool
		f     imageedit.FoundSet
	}{{"印章", want.Seals, out.Seals}, {"照片", want.Photos, out.Photos}} {
		switch {
		case !k.asked:
		case !k.f.OK:
			d.log.Info("找"+k.name+"：测不了", "reason", k.f.Reason, "status", status, "ms", ms)
		default:
			d.log.Debug("找"+k.name, "found", len(k.f.Boxes), "ms", ms)
		}
	}
	return out
}

// detect 是 DetectLayout 的过程：问了的每样各一个结果（测不了时 Reason 不为空）；status 是服务端的 HTTP 状态（没发出去为 0）。
func (d *Detector) detect(ctx context.Context, img *imageedit.Raster, want imageedit.LayoutWant) (out imageedit.LayoutFound, status int) {
	var ask []string // 要问服务端的几样
	if want.Seals {
		ask = append(ask, kindSeals)
	}
	if want.Photos {
		ask = append(ask, kindPhotos)
	}
	// fail：ask 里的几样都测不了、原因是 reason（已经定了的不动）。
	fail := func(reason string) imageedit.LayoutFound {
		for _, k := range ask {
			*pick(&out, k) = imageedit.FoundSet{Reason: reason}
		}
		return out
	}
	server := d.sess.Server()
	switch {
	case server == "":
		return fail(ReasonNoServer), 0
	case !d.sess.HasSession():
		return fail(ReasonNoLogin), 0
	}
	caps := d.cachedCaps(server)
	if caps == nil {
		var reason string
		if caps, reason = d.queryCaps(ctx); caps == nil {
			return fail(reason), 0
		}
	}
	// 服务端不能找的不问：旧服务端不认识 photos，问了整个请求 400，印章也找不了。
	ask = slices.DeleteFunc(ask, func(k string) bool {
		a := caps.seals
		if k == kindPhotos {
			a = caps.photos
		}
		if !a.ok {
			*pick(&out, k) = imageedit.FoundSet{Reason: a.reason}
		}
		return !a.ok
	})
	if len(ask) == 0 {
		return out, 0
	}
	if img == nil || img.W < 1 || img.H < 1 {
		for _, k := range ask {
			*pick(&out, k) = imageedit.FoundSet{OK: true}
		}
		return out, 0
	}
	body, contentType, err := encodeRequest(img, strings.Join(ask, ","))
	if err != nil {
		d.log.Warn("找印章、照片：编码送去的图出错", "err", err)
		return fail("客户端没能准备要送的图，这次没找印章"), 0
	}
	status, data, err := d.do(ctx, server, http.MethodPost, "/api/imaging/detect", body, contentType)
	if err != nil {
		return fail(d.netReason(ctx, err)), 0
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		d.rememberCaps(capsEntry{server: server, seals: availability{reason: ReasonOldServer},
			photos: availability{reason: ReasonOldServer}})
		return fail(ReasonOldServer), status
	case http.StatusServiceUnavailable:
		return fail(ReasonBusy), status
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		if msg := apiMessage(data); msg != "" {
			return fail("服务器不收这张图：" + msg), status
		}
		return fail(fmt.Sprintf("服务器不收这张图（HTTP %d）", status)), status
	default:
		return fail(statusReason(status, "找印章")), status
	}
	type items struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
		Items  []struct {
			X     float64 `json:"x"`
			Y     float64 `json:"y"`
			W     float64 `json:"w"`
			H     float64 `json:"h"`
			Score float64 `json:"score"`
		} `json:"items"`
	}
	var res struct {
		Width   int `json:"width"`
		Height  int `json:"height"`
		Results struct {
			Seals  *items `json:"seals"`
			Photos *items `json:"photos"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &res); err != nil || res.Width < 1 || res.Height < 1 {
		return fail("服务器的回答格式不对，这次没找印章"), status
	}
	// 框是送去的这张图的像素；宽高对不上（不会，保险起见）时按比例换。
	fx, fy := float64(img.W)/float64(res.Width), float64(img.H)/float64(res.Height)
	for _, k := range ask {
		r, name := res.Results.Seals, "印章"
		if k == kindPhotos {
			r, name = res.Results.Photos, "照片"
		}
		f := pick(&out, k)
		switch {
		case r == nil:
			*f = imageedit.FoundSet{Reason: "服务器的回答格式不对，这次没找" + name}
		case r.Status != "ok":
			*f = imageedit.FoundSet{Reason: serverSide(name, r.Reason)}
		default:
			*f = imageedit.FoundSet{OK: true, Boxes: make([]imageedit.FoundBox, 0, len(r.Items))}
			for _, it := range r.Items {
				f.Boxes = append(f.Boxes, imageedit.FoundBox{X: it.X * fx, Y: it.Y * fy, W: it.W * fx, H: it.H * fy, Score: it.Score})
			}
		}
	}
	return out, status
}

// pick 是 out 里 kind（seals、photos）那一样的结果。
func pick(out *imageedit.LayoutFound, kind string) *imageedit.FoundSet {
	if kind == kindPhotos {
		return &out.Photos
	}
	return &out.Seals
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

// serverSide 是服务端说找 what（印章、照片）用不了时给人看的原因（带服务端的原因）。
func serverSide(what, reason string) string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return "服务器上找" + what + "用不了"
	}
	return "服务器上找" + what + "用不了：" + reason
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

// encodeRequest 组检测请求：multipart 依次 what（seals、photos，逗号隔开）、image（img 编成 JPEG，文件名 seals.jpg）。
func encodeRequest(img *imageedit.Raster, what string) ([]byte, string, error) {
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, img.Image(), &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("what", what); err != nil {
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
