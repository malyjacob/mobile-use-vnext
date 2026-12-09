# 提案：将 UI 派发账本收敛为会话级锚点并经 `IBinder.shellCommand` 直调系统输入服务

状态：已实现（实现提交 `61191b2615888effe722956686c21dffebe3ca00`，`2026-12-09`）。
基线提交：`bf426f069b106f88dd4b61f252b4dbb08076df77`（分支 `master`，`2026-12-09`）。
适用范围：全部经由引擎 UI 执行窗口派发输入的路径（`act` 的 `tap`/`long_press`/`swipe`/`scroll`/`key` 及复合 `text` 内的聚焦/写入/提交、`app.open` 的聚焦/启动），以及全部经由 Shizuku 桥执行 `/system/bin/input` 命令的输入派发；不改变外层 HTTP/MCP 请求响应契约、14 工具目录与账本格式版本 v5。
影响范围：`release/versions.json` 及版本生成脚本产物、`internal/engine/{engine.go,control.go,ui_execution.go,ui_execution_test.go}`、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuServiceRules.java,ShizukuBinderInputRunner.java,ShizukuUserService.java}`、`android-control/app/src/test/java/com/mobileuse/vnext/shizuku/{ShizukuRulesTest.java,ShizukuBinderInputRunnerTest.java}`、`android-control/test.ps1`、`docs/{architecture.md,release.md,interface.md,control-protocol.md,runbook.md,benchmark.md}`、`README.md`、`maintenance/verification/` 与发布产物。
契约（`/api/*` 字段与 `contract_version`）：不改变。不新增或删除 `/api/*` 请求/响应字段、错误码、`error.details` 键、14 工具目录或账本 v5 结构；共同 `contract_version` 维持 `47`；发版时按 [单一版本源](../../../release/versions.json) 同步递增 `release_version`（`0.61.0 → 0.62.0`）与 `android_version_code`（`63 → 64`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/engine/{engine.go,control.go,ui_execution.go,ui_execution_test.go}`、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuServiceRules.java,ShizukuUserService.java}`、`docs/architecture.md`）。

---

## 0. 摘要

当前每次普通 UI 输入派发在引擎与 Android 底座上承受两项固定开销：（1）**C 层账本双写**：每个 UI 子步骤在派发前同步 `persistSync` 写 `may_dispatch`、派发后同步 `persistSync` 写 `terminated`/`not_dispatched`，每次 `atomicReplace` 执行文件与目录两次 `fsync`（单次普通 `act` 4 次 `fsync`，复合 `act(text)` 最多 12 次 `fsync`），且派发后落盘阻塞在 `SettleAnchor` 之前；（2）**D 层子进程拉起**：`ShizukuUserService` 对全部 `input -d <display_id> tap|swipe|keyevent|keycombination` 逐次 `fork/exec /system/bin/input`（实际为 `#!/system/bin/sh` 再执行 `cmd input "$@"`），在 Android 16 真机实测仅单次点击/按键派发就耗去 `36.6–43.6 ms`。

本提案选定 **C2（会话级 UI 账本锚点）+ D1（`ShizukuUserService` 内直调 `IBinder.shellCommand("input")`）**：（1）同一活动会话仅首次 UI 派发前同步落盘一次 `may_dispatch` 锚点，活跃期内后续正常 UI 动作热路径 `0` 次同步 `fsync`，会话结束/STOP/退休/优雅退出或 `unknown` 回执时同步落盘精确终态与复核义务，保持账本 v5 不变；（2）仿照既有 `BinderDumpSpec` / `tryRunBinderDump` 风格，在 `ShizukuServiceRules` 与 `ShizukuUserService` 新增对偶的 `BinderInputSpec` / `resolveBinderInputSpec` / `BINDER_INPUT_POOL` / `tryRunBinderInput` / `BinderInputTask`，直调 `"input"` 系统服务的 `IBinder.shellCommand`，将单次 `tap`/`key` 派发从 `36.6–43.6 ms` 压至 `2.5–3.3 ms`，并严格仅在尚未进入远程调用前失败时回退 `/system/bin/input`。本提案**明确不包含**批量动作协议、重验策略或 `settle` 收敛参数调整。

---

## 1. 问题

### 1.1 现象与代价

2026-12-09 在真机 Redmi `24117RK2CC`（Android 16 / SDK 36，UFS 4.0，已装 `0.61.0` / 契约 `47`，虚拟屏）上针对 C 层与 D 层做分段摸底，实测结果如下：

1. **C 层：每次 `atomicReplace` 在 `/data/local/tmp`（4 KiB JSON，30 次采样）**
   - 单次 `atomicReplace`：`min=1.68 ms`、`p50=2.52 ms`、`avg=2.79 ms`、`p90=3.33 ms`、`max=11.39 ms`；其中 `file_fsync` `p50=0.26 ms / max=9.57 ms`、`dir_fsync` `p50=1.71 ms / max=2.98 ms`。
   - 单次普通 `act` 同步执行 2 次 `atomicReplace`（4 次 `fsync`），稳态耗时 `~5.0–5.6 ms`、闪存争用尖刺可达 `~15–22 ms`；复合 `act(text)`（focus + write + submit 最多 3 段 = 6 次 `atomicReplace` / 12 次 `fsync`）稳态耗时 `~15–17 ms` 且存在写放大与长尾抖动；同时派发后那一次 `persistSync` 直接卡在 `SettleAnchor = time.Now()` 之前，推迟了收敛首帧基准锚点。
2. **D 层：虚拟屏前景打开 `com.android.settings`（UID 2000，同机实测）**
   - 手机上的 `/system/bin/input` 实为 2 行脚本 `#!/system/bin/sh` + `cmd input "$@"`，每次输入均触发两次进程拉起（`sh` + `cmd`）与管道建立。
   - 现行 `ProcessBuilder("/system/bin/input")`：`tap`（10 次）`p50=36.62 ms`（`p90=46.16 ms`），`keyevent`（10 次）`p50=43.64 ms`（`p90=54.07 ms`），`swipe 100 ms`（5 次）`p50=143.66 ms`（额外固定开销 `+43.7 ms`）。
   - `ProcessBuilder("/system/bin/cmd", "input")`：`tap`（10 次）`p50=22.02 ms`（省去 `/system/bin/sh` 仍需 `~22 ms` 进程启动）。
   - 直调 `"input"` 系统服务的 `IBinder.shellCommand`：`tap`（20 次）`p50=2.52 ms`（`p90=3.28 ms`，**快 14.5×**），`keyevent`（20 次）`p50=3.28 ms`（`p90=4.01 ms`，**快 13.3×**），`swipe 100 ms`（5 次）`p50=108.45 ms`（额外开销 `+8.5 ms`，降 81%），且空虚拟屏与有前景应用均返回 `rc=0`。
3. **参照端到端基线**：同机空虚拟屏 5 次 `/api/act` 墙钟中位数为 `act(tap) 752.4 ms`、`act(key DPAD_RIGHT) 578.4 ms`。C 层与 D 层合计约占 `40–50 ms`（复合 `text` 与闪存长尾更高），也是后续任何高频连击或批量输入框架必须先消除的固定底座税。

### 1.2 证据链

1. **C 层引擎热路径双写账本**：
   - [internal/engine/ui_execution.go](../../../internal/engine/ui_execution.go#L94-L160)：`beginUIDispatchStage` 为每个 UI 子步骤分配新 `uiDispatchState{State: uiStateMayDispatch}` 并在 L139 同步调用 `e.persistSync(work.Ctx)`。
   - [internal/engine/ui_execution.go](../../../internal/engine/ui_execution.go#L196-L282)：`recordUIReceipt` 在设备调用返回后立即把 `token.durable = false`（L221）并同步调用 `e.persistUIReceipt(token)`（L230 → L270 `e.persistSync(context.Background())`）。
   - [internal/engine/act.go](../../../internal/engine/act.go#L1975-L2010) 与 [internal/engine/act.go](../../../internal/engine/act.go#L311)：`dispatchAct` 在 `recordUIReceipt` 完成第二次同步落盘后才返回 `Act`，之后 L311 才记录 `work.SettleAnchor = time.Now()`。
   - [internal/engine/act.go](../../../internal/engine/act.go#L2084-L2095)、[L2191-L2195](../../../internal/engine/act.go#L2191-L2195)、[internal/engine/text_submit.go](../../../internal/engine/text_submit.go#L661-L702)、[internal/engine/scroll.go](../../../internal/engine/scroll.go#L1950-L1956)、[internal/engine/openapp.go](../../../internal/engine/openapp.go#L331-L380)、[L722-L767](../../../internal/engine/openapp.go#L722-L767)：全部 10 处 UI 派发入口共用同一对 `beginUIDispatch*` / `recordUIReceipt`。
   - [internal/store/ledger.go](../../../internal/store/ledger.go#L662-L699)：每次 `Save` 经 `atomicReplace` 执行 `CreateTemp`、`Chmod`、`Write`、`temp.Sync()`、`Close`、`Rename`、`parent.Sync()`。
   - [internal/engine/control.go](../../../internal/engine/control.go#L888-L911)：`ledgerRecordLocked()` 在活动会话期直接复制 `e.ui.record`；若不保护，热路径跳过 `persistSync` 后再由 `shell`/`app`/`task_transfers` 触发 `persistSync` 会把内存里的 `terminated` 覆盖到磁盘上的 `may_dispatch` 锚点。
   - [internal/engine/ui_execution.go](../../../internal/engine/ui_execution.go#L63-L72)、[internal/engine/operations.go](../../../internal/engine/operations.go#L262)、[internal/engine/status.go](../../../internal/engine/status.go#L69)、[L157](../../../internal/engine/status.go#L157)、[internal/engine/text_recovery.go](../../../internal/engine/text_recovery.go#L80)、[internal/engine/engine.go](../../../internal/engine/engine.go#L1063)：上述位置依据 `e.ui != nil && e.ui.record.State != uiStateMayDispatch && !e.ui.durable` 触发降级 `recovery(status, P)`、`ledger_unavailable` 或每秒补写。
   - [internal/engine/ui_execution_test.go](../../../internal/engine/ui_execution_test.go#L243-L279)：`TestUITerminalWriteFailurePreservesExecutedOutcome` 当前假设活跃会话每次普通 `tap` 都会同步落盘 `State == "terminated"`，是唯一依赖旧“每步写关闭态”语义的既有单测；其余测试（`deadline_lockdown_test.go:115`、`internal_uncertain_test.go:191`、`execution_recheck_test.go:53-80`、`ui_execution_test.go:138`、`ui_recovery_test.go`）只验证首步 `may_dispatch`、`unknown` 同步落盘及退休会话迟到回执原子持久化。
2. **D 层 Shizuku 输入子进程与 `BinderDump` 既有先例**：
   - [internal/android/foreground.go](../../../internal/android/foreground.go#L113-L298)：`Tap`/`LongPress`/`Swipe`/`Key` 均经 `inputArgv` 拼出 `input -d <displayId> tap|swipe|keyevent|keycombination ...` 并走 `d.runShellV2`（不消费 `stdout`/`stderr` 内容，只检查 `receipt` 与 `ExitCode`）。
   - [ShizukuServiceRules.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L360-L393) 与 [L440-L492](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L440-L492)：已有 `BinderDumpSpec` / `resolveBinderDumpSpec` 与 `parseInput` 白名单校验。
   - [ShizukuUserService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L89-L97)、[L194-L217](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L194-L217)、[L639-L765](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L639-L765)：`run("command", ...)` 对 `resolveBinderDumpSpec` 命中项走 `tryRunBinderDump`（`resolveSystemService` + `BINDER_DUMP_POOL` + `BinderDumpTask` + `FALLBACK_TO_PROCESS`），其余命令（含全部 `input`）均落入 `runProcess(new ProcessBuilder(argv), ...)`。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“直接反射调 `IInputManager.injectInputEvent` 肯定比 `IBinder.shellCommand` 更快更干净”**。
   真机实测证伪：`IInputManager.injectInputEvent` 每次 `tap` 需要 2 次跨进程 Binder IPC（`DOWN` + `UP`，`p50=3.29 ms`），`swipe` 需几十次跨进程 IPC，**且在空虚拟屏（无前景窗口）上直接返回 `false`**；而 `IBinder.shellCommand("input")` 只需 1 次 Binder IPC 进入 `system_server` 内建 `InputShellCommand`（`tap p50=2.52 ms` 更低），`swipe` 全部插值在 `system_server` 进程内完成，空虚拟屏返回 `rc=0`，并且 `tap`/`swipe`/`long_press`/`keyevent`/`keycombination` 100% 与 `/system/bin/input` 语义一致，无需手写事件插值与组合键释放状态机。
2. **直觉陷阱 2：“C2 只要把第 2 次起的 `beginUIDispatchStage` 跳过 `persistSync` 就行，不用改 `ledgerRecordLocked`”**。
   错误：若会话中间发生过一次 `app`/`shell`/`task_transfers` 同步写盘，直接序列化内存里处于 `terminated` 的 `e.ui.record` 会把磁盘上的 `may_dispatch` 锚点覆盖为 `terminated`；此后若在后续动作在途时崩溃，重启恢复会误把未闭环输入当成已终止。必须在活动会话期间由 `ledgerRecordLocked()` 保守投影会话锚点 `may_dispatch`（除非已进入 `unknown`），仅在会话结束进入 `retired` 后才落盘精确终态。
3. **直觉陷阱 3：“`tryRunBinderInput` 失败了都可以像 `tryRunBinderDump` 一样回退 `runProcess`”**。
   危险：`dumpsys` 是只读操作，`0` 字节前失败回退无副作用；而 `input` 是有副作用的写操作。**一旦跨过 `shellCommand.invoke(...)` 边界进入远程执行**，超时、`RemoteException`、非零退出码或回执丢失都**绝不能回退**到 `/system/bin/input`，否则可能造成二次点击/二次滑动。回退必须严格限定在确定未派发前。
4. **直觉陷阱 4：“`IBinder.shellCommand` 同步返回就一定已经拿到 `ResultReceiver` 退出码”**。
   隐患：Android `Binder.shellCommand` 是同步事务，但 `ShellCommand.exec` 通知 `ResultReceiver.send(res, null)` 走的是异步 `oneway` Binder 回调，`onReceiveResult` 可能略早或略晚于 `shellCommand.invoke()` 返回。必须同时等待 `invoke` 返回与 `hasResultCode`（在剩余 `deadline` 内），不能在 `invoke` 刚返回时直接读未就绪的 `resultCode`。

---

## 2. 目标与非目标

### 目标

1. **C2（会话级 UI 账本锚点）**：同一活动会话仅在首次 UI 派发前同步落盘一次 `may_dispatch` 锚点（复用账本 v5 `LedgerUI`，不升版本）；锚点有效且账本健康时，活跃期内后续普通 UI 动作热路径 **0 次同步 `fsync`**；会话结束/STOP/退休/优雅退出或任一 `unknown` 回执时同步落盘精确终态与 `execution_recheck_required`，保持 `ledger_unavailable` 防护与恢复屏障不变量。
2. **D1（`ShizukuUserService` 内直调 `IBinder.shellCommand("input")`）**：沿用 `BinderDumpSpec` / `tryRunBinderDump` 风格与命名体系，新增 `BinderInputSpec` / `resolveBinderInputSpec` / `BINDER_INPUT_POOL` / `tryRunBinderInput` / `BinderInputTask`，直调 `"input"` 系统服务 `IBinder.shellCommand`，在确定未派发前失败时安全回退 `runProcess`，消除 `/system/bin/input` 双进程冷启动开销。
3. **不破外层契约与既有安全边界**：HTTP/MCP 14 工具、`contract_version=47`、账本 v5 格式、STOP 不等待、单工作位无队列、事实分层与重验/收敛逻辑全部不变。

### 非目标

1. **不实现批量执行协议、连击原语或动作后即时 `watch`/`snap`**（另案评估）。
2. **不引入 `IInputManager.injectInputEvent` 手写事件合成**，也不改动 `ShizukuU2Main` 或固定制品 `u2.jar`。
3. **不改动 AF_UNIX 桥协议（`MU04C`/`MU04D`）或 `IShizukuUserService.aidl` 接口签名**。
4. **不改动 `SettlePolicies`、前重验逻辑、带图刷新树或 `app` / `shell` 子进程路径**。
5. **不修改 `internal/store` 的 `atomicReplace` 双 `fsync` 语义**（需要落盘的关键节点仍保持完整原子持久化）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 保持每步 UI 两次 `persistSync` 与每次 `ProcessBuilder("/system/bin/input")` | 零改动 | 每次普通输入固定多扛 `~40–50 ms` 底座税（复合 `text` / I/O 尖刺更高），后续批量/连击无低延迟地基 |
| **R2 C1（仅派发后异步）+ D1（`IInputManager` 反射注入）** | C 层仍保留派发前同步 `fsync`；D 层手写 `MotionEvent`/`KeyEvent`/插值/组合键注入 | 仍保留每步 `1` 次同步 `fsync`；D 层代码复杂、维护风险高 | 空虚拟屏 `injectInputEvent` 返回 `false`；手势插值与 `keycombination` 跨 ROM 行为易漂移；中途取消需自管 `ACTION_CANCEL` |
| **R3（选定）C2（会话级 UI 账本锚点）+ D1（`IBinder.shellCommand("input")` 直调）** | C 层每会话首次 UI 同步落盘 `may_dispatch` 锚点，活跃期后续正常 UI 热路径 `0` 次同步写盘，终结/`unknown` 同步写盘；D 层按 `BinderDump` 同构风格直调 `"input"` 服务 `IBinder.shellCommand` + 零副作用前安全回退 `runProcess` | 需修订 `docs/architecture.md` 中“UI 子步骤逐次写盘”表述及 `TestUITerminalWriteFailurePreservesExecutedOutcome`；需覆盖 `IBinder.shellCommand` 反射/超时/回退/非零退出码分支 | 1) 服务在会话空闲期被 `SIGKILL` 时，重启恢复会因磁盘仍停在会话级 `may_dispatch` 而保守多做一次只读物理复核（不阻断 `can_start`，不误判已确认）；<br>2) 个别 ROM 限制 `IBinder.shellCommand` 时在零副作用前自动回退 `/system/bin/input`（退回现行速度，不报错）；<br>3) `BINDER_INPUT_POOL` 极端卡死时受限于 Binder 线程不能强杀，靠上限 2 线程隔离 + 满载回退 `runProcess` 兜底 |

**选择理由**：选定 **R3（C2 + D1-shellCommand）**。真机实测表明 `IBinder.shellCommand("input")` 比 `IInputManager.injectInputEvent` 更快（`tap 2.52 ms` vs `3.29 ms`）、零空屏差异、零手写手势状态机风险，且与既有 `BinderDump` 完全同构；C2 在不升账本版本、不削弱崩溃安全下界的前提下彻底消除活跃期 UI 热路径 `fsync`。R2 仅在未来需要原生多指触控或非 `input` 支持的原始 `DOWN/HOLD/UP` 时间轴时才需重新考虑 `IInputManager`。

---

## 4. 判据

### 4.1 C2：会话级 UI 账本锚点判据

1. **会话锚点状态（纯内存字段，不写入账本 JSON）**：在 `sessionState` 增加 3 个字段：
   - `UIAnchorDurable bool`：当前活动会话已在磁盘账本中持久化了有效的 `may_dispatch` 锚点；
   - `UIAnchorDisplayGen string`：建立锚点时的 `Display.Generation`；
   - `UIAnchorIdentity device.BootIdentity`：建立锚点时的 `DeviceID` / `BootID`。
2. **`beginUIDispatchStage` 落盘条件**：
   - 创建新 `token`（`State = uiStateMayDispatch`）并置 `e.ui, work.UI = token, token`、`e.session.ExecutionUnknown = true`、`e.executionEvidenceRevision++`、`markTextPrimitiveLocked`（与现行完全一致）；
   - 在同一锁内判定是否可复用既有磁盘锚点：
     ```text
     anchorValid = session.UIAnchorDurable &&
                   !e.ledgerUnsafe &&
                   session.UIAnchorDisplayGen == session.Display.Generation &&
                   session.UIAnchorIdentity == identity
     ```
   - **当 `anchorValid == true`**：跳过 `e.persistSync(work.Ctx)`，在同一锁内直接置 `token.durable = true`、`work.DispatchUnknown = true`，随即进入设备派发（**0 次磁盘写**）；
   - **当 `anchorValid == false`**（会话首次 UI 派发、此前经历过 `unknown` 回执清除锚点、此前任何写盘失败使 `e.ledgerUnsafe == true`、或显示代次/执行身份变化）：解锁后同步调用 `e.persistSync(work.Ctx)`；
     - 写盘失败：按现行逻辑调用 `e.recordUIReceipt(work, device.DispatchNotDispatched)`、`e.clearTextPrimitive(work, primitive)` 并返回 `503 device_unavailable`（`"输入未派发：恢复账本不可用"`）；
     - 写盘成功：加锁复核 `workAuthorizedLocked`、`e.ui == token`、`deviceIdentityRevision` 与 `textStageAuthorizedLocked`；若仍授权，置 `token.durable = true`、`work.DispatchUnknown = true`，并置 `session.UIAnchorDurable = true`、`session.UIAnchorDisplayGen = session.Display.Generation`、`session.UIAnchorIdentity = identity`；若已被 STOP/撤权，仍走现行 `recordUIReceipt(NotDispatched)` + `409 control_revoked` 拒绝派发（此时新会话已不可能复用旧锚点，且旧会话退休将把 `not_dispatched` 写入退休记录）。
3. **`recordUIReceipt` 落盘条件（严格区分热路径与必须落盘分支）**：
   - 在锁内更新 `token.returned = true`、`token.record.State`（`terminated` / `not_dispatched` / `unknown`）、`work.DispatchUnknown`、`e.executionEvidenceRevision++`、`e.refreshExecutionUnknownLocked()`（与现行完全一致）；
   - 判定本次关闭态是否**必须同步落盘**：
     ```text
     needPersist = (token.record.State == uiStateUnknown) ||
                   e.session == nil ||
                   e.session.State == SessionEnded ||
                   e.ui != token ||
                   e.retiredOwnsUITokenLocked(token)
     ```
   - **若 `!needPersist`**（活动会话内收到确定的 `DispatchTerminated` 或 `DispatchNotDispatched`，且 `token` 仍是当前活跃 `e.ui`）：
     - 统一置 `token.durable = true`，发出 `ui.window_closed` 日志后直接返回，**不调用 `persistUIReceipt`，0 次同步 `fsync`**。说明：若因首次 `persistSync` 失败回退走入 `not_dispatched`，`e.ledgerUnsafe == true` 已完整覆盖准入、恢复投影与 `beginUIDispatchStage` 重锚门禁；一旦后续 `SyncApp` 或 `retryLedgerSave()` 写盘成功清除 `e.ledgerUnsafe`，也不会残留 `!token.durable` 导致的误报或 `housekeeping` 并发冗余写盘。
   - **若 `needPersist`**（任一 `unknown` 回执，或会话已结束/已进入 `retired`）：
     - 若 `token.record.State == uiStateUnknown` 且 `e.session != nil && e.session.Origin == token.record.Origin`：清除 `e.session.UIAnchorDurable = false`（迫使后续若同一会话再发 UI 动作重新落盘 `may_dispatch` 锚点，避免磁盘停在 `unknown`）；
     - 置 `token.durable = false`，同步调用 `e.persistUIReceipt(token)`（保留现行与退休记录 `execution_recheck_required=true` 同快照原子落盘语义及 `launchExecutionCleanupRecheck`）。
4. **`ledgerRecordLocked()` 活动会话锚点保护**：
   - 当 `e.session != nil && e.session.State != SessionEnded` 且 `e.ui != nil`：
     - 拷贝 `v := e.ui.record`；
     - 若 `e.session.UIAnchorDurable && v.State != uiStateUnknown`，将序列化副本的 `v.State` 强制保持为 `uiStateMayDispatch`（内存 `e.ui.record.State` 保持真实 `terminated`/`not_dispatched` 不改写！）；
     - 因此会话期间任意其他 `persistSync`（如 `app`/`shell`/`task_transfers`/`keepalive`）写盘时，磁盘上活动会话的 `UI` 锚点绝不会退化为 `terminated`，确保崩溃恢复永不漏判。
   - 当会话结束并经 `retireLocked` 移入 `e.retired` 后，`r.ledger()` 序列化 `r.ui.record` 的**真实内存终态**（`terminated`/`not_dispatched`/`may_dispatch`/`unknown`），原有退休清理与 `Shutdown` 落盘逻辑完全保持。

### 4.2 D1：`IBinder.shellCommand` 直调系统输入服务判据

1. **严格白名单（纯 Java `ShizukuServiceRules`，与 `BinderDumpSpec` 对偶）**：
   - 新增不可变类 `ShizukuServiceRules.BinderInputSpec`（字段 `public final String serviceName`，方法 `public String[] args()` 防御性拷贝）；
   - 新增 `ShizukuServiceRules.resolveBinderInputSpec(String command)`：
     - 做与 `parseCommand` 相同的空值/控制字符（`\0`/`\n`/`\r`）拒绝后拆分空格，**直接复用 `parseInput(parts)`** 做完整白名单与数值范围校验（`displayId ∈ [0, 9999]`、坐标 ∈ `[0, 1000000]`、`swipe` 时长 ∈ `[50, 2000]`、`KEYCODE_*` 与规范修饰键顺序 `CTRL < ALT < SHIFT < META`），保证直调与子进程白名单零漂移；
     - `parseInput` 返回 `argv`（首元素 `"/system/bin/input"`）时，剥离首元素返回 `new BinderInputSpec("input", Arrays.copyOfRange(argv, 1, argv.length))`；其余全部命令返回 `null`。
2. **进程内直调、超时、结果码与严格零副作用回退判据**：
   - 在 `ShizukuUserService` 新增隔离的有界线程池 `BINDER_INPUT_POOL`（`core=0, max=2, keepAlive=30s, SynchronousQueue`, 线程名 `mu04-binder-input`, daemon）：与 `IO_POOL` 及 `BINDER_DUMP_POOL` 完全隔离，避免慢 `dumpsys` 阻塞输入或卡死输入耗尽通用池；
   - 通过反射解析并缓存 `IBinder.shellCommand(FileDescriptor, FileDescriptor, FileDescriptor, String[], android.os.ShellCallback, ResultReceiver)`（按 6 参精确签名匹配：`FileDescriptor × 3, String[], "android.os.ShellCallback", ResultReceiver`）；
   - 记录截止时刻 `deadline = SystemClock.elapsedRealtime() + timeoutMs`；
   - **严格确定未派发前可返回 `FALLBACK_TO_PROCESS` 的唯一 5 种情形**（外部 `stdoutPfd`/`stderrPfd` 保持未触碰、未关闭）：
     1. `resolveSystemService("input")` 返回 `null`；
     2. `IBinder.shellCommand` 反射方法不可解析（返回 `null`）；
     3. 打开 `/dev/null`（`ParcelFileDescriptor.open(new File("/dev/null"), ParcelFileDescriptor.MODE_READ_WRITE)`）抛 `IOException` 或 `SecurityException`；
     4. `BINDER_INPUT_POOL.execute(inputTask)` 抛 `RejectedExecutionException`（此时先 `closeQuietly(devNullPfd)`）；
     5. `shellCommandMethod.invoke(...)` 抛出 `IllegalAccessException` / `IllegalArgumentException`，或 `InvocationTargetException` 的根因是 `SecurityException` / `UnsupportedOperationException`（Android `Binder.onShellCommand` 在分发 `InputShellCommand` 之前先验调用方 UID/权限，此时未注入任何输入）。
   - **一经进入 `shellCommand` 且非上述前拒错误，绝不回退 `/system/bin/input`**：
     - 构造 `new ResultReceiver(null)`（`handler == null`，因为 `BINDER_INPUT_POOL` 工作线程无 `Looper`，入站 Binder 线程直接同步回调 `onReceiveResult`）；
     - 正常 `invoke` 返回后，在统一持锁的 `awaitTerminal(deadline)` 中继续等待 `ResultReceiver.onReceiveResult` 写回 `resultCode`（通常 `< 1 ms`）；
     - 若在 `deadline` 内同时满足 `invokeReturned && hasResultCode`：与 `/system/bin/cmd` 进程退出码语义严格对齐——`resultCode == 0` 返回 `0`，`resultCode != 0` 按 POSIX 低 8 位归一化到 `1..255`（`int code = resultCode & 0xff; return code == 0 ? 1 : code;`，例如 AOSP `ShellCommand.exec` 失败回传 `-1` 归一化为 `255`，经 `ShizukuPrimitive` 映射为 `status="ok"` + `exitCode=255`，即 `DispatchTerminated` + `exitDetail(255)`，绝不误判为 `RESULT_UNKNOWN (-2)` 或吊销 `session.capability`），关闭外部 `stdoutPfd`/`stderrPfd` 后返回该退出码；
     - 若发生 `RemoteException` / `DeadObjectException` / 其他 `Throwable`、主线程 `InterruptedException`、或 `remaining <= 0` 超时：关闭外部 `stdoutPfd`/`stderrPfd` 并返回 `RESULT_UNKNOWN (-2)`（`devNullPfd` 始终由 `BinderInputTask.finally` 单所有权关闭，主线程绝不并发关闭）。
     - 外部 `stdoutPfd`/`stderrPfd` 的生命周期仿照 `tryRunBinderDump` 使用 `boolean keepExternalPfds = false` + `try/finally` 统一托管：仅在明确返回 `FALLBACK_TO_PROCESS` 时置 `keepExternalPfds = true`，其余所有出口必关闭外部 PFD。
   - `run("command", ...)` 收到 `FALLBACK_TO_PROCESS` 后，计算 `remaining = deadline - SystemClock.elapsedRealtime()`；若 `remaining <= 0` 则关闭外部 PFD 返回 `RESULT_UNKNOWN`，否则以 `(int) remaining` 透传给原有 `runProcess(new ProcessBuilder(argv), ...)`。

---

## 5. 算法

### 5.1 C2 会话级 UI 账本锚点状态流转

```text
beginUIDispatchStage(work, kind, primitive):
  1. 短锁校验 workAuthorizedLocked / textStageAuthorizedLocked，读出 identity、identityRevision
  2. 若 !validUIIdentity(identity): 锁外调用 e.dev.ExecutionIdentity(work.Ctx)
  3. 短锁复核授权与 identityRevision，更新 session.InputIdentity / e.lastBootID
     创建 token = &uiDispatchState{record: LedgerUI{..., State: "may_dispatch"}}
     e.ui, work.UI = token, token
     e.session.ExecutionUnknown = true; e.executionEvidenceRevision++
     若 primitive != "": 置 text 阶段 uncertain / unknown
     anchorValid = session.UIAnchorDurable && !e.ledgerUnsafe &&
                   session.UIAnchorDisplayGen == session.Display.Generation &&
                   session.UIAnchorIdentity == identity
     若 anchorValid:
       token.durable = true
       work.DispatchUnknown = true
       解锁，直接 return nil   // 热路径 0 次 fsync
  4. (!anchorValid) 解锁后执行 e.persistSync(work.Ctx):
     若 err != nil:
       e.recordUIReceipt(work, DispatchNotDispatched)
       e.clearTextPrimitive(work, primitive)
       return 503 device_unavailable ("输入未派发：恢复账本不可用")
  5. 短锁复核授权与 e.ui == token:
     置 token.durable = true
     若仍授权:
       work.DispatchUnknown = true
       session.UIAnchorDurable = true
       session.UIAnchorDisplayGen = session.Display.Generation
       session.UIAnchorIdentity = identity
       解锁，return nil
     否则:
       解锁，e.recordUIReceipt(work, DispatchNotDispatched)
       e.clearTextPrimitive(work, primitive)
       return 409 control_revoked

recordUIReceipt(work, receipt):
  1. 短锁校验 ownsUITokenLocked(work.UI) && token.record.State == "may_dispatch"
     token.returned = true
     按 receipt 设 token.record.State = terminated | not_dispatched | unknown
     更新 work.DispatchUnknown、e.executionEvidenceRevision++、e.refreshExecutionUnknownLocked()
     needPersist = (state == unknown) ||
                   e.session == nil || e.session.State == SessionEnded ||
                   e.ui != token || e.retiredOwnsUITokenLocked(token)
     若 state == unknown && e.session != nil && e.session.Origin == token.record.Origin:
       e.session.UIAnchorDurable = false
     若 !needPersist:
       token.durable = true
       解锁 -> 记 ui.window_closed -> return   // 热路径 0 次 fsync
     否则:
       token.durable = false
       解锁 -> 记 ui.window_closed -> e.persistUIReceipt(token)  // 同步落盘 + 退休复核义务

ledgerRecordLocked():
  ...
  if e.session != nil && e.session.State != SessionEnded:
    ...
    if e.ui != nil:
      v := e.ui.record
      if e.session.UIAnchorDurable && v.State != uiStateUnknown:
        v.State = uiStateMayDispatch   // 防止中途非 UI persistSync 覆盖活动会话锚点
      record.UI = &v
```

### 5.2 D1 `ShizukuUserService.tryRunBinderInput` 流程

```text
run("command", arg, timeoutMs, stdoutPfd, stderrPfd):
  argv = ShizukuServiceRules.parseCommand(arg, serviceUid)
  if argv == null: closeQuietly(stdoutPfd, stderrPfd); return RESULT_REJECTED
  if dumpSpec := ShizukuServiceRules.resolveBinderDumpSpec(arg); dumpSpec != null:
    ... // 既有 IBinder.dump 分支不变
  if inputSpec := ShizukuServiceRules.resolveBinderInputSpec(arg); inputSpec != null:
    deadline = elapsedRealtime() + timeoutMs
    rc = tryRunBinderInput(inputSpec, deadline, stdoutPfd, stderrPfd)
    if rc != FALLBACK_TO_PROCESS:
      return rc
    remaining = deadline - elapsedRealtime()
    if remaining <= 0:
      closeQuietly(stdoutPfd, stderrPfd)
      return RESULT_UNKNOWN
    timeoutMs = (int) remaining
  return runProcess(new ProcessBuilder(argv), timeoutMs, stdoutPfd, stderrPfd, ...)

tryRunBinderInput(spec, deadline, stdoutPfd, stderrPfd):
  binder = resolveSystemService(spec.serviceName)          // clearCallingIdentity
  shellCmdMethod = resolveBinderShellCommandMethod()       // 静态缓存反射 Method
  if binder == null || shellCmdMethod == null:
    return FALLBACK_TO_PROCESS                             // 零副作用，不关外部 PFD
  devNullPfd = open("/dev/null", MODE_READ_WRITE)          // 失败则 return FALLBACK_TO_PROCESS
  boolean keepExternalPfds = false
  try:
    // 纯 Java 状态机编排由 ShizukuBinderInputRunner 承载，内部以单一 stateLock 同步全部读写与等待
    // 回调通过 new ResultReceiver(null) 注入 runner.onResultCode(code)，无 Looper 依赖
    runner = new ShizukuBinderInputRunner(...)
    task = new BinderInputTask(binder, shellCmdMethod, devNullPfd, spec.args(), runner)
    try:
      BINDER_INPUT_POOL.execute(task)                      // 移交 devNullPfd 唯一所有权
    catch RejectedExecutionException:
      closeQuietly(devNullPfd)
      keepExternalPfds = true
      return FALLBACK_TO_PROCESS                           // 零副作用，外部 PFD 保持打开

    // 从此处起 devNullPfd 由 task.finally 唯一负责关闭
    // awaitTerminal(deadline) 在同一个 synchronized (stateLock) 循环内判定终态与 wait(remaining)，
    // 消除锁外判假后的丢失唤醒竞态；每次迭代按 deadline - elapsedRealtime() 重算剩余时间。
    outcome = runner.awaitTerminal(deadline)
    if outcome == PRE_DISPATCH_FAILED && (deadline - elapsedRealtime()) > 0:
      keepExternalPfds = true
      return FALLBACK_TO_PROCESS                           // 零副作用，外部 PFD 保持打开
    if outcome == COMPLETED:
      return normalizeShellExitCode(runner.resultCode())   // 0 -> 0; 非 0 -> (code & 0xff) ?: 1
    return RESULT_UNKNOWN                                  // CALL_FAILED / TIMED_OUT / INTERRUPTED，绝不回退
  finally:
    if !keepExternalPfds:
      closeQuietly(stdoutPfd)
      closeQuietly(stderrPfd)
```

> 同步与所有权细节：`ShizukuBinderInputRunner` 为零 `android.*` 依赖的纯 Java 状态机（受 `android-control/test.ps1` 直接编译与单测），内部所有状态字段（`preDispatchFailed`、`callFailed`、`invokeReturned`、`hasResultCode`、`resultCode`）的写入、终态谓词判定与 `stateLock.wait(remaining)` / `stateLock.notifyAll()` 均严格持有同一私有监视器 `stateLock`，彻底杜绝丢失唤醒与虚假唤醒死循环。`BinderInputTask.finally` 按固定顺序恢复 calling identity、关闭 `devNullPfd`、清除线程中断位 `Thread.interrupted()`，再通知 `runner`。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/engine/engine.go` | `sessionState` 新增纯内存字段 `UIAnchorDurable`、`UIAnchorDisplayGen`、`UIAnchorIdentity` |
| `internal/engine/ui_execution.go` | `beginUIDispatchStage` 增加活动会话锚点快路径；`recordUIReceipt` 按 `needPersist` 分流热路径与终结/`unknown` 落盘；新增 `retiredOwnsUITokenLocked` 辅助方法 |
| `internal/engine/control.go` | `ledgerRecordLocked()` 对活跃会话已锚定且非 `unknown` 的 `UI` 投影保持 `uiStateMayDispatch` |
| `internal/engine/ui_execution_test.go` | 拆清并更新两类耐久失败测试：（1）调整 `TestUITerminalWriteFailurePreservesExecutedOutcome` 为在写盘失败置 `e.ledgerUnsafe=true`（如并发写盘失败）场景下验证不改写已确认 `OutcomeExecuted` 并正确投影 `durabilityRecoveryLocked`/`ledger_unavailable`；（2）新增退休迟到 `terminated` 回执与活跃 `unknown` 回执落盘失败保留真实终态测试，以及 C2 锚点复用、热路径 `0` 写盘、中途非 UI 写盘不覆写锚点、STOP/撤权/退休/`unknown` 必落盘与反向对照用例 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java` | 新增 `BinderInputSpec` 与 `resolveBinderInputSpec(String)`（复用 `parseInput` 白名单校验） |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuBinderInputRunner.java` | 新增纯 Java（零 `android.*` 依赖）状态机与退出码归一化 helper：统一持 `stateLock` 协调 `invokeReturned` / `hasResultCode` / `preDispatchFailed` / `callFailed` / 超时 / 中断与 `normalizeShellExitCode` |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java` | 新增 `BINDER_INPUT_POOL`、`resolveBinderShellCommandMethod()`、`tryRunBinderInput(...)` 与 `BinderInputTask`（桥接 `ShizukuBinderInputRunner`、`new ResultReceiver(null)` 与 `keepExternalPfds` `try/finally`）；在 `run("command", ...)` 接入直调与零副作用前剩余预算回退 |
| `android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuRulesTest.java` | 新增 `binderInputSpecs()` 覆盖 `tap`/`swipe`/`keyevent`/`keycombination` 合法参数剥离、所有非法/注入/越界输入拒绝及非 `input` 命令返回 `null` |
| `android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuBinderInputRunnerTest.java` | 新增纯 JVM 状态机单测：覆盖 `onReceiveResult` 早于/晚于 `invoke` 返回、丢失唤醒回归、POSIX 负数与越界退出码归一化（`-1→255`、`256→1`）、`PRE_DISPATCH_FAILED` 回退与 `CALL_FAILED`/超时/中断绝不回退 |
| `android-control/test.ps1` | 注册 `ShizukuBinderInputRunner.java` 与 `ShizukuBinderInputRunnerTest.java` 加入纯 JVM 测试集 |
| `release/versions.json` 及版本生成脚本产物 | 按单一版本源更新 `release_version=0.62.0`、`contract_version=47`（不变）、`android_version_code=64` 并运行 `scripts/generate-version.ps1` |
| `docs/{architecture.md,release.md,interface.md,control-protocol.md,runbook.md,benchmark.md}`、`README.md` | 同步 `docs/architecture.md` 的 C2 会话级 UI 账本锚点与 D1 `IBinder.shellCommand("input")` 直调说明，并同步上述文档与 `README.md` 中的发行版本号 `0.62.0` / `versionCode 64`（不含过程性措辞，提交前过独立文档审计） |

### 6.2 配置与取值

- **`BINDER_INPUT_POOL`**：`corePoolSize=0`、`maximumPoolSize=2`、`keepAliveTime=30s`、`SynchronousQueue`、daemon 线程名 `mu04-binder-input`。依据：引擎单工作位同一时刻最多仅 1 条活跃 UI 输入，容量 2 允许偶发 1 条极端卡死线程残留时仍有余量或及时满载触发零副作用回退，且不膨胀线程数。不可由外部请求配置。
- **C2 锚点无新增配置项**：复用现有 `LedgerTimeout`（3s）与账本 v5 容量约束。

### 6.3 日志与可观测性

- 复用既有白名单事件：`ui.window_closed`、`ledger.save_failed`、`android.input.done`、`android.input.failed`，不新增任何可能泄露输入坐标、按键正文或命令字符串的日志键。
- 不向 `/api/*` 响应增加新字段（直调/回退与锚点命中属纯内部执行优化）。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 #1） | 不变；所有会话/窗口/派发授权仍由 `internal/engine` 唯一持有 |
| STOP 不等待（硬约束 #2） | 不变，且 C2 进一步消除活跃期普通输入后的同步磁盘等待；首次锚定预写仍受 `work.Ctx` 取消且不阻断 STOP |
| 单向消费与提交条件化（硬约束 #3/#4） | 不变 |
| 事实分层（硬约束 #8） | 不变；`outcome` 仍严格按 `DispatchReceipt` 结算，D1 跨过派发边界绝不回退防二次注入 |
| 恢复屏障与账本 v5（硬约束 #9） | 保持且不升账本版本；空闲期崩溃更保守（按 `may_dispatch` 触发只读物理复核），绝不误判已确认，绝不阻断新会话 `can_start` |
| 日志白名单与安全边界（硬约束 #10） | 不变；`resolveBinderInputSpec` 直接复用 `parseInput` 白名单，绝不执行任意 shell 命令 |

### 6.5 契约与文档影响

- `/api/*` 请求/响应/错误码/14 工具目录与 `contract_version=47` **均无变化**；工具目录指纹不变。
- `docs/architecture.md` 需同步两处架构说明：
  1. §1 折叠详情第 5 条（高频系统服务直调）：补充 `input` 白名单命令经 `BINDER_INPUT_POOL` 直调 `IBinder.shellCommand` 及零副作用前剩余预算回退 `runProcess`；
  2. §8 账本（耐久与升级约束）：将“UI 子步骤预写 `may_dispatch` 并在返回后写关闭态”同步为“活动会话首次 UI 派发前同步预写 `may_dispatch` 锚点，活跃期后续正常 UI 动作在内存维护窗口状态、由活动会话快照维持 `may_dispatch` 锚点，会话终结/撤权/优雅退出或 `unknown` 回执时同步持久化精确终态”。
- 同步发行版本 `0.62.0` 与 `android_version_code 64` 涉及的正式文档：`docs/release.md`、`docs/architecture.md`、`docs/interface.md`、`docs/control-protocol.md`、`docs/runbook.md`、`docs/benchmark.md` 与 `README.md`；提交前按 `AGENTS.md` 第 15 条交独立只读文档审计子代理审查。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. **消除活跃期 UI 热路径同步 `fsync`**：每会话第 2 次起普通 `act` 及复合 `act(text)` 的各子步骤不再执行同步 `atomicReplace`（省掉 4–12 次 `fsync`、消除闪存抖动长尾与 `SettleAnchor` 偏移）。
2. **将 Android 侧输入派发耗时压降一个数量级**：`tap`/`key` 派发从 `~36–44 ms` 降至 `~2.5–3.3 ms`，`swipe` 额外开销从 `~44 ms` 降至 `~8.5 ms`，单次普通 `act` 固定底座减少 `~40–50 ms`。
3. **打通后续批量执行底座**：为未来在同一 `ShizukuUserService` 进程内以毫秒级间隔执行连续输入序列提供现成可复用的高速原语与零热路径落盘模型。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 单次 `act` 仍需 `~500–700 ms` | 主要耗时在 B 层（认领后实时重验 `ProbeDisplay` + `Capture` 与动作后收敛采样 `InitialDelay` + `MinDwell`），本提案明确不削弱重验与收敛安全边界 |
| 连击 / 长按又点击 / 点击立马观看仍受限于多轮 MCP/LLM 往返 | 本提案仅做底座 C2 + D1，不包含批量执行协议与即时 `watch`/`snap` 编排 |
| `act(text)` 的 `SetTextOnDisplay` 与 `app.open` 的 `am start` 本身耗时 | 分别走 `ShizukuU2Main` 无障碍 RPC 与 `/system/bin/am`，不走 `input` 白名单（但 `text` 的 focus/submit `tap`/`key` 及其全部子步骤的账本 `fsync` 均受益） |
| 个别厂商 ROM 拦截 `IBinder.shellCommand("input")` | 触发零副作用前安全回退至 `/system/bin/input`，功能正常但不享受 D1 加速 |
| 会话空闲期进程被 `SIGKILL` 后首次恢复多一次只读任务复核 | C2 为换取活跃期 0 `fsync` 的有意保守设计；只影响异常崩溃恢复路径，不阻断 `can_start` |

### 7.3 成本

- 正常路径**净负成本**（减少 2–6 次文件/目录 `fsync` 与 2 次外部子进程启动）。
- 仅在首次调用 `resolveBinderShellCommandMethod()` 时产生一次极轻的反射查找（进程级缓存），以及最多 2 条 30s 空闲回收的守护线程（`BINDER_INPUT_POOL`）。
- 额外内存开销：`sessionState` 新增 3 个标量字段（< 100 B）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `TestSessionUIAnchorSkipsHotPathPersistSync`（Go `internal/engine`） | 同一活动会话连续执行 3 次 `act(tap)` 与 1 次 `act(text)`（focus+write+submit），`Store.Save` 在 UI 派发路径仅调用 **1 次**（首次 `may_dispatch` 锚定），后续热路径 `0` 次调用；所有动作返回 `OutcomeExecuted` 且不误挂 `durabilityRecoveryLocked` |
| `TestActiveSessionOtherSavePreservesUIAnchor`（Go `internal/engine`，**反向对照**） | 第 1 次 `tap` 完成后（内存 `e.ui.State == terminated`），插入一次触发 `persistSync` 的 `shell`/`app` 写盘，断言磁盘快照仍保持 `record.UI.State == "may_dispatch"`（去掉 `ledgerRecordLocked` 锚点保护后该用例必红） |
| `TestUnknownReceiptAndRetiredLateReceiptAlwaysPersistSync`（Go `internal/engine`） | 活跃期遇到 `DispatchUnknown` 必同步落盘 `unknown` 并清除 `UIAnchorDurable`（随后下一次 `act` 必重新同步写 `may_dispatch`）；在途动作遇 STOP 退休后迟到 `terminated` 回执必同快照原子落盘 `terminated` 与 `execution_recheck_required=true` |
| `TestLedgerUnsafeForcesReanchorAndRefusesDispatch`（Go `internal/engine`） | 已锚定会话若 `e.ledgerUnsafe` 变为 `true`，下次 UI 派发必强制重新 `persistSync`，失败则返回 `503 device_unavailable` 且零设备调用 |
| `TestUITerminalWriteFailurePreservesExecutedOutcome`（Go `internal/engine`，更新） | 当账本写盘失败置 `e.ledgerUnsafe=true`（例如 `act` 完成后或并发写盘失败）时，不改写已确认的 `OutcomeExecuted`，且首次结果、`status(P)` 与 `status({})` 正确投影 `durabilityRecoveryLocked` 与 `ledger_unavailable` |
| `TestUnknownAndRetiredReceiptWriteFailureRetainsState`（Go `internal/engine`） | 在确实触发 `recordUIReceipt` 同步落盘的两条路径（退休会话迟到 `terminated` 回执落盘失败；活跃会话 `unknown` 回执落盘失败）中，保留真实内存终态（`r.ui.record.State == terminated` + `r.cleanup.Execution == confirmed`，或 `e.ui.record.State == unknown` + `OutcomeUncertain`）并正确置 `e.ledgerUnsafe=true` 与投影 `ledger_unavailable` |
| `ShizukuRulesTest.binderInputSpecs`（Java JVM，**反向对照**） | 校验 `tap`/`swipe`/`keyevent`/`keycombination` 合法命令剥离首参生成 `BinderInputSpec("input", args)`；非法坐标/越界时长/非法键名/重复或乱序修饰键/含换行与 NUL/非 `input` 命令一律返回 `null`（去掉 `resolveBinderInputSpec` 对 `parseInput` 的复用或放宽校验必红） |
| `ShizukuBinderInputRunnerTest`（Java JVM，`android-control/test.ps1` 注册） | 覆盖：正常返回 `0` 与非零/负数/越界退出码按 POSIX 归一化（`-1→255`、`256→1`、`1→1`）；`onReceiveResult` 早于/晚于 `invoke` 返回两种时序及防丢失唤醒；`PRE_DISPATCH_FAILED` 返回可回退状态；`CALL_FAILED` / 超时 / 中断返回不可回退 `RESULT_UNKNOWN` |

全量回归由主代理亲自执行：`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、`go vet ./...`、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、`scripts/generate-version.ps1 -Check`、`git diff --check`。

### 8.2 实机/系统级

按 `AGENTS.md` 第 19 条默认发布交付范围，在真机 Redmi `24117RK2CC`（Android 16，保留 App 私有数据）执行：

1. **构建与清单核验**：运行 `scripts/build-release.ps1` 与 `scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`，并同源构建替换 Windows 主机 `build/mcp-probe.exe`（`scripts/build-host-tools.ps1` + `-VerifyOnly`）。
2. **单 APK 同签名覆盖安装**：`adb install -r build/release/control.apk`，核验 `firstInstallTime` 不变、原接入密钥与私有数据保留、`/health` 返回 `0.62.0` / 契约 `47`。
3. **变更最小实机闭环（虚拟屏）**：
   - `start` → `app.open(com.android.settings)` → 连续 `act(tap)` / `act(key)` / `act(key + modifiers)` / `act(swipe)` / `act(scroll)` / `act(long_press)` / `act(text)` → `end` 清理至 `cleanup=complete`、`can_start=true`；
   - 对比记录同机 0.61.0 基线与 0.62.0 的 `act` 实测耗时（仅作真实数据记录，不设卡死门槛）；
   - 验证在途动作触发 STOP / `end` 后无死锁、收尾正常完成；验证空虚拟屏下 `act(tap)` / `act(key)` 均正常返回 `outcome=executed`。
4. **Windows 独立探针验证**：使用新构建的 `build/mcp-probe.exe` 经双端口 `adb forward`（`18881→18880`、`18883→18882`）独立验证手机 HTTP MCP，取得 `RESULT PASS`。
5. **责任边界**：依赖 Agent 宿主的配置与重连留由用户处理，记录中明确区分磁盘替换、独立进程验证与依赖方切换。

### 8.3 记录

实现提交并完成真机与独立探针验证后，写入 `maintenance/verification/session-ui-ledger-anchor-and-binder-input.md`，注明实现提交、环境、完整命令、真实结果、对比数据与未覆盖项。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 优化范围 | 本次仅落 C2 + D1，暂不做批量执行协议 |
| C 层方案 | C2：活动会话首次 UI 派发前同步落盘 `may_dispatch` 锚点，活跃期后续正常 UI 热路径 0 次同步 `fsync`，终结/撤权/退休/`unknown` 同步落盘；账本保持 v5 |
| D 层方案 | D1：`ShizukuUserService` 内直调 `"input"` 系统服务 `IBinder.shellCommand`，严格仅在零副作用前失败回退 `/system/bin/input` |
| D 层命名风格 | 与 `BinderDumpSpec` / `resolveBinderDumpSpec` / `BINDER_DUMP_POOL` / `tryRunBinderDump` / `BinderDumpTask` 保持完全对偶命名 |
| 版本与契约 | `contract_version` 维持 `47`；发版推进 `release_version=0.62.0`、`android_version_code=64` |
| 发布交付范围 | 遵循 `AGENTS.md` 第 19 条默认三项交付（单 APK 覆盖安装保留数据、最小实机闭环、Windows `build/mcp-probe.exe` 替换与独立双端口验证） |

### 9.2 未决

无悬空未决项。所有范围、命名、语义边界与验证口径已在讨论阶段对齐，待独立审阅收敛并经用户确认后实施。

---

## 10. 实施顺序

1. **版本与准备工作**：确认工作树干净，按 `HEAD` 复核目标行号。
2. **并行实现 C2 与 D1**：
   - **步骤 2A（Go 引擎 C2）**：修改 `internal/engine/{engine.go,control.go,ui_execution.go}` 并补齐/更新 `internal/engine/ui_execution_test.go`。
   - **步骤 2B（Android Shizuku D1）**：修改 `ShizukuServiceRules.java`、`ShizukuUserService.java` 与 `android-control/test.ps1`，新增 `ShizukuBinderInputRunner.java`、`ShizukuBinderInputRunnerTest.java`，补齐 `ShizukuRulesTest.java`。
3. **版本生成与正式文档同步**：更新 `release/versions.json`、运行 `scripts/generate-version.ps1`，同步 `docs/{architecture.md,release.md,interface.md,control-protocol.md,runbook.md,benchmark.md}` 与 `README.md`。
4. **独立只读文档审计（`AGENTS.md` 第 15 条）**：在提交前交独立只读 subagent 审查 `docs/`，收敛至 `CLEAN`。
5. **主代理亲自执行全量测试与交叉构建**：运行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、`go vet ./...`、`linux/arm64` 构建、`generate-version.ps1 -Check` 与 `git diff --check`。
6. **实现提交（提交 1）**：提交源码、测试、版本生成文件与 `docs/`（提案此时保持“提案，未实现”）。
7. **构建、真机覆盖安装、最小闭环与 Windows 独立探针验证**：完成三项发布交付并记录真实实测数据。
8. **归档与验证记录（提交 2）**：移入 `maintenance/proposals/implemented/`、重写相对链接、补写 §11 与 `maintenance/verification/session-ui-ledger-anchor-and-binder-input.md`、按需更新 `maintenance/status.md` 后单独提交。

---

## 11. 实现结果（归档时补写）

实现提交：`61191b2615888effe722956686c21dffebe3ca00`。
实现与验证记录：[session-ui-ledger-anchor-and-binder-input.md](../../verification/session-ui-ledger-anchor-and-binder-input.md)

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 会话锚点内存字段与复用条件 | `internal/engine/engine.go` 的 `sessionState.UIAnchorDurable`/`UIAnchorDisplayGen`/`UIAnchorIdentity`；`internal/engine/ui_execution.go` 的 `beginUIDispatchStage` |
| 首派发同步写、活跃期热路径 0 写 | `ui_execution.go` 的 `anchorValid` 快路径；验证用例断言三连 `tap` 与复合 `text` 的总 `Store.Save` 次数为 `1` |
| `unknown`/会话结束/退休迟到回执落盘 | `ui_execution.go` 的 `recordUIReceipt` `needPersist` 分流、`retiredOwnsUITokenLocked`、`persistUIReceipt` |
| 活动会话快照锚点投影 | `internal/engine/control.go` 的 `ledgerRecordLocked` 只改写序列化副本，不改内存真实终态 |
| 撤权与退休同状态转换 | `control.go` 的 `bindStopLocked`/`onAppInstanceChangedLocked`；`internal/engine/engine.go` 的租约过期；既有 `end`/显示丢失/设备断开/启动中止路径保持同锁退休 |
| 退休迟到回执的复核义务同锁发布 | `ui_execution.go` 在 `recordUIReceipt` 首锁内递增 `cleanup.evidenceRevision` 并置 `needsExecutionRecheck` |
| D1 白名单与参数剥离 | `android-control/.../ShizukuServiceRules.java` 的 `BinderInputSpec`/`resolveBinderInputSpec`，复用 `parseInput` |
| D1 状态机与直调接线 | `ShizukuBinderInputRunner.java`；`ShizukuUserService.java` 的 `BINDER_INPUT_POOL`/`resolveBinderShellCommandMethod`/`tryRunBinderInput`/`BinderInputTask`/`run("command", ...)` 接入 |
| 零副作用前回退、跨界不回退 | `tryRunBinderInput` 仅在服务/反射方法不可用、`/dev/null` 打开失败、池拒绝等本地失败返回 `FALLBACK_TO_PROCESS`；远端异常、超时、中断返回 `RESULT_UNKNOWN` |
| 版本源与生成产物 | `release/versions.json`（`0.62.0`/`47`/`64`，基线 `bf426f0`）；Go/Java/XML/Manifest 生成文件 |
| 测试 | `internal/engine/ui_execution_test.go` 新增锚点/热路径/写失败/STOP 同锁退休/`ledgerUnsafe` 重锚用例；`ShizukuRulesTest.binderInputSpecs`；`ShizukuBinderInputRunnerTest`（时序/截止准入/超时/中断/退出码）；`android-control/test.ps1` 注册 |
| 正式文档与 README | `docs/architecture.md` 的直调与耐久说明；`docs/release.md`/`docs/interface.md`/`docs/control-protocol.md`/`docs/runbook.md`/`docs/benchmark.md` 与 `README.md` 的 `0.62.0`/vc `64` |
| 实机与探针 | 同签名覆盖安装保留数据、虚拟屏最小闭环、D1 子进程差分追踪、双清单 Windows 独立探针 `RESULT PASS`；见验证记录 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 远端异常是否可回退 | 提案 §4.2 第 5 类把 `InvocationTargetException` 根因 `SecurityException`/`UnsupportedOperationException` 列为零副作用前失败。实现收紧为：仅 `IllegalAccessException`/`IllegalArgumentException` 等本地反射准入失败可回退；所有远端 `InvocationTargetException` 统一按调用失败/`RESULT_UNKNOWN` 处理，不回退。理由：远端异常类型不能证明输入尚未开始；AOSP `InputManagerService` 重写 `onShellCommand` 后不经过 `Binder` 基类 UID 检查，按异常类型回退存在二次点击风险。该收紧由独立实现审核提出并在真机差分中确认直调路径生效。 |
| 撤权-退休快照窗口 | 提案只要求“会话终结/撤权/退休时持久化精确终态”。实现进一步把 `STOP`、租约过期、App 实例变更也改为与撤权同一状态转换内 `retireLocked`，关闭任意并发保存可能同时丢掉活动会话与退休记录的窗口；`STOP` 响应仍不等待 I/O。 |
| 迟到回执复核义务的发布时机 | 提案描述由 `persistUIReceipt` 与终态同快照原子落盘。实现在 `recordUIReceipt` 首个锁内提前递增退休清理的证据版本并置 `needsExecutionRecheck`，`persistUIReceipt` 仍负责同步写盘与重试；这样两次加锁之间发生的无关保存也不会落下缺少复核义务的终态。 |
| D1 截止语义 | 提案伪代码只描述等待双事实。实现新增 `beginInvoke(deadline)`：等待方超时/中断后，尚未开始的 worker 不得再 `invoke`；完成判定使用第二项事实的到达时刻，若晚于 `deadline` 则返回 `TIMED_OUT`，即使等待线程晚唤醒也在事实按时到达时判成功。 |
| 未执行项 | 提案非目标中的批量执行协议、`IInputManager.injectInputEvent`、AF_UNIX 桥协议与 `u2.jar` 改动均未执行；本提案范围内其余条目均已落地。 |

---

## 附：本提案不改变的事项

- `/api/*` 全部请求/响应字段、错误码、`error.details` 白名单、14 个 MCP 工具与 `contract_version=47`；
- `recovery-ledger.json` 账本格式版本 v5、容量预算与 `internal/store` 的原子双 `fsync` 落盘实现；
- `O` 单向消费、认领后 Tier 1–5 现场目标重验、后置 `SettlePolicies` 收敛采样策略与手势三帧判稳算法；
- `ShizukuU2Main`、固定制品 `u2.jar` / `applist.dex`、AF_UNIX 桥协议及 `IShizukuUserService.aidl` 签名；
- `STOP` 不等待、5 秒逻辑交接、单工作位无队列、虚拟屏隔离与任务软所有权规则；
- 批量执行协议（本提案刻意不包含，留待后续独立讨论）。
