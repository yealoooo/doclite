package storage

import (
	"strings"
	"testing"
)

func TestNormalizeProfileFields(t *testing.T) {
	type check func(string) (string, error)
	endpoint := func(v string) (string, error) { return normalizeEndpoint("endpoint", v) }
	public := func(v string) (string, error) {
		p, err := normalizePublicEndpoint(v)
		if p == nil {
			return "", err
		}
		return *p, err
	}
	for _, c := range []struct {
		field string
		fn    check
		in    string
		want  string // 合法时规整后的值
		ok    bool
	}{
		{"profile_name", normalizeProfileName, " 主存储 ", "主存储", true},
		{"profile_name", normalizeProfileName, " ", "", false},
		{"profile_name", normalizeProfileName, strings.Repeat("名", 65), "", false},
		{"profile_name", normalizeProfileName, "a\x07", "", false},
		{"endpoint", endpoint, " http://127.0.0.1:8333 ", "http://127.0.0.1:8333", true},
		{"endpoint", endpoint, "http://127.0.0.1:8333/s3", "", false},
		{"endpoint", endpoint, "127.0.0.1:8333", "", false},
		{"endpoint", endpoint, "", "", false},
		{"public_endpoint", public, "", "", true},
		{"public_endpoint", public, "ftp://x", "", false},
		{"bucket", normalizeBucket, "doclite-1.a", "doclite-1.a", true},
		{"bucket", normalizeBucket, "Doclite", "", false},
		{"bucket", normalizeBucket, "ab", "", false},
		{"bucket", normalizeBucket, "-abc", "", false},
		{"bucket", normalizeBucket, "a..b", "", false},
		{"bucket", normalizeBucket, "192.168.1.1", "", false},
		{"region", normalizeRegion, "us-east_1", "us-east_1", true},
		{"region", normalizeRegion, "us east", "", false},
		{"region", normalizeRegion, "", "", false},
		{"path_prefix", normalizePathPrefix, "", "", true},
		{"path_prefix", normalizePathPrefix, "a/b.c_d-e/", "a/b.c_d-e/", true},
		{"path_prefix", normalizePathPrefix, "doclite", "", false},
		{"path_prefix", normalizePathPrefix, "/doclite/", "", false},
		{"path_prefix", normalizePathPrefix, "a//b/", "", false},
		{"path_prefix", normalizePathPrefix, "a b/", "", false},
		{"path_prefix", normalizePathPrefix, "../", "", false},
		{"path_prefix", normalizePathPrefix, strings.Repeat("a", 128) + "/", "", false},
		{"access_key", normalizeAccessKey, " key ", "key", true},
		{"access_key", normalizeAccessKey, "a b", "", false},
		{"secret_key", normalizeSecretKey, "", "", false},
		{"status", checkStatus, "readonly", "readonly", true},
		{"status", checkStatus, "gone", "", false},
	} {
		got, err := c.fn(c.in)
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("%s %q：%q %v", c.field, c.in, got, err)
		}
	}
	for h, ok := range map[int]bool{0: false, 1: true, 168: true, 169: false} {
		if _, err := checkURLExpireHours(h); (err == nil) != ok {
			t.Errorf("url_expire_hours %d：%v", h, err)
		}
	}
}
