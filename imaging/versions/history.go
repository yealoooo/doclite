// Package versions 是同一页各版之间的比较（requirements 5.12"处理记录和版本对比"，只有客户端用）：每版做了哪几步（[History]）、
// 两版的对齐和几步的位置（[Compare]）、按像素比出的差异（[Diff]）和差异可能是哪一步（[Explain]）、预览结果里框的位置（[BoxesOn]）。
// 每一版的几何（点和原图的双向换算）在 imageedit.Geometry。
package versions

// 处理记录（requirements 5.12"处理记录和版本对比"；约定见 client/BRIDGE.md"版本对比"的 VersionSteps、StepInfo）：一页的每一版
// 做了哪几步。位置不另存，从这一版和它的上一版（parent_snapshot_id）的 settings 比出来：
//   - edit 有 steps（后来存的）：按记下的先后，每步的 change、detail 从同一种参数比出来（同一种参数有两步——rotate 和 orient、
//     deskew 和 deskew_by、crop 和 crop_auto——时变化算在最后那一步上）；记下的没有、参数里却变了的补一步（extra）；
//   - edit 没有 steps（以前存的）：按固定的生效顺序把变了的几种参数列成几步（inferred，status 为 null）；
//   - restore：被恢复那一版的几步（它和它的上一版比）；original、rescan、copy：没有。
// 纯函数：调用方给读到的各版本（[Version]），这里不取图。

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/raster"
)

// 快照的类型（Version.Type）。
const (
	SnapshotOriginal = "original"
	SnapshotRescan   = "rescan"
	SnapshotCopy     = "copy"
	SnapshotEdit     = "edit"
	SnapshotRestore  = "restore"
)

// 和上一版的参数比（StepInfo.Change）。
const (
	ChangeAdded   = "added"
	ChangeChanged = "changed"
	ChangeRemoved = "removed"
	ChangeNone    = "none"
)

// ErrVersionNotFound：要的版本不是这一页的。
var ErrVersionNotFound = errors.New("不是这一页的版本")

// Version 是一页的一个版本（`GET /api/files/{fid}/snapshots` 的一项，调用方给）。
type Version struct {
	SnapshotID string
	VersionNo  int64
	Type       string
	// Base 是 base_snapshot_id（original、rescan、copy 为空：原图是它自己）；Parent 是 parent_snapshot_id（没有为空）。
	Base, Parent string
	// Width、Height 是 width_px、height_px（不知道为 0）。
	Width, Height int
	EditOps       json.RawMessage
}

// VersionHistory 是 imageops_history 的结果。
type VersionHistory struct {
	Versions []VersionSteps `json:"versions"`
}

// VersionSteps 是一版做了哪几步（BRIDGE.md）。
type VersionSteps struct {
	SnapshotID      string     `json:"snapshot_id"`
	VersionNo       int64      `json:"version_no"`
	SnapshotType    string     `json:"snapshot_type"`
	BaseSnapshotID  string     `json:"base_snapshot_id"`
	ParentVersionNo *int64     `json:"parent_version_no"`
	RestoredFrom    *int64     `json:"restored_from"`
	Inferred        bool       `json:"inferred"`
	Steps           []StepInfo `json:"steps"`
}

// StepInfo 是一步（BRIDGE.md）。Marks 只在 imageops_compare 里有。
type StepInfo struct {
	Type   string     `json:"type"`
	Status *string    `json:"status"`
	Change string     `json:"change"`
	Page   bool       `json:"page"`
	Detail StepDetail `json:"detail"`
	Extra  bool       `json:"extra"`
	// Undetected：记下的这一步测不出（自动摆正、自动纠斜 nothing）；其余不写。
	Undetected bool       `json:"undetected,omitempty"`
	Marks      *StepMarks `json:"marks,omitempty"`
}

// StepDetail 是一步的细节：只写和这一种有关的（BRIDGE.md）。seal 的 Added 是这一版的章框数，whiten、binarize 的是照片框数。
type StepDetail struct {
	Rotate     *int     `json:"rotate,omitempty"`
	Angle      *float64 `json:"angle,omitempty"`
	Level      *string  `json:"level,omitempty"`
	Mode       *string  `json:"mode,omitempty"`
	Threshold  *int     `json:"threshold,omitempty"`
	Brightness *int     `json:"brightness,omitempty"`
	Contrast   *int     `json:"contrast,omitempty"`
	Added      *int     `json:"added,omitempty"`
	Removed    *int     `json:"removed,omitempty"`
}

// 参数的几种（一种参数对应一两种操作），按固定的生效顺序（推出几步、补 extra 的先后）。
const (
	groupRotate = "rotate" // rotate、orient
	groupDeskew = "deskew" // deskew、deskew_by
	groupCrop   = "crop"   // crop、crop_auto
)

var groupOrder = []string{groupRotate, groupDeskew, imageops.TypeDewarp, imageops.TypeHoles, imageops.TypeErase, groupCrop, imageops.TypeSpine, imageops.TypeEdge, imageops.TypeDespeckle,
	imageops.TypeWhiten, imageops.TypeFlatten, imageops.TypeSeal, imageops.TypeTextEnhance, imageops.TypeAdjust, imageops.TypeGrayscale, imageops.TypeSharpen, imageops.TypeBinarize}

func groupOf(typ string) string {
	switch typ {
	case imageops.TypeOrient:
		return groupRotate
	case imageops.TypeDeskewBy:
		return groupDeskew
	case imageops.TypeCropAuto:
		return groupCrop
	}
	return typ
}

// pageTypes 是改整页的几种（StepInfo.Page）。
var pageTypes = map[string]bool{imageops.TypeWhiten: true, imageops.TypeBinarize: true, imageops.TypeTextEnhance: true, imageops.TypeDespeckle: true,
	imageops.TypeSharpen: true, imageops.TypeAdjust: true, imageops.TypeGrayscale: true, imageops.TypeSpine: true, imageops.TypeEdge: true, imageops.TypeFlatten: true}

// History 是这一页每一版做了哪几步（imageops_history），按版本号从小到大。参数读不了（这个客户端不认识的写法）时返回
// *imageedit.Error（invalid_settings）。
func History(versions []Version) (*VersionHistory, error) {
	pv, err := loadVersions(versions)
	if err != nil {
		return nil, err
	}
	out := &VersionHistory{Versions: make([]VersionSteps, 0, len(pv.list))}
	for _, v := range pv.list {
		out.Versions = append(out.Versions, pv.versionSteps(v, nil))
	}
	return out, nil
}

// verInfo 是读过的一版。
type verInfo struct {
	Version
	base     string // 原图（Base，为空时是它自己）
	st       imageedit.Settings
	steps    []imageedit.Step // 记下的几步（edit_ops.steps）；hasSteps 为 false 时没有这一项
	hasSteps bool
	source   string // restore：被恢复的那一版
	sourceNo *int64
	w, h     int                 // 原图转正后的尺寸（原图那一版的 width_px、height_px；不知道为 0）
	geo      *imageedit.Geometry // 这一版的几何（不知道原图的尺寸时为 nil）
}

// pageVersions 是一页读过的全部版本。
type pageVersions struct {
	list []*verInfo
	byID map[string]*verInfo
}

func loadVersions(versions []Version) (*pageVersions, error) {
	pv := &pageVersions{byID: map[string]*verInfo{}}
	for _, v := range versions {
		vi := &verInfo{Version: v, base: v.Base}
		if vi.base == "" {
			vi.base = v.SnapshotID
		}
		// edit_ops 的各项分开读：一项的写法不认识不连累别的（steps 读不了当没有）。
		var keys map[string]json.RawMessage
		_ = json.Unmarshal(v.EditOps, &keys)
		var eo struct {
			Settings         json.RawMessage
			Steps            *[]imageedit.Step
			SourceSnapshotID string
			SourceVersionNo  *int64
		}
		eo.Settings = keys["settings"]
		_ = json.Unmarshal(keys["steps"], &eo.Steps)
		_ = json.Unmarshal(keys["source_snapshot_id"], &eo.SourceSnapshotID)
		_ = json.Unmarshal(keys["source_version_no"], &eo.SourceVersionNo)
		if (v.Type == SnapshotEdit || v.Type == SnapshotRestore) && len(eo.Settings) > 0 && string(eo.Settings) != "null" {
			st, err := imageedit.ParseSettings(eo.Settings)
			if err != nil {
				var ie *imageedit.Error
				msg := err.Error()
				if errors.As(err, &ie) {
					msg = ie.Msg
				}
				return nil, &imageedit.Error{Code: imageedit.CodeInvalidSettings,
					Msg: fmt.Sprintf("v%d 的修图参数这个客户端读不了（可能要升级客户端）：%s", v.VersionNo, msg)}
			}
			vi.st = st
		}
		if v.Type == SnapshotEdit && eo.Steps != nil {
			vi.steps, vi.hasSteps = *eo.Steps, true
		}
		if v.Type == SnapshotRestore {
			vi.source, vi.sourceNo = eo.SourceSnapshotID, eo.SourceVersionNo
			if vi.source == "" {
				vi.source = v.Parent
			}
		}
		pv.list = append(pv.list, vi)
		pv.byID[v.SnapshotID] = vi
	}
	slices.SortStableFunc(pv.list, func(a, b *verInfo) int { return cmp.Compare(a.VersionNo, b.VersionNo) })
	for _, vi := range pv.list {
		if b := pv.byID[vi.base]; b != nil && b.Width > 0 && b.Height > 0 {
			vi.w, vi.h = b.Width, b.Height
			vi.geo = imageedit.NewGeometry(vi.st, vi.w, vi.h)
		}
	}
	return pv, nil
}

// versionSteps 是一版的 VersionSteps；sides 不为 nil 时每步带上画在两边的位置（imageops_compare）。
func (pv *pageVersions) versionSteps(v *verInfo, sides *markSides) VersionSteps {
	out := VersionSteps{SnapshotID: v.SnapshotID, VersionNo: v.VersionNo, SnapshotType: v.Type, BaseSnapshotID: v.base,
		Steps: []StepInfo{}}
	if p := pv.byID[v.Parent]; p != nil {
		n := p.VersionNo
		out.ParentVersionNo = &n
	}
	if v.Type == SnapshotRestore {
		if v.sourceNo != nil {
			n := *v.sourceNo
			out.RestoredFrom = &n
		} else if s := pv.byID[v.source]; s != nil {
			n := s.VersionNo
			out.RestoredFrom = &n
		}
	}
	inferred, steps := pv.stepsOf(v, 0)
	out.Inferred = inferred
	for _, s := range steps {
		info := s.StepInfo
		if sides != nil {
			info.Marks = sides.place(s.marks, v.base) // restore 的几步是被恢复那一版的，原图一样
		}
		out.Steps = append(out.Steps, info)
	}
	return out
}

// stepCalc 是算出来的一步：给页面的部分和它的位置（还没换到两边）。
type stepCalc struct {
	StepInfo
	marks []markSource
}

// stepsOf 是一版的几步（见文件开头）。restore 取被恢复那一版的（depth 防止恢复链绕圈）。
func (pv *pageVersions) stepsOf(v *verInfo, depth int) (inferred bool, steps []stepCalc) {
	switch v.Type {
	case SnapshotRestore:
		if s := pv.byID[v.source]; s != nil && s != v && depth < 16 {
			return pv.stepsOf(s, depth+1)
		}
		return false, nil
	case SnapshotEdit:
	default:
		return false, nil
	}
	cur := frame{st: v.st, geo: v.geo, w: v.w, h: v.h}
	prev := frame{w: v.w, h: v.h}
	if p := pv.byID[v.Parent]; p != nil {
		prev.st = p.st
	}
	if v.geo != nil {
		prev.geo = imageedit.NewGeometry(prev.st, v.w, v.h)
	}
	// 记下的几步里有改照片框、章框的：photos、seals 的变化算在它们上面。
	var own boxOwners
	for _, s := range v.steps {
		own.photos = own.photos || s.Type == imageops.TypePhotoBoxes
		own.seals = own.seals || s.Type == imageops.TypeSealBoxes
	}
	diffs := map[string]groupResult{}
	diffOf := func(g string) groupResult {
		r, ok := diffs[g]
		if !ok {
			r = compareGroup(g, prev, cur, own)
			diffs[g] = r
		}
		return r
	}
	if !v.hasSteps {
		for _, g := range groupOrder {
			if r := diffOf(g); r.change != ChangeNone {
				steps = append(steps, r.step(typeFor(g, prev.st, cur.st), nil, false))
			}
		}
		return true, steps
	}
	last := map[string]int{} // 每种参数记下的最后一步（一键处理算它改到的那几种）
	for i, s := range v.steps {
		if s.Type == imageops.TypeDoc {
			for _, g := range docGroups {
				last[g] = i
			}
		}
		last[groupOf(s.Type)] = i
	}
	for i, s := range v.steps {
		status := s.Status
		g := groupOf(s.Type)
		var sc stepCalc
		if s.Type == imageops.TypeDoc {
			sc = docStep(diffOf, last, i, &status)
		} else if !imageops.KnownType(s.Type) || last[g] != i {
			sc = stepCalc{StepInfo: StepInfo{Type: s.Type, Status: &status, Change: ChangeNone, Page: pageTypes[s.Type]}}
		} else {
			sc = diffOf(g).step(s.Type, &status, false)
		}
		sc.Undetected = s.Undetected
		steps = append(steps, sc)
	}
	for _, g := range groupOrder {
		if _, recorded := last[g]; !recorded {
			if r := diffOf(g); r.change != ChangeNone {
				steps = append(steps, r.step(typeFor(g, prev.st, cur.st), nil, true))
			}
		}
	}
	return false, steps
}

// docGroups 是一键处理改到的几种参数（它展开成的操作的参数，imageops.DocTypes；按 groupOrder 的先后）：这一版记了一键处理时，
// 它们的变化算在它上面（之后又记了同一种的，算在后面那一步上）。
var docGroups = func() []string {
	in := map[string]bool{}
	for _, t := range imageops.DocTypes() {
		in[groupOf(t)] = true
	}
	return slices.DeleteFunc(slices.Clone(groupOrder), func(g string) bool { return !in[g] })
}()

// docStep 是一键处理那一步（第 i 步）：算在它上面的几种参数里有变化的就是 changed，位置是它们的位置合起来。
func docStep(diffOf func(string) groupResult, last map[string]int, i int, status *string) stepCalc {
	sc := stepCalc{StepInfo: StepInfo{Type: imageops.TypeDoc, Status: status, Change: ChangeNone}}
	for _, g := range docGroups {
		if last[g] != i {
			continue
		}
		if r := diffOf(g); r.change != ChangeNone {
			sc.Change = ChangeChanged
			sc.marks = append(sc.marks, r.marks...)
		}
	}
	return sc
}

// typeFor 是按参数推出的一步（inferred、extra）用哪种操作写：纠斜、裁剪按 auto 分自动的和手动的（去掉了的看上一版的）。
func typeFor(g string, prev, cur imageedit.Settings) string {
	switch g {
	case groupDeskew:
		d := cur.Deskew
		if d == nil {
			d = prev.Deskew
		}
		if d != nil && !d.Auto {
			return imageops.TypeDeskewBy
		}
		return imageops.TypeDeskew
	case groupCrop:
		c := cur.Crop
		if c == nil {
			c = prev.Crop
		}
		if c != nil && c.Auto {
			return imageops.TypeCropAuto
		}
		return imageops.TypeCrop
	}
	return g
}

// frame 是比参数的一边：参数、几何（nil：不知道原图的尺寸）、原图转正后的尺寸。
type frame struct {
	st   imageedit.Settings
	geo  *imageedit.Geometry
	w, h int
}

// groupResult 是一种参数和上一版比的结果。notPage：只改了 areas 那一组、整页那一项没变（StepInfo.Page 为 false）。
type groupResult struct {
	change  string
	detail  StepDetail
	marks   []markSource
	notPage bool
}

func (r groupResult) step(typ string, status *string, extra bool) stepCalc {
	return stepCalc{StepInfo: StepInfo{Type: typ, Status: status, Change: r.change, Page: pageTypes[typ] && !r.notPage,
		Detail: r.detail, Extra: extra}, marks: r.marks}
}

// boxOwners：记下的几步里有 photo_boxes（photos）、seal_boxes（seals）——照片框、章框的变化算在它们上面，背景白化、二值化、印章增强
// 只看各自的键（BRIDGE.md"同一种操作的参数怎么比"）。
type boxOwners struct{ photos, seals bool }

// changeOf：had、has 是上一版、这一版开着这一种，differ 是参数不一样。
func changeOf(had, has, differ bool) string {
	switch {
	case !differ:
		return ChangeNone
	case !had:
		return ChangeAdded
	case !has:
		return ChangeRemoved
	}
	return ChangeChanged
}

// compareGroup 比一种参数（BRIDGE.md"同一种操作的参数怎么比"）。own 是照片框、章框的变化算在哪（[boxOwners]）。
func compareGroup(g string, prev, cur frame, own boxOwners) groupResult {
	p, c := prev.st, cur.st
	var r groupResult
	switch g {
	case groupRotate:
		r.change = changeOf(p.Rotate != 0, c.Rotate != 0, p.Rotate != c.Rotate)
		r.detail.Rotate = ptrTo((c.Rotate - p.Rotate + 360) % 360)
	case groupDeskew:
		a, b := p.Deskew.Degrees(), c.Deskew.Degrees()
		r.change = changeOf(a != 0, b != 0, a != b)
		r.detail.Angle = ptrTo(b)
	case imageops.TypeDewarp:
		r.change = changeOf(p.Dewarp != nil, c.Dewarp != nil, !p.Dewarp.Equal(c.Dewarp))
		if r.change != ChangeNone {
			if c.Dewarp != nil {
				r.marks = append(r.marks, gridMark(cur, false))
			} else {
				r.marks = append(r.marks, gridMark(prev, true))
			}
		}
	case groupCrop:
		pc, cc := unrotated(prev).Crop, unrotated(cur).Crop
		same := (pc == nil) == (cc == nil) && (pc == nil || cropKey(pc) == cropKey(cc))
		r.change = changeOf(p.Crop != nil, c.Crop != nil, !same)
		if c.Crop != nil {
			r.detail.Mode = ptrTo(c.Crop.Mode)
		}
		if r.change != ChangeNone {
			if c.Crop != nil {
				r.marks = append(r.marks, keepMark(cur, c.Crop, false))
			} else {
				r.marks = append(r.marks, keepMark(prev, p.Crop, true))
			}
		}
	case imageops.TypeHoles, imageops.TypeErase:
		auto := g == imageops.TypeHoles
		added, removed := eraseDiff(prev, cur, auto)
		had := slices.ContainsFunc(p.Erase, func(e imageedit.EraseBox) bool { return e.Auto == auto })
		has := slices.ContainsFunc(c.Erase, func(e imageedit.EraseBox) bool { return e.Auto == auto })
		r.change = changeOf(had, has, len(added)+len(removed) > 0)
		if r.change != ChangeNone {
			r.detail.Added, r.detail.Removed = ptrTo(len(added)), ptrTo(len(removed))
		}
		for _, e := range added {
			r.marks = append(r.marks, settingsBox(cur, e, false))
		}
		for _, e := range removed {
			r.marks = append(r.marks, settingsBox(prev, e, true))
		}
	case imageops.TypeSpine:
		r.change = changeOf(p.Spine, c.Spine, p.Spine != c.Spine)
	case imageops.TypeEdge:
		r.change = changeOf(p.Edge, c.Edge, p.Edge != c.Edge)
	case imageops.TypeFlatten:
		r.change = changeOf(p.Flatten != nil, c.Flatten != nil, (p.Flatten == nil) != (c.Flatten == nil) || p.Flatten != nil && *p.Flatten != *c.Flatten)
	case imageops.TypeGrayscale:
		r.change = changeOf(p.Grayscale, c.Grayscale, p.Grayscale != c.Grayscale)
	case imageops.TypeDespeckle, imageops.TypeTextEnhance, imageops.TypeSharpen:
		a, b := levelOf(p, g), levelOf(c, g)
		r = compareAreas(g, p, c, a != nil, b != nil, strOf(a) != strOf(b))
		r.detail.Level = b
	case imageops.TypeWhiten, imageops.TypeBinarize:
		r = compareBoxed(g, prev, cur, own.photos)
	case imageops.TypeSeal:
		r = compareBoxed(g, prev, cur, own.seals)
	case imageops.TypeAdjust:
		r = compareAreas(g, p, c, p.Adjust != nil, c.Adjust != nil, adjustOf(p) != adjustOf(c))
		if a := c.Adjust; a != nil {
			r.detail.Brightness, r.detail.Contrast = ptrTo(a.Brightness), ptrTo(a.Contrast)
		}
	case imageops.TypePhotoBoxes:
		r = compareEdited(p.Photos, c.Photos)
	case imageops.TypeSealBoxes:
		r = compareEdited(p.Seals, c.Seals)
	default:
		r.change = ChangeNone
	}
	return r
}

// compareAreas 比去噪点、文字增强、锐化、亮度对比度：整页那一项（had、has：上一版、这一版开着；pageDiff：不一样）加上
// areas 里同名的那一组（逐项比：框和档或亮度、对比度，不看先后）。areas 那一组变了时 detail 的 added、removed 是加的、去掉的框数，
// 位置是这些框（原图坐标）；只改了那一组（整页那一项没变）的 notPage。
func compareAreas(g string, p, c imageedit.Settings, had, has, pageDiff bool) groupResult {
	pa, ca := areaItems(p, g), areaItems(c, g)
	added, removed := itemDiff(pa, ca)
	var r groupResult
	r.change = changeOf(had || len(pa) > 0, has || len(ca) > 0, pageDiff || len(added)+len(removed) > 0)
	if len(added)+len(removed) > 0 {
		r.notPage = !pageDiff
		r.detail.Added, r.detail.Removed = ptrTo(len(added)), ptrTo(len(removed))
	}
	for _, it := range added {
		r.marks = append(r.marks, originalBox(it.box, false))
	}
	for _, it := range removed {
		r.marks = append(r.marks, originalBox(it.box, true))
	}
	return r
}

// areaItem 是 areas 里的一项：框，和档或亮度、对比度（比的时候一起比）。
type areaItem struct {
	box        raster.Box
	level      string
	brightness int
	contrast   int
}

// areaItems 是 st 的 areas 里 g 那一组。
func areaItems(st imageedit.Settings, g string) []areaItem {
	a := st.Areas
	if a == nil {
		return nil
	}
	var out []areaItem
	var list []imageedit.AreaLevel
	switch g {
	case imageops.TypeTextEnhance:
		list = a.TextEnhance
	case imageops.TypeDespeckle:
		list = a.Despeckle
	case imageops.TypeSharpen:
		list = a.Sharpen
	case imageops.TypeAdjust:
		for _, b := range a.Adjust {
			out = append(out, areaItem{box: b.Box(), brightness: b.Brightness, contrast: b.Contrast})
		}
	}
	for _, b := range list {
		out = append(out, areaItem{box: b.Box(), level: b.Level})
	}
	return out
}

// itemDiff 是 cur 比 prev 加的、去掉的项（不看先后；去掉的按位置排）。
func itemDiff(prev, cur []areaItem) (added, removed []areaItem) {
	count := map[areaItem]int{}
	for _, it := range prev {
		count[it]++
	}
	for _, it := range cur {
		if count[it] > 0 {
			count[it]--
		} else {
			added = append(added, it)
		}
	}
	for _, it := range prev { // 按 prev 的先后数出剩下的
		if count[it] > 0 {
			count[it]--
			removed = append(removed, it)
		}
	}
	return added, removed
}

// compareEdited 比改照片框、章框的一步（photo_boxes、seal_boxes）：加的、去掉的框（不看先后）；位置是这些框。
func compareEdited(pb, cb []raster.Box) groupResult {
	added, removed := boxDiff(pb, cb)
	var r groupResult
	r.change = changeOf(len(pb) > 0, len(cb) > 0, len(added)+len(removed) > 0)
	if r.change == ChangeNone {
		return r
	}
	r.detail.Added, r.detail.Removed = ptrTo(len(added)), ptrTo(len(removed))
	for _, b := range added {
		r.marks = append(r.marks, originalBox(b, false))
	}
	for _, b := range removed {
		r.marks = append(r.marks, originalBox(b, true))
	}
	return r
}

// compareBoxed 比带框的几种：印章增强和章框（seals：没有和 [] 不一样），背景白化、二值化和照片框（photos：没有和 [] 一样）。
// 框变了只在这一种开着（上一版或这一版）时才算它变了；位置是这一版的框（开着时）和去掉的框。boxesOwned：框的变化算在改框的那一步上
// （[boxOwners]），这里只看自己的键，位置不画去掉的框。
func compareBoxed(g string, prev, cur frame, boxesOwned bool) groupResult {
	p, c := prev.st, cur.st
	var had, has bool
	var differ bool
	var pb, cb []raster.Box
	sameBoxes := func() bool {
		if g == imageops.TypeSeal && (pb == nil) != (cb == nil) {
			return false
		}
		added, removed := boxDiff(pb, cb)
		return len(added)+len(removed) == 0
	}
	switch g {
	case imageops.TypeSeal:
		had, has, pb, cb = p.Seal != nil, c.Seal != nil, p.Seals, c.Seals
		differ = strOf(p.Seal) != strOf(c.Seal)
	case imageops.TypeWhiten:
		had, has, pb, cb = p.Whiten != nil, c.Whiten != nil, p.Photos, c.Photos
		differ = strOf(p.Whiten) != strOf(c.Whiten)
	case imageops.TypeBinarize:
		had, has, pb, cb = p.Binarize != nil, c.Binarize != nil, p.Photos, c.Photos
		differ = (p.Binarize == nil) != (c.Binarize == nil) || (had && p.Binarize.Threshold != c.Binarize.Threshold)
	}
	differ = differ || (!boxesOwned && (had || has) && !sameBoxes())
	var r groupResult
	r.change = changeOf(had, has, differ)
	switch g {
	case imageops.TypeSeal:
		r.detail.Level = c.Seal
	case imageops.TypeWhiten:
		r.detail.Level = c.Whiten
	case imageops.TypeBinarize:
		if c.Binarize != nil {
			r.detail.Threshold = ptrTo(c.Binarize.Threshold)
		}
	}
	if r.change == ChangeNone {
		return r
	}
	_, removed := boxDiff(pb, cb)
	if boxesOwned {
		removed = nil
	}
	if has && len(cb) > 0 {
		r.detail.Added = ptrTo(len(cb))
		for _, b := range cb {
			r.marks = append(r.marks, originalBox(b, false))
		}
	}
	if len(removed) > 0 {
		r.detail.Removed = ptrTo(len(removed))
		for _, b := range removed {
			r.marks = append(r.marks, originalBox(b, true))
		}
	}
	return r
}

// unrotated 是 f 的参数转回 rotate 0 的坐标系（框跟着转，同 [imageedit.RotateSettings]）：转了方向的两版的框按这个比（左转之后
// 擦除框的数值变了，框的还是同一块）。不知道原图的尺寸时原样。
func unrotated(f frame) imageedit.Settings {
	if f.w <= 0 || f.h <= 0 || f.st.Rotate == 0 {
		return f.st
	}
	return imageedit.RotateSettings(f.st, 360-f.st.Rotate, f.w, f.h)
}

func cropKey(c *imageedit.Crop) [5]any { return [5]any{c.X, c.Y, c.W, c.H, c.Mode} }

// eraseDiff 是 auto（找装订孔的）或手画的擦除框里这一版加的、去掉的（各自坐标系里的框；按 rotate 0 的坐标系比，不看先后）。
func eraseDiff(prev, cur frame, auto bool) (added, removed []imageedit.EraseBox) {
	pick := func(f frame) (raw []imageedit.EraseBox, key [][4]int) {
		u := unrotated(f)
		for i, e := range f.st.Erase {
			if e.Auto == auto {
				k := u.Erase[i]
				raw, key = append(raw, e), append(key, [4]int{k.X, k.Y, k.W, k.H})
			}
		}
		return raw, key
	}
	pr, pk := pick(prev)
	cr, ck := pick(cur)
	for _, i := range unmatched(pk, ck) {
		added = append(added, cr[i])
	}
	for _, i := range unmatched(ck, pk) {
		removed = append(removed, pr[i])
	}
	return added, removed
}

// boxDiff 是原图坐标的两组框（章框、照片框）里 cur 加的、去掉的（不看先后）。
func boxDiff(prev, cur []raster.Box) (added, removed []raster.Box) {
	for _, i := range unmatched(prev, cur) {
		added = append(added, cur[i])
	}
	for _, i := range unmatched(cur, prev) {
		removed = append(removed, prev[i])
	}
	slices.SortFunc(removed, func(a, b raster.Box) int {
		return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X), cmp.Compare(a.W, b.W), cmp.Compare(a.H, b.H))
	})
	return added, removed
}

// unmatched 是 b 里在 a 中配不上的下标（按值一一配对：a 里的每个只配 b 里的一个；不看先后）。
func unmatched[K comparable](a, b []K) []int {
	count := map[K]int{}
	for _, k := range a {
		count[k]++
	}
	var out []int
	for i, k := range b {
		if count[k] > 0 {
			count[k]--
		} else {
			out = append(out, i)
		}
	}
	return out
}

func levelOf(st imageedit.Settings, g string) *string {
	switch g {
	case imageops.TypeDespeckle:
		return st.Despeckle
	case imageops.TypeTextEnhance:
		return st.TextEnhance
	case imageops.TypeSharpen:
		return st.Sharpen
	}
	return nil
}

func adjustOf(st imageedit.Settings) imageedit.Adjust {
	if st.Adjust == nil {
		return imageedit.Adjust{}
	}
	return *st.Adjust
}

func strOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrTo[T any](v T) *T { return &v }
