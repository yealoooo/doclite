package editsvc

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/membudget"
)

// testOptions 是 newTestService 的选项。
type testOptions struct {
	// server 是服务器地址（空：还没配置）。
	server string
	// layout：装版面检测器（带会话调服务端找印章、照片）。
	layout bool
	// log 为 nil 时不记日志。
	log *slog.Logger
	// noBatch：数据目录是个文件，批次记录的目录建不了（批量的执行器为 nil）。
	noBatch bool
}

// testService 是测试用的修图服务和它的会话。
type testService struct {
	*Service
	sess *proxy.Proxy
}

// newTestService 建测试用的修图服务：进程级的内存预算、没有模型的引擎环境、临时目录里的图片缓存和批次记录。测试结束时关掉。
func newTestService(t *testing.T, o testOptions) testService {
	t.Helper()
	log := o.log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), o.server), log)
	mem := membudget.New(editenv.MemoryLimit())
	images := imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: mem})
	t.Cleanup(images.Close)
	dataDir := t.TempDir()
	if o.noBatch {
		dataDir = filepath.Join(dataDir, "file")
		if err := os.WriteFile(dataDir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{DataDir: dataDir, Log: log, API: serverapi.New(sess), Images: images, Memory: mem,
		Env: editenv.NewEnv(mem, nil, log)}
	if o.layout {
		cfg.Layout = layoutdetect.New(sess, log)
		cfg.Env = editenv.NewEnvWithLayout(mem, nil, log, cfg.Layout)
	}
	svc := New(cfg)
	t.Cleanup(svc.Shutdown)
	return testService{Service: svc, sess: sess}
}

// codeOf 是给页面的错误的 kind/code（不是 *bridge.Error 时为 "?"）。
func codeOf(err error) string {
	var be *bridge.Error
	if !errors.As(err, &be) {
		return "?"
	}
	return be.Kind + "/" + be.Code
}

// opsJSON 是 JSON 的操作列表。
func opsJSON(s string) json.RawMessage { return json.RawMessage(s) }
