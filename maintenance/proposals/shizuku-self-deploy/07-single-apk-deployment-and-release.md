# 提案：交付单 APK 无 root 自部署与整组发布

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：Android 16、ARM64 的 Shizuku 手机，自部署控制 APK、手机 HTTP MCP、保留的 root 部署入口与同提交 Windows 工具。
影响范围：控制 App 前台服务和配置、Go 进程托管与启动验证、APK 打包和发布清单、正式操作文档与实机验证。
契约（`/api/*` 字段与 `contract_version`）：07 拟沿用 04–06 确认后的工具与字段。运行安装、后台恢复和默认启动方式是本阶段的交付行为。版本值从唯一版本源生成。

本文定位以基线为准。开工以[04 设备后端](../implemented/shizuku-self-deploy/04-shizuku-device-backend.md)、[05 虚拟屏与预览](../implemented/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)和[06 应用与受管 shell](../implemented/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)已验收为直接前置，并读取[03 APK 探针](../implemented/shizuku-self-deploy/03-apk-runtime-probe.md)的原生启动与存储证据。阶段安排见[专题路线图](README.md)。

## 0. 摘要

将两个 Go 运行组件及固定制品收进同一签名控制 APK。用户打开控制 App 时，App 自动检查并补启动缺失或已退出的进程。前台服务在后台运行期间监视两个进程并有界自恢复。手机 MCP 随后台默认开启 HTTP。首次配置在手机生成，同签名覆盖升级保留令牌、账本和用户数据。以无电脑安装闭环、手机整组覆盖及同提交 Windows 双入口探针作为交付证据。

## 1. 问题

### 1.1 现象与代价

当前 `deploy.ps1` 负责装包、生成三套配对配置、启动 root chroot 内的 Go 服务和 MCP、启动控制 App，再轮询健康与准入。控制 App 现有前台服务维护通知、同步和 STOP。单 APK 自部署需要把生成配置、核验制品和监视进程的责任移到手机，同时保留用户显式关闭后台的含义及引擎的恢复权威。

### 1.2 证据链

- 当前发布先按版本源构建 Go，再构建 APK 并汇总固定制品和外部清单（`build-release.ps1:120-126` 顺序天然支持把 Go 产物喂入 APK）。`AndroidManifest.xml:19` 当前设 `debuggable="true"`，而 `deploy.ps1:449-453` 实际已走 `su` 写入 `files/connection.json` 且不使用 `run-as`，无 root 单 APK 须改为 `debuggable="false"` 以防 `run-as` 泄露三枚令牌、账本与消息。另 `android-control/build.ps1:188` 有硬编码 512 KiB APK 体积上限（`524288`），`:170` 使用 `zipalign -f 4`，`:173` 使用本地忽略的 `android-control/build/signing/debug.keystore`，`manifest.json` 尚未记录 APK 签名证书指纹。 [build-release.ps1:120](../../../scripts/build-release.ps1#L120) · [build-release.ps1:244](../../../scripts/build-release.ps1#L244) · [verify-manifest.ps1:268](../../../scripts/verify-manifest.ps1#L268) · [AndroidManifest.xml:19](../../../android-control/app/src/main/AndroidManifest.xml#L19) · [android-control/build.ps1:170](../../../android-control/build.ps1#L170)
- 当前部署生成互不相同的 Agent、Control 和 MCP 令牌，分别派发给 Go 服务、控制 App、手机 MCP；默认由 `-transport http` 启动手机 MCP，控制 App 配对地址为设备回环。`internal/mcp/http.go:39` 对不带 `Origin` 头的请求在 `allowed_origins: []` 下直接放行、带 `Origin` 头时默认 `403` 拒绝。 [deploy.ps1:236](../../../scripts/deploy.ps1#L236) · [deploy.ps1:329](../../../scripts/deploy.ps1#L329) · [deploy.ps1:443](../../../scripts/deploy.ps1#L443) · [deploy.ps1:460](../../../scripts/deploy.ps1#L460) · [mcp/http.go:39](../../../internal/mcp/http.go#L39)
- 控制 App 已有可见 Activity 触发前台服务的入口，`Manifest` 设置 `stopWithTask=false`，`ControlService.java:232` 无条件返回 `START_STICKY`，且仅有会话 `ACTION_STOP`，尚无持久化 `background_wanted` 开关与 `ACTION_SHUTDOWN_BACKGROUND`。当前控制配置从 `files/connection.json` 读取。 [MainActivity.java:581](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L581) · [ControlService.java:202](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L202) · [ControlService.java:232](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L232) · [ControlService.java:518](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L518) · [AndroidManifest.xml:41](../../../android-control/app/src/main/AndroidManifest.xml#L41)
- `device-service` 取得固定目录内核锁后才接触账本、App 和设备。`/health` 提供版本和服务实例，`can_start` 单独判断准入。MCP 配置已有回环、Bearer token 和 Origin 检查。目前 `cmd/device-service/main.go:94` 与 `cmd/device-mcp/main.go:93` 只响应 `SIGINT`/`SIGTERM`，尚无父进程失主退出通道与 `net.Listen()` 后的就绪回执。 [device-service/main.go:41](../../../cmd/device-service/main.go#L41) · [device-service/main.go:94](../../../cmd/device-service/main.go#L94) · [httpapi/server.go:104](../../../internal/httpapi/server.go#L104) · [device-mcp/main.go:93](../../../cmd/device-mcp/main.go#L93) · [device-mcp/config.go:31](../../../cmd/device-mcp/config.go#L31) · [mcp/http.go:23](../../../internal/mcp/http.go#L23)
- Android 对从后台启动前台服务有系统限制，系统也可能在用户停止 App 时直接结束整个 App。无线调试方式启动的 Shizuku 在系统重启后需要重新启动。 [Android 前台启动规则](https://developer.android.com/develop/background-work/services/fgs/restrictions-bg-start) · [Android 用户停止 App](https://developer.android.com/develop/background-work/services/fgs/handle-user-stopping) · [Shizuku 启动说明](https://shizuku.rikka.app/guide/setup/)

### 1.3 为什么直觉会出错

APK 能被安装仅证明签名和安装条件满足。启动时还需要证明 App 能执行内置产物，进程拥有本轮监听与配置，且设备可用。页面反复进入、前台服务重建以及进程死亡通知可能同时到达。若各自启动进程，容易出现重复启动、旧回调重启已关闭的后台或把旧监听当成本轮就绪。

## 2. 目标与非目标

- 用户从手机取得并安装一个控制 APK，再执行 Shizuku 启动及授权、允许必要的通知和选定显示模式。打开 App 自动检查两个 Go 进程，后台默认提供手机 HTTP MCP。
- 明确区分页面退出、单个 Go 进程崩溃、App 进程中断、会话 STOP、关闭后台、系统停止、系统重启与覆盖升级。
- 由 App 私有存储生成和保留配置、令牌与账本。外部客户端只需自己的 MCP 地址及令牌。旧 root/ADB 入口保留原部署路径。
- 首版主动做轻与非目标：不做 App 内“无 root 自部署 ↔ 外部 root 部署”切换 UI（按目录与既有文件自动识别）；手机 MCP 页面只做地址展示与默认隐藏的点按查看/复制 `mcp_token`，不做 UI 令牌轮换与 `allowed_origins` 编辑器（固定 `[]`）；仅打 `arm64-v8a`，不引入多架构或复杂的双向进程控制协议。
- 首版适用当前 Android 16 ARM64 基线。同机方案沿用回环端口。跨设备公开访问、其他 Android 版本和全自动开机启动属于独立范围。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 沿用手工部署 | 从主机或手机原生 ADB 写入二进制、配置并启动 | 复用现有脚本，仍需单独建立调试和维护链 | 配对或端口变化直接影响部署，用户需维护多个制品与配置 |
| R2 签名 APK 加 App 前台托管 | APK 内置两个 Go 程序和固定制品，App 保存私有配置，Shizuku 只负责设备执行 | 需要 App 进程监督、清单校验与恢复接线 | 签名错配、半写配置、失主进程与端口冲突需要确定处理 |
| R3 子进程独立常驻并自动开机 | 由 App 或 UserService 脱离启动后持续托管 Go 进程 | App 退出期间端口可能仍在，需要额外常驻与用户意图协调 | 系统停止、Shizuku 重启和旧进程残留使执行归属难以证明 |

选 R2，按已确认的打开 App 自动检查及后台监视规则实施。R1 继续覆盖现有 root 开发与发布路径。

## 4. 判据

### 4.1 APK、制品与部署方式

- 无 root 正式 APK 须设 `android:debuggable="false"`、仅打包 `arm64-v8a`，两个 Go 可执行组件采用 03 验证过的承载方式，在普通 App UID 下运行。将 `android-control/build.ps1:188` 的单一 512 KiB 门禁拆分为「前端 + Java 壳体积上限」和「含内嵌制品总 APK 上限」；若 03 确认 R2（`lib/arm64-v8a/*.so` + `extractNativeLibs="true"`），同步确认 `zipalign -P 16` 对齐。固定 JAR/DEX 先核验再按 04–06 的边界交给 Shizuku，运行目录、账本与配对凭据仍属于 App。APK 的目标签名与允许覆盖的安装一致。
- 组包时从同一已提交源码生成嵌入清单与 `build/release/manifest.json`。嵌入清单校验 APK 内输入的名称、字节数、哈希、ABI、共同版本和工具目录指纹。外清单独立核验最终 APK 以及配套产物，记录并由 `verify-manifest.ps1` 校验 APK 签名证书 SHA-256 指纹。APK 内校验以系统已验签内容为来源。
- 外部 root 与自部署通过目录隔离和自动识别兼容，首版不做运行模式切换 UI：外部 root 兼容配置保留在 `files/connection.json`（不覆写）；本机自部署配置与状态收进独立子目录 `files/self-deploy/`（`config.json`、`mcp-config.json`、`connection.json`、`state/`），另由 `files/runtime-mode.json` 持久化运行方式。首启判定：已有 `runtime-mode.json` 按其运行；无 `runtime-mode.json` 但已存在 `files/connection.json` 则自动进入 `external_root` 兼容路径（不启内置 Go、不改写旧配对）；两者皆无的全新安装默认进入 `self_deploy`。端口占用而归属未确认时给出受控故障。

### 4.2 首启、补启动和单实例

- 用户从可见主入口主动打开 App 时，置持久化 `background_wanted=true` 并向 `ControlService` 合并提交一轮启动检查。前台服务是唯一启动监督者。页面重建、权限弹窗返回或重复打开合并到当前轮。「关闭后台」（`ACTION_SHUTDOWN_BACKGROUND`）将 `background_wanted=false`、递增托管代次取消待执行退避定时器，同一轮页面回调继续服从关闭意图。系统因 `START_STICKY` 重建已有前台服务时，先读 `background_wanted`：为 `false` 立即 `stopSelf()`，为 `true` 才延续有效后台运行意图。系统重启后由用户重新启动 Shizuku 并打开 App。
- 检查配置、制品及存活进程的当前归属。有效实例继续工作，缺失或确实退出的组件按序补启动。首次启动先由 `device-service` 取得原目录锁并报告当前实例，再启动 `device-mcp`。MCP 已运行且仍引用相同的已核验配置时，可以跨设备服务短暂退出继续监听。
- 防孤儿与监听归属证明：`ControlService` 为每个受管子进程持有独占写端的内核保活管道（仅对 `device-service` 与 `device-mcp -transport http` 传显式 `--watch-stdin-eof`，不干扰 stdio 模式；且明确不从 Java 线程池线程使用 Linux `PR_SET_PDEATHSIG`，避免线程回收误杀子进程）。Go 进程在 `net.Listen()` 绑定端口成功后输出一行 JSON 就绪回执（含 `instance_id`、`pid`、`listen`、`version`）；`ControlService` 必须同时核验 `Process.isAlive()`、`device-service` `/health` 的 `service_instance_id` 与版本，以及 `device-mcp` 携带本机 `mcp_token` 的 `initialize` 响应与版本，不把未知端口占用冒充为本轮就绪。等待首次 Shizuku 授权或运行中失联时，已启动的服务可继续报告状态。
- 每个角色同一时间只允许一轮启动、停止或重启。处理旧实例应先核对身份与托管归属。单角色维护独立指数退避（候选 `1s → 2s → 4s → 8s → 15s`，连续失败 5 次进入明示故障态，待用户重新打开或点重试复位）；对结构性失败——`device-service` 退出码 `2`（配置错）/`3`（`flock` 锁竞争）与 `device-mcp` 退出码 `4`（端口被未知占用）——快速报错收敛，不盲目死循环重试。后端权限状态由 04 和引擎准入维护。

### 4.3 关闭、故障与恢复

| 场景 | 判据 |
| --- | --- |
| 退到桌面、正常划掉最近任务 | App 前台服务存活时，两服务继续。现有会话可用性仍按实时 STOP、权限、设备和模式判定。目标 ROM 对后台限制的实际行为单独验证。 |
| 只有 MCP 退出 | 单独补启动同一 HTTP 入口，端口和令牌不变。Go 引擎继续持有会话，已有请求的客户端取消仍按现行规则处理。 |
| 设备服务退出 | 引擎实例已结束。新设备服务以原目录启动，按账本核对旧会话和清理证据。MCP 可以等待其恢复，设备就绪后以新 `start` 开始会话。 |
| Shizuku 停止或授权丢失 | 04 负责撤权并重新绑定。健康的 Go 进程和 MCP 状态入口可继续。重新连接不自动重放原命令。 |
| App 进程异常退出 | 即使 App 被 `SIGKILL`，内核关闭保活管道写端后两个 Go 进程读到 `EOF` 即走与 `SIGTERM` 相同的优雅退出链。系统重建前台服务时按 `background_wanted` 接回配置与恢复流程。未知旧实例记录为故障，避免并发接管。 |
| 用户按 STOP | 用现有独立载体结束当前会话并触发收尾。`background_wanted` 继续有效，两个服务继续提供状态与后续会话能力。 |
| 用户关闭后台或让系统停止 App | `ACTION_SHUTDOWN_BACKGROUND` 先置 `background_wanted=false` 并取消待执行退避/启动，先走独立 `stopWorker` 撤权当前会话，再对已核验的 `device-mcp` 与 `device-service` 关闭保活写端/`SIGTERM`（有界等待 + `destroyForcibly` 兜底）最后 `stopSelf()`。系统直接强停时靠保活管道 `EOF` 与后续账本保留真实状态。下一次用户主动打开 App 时重新执行默认启动。 |
| 手机重启或覆盖升级 | 配置、账本和令牌保留。用户打开新 App 后按当前制品和权限重新初始化，旧会话按恢复规则结案。 |

自动恢复以进程退出通知为主。托管保活管道的写端只由当前托管者持有；Go 进程读到 `EOF` 在有界时间内按已有关闭路径优雅退出。退避与重试按 §4.2 规则执行，连续故障达到限额后进入明示状态，用户主动重新打开或处理前置故障后可再次检查。旧代次的回调和定时任务只能结算自身。

### 4.4 配置和 HTTP MCP

三枚独立的随机令牌由 App 在首次自部署时生成并写入同一私有配置源（`files/self-deploy/`）。固定运行目录和用户数据由 App 私有持久存储保留；普通重启和同签名覆盖升级复用现有令牌，旧 root 安装已有 `files/connection.json` 时自动走兼容路径不覆写。配置生成在单一写者下完成，配置派生用整组核验与原子发布避免混组。

| 文件或角色 | 内容与使用方 |
| --- | --- |
| `files/self-deploy/config.json` | `127.0.0.1:18880`、Shizuku 后端、固定制品和 `files/self-deploy/state/` 路径、Agent 与 Control token，供设备服务使用。 |
| `files/self-deploy/connection.json` | 服务回环地址和 Control token，供自部署模式 App 同步与 STOP 使用；`external_root` 兼容模式继续读取 `files/connection.json`。 |
| `files/self-deploy/mcp-config.json` | `transport=http`、`127.0.0.1:18882`、服务地址、Agent token、独立的 MCP token 和首版固定 `allowed_origins: []`（天然放行无 `Origin` 本机原生客户端、默认 `403` 拒绝跨源浏览器请求），供手机适配器使用。 |
| 手机 MCP 页面与控制界面 | 首版保持极简：展示 `http://127.0.0.1:18882/mcp` 与默认隐藏、点按查看/复制的 `mcp_token`（不做 token 轮换与 Origin 编辑器）；界面将 Shizuku 授权、双 Go 进程托管与引擎 `can_start` 分层展示，并明确区分「停止操作（STOP 会话）」与「关闭后台（停双进程与前台服务）」。 |

配置、账本、消息文件与令牌保持现有私有边界。日志和发布清单不包含令牌或消息内容。Agent 与 Control token 留在 App 私有托管链。若配置损坏，按具体错误停止准备，保留已有数据供受控恢复。

### 4.5 发布出口

| 交付 | 具体验收 |
| --- | --- |
| 清单核验与手机整组覆盖 | 同一干净源码提交的完整发布清单通过核验，再在目标机验证整组覆盖、手机 MCP、签名一致和 App 私有数据保留。 |
| 无电脑实机闭环 | 断开电脑，从手机安装 APK 开始，完成 Shizuku 授权、打开 App、默认 MCP 接入、主屏和虚拟屏的针对性操作、实时预览及 STOP。区分首次安装和之后的覆盖升级。 |
| 同源 Windows 工具 | 用同一源码提交构建替换 `build/device-mcp.exe` 和 `build/mcp-probe.exe`。核验主机清单，用新文件分别做主机 stdio 的独立进程探针和手机 HTTP MCP 独立探针。 |

主机 stdio 可对接保留的 root/ADB 部署，使用其原有主机私有配置。手机 HTTP 探针使用手机端 MCP token，验证人员可在无电脑验收结束后临时使用验证接入。两项主机探针都按清单比对新制品和工具目录。依赖 Agent 的配置、托管进程及重连由用户处理，验证记录区分磁盘替换、独立进程验证和依赖方切换。

## 5. 算法

1. 用户打开 App，提交一次前台服务托管请求。监督者取得当前运行意图、已选部署方式和本轮标识。
2. 检查签名配套的嵌入制品和配置源。首次初始化各凭据，在 App 私有目录原子发布配套配置。覆盖升级时复用状态目录与用户数据。
3. 依次核验或补启设备服务、手机 MCP。只有本轮实际持有的进程证据与监听验证通过才报告进程就绪。设备可控性来自引擎状态。
4. 前台服务监听精确子进程退出或托管丢失。按角色做有界恢复。在 App 或 Go 中断后，旧会话仅进入既有撤权和恢复路径。
5. 显式关闭后台时封闭本轮监督，取消待启动，触发原会话撤权，再对已核验实例有界停服。无回调的系统停止由本机托管通道关闭或对应实例终止证据兜底。用户后续主动打开 App 时可以开始新的一轮。
6. 发布端从已提交源码构建并核验内外清单。在手机与 Windows 上按 §4.5 取得独立证据。

## 6. 实现方案

### 6.1 接口与文件

| 范围 | 改动 |
| --- | --- |
| `android-control/build.ps1`、`AndroidManifest.xml`、`scripts/build-release.ps1` | 设 `debuggable=false`、仅打 `arm64-v8a`、拆分体积门禁、按 03 结论确认 `zipalign -P 16`，把 Go 产物、固定制品和嵌入清单一起签名。外清单继续覆盖 APK、签名证书 SHA-256 指纹和所有配套产物。 |
| `MainActivity`、`ControlService`、WebView 最小界面 | 打开主入口设 `background_wanted=true` 并合并提交检查。前台服务持有双进程保活管道、实现 `ACTION_SHUTDOWN_BACKGROUND` 与单角色退避监督。界面分层展示 Shizuku/双进程/`can_start`、极简 MCP 展示/复制页，并明确区分「停止操作」与「关闭后台」。复用原控制同步、STOP、通知及预览。 |
| App 私有配置及 `ConnectionConfig` | 维护 `files/runtime-mode.json`、`files/self-deploy/` 与 `files/connection.json`，自动识别自部署与旧外部 root 兼容配置并原子落盘。 |
| `cmd/device-service`、`cmd/device-mcp` 启动接线 | 新增 `--watch-stdin-eof`（仅设备服务与 HTTP MCP 启用，不干扰 stdio）并在 `net.Listen()` 后输出 JSON 就绪回执，跟随 03/04 的实际 IPC 实现有界关闭。设备会话仍由引擎持有。 |
| `scripts/verify-manifest.ps1` 和 Windows 验证入口 | 同组校验 APK 签名证书指纹、APK 内清单、外清单及主机配套制品。复用现有独立 MCP 探针。 |

### 6.2 配置与取值

默认保留手机服务 `18880`、手机 HTTP MCP `18882`，均监听 IPv4 回环。三枚令牌沿用部署脚本的随机强度和角色分工。正式 APK 使用支持目标覆盖方式的签名，版本只来自 `release/versions.json`。启动、监视和停服预算按 03 与实机测量在确认稿中定值。

### 6.3 日志与可观测性

状态以进程角色、托管标识、版本、受控故障码、退出码及耗时表示。私有准备回执走托管通道，沿用 stdio 的协议输出边界。保留 App 既有用户可见 STOP 及回收状态。禁止输出原始 IPC 数据、配置令牌、命令、树、截图或消息内容。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| Go 引擎持有唯一执行权威 | App 监督进程和本地资源。权限、动作、会话和账本仍在引擎管理。 |
| STOP 不等待 | 关闭会话沿独立通路先撤权。进程、网络和清理验证仍在响应链之外。 |
| 固定内核锁、条件化恢复 | 透过原启动锁与账本判断当前归属。托管重启不重新授权旧工作。 |
| 版本与发布清单 | 内置制品、APK、Windows 工具和探针核对同一源码与版本源。 |

### 6.5 契约与文档影响

同步自部署运行说明、权限、HTTP MCP 默认入口、配置所有权和发布验证。公开工具形态继承前置提案确认后的契约。确需变动时通过专题流程确认。正式文档提交前执行独立只读文档审计。

## 7. 预期效果与能力边界

### 7.1 能治什么

目标用户通过一个 APK 和手机上的授权操作安装整组组件。每次打开 App 检查运行状态，后台可有界恢复缺失进程。应用升级和后台恢复复用配对与用户数据。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 手机重启后 Shizuku 还未启动 | 无线调试模式的启动仍由 Shizuku 和手机系统条件决定。 |
| 系统或用户停止整个 App 后进程不能继续服务 | App 托管以当前前台生命周期和用户意图为前提。重新打开 App 触发检查与恢复。 |
| 个别 ROM 限制后台，或安装签名不匹配 | 目标机实测决定支持范围。签名与现有安装的身份不一致时由 Android 拒绝覆盖。 |

### 7.3 成本

APK 增加两份 Go 产物及固定制品。首次启动增加校验与进程准备。常驻由前台服务及存活监视承担，验证需覆盖故障退避和电源管理下的实际运行。

## 8. 验证计划

### 8.1 单元与集成测试

| 用例 | 期望 |
| --- | --- |
| 内外清单、签名与版本配套 | 错字节、哈希、ABI、版本或签名证书指纹的配套包拒绝准备。 |
| 配置生成、兼容识别与半写重启 | 三令牌独立，配置同时来自同一份有效源。失败保留上次有效版本；旧 root 机已有 `files/connection.json` 覆盖升级时自动进入 `external_root` 兼容路径且不覆写旧配对、不启内置 Go；自部署覆盖升级保留状态目录与凭据。 |
| 进程监督、保活与快速收敛 | 打开 App、前台服务重建和并发就绪回调只启动一组。旧监听、错误 token 或旧实例均不能冒充当前进程；保活管道写端关闭触发双 Go 进程优雅退出；退出码 `2`/`3`/`4` 快速报错不死循环重试。 |
| 故障分离 | MCP 退出只补启 MCP。设备服务退出依原状态目录重启。Shizuku 断开只影响设备能力和派发。 |
| 关闭与反向对照 | 关闭后台后 `background_wanted=false`，重复回调及系统 `START_STICKY` 重建均不得重启且立即 `stopSelf()`，下一次用户主动打开可恢复。移去托管代次检查时，旧回调触发重启用例必须失败。 |
| HTTP 认证、目录与既有 ADB 回归 | 校验未认证、Origin 拒绝、`allowed_origins: []` 下无 `Origin` 本机访问、已认证 `initialize/tools/list`、工具目录与版本，并回归受影响的原部署路径。 |

### 8.2 实机/系统级

由主 agent 执行全量测试、发布部署和真实验证。引擎部分按仓库约束集中执行并使用规定超时。

1. 从干净的实现提交构建手机整组产物。用 `scripts/verify-manifest.ps1` 核验清单（含 APK 签名证书指纹），并核对 APK 实际签名、`debuggable=false` 及嵌入条目。Windows 工具使用同一提交，在第 5 步核验落盘产物。
2. 在目标 OnePlus 上确立签名一致的安装/升级夹具。断开电脑，在手机端安装本次包，完成授权并打开 App。验证无需单独点启动即可形成两进程和认证的手机 HTTP MCP。用手机侧测试宿主跑 `initialize`、`tools/list`、`status`，并沿现有设备准入以主屏和虚拟屏做最小闭环。手机本身完成部署，测试宿主用于验收客户端入口。
3. 验证正常退到桌面、划掉最近任务、单独杀 MCP、单独杀 Go 服务、Shizuku 失联、App 进程 `SIGKILL` 异常退出、系统任务管理器停止和系统重启后的重新打开；退到桌面、划掉最近任务与系统强停须分别记录 ColorOS 16「默认电池策略」与「允许后台运行/后台锁定」下的真实表现，区分 ROM 省电强杀与 App 行为。验证会话 STOP、关闭后台和再次主动打开。检查恢复次序、自动拉起次数、旧工作结案与端口归属。
4. 覆盖安装正式包并核对私有配置、令牌、账本、消息和控制偏好。以同签名且有效的旧版本夹具证明跨版本升级。实机记录列明先后签名、版本码和实际安装路径，验收前核验配套制品。
5. 从同一源码提交构建并替换 Windows `device-mcp.exe` 和 `mcp-probe.exe`。用 `scripts/build-host-tools.ps1 -VerifyOnly` 核验落盘产物与完整手机清单，再用新文件跑独立 stdio 进程和手机 HTTP MCP 探针。宿主切换由用户处理。保留最终产物与实际验证入口的对应证据。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md`。记录实现提交、清单和签名核验、实际构建及测试命令、手机与系统环境、无电脑闭环、覆盖升级、异常恢复、Windows 磁盘替换和双探针事实。单元、集成、实机及依赖方切换各自有独立结论。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 开工依赖 | 04–06 的能力已验收，取用 03 的实际 APK 运行证据。 |
| 自动启动 | 用户主动打开 App 时设 `background_wanted=true` 并检查补启动，前台常驻期间对故障进程自动有界拉起。 |
| 手动停止 | STOP 停会话，`ACTION_SHUTDOWN_BACKGROUND` 置 `background_wanted=false`、取消退避并停双进程与前台服务。用户下次主动打开可恢复。 |
| 防孤儿与监听证明 | 独占写端保活管道（`--watch-stdin-eof`，不用线程池 `PR_SET_PDEATHSIG`）+ `net.Listen()` 后就绪回执配合 `/health`/`initialize` 探针。 |
| 兼容与界面做轻 | 首版不做模式切换 UI（按 `files/runtime-mode.json` 与 `files/connection.json` 自动识别兼容旧 root）；MCP 页只做地址与 `mcp_token` 查看/复制（固定 `allowed_origins: []`）。 |
| 安全与架构基线 | `android:debuggable="false"`、仅打 `arm64-v8a`，手机 MCP 默认回环 `18882`。 |
| 配置 | 首次本机生成三枚独立令牌并落盘 `files/self-deploy/`，启动及覆盖升级复用对应配置和状态。 |
| 交付 | 同源完整手机发布包、无电脑实机闭环和 Windows 双入口证据。 |

### 9.2 未决

- **装包载体与退避参数定值。** 实现者在 03 及 04 交接后确认装包载体（R2 `lib/arm64-v8a/*.so` + `zipalign -P 16` 或替代方案）、总 APK 体积上限及最终退避/停服窗口取值，写入 07 正式确认稿。
- **签名密钥决策。** 开工前由用户拍板沿用现有持久化本地 `debug.keystore`（兼容旧 root 机直接 `adb install -r` 覆盖）或启用独立正式 release keystore（遵守硬约束 #13 不卸载清库），并固定 `manifest.json` 证书 SHA-256 指纹校验。
- **版本、手机验收宿主与独立探针。** 发布前以已交付的 04–06 确认共同契约版本和工具目录。实现者固定当前目标机的手机侧验收宿主、同签名跨版本升级夹具和 Windows stdio/手机 HTTP 的验证入口，确保分别取得手机内与主机独立证据。

## 10. 实施顺序

1. 核对 03–06 的运行、IPC、生命周期证据和未决项，确定 APK/内嵌制品、配置及两进程的托管边界。
2. 实现组包、配置源、前台启动入口和进程监督，分别验证自动检查、单进程重启、用户关闭与权限变化。
3. 完成针对性回归和全量验证，合并同步 06 延后的 Shizuku 应用生命周期、受管 shell、强停错误分流与收尾说明，并与 07 正式文档一同通过独立审计，提交实现。
4. 从该实现提交构建手机整组产物，核验 APK 和内外部清单。完成无电脑首装、覆盖升级和手机实机闭环。
5. 从同一实现提交构建替换 Windows 两个工具。核验落盘工具和配套清单后运行主机 stdio 和手机 HTTP MCP 独立探针。记录实际配套产物与依赖方切换事实。
6. 按专题流程归档提案、验证记录和路线图链接。
