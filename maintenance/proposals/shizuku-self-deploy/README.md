# Shizuku 无 root 自部署施工路线图

路线图基线提交为 `e7fb865f694003b4fe887be77c2c730d9313799b`。各阶段提案以各自起草时的提交为基线，引用的实现和前置验证随代码进展重新核对。

## 交付目标

首版以 Android 16、ARM64 和已接入的无 root OnePlus PKR110 为实机验收基线。用户在手机上安装并打开控制 APK，App 自动检查并按需启动设备服务和手机 HTTP MCP。启动并授权 Shizuku、启用停止通知和确认显示模式后，由引擎判断会话准入。交付包括主屏、虚拟屏、实时预览、应用生命周期和普通受管 shell。IME 隐藏可用时保留，目标 ROM 拒绝设置时采用系统默认键盘行为。无 root 后端对 `shell(root=true)` 返回 `root_unavailable`。

控制 App 托管进程与配对配置，提供停止通知和预览。Shizuku UserService 执行需要 Android shell 权限的操作。会话、租约、O/P、派发授权和收尾归属仍由 Go 引擎管理。正式交付采用 Shizuku 无 root 单 APK。Go 的 ADB 后端和手机 ADB 回环用于研发验证。

## 目标测试机环境

### 2026-12-01 只读快照

本节记录当前连接的一加无 root 样机。通过 ADB 按 `model:PKR110` 选中唯一在线目标，读取系统属性、运行身份、包状态和显示摘要。

| 项目 | 读取结果 |
| --- | --- |
| 机型 | 一加 Ace 5 Pro（`OnePlus PKR110`），设备代号 `OP60EBL1` |
| 处理器与内存 | Qualcomm `SM8750`，板级代号 `sun`，CPU 0–7 在线，ABI `arm64-v8a`，内核报告内存 `15108 MiB`，内存页 `4096` 字节 |
| 系统与内核 | Android 16（API 36），ColorOS 属性 `V16.1.0`，系统构建 `PKR110_16.0.10.500(CN01)`，安全补丁 `2026-08-01`，内核 `6.6.118` |
| 调试与隔离 | 系统构建类型 `user`，`ro.debuggable=0`，SELinux `Enforcing`。当前 Android 用户为 `0`。ADB shell 为 UID `2000`、SELinux 域 `u:r:shell:s0`，有效 Linux capabilities 为零，shell 的 `PATH` 中未找到 `su`。USB 调试和无线调试的设置均为开启 |
| 存储与可用命令 | `/data/local/tmp` 为 F2FS。shell 的 `PATH` 中有 `app_process`、`am`、`cmd`、`dumpsys`、`screencap`、`input`、`toybox`、`setsid`、`nohup`，无系统 `adb` |
| 物理屏与显示状态 | 分辨率 `1264×2780`，密度 `560 dpi`，未设 `wm` 覆盖值。SurfaceFlinger 当时列出两个显示条目，包含主屏，均未匹配 `MobileUseAgent`。阶段 05 应按当次显示归属绑定截图、输入与释放 |
| Shizuku | 版本 `13.6.0.r1086.2650830c`。`shizuku_server` 以 UID `2000` 运行，SELinux 域为 `u:r:shell:s0`，当时也观察到一个 UID `2000` 的 UserService |
| 本项目控制 App | 当前用户下未安装 `com.mobileuse.vnext`。本项目的 Shizuku 授权、App UID 启动与私有目录仍需现场验证 |
| 研发 ADB 回环 | `/data/local/tmp/mobile-use-adb-loopback/adb` 可执行，版本 `37.0.0p1-android-tools`（ADB `1.0.41`）。当时回环端口 `15037` 正在监听，TLS 配对及传输情况见下方历史探针。此夹具只服务于研发验证 |

包管理器中实际观察到 `com.android.shell` 持有以下权限。第 04–06 阶段仍须在本项目建立的 Shizuku 连接中，按相应场景核对权限和实际调用结果。

| 相关功能 | 观察到的权限 |
| --- | --- |
| 可信显示、截图和系统诊断 | `ADD_TRUSTED_DISPLAY`、`INTERNAL_SYSTEM_WINDOW`、`CAPTURE_VIDEO_OUTPUT`、`DUMP` |
| 输入和应用生命周期 | `INJECT_EVENTS`、`MANAGE_ACTIVITY_TASKS`、`SET_ACTIVITY_WATCHER`、`FORCE_STOP_PACKAGES` |
| 包和运行时权限管理 | `INSTALL_PACKAGES`、`GRANT_RUNTIME_PERMISSIONS` |

本次抽查中，shell 可读一个系统应用样本的 `/proc/<pid>/stat`。普通三方夹具的进程身份、强停判据、任务归属及受管 shell 收尾见 [06 验证记录](../../verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)。

开工时先在 `adb devices -l` 中按 `model:PKR110` 选定目标，多机连接时显式选择设备。在本机核对 `getprop ro.build.version.sdk`、`id -u`、`id -Z`、`getenforce` 及 `pm path --user 0 com.mobileuse.vnext`。Shizuku 运行状态、项目 App 授权、调试连接和显示列表以当次读取为准。入库记录仅保留与验证相关的环境摘要和结果。

### 同一台样机的历史探针

| 验证路径 | 当时的实际结果 | 后续验收 |
| --- | --- | --- |
| 两个 Go 二进制与存储 | `device-service` 和 `device-mcp` 的 `0.44.0` 源码构建产物，以 UID `2000` 在 chroot 外的临时目录完成版本查询。独立 F2FS 探针确认了 `flock` 冲突、临时文件同步、原子重命名和父目录同步 | [03 APK 探针](../implemented/shizuku-self-deploy/03-apk-runtime-probe.md)验证普通 App UID 下的原生启动、私有目录和本项目 Shizuku 数据流。[07 验证记录](../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)记录正式进程托管、重启、账本恢复及手机 HTTP MCP |
| 可信虚拟屏、截图与 IME | 独立 ADB shell 探针以 UID `2000` 使用项目的显示标志创建 `MobileUseAgent`，找到逻辑显示与 SurfaceFlinger 条目，取得 `600×900` PNG，IME 策略读回经历 `1 → 2 → 1`，精确释放后两处显示条目均消失。定向输入命令退出码为 `0`，当时未装输入夹具，目标 App 是否收到输入仍未确认 | [05 虚拟屏与预览](../implemented/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)验证经项目 Shizuku 绑定的定向输入、App 实时预览、IME 降级及异常收尾 |
| 研发 ADB 回环 | 使用手机侧 ADB 客户端及独立密钥完成无线 TLS 配对。`get-state` 为 `device`，嵌套 shell 为 UID `2000`。`exec-out`、退出码传递、`push`/`pull` 均通过。诊断 ADB 服务重启后可用原配对重连。该构建缺少 mDNS 自动发现，连接端口可能变化 | [04 设备后端](../implemented/shizuku-self-deploy/04-shizuku-device-backend.md)另行验证项目 Shizuku 通道的主屏闭环。[07 验证记录](../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)记录手机本机 HTTP MCP 接入及断开电脑的验证缺口 |

## 提案拆分与阶段出口

| 阶段与文件名 | 依赖 | 阶段出口 |
| --- | --- | --- |
| 01 · [01-command-execution-boundary.md](../implemented/shizuku-self-deploy/01-command-execution-boundary.md) | 无 | 在现有 ADB 后端收拢输入和强停共用的短命令路径。证明派发前取消、远端确认退出和派发后断连三种情况仍得到原有回执，派发次数与重试规则保持一致。 |
| 02 · [02-uiautomator-artifact-and-lifecycle.md](../implemented/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md) | 01 | 在现有 ADB 后端隔离固定制品的校验和传输，以及 uiautomator 的启动、就绪、退出和停止。验证重复准备只保有一个实例，准备结束后可调用 RPC，停止后可核验进程退出。 |
| 03 · [03-apk-runtime-probe.md](../implemented/shizuku-self-deploy/03-apk-runtime-probe.md) | 无，可与 01、02 并行 | 用最小签名 APK 验证两个 Go 进程能以 App 身份运行并使用私有状态目录，验证本项目 App 自己获授权后能经 UserService 执行 UID 2000 命令，并通过数据流返回截图字节。探针结果用于确定 04 的通信接口与 07 的打包方式。 |
| 04 · [04-shizuku-device-backend.md](../implemented/shizuku-self-deploy/04-shizuku-device-backend.md) | 01、02、03 | 接入 Shizuku 设备后端，跑通主屏会话、固定 uiautomator、观察、截图、点击和文本。验证连接丢失时的派发回执、STOP 优先撤权和主屏收尾。 |
| 05 · [05-shizuku-virtual-display-and-preview.md](../implemented/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md) | 04 | 接通显示助手、App 的 `Surface`、显示代次和释放凭据，复用现有实时预览。验证正常关闭、STOP 后迟到创建、助手死亡，以及隐藏 IME 和采用系统默认 IME 策略两种路径。 |
| 06 · [06-app-lifecycle-and-managed-shell.md](../implemented/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md) | 04，虚拟屏实机验收依赖 05 | 验证应用启动、任务迁移和关闭、强停及其归属和播放保护。覆盖普通受管 shell 的执行、超时与清理，以及显式 root 请求被拒绝。 |
| 07 · [07-single-apk-deployment-and-release.md](../implemented/shizuku-self-deploy/07-single-apk-deployment-and-release.md) | 04、05、06 | 正式签名单 APK 已覆盖安装。Windows 远程探针及手机 Agent 本机接入通过，停服、恢复和无电脑场景的验证边界见记录。 |

阶段 01 已实现（提交 `ffd0095`），验证与证据边界见
[01 验证记录](../../verification/shizuku-self-deploy/01-command-execution-boundary.md)，交接入口见该提案 §5 与 §11。

阶段 02 已实现（提交 `9faa59c`），验证与证据边界见
[02 验证记录](../../verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)，交接入口见该提案 §5 与 §11。

阶段 03 已实现（提交 `1d06abf`），验证与证据边界见
[03 验证记录](../../verification/shizuku-self-deploy/03-apk-runtime-probe.md)，交接入口见该提案 §5 与 §11。

阶段 04 主屏闭环、通知 STOP 与项目解绑撤权已验证（实现提交 `6be3970`，失联修复提交 `a138322`），详见
[04 验证记录](../../verification/shizuku-self-deploy/04-shizuku-device-backend.md)。

阶段 05 虚拟屏闭环、实时预览、定向输入、用户 STOP 与丢屏撤权已验证（实现提交 `b2f4749`），详见
[05 验证记录](../../verification/shizuku-self-deploy/05-shizuku-virtual-display-and-preview.md)。
派发三态计数、IME 故障注入、启动窗口丢屏与同拍 STOP 等实机未执行项、夹具证据与证据边界见该记录。

阶段 06 已在 OnePlus 验证主屏与虚拟屏应用生命周期、播放保护和多进程强停、会话任务清理，以及受管 shell 的退出、超时、通知 STOP 和断连收尾。续验修复退休 shell 断连续接与强停前置读错分流。定向测试与个别偶发现象见 [06 验证记录](../../verification/shizuku-self-deploy/06-app-lifecycle-and-managed-shell.md)。

阶段 07 已交付 `0.45.0`（契约 37）的正式签名单 APK 和同源 Windows 远程探针（实现提交 `fc9f010`）。OnePlus 同签名覆盖安装、Windows 双端口探针、断开电脑后的 Termux 主屏与虚拟屏闭环、Shizuku 再授权及 ColorOS 两档电池策略均已实测，证据边界见 [07 验证记录](../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)。正式文档同步及审计按 07 定稿留给独立提案。

## 施工顺序

1. 第一批处理 01–03。01 和 02 在现有 ADB 后端验证行为，03 独立验证目标机上的 APK 启动与 Shizuku 通道。03 的结果须记录可复现的接口与打包条件，再据此收敛 04。
2. 01、02、03 通过后准备 04。04 的主屏闭环通过后，05 和 06 可按各自的开工流程推进。06 的虚拟屏实机验收在 05 通过后执行。
3. 04、05、06 的交付与验证记录齐备后实施 07。按清单核验手机单 APK 覆盖部署和最小实机闭环。Windows 用同一源码提交构建替换 `mcp-probe.exe`，经双端口转发独立验证手机 HTTP MCP。手机本机直连的结果单独记录。

## 提案审阅

依用户确认，本次 01–07 草案入库由主 agent 自检，核对范围、跨阶段依赖、验收出口和引用。各阶段的开工审阅按下文执行。

## 单份提案的实施流程

本节规定各阶段的开工、实施与交接。每份提案独立验收和归档，实现、审计、提交和发布仍执行仓库约束。

### 开工前讨论、修订与审阅

每个阶段都执行以下步骤。阶段开工审阅以当时的代码、前置成果和修订稿为依据。**本阶段的实施授权以审阅收敛后用户确认的版本为准。**

1. **核对当前基线和前置交付。** 读取本阶段提案、直接前置阶段的实现提交、归档提案和验证记录。确认当前基线实际包含需要的实现，以及已通过的验收项与本阶段依赖相符。列出部分实现、变更后的接口和仍缺证据的项目。区分编码前置与实机验收前置，例如 06 的编码前置是 04，而虚拟屏实机验收还需 05。无依赖的阶段也要复核当前代码基线。
2. **依据实际情况与用户讨论。** 带上前置结果、当前限制和需要取舍的选项，讨论本阶段的实现细节、范围、失败处理和验收。讨论阶段保留对话记录。先就本阶段方向和关键判据取得明确共识。
3. **按共识修订本阶段提案。** 更新基线、依赖证据、具体接口、实施顺序与验收条件，将已确认决定写入 §9。因前置缺口而仍待验证的事项写明责任人与关闭时点。影响后续阶段时同步说明相关依赖。
4. **送独立审阅并确认开工。** 将当前修订稿交独立、只读的 subagent，核对前置实现、证据、方案和验收。主 agent 记录对意见的取舍，重大修订交审阅者复检。审阅中若要改变用户已确认的判据、契约或时序，回到讨论再修订。结论收敛后，将修订稿和审阅结论呈交用户。用户明确确认本阶段后开始实现。

### 实现、验证与交接

1. **按本阶段提案实施。** 复核入口、调用链和失败分支，再按提案的判据与实施顺序推进。后续阶段需要的接口可按当前提案交付，后续行为由对应提案负责。发现前置接口、时序、契约或验收判据需要改变时，标明影响到的阶段，按仓库流程修订受影响的提案。仅核对通过的验收项可供下游引用。
2. **验证本阶段实际改动。** 按提案执行单元、集成和指定实机验证，适用时覆盖反向对照。01–06 可以按各自提案做探针和阶段实机闭环，07 负责核验清单后的整组发布。全量测试、实机部署和验证由主 agent 执行。受阻的验收项记录实际结果及影响，依赖该项的下阶段验收随之等待。
3. **同步正式文档并提交实现。** 将已具备的行为同步到受影响的正式文档。涉及 `docs/` 时，提交前完成独立只读文档审计，该审计与提案送审分别执行。实现提交落盘前，提案保持 `提案，未实现`。
4. **归档并留下交接证据。** 实现提交落盘后，再移入 `maintenance/proposals/implemented/shizuku-self-deploy/`，保留原文件名，重写并核对相对链接。补写实现提交、§11 和与提案同名的验证记录，更新本页的提案与验证链接，另作归档提交。按工程流程标明部分实现的缺口，便于下游准确引用已经通过的项目。

阶段记录统一写入[专题验证目录](../../verification/shizuku-self-deploy/)。每份记录列出实现提交、依赖提交或验证链接、设备与环境、实际命令、结果和证据边界。单元、集成和实机验证分开记录。供下一阶段交接时，明确哪项接口或能力已经验收，以及该结论适用的环境。

参考[提案模板](../template.md)、[工程流程](../../process.md)与[仓库约束](../../../AGENTS.md)。
