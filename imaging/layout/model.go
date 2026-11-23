package layout

// 用的版面模型（M19-2 在合成的盖章页上和 PP-DocLayout_plus-L 比过之后选的，比较见 docs/design-models-ocr.md 3.3）：
// PP-DocLayoutV3 的官方 ONNX（HuggingFace PaddlePaddle/PP-DocLayoutV3_onnx，revision 46bbdf188bb0a772c08aed74882ce7e51a8f1ea6，
// 文件 inference.onnx，Apache 2.0）。文件约 130 MB，超过 GitHub 单个文件的上限，不放进仓库（用户 2026-11-23），由调用方给路径；
// 怎么取、放哪见 server/models/README.md。
//
// 输入输出（M19-2 用推理库实际查到的，[checkIO] 加载时核对）：
//   - 输入都是 float32：image [N, 3, 800, 800]、im_shape [N, 2]（缩放后的高、宽，800、800）、scale_factor [N, 2]
//     （800 ÷ 原图的高、800 ÷ 原图的宽）；
//   - 输出 fetch_name_0 [300·N, 7] float32：每个候选框一行：类别、分数、x0、y0、x1、y1（已按 scale_factor 换回原图的像素）、
//     阅读顺序；fetch_name_1 [N] int32 是每张图的框数（总是 300）；fetch_name_2 [300·N, 200, 200] int32 是每个框的掩码（不用）。
//   - 预处理见 resize.go；类别照 inference.yml 的 label_list。

const (
	// ModelName 是模型的名字（能力查询、日志里用）。
	ModelName = "PP-DocLayoutV3"
	// ModelSize、ModelSHA256 是模型文件的大小（字节）和 SHA-256，[Open] 按它们核对。
	ModelSize   = 130502049
	ModelSHA256 = "45bf71750b00739a41fc209f132eb104a4d6b5bb29483c9078164d8b87cf28ba"
)

// labels 是类别（inference.yml 的 label_list，下标就是输出里的类别号）。
var labels = []string{"abstract", "algorithm", "aside_text", "chart", "content", "display_formula", "doc_title", "figure_title",
	"footer", "footer_image", "footnote", "formula_number", "header", "header_image", "image", "inline_formula", "number",
	"paragraph_title", "reference", "reference_content", "seal", "table", "text", "vertical_text", "vision_footnote"}

// 输入、输出的名字，输入图的边长，输出每行至少几列（类别、分数、x0、y0、x1、y1）。
const (
	inImage   = "image"
	inImShape = "im_shape"
	inScale   = "scale_factor"
	outBoxes  = "fetch_name_0"
	inputSize = 800
	boxCols   = 6
)
