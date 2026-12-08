package editbatch

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"doclite/client/internal/bridge"
	"doclite/imaging/imagehdr"
)

// 一批：做完的、跳过的各种原因（参数没变、处理期间出了新版本、已删除、原图解不了）、失败（server 出错）后重做，edit 带
// batch_id 和开始时的版本号；撤销：做完的页恢复到处理前的版本，之后又被人改过的不动，撤销失败的再撤销一次。
func TestBatchRunAndUndo(t *testing.T) {
	t.Parallel()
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
	st, err := e.StartOps(inplace(t, "2025 文书 / 盒 001", `[{"type":"deskew"}]`, ids...))
	if err != nil || st.State != StateRunning || st.Counts.Total != 7 {
		t.Fatalf("开始：%+v %v", st, err)
	}
	if _, err := e.StartOps(inplace(t, "又一批", `[{"type":"deskew"}]`, ids...)); code(err) != CodeBusy {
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
	t.Parallel()
	f := newFakeServer(t)
	var ids []string
	for i := 1; i <= 4; i++ {
		ids = append(ids, fileID(i))
		f.add(fileID(i), page(float64(i), int64(i)))
	}
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()

	f.unauthorized = true
	st, err := e.StartOps(inplace(t, "暂停", `[{"type":"rotate","by":90},{"type":"rotate","by":90},{"type":"deskew"}]`, ids...))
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
	t.Parallel()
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
		Dest: Dest{Type: DestInplace}, OpList: opList(t, `[{"type":"deskew"}]`), CreatedAt: time.Now().UnixMilli(),
		Pages: []*Page{{FileID: done, State: PageProcessing}, {FileID: todo, State: PagePending}}}
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(dir, batchID+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	e := newExecutor(t, f, dir, nil, nil)
	st, err := e.Status(bridge.ParseID(projectID), true)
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
	if st2, _ := e2.Status(bridge.ParseID(projectID), false); st2 == nil || st2.State != StateFinished || st2.Counts.Done != 2 {
		t.Fatalf("再打开：%+v", st2)
	}
}

// 批量开清理三项：每页的 settings 写上这三项（原来的旋转保留），开了二值化的结果是 1 位 TIFF G4，已经是这几项的页跳过
// （unchanged）。
func TestBatchCleanup(t *testing.T) {
	t.Parallel()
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
	ops := `[{"type":"despeckle","level":"medium"},{"type":"whiten","level":"medium"},{"type":"binarize","threshold":0}]`
	if _, err := e.StartOps(inplace(t, "清理", ops, plainPage, edited, same)); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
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
// 因此回到待审）；去噪点照写。书脊阴影找不到的页也不写。
func TestBatchBilevelSource(t *testing.T) {
	t.Parallel()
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
	if _, err := e.StartOps(inplace(t, "黑白",
		`[{"type":"spine"},{"type":"whiten","level":"medium"},{"type":"sharpen","level":"large"}]`, bwPage, grayPage)); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
	if st.Counts.Done != 1 || st.Counts.Skipped != 1 || *pageOf(st, bwPage).Reason != ReasonUnchanged ||
		len(f.files[bwPage].edits) != 0 {
		t.Fatalf("1 位黑白的原图应跳过：%+v", st.Counts)
	}
	// 灰度原图照写背景白化、锐化；这一页上没有书脊阴影，书脊阴影不写（找不到不写）。
	if p := pageOf(st, grayPage).Settings; p.Spine || *p.Whiten != "medium" || *p.Sharpen != "large" {
		t.Fatalf("灰度原图的 settings：%+v", p)
	}
	if _, err := e.StartOps(inplace(t, "黑白", `[{"type":"despeckle","level":"small"},{"type":"sharpen","level":"small"}]`,
		bwPage)); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	p := pageOf(st, bwPage)
	var saved struct {
		Settings json.RawMessage `json:"settings"`
	}
	_ = json.Unmarshal([]byte(f.files[bwPage].edits[0]["edit_ops"]), &saved)
	if st.Counts.Done != 1 || *p.Settings.Despeckle != "small" || p.Settings.Sharpen != nil ||
		strings.Contains(string(saved.Settings), "sharpen") {
		t.Fatalf("去噪点照写、锐化不写：%+v %+v", st.Counts, p.Settings)
	}
}

// 旧版本客户端用 imageedit_batch_start 开的批（记录里是另一套参数 ops，没有操作列表）：读得出来、能撤销，不能继续处理。
func TestLegacyBatchUndoOnly(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	done, todo := fileID(1), fileID(2)
	f.add(done, page(3, 1))
	f.add(todo, page(-3, 2))
	batchID := "0190a5b2-0000-7000-8000-00000000b002"
	f.mu.Lock()
	fd := f.files[done]
	base := fd.snaps[0].id
	edit := &fakeSnap{id: f.newID(), typ: "edit", no: 2, base: &base, parent: &base,
		ops:  json.RawMessage(`{"engine":"doclite-client/1","settings":{"rotate":0},"batch_id":"` + batchID + `"}`),
		data: fd.snaps[0].data}
	fd.snaps = append(fd.snaps, edit)
	f.mu.Unlock()
	dir := t.TempDir()
	rec := `{"batch_id":"` + batchID + `","project_id":"` + projectID + `","server_url":"` + f.srv.URL + `","label":"旧的",` +
		`"ops":{"deskew":true},"state":"paused","paused_reason":"user","created_at":1,"pages":[` +
		`{"file_id":"` + done + `","state":"done","before":{"snapshot_id":"` + base + `","version_no":1},` +
		`"after":{"snapshot_id":"` + edit.id + `","version_no":2}},{"file_id":"` + todo + `","state":"pending"}]}`
	if err := os.WriteFile(filepath.Join(dir, batchID+".json"), []byte(rec), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newExecutor(t, f, dir, nil, nil)
	defer e.Shutdown()
	if st, err := e.Status(bridge.ParseID(projectID), false); err != nil || st == nil || st.BatchID != batchID || st.Counts.Done != 1 {
		t.Fatalf("旧的记录应当读得出来：%+v %v", st, err)
	}
	if _, err := e.Resume(batchID, false); code(err) != CodeInvalidState {
		t.Fatalf("旧的批不能继续处理：%v", err)
	}
	if _, err := e.Undo(batchID); err != nil {
		t.Fatal(err)
	}
	if st := wait(t, e); st.State != StateUndone || st.Counts.UndoDone != 1 || f.files[done].cur().typ != "restore" {
		t.Fatalf("旧的批应当能撤销：%s %+v", st.State, st.Counts)
	}
}
