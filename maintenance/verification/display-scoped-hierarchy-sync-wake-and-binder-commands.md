# 按屏层级抓取、按键轻重验、并行编码、控制同步唤醒与系统命令直调 — 验证记录

2026-12-09。本记录覆盖提案
[display-scoped-hierarchy-sync-wake-and-binder-commands](../proposals/implemented/display-scoped-hierarchy-sync-wake-and-binder-commands.md)
（基线 `d2e3fd1`）的实现、单测、发布构建与真机闭环。**涉及实机**：Redmi
`24117RK2CC`（Android 16 / SDK 36，HyperOS，Root UID 0，虚拟屏模式）。

结论分层：§2–§4 为已实现与已单测；§5–§8 为已实测。未执行项见 §9。

## 1. 实现提交与产物

| 项 | 值 |
| --- | --- |
| 实现提交 | `dbb1998045ea78f0e8802c634b7e70a8a5440ee4`（干净树） |
| 发行 / 契约 / versionCode | `0.63.0` / `48` / `65` |
| 版本源 | `release/versions.json`（`source_commit=d2e3fd1`，本次基线） |
| 手机 APK | `build/release/control.apk`，`23,186,661 B`，SHA-256 `3af4c6ba67a94d69d186562332eeb6a6648364842e9fc60647305915651d6137` |
| Windows 探针 | `build/mcp-probe.exe`，`10,053,120 B`，SHA-256 `694331627a21e8f6b8b210f4a63d142dc77f3b0dd6bfab54c06fba37472daf73` |
| 工具目录指纹 | `6d5e804679710094e698c2301b210a2923b52ad78707602cec21ebd0c6367d43`（14 工具） |
| 签名证书 SHA-256 | `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |

`pwsh`（7.6.6）从该干净提交构建；`scripts/verify-manifest.ps1` 与
`scripts/build-host-tools.ps1 -VerifyOnly` 均输出 `PASS`，两份清单的
`source_commit` 为 `dbb1998…`、`source_dirty=false`。归档提交仅修改
`maintenance/`，不重编产物；`verify-manifest.ps1` 按精确 HEAD 校验，因此在归档
HEAD 上直接复验会要求从该 HEAD 重建（既往归档同样如此）。本记录中的产物、安装与
探针结论均对应 `dbb1998` 的构建。PowerShell 5.1 的
`ZipArchive` 把 native 条目写成 `Deflate`（内容未压缩）而被 `Stored` 门禁拒绝，
与 0.58.0 记录一致，改用 `pwsh` 后通过。

## 2. 全量测试（主代理执行）

| 命令 | 结果 |
| --- | --- |
| `pwsh scripts/test-nonengine.ps1` | 17 包全 `ok`（`internal/engine` 显式排除） |
| `pwsh scripts/test-engine.ps1` | 911 个顶层用例 / 16 个互斥分组全部 `ok`，墙钟 `107.9s` |
| `pwsh android-control/test.ps1` | 24 项纯 JVM 测试、`tsc --noEmit`、75 项 Vitest 全过 |
| `GOEXPERIMENT=jsonv2 go vet ./...` | 无输出（通过） |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 通过 |
| `pwsh scripts/generate-version.ps1 -Check` | `release=0.63.0 contract=48 android_version_code=65` |
| `git diff --check` | 通过 |

新增/加强的定向用例：

- JVM：`ShizukuHierarchyXmlTest`（查询参数闭集、错误分类、帧内窗口缓存命中与
  不解引用空窗口）、`ShizukuU2HttpTest`（认证、GET 带体 400、Keep-Alive、
  首请求按接入时刻的绝对截止、跨请求截止重置、错误关闭）、
  `ShizukuRulesTest`（8 条 `BinderShellSpec` 与 `mutating`、`recents` 并入
  `BinderDumpSpec`、`boot_id`/4 条 `getprop` 白名单）、
  `ShizukuBinderCommandRunnerTest`（单锁终态、迟到 EOF、溢出优先、写操作不回退、
  `writeAttempted` 禁止误回退、中断封闭派发）、`DisplaySyncWakeSchedulerTest`
  （准入、25/75ms 跟拍、代次/控制代次、命令已交付/已执行、换实例/STOP/失败取消、
  新跟拍取消旧回调）。
- Go：`TestFetchHierarchy*`（优先 `/hierarchy`、仅 404 回退、404 晚于预算不回退、
  500 分类、重定向/401/405/空体/异根/多根/根外文本均拒绝）、
  `TestCaptureUsesDisplayScopedHierarchyEndpoint`、
  `TestCaptureRejectsMalformedHierarchyDocuments`、
  `TestExecutionIdentity*`（同代次复用、unknown 回执后重验、显式回退、迟/失效不提交、
  可信 UID `2000→0` 漂移）、`TestActKeyRevalidation*`（0 帧抓树、tap 仍全量、
  证据帧、unknown 不补抓、虚拟屏控制 UI、证据期间 STOP）、
  `TestActKeyDispatchesWithoutPreDispatchCapture`（真实 `Act` 路径）、
  `TestObserveImage*`（真实并发屏障、STOP 不等待、验证失败不等待、树失败只读图、
  读图失败省略第二次 Probe）、`TestDefaultSettle*`/`TestSettlePolicySplits*`/
  `TestVirtualStartUsesStartVirtualTier`、`TestOpenApp*RecordsSettleAnchor`
  （虚拟屏启动/复用与主屏启动/复用四处）、`TestOpenAppPrimary*`。

## 3. 与提案的差异

| 项 | 结论与理由 |
| --- | --- |
| 帧内窗口缓存容器 | 提案写作 `SparseArray<WindowMeta>`；实现使用纯 Java `WindowMetaCache`（`HashMap`）以让 JVM 单测直接证明“200 节点只读一次窗口元数据”。仍是单帧局部、帧末即弃，无跨帧共享。 |
| 唤醒调度代次 | `onPrepared` 的调度纪元取控制 `commandEpoch`，`prepEpoch` 仅用于 `hasPreparedDisplay` 的注册准入。这样完成的同步响应可用同一控制代次匹配；旧代次响应/失败不会取消新唤醒。 |
| HTTP 首请求截止起点 | 在 `accept()` 处记录绝对截止并传入连接循环，晚调度到 worker 的连接不会重新获得 15 秒。 |
| 原始层级响应严格性 | 除提案要求的 200 原始 XML 外，额外要求唯一 `hierarchy` 根且根外无非空白文本；多根、异根或根外文本均按受控 `hierarchy_failed` 拒绝，不合成空屏。 |
| 跟拍时序 | 25/75ms 跟拍由一次成功同步完成回调排程；新跟拍取消尚未触发的旧回调，耗尽即失效；失败时只在该代次确有合并请求时补发一拍。 |
| `dumpsys activity recents` | 并入 `IBinder.dump("activity", "recents")`；未改动其它 4 条只读 dump 白名单。 |

无提案判据、契约字段或时序语义的偏离。

## 4. 手机单 APK 覆盖安装

```text
adb install -r build/release/control.apk   -> Success
versionName=0.63.0  versionCode=65
firstInstallTime=2026-12-03 07:59:15（不变）
lastUpdateTime=2026-12-09 20:25:02
```

App 私有数据保留（root 只读核对）：`files/self-deploy/{config.json,connection.json,
mcp-config.json}`、`files/messages.json`、`state/recovery-ledger.json` 与
`state/device-service.lock`、`artifacts/`、`logs/` 均在；`connection.json` 与
`mcp-config.json` 仍为升级前内容。启动 App 后 `libdevice_service.so` 与
`libdevice_mcp.so` 进程运行。

## 5. 实机闭环与同口径耗时

`/health` 返回 `{"status":"ok","contract_version":"48",...,"release_version":"0.63.0"}`；
`/api/status {}` 返回 `can_start=true`；`/mcp` 匿名请求返回 `401`。
以下为 0.62.0 基线（提案 §1.1，同一设备/模式）与本次 0.63.0 的对照，均为 HTTP
端到端墙钟，单次或多次样本，不设绝对毫秒卡点。

| 路径 | 0.62.0 基线 | 0.63.0 实测 |
| --- | --- | --- |
| 稳态虚拟屏 `start`（4 轮） | p50 `2766.0ms`（`2644.4–3036.9`） | `1145.7 / 1100.1 / 1221.3 / 1105.8ms`；另有动作会话 `1080.6–1235.8ms` |
| `end` | p50 `6.2ms` | `11.5–17.5ms`（清理异步，不计入 end 返回） |
| 空虚拟屏 `observe(full)` | p50 `131.7ms` | `67.3 / 73.4ms` |
| 空虚拟屏 `observe(image=true)` | p50 `519.3ms` | `437.0ms` |
| 空虚拟屏 `snap` | p50 `386.1ms` | `448.0ms`（`screencap` 主导，本提案不替换） |
| `com.android.settings` `observe(full)` | p50 `369.7ms` | `169.9 / 255.7 / 302.4ms` |
| `com.android.settings` `observe(image=true)` | p50 `761.4ms` | `594.5ms` |
| `com.android.settings` `snap` | p50 `457.0ms` | `457.4ms` |
| `com.android.settings` `act(key DPAD_RIGHT)` | p50 `1099.5ms` | `750.1ms` |
| `com.android.settings` `act(key, image=true)` | p50 `1917.4ms` | `1067.1ms` |
| `com.android.settings` `act(tap)`（搜索入口） | 未单列 | `1069.4ms` |
| `com.android.settings` `act(scroll down)` | 未单列 | `1876.4ms`，`effect=observed` |
| `com.android.settings` `app.open` 冷启 | `1973.8ms` | `1357.8 / 1407.3 / 1508.6 / 1868.8ms` |
| `com.android.settings` `app.open` 复用 | `1259.4ms` | `743.5ms`，`reused=true` |
| `com.mobileuse.probe` `app.open` 冷启 | `2384.1ms` | `1175.0 / 1197.7ms` |
| `com.mobileuse.probe` `app.open` 复用 | `1087.5ms` | `521.6ms`，`reused=true` |
| `com.mobileuse.probe` `act(text, auto_submit=false)` | 未单列 | `604.3ms` |
| `com.mobileuse.probe` `act(tap)` | 未单列 | `672.3ms` |
| `app.close`（settings / probe） | 未单列 | `712.7–1139.0ms` / `671.7–799.0ms`，`complete=true` |

闭环内 `start → observe(full/image) → snap → app.open(settings 冷启+复用) →
observe → act(key) → act(key,image) → act(tap) → act(scroll) → app.open(probe 冷启/
复用) → act(text) → act(tap) → app.close → end` 全部 `executed`，后观察/收尾无
`control_ui_on_virtual_display`、无 `stale_screen`，最终 `end` 返回
`cleanup`（异步进入确认，随后 `status` 显示 `cleanup.state=complete`）。

关注点：`act(scroll)` 仍按 `ActGesture` 的 `InitialDelay=500ms + MinDwell=175ms`
运行，未在本提案范围内调整；`snap` 仍由 `screencap` 主导，符合 §7.2 的能力边界。

## 6. 直调 exec 差分（tracefs）

在 Root 下启用 `sched_process_exec`，以 `trace_marker` 圈定“warm `start` →
`observe(full)` → `end`”窗口；另以 `/api/shell` 的 `id -u` 与 `wm size` 作为阳性
对照。结果（窗口内 `sched_process_exec`）：

- 直调窗口：仅 `sh`/`app_process`（Shizuku U2 包装启动）、`idmap2` 与周期性 Magisk
  `busybox` 噪声；**没有** `/system/bin/wm`、`/system/bin/am`、`/system/bin/cmd`
  的 exec 行，也没有受管 shell 的 `setsid`/`sha256sum`/`mkdir`/`printf`/`id` 子进程簇。
- 阳性对照：`/api/shell id -u` 与 `wm size` 窗口出现 `/system/bin/id`、
  `setsid`、`sha256sum`、`mkdir`、`printf`、`sleep` 等受管 runner 子进程，证明
  追踪能观察到该路径。
- 另一段 `start → app.open(settings) → app.close → end` 窗口同样没有
  `wm`/`am`/`cmd` exec；窗口中出现的 `dumpsys`/`getprop`/`which` 行属于 Settings
  启动与系统范围噪声，未对应本服务的直调白名单路径（同窗口无 runner 子进程簇）。

因此，本次 `start` + `app.open` + `app.close` 样本的命令路径未触发
`wm`/`am`/`cmd` 进程；0.62 的进程路径保留为未命中的回退分支，未在实机触发。
`ExecutionIdentity` 的 `getprop ro.serialno` 与 `boot_id` 进程内直读在该
warm 窗口内没有出现对应的 `getprop`/`cat` 子进程；另一窗口出现的个别
`getprop`/`which`/`dumpsys` 行属于 Settings/系统噪声，且与受管 runner 子进程簇
不同时出现。

## 7. Windows 独立探针（手机 HTTP MCP）

按 `docs/runbook.md` §4/§6：

```text
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
build/mcp-probe.exe -transport http-remote -config <仓库外临时配置> -result-mode text \
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

实际 MCP 监听端口为控制 App 配置中的 `127.0.0.1:18882`（非默认 18881），按实际
配置转发。结果 `RESULT PASS`：14 工具目录、两份清单 SHA、`server/discover`、
`act_scroll_schema`、`act_key_schema`（59 键）、`status can_start=true`、
`start`/`observe(image=true)`/`snap`/`wait_for`/`shell`/`inspect`/`act(key BACK)`/
`end`/`cancel` 全部 PASS。探针会话结束后 `can_start=true`。

## 8. 审查与审计结论

- 独立实现审查（gpt）：两轮发现 2 个 blocker（STOP 前普通同步竞态、空窗口回收
  解引用）与 4 个 major（回退外部 fd、验证后 STOP 误报、清理等待超预算、异根/多根/
  根外文本 XML）及若干测试缺口；全部修正并复检。最终结论：无剩余 blocker/major。
- 正式文档审计（deepseek-workbuddy）：首轮 8 个版本漂移 + 3 个措辞问题，修正后
  复检 `CLEAN`（含 `integration.md`/`mcp.md` 的 47→48 同步与节拍说明位置）。
- 文档边界：`docs/` 只写已实现架构/契约/运维；本记录与提案归档位于
  `maintenance/`。

## 9. 未执行与边界

| 项 | 结论与原因 |
| --- | --- |
| `app.claim`/`app.handoff`（`am display move-stack`）实机 | 未执行：会话期间主屏 live 任务仅为 `com.miui.home`、Clash、QQ 与控制 App，没有受控可移栈任务；按提案 §8.2.3 记录前置条件。白名单、`mutating` 标记与 runner 由 JVM 单测覆盖；`app.open`/`app.close` 的 `am start -W`/`am stack remove` 已实机闭环。 |
| ROM 拒绝 `IBinder.shellCommand` / `SystemProperties` 的本地前拒回退 | 未触发：本次 `wm`/`am`/`cmd`/`getprop`/`boot_id` 直调均成功；回退分支由纯 Java runner 与 Go 单测覆盖（只读零写入前可回退，写操作跨边界不回退）。 |
| `-race` 竞态检查 | 未执行：Windows 构建机无 C 编译器，`cgo` 不可用。 |
| 图片编码多线程、`screencap` 底层替换、服务端长轮询、批量/连击动作 | 提案明确非目标，未实现。 |
| 依赖 Agent 宿主的配置与重连 | 由用户处理；本记录只证明磁盘产物替换、独立探针与手机端闭环。 |
| 活跃期强杀/系统重建恢复 | 不在本提案范围；既有恢复测试与 0.62 记录保持。 |
