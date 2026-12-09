package editsvc

// 批量处理（requirements 5.12"图像处理页"；约定见 client/BRIDGE.md 的"批量处理"）：开始一批（imageops_batch_start）在这里把
// 本机图片、输出文件夹的编号换成路径；状态、暂停、继续、撤销直接交给执行器（internal/editbatch，记录在数据目录的
// imageedit/batches，事件 imageedit:batch）。

import (
	"encoding/json"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editbatch"
	"doclite/imaging/imageops"
)

// Batches 是批量处理的执行器；记录目录用不了时是给页面的错误。
func (s *Service) Batches() (*editbatch.Executor, error) {
	if s.batch == nil {
		return nil, s.batchUnavailable()
	}
	return s.batch, nil
}

// BatchStartRequest 是 imageops_batch_start 的参数。
type BatchStartRequest struct {
	// ProjectID 是当前项目（null：去向是本机时可以不给）。
	ProjectID bridge.ID `json:"projectId"`
	Label     string    `json:"label"`
	Sources   []Source  `json:"sources"`
	// Ops 是操作列表（JSON）；Current 是 Sources 里的下标（带【手动】的操作只对它生效）。
	Ops     json.RawMessage `json:"ops"`
	Current *int            `json:"current"`
	Dest    BatchDest       `json:"dest"`
}

// BatchDest 是 imageops_batch_start 的 dest：inplace、folder（folderId）、local（dirToken 是选过的输出文件夹的编号）。
type BatchDest struct {
	Type     string    `json:"type"`
	FolderID bridge.ID `json:"folderId"`
	DirToken string    `json:"dirToken"`
}

// StartBatch 是 imageops_batch_start：本机图片、输出文件夹的编号换成路径，交给执行器开始（同一时间只跑一批）。
func (s *Service) StartBatch(r BatchStartRequest) (*editbatch.Status, error) {
	if s.batch == nil {
		return nil, s.batchUnavailable()
	}
	ops, err := imageops.Parse(r.Ops)
	if err != nil {
		return nil, opsError(err)
	}
	in := editbatch.StartRequest{ProjectID: r.ProjectID, Label: r.Label, Ops: ops, Current: r.Current,
		Dest: editbatch.DestInput{Type: r.Dest.Type, FolderID: r.Dest.FolderID}}
	if r.Dest.Type == editbatch.DestLocal {
		if in.Dest.Path = s.ops.dir(r.Dest.DirToken); in.Dest.Path == "" {
			return nil, bridge.Invalid("not_found", "没有这个输出文件夹（要重新选）")
		}
	}
	for _, src := range r.Sources {
		switch {
		case !src.oneOf():
			return nil, bridge.InvalidRequest("sources 的每一项要么是 fileId，要么是 localId")
		case src.LocalID != "":
			img := s.ops.localImage(src.LocalID)
			if img == nil {
				return nil, errNoLocalImage
			}
			in.Sources = append(in.Sources, editbatch.Source{LocalID: img.id, LocalPath: img.path, Name: img.name})
		default:
			in.Sources = append(in.Sources, editbatch.Source{FileID: src.FileID, Name: src.Name})
		}
	}
	return s.batch.Start(in)
}
