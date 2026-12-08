package stale

import (
	"fmt"
	"testing"
	"time"
)

// TestRules：清理残留时怎么认库名和日期。
func TestRules(t *testing.T) {
	now := time.Date(2026, 10, 17, 5, 0, 0, 0, time.Local)
	name := DBName(now.Add(-time.Hour))
	if !DBPattern.MatchString(name) {
		t.Fatalf("库名 %s 不是 doclite_test_<16 位十六进制>", name)
	}
	if at, ok := DBCreatedAt(name, now); !ok || !at.Equal(now.Add(-time.Hour)) {
		t.Fatalf("从 %s 读出的建库时间：%v %v", name, at, ok)
	}
	// 以前的随机库名（前 8 位换算出来不在合理范围里）、模板库、别的库都不认。
	for _, n := range []string{"doclite_test_0000000012345678", "doclite_test_ffffffff12345678", "doclite_test_tpl_3e3d5dcd7812679e",
		"doclite_test", "doclite_dev", "castoon", "doclite_test_" + fmt.Sprintf("%08x", uint32(now.Add(2*time.Hour).Unix())) + "00000000"} {
		if _, ok := DBCreatedAt(n, now); ok {
			t.Errorf("%s 不该按库名算建库时间", n)
		}
	}
	// 5 点：昨天（17 日的前一天）的前缀还不删，前天的删；7 点以后昨天的也删。
	if got := DateCutoff(now); got != "20261016" {
		t.Errorf("5 点的分界 %s", got)
	}
	if got := DateCutoff(now.Add(2 * time.Hour)); got != "20261017" {
		t.Errorf("7 点的分界 %s", got)
	}
	if !IsDate("20261016") || IsDate("2026101") || IsDate("TestUplo") || IsDate("20261341") {
		t.Error("IsDate")
	}
}
