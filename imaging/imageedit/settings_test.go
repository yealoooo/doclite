package imageedit

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"doclite/imaging/internal/testkit"
)

// 参数（requirements 5.12）的表：合法的解析出来、规整后写成 edit_ops 的 settings（空的 erase、areas，0 的 adjust、位移全是 0 的
// dewarp、false 的 grayscale、spine 和 null 不写；seals、photos 的 [] 留着：测过、没有）；不认识的键、超出范围的值、个数超了是
// invalid_settings；不认识的键列得出来（UnknownSettingsKeys）。
func TestParseSettings(t *testing.T) {
	const engine = `{"engine":"doclite-client/3","settings":`
	for _, tc := range []struct{ raw, settings string }{
		{`{"rotate":90,"deskew":{"angle":-3.2,"auto":true},"crop":{"x":120,"y":80,"w":4700,"h":6850,"mode":"cut","auto":true},` +
			`"despeckle":null,"whiten":null,"binarize":null}`,
			`{"rotate":90,"deskew":{"angle":-3.2,"auto":true},"crop":{"x":120,"y":80,"w":4700,"h":6850,"mode":"cut","auto":true}}`},
		{`{"despeckle":"small","whiten":"large","seal":"medium","text_enhance":"small","binarize":{"threshold":0}}`,
			`{"rotate":0,"despeckle":"small","whiten":"large","seal":"medium","text_enhance":"small","binarize":{"threshold":0}}`},
		{`{"rotate":0,"sharpen":"medium"}`, `{"rotate":0,"sharpen":"medium"}`},
		{`{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},{"x":3100,"y":5200,"w":400,"h":120}],` +
			`"adjust":{"brightness":10,"contrast":20},"grayscale":true}`,
			`{"rotate":90,"erase":[{"x":150,"y":900,"w":260,"h":260,"auto":true},{"x":3100,"y":5200,"w":400,"h":120}],` +
				`"adjust":{"brightness":10,"contrast":20},"grayscale":true}`},
		{`{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,"dy":[40,0,-12,25,0,-30]},` +
			`"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}`,
			`{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,"dy":[40,0,-12,25,0,-30]},` +
				`"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}`},
		{`{"erase":[],"adjust":{"brightness":0,"contrast":0},"grayscale":false}`, `{"rotate":0}`},
		{`{"dewarp":{"cols":2,"rows":2,"dy":[0,0,0,0]},"spine":false}`, `{"rotate":0}`},
		{`{"dewarp":null,"spine":null}`, `{"rotate":0}`},
		// 章框、照片框：null 不写，[] 留着；框原样。
		{`{"seal":"medium","seals":null}`, `{"rotate":0,"seal":"medium"}`},
		{`{"text_enhance":"small","seals":[]}`, `{"rotate":0,"text_enhance":"small","seals":[]}`},
		{`{"seal":"large","seals":[{"x":348,"y":528,"w":144,"h":144},{"x":0,"y":0,"w":5,"h":9000}]}`,
			`{"rotate":0,"seal":"large","seals":[{"x":348,"y":528,"w":144,"h":144},{"x":0,"y":0,"w":5,"h":9000}]}`},
		{`{"whiten":"medium","photos":null}`, `{"rotate":0,"whiten":"medium"}`},
		{`{"whiten":"small","photos":[]}`, `{"rotate":0,"whiten":"small","photos":[]}`},
		{`{"whiten":"large","seals":[],"photos":[{"x":10,"y":20,"w":300,"h":400}]}`,
			`{"rotate":0,"whiten":"large","seals":[],"photos":[{"x":10,"y":20,"w":300,"h":400}]}`},
		// 局部处理的框：空的组不写，全空的 areas 不写。
		{`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}],"text_enhance":[],` +
			`"adjust":[{"x":0,"y":0,"w":9,"h":9,"brightness":-100,"contrast":0}]}}`,
			`{"rotate":0,"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}],` +
				`"adjust":[{"x":0,"y":0,"w":9,"h":9,"brightness":-100,"contrast":0}]}}`},
		{`{"areas":{}}`, `{"rotate":0}`},
		{`{"areas":null}`, `{"rotate":0}`},
		{`{"areas":{"despeckle":[],"adjust":[]}}`, `{"rotate":0}`},
		{`{"seals":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, MaxSeals-1) + `{"x":1,"y":1,"w":1,"h":1}]}`,
			`{"rotate":0,"seals":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, MaxSeals-1) + `{"x":1,"y":1,"w":1,"h":1}]}`},
	} {
		st, err := ParseSettings(json.RawMessage(tc.raw))
		if err != nil {
			t.Errorf("%.60s：%v", tc.raw, err)
			continue
		}
		if ops, _ := EditOps(st, nil, ""); string(ops) != engine+tc.settings+"}" {
			t.Errorf("%.60s：edit_ops = %s", tc.raw, ops)
		}
		// 写出去再读回来一样（复制也一样）。
		again, err := ParseSettings(json.RawMessage(tc.settings))
		if err != nil || !Same(st, again) || !Same(st, st.Clone()) {
			t.Errorf("%.60s：读回来不一样（%v）", tc.raw, err)
		}
	}
	if ops, _ := EditOps(Settings{}, nil, "0199c3aa-0000-7000-8000-000000000001"); string(ops) !=
		engine+`{"rotate":0},"batch_id":"0199c3aa-0000-7000-8000-000000000001"}` {
		t.Errorf("带 batch_id 的 edit_ops = %s", ops)
	}

	grid := func(cols, rows, n int, v string) string {
		return `{"dewarp":{"cols":` + strconv.Itoa(cols) + `,"rows":` + strconv.Itoa(rows) + `,"dy":[` +
			strings.TrimSuffix(strings.Repeat(v+",", n), ",") + `]}}`
	}
	boxes := func(key string, n int) string {
		return `{"` + key + `":[` + strings.TrimSuffix(strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, n), ",") + `]}`
	}
	for _, raw := range []string{
		`null`, `{"rotate":45}`, `{"deskew":{"angle":15.5}}`,
		`{"crop":{"x":0,"y":0,"w":0,"h":10,"mode":"cut"}}`, `{"crop":{"x":0,"y":0,"w":5,"h":10,"mode":"trim"}}`,
		`{"rotate":0,"sharpen":true}`, `{"sharpen":"huge"}`, `{"despeckle":"huge"}`, `{"whiten":"Medium"}`, `{"seal":"max"}`,
		`{"text_enhance":"max"}`, `{"binarize":{"threshold":256}}`, `{"binarize":{"t":0}}`,
		boxes("erase", MaxErase+1), `{"erase":[{"x":0,"y":0,"w":0,"h":1}]}`, `{"erase":[{"x":-1,"y":0,"w":5,"h":1}]}`, `{"erase":{"x":0}}`,
		`{"adjust":{"brightness":101,"contrast":0}}`, `{"adjust":{"brightness":0,"contrast":-101}}`,
		`{"adjust":{"brightness":1.5,"contrast":0}}`, `{"adjust":{"gamma":1}}`, `{"grayscale":1}`,
		grid(1, 2, 2, "0"), grid(26, 2, 52, "1"), grid(2, 26, 52, "1"), grid(15, 14, 210, "1"), grid(3, 2, 5, "1"),
		grid(2, 2, 4, "1001"), grid(2, 2, 4, "-1001"), grid(2, 2, 4, "1.5"), `{"dewarp":{"cols":2,"rows":2}}`,
		`{"dewarp":{"cols":2,"rows":2,"dy":[1,2,3,4],"auto":true}}`, `{"spine":1}`, `{"spine":"true"}`,
		boxes("seals", MaxSeals+1), `{"seals":[{"x":-1,"y":0,"w":5,"h":5}]}`, `{"seals":[{"x":0,"y":0,"w":0,"h":5}]}`,
		`{"seals":[{"x":0,"y":0,"w":5,"h":-2}]}`, `{"seals":[{"x":0,"y":0,"w":5,"h":5,"score":0.9}]}`, `{"seals":{"x":0}}`,
		boxes("photos", MaxPhotos+1), `{"photos":[{"x":-1,"y":0,"w":5,"h":5}]}`, `{"photos":[{"x":0,"y":0,"w":0,"h":5}]}`,
		`{"photos":[{"x":0,"y":0,"w":5,"h":5,"score":0.9}]}`,
		`{"areas":{"despeckle":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1,"level":"large"},`, 15) +
			`{"x":1,"y":1,"w":1,"h":1,"level":"large"}],"adjust":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1,"brightness":1,"contrast":0},`, 14) +
			`{"x":1,"y":1,"w":1,"h":1,"brightness":1,"contrast":0}]}}`, // 16 + 15 = 31 个框
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":0,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":-1,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":1.5,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"huge"}]}}`,
		`{"areas":{"sharpen":[{"x":1,"y":2,"w":3,"h":4,"level":"small","z":1}]}}`,
		`{"areas":{"whiten":[{"x":1,"y":2,"w":3,"h":4,"level":"small"}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":0,"contrast":0}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":101,"contrast":0}]}}`,
		`{"areas":{"adjust":[{"x":1,"y":2,"w":3,"h":4,"brightness":1,"contrast":0,"level":"small"}]}}`,
	} {
		_, err := ParseSettings(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidSettings {
			t.Errorf("%.70s：%v，应为 invalid_settings", raw, err)
		}
	}

	// UnknownSettingsKeys：列出 ParseSettings 不认识的键（顶层的、里面的带路径），排序、去重；大小写同 encoding/json；
	// 认识的、不是合法 JSON 的是 nil。
	for raw, want := range map[string]string{
		`{"rotate":90,"Deskew":{"angle":1},"crop":{"x":1,"y":1,"w":2,"h":2,"mode":"cut"},"seals":[]}`:         "",
		`{"rotate":90,"zoom":2,"blur":"x","crop":{"x":1,"y":1,"w":2,"h":2,"mode":"cut","rotation":3}}`:        "blur crop.rotation zoom",
		`{"erase":[{"x":1,"y":1,"w":2,"h":2,"z":1},{"x":1,"y":1,"w":2,"h":2,"z":2}],"seals":[{"x":1,"r":2}]}`: "erase[].z seals[].r",
		`{"binarize":{"t":0},"dewarp":{"cols":2,"rows":2,"dy":[0,0,0,0],"k":1},"adjust":5}`:                   "binarize.t dewarp.k",
		`{"photos":[{"x":1,"y":1,"w":1,"h":1,"score":1}]}`:                                                    "photos[].score",
		`{"areas":{"sharpen":[{"x":1,"z":2}],"whiten":[]}}`:                                                   "areas.sharpen[].z areas.whiten",
		`{"rotate":`: "",
		`[1,2]`:      "",
	} {
		if got := strings.Join(UnknownSettingsKeys(json.RawMessage(raw)), " "); got != want {
			t.Errorf("%s：不认识的键 %q，应为 %q", raw, got, want)
		}
		if _, err := ParseSettings(json.RawMessage(raw)); want != "" && err == nil {
			t.Errorf("%s：ParseSettings 应当拒绝", raw)
		}
	}
}

// Same：生成结果一样的参数相同。框不看先后（擦除框、章框、照片框），擦除框不看 auto；亮度对比度的框按先后（后面的盖住前面的）；
// 只在开了用它的那一步时算：章框（印章增强、文字增强）、照片框（背景白化、去噪点、二值化）；nil 和 [] 在用它时不一样。
func TestSame(t *testing.T) {
	seal, whiten := Settings{Seal: testkit.Ptr("medium")}, Settings{Whiten: testkit.Ptr("medium")}
	withSeals := func(st Settings, s ...SealBox) Settings { st.Seals = append([]SealBox{}, s...); return st }
	withPhotos := func(st Settings, p ...PhotoBox) Settings { st.Photos = append([]PhotoBox{}, p...); return st }
	a, b := SealBox{X: 348, Y: 528, W: 144, H: 144}, SealBox{X: 0, Y: 0, W: 5, H: 9000}
	adjust := func(boxes ...AreaAdjust) Settings { return Settings{Areas: &Areas{Adjust: boxes}} }
	b1, b2 := AreaAdjust{X: 1, Y: 1, W: 5, H: 5, Brightness: 10}, AreaAdjust{X: 2, Y: 2, W: 5, H: 5, Contrast: 10}
	for _, tc := range []struct {
		name string
		x, y Settings
		same bool
	}{
		{"擦除框不看先后、auto；全 0 的亮度对比度当没有",
			Settings{Erase: []EraseBox{{X: 1, Y: 1, W: 2, H: 2, Auto: true}, {X: 5, Y: 5, W: 1, H: 1}}, Adjust: &Adjust{}},
			Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 1, H: 1}, {X: 1, Y: 1, W: 2, H: 2}}}, true},
		{"少一个擦除框", Settings{Erase: []EraseBox{{X: 1, Y: 1, W: 2, H: 2}, {X: 5, Y: 5, W: 1, H: 1}}},
			Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 1, H: 1}}}, false},
		{"多开了灰度", Settings{}, Settings{Grayscale: true}, false},
		{"印章增强：没有章框和 [] 不一样", seal, withSeals(seal), false},
		{"印章增强：[] 和有框不一样", withSeals(seal), withSeals(seal, a, b), false},
		{"章框不看先后", withSeals(seal, a, b), withSeals(seal, b, a), true},
		{"没开印章增强、文字增强：章框不影响", whiten, withSeals(whiten, a), true},
		{"文字增强：没有章框和 [] 不一样", Settings{TextEnhance: testkit.Ptr("small")}, withSeals(Settings{TextEnhance: testkit.Ptr("small")}), false},
		{"背景白化：没有照片框和 [] 一样", whiten, withPhotos(whiten), true},
		{"背景白化：有照片框不一样", whiten, withPhotos(whiten, PhotoBox{X: 10, Y: 20, W: 30, H: 40}), false},
		{"去噪点：有照片框不一样", Settings{Despeckle: testkit.Ptr("small")}, withPhotos(Settings{Despeckle: testkit.Ptr("small")}, PhotoBox{X: 1, Y: 1, W: 1, H: 1}), false},
		{"二值化：有照片框不一样", Settings{Binarize: &Binarize{}}, withPhotos(Settings{Binarize: &Binarize{}}, PhotoBox{X: 1, Y: 1, W: 1, H: 1}), false},
		{"灰度：照片框不影响", Settings{Grayscale: true}, withPhotos(Settings{Grayscale: true}, PhotoBox{X: 1, Y: 1, W: 1, H: 1}), true},
		{"没有 areas 和全空的一样", Settings{}, Settings{Areas: &Areas{}}, true},
		{"亮度对比度的框一样", adjust(b1, b2), adjust(b1, b2), true},
		{"亮度对比度的框换了先后", adjust(b1, b2), adjust(b2, b1), false},
		{"有框和没有", adjust(b1, b2), Settings{}, false},
	} {
		if got := Same(tc.x, tc.y); got != tc.same {
			t.Errorf("%s：Same = %v", tc.name, got)
		}
	}
	// Clone 复制 areas、章框、照片框（改副本不影响原来的；[] 复制出来还是 []）。
	x := withPhotos(withSeals(adjust(b1, b2), a))
	c := x.Clone()
	c.Areas.Adjust[0].Brightness, c.Seals[0].X = 99, 99
	if x.Areas.Adjust[0].Brightness != 10 || x.Seals[0].X != 348 || c.Photos == nil {
		t.Error("Clone 要复制 areas、seals、photos")
	}
}

// edit_ops ≤ 32 KiB（server 的上限；原来 4 KiB）：每项都开到最多（30 个擦除框、200 个点的网格、20 个章框、4 个照片框，
// 坐标 4 位数、带 batch_id），再带最长的处理记录（50 项）也远放得下；不带处理记录时仍在原来的 4 KiB 以内（定照片框 4 个时的
// 算法）。照片框 10 个、再加 30 个局部处理的框（最长的写法：亮度对比度 −100、−100）都写满，带不带处理记录各是多少
// （BRIDGE.md 的"写满约 … KB"按这里的数写）。
func TestEditOpsSize(t *testing.T) {
	st := Settings{Rotate: 270, Deskew: &Deskew{Angle: -14.9, Auto: true}, Spine: true, Grayscale: true,
		Crop:      &Crop{X: 1234, Y: 1234, W: 6789, H: 9876, Mode: CropFill, Auto: true},
		Despeckle: testkit.Ptr("medium"), Whiten: testkit.Ptr("medium"), Seal: testkit.Ptr("medium"), TextEnhance: testkit.Ptr("medium"),
		Sharpen: testkit.Ptr("medium"), Adjust: &Adjust{Brightness: -100, Contrast: -100}, Binarize: &Binarize{Threshold: 255}}
	st.Dewarp = &Dewarp{Cols: 25, Rows: 8, DY: make([]int, 200)}
	for i := range st.Dewarp.DY {
		st.Dewarp.DY[i] = -1000
	}
	for range MaxErase {
		st.Erase = append(st.Erase, EraseBox{X: 9999, Y: 9999, W: 9999, H: 9999, Auto: true})
	}
	for range MaxSeals {
		st.Seals = append(st.Seals, SealBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	for range 4 {
		st.Photos = append(st.Photos, PhotoBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	const batch = "0199c3e0-0000-7000-8000-000000000000"
	steps := make([]Step, 50) // imageops.MaxOps 项，最长的种类和结果
	for i := range steps {
		steps[i] = Step{Type: "text_enhance", Status: "not_applicable"}
	}
	sizes := func(st Settings) (int, int) {
		b, err := EditOps(st, nil, batch)
		if err != nil {
			t.Fatal(err)
		}
		full, err := EditOps(st, steps, batch)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseSettings(mustSettingsJSON(t, b)); err != nil {
			t.Fatalf("写满的参数读不回来：%v", err)
		}
		return len(b), len(full)
	}
	b, full := sizes(st)
	if b > 4<<10 || full > 8<<10 {
		t.Fatalf("edit_ops %d 字节、带处理记录 %d 字节", b, full)
	}
	t.Logf("照片框 4 个：edit_ops 最大约 %d 字节，带处理记录 %d 字节", b, full)

	for len(st.Photos) < MaxPhotos {
		st.Photos = append(st.Photos, PhotoBox{X: 9999, Y: 9999, W: 9999, H: 9999})
	}
	st.Areas = &Areas{}
	for range MaxAreas {
		st.Areas.Adjust = append(st.Areas.Adjust, AreaAdjust{X: 9999, Y: 9999, W: 9999, H: 9999, Brightness: -100, Contrast: -100})
	}
	b, full = sizes(st)
	if full > 32<<10 {
		t.Fatalf("edit_ops %d 字节、带处理记录 %d 字节，超过 32 KiB", b, full)
	}
	t.Logf("照片框 10 个、局部处理的框 30 个：edit_ops 最大约 %d 字节，带处理记录 %d 字节（上限 32 KiB）", b, full)
}
