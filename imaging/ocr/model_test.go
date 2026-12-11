package ocr

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"doclite/imaging/docmodel"
	"doclite/imaging/infer"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// openEngine 是加载好的识别（medium + medium，4 个线程）；orient 时带上修图用的方向模型。没有模型文件、这个平台没有推理库时跳过。
func openEngine(t *testing.T, orient bool) *Engine {
	t.Helper()
	dir := os.Getenv("OCR_MODELS_DIR")
	if dir == "" {
		t.Skip("没设 OCR_MODELS_DIR（识别模型不在仓库里）")
	}
	p := Paths{Det: filepath.Join(dir, "PP-OCRv6_medium_det.onnx"), Rec: filepath.Join(dir, "PP-OCRv6_medium_rec.onnx")}
	for _, f := range []string{p.Det, p.Rec} {
		if _, err := os.Stat(f); err != nil {
			t.Skipf("没有识别模型文件：%v", err)
		}
	}
	rtDir := t.TempDir()
	rt, err := infer.Open(rtDir)
	if err != nil {
		if errors.Is(err, infer.ErrNotEmbedded) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	opt := Options{Threads: 4}
	if orient {
		opt.Orient = docmodel.New(rtDir, nil)
	}
	e, err := Open(rt, p, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// stampPage 是合成的盖章页（红头文件，同 docmodel、layout 的测试样本）。
func stampPage(t *testing.T) *raster.Raster {
	return testkit.LoadRaster(t, filepath.Join("..", "docmodel", "testdata", "scan-stamp.jpg"))
}

// 正的页：认出标题、文号、正文里的数字；行在图里，按先上后左排；每行的字的边界比字数多一个。
func TestRecognizePage(t *testing.T) {
	e := openEngine(t, true)
	img := stampPage(t)
	res, err := e.Recognize(context.Background(), img)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rotation != 0 || res.RotationBy != ByModel || res.Engine != "pp-ocrv6-medium/1" || res.Width != img.W || res.Height != img.H {
		t.Fatalf("方向 %d（%s），版本 %s，尺寸 %d×%d", res.Rotation, res.RotationBy, res.Engine, res.Width, res.Height)
	}
	text := pageText(res)
	for _, want := range []string{"某某市档案局文件", "二〇二五年第一季度办公会议纪要", "合格率99.6%", "照归档范围和保管期限表的要求"} {
		if !strings.Contains(text, want) {
			t.Errorf("没认出 %q：\n%s", want, text)
		}
	}
	score, _ := charMean(res.Lines, func(l Line) (string, float64) { return l.Text, l.Score })
	chars := 0
	for _, l := range res.Lines {
		chars += utf8.RuneCountInString(l.Text)
	}
	if score < 0.9 || chars < 300 {
		t.Errorf("把握 %.3f，%d 个字", score, chars)
	}
	prevY := -1.0
	for _, l := range res.Lines {
		if len(l.Bounds) != utf8.RuneCountInString(l.Text)+1 || l.Vertical {
			t.Errorf("%q：边界 %v，竖 %v", l.Text, l.Bounds, l.Vertical)
		}
		for _, p := range l.Quad {
			if p[0] < 0 || p[1] < 0 || p[0] > float64(img.W) || p[1] > float64(img.H) {
				t.Fatalf("%q 出了图：%v", l.Text, l.Quad)
			}
		}
		if l.Quad[0][0] > l.Quad[1][0] || l.Quad[0][1] > l.Quad[3][1] {
			t.Errorf("%q 的四个角不是左上、右上、右下、左下：%v", l.Text, l.Quad)
		}
		if c := lineCenter(l.Quad); c[1] < prevY-20 {
			t.Errorf("%q 排在上面一行之后：%v", l.Text, c)
		} else {
			prevY = c[1]
		}
	}
}

// 歪着放的页：方向模型有把握时用它的；没有方向模型时兜底也认对。字和正的页一样，行的位置换回存着的图（转过的那张）。
func TestRecognizeRotated(t *testing.T) {
	withModel, fallback := openEngine(t, true), openEngine(t, false)
	img := stampPage(t)
	ctx := context.Background()
	upright, err := withModel.Recognize(ctx, img)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		e      *Engine
		stored int // 存着的图是正的页顺时针转了多少
		by     string
	}{{withModel, 90, ByModel}, {fallback, 180, ByFallback}, {fallback, 270, ByFallback}} {
		rotated := raster.Rotate(img, tc.stored)
		res, err := tc.e.Recognize(ctx, rotated)
		if err != nil {
			t.Fatal(err)
		}
		if want := (360 - tc.stored) % 360; res.Rotation != want || res.RotationBy != tc.by {
			t.Errorf("转了 %d°：测出要转 %d°（%s），应为 %d°（%s）", tc.stored, res.Rotation, res.RotationBy, want, tc.by)
			continue
		}
		if res.Lines[0].Text != upright.Lines[0].Text || !strings.Contains(pageText(res), "二〇二五年第一季度办公会议纪要") {
			t.Errorf("转了 %d°：第一行 %q，应为 %q", tc.stored, res.Lines[0].Text, upright.Lines[0].Text)
		}
		// 标题行的中心：换回正的页上，和正的页认出的差不到几个像素。
		c := toFrame(lineCenter(res.Lines[0].Quad), res.Rotation, rotated.W, rotated.H)
		if want := lineCenter(upright.Lines[0].Quad); math.Hypot(c[0]-want[0], c[1]-want[1]) > 8 {
			t.Errorf("转了 %d°：标题行换回正的页在 %v，正的页上在 %v", tc.stored, c, want)
		}
	}
}

// pageText 是整页的字：按阅读顺序，行之间换行。
func pageText(r *Result) string {
	lines := make([]string, len(r.Lines))
	for i, l := range r.Lines {
		lines[i] = l.Text
	}
	return strings.Join(lines, "\n")
}
