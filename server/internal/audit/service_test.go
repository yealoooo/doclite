package audit

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseFilter(t *testing.T) {
	for _, q := range []string{"limit=0", "limit=201", "limit=x", "cursor=0", "cursor=abc", "from=2026-10-16",
		"to=yesterday", "operator_id=1", "project_id=x", "target_type=" + strings.Repeat("a", 65), "action=" + strings.Repeat("a", 65)} {
		if _, err := ParseFilter(httptest.NewRequest("GET", "/api/system/audit-logs?"+q, nil)); err == nil {
			t.Errorf("%s：应 400", q)
		}
	}
	f, err := ParseFilter(httptest.NewRequest("GET", "/x", nil))
	if err != nil || f.Limit != DefaultLimit || f.From != nil || f.Cursor != 0 {
		t.Errorf("默认值：%+v %v", f, err)
	}
	f, err = ParseFilter(httptest.NewRequest("GET", "/x?limit=200&cursor=7&from=2026-10-16T00:00:00%2B08:00"+
		"&project_id=0190c7c8-0000-7000-8000-000000000001&target_type=+user+&action=create", nil))
	if err != nil || f.Limit != 200 || f.Cursor != 7 || f.From == nil || f.From.UTC().Hour() != 16 || f.ProjectID == nil ||
		f.TargetType != "user" || f.Action != "create" {
		t.Errorf("各项：%+v %v", f, err)
	}
}
