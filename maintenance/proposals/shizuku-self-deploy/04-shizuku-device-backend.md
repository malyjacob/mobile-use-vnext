# 提案：接入 Shizuku 设备后端并验收主屏会话

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：已启动并授权 Shizuku 的 Android 16、ARM64 目标机，主屏模式和开发集成入口。
影响范围：`internal/android`、`cmd/device-service`、引擎的设备失联处理、控制 App 的 Shizuku 连接与本地通信。
契约（`/api/*` 字段与 `contract_version`）：字段、枚举和版本拟沿用基线。Shizuku 通道失联后终结已有会话、要求新会话的行为在本提案明确约定。

本文定位以基线为准。开工前以已纳入 01–03 的实现及验证记录重新核对执行接口、进程句柄、打包入口和数据流。阶段安排见[专题路线图](README.md)，前置提案为[01 短命令](../implemented/shizuku-self-deploy/01-command-execution-boundary.md)、[02 固定制品与进程](../implemented/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)和[03 APK 探针](../implemented/shizuku-self-deploy/03-apk-runtime-probe.md)。

## 0. 摘要

增加由控制 App 绑定、以 UID 2000 执行设备原语的 Shizuku 后端。Go 服务仍通过引擎承担会话与输入的执行权威。优先跑通主屏的准备、观察、截图、点击、文本及 STOP，验证权限撤销、连接断开和恢复。保留现有 ADB 后端供原部署和回归使用。

## 1. 问题

### 1.1 现象与代价

当前 `device-service` 的配置要求 ADB 串口。`Prepare` 查 ADB 状态，`ExecutionIdentity` 依赖 `shell_v2`，输入通过 ADB 命令派发，截图经 `exec-out` 返回。目标机的手机 ADB 回环已在调研中通过配对和传输测试，仍需独立管理调试端口与配对。正式路线需要一条由已授权 App 建立、可证明身份、退出和失联的本机通道。

### 1.2 证据链

- 设备准备、启动固定 uiautomator 和恢复在服务组装处串联。现有 `prepareDevice`（`cmd/device-service/main.go:144-172`）在第 160 行首次 `Prepare + EnsureU2` 成功后直接 `return` 退出（一次性协程，无法响应运行期 Shizuku 断连与重连）；同时 `cmd/device-service/config.go:70` 与 `internal/android/device.go:114` 当前强校验 `adb.serial` 非空。 [config.go:46](../../../cmd/device-service/config.go#L46) · [config.go:70](../../../cmd/device-service/config.go#L70) · [main.go:144](../../../cmd/device-service/main.go#L144) · [device.go:114](../../../internal/android/device.go#L114)
- ADB 执行身份绑定设备序列和开机 ID。已在 OnePlus PKR110 只读实测：UID `2000` 可直接读出 `ro.serialno`（16 字符）与 `/proc/sys/kernel/random/boot_id`（36 字符）；Shizuku 下由 UserService `Process.waitFor()` 直接传递精确 OS 退出码，无需 ADB `shell_v2` 协商。有回执的点击与基于 RPC 的写字走不同验证路径，后者需要完整匹配的回复。 [execution.go:44](../../../internal/android/execution.go#L44) · [foreground.go:194](../../../internal/android/foreground.go#L194) · [text.go:225](../../../internal/android/text.go#L225)
- 截图使用 SurfaceFlinger 显示 ID、PNG 校验和 24 MiB 源上限。树与文字使用现有 JSON-RPC 解析。 [device.go:581](../../../internal/android/device.go#L581) · [rpc.go:63](../../../internal/android/rpc.go#L63)
- 对 `third_party/uiautomator/u2.jar` 的 `classes6.dex`（`com.wetest.uia2.Main.main`）反汇编核实：其本质仅是实例化 `AutomatorServiceImpl`、`JsonRpcServer` 与 `Main$1` 错误解析器，再挂给无认证且绑定 `*:9008` 的 `AutomatorHttpServer`（`NanoHTTPD(int)`），且当前仓库不含 `scripts/prepare-u2-server.ps1`。因此可在**零修改 `u2.jar`**（原 SHA-256 `28361193...` 不变）的前提下，由控制 App 提供轻量包装入口 `ShizukuU2Main` 直接调用 `JsonRpcServer.handle(InputStream, OutputStream)`，完全不创建 `AutomatorHttpServer`/`NanoHTTPD`。 [固定制品与哈希](../../../third_party/uiautomator/README.md#artifacts-and-checksums) · [device.go:103](../../../internal/android/device.go#L103)
- `SetDeviceReady(false)`（`engine.go:782-793`）只清除 `deviceReady` 与 `InputIdentity`，不撤销 `e.session`、不取消 `e.work`、也不触发 `launchCleanup`，单纯把就绪标记恢复为真不足以证明旧工作已隔离；Shizuku 失联需新增专用失联撤权入口复用 `revokeSessionLocked` 与有界收尾。STOP 现用独立入口执行撤权，收尾在返回路径外推进。 [engine.go:782](../../../internal/engine/engine.go#L782) · [operations.go:460](../../../internal/engine/operations.go#L460) · [control.go:408](../../../internal/engine/control.go#L408)
- 无线调试启动的 Shizuku 能为获授权 App 提供 UID 2000 的 UserService。服务断开和重启需要处理绑定生命周期。03 的 App 身份、退出与数据流证据是本阶段前置。 [Shizuku UserService](https://github.com/RikkaApps/Shizuku-API#user-service) · [Shizuku 绑定与生命周期 API](https://github.com/RikkaApps/Shizuku-API/blob/master/api/src/main/java/rikka/shizuku/Shizuku.java)

### 1.3 为什么直觉会出错

Binder 调用中断时，原语可能已经启动，也可能仍在 Android 上运行。重连同一台手机时开机 ID 甚至可以相同。是否有本次设备执行证据、旧会话是否授权，以及是否已有一条新的通道，需要分别判断。截图流完整结束也只证明本次字节传输，图像发布仍由引擎按原会话与显示条件提交。

## 2. 目标与非目标

- 在现有 `internal/android` 适配层接入一个显式选择的 Shizuku 后端。主屏所需的设备身份、探测、受限短命令、固定制品准备、uiautomator RPC 和原始截图均可通过这条路径运行。
- 让真实会话完成 `start → observe → snap → act → STOP`，包括定向点击和文本回读。权限失联后关住普通派发，重连时以新会话重新开始。
- 阶段范围限于主屏和开发集成。虚拟屏、预览、应用任务生命周期、通用受管 shell 和单 APK 发布分别由 05–07 验收。未接入的动作沿现有模式或能力错误拒绝。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 继续使用现有 ADB | 复用手机回环客户端和无线调试配对 | 复用最多，仍依赖独立配对和变化的端口 | 端口变动、ADB 未起或配对丢失会阻塞运行 |
| R2 Android 直接成为执行入口 | 由控制 App 或 UserService 解释设备操作并调度 | Go 接线较少，Android 侧承担部分行权判断 | 会话、STOP 和工作归属有多个写入点 |
| R3 Go 负责授权，Shizuku 执行原语 | 以 01–03 的成果接入受控本机通道，保留 Android 适配器原有职责 | 需要验证 IPC、权限丢失、二进制流和 uiautomator 入口隔离 | 断线和重连未区分连接代次，或暴露可绕过引擎的 RPC 入口 |

选 R3。它符合单 APK 自部署方向，并让现有引擎和公开工具保有原调用边界。R1 继续用于研发与 ADB 回归。

## 4. 判据

### 4.1 就绪与身份

- `cmd/device-service/config.go` 增加显式 `backend` 字段（缺省仍为 `adb` 保持向后兼容，`shizuku` 模式读取独立私有配置段且不要求 `adb.serial`）。Shizuku 模式要求受信任的本机桥接连接、当前 App 的授权、UID 2000、`Process.waitFor()` 退出码能力、本机设备及开机身份，以及当前通道对应的 uiautomator 就绪（无需 ADB `shell_v2` 协商）。具备这些证据后，服务可以向引擎上报设备已准备。
- 主屏会话仍检查配对、App 同步、STOP、模式与交互条件。HTTP `/health`、单次 `/ping` 或仅有 UserService Binder 均不足以使 `can_start=true`。
- 每次有效绑定关联一个私有连接代次。IPC 请求、进程句柄、结果、故障和准备就绪都归属该代次。App 或 UserService 的回调传递设备事实，Go 引擎决定公开状态。

### 4.2 派发证据

| 情形 | 回执与后续处理 |
| --- | --- |
| 原语进入设备执行前可证明被拒绝或取消 | `DispatchNotDispatched`。命令、输入和文本写入均为零次。 |
| 短命令收到同一请求的完整退出码 | `DispatchTerminated`。保留零或非零退出，由原调用点解释业务效果。 |
| uiautomator 文本写入收到完整匹配的业务响应 | 按现有文本回执和回读规则处理。 |
| 已经或可能提交到 UserService、子进程或 RPC，随后断连、取消、超时或收到不完整响应 | `DispatchUnknown` 或复用相应现有不确定结果。保留已独立确认的事实。 |
| 旧代次在新通道就绪后返回 | 旧工作保有原结果事实。旧回复不能确认新工作、解除阻断或发布新 O。 |

后端不主动重发动作。只有明确的前置拒绝才报告未派发。连接层超时与设备操作生效仍是两个事实。

### 4.3 STOP、失联与恢复

- 用户 STOP 走现有独立控制入口。它先撤权、封闭派发、取消工作，再触发收尾。验证独立于慢命令、数据流、Shizuku RPC 和物理进程退出。
- `cmd/device-service/main.go` 将一次性 `prepareDevice` 改为常驻**连接代次协调循环**，按代次受理 `connected(gen)` / `disconnected(gen)` 并忽略旧代次的迟到事件。引擎新增专用失联撤权入口（如 `HandleDeviceDisconnected`）：短锁内置 `deviceReady=false`、递增 `deviceIdentityRevision`，当前通道的 Binder 死亡、确认授权失效或认证 IPC 断开时先封闭该通道的派发能力，若存在未结束会话则调用 `revokeSessionLocked("device_unavailable", now)`，并在锁外触发 `launchCleanup` 与 `persistAsync`，沿用会话撤权、O 退休和有界收尾，保留已派发而未确认的物理事实。
- 新通道重新验证授权、身份和固定 uiautomator 后才重新报告就绪。控制 App 的现有门禁仍生效。恢复后用新 P 启动新会话，旧会话和旧工作仍归退休路径。单个命令超时且缺少通道失效证据时，沿用该操作自己的超时判据。

### 4.4 入口与数据

- Go 和控制 App 的桥接由受认证的本机 IPC 承载，App 用自己取得的授权绑定 UserService。具体载体依 03 在 Android 16 SELinux Enforcing 下实测在两条候选间拍板：I1（App 私有目录 `AF_UNIX` 套接字 + `0600` + `SO_PEERCRED` + 令牌）或 I2（`127.0.0.1:<ephemeral>` HTTP + 256 位随机 Bearer 令牌）；App → Go 异步事件（Shizuku 就绪/失联及 05 活跃显示助手死亡）可复用桥接长连或 Go 既有控制回环认证入口（`127.0.0.1:18880` + `control_token`）。桥接只执行适配器所需原语，设备端执行身份、会话标识和完整回复须归属当前通道。
- 截图和固定制品走有界字节流。复用原格式、哈希校验、输出上限和错误分类。大块数据不经单次 Binder 消息。
- 普通应用或局域网客户端不能调用本阶段新增的设备原语接口，也不能经该后端的 uiautomator 入口绕过引擎。固定 `u2.jar` 入口隔离首选 **U2（零修改 `u2.jar` + `ShizukuU2Main` 包装入口 + `127.0.0.1:0` 随机回环端口 + 256 位随机 Bearer 令牌）**：Shizuku 侧以 `CLASSPATH=<control.apk>:/data/local/tmp/u2.jar app_process` 启动 `ShizukuU2Main`，直接实例化 `u2.jar` 中的 `AutomatorServiceImpl`、`JsonRpcServer` 与 `Main$1` 并调 `JsonRpcServer.handle`，完全不创建 `AutomatorHttpServer`/`NanoHTTPD`（根除 `0.0.0.0:9008`）；256 位随机令牌经 stdin 传入（不进 argv/env/日志），请求常时间校验 `Authorization: Bearer <secret>`（缺/错令牌一律 `401`），Go 端复用现有 `rpc.go` 客户端仅增加 Bearer 头与动态回环端口。同时保留彻底无端口的 U1（经管道/Binder `ParcelFileDescriptor` 流收发 JSON-RPC 帧）作为备选。

## 5. 算法

1. Go 服务取得固定运行目录的内核锁并加载账本。根据私有配置选择后端。App 使用现有的配对控制通道，同一 App 另行绑定其获授权的 UserService。
2. 建立新的受认证本机连接，由当前代次进行身份探测和固定制品核验。复用 02 的进程准备与核验，确认该通道所持有的 uiautomator 句柄和 RPC 后，由 Go 服务上报就绪，并按现有入口推进恢复。
3. 已获引擎授权的工作通过适配器发出一次命令或 RPC，由桥接关联代次、请求和结果。截图等数据采用 03 证实的流式边界，最后仍由 Go 解析、核验或待提交。
4. 通道失效时关闭普通派发，在引擎内用短状态转换撤销该代次的工作与会话。收尾和文件处理在锁外推进。旧代次报告到达时按原工作的回执状态裁决，缺证据时保持未知。
5. 重连创建新代次。在当前设备可用、旧工作已按现行逻辑交接的条件下恢复准入，旧物理事实可继续记录。禁止旧代次成功或失败事件覆盖新代次状态。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/android` | 承接 01、02 的执行和进程边界，`rpc.go` 支持可选 Bearer 头与动态回环地址；增加 Shizuku 适配、身份探测及有界制品和截图流入口。复用现有设备事实解析、输入命令构造、RPC 和文本结果核验。 |
| `cmd/device-service/config.go`、`main.go` | 增加显式 `backend` 字段（缺省 `adb`，`shizuku` 模式不要求 `adb.serial`）；将一次性 `prepareDevice` 改为常驻连接代次协调循环，按代次接收就绪与失联事实。保留原 ADB 准备流程。 |
| `internal/engine` | 新增 `HandleDeviceDisconnected` 专用失联撤权入口，在 Shizuku 后端失联通知下短锁撤权（`device_unavailable`）并在锁外触发 `launchCleanup` 与 `persistAsync`。普通派发、收尾及公开状态由引擎持有。 |
| `android-control/` | 新增 `ShizukuU2Main` 包装入口（替代 `AutomatorHttpServer`、支持 U2/U1）、项目 App 的 Shizuku 授权、UserService 和受控本机桥接。原有 STOP 和控制同步入口继续使用。 |
| `third_party/uiautomator/` | **保持 `u2.jar` 零修改**（原 SHA-256 `28361193...` 不变），仅核对制品校验逻辑与 `ShizukuU2Main` 包装加载兼容。 |

### 6.2 配置与取值

后端选择（`backend` 缺省 `adb`）、IPC 地址与凭据属于私有配置，沿用服务回环监听与 token 分工。按 03 实测确定 Go ↔ App 本机 IPC 具体载体，延续现有调用超时和数据大小上限，连接代次仅为内部状态。`ShizukuU2Main` 的 Bearer 令牌和动态端口由当次准备随机生成且仅经 stdin/本机受认证通道传递，不落盘、不进日志与命令行参数。固定制品通过已验证的字节流交给设备侧落位，App 私有配置、密钥和账本由 App UID 存储。

### 6.3 日志与可观测性

复用白名单错误与事件。确有需要时增加授权状态、连接代次、阶段、退出码、有界字节数等已审核字段。日志不收录命令、令牌、截图、树、文字和原始异常。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一执行权威 | 引擎控制派发、会话、O/P 与恢复。App 和 UserService 提供设备通道及本地资源。 |
| STOP 不等待 | 独立载体和短状态锁保留。旧物理执行未知仍按现有路径保留。 |
| 条件化发布和逻辑交接 | 旧代次结果不能重新启用旧工作，继续使用会话、工作、期限和显示核验。 |
| 单次消费与证据分层 | 传输层不会重发。设备动作回执、观察、会话终态和物理清理分别记录。 |
| 固定运行目录锁与固定制品 | 现有顺序和版本源继续生效。制品若变更，按独立确认的范围核验来源、补丁和哈希。 |

### 6.5 契约与文档影响

公开字段和版本拟保持原状，复用 `device_unavailable` 和现有回执表示。Shizuku 模式的失联终结与重新准入是可观察行为。落地后同步受影响的架构、接口与运行文档，提交前按仓库要求做独立只读文档审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

主屏可以从项目 App 授权的 Shizuku 通道执行设备原语。ADB 执行实现和新后端均由同一个 Go 引擎驱动，具有可比较的回执与 STOP 证据。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 手机重启后 Shizuku 尚未恢复 | 无线调试启动的 Shizuku 依赖用户按系统流程重新启动。 [Shizuku 启动手册](https://shizuku.rikka.app/guide/setup/) |
| 授权丢失后 Android 仍可能完成已提交动作 | 传输关闭和引擎撤权不能证明 Android 已撤回命令。 |
| 主屏闭环无法证明虚拟屏和正式安装 | 这些出口由 05–07 单独验证。 |

### 7.3 成本

新后端增加 App 和 UserService 的进程通信。大块数据依赖有界流和独立关闭。记录普通输入、截图和文本实际耗时，核对现有操作预算。

## 8. 验证计划

### 8.1 单元与集成测试

| 用例 | 期望 |
| --- | --- |
| 复用 `TestInputReceiptSeparatesRemoteExitFromTransport` 所代表的矩阵 | 命令启动前拒绝、完整零/非零退出、提交后断连得到各自回执，执行原语次数符合判据。 |
| `TestSetTextRequiresCompleteMatchingResult`、`TestSetTextReceiptUnknownAfterAmbiguousTransport` | 固定 RPC 文本结果判定在新后端保持原行为。 |
| 通道代次与重连 | 常驻协调循环丢弃旧代次迟到的就绪、断连和动作结果，不改变新代次；`HandleDeviceDisconnected` 在活动会话期间立即撤权为 `device_unavailable` 并保留未知执行事实，失败处理一次。 |
| STOP 与失联竞态 | 连接阻塞时 STOP 能撤权。已确认执行事实保留，旧观察和结果不能越过提交门禁。复用 `TestStopDuringDispatchedActKeepsUncertain` 与 `TestStartProbeCannotReviveStoppedSession` 的原有口径。 |
| 制品、截图与受控入口 | 校验错误、提前关闭、超长流和未获准调用均拒绝；`ShizukuU2Main` 缺/错 Bearer 令牌访问 `/ping` 与 `/jsonrpc/0` 返回 `401` 且未监听 `0.0.0.0:9008`。 |
| 反向对照 | 临时移除关键的代次检查，旧回复测试必须失败。将提交后断连误报为未派发，回执用例也必须失败。 |

### 8.2 实机/系统级

在 Android 16 OnePlus 上以本项目 App 自己授权的 Shizuku 后端进行限定验收：

1. 核对 UID 2000、后端类型、当前 uiautomator 实例和固定制品校验（`u2.jar` 保持原固定 SHA-256 `28361193...`），确认该闭环的 Android 执行全部来自 Shizuku 通道；实机核查 `0.0.0.0:9008` 未开放、未携带 Bearer 令牌访问 `ShizukuU2Main` 动态回环端口返回 `401`，确保原始 RPC 没有暴露为可绕过引擎的入口。
2. 通过主屏 `start`、`observe`、`snap` 读取测试 App。以测试按钮计数器核验点击实际到达，以编辑框回读核验文本写入。
3. 在受控工作进行时用 App STOP，分别检查用户停止响应、旧工作归属、观察发布以及主屏收尾。核对用户主屏和测试任务仍按主屏语义处理。
4. 用受控故障覆盖绑定后断开或撤权，记录忙时回执、回收、新通道就绪及新会话。精确派发窗口由确定性测试补充。
5. 用现有 ADB 后端回归受影响入口。记录旧后端、主屏开发闭环与 07 发布闭环各自的证据。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/04-shizuku-device-backend.md`。记录 01–03 交接提交、选择的 IPC、固定制品和运行身份、实际命令、观察到的派发次数、断连/STOP 时间与收尾证据。原始截图、树和文字不入库。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 开工条件 | 01、02、03 的依赖接口和验证结果齐备。 |
| 首个闭环 | Android 16、ARM64、OnePlus 主屏模式。 |
| 后端边界 | Go 引擎管理权限和会话，项目 App 绑定 Shizuku，连接以 UID 2000 执行原语。旧 ADB 配置（`backend` 缺省 `adb`）和后端继续支持。 |
| `u2.jar` 入口隔离 | 保持 `u2.jar` 零修改，通过控制 App 内的 `ShizukuU2Main` 包装入口直接调用 `JsonRpcServer.handle`，不启动 `AutomatorHttpServer`/`NanoHTTPD`（首选 U2：`127.0.0.1:0` + 256 位随机 Bearer 令牌）。 |
| 整组发布 | 07 集中交付。 |

### 9.2 未决

- **Go ↔ 控制 App 本机 IPC 载体与异步事件归口。** 实现者在开工前根据 03 在 Android 16 SELinux Enforcing 下的实测在 I1（私有 `AF_UNIX` + `SO_PEERCRED` + 令牌）与 I2（回环 HTTP + 256 位 Bearer）间拍板，同时确定 App → Go 异步事件通道（复用桥接长连或 Go 既有控制回环入口）并写入当前提案正式确认稿。
- **`ShizukuU2Main` 承载变体最终确认。** 开工确认首选 U2（`127.0.0.1:0` + 256 位 Bearer 令牌）或彻底无端口的 U1（管道/Binder 流），并在目标机实测 `ShizukuU2Main` 随父管道 EOF 自动退出。
- **失联终态。** 由用户在本提案确认时一并确认 `device_unavailable` 终态及重新开始会话的语义。实现者同步受影响的正式契约表述。

## 10. 实施顺序

1. 核对 01–03 的实现与验证，确定 IPC、准入及固定 RPC 入口隔离。
2. 接通 Shizuku 连接、身份、进程准备、短命令与有界截图流，验证就绪和单次派发。
3. 接回固定 RPC 观察和文本，完成代次、失联和 STOP 竞态测试。
4. 在目标机跑主屏闭环和针对性 ADB 回归，提交后归档，交接给 05 和 06。
