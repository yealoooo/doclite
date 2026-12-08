package storage

import (
	"fmt"
	"testing"
)

// 收结果：按取出的顺序，只有从头连续做完的那一段推进 cursor、计入失败；空档后面的先放着。
func TestSegmentAdvancesContiguously(t *testing.T) {
	ok := func(seq int) migrateDone { return migrateDone{seq: seq, key: fmt.Sprintf("k%d", seq)} }
	bad := func(seq, snaps int) migrateDone {
		d := ok(seq)
		d.res.failure = &MigrationFailure{StorageKey: d.key, SnapshotCount: snaps}
		return d
	}
	tests := []struct {
		name       string
		in         []migrateDone
		cursor     string
		failed     int
		failedObjs int
	}{
		{"按顺序", []migrateDone{ok(0), ok(1), ok(2)}, "k2", 0, 0},
		{"空档前停住", []migrateDone{ok(0), ok(2), bad(3, 5)}, "k0", 0, 0},
		{"补上空档一起推进", []migrateDone{ok(1), bad(2, 3), ok(0)}, "k2", 3, 1},
		{"头一个没到", []migrateDone{ok(1), ok(2)}, "", 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var st migrateState
			seg := newSegment()
			for _, d := range tc.in {
				seg.add(&st, d)
			}
			if st.Cursor != tc.cursor || st.Failed != tc.failed || st.FailedObjects != tc.failedObjs ||
				len(st.Failures) != tc.failedObjs {
				t.Errorf("得到 %+v", st)
			}
		})
	}
}

// 失败清单只留 migrateFailuresKept 个，失败数照样全数。
func TestSegmentTruncatesFailures(t *testing.T) {
	var st migrateState
	seg := newSegment()
	n := migrateFailuresKept + 3
	for i := range n {
		seg.add(&st, migrateDone{seq: i, key: fmt.Sprint(i), res: keyResult{failure: &MigrationFailure{SnapshotCount: 2}}})
	}
	if len(st.Failures) != migrateFailuresKept || !st.FailuresTruncated || st.FailedObjects != n || st.Failed != 2*n {
		t.Errorf("清单 %d 个、截断 %v、对象 %d、快照 %d", len(st.Failures), st.FailuresTruncated, st.FailedObjects, st.Failed)
	}
}
