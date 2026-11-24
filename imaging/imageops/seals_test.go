package imageops

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// 合成和章框（M19-3，假检测器）：没有印章检测器照旧（不写 seals）；找到框写进 seals；测不了时印章增强记 unavailable（带原因）、
// 不写进参数，文字增强照旧；没有章时印章增强记 nothing、不写，只有记下了文字增强才写 `seals: []`；参数里已有 seals 不再找；
// 灰度图、没有这两个操作时不找；找的时候用最后的方向。
func TestComposeSeals(t *testing.T) {
	boxes := []imageedit.SealBox{{X: 348, Y: 528, W: 144, H: 144}}
	found := &imageedit.SealResult{Status: imageedit.SealsDetected, Boxes: boxes}
	none := &imageedit.SealResult{Status: imageedit.SealsDetected, Boxes: []imageedit.SealBox{}}
	down := &imageedit.SealResult{Status: imageedit.SealsUnavailable, Reason: "服务端没有版面模型"}
	medium, small := str("medium"), str("small")
	for _, tc := range []struct {
		name    string
		cur     imageedit.Settings
		ops     string
		mode    imagehdr.ColorMode
		seals   *imageedit.SealResult
		calls   int
		want    []imageedit.SealBox // nil：不写
		seal    *string
		results []string
	}{
		{"没有检测器", imageedit.Settings{}, `[{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"}]`,
			imagehdr.ColorColor, nil, 1, nil, medium, []string{"applied", "applied"}},
		{"找到了", imageedit.Settings{}, `[{"type":"rotate","by":90},{"type":"seal","level":"medium"}]`,
			imagehdr.ColorColor, found, 1, boxes, medium, []string{"applied", "applied"}},
		{"只开文字增强也找", imageedit.Settings{}, `[{"type":"text_enhance","level":"small"}]`,
			imagehdr.ColorColor, found, 1, boxes, nil, []string{"applied"}},
		{"测不了", imageedit.Settings{Seal: small}, `[{"type":"seal","level":"large"},{"type":"text_enhance","level":"small"}]`,
			imagehdr.ColorColor, down, 1, nil, small, []string{"unavailable", "applied"}},
		{"没有章、只开印章增强", imageedit.Settings{}, `[{"type":"seal","level":"medium"}]`,
			imagehdr.ColorColor, none, 1, nil, nil, []string{"nothing"}},
		{"没有章、两个都开", imageedit.Settings{}, `[{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"}]`,
			imagehdr.ColorColor, none, 1, []imageedit.SealBox{}, nil, []string{"nothing", "applied"}},
		{"已经有框", imageedit.Settings{Seals: boxes}, `[{"type":"seal","level":"medium"}]`,
			imagehdr.ColorColor, down, 0, boxes, medium, []string{"applied"}},
		{"已经测过、没有章", imageedit.Settings{Seals: []imageedit.SealBox{}}, `[{"type":"seal","level":"medium"}]`,
			imagehdr.ColorColor, found, 0, []imageedit.SealBox{}, nil, []string{"nothing"}},
		{"灰度图", imageedit.Settings{}, `[{"type":"seal","level":"medium"},{"type":"text_enhance","level":"small"}]`,
			imagehdr.ColorGray, found, 0, nil, nil, []string{"not_applicable", "applied"}},
		{"没有这两个操作", imageedit.Settings{}, `[{"type":"whiten","level":"small"}]`,
			imagehdr.ColorColor, found, 0, nil, nil, []string{"applied"}},
	} {
		d := &fakeDetector{seals: tc.seals}
		st, res := compose(t, tc.cur, tc.ops, true, tc.mode, d)
		if d.calls["seals"] != tc.calls {
			t.Errorf("%s：找了 %d 次，应为 %d", tc.name, d.calls["seals"], tc.calls)
		}
		if !reflect.DeepEqual(st.Seals, tc.want) {
			t.Errorf("%s：seals = %#v，应为 %#v", tc.name, st.Seals, tc.want)
		}
		if !reflect.DeepEqual(st.Seal, tc.seal) {
			t.Errorf("%s：seal = %v，应为 %v", tc.name, st.Seal, tc.seal)
		}
		for i, r := range res {
			if r.Status != tc.results[i] {
				t.Errorf("%s：第 %d 个操作 %s，应为 %s", tc.name, i+1, r.Status, tc.results[i])
			}
			if (r.Reason != "") != (r.Status == StatusUnavailable) || r.Status == StatusUnavailable && r.Reason != down.Reason {
				t.Errorf("%s：第 %d 个操作的原因 %q", tc.name, i+1, r.Reason)
			}
		}
		raw, _ := imageedit.EditOps(st, "")
		if has := strings.Contains(string(raw), `"seals"`); has != (tc.want != nil) {
			t.Errorf("%s：edit_ops %s", tc.name, raw)
		}
	}
	// 找的时候用最后的方向；结果的 JSON 只有 unavailable 带 reason。
	d := &fakeDetector{seals: found}
	compose(t, imageedit.Settings{Rotate: 90}, `[{"type":"seal","level":"small"},{"type":"rotate","by":90}]`, true, imagehdr.ColorColor, d)
	if d.sealDeg != 180 {
		t.Errorf("应当在最后的方向（180）上找，得到 %d", d.sealDeg)
	}
	if b, _ := json.Marshal(applied()); string(b) != `{"status":"applied","value":null}` {
		t.Errorf("applied 的 JSON：%s", b)
	}
	if b, _ := json.Marshal(Result{Status: StatusUnavailable, Reason: "x"}); string(b) != `{"status":"unavailable","value":null,"reason":"x"}` {
		t.Errorf("unavailable 的 JSON：%s", b)
	}
}

// sealSource 是假的印章检测器：在给它的图上找明显偏红的像素，外接框当一个章（分数 0.9），另给 25 个分数低的小框。
type sealSource struct{ got [2]int }

func (s *sealSource) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	s.got = [2]int{img.W, img.H}
	if !want.Seals {
		return imageedit.LayoutFound{Photos: imageedit.FoundSet{OK: want.Photos}}
	}
	x0, y0, x1, y1 := img.W, img.H, -1, -1
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			if p := img.Pix[(y*img.W+x)*3:]; int(p[0])-int(p[1]) > 60 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	var out []imageedit.FoundBox
	for i := range 25 {
		out = append(out, imageedit.FoundBox{X: float64(i), Y: 1, W: 2, H: 2, Score: 0.01 * float64(i)})
	}
	out = append(out, imageedit.FoundBox{X: float64(x0), Y: float64(y0), W: float64(x1 - x0 + 1), H: float64(y1 - y0 + 1), Score: 0.9})
	return imageedit.LayoutFound{Seals: imageedit.FoundSet{OK: true, Boxes: out}}
}

// 从真的预览上找（M19-3）：转过 90° 的缩小图给检测器，框换回原图转正后的全尺寸坐标、按分数留 20 个；Env 没给检测器时结果和
// 以前一样（不写 seals）。
func TestComposeSealsFromPreview(t *testing.T) {
	const W, H = 600, 800
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := range H {
		for x := range W {
			c := color.RGBA{255, 255, 255, 255}
			if dx, dy := float64(x)+0.5-430, float64(y)+0.5-610; dx*dx+dy*dy <= 50*50 { // 红章：[380, 480)×[560, 660)
				c = color.RGBA{210, 40, 40, 255}
			}
			img.Set(x, y, c)
		}
	}
	path := filepath.Join(t.TempDir(), "page.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ops := parse(t, `[{"type":"rotate","by":90},{"type":"seal","level":"medium"}]`)
	src := &sealSource{}
	for _, sd := range []imageedit.LayoutDetector{nil, src} {
		env := imageedit.NewEnv(imageedit.EnvConfig{Layout: sd, Memory: membudget.New(1 << 30)})
		pv, err := env.LoadPreview(context.Background(), path, 300) // 225×300，全尺寸是它的 8/3 倍
		if err != nil {
			t.Fatal(err)
		}
		st, res, err := Compose(imageedit.Settings{}, ops, true, W, H, pv.Info.ColorMode, pv.Detector())
		if err != nil || res[1].Status != StatusApplied {
			t.Fatalf("%v %v", err, res)
		}
		if sd == nil {
			if st.Seals != nil {
				t.Errorf("没有检测器时不该写 seals：%v", st.Seals)
			}
			continue
		}
		if src.got != [2]int{300, 225} {
			t.Errorf("给检测器的应是转过 90° 的缩小图（300×225），得到 %v", src.got)
		}
		if len(st.Seals) != imageedit.MaxSeals {
			t.Fatalf("应留 20 个框，得到 %d", len(st.Seals))
		}
		if b := st.Seals[0]; b.X > 380 || b.Y > 560 || b.X+b.W < 480 || b.Y+b.H < 660 || b.X < 374 || b.Y < 554 ||
			b.X+b.W > 486 || b.Y+b.H > 666 {
			t.Errorf("换回来的框 %+v，应包住 (380,560)–(480,660)、差不多一样大", b)
		}
	}
}
