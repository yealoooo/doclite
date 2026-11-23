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
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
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
	mem := withEngine(s)
	s.uploads = &uploadState{api: upload.NewClient(sess, mem)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: mem})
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

// 自动检测的弯曲矫正（M14）：弯的书页（左边书脊旁弯、上边有黑边、歪 2°）测出网格；批量预览开弯曲矫正写上网格。这一次测出了
// 新的纠斜角度而没要 dewarp 时，原来的网格对不上了：重测后再给去黑边用（M14-4a），结果和一起测 dewarp 的一样，dewarp 仍是 null。
func TestEditDetectDewarp(t *testing.T) {
	const w, h = 1000, 1450
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 245
	}
	box := func(x0, y0, x1, y1 int, v byte) {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				img.Pix[y*w+x] = v
			}
		}
	}
	box(0, 0, w, 50, 20) // 上边的黑边
	rng := rand.New(rand.NewSource(1))
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 34; cell++ {
			x, y := 40+cell*26, 150+line*44
			y += int(math.Round(22 * math.Exp(-float64(x)/150) * float64(y-700) / 650)) // 书脊在左边
			for k := 0; k < 2+rng.Intn(2); k++ {
				yy := y + 2 + rng.Intn(18)
				box(x+rng.Intn(5), yy, x+17+rng.Intn(5), yy+2, 20)
			}
			for k := 0; k < 2; k++ {
				xx := x + 3 + rng.Intn(15)
				box(xx, y+rng.Intn(4), xx+3, y+19+rng.Intn(3), 20)
			}
		}
	}
	// 整页逆时针歪 2°（要顺时针纠 2°）：最近邻取样，转出去的角补成底板的黑。
	tilted := image.NewGray(img.Rect)
	sin, cos := math.Sincos(-2 * math.Pi / 180)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-w/2, float64(y)-h/2
			sx, sy := int(math.Round(cos*dx+sin*dy+w/2)), int(math.Round(-sin*dx+cos*dy+h/2))
			v := byte(20)
			if sx >= 0 && sy >= 0 && sx < w && sy < h {
				v = img.Pix[sy*w+sx]
			}
			tilted.Pix[y*w+x] = v
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, tilted, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	const fid, v1 = "0190a5b2-0000-7000-8000-000000000002", "0190a5b2-0000-7000-8000-0000000000c1"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/obj":
			_, _ = w.Write(data)
		case "/api/files/" + fid + "/snapshots":
			snap := map[string]any{"snapshot_id": v1, "version_no": 1, "snapshot_type": "original", "file_size": len(data),
				"mime_type": "image/jpeg", "content_sha256": hex.EncodeToString(sum[:]), "original_url": srv.URL + "/obj"}
			_ = json.NewEncoder(w).Encode(map[string]any{"file_id": fid, "project_id": "0190a5b2-0000-7000-8000-0000000000a1",
				"snapshots": []any{snap}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.2.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), srv.URL), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	mem := withEngine(s)
	s.uploads = &uploadState{api: upload.NewClient(sess, mem)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: mem})
	defer s.images.Close()
	s.registerImageEditCommands()
	defer s.stopImageBatch()
	b := &Bridge{s: s}
	invoke := func(cmd, args string) any {
		t.Helper()
		res, err := b.Invoke(context.Background(), cmd, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s：%v", cmd, args, err)
		}
		return res
	}
	// 批量预览（也记下原图的来源）：开弯曲矫正、纠斜写上测出的网格、角度。
	p := invoke("imageedit_batch_preview", `{"fileId":"`+fid+`","ops":{"deskew":true,"dewarp":true}}`).(*BatchPreview)
	if a := p.SettingsAfter; a.Dewarp == nil || a.Deskew == nil || math.Abs(a.Deskew.Angle-2) > 0.3 || !p.Changed {
		t.Fatalf("批量预览：%+v", a)
	}
	detect := func(settings, what string) *EditDetect {
		return invoke("imageedit_detect", `{"fileId":"`+fid+`","snapshotId":"`+v1+`","settings":`+settings+
			`,"detect":`+what+`}`).(*EditDetect)
	}
	fresh := detect(`{}`, `["deskew","dewarp","crop"]`)
	if fresh.Dewarp == nil || fresh.Dewarp.Grid == nil || fresh.Crop == nil || fresh.Deskew.Angle == nil {
		t.Fatalf("测 dewarp：%+v", fresh)
	}
	if g, want := fresh.Dewarp.Grid, p.SettingsAfter.Dewarp; g.Cols != want.Cols || !slices.Equal(g.DY, want.DY) {
		t.Fatalf("检测和批量预览的网格不一样：%+v / %+v", g, want)
	}
	// 原来的网格是旧的（整页往下挪 10%），这次又测了纠斜：重测网格再找黑边。
	stale := detect(`{"dewarp":{"cols":2,"rows":2,"dy":[-1000,-1000,-1000,-1000]}}`, `["deskew","crop"]`)
	if stale.Dewarp != nil || stale.Crop == nil || *stale.Crop != *fresh.Crop {
		t.Fatalf("原来的网格对不上时：%+v，应同 %+v", stale.Crop, fresh.Crop)
	}
	// 方向、角度都没变：原来的网格照用（框按它挪过）。
	kept := detect(`{"deskew":{"angle":`+strconv.FormatFloat(*fresh.Deskew.Angle, 'f', 1, 64)+
		`},"dewarp":{"cols":2,"rows":2,"dy":[-1000,-1000,-1000,-1000]}}`, `["crop"]`)
	if kept.Crop == nil || kept.Crop.Y <= fresh.Crop.Y+h/20 {
		t.Fatalf("原来的网格没变时应照用：%+v（重测的 %+v）", kept.Crop, fresh.Crop)
	}
}
