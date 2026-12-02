# 运行手册

§1–§12 面向已有 root 与 Debian 13 chroot 的 ADB 部署环境。路径与端口来自
`scripts/deploy.ps1`、`scripts/service.sh` 与服务私有配置的默认值。Shizuku 开发运行（含虚拟屏）见 §13。
本页覆盖环境、部署、启动停止、健康检查与故障处置。架构与契约分别见
[架构](architecture.md)、[接口契约](interface.md)；Agent 宿主接入见
[Agent 接入指南](integration.md)；日常运维与容量/凭据见[手机侧运维](phone-operations.md)。

## 1. 环境

| 项 | 值 |
| --- | --- |
| 设备 | Xiaomi `24117RK2CC`，Android 16（API 36），arm64 |
| 特权 | Magisk root；Debian 13 chroot 需预先准备 |
| chroot | `/data/local/chroots/debian13` |
| 服务目录（chroot 内） | `/opt/mobile-use-vnext`：`device-service`、`device-mcp`、`config.json`、`mcp-config.json`、`u2.jar`、`applist.dex`、`service.sh` |
| 状态目录（chroot 内） | `/var/lib/mobile-use-vnext`：`recovery-ledger.json`、`messages.json`、`device-service.pid/.log`、`device-mcp.pid/.log`（0700） |
| 服务端口 | `18880`，只监听 `127.0.0.1` |
| 手机 MCP 端口 | `18882`，只监听 `127.0.0.1`（默认部署安装并启动 `device-mcp`） |
| adb 串口 | `127.0.0.1:5555` |
| 主机转发端口 | `18881` → `18880`（直连 HTTP）；`18883` → `18882`（手机 MCP） |
| 控制 App | `com.mobileuse.vnext`，固定连接 `http://127.0.0.1:18880` |
| 固定制品 | `third_party/uiautomator/u2.jar`、`third_party/android-applist/applist.dex`（SHA-256 固定，替换前必须核对） |
| 受管执行临时资源（Shizuku Shell，UID 2000） | `/data/local/tmp/mobile-use-shell-runner.sh`（固定脚本）与 `/data/local/tmp/mobile-use-shell/<run-id>/`（单次运行目录） |
| 受管执行临时资源（Shizuku Root，UID 0） | `/data/local/tmp/mobile-use-shell-runner-root.sh`（固定脚本）与 `/data/local/tmp/mobile-use-shell-root/<run-id>/`（单次运行目录） |

服务进程在 chroot 内运行，ADB/u2 通过 Android 侧 `adb`/`app_process` 工作；控制 App 运行在
Android 侧，只与服务通信。Windows 主机只负责构建与下发，不参与设备服务运行时状态。默认部署
同时安装并启动手机 MCP 适配器（`device-mcp`，手机回环 `18882`），主机可经 `18883` 使用，
也可另行运行主机侧适配器；两条路径都只通过服务的 loopback HTTP 入口工作。

受管 shell 的命令文件、start/done 元数据与有界输出位于单次运行目录；命令正文与输出不写
服务日志、不写恢复账本。活动会话中执行身份未知时只在有限屏障内保持 busy（见 §7 的
`shell_pending` 行）；到界或无法确认终止后以 `termination=unknown` 结案让位；退休后按有限
交接与补偿保留未知，不得按包名/PID 猜测清理。

## 2. 私有文件

| 文件 | 位置 | 内容 |
| --- | --- | --- |
| `deploy.json` | 仓库 `.state/`（部署机） | agent/control/mcp 令牌、端口、chroot、版本 |
| `config.json` | `.state/` 生成，推送到 `/opt/mobile-use-vnext/`（0600） | 监听地址、状态目录、ADB 串口、服务令牌、u2 路径；`adb.timeout_seconds` 必须 ≤15 |
| `mcp-config.json`（手机） | `.state/phone-mcp-config.json` 生成并推送到 `/opt/mobile-use-vnext/`（0600） | 手机 MCP 适配器的 `base_url`、agent 令牌、监听与 MCP token |
| `connection.json` | 推送到 `/data/data/com.mobileuse.vnext/files/`（0600，App UID 所有） | `base_url` + control 令牌 |
| `messages.json`（服务） | chroot `/var/lib/mobile-use-vnext/`（0600） | 未确认的 Agent 消息；有界，正文不进入账本/日志 |
| `messages.json`（App） | `/data/data/com.mobileuse.vnext/files/`（0600） | App 消息中心列表、本地已读与去重 ID |

`.state/` 已在 `.gitignore` 中排除；不要复制到仓库、工单、聊天或日志。令牌泄漏时重新部署会
复用旧令牌——需要轮换时删除对应私有文件后再部署。服务消息文件与 App 消息文件都只由各自
进程写入；不要手工编辑，也不要用卸载/清库方式“修复”消息或配对。

`config.json` 的 `adb.timeout_seconds` 是单次 ADB 命令的私有超时，默认 8 秒；层级读取的
超时取它与 15 秒的较大者。服务启动时强制该值 ≤15 秒，因此每次采集的地板固定在 15 秒，
同步工具结果不会越过固定的 90 秒 HTTP 上限。该上限对全部工具生效，不只针对某一个端点；
手工把既有部署改成大于 15 会在升级后被配置校验拒绝，服务以退出码 `2` 退出且不接触设备。

## 3. 部署与升级

前置：`adb devices` 能看到 `127.0.0.1:5555` 且状态为 `device`；本机有 Go 1.27.1、Android
SDK/JDK（构建 App 用）与 Node 24、pnpm 11（构建控制 App 界面用）；chroot 已存在且可 `su` 进入。

```powershell
./scripts/build-release.ps1                   # 整组产物 + build/release/manifest.json
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1                # Windows 主机工具 + build/host-tools-manifest.json
./scripts/build-host-tools.ps1 -VerifyOnly    # 发布门禁：清单、干净树/HEAD 与完整手机配套清单
./scripts/deploy.ps1                          # 构建、核验并按清单部署
./scripts/deploy.ps1 -SkipBuild               # 复用已核验的 build/release
```

`build-host-tools.ps1` 使用同一 `release/versions.json`，生成 `build/device-mcp.exe` 与
`build/mcp-probe.exe`，并记录 `build/host-tools-manifest.json`（格式/版本、release/contract、
source_commit/source_dirty、构建目标、两个 exe 的路径/大小/SHA-256 与工具目录 count/sha256）。
构建路径默认拒绝脏工作树；对脏树显式传入 `-AllowDirtySource` 只用于开发构建，该清单记录
`source_dirty=true`，永远不能通过 `-VerifyOnly`。`-VerifyOnly` 不构建、不访问设备，核验
清单身份、两个 exe 大小与哈希，并要求当前树是产生清单的干净已提交树（`source_commit` 等于
`HEAD`），以及 `build/release/manifest.json` 是同一配套版本的完整手机清单（release/contract
与工具目录指纹一致，手机清单源码提交匹配当前 `HEAD`，六个手机产物齐全）；手机清单缺失、
`complete=false`、不配套或跳过核验都失败。失败返回非零且不改写清单。单独运行
`device-mcp.exe -version` 只打印发行标签，不能代替清单核验。

整组构建与核验必须在已提交的干净树上运行：`verify-manifest.ps1` 要求清单 `source_commit`
是实际 `HEAD` 的前缀（等值也通过）、`source_dirty=false`、六个手机产物齐全且 `complete`
不为 `false`；开发树或 `-SkipAndroid` 的部分产物不能通过。`deploy.ps1` 每次部署前都会运行
该核验。

`build-release.ps1` 的实际动作：

1. 校验 `release/versions.json` 与生成常量一致（`generate-version.ps1 -Check`）；
2. 构建 linux/arm64、`CGO_ENABLED=0` 的 `device-service` 与 `device-mcp`；
3. 构建 `control.apk`（内含前端 `assets/ui/` 产物，需要 Node 24 与 pnpm 11）；`-SkipAndroid`
   只用于开发，清单标记 `complete=false` 且不可部署；
4. 收集 `u2.jar`、`applist.dex`、`service.sh`，计算每个产物的 SHA-256 与大小；
5. 记录源码提交/脏标记、Go 版本、MCP SDK `v1.8.0`/协议 `2026-07-28`、Android
   包名/versionName/versionCode 与工具目录指纹，写入 `build/release/manifest.json`。

`deploy.ps1` 的实际动作：

1. 未 `-SkipBuild` 时先构建整组发布，然后始终运行 `verify-manifest.ps1` 的发布门禁；
2. 读取或生成 `.state/deploy.json`，写 `.state/config.json`、`.state/phone-mcp-config.json`
   与 `.state/connection.json`；
3. 停止本仓库的控制 App、设备服务与手机 MCP 适配器；不停止或卸载其他项目的服务、脚本与包；
4. 推送 manifest 指向的产物到 `/data/local/tmp/mobile-use-vnext-deploy`，`su` 复制进 chroot；
5. 用 `adb install -r` 覆盖安装 APK（**不卸载、不清库**），重写 `connection.json` 并授予
   通知权限与悬浮窗 appops；
6. 用 `service.sh start` 启动服务，再启动手机 MCP 适配器并确认 `/mcp` 无 token 返回 `401`；
7. 启动 `com.mobileuse.vnext/.ControlService`（MIUI 新装包可能被挂起，脚本会 `pm unsuspend`
   并重试）；
8. 建立 `adb forward tcp:18881 tcp:18880` 与 `tcp:18883 tcp:18882`，轮询 `/health` 与
   `/api/status`，要求 `/health` 的 release/contract 与清单一致且 `can_start=true`；90 秒
   未就绪则失败并打印受控阻塞枚举。安装后的 App versionName/versionCode 必须与清单
   一致。默认部署安装并启动手机 MCP 适配器；`-SkipPhoneMcp` 只用于显式跳过（此时部署不
   完整，手机内 MCP 不可用）。

发布完成需要分别确认：版本匹配、App 配对（`can_start=true` 蕴含新鲜配对同步）、恢复屏障、
STOP 可用与 MCP 宿主已重新发现工具。手机适配器的安装/监听/`401` 由部署验证；MCP 客户端
仍须重启实际宿主进程/连接并重新 `tools/list`，不能只替换磁盘文件。

部署不会创建 chroot、不会安装 Magisk、不会修改系统 IME 设置。升级服务或 App 后必须让新
进程重新启动，旧进程会继续使用旧二进制与旧配置。
部署过程不触发手机重启。设备服务通过 `service.sh stop/start` 重启；APK 使用
`adb install -r` 覆盖安装并保留 App 私有数据。

共同契约是 `contract_version=37`：服务端、Go 客户端、控制 App 与手机/主机 MCP 适配器必须
成套升级。普通 `/api/*` 调用与 App 普通同步在契约不匹配时按 `409 contract_mismatch` 拒绝；
`/health` 仍可应答，最小 STOP 不参与普通契约校验、仍可送达。升级
后必须重启实际 MCP 宿主进程并重新 `tools/list`，让宿主看到 13 个工具。

版本 1–4 账本由当前服务读取并保存为版本 5；旧 session 直接转入退休记录，待保存迁移快照后
才允许有限补偿。升级继续使用同一次 `deploy.ps1 -SkipBuild`，覆盖安装保留 App 私有数据；
legacy UI、旧 cleanup 或版本 3/4/5 中已发出预算且未完成的退休补偿不作为再次部署或新会话
准入门禁。首次 0.9.0 写入 v5 后不支持回退到 0.8.0，只能使用同为 v5 的候选或前滚修复；
不得删除账本、清 App 数据或忽略迁移字段。

## 4. 启动、停止、状态

`service.sh` 在 chroot 内运行，只管理 pid 文件、日志轮转与 `/health` 就绪；会话与资源权威
在服务进程内，脚本停止不等于资源已释放。

```bash
# 以下命令在主机执行，由 adb + su 送进 chroot
adb -s 127.0.0.1:5555 shell su -c 'chroot /data/local/chroots/debian13 /bin/sh -c "export PATH=/usr/local/bin:/usr/bin:/bin; /opt/mobile-use-vnext/service.sh start"'
adb -s 127.0.0.1:5555 shell su -c 'chroot /data/local/chroots/debian13 /bin/sh -c "export PATH=/usr/local/bin:/usr/bin:/bin; /opt/mobile-use-vnext/service.sh status"'
adb -s 127.0.0.1:5555 shell su -c 'chroot /data/local/chroots/debian13 /bin/sh -c "export PATH=/usr/local/bin:/usr/bin:/bin; /opt/mobile-use-vnext/service.sh stop"'
```

- `start`：已有匹配进程则直接返回；否则轮转日志、`nohup` 启动、最多约 15 秒等
  `http://127.0.0.1:18880/health`；失败退出 1。
- `stop`：先 `SIGTERM`，最多 10 秒，再 `SIGKILL`；被强杀时退出 1。
- 显示助手由服务以 `nohup setsid` 脱离后启动，服务崩溃时它和已创建的虚拟屏可以继续存活；
  恢复流程会通过配对 App 精确 `close_display`，显式释放先于助手退出。Shizuku 虚拟屏的显示 UserService
  按次独立绑定、随该次尝试释放。不要手工再起第二个 helper，也不要靠杀 `app_process` 绕过恢复门禁。
- `status`：进程匹配且健康才退出 0。
- 进程退出码：`2` 配置被拒、`3` 进程锁被占用、`4` 账本目录不可用、`5` ADB/Android 配置
  被拒。端口监听失败、设备未就绪等会在日志里留下事件。

手机 MCP 适配器不由 `service.sh` 托管；重部署会停止旧进程、覆盖二进制/配置并启动新进程：

```bash
# 启动 / 查看 / 停止
adb shell su -c 'chroot /data/local/chroots/debian13 /bin/sh -c "nohup setsid /opt/mobile-use-vnext/device-mcp -transport http -config /opt/mobile-use-vnext/mcp-config.json >> /var/lib/mobile-use-vnext/device-mcp.log 2>&1 < /dev/null &"'
adb shell 'su -c "pgrep -f \"^/opt/mobile-use-vnext/device-mcp \""'
adb shell su -c 'tail -n 50 /data/local/chroots/debian13/var/lib/mobile-use-vnext/device-mcp.log'
adb shell su -c 'pkill -f "^/opt/mobile-use-vnext/device-mcp " || true'
```

控制 App 侧：安装后打开一次 `MainActivity`，或由部署直接启动
`com.mobileuse.vnext/.ControlService`（action `com.mobileuse.vnext.START`）。App 每秒同步，
连续 6 秒无成功响应即判失鲜；失鲜期间 `start` 会以 `control_unavailable` 被拒
（`can_start=false`），同步恢复后自动解除。`availability` 是 App 上报事实的投影，
失鲜不一定马上把它改成 `blocked`；准入判断以 `can_start` 与 `blocking_code` 为准。
同一份快照驱动 WebView 界面、常驻通知与悬浮入口。界面由系统 WebView 内的单页应用承载，
原生回退层在 `pageReady` 之前先显示主状态文案与停止/启动按钮；主文档加载失败或渲染进程
退出时回退层重新显示并提供「重新加载界面」。回退层的「停止操作」直接向 `ControlService`
发 `ACTION_STOP`，不经过 WebView 脚本。虚拟屏运行期，控制主页的「虚拟屏实时预览」卡片可
打开主屏只读悬浮小窗或进入独立预览页：右侧胶囊开关只控制小窗，且必须开启才允许进入独立页；
进入独立页还需点击卡片主体。两者只消费虚拟屏画面、不注入输入；开关、宽度与位置仅存于
App 私有 `preview_ui`。`notify` 消息另走独立消息通知频道，打开 App 的消息
详情只在本机标记已读。

## 5. 健康检查与就绪

```bash
adb -s 127.0.0.1:5555 forward tcp:18881 tcp:18880
curl -s http://127.0.0.1:18881/health
```

`/health` 无认证，返回 `status`、`contract_version`（当前 `"37"`）、`service_instance_id`、
`release_version`。它只证明进程能应答，**不是** `can_start`。

就绪以 `POST /api/status` 为准（令牌从 `.state/deploy.json` 读取，下面用占位符）：

```bash
curl -s -X POST http://127.0.0.1:18881/api/status \
  -H "Authorization: Bearer $AGENT_TOKEN" \
  -H "X-Mobile-Use-Contract: 37" \
  -H "Content-Type: application/json" -d '{}'
```

- `can_start=true` 才可 `start`；
- `can_start=false` 时读 `blocking_code` 与 `cleanup`/`session`；
- 端口已监听、`/health` 正常、进程存在都不能替代这个门禁。

探针按 [MCP 入口契约](mcp.md#1-协议与进程边界) 核对工具目录、清单与 server instructions。
工具端点可用一次最小条件等待验证（`reference` 用当前 `ready` 的 O）：

```bash
curl -s -X POST http://127.0.0.1:18881/api/wait_for \
  -H "Authorization: Bearer $AGENT_TOKEN" \
  -H "X-Mobile-Use-Contract: 37" \
  -H "Content-Type: application/json" -d '{"reference":"O1","timeout":1}'
```

纯等待 1 秒的成功响应带新观察与 `wait.trigger=timeout`、`wait.matched=["timeout"]`，
`wait.elapsed_ms` 不小于 1000。验证采集失败时响应一律 HTTP `503`，结果形状是
`observation.status=failed`（`image=true` 且截图成功、核心树失败时为只读图的 `partial`，没有
观察 id），失败原因见 `observation.error.code`（`display_unavailable`、`hierarchy_unavailable`、
`tree_too_large`、`stale_screen`、`control_revoked` 等）；顶层的 `409 control_revoked` 只来自
等待期被 STOP 或 `end` 撤权，`409 session_expired` 只来自准入。

只读取当前画面时用 `snap`（不取树、不发布观察；成功只含 `operation_id` 与顶层 `image`，
`image.base64` 是 JPEG 字节）：

```bash
curl -s -X POST http://127.0.0.1:18881/api/snap \
  -H "Authorization: Bearer $AGENT_TOKEN" \
  -H "X-Mobile-Use-Contract: 37" \
  -H "Content-Type: application/json" -d '{"reference":"O1"}'
```

`snap` 不续租、不认领 O；重复 P 与 `status(P)` 只返回无图摘要。失败为顶层 `error`，常见
`display_unavailable`、`stale_screen`、`image_capture_failed`、`image_stale` 与
`control_revoked`。

手机 MCP 监听检查（主机经 `18883`）：

```powershell
curl.exe -s -o NUL -w "%{http_code}" http://127.0.0.1:18883/mcp
# 无 token：401；带 token 用 GET：405（正常，客户端应 POST）
```

## 6. 日志

| 日志 | 位置 | 说明 |
| --- | --- | --- |
| 服务日志 | chroot `/var/lib/mobile-use-vnext/device-service.log`（轮转为 `.log.1`） | 事件名 + 白名单字段；不写树、输入正文、命令输出或异常文本 |
| MCP 适配器日志 | chroot `/var/lib/mobile-use-vnext/device-mcp.log` | 启动/停止/配置错误；stdout/stderr |
| App 诊断 | `/data/data/com.mobileuse.vnext/files/diagnostics.log` | 固定事件/原因码、UUID、数字；0600，单份有界 |

```bash
adb -s 127.0.0.1:5555 shell su -c 'tail -n 100 /data/local/chroots/debian13/var/lib/mobile-use-vnext/device-service.log'
adb -s 127.0.0.1:5555 shell su -c 'tail -n 100 /data/data/com.mobileuse.vnext/files/diagnostics.log'
```

常见事件：`service.start`、`device.ready`、`android.u2.started`、
`android.u2.artifact_rejected`、`android.capture.failed`、`android.text.set_failed`、
`android.text.set_done`（`count`/`issued`/`accepted`）、`engine.text.finished`
（`focus_dispatch`/`write_dispatch`/`submit_dispatch`，失败时带 `stage`/`reason`，可选 `count`）、
`engine.text.focus`（`mode` 为 `exact`/`near`/`shifted`/`expanded`/`parent_anchor`/`point`/`none`，
`attempt` 为 1–3，`outcome` 为 `proven`/`uncertain`/`stopped`，失败或撤销时带闭集 `reason`，
并带耗时 `ms`）、
`cleanup.start`、`cleanup.attempt`、`cleanup.complete`、`cleanup.unconfirmed`、
`retirement.detached`、`retirement.dropped`、`recovery.complete`、`ledger.save_failed`。
日志丢失计数只能证明事件被丢弃，不能反推设备状态；text 事件不含输入正文、实际值、长度、
`ref`、坐标或原始响应。

## 7. 常见故障

| 现象 | 原因 | 处置 |
| --- | --- | --- |
| 刚装完 App 没有心跳，`can_start=false`（`control_sync_pending`/`control_unavailable`） | MIUI 在新包首次组件启动前挂起（suspended），或系统“屏幕用时限制”拦截 Activity（`MST_LimitActivity`） | 关闭系统的屏幕用时限制；`su -c 'pm unsuspend --user 0 com.mobileuse.vnext'`，再 `su -c 'am start-foreground-service -n com.mobileuse.vnext/.ControlService -a com.mobileuse.vnext.START'`；`deploy.ps1` 已自动重试 |
| `start` 报显示不可用/创建未确认 | App 未运行、通知/停止通道不可用、模式未就绪、虚拟屏 helper 未起来 | 先看 `status.blocking_code`；确认 App 通知与悬浮窗授权、`stop_ready`、`mode_ready`；再看日志 `android.display_helper.*` |
| Shizuku 虚拟屏准备失败，`start` 为 `not_executed` | `prepare_display` 未成功绑定专用显示 UserService，或回执 UID 缺失、不受信任或与当前代次不一致，CREATE 未投递 | 重新确认 Shizuku 授权、绑定和接入模式，等待 `can_start=true` 用新 P 重试；`not_executed` 表示未跨过 CREATE 派发边界 |
| 活动会话被终结，原因为 `display_lost` | App 在已就绪后检测到该次尝试显示丢失（DisplayManager 移除、助手 Binder 死亡），经控制同步上报 `display_lost` | 属预期即时撤权；按当前 App/设备/能力用新 P 重新建立会话，旧 cleanup 按显示独立缺席判据结算；旧代次/旧实例事件只记诊断 |
| Shizuku 上 `shell(root=true)` 返回 `409 root_unavailable` | 当前就绪代次没有锁定 UID 0，请求在占工作位、派发和消费 O 前拒绝 | 在控制 App 查看「接入模式」。命令需要 root 时，恢复 Shizuku Root 模式并重新建立会话；接受当前 UID 的命令可用 `root=false` |
| `dumpsys SurfaceFlinger` 的层 id 解析失败或溢出 | 虚拟屏 SFID 可能超出 `int64` 范围 | 服务按 `uint64` 解析并原样传给 `screencap -d`；不要改成 `int64`/`int`，不要回退到 display 0。只读核对用 `dumpsys SurfaceFlinger --display-id` |
| u2 启动失败或采集报 `hierarchy_unavailable` | 旧 `app_process` 仍在跑旧 JAR、JAR 哈希不符、端口未就绪 | 重启服务触发 `EnsureU2`（校验本地哈希 → 停旧 server → 比对/推送远端 → `/ping`）；JAR 替换后必须重启，进程不会热加载。服务只 `pkill` 固定模式 `^app_process / com.wetest.uia2.Main$`，不影响其他进程 |
| 虚拟屏没有子节点，疑似采集失败 | 空虚拟屏是合法画面 | 公开树只有合成根、无 `children`，是正常空树；不要把它当失败，也不要伪造子节点。空树仍可 `observe`/`end` |
| `can_start=false`、`blocking_code=shell_pending` | 当前活动会话中受管命令仍在执行或终止未确认 | 屏障最长到 `deadline_at + ShellConfirmTimeout + 3s`（默认约执行预算结束后 8 秒）；到界后以 `termination=unknown` 结案让位，不 kill 进程、不删运行目录；`cleanup.execution` 仍为未确认 |
| `status.cleanup=pending` 且 `can_start=true` | 原退休记录的有限自动补偿仍在运行 | 同帧查看 `session`/`cleanup`；补偿最多 12 秒、三轮，不需要等它完成才能 `start` |
| `status.cleanup=unconfirmed` 且 `can_start=true` | 原退休记录的主动补偿已停止，未确认事实保留 | 不得把未知改成 `confirmed`；检查当前能力或创建新会话，不需要无限轮询 `status` |
| `can_start=false`、`blocking_code=device_busy`，且原会话刚结束 | 旧 work/UI/shell 正在最多 5 秒的逻辑交接 | 等待交接或查看原 `blocking_operation_id`；不杀设备进程、不删账本 |
| `can_start=false`、`blocking_code=recovery_pending`/`control_sync_pending` | 当前服务仍在恢复入口或等待 App 当前同步 | 保持服务与 App 运行，修当前 ADB/App/模式/STOP 能力；旧 cleanup 未确认本身不是原因；不需要重启手机 |
| `can_start=false`、`blocking_code=ledger_corrupt` / `ledger_unavailable` | 账本损坏或不可写 | 检查 `/var/lib/mobile-use-vnext` 权限与磁盘；损坏账本需要明确的人工处置（移走并重新部署），不能带病启动 |
| `can_start=false`、`blocking_code=device_busy` | 已有普通工作（start/observe/snap/wait_for/act/app/shell）在进行 | 等该操作完成或用 `status` 查 `blocking_operation_id`；不建队列，不重试并发动作 |
| `can_start=false`、`blocking_code=device_locked` / `device_not_interactive` | 锁屏或熄屏 | 解锁并点亮屏幕；服务不绕过锁屏 |
| `can_start=false`、`blocking_code=control_revoked` | 收到 STOP 后未完成一次新同步 | 等 App 下一拍同步（不再携带 `stop_pending`）后再 `start` |
| `can_start=false`、`blocking_code=mode_not_selected`/`stop_unavailable` | App 模式/通知/停止通道不可用 | 在 App 选择虚拟屏或确认主屏共享；授予通知权限并确认通知频道可用 |
| `409 contract_mismatch` | `X-Mobile-Use-Contract` 缺失/不是 `37`，或 App 契约版本不符；错误体带 `recovery`（`entry=update`、`reference=none`） | 服务与客户端必须同为 `contract_version=37`；升级整组产物，不要只升一侧 |
| 服务启动即退出（退出码 `2`） | `config.json` 的 `adb.timeout_seconds` 大于 15，或其它配置项被拒 | 把该值改回 ≤15（默认 8）后重启；不要用放宽上限的方式绕过 |
| `409 session_expired` | 引用指向的原会话租约已到期；条件等待在准入时不续租已过期的会话 | 重新 `start`，不要重试同一引用；等待期间需要更长租约时先显式 `keepalive` |
| `409 control_revoked`（`wait_for`） | 等待中途 STOP 或 `end` 撤权；MCP 取消与客户端断连同样关闭等待并释放工作位，但由适配器（`call_cancelled`）或传输层收尾 | 用 `status(P)` 确认没有迟到观察；需要继续等待时用新 P 重试，不重放同一 P |
| `401 unauthorized` | Bearer 令牌错误，或用了另一身份的令牌 | 从私有配置核对 agent/control 令牌；两者不能互换 |
| 主机 `18883/mcp` 不通或 401 | 手机适配器未运行、转发失效、填错 token | 看 `device-mcp.log` 与 `pgrep`；重建 `adb forward tcp:18883 tcp:18882`；手机路径填 `.state/deploy.json` 的 `mcp_token` |
| MCP 客户端 403 | `Origin` 未在 `allowed_origins` | 部署时用 `-McpAllowedOrigins` 精确放行并重启适配器；不要填 `*` |
| 手机 `18882` 启动失败 | 端口被占用或配置/二进制不匹配 | 只保留一个适配器进程；检查 `mcp-config.json` 与日志 |
| `409 device_busy` | 已有普通工作占用工作位置 | 读 `blocking_operation_id`；串行化调用 |
| `409 observation_expired`/`target_changed`/`foreground_changed` | 观察已过期（60 秒）或界面变化 | `target_changed`/`foreground_changed` 的重验失败结果通常已带新观察：用它的 O 与新 P 再 `act`；没有 `observation` 时先 `observe`。`409 target_changed` 的 `error.details`（`tap`/`long_press`/`text`/`scroll` 重验）统一为 `phase=revalidate`、`kind`、`reason` 与 `original_ref`（按[接口契约 §6](interface.md#6-post-apiact)条件出现，纯坐标省略）、可选 `changed_ref`/`recovery_attempted`；首响应成功交付新 O 时另有 `candidates` 与 `blocking_refs`，`status(P)` 与重复 P 不返回这两项；raw `swipe` 仍按既有坐标点证明错误形状。先按 `candidates` 中首个 `executable=true` 的 `ref` 用同一新 O 与新 P 重试，并检查 `blocking_refs` 指向的遮挡节点；`recovery_attempted` 非空表示自动恢复已尝试但最终失败，应按 `reason` 与候选重新决策。`reason=lineage_changed` 且返回 `error.details.changed_ref` 时，它指向第一个确实缺失、能唯一确定的具体公开祖先（仅平移的祖先不会被指名）；`bubble_ancestor` 的最近交互祖先变化时指向原先的交互祖先，即使它仍存在；不要重放旧动作 |
| `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`） | `text` 的 ref 目标无法定向绑定唯一合法输入框 | 读 `error.details.candidates`，取首个 `executable=true` 的 `ref` 用同一 O 与新 P 重试；无候选时按包装壳、占位子、受保护、禁用等文本目标原因人工处理；`target_protected` 不提供候选 |
| `act` 结果带 `Result.auto_recovery` | 动作经认领后重验的零派发自动恢复后已进入派发 | 该字段只覆盖 `tap`/`long_press`/`text`/`scroll`；raw `swipe` 的瞬态复检不发布该字段。按 `strategy` 解读：`transient_retry` 为同一请求绑定在 `150ms` 后复验通过，`recovered_ref=original_ref`；`text_rebind`/`container_rebind` 已换绑到恢复后的目标，`recovered_ref` 是该目标在第 2 次重验帧的公共 `ref`，公共投影连续性可能复用原 `ref` 字符串。`recovered_ref` 仅用于诊断本次恢复；后续操作必须基于随本次结果交付的新 O 的树重新定位，或重新 `observe` 取得新的 O，绝不要把 `recovered_ref` 直接传给下一次 `act`。`attempts` 固定 `2`；`outcome=executed` 时无需因恢复再次重试或重新观察，纯坐标请求省略 `original_ref` 与 `recovered_ref`。未出现该字段表示本次派发未经该字段覆盖的自动恢复；不代表未做重验 |
| `409 text_submit_not_executed` | 复合 `text` 写入已确认、提交确定未派发（`outcome=partial`） | 结果通常已带新的 ready O，直接用它继续；没有新 O 时按 `recovery entry=observe` 获取现场；不要重放原文字，也不要自动补发 ENTER |
| `504 action_result_uncertain` | 输入已派发但结果无法确认 | 用 `status(P)` 查询原结果，再用一次新 `observe` 收窄不确定性；不重放。窗口在调用返回时已关闭，不阻止后续普通工具；该事实保留在原 P 的 `uncertain` 与账本窗口状态中，不等于 `cleanup.execution` 未确认 |
| App 进程重建或服务重启 | 服务实例变化、App 实例变化 | 服务实例变化后 App 会作废旧命令；App 实例变化会按 `app_restarted` 撤销旧会话，服务正常退出按 `service_shutdown` 撤权。等待新的恢复结果，不沿用缓存状态 |

## 8. 正常停止与资源确认

推荐顺序：

1. 结束 Agent 会话：`POST /api/end`（引用 O/P）或由 App 触发 STOP；
2. 读取同一原会话的 `POST /api/status`：`pending` 表示有限补偿仍在运行，最多 12 秒；
   `complete` 表示适用事实已确认，`unconfirmed` 表示主动补偿已停止且未确认事实保留；
3. 需要物理排障时再核对 App 历史与 SurfaceFlinger 中本次 owned 虚拟屏；
4. 可执行 `service.sh stop`；服务退出本身仍不把未确认资源写成已释放。

`service.sh stop`、进程崩溃、`/health` 正常都不等于资源已释放。服务退出时会撤权并启动收尾，
但收尾结果只来自证据；`cleanup=unconfirmed` 时保留账本与现场，按上一节排查。该历史事实不再
要求先 `confirmed` 才能建立后续会话。

## 9. 边界与禁止事项

- 不在 Windows 上运行服务或把 Windows 文件时间/日志当作耐久证据；账本目录 fsync 的目录项
  在 Windows 被跳过。
- 不手工编辑 `recovery-ledger.json` 或服务/App 的 `messages.json`；不在未确认收尾时删除
  状态目录；不以 `kill -9` 或重启 App 当作清理完成。
- 不用卸载 App、`pm clear` 或删除消息文件解决签名、契约或配对问题。
- 不在虚拟屏上显示控制 App 界面；采集发现控制包可见节点会直接失败。
- 不把令牌、节点树、输入正文、截图、原始 `dumpsys`/logcat 输出贴进仓库或工单。
- 服务只提供 [接口契约](interface.md) 列出的端点；观察附加图用 `observe`/`act`/`wait_for`
  的 `image=true`，当前屏单图用 `snap` 的顶层 `image`。MCP 由独立 `device-mcp` 进程提供，
  不并入设备服务的端口。

## 10. MCP 入口

`cmd/device-mcp` 是独立的 MCP 适配进程，可用 stdio 或 Streamable HTTP 运行；它通过
`internal/client` 访问服务的 `/api/<tool>`，不接触设备或账本。工具目录、schema、结果与
取消语义见 [MCP 入口](mcp.md)；客户端 API 见 [Go 客户端](client.md)；完整接入示例见
[Agent 接入指南](integration.md)。

### 10.1 默认：手机适配器

部署会把 linux/arm64 的 `device-mcp` 和手机侧私有 `mcp-config.json` 安装到 chroot，并在
手机 `127.0.0.1:18882` 启动 HTTP 入口：

```text
手机内：  http://127.0.0.1:18882/mcp
主机转发：http://127.0.0.1:18883/mcp
```

主机 MCP 客户端填 URL 与 `Authorization: Bearer <mcp_token>`；`mcp_token` 在
`.state/deploy.json`，同一个值也在 chroot `/opt/mobile-use-vnext/mcp-config.json` 的
`http.token`。它不是 `agent_token`，也不是控制 App 的 `control_token`。

```powershell
adb forward tcp:18883 tcp:18882
$mcpToken = (Get-Content .state/deploy.json -Raw | ConvertFrom-Json).mcp_token
# 客户端：URL=http://127.0.0.1:18883/mcp, Authorization: Bearer $mcpToken
```

无 token 的 `/mcp` 返回 `401` 是正常的监听证明；带 token 使用 `GET` 返回 `405` 也是正常，
MCP 客户端应使用 POST。手机内 Android 宿主直接使用 `127.0.0.1:18882/mcp`，不经过转发。

手机适配器的配置由部署生成，字段为 `service.base_url`（18880）、`service.agent_token`、
`transport=http`、`http.listen`（18882）、`http.token`（即 `mcp_token`）与
`http.allowed_origins`。需要放行带 `Origin` 的客户端时，部署时传
`-McpAllowedOrigins 'http://127.0.0.1:3000'`，不要使用通配符。

### 10.2 可选：主机适配器

只有宿主只支持 stdio，或要在主机本地监听 MCP 时才需要。主机工具与探针由同一入口构建：

```powershell
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

产物为 `build/device-mcp.exe` 与 `build/mcp-probe.exe`；`build/host-tools-manifest.json` 记录
发行号、契约号、源码身份、工具目录 count/sha256 与两个 exe 的路径/大小/SHA-256。Windows
工具必须在 Windows/amd64 下构建，不把 linux/arm64 的 `device-mcp` 改后缀当 exe。

主机私有配置 `.state/mcp-config.json`（0600，不入库）：

```json
{
  "service": {"base_url": "http://127.0.0.1:18881", "agent_token": "<agent-token>"},
  "transport": "stdio",
  "http": {
    "listen": "127.0.0.1:18882",
    "token": "<host-mcp-token>",
    "allowed_origins": []
  }
}
```

```powershell
# stdio：由 MCP 宿主拉起的子进程
./build/device-mcp.exe -transport stdio -config .state/mcp-config.json

# 主机 Streamable HTTP：独立进程，宿主以 bearer 认证连接
./build/device-mcp.exe -transport http -config .state/mcp-config.json
```

主机适配器的 `http.token` 是另一个独立口令；`service.agent_token` 与 `http.token` 必须
不同，`base_url` 与 `http.listen` 必须是 loopback。主机 HTTP 入口使用主机 `18882`。
访问手机适配器使用主机 `18883`，部署通过 `adb forward tcp:18883 tcp:18882` 将该端口
转发到手机 `18882`。

HTTP 入口的每个请求都需要 `Authorization: Bearer <MCP token>`；携带 `Origin` 时必须命中
`allowed_origins`。缺失/错误令牌返回 `401`，不允许的 Origin 返回 `403`。MCP 会话按请求
隔离；现代协议只接受 `2026-07-28`；旧版 `initialize` 收到 `2025-11-25` 生命周期答复后
应断开，不提供旧协议回退。`server/discover` 与兼容 `initialize` 发布同一份 server
instructions（完整树语法与跨工具调用规则）；工具描述只保留各自用途、参数/默认与恢复路径。

stdio 的 `notifications/cancelled` 与 HTTP 的请求 SSE 流关闭都映射为本次调用取消。
有本次 P 且取消策略要求收尾时，适配进程发起有界 `end(P)`。`status`、`inspect`、`diagnose`
无本次 P。`snap` 与 `app.find/list` 有本次 P，取消时仅中断读取。这些读取均不调用 `end`。
连接断开或发起 `end` 后，仍须按 `status(P)`/`status()` 和收尾结果判断原执行链的状态。

### 10.3 结果模式

默认 `text` 发送紧凑文本与图片；`both` 同时发送紧凑文本、结构化结果与图片；`structured`
发送完整结构化结果与图片，错误时附最小诊断文本。模式只改变表示，事实和图片一致。HTTP
客户端在每个请求上设置 `X-Mobile-Use-Result-Mode: both` 或 `structured`，不设置时使用进程
默认。空值、多值、逗号、前后空白或非法值返回 `400`，不会执行工具；该头不传给设备服务。

```powershell
./build/device-mcp.exe -transport stdio -config .state/mcp-config.json -result-mode text
$env:MOBILE_USE_MCP_RESULT_MODE = 'structured'
./build/device-mcp.exe -transport stdio -config .state/mcp-config.json
Remove-Item Env:MOBILE_USE_MCP_RESULT_MODE
```

优先级为显式 `-result-mode` > 环境变量 > `text`。显式空值与非法值退出 `2`，不回退。
HTTP 进程也可用同一参数设置默认值，每请求头优先。结果文本以 `result v4 <ok|err>` 开头、
`end result` 结束；常规成功省略 `outcome=executed`，错误结果、`not_executed`、`uncertain`、
`partial` 与带 `state=` 的重放摘要显式输出 `outcome=…`。观察摘要是单行 `obs`，普通树使用
`tree v5`，详细补看使用 `inspect v3`；
`both`/`structured` 保持完整 `Result` JSON。错误最小诊断以 `diagnostic v1 is_error=true` 开头、
`end diagnostic` 结束。缺少对应终止行表示文本被宿主截断，可改用 `structured`，或通过
`inspect` 的 node/query 收窄。成功的 `structured` 结果可以是 `content=[]`，不接受它的宿主
使用 `both`/`text`。详细语法、取消保留键与图片规则见 [MCP 入口](mcp.md)。

探针自身的默认检查模式是 `both`（与适配器的默认 `text` 无关）；可用
`-result-mode text|structured` 检查其他投影，例如：

```powershell
go run ./scripts/mcp-probe -config .state/mcp-config.json -binary build/device-mcp.exe -transport stdio -result-mode text
```

### 10.4 MCP 探针

- `mcp-probe` 的 `-transport http-remote` 只连接已运行的手机适配器，不启动或停止远端进程；
  `-suite app-lifecycle` 只操作受控 test-target 包，要求原会话为 virtual，不自动切换显示模式。
- 探针把 live `server/discover` 的 instructions 与构建内固定说明源逐字节比较，并附加兼容
  `initialize` 检查，工具目录和清单按 [MCP 入口契约](mcp.md#1-协议与进程边界) 核对。

```powershell
./build/mcp-probe.exe -transport stdio -binary ./build/device-mcp.exe -config .state/mcp-config.json -result-mode text
./build/mcp-probe.exe -transport http -binary ./build/device-mcp.exe -config .state/mcp-config.json -result-mode structured
# http-remote：操作者准备的私有配置（transport=http、service.base_url=http://127.0.0.1:18881、
# http.listen=127.0.0.1:18883、http.token=mcp_token）；该入口对应手机适配器，不启动本地子进程。
./build/mcp-probe.exe -transport http-remote -config .state/probe-phone-config.json -result-mode text -suite app-lifecycle -timeout 600
```

`http-remote` 与 `app-lifecycle` 只证明本次配置指向的手机入口与受控 test-target 路径；仍需
配合实际宿主的 `tools/list` 与发布清单身份，不把探针子进程结果当成宿主刷新证明。

## 11. 消息中心

- Agent 调用 `POST /api/notify` 后，消息先进入服务有界队列；App 每秒同步取下未确认消息，
  写入私有 `messages.json` 后在下一次同步确认。确认只释放服务端队列，不代表已显示/已读。
- 消息中心是界面内的单页应用路由 `/messages`：列表只承载元数据与单行摘要，摘要按
  Unicode 码点截断至 120 个；正文按消息 ID 按需从本机存储读取，显示在 `/messages/<M id>`
  详情页。列表提供「全部」/「未读」过滤与「全部已读」，详情页提供「复制全文」，运行详情
  抽屉提供「复制摘要」。
- 新消息发到独立通知频道 `agent-messages`；点击通知打开对应消息详情，消息已在本机淘汰时
  回落到列表。打开详情或点「全部已读」才在本机标记已读并更新角标，单纯浏览列表不改变已读；
  任何已读都不向服务或 Agent 回报。
- 服务重启后未确认消息按原 ID 重发；App 按 ID 去重，不会重复列表项或重复通知。App 私有
  消息与已读不因服务实例变化、App 覆盖安装或 Activity 重建而清空。
- 不把消息正文写入服务日志、App 诊断、账本或发布清单。需要排查投递时只看受控计数/ID 与
  App 消息列表的摘要，不导出正文。

```bash
# 服务侧队列规模（不打印正文）
adb -s 127.0.0.1:5555 shell su -c 'wc -c /data/local/chroots/debian13/var/lib/mobile-use-vnext/messages.json'
# App 私有消息文件权限（不打印正文）
adb -s 127.0.0.1:5555 shell su -c 'ls -l /data/data/com.mobileuse.vnext/files/messages.json'
```

## 12. 整组发布、回退与服务重启演练

整组发布以 `docs/release.md` 为准。操作顺序固定：

1. 准备并核验构建、清单、契约号与工具目录；未核验的目录不得部署。
2. 用旧版本结束活动会话/STOP，并等待最多 5 秒的旧逻辑交接。记录执行链、
   task/recents/display 的 `pending`/`complete`/`unconfirmed`；不等待物理清理无限完成，
   也不强停 App 把缺少描述当已清理。
3. 停止本仓库的控制 App、设备服务与手机 MCP 适配器，安装整组产物（`adb install -r`，保留
   App 私有数据）；过渡期保持不可准入。安装失败时保留现场，不以卸载/清库重试。
4. 启动新服务、手机侧 MCP 适配器与 App；要求 release/contract 与清单一致、
   `can_start=true`、STOP 可用，当前 App/设备/账本能力就绪。旧 cleanup 可仍为
   `unconfirmed` 并与原 session 同帧展示。默认虚拟屏，主屏共享需要用户重新确认。
5. 若使用主机侧适配器，先辨认实际镜像路径与承载进程，结束旧活动调用并停止该精确进程，
   按 `build/host-tools-manifest.json` 替换 `build/device-mcp.exe` 与 `build/mcp-probe.exe`；
   再重启实际 MCP 宿主进程/连接并重新发现 13 工具目录。只替换磁盘文件不算完成，也不宽泛
   终止所有同名进程。
6. 运行相关最小闭环与回归；任何阶段失败都保持普通准入关闭并记录失败阶段。

回退是另一轮受控部署：安装上一组已核验产物、重新确认资源与准入；不自动回放旧操作、不恢复
主屏授权、不清空消息或归属来凑兼容。旧二进制无法读取已迁移数据时明确不能直接回退。

服务重启恢复演练（活动会话/资源存在时）：

1. 构造活动会话并使用虚拟屏；记录 `status` 的会话、`cleanup` 与显示。
2. 停止服务：`service.sh stop`（SIGTERM 路径）或受控 `SIGKILL` 路径；不得删除账本。
3. 启动服务与 App。旧 session 转退休记录；版本 3/4/5 中已发出预算且未完成的补偿先持久化为 `unconfirmed`。
   不恢复旧会话、不重放动作。新会话只需等待当前 App/设备/账本能力与最多 5 秒逻辑交接。
4. 按 `status.cleanup` 记录执行链、task/recents/display；`unconfirmed` 作为原会话事实保留，
   不阻止 `can_start=true`。
5. 若当前 `can_start=false`，按 `blocking_code` 修当前能力；不以重启、删账本或清 App 数据绕过。

## 13. Shizuku 开发运行

Android 16 ARM64 手机上先启动 Shizuku。主机使用控制 App 的签名构建入口：

```powershell
pwsh -File android-control/build.ps1 -ShizukuDevelopment
```

`android-control/build/control-shizuku.apk` 同包同签名，包含 ARM64 设备服务与固定 u2 JAR。
同一 Shizuku 开发构建同时允许 `primary` 与 `virtual` 会话。开发 APK 与内嵌 Go 设备服务必须来自
同一源码提交（配套只支持同一次构建），包名与控制证书不变、`versionCode` 不变；显示助手与按次绑定的
显示 UserService 是开发构件，不是正式发布产物。
对已确认的目标设备用 `adb -s <serial> install -r` 覆盖安装，保留 App 私有数据。
通过 `run-as com.mobileuse.vnext` 将 UTF-8 JSON 写入 App 的 `files/` 目录，文件权限用 `0600`。

| 文件 | 字段 |
| --- | --- |
| `shizuku-development.json` | `port` 为 1–65535 的空闲回环端口。`agent_token` 用于工具 HTTP 认证。`bridge_token` 为独立的 64 位小写十六进制令牌。可选 `timeout_seconds` 为 1–15 的整数，缺省为 8。 |
| `connection.json` | `base_url` 为同端口的 `http://127.0.0.1:<port>`，`token` 用于 App 控制认证。 |

三种令牌必须两两不同。写入配置后打开控制 App，授予项目 Shizuku 权限和通知权限，再确认目标模式
（主屏共享或虚拟屏）。App 在 `files/shizuku-runtime/` 生成私有服务配置、账本和桥接套接字。工具使用
设备端配置的回环端口，主机可用 `adb forward` 转发。以认证的 `POST /api/status {}` 检查准入，用
`POST /api/start {}` 建立会话。

虚拟屏启动时观察以下受控事件与结果：

- 两阶段准备：Go 经桥接发送私有 `prepare_display`（携 App 实例 UUID 与创建命令 UUID）。
  App 为该次尝试独立绑定专用显示 UserService，实际执行 UID 必须为 0 或 2000，且与当前传输代次
  锁定的 UID 一致，准备成功后才投递 `create_display`。UID 0 使用 `ownerPackage=com.mobileuse.vnext`，
  UID 2000 使用 `ownerPackage=com.android.shell`。成功回执带显示名 `MobileUseAgent-<创建命令 UUID>`。
- 准备失败：`create_display` 未派发，`start` 结果为 `not_executed`；只按 `dispatched=false` 或派发
  前失败判定，不要把准备失败当作已创建。
- 丢屏：App 在已就绪后检测到该次尝试显示丢失时，经 `POST /v1/control/sync` 上报 `display_lost`
  （`create_command_id`、`display_id`、`generation`）；引擎在短锁内否决 `starting` 激活或撤销
  `active` 会话并收尾，诊断记录 `display_lost`。旧代次、旧 App 实例或不匹配事件只记诊断。
- IME：Shizuku 路径优先隐藏并读回；明确拒绝时采用系统默认，读回不完整时记为未知。降级或未确认只
  写入白名单诊断日志与 App 本地诊断摘要，不是创建成功的条件。
- 定向输入：`input -d <正 ID>` 为私有桥接命令，须与当前活动尝试（已 ready、Shizuku 尝试、助手存活、
  App 实例与创建命令一致）完全匹配，仅接受 `-d 0..9999`；`-d 0` 保持主屏原行为，正 ID 不降级为
  主屏，STOP、丢屏、解绑或连接代次变化后立即失效。

在控制 App 的「接入信息 → 组件状态」或「运行详情 → 自部署与组件状态」查看「接入模式」。
该行显示 `Root (UID 0)`、`Shell (UID 2000)` 或「未知」，自部署状态未发布或后台停服时显示「未知」。

停止操作沿用控制 App 中的 STOP 入口。失联或切换 Shizuku 接入模式导致旧通道断开时，原会话随即
撤权。恢复 Shizuku 授权或绑定后，新代次重新核验 UID；等待 `can_start=true`，再用新的 P 建立会话。
另一 UID 遗留的受管 shell 保留原域归属，当前代次不跨域强杀或删除；缺少结束证据时在既有清理预算内
记为 `execution=unconfirmed`，也不阻塞新会话准入。

开发构建的观察、截图、输入、预览与能力门禁见[接口契约](interface.md)与[控制端协议](control-protocol.md)。
