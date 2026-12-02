# 提案：交付纯单 APK 自部署、极简两令牌与整组发布

状态：已实现（实现提交 `fc9f01009bdab6d7a1dc970a5ac27671c851e666`，2026-12-02）。实机验证范围与未执行项见 §11.2。
实现与验证记录：[07 单 APK 自部署与发布验证记录](../../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)。
基线提交：`874ecc682eefab031fedcd5551a5b7ed8b56daef`（分支 `master`，2026-12-02）。
适用范围：面向外部用户的 Android 16（ARM64）Shizuku 无 root 单 APK 自部署（`control.apk`）、手机 HTTP-MCP（`18882/mcp`）、裸 HTTP（`18880`）、同提交 Windows 远程 HTTP-MCP 探针（`build/mcp-probe.exe`）与无电脑/通用 Agent 实机验收。
影响范围：唯一版本源与固定公钥指纹（`release/versions.json`、`release/release-signing.json`）、发布与构建脚本（`android-control/build.ps1`、`scripts/build-release.ps1`、`scripts/verify-manifest.ps1`、`scripts/build-host-tools.ps1`、`scripts/generate-version.ps1`，删除 `scripts/deploy.ps1`/`service.sh`/`verify-p3.ps1`/`verify-p4.ps1`/`verify-m5.ps1`）、Go 服务与 MCP 适配器（`cmd/device-service`、`cmd/device-mcp`、`internal/httpapi`、`internal/mcp`、`scripts/mcp-probe`）、控制 App（`android-control/app`、`android-control/shizuku` 合并收口、Web UI `android-control/web`，删除 `RootDisplayMain.java` 与 `android-control/runtime-probe/`）、`AGENTS.md` 第 19 条交付范围与 `maintenance/decisions.md`。
契约（`/api/*` 字段与 `contract_version`）：`/api/*` 请求/响应字段与 `contract_version` 维持 **`37`** 不变；`release_version` 由 `0.44.0` 升至 **`0.45.0`**，`android_version_code` 由 `46` 升至 **`47`**。手机安装形态、双 Go 进程托管、极简两令牌边界、移除 MCP `stdio` 及单 APK 发布清单是本阶段交付行为。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[android-control/build.ps1](../../../../android-control/build.ps1)、[scripts/build-release.ps1](../../../../scripts/build-release.ps1)、[scripts/verify-manifest.ps1](../../../../scripts/verify-manifest.ps1)、[scripts/build-host-tools.ps1](../../../../scripts/build-host-tools.ps1)、[cmd/device-service/main.go](../../../../cmd/device-service/main.go)、[cmd/device-service/config.go](../../../../cmd/device-service/config.go)、[cmd/device-mcp/main.go](../../../../cmd/device-mcp/main.go)、[cmd/device-mcp/config.go](../../../../cmd/device-mcp/config.go)、[ControlService.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java)、[MainActivity.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java) 与 [ShizukuDevelopment.java](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuDevelopment.java)）。前置施工见[专题路线图](../../shizuku-self-deploy/README.md)及已归档的 [03 APK 探针](03-apk-runtime-probe.md)、[04 设备后端](04-shizuku-device-backend.md)、[05 虚拟屏与预览](05-shizuku-virtual-display-and-preview.md)、[06 应用与受管 shell](06-app-lifecycle-and-managed-shell.md)。

---

## 0. 摘要

将 `device-service` 与 `device-mcp` 两份同源 ARM64 Go 二进制、固定制品（`u2.jar`、`applist.dex`；`shellrunner.sh` 已内嵌于 Go 二进制）及嵌入清单全部收进同一正式发布签名控制 APK（`control.apk`），彻底砍掉历史双轨（`external_root`、`runtime-mode.json`、`ShizukuDevelopment` 开发态、`RootDisplayMain.java`、`runtime-probe/`）、外置 6 件套散装发布与 MCP `stdio` 传输（Windows 主机端只交付 `build/mcp-probe.exe`）。令牌精简为**对外 1 枚 `access_token`**（兼用于 HTTP-MCP `18882/mcp` 与裸 HTTP `18880/api/*`）与**对内 1 枚 `internal_token`**（兼用于 `/v1/control/*` 与同 UID `AF_UNIX` 桥接，用户永不可见）。控制 App 的 `ControlService` 作为唯一监督者，通过独占写端内核保活管道（`--watch-stdin-eof`）、`net.Listen()` 后单行 JSON 就绪回执、`/health` 与 `initialize` 探针、`background_wanted` 与 `ACTION_SHUTDOWN_BACKGROUND` 管理双 Go 进程生命周期。为控制单次实施体量，本阶段不修改 `docs/`，将 04/06 遗留及 07 变更的正式文档同步与独立文档审计留给后续独立文档提案。

---

## 1. 问题

### 1.1 现象与代价

当前仓库处于 04–06 开发过渡态与旧 root chroot 发布体系并存的状态：
1. `scripts/build-release.ps1` 产出外置 6 件套散装文件并仍以 `scripts/deploy.ps1` + `su` 写入 `files/connection.json` 与 `/opt/mobile-use-vnext/`，而 `android-control/build.ps1` 在默认路径产出不含 Go/Shizuku 的 `control.apk`（带 512 KiB 体积上限），仅在 `-ShizukuDevelopment` 路径产出只含 `libdevice_service.so` 的 `control-shizuku.apk`（设 `debuggable="true"`、走 `debug.keystore` 与手工 `files/shizuku-development.json`）。
2. `ShizukuDevelopment` 只拉起 `device-service`（3 次重试上限），既不托管 `device-mcp`、无内核防孤儿保活通道、无端口就绪回执与真实就绪探针，也不向 `ControlState` / Web UI 投影 Shizuku 与双进程状态，更没有「关闭后台」能力；且 `device-service` HTTP 监听失败会静默返回退出码 `0`。
3. 当前存在 4 枚独立令牌（`agent`/`control`/`mcp`/`shizuku`），且主机侧仍绑定 `stdio` 与 `build/device-mcp.exe`，外部用户无法单靠安装一个正式 APK 在手机本地通过 HTTP-MCP 直接使用。

### 1.2 证据链

- **构建流水线与发布清单分裂**：
  - [android-control/build.ps1:65-70](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/build.ps1#L65-L70)、[:243-293](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/build.ps1#L243-L293)、[:411-443](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/build.ps1#L411-L443)、[:457-544](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/build.ps1#L457-L544) 将默认构建（`app/src/main/AndroidManifest.xml:19` `debuggable="true"`、`zipalign -f 4`、`debug.keystore`、`< 524288` 字节硬限）与 `-ShizukuDevelopment`（`shizuku/src/main/AndroidManifest.xml:34-36` `debuggable="true"` + `extractNativeLibs="true"`、仅打入 `lib/arm64-v8a/libdevice_service.so` `STORED` 与 `assets/shizuku/{u2.jar,applist.dex}`、`zipalign -f -P 16 4`、强制断言 `debuggable=true`、无 512 KiB 上限）分成两套产物；当前不打包 `libdevice_mcp.so`。
  - [scripts/build-release.ps1:120-155](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/build-release.ps1#L120-L155) 先编译双 Go，随后无参调用 `android-control/build.ps1` 产出旧标准 `control.apk`，再额外复制 `u2.jar`、`applist.dex`、`service.sh` 形成 6 产物外清单；[scripts/verify-manifest.ps1:35](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/verify-manifest.ps1#L35)、[:237-281](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/verify-manifest.ps1#L237-L281) 强制校验这 6 个外部条目，但不校验 APK 签名证书 SHA-256、`debuggable=false`、`zipalign -P 16` 或内嵌条目。
  - [scripts/build-host-tools.ps1:58](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/build-host-tools.ps1#L58)、[:265-290](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/build-host-tools.ps1#L265-L290)、[:390-394](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/build-host-tools.ps1#L390-L394) 仍同时构建 `device-mcp.exe` 与 `mcp-probe.exe` 并强制手机清单含 6 个外部产物。
- **固定制品与 03 装载已验证基线**：
  - `u2.jar`（`3,306,229 B`、SHA-256 常量在 [internal/android/device.go:39](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/android/device.go#L39)）与 `applist.dex`（`4,316 B`、SHA-256 常量在 [internal/android/applist.go:21](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/android/applist.go#L21)）在 [cmd/device-service/config.go:99-110](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/config.go#L99-L110) 均要求落盘为可读文件；`mobile-use-shell-runner.sh` 已由 `//go:embed shellrunner.sh` 编译期嵌入 `device-service`（[internal/android/shell.go:49-50](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/android/shell.go#L49-L50)），无需 APK 再打包。
  - [03 验证记录](../../../verification/shizuku-self-deploy/03-apk-runtime-probe.md#L25-L79) 已在 PKR110 上实证：`lib/arm64-v8a/lib*.so`（`STORED`）+ `extractNativeLibs="true"` + `zipalign -P 16` + `debuggable="false"` 可在普通 App UID `10044` 下从 `nativeLibraryDir` 直接执行双 Go 二进制并与同 UID `0600` `AF_UNIX` 双向 `SO_PEERCRED` 通信。
- **令牌与 `stdio` 现状**：
  - [cmd/device-service/config.go:83-92](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/config.go#L83-L92) 强制 `tokens.agent != tokens.control` 且在 Shizuku 模式下强制 `shizuku.token` 与两者均不同（[ShizukuDevelopmentConfig.java:62-66](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuDevelopmentConfig.java#L62-L66) 同样写死三令牌互异）；[cmd/device-mcp/config.go:86-91](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/config.go#L86-L91) 与 [scripts/mcp-probe/config.go:135-137](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/config.go#L135-L137) 拒绝 `http.token == service.agent_token`，[scripts/mcp-probe/negative.go:96-105](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/negative.go#L96-L105) 专测 `agent_token_rejected`。
  - [cmd/device-mcp/main.go:37](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L37)、[:59-74](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L59-L74)、[:95-103](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L95-L103) 保留 `stdio` 传输（且 JSON 写 `stdio` 时 CLI 传 `-transport http` 会跳过 `validateHTTP`/`validateOrigin`）；[internal/mcp/stdio_test.go](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/mcp/stdio_test.go) 与 [scripts/mcp-probe/main.go:32-36](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/main.go#L32-L36)、[:62-63](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/main.go#L62-L63)、[:156-211](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/main.go#L156-L211) 仍默认 `stdio` 且维护本地 `device-mcp.exe` 子进程启动（`http-remote` `:176-200` 经 `service.Discover` 访问 `18880` `/health` 与 `18882` HTTP-MCP）。
- **生命周期、进程监督与 Go 退出码缺陷**：
  - [MainActivity.java:111-113](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L111-L113)、[:576-585](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L576-L585) 仅在 `!backgroundRunning` 时 `startForegroundService(ACTION_START)`，无持久化 `background_wanted`；[ControlService.java:139-213](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L139-L213)、[:245](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L245)、[:535-541](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L535-L541)、[:936-966](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L936-L966) 在 `onCreate` 立即 `startForeground` 并初始化非空 `wakeLock`/`renderer`/`displays`/`overlay`/`previewOverlay`，`onStartCommand` 无条件返回 `START_STICKY`，硬编码读 `files/connection.json`，无 `ACTION_SHUTDOWN_BACKGROUND`，且 `onDestroy()` 直接假定对象非空并 `stopWorker.shutdownNow()`（`:955`）。
  - [ShizukuDevelopment.java:536-599](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/shizuku/src/main/java/com/mobileuse/vnext/ShizukuDevelopment.java#L536-L599) 仅在 `shizuku-runtime/` 启动 `device-service`，无 stdin 保活管道、无就绪回执、无 `/health`/`initialize` 探针、不托管 `device-mcp`。
  - [cmd/device-service/main.go:36-118](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L36-L118)、[:132-135](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L132-L135)、[:151-157](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L151-L157)、[:177](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L177) 与 [internal/httpapi/server.go:85-97](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/httpapi/server.go#L85-L97)：已有退出码 `2`（配置/策略）、`3`（`flock` 锁竞争）、`4`（`store` 目录不可用）、`5`（`android` 初始化或 `shizuku.Listen` 失败），但 `net.Listen("tcp", ...)` 深藏在异步 goroutine `server.ListenAndServe()` 内，绑定失败时仅记 `service.serve_failed` 后走完收尾返回 **`0`**！
  - [cmd/device-mcp/main.go:88-90](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L88-L90)、[:144-148](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L144-L148)：已有同步 `net.Listen` 失败退出码 `4`（`2` 配置、`3` 工具注册），但 `device-mcp` 尚未生成自身 `instance_id`，无就绪 JSON 回执，亦无 `--watch-stdin-eof`。
- **Web UI 与脱敏缺口**：
  - [UiSnapshotCodec.java:70-117](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java#L70-L117)、[ControlBridge.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlBridge.java)、[Home.tsx:241-248](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/web/src/Home.tsx#L241-L248)、[types.ts:51-134](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/web/src/bridge/types.ts#L51-L134) 完全缺少 Shizuku 层/双 Go 托管状态投影、HTTP-MCP/裸 HTTP 接入卡片、默认隐藏 `access_token` 查看/复制及「关闭后台」入口；[UiSnapshotMapper.java:71-74](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java#L71-L74) 只脱敏 `connection.json` 与 `control_token`，未覆盖 `self-deploy/`、`mcp-config.json`、`agent_token`、`mcp_token`、`access_token`、`internal_token` 与 `shizuku.token`。

### 1.3 为什么直觉会出错

1. **不能在正式包保留双轨兼容或退回 `debug.keystore`**：保留 `external_root`、`ShizukuDevelopment` 与 `debug.keystore` 会使签名身份、配置来源与清单校验长期处于“双份语义”；对外部用户交付必须使用仓库外正式 release keystore 配合 `debuggable="false"`，并用单 APK 单一运行时彻底收敛配置与故障面。
2. **不能只靠 `Process.isAlive()` 或端口 TCP 可连判进程就绪**：旧进程或第三方应用可能已占住 `18880`/`18882`；必须同时验证本次 `Process` 存活、`net.Listen()` 后 `stdout` 单行 JSON 就绪回执、`/health` 实例 ID/版本与 `POST /mcp` `initialize` `serverInfo`。
3. **不能用 Java 线程池调 Linux `PR_SET_PDEATHSIG` 替代管道保活**：Java 执行器线程回收会在父进程存活时误杀 Go 子进程；由 `ControlService` 主托管实例持有独占写端管道配合 Go `--watch-stdin-eof` 才能确保仅在受控关停或 App 进程死亡时触发退出。
4. **不能把 `access_token` 放进每秒推送的 `Snapshot` 或 `runtimeSummary()`**：秒级广播快照与剪贴板摘要一旦夹带令牌就会跨越权限与日志边界；只能通过点按查看按需单次下发或原生 `EXTRA_IS_SENSITIVE` 剪贴板写入。

---

## 2. 目标与非目标

### 目标
1. **纯单 APK 自部署与正式发布签名**：正式 `control.apk` 仅保留 `self_deploy` 单一运行模式，设 `android:debuggable="false"`、仅 `arm64-v8a`、`android:extractNativeLibs="true"`、`zipalign -P 16`，内嵌双 Go（`STORED`）、`u2.jar`、`applist.dex` 与 `assets/self-deploy/manifest.json`，**取消 APK 体积门禁**；使用仓库外独立正式 release keystore 签名（未提供即构建失败），公开证书 SHA-256 指纹固定入库并由 `scripts/verify-manifest.ps1` 强校验。
2. **彻底清除双轨与历史开发态**：删除 `external_root`、`files/runtime-mode.json`、`files/connection.json` 旧兼容、`ShizukuDevelopment`/`ShizukuDevelopmentConfig`/`files/shizuku-development.json`/`files/shizuku-runtime/`/`-ShizukuDevelopment`、`RootDisplayMain.java`（保留并整理共享虚拟屏连接类）、`android-control/runtime-probe/`、`scripts/deploy.ps1`、`scripts/service.sh`、`scripts/verify-p3.ps1`、`scripts/verify-p4.ps1`、`scripts/verify-m5.ps1` 与外置 6 件套。
3. **砍掉 MCP `stdio` 与 `build/device-mcp.exe`**：`cmd/device-mcp` 与 `internal/mcp` 移除 `stdio` 传输与 `internal/mcp/stdio_test.go`，`scripts/mcp-probe` 移除 `stdio` 路径；Windows 主机端仅以同一源码提交构建替换 `build/mcp-probe.exe`（经 `adb forward` 远程验收手机 `18882`）。
4. **极简两令牌与一键重新生成**：对外唯一 `access_token`（64 位小写 hex）用于 HTTP-MCP（`18882/mcp`）与裸 HTTP（`18880/api/*`）；对内唯一 `internal_token`（64 位小写 hex）用于 `/v1/control/*` 与同 UID `AF_UNIX` 桥接，严禁内外令牌相同。首次在 `files/self-deploy/` 单一写者原子生成，普通重启与同签名覆盖升级复用；并支持用户在接入卡片经二次确认后**一键重新生成新 `access_token`**（保留 `internal_token`、账本与消息，先撤权停双进程再原子替换并重启，旧令牌立即失效）。
5. **受控双 Go 托管与前端分离控制**：实现 `background_wanted`、`START_STICKY` 自检、独占保活管道、`--watch-stdin-eof`、`device-service` 同步 `net.Listen()` 与退出码 `6`、两进程 `stdout` 就绪回执、`/health` + `initialize` 校验、单角色指数退避（`1s→2s→4s→8s→15s`，5 次故障态）、`ACTION_SHUTDOWN_BACKGROUND` 有界停服与 `ACTION_ROTATE_ACCESS_TOKEN` 原子轮换，以及分层展示、接入卡片、按需脱敏查看/复制/一键重新生成与清晰区分「停止操作」和「关闭后台」。
6. **版本推进**：`contract_version` 维持 **`37`**，`release_version` 升至 **`0.45.0`**，`android_version_code` 升至 **`47`**。

### 非目标与后续演进边界
1. **Go 内部 `backend="adb"` 暂留**：07 不删除 `cmd/device-service` 的 `backend="adb"` 分支及 [internal/android/](../../../../internal/android/) 既有 ADB 代码与单测（包括 `helper.go:14` 等单测支撑常量），保证 `internal/engine` 与 `internal/android` 既有单测零重写；正式单 APK 永远只生成 `backend="shizuku"`。
2. **04–06 历史未测项与偶发项不纳入 07 实施范围**：见 §8.1 与 §9.1，登记沿用 04–06 原单测与验证记录证据边界。
3. **`docs/` 正式文档同步不在 07 实现提交修改**：见 §6.5，留给后续独立文档提案统一完成并通过第 15 条审计。
4. **界面做轻**：不提供模式切换 UI、手填自定义令牌输入框或 `allowed_origins` 编辑器（固定 `[]`）；不做多架构 ABI、跨设备公网暴露或非 Android 16 兼容承诺。
5. **明确列出的三项后续独立演进提案**：
   - **后续提案 A（Shizuku Root 模式）**：同一单 APK 接入 Shizuku Root 模式（识别 UID `0`、开放 `shell(root=true)` 等 root 能力并在已 root 红米实机验收）。
   - **后续提案 B（ADB 残留彻底清理）**：在确认不再需要之后，彻底删除 Go 内部 `backend="adb"` 分支及对应旧 ADB/root 测试。
   - **后续提案 C（正式文档统一同步与审计）**：集中同步全部受影响的 `docs/*.md`（涵盖 04、06 延后项与 07 全部变更）并通过 AGENTS.md 第 15 条独立只读文档审计。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保留双轨 + 外置 6 件套 + `stdio` | 继续维护 `external_root`/`ShizukuDevelopment`/root 脚本/4 枚令牌/`device-mcp.exe` | 构建、校验、UI 与用户接入高度分裂，无法面向外部用户单 APK 交付 | 清单与源码漂移、用户误配 4 枚令牌、旧开发签名污染正式升级链 |
| R2 激进收口纯单 APK + 两令牌 + 纯 HTTP-MCP | 单 APK 内嵌双 Go 与固定制品，正式独立签名，删除双轨与 `stdio`，`ControlService` 保活管道托管双进程，对外只给 1 枚 `access_token` | 首次切换正式签名须在用户授权下卸载旧开发包；须同步调整 `device-service`/`device-mcp` 令牌校验与 `mcp-probe` | 正式 keystore 未传入导致发布失败（预期快速阻断）；旧开发包未退场导致签名冲突 |
| R3 子进程脱离 App 常驻 | Go 进程脱离 `ControlService` 长期后台驻留 | App 退场后仍占端口与设备，违背“唯一监督者”与系统回收语义 | 失主进程与旧会话残留并发接管，无法保证退出收敛 |

选定 **R2**。不选 R1 因外部用户只接受零电脑依赖的单 APK、单接入令牌与统一 HTTP-MCP 入口；不选 R3 因无法在用户强停或 App 崩溃后收敛孤儿进程与端口归属。

---

## 4. 判据

### 4.1 APK 结构、正式签名、清单与无体积上限

1. **唯一发布单位**：`build/release/` 仅产出且只要求 **`control.apk`** 与 **`build/release/manifest.json`**。彻底删除 `scripts/deploy.ps1`、`scripts/service.sh`、`scripts/verify-p3.ps1`、`scripts/verify-p4.ps1`、`scripts/verify-m5.ps1` 与 `android-control/runtime-probe/`。
2. **正式 APK 内部结构**：
   - 合并单包声明（以原 [shizuku/src/main/AndroidManifest.xml](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/shizuku/src/main/AndroidManifest.xml) 为基础合入主包）：`android:debuggable="false"`、`android:extractNativeLibs="true"`、保留 Shizuku `API_V23` 权限、`V3_SUPPORT="true"` 与固定 authority `com.mobileuse.vnext.shizuku` 的 `ShizukuProvider`，且受 `scripts/generate-version.ps1` 同步 `android:versionCode="47"` 与 `@string/app_version`（`0.45.0`）。
   - `lib/arm64-v8a/libdevice_service.so` 与 `lib/arm64-v8a/libdevice_mcp.so`（均 `NoCompression`/`STORED`，仅 `arm64-v8a`），打包前执行 `zipalign -f -P 16 4`（16 KiB 页对齐）。
   - `assets/shizuku/u2.jar` 与 `assets/shizuku/applist.dex`（分别与 `U2JarSHA256`、`AppListDexSHA256` 完全一致；`shellrunner.sh` 已内嵌在 `device-service` 内，不另打包）。
   - `assets/self-deploy/manifest.json`（构建期在暂存目录 `build/work/assets/` 生成，不污染源码树）：记录 `release_version`、`contract_version`、`android_version_code`、`abi: "arm64-v8a"`、`tool_catalog.{count,sha256}` 以及 `libdevice_service.so`、`libdevice_mcp.so`、`u2.jar`、`applist.dex` 四项的 `name`/`bytes`/`sha256`。
   - **取消 APK 体积门禁**：移除 [android-control/build.ps1:538-540](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/build.ps1#L538-L540) 的 512 KiB 限制且不设新的 APK 体积上限，保留全部完整性、哈希、`-c -P 16` 对齐、精确 native 条目（恰好 2 个）与 `debuggable=false` 断言。
3. **独立正式 release keystore 与证书指纹强校验**：
   - 正式构建默认读取用户级环境变量 **`MOBILE_USE_RELEASE_KEYSTORE`**（指向仓库外 PKCS12 正式签名库）、**`MOBILE_USE_RELEASE_KEY_ALIAS`**（固定为 `mobile-use-release`）与 **`MOBILE_USE_RELEASE_KEYSTORE_PASS`**（签名时经 `apksigner --ks-pass env:MOBILE_USE_RELEASE_KEYSTORE_PASS --key-pass env:MOBILE_USE_RELEASE_KEYSTORE_PASS` 读取，口令不进进程命令行、不入库、不硬编码）；亦允许脚本参数显式覆盖路径与 alias。**缺失任一签名要素或文件不存在立即失败，严禁静默退回 `debug.keystore`**。
   - 本次已在本机仓库外生成正式 release keystore，其公开证书 SHA-256 指纹已锁定为 **`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`**（64 位小写 hex，仅公钥摘要）。07 实施第 1 步将其写入独立仓库文件 **`release/release-signing.json`**（`{"android_signing_cert_sha256":"85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7"}`，保持 `release/versions.json` 专注三项版本源，遵守硬约束 #13）及 `build/release/manifest.json` 的 `android.signing_cert_sha256`；`scripts/verify-manifest.ps1` 调用 `apksigner verify --print-certs` 提取实际证书 SHA-256 与清单及 `release/release-signing.json` 三方比对一致。
   - 旧开发包退场规则：不兼容 `debug.keystore`；仅在首次切入 07 正式签名前经用户显式授权执行一次旧开发包退场卸载；自 07 首版正式包起终身同正式签名无卸载覆盖升级。

### 4.2 极简两令牌与 `files/self-deploy/` 原子配置

彻底删除 `external_root`、`files/runtime-mode.json`、`files/connection.json` 旧读取路径、`ShizukuDevelopmentConfig`、`files/shizuku-development.json` 与 `files/shizuku-runtime/`。正式运行目录固定为 App 私有的 `files/self-deploy/`（目录权限 `0700`）：

| 路径 | 写入者/使用方 | 内容与令牌约束 |
| --- | --- | --- |
| `files/self-deploy/config.json`（`0600`） | App 生成；`device-service` 读取 | `backend="shizuku"`、`server={host:"127.0.0.1", port:18880}`、`state_dir=".../files/self-deploy/state"`、`u2_jar_path`/`applist_dex_path` 指向 `files/self-deploy/artifacts/{u2.jar,applist.dex}`、`shizuku={socket_path:".../files/self-deploy/control.sock", token:<internal_token>, timeout_seconds:8}`、`tokens={agent:<access_token>, control:<internal_token>}`。 |
| `files/self-deploy/mcp-config.json`（`0600`） | App 生成；`device-mcp` 读取 | `service={base_url:"http://127.0.0.1:18880", agent_token:<access_token>}`、`transport="http"`、`http={listen:"127.0.0.1:18882", token:<access_token>, allowed_origins:[]}`。 |
| `files/self-deploy/connection.json`（`0600`） | App 生成；`ControlService` 读取 | `base_url="http://127.0.0.1:18880"`、`token=<internal_token>`。 |
| `files/self-deploy/artifacts/` | App 按嵌入清单释放与校验 | 解压并验证 `u2.jar` 与 `applist.dex` 的 bytes 与 SHA-256，与 `assets/self-deploy/manifest.json` 一致后原子发布。 |
| `files/self-deploy/state/`（`0700`） | `device-service` 独占 | `device-service.lock`、`recovery-ledger.json`、`messages.json`。普通重启与同签名覆盖升级完整保留。 |

令牌生成与校验硬判据：
- 两枚令牌均为 `SecureRandom` 生成的 **64 位小写十六进制**，且 **`access_token != internal_token`**。
- **放宽 Go 内部同名校验**：
  - [cmd/device-mcp/config.go:86-91](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/config.go#L86-L91) 与 [scripts/mcp-probe/config.go:135-137](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/scripts/mcp-probe/config.go#L135-L137) 允许 `http.token == service.agent_token`（两者均承载 `access_token`）。
  - [cmd/device-service/config.go:89-92](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/config.go#L89-L92) 允许 `shizuku.token == tokens.control`（两者均承载 `internal_token`），但**继续强校验 `tokens.control != tokens.agent` 且 `shizuku.token != tokens.agent`**，确保内部控制通道与 `notify` 边界不被外部令牌越权调用。
- 配置与制品原子发布：在 `ControlService` 唯一写者监督线程中先检查既有合法 `files/self-deploy/{config.json,mcp-config.json,connection.json}`（解析有效、端口合法、两枚令牌合法且互异、路径指向 `files/self-deploy/`）；若均有效则复用现有两枚令牌（仅在缺失或版本/制品更新时重释并校验 `artifacts/`）；仅当首次安装或尚未建立有效整组配置时生成新两枚令牌，先写临时文件 + `fsync` 再逐一原子重命名；半写失败保留上次有效组或报受控配置故障，不混组启动。
- **一键重新生成对外 `access_token`（`ACTION_ROTATE_ACCESS_TOKEN`）**：
  - 仅轮换对外 `access_token`（`SecureRandom` 新 64 位小写十六进制，强校验 **`new_access_token != old_access_token && new_access_token != internal_token`**）；保持 `internal_token`、`files/self-deploy/connection.json` 与 `files/self-deploy/state/`（账本、消息）不变。
  - 由 UI 侧二次确认弹窗防误触，通过 `startService()` 或进程内派发给 `ControlService` 唯一监督者串行执行（仅在 `background_wanted == true` 且非停服中受理；并发重复点击合并为单次）：① 先经 `stopWorker` 发起有界撤权（`2s` 上限）并释放 `displays`（不遗留阻塞重启的 `stopPending=true`）；② 依次关闭 `device-mcp`（`3s` + `destroyForcibly`）与 `device-service`（`6s` + `destroyForcibly`）保活写端，确保持有旧令牌的监听实例彻底退出；③ 单写者以临时文件 + `fsync` + 原子重命名同步更新 `config.json` 与 `mcp-config.json`（任一失败保留旧配置组并报受控错误，不半写重启）；④ 复验当前仍为同一托管代次且 `background_wanted == true`（若轮换期间用户触发了「关闭后台」则服从关闭意图不再拉起），按序重启 `device-service` → `device-mcp` 并携带**新 `access_token`** 通过 `/health` 与 `POST /mcp` `initialize` 探针。

### 4.3 进程监督、保活管道、退出码与就绪探针

1. **`background_wanted`、Android 16 前台边界与单实例合并**：
   - `MainActivity` 启动设持久化 `background_wanted=true`（调用 `startForegroundService(ACTION_START)` 前必须先执行**同步 `commit()`** 落盘 `SharedPreferences("control-lifecycle")`，杜绝 `apply()` 异步竞态）并向 `ControlService` 合并提交启动检查；重复打开、页面重建与授权返回均合并到当前监督轮。
   - 触发 `ACTION_SHUTDOWN_BACKGROUND` 必须走 **`startService()`**（严禁走 `startForegroundService()`）或进程内直接派发。
   - `ControlService.onCreate` 优先读取持久化 `background_wanted`：若为 `false`（如系统 `START_STICKY` 残留重建场景），**跳过 `startForeground()`、`WakeLock`、`VirtualDisplayRenderer`、悬浮窗、`tick` 与 `SelfDeploySupervisor` 初始化**，并在 `onDestroy()` 中对上述字段做空安全保护；`onStartCommand` 在 `intent == null` 或 `!background_wanted`（且非显式 `ACTION_START`）时立即 `stopSelf()` 并返回 `START_NOT_STICKY`，严禁拉起任何 Go 进程，同时避免 Android 16 触发 `ForegroundServiceDidNotStartInTimeException`。
2. **独占保活管道与 `--watch-stdin-eof`**：
   - 两 Go 二进制新增 CLI 标志 `--watch-stdin-eof`（默认 `false`）。启用后在后台协程阻塞读取 `os.Stdin`：收到 `io.EOF` 或管道错误即取消主 `ctx`，复用与 `SIGTERM` 完全相同的有界优雅退出链（`device-service` 含 4s `StopU2` + `eng.Shutdown` 落盘、`device-mcp` 含 `httpServer.Shutdown`）。**绝不从 Java 线程池调用 `PR_SET_PDEATHSIG`**。
   - `ControlService` 为每个拉起的子进程持有唯一 `Process` 的 stdin 写端（`OutputStream`），仅在受控停服或角色重启时显式关闭；App 进程被 `SIGKILL` 强杀时内核自动关闭写端，两个 Go 进程在毫秒级收到 `EOF` 优雅退场。
3. **Go `net.Listen()` 同步化、退出码分流与单行 JSON 就绪回执**：
   - 拆分 [internal/httpapi/server.go:85-97](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/internal/httpapi/server.go#L85-L97) 为同步 `Listen()` + `Serve(listener)`，修复 [cmd/device-service/main.go:153-157](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L153-L157)、[:177](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-service/main.go#L177) 端口绑定失败静默返回 `0` 的缺陷：**同步 `Listen()` 失败**清理资源后返回独立结构性退出码 **`6`**（避开既有的 `2` 配置/策略、`3` `flock`、`4` `store`、`5` `android`/`shizuku.Listen`，不重试）；**运行期 `Serve(listener)` 意外退出**（非 `http.ErrServerClosed`）记 `service.serve_failed` 并完成优雅停服后返回 **`1`**（可恢复，允许按退避重启）。
   - `device-mcp` 延续同步 `net.Listen` 失败退出码 **`4`**、运行期 `Serve` 异常返回 **`1`**（[cmd/device-mcp/main.go:144-158](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/cmd/device-mcp/main.go#L144-L158)），并在去除 `stdio` 后使 `loadConfig` 只接受 `transport == "http"`、无条件强校验 `validateHTTP`/`validateOrigin`，CLI `-transport` 传 `"stdio"` 或非 `"http"` 时退出码 `2` 拒绝。
   - 两进程在 `net.Listen()` 成功后（`device-service` 此时已先后持锁并完成 `shizuku.Listen`），向 `stdout` 写入**唯一一行**受控 JSON 就绪回执（不走 `eventlog`，严禁含令牌或文件路径；`device-mcp` 启动时生成自身 UUID 作为 `instance_id`）：
     ```json
     {"ready":true,"role":"device-service","instance_id":"<uuid>","pid":12345,"listen":"127.0.0.1:18880","release_version":"0.45.0","contract_version":"37"}
     ```
     （`device-mcp` 的 `role` 为 `"device-mcp"`、`listen` 为 `"127.0.0.1:18882"`。）
4. **Java 监督者同步校验、快速收敛与退避**：
   - 单进程就绪等待上限 **`8s`**（超时未收到合法回执与探针通过即关闭写端 + 强杀并计入本角色失败）。
   - 必须同时满足四项证据才判就绪：`Process.isAlive()`、读取到匹配 `role`/`listen` 的 `stdout` JSON 就绪回执、`/health`（`status=="ok"`、`service_instance_id == receipt.instance_id`、`release_version == 0.45.0`、`contract_version == "37"`）与 `POST http://127.0.0.1:18882/mcp` `initialize` 探针：
     - **不发 `MCP-Protocol-Version` 请求头**（避免 `go-sdk` 触发 `400`）；
     - 必带 `Content-Type: application/json`、`Accept: application/json, text/event-stream`、`Authorization: Bearer <access_token>`，不带 `Origin`；
     - 兼容解析 `text/event-stream` 的 `data: ` 行与 `application/json`，核验 `result.serverInfo.name == "mobile-use-vnext"` 与 `result.serverInfo.version == "0.45.0"`。
   - **快速收敛不重试码**：`device-service` 退出码 `2`/`3`/`4`/`5`/`6`，`device-mcp` 退出码 `2`/`3`/`4` → 立即进入受控结构性故障态，**不盲目循环重试**。
   - **可恢复异常退出退避**：非上述结构码（含退出码 `1`、`0` 意外退出或信号异常终止）按角色独立指数退避 **`1s → 2s → 4s → 8s → 15s`**；单角色连续 5 次失败进入明示故障态（`failed`），待用户重开 App 或点击页面「重试」复位计数器再启。角色就绪后持续正常存活超过稳定阈值（如 `30s`）清零连续失败计数。
   - 顺序与隔离：先保证 `device-service` 就绪，再拉起 `device-mcp`；`device-mcp` 运行中 `device-service` 短暂退出重启时，`device-mcp` 可继续监听并在服务恢复后重用原 `access_token`。

### 4.4 关闭、故障与恢复矩阵

| 场景 | 判据 |
| --- | --- |
| 退到桌面、划掉最近任务 | `ControlService` 前台服务与 `background_wanted=true` 维持时两进程继续；会话可用性由引擎实时判定；ColorOS 16 双电池策略实际表现按 §8.2 分开记录。 |
| 仅 `device-mcp` 退出 | 仅按该角色独立退避补启 `18882/mcp`（端口与 `access_token` 不变）；Go 引擎会话不受影响。 |
| `device-service` 退出 | 旧引擎实例终止；按原 `files/self-deploy/state/` 重启并恢复账本与消息存储；待 Shizuku 桥重连后可开始新会话。 |
| Shizuku 停止或授权丢失 | 04/05 桥接撤权与重绑机制照常工作；双 Go 服务可继续报告状态与 `/health`，不自动重放旧命令。 |
| App 进程被 `SIGKILL` | 内核关闭两个保活管道写端，两 Go 进程读 `EOF` 走优雅退出并释放端口；若系统按 `START_STICKY` 重建 `ControlService`，先查 `background_wanted` 后决定延续恢复或立即 `stopSelf()`。 |
| 用户点击「停止操作」（STOP） | 走既有 `stopWorker` 独立链路撤销当前会话并清显示/收尾；`background_wanted` 保持 `true`，双 Go 进程继续待命。 |
| 用户点击「关闭后台」（`ACTION_SHUTDOWN_BACKGROUND`） | 仅以 `startService()` 或进程内派发：① 主线程同步 `commit()` `background_wanted=false`、递增托管代次（作废一切待执行退避/重启与迟到回调）、立即释放 `displays`；② 在独立停服工作线程执行：递增并持久化新 `stopSeq`，经 `stopWorker` 发起有界 `client.stop` 撤权当前会话（等待上限 **`2s`**，超时不阻塞后续停服，且不遗留阻塞下次重开的 `stopPending=true`）；③ 关闭 `device-mcp` 保活写端（等 **`3s`** + `destroyForcibly` 兜底）；④ 关闭 `device-service` 保活写端（等 **`6s`**，为 Go 内 `4s` `StopU2`+落盘留足余量 + `destroyForcibly` 兜底）；⑤ 异步解绑 Shizuku、释放 `WakeLock`/渲染器/悬浮窗、`stopForeground(STOP_FOREGROUND_REMOVE)` 并 `stopSelf()`。 |
| 用户点击「重新生成密钥」（`ACTION_ROTATE_ACCESS_TOKEN`） | 经 UI 二次确认后在后台工作线程串行执行：先撤权当前会话（`2s`）并释放显示 → 依次关 `device-mcp`（`3s`）与 `device-service`（`6s`）确保旧令牌实例退出 → 单写者原子替换 `config.json` 与 `mcp-config.json` 中的 `access_token`（保留 `internal_token` 与 `state/`）→ 复验 `background_wanted == true` 且未被停服代次取代后按序重启双进程；旧令牌立即在 `18882/mcp` 与 `18880/api/*` 均失效（`401`），前端自动收起明文恢复遮罩。 |
| 手机重启或同签名覆盖升级 | `files/self-deploy/`（两令牌、账本、消息）与 `SharedPreferences` 保留；重启后用户重开 Shizuku 与 App，同签名覆盖升级后打开 App 按新包校验制品并复用原配置恢复。 |

### 4.5 HTTP-MCP 去 `stdio`、极简接入卡片与主机交付范围

1. **移除 `stdio` 与 `device-mcp.exe`**：`cmd/device-mcp` 与 `internal/mcp` 移除 `stdio` 传输、删除 `internal/mcp/stdio_test.go`；`scripts/mcp-probe` 移除 `-transport stdio` 与依赖拉起本地 `build/device-mcp.exe` 的 `-transport http` 子进程模式（`scripts/mcp-probe/main.go:157-175`），仅保留 `http-remote`（默认）、`p-recovery` 与 Go 内存单测，并移除对 `build/device-mcp.exe` 的构建/默认引用。
2. **调整 `AGENTS.md` 第 19 条 07 交付范围**：Windows 主机端**不再构建与交付 `build/device-mcp.exe`**，仅以同一干净源码提交构建并原子替换 **`build/mcp-probe.exe`**（纯 HTTP-MCP 远程探针，通过 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882` 对接手机服务与 HTTP-MCP）。后续主机侧 Agent 统一经 `adb forward` 连手机 HTTP-MCP（`18882/mcp`）或裸 HTTP（`18880`）。
3. **Web UI 分层展示、接入卡片布局与脱敏隐私边界**：
   - **三层状态清晰分离**：`control.availability`（`can_start`）继续作为唯一的引擎准入层，不将 Shizuku 或双 Go 进程态混写成引擎态。`Snapshot` 新增受控 `selfDeploy` 投影：Shizuku 授权/UserService/桥接状态（含去授权动作）+ 双 Go 角色托管状态（`starting`/`running`/`backoff`/`failed`/`stopped`、重试次数、受控故障码、手动重试按钮与 `rotating` 轮换中状态）+ 接入元数据（HTTP-MCP `http://127.0.0.1:18882/mcp`、裸 HTTP `http://127.0.0.1:18880`，**不含令牌**）。
   - **主页「接入信息」极简卡片（位置固定）**：在 [Home.tsx:221-239](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/web/src/Home.tsx#L221-L239) 中固定置于**「Agent 消息」卡片（`:221-234`）下面、「运行详情」入口（`:235-239`）上面**，直接在主页展示，无需翻进深层抽屉。卡片顶部展示服务运行状态徽标，内部包含两行回环入口（`HTTP-MCP` `http://127.0.0.1:18882/mcp` 与 `裸 HTTP` `http://127.0.0.1:18880`，均配一键「复制」分别调用 `ControlBridge.copyMcpUrl()` / `ControlBridge.copyHttpUrl()`）及接入密钥行（默认遮罩显示 `••••••`），并提供三个并列动作按钮：
     1. **「查看 / 隐藏」**：点「查看」调用 `ControlBridge.requestAccessToken()`，由原生侧经 `ControlUI` 单次按需下发 64 位明文至页面内存并切为「隐藏」；点「隐藏」、切走路由或页面不可见（`visibilitychange`/退后台）时前端立即清空内存明文并恢复 `••••••`。
     2. **「复制」**：无需先点「查看」，直接调用 `ControlBridge.copyAccessToken()` 写入原生剪贴板并标记 `ClipDescription.EXTRA_IS_SENSITIVE = true`（Android 16 剪贴板气泡自动打码），轻提示“已复制接入密钥”。
     3. **「重新生成」**：点击先弹出二次确认框（提示“当前活动会话将被中止，原有密钥立即失效，所有已连接 Agent 需更换新密钥”）；确认后调用 `ControlBridge.rotateAccessToken()`，前端立即清空已展开明文回遮罩并将按钮置禁用“重置中…”态防重复点击，轮换完成且双进程就绪后轻提示“已生成新接入密钥”，用户可直接点「复制」或「查看」获取新密钥。
   - **严禁泄露**：`access_token` 与 `internal_token` 严禁进入每秒推送的 `Snapshot`、`UiSnapshotCodec.runtimeSummary()` 或任何日志；同步在 [UiSnapshotMapper.redactDiagnosticText](https://github.com/malyjacob/mobile-use-vnext/blob/874ecc682eefab031fedcd5551a5b7ed8b56daef/android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java#L71-L74) 补全对 `self-deploy/`、`mcp-config.json`、`agent_token`、`mcp_token`、`access_token`、`internal_token` 与 `shizuku.token` 的脱敏规则。
   - **停止操作 vs 关闭后台视觉分离**：底栏 `stop-dock` 主动作维持「停止操作（STOP 当前会话）」（运行中只中止会话，双进程与密钥继续在线）；「关闭后台（`ACTION_SHUTDOWN_BACKGROUND`，停双进程与前台服务）」置于独立次要入口（运行详情抽屉或主页次级区，并在 `activity_main.xml` 原生兜底壳同样区分），防止误触把后台整个关掉。

---

## 5. 算法

```text
MainActivity.onCreate / onStart:
  commitSync(background_wanted = true)   // 先同步 commit()，再拉起前台服务
  submitCoalescedStart(ACTION_START)

ControlService.onCreate:
  if !readPersistedBoolean(background_wanted):
    skipStartForegroundAndHeavyInit()    // 避免非必要组件初始化与 onDestroy 空指针
    return
  startForeground(...) + initRendererDisplaysOverlaysAndTick()

ControlService.onStartCommand(intent):
  if intent == null || (!readPersistedBoolean(background_wanted) && intent.action != ACTION_START):
    stopSelf()
    return START_NOT_STICKY
  if intent.action == ACTION_SHUTDOWN_BACKGROUND:
    commitSync(background_wanted = false)
    gen = ++supervisionGen               // 作废所有退避定时与旧代次回调
    displays.release()                   // 主线程立即释放显示，不阻塞 UI
    shutdownWorker.execute(() -> {
      awaitStopWorkerBounded(timeout = 2s)     // 递增 stopSeq 撤权；不遗留阻塞下次启动的 stopPending
      stopRole("device-mcp", wait = 3s)        // close keepalive stdin -> wait -> destroyForcibly
      stopRole("device-service", wait = 6s)    // close keepalive stdin -> wait(含4s StopU2+落盘) -> destroyForcibly
      shizukuSession.shutdownAsync()
      main.post(this::stopForegroundAndSelf)
    })
    return START_NOT_STICKY
  if intent.action == ACTION_ROTATE_ACCESS_TOKEN:
    if rotationInFlight: return START_STICKY
    rotationInFlight = true
    gen = ++supervisionGen               // 隔离旧退避定时；若期间发生 SHUTDOWN 会再次递增使本轮失效
    displays.release()
    supervisorWorker.execute(() -> {
      try {
        awaitStopWorkerBounded(timeout = 2s)
        stopRole("device-mcp", wait = 3s)
        stopRole("device-service", wait = 6s)
        rotateAccessTokenAtomic()        // SecureRandom 新 64hex (!= old && != internal); fsync+rename config & mcp-config
        if gen == supervisionGen && readPersistedBoolean(background_wanted):
          resetBackoffAndEnsureStarted(gen)    // 按序拉起 service -> mcp 并用新 access_token 过双探针
      } finally {
        rotationInFlight = false
        main.post(this::publishStateAndMaskTokenUi)
      }
    })
    return START_STICKY
  dispatchAction(intent)                 // START / STOP / REFRESH / SELECT_PRIMARY / SELECT_VIRTUAL / SHOW_PREVIEW
  supervisor.ensureStarted(gen)
  return START_STICKY

Supervisor.tick(gen):
  if gen != supervisionGen || !background_wanted: return
  // 1. 核验嵌入式 manifest & 释放校验 artifacts/{u2.jar,applist.dex}
  // 2. 单写者原子加载或首次生成 files/self-deploy/{config.json,mcp-config.json,connection.json}
  // 3. 按序监督 device-service (18880) -> device-mcp (18882):
  //    a) 已运行则检查 Process.isAlive(); 异常退出读取 exitCode:
  //       - 若属于不可重试结构码 (service: 2..6; mcp: 2..4) -> 状态置 failed(structural)
  //       - 否则（含退出码 1 与意外终止）failures++；若 failures >= 5 -> failed(exhausted)；否则 [1,2,4,8,15]s 退避
  //    b) 未运行且无退避阻断 -> 启动子进程 (-config <cfg> --watch-stdin-eof) 并持独占 stdin 管道写端:
  //       - 8s 预算内读取 stdout 首行 JSON 回执 + 探针 (/health 或 /mcp initialize)
  //       - 任一项超时/不匹配 -> 关闭写端 + destroyForcibly + 计一次失败并进退避
```

时间轴与“永远返回什么”：
- **启动/重建**：未授权 Shizuku 时两进程仍可启动并返回受控状态（`/health` `200`、`status` `can_start=false`）；用户取消或系统 `START_STICKY` 重建在 `background_wanted=false` 下**永远直接退出而不重启 Go**。
- **单点失效**：`device-mcp` 崩溃只影响 `18882/mcp` 且在 `1s` 首次退避内恢复；`device-service` 退出后 `device-mcp` 调后端返回受控 `service_unavailable`，待服务按原 `state/` 重启并恢复账本后再接新 `start`。
- **停服超时**：`ACTION_SHUTDOWN_BACKGROUND` 中 `stopWorker` 等待 `2s` 超时时记录事件但不阻塞停服，继续关闭两个保活管道并在 `3s`/`6s` 到期后强制回收子进程与 `stopSelf()`，**永远不卡死停服按钮**。

---

## 6. 实现方案

### 6.1 接口与文件

| 模块/文件 | 改动内容 |
| --- | --- |
| [release/versions.json](../../../../release/versions.json)、`release/release-signing.json`、[scripts/generate-version.ps1](../../../../scripts/generate-version.ps1) | `release_version` → `"0.45.0"`、`android_version_code` → `47`、`contract_version` 维持 `37`；更新单一官方 AndroidManifest 版本同步；新建 `release/release-signing.json` 写入已锁定的官方证书 SHA-256 公钥指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。 |
| [android-control/build.ps1](../../../../android-control/build.ps1)、[scripts/build-release.ps1](../../../../scripts/build-release.ps1)、[scripts/verify-manifest.ps1](../../../../scripts/verify-manifest.ps1) | 取消 `-ShizukuDevelopment` 双轨与 512 KiB 体积上限；合入单 APK 构建流程（`debuggable="false"`、`extractNativeLibs="true"`、STORED 双 `.so`、`zipalign -P 16`、`u2.jar`/`applist.dex` 与暂存生成的 `assets/self-deploy/manifest.json`）；强制从环境变量 `MOBILE_USE_RELEASE_KEYSTORE`/`MOBILE_USE_RELEASE_KEY_ALIAS`/`MOBILE_USE_RELEASE_KEYSTORE_PASS`（或显式参数）读取仓库外正式 release keystore（缺失直接失败）；`build-release.ps1` 仅保留 `control.apk` + `manifest.json`（含 `signing_cert_sha256`）；`verify-manifest.ps1` 强验 `apksigner` 证书指纹、嵌入条目、哈希、对齐与 `debuggable=false`。 |
| [scripts/build-host-tools.ps1](../../../../scripts/build-host-tools.ps1) | 移除 `device-mcp.exe` 构建与 `-version` 检查，仅构建替换 `build/mcp-probe.exe`；更新 `Test-PhoneManifestCompanion` 适配手机单 `control.apk` + 证书指纹清单。 |
| 删除历史脚本与临时目录 | 删除 `scripts/deploy.ps1`、`scripts/service.sh`、`scripts/verify-p3.ps1`、`scripts/verify-p4.ps1`、`scripts/verify-m5.ps1`、`android-control/runtime-probe/`、`RootDisplayMain.java`（保留并整理共享 `RootDisplayConnection.java` 等）、`ShizukuDevelopment.java`、`ShizukuDevelopmentConfig.java`。 |
| [cmd/device-service/main.go](../../../../cmd/device-service/main.go)、[config.go](../../../../cmd/device-service/config.go)、[internal/httpapi/server.go](../../../../internal/httpapi/server.go) | 新增 `--watch-stdin-eof`；拆分同步 `Listen()` 并修复 HTTP 绑定失败返回 `0` 隐患，分配退出码 **`6`**（运行期 `Serve` 异常返回 **`1`**）；监听后向 `stdout` 输出单行 JSON 就绪回执；放宽 `shizuku.token == tokens.control` 并保持与 `tokens.agent` 互斥；`backend="adb"` 分支及 `internal/android/` 既有 ADB 代码/单测保持不动。 |
| [cmd/device-mcp/main.go](../../../../cmd/device-mcp/main.go)、[config.go](../../../../cmd/device-mcp/config.go)、[internal/mcp/](../../../../internal/mcp/)、[scripts/mcp-probe/](../../../../scripts/mcp-probe/) | 彻底删除 `stdio` 传输、删除 `internal/mcp/stdio_test.go` 与 `mcp-probe` 的 `stdio`/`http` 本地子进程模式（保留 `http-remote`/`p-recovery`）；放宽 `http.token == service.agent_token`；`negative.go` `agent_token_rejected` 改为 `wrong_token_rejected`；`device-mcp` 新增 `--watch-stdin-eof`、UUID `instance_id`、监听后 `stdout` 单行 JSON 就绪回执并无条件强验 HTTP/Origin 配置。 |
| [MainActivity.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java)、[ControlService.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java)、自部署监督器与单包 Manifest | 合并单 APK Manifest；`MainActivity` 同步 `commit()` `background_wanted=true`；`ControlService` 检查 `background_wanted`、取消反射并直接托管 `SelfDeploySupervisor`（配置原子初始化、制品校验、双 Go 管道保活、退避、`/health`+`initialize` 探针、`ACTION_SHUTDOWN_BACKGROUND` 与 `ACTION_ROTATE_ACCESS_TOKEN` 原子轮换）；清理无用双轨分支并保留共享虚拟屏连接类。 |
| `ControlState`、[UiSnapshotMapper.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotMapper.java)、[UiSnapshotCodec.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java)、[ControlBridge.java](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlBridge.java)、`android-control/web/` | 扩展 `selfDeploy` 状态投影与 `UiSnapshotMapper` 脱敏词条；新增 `shutdownBackground()`、`retrySelfDeploy()`、`requestShizukuPermission()`、`requestAccessToken()`、`copyAccessToken()`、`rotateAccessToken()`、`copyMcpUrl()`、`copyHttpUrl()`；UI 增加 Shizuku/双进程分层横幅/卡片、极简接入卡片（默认遮罩令牌、按需查看即走即清、原生敏感剪贴板、带二次确认的「重新生成」按钮且完成后自动复遮罩）与清晰区分「停止操作」/「关闭后台」。 |
| [AGENTS.md](../../../../AGENTS.md) 第 19 条 & [maintenance/decisions.md](../../../decisions.md) | 按用户已确认变更同步第 19 条 07 交付范围（仅 `build/mcp-probe.exe`，不再构建/交付 `device-mcp.exe` 与 stdio 探针）并留痕决策记录。 |

### 6.2 配置与取值

| 配置/预算项 | 取值 | 依据与边界 |
| --- | --- | --- |
| 服务与 HTTP-MCP 监听 | `127.0.0.1:18880` / `127.0.0.1:18882` | 仅本机回环；`allowed_origins` 固定 `[]`（放行无 `Origin` 本机原生客户端，跨源浏览器 `Origin` 一律 `403`）。 |
| 两枚令牌 | `access_token`（外部）、`internal_token`（内部） | 均 `SecureRandom` 64 位小写 hex 且互异；不进日志、清单、快照与摘要。 |
| `device-service` 快速收敛码 | `2`、`3`、`4`、`5`、`6` | 配置/策略(`2`)、`flock`(`3`)、`store`(`4`)、`android/shizuku`(`5`)、HTTP `net.Listen` 绑定失败(`6`)，不自动重试；运行期 `Serve` 异常返回 `1`（允许退避）。 |
| `device-mcp` 快速收敛码 | `2`、`3`、`4` | 配置/客户端(`2`)、工具注册(`3`)、HTTP `net.Listen` 绑定失败(`4`)，不自动重试；运行期 `Serve` 异常返回 `1`（允许退避）。 |
| 单角色就绪等待 / 退避 / 上限 | `8s` / `[1s, 2s, 4s, 8s, 15s]` / 连续 `5` 次 | 含管道拉起、`stdout` 回执与 `/health` 或 `initialize` 探针；满 5 次进故障态等待人工重试。 |
| `ACTION_SHUTDOWN_BACKGROUND` 停服预算 | `stopWorker`: `2s`；`device-mcp`: `3s`；`device-service`: `6s` | 先撤权再由外到内关保活写端；`6s` 预留 Go 内 `4s` `StopU2`+落盘；超时 `destroyForcibly` 后仍 `stopSelf()`。 |

### 6.3 日志与可观测性

- 严格遵守日志白名单（AGENTS.md 第 10 条）：`DiagnosticLog` 与受控监督日志只记录角色（`device-service`/`device-mcp`）、托管代次、退避次数、退出码、耗时毫秒、`instance_id` 前缀、受控事件枚举（含 `access_token_rotated`）与故障码；**严禁出现 `access_token`（含新旧令牌）、`internal_token`、配置正文、文件路径原文、原始 IPC 帧、节点树、截图或消息正文**。
- `stdout` 单行 JSON 就绪回执仅在 `net.Listen()` 后由两个 Go 进程输出一次给父监督者读取，不混入 `stderr` 事件日志流。

### 6.4 与既有不变式的关系

| 不变式 | 影响与守卫 |
| --- | --- |
| 唯一权威（`internal/engine`） | App 只管进程与文件托管，不保存第二份会话/租约/显示权威；`can_start` 仍由引擎裁决。 |
| STOP 不等待 | `requestStop` 主线程立即失效与持久化后交 `stopWorker`；`ACTION_SHUTDOWN_BACKGROUND` 有界等待 `stopWorker` `2s`，超时不卡停服。 |
| 恢复屏障 | `device-service` 仍先取 `files/self-deploy/state/` 目录 `flock` 再触账本与设备；重开或异常重启后由引擎结案旧会话。 |
| 单一版本源与清单 | 仅改 `release/versions.json` 生成各处常量；内外双清单共同绑定提交、共同版本、工具目录指纹与正式签名证书 SHA-256。 |
| 消息边界 | `internal_token` 严格与 `access_token` 隔离；`access_token` 绝不进入 `Snapshot`/`runtimeSummary()`；`notify` 边界零变化。 |

### 6.5 契约与文档影响（`docs/` 延后说明）

- `/api/*` 字段与 `contract_version`（`37`）不变，两枚令牌合并仅影响本地部署配置与 `cmd/device-mcp`/`cmd/device-service` 配置校验逻辑。
- **正式文档同步延后决策**：为控制 07 实施改动体量，**07 实现提交不修改任何 `docs/` 文件**（不触发 AGENTS.md 第 15 条 `docs/` 审计），将 04 未审遗留、06 全部延后项及 07 变更导致的全部 `docs/` 更新统一留给后续独立文档提案（提案 C）集中修改并过审。受影响的 8 份正式文档与必须同步点如下（[docs/client.md](../../../../docs/client.md) 无漂移）：
  1. [docs/interface.md](../../../../docs/interface.md)：补齐 06 Shizuku `app`/`shell`/`kill`（`503 device_unavailable`）契约及 §8 `dispatched`/`display_lost`；消除“开发构建”表述；更新两令牌与无 `stdio` 部署前提。
  2. [docs/phone-operations.md](../../../../docs/phone-operations.md)：修正 `:262` `unsupported_feature`；重构为纯单 APK 自部署（`files/self-deploy/`、双进程保活托管、`ACTION_SHUTDOWN_BACKGROUND`、两令牌）与取消双轨/“开发构件”。
  3. [docs/runbook.md](../../../../docs/runbook.md)：修正 `:274`；把 §13 替换为纯单 APK 正式安装/Shizuku 授权/自启/关闭后台/同正式签名升级及手机 HTTP-MCP 运维流程，移除 `deploy.ps1`/`service.sh`/`control-shizuku.apk` 步骤。
  4. [docs/release.md](../../../../docs/release.md)：更新为 `control.apk` + `manifest.json` 唯一手机发布包、`debuggable=false`、双 `.so`、`zipalign -P 16`、取消 512 KiB 体积门禁、独立正式签名与 `apksigner` 证书 SHA-256 核验、Windows 仅交付 `mcp-probe.exe`。
  5. [docs/architecture.md](../../../../docs/architecture.md)：补 06 Shizuku `applist.dex`/`ForceStopAvailable`/`shellrunner.sh` 内嵌与 `push_artifact` 架构；同步 07 单 APK 进程监督（`--watch-stdin-eof`/保活管道/JSON 就绪回执/`background_wanted`）、两令牌架构与内外双清单规范。
  6. [docs/integration.md](../../../../docs/integration.md)：删除旧 root `deploy.ps1`/chroot/`stdio` 默认接入，改为手机 HTTP-MCP（`18882/mcp` + `access_token`）与主机 `adb forward` 接入指引；补 `:794` 强停 `503`。
  7. [docs/mcp.md](../../../../docs/mcp.md)：移除 `stdio` 传输说明，更新为手机内单 APK 托管纯 HTTP-MCP、`allowed_origins: []` 与 `--watch-stdin-eof` 边界。
  8. [docs/control-protocol.md](../../../../docs/control-protocol.md)：同步 `Snapshot` 新增的 `selfDeploy`（Shizuku + 双 Go 托管状态）、接入元数据及「关闭后台」交互边界（严禁进令牌）。
- **归档提醒**：07 实现并归档至 `implemented/` 时，须同步更新 [专题路线图 README.md](../../shizuku-self-deploy/README.md)（去除“保留 root/ADB 部署入口”与“替换 `device-mcp.exe`”的旧表述，并更新 07 归档与验证链接）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 外部用户安装单个正式签名 `control.apk` 并完成 Shizuku 与通知/悬浮窗授权后，打开 App 即自动生成两枚隔离令牌、校验制品并依次拉起 `device-service` 与 `device-mcp`（HTTP-MCP），可在手机本机或经 `adb forward` 从电脑直接接入。
- 明确区分「停止操作（STOP 会话）」与「关闭后台（停双 Go 与前台服务）」，杜绝 `START_STICKY` 误拉起与 App 崩溃后的孤儿进程/端口占位，且从首版正式 APK 起支持终身同正式签名无卸载覆盖升级。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 手机重启后 Shizuku 未运行 | 无线调试下的 Shizuku 服务启动仍由系统重启策略与用户重开 Shizuku 决定。 |
| 用户强行停止 App 或 ROM 后台强杀后服务停止 | 进程监督以 `ControlService` 存活为前提；系统强杀后通过保活管道优雅收敛 Go，需用户重开 App 恢复。 |
| 未取得当前正式签名匹配的旧开发包 | 不兼容 `debug.keystore`；仅支持首切时经用户授权退场卸载一次，之后长期同正式签名升级。 |
| 已 root 手机的 `shell(root=true)` 能力 | 07 面向无 root Shizuku 单 APK（`root_unavailable`）；Shizuku UID `0` Root 模式留给后续独立提案（提案 A）。 |
| Go 内部 `backend="adb"` 历史代码与测试 | 07 故意暂留以保既有引擎/Android 单测零重写，留给后续独立清理提案（提案 B）。 |

### 7.3 成本

- `control.apk` 因内嵌双 Go 与固定制品增大至约 27–29 MB（已取消 APK 体积门禁，不设上限）；首次打开 App 增加一次性制品释放/SHA-256 校验与两进程 8s 内探针冷启动；运行期由单个前台服务维护双管道与秒级控制同步。

---

## 8. 验证计划

### 8.1 单元测试

**测试执行策略（主代理亲自执行）**：实施阶段由主代理亲自执行**除 `internal/engine` 整包外的全部测试**（所有非 `internal/engine` 的 Go 包全量测试 + `android-control/test.ps1` Android JVM 单测 + Web 前端 Vitest/`tsc` + 本提案新增单测与反向对照）；**`internal/engine` 仅拆分运行与 07 变更直接相关的定向用例**（不跑耗时整包）。04–06 历史未测项与偶发项（如 04 免唤屏、05 三态/IME 拒绝/同拍竞态、06 第二用户/偶发 `unknown` 等）不纳入 07 实施范围，登记沿用 04–06 原单测与验证记录证据边界。

| 用例 | 期望与覆盖范围 |
| --- | --- |
| 构建脚本与清单/证书验真 | 未提供正式 keystore 时构建立即失败且不退回 `debug.keystore`；`verify-manifest.ps1` 校验 `apksigner` 证书 SHA-256、嵌入清单、双 `.so` `STORED`、`-c -P 16`、`debuggable=false` 与 `tool_catalog`；**反向对照**：篡改 APK 内证书指纹、`debuggable=true`、或任一嵌入条目字节时核验必须 FAIL。 |
| 两令牌配置与去 `stdio` | `device-mcp` 放行 `http.token == service.agent_token` 并无条件校验 `http.listen`/`allowed_origins`，传入 `-transport stdio` 被配置/参数校验拒绝；`device-service` 放行 `shizuku.token == tokens.control` 但拒绝等于 `tokens.agent`；`mcp-probe` `wrong_token_rejected` 验 `401`。**反向对照**：将 `shizuku.token` 设为与 `tokens.agent` 相同必须被 `loadConfig` 拒绝。 |
| 监听退出码、`--watch-stdin-eof` 与就绪回执 | `device-service` 端口被占同步 `Listen()` 返回退出码 `6`（非 `0`）；两进程启用 `--watch-stdin-eof` 绑定成功后各向 `stdout` 输出唯一一行 JSON 回执且不含令牌/路径，关闭写端即优雅退出。**反向对照**：移除端口失败非零返回或移除 `--watch-stdin-eof` 监听，对应测试必须失败。 |
| Java 监督器、退避、`SHUTDOWN`、轮换与 UI 脱敏 | `background_wanted=false` 时 `START_STICKY` 重建直接 `stopSelf()`；退出码分类触发快速失败（不退避） vs `1/2/4/8/15s` 退避至 5 次进故障态；`ACTION_SHUTDOWN_BACKGROUND` 按代次撤权并有序停双进程；`ACTION_ROTATE_ACCESS_TOKEN` 生成新 64-hex `access_token`（`!= old && != internal`）、原子替换 `config.json`/`mcp-config.json` 并保留 `internal_token`/`state/`、旧令牌调双端口均 `401` 且新令牌放行；`UiSnapshotCodecTest` / `App.test.tsx` 验证 `Snapshot`/`runtimeSummary()` 永不含 `access_token`、`UiSnapshotMapper` 脱敏规则、双按钮/查看复制/二次确认重生成及轮换后自动复遮罩。**反向对照**：去掉托管代次检查时，旧代次回调/退避定时器或轮换中途遇 `ACTION_SHUTDOWN_BACKGROUND` 触发重启必须失败。 |

### 8.2 实机/系统级

由主代理亲自执行发布构建、部署与实机/主机验证（引擎定向用例及非引擎全量按 §8.1 执行）。

1. **同源构建与双端清单核验**：从干净实现提交使用仓库外正式 release keystore 执行 `scripts/build-release.ps1` 与 `scripts/build-host-tools.ps1`，运行 `scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 与 `scripts/build-host-tools.ps1 -VerifyOnly`，核验 `build/release/` 仅含 `control.apk` + `manifest.json`、主机仅替换 `build/mcp-probe.exe` 且证书指纹/版本(`0.45.0`/`37`/`47`)/工具目录匹配。
2. **授权退场与同正式签名跨版本升级夹具验证**：在目标 OnePlus PKR110 上经用户显式授权执行一次旧 `debug.keystore` 开发包退场卸载；随后用同正式 release keystore 构建一版 `android_version_code=46` 的升级夹具先装入手机完成首次两令牌初始化，再以 `0.45.0 / vc=47` 正式 `control.apk` 无卸载覆盖升级（`adb install -r` 或手机安装器），核验 `files/self-deploy/` 两枚令牌、账本、消息与偏好完整保留。
3. **无电脑 Termux 本机确定性 HTTP-MCP 闭环与故障演练**：断开电脑，在手机侧由 **`Termux` 运行本机确定性 HTTP-MCP 探针**（同源 `linux/arm64` 编译的 `mcp-probe` 或等价确定性脚本），验证：
   - 首装打开 App 自动建 `files/self-deploy/` 并启动双 Go 进程，手机本机直连 `127.0.0.1:18882/mcp`（含 `401` 无令牌/`401` 错令牌/`403` 带 `Origin`/放行无 `Origin`、`initialize`、`tools/list`、`status`、`start -> observe -> snap -> act -> end` 主屏与虚拟屏最小闭环）；
   - 单独杀 `device-mcp`、单独杀 `device-service`（验证原目录 `state/` 账本恢复）、Shizuku 撤权再授权、App `SIGKILL` 后管道 `EOF` 优雅退场与重开恢复、点击「停止操作（STOP）」 vs 点击「关闭后台（`ACTION_SHUTDOWN_BACKGROUND`）」后重开恢复，以及点击「重新生成密钥（`ACTION_ROTATE_ACCESS_TOKEN`）」后旧 `access_token` 在 `18882/mcp` 与 `18880/api/status` 立即 `401`、换新令牌恢复 `200` 且消息/账本保留；
   - ColorOS 16「默认电池策略」与「允许后台运行/后台锁定」两种策略下退到桌面、划掉最近任务与系统强停的真实表现并分开记录。
4. **Windows 主机远程 HTTP-MCP 独立探针**：使用同一干净源码提交构建替换的 `build/mcp-probe.exe`，在手机打开 App 就绪后经 **`adb forward tcp:18881 tcp:18880`**（供 `service.Discover` 核验 `/health` 与 `/api/*`）和 **`adb forward tcp:18883 tcp:18882`**（供 HTTP-MCP 接入），从 Windows 主机运行 `build/mcp-probe.exe -transport http-remote`（配合 `-manifest build/release/manifest.json` 与 `-manifest build/host-tools-manifest.json`），证明远程 HTTP-MCP 独立探针 PASS；依赖方外部宿主配置与重连由用户处理。
5. **通用 Agent 验收测试提示词（不绑定特定第三方 App，手机本地 MCP 客户端或电脑侧 Agent 均可直接复制执行）**：

````markdown
你正在执行 mobile-use-vnext v0.45.0（契约 37）纯单 APK 自部署的真实 Agent 验收测试。
请先向测试者确认接入方式与凭据（仅读取当次必需项，禁止在任何输出中回显完整令牌）：
- 方式 A（手机本机 HTTP-MCP 客户端）：连接 `http://127.0.0.1:18882/mcp`，请求头带 `Authorization: Bearer <access_token>`（不要带 `Origin`）。
- 方式 B（电脑侧 Agent 经 adb forward）：确认已同时执行端口转发，并连接转发后的 `http://127.0.0.1:<mcp_port>/mcp`（HTTP-MCP，对应手机 `18882`）与 `http://127.0.0.1:<svc_port>`（裸 HTTP，对应手机 `18880`，用于 `/health` 与 `/api/*` 对照）。

请严格按以下 8 步逐一执行，并只报告你实际观测到的工具返回与状态，禁止跳步或补造结论：
1. **发现与基线状态（只读）**：确认服务已连接且工具列表恰好含 13 个工具（`start`、`status`、`observe`、`snap`、`wait_for`、`act`、`inspect`、`keepalive`、`end`、`app`、`notify`、`shell`、`diagnose`）；调用 `status({})` 查看当前准入（`can_start`）与控制端选定的显示模式。
2. **虚拟屏闭环与实时观察**：先确认控制 App 当前处于「虚拟屏模式」，调用 `start({})`（空对象，不传任何参数），确认返回有效 `O` 与 `screen=<W>x<H>@<display_id>`；接着使用当前会话的 `O`（或后续新发布的 `O`）调用 `observe(reference=<O>, image=true)`、`snap(reference=<O>)`（不传 `image`），并执行至少 1 次安全受控操作 `act(reference=<O>, ...)`（例如点击或输入无害条目），验证操作后观察更新。
3. **应用管理与受管 Shell（无 root 边界）**：调用 `app(kind="find")`、`app(kind="list", reference=<O|P>)` 与 `app(kind="open", reference=<O>, target={"app":"<目标测试包名，如 com.android.settings 或 com.mobileuse.probe>"})`；调用 `shell(reference=<O|P>, command="id && echo ok", root=false)` 验证普通受管 shell 成功；再调用 `shell(reference=<O|P>, command="id", root=true)` 验证按无 root 边界返回 `root_unavailable` 且未破坏当前会话。
4. **消息边界与正常收尾**：调用 `notify(text="07 验收测试消息")`（无 `reference` 参数）确认入队成功（随后由人工在 App 通知/消息中心核对展示）；调用 `end(reference=<O|P>)` 结束当前会话，确认 `cleanup` 完成且 `status({})` 恢复可重新开始（`can_start=true`）。
5. **主屏模式切换与 STOP 撤权**：提示人工在控制 App 内切换至「主屏模式」并重新调用 `start({})` 开启主屏会话；在调用 `wait_for` 或连续操作期间，提示人工点击控制 App/通知栏「停止操作（STOP）」，确认在途/后续调用立即返回 `control_revoked`，且 `access_token` 依然有效可重开新会话。
6. **一键重新生成密钥与旧令牌失效**：提示人工在控制 App 接入卡片点击「重新生成」并完成二次确认（同时确认前端自动收起明文回遮罩态）；先用旧 `access_token` 调用 `status({})`（及裸 HTTP `/api/status` 如可用），确认被 `401` 拒绝；随后让人工复制并提供新 `access_token`，更新鉴权后再次调用 `status({})` 确认恢复可用。
7. **关闭后台与恢复**：提示人工在控制 App 点击「关闭后台」，确认 `18882/mcp` 与 `18880` 均不可达；随后人工重新打开控制 App，再次使用新 `access_token` 调用 `status({})` 确认无需重配令牌即可自动拉起恢复可用。
8. **输出结构化验收结论**：按「步骤 / 实际观测结果（含状态码、模式、关键字段摘要）/ 通过或阻塞原因」输出表格，并单独列出人工配合核验项（UI 遮罩查看/复制/二次确认重生成令牌、通知消息、ColorOS 后台表现）的核对结果。
````

### 8.3 记录

写入 `maintenance/verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md`，分节独立记录：实现提交、构建与单包/签名核验、非 engine 全量与 engine 定向测试结果、授权退场与 `vc=46→47` 同签名升级、手机 Termux 无电脑闭环、ColorOS 16 双电池策略、Windows `mcp-probe.exe` 替换与 `http-remote` 探针、以及通用 Agent 实跑（若执行）结论与证据边界。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 定位与版本 | 纯单 APK 自部署（`self_deploy` 单轨），`contract_version=37`、`release_version=0.45.0`、`android_version_code=47`。 |
| 签名与升级策略 | 启用仓库外独立正式 release keystore（用户级环境变量 `MOBILE_USE_RELEASE_KEYSTORE` / `MOBILE_USE_RELEASE_KEY_ALIAS`=`mobile-use-release` / `MOBILE_USE_RELEASE_KEYSTORE_PASS`；缺失即失败，禁回退 `debug.keystore`）；公开证书 SHA-256 指纹已锁定为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，写入 `release/release-signing.json` 并由 `verify-manifest.ps1` 用 `apksigner` 三方比对校验；旧开发包仅首切时经用户授权退场卸载一次，自 07 首版起终身同正式签名无卸载覆盖升级。 |
| 砍除范围 | 删 `external_root`、`runtime-mode.json`、`ShizukuDevelopment`/`-ShizukuDevelopment`、`RootDisplayMain.java`（保留共享虚拟屏连接类）、`runtime-probe/`、`deploy.ps1`/`service.sh`/`verify-p3/p4/m5.ps1`、外置 6 件套、MCP `stdio`（含 `stdio_test.go`）与 `build/device-mcp.exe`；取消 APK 体积门禁。 |
| 暂留与后续演进 | Go `backend="adb"` 暂留保既有单测零重写（留后续清理提案 B）；Shizuku Root 模式留后续提案 A；`docs/` 全部更新（04/06/07）留后续文档提案 C。 |
| 极简两令牌与一键重生成 | 对外 1 枚 `access_token`（HTTP-MCP + 裸 HTTP），对内 1 枚 `internal_token`（`/v1/control/*` + `control.sock`）；两枚严格互异，放宽 Go 对应同名校验、保留内外隔离校验；`mcp-probe` 改为 `wrong_token_rejected`；支持经二次确认后一键重新生成新 `access_token`（`ACTION_ROTATE_ACCESS_TOKEN`，先撤权停双进程再原子替换并重启，旧令牌立即失效）。 |
| 监督、退出码与预算 | `background_wanted` + `START_STICKY` 检查 + `--watch-stdin-eof` 保活管道 + 同步 `net.Listen()` + `device-service` 退出码 `6` + 单行 JSON 就绪回执 + `/health`/`initialize`（不发 `MCP-Protocol-Version`）+ 8s 就绪 + `1/2/4/8/15s`（5 次故障态）+ `ACTION_SHUTDOWN_BACKGROUND`（2s/3s/6s）+ `ACTION_ROTATE_ACCESS_TOKEN`。 |
| UI 与脱敏 | 保留 `can_start` 准入层，分层投影 Shizuku + 双 Go；接入卡片默认隐藏 `access_token`、按需单次查看/原生敏感剪贴板/二次确认一键重新生成（完成后自动复遮罩），不进 `Snapshot`/`runtimeSummary()`/日志；区分「停止操作」与「关闭后台」。 |
| 测试与验收 | 主代理亲跑非 engine 全量 + engine 定向 + 反向对照；手机 Termux 本地探针 + Windows `build/mcp-probe.exe` `http-remote` + §8.2 通用 Agent 验收提示词。 |
| 提案审阅方式 | 依据用户当次明确指定，跳过独立只读子代理审阅，由主代理直接完成源码核对与把关修订（符合 [工程流程](../../../process.md) §2）。 |

### 9.2 未决

无。正式 release keystore 已在本机仓库外生成并写入用户级环境变量（`MOBILE_USE_RELEASE_KEYSTORE` / `MOBILE_USE_RELEASE_KEY_ALIAS` / `MOBILE_USE_RELEASE_KEYSTORE_PASS`），公开证书 SHA-256 指纹已于确认前锁定在 §4.1 与 §9.1。

---

## 10. 实施顺序

1. **版本、删除与清单基建**：更新 [release/versions.json](../../../../release/versions.json)（`0.45.0` / `37` / `47`）并跑 `scripts/generate-version.ps1`；新建 `release/release-signing.json` 并填入 §9.1 已锁定的公开证书 SHA-256 指纹（`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`）；删除 `deploy.ps1`、`service.sh`、`verify-p3/p4/m5.ps1`、`android-control/runtime-probe/`、`RootDisplayMain.java`（整理共享虚拟屏连接类）与 `internal/mcp/stdio_test.go`。
2. **Go 双端改造（可与第 3 步并行）**：
   - `cmd/device-service` & `internal/httpapi`：同步 `Listen()`、修复端口失败退出码 **`6`**（运行期 `Serve` 异常 **`1`**）、`--watch-stdin-eof`、`stdout` 单行 JSON 就绪回执、放宽 `shizuku.token == tokens.control`（保持与 `tokens.agent` 互斥）；保留 `backend="adb"` 不动。
   - `cmd/device-mcp`、`internal/mcp` & `scripts/mcp-probe`：移除 `stdio` 与 `mcp-probe` 本地 `device-mcp.exe` 子进程模式、放宽 `http.token == service.agent_token`、无条件强验 HTTP/Origin、`--watch-stdin-eof`、UUID `instance_id`、`stdout` 就绪回执、`wrong_token_rejected`。
3. **Android 控制 App 与 Web UI（可与第 2 步并行）**：合并单包 Manifest（`debuggable="false"` 等）、去除 `ShizukuDevelopment` 双轨并接入 `ControlService` 唯一监督器（`background_wanted` 同步 `commit()` 与 `START_STICKY` 自检、保活管道、8s 就绪+双探针、退避、2s/3s/6s 后台线程 `ACTION_SHUTDOWN_BACKGROUND` 与 `ACTION_ROTATE_ACCESS_TOKEN` 原子轮换）、`files/self-deploy/` 原子两令牌与制品释放；更新 `ControlState`/`UiSnapshotMapper`/`UiSnapshotCodec`/`ControlBridge` 与 `android-control/web` 分层状态、接入卡片、脱敏查看/复制/二次确认一键重生成及「关闭后台」。
4. **构建与验真脚本收敛**：改造 `android-control/build.ps1`（正式 release keystore 强校验、双 `.so` + 固定制品 + 嵌入清单、`zipalign -P 16`、取消 512 KiB 上限）、`scripts/build-release.ps1`（双产物清单 + 证书 SHA-256）、`scripts/verify-manifest.ps1`（`apksigner` 指纹与包内验真）及 `scripts/build-host-tools.ps1`（仅 `mcp-probe.exe`）。另按 [工程流程](../../../process.md) §8 规范变更路径同步更新 `AGENTS.md` 第 19 条交付范围说明与 `maintenance/decisions.md`（不碰 `docs/`）。
5. **集中测试与实现提交**：主代理亲自执行非 `internal/engine` 全量 Go 测试、`internal/engine` 定向用例、`android-control/test.ps1`（JVM + Vitest + `tsc`）及全部反向对照；确认工作区干净后提交实现（本次提交不改 `docs/`，提案状态保持 `提案，未实现。`）。
6. **发布打包与双端实机验收**：从该实现提交使用正式 keystore 构建手机单 APK 与 `build/mcp-probe.exe`；核验内外清单；经用户授权完成旧开发包一次退场卸载与 `vc=46→47` 同正式签名升级验证；断开电脑执行 Termux 本机 HTTP-MCP 闭环（含 ColorOS 16 双电池策略与异常恢复），并运行 Windows `build/mcp-probe.exe` 远程探针（双端口 `adb forward` 18881/18883，及按需使用 §8.2 通用 Agent 提示词验收）。
7. **归档收口**：将本提案移入 `maintenance/proposals/implemented/shizuku-self-deploy/`，补写实现提交 hash 与 §11，重写并核对相对链接，写 `maintenance/verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md`，更新 `maintenance/status.md` 与 [专题路线图 README.md](../../shizuku-self-deploy/README.md)（去除“保留 root/ADB 部署入口”与“替换 `device-mcp.exe`”的旧表述），单独提交归档；随后另立后续提案 A（Shizuku Root）、B（清理 Go ADB 残留）、C（同步 `docs/` 并过第 15 条审计）。

---

## 11. 实现结果

交付规范提交 `00f8507`，实现提交 `fc9f01009bdab6d7a1dc970a5ac27671c851e666`。发布版本 `0.45.0`，契约 `37`，Android `versionCode=47`。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 正式签名单 APK、固定制品与清单 | [版本源](../../../../release/versions.json)、[正式证书指纹](../../../../release/release-signing.json)、[Android 构建](../../../../android-control/build.ps1)、[发布构建](../../../../scripts/build-release.ps1)、[清单核验入口](../../../../scripts/verify-manifest.ps1)及 [`Assert-ReleaseApk`](../../../../scripts/release-apk.ps1#L109)。[SelfDeployArtifacts.ensure](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployArtifacts.java#L30) 校验并释放固定制品。 |
| 两枚互异令牌、首次配置和轮换 | [SelfDeployConfig.prepare 与 rotateAccessToken](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployConfig.java#L71) 建组并通过备份和事务标记保护轮换。[服务配置](../../../../cmd/device-service/config.go#L56) 和 [MCP 配置](../../../../cmd/device-mcp/config.go#L30) 校验各自的令牌与接入边界。 |
| 双 Go 托管与监听失败处理 | [`device-service.run`](../../../../cmd/device-service/main.go#L47)、[`device-mcp.run`](../../../../cmd/device-mcp/main.go#L41) 同步监听，使用 [WriteReady 与 WatchStdinEOF](../../../../internal/process/process.go#L44)；服务端口绑定失败返回 `6`。[SelfDeploySupervisor.startRole](../../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeploySupervisor.java#L459) 管理保活、就绪检查与退避。 |
| 关闭后台、密钥管理与界面 | [ControlService.onStartCommand](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L266) 处理启动意图，[shutdownBackground 与 rotateAccessToken](../../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L366) 经撤权后停服或轮换。[AccessCard](../../../../android-control/web/src/Home.tsx#L210) 提供接入信息、按需查看复制和重新生成入口。 |
| 旧发布入口退场与 Windows 远程探针 | 实现提交移除旧外置部署脚本、Shizuku 开发构建路径和 MCP stdio。[主机构建](../../../../scripts/build-host-tools.ps1) 仅交付 `mcp-probe.exe`，[runAdapterMode](../../../../scripts/mcp-probe/main.go#L131) 对接手机 HTTP MCP。正式签名覆盖升级与 Windows 双端口独立探针通过，手机 Agent 也完成本机接入实跑。 |

2026-12-03 续验中，用户拔线后运行 Termux，主屏和虚拟屏均返回 `RESULT PASS`。主代理核对断连和导出的结果，并独立验证 Shizuku 撤权再授权、ColorOS 两档策略下的桌面退场、最近任务移除和系统强停，以及 App「关闭后台」后双端口离线与恢复。详见[验证记录](../../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)。

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| Termux 构建与故障演练的连接方式 | Termux 探针采用 Android ARM64 PIE 并归一化系统链接器参数，使 Android 16 可启动。主屏与虚拟屏闭环在断开电脑时运行。Shizuku 授权、ColorOS 策略和关闭后台的对照经 USB 采样，单进程故障和同签名升级由独立实机夹具验证。 |
| 轮换鉴权对照 | 手机 Agent 实测旧 MCP 连接获 `unauthorized`、换新密钥恢复。用户确认二次弹窗与轮换确认后的自动复遮罩，并取消在两个端口用旧、新令牌做原始 HTTP 状态码对照。轮换后仍可见旧会话的结束记录，消息及账本没有逐项比对。 |
| ColorOS 观测范围 | 对照系统默认和「允许后台运行」时均保持最近任务未锁定，每个持续态对照约 12–13 秒。最近任务锁定和更长时间的后台存活不在此对照的证明范围内。 |
| Windows 依赖宿主切换 | Windows 磁盘探针与主机清单一致，独立远程验证已通过。归档时仍有旧 `device-mcp` 进程，依赖宿主切换按定稿由用户处理。 |
| 手机 Agent 复核时的受管 shell 异常 | 两次 `shell_result_unconfirmed` 后观察到受管命令启动和会话准入失败，重启后台后恢复。异常发生在主要验收调用完成以后，触发条件和根因尚未确定，详见[验证记录](../../../verification/shizuku-self-deploy/07-single-apk-deployment-and-release.md)。 |
| 正式文档同步及后续提案 | 按定稿 §6.5 将正式文档同步和独立审计留给提案 C。Shizuku Root 和 Go ADB 清理为独立提案，本次归档以 07 交付为范围。 |

---

## 附：本提案不改变的事项

- `contract_version`（维持 **`37`**）与全部 `/api/*`、`/v1/control/sync`、`/v1/control/stop` 的公共请求/响应字段和 13 个 MCP 工具目录与 schema 语义。
- `internal/engine` 的唯一权威模型（会话、租约、O/P 单向消费、条件化提交、STOP 不等待、5 秒交接、`can_start` 准入与 `notify` 消息边界）。
- `internal/android/` 既有 `backend="adb"` 分支与对应单测（暂留至后续独立清理提案 B），以及 `u2.jar`、`applist.dex` 与内嵌 `shellrunner.sh` 的 SHA-256/协议约定。
- `ControlService` 既有的 `syncWorker` / `stopWorker` 隔离架构、`VirtualDisplayRenderer` 实时预览底座与 04–06 已落地的 `AppShizukuBridge` / `ShizukuUserService` / `ShizukuDisplayService` 通信协议。
- `docs/` 下全部正式文档在 07 实现提交中保持原样（延后至后续独立文档提案 C 统一同步与审计），且 04–06 遗留未测项与偶发项不纳入 07 实施范围。
