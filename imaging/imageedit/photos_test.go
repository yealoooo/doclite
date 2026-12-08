package imageedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
)

// 照片框的写法（M21-3）：不写、null 没有；`[]` 留着、写回去还是 `[]`；框照写；超过 MaxPhotos 个、坐标不对、多余的键是 invalid_settings。
// 生成的结果：没有照片框和 `[]` 一样（Same 也算一样），只在开了背景白化、去噪点或二值化时比框。
func TestPhotosSettings(t *testing.T) {
	parse := func(raw string) Settings {
		t.Helper()
		st, err := ParseSettings(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s：%v", raw, err)
		}
		return st
	}
	ops := func(st Settings) string { b, _ := EditOps(st, nil, ""); return string(b) }
	for _, raw := range []string{`{"whiten":"medium"}`, `{"whiten":"medium","photos":null}`} {
		if st := parse(raw); st.Photos != nil || strings.Contains(ops(st), "photos") {
			t.Errorf("%s：应当没有 photos，得到 %v %s", raw, st.Photos, ops(st))
		}
	}
	empty := parse(`{"whiten":"small","photos":[]}`)
	if empty.Photos == nil || len(empty.Photos) != 0 || empty.Clone().Photos == nil || !strings.Contains(ops(empty), `"photos":[]`) {
		t.Fatalf("[] 应当留着：%#v %s", empty.Photos, ops(empty))
	}
	boxes := parse(`{"whiten":"large","seals":[],"photos":[{"x":10,"y":20,"w":300,"h":400}]}`)
	if want := []PhotoBox{{10, 20, 300, 400}}; !reflect.DeepEqual(boxes.Photos, want) ||
		!strings.Contains(ops(boxes), `"seals":[],"photos":[{"x":10,"y":20,"w":300,"h":400}]`) {
		t.Fatalf("框：%v %s", boxes.Photos, ops(boxes))
	}
	many := strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, MaxPhotos+1)
	for _, bad := range []string{
		`{"photos":[` + many[:len(many)-1] + `]}`,
		`{"photos":[{"x":-1,"y":0,"w":5,"h":5}]}`,
		`{"photos":[{"x":0,"y":0,"w":0,"h":5}]}`,
		`{"photos":[{"x":0,"y":0,"w":5,"h":5,"score":0.9}]}`,
	} {
		var ie *Error
		if _, err := ParseSettings(json.RawMessage(bad)); !errors.As(err, &ie) || ie.Code != CodeInvalidSettings {
			t.Errorf("%s：%v", bad, err)
		}
	}
	if got := UnknownSettingsKeys(json.RawMessage(`{"photos":[{"x":1,"y":1,"w":1,"h":1,"score":1}]}`)); !reflect.DeepEqual(got, []string{"photos[].score"}) {
		t.Errorf("不认识的键：%v", got)
	}

	w := Settings{Whiten: level("medium")}
	with := func(st Settings, p []PhotoBox) Settings { st.Photos = p; return st }
	box := []PhotoBox{{10, 20, 30, 40}}
	if !Same(w, with(w, []PhotoBox{})) || Same(w, with(w, box)) || !Same(with(w, box), with(w, []PhotoBox{{10, 20, 30, 40}})) {
		t.Error("开了背景白化：没有和 [] 一样，有框的不一样")
	}
	if g := (Settings{Grayscale: true}); !Same(g, with(g, box)) {
		t.Error("没开背景白化、去噪点：照片框不影响结果")
	}
	if d := (Settings{Despeckle: level("small")}); Same(d, with(d, box)) {
		t.Error("开了去噪点：有框的不一样")
	}
	if b := (Settings{Binarize: &Binarize{}}); Same(b, with(b, box)) || !Same(b, with(b, []PhotoBox{})) {
		t.Error("开了二值化（M21-4）：有框的不一样，没有和 [] 一样")
	}
}

// photoPage 是 600×800 的发黄的纸（230, 220, 190），中间 [200, 400)×[250, 500) 是一张"照片"：浅色的底（脸、浅色的背景，比纸只暗
// 一点）上一块深色（头发、衣服），右下角一个深色的点（"痣"，去噪点的候选）；框外有一个孤立的小黑点。
func photoPage() *Raster {
	r := plain(600, 800, 230, 220, 190)
	for y := 250; y < 500; y++ {
		for x := 200; x < 400; x++ {
			k := 200 + (x-200)/10 // 浅色的底：200～219
			copy(r.Pix[(y*600+x)*3:], []byte{byte(k), byte(k - 12), byte(k - 25)})
		}
	}
	rect(r, 240, 400, 360, 500, 60, 50, 45)
	disk(r, 380, 300, 4, 40, 40, 40)
	disk(r, 100, 100, 4, 40, 40, 40)
	return r
}

var photoInfo = imagehdr.Info{Width: 600, Height: 800, DPI: 300, ColorMode: imagehdr.ColorColor}

// 背景白化有照片框（M21-3）：框里只按框外的纸色归一（照片的浅色底不被拉白，深浅、颜色比例不变），框外的纸照样变白；框边上没有
// 接缝（框里一圈纸和框外的纸一样白，框外过渡的一圈也是白的）；照片里接近纸白的一段逐渐跟着变白、不出台阶；没有照片框、`[]`、框都在图外的，结果和没有这一项逐字节一样；灰度图同样。
func TestWhitenPhotos(t *testing.T) {
	src := photoPage()
	keep := bytes.Clone(src.Pix)
	render := func(st Settings) *Raster {
		t.Helper()
		out, _, err := plainEnv.Render(src, st, photoInfo, false)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	st := Settings{Whiten: level("medium")}
	plainOut := render(st)
	for _, p := range [][]PhotoBox{{}, {{X: 700, Y: 900, W: 50, H: 50}}} {
		st.Photos = p
		if out := render(st); !bytes.Equal(out.Pix, plainOut.Pix) {
			t.Errorf("照片框 %v：应当和没有照片框一样", p)
		}
	}
	st.Despeckle = level("small")
	st.Photos = nil
	ref := render(st)
	st.Photos = []PhotoBox{}
	if out := render(st); !bytes.Equal(out.Pix, ref.Pix) {
		t.Error("去噪点 + 白化：[] 应当和没有照片框一样")
	}

	// 框比照片每边大 15 像素（框里有一圈纸）。
	st = Settings{Whiten: level("medium"), Photos: []PhotoBox{{X: 185, Y: 235, W: 230, H: 280}}}
	out := render(st)
	if !bytes.Equal(src.Pix, keep) {
		t.Fatal("输入被改了")
	}
	at := func(r *Raster, x, y int) [3]int {
		p := r.Pix[(y*r.W+x)*3:]
		return [3]int{int(p[0]), int(p[1]), int(p[2])}
	}
	// 照片的浅色底：没有框时被拉白（≥ 250），有框时按纸色归一（归一后的亮度在 photoPaperLo 以下的原样）。
	if p := at(plainOut, 300, 280); p[0] < 250 || p[1] < 250 {
		t.Errorf("没有照片框时浅色底应当被拉白（这一步要修的就是它）：%v", p)
	}
	for _, c := range []struct{ x, y int }{{205, 280}, {250, 280}, {300, 280}, {300, 450}} {
		s, o := at(src, c.x, c.y), at(out, c.x, c.y)
		want := [3]int{min(255, s[0]*255/230), min(255, s[1]*255/220), min(255, s[2]*255/190)}
		for k := range 3 {
			if d := o[k] - want[k]; d < -3 || d > 3 {
				t.Errorf("(%d, %d)：%v，应为按纸色归一的 %v", c.x, c.y, o, want)
				break
			}
		}
	}
	// 框外的纸、框里那一圈纸都是 255（和纸一样亮的照常白化：看不出方框）。
	for _, c := range []struct{ x, y int }{{100, 400}, {170, 300}, {184, 300}, {186, 300}, {195, 300}, {300, 240}, {410, 505}} {
		if p := at(out, c.x, c.y); p != [3]int{255, 255, 255} {
			t.Errorf("(%d, %d) 的纸应当是白的：%v", c.x, c.y, p)
		}
	}
	// 照片最亮的一段（归一后接近纸白）逐渐跟着变白：沿着底色从暗到亮的一行，结果一直不变暗（没有台阶），最亮处在只归一和 255 之间。
	prev := 0
	for x := 205; x < 395; x++ {
		p := at(out, x, 280)
		l := lumaOf(byte(p[0]), byte(p[1]), byte(p[2]))
		if l+1 < prev {
			t.Fatalf("(%d, 280) 比左边暗：%d < %d", x, l, prev)
		}
		prev = max(prev, l)
	}
	if p, s := at(out, 395, 280), at(src, 395, 280); p[0] <= s[0]*255/230 || p[1] <= s[1]*255/220 {
		t.Errorf("最亮的底色应当比只归一亮一点：%v（原图 %v）", p, s)
	}

	// 灰度图：框里只归一。
	g := toGray(src)
	ginfo := photoInfo
	ginfo.ColorMode = imagehdr.ColorGray
	gout, _, err := plainEnv.Render(g, st, ginfo, false)
	if err != nil {
		t.Fatal(err)
	}
	paper, face := int(g.Pix[400*600+100]), int(g.Pix[280*600+250])
	if v := int(gout.Pix[280*600+250]); v > face*255/paper+3 || v < face*255/paper-3 || gout.Pix[400*600+100] != 255 ||
		gout.Pix[300*600+190] != 255 {
		t.Errorf("灰度：浅色底 %d（应约 %d），纸 %d", v, face*255/paper, gout.Pix[400*600+100])
	}
}

// 去噪点有照片框（M21-3）：框里的像素一个都不改（照片里的"痣"留着），框外孤立的小点照样去掉；碰到框边的点也不去。
func TestDespecklePhotos(t *testing.T) {
	src := photoPage()
	disk(src, 186, 260, 4, 40, 40, 40) // 跨着框边（框从 185 起）的小点
	render := func(st Settings) *Raster {
		t.Helper()
		out, _, err := plainEnv.Render(src, st, photoInfo, false)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	st := Settings{Despeckle: level("medium")}
	plainOut := render(st)
	if darkest(plainOut, 375, 295, 386, 306) < 150 || darkest(plainOut, 95, 95, 106, 106) < 150 {
		t.Fatal("没有照片框时这两个小点都应当去掉（测试的前提）")
	}
	st.Photos = []PhotoBox{{X: 185, Y: 235, W: 230, H: 280}}
	out := render(st)
	for y := 235; y < 515; y++ {
		for x := 185; x < 415; x++ {
			if i := (y*600 + x) * 3; !bytes.Equal(out.Pix[i:i+3], src.Pix[i:i+3]) {
				t.Fatalf("框里 (%d, %d) 被改了", x, y)
			}
		}
	}
	if darkest(out, 95, 95, 106, 106) < 150 {
		t.Error("框外的小点应当照样去掉")
	}
	if darkest(out, 182, 255, 191, 266) > 100 {
		t.Error("碰到框边的小点不该去")
	}
}

// 照片框换到生成这一步的图上：同章框（转、裁剪的偏移；预览按比例），过渡的宽按 DPI 和缩小的比例换算。
func TestPhotoZones(t *testing.T) {
	st := Settings{Rotate: 90, Photos: []PhotoBox{{X: 100, Y: 200, W: 50, H: 80}},
		Crop: &Crop{X: 10, Y: 20, W: 700, H: 500, Mode: CropCut}}
	z := st.photoZonesAt(photoInfo, 800, 600, pxPerMM(300, 1))
	// 转 90°：原图 (x, y) → (800 − y, x)，框 [100, 150)×[200, 280) → [520, 600)×[100, 150)；减去裁剪的 (10, 20)。
	if z == nil || len(z.boxes) != 1 || z.boxes[0] != [4]int{510, 80, 590, 130} || z.ramp != 12 {
		t.Fatalf("%+v", z)
	}
	if half := st.photoZonesAt(photoInfo, 400, 300, pxPerMM(300, 0.5)); half == nil || half.boxes[0] != [4]int{255, 40, 295, 65} ||
		half.ramp != 6 {
		t.Fatalf("预览（一半）：%+v", half)
	}
	if (Settings{Photos: []PhotoBox{}}).photoZonesAt(photoInfo, 600, 800, 1) != nil ||
		(Settings{Photos: []PhotoBox{{X: 900, Y: 0, W: 5, H: 5}}}).photoZonesAt(photoInfo, 600, 800, 1) != nil {
		t.Error("没有框、框在图外：应当是 nil")
	}
	pw := make([]int32, 600)
	zz := &photoZones{boxes: [][4]int{{10, 10, 50, 50}}, ramp: 4}
	// 框里 256；框外离框 d 个像素（横竖取大的）：d = 1、2、3、4 是 224、160、96、32，再远是 0。
	if !zz.weights(10, pw) || !slices.Equal(pw[5:12], []int32{0, 32, 96, 160, 224, 256, 256}) ||
		!slices.Equal(pw[48:55], []int32{256, 256, 224, 160, 96, 32, 0}) {
		t.Errorf("框里一行：%v %v", pw[5:12], pw[48:55])
	}
	if !zz.weights(8, pw) || !slices.Equal(pw[5:12], []int32{0, 32, 96, 160, 160, 160, 160}) || pw[30] != 160 {
		t.Errorf("框外两行：%v %v", pw[5:12], pw[30])
	}
	if !zz.weights(53, pw) || pw[30] != 32 || zz.weights(54, pw) || zz.weights(5, pw) {
		t.Errorf("框外四行、五行：%v", pw[30])
	}
	if !zz.touches(0, 0, 10, 10) || zz.touches(0, 0, 9, 60) || zz.touches(50, 0, 60, 60) {
		t.Error("touches")
	}
}

// 合成时找书脊阴影（M21-3）：在书脊阴影这一步的输入（转、纠斜、擦除、裁剪之后）上找；左边有阴影的页找得到、和生成时提亮一致，
// 裁掉阴影那一段的、均匀的页、1 位黑白的原图找不到。
func TestDetectSpine(t *testing.T) {
	const W, H = 900, 1200
	info := imagehdr.Info{Width: W, Height: H, DPI: 300, ColorMode: imagehdr.ColorColor}
	shadow := shadedPage(func(x, y int) float64 { return 1 - 0.45*float64(max(0, 110-x))/110 })
	flat := shadedPage(func(int, int) float64 { return 1 })
	for _, tc := range []struct {
		name string
		img  *Raster
		info imagehdr.Info
		st   Settings
		want bool
	}{
		{"左边的阴影", shadow, info, Settings{}, true},
		{"转 180°", shadow, info, Settings{Rotate: 180}, true},
		{"裁掉阴影", shadow, info, Settings{Crop: &Crop{X: 200, Y: 0, W: 700, H: 1200, Mode: CropCut}}, false},
		{"均匀的页", flat, info, Settings{}, false},
		{"1 位黑白", shadow, imagehdr.Info{Width: W, Height: H, DPI: 300, ColorMode: imagehdr.ColorBW}, Settings{}, false},
	} {
		pv := &Preview{env: plainEnv, Img: tc.img, Info: tc.info}
		if got := pv.Detector().DetectSpine(tc.st); got != tc.want {
			t.Errorf("%s：%v，应为 %v", tc.name, got, tc.want)
		}
		if tc.info.ColorMode == imagehdr.ColorBW {
			continue
		}
		on := tc.st
		on.Spine = true
		off, _, err1 := pv.Render(tc.st, false)
		lit, _, err2 := pv.Render(on, false)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if changed := !bytes.Equal(off.Pix, lit.Pix); changed != tc.want {
			t.Errorf("%s：生成时提亮了 %v，合成时找到 %v", tc.name, changed, tc.want)
		}
	}
}
