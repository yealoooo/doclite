package editbatch

// 批量执行器测试共用的假 server（snapshots、edit、edit-ops、restore、原图的下载地址、存成新文件的预检和上传）和小工具。edit-ops（M30-2：
// 存到原位置的页由服务端生成）用真的引擎（imaging/imageops，没有模型和版面检测器）从原图生成，同 server 的 imageflow.EditByOps。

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
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"context"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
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
	// env 是 edit-ops、处理接口生成用的引擎（没有模型、版面检测器）。
	env *imageedit.Env
	// processed 是收到几次处理接口（本机图片）；processFail 不为 0 时处理接口回这个状态。
	processed   int
	processFail int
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
	f := &fakeServer{t: t, files: map[string]*fakeFile{}, env: imageedit.NewEnv(imageedit.EnvConfig{Memory: membudget.New(1 << 30)})}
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
	if r.URL.Path == "/api/imaging/process" && r.Method == http.MethodPost {
		f.process(w, r)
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
	case r.Method == http.MethodPost && parts[3] == "edit-ops":
		f.editOps(w, r, parts[2], ff)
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
	case "files:from-ops":
		f.fromOps(w, r, rule)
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
	cfg := Config{Dir: dir, Log: log, API: api, Images: images, Server: f.server,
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

// editOps 是假的 POST /api/files/{fid}/edit-ops（同 server：读当前版本的参数和原图，按 ops 生成，参数没变 200 不存，否则存成新版本
// 201）；editFail、editConflict、dropEditResponse、commitThenConflict 同 edit。收下（要存）的请求按 edit 的写法记进 edits（edit_ops 是生成的）。
// 调用方持有 f.mu。
func (f *fakeServer) editOps(w http.ResponseWriter, r *http.Request, fid string, ff *fakeFile) {
	var body struct {
		ExpectedVersionNo int64           `json:"expected_version_no"`
		Ops               json.RawMessage `json:"ops"`
		BatchID           string          `json:"batch_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	ops, err := imageops.Parse(body.Ops)
	if err != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if ff.editFail > 0 {
		ff.editFail--
		ff.edits = append(ff.edits, formFields{"expected_version_no": strconv.FormatInt(body.ExpectedVersionNo, 10)})
		apiErr(w, http.StatusInternalServerError, "internal")
		return
	}
	cur := ff.cur()
	if ff.editConflict || body.ExpectedVersionNo != cur.no {
		ff.edits = append(ff.edits, formFields{"expected_version_no": strconv.FormatInt(body.ExpectedVersionNo, 10)}) // 算一次（被拒的）请求
		apiErr(w, http.StatusConflict, "conflict")
		return
	}
	p, before, ok := f.generate(w, ff, ops)
	if !ok {
		return
	}
	editOps, _ := imageedit.EditOps(p.Settings, imageops.Steps(ops, p.Results), body.BatchID)
	if imageedit.Same(before, p.Settings) {
		reply(w, http.StatusOK, map[string]any{"changed": false, "edit_ops": json.RawMessage(editOps), "results": p.Results})
		return
	}
	sum := sha256.Sum256(p.Data)
	ff.edits = append(ff.edits, formFields{"expected_version_no": strconv.FormatInt(body.ExpectedVersionNo, 10),
		"edit_ops": string(editOps), "file": string(p.Data), "file_name": "v." + p.Output.Format.Ext(),
		"content_sha256": hex.EncodeToString(sum[:])})
	base, parent := baseOf(cur), cur.id
	s := &fakeSnap{id: f.newID(), typ: "edit", no: cur.no + 1, base: &base, parent: &parent, ops: editOps, data: p.Data}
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
	reply(w, http.StatusCreated, map[string]any{"changed": true, "edit_ops": json.RawMessage(editOps), "results": p.Results,
		"version": map[string]any{"file_id": fid, "snapshot_id": s.id, "version_no": s.no}})
}

// toFolder 是项目里的页存成新文件（去向 folder：M30-2 起合成、检测、生成还在客户端的去向）的开始请求。
func toFolder(t *testing.T, label, ops string, fileIDs ...string) StartRequest {
	t.Helper()
	sources := make([]Source, len(fileIDs))
	for i, fid := range fileIDs {
		sources[i] = Source{FileID: bridge.ParseID(fid), Name: fmt.Sprintf("p%d.jpg", i+1)}
	}
	return StartRequest{ProjectID: bridge.ParseID(projectID), Label: label, Sources: sources, Ops: opList(t, ops),
		Dest: DestInput{Type: DestFolder, FolderID: bridge.ParseID(fileID(900))}}
}

// generate 按 ops 从 ff 当前版本的原图生成（同 server：起点是当前版本的参数）；出错时已经回了错误，ok 为 false。调用方持有 f.mu。
func (f *fakeServer) generate(w http.ResponseWriter, ff *fakeFile, ops []imageops.Op) (p *imageops.Processed, before imageedit.Settings, ok bool) {
	cur := ff.cur()
	var curOps struct {
		Settings json.RawMessage `json:"settings"`
	}
	_ = json.Unmarshal(cur.ops, &curOps)
	var err error
	if len(curOps.Settings) > 0 && string(curOps.Settings) != "null" {
		if before, err = imageedit.ParseSettings(curOps.Settings); err != nil {
			apiErr(w, http.StatusConflict, "invalid_state")
			return nil, before, false
		}
	}
	path := filepath.Join(f.t.TempDir(), "orig")
	if err := os.WriteFile(path, ff.byID(baseOf(cur)).data, 0o644); err != nil {
		apiErr(w, http.StatusInternalServerError, "internal")
		return nil, before, false
	}
	p, ok = f.run(w, path, before, ops)
	return p, before, ok
}

// run 按 ops 从 path 的原图生成（起点 before）；出错时已经回了错误（同 server：413、415、500），ok 为 false。
func (f *fakeServer) run(w http.ResponseWriter, path string, before imageedit.Settings, ops []imageops.Op) (*imageops.Processed, bool) {
	job, err := imageops.NewJob(f.env, path, before, ops)
	var p *imageops.Processed
	if err == nil {
		p, err = job.Run(context.Background())
	}
	var ie *imageedit.Error
	switch {
	case errors.As(err, &ie) && ie.Code == imageedit.CodeTooLarge:
		apiErr(w, http.StatusRequestEntityTooLarge, "payload_too_large")
	case errors.As(err, &ie) && (ie.Code == "unsupported_format" || ie.Code == "unsupported" || ie.Code == "corrupt"):
		apiErr(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
	case err != nil:
		apiErr(w, http.StatusInternalServerError, "internal")
	default:
		return p, true
	}
	return nil, false
}

// process 是假的 POST /api/imaging/process（同 server：ops、image；回 multipart/mixed，JSON 和生成的图）。调用方持有 f.mu。
func (f *fakeServer) process(w http.ResponseWriter, r *http.Request) {
	f.processed++
	if f.processFail != 0 {
		apiErr(w, f.processFail, "busy")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	ops, err := imageops.Parse(json.RawMessage(r.FormValue("ops")))
	file, _, ferr := r.FormFile("image")
	if err != nil || ferr != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	data, _ := io.ReadAll(file)
	path := filepath.Join(f.t.TempDir(), "local")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		apiErr(w, http.StatusInternalServerError, "internal")
		return
	}
	p, ok := f.run(w, path, imageedit.Settings{}, ops)
	if !ok {
		return
	}
	editOps, _ := imageedit.EditOps(p.Settings, nil, "")
	head, _ := json.Marshal(map[string]any{"edit_ops": json.RawMessage(editOps), "results": p.Results})
	mw := multipart.NewWriter(w)
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	pw, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json"}})
	_, _ = pw.Write(head)
	pw, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {p.Output.Format.MIME()}})
	_, _ = pw.Write(p.Data)
	_ = mw.Close()
}

// fromOps 是假的 POST /api/folders/{id}/files:from-ops（M30-3，同 server：生成，没有有效操作时原样用当前版本的文件；名字换成输出格式的
// 扩展名），之后按 folderRules 回（同上传：dup、uploadDup → 409 duplicate_content，already → 200，drop、fail500）。调用方持有 f.mu。
func (f *fakeServer) fromOps(w http.ResponseWriter, r *http.Request, rule func(string) *folderRule) {
	var body struct {
		SourceFileID string          `json:"source_file_id"`
		FileName     string          `json:"file_name"`
		Ops          json.RawMessage `json:"ops"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	ops, err := imageops.Parse(body.Ops)
	if err != nil {
		apiErr(w, http.StatusBadRequest, "invalid_input")
		return
	}
	ff := f.files[body.SourceFileID]
	if ff == nil || ff.gone {
		apiErr(w, http.StatusNotFound, "not_found")
		return
	}
	p, before, ok := f.generate(w, ff, ops)
	if !ok {
		return
	}
	data, copied := p.Data, imageedit.Same(before, p.Settings)
	if copied {
		data = ff.cur().data
	}
	info, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
	if err != nil {
		apiErr(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
		return
	}
	name := outputName(body.FileName, info.Format.Ext())
	editOps, _ := imageedit.EditOps(p.Settings, imageops.Steps(ops, p.Results), "")
	ru := rule(name)
	ru.uploads++
	res := map[string]any{"edit_ops": json.RawMessage(editOps), "results": p.Results, "copied": copied}
	switch {
	case ru.drop > 0:
		ru.drop--
		dropConn(w)
	case ru.fail500 > 0:
		ru.fail500--
		apiErr(w, http.StatusInternalServerError, "internal")
	case ru.check == "dup" || ru.uploadDup:
		apiErr(w, http.StatusConflict, "duplicate_content")
	case ru.check == "already":
		res["created"], res["file"] = false, map[string]any{"file_id": f.newID(), "file_name": name}
		reply(w, http.StatusOK, res)
	default:
		sum := sha256.Sum256(data)
		f.uploaded = append(f.uploaded, name)
		if f.received == nil {
			f.received = map[string]formFields{}
		}
		f.received[name] = formFields{"file_name": name, "file": string(data), "content_sha256": hex.EncodeToString(sum[:])}
		res["created"], res["file"] = true, map[string]any{"file_id": f.newID(), "file_name": name}
		reply(w, http.StatusCreated, res)
	}
}
