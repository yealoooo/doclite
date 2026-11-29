package shell

// 连真 server 跑一遍 imageops 的批量（设置 DOCLITE_IT_SERVER 才跑，例如 http://127.0.0.1:29081）：
//
//	DOCLITE_IT_SERVER=http://127.0.0.1:29081 go test ./internal/shell/ -run IntegrationImageOps -v
//
// 账号默认 demo_scanner / demo123456（DOCLITE_IT_USERNAME、DOCLITE_IT_PASSWORD），项目默认第一个能进的（DOCLITE_IT_PROJECT
// 指定项目编码）。在项目根下建一个"M17-2 集成 <时间>"文件夹，做完删掉（软删除）。图是现画的，每次运行内容不同（不会和以前
// 传过的判为重复）。四步：本机 3 张 → 传进一个文件夹（再跑一遍不再传，传到别的文件夹被查重跳过）；本机 3 张 → 写到本机（再跑一遍出现"(1)"）；
// 项目里 3 页 → 原位置（出 edit 版本，能撤销）；项目里 3 页 → 另一个文件夹（出现新文件，原页不动）。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"doclite/client/internal/imagebatch"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
)

// itPage 画一页"文字"（灰度 JPEG，700×1000），内容由 seed 定。
func itPage(seed int64) []byte {
	const w, h = 700, 1000
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 240
	}
	rng := rand.New(rand.NewSource(seed))
	for y := 100; y < 850; y += 40 {
		for x := 80; x < 600; {
			bw := 14 + rng.Intn(30)
			for yy := y; yy < y+16; yy++ {
				for xx := x; xx < min(x+bw, 620); xx++ {
					img.Pix[yy*w+xx] = 30
				}
			}
			x += bw + 6 + rng.Intn(10)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func TestIntegrationImageOps(t *testing.T) {
	server := os.Getenv("DOCLITE_IT_SERVER")
	if server == "" {
		t.Skip("没有设置 DOCLITE_IT_SERVER（连真 server 的集成测试）")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), server), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	mem := withEngine(s)
	s.uploads = &uploadState{api: upload.NewClient(sess, mem)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: mem})
	defer s.images.Close()
	sess.Observe(func(req *proxy.Request, status int, body []byte) { // 同 images.go：登录、退出时清来源记录
		s.images.Observe(sess.Server(), req.Method, req.Path, status, body)
	})
	s.registerImageEditCommands()
	defer s.stopImageBatch()
	b := &Bridge{s: s}
	ctx := context.Background()

	fetch := func(method, path string, body, out any) int {
		t.Helper()
		req := &proxy.Request{Method: method, Path: path, Headers: map[string]string{"accept": "application/json"}}
		if body != nil {
			raw, _ := json.Marshal(body)
			text := string(raw)
			req.Body = &text
			req.Headers["content-type"] = "application/json"
		}
		resp, err := sess.Fetch(ctx, req)
		if err != nil {
			t.Fatalf("%s %s：%v", method, path, err)
		}
		if out != nil && resp.Status < 300 {
			if err := json.Unmarshal([]byte(resp.Body), out); err != nil {
				t.Fatalf("%s %s 的响应：%v", method, path, err)
			}
		}
		return resp.Status
	}
	user, pass := os.Getenv("DOCLITE_IT_USERNAME"), os.Getenv("DOCLITE_IT_PASSWORD")
	if user == "" {
		user, pass = "demo_scanner", "demo123456"
	}
	if st := fetch(http.MethodPost, proxy.LoginPath, map[string]string{"username": user, "password": pass}, nil); st != 200 {
		t.Fatalf("登录失败：HTTP %d", st)
	}
	type project struct {
		ID           string `json:"id"`
		ProjectCode  string `json:"project_code"`
		Status       string `json:"status"`
		RootFolderID string `json:"root_folder_id"`
	}
	var projects []project
	fetch(http.MethodGet, "/api/projects", nil, &projects)
	idx := slices.IndexFunc(projects, func(p project) bool {
		if code := os.Getenv("DOCLITE_IT_PROJECT"); code != "" {
			return p.ProjectCode == code
		}
		return p.Status == "active"
	})
	if idx < 0 {
		t.Fatal("这个账号没有能进的项目")
	}
	proj := projects[idx]
	stamp := time.Now().Format("0102-150405.000")
	mkdir := func(parent, name string) string {
		t.Helper()
		var f struct {
			ID string `json:"id"`
		}
		if st := fetch(http.MethodPost, "/api/folders", map[string]any{"parent_id": parent, "folder_name": name}, &f); st != 201 {
			t.Fatalf("建文件夹 %s：HTTP %d", name, st)
		}
		return f.ID
	}
	root := mkdir(proj.RootFolderID, "M17-2 集成 "+stamp)
	t.Cleanup(func() { fetch(http.MethodDelete, "/api/folders/"+root, nil, nil) })
	fromLocal, pages, copies := mkdir(root, "本机传来的"), mkdir(root, "项目里的页"), mkdir(root, "另存的")
	type entry struct {
		FileID    string `json:"file_id"`
		FileName  string `json:"file_name"`
		VersionNo int64  `json:"version_no"`
	}
	list := func(folder string) []entry {
		t.Helper()
		var ch struct {
			Files []entry `json:"files"`
		}
		if st := fetch(http.MethodGet, "/api/folders/"+folder+"/children", nil, &ch); st != 200 {
			t.Fatalf("列文件夹：HTTP %d", st)
		}
		return ch.Files
	}
	names := func(files []entry) []string {
		var out []string
		for _, f := range files {
			out = append(out, f.FileName)
		}
		slices.Sort(out)
		return out
	}
	invoke := func(cmd string, args any) any {
		t.Helper()
		raw, _ := json.Marshal(args)
		res, err := b.Invoke(ctx, cmd, raw)
		if err != nil {
			t.Fatalf("%s：%v", cmd, err)
		}
		return res
	}
	// run 开一批、等它做完，返回带每页的状态。
	run := func(args map[string]any) *imagebatch.Status {
		t.Helper()
		st := invoke("imageops_batch_start", args).(*imagebatch.Status)
		pid, _ := args["projectId"].(string)
		deadline := time.Now().Add(3 * time.Minute)
		for {
			cur, err := s.edit.batch.Status(pid, true)
			if err != nil || cur == nil || cur.BatchID != st.BatchID {
				t.Fatalf("查这一批的状态：%+v %v", cur, err)
			}
			if cur.State != imagebatch.StateRunning && cur.Counts.Processing == 0 {
				return cur
			}
			if time.Now().After(deadline) {
				t.Fatalf("三分钟还没做完：%+v", cur.Counts)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	describe := func(st *imagebatch.Status) string {
		raw, _ := json.Marshal(st.Pages)
		return fmt.Sprintf("%s %+v %s", st.State, st.Counts, raw)
	}
	seed := time.Now().UnixNano()

	// 本机 3 张图（扩展名各不同，输出都是 jpg）。
	localDir := t.TempDir()
	var localPaths []string
	for i, name := range []string{"扫描 1.jpg", "扫描 2.JPG", "扫描 10.jpeg"} {
		p := filepath.Join(localDir, name)
		if err := os.WriteFile(p, itPage(seed+int64(i)), 0o644); err != nil {
			t.Fatal(err)
		}
		localPaths = append(localPaths, p)
	}
	s.pickLocal = func(string) ([]string, error) { return localPaths, nil }
	pick := invoke("imageops_pick_local", map[string]any{"mode": "files"}).(LocalPick)
	if len(pick.Items) != 3 || pick.Items[0].Name != "扫描 1.jpg" || pick.Items[2].Name != "扫描 10.jpeg" {
		t.Fatalf("选本机图片：%+v", pick)
	}
	var localSources []map[string]any
	for _, it := range pick.Items {
		localSources = append(localSources, map[string]any{"localId": it.LocalID})
	}
	ops := []map[string]any{{"type": "rotate", "by": 90}, {"type": "whiten", "level": "small"},
		{"type": "erase", "boxes": []map[string]int{{"x": 5, "y": 5, "w": 20, "h": 20}}}}

	t.Run("本机 → 文件夹", func(t *testing.T) {
		args := map[string]any{"projectId": proj.ID, "label": "本机 3 张", "sources": localSources, "ops": ops, "current": 0,
			"dest": map[string]any{"type": "folder", "folderId": fromLocal}}
		st := run(args)
		if st.State != imagebatch.StateFinished || st.Counts.Done != 3 || st.Dest.FolderID != fromLocal {
			t.Fatalf("传进文件夹：%s", describe(st))
		}
		files := list(fromLocal)
		if got := names(files); !slices.Equal(got, []string{"扫描 1.jpg", "扫描 10.jpg", "扫描 2.jpg"}) {
			t.Fatalf("文件夹里的文件：%v", got)
		}
		for i, p := range st.Pages {
			if p.Output == nil || p.Output.FileID == nil || !slices.ContainsFunc(files, func(e entry) bool { return e.FileID == *p.Output.FileID }) ||
				p.Settings.Rotate != 90 || (len(p.Settings.Erase) == 1) != (i == 0) {
				t.Errorf("第 %d 页：%+v", i, p)
			}
		}
		if _, err := b.Invoke(ctx, "imageedit_batch_undo", json.RawMessage(`{"batchId":"`+st.BatchID+`"}`)); err == nil {
			t.Error("存成新文件的批次不该能撤销")
		}
		// 再跑一遍：同名同内容已经在这个文件夹里（already_uploaded），三页算做完、不再传，文件夹里还是 3 个。
		st = run(args)
		if st.Counts.Done != 3 || st.Pages[0].Output == nil || st.Pages[0].Output.FileID != nil || len(list(fromLocal)) != 3 {
			t.Fatalf("再跑一遍应当不再传：%s", describe(st))
		}
		// 传到另一个文件夹：内容在项目里已经有了，被查重跳过。
		other := mkdir(root, "查重")
		args["dest"] = map[string]any{"type": "folder", "folderId": other}
		st = run(args)
		if st.Counts.Skipped != 3 || *st.Pages[0].Reason != imagebatch.ReasonDuplicate || len(list(other)) != 0 {
			t.Fatalf("内容重复应被跳过：%s", describe(st))
		}
	})

	t.Run("本机 → 本机", func(t *testing.T) {
		out := t.TempDir()
		s.pickOutputDir = func() (string, error) { return out, nil }
		dir := invoke("imageops_pick_output_dir", map[string]any{}).(map[string]any)
		args := map[string]any{"projectId": nil, "label": "下载到本机", "sources": localSources, "ops": ops, "current": nil,
			"dest": map[string]any{"type": "local", "dirToken": dir["dir_token"]}}
		st := run(args)
		if st.Counts.Done != 3 || st.Dest.Path != out || st.ProjectID != "" {
			t.Fatalf("写到本机：%s", describe(st))
		}
		found, _ := filepath.Glob(filepath.Join(out, "*"))
		if len(found) != 3 || filepath.Base(*st.Pages[2].Output.Path) != "扫描 10.jpg" {
			t.Fatalf("写出的文件：%v", found)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(mustRead(t, *st.Pages[0].Output.Path)))
		if err != nil || cfg.Width != 1000 || cfg.Height != 700 { // 转了 90°
			t.Fatalf("写出的图：%+v %v", cfg, err)
		}
		st = run(args)
		found, _ = filepath.Glob(filepath.Join(out, "*"))
		if st.Counts.Done != 3 || len(found) != 6 || filepath.Base(*st.Pages[0].Output.Path) != "扫描 1 (1).jpg" {
			t.Fatalf("再跑一遍应出现 (1)：%v %s", found, describe(st))
		}
	})

	// 项目里的 3 页：先当普通文件传进去。
	var pageSources []map[string]any
	var pageIDs []string
	for i := range 3 {
		data := itPage(seed + 100 + int64(i))
		sum := sha256.Sum256(data)
		name := fmt.Sprintf("第 %d 页.jpg", i+1)
		ing, err := s.uploads.api.UploadData(ctx, server, pages, name, hex.EncodeToString(sum[:]), nil, data)
		if err != nil {
			t.Fatalf("传第 %d 页：%v", i+1, err)
		}
		pageIDs = append(pageIDs, ing.FileID)
		pageSources = append(pageSources, map[string]any{"fileId": ing.FileID, "name": name})
	}
	type snap struct {
		VersionNo    int64  `json:"version_no"`
		SnapshotType string `json:"snapshot_type"`
		EditOps      struct {
			Steps json.RawMessage `json:"steps"`
		} `json:"edit_ops"`
	}
	current := func(fid string) snap {
		t.Helper()
		var res struct {
			Snapshots []snap `json:"snapshots"`
		}
		if st := fetch(http.MethodGet, "/api/files/"+fid+"/snapshots", nil, &res); st != 200 || len(res.Snapshots) == 0 {
			t.Fatalf("取版本：HTTP %d", st)
		}
		return slices.MaxFunc(res.Snapshots, func(a, b snap) int { return int(a.VersionNo - b.VersionNo) })
	}

	t.Run("项目里的页 → 另一个文件夹", func(t *testing.T) {
		pv := invoke("imageops_preview", map[string]any{"source": pageSources[0], "ops": ops}).(*OpsPreview)
		if pv.VersionNo == nil || *pv.VersionNo != 1 || !pv.Changed || pv.Preview.Width == 0 {
			t.Fatalf("预览：%+v", pv)
		}
		st := run(map[string]any{"projectId": proj.ID, "label": "另存", "sources": pageSources, "ops": ops, "current": 1,
			"dest": map[string]any{"type": "folder", "folderId": copies}})
		if st.Counts.Done != 3 {
			t.Fatalf("另存到别的文件夹：%s", describe(st))
		}
		if got := names(list(copies)); !slices.Equal(got, []string{"第 1 页.jpg", "第 2 页.jpg", "第 3 页.jpg"}) {
			t.Fatalf("另一个文件夹里的文件：%v", got)
		}
		for i, fid := range pageIDs {
			if cur := current(fid); cur.VersionNo != 1 || cur.SnapshotType != "original" {
				t.Errorf("原来的第 %d 页不该动：%+v", i+1, cur)
			}
			if p := st.Pages[i]; p.Output == nil || *p.Output.FileID == fid || p.After != nil || (len(p.Settings.Erase) == 1) != (i == 1) {
				t.Errorf("第 %d 页：%+v", i+1, p)
			}
		}
	})

	t.Run("项目里的页 → 原位置", func(t *testing.T) {
		// 单页保存：版本号不对是 conflict 的样子；对的出 edit 版本。
		save := invoke("imageops_save", map[string]any{"fileId": pageIDs[0], "expectedVersionNo": 7,
			"ops": []map[string]any{{"type": "despeckle", "level": "small"}}}).(*OpsSaveOutcome)
		if save.Error == nil || save.Error.Code != "conflict" || save.Result != nil {
			t.Fatalf("版本号不对：%+v", save)
		}
		save = invoke("imageops_save", map[string]any{"fileId": pageIDs[0], "expectedVersionNo": 1,
			"ops": []map[string]any{{"type": "despeckle", "level": "small"}}}).(*OpsSaveOutcome)
		if cur := current(pageIDs[0]); save.Error != nil || !save.Changed || cur.VersionNo != 2 ||
			string(cur.EditOps.Steps) != `[{"type":"despeckle","status":"applied"}]` {
			t.Fatalf("单页保存：%+v，处理记录 %s", save, cur.EditOps.Steps)
		}
		same := invoke("imageops_save", map[string]any{"fileId": pageIDs[0], "expectedVersionNo": 2,
			"ops": []map[string]any{{"type": "despeckle", "level": "small"}}}).(*OpsSaveOutcome)
		if same.Changed || same.Result != nil || same.Error != nil || current(pageIDs[0]).VersionNo != 2 {
			t.Fatalf("没有变化不该传：%+v", same)
		}
		st := run(map[string]any{"projectId": proj.ID, "label": "原位置", "sources": pageSources, "ops": ops, "current": nil,
			"dest": map[string]any{"type": "inplace"}})
		if st.Counts.Done != 3 || st.Dest.Type != "inplace" {
			t.Fatalf("原位置：%s", describe(st))
		}
		for i, fid := range pageIDs {
			cur := current(fid)
			// 没有 current：手画的擦除框哪页都不做，处理记录里也没有（M22-1）。
			if p := st.Pages[i]; cur.SnapshotType != "edit" || p.After == nil || p.After.VersionNo != cur.VersionNo ||
				p.Settings.Rotate != 90 || len(p.Settings.Erase) != 0 || (i == 0) != (p.Settings.Despeckle != nil) ||
				string(cur.EditOps.Steps) != `[{"type":"rotate","status":"applied"},{"type":"whiten","status":"applied"}]` {
				t.Errorf("第 %d 页：%+v，当前 %+v，处理记录 %s", i+1, p, cur, cur.EditOps.Steps)
			}
		}
		invoke("imageedit_batch_undo", map[string]any{"batchId": st.BatchID})
		deadline := time.Now().Add(time.Minute)
		for {
			st, _ = s.edit.batch.Status(proj.ID, true)
			if st.State == imagebatch.StateUndone || time.Now().After(deadline) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if st.State != imagebatch.StateUndone || st.Counts.UndoDone != 3 {
			t.Fatalf("撤销：%s", describe(st))
		}
		for i, fid := range pageIDs {
			if cur := current(fid); cur.SnapshotType != "restore" {
				t.Errorf("撤销后第 %d 页的当前版本应是 restore：%+v", i+1, cur)
			}
		}
	})
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
