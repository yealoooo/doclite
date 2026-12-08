package imageedit

import (
	"slices"
	"strings"
	"testing"
)

// 几何变了之后跟着重测（Resettle）：转了方向、改了纠斜的角度时原来的网格重测；角度或网格变了时原来自动测出的裁剪框（方式不变）、
// 擦除框（手画的留着）按新的图重测，找不到的留着；几何没变、手画的框不测。比较时网格按值比、书脊阴影算。
func TestResettle(t *testing.T) {
	old := &Dewarp{Cols: 2, Rows: 2, DY: []int{1, 2, 3, 4}}
	fresh := &Dewarp{Cols: 25, Rows: 8, DY: make([]int, 200)}
	fresh.DY[7] = 30
	cur := Settings{Rotate: 90, Deskew: &Deskew{Angle: 1.5}, Dewarp: old}
	tilted := func(st Settings, angle float64) Settings {
		st = st.Clone()
		st.Deskew = &Deskew{Angle: angle, Auto: true}
		return st
	}

	// 网格去留只在 Resettle 里定：RotateSettings 原样留着，转了方向、改了纠斜角度的算对不上。
	if !RotateSettings(cur, 180, 1000, 600).Dewarp.Equal(old) || !dewarpStale(cur, 270, 1.5) || !dewarpStale(cur, 90, 0) ||
		dewarpStale(cur, 90, 1.5) || dewarpStale(Settings{Rotate: 90}, 0, 3) {
		t.Fatal("dewarpStale 不对")
	}
	for name, next := range map[string]Settings{"转 90°": RotateSettings(cur, 90, 1000, 600), "纠斜": tilted(cur, -2.4)} {
		f := &fakeDetector{grid: fresh}
		if got := Resettle(cur, next, f); !got.Dewarp.Equal(fresh) || !slices.Contains(f.calls, "dewarp") {
			t.Errorf("%s 后应重测：网格 %+v，调用 %v", name, got.Dewarp, f.calls)
		}
	}
	f := &fakeDetector{grid: fresh}
	if got := Resettle(cur, tilted(cur, 1.5), f); !got.Dewarp.Equal(old) || len(f.calls) != 0 {
		t.Fatalf("纠斜角度没变不该重测：%+v，调用 %v", got.Dewarp, f.calls)
	}

	// 比较：网格按值、书脊阴影。
	b := cur.Clone()
	b.Dewarp.DY[0] = 9
	if Same(cur, b) || !Same(cur, cur.Clone()) {
		t.Fatal("网格按值比")
	}
	b = cur.Clone()
	b.Spine = true
	if Same(cur, b) {
		t.Fatal("书脊阴影不一样")
	}

	// 纠斜的角度变了：原来自动测出的裁剪框、擦除框按新的图重测（裁剪的方式不变；手画的擦除框留着）。
	auto := Settings{Rotate: 90, Deskew: &Deskew{Angle: 1.5, Auto: true}, Dewarp: old,
		Crop:  &Crop{X: 1, Y: 2, W: 300, H: 400, Mode: CropFill, Auto: true},
		Erase: []EraseBox{{X: 5, Y: 5, W: 9, H: 9, Auto: true}, {X: 50, Y: 50, W: 5, H: 5}}}
	hole := EraseBox{X: 20, Y: 30, W: 8, H: 8}
	f = &fakeDetector{grid: fresh, box: &Crop{X: 3, Y: 4, W: 200, H: 300}, holes: []EraseBox{hole}}
	got := Resettle(auto, tilted(auto, -2.4), f)
	hole.Auto = true
	if strings.Join(f.calls, ",") != "dewarp,crop,holes" || !f.gridSeen.Equal(fresh) || f.cropTilt != -2.4 ||
		*got.Crop != (Crop{X: 3, Y: 4, W: 200, H: 300, Mode: CropFill, Auto: true}) ||
		!slices.Equal(got.Erase, []EraseBox{{X: 50, Y: 50, W: 5, H: 5}, hole}) {
		t.Fatalf("纠斜变了：%+v，调用 %v", got, f.calls)
	}
	// 只有网格变了也重测；找不到框时原来的留着。
	f = &fakeDetector{}
	next := auto.Clone()
	next.Dewarp = fresh.clone()
	if got = Resettle(auto, next, f); strings.Join(f.calls, ",") != "crop,holes" || *got.Crop != *auto.Crop ||
		!sameBoxes(got.Erase, auto.Erase) {
		t.Fatalf("网格变了、找不到框：%+v，调用 %v", got, f.calls)
	}
	// 几何没变：不测；手画的裁剪框、只有手画的擦除框：不测。
	f = &fakeDetector{}
	if Resettle(auto, auto.Clone(), f); len(f.calls) != 0 {
		t.Fatalf("几何没变不该重测框：%v", f.calls)
	}
	manual := auto.Clone()
	manual.Crop.Auto, manual.Erase = false, manual.Erase[1:]
	f = &fakeDetector{grid: fresh, box: &Crop{X: 3, Y: 4, W: 200, H: 300}}
	if got = Resettle(manual, tilted(manual, -2.4), f); strings.Join(f.calls, ",") != "dewarp" || *got.Crop != *manual.Crop {
		t.Fatalf("手画的框不该重测：%+v，调用 %v", got, f.calls)
	}
}

// 再转：框跟着转（同 web 的 rotateCrop），转四次回到原样、不改原来的；比较时不看 auto、0° 和不纠斜一样。
func TestRotateSettingsAndSame(t *testing.T) {
	// 原图 1000×600（转正后）。原来转了 90°（1000 宽变 600 宽）：W×H = 600×1000，框 (10, 20, 100, 200)。
	cur := Settings{Rotate: 90, Deskew: &Deskew{Angle: 2}, Crop: &Crop{X: 10, Y: 20, W: 100, H: 200, Mode: CropFill}}
	for _, tc := range []struct {
		delta int
		want  Crop
		rot   int
	}{
		{90, Crop{X: 1000 - 220, Y: 10, W: 200, H: 100, Mode: CropFill}, 180},
		{180, Crop{X: 600 - 110, Y: 1000 - 220, W: 100, H: 200, Mode: CropFill}, 270},
		{270, Crop{X: 20, Y: 600 - 110, W: 200, H: 100, Mode: CropFill}, 0},
	} {
		got := RotateSettings(cur, tc.delta, 1000, 600)
		if got.Rotate != tc.rot || *got.Crop != tc.want || got.Deskew.Angle != 2 {
			t.Errorf("再转 %d°：%+v %+v", tc.delta, got, *got.Crop)
		}
		if err := got.Check(1000, 600); err != nil {
			t.Errorf("再转 %d° 后框出界：%v", tc.delta, err)
		}
	}
	back := cur
	for i := 0; i < 4; i++ {
		back = RotateSettings(back, 90, 1000, 600)
	}
	if !Same(back, cur) || cur.Crop.X != 10 {
		t.Fatalf("转四次 90° 应回到原样（且不改原来的）：%+v", back)
	}

	// 比较不看 auto；0° 和不纠斜一样。
	a := Settings{Deskew: &Deskew{Angle: 0}, Crop: &Crop{X: 1, Y: 2, W: 3, H: 4, Mode: CropCut, Auto: true}}
	b := Settings{Crop: &Crop{X: 1, Y: 2, W: 3, H: 4, Mode: CropCut}}
	if !Same(a, b) || Same(a, Settings{}) || Same(b, Settings{Rotate: 90, Crop: b.Crop}) {
		t.Fatal("Same 不对")
	}
}
