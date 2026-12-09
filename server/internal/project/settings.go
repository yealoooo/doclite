package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"doclite/server/internal/platform/archiveno"
	"doclite/server/internal/platform/httpx"
	"doclite/server/internal/platform/names"
)

// projects.settings（requirements 3.4）：读时补默认；写时整体替换，只校验已知键，保留未知键，≤ 64 KiB。
//
// 已知键：review.reject_reasons、review.rescan_reassign、archive_no.template、item_fields、
// catalog.lock_requires_approved、export.require_locked_item、export.retention_days、
// scan_hint.color_mode、scan_hint.dpi、scan_hint.format（扫描参数建议：只是提示，三项都可以不填）。
// 著录项（item_fields）和档号模板的校验按 3.4、5.9 写到的程度：模板用 archiveno.Parse；著录项的 key、label、type、
// required、options、max_length、default。
//
// 校验错误是 400 `invalid_input`，message 以"settings 不对："开头（前端据此把错误显示在著录设置里，
// `item_fields[i]` 指第 i 个著录项，含"档号模板"时标出模板输入框）。

const (
	maxSettingsBytes = 64 << 10
	// DefaultTextMaxLength 是 text 著录项不设 max_length 时的上限。
	DefaultTextMaxLength = 500
	// maxTextMaxLength 是 text 著录项 max_length 的上限。
	maxTextMaxLength     = 10000
	maxRetentionDays     = 365
	defaultRetentionDays = 7
	// rescanSameReviewer 是 review.rescan_reassign 目前唯一的取值：重扫后交给原来的审核员。
	rescanSameReviewer = "same_reviewer"
	// TitleKey 是题名（条目的固定列）在著录校验里的 key，著录项不能叫这个。
	TitleKey = "title"
)

// 扫描参数建议（scan_hint）的取值：颜色沿用 file_snapshots.color_mode 的取值，DPI 是整数范围，格式是能上传的六种。
var (
	scanColorModes = []string{"color", "gray", "bw"}
	scanFormats    = []string{"jpeg", "png", "tiff", "bmp", "gif", "webp"}
)

// 扫描参数建议的 DPI 范围。
const (
	minScanDPI = 100
	maxScanDPI = 1200
)

// defaultRejectReasons 是内置的驳回原因（存代码，界面译中文）。
var defaultRejectReasons = []string{"blur", "skew", "cut", "stain", "missing", "dup", "orient", "other"}

// DateFormats 是 date 著录项的三种格式。
var DateFormats = []string{"YYYY", "YYYY-MM", "YYYY-MM-DD"}

// defaultSettings 是 settings 的默认值（每次新建一份，调用方可以改）。
func defaultSettings() map[string]any {
	reasons := make([]any, len(defaultRejectReasons))
	for i, r := range defaultRejectReasons {
		reasons[i] = r
	}
	return map[string]any{
		"review":      map[string]any{"reject_reasons": reasons, "rescan_reassign": rescanSameReviewer},
		"export":      map[string]any{"require_locked_item": true, "retention_days": json.Number(strconv.Itoa(defaultRetentionDays))},
		"archive_no":  map[string]any{"template": archiveno.DefaultTemplate},
		"item_fields": []any{},
		"catalog":     map[string]any{"lock_requires_approved": true},
	}
}

// decodeJSON 解析 JSON（数字保留原样，json.Number）。
func decodeJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("多余的内容")
	}
	return v, nil
}

// effectiveSettings 是库里存的 settings 补上默认值：对象逐层合并（库里有的键优先），其他类型整体取库里的。
func effectiveSettings(stored []byte) map[string]any {
	merged := defaultSettings()
	if v, err := decodeJSON(stored); err == nil {
		if m, ok := v.(map[string]any); ok {
			mergeInto(merged, m)
		}
	}
	return merged
}

func mergeInto(base, overlay map[string]any) {
	for k, v := range overlay {
		bm, bok := base[k].(map[string]any)
		om, ook := v.(map[string]any)
		if bok && ook {
			mergeInto(bm, om)
			continue
		}
		base[k] = v
	}
}

// canonicalJSON 是比较用的规范形式（对象的键排好序）。
func canonicalJSON(raw []byte) string {
	v, err := decodeJSON(raw)
	if err != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func settingsError(format string, args ...any) error {
	return httpx.Invalid("settings 不对："+format, args...)
}

// validateSettings 校验要写入的 settings（整体替换），返回原样的 JSON。
func validateSettings(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) > maxSettingsBytes {
		return nil, settingsError("最大 %d KiB", maxSettingsBytes>>10)
	}
	v, err := decodeJSON(raw)
	if err != nil {
		return nil, settingsError("不是合法的 JSON")
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, settingsError("必须是 JSON 对象")
	}
	for _, sec := range []struct {
		key   string
		check func(map[string]any) error
	}{
		{"review", validateReviewSettings},
		{"export", validateExportSettings},
		{"archive_no", validateArchiveNoSettings},
		{"catalog", validateCatalogSettings},
	} {
		v, ok := root[sec.key]
		if !ok {
			continue
		}
		m, err := object(v, sec.key)
		if err != nil {
			return nil, err
		}
		if err := sec.check(m); err != nil {
			return nil, err
		}
	}
	if fields, ok := root["item_fields"]; ok {
		if err := validateItemFields(fields); err != nil {
			return nil, err
		}
	}
	if sh, ok := root["scan_hint"]; ok && sh != nil {
		if err := validateScanHint(sh); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

func validateReviewSettings(m map[string]any) error {
	if reasons, ok := m["reject_reasons"]; ok {
		// 至少一个：列表空了就驳回不了。
		if _, err := stringArray(reasons, "review.reject_reasons"); err != nil {
			return err
		}
	}
	if mode, ok := m["rescan_reassign"]; ok && mode != rescanSameReviewer {
		return settingsError(`review.rescan_reassign 目前只能是 "same_reviewer"`)
	}
	return nil
}

func validateExportSettings(m map[string]any) error {
	if v, ok := m["require_locked_item"]; ok {
		if _, isBool := v.(bool); !isBool {
			return settingsError("export.require_locked_item 必须是 true 或 false")
		}
	}
	if v, ok := m["retention_days"]; ok {
		if n, isInt := integer(v); !isInt || n < 1 || n > maxRetentionDays {
			return settingsError("export.retention_days 必须是 1 到 %d 的整数（天）", maxRetentionDays)
		}
	}
	return nil
}

func validateArchiveNoSettings(m map[string]any) error {
	if v, ok := m["template"]; ok {
		s, isStr := v.(string)
		if !isStr {
			return settingsError("archive_no.template 必须是字符串")
		}
		if _, err := archiveno.Parse(s); err != nil {
			return settingsError("%s", err.Error())
		}
	}
	return nil
}

func validateCatalogSettings(m map[string]any) error {
	if v, ok := m["lock_requires_approved"]; ok {
		if _, isBool := v.(bool); !isBool {
			return settingsError("catalog.lock_requires_approved 必须是 true 或 false")
		}
	}
	return nil
}

// validateScanHint：每一项不给或 null 表示不建议。
func validateScanHint(v any) error {
	m, err := object(v, "scan_hint")
	if err != nil {
		return err
	}
	if c := m["color_mode"]; c != nil {
		if s, ok := c.(string); !ok || !slices.Contains(scanColorModes, s) {
			return settingsError("scan_hint.color_mode 只能是 color、gray 或 bw（彩色、灰度、黑白）")
		}
	}
	if d := m["dpi"]; d != nil {
		if n, ok := integer(d); !ok || n < minScanDPI || n > maxScanDPI {
			return settingsError("scan_hint.dpi 必须是 %d 到 %d 的整数", minScanDPI, maxScanDPI)
		}
	}
	if f := m["format"]; f != nil {
		if s, ok := f.(string); !ok || !slices.Contains(scanFormats, s) {
			return settingsError("scan_hint.format 只能是 jpeg、png、tiff、bmp、gif 或 webp")
		}
	}
	return nil
}

func validateItemFields(v any) error {
	list, ok := v.([]any)
	if !ok {
		return settingsError("item_fields 必须是数组")
	}
	keys := map[string]bool{}
	for i, item := range list {
		if err := validateItemField(item, fmt.Sprintf("item_fields[%d]", i), keys); err != nil {
			return err
		}
	}
	return nil
}

// validateItemField 校验一个著录项（at 是它在 settings 里的位置），keys 记已经出现过的 key。
func validateItemField(item any, at string, keys map[string]bool) error {
	f, err := object(item, at)
	if err != nil {
		return err
	}
	key, err := nonEmptyString(f["key"], at+".key")
	if err != nil {
		return err
	}
	if keys[key] {
		return settingsError("%s.key %q 重复", at, key)
	}
	keys[key] = true
	if key == TitleKey {
		return settingsError("%s.key 不能是 %q（题名是固定的著录项，不用在 item_fields 里定义）", at, key)
	}
	if _, err := nonEmptyString(f["label"], at+".label"); err != nil {
		return err
	}
	typ, err := nonEmptyString(f["type"], at+".type")
	if err != nil {
		return err
	}
	if typ != FieldText && typ != FieldDate && typ != FieldEnum {
		return settingsError("%s.type 只能是 text、date 或 enum", at)
	}
	if r, ok := f["required"]; ok {
		if _, isBool := r.(bool); !isBool {
			return settingsError("%s.required 必须是 true 或 false", at)
		}
	}
	options, err := fieldOptions(f, at, typ)
	if err != nil {
		return err
	}
	maxLength, err := fieldMaxLength(f, at, typ)
	if err != nil {
		return err
	}
	return checkFieldDefault(f["default"], at, typ, options, maxLength)
}

// fieldOptions 校验著录项的 options：enum 必须有；非 enum 的空数组照收（返回 nil）。
func fieldOptions(f map[string]any, at, typ string) ([]string, error) {
	opts, ok := f["options"]
	if !ok || opts == nil {
		if typ == FieldEnum {
			return nil, settingsError("%s 是 enum，要有 options", at)
		}
		return nil, nil
	}
	arr, isArr := opts.([]any)
	if isArr && len(arr) == 0 && typ != FieldEnum {
		return nil, nil // catalog-settings 给非 enum 的著录项返回 `options: []`，原样写回要能通过
	}
	options, err := stringArray(opts, at+".options")
	if err != nil {
		return nil, err
	}
	for j, o := range options {
		if strings.TrimSpace(o) != o {
			return nil, settingsError("%s.options[%d] 首尾不能有空白（%q）", at, j, o)
		}
	}
	return options, nil
}

// fieldMaxLength 是著录项的最大长度：只有 text 能设，不设是 DefaultTextMaxLength。
func fieldMaxLength(f map[string]any, at, typ string) (int, error) {
	ml, ok := f["max_length"]
	if !ok || ml == nil {
		return DefaultTextMaxLength, nil
	}
	if typ != FieldText {
		return 0, settingsError("%s.max_length 只有 text 类型能设", at)
	}
	n, isInt := integer(ml)
	if !isInt || n < 1 || n > maxTextMaxLength {
		return 0, settingsError("%s.max_length 要是 1–%d 的整数", at, maxTextMaxLength)
	}
	return int(n), nil
}

// checkFieldDefault 校验著录项的默认值：字符串，按类型是合法的文本、日期或 options 里的一项。
func checkFieldDefault(v any, at, typ string, options []string, maxLength int) error {
	switch d := v.(type) {
	case nil:
	case string:
		switch typ {
		case FieldText:
			if why := CheckTextValue(d, maxLength); why != "" {
				return settingsError("%s.default %s", at, why)
			}
		case FieldDate:
			if !IsValidDateValue(d) {
				return settingsError("%s.default 不是合法的日期（%s）", at, strings.Join(DateFormats, "、"))
			}
		case FieldEnum:
			if !slices.Contains(options, d) {
				return settingsError("%s.default 不在 options 里", at)
			}
		}
	default:
		return settingsError("%s.default 必须是字符串", at)
	}
	return nil
}

func object(v any, at string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, settingsError("%s 必须是对象", at)
	}
	return m, nil
}

func nonEmptyString(v any, at string) (string, error) {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", settingsError("%s 必须是非空字符串", at)
	}
	return s, nil
}

// stringArray：至少一个非空字符串的数组。
func stringArray(v any, at string) ([]string, error) {
	arr, ok := v.([]any)
	if ok && len(arr) > 0 {
		out := make([]string, 0, len(arr))
		for _, x := range arr {
			s, isStr := x.(string)
			if !isStr || strings.TrimSpace(s) == "" {
				ok = false
				break
			}
			out = append(out, s)
		}
		if ok {
			return out, nil
		}
	}
	return nil, settingsError("%s 必须是至少一个非空字符串的数组", at)
}

// integer：JSON 整数（json.Number，没有小数点和指数）。
func integer(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

// IsValidDateValue：`YYYY`、`YYYY-MM`、`YYYY-MM-DD` 之一，年份 0001–9999，月、日要真实存在（含闰年）。
func IsValidDateValue(v string) bool {
	var layout string
	switch len(v) {
	case 4:
		layout = "2006"
	case 7:
		layout = "2006-01"
	case 10:
		layout = "2006-01-02"
	default:
		return false
	}
	for i, c := range v {
		if (i == 4 || i == 7) && len(v) > i {
			if c != '-' {
				return false
			}
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	t, err := time.Parse(layout, v)
	return err == nil && t.Year() >= 1
}

// CheckTextValue：text 的值不超过 maxLength 个字符，不能有控制字符（换行、回车、制表符可以）。合格时返回空串。
func CheckTextValue(v string, maxLength int) string {
	if utf8.RuneCountInString(v) > maxLength {
		return fmt.Sprintf("最长 %d 个字符", maxLength)
	}
	if names.HasControlChars(v) {
		return "不能有控制字符"
	}
	return ""
}
