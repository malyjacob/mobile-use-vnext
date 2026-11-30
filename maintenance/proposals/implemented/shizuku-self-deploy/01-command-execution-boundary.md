# 提案：抽出 Android 短命令执行边界

状态：已实现（实现提交 `ffd0095`，2026-12-01）。
确认：2026-12-01 用户确认按修订稿开工，并调整当次范围——只做定向测试，不执行全量 `go test ./...`；实机探针 APK 用后卸载。
基线提交：`8b46b45c444822c7ce83987865fa72730bcb37cf`（分支 `master`，2026-12-01）。
实现与验证记录：[01-command-execution-boundary.md](../../../verification/shizuku-self-deploy/01-command-execution-boundary.md)。
适用范围：现有 ADB 后端的短命令，包含有回执与普通两类。以输入、应用强停为主验收路径，覆盖同一执行入口的现有调用者。
影响范围：`internal/android` 的执行与传输代码及测试，涉及引擎调用的回归验证。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。开工前重新核对 `execution.go`、`device.go`、`shell.go`、`foreground.go`、`force_stop.go`、`launch.go` 和 `process.go`。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

开工复核：起草基线 `e7fb865` 之后到当前 `HEAD` 只有 `maintenance/` 下的专题文档提交，`internal/android` 无改动，本文引用的函数与行号仍成立；§1.2 的 8 处 `runShellV2` 调用者、`shellWith`/`shellChecked` 调用者与第三条 `runShellScript` 路径已在 `HEAD` 上按文件逐一复核。改前基线测试结果记入阶段验证记录。

## 0. 摘要

在 `internal/android` 内为有回执及普通 Android 短命令一并建立一个可替换的执行边界：一个内部接口、4 个方法（`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`）。现有 ADB 实现（`adbExecutor`）继续负责协商 `shell_v2`、构造 argv、启动子进程、识别传输错误并产生回执。输入、强停及其他调用方沿用各自的命令构造与结果解释，避免 02 和 04 再次对 `shellWith` 做二次抽象。这个阶段以现有 ADB 后端的行为一致为验收出口。

## 1. 问题

### 1.1 现象与代价

现有短命令分成三类，都绑定 ADB 能力状态、CLI 参数和进程启动证据：8 处有回执调用走 `runShellV2`；20 余处只读/非回执调用走 `shellWith`/`shellChecked`；受管 shell 的 10 处脚本调用走 `runShellScript`（带 stdin，`shell.go:74`）。若仅抽象 `runShellV2` 或直接添加 Shizuku 分支，02（`remoteHashOf`/`stopRemote`）与 04（只读短命令）仍需二次拆分，不同调用者也可能分别处理取消、错误和退出码。本阶段收拢前两类；第三类需要 stdin 与长生命周期语义，留给 06。

### 1.2 证据链

- `ExecutionIdentity` 先查 ADB 的 `shell_v2` 特性，再读取设备序列和开机 ID。`runShellV2` 对空命令、**派发前**取消、能力未确认和执行文件解析异常返回未派发；匹配到已启动后的传输异常或取消返回未知，并使已确认的能力失效。 [execution.go:44](../../../../internal/android/execution.go#L44) · [execution.go:124](../../../../internal/android/execution.go#L124)
- `runInputModeStarted` 以本地进程 `Start` 为保守边界，在已协商的 shell 路径上区分远端退出与 ADB 传输诊断。`Start` 之前的 `contextError` 是“包装层检查通过、启动前取消”仍归未派发的唯一保证。stdout、stderr 受现有大小上限限制。 [device.go:285](../../../../internal/android/device.go#L285)
- 输入会将已确认的非零退出转换为输入错误。强停保留 `Receipt`、`HasExitCode` 和 `ExitCode`，将设备是否确实停止留给引擎核验。 [foreground.go:194](../../../../internal/android/foreground.go#L194) · [force_stop.go:33](../../../../internal/android/force_stop.go#L33) · [app_kill.go:101](../../../../internal/engine/app_kill.go#L101)
- 全包 grep 核实 `runShellV2` 共服务 8 处有回执调用：`execution.go:101`（读 `ro.serialno`/`boot_id`）、`foreground.go:198`（输入）、`force_stop.go:51`（强停）、`launch.go:82/123/146/214`（启动/聚焦/移除/迁移任务）和 `process.go:441`（`KillProcess`）；20 余处只读/非回执短命令走 `shellWith`/`shellChecked`（`device.go:399/415`，包括 `Identity`、`LogicalSize`、`ProbeDisplay`、`TaskList`、`PackageIdentity`、`PackageProcesses`、`AppList`、`ForegroundService`、`MediaPlayback`、`remoteHashOf`、`stopRemote` 等）。另一条独立路径是 `runShellScript`：直接把脚本交给 `adb shell "sh -c '…'"` 并可能带 stdin，共 10 处调用（`shell.go:100/136/143/177/229/295/303/363/391/406`，含受管 shell 与 `RootAvailable`），既不过 `shellWith` 也不过 `runShellV2`。 [device.go:399](../../../../internal/android/device.go#L399) · [execution.go:101](../../../../internal/android/execution.go#L101) · [launch.go:82](../../../../internal/android/launch.go#L82) · [process.go:441](../../../../internal/android/process.go#L441) · [shell.go:74](../../../../internal/android/shell.go#L74)

### 1.3 为什么直觉会出错

子进程启动成功只说明命令可能到过 Android。已确认的远端非零退出只说明命令终止。业务效果仍需调用者根据相应证据判断。仅凭 `err` 是否为空或把所有非零退出归为传输错误，会丢失现有回执区别。

## 2. 目标与非目标

- 用一处极窄的内部执行器接口（一个接口、4 个方法：`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`）一并承载普通短命令与有回执短命令的执行及 `device.DispatchReceipt`，使 02 和 04 能直接复用而无需二次改造 `shellWith`。
- 保持现有 ADB 输入、强停及其他只读/任务调用者的命令参数、错误分类、超时、派发次数和输出约束。
- 阶段范围限于现有短命令路径中的 `runShellV2` 与 `shellWith`/`shellChecked`。`runShellScript`（`shell.go:74`，带 stdin 的受管 shell 与 `RootAvailable`）是独立的第三条路径，接口不承载 stdin，留给 06 按其取消、超时与收尾需求扩展。截图字节、固定制品传输和长寿命 uiautomator 进程各按后续提案处理；`ReadManagedShellOutput` 的 `exec-out` 与 `CaptureImage` 同样不在本阶段范围。Shizuku 接入、强停 root 门禁和公开契约也各有对应阶段。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 沿用现状 | 在 04 接入 Shizuku 时再改 ADB 绑定 | 当前改动最少，传输重构和新后端验证集中发生 | 无法快速判断回归来自边界迁移还是 Shizuku |
| R2 先抽出短命令执行入口 | 用现有 ADB 实现承接有回执与普通两类入口，保持调用者语义 | 需要核对全部现有调用者，并用原有测试锁住结果 | 若 ADB 特性或设备动作规则混入入口，04 仍需重新拆分 |

选 R2。短命令已经集中经过一个回执入口，适合先把执行事实和 ADB 实现分开；同时抽出普通短命令入口，是因为 04 只需换后端实现，不必再拆 `shellWith`。

## 4. 判据

| 证据 | 返回事实 | 调用约束 |
| --- | --- | --- |
| 参数拒绝、**派发前**上下文已取消、能力未确认，或本地进程启动失败 | `DispatchNotDispatched` | 该动作零次设备派发，不失效能力。保持原错误分类 |
| 现有 ADB 判据确认远端退出，退出码为零或非零 | `DispatchTerminated`，保留退出码 | 输入与强停按各自原逻辑解释退出码 |
| ADB 启动后丢失传输、**已启动后**取消或超时，或缺少可靠退出证据 | `DispatchUnknown` | 一次执行尝试。按现有规则使 ADB 能力失效 |

比较口径包括 `Receipt`、错误码、退出码是否存在、动作参数和派发次数。完成后观察与具体业务结果继续由原调用方判定。身份读取保持原有序列、开机 ID 格式及验证失败处理。这些判据与基线相同，不新增重验或更严格的门禁：改动只搬移执行位置，不改变任何调用约束，所以对现有重验顺序与公开契约是等价关系。

## 5. 算法

1. 调用者完成原有参数校验，构造同一条命令，使用原上下文和超时调用执行器：普通短命令走 `RunShell(ctx, timeout, command)`，有回执短命令走 `RunReceipted(ctx, timeout, command)`，身份与能力校验走 `VerifyReceiptCapability(ctx)` / `InvalidateReceiptCapability()`。
2. `adbExecutor` 逐方法保留基线的检查顺序，不合并、不重排：

| 方法 | 检查顺序（命中即返回，后续步骤不执行） |
| --- | --- |
| `RunShell` | 空命令 `CodeInvalidArgs` → `exePath` 解析 `CodeAvailability` → `d.run`→`runInput`→`runInputMode(..., remoteExitKnown=false)`：层内 `contextError` → `timeout<=0` 回落 `d.timeout` → 仅在 `ctx` 无 deadline 时加 deadline → `Start` 失败先看 `ctx.Err()` → `Wait` 后先看 `ctx.Err()` → `Wait` 返回非 `ExitError` 走 `execFailure`（`CodeAvailability`） → 仅 code 1/2 + 空 stdout + `isADBFailureStderr` 判 `CodeTransport` |
| `RunReceipted` | 空命令 `NotDispatched`+`CodeInvalidArgs` → `contextError` `NotDispatched`+`CodeCancelled`（不失效）→ `shell_v2` 未确认 `NotDispatched`+`CodeAvailability` → `exePath` `NotDispatched`+`CodeAvailability` → 一次 `runInputModeStarted(..., remoteExitKnown=true)`：`Start` 前失败 `NotDispatched` 保留原错误码；已启动后任何失败（传输、取消、超时、等待失败）失效能力 + `Unknown`；完成即 `Terminated`（非零退出同样 `Terminated`） |
| `VerifyReceiptCapability` | `adb features` 只接受完整 `shell_v2` token（逗号或逐行）；成功置为已确认（`RunReceipted` 以此门为前置）；失败时自身清能力，返回原错误或基线合成的 `CodeAvailability` |
| `InvalidateReceiptCapability` | 幂等清能力，无 I/O、无返回值 |

`timeout` 的优先级不变：`timeout<=0` 回落到 `d.timeout`；`ctx` 已有 deadline 时 `timeout` 不生效（`foreground.go:83` 的 `d.timeout*2` 依赖这一点）。`Start` 之前的层内 `contextError` 保留为“包装层检查通过、启动前取消”的唯一保证。
3. 能力失效只有一个归属，幂等：`RunReceipted` 对“已启动后的任何失败”失效；`VerifyReceiptCapability` 的 `adb features` 失败（含它在派发前就被取消）按基线自清；`ExecutionIdentity`/`readExecutionToken` 对“身份回执分支异常、token 或 `boot_id` 格式错”失效；`RunReceipted` 与身份调用者的派发前取消不失效。
4. 将结果交还调用者。输入、强停、任务操作、身份读取与所有 `shellWith`/`shellChecked` 调用方各自复用原有结果映射；`Device` 的同名方法只保留 nil 检查与纯透传，能力门放在 `adbExecutor` 内，这样 04 的第二实现不被 ADB 能力状态挡住。

边界的输入仅含上下文、命令和现有执行预算，签名固定为：

```text
RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error)
RunReceipted(ctx context.Context, timeout time.Duration, command string) (ShellResult, device.DispatchReceipt, error)
VerifyReceiptCapability(ctx context.Context) error
InvalidateReceiptCapability()
```

返回复用 `ShellResult`、`device.DispatchReceipt` 和错误。保留现有 deadline 优先级、等待边界及错误码，回执入口自身没有重试。接口不含 stdin、长生命周期进程或截图字节——那些属于 02、05、06。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/android/executor.go`（新建） | 定义内部接口 `shortCommandExecutor`（`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`，签名见 §5）与它的 ADB 实现 `adbExecutor`。承接 `shell_v2` 能力状态与协商、固定 argv 构造（`-s <serial> shell <command>`）、一次子进程启动、传输诊断识别与能力失效；**调用**（不移动）`device.go` 的 `runInputModeStarted`，受限输出与等待边界仍由它实现。 |
| `internal/android/device.go` | `Device` 新增 `exec shortCommandExecutor` 字段，在 `New` 中组装 `adbExecutor`；`shellWith`/`shellChecked` 保留 nil 检查后委托 `RunShell`，`runShellV2` 保留 nil 检查后委托 `RunReceipted`。能力门（判断点）搬进 `adbExecutor`，能力值仍由 `Device` 既有的 `setShellV2`/`shellV2Confirmed` 存取，既有测试夹具不改。`runInputModeStarted` 原地保留。 |
| `internal/android/execution.go` | `setShellV2`/`shellV2Confirmed`/`verifyShellV2` 保留为 ADB 能力存储与被 `adbExecutor` 使用的实现；`ExecutionIdentity`/`readExecutionToken` 改为经 `VerifyReceiptCapability`/`InvalidateReceiptCapability` 走同一接口。 |
| `internal/android/foreground.go`、`force_stop.go`、`launch.go`、`process.go` | 行为与签名不变：仍经 `runShellV2`/`shellWith` 到达统一执行入口，保留设备动作参数校验、输出消费和回执解释。 |
| `internal/android/executor_test.go`（新建）、现有 `*_test.go` | 用可替换的 fake 执行器锁住路由与透传；在 `fake_test.go` 增加 `features-exit`、`features-transport` 两条 `features` transcript；保留现有 fake ADB 回执断言。 |
| `internal/android/live_device_test.go`（新建） | 由 `MOBILE_USE_LIVE_ADB_SERIAL`（必填）与 `MOBILE_USE_LIVE_ADB_PATH`（可选）门控的实机用例，未设置时 `t.Skip`；只打印受控事实。 |

### 6.2 配置与取值

复用当前 `adb.path`、`adb.serial` 及各调用点预算。接口形状与签名在 §5 已固定，本阶段不再“随实际调用收敛”；02 与 04 按该签名依赖。04 负责确定 Shizuku 后端的配置、能力通告与输出上限表达。

### 6.3 日志与可观测性

复用现有 `android.input.*`、`android.force_stop.*` 及各调用者白名单事件。命令、输入正文、原始 stdout、stderr 和异常字符串始终留在原执行边界内。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 业务派发由引擎授权 | 执行入口在原 Android 适配器内使用，由原有引擎调用链触发。实机用例只直连适配器做边界核验，不建立第二条执行权威、不写账本、不改变引擎的会话与授权判定。 |
| 每个动作的派发次数由现有语义决定 | 一次命令尝试只启动一次。 |
| STOP 优先撤权和禁止迟到提交 | 取消及未知回执维持基线含义，状态检查仍在引擎内。 |

### 6.5 契约与文档影响

预期为内部重构，公开字段、错误语义和版本维持基线。`docs/` 现有描述（架构里“`internal/android` 只执行有界设备 I/O 并返回受控事实”）仍成立，本阶段计划不改 `docs/`；实现中若确实改变 `docs/` 已描述的行为，则同步修订并按仓库约束补独立只读文档审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

阶段结束后，04 可以用同一份回执判据验证另一条执行通道，而输入与强停维持当前行为。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| ADB 通道丢失后设备可能仍执行命令 | 当前回执会保留未知事实。 |
| 新设备权限不足或缺少 `shell_v2` | 本阶段使用现有 ADB 能力和权限，04、06 分别处理新后端与特权门禁。 |

### 7.3 成本

每条动作沿用原来的进程启动次数与设备往返。新增成本主要是边界整理和回归验证。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `TestInputReceiptSeparatesRemoteExitFromTransport`、`TestInputCancellationIsUnknownAndNotRetried` | 区分远端非零退出、已启动后传输错误与已启动后取消，核对单次动作派发。 |
| `TestInputValidationIsNotDispatchedAndNotRetried`、`TestInputRejectsUnverifiedShellV2BeforeDispatch` | 零设备动作派发。 |
| `TestPreDispatchCancelIsNotDispatched`（新增） | `Tap`/`ForceStopPackage` 传入已取消的 `ctx`：回执 `NotDispatched`、`CodeCancelled`、adb 调用计数为零、能力未失效。覆盖阶段出口要求的“派发前取消”。 |
| `TestForceStopPackageNonZeroExitIsCompleted`、`TestForceStopPackageTransportFailureIsUnknown` | 非零远端退出保留退出码，传输失败保持未知，包及用户限定不变。 |
| `TestLaunchAndFocusReceiptsSeparateDispatchFromResult`、`TestRemoveTaskReceipts`、`TestMoveTaskReceipts`、`TestExecutionIdentity*`、`TestKillProcess*` | 共用入口的其余路径保持原有判据。`RemoveTask`/`MoveTask`/`LaunchApp`/`KillProcess` 的既有重映射不变：已派发但退出码非零或无可靠退出证据时报 `Unknown`，零退出的成功路径仍是 `Terminated`。 |
| `TestShellPassesOneCommandArgument`、`TestShellReportsExitCode`、`TestShellTimeoutIsControlled`、`TestShellMissingADBIsControlled`、`TestInputArgvOnTheWire`、`TestSwipeDurationBounds` | 委托后单命令 argv、退出码、超时分类与 `CodeAvailability` 分类不变。受管 shell 用例（`shell_test.go`）不在本阶段判据内。 |
| `TestExecutorRoutesEveryShortCommand`（新增） | 换成记录型 fake 执行器后，按调用者核对次数与命令文本，不新增重试：`ExecutionIdentity` = 1 次 `VerifyReceiptCapability` + 2 次 `RunReceipted`；`Identity` = 5 次 `RunShell`（3 次 `getprop` + `wm size` + `wm density`）；`TaskList`/`ProbeDisplay(0)`/`remoteHash` = 1/2/1 次 `RunShell`；`Tap`/`LongPress`/`Swipe`/`Key`/`ForceStopPackage`/`LaunchApp`/`FocusTask`/`RemoveTask`/`MoveTask` 各 1 次 `RunReceipted`；`KillProcess` = 至少 2 次复核 `RunShell` 后 1 次 `RunReceipted`。同时核对传入的 timeout 等于各调用点预算、fake 返回的回执/退出码/错误码经调用者映射后的最终结果与基线一致。 |
| `TestExecutorCapabilityGateAndInvalidation`（新增，fake 执行器） | fake 的 `VerifyReceiptCapability` 失败时 `ExecutionIdentity` 返回原错误且零次身份命令。调用者自有失效分两类：①回执/退出码合并分支（`readExecutionToken` 在 `receipt != terminated || ExitCode != 0` 的同一分支失效；ADB 执行器不会返回“nil 错误 + 非 terminated”，此子情形用越界 fake 回执作第二后端的形状守卫）；②token 与 `boot_id` 格式分支。两类各触发一次 `InvalidateReceiptCapability`；`RunReceipted` 与身份调用者的派发前取消不触发。 |
| `TestExecutorStartedFailureInvalidatesCapability`（新增，真实 stub） | 该组必须走真实 `adbExecutor`，不能用 fake 代替。**每个分支在触发失败前先用 `setShellV2(true)` 置为已确认**（`New` 起手就是 false，不先置 true 的 `==false` 断言无法证明自清），再触发失败并断言 `shellV2Confirmed()==false`：`input-transport`/`hang` 覆盖已启动后传输失败与取消，回执为 `Unknown`；`VerifyReceiptCapability` 的四个自清分支分别取证——`features-missing`/`features-partial`（no-token）、新增 `features-exit`（非零退出）、新增 `features-transport`（运行错误，走 `CodeTransport`）、`adb.path` 为不存在裸可执行名的 `Device`（`exePath`）。每个分支都断言 `shellV2Confirmed()==false`，不只看错误码。 |
| 反向对照 | 在 `adbExecutor.RunReceipted` 的“已启动后传输失败”分支临时改返回 `DispatchTerminated` 并丢弃传输错误。`TestInputReceiptSeparatesRemoteExitFromTransport/transport` 与 `TestForceStopPackageTransportFailureIsUnknown` 至少一条转红；复原后全绿。记录两次命令与结果。 |

### 8.2 实机/系统级

实机按现有 ADB 后端执行，目标机是已接入的无 root `OnePlus PKR110`（Android 16 / API 36，ADB shell UID 2000）。选择方式仍是 `adb devices -l` 里按 `model:PKR110` 选中唯一在线目标；串号与 `boot_id` 原值只留在本地环境，按仓库约束不入库。实机入口是 `TestLiveADBReceiptBoundary`，仅在 `MOBILE_USE_LIVE_ADB_SERIAL` 设置时运行，未设置时 `t.Skip`，所以常规 `go test ./...` 不接触硬件。

准备与顺序：

1. 用 `./scripts/build-probe.ps1` 生成受控探针 APK（`android-control/build-probe/probe.apk` 不入库，按需构建），记录产物 SHA-256 与包名 `com.mobileuse.probe`，再 `adb install -r` 安装；执行前手机解锁并亮屏。
2. 复核通道：只读记录 `adb features` 输出里存在完整 `shell_v2` token；随后 `ExecutionIdentity` 成功。回执事实由测试内的记录型包装器观察 **真实 `adbExecutor`**：`VerifyReceiptCapability` 1 次，身份命令 2 次且均为 `terminated`、退出码为零。包装器只记录调用次数与回执，不替换执行。
3. `LaunchApp(0, "com.mobileuse.probe/.ProbeActivity")` 后，用 `TaskSnapshot` 判断任务：必须 `Complete=true` 且出现该包在显示 0 上的任务才算通过；回执必须是 `terminated`。`LaunchAccepted` 或 `LaunchUnknown` 都可接受，因为 `am start -W` 的 `Status:` 文本在 ROM 间不同。
4. `FocusTask` 对该任务 ID 返回 `terminated` 且无错误。
5. 主屏 `Tap`：坐标按 `LogicalSize` 读到的有效尺寸与探针页面布局取点（内容区下沿再上移一个安全边距，落在页面末尾空白区，避开“开始后台播放”等按钮），把实际坐标写进验证记录。回执必须 `terminated`；适配器把确认的非零退出转成 `CodeExitCode`，所以 `err == nil` 即证明零退出。重试与否没有真机计数通道，由单元 call-count 用例证明。
6. `RemoveTask` 必须返回 `terminated` 且随后的 `TaskSnapshot`（`Complete=true`）中该任务不再出现。若 `am stack remove` 被系统拒绝（`Unknown`+`CodeExitCode`）或任务仍在，按未通过记录，但继续执行步骤 7。
7. `ForceStopPackage("com.mobileuse.probe", 0)` 返回 `terminated` 且 `HasExitCode=true`，记录实际退出码；非零退出只证明命令终止，不写成“已强停”。`am force-stop` 本身不需要 root，shell 持有 `FORCE_STOP_PACKAGES`；设备是否真的停止由 06 的引擎核验负责。引擎里 `app.kill` 的 root 门（`RootAvailable`）与虚拟屏 root helper 不在本阶段改动范围。
8. 收尾：全部判据执行后，无论前面哪一步失败，都执行 `adb uninstall com.mobileuse.probe`，不留探针与后台任务。

允许的实机差异：`am start -W` 的 `Status:` 文本、系统接受新任务的方式、点击点的实际落点，以及 `am force-stop` 的退出码。判据以回执字段与 `TaskSnapshot` 为准，不以 UI 变化为准；`am stack remove` 必须以零退出且任务消失为准，属于通过判据而非允许差异。若 `LaunchApp` 在显示 0 上被系统拒绝，按 `LaunchRejected` 如实记录，并改为在系统已存在的可交互界面上完成主屏 `input`，验证记录写明替换与理由。

精确 PID 信号（`KillProcess`）与受管强停链路在无 root 机上不覆盖：前者需要 `su`，后者依赖虚拟屏 root helper 与引擎门禁。这两条由既有 stub 单元与引擎回归锁住，06 在其通道上处理；若当次另有 root 测试机接入，可按完整闭环补跑，并与无 root 结果分开记录。断连、取消和非零远端退出矩阵由可控测试覆盖。实机与全量测试由主 agent 亲自执行。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/01-command-execution-boundary.md`。记录提交、基线、命令、测试环境、相关回执和单次派发证据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 阶段依赖 | 独立开工，可与 03 并行。 |
| 验收后端 | 现有 ADB。回执语义和公开契约沿用基线。 |
| 正式发布 | 由 07 集中交付。 |
| 接口形状 | 一个内部接口、4 个方法，签名固定见 §5：`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`。能力校验独立成方法，因为 `ExecutionIdentity` 要求“先验能力、再读身份”的顺序，折叠进 `RunReceipted` 会让 04 的 Shizuku 后端无法表达该顺序。 |
| 实现挂载点 | `adbExecutor` 放在新建的 `internal/android/executor.go`；`Device` 持 `shortCommandExecutor` 字段并在 `New` 中组装。能力判断搬进 `adbExecutor`，能力值仍由 `Device` 的 `setShellV2`/`shellV2Confirmed` 存取；`runInputModeStarted` 原地保留、被调用而不移动。 |
| 检查顺序 | 逐方法保留基线顺序（§5 表格），不合并、不重排；`timeout` 仅在 `ctx` 无 deadline 时生效。 |
| 能力失效归属 | `RunReceipted` 对已启动后的任何失败（传输、取消、超时、等待失败）失效；`VerifyReceiptCapability` 的 `adb features` 失败（含它在派发前就被取消）按基线自清；身份命令（`ExecutionIdentity`/`readExecutionToken` 发出的两个 `RunReceipted`）只对身份回执分支异常、token 或 `boot_id` 格式错失效；`RunReceipted` 与身份命令的派发前取消不失效。完整判据见 §5 第 3 步。 |
| 调用者改动 | 调用者签名与命令构造不动，只经 `Device` 的既有方法到达统一入口；`d.run` 直连的 `get-state`、`exec-out`、`push`，以及 `runShellScript` 与截图字节都不在本阶段范围。 |
| 实机口径 | 已接入的无 root `OnePlus PKR110`，按 `model:PKR110` 选中唯一在线目标（串号不入库）；安装脚本生成的探针 APK，完成身份、主屏启动/聚焦/点击/移除任务与适配器级强停，收尾卸载。`KillProcess` 与受管强停链路不在无 root 机覆盖。 |
| 实机探针形式 | 提交 env 门控的 Go 测试 `internal/android/live_device_test.go`，默认 `t.Skip`，可复跑；用包内记录型包装器观察真实 `adbExecutor` 的回执，不替换执行。不新增脚本类型，不改 `scripts/`。 |
| 反向对照 | 在 `adbExecutor.RunReceipted` 的已启动传输失败分支临时改为 `terminated`，至少一条既有回执断言转红，随后复原并复跑全绿。 |
| 文档影响 | 预期不改 `docs/`；若实现中确实改了 `docs/` 描述的行为，按仓库约束补独立只读文档审计。 |

### 9.2 未决

- 04 是否把 `shortCommandExecutor` 直接作为 Shizuku 后端的挂载点、以及该后端如何表达 `RunShell` 的输出上限与超时预算，由 04 在自身开工审阅中确认；本阶段只保证接口可被第二个实现替换，不预设其配置。
- 02 需要的固定制品校验/传输与 uiautomator 生命周期放在哪一层，由 02 在自身开工审阅中确认；本阶段不抽象 `d.run` 直连路径（`exec-out`、`push`、`get-state`）。
- `runShellScript`（带 stdin 的受管 shell）留给 06：06 在开工审阅中确定是扩展本接口还是另立一条受管 shell 边界，并负责其取消、超时与收尾判据；本阶段不改该路径。
- 若实现中发现某个共用调用者的语义必须改变，由实现者在实现前按专题流程修订对应判据，并标明影响到的阶段。

## 10. 实施顺序

1. 核对现有调用者、回执测试与改前基线：记录 `HEAD`、基线测试命令与结果、8 处回执调用者、`shellWith`/`shellChecked` 调用者与 10 处 `runShellScript` 的清单，作为逐项对照表写进验证记录。
2. 新建 `executor.go`：定义接口（签名见 §5）与 `adbExecutor`，把能力协商与判断、argv 构造、一次启动、传输诊断与能力失效搬进去，逐字保留现有检查顺序与错误码。
3. 改接 `Device`：新增 `exec` 字段并在 `New` 组装；`shellWith`/`shellChecked` 委托 `RunShell`，`runShellV2` 委托 `RunReceipted`，`ExecutionIdentity`/`readExecutionToken` 走 `VerifyReceiptCapability`/`InvalidateReceiptCapability`；调用者签名不变，能力值仍存于 `Device`。
4. 加 §8.1 的四组新用例（派发前取消、路由与次数、能力门与失效归属、已启动失败失效），跑 `go test ./internal/android -count=1` 与 `go test ./internal/engine -count=1`，逐调用者核对回执、错误码、退出码与派发次数。
5. 反向对照：临时改坏已启动传输失败分支，确认既有回执断言转红，复原后复跑全绿，把两次命令与结果写进验证记录。
6. 实机闭环：先跑 `./scripts/build-probe.ps1` 生成探针 APK 并记录产物哈希，安装后按 §8.2 顺序执行，最后无论结果如何都卸载探针；记录真实结果与允许差异。由主 agent 亲自执行。
7. 全量 `go test ./...` 由主 agent 单次执行（引擎部分最慢，超时 15 分钟）；随后提交实现，归档提案并补 §11，向 02、04、06 交接实际执行入口、接口签名与已验证判据。

---

## 11. 实现结果（归档时补写）

实现提交为 `ffd0095`（`refactor(android): 抽出短命令执行边界（契约 37 不变）`）。定向测试、反向对照与无 root 真机闭环见
[实现与验证记录](../../../verification/shizuku-self-deploy/01-command-execution-boundary.md)。

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| 内部执行器接口 4 方法（`RunShell`、`VerifyReceiptCapability`、`InvalidateReceiptCapability`、`RunReceipted`）与 ADB 实现 | `internal/android/executor.go` |
| 能力协商与判断、argv 构造、一次启动、传输诊断与能力失效搬入执行器 | `internal/android/executor.go`；`runInputModeStarted` 保留在 `internal/android/device.go`，只被调用 |
| `Device` 组装执行器，`shellWith`/`shellChecked`/`runShellV2` 委托 | `internal/android/device.go`、`internal/android/execution.go` |
| 身份与能力校验经同一接口，失效归属按 §5 第 3 步 | `internal/android/execution.go` |
| 调用者签名、命令构造、超时预算与结果映射不变 | `internal/android/foreground.go`、`force_stop.go`、`launch.go`、`process.go`（未改） |
| 路由与次数、能力门与失效归属、已启动失败失效、派发前取消四组用例 | `internal/android/executor_test.go` |
| `features-exit`、`features-transport` 两条 transcript 与四条 verify 自清分支取证 | `internal/android/fake_test.go`、`internal/android/executor_test.go` |
| env 门控的真机闭环入口（默认跳过） | `internal/android/live_device_test.go` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 全量 `go test ./...` | 用户明确调整当次范围，只执行定向测试：`go test ./internal/android` 全包与引擎相关子集；偏离已写入实现提交说明。 |
| 反向对照的落点 | 按提案改坏 `RunReceipted` 的已启动传输失败分支；4 条既有/新增断言转红，复原后全包全绿，两次命令与结果记入验证记录。 |
| 实机任务移除的收敛 | 该 ROM 异步完成任务移除，首次立即复读仍能看到任务；用例改为 3 秒内有界轮询（实测 770ms），判据仍是任务列表不再出现。 |
| `KillProcess` 与受管强停的实机覆盖 | 按提案非目标未在无 root 机执行（需 `su` 与虚拟屏 root helper）；由 stub 单元与引擎子集回归覆盖，留 06 处理。 |
| `runShellScript`（带 stdin 的受管 shell） | 按提案未改，留给 06 决定扩展本接口还是另立边界。 |

---

## 附：本提案不改变的事项

- `/api/*` 字段、错误码语义、`contract_version` 与发行号；不改 `release/versions.json`，也不改 Android `versionCode`。
- 引擎的会话、租约、O/P 接纳与关闭、输入授权、STOP 与收尾归属；适配器仍是唯一执行者，引擎仍是唯一授权者。
- 各调用者的命令构造、超时预算、重试策略与结果映射（含 `RemoveTask`/`MoveTask`/`LaunchApp`/`KillProcess` 把已确认但无法证实的边界报为 `Unknown` 的分支）。
- `runShellScript` 的受管 shell 路径、`ReadManagedShellOutput` 的 `exec-out`、`CaptureImage` 截图字节、u2 RPC 与固定制品传输。
- 现有日志白名单事件与字段：不新增命令、正文、stdout/stderr 或异常字符串的落盘。
- `docs/` 与 `scripts/`；新增的只有本阶段测试与 `executor.go`。
