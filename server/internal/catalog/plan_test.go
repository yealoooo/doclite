package catalog

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

// 重新归档：来源文件夹不能归档成一件的原因按顺序取第一个。
func TestResealProblem(t *testing.T) {
	tests := []struct {
		name    string
		deleted bool
		fs      folderState
		code    string // 空：能重新归档
	}{
		{"正常", false, folderState{Files: 3}, ""},
		{"删了（先于其余）", true, folderState{Subfolders: 1}, "folder_deleted"},
		{"有子文件夹（先于空）", false, folderState{Subfolders: 2}, skipHasSubfolders},
		{"空了", false, folderState{}, skipEmpty},
		{"页太多", false, folderState{Files: MaxItemPages + 1}, skipTooManyPages},
		{"正好上限", false, folderState{Files: MaxItemPages}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := resealProblem(&folderNode{Name: "卷一", Deleted: tc.deleted}, &tc.fs)
			got := ""
			if p != nil {
				got = p.Code
			}
			if got != tc.code {
				t.Errorf("得到 %q，要 %q", got, tc.code)
			}
		})
	}
}

// 重新归档的对比：新增按新页号、去掉和挪动按原页号；查不到的文件只有 id。
func TestFillResealDiff(t *testing.T) {
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	current := []curPage{{FileID: a, PageNo: 1}, {FileID: b, PageNo: 2}, {FileID: c, PageNo: 3}}
	p := planPages(current, []uuid.UUID{c, a, d}) // b 去掉，d 新增，a、c 换了先后（算 a 挪动过）
	info := map[uuid.UUID]*pageFile{
		b: {FileName: "b.jpg", Live: false},
		c: {FileName: "c.jpg", Live: true},
		d: {FileName: "d.jpg", Live: true, VersionNo: 2},
	}
	pv := &ResealPreview{}
	fillResealDiff(pv, &p, info)
	if len(pv.Added) != 1 || pv.Added[0].FileID != d || pv.Added[0].PageNo != 3 || pv.Added[0].VersionNo != 2 {
		t.Errorf("新增：%+v", pv.Added)
	}
	if len(pv.Removed) != 1 || pv.Removed[0].FileID != b || pv.Removed[0].PageNo != 2 || !pv.Removed[0].Deleted {
		t.Errorf("去掉：%+v", pv.Removed)
	}
	if len(pv.Moved) != 1 || pv.Moved[0].FileID != a || pv.Moved[0].FromPage != 1 || pv.Moved[0].ToPage != 2 ||
		pv.Moved[0].FileName != "" {
		t.Errorf("挪动：%+v", pv.Moved)
	}
}

// 归档：按顺序分成能归档的和跳过的；文件夹本身合格、但有文件还在别的条目里的也跳过（file_cataloged，带那一件）。
func TestSortArchiveFolders(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	list := []*folderNode{{ID: ids[0], Name: "一"}, {ID: ids[1], Name: "二"}, {ID: ids[2], Name: "三"}, {ID: ids[3], Name: "四"}}
	states := map[uuid.UUID]*folderState{
		ids[0]: {Files: 3},
		ids[1]: {Files: 0},
		ids[2]: {Files: 2},
		ids[3]: {Files: 4, SourceOf: &archivedAs{ItemNo: 7}},
	}
	elsewhere := map[uuid.UUID]*fileElsewhere{ids[2]: {FileName: "x.jpg", archivedAs: archivedAs{ItemNo: 5}}}
	got := sortArchiveFolders(list, states, map[uuid.UUID]string{ids[0]: "根/一"}, elsewhere)
	if len(got.cands) != 1 || got.cands[0].ID != ids[0] || got.pages != 3 || len(got.items) != 1 ||
		got.items[0].Title != "一" || got.items[0].FolderPath != "根/一" {
		t.Errorf("能归档的：%+v", got)
	}
	var reasons []string
	for _, s := range got.skipped {
		reasons = append(reasons, s.Reason)
	}
	if !slices.Equal(reasons, []string{skipEmpty, skipFileCataloged, skipArchived}) {
		t.Errorf("跳过的原因：%v", reasons)
	}
	if it := got.skipped[1].Item; it == nil || it.ItemNo != 5 {
		t.Errorf("file_cataloged 要带文件还在的那一件：%+v", it)
	}
}

// 改节点的审计：只留变了的项；换了上级是 move；改后带重算件数，撞号的有才写。
func TestCategoryUpdateAudit(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	before := &catRow{ParentID: &p1, PathCode: "00001.00001.", CategoryType: "year", CategoryCode: "2020", CategoryName: "2020 年"}
	renamed := *before
	renamed.CategoryName = "二〇二〇年"
	action, b, a := categoryUpdateAudit(before, &renamed, "根/2020 年", "根/二〇二〇年", renumberResult{})
	if action != "update" || len(b) != 2 || b["category_name"] != "2020 年" || a["category_path"] != "根/二〇二〇年" ||
		a["renumbered"] != 0 || a["archive_no_conflicts"] != nil {
		t.Errorf("改名：%s %v %v", action, b, a)
	}

	moved := *before
	moved.ParentID, moved.PathCode = &p2, "00001.00002.00001."
	action, b, a = categoryUpdateAudit(before, &moved, "根/2020 年", "根/文书/2020 年",
		renumberResult{Changed: []uuid.UUID{uuid.New()}, Conflicts: 1})
	if action != "move" || b["parent_id"] != p1.String() || a["parent_id"] != p2.String() || a["renumbered"] != 1 ||
		a["archive_no_conflicts"] != 1 || b["category_name"] != nil {
		t.Errorf("移动：%s %v %v", action, b, a)
	}
}

func TestCategoryDiffChanges(t *testing.T) {
	tests := []struct {
		d    categoryDiff
		want []string
	}{
		{categoryDiff{nameChanged: true}, nil},
		{categoryDiff{codeChanged: true}, []string{"category_code"}},
		{categoryDiff{move: true, codeChanged: true, typeChgd: true}, []string{"move", "category_code", "category_type"}},
	}
	for _, tc := range tests {
		if got := tc.d.changes(); !slices.Equal(got, tc.want) {
			t.Errorf("%+v：%v", tc.d, got)
		}
	}
}
