# Doclite 路线图（Go + Wails）

状态标记：`[ ]` 未开始 · `[~]` 进行中 · `[x]` 已完成（附 commit）

**背景（用户决定 2026-10-15）：** 上一版（Rust，`../bak/doclite-v3`）做到 M4 导出，交付慢、维护成本高，改用 Go（服务端）+ Wails（客户端）重写。需求和规则不变，见 `docs/requirements.md`；建表 SQL、接口约定、网页前端沿用。目标仍是"图像处理以外的流程全部做完"：服务端（M1–M5）→ 客户端（M6）→ 部署交付（M7）。插件和二期不排期。

**节奏（用户决定 2026-10-15）：**
- 测试少而有用，按层分（2026-12-09 起）：单元测试日常跑、API 测试改了 server 才跑改到的模块、截图冒烟只在定版本前跑（见 CLAUDE.md"测试"）。
- 按单台服务器、常见图片格式、主流程做；requirements 里"（可简化：…）"的按简化的做。
- 独立审查只给有风险的服务端任务（并发、加锁、导出执行），审一轮；其余由总控自己验证（检查、单元测试、改到的 API 测试）。
- 同时最多 3 个子任务。
- 服务端做完（M5 结束）向用户报告一次；客户端、部署各报告一次。

**每个任务的通用完成标志：** `gofmt -l .` 没有输出、`go vet ./...`、`go test ./...` 通过；接口和上一版前端对得上。截图脚本只在定版本前跑（2026-12-09 起）。下面只写各任务另外的要求。

**排期：**
1. M1-1 ∥ M1-2
2. M1-3 ∥ M5-1
3. M2-1 ∥ M4-1
4. M3-1 ∥ M4-2
5. M5-2
6. M5-3 服务端验收 → 向用户报告
7. M6-1 可以和服务端并行（2026-10-16 起）；M6-2 ∥ M6-3 → M6-4 → M7

---

## M1 骨架和系统管理

### [x] M1-1 server 骨架、登录会话、用户和角色（commit 833976d）
- **范围：**
  - `go.work`、`server` 模块的目录结构（按 CLAUDE.md）；
  - 配置（沿用上一版的环境变量名：`DATABASE_URL`、`LISTEN_ADDR`、`TMP_DIR`、`MASTER_KEY`、`S3_*`、`INIT_ADMIN_*`、`SESSION_TTL_HOURS`、`COOKIE_SECURE`……，日志级别改用 `LOG_LEVEL`）、`server/.env.example`；
  - 数据库连接池、事务辅助、迁移执行器（embed、`schema_migrations`、按序执行 0001–0003）；
  - HTTP：路由、统一错误体 `{code, message, details?}`、JSON、请求日志、托管 `web/dist`（前端路由回退到 index.html）、`/api/health`；
  - 登录会话（requirements 5.1）、菜单权限中间件、`/api/me`、`/api/me/menus`、`/api/projects`（这时项目表是空的，返回空列表即可，授权检查在 M1-3）；
  - 用户和角色（5.2，含防提权）；
  - API 测试的支撑：模板库克隆、S3 前缀、登录辅助、"接口 × 角色"表的写法。
- **完成标志：** API 测试覆盖登录、会话、用户、角色、菜单权限；用 Go server 托管前端，跑截图脚本 `m0.mjs`（登录、导航、用户、角色）通过。
- **先读：** CLAUDE.md；requirements 1、2、3.1、4、5.1、5.2、8；`server/migrations/0001_init.sql`；前端 `web/src/api/{http,auth,system}*.ts`、`web/src/api/types.ts`。

- **结果：** 三项检查通过；API 测试 17 个（约 2 秒）+ semver 单元测试 2 个；`m0.mjs` 13 张里 12 张通过（`reviewer-nav` 要项目和"我的审核"，M1-3、M3-1 之后再跑）。依赖：pgx/v5 v5.11.0、google/uuid、x/crypto v0.55.0（**x/crypto v0.56 起要 go 1.26，加依赖用 `GOTOOLCHAIN=local go get …`，别让 go.mod 升到 1.26**）。doclite_dev 已执行 0001–0003，有 admin / admin123456 和 seed-demo 建的演示用户。
- **自定细节：** 客户端版本检查（426、`invalid_client_version`）已做；`/api/projects` 已按授权查询；登录在 auth 的事务里写 `users.last_login_at`（跨模块例外，store 里注明）；JSON 请求体要 application/json、上限 1 MiB（413）、未知字段忽略；`/api` 下没有的路径 JSON 404、方法不对 JSON 405；时间按 UTC 输出；argon2id m=19 MiB t=2 p=1，同时计算数 = CPU 核数（2–16），排队超 5 秒 503 `busy`，登录名不存在也做占位校验；停用、重置密码同一事务撤销会话；用户、角色的写事务先锁 admin 角色那一行（防提权和"最后一个管理员"在并发下绕不过去），都写审计；`.env` 只读当前目录，`WEB_DIR` 不设就不托管网页，`RUST_LOG` 不再读（用 `LOG_LEVEL`）。迁移执行器：咨询锁 `(6000,1)`，已执行的文件核对 sha256，库里有不认识的版本拒绝启动。
- **须知（后面所有任务）：**
  - **路由：** 在 `app.New` 里建 Service、Handler，`xxx.NewHandler(svc).Routes(api, gate)`；Routes 里 `r.Handle("GET /api/folders/{id}", g.AnyMenu(auth.MenuScan, auth.MenuFiles), h.get)`、`g.AllMenus(...)`、`g.Public`、`g.Login`（访问控制必须给，nil 启动 panic）；当前用户 `auth.Current(ctx)`。
  - **handler：** `func(w, r) error`；`httpx.PathUUID(r, "id")`、`httpx.ParsePage(r)`、`httpx.ReadJSON(r, &req)`、`httpx.WriteJSON(w, 201, v)`、`httpx.NewPage(items, total, page)`。
  - **错误：** `httpx.Invalid(...)`、`httpx.NotFound("文件夹")`、`httpx.Conflict("tree_cycle", "…")`、`httpx.AdminRequired`、`httpx.NewError(...).WithDetails(...)`；其他错误一律 500 `internal`（细节只进日志）。
  - **数据库：** `db.InTx(ctx, pool, func(tx pgx.Tx) error {...})`、`db.NewID()`、`db.UniqueViolation(err, "约束名")`；审计 `audit.Write(ctx, tx, audit.Entry{...})`；store 是包内函数，第一个参数 `db.Querier`。
  - **API 测试：** `t.Parallel(); env := NewEnv(t)`（自己的库、httptest server、admin / `admin-pass-123`）；`env.Admin()`、`env.Login`、`env.Anon()`、`env.As("reviewer" | "none" | "system.users" | "catalog+review_assign")`、`env.CreateUser`、`env.CreateRole`、`env.Exec`、`QueryValue[T]`；`.Expect(201)`、`.ExpectError(409, "last_admin")`、`.JSON(&v)`、`.ID()`；权限表 `CheckPerms(t, env, table)`（表头为角色码、`none`、菜单码组合，可选 `anon`；`Y` 放行、`-` 403、`anon` 401）。`S3Env()`、`S3Prefix(t)`（**M1-3 加 S3 客户端后在这里注册清理前缀**）。测试库：模板 `doclite_test_tpl_<迁移哈希>`，克隆 `doclite_test_<随机>`，强杀可能留下克隆库，可手工删。
### [x] M1-2 shared 库：文件头解析、名称规则、档号模板（commit 4b442fd）
- **范围：** `shared` 模块（纯函数，不碰数据库和网络）：
  - `imagehdr`：JPEG、PNG、TIFF 文件头解析（requirements 5.6"文件头"：格式、宽高、DPI、颜色模式、方向、多页 TIFF、像素上限；不解码像素）；
  - `names`：文件和文件夹名称规则、Windows 保留名（5.5）；项目编码规则（5.3）；
  - 档号模板的解析和渲染（5.9"档号和件号"：占位符、补零、分隔符、缺级留空）。放在 `shared` 还是 `server/internal/catalog`，实现者定，说明理由。
  - **测试样本**：上一版的截图脚本和测试用 Rust 的 `gen-samples` 现场生成样本（JPEG、TIFF 无压缩、LZW、G4、PNG 等 18 种）。在 `../bak/doclite-v3/shell/src-tauri` 用 `cargo run --example gen-samples` 生成一次，挑够用的放进 `server/testdata/samples/`（总共几 MB 以内）提交；`web/scripts/lib/upload-samples.mjs` 改为读这个目录，不再调 cargo。
- **完成标志：** 单元测试覆盖样本文件的解析结果、名称规则、模板的合法与非法写法。
- **先读：** requirements 5.3、5.5、5.6、5.9；上一版 `../bak/doclite-v3/server/crates/doclite-infra/src/images/` 只作规则参考。

### [x] M1-3 项目和授权、存储配置、预签名、实时通道（commit efb9b7f）
- **范围：** 项目和授权（5.3，含版本检查 `expected_updated_at`、建项目时建根文件夹和归类根）；存储配置（5.4：加密密钥、测试连接、默认、状态）；首次启动登记默认存储；预签名（5.7：按天取整的签名时间、`public_endpoint`）；项目授权检查（4）；实时通道 `GET /api/projects/{pid}/stream`（7：保活、复核会话、resync；事件总线供后面的模块发事件）。
- **完成标志：** API 测试覆盖以上；截图脚本 `m0-storage.mjs`、`m1-projects.mjs` 通过。
- **前置：** M1-1。
- **先读：** requirements 4、5.3、5.4、5.7、7、8。

- **结果：** `shared` 模块（`doclite/shared`，只用标准库）：`imagehdr`、`names`、`archiveno`；单元测试 imagehdr 65 个子测试、names 5 个、archiveno 5 个（覆盖率 84%、100%、97%）。样本 12 个在 `server/testdata/samples/`（3.8 MB，README 有格式、尺寸、DPI、方向和生成命令）；`web/scripts/lib/upload-samples.mjs` 改为读这个目录（每个进程往样本里加一段注释，保持"每次运行内容不同、不被判重复"）。
- **须知：**
  - `imagehdr.Parse(r io.ReaderAt, size int64, maxPixels int64) (Info, error)`（`DefaultMaxPixels = 300_000_000`；先读 64 KiB，需要时按偏移补读）；`Info{Format, Width, Height（转正后）, DPI（0 = 未知）, ColorMode（bw/gray/color/空）, Orientation（1–8）}`、`StoredSize()`、`Format.MIME()`、`Format.Ext()`；错误用 `errors.Is`：`ErrUnsupported` → 415 `unsupported_media_type`，`ErrInvalid`、`ErrMultiPage`、`ErrTooLarge` → 400 `invalid_image`，其他 → 500；`err.Error()` 是给用户看的中文说明。**封面校验不在这里**，M2-1 用 `Parse` 读封面后自己查（JPEG、方向 2–8 拒绝、长边和比例、`FF D9`、≤ 256 KiB）。
  - `names`：`ValidateFileName`、`ValidateFolderName`、`IsWindowsReserved`、`NumberedName(name, n)`（重名改"名字 (n).扩展名"）、`NormalizeProjectCode`、`NormalizeProjectName`、`ValidateCategoryCode(code, separators)`、`CategoryCodeForbiddenChars(separators)`；错误一律 400 `invalid_input`。归类节点名称的规则没做，留给 M4-1。
  - `archiveno`：`Parse(template) (*Template, error)`（错误以"档号模板不对："开头）、`Render(chain []Node, itemNo int) (archiveNo string, missing []CategoryType)`、`Levels()`、`Separators()`、`ItemNoWidth()`、`NearestCode()`、`DefaultTemplate`、`FallbackSeparators`、`CategoryType` 常量、`AssignableTypes`、`Label()`。
  - imagehdr 里的 IFD 读取没导出；M5-1 需要压缩方式、条带等细节时扩展或自己读。
  - **遗留：** `m1-accept.mjs` 还自己调 gen-samples（M5-3 改）；bak 里的 gen-samples 要用已编译好的 `target/release/examples/gen-samples`（搬家后 cargo 重新编译会失败）；JPEG 段之间的多余字节按读不出来处理（遇到真实扫描件这样写再放宽）。
- **结果：** 三项检查通过；API 测试 28 个、单元测试新增 5 个（events 和 stream 加 `-race` 也通过）；`m0-storage.mjs` 3/3、`m1-projects.mjs` 6/6；`m0.mjs` 12/13（reviewer-nav 只缺 M3-1 的 `GET /api/me/reviews`、`GET /api/projects/{pid}/review-settings`）。依赖 aws-sdk-go-v2 v1.47.3、credentials、service/s3、smithy-go（Apache-2.0）。doclite_dev 现在有默认存储"SeaweedFS（随系统部署）"（前缀 `doclite/`）和 DEMO-A、DEMO-B。
- **自定细节：** `expected_updated_at` 用 `time.Equal` 比较（换时区相同、截到毫秒不同）；项目改名加锁顺序 归类树锁（共享）→ 归类根行 → 文件树锁（共享）→ 项目行 → 根文件夹，发 `folders.changed`（根文件夹）；删项目只写 `projects.deleted_at`；PATCH 忽略 `project_code`；settings 存原文、读时补默认、已知键校验（错误以"settings 不对："开头，著录项带 `item_fields[i]`）；授权每类 ≤ 1000，不存在的 id 400 `details.ids`；密文 `0x01|key_id|nonce|密文+tag`，AAD 绑定行 id；存储写操作进程内互斥；测试连接用自己签的原生 HTTP 请求。**坑：SDK 的 v4 签名器按"access_key + 日期"缓存派生密钥、不看 secret_key，共用签名器会拿到旧密钥的签名——每次签名都要新建签名器。**
- **遗留：** `s3.PresignGet` 还不能带 `response-content-disposition`（M5-2 扩展）；SDK 客户端每次新建、没有缓存；分片上传没做（`Put` 要 `io.ReadSeeker`）；`reject_reasons` 读时"空列表按默认"留给 M3-1。
- **须知（后面所有任务）：**
  - **提交后发事件：** `s.events.InTx(ctx, s.pool, func(tx pgx.Tx, out *events.Pending) error { …; out.Add(events.FilesChanged(pid, folderIDs, fileIDs)); return nil })`；不在事务里的用 `bus.Publish(...)`。构造函数 `FoldersChanged(pid, ids...)`、`FilesChanged(pid, folderIDs, fileIDs)`（> 500 只带 folder_ids）、`CatalogChanged(pid, catIDs, itemIDs)`（无条目输出 `[]`，> 500 不带）、`ExportChanged(pid, ids...)`、`Resync(pid)`。
  - **项目授权：** `g.InProject(g.AnyMenu(auth.MenuX), auth.PathProject("pid"))`；资源 id 参数时自己写 `func(r *http.Request) (uuid.UUID, error)` 反查项目（不存在或已删除 404）；handler 里 `auth.ProjectID(ctx)`；请求体带项目用 `authSvc.CheckProjectAccess(ctx, uid, pid)`，批量用 `authSvc.AccessibleProjects(ctx, uid, ids)`。
  - **树锁：** `project.LockFileTree(ctx, tx, pid, exclusive)`、`project.LockCatalogTree(...)`（事务级咨询锁 6001、6002，键是 pid 的 FNV-32），顺序见 `project/locks.go` 注释和 requirements 3.6。
  - **存储：** `storageSvc.DefaultTarget(ctx)` → `{ProfileID, PathPrefix, URLExpireHours, Client}`（没有默认 409 `storage_unavailable`）；写快照的事务里先 `storageSvc.LockForSnapshot(ctx, tx, profileID)`（不再是 active 默认 409 `storage_changed`）；`storageSvc.Client(ctx, profileID)`；`s3.Client` 有 `Put`（`io.ReadSeeker`，可设 ContentType、CacheControl、Metadata）、`Get`、`Delete`、`List`、`DeletePrefix`。
  - **预签名：** `s3.PresignGet(cfg, key, urlExpireHours, now)`、`s3.SignTime(now)`、`s3.PresignExpiry(h)`；快照用 `storageSvc.ImageURLs(ctx, []storage.ObjectRef{...})` → 带 `cover_url`、`original_url`、`url_expires_at`、`url_error?` 的结构，可以直接嵌进 batch、snapshots 的响应。
  - **给 M4：** `project.EffectiveSettings`、`IsValidDateValue`、`CheckTextValue`、`DefaultTextMaxLength`、`MaxTextMaxLength`、`TitleKey`、`DefaultRejectReasons`。
  - **apitest：** `env.UseS3()` → `(profileID, prefix)`；`S3Client(t)`；`S3Prefix(t)`（结束时清理前缀）；`PutObject`、`env.CreateProject(code)`、`env.GrantProject(pid, users...)`；`openStream`、`openStreamStatus`；`NewEnv(t, fastStream)`。
---

## M2 文件目录和上传

### [x] M2-1 文件目录、上传、图片信息、日志（commit b119da4）
- **范围：** 文件夹树和列表（children）、新建、改名、备注、移动、复制、删除、批量移动删除（5.5）；上传（5.6：multipart 字段顺序、流式写临时文件和 sha256、文件头、封面校验、查重和断网重试、预检 `files:check`、内容锁）；`files/batch`、`snapshots`（5.7）；文件日志；`files.changed`、`folders.changed` 事件。重扫接口放到 M3-1。
- **完成标志：** API 测试覆盖主流程和主要错误码；**并发**：同内容并发上传只入库一个；截图脚本 `m1-files.mjs`、`m1-organize.mjs`（浏览器上传部分）通过。
- **前置：** M1-2、M1-3。
- **先读：** requirements 3、5.5、5.6、5.7、7；key-queries 的上传、path_code 分配、移动、软删除。

- **结果：** 三项检查通过（加 `-race` 也通过）；API 测试新增 9 个（apitest 共 37 个）、封面校验单元测试 13 例；**并发**：同内容并发上传只入库一个（临时去掉内容锁时测试失败，证明有效）；`m1-files.mjs` 10/10、`m1-organize.mjs` 10/10。doclite_dev 的 DEMO-A 灌了 2025 文书档案下的盒 WS-2025-001（2000 页）、002（48 页）、003（24 页 + 补扫 6 页、附件 4 页）和空的盒 004，对象在 `doclite/DEMO-A/` 下。
- **自定细节：** 内容锁用 PG 事务级咨询锁 `(6003, fnv32(项目 id + sha))`（提交时自动释放）；临时文件 `TMP_DIR/uploads/upload-*.part`，启动只清这个目录，封面放内存；上传路由最外层 `UploadBody` 中间件先读完剩余请求体再写响应、60 秒空闲按 400；对象带 `x-amz-meta-original-name` 和 `Cache-Control: private, max-age=<预签名有效期>, immutable`；快照 `created_at` 用 `clock_timestamp()`；复制的快照 `parent_snapshot_id` 指向源、`edit_ops` 记来源；snapshots 进不了项目 404，logs 403；批量检查顺序 空或 > 500 → 跨项目 400 → 授权 403 → 不存在 404（details.ids 是 folder_files id）；文件夹审计 target `folder`（create、update、move、delete）；文件日志 detail 见 `internal/file`。
- **遗留：** 重扫的"同一文件串行"锁（M3-1 做）；孤儿对象只记日志不清理；children 不分页；删文件夹遇到已归类的 409 不带 details.ids；M4-2 合入前详情面板的归类信息显示"文件已不存在"。
- **须知（给 M3-1、M4-2、M5-2）：**
  - **模块依赖方向：** folder 引用 file 的包级函数（`LockFiles`、`WriteLogs`、`Current`、`InsertCopy`）和 `file.Slot`；file 通过接口 `file.Folders`（由 `folder.Service` 实现，在 app.New 注入）领位置、插入 folder_files、取路径。两个包不互相 import。
  - **路径和反查：** `folderSvc.Path(ctx, q, folderID)`、`Paths(ctx, q, ids)`（`项目名/…/文件夹`）；`folderSvc.ProjectOf`（文件夹）、`ProjectOfEntry`（folder_files id）、`fileSvc.ProjectOfFile`（file_id，文件、文件夹、项目都要未删除，否则 404）。
  - **当前快照：** `file.Current(ctx, q, fid)`、`file.CurrentOf(ctx, q, ids)`。
  - **锁文件：** 事务里 `project.LockFileTree(ctx, tx, pid, false)` → `file.LockFiles(ctx, tx, ids)`（id 升序 FOR NO KEY UPDATE）→ 重读 folder_files（未删除、所在文件夹未删除）。
  - **文件日志：** `file.WriteLogs(ctx, tx, file.Log{ProjectID, FileID, Action: file.ActionApprove, OperatorID, Detail})`（多条一次 INSERT，保持顺序；action 常量在 file 包）。
  - **改 `folder_files.review_status`（M3-1）：** folder 模块现在没有对外的写方法，M3-1 在 folder 里加一个，或者在 review 的 store 里写明跨模块写的例外。
  - **重扫复用上传：** 路由 `httpx.Chain(fileSvc.UploadBody(), g.InProject(...))`；`u, err := fileSvc.Receive(r)`（`defer u.Close()`）；之后用 `context.WithoutCancel`；事务外 `storageSvc.DefaultTarget` → `file.ProjectCode` → `file.KeysFor(prefix, code, fid, v, u.Info.Format)` → `fileSvc.PutObjects`；事务内 文件树锁 → `LockFiles` → 重读、查状态和版本 → `storageSvc.LockForSnapshot` → `file.LockContent` → `fileSvc.FindDuplicate(ctx, tx, pid, u.SHA256, &fid)` → `file.InsertSnapshot(&file.NewSnapshot{SnapshotType: file.SnapshotRescan, …})` → 写日志 → 提交后发 `files.changed`。
---

## M3 审核

### [x] M3-1 审核分配、审核、重扫（commit 84f5082）
- **范围：** requirements 5.8 全部（分配、改派、审核、批量通过、撤回通过、读接口、审核设置）和 5.6 的重扫、待重扫列表；状态流转表；事件。
- **完成标志：** API 测试覆盖状态流转表的每一格和主要错误码；**并发**：审核和整理（移动、删除）同时操作不死锁；截图脚本 `m2-assign.mjs`、`m2-review.mjs`、`m2-rescan.mjs`（浏览器部分）通过。
- **前置：** M2-1。
- **先读：** requirements 3.6、5.6（重扫）、5.8；key-queries 的分配审核、通过。

- **结果：** 三项检查通过；apitest 新增 6 个（权限表 14 接口 × 10 角色、状态流转表 28 格 + 2 格、分配改派、审核/批量/撤回/我的审核、重扫、并发）；**并发**：审核、改派、撤回和批量移动、移动文件夹、删除同时跑不死锁、5 条 SQL 一致性检查通过；同一文件同时两个重扫串行（临时去掉互斥时测试失败）。截图 `m0.mjs` 13/13（reviewer-nav 通过）、`m2-assign.mjs` 6/6、`m2-review.mjs` 浏览器部分 13/13（`shell-review`、`shell-review-compare` 要客户端，留给 M6）、`m2-rescan.mjs` 6/6（另跑了 `M27_E2E=1` 的 e2e）。doclite_dev：新建 demo_reviewer2，DEMO-A 授权 demo_reviewer、demo_reviewer2；演示文件夹「M2-5 分配演示」40 页、「M2-6 审核演示」30 页、「M2-7 重扫演示」10 页。
- **自定细节：** 改审核状态在 `internal/folder/review_state.go` 加对外写方法 `folderSvc.SetReviewStatus(ctx, tx, fileIDs, status)`、`SetReviewState(ctx, tx, fileID, status, round)`，review 不直接写 folder_files；读接口 cursor `<path_code>_<sort_no>_<file_id>`；`reviewed_at` 用 `statement_timestamp()`；重扫后新开的分配 `assigned_by` 沿用被驳回那一行；批量里不在本项目的文件 404（details.ids 是 file_id）；撤回通过先查状态 409 再查是不是自己通过的 403 `not_assignee`；驳回原因个数按请求算、不超过项目列表长度和 64、之后去重；日志 `skipped_reviewer` 写原审核人的显示名；大的读查询用 `pgx.QueryExecModeDescribeExec`（EXPLAIN 确认"我的审核"走 0002 的索引）；重扫串行用进程内按 file_id 的互斥（从预检、传 S3 到提交整段在锁里）。
- **遗留：** 重扫"版本号对不上 409"的路径测不到（重扫已串行，以后插件追加快照才会走到）；没做 10 万文件的性能测量；重扫写库失败的对象只记警告；`is_current` 取 id 最大的那一行（撤回给了不能再审的人时，原审核人的"通过"仍标为 is_current）。
- **须知（给 M4-2、M5-2）：** 审核状态读 `folder_files.review_status`、`review_round`（常量 `folder.ReviewUnassigned/Pending/Approved/Rejected`），其他模块只读不锁，只有 review 经 `folderSvc.SetReview*` 写；审核只拿"文件树共享锁 → files 行"，不改 `archive_items.row_version`；"最近一次通过/驳回"按 `file_reviews` id 倒序，同一文件同时只有一行 open；审的是哪一版 = 最近一次 done 行的 `snapshot_id`；file_logs action assign_review、reassign_review、approve、reject、reopen、rescan，detail 带 `version_no`、`review_round`；测试辅助 `apitest/reviews_fixtures_test.go` 的 `newReviewEnv`、`fileIn(state, name)` 造任意审核状态的文件。
---

## M4 归类和看板

### [x] M4-1 归类树、档号、条目、著录、定稿（commit e32f44b）
- **范围：** requirements 5.9 里不涉及文件的部分：节点（增删改移、编码和类型、按需加载）、档号和件号（含撞号规则、按新模板重新生成、空档号原因）、条目（增删改移、状态、著录校验、旧值规则、定稿和解锁、批量定稿）、`catalog-settings`；`catalog.changed` 事件（7）。删除条目、定稿前置里"≥ 1 页""全部页通过"先按"没有挂接行"处理（挂接在 M4-2）。
- **完成标志：** API 测试覆盖条目状态表、档号生成和撞号、著录校验；截图脚本 `m3-catalog.mjs` 里不涉及挂接的部分通过（有挂接的步骤 M4-2 再跑）。
- **前置：** M1-3（和 M2-1 并行）。
- **先读：** requirements 3.6、5.9、7。

- **结果：** 三项检查通过；API 测试 8 个（权限表、节点、条目状态表 8 × 3、定稿和批量定稿、档号生成/撞号含分档和互换/缺级、著录校验 17 例和旧值规则）+ 分档分配单元测试 1 个。正式的 `m3-catalog.mjs` 因为要先建文件夹、上传（M2-1）在准备数据时全部失败；用不涉及文件的脚本变体验证了 21 张（树、表单校验、400 定位、旧值、定稿只读、解锁、改编码、撞号、同步、批量定稿、节点操作、重连、事件合并、顶层条目、移动、换项目确认、虚拟滚动 1200 条）全部通过。这次运行往 DEMO-A 写了著录项，并把 demo_cataloger 加进了 DEMO-A 的授权。
- **自定细节：** 新的咨询锁类别 **6005（档号）**：共享归类锁下写档号（新建、移动、改件号）先按（项目, 档号）拿 `pg_advisory_xact_lock(6005, …)` 再查占用，后到的等前一个提交，不会撞 `ux_archive_items_no`（排在节点行、条目行之后，每个事务最多一个；批量重算拿归类树排他锁，不用它）；批量重算在应用里分档，先把"旧号正好是别人新号"的置空，再一条 `UPDATE … FROM unnest`；审计按条批量写；件号到 999999999 之后 409 `invalid_state`。条目列表 limit 默认 500（1–2000），cursor `<件号>_<id>`；删除可带 `?row_version=`。
- **临时处理（M4-2 替换）：** 有页的条目删除返回 409 `invalid_state`（`TODO(M4-2)`）；新建条目带非空 `file_ids` 返回 400。
- **须知（给 M4-2）：** 锁顺序 `project.LockCatalogTree(ctx, tx, pid, false)` → 分配件号时锁节点行（`lockCategories`）→ 条目行（`lockItem`、`lockItems`，`FOR NO KEY UPDATE`，id 升序）→ 之后才拿文件树锁和 files 行；锁住后依次查 已删除 404 → 状态（`errLockedEdit`）→ `row_version`（`staleVersion`）。定稿判断 `item_state.go` 的 `lockBlocker`，页数和审核状态来自 `itemPageStats`（读 `archive_item_files`、`folder_files`，不锁文件），挂接做好后不用改。档号：单个 `assignArchiveNo`（撞号留空、返回撞了谁），子树 `renumberSubtree`（要排他锁），空档号原因 `emptyReason`。`readItem`、`itemPages` 已能读页（文件名、路径、版本、"定稿后有新版本"），`page_counts`、`locked_at` 已算好。测试里的 `addPage` 直接写库造页，M4-2 后改走 `PUT /files`。
### [x] M4-2 挂接、页序、归类信息、看板（commit 1bfb960）
- **范围：** requirements 5.9 的"挂接"（PUT files、新建条目带 file_ids、删除条目一并移出、日志、reorder 审计）、"归类信息"（placements、`files/{fid}/catalog`）、定稿前置里和页相关的条件、5.10 看板。
- **完成标志：** API 测试覆盖挂接的主要错误码；**并发**：两个条目抢同一个文件只有一个成功、审核和挂接同时进行不互相等（加锁顺序见 3.6）；截图脚本 `m3-catalog.mjs`、`m3-workbench.mjs`、`m3-dashboard.mjs`、`m3-catalog-info.mjs`、`m3-catalog-settings.mjs` 通过。
- **前置：** M4-1、M2-1（M3-1 合入后再跑审核相关的截图）。
- **先读：** requirements 3.6、5.9、5.10、7。
- **结果：** 三项检查通过；apitest 新增 6 个（apitest 共 57 个）、catalog 单元测试 3 个；**并发**：两个条目抢同一个文件只有一个成功（含带 file_ids 新建）；挂接在等条目行时，移动文件夹约 6–8 ms、真实审核通过约 4–7 ms 完成（临时把顺序改成"先文件树锁再条目行"时测试失败）。截图 `m3-catalog` 20/20、`m3-workbench` 20/20、`m3-dashboard` 5/5、`m3-catalog-info` 4/4、`m3-catalog-settings` 5/5。一轮审查：七个重点都没发现缺陷；审查另做 3 轮并发压测（10 goroutine × 6 秒，每轮 1.1–2.3 万次混合写），0 个 5xx、没有死锁、不变量都成立；挂接和删除同一文件两种先后各 10 次，结果只有"挂接 200 + 删除 409"或"删除 204 + 挂接 404"。
- **自定细节：** PUT 检查顺序 参数 400 → 条目 404 → `item_locked`（状态先于版本）→ `conflict` → 文件 404（details.ids 是 file_id，按请求顺序）→ 409 `file_cataloged`（details `{ids, items}`）；`files.changed` 的 file_ids 先列移出、再列挂上；reorder 审计 `{page_count, linked, unlinked, moved:[{file_id, file_name, from_page, to_page}]}`；唯一约束兜底 409 `conflict`；只锁住了 files 行的文件才挂，重读时多出来的按 404。`shared/archiveno` 加了 `debugQuote`，让模板"{ 没闭合"的提示和前端一致。看板整个项目约 19 ms（2250 个文件）。doclite_dev：DEMO-B 建了常驻文件夹「2025 科技档案」，项目 M37-SET（脚本建的）。
- **遗留：** 看板耗时随全系统挂接行数增长（`archive_item_files`、`archive_items` 没有按项目的索引），没在 10 万文件规模上测。
- **须知（给 M5-2）：** 条目的页 `archive_item_files WHERE archive_item_id = … ORDER BY page_no`（页号一定 1..n，页对应的文件和文件夹一定未删除）；当前版本 `file.CurrentOf`；catalog 里读页的函数没导出，export 在自己的 store 里写只读查询（注明跨模块读）；"已归类" = `archive_item_files` 有这行；已定稿 = `status = 'locked'`，定稿时间取最近一条 `archive_item/lock` 审计；6005 只给新建、移动条目、改件号用，**拿着文件树锁或 files 行的事务不能再拿 6005**。
---

## M5 导出

### [x] M5-1 导出物生成（PDF、原图包、目录、清单）（commit 9b80d3a）
- **范围：** `internal/export` 里的生成部分（纯函数，输入冻结的条目和页、读原图的接口，输出写进一个 writer 的 zip）：PDF 原样嵌入、放不进的无损转换（硬性规则 11 的例外）、横纵 DPI、原图包、`目录.xlsx`、`清单.csv`、Windows 安全的文件名（requirements 5.11"导出物"）。
- **完成标志：** 单元测试覆盖常见扫描格式（JPEG、G4 TIFF、LZW TIFF、无压缩 TIFF、PNG、带透明的 PNG）原样嵌入或转换的结果（嵌入的字节、转换的像素）；用 macOS 的 `sips` 抽查 PDF 能打开、尺寸对。罕见格式不逐个做。
- **前置：** M1-2（和 M1-3 并行）。
- **先读：** requirements 2（第 11 条）、5.11。

- **结果：** `server/internal/export/bundle`，单元测试 51 个用例（覆盖率约 71%），macOS 上用 sips 渲染抽查；依赖 excelize v2.11.0、x/image v0.44.0（正式代码只用 `tiff/lzw`）。**JPEG 压缩的 TIFF（7 和旧式 6）也原样嵌入**（用户要求 PDF 不限图片类型；总控任务说明一开始写错成不支持，已补）。
- **原样嵌入：** JPEG（基线、渐进，1/3/4 分量，Adobe CMYK 反转）；PNG（不隔行、无 alpha 和 tRNS，拼 IDAT + Predictor 15）；TIFF 无压缩（拼一个对象）、LZW/Deflate/PackBits（每条带一个对象，8 位预测器写进 DecodeParms）、CCITT MH/G3/G4、JPEG 压缩（每条带或分块一个 DCTDecode，拼 JPEGTables，YCbCr 写 ColorTransform 1）；WhiteIsZero 用 Decode，FillOrder=2 按位反转；调色板写成一份间接对象。**转换**（Flate + 预测器，像素不变，透明转 SMask）：带 alpha/tRNS/隔行的 PNG；TIFF 分平面、额外通道、16 位小端、16 位带预测器、16 位调色板、条带 > 1024、PackBits 里有 128、分块（非 JPEG）——条带、分块自己解压（`x/image/tiff` 不支持分平面且会悄悄解错）。**不支持**：旧式 LZW、浮点或有符号样本、YCbCr（非 JPEG）、CIELab、预测器 3、分块的 CCITT、JPEG 无损/分层/算术/12 位、JPEG 压缩又分平面或带 alpha。
- **自定：** DPI 规则"另一个方向在 50–2400 之间才各用各的"（600×5000 按 600×600）；页面边长限制 3–14400 磅；新增可重试的错误类 Temp（临时盘）。
- **遗留：** 一件 PDF 超过约 9.3 GB 报 TooLarge（没写交叉引用流）；超过 4 GB 的 zip 条目用数据描述符 + zip64，本地文件头没有 zip64 扩展字段（Info-ZIP、7-Zip 能读；Windows 自带解压要在 M7 实测）；转换整张解码，受 `ConvertMemoryLimit` 限制；72 DPI 的图按规则当不合理、按 300 算，页面会显得很小。
- **须知（给 M5-2）：**
  - `Generate(ctx, job *Job, src PageSource, w io.Writer, opts Options, progress func(Progress)) (Summary, error)`；`Format` 是 `FormatPDF = "pdf"`、`FormatImages = "images"`（和 `export_tasks.export_format` 一致）；`Options{TmpDir, Now（传 UTC+8 的时间，zip 的 DOS 时间按它的时区写）, ConvertMemoryLimit}`；`Progress{PagesDone, PagesTotal, ItemsDone, ItemsTotal, BytesWritten}` 每页回调一次，节流由调用方做；`Summary{Size, Items, Pages, EmbeddedPages, ConvertedPages, Names}`。
  - `PageSource` 两个方法：`Open(ctx, Page) (io.ReadCloser, error)`（整个对象）、`ReadAt(ctx, Page, b, off)`（Range 读，到末尾返回 `io.EOF`，只有 Inspect 用）。
  - 错误统一是 `*bundle.Error{Kind, Reason}`，`Retryable()`（Source、Temp、Output）、`PageProblem()`（Integrity、Corrupt、Unsupported、TooLarge，带档号、页号、file_id、snapshot_id、`ItemIndex`、`PageIndex`），`IsRetryable(err)`；Canceled 时 `errors.Is(err, context.Canceled)` 成立。出错后从这一页之后对剩下的页调 `Inspect(ctx, src, job.Format, item, page, opts)` 列出全部问题页（查不出 sha256 不对和压缩数据内部损坏）。
  - 成功时 zip 已写完但 writer 没关，由调用方完成分片上传；失败或取消时调用方中止上传。`Page.ReviewStatus` 传执行时 `folder_files.review_status` 的当前值。页号只要求严格递增，原图包文件名用页号。
### [x] M5-2 导出任务、执行、下载（commit f122a57）
- **范围：** requirements 5.11 其余部分：范围和预检、冻结、交付后变更、补交、取消、后台任务执行器（单服务器版：心跳查取消，启动时把 running 的放回队列，重试和退避）、下载、到期清理；`export.changed` 事件。
- **完成标志：** API 测试覆盖预检、冻结（建任务后重扫不影响这次导出）、交付后变更的几种原因、执行和下载的端到端（下载 zip 核对清单和明细）；**并发/恢复**：执行中重启 server 后能接着完成；截图脚本 `m4-export.mjs` 通过。
- **前置：** M4-2、M5-1。
- **先读：** requirements 3.6、5.11、7。

- **结果：** 三项检查通过；Export 部分 `-race` 连跑多轮稳定；`m4-export.mjs` 12/12。API 测试：预检、端到端（5 种样本上传→分配→通过→挂接→定稿→导出 PDF 和原图包→下载核对 zip、清单、明细、sha256、Content-Disposition、file_logs、审计、事件）、冻结和交付后变更 8 种原因加补交、取消（排队中、执行中）、恢复（模拟被杀重启、优雅退出放回、读原图失败退避重试）、权限表、`TestExportReaper`、`TestExportMultipart`；单元测试：最长递增子序列、下载文件名、退避。一轮审查（1 中 4 低，已改）。
- **做法：** 执行器 `internal/platform/jobs`（`jobs.go` 类型和工具、`executor.go` 执行器）：短事务 `FOR UPDATE SKIP LOCKED` 领取（先登记"领取中"），进程内信号量控制并发，心跳查取消，`Interrupt` 立即通知；可重试的失败按 `backoff × 4^(n−1)`（≤ 1 小时）排队，最多 3 次；**定期回收**（周期 = 心跳）：库里 running 但不在本进程执行或领取中的 job，已取消的收尾、次数用完的 failed、其余放回；**单实例保护**：执行器在专用连接上持有会话级 `pg_try_advisory_lock(6006, 0)`，拿不到就不执行、不回收、不清导出临时目录（HTTP 照常），连接断了重拿、拿不到就停；启动顺序 先 `net.Listen` → 清临时目录 → `StartBackground`。所有改状态的事务 job 行 → 任务行，改任务一律 `WHERE status='running'`；完成时先写 file_logs 再锁行，任务已取消就回滚并删导出物；每次执行先用 `WithoutCancel` 删上一次的导出物，删不掉返回 Retry、不覆盖旧 key；分片上传（自己写的，默认每片 8 MiB，内存约 2 片）出错、取消、panic 都 Abort。冻结用 REPEATABLE READ + COPY 写明细，payload 存条目当时的状态（`payload_version` 1）。下载 `PresignGetWith` + content-disposition（ASCII 兜底名 + RFC 5987）。到期清理宽限期 `expires_at + url_expire_hours + 24h`。临时盘不够时第 1 次执行重试。咨询锁 6000–6006 的列表登记在 `internal/project/locks.go`。清单表头"版本"改成"版本号"（和上一版、截图脚本一致）。
- **遗留：** 2000 件 / 5 万页规模下建任务、交付后变更的耗时没测；160 页带透明的 PNG 转 PDF 约 22 秒（上一版约 10 秒，M5-1 的转换可优化）；进程被杀时没完成的分片上传靠运维 `s3.clean.uploads`；原图有问题时检查剩余页是 4 页并发按 Range 读，20 万页时会慢（只在出错时）；存储已停用时下载 409 的路径没测到。
- **须知（给 M5-3、M6-4）：** `app.Run` 里 `StartBackground`（`JOB_CONCURRENCY=0` 时不执行也不清理，打 warn）；测试要执行导出用 `newExportEnv(t, code, withProxy)` + `e.start()`（`proxy.delay`、`proxy.failGets`），辅助 `approvedPages`、`lockedItem`、`createTask`、`waitDone`、`zipEntries`、`manifestRows`；`App.Exports.Cleanup(ctx)`；下载返回 JSON，url 是带 content-disposition 的预签名地址，壳交给系统浏览器。**同一个库上只有一个 server 进程执行后台任务**（用户的 9080 和子任务的 2908x 共用 doclite_dev 时，谁先启动谁执行）。
### [x] M5-3 服务端验收（commit d7ebfc9）
- **范围：** 用 Go 服务端把上一版 M1–M4 的主流程截图脚本全部跑一遍（`web/scripts/shots/m1-accept.mjs`、`m2-accept.mjs`、`m3-accept.mjs`，依赖桌面客户端的步骤跳过，留给 M6）；补齐 README（本机开发、跑测试、跑截图脚本）；整理遗留问题。
- **完成标志：** 总控向用户报告服务端完成情况。

- **结果：** 浏览器能跑的截图 **176/176**（m0、m0-storage、m1-projects/files/organize/upload-lan/accept、m2-assign/review/rescan/viewer/viewer-lan/accept、m3 五个加 m3-accept、m4-export）；服务端代码没改；`go test ./...`（apitest 65 个）、`-tags perf` vet、shared、`npm run build` 都过。依赖壳的部分（Tauri 模拟、tiles-bench）全部跳过，留给 M6-4；`m1-shell`、`m1-scan`、`m1-cache` 没跑。m3-accept：审核和归类并行时写请求中位数 7–16 ms；m2-accept：分配 100 页 175 ms、键盘审 80 页 6.8 s。
- **性能（`go test -tags perf -run TestPerf ./apitest/`，10 万文件、1000 盒、6 万页挂 2400 件）：** 我的审核 118–149 ms（目标 200）、review-summary 13–28、看板 5–51、placements 7（目标 100）、导出预检 55–89（目标 1 s）、交付后变更 304、**建导出任务（2000 件 / 5 万页）827–985 ms，最慢 1033**，大头是 COPY 5 万行明细（外键检查约 0.3–0.4 s），加索引无用 → 问用户。
- **改动：** `README.md`（本机开发、测试、perf、截图脚本、客户端打包和自检、后台任务、演示账号）；`server/apitest/perf_test.go`（build tag perf）；脚本 `m1-accept`、`upload-samples`（改读 `server/testdata/samples`，`sampleVariant`；虚拟列表滚动收齐）、`m2-viewer-lan`（按 sort_no）、`m2-accept`（`M2_ACCEPT_SHELL_MOCK`、`M2_ACCEPT_BIG_G4`）；**前端 `OriginalViewerDialog.vue` 的 `canReadLogs` 默认值改成 true**（上一版就有的 bug：/files 对比原图从不取日志、没有驳回原因，即 M6-3 记的 viewer-compare 问题）。
- **遗留：** Windows 验证项（zip64、导航保护、托盘、证书、CSP、混合内容、热文件夹文件锁、中文长路径、安装包等）和 SeaweedFS 4.45 复验、生产硬件（WSL2 + Docker、PG 18）重测性能 → M7。客户端断开的请求被记成 ERROR / 500（`httpx/errors.go`）→ M5-4。以后再做：S3 客户端无缓存、原图上传不分片、孤儿对象只记日志、children 不分页、删含已归类文件的文件夹 409 不带 details.ids、`is_current` 边角、导出单件 PDF > 9.3 GB 报错、透明 PNG 转换慢、看板暂不加索引、kqueue 每文件一个句柄、图标是占位的。
- **须知：** 各 worktree 的 `.env` 共用 `TMP_DIR=/tmp/doclite`，server 启动时清空 `uploads/` → 子任务起 server 一律设自己的 `TMP_DIR`（已写进 CLAUDE.md）。doclite_dev 的 DEMO-A 留有「M1 / M2 / M3 验收演示 2026-10-16」、全宗 Z308、8 个导出任务；`doclite_test` 下有 7 个没连接的 `doclite_test_<随机>` 克隆库（测试中断留下的）。

### [x] M5-4 服务端小修：客户端断开不算错误（commit 41f0e49）
- **范围：** 客户端中途断开（翻页、关页面）导致的 `context canceled` 现在记成 `level=ERROR status=500`；改成 info 级别、状态 499（只记日志，不写响应），SSE 正常断开也不报错。
- **完成标志：** API 测试：请求进行中取消上下文，日志里不出现 ERROR；三项检查通过。

---
- **结果：** 三项检查通过；`TestClientDisconnect`（看板请求卡在等锁时取消 → 访问日志 499、INFO；SSE 连上后断开 → 200、INFO；全程无 ERROR）加 `-race -count=30` 稳定；撤掉修复时测试失败、日志正是事故那两行。
- **做法：** `httpx.WriteError` 里 `clientGone(r, err)`：请求 context 的取消原因是 `context.Canceled` 且错误链里有 `context.Canceled` → 只写 499（`httpx.StatusClientClosedRequest`）、Debug 日志；服务端自己的超时、handler 自己派生的 context 仍按 500 ERROR。鉴权、项目授权、版本检查都走 `WriteError`，一处生效。SSE 刷响应头时失败且请求已取消 → Debug。apitest 新增 `NewEnvWithLog(t, log, …)`。
- **遗留：** 上传请求体传到一半断开记 400 `invalid_input`（INFO）；原图已进 S3、写库前断开会留孤儿对象（Warn），以后可让写库一步 `WithoutCancel`。

## M6 桌面客户端（Wails）

**用户决定（2026-10-16）：** 用 **Wails v3**（当前 v3.0.0-beta.29，自带托盘、单实例、多窗口；v2 没有自带托盘）。命令行工具 `~/go/bin/wails3` 已装，`wails3 doctor` 通过。

**做法：** 客户端放在 `client/`（Go 模块 `doclite/client`，加进 `go.work`），界面就是 `web/` 的构建产物。前端和壳之间的接口沿用上一版：约 26 个命令（`shell_info`、`probe_server`、`check_server`、`set_server`、`api_fetch`、`api_stream`、`api_stream_cancel`、`open_external`、`tray_status`、`upload_*`、`hotfolder_*`、`pick_and_enqueue_upload`、`pick_and_rescan`、`cache_*`、`prepare_tiles`、`smoke_*`）、1 个事件（`rescan:progress`）、1 个取图协议（上一版是 `img://`）。前端只改适配层（`web/src/lib/shell.ts`、`stores/shell.ts`、`api/http.ts`、`api/stream.ts`、`lib/image-url.ts` 等），去掉 `@tauri-apps/api`，换成 Wails 的前端运行时；其余页面不动。需求见 requirements 第 6 节。

**排期：** M6-1 → M6-2 ∥ M6-3 → M6-3b → M6-4。

### [x] M6-1 客户端骨架、连接和会话代理、托盘（commit bd5d915）
- **范围：** `client/` 的 Wails v3 应用：窗口加载 `web/dist`；单实例（再启动聚焦已有窗口）；数据目录（`~/Library/Application Support/Doclite/`、`%LOCALAPPDATA%\Doclite\`）、设置、日志按天滚动；首次启动填服务器地址（`probe_server`、`check_server`、`set_server`）；**会话代理**：`api_fetch`、`api_stream`（SSE 逐块转发）、`api_stream_cancel`——只许已配置 server 的 `/api/` 路径，Cookie 由壳保存（退出或换服务器清空），页面拿不到令牌，壳加 `X-Client-Type: desktop`、`X-Client-Version`；`shell_info`；`open_external`（只许 http、https）；导航保护（页面不能跳到外部地址）；页面里的 HTML5 拖放要能用（壳不接管文件拖放）；托盘（状态提示、打开、退出；关窗缩到托盘，只有"退出"真退出）；`--smoke` 的基础步骤（登录、`me`、菜单、实时通道、托盘、界面）。前端适配层改成调 Wails。
- **完成标志：** Mac 上 `wails3` 打包出 `.app`；`--smoke` 基础步骤通过；用打包的客户端连 Go server 能登录、浏览各页面（截图脚本里能在壳外验证的仍在浏览器里跑）；`npm run build` 通过；客户端的 Go 代码 `gofmt`、`go vet`、`go test` 通过（只给纯逻辑写单元测试，例如路径白名单、Cookie 处理）。
- **先读：** CLAUDE.md；requirements 第 6 节；上一版壳的规则参考 `../bak/doclite-v3/docs/design.md` §4.5、§5（只看规则）；前端 `web/src/lib/shell.ts`、`stores/shell.ts`、`api/http.ts`、`api/stream.ts`、`lib/smoke.ts`。

- **结果：** `cd client && wails3 package` 出 `client/bin/Doclite.app`（identifier `com.doclite.desktop`，0.1.0，ad-hoc 签名）；`--smoke` 基础步骤通过（probe、login、me、menus、stream、sse 心跳 15 s、img_direct、tray、ui、nav_guard、logout），连不上退出码 2、要升级退出码 3；admin 打开 14 个页面都没有出错提示；客户端 7 个单元测试；`gofmt`、`go vet`（含 `GOOS=windows`）、`go test`、`npm run build` 通过。**没有抢焦点**（自检和 `DOCLITE_BACKGROUND=1` 时不激活、不进 Dock；窗口透明放最后面，用 WebKit 私有接口关掉"被遮挡即挂起"），只有托盘图标会短暂出现。依赖：Go `github.com/wailsapp/wails/v3 v3.0.0-beta.29`（Mac 上要 cgo）；npm 去掉 `@tauri-apps/api`、加 `@wailsio/runtime@3.0.0-beta.29`（只在壳里按需加载）。
- **结构：** `client/`（模块 `doclite/client`）：`main.go`；`internal/appdata`（数据目录、settings.json、日志按天滚动保留 14 天；`DOCLITE_DATA_DIR` 可换目录）、`internal/semver`、`internal/proxy`（会话代理、路径白名单、Cookie 罐 `cookies.json` 0600、UTF-8 切分、探测）、`internal/shell`（`bridge.go` 命令表、`stream.go`、`tray.go`、`smoke.go`、导航保护）；平台资源在 `packaging/`，产物在 `client/bin/`；构建时把 `web/dist` 复制到 `client/frontend/dist` 再 embed。前端新增 `web/src/lib/wails.ts`（`invoke`、`listen`、`openShellSocket`），`lib/client.ts` 的 `isShell()`（保留 `isTauri` 别名）、`shellImages()`。
- **做法：** 只绑定一个方法 `Bridge.Invoke(命令名, 参数)`，Go 端按命令表分发，页面写法仍是 `invoke('probe_server', {url})`，错误 `{kind, message}`。`api_fetch` 由 Go 的 `net/http` 发，只许已配置服务器的 `/api/` 路径（拒绝 `..`、编码的点和斜杠等，拼好后再核对），页面只能带少数请求头，壳统一加 `X-Client-Type: desktop`、`X-Client-Version`，页面拿不到 Set-Cookie，不跟随重定向。**SSE 走 Wails 的流**（`app.HandleStream`，挂起的轮询，每帧一个完整响应）——因为 Wails 在 Windows 上会把资产服务器的响应整块攒完才交给 WebView2，SSE 不能走资产服务器。单实例、托盘（两行状态、打开、退出；关窗缩到托盘）、`EnableFileDrop: false`、Mac 上的导航保护（只许 `wails:`、`about:`）。
- **遗留（M7 在 Windows 上做或验证）：** Windows 的导航保护还没有（Wails 没公开 WebView2 的 NavigationStarting）；自检窗口在 Windows 上会直接显示；托盘左键、退出残留图标、默认菜单栏要实测；CSP（direct_blocked、csp 两步）和取图协议一起在 M6-3 做；**壳里现在直连存储看图，存储是局域网 http 地址时可能被当作混合内容拦下**（M6-3 换成取图协议）；Mac 上退出码在 Wails 的 PostShutdown 里交出（升级 Wails 时留意）；导航保护是给 `WebviewWindowDelegate` 补方法实现的；server 证书不受信任时连不上；图标是占位的；Info.plist 打开了 ATS 任意加载（内网 http）。
- **须知（给 M6-2、M6-3）：**
  - **加命令：** `internal/shell/` 下新建文件，在 `registerCommands()` 里 `handle(s, "命令名", func(ctx, args 参数结构体) (any, error))`（参数 JSON 键沿用上一版，如 `fileId`），错误返回 `*proxy.Error`（invalid_request、not_configured、network、internal、unsupported），做完从 `bridge.go` 的 `unsupported` 表里删掉。
  - **事件：** Go `s.app.Event.Emit("upload:item", 数据)`，页面 `listen(名字, payload => …)`；事件名沿用 upload:*、hotfolder:state、tray:error、rescan:progress。
  - **会话：** 上传队列、取图和页面共用 `proxy` 的同一个 `Jar` 和 `addShellHeaders` 那套请求头，401、426 时暂停；`Proxy.Observe(func(req, status, body))` 能看到每个 api_fetch 的响应（M6-3 从 batch、snapshots 记来源，在 SetServer、退出、登录成功时清空）。
  - **能力开关：** 托盘统计在 `tray.go` 的 `lines()`；做完把自检的 `SmokeCapabilities` 里 UploadQueue、Images、CSP 改成 true。
  - **取图（M6-3）：** 建议在资产服务器上挂 `/shell/img/<cover|original>/<file_id>/<snapshot_id>`（和页面同源，不需要 CORS，CSP 用 `'self'`；图片和切块是完整响应，Windows 上整块缓冲也没关系）；`web/src/lib/image-url.ts` 已预留 `SHELL_IMAGE_BASE`，做完把 `client.ts` 的 `SHELL_IMAGE_PROTOCOL` 改成 true；**`spaHandler` 会把没扩展名的路径回退到 index.html，取图路径要在它之前处理**。
### [x] M6-2 上传队列、热文件夹、重扫（commit 8a0e78c）
- **范围：** requirements 第 6 节的上传队列（本机库，纯 Go）、热文件夹（写完判定、忽略规则、同子文件夹串行、≤ 2 个并行、断网重试、401/426 暂停）、封面生成（Go 解码 JPEG、PNG、TIFF，长边 400 的 JPEG，方向用 `shared/imagehdr` 读，和 server 一致）、`files:check` 预检、`pick_and_enqueue_upload`、`pick_and_rescan` 和 `rescan:progress`、/scan 页的状态；`--smoke` 的 rescan 步骤。
- **前置：** M6-1。

- **结果：** 检查通过（含 `GOOS=windows go vet`、`go build`）、`npm run build`、`wails3 package`；客户端单元测试 8 个（自然顺序、忽略规则、写完判定、文件尾、重试间隔、multipart 顺序、封面 10 个样本、8 种方向）+ 集成测试 1 个（`DOCLITE_IT_SERVER=… go test ./internal/upload/ -run Integration`）；`--smoke` 19 步通过（rescan 一步 278 ms，v1→v2、轮次 1→2、自动分回、封面 included；不完整的文件被拒绝）。**热文件夹实测**（打包的客户端后台模式）：自然顺序入库、忽略隐藏/临时/符号链接、运行中新建子文件夹、两层子文件夹、多页 TIFF 永久失败、写了一半的等写完、杀掉重启自动恢复不重传、停掉 server 后退避重试恢复后按顺序入库；JPEG 压缩的 TIFF 不带封面，EXIF 方向 6 的封面方向正。没有抢焦点（自检和后台模式下进程是 UIElement）。依赖：`modernc.org/sqlite v1.59.0`（v1.60 要 Go 1.26）、`fsnotify v1.10.1`、`x/image v0.44.0`。
- **结构：** `client/internal/upload/`（纯 Go，不依赖 Wails）：`store.go`（本机库 SQLite，按状态计数、按"服务器 + 目标 + 子路径"分组取自然顺序队首）、`engine.go`、`process.go`、`hotfolder.go`、`settle.go`、`cover.go`、`multipart.go`、`api.go`、`rescan.go`，`lock_*`（`upload-queue.lock`，flock/LockFileEx，一个数据目录一个进程）、`attr_*`（隐藏、系统属性，独占打开）；`client/internal/shell/{upload,hotfolder,rescan,upload_tray}.go`；`proxy/attach.go`（壳自己发的请求和页面共用 Jar、请求头）。
- **遗留（Windows 上验证，M7）：** 独占打开的判断对扫描软件写入的影响；隐藏和系统属性；LockFileEx；fsnotify 的目录句柄对删除、改名的影响；对话框的文件类型筛选；中文用户名和长路径；托盘提示 127 字上限和菜单改文字后刷新。**其他：** macOS kqueue 每个文件一个句柄，几千个文件以上可能用完；426 暂停没实测；被拒绝的子文件夹不记账；换服务器后热文件夹最多 15 秒内停下；封面一次一张、解码内存上限 512 MiB；对话框相关的路径和托盘"暂停 / 继续"没有自动化测试。
- **须知（给 M6-4）：** smoke 重扫件用 `DOCLITE_SMOKE_RESCAN_PATH`、`DOCLITE_SMOKE_RESCAN_FILE_ID`、`DOCLITE_SMOKE_RESCAN_PROJECT`、`DOCLITE_SMOKE_RESCAN_EXPECT=incomplete`（重扫件内容在项目里不能重复，可往 JPEG 里插 COM 注释区分；每跑一次 done 用掉一页已驳回的文件，「M2-7 重扫演示/盒 003/IMG_0001.png」已用掉）；不点界面跑热文件夹：在数据目录的 `upload-queue.db` 写入热文件夹配置（running=1）并放好 `cookies.json`、`settings.json`；删掉 `upload-queue.db` 就是重置队列。
### [x] M6-3 本机图片缓存、大图切块（commit 1cce987）
- **范围：** 取图协议（Wails 下的写法实现者定，页面里的地址形式随之改 `lib/image-url.ts`）：先查本机缓存，没有用预签名 URL 下载并存下；按 snapshot_id 存；LRU（默认 2 GB）；只认来源记录；`cache_*`；大图切块 `prepare_tiles`（DZI 512、重叠 1，转正后原尺寸，JPEG 质量 90 / 1 位 PNG）；`--smoke` 的 img、img_cache、tiles、viewer 步骤。
- **前置：** M6-1（和 M6-2 并行）。

- **结果：** 检查通过（含 `GOOS=windows go vet`、imagecache 和 tiles 的 `-race`）、`npm run build`、`wails3 package`；单元测试 9 个；`--smoke` 打开 images、csp 后 cold、warm 两遍各 18 步全过（img、img_cache 8 张、tiles G4 61 块 74 ms / LZW 14 块 21 ms、viewer 只取 17/61 块、direct_blocked、csp），`DOCLITE_SMOKE_PAGES=1` 14 个页面在 CSP 下无错；200 MB 的 TIFF 取描述 1.1–1.6 s、查看器只取 388 块里的 9 块；没有抢焦点（viewer 一步也不用留给 M6-4）。`m2-viewer.mjs` 浏览器部分 10/11（`viewer-compare` 左侧标签不显示驳回原因，换回改动前的网页构建一样失败，是前端原有问题，待查）。
- **做法：** 取图挂在资产服务器上、和页面同源（在 `spaHandler` 之前）：`/shell/img/{cover|original}/<fid>/<sid>`、`/shell/img/dzi/<fid>/<sid>`（JSON 描述）、`/shell/img/tile/<fid>/<sid>/<级>/<x>_<y>.<jpg|png>`、`/shell/img/test/probe.png`；失败返回 JSON + `X-Doclite-Error`（404/422/502/503/500）。来源记录用 `Proxy.Observe` 记 batch、snapshots 的 200 响应（内存、≤ 1 万个），命中缓存也要在记录里，登录、退出、换服务器清空。缓存 `<数据目录>/image-cache/`：`index.json`（JSON + 内存，延迟写盘）、`<fid>/<sid>.cover.jpg`、`.original.<ext>`、`.tiles/…`；默认 2 GB（100 MB–1 TB），LRU 淘汰到 90%，大于上限一半的不存；原图核对大小和 sha256（≤ 512 MiB）。切块：整张解码（image/jpeg、png、x/image/tiff），8 种方向转正，DZI 512、重叠 1，灰度彩色 JPEG 90、1 位最高级 1 位 PNG；同一快照只切一次、同时 ≤ 2 张；内存估算超过 1.5 GiB 返回 422（200 MB A3 600 DPI 实际峰值约 1 GB），120 秒超时。CSP 由资产服务器加：`script-src 'self'`、`connect-src 'self'`、`img-src 'self' data: blob:`、`style-src 'self' 'unsafe-inline'` 等。
- **遗留：** **JPEG 压缩的 TIFF、多页 TIFF 切块返回 422（只显示封面）；M6-2 的封面生成对 JPEG 压缩的 TIFF 也不出封面** → M6-3b 补。Windows（M7）：WebView2 是否认响应头里的 CSP；大原图经资产服务器会整块进内存；被读着的文件删不掉（淘汰时残留）；自检窗口在非 Mac 上会直接显示；切块的内存峰值。其他：退出再登录那一瞬间在途的 batch 响应可能在登录后才被记下；解码做到一半不能打断；和 M6-2 封面生成在解码、转正上有重复（`tiles` 包这部分没导出）。
- **须知（给 M6-4）：** 自检环境变量 `DOCLITE_SMOKE_CACHE`（cold/warm）、`DOCLITE_SMOKE_IMG_PROJECT`、`DOCLITE_SMOKE_IMG_FOLDER`、`DOCLITE_SMOKE_IMG_COUNT`、`DOCLITE_SMOKE_TILES_PROJECT`、`DOCLITE_SMOKE_TILES_FOLDER`、`DOCLITE_SMOKE_TILES_FILES`；推荐 `DOCLITE_DATA_DIR=<临时目录> DOCLITE_SMOKE_SERVER=… DOCLITE_SMOKE_USERNAME=admin DOCLITE_SMOKE_PASSWORD=admin123456 DOCLITE_SMOKE_IMG_PROJECT=DEMO-A DOCLITE_SMOKE_TILES_FOLDER="M6-3 切块自检" bin/Doclite.app/Contents/MacOS/Doclite --smoke`；`m2-viewer.mjs` 里壳的部分依赖 Tauri 模拟和 tiles-bench，要改写或跳过；**并行任务在 scratchpad 里要各用自己的子目录和进程名**（同名的 server 进程曾被别的任务停掉）。doclite_dev 的 DEMO-A 下有「M6-3 切块自检」（6 个样本）、「M2-3 分块实测」（含 200 MB 的 TIFF）等样本文件夹。

### [x] M6-3b 客户端补：JPEG 压缩 TIFF 的封面和切块（commit 0b4b489）
- **范围：** JPEG 压缩的 TIFF（compression 7，以及能定位到完整 JPEG 的旧式 6）在客户端也要能解码：把各条带或分块的 JPEG 数据（拼上 JPEGTables）交给 `image/jpeg` 解码再拼成整张，YCbCr、RGB、CMYK、灰度都要对；M6-2 的封面生成和 M6-3 的切块共用这一份解码（抽成客户端里的一个包，顺便消掉两边在解码、转正上的重复）。多页 TIFF 仍然拒绝（上传时 server 已拒）。
- **完成标志：** 单元测试用 `server/testdata/samples/tiff-jpeg-ycbcr.tif` 和 M5-1 的 `bundle/testdata` 里 JPEG 压缩的夹具，检查封面和切块的像素（和同一页的 LZW 样本比较平均颜色）；`--smoke` 的 tiles 一步加上这张样本。
- **前置：** M6-2、M6-3。
- **结果：** gofmt、vet（含 `GOOS=windows`）、test 都过，imgdecode、tiles、imagecache 的 `-race` 也过；`npm run build`、`wails3 package` 过。`--smoke` cold、warm 两遍 18 步全过，tiles 一步 11 张（G4、LZW、9 张 JPEG 压缩的 TIFF）cold 全部切成功、warm 全命中。上传集成测试（连 29081）：JPEG 压缩的 TIFF 现在带封面。7016×9921 的 JPEG TIFF：切 388 块 1.2–1.6 s，进程峰值 430–520 MB；封面 1.3–1.5 s。单元测试会抓颜色错误（故意把 RGB 当 YCbCr、把 CMYK 反相都会失败）。
- **做法：** 新包 `client/internal/imgdecode`：`Open(path, maxPixels) (*Source, error)` 读文件头，`(*Source).Decode(ctx)` 解出文件里存的方向；错误 `*imgdecode.Error{Kind}`（unsupported_format、unsupported、corrupt、too_large、io、canceled）。转正函数（`OrientedSize`、`OrientPoint`、`RowPlacement`、`OrientRGBA`）从 tiles 和 cover 收进来，`tiles/orient.go` 删除；tiles 和 cover 都改走这个包。支持：Compression=7 条带和分块，有 JPEGTables 就拼进去；Compression=6 只认 JPEGInterchangeFormat 指向的完整 JPEG（和服务端导出一致）。颜色按 TIFF 的 Photometric 算：6 YCbCr、2 RGB（不管分量 ID、有没有 Adobe 标记）、1/0 灰度、5 CMYK（InkSet=1）；分平面支持 RGB、CMYK。不支持：每个样本不是 8 位、调色板、带透明或额外通道、YCbCr 分平面、无损或算术编码或 12 位的 JPEG。条带逐个解码贴进目标图；比标称大出 16 以上算坏文件，防止小文件声明巨大尺寸；ctx 在条带之间和每读 4 KB 检查。其他压缩的 TIFF 仍交给 x/image/tiff。imagecache 的切块失败本来就只记在内存里，升级重启后会重新切。
- **遗留：** Windows 上只跑了 vet（M7）。自带 Adobe 标记的 CMYK JPEG 条带：客户端按 Adobe 惯例反相显示，服务端导出 PDF 原样嵌入，两边可能不一致（罕见，没有样本）。YCbCr 的 ReferenceBlackWhite 不是默认值时忽略。很大的单条带解码时 image/jpeg 内部那次分配打断不了；单条带 RGB、CMYK 解码瞬时约 7–8 字节/像素。浏览器里上传生成封面（`web/src/lib/cover-core.ts`）没查。已在队列里记成"没封面"的旧文件不补。
- **须知（给 M6-4）：** DEMO-A「M6-3 切块自检」里新增了 8 个 JPEG TIFF 样本（原来那张 `tiff-jpeg-ycbcr.tif` 仍没有封面）。自检默认只切 G4 和 LZW，切 JPEG TIFF 要设 `DOCLITE_SMOKE_TILES_FILES="tiff-g4-1bit.tif,tiff-lzw-rgb.tif,tiff-jpeg-ycbcr.tif,tiff-jpeg-ycbcr-tables.tif,tiff-jpeg-rgb.tif,tiff-jpeg-tiles.tif,tiff-jpeg-planar.tif,tiff-jpeg-gray.tif,tiff-jpeg-cmyk.tif,tiff-jpeg-rgb-ids.tif,tiff-ojpeg.tif"`（G4 必须在第一个，viewer 一步看第一张；设了 FILES 不核对块格式）。`tiles.OrientedSize` 改为 `imgdecode.OrientedSize`。
### [x] M6-4 客户端验收（Mac）（commit 4423ee4）
- **范围：** 打包的客户端连 Go server 走一遍上传（热文件夹、壳里上传）、审核看大图、归类、导出下载（交给系统浏览器）；`--smoke` 全部步骤；截图脚本里依赖壳的部分（m1-shell、m1-scan、m1-cache、m2-viewer 等）。Windows 上的验收在 M7。
- **前置：** M6-1 到 M6-3，以及服务端 M5。
- **结果：** 检查全过（含 `GOOS=windows go vet`、`wails3 package`）；`--smoke` cold、warm 两遍各 24 步全过（含 rescan、tiles 11 张、14 个页面巡检、新加的主流程五步）；截图脚本壳模式全部跑通：m1-shell 6/6、m1-cache 4/4、m1-scan 8/8、m1-organize 10/10、m2-rescan 6/6、m2-viewer 21/21、m2-review 15/15、m2-accept 15/15（`M2_ACCEPT_SHELL_MOCK=1`；200 MB TIFF 切 388 块 1.0 s，壳内存峰值约 1.1 GB）；server 日志无 ERROR、WARN、5xx。客户端和前端没发现 bug，修的都是脚本。
- **做法：** 壳的模拟 `web/scripts/lib/wails-mock.mjs`：页面用 `http://wails.localhost:<端口>` 打开（`isShell()` 认它），包住 `fetch` 拦 `POST /wails/runtime` 交给脚本的命令表，`_wails.dispatchWailsEvent` 推事件，`_wails.streamFactory` 换成经同源 `/api` 转发的模拟流；**没改正式前端代码**。`client/cmd/devshell`（不打包）：托管 `web/dist`、转发 `/api/`、`/shell/img/` 用客户端的 imagecache 和 tiles 现切、加同一份 CSP（挪到 `client/internal/webcsp`）。Tauri 模拟和 tiles-bench 去掉。自检加主流程五步（`DOCLITE_SMOKE_FLOW_SAMPLES` 才跑）：壳里上传、热文件夹、分配并在查看器里看块后逐页通过、建条目挂接定稿、导出并走 `openDownload → open_external`；自检模式下 `open_external`、上传对话框、选目录对话框改走自检路径（都以 `s.smoke != nil` 为条件），`smoke_external_check` 用 HTTP 下载核对 zip。
- **遗留（用户亲手在 Mac 上试）：** 正常启动（填服务器地址、登录、关窗到托盘、Dock 打开、单实例聚焦）；托盘（状态、打开、暂停/继续、退出后图标消失）；系统对话框（/scan 选监控目录、/files 上传文件和文件夹、重扫件选择）；系统浏览器下载（/export、下载原图、升级提示）；真实扫描软件慢慢写大文件；/catalog 页序拖放；全键盘审核、查看器手感；本机缓存面板、"关于"里改服务器地址。**Windows（打包阶段）：** WebView2 的 CSP、导航保护、自检窗口、托盘、资产服务器大原图进内存、热文件夹文件锁和中文长路径、证书、混合内容、zip64、安装包、截图模拟和 devshell 复跑。
- **须知：** devshell：`cd client && go run ./cmd/devshell -server <server> -listen 127.0.0.1:<端口> -cache <临时目录>`，截图 `--base http://127.0.0.1:<端口>`。自检主流程要 server 在执行导出，每跑一次在 DEMO-A 留「客户端自检/自检 <时间>」（6 页）、一个定稿条目（全宗 ZJ）和一个导出任务；重扫件内容在项目里不能重复。m1-scan 改用 DEMO-B；「2025 文书档案/盒 WS-2025-004」备注被脚本改成"3 号库 A 架 14 层"。「M2 验收演示 2026-10-16 M6-4」的「盒 04/IMG_0003」留着驳回给用户亲手演示。

---

## M7 收尾功能（打包暂缓）

**用户决定（2026-10-16）：** 存储迁移允许只改快照的存放位置；许可证按登录会话数算；审计日志页做简单版；**先不走打包流程**，用户在自己电脑上验证没问题后再定打包。详见 requirements 第 11 节。**排期：** M7-1 ∥ M7-2 ∥ M7-3 → M7-4 验收 → 用户验证 → M8 打包交付。

### [x] M7-1 许可证（commit 1bbc87e）
- **范围：** requirements 第 11 节"许可证"：install_id（首次启动生成，存 system_settings）、导入和查看接口、Ed25519 验签（兼容 `../bak/doclite-license` 签发的 .lic 格式，`hardware_id` = install_id）、登录和每个请求的席位与到期检查、到期提醒；前端"系统 → 许可证"页（替换占位页）、登录页的错误提示、到期提醒条。开发和测试用的密钥对：私钥只放测试数据或 scratchpad，**正式公钥由用户提供**，先留配置位置。
- **完成标志：** API 测试：没许可证只有 admin 能登录、导入（签名错、install_id 不符、过期）、席位满拒绝、同人两处登录算 2、30 分钟无活动不计、admin 总能登录、到期后已登录的请求被拒、导入新证立即恢复、权限表；截图脚本新建一个 `m7-license.mjs`。
- **前置：** M5、M6。

- **结果：** 三项检查通过（server、client 含 `GOOS=windows`、web）；`m7-license.mjs` 7/7、`m0.mjs` 13/13；`bak/doclite-license` 未留任何文件。
- **做法：** `internal/license`：.lic 兼容上一版签发工具——签名签的是 payload 重新序列化的规范 JSON（字段按名排序、紧凑、serde_json 转义规则、chrono 时间格式），`lic.go` 手写序列化复现；夹具 5 份（工具命令行签 1 份 + 按路径编译工具源码签 4 份，含整秒、毫秒、纳秒、特殊字符公司名）和工具算出的规范 JSON，逐字节比对。**install_id = `sha256:` + 64 位十六进制**（工具 `--hardware-id` 只收这种格式；总控同意），首次启动生成存 `system_settings.install_id`。公钥 `-ldflags "-X doclite/server/internal/license.publicKey=<pem 中间一行或 32 字节 base64>"`，无环境变量覆盖；没编进去 = 开发版不检查；值不对拒绝启动。接口 `GET/PUT /api/system/license`（PUT 体 `{"license":"<全文>"}`，导入、替换写审计 `target_type=license`、`action=import|replace`；相同内容不动；开发版 409 `invalid_state`）。错误码：403 `license_missing`、`license_expired`、`license_seats_full`（details 带 max_users、online_sessions）；400 `invalid_license`（details.reason format|signature）、`license_mismatch`、`license_file_expired`。登录事务里（锁住用户行后）取咨询锁 (6011,0) 数在线会话；admin（内置角色）不受限但计数；密码错仍先 401；到期后非 admin 每个请求 403（只看内存）；SSE 复核会话时更新 last_seen_at（已有，加了测试）。`me` 加可选 `license_notice {status, expires_at, days_left}`，给有 system.license 菜单的人。前端 `LicenseView.vue`、`LicenseBanner.vue`、登录页提示、全局处理 `license_expired`/`license_missing` 回登录页；客户端上传队列、热文件夹、重扫遇到这两个码和 401 一样暂停。
- **遗留：** 多个 server 同库时导入后其他进程要重启才生效（按单进程设计）；被许可证拒的旧会话不撤销，30 分钟后自然不计；正式构建的 Windows 实测随 M8。requirements 第 8 节接口和错误码表待补（M7-4）。
- **须知：** 用户要用签发工具 `keygen` 生成正式密钥对（`backup-key` 加密备份私钥），`public.pem` 在 M8 写进构建脚本；签发：许可证页复制 install_id → `doclite-license issue --hardware-id <install_id> --max-users N --duration 1y --company … --edition …`，续期 `renew`。测试用 `app.Options.License` 注入测试公钥和时钟，apitest 有 `InitLicense`。
### [x] M7-2 存储迁移（commit 291498b）
- **范围：** requirements 第 11 节"存储迁移"：`POST storage-profiles/{id}/migrate`（把这个存储里的原图和封面迁到目标存储）、进度查询、取消；后台任务 `storage_migrate`（复用 `internal/platform/jobs`），分批复制 → sha256 核对 → 改快照位置 → 写审计，断点续；迁移时照常上传；共用对象只复制一次；完成后原存储可停用。前端在"系统 → 存储配置"里加迁移按钮、进度和结果。
- **完成标志：** API 测试：端到端（两个桶，迁完新存储能读、原存储停用后照常看图和导出）、迁移中上传和重扫、中途重启续传、取消、核对不一致不改、共用对象、权限表；截图脚本新建 `m7-storage-migrate.mjs`。
- **前置：** M5、M6。

- **结果：** 三项检查通过；迁移测试 `-race` 多轮稳定：`TestStorageMigrate`（换前缀、换桶、共用对象只复制一次、看图和导出正常、迁空能停用、迁移中改存储配置 409）、`TestStorageMigrateWhileWorking`、`TestStorageMigrateCopyRace`（两种先后确定性构造）、`TestStorageMigrateMismatch`、`TestStorageMigrateCancelResume`、`TestPermsStorageMigrate`；`m7-storage-migrate.mjs` 5/5、`m0-storage.mjs` 3/3。一轮独立审查：无高，1 中（两个迁移占满执行槽、导出排不上）6 低，已改；第 8 条（失败清单给有 system.storage 菜单的人看各项目文件信息）总控接受。
- **做法：** `POST system/storage-profiles/{id}/migrate {target_profile_id}` → 201、`GET …/migrate`（最近一次，带 remaining 和失败清单）、`POST …/migrate/cancel`；列表每项带 `migration`、`incoming_migration` 摘要（不带失败清单）。**整个系统同时只有一个迁移**（409 `invalid_state`）。任务 `storage_migrate`，优先级 −1，最多 5 次；状态在 `payload`（源、目标、cancel、state：cursor、计数、失败清单、audit_mark=建任务时的 max(audit_logs.id)）。一页 32 个对象按 storage_key、4 个 worker：读源到 `TMP_DIR/migrate/` 同时算 sha256 核对 → 写目标（key = 目标前缀 + `<项目编码>/<file_id>/v<n>.<ext>`）→ 读回核对 → 短事务 `UPDATE … WHERE 源、key、sha256、大小` 改位置并逐快照写审计；可重试错误单个对象内 1/4/16 秒退避重试 3 次。改位置事务加锁：job 行 FOR SHARE → 目标存储行 FOR KEY SHARE → 内容锁（项目 + sha256，升序）→ 快照行；取消接口 job 行 FOR NO KEY UPDATE（取消返回后不再改快照）。复制改为拿存储行后再拿内容锁、锁内重读当前快照（内容锁挪到 `project.LockContent`），重读后存储变了再对新存储行拿 FOR KEY SHARE（"内容锁最后拿"的例外，已写进注释和 requirements 3.6）。设默认对旧默认行改 FOR UPDATE，迁移期间不会再有快照写进源存储。审计：每快照 `file_snapshot/storage_migrate`；开始、取消、结束 `storage_profile/migrate_start|migrate_cancel|migrate_end`。不删源对象。失败清单最多 200 个对象、每个最多 20 个快照（带 snapshot_count）。前端存储配置页：迁移对话框、进度、取消、结果和失败详情、"正在迁入"。
- **遗留：** 导出过的存储永远只能停用、不能删（`export_tasks.storage_profile_id` 外键，M5-2 原规则）。运维顺序（结果面板、README、requirements 5.4 都写了）：迁完先改只读（旧导出物仍能下载、到期清理照常）→ 等导出物到期被清理 → 再停用。只能识别"地址、桶、前缀都相同"的同一目标；迁移执行期间导出并发从 2 降到 1；没测大规模性能。
- **须知：** doclite_dev 里有存储「M7-2 迁移演示·源」（已迁空停用）和「·目标」（桶 `doclite-migrate-test`，75 个快照），DEMO-A「M7-2 迁移演示」；SeaweedFS 两个演示前缀下的对象不删。测试第二个桶用 `TEST_S3_BUCKET2`（README）。`app.Options.StorageMigrate`（只给测试调每页大小、并行数、退避）。
### [x] M7-3 审计日志页、上传拒绝罕见格式（commit c75fd18）
- **范围：** ① 审计日志查询接口（时间、操作人、target_type、action、项目筛选，按 id 倒序游标分页）和"系统 → 审计日志"页（替换占位页），显示可读的操作说明；② 上传时按文件头拒绝导出不了的罕见格式（`shared/imagehdr`，服务端上传和客户端、浏览器上传前的检查都用它）。
- **完成标志：** API 测试（筛选、分页、权限表、10 万行审计时的耗时）；罕见格式的样本被拒、常见格式不受影响；截图脚本新建 `m7-audit.mjs`。
- **前置：** M5、M6。

- **结果：** server、shared、client（含 `GOOS=windows`）、`-tags perf` vet、web 检查都过；`m7-audit.mjs` 5/5、`m1-files.mjs` 10/10；`TestPerfAudit`（10 万条，含 3 万条迁移）17 种筛选中位数 0.7–7 ms（目标 200），不加索引。
- **做法：** ① `GET /api/system/audit-logs?from=&to=&operator_id=&project_id=&target_type=&action=&limit=&cursor=` → `{items, next_cursor}`（id 倒序游标，limit 默认 50、上限 200，`[from, to)` RFC 3339；时间先在主键上二分换成 id 范围、两头各放宽 1 小时，再按 created_at 精确过滤；一页一条 SQL 带操作人、项目）；`GET /api/system/audit-logs/filter-options`（全部用户含停用、全部项目含已删除）。菜单 `system.audit`。前端 `AuditView.vue`（筛选同步到地址栏、加载更多、展开看前后差异），翻译集中在 `web/src/lib/audit.ts`（9 类对象、21 种动作 + license import/replace + file_snapshot/storage_migrate，不认识的原样显示）。② `shared/imagehdr.ParseUpload`（规则在 `encoding.go`，`Parse` 不变）：拒绝导出做不了的编码——JPEG 无损、分层、算术编码、非 8 位、分量数不是 1/3/4；TIFF 的 JPEG2000、JBIG 等压缩、非常规位数、浮点、CIELab、非 JPEG 的 YCbCr、找不到完整 JPEG 的旧式 6、JPEG 压缩又分平面或带透明等。server 上传、重扫和客户端上传队列、壳里重扫共用，400 `invalid_image`（"不支持的图片格式（…），请换个保存格式重扫"），客户端被拒的不发请求、不重试。`TestUploadCheckMatchesExport` 核对四个目录全部样本：导出不支持 ⇔ 上传拒绝。
- **遗留：** 客户端看不了但导出能做的（不拒，客户端没封面、不能切块）：2、4 位 TIFF、非 JPEG 的 CMYK TIFF、灰度带透明 TIFF、非 JPEG 的分平面 TIFF、CCITT MH、4 分量无 Adobe APP14 的 JPEG。反过来分平面 JPEG TIFF 客户端能看但导出不行，现在上传被拒（已入库的不受影响）。时间筛选假设写审计的事务不超过 1 小时（M7-2 要短事务）；100 万条时全表扫估计约 70 ms。README 第 88 行"审计没有读接口"过时、requirements 第 8 节接口表待补（M7-4）。
- **须知：** `m7-audit.mjs` 每跑一次在 DEMO-A 留一个已软删除的「截图验证 M7-3 审计 <时间>」文件夹。M7-2 的开始、结束、取消动作名定下后补进 `web/src/lib/audit.ts` 的 `AUDIT_ACTIONS` / `ACTION_LABELS`。
### [x] M7-4 收尾验收（commit 5a9bdaf）
- **范围：** M7-1 到 M7-3 合并后，全部截图脚本（浏览器和壳模式）、`--smoke`、API 测试再跑一遍；整理给用户的本机试用说明。
- **前置：** M7-1、M7-2、M7-3。
- **结果：** server（API 测试 82 个、单元测试 31 个）、shared（20 个）、client（含 `GOOS=windows` vet 和交叉编译）、`npm run build`、`wails3 package` 全过；**截图脚本 26 个 225/225**（浏览器、devshell 壳模式、局域网 preview；m2-accept 新建「M2 验收演示 2026-10-16 M7-4」，m3-accept 用试跑模式）；`--smoke` cold、warm 各 24/24；server 日志无 ERROR、5xx。perf：建导出任务第 1 遍（机器忙）中位数 1.036 s 超线，第 2 遍 968 ms，其余都在目标内（我的审核 110–132、看板 46–51、预检 49–95、交付后变更 301–388 ms、审计 0.7–10 ms）→ 总控把这一项的判失败线放宽到 1.5 秒（用户已接受、正式硬件重测）。跨任务：开发版全部演示账号能登录；审计页对迁移、许可证的中文说明正确；带测试公钥的构建连临时克隆库：未导入只有 admin 角色能登录、导入 50 席后都能登录、换 3 席后第 4 个 `license_seats_full`、admin 照样能登录（临时库已删）。m2-accept 200 MB TIFF：壳里切 388 块 978 ms、峰值 1073 MiB。
- **修了什么：** 前端、客户端、服务端没发现 bug；脚本：`m7-audit` 的迁移假数据改成实际格式、多个脚本另存截图改为跟 `--out` 走、`m2-accept` G4 默认名改为 `a4-g4-1bit.tif`；"Windows 在 M7"改为 M8；README 开头加"本机试用"、测试个数、后台任务一节改名"导出、存储迁移"。
- **遗留：** doclite_dev 有三个「M2 验收演示 …」（不带后缀、M6-4、M7-4，各有一页驳回的「盒 04/IMG_0003」），「客户端自检」下多个自检文件夹；`doclite_test` 下 12 个没人连的 `doclite_test_<随机>` 克隆库可手工删；许可证页"当前在线"可能超过席位数（admin 不受限），可加一句说明；devshell 页面取消请求时记 WARN；seed:demo 不建 `demo_reviewer2`。M8：Windows 验证项、正式公钥写进构建脚本、`wails3` 不在 PATH（用 `~/go/bin/wails3`）。

### [x] M7-5 模块独立：去掉 shared，server 只提供接口，web 单独启动（commit c998548）
**用户决定（2026-10-16）：** server、web、client 三个独立模块，代码上互不依赖，为以后拆仓库做准备；web 本地开发单独启动，部署时是单独的 nginx 容器（requirements 第 1 节）。
- **范围：** ① `shared/archiveno` → 服务端归类模块下的独立小包；`shared/names` → 服务端 `platform/`；`shared/imagehdr` → 服务端、客户端各一份（只用标准库，不依赖各自的其他模块）；删掉 `shared/`、`go.work`、`go.work.sum`，server 和 client 各自独立编译、能 `go mod tidy`。② server 去掉 `WEB_DIR` 托管网页，只提供 `/api`。③ web 自成一体：截图脚本和 seed 脚本用 web 自己的样本（不再读 `server/testdata/samples`），本地试用、截图脚本的 `--base` 改成 vite（dev 或 preview）。④ 更新 CLAUDE.md、README（本机试用：分别启动 server 和 web）。
- **完成标志：** 三项检查和全部测试通过；截图脚本抽跑（m0、m1-files、m4-export）以 vite preview 为入口通过。

- **结果：** server、client 在 `GOWORK=off` 下三项检查全过，`go mod tidy` 没升版本；`npm run build`、`wails3 package` 过；以 vite preview 为入口 m0 13/13、m1-files 10/10、m4-export 13/13、m7-audit 5/5；server 日志无 ERROR、5xx。
- **做法：** `shared/names` → `server/internal/platform/names`；`shared/archiveno` → `server/internal/platform/archiveno`（project 也用，自带禁用字符常量，只依赖标准库）；`shared/imagehdr` → `server/internal/platform/imagehdr` 和 `client/internal/imagehdr` 各一份（代码相同，开头写明另一份在哪、改动两边同步、拒收以 server 为准）。删掉 `shared/`、`go.work`、`go.work.sum`。样本：`client/testdata/samples` 全量副本、`client/internal/imgdecode/testdata` 和 `server/internal/export/bundle/testdata` 互补夹具、`web/scripts/samples`（截图要的 8 个 + `encoding/` 2 个罕见编码）。server 去掉 `WEB_DIR`（配置、`httpx/web.go`、测试），`/api` 以外一律 JSON 404。vite 默认监听 `127.0.0.1`（本机 localhost 只监听 ::1）。CLAUDE.md 加"三个模块"一节；README 改成分别启动 server 和 web；requirements 1.2 容器说明改为 web（nginx）+ server（只提供 /api）。
- **须知：** server `cd server && go run ./cmd/server`（9080 只有 `/api`）；web `npm run dev`（5173）或 `npm run build && npm run preview`（4173），都把 `/api` 和实时推送转给 `DOCLITE_SERVER`（默认 9080）；并行任务 `DOCLITE_SERVER=http://127.0.0.1:2908x npm run preview -- --port 2417x --strictPort`；截图脚本 `--base` 用 web 的地址。imagehdr 改一份要同步另一份。
### [x] M7-6 客户端界面随客户端打包（web 产物按版本嵌入）、桥加固（commit 35cfd79）
**用户决定（2026-10-16）：** 先做了"界面跟 web 服务走"（7b80b77，未合并），审查出 1 高 1 中 8 低；用户问成熟产品的做法后改为**随客户端打包、版本跟客户端走**（Element 的做法），web 仍是独立模块（requirements 第 1 节）。
- **范围：** 去掉网页转发和网页缓存（`internal/webassets`）；web 构建出带版本号的产物包，client 用 `client/WEB_VERSION` 指定版本、打包时嵌入，不依赖 web 源码；客户端地址是 web 服务入口，只经它访问 `/api`；保留客户端自带的连接、连不上、升级页，能力协商，`client/BRIDGE.md`；加固（两种方式都要的）：`/wails/runtime` 白名单、改地址系统确认、升级页只信探测结果、导航保护失败就关闭、网页按能力判断、错误不带本机路径。
- **完成标志：** client 检查和测试；打包不需要 web 源码（只要产物包）；自检、壳模式截图在远程环境下跑通。

- **结果：** client 检查（含 `GOOS=windows`）和测试、`npm run build`、`npm run release`、`wails3 package` 过；只留产物包（web 目录挪走）用 `DOCLITE_WEB_ARTIFACT` 能打包，版本不对、找不到包时构建失败并提示；自检（本机旧环境）cold、warm 各 29 步全过，地址填 vite 或 server 都行；壳模式截图 m1-shell（10）、m1-cache、m1-scan、m1-organize、m2-rescan、m2-viewer、m2-review 全过。审查（针对"界面跟 web 服务走"版）1 高 1 中 8 低：两种方式都要的已改，只属于远程加载的（M2、L1、L2、L3、L6）随方案取消。
- **做法：** web `npm run release` → `web/release/doclite-web-<版本>.tar.gz`（manifest.json + dist/，自写 ustar+gzip）；`client/WEB_VERSION`（0.1.0）指定版本，`client/cmd/webartifact` 按 `DOCLITE_WEB_ARTIFACT` 或 `../web/release/…` 取包、核对清单、安全解包到 `client/frontend/`（不提交）再 embed；`client/VERSION`（0.2.0）。资产服务器：嵌入的 dist（无扩展名回退 index.html）、`/shell/` 关口页、`/shell/img/`、`/wails/`；`/api/` 404；删旧 `web-cache`。探测只要 `GET /api/health`，再不带会话 `GET /api/me` 识别 426（server 没有 `/api/shell/latest`）。开发构建才认 `FRONTEND_DEVSERVER_URL`。`shell_info` 带 `web_version`，"关于"显示两个版本。加固：`internal/shell/runtimeguard.go`（`/wails/runtime` 只许 POST + JSON、无查询串，只放行 Call 的 `Bridge.Invoke` 和 CancelCall，分块先拼再验）；改地址弹系统确认（首次、地址不变、`--smoke` 不弹）；升级页只信探测；macOS 导航保护只许 `wails://localhost`，装不上就只给 `/shell/`；网页按能力 `shellHas` 判断，缺能力提示升级客户端；internal 错误不给页面本机路径（`proxy.InternalDetail`）。`client/BRIDGE.md` 是 web 和 client 的唯一约定。
- **遗留：** 确认框没在真机上点过（会抢焦点）；Windows 上确认框、白名单、Origin 检查只跑了 vet（M8）；开发构建接 vite 热更新没实际跑过；server 没有 `/api/shell/latest`（自动更新时做，M8）。
- **须知：** 打包：`cd web && npm run release` → `cd client && wails3 package`；升级界面：改 `web/package.json` 版本、`npm run release`、改 `client/WEB_VERSION`、重新打包。开发：`cd web && DOCLITE_SERVER=http://127.0.0.1:9080 npm run dev`，`cd client && wails3 task build:dev`，`FRONTEND_DEVSERVER_URL=http://127.0.0.1:5173 bin/Doclite`。客户端地址填 web 入口或 server 都行。截图用 devshell：`go run ./cmd/devshell -web <vite地址> …`。
### [x] M7-7 开发环境改连远程（commit a635003）
**背景（用户 2026-10-16）：** 开发用的 PostgreSQL 18.6 和 SeaweedFS 4.48 搬到用户的公网云服务器（43 ms、出口 6 Mbps；同实例有用户的 castoon 业务库，不能碰）；本机的 Doclite 库和 SeaweedFS 已清掉。用户的跑法：平时只跑改到的模块，定版本前跑一次完整的。
- **结果：** 完整测试 `cd server && go test -timeout 60m ./...` 8–11 分钟，81 个 API 测试过 80 个（`TestStorageMigrate` 失败：远程新建的桶 `doclite-migrate-test` 写入返回 InternalError，服务器侧问题）；单个模块（`-run 'Review|Rescan'`）88 秒全过。
- **做法：** 端口用尽的根因：导出、迁移测试里转发 S3 的代理用了 `http.DefaultTransport`，本机环境变量 `http_proxy=127.0.0.1:7897`（Clash）把请求绕回代理自己，形成死循环（一次运行新建 2.5 万个连接）→ 改直连；测试的 HTTP 统一用 `testTransport`（每主机 64 个空闲连接、不走代理）。每个测试连接池最多 10 个（3 个会互相等死，`TestCatalogLinkRace` 卡住即此），建库删库池 4 个。`cleanup_test.go`：测试开始时清超过 6 小时、没人连的 `doclite_test_<时间8位><随机8位>` 库，和日期早于今天的 `apitest/<日期>/` 前缀。每个测试结束并行删自己的 S3 前缀。`TestStorageConnection`、`TestCatalogLinkDoesNotBlockReview` 的时限按慢网放宽（断言意思不变）。CLAUDE.md、README：开发环境改为远程、两种跑法、各模块的 `-run` 写法；"完成前必须通过"改为单元测试 + 改到的模块的 API 测试，定版本前跑完整的。
- **遗留：** 远程桶 `doclite-migrate-test` 写不进去（待用户在服务器上看 SeaweedFS 的卷）；被杀的测试可能留下没完成的分片上传；旧迁移哈希的模板库不清理；可让用户把远程 IP 加进 Clash 的排除地址。
- **须知：** 平时 `go test ./internal/...`（几秒）+ `go test -run '<模块>' ./apitest/`；定版本前 `go test -timeout 60m ./...`；`-parallel` 不超过 4；不跑 `-tags perf`；测试里不要用 `http.Get` 和默认 Transport（Clash）。

### [x] M7-8 完整回归验证（中途停止）
- 用户停掉了；只合了它做完的测试相关改动（commit b97f4a0）：自检加 `runtime_guard` 一步（打包的客户端里核对非白名单的运行时调用被 403）；`m0-storage`、`m7-storage-migrate` 按"默认"标记找存储，不写死名字。完整回归改由用户用验收清单（`docs/acceptance-checklist.md`，M7-9，180 条，全部在客户端里）让 Codex 点击验证。

### [x] M7-9 功能验收清单（commit 1554e1d）
- `docs/acceptance-checklist.md`：18 节 180 条，全部在客户端里操作（服务器地址 `http://127.0.0.1:9080`），会改数据的用「验收-MMDD」前缀，附现做样本的脚本和结果表。写清单时发现的小问题（待修）：多页 TIFF 和文件超限的提示文字重复；对比两个旧版本时角标 `v1 · v1`；"没有DPI 不足的文件"少空格；导出预检问题清单只显示 3 页（需求 5 页）——已在 M7-12 修好。

### [x] M7-10 server、client 的 Makefile（commit 193e55b）
- `server/Makefile`、`client/Makefile` 各有 `make build`、`make run`（用户要求只要这两个）。

### [x] M7-11 客户端设置页、侧栏可收起（commit 1740717）
- **用户要求（2026-10-17）：** 客户端要有设置页（缓存、本机目录、服务器地址等）；左侧菜单能收起；各页顶部页头不动；/scan 顶部去掉缓存摘要（在设置页看）。
- **做法：** `/settings`（只在客户端里有入口，按能力显示）：服务器（地址、`/api/health` 连通和耗时、服务端版本、修改地址）、账号（退出登录，`useLogout` 共用）、本机存储（数据目录、图片缓存、上传队列四个计数和重试失败、日志目录，都能"在访达中打开"）、热文件夹（状态、去扫描上传设置）、关于（客户端版本、界面版本、系统和架构、复制诊断信息，不含令牌和 Cookie）。新能力 `settings`：`local_dirs`、`open_local_dir {dir}`（只认 data、logs、cache，路径由壳算，`--smoke` 时不打开）；`shell_info` 加 `arch`、`os_version`；托盘"设置…"发 `tray:open-settings`。删掉 AboutDialog、ImageCacheDialog、ImageCachePanel 的 compact 用法。侧栏收起：56px 图标栏、悬停提示、项目切换器显示编码、用户区只剩头像、⌘B / Ctrl+B，状态存 localStorage `doclite.sidebar.collapsed`。
- **结果：** client 检查和测试、web build 和 release、`make build` 过；m1-shell 14/14（新加 5 张）、m1-cache 4/4、m1-scan 8/8、m0 13/13；自检 cold 30 步全过（含新的 `settings_page`）。
- **遗留：** 托盘"设置…"和真的打开访达没在真机上点过；Windows 上 `OpenFileManager`、系统版本显示待实测；加了新能力但 `client/VERSION` 仍是 0.2.0，发版时升。

### [x] M7-12 修验收清单发现的 4 个小问题（commit 6480f4f）
- server `file/receive.go`：多页 TIFF、不支持的格式的错误说明不再追加重复的一段；web `uploads.ts`：文件太大不再加"文件太大："前缀（server 原文已有）；`ReviewView.vue`：自选两个版本对比时非当前版本角标只显示 `v<n>`，"没有 DPI 不足的文件"补空格；`NewExportPanel.vue`：预检问题清单显示前 5 页。
- **结果：** server gofmt、vet、单元测试、`Folder|Upload|TestPermsFiles` API 测试过；web build、release 过；客户端 `make build` 过。改了 server，9080 要重启才生效。

## M8 打包交付（暂缓，等用户验证后再定）

**已定：** 交付就是客户端（Windows 安装包，界面在客户端里），**不提供网页服务和浏览器访问**（用户 2026-10-17，取代 10-16"web 是单独的 nginx 容器"）；服务器上的 compose 是 server、PostgreSQL、SeaweedFS 三个服务；客户端直连 server 的 `/api`。

原上一版的 M5：Docker 镜像和 compose、install.ps1、backup.ps1（封面必须备份）、离线交付包、客户端自动更新、export-tree、SeaweedFS 4.45 复验、在用户的 Windows 上远程验收。requirements 第 11 节记了建议做法。

## M9 归类改成整个文件夹归档（用户 2026-10-18、19）

**已定**（requirements 2 节规则 3、4，5.5，5.9，9 节 2026-10-18、19；Mockup `doclite-project/doclite-catalog-redesign.html` v3.1）：只能整个文件夹归档，选盒子时每个直接子文件夹一件；归档后文件夹封存（可重扫）；要改走"解除封存 → 修改 → 重新归档"，绑定不断；条目只有未锁定 / 已锁定；归类全部操作只要 catalog。旧数据不管，开发库重建；演示数据精简到够功能测试。

### [x] M9-1 server：迁移 0004、归档和封存（commit 0163a81、5814a8f）
- **结果：** 全套测试通过（API 526 秒）；独立审查没有发现封存漏洞、死锁、状态表问题，提的 5 处小问题在 5814a8f 修好（folder_ids 去重、`file_cataloged` 改为跳过原因、断网重试先于封存检查、单次归档 ≤ 5 万页、`loose_files` 提示）。加锁做法写进 requirements 3.6。
- **须知：** 迁移 0004 把旧的未删除条目软删除、移出页（任何库都能执行）；修改中的件的页可以在文件目录里删，重新归档时移出；选中的文件夹有子文件夹就按上级处理，自己直接放的文件不归档。
- **遗留：** 客户端热文件夹往封存文件夹上传会得到 409 `folder_archived`（显示服务器的说明，按永久失败）；`files:check` 预检不报封存；`perf_test.go` 的造数据只改到满足新约束、没跑。
- 迁移 0004（加 `source_folder_id`、`source_status`、解除封存的人 / 时间 / 原因；done → draft、CHECK 改 draft / locked）。
- 新接口：`items:from-folders`（dry_run 预览）、`unseal`、`reseal-preview`、`reseal`；`DELETE` 即撤销归档；锁定前置加"不在修改中"、必填在锁定时查；解锁只要 catalog；批量锁定。去掉 `POST archive-categories/{id}/items`、`mark-done`、`back-to-draft`、`PUT archive-items/{id}/files`。
- 文件目录的封存检查（409 `folder_archived`，覆盖 5.5 列的全部写操作，重扫、审核、改备注放行）；children 和 `GET folders/{id}` 带归档信息；导出预检 `source_modifying`；看板归档状态；事件（folders.changed 带来源文件夹）。
- 测试：重写归类的 API 测试（归档预览和确认、跳过原因、封存挡住各写操作、解除和重新归档的对比、锁定解锁、权限表）；并发测试"同一文件夹同时归档和上传"。属于风险较高的服务端改动，合并前做一轮独立审查。

### [x] M9-2 web：归类页双栏、文件目录的封存提示（commit 12e0d79、8c8b0e2）
- **结果：** 按 Mockup v3.1 实现；和 Mockup 的差别：修改统一在 /files 做（归类页左栏只浏览）、可以归档到任何非根节点、件列表双击打开（单击勾选）。新加 `GET projects/{pid}/archive-items:modifying` 给"修改中 n 件"用。m9-catalog 截图 13/13，web build、release、客户端 make build 过。
- **遗留：** smoke-flow 新流程没跑过客户端 `--smoke`；横条步骤编号 ①②③ 在 Windows 字体下要看一眼；1366 宽能用但偏挤（树的节点名会截断）。
- /catalog 按 requirements 5.9 界面一节重写（左文件目录、右归档目录、归档预览、解除封存、重新归档对比、"修改中 n 件"）；去掉待归类池、页序条、按页挂接。
- /files：封存和修改中的横条、按钮置灰、拖入时的说明；/review、看板、导出预检的文字跟着改（锁定、未归档、来源修改中）。
- web build、release，客户端重新编译；改写归类的截图脚本（一个主流程即可），删掉不再适用的。

### [x] M9-3 开发库重建、精简演示数据（脚本 commit 80105b0；开发库 2026-10-19 重建）
- **结果（脚本）：** `npm run seed` 一个脚本造全部：9 个演示账号和授权、DEMO-A 44 页（盒 001 17 页、盒 002 19 页、格式样本 8 个）、审核（通过 10、驳回 2、待审 5）、归类树、盒 001 前 3 件已归档（0001 已锁定）；DEMO-B 空。临时库上跑两次，第二次不重复。删掉 seed-demo、m3-demo、m4-demo、m1-files、m4-export；改了 m3-dashboard、m3-catalog-info、m1-organize。
- **结果（重建）：** 2026-10-19 删掉重建 `doclite_dev`，新 server 执行迁移 0001–0004、建 admin，`npm run seed` 约 1.5 分钟造完（44 页；通过 10、驳回 2、待审 5、待分配 27；已归档 9 页、3 件，锁定 1 件）。
- **收尾（2026-10-19）：** m2-viewer、m2-viewer-lan、m1-accept、m2-accept 改用 seed 的数据，缺的样本（含 200 MB TIFF）脚本自己在项目里建，建议在临时库上跑；各在临时库上跑通（a9c16bf、75698f2）。客户端 `--smoke` 按新流程全部跑法通过，img_cache 默认跳过没有封面的文件夹（fec8f77）。
- 用户同意删掉重建 `doclite_dev`（只动这个库；动手前告诉用户，用户的 9080 要停一下再起）。
- 一个脚本造全部演示数据（取代 seed:demo + m3/m4 演示 + seed:files 的大数据），总共约 40 页：
  - 账号同现在（admin + demo_*），授权全部在脚本里做（不再手工补 demo_reviewer2 等）；
  - DEMO-A：「2025 文书档案 / 盒 WS-2025-001」5 个子文件夹各 2–6 页；「盒 WS-2025-002」3 个子文件夹，另有一个带下级文件夹的（演示"跳过"）；「格式样本」放 scripts/samples 的几种 JPEG、PNG、TIFF；
  - 审核：盒 001 分给 demo_reviewer，部分通过、驳回 2 页（待重扫）、其余待审；盒 002 待分配；
  - 归类树：Z001 文书档案 › WS 文书 › 2025 › Y 永久 / D30 30 年 › BGS 办公室、CWK 财务科；盒 001 前 3 件已归档到 永久 › 办公室，其中 1 件已锁定（够导出试一下）；
  - DEMO-B：空项目（权限演示）。
- 不再造 2000 页的文件夹、200 MB 的 TIFF、1200 件的归类（不做性能测试）。README"可以拿来试的数据"和"演示账号"按新数据改。

### [x] M9-4 验收清单（commit 3774c76）
- **结果：** 第 10 节重写为 CAT-01…CAT-26，其他节的挂接、定稿、旧数据跟着改；共 183 条，结果表同步。数字是按清单推的，没在客户端里点过。
- `docs/acceptance-checklist.md` 归类一节按新流程重写（归档、封存挡住整理、解除封存、重新归档、锁定、导出），其他节里"挂接""定稿"的说法跟着改，数据改用 M9-3 的。

### [x] M9-5 看板简化（用户 2026-10-19，Mockup `doclite-project/doclite-dashboard-redesign.html` v2）
- **结果：** /dashboard 按 Mockup v2 重写：一行五个数（已上传 → 审核通过 → 已归档 → 已锁定 → 可导出，各一条单色进度条）+ 按文件夹的表（页数、审核通过、已归档、已锁定）；去掉 KPI 卡、"审核 × 归类"矩阵、多色进度条，删掉 KpiTiles、StatusMatrix、StackedBar。审核按页，归档、锁定、导出按件。seed 的 DEMO-A：44 页；通过 10（待分配 27、待审 5、驳回 2）；已归档 3 件 9 页；已锁定 1 / 3 件；可导出 1 件 3 页。
- **接口：** catalog-summary 的每组 counts 加 `items{total, locked, modifying, exportable, exportable_pages}`（按来源文件夹归组的未删除件；exportable 和导出预检勾"只导出审核通过的"时的就绪同一组条件，API 测试拿预检的就绪件数、页数核对）；children 每项加 `folder_count`、`archive`（和文件目录 children 的相同）。去掉了 `matrix` 和按文件数的 `exportable`（只有看板用）。多一次查询（按件的计数）和一次归档信息查询（两条 SQL）。
- **测试：** `TestCatalogSummary` 重写（修改中、档号为空、有驳回页的已锁定件、require_locked_item=false、整个归档成一件的文件夹自己的 direct_counts、children 的 archive）；归类模块的 API 测试、TestExportPrecheck、TestClientDisconnect 过。m3-dashboard 截图脚本 5/5（临时库，1440 和 1366 宽）。
- **须知：** 验收清单第 11 节改成 DASH-01…DASH-04（共 182 条）；DASH-03 的数字是按 CAT 各步推的，没在客户端里点过。`perf_test.go` 的看板断言（< 200 ms）没跑（远程不跑 perf）。

## M10 代码审查后的优化和清理（用户 2026-10-19）

**已定：** 用户看了审查结果（冗余、过度设计、性能、主题、命名）后说"优化下吧，用不到的、冗余代码都可以清理，包括冗余的单测"。交付只有客户端，所以只给浏览器用的上传、封面、TIFF 解码一起删；新增只加索引的迁移 0005。接口约定、表结构（除索引）没改。

### [x] M10-1 server 性能（commit b39bc57）
- **结果：** 看板和审核计数加进程内短时缓存（`platform/memo`，同一个键 5 秒内只算一次，键里带 `events.Bus.Version`，发事件后不会读到旧数）；迁移 0005 加 `archive_item_files (project_id, file_id)` 和 `file_reviews (project_id, reviewer_id) WHERE status='open'` 两个索引；删文件夹子树上限 1 万个文件（400，先数后锁）；连接池默认 20、`lock_timeout` 30 秒（55P03 → 503 `busy`）；我的审核改 DISTINCT ON；导出任务头按 job 缓存，不再每秒解压 payload；档号咨询锁一条语句拿完；file_logs 每 1 万条一批。
- **测试：** 相关模块 API 测试 448 秒通过。
- **遗留：** 导出明细分页仍要展开整个 payload（不改表没好办法）；导出 complete 失败后整体重来、导出预取没做。

### [x] M10-2 web 清理和去重（commit f60c1af）
- **结果：** 删掉只给浏览器用的上传、前端封面、浏览器 TIFF 解码（浏览器里提示"请在客户端中使用"，看图只显示封面），去掉 utif、pako；抽出 useFolderBrowser、useEventBatch、useSnapshotCompare、lib/original.ts、StreamStatus；`HANDLE_ALL` 代替位置参数 `true`；`isTauri` 改 `isShell`；修了许可证到期时非管理员弹两条提示。约 +1900 / −7300 行，dist 小约 17%。截图脚本删掉只测浏览器的几张，要上传的改用接口。
- **遗留：** `useMyReviews.ts` 没简化；m2-review-unseen（只看了封面）现在没有截图覆盖；`system.plugins` 占位页已在 M10-7 去掉。

### [x] M10-3 client 性能、清理、壳页配色（commit aa46dfe）
- **结果：** 上传队列库统计、取队首改走索引，启动时删 30 天前结束且本地文件已不在的行，KnownPaths 增量维护；热文件夹按目录增量扫描，60 秒全量兜底；封面先 2ⁿ 平均缩小再精缩（和切块共用代码）；图片缓存锁外做磁盘 I/O，删不掉的文件稍后再删、启动时清孤儿；批量入队一个事务；修了选文件夹上传会带上 Windows 隐藏和系统文件（共用 `upload.WalkImages`）；正式命令里不再有自检分支；壳页配色、字体、卡片宽度和 web 对齐。go test -race 通过，make build 通过。
- **遗留：** 批量入队仍逐个发 `upload:item`（web 只靠它刷新列表）；runtimeguard 的分块重组没删（文件操作的 file_ids 没上限，请求体可能超过 512 KB）。

### [x] M10-4 server 去重、精简执行器、统一命名（commit 288ec33）
- **结果：** 项目设置统一 `project.ParseSettings/ReadSettings`；重扫复用上传的入库流水线（`file.Staged`）；快照一个结构、一个 INSERT；公用 `db.ReadTx`、`httpx.QueryLimit/QueryUUID/MaxBatchIDs/InvalidState`、错误码常量、`names.OptionalText`、`platform/xslices`；删 14 个镜像请求结构；后台任务执行器去掉单实例咨询锁、keep、reaper（按 requirements 5.11 的"可简化"），启动时放回 running 一次；删 3 个没人设的环境变量和一批死代码；folder 的 Entry 改名 FolderFile，`SetReviewState` 改 `SetReviewStatusAndRound`。净少约 870 行。完整测试通过（API 595 秒）。
- **须知：** 没有单实例锁之后，几个 server 连同一个库都会执行后台任务，后起的会把先起的正在执行的导出放回队列；开发时只留一个执行，别的设 `JOB_CONCURRENCY=0`（README 已写）。存储备注现在也拒收控制字符；几处参数错误的提示文字略有变化。
- **遗留（接口/表约定，没动）：** `cancelled` 和 `canceled` 两种写法、`files:check` 的 `sha256/size`、布尔字段前缀、路径参数命名。

### [x] M10-5 web 主题统一（commit 73eff2c）
- **结果：** 新 token `--sealed`（紫）、`--modifying`（青，和 warn 的琥珀色分开）、`--canvas`、`--folder`，`--muted-foreground` 调深到 #666；归类状态统一用 `ARCHIVE_STATE`（未归档灰、已归档浅紫、已锁定实心紫、修改中浅青 + 铅笔），审计页也用它；新组件 StatusBadge、NativeSelect、StateBanner、FolderGlyph；按钮加 `success`、`modify` 变体；字号 `text-2xs`（11px）、`text-compact`（13px）；`shadow-outline`；删掉没开启的深色模式；按钮键盘焦点环统一。components/ui 以外写死的调色板颜色 0 处。m9-catalog 截图 13/13。总控补：shell.css 的 muted 同步 #666，审计里补 `done`、`cancelled` 的中文。
- **遗留：** 列表里"已锁定"的实心紫偏重，要调只改 `ARCHIVE_STATE.locked`；m3-dashboard 截图没跑（verify 库没有 seed 数据）。

### [x] M10-6 收尾验证（用户 2026-10-19）
- **结果：** `npm run release`、客户端 `make build`；server 起在 29080 连 `doclite_verify`，客户端 `--smoke`（后台模式、隔离数据目录，PAGES + 主流程五步，admin）31/31 通过，两次。
- **顺带修：** 执行器心跳和 Run 收尾之间的竞态（原来就有）：Run 刚在业务事务里把 job 改成 done、心跳正好更新不到 running 行，记了一条误报的 ERROR "job 已经不归这次执行了"；现在心跳更新不到时先看是不是这次执行自己已经 done。导出、存储迁移的 API 测试通过。
- **须知：** 用户的 9080 还是旧程序（14:32 启动），重启后会执行迁移 0005；样式问题用户最后统一验收。

### [x] M10-7 去掉"插件能力"占位菜单（用户 2026-10-19）
- **结果：** 迁移 0006 删掉菜单 `system.plugins`（role_menus 级联）；删 `auth.MenuSystemPlugins`、web 的占位路由、PlaceholderView、菜单图标；验收清单 LOGIN-05 去掉这一步。
- **其余 M10 遗留（用户 2026-10-19 定）：** 导出明细翻页、导出收尾失败整份重做，等有真实大数据再做；`cancelled`/`canceled` 不改。

### [x] M10-8 修 Codex 验收发现的问题（2026-10-20，commit c2c4bfb）
- **验收记录：** `docs/acceptance-results-2026-10-19.md`（Codex，不提交）：通过 136、失败 11、跳过 35。
- **结果：**
  - M10-2 带出的两处回退：看图状态栏恢复"客户端分块"（`viewerModeLabel`）、恢复 `web/scripts/samples/encoding/` 的两个拒收样本（FILE-21 准备用）；
  - STOR-03：存储表单 `novalidate`，所有字段的错误一起显示；
  - END-02：ConfirmDialog 执行中、已关闭时不再发 confirm，`confirmDelete` 防重复提交（按代码推断，没复现）；
  - 验收清单 LOGIN-04、SCAN-01、CLIENT-01…04、CLIENT-10…12 改成设置页的入口，FILE-03 注明"入库时间"列要够宽才显示。
- **不改：** FILE-03、CAT-02、DASH-04 的 4 件 14 页 vs 清单 3 件 9 页，是开发库数据漂移。
- **要人工的：** 悬停提示、托盘、拖放归档（CAT-05/06）、重置密码、停服务器的 RT-06/CLIENT-13。

### [x] M10-9 / M10-10 复测后的收尾（2026-10-24，commit ce76ce6、9219f2d）
- **复测（2026-10-21，Codex）：** M10-8 修的 13 项全部通过；托盘、拖放归档、重置密码、停启 server 也补测通过。
- **M10-9：** 清单 STOR-07 改成"空存储没有迁移到…"（界面本来就不显示，和 STOR-04 一致；默认存储的禁用原因在 STOR-01）。
- **M10-10：** `lib/title-tips.ts` 在 document 上接管所有 `title`，换成和 Tooltip 组件一样的气泡（300 ms，原生提示慢、样式不统一、
  在 WebView 里有时不出现，ASSIGN-02、CAT-02/11/20、DASH-02、RT-01 因此没验到）。各处照常写 `title`。

## M11 第二轮 review 后的优化（用户 2026-10-25）

四路只读 review（server、web、client、设计稿对照）：没有会弄坏数据的 bug，主要是远程库往返、事件引起的重取、重复代码。

### [x] M11-1 server（commit 8faea0c）
- **结果：**
  - 往返次数：批量移动 500 个文件从约 1000 次降到 2 次（撞名的 500 改成 409）；批量锁定只给第一条查原因；鉴权在 findSession 一起带出菜单码，每个请求少一次；上传入库约 21 次降到 13 次，`files:check` 3 次降到 2 次；重新归档去掉重复读，删掉 applyPages；审核、导出、条目详情、到期清理合并查询。
  - 加缓存：存储配置行、项目编码放进进程内缓存。
  - 去重复：授权条件去重；新包 `platform/pathcode`；删死代码；重复的 API 测试合并（现在 84 个）。
  - 迁移 0007：修改中条目的部分索引；`audit_logs.created_at` 的 BRIN 索引（审计按时间筛选去掉二分查找）。
  - 全套测试 7 分 12 秒通过。
- **新的公用函数：** `auth.ProjectAccessSQL`、`auth.IsAdminSQL`；`platform/pathcode`；file 的 `FolderPathSQL`、`FolderInfos`、`GetLiveFolder`、`LockProjectFiles`、`QueueLogs`、`HumanBytes`；`folder.QueueReviewStatus`；`storage.ForgetCache`。第一次用 `pgx.Batch`（同一事务里按顺序一次发出，锁的顺序不变）。
- **须知：** 存储配置只在本进程写操作提交后作废缓存，直接改库后要重启 server。
- **遗留：**
  - `UpdateItem` 仍在事务外读一次条目；单文件移动仍是两次查询；上传事务里的存储行锁、内容锁、复查还能合成一个 batch。
  - 批量移动挑名字时，Go 的 ToLower 和 PG 的 lower() 在少数字符上可能不一致，撞上了由唯一索引兜底返回 409。

### [x] M11-2 web（commit 8124694）
- **结果：**
  - 请求放大：待重扫只给看得见的行取封面，事件合批；文件夹树改成 refreshShown（收起的节点留着、记为过期）；归类页的 placements 只在涉及来源文件夹时才查；`useEventBatch` 的 burstMaxWaitMs 现在真正生效。
  - title-tips 修好"移开后写回旧提示"。
  - 统一：业务页改用 PageHeader（归类用 `dense`）；新组件 ErrorState、ViewModeToggle；新常量 USER_STATUS、PROJECT_STATUS；新 token `shadow-float`、`shadow-overlay`；`errorText` 助手。
  - 清理：删掉浏览器专用的下载分支、无用 CSS、过时注释。
- **遗留：** 归类页"n 待审"在文件从修改中的来源文件夹移走后，要等下一次刷新才更新。截图脚本没跑（没有测试库）。

### [x] M11-3 client（commit edcf6fe）
- **结果：**
  - 热文件夹：上传中被覆盖的文件不再漏传（新测试）；Start/Pause/Set 加操作锁。
  - 内存：TIFF 按位深估算内存，封面和切块共用 1.5 GiB 预算（`tiles/memory.go`）。
  - 缓存：Windows 上不再误删同路径的新缓存；索引写盘间隔改成 20 秒和 5 分钟。
  - 其他：没人等的切块放弃；封面响应退出；批量重试、提前上传各用一个事务；Windows 长路径加 `\\?\`；每天清理一次旧队列项。
- **遗留：**
  - 16 位彩色、A2 600dpi 这类超大图超出预算，不生成封面和切块，以后要做需要流式解码。
  - Windows 上逐个子目录监控可能导致改不了上层目录的名字，要在 Windows 上实测。
  - 批量入队逐项发事件，要 web 配合。
  - 桥字段命名只记录：三种 running，`file_count` 实际是条目数。

### 记录（用户 2026-10-25 定）
- **接口字段名不统一，先不改**（以后接口大调整时一起改）：
  - `files:check` 的 `sha256`/`size` 和其他地方的 `content_sha256`/`file_size`；
  - `LastReject.reasons` 和 `reject_reasons`；
  - `ProjectReviewer.id` 和 `reviewer_id`；
  - `subfolder_count`/`folder_count`/`child_count`；
  - license 的 `imported_by` 实际是显示名；
  - `not_ready_count` 和 `ready_item_count`。
- **要做（M11-4）：** 文件夹内调页序、文件名搜索和排序、扫描参数建议、存储卡片的用量。

### [x] M11-4 文件目录调页序、文件名搜索和排序（用户 2026-10-25，commit 8fe7b9f、ebf07c0）
- **接口：**
  - `PUT /api/folders/{id}/order {folder_file_ids}`：要写全文件夹里的文件；成功返回 204。错误：已封存 409 `folder_archived`；传的文件和现有的对不上 409 `conflict`；顺序没变就不写库。记一条审计 folder/reorder，挪动的页用最长递增子序列算，和重新归档的"调序"一致。
  - `GET /api/folders/{id}/search?q=&limit=`：搜这个文件夹和全部子文件夹，不分大小写，`% _` 按字面，limit 默认 100、最多 200，带 truncated。
- **界面：** /files 加了排列下拉（扫描顺序、文件名、入库时间，按人记住）；加了搜索框，结果列出位置，点了跳过去；加了"移到第…页"，不是按扫描顺序排、正在搜索、文件夹已封存时置灰并写原因。列表和详情里的页码按扫描顺序数（sort_no 会有空号）。
- **没做：** 拖放调序。FileGrid 是虚拟滚动的，原生拖放放不进去。
- **验收清单：** FILE-22 到 FILE-25。

### [x] M11-5 扫描参数建议、存储卡片用量（用户 2026-10-25，commit f7a24ab）
- **扫描参数建议：** 项目 settings 加 `scan_hint {color_mode, dpi, format}`（JSON 里的键，不改表），`GET /api/projects` 每项都带；在项目编辑里设置，/scan 的热文件夹卡片上显示；只是提示，不拦截上传。
- **存储用量：** 存储接口加 `snapshot_count`、`snapshot_bytes`，按快照统计，不算封面；卡片显示"已用 …（按快照统计）· n 个快照"。
- **验收清单：** PROJ-11、STOR-11、SCAN-11。
- **须知：** 迁移进行时存储页每 2 秒重取一次用量。

### [x] M11-6 存储用量的索引（用户 2026-10-26）
- 迁移 0008：`file_snapshots (storage_profile_id) INCLUDE (file_size)`，用量统计只读索引，不再扫整张快照表。
- **没做（用户 2026-10-26：情况不多，先不考虑）：** PDF 导出前的临时盘检查仍按"最大一件"算，没改成"最大一页"。

合并后完整测试通过（API 测试 469 秒）。web 已重新打包，client 已重新编译。

### [x] M11-7 上传支持 BMP、GIF、WebP（用户 2026-10-26）
- **做法：**
  - 文件头（`server/internal/platform/imagehdr`，客户端 `client/internal/imagehdr` 同步）：按魔数认 BMP（`BM`）、GIF（`GIF87a`/`GIF89a`）、WebP（`RIFF????WEBP`），新文件 `bmp.go`、`gif.go`、`webp.go`。宽高；DPI 只有 BMP 有（像素/米四舍五入，0 算没写）；颜色：BMP（≤ 8 位）、GIF 是调色板，调色板全是灰色按单通道算（1 位 bw、其余 gray），否则 color，WebP 都是 color；方向都按 1。mime `image/bmp`、`image/gif`、`image/webp`，key 扩展名 bmp、gif、webp（硬性规则 7）；`mime_type` 没有 CHECK，不改表。
  - 拒收：多帧 GIF（沿块数到第二个图像）、动画 WebP（VP8X 的动画标记、ANIM/ANMF 块）按多页（400，提示保存成单张）；Go 解码不了的写法 `ParseUpload` 按 `ErrUnsupportedEncoding` 拒（和 `x/image/bmp` 的 decodeConfig 一一对应）：BMP 文件头不是 40/108/124 字节（OS/2 等）、平面数不是 1、RLE / 位域（掩码不是默认 BGRA 的）/ 内嵌 JPEG、PNG、每像素不是 1/2/4/8/24/32 位、调色板项数超过位深、像素数据不紧跟在头和调色板后面；GIF 第一帧没占满画布；WebP 透明度标记和 ALPH 对不上、ALPH 配无损、ALPH 压缩方式不是 0/1。其余结构问题（没有调色板、LZW 码长不对、帧超出画布、VP8 不是关键帧、图像和画布尺寸不一致……）是 `invalid_image`。
  - 导出（`internal/export/bundle/decoded.go`）：三种都不能原样放，一律转换——整张解码（`x/image/bmp`、`image/gif`、`x/image/webp`），调色板仍是 Indexed（位深按项数取 1/2/4/8），其余 8 位 RGB（有损 WebP 的 YCbCr 按 `color.YCbCrToRGB`），有透明时和 PNG 一样写 8 位 SMask；受 `ConvertMemoryLimit`（BMP 按 4 字节/像素、调色板 1；GIF 1；WebP 有损 3、无损 8）。只看文件头就判"不支持"的和上传一致；原图包原样带 .bmp/.gif/.webp。
  - 客户端：`imgdecode` 解三种（封面、切块共用），切块内存估算加三种；上传、热文件夹、重扫的扩展名和系统对话框过滤加 .bmp .gif .webp；原图缓存扩展名；`smokeflow` 的加注释也认三种。web 只有审核详情的格式名（BMP、GIF、WebP）。
  - 样本：两边 `testdata/samples` 各加 9 个 40×56 的小文件（BMP 24 位 / 1 位 / 4 位灰，GIF 单帧 / 两帧，WebP 有损 / 有损带透明 / 无损带透明 / 动画，共约 11 KB，ImageMagick 7 + libwebp 生成，命令写在 README）；encoding 夹具加 8 个（reject-bmp-rle8、-rgb565、-os2，reject-gif-partial-frame，reject-webp-alpha-flag，accept-bmp-bitfields-v4、-topdown，accept-gif-gray）。
- **测试：** imagehdr 两边（样本表、`TestParseNewFormats`、`TestParseNewFormatErrors`、`TestParseUploadNewFormats`、夹具）；bundle 的 `TestDecodedFormats`（PDF 里的像素和解码器逐像素比较、SMask）、`TestUploadCheckMatchesExport` 覆盖新格式且对上传通过的真的转换一次；API：`TestUploadRareEncodings`（三种的宽高、DPI、颜色、mime、key，多帧 / 动画拒收）、`TestExportRunAndDownload`（加 BMP、GIF、WebP 各一页，PDF 和原图包）；客户端封面（`TestCoverSamples`）、切块（`TestTilesBMPGIFWebP`）、扩展名、上传前检查。
- **验收清单：** FILE-26（准备样本的脚本加了 `formats/`）；FILE-08、FILE-21 的提示原文跟着改了。
- **须知：**
  - web 的产物包在 worktree 里重新打过（版本仍是 0.1.0）；`web/release/` 不提交，合并后在主目录 `cd web && npm run release` 覆盖同版本的包，客户端再按 WEB_VERSION 取。
  - 32 位 BMP 用 V4/V5 文件头时 `x/image/bmp` 按文件里的 alpha 解；有的软件把 alpha 全写成 0，这种图看图和导出都会是全透明（铺白后是白页），和解码器的行为一致，没有特别处理。
  - GIF、WebP 的 DPI 为空，导出 PDF 按 300 DPI 算页面尺寸。
- **遗留（M11-8 已做）：** 热文件夹的"写完判定"只查 JPEG、PNG 的文件尾，BMP、GIF、WebP 和 TIFF 一样不查；项目的"扫描参数建议"里的格式仍只有 JPEG、PNG、TIFF（不在这次范围）。

### [x] M11-8 M11-7 的两项遗留（用户 2026-10-29）
- **热文件夹写完判定**（`client/internal/upload/settle.go`）：GIF 最后一个字节要是结束标记 `3B`；BMP 文件长度不短于文件头里写的长度（偏移 2，是 0 就不查）；WebP 不短于 RIFF 头的长度 + 8。只写了魔数或文件头开头几个字节的算不完整。TIFF 仍然不查。重扫件选文件后的检查用的是同一个函数。
- **扫描参数建议的格式**：加 BMP、GIF、WebP（server `ScanFormats`、web `SCAN_FORMATS`），项目编辑里的格式选项从 4 个变成 7 个。
- requirements 3.4、5.4、第 6 节"热文件夹"已同步。

## M12 修图（只在客户端处理）（用户 2026-10-30、11-01）

**已定**（requirements 5.12，2 节规则 2、5、11，4 节，9 节 2026-10-30、11-01；Mockup `doclite-project/doclite-image-editor.html` v1）：
- 处理项：旋转、纠斜、裁剪和去黑边、去噪点、背景白化、二值化。按固定顺序生效，每次从原图按全部参数生成。
- 存法：修好的图作为新版本上传（`edit` 快照）；恢复 = 追加 `restore` 快照、复用旧对象。不改表，迁移 0009 只加菜单 `image`。
- 输出：黑白存 1 位 PNG；JPEG 质量 95；TIFF 仍存 TIFF；其余存 PNG。
- 谁能修：不限制。入口：图像处理页、文件目录、审核台、待重扫。
- 状态：已驳回的修完回去再审，其余状态不变。
- server 仍不做图像处理（规则 11 不变）。

**排期：** M12-1 ∥ M12-2 → M12-3 → M12-4 → M12-5 → M12-6。M12-4、M12-5 要用户提供几十页真实扫描件（歪的、带黑边的、倒置的、发黄的、有噪点的、带红章的），用来调参数。

### [x] M12-1 server：修图和恢复接口、新菜单
- 迁移 0009：菜单 `image`（`/image`，sort_no 35），给 5 个内置角色。
- 快照要读写 `base_snapshot_id`（`Snapshot`、`snapshotColumns`、`InsertSnapshot`）。`InsertCopy` 不把它带到新文件。加常量 SnapshotEdit、SnapshotRestore、ActionEdit、ActionRestore。
- `POST files/{fid}/edit`、`POST files/{fid}/restore`（5.12）放在 review 模块：和重扫共用按文件的互斥，也共用分回审核人的逻辑。
- 查重加"当前版本的原图"：上传、`files:check`、重扫都要加。
- 读接口加字段：`snapshots` 加 base、parent、edit_ops、review；`files/batch` 加 snapshot_type。
- API 测试：
  - 修图：出新版本，核对 key 和扩展名、base、parent、edit_ops、日志；
  - 四种状态：已驳回的回去再审，含 skipped_reviewer；
  - 版本号不对 409 `conflict`；
  - 恢复：不复制对象；已是当前版本 409；存储停用 409；恢复后的 base；
  - 修过的页，原扫描件再上传 409 `duplicate_content`；
  - 复制修过的页：新文件的 base 为空；
  - 封存文件夹、锁定的件可以修，件上标"锁定后有新版本"；
  - 权限表：image、files、scan、review 能修，只有 catalog 的 403。
- 和重扫、审核有并发，合并前做一轮独立审查。
- **先读：** requirements 2、3.5、3.6、5.6、5.7、5.8、5.12；`server/internal/review/rescan.go`；`server/internal/file/{shared,upload,store}.go`。
- **结果**（f08c27f，2026-11-01）：
  - 重扫、修图、恢复共用 `review.addVersion`（按文件的互斥改名 `s.versions`）；修图、恢复在 `review/edit.go`。`file.ReceiveForm` 可指定最前面的必填字段。
  - **和 5.12 原文的出入（已同步 requirements）**：恢复和复制一样拿内容锁、锁内重读被恢复的那一版（存储迁移会改它的位置）；修图不拿。恢复的检查顺序：参数 → 文件 404 → snapshot_id 不是这个文件的 404 → 已是当前版本 409 invalid_state → 版本号 409 conflict → 存储停用 409。
  - 独立审查后补的：重扫 409 invalid_state 的 details 带 review_status 和当前版本的 version_no、snapshot_type；断网重试在当前版本或它的原图上比 upload_name 和 sha（修过的页重传原扫描件仍是 200）；edit_ops 里的 `\u0000`、不成对的代理项 400；恢复的请求脱离客户端断开；**批量通过加可选的 `snapshot_ids`**（`{file_id: snapshot_id}`，键要和 file_ids 一一对应，否则 400；有页的当前版本对不上整批 409 conflict、details.ids）【用户 2026-11-01 同意】。
  - 新增 API 测试 6 个（`image_edit_test.go`，`-run 'Image'`），菜单相关的 4 个旧测试同步；改到的模块和归类、导出的 API 测试都过了。
  - **给 M12-3**：snapshots 每版加 `base_snapshot_id`、`parent_snapshot_id`（string|null）、`edit_ops`（对象|null；copy 的是 `{source_file_id, source_snapshot_id}`，restore 的是 `{source_snapshot_id, source_version_no, settings?}`）、`review`（`{result, reject_reasons, comment, reviewer_id, reviewer_name, reviewed_at}`|null）；batch 每项加 `snapshot_type`。修图的错误码：400 invalid_input / invalid_image / invalid_cover / checksum_mismatch，404，409 conflict / storage_changed，413，415。web 的批量通过要带 snapshot_ids；/scan 待重扫按 409 details 区分"已重扫过"和"刚被修图后回去审核了"。
  - 遗留：迁移 0009 后侧栏就有"图像处理"，/image 页要到 M12-3 才有。

### [x] M12-2 client：处理引擎（手动的几项）
- **参数和生成**：参数模型（edit_ops 的 settings）；从原图生成：旋转、手动纠斜、裁剪和涂白。
- **编码**：
  - JPEG 质量 95，写 JFIF 的 DPI；
  - PNG 写 pHYs；1 位 PNG；
  - TIFF 用 Deflate，写 DPI。
  - 生成封面；内存预算和封面、切块共用。
- **预览**：缩小图长边约 2400，经取图协议给页面；同一张原图只解码一次。
- **保存**：生成后上传 `edit`，壳直接带会话，和重扫件一样；409 这类错误原样交给页面。
- **桥**：能力 `imageedit`，有预览、保存两条命令，写进 `client/BRIDGE.md`；批量和自动检测的命令在 M12-4 加。
- **单元测试**：
  - 几何：旋转、纠斜后的尺寸、裁剪坐标；
  - 输出格式的规则；
  - 写进去的 DPI，imagehdr 能读出来；
  - 同一组参数生成两次，结果一样。
- **完成标志：** client 的检查通过；用样本手工修几页，server 收下，看图和导出 PDF 都正常。
- **结果**（809f309，2026-11-01）：
  - 引擎 `client/internal/imageedit`（参数、几何、编码、内存估算）；壳 `internal/shell/imageedit.go`；上传 `upload.Client.Edit`（和上传队列共用 `send`）；`imagecache.FetchOriginal`；`tiles.Pixels`；桥错误加可选的 `code`。
  - 桥（能力 `imageedit`，BRIDGE.md "修图"一节）：`imageedit_preview {fileId, snapshotId, settings, beforeCrop?}` → 预览地址 `/shell/img/edit/<n>.jpg`、预览宽高、`full_width/full_height`（裁剪框的坐标系）、`output_*`、format、color_mode、dpi；`imageedit_save {fileId, snapshotId, expectedVersionNo, settings, batchId?}` → server 响应或原样的 error、格式、大小、sha、封面、各阶段耗时；事件 `imageedit:progress`。错误 code：not_found、invalid_settings、not_supported_yet、too_large、unsupported_format、unsupported、corrupt、canceled、superseded（预览）、busy（保存）、download_failed。`deskew.angle` 正数顺时针。
  - 输出：1 位结果写 1 位**灰度** PNG（Go 的 png 写成调色板，imagehdr 会记成彩色）；x/image/tiff 的编码器写假的 72 DPI、彩色带 alpha，所以 TIFF 是自写的（8 位灰度 / RGB，Deflate + 水平预测器，DPI 标签）。
  - 内存：和封面、切块共用 `tiles.MemoryBudget`（1.5 GiB），超了 `too_large`；预览的缩小图（最多 2 张，每张约 12 MB）常驻、不算预算。
  - 实测（M3 Pro，A4 300 dpi 彩色）：保存 JPEG 约 0.3 秒、TIFF 0.43 秒、**彩色 PNG 原图 2.4 秒**（Go 的 png 编码慢；办公电脑可能过 3 秒，少见，先不改，要提速就用 BestSpeed）；预览首次约 0.1 秒、之后每次约 0.05 秒。
  - **联调**（总控 2026-11-01，临时测试不提交）：18 种单页样本 × 3 组参数共 54 页，server 全部 201，mime、宽高、DPI、颜色都对；预签名地址下载的原图和封面 sha 一致；恢复 v1、v2 正确；归档、锁定后导出 PDF 和原图包都成功，PDF 里 JPEG 原样嵌入、1 位 PNG 和带预测器的 TIFF 像素逐行一致。
  - 遗留：ICC 和 EXIF 其他信息不保留；TIFF 横竖 DPI 不同时都写成 X；`cmd/devshell` 没有修图命令（M12-3 的截图脚本要模拟或接进去）；批量要"一批同时 2 页"，现在保存是全局只做一个（M12-4 改成按批调度）。

### [x] M12-3 web：修图窗口、版本页签、各处入口
- **修图窗口**：调整、版本、恢复、保存后的说明、各种出错提示。三个清理项（去噪点、背景白化、二值化）到 M12-5 再显示。
- **各处入口**：
  - /files：右键"修图…"，看原图对话框加"修图"；
  - /review：工具栏"修图"，键 E；
  - /scan 待重扫：加"修图"。
- **显示**：封面网格和详情标"已修图"；审核信息写"审的是 v2，当前 v3"。
- **截图和打包**：新写一个修图主流程的截图脚本；web build、release，客户端重新编译。
- **结果**（f300b1e，2026-11-01）：
  - 修图窗口 `web/src/components/imageedit/`（ImageEditDialog、EditStage 预览和框选、EditVersions 版本页签），桥的封装和参数摘要在 `lib/imageedit.ts`；入口在 /files（右键、看原图工具栏）、/review（工具栏、键 E）、/scan 待重扫；封面网格和详情标"已修图"，审核信息写"审的是 vX，当前 vY"；批量通过带 snapshot_ids；重扫 409 按 details.snapshot_type 区分提示。
  - 和 Mockup 的出入：版本页签不做"和当前版本对比"，点一版用 `imageedit_preview`（那一版、参数为空）看；按住空格看的是原图的预览；没有"100%"按钮（预览是缩小图）；已有裁剪框时再旋转，框跟着图转。已驳回页"保存后"写的审核人取 snapshots 里最近一次驳回的 review；锁定的件用 `GET files/{fid}/catalog` 的 item_status 判断，没加接口。
  - 截图脚本 `scripts/shots/m12-image-edit.mjs`（壳模式；修图两条命令在页面里用 canvas 模拟，保存真发到 server，版本、409、恢复是真实的）5/5；m2-review 14/14（顺带修了 waitReady 原来就有的竞争）、m2-rescan 2/2、m2-viewer 10/10。web 已 release（0.1.0），客户端已重新编译（`client/bin/Doclite`）。
  - 给 M12-4：修图窗口留了"自动"、"自动去黑边"的位置；`normalizeSettings`、`bridgeSettings` 原样保留 despeckle、whiten、binarize，`settingsSummary` 已能写这三项；devshell 没有修图命令，批量的截图也要在页面里模拟；修图窗口只在打开时渲染（为了盖住看原图对话框）。

### [x] M12-4 自动纠斜、自动去黑边、图像处理页
- **client**：
  - 自动纠斜、自动去黑边，用真实样本调参数；
  - 批量执行：同时只跑一批，一批里同时处理 2 页；批次记录存数据目录，能继续、能撤销，按页报进度；
  - 桥加自动检测和批量的命令。
- **web**：
  - /image 页：文件夹树、封面网格、筛选、批量面板、预览前 3 页、进度、最近一次批量和撤销；
  - /files 多选后"批量处理…"；
  - 修图窗口里的"自动"按钮。
- **完成标志：** 在样本上跑一遍，生成一个本地 HTML，把处理前后并排放，交给用户看。自动纠斜目视不歪，去黑边不切到字。
- **结果**（2026-11-02；桥约定 6977508，client 8d5eaac + 审查修复 86a9e17，web 40666a5，"已修图"按内容 f33ffad）：
  - **样本**：用户还没给真实扫描件，先用合成的 39 页 A4 公文扫描件（宋体正文、红头红章、歪 −8°～12.5°、各种黑边和底板、发黄发灰、噪点、空白页、照片、倒置；彩色 / 灰度 JPEG、TIFF、1 位 PNG、彩色 PNG）调参数。角度误差最大 0.10°；去黑边没有切到字、没有残留、没有漏掉或多给框；空白页、照片测不出（应该的）。缩小图上检测中位数 36 ms；A4 300 dpi 彩色 JPEG 一页批量处理（不含上传）中位数 0.32 秒，彩色 PNG 约 2.2 秒（Go 的 PNG 编码慢）。**拿到真实扫描件后要重调**（常量都在 `client/internal/imageedit/detect.go`）。
  - **client**：检测在 `internal/imageedit/detect.go`（纠斜：去掉连着图边的深色和红色、只留字大小的连通块，−15°～15° 投影，粗 0.5° 细 0.1°，峰值不到中位数 2 倍算测不出；去黑边：纸面亮度 75% 分位，纸外深色要占 4 成以上的行或列、纸边陡、是直线才给框，框不越过字），和预览同一张缩小图，窗口里"自动"和批量结果一样；每页合并在 `imageedit/batch.go`；批量执行器 `internal/imagebatch`（一批同时 2 页，记录在 `<数据目录>/imageedit/batches/`，最多 20 批；重启后 paused(closed)；401、换服务器暂停；派页时标 attempted，撤销时按 edit_ops.batch_id 到 server 上补回"server 已提交、本机没记上"的页）；桥命令在 `internal/shell/imagebatch.go`。真实 server 上跑过一批 10 页（done 6、unchanged 3、changed 1）再撤销，快照、batch_id、日志都对。独立审查发现的 5 个问题已修（86a9e17）。
  - **web**：/image 页 `web/src/views/image/`（文件夹树、子树的页、封面网格、筛选、批量面板、预览前 3 页、批次卡片：进度、暂停 / 继续、跳过和失败的页、重试、撤销）、/files 选择栏"批量处理…"、修图窗口的"自动""自动去黑边"；截图脚本 `scripts/shots/m12-image-batch.mjs`（批量在页面里模拟，edit、restore 真发到 server）7/7，m12-image-edit 5/5。
  - **"已修图"按内容**（用户 2026-11-02）：batch 每项加 `edited`（当前版本的原图不为空、sha 和原图不同）；恢复成原件（含撤销批量）不标"已修图"。requirements 5.7、5.12、8、9 节已同步。
  - 和 Mockup 的出入：树上的页数是直接放的页（不是子树合计）；打开文件夹默认全选（≤ 2000 页）；子树最多列 4000 页；封面上多了本批状态的小标；BatchPage 不带页名，界面把页名记在 localStorage（换台电脑写"这一批的第 n 页"）。
  - web 已 release（0.1.0），客户端已重新编译（`client/bin/Doclite`）。
  - 遗留：
    - 很暗、边很陡的书脊阴影，印到纸边的深色色带，可能被当成黑边；
    - 纠斜测不出、又放在黑底板上的歪纸，框会切掉一点纸角；
    - 方向（倒置、转 90°）不自动；
    - 纠斜补的角是白色，在发黄的纸上看得到白三角；
    - 426、许可证 403 不暂停这一批，按页记 failed；
    - 发 edit 前记录写盘失败时照样上传（只记日志）；
    - m1-organize 截图的 files-realtime、files-shell-upload 两张在 M12-4 之前就失败（不是这次改出来的），没查；
    - 子树逐层取 children，文件夹多时请求多（同时 4 个）。
  - 给 M12-5：三个清理项现在 `ParseOps`、`ParseSettings` 报 `not_supported_yet`；`Merge` 只处理旋转、纠斜、去黑边，三个清理项按 ops 直接写进 settings（`Same` 已经比较这三项）；`Generate` 的 `Prepare` 不能改二值化（输出格式、内存预算按传入的参数定），批量开二值化要先合进初始参数；检测在清理之前的图上做。

### [x] M12-5 去噪点、背景白化、二值化
- **client**：三项算法，用真实样本调参数；背景白化后红章仍是原色。
- **web**：修图窗口和批量面板显示这三项。
- **完成标志：** 同 M12-4，把样本处理前后的对比页交给用户看。
- **结果**（2026-11-02；桥约定 ce83cae，web 351aa99，client 4d2d69e）：
  - **client**：`internal/imageedit/cleanup.go`，在裁剪之后按 去噪点 → 背景白化 → 二值化 做，预览和保存同一套（尺寸按比例换算）。
    - 纸色估计（两项共用）：每格约 3 mm 取亮度 90% 分位以上的平均色，排除照片、大块深色和纠斜补的白角，插值成局部纸色。
    - 去噪点：比纸色暗 20% 的算墨，8 连通；小 ≤ 0.3 mm、中 ≤ 0.6 mm、大 ≤ 1.0 mm（按 DPI 换算，没有按 300）；要孤立（周围 max(0.5 mm, 6 倍点大小) 内没有字、线、章）、不成对（"；""："）、不成串（省略号、虚线）才去，填成周围纸色；1 位原图也能去。
    - 背景白化：各通道除以纸色再按曲线拉白（小 / 中 / 大三档），有颜色的像素三通道同比例拉亮，色相、饱和度不变；灰度只走曲线，1 位不变。
    - 二值化：自动 = Otsu，下限是纸面亮度中位数的 3/4（保住浅字）；输出 1 位 PNG。预览给 `binarize_threshold`。
    - 批量：ops 的三项写进每页 settings，开二值化时先合进初始参数（输出 1 位 PNG）。
  - **web**：修图窗口"清理"一组（去噪点、白化 小 / 中 / 大；二值化 自动 / 手动 + 1–255 滑块，显示阈值，提示"红章会变黑，慎用"；保存后写格式）；批量面板"清理"一组（二值化自动或手动统一阈值）；旧客户端（`not_supported_yet`）禁用并提示升级。截图 m12-image-edit 7/7、m12-image-batch 9/9。
  - **样本**（合成的，用户还没给真实扫描件）：12 页清理专用样本（1966 个噪点、1238 个标点有真值）加 M12-4 的 39 页。离字 ≥ 3 mm 的噪点：小档去掉 49%（≤ 0.3 mm 的 98%）、中档 80%、大档 87%；三项都开时标点、字像素都不丢（二值化自动单独开时 c06 浅灰细笔画断了 17 个标点）。白化后纸面平均 ≥ 254.5；红章色相变化 0°、饱和度 ≤ 0.001，只是变亮。预览刷新 51–74 ms；A4 300 dpi 彩色 JPEG 白化中档全尺寸约 0.21 秒，三项都开输出 1 位 PNG 约 0.19 秒。真实 server 上单页 5 种组合、一批 6 页都对（格式、颜色、DPI、封面、edit_ops，重跑全部按"参数没变"跳过）。对比页 `doclite-project/doclite-m12-5-compare/index.html`。
  - 和 Mockup 的出入：批量面板的去噪点、白化默认关（Mockup 是开的；参数还没在真实扫描件上调过）；二值化做成"自动 / 手动"两档。
  - web 已 release（0.1.0），客户端已重新编译。
  - 遗留：参数要用真实扫描件重调（常量在 `cleanup.go`）；离字很近、大于 1 mm 的点不去；浅灰细笔画直接二值化会断（先白化或手动调阈值），不白化时光照不匀的暗角会变黑；最深的书脊阴影白化不掉，整页照片开白化会被拉平；去噪点每像素多 4 字节内存；"保存后"的格式在新预览回来前短暂显示上一次的；修图窗口原有的自动纠斜、去黑边提示颜色被 `.hint` 盖住（显示成灰色）；"客户端旧"要用到这三项时才知道。

### [x] M12-6 验收清单和收尾
- `docs/acceptance-checklist.md` 加"修图（IMG）"一节。
- 跑完整测试；web release，客户端编译。
- **结果**（43420b0，2026-11-02）：
  - 验收清单第 13 节"修图（IMG）"IMG-01～16（原 LIC～END 顺延成 14～18 节，结果表共 206 条）；0.7 的准备脚本从 `server/testdata/samples/scans/` 复制 20 页（单页 S01–S04、批量 C01–C16）；5 个内置角色的侧栏都补上"图像处理"（0.2 角色表、LOGIN-04/07、STOR-10、SCAN-10、ASSIGN-09、REVIEW-13）。
  - 样本 `server/testdata/samples/scans/`：4 张合成的 150 dpi 扫描件（共约 0.9 MB；歪的、黑底板、红章噪点、倒置），用例里的角度、框、阈值是用客户端算法实测的；遍历样本目录的两处测试改成跳过子目录。没复制到 `client/testdata/samples/`（README 注明）。
  - 修了 M12-5 遗留的提示颜色（`.hint` 放进 `@layer components`，锁定件的紫色提示、批次卡片的标题颜色也一起好了）。
  - 完整测试：server `go test -timeout 60m ./...` 全过（7 分 35 秒）；client 全过；web build、m12-image-edit 7/7、m12-image-batch 9/9。web 已 release，客户端已重新编译。
  - 遗留：IMG-11（409）、IMG-13（关掉再继续）要赶在批量做完前操作，太快记"跳过"；"批量通过时有页刚被修过"手工碰不上，靠截图脚本和 API 测试；用例里的数值没在真实客户端里点过；m1-organize 的两张截图（M12-4 之前就失败）没跑。

## M13 修图补充（只在客户端处理）（用户 2026-11-03）

**已定**（requirements 5.12 标 M13 的几处，9 节 2026-11-03）：用户看了"修图还没做的"清单后让总控按节奏补。这一批做四项，都只改客户端和界面，不改 server、不改表：
- **自动转正**：倒置、横放的页转成正的。修图窗口旋转一行的"自动"，批量的"自动转正"（和左转、右转、180° 四选一）。
- **擦除**：框选若干块，填成周围的纸色（污渍、黑线、装订孔）；"找装订孔"自动框出装订孔；批量"去装订孔"。界面写明不要擦批注、印章和字。
- **亮度、对比度**：各 −100～100。
- **灰度**：彩色转灰度，存成灰度图。

生效顺序：旋转 → 纠斜 → 擦除 → 裁剪 / 去黑边 → 去噪点 → 背景白化 → 亮度对比度 → 灰度 → 二值化。edit_ops 只多 `erase`、`adjust`、`grayscale` 三个键，engine 仍是 `doclite-client/1`（原来几项的算法不变）。不做的写进 requirements 12 节。

**排期：** M13-1 → M13-2a ∥ M13-2b → M13-3。参数仍在合成样本上调，拿到真实扫描件后和 M12 的一起重调。

### [x] M13-1 桥约定
- `client/BRIDGE.md`：settings 加 `erase`、`adjust`、`grayscale` 和新的生效顺序；`beforeCrop` 停在擦除之前；`imageedit_detect` 加 `orient`、`holes`；BatchOps 加 `orient`、`holes`、`adjust`、`grayscale` 和每页合并的顺序。
- **结果**（86b0a5e，2026-11-03）。

### [x] M13-2a client：自动转正、擦除和找装订孔、亮度对比度、灰度
- 算法（`internal/imageedit`）、参数校验、每页合并（`Merge`、`Same`、`RotateSettings` 带上擦除框）、检测命令、批量 ops。
- 合成样本：倒置、转 90° / 270° 的公文（含字少的、以表格为主的、竖排的、空白页、照片），带装订孔的（黑底板、灰色、两孔、三孔），偏暗、偏灰的。
- 单元测试：转正的结果、擦除框跟着转、亮度对比度、灰度的输出格式、同一组参数结果一样。
- 真实 server 上单页、一批联调。
- **完成标志：** 本地对比页：转正的正确率（正的页一页都不能转错），装订孔、亮度对比度、灰度的前后对比。
- **结果**（4a8636d，2026-11-03）：
  - 新文件 `internal/imageedit/orient.go`、`holes.go`、`erase.go`、`adjust.go`；settings、batch（`Merge` 多一个参数：原图是不是彩色）、geometry、encode、source、`shell/imagebatch.go`（detect 的 orient、holes）跟着改。BRIDGE.md 修图一节末尾补了"实现说明（M13-2a）"。
  - **转正**：不转、转 90° 两个方向各自纠斜后按行切开，数全角标点（字格左下）的票；另看笔画粗细比（宋体竖笔粗）和行距（竖排的页在横的方向上只有字距）。票 ≥ 5、至少是其他票的 3 倍才转，否则测不出。
  - **装订孔**：比局部纸色暗的实心圆，直径 3.5–11.5 mm，中心离纸边 ≤ 25 mm，周围空白；同一条纸边旁 2–6 个、间距 ≥ max(20 mm, 3 倍直径)、整排对着边的中点（偏离 ≤ 边长 20%）；同一排上有周围有字的同样圆块（列表的 ●）时整组不算。框是外接框外扩 max(0.8 mm, 0.2 倍直径)。
  - **擦除**：框外 0.3 mm 起、宽 1 mm 一圈里不是墨的像素，四条边每 2 mm 一段取平均色，框里按 Coons 曲面过渡；1 位黑白填白。**亮度对比度**：`out = clamp(round((v−128)·k) + 128 + round(1.28·b))`，c ≥ 0 时 k = (100+2c)/100，c < 0 时 k = (100+0.8c)/100。开了二值化时沿用 M12-5，一开始就转灰度。
  - **样本**（合成，158 页：新 107 页 + M12 的 51 页）：转正**转错 0 页**（正的页 0）；正文多的、红头、只有几行、夹英文数字各 8/8，以表格为主 3/8（其余测不出），竖排 16 页、黑体 8 页、空白 8、照片 8 全部测不出；带孔的页 14/14；M12 的样本 44/51（其余测不出）。装订孔 32 个全找到，漏 0、误认 0（干扰项 9 页）。缩小图上转正 61 ms、找孔 34 ms；A4 300 dpi 彩色全尺寸生成约 0.3 秒。对比页 `doclite-project/doclite-m13-compare/index.html`。
  - 真实 server 上单页 5 种（擦除、灰度、亮度对比度、PNG 和 TIFF 的灰度）、一批 8 页（自动转正 + 去装订孔 + 灰度：做完 6、1 位和灰度原图按参数没变跳过 2；重跑全部跳过；撤销 6 页）都对。
  - 遗留：参数在合成样本上调的（常量在 `orient.go`、`holes.go`）；仿宋没测过（本机没有），黑体（苹果）逗号居中测不出；以表格为主、字少、很小很浅的页多半测不出；只剩月牙阴影、贴着纸边连上底板、单个、偏离边中点的孔找不到；离纸边 25 mm 内、正好两个、上下对称、周围空白的实心 ● 可能误认；检测用了浮点，不同 CPU 上临界值附近可能差一点（保存按记下的数值生成，是确定的）。

### [x] M13-2b web：修图窗口和批量面板
- 修图窗口：旋转一行加"自动"；校正一组加"擦除"（框选多个、删一个、"找装订孔"、清除，写明只擦污渍）；新的"颜色"一组：亮度、对比度、灰度、二值化（二值化从"清理"挪过来）；参数摘要、保存后。
- 批量面板：旋转加"自动转正"；加"去装订孔"、亮度对比度、灰度；默认都关。
- 截图：m12-image-edit、m12-image-batch 加这几项（桥在页面里模拟）。
- **结果**（2878670，2026-11-03）：
  - `lib/imageedit.ts`（erase、adjust、grayscale 的规整、比较、摘要；`rotateCrop` 改成通用的 `rotateBox`）、`ImageEditDialog.vue`（旋转"自动"；"擦除"：框选、找装订孔、清除、说明；"颜色"一组：亮度、对比度、灰度、二值化）、`EditStage.vue`（擦除框：连续拖多个、拖动、调大小、× 删除，松手才改参数）、`lib/imagebatch.ts`、`BatchPanel.vue`（旋转四选一含自动转正、去装订孔、"颜色"一组）、`wails-mock.mjs`。截图 m12-image-edit 10/10、m12-image-batch 11/11。
  - 和约定的出入：找装订孔没找到时原来的框不动（同批量）；找到时自动进入擦除模式；拖动过的装订孔框算手动的；"保存后"只在彩色原图开灰度时写"灰度"；批量亮度对比度两项都是 0 时不能开始。
  - 遗留：M12 的客户端不认识新参数时原样显示它的报错（不提示升级）；擦除框不能用键盘删。
- web 已 release，客户端已重新编译（2026-11-03）。

### [x] M13-3 验收清单和收尾
- 验收清单第 13 节加用例和样本（倒置的、带装订孔的）；跑完整测试；web release，客户端编译。
- **结果**（6f7968c，2026-11-03）：
  - 验收清单第 13 节加 IMG-17～22（自动转正；擦除；找装订孔；亮度、对比度、灰度；批量面板的四选一；批量自动转正 + 去装订孔 + 灰度再撤销），结果表同步；0.7 的脚本多准备 `修图补充/逐页/D01–D05`、`修图补充/一批/B01–B05`；IMG-05、06、09 和第 13 节开头的说明按新界面（"颜色"一组、两行"框选"）改了文字。
  - 样本 `server/testdata/samples/scans/` 加 3 张（150 dpi JPEG，共约 0.53 MB）：`scan-sideways.jpg`（测出左转 90°）、`scan-holes.jpg`（黑底板，左边 3 个孔，都找到）、`scan-photo.jpg`（照片页，方向测不出）；用例里的方向、孔数是用客户端算法在缩小、重新编码后的样本上实测的。
  - 完整测试：server `go test -timeout 60m ./...` 全过（7 分 59 秒）；client 全过（`imagecache` 的 TestStoreLRU 和 server 测试同时跑时失败过一次 `rename … invalid argument`，单独重跑多次都过）；web build、m12-image-edit 10/10、m12-image-batch 11/11。M13-3 没改 web、client 代码，产物包和客户端用 M13-2 合并后编的。
  - 遗留：用例的数值没在真实客户端里点过；IMG-18 要在预览里找两个小黑点来框；TestStoreLRU 偶发失败的原因没查。

## M14 修图补完（只在客户端处理）（用户 2026-11-03）

**已定**（requirements 5.12 标 M14 的几处，9 节 2026-11-03（M14））：用户看了 M13 的总结后让总控把剩下的只靠客户端的修图做完，要改 server 的（拆分双页和拼接、AI 去污、OCR）以后统一做。这一批都只改客户端和界面，不改 server、不改表：
- **弯曲矫正**：书页靠近书脊弯起来的文字行拉直（只上下挪像素）。只能自动测，结果记成一张位移网格（`settings.dewarp`）；修图窗口的"自动""清除"，批量的"弯曲矫正"。
- **书脊阴影**：靠近书脊发暗的一条提亮到纸面的亮度（开关，阴影位置每次从图上找）。
- **锐化**：小 / 中 / 大，只调亮度。
- **黑白结果存 TIFF G4**（原来 1 位 PNG）：客户端自己写 G4 编码；server 导出本来就原样嵌入 CCITT G4，不用改。
- **保留 ICC 和 EXIF**：颜色不变时带原图的 ICC；EXIF 只带设备和时间几项。
- 顺带：擦除框能用 Delete / Backspace 删（M13 遗留）；仿宋、楷体的公文复测自动转正（本机有华文仿宋、楷体的字体文件，不安装，直接读）。

生效顺序：旋转 → 纠斜 → 弯曲矫正 → 擦除 → 裁剪 / 去黑边 → 书脊阴影 → 去噪点 → 背景白化 → 亮度对比度 → 灰度 → 锐化 → 二值化。edit_ops 只多 `dewarp`、`spine`、`sharpen` 三个键，engine 仍是 `doclite-client/1`。仍不做：透视校正、任意顺序的步骤（requirements 12 节）。

**排期：** M14-1 → M14-2a ∥ M14-2b ∥ M14-2c → M14-3。参数仍在合成样本上调，拿到真实扫描件后和 M12、M13 的一起重调。

### [x] M14-1 桥约定
- `client/BRIDGE.md`：settings 加 `dewarp`、`spine`、`sharpen` 和新的生效顺序；`beforeCrop` 在弯曲矫正之后；`imageedit_detect` 加 `dewarp`；BatchOps 加 `dewarp`、`spine`、`sharpen`，改了方向、纠斜的页重测弯曲；输出：黑白存 TIFF G4，带 ICC 和 EXIF。
- **结果**（f82ee83，2026-11-03）。

### [x] M14-1b 图片缓存存入偶发失败（M13-3 遗留的 TestStoreLRU）
- 原因：缓存启动时后台的 sweep 会删空的 `<file_id>` 目录；存入时先建目录再改名，中间正好被 sweep 删掉，改名失败（`no such file or directory`，macOS 上也见过 `invalid argument`），这一次存不进（下载白做，不出错页）。和 server 测试同时跑、`-race` 连跑 300 次能复现 2 次。
- 改法：`imagecache` 的 `put` 改名失败时重建目录再试一次（sweep 每个目录只删一次）。同样的压力下连跑 800 次都过。

### [x] M14-1c 客户端把"0 是黑"的 CCITT TIFF 解成反色（M14-2c 发现）
- 原因：CCITT（MH、G3、G4）的白段解成 0 位，0 是白是黑由 PhotometricInterpretation 定；libtiff、macOS 的解码、server 导出 PDF（BlackIs1）都按它，`golang.org/x/image/tiff` 不管它。所以 BlackIsZero（1，Pillow 等用 libtiff 写的）的黑白 TIFF 在客户端看图、封面、修图里都是反色；最常见的 WhiteIsZero 不受影响。已经上传的这种页的封面是反的（server 不能补生成封面，要重扫或修一次图才会换）。
- 改法：`imgdecode` 解 CCITT 压缩、BlackIsZero 的 TIFF 后反相；测试把 G4 样本的这个标签改成 1，解出来要黑白相反（和 sips、Pillow 一致）。

### [x] M14-2a client：弯曲矫正、书脊阴影
- 算法（`internal/imageedit`）、参数校验、检测命令的 `dewarp`、每页合并（含改了方向、纠斜时重测）、批量 ops。
- 合成样本：书页弯曲（单页靠书脊一边弯、两页摊开中间弯、弯得轻和重的、带书脊阴影的），没弯的公文、表格、竖排、照片、空白页（不能被拉坏），书脊阴影在左、右、中间、上边的，带黑边的、有深色照片的（不能被当成阴影）。
- **完成标志：** 本地对比页：弯的行拉直了多少（行中心线的起伏前后对比），没弯的页一页都不能被拉；阴影带的纸面亮度前后对比，没阴影的页不变。
- **结果**（e75e3d8，2026-11-04）：
  - 新文件 `internal/imageedit/dewarp.go`、`spine.go`；settings、geometry（新顺序）、batch（`Detector.DetectDewarp`，DetectCrop、DetectHoles 带网格；`RotateSettings` 去掉网格；Merge 在开了 dewarp、或原来有网格而方向、纠斜变了时重测）、detect、holes（在矫正后的图上找）、source（内存多算一份）、`shell/imagebatch.go`（detect 的 dewarp）跟着改。BRIDGE.md 末尾加"实现说明（M14-2a）"。
  - **弯曲矫正**：网格 25 × 8，Catmull-Rom 插值（先竖后横），生成全是定点整数。检测：取字同纠斜，按字高把墨连成行、被标点隔开的段接起来，去掉整页倾斜后带平滑惩罚稳健地拟合网格，再把倾斜加回去（所以矫正后的行是水平的；单纯歪了、没弯的页测不出）。测不出：行少于 5、行距不在 1.3–3.0 字高、用邻行预测位移的误差 > 0.8 倍、残差 > 0.35 倍弯曲；弯曲 < 图高 0.12%（A4 300 dpi 约 4 像素）算本来就直。
  - **书脊阴影**：1.5 mm 格子取亮度 90% 分位，沿书脊分 8 段各一条纸面亮度曲线；左、右、上、下、横竖中间六处找逐渐变暗的带（比旁边暗 ≥ 6%、宽 ≥ 4 mm、贴边的 ≤ 边长 30%、中间每侧 ≤ 15%、带外纸面平、≥ 70% 的段上都有；先跳过很暗的黑边）；只取一条，另有一条深度过半的就都不做。各通道乘同一个系数（1–4 倍）。找不到原样返回。
  - **样本**（合成 38 页 + M12、M13 的 158 页）：弯的 12 页全测出，行起伏平均 16.3 → 1.9 像素（最弯的一行 37.5 → 4.6）；没弯的 26 页、M12/M13 的 158 页误测 0。阴影 15 页全找到，带里纸面和旁边的差 −59 → −4，字的对比度不变；没阴影的 23 页和 M12/M13 的 144 页开了书脊阴影逐像素不变。缩小图上测弯曲约 50 ms；A4 全尺寸弯曲矫正多 15 ms、书脊阴影多 6 ms。对比页 `doclite-project/doclite-m14-compare/a/index.html`。
  - 真实 server：单页（弯曲矫正 + 书脊阴影，edit_ops 686 字节）、只开书脊阴影都对；一批 7 页（dewarp + spine）做完，没弯的页 dewarp 为 null；重跑全跳过；撤销 7 页都回到批量之前。
  - 遗留：参数在合成书页上调的（常量在 `dewarp.go`、`spine.go`）；书脊旁被压窄的字不展宽、透视造成的字变斜不改；以表格为主、竖排、手写、长行不到 5 行的测不出弯曲；没有字的地方按拟合平着延续；两页摊开时书脊正中最暗的一两毫米提不满，留一条细灰线；只处理一条阴影；检测用浮点，临界值附近不同 CPU 可能差一点（保存按记下的网格，是确定的）。
- web 已 release，客户端已重新编译（2026-11-04）。

### [x] M14-2b web：修图窗口和批量面板
- 修图窗口：校正一组加"弯曲矫正"（自动、清除；转了方向、改了纠斜时开着就自动重测）；清理一组加"书脊阴影"；"颜色"一组加"锐化"；"保存后"黑白写 TIFF G4；擦除框能用 Delete / Backspace 删。
- 批量面板：加弯曲矫正、书脊阴影、锐化；默认都关。
- 截图：m12-image-edit、m12-image-batch 加这几项（桥在页面里模拟）。
- **结果**（0372411，2026-11-03）：
  - `lib/imageedit.ts`（三项的规整、比较、摘要，`normalizeDewarp`，黑白 tiff 写"TIFF（G4 压缩，黑白 1 位）"）、`lib/imagebatch.ts`、`ImageEditDialog.vue`（弯曲矫正一行、自动重测、书脊阴影、锐化、Delete / Backspace 删擦除框）、`EditStage.vue`（选中的擦除框加粗、描虚线）、`BatchPanel.vue`、`wails-mock.mjs`（detect 给 17 × 9 的网格，按页可给 null；合并时模拟重测）。截图 m12-image-edit 12/12、m12-image-batch 12/12。
  - 和约定的出入：重测期间预览停在上一张（不按旧网格闪），不能保存，几个"自动"禁用；重测成功也提示一句；"自动"测不出时原来开着的写"原来的矫正不变"；锐化打开默认"小"；detect 带上现在的 dewarp。
  - 遗留：M13 及更早的客户端不认识这三项时原样显示它的报错（同 M13）。

### [x] M14-2c client：锐化、TIFF G4、ICC 和 EXIF
- 锐化算法和参数；黑白结果的 TIFF G4 编码（自己写，用 `golang.org/x/image/ccitt` 的解码器核对）；从原图读 ICC 和 EXIF、写进结果（JPEG、PNG、TIFF）。
- 用仿宋、楷体的合成公文复测自动转正（正的页仍不能转错）。
- 真实 server 上单页（黑白 TIFF G4、带 ICC 的 JPEG 和 PNG）保存，server 读出的规格对；导出 PDF 能原样嵌入 G4（不改 server）。
- **完成标志：** 黑白页 TIFF G4 和原来 1 位 PNG 的大小对比；带 ICC、EXIF 的原图修完仍带着；锐化前后的局部对比。
- **结果**（238a365，2026-11-03）：
  - 新文件 `internal/imageedit/sharpen.go`、`g4.go`、`meta.go`；encode（黑白改 TIFF G4，去掉 1 位 PNG；JPEG、PNG、TIFF 写 ICC 和 EXIF；TIFF 的 IFD 写法抽成公用）、settings、batch、cleanup、source、orient 跟着改。BRIDGE.md 末尾加"实现说明（M14-2c）"。
  - **锐化**：亮度上的 USM，|差| 不到阈值不动、到 2 倍阈值渐入；结果不超过 3×3 里最亮的（不出白边），比 3×3 最暗还暗的只留一半；彩色三通道加同一增量。small σ 0.08 mm、强度 0.75、阈值 4；medium 0.10 mm、1.2、4；large 0.13 mm、1.8、5。σ 1.0 模糊的公文字边过渡 2.67 像素 → 2.31 / 2.05 / 1.66，纸面颗粒不变。A4 300 dpi 约 20 ms。
  - **TIFF G4**：一个条带、T6Options 0、WhiteIsZero、FillOrder 1、EOFB，DPI 照抄；x/image/ccitt、imgdecode、切块、Pillow 都解得对。A4 300 dpi 正文 104 KB（1 位 PNG）→ 53 KB，表格 57 → 27 KB，编码 29 → 7 ms；抖动的照片 681 KB → 2.7 MB（G4 的最坏情况）。
  - **ICC 和 EXIF**：读 JPEG（APP1、分段的 APP2）、PNG（iCCP、eXIf，CRC 要对）、TIFF、WebP；防坏数据（越界不读，个数、长度有上限）。ICC 只在结果彩色且配置文件是 RGB、或结果灰度且是 GRAY 时写（CMYK 的不写）；EXIF 只写 8 项（Exif 子 IFD 另带必需的 ExifVersion 0230），方向、缩略图、GPS 不带。
  - **仿宋、楷体**（136 页）：转错 0；楷体横排 40/40；仿宋横竖笔画差不多粗，`orientStroke` 1.05 → 1.02 后 32/40（原来 19）；竖排都测不出。M13 全部样本重跑转错仍 0，原来测得出的都还在，M12-5 多测出 1 页。
  - 真实 server：二值化、1 位原图旋转的存成 tiff/bw；带 ICC、EXIF 的 JPEG、PNG 取回来都还在、方向是 1；15 万字节 ICC 的 JPEG 分段写对；一批 5 页（锐化 + 二值化）做完、重跑全跳过、撤销对。server 的导出用临时测试核对：8 个 G4 结果都原样嵌入（CCITTFaxDecode，K −1，不写 BlackIs1），解出来和 TIFF 一样，上传检查也收（临时测试已删）。对比页 `doclite-project/doclite-m14-compare/c/index.html`。
  - 遗留：批量给 1 位黑白原图开锐化（没开二值化）时参数照写，出一个像素不变的新版本（同背景白化）；仿宋还有 8/40 测不出（发黄的页、1 位上细笔画断）；锐化的高斯核用了一次 `math.Exp` 再取整，不同 CPU 理论上可能差一点；发现客户端把 BlackIsZero 的 CCITT TIFF 解成反色，已在 M14-1c 修。

### [x] M14-3 验收清单和收尾
- 验收清单第 13 节加用例和样本（弯曲的书页、带书脊阴影的）；跑完整测试；web release，客户端编译。
- **结果**（6adc833，2026-11-04）：
  - 验收清单第 13 节加 IMG-23～29（弯曲矫正；书脊阴影；锐化；（可选）保存后仍带 ICC 和 EXIF；擦除框按 Delete 删；黑白存 TIFF G4、看原图不反色；批量弯曲矫正 + 书脊阴影 + 锐化再撤销），结果表同步；IMG-06（格式写 TIFF G4）、09、18、20、21 和第 13 节开头按新界面改；0.7 的脚本多准备 `修图补完/逐页/E01–E03`、`修图补完/一批/F01–F03`。
  - 样本 `server/testdata/samples/scans/` 加 2 张：`scan-book.jpg`（233 KB，书脊在左、弯得重、带阴影：测出 25 × 8 的网格，最大位移约图高 2.5%；转 180° 能重测，转 90°、270° 测不出；左边阴影约 3.4 cm）、`scan-blur.jpg`（138 KB，嵌了 Adobe RGB 的 ICC 和 4 项 EXIF，锐化后保存仍带着）。数值都是用客户端算法在样本上实测的。
  - 完整测试：server `go test -timeout 60m ./...` 全过（8 分 1 秒）；client 全过；web build、m12-image-edit 12/12、m12-image-batch 12/12。M14-3 没改 web、client 代码。
  - 遗留：用例的数值没在真实客户端里点过；IMG-26 要用浏览器 ⌘S 存下原图。

## M14-4 M14 审查修复（用户 2026-11-09）

用户让总控按命名、复杂度、设计、性能审查 M14 的改动（三个只读的审查任务，对着代码核对过主要几条），看完结果说"审查完把问题直接修掉"。只改客户端和界面，不改 server、不改表、edit_ops 的键不变；BRIDGE 里规则有变的地方（下面标"约定"）同步改。

**排期：** M14-4a ∥ M14-4b ∥ M14-4c → M14-4d。

### [x] M14-4a client：弯曲矫正、书脊阴影、几何
- **行为**：
  - 弯曲矫正测出的整页倾斜不超过 0.3° 才加回网格（现在不设上限：歪页没纠斜时竖笔画被错切成斜体）。
  - 书脊阴影：两页摊开中间的判定和贴边的一致（同一条阴影贴边找得到、放中间找不到）；"旁边纸面"的参考窗口只写一处；右、下边不再倒过来找、再换回下标。
  - 检测命令同一次里转正、纠斜测出了新的方向、角度而没要 dewarp 时，找黑边、找装订孔不再用旧网格（同 Merge：原来有网格就重测再用）。
  - 约定：批量里纠斜角度或弯曲网格变了时，原来自动测出的裁剪框、擦除框重测（手画的不动）。
- **内存**：Render 不再为了"能不能就地改"留着输入图（用 owned 标记），几何段回到 2P；Estimate 去掉弯曲矫正多算的一份和批量的 `&Dewarp{}` 标记。
- **去重**：取字的预处理（detect、orient、dewarp 三份）抽成一个；测弯曲不再给同一批字打两遍连通块标签；Detector 按 (方向, 角度, 网格) 只准备一次几何和图外掩码；书脊阴影的纸色格子和清理的背景估计共用；中位数、分位数统一（M12、M13 的检测结果不能变）。
- **命名**：包级标识符用 `dewarp*`、`spine*` 前缀（不用 `dw*`、`sp*`）；`dewarpOutside` 改回 `outsideMask`；要按真实扫描件重调的阈值都起常量名；fitDewarp 返回测不出的原因。删 `spBand.mid`、`RotateSettings` 里重复的网格规则。
- **性能**：弯曲矫正的渲染按行预算位移、按通道取像素（结果逐字节相同）。
- **测试**：书脊阴影右、下边和两页摊开中间；DetectCrop、DetectHoles 带网格；Estimate 开了弯曲矫正；shell 的 imageedit_detect dewarp；倾斜上限。
- **文档**：requirements 的网格写成 25 × 8；BRIDGE 里 holes 在矫正后的图上找；检测用浮点、不同 CPU 临界页可能差一点写进文件头。
- **完成标志：** M14-2a 的样本重跑：弯的 12 页仍全测出、没弯的误测 0；阴影 15 页仍全找到、没阴影的逐像素不变；M12、M13 样本的检测结果和改之前一样；大图（A3 600 dpi）Render 的活内存、耗时前后对比。
- **结果**（3f6f91e，2026-11-09）：
  - 倾斜：|atan| ≤ 0.3° 才加回；超过时连网格里随 x 线性变化的部分也去掉（倾斜估不准，1° 的页估成 0.69°，不去掉会残留错切）。弯页歪 1°/3°/6° 没纠斜时网格里的错切 0.30°/0.13°/−0.07° → 0.01°/0.02°/0.04°，行照样拉直。
  - 书脊阴影：右、下边从书脊往纸面走，参考窗口只有 `spineRefWindow`；两页摊开在最暗处分两半，每半按贴边的判据。5 种阴影 × 6 个位置 30 处全找到（改前两页摊开漏 2 处）；没阴影的逐像素不变。
  - `Preview.Detector()` 返回按（方向, 角度, 网格）缓存几何和图外掩码的检测器（Preview 不再实现 Detector）；网格去留只在 Merge（`DewarpStale`）；批量里角度或网格变了重测 auto 的裁剪框、擦除框；检测命令同一次测出新方向、角度时先重测旧网格再找黑边、装订孔。
  - 去重：`textMask`、`glyphBlobs`/`eachBlob`、`paperGrid`（背景白化和书脊阴影共用）、泛型 `median`（上中位数）和 `quantile`；命名 `dewarp*`、`spine*`、`outsideMask`；阈值起常量名，`dewarpDetail` 给测不出的原因。
  - 重建 347 张合成样本和 main 对比：M12、M13 的纠斜、去黑边、装订孔、转正、清理逐项相同；弯的 12 页全测出，行起伏 16.5 → 2.4 像素，没弯的误测 0。
  - 7000×9900 RGB（纠斜 + 矫正 + 书脊）：矫正时活内存 595 → 397 MB，Render 约 200 → 165 ms，矫正渲染 98 → 63 ms；缩小图上测弯曲 60 ms/60 MB → 51 ms/35 MB；Merge（纠斜 + 矫正 + 去黑边 + 装订孔）160 ms/183 MB → 136 ms/134 MB。
  - 遗留：对比页一张 368×520 的缩略图改后测不出弯曲（邻行误差比 0.803，判据 0.8，中位数统一后差一点）；宽过 30% 的阴影不做；倾斜估计仍有 0.2–0.3° 误差；两页摊开正中的细灰线 22 → 18 级。

### [x] M14-4b client：锐化、TIFF G4、ICC 和 EXIF
- **行为**：
  - 锐化在涂白框、纠斜补白的边上纸那一侧不再起暗线（加"纸 + 涂白边"的测试）。
  - σ 设像素下限：标成 72、96 dpi 的图锐化也起作用。
  - 约定：1 位黑白的原图一律不锐化（现在开了二值化才锐化，规则自相矛盾）；批量里对 1 位黑白原图不写没有效果的几项（锐化、背景白化、书脊阴影），不再出像素不变的新版本、不把驳回的页送回重审。
- **去重**：meta.go 的 TIFF IFD 读取复用 imgdecode 那份（imagehdr 要和 server 同步，不动）。
- **命名**：encode.go 的 TIFF 标签号、压缩、Photometric 用常量；meta.go 的类型判断用已有的 `tiff*` 常量；`parseCode`/`parseCodes` 改成 g4 前缀，`tiffBytes`、`tiffEntryRef` 改成说得清方向的名字。
- **复杂度**：`sharpen` 拆成横向模糊、逐行应用两段；`metaReader.tiff` 的闭包改成方法；去掉 imgdecode 走不到的 `compMH`（注明 MH 不支持）；`buildIFDs` 不就地排序调用方的切片。
- **性能**：锐化横向卷积改成抽头在外层（结果逐字节相同）；锐化写到新图，灰度原图只开锐化时不多复制一份。
- **测试**：锐化的 σ 下限、窄图、1 位原图；meta 的 WebP、大端 TIFF 带 ICC。
- **完成标志：** 涂白边的暗线前后数字；72 dpi 的图锐化前后改动的像素比例；A3 600 dpi 锐化三档的耗时、内存前后对比；M14-2c 的 G4、ICC/EXIF 用例照样过。
- **结果**（5b06603，2026-11-09）：
  - 暗线：比 3×3 最暗还暗的部分按 3×3 的反差留（最暗不到最亮 60% 留一半，同原来；超过 75% 不留；中间按比例）。右半涂白、600 dpi、大档：纸 200 紧挨涂白几列 −22.5/−16.6/−10.9 → 约 −2.5（纸面 ±3 颗粒被拉到 3×3 最暗；没颗粒时 0）；scan-stamp 框内第一圈平均 −9.7 → −0.1。字边过渡 2.39/2.17/1.91 → 2.39/2.17/1.90。
  - σ：DPI 低于 200 按 200 换算（三档像素下限 0.63/0.79/1.02）；200 dpi 及以上、没写 DPI 的逐字节不变。scan-blur 当 72、96 dpi 时改动像素 0% → 8.1/10.4/10.9%；150 dpi 的图比原来强一些（IMG-25 的预期仍成立）。
  - 1 位原图：一律不锐化；`Merge`、`WithCleanup` 的 `color bool` 换成 `imagehdr.ColorMode`，1 位原图不写锐化、背景白化、书脊阴影（去噪点、亮度对比度、二值化有效果，照写）；测试 `TestBatchBilevelSource`。
  - meta 复用 imgdecode 的 IFD 读取（导出 `TIFFDir`）；12 万个坏文件变体新旧读出的 ICC、EXIF 差分 0、不崩，原生 fuzz 90 秒约 920 万次无失败。TIFF 常量命名（输出逐字节不变），`encodeIFD(s)`、`g4ParseCode(s)`；`sharpener` 拆成几个方法；删 `compMH`。
  - A3 600 dpi 只开锐化：灰度 143/182/226 → 83/108/130 ms（分配 140 → 74 MB），彩色 157/205/239 → 103/128/149 ms。
  - 遗留：反差 60%–75% 的浅色细笔画加深得比原来少（小字大档墨亮度 118.5 → 128.0），是挡暗线的取舍。

### [x] M14-4c web：修图窗口、批量面板
- **行为**：
  - 弯曲矫正的自动重测不再锁住整个面板、不打断拖动（单独的标志，只挡保存和几个"自动"；结果按参数是否已换判断作废）；关窗时清掉定时器；重测完预览不再多等 200 毫秒。
  - Delete / Backspace 删擦除框：焦点在滑块上也能删（只排除文本输入），和空格的判断共用；截图脚本去掉删除前的 `blur()`，改成验证"动过滑块再删"。
  - 选中的擦除框由父组件管，找装订孔、旋转整个换框时清掉，按空格看原图时不清。
  - 框选时预览参数去掉不影响框选图的几项（书脊阴影、锐化、清理、亮度对比度），不再白取一张。
  - 1 位黑白的原图：锐化、背景白化、书脊阴影和灰度一样不能开（配合 M14-4b）。
- **复杂度**：重测抽成 composable 或和 runDetect 共用；调整面板拆成子组件，"自动"的提示行做成一个小组件；删死代码和重复判断。
- **设计**：去掉为旧客户端加的分支（1 位 PNG 的文案、锐化绕开 cleanupUnsupported 的特例）；锐化在窗口和批量面板用同一种写法。
- **命名**：`detectable`、`selectedBox()`、`dewarpBasis`（存对象不存 JSON）；testid 统一成 `edit-dewarp-note`、`batch-sharpen-level`。
- **完成标志：** `npm run build`；m12-image-edit、m12-image-batch 截图全过（含新加的"动过滑块再删"、"拖纠斜时面板不锁"）。
- **结果**（5ddbd9c，2026-11-09）：
  - `ImageEditDialog.vue` 2180 → 1258 行：拆出 `EditAdjustPanel.vue`（703）、`useEditDetect.ts`（222，自动检测、重测、提示）、`EditNote.vue`、`edit-panel.css`。重测用单独的 `redetecting`，不进 `editable`；作废按 settings 是否被整个换掉判断（点的"自动"在测时也等它完再重测）；`onBeforeUnmount(resetFile)`。
  - 空格、Delete/Backspace 用 `lib/utils` 现成的 `isEditable`；选中框由窗口管（整个换框、退出框选时清，看原图不清）；框选预览去掉书脊阴影、清理、亮度对比度、锐化。
  - 1 位黑白原图（`color_mode === 'bw'`）书脊阴影、背景白化、锐化不能开，写"原图是黑白的"；mock 批量对 1 位页不写这三项。锐化并进 `levels`（窗口、批量面板同一种写法，也跟着 `cleanupUnsupported`）；删 1 位 PNG 文案。`dewarpReady`、`EditDetect.dewarp` 必有。
  - 截图 m12-image-edit 12/12（新加：拖纠斜停下等重测时面板不锁、接着拖照样跟手；动过滑块后点框按 Backspace 删；1 位原图三项不能开；关窗后 1.2 秒内没有 `imageedit_*` 调用；把重测标志放回 editable、去掉 onBeforeUnmount 时这两项会失败），m12-image-batch 12/12。顺带修了 main 上本来就失败的 `m13-edit-erase`（第二次找装订孔没等检测完就点 ×）。
  - 遗留：`ImageEditDialog.vue` 剩下的是预览、保存、恢复，没再拆；批量截图的样本里没有 1 位页，"不写三项"只改了 mock。

### [x] M14-4d 收尾
- 合并后 client 全部测试、web build、两个截图脚本；web release、客户端编译。server 没改，不跑完整的 API 测试。
- **结果**（2026-11-09）：client gofmt、vet（含 windows）、`go test ./...` 全过；web build、vue-tsc 过；m12-image-edit 12/12、m12-image-batch 12/12；`EditDetect` 的 `orient`、`holes` 按约定改成必有字段（M14-4c 只改了 dewarp）。web 已 release，客户端已重新编译。

## M15 界面去掉操作提示（用户 2026-11-14）

用户："现在有很多类似于'双击或按 Enter 打开文件夹'这样的提示。这些能否去掉呢。现在 UI 看起来很乱"。只改界面文字和随之空出来的布局，不改功能、不改接口。

### [x] M15-1 web：去掉操作提示
- **去掉**：页面上常驻的、只讲"怎么操作"的文字：鼠标手势（单击、双击、右键、拖到…）、多选说明（Shift、Ctrl/⌘）、快捷键说明行（审核台底部那行、修图窗口的"按住空格看原图"等）、"也可以……"之类的另一种做法。空状态里只留说明状态的那句，去掉教操作的部分。
- **保留**：状态（正在看上一轮的版本、有未保存的修改……）、警告、操作后果（确认框）、错误、toast；按钮里的快捷键标记和鼠标悬停的 title。一句话里状态和按键提示混在一起的，留状态；那个按键是唯一的操作方式（界面上没有对应的按钮）时按键提示也留着。
- 去掉后空出来的容器、边距一并收掉；截图脚本、验收清单里引用这些文字的同步改。
- **完成标志：** `npm run build`；受影响的截图脚本全过；去掉的文字逐条列出（文件、原文）。
- **结果**（2026-11-15，4872690）：改 26 个 web 文件、`m2-review.mjs`、验收清单；shellpages 只有错误页的处理办法，不用改。去掉文件目录、归类、审核、分配、图像处理、修图窗口、看板、导出、系统管理里约 45 处操作说明；"按住空格看原图"改成按钮"看原图 空格"；审核台没有当前文件时不再剩一条空操作区。保留：没有项目时的处理办法、驳回说明的"Shift+Enter 换行"占位符、批量暂停黄框、"归档 →"变灰的原因、警告和错误里的补救说明、只有一句"请选择…"的空状态、按钮快捷键标记和 title。
  - 鼠标是唯一做法的提示也按用户的例子去掉了（件列表双击打开、件详情双击看原图、/image 双击单页修图、审核列表 Ctrl/Shift 多选、修图窗口拖框），功能没改。
  - build、vue-tsc 过；截图 m3-catalog-info、m9-catalog、m12-image-batch、m12-image-edit、m3-dashboard、m3-catalog-settings、m1-projects、m7-license、m1-shell、m0、m2-review、m2-assign 全过；m1-organize 9 过 1 失败（上传 toast 盖住文件、右键菜单出不来），原代码同样失败，不是这次改的。导出页、文件名搜索没有截图脚本。web 已 release，客户端已重新编译。

## M16 Wails 升级到正式版（用户 2026-11-15）

用户："好的升级下吧"。客户端从 Wails v3.0.0-beta.29 升到正式版 v3.1.0（锁死这个版本）。收益主要是稳定和安全：Windows 两处崩溃修复、Go 1.26.10 的证书校验修复、事件顺序和并发修复，以及不再跟着 beta 改接口。功能、界面、BRIDGE.md 的约定都不变。

### [x] M16-1 client：升级 Wails v3.1.0、Go 1.26
- `client/go.mod` 改成 `go 1.26.0`、`toolchain go1.26.10`，靠 `GOTOOLCHAIN=auto` 自动下载；本机 Homebrew 的 Go 和 server 都不动（server 还是 Go 1.25）。命令行工具重装成 `wails3@v3.1.0`。
- 按编译和测试出来的问题改代码；构建任务（Taskfile、build/ 下的配置）只改新版跑不起来的地方，不用新版的新功能（YAML 构建、无 CGO 后端等）。
- 网页直接调 `/wails/runtime`（`web/src/lib/wails.ts`），壳有桥的白名单（BRIDGE.md"桥的白名单"）：核对新版的调用格式，白名单、自检照样能用。
- CLAUDE.md、README 里的 Go、Wails 版本同步改。
- **完成标志：** client 的 gofmt、vet（含 windows）、`go test ./...`；`wails3 task build`、`wails3 package`；打包的客户端 `--smoke` 通过；用 devshell 的截图脚本（m1-shell、m12-image-edit、m12-image-batch 等）通过。
- **结果**（2026-11-15，6c6ad3e）：只改 `client/go.mod`、`go.sum`（Wails v3.1.0；x/image 0.45、x/sys 0.48 是 Wails 要求的最低版本）、`client/Makefile`（`GOTOOLCHAIN=local` → `auto`，否则 1.25 编不了）、CLAUDE.md、README。Go 代码、web、桥的白名单、BRIDGE.md、Taskfile、packaging 都不用改：用到的接口名字和签名没变，运行时调用格式、对象编号、分块上限、事件推送都没变。
  - 新版顺带修了：macOS 上 WKWebView 丢二进制请求体（超过 512 KB 的分块调用在 beta.29 上其实会被白名单当空请求体拦下，没专门测）；Windows WebView2 不带 Content-Length。
  - gofmt、vet（含 windows）、`go test ./...` 过；`wails3 task build`、`wails3 package`、`build:dev`、`make build` 过；打包客户端 `--smoke` 两遍退出码 0（30 步含 nav_guard、runtime_guard；admin 加逐页和主流程五步）；m1-shell 14/14、m12-image-edit 12/12、m12-image-batch 12/12、m2-review 14/15（not-assignee 一步在 vite dev 下会掐掉 `/stream` 模块请求，换 vite preview 通过，和升级无关）；m1-organize 两处失败对照旧版同样失败。可执行文件 18.94 MB → 19.02 MB。
  - 只能在 Windows 上验证的（M8 时记得）：两处崩溃修复、WebView2 请求体、确认框改用 TaskDialog（要 comctl32 v6 manifest 才显示自定义按钮文字，否则退回 MessageBox）。

## M17 界面改版（用户 2026-11-16）

用户："图像处理菜单不好用……更加工具化""审核页面也不好用，太复杂了不简洁，要站在用户角度""整体风格太丑了，不简约，过于复杂，并且 AI 化，可以参考下苹果等软件的 UI 设计风格""核心还是功能菜单的 UI 设计要合理好用，简约"。Mockup `doclite-project/doclite-image-review-redesign.html` v2（用户："我觉得可以"，强调色选蓝）。依据：requirements 5.8 审核台、5.12 编辑器和 /image、5.13。只改 web 和 client；server、表、`edit_ops` 不动。

顺序：M17-1 ∥ M17-2 → M17-3 ∥ M17-5a → M17-3b ∥ M17-4 ∥ M17-5b → M17-6。

### [x] M17-1 web：风格基础和外壳
- 配色、字体、圆角、分隔线的变量换成 5.13 的（浅色、强调色 `#007aff`、红只用于危险和失败）；公用控件统一：工具栏（PageHeader）、图标按钮、主按钮、分段控件、列表行、浮出菜单、落下的面板、右侧详情栏、确认框、toast。
- 外壳（AppLayout）：侧栏分组和计数、项目切换和用户移到底部；系统管理、设置、登录跟着新控件走，布局不动。
- 彩色标签改成灰字或图标；封存（紫）、修改中（青）的颜色按 5.13 改（修改中用橙色文字）。
- **完成标志：** `npm run build`、vue-tsc；现有截图脚本全过（选择器、文字变了的同步改）；每个菜单一张改版前后的对照截图。

- **结果**（2026-11-16，81a119f）：只改 `web/src`、`m1-shell.mjs`、验收清单的文字。变量在 `web/src/style.css`：文字 `#1d1d1f` / `#6e6e73` / 新增 `faint #aeaeb2`；底 `muted #f5f5f7`、新增 `fill`、`fill-strong`（按钮、输入框、悬停、选中）；`primary = info = ring = folder = #007aff`；红 `#ff3b30`；绿 `ok` 只剩小圆点；橙 `warn #c96a00`（`modifying` 同色）；`sealed`、`edited` 映射成灰；正文 13px。
  - 公用控件（M17-3/4/5 直接用）：Button（28px、无边框；`default` 蓝、`outline`/`secondary` 浅灰、`ghost` + icon 是图标按钮、`destructive` 灰底红字；`success`、`modify` 别再用）；Input 等浅灰底无边框；**Dialog 现在就是从工具栏落下的面板**（各处不用改）；确认框仍居中；Popover / ContextMenu 半透明白；Table 行 42px；`PageHeader` 52px、新增 `center` 插槽；分段控件 `components/ui/segmented` 或容器加 `ui-seg`；StatusBadge 是纯文字加圆点；只定义还没用的类 `.ui-row`、`.ui-inspector`、`.ui-kv`、`.ui-bar`。树的选中行是蓝底白字（往 suffix 插槽放带底色的东西要注意）。
  - 外壳：侧栏 196px（收起 56px），分组在 `lib/menu-icons.ts` 的 `groupMenus()`，菜单显示名走 `menuName()`（`dashboard` 显示"工作台"、`review` 显示"审核"；**库里的 menu_name 没改**，审计日志等直接读库的地方还是旧名）；项目切换器和用户在底部。计数 `layouts/useNavCounts.ts`（M25-4 从 composables 挪过来）：审核取 `me/reviews?limit=1` 的 `counts.open`，审核分配取 review-summary 的 `counts.unassigned`；不另开实时连接，旁听当前页那条（`onProjectEvent`），1 秒去抖、最多 10 秒一次；是 0、失败、没菜单时不显示。
  - build、vue-tsc 过；截图 m0 13/13、m1-shell 14/14、m1-organize 9/9、m2-review 14/14（not-assignee 用 vite preview）、m2-assign 6/6、m3-dashboard 5/5、m9-catalog 13/13、m12-image-edit 12/12、m12-image-batch 12/12、m1-scan 8/8。m2-assign、m3-dashboard、m9-catalog 跑完后又改过几处纯 class，没重跑；其余脚本没跑。每页截图总控看过文件目录、审核、归档面板三张，观感对齐 Mockup。
  - 遗留：各页布局没动（M17-3/4/5）；错误、警告的整条提示还是浅红、浅橙底；缩略图角标留了白色半透明底；验收清单是批量替换的文字，M17-6 要逐条核。

### [x] M17-2 桥约定和 client：本机图片、保存成新文件、下载到本机
- 先由总控在 `client/BRIDGE.md` 写约定，再开发：选本机文件 / 文件夹并列出（格式、大小、读不了的原因）；本机图片的封面、预览、自动检测（和项目里的页同一套 `imageedit`，来源换成本机路径）；批量的来源可以是本机图片，去向可以是"原位置（现有）/ 上传到文件夹当新文件 / 写到本机文件夹"；选本机输出文件夹；进度事件沿用 `imageedit:batch`。
- 批量参数从"各项开关"扩成"一串操作"（5.12"在一页上做好，再决定用到哪些页"）：自动项每页测，手画的框和手拖的角度只用于指定的那一页；合成规则（rotate 叠加、crop 取交集、档位取大、亮度对比度相加……）放在 client 里，单页预览和批量用同一份。
- 上传当新文件走现有的上传接口（查重、文件名规则、409 `folder_archived`），不进 /scan 的队列；写本机不覆盖已有文件（"名字 (1)"）。
- **完成标志：** client gofmt、vet（含 windows）、`go test ./...`（合成规则、重名规则、本机来源的批量各有单元测试）；对着 29081 的 server 实测：本机 3 张图 → 上传到文件夹、下载到本机；项目里 3 页 → 其他文件夹。

- **结果**（2026-11-16，约定 753deb3、实现 ebe8e64、审查修复 c9cac05）：新包 `client/internal/imageops`（操作的解析、合成、检测缓存、输出文件名）；`imagebatch` 加去向 folder、local 和本机来源；`upload.UploadData`（内存里的图当新文件传，不进队列）；六个 `imageops_*` 命令和缩略图 `/shell/img/local/`。旧的 `imageedit_*` 行为不变。没加依赖。
  - gofmt、vet（含 windows）、`go test ./...` 全过；集成测试 `IntegrationImageOps`（设 `DOCLITE_IT_SERVER` 才跑）对着 29081 的 server 四步全过：本机 → 文件夹（再跑一遍算已上传）、本机 → 本机（重名写成 "(1)"）、项目 → 原位置（能撤销）、项目 → 其他文件夹（原页不动）。`--smoke` 没跑（没打包），等 M17-3 重新编译客户端时跑。
  - 独立审查没发现越过信任边界的问题；修了：写本机改成排他占名（原来和别的程序同时写同名文件可能覆盖）、缩略图错误不再带本机路径、上传当新文件自动重试 2 次、不存盘的批不挤掉可撤销的记录、预览 10 秒内不重复读当前版本。
  - 约定比最初多定的（都在 BRIDGE.md）：自动操作做不成记 `nothing` 不让整页失败（去黑边和已有的框没有交集、装订孔超过 30 个）；`deskew` 测出 < 0.3° 写成不纠斜；灰度只对彩色原图；状态里的 `dest` 是 `folder_id`；`imageedit_batch_status` 加 `inplaceOnly`、`projectId` 可以为 null。
  - 遗留：保存成新文件、写到本机时，没有有效操作的页也会重新编码（JPEG 质量 95），不是原样拷贝——等用户定；退出登录时正在处理的一两页会做完才停；选本机文件夹没看 Windows 的隐藏、系统属性；预览缓存期间别人改了这一页，保存时得到 conflict。
  - 给 M17-3：项目页直接 `imageops_preview {source:{fileId}, ops}`，单页保存 `imageops_save {fileId, expectedVersionNo: 预览的 version_no, ops}`；每次发完整的 ops，`ops: []` 是"原图"；最近一次批量和撤销用 `imageedit_batch_status {projectId, inplaceOnly: true}`；folder 批的页 done 时 `output.file_id` 可能为 null；`results[].status` 为 `nothing` 的操作从"本次操作"里去掉并提示。

### [x] M17-3 web：编辑器和图像处理页
- 编辑器（取代 ImageEditDialog 的弹窗和 EditAdjustPanel 的开关）：原地进入、动作按钮三组、本次操作（撤销、重做、删一行、全部还原）、原图、完成 / 取消、历史版本、保存后果那一句。/files、/scan 待重扫、看原图对话框的入口都改成原地进入。
- /image：来源栏（项目 / 本机）、大图、一排缩略图、"保存…"面板（范围、保存到）、进度、失败重试、最近一次批量和撤销。去掉 BatchPanel、BatchCard、PageGrid 的旧做法。
- **完成标志：** build、vue-tsc；m12-image-edit、m12-image-batch 两个截图脚本按新界面重写并全过，加本机来源、其他文件夹、下载到本机三步；web release、客户端重新编译，`--smoke` 通过。

- **结果**（2026-11-16，30a6b83）：
  - 组件：`components/imageedit/` 的 `useOpsEditor.ts`（一串 Op、撤销重做、预览、框选、键位；原地编辑器和 /image 共用）、`ImageEditor.vue`（原地编辑器，Teleport 到外壳的 `#page-main`）、`OpsPanel.vue`（操作栏、历史版本、保存后果那一句）、`EditCanvas.vue`；`views/image/` 的 `ImageView.vue`（重写）、`FilmStrip.vue`、`SaveSheet.vue`、`useImageBatch.ts`。删掉 ImageEditDialog、EditAdjustPanel、EditNote、useEditDetect、BatchPanel、BatchCard、PageGrid 和旧的 lib 函数、脚本里约 780 行的页面内模拟。
  - 5.12 的"编辑器""入口""/image"逐条做了。两个截图脚本现在调客户端的真代码（devshell 加了 `/__devshell/invoke`；为此新增 `client/internal/shell/devbridge.go`，`//go:build !production`，正式构建不编进去），上传真发到 server、下载到本机真写文件；系统对话框由脚本事先给路径。样本换成新写的扫歪带黑边的页（`scripts/lib/skewed-page.mjs`）。
  - build、vue-tsc、client 的 gofmt、vet（含 windows）、`go test ./...` 过；m12-image-edit 13/13、m12-image-batch 8/8、m2-review 14/14、m2-rescan 2/2、m1-organize 8/9（`files-realtime` 失败，换回 main 的代码同样失败，原因没查）。总控看了编辑器、保存面板、本机来源三张截图，和 Mockup 对得上。
  - 子任务自己定的：/image 换页时操作留着（手画的框、手拖的角度先确认再去掉；自动项在这一页测不出时行上标"这一页没有"）；"完成"总是关编辑器回去，‹ › 只换页不保存；亮度、对比度各记一行；重复点已生效的动作不记行；/image 的"这一页"也走批量；历史版本每行不写参数摘要。
  - 没验证：完成时的进度文字、太大的提示、锁定件的那一句、2000 页上限、关掉客户端后"继续"、登录失效暂停、撤销时"之后改过没动"的列表、打包的客户端和 Windows。
  - 遗留（M17-3b 修）：恢复旧版本后壳记着的当前版本不作废（web 用一次版本号对不上的空保存绕过去）；保存成新文件时先传完的排前面，页序不保；批量和保存的事件 devshell 拿不到（脚本里轮询补发）。
  - 子任务的 server 第一次启动没设 `JOB_CONCURRENCY=0`，在 `doclite_dev` 上跑了一次导出的到期清理（删了 2 个已到期的导出物，本来就该删）。

### [x] M17-3b client + web：M17-3 的三处遗留
- `imageops_preview` 加可选的 `fresh: true`（不用缓存、重读当前版本）；web 恢复旧版本后用它，去掉"空保存"的绕法。
- 保存成新文件（去向 folder）按来源的顺序上传：生成可以并行，上传按顺序一个一个来，文件夹里的页序和来源一致。
- 事件发送给一个可注入的钩子，devshell 能收到 `imageedit:batch`、`imageedit:progress`，脚本去掉轮询补发。
- **完成标志：** client 的检查和测试；m12-image-edit、m12-image-batch 全过，"其他文件夹"那一步核对顺序。

- **结果**（2026-11-16，bdf6da1）：
  - `imageops_preview` 带 `fresh: true` 时重读当前版本并更新缓存；web 恢复旧版本后（成功和 conflict 两处）带上，"空保存"的绕法删了。
  - 去向 `folder`：一页生成好之后，等排在它前面的页都有了结果才预检和上传；生成、编码仍同时 2 页。失败的页不挡后面的，重试的页晚到；前面的页因暂停或重试回到 pending 时，后面已生成还没传的页也回到 pending 重新生成（不乱序、不死锁）。单元测试 `TestOpsFolderOrder`。
  - `Shell` 加 `emitHook`，`imageedit:batch`、`imageedit:progress` 走它（没有钩子时照旧发 Wails 的事件）；devshell 加 `GET /__devshell/events`（SSE），脚本去掉轮询补发。`rescan:progress` 和上传队列的事件没走钩子。
  - client gofmt、vet（含 windows）、`go test ./...`，web build、vue-tsc 过；m12-image-edit 13/13、m12-image-batch 8/8（加了恢复后预览、文件夹顺序、事件的断言）。
  - 遗留：README 里 m12 脚本和 devshell 的说明还写着"事件由页面补发"，M17-6 改并补上 `/__devshell/events`。

### [x] M17-4 web：审核台
- 按 5.8"审核台"：大图、底部驳回 / 通过、一排缩略图、文件夹下拉和进度、驳回浮层、详情栏、批量视图、原地修图。键位、"审的必须是看到的那一版"、实时刷新的规则都不变。
- **完成标志：** build、vue-tsc；m2-review 按新界面改并全过（含 not-assignee 用 vite preview）。

- **结果**（2026-11-16，d040ad9）：只改 `web/src/views/review/*` 和三个截图脚本，公用组件没动。
  - `ReviewView.vue` 逻辑基本原样、模板重写；`ReviewActions.vue`（图下方固定一行："驳回 R / 通过 A"，原因列表在"驳回"上方弹出；不是待审时同一位置显示状态和"撤回通过"）；新 `ReviewStrip.vue`（一排缩略图，横向虚拟滚动，取代 `ReviewList.vue`；变淡 = 审过，红点 = 我驳回的，橙点 = 待审且 DPI 不足）；新 `ReviewBatch.vue`（批量视图）；`ReviewDetail.vue` 是详情栏的内容。`useMyReviews.ts`、`useReviewKeys.ts` 没改；"没看到这一版不能审""只看了封面要确认""对比看旧版时不能审"的代码没动。
  - 工具栏：文件夹下拉（"全部"、有我的页的文件夹和待审数、"刷新"、其他项目的待审）、进度"已审 x / y"、缩放（"适合 / 百分比"一个按钮）、旋转、修图、批量、ⓘ。图上方的小条放状态（上次驳回和"对比"、DPI 不足、只看了封面、正在看上一轮的版本、不能审的原因、对比时的分段控件）。
  - build、vue-tsc 过；m2-review 16/16（原有断言都在，加了：没有三栏残留、文件夹下拉、三种已审状态、详情栏点版本对比、批量 409、只看封面按 A / R 都先确认、E 原地修图后还是这一页且通过的是新版本）、m2-accept 13/13（顺手把审核分配三步的选择器改成 M17-5a 的名单）、m3-catalog-info 4/4。总控看了审核、驳回列表、批量三张截图。
  - 和 5.8 的文字不完全一样的：图下方左侧加了一行灰字"文件名 · 第几张 / 共几张"；第 1 轮但有多个版本的页小条上没有"对比"（按 C 或在详情栏点版本）；批量视图只列待审，所以确认框不再写"另有 n 个不是待审"；批量"全选"只选已加载的待审。
  - 没验证：超过 9 个驳回原因时列表的高度、窄窗口、打包的客户端和 Windows、几千页时缩略图的手感、"已加载的 500 页都审过时自动往后找待审"。
  - 遗留：`CatalogPlacementInfo` 还是带框的卡片；`scripts/lib/imageops-shots.mjs` 不带 `--out` 时会建一个空的 `docs/screenshots/m17` 目录；README 里 m2-review 的说明没改（M17-6）。

### [x] M17-5a web：工作台、审核分配、归类、导出
- 按 5.13"各页"重新布局这四页（和 M17-3 不相干，提前并行做）。功能逐项对照现有页面，一项不少，只是挪到菜单、详情栏、选择栏、落下的面板里。
- **结果**（2026-11-16，540b5e0）：只改 `web/`。
  - 工作台：五个大数字加灰字，去掉进度条、序号、箭头和解释文字；文件夹表用 `.ui-row`，审核列是细进度条；刷新、全部收起是页头图标按钮。
  - 审核分配：右栏拆掉。工具栏右边蓝色"分配给…"，点开名单（人、待办数，不能再审的标红写原因），**点一个人就执行**（按文件夹分配有确认框，按选中的文件分配和改派没有，同原来点按钮）；选了文件底部浮出选择栏（改派给…、撤回通过）；状态筛选和"改派…"在"…"菜单；分配记录、操作日志在 ⓘ 详情栏。
  - 归类：左右两栏顶上各一个路径下拉（目录树、归类树收在里面，新组件 `PathDropdown.vue`，拖文件夹经过时自动落下），中间蓝色"归档"和变灰原因；节点操作在"…"和右键菜单；件一行（件号、题名、要留意的橙红字、页数、锁），勾选后浮出选择栏批量锁定；封存、修改中是细横条（`StateBanner`、`SealBanner` 加了可选的 `thin`）。
  - 导出：整页是任务列表，行尾"…"菜单（明细、交付后变更、按原范围重新导出、取消任务），点一行开明细；"新建导出"是落下的面板，带范围进来自动打开。
  - 新增公用的 `components/ui/dropdown-menu/`（"…"菜单，reka-ui 自带的，没加依赖）。
  - build、vue-tsc 过；m3-dashboard 5/5、m2-assign 6/6（按新界面改了操作方式）、m9-catalog 13/13、m3-catalog-info 4/4、m3-catalog-settings 5/5、新写的 m17-export 6/6（新建 → 预检 → 导出 → 下载 → 明细 → 交付后变更 → 补交 → 取消 → 重新导出）。总控看了四页各一张截图。
  - 和原来不一样的小处：修改中横条的"三步进度"去掉了；件行"已封存"的小锁去掉了（只有已锁定显示锁）；导出进度的百分比数字、"同时最多 2 个执行器"那句去掉了；归类件行单击就出现选择栏。
  - 没验证到：真实鼠标把文件夹拖到下拉上；导出的生成中、失败、等待重试、正在清理、超页数这些状态；导出面板"按条目 → 选择…"；审核分配超 1 万页的提示。
  - 遗留：/files 的封存横条还是粗的（M17-5b 传 `thin`）；README 没加 m17-export 的说明（M17-6）；`doclite_dev` 里多了十来条导出任务和一套"M9 归档演示 20261115181058"（脚本本来就不清理）。

### [x] M17-5b web：文件目录、扫描上传
- 按 5.13"各页"重新布局这两页（等 M17-3 把修图入口改完再做）。功能逐项对照，一项不少。
- **完成标志：** build、vue-tsc；m1-organize、m1-scan、m2-rescan 等脚本改并全过；每页一张"原来的功能 → 现在在哪"的对照表。

- **结果**（2026-11-16，b2ec6f8）：只改 `web/`。
  - 文件目录：工具栏是后退、前进（新增，只在文件夹之间走）、文件夹名（点开是从根到这里的路径，取代面包屑）、灰字摘要、图标/列表、搜索、ⓘ、"…"、蓝色"上传"（下拉：文件 / 文件夹）；"…"里是新建文件夹、转到…、名称和备注…、排列、只看已驳回；选了东西底部浮出选择栏（修图、上传重扫件、移动…、下载、删除，"…"里移到第…页、复制）；右栏详情收进 ⓘ（默认收起，收起时不取快照和日志）；封存横条用 `thin`。右键菜单、对话框、键盘、实时刷新没动。
  - 扫描上传：工具栏中间"上传 / 待重扫 n"（记在地址栏 `/scan?tab=rescan`）；上传页顶上一条"监控这个文件夹 → 存到 · 监控中 · 暂停/开始"（点那两块就是修改），下面灰字（原件位置、扫描参数建议、监控方式）、一行计数（点一项筛选）、文件列表；待重扫是整页列表。
  - `PageHeader` 加可选插槽 `lead`、`title`；`lib/smoke.ts` 里自检读计数的选择器收窄（没跑 `--smoke` 验证，M17-6 跑）。
  - build、vue-tsc 过；m1-organize 9/9、m1-scan 8/8、m2-rescan 2/2、m2-viewer 8/10（两步要 210 MB 样本，没跑）、m1-accept 5/5、m9-catalog 13/13、m3-catalog-info 4/4、m12-image-edit 13/13、m12-image-batch 8/8；m2-accept 没跑（只改了两处地址）。总控看了文件目录多选、扫描上传两张截图。
  - `m1-organize` 的 `files-realtime` 原来失败是脚本的问题：从点按钮开始计 3 秒，把远程库上 1 秒多的写请求算了进去，连着三个操作又触发页面有意的"连续不断时去抖放宽到 2 秒"。脚本改成从收到响应算起、两次操作隔 2.3 秒。
  - 去掉的说明文字：详情栏"移动、改名都不会影响归类和审核"、热文件夹"本地子文件夹会建成同名文件夹……"、"最多显示 200 个……"、待重扫底部的说明。
  - 没验证：打包客户端、Windows、窄窗口、长路径截断、待重扫"加载更多"、后退前进在打包客户端里的置灰。
  - `doclite_dev` 根下新建了「M2-7 重扫演示」（m2-rescan 要它，原来的不知去向）。

### [x] M17-6 验收清单和收尾
- `docs/acceptance-checklist.md` 按新界面改（审核、图像处理两节重写，其余改文字和位置），加本机来源、保存到其他文件夹、下载到本机的用例。
- client 全部测试、web build、全部截图脚本；web release、客户端重新编译、`--smoke`。server 没改，不跑完整的 API 测试。
- **结果**（2026-11-16，8e736d1）：
  - 验收清单 3568 → 3811 行、219 → 227 条：第 8 节审核、第 13 节修图重写；其余各节逐条对着 `web/src` 核对文字和位置；第 0 节加了"M17 之后界面的几个通用位置"。原有编号都保留；新增 RESCAN-11（详情栏点旧版本对比）、IMG-30…36（本机来源、本机存到项目文件夹、下载到本机、保存到其他文件夹、手画的框只用于当前页、撤销只对原位置、同时修同一页 409）。**全部是读代码写的，没有在客户端里照着点过。**
  - README：加 m17-export、m2-review 的说明；m12 两个脚本和 devshell 改成"事件经 `/__devshell/events` 推给页面"。
  - 页面小修（文字）：四页"在左上角选择一个项目"改成"在侧栏底部"；"取不到看板数据"改成"工作台"；`imageops-shots.mjs` 不再在导入时建目录。
  - client gofmt、vet（含 windows）、`go test ./...`，web build、vue-tsc 全过。截图脚本 23 个都跑了：m0 13/13、m0-storage 3/3、m1-accept 5/5、m1-projects 6/6、m1-shell 14/14、m1-cache 4/4、m1-scan 8/8、m1-organize 9/9、m2-assign 6/6、m2-rescan 2/2、m2-accept 12/12、m2-viewer 8/8（两张要 210 MB 样本没跑）、m3-catalog-info 4/4、m3-catalog-settings 5/5、m3-dashboard 5/5、m7-audit 4/4、m7-license 7/7、m7-storage-migrate 5/5、m9-catalog 13/13、m12-image-edit 13/13、m12-image-batch 8/8；m2-review 15/16（`stale-guards` 整套跑时失败 1 次、单跑 2 次都过，原因没查清）；m17-export 主体 6 张过，两张收尾等"完成"超时（子任务的 server 不执行后台任务，导出由 9080 执行，页面收不到完成事件——推断，没直接验证）。
  - 客户端 `--smoke`（worktree 里 release、编译，独立数据目录）三次都是 31 步没有失败、退出码 0；scan_page 读到 6 个计数，M17-5b 改的选择器是对的。主流程五步和 rescan 没跑（没给样本）。
  - 合并后总控在 main 里 `npm run release`、`make build`，`client/bin/Doclite` 是新界面。
  - 核对时发现的页面问题见 M17-7。

## M17-7 改版后的小问题（M17-6 核对时发现的）

### [x] M17-7 client + web：十一处小问题、需求文字同步
- **结果**（2026-11-16，8a50bb8）：
  1. 展平书页后转方向丢矫正：`Compose` 里有 `dewarp` 操作时最后按最终的方向、角度再测一次，测不出时结果是 `nothing`（`TestComposeDewarpAfterRotate`）。
  2. 自动项测不出的提示按 `value` 区分：自动摆正"方向已经是正的 / 测不出这一页的方向"，自动纠斜"已经是正的 / 测不出倾斜"，展平书页"没有成行的字，或本来就是平的"。
  3. 擦除、黑白、锐化那一行下面加一行橙色小字（只擦污渍…、红章会变黑、会改变原貌）。
  4. /image：还在进行的批直接接上标记和详情；做完的批 10 分钟内、且有页在当前这一排里才接上（10 分钟是子任务定的）。"关客户端 → 再开 → 继续 → 做完"没有脚本验证。
  5. /image 里自动项在当前页测不出也记一行、标"这一页没有"（`useOpsEditor({ keepNothing: true })`）；单页编辑器照旧不记行。
  6. 审核分配选择栏"改派给…"、改派对话框"把 X 的全部改派"置灰的原因改用 `GuardedButton`。
  7. 件详情修改中横条的"去文件目录"改成跳 /files 的来源文件夹（改版前是在归类页左栏打开；现在左栏的树收进了下拉，跳过去更直接），没有 files 菜单的人不显示。
  8. /files 双击文件、右键"打开" = 查看原图（原来只是选中）。
  9. 扫描上传的失败原因、编辑器的错误提示最多三行换行显示。
  10. 计数说法：文件目录"选中 n 项"，审核分配"选中 n 页"；归类"选中 n 件"不变。
  11. 归类右栏、导出行尾的"…"和"本次操作"每行的 × 加悬停提示。
  12. requirements 5.3、5.5、5.8、5.9、5.11、5.12 的几处文字按现在的界面改了（不改规则）。
  13. `m2-review-stale-guards` 偶发失败是脚本时序：重扫后图先换成 v2 时列表那一行还是"已驳回"，这时按 A 不起作用（页面行为是对的）；脚本改成按 A 前等 `data-can-act=true`。没复现出那次失败，结论是读代码得出的。
  - client gofmt、vet（含 windows）、`go test ./...`，web build、vue-tsc 过；m12-image-edit 13/13、m12-image-batch 8/8、m2-review 16/16、m2-assign 6/6、m1-organize 9/9、m1-scan 8/8、m9-catalog 13/13；m17-export 6 张过、两处收尾等"完成"超时（同 M17-6，子任务的 server 不执行后台任务）。第 4 条的重启路径、第 6、7、9、11 条没有脚本断言；m2-accept 改了一处文字没跑。
  - 合并后总控在 main 里重新 `npm run release`、`make build`。

## M17-8 打包的客户端里图像处理页打不开（用户 2026-11-22 发现）

### [x] M17-8 client + web：命令没有结果时交回 null；组件异常抛到全局
- **现象**：打包的客户端里点"图像处理"，右边整页是空的（连标题都没有）。截图脚本（开发壳）和 `--smoke` 都没发现。
- **原因**：没有批次时 `imageedit_batch_status` 返回 nil，Wails 把 nil 写成 `{}`，页面把它当成一批，读 `recent.counts.done` 抛异常，组件没渲染出来。开发壳自己编码结果，nil 是 `null`，所以脚本测不出。
- **结果**（2026-11-22）：
  1. `Bridge.Invoke` 没有结果时交回 `json.RawMessage("null")`（所有命令一起改，BRIDGE.md 写明）。
  2. web `app.config.errorHandler`：组件里没接住的异常写控制台后异步抛到 window（Vue 正式构建里本来只写控制台）；`--smoke` 的 pages 一步靠 window 的 error 事件，以后能发现打不开的页面。
  - 先在没修的客户端上加第 2 条复现出 `/image：TypeError … counts.done`，修后打包的客户端 `--smoke`（含 pages 14 页）通过；client gofmt、vet（含 windows）、`go test ./...`，web build 过；m12-image-batch 8/8、m12-image-edit 13/13。
  - 没验证：别的页面在打包的客户端里点进具体操作后有没有同类问题（pages 一步只打开每页的初始状态）。

## M17-9、M17-10 用户试用时提的两处（2026-11-22）

### [x] M17-9 web：角度、亮度、对比度的滑杆两头加 − / +
- **结果**（39b780e）：每点一下走一格（角度 0.1°，亮度、对比度 1），到头置灰；连着点算一步，鼠标移出这一行后再点是新的一步。m12-image-edit 13/13（加了断言）。

### [x] M17-10 client + web：本机图片、文件夹可以拖进图像处理页
- **结果**：窗口 `EnableFileDrop: true`，`WindowFilesDropped` 只收落点是 `data-file-drop-target="image-local"` 的；新命令 `imageops_take_drop`、事件 `imageops:drop`；运行时白名单放行 `Window.FilesDropped`；页面确认后取走、切到本机来源，拖动时描一圈提示。requirements 5.12、第 10 节，BRIDGE.md 同步。
  - client gofmt、vet（含 windows）、`go test ./...`，web build 过；m12-image-batch 8/8（devshell 的 `/__devshell/drop` 模拟拖放）；打包的客户端 `--smoke`（含 pages）通过。
  - **没验证**：真的从访达拖文件进打包的客户端（脚本只能模拟到"壳收到路径"这一步之后）；Windows 上打开文件拖放后归类页拖文件夹是否照常（Wails 3.1.0 的说明是不影响，以前的结论是会失效）。
  - 页面能自己发 `Window.FilesDropped`（等于给路径），是"页面给不了路径"的例外，见 BRIDGE.md。

### [x] M17-11 client：标点很少的页也能自动摆正
- 用户拿真实扫描件（成绩单，以表格为主）试：转 90° 后点"自动摆正"提示测不出。查实：字的横竖、行距都分得清，只是标点只有 4 票，不到 `orientMinVotes`（5）。
- `orient.go` 加 `orientCleanVotes = 3`：一张反对票都没有（这个方向上另外两种、另一个方向上全部为 0）时 3 票就够；有反对票的仍按原来的 5 票、3 倍。
- 验证：`imageedit`、`imageops`、`imagebatch` 测试通过（原有"测不出"的用例都还测不出）；这张图四个方向都测对。只对着这一张真图调过，继续收真实扫描件。

## M18–M20 模型辅助的修图、服务端文字识别、处理流程（规划，用户 2026-11-22；服务端图像接口 2026-11-23）

需求 requirements 5.14，设计和分步计划 `docs/design-models-ocr.md`（新会话接手先读它）。

### [x] M18-1 client：推理层（ONNX Runtime）加文档方向模型，自动摆正"模型优先、规则兜底"
- **结果**：
  - 推理库：NuGet 官方包 `Microsoft.ML.OnnxRuntime` 1.32.0（用户确认用这个渠道；核对了 NuGet 登记的 SHA-512 和包里微软的签名）。macOS arm64、Windows x64 两份库文件 gzip 后放在 `client/internal/infer/lib/`（13.4 MB、7.2 MB，连 LICENSE、ThirdPartyNotices），用户定放进仓库。
  - `internal/infer`：purego 调 C 接口（不用 cgo，函数在表里的位置照头文件数，见 `capi.go`），按平台 embed 推理库，第一次用时解到数据目录 `runtime/onnxruntime-1.32.0/`，加载前核对 SHA-256、删旧版本目录；会话一个线程，可以并发 Run；关掉 Windows 版的使用统计。别的平台没有库 → 不可用。
  - `internal/docmodel`：embed 方向模型（`models/`，Apache 2.0），预处理照官方 yml（短边 256、中间裁 224、ImageNet 归一化，按面积平均缩小），实现 `imageedit.Models`。
  - `imageedit`：新接口 `Models`（`SetModels` 由壳注入）；`DetectOrient` 改成方向模型概率 ≥ 0.8 用模型的，否则规则法，规则法照样跑、两边不一样时记日志。接口、操作列表、界面都没变。
  - 壳：`Run` 和 devshell 里装上模型、后台先加载；`--smoke` 第一步 `models`（推理库能加载、模型能跑，失败只记下）。
  - 文档：requirements 5.12（自动转正）、5.14（已做）、第 6 节（引擎、数据目录、自检）、第 9 节（用户的决定）；设计文档；README 自检；CLAUDE.md 技术栈；验收清单 IMG-17 的说明。
- **验证**：client gofmt、vet（含 windows）、`go test ./...` 过；新测试：固定输入对照记录的输出、合成扫描件四个方向、空白页、并发（`GOGC=1` 连跑也过）、解库（坏了重新解、删旧版本）、坏模型报错、imageedit 用假模型测"模型优先、规则兜底"。打包的客户端 `--smoke` 32/32（29080，doclite_dev，JOB_CONCURRENCY=0）：第一次加载连解库 832 ms，在后台做。
  - 真实扫描件 `0068.jpg`（成绩单）四个方向、9 张合成扫描件：模型和规则法一致、都对，概率约 0.92～0.93。规则法测不出、模型测对的：英文页、字很少的页、带照片的页、竖排页。仍测不出的：空白页（0.25）、照片（0.33）、只有数字的合成表格（0.73，没过门槛）。
  - 每页多花：预处理加推理约 10 ms（M3 Pro）；一页的自动摆正平均 51 ms → 63 ms（规则法照样跑）。可执行文件 39.6 MB（多约 20 MB）。
- **遗留**：
  - Windows 没验证（加载、结果、包大小）；Windows 的推理库依赖 VC++ 2015–2022 运行库（MSVCP140、MSVCP140_1、VCRUNTIME140、VCRUNTIME140_1），安装包（M8）要带上，缺了只是退回规则法。
  - macOS 的推理库要 macOS 14 以上（客户端是 12 以上），更旧的系统退回规则法。
  - 门槛 0.8 只对着一张真图和合成样本定的，继续收真实扫描件（以表格为主的、字少的、竖排的、倒置的）。
  - M18-2 要用户的真实扫描件；文字检测模型（PP-OCRv6 det tiny）的官方 ONNX 文件还没核实。
### [x] M18-2 client：文字检测模型，纠斜、去噪等逐项对比后接入
- 用户 2026-11-22 说"你继续做吧。做完统一验证处理过程的文件"：没有新的真实扫描件，先用合成样本和 0068.jpg 对比，最后统一给用户看对比页。
- **结果**（c2fd514）：PP-OCRv6_tiny_det 官方 ONNX（HuggingFace revision 2ba1506c，1.78 MB，Apache 2.0）嵌进 docmodel，DB 后处理自己写；`imageedit.Models` 加 `TextBoxes`（旋转矩形，可按比例换分辨率）。
  - 接了：**自动纠斜**（文字行方向按长度平方加权取中位数，行少时用短框连线；投影法测不出用它，一致用投影法，差得多时文字框有把握才用它）；**去黑边**（框切进文字框超过短边一半时往外推）。
  - 没接：去装订孔（文字框排除不掉列表符号 ● 的误判，距离也分不开）；去噪、去底色（生成时的，模型帮不上或不值得让结果依赖有没有模型）。
  - 对比（每个样本转 13 个角度）：框线为主的表格投影法错 11 次、新的错 1 次（平均误差 1.18° → 0.25°）；淡字配黑底板从 13 次测不出到全对；其余样本（含 0068）不变。歪着只去黑边时旧的会切到字，新的不切。
  - 每页多花：模型长边 960 跑一次约 97 ms；批量"纠斜 + 去黑边 + 去装订孔"每页 41 → 139 ms。推理库跑一次多占约 65 MB，`prepareExtra` 96 → 112 MB。自检 models 一步加了文字检测。
  - 对比页 scratchpad `m18-2/compare/index.html`（汇总页见 M18-5）。
- **遗留**：现有去噪点（中、大档）会去掉孤立的逗号（scan-border）；找装订孔会把左边距的大 ● 当成孔；门槛要真实的框线表格页、淡字页再调；模型把纸边误认成字时去黑边的框会被推进黑边（样本上没见到）；可优化：投影法峰很高时不跑模型（省约 100 ms）；Windows 没验证。

### [x] M18-3 client：展平模型（先对比，好才接）——比过，不接
- **结果**（只做对比，不改代码）：UVDoc 官方 ONNX（31.7 MB，Apache 2.0）。输入整张图（BGR、只 ×1/255），内部缩到 712×488，网格 45×31 的二维反向映射，输出是展平后的图（要拿网格得改图的输出）。
  - 弯的书页（合成 5 张）：剩下的弯规则法 0.7～0.9 px（中位），UVDoc 1.2～2.9 px；UVDoc 整体放大 2～6%、页边被裁、页眉横线扭成 S 形，长处只是把书脊旁压窄的字展宽。
  - 平的页（4 张合成 + 0068）：规则法都不改；UVDoc 每张都改，放大 6～17%，局部挪 11～69 px，行反而变弯（0068 最弯的一行 1.8 → 16.1 px），用门槛分不开平的和弯的。
  - 手机拍的页 UVDoc 明显好（去背景、摆正透视），但我们用平板扫描仪。
  - 每页约 0.42 s、峰值内存 240～604 MB；客户端会从 39.6 MB 变成约 71 MB。
  - 结论：**不接**（三种接法比过：折算成竖直网格不如规则法；加二维网格只适合手动的"拍照展平"、约 1～2 周、edit_ops 4 KiB 放不下网格）。以后真有手机拍照的需求再单独立项。对比偏向规则法（书页是合成的），拿到真实书页后按同样步骤再跑。
  - 对比页 scratchpad `m18-3/compare/index.html`（汇总页见 M18-5）。
### [x] M18-4 client + web：印章增强、文字增强、去底色改进
拆成：M18-4a（client：印章增强、去底色改进）→ 桥约定（能力 `imageops2`、`text_enhance`、`imageops_models`、`model_unavailable`）→ M18-4b（client：文字增强、`imageops_models`）∥ M18-4c（web：两个新按钮）→ M18-5。
#### [x] M18-4a client：印章增强、去底色改进
- **结果**（5247e88）：settings `seal` 和操作 `seal`（只对彩色原图）：每个像素按局部纸色归一，色度（起点跟着这一页的杂色）× 色相（红、品红、紫、蓝）× 深浅（黑字、深灰、章压字处不算）= 是印章的程度，吸的墨三个通道同倍数加重（色相不变），不是印章的像素一个字节不变；红头的红字、蓝签字、照片里红蓝紫的也会加深（接受）。去底色的纸色估计能跟上阴影、上下边、书脊旁变暗（书脊最边上 1 mm 从 90～107 提到 200～231），原来均匀的页逐像素平均差不到 1 级；同时开了印章增强时不把淡章拉白。engine 换成 `doclite-client/2`（只写进 edit_ops，没有地方读它）。印章增强全尺寸 A4 300 dpi 约 40 ms。
- 对比页 scratchpad `m18-4a/compare/index.html`（汇总页见 M18-5）。
- **遗留**：开了二值化时印章增强不起作用但照样记 applied（可能出像素不变的版本）；两边都有很陡阴影的角上仍留一点灰；照片里接近纸色的浅色（人脸）照旧会被白化；发黄纸上的铅笔灰去底色后偏蓝、再开印章增强可能被加深；淡蓝章在明显发黄的纸上只开印章增强可能分不出（先去底色就行）；旧的 `BatchOps` 没加 seal（新界面走 imageops）；0068 上没有章，参数只在合成样本上调过。
#### [x] M18-4b client：文字增强、`imageops_models`
- **结果**（8d13ea2）：settings、操作 `text_enhance`（1 位黑白原图 not_applicable）。生成时在这一步的图上用文字检测模型找文字行（全尺寸时按预览的比例先缩小一份给模型，预览和保存找到的行基本一样；最近 8 张图的框按像素散列留着），行里比纸暗 8% 以上的像素按"这一笔有多深"（周围 0.5 mm 内最深处）定倍数加深吸的墨：淡字约 2～3.3 倍、黑字 3%～7%，同一笔倍数一样（轮廓不变、不加粗），彩色同倍数（色相不变）；行外、行里的纸一个字节不变。
  - **偏离约定一处（总控接受，汇总页请用户确认）**：红、品红、紫（印章色）的像素和挨着它们 0.5 mm 的不加深——照字面做，文字行的矩形切过红章，章上出方块。代价：红头字、红笔字不靠文字增强加深（用印章增强）。
  - **用户 2026-11-23**：只靠颜色分不开印章和红字（红头、红笔字也是红的）→ 服务端检测接口给章框，M19-3、M19-6 改印章增强、文字增强。
  - 模型用不了：`model_unavailable`（`infer.Error{Reason}` 给不带路径的原因，`imageedit.Models.Available()`）；`imageops_models`、能力 `imageops2`；自检 models 一步顺带生成一次文字增强。`imageedit.Render` 改成返回 error。
  - 耗时（M3 Pro，A4 300 dpi）：全尺寸这一步约 145～170 ms（模型约 100 ms），整页生成 240～300 ms；预览第一次 120～150 ms、框在缓存里 15～20 ms。
  - 对比页 scratchpad `m18-4b/compare/index.html`（汇总页见 M18-5）。
- **遗留**：模型找不到的字不加深（压在章下的灰字落款，合成样本上没找到）；蓝章不算印章色，落在文字行里会加深、可能出方块；穿过文字行矩形的淡线、行里的颗粒污点也会按同倍数加深；参数只在合成样本和 0068 上调过；Windows 没验证。
#### [x] M18-4c web：印章增强、文字增强两个按钮
- **结果**（4a21d1e）："颜色"组接在锐化后：印章增强、文字增强，点了加一行（默认中，可改轻 / 中 / 重），行下"会改变原貌"。没有 `imageops2` 不显示；印章增强在灰度、1 位黑白原图上置灰；文字增强在 1 位黑白原图、`imageops_models` 说用不了（或调不通）时置灰，气泡写原因；操作栏下按图的颜色写一句哪几项做不了（testid `ops-color-note`）。编辑器和 /image 共用 OpsPanel。`model_unavailable` 显示它的 message。顺手：置灰的按钮去掉 `pointer-events-none`（原来悬停出不了说明气泡）；"这一页用不上""这一页没有"挪到行下。
  - m12-image-edit 16/16、m12-image-batch 11/11（P_09 带红章的彩色页、灰度页的置灰）；文字增强能用时的完整流程断言已写好，合并后在 M18-5 跑。
- **遗留**：1 位黑白原图、参数里又开过黑白时印章增强不置灰（点了弹"这张图用不上"，同原来的 bwOriginal）；m17-edit-rescan 偶发超时一次，单跑通过。
### [x] M18-5 收尾：验收清单、全部测试、web 发布、客户端重编、自检，汇总对比页给用户统一验证
- **结果**（88696c4）：验收清单加 IMG-37 印章增强、IMG-38 文字增强、IMG-39 去底色（阴影页）、IMG-40 自动纠斜、IMG-41 自动摆正（以表格为主的倒置页）；样本 `修图模型/` G01–G07（新样本 scan-faint、scan-shadow、scan-table-flip 等，合成、150 dpi），0.7 节的生成脚本同步；IMG-28 的黑白页改用 `格式/bmp-1bit.bmp`（原来那张在 RESCAN 里已重扫成彩色）。各条在 devshell 里实际点过（没在打包的客户端里点过）。
  - 发现 M18-2 的纠斜规则在只有两三行字的页上会把测对的投影法盖掉（歪 2° 测成 12.1°，48 张错 8 张）→ M18-2b。
- **M18-2b**（d40762b）：连线测的角度只在投影法测不出时用；"有把握"只认至少 3 行文字行；参与连线的框分数 ≥ 0.7。三列对比（只投影法 / M18-2 / 新规则）：新规则在 M18-2 的旋转扫（11 个样本 × 13 角度，含 0068）、难例、M18-5 的 48 张短横条页和 96 张框线表格页上**没有一张比只投影法差**；比投影法好的是投影法测不出的淡字配黑底板页。代价：框线为主、字很少的表格又只靠投影法（最大误差 2.1°，可能纠不全、不会转错）。IMG-40 的样本换成淡字配黑底板（scan-faint-board.jpg，删掉 scan-table.jpg）。
- **在 main 上**：web 发布（0.1.0）、`client/bin/Doclite` 重编（41.5 MB）；client gofmt、vet（含 windows）、`go test ./...` 过；截图 m12-image-batch、m12-image-edit 全过（文字增强完整流程走通，m17-image-inplace 不再偶发失败），M18-5 时 m2-review 16/16；打包的客户端 `--smoke` 32/32（models 一步 50 ms）。
- **汇总对比页**：`doclite-project/doclite-m18-compare/index.html`（本机看；含 0068 的图，不外传）。
- **遗留**：IMG-30 的说明还写着"不能把文件拖进窗口"（M17-10 已能拖）；新清单条目没在打包的客户端里手点；模型用不了时置灰那条在这台 Mac 上测不了；Windows 上推理库、模型都没验证（M8）。
### M19 服务端图像接口（检测、处理）、文字识别（用户 2026-11-23 定：服务端提供两套图像接口，功能拆开；修图引擎挪到共用模块）
设计 `docs/design-models-ocr.md` 第 5 节（5.0 职责划分、接口、章框、客户端怎么改、5.7 以后怎么扩展；同日独立审查过一轮）、第 6 节（识别）。先后：M19-1 → M19-2 ∥ M19-3 → M19-4 → M19-5 ∥ M19-6；M19-7 起是识别。
#### [x] M19-1 imaging + client：共用模块 `imaging`（设计 5.1）
- 仓库根下新建 Go 模块 `imaging/`（`doclite/imaging`，尽量 `go 1.25`）。从 client 挪：`imagehdr`、`imgdecode`、内存预算（从 `tiles/memory.go` 拆出来）、`imageedit`、`imageops` 的 `ops.go`/`compose.go`、`infer`（连 `lib/`）、`docmodel`（连 `models/`）；client 用 `replace` 引用。测试样本复制一份进 `imaging`。
- 同时把全局状态改成传入的对象：`imageedit.SetModels`、内存预算、文字框缓存（客户端建进程级的默认）；引擎里给人看的话不写死客户端的说法；像素上限改成参数。客户端的行为不变。
- 改模块规则：CLAUDE.md"三个模块""目录"、requirements 1.3、README（server、client 都可以引用 `imaging`，server 和 client 之间仍互不引用）。
- 完成标志：client gofmt、vet（含 windows）、`go test ./...` 过；`imaging` 的 gofmt、vet（含 `GOOS=windows`、`GOOS=linux`）、test 过；同一组样本挪前挪后生成的图逐字节一样；修图截图脚本（m12-image-edit、m12-image-batch）、打包的客户端 `--smoke` 过。
- **结果**（957bdd1）：`imaging/`（Go 1.25.0；purego v0.11.1、x/image v0.44.0、x/sys v0.47.0）有 `imagehdr`、`imgdecode`（加了从 tiles 挪来的 `Pixels`、解码内存估算）、`membudget`（新）、`imageedit`、`imageops`（ops、compose）、`infer`、`docmodel`，都用 `git mv` 挪；测试样本自带一份。客户端剩 `tiles`、`imagecache`、`upload`、`imagebatch`（收了 `names.go`）、`detectcache`（原 `imageops/cache.go`）、新的 `editenv`（进程级的修图环境和引擎错误的客户端说法）、壳。
  - 去掉全局状态：`membudget.New(limit)`（`Acquire`、不等待的 `TryAcquire`、`Release`）；`imageedit.NewEnv(EnvConfig{Models, Log, Memory, MaxPixels})`，入口改成 `env.Open`、`env.LoadPreview`、`env.Generate`、`env.Render`，`Preview` 带着建它的 Env，文字框缓存在 Env 里；`SetModels`、全局预算没了。推理库一个进程加载一次照旧。客户端一个预算（1.5 GiB）给封面、切块、修图共用，一个 Env。
  - 引擎的话改成不分调用方（"超过上限"），错误带宽高、要多少内存、上限；客户端 `editenv.Message` 换回原来的原话，界面看到的不变。
  - 逐字节对照（不提交的临时程序）：客户端 21 张、服务端扫描件 13 张、0068（原地读）× 33 种操作组合（每种出合成的参数、预览、裁剪前预览、整张生成、批量式生成），加封面、缩略图、切块、检测结果、旧的 Merge：每轮 5519 条，有模型、没模型各一轮，挪前挪后**全部一样**（报错的话也一样）；挪前跑两次也一样（引擎是确定的）。总控复核了对照结果文件。
- **验证**：imaging gofmt、vet（含 windows、linux）、`go test ./...`（Go 1.25.5）过；client gofmt、vet（含 windows）、`go test ./...` 过（总控复跑）；`wails3 package` 能编（`../imaging` 的 replace 没问题）；截图 m12-image-edit 16/16、m12-image-batch 10/10；打包的客户端 `--smoke` 过（29080、doclite_dev、JOB_CONCURRENCY=0，models 一步过）。
- **遗留 / M19-2 要知道的**：服务端在 `app` 里建自己的 `membudget`、`imageedit.Env`（像素上限、预算来自配置，`TryAcquire` 给 503 `busy`，话按错误字段自己写）；`server/internal/platform/imagehdr` 还在（比对后删）；Docker 构建要带上 `imaging/`；客户端编进来的是 x/image v0.45、x/sys v0.48，服务端会是 v0.44：两边"结果一样"要在 M19-5 的逐字节测试里核对（必要时服务端升到同一版）。`upload`、`tiles` 各带了几个夹具副本（不再读 imagehdr 的目录）。截图时 vite 另用了 25173 端口。
#### [x] M19-2 imaging + server：服务端推理和模型（设计 5.2）
- 版面模型文件约 130 MB：**用户 2026-11-23 定只放本地、先不提交**（设计 5.2）。放在 server 下一个不提交的目录（路径可配置），启动时核对大小和 SHA-256 后从文件加载；README 写来源、校验值、放哪。
- `infer` 扩展（多输入、多输出、非 float32、每个会话的线程数；客户端结果不变）；Linux x64 推理库（同一个 NuGet 包，核对 SHA-512）；推理库目录的配置项。
- 版面模型 PP-DocLayout_plus-L 和 PP-DocLayoutV3 在样本上比（找章：大、小、淡、章压字、蓝、椭圆、方；红头、红笔字、红表格线不能当成章；每页耗时、内存），选一个，放 `imaging/layout`（客户端不引用）。
- server 新模块 `internal/imaging`（handler、service）：启动时后台加载修图模型（`docmodel`）和版面模型，同时处理的个数、内存预算（不等待，503 `busy`）、"能不能用"。这一步还不开接口。
- 上传的文件头校验改用 `imaging/imagehdr`，删掉 `platform/imagehdr`（先比对两份一致；上传拒收规则不变，upload 相关 API 测试过）。
- 改硬性规则 11（requirements 第 2 节、CLAUDE.md）：server 可以解码、检测、处理图片，只在图像接口里；不改存着的版本。改 requirements 1.4 的内存目标（图像接口的内存有上限）。
- Docker 基础镜像要 glibc：在 Linux 上验证 purego 加载推理库（能做就在开发机的 Docker 里试，不行写进遗留）。
- **结果**（f206c82）：
  - `infer`：`NewSessionWith(model, {Threads, LowMemory})`、`RunNamed`（按名字多个输入、多个输出，float32/int32/int64）、`Inputs/Outputs`、`Close`；旧的 `NewSession`/`Run` 照旧（客户端一个线程）。Linux x64 推理库（同一个 NuGet 包，核对了 SHA-512；gzip 后 13.1 MB；要 glibc ≥ 2.28）。
  - 版面模型比过选 **PP-DocLayoutV3**（合成的 27 页 23 个章找到 20 个，章压字、淡章、16 mm 小章都在 0.59～0.94；plus-L 只找到 5 个、章压字基本找不到；红头、红笔字、红表格线、红色标志、0068 最高 0.09）。门槛 0.3。漏的是密度 0.18～0.28 的极淡章、12 mm 压字的小章。M3 Pro 每页 2.0 / 1.1 / 0.6 秒（1 / 2 / 4 线程）；加载后常驻约 0.4 GB，跑一次峰值再多约 0.5 GB（LowMemory），所以一次只跑一个。
  - `imaging/layout`（只有服务端引用）：`Open` 先核对大小和 SHA-256，`DetectSeals` 实现 `imageedit.SealDetector`；错误带不含路径的原因。
  - `server/internal/imaging`（只有 service，还没有接口）：启动时后台加载推理库、修图模型（和客户端同一组）、版面模型；`Env()`（印章检测器总在，模型用不了时报 unavailable 和原因）、`Capabilities`、`Acquire`（不等待：没名额或预算不够 `ErrBusy`、超过整个预算 `TooLargeError`）。配置 `RUNTIME_DIR`（默认 `TMP_DIR/runtime`）、`LAYOUT_MODEL_PATH`（默认 `models/PP-DocLayoutV3.onnx`，相对 server 的工作目录）、`IMAGING_CONCURRENCY`、`IMAGING_MEMORY_MB`（默认 1536）。
  - 上传改用 `imaging/imagehdr`（两份代码本来一样），删掉 `platform/imagehdr`；夹具挪到 `server/testdata/encoding`。
  - 改了硬性规则 11（requirements 第 2 节、CLAUDE.md）、requirements 1.4（图像接口的内存有上限，写了实测数）。
  - 模型文件按用户的决定只放本地（不提交）：`server/models/PP-DocLayoutV3.onnx`，取法见 `server/models/README.md`（总控已放到主目录）。
- **验证**：imaging、client、server 的 gofmt、vet（含 windows、linux）、单元测试过（总控复跑；带模型时 layout 的测试也过）；M19-1 的逐字节对照 5519 条全部一样（总控复核）；上传相关的 API 测试 19 个过；server 在 29080 有模型、没模型各起一次：都正常服务，没模型时只是 seals 不可用（RSS 192 MB / 494 MB）。
- **遗留 / 后面要知道的**：Linux 版 server 因为 purego 变成动态链接（33 → 56 MB），Docker 要用带 glibc 的基础镜像，Linux 上真正加载推理库没验证（M8）；检测器没有 ctx，一次约 0.6 秒取消不了，并发的检测在版面模型的锁上排队；`imageedit` 的预览内存估算没导出，M19-4 的 `Acquire` 要用；"模型能用"的 API 测试要本地模型，没有时跳过；门槛 0.3 拿真实的盖章页、红头文件再调（M19-6）；服务端 x/image v0.44、客户端 v0.45，M19-5 的逐字节测试核对。用户的 9080 重启后会多占约 0.3～0.9 GB 内存（有模型时）。
#### [x] M19-3 imaging：参数加 `seals`，印章增强、文字增强按章框做（设计 5.3）
- 先定约定：`seals` 的写法（没有这个键 / `[]` / 框，原图坐标，最多 20 个）写进 requirements 5.12 和 `client/BRIDGE.md`。
- 引擎：章框从原图坐标换到印章增强这一步（旋转、纠斜、弯曲矫正、裁剪）；印章增强只加深框里的，文字增强框外的红字照常加深；没有 `seals` 时结果和现在逐字节一样。
- 合成代码：`SealDetector` 接口；有印章增强或文字增强、参数里没有 `seals` 时调它；测不了不写 `seals`、结果里写原因。
- 可以和 M19-2 同时做（只动 imaging）。
- **结果**（2871c80）：约定写进 requirements 5.12、`client/BRIDGE.md`：`seals` 没有（或 null）= 照 M18；`[]` = 测过没有章；框 = 整数、≤ 20 个、原图按文件方向转正后的全尺寸坐标。操作结果加 `unavailable`（带 `reason`，只有它带）。edit_ops 各项填满（30 个擦除框、200 点网格、20 个章框）3932 字节 < 4 KiB。
  - 引擎（`imageedit/seals.go`）：在 Render 里把章框从原图坐标换到印章增强这一步（旋转精确、纠斜取外接框、弯曲矫正按整个网格最大的位移加高，各多 1 px；缩放和裁剪用擦除框同一套），按行存成区间。有 `seals` 时印章增强、去底色"不拉白淡章"、文字增强"不加深印章色"都只在框里；框里印章增强的结果和按颜色的逐字节一样，框外一个字节不变。
  - 合成：`imageedit.SealDetector`（`DetectSeals(img) (boxes, ok, reason)`，放在 `EnvConfig.Seals`，可为空，不进 `Models`）；`Compose` 签名不变，记了印章增强或文字增强、参数里还没有 `seals`、彩色原图时，按最后的旋转把预览转正交给它，结果换回原图坐标、留分数最高的 20 个。没有检测器 → 不写（客户端现在就是这样，行为不变）；测不了 → 印章增强 `unavailable`，文字增强照 M18；没有章 → 印章增强 `nothing`，只开文字增强时记 `seals: []`。
  - 测试：`imageedit/seals_test.go`、`imageops/seals_test.go`（解析、换算、框里框外、`[]`、合成的各条规则、真 PNG 走一遍）。M19-1 的逐字节对照重跑 5519 条全部一样（总控复核了结果文件）；imaging、client 的 gofmt、vet（含 windows、linux）、test 过（总控复跑）；截图 m12-image-edit 16/16、m12-image-batch 10/10。
- **遗留 / 后面要知道的**：检测器接口没有 ctx，服务端、HTTP 的实现自己控制超时（M19-4、M19-6）；客户端的 `detectcache` 对 `DetectSeals` 只是转发，M19-6 按原图缓存（`unavailable` 不缓存）；M18 存过按颜色的印章增强、再修时开了印章或文字增强的页会写上 `seals`，之后按框做（存着的版本不变）；边长 ≥ 10000 像素又各项都填满时 edit_ops 可能略超 4 KiB（实际网格的位移远小于上限，不会遇到）。
#### [x] M19-4 server：能力查询、检测接口——印章在哪（设计 5.4）
- 接口约定（路径、字段、错误码、权限、上限）先写进 requirements 第 8 节给用户看，同意了再做。
- API 测试：正常（合成的盖章页找到章、红头不当章）、没有章、不认识的 `what`、坏图、太大、没登录、没权限、忙（503 `busy`）、模型用不了时那一项 `unavailable`。
- **结果**（74771b6；约定用户 2026-11-23 确认）：`GET /api/imaging/capabilities`、`POST /api/imaging/detect`（`server/internal/imaging/handler.go`），菜单 image、files、scan、review 任一，不分项目、不写库、不记审计。
  - 和草案不同或补的：格式不支持 415（同上传）；`items` 总有（用不了是 `[]`）；`score` 三位小数、框最多 20 个、分数高的在前；能力里的 `model` 总写；`what` 去空白、去重，不认识的写 `details.unknown`；503 带 `Retry-After: 3`。宽高和框是**传进来那张图**转正后的像素：传原图可以直接记进 `seals`，送缩小的预览时客户端自己换回原图（M19-6）。
  - 收图复用上传的代码（`UploadBody`、`file.Service.ReceiveImage`：大小上限、空闲超时、临时文件 `TMP_DIR/uploads`、文件头校验和错误分类同上传），所以 `internal/imaging` 引用 `internal/file`。图像上的事在 `imaging`：`Preview.DetectSeals`（预览长边 2400 上找、换回全尺寸、带分数）、`Source.PreviewEstimate`。
  - 准入：`Service.Acquire` 返回 `*Lease`（`Shrink` 先还内存、名额留着，`Release` 全还；M19-5 也用）：解码缩小完就把预约缩到预览图大小，排队等版面模型时不占着大图的预约。`imaging.Options.Seals` 可以装别的检测器（测试用假的，装了就不加载版面模型）。
  - **独立审查后修的**（审查员实测估算 vs 堆峰值）：TIFF 解压炸弹（280 KB 的 Deflate 条带解出 930 MiB，是估算的 5.2 倍）→ `imgdecode` 解 TIFF 前把 LZW、Deflate、PackBits 的每块先流式解压数字节，超过整块应有的 + 1/16 + 64 KiB 按坏图 400；估算偏小的几类改准：渐进式 JPEG（系数 4 字节/分量/像素，CMYK 另加）、带 tRNS 的灰度 PNG（NRGBA / NRGBA64）、极宽极高的图（行缓冲、缩小的累加行和权重超过 16 MB 余量的部分）。正常格式的估算逐字节不变（87 个文件里 76 个一样，变了的都是这几类）。临时文件 panic 也删；太小（< 2 px）的图当没有章。
  - 测试：API 测试 5 个（`-run 'Imaging'`，`TestImagingSeals` 要 `LAYOUT_MODEL_PATH`，没有就跳过）：权限表、字段和错误码、像素和大小、预算 413、忙 503、TIFF 炸弹 400、假检测器的 ok 响应、版面模型找到合成盖章页的章、只剩红头时没有章、EXIF 方向 6。
- **验证**（总控复跑）：imaging、client、server 的 gofmt、vet（含 windows、linux）、单元测试过（imaging 带模型）；`-run 'Imaging'` 带模型 5 过、不带 4 过 1 跳过；上传相关 `-run 'Folder|Upload|TestPermsFiles|Image|Rescan'` 过；M19-1 的逐字节对照有模型、没模型各 5519 条，改前改后**全部一样**（改前的主线也和 M19-1 当时一样）。29080 实测（带模型）：找一页 0.56～0.83 秒；同时 8 个时 6 个排队、2 个立刻 503；空闲 RSS 约 0.5 GB，检测后约 1.05 GB，4 张大渐进式图压测峰值约 1.38 GB。
- **遗留 / 后面要知道的**：客户端用同一份估算，渐进式 JPEG、带 tRNS 的灰度 PNG 的大图 too_large 门槛更保守（渐进式彩色约 1.3 亿 → 4400 万像素，A4、A3 300 dpi 不受影响）；客户端切块用 `DecodeBytes`，拿不到极宽图行缓冲那一项。整张图收完才查准入（忙时要传完才拿到 503，同上传）；检测器没有 ctx，取消不了；LZW 炸弹没有单元测试（Go 没有 TIFF 的 LZW 编码器，和 Deflate 同一段检查）；渐进式 4:2:0 按不抽样估、多估约一倍；简笔画的"章"（红圈加一道杠、没有字）模型不当成章，门槛在 M19-6 拿真实盖章页再调。
#### [x] M19-5 server：图片处理接口（设计 5.5）
- 接口约定同 M19-4，先给用户看。
- API 测试：几组操作的结果和 `imaging` 直接生成的逐字节一样；返回的 `edit_ops` 能原样当参数再生成出同一张图；自动类测不出时写 `nothing`；模型用不了时 `unavailable`、照常出图；不认识的参数键 400；坏图、太大、权限。
- **结果**（11ee1d5；约定用户 2026-11-23 确认）：`POST /api/imaging/process`（`server/internal/imaging/process.go`）：字段依次 `settings`（可选，≤ 4 KiB）、`ops`（≤ 16 KiB、最多 50 个）、`image`；200 `multipart/mixed`（带 `Content-Length`）：JSON `{edit_ops, results, output}` + 图（Content-Type 同 `output.mime`）。"按操作列表从原图生成"在 `imaging/imageops/process.go`（`NewJob`/`Need`/`Run`：Prelim → Generate，Prepare 里 `Compose(manual=true)`，和客户端批量同一条路）；server 只管 HTTP、权限、上限、准入、临时文件、写响应。
  - 和约定不同或补的：`results` 的 `value` 总有（没有是 null，同客户端 OpsPreview）；不认识的参数键在 `details.unknown`（嵌套写路径，如 `crop.r`）；**新错误码 503 `model_unavailable`**（`settings` 里本来就有文字增强、修图模型用不了时，读完文件头就报，不带 Retry-After）；处理最多 3 分钟（`Options.ProcessTimeout`），超时 503 `busy`；模型用不了时：ops 里的文字增强记 `unavailable`、不写进参数、照常出图，印章增强 `unavailable`（M19-3），摆正、纠斜、去黑边退回规则法。
  - 依赖：server 的 x/image 升到 v0.45.0（同客户端；v0.45 改了无损 WebP 的解码）；x/sys 没升（v0.48 要 Go 1.26，server 在 linux、darwin 上不编进 x/sys）。
  - **独立审查后修的**（审查员实测）：①原图 DPI 没上限，按毫米换算的半径跟着涨（几 KB 的 PNG 写 1016 万 dpi 开锐化，峰值 1.76 GB 还在涨，推到最大约 20 GB 进程挂掉；去噪点 60 秒做不完）→ 算法用的 DPI 封顶 4800（`imageedit.MaxAlgorithmDPI`，写进结果的 DPI 照抄原图）；②估算没覆盖跟边长、章框数、块数成正比的缓冲（极端长宽比、密集小点，实际是估算的 2～5 倍）→ 锐化按段的实际行数分配、估算加锐化和弯曲矫正的缓冲（只加超出 16 MB 余量的部分，正常页不变），章框改成按框的上下边分段（不再每行一个切片），去噪点加两个上限（临时块号超过像素数 1/32 整页不去，检查量超过像素数 64 倍停下，都记日志）；③写响应没有写超时（客户端连上不读就一直占着名额）→ 每 256 KB 续 60 秒写截止时间。另：`Shrink` 按 `cap`、`Job.Need()` 总是当初占预算的数。
  - 测试：API 测试 `TestImagingProcess*`（对照、原样再处理、`nothing`、`unavailable`、错误码、权限、离谱 DPI、800 万×3 带网格 413、200 万行 20 个章框、慢读断开名额还回来），imaging、server 的单元测试；README 的 API 测试数 104。
- **验证**（总控复跑）：imaging（带模型）、client、server 的 gofmt、vet（含 windows、linux）、单元测试过；`-run 'Imaging'` 带模型 10 过、不带模型 8 过 2 跳过；上传相关 `-run 'Folder|Upload|TestPermsFiles|Image|Rescan'` 过；M19-1 的逐字节对照有模型、没模型各 5519 条，审查前、审查修改后都和主线**全部一样**。子任务 29080 实测：盖章页 1.05 秒；同时 8 张 A4 收 4 张（1536 MB 预算）、另外 4 张立刻 503；峰值 RSS 约 1.49 GB。审查员的随机输入 6000 轮 0 panic、再生成全一致。
- **遗留 / 后面要知道的**：处理接口里找印章在整张解码之后，排版面模型的锁时占着整份预约（检测接口是先缩再排）；时限管不到合成里的检测器、生成和编码（没有 ctx）；整张图收完才查准入；"逐字节一样"的 API 测试是在测试里重写同一流程对照，对规则本身不独立（客户端一侧靠 M19-1 的对照程序）；默认预算同时约 4 张 A4 彩色，要多调 `IMAGING_MEMORY_MB`；客户端用同一份估算：极宽极高的图开弯曲矫正、锐化可能 too_large（800 万×3 带网格），宽 6000 以上开锐化估算略多；去噪点碰到块数上限的极端页可能预览里去了、保存时没去（正常页不会）；书脊阴影的缓冲没单独进估算（最多约 2 字节/像素，没测出超）。
#### [x] M19-6 client + web：印章增强、文字增强改用服务端的章框（设计 5.6）
- 先定约定（`client/BRIDGE.md`：服务端能力怎么给界面、置灰的原因），再分头做 client、web。
- 壳实现 `SealDetector`（带会话调检测接口、按原图缓存）；本地图片、没登录、服务端不支持时印章增强置灰；批量里某页测失败只记 `unavailable`；以前存的印章增强照旧按颜色重放。
- 验收清单 IMG-37、IMG-38 改；对比页给用户看（要真实的盖章页、红头文件）。可以和 M19-5 同时做。
- **结果**（54d63a5）：约定先写进 `client/BRIDGE.md`：新能力 `imageops3`、新命令 `imageops_seals`（`{available, reason}`，壳现问服务端的能力查询；界面在打开编辑器、进 /image 时调）。不能找印章的原因：没配服务器、没登录、服务器太旧（404）、服务器上用不了（带服务端的原因）、连不上；`imageops_models` 只管本机模型。
  - client：新包 `internal/sealdetect`（实现 `imageedit.SealDetector`：预览缩小图编成 JPEG 质量 90，带会话调检测接口，一次最多 30 秒；每次调用取当前的服务器和会话；能力查询确定的回答记 5 分钟，登录、退出、换服务器时作废，服务端说不能或旧服务端时不传图）；`editenv.NewEnvWithSeals`（`NewEnv` 不变）；`detectcache` 按"来源 + 转角"缓存章框（版面模型要正的图，换方向重找，每张原图最多 4 次），只记测成了的，本机图片不问检测器；批量的 `BatchPage` 加 `unavailable: {type, reason}[]`，测不了的页照常 done / skipped。
  - web：印章增强在灰度 / 黑白图、本机图片、`imageops_seals` 没回答或说不能时置灰写原因，气泡"只加深印章"；编辑器里没找到章提示"这一页没找到章"、不记行（/image 里和别的自动按钮一样记一行、标出来）；批量结果写"印章增强没做 n 页"。文字增强照常。
  - 截图脚本的合成彩色页换了章（圈、五角星、一圈字，版面模型认得，约 0.93），另加红头；以后 `seed:files` 生成的彩色页和以前不一样（已有数据不变）。README：截图脚本要 server 带版面模型。验收清单 IMG-37、IMG-38 改了。
- **验证**（总控复跑）：client gofmt、vet（含 windows）、`go test ./...` 过；web `npm run build` 过（web 没有 lint、单元测试脚本）；M19-1 的逐字节对照有模型、没模型各 5519 条全部一样（不装检测器时客户端结果不变）。子任务跑了 `make build`、截图 m12-image-edit 18/18、m12-image-batch 9/9（server 29081 带模型），加了按框、没找到章、置灰、本机图片、批量 unavailable 的截图（置灰、批量 unavailable 两张是在页面里模拟的，壳这边有 Go 测试）。合成样本的对比页（不进仓库）：G01 上印章增强 M18 把红头改了约 2.2 万个像素，M19-6 红头不变、框里和 M18 逐像素一样。
- **真实样本核对**（M19-6b，661d291；用户 2026-11-23 给了 6 张真实扫描件：成绩单，落款压着红色圆章、章压字，有证件照、蓝色签字，没有红头；本机原地读，对比页在 scratchpad，不进仓库）：6 个章都找到（0.68～0.87），不是章的候选最高 0.12（章的一部分）、照片 0.06，**门槛 0.3 不改**。模型的框把章外圈上下的弧切掉十几到二十几个像素（印章增强加深不到、文字增强会把它当普通的字加深）→ `imaging/layout` 的检测器返回的框**每边放宽 8%**（`SealMargin`；6%～8% 时章都包进来，再大只多进来黑字的彩色毛边）。按颜色的印章增强每页在章以外还改了 6～9 万个像素（签字、黑字的彩色毛边），按章框框外 0～31 个。web 发版（0.1.0）、`client/bin/Doclite` 重编、打包的客户端 `--smoke` 31/31（29080 带模型）。
- **还没验证的**：真实的淡章、小章、蓝章、红头文件、红笔批注（用户以后有样本再比）。
- **遗留 / 后面要知道的**：版面模型的框贴着章的外沿，框外一圈（G01 上约 120 个像素）M18 会加深、现在不加深，要不要外扩看真实样本；文字增强在一页上第一次预览多一次服务端往返（0.6～2 秒，之后在缓存里）；预览时测不了、保存时测得到（只开文字增强）的话，存下的结果比预览多加深框外的红字（少见）。
#### M19-7 server + web：文字识别入库、全文检索、双层 PDF（方案见设计第 6 节，2026-11-24）
- **暂缓**【用户 2026-11-24：先不着急】：方案留着，用户说开始再做 7a ∥ 7b。
- **方案的依据**：两份调研（模型实测：用户的 7 张真实盖章页加合成页，M3 Pro；服务端接入：临时库里实测检索、双层 PDF 在 poppler 和 macOS 预览里实测），代码和数据在会话临时目录，没进仓库。
- **用户 2026-11-24 定的**：服务端都放在一个 server 进程里，识别是其中一种后台任务（同日先同意过另起 `ocr-worker`，随后改定），硬性规则 13 照设计 6.3 改写、16 不改；预留的 `ocr_results` 删掉重建（列见设计 6.5），文字和框放数据库；
  要做"包含内容的文件搜索"，入库就识别当前版本（按推荐）；两个字的词先在文件夹范围里逐页扫，`pg_bigm` 放到 M8 做交付镜像时装。
- 模型：PP-OCRv6 medium 检测（长边限 2048）+ medium 识别 + 去章；真实件准确率 99.29%，4 核约 8 秒一页（1 万页约 22 小时）；嫌慢换 small 识别（只换文件，约 3 秒一页）。
- **2026-12-10 用户改定**：只为双层 PDF 识别（导出时才认），不做全文检索。7a 并入 M27-1，7b、7d 改成 M27-2、M27-3，7c 不做。
#### [ ] M19-7a imaging：识别管线 `imaging/ocr`（设计 6.1、6.2）
- 检测、识别、CTC 解码、字的位置、竖排、方向兜底、去章；坐标换回存着的图（按 EXIF 转正的全尺寸）；模型放 `server/models/`（README：来源、revision、SHA-256）。
- 验收：合成页按真值、用户的真实件按调研时的真值（只在原处读）比准确率，量耗时、峰值内存。
#### [ ] M19-7b server：识别任务和入库（设计 6.3～6.5、6.8）
- 迁移：重建 `ocr_results`、`background_jobs` 加按类型领取的索引；server 进程里另建只跑 `ocr` 的执行器（自己的并发数）；新版本入库时排队；事件 `ocr.changed`；
  能力查询加 `ocr`；`GET files/{fid}/ocr`、重试、统计接口；改硬性规则 13（CLAUDE.md、requirements），requirements 5.14 去掉"单独的任务进程"。可以和 7a 同时做（先用假的识别器）。
#### [ ] M19-7c server + web：全文检索（设计 6.6、6.8）
- `GET folders/{id}/text-search`、locale 自检；/files 搜索框加"文件名 / 文字"切换、结果、查看文字、高亮。
#### [ ] M19-7d server + web：双层 PDF（设计 6.7）
- bundle 写文字层（GlyphLessFont、分段的 ToUnicode）、预检里列没识别完的页、`清单.csv` 加"文字层"列；web 打开"双层 PDF"。可以和 7c 同时做。
### [x] M20 处理流程（2026-12-08 做完；用户 2026-12-08 定；需求 5.14"处理流程"；Mockup `doclite-project/doclite-image-flows.html` v2）
- 2026-11-24 暂缓；2026-12-08 用户要"管理员自定义组合类型的功能按钮，可以排顺序，以后建自动化任务指定用哪个流程"，看过第二版设计后定了 5 条（需求第 9 节）。
#### [x] M20-1a server：处理流程的表、接口、权限（2026-12-08，f294d0a）
- **结果**：迁移 0010（`image_flows`、预置"清理背景" id `019afc00-0000-7000-8000-000000000001`、菜单 `image.flows` sort 36 只给 admin）；模块 `internal/imageflow`。
  - 接口照需求 5.14；`show_button` 不给时 true；400 带 `details.field`（`flow_name`、`steps`、`expected_updated_at`）；PATCH 检查顺序 400 → 404 → 版本 409 → 重名 409，没有实际变化时 200、`updated_at` 不变、不审计；`updated_at` 每次改严格递增（微秒）。
  - 不能进流程的操作用 `imageops.Op.Manual()` 判断。名字只拦控制字符（`names` 的规则是给文件名的，不合适）。
  - steps 存进 jsonb 后键的顺序会变（读回来 `{"mode":"cut","type":"crop_auto"}`），界面比较时按内容比。
- **验证**：gofmt、vet、单元测试；API 测试 `ImageFlow|TestMigrations|TestPermsSystem|TestBuiltinRoleMenus|Role|TestPrivilegeEscalation|Audit` 过（总控复跑）。新测试 `TestPermsImageFlows`、`TestImageFlows`、`TestImageFlowSteps`。
- **给 M20-1b**：`/api/me/menus` 会带 `image.flows`（`route_path` null，导航只取有路由的，不多出导航项）；角色菜单树（`MenuTree.vue`）原来只给分组挂子项，要让"图像处理"下显示它；审计页如果有 target_type 的中文对照，加 `image_flow`。
- 迁移 0010：表 `image_flows`（字段、约束见需求 5.14；未删除的 `flow_name` 唯一用部分唯一索引）；写入预置的"清理背景"（`is_preset`，步骤 `[{orient},{deskew},{crop_auto,cut},{holes},{spine},{despeckle,medium},{whiten,medium}]`）；菜单 `image.flows`"管理处理流程"（`menu`、parent `image`、没有路由、排在 image 之后），给内置 admin。
- 新模块 `internal/imageflow`（handler、service、store）：四个接口（需求 5.14、第 8 节）；步骤用 `imaging/imageops.Parse` 校验，挡掉 crop、erase、photo_boxes、seal_boxes、带 `boxes` 的、deskew_by，1～20 步、同种只一步；存的是校验后的原样 JSON（不改写）；写 `audit_logs`。
- API 测试：正常流程、重名、预置不能删、改的版本冲突、不能进流程的操作、菜单权限表（admin 能管，manager 等只能读）。
#### [x] M20-1b web：流程按钮、存为流程、管理流程、改流程（2026-12-08，36abb3b；独立审查 11 条都改了）
- **结果**：`api/image-flows.ts`、`stores/image-flows.ts`（取不到时只有内置的清理背景）、`lib/imageflow.ts`（能存的操作、存的先后、说明）、`FlowSaveSheet`、`FlowManageSheet`、`FlowEditBanner`、`ui/switch`；`useOpsEditor.clean` 推广成 `applyFlow`，加改流程（`flowEdit`、`startFlowEdit`、`endFlowEdit`、`reorderRows`）；角色菜单树显示普通菜单下的子项（勾子项带上上级、取消上级带掉子项）；审计页 `image_flow` 带参数显示。
- **总控代定的**（需求没写的）：
  - 按钮一行两个，单数时最后一个占整行；只有预置一个时和原来的清理背景一样。气泡列出各步，参数不是默认的写在括号里。
  - 客户端做不了的步骤点流程时跳过，原因"这个版本的客户端做不了"；这样的流程不能"改"（提示升级）。
  - 存为流程：同种只一步，和引擎合成一致（档取大的，黑白、灰度取最后一行，亮度对比度逐行相加并截断）；左右转按净结果，净 180° 不存并说明。
  - 改流程：每一步都成一行（测不出的也是行、标出来，免得保存时悄悄丢步骤）；校正几步按住 ⋮⋮ 拖或 ↑↓ 键；颜色几步按引擎顺序显示；改流程时加的画框行照常显示、标"不存进流程"；名字在顶上那一条里改；取消、保存后回到进来之前这一页的操作和撤销；409 提示没保存、退出改流程、重新载入。改流程时"管理流程…""存为流程…"、流程按钮、历史版本不能点；换文件夹、离开 /image 问"放弃正在改的流程？"；画的框只属于原来那一页（换页时连进来前留着的行一起去掉）。弹窗开着时编辑器的快捷键不起作用。
  - 管理面板的开关一拨就存；删除用应用内的确认框。
  - 已经有的**框选**行不再算"同一种"：流程（包括清理背景）照样加整页的那一步（编辑器本来就允许整页和框选的同一种并存）。
- **验证**：`npm run build`；截图 `m12-image-batch` 13/13、`m12-image-edit` 21/21、`m0` 15/15（总控看过日志和截图）。`m23-edit-clean` 第一次整跑偶尔失败一次（合成页自动纠斜测成已经是正的，和这次无关，重跑过）。
- **遗留**：没有流程的排序字段，按钮的先后按服务器给的（预置在前、按建的先后），Mockup 里拖动排按钮没做；别人改了流程时界面不实时刷新，下次打开编辑器或进 /image 时重新取。
- 操作栏的清理背景换成按服务器的流程显示按钮（`GET image-flows`；404 等拿不到时只显示内置的清理背景）；`useOpsEditor.clean` 推广成按流程加几步，提示开头换成流程名。
- /image 有 `image.flows` 时："···"菜单（存为流程、管理流程）、存的面板、管理的面板、改流程（顶上一条、拖校正几步、页面保存不可用）。原地编辑器只显示按钮。
- 角色的菜单勾选树显示"图像处理"下的"管理处理流程"。
- 截图脚本：存、改（拖）、显示 / 不显示、删、没有权限的人看不到"···"、旧服务器只有清理背景。
#### [x] M20-2a server + imaging：文件夹自动处理（2026-12-08，0a9be4e；独立审查 9 条都改了）
- **结果**：`imaging/cover`（规则同客户端，客户端暂不换）；`imageops.Job` 能顺带出封面；`imaging.Service.Process` 加选项 `{Wait, Cover}`（后台任务等名额和内存，不算失败；处理接口照旧不等待、满了 503）。迁移 0011：`folder_image_flows`、`image_flow_runs`（复合外键到 folders(id, project_id)，库里的列是 `image_flow_id`、接口仍叫 `flow_id`；状态和结果、完成时间的 CHECK），`background_jobs` 加部分索引 `ix_background_jobs_active`。上传、重扫在同一个事务里记处理记录、建任务，提交后叫醒；任务 `image_flow`（优先级 −1，max_attempts 8）在 `internal/imageflow`（`auto.go`、`run.go`、`auto_store.go`、`folders.go`）。三个新接口照需求；`GET image-flows` 加 `folder_count`；删在用的流程 409 带 `details.folders`。硬性规则 11、13 已改（CLAUDE.md、需求第 2 节），需求 3.6 加了加锁顺序。
- **状态**：queued → done（存了版本）/ unchanged（一步没做成、参数没变）/ skipped（页删了、流程删了、版本变了、已通过或已驳回、存时版本冲突或 404）/ failed（解不了、太大、超过 32 KiB、重试用完）。存版本出错时：写库、S3 的错、409 `storage_changed`、≥ 500 和超时重试，404、409 `conflict` 跳过。结果按页现在所在的文件夹取每页最近的一条；流程的步骤用执行时的，名字在入库时抄下；封面出问题只记警告、存成没有封面的版本；已封存的文件夹也能设。
- **验证**：imaging、server 的 gofmt、vet、单元测试；API 测试 `ImageFlow`（Auto、Folders、Failed、Busy、Perms 等）、`Folder|Upload|TestPermsFiles|Review|Rescan|Image|TestMigrations|TestUploadCheckMatchesExport`、`Export|StorageMigrate` 过（总控复跑 ImageFlow、Migrations、Upload）。
- **遗留**：等名额的任务占着执行槽（`JOB_CONCURRENCY`），一大批自动处理时导出要排在后面；存时刚好被人修了就跳过、不按新版本重做；客户端还用自己的封面代码。
- imaging：新包生成封面（照客户端 `client/internal/upload/cover.go` 的规则，不依赖客户端代码）；处理的 Job 能顺带出封面。
- 迁移 0011：`folder_image_flows`、`image_flow_runs`（状态 queued / done / unchanged / skipped / failed，没做的步骤 jsonb，触发的版本、生成的版本、原因、时间）；`background_jobs` 不改表。
- 上传、重扫入库时记处理记录、建任务（同一个事务），提交后叫醒执行器；后台任务 `image_flow`（跳过的规则、取原图、Process、busy 重试、封面、`review.Service.Edit`、记结果、发 `files.changed`）。
- 接口：三个新的（需求 5.14）；`GET image-flows` 加 `folder_count`；删在用的流程 409 带 `details.folders`。
- 改硬性规则 11、13（CLAUDE.md、requirements 第 2 节）。
- API 测试：设置（自己的、跟上级、不自动处理、权限）、上传后自动出新版本（edit_ops 带 steps 和 image_flow、日志）、没做的步骤记下、跳过（已审、中间修过、流程删了）、不用处理、重扫、删在用的流程。合成页要让自动纠斜、去黑边测得出东西（找现有的测试样本）。
#### [x] M20-2c server：只记要人看的没做的步骤、结果加 current（2026-12-08，73edc71、afa8e8d）
- M20-2b 截图时发现几乎每页都算"有没做的步骤"（已经是正的、没找到书脊阴影也记了）。总控定：`missing` 只记自动摆正、自动纠斜测不出（`nothing` 没有值）和模型用不了（`unavailable`）；这一页本来就没有、已经是正的不算。结果接口每项加 `current`（这条记录说的还是现在的版本），之后有人修过、恢复过、重扫过的页不再标点。
#### [x] M20-2b web：文件夹右键自动处理、结果、缩略图上的点（2026-12-08，f2964bf；独立审查 8 条都改了）
- **结果**：`views/image/useFolderFlows.ts`（设置、沿树往上找生效的流程、当前文件夹的结果）；/image 树的右键菜单"自动处理 ▸"（Shift+F10、菜单键也能开；没有 `image.flows` 或旧服务器时没有右键菜单），自己设的"自动"、跟上级的淡一些；左下角和"最近一次批量"上下叠放；缩略图右上角的橙点（`current` 而且有没做的步骤或失败；跳过的只算进统计），"有没做的步骤"点了跳到第一张；`lib/files.ts` 的 `snapshotLabel` 统一各处版本的说法（"恢复为 vN"、"自动处理（流程名）"）；审计页"改自动处理"（跟上级 → 清理背景）；管理面板"n 个文件夹在用"，删在用的流程列出文件夹、只有"好的"。
- **总控代定的**：当前页出了更新的版本时，编辑器没有操作、不在看历史版本就重新读；有操作或能重做时只提示一句"这一页出了新版本 vN……保存时按 vN 做"。
- **验证**：`npm run build`；截图 `m20-image-auto` 5/5（新）、`m12-image-batch` 13/13、`m12-image-edit` 21/21、`m22-compare` 7/7（总控看过截图）。
- **遗留**：Windows WebView2 上 Shift+F10、菜单键开右键菜单要手工试一次；合成页上自动摆正有时测不出（没有把握），这样的页会标点；壳的历史数据没有 edit_ops，对比面板的步骤列表里不显示流程名（版本下拉里有）。
- /image 文件夹树：右键菜单"自动处理"（有 `image.flows` 时），"自动"标记；左下角的结果；缩略图上的点和气泡；日志"自动处理（流程名）"；管理流程面板写在用的文件夹数、删在用的流程时说明。
- 截图脚本：设自动处理 → 上传几页 → 等后台处理完 → 看新版本、结果、点；跟上级；不自动处理；没有权限的人没有右键菜单项。

## M21 修图效果改进（用户 2026-11-24：先把基本的图像处理搞好，目标是效果更好）

> 起因：自动类的参数（M12–M14、M18）几乎都在合成样本上调的，每步都记着"拿到真实扫描件后要重调"；真实件只核对过印章（M19-6 的 6 张成绩单）。
> 基本不加新功能，不加新的第三方模型（去阴影这类会重画像素，原貌难保证，也不是 PaddleOCR 官方的）；可以用服务端已有的版面模型（照片、正文段落、表格框，找章时一起出来）。
> **做法**：每一步先在用户的真实扫描件上做本地对比页（修前、修后并排；自动的逐页记测对、测错、测不出；只在本机，不进仓库、不外传），**比原来好才换**，
> 原则照旧"宁可测不出、不能测错"。算法改了就换修图引擎的版本（`doclite-client/3`），已经存下的版本不变、再修时按新算法算；客户端、服务端用同一份 imaging，处理接口跟着变。
> 先后：M21-1 → M21-2 → M21-3 → M21-4 → M21-5，每步结果给用户看过再接。

### [x] M21-1 样本和对比页（2026-11-24，没改仓库）
- **样本**（用户的真实扫描件，本机原地读，含个人信息，不进仓库）：一卷档案的 205 张，300 dpi 彩色 JPEG：一本 1997 年的工程报告（147 页，复印件的灰调，文字、表格、图表、地图、横版表格、折页图纸，末尾几页公文带手写批注、复印成灰的章和红头，装订边普遍发暗）；A3 横版图纸 24 页（发黄、折痕、中间折缝的阴影，一页整页照片、一页航拍图、一页 23006×3564 的超长折页）；成绩单 18 页（证件照、红色圆章、蓝色签字）、名单 1 页、小册子平扫 12 页（边上细黑条、书口暗边）；3 张约 14600×10300 的蓝图。
- **缺的类**：倒置或横放（可以在内存里转来测）、装订孔、弯曲的书页、竖排、红头（只有一页复印成灰的）、红笔批注、蓝章、15 mm 以下的小章、淡章——要用户另给样本。
- **基线**（现在的算法，走客户端编辑器同一条路，印章用本地版面模型模拟服务端；总控看过汇总图核对）：

  | 项 | 结果 |
  |---|---|
  | 自动摆正 | 202 页都没动，都对（模型把握 < 0.8 的 21 页里 12 页模型方向是错的，被门槛挡住）；大图 981 被模型以 0.82 转成 270°（错） |
  | 自动纠斜 | 测出 49 页；错 3 页，都是非文字页（整页照片转了 −15°、折页图纸 6.3°、图纸 4°），都是投影法测的、文字检测说接近 0° 但"没把握"盖不过 |
  | 去黑边 | 14 页有黑边只做对 3 页：1～3% 宽的细黑条、装订边黑条基本测不出；没切到字 |
  | 去装订孔 | 都没找到（样本里没有孔，召回没法评） |
  | 展平书页 | 测出 12 页**全错**（都是平扫的页），改动主要在页边，2 页明显变形 |
  | 去书脊阴影 | 找到 22 页：对 17、错 3（上下页边的阴影当书脊；把黑边提亮成灰白花条）；漏只在半段的折缝阴影、几页明显的装订边阴影；找不到时也返回 ok（按钮记一行、图不变） |
  | 去噪（中） | 没看到去掉笔画、标点；约 1 mm 的霉斑、满纸的麻点去不干净 |
  | 去底色（中） | 文字页都变白；**照片被拉白**（整页照片纸色估成 77、全图拉灰白；证件照脸发白）；最深的折缝白不掉、成花斑；注意版面模型把图纸也标成 image，照片保护要先分开照片和图纸 |
  | 黑白（自动） | 文字、表格、发黄页好；照片、证件照、地图底纹变大黑块；折缝阴影成黑三角 |
  | 印章增强 | 9 个红章都找对、加深；复印成灰的章找得到，但增强对灰章不起作用（只认颜色，应该的） |
  | 文字增强 | 浅字、手写加深明显；阴影里的字行整框压暗，出深色方块 |

- **大图**：3 张蓝图客户端打不开（预览要约 1755 MB，超过 1.5 GB 预算）；超长折页能预览、保存要约 1691 MB 会失败。不在 M21 范围，另记。
- 对比页、汇总图、数据、工具在会话临时目录 `scratchpad/m21/`（不进仓库），是后面各步的基线。
- **按结果改了后面的分步**：记成数值的检测（纠斜、去黑边、展平）放 M21-2，不换引擎版本；生成时才算的（去底色、黑白、书脊阴影、文字增强）放 M21-3、M21-4，一起换成 `doclite-client/3`。
### [x] M21-2 自动检测：纠斜、展平书页、去黑边（检测结果记成数值，同样的参数生成结果不变，不换引擎版本；2026-11-24，31e6247）
- **结果**（202 页和基线逐页比）：纠斜变 3 页、都变好（图纸、照片页不再转）；展平变 12 页、都变好（平扫页不再误测）；去黑边变 25 页、24 页变好（标了黑边的 14 页都裁对，另有 11 张成绩单左边约 2 mm 的细黑条裁掉），1 页只差 1 像素；没有变差的，没有切到文字行。
- **做法**：纠斜——没把握的文字行（≥ 3 行）和投影法差 2° 以上、投影法峰顶在 ±15° 边上，算测不出；展平——有字范围外的网格拉平、不外推，弯曲至少 0.25 个字高，缩小图上字高不到 8 像素测不出；去黑边——黑条和图边隔着一圈白框（最宽长边 2.5%）也找，隔着白框的要真的黑（灰条、书口不裁），孤立噪点、白框里的东西不算字，框边切过压在黑条上的页码时那条边不裁。
- **验证**：逐字节对照（5519 条）只有 0068.jpg 的去黑边、scan-book.jpg 的展平网格和由它们决定的记录不同；同参数在新旧引擎上生成哈希一样；合成弯页 60 种里测出的从 57 降到 43（少掉的都不到 0.25 个字高），测出的矫正效果不变。
- **遗留**：复印件底边灰条上印着档案页码、书口灰条，现在不裁（要裁得换做法，比如裁到页码下面）；3 像素宽的细线测不出；0.25 个字高以下的轻微弯曲不矫正（等真实弯书页样本，M21-5）；歪超过 14.75° 的页测不出。
- 纠斜：非文字页（照片、地图、图纸）上投影法会大角度转错 → 文字检测有结果、和投影法差几度以上时不动；投影法顶到 ±15° 当测不出；文字页、表格页、成绩单（基线 39 页对）不能退步。
- 展平书页：平的页 12 页全误测 → 网格只在有文字行的范围里算、页边不外推，要求弯曲的证据更强；合成书页样本（`scan-book.jpg` 等）照样测得出。
- 去黑边：1～3% 宽的细黑条、装订边黑条测得出，仍不切进文字行。
- 摆正、去装订孔先不动（摆正只有大图一个错；没有带孔样本）。
- 验收：基线的 205 页重跑，对比页给用户看；仓库样本、单元测试不退步；逐字节对照只允许这三项检测值变了的记录不同。
### [x] M21-3 去底色、书脊阴影、文字增强：照片保护和阴影（生成时才算，换引擎版本 `doclite-client/3`）
- **照片区域不拉白**：版面模型的照片框（要先分开照片和图纸、地图：图纸的黄纸照样要白），做法同章框（服务端检测接口给框、记进参数，没有框时照旧）。要改参数约定、检测接口加一项，动手前把约定给用户看。
- 书脊阴影：不提亮黑边、不把上下页边当书脊；只在半段的折缝阴影也找得到；找不到时返回"没找到"（不记行）。最深的折缝白不掉成花斑的处理。
- 文字增强：阴影里的字行不整框压暗。
- 去噪：约 1 mm 的霉斑、满纸的麻点（比过才接，不碰笔画、标点）。
- **[x] M21-3a 书脊阴影、文字增强、去噪**（2026-11-24，bc8f784；引擎换成 `doclite-client/3`，不改接口）：
  - 书脊阴影：贴边的只找沿长边的（上下页边不当书脊）；黑边门槛 35% → 50%（不提亮黑边）；整条找不到时试只在一头连着的几段（半段的折缝）；提亮按 1.5 mm 格子、彩色三个通道各自算、颗粒不跟着放大。202 页：找到 25 → 57 页，变了的 59 页变好 53、差不多 6、变差 0；M21-1 判错的 3 页都改对，漏的 6 页找到 5 页。开书脊阴影再开背景白化时最深的折缝不再成花斑。
  - 文字增强：文字行里另按 1 mm 格子算局部纸面，阴影里不整框压暗（0002/0153 折缝里、0001/0124 的深色方块没了），阴影外和原来一样。
  - 去噪：彩色图先去孤立的黄褐色斑（中档最大 1.5 mm），90 页约 1600 处，没碰字、标点、线、章；满纸的麻点和图上的网纹分不开，不去。
  - 验证：逐字节对照只有 spine、despeckle、文字增强和带文字增强的组合的记录不同（有模型 216 条、没模型 12 条）；各种尺寸、通道的极端图不出错；仓库样本、合成样本是预期的变化。
  - 遗留：只开背景白化不开书脊阴影时最深的折缝仍成花斑（照片保护一起改 whiten 时再看）；预览和保存各自找书脊阴影，挨着门槛的页结果不一致（17 → 25 页，找到的页 25 → 57），根治要把检测结果记进参数（改接口）；照片上开文字增强会出斑块、深边（照片本不该开）；沿短边装订的阴影不找；0001/0007 隔着一段白的折痕没找到。
- **[x] M21-3b 照片保护、书脊阴影"没找到"**（用户 2026-11-24 确认约定；6d2e88c、1377e20、e9ad1e4）：
  - 参数加 `photos`（照片框，坐标、换算同 `seals`，最多 4 个：edit_ops 4 KiB 上限），客户端能力 `imageops4`；服务端检测接口 `what=photos`、能力查询 `detectors` 加 photos，和印章一起问时版面模型只跑一次；处理接口用自己的检测器。
  - 合成：记下了背景白化、参数里没有 photos、原图不是 1 位黑白时找一次照片（只在服务端列着 photos 且能用时才问；测不了白化照做、不写 photos、不报错，30 秒内不再问）。白化时框里按框外四周的纸色归一，接近纸白的照常白化、中间调和暗部不动；去噪点不改框里。没有 photos 时结果和以前逐字节一样。
  - 照片分类（`imaging/layout/photoclass.go`）：版面模型的 image 框按像素（连续调、实的格子、线的比例……）挑出照片，再用文字检测数框里的文字行（≥ 5 行的是地图、图纸）。真实件 104 个候选：19 张照片全对，非照片一个没认错（复印成灰的地图 0001/0004 按文字行排除）。
  - 202 页从头到尾：找到照片的就是那 19 页；照片里和原图平均差 0.2～1.6 级（原来 6.6～104 级，整页效果图原来被拉成灰白），框边没有接缝，框外的纸照样白。
  - 书脊阴影找不到时结果 `nothing`、不写进参数；编辑器提示"这一页没找到书脊阴影"、不记行，/image 记一行并标上。
  - 独立审查 7 条全修：批量 BatchOps 走缓存、测不了的短时记下、中性命名（`sealdetect` → `layoutdetect`、`LayoutDetector`、`FindResult`）、照片框重叠合并、处理接口等版面模型时只占缩小图的预约（`Job.PreDetect`、`Lease.Grow`）、文档。
  - **发版时**：带 photos 的版本要 imageops4 起的客户端，`MIN_CLIENT_VERSION` 提到带 imageops4 的版本（M19-3 的 seals 同理）。
  - 遗留：一页超过 4 张照片时只保护分数最高的 4 张；白底证件照（底色比纸暗不到约 8%）、四周没有纸的照片、粗网点照片认不出；服务端没装修图模型时地图类仍可能被当成照片；照片测不了的原因只写日志。
### [x] M21-4 黑白：局部自适应阈值、照片区域（用户 2026-11-24 看过对比页同意；d15551e、c10bbcf）
- 整页一个阈值时一边暗的页一半发黑、浅灰细笔画断、折缝阴影成黑三角 → 加局部自适应阈值（Sauvola 一类），和现在的比；照片区域单独处理（用 M21-3 的照片框）。界面要不要多一个选项、还是自动选，比过后问用户。
- **用户定的**：界面不变，"自动"换成新做法，"手动"照旧整页一个阈值（新做法不合适时退回去）；照片框里用点，自动、手动都是。引擎仍是 `doclite-client/3`（M21-3、M21-4 一起发）。
- **做法**（`imaging/imageedit/binarize.go`）：按纸色归一（和去底色同一个估法）→ 2 mm 半径窗口的 Sauvola（k = 0.2，整数比较、整数平方根），不超过归一后的整页阈值；孤立的单个黑像素不要（3×3 平均的条件，不加粗、不断细笔画）；窗口平均 < 110 的成片深色整片黑（图表柱子、黑边不掏空）。照片框里 Floyd–Steinberg 蛇形误差扩散，归一后 ≥ 236 当白，框大于约 150 cm² 时点是 1/150 英寸见方（300 dpi 是 2×2）。开了黑白也找照片（和背景白化一样）。1 位黑白的原图仍整页一个阈值、不加点。返回的阈值是整页的等价值（切到手动时的起点）。
- **比过的**（202 页真实件，实验记在会话临时目录 `scratchpad/m21-4/`）：纯 Sauvola（黑边旁、白边旁出黑带）、归一 + 整页阈值（地图仍斑驳）、加暗部保底（黑边成花斑）、滞后连接（灰底满是噪点）、先 3×3 平滑再比（灰字细笔画断、清楚的字变粗）、4/6 mm 窗口（阴影边上出黑点）、成团网点（证件照太粗）；最后的做法每项都不比现在差。
- **结果**：8 mm 见方六成以上发黑的"大块黑"31 页 → 7 页（剩下的是扫描黑边、书口黑条、图表深色柱子，都是真的黑）；照片框外新做法多出的黑每页不到 0.3%，字的粗细和现在差不多，透印照样不出；去底色 + 黑白一起开也是同样或更好。文件合计 12.3 → 13.5 MB（整页照片那页 64 KB → 1.8 MB，原 JPEG 1.9 MB）；全尺寸每页中位 158 → 181 ms。正式版和实验在照片框外逐像素相同。
- **验证**：逐字节对照（5519 条）只有自动黑白和含自动黑白的组合（各 57 条）变了，1 位黑白原图、手动阈值不变；独立审查无算法错误，补了极宽很矮、极高很窄的图逐行取纸色的缓冲的内存估算（去噪点、背景白化等原来也少算）。
- **遗留**：纸面颗粒很重的灰色复印图纸（0002/0159）满纸麻点（现在是整片黑），去噪点也去不掉这么密的；没认成照片的照片（白底证件照等）出来像线描；照片的点 1:1 看得出颗粒；600 dpi 原图上 2×2 像素的小点预览里看不到、保存的有。
### [ ] M21-5 等样本的项
- 用户另给样本后再做：去装订孔、弯曲书页的展平、竖排的摆正和纠斜、红头和红笔字（印章增强、文字增强不误伤）、蓝章、淡章、小章。
- 2026-11-25 用户给的 `example` 文件夹就是原来的"新建文件夹 (5)"改了名（31 页同名同尺寸，0043.jpg.zip 里是同一张 0043），没有新的类；用户说目前有的例子都在这里。上面这些仍等样本。
- **[x] M21-5a 自动摆正：转过的页（不用新样本，在内存里转；afc84ba）**：M21-1 时 202 页都是正的，自动摆正没在真实件上测过放倒、放反的页。205 页各按 0°、90°、180°、270° 转（820 次）：只看一个方向时模型有把握 0.85、0.82 的错（一张横版表格倒着时、一张蓝图正着时）。改成四个方向一起看（方向模型对同一块输入按四个方向各跑一次，答案换回原图的方向，同一个答案的概率和 / 4 当把握），门槛 0.8 → 0.7：转对 717 → 735 次，转错 2 → 0 次，其余测不出（多是 A3 图纸、空白页、表格）；错的最高 0.63（蓝图），对的除了几张图纸都 ≥ 0.74。合成的竖排页 4 次里 3 次测对、1 次测不出（没有真实竖排样本）。规则法没改（从没转错，一半测不出）。模型每页约 8 → 31 ms。逐字节对照只有合成的 png-1bit（黑条代替字的页）从测对变成测不出。
  - 遗留：A3 图纸约一半测不出（模型只看中间 224×224 一块）；竖排没有真实样本。
### [x] M21-6 大图：打不开、存不了（用户 2026-11-25 定：客户端的内存预算按电脑的内存定）
- **原因**：不是图真的用不了那么多内存，是估算太保守、被 1.5 GiB 的预算挡住。3 张大蓝图（14626×10296，1.5 亿像素）预览估 1755 MB、实测堆峰值 646 MB；保存估 2888 MB、实测 1077 MB（堆向系统要的最多 1659 MB）。长折页 0002/0159（23006×3564）保存估 1579 MB、实测 586 MB。估多的两处：这几张 JPEG 的颜色是 4:2:0 存的，估算按每像素 3 字节算；保存彩色 JPEG 时先整张复制成 RGBA（每像素 4 字节）再编码。
- **改了**（生成的图、封面逐字节不变，不换引擎版本）：
  - 解码的估算按 SOF 里的色度抽样算（imagehdr 的 `Coding.Subsample`）：4:2:0 是每像素 1.5 字节；渐进式的系数同样按抽样后的样本数；宽高按整的 MCU 补齐（按 32）。Go 的解码器当成 RGB 的 JPEG 另加转出来的 RGBA 4 字节（原来少算）：照它的规则（最后一个 APP0 是不是 JFIF、最后一个 Adobe 段的颜色变换），读到第一个 SOS，读不全的按是。基线的 CMYK JPEG 按每像素 8 字节（原来按 3，实际约 8）。
  - 保存彩色 JPEG 不再复制 RGBA：就地把每行改成一行 Y、一行 Cb、一行 Cr（`*image.YCbCr` 4:4:4，三个平面共用像素，行距 3W），走 Go 编码器的快速路径，换算公式、4:2:0 抽样和原来一样，所以字节一样。封面拿到的是不复制的 `imgdecode.RGB`（`RowReader` 有快速路径），封面字节一样。估算里彩色 JPEG 去掉 RGBA 的那份（PNG 彩色仍要）。
  - 客户端的内存预算（封面、切块、修图共用）= 这台电脑内存的四分之一，至少 1.5 GiB（`editenv.MemoryLimit()`；macOS 读 hw.memsize，Windows 用 GlobalMemoryStatusEx，读不出来 1.5 GiB）。16 GB 的电脑 4 GiB，8 GB 的 2 GiB。服务端的 `IMAGING_MEMORY_MB` 不变（估算变准了，同样的预算能收更大的图）。
- **结果**（新估算 / 实测堆峰值 / 堆向系统要的）：大蓝图预览 1325 / 646 / 651 MB（1.5 GiB 也能打开）；切块约 1524 MB（1.5 GiB 刚好够）；保存 1739 / 646 / 651 MB，纠斜 1739 / 861 / 1083 MB、背景白化 1739 / 876 / 1083 MB（原来 1659 MB），2 GiB 以上的预算能修。长折页保存 954 / 352 / 359 MB，纠斜 954 / 469 / 595 MB（原来 911 MB），1.5 GiB 能存。
- **验证**：逐字节对照（5519 条，有模型、没模型两遍）全部不变；新增的测试：彩色 JPEG 就地编和从 RGBA 编逐字节一样（各种宽高）、封面从 RGB 和 RGBA 生成一样、4:2:0、RGB、CMYK 的 JPEG 解码实际分配不超过估算、判断 RGB 的几种段的位置。独立审查：就地编在 1905 种宽高上逐字节一样、各种抽样因子的估算和实测一致；找出的 RGB 判断和 Go 不一致（SOF 之后的段、后面的 APP0 盖掉 JFIF）、没按 MCU 补齐、Linux 上测试读不出内存、原来就有的 CMYK 少算，都改了。
- **发版前核对**（2026-11-25，main 65e117c）：server 完整测试通过（API 测试 442 s）；web 重新发布（0.1.0）、`client/bin/Doclite` 重编，打包的客户端 `--smoke`（后台模式、PAGES + 主流程五步，admin）32/32；测试 server 起在 29080（临时库 `doclite_test_<16 位>`、带版面模型，用完删库、删 S3 前缀），经 devshell（客户端的修图桥和切块）处理真实扫描件（原地读、上传时用中性文件名）：两张大蓝图、长折页各自切块（2.7–2.9 s、1.9 s）、打开编辑器（1.5–2.1 s）、预览去底色、保存纠斜 + 去底色（3.8–4.9 s）都成功，新版本尺寸不变；6 页普通扫描件批量去底色、黑白（自动）各 3 页全部 done，黑白存成 1 位 TIFF、照片是点。整个过程 devshell 进程常驻内存峰值 1.59 GB。没验证：Windows 上读内存（要用户在 Windows 上试）。
- **遗留**：修图仍是整张放进内存算（分块处理要重写纠斜、去阴影等各步，图更大时再考虑）；8 GB 以下的电脑预算仍是 1.5–2 GiB，再大的图只能看不能修。第一个 SOS 之后的 APP0、Adobe 段（只有特意做的文件会放在那里）不看，这样的 RGB JPEG 封面的估算仍偏少（修图、切块有整张像素的那份兜着）。

## M22 处理记录和版本对比（用户 2026-11-28；需求 5.12"处理记录和版本对比""局部处理"；Mockup `doclite-project/doclite-version-compare.html` 第 2 版）

> 起因：用户要记录每次处理的区域、能高亮，加洋葱皮和左右对比不同版本（上一版 Tauri 做过，"期望可以做的更好"）。总控审查方案后提的五条用户都按建议定了（需求第 9 节 2026-11-28）。
> **要点**：位置不另存，从前后两版的 settings 比出来；`edit_ops.steps` 只记先后和结果；对齐按参数换算（不做图像配准），不是同一张原图的只能手动对齐；差异是两版对齐、都转成黑白后比；局部处理不换引擎版本。
> **先后**：M22-1 → M22-2 → M22-3 → M22-4。先做 M22-1，之后存的版本都有处理记录。
> **发版**：M22-1 的 server 要和客户端一起换（或先换），旧 server 的 4 KiB 会挡住变大的 edit_ops；M22-3 发版时提高 `MIN_CLIENT_VERSION`（到带 `imageops6` 的客户端），server 一起换。M21 还没发版（VERSION 0.3.0），什么时候发由用户定。

### [x] M22-1 server + imaging + client：处理记录、放宽参数上限（2026-11-29，cee5b5f）
- **结果**：
  - server：上传表单最前面的文本字段各自给上限（`file.TextField`，默认 4 KiB），修图的 `edit_ops` 32 KiB（`review.maxEditOpsBytes`），`file_name`、`expected_version_no`、`content_sha256` 照旧 4 KiB；处理接口的 `settings` 32 KiB。错误照旧 400 `invalid_input`（"字段 … 太长（上限 32 KiB）"）。
  - imaging：`imageops.Steps`（同一种合成一项，位置按第一次、结果按最后一次；批量里跳过的手动操作不记）、`imageedit.EditOpsSteps`（`steps` 写在 settings 后面，没有不写）。各项写满的 edit_ops 4095 字节，再带 50 项处理记录 6605 字节。
  - client：`imageops_save`（没有变化时返回的 edit_ops 也带）和按操作列表的批量存到原位置写 `steps`；存成新文件、写到本机、旧的 `imageedit_save`/`imageedit_batch_start` 不写。`client/BRIDGE.md` 加"处理记录"。
- **验证**：server gofmt、vet、单元测试，API 测试 edit、restore、imaging process、upload、rescan、export（32 KiB 以内收、超过 400；8 KiB 的 settings 照常处理；`file_name` 仍是 4 KiB）；imaging 三个平台 vet、全部测试，server Linux 编译；client 两个平台 vet、全部测试。测试 server（29080，临时库 `doclite_test_<16 位>`、自己的 S3 前缀，用完删库、删前缀）上跑 `IntegrationImageOps`：单页保存记 `[{"type":"despeckle","status":"applied"}]`，批量（没有 current）记 rotate、whiten，手画的擦除框不记；撤销批量照常（读 edit_ops 的代码不认 steps 也没事）。
- **独立审查**：没有错误；提了导出建任务、交付后变更取当前版本时把 `edit_ops` 整列读进内存（32 KiB 时最坏是原来的 8 倍），改成 `file.CurrentOf` 只取快照 id 和版本号。
- **发版**：server 要和客户端一起换（或先换）。
- **范围**：
  - server：修图请求的 `edit_ops` 字段上限 4 → 32 KiB（`internal/file/receive.go` 的文本字段改成按字段给上限，别的字段照旧 4 KiB）；处理接口的 `settings` 4 → 32 KiB（`internal/imaging/process.go`）。不改表、不加接口。改 `review/edit.go` 里写着 4 KiB 的注释。
  - imaging：从操作列表和每步结果算出 `steps`（同一种合成一步，位置按第一次、结果按最后一次；最多 50 项），`imageedit.EditOps` 带上它；单页保存、批量共用一份（`imageops`）。
  - client：`imageops_save`、批量保存到原位置写 `steps`；保存成新文件、下载到本机不写（新文件的 v1 是 original，没有 edit_ops）；旧界面的 `imageedit_save` 不写。`client/BRIDGE.md` 改 edit_ops 的说明（32 KiB、`steps`），去掉各处"4 KiB"的算账（`photos` 的上限 M22-3 再改）。
- **完成标志**：单元测试（steps 的合并、四种结果、撤销后不记；各项写满时 edit_ops 远小于 32 KiB）；API 测试 edit、imaging 两个模块（32 KiB 以内收、超过 400，`file_name` 等别的文本字段仍是 4 KiB）；client 测试；devshell 上单页保存一次、批量 3 页，`GET snapshots` 里有 `steps`；main 现在的客户端代码读带 `steps` 的版本照常（`imagebatch` 的测试）。
- **独立审查**一轮（server 的上限是信任边界）。
- **先读**：需求 5.6"请求"、5.12"版本怎么记""处理记录和版本对比"、5.14 处理接口；`client/BRIDGE.md`"图像处理的操作"（操作 Op、合成、预览结果）；`server/internal/file/receive.go`、`server/internal/imaging/process.go`、`imaging/imageedit/settings.go`（`EditOps`）、`imaging/imageops/`。

### [x] M22-2 client + web：对比、历史版本的记录和高亮、三处入口（2026-11-29；约定 3d3291c，M22-2a ffb47e6，M22-2b 0989f48，合起来后的修正 90a8535）
- **结果**：
  - M22-2a（client + imaging）：`imaging/imageedit/align.go`（每一版的几何、点的双向换算、展平按列反解、`Align` 给转角加平移）、`diff.go`（按像素比两版）；`imaging/imageops/history.go`（每版几步：记下的、补出的 `extra`、按参数推出的、restore 用被恢复那一版的）、`compare.go`（对齐、画到两边的位置、差异每处的 cause 和 `quiet`）；`client/internal/shell/versions.go`（三个命令、最近 16 对的缓存、和预览保存共用内存预算）、`internal/imagecache/tilelevel.go`（大图用切块的一层）；能力 `imageops5`。
  - M22-2b（web）：`VersionCompare.vue`（三处共用的对比：四种看法、选两版、处理记录栏、显示位置、差异的图例和上一处 / 下一处、不是同一张原图时手动对齐）、`MarksSvg.vue`、`lib/compare.ts`；`CompareViewer` 两个看图控件按换算联动（每侧照用 ImageViewer 的加载和状态，审核"看到的那一版"靠它）；编辑器历史版本的几步、指着亮出、点了放大、每版"对比"；审核台"修过"小条、C、在滑动 / 洋葱皮 / 差异里按通过先切回并排；看原图的对比换成新的。没有 `imageops5` 时三处照旧。新截图脚本 `m22-compare`（7 张）。
  - 合起来后的修正：差异另要求灰度真的变了 24 级以上、图边往里收 1.5 mm（原来真实件上裁掉黑边后书口的浅灰线、灰色复印件的颗粒、蓝图上稍微变浅的细线都报成差异）；放大到一步、一处时两个方向分开留边、不比"适合窗口"小。
- **验证**：imaging（三个平台 vet、全部测试）、client（两个平台 vet、全部测试）、server（vet、Linux 编译、单元测试）、web `npm run build` 都过。测试 server（29080，临时库、带版面模型，用完删库删前缀）+ vite + devshell：`m22-compare` 7/7，回归 `m2-viewer` 10/10、`m12-image-edit` 18/18、`m12-image-batch` 9/9、`m2-review` 16/16（`m2-review-not-assignee` 照 README 经 vite preview 单跑）。
- **真实扫描件**（原地读、上传用中性文件名，结果只在会话临时目录、已删）：

  | 页 | 修了什么 | 差异 | 耗时（第一次 / 再看） |
  |---|---|---|---|
  | 普通页 2481×3504 | 纠斜、去底色 | 0 处 | 0.37 / 0.17 秒 |
  | 普通页 3504×2481 | 去黑边、擦除一块 | 少了 2 处，都是"擦除" | 0.40 秒 |
  | 成绩单 2481×3504 | 去底色（大）、黑白 | 多了 1 处，"黑白" | 0.39 秒 |
  | 长折页 23006×3564 | 纠斜、去底色 | 0 处 | 1.3 秒 |
  | 大蓝图 14626×10296 | 纠斜、去底色 | 0 处 | 1.8 秒 |

- **遗留**：
  - 很淡的笔画（比纸色约 75% 还淡，按自动黑白本来就算纸）被拉白时比不出来；灰度变不到 24 级的淡化也不报。要抓得另加一道"淡墨"检查（约定之外）。
  - 大图用切块的一层那条路很少走到（切块自己也要整张解码，超预算的一般也切不了，直接 `too_large`）；想更快可以改成"切好了就用切块"，要改约定。
  - 展平过的两版叠着看只写提示，不能手动微调；编辑器里的对比没有缩放按钮；审核台的小条在新对比里居中时把右边栏算进去，略偏；编辑器历史版本里指着一步只画这一步（设计稿是全画再高亮）。
  - 一版的参数读不了时 history、compare 整个报 `invalid_settings`；中间隔着展平时斜框只是大致的形状；擦掉几行字会报几处（每行一处，cause 相同）。
- **约定**先写进 `client/BRIDGE.md`"版本对比"（能力 `imageops5`：`imageops_history`、`imageops_compare`、`imageops_diff`），再分两路并行：**M22-2a** client + imaging（三个命令），**M22-2b** web（界面）；合起来后由总控跑截图脚本、在真实扫描件上记差异的耗时。
- **client**（M22-2a）：
  - 一版的位置：和上一版（`parent_snapshot_id`）的 settings 比出加的、改的、去掉的，换到这一版输出图的坐标（擦除框在转正纠斜后的坐标、章框照片框在原图坐标、网格、裁掉的部分），带上 steps（没有的按参数推出）；恢复的版本给"恢复成 vN"和 vN 的位置。
  - 两版对齐：同一张原图时给左边换到右边的换算（转角 + 纠斜 + 平移；展平过的另标"只能大致对上"）；不是同一张原图的说明没有。
  - 差异：两版按总像素缩到约 400 万像素（大图用切块里合适的一层），左边按换算（含展平的网格）换到右边，都按自动黑白转成黑白再比；并成区域、去掉约 1 mm² 以下的、最多 50 处，每处给"可能是"（重叠的那一步 → 整页的那一步 → 没有记录的改动）和"看看有没有丢字"；整页的、摆正裁边的另列。算过的两版在这次运行里记住。
- **web**（M22-2b）：
  - 现有的对比（`CompareViewer`、`useSnapshotCompare`）加滑动、洋葱皮、差异，按换算对齐（OpenSeadragon 6.1.1 的 `TiledImage.setRotation`、`setOpacity`、`setClip`）；"显示位置"开关；几步按版本分组；不是同一张原图的默认并排，洋葱皮里拖动、转角度手动对齐、"还原"，差异置灰。
  - 编辑器的历史版本（`EditVersions`）：每版的几步，指着一步亮出位置、点一下放大过去，每版有"对比"。
  - 审核台：已修图的页小条写"修过"和比上一版做了什么；C 打开对比（修过的默认上一版，第 2 轮起照旧上一轮）；在滑动、洋葱皮、差异里按通过先切回并排、提示再按一次。看原图的对比同样换成新的。
- **完成标志**：单元测试（对齐的换算：转角、纠斜、展平、裁剪往返误差 ≤ 1 像素；差异在合成样本上：擦掉一块报"少了 · 擦除"、整页去底色不整页报、淡字被拉白报"看看有没有丢字"、两版一样没有差异）；截图脚本（对比的四种看法、历史版本的高亮、审核台修过的页和重扫的页、通过切回并排、看原图的对比）；在真实扫描件上（原地读、不进仓库）记差异的耗时（普通页、大蓝图、长折页）。
- **先读**：需求 5.7、5.8"审核台""对比"、5.12"处理记录和版本对比"；Mockup 第 2 版；`web/src/components/viewer/CompareViewer.vue`、`web/src/composables/useSnapshotCompare.ts`、`web/src/components/imageedit/EditVersions.vue`、`web/src/views/review/ReviewView.vue`、`web/src/views/files/OriginalViewerDialog.vue`；`imaging/imageedit/`（几何：`batch.go` 的 Resettle、`dewarp.go`、`seals.go`）。

### [x] M22-3 局部处理（发版时提高最低客户端版本）
参数的写法用户 2026-11-29 确认（需求 5.12"局部处理"、§9）；桥约定（`imageops6`：settings 的 `areas`、10 个 `photos`，四种操作带 `boxes`，
`photo_boxes`、`seal_boxes`，预览结果的 `boxes`，处理记录和位置）先写进 `client/BRIDGE.md`，再分两块同时做。

#### [x] M22-3a imaging + client + server：局部处理的引擎、合成、预览的框（a3e847d、e447592）
- **imaging**：settings 加 `areas`（校验、规整、原图坐标的换算）；文字增强、去噪点、锐化、亮度对比度按框做（效果、框边、范围见 BRIDGE"局部处理"）；
  `MaxPhotos` 4 → 10（找照片留前 10 个）。合成：四种操作带 `boxes`，`photo_boxes`、`seal_boxes`（叠完、找完之后按先后做；要找的同记下了
  背景白化 / 印章增强）；`Job.NeedsLayout` 跟着改。`steps`、`History`、`Compare`、`Explain`：areas 那一组的变化、两种新操作的位置和 cause。
  **没有 `areas` 的参数结果逐字节不变**，不换引擎版本。
- **client**：能力 `imageops6`；`imageops_preview` 的 `boxes`；批量里这几种是【手动】。BRIDGE 里 edit_ops 写满的算账按实测改。
- **server**：不改代码（处理接口用同一个引擎）；API 测试加一条带 `areas` 的 settings 和带 `boxes` 的操作。
- **完成标志**：逐字节对照（以前的参数全部不变，含 `testdata` 里的固定结果）；框边看不出接缝（锐化、亮度对比度：框边往里的过渡单调、
  框外逐字节不变）；main 现在的客户端（`imageops5`）读带 `areas` 的版本报 `invalid_settings`；合成、预览框的测试；server 处理接口收带
  `areas` 的 settings；三个模块的检查全过。
- **先读**：BRIDGE"图像处理的操作"（合成、局部处理、找印章、找照片、预览）、"版本对比"；`imaging/imageedit/`（`settings.go`、`photos.go`、
  `seals.go`、`textenhance.go`、`cleanup.go`、`sharpen.go`、`adjust.go`、`align.go`）、`imaging/imageops/`。

#### [x] M22-3b web：整页 / 框选、改照片框、改章框（788441c）
- 文字增强、去噪、锐化那一行上"整页 / 框选"，选框选就在图上拖框（可以画多个，"好了"确认，"改范围"再改）；亮度对比度的框选一行带两个值。
- 去底色、黑白那一行"照片框 n 个 · 改照片框"，印章增强那一行"章框 n 个 · 改章框"：框外压暗、框上有角柄（拖角改大小 = 删旧的加新的）、
  ✕ 删掉、空白处拖出新的框。页上已经开着去底色、印章增强时点按钮是"已经是这样了"、没有那一行，所以工具里另有"照片框…""章框…"进同一个框选。
- 历史版本、对比里的位置画局部处理的框（M22-2 的 marks 直接用）；没有 `imageops6` 时都不显示。wails-mock 加 `imageops6`。
- **完成标志**：`npm run build`；截图脚本（编辑器的三种：框选、改照片框、改章框；旧客户端不显示）；m12-image-edit、m22-compare 照旧全过。

**M22-3 结果**（约定 7c6a8c0，合起来后 57d91eb、b0d77ff；没推送）：
- 检查：imaging、client、server（含 `go test -run 'ImagingProcess|ImageEdit' ./apitest/`，新加"淡字页：局部处理"）、web `npm run build` 全过。
- 逐字节对照：6 张样本 × 11 组以前的参数（全尺寸编码和预览，132 次）和改之前一样。
- 截图（临时库）：m22-local 7/7（框选的四种操作走 devshell 的真实现，只有改照片框、章框在页面里模拟），回归 m12-image-edit 18/18、m12-image-batch 9/9、
  m22-compare 7/7。b0d77ff 只改了 /image 的一句提示和 m12-image-batch 里对它的断言，之后没重跑。
- 经 devshell 走通：画章框 + 印章增强（起点没有章 → 照常写进参数）；右转后框选锐化、亮度对比度、画照片框（换回原图坐标对）；处理记录和位置；
  预览的 boxes；删照片框 → `[]`。旧客户端（c866c7c 的 `ParseSettings`）读带 `areas` 的报"修图参数不对"、5 个照片框报"最多 4 个"。
- 处理接口收故意出错的框：超上限、出了图的 400；坐标极大的当作在图外；30 个整页的锐化框 0.37 秒。
- 耗时（A4 300 dpi 彩色，整页开了几项）：不带框生成约 120 ms，7 个框约 175 ms，6 个整页大的框约 245 ms；预览 58 / 83 / 118 ms。
- 约定的补充（e447592）：画了章框时印章增强按改完的章框判（起点没有章、找不了章但画了框的照常写进参数）；同一个 photo_boxes / seal_boxes 先删后加。
- 界面和设计稿的差别：工具里另有"照片框…""章框…"（页上已开着去底色、印章增强时点按钮不记行）；框选的亮度对比度那一行没有"整页"
  （要回整页就删掉这一行再拖滑杆）；行仍是单行加第二行，没做成卡片。
- **遗留**：框里的去噪点不保证和整页那一档逐字节一样（在框附近裁出的一块上再去一遍）；只有框选的文字增强时文字模型照样在整页上跑；批量的
  内存估算把非当前页也算上了占位的框（偏多）；1 位黑白原图上框选文字增强、锐化是 not_applicable、不进处理记录；照片框、章框整个被裁掉的
  不画、删不了，照样算个数；`x + w` 溢出的框当作在图外。

### [x] M22-4 验收清单、样本、截图
- `docs/acceptance-checklist.md` 加 M22 的条目（处理记录、对比四种看法、对齐、重扫件手动对齐、差异、审核台规矩、局部处理三种、旧客户端）。
- 真实扫描件上（原地读、不进仓库、结果只在会话临时目录）修几页再对比，逐处核对差异和"可能是"，给用户看汇总。
- 截图脚本全过；完整测试（server、client、imaging）；web 发布、客户端重编、打包的客户端自检。

**M22-4 结果**（2026-11-29；没推送）：
- 验收清单 IMG-42～IMG-53（a1848bd：历史版本、对比四种看法、看原图的对比、重扫件手动对齐、差异两条、审核台、框选、照片框、章框、批量、
  旧客户端（需总控配合））；接上新客户端后照原样会失败的 RESCAN-08、IMG-07、IMG-14、IMG-28、IMG-34、IMG-37、IMG-38 跟着改了。
  IMG-46、IMG-47 在测试服务器上照着做了一遍（34b47db：IMG-47 按改过的差异重写）。
- 真实扫描件 7 页、21 对（原地读、中性文件名、结果在会话临时目录，截下的图已删）：擦掉字的报 25 处少了、都写擦除；黑白后照片成点 1 处多了；
  大档去底色、亮度 +60 拉白的纸边浅线报少了、带"看看有没有丢字"；印章增强、框选文字增强、框选去噪、整页锐化、框选亮度对比度都没有差异；
  每对约 0.4 秒，长折页约 1.3 秒。**改了差异**（94e3ddb）：长折页框选锐化后表格里浅灰的细线变黑报了 50 多处"多了" → 多了的要左边是白纸
  （不算墨、按纸色归一后不暗于 216），少了的不放宽；改后 0 处。框选亮度对比度的框边在真实页上看不出接缝。
- 完整测试：server `go test ./...` 通过（第一遍 `TestImagingDetectFound` 还按找照片 4 个断言，a30d44d 改成 10 个；复跑 API 测试 478 秒全过）；
  imaging、client 全套、web build 过。
- 截图（临时库）：m22-compare 7/7（改完最后一处界面文字后又跑一遍）、m22-local 7/7、m12-image-edit 18/18、m12-image-batch 9/9、m2-viewer 10/10、
  m2-review 16/16（not-assignee 照 README 经 vite preview 单跑）。没跑：m2-rescan（要手工准备的驳回文件夹；重扫件的对比 m22-compare 有），
  和 M22 没碰到的页面的脚本。
- web 发布（0.1.0）、`client/bin/Doclite` 重编（42 MB）；打包的客户端 `--smoke`（后台模式、PAGES + 主流程五步，admin，29080 带版面模型）32/32。
- 顺带改的：恢复成没处理过的版本（原图）时历史版本里写"那一版没有处理"（原来是"没有记下的改动"）。
- **照清单逐条做 IMG-42～IMG-53**（2026-11-30，用户要求；会话点不了桌面窗口，用户同意改成脚本照清单逐条点：Chrome 壳模式，产物包和打包的
  客户端逐字节一样，修图、对比走客户端的真实现，临时库带版面模型，前置的版本用接口做）：第一轮 6 条通过、5 条部分 → e0580f9 改了两处界面
  （框选时图让开顶上的说明条，整页照片框的 ✕ 原来点不到；审核台对比里按 A 的提示放到下面、只留需求原文一行，原来盖住几种看法的切换）和
  三条清单（IMG-49 第 7 步、IMG-50 第 5 步、IMG-51 第 4～8 步）→ IMG-42～IMG-52 全过；IMG-53 界面部分过，要真正旧客户端的几步跳过。
  回归 m12-image-edit 18、m22-local 7、m12-image-batch 9、m22-compare 7、m2-review 16 全过；web 重新发布、客户端重编、`--smoke` 32/32。
- **发版**（由用户定）：server 和客户端一起换；`MIN_CLIENT_VERSION` 提到带 `imageops6` 的客户端版本（`client/VERSION` 现在还是 0.2.0，
  发版时一起定版本号）。

### [x] M22-5 处理记录区分"测不出"（用户 2026-12-08："改吧，按你说的来"；536ddb0）
- **验证**：imaging、client、server 的检查和测试（server API `ImageFlow|Imaging|Edit`），`npm run build`；截图 `m20-image-auto` 5/5（新加：空白页的历史版本写"测不出方向""测不出倾斜"）、`m22-compare` 7/7（总控看过截图、复跑了 imaging、client 测试和 web 编译）。客户端要重新编译，新存的版本才带这个标记。
- 起因：M20 验证时一张空白页的缩略图气泡写"测不出方向、测不出倾斜"，历史版本里同一步却写"不用转""已经是正的"——`edit_ops.steps` 只记状态，`nothing` 分不出"已经是正的"和"测不出"。
- 做法：`imageedit.Step` 加 `undetected`（只在自动摆正、自动纠斜 `nothing` 且没有测出值时为 true，其余不写）；`imageops.Steps` 按 results 填；处理记录（History、BRIDGE.md 的 StepInfo）原样带出；界面写"测不出方向""测不出倾斜"。以前存的版本没有这个键，照旧。不换引擎版本、不改表。

### [x] M22-6 处理记录、详情栏的界面（用户 2026-12-09："这个处理记录看着好别扭……右侧的详情也好别扭"；设计稿 doclite-compare-sidebar.html，用户："我觉得不错。优化下"）
- **处理记录**（VersionCompare 右边，审核台、看原图、编辑器共用）：上面一张小卡片（v1 → v2，重扫 / 改了 n 步，一两行说明）；下面按版本竖排成时间线，两头的版本都列（左边那版标"对比起点"，当前版本蓝色"当前"小标签），人和时间单独一行；没做处理的版本用灰底小条。
- **审核台详情栏**：文件名放大在上、位置在下；尺寸、dpi、色彩、格式并成一排小标签（dpi 不足标橙色）；"上次驳回""版本""审核记录"合成"版本和审核"时间线（新的在上，每版挂它的审核结果：驳回原因小标签 + 说明引用框，待审，通过），分配人、分配时间进悬停提示；旧版本"和当前对比"，正在对比的那版框出来；三版以上照旧勾两个对比；已取消的照旧默认隐藏。
- **对比时详情栏自动收起**（审核台），点 ⓘ 还能打开，退出对比恢复。
- **对比图上的角标**：只留"v1 · 原始上传"和红色"驳回 · 原因"，驳回说明不压在图上。
- **时间**：这几处今年的不写年份（11-16 03:34），悬停看完整时间。
- **文件目录**：看原图工具栏"对比上一版"改名"版本历史"（打开的还是版本对比）；ⓘ 详情栏换成同样的"版本和审核"时间线（旧版本"和当前对比"、标题旁"版本历史 ›"直接打开看原图的版本对比），去掉"查看快照历史"按钮；file_id、路径编码、存储收进最下面"技术信息 ▸"，里面"各版本的存储信息"打开原来的快照历史对话框。
- 不改接口、不改表。

**M22-6 结果**（2026-12-09；只改 web，没推送）：
- 做法：处理记录（VersionCompare）换成小卡片 + 时间线（对比起点从 snapshots 补上；"改了 n 步"只数起了作用的几步，恢复的版本不重算；不是同一张原图的分"重扫""复制""原图不同"）；
  新的共用组件 `components/files/VersionTimeline.vue`（审核台、文件目录的"版本和审核"）、`SpecChips.vue`（规格小标签）；`.ui-pill` 小标签加在 style.css；
  `lib/format.ts` 加 `formatShortDateTime`；`resultForSnapshot` 挪到 `lib/reviews.ts`；看原图加 `comparePair`（打开时直接进对比）。
- 判断：图上角标改成"v1 · 原始上传""v2 · 重扫 · 当前"（原来写"上一轮""当前"，审核台和看原图都改）；文件目录的时间线不给勾两版（只有审核台给）；
  已取消的分配行放在时间线下面"已取消 n 条 ▸"；右键菜单"查看快照历史"改成"版本历史"（打开看原图的版本对比，只有一个版本时灰着）；`docs/acceptance-checklist.md` 跟着改了说法（FILE-04、REVIEW、IMG 几条）。
- 验证：`npm run build`（含类型检查）过；web 没有单元测试框架，`formatShortDateTime` 没写单元测试。截图脚本 m22-compare、m2-review、m2-accept 的断言改成新界面
  （时间线、小卡片、自动收起、"版本历史"、技术信息、短时间），总控改了计划后**没有全部跑**：临时库上 m22-compare 跑过一遍 9/9（之后又改了两张截图的文件名、
  文件目录不给勾选框，没重跑），m2-review 15/16（not-assignee 等列表就绪超时，M22-4 记过它要经 vite preview 单跑，这次没单跑）；m2-viewer、m12-image-edit、
  m20-image-auto、m2-accept 没跑。

## M23 清理背景（用户 2026-12-01："支持背景一键处理……去污，去黑等等"；取代 2026-11-16"不做一键优化"）

- **起因**：小册子平扫的页（样本 `example` 的 0043～0054）几乎每页边上有黑边，横版页（0046、0050、0054）顶上露出上一页的边（上一页的页码、
  翻页处的阴影带）。现在的去黑边在 0046 上只裁掉底下的黑条，侧边的黑边、上一页的边都不裁，只能一页一页手工裁剪。
- **先后**：M23-1 ∥ M23-2 → M23-3。大块去污（水渍、污块、手印）等用户给样本再定，不在 M23。

### [x] M23-1 imaging：去黑边补强（侧边黑边、相邻页的边）（2026-12-01，c274dba）
- 侧边黑边：扫描床露出来的黑、书口的黑，现在漏裁的（0046 右边那条、小册子竖版页的一侧）要裁掉。
- 相邻页的边：靠纸的一条长边、横穿差不多整个宽度的阴影带（几毫米宽，从纸色渐暗再亮回来，可以略弯），外面是另一页（纸色不同、只有页码
  之类零星的字），阴影带和正文之间是空白、没有表格线和字穿过：裁在阴影带靠正文的一侧。和表格外框（细、黑、连着竖线）分得开。
- 照旧：测不出不裁，宁可不裁、不切进这一页的文字行（外面那一页上的页码不算这一页的字）；检测记成数值（crop 框），不换引擎版本，同样的
  参数生成结果不变。
- 验收：样本 205 页加仓库样本，改前改后逐页比 crop 框，变了的页出前后对照（总控看），只许变好，没有切到文字行；逐字节对照只有去黑边的
  检测值和由它决定的记录不同；imaging、client、server 照 CLAUDE.md 检查。改需求 5.12 去黑边那一行。

- **M23-1 结果**：根因——0046 右边是隔着白框的细黑线（缩小图上 2～4 像素，每条线不到 minBorder 被跳过）；上一页的边是渐暗再亮回来的
  阴影带（最暗约 0.55P，不够"真的黑"，外面上一页的白纸被当成白框）。新 `cropband.go`：黑边找不到时，纸的长边上找相邻页的边 / 书口灰带
  （外侧亮、里侧 2% 内亮回 0.8P、再往里 1% 空白；七成以上的线有、横穿 85%、里沿成直线、宽度中位数 ≥ 边长 1/400、最暗中位数不暗于 0.35P；
  裁在里沿 98% 分位再往里亮回纸面处；框边上有比旁边暗的线穿过就不裁），再找细黑线（八成以上的线有、成直线、细、最暗中位数 ≤ 0.5P，往里
  连着两处以上横线的不裁）；黑边、细黑线在角上一头宽一头窄（卷角）时靠角的黑一起裁（最多边长 3%，不越过字）。
  205 页（含 3 张蓝图）变 19 页、都变好，没有切到这一页的字和表格线：0046 (0,0,3504,2413)→(0,110,3430,2303)，0050→(0,147,3389,2263)，
  0054→(55,119,3449,2327)，其余是小册子的书口灰带、相邻页的下沿、成绩单约 1 mm 的细黑线、一张复印件左边白框灰带、一张图纸上方白底；
  仓库样本变 2 张（合成歪纸的卷角）。逐字节对照 1590 条：固定参数全一样，不同的只有 crop 框变了的 merge / compose 记录（另 3 条因框变了
  在裁过的图上找到书脊阴影，0046 提亮的是右边卷角的阴影）。不换引擎版本。总控看过 5 张总览、两处局部，复跑 imaging、client 检查和 0046/0050/0054。
- **M23-1 遗留**：0046 左上角、0044 左上角剩一点黑；只在一段的灰带（0052 左边）、短边上的灰带（0053、0048 顶上）不裁；长边上干净的复印件
  灰边也会裁，档案页码整个印在这种灰带上时会跟着裁掉（样本里没有）；离长边 6% 以内平行的折痕、外侧有页眉又没有线穿过时可能当成相邻页的边
  （样本里没有）；离图边 2.5% 以内、往里什么都不连的印刷边框线会被当成细黑线裁掉（只丢这条线）。

### [x] M23-2 web：清理背景（编辑器、图像处理页）（2026-12-01，b1b6140）
- 操作栏最上面一个"清理背景"按钮：一次加上自动摆正、自动纠斜、去黑边（裁掉）、去装订孔、去书脊阴影、去噪（中）、去底色（中）。只放不改
  内容的；锐化、黑白、文字增强、印章增强、展平书页不放进去。
- 加的是一行一行的操作（同各自的按钮），可以删、改档、改裁掉 / 涂白；整个算一步撤销。已经有的同一种不重复加；黑白图、灰度图做不了的跳过。
- 编辑器：这一页测不出、用不上的不记行，一个提示说做了几步、哪几步没做和原因；/image：测不出的照旧记行、标"这一页没有"（别的页各自测），
  保存时范围选全部就是整批清理。
- 不改桥约定、不加能力（都是已有的操作）。
- 需求 5.12 编辑器去掉"不做一键优化"、写清理背景的规则，第 9 节记用户决定，5.14 里 M20 和"不做一键优化"的关系那条跟着改；验收清单加
  条目；截图脚本加清理背景的情形。

- **M23-2 结果**：操作栏最上面整行宽的"清理背景"（`ops-clean`，气泡写做哪几步）；`useOpsEditor.clean()` 一次取预览、按 results 逐步判断，
  编辑器里测不出、用不上、测不了、这一步那项参数没变的不记，有没记的按留下的再取一次预览，提示"清理背景：做了 n 步；没做：…（原因）"，
  一步都没做"这一页不用处理"、都已经有了"已经是这样了"；/image 测不出的照样记行、标"这一页没有"，提示"清理背景：加了 n 步"。
  需求 5.12 / 5.14 / 第 9 节、设计文档 M20 那条、验收清单 IMG-54（编辑器，验收样本 `修图补充/一批/B03.jpg`）、IMG-55（/image 整批）。
  截图 m12-image-edit 19/19、m12-image-batch 10/10、m22-local 7/7（临时库已删）；总控看过截图、复跑 build。
- **M23-2 遗留**：/image 里提示在下方，会盖住下面一排缩略图约 4 秒（同别的提示；M23-4 改了）；页上原来有裁剪框、擦除框又同时摆正 / 纠斜时，去黑边、
  去装订孔可能记一行实际没起作用的（框跟着转了，不出错）；IMG-54、IMG-55 的数字按现在的去黑边跑的，M23-1 合进来后 M23-3 要重跑。

### [x] M23-3 收尾（2026-12-01）
- 合起来后截图回归、imaging / client 全套、web 发布、客户端重编、`--smoke`；真实样本上点一次清理背景看结果，汇总给用户。发版照旧由用户定。
- **结果**：截图（临时库、devshell）m12-image-edit 19/19、m12-image-batch 10/10、m22-local 7/7、m22-compare 7/7，断言不用改。验收清单里带去黑边
  结果的条目（IMG-05、IMG-06、IMG-11、IMG-19、IMG-22、IMG-40、IMG-42、IMG-43、IMG-46、IMG-54、IMG-55）在新的去黑边上照做（处理接口和 devshell 两条路），
  都和清单一致，清单不用改。worktree 里打包的客户端 `--smoke` 32/32（26 项真跑，重扫和主流程五步没给样本跳过）；环境已拆。main 上 web 重新发布
  （0.1.0）、`client/bin/Doclite` 重编。
- 真实样本上按清理背景的那一串合成（总控，原地读、结果只在会话临时目录）：0046 顶上的上一页、右边黑边裁掉、纸面变白，书脊阴影提亮的是右边卷角；
  0050、0043、0044 书口、相邻页的边裁掉；复印件 0001/0073 纠斜 0.6°、左边灰边裁掉、背面透过来的格子去掉，页眉和页码都在；图纸 0002/0163 发黄的底
  变白、图框图签完整。剩的：0044 左上角一小块黑、0163 顶上一窄条折边。

### [x] M23-4 编辑器的提示挪开（用户 2026-12-02："把提示挪开，别盖住缩略图"）
- 编辑器（原地、/image）的提示原来在整个窗口底部中间，/image 上压住大图下面的一排缩略图。改成出在大图区域（EditCanvas）的底部中间、
  缩放条上面：仍只有 App.vue 一个 Toaster（不另放：vue-sonner 每个 Toaster 都收下所有提示、只在画时按 toasterId 筛，另一个的一直留着），
  编辑器的提示用 bottom-left（别处没有用它的），EditCanvas 在的时候把自己的位置写进 `lib/edit-note.ts` 的 editNoteSpot，App.vue 的
  Toaster 带上 `--edit-note-left / bottom / width`，`style.css` 只给 bottom-left 那一列按它们摆、定宽；区域比提示窄时收窄（窗口最窄
  1024、两边面板都开着时 /image 的大图区域只有 340 宽）。操作栏历史版本里看版本出错、恢复的结果和失败原来在顶上中间、挡撤销重做，也改到这里。
  保存后的"已保存为新版本"照旧在顶上（保存完编辑器就关了）。
- 截图脚本 m23-edit-clean、m23-image-clean 加断言（`noteInCanvas`）：提示和 ✕ 整个在大图区域里、左右居中、离区域底边至少 40、在缩略图条
  上面；m23-image-clean 另把窗口调到 1024 宽再点一次（m23-img-clean-narrow），提示收窄在区域里。

## M24 工程整理：测试分层、清理、结构（用户 2026-12-09："改一个小功能要跑几十分钟测试……先优化单元测试和代码 review"）

审查结论和每条的位置见 `docs/review-2026-12-09.md`。用户的决定（2026-12-09，"都按你的建议来"）：测试用本机 Docker 的 PostgreSQL 18（只给测试，9080 和 doclite_dev 照旧连远程）；删掉网页不调的 4 个旧桥命令（`imageedit_detect`、`imageedit_batch_preview`、`imageedit_batch_start`、`imageedit_save`）和它们连带的旧批量操作模型；合并能力分档 imageops2…6；web 装 Vitest、@vue/test-utils、happy-dom。审查找到的命名、复杂度、重复问题直接改。

- **先后**：M24-0 → M24-1 → M24-2 → M24-3 ∥ M24-4 ∥ M24-6 → M24-5 → M24-7。不改接口、不改表、不改界面行为。

### [x] M24-0 测试规则按层分（CLAUDE.md"测试"、本文件"节奏"）（2026-12-09，2b03da7）
### [x] M24-1 测试用本机 PostgreSQL（2026-12-09）
- `server/dev/compose.yml` 加 `test-pg`（postgres:18.7，127.0.0.1:55432，数据在 tmpfs、fsync 关）；`server/.env` 的 TEST_DATABASE_URL 指它（远程的留成注释）；
  测试库在本机时并发默认 CPU 核数（12）。
- **结果**：全部 API 测试 107 个（加模型的 2 个）**14 秒**，server 完整 `go test ./...` 15 秒；以前连远程 8–11 分钟。测试一个没改。
- 远程库上 M24-1 以前的 `doclite_test`、`doclite_test_tpl_*` 不再用，删不删等用户说。
### [x] M24-2 imaging：并行协程的 panic 接回调用方；读文件头、元数据加 fuzz（2026-12-09）
- `imageedit/parallel.go`：`workers`（接住协程里的 panic，Wait 时在调用方协程里再抛 `*workerPanic`，带原值和协程的调用栈）和
  `parallelFor`；原来的 parallelRows（30 处调用改成 `parallelFor(h, minRows, …)`，分段不变）、parallelFor、scores（信号量写法，
  panic 时还会死锁）、TIFF 分条压缩都用它。结果逐字节不变（分段方式没变，各段独立）。
- `imagehdr/fuzz_test.go` FuzzParse（Parse、ParseUpload、ReadCoding）、`imageedit/meta_fuzz_test.go` FuzzReadMeta：各随机跑 60 秒
  （2200 万次、145 万次）没有 panic；平时 `go test` 只跑种子。
### [x] M24-3 web 单元测试层（2026-12-09，93b48e0）
- Vitest 5.1.2（装 v5 是为了和 vite 8 共用；Node 23 会报 engines 警告，能跑）、@vue/test-utils 2.6、happy-dom 21；`npm test`，24 个文件
  458 个测试约 2 秒。`src/test/` 有假的 invoke/listen（wails.ts）、假的 request（request.ts）、toast。测试和源码放一起（foo.test.ts）。
- 能力分档合并：web 只认 `imageops`；`imageOps5Available` → `versionCompareAvailable()`（浏览器里仍是旧的并排、切换对比）。
- 抽出来测的：`views/review/review-gate.ts`（看没看到、能不能审、提示、下一张待审）、`lib/project-events.ts`（collectEvents，五个页面用；
  CatalogView 的 catalog.changed 累积特殊，没改）、`lib/latest-only.ts`（审核台、审核分配、图像处理页的防旧响应，其余约 230 处没动）。
  测了 http.ts 的全局处理、image-info 的去抖分批过期、useOpsEditor 的跳过规则和撤销重做、档号模板等纯逻辑。
- 去重：NewFolderDialog 用 createFolder 和 validate.ts（坏名字改在本地拦，用 validate 的说法）；storage 的备注校验用 validate 的（多了控制字符检查，
  server 本来就拒）；useNavCounts 用 api/reviews；batchTime 用 format；ImageView 的区间选择用 useSelection。自检代码挪到 `src/smoke/`。
- **给 M24-5**：wails-mock 的 BEFORE_IMAGEOPS5/6 不再起作用：viewer-shots.mjs:518、m22-compare 的 m22-old-client、m22-local 的
  m22-local-old-client、m12-image-edit 的 m18-edit-no-ops2 会失败（这些场景该删）。client 的 smoke.go 注释里 `web/src/lib/smoke*.ts` 路径过时。

### [x] M24-4 server 测试瘦身和清理（2026-12-09）
- **权限**：Gate 的 Public/Login/AnyMenu/InProject 返回 `httpx.Access`（中间件 + 规则），Router 记下"路由 → 规则"；`internal/app/routes_test.go`
  用 `app.New(nil, …)` 不连库对照全部 117 个路由（含项目范围），逐格核对过和原来 16 张 CheckPerms 表一致（原来漏了 logout）。
  CheckPerms 和 TestPerms* 删掉，接口测试只留 `TestAccessControl`（401、403、admin、菜单先于参数的 400、项目 404/403）。
- **纯逻辑改单元测试**：review.checkInput、parseEditForm、audit.ParseFilter、project 设置校验、storage normalize、config.FromLookup、
  ClientVersionCheck、cookie、路由 404/405 等；接口测试里的循环各留一个 400。
- **图像接口**：`auth.NewTestGate`/`NewTestPrincipal`（不查会话的 Gate，只给测试用；正式组装碰不到 `fixed` 字段），9 个测试挪到
  internal/imaging 不连库，接口测试留 `TestImagingThroughAuth`。
- **写法**：`env.Step` 分步（最长的 10 个），`eventually` 替换全部固定 sleep 和轮询；审计、文件日志改用接口查（直接查 audit_logs 48 → 23 处）；
  TestCleanupRules 挪到 `apitest/stale`。
- **清理**：`jobs.Enqueue`、`jobs.CancelQueued`（替换 3 处 INSERT、2 处取消）；file_reviews 的取消挪到 `review.CancelOpenAssignments`；
  自动处理按 `errors.Is`（ErrFileGone、ErrVersionChanged、ErrStorageChanged，`httpx.Error.Tagged`）决定跳过 / 重试，不再看状态码；
  `Executor.ClearDirOnStart` 合并 3 处清临时目录；TMP_DIR、上传上限只由 config 定（app.New 缺了报错）；去掉只为测试的 nil 判断；
  删 auth.MenuSystem；RescanResponse → VersionResponse（JSON 不变）；createArchived、myReviews、moveObject 用参数结构体；
  UpdateItem 的审计 diff 抽成 itemUpdateAudit。项目根的 INSERT 留在 project（挪了会循环引用，写了注释）。
- **数字**：接口测试 109 → 83 个，一次运行的请求 4820 → 3462；单元测试 48 → 76 个；server 完整 `go test ./...` 29 s → 14 s。
- 独立审查一轮（迁入任务、取消、自动处理的跳过 / 重试表、清目录、路由中间件顺序、参数结构体）：没有问题。
- 遗留：writePages、switchObject、finish、renumberSubtree 仍是 8–9 个参数；TestLicenseExpiry 还有一个 400 ms 的反向等待；
  internal/imaging 的两个处理测试各 3–5 秒（真在处理样本）。

### [x] M24-5 截图脚本瘦身成 5 个冒烟（2026-12-09，d81e190）
- `npm run smoke`（web/scripts/smoke.mjs）一条命令：在 test-pg 建 `doclite_smoke_<hex>` → 并行编 server、devshell、web → 起 server（29080，
  S3 前缀 `smoke-<hex>/`，JOB_CONCURRENCY=1，版面模型）→ seed → vite preview（24173）、devshell（24183）→ 依次跑 5 个 → 不管成败都拆掉
  （进程、库、S3 前缀、临时目录）。`--only`、`--keep`、`--base`、`--out`。失败时每个开着的页截一张 failed-N.png。
- 留下 5 个：review（分配 → 壳里键盘审核、驳回 → 壳里重扫、实时推送 → 第 2 轮看驳回原因、对比、通过）、scan（热文件夹、上传队列、/files 封面）、
  viewer（G4 TIFF 分块、版本历史并排对比联动、差异）、image-edit（壳里纠斜 + 去黑边存 v2、清理背景的处理记录）、export（拖进归类归档封存 →
  锁定 → 预检 → 后台导出 → 下载 zip）。公共助手只有 `lib/harness.mjs`；要比的文字从 src 的常量取（如 rejectReasonsText）。
- 删 21 个脚本、旧的 screenshots 运行器、4 个 lib 文件和 wails-mock 里的旧命令、分档模拟：+1436 / −16953 行。
- **时间**：搭环境约 11 s、5 个脚本约 13 s，一共约 24 s（Go、npm 有编译缓存时）。合并后 review 第 2 轮读驳回原因没等加载，稳定失败 →
  改成等它出现（脚本时序，不是 server 的问题），之后整套连跑两遍都过。
- 发现的界面小问题（M24-8 已修）：/files 右键"修图…"后马上取消，旧的右键菜单还在淡出时再右键别的文件，只关掉旧菜单、不出新菜单。

### [x] M24-6 client、imaging 清理僵尸和重复、测试提速（2026-12-09，a9ff844）
- 删 4 个桥命令（imageedit_detect、imageedit_batch_preview、imageedit_batch_start、imageedit_save）、`Executor.Start` 和执行器里第二套操作模型；
  imaging `imageedit/batch.go` → `resettle.go`（删 Ops、ParseOps、Merge、WithCleanup）。旧批次记录（只有 ops、没有 op_list）能看、能撤销，
  继续时回 invalid_state。`BatchStatus` 没有 `ops` 了。能力去掉 imageops2…6（`imageedit` 留着：imageedit_preview、batch_status/pause/resume/undo）。
  BRIDGE.md 删对应各节、分档并进 imageops，"不删已有命令"加上用户 2026-12-09 的例外。`handle` 重名时 panic。
- 封面：`imaging/cover.EncodeLongEdge`，客户端的封面、缩略图都用它（删 upload 的那份和 tiles.Shrink），400、360 两种长边逐字节相同。
- imaging：EditOps 只留一个；Settings.Clone、Dewarp.Equal 去掉双胞胎；删 Geometry.OriginalSize；`imageedit.Level`；`layout.Error` 用代码
  （missing、mismatch、no_runtime、load），server 换回原来的说法；`infer.ErrNotEmbedded`，测试按 errors.Is 跳过；`imaging/internal/testkit`。
  按样本 90 次生成（5 组操作）前后逐字节相同。
- client：`proxy.ErrServerChanged`、`proxy.DescribeRequestError` 合并重复；上传重试等待可注入；去掉 sleep（detectcache 测试钩子、layoutdetect 用 channel）；
  集成测试改 `//go:build integration`（`go test -tags integration`），公共助手 `internal/ittest`。
- **测试时间**：client 整套 20 s → 3.5 s（imagebatch 14 s → 1.7 s）；imaging 约 14 s → 约 10 s。
- **没做（留给 M24-7）**：亮度、连通域、TIFF 标签、JPEG 段的合并（公式不全一样或要新导出）；`docmodel.ReasonLoadFailed` 还是中文句子；
  server 测试里按"没有这个系统"跳过的两处；serverapi、editsvc 抽取。

### [x] M24-7 结构调整（分四块：7b imaging ∥ 7c web ∥ 7d server → 7a client）（2026-12-09）
- 7b imaging：基础类型和公共算法挪到叶子包、编码独立成包、只给客户端的版本对比放一起；合并逐字节相同的重复算法；统一命名和错误；测试按单元重组。
- 7c web：大页面（CatalogView、ImageView、OpsPanel、ReviewAssignView、ItemDetail、FilesView）抽逻辑并测；文件命名统一；compare.ts、imageedit.ts 纯逻辑和桥分开；api/types.ts 按领域拆。
- 7d server：剩下的长函数、参数多的函数；internal/imaging 和 imaging 模块同名；config 不引用 imaging/layout；注释里的里程碑编号。
- 7a client（7b 之后）：从 shell 抽出修图服务；连服务器的客户端合成一个；业务包不依赖桥的错误类型；命名；自检挪子包。
- **7c 完成**（2026-12-09，0e6d21b）：大页面的规则、状态抽到旁边的模块（审核台 useReviewCurrent 等、归类 catalog-refresh、编辑器 ops-history、
  导出 export-tasks……），模板不动；ReviewView 1674 → 1383、OpsPanel 1091 → 707、useExportTasks 562 → 246 行等。归类的 catalog.changed 累积成
  `collectCatalogEvents`。防旧响应大部分改用 latestOnly（"有些调用只读不加"的计数器、按键的序号表、卸载用的 alive 没改）。
  `image-edit.ts` / `image-edit-bridge.ts`、`compare.ts` / `compare-bridge.ts` 纯的和调壳的分开；lib 文件名统一 kebab-case；
  `api/types.ts` 按领域拆到 `api/types/`（index 汇总，引用不变）；注释里的里程碑编号 770 → 152。测试 458 → 938 个（约 4 秒），冒烟 5 个都过。
  顺带修了一个 bug：导出任务列表"加载更多"进行中切换项目，loadingMore 一直是 true，新项目加载不了更多。
- **7d 完成**（2026-12-09）：拆了 16 个长函数（UpdateItem 169 → 57、Migrator.Run 163 → 41、readTIFFLayout 178 → 42、app.New 101 → 18……），
  纯的部分加了表驱动单元测试（plan_test、renumberChanges、segment、fieldOrder）；writePages、switchObject、finish、renumberSubtree 用参数结构体；
  后台任务只按 errors.Is 认 storage.ErrSecretUnreadable 重试；config 不再引用 imaging/layout（默认模型路径在 app）；
  folder.Item、FileUpdated…、catalog.ArchiveCounts 等去掉重复前缀（JSON 不变）；注释去掉里程碑编号；TestLicenseExpiry 不再空等。
  独立审查一轮（锁顺序、事务、迁移流水线、检查顺序、错误码）：没有问题。遗留：internal/imaging 和 imaging 模块同名没改；85–99 行的几个函数没拆。
- **7b 完成**（2026-12-09，5ceb8ff）：新包 `raster`（基础类型和公共算法，docmodel、layout 只引用它）、`imgencode`（编码、G4、写 EXIF）、
  `versions`（处理记录、对比、差异、对齐；从 imageedit、imageops 挪来）、`internal/parallel`、`internal/tifftag`；imageedit 12043 → 10228 行、
  imageops 2392 → 1227 行。合并：亮度（逐字节相同的两份；其余公式不同的留着并注明）、连通域三份、TIFF 常量、Deskew.Degrees、Box；
  版面检测结果统一成 `LayoutResult{Seals, Photos}`（JSON 不变）。改名：AutoDetector、layout.Model、内存估算统一 `*Memory`、
  `docmodel.ErrLoadFailed`（errors.Is）。改小写 37 个。按阶段的上下文结构体（stage、speckle、cropPage、holePage、eraseRing），
  cutsGlyph 9 → 4 个参数。注释里的里程碑编号全部去掉。测试按单元归位、助手进 testkit、墙钟断言去掉、模型固定输出只在 darwin/arm64 比精确值。
  **逐字节核对**：41 张图 × 14 组操作 × 3 种环境（真模型、假版面、无模型），1955 行结果，每个阶段后都和改之前完全一样。冒烟 5 个都过。
  没做：JPEG 段遍历、TIFF IFD 读取各一份（停止和出错规则不同，读文件头的那份跑 fuzz、每次上传都用）；withSeals、paste 仍 8 个参数。
- **7a 完成**（2026-12-09，55c4f86）：新包 `internal/bridge`（给页面的错误、`bridge.ID` 统一解析转小写）、`internal/serverapi`（会话、唯一的
  Transport 工厂、请求、上传和修图上传；各处原来的设置逐项照旧，不走代理）、`internal/editsvc`（修图服务，从 shell 抽出）、`internal/editbatch`
  （原 imagebatch，只依赖 serverapi、bridge）、`internal/shell/smoke`（--smoke，经 smoke.Host）；shell 5578 → 2864 行，每个桥命令一个小方法，
  Run 132 → 约 30 行；测试里手搭的 `&Shell{…}` 没了。改名：upload.Queue、Env、layoutdetect.Remote、Info……。桥的约定（命令、参数、结果、错误 JSON、
  事件、能力）不变；client 测试 3.4 s，wails3 task build、冒烟 5 个都过。小变化：读服务器地址和挂会话之间地址变了时，报"服务器换了"（原来报
  invalid_request），上传项回队列。
- **顺带修的 bug（2026-12-09）**：上传、修图保存的"60 秒没有进展就断开"看门狗看不到图片发完（multipart 里读够字节数就不再读图片那段，
  进度那层看不到 EOF），server 收完以后超过 60 秒才回时上传被当成卡住取消。改成整个请求体读到末尾才算发完（`serverapi/post.go` endReader），
  `TestPostMultipartWaitingForResponseIsNotStalled` 没修时复现、修后通过。

### [x] M24-8 审查遗留收尾（用户 2026-12-09："把剩下的做掉"）（2026-12-09，d593c57、abb3fe3、7148473、c4c1e30）
- **web**：右键菜单关上后淡出约 100 ms，这时它和 reka 的定位外层还盖在下面的文件上，紧接着右键旁边的文件（"修图…"后马上取消、Esc 后马上右键）
  落在旧菜单上，新菜单出不来（实测 5 次 5 次）。`style.css` 一条规则：data-state=closed 的浮层和定位外层不接鼠标（所有菜单、浮层）。冒烟 image-edit 去掉绕法。
- **server**：`internal/imaging` 改名 `internal/imageapi`（不和共用模块同名）；19 个 80 行以上的函数拆开、5 个 8 个以上参数的改结构体；独立审查：行为不变。
- **client**：10 个长函数拆开（锁、defer、取消的顺序照旧，`-race` 过）。
- **imaging**：23 个长函数或多参数函数按阶段拆开；逐字节核对 1955 行结果和改之前完全一样。
- 现在三个 Go 模块里没有 80 行以上或 8 个以上参数的函数。全部检查、冒烟 5 个都过。

## M25 整体审查：臃肿的代码和测试、命名；迁移合并（用户 2026-12-10："整体review下……sql脚本也合并下"）

不改接口、桥、界面行为；imaging 输出逐字节不变。上一轮（M24、docs/review-2026-12-09.md）做过的不重复。

### [x] M25-0 迁移 0001–0011 合成一个 0001_init.sql（2026-12-10，5870197）
- 首次发布前合并：526 行、28 张表。新旧两条路在 test-pg 上建库，pg_dump 的结构、菜单、角色、授权、预置流程逐行一样；
  doclite_dev 的结构也一样，它的 schema_migrations 由 11 行改记成一行 `0001_init`（旧的 11 行备份在 scratchpad m25-0）。
- 顺带更新过时的字段注释（封面是客户端生成的 JPEG、edit_ops 的格式、job_type）；TestMigrations、CLAUDE.md、requirements 3.1/3.2 跟着改。
- 以后改表新增 0002_…；9080 要用新代码启动（旧的可执行文件会报校验和不一致）。

### [x] M25-1 server（2026-12-10，b18d02b）
- 删没人用的定义、字段和对应的 SQL 列；合并重复的辅助（`names.Truncate`、`httpx.InvalidField`、`auth.ByPath` 替换 11 个 handler 方法、`jobs.LockOwned`、
  `s3.CacheControl`、`tz.UTC8`、catalog / folder / review 的取行加锁小函数）；storage/service.go 拆出 validate.go、initial.go；约 120 个包内名字改小写。
- 测试：纯校验挪到单元测试（单元测试 85 → 100 个左右），能用接口读的不直接查表，助手去重。
- 独立审查：生产代码的锁、事务、SQL、JSON、文案没变；指出测试删多了（建文件夹的 403、各批量接口的上限、几处校验、audit_mark），已补回。
- 遗留：3 个不在 requirements 点名场景里的并发测试（串行重扫、存储迁移复制竞争、导出 settle 失败）留着；33 处手写扫描循环没换 CollectRows。

### [x] M25-2 imaging（2026-12-10，e63ecab）
- 合并重复算法（纠斜和转正的投影找峰、弯曲矫正权重、找纸面亮度、内存预算的占用）、TIFF 常量只留 tifftag；`imageedit.WithHoles`；删 `imageops.Job.Info`。
- 测试 171 → 169 个，大图夹具缩小，CPU 时间约 25 s → 17 s；逐字节核对 1955 行和改之前一样。

### [x] M25-3 client（2026-12-10，3aa65fc）
- 修不稳定的测试 TestBatchRunAndUndo（单核 8 次挂 7 次 → 8/8）；合并 multipart 请求体、imagecache 的错误和来源、检测缓存的键、选图对话框；50 多个包内名字改小写；upload.Queue 接收者统一。
- 单页预览和版本对比取快照原来经批量执行器，批次目录建不了时这两处也报"批量修图不可用"：用户同意后改掉（M25-5，`editbatch.FetchSnapshots`，
  测试 TestVersionHistoryWithoutBatch）。

### [x] M25-4 web（2026-12-10，713116d）
- 合并"按文件去抖加载"（useFileLoad，3 处）和确认框（useConfirmDialog，5 处）；53 个只在本文件用的导出去掉导出、没传过的 prop、没用的样式；
  单处用的 composable 挪到页面旁；约 90 处历史里程碑编号去掉；单元测试默认在 node 里跑（952 → 956 个，约 6 s → 2 s）。
- 合并后：全部检查、冒烟 5 个都过；web 已打包、客户端已重编。

## M26 遗留优化（用户 2026-12-10：做这三项）

### [x] M26-1 client：保存成新文件、下载到本机时没处理的页原样拷贝（2026-12-10，bc664ea）
- 判断同保存到原位置的 unchanged（合成、自动测后参数和当前一样）；folder、local 去向拷当前版本（项目页）或原文件（本机图片）的字节，扩展名按格式，文件名、查重照旧；传进文件夹的封面用上传队列同一套规则生成。
- 本机图片传进项目文件夹前先过 `imagehdr.ParseUpload`，server 会拒的照旧重新生成。测试 `TestBatchCopiesUnchangedPages`。
- 后果：项目里没处理的页"保存成新文件"到同项目别的文件夹时内容一样，按查重算"内容重复"跳过（要副本用"复制"）。
- 遗留：原样拷贝的页仍要先解码、自动测才知道没变化；修过的当前版本要另取一次它的图。

### [x] M26-2 server + web：处理流程能排顺序、别人改了实时刷新（2026-12-10，bfadb37）
- 迁移 `0002_…`：`image_flows` 加排序字段；排序接口；管理面板里拖动排顺序，按钮按这个顺序；流程增删改、排序后发事件，打开着的 /image、编辑器、管理面板刷新。
- 结果：迁移 `0002_image_flow_order.sql`（`sort_no`，新建的排最后）；`PUT /api/image-flows/order {flow_ids}`（要正好是全部未删除的，不一致 409 `conflict`；只给挪动了的写审计 `reorder`）；全局事件 `image_flows.changed` 经 `Bus.Publish` 发给所有项目的订阅者，web 的流程 store 收到或断线重连时重取；管理面板把手拖动、↑ ↓。截图核对过。
- 遗留：新建和排序同时发生时可能两个 `sort_no` 相同（按建的先后）；自己排完会多取一次列表；改流程时别人改了它不实时提示，保存时照旧 409。

### [x] M26-3 imaging：A3 图纸的自动摆正多看几块（2026-12-10，38d50a2）
- 方向模型现在只看中间 224×224 一块，A3 图纸约一半测不出。试多看几块再合起来判断，用 M21 的真实扫描件（原处读）比：不许多出转错的，测不出的变少才接。
- 结果（205 页 × 4 个方向）：转对 735 → 804、转错 0 → 0、测不出 85 → 16（A3 图纸 37 → 0；剩 1 张空白页和 3 张 1.5 亿像素大蓝图）。
  中间一块把握 ≥ 0.7 照旧；不够时短边缩到 384、512 两档铺 224 的块，跳过空白块，每块四个方向看，≥ 0.8 的块算一票，最多的方向至少 3 票且是其余合计的 3 倍才用。
  参数各放松一档也没转错。识别（imaging/ocr）的摆正同样受益。引擎版本不换（方向记成具体数值，存下的版本重放不变）。
- 耗时：多看几块的页约一成，单核约 0.6 s（A3 图纸 0.77 s、长折页 1.6 s）；平均每页单核 46 → 106 ms。
- 逐字节对照：生成的图全部不变；35 行变了，都是 7 个本来就正的合成样本从测不出变成测出 0°（对照基线已换成新的）。
- 遗留：大蓝图仍测不出（要拿原图分块看，代价大）；余量只在这一批样本上量过，竖排、手写没样本。

## M27 双层 PDF（用户 2026-12-10：导出双层 PDF 时才识别；requirements 5.11"双层 PDF"、5.14；设计 `docs/design-models-ocr.md` 第 6 节）

### [x] M27-1 imaging：识别管线 `imaging/ocr`，实测速度并提速（2026-12-10，082dcfe）
- 设计 6.1、6.2：PP-OCRv6 medium 检测 + medium 识别、方向兜底、去章（调用方给版面检测）、每行四个角和每个字的位置，坐标是存着的图按 EXIF 转正后的全尺寸。
- 模型放 `server/models/`（不提交，README 写来源、revision、SHA-256）。
- 用户觉得"8 秒一页"太慢：先在本机实测，再试提速（检测分辨率、批大小、线程、并行几页、量化等），每种量准确率和耗时，给出推荐。
- 结果（M3 Pro，实测表在设计 6.1）：A4 打字页 4 线程 6.0 秒（原配置 6.6 秒；"8 秒"是机器忙时量的），8 线程 3.9 秒，12 核跑满吞吐 3.4 秒/页；
  用户的 206 页真实件 3 页 × 4 线程吞吐 4.2 秒/页，最慢的 1.5 亿像素图纸约 100 秒。97% 在推理，换 small 识别快一倍多但真错多（A3 一致率 95.8%），默认 medium。
  提速：检测按 A4 比例缩到 1600、大图分块；不用内存池；线程不空转（`infer.SessionOptions.NoSpin`）。官方没有量化的 ONNX。
- API：`ocr.Open(rt, Paths, Options{Threads, Orient, Layout, Memory, MaxPixels, Log})`、`RecognizeFile`、`Recognize`、`Version()`（`pp-ocrv6-medium/1`）、`Memory`/`FileMemory`；
  结果每行 Quad、Text、Score、Bounds（千分位字边界）、Vertical。DB 前后处理挪到 `imaging/internal/textdb`，逐字节核对 1955 行不变。
- 遗留：识别一页估 A4 1.4 GB、A3 2.7 GB，超过 imageapi 默认预算，M27-2 另定；方向兜底只在同一批真实件上调过，真实竖排、手写、繁体、蓝章没样本；大图纸上相邻的尺寸数字有时认成一串；Linux x86 上的速度要在目标机器上测（粗估单核慢 1.3～2 倍）。

### [x] M27-2 server：导出双层 PDF（设计 6.5、6.7；2026-12-10，3bc1ff1）
- 迁移：删掉预留的 `ocr_results` 重建；导出任务对 `pdf_ocr` 逐页取或识别、存结果，写文字层（GlyphLessFont、分段的 ToUnicode），`清单.csv` 加"文字层"列；能力查询加识别；改硬性规则 11（已写进 requirements）。
- 结果：迁移 `0003_ocr_results.sql`（键 sha256 + 识别版本，text / empty / failed，failed 下一次建的导出再认）；`OCR_DET_MODEL_PATH`、`OCR_REC_MODEL_PATH`、`OCR_THREADS` 4、`OCR_CONCURRENCY` 1、`OCR_MEMORY_MB` 4096；
  能力查询加 `ocr`（另给 export 菜单）；识别不可用时建 `pdf_ocr` 回 503 `model_unavailable`；任务加 `progress_stage`（`ocr` / null，只在内存）；后台按页序先认、写 PDF 时等到哪页；
  文字层 render mode 3、Tm/Tz、自生成的空字形字体（Descent 为 0 时 macOS 读不出字，改成 0.8/0.2）、ToUnicode 只列用到的字；降级加载时版本加 `+noorient`、`+noseal`。
- 验证：真模型导出样本和合成页、真实件 4 页，pdftotext 能读、PDFKit 能搜且框对齐（含转 90° 的页），再导出不重认（0.2 秒）。
- 独立审查 9 条已改：识别 panic 不再带倒 server（记识别失败）、补交 / 重新导出沿用双层 PDF、同一任务里刚失败的不重认、页出错时先停识别、去章的内存算进预算、审计显示格式名、能力查询中的按钮状态。
- 遗留：正在认的一页取消、退出时停不下来（库只在批次之间看 ctx），退出超过 8 秒时任务下次启动算一次尝试；只在 poppler、PDFKit 上验证过（Chrome、Adobe 没试）；中英混排时搜到的框略偏；Linux x86 的速度和内存要在目标机器上测。

### [x] M27-3 web：导出里打开"双层 PDF"（2026-12-10，1163b1f）
- 新建导出时能选（服务器不能识别时置灰写原因），进度里"识别文字"。


### [x] M27-4 server：识别结果改成本机磁盘缓存（用户 2026-12-10：重复导出不多，不进数据库，给 500 MB 只留热数据）
- 结果：`0004_drop_ocr_results.sql` 删表；`internal/export/ocr_cache.go`：`TMP_DIR/ocr-cache/<识别版本>/<sha 前两位>/<sha>.json.gz`，一页一个文件，只存有字、没字；
  命中时改修改时间，每次双层 PDF 导出完降到 `OCR_CACHE_MB`（默认 500，0 为不缓存）以下，从最久没用到的删起；写临时文件再改名，坏文件删掉重认，
  开始时有、写到那页时已被删的当场重认；识别失败不存（原因记日志），同一内容同时只认一次照旧（等的人直接用先认的结果）。任务不再读 created_at。
- 验证：单元测试（缓存写法、读回、坏文件、不缓存、按修改时间删到上限）、API 测试加"缓存被删了"一步；完整 server 测试通过；9080 重启后重新验收。
- 实测（开发库里 M27-2 存的）：243 字的页约 2 KB，满页 A4 估 8–10 KB，500 MB 约几万页。
- 补验（2026-12-10）：API 测试加两个导出同时要同一页（只认一次，去掉等待逻辑时测试会失败）；9080 上临时设 `OCR_CACHE_MB=1`、放 12 个 100 KB 的旧文件，
  导出后正好删掉最旧的 2 个，刚用到的 3 页留着、没重认，之后恢复默认配置。独立审查后改：在认的页结果交给 PDF 后不留在内存（几万页的导出会占几百 MB）；
  上限 0 时启动删掉已有缓存；还在写的临时文件不算不删、留下超过 1 小时的删；按磁盘块算大小；存过新的才遍历目录；读缓存时核对 gzip 校验和。
  没改：识别版本当目录名只做了 URL 转义（版本名是内部常量，不来自外部）。
- 遗留：缓存在 server 本机，换机器、清 TMP_DIR 后第一次导出重认；存过新的那次导出完遍历一次缓存目录（几万个文件，毫秒到百毫秒级）。

## M28 图片处理操作栏好懂一些（用户 2026-12-10：右边的功能用不明白；Mockup `doclite-image-panel.html`）

### [x] M28-1 web：操作栏的说明气泡、加上了的按钮变蓝（2026-12-10）
- 结果：`OpsBubble.vue`（挂在 body 上、在操作栏左边、箭头指着按钮）；内容在 `ops-panel-rules.ts`（每个按钮的 what / more / caution，`actionBubble`、`sliderBubble`、
  `flowBubble`、`actionOn`），OpsPanel 管什么时候弹（停 0.3 秒；弹着时换按钮立刻换；离开 80 ms 后收；滚动时收）。置灰的按钮 `pointer-events: none`，
  外面包一层接鼠标，所以做不了的也能弹出原因。去掉了原来的 title 和 `SEAL_TIP`。
- 验证：单元测试（每个按钮都有说明、标签、提醒、做不了的原因、变蓝的规则、流程）；`npm run build`、`npm test`；冒烟脚本 image-edit 加"变蓝、停在按钮上弹出气泡"，
  看了普通按钮、置灰的按钮、滑杆三张截图。


## M29 一键处理（用户 2026-12-11：参考扫描文稿软件，但保留原貌优先、纸色不刷白；默认一键，细调收起来；Mockup `doclite-image-scan.html`）

### [x] M29-1 imaging：一键处理（操作 `doc`）和纸边（`settings.edge`）（2026-12-11）
- 结果：`imageedit/edge.go`：裁好以后纸边外剩下的补成这页纸的颜色（每条边按段取），页边一圈（短边 8%）里不是墨的地方往纸色提亮，
  顺着纸边的黑道、贴边的块提满；墨按"比局部背景暗 28%"认，保住不动；分析在长边 1200 的缩小图上，全是整数。生成时接在书脊阴影后面。
  `imageops`：`doc` 合成时展开成自动摆正、自动纠斜、去装订孔、去书脊阴影、去黑边（裁掉）、纸边，结果合成一条；`versions`：
  处理记录里一键处理是一步，它改到的几种参数算在它上面。
- 验证：单元测试（黑三角补纸色、碳粉道去掉、页边的页码和中间不动、两次一样、深色图和黑白图、合成和记录）；imaging、client、server 的检查；
  真实扫描件 206 页（本机读）：四周还剩明显深色的页 13 → 1，相邻页露出的边照旧裁掉，0044 的黑三角、194/196 的粗黑边、
  成绩单折角、图纸折痕都去掉，纸色不变；一页约 1 秒。
- 遗留："背景保留"滑杆（整页的复印底灰、深浅不匀拉平多少，012 这类）下一步做；不靠文字检测模型（结果要各台电脑一样），很淡的铅笔字
  靠近纸边时可能被提亮一点。

### [x] M29-2 web + client + imaging：操作栏改成一键处理 + 细调，调整裁边（2026-12-11）
- 结果：操作栏（OpsPanel）从上到下：一键处理卡片（`doc`）、左转 / 右转 / 调整裁边、处理流程、细调（默认收起，名字块三列，点一项在下面出说明和调节，
  `ops-panel-rules` 的 `FINE_GROUPS`、`fineRow`、`fineOn`）；"本次操作"列表只在改流程时出现（流程的步骤）。调整裁边：`useOpsEditor.startRecrop`
  取停在裁之前的预览（`imageops_preview` 新加 `beforeCrop`，client `editsvc`），现在的裁剪框（`settings_after.crop`）画上去，`wholeOf` 按
  `full_width × full_height` 换算，"好了"加 `{type: 'crop', whole: true}`（imaging `imageops`：框是裁之前整页上的，替换原来的，可以比原来的大）；
  裁剪框加了四条边中点的把手。网页的操作种类加 `doc`（名字"一键处理"，流程里算校正的一步）。
- 验证：web `npm run build`、`npm test`（新加细调、流程里的一键处理、整页坐标的单元测试）；imaging、client 的检查；冒烟 image-edit 改成细调的点法，
  加一步"一键处理 → 调整裁边 → 完成"（预览带 beforeCrop、记录是 doc、crop 两步、参数里 edge 开着），截图看过。

### [x] M29-3 imaging + web：背景平滑和"背景保留"滑杆（2026-12-11）
- 结果：`settings.flatten`（1～100）：清理里背景白化那一套（按局部纸色归一、小档曲线）的结果染回整页的纸色（`background.page`），和原图
  按强度混合（`flattenMix`；背景白化的结果逐字节不变）；开了背景白化、1 位黑白、纸面暗于 140、亮到纸的 80% 的像素不到一半（照片、夜景）时
  不做。`doc` 带 `flatten`（0～100，不写是 30），展开时多一步背景平滑；照片框按它找；处理记录算在一键处理上。网页：一键处理卡片下面
  "背景保留"滑杆（100 − flatten，松手才改这一行）。
- 验证：单元测试（一边亮一边暗的纸拉平、不刷白、字不变淡、强度 30 在中间、开了白化不做；合成的默认值、0、范围；保留的换算）；imaging、
  client、server、web 的检查；冒烟 image-edit 加"背景保留拖到 50%"（预览带 flatten 50、保存后参数 flatten 50）；真实扫描件 206 页
  （默认 30）没有出错，一页中位数约 0.9 秒；0、30、60、100 四档对比看过：复印底灰、阴影按强度变淡，夜景照片页不动（第一版把它洗白了，加了
  "大半不是纸不做"）。

## M30 修图的正式生成在服务端（用户 2026-12-11："参数在客户端调，实际处理在服务端"；客户端只调参数、看缩小图的预览）

计划：M30-1 单页保存（`POST /api/files/{fid}/edit-ops`，客户端 imageops_save 改调它）→ M30-2 批量存到原位置每页由服务端生成（客户端照旧
排序、暂停 / 继续 / 撤销）→ M30-3 批量另存到项目里的文件夹也挪到服务端 → M30-4 一键处理的"背景保留"改成点之前就能设。以后要关掉客户端也接着跑时，
再把批量的排序和记录挪进服务端的后台任务（同文件夹自动处理）。
本机图片（不在项目里）、批量另存到本机文件夹照旧在客户端。

### [x] M30-1 server + client + web：单页保存在服务端生成（2026-12-11）
- 结果：server `imageflow/edit.go`：`EditByOps` 读当前版本（edit_ops.settings 是合成的起点）和原图（base），图像接口 `Process`（等名额、
  带封面）合成和生成，参数没变不存（200 changed false），否则经 `review.Service.Edit` 存（审核状态、件的标记、日志、事件都同原来）；
  `EditHandler` 注册 `POST /api/files/{fid}/edit-ops`（菜单同保存修图），错误按图像接口的 `HTTPError`；`review.CheckEditable` 先查版本。
  client `imageops_save` 改成发这个接口（结果的写法不变，界面不用改；本机生成、上传的 `save` 删了），进度只发一次 `processing`；
  web 加这个阶段的说法"服务器正在处理"。CLAUDE.md 规则 11、requirements 规则 11 和接口清单、BRIDGE 同步。
- 验证：API 测试 `TestEditOps`（右转出 v2、参数和处理记录是服务端合成的、带封面；在 v2 上再转是 180；没变 200；版本不对 409；ops 不对 400；
  文件不在 404；一键处理带 flatten）；server、client、web 的检查；冒烟 image-edit（保存只发 processing、处理记录对得上）、review 通过。

### [x] M30-2 server + client：批量存到原位置每页由服务端生成（2026-12-11）
- 结果：server `edit-ops` 加 `batch_id`（≤ 64 字符，写进 edit_ops.batch_id 和日志）和响应里的 `results`；client 批量执行器（editbatch）存到原位置的页
  不再取原图、本机生成、上传，改发 `edit-ops`（不是 current 的页去掉带【手动】的操作；发之前服务器地址换了就暂停），按响应记 done / unchanged /
  changed（409 先认这一批自己的）/ deleted / too_large / unsupported、`unavailable`；暂停、继续、撤销、记录、关掉客户端再开照旧。原来存到原位置的
  `deliverEdit` 删了。存成新文件、写到本机的去向不变（M30-3）。
- 验证：API 测试 `TestEditOps` 加 batch_id、results；client 批量测试的假 server 加 `edit-ops`（真的引擎从原图生成），原位置的各种结果、撤销、重启、
  暂停都过（连跑 3 次）；客户端检测（印章测不了、照片框缓存）、取原图失败的测试改用存成新文件的去向；集成测试连真 server（冒烟环境）四种去向都过；
  完整 server 测试、冒烟 image-edit、review 通过。

### [x] M30-3 server + client：批量存成新文件由服务端生成（2026-12-11）
- 结果：server `imageflow/tofolder.go`：`POST /api/folders/{id}/files:from-ops`（菜单同上传）读来源当前版本和原图、合成生成，没有有效操作时原样用
  当前版本的文件和封面，文件名换成输出格式的扩展名，经 `file.Service.Ingest` 放进文件夹（查重、同名同内容已在都同上传）。client 批量执行器项目里的页
  存成新文件改发它（仍按来源顺序一页一页，uploadTurn；发之前服务器换了就暂停）；项目里的页不再在本机取原图、生成（`copyCurrent`、`fetchOriginal`
  删了），客户端只给本机图片生成。
- 验证：API 测试 `TestToFolder`（右转存成新文件、来源不动；再发 200；没有有效操作原样拷贝 → 409 duplicate_content；来源不在 404）；路由表加一行；
  client 批量测试的假 server 加 `files:from-ops`（真引擎生成，按 folderRules 回），存成新文件的各种结果、原样拷贝都过；只测客户端检测的两个测试
  （项目页的照片框缓存、取原图失败）删掉或只留本机图片的部分；集成测试连真 server 四种去向都过；完整 server 测试、冒烟 image-edit、review 通过。

### [x] M30-4 web："背景保留"点一键处理之前就能设（2026-12-11）
- 结果：滑杆一直显示在一键处理卡片下面；点一键处理时发 `{type: 'doc', flatten: 100 − 背景保留}`；记住上次设的（localStorage `doclite.image.docKeep`，
  换页、下次打开照旧）；已经加上了时松手才改那一行，显示跟着那一行的值。
- 验证：`npm run build`、`npm test`；冒烟 image-edit 改成"先拖到 50% 再点一键处理"（预览带 flatten 50、保存后参数 flatten 50），截图看过（没点之前就显示 70%）。

## M31 所有图像处理都在服务端（用户 2026-12-11：客户端只显示、调参数、框选；服务端用更好的硬件和模型）

计划：M31-1 一键处理能单独关掉几步、报告每一步做了什么 → M31-2 服务端"应用"（处理一次、返回结果图，不存；项目里的页按 id，本机图片随请求传图，
直接二进制，不做临时文件）→ M31-3 客户端的预览、保存、本机图片的批量都改调服务端，去掉客户端的图像处理 → M31-4 界面：一键处理的清单（每步做了什么、
能单独关）、背景保留四档、改参数手动"应用"、左右对比、细调回到按钮 + 处理列表。

### [x] M31-1 imaging：一键处理能单独关掉几步、报告每一步做了什么（2026-12-11）
- 结果：`doc` 加 `skip`（orient、deskew、holes、spine、crop、edge 里的，不重复），展开时去掉；`Result.Parts`（一键处理做的每一步的名字、结果、值，按先后）。
- 验证：单元测试（关掉纠斜、裁边、背景平滑后参数和 parts；不关时七步；skip 的校验）；imaging、client、server 的检查。

### [x] M31-2 server："应用"在服务端（2026-12-11）
- 结果：`imageapi/preview.go`：`Service.Preview`（缩小图上合成、生成预览、编 JPEG，结果同客户端原来的 OpsPreview，不存）；`POST /api/imaging/preview`
  （本机图片：settings?、ops、before_crop?、image，图随请求传）；imageflow `POST /api/files/{fid}/preview-ops {ops, before_crop}`（项目里的页：读当前版本
  和原图）。响应都是 multipart/mixed（JSON、JPEG；同处理接口，`writeMixed` 抽出来共用）。服务端不缓存、不存临时文件，要处理什么就处理什么。
- 验证：API 测试 `TestPreviewOps`（项目页右转的预览、版本不变；一键处理带 parts、before_crop 有整页尺寸；ops 不对 400；本机图片随请求传）；路由表加两行。

### [x] M31-3 client：预览、看版本、本机图片的批量都改调服务端，客户端去掉图像处理和模型（2026-12-11）
- 结果：`imageops_preview` → 服务端（项目页 `preview-ops`，本机图片 `/api/imaging/preview` 随请求传图）；`imageedit_preview` 只看某个版本本来的样子
  （服务端 `preview-ops` 加 `snapshot_id`）；本机图片的批量每页发 `/api/imaging/process` 拿回全尺寸图，写本机或（本机生成封面后）上传；
  `imageops_models` 问服务端能力（`edit_models`）。删掉：客户端的缩小图缓存和本机合成（editsvc）、`internal/detectcache`、layoutdetect 的检测部分
  （只剩能力查询）、editenv 的模型、`--smoke` 的 models 一步；客户端不再链接 `imaging/docmodel`、`imaging/infer`（不带推理库和模型）。
  serverapi 加 `PostMixed`（读 multipart/mixed 响应）。
- 验证：client 全部单元测试（批量：本机图片经假服务端的处理接口、服务端出错失败；预览：假服务端收到图和 ops、预览图经取图地址给页面）；
  API 测试 `TestPreviewOps` 加看版本。

### [x] M31-4 web：一键处理的清单、背景保留四档、手动应用、对比，细调回到按钮 + 处理列表（2026-12-11，Mockup doclite-image-oneclick.html）
- 结果：
  - 一键处理：没加时是大按钮 + 背景保留（原样 / 轻 / 中 / 重 = 100 / 70 / 40 / 10，加滑杆，点之前就能设）；加上了展开成清单（摆正、纠斜、裁边、
    纸边外补纸色和页边清理、去装订孔、去书脊阴影），每一步写这次做了什么（结果的 parts：转了几度、裁掉上下左右几 mm、没有……），各有开关
    （`skip`），裁边一行有"调整"（调整裁边）；"去掉"去掉一键处理。
  - 改参数手动应用（useOpsEditor 的 pending / apply / discard）：开关、档位、滑杆、改一行、删一行、撤销重做、全部还原都只记下，底部"改了 n 处，
    还没应用 [放弃] [应用]"、图上提示；"应用"或回车才取预览，"放弃"回到上次应用的。点按钮加一步、流程、框选"好了"、打开、换页照旧马上算。
    有没应用的改动时不能进框选（提示先应用）。
  - 对比：画布左上角"处理后 / 对比"，对比时处理前的图盖在左边，拖中间的竖线；按住空格照旧看原图。打开时的样子取成 Blob 地址留在页面里
    （壳只留最近 4 张预览图）。
  - 细调：回到几组按钮 + 滑杆，下面是按先后的处理列表（一键处理是一行"见上面"）；去掉了 M29-2 的"点一项在下面调"。
- 验证：web build、单元测试（规则：skip 的先后、裁掉几 mm、每一步的字；编辑器：只记不算、应用才算、放弃回到上次应用的）；
  冒烟 image-edit（加：关掉纠斜只记不算、应用带 skip、对比）、review；客户端连真 server 的集成测试。


## M32 M26–M31 新代码的审查和修正（用户 2026-12-11：命名、复杂度、臃肿、设计合理性）

四个模块各一份独立审查（只读），真问题都直接修了；逐条记录在各提交说明里。检查：imaging、server（含全部 API 测试）、client、web（1005 个）全过；冒烟 5 条全过；客户端连真 server 的集成测试过。

### [x] M32-1 imaging（2026-12-11）
- bug：纸边的权重 32 位溢出（紧挨补色区的一格没提亮，细线）；一键处理只剩一步时结果没合并成一条；`skip` 写 `flatten` 以前悄悄忽略，现在 `invalid_ops`。
- 去掉 Windows 的推理库（客户端 M31 起不链接 infer）、ocr 没人用的选项和计时；`internal/textdb` 改名 `textdet`；共用：`raster.EachBlob`（纸边的连通块）、`raster.FitLongEdge`、`raster.OrientSure`（方向模型的把握门槛只一份）、`textdet.Window`/`OrderCorners`、`internal/modelfile`（读模型文件）；一键处理的几步一张表（versions 也从它推）。
- 逐字节比对（3b6f07b 和修后，约 6300 条）：只有纸边那几组图（溢出修正）、只剩一步的 doc 的 results、两种报错不同。
### [x] M32-2 server（2026-12-11）
- 编辑三条路（edit-ops、files:from-ops、文件夹自动处理）合用 `imageflow.Editor` 的 `loadSource`/`receiveProcessed`，交互接口不再挂在 `Auto` 上；原图快照行不在一律 500；"没变化"都用 `imageedit.Same`。
- 接口：from-ops 请求去掉 `file_name`（服务端自己取名），响应 `copied` → `changed`（意思反过来）；edit-ops 响应去掉 `image`、`cover`（看 `version`）；`/api/imaging/process`、`/api/imaging/preview`、`preview-ops` 等着占名额（最多 5 分钟），不再立刻 503。
- 导出的 OCR：取页、核对共用 `bundle.FetchPage`，`OCRService`、缓存不再写没人读的字段；`httpx.CodeModelUnavailable` 一份。
- 迁移 0003（建 ocr_results）+ 0004（删掉）合起来等于什么都没做，**没合并**（要改开发库的迁移记录，等用户定）。
### [x] M32-3 client（2026-12-11）
- bug：本机图片的批量换服务器后永远暂停（继续时换到现在的服务器；没配置服务器开不了批）。
- 删了 M31 留下的：`layoutdetect`（能力查询挪进 `editsvc/models.go`）、`editenv`（剩下的内存预算改名 `internal/sysmem`）、`serverapi/edit.go`、批量里没人用的字段和原因 `source_unavailable`；本机图片选的时候不再按客户端内存判太大。
- 本机图片边读边发（`serverapi.PostFileMixed`），响应的 multipart/mixed 直接从响应体读，超上限明确报错；批量三种请求共用一套、一个时限（10 分钟）；预览结果原样转发服务端的 JSON。
- 桥：`imageops_save` 的结果只剩 `{changed, result, error}`；`imageops_preview` 的 `fresh` 不再有。
### [x] M32-4 web（2026-12-11）
- 待应用：记"上次应用的"一份，`pending` 按和它比的差别数（改回去就不算）；算预览时又改的不会被悄悄应用；转圈只在真的在算时。有没应用的改动时 完成、保存…/批量、存为流程 不能点（Ctrl/⌘+S 提示"还有没应用的改动，先应用或放弃"）。
- 对比：改了几何（裁、转、纠斜、一键处理）时原图和处理后并排，没改时照旧拖分隔线。调整裁边再调是替换不是加一行；流程编辑时一键处理的卡片能调；Enter 在按钮、开关、滑杆上不应用。
- 拆出 `DocCard.vue`、`useDragReorder`（处理列表和流程管理共用）、`useHoverBubble`；开关用 `ui/switch`；背景保留存 `doclite.image.doc-keep`（旧的不迁）；导出页 OCR 的规则挪进 `new-export-rules.ts`、格式白名单一份；流程里关掉几步的一键处理写出关掉了哪几步。
### [x] M32-5 本机图片也能用印章增强（2026-12-11）
- M31 起本机图片也送服务端，服务端预览、生成时本来就找章；去掉界面上"本机图片不连服务器找印章"的限制，BRIDGE、requirements 里过时的本机处理说法改了。
### [x] M32-6 迁移合成一个（2026-12-11，用户：还在开发阶段，合起来）
- 0002（处理流程的 `sort_no`）、0003 + 0004（`ocr_results` 建了又删）合进 `0001_init.sql`，0001 预留的 `ocr_results` 也去掉（27 张表）。
- 核对：本机测试库里按原来 4 个文件执行和只执行新的一个，`pg_dump` 的表结构一样、初始数据只差随机的 id 和时间；开发库 `doclite_dev` 的实际结构（列、约束、索引、扩展、预置流程）和新文件一样。
- 开发库的 `schema_migrations` 改成只有 `0001_init`（新的校验和）；原来 4 行备份在 scratchpad `m32-6/dev_schema_migrations.backup`。9080 要用新代码启动（旧代码会报"不认识的迁移"之外的校验和不一致）。


## M33 图片处理的操作栏重排（用户 2026-12-11："功能 / 流程没问题，UI/UX 鸡肋"；requirements 5.12"编辑器"的"操作栏（M33 起）"；Mockup `doclite-project/doclite-image-panel-slim.html`）

只改 web（编辑器和 /image 共用的操作栏、useOpsEditor 的应用方式），不改桥、接口、引擎。

### [x] M33-1 web：这页做了的清单、工具板、改了马上算、一键处理只露裁边和背景保留（2026-12-11）
- 没处理时：一键处理大按钮、流程（"管理"）和流程按钮、"+ 单项处理"；处理过后："这页做了"清单（按执行先后，参数在各自那一行），"+ 添加处理"弹出工具板（左边，三组按钮 + 有操作时的流程，微调角度、亮度对比度是其中的项）。
- 一键处理那一行："裁边 [调整]"、"背景保留"滑杆；做了哪几步在气泡里；界面不再改 `skip`。
- 改了马上算：去掉 pending / apply / discard、底部的应用条、回车应用、"先应用"的拦截（保存、批量、存为流程、进框选）；滑杆松手算；连着改只算最后一次；正在算时图上"处理中"、那一行转圈。
- 说明全进气泡：提醒是橙色小点，"这一页没有"是灰的名字，做不了是灰按钮 + 气泡原因；× 悬停或聚焦才出现。
- 底部：保存后果一行（ⓘ）、全部还原 · 存为流程 · 历史版本。
- 验证：web build、单元测试（编辑器：改了马上算、连着改只算最后一次、撤销重做马上算；面板规则）；冒烟 image-edit 跟着改（总控合并后跑）。
- 结果（80aa3cb、c0866ef）：新组件 `OpsRow`（清单的一项，一键处理也是它）、`OpsTools`（"+ 单项处理 / 添加处理"和工具板，reka Popover，在操作栏左边）、`FlowButtons`、`SliderLine`（拖时只改显示，松手提交）；删掉 `DocCard`、`edit-texts`；OpsPanel 736 → 约 420 行。
  useOpsEditor 去掉 `applied`、`pending`、`pendingCount`、`apply`、`discard`、`sliderSession`、回车应用和 ops-rules 的 `diffCount`；每次改动 `commit(next, rowKey)` 后马上取预览（连着改只算最后一次）；`changing` 是正在算的那一行（行上转圈），图上方"处理中"；进框选先等这一串算完；`removeRows`、`setPageScope`、`startEraseEdit`。保存、批量、存为流程不再要求先应用（服务端按操作列表生成，不依赖预览）。
- 和设计稿不同的（子任务定的）：滑杆两头的 − / + 去掉，微调角度用键盘 ← → 每次 0.1°；整页的亮度、对比度在数据里还是两行，界面上并成一项"亮度对比度"（删一起删，"只框一块"并成框选的一行）；擦除行的"改范围"改原来的框（以前另加一行）；去底色、黑白、印章增强行上的照片框、章框个数挪进气泡，改框用工具板的"照片框…""章框…"；工具板里加上了的变蓝、还能点（同以前）。
- 验证：web build、单元测试（1007 个）；冒烟 5 条全过（image-edit 加了没处理时、工具板的截图），截图看过；web 产物包重打、client/bin/Doclite 重编。
- 遗留：键盘一下下调滑杆每下都是一步撤销、一次预览（中间的会被合掉）。
- 发版前要补的验证（用户 2026-12-11：等真正发版时再做截图测试）：/image 页（换页、批量保存）、改流程（拖动排先后）、框选（只框一块、改范围）、历史版本、亮度对比度合成一项、擦除改范围、键盘调角度的截图；客户端连真 server 的集成测试。
