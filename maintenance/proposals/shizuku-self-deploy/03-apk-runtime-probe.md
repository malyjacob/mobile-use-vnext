# 提案：验证签名 APK 内的 Go 运行与 Shizuku 通道

状态：提案，未实现。
基线提交：`e7fb865f694003b4fe887be77c2c730d9313799b`（分支 `master`，2026-12-01）。
适用范围：Android 16、ARM64 的无 root 目标机与诊断 APK。
影响范围：独立 APK 探针、当前 Go 制品的打包与启动验证、专题验证记录。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。开工前重新核对 `scripts/build-release.ps1`、`android-control/build.ps1`、设备服务及 MCP 的配置、退出码和 Shizuku API。阶段安排见[专题路线图](README.md)。

## 0. 摘要

用独立签名 APK 验证两条实际路径。一条由普通 App 启动随包交付的两个 Go 进程，使用 App 私有运行目录。另一条由同一探针向 Shizuku 请求授权，以 UID 2000 执行固定能力检查，并用数据流接收截图。探针输出用于决定 04 的 IPC 前置和 07 的打包方案。

## 1. 问题

### 1.1 现象与代价

现行 App 构建、Go 运行制品和安装流程分开。目标机能在 `shell` 目录运行 Go 版本查询，仍须验证普通 App 能否从安装包启动进程、持有运行目录和接收 Shizuku 的结果。直接将这些不确定点并入正式部署会同时引入进程启动、授权、传输和设备业务四类故障。

### 1.2 证据链

- 当前发布把 Android APK、Go 产物和固定制品作为独立输入管理。控制 App 目前启用 `debuggable` 以支持开发部署；`android-control/build.ps1` 采用纯 `javac` + `d8` + `aapt2` + `zipalign` + `apksigner` 构建（无 Gradle），且本机 Android SDK `build-tools/36.0.0` 已具备 `aidl.exe`。`cmd/device-service/config.go:97-108` 的 `loadConfig` 会对 `u2_jar_path` 与 `applist_dex_path` 执行 `os.Stat` 校验，因此探针隔离配置需提供占位文件并设置不可用 `adb.path` 以维持 `can_start=false`。 [build-release.ps1:120](../../../scripts/build-release.ps1#L120) · [android-control/build.ps1:104](../../../android-control/build.ps1#L104) · [AndroidManifest.xml:19](../../../android-control/app/src/main/AndroidManifest.xml#L19) · [device-service/config.go:97](../../../cmd/device-service/config.go#L97)
- `device-service` 在访问账本与设备前取得目录内核锁，配置提供显式运行目录、固定制品路径和回环端口。`device-mcp` 已支持独立的认证回环 HTTP 入口。 [main.go:27](../../../cmd/device-service/main.go#L27) · [lock_linux.go:18](../../../cmd/device-service/lock_linux.go#L18) · [device-service/config.go:15](../../../cmd/device-service/config.go#L15) · [device-mcp/config.go:31](../../../cmd/device-mcp/config.go#L31)
- 对话阶段在目标 OnePlus 上以 ADB shell 实测两个 Go 产物的版本查询、F2FS 基本文件操作和虚拟屏截图。该环境的执行 UID 是 2000，不能作为普通 App UID 或本项目 Shizuku 授权链的验收证据。
- Android 限制从 App 可写私有目录直接执行代码。APK 本机库提取选项提供一个候选安装位置，其是否能启动这两个 Go 程序由本阶段实测；同时 04 阶段需在 Android 16 ColorOS `SELinux=Enforcing` 下裁决 Go ↔ 控制 App 本机认证 IPC 载体（I1 私有目录 `AF_UNIX` 套接字 + `0600` + `SO_PEERCRED` vs I2 回环 HTTP + Bearer），可由本阶段同 UID 探针顺带取证。 [App 可执行文件限制](https://developer.android.com/about/versions/10/behavior-changes-10#app-home-directory-execute-permission) · [APK 本机库提取](https://developer.android.com/guide/topics/manifest/application-element#extractNativeLibs)
- 以 ADB 启动的 Shizuku UserService 可由获授权的 App 绑定并以 UID 2000 运行。现行截图源上限为 24 MiB，Binder 单事务不适合承载整个截图字节数组。 [Shizuku API](https://github.com/RikkaApps/Shizuku-API#user-service) · [Android 截图上限](../../../internal/android/device.go#L581) · [Binder 事务大小限制](https://developer.android.com/reference/android/os/TransactionTooLargeException)

### 1.3 为什么直觉会出错

同一 ELF 在 `/data/local/tmp` 能运行，只证明该执行身份与目录可用。App 私有状态权限和安装目录的执行权限是另外两项事实。Shizuku 已运行、另一 App 的 UserService 能用，以及本探针获得授权，也是三个独立状态。

## 2. 目标与非目标

- 让目标手机上的非调试、独立签名探针 APK（`com.mobileuse.vnext.probe`，`android:debuggable="false"`，仅 `arm64-v8a`）启动实际的 `device-service` 与 `device-mcp`，验证 App UID、目录锁、未认证/已认证 HTTP/MCP 启动证据，并顺带验证 App 私有目录 `AF_UNIX` 套接字（`0600` + `SO_PEERCRED`）在 `SELinux=Enforcing` 下是否放行同 UID 通信。
- 锁定 `dev.rikka.shizuku` `13.1.5`（`api`、`provider`、`aidl`、`shared`，MIT 许可，零 Gradle 纯 SDK 接入），由探针自己获得 Shizuku 授权，验证 UID 2000、已确认退出、权限拒绝或 Binder 失联，以及大于单事务上限的有界数据流。
- 阶段范围限于诊断 APK 和可复现实机证据。设备业务接入、生产包签名配置、安装升级与用户部署闭环分别由 04 和 07 处理。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 复用已知 shell 探针 | 沿用 `/data/local/tmp` 二进制和 ADB 路径 | 快速验证 ARM64、文件系统及设备命令 | 缺少 App 执行域、安装包路径和本探针授权证据 |
| R2 签名 APK 启动随包产物 | 验证安装期提取的本机文件及 App 管理的运行目录，并接 Shizuku | 需构建和安装一个诊断 APK，验证两条链 | 安装器可能未提取候选文件，或 App 无法执行现有 ELF |
| R3 Android 原生库承载 | 用库入口和 JNI 托管 Go 运行组件 | 构建与进程边界改动更大 | 需要重新核对服务退出、信号与生命周期语义 |

先验证 R2。R1 的已知结果作为起点。若 R2 无法成立，记录失败位置和必要证据，在 04 或 07 采用新打包架构前另行确认 R3 的验证范围。

## 4. 判据

| 验证面 | 阶段出口 |
| --- | --- |
| APK 安装 | 产物签名能被系统接受，API 36、仅 `arm64-v8a`，`android:debuggable="false"`，使用独立目录 `android-control/runtime-probe/`、独立探针签名与独立包名 `com.mobileuse.vnext.probe`。按 R2 将两个 Go 产物打入 `lib/arm64-v8a/libdevice_service.so` 与 `lib/arm64-v8a/libdevice_mcp.so`（`android:extractNativeLibs="true"` + `zipalign -P 16 -f 4`），与构建输入哈希一致。 |
| Go 进程 | App 从提取后的 `nativeLibraryDir` 启动两个实际程序，记录可复现的路径类型和 App UID。隔离回环端口（如 `19880`/`19882`）下设备服务 `/health` 正常，`device-mcp -transport http` 认证 `initialize` 正常且未认证返回 `401`。两个进程均可从 App 端单独退出并核验端口关闭。 |
| 私有状态、互斥与同 UID `AF_UNIX` | 运行目录在 App 私有存储中（含 `u2_jar_path`/`applist_dex_path` 占位文件与不可用 `adb.path`）。同一状态目录的第二个设备服务实例以现有锁竞争退出码 3 退出，原实例继续运行。另在 App 私有 `files/` 下验证 `AF_UNIX` 套接字（`0600` + `SO_PEERCRED`）在 Android 16 ColorOS `SELinux=Enforcing` 下对 Java ↔ 同 UID 子进程的放行或拒绝事实，直接为 04 裁决 IPC 载体。 |
| Shizuku 执行 | 接入 `dev.rikka.shizuku:13.1.5`（注册 `ShizukuProvider` `com.mobileuse.vnext.probe.shizuku`），授权后绑定 `ProbeUserService`（`daemon(false)` + 独立 `tag`/`processNameSuffix`）返回 UID 2000 和可判定的退出状态（`0` 与非零）。拒绝授权或解绑/Binder 失联均给出有界失败结果。 |
| 字节传输 | 用 `ParcelFileDescriptor` 管道传输真实截图并在内存验证 PNG 头与长度（不落盘入库）。另外传输固定的 2 MiB 测试字节并核对 SHA-256，覆盖完整读取、超限和提前关闭。 |

服务探针使用隔离的本机配置（失效 `adb.path` + 占位制品路径）与必定失败的设备适配入口，保持普通会话未准入。`/health` 和 `initialize` 仅证明进程启动及协议入口，后续会话与原生执行适配另行验收。

## 5. 算法

1. 按单一版本源从同一源码提交构建两个现行 Go 目标，作为 `lib/arm64-v8a/libdevice_service.so` 与 `lib/arm64-v8a/libdevice_mcp.so` 打包到诊断 APK（`extractNativeLibs="true"`、`zipalign -P 16 -f 4`），再用 `ProcessBuilder` 从提取目录以显式参数启动。记录 ELF、安装路径、启动错误类别或进程身份。
2. App 在私有目录生成临时配置（含占位 `u2_jar_path`/`applist_dex_path` 与不可用 `adb.path`），并以隔离回环端口（如 `19880`/`19882`）启动设备服务和 HTTP MCP。确认 `/health`、未认证 `401`、认证 `initialize`、第二实例锁冲突（退出码 3）与 App 私有 `files/` 下同 UID `AF_UNIX` 套接字（`0600` + `SO_PEERCRED`）的 SELinux 实测结果，再验证 App 托管的停止路径。
3. App 经 `dev.rikka.shizuku:13.1.5` 检查 Shizuku 可用性，用户明确授权后绑定固定的 `ProbeUserService`（`daemon(false)`）。服务只提供 UID 2000、退出状态及测试字节或截图能力。
4. 用 `ParcelFileDescriptor` 管道传输截图及 2 MiB 固定样本。接收端有界读取并用摘要校验，取消、超量、提前结束时关闭句柄并记录分类结果。
5. 退出诊断进程、解绑探针并关闭端口。记录成功和失败条件，以及对 04、07 的含义。

## 6. 实现方案

### 6.1 接口与文件

| 位置 | 改动 |
| --- | --- |
| `android-control/runtime-probe/` | 独立诊断 APK（`com.mobileuse.vnext.probe`）构建入口、最小界面、授权和短时探针。锁定并按固定 SHA-256 校验 `dev.rikka.shizuku:13.1.5`（`api`、`provider`、`aidl`、`shared`，MIT 许可），走现有纯 `javac` + `d8` + `aidl` + `aapt2` 构建（无 Gradle），并含私有 `AF_UNIX` 套接字 SELinux 探测。 |
| `cmd/device-service` 与 `cmd/device-mcp` | 以当前源码构建真实目标，打入 `lib/arm64-v8a/*.so`，通过既有显式配置入口启动（含占位制品与失效 `adb.path`）。 |
| 诊断进程通信 | 用隔离回环端口验证设备服务和 HTTP MCP，另测同 UID `AF_UNIX` 套接字；Shizuku Binder 传递控制结果，截图与 2 MiB 样本走 `ParcelFileDescriptor` 管道。 |

### 6.2 配置与取值

使用目标 API 36、仅 `arm64-v8a` 和当前源码的版本源。采用独立探针签名、包名 `com.mobileuse.vnext.probe`、私有运行目录与隔离回环端口（如 `19880`/`19882`）随探针构建记录。各身份凭据现场生成，端口冲突按探针错误单独记录。

### 6.3 日志与可观测性

只记录版本、UID、退出码、允许的错误类别、完成状态、长度和合成样本的校验结果。真实截图只在验证时做内存检查，截图、令牌、原始异常和设备内容不入库。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 固定目录内核锁先于账本和设备接触 | 使用现行服务入口与同目录竞争验证。 |
| 引擎持有唯一执行权威 | 诊断环境保持会话关闭。UserService 探针只执行固定验证，使用独立包名和临时配置。 |
| 发布核验与留痕 | 探针记录源码提交、制品哈希和签名核验，正式发布由 07 负责。 |

### 6.5 契约与文档影响

交付为诊断代码与专题验证记录。公开 HTTP/MCP、版本源和正式部署说明维持基线。

## 7. 预期效果与能力边界

### 7.1 能治什么

可以依据可复现结果锁定 Go 包装与启动方式，并确定 Shizuku 身份、数据流边界和失败信号。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 正式包内的虚拟屏、预览或 STOP 还不能验收 | 探针用隔离配置，相关实现由 04–06 处理。 |
| 其他 ROM 的行为不同 | 诊断基线是当前 OnePlus 的 Android 16、ARM64 和已启动的无线调试版 Shizuku。 |
| 账本内容恢复及掉电一致性 | 本阶段只核私有存储、启动和真实目录锁。 |

### 7.3 成本

一份临时诊断 APK 与两条短实机验证链。耗时集中在构建、一次安装授权和进程启停。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 探针数据流边界 | 固定样本完整读取时摘要一致。超限、提前关闭和缺少退出证明各有独立结果。 |
| 反向对照 | 让夹具返回一次提前结束的数据流，移除完整性判断后应使拒绝断言失败。 |

### 8.2 实机/系统级

在目标 OnePlus 安装并从屏幕启动探针。核对 APK 条目（`zipalign -P 16`、`extractNativeLibs="true"`、`debuggable=false`）、实际解压的 `nativeLibraryDir` 路径、App UID、设备服务 `/health` 与 HTTP MCP 认证/未认证 `401` 证据、目录锁冲突（退出码 3）、同 UID 私有目录 `AF_UNIX` 套接字的 SELinux 放行/拒绝结果，以及两个进程的退出与端口关闭。用授权允许、拒绝和解绑/连接中断覆盖固定 `ProbeUserService` 实验。所有正式部署之外的诊断资源都按探针的退出流程回收。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/03-apk-runtime-probe.md`。记录提交、设备与 ROM、构建及验证命令、ELF 和安装结果、两个 Go 进程的信号与退出事实、`AF_UNIX` SELinux 实测结论、Shizuku 授权与数据流结果。把对话阶段的 shell 实测和此次 App 身份证据分开。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖 | 无，可与 01、02 并行。04 和 07 引用本阶段验证结果。 |
| 验收设备 | 当前无 root OnePlus，Android 16、ARM64。 |
| 制品与接入基线 | 独立签名诊断 APK（`com.mobileuse.vnext.probe`）；锁定 `dev.rikka.shizuku:13.1.5`（MIT，零 Gradle 纯 SDK 接入，供 04/05/07 复用），并顺带验证同 UID `AF_UNIX` 套接字 SELinux 边界。 |

### 9.2 未决

实施者在探针构建时固定 `dev.rikka.shizuku:13.1.5` 依赖的本地存放与 SHA-256 核验脚本。R2（`lib/arm64-v8a/*.so` + `extractNativeLibs="true"`）在 Android 16 ColorOS 16 `user`+`Enforcing` 下是否成立由实际安装和启动结果裁决（若 R2 失败，列出证据由用户确认是否进入 R3 或调整范围）；同 UID `AF_UNIX` 实测结果直接用于拍板 04 的本机 IPC 载体（I1 vs I2）。

## 10. 实施顺序

1. 构建非调试的签名探针，核验包与两个 Go 产物。
2. 在目标机验证 App 身份下的 Go 进程、私有状态与锁竞争。
3. 验证 Shizuku 授权、身份、故障信号和有界数据流。
4. 清理诊断资源并记录可复现证据，归档后交接 04 与 07。
