package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testMasterKey = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="

func lookupOf(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

// minimal 是只有必填项的环境变量，extra 覆盖或追加。
func minimal(extra map[string]string) map[string]string {
	env := map[string]string{"DATABASE_URL": "postgres://x@h/db", "MASTER_KEY": testMasterKey}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func TestFromLookupDefaults(t *testing.T) {
	c, err := fromLookup(lookupOf(minimal(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if c.ListenAddr != DefaultListenAddr || c.TmpDir != filepath.Join(os.TempDir(), "doclite") ||
		c.SessionTTL != DefaultSessionTTLHours*time.Hour || c.CookieSecure || c.InitAdmin != nil || c.InitialStorage != nil ||
		c.ClientVersions.MinVersion != nil || c.MaxUploadBytes != DefaultMaxUploadBytes || c.MaxImagePixels != DefaultMaxImagePixels ||
		c.JobConcurrency != DefaultJobConcurrency || c.Imaging.LayoutModelPath != "" ||
		c.Imaging.RuntimeDir != filepath.Join(c.TmpDir, "runtime") || c.Imaging.MemoryBytes != DefaultImagingMemoryMB<<20 ||
		c.Imaging.Concurrency < 1 || c.Imaging.OCR != (OCR{Threads: DefaultOCRThreads, Concurrency: DefaultOCRConcurrency,
		MemoryBytes: DefaultOCRMemoryMB << 20, CacheBytes: DefaultOCRCacheMB << 20}) {
		t.Errorf("默认值：%+v", c)
	}
}

func TestFromLookupValues(t *testing.T) {
	c, err := fromLookup(lookupOf(minimal(map[string]string{
		"LISTEN_ADDR": "127.0.0.1:1", "TMP_DIR": "/t", "SESSION_TTL_HOURS": "2", "COOKIE_SECURE": "yes",
		"INIT_ADMIN_USERNAME": " root ", "INIT_ADMIN_PASSWORD": " p w ", "MIN_CLIENT_VERSION": "1.2.0",
		"CLIENT_LATEST_VERSION": "1.3.0", "S3_ENDPOINT": "http://s3", "S3_BUCKET": "b", "S3_ACCESS_KEY": "a",
		"S3_SECRET_KEY": "s", "S3_FORCE_PATH_STYLE": "off", "S3_URL_EXPIRE_HOURS": "48", "JOB_CONCURRENCY": "0",
		"IMAGING_MEMORY_MB": "256", "OCR_THREADS": "8", "OCR_CONCURRENCY": "2", "OCR_MEMORY_MB": "2048", "OCR_CACHE_MB": "0", "OCR_REC_MODEL_PATH": "/m/r.onnx",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if c.ListenAddr != "127.0.0.1:1" || c.TmpDir != "/t" || c.Imaging.RuntimeDir != "/t/runtime" || c.SessionTTL != 2*time.Hour ||
		!c.CookieSecure || c.InitAdmin == nil || c.InitAdmin.Username != "root" || c.InitAdmin.Password != " p w " ||
		c.InitAdmin.DisplayName != DefaultAdminName || c.ClientVersions.MinVersion.String() != "1.2.0" ||
		c.InitialStorage == nil || *c.InitialStorage.ForcePathStyle || *c.InitialStorage.URLExpireHours != 48 ||
		c.JobConcurrency != 0 || c.Imaging.MemoryBytes != 256<<20 ||
		c.Imaging.OCR != (OCR{RecModelPath: "/m/r.onnx", Threads: 8, Concurrency: 2, MemoryBytes: 2048 << 20}) {
		t.Errorf("各项：%+v %+v %+v", c, c.InitAdmin, c.InitialStorage)
	}
}

func TestFromLookupErrors(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		msg  string
	}{
		{"没有 DATABASE_URL", map[string]string{"MASTER_KEY": testMasterKey}, "DATABASE_URL"},
		{"没有 MASTER_KEY", map[string]string{"DATABASE_URL": "x"}, "MASTER_KEY 未设置"},
		{"MASTER_KEY 不对", minimal(map[string]string{"MASTER_KEY": "abc"}), "MASTER_KEY"},
		{"LISTEN_ADDR 不对", minimal(map[string]string{"LISTEN_ADDR": "9080"}), "LISTEN_ADDR"},
		{"LOG_LEVEL 不对", minimal(map[string]string{"LOG_LEVEL": "trace"}), "LOG_LEVEL"},
		{"会话时长超范围", minimal(map[string]string{"SESSION_TTL_HOURS": "721"}), "SESSION_TTL_HOURS"},
		{"COOKIE_SECURE 不对", minimal(map[string]string{"COOKIE_SECURE": "maybe"}), "COOKIE_SECURE"},
		{"初始管理员只给一半", minimal(map[string]string{"INIT_ADMIN_USERNAME": "root"}), "INIT_ADMIN_PASSWORD"},
		{"S3 缺必填项", minimal(map[string]string{"S3_ENDPOINT": "http://s3"}), "S3_BUCKET"},
		{"S3_URL_EXPIRE_HOURS 超范围", minimal(map[string]string{"S3_ENDPOINT": "e", "S3_BUCKET": "b", "S3_ACCESS_KEY": "a",
			"S3_SECRET_KEY": "s", "S3_URL_EXPIRE_HOURS": "169"}), "S3_URL_EXPIRE_HOURS"},
		{"版本号不对", minimal(map[string]string{"MIN_CLIENT_VERSION": "v1"}), "MIN_CLIENT_VERSION"},
		{"最新版本低于最低版本", minimal(map[string]string{"MIN_CLIENT_VERSION": "2.0.0", "CLIENT_LATEST_VERSION": "1.0.0"}), "不能低于"},
		{"JOB_CONCURRENCY 超范围", minimal(map[string]string{"JOB_CONCURRENCY": "17"}), "JOB_CONCURRENCY"},
		{"IMAGING_MEMORY_MB 太小", minimal(map[string]string{"IMAGING_MEMORY_MB": "100"}), "IMAGING_MEMORY_MB"},
		{"OCR_CONCURRENCY 超范围", minimal(map[string]string{"OCR_CONCURRENCY": "0"}), "OCR_CONCURRENCY"},
		{"MAX_UPLOAD_BYTES 不是数", minimal(map[string]string{"MAX_UPLOAD_BYTES": "1G"}), "MAX_UPLOAD_BYTES"},
	} {
		_, err := fromLookup(lookupOf(c.env))
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s：%v", c.name, err)
		}
	}
}
