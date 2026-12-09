package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestParsePage(t *testing.T) {
	cases := []struct {
		query          string
		page, pageSize int // 0 表示 400
	}{
		{"", 1, defaultPageSize},
		{"page=2&page_size=3", 2, 3},
		{"page=%201%20&page_size=100", 1, 100},
		{"page=0", 0, 0},
		{"page=x", 0, 0},
		{"page=1000001", 0, 0},
		{"page_size=0", 0, 0},
		{"page_size=101", 0, 0},
		{"page_size=1.5", 0, 0},
	}
	for _, c := range cases {
		p, err := ParsePage(httptest.NewRequest("GET", "/?"+c.query, nil))
		if c.page == 0 {
			if e, ok := err.(*Error); !ok || e.Code != CodeInvalidInput {
				t.Errorf("%q：err = %v，期望 invalid_input", c.query, err)
			}
			continue
		}
		if err != nil || p.Page != c.page || p.PageSize != c.pageSize {
			t.Errorf("%q：%+v, %v", c.query, p, err)
		}
	}
}
