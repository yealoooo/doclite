package imageflow

// 批量存成新文件也在服务端生成（M30-3，用户 2026-12-11："实际处理在服务端"）：/image 的批量去向是项目里的文件夹时，客户端按来源的顺序一页
// 一页发过来，这里读这一页的当前版本（参数是合成的起点）和原图，按操作合成、生成，当新文件经上传同一条路（file.Service.Ingest：文件名规则、
// 内容查重、同名同内容已经在这个文件夹里算传过）放进文件夹。没有有效操作（合成后参数和当前版本一样）时不生成：原样用当前版本的文件和
// 封面（M26-1 的"没处理的页原样拷贝"）。
//
//	POST /api/folders/{id}/files:from-ops {source_file_id, file_name, ops} → 201（新文件）/ 200（同名同内容已经在这个文件夹里）
//	     {created, copied, file（同上传的响应）, edit_ops, results, elapsed_ms}
//
// file_name 是来源的文件名，新文件名是它去掉扩展名、加上输出格式的扩展名（去掉后是空的用整个名字）。错误：菜单 403（同上传：scan、files）
// → 项目 404 / 403 → 参数 400 → 来源不在（或不在这个项目）404 → 上传的错（内容重复 409 duplicate_content、文件夹已封存 409 folder_archived、
// 文件名不合规 400……）→ 图像接口的错（同 edit-ops）。

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/auth"
	"doclite/server/internal/file"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/platform/httpx"
)

// FolderInput 是 POST /api/folders/{id}/files:from-ops 的请求。
type FolderInput struct {
	SourceFileID uuid.UUID       `json:"source_file_id"`
	FileName     string          `json:"file_name"`
	Ops          json.RawMessage `json:"ops"`
}

// FolderOutcome 是存成新文件的结果。Copied：没有有效操作，原样用了当前版本的文件。
type FolderOutcome struct {
	Created   bool                 `json:"created"`
	Copied    bool                 `json:"copied"`
	File      *file.IngestResponse `json:"file"`
	EditOps   json.RawMessage      `json:"edit_ops"`
	Results   []imageops.Result    `json:"results"`
	ElapsedMS int64                `json:"elapsed_ms"`
}

// outputName 是存成新文件时的文件名（同客户端 editbatch 的）：原文件名去掉扩展名，加上输出格式的扩展名。
func outputName(name, ext string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == "" {
		stem = name
	}
	return stem + "." + ext
}

// ToFolder 在服务端按操作列表生成一页、存成 folderID 里的新文件（见文件开头；项目授权已经查过，projectID 是文件夹的项目）。
func (a *Auto) ToFolder(ctx context.Context, userID, projectID, folderID uuid.UUID, in FolderInput) (*FolderOutcome, error) {
	started := time.Now()
	ops, err := imageops.Parse(in.Ops)
	if err != nil {
		return nil, httpx.InvalidField("ops", "%s", err.Error())
	}
	if strings.TrimSpace(in.FileName) == "" {
		return nil, httpx.InvalidField("file_name", "file_name 是来源的文件名，不能是空的")
	}
	if pid, err := a.files.ProjectOfFile(ctx, in.SourceFileID); err != nil || pid != projectID {
		return nil, httpx.NotFound("来源文件不存在")
	}
	cur, err := file.Current(ctx, a.pool, in.SourceFileID)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, httpx.NotFound("来源文件不存在")
	}
	before, _, err := settingsOf(cur.EditOps)
	if err != nil {
		return nil, err
	}
	orig, err := file.SnapshotOf(ctx, a.pool, in.SourceFileID, cur.OriginalID())
	if err != nil {
		return nil, err
	}
	if orig == nil {
		return nil, httpx.NotFound("来源文件没有原图")
	}
	path, err := a.fetchObject(ctx, orig.StorageProfileID, orig.StorageKey)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(ctx, editTimeout)
	defer cancel()
	out := &FolderOutcome{}
	var upload *file.Upload
	defer func() { upload.Close() }()
	err = a.imageAPI.Process(ctx, path, before, ops, imageapi.ProcessOptions{Wait: true, Cover: true},
		func(p *imageops.Processed) error {
			_ = os.Remove(path)
			raw, err := imageedit.EditOps(p.Settings, imageops.Steps(ops, p.Results), "")
			if err != nil {
				return err
			}
			out.EditOps, out.Results = raw, p.Results
			if imageedit.Same(before, p.Settings) {
				out.Copied = true
				return nil
			}
			u, err := a.files.ReceiveImage(bytes.NewReader(p.Data))
			if err != nil {
				return err
			}
			upload = u
			if p.Cover != nil && file.ValidateCover(p.Cover, u.Info) == nil {
				u.Cover = p.Cover
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	if out.Copied {
		if upload, err = a.currentFile(ctx, cur); err != nil {
			return nil, err
		}
	}
	upload.FileName = outputName(in.FileName, upload.Info.Format.Ext())
	res, created, err := a.files.Ingest(ctx, projectID, folderID, userID, upload)
	if err != nil {
		return nil, err
	}
	out.Created, out.File = created, res
	out.ElapsedMS = time.Since(started).Milliseconds()
	return out, nil
}

// currentFile 是一版原样的文件（没有有效操作时存成新文件用）：图从存储读进上传的临时文件（读文件头），有封面时带上它的封面。
func (a *Auto) currentFile(ctx context.Context, s *file.Snapshot) (*file.Upload, error) {
	path, err := a.fetchObject(ctx, s.StorageProfileID, s.StorageKey)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	u, err := a.files.ReceiveImage(f)
	if err != nil {
		return nil, err
	}
	if s.CoverKey != nil {
		if cover, err := a.readObject(ctx, s.StorageProfileID, *s.CoverKey); err == nil && file.ValidateCover(cover, u.Info) == nil {
			u.Cover = cover
		}
	}
	return u, nil
}

// readObject 把存储上的一个小对象（封面）读进内存。
func (a *Auto) readObject(ctx context.Context, profile uuid.UUID, key string) ([]byte, error) {
	c, err := a.storage.Client(ctx, profile)
	if err != nil {
		return nil, err
	}
	rc, err := c.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 4<<20))
}

func (h *EditHandler) toFolder(w http.ResponseWriter, r *http.Request) error {
	folderID, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in FolderInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		return err
	}
	ctx := context.WithoutCancel(r.Context())
	out, err := h.auto.ToFolder(ctx, auth.Current(ctx).UserID, auth.ProjectID(ctx), folderID, in)
	if err != nil {
		return imageapi.HTTPError(w, r, err)
	}
	status := http.StatusOK
	if out.Created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
	return nil
}
