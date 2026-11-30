# 提案：接入 Shizuku 虚拟屏与实时预览

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：已通过 04 验收的 Shizuku 后端、Android 16 ARM64 目标机、虚拟屏会话及控制 App 实时预览。
影响范围：控制 App 显示助手和 Surface 生命周期、`internal/android` 显示探测、`internal/engine` 创建回执与定向收尾、相关验证与正式文档。
契约（`/api/*` 字段与 `contract_version`）：复用现有公开结构和状态值，拟沿用版本。Shizuku 路径允许 IME 策略降级，创建后证据不足时按现有 `uncertain` 表达。已激活的虚拟屏经证据确认丢失时撤销该会话。私有 Binder 接线由本阶段协同更新。

本文定位以基线为准。实施依赖[04 Shizuku 设备后端](04-shizuku-device-backend.md)。开工前按 04 已验收的连接身份、IPC 和固定 uiautomator 入口重新核对。阶段安排见[专题路线图](README.md)。

## 0. 摘要

在 04 的受控通道上接入 UID 2000 的虚拟屏助手。准备、创建及发布继续服从 Go 引擎的账本和命令授权。每次创建有独立的 Android 显示与释放凭据。控制 App 复用现有 GPU/预览和 ImageReader 退路。IME 隐藏是可单独确认的属性，显示可用性由同代次的创建、探测和所有权证据决定。

## 1. 问题

### 1.1 现象与代价

当前虚拟屏助手按 UID 0 启动和验收，创建时还把 IME 隐藏设为成功条件。Shizuku 授权提供的是 UID 2000。改动身份时还必须考虑两个独立事实：一次晚到的创建可能只剩设备侧资源，以及旧屏和新屏可能同时出现在 Android 的显示列表里。前者决定如何收尾，后者决定截图与输入可否继续。

### 1.2 证据链

- Go 先排入尚不可投递的 `create_display`，保存账本，再启动助手，最后重验工作授权并开放命令投递。得到 App 成功回执后，服务仍探测显示并在 `activateSession` 中重验归属。 [start.go:114](../../../internal/engine/start.go#L114) · [start.go:264](../../../internal/engine/start.go#L264) · [control.go:221](../../../internal/engine/control.go#L221)
- 当前 helper 用 `su` 启动，helper 入口要求 UID 0，App 的事件 Binder 也只收 UID 0。系统显示创建使用现有可信显示标志和 App 包名。AOSP 会校验非 root 发起者的调用包名与 UID 归属。 [helper.go:34](../../../internal/android/helper.go#L34) · [RootDisplayMain.java:106](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L106) · [RootDisplayMain.java:283](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L283) · [RootDisplayConnection.java:30](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L30) · [AOSP 显示服务](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java)
- 创建和复核当前都要求读到 `IME_HIDE`，App 侧成功回调同样检查这个值。AOSP 把设置 IME 策略作为窗口管理权限检查。 [RootDisplayMain.java:209](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayMain.java#L209) · [RootDisplayConnection.java:263](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L263) · [AOSP 窗口管理服务](https://android.googlesource.com/platform/frameworks/base/+/android-16.0.0_r2/services/core/java/com/android/server/wm/WindowManagerService.java)
- 现有 App 以创建命令 ID 作为显示代次。退休会使预览失效，已就绪的 GPU 消费端保留到对应清理结算，App 可用原 callback token 补偿释放。 [VirtualDisplayHost.java:95](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L95) · [VirtualDisplayHost.java:376](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L376) · [VirtualDisplayHost.java:487](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L487) · [RootDisplayConnection.java:375](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L375)
- 现有 `ProbeDisplay` 将逻辑 ID 与全局唯一的 `MobileUseAgent` SurfaceFlinger 标签结合；多个同名候选会返回不可确认。开始等待路径把负创建回执映射为 `not_executed`，而 App 可产生超时或助手死亡等负回执。 [device.go:627](../../../internal/android/device.go#L627) · [device.go:706](../../../internal/android/device.go#L706) · [start.go:303](../../../internal/engine/start.go#L303) · [RootDisplayConnection.java:332](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L332)
- 调研期间，目标 OnePlus 的普通 ADB shell 已能创建可信虚拟屏、设置并读回 IME 隐藏、截图和释放。该结果只作 UID 2000 能力前置。Shizuku App 绑定、回调身份、预览和异常收尾都需要本阶段单独实测。

### 1.3 为什么直觉会出错

只把 UID 0 换成 2000 会把同 UID 的其他进程也纳入信任。只拿到正数 display ID 无法确认归属或截图目标。助手退出或 CLOSE 回执说明收到局部证据，物理屏幕是否消失还要单独核对。IME 结果也不能证明虚拟屏和预览是否有效。

## 2. 目标与非目标

- 让 04 的 Shizuku 后端通过现有控制命令创建、重验并定向释放一个可信虚拟屏，保留 Go 对 O/P、输入授权、会话和恢复的唯一权威。
- 在有权限的设备保持 IME 隐藏。目标 ROM 拒绝或无法确认策略时，根据本提案的独立判据保留显示与截图能力。
- 复用现行预览消费端、窗口、独立预览页和 ImageReader 退路。05 验收显示内的观察、截图、输入和收尾。业务任务迁移、关闭、强停与受管 shell 由 06 验收，完整发布由 07 验收。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 暂用主屏 | 沿用 04 的主屏会话 | 最小实现量，虚拟屏功能留待之后 | 两种显示模式无法等价替换，现有虚拟屏使用场景缺失 |
| R2 让 04 的常驻 UserService 同时持有显示 token | 设备执行与显示资源共用进程，按请求释放具体 token | 复用一个绑定，要在同进程内隔离卡住的系统调用及退休代次 | 结束单个显示可能牵连整个设备通道，token 退役与进程退役分离 |
| R3 每个创建尝试使用独立的 Shizuku 显示助手 | App 通过 Shizuku 绑定该命令的助手，由对应进程持有显示 callback token | 有额外进程启动与精确清理成本，需要验证按尝试分离服务 | 绑定标记复用或迟到实例误接入时，可能影响错误的代次 |

建议 R3。它接近现有一尝试一助手的生命周期，便于隔离阻塞与死亡。以每次尝试独立绑定的证据作为开工前置。 [Shizuku UserService 绑定和销毁语义](https://github.com/RikkaApps/Shizuku-API/blob/master/api/src/main/java/rikka/shizuku/Shizuku.java)

## 4. 判据

### 4.1 准备、身份与单次派发

- 保留 `持久化创建意图 → 准备助手 → 重验授权并使 create_display 可投递 → App 核对并执行 CREATE`。助手准备只建立已授权的 Binder 连接与身份。Android 显示创建在收到该命令并通过本地 STOP、模式、期限和所有权核对后才允许。
- 绑定身份至少包括 App 实例、04 当前连接代次、创建命令 ID 和本次助手 Binder。回调还核对预期 UID 2000、私有接口描述符和本次请求编号。助手核对发起 App UID 与尝试身份。两端用实际授权绑定对象及该次交易证据确认来源。
- 每个命令最多派发一次 Android CREATE。相同命令的复核只检查其已知显示。晚到、重复或不可认证的准备回调不能占有新屏。迟到且确属本次尝试的助手只可进入本次清理。
- 继续使用原可信显示标志 `PUBLIC | OWN_CONTENT_ONLY | DESTROY_CONTENT_ON_REMOVAL | TRUSTED`。在 UID 2000 下，用经系统核对属于该 UID 的包名发起，目标机候选为 `com.android.shell`。保留 root 后端现行身份和标志。 [AOSP 显示创建检查](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java)

### 4.2 创建、重验与 IME

| 证据 | 处理 |
| --- | --- |
| 准备失败或取消发生在设备 CREATE 之前，有零派发证据 | 结束该次创建，沿现有明确未执行结果处理。 |
| CREATE 已派发或可能已派发，随后超时、Binder 死亡、回复缺失或结果不完整 | 用现有 `uncertain` 保留创建事实未知。保留可能已分配的显示或释放凭据，进入该尝试的收尾。 |
| 完整创建回执、正逻辑 ID、App 验证显示存在，且 Go 探测能绑定同一代次 | 再重验工作、STOP、会话及代次，成功时才激活会话。关联的 IME 结果独立记录。 |

首次创建同一屏时尝试一次隐藏并读回。确认隐藏才记录 `hidden_confirmed`。明确拒绝设置时按系统默认行为运行。设置或读回证据不全时记录 `unconfirmed`。后两类都要求显示归属、可用性和发布门禁通过才可继续。复核时确认屏幕和代次，更新能实际读到的 IME 状态。Shizuku 路径既不更改系统默认输入法，也不要求键盘一定出现在某块屏幕。root 后端保持现有隐藏判据。

沿用既有 App 命令回执形态。具体方案首选用受控的现有创建未确认标识承载 `uncertain`，并在 Shizuku `waitForDisplay` 映射中明确处理。超时或助手死亡一类消息须依据本次 CREATE 是否跨过派发边界判定，不能凭名称固定认作零派发。

### 4.3 显示身份与采集

- 为 Shizuku 新建屏采用由创建命令 UUID 派生的专属名称，候选为 `MobileUseAgent-<create-command-uuid>`。App 验证 `display ID + 专属名称 + 持有的助手`。Go 用已有代次在逻辑显示和 SurfaceFlinger 结果中验证同一身份，得到唯一的 64 位 SFID。名称是设备侧身份线索，公开 generation 仍使用现有创建命令 ID。
- 对 Shizuku 显示的启动探测、后续截图和输入准入以及退休核验，应传递内部目标代次，避免只按 ID 或全局单个匹配认屏。读不到完整结果、存在歧义或无法关联时返回现有不可用/未确认。主屏和现有 root 标签继续走其原有探测路径。
- 旧屏仍在列表里时，可按明确的不同身份观测新屏。数字 ID 被复用时禁止将旧回执、截图或收尾凭据用于新屏。只能依据完整、明确的设备事实确认旧目标不存在。

### 4.4 STOP、迟到结果与物理释放

1. 本地 STOP 先使原尝试与预览失效。Go 继续走独立 STOP 入口，撤权、封闭派发、取消工作后安排有界收尾。Binder 释放、设备探测、渲染锁和进程退出均不进入 STOP 的等待链。
2. 已提交 CREATE 的尝试保留 `Surface` 和自己的释放凭据，直到明确结算或原助手死亡。保留可能迟到的正 ID 供原尝试清理，原会话和预览都不因此重新生效。未派发时才按原有快速路径释放准备资源。
3. 收尾按 App 实例和原创建命令取消，或按 App 实例、原显示 ID、代次及该次 callback token 释放。助手先处理该尝试的显式释放或终止。使用 Shizuku 的解绑时要求观察实际销毁，绑定或解绑成功本身不证明 Android 释放。
4. 对已取得释放凭据的死亡路径，只在有界清理线程用该凭据补偿。Android 屏幕消失按原有双次明确缺席口径核验。无可信 ID 的尝试按专属名称核对可读的逻辑显示和 SurfaceFlinger 事实，无法确认则保留 `unconfirmed`。对旧目标的物理核验超时走退休路径，逻辑交接继续遵守 5 秒上限。
5. 显示助手死亡只影响其尝试。已激活时，由 App 沿受认证的本机通道报告关联本次尝试的丢失事实。引擎重验当前绑定后撤销该会话，保留已确认动作结果，按原目标收尾。04 的设备通道仍可用时继续用于核验和后续新会话。04 主通道失联时按 04 的会话终态与重连规则处理。Go 重启后若原 App 仍持有本次尝试，继续用原控制命令及代次精确关闭。若 App 已变更实例，借助真实 Binder 死亡和探测证据核对，新的 App 实例不认领旧释放权。

AOSP 使用 callback token 定位释放对象，并处理 token 的死亡。目标机上的显式释放、助手死亡和 App 侧补偿是否有足够证据，必须分别验证。 [AOSP DisplayManagerService](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/DisplayManagerService.java) · [AOSP VirtualDisplayAdapter](https://android.googlesource.com/platform/frameworks/base/+/refs/tags/android-16.0.0_r3/services/core/java/com/android/server/display/VirtualDisplayAdapter.java)

### 4.5 预览

保留现有每代 GPU `SurfaceTexture` 消费端、悬浮小窗和独立预览页。复用无 GPU 消费端时的 ImageReader 路径及已有状态提示。STOP、丢屏或代次变更立即停用旧预览，消费端实际释放仍服从该次创建结算和退休清理。截图继续读取绑定到同代次的 SFID。系统安全画面限制由现有路径处理。

## 5. 算法

1. Go 在 04 当前通道为已落账的创建请求准备助手。App 异步绑定专用显示 UserService。握手取得当前 Binder 和私有尝试标识，在准备期间禁止 CREATE。
2. Go 在原工作仍有效时通过现有控制同步投递命令。App 再次检查本地命令 epoch 和 STOP，准备同代次的 GPU Surface 或已有退路。
3. App 只派发一次 CREATE。助手在 Android 系统调用前交付精确释放凭据，然后创建可信屏并单独处理 IME。App 接收结果时先结算该次尝试，再据当前权限决定是否报告可用 descriptor 或走退休。Go 进行同代次显示探测与条件化激活。
4. STOP、超时、明确关闭与 Binder 死亡均按原尝试身份汇入收尾，已发命令的迟到结果只更新该次清理证据。用户操作、系统退出和资源消失分别验证。
5. 04 通道重连后按其规则建立新代次。显示助手仍针对新创建命令独立绑定。旧尝试的回调及释放请求只触碰旧凭据。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/engine/start.go`、显示探测及退休调用点 | 保留账本和命令投递顺序。为 Shizuku 路径传递内部探测目标代次，并让未确认创建回执能区分执行事实。 |
| `internal/android/helper.go`、`device.go` 及 04 后端 | 保留旧助手入口，新增对 App 的精确助手准备调用。支持以代次筛选的逻辑显示及 SFID 探测。 |
| `ControlService`、`VirtualDisplayHost`、`RootDisplayConnection` 和显示助手私有协议 | 复用现有创建窗口、校验与回收流程，引入 Shizuku 绑定、当前尝试鉴权、条件化 IME 和单尝试销毁。 |
| `VirtualDisplayRenderer`、预览页和悬浮预览 | 验证同代消费端、转屏以及现有界面接线。只有涉及适配的路径需要改动。 |

### 6.2 配置与取值

沿用 04 后端配置、现有显示尺寸密度规则，以及服务、App 和渲染的各自既有预算。基线 Go 助手准备调用为 10 秒，App 创建窗口为 8 秒，GPU 准备目前使用 300 ms 退路。以 04 后端实测复核各边界。超时按现有失败或收尾路径返回。需要变更预算时按专题流程确认。 [start.go:150](../../../internal/engine/start.go#L150) · [RootDisplayProtocol.java:25](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayProtocol.java#L25) · [VirtualDisplayHost.java:43](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L43)

### 6.3 日志与可观测性

复用现有显示创建、STOP、退休和释放事件。区分 IME 隐藏确认、采用系统默认和策略未确认，只记录白名单枚举、ID、布尔、时间和数值。截图、树、预览帧、系统原始响应和异常不进入日志或验证记录。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 会话、派发和提交权唯一 | Go 引擎负责授权、O/P、动作和公开状态，助手只拥有对应显示资源。 |
| STOP 不等待，迟到候选不得发布 | 本地失效与 Go 撤权优先，物理证据由独立收尾消费。 |
| 逻辑与物理分层 | 观察、创建/输入结果、会话终态与清理分别报告。 |
| 旧收尾不永久封锁新会话 | 按代次处理设备事实。旧物理未知保留在原退休记录，准入检查当前能力和有限交接。 |

### 6.5 契约与文档影响

对外沿用现有会话与显示结构。Shizuku 的 IME 策略降级、创建证据不足结果和按代次精确探测是本阶段需同步的行为，涉及 `docs/` 时执行独立文档审计。私有 App 与助手协议的兼容边界由配套制品核验。版本源仍为 `release/versions.json`。

## 7. 预期效果与能力边界

### 7.1 能治什么

04 已验收的后端可提供可信虚拟屏、同代截图、定向输入、实时预览和可核对的释放。IME 权限差异可单独观察和降级。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 目标 ROM 拒绝可信显示、定向输入或同代截图 | 这些是虚拟屏本身所需的系统能力，IME 退路仅覆盖键盘策略。 |
| 已派发调用可能在 STOP 后继续完成 | 引擎和 App 可以撤权及隔离结果，物理收尾仍靠对应资源证据。 |
| 全部应用窗口生命周期和自部署尚无结论 | 相应阶段为 06 和 07。 |

### 7.3 成本

每次尝试多一次专用 Binder 绑定。复用现有 GPU 消费、预览和截图预算，记录实际准备、首帧、截图和释放耗时，供后续复核。

## 8. 验证计划

### 8.1 单元与集成测试

| 用例 | 期望 |
| --- | --- |
| 复用 `TestCreateCommandSingleDeliveryAndMatchingReceipt`、`TestStopPassesLedgerWaitAndPreventsCreateDispatch` | 落账与准备未完成时零 CREATE，重复命令只有原尝试。 |
| `DisplayAttemptGateTest` 与 App/助手集成用例 | JVM 层核对单次派发、取消和结算。集成用例核对错 UID、错误尝试、迟到绑定和助手死亡，验证 Surface 保留到规定证据出现。 |
| 创建及重验矩阵 | IME 确认、明确拒绝、读回不明分别记录。完整显示证据门槛一致。同代重验不再派发 CREATE。 |
| `TestCaptureCommitRejectsExpiryAndDisplayGenerationChange`、`TestRetiredDisplayReusePreventsTaskDeletion`、`TestImageUsesRuntimeDisplaySurfaceID` | 两代共存、ID 复用和部分探测结果不会让旧截图、旧输入或旧清理越界。 |
| 创建回执及反向对照 | 已派发后杀助手或丢回复应为 `uncertain`。将其改为明确未派发时测试失败。移除显示代次校验时，旧回调或双屏用例必须失败。 |
| `PreviewLogicTest` 与渲染生命周期回归 | 现有浮窗及独立页逻辑可用，旧画面失效后只回收对应代次资源。 |

### 8.2 实机/系统级

在通过 04 的 OnePlus 上，用本项目 App 的 Shizuku 通道运行虚拟屏闭环。

1. 核对专用助手身份、创建次数、逻辑 ID 与同代 SFID。让受控测试目标在虚拟屏呈现动态内容，确认独立预览页与悬浮预览按现有模式显示，截图来自同一个屏幕，并以按钮计数和文本回读确认定向输入。
2. 实测 IME 隐藏并读回。用受控测试夹具模拟权限拒绝和不完整读回，检查默认行为与未知状态。记录实机原生结果和注入故障的区别。
3. 分别练习正常结束、STOP 早于 CREATE、STOP 晚于 CREATE、助手死亡和 Go 重启。延迟窗口用确定性夹具复现。核对主屏未被替代、旧代次无法发布、预览及时失效、准确的 token 被释放以及本次显示的最终证据。
4. 在旧屏仍退休的受控窗口验证新代次探测，确认两代各用自己的 SFID 和释放凭据。保留原本清理未知的记录。显示助手故障时核对 04 的普通执行通道和当前进程事实。
5. 运行受影响的 root 显示路径与现有主屏回归。测试目标的布置和本阶段的显示证据单独记录，06 的应用生命周期闭环按其提案验收。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md`。记录 04 交接提交、设备与 ROM、绑定身份、显示 ID/代次/SFID 证据、故障注入位置、实际命令、IME 及各类收尾结果。记录已确认、未确认和未覆盖的事实。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 开工依赖 | 04 已验证的权限、通道身份和数据流。 |
| 模式 | Shizuku 后端提供虚拟屏和现有预览。root 后端继续适用原显示及 IME 判据。 |
| IME | 优先隐藏并核验。权限拒绝或读回不明时按独立事实记录，保留已验证的显示能力。 |
| 交接 | 05 提供 06 的虚拟屏实机验收前置。整组发布由 07 完成。 |

### 9.2 未决

- **绑定与释放隔离。** 实现者在 04 交接后、05 正式确认前确定每次尝试的 Shizuku 绑定标记、子进程分离和可信回调方式。用同机探针确认销毁单一 attempt 不终止 04 的执行服务，以及 App 端的释放凭据在目标 ROM 可用。若无法建立这个隔离，再确认 R2 的受控替代方案。
- **显示代次的关联证据。** 实现者在 05 正式确认前核对目标 ROM 是否在逻辑显示和 SurfaceFlinger 输出中无歧义地给出专属名称。若格式不支持，提出同代次关联的替代证据以及需要调整的探测范围。
- **重验边界。** 实现者开工前核对现有同命令 `verifyEpoch` 递增与比较，先用确定性用例确认原行为。若发现基线缺陷，按仓库流程先红复现并分诊。创建后证据不足的 `uncertain` 映射随本提案由用户确认。

## 10. 实施顺序

1. 核对 04 交接，验证专用绑定、释放凭据和按代次的显示探测证据。
2. 接入创建前准备与单次 CREATE，区分显示和 IME 的结果，复用预览消费端。
3. 接通 Go 条件化激活、截图探测及异常收尾，覆盖迟到 Binder、STOP、双代并存和服务重启。
4. 完成虚拟屏最小实机闭环、针对性回归与正式文档审计。
5. 提交实现，再按专题流程归档，向 06、07 交接具体显示与释放证据。
