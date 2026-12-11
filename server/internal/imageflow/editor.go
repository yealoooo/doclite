package imageflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/file"
	"doclite/server/internal/imageapi"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/review"
	"doclite/server/internal/storage"
)

// Editor 是服务端按操作列表生成修图（M30、M31：所有图像处理在服务端）：修图的正式生成（edit-ops）、项目里的页的"应用"
// （preview-ops，edit.go）、批量存成新文件（files:from-ops，tofolder.go）；文件夹自动处理（[Auto]）也用它取原图、收生成的图。
// 读这一页的当前版本（参数是合成的起点）和原图（[Editor.loadSource]），调图像接口 imageapi.Service 生成，生成的图收进上传的临时文件
// （[Editor.receiveProcessed]），存法各自不同。
type Editor struct {
	pool     *pgxpool.Pool
	storage  *storage.Service
	files    *file.Service
	reviews  *review.Service
	imageAPI *imageapi.Service
	tmpDir   string
	log      *slog.Logger
}

// EditorDeps 是 [NewEditor] 要的各模块。
type EditorDeps struct {
	Pool     *pgxpool.Pool
	Storage  *storage.Service
	Files    *file.Service
	Reviews  *review.Service
	ImageAPI *imageapi.Service
	// TmpDir 是 TMP_DIR：原图取到 TmpDir/imageflow 下（[TmpDir]），用完就删（执行器启动时清上次留下的）。
	TmpDir string
	Log    *slog.Logger
}

// NewEditor 建 Editor。
func NewEditor(d EditorDeps) *Editor {
	return &Editor{pool: d.Pool, storage: d.Storage, files: d.Files, reviews: d.Reviews, imageAPI: d.ImageAPI,
		tmpDir: TmpDir(d.TmpDir), log: d.Log}
}

// TmpDir 是处理流程、服务端生成修图取原图的临时目录：TMP_DIR 下的 imageflow/。
func TmpDir(base string) string { return filepath.Join(base, "imageflow") }

// source 是按操作生成的起点：这一页的当前版本、它的参数（has：有参数；原图、重扫、复制没有）和原图（取到临时文件 path，调用方删）。
type source struct {
	cur      *file.Snapshot
	settings imageedit.Settings
	has      bool
	path     string
}

// loadSource 读 fileID 的当前版本和它的原图（取到临时文件）。文件没有快照 404；当前版本的参数读不了 409（[settingsOf]）；
// 原图的快照行找不到是内部错误（500：base_snapshot_id 有外键，到这里是库里的数据不一致，不是请求的问题）。
func (e *Editor) loadSource(ctx context.Context, fileID uuid.UUID) (*source, error) {
	cur, err := file.Current(ctx, e.pool, fileID)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, httpx.NotFound("文件不存在")
	}
	st, has, err := settingsOf(cur.EditOps)
	if err != nil {
		return nil, err
	}
	orig, err := file.SnapshotOf(ctx, e.pool, fileID, cur.OriginalID())
	if err != nil {
		return nil, err
	}
	if orig == nil {
		return nil, fmt.Errorf("找不到文件 %s 当前版本的原图 %s（内部错误）", fileID, cur.OriginalID())
	}
	path, err := e.fetchObject(ctx, orig.StorageProfileID, orig.StorageKey)
	if err != nil {
		return nil, err
	}
	return &source{cur: cur, settings: st, has: has, path: path}, nil
}

// settingsOf 是一版的修图参数（edit_ops.settings；原图、重扫、复制没有，是空的）。edit_ops 不是 JSON、参数这个服务端不认识
// （更新的引擎写的）都是 409 invalid_state：先升级服务器再修。
func settingsOf(raw []byte) (st imageedit.Settings, has bool, err error) {
	unreadable := func(err error) error {
		return httpx.NewError(http.StatusConflict, httpx.CodeInvalidState, "这一页现在的参数这个服务器读不了（"+err.Error()+"），请先升级服务器")
	}
	var ops struct {
		Settings json.RawMessage `json:"settings"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ops); err != nil {
			return imageedit.Settings{}, false, unreadable(err)
		}
	}
	if len(ops.Settings) == 0 || string(ops.Settings) == "null" {
		return imageedit.Settings{}, false, nil
	}
	if st, err = imageedit.ParseSettings(ops.Settings); err != nil {
		return imageedit.Settings{}, false, unreadable(err)
	}
	return st, true, nil
}

// fetchObject 把存储 profile 上的对象 key 取到临时文件，返回路径（调用方删）。
func (e *Editor) fetchObject(ctx context.Context, profile uuid.UUID, key string) (string, error) {
	if err := os.MkdirAll(e.tmpDir, 0o755); err != nil {
		return "", fmt.Errorf("建处理流程的临时目录：%w", err)
	}
	rc, err := e.openObject(ctx, profile, key)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	f, err := os.CreateTemp(e.tmpDir, "orig-*")
	if err != nil {
		return "", fmt.Errorf("建临时文件：%w", err)
	}
	_, err = io.Copy(f, rc)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("从存储取原图：%w", err)
	}
	return f.Name(), nil
}

// openObject 打开存储 profile 上的对象 key（调用方关）。
func (e *Editor) openObject(ctx context.Context, profile uuid.UUID, key string) (io.ReadCloser, error) {
	c, err := e.storage.Client(ctx, profile)
	if err != nil {
		return nil, err
	}
	return c.Get(ctx, key)
}

// receiveProcessed 在 Process 的 deliver 里（p 只在这期间有效）把生成的图收进上传的临时文件（file.Service.ReceiveImage，读文件头），
// 封面合规就带上；封面没生成、不合规只记日志（存成没有封面的版本）。logArgs 是日志里说明是哪一页的键值。调用方用完 Close。
func (e *Editor) receiveProcessed(p *imageops.Processed, logArgs ...any) (*file.Upload, error) {
	u, err := e.files.ReceiveImage(bytes.NewReader(p.Data))
	if err != nil {
		return nil, err
	}
	switch {
	case p.CoverErr != nil:
		e.log.Warn("服务端生成：封面没生成，存成没有封面的", append(logArgs, "error", p.CoverErr)...)
	case p.Cover != nil:
		if err := file.ValidateCover(p.Cover, u.Info); err != nil {
			e.log.Warn("服务端生成：生成的封面不合规，存成没有封面的", append(logArgs, "error", err)...)
		} else {
			u.Cover = p.Cover
		}
	}
	return u, nil
}
