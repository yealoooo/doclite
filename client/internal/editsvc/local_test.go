package editsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"testing"
)

// 本机图片：选一个文件夹（只取直接放在里面的，按文件名排序，读不了的写原因）→ 缩略图（长边 360）→ 按操作预览（不连 server）→
// 清掉以后编号不再有效。
func TestLocalImages(t *testing.T) {
	fake := newPreviewServer(t)
	s := newTestService(t, testOptions{server: fake.srv.URL})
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
	preview := func(o string) (json.RawMessage, error) {
		return s.OpsPreview(ctx, OpsPreviewRequest{Source: local, Ops: opsJSON(o)})
	}
	// 预览在服务端（M31-3）：图和操作列表随请求传，服务端回的 JSON 原样（客户端不认识的字段也留着），只在 preview 里填上 url；
	// 预览图经取图地址给页面。
	raw, err := preview(`[{"type":"rotate","by":90}]`)
	if err != nil {
		t.Fatal(err)
	}
	var pv struct {
		Changed bool `json:"changed"`
		Future  int  `json:"future_field"`
		Preview struct {
			URL    string `json:"url"`
			Width  int    `json:"width"`
			Future int    `json:"future_field"`
		} `json:"preview"`
	}
	if json.Unmarshal(raw, &pv) != nil || !pv.Changed || pv.Future != 7 || pv.Preview.Width != 4 || pv.Preview.Future != 8 ||
		pv.Preview.URL == "" || fake.ops != `[{"type":"rotate","by":90}]` || fake.imageSize != rgb.Size {
		t.Fatalf("预览：%s（服务端收到 ops %s、图 %d 字节）", raw, fake.ops, fake.imageSize)
	}
	rec = httptest.NewRecorder()
	s.ServePreview(rec, httptest.NewRequest(http.MethodGet, pv.Preview.URL, nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), fakePreviewJPEG) {
		t.Fatalf("预览图：%d", rec.Code)
	}
	// ops 不对：本机先校验，不发。
	n := fake.calls
	if _, err = preview(`[{"type":"nope"}]`); codeOf(err) != "invalid_request/invalid_ops" || fake.calls != n {
		t.Fatalf("ops 不对应 invalid_ops、不发：%v", err)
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

// previewServer 是假的服务端"应用"（POST /api/imaging/preview）：记下收到的 ops 和图的大小，回固定的 JSON 和预览图。
type previewServer struct {
	srv       *httptest.Server
	calls     int
	ops       string
	imageSize int64
}

var fakePreviewJPEG = []byte{0xFF, 0xD8, 0xFF, 0xD9}

func newPreviewServer(t *testing.T) *previewServer {
	f := &previewServer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if r.URL.Path != "/api/imaging/preview" || r.ParseMultipartForm(64<<20) != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.ops = r.FormValue("ops")
		if _, h, err := r.FormFile("image"); err == nil {
			f.imageSize = h.Size
		}
		mw := multipart.NewWriter(w)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
		pw, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json"}})
		_, _ = pw.Write([]byte(`{"version_no":null,"snapshot_id":null,"changed":true,"settings_before":{},"settings_after":{"rotate":90},
			"results":[{"status":"applied","value":null}],"preview":{"width":4,"height":3,"future_field":8},"boxes":{},"elapsed_ms":1,"future_field":7}`))
		pw, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"image/jpeg"}})
		_, _ = pw.Write(fakePreviewJPEG)
		_ = mw.Close()
	}))
	t.Cleanup(f.srv.Close)
	return f
}
