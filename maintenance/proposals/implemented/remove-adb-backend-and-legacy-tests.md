# 提案：彻底移除 Go 内部 `backend="adb"` 分支、旧 ADB/root 测试并推行引擎 6 组并行测试

状态：已实现（实现提交 `334d748e0f2985abf8f615126dae2753589f78ba`，2026-12-03）。
实现与验证记录见[验证记录](../../verification/remove-adb-backend-and-legacy-tests.md)。
基线提交：`04ef44cea7a68205e2f538b7ffbfc888a7c7ed3f`（分支 `master`，`2026-12-03`）。
适用范围：`cmd/device-service` 配置与启动流程、`internal/android` 设备适配器与单测、`internal/engine` 设备接口/后端开关与单测、`AGENTS.md` / `maintenance/process.md` / `maintenance/decisions.md` 测试执行规范与 `scripts/test-engine.ps1`。
影响范围：`cmd/device-service/*`、`internal/android/*`、`internal/engine/*`、`AGENTS.md`、`maintenance/process.md`、`maintenance/decisions.md`、`scripts/test-engine.ps1`、`maintenance/verification/remove-adb-backend-and-legacy-tests.md`、`maintenance/status.md`。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`cmd/device-service/config.go`、`cmd/device-service/main.go`、`internal/android/device.go`、`internal/android/shizuku.go`、`internal/engine/engine.go`、`internal/engine/shell.go`、`internal/engine/start.go`、`internal/engine/app_kill.go`）。

---

## 0. 摘要

本项目已全面切换至控制 App 自部署 `backend="shizuku"`（对应 [07-single-apk-deployment-and-release.md](../shizuku-self-deploy/07-single-apk-deployment-and-release.md#L69-L76) 预留的“后续提案 B”），但 Go 侧 `cmd/device-service`、`internal/android` 与 `internal/engine` 仍残留 `backend="adb"`、ADB/`su` 执行分支、死接口及旧 ADB/root 单测；同时 `internal/engine` 串行全量测试在基线上已超过 900s（各首字母基线累计约 `1012.5s`）。本提案采用**全链路彻底收口路线**：在 `cmd/device-service`、`internal/android` 与 `internal/engine` 删除 ADB/`su` 实现与双分支（配置 `backend=""` 默认 `"shizuku"`、移除 `Config.ADB`、保留 `shell(root=true) -> 409 root_unavailable` 协议拒绝门控以衔接后续 Shizuku Root 提案），把借 `fakeADB` 或 `ShizukuBackend=false` 运行的共享适配器测试与引擎测试桩迁移到 Shizuku 世代模型，并把 `internal/engine` 按 `Test` 后首字母拆分为时间均衡的 **6 组并发执行**（单组超时放宽至 **20 分钟**）写入项目开发/流程规范。本次不修改 `docs/`，交付范围经用户调整为仅完成 Go `linux/arm64` 交叉编译与本机全量 `go test` 验证。

## 1. 问题

### 1.1 现象与代价

1. **双后端与双轨道漂移**：生产 APK 已固定输出与校验 `"backend":"shizuku"`，但 Go 内部仍保留 `backendADB` 与大量 `if ShizukuBackend` 分支，甚至 `internal/engine` 的 `DefaultConfig()` 仍把 `ShizukuBackend`/`ShizukuVirtualDisplay` 默认为 `false`，使约 40 余个引擎测试文件实际运行在与生产 Shizuku 世代绑定逻辑不同的旧分支上。
2. **ADB/`fakeADB` 测试耦合掩盖共享逻辑迁移需要**：`internal/android` 中多个测试文件名义上调用 `android.New` + `fakeADB`，但实际覆盖的是 Shizuku 与旧 ADB 共用的上层解析/生命周期/RPC 契约逻辑；同时 `cmd/device-service/main_test.go` 借用 `"backend": "adb"` 在 Windows 绕过 `shizuku.Listen` 平台检查。
3. **引擎串行全量测试已超过 900s 上限**：按 `04ef44cea7` 基线实测，`internal/engine` 全部 766 项顶层 `Test*` 用例无一使用 `t.Parallel()`，单字母组实测耗时累计达 `1012.5s`（`2026-11-28` 串行曾达 `917.826s`，近期已有 15m 超时复跑记录），已不适合作为后续日常验证的唯一串联模式；同时基线上已有 2 项遗留失败（`TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 与 `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh`），在 15m 超时或未分组混跑时极易延误定位。

### 1.2 证据链

1. **控制端已完全切至 Shizuku**：
   - [SelfDeployConfigDocument.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployConfigDocument.java#L49) 固定生成 `"backend":"shizuku"`；
   - [SelfDeployConfig.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployConfig.java#L301-L302) 仅接受 `"shizuku"`，否则抛出 `ConfigException`。
2. **`cmd/device-service` 与 Windows 测试耦合点**：
   - [config.go](../../../cmd/device-service/config.go#L26-L31)、[config.go](../../../cmd/device-service/config.go#L49)、[config.go](../../../cmd/device-service/config.go#L77-L79)、[config.go](../../../cmd/device-service/config.go#L89)、[config.go](../../../cmd/device-service/config.go#L119-L160) 保留 `Config.ADB`、`backendADB = "adb"`、`backend="" -> backendADB` 默认规则、`validateBackend` 双分支、`backend == backendShizuku &&` 守卫与 `commandTimeout` 分支；且 [config.go](../../../cmd/device-service/config.go#L5) 导入 `encoding/json/v2`，[config.go](../../../cmd/device-service/config.go#L62) 未开启未知成员拒绝（同仓库 [internal/protocol/json.go](../../../internal/protocol/json.go#L32) 使用 `json.RejectUnknownMembers(true)`）。
   - [main.go](../../../cmd/device-service/main.go#L91-L115)、[main.go](../../../cmd/device-service/main.go#L144-L153)、[main.go](../../../cmd/device-service/main.go#L194-L204)、[main.go](../../../cmd/device-service/main.go#L259-L275)、[main.go](../../../cmd/device-service/main.go#L299-L329) 仍分支构造 `android.New`、下发 `ShizukuBackend`/`ShizukuVirtualDisplay`、跳过 `shizuku.Listen` 并走 `prepareDevice` / `StopU2`。
   - [platform_other.go](../../../internal/android/shizuku/platform_other.go#L9-L11) 在 `!linux`（含 Windows）上使 `shizuku.Listen` 返回 `ErrUnsupportedPlatform`（[main.go](../../../cmd/device-service/main.go#L148) 直接退出码 `5`），而 [main_test.go](../../../cmd/device-service/main_test.go) 目前用 `"backend": "adb"` 在 Windows 绕过该步去测 HTTP 端口占用（退出 `6`）和 stdin EOF 退出（`0`）。
3. **`internal/android` 中的 ADB/`su` 与共享模块事实**：
   - ADB/root 专属实现：`device.go:31-33,48-50,52,54,72,80,97-106,134-203,234-459,500-519`（`defaultADBPath`/`defaultU2Port`/`defaultRemoteJar`、`Config.AdbPath`/`Serial`/`U2Port`/`RemoteJarPath`/`RemoteAppList`、`adbArgs`/`exePath`/subprocess `run`/`runInput`/`runInputMode`/`runInputModeStarted`/`isADB*Stderr`/`Execute`/`Prepare` 非 Shizuku 分支与 `testEnv`/`mu`/`server`；注意 `defaultControlPackage` `:34`、`LocalJarPath` `:51`、`validateConfig` `:205-210`、`validPackageName` `:212-224`、`Shell`/`shellWith`/`shellChecked` `:464-489` 与 `verifyLocalJar` 为 [shizuku.go](../../../internal/android/shizuku.go#L200-L207) 等共用，不可误删）、`errors.go:14-18,69-70,85-99`（`"adb_*"` 错误码字面量与 `errADBMissing`/`errNoADBOnShizuku`/`execFailure`；全仓检索证明 `"adb_transport_failed"` 等 5 个字面量仅出现在 `errors.go` 自身）、`executor.go` 的 `adbExecutor`、`execution.go:14,22,31,73` 的 `shellV2` 检查（注意：`ExecutionIdentity` `:44`、`readExecutionToken` `:100`、`runShellV2` `:124` 为 [shizuku.go](../../../internal/android/shizuku.go#L464) 共用，不可删除）、`artifact.go:33-51` 的 `adbArtifactTransport`、`u2.go:40-218` 的 `adbU2Launcher`/`serverProcess`、`rpc.go:72,87,92-97,206-207` 的静态 ADB 回退、`helper.go` 的 `StartDisplayHelper`/`resolveControlApp`/`parseControlIdentity`（注意：`helper.go` 中的 `shellQuote` 被 `applist.go`/`artifact.go`/`force_stop.go`/`package_identity.go`/`process.go`/`shell.go` 广泛共用，必须保留迁移）、`force_stop.go:39-41` 的非 Shizuku `RootAvailable` 分支、`process.go` 的 `readTicksBatch` `su -c` 二次扫描与未在引擎调用的 `KillProcess`、`shell.go:86,241,461,601,814,827-842` 的 `RootAvailable` 与 `su -c` / `exec-out` 分支；`shellrunner.sh:7` 仅注释提及 `adb shell`。
   - 共享单测与夹具借用：`fake_test.go` 除 `fakeADB` 桩（`L88-L90`、`TestMain` at `L109`）外，还存放了被 `shizuku_test.go`、`executor_test.go`、`process_test.go` 共用的 `stubAnswer`（`:273`）、`testBootID`（`:497`）、`pngFixture`（`:529`）、`launchStackListing`（`:549`）；`applist_test.go`、`artifact_test.go`、`dumpsys_test.go`（`429,468` 任务解析部分；`574-593` `parseControlIdentity` 属 `StartDisplayHelper` 已废弃）、`executor_test.go`、`force_stop_test.go`、`input_transport_boundary_test.go`、`launch_test.go`、`lifecycle_test.go`、`package_identity_test.go`、`process_test.go`、`rpc_test.go`、`shell_test.go`、`text_rpc_contract_test.go`、`transport_test.go` 仍通过 `newStubDevice`/`rpcDevice`/`artifactDevice`/`lifecycleDevice` 挂接测试。
4. **`internal/engine` 双开关、死接口与基线测试耗时**：
   - [engine.go](../../../internal/engine/engine.go#L103-L104)、[engine.go](../../../internal/engine/engine.go#L261-L289)、[engine.go](../../../internal/engine/engine.go#L781-L819) 仍持 `ShizukuBackend` / `ShizukuVirtualDisplay`、`StartDisplayHelper` / `RootAvailable` / `KillProcess` 与 `SetDeviceReady(bool)`；实际调用点散布在 [app_kill.go](../../../internal/engine/app_kill.go#L273-L407)、[capture.go](../../../internal/engine/capture.go#L58)、[cleanup.go](../../../internal/engine/cleanup.go#L181-L774)、[operations.go](../../../internal/engine/operations.go#L474)、[retirement.go](../../../internal/engine/retirement.go#L660-L706)、[shell.go](../../../internal/engine/shell.go#L251-L268)、[start.go](../../../internal/engine/start.go#L158-L290)、[ui_execution.go](../../../internal/engine/ui_execution.go#L338)。其中 `KillProcess` 在 `internal/engine` 生产代码零调用；`shell(root=true)` 在 Shizuku 路径（[shell.go](../../../internal/engine/shell.go#L251-L254)）直接返回 `409 root_unavailable`，并不经由 `RootAvailable`。同时测试侧存在 4 处耦合：`fake_kill_v31_test.go:112` 在 `ForceStopAvailable` 内委托 `f.RootAvailable`；`engine_test.go:216-218` 的 `PrepareShizukuDisplay` 经 `StartDisplayHelper` 累加 `helperCalls`，而 `concurrency_test.go:25-30,574-595` 的 `hookedDevice` 只拦截 `StartDisplayHelper`；`snap_test.go:320-321` 与 `text_write_evidence_test.go:596-605` 在活动会话内通过 `SetDeviceReady(false)->SetDeviceReady(true)` 测试可逆 `!e.deviceReady` 防御分支（不可直接替换为不可逆撤销会话的 `HandleDeviceDisconnected`）；`diagnose_scope_test.go:34,93` 直接结构初始化 `deviceReady: true`。
   - 基线 `04ef44cea7` 按 `Test` 后首字母在 6 线程并行测量结果（`go test -c ./internal/engine` + `-test.run ^Test[<letter>] -test.count=1`，全部 766 项顶层用例）：`A=298.91s (196)`、`S=266.98s (177)`、`T=106.39s (72)`、`P=89.06s (50)`、`I=48.37s (31)`、`W=45.45s (35)`、`R=30.33s (54)`、`B=29.13s (27)`、`O=23.78s (23)`、`Q=19.09s (22)`、`K=12.41s (9)`、`C=11.78s (17)`、`F=7.25s (3)`、`U=5.79s (6)`、`D=5.19s (17)`、`E=3.83s (4)`、`L=3.27s (5)`、`V=2.79s (2)`、`N=1.65s (7)`、`M=1.03s (6)`、`G=0.02s (3)`、`H/J/X/Y/Z=0`，合计 CPU 耗时 `1012.5s`。单独验证 `^Test[LR]`，基线已有两项失败：`TestRecoveryPendingCreateCannotExpireAwayReportedDisplay`（`recovery_test.go:259`）与 `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh`（`ui_execution_test.go:233`）。
5. **现行测试与仓库说明文档**：[AGENTS.md](../../../AGENTS.md#L97-L100)、[maintenance/process.md](../../process.md#L163-L164) 与 [maintenance/process.md](../../process.md#L256-L257)、[maintenance/decisions.md](../../decisions.md#L496-L505)（`D41`）仍写“引擎测试单次命令超时 15 分钟”，尚未规定“引擎包独立于非引擎包执行、按 `Test` 首字母分 6 组并行、单组 20 分钟超时”；同时 [AGENTS.md](../../../AGENTS.md#L112) 目录表仍将 `internal/android/` 概括为 `ADB、u2 RPC、制品管理与受管执行链`。

### 1.3 为什么直觉会出错

1. **直接按文件名删除 `internal/android/*_test.go` 会丢失 Shizuku 覆盖率**：例如 `applist_test.go`、`launch_test.go`、`force_stop_test.go`、`package_identity_test.go`、`rpc_test.go`、`text_rpc_contract_test.go`、`artifact_test.go` 验证的是 Shizuku 也在用的逻辑，只是历史夹具恰巧调用了 `newStubDevice`/`rpcDevice`，必须**迁移夹具**而不是删文件。
2. **盲目在 `internal/engine` 删除 `ShizukuBackend` 开关而不更新测试夹具会导致大量既有单测全红**：因为 [engine_test.go](../../../internal/engine/engine_test.go#L534) 等旧测试调用 `SetDeviceReady(true)` 时 `deviceGeneration` 仍为 `0`，一旦无条件启用世代校验，[capture.go](../../../internal/engine/capture.go#L58)、[ui_execution.go](../../../internal/engine/ui_execution.go#L338) 等会立刻因 `TransportGenerationOf(ctx) == 0` 拒绝工作；必须同步把引擎测试夹具切到 `SetDeviceGenerationReady`。
3. **简单把 `A–Z` 均等分字母段会导致严重负载倾斜**：按 `[A-D]/[E-H]/...` 切分，会让 `A+B+C+D` 超过 `345s` 而 `[E-H]` 仅 `11s`；必须依据实测 `A`（`298.9s`）与 `S`（`267.0s`）各占 ~26–30% 的事实单独成组，并将余下字母按实测时间均分到其余 4 组，同时保留与 `go test ./internal/engine -list '^Test'` 的完备性断言防止新增用例遗漏。
4. **“同时删除 `shell.root` 协议拒绝门控”会误伤后续 Shizuku Root 提案**：[07-single-apk-deployment-and-release.md](../shizuku-self-deploy/07-single-apk-deployment-and-release.md#L74) 已规划后续提案 A（Shizuku Root 模式），目前保留 `shell(root=true) -> 409 root_unavailable` 属于对外契约连续性的一部分，不应作为 ADB 清理被砍掉。

## 2. 目标与非目标

**目标**：
1. 从 `cmd/device-service`、`internal/android`、`internal/engine` 彻底删除 `backend="adb"` 分支、ADB/`su` 传输与执行代码、`Config.ADB`、死接口（`StartDisplayHelper`、`RootAvailable`、`KillProcess`）以及纯 ADB/root 旧测试。
2. `cmd/device-service/config.go` 在 `backend` 为空时默认 `"shizuku"`，拒绝 `"adb"` 及任意非 `"shizuku"` 值，并严格拒绝未知字段（含遗留 `"adb"` 对象）。
3. 迁移 `internal/android` 共享测试与 `internal/engine` 测试夹具至 Shizuku 世代模型，保证零覆盖率回退。
4. 落地 `internal/engine` **独立执行且按 `Test` 首字母分 6 组并行测试（单组 20m 超时、有遗漏检查）**，并同步更新 `AGENTS.md`、`maintenance/process.md`、`maintenance/decisions.md`（新增 `D43`）。
5. 按用户调整后的交付范围，完成 Go `linux/arm64` 交叉编译与本机全量 `go test` 验证并留档。

**非目标**：
1. 不修改 `docs/` 下任何文件（待后续专项文档整理）。
2. 不实现 Shizuku Root 模式（后续提案 A）；不改动 `/api/*` 请求/响应字段结构与 `contract_version`。
3. 本次不重编或覆盖安装控制 App APK，不重编 `build/mcp-probe.exe`，不执行实机闭环（由用户在本次需求明确调整交付范围）。
4. 不顺带篡改无关的基线遗留失败（若 `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 与 `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh` 仍复现，在验证记录中如实区分基线已知失败与本次回归）。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 继续留存 `backend="adb"`、ADB/`su` 测试与 15m 串行引擎测试 | 双后端继续老化；引擎测试频繁撞 900s 上限复跑 | 引擎单测跑在 `ShizukuBackend=false` 分支掩盖线上世代缺陷 |
| R2 保守边界（仅清 `cmd` + `internal/android`） | 删除 `cmd/device-service` 与 `internal/android` ADB 代码/测试，暂留 `engine` 的 `ShizukuBackend`/`ShizukuVirtualDisplay` 与死接口 | 改动较小，暂不动 40+ 引擎测试夹具 | `engine` 内仍残留 `StartDisplayHelper`/`KillProcess`/`RootAvailable` 死路径与 `SetDeviceReady(bool)` 语义分裂 |
| **R3 路线 A（选定）：全链路彻底收口 + 6 组并行测试规范** | 一并清除 `cmd/device-service`、`internal/android`、`internal/engine` 双分支与死接口；迁移共享与引擎测试夹具；建立 6 组并行引擎测试脚本并更新开发规范 | 需迁移 `internal/android` 共享单测夹具及 `internal/engine` 夹具 `SetDeviceGenerationReady`；需谨慎保持 Windows `main_test.go` 与 `shell(root=true)` 409 门控 | 若夹具迁移遗漏世代绑定，非 `0` 代次校验会让旧单测失败；若并行分组未校验 `-list` 总和，未来新字母/特殊命名用例可能漏跑 |

**选择理由**：用户已确认选择 **路线 A**，且一次收口 `engine` 可彻底消灭“测试默认值与生产模式不一致”的结构性隐患；同时通过 `scripts/test-engine.ps1` 内建的 `-list '^Test'` 完备性校验与实测时间均衡分组，把 `>900s` 串行引擎验证压缩为约 5 分钟墙钟并行。

## 4. 判据

1. **配置接入判据**：
   - `config.json` 中 `backend` 省略或 `""` -> 加载成功且有效后端为 `"shizuku"`；
   - `backend == "adb"` 或其它非 `"shizuku"` 值 -> `loadConfig` 返回明确错误（不回显敏感路径/凭据）；
   - JSON 中存在 `"adb"` 字段或其它未声明顶层字段 -> `loadConfig` 因严格未知字段校验拒绝，且 `Config` 结构体不含 `ADB` 字段。
2. **符号与分支清理判据**：
   - `cmd/device-service`、`internal/android`、`internal/engine` 编译产物中不存在 `backendADB`、`android.New`（ADB 构造）、`adbExecutor`、`adbArtifactTransport`、`adbU2Launcher`、`serverProcess`、`StartDisplayHelper`、`RootAvailable`、`KillProcess`、`ShizukuBackend`、`ShizukuVirtualDisplay`、`verifyShellV2`、`setShellV2`、`shellV2Confirmed`、`SetDeviceReady`、`adb_*` 错误码字面量与 `su -c` 调用。
   - `internal/engine` 对 `shell(root=true)` 在 Shizuku 模式下继续在派发前拒绝为 `protocol.CodeRootUnavailable`（HTTP 409 `root_unavailable`）。
3. **测试与文档判据**：
   - `scripts/test-engine.ps1` 校验 6 组正则表达式匹配顶层测试之和严格等于 `go test ./internal/engine -list '^Test'` 总数；
   - 6 组均在 **20 分钟** 单组超时内并行运行，非引擎包独立全部通过，Windows 本机 `cmd/device-service` 启动测试通过，且 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 零错误通过；
   - `git diff --name-only` 下 `docs/` 零变更，`AGENTS.md` 第 24 条、`maintenance/process.md` 与 `maintenance/decisions.md`（`D43`）口径完全一致。

## 5. 算法（核心配置收敛与 6 组并行引擎调度）

### 5.1 `cmd/device-service` 唯一 Shizuku 启动与 `loadConfig`

```text
loadConfig(path):
  read bytes -> StrictJSONUnmarshal_v2(json.RejectUnknownMembers(true)) // rejecting trailing values & unknown fields e.g. "adb", preserving redacted error messages
  if cfg.Backend == "" -> cfg.Backend = "shizuku"
  if cfg.Backend != "shizuku" -> error("backend must be shizuku")
  validate cfg.Shizuku (SocketPath required, TimeoutSeconds default 8, range 1..15)
  require cfg.Shizuku.Token != cfg.Tokens.Agent

run(...):
  cfg := loadConfig(...)
  deviceAdapter := android.NewShizuku(...)
  bridge, err := listenShizuku(cfg.Shizuku.SocketPath, cfg.Shizuku.Token, ...)
  if err != nil -> exit code 5
  httpServer := listenLoopback(cfg.Server.Port)
  if err != nil -> exit code 6
  start coordinateShizuku(...)
  writeReadyReceipt()
  waitForEOFOrSignal() -> stopService(stopBridge.Close(), engine.Shutdown()) -> exit code 0
```

### 5.2 `internal/engine` 6 组首字母并发划分与均衡预估

基于基线提交 `04ef44cea7` 在当前主机 16 逻辑核心上的实测数据（各字母独跑耗时累加 `1012.5s`，共 766 项顶层测试），按 `Test` 后首字母划分为 6 个互不相交且并集完备覆盖 `[A-Z]` 的分组：

| 组号 | `-run` 正则 | 包含首字母 | 用例数（基线） | 实测累加耗时预估 | 说明 |
| --- | --- | --- | ---: | ---: | --- |
| G1 | `^Test[A]` | `A` | 196 | **~298.9s** | 含 `Act`(138)、`App`(57)，单字母即占总量 ~29.5%，独立成组 |
| G2 | `^Test[S]` | `S` | 177 | **~267.0s** | 含 `Scroll`/`Shell`/`Settle`/`Snap`/`Stop` 等，单字母占 ~26.4%，独立成组 |
| G3 | `^Test[J-P]` | `J..P` | 100 | **~131.2s** | 含 `P`(89.1s)、`O`(23.8s)、`K`(12.4s)、`L`(3.3s)、`N`(1.7s)、`M`(1.0s)、`J`(0) |
| G4 | `^Test[T]` | `T` | 72 | **~106.4s** | 含 `Text`/`Tier`/`Tap`，独立成组使 G3–G6 四组耗时极度接近 |
| G5 | `^Test[B-I]` | `B..I` | 102 | **~105.6s** | 含 `I`(48.4s)、`B`(29.1s)、`C`(11.8s)、`F`(7.3s)、`D`(5.2s)、`E`(3.8s)、`G`(0.02s)、`H`(0) |
| G6 | `^Test[QRU-Z]` | `Q, R, U..Z` | 119 | **~103.5s** | 含 `W`(45.5s)、`R`(30.3s)、`Q`(19.1s)、`U`(5.8s)、`V`(2.8s)、`X/Y/Z`(0) |

- **调度流程（`scripts/test-engine.ps1`）**：
  1. 显式设置 `GOEXPERIMENT=jsonv2`，执行 `go test ./internal/engine -list '^Test'`，过滤只保留严格大小写敏感 `-cmatch '^Test'` 的测试名称行（排除尾部 `ok ...` 汇总行），获取全量顶层用例清单 `N_all`；
  2. 分别以 6 组正则检查并集覆盖（使用 `-cmatch` 区分大小写），要求每一顶层测试恰好匹配 1 组且并集总计严格等于 `N_all`；若未来新增非常规命名用例（如 `Test_...`）导致漏组，立即非零失败阻止假绿；
  3. 再以 `ThrottleLimit = 6` 并发启动 6 个 `go test ./internal/engine -run <regex> -count=1 -timeout 20m`（每组各自在包工作目录下执行，基线静态扫描确认 `internal/engine/*_test.go` 无固定端口/共享文件名冲突）；
  4. 汇总输出各组实际耗时、退出码与失败明细，任一组非零则返回失败退出码。
  5. **预期墙钟耗时**：G3–G6（`~103–131s`）在前 ~2 分钟内完成并释放核心资源，墙钟由 G1/G2 决定，预计整体从串行 `1012.5s`（`>15m`）降至 **约 5 分钟**，并以 `20m` 单组上限吸收系统负载波动。

## 6. 实现方案

### 6.1 接口与文件

| 文件 / 目录 | 改动 |
| --- | --- |
| `cmd/device-service/config.go` | 移除 `backendADB` 与 `Config.ADB`；`cfg.Backend == ""` 默认置 `"shizuku"`；将 `json.Unmarshal(data, &cfg)` 升级为带 `json.RejectUnknownMembers(true)` 的 `encoding/json/v2` 解码（拒绝未知字段 `"adb"` 与尾随 JSON 值，同时保持错误字符串脱敏）；`validateBackend` 仅认 `backendShizuku`；清理 `L89` 的 `cfg.Backend == backendShizuku &&` 与 `L155-160` `commandTimeout()` 的分支。 |
| `cmd/device-service/main.go`, `shizuku.go` | 无条件构造 `android.NewShizuku` 与 `listenShizuku(...)`（包内变量默认指向 `shizuku.Listen`）；删除 `prepareDevice`、`bridge == nil` 分支、`stopBridge != nil` / `StopU2` else 分支以及 `engineConfig.ShizukuBackend`/`ShizukuVirtualDisplay` 赋值；启动前仅依赖 `Engine` 初始未就绪态而非 `SetDeviceReady(false)`。 |
| `cmd/device-service/config_test.go`, `main_test.go` | 删除 `"adb"` 后端 defaults 用例；补测 `backend=""` 默认 `"shizuku"`、`"backend":"adb"` 报错、携带 `"adb":{...}` 未知字段被拒绝；`main_test.go` 改为 `"backend":"shizuku"` 并通过测试注入 `listenShizuku` 在 Windows 保住端口冲突退出 `6` 与 EOF 退出 `0` 测试。 |
| `internal/android/device.go` | 删除 `backendKind`/`backendADB`/`backendShizuku`、`New`、`adbArgs`/`exePath`/`command`/`boundedBuffer`/`run`/`runInput`/`runInputMode`/`runInputModeStarted`/`isADBTransportStderr`/`isADBFailureStderr`/`Execute`/`Prepare` 非 Shizuku 分支、`shellV2`/`testEnv`/`mu`/`server` 字段、`defaultADBPath`/`defaultU2Port`/`defaultRemoteJar` 及 `Config` 中的 `AdbPath`/`Serial`/`U2Port`/`RemoteJarPath`/`RemoteAppList`；核查并保留 `defaultControlPackage`、`LocalJarPath`、`Shell`/`shellWith`/`shellChecked`（`:464-489`）、`verifyLocalJar` 及供 `httptest` 使用的 `testBase`（或待测试全切动态 `shizukuSession` 后一并清理）。 |
| `internal/android/errors.go` | 删除 `errADBMissing`、`errNoADBOnShizuku`、`execFailure`；将 `CodeTransport`/`CodeCancelled`/`CodeTimeout`/`CodeExitCode`/`CodeOutputTooBig` 字符串改为 `"transport_failed"`/`"cancelled"`/`"timeout"`/`"exit_code"`/`"output_oversize"`。 |
| `internal/android/executor.go`, `execution.go` | 删除 `adbExecutor`、`verifyShellV2`、`setShellV2`、`shellV2Confirmed`、`shellV2Feature`；`executor()` 无条件返回 Shizuku 执行器；保留 `execution.go` 的 `ExecutionIdentity`、`readExecutionToken`、`runShellV2`（改为基于统一 `shortCommandExecutor` 执行）。 |
| `internal/android/artifact.go`, `u2.go`, `rpc.go`, `shizuku.go` | 删除 `adbArtifactTransport`、`adbU2Launcher`、`serverProcess`、`rpc.go`（`:72,87,92-97,206-207`）静态 ADB 地址回退与无 bearer 分支；`artifacts()`/`launcher()` 直接使用 Shizuku 实现；清理 `shizuku.go` 中不再需要的空回退注释/分支。 |
| `internal/android/helper.go`, `force_stop.go`, `process.go`, `shell.go`, `shellrunner.sh` | 删除 `StartDisplayHelper`、`rootDisplayMain`、`resolveControlApp`、`parseControlIdentity`、`RootAvailable`、`KillProcess`、`readTicksBatch` 中 `su -c` 二次读取与 `shell.go` 所有 `su -c` / `adb exec-out` 分支；将共享 `shellQuote` 移至 `shell.go`（并删除 `helper.go`）；`ForceStopAvailable` 删除非 Shizuku 分支（直接按 Shizuku 状态判定）；`shellrunner.sh:7` 仅清除旧注释，不改 runner 协议行为。 |
| `internal/android/*_test.go` | **前置抽出共享测试夹具**：先把 `fake_test.go` 中被多个保留测试引用的 `stubAnswer`（`:273`）、`testBootID`（`:497`）、`pngFixture`（`:529`）、`launchStackListing`（`:549`）移入独立辅助文件。**删除纯 ADB/root 测试**：移除 `fake_test.go`（含 `fakeADB` 与 `TestMain`）、`live_device_test.go`、`live_u2_test.go`、`execution_test.go`、`dumpsys_test.go` 中 `TestParseControlIdentity`、以及 `artifact_test.go`/`executor_test.go`/`force_stop_test.go`/`lifecycle_test.go`/`process_test.go`/`shell_test.go`/`transport_test.go`/`shizuku_test.go` 中的纯 ADB/`su`/`RootAvailable`/`KillProcess`/`StartDisplayHelper`/`errNoADBOnShizuku` 用例。**迁移共享与边界测试**：将 `applist_test.go`、`artifact_test.go`、`dumpsys_test.go`（tasks 解析）、`executor_test.go`、`force_stop_test.go`、`input_transport_boundary_test.go`、`launch_test.go`、`lifecycle_test.go`、`package_identity_test.go`、`process_test.go`、`rpc_test.go`、`shell_test.go`（托管 shell 生命周期）、`text_rpc_contract_test.go`、`transport_test.go`（共享校验与截图/采集）迁至 Shizuku 测试通道/`recordingExecutor` 夹具，并确保 `shizuku_test.go` + 迁移后的 `executor_test.go`/`input_transport_boundary_test.go` 接续覆盖原 `execution_test.go` 中的通用输入回执/校验/取消边界。 |
| `internal/engine/engine.go`, `device_connection.go`, `start.go`, `app_kill.go`, `shell.go`, `capture.go`, `cleanup.go`, `operations.go`, `retirement.go`, `ui_execution.go` | 移除 `Config.ShizukuBackend` 与 `Config.ShizukuVirtualDisplay` 及全部条件判断（等价于两项恒真后的简化路径）；从 `Device` 接口删除 `StartDisplayHelper`、`RootAvailable`、`KillProcess`；移除导出方法 `SetDeviceReady(bool)`，保留内部缓存字段 `e.deviceReady`（生产路径仅由 `SetDeviceGenerationReady`/`HandleDeviceDisconnected` 更新，并保留 `diagnose_scope_test.go:34,93` 结构字面量兼容），增加包内未导出测试辅助 `setDeviceReadyForTest(bool)` 供活动会话内可逆 `!e.deviceReady` 防御分支测试使用；`shell.go` 在 `req.Root` 时无条件拒绝为 `409 root_unavailable`。 |
| `internal/engine/*_test.go` | 删除 `fakeDevice`/`hookedDevice`/`ordinaryAdmissionIODevice` 等测试桩中的 `StartDisplayHelper`、`RootAvailable`、`KillProcess` 方法；将 `fake_kill_v31_test.go:112`（`fakeDevice.ForceStopAvailable`）改为在 `!availErr && !denied` 时直接 `return true, nil`；将 `fakeDevice.helperCalls++` 迁入 `PrepareShizukuDisplay`（`engine_test.go:216-218`），并将 `hookedDevice.StartDisplayHelper`（`concurrency_test.go:25-30`）重命名为 `hookedDevice.PrepareShizukuDisplay` 以保持 `TestStopBeforeDisplayProbeNeverAdmitsStart` 拦截有效；删除依赖旧 `RootAvailable()` 的 `TestShellRootDeniedDoesNotDispatch`（[shell_test.go](../../../internal/engine/shell_test.go#L475)）及相关纯 ADB-root 测试；保留并验证协议层 `shell(root=true) -> 409 root_unavailable` 测试（[app_shizuku_test.go](../../../internal/engine/app_shizuku_test.go#L82)）；将 `newHarness`、`engine_test.go`、`image_test.go`、`recovery_test.go`、`retirement_isolation_test.go`、`ui_recovery_test.go`、`snap_test.go:32`、`app_shizuku_test.go:40`、`app_kill_v31_test.go` 等的就绪初始化迁至 `SetDeviceGenerationReady(gen >= 1, ch)`，并将活动会话可逆掉线用例（`snap_test.go:320-321`、`text_write_evidence_test.go:596,605`）切换至 `setDeviceReadyForTest(bool)`。 |
| `scripts/test-engine.ps1` | 新增：使用 `GOEXPERIMENT=jsonv2` 与 `-cmatch` 校验 `go test ./internal/engine -list '^Test'` 顶层用例总数 == 6 组互斥并集后，并发运行 G1–G6（单组 `-timeout 20m`，`-count=1`），输出各组时间与结果。 |
| `AGENTS.md`, `maintenance/process.md`, `maintenance/decisions.md` | 更新 `AGENTS.md` 第 24 条与 `AGENTS.md:112` 目录说明（`ADB、` 改为 `Shizuku、`）、`maintenance/process.md` 测试验证规范，并在 `maintenance/decisions.md` 新增 `D43`：正式规定后续开发全量验证将 `internal/engine` 与非引擎包分离执行，且 `internal/engine` 通过 `scripts/test-engine.ps1` 按 `Test` 后首字母分 6 组并行、单组超时 20 分钟运行。 |

### 6.2 配置与取值

1. `cmd/device-service` 配置中 `backend` 默认空串 `""` -> 自动补齐 `"shizuku"`；唯一合法取值为 `"shizuku"`；`shizuku.timeout_seconds` 默认 `8`，合法范围 `1..15`（沿用现值）。
2. `scripts/test-engine.ps1` 参数：`-TimeoutMinutes` 默认 `20`，`-ThrottleLimit` 默认 `6`，固定 6 组字母模式 `^Test[A]`、`^Test[B-I]`、`^Test[J-P]`、`^Test[QRU-Z]`、`^Test[S]`、`^Test[T]`。

### 6.3 日志与可观测性

- [errors.go](../../../internal/android/errors.go#L14-L18) 的事件白名单错误码由 `"adb_*"` 改为通用 `"transport_failed"`、`"cancelled"`、`"timeout"`、`"exit_code"`、`"output_oversize"`，仅内部编码受控常量，`AGENTS.md` 第 10 条日志白名单约束不变（不记录路径、凭据、输入正文或原始异常文本）。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 强化：`engine` 与 `android` 不再维持第二条 ADB/root/静态端点头绪状态。 |
| STOP 不等待与单向消费（#2, #3） | 无影响；引擎世代撤销/退休状态机逻辑保持不变，反而因去掉 `ShizukuBackend=false` 分支而减少测试与线上路径不一致。 |
| 严格接入（#6） | 在 `cmd/device-service/config.go` 对自身服务配置文件同步启用未知字段与尾随 JSON 拒绝，阻断 `"adb"` 残余键静默被忽略。 |
| 日志白名单与消息边界（#10, #14） | 无新增非白名单字段，错误信息保持静态受控描述。 |
| 提案与测试独立验证规范（#16, #18, #24） | 由 `D43` 更新 #24，明确非引擎包单独执行 + `internal/engine` 6 组并行 20m 超时仍由主代理亲自执行、不委派 subagent。 |

### 6.5 契约与文档影响

- **契约与 `/api/*`**：完全不改变；`release/versions.json` 与 `contract_version` 不变。
- **`docs/` 目录**：按用户本轮明确指令**完全不修改 `docs/`**（`docs/architecture.md:51-52` 等残留 ADB 描述留待后续独立 `docs/` 整理阶段处理；因此本次提交不触发 `AGENTS.md` #15 `docs/` 审计门禁）。
- **开发/流程文档**：同步更新 `AGENTS.md` 第 24 条、`maintenance/process.md` 与 `maintenance/decisions.md`（`D43`），记录本次变更及后续强制采用的引擎 6 组并行验证流程。

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 彻底清除 Go 服务与适配器中 `backend="adb"`、ADB 子进程/`su -c` 分支与冗余接口，降低维护复杂度并避免“单测默认非 Shizuku、线上跑 Shizuku”的行为漂移。
2. 保留 `android` 共享适配器单测覆盖率不丢失，同时将 Windows 上 `cmd/device-service` 进程级测试解耦。
3. 把 `internal/engine` 耗时从 >900s–1012s 串行超时边缘压低至约 ~5 分钟 6 组并发完成（单组 20m 上限，零用例遗漏校验）。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 不会让手机支持 `shell(root=true)` | 本次有意保持 `409 root_unavailable` 拒绝门控；Shizuku Root 能力属后续提案 A。 |
| 不会自动修复基线既有 2 项独立失败 | 基线 `04ef44cea7` 已存在 `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 与 `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh` 两项失败；本提案范围不混入无关缺陷修复。 |
| 不会更新 `docs/` 内关于 `backend=adb` 的旧文字 | 用户明确要求本次不触碰 `docs/`，留待后续文档整理提案同步。 |
| 不提供本轮实机 APK 与 `mcp-probe.exe` 行为闭环证据 | 用户按 `AGENTS.md` #19 明确调整本次范围为 Go `linux/arm64` 交叉编译与本机全量 `go test`。 |

### 7.3 成本

- 运行时零额外耗时（反而消除每次调用中的无用后端分支判断）。
- 本机测试时并发 6 个 Go 测试进程峰值 CPU 与内存占用上升（在 16 核开发机可控），单组峰值内存略增。

## 8. 验证计划

### 8.1 单元测试（含反向对照）

| 用例 / 检查 | 期望 |
| --- | --- |
| **反向对照 1**：`cmd/device-service/config_test.go` 传入 `"backend": "adb"` 或包含 `"adb": {}` 块 | `loadConfig` 均返回非空错误（移除校验前若允许旧 `"adb"` 块或忽略未知字段则会失败）。 |
| **正例**：`cmd/device-service/config_test.go` 省略 `backend`（`""`） | `loadConfig` 成功且解析后 `Backend == "shizuku"`。 |
| **反向对照 2**：`cmd/device-service/main_test.go` 在 Windows 跑端口占用退出 `6` 与 EOF 退出 `0` | 通过注入测试 `listenShizuku` 均可稳定通过（不恢复旧 `"backend":"adb"` 绕路，若去掉钩子则在 Windows 因退出码 `5` 必红）。 |
| **反向对照 3**：`internal/engine` 中 `app_shizuku_test.go` 对 `shell(root=true)`，以及无有效 `TransportGenerationOf(ctx)` 的请求（`capture`/`ui_execution`） | 无任何 `RootAvailable`/`KillProcess`/`StartDisplayHelper`/`ShizukuBackend` 开关下，`shell(root=true)` 在零设备派发前返回 `409 root_unavailable`；未绑定非零代次请求无条件拒绝（证明世代绑定不再依赖旧 `ShizukuBackend=false` 默认跳过）。 |
| **迁移验证**：`internal/android` 全部保留与迁移后的包内单测 + 全量非引擎 Go 包 | `go test -count=1` 对所有非引擎包（`cmd/...`、`internal/android/...` 等）全部 `ok`。 |
| **引擎 6 组并行校验**：`scripts/test-engine.ps1`（先检查 `go test ./internal/engine -list '^Test'` 总数 == 6 组之和，再并发运行 G1–G6，每组 `-timeout 20m`） | 6 组并集覆盖率 100%，除基线已知且已提前记录对照的失败（如有）外零新增失败；验证 `scripts/test-engine.ps1` 在故意少掉一个分组字母时能够立即在 `-list` 校检阶段拦截失败。 |
| **交叉编译**：`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 退出码 `0`。 |

### 8.2 实机/系统级

- **未执行**（按用户在本轮明确调整的交付范围：仅完成 Go `linux/arm64` 交叉编译与本机全量 `go test` 验证，不重编 APK / `mcp-probe.exe`，不执行实机闭环）。

### 8.3 记录

- 验证记录将写入 `maintenance/verification/remove-adb-backend-and-legacy-tests.md`，精确写明实现提交、Go/OS 环境、非引擎包执行命令与结果、`scripts/test-engine.ps1` 6 组各自的命令/耗时/结果、基线对照结论与未执行实机交付的原因。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 清理深度 | 采用路线 A：`cmd/device-service`、`internal/android`、`internal/engine` 全链路清掉 `backend="adb"`、ADB/`su`、死接口与双开关。 |
| `backend` 默认与 `"adb"` 字段处理 | `backend == ""` 默认 `"shizuku"`；删除 `Config.ADB`；`encoding/json/v2` + `json.RejectUnknownMembers(true)` 拒绝 `"backend":"adb"` 与未知字段。 |
| Root 协议门控 | 删除 `Device.RootAvailable`/`KillProcess`/`StartDisplayHelper` 及旧 ADB-root 测试，保留 `shell(root=true) -> 409 root_unavailable`。 |
| 构造器与内部错误码字面量 | `android.NewShizuku` 保留名称减少无效扩散；`errors.go` `"adb_*"` 内部常量串改为通用命名。 |
| `cmd/device-service/main_test.go` Windows 策略 | 引入包内只测试可替换 `listenShizuku` 钩子，保住 Windows 退出 `6` / `0` 测试。 |
| `Engine.SetDeviceReady` 与共享测试 | 删导出 `SetDeviceReady(bool)`、保留内部 `e.deviceReady` 字段并增 `setDeviceReadyForTest` 供活动会话防御分支单测使用；`internal/android` 与 `internal/engine` 共享测试分别迁至 Shizuku 通道与 `SetDeviceGenerationReady`。 |
| 引擎分组并行测试规范 | 非引擎包与 `internal/engine` 分开跑；`internal/engine` 按 `^Test[A]`、`^Test[B-I]`、`^Test[J-P]`、`^Test[QRU-Z]`、`^Test[S]`、`^Test[T]` 6 组并行、单组超时 `20m`，由 `scripts/test-engine.ps1` 执行并更新 `AGENTS.md`（#24 与 `:112`）、`maintenance/process.md`、`maintenance/decisions.md`（`D43`）。 |
| `docs/` 与发布交付范围 | 不触碰 `docs/`（不触发文档审计门禁）；仅完成 `linux/arm64` 交叉编译与本机全量 `go test`。 |

### 9.2 未决

- 暂无阻塞实施的未决项（待独立只读 subagent 复检与用户最终确认后进入实施）。

## 10. 实施顺序

1. **Step 1 — `internal/android` 实现与测试清理/迁移（可与 Step 4 并行独立准备规范，但代码建议按依赖由下而上）**：先抽离 `fake_test.go` 共享夹具，再清理 `device.go`/`errors.go`/`executor.go`/`execution.go`/`artifact.go`/`u2.go`/`rpc.go`/`helper.go`/`force_stop.go`/`process.go`/`shell.go`/`shellrunner.sh`/`shizuku.go`，迁移共享测试并删纯 ADB/root 测试；执行 `go test -count=1 ./internal/android/...` 验证全绿。
2. **Step 2 — `internal/engine` 接口/分支清理与夹具迁移**：删除 `ShizukuBackend`/`ShizukuVirtualDisplay`/`StartDisplayHelper`/`RootAvailable`/`KillProcess`/`SetDeviceReady`，保留 `e.deviceReady`、`setDeviceReadyForTest` 与 `shell(root=true) -> 409 root_unavailable`，同步更新 `fake_kill_v31_test.go:112`、`hookedDevice.PrepareShizukuDisplay`、迁移引擎测试夹具至 `SetDeviceGenerationReady` 并删旧 ADB-root 测试。
3. **Step 3 — `cmd/device-service` 配置与入口收口**：移除 `Config.ADB`、启用 `json.RejectUnknownMembers(true)`、`backend="" -> "shizuku"`、移除 `android.New` / `prepareDevice` / `stopBridge != nil`，补充 `listenShizuku` 测试钩子并更新 `config_test.go` / `main_test.go`；执行 `go test -count=1 ./cmd/...`。
4. **Step 4 — 6 组并行测试工具与开发规范文档同步（可与 Step 1–3 并行草拟，需在全量测试前到位）**：新增 `scripts/test-engine.ps1`；更新 `AGENTS.md` 第 24 条及 `:112`、`maintenance/process.md`、`maintenance/decisions.md`（新增 `D43`）；确保 `docs/` 零改动。
5. **Step 5 — 代码收敛后集中全量验证与两步提交**：由主代理亲自执行 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、非引擎全部 Go 包测试与 `scripts/test-engine.ps1` 6 组并行测试（20m 单组超时），先提交实现提交，再落盘验证记录 `maintenance/verification/remove-adb-backend-and-legacy-tests.md`、更新 `maintenance/status.md`、将本提案移入 `maintenance/proposals/implemented/` 并按 [maintenance/process.md](../../process.md#L187) 重写全部仓库相对链接（含正文与 §11 链接）后提交归档提交。

## 11. 实现结果

实现提交：`334d748e0f2985abf8f615126dae2753589f78ba`。实现与验证记录：[../../verification/remove-adb-backend-and-legacy-tests.md](../../verification/remove-adb-backend-and-legacy-tests.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 配置与入口唯一 Shizuku | [config.go](../../../cmd/device-service/config.go) 删除 `Config.ADB`、`backend="adb"` 与双分支，`backend="" -> "shizuku"` 并以 `json.RejectUnknownMembers(true)` 拒绝未知字段；[main.go](../../../cmd/device-service/main.go) 与 [shizuku.go](../../../cmd/device-service/shizuku.go) 只保留 `android.NewShizuku` + 可注入 `listenShizuku`，删除 `prepareDevice`、`StopU2` 与 `bridge == nil` 分支 |
| `internal/android` ADB/su 清理 | [device.go](../../../internal/android/device.go)、[errors.go](../../../internal/android/errors.go)、[executor.go](../../../internal/android/executor.go)、[execution.go](../../../internal/android/execution.go)、[artifact.go](../../../internal/android/artifact.go)、[u2.go](../../../internal/android/u2.go)、[rpc.go](../../../internal/android/rpc.go)、[process.go](../../../internal/android/process.go)、[shell.go](../../../internal/android/shell.go)、[shizuku.go](../../../internal/android/shizuku.go)；删除 `helper.go`、`adbExecutor`、`adbArtifactTransport`、`adbU2Launcher`、`serverProcess`、`shellV2`、`su -c`、`RootAvailable`、`KillProcess`、`StartDisplayHelper` 与 `errADBMissing`/`errNoADBOnShizuku`/`execFailure`；错误码改为 `transport_failed`/`cancelled`/`timeout`/`exit_code`/`output_oversize` |
| 共享测试迁移 | [fixtures_test.go](../../../internal/android/fixtures_test.go) 承载共享数据夹具、脚本化 `transcriptExecutor` 与绑定的 Shizuku 世代夹具；`applist`/`artifact`/`dumpsys` tasks/`executor`/`force_stop`/`launch`/`process`/`rpc`/`shell`/`text_rpc`/`transport` 等共享用例迁移；删除 `fake_test.go`、`live_device_test.go`、`live_u2_test.go`、`execution_test.go` 及纯 ADB/root 用例 |
| `internal/engine` 双开关与死接口 | [engine.go](../../../internal/engine/engine.go) 删除 `Config.ShizukuBackend`/`ShizukuVirtualDisplay`、`StartDisplayHelper`/`RootAvailable`/`KillProcess` 与导出 `SetDeviceReady`；[start.go](../../../internal/engine/start.go)、[app_kill.go](../../../internal/engine/app_kill.go)、[shell.go](../../../internal/engine/shell.go)、[capture.go](../../../internal/engine/capture.go)、[cleanup.go](../../../internal/engine/cleanup.go)、[operations.go](../../../internal/engine/operations.go)、[retirement.go](../../../internal/engine/retirement.go)、[ui_execution.go](../../../internal/engine/ui_execution.go) 按恒真路径简化；`shell(root=true)` 无条件 `409 root_unavailable`；测试夹具迁移到 `SetDeviceGenerationReady(1, nil)` 与 `setDeviceReadyForTest` |
| 6 组并行测试与规范 | [test-engine.ps1](../../../scripts/test-engine.ps1) 前置 `-list '^Test'` 完备性校验并并发执行 G1–G6（单组 20m）；追加 [test-nonengine.ps1](../../../scripts/test-nonengine.ps1) 显式排除引擎包；[AGENTS.md](../../../AGENTS.md) 第 24 条与目录说明、[process.md](../../process.md)、[decisions.md](../../decisions.md) `D43` 同步 |
| 验证 | `linux/arm64` 交叉编译通过；`cmd/...` 与 `internal/android/...` 全量通过；引擎 6 组 G1/G2/G5/G6 通过，3 项迁移回归定向复测通过；验证细节见记录 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 非引擎全量未正式执行 | 按用户当次“只测三个定向用例”的指令，未运行 `scripts/test-nonengine.ps1`；仅 `cmd/...` 与 `internal/android/...` 正式通过。脚本已完成语法检查，留待后续全量验证使用 |
| G3/G4 未复跑全组 | 首轮 6 组运行发现 3 项迁移回归，已定向修复并复测通过；按用户要求未复跑 G3/G4 全组，因此不主张两组组级全绿。剩余失败仅为两项基线既有失败 |
| 追加 `scripts/test-nonengine.ps1` | 提案外由用户本次要求新增，防止后续代理把引擎混入非引擎测试；同步更新 `AGENTS.md` 第 24 条、`process.md` 与 `D43` |
| 普通准入屏障用例的 root 形态 | `TestOrdinaryAdmissionLedgerFailureBlocksWithoutDeviceIOOrClaim` 的 shell 分支由 `Root:true` 改为 `Root:false`：新契约下 root 请求在准入前即被拒绝，不再经过账本不安全屏障；测试继续验证“账本不安全时零设备 IO 的普通准入拒绝” |
| `u2Launcher` 接缝 | 保留 `u2Launcher`/`launcher()` 与 `NewShizuku` 对 `d.u2` 的赋值作为测试/能力边界；ADB 实现 `adbU2Launcher`/`serverProcess` 已删除，生产准备路径直接调用 `startShizukuU2`。不改变对外行为 |
| APK / `mcp-probe.exe` / 实机 | 未重编、未覆盖安装、未执行实机闭环；符合提案 §8.2 与用户调整后的交付范围 |
| `docs/` | 零变更，不触发 AGENTS.md 第 15 条文档审计门禁 |

---

## 附：本提案不改变的事项

- `docs/` 下全部文件保持只读不动（含 `docs/architecture.md` 中的旧说明，由后续专门文档整理会话更新）。
- 对外 HTTP `/api/*`、MCP 13 工具契约、错误码（含 `shell(root=true) -> 409 root_unavailable`）、`contract_version` 与 `release/versions.json` 不变。
- `android-control/` Java/Web 源码与 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1` 不变；本次不重新生成 APK 或 `build/mcp-probe.exe`，不操作实机。
- 不在本提案内修改与 ADB 无关的基线既有缺陷（`TestRecoveryPendingCreateCannotExpireAwayReportedDisplay`、`TestLateUITerminationPreservesUnknownWithoutBudgetRefresh`）。
