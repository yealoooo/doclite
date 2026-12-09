# Doclite

纸质档案数字化系统：扫描上传 → 分配审核 → 审核（驳回重扫）→ 归类挂接 → 导出。服务端 Go（`server/`，只提供 `/api`），网页 Vue 3（`web/`，单独启动），桌面客户端 Wails v3（`client/`）。三个模块代码上互不依赖，只靠 HTTP 接口和壳的桥命令约定（见 `CLAUDE.md` 的"三个模块"）；读图、修图、模型这类纯算法放在共用模块 `imaging/`，server、client 都可以引用它（见[共用模块 imaging](#共用模块-imaging)）。需求见 `docs/requirements.md`，进度见 `docs/roadmap.md`，开发约定见 `CLAUDE.md`。

## 目录

- [本机试用](#本机试用)
- [本机开发](#本机开发)
- [跑测试](#跑测试)
- [跑冒烟脚本](#跑冒烟脚本)
- [桌面客户端](#桌面客户端)
- [共用模块 imaging](#共用模块-imaging)
- [服务端的图像接口（M19-2 起）](#服务端的图像接口m19-2-起)
- [后台任务（导出、存储迁移）](#后台任务导出存储迁移)
- [演示账号](#演示账号)
- [许可证](#许可证)

## 本机试用

**最简单的用法**：`cd server && make run`（编译并运行 server，Ctrl+C 退出）；另开一个终端 `cd client && make run`（编译并运行客户端，服务器地址填 `http://127.0.0.1:9080`）。只编译不运行用 `make build`。下面是分开的写法和说明。

**交付只有客户端**（界面在客户端里，不提供网页服务和浏览器访问）。在这台 Mac 上试就是两样：server（9080，只提供接口，连远程服务器上的 `doclite_dev`，已经有 `npm run seed` 建的演示账号和演示数据，重建见[演示数据和重建开发库](#演示数据和重建开发库)）和客户端。PostgreSQL 在远程服务器上，S3（SeaweedFS）在本机 Docker 里（Docker Desktop 开着就行，见[本机开发](#本机开发)）；`server/.env` 已经配好（不要改里面的 `MASTER_KEY`）。数据库在远程，翻页等操作比本机慢一些。

1. **server**（要在 `server/` 下运行，它读当前目录的 `.env`；启动时自动执行迁移）：

   ```sh
   cd server
   go build -o bin/doclite-server ./cmd/server
   nohup ./bin/doclite-server > tmp/server-9080.log 2>&1 &     # 后台运行，日志在 server/tmp/server-9080.log
   kill $(lsof -tiTCP:9080 -sTCP:LISTEN)                      # 停止
   ```

   server 只提供接口（`http://127.0.0.1:9080/api/health` 能看到版本）。这是开发版，不检查许可证。导出、存储迁移由这个 server 执行；几个 server 连同一个库时只留一个执行，别的设 `JOB_CONCURRENCY=0`（见[后台任务](#后台任务导出存储迁移)）。
2. **客户端**：本地验证不用打包，编译后直接运行（界面编进客户端，所以先把 web 编成产物包；界面没改过就不用重做第一步）：

   ```sh
   cd web && npm ci && npm run release          # web/release/doclite-web-<版本>.tar.gz
   cd ../client && ~/go/bin/wails3 task build    # 编译出 client/bin/Doclite（取 WEB_VERSION 指定版本的产物包嵌进去）
   ./bin/Doclite
   ```

   要 `.app` 时用 `~/go/bin/wails3 package`（产物 `client/bin/Doclite.app`）。第一次启动填服务器地址 **`http://127.0.0.1:9080`**（server 的接口地址）。改了服务器地址会弹系统确认框。关窗口只是缩到托盘（菜单栏图标），托盘里"退出"才真的退出；再次打开会回到已经开着的那个窗口。客户端的设置、会话、上传队列、图片缓存在 `~/Library/Application Support/Doclite/`。

**账号**：`admin` / `admin123456`（系统管理员，什么都能做）；演示账号的密码都是 `demo123456`，常用的有 `demo_scanner`（扫描上传、重扫）、`demo_manager`（审核分配、工作台、导出）、`demo_reviewer`（审核）、`demo_cataloger`（归类），全部见[演示账号](#演示账号)。

**可以拿来试的数据**（`npm run seed` 建的，都在项目 DEMO-A，一共 44 页；DEMO-B 是空项目。会改东西的操作随便试，数据不够了就[重建](#演示数据和重建开发库)）：

| 想试 | 用哪里 |
|---|---|
| 上传 | 文件目录里新建一个文件夹（工具栏"…"菜单），用工具栏右边的"上传"（文件 / 文件夹）；客户端的"扫描上传"页选一个本机目录当热文件夹，往里放 JPEG、PNG、TIFF、BMP、GIF、WebP。样本在 `server/testdata/samples/`（名字里带 `multipage` 的是故意会被拒的多页 TIFF、多帧 GIF、动画 WebP）；同样内容的图在项目里只入库一次 |
| 浏览、看原图 | 「2025 文书档案」下的盒 WS-2025-001（5 个子文件夹 17 页）、盒 WS-2025-002（3 个子文件夹、「附件（含下级）」和盒里直接放的「盒内目录.png」，19 页）：合成的 A4 扫描页，「2025年第一季度办公会议纪要」第 4 页 DPI 不足，「差旅费报销管理办法」第 2 页没有封面。「格式样本」：JPEG（彩色、灰度、EXIF 方向 6）、PNG（1 位、带透明）、TIFF（G4、LZW、无压缩）各一张，没有封面 |
| 审核分配 | demo_manager → 审核分配：盒 002 和「格式样本」共 27 页待分配；工具栏右边"分配给…"点开名单，点一个人就分配（没选文件 = 整个文件夹，先确认） |
| 审核 | demo_reviewer → 审核：盒 001 还有 5 页待审（「2025年第一季度办公会议纪要」2 页、「关于申请购置档案密集架的请示」3 页）；中间是大图，图下面"驳回 / 通过"，最下面一排缩略图，工具栏的文件夹下拉缩小范围；键盘 A 通过、R 驳回、E 原地修图 |
| 重扫 | demo_scanner → 扫描上传，工具栏中间切到"待重扫"，有 2 页：「办公室2024年度工作总结/IMG_0003」（模糊；所在文件夹已归档封存，重扫照常）、「2025年第一季度办公会议纪要/IMG_0002」（歪斜）。每行有"修图"和"上传重扫件"，重扫件要选一张内容不同的图；重扫后回到 demo_reviewer，C 对比上一轮 |
| 归档 | demo_cataloger → 归类：左边文件目录，右边归档目录（两边上面各一棵常驻的树，可拖动高度、一键收起，下面是选中节点的内容），中间"归档"按钮；归类树 Z001 文书档案 › WS 文书 › 2025 › 永久、30 年 › 办公室、财务科。永久 › 办公室已有 3 件（盒 001 的前 3 个子文件夹，已封存）：0001 已锁定，0002 有 1 页驳回（锁不了），0003 可以锁定。盒 001 剩下的 2 个子文件夹、盒 002 还没归档：把盒 002 拖到"财务科"上看归档预览（「附件（含下级）」被跳过，「盒内目录.png」提示不会归档）。解除封存 → 在文件目录里改 → 重新归档、撤销归档、移到别的节点都可以拿这几件试。著录项"责任者"必填（锁定时查） |
| 工作台 | demo_manager → 工作台：一行五个数（44 页；审核通过 10；已归档 3 件 9 页；已锁定 1 / 3 件；可导出 1 件 3 页），下面按文件夹逐层展开，盒 001 下归档了的 3 个文件夹写档号 |
| 导出 | demo_manager → 导出 →"新建导出"，或在归类页「办公室」节点的"…"、右键菜单里点"导出…"：0001 就绪，0002、0003 不就绪（没锁定、有页驳回）；客户端里的下载交给系统浏览器 |
| 权限 | demo_noproject 没有能进的项目；demo_useradmin 只能管用户和角色；demo_disabled 登录不了；demo_scanner 打开封存的文件夹只看到"联系归类员" |
| 存储配置 | admin → 系统管理 → 存储配置：新库只有默认存储（不再造存储迁移的演示） |
| 审计日志、许可证 | admin → 系统管理 → 审计日志（筛选、展开看前后差异）；许可证页在开发版只显示 install_id，不能导入 |

## 本机开发

需要 Go 1.25（server 用；client 要 Go 1.26，由 `client/go.mod` 的 `toolchain go1.26.10` 在 `GOTOOLCHAIN=auto` 下自动下载，见[桌面客户端](#桌面客户端)）、Node 23 / npm 11、Docker Desktop。**数据库在远程**：用户的一台公网云服务器上的 PostgreSQL 18.6；**S3 在本机 Docker**：SeaweedFS 4.48（2026-10-16 起；详细约定见 `CLAUDE.md` 的"开发环境"）。

**S3**（第一次、或者 Docker Desktop 没开时）：

```sh
docker compose -f server/dev/compose.yml up -d     # 127.0.0.1:8333，密钥 doclite-dev / doclite-dev-secret
```

第一次启动后建桶 `doclite`、`doclite-migrate-test`（用任何 S3 工具，或 `docker compose -f server/dev/compose.yml exec s3 sh -c "echo 's3.bucket.create -name doclite' | weed shell"`）。数据在 Docker 数据卷 `doclite-dev_s3data`，删卷就清空。

**`server/.env`**：server 和 API 测试的连接参数都在这里——`DATABASE_URL`（库 `doclite_dev`）、`S3_*`（桶 `doclite`）、`MASTER_KEY`，测试用的 `TEST_DATABASE_URL`（本机 Docker 里的测试库，见下）、`TEST_S3_*`。远程服务器的连接参数另有一份 `server/.env.remote`。两个文件都**不提交、不要打印**（里面有数据库超级管理员的密码和 S3 密钥）；新的 worktree 从主工作区拷一份 `server/.env`。`MASTER_KEY` 不要改（存储配置的密钥用它加密，换了就解不开）。环境变量优先于 `.env`。

用远程环境时要注意：

- 数据库账号是超级管理员。**同一个实例上有用户自己的业务库（castoon、castoon_v2 等），绝对不能碰**；只动 `doclite_` 开头的库，不改服务器设置。
- `max_connections=100`，平时已用约 10 个：自己的 server（`DATABASE_URL` 的 `pool_max_conns`）加上同时跑的测试不要占满。
- 到数据库往返约 43 ms：接口比本机慢；图片、导出物在本机 S3，不受服务器带宽影响。
- 本机开着 Clash Verge（TUN 模式，`http_proxy=http://127.0.0.1:7897`）：Go 程序访问 S3 要直连，不要走 `http_proxy`。

**换一套自己的环境**（例如另一台机器、自己的 PostgreSQL 和 S3）：PostgreSQL 要一个能建库的账号（API 测试要克隆库，所以要 `CREATEDB`；迁移里的 `pg_trgm` 是可信扩展，库的属主就能建）和两个库 `doclite_dev`、`doclite_test`；S3 建好桶 `doclite`、`doclite-migrate-test`。`server/.env` 从 `server/.env.example` 复制（每一项的说明都在模板里），要改的：

- `DATABASE_URL`、`TEST_DATABASE_URL`；
- `MASTER_KEY`：`openssl rand -base64 32` 生成一次，**之后不要改**；
- `INIT_ADMIN_USERNAME`、`INIT_ADMIN_PASSWORD`：库里一个用户都没有时用它们建管理员；
- `S3_*`：库里一条存储配置都没有时用它们登记默认存储；`TEST_S3_*` 是测试用的（可以和 `S3_*` 同一个桶，测试只用 `apitest/` 前缀）。

### 演示数据和重建开发库

**演示数据**（`web/scripts/seed.mjs`，M9-3）：在刚迁移好的空库上一次建好演示账号（含全部项目授权）、DEMO-A、DEMO-B 和 DEMO-A 里约 40 页的文件、审核、归类树、归档的条目（内容见上面的"可以拿来试的数据"和[演示账号](#演示账号)）。只调接口，`--base` 是 server 本身或 web 的入口；已有的跳过，可以重跑；连远程库约 2 分钟。

```sh
cd web && INIT_ADMIN_PASSWORD=<管理员密码> npm run seed -- --base http://127.0.0.1:9080
```

手工试功能要一个多少页都行的文件夹时用 `seed:files`（合成的扫描页，带封面，路径不存在就逐层建，可以重跑；参数见 `web/scripts/seed-files.mjs` 开头）：`npm run seed:files -- --base http://127.0.0.1:9080 --user demo_scanner:demo123456 --project DEMO-A --folder "试 分配" --count 12`。

**重建开发库**（旧数据不要了的时候；只动 `doclite_dev`）：

1. 停掉连着 `doclite_dev` 的 server（9080）；
2. 用超级管理员连 `postgres` 库（连接参数在 `server/.env.remote`，不要打印），删库重建：`DROP DATABASE doclite_dev WITH (FORCE);`、`CREATE DATABASE doclite_dev;`；
3. 启动 server（自动执行迁移、按 `S3_*` 登记默认存储）。`server/.env` 里没写初始管理员，第一次启动要带上：`INIT_ADMIN_USERNAME=admin INIT_ADMIN_PASSWORD=admin123456 ./bin/doclite-server`（库里有用户之后就不用了）；
4. `cd web && INIT_ADMIN_PASSWORD=admin123456 npm run seed`。

S3 桶里旧库留下的对象没人引用（key 按 file_id 生成，不会撞），不清也不影响。

**分别启动 server 和 web**（三个模块各自独立，见 `CLAUDE.md` 的"三个模块"）：

```sh
cd server && go run ./cmd/server           # 在 server/ 下运行，读当前目录的 .env；启动时自动执行迁移；只提供 /api（LISTEN_ADDR，默认 9080）
cd web && npm ci && npm run dev            # 另一个终端；浏览器打开 http://127.0.0.1:5173
```

- server 只提供 `/api`，`/api` 以外的路径一律 JSON 404，不托管网页。
- web 用 vite 单独启动：`npm run dev`（5173，热更新）或 `npm run build && npm run preview`（4173，构建产物）。两种都把 `/api`（包括实时推送）代理给 `DOCLITE_SERVER`（默认 `http://127.0.0.1:9080`）；端口、监听地址用 vite 的参数：`DOCLITE_SERVER=http://127.0.0.1:29080 npm run preview -- --port 24173 --strictPort`（默认只监听 127.0.0.1，`--host` 监听所有地址）。
- 交付不提供网页服务：web 只是界面的源码，编成产物包嵌进客户端；vite（dev、preview）只在改界面、跑冒烟脚本时用。
- 端口约定：自己的 server 用 9080；并行的子任务用 29080–29082（server）和 24173–24175（vite preview），互不干扰。
- 同一个库上开多个 server 时，只有一个执行导出（见[后台任务](#后台任务导出存储迁移)）；多个 server 的 `TMP_DIR` 要分开（启动时会清空 `TMP_DIR/uploads`）。

## 跑测试

API 测试连本机 Docker 里的测试库（`server/dev/compose.yml` 的 `test-pg`，`docker compose -f server/dev/compose.yml up -d` 一起起来）和本机 S3，全部跑一遍约 6 秒（M24-4，2026-12-09；连远程时要 8–11 分钟），server 完整的 `go test ./...` 约 15 秒（最慢的是 `internal/imageapi` 的修图、模型测试，约 10 秒）。改了 server 跑改到的模块，定版本前跑完整的（见 CLAUDE.md"测试"）。每个 Go 模块在自己的目录下跑（没有 Go 工作区，server、client、imaging 各自独立）：

```sh
cd server && gofmt -l . && go vet ./... && go test ./internal/...   # 格式、vet、单元测试（不连远程，几秒）
cd server && go test -run 'Review|Rescan' ./apitest/               # 改到的模块的 API 测试（写法见下面）
cd server && go test -timeout 60m ./...                            # 定版本前：全部（API 测试 83 个 + 单元测试）
cd client && gofmt -l . && go vet ./... && GOOS=windows go vet ./... && go test ./...   # 客户端的纯逻辑（Mac 上要 cgo，Wails 需要）
cd imaging && gofmt -l . && go vet ./... && GOOS=windows go vet ./... && GOOS=linux go vet ./... && go test ./...   # 共用模块（本机的 Go 1.25）
cd web && npm run build && npm test                                # vue-tsc 类型检查 + 构建；单元测试（Vitest，src/**/*.test.ts）
```

**各模块的 API 测试**（`-run` 按测试名的一部分匹配，可以用 `|` 连起来跑几个模块；只跑一个测试写全名加 `$`，例如 `-run 'TestUpload$'`）：

- 登录、会话、迁移、访问控制：`go test -run 'Login|Session|TestAccessControl|TestInitialAdmin|TestMigrations|TestBuiltinRoleMenus|TestClientDisconnect' ./apitest/`。每个接口要哪个菜单（"路由 → 菜单码"对照表）、客户端版本检查、未知路径的 404/405、Cookie 的属性都是单元测试：`go test ./internal/app/ ./internal/auth/ ./internal/platform/httpx/`；加接口、改权限时同步改 `internal/app/routes_test.go` 的对照表
- 用户、角色：`go test -run 'User|Role|TestPrivilegeEscalation' ./apitest/`
- 项目（含实时推送）：`go test -run 'Project' ./apitest/`
- 存储配置：`go test -run 'TestStorage(CRUD|StatusRules|Connection|Usage)|TestPresign' ./apitest/`
- 存储迁移：`go test -run 'StorageMigrate' ./apitest/`
- 文件目录、上传：`go test -run 'Folder|Upload' ./apitest/`
- 审核（分配、审核、重扫）：`go test -run 'Review|Rescan' ./apitest/`
- 修图、恢复旧版本：`go test -run 'Image' ./apitest/`
- 处理流程（M20-1；M20-2 文件夹自动处理）：`go test -run 'ImageFlow' ./apitest/`
- 服务端图像接口（能力查询、检测、处理）：请求、响应、错误在 `internal/imageapi` 里用 httptest 测（不连库，登录的用户由测试的 Gate 给）：`go test ./internal/imageapi/`；API 测试只留走真实鉴权的一条 `go test -run 'TestImagingThroughAuth' ./apitest/`。要版面模型的 `TestImagingSeals`、`TestImagingProcessSeals` 从环境变量 `LAYOUT_MODEL_PATH` 找模型（不在仓库里，见 `server/models/README.md`），没设或文件不在就跳过，其余的不要模型、总要跑：`LAYOUT_MODEL_PATH=$PWD/models/PP-DocLayoutV3.onnx go test ./internal/imageapi/`（在 `server/` 下；worktree 里没有模型文件，写主目录 `server/models/` 的绝对路径）。`imaging/layout` 的单元测试同样读 `LAYOUT_MODEL_PATH`
- 归类（分类、条目、档号、挂接、看板）：`go test -run 'Catalog|ArchiveNo|TestItem' ./apitest/`
- 导出：`go test -run 'Export' ./apitest/`
- 许可证：`go test -run 'License' ./apitest/`
- 审计日志：`go test -run 'Audit' ./apitest/`

`go test -list '.*' ./apitest/` 列出全部测试名（不连远程）。

- 读图片文件头的 `imagehdr` 只有一份（`imaging/imagehdr`，server、client 都用；M19-2 删了 server 的副本），改了跑 `cd imaging && go test ./imagehdr/`，再跑 server 的上传 API 测试（`-run 'Upload'`）和导出的 `TestUploadCheckMatchesExport`；罕见编码的夹具 `imaging/imagehdr/testdata/encoding` 重新生成后复制到 `server/testdata/encoding`（导出测试和上传的 API 测试读它），`client/internal/upload/testdata/encoding` 是其中几个的副本。上传是否拒收以 server 为准。测试样本各带各的：`server/testdata/samples`、`imaging/testdata/samples`、`client/testdata/samples`（完整副本）、`web/scripts/samples`（seed 要的几个）。
- **API 测试**（`server/apitest/`）连真实的 PostgreSQL 和 S3，启动时读 `server/.env`（已经设了的环境变量优先）。连接参数：`TEST_DATABASE_URL`（只拿它建库删库）、`TEST_S3_ENDPOINT`、`TEST_S3_ACCESS_KEY`、`TEST_S3_SECRET_KEY`、`TEST_S3_BUCKET`，存储迁移的第二个桶 `TEST_S3_BUCKET2`（默认 `doclite-migrate-test`，不存在时测试自己建）。连不上 S3 时测试直接报错。`TEST_LOG=1` 打出 server 日志。
- **写法**：长场景用 `env.Step(t, "步骤名", func(t *testing.T) {…})` 分步（失败时报哪一步，后面的步骤跳过）；等后台任务、锁、事件之类异步的结果用 `eventually(t, 超时, 条件)`，不要固定 sleep；接口或日志能看到的事实（审计 `env.audits`/`auditDetail`、文件日志 `fileLogs`）经接口查，不直接查表。
- **隔离**：第一次运行时建模板库 `doclite_test_tpl_<迁移哈希>`，每个测试从它克隆一个库（`doclite_test_<建库时间><随机>`）、用自己的 S3 前缀（`apitest/<日期>/<测试名>-<随机>/`），结束时删掉。几个 worktree 同时跑互不影响。
- **同时跑几个**：没给 `-parallel` 时同时跑 `TEST_PARALLEL` 个（不设时测试库在本机为 CPU 核数，在远程为 4），给了 `-parallel` 以命令行为准。每个测试的连接池最多 10 个连接（用到时才建），建库删库的最多 4 个。
- **自动清理**：测试被强杀、超时会留下库和 S3 对象。每次跑测试时在后台顺带清理：建了超过 6 小时、没人连着的 `doclite_test_<16 位十六进制>` 库；两个测试桶里 `apitest/<日期>/` 下日期早于今天的对象（0 点到 6 点之间只删前天及更早的，跨零点还在跑的测试不受影响）。当天留下的等第二天再清；急着清就手工删，**只删这两种**。
- **客户端上传的集成测试**（要一个在跑的 server）：`cd client && DOCLITE_IT_SERVER=http://127.0.0.1:9080 DOCLITE_IT_USERNAME=… DOCLITE_IT_PASSWORD=… DOCLITE_IT_PROJECT=DEMO-A go test ./internal/upload/ -run Integration`。
- **性能抽测**（默认不跑，`//go:build perf`；**连远程时不要跑**：数字没有意义，还会往库里造 10 万行）：用 SQL 造 10 万文件（6 万页挂在 2400 件里），测审核读接口、看板、`catalog-placements`、2000 件 / 5 万页的导出预检、建任务、交付后变更，打印每个接口的中位数和最慢，超过 requirements 1.4 的目标就失败。在本机或正式硬件上的库跑：

  ```sh
  cd server && go test -tags perf -run TestPerf -v -timeout 20m ./apitest/
  ```

## 跑冒烟脚本

`web/scripts/shots/` 下 5 个端到端冒烟脚本，**只在定版本前跑**（CLAUDE.md"测试"；界面逻辑由 `npm test` 的单元测试管）。用本机的 Chrome（puppeteer-core，不下载浏览器；找不到时设 `CHROME_PATH`）无头操作页面，只测整套跑起来才测得了的东西：

| 脚本 | 主流程 |
|---|---|
| `review` | 负责人按文件夹分配、改派 → 审核员在壳里只用键盘审（通过、驳回）→ 扫描员在"待重扫"里重扫 → 审核台不刷新收到推送 → 第 2 轮对比 v1 → v2 后通过 |
| `scan` | 壳里的扫描上传：热文件夹选目标时新建文件夹、开始监听，上传队列（进度、已入库、失败重试），传上去的页在文件目录里 |
| `viewer` | 看原图：G4 TIFF 真的切块、100% 只取看得到的块、"下一个"；版本历史：并排对比按换算联动，客户端算差异 |
| `image-edit` | 修图：自动纠斜 + 去黑边，完成后 server 上出 v2；清理背景（预置流程）一次记下几步，处理记录对得上 |
| `export` | 归类页把整个文件夹拖进归类节点归档 → 导出页预检、导出（后台任务）→ 下载的 zip 取得到 |

```sh
cd web && npm run smoke                       # 搭好整套、跑 5 个、拆掉（约 25 秒，Go 和 vite 编译有缓存时）
cd web && npm run smoke -- --only review,scan # 只跑这几个
cd web && npm run smoke -- --keep             # 跑完不拆，打印各个地址和拆的命令（调脚本时用）
cd web && npm run smoke -- --base http://127.0.0.1:24183 --only viewer   # 用已经在跑的一套（--keep 留下的），不搭不拆
```

- 只要 Docker 开着（`server/dev/compose.yml` 的 `test-pg` 和 `s3`）。`npm run smoke`（`web/scripts/smoke.mjs`）自己做：在 test-pg 上建库 `doclite_smoke_<随机>`；编译 worktree 的 server、`client/cmd/devshell` 和 web；server 在 29080（读 `server/.env`，库、`TMP_DIR`、`S3_PATH_PREFIX=smoke-<随机>/`、`JOB_CONCURRENCY=1`、初始管理员、版面模型由环境变量覆盖），`npm run seed`，vite preview 在 24173，devshell 在 24183；依次跑脚本；最后（失败、Ctrl-C 也）停进程、删库、删 S3 前缀、删临时目录。只动它自己建的库和前缀。
- 端口、临时目录可以改：`SMOKE_SERVER_PORT`、`SMOKE_WEB_PORT`、`SMOKE_SHELL_PORT`、`SMOKE_TMP`；`--out <目录>` 把截图留下（默认随临时目录删掉）。失败的脚本给每个开着的页面截一张 `<脚本>-failed-<n>.png`，各进程的日志在临时目录的 `logs/`（`--keep` 时留着）。
- `--base` 要指向 devshell（`/api` 经它转给 vite 再转给 server）：壳模式的页面用 `http://wails.localhost:<端口>` 打开（`lib/client.ts` 的 `isShell()` 认这个地址），Wails 的桥在页面里模拟（`scripts/lib/wails-mock.mjs`），修图和版本对比的命令经 devshell 的 `POST /__devshell/invoke` 跑客户端的真实现，取图、切块是 devshell 里客户端的 Go 代码。管理员的密码用 `INIT_ADMIN_PASSWORD`（默认 `change-me-now`，和 `npm run smoke` 建的库一致），演示账号 `demo123456`（`DEMO_PASSWORD`）。
- 写法：公共的助手只有 `scripts/lib/harness.mjs` 一份（断言、等条件、接口客户端、上传、登录、等提示，脚本的上下文 `t`）；选元素用 `data-testid` 和 `data-*` 状态，不用固定的 sleep；非比文字不可时从源码常量取（没有别的 import 的 `.ts`，Node 能直接 import，例如 `review` 用 `src/lib/reject-reasons.ts`）。每个脚本自己建带时间戳的文件夹，结束时删掉（在已有的一套上跑也不留东西）。

## 桌面客户端

Wails v3.1.0（锁死这个版本；命令行工具 `wails3`，`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`）。client 要 Go 1.26：`client/go.mod` 写了 `go 1.26.0`、`toolchain go1.26.10`，本机的 Go 是 1.25 时 `go`、`wails3` 在 `client/` 下自动下载并切换到 1.26.10（`GOTOOLCHAIN=auto`，默认就是；设了 `GOTOOLCHAIN=local` 会编译不了），不用升级本机的 Go，server、imaging 照旧用 Go 1.25。客户端引用共用模块 `imaging`（`replace doclite/imaging => ../imaging`），编译时 `imaging/` 要在 `client/` 旁边。目前只有 Mac 的构建；Windows 的构建和安装包在 M8（打包交付）做。

**界面随客户端打包，版本跟客户端走**（M7-6，参照 Element：网页版和桌面版共用界面，桌面版打包指定版本的网页产物）。客户端不依赖 web 的源码，只要 web 的产物包：

```sh
cd web && npm run release        # 构建并打包：web/release/doclite-web-<package.json 的版本>.tar.gz（manifest.json + dist/）
cd client && wails3 package      # 打包成 client/bin/Doclite.app（ad-hoc 签名）
```

- `client/WEB_VERSION` 记要嵌入的 web 版本。打包（`wails3 build`、`wails3 package`）前的 frontend 任务（`client/cmd/webartifact`）按 `DOCLITE_WEB_ARTIFACT`（产物包的路径）取，没给就找 `../web/release/doclite-web-<WEB_VERSION>.tar.gz`；核对包里清单的版本和 `WEB_VERSION` 一致后解到 `client/frontend/`（不提交），再 embed 进可执行文件。找不到产物包或版本不对时构建失败并说明怎么办。别处构建好的产物包：`DOCLITE_WEB_ARTIFACT=/path/doclite-web-0.1.0.tar.gz wails3 package`（不需要 `web/` 目录）。以后拆仓库，改成从发布地址下载这个包；
- 升级界面：改 `web/package.json` 的版本、`npm run release`，改 `client/WEB_VERSION`，重新打包客户端。客户端的版本号在 `client/VERSION`（`X-Client-Version`，server 的 `MIN_CLIENT_VERSION` 和它比），设置页的"关于"里同时显示客户端版本和界面版本；
- 客户端里的"服务器地址"是 **server 的接口地址**（本机 `http://127.0.0.1:9080`；交付时是服务器的 IP 和端口），客户端只访问 `/api`（探测只要 `GET /api/health` 通），不依赖网页服务（交付不提供网页服务）。开发时也可以填 vite 的地址（5173），vite 会把 `/api` 转给 server。已经配置过地址、再改成别的地址时，客户端弹系统确认框；
- 连接服务器、连不上、需要升级几页是客户端自带的（`client/internal/shellpages`）；
- **设置页**（M7-11，侧栏用户区的"设置"、托盘菜单的"设置…"）：服务器地址和连接状态、服务端版本、修改服务器地址；当前账号和退出登录；本机存储（数据目录、本机图片缓存、上传队列、日志目录，目录可以在访达或资源管理器中打开）；热文件夹的状态；版本、运行环境和"复制诊断信息"。侧栏可以收起（顶部的按钮或 ⌘B / Ctrl+B，按本机记住）；
- 界面和客户端之间的约定（桥的命令、事件、能力、白名单、地址、信任边界）只有一份：[`client/BRIDGE.md`](client/BRIDGE.md)。

**开发时**：界面热更新用开发构建接 vite（只在开发构建里；正式构建只用嵌入的产物）：

```sh
cd web && DOCLITE_SERVER=http://127.0.0.1:9080 npm run dev          # http://127.0.0.1:5173
cd client && wails3 task build:dev                                  # 开发版：有产物包就嵌入，没有也能编译
FRONTEND_DEVSERVER_URL=http://127.0.0.1:5173 bin/Doclite            # 界面由 vite 给（热更新），Safari 能开网页检查器
```

客户端的服务器地址照样填（vite 的 5173 或 server 的 9080 都行）。不想动自己的设置时加 `DOCLITE_DATA_DIR=<临时目录>`。

**自检 `--smoke`**（参数从环境变量读；结果是标准输出的一行 JSON；退出码 0 成功、1 失败、2 连不上、3 需要升级）：

```sh
DOCLITE_SMOKE_SERVER=http://127.0.0.1:9080 DOCLITE_SMOKE_USERNAME=demo_scanner DOCLITE_SMOKE_PASSWORD=demo123456 \
DOCLITE_BACKGROUND=1 client/bin/Doclite.app/Contents/MacOS/Doclite --smoke
```

自检先查推理库（M18-1）：`models` 推理库能解出、加载，方向模型、文字检测模型（M18-2）能跑出结果，文字增强（M18-4b）在一张合成的小图上能生成（失败只记下，后面照常跑）。然后分三段：① 客户端自带的页面（壳操作 `/shell/`）：`shell_page` 还没配置地址时出现连接页、填连不上的地址提示连不上且不保存；`shell_unreachable` 配置成连不上的地址时出现"连不上"页、重试、改地址；`shell_connect` 填 `DOCLITE_SMOKE_SERVER` 进到嵌入的界面。② 界面里的各步（probe、login……csp，同以前；M7-11 加了 `settings_page`：打开设置页，核对连接状态、本机目录，`open_local_dir` 只认 data、logs、cache，自检里不打开文件管理器）。③ 换地址：`shell_edit` 界面跳到客户端的修改地址页；`change_server` 换到壳另起的一个转发到 `DOCLITE_SMOKE_SERVER` 的地址，会话清空，接口请求走新地址（自检里不弹确认框）。

| 变量 | 说明 |
|---|---|
| `DOCLITE_SMOKE_SERVER`、`DOCLITE_SMOKE_USERNAME`、`DOCLITE_SMOKE_PASSWORD` | 服务器地址（web 的入口或 server 本身）和账号（账号至少能进一个项目） |
| `DOCLITE_SMOKE_TIMEOUT_SECS` | 整个自检的时限，默认 120（加上 pages 和主流程要 300 以上） |
| `DOCLITE_SMOKE_PAGES=1` | 另外逐个打开菜单里的页面 |
| `DOCLITE_SMOKE_RESCAN_PATH`、`_FILE_ID`、`_PROJECT`、`_EXPECT` | 设了 PATH 才跑 rescan 一步：用这个本机文件重扫（不设 FILE_ID 取待重扫列表第一个；EXPECT 是 `done` 或 `incomplete`）。重扫件的内容在项目里不能重复（可以用 `sips -s formatOptions 63 <样本>.jpg --out <新文件>.jpg` 重新压缩一张）。演示数据里有 2 页待重扫，每跑一次 `done` 用掉一页 |
| `DOCLITE_SMOKE_CACHE` | img_cache、tiles 两步：`cold`（默认，先清空自检的缓存，要求全部下载、现切）或 `warm`（要求全部命中；先跑一次 cold） |
| `DOCLITE_SMOKE_IMG_PROJECT`、`_IMG_FOLDER`、`_IMG_COUNT` | img_cache 一步取哪个项目、文件夹（从项目根起，`/` 分隔）的前几个文件（默认从根起按层找第一个有封面的文件夹、8 个；演示数据里是「盒 WS-2025-002」的那 1 页散页，要多几张可以指定 `2025 文书档案/盒 WS-2025-001/办公室2024年度工作总结`） |
| `DOCLITE_SMOKE_TILES_PROJECT`、`_TILES_FOLDER`、`_TILES_FILES` | tiles、viewer 两步：默认找文件名含 g4、lzw 的 TIFF；`_TILES_FILES` 指定文件夹里的几个文件（逗号分隔，第一个给 viewer 看，含 JPEG 压缩 TIFF 的列表见 roadmap M6-3b） |
| `DOCLITE_SMOKE_FLOW_SAMPLES` | 设了才跑主流程五步（M6-4）：本机样本文件夹（单页 JPEG、PNG、TIFF、BMP、GIF、WebP，按文件名取前 2 × COUNT 个）。壳复制一份、每个文件写进本次独有的注释（内容不重复）：壳里上传（`pick_and_enqueue_upload` 用复制的文件夹代替系统对话框）→ 热文件夹（`hotfolder_pick_dir` 用准备好的空文件夹，壳再往里放文件）→ 分给自己、在查看器里看原图、逐页通过 → 把这两个文件夹整个归档、锁定 → 导出，下载地址经 `open_external` 交给壳（自检里不打开系统浏览器），壳用 HTTP 下载核对 zip。账号要有扫描、审核分配、审核、归类、导出菜单（admin）；server 要在执行导出。每次在项目里留下一个「<FOLDER>/自检 <时间>」文件夹和两件锁定的条目 |
| `DOCLITE_SMOKE_FLOW_PROJECT`、`_FOLDER`、`_COUNT`、`_FORMAT` | 主流程的项目（默认第一个能进的）、上级文件夹（默认「客户端自检」）、两种上传各几个（默认 3）、导出格式（`pdf` 默认或 `images`）。归类节点按档号模板用到的层级找或建：全宗 `ZJ`「客户端自检」/ `WS` / `2026` / `Y` / `ZJ` |

其他环境变量：`DOCLITE_DATA_DIR` 换数据目录（默认 `~/Library/Application Support/Doclite/`、`%LOCALAPPDATA%\Doclite\`；自检用其中的 `smoke/`）；`DOCLITE_BACKGROUND=1` 不抢焦点（开发、测试用）；`DOCLITE_LOG_LEVEL=debug`；`DOCLITE_LOG_STDERR=1` 日志同时写到标准错误。删掉数据目录里的 `upload-queue.db` 就是重置上传队列。

## 共用模块 imaging

`imaging/`（Go 模块 `doclite/imaging`，M19-1）是纯库，图进、图或数据出：读图片文件头（`imagehdr`）、解码（`imgdecode`）、内存预算（`membudget`）、修图引擎（`imageedit`）、操作列表合成和按操作列表从原图生成（`imageops`；后者是服务端处理接口用的，M19-5）、推理层（`infer`，连嵌入的推理库）、修图用的模型（`docmodel`，连模型文件）、服务端的版面模型（`layout`，M19-2：找印章；只有 server 引用，模型文件不在仓库里，见 `server/models/README.md`）。不管 HTTP、会话、数据库、存储、读配置。client、server 都引用它（`go.mod`：`require doclite/imaging v0.0.0` 加 `replace doclite/imaging => ../imaging`，所以编译时 `imaging/` 要在 `client/`、`server/` 旁边，Docker 构建 server 时也要带上它）；server 和 client 之间仍互不引用。没有 Go 工作区，在 `imaging/` 下单独编译、测试：

```sh
cd imaging && go build ./... && go test ./...
cd imaging && gofmt -l . && go vet ./... && GOOS=windows go vet ./... && GOOS=linux go vet ./...
```

- `imaging/go.mod` 写 `go 1.25.0`（server 是 1.25），在 `imaging/` 下用本机的 Go 1.25 跑（没有 `toolchain` 行，不会切到 1.26）。依赖锁在支持 Go 1.25 的版本（purego v0.11.1、`golang.org/x/image` v0.44.0、`golang.org/x/sys` v0.47.0）；server、client 编译时按 MVS 用各自 `go.mod` 里更高的版本：`golang.org/x/image` 两边都是 v0.45.0（M19-5 对齐，同样的图解出来一样），x/sys 只有 Windows 的推理库加载用（client v0.48.0，要 Go 1.26；server 不编进去，仍是 v0.47.0）。
- 没有全局状态：模型、内存预算、像素上限由调用方建 `imageedit.Env`（`imageedit.NewEnv`）传进去，内存预算是 `membudget.New(上限)`。客户端在 `client/internal/editenv` 建进程级的一份（预算 1.5 GiB，封面、切块、修图共用；装着 `docmodel` 的模型），测试各建各的。推理库一个进程只能加载一次（`infer.Open`）。
- 引擎给人看的话是中性的（不写"本机""客户端"），超过内存预算的 `too_large` 带上宽高、要的和上限；客户端按错误码换成自己一直用的说法（`editenv.Message`）。
- 测试样本带自己的一份（`imaging/testdata/samples`，`server/testdata/samples` 的完整副本），不读别的模块的目录。推理库、模型文件的来源和校验值见 `imaging/infer/lib/README.md`、`imaging/docmodel/models/README.md`、`server/models/README.md`（版面模型）。`imaging/layout` 要模型的测试从环境变量找：`cd imaging && LAYOUT_MODEL_PATH=../server/models/PP-DocLayoutV3.onnx go test ./layout/`（没设时跳过）。
- 推理库嵌了 macOS arm64、Windows x64、Linux x64（服务端的 Docker）三份，Go 只编进目标平台那一份。

## 服务端的图像接口（M19-2 起）

server 的 `internal/imageapi` 是检测、处理两套图像接口共用的 service 和接口（能力查询 `GET /api/imaging/capabilities`、检测 `POST /api/imaging/detect` 是 M19-4 加的，处理 `POST /api/imaging/process`（按操作列表从原图生成，返回图和新的参数）是 M19-5 加的；约定见 requirements 5.14，设计见 docs/design-models-ocr.md 第 5 节）。启动时在后台加载推理库、修图用的模型（和客户端同一组）和版面模型（找印章）；加载不了只记日志（`图像接口：…`），那一项不可用，server 照常启动、别的功能不受影响。配置（`server/.env.example` 里有说明）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `RUNTIME_DIR` | `TMP_DIR/runtime` | 推理库第一次用时解到这里（约 35 MB；启动时不清它） |
| `LAYOUT_MODEL_PATH` | `models/PP-DocLayoutV3.onnx`（相对运行目录） | 版面模型（约 130 MB，**不在仓库里**，按 `server/models/README.md` 下载放到 `server/models/`）。不在或校验值不对时印章检测不可用 |
| `IMAGING_CONCURRENCY` | CPU 核数的一半（至少 1） | 同时处理几张，排不上的回 503 busy |
| `IMAGING_MEMORY_MB` | 1536 | 处理图片的内存预算，预留不到回 503 busy；另有常驻的模型约 0.5 GB、版面模型跑一次约 0.5 GB（一次只跑一个） |

像素上限同上传（`MAX_IMAGE_PIXELS`）。Linux 上推理库要 glibc 2.28 以上，server 本身也是动态链接的（引用了 purego），Docker 基础镜像要用 glibc 的（M8 验证）。

## 后台任务（导出、存储迁移）

导出在 server 进程里执行（`background_jobs` 表排队）。配置（都在 `server/.env.example` 里有说明）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `JOB_CONCURRENCY` | 2 | 同时执行几个导出（0–16）。**0 表示这个进程不执行导出、也不做到期清理** |
| `TMP_DIR` | 系统临时目录下的 `doclite` | 导出在 `TMP_DIR/exports/` 下生成 PDF，要放得下最大一件原图 × 1.2 |

心跳每 10 秒（顺便查取消）；可重试的失败第一次重试前等 30 秒，之后每次 × 4，最多 1 小时，一共最多执行 3 次；导出物到期清理每 10 分钟一次（保留天数在项目设置 `export.retention_days`，默认 7）。

**一个库只能有一个 server 进程执行后台任务**（单服务器版，requirements 5.11 的"可简化"：不做多实例的锁和回收）：执行器启动时把库里 running 的任务都当作上次中断的放回队列。部署时只有一个 server 进程；开发时几个 server 共用 `doclite_dev`，只留一个执行，别的设 `JOB_CONCURRENCY=0`（否则后启动的会把先启动的正在执行的导出放回队列，重新执行一次）。

**存储迁移**（M7-2，系统管理 → 存储配置 →"迁移到…"）也是后台任务（`job_type = storage_migrate`），和导出共用上面的执行器、并发数和重试（迁移最多执行 5 次，排队时导出先领）。**整个系统同一时间只有一个迁移在排队或执行**；它执行期间占一个执行槽，导出的并发从 2 降到 1（`JOB_CONCURRENCY=1` 时迁移期间导出要等它完成）。一个对象读写存储暂时失败时就地重试 3 次（1、4、16 秒），还不行才停下这次执行、交给执行器重试（从断点接着做）。复制原图时用 `TMP_DIR/migrate/` 放临时文件（每个在复制的对象一个，同时最多 4 个）。迁移不删源存储里的对象；`JOB_CONCURRENCY=0` 的进程上建的迁移，由执行后台任务的那个进程执行（它的版本要有迁移，否则一直排队）。

**文件夹自动处理**（M20-2，`job_type = image_flow`）：上传、重扫进设了处理流程的文件夹的页，每页一个后台任务，和导出共用上面的执行器（排队时导出先领）；处理一页占图像接口的一个名额和内存预算（`IMAGING_*`），名额满了等着（等的时候占着一个执行槽）；取原图、写库出错、处理超时按上面的间隔重试，最多执行 8 次。原图取到 `TMP_DIR/imageflow/` 下，用完就删。

迁完之后运维的顺序：先把原存储**改为只读**（不再写入，旧的导出物照常能下载）；导出物到期被自动清理（保留天数 + 链接有效期 + 24 小时；清理照常处理只读存储里的导出物，只跳过已停用存储里的）之后再**停用**。导出过的存储一直被导出任务记着（`export_tasks.storage_profile_id`，完成的任务清理后也保留"当时存在哪"），所以只能停用、不能删除；没导出过的、迁空了的可以删除。存储里的对象（迁走的原图和封面、清理前的导出物）要不要删由运维决定。

## 演示账号

`npm run seed` 建的（账号、角色、项目授权都由它做好，不用手工补），密码都是 `demo123456`；管理员 `admin` 的密码是建库时的 `INIT_ADMIN_PASSWORD`（开发库 `doclite_dev` 是 `admin123456`）。

| 账号 | 角色 | 能进的项目 | 用途 |
|---|---|---|---|
| `admin` | 系统管理员 | 全部 | 初始管理员 |
| `demo_admin` | 系统管理员 | 全部 | |
| `demo_manager` | 项目负责人 | DEMO-A、DEMO-B（个人授权） | 分配审核、工作台、导出（也有归类菜单） |
| `demo_scanner` | 扫描员 | DEMO-A（个人授权） | 上传、重扫、整理文件目录；没有归类菜单（封存的文件夹只能"联系归类员"） |
| `demo_reviewer` | 审核员 | DEMO-A（个人授权）、DEMO-B（角色授权） | 审核（盒 001 分给了他） |
| `demo_reviewer2` | 审核员 | DEMO-A（个人授权）、DEMO-B（角色授权） | 改派、停用审核人的演示 |
| `demo_cataloger` | 归类员 | DEMO-A（个人授权） | 归档、解除封存、重新归档、著录、锁定和解锁 |
| `demo_noproject` | 归类员 | 没有 | "没有能进的项目" |
| `demo_useradmin` | 用户管理员（自建角色 user_admin：用户、角色） | 没有 | 非 admin 的系统管理 |
| `demo_disabled` | 审核员（已停用） | DEMO-B（角色授权） | 授权对话框里的"已停用"，登录不了 |

## 许可证

规则见 requirements 第 11 节：席位按**登录会话数**算（同一个人两处登录算 2；30 分钟内有活动的才算在线，打开的实时通道也算活动）；持有内置 admin 角色的人总能登录（会话照样计数）；到期后别人登不上、已登录的下一次请求被拒（`license_expired`），导入新的立即恢复；没导入时只有 admin 能登录（`license_missing`）；到期前 30 天起给管理员显示提醒条。界面在"系统管理 → 许可证"（菜单 `system.license`）。

**开发构建和正式构建**：server 只验签，公钥编进程序，**不能用环境变量改**。没编进公钥的构建（`go run`、普通的 `go build`）是开发版，不检查许可证（谁都能登录，许可证页显示"开发版，不检查许可证"，不能导入）。正式构建用 `-ldflags` 编进公钥，值是签发工具生成的 `public.pem` 中间那一行（SPKI 的 base64；也可以是 32 字节原始公钥的 base64）：

```sh
cd server
go build -ldflags "-X doclite/server/internal/license.publicKey=$(grep -v -- ----- /path/to/public.pem)" -o doclite-server ./cmd/server
```

值不对时 server 不启动（日志写明原因）；启动日志里有公钥的指纹和许可证的状态。正式公钥由用户提供，打包（M8）时写进构建脚本。

**install_id**：server 首次启动时生成，存在 `system_settings`（键 `install_id`），以后不变；格式是 `sha256:` + 64 位十六进制（签发工具要求的 `--hardware-id` 格式，内容是随机数）。许可证页显示，可以复制。

**签发**（工具在 `../bak/doclite-license`，Rust，Ed25519；编好的程序在 `../bak/doclite-license/bin/doclite-license`（Mac arm64，2026-10-16 清理编译产物时留下的），直接用；要重新编译用 `cargo build --release`，Web 管理后台见它的 README）：

```sh
doclite-license keygen --output ./keys            # 只做一次：private.pem 妥善保管（backup-key 做加密备份），public.pem 给构建用
doclite-license issue --private-key ./keys/private.pem --company "某某档案馆" --edition enterprise \
  --max-users 20 --duration 1y --hardware-id "<许可证页上的 install_id>" --output license.lic
doclite-license renew --private-key ./keys/private.pem --base-license license.lic --duration 1y --output renewed.lic   # 续期
```

`--max-users` 就是席位数；`--edition`（trial、standard、enterprise）只显示。把 .lic 交给客户，管理员在许可证页粘贴内容或选文件导入，立即生效；签名不对（`invalid_license`）、install_id 不符（`license_mismatch`）、已经过期（`license_file_expired`）都会说明。导入、替换写审计（`target_type=license`，`action` 是 `import` 或 `replace`）。

**和签发工具的兼容**：签名签的是工具把 payload 重新序列化成的规范 JSON（字段按名字排序、serde_json 的转义、chrono 的时间写法），`internal/license` 照着复现；`internal/license/testdata` 里是用工具签的 .lic（命令行 `issue`，以及按路径编译工具自己的 `license.rs`、`crypto.rs` 签的固定时间、带各种转义字符的几份）和工具算出的规范 JSON，单元测试逐字节比对、验签，API 测试导入其中几份。夹具里只有测试公钥，私钥不在仓库里。

**本机试正式构建**：用工具（或测试夹具的做法）生成一对测试密钥，按上面编进测试公钥，另起一个 server（换端口和 `TMP_DIR`）；它连的库里导入的许可证换回开发构建后不起作用，换成正式公钥后显示"无效"，要重新导入。

