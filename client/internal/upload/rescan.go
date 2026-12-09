package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"doclite/client/internal/serverapi"
	"doclite/imaging/membudget"
)

// 重扫件上传（requirements 第 6 节"重扫件上传"，用户决定 2026-10-07 Q6）：不进队列。选一个文件 → 查文件尾完整 →
// 算 sha → 生成封面 → 上传到 `POST /api/files/{fid}/rescan`；400 invalid_cover 去掉封面重传一次，409 conflict 再发
// 一次，其余错误不重试（交给页面写成提示，web/src/lib/rescan.ts）。同时只做一个（由调用方保证）。
//
// 选的文件不合格时不发请求（重扫会把"已驳回"消耗掉，不能撤回），返回 [UserError]：扩展名不对、文件尾不完整、
// 编码方式导出不了（encoding.go，提示和 server 一样）、读不了、算 sha 前后大小或修改时间变了。提示文字和页面的一样
// （lib/rescan.ts 的 MSG_INCOMPLETE、MSG_EXTENSION）。

// 给页面的提示（和 web/src/lib/rescan.ts 一样）。
const (
	msgIncomplete = "选的文件不完整或还在写入，请等扫描软件写完再选"
	msgExtension  = "只能选 jpg、jpeg、tif、tiff、png、bmp、gif、webp 的图片"
	msgChanged    = "选的文件在上传时被改动了，请等扫描软件写完再选"
	msgUnreadable = "读不了选的文件"
)

// rescanProgressEvery：重扫上传进度事件的间隔（最多每 200 毫秒一次）。
const rescanProgressEvery = 200 * time.Millisecond

// UserError 是命令本身不能做（重扫件、热文件夹的操作；页面收到 invalid_request），Msg 是给人看的原因（不写本机路径）。
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// CoverOutcome 是封面的情况（重扫件、修图保存的结果里的 cover）。
type CoverOutcome struct {
	Status string  `json:"status"`
	Reason *string `json:"reason"`
	MS     *int64  `json:"ms"`
}

// RescanOutcome 是 pick_and_rescan 的结果（web/src/lib/rescan.ts 的 ShellRescanOutcome）。
type RescanOutcome struct {
	Cancelled bool               `json:"cancelled"`
	LocalName *string            `json:"local_name"`
	Size      *int64             `json:"size"`
	SHA256    *string            `json:"sha256"`
	Cover     *CoverOutcome      `json:"cover"`
	Attempts  int                `json:"attempts"`
	Result    json.RawMessage    `json:"result"`
	Error     *serverapi.Failure `json:"error"`
	ElapsedMS int64              `json:"elapsed_ms"`
}

// 重扫进度的阶段。
const (
	PhaseHashing   = "hashing"
	PhaseCover     = "cover"
	PhaseUploading = "uploading"
)

// RescanProgress 收进度（rescan:progress 事件）。
type RescanProgress func(phase string, sent, size int64)

// RescanRequest 是一次重扫件上传。
type RescanRequest struct {
	// Server 是要传到的服务器；FileID 是重扫的那一页；Path 是选的本机文件。
	Server, FileID, Path string
	Progress             RescanProgress
}

// Rescan 把本机文件 r.Path 作为 r.FileID 的重扫件上传：api 发请求，mem 是生成封面的内存预算。
func Rescan(ctx context.Context, api *serverapi.Client, mem *membudget.Budget, r RescanRequest) (*RescanOutcome, error) {
	server, fileID, path, progress := r.Server, r.FileID, r.Path, r.Progress
	started := time.Now()
	f, err := checkPicked(path, progress)
	if err != nil {
		return nil, err
	}
	name, size := f.name, f.size
	out := &RescanOutcome{LocalName: &name, Size: &size, SHA256: &f.sha}

	progress(PhaseCover, 0, size)
	cv := MakeCover(ctx, mem, path)
	ms := cv.MS
	out.Cover = &CoverOutcome{Status: CoverIncluded, MS: &ms}
	if cv.Data == nil {
		out.Cover = &CoverOutcome{Status: CoverNotGenerated, Reason: strPtr(cv.Reason)}
	}

	data := cv.Data
	conflictRetried := false
	for {
		out.Attempts++
		var last time.Time
		progress(PhaseUploading, 0, size)
		ing, err := sendDroppingCover(ctx, api, fileUpload{
			Expect: server, Path: "/api/files/" + fileID + "/rescan",
			File: path, FileName: name, SHA256: f.sha, Size: size, Cover: data,
			Progress: func(sent int64) {
				if now := time.Now(); now.Sub(last) >= rescanProgressEvery && sent < size {
					last = now
					progress(PhaseUploading, sent, size)
				}
			},
		}, func(msg string) {
			data = nil
			out.Cover = &CoverOutcome{Status: CoverRejected, Reason: strPtr(msg), MS: &ms}
		})
		if err == nil {
			progress(PhaseUploading, size, size)
			out.Result = ing.Raw
			break
		}
		var ae *serverapi.APIError
		if errors.As(err, &ae) {
			if ae.Code == "conflict" && !conflictRetried {
				conflictRetried = true
				continue
			}
			out.Error = ae.Failure()
			break
		}
		if out.Error, err = f.sendFailure(ctx, api, server, err); err != nil {
			return nil, err
		}
		break
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	return out, nil
}

// pickedFile 是查过、算好 sha 的选中文件。
type pickedFile struct {
	path, name  string
	size, mtime int64
	sha         string
}

// checkPicked 查选的文件 path 能不能当重扫件传（扩展名、文件尾完整、编码导出得了），算 sha（前后不能改动）；不合格时返回
// [UserError]。
func checkPicked(path string, progress RescanProgress) (pickedFile, error) {
	name := filepath.Base(path)
	if !SupportedImage(name) {
		return pickedFile{}, &UserError{msgExtension}
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return pickedFile{}, &UserError{msgUnreadable}
	}
	f := pickedFile{path: path, name: name, size: st.Size(), mtime: st.ModTime().UnixNano()}
	progress(PhaseHashing, 0, f.size)
	complete, err := TailCompleteFile(path)
	if err != nil {
		return pickedFile{}, &UserError{msgUnreadable}
	}
	if !complete {
		return pickedFile{}, &UserError{msgIncomplete}
	}
	if msg := unsupportedEncoding(path, f.size); msg != "" {
		return pickedFile{}, &UserError{msg}
	}
	if f.sha, err = hashFile(path, f.size); err != nil {
		if errors.Is(err, serverapi.ErrFileChanged) {
			return pickedFile{}, &UserError{msgChanged}
		}
		return pickedFile{}, &UserError{msgUnreadable}
	}
	if f.changed() {
		return pickedFile{}, &UserError{msgChanged}
	}
	return f, nil
}

// changed：文件的大小或修改时间和查的时候不一样了（或者读不了了）。
func (f pickedFile) changed() bool {
	st, err := os.Stat(f.path)
	return err != nil || st.Size() != f.size || st.ModTime().UnixNano() != f.mtime
}

// sendFailure 把上传 f 时不是服务端错误回答的出错 err 换成结果里的 error；文件被改了、读不了、服务器地址换了时返回
// [UserError]（页面写成提示，不算一次上传的结果）。
func (f pickedFile) sendFailure(ctx context.Context, api *serverapi.Client, server string, err error) (*serverapi.Failure, error) {
	if errors.Is(err, serverapi.ErrFileChanged) || f.changed() {
		return nil, &UserError{msgChanged}
	}
	var le *localError
	if errors.As(err, &le) {
		return nil, &UserError{msgUnreadable}
	}
	if serverapi.ServerChanged(err) {
		return nil, &UserError{"服务器地址换了，没有上传"}
	}
	// 连不上：先问一次 GET /api/me，会话失效（401）、要升级（426）或许可证挡住（403）就报那个错误。
	msg := err.Error()
	var ne *serverapi.NetError
	if errors.As(err, &ne) {
		if me := api.ProbeSession(ctx, server); me != nil {
			return me.Failure(), nil
		}
		msg = ne.Msg
	}
	return &serverapi.Failure{Status: 0, Code: ErrCodeNetwork, Message: msg}, nil
}
