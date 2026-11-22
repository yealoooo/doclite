# 模型文件

`internal/docmodel` 嵌进客户端的模型（requirements 5.14，M18；用户 2026-11-22 同意加模型文件，同日决定放进仓库）。
只用 PaddleOCR 官方发布的 ONNX 文件，不用来路不明的转换文件。

## 文档方向 `doc_ori.onnx`（M18-1，自动摆正）

- 模型 PP-LCNet_x1_0_doc_ori（PaddlePaddle），四类：0°、90°、180°、270°；官方标的准确率 99.06%。
- 来源：`https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx`，文件 `inference.onnx`（改名 `doc_ori.onnx`）和
  `inference.yml`（改名 `doc_ori.yml`，预处理的参数，只作参考，不嵌入）。
- `doc_ori.onnx`：6,788,069 字节，SHA-256 `af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92`（2026-11-22 下载核对）。
- 授权：Apache License 2.0（模型页上写的），全文见 `LICENSE`。
- 输入 `x`，`[N, 3, 224, 224]`；输出四类的概率（带 softmax）。前后处理和标签的意思见 `../orient.go`。
