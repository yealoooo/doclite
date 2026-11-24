// Package layoutdetect 是客户端的版面检测器（M19-6 印章，M21-3 照片；约定见 client/BRIDGE.md"图像处理的操作"的"找印章""找照片"）：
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
//   - 连不上、超时（M21-3 审查）：同一个服务器 [failTTL] 以内不再发请求，直接测不了（同一个原因）——服务器卡住、丢包时，换页、拖
//     滑块、批量的下一页不用每次都等到超时。[Detector.Status]（界面现问）不看它，问通了就清掉。
//   - 测不了时返回给人看的原因（不带路径、令牌；印章、照片各说各的），日志记一条。
package layoutdetect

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
	// Timeout 是找一次的总时限（连上、问能力、传图、排队、找）：服务端一页约 0.6～2 秒，版面模型一次跑一个、同时处理的满了直接
	// 503，排几页也在 10 秒以内；M21-3 审查从 30 秒改成 15 秒：背景白化的预览也要等它，服务器卡住时别让人等太久。
	Timeout = 15 * time.Second
	// dialTimeout：连上服务器最多等多久（内网）。
	dialTimeout = 5 * time.Second
	// JPEGQuality 是送去的图的 JPEG 质量。
	JPEGQuality = 90
	// capsTTL：能力查询的结果留多久（只留确定的回答：能、不能、旧服务端）。
	capsTTL = 5 * time.Minute
	// failTTL：连不上、超时之后，同一个服务器这么久里不再发请求、直接测不了（同一个原因）。30 秒：一次编辑里接着拖滑块、换档、
	// 撤销、批量处理下一页都在这里面，不用每次再等一个超时；过了再问，服务器好了自己就好了（登录、退出、换服务器时马上清掉）。
	failTTL = 30 * time.Second
	// maxResponse：检测、能力查询的响应最多读多少（都是很小的 JSON）。
	maxResponse = 1 << 20
)

// why 是测不了的原因，里面的 "{what}" 按要找的东西换成"印章""照片"（[why.of]）：同一次请求两样都测不了时各说各的。
type why string

func (w why) of(what string) string { return strings.ReplaceAll(string(w), "{what}", what) }

// 测不了的原因（两样共用）。
const (
	whyNoServer    why = "还没有配置服务器，不能找{what}"
	whyNoLogin     why = "没有登录（或登录已过期），不能找{what}"
	whyOldServer   why = "服务器的版本太旧，不能找{what}"
	whyForbidden   why = "这个账号没有权限找{what}"
	whyBusy        why = "服务器正忙，这次没找{what}（稍后再试）"
	whyTimeout     why = "找{what}超时（15 秒），这次没找"
	whyChanged     why = "服务器地址换了，这次没找{what}"
	whyBadReply    why = "服务器的回答格式不对，这次没找{what}"
	whyBadCaps     why = "服务器的回答格式不对，不能找{what}"
	whyEncode      why = "客户端没能准备要送的图，这次没找{what}"
	whyUnreachable why = "连不上服务器，不能找{what}"
)

// 给人看的印章的原因（imageops_seals 的回答、印章增强的 unavailable；BRIDGE.md"找印章"的实现说明）。照片的同样的原因把"印章"
// 换成"照片"，不给人看（背景白化、二值化照常做），只写日志。
var (
	ReasonNoServer  = whyNoServer.of("印章")
	ReasonNoLogin   = whyNoLogin.of("印章")
	ReasonOldServer = whyOldServer.of("印章")
	ReasonForbidden = whyForbidden.of("印章")
	ReasonBusy      = whyBusy.of("印章")
	ReasonTimeout   = whyTimeout.of("印章")
)

// 只属于一样的原因。
const (
	ReasonNoFeature = "服务器没有找印章的功能"
	// ReasonNoPhotos：能力里没有照片（M21-3 之前的服务端）。
	ReasonNoPhotos = "服务器没有找照片的功能"
	// ReasonLocal、ReasonLocalPhotos：本机图片不连服务端找印章、照片（不问检测器，internal/detectcache 直接给）。
	ReasonLocal       = "本机图片不连服务器找印章"
	ReasonLocalPhotos = "本机图片不连服务器找照片"
	// ReasonNoDetector：客户端没装版面检测器（imageops_seals 的回答；正常的壳、devshell 都装着）。
	ReasonNoDetector = "这个客户端不能找印章"
)

// Detector 带会话调服务端找印章、照片。可以并发用。
type Detector struct {
	sess    *proxy.Proxy
	http    *http.Client
	log     *slog.Logger
	timeout time.Duration

	mu   sync.Mutex
	caps *capsEntry
	// fail 是最近一次连不上、超时（[failTTL] 以内同一个服务器不再发请求）。
	fail *failEntry
}

// failEntry 是一次连不上、超时：哪个服务器、到什么时候、原因。
type failEntry struct {
	server string
	until  time.Time
	why    why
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
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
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

// Forget 丢掉记下的能力和连不上的记录（登录、退出、换服务器时：下一次找之前重新问）。
func (d *Detector) Forget() {
	d.mu.Lock()
	d.caps, d.fail = nil, nil
	d.mu.Unlock()
}

// Status 是 imageops_seals：现问服务端现在能不能找印章（不能时 reason 是给人看的原因）。不看连不上的记录（界面现问），问通了就清掉
// 它；确定的回答（连同能不能找照片）记下来，找的时候先看它。
func (d *Detector) Status(ctx context.Context) (ok bool, reason string) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second) // 服务端后台还在加载时最多等 30 秒才回答
	defer cancel()
	caps, w := d.queryCaps(ctx)
	if caps == nil {
		return false, w.of("印章")
	}
	return caps.seals.ok, caps.seals.reason
}

// failed 是 server 上还没过期的连不上、超时的原因（没有为空）。
func (d *Detector) failed(server string) why {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f := d.fail; f != nil && f.server == server && time.Now().Before(f.until) {
		return f.why
	}
	return ""
}

// noteNet 记下一次请求的结果：连不上、超时（netFail 为 true）时记 failTTL，问通了就清掉。
func (d *Detector) noteNet(server string, w why, netFail bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case netFail:
		d.fail = &failEntry{server: server, until: time.Now().Add(failTTL), why: w}
	case d.fail != nil && d.fail.server == server:
		d.fail = nil
	}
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
// 没登录、服务端出错时不记，返回 nil 和原因（连不上、超时另记 failTTL）。
func (d *Detector) queryCaps(ctx context.Context) (*capsEntry, why) {
	server := d.sess.Server()
	switch {
	case server == "":
		return nil, whyNoServer
	case !d.sess.HasSession():
		return nil, whyNoLogin
	}
	status, body, err := d.do(ctx, server, http.MethodGet, "/api/imaging/capabilities", nil, "")
	if err != nil {
		w, netFail := d.netWhy(ctx, err)
		d.noteNet(server, w, netFail)
		return nil, w
	}
	d.noteNet(server, "", false)
	c := capsEntry{server: server}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		c.seals, c.photos = availability{reason: ReasonOldServer}, availability{reason: whyOldServer.of("照片")}
		d.rememberCaps(c)
		return &c, ""
	default:
		return nil, statusWhy(status, "回答能不能找{what}")
	}
	var caps struct {
		Detectors []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"detectors"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		return nil, whyBadCaps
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
	// fail：ask 里的几样都测不了、原因是 w（各说各的；已经定了的不动）。
	fail := func(w why) imageedit.LayoutFound {
		for _, k := range ask {
			*pick(&out, k) = imageedit.FoundSet{Reason: w.of(kindName(k))}
		}
		return out
	}
	server := d.sess.Server()
	switch {
	case server == "":
		return fail(whyNoServer), 0
	case !d.sess.HasSession():
		return fail(whyNoLogin), 0
	}
	if w := d.failed(server); w != "" {
		return fail(w), 0
	}
	caps := d.cachedCaps(server)
	if caps == nil {
		var w why
		if caps, w = d.queryCaps(ctx); caps == nil {
			return fail(w), 0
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
		return fail(whyEncode), 0
	}
	status, data, err := d.do(ctx, server, http.MethodPost, "/api/imaging/detect", body, contentType)
	if err != nil {
		w, netFail := d.netWhy(ctx, err)
		d.noteNet(server, w, netFail)
		return fail(w), 0
	}
	d.noteNet(server, "", false)
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		d.rememberCaps(capsEntry{server: server, seals: availability{reason: ReasonOldServer},
			photos: availability{reason: whyOldServer.of("照片")}})
		return fail(whyOldServer), status
	case http.StatusServiceUnavailable:
		return fail(whyBusy), status
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		if msg := apiMessage(data); msg != "" {
			return fail(why("服务器不收这张图：" + msg)), status
		}
		return fail(why(fmt.Sprintf("服务器不收这张图（HTTP %d）", status))), status
	default:
		return fail(statusWhy(status, "找{what}")), status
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
		return fail(whyBadReply), status
	}
	// 框是送去的这张图的像素；宽高对不上（不会，保险起见）时按比例换。
	fx, fy := float64(img.W)/float64(res.Width), float64(img.H)/float64(res.Height)
	for _, k := range ask {
		r := res.Results.Seals
		if k == kindPhotos {
			r = res.Results.Photos
		}
		f := pick(&out, k)
		switch {
		case r == nil:
			*f = imageedit.FoundSet{Reason: whyBadReply.of(kindName(k))}
		case r.Status != "ok":
			*f = imageedit.FoundSet{Reason: serverSide(kindName(k), r.Reason)}
		default:
			*f = imageedit.FoundSet{OK: true, Boxes: make([]imageedit.FoundBox, 0, len(r.Items))}
			for _, it := range r.Items {
				f.Boxes = append(f.Boxes, imageedit.FoundBox{X: it.X * fx, Y: it.Y * fy, W: it.W * fx, H: it.H * fy, Score: it.Score})
			}
		}
	}
	return out, status
}

// kindName 是 kind（seals、photos）给人看的说法。
func kindName(kind string) string {
	if kind == kindPhotos {
		return "照片"
	}
	return "印章"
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

// netWhy 是请求没有回答时的原因：超时、服务器换了、连不上；netFail 是连不上、超时（记 failTTL）。
func (d *Detector) netWhy(ctx context.Context, err error) (w why, netFail bool) {
	var pe *proxy.Error
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return whyTimeout, true
	case errors.Is(err, errServerChanged):
		return whyChanged, false
	case errors.As(err, &pe) && pe.Kind == proxy.KindNotConfigured:
		return whyNoServer, false
	case errors.As(err, &pe):
		return why(pe.Message), false
	case errors.Is(err, context.Canceled):
		return whyUnreachable, false
	}
	return why(string(whyUnreachable) + "：" + proxy.DescribeNetError(err)), true
}

// statusWhy 是服务端回了别的状态时的原因：401 没登录，403 没权限，503 忙，其余写 HTTP 状态。action 是在做什么（带 "{what}"）。
func statusWhy(status int, action string) why {
	switch status {
	case http.StatusUnauthorized:
		return whyNoLogin
	case http.StatusForbidden:
		return whyForbidden
	case http.StatusServiceUnavailable:
		return whyBusy
	}
	return why(fmt.Sprintf("服务器没能%s（HTTP %d）", action, status))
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
