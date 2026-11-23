package shell

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/sealdetect"
	"doclite/client/internal/upload"
	"doclite/imaging/membudget"
)

// 找印章（M19-6）：壳装了印章检测器时，imageops_seals 现问服务端（这里没配置服务器：不能、写原因）；本机图片的印章增强不问
// 检测器，预览结果是 unavailable、带"本机图片不连服务器找印章"，不写进参数；文字增强照常（这里没有模型，照旧 model_unavailable）。
func TestImageOpsSeals(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	sess := proxy.New("0.3.0", proxy.OpenJar(filepath.Join(t.TempDir(), "cookies.json"), ""), log)
	s := &Shell{cfg: Config{DataDir: t.TempDir()}, log: log, proxy: sess, commands: map[string]command{}}
	s.memory = membudget.New(editenv.MemoryLimit)
	s.seals = sealdetect.New(sess, log)
	s.engine = editenv.NewEnvWithSeals(s.memory, nil, log, s.seals)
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
	if m, _ := res.(map[string]any); err != nil || m["available"] != false || m["reason"] != sealdetect.ReasonNoServer {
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
	if r := pv.Results[0]; r.Status != "unavailable" || r.Reason != sealdetect.ReasonLocal || pv.SettingsAfter.Seal != nil ||
		pv.SettingsAfter.Seals != nil || !pv.SettingsAfter.Grayscale {
		t.Fatalf("本机图片的印章增强：%+v %+v", pv.Results, pv.SettingsAfter)
	}
}
