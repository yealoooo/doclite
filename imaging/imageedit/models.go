package imageedit

import "doclite/imaging/raster"

// 模型辅助的检测（requirements 5.14）：调用方建 [Env] 时给（imaging/docmodel，跑 ONNX 模型）；imageedit 自己不依赖
// 推理库，测试里给假的。没给、模型不可用、把握不够时用原来的规则法，规则法也测不出就是测不出。

// Models 是模型辅助的检测。实现可以并发调用。
type Models interface {
	// Orient 测 img（只按文件里的方向转正的缩小图）应该顺时针转多少度才正（0、90、180、270）；conf 是模型对这个方向的
	// 把握（0～1；docmodel 的是四个方向一起看的）。模型不可用、出错时 ok 为 false。
	Orient(img *raster.Raster) (rotate int, conf float64, ok bool)
	// TextBoxes 找 img 上的字（文字检测模型，不认字）：每块字（一般是一行）一个旋转矩形，坐标是 img 的像素。模型
	// 不可用、出错时 ok 为 false；没有字时 ok 为 true、没有框。
	TextBoxes(img *raster.Raster) (boxes []raster.TextBox, ok bool)
	// Available 等模型加载完（第一次可能要一两秒），返回能不能用；不能用时 reason 是给人看的原因（中文、不带路径）。文字增强
	// 要模型，用不了时报 model_unavailable。
	Available() (ok bool, reason string)
}

// orientModelMin：方向模型的把握（四个方向一起看的，见 docmodel 的 Orient）至少这么多才用它的结果。原来只看一个方向、
// 门槛 0.8；真实扫描件（205 页各按四个方向转）上只看一个方向有把握 0.85 的错，四个方向一起看错的最高 0.63（一张图纸多的
// 蓝图）、对的除了几张图纸都 ≥ 0.74，合成的竖排页约 0.73（测对）。门槛 0.7：820 次里转对 717 → 736 次，转错 2 → 0 次。
// M26-3 起 docmodel 在中间一块的把握不到 0.7（同这个门槛）时多看几块，几块一致时给的把握 ≥ 0.8：转对 → 804 次（A3 图纸都测对），
// 转错仍是 0。
const orientModelMin = 0.7

// detectOrientAuto 是自动摆正：方向模型可用、把握够（≥ orientModelMin）→ 用模型的结果；否则 → 规则法（[detectOrient]）；
// 规则法也测不出 → 测不出。规则法照样跑一遍：两边都有结果但不一样时记一行日志（调门槛用），用模型的。
func (e *Env) detectOrientAuto(r *raster.Raster) (int, bool) {
	rot, ok := detectOrient(r)
	if e.models == nil {
		return rot, ok
	}
	mrot, conf, mok := e.models.Orient(r)
	if !mok || conf < orientModelMin {
		return rot, ok
	}
	if ok && mrot != rot && e.log != nil {
		e.log.Info("自动摆正：模型和规则法测得不一样，用模型的", "model", mrot, "conf", conf, "rule", rot)
	}
	return mrot, true
}
