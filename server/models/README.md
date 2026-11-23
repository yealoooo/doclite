# 服务端的模型文件（不提交）

这个目录放服务端图像接口用的**版面模型**（找印章，`imaging/layout`；docs/design-models-ocr.md 3.3、5.2）。文件约 130 MB，超过
GitHub 单个文件 100 MB 的上限，**只放在本地、不提交到仓库**（用户 2026-11-23）：目录里除了这个 README 都被 `.gitignore` 忽略。
推理库（ONNX Runtime）和修图用的小模型照旧嵌在程序里（`imaging/infer/lib/`、`imaging/docmodel/models/`），不用放这里。

server 启动时在后台按 `LAYOUT_MODEL_PATH`（默认 `models/PP-DocLayoutV3.onnx`，相对运行目录；开发时在 `server/` 下运行，就是这个
目录）读模型，核对大小和 SHA-256 后加载（不嵌进可执行文件）。文件不在、对不上时只记一行日志（`图像接口：版面模型不可用`），
印章检测不可用，server 照常启动、别的功能不受影响。

## 文件

| 放成 | 来源 | 大小（字节） | SHA-256 |
|---|---|---|---|
| `PP-DocLayoutV3.onnx` | HuggingFace `PaddlePaddle/PP-DocLayoutV3_onnx`，revision `46bbdf188bb0a772c08aed74882ce7e51a8f1ea6`，文件 `inference.onnx` | 130,502,049 | `45bf71750b00739a41fc209f132eb104a4d6b5bb29483c9078164d8b87cf28ba` |

- 发布者 PaddlePaddle（百度飞桨）官方，Apache 2.0。SHA-256 和 HuggingFace 登记的 LFS oid 一致（`https://huggingface.co/api/models/PaddlePaddle/PP-DocLayoutV3_onnx/tree/46bbdf188bb0a772c08aed74882ce7e51a8f1ea6`）。
- 同一 revision 的 `inference.yml`（预处理、类别表）SHA-256 `506fcfac13b3b546ae40d7886b44126420f392adb694e3f8bb6a6286a1f90fdc`，内容已经写进 `imaging/layout`（不用放这里）。
- 为什么是它：M19-2 和 PP-DocLayout_plus-L 比过（docs/design-models-ocr.md 3.3）。

## 取文件

```sh
cd server/models
curl -L -o PP-DocLayoutV3.onnx \
  https://huggingface.co/PaddlePaddle/PP-DocLayoutV3_onnx/resolve/46bbdf188bb0a772c08aed74882ce7e51a8f1ea6/inference.onnx
shasum -a 256 PP-DocLayoutV3.onnx   # 应为上表的值
```

HuggingFace 从开发机下载很慢（单个连接约 50 KB/s）时，可以分段并行下（`curl -r 起-止` 分成几十段同时下，再按顺序拼起来），
拼好后核对 SHA-256。换电脑、多人开发、打包交付（M8，部署包要带上它，Docker 里用 `LAYOUT_MODEL_PATH` 指过去）都要另外取这个文件。

## 换模型

改 `imaging/layout/model.go`（名字、大小、SHA-256、输入输出、类别）和前后处理，跑 `imaging/layout` 的测试（`LAYOUT_MODEL_PATH=…
go test ./layout/`，没设时有模型的测试跳过），更新本文件和 docs/design-models-ocr.md 3.3。
