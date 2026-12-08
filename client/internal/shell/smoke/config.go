package smoke

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// imageConfig：自检里取图、缓存、切块的参数（环境变量，沿用上一版的名字），并打开 images、csp 两个能力。
//
//	DOCLITE_SMOKE_CACHE          cold（默认，先清空自检的缓存，要求全部未命中）或 warm（要求全部命中）
//	DOCLITE_SMOKE_IMG_PROJECT    项目编码，默认第一个能进的项目
//	DOCLITE_SMOKE_IMG_FOLDER     从项目根起的文件夹路径（/ 分隔），默认按层找第一个有文件的
//	DOCLITE_SMOKE_IMG_COUNT      取前几个文件，默认 8（1–100）
//	DOCLITE_SMOKE_TILES_PROJECT  切块用的项目编码，默认同 IMG_PROJECT
//	DOCLITE_SMOKE_TILES_FOLDER   切块用的文件夹，默认按层找第一个同时有文件名含 g4、lzw 的 TIFF 的
//	DOCLITE_SMOKE_TILES_FILES    实测用：逗号分隔的文件名（要和 TILES_FOLDER 一起给），改为切这几个
func imageConfig(c *Config) {
	c.Capabilities.Images = true
	c.Capabilities.CSP = true
	env := func(name string) *string {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return &v
		}
		return nil
	}
	if os.Getenv("DOCLITE_SMOKE_CACHE") == "warm" {
		c.ImageCache.Mode = "warm"
	}
	c.ImageCache.Project = env("DOCLITE_SMOKE_IMG_PROJECT")
	c.ImageCache.Folder = env("DOCLITE_SMOKE_IMG_FOLDER")
	if n, err := strconv.Atoi(os.Getenv("DOCLITE_SMOKE_IMG_COUNT")); err == nil && n >= 1 && n <= 100 {
		c.ImageCache.Count = n
	}
	c.Tiles.Project = env("DOCLITE_SMOKE_TILES_PROJECT")
	c.Tiles.Folder = env("DOCLITE_SMOKE_TILES_FOLDER")
	if files := env("DOCLITE_SMOKE_TILES_FILES"); files != nil && c.Tiles.Folder != nil {
		for _, f := range strings.Split(*files, ",") {
			if f = strings.TrimSpace(f); f != "" {
				c.Tiles.Files = append(c.Tiles.Files, f)
			}
		}
	}
}

// Rescan 是 smoke_config 的 rescan（web/src/lib/shell.ts 的 SmokeConfig['rescan']），从环境变量读：
//
//	DOCLITE_SMOKE_RESCAN_PATH     重扫件（本机文件；设置了才跑 rescan 一步，壳用它代替系统对话框）
//	DOCLITE_SMOKE_RESCAN_FILE_ID  要重扫的文件；不设时取项目待重扫列表的第一个
//	DOCLITE_SMOKE_RESCAN_PROJECT  项目编码；不设时取第一个能进的项目
//	DOCLITE_SMOKE_RESCAN_EXPECT   done（默认）或 incomplete（给的是写了一半的文件，要求壳不发请求）
type Rescan struct {
	Enabled  bool    `json:"enabled"`
	FileName *string `json:"file_name"`
	FileID   *string `json:"file_id"`
	Project  *string `json:"project"`
	Expect   string  `json:"expect"`
}

const rescanPathEnv = "DOCLITE_SMOKE_RESCAN_PATH"

func envPtr(name string) *string {
	if v := os.Getenv(name); v != "" {
		return &v
	}
	return nil
}

func rescanConfig() Rescan {
	c := Rescan{Expect: "done"}
	path := os.Getenv(rescanPathEnv)
	if path == "" {
		return c
	}
	name := filepath.Base(path)
	c.Enabled = true
	c.FileName = &name
	c.FileID = envPtr("DOCLITE_SMOKE_RESCAN_FILE_ID")
	c.Project = envPtr("DOCLITE_SMOKE_RESCAN_PROJECT")
	if os.Getenv("DOCLITE_SMOKE_RESCAN_EXPECT") == "incomplete" {
		c.Expect = "incomplete"
	}
	return c
}
