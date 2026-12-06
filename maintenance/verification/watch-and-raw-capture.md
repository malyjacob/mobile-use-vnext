# Watch 与 Raw 抓帧验证记录

2026-12-06 在 Windows amd64、Go 1.27.1（`GOEXPERIMENT=jsonv2`）、`pwsh` 7.6.6 和非 root OnePlus PKR110（Android 16，Shizuku Shell UID 2000）验证。发行版 `0.55.0`，共同契约 `44`，Android versionCode `57`。

- 实现提交 `54c826131556e38a5a05bb4431e4c9ec3487fb1c`。
- 手机启动缺陷修复及最终构建提交 `8e8c5ca35bd9cd5656186e76e9889fbb425e63e0`。手机与 Windows 清单均记录该提交及 `source_dirty=false`。
- [归档提案](../proposals/implemented/watch-and-raw-capture.md)

## 源码与测试

| 命令或检查 | 结果 |
| --- | --- |
| `pwsh -NoProfile -File scripts/test-engine.ps1` | 16 组覆盖 860 个顶层用例，全部通过，墙钟 108.7s |
| `pwsh -NoProfile -File scripts/test-nonengine.ps1` | 17 个包全部通过，含无测试的 `scripts/toolcatalog`。首轮暴露日志通用浮点格式变化，改用 FPS 专用类型后通过 |
| `pwsh -NoProfile -File android-control/test.ps1` | 18 个 JVM 入口与 75 个 Web 测试通过。桥缓冲完善后及端上清单修复后分别通过 `-SkipWeb` JVM 回归 |
| `GOEXPERIMENT=jsonv2 go test ./internal/imaging ./internal/eventlog ./internal/protocol ./internal/engine -run 'Watch\|ContactSheet\|Source\|FieldFormatting' -count=1` | 网格与角标修订、失败日志落地后的定向回归通过。命令里的竖线为正则分隔符 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/device-service ./cmd/device-mcp` | Android 目标交叉构建通过 |
| `pwsh -NoProfile -File scripts/generate-version.ps1 -Check`、`git diff --check` | 通过 |

反向对照使用 `go test -overlay` 分别移除显示代次检查、末帧时效检查、Raw 识别、角标绘制及拼图长边限制，相关断言均按预期失败。`5×28` 源、11 帧的回归用例证明提前取整可改变网格选择，修正后通过。窄格角标的先红用例在 `internal/imaging/contact_sheet.go` 定位到整张画布裁剪，格间距亮度均值由失败样本的 135 降至测试允许范围（≤8）。

独立实现审查及复核均为 `CLEAN`，采纳最终失败相态/错误码日志与注释修正。独立正式文档审计修正了首尾 SFID 与逐帧几何的区别、`display_unavailable` 的 409/503 场景、末帧超龄及时间偏移的交付位置，复检 `CLEAN`。两次 deepseek-official 断连后按用户授权由 deepseek-workbuddy 接续；全量测试和发布实机验证由主代理执行。

## 签名 APK 与端上启动修复

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
adb install -r build/release/control.apk
adb shell am start -n com.mobileuse.vnext/.MainActivity
```

首个实现提交的 APK 签名和主机清单核验通过，覆盖安装后 `/health` 复现 `curl: (52) Empty reply from server`，控制 App 显示“制品清单校验失败”。从同一 APK 读取 `assets/self-deploy/manifest.json` 的 `tool_catalog.count=14`，与 `SelfDeployManifest.java` 原硬编码 `count != 13` 对照，启动前置断言实际失败。检索确认端上仅此一处硬编码旧数量。修复由 `android-control/build.ps1` 用同一 Go 目录生成 `GeneratedToolCatalog` 的数量和 SHA-256，端上加载时对两项做等值校验。复建后自动对照生成值和签名 APK 内嵌清单均匹配。

从修复提交重跑上述命令，正式核验和 `adb install -r` 均成功。安装前后的 `firstInstallTime` 和 App 数据目录一致，已有接入密钥继续通过认证。`/health` 返回 `status=ok`、`release_version=0.55.0`、`contract_version=44`，设备服务和手机 HTTP MCP 进程均启动。

| 制品 | 字节数 | SHA-256 |
| --- | ---: | --- |
| `build/release/control.apk` | 23,153,893 | `df9d551aa9e8c5a821062ffe8b3782d678d228bc0703fd4cc8628b150333bf12` |
| `build/mcp-probe.exe` | 10,035,712 | `6a4746c1402ac2211d30c360bf0815a4abaabd66b0420e6f694e8828af0430a2` |

APK 签名证书指纹 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。工具目录 14 项，指纹 `03a77e95ffe7a8c95e4f85fae278a7aeae1bd9ce16d21cb67bc3540db0ed9168`。`tools/list` 14,998 B，instructions 2,066 B，合计 17,064 B。

## OnePlus 实机闭环

`adb forward tcp:18881 tcp:18880` 和 `adb forward tcp:18883 tcp:18882`。以原有认证配置从主机运行 `python -I -u .state/watch-live.py` 及它的 `run(remaining=True)` 补测入口，对虚拟屏调用 `/api/status`、`/api/start`、`/api/snap`、`/api/app`、`/api/act`、`/api/observe`、`/api/watch`、`/api/wait_for` 和 `/api/end`。本地脚本、图片、页面树及凭据均不入库。系统时钟的秒表提供可重复的动态画面，秒表标签的 ref 静态拒绝时用树中同节点的公开坐标点击。

| 同机 `snap` 样本 | 五次 HTTP 往返（ms） | 中位数（ms） |
| --- | --- | ---: |
| `0.54.0` PNG 基线 | 671、670、616、602、607 | 616 |
| `0.55.0` Raw 第一轮 | 507、501、518、525、538 | 518 |
| `0.55.0` Raw 第二轮 | 469、434、474、478、515 | 474 |

两组 Raw 样本的中位耗时分别下降 15.9% 和 23.1%。这组数据来自同一设备和测试入口。`snap`、`observe(image=true)`、`act(image=true)` 和 `wait_for(image=true)` 返回的 `466×1024` JPEG 可解码，方向与 `1264×2780` 会话屏一致。

| Watch 请求 | 采满／请求 | 网格 | JPEG | 字节数 | 引擎耗时 | 最大采样偏差 |
| --- | ---: | --- | --- | ---: | ---: | ---: |
| 省略可选参数（1 fps） | 6/6 | 3×2 | 1403×2048 | 138,125 | 5,588 ms | 1 ms |
| 2 fps | 8/8 | 4×2 | 1872×2048 | 184,083 | 4,062 ms | 1 ms |
| 0.5 fps | 12/12 | 6×2 | 2048×1490 | 169,000 | 22,630 ms | 1 ms |

三组首帧偏移为 0 ms，末帧分别为 5,000、3,500、22,000 ms，三组相邻格画面变化分别为 5/5、7/7、11/11。按网格从 JPEG 解码的画面做差分，范围避开左上角编号。重复 `P` 和 `status(P)` 返回与首响应一致的摘要且无图。原 `O` 保持 `ready`，Watch 和取消前后的 `session.expires_at` 一致，随后同一 `O` 成功执行暂停秒表的带图动作。

采样 `0.5 fps × 12` 时关闭客户端 HTTP 连接，约 3 ms 内通过 `status(P)` 观察到 `finished/cancelled`，无图或摘要，原会话保持 `active`。对后续新会话直接发手机 MCP `tools/call`（`watch`、2 fps、2 帧，`text` 模式），按 `2026-07-28` 带 `_meta` 中的协议版本、客户端能力和身份，以及 `Mcp-Method`、`Mcp-Name` 请求头。先前漏发元数据的 400 来自请求校验。修正后收到一个 `image/jpeg` 内容项（`1866×2048`）和 `watch fps=2 frames=2/2` 文本行。

同一会话的 12 帧请求进行中，收起遮挡首卡的当前显示代次悬浮预览，主屏控制 App 显示“正在连续观察画面”“采样 12 帧”。各测试会话用 `end` 收尾，通过 `status(P)` 观察到 `cleanup=complete`，全局 `can_start=true`。物理 STOP、受保护画面和真实显示失配未在 OnePlus 专项触发，相关拒绝行为由定向用例验证。

## Windows 探针替换与独立进程验证

```powershell
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
./build/mcp-probe.exe -transport http-remote -config <本地私有配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

磁盘 `build/mcp-probe.exe` 从旧 SHA-256 `229c887716b69ef3873347cf67cbc9ccc0e9ef7e2f46119a48dd86b22c2e72e5` 替换为上表新值。主机 `-VerifyOnly` 与同提交的手机清单均通过。独立进程通过两个转发端口跑完目录、指纹、两种发现入口的 instructions、契约 44 和既有实机冒烟闭环，最终 `RESULT PASS`。单独执行的手机 MCP Watch 提供本节探针目录检查之外的采样证据。依赖 Agent 的宿主配置与重连由用户处理，未作为独立进程验证的一部分。
