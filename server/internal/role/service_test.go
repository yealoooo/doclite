package role

import (
	"strings"
	"testing"
)

func TestRoleCodePattern(t *testing.T) {
	for code, ok := range map[string]bool{
		"qc_lead": true, "q": true, "a" + strings.Repeat("b", 31): true,
		"QC": false, "2qc": false, "qc-lead": false, "_qc": false, "": false, "a" + strings.Repeat("b", 32): false,
	} {
		if roleCodePattern.MatchString(code) != ok {
			t.Errorf("%q：期望 %v", code, ok)
		}
	}
}

func TestNormalizeRoleName(t *testing.T) {
	for _, bad := range []string{"", " ", strings.Repeat("名", maxRoleNameChars+1)} {
		if _, err := normalizeName(bad); err == nil {
			t.Errorf("%q 应该不合格", bad)
		}
	}
	if got, err := normalizeName(" 质检组长 "); err != nil || got != "质检组长" {
		t.Fatalf("去首尾空白：%q, %v", got, err)
	}
}
