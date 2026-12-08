package editsvc

import (
	"context"
	"path/filepath"
	"testing"

	"doclite/client/internal/layoutdetect"
)

// 找印章：装了版面检测器时，imageops_seals 现问服务端（这里没配置服务器：不能、写原因）；本机图片的印章增强不问检测器，预览结果
// 是 unavailable、带"本机图片不连服务器找印章"，不写进参数。背景白化不找照片、照常做；书脊阴影找不到记 nothing。
func TestLocalImageSeals(t *testing.T) {
	s := newTestService(t, testOptions{layout: true})
	ctx := context.Background()
	if res := s.Seals(ctx); res.Available || res.Reason == nil || *res.Reason != layoutdetect.ReasonNoServer {
		t.Fatalf("imageops_seals：%+v", res)
	}
	rgb, err := filepath.Abs("../../testdata/samples/jpeg-rgb.jpg")
	if err != nil {
		t.Fatal(err)
	}
	pick, err := s.PickLocal([]string{rgb}, false)
	if err != nil || len(pick.Items) != 1 {
		t.Fatalf("选本机图片：%+v %v", pick, err)
	}
	local := Source{LocalID: pick.Items[0].LocalID}
	pv, err := s.OpsPreview(ctx, OpsPreviewRequest{Source: local, Ops: opsJSON(`[{"type":"seal","level":"medium"},{"type":"grayscale"}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if r := pv.Results[0]; r.Status != "unavailable" || r.Reason != layoutdetect.ReasonLocal || pv.SettingsAfter.Seal != nil ||
		pv.SettingsAfter.Seals != nil || !pv.SettingsAfter.Grayscale {
		t.Fatalf("本机图片的印章增强：%+v %+v", pv.Results, pv.SettingsAfter)
	}
	// 本机图片的背景白化：不找照片（测不了），照常 applied、不带原因、不写 photos；这一页没有书脊阴影：nothing、不写。
	pv, err = s.OpsPreview(ctx, OpsPreviewRequest{Source: local, Ops: opsJSON(`[{"type":"whiten","level":"medium"},{"type":"spine"}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if r := pv.Results; r[0].Status != "applied" || r[0].Reason != "" || r[1].Status != "nothing" || pv.SettingsAfter.Whiten == nil ||
		pv.SettingsAfter.Photos != nil || pv.SettingsAfter.Spine {
		t.Fatalf("本机图片的背景白化、书脊阴影：%+v %+v", pv.Results, pv.SettingsAfter)
	}
}
