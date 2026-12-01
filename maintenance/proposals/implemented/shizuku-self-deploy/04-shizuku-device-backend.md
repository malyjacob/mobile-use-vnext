# 提案：接入 Shizuku 设备后端并验收主屏会话

状态：已实现，主屏闭环、通知 STOP 与项目解绑撤权已验证；其余实机范围按用户收敛未执行。
实现提交：`6be3970d1fc2b6ca493215a4a1cfaeb8dd97f996`。失联修复提交：`a138322c66eac07c6fbe4aec299df459f3f1008c`。
基线提交：`d48739c08c27fcc2bc5e7a2355da81cce193708f`（分支 `master`，2026-12-01）。
适用范围：Android 16、ARM64、已启动并授权 Shizuku 的 OnePlus PKR110，主屏模式和开发集成入口。
影响范围：`internal/android`、`cmd/device-service`、引擎的失联与后端能力门禁、控制 App 的 Shizuku 接入和开发构建。
契约（`/api/*` 字段与 `contract_version`）：沿用字段、错误码和契约 37。Shizuku 后端失联将原会话终结为 `device_unavailable`，重新准备后可发起新会话。

本文定位以基线为准。代码前进后须复核设备组装、引擎准入、会话撤权和控制 App 构建入口。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

## 0. 摘要

以项目控制 App 持有的 Shizuku 授权提供 UID 2000 的设备原语，Go 引擎继续持有会话、工作和输入授权。用已实测的私有 Unix 套接字承载 App 桥接，以固定 `u2.jar` 的独立回环入口提供观察和文本 RPC。开发 APK 在 OnePlus 完成主屏观察、截图、点击、文字、STOP 和失联恢复，并对受影响的 ADB 入口做回归。

## 1. 问题

### 1.1 现象与代价

现行配置要求 `adb.serial`，一次后台准备成功后便退出。连到手机侧 ADB 需要另外管理无线调试配对、端口和客户端。Shizuku 连接随授权、Binder 和 App 生命周期变化，需要有可重建的本机通道，以及能把旧执行证据与新准入分开的处理方式。这是新增后端与时序的取舍。

### 1.2 证据链

| 证据 | 对 04 的约束 |
| --- | --- |
| 01 的实现提交 `ffd0095` 已在基线。`Device` 经 `shortCommandExecutor` 读取身份并执行普通及有回执短命令。ADB 的单次派发、成功与非零退出实测，以及取消和传输错误对照均有记录。 [执行接口](../../../../internal/android/executor.go#L21) · [身份入口](../../../../internal/android/execution.go#L44) · [01 归档](01-command-execution-boundary.md) · [01 验证](../../../verification/shizuku-self-deploy/01-command-execution-boundary.md) | Shizuku 可直接实现同一短命令接口。`ExecutionIdentity` 先核实退出码能力，再读并校验设备/开机身份。ADB 的 `shell_v2` 由其执行器自行处理。 |
| 02 的实现提交 `9faa59c` 已在基线。`ensurePinnedArtifact` 统一远端摘要复用与推送后复核。`u2Handle.Endpoint()` 交付基址及 Bearer 槽位，准备和停止已使用句柄基址。ADB 一次启动、重复准备复用、准备之后 RPC 和停止已实测。 [制品边界](../../../../internal/android/artifact.go) · [进程边界](../../../../internal/android/u2.go#L20) · [02 归档](02-uiautomator-artifact-and-lifecycle.md) · [02 验证](../../../verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md) | `rpc`、`U2Ready` 仍取静态地址，`ping` 及客户端未消费 Bearer。Shizuku 调用、就绪探测、复用与停止须绑定同一代次句柄。ADB 静态端点继续用于原路径。 [RPC](../../../../internal/android/rpc.go#L49) · [就绪](../../../../internal/android/rpc.go#L184) · [生命周期](../../../../internal/android/u2.go#L216) |
| 03 的实现提交 `1d06abf` 已在基线。目标机实测同 App UID 的 Go 监听及 Java 连接可使用 `files/` 下 `0600` 的文件系统 Unix 套接字，双方均可读取对端 UID。已签名探针从 `nativeLibraryDir` 启动 ARM64 Go；其 UserService 回报 UID 2000、`waitFor()` 的 `0` 和 `7`、受限 PFD 流及真实 PNG。 [03 归档](03-apk-runtime-probe.md) · [03 验证](../../../verification/shizuku-self-deploy/03-apk-runtime-probe.md) | 采用同向 Unix 套接字和 PFD。03 的授权属于探针包。04 必须取得 `com.mobileuse.vnext` 独立授权并实测运行期断开及重新绑定。 |
| `device-service` 现行配置与 adapter 均强制 ADB 串号，一次 `Prepare + EnsureU2` 成功即结束。截图直接 `exec-out`，保有 24 MiB 源上限、SurfaceFlinger ID 和 PNG 校验。 [配置](../../../../cmd/device-service/config.go#L70) · [组装](../../../../cmd/device-service/main.go#L41) · [准备循环](../../../../cmd/device-service/main.go#L142) · [截图](../../../../internal/android/device.go#L617) | 显式选择 Shizuku，并把截图取字节的传输与公共校验分开。保持运行目录锁先于设备和 App 接触。 |
| `SetDeviceReady(false)` 只清就绪及输入身份。`revokeSessionLocked` 才退休 O、取消 work。STOP 有独立 HTTP 路由和 App worker，现行主屏任务、recents、显示收尾为 `not_applicable`。 [就绪](../../../../internal/engine/engine.go#L782) · [撤权](../../../../internal/engine/engine.go#L1001) · [提交门槛](../../../../internal/engine/operations.go#L460) · [STOP](../../../../internal/engine/control.go#L406) · [主屏收尾](../../../../internal/engine/cleanup.go#L46) · [App STOP](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L448) | 失联使用专用短锁入口；STOP 独立运行。已确认的执行、旧工作的未知状态和物理收尾各自保留。 |
| 固定 `u2.jar` 本地 SHA-256 为 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`。`dexdump -d` 确认 `classes6.dex` 中 `Main.main` 调用 `runServer(9008)`。`runServer` 经 `InstrumentShellWrapper` 初始化 Context 和 UiDevice，调用 `wakeUp`，配置 `ObjectMapper`、`AutomatorServiceImpl`、`AutomatorService` 接口和 `Main$1` 错误解析器，设置临时目录，再启动 `AutomatorHttpServer`。`classes8.dex` 的原 HTTP `serve` 调用 `JsonRpcServer` 继承的 `JsonRpcBasicServer.handleRequest(InputStream, OutputStream)`。`classes6.dex` 的 `Main$1.resolveError` 会调用 `Throwable.printStackTrace()`。 | 包装入口复刻必要初始化和固定流式 RPC 调用，省去唤屏和原 HTTP 监听，使用受控错误解析器。实际 RPC、认证和 EOF 退出在本阶段实测。 [制品](../../../../third_party/uiautomator/README.md#artifacts-and-checksums) |
| `javap -c -p` 确认固定 `api-13.1.5.aar!/classes.jar` 中 `Shizuku.checkSelfPermission()` 会直接复用已授权缓存；同版本 API 提供 `Shizuku.getBinder()`，固定 AIDL 提供 `IShizukuService.Stub.asInterface(...).checkSelfPermission()`。 | App 在这个固定依赖边界从服务端读取实时许可。客户端 API 只用于请求授权及接收回调。运行期拒绝和撤权列入实测。 [固定依赖](../../../../third_party/shizuku-api/README.md) |
| 当前控制 APK 在标准构建中有 512 KiB 断言。03 从 APK 提取的 ARM64 ELF 数 MiB，且固定 JAR 为 3,306,229 字节。 [控制构建](../../../../android-control/build.ps1#L188) · [03 验证](../../../verification/shizuku-self-deploy/03-apk-runtime-probe.md#2-单元集成与构建自检) | 复用同一构建脚本与签名，增加显式 Shizuku 开发产物。开发 APK 允许超过 512 KiB，实际大小随构建记录。 |

开工快照：工作区干净，01–03 已归档。ADB 按 `model:PKR110` 唯一选中在线机，SDK 为 36，ADB shell UID `2000`、SELinux 域 `u:r:shell:s0`、`Enforcing`。可观察到 `shizuku_server`，当前用户无 `com.mobileuse.vnext`，未发现项目虚拟屏。服务端存在只证明 Shizuku 已运行。

### 1.3 执行证据、撤权与就绪

Android 子进程已经启动或 RPC 已经提交时，连接关闭无法证明原动作没有产生效果。即使重连后设备序号和开机 ID 相同，新连接也要独立验证，工作结果只能归属原代次。截图传输结束只证明收到源字节，其发布仍须经过引擎的会话和显示提交门槛。

## 2. 目标与范围

- 提供显式选择的 Shizuku 主屏后端，覆盖设备准备、身份、主屏探测、有回执输入、固定制品、uiautomator 观察与文本、原始截图。
- 在真实服务上完成 `start → observe → snap → act → STOP`。再以项目自身绑定失联验证撤权、回执、旧工作封闭与新会话恢复。
- 阶段边界为主屏开发集成。虚拟屏准入使用 `mode_not_selected`，受管 shell 的普通调用在派发前返回 `unsupported_feature`，显式 root 请求沿 `root_unavailable`。主屏的应用操作沿原模式门禁，Shizuku 后端未接通的应用查询或启动在设备 I/O 前返回 `unsupported_feature`。公开入口和鉴权沿用现有服务。05–07 分别处理虚拟屏与预览、应用与受管 shell、正式单 APK 发布。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保留现行 ADB 后端 | 手机回环 ADB 和无线调试配对 | 开发复用最多，需管理独立配对及端口 | 端口变动、ADB 未起或配对丢失阻断运行 |
| R2 Android 直接调度工具 | 由 App 或 UserService 跟踪设备操作并派发 | Go 接线较少，会话与 STOP 分布在多个进程 | 无法由一处关闭旧 O/P 或工作授权 |
| R3 Go 授权，Shizuku 执行原语 | 复用 01–03 的边界，App 桥接本机授权 | 需验证连接代次、二进制流和固定 RPC 隔离 | 断线混写或 RPC 失于隔离可能影响原工作或准入 |

采用 R3。桥接采用 I1（私有 Unix 套接字）。I2（回环 HTTP + Bearer）需增加共享回环监听及独立事件通道。固定 RPC 采用 U2（动态回环 HTTP + Bearer），可直接复用 02 的 `u2Handle.Endpoint()` 和现有 JSON-RPC 客户端；U1（无端口的管道/Binder RPC）需要另行接入流式客户端及队头阻塞测试。U2 在目标 ROM 的兼容和认证为验收条件，遇到需要改走 U1 的情况按路线图重新确认。

## 4. 判据

### 4.1 就绪与身份

Shizuku 模式仅在私有桥接通过认证、App 取得服务端实时 `checkSelfPermission()` 许可、可信 UserService 自报 UID 2000 且完成两种精确退出码探测、设备/开机身份格式核验、制品 SHA-256 双端核验以及当次包装进程认证 `/ping` 后报告设备准备完成。Go 分配服务进程内单调递增的私有代次。探测、句柄、请求、结果和失联事件均绑定代次。`/health`、App 控制同步、裸 Binder、单个 `/ping` 各自只贡献本层事实。`can_start` 仍由引擎综合恢复、配对、App 同步、通知 STOP、显示模式和交互状态。引擎只在发布设备就绪时切换其派发上下文的代次。普通 work 在被接纳时把已发布代次写入自己的 `context.Context`，准备调用显式绑定候选代次。Shizuku 适配器要求该代次匹配原通道和端点，缺失、取消或代次已封闭时在设备原语提交前拒绝。

### 4.2 派发证据

| 情形 | 回执与处理 |
| --- | --- |
| 参数拒绝、认证前取消、旧/关闭代次，或同请求明确回报未启动 | `DispatchNotDispatched`，实际执行零次。只有发送执行请求前的拒绝或远端同请求明确的前置拒绝能证明这一点。 |
| 收到同代次且同请求的完整进程退出证明 | `DispatchTerminated`，保留退出码。非零仍是已终止，由调用方解释。 |
| 文本 RPC 完整匹配业务响应 | 复用现行文本回执、核验及回读。 |
| 请求已经或可能交付，随后断连、超时、取消，或帧/结果未完整匹配 | 现有不确定回执，保留此前分别确认的事实。拒绝重放动作。 |
| 已封闭代次的回复迟到 | 只能用于原工作的现有接收门槛。不得关闭或确认新工作，不得改变新代次就绪或发布新 O。 |

### 4.3 STOP、失联与恢复

- STOP 继续通过独立的 `/v1/control/stop` 和既有 App worker。短锁内撤权及取消，独立收尾不等待桥接、普通 work、数据流、账本刷盘或物理进程退出。
- 当前 UserService 或 Shizuku Binder 死亡、确认授权失效、认证控制连接关闭均封闭该代次。App 用固定 AIDL 的实时权限查询在绑定前、原语前和空闲期检查，并处理两个 Binder 的死亡通知。当前绑定的权限拒绝或死亡关控制连接。关键文本写入通过同代桥接先重验授权，普通读 RPC 受包装进程的代次生命周期约束。单条命令超时或单条数据流断开而控制连接仍有效时，只记录该次操作结果。
- 包装进程已就绪后意外退出，关闭该代次控制连接。App 可在原 Binder 仍获授权时重连，取得新的 Go 代次。准备失败时主动回收与普通 RPC 超时各有独立判据。
- 协调器按原代次封闭派发和准备提交。引擎 `HandleDeviceDisconnected` 在短锁下清就绪、推进输入身份修订、撤销已接纳的工作及原 `starting`/`active` 会话。会话终态为 `device_unavailable`，该次失联阻断原因在账本硬错误之后、一般恢复状态之前显示。若 STOP 已结束原会话，保留 STOP 的终态与收尾。只有实际转换原会话到 ended 的调用创建清理记录，原 reason 与记录在同一短锁内确定；收尾和持久化在锁外推进。主屏应用与显示沿现有收尾语义。因失联取消的 `start` 保留现行启动撤权的结果形状，原会话 `reason` 为 `device_unavailable`；早于创建会话的失败使用当前设备准入原因。
- 重连使用新的控制连接代次完成全部准备。旧工作释放或按现行最多 5 秒逻辑交接后可启动新 P。旧工作上下文、旧 RPC 句柄和迟到通知均不能使用新端点。旧工作保留其原执行证据。

### 4.4 入口与数据

- Go 在 App 私有目录先取得进程锁，再监听 `AF_UNIX`。目录 `0700`、套接字 `0600`、双方读取 `SO_PEERCRED` 并验证预期 App UID，握手校验本地独立的 256 位随机桥接令牌。只有认证控制长连可建立代次和上报该代次失联。新绑定在上一代封闭后才可进入准备。
- 控制长连只承载代次、请求关联和失联；每次原语使用关联的一次性 Unix 数据连接。控制邀请仅含请求标识，原语只能在认证并匹配该次邀请的数据连接上提交一次。发送前检查取消和代次，首次尝试写入原语帧后保守记为可能交付，除非获得匹配的前置拒绝或完整退出证明。长度和截止时间均受限，异常流可独立关闭。App 检查本次绑定与实时授权后调用 UserService。UserService 在 Binder 入口验证 `Binder.getCallingUid()` 等于项目 App UID，Shizuku 保留 `destroy` 事务另按 shell 服务身份校验。桥接只接受适配器的固定主屏命令和输入参数、固定制品、包装进程生命周期、权限重验和定向截图，命令在服务侧验证后构造确定 argv。
- App 与 UserService 的新 AIDL 为 stdout、stderr 和固定二进制分别使用 PFD，App 与 Go 间复用有界数据连接。按同代请求和完整长度/结束证明接收结果。短命令分别保持 stdout 8 MiB 与 stderr 64 KiB；截图执行 `screencap -p -d <sfid>`，Go 共用 24 MiB 源上限和 PNG 判据。固定制品定长上传到临时文件，目录固定，校验摘要后原子移入，副本与 ADB 固定路径隔离。提前关闭、超长或缺完成证明的字节流均拒绝。
- UserService 以 UID 2000 启动 `ShizukuU2Main`，类路径含控制 APK 和原固定 JAR。独立入口在主线程且 Looper 尚未准备时调用 `InstrumentShellWrapper.getInstance().getContext()` 初始化 Context 和 main Looper，随后构造 `AutomatorServiceImpl` 建立 UiDevice/UiAutomation。设置可写 `java.io.tmpdir`，用 `ObjectMapper`、服务实现和 `AutomatorService` 接口构造 `JsonRpcServer`。包装跳过 `wakeUp`。关闭调用异常日志，使用自定义错误解析器返回 Go 已知的受控类目，错误响应与日志均无原始异常字符串或堆栈。构造成功后才监听，`/ping` 确认的是认证端点就绪，实际无障碍调用由观察与文本验收。
- 包装仅在 `127.0.0.1:0` 提供 `/ping` 和 `/jsonrpc/0`，两个路径均在处理前常时间校验 256 位随机 Bearer；缺或错返回 `401`。令牌经受认证桥接和 stdin 传入，仅在内存中保留。认证前限制读取量和期限，匹配后经 `JsonRpcBasicServer.handleRequest(InputStream, OutputStream)` 处理 RPC，响应维持 HTTP 200 JSON 与 64 MiB 上限。入口避开固定 `AutomatorHttpServer` 和 Servlet/Portlet `handle` 路径。Go 禁止包装客户端重定向和代理。从包装进程的有界启动回执取端口；App/UserService 为该代持有进程句柄和生命周期管道，关闭时以 stdin EOF 结束进程，分别核验退出与端口不可用。

## 5. 算法

1. 按现有启动次序读配置、取得运行目录锁、加载账本，再启用后端。ADB 保持原 `prepareDevice`。Shizuku 协调器接收私有认证连接与退出通知，HTTP 控制同步和 STOP 可先于设备就绪。
2. App 在 Shizuku 开发配置生效时绑定。借助公开 Shizuku API 请求授权与注册监听，通过固定 AIDL 查询服务端当前许可。授权结果、UserService 实例、绑定回调和死亡回调按 App 本地绑定标识归属。仅持有效许可的当前 UserService 开启桥接；已授权状态每次实际调用前及空闲时至多间隔 2 秒重验。确认拒绝、权限异常或 Binder 死亡先封闭本地桥接并关闭控制长连。未知的单次查询超时本身仅拒绝该次派发。
3. Go 对认证连接代次启动有界准备，复用执行身份、短命令、制品与进程句柄。工作流为 `绑定候选 → 准备中 → 认证 RPC 就绪 → 允许新工作 → 封闭`。准备 I/O 在协调循环之外执行，连接关闭能先撤权。准备失败按原 5 秒节奏有界重试，只重试准备；发布前重验授权和当前代次。协调器只对仍有效的准备结果通知引擎就绪，随后触发现有 `RetryRecovery`。恢复 I/O 不阻塞协调器。引擎接纳 work 时冻结代次，适配器在实际发送前重验该代次，日常 RPC 的地址和令牌取自该代次专属快照。
4. 失联使该代次先退出可派发状态。协调器串行裁决当前代次断开和准备事件，丢弃旧事件，先通知引擎撤权，再启用新代次。关闭旧端点及回收旧句柄只作用于旧代次。原账本恢复有独立的有界维护路径，可用当时已准备代次做只读身份比较；旧工作和旧物理清理不得借用新通道执行原动作。
5. Go 继续用引擎现有工作、会话、显示和期限门槛裁定动作与发布。退出服务时释放本项目持有的桥接、PFD 和包装句柄，核对物理退出与监听状态。新会话准备与原会话物理证据分别记录。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `internal/android` | 显式 Shizuku 构造注入 `shortCommandExecutor`、`artifactTransport`、`u2Launcher`、`u2Handle`，并接通 `Prepare` 的本机探测与 `CaptureImage` 的稳定截图字节入口。复用命令构造、设备事实解析、原始 PNG 校验、固定制品复核、文本结果判定。`rpc`、`U2Ready`、`waitReady`、复用及停止探测均取同代次句柄的基址与 Bearer。日常 RPC 取端点的短同步与生命周期的长 I/O 隔离。所有 Shizuku 分支拒绝回退 ADB。 |
| `cmd/device-service` | 按私有 `backend` 分支构造 ADB 或 Shizuku，启动原 ADB 准备流程或 Shizuku 常驻协调器。注入引擎的主屏开发能力。Shizuku 只要求为其已接入的路径提供制品，`adb.serial` 和 `applist_dex_path` 均可缺省。不支持的平台固定拒绝 Shizuku 后端。 |
| `internal/device`、`internal/engine` | 在 `internal/device` 定义类型化的上下文代次标记。引擎的 `acquireWork` 在原状态锁内冻结该代次。增加代次就绪/失联入口，保持原 ADB 就绪接口。`engine.Config` 用内部能力标记表示 Shizuku 主屏阶段，在 `canStart` 的模式判断，以及合法请求的 `app find/list/open`、`shell` 派发前拒绝未接通功能。各门禁在工作位置、设备 I/O、O 认领或执行窗口前生效。 |
| `android-control/` | 控制 App 的授权、UserService、私有桥接和 `ShizukuU2Main` 的固定 `handleRequest` 流式入口及受控错误解析，复用 03 固定 AAR/注解与 AIDL 工具链。同一构建脚本的显式开发选项生成独立产物，开发清单启用 `ShizukuProvider`、`API_V23`、`V3_SUPPORT`、`extractNativeLibs`。复用现有 App 签名和 STOP。ARM64 Go ELF 作为 STORED `libdevice_service.so` 打包并校验 16 KiB 对齐，固定 JAR 随开发包提供给 Go 校验。前台控制服务只负责开发配置下的启动、停止及桥接。开发包体积按实际报告，正式包体与发布由 07 处理。 |
| `third_party/uiautomator/` | 以现有固定摘要读取同一 JAR。包装入口兼容性在本阶段验证。 |

### 6.2 配置与取值

- `backend` 缺省 `adb`。`shizuku` 私有段使用 App 文件系统套接字绝对路径、独立 256 位随机令牌及 8 秒默认、15 秒上限的每命令预算。App 与进程通过权限受限的私有配置取得路径和桥接令牌；控制 token、agent token、桥接 token 分开。设备服务、控制同步与 STOP 继续只用既有回环认证。
- 复用现有 45 秒准备预算和 5 秒准备退避。Shizuku 模式保留输入、树、截图受现有工具预算的约束。尚未发出请求的接入超时和已可能交付的执行超时按 §4.2 分别处理。
- 开发 APK 启动配置位于私有目录；实机验收时用已有 `run-as` 开发写入路径安装其独立测试配置。该配置及测试中断入口只随显式开发构建启用。正式配对配置、自动托管、覆盖升级及 MCP 安装由 07 验收。

### 6.3 日志与可观测性

复用现行白名单事件和错误。必要时只增加后端类型、授权/连接阶段、代次、退出码、单次派发计数、字节数及耗时。命令内容、令牌、输入、截图、树和异常原文均留在执行边界内。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一执行权威 | Go 引擎接纳、消费并撤销工作。桥接封闭能力只是当前传输的设备事实。 |
| STOP 不等待 | 保留独立 App worker 与 HTTP 入口，收尾和持久化独立于停止响应。 |
| 条件化发布与单次消费 | 已派发回执与观察结果分开处理。作废代次、老会话和过期工作不能提交新 O。 |
| 有限交接和事实分层 | 原会话收尾保留未知执行，不把旧物理事实作为永久准入门槛。 |
| 固定目录锁与固定制品 | 服务锁先于 IPC 和准备；哈希校验先于固定制品使用。 |

### 6.5 契约与文档影响

公开 API 字段、协议版本和发行号沿用基线。将已具备的后端选择、开发运行方式、主屏能力以及失联终结与新会话行为同步到受影响的架构、接口与运行文档，按仓库规则另做独立只读文档审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

项目控制 App 获得 Shizuku 权限后，Go 引擎可据主屏条件接纳会话、读取 UI、截图并执行输入。现有回执可以对照 ADB；工作会在当前 Shizuku 通道失效时撤权。

### 7.2 本阶段的限制

| 现象 | 原因 |
| --- | --- |
| 手机重启而 Shizuku 尚未运行 | 无线调试模式 Shizuku 的启动依赖系统用户流程。 [Shizuku 启动手册](https://shizuku.rikka.app/guide/setup/) |
| 授权丢失后可能仍有动作效果 | 已提交的 Android 操作有独立生命周期，撤权时间与物理确认分开。 |
| 真实设备服务和项目绑定恢复各自需要证据 | 全局停止 Shizuku 会影响其他 App。本次故障限制于项目绑定，竞态和死亡通知另用确定性夹具覆盖。 |
| 主屏验证只覆盖开发集成 | 虚拟屏、实时预览、任务生命周期、普通受管 shell 和正式发布分别由 05–07 验收。 |

### 7.3 成本

增加 App 到 UserService 调用及每次原语的数据连接。验证记录报告输入、截图、文本、STOP 和重连所耗时间，并与既有预算核对。

## 8. 验证计划

### 8.1 单元与集成测试

| 用例 | 可观测结果 |
| --- | --- |
| 短命令回执 | Shizuku 侧派发前取消或明确前置拒绝为零次；完整 `0/7` 退出各一次；提交后断连/截断、同连接旧请求回复为未知，后端不重发。现有 `TestInputReceiptSeparatesRemoteExitFromTransport` 保持通过。 |
| 设备准备与代次 | 当前同代身份、摘要、认证 `/ping` 均满足才就绪；快连慢就绪、断连后迟到准备、旧代次断开不改写新代次。故意在新代次启用后恢复旧上下文，新端点收到的请求为零。单命令超时只结束该次请求。 |
| 认证与数据 | 不合法对端、缺错令牌、无邀请/重放、过长与提前关闭、固定制品复验失败均拒绝。测试两个 RPC 路径的认证成功、缺错 `401`、端点退出、错误响应无异常原文/堆栈，以及 Go 包装客户端无重定向。复用现有文本匹配结果用例。 |
| ADB 和配置 | 原配置无 `backend` 仍选择 ADB。Shizuku 缺 `adb.serial` 和 `applist_dex_path` 可通过配置；准备和截图路径接入 Shizuku 后使用失败即报的 ADB 夹具验证零调用。主屏能力门禁在 §8.2 经真实服务验证。 |
| 反向对照 | 分别临时移除旧代次检查、把提交后断连错报未派发。记录对应断言转红、复原后转绿。 |

按用户确认，主 agent 只执行必要定向测试，覆盖变更的 Android 适配、配置、桥接和包装，以及标准/开发 APK 和 Linux/ARM64 交叉构建。全库和 Go 引擎测试命令均跳过。引擎的 STOP、失联和续接证据来自真实服务的受控实机检查与代码复核。精确引擎竞态缺少本阶段套件的独立证据，验证记录如实标注。

### 8.2 实机/系统级

1. 主 agent 按 `model:PKR110` 唯一选中设备，确认相关端口、进程与显示。独立开发产物同签名覆盖安装，保留 App 私有数据。经系统 UI 处理安装、项目 Shizuku 授权与通知权限，选主屏模式。安装测试目标 `com.mobileuse.probe`。ADB 承担安装、测试准备、探针转发和只读检查。
2. 核对 App/Go 同 UID、UserService UID 2000、精确退出码和固定制品 SHA-256。Shizuku 业务执行零 ADB；设备无 `*:9008`，动态 U2 仅本机回环。对 `/ping` 与 `/jsonrpc/0` 检查无令牌和错误令牌均 `401`，从真实 Go 路径核对主线程初始化成功以及认证 RPC 经固定 `handleRequest` 完成。熄屏后重新准备，确认包装启动不唤屏。正常准备只有一个实例；关闭项目绑定后核验进程 EOF 退出与端口关闭。
3. 经真实 `device-service` 的认证工具 API 发起主屏 `start`、`observe`、`snap`、`act`。点击计数从 0 增至 1，含中文的固定测试值精确读回。内存核对截图格式、尺寸及页面。分别检查虚拟屏准入与 `app`/`shell` 静态拒绝，确认后者不认领 O。
4. 与开发构建的受控慢请求夹具配合，等请求进入指定边界后点击项目 STOP 通知。核对停止回执早于夹具释放、已确认事实保留、未知保持未知、旧 O 不可用且迟到结果无新 O，测试任务与主屏保留。精确传输派发边界由 §8.1 夹具覆盖。
5. 让本项目 UserService 解绑或死亡，保留 App 控制服务和 Go 进程，测试活动会话 `reason=device_unavailable`、旧 O 退休、旧包装进程收尾、未恢复时 `can_start=false` 且 `blocking_code=device_unavailable`。再绑定后用新 P 获得新会话。用单独样本在 Shizuku 管理器只撤销本项目授权并复验拒绝，随后恢复许可。如果 ROM 因管理器撤权同时强停 App，分别记录该进程事实及下一启动的权限拒绝，使用独立解绑样本验证同原进程的失联状态和重连。共用 Shizuku 服务继续运行。
6. 关闭开发运行后复用 ADB 后端，执行受影响的准备、RPC、截图、点击回执和停止回归。回收本次建立的桥接、进程、转发与临时配置。同签名覆盖安装保留 App 私有数据。受阻时记录具体失败位置及受影响的下游验收。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/04-shizuku-device-backend.md`。记录基线与实现提交、依赖证据、配置形态、固定制品及运行身份、执行命令、单元/集成/真机结论、派发次数、STOP 和失联时序、物理收尾。原始截图、树、输入、序列号、令牌及原始响应不入库。

## 9. 已定与未决

### 9.1 已定

| 项 | 2026-12-01 开工讨论确认 |
| --- | --- |
| 后端及范围 | R3，OnePlus Android 16/ARM64 的主屏通道。ADB 向后兼容，07 集中正式发布。 |
| Go ↔ App | I1，Go 监听 + App 连接，双向 UID 与独立令牌。失联事件走桥接控制长连；App STOP 继续用独立 HTTP 控制入口。 |
| 固定 RPC | U2，原固定 JAR 及校验值，包装入口仅绑定动态回环端口并验证 Bearer，令牌经 stdin。 |
| 失联与复验 | 当前通道失联撤权为 `device_unavailable`，重新验证后以新 P 开始。实机故障限定在项目的绑定或授权。 |
| 开发构建 | 512 KiB 可放宽，04 开发 APK 记录实际包体。使用显式构建选项和独立产物输出。 |
| 执行授权 | 独立审阅通过即实施。主 agent 直接操作 OnePlus 完成安装、权限、STOP、故障恢复和清理。 |
| 定向验证 | 仅必要定向检查与实机验证。跳过全量和 Go 引擎测试命令。主 agent 亲自执行验证。 |

首轮独立审阅发现固定包装初始化、实时授权、ADB 硬编码路径、工作代次、失联收尾与能力门禁六项设计缺口。各项采纳并写入 §1.2、§4–6、§8。`start` 在已有会话时继续复用原启动撤权结果形状，由该会话 `reason` 提供失联事实，避免改动开放字段和既有恢复分类。对管理器撤权与项目绑定断开采用两个独立实机样本，便于在 ROM 强停 App 时保留准确的进程证据。

复检确认其中五项关闭。包装项以字节码核实的流式 `handleRequest`、入口主线程初始化、受控错误解析和相应验收为通过条件，已逐项纳入 §1.2、§4.4、§6.1 和 §8。独立复检结论在上述条件满足后无其他阻断项。

### 9.2 实施期须关闭的事实

项目 App 的实时授权、固定 `JsonRpcBasicServer.handleRequest` 包装加载、动态回环认证、包装进程 EOF 退出，以及项目绑定失联后的主屏恢复由主 agent 在 §8.2 关闭。03 的探针证据支持设计选型，每项仍须在本项目开发构建上取证。

## 10. 实施顺序

1. 对照当前基线复核前置和判据，独立只读审阅并复检。按用户已明确的授权，审阅收敛后直接进入实现。
2. 接通开发 App 的进程启动、授权和桥接，再接设备身份、固定制品、截图、短命令和包装进程证据。
3. 并入 Go RPC 和引擎的设备失联与代次，落实主屏能力边界和 STOP/失联竞态，运行单测、反向对照和定向回归。
4. 主 agent 完成 OnePlus 闭环和 ADB 实机回归。同步正式文档，单独完成只读文档审计再提交实现。
5. 移动并更新提案链接、补 §11 和验证记录，另作归档提交，向 05/06 交接已通过的判据。

## 11. 实施结果

### 11.1 已落地

接入 I1 私有 Unix 套接字、可选择的 Shizuku 后端和 U2 认证回环包装。控制 App 开发 APK 复用控制签名。OnePlus 主屏 `start`、`observe`、`snap`、点击和中文读回通过，通知 STOP 在暂缓的点击回复前撤权。两条包装路径的缺失和错误 Bearer 均被拒绝。标准 APK 与开发 APK 构建、必要的 Go 定向检查已通过。项目解绑缺口由修复提交 `a138322` 关闭：App 关闭桥接前先 `shutdownInput`/`shutdownOutput` 再 `close`，Go 的 `Channel.monitor` 约 0.4 ms 内读到 EOF；同一实机样本 503 ms 内结束为 `device_unavailable`，在途点击保持 `uncertain` 且无新 O，旧 O 被拒，解除暂停后以新 P 开始新会话。详见[验证记录](../../../verification/shizuku-self-deploy/04-shizuku-device-backend.md)。

### 11.2 与提案不同或未执行

项目解绑时的会话撤权已由修复提交 `a138322` 复验通过，原始 App 侧只 `close` 导致 Go 收不到 EOF 的缺口关闭。按用户最后指示收敛为最小实机闭环，授权撤销、免唤屏、虚拟屏拒绝及 ADB 实机回归未补跑，手机保留控制 App 与探针。正式文档独立审核推迟到 07。
