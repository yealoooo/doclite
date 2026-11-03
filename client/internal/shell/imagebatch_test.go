package shell

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
)

// 批量预览的 settings_before：当前版本没有参数（这里是恢复成原始上传的那一版）时是 {}，有参数时是规整后的参数；
// 开了二值化时处理后的预览是黑白、带这次用的阈值。
func TestBatchPreviewSettingsBefore(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 120, 160))
	for i := range img.Pix {
		img.Pix[i] = 240
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	const fid, v1, v2 = "0190a5b2-0000-7000-8000-000000000001", "0190a5b2-0000-7000-8000-0000000000b1",
		"0190a5b2-0000-7000-8000-0000000000b2"
	cur := map[string]any{"snapshot_id": v2, "version_no": 2, "snapshot_type": "restore", "base_snapshot_id": v1,
		"parent_snapshot_id": v1, "edit_ops": map[string]any{"source_snapshot_id": v1, "source_version_no": 1},
		"file_size": len(data), "mime_type": "image/jpeg", "content_sha256": hex.EncodeToString(sum[:])}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/obj":
			_, _ = w.Write(data)
		case "/api/files/" + fid + "/snapshots":
			v1snap := map[string]any{"snapshot_id": v1, "version_no": 1, "snapshot_type": "original", "file_size": len(data),
				"mime_type": "image/jpeg", "content_sha256": hex.EncodeToString(sum[:]), "original_url": srv.URL + "/obj"}
			_ = json.NewEncoder(w).Encode(map[string]any{"file_id": fid, "project_id": "0190a5b2-0000-7000-8000-0000000000a1",
				"snapshots": []any{v1snap, cur}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.2.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), srv.URL), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	s.uploads = &uploadState{api: upload.NewClient(sess)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server})
	defer s.images.Close()
	s.registerImageEditCommands()
	defer s.stopImageBatch()
	b := &Bridge{s: s}
	preview := func() *BatchPreview {
		t.Helper()
		res, err := b.Invoke(context.Background(), "imageedit_batch_preview",
			json.RawMessage(`{"fileId":"`+fid+`","ops":{"rotate":90}}`))
		if err != nil {
			t.Fatal(err)
		}
		return res.(*BatchPreview)
	}
	if p := preview(); string(p.SettingsBefore) != "{}" || p.SettingsAfter.Rotate != 90 || !p.Changed {
		t.Fatalf("没有参数时 settings_before 应为 {}：%s %+v", p.SettingsBefore, p.SettingsAfter)
	}
	cur["edit_ops"] = map[string]any{"source_snapshot_id": v1, "settings": map[string]any{"rotate": 180}}
	if p := preview(); string(p.SettingsBefore) != `{"rotate":180}` || p.SettingsAfter.Rotate != 270 {
		t.Fatalf("有参数时 settings_before：%s %+v", p.SettingsBefore, p.SettingsAfter)
	}
	// 开二值化：处理后保存成 1 位 TIFF G4（M14）、黑白，带这次用的阈值；处理前的没有阈值（null）。
	res, err := b.Invoke(context.Background(), "imageedit_batch_preview",
		json.RawMessage(`{"fileId":"`+fid+`","ops":{"whiten":"medium","binarize":{"threshold":0}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := res.(*BatchPreview)
	raw, _ := json.Marshal(p.Before)
	if a := p.After; a.Format != "tiff" || a.ColorMode != "bw" || a.BinarizeThreshold == nil || *a.BinarizeThreshold < 1 ||
		!bytes.Contains(raw, []byte(`"binarize_threshold":null`)) || *p.SettingsAfter.Whiten != "medium" {
		t.Fatalf("开二值化的批量预览：%+v，处理前 %s", p.After, raw)
	}
}
