package editbatch

// 批量执行器测试共用的假 server（snapshots、edit、restore、原图的下载地址、存成新文件的预检和上传）和小工具。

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
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageops"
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
	// folderRules、uploaded：存成新文件（ops_test.go）时按文件名定预检、上传怎么回；uploaded 是收下的文件名，received 是收下的
	// 表单（按文件名；file 是内容）。
	folderRules map[string]*folderRule
	uploaded    []string
	received    map[string]formFields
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

// addEdit 在 fid 上加一版 edit（基于 v1、内容同 v1，edit_ops 是 ops），返回它。
func (f *fakeServer) addEdit(fid, ops string) *fakeSnap {
	f.mu.Lock()
	defer f.mu.Unlock()
	ff := f.files[fid]
	base := ff.snaps[0].id
	s := &fakeSnap{id: f.newID(), typ: "edit", no: ff.cur().no + 1, base: &base, parent: &base, ops: json.RawMessage(ops),
		data: ff.snaps[0].data}
	ff.snaps = append(ff.snaps, s)
	return s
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
		form, ok := readForm(r)
		if !ok {
			apiErr(w, http.StatusBadRequest, "invalid_input")
			return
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
			dropConn(w)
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
		form, ok := readForm(r)
		if !ok {
			apiErr(w, http.StatusBadRequest, "invalid_input")
			return
		}
		name := form["file_name"]
		ru := rule(name)
		ru.uploads++
		switch {
		case ru.drop > 0:
			ru.drop--
			dropConn(w)
		case ru.fail500 > 0:
			ru.fail500--
			apiErr(w, http.StatusInternalServerError, "internal")
		case ru.uploadDup:
			apiErr(w, http.StatusConflict, "duplicate_content")
		case form["file"] == "" || form["content_sha256"] == "":
			apiErr(w, http.StatusBadRequest, "invalid_input")
		default:
			f.uploaded = append(f.uploaded, name)
			if f.received == nil {
				f.received = map[string]formFields{}
			}
			f.received[name] = form
			reply(w, http.StatusCreated, map[string]any{"file_id": f.newID(), "file_name": name})
		}
	default:
		apiErr(w, http.StatusNotFound, "not_found")
	}
}

// readForm 读 multipart 的请求体：每个字段的值，file 字段的文件名记成 file_name。
func readForm(r *http.Request) (formFields, bool) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, false
	}
	form := formFields{}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return form, true
		}
		if err != nil {
			return nil, false
		}
		b, _ := io.ReadAll(p)
		form[p.FormName()] = string(b)
		if p.FormName() == "file" {
			form["file_name"] = p.FileName()
		}
	}
}

// dropConn 不回答、直接断开连接（模拟响应丢了）。
func dropConn(w http.ResponseWriter) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		conn.Close()
	}
}

// newExecutor 建执行器（记录在 dir），事件交给 emit（可为 nil）；opts 在建之前改配置。
func newExecutor(t *testing.T, f *fakeServer, dir string, emit func(Event), opts ...func(*Config)) *Executor {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), f.srv.URL), log)
	mem := membudget.New(editenv.MemoryLimit())
	images := imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: f.server,
		Memory: mem})
	t.Cleanup(images.Close)
	api := serverapi.New(sess)
	api.SetRetryWait(0, 0) // 存成新文件时上传的重试不真等
	cfg := Config{Dir: dir, Log: log, API: api, Images: images, Server: f.server, Env: editenv.NewEnv(mem, nil, log),
		Memory: mem, Emit: emit}
	for _, o := range opts {
		o(&cfg)
	}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// eventRecorder 收执行器发的事件（newExecutor 的 emit 用它的 emit）。
type eventRecorder chan Event

func newEventRecorder() eventRecorder { return make(eventRecorder, 4096) }

func (r eventRecorder) emit(ev Event) { r <- ev }

// until 按顺序读事件，直到 last 成立（事件由执行器的协程在批次结束之后发，不能只看结束时已经收到的）；返回读到的全部，
// 最后一个是让 last 成立的那个。一分钟没等到时测试失败。
func (r eventRecorder) until(t *testing.T, last func(Event) bool) []Event {
	t.Helper()
	var got []Event
	for {
		select {
		case ev := <-r:
			got = append(got, ev)
			if last(ev) {
				return got
			}
		case <-time.After(time.Minute):
			t.Fatalf("等事件超时（收到 %d 个）", len(got))
		}
	}
}

// wait 等正在跑的那一批停下来（处理完、暂停了或撤销完：执行器这一轮的 run 结束），返回最近开始的那一批（带页）。
func wait(t *testing.T, e *Executor) *Status {
	t.Helper()
	e.mu.Lock()
	r := e.run
	e.mu.Unlock()
	if r != nil {
		select {
		case <-r.done:
		case <-time.After(time.Minute):
			t.Fatal("等批量处理超时")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.batches) == 0 {
		t.Fatal("没有批次")
	}
	st := e.batches[len(e.batches)-1].status(true)
	return &st
}

// opList 解析一个操作列表（imaging/imageops 的写法）。
func opList(t *testing.T, s string) []imageops.Op {
	t.Helper()
	ops, err := imageops.Parse(json.RawMessage(s))
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

// inplace 是去向是原位置、来源是项目里这几页的一批。
func inplace(t *testing.T, label, ops string, fileIDs ...string) StartRequest {
	t.Helper()
	in := StartRequest{ProjectID: bridge.ParseID(projectID), Label: label, Ops: opList(t, ops), Dest: DestInput{Type: DestInplace}}
	for _, id := range fileIDs {
		in.Sources = append(in.Sources, Source{FileID: bridge.ParseID(id)})
	}
	return in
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
	var pe *bridge.Error
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}
