package cover

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"

	"doclite/imaging/imagehdr"
)

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// TestEncodeSize：长边缩到 400、短边按比例；原图更小时不放大；文件头不带方向，以 FF D9 结尾。
func TestEncodeSize(t *testing.T) {
	for _, c := range []struct{ w, h, cw, ch int }{
		{2480, 3508, 283, 400},
		{3508, 2480, 400, 283},
		{300, 120, 300, 120},
		{5000, 3, 400, 1},
	} {
		img := image.NewGray(image.Rect(0, 0, c.w, c.h))
		for i := range img.Pix {
			img.Pix[i] = byte(i)
		}
		data, err := Encode(img, 1)
		if err != nil {
			t.Fatal(err)
		}
		info, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
		if err != nil || info.Format != imagehdr.JPEG || info.Width != c.cw || info.Height != c.ch || info.Orientation != 1 ||
			!bytes.HasSuffix(data, []byte{0xFF, 0xD9}) {
			t.Errorf("%d×%d：%+v %v，期望 %d×%d", c.w, c.h, info, err, c.cw, c.ch)
		}
	}
}

// TestEncodeQuality：质量 75 超过上限的降到 60、再降到 45；45 也超过时报错。
func TestEncodeQuality(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.IntN(256))
	}
	size := map[int]int{}
	for _, q := range qualities {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			t.Fatal(err)
		}
		size[q] = buf.Len()
	}
	for _, c := range []struct{ limit, want int }{
		{size[75], 75}, {size[75] - 1, 60}, {size[60] - 1, 45},
	} {
		data, err := encodeJPEG(img, c.limit)
		if err != nil || len(data) != size[c.want] {
			t.Errorf("上限 %d：%d 字节 %v，期望质量 %d（%d 字节）", c.limit, len(data), err, c.want, size[c.want])
		}
	}
	if _, err := encodeJPEG(img, size[45]-1); err == nil {
		t.Error("质量 45 也超过上限时应当报错")
	}
}

// TestEncodeOrientation：按方向转正——存成横的 300×100、方向 6（顺时针转 90° 显示）的图，封面是竖的 100×300，存的左上角
// （黑块）转到右上角；透明铺白。
func TestEncodeOrientation(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			c := color.NRGBA{0, 0, 0, 0} // 透明 → 白
			if x < 60 && y < 40 {
				c = color.NRGBA{0, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	data, err := Encode(img, 6)
	if err != nil {
		t.Fatal(err)
	}
	out := decode(t, data)
	if b := out.Bounds(); b.Dx() != 100 || b.Dy() != 300 {
		t.Fatalf("尺寸 %v，期望 100×300", b)
	}
	luma := func(x, y int) uint8 { return color.GrayModel.Convert(out.At(x, y)).(color.Gray).Y }
	if luma(90, 20) > 60 || luma(10, 20) < 200 || luma(50, 250) < 200 {
		t.Errorf("右上 %d、左上 %d、下面 %d：黑块应在右上角，其余铺白", luma(90, 20), luma(10, 20), luma(50, 250))
	}
}
