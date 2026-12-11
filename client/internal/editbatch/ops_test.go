package editbatch

import (
	"bytes"
	"doclite/client/internal/bridge"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"golang.org/x/image/bmp"
)

// 本机来源的一批写到本机文件夹：每页自己测（自动纠斜），带【手动】的操作只对 current 那一页；文件名是原名换成输出格式的扩展名，
// 重名的写成"名字 (1)"，不覆盖已有文件；这种批次不存盘、不能撤销。来源和去向对不上是 invalid_dest。
func TestBatchLocalToLocal(t *testing.T) {
	t.Parallel()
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
	stale := write(out, ".doclite-old.tmp", []byte("上次被杀时留下的临时文件"))

	e := newExecutor(t, f, rec, nil)
	defer e.Shutdown()
	ops := opList(t, `[{"type":"deskew"},{"type":"erase","boxes":[{"x":10,"y":10,"w":20,"h":20}]},{"type":"despeckle","level":"small"}]`)
	cur := 0
	if _, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "本机", Sources: sources, Ops: ops,
		Dest: DestInput{Type: DestInplace}}); code(err) != codeInvalidDest {
		t.Fatalf("本机图片保存到原位置应 invalid_dest：%v", err)
	}
	if _, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "项目", Sources: []Source{{FileID: bridge.ParseID(fileID(1)), Name: "x.jpg"}},
		Ops: ops, Dest: DestInput{Type: DestLocal, Path: out}}); code(err) != codeInvalidDest {
		t.Fatalf("项目里的页写到本机应 invalid_dest：%v", err)
	}
	st, err := e.Start(StartRequest{Label: "本机 4 张", Sources: sources, Ops: ops, Current: &cur,
		Dest: DestInput{Type: DestLocal, Path: out}})
	if err != nil || st.State != StateRunning || st.ProjectID != "" || st.Dest.Path != out || len(st.OpList) != 3 {
		t.Fatalf("开始：%+v %v", st, err)
	}
	if _, err := e.Undo(st.BatchID); code(err) != codeInvalidState {
		t.Fatalf("写到本机的批次不能撤销：%v", err)
	}
	st = wait(t, e)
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
		t.Errorf("留下了临时文件（含开批前就有的 %s）：%v", filepath.Base(stale), left)
	}
	if files, _ := filepath.Glob(filepath.Join(rec, "*.json")); len(files) != 0 {
		t.Errorf("写到本机的批次不该存盘：%v", files)
	}
	// 再跑一遍：全都有同名的了。
	if _, err := e.Start(StartRequest{Label: "再来", Sources: sources[:1], Ops: ops, Dest: DestInput{Type: DestLocal, Path: out}}); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if p := st.Pages[0]; p.State != PageDone || filepath.Base(*p.Output.Path) != "a (2).jpg" || len(p.Settings.Erase) != 0 {
		t.Fatalf("再跑一遍：%+v", p)
	}
	// 写到本机的批不连 server：换了服务器地址照样查得到；退出登录（DropVolatile）后丢弃。
	f.current.Store("http://127.0.0.1:1")
	e.ServerChanged(f.server())
	if st, err := e.Status(bridge.ID{}, false, false); err != nil || st == nil || st.Dest.Type != DestLocal {
		t.Fatalf("换服务器后写到本机的批应当还查得到：%+v %v", st, err)
	}
	e.DropVolatile()
	if st, _ := e.Status(bridge.ID{}, false, false); st != nil {
		t.Fatalf("退出登录后不存盘的批应当丢弃：%+v", st)
	}
}

// 写本机：排他占名字（同名的文件、文件夹都不覆盖，换下一个）；写不了时不留临时文件、不留占的名字。
func TestWriteLocal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a (1).jpg"), 0o755); err != nil { // 同名的文件夹也算占了
		t.Fatal(err)
	}
	var got []string
	for range 3 {
		p, err := writeLocal(dir, "a.jpg", []byte("图"))
		if err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(p); string(data) != "图" {
			t.Fatalf("%s 的内容不对", p)
		}
		got = append(got, filepath.Base(p))
	}
	if !slices.Equal(got, []string{"a.jpg", "a (2).jpg", "a (3).jpg"}) {
		t.Fatalf("占到的名字：%v", got)
	}
	// 并发写同一个名字：各占各的，一个都不丢。
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := writeLocal(dir, "b.jpg", []byte{byte(i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if files, _ := filepath.Glob(filepath.Join(dir, "b*.jpg")); len(files) != 8 {
		t.Fatalf("并发写出的文件：%v", files)
	}
	if _, err := writeLocal(filepath.Join(dir, "没有这个文件夹"), "c.jpg", []byte("图")); err == nil {
		t.Fatal("文件夹不在了应当出错")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".doclite-*")); len(left) != 0 {
		t.Fatalf("留下了临时文件：%v", left)
	}
}

// 存成新文件（folder）：预检说内容重复 → skipped duplicate；同名同内容已经在这个文件夹 → done（没有文件 id）；上传时
// 409 duplicate_content → skipped duplicate；连不上、5xx 自动重试最多 2 次，还不行才 failed。
func TestBatchToFolder(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	f.folderRules = map[string]*folderRule{
		"dup.jpg": {check: "dup"}, "already.jpg": {check: "already"}, "late.jpg": {uploadDup: true},
		"flaky.jpg": {fail500: 2}, "dropped.jpg": {drop: 1}, "dead.jpg": {fail500: 3},
	}
	src := t.TempDir()
	var sources []Source
	order := []string{"ok.jpg", "dup.jpg", "already.jpg", "late.jpg", "flaky.jpg", "dropped.jpg", "dead.jpg"}
	for i, name := range order {
		p := filepath.Join(src, name)
		if err := os.WriteFile(p, page(0, int64(i+1)), 0o644); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, Source{LocalID: name, Name: name, LocalPath: p})
	}
	rec := t.TempDir()
	e := newExecutor(t, f, rec, nil)
	defer e.Shutdown()
	if _, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "本机 → 文件夹", Sources: sources,
		Ops: opList(t, `[{"type":"rotate","by":90}]`), Dest: DestInput{Type: DestFolder, FolderID: bridge.ParseID(fileID(900))}}); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
	want := map[string][2]string{"ok.jpg": {PageDone, ""}, "dup.jpg": {PageSkipped, ReasonDuplicate},
		"already.jpg": {PageDone, ""}, "late.jpg": {PageSkipped, ReasonDuplicate}, "flaky.jpg": {PageDone, ""},
		"dropped.jpg": {PageDone, ""}, "dead.jpg": {PageFailed, ""}}
	for _, p := range st.Pages {
		w, reason := want[*p.Name], ""
		if p.Reason != nil {
			reason = *p.Reason
		}
		if p.State != w[0] || reason != w[1] {
			t.Errorf("%s：%s %s %+v，要 %v", *p.Name, p.State, reason, p.Error, w)
		}
		switch *p.Name {
		case "already.jpg":
			if p.Output == nil || p.Output.FileID != nil {
				t.Errorf("already_uploaded 的页算做完、没有文件 id：%+v", p.Output)
			}
		case "ok.jpg", "flaky.jpg", "dropped.jpg":
			if p.Output == nil || p.Output.FileID == nil || *p.Output.FileID == "" {
				t.Errorf("%s 应当带新文件的 id：%+v", *p.Name, p.Output)
			}
		case "dead.jpg":
			if p.Error == nil || p.Error.Code != "internal" {
				t.Errorf("一直 500 的页：%+v", p.Error)
			}
		}
	}
	f.mu.Lock()
	uploaded := slices.Sorted(slices.Values(f.uploaded))
	tries := map[string]int{}
	for name, ru := range f.folderRules {
		tries[name] = ru.uploads
	}
	f.mu.Unlock()
	if !slices.Equal(uploaded, []string{"dropped.jpg", "flaky.jpg", "ok.jpg"}) || tries["flaky.jpg"] != 3 || tries["dead.jpg"] != 3 ||
		tries["dropped.jpg"] != 2 || tries["dup.jpg"] != 0 || tries["already.jpg"] != 0 {
		t.Fatalf("收下的文件 %v，上传次数 %v", uploaded, tries)
	}
	if files, _ := filepath.Glob(filepath.Join(rec, "*.json")); len(files) != 0 {
		t.Errorf("存成新文件的批次不该存盘：%v", files)
	}
}

// bigPage 是一张大一些的图（生成、编码比 page 慢：小图常常先做好，上传的先后才考得到）。
func bigPage(seed int64) []byte {
	const w, h = 1000, 1400
	img := image.NewGray(image.Rect(0, 0, w, h))
	rng := rand.New(rand.NewSource(seed))
	for i := range img.Pix {
		img.Pix[i] = uint8(200 + rng.Intn(50))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// 存成新文件（folder）：同时处理 2 页，但上传严格按来源的顺序——大图（慢）排在小图前面时，小图先做好也等大图传完。
// 失败的页不挡后面的；"重试失败的"之后它排在已经传完的后面。
func TestBatchToFolderKeepsSourceOrder(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	f.folderRules = map[string]*folderRule{"p4.jpg": {fail500: 3}}
	src := t.TempDir()
	var sources []Source
	var names []string
	for i := range 8 {
		name := fmt.Sprintf("p%d.jpg", i)
		data := page(0, int64(i+1))
		if i%2 == 0 {
			data = bigPage(int64(i + 1))
		}
		p := filepath.Join(src, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
		sources = append(sources, Source{LocalID: name, Name: name, LocalPath: p})
	}
	e := newExecutor(t, f, t.TempDir(), nil)
	defer e.Shutdown()
	st, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "按顺序", Sources: sources,
		Ops: opList(t, `[{"type":"rotate","by":90}]`), Dest: DestInput{Type: DestFolder, FolderID: bridge.ParseID(fileID(900))}})
	if err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if st.State != StateFinished || st.Counts.Done != 7 || st.Counts.Failed != 1 {
		t.Fatalf("第一遍：%s %+v", st.State, st.Counts)
	}
	want := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "p4.jpg" })
	f.mu.Lock()
	got := slices.Clone(f.uploaded)
	f.mu.Unlock()
	if !slices.Equal(got, want) {
		t.Fatalf("收到的顺序 %v，要 %v", got, want)
	}
	if _, err := e.Resume(st.BatchID, true); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	f.mu.Lock()
	got = slices.Clone(f.uploaded)
	f.mu.Unlock()
	if st.Counts.Done != 8 || !slices.Equal(got, append(want, "p4.jpg")) {
		t.Fatalf("重试之后：%+v，收到的顺序 %v", st.Counts, got)
	}
}

// 存成新文件、写到本机时没有有效操作的页（这里：正的页做自动纠斜）不重新编码，原样拷贝这一页当前版本的文件（本机图片是
// 原文件），扩展名按文件的格式；有操作的页照旧生成。
func TestBatchCopiesUnchangedPages(t *testing.T) {
	t.Parallel()
	ops := `[{"type":"deskew"}]`
	t.Run("本机到本机", func(t *testing.T) {
		t.Parallel()
		src, out := t.TempDir(), t.TempDir()
		gray, err := jpeg.Decode(bytes.NewReader(page(0, 2)))
		if err != nil {
			t.Fatal(err)
		}
		var bmpData bytes.Buffer
		if err := bmp.Encode(&bmpData, gray); err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"a.jpeg": page(0, 1), "s.bmp": bmpData.Bytes(), "b.jpg": page(3, 3)}
		var sources []Source
		for _, name := range []string{"a.jpeg", "s.bmp", "b.jpg"} {
			p := filepath.Join(src, name)
			if err := os.WriteFile(p, files[name], 0o644); err != nil {
				t.Fatal(err)
			}
			sources = append(sources, Source{LocalID: name, Name: name, LocalPath: p})
		}
		e := newExecutor(t, newFakeServer(t), t.TempDir(), nil)
		defer e.Shutdown()
		if _, err := e.Start(StartRequest{Label: "本机", Sources: sources, Ops: opList(t, ops),
			Dest: DestInput{Type: DestLocal, Path: out}}); err != nil {
			t.Fatal(err)
		}
		st := wait(t, e)
		want := map[string]string{"a.jpeg": "a.jpg", "s.bmp": "s.bmp", "b.jpg": "b.jpg"}
		for _, p := range st.Pages {
			if p.State != PageDone || p.Output == nil || p.Output.Path == nil || p.Settings == nil {
				t.Fatalf("%s：%+v", *p.Name, p)
			}
			if got := filepath.Base(*p.Output.Path); got != want[*p.Name] {
				t.Errorf("%s 写成了 %s，要 %s", *p.Name, got, want[*p.Name])
			}
			data, _ := os.ReadFile(*p.Output.Path)
			if same := bytes.Equal(data, files[*p.Name]); same != (*p.Name != "b.jpg") {
				t.Errorf("%s：和原文件一样 %v（只有斜的那页要重新生成）", *p.Name, same)
			}
		}
	})
	t.Run("本机到文件夹", func(t *testing.T) {
		t.Parallel()
		f := newFakeServer(t)
		src := t.TempDir()
		files := map[string][]byte{"ok.jpg": page(0, 1), "odd.tif": predictorTIFF()}
		var sources []Source
		for _, name := range []string{"ok.jpg", "odd.tif"} {
			p := filepath.Join(src, name)
			if err := os.WriteFile(p, files[name], 0o644); err != nil {
				t.Fatal(err)
			}
			sources = append(sources, Source{LocalID: name, Name: name, LocalPath: p})
		}
		e := newExecutor(t, f, t.TempDir(), nil)
		defer e.Shutdown()
		if _, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "本机 → 文件夹", Sources: sources,
			Ops: opList(t, ops), Dest: DestInput{Type: DestFolder, FolderID: bridge.ParseID(fileID(900))}}); err != nil {
			t.Fatal(err)
		}
		if st := wait(t, e); st.Counts.Done != 2 {
			t.Fatalf("做完：%+v %+v", st.Counts, st.Pages)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.received["ok.jpg"]["file"] != string(files["ok.jpg"]) {
			t.Error("能上传的本机图片应当原样传")
		}
		// server 会拒收的写法（预测器 3 的 TIFF）不原样传，照旧生成。
		if got := f.received["odd.tif"]["file"]; got == "" || got == string(files["odd.tif"]) {
			t.Error("server 会拒收的本机图片应当重新生成")
		}
	})
	t.Run("项目到文件夹", func(t *testing.T) {
		t.Parallel()
		f := newFakeServer(t)
		plain, edited, skewed := fileID(1), fileID(2), fileID(3)
		f.add(plain, page(0, 1))
		f.add(edited, page(0, 2))
		f.add(skewed, page(3, 3))
		edit := f.addEdit(edited, `{"engine":"doclite-client/1","settings":{"rotate":0,"whiten":"small"}}`)
		edit.data = page(0, 9) // 当前版本的图和原图不同：要拷的是当前版本的
		e := newExecutor(t, f, t.TempDir(), nil)
		defer e.Shutdown()
		var sources []Source
		for i, fid := range []string{plain, edited, skewed} {
			name := fmt.Sprintf("p%d.jpg", i)
			f.files[fid].name = name // 新文件按来源的文件名（服务端读）
			sources = append(sources, Source{FileID: bridge.ParseID(fid), Name: name})
		}
		if _, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "项目 → 文件夹", Sources: sources,
			Ops: opList(t, ops), Dest: DestInput{Type: DestFolder, FolderID: bridge.ParseID(fileID(900))}}); err != nil {
			t.Fatal(err)
		}
		st := wait(t, e)
		if st.Counts.Done != 3 {
			t.Fatalf("做完：%+v %+v", st.Counts, st.Pages)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for name, want := range map[string][]byte{"p0.jpg": f.files[plain].snaps[0].data, "p1.jpg": edit.data} {
			if got := f.received[name]; got["file"] != string(want) { // M30-3 起服务端拷（封面用当前版本的）
				t.Errorf("%s 应当原样拷贝当前版本的图", name)
			}
		}
		if got := f.received["p2.jpg"]["file"]; got == "" || got == string(f.files[skewed].snaps[0].data) {
			t.Error("斜的那页应当重新生成")
		}
	})
}

// predictorTIFF 是一张全白的 64×64、8 位灰度、无压缩的 TIFF，带浮点预测器（Predictor=3）：上传的检查拒收（导出不了），
// 解码照常（解码器只认差分预测器，别的不管）。
func predictorTIFF() []byte {
	const w, h, dataOff = 64, 64, 8
	rowBytes := w
	var b bytes.Buffer
	b.WriteString("II*\x00")
	le := binary.LittleEndian
	b.Write(le.AppendUint32(nil, uint32(dataOff+rowBytes*h)))
	b.Write(bytes.Repeat([]byte{0xFF}, rowBytes*h)) // BlackIsZero：255 是白
	tags := [][3]uint32{{256, 3, w}, {257, 3, h}, {258, 3, 8}, {259, 3, 1}, {262, 3, 1}, {273, 4, dataOff}, {277, 3, 1},
		{278, 3, h}, {279, 4, uint32(rowBytes * h)}, {317, 3, 3}}
	b.Write(le.AppendUint16(nil, uint16(len(tags))))
	for _, t := range tags {
		b.Write(le.AppendUint16(nil, uint16(t[0])))
		b.Write(le.AppendUint16(nil, uint16(t[1])))
		b.Write(le.AppendUint32(nil, 1))
		if t[1] == 3 {
			b.Write(le.AppendUint16(nil, uint16(t[2])))
			b.Write([]byte{0, 0})
		} else {
			b.Write(le.AppendUint32(nil, t[2]))
		}
	}
	b.Write(le.AppendUint32(nil, 0))
	return b.Bytes()
}

// 用操作列表开的原位置的批：每页 edit 新版本（带处理记录和 batch_id）、没有变化的跳过、存盘、能撤销。
func TestBatchInplaceRecordsSteps(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	a, same := fileID(1), fileID(2)
	f.add(a, page(3, 1))
	f.add(same, page(0, 2))
	dir := t.TempDir()
	e := newExecutor(t, f, dir, nil)
	defer e.Shutdown()
	// 没有 current：手画的擦除框哪页都不做，处理记录里也没有它。
	st, err := e.Start(StartRequest{ProjectID: bridge.ParseID(projectID), Label: "盒 001", Sources: []Source{{FileID: bridge.ParseID(a)}, {FileID: bridge.ParseID(same)}},
		Ops:  opList(t, `[{"type":"deskew"},{"type":"erase","boxes":[{"x":10,"y":10,"w":20,"h":20}]},{"type":"grayscale"}]`),
		Dest: DestInput{Type: DestInplace}})
	if err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	pa, ps := pageOf(st, a), pageOf(st, same)
	if st.State != StateFinished || pa.State != PageDone || pa.After == nil || pa.After.VersionNo != 2 || pa.Output != nil ||
		ps.State != PageSkipped || *ps.Reason != ReasonUnchanged || st.Dest.Type != DestInplace || st.OpList == nil {
		t.Fatalf("原位置：%+v %+v", pa, ps)
	}
	var ops struct {
		Steps   json.RawMessage `json:"steps"`
		BatchID string          `json:"batch_id"`
	}
	if json.Unmarshal([]byte(f.files[a].edits[0]["edit_ops"]), &ops) != nil || ops.BatchID != st.BatchID ||
		string(ops.Steps) != `[{"type":"deskew","status":"applied"},{"type":"grayscale","status":"not_applicable"}]` {
		t.Fatalf("处理记录：%s", f.files[a].edits[0]["edit_ops"])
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
