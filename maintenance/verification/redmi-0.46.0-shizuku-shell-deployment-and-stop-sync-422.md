# 验证记录：红米 0.46.0 单 APK 部署、Shizuku shell 启动与停服同步 422

**涉及实机**：是。代码基线 `3ff039269fdf374281510f0190056d95877316a0`，本次无源码改动，未修改 `docs/`。
构建产物为 `0.46.0`、契约 `37`、Android `versionCode=48`，以 [release/versions.json](../../release/versions.json) 为唯一版本源。
设备为 Redmi `24117RK2CC`（zorn），Android 16 / API 36，arm64，Magisk root；Shizuku `13.6.0.r1086.2650830c`。
后续停服 422 修复提交为 `f23e1709aee8232dde7e096833920f098b4bff2e`，专项记录见 [stop-sync-idle-422-fix.md](stop-sync-idle-422-fix.md)。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已构建 | 从当前 HEAD 重新构建正式签名 APK；`build-release.ps1` 与 `verify-manifest.ps1` 均通过 |
| 已核验 | APK/主机探针哈希、双清单、工具目录 13 项指纹一致；APK 与主机清单 `source_commit` 均为 `3ff0392` |
| 已安装 | 红米全新安装 `versionName=0.46.0`、`versionCode=48`；安装后 `base.apk` 哈希与发布清单一致，App 私有目录 `0700`、配置 `0600` |
| 已实测 | Shizuku 改为 ADB/shell 启动后 `can_start=true`；手机 HTTP MCP 与 13 工具全套探针 `RESULT PASS` |
| 既有缺陷 | 停服同步在空闲时每秒发送 `stop_seq=0`，服务返回 `422 invalid_request`；已在后续提交 `f23e170` 修复，见[专项记录](stop-sync-idle-422-fix.md) |
| 未执行 | 全量 Go 测试、Android JVM/Web 测试、真实用户 STOP 闭环、重启后的 Shizuku 复启；见 §8 |

## 2. 环境与构建

- 主机：Windows；Go `go1.27.1 windows/amd64`，`GOEXPERIMENT=jsonv2`；Node `v24.10.0`、pnpm `11.21.0`；SDK 平台 `android-37.0`、build-tools `36.0.0`、JDK 17。
- 版本检查：`./scripts/generate-version.ps1 -Check` 输出 `release=0.46.0 contract=37 android_version_code=48`，与版本源一致。
- 发布构建：`./scripts/build-release.ps1` 从干净树构建 linux/arm64、`CGO_ENABLED=0` 的两个 Go 产物，并构建正式签名 APK；输出 `source_commit=3ff0392`、`tool_catalog=13/19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae`。
- 清单核验：`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 返回 `PASS`。
- 主机工具：`./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly` 均返回 `PASS`，`build/mcp-probe.exe` 与手机发布清单来自同一提交。
- 产物：
  - `control.apk`：22,809,829 B，SHA-256 `c819f6f9475387f457be0bf89e6c65c7f45bc21207f5f42835bb5de0a829e0e9`。
  - `mcp-probe.exe`：9,986,048 B，SHA-256 `2f84996a439f13376df8b397315a35b1ab9ca2a91814812e83a99702d2aa1240`。
  - 正式签名证书 SHA-256：`85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。

## 3. 旧 chroot 部署清理

旧 chroot `/data/local/chroots/debian13` 内的旧部署在清理前实际由 `/health` 报告 `release_version=0.42.0`、`contract_version=37`；与用户口述的“版本 44”不同，按实测记录。

- 停止旧 `device-service`、两个 `device-mcp`（stdio/HTTP）、u2 `app_process` 与 chroot ADB 桥；`18880`/`18882` 恢复为未监听。
- 删除：
  - `/data/local/chroots/debian13/opt/mobile-use-vnext`（21M，两个 Go 二进制、配置、`u2.jar`、`applist.dex`、`service.sh`）；
  - `/data/local/chroots/debian13/var/lib/mobile-use-vnext`（33M，账本、消息、pid、日志与验证临时文件）；
  - `/data/local/tmp/mobile-use-vnext-deploy`（21M 旧部署暂存）；
  - `/data/local/tmp/u2.jar`、`/data/local/tmp/mobile-use-applist.dex`、`/data/local/tmp/mobile-use-shell*`、`/data/local/tmp/u2/`。
- 旧版控制 App 在红米上未安装，因此本次是全新安装，不存在旧 App 数据需要保留或卸载；未执行 `pm clear`，也未删除 App 私有数据。
- 未停止、卸载或改动 chroot 本体及其他项目服务。

## 4. 安装与版本核验

- 安装：`adb install -r build/release/control.apk` 返回 `Success`。
- 设备侧：`dumpsys package com.mobileuse.vnext` 报告 `versionName=0.46.0`、`versionCode=48`；无旧包覆盖记录。
- 安装包：`pm path` 指向的 `base.apk` SHA-256 为 `c819f6f9475387f457be0bf89e6c65c7f45bc21207f5f42835bb5de0a829e0e9`，与发布清单逐字节一致。
- App 私有 `files/self-deploy/` 目录为 `0700`，`config.json`、`connection.json` 为 `0600`；两枚令牌互异（不记录内容）。
- 新 `/health` 返回 `{"status":"ok","contract_version":"37","release_version":"0.46.0"}`。

## 5. Shizuku root 启动问题

### 5.1 现象

首次安装后 App 已拉起两个 Go 角色，UI 显示 Shizuku 与双服务正常，但 `/api/status` 返回 `can_start=false`，先报 `device_unavailable`，恢复线程随后把阻塞码显示为 `control_sync_pending`。设备准备没有完成，服务按固定 5 秒间隔重试。

### 5.2 证据

- `shizuku_server` 由 root 启动，进程 UID 为 0。
- `com.mobileuse.vnext:shizuku` UserService 也是 UID 0；`/proc/<pid>/status` 的 `Uid: 0 0 0 0` 可复核。
- 引擎固定要求 shell 身份：`internal/android/shizuku.go:60` 的 `shizukuUID = 2000`，准备阶段的许可/收据校验在 `internal/android/shizuku.go:549` 要求 `reply.UID == 2000`。
- UserService 的 `uid()` 返回 `Process.myUid()`，见 `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java:119`。root 模式下该值为 0，因此设备准备每次都在收据校验处失败；`cmd/device-service/shizuku.go:74` 的重试循环只记录到被 `/dev/null` 接管的 stderr，界面只能看到可用性阻塞。

这不是 Shizuku 版本不兼容：本次把同一 `13.6.0` 服务改为 shell 模式后通过。构建期固定的是 `dev.rikka.shizuku:13.1.5` 的 API/AIDL 字节（见 [固定依赖清单](../../third_party/shizuku-api/13.1.5/manifest.json)），运行期没有对服务端版本号的硬比较；真正硬性的是 API 兼容、授权、UserService 可绑定以及 shell UID 2000。

### 5.3 处置

在 Shizuku 界面使用“通过连接电脑启动（使用 adb）→ 查看指令”给出的命令，以 shell 启动服务：

```text
adb shell <Shizuku 界面给出的 .../lib/arm64/libshizuku.so>
```

启动后 `shizuku_server` 与 `com.mobileuse.vnext:shizuku` 均为 `shell`，重启控制 App 后：

```text
{"can_start":true}
```

MCP 探针的 `status` 检查随之为 `PASS`。

### 5.4 运行边界

ADB 启动的 Shizuku 不是跨重启持久化的；当前 Shizuku 仍配置了开机自启。若手机重启后 Shizuku 又以 root 拉起，App 会重复出现 `device_unavailable`。部署后应关闭 root 开机自启，并在每次重启后通过 ADB 或“通过无线调试启动”拉起 Shizuku；本次未执行重启复测。

## 6. 停服同步 422 既有缺陷

### 6.1 现象

空闲时 App 的“运行详情”显示 `停止同步 已同步 · seq 0`，同时显示 `停止错误：服务请求失败：服务返回 HTTP 422。invalid_request`。App 私有无敏感诊断文件记录到 `stop.http_error`（本次观察时间 `2026-12-02T21:01:32Z` 前后）。该现象在 Shizuku 修正前的同一安装中已出现；它与设备准备无关，修正 Shizuku 后也未改这条代码路径。

### 6.2 根因

- `ControlService` 的每秒 tick 无条件调用 `sendStop()`（`android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java:153`）。
- `sendStop()` 只检查 `stopInFlight` 与前台状态，不检查 `stopPending`；请求序号直接取 `stopSeq`（同文件 `:666`、`:672`）。
- 首次安装没有 `stop_pending`/`stop_seq` 持久值，`stopSeq` 为 0；因此空闲时也每秒发送 `stop_seq=0`。
- 服务端 `Engine.Stop` 要求 `StopSeq > 0`（`internal/engine/control.go:452`），返回 `422 invalid_request`；App 将其显示为停止错误并保留在 `stopError`（`ControlService.java:730`）。
- 同类核查：`ServiceClient.stop` 只有一个调用点；真正进入 `requestStop()` 的路径会先递增 `stopSeq`（`:476`），所以该 422 限于“无停止意图时的空闲 tick”。本次未发现第二个会无条件发送零序号停止请求的调用点。

### 6.3 影响与处置

- 不阻断本次部署：`status.can_start` 为真，MCP 探针 `RESULT PASS`，会话 `start/observe/snap/act/end/cancel` 均通过。
- 本次未执行真实用户 STOP 的实机闭环；服务端在 `seq>=1` 时受理属于代码路径判断，不是本次实测结论。
- 该缺陷已在后续提交 `f23e170` 修复：`StopSyncPolicy` 要求 `stopPending && stopSeq>0`，并由 `sendStop()` 统一使用；先红用例、重建与实机复测见[专项记录](stop-sync-idle-422-fix.md)。

## 7. 手机 HTTP MCP 实机闭环

以 `adb forward` 将手机 `18880`/`18882` 映射到主机临时端口，使用 App 私有配置中的令牌构造临时探针配置，执行：

```text
build/mcp-probe.exe -transport http-remote -config <临时私有配置> \
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 180
```

结果 `RESULT PASS`，关键项：

- 双清单 `release=0.46.0`、`contract=37`、工具目录 `13/19cb4...` 一致；手机服务与主机探针均非受管进程。
- 认证与 Origin：缺令牌 `401`、错误令牌 `401`、不允许的 Origin `403`、允许的 Origin `200`。
- 13 个工具及 schema 与清单一致；`status can_start=true`。
- `start` 建立虚拟屏会话，`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act(BACK)`/`end`/`cancel` 全部通过；`end` 后 `can_start=true`。

原始探针日志与截图位于未入库的 `build/verify-redmi/`，仓库不保存原始日志、节点树或截图。

## 8. 未执行与遗留

- 未运行全量 Go 测试（`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`）；本次部署本身无源码改动，验证范围为构建、清单、安装和实机 MCP 闭环。后续 422 修复已另行运行完整的 `android-control/test.ps1`，见[专项记录](stop-sync-idle-422-fix.md)。
- 未执行受控真实用户 STOP 的实机闭环；§6 的 422 已由后续提交 `f23e170` 修复并复测，专项记录区分了纯策略用例、App 自身产生的停止确认与未构造的受控 STOP。
- 未验证重启后 Shizuku 的复启行为；§5.4 是部署边界说明，不是已测结论。
- 未修改 `docs/`，因此未触发文档审计。`docs/release.md` 仍留有版本 `0.44.0` 的示例，而当前版本源为 `0.46.0`；该既有文档漂移不在本次部署范围内，后续改 `docs/` 时需按文档审计门禁处理。
- 本记录提交发生在构建与安装之后，属于文档提交；发布清单的 `source_commit` 仍是构建提交 `3ff0392`。`verify-manifest.ps1` 要求清单提交与当前 HEAD 严格相等，因此在本记录提交后直接重跑会判失败；再次正式部署时应从当时的 HEAD 重新构建。
- 旧 chroot 侧 MCP 桥已移除；依赖方 MCP 宿主的重连和配置由用户处理，本次未改其配置。
