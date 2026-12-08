package apitest

import (
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"testing"

	"doclite/server/internal/config"
)

// TestMain 在跑测试之前：
//   - 读 server/.env（不存在就跳过；已经有的环境变量不覆盖），测试的连接参数（TEST_DATABASE_URL、TEST_S3_*）和 server
//     写在同一个文件里，每个 worktree 拷一份 .env 就能跑；
//   - 没在命令行给 -parallel 时，同时跑的测试最多 TEST_PARALLEL 个；不设置时测试库在本机（M24-1，Docker 里的 test-pg）
//     为 CPU 核数，在远程为 4（远程的库和别的业务共用连接上限，每个测试有自己的连接池，见 testPoolMaxConns）。
func TestMain(m *testing.M) {
	if err := config.LoadDotEnv("../.env"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	flag.Parse()
	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "test.parallel" {
			explicit = true
		}
	})
	if !explicit {
		n := 4
		if isLocalTestDB() {
			n = runtime.NumCPU()
		}
		if v, err := strconv.Atoi(os.Getenv("TEST_PARALLEL")); err == nil && v > 0 {
			n = v
		}
		if err := flag.Set("test.parallel", strconv.Itoa(n)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

// isLocalTestDB：测试库是不是在本机（回环地址）。
func isLocalTestDB() bool {
	u, err := url.Parse(testDatabaseURL())
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}
