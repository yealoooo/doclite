package serverapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Folder 是 `POST /api/folders` 的结果里用到的部分。
type Folder struct {
	ID         string `json:"id"`
	FolderName string `json:"folder_name"`
}

// CreateFolder 在 parentID 下按名字取或建子文件夹（`if_exists: "return"`）。
func (c *Client) CreateFolder(ctx context.Context, expect, parentID, name string) (*Folder, error) {
	body, n := jsonBody(map[string]any{"parent_id": parentID, "folder_name": name, "if_exists": "return"})
	var f Folder
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/api/folders", Expect: expect, Body: body, Length: n,
		ContentType: "application/json"}, &f)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// CheckResult 是预检 `POST /api/folders/{id}/files:check` 的结果。
type CheckResult struct {
	Duplicate       json.RawMessage `json:"duplicate"`
	AlreadyUploaded bool            `json:"already_uploaded"`
	FinalName       string          `json:"final_name"`
}

// Check 是预检：要不要传、传上去叫什么。
func (c *Client) Check(ctx context.Context, expect, folderID, fileName, sha string, size int64) (*CheckResult, error) {
	body, n := jsonBody(map[string]any{"file_name": fileName, "sha256": sha, "size": size})
	var r CheckResult
	_, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/api/folders/" + folderID + "/files:check", Expect: expect,
		Body: body, Length: n, ContentType: "application/json"}, &r)
	if err != nil {
		return nil, err
	}
	if string(r.Duplicate) == "null" {
		r.Duplicate = nil
	}
	return &r, nil
}

// Me 是 `GET /api/me`：上传时网络出错，先用它看是不是会话失效（401）或要升级（426）。
func (c *Client) Me(ctx context.Context, expect string) error {
	_, err := c.Do(ctx, Request{Method: http.MethodGet, Path: "/api/me", Expect: expect}, nil)
	return err
}

// ProbeSession：上传时网络出错，先问一次 GET /api/me（10 秒）：会话失效（401）、要升级（426）或许可证挡住（403）时返回那个
// 错误，否则 nil（按网络错误处理）。上传队列、重扫件、修图的保存、存成新文件共用。
func (c *Client) ProbeSession(ctx context.Context, server string) *APIError {
	mctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var me *APIError
	if errors.As(c.Me(mctx, server), &me) && (me.Status == http.StatusUnauthorized ||
		me.Status == http.StatusUpgradeRequired || me.LicenseBlocked()) {
		return me
	}
	return nil
}

// Ingested 是上传（201 新建、200 断网重试命中）和重扫（201）的响应里用到的字段；Raw 是完整的响应体。
type Ingested struct {
	FileID   string   `json:"file_id"`
	FileName string   `json:"file_name"`
	SortNo   int64    `json:"sort_no"`
	FileSize int64    `json:"file_size"`
	HasCover bool     `json:"has_cover"`
	Warnings []string `json:"warnings"`
	Raw      json.RawMessage
}

// ParseIngested 读上传、重扫成功时的响应体。
func ParseIngested(raw json.RawMessage) (*Ingested, error) {
	var ing Ingested
	if err := json.Unmarshal(raw, &ing); err != nil {
		return nil, fmt.Errorf("服务器的响应格式不对：%w", err)
	}
	ing.Raw = raw
	return &ing, nil
}

// NewFile 是存成新文件的一张图（[Client.UploadData]）。
type NewFile struct {
	// Expect 是要传到的服务器；FolderID 是目标文件夹。
	Expect   string
	FolderID string
	FileName string
	SHA256   string
	// Cover 为 nil 表示不带封面。
	Cover []byte
	Data  []byte
}

// UploadData 把内存里的一张图当新文件传进文件夹（`POST /api/folders/{id}/files`，字段同上传）。批量处理的"存成新文件"用
// （不进上传队列）。server 不收封面（400 invalid_cover）时去掉封面再传一次；连不上时先问一次 GET /api/me：会话失效（401）、
// 要升级（426）、许可证挡住（403）就返回那个 *APIError；其余的连不上和 5xx 自动重试最多 2 次（隔 0.5 秒、1.5 秒；上一次其实
// 已经入库时 server 按同名同内容回 200，不会多出一份）。其余错误同 [Client.GetJSON]。
func (c *Client) UploadData(ctx context.Context, f NewFile) (*Ingested, error) {
	retries := 0
	again := func() bool {
		if retries >= len(c.retryWait) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(c.retryWait[retries]):
		}
		retries++
		return true
	}
	cover := f.Cover
	for {
		body, err := NewBody(f.FileName, f.SHA256, cover, int64(len(f.Data)))
		if err != nil {
			return nil, err
		}
		out, err := c.PostMultipart(ctx, Multipart{Expect: f.Expect, Path: "/api/folders/" + f.FolderID + "/files",
			Content: bytes.NewReader(f.Data), Assemble: body.Reader, Length: body.Length, ContentType: body.ContentType})
		var ae *APIError
		var ne *NetError
		switch {
		case err == nil:
			return ParseIngested(out)
		case cover != nil && errors.As(err, &ae) && ae.Code == "invalid_cover":
			cover = nil
			continue
		case errors.As(err, &ne) && ctx.Err() == nil:
			if me := c.ProbeSession(ctx, f.Expect); me != nil {
				return nil, me
			}
			if again() {
				continue
			}
		case errors.As(err, &ae) && ae.Status >= 500 && again():
			continue
		}
		return nil, err
	}
}

// uploadDataBackoff 是 [Client.UploadData] 重试前默认等的时间。
var uploadDataBackoff = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond}
