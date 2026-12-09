package user

import (
	"strings"
	"testing"
)

func TestNormalizeUsername(t *testing.T) {
	for _, bad := range []string{"", "  ", "a b", "a\tb", strings.Repeat("a", maxUsernameChars+1)} {
		if _, err := normalizeUsername(bad); err == nil {
			t.Errorf("%q 应该不合格", bad)
		}
	}
	if got, err := normalizeUsername(" Alice "); err != nil || got != "Alice" {
		t.Fatalf("去首尾空白、保留大小写：%q, %v", got, err)
	}
	if _, err := normalizeUsername(strings.Repeat("名", maxUsernameChars)); err != nil {
		t.Fatalf("%d 个字符（按码点算）应该可以：%v", maxUsernameChars, err)
	}
}

func TestNormalizeDisplayName(t *testing.T) {
	for _, bad := range []string{" ", "a\nb", strings.Repeat("名", maxDisplayNameChars+1)} {
		if _, err := normalizeDisplayName(bad); err == nil {
			t.Errorf("%q 应该不合格", bad)
		}
	}
	if got, err := normalizeDisplayName(" 爱丽丝 王 "); err != nil || got != "爱丽丝 王" {
		t.Fatalf("去首尾空白、中间的空格可以：%q, %v", got, err)
	}
}

func TestCheckPasswordLength(t *testing.T) {
	cases := []struct {
		v  string
		ok bool
	}{
		{"12345", false},
		{"123456", true},
		{"      ", true}, // 原样使用，不去空白
		{"密码密码密码", true},
		{strings.Repeat("a", maxPasswordChars), true},
		{strings.Repeat("a", maxPasswordChars+1), false},
	}
	for _, c := range cases {
		if err := checkPassword(c.v); (err == nil) != c.ok {
			t.Errorf("%.10q（%d 字）：err = %v", c.v, len([]rune(c.v)), err)
		}
	}
}
