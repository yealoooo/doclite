package imaging

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/platform/httpx"
)

// 检测、处理的错误怎么换成接口的错误（M19-5 审查补的）：忙、超时 503 busy 带 Retry-After；太大 413；合成出错 400（field ops）、
// 参数不对 400（field settings）；起点参数要的模型用不了 503 model_unavailable（不带 Retry-After）；坏图 400、格式 415；客户端断开
// 不算错误（记 499）。
func TestImagingError(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/imaging/process", nil)
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		field  string
		retry  string
	}{
		{"忙", ErrBusy, 503, "busy", "", "3"},
		{"超时", ErrTimeout, 503, "busy", "", "3"},
		{"太大", &TooLargeError{Need: 2 << 30, Limit: 1 << 30}, 413, "payload_too_large", "", ""},
		{"合成出错", &imageops.Error{Msg: "裁剪框超出了现在的图"}, 400, "invalid_input", "ops", ""},
		{"参数不对", &imageedit.Error{Code: imageedit.CodeInvalidSettings, Msg: "裁剪框超出"}, 400, "invalid_input", "settings", ""},
		{"模型用不了", &imageedit.Error{Code: imageedit.CodeModelUnavailable, Msg: "没有文字检测模型，不能做文字增强"}, 503,
			CodeModelUnavailable, "", ""},
		{"坏图", &imageedit.Error{Code: "corrupt", Msg: "数据截断"}, 400, "invalid_image", "", ""},
		{"格式", &imageedit.Error{Code: "unsupported_format", Msg: "不是图片"}, 415, "unsupported_media_type", "", ""},
	} {
		w := httptest.NewRecorder()
		httpx.WriteError(w, r, imagingError(w, r, tc.err))
		var body struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s：%s", tc.name, w.Body)
		}
		if w.Code != tc.status || body.Code != tc.code || body.Message == "" || w.Header().Get("Retry-After") != tc.retry ||
			(tc.field != "" && body.Details["field"] != tc.field) {
			t.Errorf("%s：%d %s %v Retry-After %q", tc.name, w.Code, w.Body, body.Details, w.Header().Get("Retry-After"))
		}
	}
	// 客户端断开（请求的 ctx 取消了）时取消的错误不算错误：记 499，不写错误体。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	httpx.WriteError(w, r, imagingError(w, r, &imageedit.Error{Code: imageedit.CodeCanceled, Msg: "已取消或超时"}))
	if w.Code != httpx.StatusClientClosedRequest || w.Body.Len() != 0 {
		t.Errorf("客户端断开：%d %s", w.Code, w.Body)
	}
}
