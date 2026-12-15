# 提案：为 HTTP MCP 入口增加 2025-11-25 与 2025-06-18 有会话兼容支持

状态：已实现（实现提交 591e4fd73813283d7c1d456aeccec3b33be303e0，2026-12-16）。
实现与验证记录：[mcp-multi-version-protocol-compat.md](../../verification/mcp-multi-version-protocol-compat.md)。
基线提交：`ce3edc92d4da050f6877ebe51fe04089c48c2743`（分支 `master`，`2026-12-16`）。
适用范围：`internal/mcp`、`cmd/device-mcp`、主机评测客户端（`eval/mobile_use_eval`）、独立探针（`scripts/mcp-probe`）、发布清单核验脚本、配套正式文档及 `0.68.0` 发布交付。
影响范围：`internal/mcp/{server.go,http.go,http_test.go}`、`cmd/device-mcp/main.go`（与 `lifecycle_test.go`）、`eval/mobile_use_eval/{mcp_client.py,__init__.py}`、`eval/tests/test_mcp_compat.py`、`scripts/mcp-probe/{adapter.go,checks.go,main.go,probe_test.go}`、`scripts/{build-release.ps1,verify-manifest.ps1}`、`release/versions.json` 及 4 个生成版本文件、`README.md`、`docs/{mcp.md,integration.md,benchmark.md,architecture.md,release.md,runbook.md,interface.md,control-protocol.md}`。
契约（`/api/*` 字段与 `contract_version`）：不改变（`/api/*` 请求/响应字段、严格 JSON 解码、`/v1/control/sync` 协议、`contract_version=51`、14 个 MCP 工具的名称/Schema/结果投影与工具目录 SHA-256 指纹全部保持不变；仅将 `release_version` 从 `0.67.0` 递增至 `0.68.0`、`android_version_code` 从 `70` 递增至 `71`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[server.go](../../../internal/mcp/server.go)、[http.go](../../../internal/mcp/http.go)、[http_test.go](../../../internal/mcp/http_test.go)、[main.go](../../../cmd/device-mcp/main.go)、[mcp_client.py](../../../eval/mobile_use_eval/mcp_client.py)、[adapter.go](../../../scripts/mcp-probe/adapter.go)、[checks.go](../../../scripts/mcp-probe/checks.go)、[build-release.ps1](../../../scripts/build-release.ps1)、[verify-manifest.ps1](../../../scripts/verify-manifest.ps1)、[versions.json](../../../release/versions.json)）。

---

## 0. 摘要

当前 `device-mcp` 的 HTTP 入口将支持协议锁死为单一的 `2026-07-28` 且固定为无会话模式，导致未魔改的 `2025-11-25` 与 `2025-06-18` MCP 客户端在握手后（或握手阶段）接入失败。本提案选定**同一 `/mcp` 入口按协议自动分流（路线 B）**：在保持 `2026-07-28` 无会话通道、14 个工具与 `internal/engine` 唯一权威完全不变的前提下，使用同一 `*sdk.Server` 将服务支持集合扩展为 `2026-07-28`、`2025-11-25`、`2025-06-18`，其中 `initialize` 握手可原样协商两个旧版本（`2025-11-25`、`2025-06-18`），并走标准的内存传输会话路径支持 `Mcp-Session-Id`、`tools/list`、工具调用、`notifications/cancelled` 取消（由工作工具以独立操作编号 `P_end != P_work` 发起 5 秒有界 `end(reference=P_work, allow_borrowed=true)`）、`GET` SSE 流与 `DELETE` 结束会话，默认 2 小时空闲回收。入口处显式封堵“旧会话 ID 混用 `>= 2026-07-28` 协议头”与“无版本头 JSON-RPC 批处理”绕过路径。同时清理 `eval/mobile_use_eval` 剥头补丁，升级 `scripts/mcp-probe` 与 `scripts/verify-manifest.ps1`，并按单一版本源推进至 `0.68.0`（契约 `51`）完成发布与实机验证。本提案明确**不兼容** `2025-03-26` 及更早（含 `2024-11-05` HTTP+SSE 双端点）协议，**不修改** `/api/*`、引擎、账本、工具目录或结果格式，**不让** MCP 传输会话承载任何设备会话/租约/`O`/`P` 权威。

---

## 1. 问题

### 1.1 现象与代价

外部支持 `2025-11-25` 或 `2025-06-18` 的标准 MCP 客户端接入 `http://127.0.0.1:18882/mcp`（或主机转发 `18883/mcp`）时无需特殊配置，但会按协议版本落入两类可观测失败：

1. **支持 `2025-11-25` 的客户端（包括项目自身评测套件依赖的 Python `mcp==2.3.0`）**：
   - 首包 `POST /mcp` 发送 `initialize`（无 `MCP-Protocol-Version` 头）时，服务端返回的 `InitializeResult.protocolVersion` 为 `"2025-11-25"`，客户端判定握手成功；
   - 紧接着客户端按规范在后续 `notifications/initialized` 与 `tools/list` 请求附带 HTTP 头 `MCP-Protocol-Version: 2025-11-25`，服务端在校验头阶段直接返回 **`HTTP 400 Bad Request: Unsupported protocol version (supported versions: 2026-07-28)`**。
   - 项目评测客户端此前被迫通过请求钩子强行删掉非 `2026-07-28` 的 `MCP-Protocol-Version` 头来绕过该 400；不具备此客户端补丁的第三方宿主必然接入失败。
2. **最高只支持 `2025-06-18` 的客户端**：
   - 客户端在 `initialize` 请求正文中声明 `protocolVersion: "2025-06-18"`，服务端因只声明支持 `2026-07-28` 而强行回退应答 `"2025-11-25"`；客户端发现服务端版本高于自己所能理解的上限，在握手阶段即拒绝连接或后续携带 `MCP-Protocol-Version: 2025-06-18` 被 `400` 拒绝。

### 1.2 证据链

按 `maintenance/process.md` §1 分诊：现行 [docs/mcp.md:21,338](../../../docs/mcp.md#L21) 与 [decisions.md:203-224](../../../maintenance/decisions.md#L203-L224)（D21）主动选定了“仅支持 `2026-07-28` + 无会话 Streamable HTTP”。因此问题根因不在实现偏离现行规范，而在**现行规范自身收窄支持版本范围导致的兼容性取舍**。以下断言均已在基线 `ce3edc92d4da050f6877ebe51fe04089c48c2743` 与依赖源码 `github.com/modelcontextprotocol/go-sdk v1.8.0` 逐行核实：

| 事实环节 | 源码与文档证据位置 | 核实结论 |
| --- | --- | --- |
| **服务端版本锁死** | [internal/mcp/server.go:23,62](../../../internal/mcp/server.go#L23) | `const protocolVersion = "2026-07-28"`，且 `NewServer` 仅将 `[]string{protocolVersion}` 传入 `sdk.ServerOptions.SupportedProtocolVersions` |
| **HTTP 入口固定无会话** | [internal/mcp/http.go:25-32](../../../internal/mcp/http.go#L25-L32) | `NewHTTPHandler` 创建单一 `sdk.NewStreamableHTTPHandler`，固定 `Stateless: true` 与 `PropagateRequestCancellation: true` |
| **`initialize` 协商上限与头拦截** | `go-sdk@v1.8.0` `mcp/shared.go:76-99`；`mcp/streamable.go:347-357` | `negotiatedVersion` 明确将 `initialize` 协商上限截断为 `< 2026-07-28`（服务端仅列 `2026-07-28` 时硬回 `"2025-11-25"`）；随后 `ServeHTTP` 对任何 `< 2026-07-28` 且不在 `SupportedProtocolVersions` 中的 `MCP-Protocol-Version` 头直接返回 `HTTP 400` |
| **评测客户端真实 400 绕过** | [eval/mobile_use_eval/mcp_client.py:69-83,110](../../../eval/mobile_use_eval/mcp_client.py#L69-L83)；[eval/tests/test_mcp_compat.py:78-179](../../../eval/tests/test_mcp_compat.py#L78-L179)；[eval/pyproject.toml:8](../../../eval/pyproject.toml#L8)；[docs/benchmark.md:27,312](../../../docs/benchmark.md#L27) | `mcp==2.3.0` 客户端握手拿回 `2025-11-25` 后在后续 POST 带 `MCP-Protocol-Version: 2025-11-25` 触发 `400`；评测通过 `strip_compat_proto_header` 剥头绕过，且反向对照 `test_reverse_missing_proto_strip_fails_compat_server` 证实不剥头必失败 |
| **既有兼容测试未覆盖完整 HTTP 会话** | [scripts/mcp-probe/adapter.go:23,34-68](../../../scripts/mcp-probe/adapter.go#L23)；[internal/mcp/schema_test.go:787-806](../../../internal/mcp/schema_test.go#L787-L806) | 独立探针 `compatibilityHTTPInitialize` 只发一次裸 `POST initialize` 后结束；`schema_test.go` 走的是不校验 HTTP 头的 `InMemoryTransport` |
| **SDK 无会话模式下旧版取消失效** | `go-sdk@v1.8.0` `mcp/streamable.go:431,497-499`；`internal/jsonrpc2/conn.go:231-234,504-509` | 无会话模式每次 POST 创建独立临时会话，独立 POST 的 `notifications/cancelled` 找不到前次请求；且 `streamable.go:431` 明确限定 `shouldPropagateCancellation` 仅对 `protocolVersion >= 2026-07-28` 为真，旧版本 HTTP 断连不会取消在途 handler |
| **SDK 有会话模式的拒绝范围与豁免缺口** | `go-sdk@v1.8.0` `mcp/streamable.go:579-615,871-876,1516-1523`；`mcp/server.go:926-960`；`mcp/transport.go:259-270` | `StreamableServerTransport.SupportsProtocolVersion` 当 `Stateless=false` 时拒收 `>= 2026-07-28`。但 `servePOST` 在 `1516-1523` 对**不带 `_meta` 的通知（如 `notifications/cancelled`）**及 **`server/discover`** 未触发有会话拒绝分支（`Preempt` 仍会执行 `conn.Cancel`），且 `serveStatefulGET`/`DELETE` 不拦截 `2026-07-28` 头，必须在入口显式阻断混用 |
| **SDK 无版本头时的批处理回退与三版本边界** | `go-sdk@v1.8.0` `mcp/streamable.go:1445-1453`；[internal/mcp/http_test.go:66-70,208-223,295-301](../../../internal/mcp/http_test.go#L66-L70) | `servePOST` 在 `MCP-Protocol-Version` 头为空时默认将版本回退为 `2025-03-26`，从而放行 JSON-RPC 批处理（即便正文 `initialize` 声明 `2025-11-25`）；而 `2025-06-18` 起规范已禁用批处理且引入 `structuredContent`；入口同时需保护 `http_test.go` 中不带版本头与会话 ID 的单条 `tools/list` 测试 |
| **取消结果分层、客户端退休、独立 `P_end` 与 `end` 撤权** | [internal/mcp/server.go:154,261-264,279-385](../../../internal/mcp/server.go#L154)；[internal/client/client.go:296-308](../../../internal/client/client.go#L296-L308)；[docs/mcp.md:349-359](../../../docs/mcp.md#L349-L359)；[docs/interface.md:456-466](../../../docs/interface.md#L456-L466)；`go-sdk@v1.8.0` `mcp/transport.go:301-323` | 取消时 `server.go:261-264` 将原工作编号 `P_work` 放入 `EndRequest.Reference`，而 `client.EndWithOptions`（`client.go:297`）为 `end` **独立生成新的操作编号 `P_end`（`P_end != P_work`）**；取消包装保留已知服务事实或返回 `operation_unknown`/`uncertain`；`go-sdk` 客户端取消默认立即本地退休返回 `ctx.Err()` 并异步尽力发 `notifications/cancelled`；`end` 放行后**立即撤销原设备会话**，不可再按活动会话续用 |
| **DELETE 状态码盲区与停机等待** | `go-sdk@v1.8.0` `mcp/streamable.go:2788-2794`；`mcp/server.go:874-879,2136-2164`；`internal/jsonrpc2/conn.go:504-509`；[cmd/device-mcp/main.go:34,175-177](../../../cmd/device-mcp/main.go#L34) | 客户端 `Close()` 发 `DELETE` 后仅关闭响应体而不检查 HTTP 状态码；服务端 `ServerSession.Close()` 会等待该会话在途请求结束后才关闭连接（仅对空闲 `GET` SSE 立即解除阻塞），`server.Sessions()` 同时包含无会话临时会话 |
| **发布清单未核验 MCP 协议字段** | [scripts/build-release.ps1:60](../../../scripts/build-release.ps1#L60)；[scripts/verify-manifest.ps1](../../../scripts/verify-manifest.ps1) | 当前 `verify-manifest.ps1` 不校验证书之外的 `$release.mcp` 协议字段，漏写或乱序不会阻断清单检查 |

### 1.3 为什么直觉会出错

1. **为什么不能“只把 `2025-11-25` 和 `2025-06-18` 加进 `SupportedProtocolVersions`，继续保持单一无会话处理器”？**
   - 表面上握手、`tools/list` 与工具调用都能通，但旧协议以**另发一次 `POST notifications/cancelled`** 通知服务端取消请求 ID，而无会话模式下每次 HTTP POST 都是独立的临时会话，取消通知找不到正在运行的 `act`/`wait_for`/`shell`；同时 `go-sdk` 在无会话模式明确禁止将旧协议的 HTTP 断连传播为取消（`streamable.go:431`）。结果是旧版客户端点击取消或中断后，设备操作仍继续运行且永不触发有界 `end(P)`。此外不发 `Mcp-Session-Id` 且对 `GET` 回 `405` 虽合规范，也可能使假定存在会话 ID 或开启 `GET` SSE 的第三方客户端行为异常。
2. **为什么不能“直接把整个 `StreamableHTTPHandler` 改成 `Stateless: false`（全有会话）”？**
   - `go-sdk v1.8.0` 明确禁止有状态处理器服务 `2026-07-28`（`streamable.go:871-876,1523-1554`），`server/discover` 会停止通告 `2026-07-28`，导致全部新版客户端被迫回退到旧版本，与当前项目既有架构和验收路径相悖。
3. **为什么不能把“协议混用”与“批处理拦截”全盘托付给 `go-sdk` 默认校验？**
   - `go-sdk` 对带 `Mcp-Session-Id` 的无 `_meta` 通知、`server/discover`、`GET`/`DELETE` 均未拦 `MCP-Protocol-Version: 2026-07-28`，且省略 `MCP-Protocol-Version` 头时按 `2025-03-26` 放行批处理。必须在入口显式兜住这两类边界。

---

## 2. 目标与非目标

**目标**：
1. 在同一个 `http://127.0.0.1:18882/mcp`（转发 `18883/mcp`）入口与同一份令牌认证/Origin 校验下，将服务端支持集合扩展为 **`2026-07-28`、`2025-11-25`、`2025-06-18`**，且三版本通道统一禁用 JSON-RPC 批处理。
2. **接入方零特殊配置**：`2026-07-28` 客户端通过 `server/discover` 自动选定 `2026-07-28` 走原有无会话路径；`2025-11-25` 与 `2025-06-18` 客户端通过 `initialize` 原样协商两旧版之一（`initialize` 若请求其他版本则按规范回退应答 `2025-11-25` 由客户端断连），获得 `Mcp-Session-Id` 并走有会话路径。
3. **取消与收尾语义符合事实分层**：`2025-11-25`/`2025-06-18` 会话内的 `notifications/cancelled`（严格同会话、同请求 ID 隔离，拒绝跨会话或混用 `2026-07-28` 头取消）与 `2026-07-28` 的 HTTP 流断开，均汇入 [internal/mcp/server.go:258-413](../../../internal/mcp/server.go#L258-L413) 同一套取消包装：工作工具以独立操作编号 `P_end != P_work` 发起 5 秒有界 `end(reference=P_work, allow_borrowed=true)`，`app(find/list)`/`snap`/`watch`/无 `P` 只读工具不发 `end`；保留已知服务事实或 `operation_unknown`/`call_cancelled`。
4. **严格守住唯一权威边界**：有会话路径的 `Mcp-Session-Id` 仅存在于内存传输层，默认空闲 2 小时回收，进程重启失效返回 `404`，绝不写入账本、不承载也不改变 `internal/engine` 的设备会话、租约与 `O`/`P` 归属。
5. **消除客户端绕过补丁、补全探针与清单核验**：移除 `eval/mobile_use_eval` 剥头钩子；升级 `scripts/mcp-probe` 用真实 HTTP 完整会话（含 HTTP 状态码核验 `DELETE -> 204`、复用 `404` 及 `server/discover` 支持列表比对）验证 `2025-11-25` 与 `2025-06-18`；扩展 `scripts/verify-manifest.ps1` 核验 `mcp` 字段；同步 `docs/` 并通过只读文档审计；以 `0.68.0`（契约 `51`）完成单 APK 覆盖安装、最小实机闭环与 Windows 探针替换验证。

**非目标**：
- 不支持 `2025-03-26` 及更早版本（包括 `2024-11-05` HTTP+SSE 双端点传输），也不允许无版本头 JSON 数组触发 `2025-03-26` 批处理。
- 不新增端口、不新增配置开关或客户端名称/User-Agent 特判、不持久化 MCP 协议会话、不新增/修改任何工具名称、Schema、结果格式或目录指纹。
- 不修改 `/api/*`、`/v1/control/sync`、`contract_version`、`internal/engine`、`internal/client`、`internal/protocol`（生成版本常量外）、`internal/android`、`internal/store` 或 `android-control` 业务代码。
- 旧协议下若客户端**不发 `notifications/cancelled`**、仅单方面断开 `POST` HTTP 连接，不视为取消（遵守 `2025-*` 规范允许断线重连语义与 `go-sdk` 既有行为）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持仅 `2026-07-28` + 无会话入口 | 零开发成本 | 未改写请求头的 `2025-11-25` / `2025-06-18` 客户端持续在 `tools/list` 或 `initialize` 失败（400/拒连），评测必须维持剥头补丁 |
| **R2 扩充无会话列表（路线 A）** | 将 `2025-11-25`、`2025-06-18` 加入 `SupportedProtocolVersions`，仍仅用单一 `Stateless: true` 处理器 | 改动极小，无需管理内存会话 | **无法真正取消旧版调用**：`notifications/cancelled` 找不到原请求且 SDK 不传播旧版 HTTP 断连取消，设备慢动作继续执行；个别强依赖 `Mcp-Session-Id` 或 `GET` SSE 的旧客户端仍不兼容 |
| **R3 同一入口按协议自动分流（路线 B，已选定）** | 同一 `/mcp`、同一 `*sdk.Server`，入口后挂接无会话处理器（`2026-07-28`）与有会话处理器（`2025-11-25`/`2025-06-18`），请求在入口前置检查协议混用与批处理后再按版本与 `Mcp-Session-Id` 分流 | 增加约百余行 HTTP 路由/前置门禁与停机关闭；服务重启或超时后旧会话返回 `404` 需客户端重连 | 若漏掉无头批处理、`sid != ""` 混用 `2026-07-28` 通知/`server/discover` 或无头裸请求，会造成协议串用或测试回归；由 §4、§5 精确闭环 |
| **R4 全量退回有会话模式（路线 C）** | 单一处理器改 `Stateless: false` | 不必维护分流逻辑 | `go-sdk v1.8.0` 禁止有状态模式服务 `2026-07-28`，等于放弃当前现代协议支持与断连即取消能力 |

**选定理由**：用户已明确选定最近三版本范围与 **R3（路线 B）**。这是唯一能在接入方零配置前提下同时保证 `2026-07-28` 零回归、完整跑通 `2025-11-25`/`2025-06-18` 并保持取消与有界 `end(P)` 语义不降级的方案。

---

## 4. 判据

### 4.1 协议集合与协商判据

1. **严格区分两个协议集合**：
   - **服务端支持集合**：`supportedProtocolVersions = []string{"2026-07-28", "2025-11-25", "2025-06-18"}`，注册于 `sdk.ServerOptions.SupportedProtocolVersions`。现代发现方法 `server/discover` 返回完整三版本列表；
   - **`initialize` 握手可原样协商集合**：仅两个旧版本 `{"2025-11-25", "2025-06-18"}`（受 `go-sdk` `mcp/shared.go:76-99` 约束）。
2. **版本协商结果**：
   - 现代客户端发 `server/discover`：通过无会话处理器返回 `SupportedVersions = ["2026-07-28", "2025-11-25", "2025-06-18"]`，支持 `2026-07-28` 的客户端协商选定 `2026-07-28`；若携带 `> 2026-07-28` 的未来版本号，仍由无会话路径按 SDK 规范回 `CodeUnsupportedProtocolVersion` 携带三版本列表以便其协商至 `2026-07-28`。
   - 旧版客户端发 `initialize`（无 `Mcp-Session-Id`）：通过有会话处理器由 SDK `negotiatedVersion` 结算——请求 `"2025-11-25"` 返回 `"2025-11-25"`；请求 `"2025-06-18"` 返回 `"2025-06-18"`；请求不在这两个旧版本内的值（包括 `"2025-03-26"`、`"2024-11-05"`、`"2026-07-28"`）均回退应答 `"2025-11-25"`，由不兼容的客户端按生命周期规范自行断开。
   - 任何带 `MCP-Protocol-Version` 请求头且 `< "2026-07-28"` 但不在 `{"2025-11-25", "2025-06-18"}` 的 HTTP 请求（如 `"2025-03-26"`、`"1999-01-01"`），一律由接入入口返回 **`HTTP 400 Bad Request`**，错误信息列出支持列表 `2026-07-28,2025-11-25,2025-06-18`。
3. **全入口统一禁用 JSON-RPC 批处理**：三条协议通道均不允许 JSON 数组（`[...]`）形式的批处理请求。核心不变式为：**所有批处理请求零工具派发、零新增持久会话**。实际 HTTP 状态码严格按 §4.2 优先级生效：通过 §4.2 前置门禁与 `1 MiB` 限额检查后，无会话 ID 及已知旧会话的批处理一律在创建会话或派发前拒绝为 **`HTTP 400 Bad Request`**；若先触发前置门禁、`413` 超限或“显式旧版本头 + 不存在的 `Mcp-Session-Id`”（由有会话 SDK 先查表回 `404`），按各自前置判据返回并同样保持零派发、零新增会话。

### 4.2 同一 `/mcp` 入口的确定性优先级与分流判据

所有请求**严格按以下固定顺序判定**（不另建第二套会话表，不按客户端名称或 User-Agent 特判）：

1. **认证门禁**：`authorized` 失败 → `401 Unauthorized`（`WWW-Authenticate: Bearer`）；
2. **Origin 门禁**：非空 `Origin` 不在允许列表 → `403 Forbidden`；
3. **结果模式门禁**：`ResultModeFromHeader` 非法 → `400 Bad Request`；
4. **非法旧版协议头门禁**：`proto := req.Header.Get("Mcp-Protocol-Version")` 满足 `proto != "" && proto < "2026-07-28" && proto ∉ {"2025-11-25", "2025-06-18"}` → 交 `stateless.ServeHTTP` 直接返回 `400 Bad Request`（列出三支持版本）；
5. **协议混用前置门禁（H1）**：`sid := req.Header.Get("Mcp-Session-Id")`，只要 **`sid != "" && proto >= "2026-07-28"`**（覆盖 `POST`、`GET`、`DELETE` 及 `tools/call`、无 `_meta` 通知、`server/discover` 等全部方法）→ **入口直接返回纯文本 `400 Bad Request: Mcp-Session-Id is not supported for protocol version >= 2026-07-28`**（优先级高于会话存在性查表，从而无需另建第二套会话表，也绝不放行任何通知或发现请求进入有会话连接）；
6. **有/无会话 ID 与批处理分流**：

| `sid` | HTTP 方法 | `proto` | 正文与介质形态 | 路由目标 / 门禁结果 | 期望行为 |
| --- | --- | --- | --- | --- | --- |
| **有** | `POST` | `""` | `Content-Type` 为 JSON 且 `PeekBody(<=1 MiB)` 首字节为 `'['` | **入口直接 `400` 拒批处理** | 禁止省略版本头的旧会话批处理绕过；超 `1 MiB` 回 `413` |
| **有** | `POST` | `""` | `Content-Type` 为 JSON 且非数组（或非 JSON） | **有会话处理器** | 会话不存在回 `404`；若正文带 `_meta.protocolVersion >= 2026-07-28`，SDK 在 `servePOST` 拒回 `400`；正常单条通知/调用正常执行 |
| **有** | `POST` | `2025-11-25` / `2025-06-18` | 不窥视 | **有会话处理器** | 会话不存在回 `404`；批处理由 SDK 在 `servePOST` 拒回 `400`；`_meta` 混用新版由 SDK 拒回 `400`；正常请求（含 `notifications/cancelled`）按会话执行 |
| **有** | `GET` / `DELETE` | `""` / `2025-11-25` / `2025-06-18` | — | **有会话处理器** | 开启独立 SSE 流 / 终止会话返回 `204`；会话不存在回 `404` |
| **无** | `GET` / `DELETE` | `2025-11-25` / `2025-06-18` | — | **有会话处理器** | 回 `400 Bad Request: GET/DELETE requires an Mcp-Session-Id header` |
| **无** | `GET` / `DELETE` / 其他非 `POST` | `""` / `>= 2026-07-28` | — | **无会话处理器** | 回 `405 Method Not Allowed`（`Allow: POST`） |
| **无** | `POST` | `>= 2026-07-28` | 不窥视 | **无会话处理器** | `server/discover`、`2026-07-28` 调用、未来版本协商及 SDK 拒批处理 |
| **无** | `POST` | `""` / `2025-11-25` / `2025-06-18` | 非 `application/json` | **无会话处理器** | 不读体，直接回 `415 Unsupported Media Type` |
| **无** | `POST` | `""` / `2025-11-25` / `2025-06-18` | `PeekBody(<=1 MiB)` 首字节为 `'['` | **入口直接 `400` 拒批处理** | 拦截无头 `[initialize]` / `[initialize, tools/call]` 等批处理，零会话创建、零派发 |
| **无** | `POST` | `""` / `2025-11-25` / `2025-06-18` | 单对象有效 JSON 且 `method == "initialize"` | **有会话处理器** | 创建内存协议会话，响应头返回 `Mcp-Session-Id` |
| **无** | `POST` | `2025-11-25` / `2025-06-18` | 非 `initialize` | **入口直接 `400`** | 回 `400 Bad Request: Mcp-Session-Id header is required` |
| **无** | `POST` | `""` | 非 `initialize`（含 `server/discover`、无头单条 `tools/list`、空体/畸形 JSON） | **无会话处理器** | 保留 [http_test.go:66-70](../../../internal/mcp/http_test.go#L66-L70) 兼容裸请求与 SDK 畸形体错误 |

### 4.3 协议会话生命周期、取消与停机判据

- **纯内存与唯一权威**：MCP 协议会话只保存 SDK `ServerSessionState`（协商版本、客户端能力、初始化标记）与 JSON-RPC 在途请求 ID 映射；不保存设备会话 ID、`O`/`P` 引用、租约或输入授权，不写入 `<state_dir>` 恢复账本。
- **空闲回收（2 小时）**：`statefulHandler` 配置 `SessionTimeout = 2 * time.Hour`（覆盖设备侧 `keepalive` 最大 120 分钟）。SDK 在任意 `POST` 请求执行期间自动暂停计时器，全部 `POST` 完成后重新计时；超时回收仅关闭该 MCP 传输会话与关联的 `GET` SSE 流，**绝不向设备服务发送 `end`**。
- **取消事实分层**：
  1. **传输层**：带同一 `Mcp-Session-Id` 的 `notifications/cancelled` 经 SDK `canceller.Preempt` 仅取消该会话中对应请求 ID 的 handler `ctx`，不跨会话波及持有相同 JSON-RPC ID 的其他会话；
  2. **适配器收尾层**：工作工具向设备服务发起一次独立 `end` 请求——其请求头为 `client.EndWithOptions` 独立生成的 **`X-Mobile-Use-Operation = P_end`（`P_end != P_work`）**，请求体为 `{"reference": P_work, "allow_borrowed": true}`（见 [server.go:261-264](../../../internal/mcp/server.go#L261-L264)、[client.go:296-308](../../../internal/client/client.go#L296-L308)），避免复用 `P_work` 触发服务重放语义；`app(find/list)`/`snap`/`watch`/无 `P` 只读工具不发 `end`。服务端响应保留已知服务事实（若未取到服务结果且 `end` 返回 `operation_unknown` 则为 `operation_unknown`/`uncertain`；无服务结果且非 `operation_unknown` 则为 `call_cancelled`），并一律设置 `IsError=true` 与 `error.details.mcp.{cancelled,cancellation}`；标准客户端本地调用按 `go-sdk` 异步取消契约可立即返回 `ctx.Err()`，不强制把客户端收到 `IsError=true` 作为唯一判据；
  3. **设备层**：`end(reference=P_work, allow_borrowed=true)` 放行后原设备会话即已撤权（`ended`）并进入独立物理收尾，**不宣称已派发到设备的 Android 命令已被撤回**；新会话准入由独立 `can_start` 判定。
- **停机与强制关闭边界**：`device-mcp` 收到退出信号时，在 `httpServer.RegisterOnShutdown` 中并发调用 `server.Sessions()` 的 `Close()`（该快照亦含无会话临时连接，对仅挂起 `GET` SSE 的空闲旧会话立即关闭 `c.done` 解除挂起；对存在阻塞 `POST` 的会话会等待其在 `httpShutdownBudget = 2s` 内排水）。若 `httpServer.Shutdown(shutdownCtx)` 超时返回非空错误，立即调用 `_ = httpServer.Close()` 强制断开连接，确保进程在监督器 3 秒窗口内退出。**强制关闭只保证进程按时退出，不代表被中断的设备工作已完成收尾。**

---

## 5. 算法

```text
HTTP 请求进入 NewHTTPHandler
  ├─ 1. authorized 失败 ───────────────────────────────────▶ 401 + WWW-Authenticate: Bearer
  ├─ 2. Origin 非空且不在精确 allowlist ──────────────────▶ 403 forbidden
  ├─ 3. ResultModeFromHeader 非法 ────────────────────────▶ 400 invalid result mode
  ├─ 4. 读请求头 sid = Mcp-Session-Id, proto = Mcp-Protocol-Version
  │     ├─ proto != "" && proto < "2026-07-28" && proto ∉ {2025-11-25, 2025-06-18}
  │     │    └─ 交 stateless.ServeHTTP ─────────────────▶ 400 Unsupported protocol version
  │     ├─ sid != "" && proto >= "2026-07-28"
  │     │    └─ 直接返回纯文本 ─────────────────────────▶ 400 Mcp-Session-Id cannot mix with >= 2026-07-28
  │     ├─ sid != ""
  │     │    ├─ POST && isJSON(req) && proto == ""
  │     │    │    └─ PeekBody(<= 1 MiB)
  │     │    │         ├─ 超限 / 读错 ──────────────────▶ 413 / 400
  │     │         ├─ 还原 req.Body; 若首非空白字节 == '[' ▶ 400 JSON-RPC batching is not supported
  │     │    └─ 交 stateful.ServeHTTP
  │     │         ├─ sid 不存在 / 过期 ─────────────────▶ 404 session not found
  │     │         ├─ _meta.protocolVersion >= 2026-07-28 ▶ 400 (CodeUnsupportedProtocolVersion / HeaderMismatch)
  │     │         ├─ POST + notifications/cancelled ────▶ Preempt → 仅本会话 conn.Cancel(id) → 有界 end(reference=P_work, P_end != P_work)
  │     │         └─ GET / DELETE / 正常 POST ──────────▶ 挂起 SSE / 204 删会话 / 工具调用
  │     └─ sid == ""
  │          ├─ GET || DELETE
  │          │    ├─ proto ∈ {2025-11-25, 2025-06-18} ──▶ 交 stateful.ServeHTTP (400 缺 Mcp-Session-Id)
  │          │    └─ 其余 ──────────────────────────────▶ 交 stateless.ServeHTTP (405 Allow: POST)
  │          ├─ 非 POST ────────────────────────────────▶ 交 stateless.ServeHTTP (405 Allow: POST)
  │          └─ POST
  │               ├─ proto >= "2026-07-28" ─────────────▶ 交 stateless.ServeHTTP
  │               ├─ !isJSON(req) ──────────────────────▶ 交 stateless.ServeHTTP (415)
  │               └─ PeekBody(<= 1 MiB) 失败/超限 ─────▶ 413 Request Entity Too Large / 400
  │                    ├─ 还原 req.Body
  │                    ├─ 首非空白字节 == '[' ──────────▶ 400 JSON-RPC batching is not supported
  │                    ├─ json.Unmarshal 单对象 method=="initialize" ▶ 交 stateful.ServeHTTP (建会话 + 发 sid)
  │                    ├─ proto ∈ {2025-11-25, 2025-06-18} ▶ 400 Mcp-Session-Id header is required
  │                    └─ 其余（server/discover、裸工具调用、畸形/空体）▶ 交 stateless.ServeHTTP
```

### 5.1 `PeekBody` 正文窥视精确规则

- **触发条件**：仅当 `req.Method == POST` 且满足以下之一时触发：
  1) `sid != "" && proto == "" && isJSONContentType(req)`（仅做批处理数组首字节拦截）；
  2) `sid == "" && (proto == "" || proto == "2025-11-25" || proto == "2025-06-18") && isJSONContentType(req)`（做批处理拦截与 `initialize` 识别）。
- `isJSONContentType` 使用 `mime.ParseMediaType`（同 `go-sdk` `baseMediaType`），匹配 `"application/json"`，兼容 `; charset=utf-8` 等参数。
- 使用 `http.MaxBytesReader(w, req.Body, 1<<20)` 读取字节：若返回 `*http.MaxBytesError`，直接写出 `413` 文本响应并终止；若其他读取错误，回 `400`。
- 成功读取 `body` 后立即重置 `req.Body = io.NopCloser(bytes.NewReader(body))` 与 `req.ContentLength = int64(len(body))`。
- `trimmed := bytes.TrimSpace(body)`：
  - 若 `len(trimmed) > 0 && trimmed[0] == '['`：直接标记 `isBatch = true`，由入口返回 `400 Bad Request: JSON-RPC batching is not supported`；
  - 仅在 `sid == ""` 且非数组时，使用标准整文档解码 `json.Unmarshal(trimmed, &probeObj)`（不采用流式只读首个对象的解码器，防止 `{"method":"initialize"}{...}` 尾随第二段载荷通过）：仅当整文档解码成功且 `probeObj.Method == "initialize"` 时置 `hasInitialize = true`；空体、语法错误或尾随垃圾置 `hasInitialize = false`，在 `proto == ""` 时交由 `stateless.ServeHTTP` 按 SDK 语义回 `400`，在 `proto ∈ {2025-11-25, 2025-06-18}` 时被入口拒回 `400`。

### 5.2 失败与异常场景的确定性返回值

以下状态与响应严格按 §4.2 的前置门禁顺序依次判定（例如鉴权 `401`、Origin `403`、结果模式 `400`、非法头 `400`、协议混用 `400` 与 `1 MiB` 限额 `413` 均按既定先后顺序优先于后续分支）：

| 异常场景（在更靠前的门禁已通过前提下） | 预期结果 |
| --- | --- |
| 缺失/错误 Bearer 令牌 | `401 Unauthorized` + `WWW-Authenticate: Bearer` |
| 非空且未授权 `Origin` | `403 Forbidden` |
| 非法 `X-Mobile-Use-Result-Mode` | `400 Bad Request` |
| 非法或不支持的旧版 `MCP-Protocol-Version`（`< 2026-07-28` 且非 `2025-11-25`/`2025-06-18`） | `400 Bad Request`（列出支持版本 `2026-07-28,2025-11-25,2025-06-18`） |
| 同时携带非空 `Mcp-Session-Id` 与 `MCP-Protocol-Version >= 2026-07-28`（任意方法） | `400 Bad Request`（入口直接拒绝，优先于 `404` 查表） |
| `POST` 携带 JSON 数组批处理（满足 `1 MiB` 限额且通过前置门禁后） | 统一保证**零工具派发、零新增持久会话**：无会话 ID 与已知旧会话一律回 `400 Bad Request`（且既有有效会话不受影响）；不存在的旧会话带显式旧版本头（`2025-11-25`/`2025-06-18`）跳过 `PeekBody`，由有会话 SDK 先查表回 `404` |
| 携带 `2025-11-25`/`2025-06-18` 非 `initialize` 请求但缺失 `Mcp-Session-Id` | `400 Bad Request` |
| 携带已过期、已 `DELETE` 或更换密钥/服务重启前的旧 `Mcp-Session-Id`（需先通过新密钥 `401` 认证） | `404 Not Found` (`session not found`) |
| 已有旧会话（带 `Mcp-Session-Id`）无新版头但正文带 `_meta.protocolVersion >= 2026-07-28` | `400 Bad Request` + JSON-RPC `CodeUnsupportedProtocolVersion` / `CodeHeaderMismatch` |
| `POST` 请求体超过 `1 MiB`（无论经 `PeekBody` 或跳过 `PeekBody` 直入任一处理器） | `413 Request Entity Too Large` |
| `2025-*` 会话中工具调用被 `notifications/cancelled` 取消 | 工作工具以独立操作编号 `P_end != P_work` 触发 5s 有界 `end(reference=P_work, allow_borrowed=true)`；保留原流等待时服务端写回 `IsError=true`（保留已知服务事实或 `operation_unknown`/`call_cancelled` 及 `error.details.mcp.*`）；标准客户端本地调用可按异步退休返回 `ctx.Err()` |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/mcp/server.go](../../../internal/mcp/server.go) | 将 `const protocolVersion = "2026-07-28"` 保留为最新协议常量并新增 `supportedProtocolVersions = []string{"2026-07-28", "2025-11-25", "2025-06-18"}`；`NewServer` 传入 `SupportedProtocolVersions: slices.Clone(supportedProtocolVersions)` |
| [internal/mcp/http.go](../../../internal/mcp/http.go) | `HTTPConfig` 新增可选 `SessionTimeout time.Duration`（`<= 0` 默认 `2 * time.Hour`）；定义常量 `maxRequestBodyBytes = 1 << 20`（覆盖 SDK 默认 4 MiB），并在 `NewHTTPHandler` 中为**两个处理器显式传入**该上限：`stateless` 配 `{Stateless: true, PropagateRequestCancellation: true, MaxRequestBodyBytes: maxRequestBodyBytes}`、`stateful` 配 `{Stateless: false, SessionTimeout: effectiveTimeout, MaxRequestBodyBytes: maxRequestBodyBytes}`；实现 §4.2/§5 的优先级门禁、`PeekBody`（1 MiB 上限 + 禁数组 + `json.Unmarshal` 识别 `initialize`）与分流 |
| [internal/mcp/http_test.go](../../../internal/mcp/http_test.go) | 保留现有测试并按 §8.1 补齐：三版本全闭环、HTTP transport 脱敏观测（验证 `DELETE -> 204`、删后 `404`）、H1 三类混用负向测试、H2 四类批处理测试、M3 跨会话同 ID 取消隔离、H3 取消事实保留与异步退休对照、空闲超时与并发隔离 |
| [cmd/device-mcp/main.go](../../../cmd/device-mcp/main.go) 及 [lifecycle_test.go](../../../cmd/device-mcp/lifecycle_test.go) | `serveHTTP` 在 `httpServer.RegisterOnShutdown` 中并发关闭 `server.Sessions()`（立即解除空闲 `GET` SSE）；`httpServer.Shutdown(shutdownCtx)` 返回非空错误时调用 `_ = httpServer.Close()`。新增“仅挂起空闲 `GET` SSE 优雅停机”与“挂起 `GET` SSE + 阻塞 `POST` 在 3s 窗口内兜底强制退出”两个测试用例 |
| [eval/mobile_use_eval/mcp_client.py](../../../eval/mobile_use_eval/mcp_client.py)、[eval/mobile_use_eval/__init__.py](../../../eval/mobile_use_eval/__init__.py)、[eval/tests/test_mcp_compat.py](../../../eval/tests/test_mcp_compat.py) | 移除 `strip_compat_proto_header`、`_async_strip_compat_proto_header` 与 `SUPPORTED_MCP_PROTOCOL_VERSION` 及其 `__init__.py` 导出；重写 `test_mcp_compat.py`，验证未魔改 `mcp==2.3.0` 客户端经有会话桩/服务端完整走通 `initialize` (`2025-11-25`)、`Mcp-Session-Id`、`MCP-Protocol-Version: 2025-11-25` 工具调用与 `DELETE -> 204` |
| [scripts/mcp-probe/adapter.go](../../../scripts/mcp-probe/adapter.go)、[checks.go](../../../scripts/mcp-probe/checks.go)、[main.go](../../../scripts/mcp-probe/main.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go) | 保留主链路与 `instructions_compat` 在无二次传输时的 `SKIP` 语义（兼容 `probe_test.go:2130-2165`）；为 `http-remote` 升级完整兼容校验：① 用脱敏 HTTP transport 包装器（仅记方法、状态码与是否存在会话 ID，不打印原始会话 ID 与认证头）分别对 `2025-11-25`、`2025-06-18` 验证 `initialize` 取得非空 `Mcp-Session-Id`、协商版本与 `Instructions` 一致、后续请求携带同一会话 ID 与版本头完成 `ListTools` 与 `CallTool("status")`、`Close()` 实际触发 `DELETE -> 204`、删除后复用返回 `404`；② 向 `/mcp` 发 `server/discover` 直接校验线上 `SupportedVersions` 严格等于 `["2026-07-28", "2025-11-25", "2025-06-18"]` |
| [scripts/build-release.ps1](../../../scripts/build-release.ps1)、[scripts/verify-manifest.ps1](../../../scripts/verify-manifest.ps1)、[release/versions.json](../../../release/versions.json) + 4 生成文件 | `build-release.ps1:60` 保持 `protocol = '2026-07-28'` 并增补 `supported_protocols = @('2026-07-28', '2025-11-25', '2025-06-18')`；`verify-manifest.ps1` 强制校验 `$release.mcp.sdk`、`$release.mcp.protocol` 与有序 `$release.mcp.supported_protocols`；`release/versions.json` 推进至 `0.68.0` / 契约 `51` / `android_version_code` `71` 并运行 `generate-version.ps1` |
| [docs/](../../../docs/mcp.md) 与 [README.md](../../../README.md) | 同步更新 §6.5 所列 8 份正式文档与 `README.md` |

### 6.2 配置与取值

- **支持版本常量**：`[]string{"2026-07-28", "2025-11-25", "2025-06-18"}`，编译期固定在 `internal/mcp`，不开放运行时配置项或客户端开关。
- **旧版 HTTP 会话空闲超时**：`defaultLegacySessionTimeout = 2 * time.Hour`（与设备侧 `keepalive` 最大 120 分钟对齐；`HTTPConfig.SessionTimeout <= 0` 时取该默认值，仅测试可通过 `HTTPConfig` 传入短时长）。
- **请求体上限**：`maxRequestBodyBytes = 1 << 20`（1 MiB，显式覆盖 `go-sdk` `mcp/streamable.go:224,242-243` 的默认 4 MiB 上限；`PeekBody`、`stateless` 与 `stateful` 处理器均统一使用该值，与现有 [http.go:30](../../../internal/mcp/http.go#L30) 一致）。
- **发布版本**：`release_version = "0.68.0"`、`contract_version = 51`（不变）、`android_version_code = 71`。

### 6.3 日志与可观测性

- 严格遵守 `AGENTS.md` 硬约束 #10（日志白名单）：`internal/mcp` 仅继续记录既有 `mcp.start` 与 `mcp.tool`；探针 HTTP 观测包装器仅输出脱敏后的方法、状态码与布尔 `has_session_id`，严禁输出原始 `Mcp-Session-Id`、`Authorization`、请求体或异常字符串；不在 `sdk.NewServer` 或 `sdk.NewStreamableHTTPHandler` 中注入原始 `slog.Logger`。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 硬约束 #1（唯一权威） | 严守：`Mcp-Session-Id` 仅属于 HTTP 传输连接与 `notifications/cancelled` 关联，设备会话/租约/`O`/`P`/输入授权仍由 `internal/engine` 唯一持有 |
| 硬约束 #2（STOP 不等待）& 事实分层 | 严守：旧协议取消触发既有的 5s 有界 `end(reference=P_work, allow_borrowed=true)`（使用独立 `P_end != P_work`），保留已知服务事实或 `operation_unknown`/`call_cancelled`，绝不宣称已派发设备命令已撤回 |
| 硬约束 #3–#10 | 零影响：不改 `internal/engine`、`internal/protocol` 解码器或账本结构，不新增非白名单日志 |
| 硬约束 #13 & #19（单一版本源、清单核验与发布交付） | 严格遵循：`verify-manifest.ps1` 纳入 `mcp` 字段核验；提交实现后完成单 APK 覆盖安装、最小实机闭环与 Windows `build/mcp-probe.exe` 替换验证 |
| 硬约束 #15（文档审计门禁） | 严格遵循：提交实现前对本次变更的全部 `docs/` 文件执行独立只读文档审计并取得 clean 结论 |

### 6.5 契约与文档影响

- **契约**：`/api/*` 与 `/v1/control/sync` 契约**不改变**（`contract_version` 保持 `51`），14 个 MCP 工具目录 SHA-256 指纹保持不变。
- **需同步修订的正式文档**：
  - [docs/mcp.md](../../../docs/mcp.md#L21)（§1 区分支持三版本集合与 `initialize` 两版本原样协商集合、全入口禁批处理；§4 有会话 `Mcp-Session-Id`/`GET`/`DELETE`/2h 超时/重启 `404`；§5 补充 `notifications/cancelled` 跨会话隔离、混用拒回与传输会话边界）；
  - [docs/integration.md](../../../docs/integration.md#L74)（§2.1 区分两代握手与目录发现；§6 修正 `GET /mcp` 返回 `405` 的前提为未携带有效旧会话 ID）；
  - [docs/benchmark.md](../../../docs/benchmark.md#L27)（更新发行号，移除 `strip_compat_proto_header` 与 400 排查条目，改述为直连兼容 `2025-11-25`）；
  - [docs/architecture.md](../../../docs/architecture.md#L49)（§1 适配层隔离补记同入口无会话/有会话双传输通道与唯一权威边界，同步发行号/versionCode）；
  - [docs/release.md](../../../docs/release.md#L34)、[docs/runbook.md](../../../docs/runbook.md#L56)、[docs/interface.md](../../../docs/interface.md#L493)、[docs/control-protocol.md](../../../docs/control-protocol.md#L40)、[README.md](../../../README.md#L5)（同步 `0.68.0` / `versionCode 71` / 冻结 `source_commit` 及探针/清单兼容性校验描述）；归档时同步在 [maintenance/decisions.md](../../../maintenance/decisions.md) 登记 D21 演进条目。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 未做任何客户端魔改的 `2025-11-25` 与 `2025-06-18` Streamable HTTP MCP 客户端（如 Python `mcp==2.3.0`、常见桌面与手机端宿主）可直接填入地址与 Bearer 令牌接入，各自按支持集合协商最高版本并完成 `tools/list` 与全部 14 个工具调用。
2. 旧版客户端发起 `notifications/cancelled` 时，服务端能精准取消本会话内的在途调用并按既定边界对工作工具以独立 `P_end != P_work` 触发 5 秒有界 `end(reference=P_work, allow_borrowed=true)`（立即撤权并启动收尾；不宣称已派发到设备的命令已被撤回）。
3. 现有 `2026-07-28` 客户端与所有 `result v4`/`tree v5`/`structuredContent` 行为零回归，且评测客户端不再依赖剥头补丁。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 最高只支持 `2025-03-26` 或 `2024-11-05`（HTTP+SSE 双端点）的客户端依然接入失败 | 本次承诺范围仅覆盖 `2026-07-28`、`2025-11-25`、`2025-06-18`；老版本缺乏 `structuredContent` 规范或采用双端点 SSE 传输，不予降级兼容 |
| 发送 JSON-RPC 数组批处理的客户端被拒为 `400` | 三版本入口统一禁用批处理，包含省略 `MCP-Protocol-Version` 头的请求 |
| 旧版客户端**只断掉 `POST` TCP/HTTP 连接而不发 `notifications/cancelled`**，在途调用不会立即取消 | 按 `2025-*` Streamable HTTP 规范与 `go-sdk v1.8.0` 设计，旧协议 `POST` 流断开可能只是网络抖动等待 `Last-Event-ID` 重连，取消必须通过同一会话的 `notifications/cancelled` 通知发出 |
| `device-mcp` 重启或控制 App 被回收后，旧版客户端未重新 `initialize` 的后续请求返回 `404`；更换密钥后仍持旧令牌的请求先返回 `401` | 鉴权在会话查表之前执行（旧令牌必回 `401`）；通过新密钥认证后，重启清空内存旧会话使旧 `Mcp-Session-Id` 回 `404`，客户端须重新 `initialize` |
| 停机超时后强制关闭 HTTP 套接字不能证明被中断设备工作已完成清理 | `httpServer.Close()` 仅保证 `device-mcp` 在 3 秒监督窗口内退出；底层设备工作与清理仍由 `device-service` / `internal/engine` 恢复屏障按实情接管 |
| 依赖方已运行中的第三方 MCP 宿主切换与重连 | 按 `AGENTS.md` 第 19 条，外部宿主的重启与重连由使用者处理，不由发布脚本或探针代为操作 |

### 7.3 成本

- **状态与空间复杂度**：有会话模式按未过期旧会话数量 $O(N)$ 在内存中保存 `sdk.ServerSession` 状态、会话表项与读取协程；受限于回环监听、Bearer 鉴权及 `SessionTimeout = 2h` 空闲回收上限，不写磁盘也不增加账本容量。
- **请求处理路径**：`2026-07-28` 请求与携带显式 `MCP-Protocol-Version` 头的既有旧会话请求均**零额外正文缓冲**；仅无版本头（`proto == ""`）或无会话 ID 的旧版 `application/json` `POST` 请求增加一次不超过 `maxRequestBodyBytes = 1 MiB` 的线性扫描，不产生额外设备 I/O、磁盘读写或跨进程往返。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| **反向对照（回归门禁）** | 未改路由前（或移除旧版分流/支持列表后），用真实 `sdk.Client`（`ProtocolVersion: "2025-11-25"` 与 `"2025-06-18"`）不剥离任何 HTTP 头连接 `NewHTTPHandler`，**必须在 `tools/list`/握手阶段失败**；应用实现后二者均成功 |
| **三版本完整闭环与 `DELETE` HTTP 状态验证** | 用 `2026-07-28`（`server/discover` 返回三版本列表，无 `Mcp-Session-Id`）、`2025-11-25` 与 `2025-06-18` 跑通真实 `httptest.Server`；对两旧版经脱敏 HTTP transport 包装器断言：`initialize` 得非空 `Mcp-Session-Id`、后续 `tools/list`/`act`/`status`（含 `X-Mobile-Use-Result-Mode`）携带同一会话 ID 与对应版本头、`Close()` 发 `DELETE` 实际返回 **`204`**、删后复用旧会话 ID 返回 **`404`**，且观测记录不含原始会话 ID 与令牌 |
| **H1 协议混用负向门禁（含无 `_meta` 通知与 `discover`）** | 对已有有效旧会话 ID，分别携带 `MCP-Protocol-Version: 2026-07-28` 发送：① 普通 `tools/call`；② **不带 `_meta` 的 `notifications/cancelled`**（目标为当前在途阻塞 `act`）；③ `server/discover`；④ `GET`/`DELETE`；以及无头带 `_meta.protocolVersion: 2026-07-28` 的通知与调用。**全部返回 `400`，且确认在途 `act` 未被取消、fake 服务未收到 `end`、旧会话仍可继续正常调用** |
| **H2 禁用批处理全矩阵** | 分别发送：① 无会话 ID、无版本头的 `[initialize]`；② 无会话 ID、无版本头的 `[initialize, tools/call]`；③ 有有效旧会话 ID、无版本头的 `[tools/call]`；④ 有有效旧会话 ID、显式 `2025-11-25` 头的 `[tools/call]`；⑤ 无会话 ID（`sid == ""`）、显式 `MCP-Protocol-Version: 2025-11-25` 头的 `[initialize]`；另对照 ⑥ 不存在的 `sid` 配显式 `2025-11-25` 头的 `[tools/call]`。**①–⑤ 全部返回 `400`、⑥ 返回 `404`；全矩阵断言 fake 服务零工具派发、零新增持久会话；①②⑤ 断言无任何会话被创建，③④ 断言既有有效会话依然可用且总会话数未增加** |
| **M3 旧会话间取消隔离** | 两个独立旧会话（如 `2025-11-25` 与 `2025-06-18`）使用**完全相同的 JSON-RPC 请求 ID** 并发发起阻塞 `act`（fake 服务层可控阻塞，绕开单设备工作位干扰）；仅向第一个会话发 `notifications/cancelled`：**仅第一个会话的 handler 取消，且 fake 服务收到一次针对第一个会话的 `end`（`X-Mobile-Use-Operation = P_endA` 且 `P_endA != P_A`、请求体 `reference=P_A` 且 `"allow_borrowed":true`）；第二个会话继续等待直至释放、且不产生任何 `end` 调用** |
| **H3 取消事实保留与客户端行为对照** | ① 标准 `sdk.Client` 取消阻塞 `act`（工作操作编号 `P_work`）立即本地返回 `context.Canceled` 并异步发 `notifications/cancelled`，fake 服务确认仅收到一次 `end`：其 `X-Mobile-Use-Operation = P_end`（`P_end != P_work`）、请求体含 `reference=P_work` 与 `"allow_borrowed":true`；② 保持原始 HTTP `POST` 流读回 `IsError=true` 时，分别验证“无服务结果→`call_cancelled`”、“`end` 报 `operation_unknown`→保留 `operation_unknown`/`uncertain`”、“已先收到服务 `executed` 结果→保留原结果事实且 `IsError=true`”；③ 只读 `status` 取消不发 `end`；④ `2026-07-28` 断连取消不回归 |
| **协商边界、并发隔离、超时重启与鉴权** | ① `initialize("2025-03-26")` 回 `"2025-11-25"`、`MCP-Protocol-Version: 2025-03-26`/`1999-01-01` 回 `400`、`2027-01-01` 协商至 `2026-07-28`；② `2025-11-25` 缺 `Mcp-Session-Id` 非 `initialize` 回 `400`；③ 超 `1 MiB` 分别验证经 `PeekBody`（无头 `POST`）、现代路径（`2026-07-28`）与已有旧会话显式版本头路径（`Mcp-Session-Id != ""` + `2025-11-25`）**均回 `413`**；旧版 `GET`/`POST`/`DELETE` 错令牌 `401`/非法 `Origin` `403`、裸 `tools/list` 保持 `200`；④ `50ms` `SessionTimeout` 超时回 `404`（不发 `end`）且重连可用，重建 handler 回 `404`；⑤ `2026-07-28` 与 `2025-*` 并发交错 |
| **M2 `device-mcp` 停机两态用例** | 在 `cmd/device-mcp/lifecycle_test.go` 分别测试：① 存在空闲旧会话挂起 `GET /mcp` SSE 流时，关闭保持输入可在 3s 窗口内 `exit=0` 优雅退出；② 旧会话同时挂起 `GET` SSE 与阻塞 `POST` 工具调用时，经 `2s` 停机超时与 `httpServer.Close()` 兜底仍在 3s 窗口内退出（不宣称设备收尾已完成） |
| **M4 清单核验反向检查与 Python 测试** | 验证 `scripts/verify-manifest.ps1` 在缺项、错版本或错序 `mcp.supported_protocols` 时失败；运行 `eval/tests/test_mcp_compat.py`（`pytest`）验证未魔改 `mcp==2.3.0` 完成 `2025-11-25` 全流程与 `DELETE -> 204` |
| **全量集中运行** | 代码和文档收敛后由主代理集中执行一次：`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./android-control/test.ps1 -SkipWeb` |

### 8.2 实机/系统级

按照 `AGENTS.md` 第 19 条默认发布交付范围，由主代理亲自执行并按“传输取消 / 适配器收尾 / 设备结果”三层与“产物 / 磁盘替换 / 独立进程 / 依赖方”四项分别记录：

1. **构建与双清单核验**：从干净已提交实现提交运行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，核验 `0.68.0` / 契约 `51` / `versionCode 71`、`mcp` 字段及工具目录 SHA-256。
2. **手机单 APK 覆盖安装**：确认无活动会话后执行 `adb install -r build/release/control.apk`（保留 App 私有数据、密钥与账本），验证 Shizuku 就绪、`/health` 返回 `0.68.0`/`51` 及手机 `device-mcp` 监听 `127.0.0.1:18882`。
3. **Windows 独立探针替换与双端口独立验证**：核验 `build/mcp-probe.exe` 磁盘 SHA-256 已替换，经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882` 运行新探针 `http-remote` 模式：验证 `server/discover` 运行时返回的三版本列表与清单一致、`2026-07-28` 主会话全量项 `PASS`，且 `2025-11-25`、`2025-06-18` 完整 HTTP 会话（非空会话 ID、匹配头调用、`DELETE -> 204`、删后 `404`）均 `PASS`。
4. **最小实机闭环（未魔改 Python 客户端与三层取消核验）**：
   - 使用**未魔改的 Python `mcp==2.3.0`** 直连 `http://127.0.0.1:18883/mcp`：确认 `initialize` 协商 `2025-11-25` 与非空 `Mcp-Session-Id`，跑通 `status` → `start` → `observe`/`app` → `end` 最小闭环；
   - **三层取消实机闭环**：
     1) 用 `2025-11-25` 客户端 `start` 取得 `O1` 与会话引用 `P_start`，随后发起长超时 `wait_for(reference=O1, timeout_s=30, query="mobile-use-never-match-sentinel")` 并在途触发取消通知（传输层取消送达）；
     2) 因标准客户端本地退休可能直接返回取消异常而不携带 `P_wait`，按漏收恢复契约经同一 MCP 会话或服务端口调用 `status(reference=P_start)` 与 `status({})` 核验：原设备会话已因取消包装以独立操作编号 `P_end != P_wait` 发起的 `end(reference=P_wait, allow_borrowed=true)` **立即撤权为 `ended`** 并报告实际 `cleanup` 状态（适配器收尾与设备事实层，不宣称设备工作已撤回）；
     3) 待清理收敛、独立确认 `can_start=true` 后再起一个新会话证明准入恢复正常（并单独用原始 HTTP `2025-11-25` POST+SSE 保留流路径在途发送同 `Mcp-Session-Id` 的 `notifications/cancelled` 观测取回 `P_wait` 与 `IsError=true`，再用 `status(P_wait)` 验证以 `P_wait` 为目标的动作与收尾投影）；
   - 重启控制 App（或重启 `device-mcp`）后，使用有效新令牌携旧 `Mcp-Session-Id` 验证返回 `404`。
5. **外部宿主重连边界**：依赖方 Agent 宿主（如 RikkaHub、Cursor 等）的配置与重连由用户自行处理，不在独立进程验收中代跑或混报。

### 8.3 记录

写入 `maintenance/verification/mcp-multi-version-protocol-compat.md`，注明实现提交 hash、构建与核验命令、双清单 SHA-256 替换前后对照、单测/pytest 输出、实机环境与三代协议实测结果（含取消三层证据）、未执行项与原因，以及依赖方由用户负责的责任边界。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 问题分诊 | 现行规范限定单版本与无会话模式导致的兼容取舍，按提案流程推进 |
| 协议集合区分 | 服务支持集合：`2026-07-28`、`2025-11-25`、`2025-06-18`；`initialize` 原样协商集合：`2025-11-25`、`2025-06-18`；全入口禁用批处理 |
| 路线选择 | 路线 B：同 `/mcp` 入口先做协议混用（H1）与批处理（H2）前置门禁，再按协议与 `Mcp-Session-Id` 分流至无会话/有会话处理器 |
| 会话超时与停机边界 | 旧会话仅存内存（不入账本、不承载设备权威），默认空闲 `2 小时`回收；停机并发关闭 `server.Sessions()` 并在 2s 超时后 `httpServer.Close()` 兜底 |
| 配套清理、核验与发布范围 | 移除 `eval` 剥头补丁、升级 `scripts/mcp-probe`（含 `DELETE->204`、复用 `404`、支持列表校验）与 `scripts/verify-manifest.ps1`；推进 `0.68.0` / `versionCode 71`（契约 `51`）完成默认发布交付 |

### 9.2 未决

无业务或契约级未决项。实现前仅需主代理按届时 `HEAD` 核对 `release/versions.json` 当前基线提交（当前为 `ce3edc9`）及本文引用的精确行号。

---

## 10. 实施顺序

1. **审阅与确认**：用户交由外部严格审阅者复审本提案并收敛至确认（确认前保持 `状态：提案，未实现。` 且不改实现代码）。
2. **实现 MCP 多版本分流、门禁与停机清理**：更新 `internal/mcp/server.go`、`internal/mcp/http.go`、`cmd/device-mcp/main.go`，补全 `internal/mcp/http_test.go` 与 `cmd/device-mcp/lifecycle_test.go` 全部反向对照、H1/H2/M1/M2/M3 用例并定向验证通过。
3. **清理评测补丁、升级探针与清单核验**（步骤 2 完成后可并行）：更新 `eval/mobile_use_eval/{mcp_client.py,__init__.py}` 与 `eval/tests/test_mcp_compat.py` 并运行 `pytest`；更新 `scripts/mcp-probe/{adapter.go,checks.go,main.go,probe_test.go}` 与 `scripts/{build-release.ps1,verify-manifest.ps1}` 并跑通探针及清单反向测试。
4. **同步版本号与正式文档 + 文档审计**：更新 `release/versions.json` 运行 `./scripts/generate-version.ps1`；同步更新 §6.5 所列全部 `docs/` 与 `README.md`，交独立只读文档审计 subagent 审核至 `clean`。
5. **集中全量测试与实现提交**：由主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1` 与 `./android-control/test.ps1 -SkipWeb`，全部通过后提交实现提交（保留提案文件为未实现状态）。
6. **发布交付与实机验证**：从干净实现提交构建并核验手机 APK 与 Windows `build/mcp-probe.exe`，完成 `adb install -r` 覆盖安装、独立探针双端口验收与未魔改 Python 客户端/三层取消/404 最小实机闭环。
7. **归档**：单独提交将本提案移至 `maintenance/proposals/implemented/`、重写相对链接、补写 §11 实现结果，补充 `maintenance/decisions.md` 演进记录，并新增 `maintenance/verification/mcp-multi-version-protocol-compat.md` 与按实测结论更新 `maintenance/status.md`。

---

## 11. 实现结果

实现提交：`591e4fd73813283d7c1d456aeccec3b33be303e0`（`591e4fd`，2026-12-16）。
实现与验证记录：[mcp-multi-version-protocol-compat.md](../../verification/mcp-multi-version-protocol-compat.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 服务端支持三版本与 `initialize` 两旧版原样协商 | `internal/mcp/server.go`：`protocolVersion`、`supportedProtocolVersions`、`NewServer` 传入 `slices.Clone(supportedProtocolVersions)` |
| 同入口门禁、分流、`PeekBody` 与 1 MiB 上限 | `internal/mcp/http.go`：`HTTPConfig.SessionTimeout`、`maxRequestBodyBytes`、`defaultLegacySessionTimeout`、`NewHTTPHandler`、`routeMCPRequest`、`peekJSONBody`、`isBatchBody`、`isInitializeBody`；两处理器均显式配置 1 MiB |
| 旧版内存会话生命周期与 2 小时空闲回收 | `internal/mcp/http.go` 的 stateful `sdk.NewStreamableHTTPHandler`（`SessionTimeout` 默认 2h）；`GET`/`DELETE`/`Mcp-Session-Id` 由同一 SDK 会话路径承载，重启 404 |
| 停机并发关闭与 2 秒兜底 | `cmd/device-mcp/main.go`：`serveHTTP` 注册 `RegisterOnShutdown`、`closeMCPSessions` 并发关闭 `server.Sessions()`，`Shutdown` 返回错误后 `httpServer.Close()` |
| 取消分层、同会话隔离与独立 `P_end` | 保留 `internal/mcp/server.go` 取消包装（`adapter.cancelled` 使用 `EndWithOptions` 独立操作编号，`EndRequest.Reference=P_work`、`AllowBorrowed=true`）；由新旧会话统一路径复用；`internal/mcp/http_test.go` M3/H3 覆盖 |
| 三版本闭环、H1/H2、协商/超时/鉴权/1 MiB/停机测试 | `internal/mcp/http_test.go`（`TestLegacyProtocolsReverseControlNarrowServer`、`TestHTTPProtocolVersionsFullLoop`、`TestHTTPLegacyGetSSEAndDelete`、`TestHTTPProtocolMixGates`、`TestHTTPBatchRequestsRejected`、`TestHTTPLegacyCancellationIsolation`、`TestHTTPLegacyCancellationFacts`、`TestHTTPNegotiationBoundsAuthAndBodyLimit`、`TestHTTPLegacySessionTimeoutRebuildAndConcurrency` 等）；`cmd/device-mcp/lifecycle_test.go`（`TestDeviceMCPHTTPShutdownIdleLegacySSEExitsGracefully`、`TestDeviceMCPHTTPShutdownBlockedLegacyPostForcedExit`） |
| 评测客户端移除剥头补丁与未魔改客户端测试 | `eval/mobile_use_eval/mcp_client.py`、`__init__.py` 移除 `strip_compat_proto_header`/`_async_strip_compat_proto_header`/`SUPPORTED_MCP_PROTOCOL_VERSION` 与请求钩子；`eval/tests/test_mcp_compat.py` 以有状态桩验证 `mcp==2.3.0` 的 `initialize`、`Mcp-Session-Id`、版本头、工具调用与 `DELETE -> 204` |
| 探针三版本发现与两旧版完整 HTTP 校验 | `scripts/mcp-probe/adapter.go`：`compatibilityHTTPInitialize` 清理会话、`serverDiscoverVersions`/`readDiscoverResponse`、`compatibilityLegacySession`、`probeRedactedTransport`（以 initialize 响应会话 ID 为基准逐请求校验会话/版本/结果模式头）、`validateLegacyObservationSlice`；`checks.go`：`compatibilityDiscoverCheck`、`compatibilityLegacyChecks` 与失败输出脱敏；`main.go` 接线；`probe_test.go` 覆盖真实适配器、失败脱敏、头漂移负向与 discover 响应解析 |
| 清单核验与版本推进 | `scripts/build-release.ps1` 写入 `mcp.sdk`/`protocol`/有序 `supported_protocols`；`scripts/verify-manifest.ps1` 强制校验字段、字符串类型、数组与顺序；`release/versions.json` 推进至 `0.68.0`/契约 `51`/`android_version_code` `71`/`source_commit=ce3edc9` 并生成 4 个版本文件 |
| 正式文档与 README | 同步 `docs/{mcp.md,integration.md,benchmark.md,architecture.md,release.md,runbook.md,interface.md,control-protocol.md}`、`README.md`；独立文档审计（deepseek-official）3 项修正后 `CLEAN` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 尾随 JSON 的 `initialize` 响应状态 | 提案 §5.1 预期交无会话通道后由 SDK 回 `400`；实测 `go-sdk v1.8.0` 内部 JSON 解码会忽略尾随载荷并返回 `200` 或 `400`。入口仍按标准整文档解码识别，不将此类载荷送入有会话路径，测试断言无 `Mcp-Session-Id`、零状态会话创建；未为追求 400 改动 SDK 行为 |
| 探针观测与失败输出加固 | 实现审查后加强了提案要求：以 `initialize` 响应头捕获期望会话 ID，逐阶段校验 initialized/ListTools/CallTool/DELETE 的会话 ID、版本头与结果模式头；失败分支不再输出服务端返回的版本字段，并补脱敏与头漂移负向测试。均为收紧验证与日志边界，不改变工具/结果契约 |
| 实机 `P_end != P_work` 的观察边界 | 实机 MCP 结果不暴露适配器为取消自动 `end` 分配的 `P_end` 编号；`P_end != P_work` 由 Go HTTP 测试抓取 fake 服务请求头断言，实机验证以取消后会话立即 `ended`、`status(P_wait)` 的 `control_revoked` 投影与 cleanup 收敛作为设备层证据，不把未直接观测的 `P_end` 写成实机断言 |
| 实机验证中的清理状态与重启瞬时准入 | 最小闭环结束与取消后 cleanup 均按实际投影记录（`pending -> complete`）；重启控制 App 后旧会话复用返回 `404`，重启瞬间 `/api/status` 的 `can_start` 尚未就绪，等待 App 同步后为 `true` |
| `android-control` 前端用例 | 按提案 §8.1 运行 `android-control/test.ps1 -SkipWeb`，JVM 24 项通过；未运行 TypeScript/Vitest（本次未改控制端前端或 Java 业务代码，仅版本生成文件变化） |
| 外部 Agent 宿主切换与重连 | 按 AGENTS.md 第 19 条由使用者处理，未代跑或混报 |

---

## 附：本提案不改变的事项

- `internal/engine` 的唯一执行权威、会话租约、`O`/`P` 单向消费、工作位锁模型、STOP 与恢复屏障。
- `/api/*` 与 `/v1/control/sync` 契约字段、严格 JSON 解码器、`contract_version`（保持 `51`）与私有恢复账本 v5 结构。
- 14 个 MCP 工具的名称、注册顺序、入参 Schema、`serverInstructions`、`result v4` / `tree v5` / `inspect v3` / `shell v2` / `structuredContent` 投影、工具目录 SHA-256 指纹与 `X-Mobile-Use-Result-Mode` 规则。
- `device-mcp` 监听端口（`127.0.0.1:18882/mcp`）、认证方式（Bearer + Origin allowlist）与日志白名单纪律。
- `android-control` 业务代码及 `third_party/` 固定制品。
