# 提案：修复受管 shell 描述符泄漏、支持调用方指定执行预算并改用 `shell v2` 字节成帧文本

状态：已实现（实现提交 `b5416fd`，`2026-12-04`）。
实现与验证记录：[managed-shell-reliability.md](../../verification/managed-shell-reliability.md)。
基线提交：`7d197f04c15381eb94cf1384d7f90579d0e21333`（分支 `master`，`2026-12-03`）。
适用范围：Android Shizuku UserService 受管文件/进程描述符管理、`internal/engine` 受管 `shell` 调度与临时租期保护、`/api/shell` 与 Go 客户端 / 手机 HTTP MCP 的超时透传、MCP `shell v2` 文本编解码与 `result v4` 外层解析。
影响范围：`android-control`（`ShizukuUserService.java`、新增纯 Java 可单测 FD 生命周期辅助类及 JVM 单测、`test.ps1`）、`internal/protocol`、`internal/engine`、`internal/android`、`internal/httpapi`、`internal/client`、`internal/mcp`、`cmd/device-mcp`、`scripts/mcp-probe`、`release/versions.json` 及生成文件、`docs/` 相关正式文档。
契约（`/api/*` 字段与 `contract_version`）：改变。`/api/shell` 与 MCP `shell` 工具增加可选整型字段 `timeout`（1–900，省略为 60）；运行中 `session.expires_at` 反映 `max(常规截止时间, 当前临时保护截止时间)`；MCP `text`/`both` 与诊断投影中的 `shell v1` 升级为 `shell v2`；递增共同 `contract_version`、`release_version` 与 `android_version_code`。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`ShizukuUserService.java`、`android-control/test.ps1`、`internal/protocol/surface.go`、`internal/engine/{engine,operations,shell,retirement,keepalive,control}.go`、`internal/httpapi/{server,delivery}.go`、`internal/client/client.go`、`internal/mcp/{schema,result_text,schema_test,schema_slimming_test,result_parity_test,result_text_test}.go`、`scripts/mcp-probe/{result_v4,result,result_text,checks,probe_test}.go`）。

---

## 0. 摘要

修复 `ShizukuUserService` 中 5 处 `Os.open` 与非拥有 Java 流包装导致的文件描述符（FD）永久泄漏（及子进程 stdin/失败路径流的防泄漏加固），并提取纯 Java 可单测 FD 生命周期辅助类以便在宿主 JVM (`android-control/test.ps1`) 上先红回归。
为 `/api/shell` 与 MCP `shell` 新增可选 `timeout`（1–900 秒，默认 60 秒），联动对齐 `runner`、引擎 `WorkShell` 期限、HTTP 写期限及 Go 客户端/手机 MCP 默认超时；将 `shell` 拆为“派发前准入/持久化”与“派发后设备准备/启动/监控”两段，确保派发后在唯一定序锁内获得临时租期保护并于单次结案时撤除且补足 120 秒，同时消除 `work_deadline` 误落 `CodeStopped`（`control_revoked`）撤销分支及 `persistSync` 无视上下文取消等锁的隐患。
将 MCP `shell` 文本投影升级为 `shell v2`（头行显式元数据 + 按 `output_bytes` 字节边界或单行严格 JSON 转义承载正文），并同步升级 `result v4` 外层解析器改用字节游标跨过 `shell v2` 净荷后再做行级空白/制表符检验；结构化 JSON 与 `/api/shell` 响应维持 `shell.output` 字符串不变。

## 1. 问题

### 1.1 现象与代价

1. **共享 UserService FD 泄漏至进程上限**：在未 root 的 OnePlus 设备（PKR110，Android 16 / API 36，Shizuku UID 2000，版本 `v0.48.0` / 契约 `37` / versionCode `50`）上运行短管道命令后，同一 `ShizukuUserService` 进程持有 FD 从基线 `71` 增至 `32,766`（接近上限 `32,768`），其中 `/proc/*/stat` 相关泄漏达 `32,509` 个。首条短 `echo` 在约 `164 ms` 即于受管工作目录写出成功结果，但服务因 UserService 耗尽 FD 阻塞/失败而在 `30,405 ms` 返回 `504 shell_result_unconfirmed`（`P46d479bc17a5_13`）；随后 `shell`、`start`、`app find` 分别因 `shell_start_failed`、`device_unavailable`、`app_list_unavailable` 连续失效，重启 App 后台后暂时恢复，但每条命令仍继续净增 FD。
2. **固定 30s/65s/90s 硬顶与 `work_deadline` 语义混淆**：当前受管 `shell` 监管预算写死 `30s`（如 `sleep 35` 在 `30,479 ms` 被强杀并记为 `termination=timeout`，`Pad06b4203a10_2`），调用方既无法为合法长命令（构建、日志抓包、安装等）指定更长预算，也不能将所有超时都简单放大到 15 分钟。同时引擎工作槽硬编码 `65s`、HTTP 与内置客户端硬编码 `90s`、派发边界一次性向 `session.ExpiresAt` 写入 `120s` 而在结案时不补租（或若在派发时直接写入长租期则会污染常规租约/丢失并发 `keepalive`）。此外，现行 `awaitManagedShell` 与 `freezeWorkLocked` 把工作超期 `work_deadline` 直接视为 `control_revoked` 并丢弃 frozen 操作上的 `ShellView`。
3. **`shell v1` 逐行编码与外层解析耦合**：当前 `readableShell` 把 stdout/stderr 合并文本按 `\n` 切片后逐行渲染为 `output "..."`，为长表、dumpsys、logcat 等多行输出增加大量前缀、引号与转义膨胀，且与 `quoteResult` 默认编码混合时缺少对 DEL/C1/Unicode 格式字符的显式安全逃逸保障。

### 1.2 证据链

- **先红的实机复现**：见 [OnePlus FD 泄漏复现与对照组记录](../../verification/managed-shell-fd-leak-oneplus.md)（两条短命令均在约 `0.42s` 写出 `exited/0`、输出 `928 B` 与 `199 B`，进程 `/proc/<pid>/fd` 计数随调用持续飙升至 `32,766/32,768`）。
- **根因 1：Java `Os.open` + 非拥有包装流 + `fd = null` 导致 5 处永久泄漏**。在 Android `libcore` 中，`new FileInputStream(FileDescriptor)` 与 `new FileOutputStream(FileDescriptor)` 构造的包装对象**不持有 FD 所有权**（`isFdOwner = false`），调用 `stream.close()` 只关闭 Java 流状态而**不会对底层 POSIX FD 执行 `close(2)`**。`ShizukuUserService.java` 在 5 处执行 `descriptor = Os.open(...)` 后立即将其交给非拥有流并在下一行将原 `descriptor` 引用置 `null`，致使 `finally` 中的 `Os.close(descriptor)` 永远跳过，且其中两处在 `Os.rename` 之前只调用了 `closeQuietly(output)` 而未关闭 POSIX FD：
  1. [installArtifactFromPfd](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L818-L875)：`#L818` `Os.open`、`#L822-823` `new FileOutputStream(descriptor); descriptor = null;`、`#L847-850` 在 `Os.rename` 前只关闭 `output`、`#L866-875` `finally` 空转；
  2. [prepareShellCommand](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L949-L1005)：`#L953` `Os.open`、`#L957-958` `new FileOutputStream(descriptor); descriptor = null;`、`#L975-978` 在 `Os.rename` 前只关闭 `output`、`#L992-1005` `finally` 空转；
  3. [handleShellReadOutput](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1134-L1182)：`#L1138` `Os.open`、`#L1152-1153` `new FileInputStream(fd); fd = null;`、`#L1173-1182` `finally` 空转；
  4. [readSmallFile](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1425-L1475)：`#L1430` `Os.open`、`#L1443-1444` `new FileInputStream(fd); fd = null;`、`#L1465-1474` `finally` 空转。被 [readProcStatFile](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1417-L1419)、全 `/proc` 扫描 [probeShellLiveness](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1300-L1371)、`readLiveBootId`（`#L1382-1389`）、`readSingleLineProcFile`（`#L1391-1401`）与 `readBoundedRegularFile`（`#L1421-1423`）高频调用，是 3.2 万个 `/proc/*/stat` FD 的直接放大器；
  5. [writeOwnedSmallFile](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L1477-L1515)：`#L1484` `Os.open`、`#L1492-1493` `new FileOutputStream(fd); fd = null;`、`#L1505-1514` `finally` 空转（用于写 `reason` 与 `stop` 标记）。
  - **同类与构造核查**：[ShizukuPrimitive.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java#L299) 等对 `ParcelFileDescriptor`（`writeSide`/`readSide`）均在 `finally` 显式关闭，未见同类泄漏；`sha256File` 使用 `new FileInputStream(file)` 具有 FD 所有权；但 [runProcess](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L602-L704) 未像 `handleShellStart`（`#L1028`）那样把子进程 stdin 重定向到 `/dev/null` 或显式关闭 `getOutputStream()`，[startU2](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L251-L287) 失败分支销毁子进程时未显式关闭三个关联流，需同步加固。另注意 [android-control/test.ps1](../../../android-control/test.ps1#L63-L191) 只在宿主 JDK 17 上编译纯 Java 类（无 `android.*`），因此无法直接对 `ShizukuUserService.java` 跑宿主单测，必须把 FD 所有权生命周期抽象到纯 Java 可测类。
- **根因 2：各层硬编码超时与工作期限/持久化锁隐患**：
  - 协议：`ShellRequest`（[surface.go](../../../internal/protocol/surface.go#L113-L117)）只有 `reference`、`command`、`root`，无 `timeout`；参考可缺省整型实现见 [KeepaliveRequest](../../../internal/protocol/surface.go#L130-L146) 与 [encode.go](../../../internal/protocol/encode.go#L529-L556)。
  - 引擎：`Config.ShellTimeout = 30s`、[engine.go](../../../internal/engine/engine.go#L105)、[engine.go#L218](../../../internal/engine/engine.go#L218)；`acquireWork` 对 `WorkShell` 固定 `65s`（[operations.go](../../../internal/engine/operations.go#L300)）；`run.DeadlineAt` 初值在 [shell.go](../../../internal/engine/shell.go#L326-L342) 用 `dispatchAt + ShellTimeout`（`30s`），`Prepare` 用 `30s`（`#L352`），`Start` 用 `ShellStartTimeout+20s = 23s`（`#L364`），`Inspect` 用 `8s`（`#L482`），`ReadOutput` 用 `12s`（`#L687`），`Terminate` 用 `8s`（`#L732`），`RemoveDir` 用 `8s`（`#L743`），但均与请求动态预算脱钩；[persistSync](../../../internal/engine/control.go#L811-L835) 先阻塞获取 `e.persistMu.Lock()` 后才检查 `ctx.Err()`，慢存储/异步刷盘争用时可无视 STOP 或 `work_deadline` 卡死派发。
  - `work_deadline` 与 `STOP` 混同：[workRevoked](../../../internal/engine/operations.go#L438-L442) 通过 `workAuthorizedLocked`（`#L473`）把 `work.Ctx.Err() != nil` 一概判为撤销，使 [awaitManagedShell](../../../internal/engine/shell.go#L479) 在预算耗尽无 STOP 时也走 `finishShellRevoked`（`termination=cancelled`、`phase=executed_revoked`）；[freezeWorkLocked](../../../internal/engine/retirement.go#L220) 无条件写 `op.Error = CodeStopped`（`"control_revoked"`）；[applyFrozenResult](../../../internal/engine/retirement.go#L647) 调用 `operationViewLocked` 时丢弃 `ShellView`；`detachWorkLocked`（[retirement.go](../../../internal/engine/retirement.go#L126-L138)）亦未把已派发却在 `work_deadline` 超期的 `e.shell` 迁入 `e.shellOrphan`。
  - 租约：现行只在派发前 `touchSessionLocked(dispatchAt)` 延长一次（[shell.go](../../../internal/engine/shell.go#L326-L342)），结案（`#L753`）不续租；临近到期的长命令会在执行中途因 `housekeeping`（[engine.go](../../../internal/engine/engine.go#L934)）`lease_expired` 被撤权。[Keepalive](../../../internal/engine/keepalive.go#L48) 与 `act`（[act.go](../../../internal/engine/act.go#L105)）直接操作 `session.ExpiresAt`。
  - 传输：`httpapi` 服务器设固定 `WriteTimeout: 90s`（[server.go](../../../internal/httpapi/server.go#L75)），`writeAPIError`（`#L547-562`）写错误前未像 `writeJSONDelivery`（[delivery.go](../../../internal/httpapi/delivery.go#L81-L86)）那样重置写期限；`internal/client` 默认 `defaultTimeout = 90s`（[client.go](../../../internal/client/client.go#L29)）在 `Config.Timeout <= 0` 时覆盖为 90 秒而丢弃了“调用方未显式设置超时”的区分；[cmd/device-mcp/main.go](../../../cmd/device-mcp/main.go#L86) 传 `Timeout: 0` 且 `:144` 无全局 `WriteTimeout`，只要 `client` 对未显式限时的 `Shell` 按请求派生即可自动透传。
- **根因 3：`shell v1` 与外层 `result v4` 逐行耦合及转义缺陷**：
  - [readableShell](../../../internal/mcp/result_text.go#L2027-L2081) 按 `\n` 切片渲染 `output "..."`，其中 [quoteResult](../../../internal/mcp/result_text.go#L202) 直接调用 `jsonv2.Marshal(s)`，**不会转义 `0x7F` (DEL)、`0x80..0x9F` (C1)、`unicode.Cf` 与 `\u2028`/`\u2029`**。
  - 外层 `result v4` 解析/检验实现——[internal/mcp/result_text_test.go](../../../internal/mcp/result_text_test.go#L57-L164)、[scripts/mcp-probe/result_v4.go](../../../scripts/mcp-probe/result_v4.go#L44-L128) 与 [scripts/mcp-probe/result.go](../../../scripts/mcp-probe/result.go#L818-L834)——目前先对整段文本 `strings.Split(text, "\n")` 并逐行禁止空行、行尾空格、字面 `\t` 及以 `end shell`/`end result` 截断块，若直接换成多行裸 `shell v2` 输出会立即误拒合法命令输出。
  - 同时，改动 `internal/mcp/schema.go`（`shell` 参数与描述）直接受 [TestDiscoverySchemaStructureBaseline](../../../internal/mcp/schema_slimming_test.go#L36)、[TestCatalogFingerprintBaseline](../../../internal/mcp/result_parity_test.go#L655)、[TestServerInstructionsAreCallerOriented / TestDiscoveryOmitsObservationInternals](../../../internal/mcp/schema_test.go#L23-L114)（含 discovery 字节预算与禁用词门禁）及 [scripts/mcp-probe/checks.go](../../../scripts/mcp-probe/checks.go#L986) 约束。

### 1.3 为什么直觉会出错

1. **只给命令加 `timeout` 不修 FD**：短 `echo` 与健康检查一样遍历 `/proc/*/stat` 与读小文件，泄漏积累到阈值时无论预算 30s 还是 900s 都会再次卡死整个 `ShizukuUserService`。
2. **只在 Java `finally` 关 `output` 或只在报错时关 FD**：Android `FileInputStream/FileOutputStream(FileDescriptor)` 不拥有底层 FD；且 `installArtifactFromPfd`、`prepareShellCommand` 在 `Os.rename` **前**就需要原子落盘并释放 FD，若等到 `finally` 才关，文件在改名/校验期间仍未释放，且任意提前置 `descriptor = null` 都会使 `finally` 失效，而不清零的重复 `Os.close` 又会在并发 Binder 线程下误关他人复用到的 FD 号。
3. **派发时直接向 `session.ExpiresAt` 写 `T0 + N + 90s` 并想靠“恢复旧值”还原**：一方面会让提前完成（例如 2 秒退出的 `timeout=900` 命令）在失败或漏恢复时留下近 15 分钟常规租期，另一方面“记下旧 `ExpiresAt` 并在结案恢复”会直接抹掉运行期间调用方显式触发的 `keepalive`。
4. **单靠引擎放大 `WorkShell` 而不处理 `httpapi.Server.WriteTimeout`、`client` 与 `persistSync`**：`net/http` 在读完请求头起计 `90s` `WriteTimeout`；`client.New` 未显式设超时也会用 `90s` 截断 `ctx`；`persistSync` 在持锁前不看 `ctx.Err()` 会拖延超时撤权或导致准入后错失释放窗口。
5. **用 `strings.Split(..., "\n")` 直接解析 `shell v2`**：合法的原生 stdout/stderr 本身可以含空行、行尾空格、制表符甚至文本行 `"end shell"` / `"end result"`，外层解析器必须先按 `output_bytes`（或单行 JSON 模式）跨过正文，才能恢复外层行校验。

## 2. 目标与非目标

### 目标（均可判定）

1. **Java FD 零净增且单测可先红**：`ShizukuUserService` 五处 `Os.open` 受管操作（及 `runProcess`/`startU2` 子进程流防御路径）拥有明确且不二次关闭的所有权生命周期；纯 Java FD 辅助类在 `android-control/test.ps1` 上以红先行为证；OnePlus 实机复现同一短脚本 20+ 次后 `/proc/<pid>/fd` 基线零增长、`shell`/`start`/`app find` 全部恢复正常。
2. **全链路统一执行预算与两段式原子续租**：`timeout` 缺省 `60s`、允许 `1..900s` 整数，非法请求一律 `422 invalid_request` 且无副作用；引擎 `WorkShell` 预算为 `N + 90s`、HTTP 写期限延至 `N + 110s`、客户端与手机 MCP 默认等待延至 `N + 150s`（遵守更短调用方 `ctx`/显式配置）；派发前拦截不续租，派发后获得 `T0 + N + 90s` 临时保护，结案/工作期限撤去保护并从 `settleAt` 起向有效原会话补齐 `max(常规 ExpiresAt, settleAt + 120s)` 一次，且不区分撤销与超期时绝不误报 `control_revoked`。
3. **`shell v2` 可逆无损编解码与探针/基线对齐**：常规多行输出去除了每行 `output "..."` 冗余包装，含特殊控制/格式/行段分隔符时以 `output_encoding=json` 单行完整转义输出；`internal/mcp`、`scripts/mcp-probe` 外层与块级双向往返与 JSON 结构化 `shell` 完全等价，且 `schema_test` / `schema_slimming_test` / `result_parity_test` 全部门禁通过。

### 非目标

- 不改变受管 shell 的 UID 身份、root 准入规则、命令长度上限（4096 Unicode 码点）、虚拟屏绑定或与 display 的寻址语义、64 KiB 输出截断规则与合流策略。
- 不改变非 `shell` 工具（`start`/`observe`/`snap`/`wait_for`/`act`/`keepalive`/`end`/`app`/`notify`/`status`/`inspect`/`diagnose`）的请求超时、工作位上限、`O` 消费/有效窗规则及既有响应结构。
- 不改变 STOP / `end` 立即撤权语义及旧 work / UI / shell 最长 5 秒逻辑交接边界。
- 不新增独立异步后台队列或第二份 `shell` 轮询/取消端点，重复 `P`、传输漏收查询 `status(P)` 沿用现有机制。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 最小修补 | 仅修 `ShizukuUserService` FD 泄漏，维持固定 `30s/65s/90s` 与 `shell v1` | 契约零变更，发布范围小 | 长命令仍固定 30s 截断，多行文本继续逐行包裹、控制字符转义不全 |
| R2 可配超时直接写入 `ExpiresAt` | 开放 `timeout` 并调高服务/客户端超时，派发时把 `session.ExpiresAt` 直接推到 `T0+N+90s` 并在结案按快照回退 | 不需维护独立保护截止与 `effectiveExpiresAtLocked` | 早退/异常时污染常规租期，或回退旧快照覆盖期间显式 `keepalive` |
| **R3 两段式临时租期保护 + FD 所有权剥离可测 + 全链路对齐 + `shell v2` 字节成帧** | 修 FD 并抽纯 Java 可测组件；引擎区分派发前保护与派发后单次结案续租并消歧 `work_deadline`；按 `N` 派生 HTTP/客户端期限；升级 `shell v2` 与外层字节游标解析 | 跨 Java/Go/文档/发布，需递增 `contract_version` 与更新 discovery 指纹基线 | 若任一层（HTTP `WriteTimeout`、外层行拆分、discovery 禁用词）未同步对齐仍会在极限边界失败——已纳入本文判据与红测矩阵消除 |

选择 **R3**。理由：R1 无法满足调用方合法长命令预算与文本精简；R2 在并发 `keepalive` 与早退租期上存在天然竞争缺陷；R3 以内存态工作级保护截止解耦“运行中保护”与“结案后 2 分钟常规活动续期”，兼顾并发安全与既有单向消费/唯一权威不变式。若未来需要单条 `shell` 突破 900s（异步后台作业模式），属于独立新机制，不在本提案内拓展。

## 4. 判据

1. **输入契约与严格接入**：
   - `/api/shell` 与 MCP `shell` 的 `timeout` 为可选整型，省略时等效 `60`，显式提供时仅接受 `[1, 900]` 闭区间的整数 JSON number。
   - `null`、字符串、布尔、小数（如 `60.0`/`1.5`）、`< 1`、`> 900`、未知字段、重复键、尾随数据一律返回 `422 invalid_request`，拒绝发生在 `P` 登记、工作位占位与任何续租之前。
   - Go `protocol.ShellRequest` 使用 `Timeout int` + `HasTimeout bool` 与 `EffectiveTimeout() int`，`Encode()` 仅在 `HasTimeout == true` 时输出 `"timeout"` 字段，保持三态与省略语义；`EffectiveTimeout()` 拒绝越界显式值。
2. **两段式临时保护与结案唯一续租**：
   - `Shell` 拿到唯一定序 `WorkShell` 槽（`T0`）起，临时保护上限设为 `T0 + N + 90s`。运行期间 `e.effectiveSessionExpiryLocked()` 恒取 `max(session.ExpiresAt, activeShellProtectionUntil)`，并发 `status`、`keepalive` 响应及控制同步所见 `session.expires_at` 均报告该有效上限；`keepalive` 仍只覆写常规 `session.ExpiresAt`。
   - **派发前拒绝对租期零副作用**：若在越过 `dispatchAt`（即 `persistSync` 落盘完成）**之前**因权限撤销、`device_unavailable`、`root_unavailable`、持久化失败或派发前 `work_deadline` 退场，仅清除临时保护，**绝不延长**常规 `session.ExpiresAt`（避免 `persistSync` 等锁失败却意外白送 2 分钟租期）。
   - **派发后单次原子结案续租**：一旦越过 `dispatchAt`，无论最终以自然退出（0 或非 0）、监管 `timeout`、准备/启动失败、`shell_output_unavailable`、`shell_result_unconfirmed` 还是工作极限 `work_deadline` 结束，只要解除保护前原会话仍处于活动态且在逻辑结算点 `settleAt`（正常取锁内当前时刻 `now`，`work_deadline` 冻结时取 `work.Deadline`）未过有效期限，即在**同一次原子结案**内清除保护、标记已结算并置 `session.ExpiresAt = maxTime(session.ExpiresAt, settleAt + 120s)`。同一 `P` 至多触发一次续租；`keepalive` 若已把常规 `ExpiresAt` 设到更晚时刻则原值保留（提示：早退场景下可见 `expires_at` 会按预期从运行期临时保护 `T0+N+90s` 回落至 `max(常规, T1+120s)`）。
3. **撤权 vs 工作期限消歧**：
   - 仅当真发生 STOP/`end`/会话结束/代次失效时判为撤销（`termination=cancelled` / `CodeStopped` 等现行撤权语义），立刻失效临时保护，不予结案续租。
   - 当会话仍然有效但 `WorkShell` 因达到 `work.Deadline`（`T0 + N + 90s`）先由 `housekeeping` 冻结或 `awaitManagedShell` 观察到超期时，**不得**错用 `CodeStopped` (`control_revoked`) 或伪称用户撤销：派发前超期按 `OutcomeNotExecuted` 冻结并保留非撤销错误码；派发后超期按 `OutcomeUncertain` + `CodeShellUnknown` (`504 shell_result_unconfirmed`) + `ShellView{Termination: unknown}` 冻结，使 frozen 操作视图与 `status(P)` 保持 `shell` 字段完整并将 `e.shell` 转入 `e.shellOrphan`。
4. **Java FD 所有权与宿主可测性**：
   - `ShizukuUserService` 5 处 `Os.open`（含 `installArtifactFromPfd` 与 `prepareShellCommand` 在 `Os.rename` 前、`handleShellReadOutput`、`readSmallFile`、`writeOwnedSmallFile`）在正常、前置校验拒绝、`fstat` 拒绝、流关闭失败与异常各路径下均恰好关闭一次底层 POSIX FD（零泄漏、零二次 `Os.close`）。
   - `ManagedFdStream` 纯 Java 辅助类通过可注入的 FD 操作接口在 `android-control/test.ps1` 宿主 JVM 单测中被反向证明：若按旧方式提前置 `null` 且只关非拥有流则触发 FD 泄漏计数断言失败；启用新辅助类后计数回基线。
5. **`shell v2` 协议与外层闭合往返**：
   - 头行固定字段顺序：`shell v2 termination=<token> exit_code=<int|null> truncated=<bool|null> output_bytes=<uint|null>[ output_encoding=json]`；`output_bytes` 为 `0` 或 `null` 时禁止携带 `output_encoding` 且正文行数为 0；正文含任何 `r < 0x20 && r != '\n' && r != '\t'`（含 `\r`）、`0x7F`、`0x80..0x9F`、`unicode.Is(unicode.Cf, r)`、`\u2028`、`\u2029` 或非有效 UTF-8 时**必须且仅在此时**启用 `output_encoding=json`，并用独立 JSON 字符串转义函数确保字面输出中不出现上述字符与原始换行；非 `shell v2` 与结构化输出语义完全不变。
   - `result v4` 外层文本检验在遇到 `shell v2` 时严格按 `output_bytes`（或 `output_encoding=json` 单行）+ 约定换行规则（原始正文末字节为 `\n` 时不加补位 LF，否则补 1 字节仅供分帧 LF）推进字节游标，然后再校验可选 `output_error <compact-json>` 与闭环标记 `end shell`，随后才恢复外层行校验，确保正文含空行、行尾空格、`\t`、`end shell`、`end result` 均能无损还原且与结构化 `shell` 逐字节相等。

## 5. 算法

### 5.1 从接纳到结案：两段式工作、临时租期保护与 `work_deadline` 消歧

设请求规范化超时为 `N ∈ [1, 900]`（默认 60），工作槽总时限为 `W = N + 90s`，派发时刻（`persistSync` 落盘后准备进设备前）为 `dispatchAt`。

```text
T0  acquireShellWork(op, N+90s)
    ├─ 锁内分配唯一 WorkShell，deadline = T0 + N + 90s，暂存 work.ProtectionUntil = deadline
    ├─ [派发前阶段 < dispatchAt]
    │   ├─ 校验 workAuthorized / deviceReady / rootAvailable：失败 => 撤除 ProtectionUntil，不续期，释放 work
    │   ├─ ledgerRecordLocked + persistSync(persistCtx)：persistCtx 取 min(3s, work.Ctx) 且锁等待响应 ctx.Done()
    │   │   └─ 若 STOP/撤销 或 work_deadline 或 IO 失败 => 撤除 ProtectionUntil，不续期，按撤销/未执行释放 work
    │   └─ 成功落盘 => 跨过 dispatchAt：写入 run.DeadlineAt 初值 = dispatchAt + 30s(Prepare) + 23s(Start) + N
    │
    ├─ [派发后阶段 >= dispatchAt]（后续设备 RPC 均受 work.Ctx 约束）
    │   ├─ PrepareManagedShell (<=30s)：若确定失败 => 跳入 [原子结案(not_executed/start_failed)]
    │   ├─ StartManagedShell (<=23s)：
    │   │   ├─ 明确成功 => 锁内更新 run.DeadlineAt = startEvidenceAt + N；通知控制端与账本
    │   │   └─ 未确认 => run.DeadlineAt 收敛为 min(now, dispatchAt+53s) + N，跳入 [原子结案(uncertain)]
    │   └─ awaitManagedShell：周期 inspect (min(8s, work.Ctx)) 至退出或到期/撤销
    │       ├─ 收到退出证据 => ReadOutput (min(12s, work.Ctx)) [+ 输出错独立记入 OutputError]
    │       │   └─ RemoveDir (min(8s, work.Ctx)) => 跳入 [原子结案(executed/exited)]
    │       ├─ runner 超时到达 => TerminateRun (min(8s, work.Ctx)) [+ ReadOutput / RemoveDir]
    │       │   └─ 明确终止 => [原子结案(executed/timeout)]；终止未决 => [原子结案(uncertain)]
    │       └─ wait 被 work.Ctx 终止 => 区分 work.Revoked(STOP/end/代次) 与 work_deadline：
    │           ├─ 若已被撤销 => 按撤权路径收尾，不续期，移交 shellOrphan / 清理
    │           └─ 若为 work_deadline 且未冻结 => settleAt = min(now, work.Deadline) 跳入 [原子结案(uncertain)]

[原子结案 settleShellWorkLocked(work, settleAt, outcome, err)]
  if work.Settled { return } // 幂等守卫：确保至多结算一次
  1. validBeforeLift := e.session != nil && e.session.SessionID == work.SessionID &&
                        e.session.State == SessionActive && !e.workRevokedLocked(work) &&
                        !settleAt.After(e.effectiveSessionExpiryLocked())
  2. work.Settled = true
  3. 清除当前工作的临时保护（effectiveSessionExpiryLocked 仅返回常规 ExpiresAt）
  4. if validBeforeLift {
       e.session.ExpiresAt = maxTime(e.session.ExpiresAt, settleAt.Add(e.cfg.SessionTTL)) // +120s
     }
  5. 提交 op 结果（保留 op.Shell）并释放或脱离 work；持久化解/退场按现有规则落盘。

[housekeeping 定序（engine.go#L920）]
  Step A (先于 sessionBeforeDeadline): 对尚未撤销且已达工作极限的超期 WorkShell (now >= work.Deadline && !work.Revoked) 执行 detachWorkLocked(work, "work_deadline", now)（已撤销者维持既有撤权分支收口）
    ├─ 若尚未跨过 dispatchAt：清除保护（不续期），冻结为 OutcomeNotExecuted + 非撤销错误（非 CodeStopped）
    └─ 若已跨过 dispatchAt：调用 settleShellWorkLocked(work, work.Deadline, ...)，令 ExpiresAt = max(常规, work.Deadline+120s)；
       若原工作处于已派发未确信状态，将 e.shell 迁入 e.shellOrphan（保留既有 run.DeadlineAt）并持久化，
       冻结 op 为 OutcomeUncertain / CodeShellUnknown / Shell{Termination: unknown}（同步保留 op.Shell 供 status(P) 与重放读取）。
  Step B: 若 now > e.effectiveSessionExpiryLocked()，才执行 revokeSessionLocked("lease_expired")。
```

- **时间轴示例（验证常规租期、保护、早退、`keepalive` 与极限冻结）**：
  - `12:00:00` 常规租期剩 `1 分钟`（到 `12:01:00`），接纳 `shell(timeout=900)` => 保护到 `12:16:30`，运行中 `status`/`keepalive`/`control` 报 `expires_at = 12:16:30`；
    - 情形 A（早退）：`12:00:05` 结束 => 撤保护、按 `12:00:05 + 120s` 将 `ExpiresAt` 置 `12:02:05`（此后 `status` 见 `12:02:05`）；
    - 情形 B（并发 `keepalive`）：`12:01:00` 调用 `keepalive(duration_minutes=25)` 将常规 `ExpiresAt` 设为 `12:26:00` => 运行中有效期限仍取 `12:26:00`，`12:15:08` 以 `uncertain` 结案时保留更长的 `12:26:00`；
    - 情形 C（贴近常规到期运行）：`12:00:59` 发起 `persistSync`，即便 `persistSync` 等锁 `2s` 跨过 `12:01:00`，因临时保护有效，`housekeeping` 不会在 `persistSync` 中途误判 `lease_expired`；若 `persistSync` 在 `dispatchAt` 前失败，则清保护并令 `ExpiresAt` 仍停留在 `12:01:00`，随后立即进入 `lease_expired`（对派发前失败零续期）。
    - 情形 D（触及硬顶 `work_deadline = 12:16:30`）：`12:16:31` `housekeeping` 先运行 `detachWorkLocked`，以 `work.Deadline (12:16:30)` 结算续期至 `12:18:30`，冻结 P 为 `504 shell_result_unconfirmed` / `termination=unknown`，然后将 `e.shell` 转入 orphan，原会话仍保持活动状态至 `12:18:30`。

### 5.2 超时传递、有界持久化、`latestStart` 屏障与 Java FD 所有权

1. **有界互斥持久化 `persistSync(ctx)`**：将 `Engine.persistMu sync.Mutex` 替换为可响应 `ctx.Done()` 的 1 槽信号通道（或带取消等待的互斥包装器）。调用方在 `ctx.Err() != nil` 或阻塞等待上个异步/恢复写盘超过 `ctx` 时立即放弃持锁并返回 `ctx.Err()`，严禁 STOP 或 `work_deadline` 发生后继续等待并错进入 `dispatchAt`。
2. **动态 `run.DeadlineAt`（`latestStart + N`）与旧账本兼容性**：
   - `dispatchAt` 时计算最迟可能启动时间 `latestStart = dispatchAt + 53s`（`Prepare 30s + Start 23s`），将持久化账本 `run.DeadlineAt` 初值置为 `latestStart + N`；`StartManagedShell` 确认已启动后按 `startEvidenceAt + N` 重设（避免快速启动后屏障多等 53s）；`StartManagedShell` 失败且不确定时取 `min(now, latestStart) + N`。因此任何时刻 `shellBarrierLimit = run.DeadlineAt + ShellConfirmTimeout(5s) + 3s <= dispatchAt + 61s + N < T0 + N + 90s`，保证 `Shell` 主流程绝不反超工作截止。历史 v5 账本若存在 `DeadlineAt.IsZero()`，继续按现有 `run.StartedAt + 30s` 回退并由 `shell_recovery.go` 正常回收。
3. **HTTP / Client / MCP 全链路等待预算**：
   - `internal/httpapi`：`http.Server.WriteTimeout` 维持全局 `90s`。`s.shell` 在完成 Token 鉴权、投递占位并经严格 `DecodeShell` 取得 `N` 后，立即调用 `http.NewResponseController(w).SetWriteDeadline(now + N + 110s)`（对测试桩 `http.ErrNotSupported` 安全忽略）；写入成功响应 (`writeJSONDelivery`) 与写入错误 (`writeAPIError` 统一走 `deliveryDeadline` 保护) 均把写死线收敛至 `min(now + 15s, shellWriteDeadline)` 并在退出 handler 前调用 `SetWriteDeadline(time.Time{})` 复位，杜绝长死线残留到后续 HTTP Keep-Alive 请求。
   - `internal/client`：`Client` 记录 `explicitTimeout = cfg.Timeout > 0`。`!explicitTimeout` 时普通工具维持 `90s` 默认上限，`Client.Shell()` 动态派生 `time.Duration(req.EffectiveTimeout())*time.Second + 150s`（覆盖 `httpapi` `N+110s` 与本地/ADB 读写波动）；`explicitTimeout` 时恪守调用方指定的 `cfg.Timeout`。同时恒以调用方传入 `ctx` 较早者及底层 `HTTPClient.Timeout` 为硬上限。
   - `cmd/device-mcp`：`main.go#L86` 本身不设 `Timeout` 且 `:144` HTTP 服务器不设 `WriteTimeout`，无需新增人为上限即可通过 `client` 透传 `N + 150s` 至宿主（受宿主 MCP 客户端自身超时与显式 `notifications/cancelled -> end(P)` 控制）。
4. **Java 纯单测 FD 所有权模型与 5+2 处修复**：
   - 在 `com.mobileuse.vnext.shizuku` 包新增纯 Java（零 `android.*` 引用）辅助类 `ManagedFdStream`：持有明确所有权标记与单一 `close()` / 幂等静态收尾方法。典型规则如下：
     - 读/写场景分别以“先保存原始句柄 -> 构造非拥有流 -> 先 `close(stream)` 后显式调用 `fdOps.close(rawFd)` 并**先原子取局部引用再清零字段**”执行；若流构造或流关闭抛异常，仍确保 `fdOps.close(rawFd)` 执行且仅执行一次（永不因流包装后置 `null` 而泄漏，亦绝不因先关后 `finally` 再次关闭引发 POSIX FD 号重用误杀）。
     - **预先提交重命名约束**：`installArtifactFromPfd`（`#L847-850`）与 `prepareShellCommand`（`#L975-978`）必须在 `Os.rename` **之前**调用拥有权闭环同时关闭 `FileOutputStream` 与原始 `FileDescriptor`（`Os.fsync` -> `closeStreamAndFd()` -> `Os.rename` -> `Os.chmod`），`finally` 仅作为前置检查失败、异常抛出的兜底闭合。
     - `handleShellReadOutput`、`readSmallFile`、`writeOwnedSmallFile` 在流读写完成退出（`finally`）前通过同一拥有权闭环释放流与原始 `FileDescriptor`。
     - 兄弟加固：`runProcess`（`#L602-704`）显式重定向子进程输入到 `/dev/null`（对齐 `handleShellStart#L1028`）或在失败/`finally` 中安全关闭 `getOutputStream()`；`startU2`（`#L251-287`）异常 `destroy` 前/后显式关闭 `getInputStream()`/`getErrorStream()`/`getOutputStream()`。

### 5.3 MCP `shell v2` 文本协议、JSON 转义与 `result v4` 字节游标解码

1. **头行闭合语法**（单行，空格分隔，严格固定顺序，不含多余前导/尾随空白）：
   ```text
   shell v2 termination=<t> exit_code=<int|null> truncated=<bool|null> output_bytes=<uint|null>[ output_encoding=json]
   ```
   - `termination`：沿用闭合 `ShellView.Termination` 词表（`resultToken` 非空枚举）；
   - `exit_code`：十进制整数或 `null`；
   - `truncated`：`true`、`false` 或 `null`；
   - `output_bytes`：`null` 或无符号十进制整数（`0` 或正整数，不得带 `+`/`-` 或前导无效格式），**始终代表解码还原后的 UTF-8 原始字节数**；
   - `output_encoding`：可选尾部字段，仅当 `output_bytes` 为**正整数（`> 0`）**且文本包含需要逃逸的字符时出现，唯一合法值为 `json`；`output_bytes=0` 或 `output_bytes=null` 时严禁出现 `output_encoding`。
2. **模式选择与专职 JSON 转义规则（消除 `quoteResult` 漏转义）**：
   - 定义判定 `needsJSONOutputEncoding(s string) bool`：若 `!utf8.ValidString(s)`，或存在任意码点 `r` 满足 `(r < 0x20 && r != '\n' && r != '\t')`（含 `\r`）、`r == 0x7F`（DEL）、`(0x80 <= r && r <= 0x9F)`（C1）、`unicode.Is(unicode.Cf, r)`（格式字符如 ZWJ `U+200D`、BOM `U+FEFF`、Tag `U+E0001..U+E007F`）、`r == 0x2028 || r == 0x2029`（Unicode 行/段分隔符），则返回 `true`；其余所有普通字符（含空行 `\n\n`、行尾空格、字面 `\t`、全量 Unicode 文本）一律走裸字节模式。
   - **裸字节模式**（`output_bytes = N > 0`，无 `output_encoding`）：头行 `\n` 后紧跟 `N` 字节原始 UTF-8 `output`。若 `output[N-1] == '\n'`，不再插入额外换行，紧接即进入后缀行；若 `output[N-1] != '\n'`，仅额外写入 **1 字节** 仅用于分帧的 `\n`（解码时丢弃，不计入 `output`）。示例（`output="alpha\nbeta\n"`, `N=11`, 末字节已是 `\n`）：
     ```text
     shell v2 termination=exited exit_code=0 truncated=false output_bytes=11
     alpha
     beta
     end shell
     ```
   - **JSON 字符串模式**（`output_bytes = N > 0` 且 `output_encoding=json`）：头行 `\n` 后紧跟**单行**严格 JSON 字符串（末尾带 1 个 `\n`）。`quoteShellJSON` **不得**直接复用仅调用 `jsonv2.Marshal` 的 `quoteResult`（因 `jsonv2.Marshal` 不转义 `0x7F`、`0x80..0x9F`、`Cf`、`\u2028`、`\u2029`），必须手写按码点扫描转义：处理 `\"`、`\\`、`\n`、`\r`、`\t`、`\b`、`\f`，其余 `< 0x20`、`0x7F`、`0x80..0x9F`、`unicode.Cf`、`\u2028`、`\u2029` 一律输出小写十六进制 `\uxxxx`（超出 BMP 的 `Cf` 码点写 UTF-16 代理对 `\ud8xx\udcxx`），保证结果线文本无任何原始控制/格式/分隔字符且严格单行。示例（`output="a\r\nb\x7fc"`，解码 UTF-8 长 `6 B`）：
     ```text
     shell v2 termination=exited exit_code=0 truncated=false output_bytes=6 output_encoding=json
     "a\r\nb\u007fc"
     end shell
     ```
   - **空串与缺失**（`output_bytes=0` / `output_bytes=null`）：无任何正文行，头行 `\n` 后直接接可选 `output_error` 与 `end shell`。
3. **块尾、`output_error` 与 `result v4` 外层字节游标**：
   - 正文与可选分帧换行之后、闭合行 `end shell` **之前**，若 `shell.output_error` 存在，输出最多一行 `output_error <compactResultJSON>`，最后以字面行 `end shell` 收口；未认识的额外成员继续在 `end shell` **之后**按既有 `json v1 path="/shell/..." value=...` 规则输出。
   - **外层解析器改造**：`internal/mcp/result_text_test.go`（`decodeResultTextV4`）、`scripts/mcp-probe/result_v4.go`（`decodeResultText`）与 `scripts/mcp-probe/result.go`（`resultBlockText`）停止对整份返回先做无差别 `strings.Split(text, "\n")` 并全篇拒绝空行/`\t`/行尾空格/提前遇 `end shell` 停顿。解析改为**维护字节游标 `pos`**：平时逐行验证无 `\r`、无空行、无 `\t`、无行尾空格；遇 `shell v2 ` 头行后按模式消费：
     - `null` / `0`：直接验证无正文并解析后续 `output_error` 与 `end shell`；
     - 裸模式 `N > 0`：校验 `pos+N <= len(text)`、切片为合法 UTF-8 且 `!needsJSONOutputEncoding(slice)`；若 `slice[N-1] != '\n'` 则消费并校验 `text[pos+N] == '\n'`（`pos += N+1`），否则 `pos += N`；正文内含字面 `"\t"`、空行、行尾空格、`"end shell"`、`"end result"` 均被字节偏移原样吞并，绝不误触发外层行规则或提前封块；
     - JSON 模式 `N > 0`：读取至下个 `\n` 的单行，做严格 JSON 字符串解码，校验解出字节长 `== N` 且 `needsJSONOutputEncoding(decoded) == true`；
     - 接着消费可选 1 条 `output_error <json>` 与必选 `end shell\n`，随后从新游标 `pos` 恢复 `result v4` 既有行级检验直到 `end result`。

## 6. 实现方案

### 6.1 接口与文件

| 文件 / 模块 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ManagedFdStream.java`（新增）与 `android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ManagedFdStreamTest.java`（新增） | 抽离纯 Java 可测 FD 所有权开关辅助器与 `FdOps` 接口，校验一次打开、流关闭+唯一 `Os.close`、重复关闭保护；接入 `android-control/test.ps1` 跑红前反证与回归 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java` | 用 `ManagedFdStream` 修复 5 处 `Os.open`（`#L818`, `#L953`, `#L1138`, `#L1430`, `#L1484`），确保 `installArtifactFromPfd` 与 `prepareShellCommand` 在 `Os.rename` 前释出流和 POSIX FD；补充 `runProcess` stdin 重定向/流闭环与 `startU2` 失败流闭环 |
| `internal/protocol/{requests.go,surface.go,encode.go}` 及协议单测 | 新增 `MinShellTimeoutSeconds=1`、`MaxShellTimeoutSeconds=900`、`DefaultShellTimeoutSeconds=60`；`ShellRequest` 扩充 `Timeout`/`HasTimeout`/`EffectiveTimeout()`；`DecodeShell` 与 `Encode()` 严格校验与三态编码 |
| `internal/engine/{engine.go,operations.go,shell.go,retirement.go,keepalive.go,control.go}`、`internal/android/shell.go` 及引擎单测 | 设默认 `ShellTimeout=60s` 与 `ShellWorkMargin=90s`；拆分 `WorkShell` 派发前/后阶段及 `ProtectionUntil`；改造 `persistSync` 为可响应 `ctx.Done()`；按 `dispatchAt+53s+N`/`startEvidenceAt+N` 更新 `run.DeadlineAt` 并裁剪各段 RPC 上下文；区分 `work.Revoked` 与 `work_deadline`，修正 `detachWorkLocked`/`freezeWorkLocked`/`applyFrozenResult`/`operationViewLocked`（不误报 `CodeStopped`，迁移 `e.shellOrphan`，保留 `op.Shell`） |
| `internal/httpapi/{server.go,delivery.go}`、`internal/client/client.go`、`cmd/device-mcp/main.go` 及单测 | `s.shell` 解码后用 `ResponseController.SetWriteDeadline(now+N+110s)` 并在出口/错误时限 `15s` 后清零；`client` 区分未显式配置（`Shell` 用 `N+150s`，其余 `90s`）与显式 `Config.Timeout`；确认 `device-mcp` 继承行为 |
| `internal/mcp/{schema.go,server.go,result_text.go}` 及 `schema_test.go`, `schema_slimming_test.go`, `result_parity_test.go`, `result_text_test.go`, `result_text_v4_test.go`, `result_manifest_test.go`, `server_test.go`, `tree_text_test.go` | `shell` 工具新增 `timeout` schema 与 caller 描述（通过禁用词与字节预算检验，描述中使用 `observe` 而非禁用词 `observed`）；`readableShell` 输出 `shell v2` 与专职 `quoteShellJSON`；升级 `decodeResultTextV4` 字节游标解析与测试断言；更新 pure Schema SHA-256 与 catalog 指纹基线 |
| `scripts/mcp-probe/{result_v4.go,result.go,result_text.go,checks.go,probe_test.go}` | 升级探针 `decodeResultText`/`resultBlockText`/`decodeShellBlock`/`writeFakeShell` 与 `shell v2 ` 校验，补充多行/控制字检查；保持 `-timeout` 默认 180s |
| `release/versions.json`、生成版本文件与 §6.5 所列 `docs/` | 由单一版本源递增契约与发行版本后运行 `scripts/generate-version.ps1` 并核验文档 |

### 6.2 配置与取值

| 边界 | 现行值 | 本提案公布值与依据 |
| --- | --- | --- |
| 受管命令监管预算 `N` | 固定 `30s`（`engine.Config.ShellTimeout`） | 省略为 `60s`，显式为 `1..900s` 整型；同一规范化 `N` 透传给 `runner` `-timeout` 与服务 wait |
| 引擎工作位 `WorkShell` 与临时保护 | 固定 `65s`（`operations.go#L300`） | `T0 + N + 90s`。余量基线：`LedgerTimeout (3s)` + `Prepare (30s)` + `Start (23s)` + `ReadOutput (12s)` + `Terminate (8s)` + `RemoveDir (8s)` = `84s` + `6s` 调度与 `Inspect` 缓冲（可通过测试注入缩短余量时钟） |
| 裸 HTTP `WriteTimeout` / 响应交付 | 固定 `90s` 全局 `WriteTimeout` + `15s` `deliveryDeadline` | `s.shell` 在授权与严格解码后调高本请求 `SetWriteDeadline(now + N + 110s)`（比引擎工作多 20s 覆盖读写队列）；写响应/错误收敛至 `min(now+15s, shellWriteDeadline)` 并在出口复位 |
| Go 客户端与手机 HTTP MCP | `defaultTimeout = 90s`；`device-mcp` 不传 `Timeout` | 未显式配置 `Config.Timeout` 时，`Shell()` 使用 `N + 150s`（覆盖 HTTP `N+110s` + 客户端/ADB 往返），非 `shell` 维持 `90s`；显式 `Config.Timeout > 0`、更短 `ctx` 与 `HTTPClient.Timeout` 优先 |
| 普通结案续租 | 仅派发边界 `touchSessionLocked(dispatchAt)` 续 `120s` | 派发前拒绝零续租；派发后单次原子结案置 `ExpiresAt = max(常规, settleAt + 120s)`；`SessionTTL` 维持 `120s` |
| 设备 `Shizuku` 单次 RPC 超时 | `MAX_RUN_TIMEOUT_MS = 30000ms`（`ShizukuBridgeRules`） | 保持不变。`shell` `runner` 异步独立运行，Prepare/Start/Inspect/ReadOutput/Terminate/Remove 每次单跳 RPC 均 <= 30s，且各阶段由引擎 `work.Ctx` 与阶段超时共同约束 |

### 6.3 日志与可观测性

- 继续沿用 `internal/eventlog/log.go` 白名单字段（`root`, `termination`, `exit_code`, `truncated`, `ms`, `bytes`, `code`, `reason`, `phase`, `outcome` 等），沿用 `shell.dispatch`、`shell.finish`、`shell.uncertain` 及工作脱离事件；**不**向日志、`Details` 或恢复账本写入命令正文、stdout/stderr 内容、工作路径或异常原始字符串。
- 可观测验证依托受控 `status(P)`、`status({})`、`diagnose`、控制端同步及实机 `/proc/<pid>/fd` 聚合采样。

### 6.4 与既有不变式的关系

| 不变式 | 影响与保持方式 |
| --- | --- |
| **唯一权威 (`internal/engine`)** | HTTP、客户端与 MCP 仅做参数严格拒绝、等待期限匹配与文本投影，会话租期、保护生效/撤除、`P` 与撤权/超期判别完全保留在 `internal/engine` |
| **STOP 不等待 & 5s 交接** | STOP / `end` 立即触发 `work.Revoked = true`，使临时保护与 `persistSync` 锁等待立即失效且不触发结案续租；5 秒逻辑交接与 orphan 物理清理语义保持不变 |
| **O 单向消费 & 唯一工作位** | 唯一普通工作位继续对并行请求立即 `409 device_busy`；`shell` 仍为无参考树依赖工作（不认领/不退回 O，O 有效期与保号不变） |
| **状态锁短小 & 条件化提交** | 锁内仅改内存字段（`ProtectionUntil`、`ExpiresAt`、`Settled`、`e.shellOrphan`），所有 `persistSync` / `Os` / RPC 都在锁外执行，提交前复核会话、代次、归属与期限 |
| **严格接入 & 三态与省略** | `ShellRequest` 使用 `HasTimeout` 严格区分省略与赋值，拒绝未知键/重复键/`null`/浮点数，保持 `/api/*` 与 MCP schema 对齐 |
| **事实分层 & 单一版本源** | 区分派发前未执行、执行退出/超时、终端输出失败、HTTP 交付超时与会话寿命；`release/versions.json` 为唯一版本入口，不散落手改常量 |

### 6.5 契约与文档影响

需在实现落地时同步更新以下正式文档（变更提交前须经独立只读文档审计 subagent 检出 `clean` 结论）：
- `docs/interface.md`（`#L2028-2103, L2221` 附近 `/api/shell` `timeout` 参数、严格错误与结案租期说明）
- `docs/architecture.md`（`#L807-826` 受管 shell 执行预算、两段式保护及 `work_deadline` 收尾）
- `docs/control-protocol.md`（控制端同步所见 `session.expires_at` 为当前有效上限）
- `docs/client.md`（`Client.Shell` 默认 `N + 150s` 与显式 `Config.Timeout` 行为区分）
- `docs/mcp.md`（`shell` 工具 `timeout` 描述、`shell v2` 文本块规范、转义规则及调用方等待提示）
- `docs/integration.md`（长命令宿主调用预算与 HTTP `SetWriteDeadline` 说明）
- `docs/runbook.md`（`#L99` `shell_pending` 屏障说明同步新 `deadline_at` 初值语义及 FD 异常排查边界）
- `docs/release.md`（递增后发行与契约号对应规则）

## 7. 预期效果与能力边界

### 7.1 能治什么

- 彻底根治 `ShizukuUserService` 5 类 `Os.open` 场景每次受管/检测调用积累 FD 直至崩溃的系统性故障。
- 合法长耗时 Android shell 操作可在 `1–900s` 内被端到端准确监管，不再于 `30s/65s/90s` 被半路截断，也不会因运行中常规租期到点而被 `lease_expired` 误杀或因为工作超时误标 `control_revoked`。
- 有效消除 `shell v1` 多行输出每行的 `output "..."` 冗余外壳与特殊字符未转义问题，同时保留 100% 可逆往返解析。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 外部 Agent / MCP 宿主 / 中间代理先于 `N + 150s` 取消 HTTP 请求 | 传输主动中断归宿主自身策略控制；服务按原工作继续受管收敛，调用方事后以原 `P` 调 `status(P)` 查真实事实 |
| 进程在 STOP 或超时后仍未返回退出证据 | Android 命令终止受内核/进程树权限与信号延迟约束，无完整退证时事实必须诚实保留 `termination=unknown` (`shell_result_unconfirmed`) |
| 输出超过 `shell` 最大保留前缀 | 仍按现有 64 KiB 截断并立 `truncated=true`，不改为流式无限拉取 |

### 7.3 成本

- 用户允许发出长达 900s 的 `shell` 会更长时间占用设备唯一普通工作位（期间普通操作返回 `device_busy`，但只读 `status` 与 STOP/`end` 始终不受阻）。
- `persistSync` 改为可取消等待引入极小并发信号开销；`quoteShellJSON` 在触发转义路径做单遍 rune 扫描；常规文本输出净体积显著下降。

## 8. 验证计划

### 8.1 单元测试（含先红反向对照）

| 用例组 | 期望 |
| --- | --- |
| **Java FD 先红用例 (`ManagedFdStreamTest`, 运行于 `android-control/test.ps1`)** | 通过模拟 `FdOps` 计数未关闭 POSIX FD：按旧逻辑“封装流后立即 `fd=null` 且仅关非拥有流”复现泄漏（连续 10 次读/写后活跃 FD += 10），先红 fail；改用 `ManagedFdStream` 后在正常读写、提前返回、`fstat`/校验拒绝、`Os.rename` 前释出、流关闭异常等各分支活跃 FD 严格归零且重复关闭次数为 `0` |
| **协议严格接入与编码 (`internal/protocol`)** | `DecodeShell` 省略 `timeout` 得 `HasTimeout=false`/`EffectiveTimeout()==60`；1/60/900 正常；`null`/0/-1/901/1.5/`"60"`/`true`/重复键/未知键全部 `422 invalid_request`；`ShellRequest.Encode` 仅在 `HasTimeout` 写 `"timeout"` 且拒绝非法值 |
| **引擎派发前/后保护、结案续租与 `work_deadline` 消歧 (`internal/engine`)** | 缩短 `ShellWorkMargin`/时钟测试：(a) 临近常规到期在 `persistSync` 等待（验证可取消不卡死）或派发前因 `device_unavailable`/`root_unavailable`/持久化错误退场 => `ExpiresAt` **不延长**并正常走后续到期；(b) 跨过 `dispatchAt` 后以早退/非零退出/`timeout`/`start_failed`/`output_error`/`uncertain` 结案 => 保护撤除且常规仅补齐到 `settleAt+120s` 一次；(c) 运行中 `status`/`keepalive`/`control` 见到 `T0+N+90s`，期间显式长 `keepalive` 不被结案覆盖，早退后可见 `expires_at` 正确回落至 `max(常规, T1+120s)`；(d) 跑至 `work_deadline` 无 STOP 时冻结为 `504 shell_result_unconfirmed` + `termination=unknown` + `op.Shell` 保留并转 `shellOrphan`（**绝对非 `CodeStopped`**）；(e) 真实 STOP/`end`/替换会话/重放 P 下零越权续租；(f) `run.DeadlineAt` 含 `dispatchAt+53s+N`、`Start` 后收敛及历史零 `DeadlineAt` 30s 兼容 |
| **HTTP 与客户端期限 (`internal/httpapi`, `internal/client`)** | 缩短 `WriteTimeout` 校验长 `Shell` 因 `ResponseController.SetWriteDeadline` 不在原 90s 断开；422/错误写保护在出口置 `time.Time{}` 不污染复用的下一 HTTP 请求；`client` 未设 `Timeout` 时 `Shell` 用 `N+150s` 而 `Observe` 仍用 `90s`；显式 `Config.Timeout` 与较短 `ctx` 胜出 |
| **MCP Schema、Discovery 基线与 `shell v2` 往返 (`internal/mcp`, `scripts/mcp-probe`)** | `TestDiscoverySchemaStructureBaseline`、`TestCatalogFingerprintBaseline`、`TestServerInstructionsAreCallerOriented`（无禁用词且字节在预算内）全部通过；`shell v2` 与 `decodeResultTextV4`/`decodeResultText`/`resultBlockText` 双向验证空串、`null`、多行、无末尾 LF、含 `"\n\n"`/行尾空格/`"\t"`/`"end shell"`/`"end result"`/CJK/Emoji、含 `\r`/`\x00`/`\x7f`/`\u0085`/`\u200d`/`\u2028`/`\u2029`/`U+E0001`（必开 `output_encoding=json` 且字面不含未转义控制/格式字）、带 `output_error` 与额外 `/shell/extra` 字段，以及 `output_bytes` 越界/无 `end shell`/空值带 `output_encoding` 必拒用例 |

### 8.2 实机/系统级（含三项发布交付，`AGENTS.md` §19）

1. **APK 验证与覆盖安装**：主代理按 `release/versions.json` -> `scripts/generate-version.ps1` -> `scripts/build-release.ps1` 构建并核对签名/工具指纹后，经 `scripts/verify-manifest.ps1` 核验清单，在 OnePlus 设备执行**同签名覆盖安装单 APK**（含手机 HTTP MCP、完整保留 App 私有数据与已有配对）；启动 App 并由用户按指引打开 MCP。
2. **先红场景实机闭环（同一 UID 2000 UserService PID）**：
   - 记录基线 `/proc/<pid>/fd` 计数 -> 复现原报告中短管道及 `curl -i` -> 串行执行 **>= 25 次**短 `shell`（涵盖 `exit=0`、非零退出、文件读、进程态检索）-> 核查中途及末次 `/proc/<pid>/fd`（含 `/proc/*/stat` 分类计数）回归基线，`shell`/`start`/`app find` 全绿。
3. **超时预算、跨 65/90s 长命令、`work_deadline` 与租期实机闭环**：
   - 省略 `timeout` 执行 `sleep 35`（验证默认 60s 下自然 `exited/0`）；
   - 经手机 HTTP MCP 执行 `timeout:120` 的 `sleep 95`（实打实跨越原 65s 与 90s 硬顶并收到正常结果）；
   - 执行 `timeout:2` 的 `sleep 10` 验证 `termination=timeout` 且后续 `echo` 立即正常；
   - 临近常规租期执行 `timeout:300` 的短命令及并发 `keepalive`，通过 `status({})` 与结案响应核对运行期与结案后 `expires_at` 演化；在长命令执行期触发 STOP 验证立即撤权与收尾不续租。
4. **Windows `build/mcp-probe.exe` 替换与双转发独立验证**：
   - 由同一源码提交构建 `build/mcp-probe.exe`，用 `scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单；经 `adb forward` 同时转发手机设备服务端口与 HTTP MCP 端口后运行独立探针（常规 `-timeout 180s` 核对工具目录、两份清单指纹及 `shell v2` 多行/结构化往返）。依赖方 Agent 的重连与配置更新由用户单独完成，记录中将明确区分磁盘替换、独立探针验证与依赖方切换。

### 8.3 记录

实施后所有实际命令行、提交 hash、环境信息、OnePlus `/proc/<pid>/fd` 前后对照与 `test-nonengine.ps1` / `test-engine.ps1` / `android-control/test.ps1` / `mcp-probe` 原始结果写入 `maintenance/verification/managed-shell-reliability.md`（并关联 [先红复现记录](../../verification/managed-shell-fd-leak-oneplus.md)）。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 交付范围 | 单一提案合并解决 Java FD 泄漏、`shell` 调用级超时与两段式保护、HTTP/Client 对齐及 MCP `shell v2` |
| 超时参数 | `timeout` 可选整型：`1..900`，省略默认 `60`，非法严格 `422 invalid_request` |
| 租约保护与 `work_deadline` | 派发前零续租；派发后获 `T0+N+90s` 保护并在单次结案/工作极限撤除同时按有效常规租期补齐 `settleAt+120s`；严格区分撤销与工作期限 |
| `shell v2` 与 JSON 回退 | 原生多行按字节数成帧，仅在遇特定控制/格式/行段分隔符或无效 UTF-8 时启用 `output_encoding=json` 与全量小写 `\uXXXX` 转义 |
| 版本号增量 | 用户确认实施时统一递增为 `contract_version: 37 -> 38`、`release_version: 0.48.0 -> 0.49.0`、`android_version_code: 50 -> 51`（仅改 `release/versions.json`，其余脚本生成） |
| 提案审阅与落盘范围 | 本修订版已由用户指定当前主代理作为审核员逐项对照源码核验并修订；用户确认免去额外提案子代理复检，且本轮不开启施工，先行提交提案文档与前期 OnePlus 复现记录 |

### 9.2 未决

无未决项。当前状态保持“提案，未实现”，后续施工回合直接按 §9.1 已定口径推进，并在改动 `docs/` 时按 `AGENTS.md` 第 15 条完成独立只读文档审计。

## 10. 实施顺序

1. **按已定口径启动施工**：以 §9.1 已冻结的判据与版本号（`contract_version=38`、`release_version=0.49.0`、`android_version_code=51`）及 [OnePlus 先红复现](../../verification/managed-shell-fd-leak-oneplus.md) 为基线直接开展实施。
2. **Java 先红与 FD 修复**：新增 `ManagedFdStream` 与 `ManagedFdStreamTest`，运行 `android-control/test.ps1` 验证旧逻辑必红；改造 `ShizukuUserService` 5 处 `Os.open`（含提前至 `Os.rename` 前释出）与 `runProcess`/`startU2` 子进程流防御。
3. **Go 协议、引擎、传输、客户端同步（可按包分解后合并验证）**：
   - 先落 `internal/protocol` 严格 `timeout` 解码/编码单测；
   - 再落 `internal/engine`（两段式保护、可取消 `persistSync`、`latestStart+N`、`work_deadline` 消歧与冻结视图保存）与 `internal/android/shell.go`；
   - 再落 `internal/httpapi`、`internal/client` 与 `cmd/device-mcp` 核对。
4. **MCP Schema、`shell v2`、探针与版本文档收敛**：完成 `internal/mcp`、`scripts/mcp-probe`、outer parser 字节游标升级、discovery/指纹基线更新、`release/versions.json` 生成及 §6.5 `docs/` 同步；将 `docs/` 改动交独立只读文档审计 subagent 审查至 `clean`。
5. **全量自测、独立提交实现、发布覆盖实测与归档**：主代理亲自先后运行 `android-control/test.ps1`、`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`；全部通过且文档审计 clean 后提交实现代码；同一源码提交构建正式单 APK 与 `build/mcp-probe.exe`，核验两份清单并按 §8.2 完成覆盖安装与实机闭环，写入 `maintenance/verification/managed-shell-reliability.md`；最后以单独提交按 `AGENTS.md` §16 补全 §11 并归档到 `implemented/`（同步重定链接）。

## 11. 实现结果

实现提交：`b5416fd`。实现与验证记录：[managed-shell-reliability.md](../../verification/managed-shell-reliability.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| Java FD 所有权与宿主可测 | 新增 `android-control/.../shizuku/ManagedFdStream.java` 与 `ManagedFdStreamTest.java`；`ShizukuUserService.java` 五处 `Os.open` 改用拥有权闭环（两处在 `Os.rename` 前释放），`runProcess` 重定向 stdin 并闭环三个子进程流，`destroyProcess` 兜底关闭；`android-control/test.ps1` 纳入新源码与单测 |
| 协议 `timeout` 严格接入 | `internal/protocol/{requests,surface,encode}.go` 新增 `Min/Max/DefaultShellTimeoutSeconds`、`ShellRequest.Timeout/HasTimeout/EffectiveTimeout()`；`DecodeShell` 拒绝 `null`/类型混用/小数/越界/重复/尾随；`Encode` 仅在有 presence 时写字段 |
| 引擎两段式保护与 `work_deadline` 消歧 | `internal/engine/{engine,operations,shell,retirement,control,keepalive,act,app,app_query,snap}.go`：`ShellWorkMargin`、`acquireShellWork`、`ProtectionUntil/Settled/Dispatched`、`effectiveSessionExpiryLocked`、可取消 `persistSync`、`dispatch_at+53s+timeout` 与 `start_at+timeout`、单次结案续租、派发前/后冻结分支、`op.Shell` 冻结视图与 `shellOrphan` 迁移；新增 `managed_shell_budget_test.go` 并调整 prewrite STOP 用例 |
| HTTP / 客户端 / 手机 MCP 等待预算 | `internal/httpapi/server.go` 在严格解码后设置本请求写期限 `timeout+110s`、错误写 15s 并复位；`internal/client/client.go` 区分隐式/显式 `Config.Timeout`，`Shell` 默认 `timeout+150s`；`cmd/device-mcp` 不设固定超时，自动继承 |
| MCP `shell v2`、Schema 与基线 | `internal/mcp/{schema,server,result_text}.go`：`shell.timeout` schema/描述、`shell v2` 字节成帧、`needsJSONOutputEncoding`、`quoteShellJSON`；`result_text_test.go` 增加字节游标归一化；`server.go` 透传 `timeout`；discovery 字节预算、纯 Schema SHA-256 与 catalog 指纹基线更新 |
| 探针 | `scripts/mcp-probe/{result_v4,result,result_text,checks,probe_test}.go` 与新增 `result_shell_v2.go`：按字节消费 `shell v2`、严格转义校验、fake writer 与负例测试；`shell_projection` 改为 `shell v2` |
| 版本与文档 | `release/versions.json` 及生成文件升到 `0.49.0/38/51`；同步 `README.md` 与 `docs/{interface,architecture,control-protocol,client,mcp,integration,runbook,release}.md`，独立只读审计两轮后 `CLEAN` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `EffectiveTimeout()` 签名 | 返回 `(int, *APIError)` 而非裸 `int`，与 `KeepaliveRequest.EffectiveDurationMinutes()` 共用“缺省 + 范围”单点校验；拒绝语义不变 |
| prewrite STOP 与 store 失败优先级 | `persistSync` 改为响应 `ctx.Done()` 后，STOP 取消先于 store 的后续失败，阻塞 prewrite 的终态统一为 `control_revoked`；原 `save_fails` 分支期望调整，另增无 STOP 的 `TestShellPreWriteFailureReportsDeviceUnavailable` 覆盖 `503 device_unavailable` |
| Java 辅助类接口命名 | 实际为 `ManagedFdStream.closeStreamAndDescriptor()` / `openOwnedOutput()`，行为与提案的 `closeStreamAndFd()` 约束一致 |
| 实机 `work_deadline` 冻结 | 需要工作位 `timeout+90s` 先于自然退出/监管超时/STOP 到达，实机单次会话难以自然构造；由 `TestShellWorkDeadlineFreezesUncertainWithoutRevocation` 断言 `uncertain`/`shell_result_unconfirmed`、`termination=unknown`、`op.Shell`、`shellOrphan` 与续租，实机已覆盖自然退出、监管超时、STOP、启动失败、输出不可用与取消 |
| 直接 engine 调用的非法 `timeout` | HTTP/MCP 严格解码在 P 登记前拒绝；直接 `Engine.Shell` 调用在重复 P 重放判断之后校验，避免破坏既有 duplicate-P 语义。线缆路径满足“先拒绝、零副作用” |
| 探针 `origin_allowed` | 正式 APK 的 MCP 来源白名单为空；首轮沿用旧测试来源得到 `403`，以空 `allowed_origins` 配置重跑后 `origin_denied=403` 与无 `Origin` 的 `origin_allowed=200` 均通过，详见验证记录 §6 |

---

## 附：本提案不改变的事项

- 受管 shell 执行 UID（UID 2000 / UID 0）、root 准入判定、4096 码点命令上限、虚拟屏未绑定规则与 `64 KiB` 输出截断/合流机制。
- STOP / `end` 立即撤权、旧 work/UI/shell 最长 5 秒逻辑交接、操作编号 `P` 单次派发与重放幂等、`O` 单向消费与有效窗口。
- 非 `shell` 工具的默认等待、续租逻辑与 HTTP / MCP 响应字段形状。
