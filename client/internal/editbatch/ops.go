package editbatch

// 用操作列表开的批（BRIDGE.md"图像处理的操作（能力 imageops）"）：来源可以是本机图片，去向可以是原位置（每页一个 edit
// 新版本）、当新文件传到一个文件夹、写到本机文件夹。后两种不存盘、不能撤销。本机图片的处理、交付在这里（serverLocal），项目里的页
// 在 page.go。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"doclite/client/internal/bridge"
	"doclite/client/internal/serverapi"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
)

// Source 是一批里的一页的来源：项目里的页（FileID；Name 是它的文件名，存成新文件时用），或本机图片（LocalID 是壳给的编号，
// LocalPath、Name 由壳按编号查出）。
type Source struct {
	FileID    bridge.ID
	LocalID   string
	LocalPath string
	Name      string
}

// StartRequest 是 imageops_batch_start 的参数（本机图片、输出文件夹已经由壳换成路径）。
type StartRequest struct {
	// ProjectID 是当前项目；去向是 local 时可以为空。
	ProjectID bridge.ID
	Label     string
	Sources   []Source
	Ops       []imageops.Op
	// Current 是 Sources 里的下标：带【手动】的操作只对它生效；nil 时所有页都跳过这些操作。
	Current *int
	Dest    DestInput
}

// DestInput 是开始一批时给的去向（核对过后记成 [Dest]）。
type DestInput struct {
	Type     string
	FolderID bridge.ID
	// Path 是本机的输出文件夹（壳已经按编号换成了路径）。
	Path string
}

// Start 开始一批（imageops_batch_start）：核对参数、在后台按顺序处理，立即返回。同一时间只跑一批。
func (e *Executor) Start(in StartRequest) (*Status, error) {
	if !in.ProjectID.Valid() && !(in.ProjectID.Empty() && in.Dest.Type == DestLocal) {
		return nil, bridge.InvalidRequest("projectId 不是项目 id")
	}
	pid := in.ProjectID.String()
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Label)); n < 1 || n > 200 {
		return nil, bridge.InvalidRequest("label 要有 1–200 个字")
	}
	if len(in.Sources) < 1 || len(in.Sources) > maxPages {
		return nil, bridge.InvalidRequest(fmt.Sprintf("一批要有 1–%d 页", maxPages))
	}
	if len(in.Ops) > imageops.MaxOps {
		return nil, bridge.Invalid(imageops.CodeInvalidOps, "操作太多")
	}
	if in.Current != nil && (*in.Current < 0 || *in.Current >= len(in.Sources)) {
		return nil, bridge.InvalidRequest("current 要是 sources 里的下标")
	}
	dest, err := checkDest(in.Dest)
	if err != nil {
		return nil, err
	}
	pages, err := sourcePages(in.Sources, dest)
	if err != nil {
		return nil, err
	}
	ops := in.Ops
	if ops == nil {
		ops = []imageops.Op{}
	}
	st, err := e.startBatch(&Batch{ProjectID: pid, Label: in.Label, Dest: dest, OpList: ops, Current: in.Current, Pages: pages},
		func() {
			if dest.Type == DestLocal {
				cleanLocalTmp(dest.Path)
			}
		})
	return st, err
}

// checkDest 核对去向 in，记成 [Dest]。
func checkDest(in DestInput) (Dest, error) {
	switch in.Type {
	case DestInplace:
		return Dest{Type: DestInplace}, nil
	case DestFolder:
		if !in.FolderID.Valid() {
			return Dest{}, bridge.InvalidRequest("folderId 不是文件夹 id")
		}
		return Dest{Type: DestFolder, FolderID: in.FolderID.String()}, nil
	case DestLocal:
		if in.Path == "" {
			return Dest{}, bridge.Invalid(codeNotFound, "没有选输出文件夹")
		}
		return Dest{Type: DestLocal, Path: in.Path}, nil
	}
	return Dest{}, bridge.InvalidRequest("dest.type 只能是 inplace、folder、local")
}

// sourcePages 核对来源（和去向 dest 合不合、有没有重复、名字），每个来源一页（pending）。
func sourcePages(sources []Source, dest Dest) ([]*Page, error) {
	seen := map[string]bool{}
	pages := make([]*Page, 0, len(sources))
	now := nowMS()
	for _, src := range sources {
		p := &Page{State: PagePending, UpdatedAt: now}
		key := ""
		switch {
		case src.LocalID != "":
			if dest.Type == DestInplace {
				return nil, bridge.Invalid(codeInvalidDest, "本机图片不能保存到原位置")
			}
			if src.LocalPath == "" {
				return nil, bridge.Invalid(codeNotFound, "没有这张本机图片（要重新选）")
			}
			key, p.LocalID, p.localPath = "local/"+src.LocalID, str(src.LocalID), src.LocalPath
		default:
			if dest.Type == DestLocal {
				return nil, bridge.Invalid(codeInvalidDest, "项目里的页不能写到本机文件夹")
			}
			if !src.FileID.Valid() {
				return nil, bridge.InvalidRequest("sources 里有不是文件 id 的")
			}
			key, p.FileID = src.FileID.String(), src.FileID.String()
		}
		if seen[key] {
			return nil, bridge.InvalidRequest("sources 里有重复的")
		}
		seen[key] = true
		if n := utf8.RuneCountInString(src.Name); n > 255 || (n == 0 && dest.Type != DestInplace) {
			return nil, bridge.InvalidRequest("sources 里的 name 要有 1–255 个字")
		}
		if src.Name != "" {
			p.Name = str(src.Name)
		}
		pages = append(pages, p)
	}
	return pages, nil
}

// serverLocal 处理一张本机图片（M31-3：处理在服务端）：把图（边读边发）和操作列表发给 server（POST /api/imaging/process，服务端不存），
// 拿回生成的全尺寸图，按去向交出去（[Executor.deliverImage]）。参数没有变化时原样交出原文件（不重新编码；传进项目文件夹、原文件是
// server 会拒收的写法时除外）。本机图片读不了 → failed io；413、415 见 [rejectedImage]；其余同 requestFailed。
func (e *Executor) serverLocal(j pageJob) outcome {
	if e.cfg.Server() != j.server {
		return outcome{pause: PauseServerChanged}
	}
	ops, raw, err := opsJSON(j)
	if err != nil {
		return failed("shell_internal", err.Error())
	}
	ctx, cancel := context.WithTimeout(e.ctx, serverapi.ImagingTimeout)
	head, data, err := e.cfg.API.PostFileMixed(ctx, j.server, "/api/imaging/process", [][2]string{{"ops", string(raw)}}, j.localPath)
	cancel()
	switch {
	case err == nil:
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case errors.Is(err, serverapi.ErrLocalFile):
		return failed("io", errLocalUnreadable)
	default:
		if out, ok := rejectedImage(err); ok {
			return out
		}
		return e.requestFailed(err)
	}
	var r opsResponse
	if err := json.Unmarshal(head, &r); err != nil {
		return failed("invalid_response", "服务器的响应格式不对："+err.Error())
	}
	st := e.settingsOf(r)
	unavailable := unavailableOps(ops, r.Results)
	regenerate := j.dest.Type == DestFolder && !uploadable(j.localPath)
	if st == nil || regenerate || !imageedit.Same(*st, imageedit.Settings{}) {
		return e.deliverImage(j, data, "", st, unavailable)
	}
	if data, err = os.ReadFile(j.localPath); err != nil {
		return failed("io", errLocalUnreadable)
	}
	return e.deliverImage(j, data, j.localPath, st, unavailable)
}

// errLocalUnreadable 是本机图片读不了时这一页的错误（不带路径）。
const errLocalUnreadable = "读不了这张本机图片（可能被移走或改动了）"

// deliverImage 把一张本机图片的结果 data（参数 st）按去向交出去：项目文件夹（生成封面、上传）或本机文件夹（写进去），扩展名按
// data 的格式。path 不为空时 data 就是这个文件（原样交出的原文件，封面从它生成）；为空时 data 是服务端生成的图。
func (e *Executor) deliverImage(j pageJob, data []byte, path string, st *imageedit.Settings, unavailable []OpNote) outcome {
	info, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
	switch {
	case err != nil && path != "":
		return skipped(ReasonUnsupported)
	case err != nil:
		return failed("invalid_response", "服务器返回的图读不了")
	}
	var out outcome
	if j.dest.Type == DestFolder {
		out = e.deliverFolder(j, data, info.Format.Ext(), st, e.coverOf(data, path))
	} else {
		out = e.deliverLocal(j, data, info.Format.Ext(), st)
	}
	if out.state == PageDone || out.state == PageSkipped {
		out.unavailable = unavailable
	}
	return out
}

// coverOf 给传进项目的图做封面（客户端生成封面，硬性规则 11）：path 为空时先写进临时文件，按文件生成（同上传）；生成不了为 nil。
func (e *Executor) coverOf(data []byte, path string) []byte {
	if e.cfg.Memory == nil {
		return nil
	}
	if path == "" {
		f, err := os.CreateTemp("", "doclite-cover-*")
		if err != nil {
			return nil
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if cerr := f.Close(); err != nil || cerr != nil {
			return nil
		}
		path = f.Name()
	}
	return upload.MakeCover(e.ctx, e.cfg.Memory, path).Data
}

// uploadable：本机图片 path 能原样传进项目（文件头过得了上传的检查，同 server 拒收用的 imagehdr.ParseUpload）。读不了时也
// 算不能（用服务端生成的图）。
func uploadable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	_, err = imagehdr.ParseUpload(f, st.Size(), 0)
	return err == nil
}

// deliverFolder 把图 data（扩展名 ext，参数 st）当新文件传进去向的文件夹（走普通上传的接口，不进上传队列）：先预检（内容
// 重复、已经传过 → skipped duplicate），再上传。文件名是原文件名换成 ext；不合规的名字由 server 拒绝（failed，带它的 code）。
// 预检和上传按来源的顺序一页一页来（uploadTurn）：文件夹里的页序和来源一致。
func (e *Executor) deliverFolder(j pageJob, data []byte, ext string, st *imageedit.Settings, cover []byte) outcome {
	if j.uploadTurn != nil && !j.uploadTurn() {
		return outcome{requeue: true}
	}
	name := outputName(j.name, ext)
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	ctx, cancel := context.WithTimeout(e.ctx, requestTimeout)
	chk, err := e.cfg.API.Check(ctx, j.server, j.dest.FolderID, name, sha, int64(len(data)))
	cancel()
	if err != nil {
		return e.destFailed(err)
	}
	if chk.AlreadyUploaded {
		// 同名同内容已经在这个文件夹里（上一次传上去了、响应丢了，或者重新跑了一遍）：这一页算做完；预检不给文件 id。
		return outcome{state: PageDone, settings: st, output: &Output{}}
	}
	if chk.Duplicate != nil {
		return skipped(ReasonDuplicate)
	}
	ing, err := e.cfg.API.UploadData(e.ctx, serverapi.NewFile{Expect: j.server, FolderID: j.dest.FolderID, FileName: name,
		SHA256: sha, Cover: cover, Data: data})
	// 先看上传成功没有：server 收下了就是做完了，哪怕同时在退出。
	if err == nil {
		if ing.FileID == "" {
			return failed("invalid_response", "服务器的响应里没有新文件")
		}
		return outcome{state: PageDone, settings: st, output: &Output{FileID: &ing.FileID}}
	}
	var ae *serverapi.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "duplicate_content" {
		return skipped(ReasonDuplicate)
	}
	return e.destFailed(err)
}

// destFailed 把预检、上传新文件的错误换成结果：同 requestFailed，只是 404（目标文件夹不在了）算失败，不是"文件已删除"。
func (e *Executor) destFailed(err error) outcome {
	var ae *serverapi.APIError
	if e.ctx.Err() == nil && errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return failed(ae.Code, ae.Message)
	}
	return e.requestFailed(err)
}

// deliverLocal 把图 data（扩展名 ext，参数 st）写进本机的输出文件夹（[writeLocal]）：文件名是原文件名换成 ext。
func (e *Executor) deliverLocal(j pageJob, data []byte, ext string, st *imageedit.Settings) outcome {
	path, err := writeLocal(j.dest.Path, outputName(j.name, ext), data)
	if err != nil {
		e.cfg.Log.Warn("批量修图：写本机文件失败", "dir", j.dest.Path, "err", err)
		return failed("io", "写不了选的本机文件夹（文件夹不在了、没有权限或磁盘满了）")
	}
	return outcome{state: PageDone, settings: st, output: &Output{Path: &path}}
}

// localTmpPattern 是写本机时临时文件的名字。
const localTmpPattern = ".doclite-*.tmp"

// writeLocal 把 data 写成 dir 里的 name，已有同名的写成"名字 (1).ext"……，不覆盖任何已有文件。先写临时文件，再用排他创建
// （O_EXCL）占一个名字——已经有了就换下一个，和别的页、别的程序同时写也不会撞——占到后把临时文件改名到它上面。出错时临时
// 文件、占的名字都删掉。返回写成的路径。
func writeLocal(dir, name string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, localTmpPattern)
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	// 占名字：排他创建成功的那个就是我们的；已经有了（文件、文件夹都算）换下一个，别的错误停下。
	var claimErr error
	name = freeName(name, func(n string) bool {
		f, err := os.OpenFile(filepath.Join(dir, n), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_ = f.Close()
			return false
		}
		if errors.Is(err, os.ErrExist) {
			return true
		}
		if st, serr := os.Lstat(filepath.Join(dir, n)); serr == nil && st != nil {
			return true // 有的系统上同名的文件夹报的不是 ErrExist
		}
		claimErr = err
		return false
	})
	if claimErr != nil {
		_ = os.Remove(tmp.Name())
		return "", claimErr
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// cleanLocalTmp 删掉输出文件夹里以前留下的临时文件（客户端被杀时没来得及删的）。同一时间只跑一批，不会删到正在写的。
func cleanLocalTmp(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, localTmpPattern))
	for _, f := range old {
		_ = os.Remove(f)
	}
}
