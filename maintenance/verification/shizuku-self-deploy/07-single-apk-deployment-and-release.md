# Shizuku 07 单 APK 自部署与发布验证记录

涉及实机。正式包 `0.45.0`、契约 `37`、Android `versionCode=47`。实现提交 `fc9f01009bdab6d7a1dc970a5ac27671c851e666`，交付规范提交 `00f8507`，定稿 `fcbce0f`。部署与交付范围见 [07 归档提案](../../proposals/implemented/shizuku-self-deploy/07-single-apk-deployment-and-release.md)。端口绑定失败退出码作为实现缺陷处理：修复前占用回环端口可稳定复现退出码 `0`，基线 `cmd/device-service/main.go` 的异步 `ListenAndServe` 失败后进入统一成功退出分支；同类核查中，MCP 已同步监听并返回 `4`。

## 构建与检查

- Go 1.27.1、`GOEXPERIMENT=jsonv2`。主代理执行 `go test -count=1 -timeout=15m` 覆盖全部非 `internal/engine` 包，并运行 12 项引擎定向测试，覆盖 STOP、停服准入、退休账本、Shizuku 重连、消息与日志边界。Linux/amd64 的 Shizuku 测试二进制在 WSL Ubuntu 独立执行，通过 12 项。`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 通过。
- `pwsh -File android-control/test.ps1` 通过，覆盖 14 项 JVM 测试、TypeScript 检查和 57 项 Vitest。UI 常量与故障标签改动后，重跑 JVM、TypeScript 和接入信息定向 8 项，均通过。
- 在隔离工作树把服务端口占用的 `return 6` 改回 `0`、移除 MCP 保活监听、放行旧 Java 监督代次，三处定向测试分别按预期失败。`TestShizukuTokenIsolation` 确认 Shizuku 误用外部令牌时拒绝。
- SDK 平台 37.0、build-tools 36.0.0、JDK 17、Node 24、pnpm 11。执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`scripts/build-host-tools.ps1`、`scripts/build-host-tools.ps1 -VerifyOnly`，均通过。正式证书 SHA-256 为 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。APK 23,006,437 B，SHA-256 为 `f46f3d57ed113dad41c6caa41bf1a5ed43aaaf92416dfcb88b157910219fb45b`。主机探针 9,986,048 B，SHA-256 为 `f07489d83cd8b6b9f30d72bf1887be6522ff4d2dab1cab3c901db3c3f91ddb3e`。工具目录 13 项，指纹 `19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae`。固定 SDK 的 `aapt list -v` 核对 `.so` 压缩方法，`zipalign -c -P 16 4` 通过。
- 指定不存在的正式密钥库时构建立即拒绝。篡改清单证书指纹、换入开发签名 APK、用正式签名重签 `debuggable=true`、修改 `applist.dex` 单个字节，四个副本均在预期检查点被拒绝。包装脚本继承最后一次预期失败的非零退出码，四条拒绝结果已逐项核对。
- 独立脚本审查提出的正式构建干净来源、发布目录与主机探针失败恢复、Web 产物缺失处理及目录清理已纳入。保留 APK 压缩方法检查和包含未跟踪源码的干净工作树判据。Windows `keytool` 参数按数组逐项传入，修正含 `.` 的 `-J` 参数在 PowerShell 中的解析失败。

## OnePlus 实机部署与 Windows 探针

- 环境为 OnePlus PKR110、Android 16 / API 36、ColorOS V16.1.0、ARM64、SELinux Enforcing、ADB shell UID 2000。核对旧 `0.44.0/vc=46` 由开发证书签名，经用户授权卸载一次。
- 从同一实现提交在临时工作树通过单一版本源生成 `0.45.0/vc=46` 的正式签名升级夹具，SHA-256 为 `f519686e6f7bc1a3097ea7a681d8b19cb0712dfb56de702fcffe7172a14b51b8`。首次打开并完成 Shizuku 授权后，确认两枚令牌互异且角色正确，目录权限 `0700`、配置权限 `0600`。发送测试消息并建立会话写入账本，再执行 `adb install -r` 覆盖至 `vc=47`。同签名独立 instrumentation 确认两枚令牌、连接文件、账本修订、Go 与 App 消息、外观和后台偏好均保留，驱动只输出布尔结果。
- 同 UID 夹具分别对 `device-mcp`、`device-service` 发送 `SIGKILL`，两轮均观察到目标 PID 更替、另一角色 PID 保持。仅服务被杀时 `/health` 实例变化。对控制 App 注入 `SIGKILL` 后，两条旧 Go PID 均消失，首次在 instrumentation 返回后 90 ms 检查到。设备侧证据为 PID 消失，EOF 优雅退出由 Go 管道测试覆盖。随后重新打开控制 App。
- Windows 磁盘探针已替换。通过 `adb forward tcp:18881 tcp:18880` 和 `adb forward tcp:18883 tcp:18882` 独立运行 `build/mcp-probe.exe -transport http-remote -config <临时私有配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，得到 `RESULT PASS`。缺失或错误令牌 `401`、带 Origin `403`、无 Origin `200`。`initialize`、13 个工具及 schema 与双清单一致，虚拟会话启动、截图、受管 shell、BACK、结束及取消均通过。旧 `build/device-mcp.exe` 规范路径退场，旧依赖方托管进程由用户处理。临时探针配置与专用 ADB 反向隧道已清理。
- 2026-12-03 归档复核时，Windows 磁盘探针的大小、SHA-256 与主机清单一致，手机、主机清单的版本、实现提交与工具目录一致。旧 `build/device-mcp.exe` 文件已不在磁盘上，进程列表仍有一个从原路径启动的 `device-mcp` 进程。依赖宿主切换由用户负责，当前复核只确认磁盘交付与进程状态，独立远程探针结果见上一条。

## Termux 本机鉴权

主代理在 USB 仍连接时从 Termux 发起手机回环请求。本地验收探针改用 `GOOS=android GOARCH=arm64 CGO_ENABLED=0` 和 `-buildmode=pie`，解决非 PIE 的 `unexpected e_type: 2`。通过 `/system/bin/linker64` 启动时，两个探针仅在检测到 linker 参数前缀时跳过附加的程序路径，解决 `FAIL invalid_arguments`。手机运行 `bash "$D/termux-check.sh" refresh "$D"`（`D` 为探针下载目录），用原有凭据得到 `auth service=200 mcp=200 expected=200` 与 `PASS auth`，错误令牌对两端均为 `401`。调整限于本地验收工具。

2026-12-03，主代理准备探针、核对电脑侧断连并在重新连接后读取通过项。用户在手机使用本地凭据、拔掉 USB，依次在虚拟屏与主屏模式运行 `bash "$D/termux-check.sh" smoke virtual` 和 `bash "$D/termux-check.sh" smoke primary`，再运行 `bash "$D/termux-check.sh" export "$D"`。用户确认仍拔线时，主机 `adb devices -l` 没有 PKR110。两份新导出均返回 `RESULT PASS`，`start` 分别确认 `virtual` 和 `primary`，通过了远程发现、鉴权与 Origin 对照、13 项工具目录核验、`observe`、`snap`、`act`（BACK）、`end` 及取消后恢复准入。离线闭环使用本机回环。以下故障及系统策略补验通过 USB 采样，单独记录。

## 手机端 Agent 补验

依据用户提供的 2026-12-02 手机上的 Agent 报告及其中的人工确认。Agent 从手机回环 `127.0.0.1:18882/mcp` 直连正式包。这一段记录报告所见，USB 连接状态未记载。

| 验收项 | 实测证据 |
| --- | --- |
| 工具发现、虚拟屏与受管操作 | 发现 13 个工具。虚拟屏 `start → observe(image=true) → snap` 成功。首帧 `fg=none`、仅有根节点、截图全黑，先用 `app open` 打开目标应用后，滚动和点按均交付更新后的观察。`app find/list/open` 通过。普通 `shell` 以 UID 2000 成功，`root=true` 返回 `root_unavailable`，随后仍可执行会话操作。 |
| 正常结束与消息 | `end` 初次返回 `cleanup pending`，随后查询得到 `complete`，执行、任务、最近任务和显示均 `confirmed`，可重新开始。`notify` 成功保存并入队，人工随后确认消息已显示并阅读。 |
| 主屏与 STOP | 人工切到主屏后，`start` 返回 `mode=primary`、显示 0。在途 `wait_for` 返回 `control_revoked`，原会话以 `user_stop` 结束，同一密钥重新开会话成功。App 重开后观察到恢复虚拟屏，符合[主屏共享授权的重建规则](../../../docs/control-protocol.md#L260)。 |
| 密钥轮换 | 旧 MCP 客户端收到 `unauthorized`，换新密钥后 `status` 恢复，且仍可见轮换前会话以 `service_restarted` 收尾的记录。用户于 2026-12-03 确认，当次轮换看到了二次确认弹窗，确认后此前展开的密钥自动回到遮罩。用户取消双端口带旧、新令牌的原始 HTTP 状态码对照，匿名请求的 `401/405` 只作端口可达的旁证。 |
| 关闭后台与重新打开 | 点击「关闭后台」后 `18882` 返回 `ECONNREFUSED`；重开控制 App 后，无需再次更换密钥即可调用 `status` 并创建会话。`18880` 在停服窗口内缺少独立观测，该次报告仅确认其在关闭前及重开后可达，停服窗口由下节独立补验。 |

报告附记两次受管 `shell` 调用超时，分别发生于一次短管道命令和一次读取本机 HTTP 响应头的命令，均返回 `shell_result_unconfirmed`。随后出现 `shell_start_failed`、收尾未确认及 `device_unavailable`，首次还观察到 `app_list_unavailable`。据报告，STOP 或仅重开控制 App 后仍有准入失败，重启后台进程后恢复。这些现象记为受管执行链待归因问题，现有两次观测不足以确定触发条件或将故障归因到 07 的发布改动。上述发布路径结果来自故障前已完成的调用。

## Shizuku 授权与 ColorOS 16 续验

2026-12-03，主代理用临时 `adb forward tcp:0 tcp:18880` 与 `adb forward tcp:0 tcp:18882` 分别采样 `/health` 和无令牌 `/mcp`。`200/401` 表示两个 HTTP 监听器均有响应。另检查控制 App、两条 Go 进程以及最近任务归属。用户仅对本项目切换 Shizuku 权限、电池策略和最近任务，验后确认恢复原系统偏好。每次临时转发均清理。验后通过 `adb shell pm path` 定位安装包并计算 SHA-256，与正式发布清单中的 APK 哈希一致。

- **Shizuku 撤权、再授权**：先确认 `/health` 为 `0.45.0`、契约 `37`。用户撤销「Mobile Use 控制」的单 App 授权后，两个端口均不可达，Shizuku 服务继续运行。重新授权并打开控制 App 后，两个 Go 进程恢复，`/health` 返回同版本和新服务实例，`/mcp` 返回 `401`。其后的 Termux 主屏和虚拟屏独立鉴权闭环均通过。
- **系统电池策略对照**：两档均保持最近任务未锁定，用 `KEYCODE_HOME` 退到桌面，人工划掉本项目卡片，再从在线基线执行 `adb shell am force-stop com.mobileuse.vnext`。每个持续态取约 12–13 秒观测窗口。

| ColorOS 设置 | 退到桌面 | 划掉最近任务卡片 | 系统强停 | 重新打开 |
| --- | --- | --- | --- | --- |
| 系统默认 | 控制 App 和双 Go 进程保持，两个端口持续有响应。 | 最近任务条目消失，控制 App 与双 Go 进程消失，两个端口不可达。 | 在线基线到强停后，两条 Go 进程和端口持续离线。 | 两个端口恢复。 |
| 允许后台运行、最近任务未锁定 | 控制 App 和双 Go 进程保持，两个端口持续有响应。 | 最近任务条目消失，控制 App 与双 Go 进程消失，两个端口不可达。 | 在线基线到强停后，两条 Go 进程和端口持续离线。 | 两个端口恢复。 |

- **App「关闭后台」**：恢复原电池设置后，用户点击并确认。约 13 秒内双端口均不可达，双 Go 进程退出，控制 Activity 仍保留。向同一前台 Activity 发启动 Intent 后双端口未恢复。退到桌面后，通过 Launcher 类别重新打开 App，复测得到 `200/401`。本次端口恢复与上节使用现有密钥的手机 Agent 恢复证据分别记录。
