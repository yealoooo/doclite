package shell

// M17-2：图像处理的操作（能力 imageops；约定见 client/BRIDGE.md 的"图像处理的操作"）：
//   - 界面给一串操作，壳把它们叠到这一页当前的参数上（imaging/imageops，单页预览、单页保存、批量同一份），自动的自己测；
//   - 来源除了项目里的页，还可以是用户在系统对话框里选的本机图片（"这一组本机图片"，页面只拿到不透明的编号）；
//   - 批量的去向：原位置、当新文件传到一个文件夹、写到用户选的本机文件夹（执行器在 internal/imagebatch）。

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"doclite/client/internal/detectcache"
	"doclite/client/internal/imagebatch"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imageops"
)

const (
	// localThumbPrefix 是本机图片缩略图的地址（在取图地址下面，assets.go 先分给 serveLocalThumb）。
	localThumbPrefix = imagecache.Prefix + "local/"
	// maxLocalImages：一组本机图片最多几张；localThumbEdge：缩略图的长边；maxLocalThumbBytes：缩略图在内存里最多留多少。
	maxLocalImages     = 2000
	localThumbEdge     = 360
	maxLocalThumbBytes = 96 << 20
	// keepOutputDirs：记住最近选的几个输出文件夹；detectSources：检测结果留最近几个来源的。
	keepOutputDirs = 16
	detectSources  = 64
	// currentTTL：预览时读到的一页的当前版本留多久（拖滑块时不每次都发 GET snapshots）；keepCurrent：最多留几页的。
	currentTTL  = 10 * time.Second
	keepCurrent = 64
)

// opsState 是 imageops 的状态：这一组本机图片、选过的输出文件夹、自动检测结果的缓存。
type opsState struct {
	detect *detectcache.Cache

	mu         sync.Mutex
	local      map[string]*localImage
	thumbBytes int64
	// dropped 是拖进图像处理页、页面还没取走的路径（M17-10）。
	dropped []string
	// dirs 是选过的输出文件夹（编号 → 路径），dirOrder 是先后。
	dirs     map[string]string
	dirOrder []string
	// current 是预览时读到的各页的当前版本（文件 id → 读到的），留 currentTTL。
	current map[string]currentEntry
	// userID 是上次登录成功的用户（换了用户时丢掉不存盘的批）。
	userID string
	// diffs 是算过的版本差异（M22-2，versions.go）。
	diffs diffCache
}

type currentEntry struct {
	server string
	snaps  *imagebatch.Snapshots
	at     time.Time
}

// forgetCurrent 作废读到的一页的当前版本（保存了、批量处理了这一页、409 conflict）；fid 为空时全部作废。
func (o *opsState) forgetCurrent(fid string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if fid == "" {
		o.current = nil
		return
	}
	delete(o.current, fid)
}

// endSession：退出登录、换了用户。这一组本机图片、选过的输出文件夹、读到的当前版本、算过的版本差异都清掉，不存盘的批取消并丢弃。
func (s *Shell) endImageOpsSession() {
	o := s.ops
	o.clearLocal()
	o.forgetCurrent("")
	o.diffs.clear()
	o.mu.Lock()
	o.dirs, o.dirOrder = map[string]string{}, nil
	o.mu.Unlock()
	if s.edit != nil && s.edit.batch != nil {
		s.edit.batch.DropVolatile()
	}
}

// localImage 是用户选的一张本机图片。
type localImage struct {
	id, path, name string
	// thumb 是做好的缩略图（没做过为 nil）。
	thumb []byte
}

// LocalPick 是 imageops_pick_local 的结果（BRIDGE.md）。
type LocalPick struct {
	Cancelled bool           `json:"cancelled"`
	Items     []LocalItem    `json:"items"`
	Skipped   []LocalSkipped `json:"skipped"`
	Truncated *int           `json:"truncated"`
}

// LocalItem 是一张选中的本机图片。
type LocalItem struct {
	LocalID   string `json:"local_id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	DPI       *int   `json:"dpi"`
	ColorMode string `json:"color_mode"`
	MimeType  string `json:"mime_type"`
}

// LocalSkipped 是没要的本机文件和原因：unsupported（多页、动图、少见的编码）、corrupt、too_large、not_image。
type LocalSkipped struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// OpsPreview 是 imageops_preview 的结果（BRIDGE.md）。
type OpsPreview struct {
	VersionNo      *int64             `json:"version_no"`
	SnapshotID     *string            `json:"snapshot_id"`
	Changed        bool               `json:"changed"`
	SettingsBefore json.RawMessage    `json:"settings_before"`
	SettingsAfter  imageedit.Settings `json:"settings_after"`
	Results        []imageops.Result  `json:"results"`
	Preview        *EditPreview       `json:"preview"`
	// Boxes 是 settings_after 里的照片框、章框、局部处理的框在这张预览对应的全尺寸输出上的位置（M22-3，能力 imageops6）。
	Boxes     imageops.PreviewBoxes `json:"boxes"`
	ElapsedMS int64                 `json:"elapsed_ms"`
}

// OpsSaveOutcome 是 imageops_save 的结果：同 imageedit_save，另带 changed（false 时什么都没传，result、error 都是 null）。
type OpsSaveOutcome struct {
	EditSaveOutcome
	Changed bool `json:"changed"`
}

// opsSource 是 Source / BatchSource（BRIDGE.md）。
type opsSource struct {
	FileID  string `json:"fileId"`
	LocalID string `json:"localId"`
	Name    string `json:"name"`
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// opsError 把合成的错误换成给页面的（invalid_ops），其余同 editError。
func opsError(err error) error {
	var oe *imageops.Error
	if errors.As(err, &oe) {
		return editErr(proxy.KindInvalidRequest, imageops.CodeInvalidOps, oe.Msg)
	}
	return editError(err)
}

func (s *Shell) registerImageOpsCommands() {
	// 退出登录、换了用户（登录成功而用户和上次的不一样）时清掉本机图片、输出文件夹，丢掉不存盘的批（换服务器地址在
	// applyServer 里清本机图片）。同一个用户会话过期后重新登录不算：暂停着的批可以继续。
	s.proxy.Observe(func(req *proxy.Request, status int, body []byte) {
		if req.Method != http.MethodPost {
			return
		}
		if req.Path == proxy.LogoutPath || req.Path == proxy.LoginPath {
			// 登录、退出之后重新问服务端能不能找印章、照片（M19-6），记着的测不了的结果作废（M21-3 审查）。
			if s.layout != nil {
				s.layout.Forget()
			}
			s.ops.detect.Forget()
		}
		switch {
		case req.Path == proxy.LogoutPath:
			s.endImageOpsSession()
		case req.Path == proxy.LoginPath && status >= 200 && status < 300:
			var me struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(body, &me)
			s.ops.mu.Lock()
			changed := s.ops.userID != "" && me.ID != s.ops.userID
			s.ops.userID = me.ID
			s.ops.mu.Unlock()
			if changed {
				s.endImageOpsSession()
			}
		}
	})

	handle(s, "imageops_pick_local", func(_ context.Context, a struct {
		Mode string `json:"mode"`
	}) (any, error) {
		if a.Mode != "files" && a.Mode != "folder" {
			return nil, proxy.InvalidRequest("mode 只能是 files 或 folder")
		}
		paths, err := s.pickLocal(a.Mode)
		if err != nil {
			return nil, proxy.InternalDetail("打不开系统对话框", err)
		}
		if len(paths) == 0 {
			return LocalPick{Cancelled: true, Items: []LocalItem{}, Skipped: []LocalSkipped{}}, nil
		}
		if a.Mode == "folder" {
			if paths, err = listLocalFolder(paths[0]); err != nil {
				return nil, proxy.InternalDetail("读不了选的文件夹", err)
			}
		}
		res, images := collectLocal(s.engine, paths)
		s.ops.setLocal(images)
		s.log.Info("图像处理：选了本机图片", "mode", a.Mode, "items", len(res.Items), "skipped", len(res.Skipped))
		return res, nil
	})

	handle(s, "imageops_take_drop", func(context.Context, noArgs) (any, error) {
		paths := s.ops.takeDropped()
		if len(paths) == 0 {
			return LocalPick{Cancelled: true, Items: []LocalItem{}, Skipped: []LocalSkipped{}}, nil
		}
		res, images := collectLocal(s.engine, expandDropped(paths))
		s.ops.setLocal(images)
		s.log.Info("图像处理：拖进来的本机图片", "items", len(res.Items), "skipped", len(res.Skipped))
		return res, nil
	})

	handle(s, "imageops_local_clear", func(context.Context, noArgs) (any, error) {
		s.ops.clearLocal()
		return nil, nil
	})

	handle(s, "imageops_preview", func(ctx context.Context, a struct {
		Source opsSource       `json:"source"`
		Ops    json.RawMessage `json:"ops"`
		Fresh  bool            `json:"fresh"`
	}) (any, error) {
		res, err := s.opsPreview(ctx, a.Source, a.Ops, a.Fresh)
		if err != nil {
			return nil, opsError(err)
		}
		return res, nil
	})

	handle(s, "imageops_save", func(_ context.Context, a struct {
		FileID            string          `json:"fileId"`
		ExpectedVersionNo int64           `json:"expectedVersionNo"`
		Ops               json.RawMessage `json:"ops"`
	}) (any, error) {
		fid := strings.ToLower(a.FileID)
		if _, err := uuid.Parse(fid); err != nil {
			return nil, proxy.InvalidRequest("文件 id 不对")
		}
		if a.ExpectedVersionNo < 1 {
			return nil, proxy.InvalidRequest("expectedVersionNo 要是打开时的当前版本号")
		}
		ops, err := imageops.Parse(a.Ops)
		if err != nil {
			return nil, opsError(err)
		}
		if !s.edit.saving.CompareAndSwap(false, true) {
			return nil, editErr(proxy.KindInvalidRequest, "busy", "正在保存另一页，请等它保存完")
		}
		defer s.edit.saving.Store(false)
		// 不跟页面的调用一起取消（同 imageedit_save）。
		out, err := s.opsSave(fid, a.ExpectedVersionNo, ops)
		if err != nil {
			s.log.Info("修图没有保存", "file_id", fid, "reason", err)
			return nil, opsError(err)
		}
		return out, nil
	})

	// M18-4b（能力 imageops2）：修图用的模型能不能用（第一次等它加载完）。
	handle(s, "imageops_models", func(context.Context, noArgs) (any, error) {
		ok, reason := s.modelsAvailable()
		res := map[string]any{"available": ok, "reason": nil}
		if !ok {
			res["reason"] = reason
		}
		return res, nil
	})

	// M19-6（能力 imageops3）：现在能不能找印章（现问服务端的能力查询；BRIDGE.md"找印章"）。
	handle(s, "imageops_seals", func(ctx context.Context, _ noArgs) (any, error) {
		res := map[string]any{"available": false, "reason": layoutdetect.ReasonNoDetector}
		if s.layout != nil {
			ok, reason := s.layout.Status(ctx)
			res["available"], res["reason"] = ok, nil
			if !ok {
				res["reason"] = reason
			}
		}
		return res, nil
	})

	// M22-2（能力 imageops5）：版本对比（versions.go）。
	s.registerVersionCommands()

	handle(s, "imageops_pick_output_dir", func(context.Context, noArgs) (any, error) {
		dir, err := s.pickOutputDir()
		if err != nil {
			return nil, proxy.InternalDetail("打不开系统对话框", err)
		}
		if dir == "" {
			return map[string]any{"cancelled": true, "dir_token": nil, "path": nil}, nil
		}
		return map[string]any{"cancelled": false, "dir_token": s.ops.addDir(dir), "path": dir}, nil
	})

	handle(s, "imageops_batch_start", func(_ context.Context, a struct {
		ProjectID *string         `json:"projectId"`
		Label     string          `json:"label"`
		Sources   []opsSource     `json:"sources"`
		Ops       json.RawMessage `json:"ops"`
		Current   *int            `json:"current"`
		Dest      struct {
			Type     string `json:"type"`
			FolderID string `json:"folderId"`
			DirToken string `json:"dirToken"`
		} `json:"dest"`
	}) (any, error) {
		if s.edit.batch == nil {
			return nil, proxy.InternalDetail("批量修图不可用", s.edit.batchErr)
		}
		ops, err := imageops.Parse(a.Ops)
		if err != nil {
			return nil, opsError(err)
		}
		in := imagebatch.OpsStart{Label: a.Label, Ops: ops, Current: a.Current,
			Dest: imagebatch.Dest{Type: a.Dest.Type, FolderID: a.Dest.FolderID}}
		if a.ProjectID != nil {
			in.ProjectID = *a.ProjectID
		}
		if a.Dest.Type == imagebatch.DestLocal {
			if in.Dest.Path = s.ops.dir(a.Dest.DirToken); in.Dest.Path == "" {
				return nil, editErr(proxy.KindInvalidRequest, "not_found", "没有这个输出文件夹（要重新选）")
			}
		}
		for _, src := range a.Sources {
			switch {
			case (src.FileID == "") == (src.LocalID == ""):
				return nil, proxy.InvalidRequest("sources 的每一项要么是 fileId，要么是 localId")
			case src.LocalID != "":
				img := s.ops.localImage(src.LocalID)
				if img == nil {
					return nil, editErr(proxy.KindInvalidRequest, "not_found", "没有这张本机图片（这一组已经换掉或清掉了，要重新选）")
				}
				in.Sources = append(in.Sources, imagebatch.Source{LocalID: img.id, LocalPath: img.path, Name: img.name})
			default:
				in.Sources = append(in.Sources, imagebatch.Source{FileID: src.FileID, Name: src.Name})
			}
		}
		return s.edit.batch.StartOps(in)
	})
}

// pickLocalDialog 用系统对话框选本机图片（可多选）或一个文件夹。取消时返回空。
func (s *Shell) pickLocalDialog(mode string) ([]string, error) {
	d := s.openDialog().CanCreateDirectories(false).ShowHiddenFiles(false).ResolvesAliases(true)
	if mode == "folder" {
		dir, err := d.SetTitle("选择放图片的文件夹").CanChooseDirectories(true).CanChooseFiles(false).PromptForSingleSelection()
		if err != nil || dir == "" {
			return nil, err
		}
		return []string{dir}, nil
	}
	return d.SetTitle("选择要处理的图片").CanChooseFiles(true).CanChooseDirectories(false).
		AddFilter("图片（JPEG、PNG、TIFF、BMP、GIF、WebP）", imageFilter).PromptForMultipleSelection()
}

// pickOutputDirDialog 用系统对话框选输出文件夹（可以新建）。取消时返回空。
func (s *Shell) pickOutputDirDialog() (string, error) {
	return s.openDialog().SetTitle("选择保存处理结果的文件夹").CanChooseDirectories(true).CanChooseFiles(false).
		CanCreateDirectories(true).ShowHiddenFiles(false).ResolvesAliases(true).PromptForSingleSelection()
}

// listLocalFolder 列出直接放在 dir 里的文件（不往下一层看；隐藏、系统、临时文件和符号链接不要，同上传）。
func listLocalFolder(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, ent := range entries {
		if ent.Type().IsRegular() && !upload.IgnoredName(ent.Name(), false) {
			paths = append(paths, filepath.Join(dir, ent.Name()))
		}
	}
	return paths, nil
}

// collectLocal 把选中的文件按文件名自然排序、最多留 maxLocalImages 个，逐个按上传的规则看读不读得了（文件头、文件尾、
// 壳解码的内存预算）。
func collectLocal(env *imageedit.Env, paths []string) (LocalPick, []*localImage) {
	res := LocalPick{Items: []LocalItem{}, Skipped: []LocalSkipped{}}
	paths = slices.Clone(paths)
	slices.SortStableFunc(paths, func(a, b string) int {
		return cmp.Or(slices.Compare(upload.NaturalKey(filepath.Base(a)), upload.NaturalKey(filepath.Base(b))),
			cmp.Compare(a, b))
	})
	if n := len(paths); n > maxLocalImages {
		res.Truncated = &n
		paths = paths[:maxLocalImages]
	}
	var images []*localImage
	for _, p := range paths {
		name := filepath.Base(p)
		item, reason := inspectLocal(env, p)
		if reason != "" {
			res.Skipped = append(res.Skipped, LocalSkipped{Name: name, Reason: reason})
			continue
		}
		img := &localImage{id: randomID(), path: p, name: name}
		item.LocalID, item.Name = img.id, name
		res.Items = append(res.Items, item)
		images = append(images, img)
	}
	return res, images
}

// inspectLocal 看一张本机图片读不读得了（env 是修图引擎的环境：像素上限、内存预算）；读不了时 reason 是原因。
func inspectLocal(env *imageedit.Env, path string) (item LocalItem, reason string) {
	if !upload.SupportedImage(path) {
		return item, "not_image"
	}
	f, err := os.Open(path)
	if err != nil {
		return item, "corrupt"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return item, "corrupt"
	}
	if _, err := imagehdr.ParseUpload(f, st.Size(), 0); err != nil {
		switch {
		case errors.Is(err, imagehdr.ErrUnsupported):
			return item, "not_image"
		case errors.Is(err, imagehdr.ErrMultiPage), errors.Is(err, imagehdr.ErrUnsupportedEncoding):
			return item, "unsupported"
		case errors.Is(err, imagehdr.ErrTooLarge):
			return item, "too_large"
		}
		return item, "corrupt"
	}
	if ok, err := upload.TailComplete(f, st.Size()); err != nil || !ok {
		return item, "corrupt"
	}
	src, err := env.Open(path)
	if err != nil {
		var ie *imageedit.Error
		if errors.As(err, &ie) && (ie.Code == "unsupported_format" || ie.Code == "unsupported") {
			return item, "unsupported"
		}
		return item, "corrupt"
	}
	if src.Estimate(imageedit.OutputFor(src.Info, imageedit.Settings{}), imageedit.Settings{}) > env.MemoryLimit() {
		return item, "too_large"
	}
	info := src.Info
	return LocalItem{Size: st.Size(), Width: info.Width, Height: info.Height, DPI: dpiPtr(info.DPI),
		ColorMode: string(info.ColorMode), MimeType: info.Format.MIME()}, ""
}

// 文件拖放的落点（M17-10）：页面在图像处理页的根元素上写 data-file-drop-target="image-local"。
const (
	dropTargetAttr  = "data-file-drop-target"
	dropTargetImage = "image-local"
	// maxDroppedPaths：一次拖进来最多记这么多个路径（文件夹算一个，里面的文件到取走时再列）。
	maxDroppedPaths = 4 * maxLocalImages
)

// dropLocalImages 记下拖进图像处理页的路径（文件、文件夹），告诉页面（事件 imageops:drop）；页面确认后用
// imageops_take_drop 取走。新的一次拖放换掉还没取走的。
func (s *Shell) dropLocalImages(paths []string) {
	if len(paths) == 0 {
		return
	}
	if len(paths) > maxDroppedPaths {
		paths = paths[:maxDroppedPaths]
	}
	s.ops.mu.Lock()
	s.ops.dropped = slices.Clone(paths)
	s.ops.mu.Unlock()
	s.log.Info("图像处理：有文件拖进来", "count", len(paths))
	s.emitEdit("imageops:drop", map[string]int{"count": len(paths)})
}

// takeDropped 取走拖进来的路径。
func (o *opsState) takeDropped() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	paths := o.dropped
	o.dropped = nil
	return paths
}

// expandDropped 把拖进来的文件夹换成直接放在里面的文件（同"选择文件夹…"，不往下一层看）；读不了的文件夹不要。
func expandDropped(paths []string) []string {
	var out []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		if inside, err := listLocalFolder(p); err == nil {
			out = append(out, inside...)
		}
	}
	return out
}

// setLocal 换成新的一组本机图片（上一组的编号不再有效）。
func (o *opsState) setLocal(images []*localImage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.local, o.thumbBytes = make(map[string]*localImage, len(images)), 0
	for _, img := range images {
		o.local[img.id] = img
	}
}

func (o *opsState) clearLocal() { o.setLocal(nil) }

// localImage 按编号找这一组里的一张；没有为 nil。
func (o *opsState) localImage(id string) *localImage {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.local[id]
}

// addDir 记下一个选过的输出文件夹，返回它的编号。
func (o *opsState) addDir(path string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	token := randomID()
	o.dirs[token] = path
	o.dirOrder = append(o.dirOrder, token)
	for len(o.dirOrder) > keepOutputDirs {
		delete(o.dirs, o.dirOrder[0])
		o.dirOrder = o.dirOrder[1:]
	}
	return token
}

// dir 是编号对应的输出文件夹；不认识为空。
func (o *opsState) dir(token string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.dirs[token]
}

// serveLocalThumb 给出本机图片的缩略图（GET /shell/img/local/<local_id>.jpg）：按封面的规则现做，长边 360，做好的留在内存里
// （这一组换掉时一起清）。
func (s *Shell) serveLocalThumb(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	fail := func(status int, code, msg string) {
		data, _ := json.Marshal(map[string]string{"code": code, "message": msg})
		h.Set("Content-Type", "application/json")
		h.Set("X-Doclite-Error", code)
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}
	if r.Method != http.MethodGet {
		fail(http.StatusMethodNotAllowed, "method_not_allowed", "只支持 GET")
		return
	}
	id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, localThumbPrefix), ".jpg")
	var img *localImage
	if ok && s.ops != nil {
		img = s.ops.localImage(id)
	}
	if img == nil {
		fail(http.StatusNotFound, "not_found", "没有这张本机图片（这一组已经换掉或清掉了）")
		return
	}
	o := s.ops
	o.mu.Lock()
	data := img.thumb
	o.mu.Unlock()
	if data == nil {
		// 给页面的只有固定的说明：原因（可能带本机路径）只写日志。
		if st, err := os.Stat(img.path); err != nil || !st.Mode().IsRegular() {
			s.log.Info("本机图片的缩略图：文件不在了或读不了", "path", img.path, "err", err)
			fail(http.StatusNotFound, "not_found", "这张本机图片不在了或读不了")
			return
		}
		cv := upload.MakeThumb(r.Context(), s.memory, img.path, localThumbEdge)
		if cv.Data == nil {
			s.log.Info("本机图片的缩略图做不了", "path", img.path, "reason", cv.Reason)
			fail(http.StatusUnprocessableEntity, "unsupported", "这张图做不了缩略图")
			return
		}
		data = cv.Data
		o.mu.Lock()
		if o.local[id] == img && img.thumb == nil && o.thumbBytes+int64(len(data)) <= maxLocalThumbBytes {
			img.thumb = data
			o.thumbBytes += int64(len(data))
		}
		o.mu.Unlock()
	}
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// opsPage 是合成一页要用的：现在的参数、原图的缩小图、检测器。
type opsPage struct {
	versionNo  *int64
	snapshotID *string
	// base 是原图的快照（项目里的页）；local：来源是本机图片。
	base     string
	local    bool
	before   imageedit.Settings
	hasPrior bool // 当前版本有参数（settings_before 不是 {}）
	pv       *imageedit.Preview
	cached   bool
	key      string
}

// opsLoad 取一页的当前状态：项目里的页读当前版本（同批量：壳自己发 snapshots、带会话，同时记来源），原图是它的 base；本机
// 图片就是那个文件、参数是空的。
// fresh：不用缓存的当前版本，重读并更新缓存（保存前；预览带 fresh 时）。
func (s *Shell) opsLoad(ctx context.Context, src opsSource, fresh bool) (*opsPage, error) {
	if (src.FileID == "") == (src.LocalID == "") {
		return nil, proxy.InvalidRequest("source 要么是 fileId，要么是 localId")
	}
	if src.LocalID != "" {
		img := s.ops.localImage(src.LocalID)
		if img == nil {
			return nil, editErr(proxy.KindInvalidRequest, "not_found", "没有这张本机图片（这一组已经换掉或清掉了，要重新选）")
		}
		pg := &opsPage{key: "local/" + img.id, local: true}
		var err error
		pg.pv, pg.cached, err = s.editWorkFrom(ctx, pg.key, func() (string, func(), error) { return img.path, nil, nil })
		return pg, err
	}
	fid := strings.ToLower(src.FileID)
	if _, err := uuid.Parse(fid); err != nil {
		return nil, proxy.InvalidRequest("文件 id 不对")
	}
	server := s.proxy.Server()
	if server == "" {
		return nil, proxy.NotConfigured()
	}
	if s.edit.batch == nil {
		return nil, proxy.InternalDetail("批量修图不可用", s.edit.batchErr)
	}
	snaps, err := s.currentVersions(ctx, server, fid, fresh)
	if err != nil {
		return nil, snapshotsError(ctx, err)
	}
	cur := snaps.Current()
	if cur == nil {
		return nil, editErr(proxy.KindInvalidRequest, "not_found", "这一页没有版本")
	}
	pg := &opsPage{versionNo: &cur.VersionNo, snapshotID: &cur.SnapshotID, base: cur.Base(), hasPrior: cur.HasSettings(),
		key: fid + "/" + cur.Base()}
	if pg.before, err = cur.Settings(); err != nil {
		return nil, err
	}
	pg.pv, pg.cached, err = s.editWork(ctx, fid, pg.base)
	return pg, err
}

// currentVersions 读一页的全部版本（GET snapshots，同时记来源）。预览时同一页 currentTTL 内读到的直接用（原图还在来源记录里
// 才用：登录、退出时来源记录清空）；fresh 时总是重读。
func (s *Shell) currentVersions(ctx context.Context, server, fid string, fresh bool) (*imagebatch.Snapshots, error) {
	o := s.ops
	if !fresh {
		o.mu.Lock()
		ent, ok := o.current[fid]
		o.mu.Unlock()
		if ok && ent.server == server && time.Since(ent.at) < currentTTL {
			if cur := ent.snaps.Current(); cur != nil && s.images.Known(fid, cur.Base()) {
				return ent.snaps, nil
			}
		}
	}
	snaps, err := s.edit.batch.Snapshots(ctx, server, fid)
	if err != nil {
		o.forgetCurrent(fid)
		return nil, err
	}
	o.mu.Lock()
	if o.current == nil || len(o.current) >= keepCurrent {
		o.current = map[string]currentEntry{}
	}
	o.current[fid] = currentEntry{server: server, snaps: snaps, at: time.Now()}
	o.mu.Unlock()
	return snaps, nil
}

// compose 在这一页上合成（单页：带【手动】的操作都生效）。本机图片找印章不连服务端（M19-6）。
func (s *Shell) opsCompose(pg *opsPage, ops []imageops.Op) (imageedit.Settings, []imageops.Result, error) {
	info := pg.pv.Info
	detector := s.ops.detect.Detector
	if pg.local {
		detector = s.ops.detect.LocalDetector
	}
	return imageops.Compose(pg.before, ops, true, info.Width, info.Height, info.ColorMode, detector(pg.key, pg.pv.Detector()))
}

// opsPreview 是 imageops_preview：合成 + 画预览（连续请求只保证最后一个）。fresh：重读这一页的当前版本（界面自己调接口出了
// 新版本之后的第一次预览）。
func (s *Shell) opsPreview(ctx context.Context, src opsSource, rawOps json.RawMessage, fresh bool) (*OpsPreview, error) {
	started := time.Now()
	ops, err := imageops.Parse(rawOps)
	if err != nil {
		return nil, err
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.opsPreview)
	defer done()
	stillLatest := func() bool { return e.latest(&e.opsPreview, gen) }
	pg, err := s.opsLoad(ctx, src, fresh)
	if err != nil {
		return nil, err
	}
	if !stillLatest() {
		return nil, errSuperseded
	}
	after, results, err := s.opsCompose(pg, ops)
	if err != nil {
		return nil, err
	}
	res := &OpsPreview{VersionNo: pg.versionNo, SnapshotID: pg.snapshotID, Changed: !imageedit.Same(pg.before, after),
		SettingsBefore: json.RawMessage("{}"), SettingsAfter: after, Results: results}
	if pg.hasPrior {
		res.SettingsBefore, _ = json.Marshal(pg.before)
	}
	if res.Preview, err = e.renderPreview(pg.pv, after, false, pg.cached, stillLatest); err != nil {
		return nil, err
	}
	res.Boxes = imageops.BoxesOn(after, pg.pv.Info.Width, pg.pv.Info.Height)
	// binarize 的 value 是这次预览的阈值（自动时是整页一个阈值的等价值）。
	if t := res.Preview.BinarizeThreshold; t != nil {
		for i, op := range ops {
			if op.Type == imageops.TypeBinarize {
				v := float64(*t)
				res.Results[i].Value = &v
			}
		}
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	res.Preview.ElapsedMS = res.ElapsedMS
	return res, nil
}

// opsSave 是 imageops_save：重读当前版本 → 合成 → 同 imageedit_save。版本号不是 expected 时不合成，结果里的 error 是 409
// conflict 的样子（同 server 的）；参数没有变化时什么都不传。
func (s *Shell) opsSave(fid string, expected int64, ops []imageops.Op) (*OpsSaveOutcome, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), editTimeout)
	defer cancel()
	pg, err := s.opsLoad(ctx, opsSource{FileID: fid}, true)
	if err != nil {
		return nil, err
	}
	out := &OpsSaveOutcome{}
	out.Cover = upload.RescanCover{Status: upload.CoverNotGenerated}
	out.EditOps = json.RawMessage("{}")
	if *pg.versionNo != expected {
		s.ops.forgetCurrent(fid)
		out.Error = &upload.RescanFailure{Status: http.StatusConflict, Code: "conflict",
			Message: "这一页已经有新版本（v" + strconv.FormatInt(*pg.versionNo, 10) + "），请重新打开再修"}
		out.ElapsedMS = time.Since(started).Milliseconds()
		return out, nil
	}
	st, results, err := s.opsCompose(pg, ops)
	if err != nil {
		return nil, err
	}
	steps := imageops.Steps(ops, results) // 处理记录（M22-1）
	if imageedit.Same(pg.before, st) {
		if raw, err := imageedit.EditOpsSteps(st, steps, ""); err == nil {
			out.EditOps = raw
		}
		out.ElapsedMS = time.Since(started).Milliseconds()
		return out, nil
	}
	saved, err := s.editSave(s.proxy.Server(), fid, pg.base, expected, st, steps, "")
	if err != nil {
		return nil, err
	}
	out.EditSaveOutcome, out.Changed = *saved, true
	out.ElapsedMS = time.Since(started).Milliseconds()
	if out.Error != nil {
		s.log.Info("修图上传失败", "file_id", fid, "status", out.Error.Status, "code", out.Error.Code)
	} else {
		s.log.Info("修图已保存", "file_id", fid, "format", out.Format, "bytes", out.Size, "ms", out.ElapsedMS)
	}
	return out, nil
}
