# 提案：归拢固定制品与 uiautomator 进程生命周期

状态：已实现（实现提交 `9faa59c`，2026-12-01）。
确认：2026-12-01 用户确认按修订稿开工；当次范围为定向测试（不跑全量 `go test ./...`）、实机 A + B、`-race` 走 WSL2 的 Linux Go 1.27.1。
实现与验证记录：[02-uiautomator-artifact-and-lifecycle.md](../../../verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。提案修订提交：`bdb35d3`。
适用范围：现有 ADB 后端的固定 `u2.jar`、`applist.dex` 部署及 uiautomator 准备和停止。
影响范围：`internal/android` 及设备服务启动、关闭路径的回归验证。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。实施依赖[01 短命令执行边界](01-command-execution-boundary.md)。开工前按已纳入 01 的基线重新核对 `u2.go`、`applist.go`、`device.go`、`rpc.go` 和 `cmd/device-service/main.go`。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

**开工复核（2026-12-01，`HEAD` = `28db856`，提交树干净；当前工作区的未提交实现不作为本提案证据）。**

- **前置交付**：01 已实现并归档（实现提交 `ffd0095`），`internal/android/executor.go` 提供 `shortCommandExecutor` 四方法（`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`），01 在 `Device` 上新增 `exec` 字段、`New` 中组装与 `shellWith` 委托；`execMu`/`shellV2` 属 `e7fb865` 已有字段，不属 01 新增。证据见[01 验证记录](../../../verification/shizuku-self-deploy/01-command-execution-boundary.md)。本阶段只消费该边界，不再改其语义。
- **基线复核**：`u2.go`、`applist.go`、`rpc.go` 自 `e7fb865` 起无改动；`device.go` 只新增 `exec` 字段与委托，`cmd/device-service/main.go` 无改动。§1.2 引用的函数仍成立，仅 `boundedBuffer` 因新增字段下移到 `device.go:239`，本文引用已按当前行号改写。`remoteHash`（`device.go:981`）、`remoteHashOf`（`applist.go:76`）、`pushJar`（`u2.go:219`）、`stopRemote`（`u2.go:240`）、`waitReady`（`u2.go:121`）、`stopServerLocked`（`u2.go:274`）、`EnsureU2`（`u2.go:147`）、`StopU2`（`u2.go:255`）、准备入口（`main.go:144`）均在当前 `HEAD` 上逐处复核。
- **竞态先红**：§1.2 断言的并发数据竞争已在当前 `HEAD` 复现。等价夹具为“长寿命服务进程持续写 stdout + 就绪端点不应答”，`go test -race ./internal/android` 报 `WARNING: DATA RACE`：写方是 `os/exec` 的拷贝协程经 `boundedBuffer.Write`（`device.go:245`），读方是 `waitReady` 的 `process.stdout.overflow` 与 `Bytes()`（`u2.go:128-129`）。该报告是本节缺陷的复现证据，修复后由 `-race` 用例锁死。
- **同类路径**：`runInputModeStarted`（`device.go:304-324`）同样把 `outBuf`/`errBuf` 交给 `cmd.Stdout`/`cmd.Stderr`，并在 `cmd.Wait()` 返回后经 `Bytes()` 读取。该处 `cmd.WaitDelay = time.Second`：若子进程留下的管道持有者超过该窗口，`Wait` 以 `ErrWaitDelay` 返回时拷贝协程可能仍在收尾，`Bytes()` 与拷贝写入构成与 §1.2 同型的访问。修复用同一把锁覆盖两个调用点；该路径不单独构造 `-race` 用例（触发它需要子进程或其遗留后代持续持有 stdout 管道的写端），反向对照②以访问器层面的竞争证明锁的必要性，`runInputModeStarted` 的调用点由源码核对。
- **`-race` 通道**：Windows 宿主 go1.27.1 可 `go build ./...` 与 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`，但 `go test -race` 需要 cgo，宿主无 C 编译器。经用户 2026-12-01 确认，`-race` 在 WSL2 的 Linux Go 1.27.1（临时工具链，不入库）执行；其余构建与测试仍用 Windows 工具链。该分工写入验证记录，不把 WSL 结果写成 Windows 宿主结论。
- **固定制品与目标机**：`third_party/uiautomator/u2.jar`、`third_party/android-applist/applist.dex` 在位。目标机为已接入的无 root `OnePlus PKR110`（Android 16 / API 36，ADB shell UID 2000）。当次无本项目的 u2 进程运行，另有无关的 `app_process / com.genymobile.scrcpy.Server` 在跑，可用于确认 `pkill -f` 的精确模式不误伤其它 `app_process`。
- **当次范围（用户 2026-12-01）**：只做定向测试（`internal/android` 全包、受影响子集与 `-race`），不执行全量 `go test ./...`；实机按 §8.2 的 A + B 执行。偏离与理由记入 §11.2、验证记录与提交说明。

## 0. 摘要

把固定制品的复制与哈希核验、uiautomator 的长期进程管理收拢到设备适配层的窄边界。现有 ADB 后端仍负责传输，保留固定制品与 JSON-RPC。阶段验收分别观察本地 ADB 进程、Android uiautomator 进程和 RPC 端口，为 04 替换进程承载方式建立基线。

## 1. 问题

### 1.1 现象与代价

`EnsureU2` 同时控制本地 ADB 子进程、设备端固定 JAR、就绪探测和失败收尾。`EnsureAppList` 另有一份类似的 ADB 推送与双端哈希核验。Shizuku 接入后，长寿命进程的启动和退出凭据都会换来源。如果直接在这些函数中分支，制品核验和生命周期处置会按后端重复。

### 1.2 证据链

- `serverProcess` 持有本地 `exec.Cmd`、stdin、有界输出和退出通知。`startServerProcess` 明确让进程存活时间独立于准备调用。对照源码实锤一处并发数据竞争：`u2.go:50-53` 将 `outBuf := &boundedBuffer{limit: 64 << 10}` 交给 `cmd.Stdout` 由 `os/exec` 后台拷贝协程持续写入，同时 `u2.go:128-129` `waitReady` 在调用方协程无锁读取 `process.stdout.overflow` 与 `process.stdout.Bytes()`，而 `device.go:239` 的 `boundedBuffer` 无互斥锁（02 实施时加锁并用 `go test -race` 锁死；开工复核已复现，同类路径见开工复核末项）。 [u2.go:15](../../../../internal/android/u2.go#L15) · [u2.go:35](../../../../internal/android/u2.go#L35) · [u2.go:128](../../../../internal/android/u2.go#L128) · [device.go:239](../../../../internal/android/device.go#L239)
- `EnsureU2` 先核固定本地 JAR，再调用 `stopRemote`（`u2.go:240`，匹配 ADB 专用 `u2ProcessPattern = "^app_process / com.wetest.uia2.Main$"`）、核对远端哈希（`device.go:981` `remoteHash` 与 `applist.go:76` `remoteHashOf` 是同一流程的两份实现；后者带路径参数、空值保护与引号，前者固定读 JAR 路径）、必要时推送（`u2.go:219` `pushJar` 与 `applist.go:57-68` 同流程）和启动，最后等 `/ping`。失败后包含本地与设备侧清理。 [u2.go:147](../../../../internal/android/u2.go#L147) · [u2.go:219](../../../../internal/android/u2.go#L219) · [u2.go:240](../../../../internal/android/u2.go#L240) · [device.go:981](../../../../internal/android/device.go#L981)
- `EnsureAppList` 单独核验 DEX，远端哈希相同直接使用，推送后再复核。它按自己的调用入口准备；`shell.go:93/105` 已复用 `remoteHashOf`。 [applist.go:39](../../../../internal/android/applist.go#L39) · [applist.go:76](../../../../internal/android/applist.go#L76) · [shell.go:93](../../../../internal/android/shell.go#L93)
- `stopServerLocked` 的布尔值表示处理了本地句柄，等候被取消或耗尽时也可能返回真。阶段验证应分别检查设备侧进程和 RPC。 [u2.go:255](../../../../internal/android/u2.go#L255) · [u2.go:274](../../../../internal/android/u2.go#L274)
- 服务准备入口在 `Prepare` 和 `EnsureU2` 成功后才设置设备就绪并重试恢复。 [main.go:144](../../../../cmd/device-service/main.go#L144)

### 1.3 为什么直觉会出错

短命令随调用结束回收即可。uiautomator 是服务持有的长期资源，接到准备上下文会在准备完成后失去工作进程。停止时，本地传输退出、远端进程退出和 RPC 端口不可用也分别需要证据。

## 2. 目标与非目标

- 固定制品传输前验证本地内容，复用远端匹配副本，传输后再次核验。保留 JAR、DEX 各自的触发入口。
- 用单一设备适配器持有当前 uiautomator 句柄，收拢启动、就绪、退出和停止。确认准备结束后仍能 RPC，重复准备保持一个实例。
- 本阶段沿用原生 ADB 进程承载、固定制品哈希、RPC 和现有服务准入。新后端和进程承载接入在 04 处理。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 接新后端时一起改 | 先保留所有 ADB 专用路径，04 再拆 | 当前省改动，04 同时验证制品、进程和新权限通道 | 进程退出异常难以与 Shizuku 绑定失败区分 |
| R2 以现有 ADB 验证制品与进程边界 | 保留同一固定制品和 RPC，整理复制和进程持有职责 | 要核对健康复用、启动失败和停止边界 | 句柄若把通道退出当成远端进程退出，可能产生错误收尾结论 |

选 R2。01 给短执行路径建立基线，02 专门处理由适配器持有的长期资源。

## 4. 判据

| 检查点 | 验收判据 |
| --- | --- |
| 本地制品 | 各自固定哈希匹配后才进入该制品的设备操作。校验失败时捕获的设备传输次数为零。 |
| 远端副本 | 哈希相同则复用。缺失或不匹配则按现有路径复制一次，复制后哈希匹配才可启动或使用。 |
| uiautomator 就绪与复用 | 保留现有 `/ping` 判据和健康句柄复用。系统验证另记录本地句柄和设备端实例，重复准备至多有一个受管实例。 |
| 准备完成或取消 | 成功的准备调用结束后 RPC 仍可用。准备未完成时取消依现有收尾路径释放句柄，我方就绪事实撤下。 |
| 停止核验 | 分别记录本地句柄释放、设备端精确进程是否消失、`/ping` 是否停止。超时或不可读的事实记为未确认。`StopU2` 只返回 `error`；其内部 `stopServerLocked` 的布尔值仅表示处理了本地句柄，这三项证据由实机用例分别取证，不互相替代。 |

## 5. 算法

1. 对请求准备的固定制品做本地哈希检查（JAR 走既有 `verifyLocalJar`，DEX 走 `hashFile` 与 `AppListDexSHA256`）。对 uiautomator，在原生命周期串行边界内检查已有句柄与 RPC（基址取该句柄的 `Endpoint()`），就绪则复用。需重新准备时先处理原句柄并调用 `u2Launcher.StopRemote(ctx, timeout)`（ADB 后端保留 `pkill -f '^app_process / com.wetest.uia2.Main$'`，退出码 1 视为空闲）。
2. 统一通过 `remoteHashOf`（唯一远端哈希读取：`sha256sum <quote(path)>`）与共享的 `ensurePinnedArtifact` 流程：远端哈希等于固定摘要即复用、零推送；缺失或不匹配则经 `artifactTransport.PushFile(ctx, localPath, remotePath)`（ADB 走 `adb push`）复制到原路径并复核哈希，复核不符返回该制品的拒绝错误。`pinnedArtifact` 携带本地/远端路径、固定摘要、推送与复验失败的错误值、白名单事件名及是否带耗时；JAR 与 DEX 各自保留原本地哈希校验、错误码、事件与调用时机。传输实现只回报“尝试未完成”的哨兵错误，`exePath` 解析等派发前错误原样上抛，以保留既有错误分类。
3. 通过 `u2Launcher.Start(ctx, remoteJarPath)` 建立一次长期 `u2Handle`（`Endpoint() (baseURL, bearerToken string)`、`ExitStatus() (exited, failedFast bool, err error)`、`Stop(killAfter time.Duration)`）。`Start` 只启动进程，**不做**远端清理；清理只由 `StopRemote` 负责，因此重复准备不会隐藏额外的设备往返。02 的 ADB 实现 `Endpoint()` 返回启动时捕获的 `d.endpoint()` 与空令牌；`failedFast` 承载既有“输出溢出或 `already registered` 诊断”的快速失败判据。保留准备与进程各自的生命周期，继续使用 `/ping`、现有退出诊断和准备预算。
4. 停止时按现有顺序处理本地句柄和 `u2Launcher.StopRemote(ctx, timeout)` 精确清理。核验只使用该进程及端口的实际证据，设备状态不可读时保留未确认。
5. 失败后的下一次准备仍沿用现有入口及重试节奏。
6. `boundedBuffer` 加互斥锁：`Write`、`Bytes()`（返回副本）与新增的 `snapshot()` 全部受锁。`waitReady`、`ExitStatus()` 与 `runInputModeStarted` 的结果读取只经受锁快照/副本，消除 `os/exec` 拷贝协程与调用方之间的并发数据竞争，保留原有输出上限与诊断判据。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/android/u2.go` | 保留 `EnsureU2`、`StopU2` 的调用入口。抽出 `u2Launcher`（`Start`、`StopRemote`）与 `u2Handle`（`Endpoint`、`ExitStatus`、`Stop`）接口及 ADB 实现 `adbU2Launcher`；`serverProcess` 实现 `u2Handle` 并记录启动时的 RPC 基址；`waitReady`、健康复用的 `ping` 与 `stopServerLocked` 的端口等待统一读 `u2Handle.Endpoint()`；`pushJar`、`remoteHash` 删除，`stopRemote` 迁入 ADB 启动器。 |
| `internal/android/artifact.go`（新建） | `artifactTransport` 接口（`PushFile(ctx, localPath, remotePath string) error`）与 ADB 实现 `adbArtifactTransport`（`adb push`，只回报尝试未完成的哨兵）；`pinnedArtifact` 与共享 `ensurePinnedArtifact`；`remoteHashOf` 从 `applist.go` 迁入，作为唯一远端哈希读取；`Device.artifacts()` 访问器。 |
| `internal/android/applist.go` | 保留本地哈希校验、配置检查、错误码、白名单事件与调用时机；推送与复验改走 `ensurePinnedArtifact`；删除重复的推送代码与 `remoteHashOf` 定义。 |
| `internal/android/device.go`、`rpc.go` | `Device` 新增 `transport artifactTransport`、`u2 u2Launcher` 并在 `New` 中组装 ADB 实现；`server` 字段类型改为 `u2Handle`；`boundedBuffer` 加锁并提供 `Write`/`Bytes`/`snapshot`；删除 `remoteHash`。核对已有本地和远端路径、适配器所有权、HTTP 就绪与响应语义；`rpc.go` 的 `ping`/`U2Ready` 判据不变（Bearer 头留 04）。 |
| `internal/android/lifecycle_test.go`、`artifact_test.go`（新建） | 复用故障夹具与生命周期回归；补齐制品匹配/缺失/复验失败、重复准备单实例、`Start` 不清理远端、准备后 RPC、快速失败诊断、并发读取与停止的用例。 |
| `internal/android/fake_test.go` | 让 stub 记录 `push` 调用的 argv（原仅记录 `shell`），并新增 `u2-chatty` transcript（长寿命进程持续写 stdout），供 `TestArtifactTransportPushArgv` 与并发用例使用。 |
| `internal/android/transport_test.go`、`applist_test.go`、`executor_test.go` | 更新 `remoteHash` → `remoteHashOf` 的既有引用；本地哈希拒绝的用例补“零设备操作”断言。 |
| `internal/android/live_u2_test.go`（新建） | `MOBILE_USE_LIVE_ADB_SERIAL` 门控的实机用例（默认 `t.Skip`），执行 §8.2 的 A 闭环并只输出受控事实。 |
| `cmd/device-service/main.go` | 复核启动、关闭和恢复调用链（`prepareDevice` 的 45 秒预算、`StopU2` 的 5 秒收尾、`RetryRecovery`）；接线按现有实现保持不变。 |

### 6.2 配置与取值

复用固定制品及其现有 SHA-256、设备路径、RPC 地址、缓冲限制和超时。等价迁移的预算清单：`adb push` 60 秒（仅在调用方上下文无 deadline 时生效；`prepareDevice` 的 45 秒上下文会先截断它）；准备前的 `StopRemote` 3 秒；启动失败收尾为两次独立的有界等待——本地 `Stop` 2 秒 + `StopRemote` 2 秒；健康句柄失效重建的本地 `Stop` 2 秒；`StopU2` 的本地 `Stop` 3 秒；`serverProcess.Stop` 内在强制 `Kill` 后至多再等 5 秒回收；`stopServerLocked` 的 `/ping` 等待上界 10 秒；就绪窗 `max(30s, d.timeout)`；准备入口 45 秒（等价时序迁移；`device.go:299-303` 的“调用方 deadline 优先”规则不变）。不新增请求字段、配置项或契约字段。 [u2.go:147](../../../../internal/android/u2.go#L147) · [main.go:144](../../../../cmd/device-service/main.go#L144)

### 6.3 日志与可观测性

沿用 `android.u2.*` 和 `android.applist.*` 的白名单事件，字段保持原样：`android.u2.started`（`count`、`ms`）、`android.u2.ready`（`ms`）、`android.u2.pushed`（`count`）、`android.u2.start_failed`（`code`、`ms`）、`android.u2.artifact_rejected`（`code`）、`android.u2.stopped`（`count`）、`android.applist.pushed`（`count`、`ms`）。DEX 推送事件的计时起点保持在“远端复用判定之后”起算，与现状一致，不含复用前的哈希往返。`android.applist.read` 不在本阶段改动范围。不新增事件；停止的未确认结论只写入阶段验证记录。原始制品输出、设备命令和应用列表正文留在原边界。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 恢复和设备准入有独立证据 | 现有 `Prepare`、`EnsureU2` 及引擎恢复顺序保留。 |
| 单一设备适配器拥有工作资源 | 复用现有串行边界（`Device.mu`），进程句柄的创建和释放均从适配器发起。 |
| STOP 的逻辑撤权独立 | uiautomator 的物理收尾走原有关闭路径，进入引擎状态锁的行为仍遵守既有约束。 |

### 6.5 契约与文档影响

预期为内部重构，保持固定制品、RPC、公开错误和版本。阶段验证记录分别说明本地进程和远端事实。正式文档按落地行为同步。

## 7. 预期效果与能力边界

### 7.1 能治什么

04 可以复用制品核验和生命周期，并用新后端提供传输及进程句柄。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 设备掉线后远端进程是否退出无法核验 | ADB 本地句柄与 Android 进程是不同事实。 |
| 服务被强杀后本地 adb 子进程与远端进程的残留 | 强杀不执行关闭路径；Windows 宿主尤甚，本阶段只在实机记录该事实。 |
| APK 内分发固定制品与 Shizuku 启动 | 前者由 03 取证和 07 打包，后者由 04 接入。 |

### 7.3 成本

健康复用、传输及启动路径保持现有检查和往返预算。新增成本集中在生命周期边界的验证。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `TestEnsureU2RejectsUnpinnedArtifactBeforeDevice`、`TestEnsureAppListRejectsWrongLocalArtifact`、`TestEnsureAppListRequiresConfiguration` | 错误本地哈希或缺失配置时零设备操作（补断言：零 `RunShell`、零 `PushFile`、零 `Start`）。 |
| `TestEnsurePinnedArtifactReusesMatchingCopy`、`TestEnsurePinnedArtifactPushesMissingCopyOnce`、`TestEnsureU2RejectsCopyThatDoesNotVerify`、`TestEnsureAppListReusesMatchingHelper`、`TestEnsureAppListPushesMissingHelperOnce`、`TestEnsureAppListRejectsHelperThatDoesNotVerify`（新增） | 远端哈希匹配零推送；缺失一次推送并复验通过；推送后复验不符时返回该制品的 `CodeArtifact` 且不启动/不使用。 |
| `TestArtifactTransportPushArgv`（新增） | 真实 `adbArtifactTransport` 的 argv 为 `-s <serial> push <local> <remote>`，不经过 shell。 |
| `TestEnsureU2ReusesHealthyServer`（新增，可替换启动器与传输） | 连续两次 `EnsureU2`：`Start` 一次、`StopRemote` 一次、零推送；第二次不重建句柄，`Endpoint()` 仍可 `ping`。 |
| `TestU2LauncherStartOnlyStarts`（新增，真实 ADB 启动器 + stub argv） | `Start` 只发一次 `shell` 启动命令，argv 不含 `pkill`：远端清理只由 `StopRemote` 负责。 |
| `TestEnsureU2StartsAndStopsWithStubTransport`、`TestEnsureU2ClearsReadyStateOnCancellation`、`TestStopU2WithNoServerIsIdempotent`（既有） | 保持生命周期、失败清理与幂等停止；补“准备返回后 RPC 仍可用”断言（本地句柄与 `/ping` 事实）。 |
| `TestStopU2StopsLocalHandleAndRemote`（新增，可替换启动器） | 先 `EnsureU2`（其预清理执行 1 次 `StopRemote`），再 `StopU2`（停止时再 1 次，合计 2 次）；`StopU2` 段恰好释放一次本地句柄（`d.server` 归零）且不发生整段等待。设备端进程只在 §8.2 A6 取证。 |
| `TestWaitReadyReadsChattyServerOutput`（新增） | 长寿命服务进程持续写 stdout、端点不应答时，`waitReady` 只因预算或上下文结束返回；`go test -race` 下无 `DATA RACE`。 |
| `TestServerProcessFailedFastDiagnostics`（新增） | 输出溢出与 `already registered` 诊断使 `ExitStatus()` 报 `failedFast`；健康输出与已退出两路不误报。 |
| 反向对照 | ① 在“推送成功、远端复验失败”夹具下临时移去 `ensurePinnedArtifact` 的推送后哈希检查，拒绝断言转红；② 临时移除 `boundedBuffer` 的互斥锁，`go test -race` 报 `DATA RACE`（`waitReady` 路径）；两处复原后全绿并记录两次命令与结果。`runInputModeStarted` 的同型访问由同一访问器加锁覆盖，未单独构造用例，理由见开工复核末项。 |

### 8.2 实机/系统级

可在当前无 root `OnePlus PKR110`（或受控测试机）上通过现行 ADB 完整执行全部 02 实机验证（无需 root）。当次按 A + B 执行，全部由主 agent 亲自执行；本阶段不安装任何 APK，固定制品只经 `adb push`，因此没有安装确认步骤。

**A 的前置与清理**：该用例会 `pkill` 匹配本项目模式的 u2 进程、覆盖两个固定远端制品、并建立 `tcp:9008` 端口转发，因此**只在本项目独占该机时运行**。运行前记录 `adb forward --list` 与设备端匹配实例数；若该本地端口已被其它设备转发则直接失败、不删除他人转发。用例在 `t.Cleanup` 中（含失败路径）执行 `StopU2` 并只移除自己建立的转发；固定路径的删除与重推是预期恢复方式，不作失败处理。

**A. env 门控实机用例**（`TestLiveADBU2ArtifactAndLifecycle`，`MOBILE_USE_LIVE_ADB_SERIAL` 必填、`MOBILE_USE_LIVE_ADB_PATH` 可选，与 01 同名同门控；未设置时 `t.Skip`）：

1. 建立 `adb -s <serial> forward tcp:9008 tcp:9008`，即提案所述主机侧运行时配合的标准端口转发；
2. `Prepare` + `ExecutionIdentity` 复核通道；
3. `rm -f /data/local/tmp/u2.jar`（及 DEX 副本）后调用 `EnsureU2`，使本次真实走推送：断言远端 `sha256sum` 等于固定摘要、受管实例恰好一个（`ps -A -o ARGS` 的整行等于 `app_process / com.wetest.uia2.Main`，与 `pkill -f` 的 cmdline 模式同义）、`U2Ready` 为真；随后用现有观察入口证明准备返回后 RPC 仍可用：`LogicalSize` 取宽高（`device.Display` 需要尺寸）、`ProbeDisplay(0)` 确认主屏存在，再 `Capture` 取到非空节点；
4. 再次 `EnsureU2`：受管实例仍为一个；因健康句柄直接复用，以远端文件 mtime 证明未发生推送——第一次准备完成后先等待大于设备 mtime 的 1 秒粒度，再取 `stat -c %Y`，第二次准备后复取并比较相等。制品复用分支只由 §8.1 的 `TestEnsurePinnedArtifactReusesMatchingCopy` 与 `TestEnsureAppListReusesMatchingHelper` 覆盖；A3/A5 覆盖的是“缺失 → 一次推送并复核”；
5. `AppList`：DEX 缺失时走一次推送并读回非空条目，远端 DEX 摘要等于固定值；
6. `StopU2`：分别取证 ① 本地句柄已释放（`d.server == nil`）、② `/ping` 停止应答（`U2Ready` 为假）、③ 设备端精确进程在 5 秒内消失（`ps -A -o ARGS` 整行匹配，100ms 轮询）。任一证据不可读时如实记为未确认，不以其它证据替代。

**B. 真实 `device-service`**（Windows 开发宿主，临时私有配置；A 的清理会移除它建立的转发，因此 B 开始前重新执行 `adb -s <serial> forward tcp:9008 tcp:9008`）：

启动链复核 `Prepare` → `EnsureU2` → `device.ready`（事件与日志），设备端实例恰好一个（`ps -A -o ARGS` 整行匹配）、`/ping` 为 `pong`。删除远端 JAR 副本后再启动一次，确认日志出现一次 `android.u2.pushed`（推送路径由服务入口触发）。关闭时优先以控制台中断（Ctrl+C/SIGINT）触发现有优雅关闭，使 `StopU2` 参与收尾；若宿主只能强杀，则如实记录（强杀不终结服务已启动的本地 adb 子进程，远端进程可能仍在），并以显式 `pkill` 与子进程核对收尾，不把强杀写成 `StopU2` 证据。关闭后可核对的是**无残留本地 adb shell 子进程**（进程树/命令行）、设备端精确进程与 `/ping`；句柄级事实（`d.server == nil`）只在 A6 内可查，B 不替代它。

**C. 并发检查**：`-race` 在 WSL2 的 Linux Go 1.27.1 上执行 `go test -race ./internal/android -count=1`；Windows 工具链继续承担 `go build`、`go vet`、交叉构建与普通测试。记录中分开写明宿主与工具链。

**D. 当次测试范围**（用户 2026-12-01 确认）：`go build ./...`、`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go test ./internal/android -count=1`、`-race`，以及引擎会话生命周期冒烟子集 `go test ./internal/engine -run '^(TestStartObserveActTextEnd|TestStopRevokesAndCleans|TestSessionExpiryRevokes|TestStartRejectedWithoutPairedApp|TestStartInitialLeaseFiveMinutes|TestRecoveryInvariants)$' -count=1`；不执行全量 `go test ./...`。

仅在验证记录中保存哈希判定、实例数量与受控事件；原始输出、串号与 PID 不入库。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md`。记录 01 的实现提交、制品身份、真实命令、A 的三项停止证据、B 的关闭路径（优雅或强杀）与仍未确认的远端事实，并分开写明“已实现 / 已单测 / 已实测 / `-race` 宿主”。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖 | 01 的已验收执行入口。可以与 03 并行推进。 |
| 验收后端 | 现有 ADB，继续使用固定 JAR 和 DEX。 |
| 正式发布 | 由 07 集中交付。 |
| 启动器与句柄接口 | `u2Launcher.Start(ctx, remoteJarPath) (u2Handle, error)`、`u2Launcher.StopRemote(ctx, timeout)`；`u2Handle.Endpoint() (baseURL, bearerToken)`、`ExitStatus() (exited, failedFast bool, err error)`、`Stop(killAfter)`。`Start` 只启动，不清理远端；`StopRemote` 保留调用方预算（3s/2s）；`Endpoint()` 在 ADB 后端返回启动时基址与空令牌；`failedFast` 承载既有溢出/`already registered` 快速失败判据；`ExitStatus` 的 `exited` 与 `err` 保持按 `done` 通道同步读取。 |
| 制品传输共享范围 | 单一内部接口一个方法 `PushFile(ctx, localPath, remotePath) error`；`ensurePinnedArtifact` 承载“远端哈希 → 一次推送 → 复核”的唯一流程，`pinnedArtifact` 携带路径、摘要、推送/复验错误值与事件名；JAR 与 DEX 的本地校验、错误码、事件与调用时机各自保留。04 的 Shizuku 传输直接实现同一方法（有界字节流），不改动共享流程。 |
| 并发修复 | `boundedBuffer` 加互斥锁，`Write`/`Bytes`/`snapshot` 受锁；`waitReady`/`ExitStatus`/`runInputModeStarted` 只读受锁副本。`-race` 在 WSL2 Linux Go 1.27.1 执行（用户 2026-12-01 确认），Windows 工具链负责其余构建与测试。 |
| 停止事实口径 | `StopU2` 只返回 `error`；其内部 `stopServerLocked` 的布尔值仅表示处理了本地句柄。本地句柄、设备端进程与 `/ping` 三项证据分别取证，未确认不替代。 |
| 实机形式 | A（env 门控实机用例，可复跑）+ B（真实 `device-service`），按 §8.2，主 agent 亲自执行。 |
| 测试范围 | 定向：`internal/android` 全包、`-race`、受影响子集与 `go build`/`go vet`；不跑全量 `go test ./...`（用户 2026-12-01 确认，记入 §11.2）。 |
| 探针 APK | 本阶段不需要安装任何 APK：固定 JAR/DEX 经 `adb push`，因此无安装确认步骤。 |
| 文档影响 | 预期不改 `docs/`；若实现中确实改变 `docs/` 已描述的行为，按仓库约束补独立只读文档审计。 |

### 9.2 未决

- 04 如何消费 `u2Handle.Endpoint()` 的 Bearer 令牌（新增请求头与鉴权失败分类）由 04 在**其开工审阅**中确定。本阶段接口对应 04 的 **U2**（动态回环 HTTP + Bearer）；若 04 改用 U1（管道/Binder 流式 RPC），`Endpoint()` 无法表达，需由 04 另立流式接口，不在本阶段扩展。
- 04 的 Shizuku 进程承载如何表达“设备端实例数”与停止确认由 04 在其**开工审阅**中定义；本阶段只提供 ADB 的 `pkill -f` 精确模式与三项实机取证方式。

## 10. 实施顺序

1. 核对 01 的交付与当前基线，锁定 JAR、DEX 原有哈希、错误路径与调用点（已按开工复核记录）。
2. 先修并发：保留开工复核的竞态复现证据，给 `boundedBuffer` 加锁并加 `TestWaitReadyReadsChattyServerOutput` 与 `TestServerProcessFailedFastDiagnostics`；`-race` 由红转绿。
3. 收拢固定制品复制和复验：新建 `artifact.go`（`PushFile`、`ensurePinnedArtifact`、`pinnedArtifact`、`remoteHashOf`），改接 JAR 与 DEX，跑制品匹配/缺失/复验失败用例与反向对照①。
4. 迁移长进程句柄：抽出 `u2Launcher`/`u2Handle` 与 ADB 实现，改接 `EnsureU2`/`StopU2`/`waitReady`/健康复用/停止等待，补重复准备单实例、`Start` 不清理远端、准备后 RPC 与停止用例。
5. 跑定向测试、`-race`、`go build`/`go vet`（含 linux/arm64 交叉构建），再按 §8.2 执行实机 A + B；主机测试与实机由主 agent 亲自执行。
6. 同步 `docs/`（如涉及）并完成独立只读文档审计，提交实现；随后归档提案、补 §11 与验证记录，向 04 交接已验证的等待、关闭、竞态修复与错误语义。

---

## 11. 实现结果

实现提交为 `9faa59c`（`refactor(android): 归拢固定制品与 u2 生命周期（契约 37 不变）`），提案修订提交 `bdb35d3`。定向测试、反向对照、实机 A/B 与 `-race` 见[实现与验证记录](../../../verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)。

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| 并发修复：`boundedBuffer` 加锁并提供受锁副本/快照；`waitReady`、`ExitStatus`、`runInputModeStarted` 只读副本 | `internal/android/device.go`（`boundedBuffer.Write`/`Bytes`/`snapshot`）、`internal/android/u2.go`（`serverProcess.ExitStatus`、`waitReady`） |
| 制品传输接口与共享流程（远端哈希 → 一次推送 → 复核），JAR/DEX 各自保留本地校验、错误码、事件与调用时机 | `internal/android/artifact.go`（`artifactTransport`、`adbArtifactTransport`、`pinnedArtifact`、`ensurePinnedArtifact`、`remoteHashOf`）、`internal/android/applist.go`（`EnsureAppList`）、`internal/android/u2.go`（`EnsureU2`） |
| 启动器与句柄接口及 ADB 实现；`Start` 只启动 | `internal/android/u2.go`（`u2Launcher`、`u2Handle`、`adbU2Launcher`、`serverProcess`） |
| 就绪、健康复用与停止等待统一读句柄基址 | `internal/android/u2.go`（`waitReady`、`EnsureU2` 复用分支、`stopServerLocked`） |
| `Device` 组装 `transport`/`u2`；删除重复的远端哈希读取 | `internal/android/device.go`（字段与 `New`；删除 `remoteHash`） |
| 设备服务启动/关闭调用链复核（接线未改） | `cmd/device-service/main.go`（未改） |
| 单元与集成用例、stub 夹具扩展、env 门控实机用例 | `internal/android/artifact_test.go`、`lifecycle_test.go`、`fake_test.go`、`transport_test.go`、`applist_test.go`、`executor_test.go`、`live_u2_test.go` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 全量 `go test ./...` | 用户 2026-12-01 调整当次范围，只执行定向测试（`internal/android` 全包、`-race`、引擎 6 条会话生命周期冒烟、`go build`/`go vet`/交叉构建）；已写入实现提交说明。 |
| `runInputModeStarted` 同型访问的 `-race` 用例 | 未单独构造：触发需要子进程或其遗留后代持续持有 stdout 管道写端；同一把锁覆盖该调用点，反向对照②在访问器层面证明锁的必要性，调用点由源码核对（§8.1 已写明）。 |
| 实机 A4 的“未推送”证据 | 实现为远端文件 mtime 比对（第一次准备后等待大于 1 秒再取值）：原计划的“远端哈希不变”不能证明未推送。制品复用分支由 §8.1 的两个复用用例覆盖，A3/A5 只覆盖“缺失 → 一次推送”。 |
| 实机 B 的优雅关闭 | Windows 宿主经控制台中断（SIGINT）触发现有优雅关闭并通过（日志 `android.u2.stopped` → `service.stop`），随后无残留本地 adb shell 子进程、设备端实例为 0、`/ping` 不再返回 `pong`。提案中的强杀分支未执行。 |
| `StopU2` 的返回值 | 保持原签名与语义（只返回 `error`；内部 `stopServerLocked` 的布尔值表示处理了本地句柄），未改公开面。 |
| 流程偏差 | 实现与提案送审并行开始，用户指出后暂停并回到“审阅收敛后确认再实现”的流程；实现提交在复检收敛与用户确认后落盘，偏差已写入实现提交说明。 |