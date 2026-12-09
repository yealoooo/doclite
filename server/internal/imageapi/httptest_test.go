package imageapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"doclite/server/internal/auth"
	"doclite/server/internal/config"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/httpx"
)

// 图像接口的 HTTP 测试：不连库。handler 按真的路由注册（菜单检查照样做），登录的用户由 auth.NewTestGate 直接给（有 image
// 菜单）；收图用只带上传配置的 file.Service（ReceiveImage、UploadBody 不碰库）。走真实鉴权的整条路由由 API 测试
// TestImagingThroughAuth 管。

// envOptions 是图像接口测试环境的配置。
type envOptions struct {
	Imaging Options
	Upload  file.Options
}

// testEnv 是一个图像接口的测试 server。
type testEnv struct {
	svc *Service
	c   *Client
}

// newImagingEnv 起一个图像接口的测试 server：上传的临时目录是这个测试自己的，测试结束、server 关掉之后检查里面的临时文件都删了；
// 推理库解到测试自己的临时目录，版面模型是 layoutModel（空的：不配置推理库，各项都不可用）。opts 改别的配置。
func newImagingEnv(t *testing.T, layoutModel string, opts ...func(*envOptions)) *testEnv {
	t.Helper()
	tmp := t.TempDir()
	// Cleanup 后注册的先执行：这一项在 srv.Close（等请求都结束）之后。
	t.Cleanup(func() {
		if left := uploadTmpFiles(t, tmp); len(left) != 0 {
			t.Errorf("临时文件没删：%v", left)
		}
	})
	o := envOptions{Upload: file.Options{TmpDir: tmp, MaxUploadBytes: config.DefaultMaxUploadBytes,
		MaxImagePixels: config.DefaultMaxImagePixels}}
	if layoutModel != "" {
		o.Imaging = Options{RuntimeDir: t.TempDir(), LayoutModel: layoutModel}
	}
	for _, f := range opts {
		f(&o)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(o.Imaging, log)
	svc.Start()
	files := file.NewService(nil, nil, nil, nil, nil, o.Upload)
	rt := httpx.NewRouter()
	NewHandler(svc, files).Routes(rt, auth.NewTestGate(auth.NewTestPrincipal(auth.MenuImage)))
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	return &testEnv{svc: svc, c: &Client{t: t, base: srv.URL, hc: srv.Client()}}
}

// Client 是登录了的客户端（用户由测试的 Gate 给，不用 Cookie）。
type Client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

// Response 是一次请求的结果。
type Response struct {
	t      *testing.T
	path   string
	Status int
	Header http.Header
	Body   []byte
}

func (c *Client) do(method, path, contentType string, body []byte) *Response {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s：%v", method, path, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return &Response{t: c.t, path: path, Status: res.StatusCode, Header: res.Header, Body: data}
}

func (c *Client) Get(path string) *Response { c.t.Helper(); return c.do("GET", path, "", nil) }

// PostJSON 发 JSON 请求体。
func (c *Client) PostJSON(path string, body any) *Response {
	c.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.do("POST", path, "application/json", data)
}

func (c *Client) PostRaw(path, contentType string, body []byte) *Response {
	c.t.Helper()
	return c.do("POST", path, contentType, body)
}

// Expect 要求状态码是 status，否则测试失败（打出响应体）。
func (r *Response) Expect(status int) *Response {
	r.t.Helper()
	if r.Status != status {
		r.t.Fatalf("%s：状态码 %d，期望 %d；响应：%s", r.path, r.Status, status, r.Body)
	}
	return r
}

// ExpectError 要求是错误响应：状态码 status、错误码 code，而且 message 不为空。
func (r *Response) ExpectError(status int, code string) *Response {
	r.t.Helper()
	r.Expect(status)
	var body struct{ Code, Message string }
	if err := json.Unmarshal(r.Body, &body); err != nil || body.Code != code || body.Message == "" {
		r.t.Fatalf("%s：错误体 %s，期望错误码 %q", r.path, r.Body, code)
	}
	return r
}

// Decode 把响应体解析成 T。
func Decode[T any](r *Response) T {
	r.t.Helper()
	var v T
	if err := json.Unmarshal(r.Body, &v); err != nil {
		r.t.Fatalf("%s：解析响应失败：%v；响应：%s", r.path, err, r.Body)
	}
	return v
}

type part struct {
	name string
	data []byte
	file bool
}

func textPart(name, v string) part        { return part{name: name, data: []byte(v)} }
func filePart(name string, b []byte) part { return part{name: name, data: b, file: true} }

// multipartBody 按给的顺序拼 multipart/form-data。
func multipartBody(t *testing.T, parts ...part) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		var dst io.Writer
		var err error
		if p.file {
			dst, err = w.CreateFormFile(p.name, "blob")
		} else {
			dst, err = w.CreateFormField(p.name)
		}
		if err == nil {
			_, err = dst.Write(p.data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}

// sampleBytes 读 server/testdata/samples 下的样本。
func sampleBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "samples", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// tempImage 把 data 写进测试自己的临时目录，返回路径。
func tempImage(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// layoutModel 是版面模型的路径（环境变量 LAYOUT_MODEL_PATH）：没设或文件不在就跳过这个测试。
func layoutModel(t *testing.T) string {
	t.Helper()
	model := os.Getenv("LAYOUT_MODEL_PATH")
	if model == "" {
		t.Skip("没设 LAYOUT_MODEL_PATH（版面模型不在仓库里，见 server/models/README.md）")
	}
	if _, err := os.Stat(model); err != nil {
		t.Skipf("没有版面模型文件：%v", err)
	}
	return model
}

// uploadTmpFiles 是上传临时目录里剩下的文件。
func uploadTmpFiles(t *testing.T, tmp string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(file.UploadDir(tmp), "*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}
