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

主代理在 USB 仍连接时从 Termux 发起手机回环请求。本地验收探针改用 `GOOS=android GOARCH=arm64 CGO_ENABLED=0` 和 `-buildmode=pie`，解决非 PIE 的 `unexpected e_type: 2`。通过 `/system/bin/linker64` 启动时，两个探针仅在检测到 linker 参数前缀时跳过附加的程序路径，解决 `FAIL invalid_arguments`。手机运行 `bash "$D/termux-check.sh" refresh "$D"`（`D` 为探针下载目录），用原有凭据得到 `auth service=200 mcp=200 expected=200` 与 `PASS auth`，错误令牌对两端均为 `401`。调整限于本地验收工具。断开电脑后的 Termux 确定性主屏与虚拟屏闭环、Shizuku 撤权再授权演练未执行。

## 手机端 Agent 补验

依据用户提供的 2026-12-02 手机上的 Agent 报告及其中的人工确认。Agent 从手机回环 `127.0.0.1:18882/mcp` 直连正式包。这一段记录报告所见，USB 连接状态未记载。

| 验收项 | 实测证据 |
| --- | --- |
| 工具发现、虚拟屏与受管操作 | 发现 13 个工具。虚拟屏 `start → observe(image=true) → snap` 成功。首帧 `fg=none`、仅有根节点、截图全黑，先用 `app open` 打开目标应用后，滚动和点按均交付更新后的观察。`app find/list/open` 通过。普通 `shell` 以 UID 2000 成功，`root=true` 返回 `root_unavailable`，随后仍可执行会话操作。 |
| 正常结束与消息 | `end` 初次返回 `cleanup pending`，随后查询得到 `complete`，执行、任务、最近任务和显示均 `confirmed`，可重新开始。`notify` 成功保存并入队，人工随后确认消息已显示并阅读。 |
| 主屏与 STOP | 人工切到主屏后，`start` 返回 `mode=primary`、显示 0。在途 `wait_for` 返回 `control_revoked`，原会话以 `user_stop` 结束，同一密钥重新开会话成功。App 重开后观察到恢复虚拟屏，符合[主屏共享授权的重建规则](../../../docs/control-protocol.md#L260)。 |
| 密钥轮换 | 旧 MCP 客户端收到 `unauthorized`，换新密钥后 `status` 恢复。用户取消双端口带旧、新令牌的原始 HTTP 状态码对照，匿名请求的 `401/405` 只记作当时端口可达的旁证。二次确认弹窗和明文是否在轮换时自动复遮罩均未单独核验。 |
| 关闭后台与重新打开 | 点击「关闭后台」后 `18882` 返回 `ECONNREFUSED`；重开控制 App 后，无需再次更换密钥即可调用 `status` 并创建会话。`18880` 在停服窗口内缺少独立观测，报告仅确认其在关闭前及重开后可达。ColorOS 默认电池策略与允许后台运行或后台锁定策略的对照未执行。 |

报告附记两次受管 `shell` 调用超时，分别发生于一次短管道命令和一次读取本机 HTTP 响应头的命令，均返回 `shell_result_unconfirmed`。随后出现 `shell_start_failed`、收尾未确认及 `device_unavailable`，首次还观察到 `app_list_unavailable`。据报告，STOP 或仅重开控制 App 后仍有准入失败，重启后台进程后恢复。这些现象记为受管执行链待归因问题，现有两次观测不足以确定触发条件或将故障归因到 07 的发布改动。上述发布路径结果来自故障前已完成的调用。
