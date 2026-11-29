package apitest

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 修图和恢复旧版本（requirements 5.12）：POST files/{fid}/edit、files/{fid}/restore，snapshots、batch 的新字段，
// 查重加"当前版本的原图"。

// TestPermsImageEdit 是修图、恢复的菜单权限：image、files、scan、review 任一（内置角色都有 files、image），只有 catalog 的 403。
func TestPermsImageEdit(t *testing.T) {
	t.Parallel()
	env := NewEnv(t)
	CheckPerms(t, env, `
	                                admin manager scanner reviewer cataloger image files scan review catalog none
	POST   /api/files/{fid}/edit      Y     Y       Y       Y        Y        Y     Y     Y    Y      -       -
	POST   /api/files/{fid}/restore   Y     Y       Y       Y        Y        Y     Y     Y    Y      -       -
	`)
}

const editOps = `{"engine":"doclite-client/1","settings":{"rotate":90}}`

// editPage 发修图请求（expected_version_no、edit_ops、cover?、file）。
func editPage(c *Client, fileID uuid.UUID, expected, ops string, data, cover []byte) *Response {
	c.t.Helper()
	parts := []part{textPart("expected_version_no", expected), textPart("edit_ops", ops)}
	if cover != nil {
		parts = append(parts, filePart("cover", cover))
	}
	body, ct := multipartBody(c.t, append(parts, filePart("file", data))...)
	return c.PostRaw("/api/files/"+fileID.String()+"/edit", ct, body)
}

func restorePage(c *Client, fileID, snapshotID uuid.UUID, expected int) *Response {
	c.t.Helper()
	return c.Post("/api/files/"+fileID.String()+"/restore", map[string]any{"snapshot_id": snapshotID, "expected_version_no": expected})
}

// pngPage 是一张内容唯一的 1 位 PNG（2480×3508，修图的输出格式之一）。
func (e *reviewEnv) pngPage(tag string) []byte {
	e.t.Helper()
	return unique(sampleBytes(e.t, "png-1bit.png"), e.p.ProjectCode+"-"+tag)
}

// edited 修图要求 201。
func (e *reviewEnv) edited(c *Client, fileID uuid.UUID, expected, ops string) rescanResponse {
	e.t.Helper()
	return Decode[rescanResponse](editPage(c, fileID, expected, ops, e.pngPage(fileID.String()+"-"+expected), nil).Expect(http.StatusCreated))
}

// editedSnap 是 file_snapshots 的一行（直接查库）。
type editedSnap struct {
	Type, Key    string
	Cover        *string
	SHA          []byte
	Base, Parent *uuid.UUID
	UploadName   *string
	Ops          map[string]any
}

func (e *reviewEnv) snapOf(id uuid.UUID) editedSnap {
	e.t.Helper()
	var r editedSnap
	if err := e.Pool.QueryRow(e.t.Context(), `SELECT snapshot_type, storage_key, cover_key, content_sha256, base_snapshot_id,
  parent_snapshot_id, upload_name, edit_ops FROM file_snapshots WHERE id = $1`, id).
		Scan(&r.Type, &r.Key, &r.Cover, &r.SHA, &r.Base, &r.Parent, &r.UploadName, &r.Ops); err != nil {
		e.t.Fatal(err)
	}
	return r
}

func is(p *uuid.UUID, id uuid.UUID) bool { return p != nil && *p == id }

// snapshotList 是 `GET files/{fid}/snapshots` 里修图相关的字段。
type snapshotList struct {
	Snapshots []struct {
		SnapshotID       uuid.UUID      `json:"snapshot_id"`
		VersionNo        int            `json:"version_no"`
		SnapshotType     string         `json:"snapshot_type"`
		BaseSnapshotID   *uuid.UUID     `json:"base_snapshot_id"`
		ParentSnapshotID *uuid.UUID     `json:"parent_snapshot_id"`
		EditOps          map[string]any `json:"edit_ops"`
		Review           *struct {
			Result        string   `json:"result"`
			RejectReasons []string `json:"reject_reasons"`
			Comment       *string  `json:"comment"`
			ReviewerID    string   `json:"reviewer_id"`
			ReviewerName  string   `json:"reviewer_name"`
			ReviewedAt    string   `json:"reviewed_at"`
		} `json:"review"`
	} `json:"snapshots"`
}

func snapshotsOf(c *Client, fileID uuid.UUID) snapshotList {
	c.t.Helper()
	return Decode[snapshotList](c.Get("/api/files/" + fileID.String() + "/snapshots").Expect(http.StatusOK))
}

// editedOf 是 batch 给这一页的 edited（当前版本的内容和它的原图不一样）。
func editedOf(c *Client, fileID uuid.UUID) bool {
	c.t.Helper()
	return Decode[struct {
		Items []struct {
			Edited bool `json:"edited"`
		} `json:"items"`
	}](c.Post("/api/files/batch", map[string]any{"file_ids": []uuid.UUID{fileID}}).Expect(http.StatusOK)).Items[0].Edited
}

// TestImageEdit：修图出新版本（key 和扩展名、base、parent、edit_ops、upload_name、日志、事件）；检查顺序（参数 400 →
// 404 → 版本 409 → 内容 400）；不查重；snapshots、batch 的新字段；修过的页，原扫描件再上传、预检 409 duplicate_content；
// 复制修过的页，新文件的 base 为空。
func TestImageEdit(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "IE")
	prefix := QueryValue[string](e.Env, `SELECT path_prefix FROM storage_profiles WHERE is_default`)
	u := e.upload(e.box.ID, "u.tif") // 待分配

	// 参数 400：版本号不是正整数、edit_ops 不是对象、没有 settings 对象、超过 32 KiB、有 jsonb 存不了的转义（\u0000、
	// 不成对的代理项）、缺字段、顺序不对。
	for _, bad := range [][2]string{{"0", editOps}, {"x", editOps}, {"1", `[1]`}, {"1", `{"engine":"x"}`},
		{"1", `{"settings":[1]}`}, {"1", `{"settings":{"note":"` + strings.Repeat("x", 32<<10) + `"}}`},
		{"1", `{"settings":{"note":"a\u0000"}}`}, {"1", `{"settings":{"note":"\ud800x"}}`}, {"1", `{"settings":{},"x":"\udc00"}`}} {
		editPage(e.scan, u.FileID, bad[0], bad[1], e.pngPage("bad"), nil).ExpectError(400, "invalid_input")
	}
	for _, parts := range [][]part{
		{textPart("edit_ops", editOps), filePart("file", e.pngPage("p1"))},
		{textPart("edit_ops", editOps), textPart("expected_version_no", "1"), filePart("file", e.pngPage("p2"))},
		{textPart("expected_version_no", "1"), textPart("edit_ops", editOps)},
	} {
		body, ct := multipartBody(t, parts...)
		e.scan.PostRaw("/api/files/"+u.FileID.String()+"/edit", ct, body).ExpectError(400, "invalid_input")
	}
	// 文件不存在 404；版本号不对 409 conflict，在内容 400 之前（封面不合规也是 409）；版本号对了才查内容。
	editPage(e.scan, uuid.New(), "1", editOps, e.pngPage("n"), nil).ExpectError(404, "not_found")
	badCover := coverJPEG(t, 100, 100)
	r := editPage(e.scan, u.FileID, "2", editOps, e.pngPage("c"), badCover).ExpectError(409, "conflict")
	if !strings.Contains(errOf(r).Message, "v1") {
		t.Fatalf("conflict 的提示：%s", r.Body)
	}
	editPage(e.scan, u.FileID, "1", editOps, e.pngPage("c"), badCover).ExpectError(400, "invalid_cover")
	editPage(e.scan, u.FileID, "1", editOps, []byte("not an image"), nil).ExpectError(415, "unsupported_media_type")

	// 成功：v2 edit 快照，key 按新文件的格式（PNG），带封面；base、parent 都是 v1；upload_name 为空；状态不变；日志；事件。
	stream := openStream(t, e.scan, e.p.ID)
	r2 := Decode[rescanResponse](editPage(e.scan, u.FileID, "1", editOps, e.pngPage("v2"), coverFor(t, 2480, 3508)).Expect(201))
	if r2.FileID != u.FileID || r2.VersionNo != 2 || r2.ReviewStatus != "unassigned" || r2.ReviewRound != 1 || r2.ReviewerID != nil ||
		r2.FileName != "u.tif" || r2.FolderID != e.box.ID || r2.FolderFileID != u.FolderFileID || !r2.HasCover || r2.WidthPx == nil ||
		*r2.WidthPx != 2480 || r2.ColorMode == nil || *r2.ColorMode != "bw" {
		t.Fatalf("修图：%+v", r2)
	}
	base := prefix + "IE/" + u.FileID.String() + "/v2"
	if s := e.snapOf(r2.SnapshotID); s.Type != "edit" || s.Key != base+".png" || s.Cover == nil || *s.Cover != base+".cover.jpg" ||
		!is(s.Base, u.SnapshotID) || !is(s.Parent, u.SnapshotID) || s.UploadName != nil ||
		s.Ops["engine"] != "doclite-client/1" || s.Ops["settings"].(map[string]any)["rotate"] != float64(90) {
		t.Fatalf("v2 快照：%+v", s)
	}
	if lg := e.lastLog(u.FileID, "edit"); lg["version_no"] != float64(2) || lg["review_status"] != "unassigned" ||
		lg["review_round"] != float64(1) || lg["folder_path"] != "IE 项目/盒 1" || lg["folder"] != "盒 1" || lg["file_name"] != "u.tif" ||
		lg["batch_id"] != nil || lg["reviewer"] != nil {
		t.Fatalf("edit 日志：%v", lg)
	}
	if ev := stream.next(t); ev["type"] != "files.changed" || !hasIDs(ev["file_ids"], u.FileID) {
		t.Fatalf("事件：%v", ev)
	}

	// 再修一次（批量，带 batch_id）：base 仍是 v1，parent 是 v2；不查重（内容和别的文件相同也收）；旧版本号 409。
	// edit_ops 超过 4 KiB、不到 32 KiB 也收（M22-1：带处理记录 steps）。
	other := e.upload(e.box.ID, "other.tif")
	otherBytes := downloadSnapshot(t, e, other.FileID, 1)
	steps := strings.TrimSuffix(strings.Repeat(`{"type":"erase","status":"applied"},`, 600), ",")
	r3 := Decode[rescanResponse](editPage(e.scan, u.FileID, "2",
		`{"settings":{"rotate":180,"note":"\\u0000 \ud83d\ude00"},"steps":[`+steps+`],"batch_id":"b-1"}`, otherBytes, nil).Expect(201))
	if s := e.snapOf(r3.SnapshotID); r3.VersionNo != 3 || s.Key != prefix+"IE/"+u.FileID.String()+"/v3.tif" || s.Cover != nil ||
		!is(s.Base, u.SnapshotID) || !is(s.Parent, r2.SnapshotID) {
		t.Fatalf("v3：%+v %+v", r3, s)
	}
	if lg := e.lastLog(u.FileID, "edit"); lg["batch_id"] != "b-1" || lg["version_no"] != float64(3) {
		t.Fatalf("批量的 edit 日志：%v", lg)
	}
	editPage(e.scan, u.FileID, "2", editOps, e.pngPage("late"), nil).ExpectError(409, "conflict")

	// snapshots：每版的 base、parent、edit_ops、review（没审过 null）；batch 带 snapshot_type。
	ss := snapshotsOf(e.admin, u.FileID).Snapshots
	if len(ss) != 3 || ss[0].SnapshotType != "original" || ss[0].BaseSnapshotID != nil || ss[0].ParentSnapshotID != nil ||
		ss[0].EditOps != nil || ss[0].Review != nil || ss[1].SnapshotType != "edit" || !is(ss[1].BaseSnapshotID, u.SnapshotID) ||
		!is(ss[1].ParentSnapshotID, u.SnapshotID) || ss[1].EditOps["engine"] != "doclite-client/1" ||
		!is(ss[2].BaseSnapshotID, u.SnapshotID) || !is(ss[2].ParentSnapshotID, r2.SnapshotID) || ss[2].EditOps["batch_id"] != "b-1" ||
		len(ss[2].EditOps["steps"].([]any)) != 600 {
		t.Fatalf("snapshots：%+v", ss)
	}
	batch := Decode[struct {
		Items []struct {
			FileID       uuid.UUID `json:"file_id"`
			VersionNo    int       `json:"version_no"`
			SnapshotType string    `json:"snapshot_type"`
			Edited       bool      `json:"edited"`
		} `json:"items"`
	}](e.admin.Post("/api/files/batch", map[string]any{"file_ids": []uuid.UUID{u.FileID, other.FileID}}).Expect(200))
	if len(batch.Items) != 2 || batch.Items[0].SnapshotType != "edit" || batch.Items[0].VersionNo != 3 || !batch.Items[0].Edited ||
		batch.Items[1].SnapshotType != "original" || batch.Items[1].Edited {
		t.Fatalf("batch：%+v", batch.Items)
	}

	// 修过的页，原扫描件再上传（别的文件夹、别的名字）409 duplicate_content，details 指向它；预检同样。
	box2 := mkdir(e.admin, e.p.RootFolderID, "盒 2")
	orig := downloadSnapshot(t, e, u.FileID, 1)
	res := e.scan.Upload(box2.ID, "again.tif", orig, nil).ExpectError(409, "duplicate_content")
	if d := Decode[struct {
		Message string           `json:"message"`
		Details DuplicateDetails `json:"details"`
	}](res); d.Details.FileID != u.FileID || !strings.Contains(d.Message, "原图") {
		t.Fatalf("原扫描件再上传：%s", res.Body)
	}
	chk := Decode[struct {
		Duplicate *DuplicateDetails `json:"duplicate"`
	}](e.scan.Post("/api/folders/"+box2.ID.String()+"/files:check", map[string]any{"file_name": "again.tif",
		"sha256": shaHex(orig), "size": len(orig)}).Expect(200))
	if chk.Duplicate == nil || chk.Duplicate.FileID != u.FileID {
		t.Fatalf("预检：%+v", chk)
	}
	// 同一文件夹、同一个名字再传原扫描件：断网重试，200 返回已有文件（现在的版本），预检是"已入库"。
	if rr := Decode[ingestResponse](e.scan.Upload(e.box.ID, "u.tif", orig, nil).Expect(200)); rr.FileID != u.FileID ||
		rr.VersionNo != 3 || rr.SnapshotID != r3.SnapshotID || rr.Renamed {
		t.Fatalf("修过之后的断网重试：%+v", rr)
	}
	if c := Decode[struct {
		AlreadyUploaded bool   `json:"already_uploaded"`
		FinalName       string `json:"final_name"`
	}](e.scan.Post("/api/folders/"+e.box.ID.String()+"/files:check", map[string]any{"file_name": "u.tif",
		"sha256": shaHex(orig), "size": len(orig)}).Expect(200)); !c.AlreadyUploaded || c.FinalName != "u.tif" {
		t.Fatalf("修过之后的预检：%+v", c)
	}

	// 复制修过的页：新文件的 v1 是 copy、base 为空（自己就是原图），parent 是源文件当前版本。
	cp := Decode[struct {
		SnapshotID uuid.UUID `json:"snapshot_id"`
	}](e.admin.Post("/api/folder-files/"+u.FolderFileID.String()+"/copy", map[string]any{"folder_id": box2.ID}).Expect(201))
	if s := e.snapOf(cp.SnapshotID); s.Type != "copy" || s.Base != nil || !is(s.Parent, r3.SnapshotID) {
		t.Fatalf("复制修过的页：%+v", s)
	}
}

// DuplicateDetails 是 409 duplicate_content 的 details。
type DuplicateDetails struct {
	FileID     uuid.UUID `json:"file_id"`
	FolderPath string    `json:"folder_path"`
	FileName   string    `json:"file_name"`
}

// TestImageEditStates：requirements 5.12 的状态表——待审核、已通过不变，已驳回回去再审（轮次 +1、分回审核人；那人不能
// 再审 → 待分配、skipped_reviewer）；审核员修完直接通过；snapshots 的 review；重扫和自己当前版本的原图相同放行，
// 和别的文件当前版本的原图相同 409。
func TestImageEditStates(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "IS")

	// 待审核：不变，还是 rv1 的；用旧快照审 409 conflict；审核员自己修完直接通过。
	p := e.fileIn("pending", "p.tif")
	r := e.edited(e.rv1, p.FileID, "1", editOps)
	if r.ReviewStatus != "pending" || r.ReviewRound != 1 || r.ReviewerID == nil || *r.ReviewerID != e.rv1ID {
		t.Fatalf("待审核的：%+v", r)
	}
	review(e.rv1, p.FileID, map[string]any{"result": "approved", "snapshot_id": p.SnapshotID}).ExpectError(409, "conflict")
	review(e.rv1, p.FileID, map[string]any{"result": "approved", "snapshot_id": r.SnapshotID}).Expect(200)

	// 已通过：不变；snapshots 里 v1 带这次通过的结果，v2 没审过。
	a := e.fileIn("approved", "a.tif")
	if r := e.edited(e.mgr, a.FileID, "1", editOps); r.ReviewStatus != "approved" || r.ReviewRound != 1 || r.ReviewerID != nil {
		t.Fatalf("已通过的：%+v", r)
	}
	if st, _ := e.status(a.FileID); st != "approved" {
		t.Fatalf("已通过的修完：%s", st)
	}
	ss := snapshotsOf(e.scan, a.FileID).Snapshots
	if len(ss) != 2 || ss[0].Review == nil || ss[0].Review.Result != "approved" || ss[0].Review.ReviewerName != "rv1" ||
		ss[0].Review.ReviewerID != e.rv1ID.String() || ss[0].Review.ReviewedAt == "" || len(ss[0].Review.RejectReasons) != 0 ||
		ss[1].Review != nil {
		t.Fatalf("已通过的 snapshots：%+v", ss)
	}

	// 已驳回：和重扫一样回去再审（第 2 轮、分回 rv1），日志记审核人。
	j := e.fileIn("rejected", "j.tif")
	rj := e.edited(e.scan, j.FileID, "1", editOps)
	if rj.ReviewStatus != "pending" || rj.ReviewRound != 2 || rj.ReviewerID == nil || *rj.ReviewerID != e.rv1ID ||
		e.openReviewer(j.FileID) != e.rv1ID {
		t.Fatalf("已驳回的：%+v", rj)
	}
	if lg := e.lastLog(j.FileID, "edit"); lg["review_status"] != "pending" || lg["review_round"] != float64(2) || lg["reviewer"] != "rv1" {
		t.Fatalf("已驳回的 edit 日志：%v", lg)
	}
	if ss := snapshotsOf(e.scan, j.FileID).Snapshots; ss[0].Review == nil || ss[0].Review.Result != "rejected" ||
		len(ss[0].Review.RejectReasons) != 1 || ss[0].Review.RejectReasons[0] != "blur" || ss[1].Review != nil {
		t.Fatalf("已驳回的 snapshots：%+v", ss)
	}
	// 修完回去审核了，再重扫 409 invalid_state：details 带现在的审核状态和当前版本（客户端据此区分"上一次重扫已经成功"）。
	res := rescan(e.scan, j.FileID, "j.tif", e.pngPage("j-rs")).ExpectError(409, "invalid_state")
	if d := Decode[struct {
		Details struct {
			ReviewStatus string `json:"review_status"`
			VersionNo    int    `json:"version_no"`
			SnapshotType string `json:"snapshot_type"`
		} `json:"details"`
	}](res).Details; d.ReviewStatus != "pending" || d.VersionNo != 2 || d.SnapshotType != "edit" {
		t.Fatalf("重扫 invalid_state 的 details：%s", res.Body)
	}
	// 再驳回后重扫：和别的文件（a）当前版本的原图相同 409；和自己当前版本的原图（v1）相同放行；重扫件自己就是原图
	// （base 为空，参数清空）。
	reject(e.rv1, j.FileID).Expect(200)
	rescan(e.scan, j.FileID, "j.tif", downloadSnapshot(t, e, a.FileID, 1)).ExpectError(409, "duplicate_content")
	if r := Decode[rescanResponse](rescan(e.scan, j.FileID, "j.tif", downloadSnapshot(t, e, j.FileID, 1)).Expect(201)); r.VersionNo != 3 ||
		r.ReviewRound != 3 {
		t.Fatalf("重扫回原图：%+v", r)
	} else if s := e.snapOf(r.SnapshotID); s.Type != "rescan" || s.Base != nil || s.Ops != nil {
		t.Fatalf("修图后重扫的快照：%+v", s)
	}

	// 已驳回、驳回它的人不能再审（去掉 review 菜单）：恢复后待分配，日志记 skipped_reviewer。
	k := e.upload(e.box.ID, "k.tif")
	e.assign(e.rv2ID, k.FileID)
	e.edited(e.scan, k.FileID, "1", editOps)
	reject(e.rv2, k.FileID).Expect(200)
	e.admin.Put("/api/system/users/"+e.rv2ID.String()+"/roles", map[string]any{"role_ids": []uuid.UUID{e.RoleID("scanner")}}).Expect(200)
	rk := Decode[rescanResponse](restorePage(e.scan, k.FileID, k.SnapshotID, 2).Expect(201))
	if rk.VersionNo != 3 || rk.ReviewStatus != "unassigned" || rk.ReviewRound != 2 || rk.ReviewerID != nil {
		t.Fatalf("恢复已驳回的：%+v", rk)
	}
	if lg := e.lastLog(k.FileID, "restore"); lg["skipped_reviewer"] != "rv2" || lg["review_status"] != "unassigned" ||
		lg["from_version_no"] != float64(1) || lg["version_no"] != float64(3) {
		t.Fatalf("restore 日志：%v", lg)
	}
}

// TestImageRestore：恢复旧版本（复用对象、不复制；base、parent、edit_ops）；batch 的 edited 跟着内容走（上传后、恢复成原图
// 后 false，修图后、恢复成修图那一版后 true）；已是当前版本 409 invalid_state；版本号不对 409 conflict；不是这个文件的版本
// 404；参数 400；那一版的存储停用 409 storage_unavailable。
func TestImageRestore(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "IR")
	u := e.upload(e.box.ID, "u.tif")
	// batch 的 edited（内容和原图不一样才算修过，用户 2026-11-02）：上传后 false，修图后 true。
	if editedOf(e.scan, u.FileID) {
		t.Fatal("刚上传的页 edited 应该是 false")
	}
	r2 := e.edited(e.scan, u.FileID, "1", editOps)
	if !editedOf(e.scan, u.FileID) {
		t.Fatal("修图后 edited 应该是 true")
	}
	e.edited(e.scan, u.FileID, "2", `{"settings":{"rotate":270}}`)

	// 恢复 v2 → v4：对象、封面、sha 同 v2（不复制）；base 是 v2 的原图 v1，parent 是 v2；edit_ops 带 v2 的 settings。
	r4 := Decode[rescanResponse](restorePage(e.scan, u.FileID, r2.SnapshotID, 3).Expect(201))
	s2, s4 := e.snapOf(r2.SnapshotID), e.snapOf(r4.SnapshotID)
	if r4.VersionNo != 4 || r4.ReviewStatus != "unassigned" || r4.FileName != "u.tif" || s4.Type != "restore" || s4.Key != s2.Key ||
		!bytes.Equal(s4.SHA, s2.SHA) || s4.UploadName != nil || !is(s4.Base, u.SnapshotID) || !is(s4.Parent, r2.SnapshotID) ||
		s4.Ops["source_snapshot_id"] != r2.SnapshotID.String() || s4.Ops["source_version_no"] != float64(2) ||
		s4.Ops["settings"].(map[string]any)["rotate"] != float64(90) {
		t.Fatalf("恢复 v2：%+v %+v", r4, s4)
	}
	if !bytes.Equal(downloadSnapshot(t, e, u.FileID, 4), downloadSnapshot(t, e, u.FileID, 2)) {
		t.Fatal("v4 的原图和 v2 的不一样")
	}
	if lg := e.lastLog(u.FileID, "restore"); lg["from_version_no"] != float64(2) || lg["version_no"] != float64(4) {
		t.Fatalf("restore 日志：%v", lg)
	}
	if !editedOf(e.scan, u.FileID) {
		t.Fatal("恢复成修图那一版后 edited 应该是 true")
	}
	// 恢复原图 v1 → v5：base 是 v1 自己，edit_ops 没有 settings；内容就是原图，edited 是 false。
	r5 := Decode[rescanResponse](restorePage(e.scan, u.FileID, u.SnapshotID, 4).Expect(201))
	if s := e.snapOf(r5.SnapshotID); !is(s.Base, u.SnapshotID) || !is(s.Parent, u.SnapshotID) || s.Ops["settings"] != nil ||
		s.Ops["source_version_no"] != float64(1) || s.Key != e.snapOf(u.SnapshotID).Key {
		t.Fatalf("恢复 v1：%+v", s)
	}
	if editedOf(e.scan, u.FileID) {
		t.Fatal("恢复成原图后 edited 应该是 false")
	}

	// 错误：已是当前版本、版本号不对、别的文件的版本、缺参数。
	restorePage(e.scan, u.FileID, r5.SnapshotID, 5).ExpectError(409, "invalid_state")
	restorePage(e.scan, u.FileID, r2.SnapshotID, 4).ExpectError(409, "conflict")
	other := e.upload(e.box.ID, "other.tif")
	restorePage(e.scan, u.FileID, other.SnapshotID, 5).ExpectError(404, "not_found")
	restorePage(e.scan, uuid.New(), r2.SnapshotID, 5).ExpectError(404, "not_found")
	e.scan.Post("/api/files/"+u.FileID.String()+"/restore", map[string]any{"expected_version_no": 5}).ExpectError(400, "invalid_input")
	e.scan.Post("/api/files/"+u.FileID.String()+"/restore", map[string]any{"snapshot_id": r2.SnapshotID}).ExpectError(400, "invalid_input")

	// 那一版所在的存储已停用 409 storage_unavailable（直接改库：把 v2 挪到一个停用的存储）。
	old := uuid.New()
	e.Exec(`INSERT INTO storage_profiles (id, profile_name, endpoint, bucket, path_prefix, access_key, secret_key_enc, status)
SELECT $1, '旧存储', endpoint, bucket, path_prefix, access_key, secret_key_enc, 'disabled' FROM storage_profiles WHERE is_default`, old)
	e.Exec(`UPDATE file_snapshots SET storage_profile_id = $1 WHERE id = $2`, old, r2.SnapshotID)
	restorePage(e.scan, u.FileID, r2.SnapshotID, 5).ExpectError(409, "storage_unavailable")
	if n := QueryValue[int](e.Env, `SELECT count(*) FROM file_snapshots WHERE file_id = $1`, u.FileID); n != 5 {
		t.Fatalf("快照数：%d", n)
	}
}

// TestImageEditSealed：封存文件夹里、锁定的件里的页可以恢复、可以修，件上标"锁定后有新版本"。
func TestImageEditSealed(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "IL")
	c := &catalogEnv{Env: e.Env, t: t, pid: e.p.ID, rootID: e.p.CategoryRootID, folder: e.p.RootFolderID,
		adminID: e.UserID(AdminUsername), admin: e.admin}
	_, _, _, _, org := c.mkChain()
	fa := mkdir(e.admin, e.p.RootFolderID, "件 A").ID
	a := e.upload(fa, "a.tif")
	e.assign(e.rv1ID, a.FileID)
	approve(e.rv1, a.FileID).Expect(http.StatusOK)
	e.edited(e.scan, a.FileID, "1", editOps) // 归档前修过一次（v2），锁定时不算"锁定后"
	it := c.archiveOne(org.ID, fa, "")
	c.act(it.ID, "lock").Expect(http.StatusOK)
	type flagged struct {
		Status              string `json:"status"`
		NewVersionAfterLock bool   `json:"new_version_after_lock"`
	}
	item := func() flagged {
		return Decode[flagged](e.admin.Get("/api/archive-items/" + it.ID.String()).Expect(http.StatusOK))
	}
	if f := item(); f.Status != "locked" || f.NewVersionAfterLock {
		t.Fatalf("锁定后：%+v", f)
	}
	if r := Decode[rescanResponse](restorePage(e.scan, a.FileID, a.SnapshotID, 2).Expect(http.StatusCreated)); r.VersionNo != 3 ||
		r.ReviewStatus != "approved" {
		t.Fatalf("恢复锁定的件里的页：%+v", r)
	}
	if f := item(); !f.NewVersionAfterLock {
		t.Fatalf("恢复后没标锁定后有新版本：%+v", f)
	}
	if r := e.edited(e.scan, a.FileID, "3", editOps); r.VersionNo != 4 || r.ReviewStatus != "approved" {
		t.Fatalf("修锁定的件里的页：%+v", r)
	}
}

// TestImageEditBatchApprove：批量通过带 snapshot_ids（每页看到的版本）。和 file_ids 对不上 400；其中一页刚被修图，
// 用旧的 snapshot_ids 409 conflict（details.ids 是那几页），整批不做；给对的能通过；不带 snapshot_ids 照旧。
func TestImageEditBatchApprove(t *testing.T) {
	t.Parallel()
	e := newReviewEnv(t, "IB")
	x, y, z := e.fileIn("pending", "x.tif"), e.fileIn("pending", "y.tif"), e.fileIn("pending", "z.tif")
	approveMany := func(body map[string]any) *Response { return e.rv1.Post(e.url("/reviews:approve"), body) }
	ids := []uuid.UUID{x.FileID, y.FileID}

	approveMany(map[string]any{"file_ids": ids, "snapshot_ids": map[uuid.UUID]uuid.UUID{x.FileID: x.SnapshotID}}).
		ExpectError(400, "invalid_input")
	approveMany(map[string]any{"file_ids": ids, "snapshot_ids": map[uuid.UUID]uuid.UUID{x.FileID: x.SnapshotID,
		y.FileID: y.SnapshotID, z.FileID: z.SnapshotID}}).ExpectError(400, "invalid_input")

	ry := e.edited(e.scan, y.FileID, "1", editOps)
	res := approveMany(map[string]any{"file_ids": ids, "snapshot_ids": map[uuid.UUID]uuid.UUID{x.FileID: x.SnapshotID,
		y.FileID: y.SnapshotID}}).ExpectError(409, "conflict")
	if got := detailIDs(res); len(got) != 1 || got[0] != y.FileID {
		t.Fatalf("conflict 的 details.ids：%s", res.Body)
	}
	for _, f := range []uuid.UUID{x.FileID, y.FileID} {
		if st, _ := e.status(f); st != "pending" {
			t.Fatalf("整批不做，却有页变成了 %s", st)
		}
	}

	ok := Decode[struct {
		Approved int            `json:"approved"`
		Items    []reviewedFile `json:"items"`
	}](approveMany(map[string]any{"file_ids": ids, "snapshot_ids": map[uuid.UUID]uuid.UUID{x.FileID: x.SnapshotID,
		y.FileID: ry.SnapshotID}}).Expect(200))
	if ok.Approved != 2 || len(ok.Items) != 2 || ok.Items[1].FileID != y.FileID || ok.Items[1].SnapshotID != ry.SnapshotID ||
		ok.Items[1].VersionNo != 2 {
		t.Fatalf("带对的 snapshot_ids：%+v", ok)
	}
	approveMany(map[string]any{"file_ids": []uuid.UUID{z.FileID}}).Expect(200)
	if st, _ := e.status(z.FileID); st != "approved" {
		t.Fatalf("不带 snapshot_ids：%s", st)
	}
}
