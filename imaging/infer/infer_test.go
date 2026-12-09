package infer

import (
	"os"
	"path/filepath"
	"testing"
)

// testDir 是这个包的测试共用的目录：推理库解一次（每次约 1–2 秒），TestExtract 先在空目录里解，后面的直接用。
var testDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "infer-test-")
	if err != nil {
		panic(err)
	}
	testDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// 解推理库：没有就解出来；文件坏了（比如上次写到一半）重新解；别的版本的目录删掉。
func TestExtract(t *testing.T) {
	if libGz == nil {
		t.Skip("这个平台没有嵌入推理库")
	}
	dir := testDir
	path, err := extract(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "onnxruntime-"+Version, libName); path != want {
		t.Fatalf("解到 %s，应为 %s", path, want)
	}
	if sum, _ := fileSHA256(path); sum != libSHA256 {
		t.Fatalf("校验值 %s", sum)
	}
	if err := os.WriteFile(path, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := extract(dir); err != nil {
		t.Fatal(err)
	}
	if sum, _ := fileSHA256(path); sum != libSHA256 {
		t.Fatalf("坏了的文件没有重新解：%s", sum)
	}
	old := filepath.Join(dir, "onnxruntime-1.0.0")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	removeOldVersions(dir)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("旧版本的目录还在：%v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("当前版本被删了：%v", err)
	}
}

// 加载、建会话出错时给出原因，不崩（模型是坏的）。
func TestBadModel(t *testing.T) {
	if libGz == nil {
		t.Skip("这个平台没有嵌入推理库")
	}
	rt, err := Open(testDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.NewSession([]byte("not a model")); err == nil {
		t.Fatal("坏的模型应该报错")
	}
	if _, err := rt.NewSession(nil); err == nil {
		t.Fatal("空的模型应该报错")
	}
}
