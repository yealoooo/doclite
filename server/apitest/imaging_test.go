package apitest

import (
	"net/http"
	"strings"
	"testing"

	"doclite/server/internal/app"
	"doclite/server/internal/file"
)

// 服务端图像接口（requirements 5.14、第 8 节）的请求、响应、错误在 internal/imageapi 里用 httptest 测（不连库）；这里只走一遍
// 真实鉴权的整条路由。

// processReq 发处理请求：settings 为空时不带这个字段。
func processReq(c *Client, settings, ops string, img []byte) *Response {
	c.t.Helper()
	var parts []part
	if settings != "" {
		parts = append(parts, textPart("settings", settings))
	}
	body, ct := multipartBody(c.t, append(parts, textPart("ops", ops), filePart("image", img))...)
	return c.PostRaw("/api/imaging/process", ct, body)
}

// TestImagingThroughAuth：登录后能力查询、检测、处理都通（没配推理库：检测项不可用，处理照样出图）；没登录 401，没菜单 403
// （上传的请求体照样读完）；临时文件都删了。
func TestImagingThroughAuth(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	env := NewEnv(t, func(o *app.Options) { o.Upload = file.Options{TmpDir: tmp} })
	c := env.As("image")
	c.Get("/api/imaging/capabilities").Expect(http.StatusOK)
	img := sampleBytes(t, "gif-single.gif")
	body, ct := multipartBody(t, textPart("what", "seals"), filePart("image", img))
	c.PostRaw("/api/imaging/detect", ct, body).Expect(http.StatusOK)
	res := processReq(c, "", `[{"type":"whiten","level":"small"}]`, img).Expect(http.StatusOK)
	if got := res.Header.Get("Content-Type"); !strings.HasPrefix(got, "multipart/mixed") {
		t.Errorf("处理的响应：%q", got)
	}
	env.Anon().PostRaw("/api/imaging/detect", ct, body).ExpectError(http.StatusUnauthorized, "unauthorized")
	env.As("catalog").PostRaw("/api/imaging/detect", ct, body).ExpectError(http.StatusForbidden, "forbidden")
	if left := uploadTmpFiles(t, tmp); len(left) != 0 {
		t.Fatalf("临时文件没删：%v", left)
	}
}
