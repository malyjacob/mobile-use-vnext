# 验证记录：受管 shell FD 泄漏、调用方预算与 shell v2（0.49.0 / 契约 38）

**涉及实机**：是。实现提交 `b5416fdbfa808db17e591d6c82d3b70a17bf95be`（`b5416fd`），提案 [managed-shell-reliability.md](../proposals/implemented/managed-shell-reliability.md)。
发行 `0.49.0`、共同契约 `38`、Android `versionCode=51`，版本源见 [release/versions.json](../../release/versions.json)。
先红复现与归因见 [OnePlus FD 泄漏复现](managed-shell-fd-leak-oneplus.md)。
设备：OnePlus `PKR110`（ADB 序列号 `3B1F4SE75CY4B0NW`），Android 16 / API 36，未 root；Shizuku Shell 模式，受管命令 `id -u` 返回 `2000`。控制 App 与 Shizuku UserService 分别为 PID `32067` / `16984`。

## 1. 结论分层

| 层次 | 结论 |
| --- | --- |
| 已实现 | Java `ManagedFdStream` 与 `ShizukuUserService` 五处 `Os.open` 所有权闭环（含 `Os.rename` 前释放）、`runProcess`/`startU2` 子进程流防御；`/api/shell` 与 MCP `shell` 可选 `timeout`（1–900，省略 60）；引擎工作位 `timeout+90s`、两段式临时租期保护、单次结案续租、`work_deadline` 与 STOP 消歧；HTTP 本请求写期限 `timeout+110s`；客户端与手机 MCP `Shell` 默认 `timeout+150s`；MCP `shell v2` 字节成帧与必要 JSON 转义、`result v4` 外层字节游标解码；探针同步 |
| 已核验 | `android-control/test.ps1` 16 项 JVM + `tsc` + 67 项 Vitest；`scripts/test-nonengine.ps1` 17 包；`scripts/test-engine.ps1` 6 组 775 项；`scripts/generate-version.ps1 -Check`；`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`；`go vet`（engine/mcp/probe）；文档审计两轮，最终 `CLEAN` |
| 已构建与磁盘替换 | 干净提交 `b5416fd` 上以 `pwsh` 7.6.6 构建：`build/release/control.apk` `22,891,749 B`、SHA-256 `022bcd26ffcd49d479909f514f52ed2d2ee307536f4f9d1f390f52f144287f3d`；`build/mcp-probe.exe` `9,985,536 B`、SHA-256 `91a4b51dc713b103edb80d64d3b4c9ff1a32983a0881ffd2ac6b45cfd9cb79a8`；双清单 `-VerifyOnly` 均 `PASS` |
| 已安装（真机） | 同签名覆盖安装 `0.49.0 / 51`（保留 App 私有数据，未卸载/清库）；`base.apk` SHA-256 与发布清单一致；`/health` 返回 `0.49.0 / 38`；匿名 `/mcp` 返回 `401` |
| 已实测（独立进程） | Windows `build/mcp-probe.exe -transport http-remote -config .state/probe-phone-config-049.json -result-mode text -manifest …` 经 `adb forward`（`18881->18880`、`18883->18882`）独立连接手机 HTTP MCP：`RESULT PASS`，含 `shell_projection` 的 `shell v2` 文本往返 |
| 未执行/边界 | `work_deadline` 派发后冻结在实机无法在 20 分钟单次调用内自然触发，由 `TestShellWorkDeadlineFreezesUncertainWithoutRevocation` 等单测覆盖；依赖 Agent 宿主的重连与本次临时密钥的轮换由用户处理，本记录不留存密钥 |

## 2. 本地全量与反向证据

1. **Java 宿主单测**：`ManagedFdStreamTest` 先复现旧模式（封装非拥有流、置空原始引用、仅关闭流）连续 10 次后活跃 FD 为 10、`Os.close` 计数为 0；改用拥有权闭环后正常、提前返回、流关闭异常、包装运行时异常与 25 次循环均归零且重复关闭次数为 0。`android-control/test.ps1` 全部 16 项 JVM 测试通过，`tsc --noEmit` 零诊断，Vitest `2` 个文件 `67` 项通过。
2. **协议严格接入**：`DecodeShell` 省略 `timeout` 得 `HasTimeout=false`、`EffectiveTimeout()==60`；`1`/`900` 通过；`null`、`0`、`-1`、`901`、`1.5`、`60.0`、`"60"`、`true`、数组、重复键与尾随值均拒绝；`Encode` 仅在 `HasTimeout` 时写 `timeout`，越界显式值发送前拒绝。
3. **引擎定向与全量**：新增 `TestShellProtectionViewSettlesOnceAndKeepsLongerKeepalive`、`TestShellPreDispatchFailureNeverRenews`、`TestShellPostDispatchFailureRenewsOnce`、`TestShellRunnerBudgetPassesThrough`、`TestShellWorkDeadlineFreezesUncertainWithoutRevocation`、`TestShellPreWriteFailureReportsDeviceUnavailable`；`scripts/test-engine.ps1` 共 `775` 项、6 组互斥并行全部通过：`G1 ok 300.5s tests=196`、`G2 ok 166.8s tests=102`、`G3 ok 131.6s tests=99`、`G4 ok 104.5s tests=118`、`G5 ok 461.1s tests=188`、`G6 ok 107.6s tests=72`。
4. **MCP/探针往返**：`TestShellV2RawRoundTrip` 覆盖空行、行尾空格、字面 `\t`、`end shell`/`end result`；`TestShellV2JSONEscapeRoundTrip` 覆盖 `\r`、`\x00`、`\x7f`、`\u0085`、`\u200d`、`\u2028`、`\u2029`、非 BMP `Cf`；`TestShellV2RejectsMalformedFrames` 与探针 `TestProbeRejectsMalformedShellV2Frames` 拒绝越界、缺 `end shell`、空值带编码、raw CR、未转义格式字符等；MCP 服务端测试确认 `timeout` 原样进入 `/api/shell` 请求体。
5. **持久化取消语义**：`TestShellPreWriteStopRaceTerminatesUnstartedChain` 改为 STOP 取消先于 store 失败，终态统一 `control_revoked`；新增无 STOP 的 `TestShellPreWriteFailureReportsDeviceUnavailable` 覆盖账本写失败 `503 device_unavailable`。这是提案 §5.2 可取消 `persistSync` 的直接结果，已在提案 §11.2 说明。

## 3. 构建、清单与覆盖安装

- 首次以 Windows PowerShell 5.1 执行 `scripts/build-release.ps1`，在 `release-apk.ps1` 的 `APK native entry ... not STORED` 门禁失败；改用 `pwsh` 7.6.6 重建，与既有发布记录一致。
- `pwsh -NoProfile -File scripts/build-release.ps1`：`PASS manifest=... release=0.49.0 contract=38 vc=51 source_commit=b5416fdbfa808db17e591d6c82d3b70a17bf95be tool_catalog=13/0c53df7a859153249fdf5cd412f9ead02793169562a893cfe4c8f87c52210f51 signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`。
- `pwsh -NoProfile -File scripts/build-host-tools.ps1` 与 `-VerifyOnly`：`RESULT PASS` / `PASS`，Windows amd64、`source_dirty=false`、`go1.27.1`、`jsonv2`。
- `adb install -r build/release/control.apk` 返回 `Success`；`dumpsys package com.mobileuse.vnext` 为 `versionCode=51`、`versionName=0.49.0`；设备 `base.apk` SHA-256 `022bcd26ffcd49d479909f514f52ed2d2ee307536f4f9d1f390f52f144287f3d` 与清单逐字节一致。

## 4. 实机 FD 零增长

UserService PID `16984`，打开文件上限 `32,768`。

| 观测点 | 结果 |
| --- | --- |
| App 启动后、任何确认命令前 | FD `71`，其中 `/proc/*/stat` `0` |
| 串行 26 条短命令（`echo`、`false`、多行 `printf`、读 `/proc`、`ps`、`id -u`）后 | 26 条均 `executed`，退出码 `0`/`1` 正确；FD `72`，`/proc/*/stat` `0` |
| 长命令、租期、STOP 与探针全套结束后 | FD `72`，`/proc/*/stat` `0` |

同一进程 PID 全程未更换。旧版每条命令净增约 `1,000–2,000` 个 FD、短命令循环 12 次即达 `32,509` 个 `/proc/*/stat` 并返回 `504`；本版不再复现。循环后 `app({"kind":"find","query":"com.android.settings"})` 返回 200、`shell` 后续 `exited/0`。

## 5. shell v2 与超时预算实机闭环

1. **MCP `shell v2` 字节成帧**：经手机 HTTP MCP（`text` 模式）执行
   `printf 'alpha\n\nend shell\nend result\nlast \t \n'`，返回文本为
   `shell v2 termination=exited exit_code=0 truncated=false output_bytes=36`，正文完整包含空行、字面 `end shell`、字面 `end result` 与行尾制表符，随后才是真正的 `end shell`/`end result`。
2. **默认 60 秒**：省略 `timeout` 执行 `sleep 35; echo default-ok`，用时 `35.853 s`，`executed`/`exited`/`0`，输出 `default-ok\n`；旧版 30 秒监管会在此截断。
3. **MCP 透传 `timeout:120` 跨 65/90 秒**：经手机 HTTP MCP 执行 `sleep 95; echo done-long`、`timeout=120`，用时 `1 m 35.836 s`，返回 `HTTP 200`、`executed`/`exited`/`0`、`output_bytes=10`、`done-long\n`。该调用同时跨越旧 65 秒工作位与原 90 秒 HTTP 写期限，并验证设备服务 handler 的本请求写期限与 MCP 客户端 `timeout+150s` 默认等待。
4. **短预算与恢复**：`timeout=2` 执行 `sleep 10`，`2.589 s` 返回 `executed`/`timeout`/`exit_code=null`，输出 `Terminated \n`；随后 `echo after-timeout` 立即 `exited/0`。
5. **租期两段式保护**：`keepalive(1)` 后 `expires_in≈58.6s`；运行 `timeout=300` 的 `sleep 30` 期间，`status({})` 的 `session.expires_at` 为 `≈385.6s`（`300+90` 保护），同时 `keepalive(10)` 返回 `≈598.6s`；命令 `exited/0` 后最终仍为 `≈571.1s`，证明结案没有覆盖更长的显式租期，且临时保护已撤除。
6. **STOP 不等待**：长命令运行 3 秒后调用 `end`，`end` 用时 `0.01 s` 返回 `executed`、`session.state=ended`；受管命令最终 `executed`/`cancelled`，随后 `status` 的 `can_start=true`，收尾链独立完成。

## 6. 独立进程探针

- 首轮探针沿用本地旧配置 `allowed_origins=["http://127.0.0.1:3000"]`，在 `origin_allowed` 收到 `403`；正式 APK 的 MCP 来源白名单为空，非浏览器无 `Origin` 请求是文档化路径。以空 `allowed_origins` 的 `.state/probe-phone-config-049.json` 重跑，`origin_denied=403` 仍通过，`origin_allowed=200`（无 `Origin`）通过。
- `build/mcp-probe.exe -transport http-remote -config .state/probe-phone-config-049.json -result-mode text -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -timeout 300`：`RESULT PASS`。
  - `service_remote contract=38 release=0.49.0 process_managed=false`；`auth_missing=401`、`origin_denied=403`、`wrong_token_rejected=401`。
  - `instructions`/兼容 `initialize` 字节一致，`tools=13`，目录描述逐字一致、schema 语义一致，两份清单指纹匹配，目录指纹 `0c53df7a859153249fdf5cd412f9ead02793169562a893cfe4c8f87c52210f51`。
  - 完整虚拟屏闭环：`start`/`observe`/`snap`/`wait_for`/`shell`/`timeline`/`inspect`/`act`/`end`/`cancel` 全绿；`shell_projection mode=text termination=exited exit_code=0 output=present` 使用 `shell v2` 校验。
- 依赖方 Agent 宿主的 MCP 重连、工具重新发现与本次临时接入密钥轮换由用户完成；本记录与仓库不保存密钥。

## 7. 与提案差异与边界

- `ShellRequest.EffectiveTimeout()` 返回 `(int, *APIError)`（与 `KeepaliveRequest` 共用校验风格），拒绝语义与提案一致。
- prewrite 的 STOP 取消优先于 store 后续失败：STOP 期间阻塞写入返回 `control_revoked`，无 STOP 的写失败仍为 `503 device_unavailable`；对应测试与提案 §11.2 说明一致。
- 实机未自然触发派发后 `work_deadline` 冻结（需工作位 `timeout+90s` 先于其他终结路径到达），该路径由单测与冻结视图断言覆盖；实机已覆盖 STOP、监管超时、自然退出、启动失败、输出不可用与取消。
- 未重跑 `-suite app-lifecycle` 或 `structured` 模式；本次变更不涉及 app 生命周期与结构化字段形状，`http-remote` 默认 `both`/`text` 闭环已覆盖运行期 shell 文本与结构化输出。
