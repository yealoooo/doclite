package editsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"doclite/client/internal/bridge"
	"doclite/imaging/docmodel"
)

// 本机图片：选一个文件夹（只取直接放在里面的，按文件名排序，读不了的写原因）→ 缩略图（长边 360）→ 按操作预览（不连 server）→
// 清掉以后编号不再有效。
func TestLocalImages(t *testing.T) {
	s := newTestService(t, testOptions{})
	samples, err := filepath.Abs("../../testdata/samples")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	pick, err := s.PickLocal([]string{samples}, true)
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, sk := range pick.Skipped {
		reasons[sk.Name] = sk.Reason
	}
	if pick.Cancelled || pick.Truncated != nil || len(pick.Items) < 10 || reasons["README.md"] != "not_image" ||
		reasons["tiff-multipage-2p.tif"] != "unsupported" || reasons["gif-multipage-2f.gif"] != "unsupported" {
		t.Fatalf("选本机文件夹：%d 张，没要的 %v", len(pick.Items), reasons)
	}
	var rgb LocalItem
	for i, it := range pick.Items {
		if i > 0 && pick.Items[i-1].Name > it.Name {
			t.Errorf("没按文件名排序：%s 在 %s 前", pick.Items[i-1].Name, it.Name)
		}
		if it.Name == "jpeg-rgb.jpg" {
			rgb = it
		}
	}
	if rgb.LocalID == "" || rgb.Width <= 0 || rgb.ColorMode != "color" || rgb.MimeType != "image/jpeg" {
		t.Fatalf("jpeg-rgb.jpg：%+v", rgb)
	}

	rec := httptest.NewRecorder()
	s.ServeLocalThumb(rec, httptest.NewRequest(http.MethodGet, LocalThumbPrefix+rgb.LocalID+".jpg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("缩略图：%d %s", rec.Code, rec.Body)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); err != nil || max(cfg.Width, cfg.Height) > localThumbEdge {
		t.Fatalf("缩略图的尺寸：%+v %v", cfg, err)
	}

	local := Source{LocalID: rgb.LocalID}
	preview := func(o string) (*OpsPreview, error) {
		return s.OpsPreview(ctx, OpsPreviewRequest{Source: local, Ops: opsJSON(o)})
	}
	// 预览：右转 + 灰度 + 裁掉（坐标在转过之后的图上）。没配置服务器也能做。
	pv, err := preview(`[{"type":"rotate","by":90},{"type":"grayscale"},{"type":"crop","x":1,"y":2,"w":10,"h":12,"mode":"cut"},
		{"type":"binarize","threshold":0}]`)
	if err != nil {
		t.Fatal(err)
	}
	if pv.VersionNo != nil || pv.SnapshotID != nil || !pv.Changed || string(pv.SettingsBefore) != "{}" ||
		pv.SettingsAfter.Rotate != 90 || !pv.SettingsAfter.Grayscale || pv.SettingsAfter.Crop.X != 1 || len(pv.Results) != 4 ||
		pv.Preview.OutputWidth != 10 || pv.Preview.OutputHeight != 12 || pv.Preview.FullWidth != rgb.Height ||
		pv.Results[3].Value == nil || pv.Preview.ColorMode != "bw" {
		t.Fatalf("预览：%+v，预览图 %+v", pv, pv.Preview)
	}
	// 局部处理：右转之后框选的亮度对比度、手画的照片框（本机图片找不了照片：当作没有框）；结果的 boxes 在这张预览对应的全尺寸
	// 输出上，就是画的地方。
	pv, err = preview(`[{"type":"rotate","by":90},{"type":"adjust","brightness":-20,"contrast":0,"boxes":[{"x":10,"y":20,"w":300,"h":200}]},
		{"type":"photo_boxes","add":[{"x":400,"y":500,"w":100,"h":80}]}]`)
	if err != nil {
		t.Fatal(err)
	}
	boxes, _ := json.Marshal(pv.Boxes)
	if a := pv.SettingsAfter.Areas; a == nil || len(a.Adjust) != 1 || !strings.Contains(string(boxes),
		`"photos":[{"box":{"x":500,"y":`) || !strings.Contains(string(boxes), `"points":[[400,500],[500,580]]`) ||
		!strings.Contains(string(boxes), `"points":[[10,20],[310,220]]},"type":"adjust","brightness":-20,"contrast":0}]`) {
		t.Fatalf("局部处理的预览：%s", boxes)
	}
	if pv, err = preview(`[]`); err != nil || pv.Changed || !pv.Preview.Cached {
		t.Fatalf("ops 为空是打开时的样子：%+v %v", pv, err)
	}
	if _, err = preview(`[{"type":"crop","x":0,"y":0,"w":99999,"h":1,"mode":"cut"}]`); codeOf(err) != "invalid_request/invalid_ops" {
		t.Fatalf("框出了图应 invalid_ops：%v", err)
	}
	// 文字增强：没有文字检测模型时 invalid_request、model_unavailable（客户端的说法）。
	_, err = preview(`[{"type":"text_enhance","level":"medium"}]`)
	if be := (*bridge.Error)(nil); !errors.As(err, &be) || be.Kind != bridge.KindInvalidRequest || be.Code != "model_unavailable" ||
		be.Message != "这台电脑上没有文字检测模型，不能做文字增强" {
		t.Fatalf("没有模型时的文字增强应 model_unavailable：%v", err)
	}
	// 不认识的输出文件夹编号：not_found。
	if _, err = s.StartBatch(BatchStartRequest{Label: "x", Sources: []Source{local}, Ops: opsJSON(`[]`),
		Dest: BatchDest{Type: "local", DirToken: "nope"}}); codeOf(err) != "invalid_request/not_found" {
		t.Fatalf("不认识的 dirToken 应 not_found：%v", err)
	}
	// 文件不在了：404，响应里没有本机路径。
	gone := &localImage{id: "gone", path: filepath.Join(t.TempDir(), "机密文件夹", "x.jpg"), name: "x.jpg"}
	s.ops.mu.Lock()
	s.ops.local[gone.id] = gone
	s.ops.mu.Unlock()
	rec = httptest.NewRecorder()
	s.ServeLocalThumb(rec, httptest.NewRequest(http.MethodGet, LocalThumbPrefix+"gone.jpg", nil))
	if rec.Code != http.StatusNotFound || rec.Header().Get("X-Doclite-Error") != "not_found" ||
		bytes.Contains(rec.Body.Bytes(), []byte("机密文件夹")) || bytes.Contains(rec.Body.Bytes(), []byte(filepath.Dir(gone.path))) {
		t.Fatalf("文件不在了的缩略图：%d %s", rec.Code, rec.Body)
	}
	s.ClearLocal()
	if _, err = preview(`[]`); codeOf(err) != "invalid_request/not_found" {
		t.Fatalf("清掉以后应 not_found：%v", err)
	}
}

// 拖进来的路径：记下、发 imageops:drop，取走时文件夹换成里面的文件；取走以后再取是取消。
func TestDropLocalImages(t *testing.T) {
	s := newTestService(t, testOptions{})
	var events []string
	s.emit = func(name string, _ any) { events = append(events, name) }
	samples, err := filepath.Abs("../../testdata/samples")
	if err != nil {
		t.Fatal(err)
	}
	s.Drop([]string{samples})
	if len(events) != 1 || events[0] != "imageops:drop" {
		t.Fatalf("事件：%v", events)
	}
	if pick := s.TakeDrop(); pick.Cancelled || len(pick.Items) < 10 {
		t.Fatalf("取走拖进来的：%+v", pick)
	}
	if pick := s.TakeDrop(); !pick.Cancelled {
		t.Fatalf("取走以后应是取消：%+v", pick)
	}
}

// imageops_models：没装模型时 available false、带原因；装上时等它加载完，这个平台有推理库就是 true，没有时原因里不带本机路径。
func TestModelsAvailability(t *testing.T) {
	s := newTestService(t, testOptions{})
	if res := s.Models(); res.Available || res.Reason == nil || *res.Reason == "" {
		t.Fatalf("没装模型：%+v", res)
	}
	dir := t.TempDir()
	s.models = docmodel.New(dir, slog.New(slog.DiscardHandler))
	res := s.Models()
	ok, reason := s.models.Available()
	if res.Available != ok || (ok && res.Reason != nil) {
		t.Fatalf("装上模型：%+v（Available %v %q）", res, ok, reason)
	}
	if !ok && (res.Reason == nil || *res.Reason == "" || strings.Contains(*res.Reason, dir)) {
		t.Fatalf("原因里不能带路径：%v", res.Reason)
	}
}
