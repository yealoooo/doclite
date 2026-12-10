package apitest

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

type editOpsOutcome struct {
	Changed bool `json:"changed"`
	Version *struct {
		VersionNo int `json:"version_no"`
	} `json:"version"`
	Image *struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Format string `json:"format"`
	} `json:"image"`
	Cover   string          `json:"cover"`
	EditOps json.RawMessage `json:"edit_ops"`
	Results []struct {
		Status string `json:"status"`
	} `json:"results"`
}

// TestEditOps：修图的正式生成在服务端（M30-1）。扫描员发操作列表 → 201 新版本（参数、处理记录是服务端在当前版本的参数上合成的，
// 带封面）；接着在新版本上再做；参数没变 200 不存；版本不对 409；操作不对 400；一键处理带背景平滑的强度。
func TestEditOps(t *testing.T) {
	t.Parallel()
	e, _, _ := newAutoEnv(t, "EOP")
	fid := e.uploadScan(e.box.ID, "p1.jpg").FileID
	post := func(expected int, ops string) *Response {
		return e.scan.Post("/api/files/"+fid.String()+"/edit-ops", map[string]any{"expected_version_no": expected, "ops": json.RawMessage(ops)})
	}
	setting := func(v int, key string) string {
		return QueryValue[string](e.Env, `SELECT coalesce(edit_ops->'settings'->>$3, '') FROM file_snapshots WHERE file_id = $1 AND version_no = $2`, fid, v, key)
	}

	out := Decode[editOpsOutcome](post(1, `[{"type":"rotate","by":90}]`).Expect(http.StatusCreated))
	if !out.Changed || out.Version == nil || out.Version.VersionNo != 2 || out.Image == nil || out.Image.Width != 1754 ||
		out.Image.Height != 1240 || out.Cover != "generated" {
		t.Fatalf("右转：%+v %+v", out, out.Image)
	}
	if setting(2, "rotate") != "90" || QueryValue[string](e.Env, `SELECT edit_ops->'steps'->0->>'type' FROM file_snapshots
WHERE file_id = $1 AND version_no = 2`, fid) != "rotate" {
		t.Fatal("v2 的参数、处理记录不对")
	}
	Decode[editOpsOutcome](post(2, `[{"type":"rotate","by":90}]`).Expect(http.StatusCreated))
	if setting(3, "rotate") != "180" {
		t.Fatalf("在 v2 的参数上再右转应是 180：%s", setting(3, "rotate"))
	}
	if same := Decode[editOpsOutcome](post(3, `[]`).Expect(http.StatusOK)); same.Changed || same.Version != nil {
		t.Fatalf("参数没变不该存：%+v", same)
	}
	post(1, `[{"type":"rotate","by":90}]`).ExpectError(http.StatusConflict, "conflict")
	post(3, `[{"type":"nope"}]`).ExpectError(http.StatusBadRequest, "invalid_input")
	e.scan.Post("/api/files/"+uuid.NewString()+"/edit-ops", map[string]any{"expected_version_no": 1, "ops": json.RawMessage(`[]`)}).
		ExpectError(http.StatusNotFound, "not_found")

	doc := Decode[editOpsOutcome](e.scan.Post("/api/files/"+fid.String()+"/edit-ops", map[string]any{"expected_version_no": 3,
		"ops": json.RawMessage(`[{"type":"doc","flatten":40}]`), "batch_id": "b-1"}).Expect(http.StatusCreated))
	if len(doc.Results) != 1 || doc.Results[0].Status != "applied" ||
		QueryValue[string](e.Env, `SELECT edit_ops->>'batch_id' FROM file_snapshots WHERE file_id = $1 AND version_no = 4`, fid) != "b-1" {
		t.Fatalf("批量带的 batch_id、results：%+v", doc.Results)
	}
	if doc.Version.VersionNo != 4 || setting(4, "edge") != "true" || setting(4, "flatten") != "40" {
		t.Fatalf("一键处理：%+v edge=%s flatten=%s", doc, setting(4, "edge"), setting(4, "flatten"))
	}
}

type folderOpsOutcome struct {
	Created bool `json:"created"`
	Copied  bool `json:"copied"`
	File    *struct {
		FileID   uuid.UUID `json:"file_id"`
		FileName string    `json:"file_name"`
	} `json:"file"`
}

// TestToFolder：批量存成新文件在服务端生成（M30-3）。右转存进另一个文件夹 → 201 新文件（名字换成输出格式的扩展名），来源不动；再发一次
// → 同名同内容已经在这个文件夹里 200；没有有效操作 → 原样用当前版本（内容和来源一样，查重 409 duplicate_content）；来源不在 404。
func TestToFolder(t *testing.T) {
	t.Parallel()
	e, _, _ := newAutoEnv(t, "TOF")
	src := e.uploadScan(e.box.ID, "p1.jpg").FileID
	out := mkdir(e.admin, e.p.RootFolderID, "盒 2")
	post := func(ops string) *Response {
		return e.scan.Post("/api/folders/"+out.ID.String()+"/files:from-ops",
			map[string]any{"source_file_id": src, "file_name": "p1.jpg", "ops": json.RawMessage(ops)})
	}
	first := Decode[folderOpsOutcome](post(`[{"type":"rotate","by":90}]`).Expect(http.StatusCreated))
	if !first.Created || first.Copied || first.File == nil || first.File.FileName != "p1.jpg" || first.File.FileID == src {
		t.Fatalf("存成新文件：%+v %+v", first, first.File)
	}
	if QueryValue[int](e.Env, `SELECT max(version_no) FROM file_snapshots WHERE file_id = $1`, src) != 1 {
		t.Fatal("来源不该动")
	}
	if again := Decode[folderOpsOutcome](post(`[{"type":"rotate","by":90}]`).Expect(http.StatusOK)); again.Created || again.File.FileID != first.File.FileID {
		t.Fatalf("同名同内容已经在这个文件夹里：%+v", again)
	}
	post(`[]`).ExpectError(http.StatusConflict, "duplicate_content")
	e.scan.Post("/api/folders/"+out.ID.String()+"/files:from-ops", map[string]any{"source_file_id": uuid.New(), "file_name": "x.jpg",
		"ops": json.RawMessage(`[]`)}).ExpectError(http.StatusNotFound, "not_found")
}

type previewOutcome struct {
	VersionNo     *int    `json:"version_no"`
	SnapshotID    *string `json:"snapshot_id"`
	Changed       bool    `json:"changed"`
	SettingsAfter struct {
		Rotate int  `json:"rotate"`
		Edge   bool `json:"edge"`
	} `json:"settings_after"`
	Results []struct {
		Status string `json:"status"`
		Parts  []struct {
			Name string `json:"name"`
		} `json:"parts"`
	} `json:"results"`
	Preview struct {
		Width      int `json:"width"`
		Height     int `json:"height"`
		FullWidth  int `json:"full_width"`
		FullHeight int `json:"full_height"`
	} `json:"preview"`
}

// mixedParts 拆 multipart/mixed 的响应：第一段 JSON 解进 v，返回第二段（图）。
func mixedParts(t *testing.T, r *Response, v any) []byte {
	t.Helper()
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("Content-Type：%v", err)
	}
	mr := multipart.NewReader(bytes.NewReader(r.Body), params["boundary"])
	var parts [][]byte
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		parts = append(parts, b)
	}
	if len(parts) != 2 || json.Unmarshal(parts[0], v) != nil {
		t.Fatalf("响应应是 JSON + 图两段：%d 段", len(parts))
	}
	return parts[1]
}

// TestPreviewOps："应用"在服务端（M31-2）：项目里的页按 id、本机图片随请求传图，在缩小图上合成、生成预览，不存（版本不变）；结果同客户端的
// OpsPreview，图是 JPEG；before_crop 返回裁之前的整页；一键处理的结果带 parts。
func TestPreviewOps(t *testing.T) {
	t.Parallel()
	e, _, _ := newAutoEnv(t, "PRV")
	fid := e.uploadScan(e.box.ID, "p1.jpg").FileID
	var out previewOutcome
	img := mixedParts(t, e.scan.Post("/api/files/"+fid.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[{"type":"rotate","by":90}]`)}).
		Expect(http.StatusOK), &out)
	if !out.Changed || out.VersionNo == nil || *out.VersionNo != 1 || out.SettingsAfter.Rotate != 90 || out.Preview.Width <= out.Preview.Height ||
		len(img) < 1000 || img[0] != 0xFF || img[1] != 0xD8 {
		t.Fatalf("右转的预览：%+v（图 %d 字节）", out, len(img))
	}
	if QueryValue[int](e.Env, `SELECT max(version_no) FROM file_snapshots WHERE file_id = $1`, fid) != 1 {
		t.Fatal("应用不该存版本")
	}
	out = previewOutcome{}
	mixedParts(t, e.scan.Post("/api/files/"+fid.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[{"type":"doc","skip":["crop"]}]`),
		"before_crop": true}).Expect(http.StatusOK), &out)
	if !out.SettingsAfter.Edge || len(out.Results) != 1 || len(out.Results[0].Parts) == 0 || out.Preview.FullWidth == 0 {
		t.Fatalf("一键处理的预览：%+v", out)
	}
	e.scan.Post("/api/files/"+fid.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[{"type":"nope"}]`)}).
		ExpectError(http.StatusBadRequest, "invalid_input")

	// 看某个版本本来的样子：snapshot_id、ops 为 []；带操作 400，别的文件的版本 404。
	sid := *out.SnapshotID
	out = previewOutcome{}
	mixedParts(t, e.scan.Post("/api/files/"+fid.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[]`), "snapshot_id": sid}).
		Expect(http.StatusOK), &out)
	if out.Changed || *out.SnapshotID != sid || out.Preview.Width == 0 {
		t.Fatalf("看版本：%+v", out)
	}
	e.scan.Post("/api/files/"+fid.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[{"type":"grayscale"}]`), "snapshot_id": sid}).
		ExpectError(http.StatusBadRequest, "invalid_input")
	other := e.uploadScan(e.box.ID, "p2.jpg").FileID
	e.scan.Post("/api/files/"+other.String()+"/preview-ops", map[string]any{"ops": json.RawMessage(`[]`), "snapshot_id": sid}).
		ExpectError(http.StatusNotFound, "not_found")

	// 本机图片：图随请求传。
	body, ct := multipartBody(t, textPart("ops", `[{"type":"rotate","by":270}]`), filePart("image", sampleBytes(t, "scans/scan-stamp.jpg")))
	out = previewOutcome{}
	mixedParts(t, e.scan.PostRaw("/api/imaging/preview", ct, body).Expect(http.StatusOK), &out)
	if out.VersionNo != nil || out.SettingsAfter.Rotate != 270 || !out.Changed {
		t.Fatalf("本机图片的预览：%+v", out)
	}
}
