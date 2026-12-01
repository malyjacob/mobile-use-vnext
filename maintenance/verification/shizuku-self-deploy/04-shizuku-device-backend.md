# Shizuku 04 主屏设备后端验证记录

日期 2026-12-01。实现提交 `6be3970d1fc2b6ca493215a4a1cfaeb8dd97f996`，基线 `d48739c08c27fcc2bc5e7a2355da81cce193708f`，提案审阅修订 `67c7d22`，失联修复提交 `a138322c66eac07c6fbe4aec299df459f3f1008c`。前置为 [01 回执边界](01-command-execution-boundary.md)、[02 制品生命周期](02-uiautomator-artifact-and-lifecycle.md)及 [03 APK 探针](03-apk-runtime-probe.md)。

## 定向检查与构建

Windows Go 1.27.1，`GOEXPERIMENT=jsonv2`。使用 Android SDK 平台 37.0、build-tools 36.0.0、JDK 17、Node 24、pnpm 11。仅运行必要定向检查，按用户确认跳过全库及 Go 引擎测试。

| 检查 | 结果 |
| --- | --- |
| Windows `go test ./internal/android ./cmd/device-service -run 'Test(Shizuku\|NewShizuku\|.*Config\|.*Backend)' -count=1` | 通过，覆盖默认 ADB 配置、Shizuku 配置、旧代与缺代零派发、断连回执、认证与重定向、固定制品及截图上限。 |
| Linux/amd64 `go test -c ./internal/android/shizuku`，在 WSL 执行测试二进制 | 8 项通过。隔离副本分别移除代次校验和错报提交后断连，两次反向对照均触发失败。收紧活动数据连接关闭后定向复验通过。 |
| `go test ./internal/android -run '^(TestInputReceiptSeparatesRemoteExitFromTransport\|TestSetTextRequiresCompleteMatchingResult\|TestCaptureImageReturnsPNGWithReadStart)$' -count=1` | 通过，覆盖 ADB 回执、RPC 文本结果和 PNG。 |
| OnePlus 初次就绪故障反向对照 | 包装可监听，Go 送出两个 `Accept-Encoding`，包装返回 `400`。收紧测试服务头检查后原实现转红。Shizuku HTTP 传输禁用自动压缩头后，认证/无重定向与固定制品生命周期两项测试转绿，实机就绪并完成 RPC。 |
| `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build -o build/verify/04/device-service ./cmd/device-service` | 通过。最终 ELF SHA-256 `3df660b53be4b94ee51c54c94934156f9b673788afd7a07b73d2c8e731b7c891`。 |
| `pwsh -File android-control/build.ps1` | 通过，标准 APK 248,688 B，满足 512 KiB 上限。 |
| `pwsh -File android-control/build.ps1 -ShizukuDevelopment -DeviceService build/verify/04/device-service` | 修正 Windows D8 多 JAR 参数拼接后通过。最终开发 APK 18,140,163 B，SHA-256 `86258616caea9dc4becf837b0db1eb599b4e0d1daa3037ba158a025fba01996`。ELF 为 STORED、16 KiB 对齐，清单确认 `debuggable`、`extractNativeLibs` 和 Shizuku Provider。 |
| 修复提交 `a138322` 的 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOEXPERIMENT=jsonv2 go build -o build/verify/04/device-service ./cmd/device-service` | 通过。干净工作树，未改 Go 源码。ELF 14,605,005 B，SHA-256 `66044239994b39ee78d8d4741f77a109c0bbadd4c1ccb7270e55324ede9e0db9`。 |
| 修复提交 `a138322` 的 `pwsh -File android-control/build.ps1 -ShizukuDevelopment -DeviceService build/verify/04/device-service` | 通过。开发 APK 18,140,163 B，SHA-256 `a20496fb46fc6dd1daaf6f2f035b845735887a6e8cab7612cabc2089ca61919a`。同一控制证书，v3 校验与 16 KiB 对齐同前；内嵌 ELF 与 `assets/shizuku/u2.jar` 分别等于 `660442…` 和固定制品哈希。 |

两个 APK 使用同一控制证书，v3 校验通过，证书 SHA-256 `2a5cc325aae4a4573d2bd7e5816b4f1396c955260c1e22b359ee644ced015d24`。契约 37，版本 0.44.0，Android versionCode 46。

## OnePlus 实机

唯一在线 PKR110，Android 16 / API 36，ARM64，SELinux Enforcing，物理主屏 1264×2780。`adb install -r` 安装开发包，首次经 ColorOS 安装确认，后续同签名覆盖成功。以 `run-as` 写入本机端口、独立 Agent/控制/桥接凭据，ADB forward 只用于调用测试入口。经系统 UI 取得项目 Shizuku 授权，用户允许通知并确认主屏共享。操作目标为测试夹具 `com.mobileuse.probe`。

| 样本 | 实测结果 |
| --- | --- |
| 服务准备与认证 | Go 子进程以 App UID 运行，同 UID 桥接通过，实际 UserService、包装分别以 UID 2000 运行。准备路径通过双退出码及同代认证探活门槛。设备上固定 JAR SHA-256 为 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`。单一包装监听动态回环端口，无 9008 监听。`/ping`、`/jsonrpc/0` 的缺失和错误 Bearer 共四次均返回 `401`。独立包装样本用有效 Bearer 得 `200 pong`，关 stdin 后退出码为 0。 |
| 主屏闭环 | 经认证 `/api/start`、`observe`、`snap`、`act`。启动约 1,174 ms。截图为 `466×1024` JPEG、34,644 B、约 605 ms。点击约 1,441 ms，计数 0→1。中文文本约 1,634 ms，精确读回。`app open` 和普通 `shell` 为 `unsupported_feature`，root shell 为 `root_unavailable`，同一 O 随后成功用于点击。 |
| 通知 STOP | 对已进入回复暂缓夹具的点击，展开系统通知并点「停止操作」。从开始操作通知到读到 `user_stop` 约 723 ms，早于释放触发文件。点击结果 `uncertain`，无新 O，原 O 重用被拒。主屏任务、recents 和显示收尾为 `not_applicable`。 |
| 项目解绑（原始构建 `6be3970`） | 点击进入回复暂缓后写入项目私有 pause 标记。App 记录 `bridge_close/verify_pause`、`bridge_hold_aborted` 与 `shizuku_unbound`。10 秒内状态仍为 `active` / `blocking_code=device_busy`，未出现 `device_unavailable`。解除暂停触发重连后才结束，点击在 11,142 ms 返回 `uncertain` 且无新 O。 |
| 项目解绑（修复提交 `a138322`） | 同一夹具与暂停流程。首次状态采样 71 ms 为 `device_busy`，503 ms 为 `session.ended/device_unavailable` 且 `can_start=false`、`blocking_code=device_unavailable`。在途点击 910 ms 返回 `uncertain`、无新 O，其 P 的状态为 `uncertain/phase=dispatch`。旧 O 的 `observe` 返回 `409 session_ended`，重用被拒。解除暂停 1,905 ms 后 `can_start=true`，生成代次 2 并以新 P 开始并结束新会话。App 关闭控制长连到 Go `android.shizuku.disconnected` 约 0.4 ms。 |

## 项目解绑修复与复验

### 根因

App 桥接线程阻塞在 `readInvitations()` 的 `BridgeFrames.readLine`（[AppShizukuBridge.java:172](../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L172)）。`close()` 原先只从另一线程调用 `LocalSocket.close()`（旧 `closeQuietly` 在同文件 :468）。阻塞读持有自己的 file description 引用，`close()` 既不唤醒该读，也不向对端发送 FIN；Go 的 [Channel.monitor](../../../internal/android/shizuku/listener.go#L503) 因此收不到 EOF，引擎不进入 `HandleDeviceDisconnected`，解绑后原会话仍为 active/device_busy。App 的 `bridge_hold_aborted` 只表示当前数据调用被本地放弃，不能代替控制长连的失联事实。

### 关闭时序对照

在目标机用抽象 AF_UNIX 做同构探针：Java `LocalSocket` 连接一个 Go 对端，Go 端循环 `Read` 复刻 `Channel.monitor`，Java 另一线程阻塞读，500 ms 后执行关闭。每种路径 3 次。

| 关闭方式 | Java 阻塞读 | Go 对端 EOF（相对关闭动作） |
| --- | --- | --- |
| 仅 `close()` | 3 秒后仍阻塞 | 3,002–3,003 ms（仅在客户端进程退出时） |
| `shutdownInput()` + `shutdownOutput()` + `close()` | 立即返回 `-1` | 0–1 ms |

只 `close()` 无法让 Go 及时收到 EOF；先 shutdown 双向能在毫秒级唤醒读线程并发送 FIN。修复采用后者，覆盖控制与数据 Socket 的 `closeQuietly`（[AppShizukuBridge.java:478](../../../android-control/shizuku/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L478)），未改 Go、契约或公开字段。探针源码与运行脚本保留在未入库的 `build/verify/04/close-probe/`。

### 修复与安装

修复提交 `a138322c66eac07c6fbe4aec299df459f3f1008c`。同签名 `adb install -r android-control/build/control-shizuku.apk` 返回 `Success`，安装后 `pm path`、versionCode 46 与私有配置、诊断日志均保留；构建哈希见上表。重装会停止 App 与服务进程；重启后 App 按现有语义从虚拟屏开始，验收前经原生确认对话框重新选择「主屏共享」，旧会话以 `service_restarted` 结束，与本次修复路径无关。

### 实机复验

修复后构建的复验流程为夹具前台、`start`、`observe`、持有点击回复、写私有 pause。关键证据：

- App `bridge_close c=verify_pause` 的 `System.currentTimeMillis` 为 `1796098176999`；Go `android.shizuku.disconnected` 记录为 `2026-12-01T04:09:36.999390701Z`，约 0.4 ms 后；`2026-12-01T04:09:36.999536535Z` 开始 `reason=device_unavailable` 收尾，`2026-12-01T04:09:37.00650242Z` 完成（自关闭约 7.5 ms）。
- 暂停后 71、178、284、398 ms 的状态仍为 `device_busy`（App 500 ms tick 内），503 ms 时会话 `ended/device_unavailable`，`can_start=false`、`blocking_code=device_unavailable`。同一修复源码的首次复验测得 197 ms，差异来自 App tick 与暂停落盘的相位；两次的 App 关闭到 Go EOF 均为亚毫秒级。
- 在途点击 P `P35c5377f7cb14aecb57f5a9a422055e9` 在 910 ms 返回 `uncertain`、无 observation；随后按 P 查询为 HTTP 504、`action_result_uncertain`、`phase=dispatch`，会话 `device_unavailable`，无新 O。
- 旧 O `O4529_1` 的 `observe` 返回 `409 session_ended`，原点击载荷重用返回 `not_executed/session_ended`。
- 解除暂停后 App `shizuku_unbound` 约 103 ms；Go 新代次 generation 2 于 `04:09:38.107` 绑定，`device.ready` 于 `04:09:38.973`；1,905 ms 内 `can_start=true`。新 P `Pe0617667bdd04c4cb98c6aa503cb2bae`（请求与 operation_id 相同）开始为 active 主屏会话并取得 `O4529_3`，随后 `end` 为 `executed`、收尾完成。
- 复验后全局 Shizuku、App 进程、Go 子进程与包装继续运行；`com.mobileuse.vnext` 与 `com.mobileuse.probe` 保留，暂停、持有点击与进入标记均已删除。解除暂停后的状态中旧会话保持 `ended/device_unavailable`；最终结束最新会话后为 `can_start=true`、无活动会话。

## 证据边界与交接

- 项目解绑缺口关闭：App 关闭控制长连约 0.4 ms 内被 Go monitor 读到 EOF，同一服务进程内的会话撤权、在途点击 `uncertain`、旧 O 退休与新 P 续接均通过。05、06 可引用本次已验证的失联与重连判据。
- 按用户额度，免唤屏准备、项目授权撤销/恢复、就绪后虚拟屏明确拒绝及 ADB 实机回归未执行，不记为验证通过；本次沿用 04 已有的方向性 ADB 与前置阶段证据。
- 全库与 Go 引擎测试按用户确认跳过；本次修复未改 Go，构建与实机复验使用修复提交 `a138322` 的干净工作树。未改 `docs/`，第 15 条文档审计门禁未触发；正式文档独立审核仍留到 07。
- 重装后主屏模式需经原生确认重新选择，这是现有 App 生命周期语义，不属于本次修复。原始日志、凭据、设备串号、树、截图和输入正文未入库。
