package imagebatch

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"doclite/client/internal/imageops"
)

func opList(t *testing.T, s string) []imageops.Op {
	t.Helper()
	ops, err := imageops.Parse(json.RawMessage(s))
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

// 本机来源的一批写到本机文件夹：每页自己测（自动纠斜），带【手动】的操作只对 current 那一页；文件名是原名换成输出格式的扩展名，
// 重名的写成"名字 (1)"，不覆盖已有文件；这种批次不存盘、不能撤销。来源和去向对不上是 invalid_dest。
func TestOpsLocalToLocal(t *testing.T) {
	f := newFakeServer(t)
	src, out, rec := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(dir, name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sources := []Source{
		{LocalID: "l1", Name: "a.jpg", LocalPath: write(src, "a.jpg", page(3, 1))},
		{LocalID: "l2", Name: "a.jpeg", LocalPath: write(src, "a.jpeg", page(-2, 2))},
		{LocalID: "l3", Name: "b.jpg", LocalPath: write(src, "b.jpg", page(0, 3))},
		{LocalID: "l4", Name: "gone.jpg", LocalPath: filepath.Join(src, "gone.jpg")},
	}
	write(out, "b.jpg", []byte("原来就有的文件"))

	var events []Event
	var mu sync.Mutex
	e := newExecutor(t, f, rec, &events, &mu)
	defer e.Shutdown()
	ops := opList(t, `[{"type":"deskew"},{"type":"erase","boxes":[{"x":10,"y":10,"w":20,"h":20}]},{"type":"despeckle","level":"small"}]`)
	cur := 0
	if _, err := e.StartOps(OpsStart{ProjectID: projectID, Label: "本机", Sources: sources, Ops: ops,
		Dest: Dest{Type: DestInplace}}); code(err) != CodeInvalidDest {
		t.Fatalf("本机图片保存到原位置应 invalid_dest：%v", err)
	}
	if _, err := e.StartOps(OpsStart{ProjectID: projectID, Label: "项目", Sources: []Source{{FileID: fileID(1), Name: "x.jpg"}},
		Ops: ops, Dest: Dest{Type: DestLocal, Path: out}}); code(err) != CodeInvalidDest {
		t.Fatalf("项目里的页写到本机应 invalid_dest：%v", err)
	}
	st, err := e.StartOps(OpsStart{Label: "本机 4 张", Sources: sources, Ops: ops, Current: &cur,
		Dest: Dest{Type: DestLocal, Path: out}})
	if err != nil || st.State != StateRunning || st.ProjectID != "" || st.Dest.Path != out || len(st.OpList) != 3 {
		t.Fatalf("开始：%+v %v", st, err)
	}
	if _, err := e.Undo(st.BatchID); code(err) != CodeInvalidState {
		t.Fatalf("写到本机的批次不能撤销：%v", err)
	}
	// 没给项目的批：状态按空的 projectId 查。
	deadlineWait := func() *Status {
		for {
			st, err := e.Status("", true)
			if err != nil {
				t.Fatal(err)
			}
			e.mu.Lock()
			idle := e.run == nil
			e.mu.Unlock()
			if idle && st.State != StateRunning {
				return st
			}
		}
	}
	st = deadlineWait()
	if st.State != StateFinished || st.Counts.Done != 3 || st.Counts.Failed != 1 {
		t.Fatalf("做完：%+v %+v", st.Counts, st.Pages)
	}
	var names []string
	for i, p := range st.Pages[:3] {
		if p.State != PageDone || p.FileID != "" || *p.LocalID != sources[i].LocalID || *p.Name != sources[i].Name ||
			p.Output == nil || p.Output.Path == nil || p.Output.FileID != nil || p.Settings == nil || p.Settings.Despeckle == nil {
			t.Fatalf("第 %d 页：%+v", i, p)
		}
		if got := len(p.Settings.Erase); (i == 0) != (got == 1) {
			t.Errorf("第 %d 页的擦除框（只对 current）：%d 个", i, got)
		}
		if info, err := os.Stat(*p.Output.Path); err != nil || info.Size() == 0 || filepath.Dir(*p.Output.Path) != out {
			t.Errorf("第 %d 页写出的文件：%v", i, err)
		}
		names = append(names, filepath.Base(*p.Output.Path))
	}
	// a.jpg、a.jpeg 两页一个叫 a.jpg、一个叫 a (1).jpg（谁先做完不一定）；b.jpg 已经有了，写成 b (1).jpg。
	slices.Sort(names)
	if !slices.Equal(names, []string{"a (1).jpg", "a.jpg", "b (1).jpg"}) {
		t.Fatalf("文件名：%v", names)
	}
	if p := st.Pages[0]; p.Settings.Deskew == nil || math.Abs(p.Settings.Deskew.Angle-3) > 0.2 {
		t.Errorf("第 0 页应当测出约 3°：%+v", p.Settings.Deskew)
	}
	if st.Pages[2].Settings.Deskew != nil {
		t.Errorf("正的那一页不纠斜：%+v", st.Pages[2].Settings.Deskew)
	}
	if p := st.Pages[3]; p.State != PageFailed || p.Error == nil || p.Error.Code != "io" {
		t.Errorf("不见了的本机文件应失败：%+v", p)
	}
	if data, _ := os.ReadFile(filepath.Join(out, "b.jpg")); string(data) != "原来就有的文件" {
		t.Error("已有的文件被改了")
	}
	if left, _ := filepath.Glob(filepath.Join(out, ".doclite-*")); len(left) != 0 {
		t.Errorf("留下了临时文件：%v", left)
	}
	if files, _ := filepath.Glob(filepath.Join(rec, "*.json")); len(files) != 0 {
		t.Errorf("写到本机的批次不该存盘：%v", files)
	}
	// 再跑一遍：全都有同名的了。
	if _, err := e.StartOps(OpsStart{Label: "再来", Sources: sources[:1], Ops: ops, Dest: Dest{Type: DestLocal, Path: out}}); err != nil {
		t.Fatal(err)
	}
	st = deadlineWait()
	if p := st.Pages[0]; p.State != PageDone || filepath.Base(*p.Output.Path) != "a (2).jpg" || len(p.Settings.Erase) != 0 {
		t.Fatalf("再跑一遍：%+v", p)
	}
}

// 用操作列表开的原位置的批：合成换成 imageops，其余同 imageedit_batch_start（edit 新版本、没有变化的跳过、存盘、能撤销）。
func TestOpsInplace(t *testing.T) {
	f := newFakeServer(t)
	a, same := fileID(1), fileID(2)
	f.add(a, page(3, 1))
	f.add(same, page(0, 2))
	dir := t.TempDir()
	e := newExecutor(t, f, dir, nil, nil)
	defer e.Shutdown()
	st, err := e.StartOps(OpsStart{ProjectID: projectID, Label: "盒 001", Sources: []Source{{FileID: a}, {FileID: same}},
		Ops: opList(t, `[{"type":"deskew"}]`), Dest: Dest{Type: DestInplace}})
	if err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	pa, ps := pageOf(st, a), pageOf(st, same)
	if st.State != StateFinished || pa.State != PageDone || pa.After == nil || pa.After.VersionNo != 2 || pa.Output != nil ||
		ps.State != PageSkipped || *ps.Reason != ReasonUnchanged || st.Dest.Type != DestInplace || st.OpList == nil {
		t.Fatalf("原位置：%+v %+v", pa, ps)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(files) != 1 {
		t.Fatalf("原位置的批次要存盘：%v", files)
	}
	if _, err := e.Undo(st.BatchID); err != nil {
		t.Fatal(err)
	}
	if st = wait(t, e); st.State != StateUndone || st.Counts.UndoDone != 1 {
		t.Fatalf("撤销：%s %+v", st.State, st.Counts)
	}
}
