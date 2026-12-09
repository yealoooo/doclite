package export

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"doclite/server/internal/platform/httpx"
)

func TestParseRequestRejects(t *testing.T) {
	id := uuid.New().String()
	many := `["` + strings.TrimSuffix(strings.Repeat(id+`","`, maxScopeIDs+1), `","`) + `"]`
	for _, body := range []string{
		`{"scope_type":"category","scope_ids":["` + id + `"],"resubmit_of":"` + id + `","export_format":"pdf"}`,
		`{"export_format":"pdf"}`,
		`{"scope_type":"category","scope_ids":[],"export_format":"pdf"}`,
		`{"scope_ids":["` + id + `"],"export_format":"pdf"}`,
		`{"scope_type":"folder","scope_ids":["` + id + `"],"export_format":"pdf"}`,
		`{"scope_type":"category","scope_ids":["` + id + `"]}`,
		`{"scope_type":"category","scope_ids":["` + id + `"],"export_format":"pdf_ocr"}`,
		`{"scope_type":"category","scope_ids":["` + id + `"],"export_format":"zip"}`,
		`{"scope_type":"category","resubmit_of":"` + id + `","export_format":"pdf"}`,
		`{"scope_type":"item","scope_ids":` + many + `,"export_format":"pdf"}`,
	} {
		var b RequestBody
		if err := json.Unmarshal([]byte(body), &b); err != nil {
			t.Fatal(err)
		}
		var he *httpx.Error
		if _, err := parseRequest(&b); !errors.As(err, &he) || he.Code != httpx.CodeInvalidInput {
			t.Errorf("%.120s：err = %v，期望 invalid_input", body, err)
		}
	}
}

func TestParseRequestDefaultsAndDedup(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	format, scope := "images", "item"
	r, err := parseRequest(&RequestBody{ScopeType: &scope, ScopeIDs: []uuid.UUID{b, a, b}, ExportFormat: &format})
	if err != nil || !r.OnlyApproved || r.OnlyReady || !slices.Equal(r.ScopeIDs, []uuid.UUID{b, a}) || string(r.Format) != "images" {
		t.Fatalf("parseRequest = %+v, %v", r, err)
	}
	// 补交：范围是条目，scope_type 可以不给。
	r, err = parseRequest(&RequestBody{ResubmitOf: &a, ExportFormat: &format})
	if err != nil || r.ScopeType != scopeTypeItem || *r.ResubmitOf != a {
		t.Fatalf("补交：%+v, %v", r, err)
	}
}
