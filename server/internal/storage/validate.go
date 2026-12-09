package storage

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
	"doclite/server/internal/platform/s3"
)

// 存储配置的校验（requirements 5.4）。不合格一律 400 `invalid_input`。

const (
	maxProfileNameChars   = 64
	maxEndpointChars      = 255
	maxPathPrefixBytes    = 128 // 给项目编码、file_id 和 `v<no>.cover.jpg` 留足 1024 字节 key 的余量
	maxRegionChars        = 64
	maxAccessKeyChars     = 128
	maxSecretKeyChars     = 256
	maxRemarkChars        = 500
	defaultPathPrefix     = "doclite/"
	defaultURLExpireHours = 24
	minURLExpireHours     = 1
	maxURLExpireHours     = 168
	// InitialProfileName 是首次启动按 S3_* 登记的那条存储的名称。
	InitialProfileName = "SeaweedFS（随系统部署）"
)

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

func normalizeProfileName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > maxProfileNameChars || hasControl(v) {
		return "", httpx.Invalid("存储名称不能为空，最长 %d 个字符", maxProfileNameChars)
	}
	return v, nil
}

// normalizeEndpoint：http(s)://主机:端口，只能是根路径。
func normalizeEndpoint(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", httpx.Invalid("%s 不能为空", field)
	}
	if utf8.RuneCountInString(v) > maxEndpointChars {
		return "", httpx.Invalid("%s 最长 %d 个字符", field, maxEndpointChars)
	}
	ep, err := s3.NormalizeEndpoint(v)
	if err != nil {
		return "", httpx.Invalid("%s 不对：%s", field, err.Error())
	}
	return ep, nil
}

// normalizePublicEndpoint：空字符串表示和 endpoint 相同（nil）。
func normalizePublicEndpoint(v string) (*string, error) {
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	ep, err := normalizeEndpoint("public_endpoint", v)
	if err != nil {
		return nil, err
	}
	return &ep, nil
}

// normalizeBucket 按 S3 的桶命名规则做基本检查：3–63 个字符，只有小写字母、数字、`.` 和 `-`，以字母或数字开头和结尾，
// 没有 `..`，不是 IP 地址的样子。
func normalizeBucket(v string) (string, error) {
	v = strings.TrimSpace(v)
	bad := func(why string) (string, error) { return "", httpx.Invalid("桶名 %q 不对：%s", v, why) }
	if len(v) < 3 || len(v) > 63 {
		return bad("要有 3 到 63 个字符")
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return bad("只能有小写字母、数字、. 和 -")
		}
	}
	edge := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }
	if !edge(v[0]) || !edge(v[len(v)-1]) {
		return bad("要以小写字母或数字开头和结尾")
	}
	if strings.Contains(v, "..") {
		return bad("不能有连续的两个 .")
	}
	if parts := strings.Split(v, "."); len(parts) == 4 {
		ip := true
		for _, p := range parts {
			if strings.Trim(p, "0123456789") != "" {
				ip = false
			}
		}
		if ip {
			return bad("不能是 IP 地址的样子")
		}
	}
	return v, nil
}

func normalizeRegion(v string) (string, error) {
	v = strings.TrimSpace(v)
	ok := v != "" && utf8.RuneCountInString(v) <= maxRegionChars
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			ok = false
		}
	}
	if !ok {
		return "", httpx.Invalid("region 要有 1 到 %d 个字符，只能有字母、数字、- 和 _，例如 %s", maxRegionChars, s3.DefaultRegion)
	}
	return v, nil
}

// normalizePathPrefix：空（对象直接放在桶的根下），或以 `/` 结尾、不以 `/` 开头、没有空段（`//`），
// 每段只有字母、数字和 `- _ .`（不能是 `.`、`..`），最长 128 字节。不自动补 `/`。
func normalizePathPrefix(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	bad := func(why string) (string, error) {
		return "", httpx.Invalid("key 前缀（path_prefix）%q 不对：%s", v, why)
	}
	if len(v) > maxPathPrefixBytes {
		return bad("最长 128 字节")
	}
	if strings.HasPrefix(v, "/") {
		return bad("不能以 / 开头")
	}
	body, ok := strings.CutSuffix(v, "/")
	if !ok {
		return bad("不为空时必须以 / 结尾，例如 doclite/")
	}
	for _, seg := range strings.Split(body, "/") {
		if seg == "" {
			return bad("不能有空段（//）")
		}
		if seg == "." || seg == ".." {
			return bad("不能有 . 或 .. 段")
		}
		for _, c := range seg {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return bad("每段只能有英文字母、数字和 - _ .")
			}
		}
	}
	return v, nil
}

func normalizeKey(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > max || strings.IndexFunc(v, func(c rune) bool {
		return unicode.IsSpace(c) || unicode.IsControl(c)
	}) >= 0 {
		return "", httpx.Invalid("%s 不能为空，不能有空格，最长 %d 个字符", field, max)
	}
	return v, nil
}

func normalizeAccessKey(v string) (string, error) {
	return normalizeKey("access_key", v, maxAccessKeyChars)
}
func normalizeSecretKey(v string) (string, error) {
	return normalizeKey("secret_key", v, maxSecretKeyChars)
}

func checkURLExpireHours(h int) (int, error) {
	if h < minURLExpireHours || h > maxURLExpireHours {
		return 0, httpx.Invalid("url_expire_hours 要在 %d 到 %d 小时之间", minURLExpireHours, maxURLExpireHours)
	}
	return h, nil
}

func checkStatus(v string) (string, error) {
	switch v {
	case statusActive, statusReadonly, statusDisabled:
		return v, nil
	}
	return "", httpx.Invalid("存储状态只能是 active、readonly 或 disabled")
}

// ConnectionInput 是连接参数（新建、测试未保存的配置）。nil 表示没传，用默认值。
type ConnectionInput struct {
	Endpoint       string  `json:"endpoint"`
	PublicEndpoint *string `json:"public_endpoint"`
	Bucket         string  `json:"bucket"`
	Region         *string `json:"region"`
	PathPrefix     *string `json:"path_prefix"`
	AccessKey      string  `json:"access_key"`
	SecretKey      string  `json:"secret_key"`
	ForcePathStyle *bool   `json:"force_path_style"`
}

// connection 是校验过的连接参数。
type connection struct {
	endpoint       string
	publicEndpoint *string
	bucket         string
	region         string
	pathPrefix     string
	accessKey      string
	secretKey      string
	forcePathStyle bool
}

// row 是连接参数对应的那几列（其他列是零值，secret_key 不在里面）。
func (c connection) row() *row {
	return &row{Endpoint: c.endpoint, PublicEndpoint: c.publicEndpoint, Bucket: c.bucket, Region: c.region,
		PathPrefix: c.pathPrefix, AccessKey: c.accessKey, ForcePathStyle: c.forcePathStyle}
}

func validateConnection(in ConnectionInput) (connection, error) {
	var c connection
	var err error
	if c.endpoint, err = normalizeEndpoint("endpoint", in.Endpoint); err != nil {
		return c, err
	}
	if in.PublicEndpoint != nil {
		if c.publicEndpoint, err = normalizePublicEndpoint(*in.PublicEndpoint); err != nil {
			return c, err
		}
	}
	if c.bucket, err = normalizeBucket(in.Bucket); err != nil {
		return c, err
	}
	c.region = s3.DefaultRegion
	if in.Region != nil {
		if c.region, err = normalizeRegion(*in.Region); err != nil {
			return c, err
		}
	}
	c.pathPrefix = defaultPathPrefix
	if in.PathPrefix != nil {
		if c.pathPrefix, err = normalizePathPrefix(*in.PathPrefix); err != nil {
			return c, err
		}
	}
	if c.accessKey, err = normalizeAccessKey(in.AccessKey); err != nil {
		return c, err
	}
	if c.secretKey, err = normalizeSecretKey(in.SecretKey); err != nil {
		return c, err
	}
	c.forcePathStyle = true
	if in.ForcePathStyle != nil {
		c.forcePathStyle = *in.ForcePathStyle
	}
	return c, nil
}

// UpdateInput 是修改的输入：nil 表示不改。PublicEndpoint、Remark、PathPrefix 传空串表示清空；
// SecretKey 传空串表示不改。
type UpdateInput struct {
	ProfileName    *string `json:"profile_name"`
	Endpoint       *string `json:"endpoint"`
	PublicEndpoint *string `json:"public_endpoint"`
	Bucket         *string `json:"bucket"`
	Region         *string `json:"region"`
	PathPrefix     *string `json:"path_prefix"`
	AccessKey      *string `json:"access_key"`
	SecretKey      *string `json:"secret_key"`
	ForcePathStyle *bool   `json:"force_path_style"`
	URLExpireHours *int    `json:"url_expire_hours"`
	Status         *string `json:"status"`
	Remark         *string `json:"remark"`
}

// changes 是校验过的修改。
type changes struct {
	in             UpdateInput
	profileName    string
	endpoint       string
	publicEndpoint *string
	bucket         string
	region         string
	pathPrefix     string
	accessKey      string
	secretKey      string // 空表示不改
	urlExpireHours int
	status         string
	remark         *string
}

func validateUpdate(in UpdateInput) (*changes, error) {
	c := &changes{in: in}
	var err error
	if in.ProfileName != nil {
		if c.profileName, err = normalizeProfileName(*in.ProfileName); err != nil {
			return nil, err
		}
	}
	if in.Endpoint != nil {
		if c.endpoint, err = normalizeEndpoint("endpoint", *in.Endpoint); err != nil {
			return nil, err
		}
	}
	if in.PublicEndpoint != nil {
		if c.publicEndpoint, err = normalizePublicEndpoint(*in.PublicEndpoint); err != nil {
			return nil, err
		}
	}
	if in.Bucket != nil {
		if c.bucket, err = normalizeBucket(*in.Bucket); err != nil {
			return nil, err
		}
	}
	if in.Region != nil {
		if c.region, err = normalizeRegion(*in.Region); err != nil {
			return nil, err
		}
	}
	if in.PathPrefix != nil {
		if c.pathPrefix, err = normalizePathPrefix(*in.PathPrefix); err != nil {
			return nil, err
		}
	}
	if in.AccessKey != nil {
		if c.accessKey, err = normalizeAccessKey(*in.AccessKey); err != nil {
			return nil, err
		}
	}
	if in.SecretKey != nil && *in.SecretKey != "" {
		if c.secretKey, err = normalizeSecretKey(*in.SecretKey); err != nil {
			return nil, err
		}
	}
	if in.URLExpireHours != nil {
		if c.urlExpireHours, err = checkURLExpireHours(*in.URLExpireHours); err != nil {
			return nil, err
		}
	}
	if in.Status != nil {
		if c.status, err = checkStatus(*in.Status); err != nil {
			return nil, err
		}
	}
	if in.Remark != nil {
		if c.remark, err = names.OptionalText(in.Remark, maxRemarkChars, "备注"); err != nil {
			return nil, httpx.Invalid("%s", err)
		}
	}
	return c, nil
}

// apply 把修改套到 before 的副本上（不含密钥）。
func (c *changes) apply(before *row) *row {
	r := *before
	in := c.in
	if in.ProfileName != nil {
		r.ProfileName = c.profileName
	}
	if in.Endpoint != nil {
		r.Endpoint = c.endpoint
	}
	if in.PublicEndpoint != nil {
		r.PublicEndpoint = c.publicEndpoint
	}
	if in.Bucket != nil {
		r.Bucket = c.bucket
	}
	if in.Region != nil {
		r.Region = c.region
	}
	if in.PathPrefix != nil {
		r.PathPrefix = c.pathPrefix
	}
	if in.AccessKey != nil {
		r.AccessKey = c.accessKey
	}
	if in.ForcePathStyle != nil {
		r.ForcePathStyle = *in.ForcePathStyle
	}
	if in.URLExpireHours != nil {
		r.URLExpireHours = c.urlExpireHours
	}
	if in.Status != nil {
		r.Status = c.status
	}
	if in.Remark != nil {
		r.Remark = c.remark
	}
	return &r
}
