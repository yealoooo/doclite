package tiles_test

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"doclite/client/internal/tiles"
	"doclite/client/internal/upload"
	"doclite/imaging/cover"
	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/imgencode"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// imgdecode（imaging）的几个用户：封面（upload）、切块（tiles）。夹具 testdata/tiff-jpeg-rgb.tif、tiff-jpeg-rgb-ids.tif 是
// imaging/imgdecode/testdata 里的副本（来历见那边的 imgdecode_test.go；各模块各带各的夹具）。

// 封面（upload）和切块（tiles）经 imgdecode 解 JPEG 压缩的 TIFF：做出来的封面、最高一级的块，和同一画面的 LZW 样本
// 做出来的比较平均颜色（RGB 当成 YCbCr 再转一次会整体偏紫，这里会发现）。
func TestCoverAndTilesJPEGTIFF(t *testing.T) {
	lzw := decodeRef(t, "../../testdata/samples/tiff-lzw-rgb.tif").(*image.RGBA)
	crop := func(w, h int) image.Image { return lzw.SubImage(image.Rect(0, 0, w, h)) }
	ycbcr := "../../testdata/samples/tiff-jpeg-ycbcr.tif"
	rgb := "testdata/tiff-jpeg-rgb.tif"
	rgbIDs := "testdata/tiff-jpeg-rgb-ids.tif"

	decode := func(t *testing.T, data []byte) image.Image {
		t.Helper()
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	for _, c := range []struct {
		path string
		ref  image.Image
	}{{ycbcr, lzw}, {rgbIDs, crop(160, 136)}} { // 封面是整页缩小的，和 LZW 样本整页比
		t.Run("封面 "+filepath.Base(c.path), func(t *testing.T) {
			cv := upload.MakeCover(context.Background(), membudget.New(1<<30), c.path)
			if cv.Data == nil {
				t.Fatalf("没有生成封面：%s", cv.Reason)
			}
			want, err := cover.Encode(c.ref, 1)
			if err != nil {
				t.Fatal(err)
			}
			got, ref := decode(t, cv.Data), decode(t, want)
			if got.Bounds() != ref.Bounds() {
				t.Fatalf("封面 %v，应为 %v", got.Bounds(), ref.Bounds())
			}
			compareColors(t, got, ref)
		})
	}

	// 400×421 最高一级（9）只有一块，和 LZW 样本左上角比；595×842 的样本只有版式和 LZW 样本相同（文字行不同），
	// 看第 9 级（缩小一半，一块 298×421）的整页。
	for _, c := range []struct {
		path        string
		level, w, h int
		ref         image.Image
	}{{rgb, 9, 400, 421, crop(400, 421)}, {ycbcr, 9, 298, 421, lzw}} {
		t.Run("切块 "+filepath.Base(c.path), func(t *testing.T) {
			plan, err := tiles.NewPlan(c.path)
			if err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			if _, err := plan.Generate(context.Background(), out, tiles.Options{}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, tiles.TilePath(c.level, 0, 0, "jpg")))
			if err != nil {
				t.Fatal(err)
			}
			got := decode(t, data)
			if b := got.Bounds(); b.Dx() != c.w || b.Dy() != c.h {
				t.Fatalf("块是 %v，应为 %d×%d", b, c.w, c.h)
			}
			compareColors(t, got, c.ref)
		})
	}
}

// BMP、GIF、WebP（M11-7）：经这个包解码、切块，最高一级（40×56 只有一块）和解码器直接解出的原图比较平均颜色；块的颜色
// 跟着文件头的颜色模式走（1 位黑白 → 1 位 PNG，灰度 → 灰度 JPEG）。带透明的块铺了白底，只看能切出来。
func TestTilesBMPGIFWebP(t *testing.T) {
	for _, c := range []struct {
		file   string
		mode   tiles.Mode
		format string
	}{
		{"bmp-rgb24.bmp", tiles.ModeRGB, "jpg"},
		{"bmp-1bit.bmp", tiles.ModeBilevel, "png"},
		{"bmp-gray4.bmp", tiles.ModeGray, "jpg"},
		{"gif-single.gif", tiles.ModeRGB, "jpg"},
		{"webp-lossy.webp", tiles.ModeRGB, "jpg"},
		{"webp-lossy-alpha.webp", tiles.ModeRGB, "jpg"},
		{"webp-lossless-alpha.webp", tiles.ModeRGB, "jpg"},
	} {
		t.Run(c.file, func(t *testing.T) {
			path := filepath.Join("../../testdata/samples", c.file)
			plan, err := tiles.NewPlan(path)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Mode != c.mode || plan.Format != c.format || plan.Width != 40 || plan.Height != 56 {
				t.Fatalf("计划不对：%+v", plan)
			}
			out := t.TempDir()
			if _, err := plan.Generate(context.Background(), out, tiles.Options{}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, tiles.TilePath(6, 0, 0, c.format)))
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if b := got.Bounds(); b.Dx() != 40 || b.Dy() != 56 {
				t.Fatalf("块是 %v，应为 40×56", b)
			}
			if strings.Contains(c.file, "alpha") {
				return
			}
			ref, _, err := image.Decode(bytes.NewReader(readFile(t, path)))
			if err != nil {
				t.Fatal(err)
			}
			compareColors(t, got, ref)
		})
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 修图（imaging/imageedit）存出来的 1 位 TIFF G4 能切块：1 位黑白（最高一级是 1 位 PNG）。
func TestTilesEditedG4(t *testing.T) {
	r := &raster.Raster{W: 301, H: 207, Ch: 1, Pix: bytes.Repeat([]byte{255}, 301*207)}
	for y := 20; y < 180; y += 12 {
		for x := 10; x < 290; x++ {
			r.Pix[y*r.W+x] = 0
		}
	}
	data, err := imgencode.Encode(r, imgencode.Output{Format: imagehdr.TIFF, Gray: true, Bilevel: true}, 300,
		imgdecode.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "g4.tif")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := tiles.NewPlan(path)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != tiles.ModeBilevel {
		t.Fatalf("切块的颜色 %s", plan.Mode)
	}
	if _, err := plan.Generate(context.Background(), t.TempDir(), tiles.Options{}); err != nil {
		t.Fatal(err)
	}
}

// decodeRef 用 x/image/tiff 解参照用的 TIFF（无压缩、LZW）。
func decodeRef(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := tiff.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// compareColors：整张的平均颜色每个通道相差不超过 6；4×4 的每格不超过 24（格子按比例取，两边尺寸可以不同）。同
// imaging/imgdecode 的测试、server 导出的 sips 测试的标准。
func compareColors(t *testing.T, got, ref image.Image) {
	t.Helper()
	g, r := meanRGB(got, 0, 0, 1, 1), meanRGB(ref, 0, 0, 1, 1)
	for c := range 3 {
		if math.Abs(g[c]-r[c]) > 6 {
			t.Fatalf("整张的平均颜色是 %.0f，参照是 %.0f（偏色）", g, r)
		}
	}
	const n = 4
	for gy := range n {
		for gx := range n {
			x0, y0, x1, y1 := float64(gx)/n, float64(gy)/n, float64(gx+1)/n, float64(gy+1)/n
			g, r := meanRGB(got, x0, y0, x1, y1), meanRGB(ref, x0, y0, x1, y1)
			for c := range 3 {
				if math.Abs(g[c]-r[c]) > 24 {
					t.Fatalf("第 %d 行第 %d 格的平均颜色是 %.0f，参照是 %.0f（位置或颜色不对）", gy+1, gx+1, g, r)
				}
			}
		}
	}
}

// meanRGB 是 [x0, x1) × [y0, y1)（按宽高的比例）的平均颜色（0–255）。
func meanRGB(img image.Image, x0, y0, x1, y1 float64) [3]float64 {
	b := img.Bounds()
	var sum [3]float64
	var n float64
	for y := int(y0 * float64(b.Dy())); y < int(y1*float64(b.Dy())); y++ {
		for x := int(x0 * float64(b.Dx())); x < int(x1*float64(b.Dx())); x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			sum[0] += float64(r) / 257
			sum[1] += float64(g) / 257
			sum[2] += float64(bl) / 257
			n++
		}
	}
	return [3]float64{sum[0] / n, sum[1] / n, sum[2] / n}
}
