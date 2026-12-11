package file

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"doclite/imaging/imagehdr"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
)

// 上传的请求（requirements 5.6，用户决定 2026-09-28）：一个 multipart/form-data，字段按顺序各一次：
//
//	file_name       必填，文本：原始文件名（UTF-8 原文；文件名只认这个字段，不看各部分的 filename）
//	content_sha256  可选，文本：原图 sha256 的 64 位小写 hex（壳带，浏览器不带）
//	cover           可选，文件：客户端生成的封面 JPEG，≤ 256 KiB
//	file            必填，文件，最后一个：原图，≤ MAX_UPLOAD_BYTES
//
// 不是 multipart、缺字段、顺序不对、重复、多余、文本超过上限（一般 4 KiB）、请求体不完整或 60 秒收不到数据 → 400 invalid_input；
// 原图超限 413；封面超过 256 KiB 400 invalid_cover；sha 对不上 400 checksum_mismatch。
// 各部分的 Content-Type 不看（格式按魔数识别）。
//
// 修图（requirements 5.12）的请求把 file_name 换成两个必填文本字段 expected_version_no、edit_ops（≤ 32 KiB），
// 其余相同（[Service.ReceiveForm]）。

// 上限。
const (
	// MaxCoverBytes 是封面的上限（[ValidateCover]；从存储读封面也按它）。
	MaxCoverBytes = 256 << 10
	// maxTextBytes 是文本字段默认的上限（[TextField] 可以另给）。
	maxTextBytes = 4 << 10
	// drainSlack：出错时最多读掉 MAX_UPLOAD_BYTES 再加这么多（封面、文本、multipart 的头和分隔线）。
	drainSlack = 2 << 20
)

// tailFields 是各种请求共同的最后几个字段（前面是各自必填的文本字段）。
var tailFields = []FormField{{Name: "content_sha256"}, {Name: "cover"}, {Name: "file", Required: true}}

// TextField 是请求最前面的一个必填文本字段（[Service.ReceiveForm]）：Max 是字节上限，0 是 4 KiB。
type TextField struct {
	Name string
	Max  int
}

func (f TextField) max() int {
	if f.Max > 0 {
		return f.Max
	}
	return maxTextBytes
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// 错误码。
const (
	CodeChecksumMismatch = "checksum_mismatch"
	CodeInvalidImage     = "invalid_image"
	CodeInvalidCover     = "invalid_cover"
	CodeDuplicateContent = "duplicate_content"
)

func coverError(format string, args ...any) *httpx.Error {
	return httpx.NewError(http.StatusBadRequest, CodeInvalidCover, "封面不合规："+fmt.Sprintf(format, args...)+
		"。客户端会去掉封面重传")
}

func tooLarge(max int64) *httpx.Error {
	return httpx.NewError(http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge,
		fmt.Sprintf("文件太大：上限 %s", HumanBytes(max)))
}

// HumanBytes 是给人看的大小（上传上限、导出的临时盘提示）：1024 进位，单位 KiB、MiB、GiB、TiB；整倍数不带小数
// （"2 GiB"），否则不到 10 两位小数、其余一位（"1.53 GiB"）；不到 1 KiB 是"n 字节"。
func HumanBytes(n int64) string {
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	if n < 1024 {
		return fmt.Sprintf("%d 字节", n)
	}
	u := 0
	for u < len(units)-1 && n >= 1<<(10*(u+2)) {
		u++
	}
	unit := int64(1) << (10 * (u + 1))
	if n%unit == 0 {
		return fmt.Sprintf("%d %s", n/unit, units[u])
	}
	v := float64(n) / float64(unit)
	if v < 10 {
		return fmt.Sprintf("%.2f %s", v, units[u])
	}
	return fmt.Sprintf("%.1f %s", v, units[u])
}

// Upload 是收完、检查过文件头和封面的一次上传：原图在临时文件里，用完调 Close 删掉。
type Upload struct {
	// FileName 是 file_name 字段（已按文件名规则校验）。
	FileName string
	// SHA256 是原图的 sha256（服务端算的）。
	SHA256 []byte
	Size   int64
	// Info 是原图的文件头。
	Info imagehdr.Info
	// Cover 是封面 JPEG（已校验）；没带时为 nil。
	Cover []byte

	tmp *os.File
}

// Close 关闭并删除临时文件。可以重复调用。
func (u *Upload) Close() {
	if u == nil || u.tmp == nil {
		return
	}
	name := u.tmp.Name()
	_ = u.tmp.Close()
	_ = os.Remove(name)
	u.tmp = nil
}

// Original 是原图的内容（从头读）。
func (u *Upload) Original() *io.SectionReader { return io.NewSectionReader(u.tmp, 0, u.Size) }

// Path 是原图的临时文件（Close 之后就没有了）。
func (u *Upload) Path() string { return u.tmp.Name() }

// LowDPI 是"DPI 低于这个值给提示"（参照 DA/T 31）。
const LowDPI = 200

// warnings 是响应的 warnings：DPI 未知 dpi_unknown，低于 200 low_dpi。
func warnings(dpi int) []string {
	switch {
	case dpi <= 0:
		return []string{"dpi_unknown"}
	case dpi < LowDPI:
		return []string{"low_dpi"}
	}
	return []string{}
}

// errIdle 是请求体空闲超时（[Service.UploadBody] 的读取器返回）。
var errIdle = errors.New("上传的请求体超过 60 秒没有收到数据")

// Receive 读上传、重扫的 multipart 请求：原图流式写进临时文件同时算 sha256，再读原图的文件头、校验封面。
// 出错时临时文件已删除；成功时调用方用完 Close。
//
// 路由要套 [Service.UploadBody]（出错时先读完剩余的请求体再返回、空闲超时）。
func (s *Service) Receive(r *http.Request) (*Upload, error) {
	return s.ReceiveForm(r, []TextField{{Name: "file_name"}}, nil)
}

// ReceiveForm 同 [Service.Receive]，最前面的必填文本字段是 lead（按顺序各一次）：file_name 按文件名规则校验、放进
// Upload.FileName；别的原样交给 check。check 在收封面和原图之前调用（修图的检查顺序：参数 400、文件 404、版本 409
// 在内容 400 之前，requirements 5.12），返回错误就不再往下收；为 nil 时不调。
func (s *Service) ReceiveForm(r *http.Request, lead []TextField, check func(values map[string]string) error) (*Upload, error) {
	fo := newFieldOrder(lead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, httpx.Invalid("上传要用 multipart/form-data（%s）", fo.hint)
	}
	u := &Upload{}
	ok := false
	defer func() {
		if !ok {
			u.Close()
		}
	}()
	texts := formTexts{u: u, values: map[string]string{}}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, BodyError(err)
		}
		name := part.FormName()
		idx, err := fo.Accept(name)
		if err != nil {
			return nil, err
		}
		if check != nil && idx > len(lead) { // 到了 cover 或 file
			if err := check(texts.values); err != nil {
				return nil, err
			}
			check = nil
		}
		if name != "file" {
			max := maxTextBytes
			if idx < len(lead) {
				max = lead[idx].max()
			}
			if err := texts.read(part, name, max); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.spool(u, part); err != nil {
			return nil, err
		}
		if _, err := mr.NextPart(); err != io.EOF {
			if err != nil {
				return nil, BodyError(err)
			}
			return nil, httpx.Invalid("file 后面不能再有字段：%s", fo.hint)
		}
		break
	}
	if err := completeUpload(fo); err != nil {
		return nil, err
	}
	if err := s.checkReceived(u, texts.clientSHA); err != nil {
		return nil, err
	}
	ok = true
	return u, nil
}

// newFieldOrder 是上传、重扫、修图请求的字段顺序：lead 的必填文本字段（按顺序各一次）→ content_sha256、cover（可选）
// → file（必填，最后一个）。错误都是 400 invalid_input，不带 details。
func newFieldOrder(lead []TextField) *FieldOrder {
	fields := make([]FormField, 0, len(lead)+len(tailFields))
	names := make([]string, 0, len(lead))
	for _, f := range lead {
		fields = append(fields, FormField{Name: f.Name, Required: true})
		names = append(names, f.Name)
	}
	fields = append(fields, tailFields...)
	hint := "字段应依次为 " + strings.Join(names, "、") + "、content_sha256（可选）、cover（可选）、file，每个最多一次"
	return NewFieldOrder(fields, hint, func(_, format string, args ...any) *httpx.Error {
		return httpx.Invalid(format, args...)
	})
}

// completeUpload：请求体读完时必填的字段都要收到了（缺的是原图时另说）。
func completeUpload(o *FieldOrder) error {
	if o.Missing() == "file" {
		return httpx.Invalid("缺少原图（file 字段）：%s", o.hint)
	}
	return o.Complete()
}

// FormField 是 multipart 请求里的一个字段：Required 的不能跳过，请求读完时要收到。
type FormField struct {
	Name     string
	Required bool
}

// FieldOrder 检查 multipart 的字段顺序：fields 按顺序各最多一次，必填的不能跳过。上传和图像接口（internal/imageapi）共用；
// 错误由 invalid 生成（field 是出错的字段名），消息末尾带 hint。
type FieldOrder struct {
	fields  []FormField
	hint    string
	invalid func(field, format string, args ...any) *httpx.Error
	next    int // fields 里下一个允许的位置
}

// NewFieldOrder 建 FieldOrder。
func NewFieldOrder(fields []FormField, hint string, invalid func(field, format string, args ...any) *httpx.Error) *FieldOrder {
	return &FieldOrder{fields: fields, hint: hint, invalid: invalid}
}

// Accept 收下一个字段 name，返回它在 fields 里的位置；不认识、重复、顺序不对、跳过了必填的字段 400。
func (o *FieldOrder) Accept(name string) (int, error) {
	idx := slices.IndexFunc(o.fields, func(f FormField) bool { return f.Name == name })
	switch {
	case idx < 0:
		return 0, o.invalid(name, "不认识的字段 %q：%s", name, o.hint)
	case idx < o.next:
		return 0, o.invalid(name, "字段 %s 重复或顺序不对：%s", name, o.hint)
	}
	if m := o.firstRequired(idx); m != "" {
		return 0, o.invalid(m, "缺少字段 %s：%s", m, o.hint)
	}
	o.next = idx + 1
	return idx, nil
}

// Missing 是还没收到的第一个必填字段；都收到了是空的。
func (o *FieldOrder) Missing() string { return o.firstRequired(len(o.fields)) }

// Complete：请求体读完时必填的字段都要收到了，否则 400。
func (o *FieldOrder) Complete() error {
	if m := o.Missing(); m != "" {
		return o.invalid(m, "缺少字段 %s：%s", m, o.hint)
	}
	return nil
}

// firstRequired 是 fields[next:to] 里第一个必填的字段名；没有是空的。
func (o *FieldOrder) firstRequired(to int) string {
	for _, f := range o.fields[o.next:to] {
		if f.Required {
			return f.Name
		}
	}
	return ""
}

// formTexts 收原图之前的字段：file_name、content_sha256、cover 进 u 和 clientSHA，lead 里别的进 values。
type formTexts struct {
	u         *Upload
	values    map[string]string
	clientSHA string
}

func (t *formTexts) read(part io.Reader, name string, max int) error {
	switch name {
	case "cover":
		data, err := io.ReadAll(io.LimitReader(part, MaxCoverBytes+1))
		if err != nil {
			return BodyError(err)
		}
		if len(data) > MaxCoverBytes {
			return coverError("超过 %s", HumanBytes(MaxCoverBytes))
		}
		t.u.Cover = data
		return nil
	}
	v, err := ReadText(part, name, max, nil)
	if err != nil {
		return err
	}
	switch name {
	case "file_name":
		if err := names.ValidateFileName(v); err != nil {
			return httpx.Invalid("%s", err.Error())
		}
		t.u.FileName = v
	case "content_sha256":
		if !shaPattern.MatchString(v) {
			return httpx.Invalid("content_sha256 要是 64 位小写十六进制")
		}
		t.clientSHA = v
	default: // lead 里的别的字段
		t.values[name] = v
	}
	return nil
}

// checkReceived 收完之后的检查：客户端带的 sha256 要对得上、读原图的文件头、校验封面。
func (s *Service) checkReceived(u *Upload, clientSHA string) error {
	if clientSHA != "" && clientSHA != hex.EncodeToString(u.SHA256) {
		return httpx.NewError(http.StatusBadRequest, CodeChecksumMismatch,
			"收到的文件和 content_sha256 对不上（传输中损坏或文件在上传时被改动），请重传")
	}
	// ParseUpload：另外拒绝导出 PDF 做不了的罕见编码（算术编码的 JPEG、JPEG 2000 压缩的 TIFF……），扫描员当场知道。
	info, err := imagehdr.ParseUpload(u.tmp, u.Size, s.opts.MaxImagePixels)
	if err != nil {
		return imageError(err)
	}
	u.Info = info
	if u.Cover != nil {
		return ValidateCover(u.Cover, info)
	}
	return nil
}

// ReceiveImage 收图像接口（internal/imageapi）请求里的图：part 是 multipart 里图的那个字段，规则同上传的原图——流式写进
// 上传的临时目录（TMP_DIR/uploads/upload-*.part，server 启动时清上次留下的）、超过 MAX_UPLOAD_BYTES 413、读文件头（同
// ParseUpload，像素上限 MAX_IMAGE_PIXELS），错误分类同上传（格式不支持 415，坏图、多页、像素超限、罕见编码 400 invalid_image）。
// 出错时临时文件已删除；成功时调用方用完 Close（出错也要删）。路由同上传要套 [Service.UploadBody]。
func (s *Service) ReceiveImage(part io.Reader) (*Upload, error) {
	u := &Upload{}
	ok := false
	defer func() {
		if !ok { // 出错、panic 都删临时文件
			u.Close()
		}
	}()
	if err := s.spool(u, part); err != nil {
		return nil, err
	}
	info, err := imagehdr.ParseUpload(u.tmp, u.Size, s.opts.MaxImagePixels)
	if err != nil {
		return nil, imageError(err)
	}
	u.Info = info
	ok = true
	return u, nil
}

// spool 把原图写进临时文件，同时算 sha256、数字节；超过上限 413。
func (s *Service) spool(u *Upload, part io.Reader) error {
	dir := UploadDir(s.opts.TmpDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("建上传临时目录 %s：%w", dir, err)
	}
	f, err := os.CreateTemp(dir, "upload-*.part")
	if err != nil {
		return fmt.Errorf("建上传临时文件：%w", err)
	}
	u.tmp = f
	h := sha256.New()
	max := s.opts.MaxUploadBytes
	buf := make([]byte, 256<<10)
	var n int64
	for {
		k, rerr := part.Read(buf)
		if k > 0 {
			n += int64(k)
			if n > max {
				return tooLarge(max)
			}
			h.Write(buf[:k])
			if _, err := f.Write(buf[:k]); err != nil {
				return fmt.Errorf("写上传临时文件：%w", err)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return BodyError(rerr)
		}
	}
	u.Size = n
	u.SHA256 = h.Sum(nil)
	return nil
}

// ReadText 读 multipart 的一个文本字段（≤ max 字节、UTF-8；name 是字段名，写进错误里）。太长、不是 UTF-8 是 400
// invalid_input，details 不为 nil 时带上（图像接口带 {field}）；读请求体出错按 [BodyError]。上传和图像接口共用。
func ReadText(part io.Reader, name string, max int, details any) (string, error) {
	data, err := io.ReadAll(io.LimitReader(part, int64(max)+1))
	if err != nil {
		return "", BodyError(err)
	}
	if len(data) > max {
		return "", httpx.Invalid("字段 %s 太长（上限 %s）", name, HumanBytes(int64(max))).WithDetails(details)
	}
	if !utf8.Valid(data) {
		return "", httpx.Invalid("字段 %s 不是 UTF-8 文本", name).WithDetails(details)
	}
	return string(data), nil
}

// BodyError：读请求体出错（客户端断开、格式不对、空闲超时）都按 400 invalid_input。图像接口（internal/imageapi）也用。
func BodyError(err error) error {
	if errors.Is(err, errIdle) {
		return httpx.Invalid("%s，请重传", errIdle.Error())
	}
	return httpx.Invalid("上传的请求体不完整或格式不对（%s）", strings.TrimPrefix(err.Error(), "multipart: "))
}

// imageError 把文件头的错误分类成接口的错误。
func imageError(err error) error {
	switch {
	case errors.Is(err, imagehdr.ErrUnsupported):
		return httpx.NewError(http.StatusUnsupportedMediaType, httpx.CodeUnsupportedMedia, err.Error())
	case errors.Is(err, imagehdr.ErrMultiPage), errors.Is(err, imagehdr.ErrInvalid), errors.Is(err, imagehdr.ErrTooLarge),
		errors.Is(err, imagehdr.ErrUnsupportedEncoding):
		return httpx.NewError(http.StatusBadRequest, CodeInvalidImage, err.Error())
	}
	return err
}

// UploadBody 是上传路由的中间件，套在访问控制外面（gate….WrappedBy(svc.UploadBody())）：
//   - 请求体空闲超时：每次读之前把连接的读截止时间推到 60 秒之后，超时按 400 invalid_input；读完请求体时清掉；
//   - 写响应之前先读掉剩余的请求体（最多 MAX_UPLOAD_BYTES + 2 MiB）：业务错误（包括鉴权、找不到文件夹）提前返回时，
//     客户端还在发原图，不读完它看到的是"连接被重置"，而不是错误响应（requirements 5.6）。
func (s *Service) UploadBody() httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := &idleBody{rc: http.NewResponseController(w), body: r.Body, idle: s.opts.IdleTimeout,
				budget: s.opts.MaxUploadBytes + drainSlack}
			r.Body = body
			next.ServeHTTP(&drainWriter{ResponseWriter: w, body: body, log: httpx.LoggerFrom(r.Context())}, r)
		})
	}
}

// idleBody 给请求体加空闲超时，并记下读了多少。
type idleBody struct {
	rc     *http.ResponseController
	body   io.ReadCloser
	idle   time.Duration
	budget int64
	read   int64
	eof    bool
	// extended 是上次推截止时间的时刻：multipart 每次只读几 KiB，隔一会儿（1 秒，空闲时间很短时是它的 1/4）才再推一次，
	// 截止时间相应多给这么久。
	extended time.Time
}

func (b *idleBody) Read(p []byte) (int, error) {
	if b.eof {
		return 0, io.EOF
	}
	step := min(time.Second, b.idle/4)
	if now := time.Now(); now.Sub(b.extended) >= step {
		b.extended = now
		_ = b.rc.SetReadDeadline(now.Add(b.idle + step))
	}
	n, err := b.body.Read(p)
	b.read += int64(n)
	if err == io.EOF {
		b.eof = true
		// 请求体读完了：清掉截止时间，免得之后（传 S3、写库期间）连接的后台读超时。
		_ = b.rc.SetReadDeadline(time.Time{})
	}
	var ne net.Error
	if err != nil && (errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())) {
		err = errIdle
	}
	return n, err
}

func (b *idleBody) Close() error { return b.body.Close() }

// drain 读掉剩余的请求体（最多到 budget）。
func (b *idleBody) drain() (complete bool) {
	if b.eof {
		return true
	}
	left := b.budget - b.read
	if left <= 0 {
		return false
	}
	_, err := io.CopyN(io.Discard, b, left)
	return err == io.EOF || b.eof
}

// drainWriter 在第一次写响应之前读完剩余的请求体。
type drainWriter struct {
	http.ResponseWriter
	body    *idleBody
	log     *slog.Logger
	drained bool
}

func (w *drainWriter) drain() {
	if w.drained {
		return
	}
	w.drained = true
	if !w.body.drain() {
		w.log.Debug("上传的请求体太大或中断，没有读完，连接会被关闭")
	}
}

func (w *drainWriter) WriteHeader(code int) {
	w.drain()
	w.ResponseWriter.WriteHeader(code)
}

func (w *drainWriter) Write(b []byte) (int, error) {
	w.drain()
	return w.ResponseWriter.Write(b)
}

func (w *drainWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// SweepTmp 启动时清掉上一次运行留下的上传临时文件（TMP_DIR/uploads/upload-*.part）。单台服务器、单个进程，
// 不用考虑别的实例正在用（硬性规则 16）。删不掉的记警告、接着删别的。
func SweepTmp(tmpDir string, log *slog.Logger) {
	matches, err := filepath.Glob(filepath.Join(UploadDir(tmpDir), "upload-*.part"))
	if err != nil {
		return
	}
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Warn("删除上次留下的上传临时文件失败", "path", m, "error", err)
		}
	}
	if len(matches) > 0 {
		log.Info("清掉了上次留下的上传临时文件", "count", len(matches))
	}
}
