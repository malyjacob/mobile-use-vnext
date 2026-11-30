# 提案：抽出 Android 短命令执行边界

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：现有 ADB 后端的有回执短命令。以输入、应用强停为主验收路径，覆盖同一执行入口的现有调用者。
影响范围：`internal/android` 的执行与传输代码及测试，涉及引擎调用的回归验证。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。开工前重新核对 `execution.go`、`device.go`、`foreground.go`、`force_stop.go`、`launch.go` 和 `process.go`。阶段安排见[专题路线图](README.md)。

## 0. 摘要

在 `internal/android` 内为有回执及普通 Android 短命令一并建立一个可替换的 3 方法执行边界（`RunShell` / `VerifyReceiptCapability` & `InvalidateReceiptCapability` / `RunReceipted`）。现有 ADB 实现继续负责协商 `shell_v2`、启动子进程、识别传输错误并产生回执。输入、强停及其他调用方沿用各自的命令构造与结果解释，避免 02 和 04 再次对 `shellWith` 做二次抽象。这个阶段以现有 ADB 后端的行为一致为验收出口。

## 1. 问题

### 1.1 现象与代价

现有输入和强停等 8 处调用都通过 `runShellV2` 发出有回执 Android 命令，同时还有 20+ 处只读/非回执短命令走 `shellWith`/`shellChecked`，两类入口都直接绑定了 ADB 能力状态、CLI 参数和进程启动证据。若仅抽象 `runShellV2` 或直接添加 Shizuku 分支，02（`remoteHashOf`/`stopRemote`）与 04（只读短命令）仍需二次拆分，不同调用者也可能分别处理取消、错误和退出码。

### 1.2 证据链

- `ExecutionIdentity` 先查 ADB 的 `shell_v2` 特性，再读取设备序列和开机 ID。`runShellV2` 对空命令、取消、能力未确认和执行文件解析异常返回未派发。匹配到已启动后的传输异常时返回未知，并使已确认的能力失效。 [execution.go:44](../../../internal/android/execution.go#L44) · [execution.go:124](../../../internal/android/execution.go#L124)
- `runInputModeStarted` 以本地进程 `Start` 为保守边界，在已协商的 shell 路径上区分远端退出与 ADB 传输诊断。stdout、stderr 受现有大小上限限制。 [device.go:285](../../../internal/android/device.go#L285)
- 输入会将已确认的非零退出转换为输入错误。强停保留 `Receipt`、`HasExitCode` 和 `ExitCode`，将设备是否确实停止留给引擎核验。 [foreground.go:194](../../../internal/android/foreground.go#L194) · [force_stop.go:33](../../../internal/android/force_stop.go#L33) · [app_kill.go:101](../../../internal/engine/app_kill.go#L101)
- 全包 grep 核实 `runShellV2` 共服务 8 处有回执调用：`execution.go:101`（读 `ro.serialno`/`boot_id`）、`foreground.go:198`（输入）、`force_stop.go:51`（强停）、`launch.go:82/123/146/214`（启动/聚焦/移除/迁移任务）和 `process.go:441`（`KillProcess`）；另有 20+ 处只读/非回执短命令走 `shellWith`/`shellChecked`（`device.go:399/415`，包括 `Identity`、`LogicalSize`、`ProbeDisplay`、`TaskList`、`PackageIdentity`、`PackageProcesses`、`AppList`、`ForegroundService`、`MediaPlayback`、`remoteHashOf`、`stopRemote` 等）。统一收拢两类短命令可避免 02 和 04 返工。 [device.go:399](../../../internal/android/device.go#L399) · [execution.go:101](../../../internal/android/execution.go#L101) · [launch.go:82](../../../internal/android/launch.go#L82) · [process.go:441](../../../internal/android/process.go#L441)

### 1.3 为什么直觉会出错

子进程启动成功只说明命令可能到过 Android。已确认的远端非零退出只说明命令终止。业务效果仍需调用者根据相应证据判断。仅凭 `err` 是否为空或把所有非零退出归为传输错误，会丢失现有回执区别。

## 2. 目标与非目标

- 用一处极窄的 3 方法内部执行器接口一并承载普通短命令与有回执短命令的执行及 `device.DispatchReceipt`，使 02 和 04 能直接复用而无需二次改造 `shellWith`。
- 保持现有 ADB 输入、强停及其他只读/任务调用者的命令参数、错误分类、超时、派发次数和输出约束。
- 阶段范围限于现有短命令路径（`runShellV2` 与 `shellWith`/`shellChecked`）。截图字节、固定制品传输和长寿命 uiautomator 进程各按后续提案处理。Shizuku 接入、强停 root 门禁和公开契约也各有对应阶段。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 沿用现状 | 在 04 接入 Shizuku 时再改 ADB 绑定 | 当前改动最少，传输重构和新后端验证集中发生 | 无法快速判断回归来自边界迁移还是 Shizuku |
| R2 先抽出有回执的短命令入口 | 用现有 ADB 实现承接入口，保持调用者语义 | 需要核对全部现有调用者，并用原有测试锁住结果 | 若 ADB 特性或设备动作规则混入入口，04 仍需重新拆分 |

选 R2。短命令已经集中经过一个回执入口，适合先把执行事实和 ADB 实现分开。

## 4. 判据

| 证据 | 返回事实 | 调用约束 |
| --- | --- | --- |
| 参数拒绝、上下文已取消、能力未确认，或本地进程启动失败 | `DispatchNotDispatched` | 该动作零次设备派发。保持原错误分类 |
| 现有 ADB 判据确认远端退出，退出码为零或非零 | `DispatchTerminated`，保留退出码 | 输入与强停按各自原逻辑解释退出码 |
| ADB 启动后丢失传输、取消、超时，或缺少可靠退出证据 | `DispatchUnknown` | 一次执行尝试。按现有规则使 ADB 能力失效 |

比较口径包括 `Receipt`、错误码、退出码是否存在、动作参数和派发次数。完成后观察与具体业务结果继续由原调用方判定。身份读取保持原有序列、开机 ID 格式及验证失败处理。

## 5. 算法

1. 调用者完成原有参数校验，构造同一条命令，使用原上下文和超时调用短命令执行器接口：普通短命令走 `RunShell(ctx, timeout, command)`，有回执短命令走 `RunReceipted(ctx, timeout, command)`，身份与能力校验走 `VerifyReceiptCapability(ctx)` / `InvalidateReceiptCapability()`。
2. `adbExecutor` 在 `RunShell` 内完整保留现有 `remoteExitKnown=false` 与 `isADBFailureStderr` 行为；在 `RunReceipted` 内检查 `shell_v2` 能力前置，构造固定序列的 ADB argv，用现有受限输出及等待逻辑启动一次子进程。
3. 由设备传输和退出证据产生回执。遇到已启动后的歧义按基线降为 `DispatchUnknown`，并在需要时调用 `InvalidateReceiptCapability()` 使能力失效。
4. 将结果交还调用者。输入、强停、任务操作、身份读取与所有 `shellWith`/`shellChecked` 调用方各自复用原有结果映射。

边界的输入仅含上下文、命令和现有执行预算。返回复用 `ShellResult`、`device.DispatchReceipt` 和错误。保留现有 deadline 优先级、等待边界及错误码，回执入口自身没有重试。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/android/execution.go` 与同包 ADB 执行代码 | 抽出 3 方法内部执行器接口（`RunShell`、`VerifyReceiptCapability`/`InvalidateReceiptCapability`、`RunReceipted`），由 `adbExecutor` 承接 ADB 特性协商、argv 构造和进程证据。 |
| `internal/android/device.go` | 在 `Device` 组装 `adbExecutor`；`shellWith`/`shellChecked` 委托 `RunShell`，`runShellV2` 委托 `RunReceipted`，复用 `runInputModeStarted` 的边界和输出限制。 |
| `internal/android/foreground.go`、`force_stop.go`、`launch.go`、`process.go` | 经统一执行器接口运行，保留设备动作参数校验、输出消费和回执解释。 |
| `internal/android/*_test.go` | 使用现有 fake ADB 和针对性回归覆盖调用边界。 |

### 6.2 配置与取值

复用当前 `adb.path`、`adb.serial` 及各调用点预算。内部接口随实际调用收敛。04 负责确定 Shizuku 后端的配置及能力通告。

### 6.3 日志与可观测性

复用现有 `android.input.*`、`android.force_stop.*` 及各调用者白名单事件。命令、输入正文、原始 stdout、stderr 和异常字符串始终留在原执行边界内。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 业务派发由引擎授权 | 执行入口在原 Android 适配器内使用，由原有引擎调用链触发。 |
| 每个动作的派发次数由现有语义决定 | 一次命令尝试只启动一次。 |
| STOP 优先撤权和禁止迟到提交 | 取消及未知回执维持基线含义，状态检查仍在引擎内。 |

### 6.5 契约与文档影响

预期为内部重构，公开字段、错误语义和版本维持基线。实现时按真实行为判断正式文档影响。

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
| `TestInputReceiptSeparatesRemoteExitFromTransport`、`TestInputCancellationIsUnknownAndNotRetried` | 区分远端非零退出、传输错误和启动后取消，核对单次动作派发。 |
| `TestInputValidationIsNotDispatchedAndNotRetried`、`TestInputRejectsUnverifiedShellV2BeforeDispatch` | 零设备动作派发。 |
| `TestForceStopPackageNonZeroExitIsCompleted`、`TestForceStopPackageTransportFailureIsUnknown` | 非零远端退出保留退出码，传输失败保持未知，包及用户限定不变。 |
| `TestLaunchAndFocusReceiptsSeparateDispatchFromResult`、`TestRemoveTaskReceipts`、`TestMoveTaskReceipts`、设备身份和精确 PID 信号同类测试 | 共用入口的其余路径保持原有判据。 |
| 反向对照 | 在测试夹具中将启动后的传输失败映射为已终止。至少一个既有回执断言因该改动失败。 |

### 8.2 实机/系统级

区分设备环境按现有 ADB 后端执行实机核验：若在已有 root 测试机上运行，跑一次完整输入与受管强停闭环，强停选择具有现有引擎授权的测试目标，核对任务归属、目标进程与结果事实；若在无 root `OnePlus PKR110` 上运行，由于现行 ADB 后端的 `app.kill` 依赖虚拟屏 root helper 与 `RootAvailable`（`su`），实机覆盖现行 ADB 非 root 路径（`ExecutionIdentity` + 主屏 `input` + `LaunchApp`/`FocusTask`），强停由确定性 Go 单元/引擎集成回归锁住，并在验证记录中明确标明无 root 实机边界。断连、取消和非零远端退出矩阵由可控测试覆盖。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/01-command-execution-boundary.md`。记录提交、基线、命令、测试环境、相关回执和单次派发证据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 阶段依赖 | 独立开工，可与 03 并行。 |
| 验收后端 | 现有 ADB。回执语义和公开契约沿用基线。 |
| 正式发布 | 由 07 集中交付。 |

### 9.2 未决

实现者在开工复核中确定 3 方法执行器接口（`RunShell` / `VerifyReceiptCapability` & `InvalidateReceiptCapability` / `RunReceipted`）的最小文件切分、测试替换入口与实机机型选择（root 机 vs 无 root `OnePlus PKR110` 的非 root 口径），并在阶段验证记录注明最终入口与实机边界。若发现共用调用者的语义必须改变，按专题流程在执行前修订对应判据。

## 10. 实施顺序

1. 核对现有调用者和回执测试，记录可复用的回归入口。
2. 抽出内部执行入口并接回 ADB，按调用路径逐一核对错误、派发次数和预算。
3. 跑受影响的 Android 执行测试及引擎回归，完成反向对照和针对性实机验证。
4. 按专题流程提交、归档，向 02 和 04 交接实际执行入口与已验证判据。
