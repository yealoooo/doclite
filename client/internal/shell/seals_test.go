package shell

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/membudget"
)

// 找印章（M19-6）：壳装了版面检测器时，imageops_seals 现问服务端（这里没配置服务器：不能、写原因）；本机图片的印章增强不问
// 检测器，预览结果是 unavailable、带"本机图片不连服务器找印章"，不写进参数；文字增强照常（这里没有模型，照旧 model_unavailable）。
// 背景白化不找照片、照常做；书脊阴影找不到记 nothing（M21-3）。
func TestImageOpsSeals(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), ""), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	s.memory = membudget.New(editenv.MemoryLimit())
	s.layout = layoutdetect.New(sess, log)
	s.engine = editenv.NewEnvWithLayout(s.memory, nil, log, s.layout)
	s.uploads = &uploadState{api: upload.NewClient(sess, s.memory)}
	s.images = imagecache.New(imagecache.Config{Dir: filepath.Join(t.TempDir(), "cache"), Log: log, Server: sess.Server,
		Memory: s.memory})
	defer s.images.Close()
	rgb, err := filepath.Abs("../../testdata/samples/jpeg-rgb.jpg")
	if err != nil {
		t.Fatal(err)
	}
	s.pickLocal = func(string) ([]string, error) { return []string{rgb}, nil }
	s.registerImageEditCommands()
	defer s.stopImageBatch()
	b := &Bridge{s: s}
	invoke := func(cmd, args string) (any, error) { return b.Invoke(context.Background(), cmd, json.RawMessage(args)) }

	res, err := invoke("imageops_seals", `{}`)
	if m, _ := res.(map[string]any); err != nil || m["available"] != false || m["reason"] != layoutdetect.ReasonNoServer {
		t.Fatalf("imageops_seals：%v %v", res, err)
	}
	res, err = invoke("imageops_pick_local", `{"mode":"files"}`)
	if err != nil || len(res.(LocalPick).Items) != 1 {
		t.Fatalf("选本机图片：%+v %v", res, err)
	}
	id := res.(LocalPick).Items[0].LocalID
	res, err = invoke("imageops_preview", `{"source":{"localId":"`+id+`"},"ops":[{"type":"seal","level":"medium"},{"type":"grayscale"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	pv := res.(*OpsPreview)
	if r := pv.Results[0]; r.Status != "unavailable" || r.Reason != layoutdetect.ReasonLocal || pv.SettingsAfter.Seal != nil ||
		pv.SettingsAfter.Seals != nil || !pv.SettingsAfter.Grayscale {
		t.Fatalf("本机图片的印章增强：%+v %+v", pv.Results, pv.SettingsAfter)
	}
	// 本机图片的背景白化（M21-3）：不找照片（测不了），照常 applied、不带原因、不写 photos；这一页没有书脊阴影：nothing、不写。
	res, err = invoke("imageops_preview", `{"source":{"localId":"`+id+`"},"ops":[{"type":"whiten","level":"medium"},{"type":"spine"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	pv = res.(*OpsPreview)
	if r := pv.Results; r[0].Status != "applied" || r[0].Reason != "" || r[1].Status != "nothing" || pv.SettingsAfter.Whiten == nil ||
		pv.SettingsAfter.Photos != nil || pv.SettingsAfter.Spine {
		t.Fatalf("本机图片的背景白化、书脊阴影：%+v %+v", pv.Results, pv.SettingsAfter)
	}
}
