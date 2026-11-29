package shell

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

	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/docmodel"
	"doclite/imaging/membudget"
)

// withEngine 给测试用的壳装上进程级的默认（M19-1）：内存预算、没有模型的引擎环境。返回预算。
func withEngine(s *Shell) *membudget.Budget {
	s.memory = membudget.New(editenv.MemoryLimit())
	s.engine = editenv.NewEnv(s.memory, nil, s.log)
	return s.memory
}

// 本机图片：选一个文件夹（只取直接放在里面的，按文件名排序，读不了的写原因）→ 缩略图（长边 360）→ 按操作预览（不连 server）→
// 清掉以后编号不再有效。
func TestImageOpsLocal(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), ""), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	mem := withEngine(s)
	s.uploads = &uploadState{api: upload.NewClient(sess, mem)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: mem})
	defer s.images.Close()
	samples, err := filepath.Abs("../../testdata/samples")
	if err != nil {
		t.Fatal(err)
	}
	s.pickLocal = func(mode string) ([]string, error) { return []string{samples}, nil }
	s.registerImageEditCommands()
	defer s.stopImageBatch()
	b := &Bridge{s: s}
	invoke := func(cmd, args string) (any, error) { return b.Invoke(context.Background(), cmd, json.RawMessage(args)) }

	res, err := invoke("imageops_pick_local", `{"mode":"folder"}`)
	if err != nil {
		t.Fatal(err)
	}
	pick := res.(LocalPick)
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
	s.serveLocalThumb(rec, httptest.NewRequest(http.MethodGet, localThumbPrefix+rgb.LocalID+".jpg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("缩略图：%d %s", rec.Code, rec.Body)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); err != nil || max(cfg.Width, cfg.Height) > localThumbEdge {
		t.Fatalf("缩略图的尺寸：%+v %v", cfg, err)
	}

	// 预览：右转 + 灰度 + 裁掉（坐标在转过之后的图上）。没配置服务器也能做。
	res, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[{"type":"rotate","by":90},
		{"type":"grayscale"},{"type":"crop","x":1,"y":2,"w":10,"h":12,"mode":"cut"},{"type":"binarize","threshold":0}]}`)
	if err != nil {
		t.Fatal(err)
	}
	pv := res.(*OpsPreview)
	if pv.VersionNo != nil || pv.SnapshotID != nil || !pv.Changed || string(pv.SettingsBefore) != "{}" ||
		pv.SettingsAfter.Rotate != 90 || !pv.SettingsAfter.Grayscale || pv.SettingsAfter.Crop.X != 1 || len(pv.Results) != 4 ||
		pv.Preview.OutputWidth != 10 || pv.Preview.OutputHeight != 12 || pv.Preview.FullWidth != rgb.Height ||
		pv.Results[3].Value == nil || pv.Preview.ColorMode != "bw" {
		t.Fatalf("预览：%+v，预览图 %+v", pv, pv.Preview)
	}
	// 局部处理（M22-3，能力 imageops6）：右转之后框选的亮度对比度、手画的照片框（本机图片找不了照片：当作没有框）；结果的 boxes 在
	// 这张预览对应的全尺寸输出上，就是画的地方。
	res, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[{"type":"rotate","by":90},
		{"type":"adjust","brightness":-20,"contrast":0,"boxes":[{"x":10,"y":20,"w":300,"h":200}]},
		{"type":"photo_boxes","add":[{"x":400,"y":500,"w":100,"h":80}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	boxes, _ := json.Marshal(res.(*OpsPreview).Boxes)
	if a := res.(*OpsPreview).SettingsAfter.Areas; a == nil || len(a.Adjust) != 1 || !strings.Contains(string(boxes),
		`"photos":[{"box":{"x":500,"y":`) || !strings.Contains(string(boxes), `"points":[[400,500],[500,580]]`) ||
		!strings.Contains(string(boxes), `"points":[[10,20],[310,220]]},"type":"adjust","brightness":-20,"contrast":0}]`) {
		t.Fatalf("局部处理的预览：%s", boxes)
	}
	if res, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[]}`); err != nil ||
		res.(*OpsPreview).Changed || !res.(*OpsPreview).Preview.Cached {
		t.Fatalf("ops 为空是打开时的样子：%+v %v", res, err)
	}
	codeOf := func(err error) string {
		var pe *proxy.Error
		if errors.As(err, &pe) {
			return pe.Code
		}
		return ""
	}
	if _, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[{"type":"crop","x":0,"y":0,"w":99999,"h":1,"mode":"cut"}]}`); codeOf(err) != "invalid_ops" {
		t.Fatalf("框出了图应 invalid_ops：%v", err)
	}
	// 文字增强（M18-4b）：没有文字检测模型时 invalid_request、model_unavailable（客户端的说法）。
	_, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[{"type":"text_enhance","level":"medium"}]}`)
	if pe := (*proxy.Error)(nil); !errors.As(err, &pe) || pe.Kind != proxy.KindInvalidRequest || pe.Code != "model_unavailable" ||
		pe.Message != "这台电脑上没有文字检测模型，不能做文字增强" {
		t.Fatalf("没有模型时的文字增强应 model_unavailable：%v", err)
	}
	// 输出文件夹：取消、选了一个；不认识的编号 not_found。
	s.pickOutputDir = func() (string, error) { return "", nil }
	if res, _ = invoke("imageops_pick_output_dir", `{}`); res.(map[string]any)["cancelled"] != true {
		t.Fatalf("取消：%+v", res)
	}
	if _, err = invoke("imageops_batch_start", `{"projectId":null,"label":"x","sources":[{"localId":"`+rgb.LocalID+`"}],"ops":[],
		"current":null,"dest":{"type":"local","dirToken":"nope"}}`); codeOf(err) != "not_found" {
		t.Fatalf("不认识的 dirToken 应 not_found：%v", err)
	}
	// 文件不在了：404，响应里没有本机路径。
	gone := &localImage{id: "gone", path: filepath.Join(t.TempDir(), "机密文件夹", "x.jpg"), name: "x.jpg"}
	s.ops.mu.Lock()
	s.ops.local[gone.id] = gone
	s.ops.mu.Unlock()
	rec = httptest.NewRecorder()
	s.serveLocalThumb(rec, httptest.NewRequest(http.MethodGet, localThumbPrefix+"gone.jpg", nil))
	if rec.Code != http.StatusNotFound || rec.Header().Get("X-Doclite-Error") != "not_found" ||
		bytes.Contains(rec.Body.Bytes(), []byte("机密文件夹")) || bytes.Contains(rec.Body.Bytes(), []byte(filepath.Dir(gone.path))) {
		t.Fatalf("文件不在了的缩略图：%d %s", rec.Code, rec.Body)
	}
	if _, err = invoke("imageops_local_clear", `{}`); err != nil {
		t.Fatal(err)
	}
	if _, err = invoke("imageops_preview", `{"source":{"localId":"`+rgb.LocalID+`"},"ops":[]}`); codeOf(err) != "not_found" {
		t.Fatalf("清掉以后应 not_found：%v", err)
	}
}

// imageops_models（M18-4b）：没装模型时 available false、带原因；装上时等它加载完，这个平台有推理库就是 true，没有时原因里不带
// 本机路径。
func TestImageOpsModels(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), ""), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	s.registerImageOpsCommands()
	b := &Bridge{s: s}
	get := func() map[string]any {
		t.Helper()
		res, err := b.Invoke(context.Background(), "imageops_models", json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return res.(map[string]any)
	}
	if res := get(); res["available"] != false || res["reason"] == nil || res["reason"] == "" {
		t.Fatalf("没装模型：%+v", res)
	}
	dir := t.TempDir()
	s.models = docmodel.New(dir, log)
	res := get()
	ok, reason := s.models.Available()
	if res["available"] != ok || (ok && res["reason"] != nil) {
		t.Fatalf("装上模型：%+v（Available %v %q）", res, ok, reason)
	}
	if r, _ := res["reason"].(string); !ok && (r == "" || strings.Contains(r, dir)) {
		t.Fatalf("原因里不能带路径：%q", r)
	}
}
