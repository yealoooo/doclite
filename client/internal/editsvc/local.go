package editsvc

// 这一组本机图片（用户在系统对话框里选的、拖进图像处理页的；页面只拿到不透明的编号）、它们的缩略图，选过的输出文件夹。

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"doclite/client/internal/bridge"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
)

const (
	// LocalThumbPrefix 是本机图片缩略图的地址（在取图地址下面，壳的资产服务器先分给 [Service.ServeLocalThumb]）。
	LocalThumbPrefix = imagecache.Prefix + "local/"
	// maxLocalImages：一组本机图片最多几张；localThumbEdge：缩略图的长边；maxLocalThumbBytes：缩略图在内存里最多留多少。
	maxLocalImages     = 2000
	localThumbEdge     = 360
	maxLocalThumbBytes = 96 << 20
	// keepOutputDirs：记住最近选的几个输出文件夹。
	keepOutputDirs = 16
	// maxDroppedPaths：一次拖进来最多记这么多个路径（文件夹算一个，里面的文件到取走时再列）。
	maxDroppedPaths = 4 * maxLocalImages
)

// errNoLocalImage：编号不在这一组本机图片里。
var errNoLocalImage = bridge.Invalid("not_found", "没有这张本机图片（这一组已经换掉或清掉了，要重新选）")

// localImage 是用户选的一张本机图片。
type localImage struct {
	id, path, name string
	// thumb 是做好的缩略图（没做过为 nil）。
	thumb []byte
}

// LocalPick 是 imageops_pick_local、imageops_take_drop 的结果（BRIDGE.md）。
type LocalPick struct {
	Cancelled bool           `json:"cancelled"`
	Items     []LocalItem    `json:"items"`
	Skipped   []LocalSkipped `json:"skipped"`
	Truncated *int           `json:"truncated"`
}

// CancelledPick 是取消了（什么都没选）的结果。
func CancelledPick() LocalPick {
	return LocalPick{Cancelled: true, Items: []LocalItem{}, Skipped: []LocalSkipped{}}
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

func dpiPtr(dpi int) *int {
	if dpi <= 0 {
		return nil
	}
	return &dpi
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// PickLocal 换成用户选的一组本机图片：paths 是选的文件，folder 时是一个文件夹（只取直接放在里面的文件）。
func (s *Service) PickLocal(paths []string, folder bool) (LocalPick, error) {
	if folder {
		var err error
		if paths, err = listLocalFolder(paths[0]); err != nil {
			return LocalPick{}, bridge.InternalDetail("读不了选的文件夹", err)
		}
	}
	res, images := collectLocal(s.env, paths)
	s.ops.setLocal(images)
	return res, nil
}

// TakeDrop 是 imageops_take_drop：取走拖进来的路径，换成这一组本机图片（文件夹换成直接放在里面的文件）。没有拖进来的时是取消。
func (s *Service) TakeDrop() LocalPick {
	paths := s.ops.takeDropped()
	if len(paths) == 0 {
		return CancelledPick()
	}
	res, images := collectLocal(s.env, expandDropped(paths))
	s.ops.setLocal(images)
	s.log.Info("图像处理：拖进来的本机图片", "items", len(res.Items), "skipped", len(res.Skipped))
	return res
}

// ClearLocal 是 imageops_local_clear：清掉这一组本机图片（编号不再有效）。
func (s *Service) ClearLocal() { s.ops.clearLocal() }

// Drop 记下拖进图像处理页的路径（文件、文件夹），告诉页面（事件 imageops:drop）；页面确认后用 imageops_take_drop 取走。新的一次
// 拖放换掉还没取走的。
func (s *Service) Drop(paths []string) {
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
	s.emit("imageops:drop", map[string]int{"count": len(paths)})
}

// AddOutputDir 记下一个选过的输出文件夹（imageops_pick_output_dir），返回它的编号。
func (s *Service) AddOutputDir(path string) string { return s.ops.addDir(path) }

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
// 像素上限）。处理在服务端，太大的由服务端拒绝（413）。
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

// inspectLocal 看一张本机图片读不读得了（env 是引擎的环境：像素上限）；读不了时 reason 是原因。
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
		switch {
		case errors.As(err, &ie) && (ie.Code == "unsupported_format" || ie.Code == "unsupported"):
			return item, "unsupported"
		case errors.As(err, &ie) && ie.Code == imageedit.CodeTooLarge:
			return item, "too_large"
		}
		return item, "corrupt"
	}
	info := src.Info
	return LocalItem{Size: st.Size(), Width: info.Width, Height: info.Height, DPI: dpiPtr(info.DPI),
		ColorMode: string(info.ColorMode), MimeType: info.Format.MIME()}, ""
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

// ServeLocalThumb 给出本机图片的缩略图（GET /shell/img/local/<local_id>.jpg）：按封面的规则现做，长边 360，做好的留在内存里
// （这一组换掉时一起清）。
func (s *Service) ServeLocalThumb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		serveFail(w, http.StatusMethodNotAllowed, "method_not_allowed", "只支持 GET")
		return
	}
	id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, LocalThumbPrefix), ".jpg")
	var img *localImage
	if ok {
		img = s.ops.localImage(id)
	}
	if img == nil {
		serveFail(w, http.StatusNotFound, "not_found", "没有这张本机图片（这一组已经换掉或清掉了）")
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
			serveFail(w, http.StatusNotFound, "not_found", "这张本机图片不在了或读不了")
			return
		}
		cv := upload.MakeThumb(r.Context(), s.memory, img.path, localThumbEdge)
		if cv.Data == nil {
			s.log.Info("本机图片的缩略图做不了", "path", img.path, "reason", cv.Reason)
			serveFail(w, http.StatusUnprocessableEntity, "unsupported", "这张图做不了缩略图")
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
	serveJPEG(w, data)
}
