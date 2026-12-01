# Shizuku 04 主屏设备后端验证记录

日期 2026-12-01。实现提交 `6be3970d1fc2b6ca493215a4a1cfaeb8dd97f996`，基线 `d48739c08c27fcc2bc5e7a2355da81cce193708f`，提案审阅修订 `67c7d22`。前置为 [01 回执边界](01-command-execution-boundary.md)、[02 制品生命周期](02-uiautomator-artifact-and-lifecycle.md)及 [03 APK 探针](03-apk-runtime-probe.md)。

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

两个 APK 使用同一控制证书，v3 校验通过，证书 SHA-256 `2a5cc325aae4a4573d2bd7e5816b4f1396c955260c1e22b359ee644ced015d24`。契约 37，版本 0.44.0，Android versionCode 46。

## OnePlus 实机

唯一在线 PKR110，Android 16 / API 36，ARM64，SELinux Enforcing，物理主屏 1264×2780。`adb install -r` 安装开发包，首次经 ColorOS 安装确认，后续同签名覆盖成功。以 `run-as` 写入本机端口、独立 Agent/控制/桥接凭据，ADB forward 只用于调用测试入口。经系统 UI 取得项目 Shizuku 授权，用户允许通知并确认主屏共享。操作目标为测试夹具 `com.mobileuse.probe`。

| 样本 | 实测结果 |
| --- | --- |
| 服务准备与认证 | Go 子进程以 App UID 运行，同 UID 桥接通过，实际 UserService、包装分别以 UID 2000 运行。准备路径通过双退出码及同代认证探活门槛。设备上固定 JAR SHA-256 为 `28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3`。单一包装监听动态回环端口，无 9008 监听。`/ping`、`/jsonrpc/0` 的缺失和错误 Bearer 共四次均返回 `401`。独立包装样本用有效 Bearer 得 `200 pong`，关 stdin 后退出码为 0。 |
| 主屏闭环 | 经认证 `/api/start`、`observe`、`snap`、`act`。启动约 1,174 ms。截图为 `466×1024` JPEG、34,644 B、约 605 ms。点击约 1,441 ms，计数 0→1。中文文本约 1,634 ms，精确读回。`app open` 和普通 `shell` 为 `unsupported_feature`，root shell 为 `root_unavailable`，同一 O 随后成功用于点击。 |
| 通知 STOP | 对已进入回复暂缓夹具的点击，展开系统通知并点「停止操作」。从开始操作通知到读到 `user_stop` 约 723 ms，早于释放触发文件。点击结果 `uncertain`，无新 O，原 O 重用被拒。主屏任务、recents 和显示收尾为 `not_applicable`。 |
| 项目解绑 | 点击进入回复暂缓后写入项目私有 pause 标记。App 记录 `bridge_close/verify_pause`、`bridge_hold_aborted` 与 `shizuku_unbound`。真实服务在 8 秒内仍为 `device_busy`，点击在约 15 秒传输预算处失败，随后的状态仍为 `active/session_exists`。原会话 `device_unavailable` 撤权、旧 O 退休及新 P 续接的判据未通过。 |

## 证据边界与交接

- 用户按额度将实机范围收敛为最小闭环，并要求直接归档、保留控制 App 与探针。解绑判据仍需关闭，免唤屏准备、项目授权撤销/恢复、就绪后虚拟屏明确拒绝及 ADB 实机回归未执行。ADB 有本次定向回归和前置阶段实机证据。
- 项目解绑样本应先证明 App 关闭控制长连能唤醒 Go 的 EOF 读取，再验证同进程撤权和重连。当前仅有 App 关闭与解绑记录，以及 Go 未收到及时失联的实机证据。05、06 可复用已验证的主屏原语和包装，失联相关验收仍依赖该缺口关闭。
- 按用户确认，同步正式文档，正式文档独立审核统一留到 07。原始日志、凭据、设备串号、树、截图和输入正文未入库。
