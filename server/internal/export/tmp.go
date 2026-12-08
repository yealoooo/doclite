package export

import "path/filepath"

// TmpDir 是导出用的临时目录：TMP_DIR 下的 exports/（bundle 在里面建每次执行的 export-* 目录，结束时删掉；执行器启动时
// 清上次留下的）。
func TmpDir(base string) string { return filepath.Join(base, "exports") }
