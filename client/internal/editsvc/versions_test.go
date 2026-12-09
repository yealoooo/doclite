package editsvc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"log/slog"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editenv"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
	"doclite/imaging/versions"
)

// textPagePNG 是合成的一页（灰度 PNG，w×h）：浅灰的纸上一行行像字的笔画。
func textPagePNG(t *testing.T, w, h int, seed int64) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(226 + rng.Intn(4))
	}
	box := func(x0, y0, x1, y1 int) {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				img.Pix[y*w+x] = 30
			}
		}
	}
	for y := 80; y+16 < h-80; y += 34 {
		for x := 60; x+16 < w-60; x += 18 {
			for k := 0; k < 2+rng.Intn(2); k++ {
				yy := y + rng.Intn(13)
				box(x, yy, x+16-rng.Intn(3), yy+2)
			}
			xx := x + 2 + rng.Intn(11)
			box(xx, y, xx+2, y+16)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 版本对比：参数错误、不是这一页的版本（not_found）、不是同一张原图（not_aligned）、历史、对齐、差异（擦掉的那块，可能是
// 擦除那一步）、再问直接给（cached）、退出登录后清掉；整张解码超过内存预算时用切块的一层。
func TestVersionCompare(t *testing.T) {
	const fid = "0190a5b2-0000-7000-8000-000000000101"
	const v1, v2, v3 = "0190a5b2-0000-7000-8000-0000000001a1", "0190a5b2-0000-7000-8000-0000000001a2",
		"0190a5b2-0000-7000-8000-0000000001a3"
	const w, h = 800, 1130
	log := slog.New(slog.DiscardHandler)
	objects := map[string][]byte{"/o1": textPagePNG(t, w, h, 1), "/o3": textPagePNG(t, w, h, 2)}

	// v2 是 v1 右转、擦掉一块（原图的 (150, 200) 起 200×100）、去底色：用引擎真的生成。
	st := imageedit.Settings{Rotate: 90, Erase: []imageedit.EraseBox{{X: h - 300, Y: 150, W: 100, H: 200}}, Whiten: ptrS("small")}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "v1.png"), objects["/o1"], 0o600); err != nil {
		t.Fatal(err)
	}
	env := editenv.NewEnv(membudget.New(editenv.MemoryLimit()), nil, log)
	p, err := env.Generate(context.Background(), filepath.Join(dir, "v1.png"), st, imageedit.GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	objects["/o2"] = p.Data
	editOps, _ := imageedit.EditOps(p.Settings, []imageedit.Step{{Type: "rotate", Status: "applied"},
		{Type: "erase", Status: "applied"}, {Type: "whiten", Status: "applied"}}, "")

	var srv *httptest.Server
	snap := func(id string, no int, typ, obj string, width, height int, extra map[string]any) map[string]any {
		data := objects[obj]
		sum := sha256.Sum256(data)
		m := map[string]any{"snapshot_id": id, "version_no": no, "snapshot_type": typ, "width_px": width, "height_px": height,
			"dpi": 100, "file_size": len(data), "mime_type": "image/png", "content_sha256": hex.EncodeToString(sum[:]),
			"original_url": srv.URL + obj, "base_snapshot_id": nil, "parent_snapshot_id": nil, "edit_ops": nil}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	snapshotsCalls := 0
	srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if data, ok := objects[r.URL.Path]; ok {
			_, _ = rw.Write(data)
			return
		}
		if r.URL.Path != "/api/files/"+fid+"/snapshots" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		snapshotsCalls++
		_ = json.NewEncoder(rw).Encode(map[string]any{"file_id": fid, "project_id": "0190a5b2-0000-7000-8000-0000000000a1",
			"snapshots": []any{
				snap(v1, 1, "original", "/o1", w, h, nil),
				snap(v2, 2, "edit", "/o2", p.Width, p.Height, map[string]any{"base_snapshot_id": v1, "parent_snapshot_id": v1,
					"edit_ops": json.RawMessage(editOps)}),
				snap(v3, 3, "rescan", "/o3", w, h, nil),
			}})
	}))
	defer srv.Close()

	s := newTestService(t, testOptions{server: srv.URL})
	ctx := context.Background()
	id := bridge.ParseID
	pair := func(l, r string) VersionPair { return VersionPair{FileID: id(fid), Left: id(l), Right: id(r)} }

	// 参数错误、不是这一页的版本。
	for _, c := range []struct {
		name string
		call func() error
		want string
	}{
		{"history 文件 id 不对", func() error { _, err := s.History(ctx, id("nope")); return err }, "invalid_request/"},
		{"compare left 不对", func() error { _, err := s.Compare(ctx, pair("nope", v2)); return err }, "invalid_request/"},
		{"diff 没有 right", func() error { _, err := s.Diff(ctx, pair(v1, "")); return err }, "invalid_request/"},
		{"compare 不是这一页的版本", func() error {
			_, err := s.Compare(ctx, pair(v1, "0190a5b2-0000-7000-8000-0000000001ff"))
			return err
		}, "invalid_request/not_found"},
		{"diff 不是这一页的版本", func() error {
			_, err := s.Diff(ctx, pair("0190a5b2-0000-7000-8000-0000000001ff", v2))
			return err
		}, "invalid_request/not_found"},
		{"diff 不是同一张原图", func() error { _, err := s.Diff(ctx, pair(v1, v3)); return err }, "invalid_request/not_aligned"},
	} {
		if err := c.call(); codeOf(err) != c.want {
			t.Errorf("%s：%v（%s），应为 %s", c.name, err, codeOf(err), c.want)
		}
	}

	hist, err := s.History(ctx, id(fid))
	if err != nil {
		t.Fatal(err)
	}
	if h := hist; len(h.Versions) != 3 || len(h.Versions[1].Steps) != 3 || h.Versions[1].Inferred ||
		h.Versions[1].Steps[1].Type != "erase" || h.Versions[1].Steps[1].Change != "added" {
		t.Fatalf("历史：%+v", h)
	}
	c, err := s.Compare(ctx, pair(v1, v2))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Aligned || *c.Rotation != 90 || c.Right.Width != h || len(c.Versions) != 1 {
		t.Fatalf("对比：%+v", c)
	}

	// 差异：擦掉的那块是"少了"，可能是 v2 的擦除；再问直接给。
	e := st.Erase[0]
	check := func(name string, d *versions.CompareDiff) {
		t.Helper()
		if len(d.Regions) == 0 || d.More != 0 || d.Less != len(d.Regions) {
			t.Fatalf("%s：%+v", name, d)
		}
		for _, r := range d.Regions {
			if r.Kind != "less" || r.Cause == nil || *r.Cause != (versions.StepRef{VersionNo: 2, Type: "erase"}) || r.CausePage ||
				r.X < e.X-3 || r.Y < e.Y-3 || r.X+r.W > e.X+e.W+3 || r.Y+r.H > e.Y+e.H+3 {
				t.Fatalf("%s：%+v 应在擦除框 %+v 里、可能是擦除", name, r, e)
			}
		}
		if q, _ := json.Marshal(d.Quiet); string(q) != `[{"version_no":2,"type":"rotate"},{"version_no":2,"type":"whiten"}]` {
			t.Fatalf("%s：quiet %s", name, q)
		}
	}
	d, err := s.Diff(ctx, pair(v1, v2))
	if err != nil {
		t.Fatal(err)
	}
	check("差异", d)
	if d.Cached {
		t.Fatal("第一次不应 cached")
	}
	calls := snapshotsCalls
	if d, err = s.Diff(ctx, pair(v1, v2)); err != nil || !d.Cached || snapshotsCalls != calls+1 {
		t.Fatalf("再问应 cached（照样现读 snapshots）：%+v %v", d, err)
	}
	if d, err = s.Diff(ctx, pair(v2, v2)); err != nil || len(d.Regions) != 0 {
		t.Fatalf("同一版：%+v %v", d, err)
	}
	s.LoggedOut() // 退出登录：清掉
	if d, err = s.Diff(ctx, pair(v1, v2)); err != nil || d.Cached {
		t.Fatalf("退出登录后不应 cached：%+v %v", d, err)
	}

	// 整张解码超过引擎的内存预算：用切块（没切过的先切），结果一样。
	s.env = editenv.NewEnv(membudget.New(1<<20), nil, log)
	s.ops.diffs.clear()
	if d, err = s.Diff(ctx, pair(v1, v2)); err != nil {
		t.Fatal(err)
	}
	check("用切块", d)
	if n := s.images.Stats().Counters.Tilings; n != 2 {
		t.Fatalf("应当切了两版的块：%d", n)
	}
}

func ptrS(v string) *string { return &v }

// 批次记录的目录建不了时，批量命令报"批量修图不可用"，单页的版本历史照常能用（不经批量的执行器取版本）。
func TestVersionHistoryWithoutBatch(t *testing.T) {
	const fid = "0190a5b2-0000-7000-8000-000000000102"
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files/"+fid+"/snapshots" {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"file_id": fid, "project_id": "0190a5b2-0000-7000-8000-0000000000a1",
			"snapshots": []any{map[string]any{"snapshot_id": "0190a5b2-0000-7000-8000-0000000001b1", "version_no": 1,
				"snapshot_type": "original", "width_px": 100, "height_px": 140, "dpi": 100, "original_url": nil,
				"base_snapshot_id": nil, "parent_snapshot_id": nil, "edit_ops": nil}}})
	}))
	defer srv.Close()
	s := newTestService(t, testOptions{server: srv.URL, noBatch: true})
	if s.batch != nil {
		t.Fatal("数据目录是文件时执行器应建不了")
	}
	if _, err := s.Batches(); err == nil {
		t.Fatal("批量命令应报批量修图不可用")
	}
	hist, err := s.History(context.Background(), bridge.ParseID(fid))
	if err != nil || len(hist.Versions) != 1 {
		t.Fatalf("版本历史：%v %+v", err, hist)
	}
}
