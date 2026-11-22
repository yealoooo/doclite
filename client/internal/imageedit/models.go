package imageedit

import (
	"log/slog"
	"sync/atomic"
)

// 模型辅助的检测（requirements 5.14，M18）：壳在启动时用 [SetModels] 装上（internal/docmodel，跑 ONNX 模型）；imageedit 自己
// 不依赖推理库，测试里装假的。没装、模型不可用、把握不够时用原来的规则法，规则法也测不出就是测不出。

// Models 是模型辅助的检测。实现可以并发调用。
type Models interface {
	// Orient 测 img（只按文件里的方向转正的缩小图）应该顺时针转多少度才正（0、90、180、270）；conf 是模型给这个方向的
	// 概率（0～1）。模型不可用、出错时 ok 为 false。
	Orient(img *Raster) (rotate int, conf float64, ok bool)
	// TextBoxes 找 img 上的字（M18-2，文字检测模型，不认字）：每块字（一般是一行）一个旋转矩形，坐标是 img 的像素。模型
	// 不可用、出错时 ok 为 false；没有字时 ok 为 true、没有框。
	TextBoxes(img *Raster) (boxes []TextBox, ok bool)
	// Available 等模型加载完（第一次可能要一两秒），返回能不能用；不能用时 reason 是给人看的原因（中文、不带路径）。文字增强
	// （M18-4b）要模型，用不了时报 model_unavailable。
	Available() (ok bool, reason string)
}

// orientModelMin：方向模型给的概率至少这么多才用它的结果。这个模型训练时做了标签平滑，正常的文字页最高约 0.92～0.93（到不了
// 1）；空白页四个方向都约 0.25；字很少的页约 0.86 以上；以数字为主的表格、竖排约 0.5～0.8（M18-1：合成样本和一张真实扫描件）。
// 拿真实扫描件再调。
const orientModelMin = 0.8

type installedModels struct {
	m   Models
	log *slog.Logger
}

var models atomic.Pointer[installedModels]

// SetModels 装上模型辅助的检测（m 为 nil 时卸下）。log 记模型和规则法测得不一样的页（调门槛用；可为 nil）。
func SetModels(m Models, log *slog.Logger) {
	if m == nil {
		models.Store(nil)
		return
	}
	models.Store(&installedModels{m: m, log: log})
}

// detectOrientAuto 是自动摆正：方向模型可用、把握够（≥ orientModelMin）→ 用模型的结果；否则 → 规则法（[detectOrient]）；
// 规则法也测不出 → 测不出。规则法照样跑一遍：两边都有结果但不一样时记一行日志（调门槛用），用模型的。
func detectOrientAuto(r *Raster) (int, bool) {
	rot, ok := detectOrient(r)
	im := models.Load()
	if im == nil {
		return rot, ok
	}
	mrot, conf, mok := im.m.Orient(r)
	if !mok || conf < orientModelMin {
		return rot, ok
	}
	if ok && mrot != rot && im.log != nil {
		im.log.Info("自动摆正：模型和规则法测得不一样，用模型的", "model", mrot, "conf", conf, "rule", rot)
	}
	return mrot, true
}
