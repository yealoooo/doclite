package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateSettings(t *testing.T) {
	good := map[string]any{
		"review":     map[string]any{"reject_reasons": []string{"blur", "自定义原因"}, "rescan_reassign": "same_reviewer"},
		"export":     map[string]any{"require_locked_item": false, "retention_days": 30},
		"archive_no": map[string]any{"template": "{fonds}-{year}-{item_no:03}"},
		"catalog":    map[string]any{"lock_requires_approved": false},
		"item_fields": []any{
			map[string]any{"key": "author", "label": "责任者", "type": "text", "required": true, "options": []any{}, "max_length": 50, "default": "某单位"},
			map[string]any{"key": "date", "label": "日期", "type": "date", "required": false, "options": []any{}, "max_length": nil, "default": "2025-02-28"},
			map[string]any{"key": "level", "label": "密级", "type": "enum", "options": []any{"公开", "内部"}, "default": "公开"},
		},
		"scan_hint":    map[string]any{"color_mode": "gray", "dpi": 300, "format": nil},
		"auto_process": map[string]any{"未知": []any{1, 2}},
	}
	raw, _ := json.Marshal(good)
	if out, err := validateSettings(raw); err != nil || string(out) != string(raw) {
		t.Fatalf("合法的 settings：%v", err)
	}
	bad := []struct {
		settings any
		msg      string
	}{
		{[]any{1}, "必须是 JSON 对象"},
		{map[string]any{"review": map[string]any{"reject_reasons": []any{}}}, "review.reject_reasons"},
		{map[string]any{"review": map[string]any{"rescan_reassign": "any"}}, "rescan_reassign"},
		{map[string]any{"export": map[string]any{"retention_days": 0}}, "retention_days"},
		{map[string]any{"export": map[string]any{"retention_days": 7.5}}, "retention_days"},
		{map[string]any{"export": map[string]any{"require_locked_item": "yes"}}, "require_locked_item"},
		{map[string]any{"catalog": map[string]any{"lock_requires_approved": 1}}, "lock_requires_approved"},
		{map[string]any{"archive_no": map[string]any{"template": "{fonds}-{year}"}}, "档号模板"},
		{map[string]any{"archive_no": map[string]any{"template": "{fonds}{item_no}"}}, "档号模板"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "title", "label": "题名", "type": "text"}}}, "item_fields[0].key"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "text"}, map[string]any{"key": "a", "label": "B", "type": "text"}}}, "item_fields[1].key"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "number"}}}, "item_fields[0].type"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "enum"}}}, "item_fields[0]"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "enum", "options": []any{" 公开"}}}}, "item_fields[0].options[0]"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "date", "max_length": 10}}}, "item_fields[0].max_length"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "text", "max_length": 10001}}}, "item_fields[0].max_length"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "text", "max_length": 3, "default": "超过三个字"}}}, "item_fields[0].default"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "date", "default": "2025-02-30"}}}, "item_fields[0].default"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "enum", "options": []any{"x"}, "default": "y"}}}, "item_fields[0].default"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "", "label": "A", "type": "text"}}}, "item_fields[0].key"},
		{map[string]any{"big": strings.Repeat("x", 64<<10)}, "KiB"},
		{map[string]any{"scan_hint": []any{}}, "scan_hint 必须是对象"},
		{map[string]any{"scan_hint": map[string]any{"color_mode": "rgb"}}, "scan_hint.color_mode"},
		{map[string]any{"scan_hint": map[string]any{"dpi": 99}}, "scan_hint.dpi"},
		{map[string]any{"scan_hint": map[string]any{"dpi": "300"}}, "scan_hint.dpi"},
		{map[string]any{"scan_hint": map[string]any{"format": "jpg"}}, "scan_hint.format"},
		{map[string]any{"item_fields": map[string]any{}}, "item_fields 必须是数组"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "text", "required": "yes"}}}, "item_fields[0].required"},
		{map[string]any{"item_fields": []any{map[string]any{"key": "a", "label": "A", "type": "text", "default": 1}}}, "item_fields[0].default"},
	}
	for _, b := range bad {
		raw, _ := json.Marshal(b.settings)
		_, err := validateSettings(raw)
		if err == nil || !strings.HasPrefix(err.Error(), "invalid_input: settings 不对：") || !strings.Contains(err.Error(), b.msg) {
			t.Errorf("settings %.80v：%v", b.settings, err)
		}
	}
	if _, err := validateSettings([]byte("{")); err == nil {
		t.Error("不是 JSON 应 400")
	}
}
