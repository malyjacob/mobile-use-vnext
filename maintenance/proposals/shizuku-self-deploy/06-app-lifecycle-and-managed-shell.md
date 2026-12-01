# 提案：在 Shizuku 后端接通应用生命周期与受管 shell

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：04 的 Shizuku 设备后端、05 的虚拟屏身份与收尾边界，以及现有 `app`、`shell` 契约。
影响范围：`internal/android` 的任务、权限与受管执行适配，`internal/engine` 的强停准入和执行恢复，受控测试目标及相关正式文档。
契约（`/api/*` 字段与 `contract_version`）：复用现有请求、回执与终态字段，拟沿用版本。Shizuku 下 `app.kill` 改用实际强停能力与身份核验，证据缺失沿现有不可用错误收口。`shell(root=true)` 在无 root 后端沿用 `root_unavailable`。

本文定位以基线为准。代码开工依赖[04 设备后端](../implemented/shizuku-self-deploy/04-shizuku-device-backend.md)，虚拟屏实机验收依赖[05 虚拟屏与预览](05-shizuku-virtual-display-and-preview.md)。开工前核对两份提案已交付的接口和证据。阶段安排见[专题路线图](README.md)。

## 0. 摘要

将应用查找、启动、任务迁移、关闭和强停接到已授权的 Shizuku 执行通路。应用强停以实际能力、准确的目标身份和既有安全门禁为准。普通受管 shell 继续复用引擎的单次授权、固定 runner、输出边界和恢复事实。两条路径分别验收，汇总后交给 07。

## 1. 问题

### 1.1 现象与代价

当前应用任务原语大多已经用普通 Android shell 执行。`app.kill` 的引擎准入仍要求 root，进程身份读取也有 root 退路。受管 shell 的固定 runner 可以用 shell 身份运行，但制品写入、输出和存活探测与 ADB 路径绑在一起。接入新的执行通道后，必须分别确认许可、任务与进程身份、是否派发和是否真的终止。

### 1.2 证据链

- `app` 的 `find/list/open` 主屏、虚拟屏共享，`claim/handoff/close/kill` 在主屏模式静态拒绝。任务迁移在派发前保存迁移责任并重验原任务。关闭只构建已确认移除的 `owned` 任务所对应的关闭资格。 [app.go:135](../../../internal/engine/app.go#L135) · [app_transfer.go:417](../../../internal/engine/app_transfer.go#L417) · [app_close.go:179](../../../internal/engine/app_close.go#L179)
- 强停实际派发一次 `am force-stop --user <id> <pkg>`（本身不走 `su`）。全引擎仅两处调用 `RootAvailable`（`app_kill.go:351` 与 `engine/shell.go:264`）。现有 `killGuard` 检查任务归属、前台服务、播放、root、执行身份、安装身份和进程清单，在认领 O 前与派发前各执行一次；另 `app_kill.go:103` 目前对所有 `DispatchNotDispatched` 一律返回 `409 stopped`，未区分 STOP 撤权（`workRevoked`）与非 STOP 的派发前通道断开。 [app_kill.go:23](../../../internal/engine/app_kill.go#L23) · [app_kill.go:103](../../../internal/engine/app_kill.go#L103) · [app_kill.go:318](../../../internal/engine/app_kill.go#L318) · [app_kill.go:351](../../../internal/engine/app_kill.go#L351) · [force_stop.go:33](../../../internal/android/force_stop.go#L33)
- `PackageProcesses` 用完整 Android 用户 UID 过滤进程，并核对 PID 与 `start ticks`。直接读取未覆盖的 PID 时，`readTicksBatch`（`process.go:258-271`）会自动补跑一轮 `su -c`，所需字段缺失时保留未知；Shizuku 无 root 后端应直接跳过该 `su` 退路并保持缺字段即 `ReadFailed=true` / 未知。 [process.go:87](../../../internal/android/process.go#L87) · [process.go:246](../../../internal/android/process.go#L246)
- AOSP 的 Android shell 声明 `FORCE_STOP_PACKAGES`。调研阶段的 OnePlus 权限读取已发现该授予项，也读到了跨 UID 进程的 `stat`。这证明存在候选能力，完整的本项目授权、任务和进程验收仍在本阶段执行。 [AOSP Shell Manifest](https://raw.githubusercontent.com/aosp-mirror/platform_frameworks_base/android-16.0.0_r3/packages/Shell/AndroidManifest.xml) · [AOSP ActivityManagerService](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/android16-release/services/core/java/com/android/server/am/ActivityManagerService.java)
- `Shell` 先确认 O/P 所在会话，然后保存 runner 归属，再进入可能派发的边界。命令经 stdin 写入受管目录（`android/shell.go:31-32` 使用 `/data/local/tmp/mobile-use-shell-runner.sh` 与 `/data/local/tmp/mobile-use-shell/<runID>`）。设备侧 runner 以进程组运行，有启动、结算、输出证据和独立的时限监管；`EnsureShellRunner`、`PrepareManagedShell`（`:136`）与 `ReadManagedShellOutput`（`:254`，现行走 `adb exec-out dd`）在 Shizuku 下须切换到 04 有界字节流通道。 [engine/shell.go:232](../../../internal/engine/shell.go#L232) · [android/shell.go:31](../../../internal/android/shell.go#L31) · [android/shell.go:114](../../../internal/android/shell.go#L114) · [android/shell.go:254](../../../internal/android/shell.go#L254) · [shellrunner.sh:15](../../../internal/android/shellrunner.sh#L15)
- 对照源码已实锤一组受管 shell 存活与终止基线缺陷（开工时按缺陷流程先红复现修复）：① `android/shell.go:357-376` 的 `shellIdentityAlive` 返回二值 `bool`，把传输失败/非零退出/解析失败一律当作 `false`（已消失），`[ -r /proc/$pid/stat ]` 混淆 `EACCES` 与 `ENOENT`，使用 `awk '{print $22}'` 遇含空格 `comm` 会错位解析失败（对照 `process.go:344` `parseStartTicks` 从最后 `')'` 后切片），且未按注释校验 `boot_id` 也未检查受管 `PGID` 进程组；② `android/shell.go:298-334` 的 `TerminateManagedShell` 在升级 `kill -KILL -PGID`（`:318`）前未复核 `(boot_id, PGID/identity)`，且 `finishTermination`（`:328`）写死 `Signal: "TERM"`；③ `android/shell.go:228` `InspectManagedShell` 的 `snapshot.Alive` 仅测 `[ -d "/proc/$p" ]`，配合 `engine/shell.go:843` `confirmUnresolvedShell` 的 `case !snapshot.HasStart || !snapshot.Alive:` 会在启动超时 `$dir/start` 尚未落盘（`!HasStart && !HasDone`）时直接放行屏障并 `rm -rf $dir`；④ `shellrunner.sh:47-54`、`:83`、`:99` 中 watchdog 在 `sleep 2` 后未复查 `$dir/done`/`$dir/exit` 或 `start_ticks` 直接发 `kill -KILL -$group`，`:83` 同样用 `awk '{print $22}'`，`:99` 等待循环仅看 leader `/proc/$pid` 可能漏掉同 `PGID` 存活子进程。 [android/shell.go:228](../../../internal/android/shell.go#L228) · [android/shell.go:298](../../../internal/android/shell.go#L298) · [android/shell.go:357](../../../internal/android/shell.go#L357) · [engine/shell.go:843](../../../internal/engine/shell.go#L843) · [shellrunner.sh:47](../../../internal/android/shellrunner.sh#L47) · [接口说明](../../../docs/interface.md#post-apishell)

### 1.3 为什么直觉会出错

`FORCE_STOP_PACKAGES` 获准只说明可以尝试经系统接口派发，目标归属和用户身份仍要由引擎核对。强停命令返回零只说明该命令成功，后验任务、进程和重启仍分别看证据。受管 shell 的 PID 读不到也可能是通信或权限故障。仅凭空输出、父进程退出或发过信号，不能证明原进程组已结束。

## 2. 目标与非目标

- 按 04 的执行模型复用现有应用查询、启动、任务迁移及关闭的引擎逻辑，验证 05 的显示代次能在这些路径上守住归属。
- 让 `app.kill` 在 Shizuku 下使用可确认的强停能力和完整目标证据。沿用普通 ADB 后端的现行 root 默认门禁。
- 让 `shell(root=false)` 在 UID 2000 的 Android shell 下经固定 runner 执行、退出、超时和恢复。需要 root 的请求继续明确拒绝。
- 阶段范围限于应用生命周期和受管 shell。复用现有工具表面、账本和显示策略，07 继续负责正式安装、升级和整组发布。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 维持无 root 模式的功能缺口 | 无 root 继续拒绝强停，受管 shell 留到以后 | 实现量最低 | 失去现行应用和命令工作流 |
| R2 在 UserService 内重写任务和命令生命周期 | 将任务保护与 runner 状态放入 Java | 适配接线较少，引擎与 App 需要同步更多状态 | 两端可能分别授权、认领或清理同一资源 |
| R3 复用引擎与 runner，替换能力和传输 | 按 04 的原语边界读取权限与事实，继续在 Go 管归属、派发和恢复 | 需要验证精确用户、进程可见性、回执和停止证据 | ROM 不提供某项证据时只能保守拒绝或保留未知 |

选 R3。应用和受管 shell 都复用同一执行通路，各自保持引擎的授权、回执和验证规则。

## 4. 判据

### 4.1 应用查询与任务生命周期

| 调用 | 必须保持的判据 |
| --- | --- |
| `find/list/open` | 复用固定 AppList DEX、任务和 launcher 解析。`open` 只对现行模式允许的目标派发，按实时 landing、显示代次和前台证据登记结果。主屏共享会话保留原用户任务规则。 |
| `claim/handoff` | 继续验证来源显示、单叶 root task、准确的用户与任务身份。受管迁移责任先落账。迁入为借用，归还只解绑原任务。缺少迁移结果时保留该次责任及收尾事实。 |
| `close` | 按原目标集合、归属和 `allow_borrowed` 规则校验。逐项记录任务是否移除。仅在同一会话及代次确认关闭的 `owned` 任务可建立关闭资格。 |
| 虚拟屏准入与收尾 | `claim/handoff/close/kill` 保持虚拟屏门禁。所有目标通过 05 的精确显示与代次核验。旧任务号被复用、转移中或归属不明时按原拒绝或未确认处理。 |

App 与 UserService 提供设备事实和命令回执。任务和关闭资格的登记、撤销及结果发布继续由 Go 引擎负责。

### 4.2 `app.kill` 能力与派发

1. 在现有两次 `killGuard` 中，用内部强停能力检查承接当前后端。在 ADB 路径沿用原 root 门禁及其错误（`409 root_unavailable`）。在 Shizuku 路径，同一已认证连接与执行身份必须确认具备目标用户下的强停授权：首选在当前 UserService 内直接调用只读系统接口 `IPackageManager.checkUidPermission("android.permission.FORCE_STOP_PACKAGES", Process.myUid())`（若目标 `androidUserID` 与当前用户不同，则叠加核验 `INTERACT_ACROSS_USERS_FULL` / `INTERACT_ACROSS_USERS`），避免解析大段 `dumpsys package` 文本；能力查询本身零强停。UID 2000、用户已同意 Shizuku 或样机曾经成功都不足以替代本次核验。
2. 保留控制 App 排除及同包他屏任务防护。保持「全设备同包任务盘点 → owned 或匹配的有效关闭资格 → 未释放迁移保护 → 前台服务与播放 → 安装、用户、boot、PID 和 start ticks」的原有判据。`allow_stop_playback` 继续只放行有证据的在播或前台服务状态，未知仍拒绝。关闭资格维持原 5 分钟规则及撤销条件。
3. 进程清单限定经包管理器验证的完整用户 UID。Shizuku 路径使用该连接的普通读取能力并跳过 `readTicksBatch` 的 `su -c` 补读（`process.go:265`），任一目标 PID 或必要进程身份不可读时即保持未知、零强停。原 ADB 的 root 补读继续由对应后端执行。进程正常增减沿用现有处理，最终记录派发前的 `target_pids`。
4. Shizuku 权限、用户范围或身份在认领前不可确认时，使用现有 `503 device_unavailable`，保留 O。认领后、派发前重验失败时按现有已认领而未执行语义收口。对 `app_kill.go:103` 的 `DispatchNotDispatched` 做来源分流：STOP 撤权（`workRevoked`）返回 `409 stopped`，非 STOP 导致的派发前通道不可用返回 `503 device_unavailable`。原动作、连接代次、目标用户及安装身份最终重验后，最多提交一次包级强停。
5. 「完整退出码为零并在有效工作窗口确认」沿原 `executed` 判据。非零退出或派发后断连按现有强停不确定口径处理，不自动重发。后验任务和进程可分别已知、仍存活、已重启或未知，保留已确认的命令事实。

### 4.3 受管 shell 的授权、运行与输出

- `root=true` 在 Shizuku 无 root 路径返回 `409 root_unavailable`。资格检查发生在写 runner 制品、命令文件或开始执行之前。普通 ADB 仍使用其现有显式 root 路径。
- `root=false` 经 UID 2000（`u:r:shell:s0`）复用 `/data/local/tmp/mobile-use-shell-runner.sh` 与 `/data/local/tmp/mobile-use-shell/<runID>` 运行当前固定 runner（`command` 保持 `chmod 600`）。`EnsureShellRunner`、`PrepareManagedShell` 和 `ReadManagedShellOutput` 均经 04 有界字节流通道读写，命令正文按原边界写入且不经命令行参数或单次 Binder 字符串，输出保持有界读取与截断证据。App 和 UserService 只在获得 Go 本次工作授权后转运原语，运行目录继续按精确 runner ID 匹配。
- 复用先落账、再跨可能派发边界的顺序。每个 P 最多交付一次运行尝试。准备失败与明确未启动按现有未执行路径处理。连接丢失但无法确定 runner 是否启动时保留 `uncertain/unknown`。
- 继续保持 O/P 只定位原会话的语义。普通 shell 不认领已有 O，也不补发观察。原始退出码、输出可得性和截断分别保留。自行 `exit 124` 仍是自然退出，真实监管超时还须具备终止证据。命令默认作用屏按现有 Android 语义，显式显示选择由命令本身承担。

### 4.4 终止、掉线与恢复

| 终止证据 | 处理 |
| --- | --- |
| 同一 runner 有可信自然退出和相应结算证据 | 返回实际退出码。后续输出读取失败走原 `shell.output_error`。 |
| 当前设备、boot 和该进程组身份可核对 | 独立有界收尾可尝试终止准确的组。升级信号前再次核对，完成后再确认组的终止。 |
| 已核对的旧设备进程组确实消失，或同一设备有可信的开机身份变化 | 按原恢复路径保留其终止/已消失事实。未知的退出方式和退出码继续未知。 |
| 通道中断、不可读、字段缺失、ID 已被其他实例占用且原组尚无法确认，或只能证明 leader 不见 | 保留未确认。只有已核验的目标组可收到补偿信号。 |

- Go 端将存活探测升级为 `alive` / `gone` / `unknown` 三态，综合校验 `boot_id` + leader `start_ticks`（复用 `parseStartTicks` 从最后 `')'` 后解析）+ 目标 `PGID` 存活成员（如扫描 `/proc/[0-9]*/stat` 或 `ps -A -o PID,PGID`），严格区分 `ENOENT` 与 `EACCES`/传输/解析异常。`TerminateManagedShell` 在 `TERM → KILL` 升级前复核 `(boot_id, PGID/identity)` 并如实记录终结信号（`TERM` / `KILL`）；修复 `confirmUnresolvedShell`（`engine/shell.go:843`）避免 `!HasStart && !HasDone` 提前结案和删除目录。
- `shellrunner.sh` 保持 `version=1` 与现有 `start_v1`/`done_v1` 协议格式和账本字段不变，仅在脚本内部修掉含空格 `comm` 安全解析 `start_ticks`、等待循环关注受管 `PGID`、以及 watchdog 发 `KILL` 前复查 `$dir/done`/`$dir/exit` 与身份三处问题。
- 本阶段沿用引擎独立清理及 runner 设备侧时限。PID、PGID、启动 ticks 和 boot ID 应对应同一尝试，执行方须与已绑定的设备一致。通过 Shizuku 新代次恢复时，只允许对原目标重新核验和有界清理，原 P 的工作资格不会恢复。
- STOP 先关闭派发与原工作，清理不占用 STOP 返回。当前活动会话 `shell_pending` 按原截止窗口处理，撤权后仍按最多 5 秒逻辑交接。到界的未确认事实留在旧记录，目录处理继续服从原证据与有界预算。
- 受管组之外的脱离进程继续按现有 shell 能力边界处理。阶段验证只报告可证明的原受管链结果。

## 5. 算法

### 5.1 应用生命周期

1. 引擎按原有模式和 O/P 判据分配工作。依照本次目标读取任务、用户和显示代次。任务迁移保留原落账及派发边界。
2. 强停按两次守卫完成能力与身份读取。锁内只检查授权与归属，系统读写在锁外。验证通过后按指定用户和包提交一次强停。
3. 独立处理适配回执和后验任务/进程。状态变化或 STOP 后只提交原工作允许的已证明事实，然后按现有规则完成记录和观察。

### 5.2 受管 shell

1. 确认可用会话、后端及请求权限。写下 runner 归属，再由 04 通道准备固定 runner 与命令数据。
2. 经该通道启动一次，读取持久 runner 的 `start`、`done` 和有界输出。保留明确未启动和可能已启动的区别。
3. 逾期、STOP 或重连时按原 run ID 核对设备、boot 和进程组。基于已实锤的基线缺陷群先红复现，再将存活证据修复为 `alive` / `gone` / `unknown` 三态，同步修复 `TerminateManagedShell` 的 `KILL` 前身份复核与真实信号上报、`confirmUnresolvedShell`（`engine/shell.go:843`）的 `!HasStart && !HasDone` 屏障保护，以及保持 `shellrunner.sh` `version=1` 和 `start_v1`/`done_v1` 格式不变的脚本内修。
4. 只有符合现有终止判据时确认结果。未确认时按原预算收口，交还逻辑位置并保留恢复证据。只回收已结算且有权处理的确切运行目录。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/engine/app.go`、`app_transfer.go`、`app_close.go`、`app_kill.go` | 复核应用路由、模式、任务与强停守卫。`killGuard` 拆出后端强停能力接口替换 `app_kill.go:351` 的 `RootAvailable`，`app_kill.go:103` 按 `workRevoked` 分流 `DispatchNotDispatched`；原归属与双重检查负责行权。 |
| `internal/android/launch.go`、`applist.go`、`package_identity.go`、`process.go`、`force_stop.go` | 接回 04 的短执行与制品边界。保留现有命令、精确用户参数和回执。隔离 `readTicksBatch`（`process.go:265`）等仅 ADB/root 使用的 `su` 补读。 |
| `internal/engine/shell.go`、`internal/android/shell.go`、`shellrunner.sh` | `EnsureShellRunner`、`PrepareManagedShell` 与 `ReadManagedShellOutput` 接通 04 有界字节流通道。先红修复已实锤的 4 处存活/终止基线缺陷，同时保持 `shellrunner.sh` `version=1` 与 `start_v1`/`done_v1` 格式和账本字段不变。 |
| App 和 Shizuku 执行桥接 | 提供 `IPackageManager.checkUidPermission` 只读强停能力查询接口、有界字节流与受控原语通道，复用 04 的认证与代次检查。 |

### 6.2 配置与取值

沿用现有操作预算、关闭资格期限和输出边界。受管 shell 当前命令上限为 4,096 码点，输出为 64 KiB，默认执行预算 30 秒，终止确认预算 5 秒，并按现有调度边界处理。实现应复核 04 的连接与数据流条件。私有能力状态由当前执行后端给出，不新增用户可调的公开权限开关。 [requests.go:15](../../../internal/protocol/requests.go#L15) · [engine.go:218](../../../internal/engine/engine.go#L218) · [android/shell.go:20](../../../internal/android/shell.go#L20)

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

保留 `app`、`shell` 的请求响应形态。变更可观察的 Shizuku 强停准入和不完整终止证据处理，按落地路径同步接口及运维文档，并做独立文档审计。契约版本结论随本提案确认，版本变更仅用 `release/versions.json`。

## 7. 预期效果与能力边界

### 7.1 能治什么

Shizuku 下可以完成现有任务生命周期与普通受管 shell 闭环，强停授权由可核验的实际能力支持，断开时保留原操作的准确结果。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| ROM 拒绝任务迁移、强停、目标用户或部分进程身份读取 | 仍受 Android 权限与可见性约束，按现有拒绝或未确认处理。 |
| 需要真正的 UID 0 | Shizuku 无 root 路径的执行身份是 UID 2000。 |
| 任意 shell 子进程脱离受管组，或已提交命令在 STOP 后完成 | 当前运行范围是有证据的受管组。逻辑撤权不代表设备撤回。 |

### 7.3 成本

应用强停保留两次能力与身份检查。受管 shell 启停保留既有预算与数据上限，新增成本主要来自 Shizuku 传输、权限与失联回归。

## 8. 验证计划

### 8.1 单元与集成测试

| 用例 | 期望 |
| --- | --- |
| `TestAppOpenCreatesTaskOnVirtualDisplay`、`TestAppClaimMovesPrimaryTaskAsBorrowed`、`TestAppHandoffMovesTaskBackAndDropsOwnership`、`TestAppCloseRemovesExactOwnedTask` | 保持目标显示、迁移责任和任务归属语义。主屏拒绝虚拟屏专属动作。 |
| `TestAppCloseThenKillPackageUsesEligibility`、`TestAppKillRefusalsKeepObservation`、`TestAppKillPlaybackRetryParameter` | 关闭资格、O 的消费时机和播放保护维持原范围。权限未知、他屏任务、PID 或安装身份不足均零强停。 |
| `TestAppKillStopAfterDispatchStaysUncertain`、`TestAppKillFinalReadUnknownKeepsCommandFact` | 单次强停，执行回执与后验状态分别保留；补充 `DispatchNotDispatched` 区分 STOP（`409 stopped`）与非 STOP 派发前通道失联（`503 device_unavailable`）。 |
| `TestPrepareAndStartManagedShell`、`TestShellRootDeniedDoesNotDispatch`、`TestShellDuplicatePDispatchOnce`、`TestShellKeepsReadyObservation` | 字节准确交付，显式 root 零运行启动。同一 P 仅一次，保持原 O。 |
| `TestShellNonZeroAndSelfExit124StayExited`、`TestShellTimeoutCloseOutKeepsExecutionUnconfirmed`、`TestShellRecoveryBootChangeNeedsNoSignal` | 原退出码、超时和掉线语义分别验证。过期身份不被发送终止信号。 |
| 先红与反向对照 | 先红复现并验证：① `shellIdentityAlive` 三态（`EACCES`、传输/非零退出、含空格 `comm`、`boot_id` 校验、leader 退而同 `PGID` 子进程存活）修复后均保留未知或正确判活；② `TerminateManagedShell` 升级 `KILL` 前复核且如实记录 `Signal="KILL"`；③ `confirmUnresolvedShell` 在 `!HasStart && !HasDone` 时不提前结案/不删目录；④ `shellrunner.sh` watchdog 发 `KILL` 前复查退出/完成状态及 `PGID` 等待。另去掉强停的同用户或已获准校验，零派发断言应失败。 |

### 8.2 实机/系统级

1. 04 后可以验证 AppList、主屏 `open` 和普通 shell。目标机检查 UID 2000、正常/非零退出、有界输出、`root=true` 拒绝和新旧 P 执行次数。覆盖超时、STOP、绑定断开及重新连接后精确受管组收尾。
2. 05 通过后，在 OnePlus ColorOS 16 上使用**普通三方/夹具应用（`u:r:untrusted_app:s0`）**验证 UID `2000`（`u:r:shell:s0`）对 `ps -A -o PID,UID,NAME` 和 `/proc/<pid>/stat` 的完整可读性，并核验 `IPackageManager.checkUidPermission(FORCE_STOP_PACKAGES)` 实时读取结果；用受控测试目标跑虚拟屏 `open/claim/handoff/close/kill`，核对主屏与虚拟屏之间的展示和归属变化、借用保护、关闭资格及强停后真实的任务/进程证据，并使用测试目标的前台服务或播放场景核验 `allow_stop_playback`。
3. 定向故障注入覆盖权限拒绝、只读取到部分进程、当次工作被撤销、任务/显示 ID 复用、启动回执缺失和恢复。记录设备原生结果与注入结果。旧 ADB 后端执行受影响回归。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md`。分别记录应用与 shell 两条路径的依赖提交、设备/ROM、命令、权限和身份判据、派发次数、实际结果与未确认收尾。只保存允许汇总的证据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖 | 04 后可开工，虚拟屏实机验收需要 05。 |
| 能力选择 | Shizuku 使用可证明的目标用户强停能力。ADB 沿用原默认。普通 shell 执行 UID 2000，显式 root 拒绝。 |
| 验收边界 | 使用受控测试目标。整组部署与发布由 07 完成。 |

### 9.2 未决

- **ROM 权限与三方应用进程可见性实测。** 实现者开工时复核 04 的后端，并在 OnePlus ColorOS 16 上核实 UID `2000` 经 `IPackageManager.checkUidPermission` 核验 `FORCE_STOP_PACKAGES`（及必要时的跨用户权限），以及读取普通 `untrusted_app` 夹具进程列表与 `/proc/<pid>/stat` 的实际结果。提交验证记录前标明证据窗口；若目标用户、权限或关键身份不可确认，该组合保守拒绝，交由用户在阶段确认时决定受支持范围。
- **已实锤受管 shell 存活与终止缺陷群。** 已从源码确认 4 处基线缺陷：`android/shell.go:357` `shellIdentityAlive`、`android/shell.go:298` `TerminateManagedShell`、`android/shell.go:228` `InspectManagedShell` 配合 `engine/shell.go:843` `confirmUnresolvedShell`，以及 `shellrunner.sh:47-54`/`:83`/`:99`。开工时按仓库缺陷流程先红复现，记录代码归因与同类核查，并在保持 `shellrunner.sh` `version=1` 与 `start_v1`/`done_v1` 格式和账本字段不变的前提下完成修复；仅当目标机工具链限制导致必须调整 runner 格式时，先修订提案并由用户确认。
- **公开语义与错误分流确认。** 在 06 开工确认时一并敲定 `app.kill` 能力不可确认与非 STOP 派发前通道失联统一映射为 `503 device_unavailable`，以及契约版本沿用安排。

## 10. 实施顺序

1. 核对 04 的认证、连接代次、设备命令与数据流协议，锁定两条验收线。
2. 接通查询和生命周期原语，替换 Shizuku 强停门禁并回归任务归属、播放和单次派发。
3. 接入固定受管 runner 与有界数据流，完成存活证据先红复现、三态处理、超时和恢复回归。可与不共享文件的应用守卫工作并行。
4. 先完成主屏与受管 shell 的目标机验收，05 通过后执行完整虚拟屏生命周期闭环及受影响的 ADB 回归。
5. 按专题流程完成正式文档审计、实现提交与归档，向 07 交接两条实际通过的验收证据。
