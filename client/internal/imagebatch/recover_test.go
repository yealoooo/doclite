package imagebatch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doclite/client/internal/proxy"
)

// waitBatch 等 id 这一批停下来（不按当前服务器找：换服务器的测试里也能用）。
func waitBatch(t *testing.T, e *Executor, id string) Status {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		var st *Status
		if e.run == nil {
			for _, b := range e.batches {
				if b.BatchID == id && b.State != StateRunning && b.State != StateUndoing {
					s := b.status(true)
					st = &s
				}
			}
		}
		e.mu.Unlock()
		if st != nil {
			return *st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等批量处理超时")
	return Status{}
}

// server 上已经有这一批的 edit、记录却不是 done：响应丢了（记成 failed），撤销时查到、补成 done 再恢复；edit 回 409 而其实是
// 这一批自己的（上一次晚一步提交），算 done。派出去过但 server 上没有这一批 edit 的页，撤销时不动。
func TestBatchRecoverOwnEdit(t *testing.T) {
	f := newFakeServer(t)
	lost, late, plain, fail := fileID(1), fileID(2), fileID(3), fileID(4)
	for i, id := range []string{lost, late, plain, fail} {
		f.add(id, page(float64(2+i), int64(i)))
	}
	f.files[lost].dropEditResponse = 1
	f.files[late].commitThenConflict = true
	f.files[fail].editFail = 1
	dir := t.TempDir()
	e := newExecutor(t, f, dir, nil, nil)
	defer e.Shutdown()
	st, err := e.Start(projectID, "补回", []string{lost, late, plain, fail}, json.RawMessage(`{"deskew":true}`))
	if err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	pl, pt := pageOf(st, lost), pageOf(st, late)
	if pl.State != PageFailed || pl.Error.Code != "network" {
		t.Fatalf("响应丢了应记成 failed(network)：%+v", pl)
	}
	if pt.State != PageDone || pt.Before.VersionNo != 1 || pt.After.VersionNo != 2 || len(f.files[late].edits) != 1 {
		t.Fatalf("409 而其实是这一批的 edit 应算 done：%+v", pt)
	}
	// "派出去过"在记录里，不给页面。
	rec, _ := os.ReadFile(filepath.Join(dir, st.BatchID+".json"))
	out, _ := json.Marshal(st)
	if !strings.Contains(string(rec), `"attempted":true`) || strings.Contains(string(out), "attempted") {
		t.Fatal("attempted 应只在记录里")
	}
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	pl = pageOf(st, lost)
	if st.Counts.UndoDone != 3 || pl.State != PageDone || pl.Before.VersionNo != 1 || pl.After.VersionNo != 2 ||
		pl.Undo == nil || *pl.Undo != UndoDone || pl.Settings == nil || pl.Settings.Deskew == nil {
		t.Fatalf("撤销应补回响应丢了的页：%+v %+v", st.Counts, pl)
	}
	if c := f.files[lost].cur(); c.typ != "restore" || *c.parent != f.files[lost].snaps[0].id {
		t.Fatalf("lost 应恢复到 v1：%+v", c)
	}
	if pf := pageOf(st, fail); pf.State != PageFailed || pf.Undo != nil || len(f.files[fail].snaps) != 1 {
		t.Fatalf("server 上没有这一批 edit 的页不该撤销：%+v", pf)
	}
}

// 原图取不到：原图本身没有地址才算 source_unavailable；取 snapshots 之后换了服务器（来源记录清空）按约定暂停。
func TestBatchSourceRecordLost(t *testing.T) {
	f := newFakeServer(t)
	noURL, moved := fileID(1), fileID(2)
	f.add(noURL, page(3, 1))
	f.add(moved, page(3, 2))
	f.files[noURL].noOriginalURL = true
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()
	st, err := e.Start(projectID, "原图", []string{noURL}, json.RawMessage(`{"deskew":true}`))
	if err != nil {
		t.Fatal(err)
	}
	first := waitBatch(t, e, st.BatchID)
	if p := pageOf(&first, noURL); p.State != PageSkipped || *p.Reason != ReasonSourceUnavailable {
		t.Fatalf("原图没有地址应 source_unavailable：%+v", p)
	}
	f.files[moved].onSnapshots = func() { f.current.Store("http://127.0.0.1:1") } // 取 snapshots 时换了服务器地址
	st, err = e.Start(projectID, "换服务器", []string{moved}, json.RawMessage(`{"deskew":true}`))
	if err != nil {
		t.Fatal(err)
	}
	got := waitBatch(t, e, st.BatchID)
	if p := got.Pages[0]; got.State != StatePaused || *got.PausedReason != PauseServerChanged || p.State != PagePending {
		t.Fatalf("换了服务器应暂停、页回到 pending：%s %v %+v", got.State, *got.PausedReason, p)
	}
}

// 撤销收到 409 后重读 snapshots 出错：401 暂停（undo_paused），其余 undo failed（可以再撤销）。
func TestBatchUndoRecheckFails(t *testing.T) {
	f := newFakeServer(t)
	id := fileID(1)
	f.add(id, page(3, 1))
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()
	st, err := e.Start(projectID, "撤销", []string{id}, json.RawMessage(`{"deskew":true}`))
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e)
	f.mu.Lock()
	f.files[id].restoreConflict, f.files[id].snapshotsStatus = true, 401
	f.mu.Unlock()
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StateUndoPaused || *st.PausedReason != PauseAuthRequired || st.Pages[0].Undo != nil {
		t.Fatalf("401 应暂停撤销：%s %+v", st.State, st.Pages[0])
	}
	f.mu.Lock()
	f.files[id].snapshotsStatus = 503
	f.mu.Unlock()
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if p := st.Pages[0]; st.State != StateUndone || p.Undo == nil || *p.Undo != UndoFailed || p.Error.Code != "status_503" {
		t.Fatalf("重读出错应 undo failed：%s %+v", st.State, p)
	}
}

// 记录写不了：开始一批时第一次就写不了是 internal、不开始；之后写不了的标回 dirty，能写了照常写上。
func TestBatchSaveFails(t *testing.T) {
	f := newFakeServer(t)
	id := fileID(1)
	f.add(id, page(3, 1))
	dir := t.TempDir()
	e := newExecutor(t, f, dir, nil, nil)
	defer e.Shutdown()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	_, err := e.Start(projectID, "写不了", []string{id}, json.RawMessage(`{"deskew":true}`))
	var pe *proxy.Error
	if !errors.As(err, &pe) || pe.Kind != proxy.KindInternal {
		t.Fatalf("记录写不了应 internal：%v", err)
	}
	if st, _ := e.Status(projectID, false); st != nil {
		t.Fatalf("没开始的一批不该留下：%+v", st)
	}
	_ = os.Chmod(dir, 0o700)
	st, err := e.Start(projectID, "写得了", []string{id}, json.RawMessage(`{"deskew":true}`))
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e)
	_ = os.Chmod(dir, 0o500)
	if _, err := e.Undo(st.BatchID); err != nil { // 撤销开始、做完时都写不了
		t.Fatal(err)
	}
	wait(t, e)
	_ = os.Chmod(dir, 0o700)
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(filepath.Join(dir, st.BatchID+".json"))
		if strings.Contains(string(data), `"state":"undone"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("能写了以后记录应写上撤销完的状态：%s", data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
