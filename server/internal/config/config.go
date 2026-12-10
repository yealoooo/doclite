// Package config 读环境变量（变量名沿用上一版，每一项的含义见 server/.env.example）。
//
// 读取顺序：先读当前目录下的 `.env`（有的话；不覆盖已有的环境变量），再读环境变量。空字符串当作没设置。
// 含密码、密钥的项（DATABASE_URL、INIT_ADMIN_PASSWORD、MASTER_KEY、S3_SECRET_KEY）不要打到日志里。
package config

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"doclite/imaging/imagehdr"
	"doclite/server/internal/platform/semver"
)

// 默认值。
const (
	DefaultListenAddr      = "0.0.0.0:9080"
	DefaultSessionTTLHours = 12
	MaxSessionTTLHours     = 24 * 30
	DefaultAdminName       = "系统管理员"
	DefaultMaxUploadBytes  = 512 << 20
	DefaultMaxImagePixels  = imagehdr.DefaultMaxPixels
	DefaultJobConcurrency  = 2
	DefaultImagingMemoryMB = 1536
	DefaultOCRThreads      = 4
	DefaultOCRConcurrency  = 1
	DefaultOCRMemoryMB     = 4096
	DefaultOCRCacheMB      = 500
)

// Config 是 server 的全部配置。
type Config struct {
	// DatabaseURL 是 PostgreSQL 连接串（DATABASE_URL，必填）。含密码。
	DatabaseURL string
	// ListenAddr 是 HTTP 监听地址（LISTEN_ADDR）。
	ListenAddr string
	// TmpDir 是临时文件目录（TMP_DIR，上传、导出用）。
	TmpDir string
	// LogLevel 是日志级别（LOG_LEVEL：debug、info、warn、error，默认 info）。
	LogLevel slog.Level
	// SessionTTL 是会话有效期（SESSION_TTL_HOURS，1–720，默认 12），从登录起算，不续期。
	SessionTTL time.Duration
	// CookieSecure：会话 Cookie 是否带 Secure（COOKIE_SECURE，默认 false）。
	CookieSecure bool
	// InitAdmin 是初始管理员（INIT_ADMIN_USERNAME、INIT_ADMIN_PASSWORD、INIT_ADMIN_DISPLAY_NAME）；
	// 只在库里一个用户都没有时使用。两项都没设置时为 nil。含密码。
	InitAdmin *InitAdmin
	// MasterKey 是主密钥（MASTER_KEY，必填），加密存储配置的 secret_key。
	MasterKey MasterKey
	// InitialStorage 是首次启动登记的默认存储（S3_*）。都没设置时为 nil。含密钥。
	InitialStorage *InitialStorage
	// ClientVersions 是客户端版本检查（MIN_CLIENT_VERSION、CLIENT_LATEST_VERSION、CLIENT_DOWNLOAD_URL）。
	ClientVersions ClientVersions
	// MaxUploadBytes 是上传原图的大小上限（MAX_UPLOAD_BYTES，默认 512 MiB），超过 413。
	MaxUploadBytes int64
	// MaxImagePixels 是原图像素总数的上限（MAX_IMAGE_PIXELS，默认 3 亿），超过 400 invalid_image。
	MaxImagePixels int64
	// JobConcurrency 是后台任务同时最多执行几个（JOB_CONCURRENCY，0–16，默认 2；0 表示这个进程不执行后台任务，
	// 也不做导出物的到期清理）。
	JobConcurrency int
	// Imaging 是图像接口（docs/design-models-ocr.md 5.2；server/internal/imageapi）的配置。
	Imaging Imaging
}

// Imaging 是图像接口的配置（RUNTIME_DIR、LAYOUT_MODEL_PATH、IMAGING_CONCURRENCY、IMAGING_MEMORY_MB；像素上限用 MAX_IMAGE_PIXELS）。
type Imaging struct {
	// RuntimeDir 是推理库（ONNX Runtime）解到的目录（RUNTIME_DIR，默认 TMP_DIR/runtime；启动时只清 TMP_DIR 下的 uploads/、
	// exports/、migrate/，不动它）。
	RuntimeDir string
	// LayoutModelPath 是版面模型文件（LAYOUT_MODEL_PATH）；没设时为空，由 app 换成默认位置（server/models 下，见 app 的 defaultLayoutModelPath）。
	// 不在或不对时印章检测不可用，照常启动。
	LayoutModelPath string
	// Concurrency 是同时处理几张图（IMAGING_CONCURRENCY，1–64，默认 CPU 核数的一半、至少 1），排不上的返回 503 busy。
	Concurrency int
	// MemoryBytes 是处理图片的内存预算（IMAGING_MEMORY_MB，256–65536 MB，默认 1536 MB），预留不到返回 503 busy。
	MemoryBytes int64
	// OCR 是文字识别（导出双层 PDF 用，M27-2；docs/design-models-ocr.md 6.1）的配置。
	OCR OCR
}

// OCR 是文字识别的配置（OCR_DET_MODEL_PATH、OCR_REC_MODEL_PATH、OCR_THREADS、OCR_CONCURRENCY、OCR_MEMORY_MB、OCR_CACHE_MB；推理库同图像接口的
// RUNTIME_DIR，像素上限用 MAX_IMAGE_PIXELS）。模型不在、不对时只记日志，识别不可用（不能导出双层 PDF），照常启动。
type OCR struct {
	// DetModelPath、RecModelPath 是检测、识别模型文件（没设时为空，由 app 换成默认位置：server/models 下的
	// PP-OCRv6_medium_det.onnx、PP-OCRv6_medium_rec.onnx）。
	DetModelPath, RecModelPath string
	// Threads 是识别一页时推理用几个线程（OCR_THREADS，1–64，默认 4）。
	Threads int
	// Concurrency 是整个 server 同时识别几页（OCR_CONCURRENCY，1–16，默认 1；每多一页多约 1 GB 内存）。
	Concurrency int
	// MemoryBytes 是识别的内存预算（OCR_MEMORY_MB，512–65536 MB，默认 4096 MB；一页估 A4 约 1.4 GB、A3 约 2.7 GB，
	// 有版面模型时每页另加去章的约 0.5 GB；要的超过整个预算的页识别失败、不带文字层）。不含常驻的模型（约 0.7 GB）。
	MemoryBytes int64
	// CacheBytes 是识别结果缓存（TMP_DIR/ocr-cache，一页一个文件）的上限（OCR_CACHE_MB，0–1048576 MB，默认 500 MB；0 为不缓存，
	// 每次导出都重认）。超过时导出完从最久没用到的删起。
	CacheBytes int64
}

// InitAdmin 是初始管理员。
type InitAdmin struct {
	Username    string
	Password    string
	DisplayName string
}

// InitialStorage 是 S3_* 的原文，取值是否合法在登记时检查。
type InitialStorage struct {
	Endpoint       string
	PublicEndpoint string
	Bucket         string
	Region         string
	PathPrefix     string
	AccessKey      string
	SecretKey      string
	ForcePathStyle *bool
	URLExpireHours *int
}

// ClientVersions 是客户端版本的配置；MinVersion 为 nil 表示不限制。
type ClientVersions struct {
	MinVersion    *semver.Version
	LatestVersion *semver.Version
	DownloadURL   string
}

// Load 读 `.env`（当前目录）和环境变量。
func Load() (*Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return nil, err
	}
	return fromLookup(os.LookupEnv)
}

// fromLookup 按给定的查找函数读配置（测试用）。
func fromLookup(lookup func(string) (string, bool)) (*Config, error) {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}
	c := &Config{}
	if err := c.readBasics(get); err != nil {
		return nil, err
	}
	var err error
	if c.InitAdmin, err = initAdmin(get, lookup); err != nil {
		return nil, err
	}
	if c.MasterKey, err = masterKey(get); err != nil {
		return nil, err
	}
	if c.InitialStorage, err = initialStorage(get); err != nil {
		return nil, err
	}
	if c.ClientVersions, err = clientVersions(get); err != nil {
		return nil, err
	}
	if err := c.readLimits(get); err != nil {
		return nil, err
	}
	return c, nil
}

// readBasics 读数据库、监听地址、临时目录、日志级别、会话和 Cookie。
func (c *Config) readBasics(get func(string) string) error {
	c.DatabaseURL = get("DATABASE_URL")
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL 未设置（参考 server/.env.example）")
	}

	c.ListenAddr = get("LISTEN_ADDR")
	if c.ListenAddr == "" {
		c.ListenAddr = DefaultListenAddr
	}
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("LISTEN_ADDR 格式不对，应为 IP:端口，例如 127.0.0.1:9080，实际是 %q", c.ListenAddr)
	}

	c.TmpDir = get("TMP_DIR")
	if c.TmpDir == "" {
		c.TmpDir = filepath.Join(os.TempDir(), "doclite")
	}

	level, err := parseLogLevel(get("LOG_LEVEL"))
	if err != nil {
		return err
	}
	c.LogLevel = level

	hours, err := intInRange("SESSION_TTL_HOURS", get("SESSION_TTL_HOURS"), DefaultSessionTTLHours, 1, MaxSessionTTLHours)
	if err != nil {
		return err
	}
	c.SessionTTL = time.Duration(hours) * time.Hour

	if v := get("COOKIE_SECURE"); v != "" {
		b, err := parseBool("COOKIE_SECURE", v)
		if err != nil {
			return err
		}
		c.CookieSecure = b
	}
	return nil
}

// initAdmin 读初始管理员：用户名和密码要么都设置，要么都不设置（nil）。
func initAdmin(get func(string) string, lookup func(string) (string, bool)) (*InitAdmin, error) {
	username, password := get("INIT_ADMIN_USERNAME"), ""
	if v, ok := lookup("INIT_ADMIN_PASSWORD"); ok && strings.TrimSpace(v) != "" {
		password = v // 密码不去首尾空白，原样使用
	}
	switch {
	case username == "" && password == "":
		return nil, nil
	case username != "" && password != "":
		name := get("INIT_ADMIN_DISPLAY_NAME")
		if name == "" {
			name = DefaultAdminName
		}
		return &InitAdmin{Username: username, Password: password, DisplayName: name}, nil
	default:
		return nil, fmt.Errorf("INIT_ADMIN_USERNAME 和 INIT_ADMIN_PASSWORD 要么都设置，要么都不设置")
	}
}

// masterKey 读主密钥（必填）。
func masterKey(get func(string) string) (MasterKey, error) {
	mk := get("MASTER_KEY")
	if mk == "" {
		return MasterKey{}, fmt.Errorf("MASTER_KEY 未设置。它用来加密存储配置里的 secret_key：用 `%s` 生成一个，"+
			"写进 server/.env 或环境变量（参考 server/.env.example）。设置后不要再改，换了之后已保存的 secret_key 就解不开了",
			masterKeyHint)
	}
	return ParseMasterKey(mk)
}

// readLimits 读上传大小、像素上限、后台任务并发和图像接口的配置。
func (c *Config) readLimits(get func(string) string) error {
	var err error
	if c.MaxUploadBytes, err = int64InRange("MAX_UPLOAD_BYTES", get("MAX_UPLOAD_BYTES"), DefaultMaxUploadBytes, 1, 1<<40); err != nil {
		return err
	}
	if c.MaxImagePixels, err = int64InRange("MAX_IMAGE_PIXELS", get("MAX_IMAGE_PIXELS"), DefaultMaxImagePixels, 1, 1<<40); err != nil {
		return err
	}
	if c.JobConcurrency, err = intInRange("JOB_CONCURRENCY", get("JOB_CONCURRENCY"), DefaultJobConcurrency, 0, 16); err != nil {
		return err
	}
	if c.Imaging, err = imaging(get, c.TmpDir); err != nil {
		return err
	}
	return nil
}

// imaging 读图像接口的配置。
func imaging(get func(string) string, tmpDir string) (Imaging, error) {
	im := Imaging{RuntimeDir: get("RUNTIME_DIR"), LayoutModelPath: get("LAYOUT_MODEL_PATH")}
	if im.RuntimeDir == "" {
		im.RuntimeDir = filepath.Join(tmpDir, "runtime")
	}
	var err error
	if im.Concurrency, err = intInRange("IMAGING_CONCURRENCY", get("IMAGING_CONCURRENCY"), max(1, runtime.NumCPU()/2), 1, 64); err != nil {
		return im, err
	}
	mb, err := intInRange("IMAGING_MEMORY_MB", get("IMAGING_MEMORY_MB"), DefaultImagingMemoryMB, 256, 65536)
	im.MemoryBytes = int64(mb) << 20
	if err != nil {
		return im, err
	}
	im.OCR, err = readOCR(get)
	return im, err
}

// readOCR 读文字识别的配置。
func readOCR(get func(string) string) (OCR, error) {
	o := OCR{DetModelPath: get("OCR_DET_MODEL_PATH"), RecModelPath: get("OCR_REC_MODEL_PATH")}
	var err error
	if o.Threads, err = intInRange("OCR_THREADS", get("OCR_THREADS"), DefaultOCRThreads, 1, 64); err != nil {
		return o, err
	}
	if o.Concurrency, err = intInRange("OCR_CONCURRENCY", get("OCR_CONCURRENCY"), DefaultOCRConcurrency, 1, 16); err != nil {
		return o, err
	}
	mb, err := intInRange("OCR_MEMORY_MB", get("OCR_MEMORY_MB"), DefaultOCRMemoryMB, 512, 65536)
	if err != nil {
		return o, err
	}
	o.MemoryBytes = int64(mb) << 20
	mb, err = intInRange("OCR_CACHE_MB", get("OCR_CACHE_MB"), DefaultOCRCacheMB, 0, 1<<20)
	o.CacheBytes = int64(mb) << 20
	return o, err
}

func parseLogLevel(v string) (slog.Level, error) {
	switch strings.ToLower(v) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("LOG_LEVEL 应为 debug、info、warn、error 之一，实际是 %q", v)
}

func intInRange(key, v string, def, min, max int) (int, error) {
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("%s 应为 %d 到 %d 之间的整数，实际是 %q", key, min, max, v)
	}
	return n, nil
}

func int64InRange(key, v string, def, min, max int64) (int64, error) {
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("%s 应为 %d 到 %d 之间的整数，实际是 %q", key, min, max, v)
	}
	return n, nil
}

// parseBool 接受 true/false、1/0、yes/no、on/off，不区分大小写。
func parseBool(key, v string) (bool, error) {
	switch strings.ToLower(v) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	}
	return false, fmt.Errorf("%s 应为 true 或 false，实际是 %q", key, v)
}

var (
	s3Required = []string{"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY", "S3_SECRET_KEY"}
	s3Optional = []string{"S3_PUBLIC_ENDPOINT", "S3_REGION", "S3_PATH_PREFIX", "S3_FORCE_PATH_STYLE", "S3_URL_EXPIRE_HOURS"}
)

// initialStorage 读 S3_*：都不设置时为 nil；设置了任何一项就必须设置 S3_REQUIRED 的四项。
func initialStorage(get func(string) string) (*InitialStorage, error) {
	var set, missing []string
	for _, k := range append(append([]string{}, s3Required...), s3Optional...) {
		if get(k) != "" {
			set = append(set, k)
		}
	}
	if len(set) == 0 {
		return nil, nil
	}
	for _, k := range s3Required {
		if get(k) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("设置了 %s 但缺少 %s：首次启动登记默认存储时，%s 要么都设置，要么都不设置",
			strings.Join(set, "、"), strings.Join(missing, "、"), strings.Join(s3Required, "、"))
	}
	s := &InitialStorage{
		Endpoint:       get("S3_ENDPOINT"),
		PublicEndpoint: get("S3_PUBLIC_ENDPOINT"),
		Bucket:         get("S3_BUCKET"),
		Region:         get("S3_REGION"),
		PathPrefix:     get("S3_PATH_PREFIX"),
		AccessKey:      get("S3_ACCESS_KEY"),
		SecretKey:      get("S3_SECRET_KEY"),
	}
	if v := get("S3_FORCE_PATH_STYLE"); v != "" {
		b, err := parseBool("S3_FORCE_PATH_STYLE", v)
		if err != nil {
			return nil, err
		}
		s.ForcePathStyle = &b
	}
	if v := get("S3_URL_EXPIRE_HOURS"); v != "" {
		n, err := intInRange("S3_URL_EXPIRE_HOURS", v, 0, 1, 168)
		if err != nil {
			return nil, err
		}
		s.URLExpireHours = &n
	}
	return s, nil
}

func clientVersions(get func(string) string) (ClientVersions, error) {
	var cv ClientVersions
	parse := func(key string) (*semver.Version, error) {
		v := get(key)
		if v == "" {
			return nil, nil
		}
		ver, err := semver.Parse(v)
		if err != nil {
			return nil, fmt.Errorf("%s 应为 semver 版本号（例如 1.2.0），实际是 %q：%v", key, v, err)
		}
		return &ver, nil
	}
	var err error
	if cv.MinVersion, err = parse("MIN_CLIENT_VERSION"); err != nil {
		return cv, err
	}
	if cv.LatestVersion, err = parse("CLIENT_LATEST_VERSION"); err != nil {
		return cv, err
	}
	if cv.MinVersion != nil && cv.LatestVersion != nil && semver.Compare(*cv.LatestVersion, *cv.MinVersion) < 0 {
		return cv, fmt.Errorf("CLIENT_LATEST_VERSION（%s）不能低于 MIN_CLIENT_VERSION（%s）", cv.LatestVersion, cv.MinVersion)
	}
	cv.DownloadURL = get("CLIENT_DOWNLOAD_URL")
	return cv, nil
}
