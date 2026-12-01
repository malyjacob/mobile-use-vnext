# 提案：验证签名 APK 内的 Go 运行与 Shizuku 通道

状态：已实现（实现提交 `1d06abf`，2026-12-01）。
实现与验证记录：[03-apk-runtime-probe.md](../../../verification/shizuku-self-deploy/03-apk-runtime-probe.md)。
提案修订提交：`9841acd`。
讨论确认（2026-12-01）：结果回传采用“屏幕摘要 + App 内只读回环结果页”；安装与 Shizuku 授权弹窗由实现 agent 经 `adb exec-out screencap` 与 `adb shell input tap` 确认，识别失败即停并转人工；App 私有 `AF_UNIX` 的同 UID 对端使用独立只读 Go 探针；验证后停进程、解绑、删临时运行目录，卸载探针 APK 由主机执行；若 R2 被拒即停下、保留证据并汇报。
基线提交：`a03026d`（分支 `master`，2026-12-01）。
适用范围：Android 16、ARM64 的无 root 目标机与诊断 APK。
影响范围：独立 APK 探针、当前 Go 制品的打包与启动验证、专题验证记录。
契约（`/api/*` 字段与 `contract_version`）：不改变。

本文定位以基线为准。开工前重新核对 `scripts/build-release.ps1`、`android-control/build.ps1`、设备服务及 MCP 的配置、退出码和 Shizuku API。阶段安排见[专题路线图](../../shizuku-self-deploy/README.md)。

**开工复核（2026-12-01，`HEAD` = `a03026d`，提交树干净；`docs/`、`release/versions.json` 本轮均不改）。**

- **前置交付**：01 已实现并归档（`ffd0095`，[01 验证记录](../../../verification/shizuku-self-deploy/01-command-execution-boundary.md)），02 已实现并归档（`9faa59c`，[02 验证记录](../../../verification/shizuku-self-deploy/02-uiautomator-artifact-and-lifecycle.md)）。本阶段无编码前置；两者只改 `internal/android` 与其测试（`cmd/` 未改），未改本文用到的配置字段、退出码、`/health` 和 MCP HTTP 入口语义。
- **基线复核（当前行号）**：`cmd/device-service/main.go:27`（入口 `run`）、`:46`（进程锁失败返回 3）、`:105`（HTTP 服务）、`:144-172`（后台准备重试循环，失败每 5 秒重试）；`cmd/device-service/config.go:18-39`（配置字段）、`:70`（`adb.serial` 必填）、`:85-90`（agent/control 令牌必须不同）、`:97-108`（`u2_jar_path` 与 `applist_dex_path` 必须存在）、`:112`（运行目录 `0700`）；`cmd/device-service/lock_linux.go:18-31`（`LOCK_EX|LOCK_NB`）；`internal/httpapi/server.go:24`（契约头名）、`:104-114`（`GET /health` 返回 `status`/`contract_version`/`service_instance_id`/`release_version`）、`:120-139`（普通路由 Bearer、契约头与可选 P，缺失或不匹配返回 409）；`internal/mcp/http.go:34-48`（未认证 401 + `WWW-Authenticate: Bearer`）；`internal/mcp/server.go:58-64`（`serverInfo.name = mobile-use-vnext`、`SupportedProtocolVersions` 仅 `2026-07-28`）；`cmd/device-mcp/main.go:64-74`（`-transport http` 只补监听地址）、`cmd/device-mcp/config.go:89-91`（MCP 令牌必须不同于 agent 令牌）；`internal/android/device.go:617-619`（`maxScreenshotBytes = 24 << 20`，原 §1.2 引用的 `:581` 已前移）；`scripts/build-release.ps1:120`（调用 `scripts/build.ps1`）；`scripts/build.ps1:43-62`（`GOEXPERIMENT=jsonv2`、`CGO_ENABLED=0`、`linux/arm64`、`-ldflags` 注入发行号）；`android-control/build.ps1:104/149/157/170/181`（aapt2 → javac → d8 → zipalign → apksigner）；`android-control/app/src/main/AndroidManifest.xml:19`（控制 App 当前 `debuggable="true"`，探针必须为 `false`）。
- **工具链实测**：JDK 17；`platforms/android-37.0/android.jar` 与同目录 `framework.aidl`；build-tools 36.0.0 的 `aapt2`/`d8`/`zipalign`（支持 `-P <pagesize_kb>`）/`apksigner`/`aidl`。实测 `aidl.exe -I <aidl 根> -I platforms/android-37.0` 能编译引用 `android.os.ParcelFileDescriptor` 的接口；`void destroy() = 16777114;` 生成 `TRANSACTION_destroy = FIRST_CALL_TRANSACTION + 16777114 = 16777115`，与 Shizuku 服务端的保留事务号一致。Go 1.27.1 交叉构建 `cmd/device-service` 与 `cmd/device-mcp` 成功（本次只证明可构建，制品哈希在探针构建时记录）。
- **目标机只读快照**：无 root `OnePlus PKR110`，API 36，构建类型 `user`，`Enforcing`，`1264×2780`，屏幕亮且无锁屏；ADB shell 为 UID `2000`、`u:r:shell:s0`。Shizuku `13.6.0.r1086.2650830c` 以 ADB 模式运行（`shizuku_server` UID `2000`），另有他方 UserService 在运行；`com.mobileuse.vnext` 与本探针均未安装。抽查已装 Shizuku 的 `lib/arm64/*.so` 为 `-rwxr-xr-x`、标签 `apk_data_file`，这是 R2 的先验，不是本项目的验收结论。
- **依赖取证**：`dev.rikka.shizuku:13.1.5` 的 `api`/`provider`/`aidl`/`shared` 四个 AAR 已取得（**尚未入库**，实施时入 `third_party/shizuku-api/13.1.5/` 并由构建脚本逐个复核哈希）。`aidl` 制品解包后为预编译接口类（`moe.shizuku.server.IShizukuService` 等），Shizuku 侧接口不需要再生成；本探针自身的 `IProbeUserService` 仍需 `aidl.exe`。四个 AAR 的清单与 POM 都**不参与**本次纯 `aapt2` 构建：`provider` 清单只带 `moe.shizuku.manager.permission.API_V23` 与 `moe.shizuku.client.V3_SUPPORT`，且不含 `<provider>`；POM 还声明 `androidx.annotation:annotation:1.3.0`（runtime）。因此 `<provider>`、`uses-permission`、`meta-data` 三处必须自写（authority 写死，不用 Gradle 占位符），注解 jar 一并固定。
- **当次范围（用户 2026-12-01 确认）**：只做定向测试，不执行全量 `go test ./...`；实机按 §8.2 执行。四项取舍与收尾口径见 §9.1。

**审阅处置（2026-12-01，首轮独立只读审阅 19 项）**：采纳 18 项并改写对应段落。关键处置：

| 审阅发现 | 处置 |
| --- | --- |
| aapt2 不做 AAR 清单合并、`${applicationId}` 不被替换 | 采纳。清单自写 `provider`（authority 写死）、`API_V23` 权限与 `V3_SUPPORT` 元数据；§1.2/§6.1 改述。 |
| legacy `initialize` 协商回 `2025-11-25`、Streamable 强制双 `Accept` | 采纳。已对 go-sdk `shared.go:76-99`、`streamable.go:389-396` 复核；§4/§8.2 写入请求形态与期望值。 |
| 管道时序可能死锁、`-P 16` 只对未压缩 `.so` 生效、缺完成证明 | 采纳。§5/§6.1 补并发读、双端关写端、有界超时与 `STORED` 条目要求；AIDL 返回写入字节数与摘要作为完成证明。 |
| `go/unixprobe` 仅 `linux` 构建标签会让 Windows 的 `go build ./...` 失败 | 采纳。补 `!linux` 桩（同 `lock_linux.go`/`lock_other.go` 模式）。 |
| App 不能自卸载、拒绝授权样本不可复现 | 采纳。卸载改由主机执行；拒绝样本改为“安装后首轮拒绝、第二轮允许”的两次运行。 |
| 结果页用 `key=value` 行、`probe.done` 顶层标志 | 部分采纳：保留扁平 JSON（主机用 `ConvertFrom-Json` 读取，键序固定），增加 `probe.done` 与 `run`。 |
| `unbind.process_gone` 由 App 核对 | 不采纳字段：UserService 属 UID 2000，App 无法读其 `/proc`；改由主机 `ps` 单独核对，见 §4/§8.2。 |

**复检（第二轮，9 项，全部采纳）**：两轮之间的资源边界（每轮自包含，§5/§8.2/§10）；`MCP-Protocol-Version` 不上头（§4/§6.2）；mode 读取上限（§4/§6.1）；`Process.pid()` 不在 API 36 公开面（改为 `device-service.lock` 取 pid + `destroy()`，§4/§9.1）；`monkey` 实机存在（§8.2）；annotation 取自 Google Maven（§6.1）；`javac --release 8` 措辞与 §8.2 补 `apksigner verify`（§7.2/§8.2）；`ps -A -o USER,PID,ARGS`（§8.2）；安装无弹窗与授权未弹窗分开（§8.2）。作者另以宿主侧小实验预证 STORED + `zipalign -P 16`：未对齐报 `BAD`，对齐后条目落在 16384 且 `-c` 通过。

**收口复检（第三轮，1 major + 3 minor，全部采纳）**：定死 `19884` 生命周期——结果页随 App 进程存活、轮间由主机 `am force-stop` 重置，每轮开始只检查 `19880`/`19882`；`port_in_use` 时写失败态 `probe.done`；设备服务读不到锁内 pid 时退回 `Process.destroy()` 并记实际机制；轮次计数移出每轮删除的 `probe-run/`，放 `<files>/probe-run.json`。

## 0. 摘要

用独立签名 APK 验证两条实际路径。一条由普通 App 启动随包交付的 Go 进程，使用 App 私有运行目录，并核验设备服务监听、MCP HTTP 认证边界、目录锁竞争和 App 私有 `AF_UNIX`（`0600` + `SO_PEERCRED`）。另一条由同一探针向 Shizuku 请求授权，以 UID 2000 执行固定命令并用 `ParcelFileDescriptor` 管道接收截图与固定字节样本。探针把分阶段结果同时显示在屏幕和 App 内只读回环结果页；结果决定 04 的本机 IPC 载体与 07 的打包方式。

## 1. 问题

### 1.1 现象与代价

现行 App 构建、Go 运行制品和安装流程分开。目标机能在 `shell` 目录运行 Go 版本查询，仍须验证普通 App 能否从安装包启动进程、持有运行目录和接收 Shizuku 的结果。直接将这些不确定点并入正式部署会同时引入进程启动、授权、传输和设备业务四类故障。

### 1.2 证据链

- 当前发布把 Android APK、Go 产物和固定制品作为独立输入管理。控制 App 目前启用 `debuggable` 以支持开发部署；`android-control/build.ps1` 采用纯 `javac` + `d8` + `aapt2` + `zipalign` + `apksigner` 构建（无 Gradle），因此 **AAR 清单与 POM 都不会被合并**。`cmd/device-service/config.go:97-108` 的 `loadConfig` 对 `u2_jar_path` 与 `applist_dex_path` 执行 `os.Stat`，`:70` 又要求非空 `adb.serial`，`:85-90` 要求 agent 与 control 令牌不同；探针隔离配置因此需要占位制品文件、一个不可用的 `adb.path` 和一个占位串号。 [build-release.ps1:120](../../../../scripts/build-release.ps1#L120) · [android-control/build.ps1:104](../../../../android-control/build.ps1#L104) · [AndroidManifest.xml:19](../../../../android-control/app/src/main/AndroidManifest.xml#L19) · [device-service/config.go:70](../../../../cmd/device-service/config.go#L70) · [device-service/config.go:85](../../../../cmd/device-service/config.go#L85) · [device-service/config.go:97](../../../../cmd/device-service/config.go#L97)
- `device-service` 在访问账本与设备前取得固定运行目录内核锁，配置提供显式运行目录、固定制品路径和回环端口；准备阶段是后台重试循环，失效 `adb.path` 会让它每 5 秒写一次失败事件，因此子进程必须把 stdout/stderr 落文件而非留管道。`device-mcp` 已支持独立的认证回环 HTTP 入口，未认证请求由 `internal/mcp/http.go:34-48` 直接 401。 [main.go:27](../../../../cmd/device-service/main.go#L27) · [main.go:144](../../../../cmd/device-service/main.go#L144) · [lock_linux.go:18](../../../../cmd/device-service/lock_linux.go#L18) · [device-service/config.go:18](../../../../cmd/device-service/config.go#L18) · [device-mcp/config.go:31](../../../../cmd/device-mcp/config.go#L31) · [http.go:34](../../../../internal/mcp/http.go#L34)
- 对话阶段在目标 OnePlus 上以 ADB shell 实测两个 Go 产物的版本查询、F2FS 基本文件操作和虚拟屏截图。该环境的执行 UID 是 2000，不能作为普通 App UID 或本项目 Shizuku 授权链的验收证据。
- Android 限制从 App 可写私有目录直接执行代码。APK 本机库提取选项提供一个候选安装位置，其是否能启动这两个 Go 程序由本阶段实测；同时 04 阶段需在 Android 16 ColorOS `SELinux=Enforcing` 下裁决 Go ↔ 控制 App 本机认证 IPC 载体（I1 私有目录 `AF_UNIX` 套接字 + `0600` + `SO_PEERCRED` vs I2 回环 HTTP + Bearer），可由本阶段同 UID 探针顺带取证。目标机上已装 Shizuku 的 `lib/arm64` 条目为 `0755`/`apk_data_file`，只说明该安装器会提取本机库，不说明本项目签名包能执行。 [App 可执行文件限制](https://developer.android.com/about/versions/10/behavior-changes-10#app-home-directory-execute-permission) · [APK 本机库提取](https://developer.android.com/guide/topics/manifest/application-element#extractNativeLibs)
- 以 ADB 启动的 Shizuku UserService 可由获授权 App 绑定并以 UID 2000 运行。官方示例中 UserService 必须实现 `IBinder`（通常 `extends IYourInterface.Stub`），保留销毁事务在 AIDL 中写 `void destroy() = 16777114;`，服务端按 `16777115` 调用；v13 起服务类还可带 `Context` 构造，`UserServiceArgs` 需要 `ComponentName` 与 `tag`/`version`/`processNameSuffix`。现行截图源上限为 24 MiB，Binder 单事务不适合承载整个截图字节数组，因此字节走 `ParcelFileDescriptor` 管道。 [Shizuku API](https://github.com/RikkaApps/Shizuku-API#user-service) · [截图上限](../../../../internal/android/device.go#L619) · [Binder 事务大小限制](https://developer.android.com/reference/android/os/TransactionTooLargeException)
- MCP Streamable 入口不校验路径，但要求 `Content-Type: application/json` 和同时含 `application/json`、`text/event-stream` 的 `Accept`；项目把服务器版本收窄为仅 `2026-07-28`，legacy `initialize` 按 SDK 规则协商回 `2025-11-25`，服务端名固定为 `mobile-use-vnext`。 [http.go:34](../../../../internal/mcp/http.go#L34) · [server.go:58](../../../../internal/mcp/server.go#L58) · [go-sdk shared.go:76-99](https://github.com/modelcontextprotocol/go-sdk)

### 1.3 为什么直觉会出错

同一 ELF 在 `/data/local/tmp` 能运行，只证明该执行身份与目录可用。App 私有状态权限、安装目录的执行权限和“系统安装器会保留可执行位”是三件事；Shizuku 自己的本机库可执行，也不等于本项目签名包从 `nativeLibraryDir` 执行会被放行。Shizuku 已运行、另一 App 的 UserService 能用，以及本探针获得授权，同样是三个独立状态。纯 SDK 构建也不会替你做 Gradle 的清单合并与占位符替换。

## 2. 目标与非目标

- 让目标手机上的非调试、独立签名探针 APK（`com.mobileuse.vnext.probe`，`android:debuggable="false"`，`extractNativeLibs="true"`，仅 `arm64-v8a`）启动实际的 `device-service` 与 `device-mcp`，验证 App UID、目录锁、`/health`、未认证/已认证 MCP 启动证据与“会话未准入”，并顺带验证 App 私有目录 `AF_UNIX` 套接字（`0600` + `SO_PEERCRED`）在 `SELinux=Enforcing` 下是否放行同 UID 通信。结果经屏幕摘要与 App 内只读回环结果页（`19884`）交给主机，主机仅在验证时用 `adb forward` 读取。
- 锁定 `dev.rikka.shizuku` `13.1.5`（`api`、`provider`、`aidl`、`shared`，MIT 许可，零 Gradle 纯 SDK 接入），由探针自己获得 Shizuku 授权，验证 UID 2000、精确退出码、权限拒绝或解绑的有界失败，以及大于单事务上限的有界数据流（真实截图 PNG 与固定 2 MiB 样本）。
- 阶段范围限于诊断 APK 和可复现实机证据。退出流程回收诊断资源：App 停两个 Go 进程、解绑 UserService、删除临时运行目录与套接字；主机卸载探针 APK。只保留主机侧记录。设备业务接入、生产包签名配置与用户部署闭环分别由 04 和 07 处理。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 复用已知 shell 探针 | 沿用 `/data/local/tmp` 二进制和 ADB 路径 | 快速验证 ARM64、文件系统及设备命令 | 缺少 App 执行域、安装包路径和本探针授权证据 |
| R2 签名 APK 启动随包产物 | 验证安装期提取的本机文件及 App 管理的运行目录，并接 Shizuku | 需构建和安装一个诊断 APK，验证两条链 | 安装器可能未提取候选文件，或 App 无法执行现有 ELF |
| R3 Android 原生库承载 | 用库入口和 JNI 托管 Go 运行组件 | 构建与进程边界改动更大 | 需要重新核对服务退出、信号与生命周期语义 |

先验证 R2。R1 的已知结果作为起点。若 R2 无法成立，本阶段停下、保留失败位置与证据并汇报，由用户确认是否进入 R3 或调整范围；不在本阶段自行扩大范围。

## 4. 判据

| 验证面 | 阶段出口 |
| --- | --- |
| APK 安装 | 产物签名能被系统接受，API 36、仅 `arm64-v8a`，`android:debuggable="false"`，使用独立目录 `android-control/runtime-probe/`、独立探针签名与独立包名 `com.mobileuse.vnext.probe`。按 R2 将两个 Go 产物打入 `lib/arm64-v8a/libdevice_service.so` 与 `lib/arm64-v8a/libdevice_mcp.so`，同一 APK 另含 `libunixprobe.so`；三个条目以 **STORED（未压缩）** 加入（`compressed size == size`），`zipalign -c -P 16 -v 4` 逐个 `.so` 通过，`zipalign -P 16 -f 4` 在签名前执行。`aapt2 dump badging` 得 `native-code: 'arm64-v8a'` 且无 `application-debuggable`，`aapt2 dump xmltree` 得 `extractNativeLibs=true`，`apksigner verify --verbose --print-certs` 与 `pm path` 通过，APK 内 `.so` 的 SHA-256 等于构建输入。 |
| Go 进程 | App 从提取后的 `nativeLibraryDir` 启动两个实际程序，先各做一次 `-version`（期望发行号、退出码 0），再记录可复现的路径类型和 App UID。隔离回环端口（`19880`/`19882`）下设备服务 `/health` 返回 `status=ok` 与当前 `contract_version`/`release_version`；`POST /api/status {}` 带 `Authorization: Bearer <agent>`、`X-Mobile-Use-Contract: <health.contract_version>`、`Content-Type: application/json`，返回 `can_start=false` 与 `blocking_code`（会话未准入）。`device-mcp -transport http` 的同一 `POST` 无认证时返回 `401` + `WWW-Authenticate: Bearer`；带 MCP Bearer、`Content-Type: application/json`、`Accept: application/json, text/event-stream`、且**不发 `MCP-Protocol-Version` 头**时 legacy `initialize` 返回 200、`Content-Type: text/event-stream`，`data:` 行的 `result.protocolVersion` 为 `2025-11-25`、`serverInfo.name` 为 `mobile-use-vnext`。两个进程均从 App 端单独停止：设备服务从 `device-service.lock` 读出 pid 后 `Os.kill(pid, SIGTERM)`，读不到或为空时退回 `Process.destroy()`；MCP 用 `Process.destroy()`；有界等待（35 s / 15 s）后记录实际机制、退出码与 `19880`/`19882` 关闭，收到 0 才记优雅，超时或非零记“非优雅关闭”（必要时 `destroyForcibly()` 只作清理）。 |
| 私有状态、互斥与同 UID `AF_UNIX` | 运行目录在 App 私有存储中（含 `u2_jar_path`/`applist_dex_path` 占位文件与不可用 `adb.path`）。同一状态目录的第二个设备服务实例以现有锁竞争退出码 3 退出，之后复读 `/health` 证明原实例继续运行。另在 App 私有 `files/` 下验证文件系统 `AF_UNIX` 套接字（`0600` + `SO_PEERCRED`）在 Android 16 ColorOS `SELinux=Enforcing` 下对同 UID 进程对的放行或拒绝事实：独立 Go 探针监听并自设 `0600`，Java 用 `LocalSocket`（`Namespace.FILESYSTEM`）连接；Go 侧以 `SO_PEERCRED` 读回 Java 的 UID/PID，Java 侧以 `LocalSocket#getPeerCredentials()` 读回 Go 的 UID/PID，两侧都报告对端 UID 等于 App UID、权限位为 `0600` 记放行，否则记录受限侧与 errno/异常类别。该事实直接为 04 裁决 IPC 载体。 |
| Shizuku 执行 | 接入 `dev.rikka.shizuku:13.1.5`（清单自写 `ShizukuProvider`、`com.mobileuse.vnext.probe.shizuku`、`INTERACT_ACROSS_USERS_FULL`、`API_V23` 与 `V3_SUPPORT`），授权后绑定 `ProbeUserService`（`daemon(false)` + 独立 `tag`/`processNameSuffix`）返回 UID 2000、SELinux 上下文与 `Process.waitFor()` 的精确退出码（`/system/bin/sh -c 'exit 0'` 得 0，`'exit 7'` 得 7）。未授权时 `checkSelfPermission()` 为拒绝态、保持不绑定并给出有界失败结果；授权后 `unbindUserService(..., true)` 后 `onServiceDisconnected` 到达且可重新绑定，UserService 进程退出由主机 `ps` 单独核对。 |
| 字节传输 | 用 `ParcelFileDescriptor` 管道传输真实截图并在内存验证 PNG 头（签名 + IHDR 宽高）与长度（不落盘入库）。另外传输固定的 2 MiB 测试字节并核对 SHA-256，覆盖三种设备侧形态：完整读取、超限（App 侧上限先到、服务写入报 `write_error`）与提前关闭（服务只写一部分即关闭）。读侧上限：`full`/`early_close` 为 4 MiB、`over_limit` 为 1 MiB，上限严格大于该形态期望字节数。完成证明由 AIDL 返回的 `declared/wrote/sha256/status` 与读侧实际字节数、摘要共同判定；`over_limit`/`truncated`/`checksum_mismatch`/`outcome_missing` 四类判定另由主机夹具覆盖。 |

服务探针使用隔离的本机配置（失效 `adb.path` + 占位制品路径）与必定失败的设备适配入口，保持普通会话未准入；`/health`、`status` 与 `initialize` 仅证明进程启动及协议入口，后续会话与原生执行适配另行验收。

## 5. 算法

1. 按单一版本源从同一源码提交构建两个现行 Go 目标与一个只读 Go 探针（Linux 与 `!linux` 桩成对），分别打包为 `lib/arm64-v8a/libdevice_service.so`、`libdevice_mcp.so`、`libunixprobe.so`。三个条目以 STORED 加入 APK，签名前执行 `zipalign -P 16 -f 4`；记录 ELF 头、SHA-256、安装路径与启动错误类别。
2. 每次运行自包含：启动前删除本 App 的 `<files>/probe-run/`、确认 `19880`/`19882` 空闲（结果页 `19884` 由 App 进程持有，见第 6 步）；任一不可用则记 `port_in_use`、写 `probe.done`（失败态）并停止本次运行。App 在私有目录生成临时配置（含占位 `u2_jar_path`/`applist_dex_path`、不可用 `adb.path`、四个两两不同的令牌），以隔离回环端口（`19880`/`19882`）启动设备服务和 HTTP MCP。两个子进程的 stdout/stderr 直接重定向到私有文件（不留管道），探针只记录文件长度，内容不入结果页。确认 `/health`、`status` 的 `can_start=false`、MCP 未认证 `401` 与 legacy `initialize`、第二实例锁冲突（退出码 3）并在其后复读 `/health`。
3. 启动 `libunixprobe.so` 在 `<files>/probe.sock` 监听并自设 `0600`；Java 用 `LocalSocket` 连接、交换令牌，两侧分别读回对端 UID/PID 与权限位，然后停止该进程。
4. App 经 `dev.rikka.shizuku:13.1.5` 检查 Shizuku 可用性，每轮只发一次授权请求（有界等待）：未授权记拒绝态并跳过后续 Shizuku 步骤；授权后绑定固定的 `ProbeUserService`（`daemon(false)`），读取 UID/SELinux 上下文，执行 `exit 0`/`exit 7`，再做解绑与重绑。
5. 用 `ParcelFileDescriptor` 管道传输截图及 2 MiB 固定样本。读线程与 Binder 调用并发；Binder 调用返回后 App 关闭本地写端副本，服务写完显式关闭其写端；读侧设 10 秒截止。接收端有界读取并用摘要校验，超量、提前结束、摘要不符或缺少完成证明各记独立分类，句柄一律关闭。
6. 每轮结束时从 App 端逐个停止两个 Go 进程与 unixprobe（设备服务 SIGTERM、MCP `destroy()`），在有界等待内核验退出码与 `19880`/`19882` 关闭，解绑 UserService、删除临时目录与套接字，并写 `probe.done`；结果页 `19884` 保持在 App 进程内供主机读取，进程退出（卸载或 `am force-stop`）时随之关闭。第二轮由主机先 `am force-stop`、确认无残留进程后重新启动（新进程重新 bind `19884`，并重建 `probe-run/`）。第二轮结束后由主机卸载 APK 并核对 `pm path` 为空。记录成功和失败条件，以及对 04、07 的含义。

## 6. 实现方案

### 6.1 接口与文件

| 位置 | 改动 |
| --- | --- |
| `third_party/shizuku-api/13.1.5/` | 固定 `dev.rikka.shizuku:13.1.5` 的 `api-13.1.5.aar`（24,652 B，SHA-256 `4def9bde498ef8626614c2fc5db9af4749c86f16f6c33e3f5658d35e70bab59b`）、`provider-13.1.5.aar`（7,056 B，`b0f18cd9812464ec171c53cac93a819fe411718a3965c311f01eb4de265381b3`）、`aidl-13.1.5.aar`（23,673 B，`33fe7191cdd69fcb66d649264f3b0c47acb2f3d6343afc05b98dbbff6f221963`）、`shared-13.1.5.aar`（2,614 B，`4659642c9339be0a26e9c65bb8648f7ad6d8f4a465f557993ccbc78802381635`）与 POM 声明的 `androidx.annotation:annotation:1.3.0` jar（31,705 B，SHA-256 `97dc45afefe3a1e421da42b8b6e9f90491477c45fc6178203e3a5e8a05ee8553`，取自 Google Maven `dl.google.com/dl/android/maven2`，Apache-2.0；`javac` 需要它以消除 `RestrictTo.Scope` 警告，d8 运行时不需要）。附 `README.md`（来源、版本、许可、`aidl` 预编译说明、AAR 清单不参与构建）与两份 `LICENSE`。构建脚本在使用前逐个复核哈希，不联网。 |
| `android-control/runtime-probe/` | 独立诊断 APK（`com.mobileuse.vnext.probe`）构建入口、最小界面、授权和短时探针。纯 `aapt2` + `aidl` + `javac` + `d8` + `zipalign` + `apksigner`，无 Gradle。清单：`minSdkVersion=36`、`targetSdkVersion=36`、`debuggable=false`、`extractNativeLibs=true`、`usesCleartextTraffic=true`（仅本机回环探测）、`INTERNET`，并**自写** `<uses-permission android:name="moe.shizuku.manager.permission.API_V23"/>`、`<meta-data android:name="moe.shizuku.client.V3_SUPPORT" android:value="true"/>` 与 `<provider android:name="rikka.shizuku.ShizukuProvider" android:authorities="com.mobileuse.vnext.probe.shizuku" android:enabled="true" android:exported="true" android:multiprocess="false" android:permission="android.permission.INTERACT_ACROSS_USERS_FULL"/>`（authority 写死，不用 `${applicationId}`）。AAR 逐个解出 `classes.jar`，同时作为 `javac -classpath` 与 d8 程序输入。产物写入已忽略的 `android-control/build-probe/`，独立 keystore 只在该目录生成。 |
| 探针 Java 结构 | `ProbeActivity`（屏幕摘要 + 分阶段行）、`ProbeRunner`（编排步骤，后台线程）、`ProbeUserService`（实现 `IProbeUserService`）、`ProbeResultServer`（`19884` 只读结果页：仅 `GET /probe-result`、`/probe-health`，只 bind `127.0.0.1`，`Cache-Control: no-store`，响应上限 32 KiB）、纯 Java `BoundedStreamReader` 与 `StreamVerdict`（无 Android 依赖，可在主机 JVM 单测）。 |
| 探针 AIDL | `IProbeUserService.aidl`：`void destroy() = 16777114;`、`int pid() = 1;`、`int uid() = 2;`、`String identity() = 3;`（UID/PID/SELinux 上下文）、`int exitCode(String command) = 4;`（`/system/bin/sh -c` 后 `waitFor()`）、`String streamSample(in ParcelFileDescriptor sink, int mode) = 5;`、`String streamScreenshot(in ParcelFileDescriptor sink) = 6;`。两个流方法返回 `declared=<n>;wrote=<n>;sha256=<hex>;status=<ok\|write_error>` 作为完成证明。mode：`0`=`full`（声明 2 MiB、写满、关闭；App 侧上限 4 MiB）、`1`=`early_close`（声明 2 MiB、写 512 KiB、关闭；上限 4 MiB）、`2`=`over_limit`（声明 2 MiB、写满；App 侧上限 1 MiB 先到）。上限一律严格大于该形态期望字节数。 |
| `android-control/runtime-probe/go/unixprobe/` | 只读 Go 探针（`main.go` 用 `//go:build linux`）：在 `<files>/probe.sock` 监听文件系统 `AF_UNIX`、自设 `0600`、向 stdout 报 `listening=1`、读一行令牌后回显、以 `SO_PEERCRED` 报告自身与对端 UID/PID 及套接字权限位；`unixprobe_other.go`（`//go:build !linux`）返回不支持并退出非零，保证 Windows 的 `go build ./...` 成立。不进入正式发布产物。 |
| 探针测试与构建 | `android-control/runtime-probe/test.ps1`（主机 JVM：`javac --release 8` + `java`，只跑 `BoundedStreamReader`/`StreamVerdict` 夹具，不需 Android SDK）；`android-control/runtime-probe/build.ps1`（复核依赖哈希 → 复用 `scripts/build.ps1` 构建两个 Go 目标 → 构建 unixprobe → `aidl`/`javac`/`d8` → 打包三个 STORED `.so` → `zipalign -P 16 -f 4` → 签名/核验；记录三个 ELF 与 APK 的 SHA-256）。`scripts/build.ps1` 原样复用，不改。 |
| `scripts/`、`release/` | 不改：探针不是发布制品，`release/versions.json`、`build-release.ps1`、`build/release/` 与 `cmd/`/`internal/` 行为保持基线。 |

探针结果页固定扁平 JSON（键序固定，含令牌/截图正文/树/命令输出者一律不放）：

```text
probe{package,version_name,version_code,debuggable,extract_native_libs,abi,uid,pid,run,done}
paths{native_library_dir,files_dir}
exec{service_version,service_exit,service_sha256,mcp_version,mcp_exit,mcp_sha256,unix_exit}
service{port,health_status,contract_version,release_version,can_start,blocking_code}
lock{second_exit,first_health_after}
mcp{unauth_status,unauth_www_authenticate,init_status,init_content_type,init_protocol_version,init_server_name}
unix{path,mode,server_uid,server_peer_uid,client_uid,client_peer_uid,token_echo,client_exit}
shizuku{binder,version,service_version,permission_state,permission_attempt,
        user_service{uid,pid,setype,tag,suffix},exit_codes{zero,seven},unbind{disconnected,rebind}}
streams{sample_full{status,declared,received,digest_match,outcome},
        sample_early_close{status,declared,received,outcome},
        sample_over_limit{status,cap,received,outcome},
        screenshot{status,bytes,png,width,height}}
stops{service{signal,exit,port_closed},mcp{signal,exit,port_closed}}
steps[]{name,status,detail}
```

`probe.run` 是本安装上的启动序号，计数放在 `<files>/probe-run.json`（不在每轮删除的 `probe-run/` 内）；`probe.done` 表示该轮全部步骤结束且子进程已停、`19880`/`19882` 已核验；结果页 `19884` 随 App 进程存活。

### 6.2 配置与取值

使用目标 API 36、仅 `arm64-v8a` 和当前源码的版本源（发行号来自 `release/versions.json`；探针自身 `versionCode=1`、`versionName=<发行号>-probe`，明确不是发布制品）。采用独立探针签名、包名 `com.mobileuse.vnext.probe`、私有运行目录（`<files>/probe-run/`）与隔离回环端口 `19880`（设备服务）/`19882`（MCP）/`19884`（结果页）；`AF_UNIX` 路径 `<files>/probe.sock`。agent、control、MCP 与 `AF_UNIX` 四个令牌每次运行现场生成且两两不同，不落盘、不进结果页与日志。设备服务配置写 `server.port=19880`、`adb.serial=probe`、不可用的 `adb.path`、占位 `u2_jar_path`/`applist_dex_path`；MCP 配置直接写 `"transport":"http"`（`-transport http` 只作附加断言，避免仅靠 flag 绕过令牌校验），`http.listen=127.0.0.1:19882` 且 `http.token != service.agent_token`。端口冲突按探针错误单独记录。每轮开始只检查 `19880`/`19882` 空闲；结果页 `19884` 在 App 进程内建一次、跨轮保留到进程退出。MCP 请求只把协议版本放进 body，**不发 `MCP-Protocol-Version` 头**：发 `2025-11-25` 会按服务端支持集被判 400，发 `2026-07-28` 又会触发新协议的头/`_meta` 配对要求。

### 6.3 日志与可观测性

只记录版本、UID、退出码、允许的错误类别、完成状态、长度和合成样本的校验结果。真实截图只在验证时做内存检查，截图、令牌、原始异常和设备内容不入库；结果页与屏幕摘要同样不含这些内容。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 固定目录内核锁先于账本和设备接触 | 使用现行服务入口与同目录竞争验证。 |
| 引擎持有唯一执行权威 | 诊断环境保持会话关闭；`status` 只读返回 `can_start=false`。UserService 探针只执行固定验证，使用独立包名和临时配置。 |
| 发布核验与留痕 | 探针记录源码提交、制品哈希和签名核验；正式发布由 07 负责，本阶段不改版本源与发布清单。 |

### 6.5 契约与文档影响

交付为诊断代码与专题验证记录。公开 HTTP/MCP、版本源、`docs/` 与正式部署说明维持基线；不改 `docs/`，不触发文档审计门禁。

## 7. 预期效果与能力边界

### 7.1 能治什么

可以依据可复现结果锁定 Go 包装与启动方式，并确定 Shizuku 身份、数据流边界和失败信号。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 正式包内的虚拟屏、预览或 STOP 还不能验收 | 探针用隔离配置，相关实现由 04–06 处理。 |
| 其他 ROM 的行为不同 | 诊断基线是当前 OnePlus 的 Android 16、ARM64 和已启动的无线调试版 Shizuku。 |
| 账本内容恢复及掉电一致性 | 本阶段只核私有存储、启动和真实目录锁。 |
| Shizuku 服务端整体失联 | 本阶段不制造（会中断他方 App 的 UserService），只覆盖授权拒绝与解绑/重绑的有界失败；是否需要服务端失联样本由 04 决定。 |
| 屏幕输入、应用生命周期与虚拟屏身份 | 属 04–06 的验收面，本阶段只以固定 `sh` 命令证明 UID 与退出码。 |
| Java 作为文件系统 `AF_UNIX` 服务端 | `LocalServerSocket` 只支持抽象命名空间；`ServerSocketChannel(StandardProtocolFamily.UNIX)` 属 Java 16 API，与 `javac --release 8` 的 API 边界不匹配。本阶段只验证“Go 监听 + App 连接”方向；若 04 需要 App 监听，另行评估。 |
| 现代 `server/discover` 会话 | 本阶段只做 legacy `initialize` 兼容握手，证明进程与认证边界，不替代 MCP 会话、取消和工具调用验收。 |

### 7.3 成本

一份临时诊断 APK 与两条短实机验证链。耗时集中在构建、一次安装授权和进程启停；主机侧只为定向测试与探针自检付出时间。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 探针数据流边界 | 固定样本完整读取时摘要一致；`over_limit`、`truncated`、`checksum_mismatch`、`outcome_missing` 四种判定各有独立结果。 |
| 反向对照 | 让夹具返回一次提前结束的数据流，移除完整性判断后应使拒绝断言失败（临时改动、跑完复原）。 |

在主机 JVM（JDK 17、`javac --release 8` + `java`，不需要 Android SDK 或设备）运行 `android-control/runtime-probe/test.ps1`，只覆盖纯 Java 的 `BoundedStreamReader`/`StreamVerdict` 与其夹具；同时用 `go build ./...`（Windows 下 `unixprobe_other.go` 生效）、`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build ./android-control/runtime-probe/go/unixprobe` 与 `GOEXPERIMENT=jsonv2 go vet ./...` 证明探针 Go 代码可构建。不因此扩大到全库测试。

### 8.2 实机/系统级

在目标 OnePlus 安装并从屏幕启动探针（设备上 `/system/bin/monkey` 已确认存在，用 `monkey -p com.mobileuse.vnext.probe -c android.intent.category.LAUNCHER 1` 等价于点图标；不可用则 `am start -W -n com.mobileuse.vnext.probe/.ProbeActivity`，记录实际命令）。`adb install` 无弹窗属正常；Shizuku 授权请求未弹窗按未授权处理，不继续当允许。核对 APK 条目（STORED `.so`、`zipalign -c -P 16 -v 4`、`extractNativeLibs="true"`、`debuggable=false`、仅 `arm64-v8a`、三个 `.so` 与构建输入哈希一致）、`apksigner verify --verbose --print-certs`、`pm path`、实际解压的 `nativeLibraryDir` 路径与 App UID，然后按 §5 顺序观察：`-version` → 设备服务 `/health` 与 `status` 的 `can_start=false` → HTTP MCP 未认证 `401` 与 legacy `initialize` → 目录锁冲突（退出码 3）与随后 `/health` 复读 → 同 UID 私有目录 `AF_UNIX`（Go 监听 + App 连接）的双向 `SO_PEERCRED` 与 `0600` → Shizuku → 截图与 2 MiB 样本的完整/超限/提前关闭分类 → 两个进程的退出与端口关闭。

每轮自包含：本轮结束时探针停两个 Go 进程与 unixprobe、核验 `19880`/`19882` 关闭并写 `probe.done`；结果页 `19884` 随进程保留。主机先读结果（轮询至 `probe.done=true`），再 `adb shell am force-stop com.mobileuse.vnext.probe`，确认 `ps -A -o USER,PID,ARGS` 已无三个探针进程、`19880`/`19882` 拒绝连接后，才启动下一轮（新进程重新 bind `19884`）。

Shizuku 授权分两轮采集：**第一轮**在未授权状态请求一次并点“拒绝”，记录拒绝态与不绑定（其余非 Shizuku 步骤照常完成并清理）；**第二轮**重新启动探针，点“允许/始终允许”，完成绑定、UID 2000、退出码、数据流、解绑与重绑。若拒绝后探针没有弹窗或第二轮请求不再弹窗，如实记录并在 Shizuku 管理器撤销/恢复授权后重跑，不把那一步写成已验证。

结果通过 `adb forward tcp:19884 tcp:19884` 读取结果页（轮询至 `probe.done=true`，轮末不关闭该监听），并与屏幕摘要、`adb shell ps -A -o USER,PID,ARGS`（三个探针进程；`com.mobileuse.vnext.probe:probe` UserService 在解绑后消失）交叉核对；`19880`/`19882` 只做主机侧无凭据核对。所有正式部署之外的诊断资源按 §5.6 回收；第二轮结束后由主机 `adb uninstall com.mobileuse.vnext.probe` 并核对 `pm path` 为空，移除验证期间建立的全部 `adb forward`。

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/03-apk-runtime-probe.md`。记录提交、设备与 ROM、构建及验证命令、APK/ELF 哈希与安装结果、两个 Go 进程的信号与退出事实、`AF_UNIX` SELinux 实测结论、Shizuku 授权/拒绝/解绑与数据流结果、单元测试与反向对照证据。只入库环境摘要、哈希、受控字段与判定；串号、原始 stdout/stderr、截图与令牌不入库；把对话阶段的 shell 实测和此次 App 身份证据分开。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 依赖 | 无编码前置；实际基线已含 01、02。04 和 07 引用本阶段验证结果。 |
| 验收设备 | 当前无 root OnePlus PKR110，Android 16、ARM64、`user` + `Enforcing`。 |
| 制品与接入基线 | 独立签名诊断 APK（`com.mobileuse.vnext.probe`）；锁定 `dev.rikka.shizuku:13.1.5` 四件 AAR + `androidx.annotation:annotation:1.3.0`（取自 Google Maven），固定于 `third_party/shizuku-api/13.1.5/` 并逐个校验 SHA-256，供 04/05/07 复用；顺带验证同 UID `AF_UNIX` 套接字 SELinux 边界。 |
| 清单来源 | 纯 `aapt2` 构建不合并 AAR 清单与 POM：`ShizukuProvider`、`API_V23` 权限、`V3_SUPPORT` 元数据由探针清单自写，authority 写死。 |
| 结果回传 | 屏幕摘要 + App 内只读回环结果页（`19884`，仅 GET，`no-store`，只 bind `127.0.0.1`）；主机在验证时用 `adb forward` 读扁平 JSON 并轮询 `probe.done`。 |
| 弹窗确认 | 安装确认与 Shizuku 授权弹窗由实现 agent 用 `adb exec-out screencap` 定位、`adb shell input tap` 点击；识别不到按钮或点击后状态不明时立即停下并转人工，不猜测坐标。 |
| AF_UNIX 对端 | 额外打包独立只读 Go 探针 `libunixprobe.so`（`//go:build linux`，在 `files/` 下监听并回显令牌），Java 侧只做 `LocalSocket` 连接与凭据读取；不改 `device-service`/`device-mcp`。 |
| 端口与路径 | `19880` 设备服务、`19882` MCP、`19884` 结果页；`19880`/`19882` 每轮检查并关闭，`19884` 随 App 进程存活到卸载或 `force-stop`；`AF_UNIX` 路径 `<files>/probe.sock`；运行目录 `<files>/probe-run/`，轮次计数放 `<files>/probe-run.json`。 |
| 停止期望 | 设备服务从 `device-service.lock` 读 pid 后 `Os.kill(pid, SIGTERM)`（读不到时退回 `Process.destroy()`），MCP 用 `Process.destroy()`（API 36 没有公开 `Process.pid()`）；等待上限 35 秒 / 15 秒，收到 0 才记优雅；超时或实际非零记“非优雅关闭 + 实际值”，随后 `destroyForcibly()` 只作清理。 |
| 运行边界 | 每轮自包含：开始删 `<files>/probe-run/` 并检查 `19880`/`19882` 空闲（占用即写失败态 `probe.done`）；结束停两个 Go 进程与 unixprobe、核验两端口关闭并写 `probe.done`；主机读完后 `am force-stop`、确认无残留进程与端口关闭，才开下一轮。 |
| R2 失败处理 | 停下、保留失败位置与证据并汇报；由用户决定 R3 或调整范围，不在本阶段自行改架构。 |
| 收尾 | 第二轮后由主机 `adb uninstall com.mobileuse.vnext.probe` 并核对 `pm path` 为空；App 已在每轮内停进程、解绑 UserService、删临时运行目录与套接字；只保留主机侧记录。 |

### 9.2 未决

| 事项 | 谁来定、什么时候定 |
| --- | --- |
| R2（`lib/arm64-v8a/*.so` + `extractNativeLibs="true"`）在 Android 16 ColorOS `user` + `Enforcing` 下是否成立 | 由 §8.2 的安装与执行结果裁决；失败即按 §9.1 停下汇报。 |
| 同 UID `AF_UNIX`（`0600` + `SO_PEERCRED`）是否可用 | 由 §8.2 实测给出“Go 监听 + App 连接”方向的放行/拒绝事实，直接作为 04 选择 I1/I2 的依据；本阶段不替 04 拍板。 |
| Shizuku 服务端整体失联样本是否需要 | 04 开工时决定；本阶段不制造全局中断。 |

## 10. 实施顺序

1. 固定 Shizuku 依赖并搭建探针骨架（清单、AIDL、Java 结构、结果页、`!linux` 桩、独立 keystore 与构建/测试脚本）；核对三个 ELF 与 APK 条目哈希。
2. 在主机运行纯 Java 数据流单测与反向对照，再做探针构建自检（签名、STORED 对齐、`debuggable=false`、清单三处自写项）。
3. 第一轮实机：安装并启动探针，点拒绝；采集 App 身份、Go 进程、私有状态、锁竞争与 AF_UNIX 事实，验证本轮自清理（停进程、端口关闭、`probe.done`）。
4. 第二轮实机：主机确认无残留进程后重新启动，点允许；覆盖 Shizuku 身份、精确退出码、解绑/重绑与有界数据流；跨 App 与主机侧交叉核对，本轮结束同样自清理。
5. 主机核对无残留进程与端口后卸载探针，记录可复现证据，归档后交接 04 与 07。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 代码落点 |
| --- | --- |
| 独立诊断 APK（`com.mobileuse.vnext.probe`，`debuggable=false`、`extractNativeLibs=true`、仅 arm64） | [AndroidManifest.xml](../../../../android-control/runtime-probe/app/src/main/AndroidManifest.xml) · [build.ps1](../../../../android-control/runtime-probe/build.ps1)（aapt2 版本注入、`zipalign -P 16`、`apksigner`） |
| 两个真实 Go 制品与 STORED 打包、三 ELF 哈希 | [build.ps1](../../../../android-control/runtime-probe/build.ps1)（复用 [scripts/build.ps1](../../../../scripts/build.ps1)；`libdevice_service.so`/`libdevice_mcp.so`/`libunixprobe.so`） |
| 私有运行目录、占位制品、失效 `adb.path`、锁竞争 | [ProbeRunner.prepareRun](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [writeServiceConfig](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [runServiceChecks](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [readLockPid](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) |
| `/health`、`status` 的 `can_start=false`、MCP `401`/legacy `initialize` | [runServiceChecks](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [runMcpChecks](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [recordInitialize](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) |
| 私有 `files/` 下 AF_UNIX（Go 监听 + App 连接，`0600` + 双向 `SO_PEERCRED`） | [unixprobe/main.go](../../../../android-control/runtime-probe/go/unixprobe/main.go) · [runUnixProbe](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) |
| Shizuku 授权/拒绝、UserService（`daemon(false)` + tag/suffix）、精确退出码、解绑/重绑 | [runShizukuChecks](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [ProbeUserService.exitCode](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeUserService.java) · [IProbeUserService.aidl](../../../../android-control/runtime-probe/app/src/main/aidl/com/mobileuse/vnext/probe/IProbeUserService.aidl) |
| `ParcelFileDescriptor` 有界数据流（完整/超限/提前关闭）与真实截图 | [ProbeUserService.streamSample/streamScreenshot](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeUserService.java) · [recordSample/recordScreenshot](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java) · [BoundedStreamReader](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/BoundedStreamReader.java) · [StreamVerdict](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/StreamVerdict.java) |
| App 侧停止、端口关闭、清理 | [stopService/stopMcp/cleanupFiles](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeRunner.java)；主机卸载由 [run.ps1](../../../../android-control/runtime-probe/run.ps1) `-Uninstall` 执行 |
| 屏幕摘要 + 只读结果页（`19884`，仅 GET） | [ProbeActivity](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeActivity.java) · [ProbeResultServer](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeResultServer.java) · [ProbeReport](../../../../android-control/runtime-probe/app/src/main/java/com/mobileuse/vnext/probe/ProbeReport.java) |
| 主机 JVM 单测与反向对照 | [test.ps1](../../../../android-control/runtime-probe/test.ps1) · [BoundedStreamReaderTest](../../../../android-control/runtime-probe/tests/com/mobileuse/vnext/probe/BoundedStreamReaderTest.java) · [StreamVerdictTest](../../../../android-control/runtime-probe/tests/com/mobileuse/vnext/probe/StreamVerdictTest.java) |
| 固定依赖与哈希核验 | [third_party/shizuku-api/13.1.5](../../../../third_party/shizuku-api/13.1.5/manifest.json) · [README](../../../../third_party/shizuku-api/README.md) |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 新增 `run.ps1` 主机驱动（§6.1 未列） | 已落地。用户 2026-12-01 要求把安装拦截与授权弹窗自动化；脚本用 `uiautomator dump` 的文本/边界定位并点击，不猜坐标；结果与主机核对落 `build-probe/runs/`。 |
| 结果页新增 `shizuku.permission_requested` 字段 | 已落地。用于区分“启动前已授权”与“本次请求后授权”，不改既有字段语义。 |
| 数据流判定新增 `length_mismatch`/`read_error` 两个安全分类 | 已落地。四个必需判定（`complete`/`over_limit`/`truncated`/`checksum_mismatch`/`outcome_missing`）不变；新分类只覆盖更长的流与读错误。 |
| `probe.extract_native_libs` 的来源 | 由 `nativeLibraryDir` 中三个 `.so` 是否存在推导（无公开 API 读取清单值）；清单的 `extractNativeLibs=true` 由主机 `aapt2 dump xmltree` 另行核验。 |
| 首次手动“拒绝”记 `timeout` 而非 `denied` | 操作事实：手动 `uiautomator dump` 耗时使 30 秒等待先到期；改由脚本在 1–3 秒内点击后得到 `denied`。探针的未授权路径仍是有界失败，判据未改。 |
| 未执行：Shizuku 服务端整体失联/Binder 死亡 | 会中断他方 App 的 UserService，按 §7.2 留待 04 决定。 |
| 未执行：App 作为文件系统 AF_UNIX 服务端 | `LocalServerSocket` 只支持抽象命名空间；本轮只验证“Go 监听 + App 连接”。 |
| 未执行：`destroyForcibly()` 强制停止路径 | 两轮均为优雅退出（`sigterm`/`destroy` 均 exit 0）。 |
| 未执行：全库 `go test ./...`、屏幕输入/应用生命周期/虚拟屏/STOP/无电脑部署 | 用户当次范围与阶段边界；分别属 04–07。 |

实现提交：`1d06abf`。验证记录：[03-apk-runtime-probe.md](../../../verification/shizuku-self-deploy/03-apk-runtime-probe.md)。