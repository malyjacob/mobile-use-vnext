# 提案：将 MCP 发现说明重写为面向调用方的精简英文指南

状态：已实现（实现提交 `e31dd42`，`2026-12-03`；用户明确跳过独立提案审阅）。
实现与验证记录：[mcp-discovery-caller-guide-slimming.md](../../verification/mcp-discovery-caller-guide-slimming.md)。
基线提交：`03add4f68b0468a04a7380b06d9403aef14ee95f`（分支 `master`，`2026-12-03`）。
适用范围：`internal/mcp` 发布的 `ServerInstructions`、13 个工具 `description` 及 `inputSchema` 字段 `description`、相关单测与探针校验、受影响正式文档及发布交付。
影响范围：`internal/mcp/{schema.go,schema_test.go,catalog_test.go,server_test.go,result_parity_test.go}`、`scripts/mcp-probe/probe_test.go`、`docs/{mcp.md,integration.md}`、`release/versions.json`（及 `scripts/generate-version.ps1` 生成常量，按实际发布范围决定）。
契约（`/api/*` 字段与 `contract_version`）：不改变（`/api/*` 请求/响应字段、`contract_version=37`、运行期 `result v4`/`tree v5`/`inspect v3`/`diagnostic v1`/`StructuredContent`、13 工具名与入参 Schema 校验结构、4 项 `readOnlyHint` 均保持不变；仅变更 `ServerInstructions` 与工具描述文案及工具目录 SHA-256 指纹）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/mcp/schema.go`、`internal/mcp/schema_test.go`、`internal/mcp/catalog_test.go`、`internal/mcp/server_test.go`、`internal/mcp/result_parity_test.go`、`scripts/mcp-probe/probe_test.go`）。

---

## 0. 摘要

当前 MCP 发现面（`ServerInstructions` + `tools/list`）累计 `28,419 B`，其中充斥着面向实现方/解析器的编解码规约（如 `tree v5` 角色逆推算法、`compact` 内部剪枝策略、各结果行拼装模板）以及调用方从返回字段名即可直接推断的字段列表说明。同时，部分 MCP 宿主可能不向模型注入或会截断 `ServerInstructions`。

本提案按已确认的**路线 A（薄全局英文速查 + 工具自包含关键防呆）**：在保持全部 JSON Schema 校验结构、13 个工具目录和运行期输出零改动的前提下，将 `ServerInstructions` 与全部工具/参数描述重写为**以调用方视角为准的精简英文实用指南**，删除内部实现细节、HTTP 状态码泄漏及自明返回字段枚举，预计将总发现体积压减约 46%（`28,419 B -> ~15,300 B`），其中 `ServerInstructions` 从 `10,172 B` 压减至 `1,866 B`。用户已明确跳过提案草案的独立 subagent 审阅环节。

## 1. 问题

### 1.1 现象与代价

1. **发现面偏向实现规约而非调用指南**：实测 `TestDiscoveryByteBudget`（基线 `03add4f`）显示当前总发现体积 `28,419 B`（`ServerInstructions=10,172 B`，`tools/list=18,247 B`；描述 `10,521 B`，Schema `6,642 B`）。其中 `treeTextGuide`（`8,085 B`）用约八成全局篇幅讲述解析器恢复角色、动作源序插回、`complete` 与 `set` 三态序列化差异、`compact` 剪枝/扁平化规则与 `json v1` 转义；`act`（描述 `3,801 B`）与 `app`（描述 `2,384 B`）亦包含大量内部算法（如 `3×3 网格`、`最深命中集合`、`50%/25%/75%` 避让、冗余顶层成员忽略承诺、5 分钟关闭资格）。
2. **对自明返回字段过度解释、甚至存在误导与实现泄漏**：说明中反复预先罗列 `obs`、`image`、`session`、`wait`、`cleanup`、`notify`、`app_items`/`app_tasks`、`kill` 10 项返回字段及 `error.details` 键列表；`act` 中将预认领拒绝称为 `422`，而 MCP 调用方只看到 `outcome=not_executed` 与 `error <code>`；`act.operation.container` 字段描述写着 `"目标容器的角色为 role=scroll"`，与工具正文“可传非滚动节点由服务端自动寻找兼容滚动容器”冲突。
3. **宿主对 `ServerInstructions` 支持不一**：既有个别宿主分开保存或忽略全局指令的记录，也有完全依赖 `tools/list` 的客户端；不能将所有跨工具/树记号规则仅放在 `ServerInstructions` 而让单工具裸奔。

### 1.2 证据链

1. **字节与组成实测**（基线 `03add4f` 运行 `TestDiscoveryByteBudget` 与源码解析）：
   - [schema.go:28-113](../../../internal/mcp/schema.go#L28-L113)：`treeTextGuide` 为 `8,085 B`，含 `result v4` 外壳（`509 B`）、`obs` 推导细则（`1,648 B`）、其余块格式（`1,007 B`）、`tree v5` 与角色/动作/三态编解码规则（`2,675 B`）、`compact` 剪枝与历史 `chain` 兼容（`997 B`）、`inspect v3` 及 3 段完整多行示例（`1,049 B`）。
   - [schema.go:119-129](../../../internal/mcp/schema.go#L119-L129)：`callerGuidance` 为 `2,085 B`。
   - [schema.go:146-656](../../../internal/mcp/schema.go#L146-L656)：13 工具 `description` 合计 `10,521 B`（`act` `3,801 B`、`app` `2,384 B`、`shell` `809 B`、`wait_for` `599 B`、`inspect` `447 B`、`diagnose` `444 B`、`status` `350 B`、`start` `343 B`、`keepalive` `332 B`、`snap` `298 B`、`observe` `287 B`、`notify` `215 B`、`end` `212 B`）；`inputSchema` 内含 26 条属性 `description`（共 `1,069 B`）。
2. **`act` 误导描述与预认领不变式**：
   - [schema.go:351](../../../internal/mcp/schema.go#L351)：`container` 描述写 `"目标容器的角色为 role=scroll。"`，而 `:294` 写 `"非滚动节点自动向上找最近滚动祖先"`。
   - [act.go:338-480](../../../internal/engine/act.go#L338-L480)：`staticActCheckLocked`、`staticActContentCheck` 与 `staticActContentCheckWithTap` 的全部静态拒绝均发生在 `claim` 之前，返回 `outcome=not_executed` 且不消费 `O`（含 `text_target_uncertain` 等）。
3. **宿主剥离风险证据**：
   - [mcp-tool-descriptions-governance.md:38-39](mcp-tool-descriptions-governance.md#L38-L39) 记录宿主将全局说明与工具 JSON 分开存储；[mcp-tool-call-guidance.md:5-10](../../verification/mcp-tool-call-guidance.md#L5-L10) 验证在剥离全局说明后模型在等待与文本恢复上出现误用。
4. **门禁与探针约束**：
   - [schema_slimming_test.go:13-61](../../../internal/mcp/schema_slimming_test.go#L13-L61)：`TestDiscoverySchemaStructureBaseline` 剥离全部 `"description"` 后冻结纯 Schema 结构摘要 `e0e0cdbbf44c159a31f6b200ee83a98c40b1d101d6d3a40fb5a043baf3265a37`。
   - [schema_test.go:366-390](../../../internal/mcp/schema_test.go#L366-L390) 与 [scripts/mcp-probe/catalog.go:100-108](../../../scripts/mcp-probe/catalog.go#L100-L108)：严禁 `"quality"`、`"effect"`、`"observed"`、`"not_observed"`、`"unstable"`、`"tier"` 等内部结果词或其子串（如 `"effective"` 含 `"effect"`）出现在任意发现文本中。
   - [schema_test.go:24-204,522-687](../../../internal/mcp/schema_test.go#L24-L204)、[catalog_test.go:29-74](../../../internal/mcp/catalog_test.go#L29-L74)、[server_test.go:424-431](../../../internal/mcp/server_test.go#L424-L431)、[result_parity_test.go:652-673](../../../internal/mcp/result_parity_test.go#L652-L673) 与 [scripts/mcp-probe/probe_test.go:2025-2037](../../../scripts/mcp-probe/probe_test.go#L2025-L2037) 绑定了当前中文措辞、预算常数或旧目录指纹。

### 1.3 为什么直觉会出错

1. **不能把跨工具与树规则全删光仅留 `ServerInstructions`**：若宿主忽略或截断 `ServerInstructions`，调用方会在无任何树记号与 `O`/`P` 提示的情况下第一次就踩 `base=_72`、`!tap` 或 `observe(wait_ms)` 的坑。
2. **不能只在工具描述里简单“机翻成英文”**：英文化而不删减实现规范与自明输出枚举，只会保留冗余心智负担，无法解决调用方“看不出重点、满屏解析器细节”的问题。
3. **英文重写极易误触隐藏词子串门禁**：英文常见词 `"effective"` / `"ineffective"` / `"side effect"` 包含 `"effect"`，`"observed"` 命中 `"observed"`，`"tier"` / `"unstable"` / `"shifted"` 均在大小写不敏感子串黑名单内；必须用安全替代词并通过门禁检查。

## 2. 目标与非目标

**目标**：
1. **调用方视角英文重构**：将 `ServerInstructions`、13 个工具 `description` 及 `inputSchema` 字段 `description` 全部改写为简洁、实用的英文调用指南，剔除编码/解析器规约、服务端内部规划算法、HTTP 状态码泄漏与自明返回字段说明；修正 `act.operation.container` 的误导描述。
2. **按路线 A 分层防呆**：`ServerInstructions` 保留极简跨工具速查（`< 2,200 B`）；每个工具描述保留自身正确使用、防踩坑与失败恢复边界，并在 `start`/`act` 保留最小读树/引用线索以兼容忽略 `ServerInstructions` 的宿主。
3. **显著压缩发现体积**：保持纯 JSON Schema 结构摘要（`TestDiscoverySchemaStructureBaseline`）与 `ReadOnlyHint` 完全不变，将 `tools/list` 压减至 `<= 15,000 B`（原 `18,247 B`）、发现总体积压减至 `< 17,500 B`（原 `28,419 B`）。
4. **门禁、文档与发布同步**：刷新目录指纹、单测断言、`docs/mcp.md` 与 `docs/integration.md`（经独立只读文档审计），并按默认发布规范完成单 APK、Windows 探针及实机烟测交付（用户可在确认阶段调整交付范围）。

**非目标**：
- 不修改任何运行期返回格式（`result v4`、`tree v5`、`inspect v3`、`diagnostic v1`、`StructuredContent`、`ImageContent` 或 `Error.Message`）；
- 不修改 `/api/*`、`/v1/control/*`、`contract_version`（维持 `37`）、13 个工具名称、参数结构校验规则或 4 项 `readOnlyHint`；
- 不修改 `internal/engine`、`internal/protocol`、`internal/observation`、`internal/treetext`、`cmd/device-service` 或 Java 控制 App 逻辑。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| :--- | :--- | :--- | :--- |
| R1 保持现状 | 保留当前中文发现说明与编解码图例。 | 零代码变动。 | 调用方继续消耗 ~28 KB 上下文读取实现方规约与冗余说明。 |
| R2 严格单点归属（不重叠） | 跨工具规则与树符号只放 `ServerInstructions`，工具描述不重复任何全局线索。 | 字节最极限。 | 不注入或截断 `ServerInstructions` 的宿主会导致调用方首轮误判 `base=_72`、`!tap` 或 `O`/`P`。 |
| **R3 路线 A：薄全局英文速查 + 工具自包含防呆（选定）** | `ServerInstructions` 缩为 ~1.9 KB 英文调用速查；13 工具描述以实用英文保留自身边界并在 `start`/`act` 附 1 句核心线索；删除全部解析器与自明输出说明。 | `start`/`act` 与全局有 ~150 B 轻量重叠；需同步更新绑定旧中文文案的单测与目录指纹。 | 若未来新增不读 `ServerInstructions` 的宿主且先调用非 `start`/`act` 工具（如 `observe`），仍可从 `observe` 自身 `reference` 提示与返回值理解用法。 |

## 4. 判据

### 4.1 发现预算与结构守卫

1. **结构零改变**：[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go#L13-L40) 的 `TestDiscoverySchemaStructureBaseline` 保持原哈希 `e0e0cdbbf44c159a31f6b200ee83a98c40b1d101d6d3a40fb5a043baf3265a37` 不变；13 工具名称、顺序、`ReadOnlyHint`（`status`/`inspect`/`diagnose`/`snap`）及 `OutputSchema == nil` 不变。
2. **字节预算**（[schema_test.go](../../../internal/mcp/schema_test.go#L24-L25)，按 Go SDK 实际 `json.Marshal` 后的 UTF-8 字节计量）：
   - `toolsListByteBudget`: **`15000`**（自 `20500` 收紧，实测预计约 `13,400–13,700 B`）；
   - `baselineDiscoveryBytes`: **`17500`**（自 `31000` 收紧，实测预计约 `15,300–15,600 B`，较基线 `28,419 B` 降幅约 45%）。
3. **禁止词门禁**：全部发现文本（`ServerInstructions` + 13 工具 `description` + 全部 Schema `description`）不得包含 [schema_test.go#L372-L384](../../../internal/mcp/schema_test.go#L372-L384) 与 [scripts/mcp-probe/catalog.go#L102](../../../scripts/mcp-probe/catalog.go#L102) 禁止的内部词及其大小写不敏感子串（含 `quality`、`effect`、`observed`、`not_observed`、`unstable`、`tier`、`default_center`、`carrier_node`、`center_span`、`shifted` 等），也不得泄漏内部实现词（如 `chroot` 之外的 `3×3`、`50%/25%/75%`、`ImageContent`、`result v3`、`actionable_until`）。

### 4.2 候选英文发现文本（完整基线稿）

#### 1) `ServerInstructions()`（约 `1,866 B`，替换 `treeTextGuide` + `callerGuidance`）

```text
Workflow: Call start({}) to open a 5-min session (or reuse an active one; call status({}) only if state is unclear; never call start when can_start=false). Device work extends the lease to >=2 min; read-only calls (status, inspect, diagnose, snap, app find/list) do not. Call end when finished.

References:
- O... (from the obs line) identifies a UI snapshot (~60s input window). Pass a ready O to act or mutating app kinds; pass any retained O to inspect.
- P... identifies an operation (op=... or session.origin). Pass an active session O or P to observe, snap, wait_for, keepalive, shell, end, app(list), or status/diagnose.

Reading trees and obs cues:
- Nodes: n<ref> is the target ref. root/scroll show bounds l,t,r,b; others show center x,y; @ matches nearest ancestor geometry; - is unknown.
- Actions: button/input/scroll imply tap/text/swipe; !tap/!text/!swipe means that capability is missing and cannot be forced.
- Deltas: each delta applies independently to the full tree named by base (never stack deltas). base=_72 is display shorthand only—pass a full O... in requests. Call observe(full=true) if a base tree is missing.
- Cues: hint=snap -> call snap with that O (read-only screenshot check, does not consume O). hint=wait_for -> wait with wait_for. change=matched_base -> screen changed to match a prior baseline (not a no-op).

Recovery:
- Follow recovery entry=... ref=... with the exact ID given (replace literal O or P with your current O or active session P).
- not_executed means nothing was dispatched (pre-claim act rejections keep O valid). uncertain usually calls for status(P), except when act(text) returns partial or uncertain with recovery entry=observe: use any new O returned, or call observe with the active session P to check the field—do not blindly resend or end/restart. On device_busy, check blocking_operation_id first.
```

#### 2) 13 个工具 `description`（合计约 `5,727 B`）

- **`start`**：
  `Start a session with {}. Returns the initial UI tree, screen size, and observation ID O... (in obs) for act/app calls. Replaying the same request does not reset the 5-min lease. Subsequent delta trees apply independently to the full tree named by base.`
- **`status`**：
  `Read-only check (no device I/O, no lease renewal, does not consume O). Pass {} to check start readiness (can_start), O... to check snapshot usability, or P... to check operation progress, result summary, or cleanup.`
- **`observe`**：
  `Capture a fresh UI observation O... for the active session (reference accepts active O or P). Use full=true if a delta base is missing. wait_ms only delays this single capture; use wait_for to wait for UI content or stability.`
- **`snap`**：
  `Take a read-only screenshot (use when obs shows hint=snap). Pass an active session O or P. Does not read the UI tree, consume O, publish a new O, or renew the lease. Replaying P or calling status(P) omits the image.`
- **`wait_for`**：
  `Wait for the UI tree of an active session (O/P) to match a condition or settle. timeout is 1-40s (min 2s if stable=true; final verification may add up to ~35s). query (appears) or absent_query (disappears) matches text case-insensitively and triggers if either holds; stable=true requires 3 consecutive content-steady frames (combined with queries when both are given). Succeeds whenever a new O is published, including trigger=timeout.`
- **`act`**：
  ```text
  Execute one UI action on the current ready O (reference). Pre-claim rejections do not consume O; once claimed, O is consumed.
  Tree cues: button/input/scroll imply tap/text/swipe; !action means missing capability; @ inherits parent geometry; change=matched_base means the screen changed back to a prior baseline.
  Operation branches (pass only fields for operation.type):
  - tap / long_press: target ({ref} or {x,y}). For {ref}, bubble=true (default) tries a nearby clickable ancestor/overlay when the target lacks the action; bubble=false hits only the target. Omit bubble for {x,y} (overlapping targets fail with ambiguous_point).
  - text: target + text (auto-focuses; no prior tap needed, works without tap capability). Defaults to auto_submit=true, submit_ref="enter_key" (writes full text and submits once—do not send a separate ENTER). Set auto_submit=false for drafts/multi-line/clearing; set submit_ref="n<ref>" to tap a submit button (no ENTER fallback if that tap fails).
  - scroll: container + direction (optional amount; no duration_ms). Non-scroll or nested container.ref auto-resolves to a compatible scrollable container (axis_mismatch if none). Tree swipe only indicates capability; use scroll for controlled scrolling.
  - swipe: from/to (optional duration_ms). key: allowed key enum (HOME/APP_SWITCH require primary mode).
  Recovery:
  - Pre-claim rejections (outcome=not_executed: invalid_target, unsupported_node_action, ambiguous_point, no_safe_point, no_safe_trajectory, text_target_uncertain): O stays valid—retry with the same O using the first executable=true entry in candidates, target_center {x,y} (omit bubble) if given, or inspect(reference=same O, node=ref).
  - target_changed: O was consumed; retry with the newly returned O.
  - text returning partial (text_submit_not_executed) or uncertain: write or focus may have run—use any new O returned, or follow recovery to observe(active session P) and verify the field instead of resending.
  ```
- **`inspect`**：
  `Read-only lookup of a retained historical O (no capture, no lease renewal; often still readable after O expires). Returns full bounds and untruncated text to expand truncated labels or diagnose rejected refs. node and query are mutually exclusive. On content_unavailable call observe; on inspection_too_large narrow via node or query.`
- **`keepalive`**：
  `Reset the active session lease to duration_minutes (1-120, default 2) from now using its O or P. Overwrites the deadline (may shorten it) and does not extend O's 60s input window. Do not retry on session_ended/session_expired; call status on reference_has_no_session.`
- **`end`**：
  `End the session identified by O or P. Revokes control immediately and starts cleanup (often pending at first; follow recovery to poll). Already-dispatched device commands are not guaranteed to be undone.`
- **`app`**：
  ```text
  Discover apps, list tasks, or manage app lifecycle.
  Branch matrix (kind | required (plus kind) | optional | consumes ready O):
  find | - | query | No (no session needed)
  list | reference (active O/P) | scope, app | No
  open | reference, target.app | - | Yes
  claim | reference, target | - | Yes
  handoff | reference, target | restore_foreground | Yes
  close | reference, target | allow_borrowed | Yes
  kill | reference, target | allow_stop_playback | Yes
  Primary-display sessions only allow find/list/open. target takes either task_id or app (open takes app only; claim/handoff require unique app). kill force-stops the whole package (all live tasks of that package device-wide must belong to this session). On refusal with retry_parameter (allow_borrowed or allow_stop_playback), retry with that flag set to true.
  ```
- **`notify`**：
  `Queue a message to the control app (no session or reference needed). Success means saved and queued only—display and read status are not reported; do not resend when pending.`
- **`shell`**：
  `Run a managed Android shell command (non-chroot) for the active session (O/P). Commands are NOT bound to the virtual display: tools like input default to display 0, so pass -d <display_id> (from obs screen=@<id> or app list) and verify UI changes via observe. Non-zero exit codes still count as completed. On uncertain or shell_pending/device_busy, back off briefly and observe.`
- **`diagnose`**：
  `Read-only bounded diagnostics (never alters state or returns trees, logs, inputs, commands, or output). Pass O/P to inspect that record, or {} for the current active session (or recent records when idle). If coverage=record_unavailable, use status instead.`

#### 3) `inputSchema` 字段 `description`（共 26 处，仅改文本不改结构）

- `observe.image`: `Attach a screenshot.`
- `wait_for.reference`: `Active session O or P.`
- `wait_for.query`: `Non-blank text to wait for; must differ from absent_query.`
- `wait_for.absent_query`: `Non-blank text to wait to disappear.`
- `wait_for.full`: `Force a full tree instead of delta.`
- `wait_for.image`: `Attach a screenshot on the final frame.`
- `act.reference`: `Current ready O (not consumed on pre-claim rejections).`
- `act.operation.bubble`: `Ref tap/long_press only: true (default) allows nearby clickable resolution; omit for {x,y}.`
- `act.operation.auto_submit`: `text only: true (default) submits after writing; false writes only.`
- `act.operation.submit_ref`: `text with auto_submit=true only: "enter_key" (default) or "n<ref>".`
- `act.operation.container`: `Target container (non-scroll refs auto-resolve to a compatible scrollable container).`
- `act.operation.direction`: `Viewport scroll direction.`
- `act.operation.amount`: `Scroll distance: step (~15%), half (~30%), page (~60%, default), full (~85%).`
- `act.operation.to`: `End point (must differ from from).`
- `act.operation.duration_ms`: `swipe only: duration in ms (default 300).`
- `act.operation.text`: `Full text to write ("" clears the field).`
- `act.image`: `Attach a post-action screenshot.`
- `app.query`: `Substring filter on app name or package (omit to list all).`
- `app.scope`: `session for session tasks; primary for main-display candidates.`
- `app.app`: `Filter by exact package name.`
- `app.target.task_id`: `Task ID.`
- `app.target.app`: `Exact package name (must be unique for claim/handoff).`
- `app.restore_foreground`: `Best-effort restore previous foreground app.`
- `app.allow_borrowed`: `Allow closing borrowed tasks.`
- `app.allow_stop_playback`: `Allow force-stopping known playback or foreground service.`
- `shell.command`: `Shell command (no NUL bytes).`

## 5. 算法

本变更不涉及运行时算法改动，仅在构建与发现注册阶段由静态数据驱动：

```text
internal/mcp/schema.go:
  ServerInstructions() -> 精简英文 callerGuide
  toolCatalog[0..12]   -> 英文 caller-oriented description + 仅替换字段 description 的原 Schema

校验闭环:
  CatalogSnapshot() / CatalogFingerprint() -> 确定性 SHA-256
  TestDiscoverySchemaStructureBaseline     -> 剥离全部 description 后哈希必须保持原值
  TestDiscoveryByteBudget                  -> tools_list <= 15000 B 且 instructions + tools_list < 17500 B
  TestDiscoveryOmitsObservationInternals   -> 扫描全发现文本零禁止词命中
  mcp-probe                                -> 实机对比 live server/discover + tools/list + manifest 指纹
```

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| :--- | :--- |
| `internal/mcp/schema.go` | 以 §4.2 英文文本重写 `ServerInstructions`（去除 `treeTextGuide` 与 `callerGuidance` 冗余说明）与 13 工具 `description` / `inputSchema` 字段 `description`。 |
| `internal/mcp/schema_test.go` | 收紧 `baselineDiscoveryBytes=17500`、`toolsListByteBudget=15000`；移除绑定旧中文协议示例和编解码规约的用例；更新 `TestServerInstructionsCarryCrossToolRules`、`TestToolDescriptionsAreCallerOriented`、`TestAppDescriptionPublishesBranchMatrix`、`TestActAmountSchemaPublishesFourTiers`、`TestKeepaliveDescriptionKeepsCallerContract`、`TestActDescriptionKeepsCallerRecovery` 为英文关键语义守卫；保留全部禁用词与结构守卫。 |
| `internal/mcp/catalog_test.go` | 更新 `TestCatalogSnapshotCarriesResultV4Discovery` 断言为英文 `ServerInstructions()` 核心线索，保留 retired wording 检查。 |
| `internal/mcp/server_test.go` | 更新 `TestToolCatalog` 中对 `act` 预认领不消费 `O` 描述的英文断言。 |
| `internal/mcp/result_parity_test.go` | 更新 `TestCatalogFingerprintBaseline` 的硬编码 SHA-256 为新目录指纹。 |
| `scripts/mcp-probe/probe_test.go` | 更新 `TestInstructionsCheck` 对 `ServerInstructions()` 关键英文内容的断言。 |

### 6.2 配置与取值

- 新增发现预算门限：`toolsListByteBudget = 15000`、`baselineDiscoveryBytes = 17500`。
- `release/versions.json`：按发布流程保持 `contract_version = 37` 不变；若执行整组手机交付，将 `release_version` 递增为 `"0.48.0"`、`android_version_code` 递增为 `50`，并运行 `scripts/generate-version.ps1` 同步常量。

### 6.3 日志与可观测性

不新增或修改日志事件键；发现体积仍由 `TestDiscoveryByteBudget` 汇总记录，目录身份由 `scripts/toolcatalog` 与发布清单记录。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| :--- | :--- |
| 唯一权威与事实分层 | 无影响；不触及 `internal/engine` 状态机与 `result v4`/`StructuredContent` 投影逻辑。 |
| STOP 与取消、单向消费 | 无影响；仅用更准确面向调用方的英文描述表达 `pre-claim` 不消费与 `end` 撤权边界。 |
| 单一版本源与清单指纹 | 工具描述与 Schema 描述变更必然更新 `CatalogFingerprint()`，必须同步刷新 `result_parity_test.go`、重新构建并核验手机及主机清单。 |
| 日志白名单与消息边界 | 无影响；发现文本不含设备树/用户数据/凭据。 |

### 6.5 契约与文档影响

- `/api/*` 与 `/v1/control/*` 契约及 `contract_version=37` **不改变**。
- 需同步 [docs/mcp.md](../../../docs/mcp.md)（`ServerInstructions` 定位从“完整结果与树编解码图例”更新为“精简英文调用速查”、预算由 `20,500 B / 31,000 B` 更新为 `15,000 B / 17,500 B`、核对 `act.operation.container` 等文案）与 [docs/integration.md](../../../docs/integration.md)（同步发现说明定位；如更新发行号则同步 [docs/release.md](../../../docs/release.md) 中的示例版本号）。
- `docs/` 改动提交前须经独立只读文档审计 subagent 审校至 `AUDIT CLEAN`。

## 7. 预期效果与能力边界

### 7.1 能治什么

- 消除“实现规约味”与自明字段重复解释，使调用方 Agent 每次连接收到的发现上下文从 `28,419 B` 降至约 `15.3 KB`（实测汉字转简洁英文同时进一步降低 Token 占用）。
- 在支持与不支持 `ServerInstructions` 的两类 MCP 宿主下，调用方都能看懂单工具前置、参数分支、树短记号与失败恢复路径，并修复 `act.operation.container` 描述与实际行为的矛盾。

### 7.2 不能治什么

| 现象 | 原因 |
| :--- | :--- |
| 运行期返回正文（`result v4`、`tree v5`、`inspect v3`）自身的字节数与字段 | 本提案按用户限定只改发现面，不动运行期返回文本与 JSON 载荷。 |
| 工具 `name` 或入参 JSON 键名本身的嵌套复杂度（如 `act.operation` 六分支同置一对象） | 本提案锁定 Schema 结构摘要不变以保兼容性，未做工具拆分或删改参数。 |
| 不同 LLM 对全英文描述的长期实际误用率统计 | 本文只提供可复验的发现字节、结构哈希与探针校验，实际模型表现需在实机任务中另行观察。 |

### 7.3 成本

零额外运行时 CPU/I/O/延迟；仅一次性更新单测、文档及重新构建发布清单。

## 8. 验证计划

### 8.1 单元测试

| 用例 / 命令 | 期望 |
| :--- | :--- |
| `GOEXPERIMENT=jsonv2 go test ./internal/mcp ./scripts/mcp-probe -count=1 -v` | 全部通过；`TestDiscoverySchemaStructureBaseline` 保持原结构哈希通过；`TestDiscoveryByteBudget` 输出 `tools_list <= 15000` 且 `total < 17500`；`TestDiscoveryOmitsObservationInternals` 零禁止词命中；`TestCatalogFingerprintBaseline` 匹配新指纹。 |
| 反向对照（临时在测试中给工具描述加 `"quality"` / `"effective"` 或将 `toolsListByteBudget` 超出门槛） | `containsHiddenResultTerm` / `TestDiscoveryOmitsObservationInternals` 或 `TestDiscoveryByteBudget` 必红，去掉后转绿。 |
| `GOEXPERIMENT=jsonv2 go run ./scripts/toolcatalog` | 13 项工具，输出新指纹与 `TestCatalogFingerprintBaseline` 一致。 |
| `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` | 由主代理亲测全量回归，确认全绿。 |
| `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 交叉编译通过。 |

### 8.2 实机/系统级

默认按三项发布交付执行（用户可在确认提案时明确调整交付范围）：
1. 在干净提交上执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`scripts/build-host-tools.ps1` 与 `-VerifyOnly`，核验两份清单的 `tool_catalog.sha256` 一致并替换 `build/mcp-probe.exe`。
2. 手机保留 App 数据执行 `adb install -r build/release/control.apk`。
3. 通过 `adb forward` 转发手机服务端口与 HTTP MCP 端口，使用新版 `build/mcp-probe.exe` 独立验证手机 HTTP MCP（13 工具、`ReadOnlyHint`、英文 `ServerInstructions` 逐字节匹配、新目录指纹、以及 `start`/`observe`/`act`/`end` 最小实机闭环）。依赖宿主重连由用户处理。

### 8.3 记录

实现提交后按流程归档至 `maintenance/proposals/implemented/mcp-discovery-caller-guide-slimming.md`，并新建 `maintenance/verification/mcp-discovery-caller-guide-slimming.md` 区分记录磁盘替换、独立探针实机结果与单测数据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| :--- | :--- |
| 范围 | 仅调整发现面（`ServerInstructions` + 13 工具描述 + Schema 字段描述），不动运行期返回、Schema 结构与 `/api/*`。 |
| 路线 | 路线 A（薄 `ServerInstructions` + 工具自包含关键防呆 + `start`/`act` 保留最小读树/引用线索）。 |
| 语言 | 统一改为简洁实用的英文。 |
| 提案审查 | 用户已明确要求跳过本提案的独立审查环节。 |

### 9.2 未决

- 实施确认前由用户确认：**是否按默认范围完成整组发布交付（递增版本号 + 重建签名 APK 覆盖安装 + 替换 `mcp-probe.exe` + 实机闭环），或调整为仅改源码与主机校验/暂不重发 APK**。

## 10. 实施顺序

1. 获得用户对本提案（含 §9.2 发布交付范围）的确认。
2. 修改 `internal/mcp/schema.go` 并更新 `internal/mcp/{schema_test.go,catalog_test.go,server_test.go,result_parity_test.go}` 与 `scripts/mcp-probe/probe_test.go`，运行 `internal/mcp` 与 `scripts/mcp-probe` 验证字节预算、结构不变、禁止词与新指纹。
3. 同步更新 `docs/mcp.md`、`docs/integration.md`（及若发版的 `release/versions.json` / `scripts/generate-version.ps1` / `docs/release.md`），提交由独立只读文档审计 subagent 审校至 `AUDIT CLEAN`。
4. 主代理执行全量回归（`scripts/test-nonengine.ps1`、必要时 `scripts/test-engine.ps1`）与 `linux/arm64` 交叉构建，提交实现代码与文档（提交信息注明用户明确跳过提案审阅）。
5. 按确认的交付范围完成构建、清单核验、手机覆盖安装、新探针实机验证。
6. 单独提交提案归档（移动到 `implemented/` 并补写 §11）与 `maintenance/verification/mcp-discovery-caller-guide-slimming.md`。

## 11. 实现结果（归档时补写）

实现提交：`<hash>`。实现与验证记录：`../../verification/mcp-discovery-caller-guide-slimming.md`。

### 11.1 已落地

| 提案条目 | 落点 |
| :--- | :--- |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| :--- | :--- |

---

## 附：本提案不改变的事项

- `/api/*` 与 `/v1/control/*` 所有接口路径、请求解码、响应字段、错误码与 `contract_version=37`。
- 运行期 MCP 投影行为：`result v4`、`tree v5`、`inspect v3`、`diagnostic v1`、`StructuredContent`、`ImageContent`、`ResultMode`（`text`/`both`/`structured`）与 `isError` / 取消策略。
- 13 个工具名称、注册顺序、4 项 `readOnlyHint=true` 注解及纯 JSON Schema 结构（`TestDiscoverySchemaStructureBaseline` 哈希）。
- `internal/engine`、`internal/protocol`、`internal/observation`、`internal/treetext`、`cmd/device-service` 与 Java 控制 App 逻辑。


---

## 11. 实现结果

实现提交：`e31dd424b2d631b0d3fcc8617c02992e23ede18f`（`e31dd42`）。实现与验证记录：[mcp-discovery-caller-guide-slimming.md](../../verification/mcp-discovery-caller-guide-slimming.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 精简英文 `callerGuide` 替换 `treeTextGuide` / `callerGuidance`（1,866 B UTF-8） | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（`callerGuide`、`ServerInstructions`） |
| 13 个工具与 26 条入参属性重写为面向调用方的英文自包含说明，含 `start`/`act` 最小 `O`/`P`/树读法线索 | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（`toolCatalog`、`inputSchema`） |
| 修正 `act.operation.container` 描述以对齐服务端自动解析兼容滚动容器 | [internal/mcp/schema.go](../../../internal/mcp/schema.go) |
| 收紧发现字节预算门禁（`tools/list <= 15,000 B`、`total < 17,500 B`），实测 `13,451 B` / `15,317 B`，保持纯 Schema 结构基线与隐藏词门禁 | [internal/mcp/schema_test.go](../../../internal/mcp/schema_test.go)、[internal/mcp/schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go) |
| 同步目录与探针校验及新目录指纹 `0d15c894a903745b49dc1b6f59ee2c38e94e86f9cffdca7ad390282fdd25da92` | [internal/mcp/catalog_test.go](../../../internal/mcp/catalog_test.go)、[internal/mcp/server_test.go](../../../internal/mcp/server_test.go)、[internal/mcp/result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[scripts/mcp-probe/probe_test.go](../../../scripts/mcp-probe/probe_test.go) |
| 版本源更新（`0.48.0` / 契约 `37` / `versionCode 50`）与常量生成、7 份 `docs/` + `README.md` 同步 | [release/versions.json](../../../release/versions.json)、[docs/mcp.md](../../../docs/mcp.md)、[docs/integration.md](../../../docs/integration.md)、[docs/architecture.md](../../../docs/architecture.md)、[docs/release.md](../../../docs/release.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[docs/interface.md](../../../docs/interface.md)、[docs/runbook.md](../../../docs/runbook.md)、[README.md](../../../README.md) |
| 发布构建、双清单核验、主机 `build/mcp-probe.exe` 替换、红米 `17efb04a` 同签名覆盖安装与手机 HTTP MCP 实机探针闭环 | `e31dd42` 构建产物、[mcp-discovery-caller-guide-slimming.md](../../verification/mcp-discovery-caller-guide-slimming.md) |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 独立提案审阅环节 | 按用户指示明确跳过。 |
| 正式文档同步额外涵盖 `architecture.md` 等 7 份文件 | 除提案预列的 `docs/mcp.md`、`docs/integration.md`、`docs/release.md` 外，`docs/architecture.md`（发现角色边界 + 审计发现的清单脚本口径漂移）、`docs/control-protocol.md`、`docs/interface.md`、`docs/runbook.md` 与 `README.md` 含 `0.47.0`/`49` 或 instructions 说明同步，一并更新并经独立只读审计复检 `AUDIT CLEAN`。 |
| 删除 `TestDiscoveryTreeExamplesDecodeAndApply` 与 `internal/mcp/schema_test.go` 未用 `observation` 导入 | 路线 A 将完整 `tree v5`/`inspect v3` 示例块从 `ServerInstructions` 迁出至正式文档，不再在发现文本内嵌多行树样例，保留其他编解码包对格式的单测覆盖。 |
| `-suite app-lifecycle` 与 `-result-mode text|structured` 独立实机复跑 | 本次发现改版不改变运行期 `result v4`/`app` 执行语义，`http-remote` 实机已覆盖 `app_find`/`app_list`/`app_admission` 与 `both` 全流程，变更类与双单向结果模式仍由 Go/probe 单测全覆盖；依赖方宿主重连及测试后密钥轮换由用户处理。 |
