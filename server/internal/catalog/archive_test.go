package catalog

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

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
