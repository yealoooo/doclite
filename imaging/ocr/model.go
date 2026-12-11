package ocr

import (
	_ "embed"
	"strings"

	"doclite/imaging/internal/modelfile"
)

// 用的模型（docs/design-models-ocr.md 6.1）：PaddlePaddle 在 HuggingFace 发布的官方 ONNX（PaddlePaddle/<名>_onnx，文件
// inference.onnx，Apache 2.0）。文件几十 MB，不放进仓库（同版面模型），由调用方给路径；怎么取、放哪见 server/models/README.md。
//
//   - 检测 PP-OCRv6_medium_det（revision 61323801669c338b7891481ec7bac61ce31b576a）：输入 x [N, 3, H, W]（H、W 是 32 的倍数），
//     输出 [N, 1, H, W] 的概率图；预处理同 tiny（imaging/internal/textdet）。
//   - 识别 PP-OCRv6_medium_rec（revision 50c7eacafc52fa7bcf4194e8cd08e46f8558504b）或 small_rec（备选，revision
//     b8f84f0b80c529de40b4fbb3544b84fa7233a513，字典、前后处理一样）：输入 x [N, 3, 48, W]，输出 [N, W/8, 字典 + 2] 的概率
//     （模型里带 softmax；第 0 类是 CTC 的空白，1～18708 是字典，最后一类是空格）。
//
// 字典 rec_dict.txt 是识别模型 inference.yml 里 PostProcess.character_dict 的 18,708 条（每行一个字，medium、small 的一样），
// 取自上面 revision 的 PP-OCRv6_medium_rec_onnx/inference.yml（Apache 2.0，版权归 PaddlePaddle Authors），原样一条一行，
// SHA-256 b5f2bfe2bdd9448429e3e82b51c789775d9b42f2403d082b00662eb77e401c5d。

// modelFile 是一个模型文件：名字、大小（字节）、SHA-256，档位（medium、small，版本号里用）。
type modelFile struct {
	modelfile.File
	tier string
}

var (
	detModels = []modelFile{
		{modelfile.File{Name: "PP-OCRv6_medium_det", Size: 62032837, SHA256: "eb13b44b25bb36f89528b68720af8a61d9cf381176107f465db1757b65d086e1"}, "medium"},
	}
	recModels = []modelFile{
		{modelfile.File{Name: "PP-OCRv6_medium_rec", Size: 76554979, SHA256: "9c09abf0957f7968c7586464b7397b84ad2387a0497a351af40e9acc71b673ba"}, "medium"},
		{modelfile.File{Name: "PP-OCRv6_small_rec", Size: 21159378, SHA256: "5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634"}, "small"},
	}
)

// algoVersion 是前后处理的版本：改了算法（结果会变）就加 1，版本号跟着变（[Engine.Version]）。
const algoVersion = 1

//go:embed rec_dict.txt
var dictText string

// dictionary 是识别的类别对应的字：下标 0 是 CTC 的空白（""），1～n 是字典，最后是空格。
func dictionary() []string {
	words := strings.Split(strings.TrimSuffix(dictText, "\n"), "\n")
	out := make([]string, 0, len(words)+2)
	out = append(out, "")
	out = append(out, words...)
	return append(out, " ")
}
