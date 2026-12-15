# HTTP MCP 多版本协议兼容实现与实机验证记录

日期：`2026-12-16`。
提案：[`maintenance/proposals/implemented/mcp-multi-version-protocol-compat.md`](../proposals/implemented/mcp-multi-version-protocol-compat.md)。
基线提交：`ce3edc92d4da050f6877ebe51fe04089c48c2743`（`master`，`2026-12-16`）。
实现提交：`591e4fd73813283d7c1d456aeccec3b33be303e0`（`2026-12-16`）。
发行：`0.68.0` / 契约 `51` / Android versionCode `71`；工具目录 `14` 项，指纹
`f5e342ab9b6a1ea4a24add797f30d71868f752e98e6269ccee27ac32ef016501`。

## 1. 结论

- 同一 `/mcp` 入口已支持 MCP `2026-07-28`、`2025-11-25` 与 `2025-06-18`；现代路径保持无会话，
  两旧版通过 `initialize` 原样协商进入内存有会话通道，支持 `Mcp-Session-Id`、`GET` SSE、
  `DELETE`、默认 2 小时空闲回收与重启/重建 `404`。入口门禁封堵无效旧版本头、旧会话与新版本头
  混用、全通道 JSON-RPC 批处理与超过 1 MiB 请求体。
- `eval` 剥头补丁已移除；独立探针新增三版本支持列表与两个旧版完整 HTTP 会话校验；手机发布
  清单新增并强制校验 `mcp` 字段；版本按单一版本源推进至 `0.68.0` / 契约 `51` / versionCode `71`。
- 独立只读实现审查（gpt）多轮修订后 `CLEAN`；独立只读文档审计（deepseek-official）3 项发现
  修正后复检 `CLEAN`。
- 正式签名 APK 已从干净提交构建并同签名覆盖安装，App 私有数据保留；手机 HTTP MCP 经同源
  Windows `mcp-probe.exe` 双端口独立验证为 `RESULT PASS`；未魔改 Python `mcp==2.3.0` 完成
  `2025-11-25` 最小闭环、取消后会话立即 `ended` 与清理收敛、原始 HTTP 流取消结果与
  `status(P_wait)` 投影、控制 App 重启后旧会话 `404`。
- 本记录区分已实现、已单测与已实测；未执行项及设备侧观察边界见 §9。

## 2. 实现提交与发行制品

| 项 | 结果 |
| --- | --- |
| 实现提交 | `591e4fd73813283d7c1d456aeccec3b33be303e0` |
| `build/release/manifest.json` | `release=0.68.0 contract=51 vc=71`，`source_commit=591e4fd…`，`source_dirty=false` |
| 清单 `mcp` 字段 | `sdk=github.com/modelcontextprotocol/go-sdk v1.8.0`，`protocol=2026-07-28`，`supported_protocols=["2026-07-28","2025-11-25","2025-06-18"]` |
| 签名证书 SHA-256 | `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| 工具目录 | `14` 项，指纹 `f5e342ab9b6a1ea4a24add797f30d71868f752e98e6269ccee27ac32ef016501` |
| `build/release/control.apk` | `23,465,189 B`，SHA-256 `fbf0fb14eb4129f7443cdf92875f3ff7596d81d640ced92d3f5b4e943757acc4` |
| `build/mcp-probe.exe` | `10,150,912 B`，SHA-256 `afc007b03191a62433f86134fdd24315553acf88e6e463028fa23f088f3fade2` |

## 3. 构建与双清单核验

```powershell
pwsh -NoProfile -File scripts/build-release.ps1
pwsh -NoProfile -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
pwsh -NoProfile -File scripts/build-host-tools.ps1
pwsh -NoProfile -File scripts/build-host-tools.ps1 -VerifyOnly
```

四条命令均返回 `PASS`。`verify-manifest.ps1` 核对发布身份、`mcp` 字段、工具目录与 APK 签名；
`build-host-tools.ps1` 与 `-VerifyOnly` 核对同源提交、`source_dirty=false`、两端清单与探针
SHA-256；`scripts/generate-version.ps1 -Check` 报告 `release=0.68.0 contract=51 android_version_code=71`。

## 4. 测试

| 套件 | 结果 |
| --- | --- |
| `scripts/test-nonengine.ps1` | `17` 个包全部 `ok`（含 `internal/mcp`、`cmd/device-mcp`、`scripts/mcp-probe` 等） |
| `scripts/test-engine.ps1` | 首次运行与其他套件并行，`G2a` 的 `TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan` 与 `G3a` 的 `TestLegacyUIRecoverySaveFailureIsCurrentCapabilityGate` 各 1 次失败；两用例单独定向复跑均通过。其后单独执行一次 `scripts/test-engine.ps1`：`954` 个顶层用例、`16` 个互斥分组全部 `ok`，墙钟 `92.1s`；此后未再重跑全量 |
| `android-control/test.ps1 -SkipWeb` | JVM `24` 项全部通过 |
| `eval` `pytest tests/test_mcp_compat.py` | `4 passed`（含未魔改 `mcp==2.3.0` 有状态桩全流程） |
| `scripts/verify-manifest.ps1` 反向检查 | 在临时清单副本上验证缺 `mcp`、错 `sdk`、数组 `sdk`、错 `protocol`、缺 `supported_protocols`、错序、缺项、非数组 `supported_protocols` 均非零退出并命中 `mcp` 字段检查 |

定向复跑命令（用于失败项收口）：

```powershell
go test ./internal/engine -run '^TestBaselineSelectionFallsBackWhenShortestHasNoRetentionPlan$' -count=1
go test ./internal/engine -run '^TestLegacyUIRecoverySaveFailureIsCurrentCapabilityGate$' -count=1
```

## 5. 设备与环境

- 设备：OnePlus `PKR110`（非 root，Android 16），USB 调试，屏幕 `1264×2780`。
- 安装前：`com.mobileuse.vnext` `0.67.0` / versionCode `70`，`firstInstallTime=2026-12-03 08:13:48`。
- 覆盖安装：`adb install -r build/release/control.apk` 成功，未卸载、未清数据；
  启动 `com.mobileuse.vnext/.MainActivity` 后 versionCode `71`、versionName `0.68.0`，
  `firstInstallTime` 保持 `2026-12-03 08:13:48`，`lastUpdateTime=2026-12-16 01:17:38`。
- `/health`（经 `18881→18880`）：`{"status":"ok","contract_version":"51","release_version":"0.68.0"}`。
- 双端口转发：`adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`；
  验收后已移除临时转发与仓库外私有配置/脚本目录。

## 6. 独立探针（手机 HTTP MCP）

使用替换后的 `build/mcp-probe.exe`、两份清单与仓库外一次性私有配置（验收后删除，不入库）：

```powershell
./build/mcp-probe.exe -transport http-remote -config <私有配置> `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

结果 `RESULT PASS`。关键明细：

- `service_remote transport=http-remote contract=51 release=0.68.0 process_managed=false`；
- `auth_missing 401`、`origin_denied 403`、`origin_allowed 200`、`wrong_token_rejected 401`；
- `instructions bytes=4733 source_bytes=4733 source_match=true protocol=2026-07-28`；
- `instructions_compat protocol=2025-11-25`；
- `discover_versions versions=2026-07-28,2025-11-25,2025-06-18 order=exact`；
- `legacy_2025-11-25 protocol=2025-11-25 instructions_bytes=4733 tools=14 session_id=present delete=204 reuse=404`；
- `legacy_2025-06-18 protocol=2025-06-18 instructions_bytes=4733 tools=14 session_id=present delete=204 reuse=404`；
- `tools count=14 source_count=14`、`catalog_manifest` 两份清单与目录指纹一致；
- `start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act`/`end`/`cancel` 全链路 `PASS`，
  其中 `cancel` 观察 `session=ended can_start=true`；
- 现代 `2026-07-28` 主会话、`server/discover` 与 14 工具目录均未回归。

## 7. 最小实机闭环

使用**未魔改的 Python `mcp==2.3.0`**（官方 `ClientSession` + `streamable_http_client`，仅用
响应钩子记录脱敏布尔值，不改写/剥离请求头）直连 `http://127.0.0.1:18883/mcp`：

- 发行版本：`mcp==2.3.0`；`initialize` 协商 `protocolVersion=2025-11-25`，响应含非空
  `Mcp-Session-Id`；后续请求均携带同一会话 ID、`MCP-Protocol-Version: 2025-11-25` 与结果模式头；
  上下文退出触发 `DELETE -> 204`。
- `tools/list` 返回 `14` 个工具。
- `status` 初始 `can_start=true`；`start` 返回 `P=P8283_25`、`O=O2060_10`、会话 `active`、
  模式 `virtual`；`observe` 返回新 `O=O2060_11` 且无错误；`app(kind=list)` 无错误；
  `end` 返回会话 `ended`、`cleanup=pending`；随后 `status` 为 `can_start=true`。

## 8. 取消三层与重启 404 实机闭环

实机验证分别观察传输层、适配器收尾层与设备事实层，不把单测结论写成实机结论。

### 8.1 标准 Python 客户端取消

- `2025-11-25` 会话 `start` 取得 `P_start=P8283_29`、`O1=O2060_12`，发起
  `wait_for(reference=O1, timeout_s=30, query="mobile-use-never-match-sentinel")`，在途取消任务：
  客户端任务立即以 `CancelledError` 结束；观测到同一会话的
  `notifications/cancelled` POST 返回 `202` 且携带会话 ID 与版本头。
- 同一 MCP 会话 `status(P_start)` 返回会话 `ended`、`cleanup=pending`、无错误；`status({})`
  的 `cleanup` 状态由 `pending` 收敛到 `complete`，`can_start=true`。
- 清理收敛后再次 `start` 新会话成功（`P=P8283_32`、`active`），`end` 后 `ended` 且
  `can_start=true`，证明准入恢复；关闭 MCP 传输会话时 `DELETE -> 204`。
- 标准客户端本地退休未返回原 `P_wait`，与提案预设一致；`P_wait` 由 §8.2 原始保留流路径取得。

### 8.2 原始 HTTP `2025-11-25` POST+SSE 保留流取消

- 原始 HTTP `initialize` 协商 `2025-11-25` 并取得会话 ID；`notifications/initialized` 返回 `202`；
  `start` 返回 `P_start=P8283_34`、`O1=O2060_14`。
- 保持 `tools/call(wait_for(sentinel, timeout_s=30))` 的 POST 响应流在途，经同一会话发送
  `notifications/cancelled(requestId=3)` 返回 `202`；原流返回 HTTP `200`，结果 `isError=true`，
  `P_wait=P8283_35`，`error.code=call_cancelled`、`error.details.mcp.cancelled=true` 且存在
  `mcp.cancellation`；结果会话状态 `ended`、`cleanup=pending`。
- `status(reference=P_wait)` 返回 `operation_id=P8283_35`、`operation_state=finished`、
  `error.code=control_revoked`、`session.state=ended`、`cleanup.state=pending`、
  `recovery={entry:end,reference:P,input_state:revoked}`，验证取消包装已对原 `P_wait` 发起收尾。
- 随后 `cleanup` 由 `pending` 收敛为 `complete`、`can_start=true`；关闭原始 MCP 会话返回 `204`。
- 适配器为自动 `end` 分配的独立操作编号 `P_end` 不通过设备服务公开面返回；`P_end != P_work`
  由 Go HTTP 测试抓取 fake 服务 `X-Mobile-Use-Operation` 断言（H3/M3 用例），实机层以会话立即
  `ended`、`status(P_wait)` 的 `control_revoked` 与清理收敛作为证据。

### 8.3 重启控制 App 后旧会话 404

- 在旧进程创建有效 `2025-11-25` `/mcp` 会话并持有会话 ID；`am force-stop com.mobileuse.vnext`
  后重新启动 `MainActivity`。
- `/health` 仍为 `0.68.0` / 契约 `51`，`service_instance_id` 已变化；新进程 `/mcp` 就绪后以
  有效接入密钥携带旧 `Mcp-Session-Id` 与版本头发起 `tools/list`，返回 `404`。
- 重启后瞬时 `/api/status` 的 `can_start` 未立即为真；等待 App 控制同步/能力就绪后再次查询为
  `can_start=true`，旧会话状态 `ended`、`cleanup=complete`。

## 9. 审查与审计

- **独立只读实现审查（gpt）**：首轮无 Blocker/High，提出 5 项 Medium（探针失败输出脱敏、
  逐请求会话/版本/结果模式头校验、停机测试区分优雅与强制、取消/阻塞等待与清理顺序、只读取消
  结果检查）与 5 项 Low（鉴权矩阵、GET/DELETE SSE 联动、协商会话清理、清单字符串类型检查、
  文档状态码措辞）；主代理全部采纳并补测试。复审又指出 SSE `io.Copy` 错误判断、SDK Connect
  超时与双头同时缺失负向覆盖，均已修正。最终 gpt 复检 `CLEAN`（随机排序定向测试 5 轮通过）。
- **独立只读文档审计（deepseek-official）**：发现 3 项（`docs/benchmark.md` 残留“协议头兼容
  钩子”、`docs/mcp.md` meta 键名应为 `io.modelcontextprotocol/protocolVersion`、
  `docs/integration.md` 缺会话 ID 提示文本与实现不一致）；修正后复检 `CLEAN`，未修改工作树。

## 10. 未执行项与边界

| 项 | 说明 |
| --- | --- |
| `android-control/test.ps1` 前端套件 | 按提案 §8.1 以 `-SkipWeb` 执行，只运行 JVM 24 项；本次未改控制端前端/Java 业务代码 |
| 设备侧直接观察 `P_end` 编号 | 服务公开结果不返回适配器自动 `end` 的独立操作编号；按 §8.2 以单测抓取请求头与设备层 `ended`/`control_revoked`/cleanup 分层记录 |
| 旧版客户端仅断开 POST 连接 | 按提案非目标与 `go-sdk v1.8.0` 语义，不视为取消，需同会话 `notifications/cancelled`；未额外在实机构造该负向路径 |
| 停机阻塞场景实机验证 | 由 `cmd/device-mcp` 的 `run` + `-watch-stdin-eof` 两态用例覆盖（空闲 SSE 优雅关闭 <1s、阻塞 POST 在 2s 预算后强制关闭且总退出 <3s）；未在手机进程上强制构造阻塞退出 |
| `2025-03-26` 及更早版本 | 明确不支持；入站旧版本头返回 `400` 并列三支持版本（单测覆盖） |
| 依赖方 Agent 宿主配置与重连 | 按 AGENTS.md 第 19 条由用户处理，本次未代跑或混报 |

## 11. 交付边界

磁盘上的 `build/release/control.apk`、`build/release/manifest.json` 与 `build/mcp-probe.exe`、
`build/host-tools-manifest.json` 已替换；正式 APK 已同签名覆盖安装并保留 App 私有数据；独立
探针进程经双端口转发验证手机 HTTP MCP 为 `RESULT PASS`；未魔改 Python 客户端、取消三层与重启
`404` 最小实机闭环完成。依赖 Agent 宿主的配置与重连由使用者处理；临时转发与仓库外私有配置已移除。
