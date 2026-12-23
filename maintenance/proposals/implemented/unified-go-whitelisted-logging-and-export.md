# 提案：统一 Go 前两层白名单结构化日志、全链路关联埋点与双端受控导出

状态：已实现（实现提交 `a42fb7c94086a9cacf794eecdc205df11f632aef`，`2026-12-23`）。
验证记录：[unified-go-whitelisted-logging-and-export.md](../../verification/unified-go-whitelisted-logging-and-export.md)。
基线提交：`e90e7bb9144149b0665dcbcda61eca479c95193c`（分支 `master`，`2026-12-23`）。
适用范围：`device-mcp` 与 `device-service`（含 `httpapi`、`engine`、`android`）的白名单结构化事件日志、跨进程与跨层请求关联、有界轮转落盘、主机脚本一键拉取与控制 App 一键导出；不涉及 Android Java 侧原有日志实现改造。
影响范围：`internal/eventlog`、`cmd/device-service`、`cmd/device-mcp`、`internal/mcp`、`internal/client`、`internal/httpapi`、`internal/engine`、`internal/android`、`scripts/export-logs.ps1`、`scripts/log-export`、`android-control/app/src/main/java/com/mobileuse/vnext/`（仅 `SelfDeployPolicy.java`、`SelfDeploySupervisor.java`、`MainActivity.java`、`ControlBridge.java` 与新增纯 Java `LogBundleExporter.java`）、`android-control/web/src/`（仅 `RuntimeSheet.tsx`、`bridge/types.ts`、`bridge/mock.ts` 及单测）、`release/versions.json` 及受影响 `docs/`。
契约（`/api/*` 字段与 `contract_version`）：不改变现有 `/api/*` 14 工具请求/响应字段、14 个 MCP 工具目录与共同普通契约 `contract_version`（保持 `"62"`）；新增可选追踪请求头 `X-Mobile-Use-Request`（静默向后兼容）与独立维护导出端点 `POST /maintenance/logs/export`（独立头 `X-Mobile-Use-Logs-Version: 1`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`internal/eventlog/log.go`、`cmd/device-service/main.go`、`cmd/device-mcp/main.go`、`internal/mcp/server.go`、`internal/mcp/http.go`、`internal/httpapi/server.go`、`internal/client/client.go`、`internal/engine/operations.go`、`internal/engine/control.go`、`internal/engine/read_queue.go`、`internal/android/device.go`、`android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java`、`MainActivity.java`）。

---

## 0. 摘要

当前 `device-service` 与 `device-mcp` 的基础白名单日志在正式手机 APK 运行时全部写入 `stderr` 并被控制 App 监督器重定向到 `/dev/null`，同时两层格式与实现分裂、跨进程缺少关联主键、HTTP 与引擎主干路口大量空白、且存在字段被白名单静默吞掉的漂移问题。本提案收窄手术范围至 Go 前两层：统一改用 `internal/eventlog` 输出单行 JSONL 并通过新增 `-log-file` 参数由各进程独立执行有界轮转落盘；引入 `request_id` + `operation_id` + `origin` + `observation_id` 四级关联主键并补齐 6 大关键路口埋点与白名单静态守卫；新增常驻只读 `POST /maintenance/logs/export`（配主机 PowerShell 拉取脚本）与控制 App「运行详情 · 导出日志」双端 ZIP 导出。本提案严格守住日志白名单与 STOP 不等待硬约束，不记录任何明文正文/树/截图/凭据，也不改造 Java 侧 `DiagnosticLog`/`SelfDeployLog`。

---

## 1. 问题

### 1.1 现象与代价

1. **实机运行时 Go 侧日志 100% 丢失**：正式 APK 托管启动 `device-service` 与 `device-mcp` 时，两进程的所有运行日志（包括耗时、重验 tier、settle 采样、视觉变化快轨、滚动评估、清理确认与 MCP 工具调用）全部落入 `/dev/null`。例如 `0.85.0` 实机验证记录明确因该原因无法采集 `observation.visual_sample` 日志。
2. **前两层日志分裂且无法串联**：`device-mcp` 使用 Go `slog.TextHandler` 且未记录 `operation_id`，`device-service` 使用自定义 `kv` 文本且 `internal/android` 底层事件无调用归属；面对并发只读队列、宿主取消触发自动 `end`、或 `device_busy`/`delivery_unavailable` 故障时，无法按单次请求或操作还原完整因果链。
3. **主干生命周期大量盲区**：`httpapi` 注入了 `eventlog.Logger` 但一次未调用；`start`/`observe`/`snap`/`gesture`/`app`/`read_queue`/非 `client_end` 撤权/STOP 受理均无统一事件，导致许多 401/403/409/422/503 拒单与会话意外结束在日志中毫无踪迹。
4. **白名单存在静默丢字段漂移**：调用点传入未登记键时被静默忽略，当前已有两处真实字段被吞，另有 17 个已声明白名单键从未启用。
5. **非 root 手机无导出通路**：即便后续落盘至 App 私有目录 `files/self-deploy/logs/`，非 root 设备无法经 `adb shell` 读取，缺乏受控的主机拉取和手机导出能力。

### 1.2 证据链

| 事实 | 基线位置 | 含义 |
| --- | --- | --- |
| `device-service` 将 `eventlog` 写向 `stderr`，部分提前退出分支未调用 `logger.Close()` | `cmd/device-service/main.go:95,114-116,157-159` | 进程自身无文件落盘与轮转能力，提前失败退出可能丢尾部日志 |
| `device-mcp` 将 `slog.TextHandler` 写向 `stderr`，无统一退出排空 | `cmd/device-mcp/main.go:80,83-187` | 与 `device-service` 格式、白名单机制完全分离 |
| App 监督器拉起双 Go 进程时丢弃 `stderr` | `android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java:476-482` | 避免 App 被 SIGKILL 后写管道 EPIPE，但导致手机运行时全部 Go 日志丢入 `/dev/null`（旁注误称 Go 自行写盘） |
| `internal/mcp` 仅记单行 `mcp.tool`，缺 `operation_id`/取消轨迹，且取消补发 `end` 使用新 `Background` | `internal/mcp/server.go:49,128-149,272-281` | MCP 侧无法与 `device-service` 的 `P...` 精确关联，宿主取消自动补发 `P_end` 无迹可寻且未带原请求关联 |
| `internal/mcp/http.go` 未注入日志器 | `internal/mcp/http.go:34-38,63-151` | 401/403/400/413 拒单与 2025 legacy 会话生命周期完全无日志 |
| `internal/httpapi` 持有 `s.log` 但全包 0 次调用 | `internal/httpapi/server.go:47,56` | 所有 `/api/*` 请求、认证/契约/解码拒单及 `deliveryLimiter` 503 拒单均无日志 |
| 引擎 `acquireWorkBudget` 从 `context.Background()` 构造 `work.Ctx`，且 `registerOperationLocked`/`finishOperationLocked` 与 `EndWithOptions`/`Keepalive`/`Notify` 未传 `ctx` | `internal/engine/operations.go:57,235,329,386`、`internal/engine/engine.go:660-758`、`internal/httpapi/server.go:363,398,433` | 若不专门把 `request_id` 拷贝入 `operationState` 与新 `work.Ctx`，进入工作协程后关联即断裂 |
| 会话撤权仅 `end.go` 记了 `session.end` (`client_end`) | `internal/engine/end.go:191`、`internal/engine/engine.go:1182`、`internal/engine/control.go:653` | `user_stop`/`lease_expired`/`display_lost`/`device_unavailable`/`app_restarted` 撤权与 STOP 受理无统一日志 |
| 核心调度/队列/设备代次/多工具文件 0 埋点 | `internal/engine/read_queue.go`、`device_connection.go`、`start.go`、`observe.go`、`snap.go`、`gesture.go`、`openapp.go`、`app.go`、`keepalive.go` | 只读队列超时/满队、Shizuku 代次断连、全操作结案缺少主干骨架 |
| `internal/android` 底层事件缺操作归属且缺探测/抓图/桥失败埋点 | `internal/android/device.go:114,290,326,751`、`shizuku.go:514`、`launch.go:69`、`artifact.go:91,96` | `android.capture.done` 看不出是否回退 `legacy_rpc` 与 XML 大小，且不知道属于哪个 `P` |
| 两处调用点传入未登记键被白名单静默丢弃 | `cmd/device-service/main.go:198`（`"ready"`）、`internal/engine/app_transfer.go:821`（`"task_id"`）、`internal/eventlog/log.go:70-122` | 缺乏静态守卫导致日志字段静默丢失，另有 17 个已声明白名单键从未被生产代码引用 |
| 25 个 Go 测试文件引用 `eventlog`（多处断言旧 `kv` 子串），另有 9 个 MCP 测试文件引用 `slog` | `internal/eventlog/log_test.go`、`internal/engine/baseline_pool_test.go:473`、`internal/mcp/result_parity_test.go:601-616`、`cmd/device-mcp/main_test.go:131-140` 等 | 切换 JSONL 与统一 `eventlog` 时须同步迁移这 34 个既有测试文件 |
| 现有私有配置文件使用严格封闭 JSON 解码 | `cmd/device-service/config.go:60`、`cmd/device-mcp/config.go:36`、`SelfDeployConfigDocument.java:50-70` | 通过可选命令行参数 `-log-file` 传递日志路径，可避免改动既有 `config.json`/`mcp-config.json` Schema 及升级迁移风险 |
| `MainActivity.onStart()` 无条件调用 `ensureBackgroundStart(false)`，且 `PrimaryDisplayUi.open` 附加 `FLAG_ACTIVITY_NEW_TASK` | `android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java:149-157`、`PrimaryDisplayUi.java:24-27` | 手机导出须用原生 `startActivityForResult(..., PrimaryDisplayUi.options())`，且“关闭后台”态导出返回时须保护不误拉起后台 |

### 1.3 为什么直觉会出错

1. **把子进程 `stderr` 改成管道让 Java 线程代收并写盘**：这正是 `SelfDeploySupervisor.java:478` 刻意规避的陷阱——控制 App 被系统强杀（SIGKILL）后读端立即关闭，Go 进程在走完 stdin EOF 优雅退出前若写入 `stderr` 可能触发 EPIPE/SIGPIPE；由 Go 进程自行打开文件异步写盘才能彻底解耦进程生命周期。
2. **往 `config.json` / `mcp-config.json` 增加新配置字段**：两份私有配置均启用严格未知字段拒绝，旧设备覆盖安装会保留原有文件，改配置 Schema 会引入事务迁移和回滚复杂度；使用可选命令行 flag `-log-file` 零侵入且天然兼容测试与独立运行。
3. **让 `work.Ctx` 直接继承 HTTP 请求 `ctx` 来传递 `request_id`**：这会破坏普通工作“HTTP 断连不误取消已受理设备操作”的核心语义；必须继续从 `context.Background()` 派生 `work.Ctx`，只把不可变值 `TraceContext.RequestID` 复制过来。
4. **先算文件哈希再打包 ZIP，或通配打包整个 `logs/` 目录**：正在写入的活动日志文件可能在“算哈希 → 读文件”之间增长导致 TOCTOU 校验失败；通配打包则可能误带临时文件、符号链接或不属于前两层的其他文件。必须按固定白名单文件名校验普通文件（防 symlink TOCTOU）后流式写入 ZIP、对实际写入字节同步算 SHA-256，并在流末尾写入 `manifest.json`。
5. **在 `deliveryLimiter.tryReserve` 内记录 `http.delivery.rejected`**：`read_queue` 等待期间会反复重试 `tryReserve` 直到槽位空出，在底层打点会产生大量误报；必须只在真正向调用方返回 `503 delivery_unavailable` 的入口打点。
6. **在 `Close()` 时无锁 `close(ch)`，或在调用方并发 `seq.Add(1)` 后无序入队**：残留的旧 `work`/后台 `cleanup` 协程会触发 `send on closed channel` panic，并发取号会导致文件内 `seq` 乱序。发送与关闭须由极短内存互斥 `sendMu` 序列化，`seq` 仅由单写协程顺序分配，底层文件句柄仅由单写协程拥有和关闭。
7. **把 `/v1/control/sync` 每次心跳全量打 `INFO`**：控制心跳在预览开启时达 4Hz（250ms），逐拍记日志会迅速冲刷 6 MiB 有效排查窗口；正常控制同步必须静默，只在状态跳变、命令交付或非 200 异常时记录。

---

## 2. 目标与非目标

### 目标

1. **统一实现与格式**：`device-service` 与 `device-mcp` 共同使用 `internal/eventlog`，统一输出单行 **JSONL**（`schema_version: 1`），共享单一白名单表、UTF-8 安全截断、无竞态有界异步队列与丢弃自检。
2. **实机稳定落盘与轮转**：双进程支持可选 `-log-file <abs_path>`，在手机控制 App 托管时自动落盘至 `files/self-deploy/logs/service.log`（`2 MiB × 3`，上限 `6 MiB`）与 `files/self-deploy/logs/mcp.log`（`1 MiB × 2`，上限 `2 MiB`），权限 `0600`，写盘失败降级不阻塞业务与 STOP。
3. **四级主键全链路串联**：通过 `request_id`（可选头 `X-Mobile-Use-Request`）+ `operation_id`（`P...`）+ `origin`（会话来源）+ `observation_id`（`O...`）及 `context.Context` 值拷贝透传（绝不继承请求取消），把 `MCP → HTTP → Engine → Android` 串成可按单次调用过滤的完整轨迹。
4. **关键路口全覆盖与防漂移守卫**：补齐 6 大域主干与薄弱路口埋点；修复现存白名单丢字段 bug；新增 AST 静态守卫测试杜绝未登记键与僵尸键漂移。
5. **双端一致的 ZIP 导出**：提供常驻只读 `POST /maintenance/logs/export`（配主机 `scripts/export-logs.ps1` + `scripts/log-export`）与控制 App「运行详情 · 导出日志」，输出同一规范的 `.zip`（含双端对齐的 `manifest.json` 与固定 5 文件白名单，可校验完整性）。

### 非目标

1. 不放宽日志白名单红线：树、差异、节点 ref、坐标、文本内容、输入正文、命令正文与输出、截图、`notify` 消息正文、凭据令牌、原始异常字符串均不得进入本日志系统（更深入的开发者详录留待后续独立提案）。
2. 不改造 Android Java 侧原有日志实现（`DiagnosticLog.java`、`SelfDeployLog.java`）及 Shizuku 远端 UserService 日志；不将 `diagnostics.log` / `supervisor.log` 纳入本次导出包（仅收前两层 Go 日志）。
3. 不修改现有 `/api/*` 14 个工具的请求/响应 JSON 字段、错误码语义、14 个 MCP 工具目录 Schema/描述/指令及共同 `contract_version`（`"62"`）。
4. 不修改 `POST /api/diagnose` 响应结构或 `maintenance/evidence` 既有端点。
5. 不在 `RuntimeSheet` 之外新增日志浏览器页面、不改动「复制摘要」文案、不增加新的 Android 危险权限、不修改上游 MCP Go SDK。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | Go 日志继续写 `stderr` 并被 App 丢弃至 `/dev/null` | 零代码改动 | 实机零 Go 日志，排障只能靠调用方口头转述，既有白名单丢字段缺陷继续存在 |
| R2 仅修落盘，保留两套格式与现状埋点 | 给 Go 进程加 `-log-file`，不统一 JSONL、不补主干路口、不加导出 | 改动较小 | `service`/`mcp` 仍格式分裂且无法按 `request_id`/`operation_id` 关联；HTTP/排队/会话撤权仍空白；非 root 手机依然拿不到文件 |
| R3 本提案（前两层统一 JSONL + 全链路关联与关键路口 + 双端 ZIP 导出） | 统一 `eventlog` JSONL 与有界轮转，四级主键串联，补齐 6 大域路口与 AST 守卫，新增主机拉取与 App 导出 | 需同步更新 34 个既有测试文件，新增导出端点与 App 最小按钮 | 写入极端慢时有界队列丢弃部分日志（通过 `eventlog.dropped` 累计与增量显式暴露）；活动写入期导出末行可能不完整（`live_snapshot: true` 显式标注） |
| R4 同步重构全仓 4 套日志（含 Java 与开发者明文录制） | 一并改造 `DiagnosticLog`/`SelfDeployLog` 并引入含树/明文的开发者录制 | 手术面过大、触及硬约束第 10 条边界评审、风险叠加 | 周期长、引入隐私红线争议，拖慢基础日志基础设施落地 |

**选择理由**：选定 **R3**。R1 与 R2 无法解决实机可观测性断链与跨层串联核心痛点；R4 超出本次聚焦范围，先通过 R3 把前两层基础白名单日志做成干净整洁的样板，后续如需开发者详录或 Java 侧收敛，均可直接复用同一 JSONL 与导出归档规范。

---

## 4. 判据

1. **统一单行 JSONL 规范**：`device-service` 与 `device-mcp` 输出的每一行必须是单个合法 UTF-8 JSON 对象（以 `\n` 结尾、无内部原始换行），必含固定保留头 `schema_version`（恒为 `1`）、`time`（UTC RFC3339Nano）、`level`（`DEBUG`/`INFO`/`WARN`/`ERROR`）、`component`（`service`/`mcp`）、`seq`（由单写协程从 `1` 起**严格递增**分配的 `uint64`，覆盖所有正常事件与 `eventlog.dropped`，绝不乱序或倒退）、`event`（经 `sanitize` 的事件名），及可选 `instance_id`（非空时输出）。业务字段全部平铺于顶层，禁止覆盖上述 7 个保留键。
2. **白名单与内容红线（硬门禁）**：
   - 所有业务字段名必须命中 `internal/eventlog` 的单一 `allowedKeys` 表；未入表字段一律丢弃且递增 `RejectedKeys()` 计数。
   - 字符串值按 UTF-8 码点边界截断至最多 `128` 字节（绝不切断多字节字符）；支持类型限定为 `string`/`bool`/`int`/`int64`/`uint64`/`frameRate`（非有限 `NaN`/`Inf` 编码为 `"?"`）/`time.Duration`（毫秒整数），其余未知类型安全编码为 `"?"`。
   - 树、差异、节点 ref、坐标、文本内容、输入正文、命令正文/输出、截图、消息正文、凭据令牌、原始异常字符串均不得入志（含全仓 AST 静态守卫与反向白名单测试双重约束）。
3. **无竞态关闭、非阻塞与 STOP 不等待**：
   - 业务字段编码在锁外执行；入队与关闭通过极短内存锁 `sendMu` 协调，保证并发调用与 `Close()` 永不触发 `send on closed channel` panic，且入队永远非阻塞（容量 `1024`，满则丢弃并递增 `Lost()`）。
   - 底层文件句柄仅由单写协程独占打开、轮转与 `defer` 关闭；`Close()` 最多等待 `200ms` 排空，超时即返回绝不触碰文件句柄，绝不阻塞主链路或 STOP。
4. **有界轮转与容错**：
   - `-log-file` 必须为干净绝对路径且无 NUL 字节，否则进程启动前以退出码 `2` 拒绝。
   - 轮转上限：`service.log` 单份 `2 MiB`、保留 `2` 份备份（`.1`/`.2`，总计 `≤ 6 MiB`）；`mcp.log` 单份 `1 MiB`、保留 `1` 份备份（`.1`，总计 `≤ 2 MiB`）；文件权限 `0600`、目录 `0700`。
   - 运行期写盘失败不得导致进程崩溃或阻塞业务，递增 `WriteErrors()` 并在 `5s` 退避后重试重开。
5. **关联主键透明兼容与取消隔离**：
   - `X-Mobile-Use-Request` 接受正则 `^[A-Za-z0-9_-]{1,64}$`；合法则透传为 `request_id`，缺失或非法时由 `httpapi` 静默生成 `R` + 12 位小写 hex，**绝不拒绝合法业务请求**。
   - 凡经 `device-mcp` 发起的请求，其 `mcp.tool`（含取消补发 `end` 触发的服务端 `end` 调用）与 `device-service` 侧 `http.request`、`op.finished`（11 个操作工具）及同工作 `ctx` 下的 `android.*` 事件必须共享同一 `request_id`（有 `P` 的工具同时共享同一 `operation_id`）。
   - 引擎 `acquireWorkBudget` 仅从请求 `ctx` 复制 `TraceContext.RequestID` 到新的 `context.Background()`，绝不继承请求取消信号。
6. **双端导出完整性与隔离**：
   - 导出 ZIP 仅按固定 5 文件白名单收集（`service.log`、`service.log.1`、`service.log.2`、`mcp.log`、`mcp.log.1`），通过 `Lstat` + `Open` + `SameFile`（Java 侧 `LinkOption.NOFOLLOW_LINKS`）拒绝符号链接与非常规文件；单文件读取硬上限 `maxFileBytes + 256 KiB`，全包未压缩读取硬上限 `10 MiB`。
   - 每个写入 ZIP 的日志成员在流式复制时同步计算 SHA-256 与精确字节数，随后写入双端结构一致的 `manifest.json`（含 `logs_export_version: 1`、`members`、`skipped`），保证零 TOCTOU 失配。
   - `POST /maintenance/logs/export` 要求 `Authorization: Bearer <agent_token>`、`X-Mobile-Use-Contract: 62`、`X-Mobile-Use-Logs-Version: 1`（不符返 `409 logs_version_mismatch`）及严格空对象 `{}`；不占普通工作位、不续租、不触发设备 I/O、不阻断 STOP 或新会话准入；并发上限 `1`（冲突返 `409 logs_export_busy`）、总写超时 `15s`、服务关停时经 `shutdownCtx` 立即中止、结束时重置 Keep-Alive 连接写截止。

---

## 5. 算法

### 5.1 统一日志写入、顺序与无竞态关闭

```text
Caller: logger.EventCtx(ctx, level, name, fields...)
  1. if logger == nil -> return
  2. 锁外准备：
       - ts := time.Now().UTC()
       - 合并 ctx 中的 TraceContext(request_id, operation_id, origin)（显式 fields 优先）
       - 对业务字段逐项查 allowedKeys（跳过 7 个保留键，未命中则 rejectedKeys.Add(1)），
         去重并编码为规范 JSON 成员片段 encodedFields（UTF-8 128B 截断，NaN/Inf -> "?"）
       - rec := pendingEvent{ts, level, sanitize(name), encodedFields}
  3. 极短纯内存锁 sendMu（零 I/O）：
       sendMu.Lock()
       if l.closed { sendMu.Unlock(); return }
       select {
       case l.ch <- rec:
       default:
           l.lost.Add(1)
       }
       sendMu.Unlock()

Writer Goroutine (单协程串行，唯一拥有 writeSeq 与文件句柄):
  defer close(l.done)
  defer closeSink()
  writeSeq := uint64(0)
  lastReportedLost := int64(0)
  lastReportAt := time.Time{}

  emitDropped := func(now time.Time) {
      cur := l.lost.Load()
      if cur <= lastReportedLost { return }
      delta := cur - lastReportedLost
      writeSeq++
      writeLine(encodeHead(now, WARN, "eventlog.dropped", writeSeq) +
                fmt.Sprintf(`,"dropped":%d,"count":%d}`+"\n", cur, delta))
      lastReportedLost = cur
      lastReportAt = now
  }

  for rec := range l.ch {
      if now := time.Now().UTC(); l.lost.Load() > lastReportedLost &&
          (lastReportAt.IsZero() || now.Sub(lastReportAt) >= 10*time.Second) {
          emitDropped(now)
      }
      writeSeq++
      writeLine(encodeHead(rec.ts, rec.level, rec.name, writeSeq) + rec.encodedFields + "}\n")
  }
  emitDropped(time.Now().UTC())

RotatingFile.Write(line) (仅在 Writer Goroutine 内调用):
  - 若上次写失败距今 < 5s -> writeErrors.Add(1); return
  - 若句柄未开 -> os.MkdirAll(dir, 0700); OpenFile(O_CREATE|O_WRONLY|O_APPEND, 0600); chmod 0600; 读 curBytes
  - 若 curBytes + len(line) > maxBytes：
      关闭当前句柄 -> 逆序 os.Rename(.1->.2, cur->.1) -> 截断新建 cur (0600) -> curBytes = 0
  - 写入字节；成功则 curBytes += n；失败则关闭句柄、记 lastErrAt、writeErrors.Add(1)

Close():
  closeOnce.Do:
    sendMu.Lock()
    l.closed = true
    close(l.ch)         // 与所有发送者由 sendMu 互斥，绝不 panic
    sendMu.Unlock()
    timer := time.NewTimer(200 * time.Millisecond)
    defer timer.Stop()
    select {
    case <-l.done:
    case <-timer.C:     // 超时直接返回，绝不触碰文件句柄
    }
```

### 5.2 全链路请求关联时间轴示意

```text
Agent ──(MCP tools/call act)──► device-mcp
                                 ├─ 生成 request_id="R7f2a9c10b3e4"、预分配 operation_id="P4821_5"
                                 ├─ 附加头 X-Mobile-Use-Request + X-Mobile-Use-Operation
                                 ▼
                             device-service (httpapi)
                                 ├─ 校验头并注入 eventlog.WithContext(r.Context(), request_id, operation_id)
                                 ├─ 交付槽预留（真正返回 503 时记 http.delivery.rejected + http.request 503）
                                 ▼
                             engine (Act / Observe / ReadQueue / ...)
                                 ├─ registerOperation 写入 op.RequestID；acquireWorkBudget 仅复制 RequestID
                                 │  到新 context.Background()（不继承请求取消）并附 (operation_id, origin)
                                 ├─ 记 queue.* / act.tap_plan / act.target / act.auto_recovery / act.dispatched
                                 ├─ 调用 deviceAdapter(work.Ctx, ...)
                                 │    └─ internal/android 自动从 ctx 继承 request_id + operation_id + origin
                                 │       记 android.probe_display / android.capture.done / android.input.done / ...
                                 ├─ 记 observation.settle / observation.visual_sample / observation.baseline / observation.quality
                                 ├─ 提交新 O 时记入 op.ObservationID；结案记 op.finished (request_id, operation_id,
                                 │  origin, observation_id, ms, outcome, phase, code, warning_count)
                                 ▼
                             httpapi
                                 └─ 写回响应并记 http.request (request_id, operation_id, http_status, code, outcome, ms, client_cancelled)
                                 ▼
                             device-mcp
                                 └─ 记 mcp.tool (request_id, operation_id, tool, app_kind, protocol_version, http_status, outcome, code, ms)
                                    （若宿主中途取消：用原 request_id 调 EndWithOptions 补发 P_end，并记 mcp.tool.cancelled）
```

### 5.3 流式防 TOCTOU 的 ZIP 导出与双端 `manifest.json` 规范

```text
ExportLogs(destZipWriter, logDir, meta):
  1. 固定白名单路径表 = [
       ("service.log", 2MiB+256KiB), ("service.log.1", 2MiB+256KiB), ("service.log.2", 2MiB+256KiB),
       ("mcp.log",     1MiB+256KiB), ("mcp.log.1",     1MiB+256KiB)
     ]
  2. 初始化 totalBytes = 0, members = [], skipped = []
  3. 对每个固定项 (name, fileCap)：
       - 路径 path = filepath.Join(logDir, name)
       - Go 侧：Lstat(path) -> 不存在直接跳过；若为 symlink -> skipped.append(name, "symlink")；
         若非常规文件 -> skipped.append(name, "not_regular")；
         Open(path) -> f.Stat() -> 核验 os.SameFile(lstatInfo, fdInfo) && fdInfo.Mode().IsRegular()
         （失败 -> skipped.append(name, "open_failed") 或 "symlink"）
       - Java 侧：Files.exists(p, NOFOLLOW_LINKS) -> 不存在跳过；
         Files.isSymbolicLink(p) -> skipped("symlink")；!Files.isRegularFile(p, NOFOLLOW_LINKS) -> skipped("not_regular")；
         Files.newInputStream(p, NOFOLLOW_LINKS) 打开读取
       - 若 totalBytes >= 10MiB -> skipped.append(name, "budget_exhausted"); continue
       - readCap = min(fileCap, 10MiB - totalBytes)
       - 创建 ZIP 条目 "logs/" + name（Deflate），32 KiB 缓冲循环流式复制至多 readCap 字节并同步算 SHA-256；
         若写满 readCap 后再探 1 字节仍有数据 -> truncated = true；
         若已创建 ZIP 条目后中途读取失败 -> 按实际已写 written/sha256 记入 members（并置 truncated = true），同时在 skipped 附记 (name, "read_failed")，确保已写入的 ZIP 条目与 manifest.members 严格 1:1 对应（不出现未登记孤立条目）
       - 正常完成时将 {name: "logs/" + name, size: written, sha256: hex, truncated: truncated} 追加至 members
  4. 编码 manifest.json 写入 ZIP 末条目 "manifest.json"
  5. 关闭 ZipWriter 写中央目录
```

#### 双端对齐的 `manifest.json` 字段规范

| 字段 | 类型 | `service_http` | `control_app` | 说明 |
| --- | --- | --- | --- | --- |
| `logs_export_version` | int | 必填 (`1`) | 必填 (`1`) | 导出归档契约版本 |
| `exported_at` | string | 必填 | 必填 | UTC RFC3339 导出时刻 |
| `source` | string | 必填 (`"service_http"`) | 必填 (`"control_app"`) | 导出通道来源 |
| `release_version` | string | 必填 | 必填 | 发行版本（如 `"0.87.0"`） |
| `contract_version` | string | 必填 | 必填 | 共同普通契约（`"62"`） |
| `live_snapshot` | bool | 必填 (`true`) | 必填（`backgroundRunning`） | 是否在活动写入期抓取（活动期日志末行可能随抓取截断） |
| `service_instance_id` | string | 必填 | 可选（当前新鲜连接已知时输出，否则省略） | 服务进程实例 UUID |
| `source_commit` | string | 必填 | 省略 | 构建源码提交（服务进程内注入） |
| `service_dropped` | int64 | 必填 | 省略 | `device-service` 当前内存 `logger.Lost()` 计数（App 跨进程不可直接读取） |
| `members` | array | 必填（可 `[]`） | 必填（可 `[]`） | 每项固定 `{name, size, sha256, truncated}` |
| `skipped` | array | 必填（可 `[]`） | 必填（可 `[]`） | 每项固定 `{name, reason}`，`reason` 为封闭枚举 `symlink`/`not_regular`/`open_failed`/`read_failed`/`budget_exhausted` |

- **空目录与错误语义**：
  - `POST /maintenance/logs/export` 在已配置 `-log-file` 但 5 个白名单文件均不存在时，返回 `200 OK` 与仅含 `manifest.json`（`members: []`, `skipped: []`）的合法 ZIP；未配置 `-log-file` 时返回 `409 logs_unavailable`。
  - 控制 App 端点击「导出日志」前先检查 5 个白名单文件是否至少存在 1 个普通文件：全不存在则直接 Toast「暂无可导出的服务日志」（不弹出空文件选择器）；若选完保存位置后文件在打开瞬间消失，仍正常写出 `members: []` 的合法 ZIP。
  - HTTP 导出写头前失败返回标准 JSON 错误；ZIP 流开始后客户端断开、超时（`15s`）或服务关停（`shutdownCtx`），直接中断流（`panic(http.ErrAbortHandler)`），绝不追加 JSON，且在退出前 `defer controller.SetWriteDeadline(time.Time{})` 清理 Keep-Alive 连接截止。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/eventlog/log.go` | 改用单行 JSONL 输出（`schema_version: 1` + 7 个保留头 + 平铺白名单字段）；`sendMu` 互斥发送与 `Close()`（消除关闭 panic）；单写协程独占 `writeSeq`（严格递增）与 `eventlog.dropped` 周期/关停自报；新增 `Uint64`、`NewWithOptions`、`WithContext`、`FromContext`、`EventCtx`、`RejectedKeys()`、`WriteErrors()`；UTF-8 128B 安全截断与 `frameRate` `NaN`/`Inf` 防护；清理/补全 `allowedKeys` |
| `internal/eventlog/rotating.go`（新增） | 实现单写协程独占的 `RotatingFile`（`0700` 目录、`0600` 文件、逆序 `.1`/`.2` 轮转、5s 失败退避容错）与固定 5 文件白名单流式打包器 `ExportZIP`（`Lstat`+`Open`+`SameFile` 防 symlink TOCTOU、双端规范 `manifest.json`）；另提供 `ParseLine` 测试辅助函数 |
| `internal/eventlog/whitelist_guard_test.go`（新增） | AST 静态扫描 `cmd/` 与 `internal/` 非测试源码：检查 `Str`/`Int`/`Int64`/`Uint64`/`Bool`/`Duration` 及 `Field{Key: ...}`（含位置初始化），识别 import 别名并禁止 dot import，校验 100% 键在 `allowedKeys` 中且除 `FramesPerSecond`/`TraceContext`/内部自报外无僵尸键；重写 `log_test.go`/`overlap_test.go` 为 JSONL 并补轮转、竞态关闭、流式导出测试 |
| `cmd/device-service/main.go` | 新增可选 `-log-file` flag（校验干净绝对路径）；构造 `service` 分量 `eventlog` 并统一 `defer logger.Close()`；传 `logDir`/`sourceCommit` 给 `httpapi`；将 `:198` `service.start` 的 `"ready"` 改为白名单键 `available`（`eventlog.Bool("available", false)`） |
| `cmd/device-mcp/main.go` | 新增可选 `-log-file` flag；移除 `log/slog`，改用 `eventlog`（`component="mcp"`，`1 MiB × 2` 轮转或默认 `stderr`）并统一 `defer logger.Close()`；将 `mcp.start` 字段对齐白名单（`mode="http"`, `count=ToolCount()`, `result_mode`）；向 `mcpserver.Options` 与 `mcpserver.HTTPConfig` 注入 `*eventlog.Logger` |
| `internal/client/client.go` | 新增常量 `requestHeader = "X-Mobile-Use-Request"`、`NewRequestID()`、`WithRequestID(id)`，并在 `postTimeout` 中支持优先取显式选项、其次读 `eventlog.FromContext(ctx).RequestID`（覆盖 `Status`/`Inspect`/`Diagnose` 等无 `CallOption` 的只读方法），仅在合法时设置该头 |
| `internal/mcp/server.go`、`internal/mcp/http.go` | `Options.Logger` 改为 `*eventlog.Logger`、`HTTPConfig` 新增 `Logger *eventlog.Logger`；每次工具调用生成 `request_id` 注入 `ctx` 透传给 `client`；`execution` 保留上游 `http_status` 与规范化 `protocol_version`；`a.cancelled` 以 `eventlog.WithContext(context.Background(), TraceContext{RequestID})` 透传原 `request_id` 给 `EndWithOptions`；在 `http.go` 响应拦截与 `closeMCPSessions` 挂钩补齐 `mcp.http.rejected`、`mcp.session.created`、`mcp.session.closed`；升级 `mcp.tool` 并补齐 `mcp.tool.cancelled`、`mcp.upstream.error` |
| `internal/httpapi/server.go`、`delivery.go`、`logs_export.go`（新增） | `Server` 新增 `logDir`/`sourceCommit`/`shutdownCtx`/`shutdownCancel`（在 `Shutdown` 入口取消）及导出单槽互斥标志；`agent`/`control` 包装器校验或生成 `request_id` 注入 `r.Context()` 并记录 `http.request`（正常 `/v1/control/sync` 200 静默，非 200 记 `http.control.rejected`）；仅在真正返回 `503 delivery_unavailable` 时记 `http.delivery.rejected`（不打在 `tryReserve` 内）；常驻注册 `POST /maintenance/logs/export`（`X-Mobile-Use-Logs-Version: 1`、严格 `{}`、`15s` 写截止与 `defer` 复原） |
| `internal/engine/`（`engine.go`、`operations.go`、`start.go`、`control.go`、`end.go`、`device_connection.go`、`read_queue.go`、`act.go`、`gesture.go`、`app.go`、`app_query.go`、`openapp.go`、`app_close.go`、`app_kill.go`、`app_transfer.go`、`snap.go`、`observe.go`、`keepalive.go`、`capture.go`、`wait_for.go`） | `operationState` 新增仅内存 `RequestID`/`ObservationID`；`registerOperation*`、`EndWithOptions`/`Keepalive`/`Notify` 透传 `ctx`；`acquireWorkBudget` 仅复制请求 `ctx` 的 `RequestID` 到新 `context.Background()` 再附加 `(operation_id, origin)`；`finishOperationLocked` 统一记 `op.finished`（覆盖全部 11 个有 `P` 操作工具，含 `blocking_operation_id`）及 `op.replayed`；会话结束统一收口为单次 `session.end`（覆盖全部 7 种原因，避免重复打点）；补齐 `session.start/activated/start_failed/keepalive`、`control.stop`、`control.app.changed`、`display.geometry_changed`、`device.generation_ready/disconnected`、`recovery.start/retry`、`queue.enqueued/acquired/exited`、`act.dispatched`、`act.target` 子原因、`act.auto_recovery` 失败分支、`gesture.plan/rejected`、`app.action`、`snap.finished`、`observation.image` 成功路径（对齐 `capture.go` 与 `wait_for.go`）；修正 `app_transfer.go:821` 的 `task_id` |
| `internal/android/`（`device.go`、`shizuku.go`、`launch.go`、`artifact.go`、`foreground.go`、`gesture.go`、`text.go`、`applist.go`、`force_stop.go`、`package_identity.go`、`process.go`、`shell.go`） | `d.logEventCtx(ctx, ...)` 自动附带 `ctx` 中的 `request_id`/`operation_id`/`origin`；`android.capture.done` 补 `source`/`bytes`；补齐 `android.probe_display`、`android.screenshot`、`android.launch_app`、`android.shizuku.call_failed` |
| 既有 Go 测试文件（共 34 个：25 个 `eventlog` 测试 + 9 个 MCP `slog` 测试） | 25 个 `eventlog` 测试迁至 JSONL 解码断言；`internal/mcp` 8 个测试（含 `result_parity_test.go:601-616`）与 `cmd/device-mcp/main_test.go:131-140` 迁至 `*eventlog.Logger` |
| `scripts/export-logs.ps1`、`scripts/log-export/main.go`（新增） | 主机一键拉取脚本与 Go 校验工具：校验 ADB 转发与设备厂商，按第 26 条读取环境变量令牌（经 stdin 传递），先调 `/health` 取当前 `service_instance_id`/`contract_version`，再拉取 `POST /maintenance/logs/export` 到仓库外 `.partial`，核验 ZIP 无路径穿越/未知条目/重复条目/解压 `≤ 10 MiB`、且 `manifest.json` 版本/实例/契约与各成员 SHA-256 一致后原子改名 |
| `android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployPolicy.java`、`SelfDeploySupervisor.java` | 在纯 Java `SelfDeployPolicy` 抽离双进程命令行参数构建（附加 `-log-file <files/self-deploy/logs/service.log|mcp.log>`，可纯 JVM 单测）；`SelfDeploySupervisor` 调用该构建器，`stderr` 维持 `/dev/null` |
| `android-control/app/src/main/java/com/mobileuse/vnext/LogBundleExporter.java`（新增）、`MainActivity.java`、`ControlBridge.java` | 新增纯 Java 白名单流式 ZIP 导出器 `LogBundleExporter`（不依赖 `org.json`，复用 `SelfDeployConfigDocument.quote` 风格编码 `manifest.json`，`LinkOption.NOFOLLOW_LINKS` 防 symlink，配纯 JVM 单测）；`ControlBridge` 新增 `exportLogs()`；`MainActivity` 以原生 `startActivityForResult(ACTION_CREATE_DOCUMENT, REQ_EXPORT_LOGS, PrimaryDisplayUi.options())` + `onActivityResult` + 单飞防重入 + `suppressNextAutoStartForExport`（后台关闭态导出返回不误拉起后台）+ 后台线程持 `ApplicationContext` 流式写出并在 `!destroyed` 时 Toast |
| `android-control/web/src/RuntimeSheet.tsx`、`bridge/types.ts`、`bridge/mock.ts`、`tests/App.test.tsx` | 「运行详情」顶栏「复制摘要」旁新增「导出日志」按钮并补充类型/mock/单测 |
| `release/versions.json` 及生成常量 | `release_version` → `"0.87.0"`、`contract_version` 保持 `62`、`android_version_code` → `92`，运行 `./scripts/generate-version.ps1` 同步 Go/Java/XML 常量 |

### 6.2 配置与取值

| 配置项 | 取值 | 依据与校验 | 可修改方 |
| --- | --- | --- | --- |
| `-log-file`（`device-service` / `device-mcp`） | 省略时写 `stderr`；App 托管时分别为 `files/self-deploy/logs/service.log` 与 `mcp.log` | 必须为 `filepath.IsAbs(p) && p == filepath.Clean(p)` 且无 `\x00`，否则 exit 2 | 进程启动参数（App 监督器固定传入） |
| `service.log` 轮转配额 | 单份 `2 MiB`，备份 `2` 份（`.1`/`.2`，总计 `≤ 6 MiB`） | 单次 `act` 约 10–15 行（~2.5 KiB），6 MiB 可覆盖约 2,000–2,500 次完整动作 | 服务端内置常量 |
| `mcp.log` 轮转配额 | 单份 `1 MiB`，备份 `1` 份（`.1`，总计 `≤ 2 MiB`） | 单次调用 1–2 行（~250 B），2 MiB 可覆盖约 8,000 次调用 | 适配器内置常量 |
| 默认日志级别 | 保留全级别（含 `DEBUG`） | 现有核心算法埋点（`capture.done`、`act.tap_plan`、`scroll.*`、`settle`、`visual_sample`）均为 `DEBUG`，且高频正常心跳已去噪 | 服务端内置常量 |
| 异步通道容量 | `1024` 条 | 沿用现有 `internal/eventlog/log.go:141`，满则丢弃并计数 | `internal/eventlog` 常量 |
| 写盘失败重试退避 | `5s` | 防止磁盘满时每次写入反复陷入失败 syscall | `internal/eventlog` 常量 |
| 关停排空上限 | `200ms` | 远小于 `device-service` `5.5s` 与 `device-mcp` `2s` 优雅关停窗口 | `internal/eventlog` 常量 |
| `X-Mobile-Use-Request` | `^[A-Za-z0-9_-]{1,64}$`，默认生成 `R` + 12 hex | 覆盖短唯一 ID 且防止恶意超长头污染日志 | 可选 HTTP 请求头 |
| 导出单次硬上限与超时 | 单文件 `maxBytes + 256 KiB`、整包解压 `≤ 10 MiB`、并发 `1`、超时 `15s` | 防止异常文件膨胀与慢客户端占资源 | 服务端/App 固定策略 |

### 6.3 日志与可观测性

#### 统一 JSONL 行示例
```json
{"schema_version":1,"time":"2026-12-23T12:00:14.382104000Z","level":"DEBUG","component":"service","instance_id":"d0e1f2a3-...","seq":421,"event":"android.capture.done","request_id":"R7f2a9c10b3e4","operation_id":"P4821_5","origin":"P4821_1","display_id":12,"source":"hierarchy","count":116,"bytes":48210,"ms":68}
{"schema_version":1,"time":"2026-12-23T12:00:15.192001000Z","level":"INFO","component":"service","instance_id":"d0e1f2a3-...","seq":430,"event":"op.finished","request_id":"R7f2a9c10b3e4","operation_id":"P4821_5","origin":"P4821_1","tool":"act","action":"tap","outcome":"executed","phase":"finished","observation_id":"O4821_6","claimed":true,"warning_count":0,"ms":884}
{"schema_version":1,"time":"2026-12-23T12:00:15.194500000Z","level":"INFO","component":"mcp","instance_id":"9a1b2c3d-...","seq":88,"event":"mcp.tool","request_id":"R7f2a9c10b3e4","operation_id":"P4821_5","tool":"act","protocol_version":"2026-07-28","result_mode":"text","http_status":200,"outcome":"executed","is_error":false,"ms":889}
```

#### 新增与规范化的事件目录（全部严格白名单，绝不进入业务响应）

| 域 | 新增 / 规范化事件 | 核心白名单字段 |
| --- | --- | --- |
| 1. MCP | `mcp.start`、`mcp.start_failed`、`mcp.config_failed`、`mcp.stopped`、`mcp.http.rejected`、`mcp.session.created`、`mcp.session.closed`、`mcp.tool`、`mcp.tool.cancelled`、`mcp.upstream.error` | `request_id`, `operation_id`, `tool`, `app_kind`, `mode`, `count`, `protocol_version`, `result_mode`, `http_status`, `outcome`, `code`, `reason`, `is_error`, `end_sent`, `ms` |
| 2. HTTP | `http.request`、`http.control.rejected`、`http.delivery.rejected`、`http.logs.export` | `request_id`, `operation_id`, `tool`, `route`, `http_status`, `code`, `outcome`, `field`, `active`, `bytes`, `limit`, `client_cancelled`, `ms` |
| 3. 会话/控制/设备 | `session.start`、`session.activated`、`session.start_failed`、`session.end`（统一全部 7 种结束/撤权原因，每会话单次）、`session.keepalive`、`control.stop`、`control.app.changed`、`display.geometry_changed`、`device.generation_ready`、`device.disconnected`、`recovery.start`、`recovery.retry` | `origin`, `operation_id`, `mode`, `display_id`, `display_generation`, `observation_id`, `app_instance`, `stop_seq`, `state`, `reason`, `code`, `generation`, `root`, `stop_ready`, `locked`, `interactive`, `width`, `height`, `rotation`, `source`, `work_revoked`, `ms` |
| 4. 调度与操作骨架 | `op.finished`（11 个有 `P` 操作工具）、`op.replayed`、`queue.enqueued`、`queue.acquired`、`queue.exited`、`eventlog.dropped` | `request_id`, `operation_id`, `origin`, `tool`, `app_kind`, `action`, `outcome`, `phase`, `code`, `observation_id`, `blocking_operation_id`, `claimed`, `warning_count`, `queue_depth`, `wait_ms`, `dropped`, `count`, `ms` |
| 5. 业务薄弱路口 | `act.dispatched`、`act.target`（补 `reason`）、`act.auto_recovery`（补失败）、`gesture.plan`、`gesture.rejected`、`app.action`、`app.transfer`（修 `task_id`）、`snap.finished`、`observation.image`（补成功路径，对齐 `capture.go` 与 `wait_for.go`） | `operation_id`, `action`, `app_kind`, `strategy`, `attempt`, `outcome`, `reason`, `code`, `cache_hit`, `task_id`, `count`, `complete`, `reused`, `width`, `height`, `bytes`, `ms` |
| 6. Android 底层 | `android.capture.done`（补 `source`/`bytes`）、`android.probe_display`、`android.screenshot`、`android.launch_app`、`android.shizuku.call_failed`（全部 `android.*` 含 `artifact.go` 经 `ctx` 自动继承 `request_id`/`operation_id`/`origin`） | `request_id`, `operation_id`, `origin`, `display_id`, `source`, `kind`, `generation`, `state`, `code`, `count`, `bytes`, `ms` |

#### 白名单键增量与清理（与当前 85 键基线精确对账）
- **新增受控键（24 个，均为枚举/布尔/ID/计数/耗时，零自由正文）**：`active`、`app_kind`、`blocking_operation_id`、`cache_hit`、`claimed`、`client_cancelled`、`complete`、`end_sent`、`field`、`http_status`、`interactive`、`is_error`、`locked`、`protocol_version`、`queue_depth`、`result_mode`、`reused`、`rotation`、`route`、`source`、`stop_seq`、`task_id`、`wait_ms`、`work_revoked`。
- **启用既有 17 闲置键中的 5 个**：`app_instance`、`display_generation`、`limit`、`request_id`、`stop_ready`。
- **清理剩余 12 个无用僵尸键**：`agent`、`base`、`can_start`、`cleanup`、`closure`、`connected`、`delivery`、`queued`、`revision`、`role`、`service_instance`（已由保留头 `instance_id` 统一承载）、`session`。清理后 `allowedKeys` 零僵尸项并由全仓 AST 守卫锁定。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 1） | 无影响。日志与导出均为只读旁路，不持有会话、租约、O/P 或设备权威 |
| STOP 不等待（硬约束 2） | 严格维持。锁外编码、短锁非阻塞入队、满队丢弃，导出不阻断 STOP，关停排空上限 `200ms` |
| 单向消费与提交条件化（硬约束 3/4） | 无影响。日志与导出不认领 O、不续租、不触发设备采集；`work.Ctx` 仅复制 `RequestID` 不改变取消语义 |
| 状态锁短小（硬约束 5） | 严格维持。磁盘写盘与轮转全在单写协程内完成，引擎状态锁内仅 O(1) 内存投递 |
| 严格 JSON 接入（硬约束 6） | 严格维持。`POST /maintenance/logs/export` 严格解码空对象 `{}`；可选追踪头 `X-Mobile-Use-Request` 仅用于日志关联不放宽任何 JSON 规则 |
| 日志白名单与消息边界（硬约束 10/14） | 加强落实。全仓 AST 守卫杜绝未登记键与僵尸键；`notify` 正文、树、输入、命令、截图、凭据永不入志或入导出包 |
| 单一版本源与双清单核验（硬约束 13） | 遵循。仅在 `release/versions.json` 推进发行号 `0.87.0` 与 `versionCode 92`，由脚本生成常量并核验双清单 |

### 6.5 契约与文档影响

- **共同普通契约 `contract_version`**：保持 `"62"` 不变；14 个 `/api/*` 工具与 14 个 MCP 工具目录（含指纹）零变更。
- **需同步更新的 `docs/`（实现阶段一并更新并通过第 15 条独立只读文档审计）**：
  - `docs/architecture.md`：更新 §1 依赖边界与架构图（`internal/mcp` 依赖 `protocol`、`client`、`eventlog`）及 §9 统一 JSONL 白名单日志、四级关联主键、轮转配额与防漂移守卫说明；
  - `docs/phone-operations.md`：更新 §2 App 私有目录表（新增 `files/self-deploy/logs/service.log*`、`mcp.log*`）、§1「运行详情 · 导出日志」与 §3 子进程 `-log-file` 监督说明；
  - `docs/runbook.md`：新增常驻白名单日志导出章节（手机端一键导出与主机 `scripts/export-logs.ps1` 拉取用法）；
  - `docs/interface.md`：简要注明可选追踪头 `X-Mobile-Use-Request` 的静默兼容规则及 `POST /maintenance/logs/export` 独立维护导出入口指针；
  - `docs/release.md`：同步 §2 单一版本源表中 `release_version`（`0.87.0`）与 `android_version_code`（`92`）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 彻底解决正式 APK 实机运行时 Go 引擎与 MCP 日志全量丢失问题，随时可在非 root 手机或 Windows 主机一键导出完整、可验哈希的白名单日志包。
2. 任意一次调用均可凭 `request_id` 或 `operation_id` 串联 MCP 接入（含取消补发 `end`）、HTTP 拒单/交付槽、引擎队列与状态机、算法决策与底层 Android/Shizuku 耗时，直接定位“慢在哪一段、被谁阻塞、为何拒单、为何撤权”。
3. 消除白名单静默丢字段与僵尸键漂移，为后续“开发者详录模式”或进一步日志演进建立统一、干净的 JSONL 规范样板。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 无法还原某帧 UI 树中具体按钮的文本、层级结构、节点 ref 或坐标 | 严格遵守日志白名单（硬约束第 10 条），此类内容需使用既有 `POST /api/inspect`、`maintenance/evidence` 或后续独立的开发者详录模式 |
| 无法看到 `act(text)` 的输入内容或 `shell` 的具体命令与输出正文 | 同属白名单禁区，日志只记录阶段、结果枚举、字符数与耗时 |
| 无法查看 Android 控制 App 内部事件（如 WebView 崩溃、预览 EGL 错误）或 Shizuku 进程底层异常堆栈 | 本次范围有意收窄至 Go 前两层，不改造 Java `DiagnosticLog`/`SelfDeployLog`，也不纳入本次导出包 |
| Legacy 2025 MCP 会话在 SDK 内部 2 小时空闲超时静默回收时不产出 `mcp.session.closed` | 上游 `go-sdk/mcp` 未暴露空闲回收回调，本提案不魔改 SDK，仅记录 HTTP `initialize`/`DELETE` 与停机强关 |
| 进程遭遇内核 `SIGKILL`/OOM 瞬间，通道中尚未落盘的最后少量内存事件可能丢失 | 异步有界写盘优先保证不阻塞业务与 STOP，不提供逐行 `fsync` 事务保证 |
| 极端突发日志风暴（单次瞬时 > 1024 条且磁盘阻塞）下会丢弃中间行 | 有界通道宁可丢弃不阻塞主链路；通过 `eventlog.dropped` 累计与增量明确可观测 |

### 7.3 成本

- **内存**：每进程 `1024` 条有界记录缓冲（约数百 KiB）+ 导出时 `32 KiB` 流式复制缓冲（无整包入内存峰值）。
- **磁盘**：App 私有目录下硬封顶 `8 MiB`（`service.log*` ≤ `6 MiB` + `mcp.log*` ≤ `2 MiB`），压缩成 ZIP 后通常 `< 1.5 MiB`。
- **CPU / 延迟**：每次业务调用增加约 5–15 条小型 JSON 编码与一次极短内存锁非阻塞投递，单次调用额外 CPU 耗时 `< 0.5 ms`，无锁内 I/O，不增加设备往返。
- **代价承担方**：磁盘与极少量 CPU 由手机本地承担；Agent 侧零额外 token 或协议开销。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `internal/eventlog` JSONL 规范、保留键防覆盖与 `NaN`/`Inf` 防护 | 每行合法单行 JSON，`schema_version=1`，`seq` 严格递增不乱序，UTF-8 128 字节安全截断，`NaN`/`Inf` 编码为 `"?"`，业务字段无法覆写 7 个保留头 |
| `internal/eventlog` 并发写与 `Close()` 压力测试 | 多协程高并发 `Event`/`EventCtx` 期间并发调用 `Close()` 零 panic、零数据竞争；阻塞写手下 `Close()` 在 `200ms` 预算内返回且不触碰底层文件句柄 |
| `internal/eventlog` 反向白名单测试 | 传入 `ref`/`text`/`command`/`output`/`tree`/`token`/`message` 等全部被拦截，`RejectedKeys()` 递增，日志行绝不含敏感值 |
| `internal/eventlog` AST 静态守卫（反向对照） | 扫描 `cmd/` 与 `internal/` 生产代码（含 `Field{}` 字面量与 import 别名），全部键 100% 在 `allowedKeys` 中且零僵尸键；**反向对照**：向夹具注入未登记键、动态键或僵尸键时守卫必须失败 |
| `internal/eventlog` `RotatingFile` 轮转与写失败容错测试 | 写入超过 `maxBytes` 时正确滚动 `.1`/`.2` 且总文件数与大小受控；只读目录/阻塞写手下 `Event()` 零阻塞、`Lost()`/`WriteErrors()` 递增且产出含累计 `dropped` 与增量 `count` 的 `eventlog.dropped` |
| `internal/eventlog` `ExportZIP` 完整性与安全测试 | 仅收白名单 5 文件，拒绝 symlink/非常规文件；流式并发追加写（与轮转测试分开覆盖，避免 Windows 文件锁误伤重命名）时 `manifest.json` SHA-256 与 ZIP 实际条目 100% 一致 |
| `internal/client` + `internal/mcp` + `internal/httpapi` 跨层关联测试 | `mcp.tool`、`http.request`、`op.finished` 与底层 `android.*` 共享同一 `request_id` 与 `operation_id`；`mcp.tool.cancelled` 补发 `P_end` 透传同一 `request_id`；非法 `X-Mobile-Use-Request` 被静默替换且请求成功；401/403/400/413 与 `http.delivery.rejected`（仅真 503）均产出预期 JSONL 事件 |
| `internal/httpapi` `POST /maintenance/logs/export` 契约测试 | 验证认证/契约/`X-Mobile-Use-Logs-Version`（不符返 `409 logs_version_mismatch`）、严格 `{}` 解码、单槽并发 `409 logs_export_busy`、未配置 `-log-file` 返 `409 logs_unavailable`、空日志目录返合法 `members: []` ZIP、关停中止与 Keep-Alive 写截止复原、不占普通工作位与不续租 |
| `internal/engine` 主干路口与全量回归 | 覆盖 `session.start/activated/start_failed/end`（全 7 种原因单次发射）、`control.stop`、`control.app.changed`、`display.geometry_changed`、`queue.*`、`op.finished`（11 操作工具含 `device_busy` 阻塞者）、`act.dispatched`、`gesture.*`、`app.action`、`snap.finished`、`work.Ctx` 仅拷贝 `RequestID` 不继承取消；34 个既有测试迁移后全量绿灯 |
| `scripts/log-export` 验签单元测试 | 校验拒绝 ZIP Slip、未知/重复条目、超 `10 MiB`、SHA-256 篡改、实例/契约失配与仓库内输出路径 |
| `android-control` JVM 与 Web 单测 | 纯 JVM 单测 `LogBundleExporterTest`（纯 Java JSON 编码、白名单 5 文件、拒绝 symlink、SHA-256 与 `manifest.json` 校验、空目录）与 `SelfDeployPolicyTest`（`-log-file` 参数生成）；Vitest `App.test.tsx` 验证「导出日志」按钮触发 `ControlNative.exportLogs()` 与 `source-guard.test.ts` 通过 |

### 8.2 实机/系统级

按 [AGENTS.md](../../../AGENTS.md) 第 19 条完成三项默认发布交付与最小实机闭环（由主代理亲自执行）：
1. **双清单构建与核验**：从干净提交运行 `./scripts/build-release.ps1` 构建正式签名 `build/release/control.apk` 与 `build/release/manifest.json`，并运行 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 核验；同源码提交运行 `./scripts/build-host-tools.ps1` 构建替换 Windows `build/mcp-probe.exe` 与 `build/host-tools-manifest.json`，再运行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单（工具目录指纹与契约 `62` 不变，发行号 `0.87.0` / `versionCode 92`）。
2. **手机单 APK 同签名覆盖安装**：核对目标设备（如 OnePlus `PKR110`）与 `firstInstallTime` 不变，确认保留 App 私有数据与接入密钥；检查 `/health` 返回 `0.87.0` / 契约 `"62"`，并以新构建的 `build/mcp-probe.exe` 经双端口 `adb forward` 独立验证手机 HTTP MCP（`RESULT PASS`）。
3. **变更行为最小实机闭环**：
   - 通过 MCP 执行一轮真实调用（涵盖 `start`、`observe`、至少一次 `act`、至少一次只读调用如 `status`/`snap`、一次故意触发的静态或参数拒绝、以及 `end`/STOP），确认业务行为无回归；
   - **电脑端一键拉取验证**：运行 `./scripts/export-logs.ps1` 拉取 `.zip` 到仓库外临时目录，校验自动验签通过、解压存在 `manifest.json`、`logs/service.log` 与 `logs/mcp.log`、每行均为合法 JSONL 且 `seq` 严格递增；抽检同一 `request_id` / `operation_id` 可从 `mcp.tool` 一路追踪到 `http.request` → `op.finished` → `android.capture.done` 等底层事件；核对包内零敏感正文、零配置/令牌文件；
   - **手机端一键导出验证**：在控制 App「运行详情」点击「导出日志」，经系统文件选择器保存 `.zip` 后检查文件非空且结构与主机拉取一致（同时验证后台关闭态点击导出返回后不误拉起后台；若无 UI 自动化条件则明确记录为手工/未测项，不伪称已测）；
   - 清理仓库外临时导出的私有日志包与临时探针配置。
4. **责任边界**：依赖方外部 Agent 宿主的配置与重连默认由用户处理，其状态独立于本次发布验收。

### 8.3 记录

实现与验证完成后写入 `maintenance/verification/unified-go-whitelisted-logging-and-export.md`，分开写明“已实现 / 已单测 / 已实测”，注明实现提交 hash、构建清单指纹、目标设备/环境、实际执行命令、脱敏后的实测结果与任何未执行项及原因。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 手术范围 | 聚焦 Go 前两层（`device-mcp` + `device-service`）；Java 侧原有日志实现不动，仅做启动传 `-log-file` 与「运行详情」ZIP 导出按钮 |
| 隐私与白名单边界 | 严格维持基础白名单，不落树/文本/坐标/输入/命令/输出/截图/凭据/`notify` 正文；深入详录留给后续开发者选项提案 |
| 统一实现与格式 | 前两层共用 `internal/eventlog`，统一输出单行 JSONL（`schema_version: 1`），`seq` 由单写协程严格递增分配 |
| 关联主键 | `request_id`（经可选头 `X-Mobile-Use-Request` 透传，`work.Ctx` 仅复制值不继承取消）+ `operation_id`（经 `ctx` 透传至 `android`）+ `origin` + `observation_id` |
| 落盘与轮转 | 命令行可选 `-log-file`，`service.log` `2 MiB × 3`（`6 MiB`），`mcp.log` `1 MiB × 2`（`2 MiB`），默认记录含 `DEBUG`，`0600` 权限 |
| 导出方式与格式 | 电脑端常驻 `POST /maintenance/logs/export`（Agent bearer + `X-Mobile-Use-Logs-Version: 1` + PowerShell 拉取脚本）+ 手机端「运行详情 · 导出日志」，统一 `.zip`（含双端规范 `manifest.json` + 固定 5 文件白名单） |
| 契约与版本 | 共同普通契约保持 `"62"`，14 个 MCP 工具目录不变；发行版本推进至 `0.87.0` / `versionCode 92` |

### 9.2 未决

无悬空未决项。以下两项工程细节在实施阶段按基线实测复核，无需二次决策：
- `internal/engine` 内各分支补埋点时，由实现 agent 在实施步骤 4 逐一核对是否与现有同类事件重复（避免同一故障连续打两条等价 `WARN`），确保单次调用日志行整洁无冗余；
- `android-control` 手机端 `ACTION_CREATE_DOCUMENT` 在真机 Android 16 上由主代理在实施步骤 8 实测确认文件选择器拉起与写入畅通（若个别 ROM 裁减系统文档选择器则给出清晰 Toast 提示“当前系统不支持文件导出”，主机拉取通道不受影响）。

---

## 10. 实施顺序

1. **底座重构（`internal/eventlog`）**：改为 JSONL 输出、保留头、`sendMu` 无竞态关闭与单写协程严格递增 `seq`、UTF-8 128B 截断与 `NaN`/`Inf` 防护、新增 `Uint64`/`WithContext`/`EventCtx`、`RotatingFile` 轮转器与流式 `ExportZIP`；实现 AST 白名单守卫核心引擎与包内反向夹具测试（全仓零僵尸键断言待步骤 4 埋点落齐后启用）。（独立验证：`go test ./internal/eventlog/...`）
2. **既有测试断言迁移（第一批：`eventlog` 断言）**：将受 JSONL 格式影响的 25 个既有 Go 测试迁至 JSON 解码断言，确保旧行为全绿。（独立验证：受影响包定向 `go test`）
3. **跨进程关联与 MCP 层改造（`internal/client`、`internal/mcp`、`cmd/device-mcp`）**：新增 `X-Mobile-Use-Request` 透传；`device-mcp` 移除 `slog` 改用 `eventlog` + `-log-file` + `defer logger.Close()`；补全 `mcp.*` 全路口埋点（含取消透传 `request_id`）；同步迁移 9 个 MCP `slog` 测试文件。（可与步骤 4 部分并行；独立验证：`go test ./internal/client/... ./internal/mcp/... ./cmd/device-mcp/...`）
4. **Service 接入、引擎与 Android 适配器埋点、导出端点及全仓守卫激活（`cmd/device-service`、`internal/httpapi`、`internal/engine`、`internal/android`）**：接入 `-log-file` 与 `defer logger.Close()`、启用 `httpapi` 请求/真 503 拒单日志、实现 `POST /maintenance/logs/export`（含 `shutdownCtx` 与写截止复原）、补齐引擎 `op.RequestID`/`ObservationID`/`work.Ctx` 值拷贝与 3–5 域路口（含统一单次 `session.end`）、透传 `ctx` 到全量 `android.*` 并补齐底层路口、修复两处静默丢键；完成后激活全仓 AST 零漂移（零未登记键 + 零僵尸键）守卫。（独立验证：`go test ./internal/eventlog/... ./cmd/device-service/... ./internal/httpapi/... ./internal/android/...` 及引擎相关组）
5. **主机一键拉取工具与控制 App 最小配合**（可并行）：
   - 5a. 新增 `scripts/export-logs.ps1` 与 `scripts/log-export/main.go`（含单元测试验证 ZIP 验签、ZIP Slip/未知条目拒绝与仓库外路径守卫）；
   - 5b. 在 `SelfDeployPolicy.java` 抽离 `-log-file` 参数构造并由 `SelfDeploySupervisor.java` 调用，新增纯 Java `LogBundleExporter.java`（不依赖 `org.json`）+ `LogBundleExporterTest.java` + `SelfDeployPolicyTest.java`，在 `ControlBridge.java`、`MainActivity.java`（原生 `startActivityForResult` + `suppressNextAutoStartForExport`）、`RuntimeSheet.tsx`、`types.ts`、`mock.ts`、`App.test.tsx` 接入「导出日志」按钮。（独立验证：`./android-control/test.ps1`）
6. **版本同步、正式文档与文档审计**：更新 `release/versions.json` 为 `0.87.0/62/92` 并运行 `./scripts/generate-version.ps1`；同步更新 §6.5 所列 5 份 `docs/`；委派独立只读文档审计 subagent 审核全部改动 `docs/` 并取得 `CLEAN`。
7. **全量集中测试与交叉构建**：主代理亲自集中运行 `./scripts/generate-version.ps1 -Check`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./android-control/test.ps1`、`go vet ./...` 与 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`。
8. **实现提交 → 发布构建与实机闭环 → 提案归档**：提交实现与 `docs/`；按 §8.2 构建并分别核验手机清单与主机清单，覆盖安装手机 APK、替换 Windows `build/mcp-probe.exe`，完成独立 HTTP MCP 探针与双端日志导出实机闭环；最后按 [工程流程](../../process.md) 归档提案、补 §11 与写入验证记录并单独提交。

---

## 11. 实现结果（已归档）

实现提交：`a42fb7c94086a9cacf794eecdc205df11f632aef`。
实现与验证记录：[unified-go-whitelisted-logging-and-export.md](../../verification/unified-go-whitelisted-logging-and-export.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 统一 JSONL 输出、7 保留头防覆盖、`sendMu` 无竞态 200ms 排空、单写协程严格递增 `seq` 与 `eventlog.dropped` 自报、UTF-8 128B 截断与 `NaN`/`Inf` 防护 | `internal/eventlog/log.go`、`log_test.go`、`overlap_test.go` |
| 有界轮转 `RotatingFile`（`0700`/`0600`、`5s` 失败退避）与固定 5 文件流式 `ExportZIP`（`Lstat`/`Open`/`SameFile` 防 symlink、双端规范 `manifest.json`、1:1 `read_failed`） | `internal/eventlog/rotating.go`、`rotating_test.go` |
| 全仓 AST 白名单防漂移守卫（零未登记键/动态键/dot import/僵尸键，含反向夹具对照） | `internal/eventlog/whitelist_guard_test.go`（`TestRepoWhitelistClean`） |
| 跨进程 `X-Mobile-Use-Request` 透传、`device-mcp` 全面迁出 `log/slog` 并接入 `-log-file`（`1 MiB × 2`）与 MCP 域全路口（含取消补发 `P_end` 共享原 `request_id`） | `internal/client/client.go`、`cmd/device-mcp/main.go`、`internal/mcp/server.go`、`internal/mcp/http.go` 及迁移后的 9 个 MCP 测试与 `scripts/mcp-probe/probe_test.go` |
| `device-service` `-log-file`（`2 MiB × 3`）、HTTP 全请求/拒单/真 503 埋点、常驻 `POST /maintenance/logs/export`（`X-Mobile-Use-Logs-Version: 1`、`shutdownCtx` 与 Keep-Alive 写截止复原） | `cmd/device-service/main.go`、`internal/httpapi/server.go`、`delivery.go`、`logs_export.go` |
| 引擎 `op.RequestID`/`ObservationID`、`work.Ctx` 纯值拷贝不继承取消、统一单次 `session.end` 与 3–5 域关键路口埋点、修 `app_transfer.go` `task_id` 与 `service.start` `available`、22 个引擎测试迁移 | `internal/engine/`（`engine.go`、`operations.go`、`start.go`、`control.go`、`end.go`、`device_connection.go`、`read_queue.go`、`act.go`、`gesture.go`、`app*.go`、`openapp.go`、`snap.go`、`observe.go`、`keepalive.go`、`capture.go`、`wait_for.go` 及测试） |
| `internal/android` `logEventCtx(ctx, ...)` 透传与 `capture.done`（`source`/`bytes`）、`probe_display`、`screenshot`、`launch_app`、`shizuku.call_failed` 补齐 | `internal/android/`（`device.go`、`shizuku.go`、`launch.go`、`artifact.go` 等） |
| 主机一键拉取脚本与 Go 完整性校验工具 | `scripts/export-logs.ps1`、`scripts/log-export/main.go`、`scripts/log-export/main_test.go` |
| 控制 App `-log-file` 参数注入、纯 Java `LogBundleExporter`、`MainActivity` `ACTION_CREATE_DOCUMENT` + 单飞 + `suppressNextAutoStartForExport` 与 `RuntimeSheet`「导出日志」 | `android-control/app/src/main/java/com/mobileuse/vnext/`（`SelfDeployPolicy.java`、`SelfDeploySupervisor.java`、`LogBundleExporter.java`、`ControlBridge.java`、`MainActivity.java`）、`android-control/web/src/`（`RuntimeSheet.tsx`、`bridge/types.ts`、`bridge/mock.ts`、`tests/App.test.tsx`）与 JVM 单测 |
| 版本源推进与正式文档同步（独立只读文档审计 `AUDIT CLEAN`） | `release/versions.json`（`0.87.0` / 契约 `62` / `versionCode 92`）及 `docs/` 8 份文档 |
| 双清单构建核验、OnePlus `PKR110` 同签名覆盖安装、独立 HTTP MCP 探针与双端日志导出实机闭环 | 见验证记录 `maintenance/verification/unified-go-whitelisted-logging-and-export.md` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 正式文档同步范围（8 份 vs 提案 §6.5 所列 5 份） | 除提案列出的 `architecture.md`、`phone-operations.md`、`runbook.md`、`interface.md`、`release.md` 外，实施时额外同步了 `docs/mcp.md`、`docs/control-protocol.md` 与 `docs/benchmark.md` 以消除 `-log-file`/心跳日志口径漂移；全部 8 份均通过独立只读文档审计 `AUDIT CLEAN`。 |
| `scripts/mcp-probe/probe_test.go` 同步迁出 `log/slog` | 提案基线统计 34 个既有测试文件，编译全仓时发现 `probe_test.go` 有 3 处传递 `slog.New(slog.DiscardHandler)` 给 `mcpserver.Options.Logger`，一并移除（依赖 nil-safe `*eventlog.Logger`），使全仓零 `slog` 残留。 |
| 独立实现审查采纳的 4 项细节加固 | 不偏离提案设计：`RotatingFile.openActive` 改为 `Lstat` + `Open` + `os.SameFile` + `IsRegular()` + `f.Chmod(0o600)`；`MainActivity.java` 在 `ActivityNotFoundException` 外增补 `catch (RuntimeException)` 重置导出标志；`httpapi` 流式导出中途终止提升日志级别至 `WARN`；`scripts/log-export` 强化空 `ReleaseVersion`/ZIP mode 校验及 `export-logs.ps1` `$LASTEXITCODE` 守卫。 |
| 超上限滚动、满队丢弃、409/中止与手机空目录分支未单独实机 | 单次实机闭环日志量约 `60 KiB`，未刻意造出 `> 2 MiB`/`10 MiB` 滚动截断、`1024` 突发满队、`409` 并发冲突或无日志目录场景；这些分支均已由 `internal/eventlog`、`internal/httpapi`、`LogBundleExporterTest` 与 `App.test.tsx` 单元测试覆盖。 |
| 依赖方外部 Agent 宿主配置与重连 | 未执行；按 `AGENTS.md` 第 19 条默认由用户自行处理。 |

---

## 附：本提案不改变的事项

- 不改变 14 个 `/api/*` 工具与 14 个 MCP 工具的请求体、响应体、错误码、目录 Schema/描述/指令与共同 `contract_version`（`"62"`）。
- 不改变 `/v1/control/sync` 与 `/v1/control/stop` 的协议字段、心跳节拍与本地优先 STOP 行为。
- 不改变 `config.json`、`mcp-config.json`、`connection.json` 与 `recovery-ledger.json` 的文件结构与既有私有数据兼容性。
- 不改变 `maintenance/evidence` 维护观察证据的开关、预算与导出契约。
- 不改变 Android Java 侧 `DiagnosticLog.java`、`SelfDeployLog.java`、`UiSnapshotCodec.runtimeSummary` 与预览操作轨迹 HUD 的行为。
- 不改变日志白名单安全红线：树、文本、坐标、输入正文、命令正文/输出、截图、凭据、`notify` 消息正文与原始异常字符串继续严格禁止入志。
