// Package stale 是 API 测试清理残留（被强杀、超时的测试留下的库和 S3 前缀）时认库名、日期的规则：纯函数，不连数据库和 S3，
// 单元测试在这里；清理本身在 apitest/cleanup_test.go。
package stale

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Age 是残留多久才清理。
const Age = 6 * time.Hour

// DBPattern 是测试库的名字：`doclite_test_<16 位十六进制>`（模板库 doclite_test_tpl_… 不算）。
var DBPattern = regexp.MustCompile(`^doclite_test_[0-9a-f]{16}$`)

// nameTimeSince 是库名开始带建库时间的日子：前 8 位换算出来早于它的是以前的随机库名。
var nameTimeSince = time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC)

// DBName 是测试库的名字：`doclite_test_` + 建库时间（Unix 秒，8 位十六进制）+ 8 位随机十六进制。
func DBName(now time.Time) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return fmt.Sprintf("doclite_test_%08x%s", uint32(now.Unix()), hex.EncodeToString(b))
}

// DBCreatedAt 从库名读建库时间；不是 DBName 的格式（以前的随机库名）时 ok 为 false。
func DBCreatedAt(name string, now time.Time) (time.Time, bool) {
	if !DBPattern.MatchString(name) {
		return time.Time{}, false
	}
	sec, err := strconv.ParseUint(strings.TrimPrefix(name, "doclite_test_")[:8], 16, 32)
	if err != nil {
		return time.Time{}, false
	}
	t := time.Unix(int64(sec), 0)
	if t.Before(nameTimeSince) || t.After(now.Add(time.Hour)) {
		return time.Time{}, false
	}
	return t, true
}

// DateCutoff：`apitest/<日期>/` 的日期小于它的可以删（Age 之前那一刻的日期，本机时区，和测试的 S3 前缀一样）。
func DateCutoff(now time.Time) string { return now.Add(-Age).Format("20060102") }

// IsDate：s 是 `YYYYMMDD` 格式的日期。
func IsDate(s string) bool {
	if len(s) != 8 {
		return false
	}
	_, err := time.Parse("20060102", s)
	return err == nil
}
