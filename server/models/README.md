# 服务端的模型文件（不提交）

这个目录放服务端用的大模型：图像接口的**版面模型**（找印章，`imaging/layout`；docs/design-models-ocr.md 3.3、5.2）和导出双层
PDF 用的**文字识别模型**（检测、识别，`imaging/ocr`；docs/design-models-ocr.md 6.1，M27）。版面模型约 130 MB，超过 GitHub 单个文件
100 MB 的上限，识别模型也有几十 MB，**都只放在本地、不提交到仓库**（用户 2026-11-23）：目录里除了这个 README 都被 `.gitignore` 忽略。
推理库（ONNX Runtime）和修图用的小模型照旧嵌在程序里（`imaging/infer/lib/`、`imaging/docmodel/models/`），不用放这里。

server 启动时在后台按 `LAYOUT_MODEL_PATH`（默认 `models/PP-DocLayoutV3.onnx`，相对运行目录；开发时在 `server/` 下运行，就是这个
目录）读模型，核对大小和 SHA-256 后加载（不嵌进可执行文件）。文件不在、对不上时只记一行日志（`图像接口：版面模型不可用`），
印章检测不可用，server 照常启动、别的功能不受影响。
识别模型同样在后台加载：路径是 `OCR_DET_MODEL_PATH`、`OCR_REC_MODEL_PATH`（默认 `models/PP-OCRv6_medium_det.onnx`、
`models/PP-OCRv6_medium_rec.onnx`），不在、对不上时只记一行日志（`图像接口：文字识别模型不可用`），不能导出双层 PDF（M27-2）。

## 文件

| 放成 | 来源 | 大小（字节） | SHA-256 |
|---|---|---|---|
| `PP-DocLayoutV3.onnx` | HuggingFace `PaddlePaddle/PP-DocLayoutV3_onnx`，revision `46bbdf188bb0a772c08aed74882ce7e51a8f1ea6`，文件 `inference.onnx` | 130,502,049 | `45bf71750b00739a41fc209f132eb104a4d6b5bb29483c9078164d8b87cf28ba` |
| `PP-OCRv6_medium_det.onnx` | HuggingFace `PaddlePaddle/PP-OCRv6_medium_det_onnx`，revision `61323801669c338b7891481ec7bac61ce31b576a`，文件 `inference.onnx` | 62,032,837 | `eb13b44b25bb36f89528b68720af8a61d9cf381176107f465db1757b65d086e1` |
| `PP-OCRv6_medium_rec.onnx` | HuggingFace `PaddlePaddle/PP-OCRv6_medium_rec_onnx`，revision `50c7eacafc52fa7bcf4194e8cd08e46f8558504b`，文件 `inference.onnx` | 76,554,979 | `9c09abf0957f7968c7586464b7397b84ad2387a0497a351af40e9acc71b673ba` |
| `PP-OCRv6_small_rec.onnx`（备选，可不放） | HuggingFace `PaddlePaddle/PP-OCRv6_small_rec_onnx`，revision `b8f84f0b80c529de40b4fbb3544b84fa7233a513`，文件 `inference.onnx` | 21,159,378 | `5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634` |

- 发布者 PaddlePaddle（百度飞桨）官方，Apache 2.0。SHA-256 和 HuggingFace 登记的 LFS oid 一致（`https://huggingface.co/api/models/PaddlePaddle/PP-DocLayoutV3_onnx/tree/46bbdf188bb0a772c08aed74882ce7e51a8f1ea6`）。
- 同一 revision 的 `inference.yml`（预处理、类别表）SHA-256 `506fcfac13b3b546ae40d7886b44126420f392adb694e3f8bb6a6286a1f90fdc`，内容已经写进 `imaging/layout`（不用放这里）。
- 为什么是它：M19-2 和 PP-DocLayout_plus-L 比过（docs/design-models-ocr.md 3.3）。
- 识别模型（M27-1 取的，2026-12-10）：发布者 PaddlePaddle 官方，Apache 2.0；SHA-256 和 HuggingFace 登记的 LFS oid 一致
  （`https://huggingface.co/api/models/PaddlePaddle/<名>_onnx/tree/<revision>`）。同一 revision 的 `inference.yml`：medium_det
  `7298d5ead546584af2504d03355f881ac7a7bc0eb1e282d3e159277c1d0af871`（预处理同 tiny、DB 参数）、medium_rec
  `991b700facf5b50a7de193468207d5f4255b538dde0d312ae3b7c7a9b6873129`、small_rec `ab078671bb49f06228eadccd34f1bb501e157f7a047095ffb943ba81512c77d1`
  （两个识别模型的字典一样，18,708 条，写成了 `imaging/ocr/rec_dict.txt`，不用放这里）。`imaging/ocr` 按大小和 SHA-256 认文件，
  认出是 medium 还是 small（识别的版本号跟着变）。small_rec 只在服务器 CPU 吃紧时换（快约一倍，章压住的字差一点，见 6.1）。

## 取文件

```sh
cd server/models
curl -L -o PP-DocLayoutV3.onnx \
  https://huggingface.co/PaddlePaddle/PP-DocLayoutV3_onnx/resolve/46bbdf188bb0a772c08aed74882ce7e51a8f1ea6/inference.onnx
curl -L -o PP-OCRv6_medium_det.onnx \
  https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_det_onnx/resolve/61323801669c338b7891481ec7bac61ce31b576a/inference.onnx
curl -L -o PP-OCRv6_medium_rec.onnx \
  https://huggingface.co/PaddlePaddle/PP-OCRv6_medium_rec_onnx/resolve/50c7eacafc52fa7bcf4194e8cd08e46f8558504b/inference.onnx
shasum -a 256 *.onnx   # 应为上表的值
```

HuggingFace 从开发机下载很慢（单个连接约 50 KB/s）时，可以分段并行下（`curl -r 起-止` 分成几十段同时下，再按顺序拼起来），
拼好后核对 SHA-256。换电脑、多人开发、打包交付（M8，部署包要带上它，Docker 里用 `LAYOUT_MODEL_PATH` 指过去）都要另外取这个文件。

## 换模型

识别模型：改 `imaging/ocr/model.go`（名字、大小、SHA-256；字典变了换 `rec_dict.txt`）、跑 `OCR_MODELS_DIR=<这个目录> go test ./ocr/`
（没设时有模型的测试跳过），算法变了加 `algoVersion`（版本号变了，存下的结果要重新识别），更新本文件和 docs/design-models-ocr.md 6.1。

版面模型：改 `imaging/layout/model.go`（名字、大小、SHA-256、输入输出、类别）和前后处理，跑 `imaging/layout` 的测试（`LAYOUT_MODEL_PATH=…
go test ./layout/`，没设时有模型的测试跳过），更新本文件和 docs/design-models-ocr.md 3.3。
