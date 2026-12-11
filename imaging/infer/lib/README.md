# 推理库（ONNX Runtime）

`imaging/infer` 嵌进可执行文件的推理库（requirements 5.14，M18-1；用户 2026-11-22 同意加推理库，同日决定库文件放进仓库；
M19-1 从 `client/internal/infer` 挪到共用模块 imaging，客户端引用它；M19-2 加了 Linux x64 的一份给服务端，server 也引用它）。
Go 只嵌入目标平台的那一份（`lib_<系统>_<架构>.go` 按文件名选）。M31 起客户端不跑模型、不引用 infer，M32-1 删了 Windows x64 的一份
（服务端只在 Linux、开发机 macOS 上跑）。

| 文件 | 内容 |
|---|---|
| `onnxruntime-darwin-arm64.dylib.gz` | `runtimes/osx-arm64/native/libonnxruntime.dylib`，`gzip -9 -n` 压缩 |
| `onnxruntime-linux-amd64.so.gz` | `runtimes/linux-x64/native/libonnxruntime.so`，`gzip -9 -n` 压缩（M19-2，服务端的 Docker；13,107,284 字节） |
| `LICENSE` | 包里的 `LICENSE`（MIT，Microsoft） |
| `ThirdPartyNotices.txt` | 包里的 `ThirdPartyNotices.txt`（推理库用到的第三方代码的许可证） |

## 来源

- NuGet 官方包 `Microsoft.ML.OnnxRuntime` **1.32.0**（发布者 Microsoft，2026-11-13 发布）：
  `https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/1.32.0/microsoft.ml.onnxruntime.1.32.0.nupkg`
  （ONNX Runtime 在 GitHub 上的官方发布地址从开发机访问返回 404，所以用 NuGet 的。）
- 包的大小 184,391,411 字节，SHA-512（base64，和 NuGet 目录里登记的 `packageHash` 一致）：
  `fj2P9s5o2s5MvwwdDiCF4frwXUJed1gLh1wb0igCUnonbrvfoHMmAFtaj9atgYbBflcQtE3FQ6zGv/s75FQEsQ==`；
  SHA-256 `a9150bc2992cbbb6722070da9910e1ffa989a8bfc67bdd5bb8e745ca755641db`。
  包里的签名（`.signature.p7s`）是 Microsoft Corporation（作者签名）和 NuGet.org Repository by Microsoft（仓库签名）。
- 解压后的库文件（`imaging/infer` 里记着，解到本机后每次加载前核对）：

| 平台 | 文件 | 大小 | SHA-256 |
|---|---|---|---|
| macOS arm64 | `libonnxruntime.dylib` | 47,622,768 | `21ff304871400e846a30c8a1165d15173add56598afb45f98227e2dfc716a497` |
| Linux x64 | `libonnxruntime.so` | 34,824,680 | `4213d6d8c42ac4754865849cb139d31fc39127db6a326babf90bbc81a6eb52fc` |

- Linux x64 的库是 M19-2 从同一个包取的（2026-11-23 重新核对了包的 SHA-512 和 NuGet 登记的一致、nuspec 的版本是 1.32.0；包里的
  `LICENSE`、`ThirdPartyNotices.txt` 和上面的一样，只差换行符）。包里另有 `libonnxruntime_providers_shared.so`（只给显卡这类
  执行提供者用），CPU 用不到，没放。
- 头文件 `build/native/include/onnxruntime_c_api.h`（不放进仓库）SHA-256 `46b146f79b611682cff95e000a3f9b58983e7a915687159e12d0e9a29f0d948c`，
  `ORT_API_VERSION` 32；`imaging/infer/capi.go` 里各函数在函数表里的位置照它数。

## 平台的限制

- macOS 的库要 macOS 14 以上（库文件写的最低版本），更旧的系统上加载失败，自动摆正退回规则法。
- Linux 的库按 ELF 里记的依赖要 glibc 2.28 以上（`GLIBC_2.28`）、libstdc++（`GLIBCXX_3.4.22`、`CXXABI_1.3.11`，GCC 7 以上）、
  libgcc_s、libm、libdl、librt、libpthread。alpine 这类 musl 的系统、静态的（scratch、distroless static）镜像加载不了；另外
  server 引用了 purego，Linux 上编出来的 server 本身就是动态链接的（要 `/lib64/ld-linux-x86-64.so.2`、libc、libdl、libpthread），
  Docker 的基础镜像要用 glibc 的（比如 debian-slim）。开发机没有 Docker 构建，Linux 上真的加载、跑模型还没验证（M8）。

## 升级

1. 从上面的地址换版本号下包，核对 NuGet 登记的 SHA-512（`https://api.nuget.org/v3/registration5-gz-semver2/microsoft.ml.onnxruntime/<版本>.json` → `catalogEntry` → `packageHash`）。
2. 取出两个库文件（macOS arm64、Linux x64），`gzip -9 -n` 压缩替换；换 `LICENSE`、`ThirdPartyNotices.txt`；更新本文件、`infer.go` 的 `Version`、`lib_*.go` 的 SHA-256。
3. 照新的头文件核对 `capi.go` 里函数的位置和 `apiVersion`。
4. 在 `imaging/` 下跑 `go test ./infer/ ./docmodel/`（固定输入 → 记录的输出），有版面模型时加上
   `LAYOUT_MODEL_PATH=… go test ./layout/`。
