package imageops

import (
	"strings"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
)

// 一键处理：合成时一次做完摆正、纠斜、去装订孔、去书脊阴影、去黑边和纸边；结果是一条，有一步做了就是 applied；记录里是一步。
func TestComposeDoc(t *testing.T) {
	d := &fakeDetector{orient: 90, orientOK: true, skew: 1.5, skewOK: true,
		holes: []imageedit.EraseBox{{X: 10, Y: 10, W: 20, H: 20, Auto: true}},
		crop: func(int, float64) *imageedit.Crop {
			return &imageedit.Crop{X: 5, Y: 5, W: 1300, H: 900, Mode: imageedit.CropCut, Auto: true}
		}}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"doc"},{"type":"despeckle","level":"small"}]`, true, imagehdr.ColorColor, d)
	if st.Rotate != 90 || st.Deskew.Degrees() != 1.5 || len(st.Erase) != 1 || st.Crop == nil || !st.Spine || !st.Edge || st.Despeckle == nil {
		t.Fatalf("参数：%+v", st)
	}
	if len(res) != 2 || res[0].Status != StatusApplied || res[1].Status != StatusApplied {
		t.Fatalf("结果：%+v", res)
	}
	if steps := Steps(parse(t, `[{"type":"doc"},{"type":"despeckle","level":"small"}]`), res); len(steps) != 2 || steps[0].Type != TypeDoc {
		t.Fatalf("记录：%+v", steps)
	}
	if p := Prelim(imageedit.Settings{}, parse(t, `[{"type":"doc"}]`)); !p.Spine || !p.Edge {
		t.Fatalf("Prelim 要按展开后的估：%+v", p)
	}
	// 纸边总是做（没有要测的），所以照样是 applied；书脊阴影找不到时不写。
	st, res = compose(t, imageedit.Settings{}, `[{"type":"doc"}]`, true, imagehdr.ColorColor, &fakeDetector{noSpine: true})
	if res[0].Status != StatusApplied || st.Spine || !st.Edge {
		t.Fatalf("什么都测不出：%+v %+v", st, res)
	}
	if _, err := Parse([]byte(`[{"type":"edge"}]`)); err == nil {
		t.Fatal("纸边不能直接给")
	}
}

// 调整裁边：whole 的框是裁之前的整页上的，替换原来的裁剪框（可以比原来的大）；超出整页是错。
func TestComposeWholeCrop(t *testing.T) {
	d := &fakeDetector{crop: func(int, float64) *imageedit.Crop {
		return &imageedit.Crop{X: 100, Y: 100, W: 500, H: 500, Mode: imageedit.CropCut, Auto: true}
	}}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"doc"},{"type":"crop","whole":true,"x":10,"y":20,"w":900,"h":1200,"mode":"cut"}]`, true, imagehdr.ColorColor, d)
	if c := st.Crop; c == nil || *c != (imageedit.Crop{X: 10, Y: 20, W: 900, H: 1200, Mode: imageedit.CropCut}) || res[1].Status != StatusApplied {
		t.Fatalf("裁剪框：%+v %+v", st.Crop, res)
	}
	if _, _, err := Compose(imageedit.Settings{}, parse(t, `[{"type":"crop","whole":true,"x":0,"y":0,"w":1001,"h":10,"mode":"cut"}]`), true, w, h, imagehdr.ColorColor, d); err == nil {
		t.Fatal("超出整页要报错")
	}
	if _, err := Parse([]byte(`[{"type":"crop","whole":null,"x":0,"y":0,"w":1,"h":1,"mode":"cut"}]`)); err == nil {
		t.Fatal("whole 不能是 null")
	}
}

// 一键处理的背景平滑：不写是 DocFlatten，0 不平滑，写了按写的；超出 0～100 是错；1 位黑白的原图不写。
func TestComposeDocFlatten(t *testing.T) {
	st, _ := compose(t, imageedit.Settings{}, `[{"type":"doc"}]`, true, imagehdr.ColorColor, &fakeDetector{})
	if st.Flatten == nil || *st.Flatten != DocFlatten {
		t.Fatalf("不写：%v", st.Flatten)
	}
	if st, _ = compose(t, imageedit.Settings{}, `[{"type":"doc","flatten":0}]`, true, imagehdr.ColorColor, &fakeDetector{}); st.Flatten != nil {
		t.Fatalf("0：%v", *st.Flatten)
	}
	if st, _ = compose(t, imageedit.Settings{}, `[{"type":"doc","flatten":80}]`, true, imagehdr.ColorColor, &fakeDetector{}); *st.Flatten != 80 {
		t.Fatalf("80：%v", *st.Flatten)
	}
	if st, _ = compose(t, imageedit.Settings{}, `[{"type":"doc","flatten":80}]`, true, imagehdr.ColorBW, &fakeDetector{}); st.Flatten != nil {
		t.Fatal("1 位黑白的原图不写")
	}
	if _, err := Parse([]byte(`[{"type":"doc","flatten":101}]`)); err == nil {
		t.Fatal("超出 100 要报错")
	}
}

// 一键处理能单独关掉几步（skip），结果里带每一步做了什么（parts，按先后，关掉的不在里面）；skip 里只能是认识的名字、不重复。
func TestComposeDocSkipAndParts(t *testing.T) {
	d := &fakeDetector{orient: 90, orientOK: true, skew: 1.5, skewOK: true}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"doc","skip":["deskew","crop"],"flatten":0}]`, true, imagehdr.ColorColor, d)
	if st.Rotate != 90 || st.Deskew != nil || st.Crop != nil || !st.Edge || st.Flatten != nil {
		t.Fatalf("参数：%+v", st)
	}
	var names []string
	for _, p := range res[0].Parts {
		names = append(names, p.Name+":"+p.Status)
	}
	if got := strings.Join(names, ","); got != "orient:applied,holes:nothing,spine:applied,edge:applied" {
		t.Fatalf("parts：%s", got)
	}
	if v := res[0].Parts[0].Value; v == nil || *v != 90 {
		t.Fatal("摆正要带转的角度")
	}
	_, res = compose(t, imageedit.Settings{}, `[{"type":"doc"}]`, true, imagehdr.ColorColor, &fakeDetector{skew: 2, skewOK: true})
	if n := len(res[0].Parts); n != 7 || res[0].Parts[1].Name != "deskew" || *res[0].Parts[1].Value != 2 {
		t.Fatalf("不关的话七步都在：%+v", res[0].Parts)
	}
	for _, bad := range []string{`["nope"]`, `["crop","crop"]`, `["flatten"]`} { // 背景平滑用 flatten 关，不在 skip 里
		if _, err := Parse([]byte(`[{"type":"doc","skip":` + bad + `}]`)); err == nil {
			t.Fatalf("skip %s 应当报错", bad)
		}
	}
}

// 一键处理只剩一步（别的都关掉、不平滑）时，结果照样合成一条（nothing / applied）、带 parts。
func TestComposeDocOnePart(t *testing.T) {
	_, res := compose(t, imageedit.Settings{}, `[{"type":"doc","skip":["orient","deskew","holes","spine","edge"],"flatten":0}]`,
		true, imagehdr.ColorColor, &fakeDetector{})
	if len(res) != 1 || res[0].Status != StatusNothing || len(res[0].Parts) != 1 || res[0].Parts[0] != (Part{Name: "crop", Status: StatusNothing}) {
		t.Fatalf("只剩裁边：%+v", res)
	}
	_, res = compose(t, imageedit.Settings{}, `[{"type":"doc","skip":["orient","deskew","holes","spine","crop"],"flatten":0}]`,
		true, imagehdr.ColorColor, &fakeDetector{})
	if len(res) != 1 || res[0].Status != StatusApplied || len(res[0].Parts) != 1 || res[0].Parts[0].Name != "edge" {
		t.Fatalf("只剩纸边：%+v", res)
	}
}
