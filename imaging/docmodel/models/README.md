# 模型文件

`imaging/docmodel` 嵌进可执行文件的模型（requirements 5.14，M18；用户 2026-11-22 同意加模型文件，同日决定放进仓库；M19-1 从
`client/internal/docmodel` 挪到共用模块 imaging，客户端引用它）。
只用 PaddleOCR 官方发布的 ONNX 文件，不用来路不明的转换文件。

## 文档方向 `doc_ori.onnx`（M18-1，自动摆正）

- 模型 PP-LCNet_x1_0_doc_ori（PaddlePaddle），四类：0°、90°、180°、270°；官方标的准确率 99.06%。
- 来源：`https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx`，文件 `inference.onnx`（改名 `doc_ori.onnx`）和
  `inference.yml`（改名 `doc_ori.yml`，预处理的参数，只作参考，不嵌入）。
- `doc_ori.onnx`：6,788,069 字节，SHA-256 `af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92`（2026-11-22 下载核对）。
- 授权：Apache License 2.0（模型页上写的），全文见 `LICENSE`。
- 输入 `x`，`[N, 3, 224, 224]`；输出四类的概率（带 softmax）。前后处理和标签的意思见 `../orient.go`。

## 文字检测 `text_det.onnx`（M18-2，自动纠斜、去黑边）

- 模型 PP-OCRv6_tiny_det（PaddlePaddle），约 43 万参数；只找文字行在哪，不认字。
- 来源：`https://huggingface.co/PaddlePaddle/PP-OCRv6_tiny_det_onnx`，revision `2ba1506c0380b8f0b03dd142459aac66d4421f6c`，文件
  `inference.onnx`（改名 `text_det.onnx`）和 `inference.yml`（改名 `text_det.yml`，前后处理的参数，只作参考，不嵌入）。
- `text_det.onnx`：1,780,590 字节，SHA-256 `193bab7a04fca699a6c82e6abb5b81bdb28177f0abd4062552b04908dafb19f8`（2026-11-22 下载核对）。
- 授权：Apache License 2.0（模型页上写的），全文见 `LICENSE`。
- 输入 `x`，`[N, 3, H, W]`（H、W 是 32 的倍数；通道按 BGR，ImageNet 的均值、标准差，×1/255）；输出 `fetch_name_0`，
  `[N, 1, H, W]`，每个像素是字的概率（ONNX opset 14）。后处理是 DB（阈值 0.2、框的平均概率 ≥ 0.4、往外扩 1.4、最多 3000 个），
  见 `../textdet.go`。
