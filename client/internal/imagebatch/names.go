package imagebatch

import (
	"fmt"
	"path/filepath"
	"strings"
)

// OutputName 是存成新文件、写到本机时的文件名：原文件名去掉扩展名，加上输出格式的扩展名（jpg、png、tif）。
// 去掉扩展名后是空的（".jpg"）时用整个原名。
func OutputName(name, ext string) string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == "" {
		stem = name
	}
	return stem + "." + ext
}

// FreeName 给 name 找一个没被占用的名字：name 没人用就是它，否则"名字 (1).ext""名字 (2).ext"……（写本机不覆盖任何已有文件）。
func FreeName(name string, taken func(string) bool) string {
	if !taken(name) {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem, ext = name, ""
	}
	for i := 1; ; i++ {
		if n := fmt.Sprintf("%s (%d)%s", stem, i, ext); !taken(n) {
			return n
		}
	}
}
