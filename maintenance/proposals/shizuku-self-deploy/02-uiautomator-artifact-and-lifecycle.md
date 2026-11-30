# 提案：归拢固定制品与 uiautomator 进程生命周期

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：现有 ADB 后端的固定 `u2.jar`、`applist.dex` 部署及 uiautomator 准备和停止。
影响范围：`internal/android` 及设备服务启动、关闭路径的回归验证。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。实施依赖[01 短命令执行边界](01-command-execution-boundary.md)。开工前按已纳入 01 的基线重新核对 `u2.go`、`applist.go`、`device.go`、`rpc.go` 和 `cmd/device-service/main.go`。阶段安排见[专题路线图](README.md)。

## 0. 摘要

把固定制品的复制与哈希核验、uiautomator 的长期进程管理收拢到设备适配层的窄边界。现有 ADB 后端仍负责传输，保留固定制品与 JSON-RPC。阶段验收分别观察本地 ADB 进程、Android uiautomator 进程和 RPC 端口，为 04 替换进程承载方式建立基线。

## 1. 问题

### 1.1 现象与代价

`EnsureU2` 同时控制本地 ADB 子进程、设备端固定 JAR、就绪探测和失败收尾。`EnsureAppList` 另有一份类似的 ADB 推送与双端哈希核验。Shizuku 接入后，长寿命进程的启动和退出凭据都会换来源。如果直接在这些函数中分支，制品核验和生命周期处置会按后端重复。

### 1.2 证据链

- `serverProcess` 持有本地 `exec.Cmd`、stdin、有界输出和退出通知。`startServerProcess` 明确让进程存活时间独立于准备调用。对照源码实锤一处并发数据竞争：`u2.go:50-53` 将 `outBuf := &boundedBuffer{limit: 64 << 10}` 交给 `cmd.Stdout` 由 `os/exec` 后台拷贝协程持续写入，同时 `u2.go:128-129` `waitReady` 在调用方协程无锁读取 `process.stdout.overflow` 与 `process.stdout.Bytes()`，而 `device.go:235-258` 的 `boundedBuffer` 无互斥锁（02 实施时加锁并用 `go test -race` 锁死）。 [u2.go:15](../../../internal/android/u2.go#L15) · [u2.go:35](../../../internal/android/u2.go#L35) · [u2.go:128](../../../internal/android/u2.go#L128) · [device.go:235](../../../internal/android/device.go#L235)
- `EnsureU2` 先核固定本地 JAR，再调用 `stopRemote`（`u2.go:240`，匹配 ADB 专用 `u2ProcessPattern = "^app_process / com.wetest.uia2.Main$"`）、核对远端哈希（`device.go:981` `remoteHash` 与 `applist.go:76` `remoteHashOf` 完全重复）、必要时推送（`u2.go:219` `pushJar` 与 `applist.go:57-68` 同流程）和启动，最后等 `/ping`。失败后包含本地与设备侧清理。 [u2.go:147](../../../internal/android/u2.go#L147) · [u2.go:219](../../../internal/android/u2.go#L219) · [u2.go:240](../../../internal/android/u2.go#L240) · [device.go:981](../../../internal/android/device.go#L981)
- `EnsureAppList` 单独核验 DEX，远端哈希相同直接使用，推送后再复核。它按自己的调用入口准备；`shell.go:93/105` 已复用 `remoteHashOf`。 [applist.go:39](../../../internal/android/applist.go#L39) · [applist.go:76](../../../internal/android/applist.go#L76) · [shell.go:93](../../../internal/android/shell.go#L93)
- `stopServerLocked` 的布尔值表示处理了本地句柄，等候被取消或耗尽时也可能返回真。阶段验证应分别检查设备侧进程和 RPC。 [u2.go:255](../../../internal/android/u2.go#L255) · [u2.go:274](../../../internal/android/u2.go#L274)
- 服务准备入口在 `Prepare` 和 `EnsureU2` 成功后才设置设备就绪并重试恢复。 [main.go:144](../../../cmd/device-service/main.go#L144)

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
| 停止核验 | 分别记录本地句柄释放、设备端精确进程是否消失、`/ping` 是否停止。超时或不可读的事实记为未确认。 |

## 5. 算法

1. 对请求准备的固定制品做本地哈希检查。对 uiautomator，在原生命周期串行边界内检查已有句柄与 RPC，就绪则复用。需重新准备时先处理原句柄并调用 `u2Launcher.StopRemote`（ADB 后端保留 `pkill -f`）。
2. 统一通过 `remoteHashOf` 与共享的 `ensurePinnedArtifact` 流程读取设备固定制品路径哈希；若缺失或不匹配，经极简内部传输接口 `artifactTransport.PushFile(ctx, localPath, remotePath)`（ADB 走 `adb push`，04 Shizuku 接有界字节流）复制到原路径并复核哈希。JAR 与 DEX 各自保留原本地哈希校验、错误码、白名单事件和调用时机。
3. 通过 `u2Launcher.Start(ctx, remoteJarPath)` 建立一次长期 `u2Handle`（提供 `Endpoint() (baseURL, bearerToken string)`、`ExitStatus() (exited, failedFast bool, err error)` 与 `Stop(killAfter time.Duration)`；02 的 ADB 实现 `Endpoint()` 返回原 `d.endpoint()` 与空令牌，零行为变化，04 Shizuku U2 直接返回动态回环端口与 256 位 Bearer 令牌）。保留准备与进程各自的生命周期，继续使用 `/ping`、现有退出诊断和准备预算。
4. 停止时按现有顺序处理本地句柄和 `u2Launcher.StopRemote` 精确清理。核验只使用该进程及端口的实际证据，设备状态不可读时保留未确认。

失败后的下一次准备仍沿用现有入口及重试节奏。为 `boundedBuffer` 加互斥锁（或经受锁诊断快照方法读取），消除 `waitReady` 与后台写入的并发数据竞争，保留原有输出上限和诊断判据。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/android/u2.go` | 保留 `EnsureU2`、`StopU2` 的调用入口。抽出 `u2Launcher`（`Start`、`StopRemote`）与 `u2Handle`（`Endpoint`、`ExitStatus`、`Stop`）接口，收拢 ADB 持有的长进程句柄及启动、退出证据；`waitReady` 改用受锁 `boundedBuffer` 快照。 |
| `internal/android/applist.go` 和同包制品传输代码 | 消除 `device.go:981` `remoteHash` 与 `remoteHashOf`、`pushJar` 与 `EnsureAppList` 的重复，抽出 `artifactTransport.PushFile` 与共享 `ensurePinnedArtifact`，JAR 与 DEX 继续各自负责本地哈希、错误、事件及调用时机。 |
| `internal/android/device.go`、`rpc.go` | 为 `boundedBuffer` 加互斥锁；核对已有本地和远端路径、适配器所有权、HTTP 就绪与响应语义。 |
| `internal/android/lifecycle_test.go`、`transport_test.go`、`applist_test.go` | 复用故障夹具和生命周期回归，补齐能证明制品与进程边界的用例。 |
| `cmd/device-service/main.go` | 验证现有启动、关闭和恢复调用链。按实际需要调整接线。 |

### 6.2 配置与取值

复用固定制品及其现有 SHA-256、设备路径、RPC 地址、缓冲限制和超时。当前 `EnsureU2` 的就绪窗至少 30 秒，现有准备入口为 45 秒。实现时核对原上下文及停止各层边界，按等价时序迁移。 [u2.go:147](../../../internal/android/u2.go#L147) · [main.go:144](../../../cmd/device-service/main.go#L144)

### 6.3 日志与可观测性

沿用 `android.u2.*` 和 `android.applist.*` 的白名单事件。记录哈希判定、启动和清理时只使用已允许的枚举、布尔和数值。原始制品输出、设备命令和应用列表正文留在原边界。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 恢复和设备准入有独立证据 | 现有 `Prepare`、`EnsureU2` 及引擎恢复顺序保留。 |
| 单一设备适配器拥有工作资源 | 复用现有串行边界，进程句柄的创建和释放均从适配器发起。 |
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
| APK 内分发固定制品与 Shizuku 启动 | 前者由 03 取证和 07 打包，后者由 04 接入。 |

### 7.3 成本

健康复用、传输及启动路径保持现有检查和往返预算。新增成本集中在生命周期边界的验证。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `TestEnsureU2RejectsUnpinnedArtifactBeforeDevice`、`TestEnsureAppListRejectsWrongLocalArtifact` | 错误本地哈希零设备操作。 |
| 固定远端哈希匹配和缺失两路 | 匹配零推送。缺失一次推送并复验，复验失败时拒绝启动或使用。 |
| `TestEnsureU2StartsAndStopsWithStubTransport`、`TestEnsureU2ClearsReadyStateOnCancellation`、`TestStopU2WithNoServerIsIdempotent` | 保持生命周期和失败清理行为，覆盖重复准备、准备后的 RPC 与停止；运行 `go test -race ./internal/android/...` 覆盖 `waitReady` 期间 `serverProcess` 并发 stdout 写入，验证数据竞争修复。 |
| 反向对照 | 测试夹具模拟推送命令返回成功、远端复验失败。移去传输后的哈希检查时，拒绝使用的断言应失败。 |

### 8.2 实机/系统级

可在当前无 root `OnePlus PKR110`（或受控测试机）上通过现行 ADB 完整执行全部 02 实机验证（无需 root）：由设备服务（主机侧运行时配合标准 `adb forward tcp:9008 tcp:9008`）启动固定 uiautomator，校验受管实例只有一个，准备完成后通过现有观察入口证明 RPC 可用。关闭设备服务后独立核对本地句柄、远端精确进程及 RPC 状态。DEX 通过现有应用列表入口验证。仅在验证记录中保存哈希判定和实例证据，原始输出不入库。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md`。记录 01 的实现提交、制品身份、真实命令和三个停止证据。明确尚未确认的远端事实。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖 | 01 的已验收执行入口。可以与 03 并行推进。 |
| 验收后端 | 现有 ADB，继续使用固定 JAR 和 DEX。 |
| 正式发布 | 由 07 集中交付。 |

### 9.2 未决

实施者在开工时对照 01 的实际接口确认 `artifactTransport.PushFile` 的传输共享范围；`u2Handle.Endpoint()` 与 `u2Launcher.StopRemote()` 已前置对齐 04 的 `ShizukuU2Main`（U2）动态回环与 Bearer 需求，向 04 交接已经验证的等待、关闭、竞态修复与错误语义。

## 10. 实施顺序

1. 核对 01 的交付，锁定 JAR、DEX 原有哈希与错误路径。
2. 收拢固定制品复制和复验，跑 JAR 与 DEX 的针对性回归。
3. 迁移长进程句柄和就绪、停止调用，验证生命周期和反向对照。
4. 跑针对性实机验证，提交与归档后向 04 交接。
