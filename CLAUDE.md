# Doclite

纸质档案数字化系统。服务端 Go，桌面客户端 Wails，网页前端 Vue 3。

核心流程：扫描员上传扫描件 → 项目负责人分配审核 → 审核员通过或驳回（驳回后重扫）；归类员把整理好的文件夹整个归档成档案条目（件），和审核并行；归档后文件夹封存，要改走"解除封存 → 修改 → 重新归档"（用户 2026-10-19）；导出只从归类发起。

这是第二次实现：上一版用 Rust 写到导出（M4），因为交付慢、维护成本高，用户决定用 Go 和 Wails 重写（2026-10-15）。上一版在 `../bak/doclite-v3`，**只作参考，不复制代码**；需求和规则以 `docs/requirements.md` 为准。

## 文档

| 文件 | 用途 |
|---|---|
| `docs/requirements.md` | **需求说明，开发的主要依据**：硬性规则、数据模型、权限、各模块的规则、客户端、实时事件、接口清单、用户的全部决定。按任务读相关章节 |
| `docs/roadmap.md` | 里程碑、任务、依赖、完成标志、遗留问题 |
| `server/migrations/000N_*.sql` | 建表 SQL（27 张表，含菜单、内置角色、预置处理流程的初始数据）。表和字段的注释就是字段说明。开发阶段的 0001–0011 在首次发布前合成了一个 `0001_init.sql`（2026-12-10）；以后新迁移按 `000N` 顺序追加，不改已有的 |
| `docs/sql/key-queries.sql` | 上一版关键操作的参考 SQL（查重、path_code 分配、移动、分配审核、通过、软删除、导出预检……）。注释里的 Rust 写法、advisory lock 编号只作参考 |
| `../bak/doclite-v3/docs/design.md` | 上一版的设计文档（约 26 万字）。只在 requirements.md 不够细时按章节查，**不要整份读** |
| `../bak/doclite-v3/docs/plan.html` | 原始方案和界面 Mockup，约 190 KB。需要看某个界面时 grep `id="p-…"`，**不要整份读** |

## 技术栈

- **server**：Go 1.25，一个可执行文件，只提供 `/api`（不托管网页）。
  - HTTP：标准库 `net/http`（1.22 起的方法 + 路径路由），中间件自己写；日志 `log/slog`。
  - 数据库：`github.com/jackc/pgx/v5`（pgxpool），手写 SQL，不用 ORM。迁移：自己写一个小执行器，`embed` 迁移目录、按文件名顺序执行、记在 `schema_migrations` 表里，SQL 文件原样沿用。
  - 对象存储：`github.com/aws/aws-sdk-go-v2`（s3、分片上传）；预签名用 SDK 的 v4 签名器并**指定签名时间**（按天取整，硬性规则 12）。
  - 其他：`golang.org/x/crypto/argon2`（密码）、`github.com/google/uuid`（UUIDv7 主键）、`github.com/xuri/excelize/v2`（导出的目录.xlsx）、标准库 `archive/zip`、`image/jpeg`、`image/png`、`golang.org/x/image/tiff`、`image/gif`、`golang.org/x/image/bmp`、`golang.org/x/image/webp`（导出 PDF 需要无损转换时解码）。PDF 自己写最小的写入器（为了原样嵌入压缩数据）。
  - 共用模块 imaging（M19-2 起）：读文件头（`imaging/imagehdr`，上传、导出用）；图像接口（`internal/imageapi`）用它的引擎、推理层（推理库 Linux x64 一份嵌在 `imaging/infer/lib/`）、修图模型（`docmodel`）和版面模型（`imaging/layout`，模型文件约 130 MB **不在仓库里**，放 `server/models/`，见那里的 README）。因为 purego，Linux 上编出来的 server 是动态链接的，Docker 基础镜像要用 glibc 的（不能 alpine、静态镜像）。
  - 新加依赖要纯 Go（不要 cgo）、许可证宽松；在任务返回里列出来。
- **数据库**：生产 PostgreSQL 18，开发用远程服务器上的 18.6（见"开发环境"），只用 16 也有的特性（主键由应用生成 UUIDv7）。
- **存储**：只支持 S3 兼容存储，默认 SeaweedFS。
- **web**：Vue 3 + Vite + TypeScript + Tailwind 4 + shadcn-vue（reka-ui）+ Pinia + vue-router，npm。**从上一版原样复制过来**（`web/`），接口不变所以基本不用改；只有和桌面客户端打交道的部分（原来调 Tauri）在做客户端时改成调 Wails。本机单独启动（vite dev 或 preview，把 `/api` 代理给 server），只在改界面、跑截图脚本时用；交付不提供网页服务，web 编成产物包嵌进客户端。
- **client**：Wails v3.1.0（锁死这个版本，M16），Go 1.26（`client/go.mod` 写 `go 1.26.0`、`toolchain go1.26.10`，本机的 Go 1.25 由 `GOTOOLCHAIN=auto` 自动下载 1.26.10，不用升级 Homebrew 的 Go）。界面随客户端打包、版本跟客户端走（M7-6）：web 打出带版本号的产物包（`npm run release`），客户端按 `client/WEB_VERSION` 取产物包嵌进去，不依赖 web 源码；客户端的"服务器地址"是 server 的接口地址（本地 `http://127.0.0.1:9080`），客户端不依赖网页服务。连接服务器、连不上、需要升级几页是客户端自带的。上传队列、热文件夹、本机图片缓存、大图切块、托盘用 Go 写。修图引擎在共用模块 imaging（见下）里，客户端引用它读文件头、做缩略图和封面、版本对比；**图像处理（预览、生成）都在服务端**（M31，用户 2026-12-11：客户端只显示、调参数、框选），客户端不带推理库和模型（不链接 `imaging/docmodel`、`imaging/infer`）。
- **imaging**（M19-1）：共用模块 `doclite/imaging`，Go 1.25（`imaging/go.mod` 写 `go 1.25.0`，server 也要引用；依赖锁在支持 1.25 的版本：purego v0.11.1、`golang.org/x/image` v0.44.0、`golang.org/x/sys` v0.47.0，server、client 编译时按 MVS 用各自更高的版本：x/image 两边都是 v0.45.0（M19-5 对齐），x/sys 只有 Windows 用，client 的 v0.48.0 要 Go 1.26，server 不编进去）。纯库，图进、图或数据出：基础类型（`raster`）、读文件头（`imagehdr`）、解码（`imgdecode`）、编码（`imgencode`）、内存预算（`membudget`）、修图引擎（`imageedit`）、操作列表合成（`imageops`）、版本对比（`versions`）、封面（`cover`）、推理层（`infer`）、模型的前后处理（`docmodel`；服务端的版面模型 `layout`，只有 server 引用）。不管 HTTP、会话、数据库、存储、读配置；**没有全局状态**：模型、印章检测器（M19-3，可为空）、内存预算、像素上限由调用方建 `imageedit.Env` 传进去（推理库一个进程只加载一次除外）；给人看的话不写调用方的说法，调用方按错误码换成自己的（客户端在 `client/internal/editsvc`）。
- **交付**：只有客户端（Windows 安装包，界面在客户端里），**不提供网页服务和浏览器访问**（用户 2026-10-17）。服务器上用 Docker 跑 server、PostgreSQL、SeaweedFS（可选 portainer），客户是 Windows 服务器上的 WSL2 + Docker，内网离线。打包交付（M8）暂缓，现在只做编译、运行、验证功能；本地验证不用打包（`wails3 task build` 后直接运行）。开发机的 Docker 只用来跑本机 S3（`server/dev/compose.yml`），不做镜像构建。

## 三个模块

**server、web、client 是三个独立模块，代码上互不依赖**【用户 2026-10-16，以后可能拆成三个仓库；requirements 1.3】：

- 模块之间只靠约定：HTTP 接口（requirements 第 8 节）和壳的桥命令（`client/BRIDGE.md`，网页和客户端之间唯一的约定）。**不 import 别的模块的代码，也不读别的模块目录里的文件**（测试样本、夹具各带各的）。
- **例外：共用模块 `imaging/`**（M19-1，用户 2026-11-23）：server、client 都可以引用它（`go.mod` 里 `require doclite/imaging v0.0.0` + `replace doclite/imaging => ../imaging`），**server 和 client 之间仍互不引用**，web 不变。imaging 不引用别的模块，也带自己的测试样本（`imaging/testdata/samples`）。以后拆仓库时它单独成一个仓库。
- 除了 imaging 没有共用代码。读图片文件头只有 `imaging/imagehdr` 一份（M19-2 起 server 也用它，删了 server 的副本），上传拒收以 server 的回答为准；罕见编码的夹具 server 带一份副本（`server/testdata/encoding`）。
- 没有 Go 工作区：server、client、imaging 各自在自己的目录下 `go build`、`go vet`、`go test`、`go mod tidy`。
- 各自启动（详见 README）：
  - server：`cd server && go run ./cmd/server`（读 `server/.env`；只提供 `/api`，`/api` 以外的路径一律 JSON 404）；
  - web：`cd web && npm run dev`（5173），或 `npm run build && npm run preview`（4173）；`/api`（含实时推送）代理给 `DOCLITE_SERVER`（默认 `http://127.0.0.1:9080`），端口、监听地址用 `-- --port … --host … --strictPort`。浏览器打开 web 的地址；
  - client：`cd web && npm run release`（web 的产物包），再 `cd client && wails3 package`（只要产物包，不读 web 源码；`imaging/` 要在 `client/` 旁边）；
  - imaging：纯库，不单独启动，`cd imaging && go test ./...`。

## 目录

```
server/                 Go 模块 doclite/server（只提供 /api）
  cmd/server/             入口：读配置、执行迁移、启动 HTTP 和后台任务
  internal/
    app/                  组装各模块、注册路由、启动和优雅退出
    config/               环境变量
    platform/             和业务无关的基础设施
      db/                   连接池、事务、迁移执行器
      httpx/                路由辅助、中间件、统一错误体、JSON 读写
      s3/                   对象读写、分片上传、预签名
      events/               项目实时通道（SSE）
      jobs/                 后台任务执行器（导出、存储迁移、按流程处理）
      names/                文件名、Windows 保留名、编码等规则
      archiveno/            档号模板的解析和渲染（catalog、project 用）
      memo/                 进程内短时缓存（单飞 + TTL，键里带 events.Bus 的 Version；看板、审核计数用）
      xslices/              切片小工具（去重、排序去重、最长递增子序列）
    auth/                 登录、会话、菜单权限、项目授权检查
    user/ role/ project/ storage/
    folder/ file/         文件目录、上传、重扫、快照、图片信息、日志
    review/               审核分配和审核
    catalog/              归类树、档号、条目、挂接、归类信息、看板
    export/               预检、导出任务、交付后变更、执行、生成（pdf、zip、xlsx、csv）；双层 PDF（M27-2）：识别没认过的页（ocr.go）、结果缓存在本机磁盘（ocr_cache.go，M27-4）、
                            文字层（bundle/text.go）
    imageapi/             图像接口（M19-2 起，handler、service，不碰表；不叫 imaging，免得和共用模块同名）：后台加载推理库和模型、引擎的运行环境、能力、
                            同时处理的个数和内存预算；能力查询、检测（找印章，M19-4）、处理（按操作列表生成，M19-5）；
                            文字识别（M27-2，ocr.go：识别模型、同时识别几页、识别的内存预算，导出双层 PDF 调它）
    imageflow/            处理流程（M20-1，表 image_flows）：流程的增删改查、步骤校验（imaging/imageops.Parse）；
                            文件夹自动处理（M20-2，表 folder_image_flows、image_flow_runs）：设置、上传和重扫时建任务、
                            后台任务 image_flow（调 imageapi.Service 生成、经 review.Service.Edit 存新版本）、结果
  migrations/             000N_*.sql（embed 进可执行文件）
  models/                 服务端的模型文件（版面模型约 130 MB、文字识别模型两个各几十 MB，不提交；README.md 写来源、校验值、怎么取）
  apitest/                API 测试（真实 PG + S3）
  testdata/samples/       常见扫描格式的样本（导出、API 测试用）
  testdata/encoding/      上传拒收的罕见编码夹具（imaging/imagehdr/testdata/encoding 的副本；导出、上传的 API 测试用）
web/                    网页前端（从上一版复制），vite 单独启动；npm run release 打出产物包 release/doclite-web-<版本>.tar.gz
                          （客户端嵌入它）；scripts/ 是截图、seed、打包脚本，scripts/samples/ 是截图和 seed 的样本
client/                 Go 模块 doclite/client，Wails 桌面客户端（M6）：BRIDGE.md 是和界面的约定；VERSION 是客户端的版本，
                          WEB_VERSION 是嵌入的界面（web 产物包）的版本；cmd/webartifact 是打包前取产物包的工具，
                          cmd/devshell 是截图脚本用的开发服务器（都不打包）；internal/shellpages 是客户端自带的页面；
                          internal/sysmem 是按电脑内存定的进程内存预算（封面、切块、缩略图、版本对比共用）；
                          internal/shell 是壳（窗口、托盘、桥的命令表，每个命令一个薄适配）；internal/editsvc 是修图服务（预览、保存都发给
                          服务端，问服务端的能力，本机图片，版本对比）；internal/editbatch 是批量处理的执行器；internal/serverapi 是连 server
                          的客户端（会话、唯一的 Transport 工厂、上传、服务端处理的 multipart/mixed 响应）；internal/bridge 是给页面的错误和 id；
                          shell/smoke 是 --smoke 自检；
                          testdata/samples/ 是客户端测试的样本
imaging/                Go 模块 doclite/imaging，共用的纯库（M19-1；server、client 都可以引用）
  raster/                 基础类型（Raster、Box、TextBox、版面检测的类型）和公共算法（亮度、连通域、直方图和分位、缩小）；模型包只引用它
  imagehdr/               JPEG、PNG、TIFF、BMP、GIF、WebP 文件头解析（不解码像素；server、client 都用这一份）
  imgdecode/              整张解码、按方向转正铺白（Pixels）、解码的内存估算、读 ICC/EXIF
  imgencode/              编码（JPEG、PNG、TIFF、CCITT G4）、写 ICC/EXIF
  membudget/              内存预算（调用方建，传给要用的地方）
  imageedit/              修图引擎：参数、按固定顺序生成、自动检测；Env 是运行环境（模型、版面检测、日志、内存预算、像素上限）
  imageops/               操作列表的解析和合成（Parse、Compose、Prelim）；按操作列表从原图生成（Job，服务端处理接口用）
  versions/               处理记录和版本对比（history、compare、diff、align；客户端用）
  cover/                  生成封面（长边 400 的 JPEG；EncodeLongEdge 可配长边，客户端的缩略图也用它）
  infer/                  推理层（purego 调 ONNX Runtime；lib/ 是嵌入的推理库：macOS arm64、Windows x64、Linux x64）
  docmodel/               修图用的模型（方向、文字检测）和前后处理（models/ 是嵌入的模型文件）
  layout/                 服务端的版面模型（找印章、照片）：从调用方给的路径加载（不嵌入），只有 server 引用
  ocr/                    文字识别（M27-1，双层 PDF 用）：PP-OCRv6 medium 检测 + 识别，模型从调用方给的路径加载（不嵌入），只有 server 引用
  internal/               parallel（并行、接住协程的 panic）、tifftag（TIFF 常量）、textdb（文字检测的 DB 前后处理，docmodel、ocr 共用）、testkit（测试助手）
  testdata/samples/       imaging 测试的样本（server/testdata/samples 的完整副本）
deploy/                 （M8 打包交付时再建：compose、.env 示例、install.ps1、backup.ps1）
docs/
```

**模块的写法**：每个业务模块（`auth`、`folder`、`review`……）里分三层：
- `handler.go`：HTTP，解析请求、调用 service、写响应；
- `service.go`：业务规则、事务边界、发事件；
- `store.go`：SQL。

模块之间通过对方的 service 调用，不直接查对方的表（只读的查询可以例外，写在 store 里并注明）。公用的先找现成的再写：只读事务 `db.ReadTx`，查询参数 `httpx.QueryLimit`/`QueryUUID`，批量上限 `httpx.MaxBatchIDs`，项目设置 `project.ReadSettings`，文件夹路径 `file.FolderPaths`，可选文本 `names.OptionalText`。一个文件太长就按功能拆（`upload.go`、`move.go`……），不要一个文件几千行。

## 开发环境（macOS；开发库在远程，测试库和 S3 在本机 Docker）

**开发库（`doclite_dev`，9080 用）在用户的一台公网云服务器上；API 测试的库（`test-pg`，M24-1）和 S3（SeaweedFS）在本机 Docker 里（`server/dev/compose.yml`）。** 本机的 Homebrew PostgreSQL（5432）是用户别的项目的，不要动；测试库监听 `127.0.0.1:55432`，数据在内存里（容器重启就清空），用户名 `doclite` / 密码 `doclite-test`（只在本机，不是秘密）。地址、账号、密码、密钥都在 `server/.env`（server 和 API 测试都读它）和 `server/.env.remote`（远程服务器的连接参数），两个文件都不提交、**不要打印**（里面有数据库超级管理员的密码、S3 密钥、`MASTER_KEY`），日志、报告、文档里也不能出现。

- **PostgreSQL 18.6**：用的是超级管理员账号（用户的选择），所以格外小心：
  - **同一个实例上有用户自己的业务库（castoon、castoon_v2 等），绝对不能碰。** 只动 Doclite 的库：`doclite_dev`（开发、演示数据）；M24-1 以前测试留下的 `doclite_test`、`doclite_test_tpl_<哈希>` 不再用。
  - 不改服务器设置（`postgresql.conf`、角色、扩展……）。
  - `max_connections=100`，平时已用约 10 个，和别的业务共用：server 的连接池（`DATABASE_URL` 的 `pool_max_conns`）加上同时跑的测试不要占满（测试的连接数见"测试"）。
- **S3**：本机 Docker 里的 SeaweedFS 4.48（`weed mini`，镜像版本写死在 `server/dev/compose.yml`），只监听 `127.0.0.1:8333`，开发用的固定密钥 `doclite-dev` / `doclite-dev-secret`，数据在 Docker 数据卷 `doclite-dev_s3data`。桶 `doclite`（开发和测试共用，测试的对象在 `apitest/<日期>/…` 下）、`doclite-migrate-test`（存储迁移的第二个桶，测试也用）。启动：`docker compose -f server/dev/compose.yml up -d`（Docker Desktop 开着就会随它自动起来）；`docker` 命令在 `/Applications/Docker.app/Contents/Resources/bin/`，不在默认 PATH 里时加上。用户服务器上也有 SeaweedFS 4.48，2026-10-16 起不再给 Doclite 用。
- **网络**：到远程库往返约 43 ms（服务器出口带宽 6 Mbps），9080 上一个接口请求要几次往返，比本机慢；测试连本机的库，不受影响；图片、导出物在本机 S3，不受带宽影响。不跑性能测试（`-tags perf`：远程的数字没有意义，还会往库里造 10 万行）。
- **本机代理**：这台 Mac 开着 Clash Verge（TUN 模式，环境变量里有 `http_proxy=http://127.0.0.1:7897`），到远程的连接都经过它（Go 不会代理 127.0.0.1）。Go 代码连 S3 不走 `http_proxy`（server 的 S3 客户端、测试的 `testTransport` 都是直连）；测试里不要用 `http.Get`、`http.DefaultClient`、默认 Transport 的 `httputil.ReverseProxy`。
- **工具链**：Go 1.25（Homebrew；server、imaging 用它）、Node 23、npm 11。client 要 Go 1.26：`client/go.mod` 的 `toolchain go1.26.10` 在 `GOTOOLCHAIN=auto`（默认）下自动下载，在 `client/` 下跑 `go`、`wails3` 时自动切换，不要设 `GOTOOLCHAIN=local`。Wails v3 命令行工具 `~/go/bin/wails3`（v3.1.0，`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`）。
- **环境变量**：`server/.env`（不提交）。**不要修改或重新生成 `MASTER_KEY`，不要打印它。** 模板写在 `server/.env.example`。
- **端口**：用户自己的 server 跑在 9080，**不要碰**。子任务起 server 用 29080、29081、29082，预览用 24173、24174、24175（每个并行任务用一组，总控在派任务时指定）。起 server 时还要设自己的 `TMP_DIR`（比如 scratchpad 里的任务子目录）：`.env` 里的 `/tmp/doclite` 是共用的，server 启动时会清空其中的 `uploads/`。

## 测试

**原则（用户决定 2026-10-15，2026-12-09 改成按层分）：测试少而有用、快的在下面。** 参考成熟项目的测试金字塔：

- **单元测试（最多，日常跑）**：不连数据库、S3、网络，不起服务，一个测试毫秒级，一个模块几秒跑完。所有纯逻辑都在这一层测：
  - Go（server、client、imaging）：校验、规则、算法、解析、页序、档号、权限表（"路由 → 菜单码"对照）……；要依赖的用假的（httptest、内存里的假实现）；
  - web（Vitest，`npm test`）：`lib/`、`composables/`、store、从页面抽出来的规则；接口用假的 `request`、桥用假的 `invoke`（见 `web/src/test/`）。
  - 写法：按行为命名（不带里程碑编号），能表驱动就表驱动；断言行为（角度在误差内、点被去掉），不断言调出来的具体数值；不 sleep 等时序。
- **API 测试（server/apitest，改了 server 才跑改到的模块）**：真实的 PostgreSQL（本机 Docker）和 SeaweedFS，测接口的约定：正常流程、每个接口一个主要错误码、事务和并发场景（只测 requirements 里点名的：多人同时归档、同一文件夹同时归档和上传、审核和归类同时操作、同内容并发上传只入库一个、导出执行中重启后恢复）。长场景用 `t.Run` 分步。纯校验、权限表不在这一层重复测。
- **端到端冒烟（web/scripts/shots，只在定版本前跑）**：几条主流程的截图脚本，证明整套能跑通；界面上的文字从源码常量取，不手抄。
- **不写**：大量边角用例、性能压测（除非完成标志要求）、逐个格式的罕见变体。
- **什么时候跑什么**：
  - **日常（每个任务、每次改动）**：改到的模块的 `gofmt`、`go vet`、单元测试；web 改了跑 `npm run build` 和 `npm test`。几十秒内。
  - **改了 server**：再加改到的模块的 API 测试（`go test -run '<模块>' ./apitest/`，写法见 README"跑测试"）。
  - **定版本前**：完整的 `cd server && go test -timeout 60m ./...` 和冒烟脚本。
  - 子任务不跑截图脚本；子任务报告过的检查，总控合并后不再重跑（有冲突、改了别的才跑相关的）。
- **连接参数**：测试启动时读 `server/.env`（已经设了的环境变量优先）：`TEST_DATABASE_URL`（只拿它建库删库）、`TEST_S3_ENDPOINT`、`TEST_S3_ACCESS_KEY`、`TEST_S3_SECRET_KEY`、`TEST_S3_BUCKET`、`TEST_S3_BUCKET2`（存储迁移的第二个桶，默认 `doclite-migrate-test`）。连不上 S3 时 S3 测试明确报错，不悄悄跳过。
- **隔离**：测试可能在不同 worktree 同时跑。每个测试用自己的库（从模板库 `CREATE DATABASE … TEMPLATE` 克隆，库名 `doclite_test_<建库时间><随机>`），S3 用独立的 key 前缀 `apitest/<日期>/<测试名>-<随机>/`，结束时删掉。
- **并发和连接数**：没在命令行给 `-parallel` 时同时跑 `TEST_PARALLEL` 个（不设时测试库在本机为 CPU 核数、在远程为 4；给了 `-parallel` 以命令行为准）。全部 API 测试本机约 15 秒（M24-1 以前连远程 8–11 分钟）。每个测试的连接池最多 10 个连接（连接用到时才建，一般一两个；`TEST_DATABASE_URL` 里写了 `pool_max_conns` 时以它为准），建库删库的连接池最多 4 个。测试里的 HTTP 请求都走 `testTransport`（连接复用、不走代理）：新建、关闭的连接一多，本机临时端口会用完（macOS 上关掉的连接要占着端口约 30 秒），报 `connect: can't assign requested address`。
- **自动清理**：测试被强杀、超时会留下库和 S3 前缀。每次跑测试时在后台顺带清理：建了超过 6 小时、没人连着的 `doclite_test_<16 位十六进制>` 库（不带 FORCE，有人连着就删不掉），两个测试桶里 `apitest/<日期>/` 下日期早于今天的对象（0 点到 6 点之间只删前天及更早的）。几个 worktree 同时跑也不会删到别人正在用的；当天留下的要等第二天，急着清可以手工删（只删 `doclite_test_<16 位十六进制>` 库和 `apitest/` 下的前缀）。

## 硬性规则（违反就是 bug）

完整版和解释见 `docs/requirements.md` 第 2 节。

1. **file_id 是锚。** `files` 表只有 id，其他模块都通过 file_id 引用文件。
2. **快照只追加。** `file_snapshots` 不 UPDATE、不 DELETE，当前版本就是 `max(version_no)`。**唯一例外**【用户 2026-10-16】：存储迁移（`internal/storage` 的迁移任务）可以改 `storage_profile_id`、`storage_key`、`cover_key` 三列，复制并按 sha256 核对一致后才改，每行写审计。
3. **文件目录只管位置和名字。** 移动、改名只改 `folders` 和 `folder_files`。已封存的文件夹（某个未删除条目的来源、且不在修改中）不能改结构（409 `folder_archived`），重扫照常。
4. **只能整个文件夹归档。** 条目记住来源文件夹（`archive_items.source_folder_id`，一个文件夹只对应一件）；`archive_item_files` 只存 file_id，不存快照。归类这边不能单独挂页、移页、排页序（用户 2026-10-19）。
5. **审核记录审的是哪个快照，但不锁定。**
6. **导出只从归类发起。** 只包含已归类的文件；"只导出审核通过的"由用户每次勾选。
7. **S3 key 按 ID 生成**：`<path_prefix><project_code>/<file_id>/v<no>.<jpg|png|tif|bmp|gif|webp>`，封面 `v<no>.cover.jpg`。
8. **树用 `parent_id` + `path_code`**：每层 5 位数字加一个点，按字节序比较（`COLLATE "C"`），编码由父节点 `last_child_no` 原子分配，不回收。
9. **软删除。** 只写 `deleted_at`；文件的操作写 `file_logs`，其他变更写 `audit_logs`。
10. **权限只到菜单级。** 每个接口声明自己需要的菜单码，中间件统一校验，无权 403；能进哪些项目由项目授权决定，admin 能进所有项目。
11. **server 只在图像接口里处理图片。** 别的地方只读文件头，不解码、不修改；封面由客户端生成，server 只校验。可以解码、检测、处理图片的只有图像接口（`internal/imageapi`，M19-2 起；以后还有识别），图像接口只返回结果，**不改存着的版本**、不存图。例外（M20-2，用户 2026-12-08）：处理流程的后台任务（`internal/imageflow`）调图像接口的 service 按流程生成新版本和封面（`imaging/cover`），经保存修图同一条路存（`review.Service.Edit`）。**修图的正式生成也在服务端**（M30，用户 2026-12-11："参数在客户端调，实际处理在服务端"）：客户端调参数、在缩小图上看预览，保存时把操作列表发给 server（`POST /api/files/{fid}/edit-ops`），由 `internal/imageflow` 调图像接口的 service 生成新版本和封面、经同一条路存。**预览也在服务端**（M31，用户 2026-12-11："客户端只显示、调参数、框选"）：项目里的页 `POST /api/files/{fid}/preview-ops`，本机图片随请求传图（`POST /api/imaging/preview`、`/api/imaging/process`，直接二进制，服务端不存）；客户端只把结果图显示、写到本机文件夹、生成封面。另一个例外（用户决定 2026-10-15）：导出 PDF 时放不进 PDF 的图片由 server 无损转换，只在 `internal/export` 里做。还有一个例外（M27，用户 2026-12-10）：导出双层 PDF 时导出任务调图像接口的 service 识别没认过的页（识别前可以临时转正），结果按内容缓存在 server 本机磁盘（`TMP_DIR/ocr-cache`，上限 `OCR_CACHE_MB`），不改存着的版本；别的时候不识别。
12. **server 不缓存图片。** 工作站用预签名 URL 直连 S3，签名时间按天取整（UTC+8）；本机缓存由客户端负责。
13. **后台任务在 server 进程内运行**，`background_jobs` + `FOR UPDATE SKIP LOCKED` 领取，有导出、存储迁移（M7-2）和按流程处理（`image_flow`，文件夹自动处理，M20-2）。文字识别不另建任务类型，在导出双层 PDF 的任务里做（M27-2）。
14. **大文件流式处理。** 上传边写临时文件边算 sha256，不把请求体读进内存；导出边生成边上传。
15. **命名**：表名英文复数；主键 `id`（UUIDv7）、外键 `单数表名_id`；名称带前缀（`folder_name`）；`status`、`xxx_type`、`xxx_no`、`xxx_at`。
16. **部署按单台服务器、单个 server 进程**（用户决定 2026-10-15）：不为多实例设计；需要互斥的地方可以用进程内的锁，但数据库层面的约束（唯一、外键、行锁顺序）照样要对。

## 工作规则

- **不越出任务范围。** 只做 `docs/roadmap.md` 里当前任务写明的内容。
- **先简单。** 按单台服务器、常见图片格式、主流程来做；requirements 里标了"（可简化：…）"的按简化的做。不要为想象中的极端情况加复杂处理，遇到了写进返回的遗留问题。
- **需要改设计时先停下来问用户，不要自己改。** 包括改表结构、改接口约定（和 requirements 第 8 节、上一版前端的调用方式不一致）、和硬性规则冲突、需要安装软件、需要推送到远端。用户同意后，改表要新增迁移文件并同步 requirements。
- **接口要和上一版一致**：前端是原样复制的，请求和响应的字段、错误码、状态码都要对得上。拿不准时看前端怎么调用（`web/src/api/*.ts`、`web/src/api/types.ts`），再看上一版设计文档对应的章节。
- **完成前必须通过**（各模块在自己的目录下跑）：
  - server：`gofmt -l .` 没有输出、`go vet ./...`、`go test ./internal/...`（单元测试）、改到的模块的 API 测试（`go test -run '<模块>' ./apitest/`）；定版本前（验收）跑完整的 `go test -timeout 60m ./...`（见"测试"）；
  - client 有改动时：`gofmt -l .`、`go vet ./...`、`GOOS=windows go vet ./...`、`go test ./...`；
  - imaging 有改动时：`gofmt -l .`、`go vet ./...`、`GOOS=windows go vet ./...`、`GOOS=linux go vet ./...`、`go test ./...`（用本机的 Go 1.25 跑），引用它的 client、server（M19-2 起，server 另加 `GOOS=linux go build ./...`，上传和导出的测试）也照上面跑一遍；
  - web 有改动时：`npm run build`、`npm test`；
  - 截图脚本只在定版本前跑（见"测试"）。
- **任务完成后**在 `docs/roadmap.md` 里勾选，写下遗留问题和后续任务要知道的事（由总控统一写）。
- **Git**：在 main 分支上工作，每个任务一个 commit，消息以任务编号开头，例如 `M1-1: server 骨架、登录和系统管理`。没有用户要求不要 push。
