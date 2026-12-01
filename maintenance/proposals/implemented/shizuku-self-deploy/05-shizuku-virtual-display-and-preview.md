# 提案：接入 Shizuku 虚拟屏与实时预览

状态：已实现，Shizuku 主屏与虚拟屏会话、实时预览、定向输入、用户 STOP 与丢屏撤权已验证；实机未覆盖项见 §11.2。
实现提交：`b2f47499221b20debea9e0a3b5f3dbd89c8ea851`。
基线提交：`509e7e741d9543478a223898a3246e85db884918`（分支 `master`，2026-12-01）。前置 04 实现提交 `6be3970`，桥接关闭修复 `a138322`。
适用范围：已通过 04 验收的 Shizuku 后端、Android 16 ARM64 目标机、虚拟屏会话及控制 App 实时预览。
影响范围：控制 App 显示助手和 Surface 生命周期、`internal/android` 显示探测、`internal/engine` 创建回执与定向收尾、私有控制同步与 04 桥接的显示事实、相关验证与正式文档。
契约（`/api/*` 字段与 `contract_version`）：沿用现有公开结构和状态值，契约 37 与发行号不变。私有控制同步与 04 桥接按 §6.1、§6.5 扩展，不新增或修改 `/api/*` 字段。Shizuku 路径允许 IME 策略降级，创建后证据不足时按现有 `uncertain` 表达。已激活的虚拟屏经证据确认丢失时撤销该会话。

本文定位以基线为准。实施依赖[04 Shizuku 设备后端](04-shizuku-device-backend.md)。开工前已按 04 已验收的连接身份、IPC 和固定 uiautomator 入口复核当前代码，并按 2026-12-01 开工讨论修订。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

## 0. 摘要

在 04 的受控通道上接入 UID 2000 的虚拟屏助手。准备、创建及发布继续服从 Go 引擎的账本和命令授权：Go 先落账创建意图，再经 04 认证桥接请求 App 按次独立绑定专用显示 UserService，取得绑定后再重验授权、开放 `create_display` 投递，App 才执行唯一一次 Android CREATE。每个创建命令有独立的 Android 显示、专属名称和释放凭据。控制 App 复用现有 GPU/预览和 ImageReader 退路。IME 隐藏是可单独确认的属性，显示可用性由同代次的创建、探测和所有权证据决定。显示助手在正常 CLOSE 前显式释放，异常死亡由系统回收；App 检测到丢屏时经控制同步上报，引擎立即撤销匹配会话。

## 1. 问题

### 1.1 现象与代价

当前虚拟屏助手按 UID 0 启动和验收，创建时还把 IME 隐藏设为成功条件。Shizuku 授权提供的是 UID 2000。改动身份时还必须考虑三个独立事实：一次晚到的创建可能只剩设备侧资源；旧屏和新屏可能同时出现在 Android 的显示列表里；App、引擎与助手三方看到的显示事实可能不同步。前两者决定如何收尾与截图，第三者决定可用性判定和丢屏撤权。

### 1.2 证据链

- Go 先排入尚不可投递的 `create_display`，保存账本，再启动助手，最后重验工作授权并开放命令投递。得到 App 成功回执后，服务仍探测显示并在 `activateSession` 中重验归属。 [start.go:114](../../../../internal/engine/start.go#L114) · [start.go:139](../../../../internal/engine/start.go#L139) · [start.go:155](../../../../internal/engine/start.go#L155) · [start.go:264](../../../../internal/engine/start.go#L264)
- 当前 helper 用 `su -c` 启动，入口要求 UID 0，App 的事件 Binder 也只收 UID 0。系统显示创建使用现有可信显示标志、固定名称 `MobileUseAgent` 和 App 包名。AOSP 会校验非 root 发起者的调用包名与 UID 归属。 [helper.go:34](../../../../internal/android/helper.go#L34) · [helper.go:57](../../../../internal/android/helper.go#L57) · [RootDisplayMain.java:107](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L107) · [RootDisplayMain.java:296](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L296) · [RootDisplayConnection.java:33](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L33) · [AOSP 显示服务](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java)
- 创建和复核当前都要求读到 `IME_HIDE`，App 侧成功回调同样检查这个值。AOSP 把设置 IME 策略作为窗口管理权限检查。 [RootDisplayMain.java:308](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L308) · [RootDisplayConnection.java:274](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L274) · [AOSP 窗口管理服务](https://android.googlesource.com/platform/frameworks/base/+/android-16.0.0_r2/services/core/java/com/android/server/wm/WindowManagerService.java)
- 现有 App 以创建命令 ID 作为显示代次。退休会使预览失效，已就绪的 GPU 消费端保留到对应清理结算，App 可用原 callback token 补偿释放。对照源码核实：`VirtualDisplayHost.java:107` 的 `long epoch = existing.verifyEpoch++;` 为后缀自增，导致同命令 `VERIFY` 在 `:116` 与 `:251` 的 `verifyEpoch != epoch` 恒为真并始终回 `display_create_cancelled`（已确认的基线缺陷，开工时按仓库流程先红复现修复）；同时 `RootDisplayConnection.java:497` 的 `Capability.release()` 当前是在 App UID 下直接调用 `IDisplayManager.releaseVirtualDisplay(token)`，其在 Android 16 上对 UID `2000` 所建屏幕是否被系统放行尚需实测。 [VirtualDisplayHost.java:107](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L107) · [VirtualDisplayHost.java:251](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L251) · [VirtualDisplayHost.java:487](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L487) · [RootDisplayConnection.java:497](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L497)
- 现有 `ProbeDisplay(ctx, displayID)` 在引擎内共有 **9 个直接调用点、6 个文件**（`capture.go` 3 处、`wait_for.go` 2 处，`act.go`、`snap.go`、`openapp.go`、`cleanup.go` 各 1 处；`start.go` 只经 `capture.go:28` 的 `waitDisplayExists` 间接调用），均未传 `generation`，将逻辑 ID 与全局唯一的 `MobileUseAgent` 标签结合，多个同名候选会返回不可确认。`start.go:313-321` 对所有 `CreateResult=false`（包括 `display_create_timeout`、`display_helper_died`、`display_create_unconfirmed`）一律映射为 `not_executed` 且不附带 `Cleanup`；Go 现有 `AppCommandResult` 只有 `command_id/ok/error_code`，无法判断 App 是否跨过 CREATE 派发边界；`control.go:76-93` 的 `SyncApp` 收到 `display=null` 时只更新 `e.app.Display`，不会主动撤销已激活会话。 [capture.go:22](../../../../internal/engine/capture.go#L22) · [capture.go:151](../../../../internal/engine/capture.go#L151) · [capture.go:1258](../../../../internal/engine/capture.go#L1258) · [wait_for.go:270](../../../../internal/engine/wait_for.go#L270) · [wait_for.go:411](../../../../internal/engine/wait_for.go#L411) · [act.go:543](../../../../internal/engine/act.go#L543) · [snap.go:144](../../../../internal/engine/snap.go#L144) · [openapp.go:118](../../../../internal/engine/openapp.go#L118) · [cleanup.go:366](../../../../internal/engine/cleanup.go#L366) · [device.go:715](../../../../internal/android/device.go#L715) · [device.go:794](../../../../internal/android/device.go#L794) · [start.go:306](../../../../internal/engine/start.go#L306) · [responses.go:1233](../../../../internal/protocol/responses.go#L1233) · [control.go:76](../../../../internal/engine/control.go#L76)
- 04 的 Shizuku 控制长连**没有 App→Go 消息通道**（`Channel.monitor` 把对端任何字节视为关闭），App→Go 的既有本机认证事实通道是 HTTP 控制同步。`AppSyncRequest` 目前没有显示丢失字段；因此丢屏上报必须扩展控制同步，而不是复用桥接。 [listener.go:501](../../../../internal/android/shizuku/listener.go#L501) · [responses.go:1256](../../../../internal/protocol/responses.go#L1256) · [control.go:16](../../../../internal/engine/control.go#L16)
- Shizuku 后端当前以 `Config.ShizukuPrimaryOnly` 同时承担“仅主屏”和传输代次校验，`engine.go:775/813` 在虚拟模式下直接返回 `mode_not_selected`；要接通虚拟屏必须拆分能力标记并保留传输代次校验。 [engine.go:103](../../../../internal/engine/engine.go#L103) · [engine.go:775](../../../../internal/engine/engine.go#L775) · [engine.go:813](../../../../internal/engine/engine.go#L813) · [operations.go:464](../../../../internal/engine/operations.go#L464) · [main.go:85](../../../../cmd/device-service/main.go#L85)
- Shizuku 执行服务的固定命令白名单已有显示 dump 与定向截图，缺显示创建、释放和正逻辑 ID 输入的支撑；输入目前只接受 `input -d 0`，无法向虚拟显示定向输入。 [ShizukuUserService.java:301](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L301) · [ShizukuUserService.java:342](../../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L342)
- 2026-12-01 开工讨论前，主 agent 已在唯一在线 PKR110 上用 UID 2000 的独立 `app_process` 能力预探（不使用 root、不安装新包；预探确实创建过显示、设置过 IME 并启动过受控任务，故不称“只读”）。原始输出不入库；实施期先写 [05 验证记录](../../../verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md) 草稿，归档时入库正式记录（该文件在实现提交/归档阶段创建）：

| 预探项 | 实测结果 |
| --- | --- |
| UID 2000 创建可信虚拟屏 | 以包名 `com.android.shell`、标志 `PUBLIC \| OWN_CONTENT_ONLY \| DESTROY_CONTENT_ON_REMOVAL \| TRUSTED`、51 字符名称 `MobileUseAgent-<uuid>` 创建成功，取得正逻辑 ID |
| 专属名称完整输出 | `dumpsys display` 的 `DisplayDeviceInfo`/`mUniqueId` 与 `dumpsys SurfaceFlinger --display-id` 的 `displayName=` 均完整显示 51 字符；`mUniqueId` 含 `virtual:com.android.shell,2000,<name>,<n>`，owner 为 `com.android.shell (uid 2000)` |
| IME 隐藏 | `IWindowManager.setDisplayImePolicy(id, IME_HIDE)` 成功，`getDisplayImePolicy` 读回 `2` |
| 显式释放 | 在 UID 2000 进程内调用 `IDisplayManager.releaseVirtualDisplay(token)` 成功，随后逻辑显示与 SurfaceFlinger 条目均消失 |
| 目标上屏 | `am start --display <id>` 从 shell 身份把受控目标任务拉到虚拟屏成功（设备锁屏时截图仍为锁屏画面） |
| 列表时序 | 创建后立即读取 `SurfaceFlinger --display-id` 可能短暂缺失该条目，稍后读取出现；探测沿用现有重试窗口 |

- 调研期间，目标 OnePlus 的普通 ADB shell 已能创建可信虚拟屏、设置并读回 IME 隐藏、截图和释放。该结果只作 UID 2000 能力前置。Shizuku App 绑定、回调身份、预览和异常收尾都需要本阶段单独实测。

### 1.3 为什么直觉会出错

只把 UID 0 换成 2000 会把同 UID 的其他进程也纳入信任。只拿到正数 display ID 无法确认归属或截图目标。助手退出或 CLOSE 回执说明收到局部证据，物理屏幕是否消失还要单独核对。IME 结果也不能证明虚拟屏和预览是否有效。App 进程是否能看到 UID 2000 创建的显示、能否跨 UID 释放，都不能由代码推演代替实测。

## 2. 目标与非目标

- 让 04 的 Shizuku 后端通过现有控制命令创建、重验并定向释放一个可信虚拟屏，保留 Go 对 O/P、输入授权、会话和恢复的唯一权威。
- 在有权限的设备保持 IME 隐藏。目标 ROM 拒绝或无法确认策略时，根据本提案的独立判据保留显示与截图能力。
- 复用现行预览消费端、窗口、独立预览页和 ImageReader 退路。05 验收显示内的观察、截图、输入和收尾。受控测试目标由主 agent 经 ADB 布置到虚拟屏，业务任务迁移、关闭、强停与受管 shell 由 06 验收，完整发布由 07 验收。
- 在 06 接通前，Shizuku 虚拟会话对 `app find/list/open` 与 `claim/handoff/close/kill` 在认领 O 之前继续按现有 `unsupported_feature` 拒绝，不因模式放行而进入应用生命周期分支；虚拟屏物理释放仍可独立结算，任务与 recents 如实保持 `unconfirmed`。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 暂用主屏 | 沿用 04 的主屏会话 | 最小实现量，虚拟屏功能留待之后 | 两种显示模式无法等价替换，现有虚拟屏使用场景缺失 |
| R2 让 04 的常驻 UserService 同时持有显示 token | 设备执行与显示资源共用进程，按请求释放具体 token | 复用一个绑定，要在同进程内隔离卡住的系统调用及退休代次 | 结束单个显示可能牵连整个设备通道，token 退役与进程退役分离 |
| R3 每个创建尝试使用独立的 Shizuku 显示助手 | App 通过 `Shizuku.UserServiceArgs` 为该命令分配独立 `tag`、`processNameSuffix` 与 `daemon(false)` 绑定助手，由对应进程持有显示 callback token | 有额外进程启动与精确清理成本，需要验证按尝试分离服务、冷启动满足预算且 `unbindUserService(..., remove=true)` 不牵连 04 常驻执行服务 | 绑定标记复用或迟到实例误接入时，可能影响错误的代次 |

采用 R3（2026-12-01 开工讨论确认）。它是唯一能按尝试隔离阻塞、死亡和释放凭据的路线。绑定形状以固定依赖的 `Shizuku.UserServiceArgs`（`tag`、`processNameSuffix`、`daemon(false)`、`version`）与 `unbindUserService(args, connection, remove=true)` 为准，目标机行为以里程碑 0 的实测结论判定。R3 的进程隔离、冷启动耗时、`remove=true` 不牵连常驻执行服务，以及 App UID 跨 UID 释放的实机证据按 §9.2 在实现首个里程碑内关闭；若无法建立该进程隔离，停止实现并回到讨论确认 R2 的受控替代方案。 [固定 Shizuku API 13.1.5](../../../../third_party/shizuku-api/README.md)

## 4. 判据

### 4.1 准备、身份与单次派发

- 保留 `持久化创建意图 → 准备助手 → 重验授权并使 create_display 可投递 → App 核对并执行 CREATE`。虚拟屏创建意图与账本先落盘；Go 经 04 认证桥接向 App 发出一次 `prepare_display`（携带创建命令 UUID 与 App 实例 UUID），App 才按该命令绑定专用显示 UserService；绑定完成回执后，Go 在短锁内重验工作、STOP、会话和模式代次，通过后才置 `create_display.Ready`。准备阶段禁止 CREATE。
- 绑定身份至少包括 App 实例、04 当前连接代次、创建命令 ID 和本次助手 Binder。App 回调还核对预期 UID 2000、私有接口描述符、创建命令 UUID、App 实例 UUID 和请求号；助手核对发起 App UID、命令 UUID 与实例。两端都用实际授权绑定对象和该次交易证据确认来源，不把“同 UID”或“绑定成功”本身当成身份。
- 准备登记归 App 的 Shizuku 控制侧持有：桥接数据线程读取已认证请求后按 `kind` 分流，`prepare_display` 在独立的准备线程执行（不与普通命令共用单槽执行器），绑定等待上限 8 秒；发起准备的一层持有该次回执并只在成功或受控失败时写一次，迟到绑定按本地 generation 立即解绑并丢弃。登记以创建命令 ID 为键，记录 App 实例、桥接连接代次、绑定 session 与端点状态；以下事件关闭登记并按需解绑：准备失败或超时、`cancel_create` 命中该命令（即使尚未生成 `VirtualDisplayHost.Attempt`）、STOP、App 实例变更、控制连接断开、助手丢失。**CREATE 消费是一次性移交，不是关闭**：App 在派发 CREATE 前把准备凭据销号，由对应 `VirtualDisplayHost.Attempt` 接管原绑定、Binder、释放凭据与代次身份；消费本身不解绑。活跃定向输入匹配该尝试已确认的显示（App 实例 + 桥接连接代次 + 创建命令 UUID + 助手状态 + 该尝试创建的正 ID），不要求准备登记仍然存在。STOP 在同一短锁内关闭准备登记与当前尝试的派发 gate，绑定回收在有界异步路径执行。迟到的旧绑定只触及原尝试，不得影响新尝试。若 `cancel_create`/STOP 先于异步准备线程完成登记，App 按原创建 UUID 记录取消标记：此后到达的同 UUID 登记必须立即关闭并解绑，不得重新生效；已发出准备往返但被取消、仍未被 CREATE 消费的登记在 8 秒上限内回收，回收结果只记诊断。Go 在收到准备回执前一直以 10 秒预算持有原命令，不派发 CREATE。
- 定向输入的授权边界分两层：`input -d <正 ID>` 由 App 执行代理按上一段的活动尝试记录校验；固定 u2 RPC 承载的文本聚焦、写入与提交不在该 shell 输入白名单内，继续依赖 Go 的同代目标校验与既有 RPC 结果判据，本阶段不改变该边界。私有定向输入请求除数字显示 ID 与传输代次外，必须携带原 App 实例 UUID 与创建命令 UUID：Go 在普通工作接纳时把会话显示代次写入工作上下文，适配器在每次命令与截图请求中填充；App 在派发前用这两个值与活动尝试记录比对，旧创建 UUID 搭配被复用的同值显示 ID 必须拒绝。
- 每个命令最多派发一次 Android CREATE。相同命令的复核只检查其已知显示。晚到、重复或不可认证的准备回调不能占有新屏。迟到且确属本次尝试的助手只可进入本次清理。
- 继续使用原可信显示标志 `PUBLIC | OWN_CONTENT_ONLY | DESTROY_CONTENT_ON_REMOVAL | TRUSTED`。在 UID 2000 下，以经系统核对属于该 UID 的包名 `com.android.shell` 发起。root 后端保留现行 UID 0 身份、包名和 `MobileUseAgent` 名称。 [AOSP 显示创建检查](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java)
- 显示 UserService 由 Shizuku 构造时捕获项目 App UID；所有入口要求 `Binder.getCallingUid()` 等于该 UID，且自报 `Process.myUid() == 2000`。准备回执带同一 UID，Go 与 App 双侧核对。`destroy` 事务只接受 Shizuku shell/root 服务调用。

### 4.2 创建、重验与 IME

| 证据 | 处理 |
| --- | --- |
| 准备失败或取消发生在设备 CREATE 之前，有零派发证据 | 结束该次创建，映射为 `OutcomeNotExecuted`；App 回执同时报“未跨派发边界”。 |
| CREATE 已派发或可能已派发，随后超时、Binder 死亡、回复缺失或结果不完整 | 用现有 `uncertain` 保留创建事实未知，并按 `start.go:185-198` 的形态附带 `Cleanup` 视图。 |
| 完整创建回执、正逻辑 ID、App 验证显示存在（或 App 不可见时由助手报告几何并由 Go 探测绑定），且 Go 探测能绑定同一代次 | 再重验工作、STOP、会话及代次，成功时才激活会话。关联的 IME 结果独立记录。 |

首次创建同一屏时尝试一次隐藏并读回。在 OnePlus PKR110 上 `com.android.shell` 已具备 `INTERNAL_SYSTEM_WINDOW`，正常路径可确认 `hidden_confirmed`。明确拒绝设置时按系统默认行为运行；设置或读回证据不全时记录 `unconfirmed`。后两类都要求显示归属、可用性和发布门禁通过才可继续；降级或未确认状态只写入白名单诊断日志和控制 App 本地诊断摘要，不新增或修改 `/api/*` 字段，也不作为创建成功条件。复核时确认屏幕和代次，更新能实际读到的 IME 状态。Shizuku 路径既不更改系统默认输入法，也不要求键盘一定出现在某块屏幕。root 后端保持现有隐藏判据。

派发边界映射统一收口到 root 与 Shizuku 两条路径（2026-12-01 开工讨论确认，对齐硬约束 #8）：`AppCommandResult` 增加可选 `dispatched` 事实，由 App 的 `DisplayAttemptGate` 在 CREATE 派发窗口给出。`waitForDisplay` 按三种事实分别处理：

| App 回执事实 | Go 结果 |
| --- | --- |
| 同一命令、同一 App 实例的失败回执且 `dispatched=false` | `OutcomeNotExecuted`（明确的零派发证据）。 |
| 同一命令、同一 App 实例的失败回执且 `dispatched=true` | `OutcomeUncertain`，并按 `start.go:185-198` 形态附带原会话 `Cleanup` 视图。 |
| 期限内没有匹配回执、回执不完整、或回执省略 `dispatched`（旧 App/半成品） | `OutcomeUncertain`，附原会话 `Cleanup` 视图；不推断未执行。 |

`dispatched` 在 `transact` 前置位，属保守边界：可能包含可证明本地零派发的局部失败，此时按 `uncertain` 保守表达，不伪造“未执行”。App 只在存在正面零派发证据时显式回 `dispatched=false`（`cancelledBeforeDispatch()`、参数/身份拒绝、绑定失败或准备端点缺失等派发前路径），已跨派发边界或无法证明时回 `true` 或省略；回执必须读取结算时的实际 gate 状态，不得固定填写。STOP 终态优先：STOP 已结束原会话时，`waitForDisplay` 走既有撤权/终态路径，迟到回执不改变 STOP 结果；命令已随 STOP 移除后，迟到回执不匹配任何当前命令，只可进入原尝试的收尾证据，不得恢复发布权或产生新 O。

### 4.3 显示身份与采集

- 为 Shizuku 新建屏采用由创建命令 UUID 派生的专属名称 `MobileUseAgent-<create-command-uuid>`（共 51 字符）。2026-12-01 预探确认 ColorOS 16 的 `dumpsys display` 与 `dumpsys SurfaceFlinger --display-id` 完整显示该名称不截断，`mUniqueId` 还包含创建 UID。App 验证 `display ID + 专属名称 + 持有的助手`；App 若读不到该显示（待实机确认），改由助手回报请求几何与名称、App 只核对助手身份，Go 继续用设备事实探测。Go 用内部代次在逻辑显示和 SurfaceFlinger 结果中验证同一身份，得到唯一的 64 位 SFID。名称是设备侧身份线索，公开 generation 仍使用现有创建命令 ID。
- 引擎内 9 处 `ProbeDisplay` 调用点改用统一的内部探测目标 `displayTarget`（`primary` / `virtual{id, generation}`），从而覆盖启动探测、截图/输入准入、两代共存、数字 `displayID` 被复用以及 `CREATE` 超时未拿到 `displayID`（`displayID == 0`）时按专属名称核验孤屏；主屏目标保留显式分支，不与孤屏语义混用。读不到完整结果、存在歧义或无法关联时返回现有不可用/未确认。主屏和现有 root 标签继续走其原有探测路径。
- 收尾路径的物理核验必须可达：普通收尾从 `context.Background()` 起步时，只读探测绑定当前已发布的传输代次（`device.WithTransportGeneration`）；没有可用通道时探测返回不可用并保持显示事实 `unconfirmed`，不伪造缺席。已知逻辑 ID 的虚拟目标按 `id + 原名称` 核验，未知 ID 的虚拟目标只按名称核验；执行收尾复核（`ui_execution.go`）与重启恢复使用同一目标规则。数字 ID 被新代次复用时，按原名称核验旧屏可独立进行，但禁止对复用该 ID 的新任务执行清理。精确释放仍绑定原 App 实例与原尝试。
- 05 的收尾只结算显示与执行事实：Shizuku 虚拟会话尚无任务枚举/回收能力时，任务与 recents 按实际读取到的证据报告；缺少枚举/回收证据时保持 `unconfirmed`（不伪造 `confirmed`），且不阻塞显示释放结算；对应能力由 06 接通。
- 旧屏仍在列表里时，可按明确的不同身份观测新屏。数字 ID 被复用时禁止将旧回执、截图或收尾凭据用于新屏。只能依据完整、明确的设备事实确认旧目标不存在。

### 4.4 STOP、迟到结果与物理释放

1. 本地 STOP 的同步部分只做三件事：递增本地命令 epoch、置 `stopPending` 并停用当前预览、递交独立 STOP 请求。Go 继续走独立 STOP 入口，撤权、封闭派发、取消工作后安排有界收尾。Binder CLOSE、`unbindUserService(..., remove=true)`、渲染关闭和进程退出都在有界清理线程执行，不进入 STOP 的等待链；`displays.release()` 在 STOP 路径上只发出单次异步 CLOSE，不做同步系统事务或解绑。正常 `CLOSE` 仍有界等待助手先显式释放再退出；CREATE 卡住或 CLOSE 长时间无回执时，按该尝试的代次执行有界强制销毁（解绑移除助手进程，由 `binderDied` 与 Go 双次缺席探测承担回收证据），并如实记录该段是强制路径。
2. 已提交 CREATE 的尝试保留 `Surface` 和自己的释放凭据，直到明确结算或原助手死亡。保留可能迟到的正 ID 供原尝试清理，原会话和预览都不因此重新生效。未派发时才按原有快速路径释放准备资源。
3. 收尾按 App 实例和原创建命令取消，或按 App 实例、原显示 ID、代次及该次 callback token 释放。释放链分层处理：正常 `CLOSE` 路径由 UID `2000` 显示助手在退出前先显式调用 `IDisplayManager.releaseVirtualDisplay(displayToken)` 再退出；异常死亡路径依靠 `IVirtualDisplayCallback.binderDied` 触发系统自动回收。使用 Shizuku 的解绑时要求观察实际销毁，绑定或解绑成功本身不证明 Android 释放。
4. App 侧 `Capability.release()`（App UID `10xxx` 跨 UID 调用）须在 Android 16 目标机实测验证是否被 `DisplayManagerService` 放行：若放行则保留为辅助补偿；若被拒绝则不以它作为清理确认门槛，改以助手显式释放或 `binderDied` 配合 Go 双次明确缺席 `ProbeDisplay` 确认（必要时结合 04 通道核验），App 侧结果只作诊断。无可信 ID 的尝试按专属名称核对可读的逻辑显示和 SurfaceFlinger 事实，无法确认则保留 `unconfirmed`。双次明确缺席只有在同时具备“原 CREATE 不可能再落地”的终结证据时才用于确认释放：该尝试的派发 gate 已结算，或已因助手死亡/解绑而终结，且不存在仍在途的 CREATE 接受者；否则缺席只降低置信度，显示事实保持 `unconfirmed`。Go 重启且原尝试没有正 ID 时，按原 App 实例与创建 UUID 发 `cancel_create`；已有正 ID 时按原 App 实例、显示 ID 与代次发 `close_display`。显示确认一旦成立，不被执行收尾复核或任务清理结果重置。对旧目标的物理核验超时走退休路径，逻辑交接继续遵守 5 秒上限。
5. 显示助手死亡只影响其尝试。App 在已就绪后观察到关联尝试的显示丢失时（`DisplayManager` 移除、助手 Binder 死亡、显示入口消失，或 App 不可见该显示时由助手 `IVirtualDisplayCallback` 停止回调与 Binder 死亡提供来源），沿现有本机认证控制同步上报关联 `(app_instance, create_command_id, display_id, generation)` 的显式丢失事实；App 保留该事实直到对应同步请求成功。引擎在短锁内把它记录到原代次：会话仍在 `starting` 时否决随后的激活提交并立即终结该次启动，会话已 `active` 时立即撤销并启动收尾，均不等下一次 MCP 工具调用；同时保留已确认动作结果，按原目标收尾。启动窗口的归属判定**不要求 Go 已知正 ID**：以已认证 App 实例、当前已投递创建命令及代次确定归属，事件自带的正 ID 只作证据；Go 已保存正 ID 时再交叉核对。因此首个心跳即可为 `display=null` 加同代 `display_lost`，仍能终结原启动并附原 `Cleanup`。`active` 会话仍要求完整身份匹配（App 实例、创建命令/代次、显示 ID 与代次）。不匹配的旧代次、旧 App 实例或退休尝试只记诊断，不改变当前会话。STOP 与丢失同拍时保留 STOP 终态与原因，丢失只结算资源。04 的设备通道仍可用时继续用于核验和后续新会话。04 主通道失联时按 04 的会话终态与重连规则处理。Go 重启后若原 App 仍持有本次尝试，继续用原控制命令及代次精确关闭。若 App 已变更实例，借助真实 Binder 死亡和探测证据核对，新的 App 实例不认领旧释放权。验收分别记录 App 检测到丢失到同步发出、引擎收到同步到撤权两段耗时，并覆盖首拍 `display=null` 加同代事件、伪造事件与旧代迟到事件三种对照。
6. `display=null` 心跳本身不构成丢屏证据（App 重启、控制服务重建或正常待机都可能出现），只有匹配的显式丢失事实才触发即时撤权。

AOSP 使用 callback token 定位释放对象，并处理 token 的死亡。目标机上的显式释放、助手死亡和 App 侧补偿是否有足够证据，必须分别验证。 [AOSP DisplayManagerService](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java) · [AOSP VirtualDisplayAdapter](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/VirtualDisplayAdapter.java)

### 4.5 预览

保留现有每代 GPU `SurfaceTexture` 消费端、悬浮小窗和独立预览页。复用无 GPU 消费端时的 ImageReader 路径及已有状态提示。STOP、丢屏或代次变更立即停用旧预览，消费端实际释放仍服从该次创建结算和退休清理。截图继续读取绑定到同代次的 SFID。系统安全画面限制由现有路径处理。

## 5. 算法

1. Go 在 04 当前通道为已落账的创建请求发出 `prepare_display`。App 异步按次绑定专用显示 UserService，取得其私有协议端点并核对 UID 2000 与尝试身份，准备期间禁止 CREATE；准备超时或授权失败时回执零派发。
2. Go 在原工作仍有效时重验授权，通过后置 `create_display.Ready` 并经控制同步投递。App 再次检查本地命令 epoch 和 STOP，准备同代次的 GPU Surface 或已有退路，并从准备注册表取得本次尝试的端点。
3. App 只派发一次 CREATE。助手在 Android 系统调用前交付精确释放凭据，然后创建可信屏并按判据单独处理 IME。App 接收结果时先结算该次尝试，再据当前权限决定是否报告可用 descriptor 或走退休。Go 进行同代次显示探测与条件化激活。
4. STOP、超时、明确关闭与 Binder 死亡均按原尝试身份汇入收尾，已发命令的迟到结果只更新该次清理证据。用户操作、系统退出和资源消失分别验证。
5. 04 通道重连后按其规则建立新代次。显示助手仍针对新创建命令独立绑定。旧尝试的回调及释放请求只触碰旧凭据。已就绪尝试的丢屏事实由 App 经控制同步上报，引擎即时撤权。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/engine/`（`engine.go`、`start.go`、`capture.go`、`act.go`、`snap.go`、`openapp.go`、`wait_for.go`、`cleanup.go`、`ui_execution.go`、`retirement.go`、`app.go`、`shell.go`） | 拆分后端能力标记：`Config.ShizukuPrimaryOnly` 拆为 `ShizukuBackend`（传输代次与主屏/应用/受管 shell 门禁）与 `ShizukuVirtualDisplay`（允许 virtual 模式）；`engine.go:775/813` 按两者组合判定模式，`operations.go`/`cleanup.go` 的传输代次校验保留，`app.go`/`shell.go`/`start.go` 的既有 Shizuku 拒绝语义不变，并新增 06 生命周期四操作在虚拟会话认领 O 前的拒绝。9 处 `ProbeDisplay` 调用点改用内部 `displayTarget`（主屏/已知 ID 虚拟/仅名称虚拟），`waitDisplayExists`、`displayAbsent`、`verifyImageTarget` 与收尾/执行复核/恢复的只读探测贯通，只读探测绑定当前已发布传输代次。`start.go` 的虚拟屏路径以新的助手准备入口替换 root `StartDisplayHelper`，保留账本与命令投递顺序。`waitForDisplay` 按§4.2 三态映射并补 `Cleanup` 视图。`control.go` 的 `SyncApp` 接入 `display_lost` 事实的锁内匹配、启动窗口否决激活与已激活会话即时撤权。 |
| `internal/protocol/` | `AppCommandResult` 增加可选 `dispatched` 布尔；`AppSyncRequest` 增加可选 `display_lost` 结构（`create_command_id`、`display_id`、`generation`，App 实例复用既有字段）；严格 JSON 接入保持既有规则。公开 `/api/*` 结构与契约版本不变。 |
| `internal/android/helper.go`、`device.go`、`shizuku.go`、`shizuku/bridge.go` | 保留旧 root 助手入口。新增 04 桥接原语 `prepare_display`（携带创建命令 UUID 与 App 实例 UUID，要求回执 UID 2000 与命令匹配），并作为 Shizuku 后端的助手准备入口。`ProbeDisplay` 增加 `generation`：Shizuku 后端按 `MobileUseAgent-<generation>` 精确匹配唯一 SurfaceFlinger 条目并核对逻辑显示；`displayID == 0` 时按名称核验孤屏；root/主屏保持原判据。定向输入继续使用既有 `input -d <display_id>` 命令：桥接的显示相关命令与截图请求携带原 App 实例 UUID 与创建命令 UUID（Go 从普通工作上下文填充），App 按活动尝试记录校验；root 路径不消费这些字段。 |
| `cmd/device-service/` | 按私有后端分别注入 `ShizukuBackend` 与 `ShizukuVirtualDisplay`；`backend=shizuku` 不再等同“仅主屏”。 |
| `android-control/app`（`RootDisplayMain`、`RootDisplayConnection`、`VirtualDisplayHost`、`ControlService`、`ServiceClient`、`DisplayAttemptGate`） | 先红复现并修复 `verifyEpoch` 基线缺陷（抽出可测的复核序号逻辑并补 JVM 回归）。把显示助手协议核心从 `RootDisplayMain` 抽出，供 root 入口和 Shizuku 显示 UserService 共用；CREATE 携带显示名称与包名（root 保持 `MobileUseAgent`/`com.mobileuse.vnext`，Shizuku 用专属名称/`com.android.shell`）。事件 Binder 按连接记录的预期助手 UID（0 或 2000）校验。`VirtualDisplayHost` 的 `Attempt` 通过显示连接抽象接收已准备端点；Shizuku 尝试的创建成功不再以 IME 隐藏为条件，IME 结果写入白名单诊断日志与本地诊断摘要。CLOSE 路径在 Shizuku 助手内显式释放后退出；App 侧补偿释放只作诊断。`requestStop()` 的同步部分不触发解绑或渲染关闭，CLOSE/强制销毁走有界清理。`ControlService` 在命令回执中上报 `dispatched`、在 `cancel_create` 时同时撤销准备登记、在显示丢失时暂存关联事实直到同步成功；不新增 `/api/*` 字段。 |
| `android-control/shizuku`（新增 `IShizukuDisplayService.aidl`、`ShizukuDisplayService`、显示绑定 session；扩展 `ShizukuDevelopment`、`AppShizukuBridge`、`ShizukuUserService`） | 新增按次独立绑定的显示 UserService 与绑定 session（独立 `tag`、`processNameSuffix`、`daemon(false)`、version），复用既有授权/实时许可/死亡通知骨架；`destroy` 仅接受 Shizuku 服务调用。桥接新增 `prepare_display` 种类与显示相关请求字段；`prepare_display` 走独立准备线程与准备登记（§4.1），`cancel_create`、STOP、实例/连接变更都关闭登记并按原 UUID 封闭迟到登记。执行服务的定向输入白名单接受受管显示的有界 `-d <id>`，但 App 执行代理只接受与活动尝试记录完全匹配的正 ID（App 实例、桥接连接代次、创建命令、助手状态一致且是该尝试创建的显示；CREATE 消费后由 `Attempt` 接管该记录）；STOP、丢屏、解绑或重连立即失效该记录，正 ID 不得降级为主屏，同值 ID 重新出现不自动获得执行资格。 |
| `VirtualDisplayRenderer`、预览页和悬浮预览 | 复用同代消费端、转屏以及现有界面接线。丢屏/STOP 时立即停用旧预览（显式清屏/关窗），消费端释放仍服从结算。只有涉及适配的路径需要改动。 |

### 6.2 配置与取值

沿用 04 后端配置、现有显示尺寸密度规则，以及服务、App 和渲染的各自既有预算。各窗口的起点、期限和超时动作如下，需要变更预算时按专题流程确认：

| 窗口 | 起点 | 期限 | 超时动作 |
| --- | --- | --- | --- |
| Go 助手准备 | `start.go:155` 调用准备 | 10 秒 | 零派发结束，`display_helper_failed` / `OutcomeNotExecuted`，App 登记关闭并解绑 |
| App 绑定等待 | 收到已认证 `prepare_display` | 8 秒 | 回受控失败码，Go 走上一行；迟到绑定按本地 generation 丢弃，未消费登记 8 秒内回收 |
| 命令投递 TTL | `create_display` 入队（`RequestedAt`） | 20 秒（`StartTimeout`） | 不再投递，不重派 |
| App CREATE 本地窗口 | `VirtualDisplayHost` 建立本地尝试 | 8 秒（`RootDisplayProtocol.DEADLINE_MS`） | 到期回执按 gate 实际状态报 `dispatched`（不固定填 `true`），Go 按三态映射 |
| Go 创建等待 | 进入 `waitForDisplay`（准备回执并置 Ready 之后） | 20 秒（`StartTimeout`） | `uncertain` + 原会话 `Cleanup` |
| 单次显示探测 | 每次 `ProbeDisplay` | 4 秒 | 按现有不可用/未确认映射 |
| 启动剩余探测窗口 | 进入 `waitDisplayExists` | 不小于 3 秒（`remainingStartBudget`） | 按现有最短窗口重试，不延长外层 |
| 外层启动工作截止 | `start` 接纳普通 work | `StartTimeout + WorkTimeout`（40 秒） | 内层窗口一并结束，按既有最外层超时语义表达；内部窗口不能延长总时限 |
| 收尾 | STOP/end 之后独立执行 | 逻辑交接 5 秒上限，清理有界 | 保持退休/未确认事实，不永久封锁新会话 |

App 的 8 秒本地窗口从建立本地尝试开始，覆盖 Surface 准备与尚未派发的窗口；Go 的 10 秒准备往返包含 8 秒绑定等待，差值留给准备回执与短锁重验。GPU 准备仍用 300 ms 退路。两阶段准备把 Shizuku 绑定冷启动放在 CREATE 窗口之前，但准备占用创建命令 20 秒投递 TTL 的一部分；实机记录绑定冷启动、整轮准备与创建各段耗时，以 04 后端复核边界。 [start.go:155](../../../../internal/engine/start.go#L155) · [operations.go:277](../../../../internal/engine/operations.go#L277) · [control.go:232](../../../../internal/engine/control.go#L232) · [RootDisplayProtocol.java:25](../../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayProtocol.java#L25) · [VirtualDisplayHost.java:43](../../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L43)

### 6.3 日志与可观测性

复用现有显示创建、STOP、退休和释放事件。区分 IME 隐藏确认、采用系统默认和策略未确认，只记录白名单枚举、ID、布尔、时间和数值；显示丢失上报与准备失败只记录受控错误码、命令 ID、显示 ID、代次和耗时。截图、树、预览帧、系统原始响应和异常不进入日志或验证记录。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 会话、派发和提交权唯一 | Go 引擎负责授权、O/P、动作和公开状态，助手只拥有对应显示资源。 |
| STOP 不等待，迟到候选不得发布 | 本地失效与 Go 撤权优先，物理证据由独立收尾消费。 |
| 逻辑与物理分层 | 观察、创建/输入结果、会话终态与清理分别报告。 |
| 旧收尾不永久封锁新会话 | 按代次处理设备事实。旧物理未知保留在原退休记录，准入检查当前能力和有限交接。 |
| 事实分层 | 助手显式释放、Binder 死亡、App 补偿、Go 双次缺席探测各自表达，不能相互替代。 |

### 6.5 契约与文档影响

对外沿用现有会话与显示结构，`/api/*` 字段、`contract_version` 与发行号不变。私有控制同步新增 `display_lost` 事实、命令回执新增 `dispatched` 事实、04 桥接新增 `prepare_display` 原语；三者同步更新 Go 与 App，正式配套只支持同一次构建的 Go 与 APK（开发包内嵌同一源码的 ELF）。

配套与混搭边界（支持的运行边界是同一次构建的 Go 与 APK，开发包内嵌同一源码的 ELF；本阶段不新增私有能力协商，04 的传输代次不提供“准入前关闭一切混搭”的保证）：

| 组合 | 实际结果 |
| --- | --- |
| 新 App + 旧 Go | 只有新 App 实际发送 `display_lost`（或其它新增同步字段）时，旧 Go 的严格解码拒绝该拍心跳，会话在准入前不能开始；未发送这些字段时按既有字段工作。 |
| 旧 App + 新 Go | `dispatched` 缺失按 `uncertain` 保守处理；无 `display_lost` 上报；旧 App 收到 `prepare_display` 请求时按未知 `kind` 拒绝，准备失败，`start` 返回 `not_executed`；旧 App 不发送未知字段。 |
| 混合桥接（App 与内嵌 Go 非同一构建） | 旧 App 读取已知 JSON 字段并按未知 `kind` 拒绝 `prepare_display`，不因未知请求字段失败；结果同上。04 的代次规则与 STOP 不受影响。 |

Shizuku 的 IME 策略降级、创建证据不足结果和按代次精确探测是本阶段需同步的行为。实现提交前至少同步 `docs/control-protocol.md`（同步事实与创建/IME 描述）、`docs/interface.md`（Shizuku 虚拟模式声明与显示相关结果说明）、`docs/architecture.md`（显示所有权与生命周期）、`docs/runbook.md`（启动/排障）、`docs/phone-operations.md`（显示助手与预览）与 `docs/release.md`（构建与配对）；涉及这些文件时先完成独立只读文档审计。验证事实留在 `maintenance/`。版本源仍为 `release/versions.json`。

## 7. 预期效果与能力边界

### 7.1 能治什么

04 已验收的后端可提供可信虚拟屏、同代截图、定向输入、实时预览和可核对的释放。IME 权限差异可单独观察和降级。已激活会话在助手死亡或显示丢失时由引擎即时撤权，不必等到下一次工具调用。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 目标 ROM 拒绝可信显示、定向输入或同代截图 | 这些是虚拟屏本身所需的系统能力，IME 退路仅覆盖键盘策略。 |
| 已派发调用可能在 STOP 后继续完成 | 引擎和 App 可以撤权及隔离结果，物理收尾仍靠对应资源证据。 |
| 全部应用窗口生命周期和自部署尚无结论 | 相应阶段为 06 和 07。 |
| App 进程不可见 UID 2000 显示时 | 该 ROM 事实不在本阶段控制范围内；实现按 §4.3 的替代证据路径降级，并如实记录。 |

### 7.3 成本

每次尝试多一次专用 Binder 绑定与一次 04 桥接准备往返。复用现有 GPU 消费、预览和截图预算，记录实际准备、绑定冷启动、首帧、截图和释放耗时，供后续复核。

## 8. 验证计划

### 8.1 单元与集成测试

按用户确认只执行必要定向检查，不运行全库测试与 Go 引擎测试；引擎行为由实机闭环、代码复核和现有测试套件未运行的事实分别标注。

| 用例 | 期望 |
| --- | --- |
| 先红复现 `VirtualDisplayHost` 同命令 `VERIFY`（抽出复核序号逻辑后补 JVM 回归） | 修复前同命令复核被判 `display_create_cancelled`；修复后序号递增且只结算最新复核，旧回调仍被拦截。 |
| `DisplayAttemptGateTest` 回归 | 现有单次派发、取消与结算语义不变。 |
| 新增 JVM 用例：命令回执 `dispatched` 事实与 IME 结果映射 | 零派发取消报 `dispatched=false`；派发后失败报 `true`；IME 隐藏/默认/未确认三种结果不改变创建成功判据。 |
| `internal/android` 定向 Go 测试 | `ProbeDisplay` 代次匹配、专属名称、`displayID==0` 孤屏、同名歧义与列表滞后；桥接 `prepare_display` 的认证、UID 回执与命令匹配；定向输入显示 ID 解析。 |
| 现有 `TestCaptureCommitRejectsExpiryAndDisplayGenerationChange`、`TestRetiredDisplayReusePreventsTaskDeletion`、`TestImageUsesRuntimeDisplaySurfaceID`、`TestCreateCommandSingleDeliveryAndMatchingReceipt`、`TestStopPassesLedgerWaitAndPreventsCreateDispatch` | 由代码复核确认调用签名与判据未退化；按用户确认不运行引擎套件，验证记录如实标注未执行。 |
| 创建回执、主动丢屏与反向对照 | 代码复核与实机夹具共同确认：派发前失败报 `not_executed`，派发后失败报 `uncertain` + `Cleanup`；回执缺失按 `uncertain`；丢屏上报只撤销匹配代次，旧代次/退休尝试被忽略；临时移除代次校验或丢屏匹配时相应用例/实机观察必须失败。 |
| `PreviewLogicTest` 与渲染生命周期回归 | 现有浮窗及独立页逻辑可用，旧画面失效后只回收对应代次资源。 |

在现有定向范围内补六组可观察断言：

1. **单次派发计数**：零派发拒绝、一次派发后掉回执、重复投递三种情形分别记录 App 实际 CREATE 次数（0/1/1），并核对 Go 映射为 `not_executed`/`uncertain`/不重派。
2. **丢屏窗口**：丢屏分别卡在激活提交前、已激活后、旧代次迟到三个窗口，核对旧 O 退休、无新 O、匹配会话撤销、后续新会话仍可开始；覆盖首拍 `display=null` 加同代丢失事实、伪造事实与旧代迟到事实三种对照；同步失败时 App 保留事实直到下一次成功同步。
3. **双代与 ID 复用**：两代共存和数字 display ID 复用分别核验；后者若目标机无法自然构造，用适配器夹具复现并在验证记录标注为夹具证据。
4. **降级路径**：IME 明确拒绝、读回不完整、App 不可见三种注入下，确认同代截图、夹具节点与真实输入仍满足各自判据；固定 u2 过滤后没有窗口是合法空树，“有 O”本身不证明层级采集成功。
5. **定向输入代次**：`input -d <正 ID>` 的私有请求携带原 App 实例与创建 UUID；旧创建 UUID 搭配被复用的同值显示 ID 必须被拒；活动尝试记录在 STOP、丢屏、解绑或连接代次变化后失效，正 ID 不降级为主屏。
6. **准备取消与缺席终结**：`cancel_create` 先于异步登记完成时，迟到登记被关闭且不解绑无关尝试；未被 CREATE 消费的登记在 8 秒内回收；CREATE 消费后正常输入成功且不触发解绑；双次明确缺席缺少“原 CREATE 不可能再落地”的终结证据时保持 `unconfirmed`，执行收尾复核不重置已确认的显示事实。

现有 JVM 入口只编译并运行八个纯 Java 测试，新增用例接入同一入口；真实 Binder、显示创建与渲染生命周期由实机证明。

### 8.2 实机/系统级

在通过 04 的 OnePlus PKR110 上，用本项目 App 的 Shizuku 通道运行虚拟屏闭环。原始输出、截图、树和输入正文不入库。

1. **里程碑 0（实现前置）**：先红复现并修复 `verifyEpoch`。用开发 APK 实测 R3 按次独立绑定（`tag`、`processNameSuffix`、`daemon(false)`）冷启动耗时与 10 秒预算、App 8 秒绑定窗口与 Go 整轮准备往返的关系、`unbindUserService(remove=true)` 不牵连 04 常驻执行服务、App 进程对 UID 2000 所建显示的可见性（`getDisplay`/`getRealMetrics`）、App UID 跨 UID `Capability.release()` 的放行结果。按 §9.2 分流：绑定隔离或冷启动预算失败时停止实现并回到讨论；App 可见性或跨 UID 释放被拒按既定退路降级并留证。
2. 核对专属名称（51 字符 `MobileUseAgent-<uuid>`）在 `dumpsys display` 与 `SurfaceFlinger --display-id` 的完整输出、创建次数、逻辑 ID 与同代 SFID。让受控测试目标经 ADB 在虚拟屏呈现动态内容，确认独立预览页与悬浮预览按现有模式显示，截图来自同一个屏幕，并以按钮计数和文本回读确认定向输入。
3. 实测 IME 隐藏并读回。用受控测试夹具模拟权限拒绝和不完整读回，检查默认行为与未知状态；区分实机原生结果和注入故障。
4. 分别练习正常结束、STOP 早于 CREATE、STOP 晚于 CREATE、助手死亡、App 丢屏上报和 Go 重启。延迟窗口用确定性夹具复现。核对主屏未被替代、旧代次无法发布、预览及时失效、UID `2000` 助手 `CLOSE` 前显式释放、助手死亡 `binderDied` 自动回收与 App UID `10xxx` 跨 UID `Capability.release()` 的 Android 16 实际放行结果，以及本次显示的最终证据。STOP 断言：把请求卡在释放或 Binder 边界时，STOP 确认早于夹具放行；即使有界清理尚未放行，服务侧也已撤权、旧 O 已退休且无新 O。
5. 在旧屏仍退休的受控窗口验证新代次探测，确认两代各用自己的 SFID 和释放凭据。保留原本清理未知的记录。显示助手故障时核对 04 的普通执行通道和当前进程事实。
6. 运行受影响的 root 显示路径与现有主屏回归；按用户收敛对超出本次改动的实机项如实标注未执行。测试目标的布置和本阶段的显示证据单独记录，06 的应用生命周期闭环按其提案验收。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md`。记录 04 交接提交、设备与 ROM、绑定身份、显示 ID/代次/SFID 证据、故障注入位置、实际命令、IME 及各类收尾结果。记录已确认、未确认和未覆盖的事实；不含原始截图、树、日志、输入、凭据与设备串号。

## 9. 已定与未决

### 9.1 已定

| 事项 | 2026-12-01 开工讨论确认 |
| --- | --- |
| 开工依赖 | 04 已验证的权限、通道身份和数据流（实现 `6be3970`，失联修复 `a138322`）。 |
| 路线 | R3：每个创建尝试独立绑定专用 Shizuku 显示 UserService，不复用 04 常驻执行服务。 |
| 准备时序 | 两阶段：Go 经 04 认证桥接先 `prepare_display`，App 绑定完成后再投递 `create_display`。 |
| 派发边界 | 统一 root 与 Shizuku 两条路径：`AppCommandResult` 增 `dispatched`，`!dispatched → not_executed`，`dispatched → uncertain + Cleanup`。 |
| 派发事实 | App 仅在能证明零派发时显式回 `dispatched=false`；已跨派发边界或无法证明时回 `true` 或省略；Go 对省略按 `uncertain` 处理。 |
| IME | 优先隐藏并核验；降级/未确认只进白名单日志与 App 本地诊断摘要，不改 `/api/*`、不作为创建成功条件。 |
| 显示名称 | 保留 `MobileUseAgent-<create-command-uuid>`；预探已确认 ColorOS 16 完整显示 51 字符不截断。 |
| 丢屏上报 | 扩展本机认证控制同步的 `display_lost` 事实；不使用 04 桥接控制长连（其无 App→Go 消息）。 |
| R3 前置取证 | 绑定冷启动、解绑隔离、App 可见性、跨 UID 释放四项在首个实现里程碑用开发 APK 取证；不另做独立探针 APK。 |
| 交接 | 05 提供 06 的虚拟屏实机验收前置。整组发布由 07 完成。 |
| 定向验证 | 只做必要定向检查与实机验证；跳过全库与 Go 引擎测试命令。主 agent 亲自执行验证。 |

### 9.2 未决

- **R3 进程隔离、冷启动预算与失败出口（里程碑 0 关闭，主 agent）。** 用开发 APK 实测按次绑定 `tag`/`processNameSuffix`/`daemon(false)` 冷启动是否稳定落在 10 秒准备预算内、`unbindUserService(remove=true)` 是否只终止该尝试的显示助手而不牵连 04 常驻执行服务。若冷启动超预算或解绑牵连常驻服务，**停止实现并回到讨论确认 R2 的受控替代方案**，不改用共享执行服务硬凑。
- **App 可见性与跨 UID 释放（里程碑 0 关闭，按已定路径降级）。** 实测 App 进程能否 `getDisplay(id)`/`getRealMetrics` 并读取 UID 2000 所建显示，以及 App UID 跨 UID `Capability.release()` 是否放行。两项都不构成实现阻断：App 不可见时按 §4.3 改用助手回报几何与名称、以助手存活和 Go 探测判定存在/缺席并通过助手停止回调/Binder 死亡获得丢失来源；跨 UID 释放被拒时它只作诊断，清理确认改用助手显式释放或 `binderDied` 加 Go 双次明确缺席。两者都在验证记录标注 ROM 事实与降级路径。
- **列表与激活时序（实现期关闭）。** SurfaceFlinger 列表在创建后可能短暂缺失；依赖现有重试窗口并在实机记录实际延迟。若重试仍不足，按 §6.2 预算流程确认。
- **双代并存与数字 ID 复用的实机窗口（§8.2 第 5 步关闭）。** 需要在旧屏仍退休的窗口实测新代次探测与释放凭据隔离，无法构造时如实记录。
- **root 与主屏回归范围（按用户收敛）。** 涉及本次改动的最小回归由主 agent 执行；超出范围的项目按用户指示标注未执行。

## 10. 实施顺序

1. 里程碑 0：先红复现并修复 `verifyEpoch`；在开发 APK 中实现最小按次绑定、CREATE 与释放接线，关闭 R3 冷启动预算、解绑隔离、App 可见性与跨 UID 释放四项事实，结论先写入验证记录草稿；失败出口按 §9.2 执行。
2. 接通 Go 侧：能力标记拆分、代次化显示探测与收尾只读探测、派发三态映射、`display_lost` 启动窗口否决与即时撤权、`prepare_display` 桥接原语、06 操作在虚拟会话的认领前拒绝与定向输入显示 ID 授权。
3. 接通 App 侧：显示助手协议核心抽取、Shizuku 显示 UserService 与按次绑定、显示连接抽象、专属名称与包名、IME 降级、CLOSE 显式释放、丢屏上报与本地诊断；同步修正预览失效路径。
4. 执行定向 Go/JVM 检查与 Linux/ARM64、APK 构建；不运行全库与引擎测试。
5. 主 agent 完成 §8.2 实机闭环、反向对照与受影响的 root/主屏回归；写入验证记录草稿（归档时入库正式记录）。
6. 同步受影响的正式文档；涉及 `docs/` 时先完成独立只读文档审计，再提交实现。
7. 实现提交落盘后移动提案到 `maintenance/proposals/implemented/shizuku-self-deploy/`，补 §11 与验证记录链接，另作归档提交，向 06、07 交接显示与释放证据。

## 11. 落地与差异

实现提交：`b2f47499221b20debea9e0a3b5f3dbd89c8ea851`。验证记录：[05 虚拟屏与实时预览](../../../verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)。

### 11.1 已落地

- 开发 APK 的 Shizuku 路径接通虚拟屏：04 认证桥接新增 `prepare_display`，按次独立绑定 UID 2000 显示 UserService（独立 `tag`/`processNameSuffix`、`daemon(false)`、version 1），绑定成功后才投递 `create_display`；可信显示名称 `MobileUseAgent-<创建命令 UUID>`、owner `com.android.shell`、IME 隐藏优先并在拒绝时降级；CLOSE 前显式释放，助手死亡由 `binderDied` 与 Go 探测回收。
- Go 引擎拆分 Shizuku 后端与虚拟屏能力标记；全部 `ProbeDisplay` 调用点改用 `displayTarget`，按专属名称与代次匹配并核验 `displayID==0` 孤屏；收尾只读探测绑定当前传输代次。
- 创建回执 `AppCommandResult.dispatched` 三态映射：`false→not_executed`，`true`/省略→`uncertain` 并附原会话 `Cleanup`；派发前准备失败报 `not_executed`。
- `display_lost` 经认证控制同步上报；锁内按 App 实例/创建命令/代次匹配，启动窗口否决激活、已激活会话即时撤权；STOP 与丢屏同拍保留 STOP 终态，丢屏只作资源结算证据。
- 显示与任务/recents 独立结算：同一传输代次下两次明确缺席且原 CREATE 已终结才转 `confirmed`；缺少枚举/回收能力时任务与 recents 如实为 `unconfirmed`，执行复核不重置已确认显示结论。
- 06 生命周期四操作在 Shizuku 虚拟会话认领 O 前拒绝；主屏会话保持既有 `window_action_not_supported_on_primary_display`。
- 定向输入 `input -d <正 ID>` 需匹配当前活动尝试的 App 实例与创建命令 UUID，执行服务白名单 `0..9999`，正 ID 不降级为主屏。
- `verifyEpoch` 先红修复（预增量）并接入 JVM 用例；`build.ps1` 修复多 AIDL 输入被 `aidl.exe` 当作 OUTPUT 覆盖源码的问题，改为逐文件调用。
- 正式文档同步 `architecture.md`、`control-protocol.md`、`interface.md`、`runbook.md`、`phone-operations.md`、`release.md`；独立只读文档审计结论“无阻断”。

### 11.2 与提案不同或未执行

- 全库测试与 Go 引擎测试按用户确认跳过；新增引擎用例只经 `go vet` 编译，未运行。创建回执三态、同拍 STOP 与丢屏、06 门禁与显示缺席判据由这些用例与代码复核覆盖。
- 实机未覆盖：派发三态计数（0/1/1）、回执缺失与重复投递、准备取消竞态与 8 秒回收、IME 明确拒绝/读回不完整的注入、启动窗口丢屏与同拍 STOP、Go 重启恢复、无 root 目标机上的 root 显示路径、Linux 下 AF_UNIX 往返（Windows 仅 `net.Pipe` 帧测试）。
- 数字 ID 复用与两代自然共存未在目标机构造：宿主按一次尝试串行创建并在收尾后释放；由 `internal/android/display_generation_test.go` 夹具覆盖并在验证记录标注夹具证据。连续四次尝试分别观察到独立名称、逻辑 ID、SurfaceFlinger 条目与 `:displayN` 进程。
- Shizuku 虚拟会话缺少任务枚举/回收能力时，收尾在有限预算内以 `cleanup_budget_exhausted`/`unconfirmed` 保留任务与 recents 事实，不阻塞显示结算；该状态由 06 接通。
- 里程碑 0 四项事实按提案关闭：绑定冷启动 221–353 ms、`unbindUserService(remove=true)` 不牵连 04 常驻服务、App 可见 UID 2000 显示、App UID 跨 UID `Capability.release()` 放行。
