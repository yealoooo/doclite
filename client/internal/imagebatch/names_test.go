package imagebatch

import "testing"

// 输出文件名：去掉扩展名加输出格式的；本机重名写成"名字 (1).ext"……，不覆盖已有的。
func TestNames(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{{"扫描 001.TIFF", "jpg", "扫描 001.jpg"}, {"a.b.png", "tif", "a.b.tif"}, {"noext", "png", "noext.png"},
		{".jpg", "jpg", ".jpg.jpg"}} {
		if got := OutputName(c[0], c[1]); got != c[2] {
			t.Errorf("OutputName(%q, %q) = %q，要 %q", c[0], c[1], got, c[2])
		}
	}
	taken := map[string]bool{"a.jpg": true, "a (1).jpg": true, "b": true}
	has := func(n string) bool { return taken[n] }
	for _, c := range [][2]string{{"a.jpg", "a (2).jpg"}, {"c.jpg", "c.jpg"}, {"b", "b (1)"}} {
		if got := FreeName(c[0], has); got != c[1] {
			t.Errorf("FreeName(%q) = %q，要 %q", c[0], got, c[1])
		}
	}
}
