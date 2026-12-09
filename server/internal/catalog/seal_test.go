package catalog

import (
	"strings"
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
		{"页太多", false, folderState{Files: maxItemPages + 1}, skipTooManyPages},
		{"正好上限", false, folderState{Files: maxItemPages}, ""},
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

// 解除封存的原因：可以不给（空白当作没给）；去掉首尾空白；超长、有控制字符（换行、回车、制表符除外）400。
func TestNormalizeReason(t *testing.T) {
	long := strings.Repeat("因", maxUnsealReasonChars)
	tests := []struct {
		name string
		in   *string
		want *string
		bad  bool
	}{
		{"不给", nil, nil, false},
		{"空白", strPtr("  "), nil, false},
		{"去掉首尾空白", strPtr(" 改题名 "), strPtr("改题名"), false},
		{"正好最长", &long, &long, false},
		{"超长", strPtr(long + "因"), nil, true},
		{"换行可以", strPtr("a\nb"), strPtr("a\nb"), false},
		{"控制字符", strPtr("a\x00b"), nil, true},
	}
	for _, tt := range tests {
		got, err := normalizeReason(tt.in)
		if (err != nil) != tt.bad || (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
			t.Errorf("%s：%v, %v", tt.name, got, err)
		}
	}
}
