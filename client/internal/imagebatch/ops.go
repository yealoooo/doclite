package imagebatch

// M17：用操作列表开的批（BRIDGE.md"图像处理的操作（能力 imageops）"）：来源可以是本机图片，去向可以是原位置（同
// imageedit_batch_start，只是每页的参数由 imageops.Compose 合成）、当新文件传到一个文件夹、写到本机文件夹。后两种不存盘、
// 不能撤销。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"doclite/client/internal/imageedit"
	"doclite/client/internal/imageops"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
)

// Source 是一批里的一页的来源：项目里的页（FileID；Name 是它的文件名，存成新文件时用），或本机图片（LocalID 是壳给的编号，
// LocalPath、Name 由壳按编号查出）。
type Source struct {
	FileID    string
	LocalID   string
	LocalPath string
	Name      string
}

// OpsStart 是 imageops_batch_start 的参数（本机图片、输出文件夹已经由壳换成路径）。
type OpsStart struct {
	// ProjectID 是当前项目；去向是 local 时可以为空。
	ProjectID string
	Label     string
	Sources   []Source
	Ops       []imageops.Op
	// Current 是 Sources 里的下标：带【手动】的操作只对它生效；nil 时所有页都跳过这些操作。
	Current *int
	Dest    Dest
}

// StartOps 开始一批（imageops_batch_start）：核对参数、在后台按顺序处理，立即返回。和 [Executor.Start] 共用一个执行器
// （同一时间只跑一批）。
func (e *Executor) StartOps(in OpsStart) (*Status, error) {
	pid := strings.ToLower(in.ProjectID)
	if _, err := uuid.Parse(pid); err != nil && !(pid == "" && in.Dest.Type == DestLocal) {
		return nil, proxy.InvalidRequest("projectId 不是项目 id")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Label)); n < 1 || n > 200 {
		return nil, proxy.InvalidRequest("label 要有 1–200 个字")
	}
	if len(in.Sources) < 1 || len(in.Sources) > MaxPages {
		return nil, proxy.InvalidRequest("一批要有 1–2000 页")
	}
	if len(in.Ops) > imageops.MaxOps {
		return nil, bridgeErr(imageops.CodeInvalidOps, "操作太多")
	}
	if in.Current != nil && (*in.Current < 0 || *in.Current >= len(in.Sources)) {
		return nil, proxy.InvalidRequest("current 要是 sources 里的下标")
	}
	dest := in.Dest
	switch dest.Type {
	case DestInplace:
		dest = Dest{Type: DestInplace}
	case DestFolder:
		fid := strings.ToLower(dest.FolderID)
		if _, err := uuid.Parse(fid); err != nil {
			return nil, proxy.InvalidRequest("folderId 不是文件夹 id")
		}
		dest = Dest{Type: DestFolder, FolderID: fid}
	case DestLocal:
		if dest.Path == "" {
			return nil, bridgeErr(CodeNotFound, "没有选输出文件夹")
		}
		dest = Dest{Type: DestLocal, Path: dest.Path}
	default:
		return nil, proxy.InvalidRequest("dest.type 只能是 inplace、folder、local")
	}
	seen := map[string]bool{}
	pages := make([]*Page, 0, len(in.Sources))
	now := nowMS()
	for _, src := range in.Sources {
		p := &Page{State: PagePending, UpdatedAt: now}
		key := ""
		switch {
		case src.LocalID != "":
			if dest.Type == DestInplace {
				return nil, bridgeErr(CodeInvalidDest, "本机图片不能保存到原位置")
			}
			if src.LocalPath == "" {
				return nil, bridgeErr(CodeNotFound, "没有这张本机图片（要重新选）")
			}
			key, p.LocalID, p.localPath = "local/"+src.LocalID, str(src.LocalID), src.LocalPath
		default:
			if dest.Type == DestLocal {
				return nil, bridgeErr(CodeInvalidDest, "项目里的页不能写到本机文件夹")
			}
			fid := strings.ToLower(src.FileID)
			if _, err := uuid.Parse(fid); err != nil {
				return nil, proxy.InvalidRequest("sources 里有不是文件 id 的")
			}
			key, p.FileID = fid, fid
		}
		if seen[key] {
			return nil, proxy.InvalidRequest("sources 里有重复的")
		}
		seen[key] = true
		if n := utf8.RuneCountInString(src.Name); n > 255 || (n == 0 && dest.Type != DestInplace) {
			return nil, proxy.InvalidRequest("sources 里的 name 要有 1–255 个字")
		}
		if src.Name != "" {
			p.Name = str(src.Name)
		}
		pages = append(pages, p)
	}
	ops := in.Ops
	if ops == nil {
		ops = []imageops.Op{}
	}
	return e.startBatch(&Batch{ProjectID: pid, Label: in.Label, Dest: dest, OpList: ops, Current: in.Current, Pages: pages})
}

// deliverFolder 把生成的图当新文件传进去向的文件夹（走普通上传的接口，不进上传队列）：先预检（内容重复、已经传过 →
// skipped duplicate），再上传。文件名是原文件名换成输出格式的扩展名；不合规的名字由 server 拒绝（failed，带它的 code）。
func (e *Executor) deliverFolder(j pageJob, p *imageedit.Product, cover []byte) outcome {
	name := imageops.OutputName(j.name, p.Output.Format.Ext())
	sum := sha256.Sum256(p.Data)
	sha := hex.EncodeToString(sum[:])
	st := p.Settings
	ctx, cancel := context.WithTimeout(e.ctx, requestTimeout)
	chk, err := e.cfg.API.Check(ctx, j.server, j.dest.FolderID, name, sha, int64(len(p.Data)))
	cancel()
	if err != nil {
		return e.destFailed(err)
	}
	if chk.Duplicate != nil || chk.AlreadyUploaded {
		return skipped(ReasonDuplicate)
	}
	ing, err := e.cfg.API.UploadData(e.ctx, j.server, j.dest.FolderID, name, sha, cover, p.Data)
	// 先看上传成功没有：server 收下了就是做完了，哪怕同时在退出。
	if err == nil {
		if ing.FileID == "" {
			return failed("invalid_response", "服务器的响应里没有新文件")
		}
		return outcome{state: PageDone, settings: &st, output: &Output{FileID: &ing.FileID}}
	}
	var ae *upload.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "duplicate_content" {
		return skipped(ReasonDuplicate)
	}
	return e.destFailed(err)
}

// destFailed 把预检、上传新文件的错误换成结果：同 requestFailed，只是 404（目标文件夹不在了）算失败，不是"文件已删除"。
func (e *Executor) destFailed(err error) outcome {
	var ae *upload.APIError
	if e.ctx.Err() == nil && errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return failed(ae.Code, ae.Message)
	}
	return e.requestFailed(err)
}

// deliverLocal 把生成的图写进本机的输出文件夹：文件名是原文件名换成输出格式的扩展名，已有同名的写成"名字 (1).ext"……，
// 不覆盖任何已有文件；先写临时文件再改名。找名字、改名一次一个（同一批里两页同名时不互相覆盖）。
func (e *Executor) deliverLocal(j pageJob, p *imageedit.Product) outcome {
	dir := j.dest.Path
	fail := func(err error) outcome {
		e.cfg.Log.Warn("批量修图：写本机文件失败", "dir", dir, "err", err)
		return failed("io", "写不了选的本机文件夹（文件夹不在了、没有权限或磁盘满了）")
	}
	tmp, err := os.CreateTemp(dir, ".doclite-*.tmp")
	if err != nil {
		return fail(err)
	}
	_, err = tmp.Write(p.Data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fail(err)
	}
	e.localMu.Lock()
	name := imageops.FreeName(imageops.OutputName(j.name, p.Output.Format.Ext()), func(n string) bool {
		_, err := os.Lstat(filepath.Join(dir, n))
		return err == nil
	})
	path := filepath.Join(dir, name)
	err = os.Rename(tmp.Name(), path)
	e.localMu.Unlock()
	if err != nil {
		_ = os.Remove(tmp.Name())
		return fail(err)
	}
	st := p.Settings
	return outcome{state: PageDone, settings: &st, output: &Output{Path: &path}}
}
