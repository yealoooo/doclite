package imagebatch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

const projectID = "0190a5b2-0000-7000-8000-0000000000a1"

func fileID(n int) string { return fmt.Sprintf("0190a5b2-0000-7000-8000-%012d", n) }

// page 画一页"文字"（一行行深色的短块，像词），逆时针转 skew 度（要顺时针转 skew 度才正），编成 JPEG。
func page(skew float64, seed int64) []byte {
	const w, h = 700, 1000
	src := image.NewGray(image.Rect(0, 0, w, h))
	for i := range src.Pix {
		src.Pix[i] = 245
	}
	rng := rand.New(rand.NewSource(seed))
	for y := 100; y < 850; y += 40 {
		for x := 80; x < 600; {
			bw := 14 + rng.Intn(30)
			for yy := y; yy < y+16; yy++ {
				for xx := x; xx < min(x+bw, 620); xx++ {
					src.Pix[yy*w+xx] = 30
				}
			}
			x += bw + 6 + rng.Intn(10)
		}
	}
	img := image.NewGray(src.Rect)
	a := skew * math.Pi / 180
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-w/2, float64(y)-h/2
			sx, sy := int(math.Round(dx*math.Cos(a)-dy*math.Sin(a)+w/2)), int(math.Round(dx*math.Sin(a)+dy*math.Cos(a)+h/2))
			v := uint8(255)
			if sx >= 0 && sy >= 0 && sx < w && sy < h {
				v = src.Pix[sy*w+sx]
			}
			img.Pix[y*w+x] = v
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// fakeSnap、fakeFile、fakeServer 是假的 server：snapshots、edit、restore 和原图的下载地址。
type fakeSnap struct {
	id, typ      string
	no           int64
	base, parent *string
	ops          json.RawMessage
	data         []byte
}

type fakeFile struct {
	snaps []*fakeSnap
	gone  bool // 已删除：snapshots、edit、restore 都 404
	// editConflict：edit 一律 409 conflict（处理期间出了新版本）。
	editConflict bool
	// editFail、restoreFail：接下来这么多次 edit、restore 回 500（server 出错，可以重试）。
	editFail, restoreFail int
	// dropEditResponse：接下来这么多次 edit 照常收下，但不回响应（断开连接）。
	dropEditResponse int
	// commitThenConflict：edit 照常收下，却回 409 conflict（像是上一次的请求晚一步提交了）。
	commitThenConflict bool
	// restoreConflict：restore 一律 409 conflict；snapshotsStatus 不为 0 时 snapshots 回这个状态码。
	restoreConflict bool
	snapshotsStatus int
	// noOriginalURL：snapshots 里原图的地址是 null（存储停用）。
	noOriginalURL bool
	// onSnapshots 在回 snapshots 之前调用（可为 nil）。
	onSnapshots func()
	edits       []formFields
}

type formFields = map[string]string // 一次 edit 的表单字段

type fakeServer struct {
	t   *testing.T
	srv *httptest.Server

	mu           sync.Mutex
	files        map[string]*fakeFile
	unauthorized bool
	seq          int
	restores     int
	// current 是壳里配置的服务器（测试里可以换成别的，模拟换服务器地址）。
	current atomic.Value
	// folderRules、uploaded：存成新文件（M17，ops_test.go）时按文件名定预检、上传怎么回；uploaded 是收下的文件名。
	folderRules map[string]*folderRule
	uploaded    []string
}

// folderRule 是一个文件名在预检、上传时的表现。
type folderRule struct {
	check     string // 预检："dup" 内容重复、"already" 同名同内容已在这个文件夹
	uploadDup bool   // 上传回 409 duplicate_content
	fail500   int    // 接下来这么多次上传回 500
	drop      int    // 接下来这么多次上传不回响应（断开连接）
	uploads   int    // 收到了几次上传
}

func newFakeServer(t *testing.T) *fakeServer {
	f := &fakeServer{t: t, files: map[string]*fakeFile{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	f.current.Store(f.srv.URL)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeServer) server() string { return f.current.Load().(string) }

func (f *fakeServer) add(fid string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[fid] = &fakeFile{snaps: []*fakeSnap{{id: f.newID(), typ: "original", no: 1, data: data}}}
}

func (f *fakeServer) newID() string {
	f.seq++
	return fmt.Sprintf("0190a5b2-0000-7000-9000-%012d", f.seq)
}

func (ff *fakeFile) cur() *fakeSnap { return ff.snaps[len(ff.snaps)-1] }

func (ff *fakeFile) byID(id string) *fakeSnap {
	for _, s := range ff.snaps {
		if s.id == id {
			return s
		}
	}
	return nil
}

func baseOf(s *fakeSnap) string {
	if s.base != nil {
		return *s.base
	}
	return s.id
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiErr(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"code": code, "message": code})
}

func (f *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 2 && parts[0] == "obj" { // 原图（预签名地址）
		for _, ff := range f.files {
			if s := ff.byID(parts[1]); s != nil {
				_, _ = w.Write(s.data)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "folders" && r.Method == http.MethodPost {
		f.serveFolder(w, r, parts[3])
		return
	}
	if len(parts) != 4 || parts[0] != "api" || parts[1] != "files" {
		apiErr(w, http.StatusNotFound, "not_found")
		return
	}
	if f.unauthorized {
		apiErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ff := f.files[parts[2]]
	if ff == nil || ff.gone {
		apiErr(w, http.StatusNotFound, "not_found")
		return
	}
	switch {
	case r.Method == http.MethodGet && parts[3] == "snapshots":
		if ff.snapshotsStatus != 0 {
			apiErr(w, ff.snapshotsStatus, "status_"+strconv.Itoa(ff.snapshotsStatus))
			return
		}
		if ff.onSnapshots != nil {
			ff.onSnapshots()
		}
		var list []map[string]any
		for _, s := range ff.snaps {
			sum := sha256.Sum256(s.data)
			var orig any = f.srv.URL + "/obj/" + s.id
			if ff.noOriginalURL {
				orig = nil
			}
			list = append(list, map[string]any{"snapshot_id": s.id, "version_no": s.no, "snapshot_type": s.typ,
				"base_snapshot_id": s.base, "parent_snapshot_id": s.parent, "edit_ops": s.ops, "file_size": len(s.data),
				"mime_type": "image/jpeg", "content_sha256": hex.EncodeToString(sum[:]), "cover_url": nil,
				"original_url": orig})
		}
		reply(w, http.StatusOK, map[string]any{"file_id": parts[2], "project_id": projectID, "snapshots": list})
	case r.Method == http.MethodPost && parts[3] == "edit":
		mr, err := r.MultipartReader()
		if err != nil {
			apiErr(w, http.StatusBadRequest, "invalid_input")
			return
		}
		form := formFields{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				apiErr(w, http.StatusBadRequest, "invalid_input")
				return
			}
			b, _ := io.ReadAll(p)
			form[p.FormName()] = string(b)
			if p.FormName() == "file" {
				form["file_name"] = p.FileName()
			}
		}
		ff.edits = append(ff.edits, form)
		if ff.editFail > 0 {
			ff.editFail--
			apiErr(w, http.StatusInternalServerError, "internal")
			return
		}
		cur := ff.cur()
		if ff.editConflict || form["expected_version_no"] != strconv.FormatInt(cur.no, 10) {
			apiErr(w, http.StatusConflict, "conflict")
			return
		}
		base, parent := baseOf(cur), cur.id
		s := &fakeSnap{id: f.newID(), typ: "edit", no: cur.no + 1, base: &base, parent: &parent,
			ops: json.RawMessage(form["edit_ops"]), data: []byte(form["file"])}
		ff.snaps = append(ff.snaps, s)
		switch {
		case ff.dropEditResponse > 0:
			ff.dropEditResponse--
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				conn.Close()
			}
			return
		case ff.commitThenConflict:
			apiErr(w, http.StatusConflict, "conflict")
			return
		}
		reply(w, http.StatusCreated, map[string]any{"file_id": parts[2], "snapshot_id": s.id, "version_no": s.no})
	case r.Method == http.MethodPost && parts[3] == "restore":
		var body struct {
			SnapshotID        string `json:"snapshot_id"`
			ExpectedVersionNo int64  `json:"expected_version_no"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if ff.restoreFail > 0 {
			ff.restoreFail--
			apiErr(w, http.StatusInternalServerError, "internal")
			return
		}
		src := ff.byID(body.SnapshotID)
		if src == nil {
			apiErr(w, http.StatusNotFound, "not_found")
			return
		}
		if ff.restoreConflict || body.ExpectedVersionNo != ff.cur().no {
			apiErr(w, http.StatusConflict, "conflict")
			return
		}
		f.restores++
		base, parent := baseOf(src), src.id
		s := &fakeSnap{id: f.newID(), typ: "restore", no: ff.cur().no + 1, base: &base, parent: &parent,
			ops: json.RawMessage(`{"source_snapshot_id":"` + src.id + `"}`), data: src.data}
		ff.snaps = append(ff.snaps, s)
		reply(w, http.StatusCreated, map[string]any{"file_id": parts[2], "snapshot_id": s.id, "version_no": s.no})
	default:
		apiErr(w, http.StatusNotFound, "not_found")
	}
}

// serveFolder 是假的预检（files:check）和上传（files），按 folderRules 回。调用方持有 f.mu。
func (f *fakeServer) serveFolder(w http.ResponseWriter, r *http.Request, action string) {
	rule := func(name string) *folderRule {
		if ru := f.folderRules[name]; ru != nil {
			return ru
		}
		return &folderRule{}
	}
	switch action {
	case "files:check":
		var body struct {
			FileName string `json:"file_name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		res := map[string]any{"duplicate": nil, "already_uploaded": false, "final_name": body.FileName}
		switch rule(body.FileName).check {
		case "dup":
			res["duplicate"] = map[string]string{"file_name": "别处的.jpg"}
		case "already":
			res["already_uploaded"] = true
		}
		reply(w, http.StatusOK, res)
	case "files":
		mr, err := r.MultipartReader()
		if err != nil {
			apiErr(w, http.StatusBadRequest, "invalid_input")
			return
		}
		form := formFields{}
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			form[p.FormName()] = string(b)
		}
		name := form["file_name"]
		ru := rule(name)
		ru.uploads++
		switch {
		case ru.drop > 0:
			ru.drop--
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				conn.Close()
			}
		case ru.fail500 > 0:
			ru.fail500--
			apiErr(w, http.StatusInternalServerError, "internal")
		case ru.uploadDup:
			apiErr(w, http.StatusConflict, "duplicate_content")
		case form["file"] == "" || form["content_sha256"] == "":
			apiErr(w, http.StatusBadRequest, "invalid_input")
		default:
			f.uploaded = append(f.uploaded, name)
			reply(w, http.StatusCreated, map[string]any{"file_id": f.newID(), "file_name": name})
		}
	default:
		apiErr(w, http.StatusNotFound, "not_found")
	}
}

// newExecutor 建执行器（记录在 dir），事件收进 events。
func newExecutor(t *testing.T, f *fakeServer, dir string, events *[]Event, mu *sync.Mutex) *Executor {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), f.srv.URL), log)
	mem := membudget.New(editenv.MemoryLimit())
	images := imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: f.server,
		Memory: mem})
	t.Cleanup(images.Close)
	e, err := New(Config{Dir: dir, Log: log, API: upload.NewClient(sess, mem), Images: images, Server: f.server,
		Engine: editenv.NewEnv(mem, nil, log),
		Emit: func(ev Event) {
			if events != nil {
				mu.Lock()
				*events = append(*events, ev)
				mu.Unlock()
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// wait 等到这一批停下来（不是 running、undoing，也没有处理中的页）。
func wait(t *testing.T, e *Executor) *Status {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		st, err := e.Status(projectID, true)
		if err != nil {
			t.Fatal(err)
		}
		e.mu.Lock()
		idle := e.run == nil
		e.mu.Unlock()
		if st != nil && idle && st.State != StateRunning && st.State != StateUndoing {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等批量处理超时")
	return nil
}

func pageOf(st *Status, fid string) Page {
	for _, p := range st.Pages {
		if p.FileID == fid {
			return p
		}
	}
	panic("没有这一页：" + fid)
}

func code(err error) string {
	var pe *proxy.Error
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// 一批：做完的、跳过的各种原因（参数没变、处理期间出了新版本、已删除、原图解不了）、失败（server 出错）后重做，edit 带
// batch_id 和开始时的版本号；撤销：做完的页恢复到处理前的版本，之后又被人改过的不动，撤销失败的再撤销一次。
func TestBatchRunAndUndo(t *testing.T) {
	f := newFakeServer(t)
	a, b, same, gone, bad, changed, flaky := fileID(1), fileID(2), fileID(3), fileID(4), fileID(5), fileID(6), fileID(7)
	f.add(a, page(3, 1))
	f.add(b, page(-2, 2))
	f.add(same, page(0, 3))
	f.add(gone, page(4, 4))
	f.add(bad, []byte("这不是图片"))
	f.add(changed, page(5, 6))
	f.add(flaky, page(-4, 7))
	f.files[gone].gone = true
	f.files[changed].editConflict = true
	f.files[flaky].editFail, f.files[flaky].restoreFail = 1, 1

	var events []Event
	var mu sync.Mutex
	dir := t.TempDir()
	e := newExecutor(t, f, dir, &events, &mu)
	defer e.Shutdown()
	ids := []string{a, b, same, gone, bad, changed, flaky}
	st, err := e.Start(projectID, "2025 文书 / 盒 001", ids, json.RawMessage(`{"deskew":true}`))
	if err != nil || st.State != StateRunning || st.Counts.Total != 7 {
		t.Fatalf("开始：%+v %v", st, err)
	}
	if _, err := e.Start(projectID, "又一批", ids, json.RawMessage(`{"deskew":true}`)); code(err) != CodeBusy {
		t.Fatalf("同时开第二批应 busy：%v", err)
	}
	if _, err := e.Undo(st.BatchID); code(err) != CodeInvalidState {
		t.Fatalf("处理中撤销应 invalid_state：%v", err)
	}
	st = wait(t, e)
	if st.State != StateFinished || st.Counts.Done != 2 || st.Counts.Skipped != 4 || st.Counts.Failed != 1 ||
		st.FinishedAt == nil {
		t.Fatalf("做完：%+v", st.Counts)
	}
	if p := pageOf(st, flaky); p.State != PageFailed || p.Error == nil || p.Error.Code != "internal" {
		t.Fatalf("server 出错应失败：%+v", p)
	}
	// 做完的：不带 retryFailed 继续是 invalid_state；带上时重做失败的页。
	if _, err := e.Resume(st.BatchID, false); code(err) != CodeInvalidState {
		t.Fatalf("做完后不带 retryFailed 继续应 invalid_state：%v", err)
	}
	if st, err = e.Resume(st.BatchID, true); err != nil || st.State != StateRunning {
		t.Fatalf("重做失败的页：%+v %v", st, err)
	}
	st = wait(t, e)
	if st.State != StateFinished || st.Counts.Done != 3 || st.Counts.Failed != 0 || pageOf(st, flaky).Error != nil {
		t.Fatalf("重做后：%s %+v", st.State, st.Counts)
	}
	if _, err := e.Resume(st.BatchID, true); code(err) != CodeInvalidState {
		t.Fatalf("没有失败的页时继续应 invalid_state：%v", err)
	}
	for fid, reason := range map[string]string{same: ReasonUnchanged, gone: ReasonDeleted, bad: ReasonUnsupported,
		changed: ReasonChanged} {
		if p := pageOf(st, fid); p.State != PageSkipped || p.Reason == nil || *p.Reason != reason {
			t.Errorf("%s 应跳过（%s）：%+v", fid, reason, p)
		}
	}
	pa := pageOf(st, a)
	if pa.State != PageDone || pa.Before.VersionNo != 1 || pa.After.VersionNo != 2 || pa.Settings.Deskew == nil ||
		math.Abs(pa.Settings.Deskew.Angle-3) > 0.2 || !pa.Settings.Deskew.Auto {
		t.Fatalf("a 应做完、纠斜约 3°：%+v %+v", pa, pa.Settings)
	}
	edit := f.files[a].edits[0]
	var ops struct {
		BatchID  string          `json:"batch_id"`
		Settings json.RawMessage `json:"settings"`
	}
	if json.Unmarshal([]byte(edit["edit_ops"]), &ops) != nil || ops.BatchID != st.BatchID ||
		edit["expected_version_no"] != "1" || edit["content_sha256"] == "" {
		t.Fatalf("edit 的字段：%v", edit)
	}
	if len(f.files[same].edits) != 0 || len(f.files[changed].edits) != 1 {
		t.Fatal("参数没变的页不该上传；出了新版本的页传一次、409")
	}
	// 记录在数据目录里。
	if _, err := os.Stat(filepath.Join(dir, st.BatchID+".json")); err != nil {
		t.Fatal(err)
	}

	// b 之后又被人改过：撤销时不动。
	f.mu.Lock()
	fb := f.files[b]
	fb.snaps = append(fb.snaps, &fakeSnap{id: f.newID(), typ: "edit", no: 3, data: fb.cur().data})
	f.mu.Unlock()
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StateUndone || st.Counts.UndoDone != 1 || st.Counts.UndoSkipped != 1 || st.Counts.UndoFailed != 1 ||
		st.UndoneAt == nil {
		t.Fatalf("撤销：%s %+v", st.State, st.Counts)
	}
	// 有撤销失败的页：再撤销一次只重做这些。
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StateUndone || st.Counts.UndoDone != 2 || st.Counts.UndoFailed != 0 || f.restores != 2 {
		t.Fatalf("再撤销：%s %+v，restore %d 次", st.State, st.Counts, f.restores)
	}
	ra := f.files[a].cur()
	if ra.typ != "restore" || ra.no != 3 || *ra.parent != f.files[a].snaps[0].id {
		t.Fatalf("a 应恢复到 v1：%+v", ra)
	}
	if _, err := e.Resume(st.BatchID, true); code(err) != CodeInvalidState {
		t.Fatalf("撤销后继续应 invalid_state：%v", err)
	}
	if _, err := e.Undo(st.BatchID); code(err) != CodeInvalidState {
		t.Fatalf("撤销完再撤销应 invalid_state：%v", err)
	}
	if _, err := e.Pause("0190a5b2-0000-7000-8000-ffffffffffff"); code(err) != CodeNotFound {
		t.Fatalf("不认识的 batchId 应 not_found：%v", err)
	}

	// 事件：每页都有，最后一个是撤销完的批次。
	mu.Lock()
	defer mu.Unlock()
	pages := map[string]bool{}
	for _, ev := range events {
		if ev.Page != nil {
			pages[ev.Page.FileID] = true
		}
	}
	if len(pages) != 7 || events[len(events)-1].Batch.State != StateUndone || events[len(events)-1].Page != nil {
		t.Fatalf("事件：%d 页，最后一个 %+v", len(pages), events[len(events)-1])
	}
}

// 401 → 暂停（auth_required），页回到 pending；继续后做完。用户暂停：正在处理的做完，不再开始新的。
func TestBatchPauseAndResume(t *testing.T) {
	f := newFakeServer(t)
	var ids []string
	for i := 1; i <= 4; i++ {
		ids = append(ids, fileID(i))
		f.add(fileID(i), page(float64(i), int64(i)))
	}
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()

	f.unauthorized = true
	st, err := e.Start(projectID, "暂停", ids, json.RawMessage(`{"deskew":true,"rotate":180}`))
	if err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StatePaused || st.PausedReason == nil || *st.PausedReason != PauseAuthRequired ||
		st.Counts.Pending != 4 {
		t.Fatalf("401 应暂停、页回到 pending：%s %v %+v", st.State, st.PausedReason, st.Counts)
	}
	f.mu.Lock()
	f.unauthorized = false
	f.mu.Unlock()
	if _, err := e.Resume(st.BatchID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pause(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StatePaused || *st.PausedReason != PauseUser || st.Counts.Done+st.Counts.Pending != 4 ||
		st.Counts.Pending < 2 {
		t.Fatalf("用户暂停：%s %+v", st.State, st.Counts)
	}
	if _, err := e.Resume(st.BatchID, false); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StateFinished || st.Counts.Done != 4 {
		t.Fatalf("继续后应做完：%s %+v", st.State, st.Counts)
	}
	p := pageOf(st, fileID(2))
	if p.Settings.Rotate != 180 || p.Settings.Deskew == nil {
		t.Fatalf("转 180° 后再测纠斜：%+v", p.Settings)
	}
}

// 重启：记录里 running 的一批变成 paused（closed）、处理中的页回到 pending；继续时，当前版本已经是这一批生成的页
// （上次退出前传上去了、记录没来得及写）直接算做完，不再上传。
func TestBatchRestart(t *testing.T) {
	f := newFakeServer(t)
	done, todo := fileID(1), fileID(2)
	f.add(done, page(3, 1))
	f.add(todo, page(-3, 2))
	batchID := "0190a5b2-0000-7000-8000-00000000b001"
	// done 这一页在 server 上已经有这一批的 edit（v2）。
	f.mu.Lock()
	fd := f.files[done]
	base := fd.snaps[0].id
	fd.snaps = append(fd.snaps, &fakeSnap{id: f.newID(), typ: "edit", no: 2, base: &base, parent: &base,
		ops: json.RawMessage(`{"engine":"doclite-client/1","settings":{"rotate":0,"deskew":{"angle":3,"auto":true}},"batch_id":"` +
			batchID + `"}`), data: fd.snaps[0].data})
	f.mu.Unlock()
	dir := t.TempDir()
	rec := Batch{BatchID: batchID, ProjectID: projectID, ServerURL: f.srv.URL, Label: "重启", State: StateRunning,
		CreatedAt: time.Now().UnixMilli(), Pages: []*Page{{FileID: done, State: PageProcessing}, {FileID: todo, State: PagePending}}}
	rec.Ops.Deskew = true
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(dir, batchID+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	e := newExecutor(t, f, dir, nil, nil)
	st, err := e.Status(projectID, true)
	if err != nil || st.State != StatePaused || *st.PausedReason != PauseClosed || st.Counts.Pending != 2 {
		t.Fatalf("重启后：%+v %v", st, err)
	}
	if _, err := e.Resume(batchID, false); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	pd := pageOf(st, done)
	if st.State != StateFinished || st.Counts.Done != 2 || len(f.files[done].edits) != 0 || pd.After.VersionNo != 2 ||
		pd.Before.VersionNo != 1 {
		t.Fatalf("继续后：%+v，done 页 %+v，上传了 %d 次", st.Counts, pd, len(f.files[done].edits))
	}
	// 退出后记录写好；再打开还是做完的状态。
	e.Shutdown()
	e2 := newExecutor(t, f, dir, nil, nil)
	defer e2.Shutdown()
	if st2, _ := e2.Status(projectID, false); st2 == nil || st2.State != StateFinished || st2.Counts.Done != 2 {
		t.Fatalf("再打开：%+v", st2)
	}
}

// 批量开清理三项：每页的 settings 写上这三项（原来的旋转保留），开了二值化的结果是 1 位 TIFF G4（M14），已经是这几项的页跳过
// （unchanged）。
func TestBatchCleanup(t *testing.T) {
	f := newFakeServer(t)
	plainPage, edited, same := fileID(1), fileID(2), fileID(3)
	f.add(plainPage, page(0, 1))
	f.add(edited, page(0, 2))
	f.add(same, page(0, 3))
	f.mu.Lock()
	for fid, settings := range map[string]string{
		edited: `{"rotate":90,"whiten":"small"}`,
		same:   `{"rotate":0,"despeckle":"medium","whiten":"medium","binarize":{"threshold":0}}`,
	} {
		ff := f.files[fid]
		base := ff.snaps[0].id
		ff.snaps = append(ff.snaps, &fakeSnap{id: f.newID(), typ: "edit", no: 2, base: &base, parent: &base,
			ops: json.RawMessage(`{"engine":"doclite-client/1","settings":` + settings + `}`), data: ff.snaps[0].data})
	}
	f.mu.Unlock()
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()
	ops := `{"despeckle":"medium","whiten":"medium","binarize":{"threshold":0}}`
	st, err := e.Start(projectID, "清理", []string{plainPage, edited, same}, json.RawMessage(ops))
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(st.Ops); string(raw) != ops {
		t.Fatalf("ops：%s", raw)
	}
	st = wait(t, e)
	if st.Counts.Done != 2 || st.Counts.Skipped != 1 || *pageOf(st, same).Reason != ReasonUnchanged {
		t.Fatalf("做完：%+v", st.Counts)
	}
	for fid, rotate := range map[string]int{plainPage: 0, edited: 90} {
		p := pageOf(st, fid).Settings
		if p.Rotate != rotate || *p.Despeckle != "medium" || *p.Whiten != "medium" || p.Binarize == nil || p.Binarize.Threshold != 0 {
			t.Errorf("%s 的 settings：%+v", fid, p)
		}
		edit := f.files[fid].edits[0]
		data := []byte(edit["file"])
		hdr, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
		if err != nil || hdr.Format != imagehdr.TIFF || hdr.ColorMode != imagehdr.ColorBW || edit["file_name"] != "v.tif" {
			t.Errorf("%s：开了二值化应存 1 位 TIFF G4（v.tif）：%+v %v %q", fid, hdr, err, edit["file_name"])
		}
		if !strings.Contains(edit["edit_ops"], `"binarize":{"threshold":0}`) {
			t.Errorf("%s 的 edit_ops：%s", fid, edit["edit_ops"])
		}
	}
}

// 1 位黑白的原图：锐化、背景白化、书脊阴影对它没有效果，批量不写，参数没变化就跳过（不出像素不变的新版本，驳回的页不会
// 因此回到待审）；去噪点照写。书脊阴影找不到的页也不写（M21-3）。
func TestBatchBilevelSource(t *testing.T) {
	bw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "samples", "bmp-1bit.bmp"))
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeServer(t)
	bwPage, grayPage := fileID(1), fileID(2)
	f.add(bwPage, bw)
	f.add(grayPage, page(0, 1))
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()
	if _, err := e.Start(projectID, "黑白", []string{bwPage, grayPage},
		json.RawMessage(`{"spine":true,"whiten":"medium","sharpen":"large"}`)); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
	if st.Counts.Done != 1 || st.Counts.Skipped != 1 || *pageOf(st, bwPage).Reason != ReasonUnchanged ||
		len(f.files[bwPage].edits) != 0 {
		t.Fatalf("1 位黑白的原图应跳过：%+v", st.Counts)
	}
	// 灰度原图照写背景白化、锐化；这一页上没有书脊阴影，书脊阴影不写（M21-3：找不到不写）。
	if p := pageOf(st, grayPage).Settings; p.Spine || *p.Whiten != "medium" || *p.Sharpen != "large" {
		t.Fatalf("灰度原图的 settings：%+v", p)
	}
	if _, err := e.Start(projectID, "黑白", []string{bwPage}, json.RawMessage(`{"despeckle":"small","sharpen":"small"}`)); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	p := pageOf(st, bwPage)
	if st.Counts.Done != 1 || *p.Settings.Despeckle != "small" || p.Settings.Sharpen != nil ||
		strings.Contains(f.files[bwPage].edits[0]["edit_ops"], "sharpen") {
		t.Fatalf("去噪点照写、锐化不写：%+v %+v", st.Counts, p.Settings)
	}
}
