# 提案：在 Shizuku 后端接通应用生命周期与受管 shell

状态：已实现（最后实现提交 `f9fa8528b109d49d97bc5bd7736c428779321eec`，2026-12-02）；实机验证范围与未执行项见 §11.2。
实现与验证记录：[06 应用生命周期与受管 shell 验证记录](../../../verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)。
基线提交：`892e438`（分支 `master`，2026-12-02）；前置 04（实现提交 `6be3970` + 失联修复提交 `a138322`，见[04 验证记录](../../../verification/shizuku-self-deploy/04-shizuku-device-backend.md)）与 05（实现提交 `b2f4749`，见[05 验证记录](../../../verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)）均已归档并完成相应验证。
适用范围：04 的 Shizuku 设备后端、05 的虚拟屏身份与收尾边界，以及现有 `app`、`shell` 契约。
影响范围：`internal/android`、`internal/android/shizuku`、`cmd/device-service/config.go`、`android-control/build.ps1` 与控制 App/UserService 的任务、权限、制品与受管 shell 适配，`internal/engine` 的 Shizuku 门禁解除、清理/壳代次绑定、强停准入和恢复，受控测试目标及相关正式文档。
契约（`/api/*` 字段与 `contract_version`）：沿用现行 `contract_version = 37`（不改 `/api/*` 请求与响应结构，仅调整 Shizuku `app.kill` 能力检查与非 STOP 派发前通道失联映射 `503 device_unavailable`）。`shell(root=true)` 在无 root 后端沿用 `409 root_unavailable`。

本文定位以基线为准。代码开工依赖[04 设备后端](04-shizuku-device-backend.md)，虚拟屏实机验收依赖[05 虚拟屏与预览](05-shizuku-virtual-display-and-preview.md)。开工前已核对两份提案已交付的接口和证据，并按 2026-12-02 开工讨论共识与审阅意见修订。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

## 0. 摘要

将应用查找、启动、任务迁移、关闭和强停接到已授权的 Shizuku 执行通路。应用强停以实际能力、准确的目标身份和既有安全门禁为准。普通受管 shell 继续复用引擎的单次授权、固定 runner、输出边界和恢复事实。两条路径分别验收，汇总后交给 07。

## 1. 问题

### 1.1 现象与代价

当前应用任务原语大多已经用普通 Android shell 执行。`app.kill` 的引擎准入仍要求 root，进程身份读取也有 root 退路。受管 shell 的固定 runner 可以用 shell 身份运行，但制品写入、输出和存活探测与 ADB 路径绑在一起。同时 04 与 05 在引擎层仍保留着 `501 unsupported_feature` 与清理跳过门禁，且后台壳/清理路径未绑定 Shizuku `TransportGeneration`。接入新的执行通道后，必须分别确认许可、代次、任务与进程身份、是否派发和是否真的终止。

### 1.2 证据链

- `app` 的 `find/list/open` 主屏、虚拟屏共享，`claim/handoff/close/kill` 在主屏模式静态拒绝（`appModeGuardLocked` 现位于 `app.go:147-160`）。当前 `app.go:70-82` 与 `app.go:156-158` 仍对 `ShizukuBackend` 拦截并返回 `501 unsupported_feature`（`app_shizuku_test.go:10-40` 当前断言该拒绝）。任务迁移在派发前保存迁移责任并重验原任务；关闭只构建已确认移除的 `owned` 任务所对应的关闭资格。 [app.go:70-82](../../../../internal/engine/app.go#L70-L82) · [app.go:147-160](../../../../internal/engine/app.go#L147-L160) · [app_shizuku_test.go:10-40](../../../../internal/engine/app_shizuku_test.go#L10-L40) · [app_transfer.go:417](../../../../internal/engine/app_transfer.go#L417) · [app_close.go:179](../../../../internal/engine/app_close.go#L179)
- 强停实际派发一次 `am force-stop --user <id> <pkg>`（本身不走 `su`）。全引擎仅两处调用 `RootAvailable`（`app_kill.go:351-354` 与 `engine/shell.go:270-278`，其中实际调用位于 `engine/shell.go:272`）。现有 `killGuard` 检查任务归属、前台服务、播放、root、执行身份、安装身份和进程清单，在认领 O 前与派发前各执行一次。另 `app_kill.go:103-106` 目前对所有 `DispatchNotDispatched` 一律返回 `409 control_revoked`；且注意 `e.workRevoked(work)` 在 Shizuku 断连（`CodeDeviceUnavailable`）与 STOP 时均返回 `true`，因此派发前全部路径（`app_kill.go:103-106, 144, 266-280, 321, 351-354`）在拆分 STOP 与断连时必须排除 `device_unavailable`/断连撤权。`app_kill_v31_test.go:631-651` 当前在未撤权 `DispatchNotDispatched` 下断言 `CodeStopped`，实施时必须同步更新。 [app_kill.go:23](../../../../internal/engine/app_kill.go#L23) · [app_kill.go:103-106](../../../../internal/engine/app_kill.go#L103-L106) · [app_kill.go:266-280](../../../../internal/engine/app_kill.go#L266-L280) · [app_kill.go:318-354](../../../../internal/engine/app_kill.go#L318-L354) · [app_kill_v31_test.go:631-651](../../../../internal/engine/app_kill_v31_test.go#L631-L651) · [force_stop.go:33](../../../../internal/android/force_stop.go#L33)
- `PackageProcesses` 用完整 Android 用户 UID 过滤进程，并核对 PID 与 `start ticks`。直接读取未覆盖的 PID 时，`readTicksBatch`（`process.go:258-271`，pass 2 在 `:264-271`）与 `runProcScript`（`process.go:305-314`）当前拼装 `/bin/sh` 片段并自动补跑一轮 `su -c`；Shizuku 无 shell 通道且无 root，必须改用结构化读取并跳过 `su` 退路，保持缺字段即 `ReadFailed=true` / 未知。 [process.go:87](../../../../internal/android/process.go#L87) · [process.go:246-314](../../../../internal/android/process.go#L246-L314)
- AOSP 的 Android shell 声明 `FORCE_STOP_PACKAGES`。在 OnePlus PKR110（Android 16 / API 36，2026-12-02 只读快照）上，包管理器确认 `com.android.shell` 持有 `FORCE_STOP_PACKAGES`、`INTERACT_ACROSS_USERS_FULL` 与 `INTERACT_ACROSS_USERS`；同仓库 `android-control/test-target/` 已提供受控测试夹具 `com.mobileuse.probe`（包含 `ProbeActivity`、`ProbeSecondActivity`、`ProbeRemoteActivity`、`ProbePlaybackService`）。项目建立的 Shizuku 连接下的实时权限检查结果与三方 `untrusted_app` `/proc/<pid>/stat` 读取仍在本阶段实机验证。 [AOSP Shell Manifest](https://raw.githubusercontent.com/aosp-mirror/platform_frameworks_base/android-16.0.0_r3/packages/Shell/AndroidManifest.xml) · [AOSP ActivityManagerService](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/services/core/java/com/android/server/am/ActivityManagerService.java)
- `Shell` 先确认 O/P 所在会话（`engine/shell.go:232`），当前在 `engine/shell.go:251-258` 拒绝 Shizuku `root=true`（`409 root_unavailable`）并将全部 Shizuku `root=false` 拦截为 `501 unsupported_feature`（`:256-257`），随后在 `:272` 检查 `RootAvailable`，保存 runner 归属（`:326` 置为 `ShellDispatched`）后再进入可能派发的边界。命令经 stdin 写入受管目录（`android/shell.go:31-32` 使用 `/data/local/tmp/mobile-use-shell-runner.sh` 与 `/data/local/tmp/mobile-use-shell/<runID>`）。设备侧 runner 以进程组运行，有启动、结算、输出证据和独立的时限监管；`EnsureShellRunner`、`PrepareManagedShell`（`:136`）与 `ReadManagedShellOutput`（`:254`，现行走 `adb exec-out dd`）在 Shizuku 下须切换到 04 有界字节流通道与结构化原语。 [engine/shell.go:232](../../../../internal/engine/shell.go#L232) · [engine/shell.go:251-278](../../../../internal/engine/shell.go#L251-L278) · [engine/shell.go:326](../../../../internal/engine/shell.go#L326) · [android/shell.go:31](../../../../internal/android/shell.go#L31) · [android/shell.go:114](../../../../internal/android/shell.go#L114) · [android/shell.go:254](../../../../internal/android/shell.go#L254) · [shellrunner.sh:15](../../../../internal/android/shellrunner.sh#L15)
- 对照 `892e438` 源码已实锤一组受管 shell 存活、终止与同类引擎/清理缺陷（开工时按缺陷流程先红复现修复）：
  1. `android/shell.go:357-376` 的 `shellIdentityAlive` 返回二值 `bool`，把传输失败/非零退出/解析失败一律当作 `false`（已消失），`[ -r /proc/$pid/stat ]` 混淆 `EACCES` 与 `ENOENT`，使用 `awk '{print $22}'` 遇含空格 `comm` 会错位解析失败（对照 `process.go:344` `parseStartTicks` 从最后 `')'` 后切片），且未按注释校验 `boot_id` 也未检查受管 `PGID` 进程组；
  2. `android/shell.go:266-334` 的 `TerminateManagedShell` 在升级 `kill -KILL -PGID`（`:318`）前未复核 `(boot_id, PGID/identity)`，且 `finishTermination`（`:328`）写死 `Signal: "TERM"`；
  3. `android/shell.go:214-237` `InspectManagedShell` 的 `snapshot.Alive`（`:228`）仅测 `[ -d "/proc/$p" ]`，配合 `engine/shell.go:821-867` `confirmUnresolvedShell`（`InspectManagedShell` 位于 `:843`，`case !snapshot.HasStart || !snapshot.Alive:` 位于 `:851`）会在启动超时 `$dir/start` 尚未落盘（`!HasStart && !HasDone`）时直接放行屏障并 `rm -rf $dir`；同类问题同时存在于 `engine/shell_recovery.go:35-46` 与 `engine/retirement.go:672-675`（在 `!HasStart` 时未区分 `run.State == ShellPreparing` 与已进入 `ShellDispatched` 而一律按 `terminationNotStarted` 结案，并在 `!snapshot.Alive` 二值判死后关闭并调用 `RemoveManagedShell`，见 `retirement.go:696`）；
  4. `shellrunner.sh:47-54`、`:83`、`:99` 中 watchdog 在 `sleep 2` 后未复查 `$dir/done`/`$dir/exit` 或 `start_ticks` 直接发 `kill -KILL -$group`，`:83` 同样用 `awk '{print $22}'`，`:99` 等待循环仅看 leader `/proc/$pid` 可能漏掉同 `PGID` 存活子进程；
  5. 后台 shell 与清理路径缺失 Shizuku `TransportGeneration` 绑定：`engine/shell.go:676, 721, 732, 842`、`engine/shell_recovery.go:23`、`engine/retirement.go:665, 677, 695` 均使用无代次的 `context.Background()`/外层 `ctx`；`cleanup.go:278-282` 当前对 `ShizukuBackend` 置 `destructive := false` 跳过 `removeOwnedTasksIdentity`，且 `cleanup.go:545`（`removeRecoveryTasks`）、`readCleanupRecents`（`:730`）、`cleanupTaskList`（`:762`）、`cleanupLiveTasks`（`:767`）、`cleanupRemoveTask`（`:772`）均未绑定 `bindCleanupReadGeneration(ctx)`，在 Shizuku 下会因 `generation == 0` 被 `shizukuSessionFor` 拒绝（`CodeAvailability`）。
  - [android/shell.go:214-237](../../../../internal/android/shell.go#L214-L237) · [android/shell.go:266-334](../../../../internal/android/shell.go#L266-L334) · [android/shell.go:357-376](../../../../internal/android/shell.go#L357-L376) · [engine/shell.go:676](../../../../internal/engine/shell.go#L676) · [engine/shell.go:821-867](../../../../internal/engine/shell.go#L821-L867) · [shell_recovery.go:23-46](../../../../internal/engine/shell_recovery.go#L23-L46) · [retirement.go:665-698](../../../../internal/engine/retirement.go#L665-L698) · [cleanup.go:278-282](../../../../internal/engine/cleanup.go#L278-L282) · [cleanup.go:535-562](../../../../internal/engine/cleanup.go#L535-L562) · [cleanup.go:730-775](../../../../internal/engine/cleanup.go#L730-L775) · [shellrunner.sh:47-99](../../../../internal/android/shellrunner.sh#L47-L99) · [接口说明](../../../../docs/interface.md#post-apishell)
- 04 桥接、打包与设备执行器尚存 5 项基线缺口：
  1. `shizukuArtifactTransport.PushFile`（`shizuku.go:705-707`）硬性拒绝 `u2.jar` 之外的路径，且 `android-control/build.ps1:269, 453`、`ShizukuDevelopment.java:127, 186, 680`、`ShizukuDevelopmentConfig.java:109` 与 `cmd/device-service/config.go:44, 106-109` 尚未打包/解压/传递 `third_party/android-applist/applist.dex`；
  2. `listener.go:645-654` 与 `AppShizukuBridge.java:256-259` 仅允许 `KindPushU2` 携带上传 `payload`（`Size > 0`），尚无面向 `push_artifact` 与 `shell_prepare` 的通用有界上传帧；
  3. `ShizukuUserService.parseCommand`（`ShizukuUserService.java:304-343`）尚未放行应用任务/强停/包身份/进程与 `sha256sum` 校验命令，且 `IShizukuUserService.aidl:16-32` 事务号 `1..6` 与 `16777114` 已冻结；
  4. `BridgeFrames.java:25, 69-80, 95-102` 的 `MAX_JSON_BYTES` 仍为 `4096`，低于 Go 侧 `bridge.go:41` 的 `maxReplyJSON = 8192`；
  5. 命令超时 `15_000 ms` 上限硬编码在全部 5 处位置（`shizuku.go:60, 596, 628, 1132`、`bridge.go:46` + `listener.go:636, 658-667`、`AppShizukuBridge.java:53, 456`、`ShizukuPrimitive.java:34, 325`、`ShizukuUserService.java:54, 134`），低于 `applist.go:27`（`20s`）、`launch.go:19`（`20s`）与 `foreground.go:83`（`2*15s = 30s`）调用方预算。
  - [shizuku.go:60](../../../../internal/android/shizuku.go#L60) · [shizuku.go:596-628](../../../../internal/android/shizuku.go#L596-L628) · [shizuku.go:705-707](../../../../internal/android/shizuku.go#L705-L707) · [shizuku.go:1132](../../../../internal/android/shizuku.go#L1132) · [bridge.go:41-46](../../../../internal/android/shizuku/bridge.go#L41-L46) · [listener.go:636-667](../../../../internal/android/shizuku/listener.go#L636-L667) · [BridgeFrames.java:25-102](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/BridgeFrames.java#L25-L102) · [AppShizukuBridge.java:53-456](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L53-L456) · [ShizukuPrimitive.java:34-325](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java#L34-L325) · [ShizukuUserService.java:54-134](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L54-L134) · [IShizukuUserService.aidl:16-32](../../../../android-control/shizuku/src/main/aidl/com/mobileuse/vnext/shizuku/IShizukuUserService.aidl#L16-L32) · [config.go:44-109](../../../../cmd/device-service/config.go#L44-L109) · [build.ps1:269](../../../../android-control/build.ps1#L269)

### 1.3 为什么直觉会出错

`FORCE_STOP_PACKAGES` 获准只说明可以尝试经系统接口派发，目标归属和用户身份仍要由引擎核对。强停命令返回零只说明该命令成功，后验任务、进程和重启仍分别看证据。受管 shell 的 PID 读不到也可能是通信或权限故障。仅凭空输出、父进程退出或发过信号，不能证明原进程组已结束；同样在 Shizuku 下若不绑定当前连接 `TransportGeneration`，后台收尾与任务清理会在入桥前即被当作无代次调用拒绝。

## 2. 目标与非目标

- 解除引擎对 Shizuku `app`（`find/list/open/claim/handoff/close/kill`）和 `shell(root=false)` 的 `501 unsupported_feature` 门禁，按 04 的执行模型与 05 的显示代次接通应用生命周期、清理与普通受管 shell。
- 让 `app.kill` 在 Shizuku 下使用可确认的强停能力和完整目标证据；沿用普通 ADB 后端的现行 root 默认门禁。
- 让 `shell(root=false)` 在 UID 2000 的 Android shell 下经固定 runner 执行、退出、超时和恢复；需要 root 的请求继续明确拒绝。
- 阶段范围限于应用生命周期和受管 shell。复用现有工具表面、账本和显示策略，07 继续负责正式安装、升级和整组发布。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 维持无 root 模式的功能缺口 | 无 root 继续拒绝强停，受管 shell 留到以后 | 实现量最低 | 失去现行应用和命令工作流 |
| R2 在 UserService 内重写任务和命令生命周期 | 将任务保护与 runner 状态放入 Java | 适配接线较少，引擎与 App 需要同步更多状态 | 两端可能分别授权、认领或清理同一资源 |
| R3 复用引擎与 runner，替换能力和传输 | 按 04 的原语边界读取权限与事实，继续在 Go 管归属、派发和恢复 | 需要验证精确用户、进程可见性、回执和停止证据 | ROM 不提供某项证据时只能保守拒绝或保留未知 |

选 R3。应用和受管 shell 都复用同一执行通路，各自保持引擎的授权、回执和验证规则。

## 4. 判据

### 4.1 应用查询、任务生命周期与清理

| 调用 | 必须保持的判据 |
| --- | --- |
| `find/list/open` | 取消 `app.go:70-82` 的 Shizuku `501 unsupported_feature` 门禁；`android-control/build.ps1` 随包打入并校验 `assets/shizuku/applist.dex`，`ShizukuDevelopment.java` 解压并经 `ShizukuDevelopmentConfig.java` 传入 `applist_dex_path`，`cmd/device-service/config.go` 在 Shizuku 后端默认/放行 `AppListDexPath`。`ShizukuUserService` 通过 `ProcessBuilder("/system/bin/app_process", "/system/bin", "com.mobileuse.applist.AppList")`（`CLASSPATH=<remotePath>` 环境变量、丢弃 stderr，不经过 `/system/bin/sh -c`，参照 `ShizukuUserService.java:209-214` 的 `startU2` 模式）执行发现。`open` 只对现行模式允许的目标派发，按实时 landing、显示代次和前台证据登记结果；主屏共享会话保留原用户任务规则。 |
| `claim/handoff` | 取消 `app.go:156-158` 的 Shizuku `501` 门禁；继续验证来源显示、单叶 root task、准确的用户与任务身份。受管迁移责任先落账。迁入为借用，归还只解绑原任务。缺少迁移结果时保留该次责任及收尾事实。06 维持 `app_transfer.go` 对 `DispatchNotDispatched` 的现有错误码（`409 task_move_unconfirmed`）。 |
| `close` | 取消 `app.go:156-158` 的 Shizuku `501` 门禁；按原目标集合、归属和 `allow_borrowed` 规则校验。逐项记录任务是否移除。仅在同一会话及代次确认关闭的 `owned` 任务可建立关闭资格。06 维持 `app_close.go` 对 `DispatchNotDispatched` 的现有错误码（`409 control_revoked`）。 |
| 虚拟屏准入与收尾 | `claim/handoff/close/kill` 保持虚拟屏门禁（同步更新 `app_shizuku_test.go` 断言）。所有目标通过 05 的精确显示与代次核验。在 `ShizukuBackend` 恢复 `cleanup.go:278-282` 的 `removeOwnedTasksIdentity`，并为 `cleanup.go:545`（`removeRecoveryTasks` 改经 `cleanupRemoveTask` 或显式绑定）、`readCleanupRecents`（`:730`）、`cleanupTaskList`（`:762`）、`cleanupLiveTasks`（`:767`）、`cleanupRemoveTask`（`:772`）统一绑定 `bindCleanupReadGeneration(ctx)`。旧任务号被复用、转移中或归属不明时按原拒绝或未确认处理。 |

App 与 UserService 提供设备事实和命令回执。任务和关闭资格的登记、撤销及结果发布继续由 Go 引擎负责。

### 4.2 `app.kill` 能力与派发

1. 在 `engine.Device` 新增 `ForceStopAvailable(ctx context.Context, androidUserID int) (bool, error)`，在两次 `killGuard`（`app_kill.go:351-354`）中替换原有的 `RootAvailable` 调用。ADB 后端委托 `RootAvailable(ctx)`，不可用时沿用 `409 root_unavailable`（`CodeRootUnavailable`）。在 Shizuku 路径，同一已认证连接每次调用必须实时向当前代次 `ShizukuUserService`（零跨代次缓存）发起只读 `check_force_stop` 查询：在清除调用者身份（`Binder.clearCallingIdentity()`）后通过 `ServiceManager.getService("package")` 反射调用 `IPackageManager.checkUidPermission("android.permission.FORCE_STOP_PACKAGES", Process.myUid())`；当目标 `androidUserID != Process.myUid()/100000` 时，叠加要求 `INTERACT_ACROSS_USERS_FULL` 或 `INTERACT_ACROSS_USERS`。若 Android 16 实机阻止该系统接口反射，须记录实机阻断证据并在实机验证后降级为 `context.checkPermission(perm, Process.myPid(), Process.myUid())`（须在 UserService 持有构造函数传入的 `Context`）。UID 2000、用户已同意 Shizuku 或样机曾经成功都不足以替代本次核验。
2. 保留控制 App 排除及同包他屏任务防护。保持「全设备同包任务盘点 → owned 或匹配的有效关闭资格 → 未释放迁移保护 → 前台服务与播放 → 安装、用户、boot、PID 和 start ticks」的原有判据。`allow_stop_playback` 继续只放行有证据的在播或前台服务状态，未知仍拒绝。关闭资格维持原 5 分钟规则及撤销条件。
3. 进程清单限定经包管理器验证的完整用户 UID。Shizuku 路径在 `readTicksBatch`（`process.go:258`）中改用结构化、无 shell 的 `proc_stat <pid>...` 原语（由 `ShizukuUserService` 在 Java 内直接读取 `/proc/<pid>/stat`，不经过 `/system/bin/sh -c`），同时在 `readTicksBatch` pass 2（`:264-271`）与 `runProcScript`（`:306`）中对 `backendShizuku` 跳过并拒绝 `su -c` 补读，任一目标 PID 或必要进程身份不可读时即保持 `ReadFailed=true` / 未知、零强停。原 ADB 的 root 补读继续由对应后端执行。进程正常增减沿用现有处理，最终记录派发前的 `target_pids`。
4. Shizuku 权限、用户范围或能力在认领前不可确认时，映射为 `503 device_unavailable`（`CodeDeviceUnavailable`），保留 O；认领后、派发前重验失败时按现有已认领而未执行语义收口。`app_kill.go` 全部派发前路径（`:103-106`、`144`、`266-280`、`321` 与 `:351-354`）保持一致的 STOP 与断连分流口径：仅当属于 STOP 或活跃撤权且**排除** `device_unavailable`/断连撤权时返回 `409 control_revoked`（`CodeStopped`）；其余派发前通道/传输不可用（含 Shizuku 断连引发的撤权及非 STOP 取消导致的能力读断连）统一返回 `503 device_unavailable`。原动作、连接代次、目标用户及安装身份最终重验后，最多提交一次包级强停。
5. 「完整退出码为零并在有效工作窗口确认」沿原 `executed` 判据。非零退出或派发后断连按现有强停不确定口径处理，不自动重发。后验任务和进程可分别已知、仍存活、已重启或未知，保留已确认的命令事实。

### 4.3 受管 shell 的授权、运行与输出

- 解除 `engine/shell.go:256-257` 对 Shizuku `root=false` 的 `501 unsupported_feature` 拦截；`root=true` 在 Shizuku 无 root 路径继续于 `engine/shell.go:251-255` 返回 `409 root_unavailable`（发生在写 runner 制品、命令文件或开始执行之前），并在 `StartManagedShell`、`TerminateManagedShell` 与 `RemoveManagedShell` 入口对 `backendShizuku && root` 做纵深防御式入桥前拒绝。普通 ADB 仍使用其现有显式 root 路径。
- `root=false` 经 UID 2000（`u:r:shell:s0`）复用 `/data/local/tmp/mobile-use-shell-runner.sh` 与 `/data/local/tmp/mobile-use-shell/<runID>` 运行当前固定 runner（`command` 保持 `chmod 600`），保持 `shellrunner.sh` `version=1` 与 `start_v1`/`done_v1` 协议及账本字段不变。04 桥接与 `ShizukuUserService` 扩展：
  - 扩展 `listener.go`（`validateRequest`、`writeRequest`）与 `AppShizukuBridge.java`（`handleCall`、`validParameters`）支持在 `push_u2`、`push_artifact` 与 `shell_prepare` 携带受控二进制 `payload`（`Size > 0`），并将 `BridgeFrames.java:25, 69-80, 95-102` 拆分为请求 JSON 上限 `4096` 与回复 JSON 上限 `8192`；
  - 固定制品推送通道 `push_artifact` 覆盖 `applist.dex` 与 `shellrunner.sh`（`EnsureShellRunner` 从 `//go:embed shellrunner.sh` 通过字节/`io.Reader` 辅助函数推送；写临时文件、`O_NOFOLLOW`、`fsync`、原子重命名、SHA-256 与字节长度校验，runner 设为 `chmod 0755`，并在 `parseCommand` 放行 `sha256sum /data/local/tmp/mobile-use-shell-runner.sh` 与 `applist.dex` 路径）；
  - 结构化受管 shell 原语：`shell_prepare`（有界 `payload` 经 `ParcelFileDescriptor` 管道写入命令字节，上限 `65536` 字节覆盖 `4096` 个 UTF-8 码点最大 `16384` 字节，经临时文件原子落盘为 `chmod 0600` `$dir/command`，禁止经 argv 或单次 Binder 字符串传递）、`shell_start`（校验 runner 与 `$dir/command` 后以 `setsid /system/bin/sh ...` 分离拉起且标准输入输出错误全部重定向至 `/dev/null`）、`shell_inspect`（返回有界 `version`/`start`/`done`/`cmdpid`、实时 `boot_id` 与三态 PGID/身份探测）、`shell_read_output`（在 `ShizukuUserService` 内将 `$dir/output` 读取上限设为 `69632` 字节并以正常 EOF `exit_code=0` 返回，避免触发流溢出错误）、`shell_terminate`（三态校验后 `TERM` → 复核身份再 `KILL`，如实上报 `Signal`）、`shell_remove`（校验 UUID 后仅清理 `$root/$runID`）。
- 复用先落账、再跨可能派发边界的顺序。每个 P 最多交付一次运行尝试。准备失败与明确未启动按现有未执行路径处理。连接丢失但无法确定 runner 是否启动时保留 `uncertain/unknown`。
- 继续保持 O/P 只定位原会话的语义。普通 shell 不认领已有 O，也不补发观察。原始退出码、输出可得性和截断分别保留。自行 `exit 124` 仍是自然退出，真实监管超时还须具备终止证据。命令默认作用屏按现有 Android 语义，显式显示选择由命令本身承担。

### 4.4 终止、掉线与恢复

| 终止证据 | 处理 |
| --- | --- |
| 同一 runner 有可信自然退出和相应结算证据 | 返回实际退出码。后续输出读取失败走原 `shell.output_error`。 |
| 当前设备、boot 和该进程组身份可核对 | 独立有界收尾可尝试终止准确的组。升级信号前再次核对，完成后再确认组的终止。 |
| 已核对的旧设备进程组确实消失，或同一设备有可信的开机身份变化 | 按原恢复路径保留其终止/已消失事实。未知的退出方式和退出码继续未知。 |
| 通道中断、不可读、字段缺失、ID 已被其他实例占用且原组尚无法确认，或只能证明 leader 不见 | 保留未确认。只有已核验的目标组可收到补偿信号。 |

- Go 端将存活探测升级为 `alive` / `gone` / `unknown` 三态（在 `device.ShellSnapshot` 中表达，同步更新 `internal/engine/fake_shell_test.go:113-117`），综合校验 `boot_id` + leader `start_ticks`（复用 `parseStartTicks` 从最后 `')'` 后解析）+ 目标 `PGID` 存活成员（扫描 `/proc/[0-9]*/stat`），严格区分 `ENOENT` 与 `EACCES`/传输/解析异常。`TerminateManagedShell` 在 `TERM → KILL` 升级前复核 `(boot_id, PGID/identity)` 并如实记录终结信号（`TERM` / `KILL`）；同步修复 `confirmUnresolvedShell`（`engine/shell.go:851`）以及同类路径 `resolveRecoveryShellChain`（`engine/shell_recovery.go:35-46`）与 `resolveRetiredExecution`（`engine/retirement.go:672-675`）：当 `!HasStart && !HasDone` 时，仅当 `run.State == ShellPreparing`（在 `engine/shell.go:326` `shell.dispatch` 之前崩溃）才可得出 `terminationNotStarted`，而 `run.State != ShellPreparing` 时必须保留未确认且不删除 `$dir`（退休记录保留 `CleanupExecution = CleanupUnconfirmed` 且不阻塞新会话准入 `can_start`），也不再仅凭二值 `!Alive` 提前结案。
- 为全部引擎后台 shell 与清理路径补齐 Shizuku `TransportGeneration` 绑定：`engine/shell.go:676, 721, 732, 842`、`engine/shell_recovery.go:23`、`engine/retirement.go:665, 677, 695`（沿用 `bindCleanupReadGeneration` / `bindDeviceGenerationLocked` 模式），确保重连或恢复时按当前代次有界探测与收尾，不再因 `generation == 0` 失败。
- `shellrunner.sh` 保持 `version=1` 与现有 `start_v1`/`done_v1` 协议格式和账本字段不变，仅在脚本内部修掉含空格 `comm` 安全解析 `start_ticks`、等待循环关注受管 `PGID`、以及 watchdog 发 `KILL` 前复查 `$dir/done`/`$dir/exit` 与身份三处问题。
- 本阶段沿用引擎独立清理及 runner 设备侧时限。PID、PGID、启动 ticks 和 boot ID 应对应同一尝试，执行方须与已绑定的设备一致。通过 Shizuku 新代次恢复时，只允许对原目标重新核验和有界清理，原 P 的工作资格不会恢复。
- STOP 先关闭派发与原工作，清理不占用 STOP 返回。当前活动会话 `shell_pending` 按原截止窗口处理，撤权后仍按最多 5 秒逻辑交接。到界的未确认事实留在旧记录，目录处理继续服从原证据与有界预算。
- 受管组之外的脱离进程继续按现有 shell 能力边界处理。阶段验证只报告可证明的原受管链结果。

## 5. 算法

### 5.1 应用生命周期

1. 引擎解除 Shizuku `501` 门禁并按原有模式和 O/P 判据分配工作。依照本次目标读取任务、用户和显示代次。任务迁移与关闭分别保留原落账、派发边界与 `DispatchNotDispatched` 错误码；会话清理在 `ShizukuBackend` 恢复 `removeOwnedTasksIdentity` 并绑定代次。
2. 强停按两次 `killGuard` 调用 `ForceStopAvailable(ctx, androidUserID)` 完成能力与身份读取，并在 `readTicksBatch` 对 Shizuku 使用无 shell 的 `proc_stat` 原语且跳过 `su -c`。锁内只检查授权与归属，系统读写在锁外。验证通过后按指定用户和包提交一次强停。
3. 独立处理适配回执和后验任务/进程：`app_kill.go` 全部派发前路径统一按 STOP 撤权（`409 control_revoked`）与通道/断连失联（`503 device_unavailable`）分流；状态变化或 STOP 后只提交原工作允许的已证明事实，然后按现有规则完成记录和观察。

### 5.2 受管 shell

1. 确认可用会话、后端及请求权限（`root=true` 在 Shizuku 引擎入口与设备层前置拒绝）。写下 runner 归属，再由 04 有界通道按字节推送/校验固定 runner 并经 `shell_prepare` 流式落盘 `chmod 0600` 命令文件。
2. 经 `shell_start` 结构化原语分离启动一次，读取持久 runner 的 `start`、`done` 与上限 `69632` 字节的正常 EOF 输出。保留明确未启动和可能已启动的区别。
3. 逾期、STOP、重启恢复或退休清理时按当前代次与原 run ID 核对设备、boot 和进程组。基于已实锤的基线缺陷群先红复现，再将存活证据修复为 `alive` / `gone` / `unknown` 三态，同步修复 `TerminateManagedShell` 的 `KILL` 前身份复核与真实信号上报、`confirmUnresolvedShell`（`engine/shell.go:851`）与 `shell_recovery.go`/`retirement.go` 同类路径的 `!HasStart && !HasDone && run.State != ShellPreparing` 屏障保护，以及保持 `shellrunner.sh` `version=1` 和 `start_v1`/`done_v1` 格式不变的脚本内修。
4. 只有符合现有终止判据时确认结果。未确认时按原预算收口，交还逻辑位置并保留恢复证据。只回收已结算且有权处理的确切运行目录。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/engine/app.go`、`app_transfer.go`、`app_close.go`、`app_kill.go`、`cleanup.go`、`engine.go`、`fake_shell_test.go` | 取消 `app.go:70-82, 156-158` Shizuku `501` 门禁（更新 `app_shizuku_test.go`）；在 `Device` 与 `killGuard`（`app_kill.go:351-354`）以 `ForceStopAvailable(ctx, androidUserID)` 替换 `RootAvailable`；`app_kill.go:103-106, 144, 266-280, 321, 351-354` 按排除 `device_unavailable`/断连的 STOP 撤权统一分流 `409 control_revoked` 与 `503 device_unavailable`（更新 `app_kill_v31_test.go`）；`app_transfer.go` 与 `app_close.go` 维持现有 `DispatchNotDispatched` 错误码；`cleanup.go:278-282` 为 `ShizukuBackend` 恢复 `removeOwnedTasksIdentity`，并为 `cleanup.go:545`（`removeRecoveryTasks`）及 `:730, 762, 767, 772` 绑定 `bindCleanupReadGeneration(ctx)`；更新 `fake_shell_test.go:113-117` 匹配三态 `ShellSnapshot`。 |
| `internal/android/applist.go`、`launch.go`、`package_identity.go`、`process.go`、`force_stop.go`、`cmd/device-service/config.go` | 接回 04 的短执行与制品边界；`cmd/device-service/config.go:44, 106-109` 放行并默认填充 Shizuku `AppListDexPath`；实现 `ForceStopAvailable`；在 `readTicksBatch`（`process.go:258`）对 `backendShizuku` 改用无 shell 的 `proc_stat` 原语，并在 `:264-271` 与 `runProcScript`（`:306`）跳过/拒绝 `su -c`。 |
| `internal/engine/shell.go`、`shell_recovery.go`、`retirement.go`、`internal/android/shell.go`、`shellrunner.sh` | 取消 `engine/shell.go:256-257` Shizuku `501` 门禁；为 `shell.go:676, 721, 732, 842`、`shell_recovery.go:23`、`retirement.go:665, 677, 695` 绑定 `TransportGeneration`；在 `StartManagedShell`/`TerminateManagedShell`/`RemoveManagedShell` 增加 `backendShizuku && root` 纵深防御拒绝；`EnsureShellRunner` 改用按字节/`io.Reader` 推送辅助函数；先红修复 4 处受管 shell 基线缺陷及 `shell_recovery.go:35-46`、`retirement.go:672-675` 同类缺陷（区分 `ShellPreparing`），保持 `shellrunner.sh` `version=1` 与 `start_v1`/`done_v1` 格式和账本字段不变。 |
| `internal/android/shizuku.go`、`internal/android/shizuku/`、`android-control/build.ps1`、`ShizukuDevelopment.java`、`ShizukuDevelopmentConfig.java`、`AppShizukuBridge.java`、`BridgeFrames.java`、`ShizukuPrimitive.java`、`IShizukuUserService.aidl`、`ShizukuUserService.java` | 将全部 5 处命令超时上限（`shizuku.go:60, 596, 628, 1132`、`bridge.go:46` + `listener.go:636, 658-667`、`AppShizukuBridge.java:53, 456`、`ShizukuPrimitive.java:34, 325`、`ShizukuUserService.java:54, 134`）放宽至 `30_000 ms`（保持 `KindPrepareDisplay` 显式上限兼容 `display_framing_test.go:14, 23`）；拆分 `BridgeFrames.java:25, 69-80, 95-102` 为请求 `4096` / 回复 `8192`；扩展 `listener.go` 与 `AppShizukuBridge.java` 支持 `push_artifact`/`shell_prepare`（上限 `65536` B）二进制 `payload`；`build.ps1`、`ShizukuDevelopment.java`、`ShizukuDevelopmentConfig.java` 随包校验/解压/传入 `applist.dex`；`IShizukuUserService.aidl` 保持事务 `1..6` 与 `16777114` 不变，新方法使用 `>= 7`；`ShizukuUserService` 用 `ProcessBuilder("/system/bin/app_process", ...)` 执行 `AppList`（不走 `sh -c`），在 `parseCommand` 放行应用命令与 `sha256sum`，并实现 `check_force_stop`、`proc_stat`、`push_artifact` 及 `shell_prepare`/`shell_start`/`shell_inspect`/`shell_read_output`（`69632` B 正常 EOF）/`shell_terminate`/`shell_remove`。 |

### 6.2 配置与取值

沿用现有操作预算、关闭资格期限和输出边界。受管 shell 当前命令上限为 4,096 码点（UTF-8 编码最大 16,384 字节，`shell_prepare` 有界载荷上限 `65536` B），输出为 64 KiB（`ShellOutputBytes = 65536`），默认执行预算 30 秒，终止确认预算 5 秒，启动确认预算 3 秒，并按现有调度边界处理。04 桥接将 `shizukuExecutor` 与端到端命令超时上限统一放宽至 `30_000 ms` 以覆盖 `foreground.go:83`（`30s`）、`applist.go:27`（`20s`）与 `launch.go:19`（`20s`），并将 Java 侧回复 JSON 上限独立提升至 `8192`。私有能力状态由当前执行后端给出，不新增用户可调的公开权限开关。 [requests.go:15](../../../../internal/protocol/requests.go#L15) · [engine.go:220-223](../../../../internal/engine/engine.go#L220-L223) · [android/shell.go:20](../../../../internal/android/shell.go#L20)

### 6.3 日志与可观测性

复用应用、强停和受管 shell 的白名单事件。权限、执行、后验和清理结果使用受控状态、ID、数值和布尔。日志、错误与账本继续保护命令、应用内容、受管输出及原始系统诊断。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 引擎独占授权与工作归属 | Shizuku 提供受信任的能力和设备事实，应用及 shell 的状态转换留在引擎。 |
| O/P 单向及单次派发 | 静态拒绝保留 O，认领后的原任务不复发。shell 只定位会话，旧 P 不能重新启动 runner。 |
| 事实分层与 STOP 不等待 | 命令回执、观察、会话和物理收尾独立。失败读取不用于确认执行或停止。 |
| 旧资源限时交接 | 旧运行按匹配证据收尾，未确认事实保留给原操作，后续准入检查当前条件。 |

### 6.5 契约与文档影响

沿用 `contract_version = 37` 与 `app`、`shell` 既有 `/api/*` 请求响应形态。`06` 仍按实现同步更新 `docs/`（如接口与运维文档中关于 Shizuku 应用生命周期、强停准入与受管 shell 恢复的现行行为），按用户要求跳过独立只读文档审核（统一延后到 `07` 一并执行），并在提交说明与验证记录中注明；不触发版本号改动。

## 7. 预期效果与能力边界

### 7.1 能治什么

Shizuku 下可以完成现有任务生命周期、会话任务清理与普通受管 shell 闭环，强停授权由可核验的实际能力支持，断开时保留原操作的准确结果与代次隔离。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| ROM 拒绝任务迁移、强停、目标用户或部分进程身份读取 | 仍受 Android 权限与可见性约束，按现有拒绝或未确认处理。 |
| 需要真正的 UID 0 | Shizuku 无 root 路径的执行身份是 UID 2000。 |
| 任意 shell 子进程脱离受管组，或已提交命令在 STOP 后完成 | 当前运行范围是有证据的受管组。逻辑撤权不代表设备撤回。 |

### 7.3 成本

应用强停保留两次能力与身份检查。受管 shell 启停保留既有预算与数据上限，新增成本主要来自 Shizuku 传输、权限与失联回归。

## 8. 验证计划

### 8.1 编译、静态检查与定向单元/集成测试

按用户确认的测试边界：**本次不运行全量测试，不运行耗时的 `go test ./internal/engine`**。代码编译、静态检查与定向单元/集成验证如下：

| 范围 | 执行项与期望 |
| --- | --- |
| 编译与静态核查 | 执行 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go vet ./...`、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./internal/engine` 与 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./internal/android/shizuku`，核验引擎改动、`fake_shell_test.go`、`app_shizuku_test.go`、`app_kill_v31_test.go` 与 Linux AF_UNIX 测试均可编译通过。 |
| 定向 `internal/android` 与 `internal/android/shizuku` | 运行 `internal/android` 定向测试（含原有 `shell_test.go`、`shizuku_test.go` 及新增 fake 测试）与 `internal/android/shizuku`（含 `net.Pipe` 帧测试与新 `30_000 ms`/`8192` 回复/`shell_prepare` payload 测试；若在 Linux 环境并运行编译后的 `shizuku` AF_UNIX 集成测试）：验证 `ForceStopAvailable`、无跨代次缓存、`readTicksBatch` 在 Shizuku 走 `proc_stat` 并跳过 `su -c`、`StartManagedShell`/`TerminateManagedShell`/`RemoveManagedShell` 对 `root=true` 入桥前拒绝、`PrepareManagedShell` 精确流式字节交付、`ReadManagedShellOutput` 69632 B 正常 EOF 返回、旧代/未绑定代次零派发，以及受影响的 ADB 定向测试用例。 |
| 先红复现与反向对照 | 在 `internal/android/shell_test.go` 与 `shizuku_test.go` 中先红复现并验证：① `shellIdentityAlive` 三态（`EACCES`、传输/非零退出、含空格 `comm`、`boot_id` 校验、leader 退而同 `PGID` 子进程存活）修复后保留 `unknown` 或正确判活/`gone`；② `TerminateManagedShell` 升级 `KILL` 前复核且如实记录 `Signal="KILL"`；③ `InspectManagedShell` 与 `confirmUnresolvedShell`（配合引擎代码静态复核与实机验证 `shell_recovery.go`/`retirement.go` 在 `ShellPreparing` 与 `ShellDispatched` 下的不同收尾）在 `!HasStart && !HasDone && run.State != ShellPreparing` 时不提前结案/不删目录；④ `shellrunner.sh` 在实机核对含空格 `comm`、子进程 `PGID` 等待与 watchdog 复查后再 `KILL`。另对强停能力与通道失联做反向对照确认未确认能力零强停。 |
| Android 控制端 JVM 测试 | 按 05 `VerifyEpoch.java` 同模式抽取不依赖 `android.jar`/`org.json` 的纯 Java 辅助类（覆盖桥接参数/帧大小拆分、超时上限校验及新原语逻辑），在 `android-control/test.ps1` 中登记并运行 `pwsh -File android-control/test.ps1 -SkipWeb`，验证全部 JVM 单测通过。 |

### 8.2 实机验收（OnePlus PKR110 + `com.mobileuse.probe`）

1. 在唯一在线 `OnePlus PKR110`（Android 16 / API 36，无 root）部署本次源码构建的 `device-service` 与开发控制 APK，并安装 `android-control/test-target/` 构建的受控夹具 `com.mobileuse.probe`（覆盖 `ProbeActivity`、`ProbeSecondActivity`、`ProbeRemoteActivity`、`ProbePlaybackService`）。
2. 验证项目建立的 Shizuku 连接下 UID `2000` 的实时权限读取结果：`check_force_stop`（`IPackageManager.checkUidPermission` 及其跨用户/实机阻断降级分支）与通过 `proc_stat` 读取普通三方 `u:r:untrusted_app:s0` 夹具进程列表和 `/proc/<pid>/stat` 的完整可读性。
3. 跑通主屏与虚拟屏应用生命周期闭环：`find/list/open`（含 `assets/shizuku/applist.dex` 解压与 `push_artifact` 推送、`AppList` `ProcessBuilder` 执行及 `20s`/`30s` 超时预算）、`claim/handoff/close`（核对主屏与虚拟屏任务转移、借用保护、关闭资格、会话结束 `removeOwnedTasksIdentity` 清理），以及 `app.kill`（验证无播放/前台服务与 `ProbePlaybackService` 播放场景的 `allow_stop_playback`、`:remote` 多进程、`target_pids` 精准终止、及断开 Shizuku 通道触发 `503 device_unavailable` 与主通知 STOP 触发 `409 control_revoked`）。
4. 跑通 Shizuku 普通受管 shell 闭环：验证 `root=true` 在未写制品前被拒为 `409 root_unavailable`；`root=false` 完成 `shellrunner.sh`（`version=1`）正常退出、非零退出、`exit 124` 区分、超过 `64 KiB`（`69632` B）正常截断读取、含空格 `comm` 与子进程在同 `PGID` 的存活判定、超时 watchdog 收尾、以及主通知 STOP 和 Shizuku 断连重连后新代次精确受管组回收（不误删 `!HasStart && !HasDone` 且非 `ShellPreparing` 目录）。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md`。分别记录编译与静态检查、定向单元/JVM 测试、先红复现以及 PKR110 应用与 shell 两条实机路径的依赖提交、设备/ROM、命令、权限和身份判据、派发次数、实际结果与未确认收尾（同时注明因跳过 `go test ./internal/engine` 而由编译检查、静态复核与实机闭环共同覆盖的证据边界，以及按用户要求将独立只读文档审核延后至 `07` 执行的说明）。只保存允许汇总的证据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖与基线 | 代码开工依赖 04（`6be3970` + `a138322`），虚拟屏实机验收依赖 05（`b2f4749`）；提案基线锁定 `892e438`（2026-12-02）。 |
| 契约版本与错误映射 | 沿用 `contract_version = 37` 与既有 `/api/*` 结构；Shizuku `app.kill` 能力不可确认及非 STOP 派发前通道失联（含断连撤权）映射为 `503 device_unavailable`（一致覆盖 `app_kill.go` 全部派发前路径）；`app_transfer.go` 与 `app_close.go` 在 06 维持现有 `DispatchNotDispatched` 错误码。 |
| 能力检查与无 root 边界 | `killGuard` 拆出 `ForceStopAvailable(ctx, androidUserID)`，Shizuku 每次经当前代次 `ShizukuUserService` 反射 `IPackageManager.checkUidPermission`（跨用户叠加 `INTERACT_ACROSS_USERS_FULL`/`INTERACT_ACROSS_USERS`，零跨代次缓存；若 Android 16 实机阻止反射则记录实证并在实机验证后降级为 `context.checkPermission(perm, myPid, myUid)`）；`readTicksBatch` 在 Shizuku 走结构化无 shell 的 `proc_stat` 原语并跳过/拒绝 `su -c`；ADB 沿用原 `RootAvailable`；`shell(root=true)` 继续拒为 `409 root_unavailable`。 |
| 门禁解除与清理/代次补齐 | 取消 `app.go` 与 `engine/shell.go` 的 Shizuku `501 unsupported_feature` 门禁（同步更新 `app_shizuku_test.go`），在 `ShizukuBackend` 恢复 `cleanup.go` 的 `removeOwnedTasksIdentity`，并为清理（含 `cleanup.go:545`）与后台/恢复/退休 shell 路径补齐 `TransportGeneration` 绑定。 |
| 受管 shell 与 04 桥接扩展 | 保持 `shellrunner.sh` `version=1` 与 `start_v1`/`done_v1` 协议及账本字段不变，先红修复 4 处基线缺陷及 `shell_recovery.go`/`retirement.go` 同类缺陷（区分 `ShellPreparing`）；04 桥接补齐 `check_force_stop`、`proc_stat`、`push_artifact`（及 `build.ps1`/`ShizukuDevelopment`/`config.go` 对 `applist.dex` 的打包解压配置）、`AppList` 无 shell `ProcessBuilder` 执行、结构化 shell 原语（`shell_prepare` 有界 payload 上限 `65536` B）、`BridgeFrames` 请求 `4096`/回复 `8192` 拆分、5 处 `30_000 ms` 命令超时放宽，以及维持 AIDL `1..6`/`16777114` 不变并从 `>= 7` 扩展新事务。 |
| 测试与文档审核边界 | 按用户确认不运行全量测试、不运行耗时的 `go test ./internal/engine`；以 `go build`/`go vet`/`go test -c ./internal/engine` 与 `./internal/android/shizuku`、定向 `internal/android` 与 `internal/android/shizuku` 测试、`android-control/test.ps1 -SkipWeb` 及 PKR110 `com.mobileuse.probe` 实机闭环作为本阶段验收范围。`06` 仍按实现同步更新 `docs/`，按用户要求跳过独立只读文档审核（统一延后到 `07` 一并执行），并在提交说明与验证记录中注明。整组发布仍由 07 负责。 |

### 9.2 未决

- **ColorOS 16 实时反射与三方应用进程可见性实测（责任人：06 实现者；关闭时点：06 实机验收阶段）**：在 OnePlus PKR110（Android 16）项目 Shizuku 连接下核实 `ShizukuUserService` 反射调用 `IPackageManager.checkUidPermission`（含跨用户分支）是否放行；若被系统阻断，按 §4.2 记录实机证据并切换到 `context.checkPermission(perm, Process.myPid(), Process.myUid())` 后完成实机复验。同时实测 UID `2000` 经 `proc_stat` 对普通 `u:r:untrusted_app:s0` 夹具 `com.mobileuse.probe` 的 `ps -A -o PID,UID,NAME` 与 `/proc/<pid>/stat` 完整可读性，结果记入 `06` 验证记录。若目标用户、权限或关键身份不可确认，该组合保守拒绝并映射 `503 device_unavailable`。
- **05 未执行故障注入项不阻塞 06**：[05 验证记录](../../../verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)中未执行的派发三态计数、IME 故障注入、启动窗口丢屏与同拍 STOP 等项目留待后续专项补测，不作为 06 开工或验收的阻塞前置。

## 10. 实施顺序

1. **扩展 04 桥接、打包配置、AIDL 与 UserService 原语**：在 `android-control/build.ps1`、`ShizukuDevelopment.java`、`ShizukuDevelopmentConfig.java` 与 `cmd/device-service/config.go` 打通 `applist.dex` 打包/解压/配置；将 5 处命令超时上限放宽至 `30_000 ms`、拆分 `BridgeFrames.java` 请求 `4096`/回复 `8192`、扩展 `listener.go`/`AppShizukuBridge.java` 的 `push_artifact`/`shell_prepare` 有界载荷通道；保持 `IShizukuUserService.aidl` `1..6`/`16777114` 并从 `>= 7` 扩展方法，在 `ShizukuUserService` 实现 `AppList` `ProcessBuilder`（无 `sh -c`）、`parseCommand` 放行、`check_force_stop`、`proc_stat`、`push_artifact` 及 `shell_prepare`/`shell_start`/`shell_inspect`/`shell_read_output`（`69632` B 正常 EOF）/`shell_terminate`/`shell_remove`。
2. **实现 `internal/android` 适配与先红修复 4 处 shell 缺陷**：先红添加 `shellIdentityAlive` 三态、`TerminateManagedShell` 复核与真实信号、`InspectManagedShell` 三态单测；完成 `ForceStopAvailable`、`readTicksBatch` 走 `proc_stat` 并跳过/拒绝 `su -c`、`EnsureShellRunner` 字节流推送、`root=true` 纵深拒绝，以及 `shellrunner.sh`（保持 `version=1`）三处内修。
3. **更新 `internal/engine` 门禁、守卫、清理与代次绑定**：解除 `app.go` 与 `engine/shell.go` 的 `501` 门禁（更新 `app_shizuku_test.go`）；在 `app_kill.go` 接通 `ForceStopAvailable` 并按排除断连的 STOP 撤权统一分流全部派发前路径（更新 `app_kill_v31_test.go`）；恢复 `cleanup.go` `ShizukuBackend` 任务清理并补齐所有清理（含 `cleanup.go:545`）/壳/恢复/退休路径的 `TransportGeneration` 绑定，修复 `shell_recovery.go` 与 `retirement.go` 同类 `!HasStart`/`!Alive` 缺陷（区分 `ShellPreparing`），同步更新 `fake_shell_test.go` 的 `ShellSnapshot` 三态字段。
4. **执行定向检查与 PKR110 实机闭环**：运行 `go build`/`go vet`/`go test -c ./internal/engine` 与 `./internal/android/shizuku`、定向 `internal/android`（含先红转绿与 Shizuku fake 测试）及 `internal/android/shizuku` 测试、以及登记纯 Java 辅助测试后的 `android-control/test.ps1 -SkipWeb`，并在 PKR110 上用 `com.mobileuse.probe` 完成应用生命周期与普通受管 shell 两条实机验收，写入 `06` 验证记录。
5. **同步文档并提交归档交接**：同步更新 `docs/`（按用户要求跳过独立只读文档审核并延后至 `07` 统一执行，在提交说明与验证记录中注明），先提交实现代码与文档，再补写实现提交 hash 与 §11 并将本提案移入 `maintenance/proposals/implemented/shizuku-self-deploy/` 完成归档提交，向 07 交接。

## 11. 实现结果

实现提交：`30f5e1f5b09cd8e70318715beb75c054166b743e`（生命周期与 shell）、`1117d36c7291041fe425a20f02679963d68c98ae`（强停取证撤权分流）、`fa2df2d67570f98c46bee08722593aa04b58c06e`（退休 shell 重连收尾）、`f9fa8528b109d49d97bc5bd7736c428779321eec`（受管进程组回执与 watchdog）。[06 应用生命周期与受管 shell 验证记录](../../../verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)。

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| 接通 Shizuku 上的 `app`，窗口迁移、关闭与强停沿用虚拟屏准入 | [internal/engine/app.go](../../../../internal/engine/app.go)（`App`、`appModeGuardLocked`）；[internal/engine/app_shizuku_test.go](../../../../internal/engine/app_shizuku_test.go) |
| `claim/handoff` 与 `close` 沿用迁移责任、借用保护、关闭资格及 `DispatchNotDispatched` 错误码 | [internal/engine/app_transfer.go](../../../../internal/engine/app_transfer.go)（`appClaim`、`appHandoff`、`persistPreparedTransfer`、`revalidateTransferSource`）；[internal/engine/app_close.go](../../../../internal/engine/app_close.go)（`appClose`、`freezeCloseTargets`、`revalidateCloseTarget`） |
| Shizuku 会话任务清理恢复 `removeOwnedTasksIdentity`，清理读取统一绑定代次 | [internal/engine/cleanup.go](../../../../internal/engine/cleanup.go)（`performCleanupAttempt`、`removeOwnedTasksIdentity`、`removeRecoveryTasks`、`readCleanupRecents`、`cleanupTaskList`、`cleanupLiveTasks`、`cleanupRemoveTask`、`bindCleanupReadGeneration`） |
| `applist.dex` 打包、解压、配置与 `AppList` 无 shell 执行 | [android-control/build.ps1](../../../../android-control/build.ps1)（`$appListDexSource` 校验与 `assets/shizuku/applist.dex` 打包）；[ShizukuDevelopment.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuDevelopment.java)（`ensureAppList`、`ensurePinnedAsset`）；[ShizukuDevelopmentConfig.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuDevelopmentConfig.java)（`serviceConfig`）；[cmd/device-service/config.go](../../../../cmd/device-service/config.go)（`loadConfig`）；[internal/android/applist.go](../../../../internal/android/applist.go)（`EnsureAppList`、`AppList`）；[internal/android/shizuku.go](../../../../internal/android/shizuku.go)（`shizukuArtifactTransport.PushFile` 的 `applist_dex` 分支）；[ShizukuUserService.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java)（`run` 的 `runAppList` 分支、`runAppList`） |
| `ForceStopAvailable` 能力检查与 `app.kill` 的 STOP/断连分流 | [internal/engine/engine.go](../../../../internal/engine/engine.go)（`Device` 接口）；[internal/android/force_stop.go](../../../../internal/android/force_stop.go)（`ForceStopAvailable`）；[internal/engine/app_kill.go](../../../../internal/engine/app_kill.go)（`killGuard`、`killRevokedError`、`killNotDispatchedError`、`killDisconnectRevokedLocked`、`unavailableKill`）；[ShizukuUserService.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java)（`checkForceStopPermission`）；[internal/engine/app_kill_v31_test.go](../../../../internal/engine/app_kill_v31_test.go) |
| Shizuku `proc_stat` 无 shell 进程身份读取，跳过 `su -c` 退路 | [internal/android/process.go](../../../../internal/android/process.go)（`readTicksBatch`、`runProcScript`、`procStatCommand`、`parseProcStatFields`）；[ShizukuUserService.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java)（`run` 的 `proc_stat` 分支、`runProcStat`）；[ShizukuServiceRules.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java)（`parseProcStat`、`parseProcStatPids`） |
| 受管 shell 解除 Shizuku `501`、`root=true` 前置拒绝与后台/恢复/退休代次绑定 | [internal/engine/shell.go](../../../../internal/engine/shell.go)（`Shell`、`readShellOutput`、`terminateShellRun`、`removeManagedShellDir`、`confirmUnresolvedShell`）；[internal/engine/shell_recovery.go](../../../../internal/engine/shell_recovery.go)（`resolveRecoveryShellChain`）；[internal/engine/retirement.go](../../../../internal/engine/retirement.go)（`resolveRetiredExecution`） |
| 受管 shell 制品推送与结构化原语 | [internal/android/shell.go](../../../../internal/android/shell.go)（`EnsureShellRunner`、`PrepareManagedShell`、`StartManagedShell`、`InspectManagedShell`、`ReadManagedShellOutput`、`TerminateManagedShell`、`RemoveManagedShell`）；[internal/android/shizuku.go](../../../../internal/android/shizuku.go)（`shizukuArtifactTransport.PushFile`、`pushShizukuArtifactBytes`、`pushShizukuUpload`）；[ShizukuPrimitive.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java)（`pushArtifact`、`shellPrepare`、`runShellAction`、`streamUpload`）；[ShizukuUserService.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java)（`pushArtifact`、`shellPrepare`、`prepareShellCommand`、`handleShellStart`、`handleShellInspect`、`handleShellReadOutput`、`handleShellCheck`、`handleShellSignal`、`handleShellRemove`） |
| 受管 shell 存活三态、`KILL` 前复核与 `!HasStart` 屏障修复 | [internal/device/types.go](../../../../internal/device/types.go)（`ShellLiveness`、`ShellSnapshot.EffectiveLiveness`）；[internal/android/shell.go](../../../../internal/android/shell.go)（`shellIdentityAlive`、`shellRunIdentityAlive`、`evalShellProcProbe`、`TerminateManagedShell`、`finishTermination`、`waitShellGone`）；[internal/engine/shell.go](../../../../internal/engine/shell.go)（`confirmUnresolvedShell`）；[internal/engine/shell_recovery.go](../../../../internal/engine/shell_recovery.go)（`resolveRecoveryShellChain`）；[internal/engine/retirement.go](../../../../internal/engine/retirement.go)（`resolveRetiredExecution`） |
| `shellrunner.sh` 含空格 `comm`、`PGID` 等待与 watchdog 复查修复（`version=1`、`start_v1`/`done_v1` 协议及账本字段不变） | [internal/android/shellrunner.sh](../../../../internal/android/shellrunner.sh)（`read_start_ticks`、`pgid_alive`、watchdog） |
| 04 桥接请求 `4096`/回复 `8192` 拆分、`30_000 ms` 命令预算与有界载荷 | [internal/android/shizuku/bridge.go](../../../../internal/android/shizuku/bridge.go)（`maxReplyJSON = 8192`、`maxCommandMS = 30_000`）；[internal/android/shizuku/listener.go](../../../../internal/android/shizuku/listener.go)（`validateRequest`、`writeRequest`）；[AppShizukuBridge.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java)（`handleCall`、`validParameters`）；[BridgeFrames.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/BridgeFrames.java)（`MAX_REQUEST_JSON_BYTES`、`MAX_REPLY_JSON_BYTES`）；[ShizukuBridgeRules.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuBridgeRules.java)（`MAX_REQUEST_JSON_BYTES`、`MAX_REPLY_JSON_BYTES`、`MAX_RUN_TIMEOUT_MS`）；[ShizukuPrimitive.java](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java)（`MAX_RUN_TIMEOUT_MS`、`pushArtifact`、`shellPrepare`、`streamUpload`）；[IShizukuUserService.aidl](../../../../android-control/shizuku/src/main/aidl/com/mobileuse/vnext/shizuku/IShizukuUserService.aidl)（事务 `7..10`） |
| §8.1 定向检查与先红复现测试 | [internal/android/shell_test.go](../../../../internal/android/shell_test.go)、[internal/android/shizuku_test.go](../../../../internal/android/shizuku_test.go)、[internal/android/shizuku/framing_06_test.go](../../../../internal/android/shizuku/framing_06_test.go)、[internal/engine/app_shizuku_test.go](../../../../internal/engine/app_shizuku_test.go)、[internal/engine/app_kill_v31_test.go](../../../../internal/engine/app_kill_v31_test.go)、[ShizukuRulesTest.java](../../../../android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuRulesTest.java)、[ShizukuBridgeRulesTest.java](../../../../android-control/app/src/test/java/com/mobileuse/vnext/ShizukuBridgeRulesTest.java) |

| 续验修正 | 代码落点 |
| --- | --- |
| Shizuku 退休 shell 在原预算内等待重连，已核验的读和补偿终止绑定同一传输代次 | [cleanup.go](../../../../internal/engine/cleanup.go)（`performCleanup`、`waitForRetiredShellTransport`）、[retirement.go](../../../../internal/engine/retirement.go)（`claimRetiredShellTermination`、`resolveRetiredExecution`）、[shell_recovery_test.go](../../../../internal/engine/shell_recovery_test.go) |
| Shizuku `app.kill` 证据读取返回错误时优先使用已知的撤权类别 | [app_kill.go](../../../../internal/engine/app_kill.go)（`appKill`、`killEvidenceError`）、[app_kill_v31_test.go](../../../../internal/engine/app_kill_v31_test.go) |
| 受管组结束前保留回执不确定性，设备 watchdog 独立完成复核和升级 | [shellrunner.sh](../../../../internal/android/shellrunner.sh)（`read_live_watchdog_group` 与主等待循环）、[shell.go](../../../../internal/android/shell.go)（`verifyShellDoneReceipt`）、[shell_test.go](../../../../internal/android/shell_test.go)、[shizuku_test.go](../../../../internal/android/shizuku_test.go) |

### 11.2 与提案不同或未执行

- **全量和引擎整包未执行**。按用户确认的范围，运行 Go 构建、静态检查、定向引擎及 Android 测试、JVM 测试和 PKR110 实机闭环。Linux AF_UNIX 集成由 WSL Ubuntu 实跑通过。
- **正式文档同步及独立只读文档审计延后至 07**。06 使用开发包验收，正式整组发布与主机工具交付由 07 执行。
- **STOP 错误码校正**。原提案把 `CodeStopped` 的符号含义写成字面 `stopped`。实测公开错误为 HTTP `409 control_revoked`，Shizuku 断连为 `503 device_unavailable`。
- **实机结论**。原有应用、shell 退出及超时证据之外，续验覆盖主屏查找、启动和保留共享任务，主通知 STOP，断连重连后原进程组回收，缺启动回执的目录保留，多进程强停，强停前零派发对照，以及自有任务与 recents 的最终清理。
- **权限与偶发现象**。实机通过反射查询当前用户和候选其他用户的权限。设备只配置了用户 0，未创建第二用户或实际跨用户强停，未触发 `Context` 退路。快速再开会话时，前一空会话曾留下单次 recents 读未确认，后续自有任务清理均确认。shell 输出与目录移除同时为 `unknown` 的偶发问题未重现。最终包一次 `timeout` 回执后立即 `end`，设备确认无本次新 runner 目录，任务、recents 和显示均确认，原会话 `cleanup.execution` 仍为 `unconfirmed` 且可新开会话。保留该引擎结算差异与证据，续验按用户要求收敛。
