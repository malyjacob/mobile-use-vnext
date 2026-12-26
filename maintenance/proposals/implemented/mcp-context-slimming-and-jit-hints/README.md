# 提案：削减 MCP 发现与 Skill 上下文体积，并以运行时按需提示承接低频处理规则

状态：已实现（实现提交 `1712dceaad9cb51d131d96423b9e2913a36e8c91`，2026-12-26）。  
[实现与验证记录](../../../verification/mcp-context-slimming-and-jit-hints.md)。
基线提交：`1e784bef890f452d548a60c4df1524c5ec94bbd2`（分支 `master`，`2026-12-26`）。
适用范围：手机 HTTP MCP 的 `server/discover`、兼容 `initialize`、`tools/list`、`result v4` 文本投影（`text`/`both` 模式），设备引擎低频拒绝与阶段错误的受控 `error.message`，可选英文 Skill [skills/mobile-use/SKILL.md](../../../../skills/mobile-use/SKILL.md)，Windows 独立探针及 `eval` 离线发现投影测试。
影响范围：`internal/mcp`（`schema.go`、`result_text.go` 及目录/结构/投影/Skill/服务器/截图测试）、`internal/engine`（低频错误文案构造点与单测）、`scripts/mcp-probe`（`catalog.go`、`checks.go`、`result_v4.go` 及目录/结果单测）、`skills/mobile-use/SKILL.md`、`eval/tests/test_discovery_projection.py`、§6.5 所列 `docs/`、`release/versions.json` 及版本生成文件。
契约（`/api/*` 字段与 `contract_version`）：不改变 `/api/*` 请求/响应字段结构与共同 `contract_version`（维持 `72`）。MCP 发现正文、`act` 输入 Schema 结构（7 分支与单层 `{ref,x,y}`）、14 工具目录指纹、`result v4` 衍生 `note` 行文法与部分既有引擎 `error.message` 受控短句变化。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/mcp/schema.go`、`internal/mcp/result_text.go`、`internal/mcp/schema_slimming_test.go`、`internal/engine/{end,read_queue,snap,snap_strict,snap_region,act,act_target_shared,capture,gesture,tap_scope,scroll,inspect,text_submit,text_partial,retirement,app_close,app_kill}.go`、`scripts/mcp-probe/{catalog,checks,result_v4}.go`、`eval/tests/test_discovery_projection.py`、`skills/mobile-use/SKILL.md`、`release/versions.json`）。

---

## 0. 摘要

当前 MCP 发现负载（`Instructions` + 14 工具 `tools/list`）达 `60,718 B`，叠加可选 `SKILL.md`（`21,745 B`）合计 `82,463 B`，其中 76% 是自然语言散文，且大量低频异常处置与重复校验说明每轮常驻上下文。本提案在守住移动端“做一步看一步”高效单步体验、14 个工具边界与既有 `/api/*` 契约的前提下，从四层协同减负：压缩 Schema 叶子散文（杠杆 1）、将低频错误与非错信号处置下沉为引擎受控 `error.message` 与 `result v4` 确定性衍生 `note` 行（杠杆 2B）、对 `act` 做无损局部结构微整（合并同构 `tap`/`long_press` 分支并拍平 `{ref,x,y}` 二层嵌套 `anyOf`，杠杆 3），并将 `SKILL.md` 同步精简为单文件反例速查卡（杠杆 4 / S1）。实测提案附件将 MCP 发现总计压至约 `30,105 B`（Go SDK 口径，降 `50.4%`）、`SKILL.md` 压至 `4,808 B`（降 `77.9%`），挂 Skill 总计降至 `34,913 B`（降 `57.7%`）。本提案不新增批量工具、不改 `/api/*` JSON 结构与 `contract_version`，也不运行现成 `eval` 真模型前后对照。

| 随案参考稿 | 实测体积（对比基线） | 审阅重点 |
| --- | --- | --- |
| [Server Instructions V5](server-instructions.md) | `5,321 B`（原 `16,269 B`，`−67.3%`） | 五段核心主线、高危红线与整屏 JPEG 缩放提示、紧凑 `tree v8 delta` 规则 |
| [14 个工具 Description V5](tool-descriptions.md) | `7,313 B`（原 `14,927 B`，`−51.0%`） | 各工具唯一主讲职责、保留正例与跨工具分流 |
| [14 个工具输入 Schema V2](tool-schemas.json) | `16,493 B` 紧凑（原 `28,392 B`，`−41.9%`） | 叶子描述压缩、`tap`/`long_press` 合并、单层 `{ref,x,y}` 与宿主丢键旁提示 |
| [Skill V3](SKILL.md) | `4,808 B` LF（原 `21,745 B`，`−77.9%`） | 单文件恢复速查表 + 5 组高危跨工具反例，覆盖 14 工具 |

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。现行 `0.98.0`（契约 `72`）的 MCP 发现目录、结果投影与 Skill 均符合现行规范，但经过 `0.71.0` 扩容重构、`0.78.0` 补丁回正、`0.91.0`–`0.95.0` 叠加统一查询/内联等待/局部截图/前缀诊断，以及 `0.96.0` 不动 Schema 与运行时的文案重排，静态常驻上下文体积已居高不下：

| 口径（UTF-8 字节） | 0.48.0（13工具） | 0.70.0（A 组） | 0.71.0（B3） | 0.95.0 | 0.96.0 | **0.98.0 基线** |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `Instructions` | 1,866 | 4,733 | 16,800 | 22,996 | 16,219 | **16,269** |
| 14 工具 `Descriptions` | 5,727 | 9,548 | 16,017 | 20,661 | 14,900 | **14,927** |
| 14 工具 `Schemas`（紧凑） | 6,788 | 10,367 | 20,069 | 27,612 | 28,157 | **28,392** |
| SDK `tools/list` 数组 | 13,451 | 20,869 | 37,217 | 49,480 | 44,187 | **44,449** |
| **MCP 发现总计** | **15,317** | **25,602** | **54,017** | **72,476** | **60,406** | **60,718** |
| 可选 `SKILL.md`（LF） | 无 | ~13 KB | 13,794 | 20,469 | 21,745 | **21,745** |

对基线 `1e784be` 导出目录执行逐字段解剖（`GOEXPERIMENT=jsonv2 go test ./internal/mcp -run '^TestDiscoveryFootprint$' -v` 与 `go run ./eval/fixture -export`）：

1. **静态负载近八成是自然语言散文**：紧凑净体 `59,588 B`（SDK 序列化 `60,718 B`）中，`Instructions`（`16,269 B`）+ `Descriptions`（`14,927 B`）+ **Schema 叶子 `"description"` 文本（`14,339 B`，含键名引号约 `16.5 KB`）** 合计达 `45,535 B`（`76.4%`）；全部 14 个工具去掉说明后的**纯 JSON Schema 结构骨架仅 `11,911 B`**（`19.6%`）。
2. **四大工具占 `tools/list` 主体，且高度重复**：`act` 单项 `17,372 B`（描述 `3,592 B` + Schema `13,780 B`，其中 `operation` 8 分支占 `9,022 B`、`act.wait_for` 占 `3,469 B`）；`app` `5,218 B`、`wait_for` `4,799 B`、`inspect` `3,446 B`。共用查询（`target` + `state`）在 `inspect`/`wait_for`/`act.wait_for` 重复内联 3 次共占 `~9.5 KB`（其中叶子散文约 `5.4 KB`）；`{ref}|{x,y}` 嵌套 `anyOf` 与 `{x,y}` 坐标说明在 `act` 内重复展开 4–8 次；`tap`（`1,099 B`）与 `long_press`（`1,109 B`）结构完全同构却完整重复两份。
3. **95% 轮次用不到的低频急救细则常驻系统提示**：`Instructions` 包含 `suspected_decorated_prefix`/`text_readback_*`/`focus_unconfirmed`（~1.1 KB）、`end_refused_borrowed`/FIFO 队列细节（~1.2 KB）、4 条 `snap` 示例与详细回投公式（~1.0 KB）以及 12 行 `tree v8 delta` 长例（~1.0 KB）。[0.71.0 评测记录](../../../verification/eval-agent-guidance.md#L262-L283) 曾记录 `A → B2` 使工具调用减少 `9.4%` 但同过总 token 增加 `47.1%`，叠加 Skill 再增 `17.5%` 却未在三批复测中带来稳定额外通过率。
4. **`0.98.0` 已补齐运行时参数诊断，打破了旧前提**：[tool-argument-diagnostics.md](../../implemented/tool-argument-diagnostics.md) 已让全部 14 工具的参数拒绝返回受控 `reason`、`field` 与可操作修正句；但低频**业务拒绝**（如 `queue_full` 仅报 `"设备读取队列繁忙"`、`focus_unconfirmed` 仅报 `"无法唯一绑定目标输入对象"`）与**非错信号**（局部 `crop` 精确换算公式、分镜坐标禁忌、写后读回警告、`phase=queued`、`wait` 超时两分支）尚未在运行时交付对应处理指引，迫使发现文本继续兜底。

### 1.2 证据链

| 路径 | 基线源码位置与现状 |
| --- | --- |
| 发现目录与体积统计 | [internal/mcp/schema.go:30-153](../../../../internal/mcp/schema.go#L30-L153) 定义 `callerGuide`（`16,269 B`），`:157-222` 拼接共用 `queryProperties`/`waitProperties`/`waitDependencies`，`:226-1441` 注册 14 工具；`act` 位于 `:392-1095`，其中 `tap`（`:423-499`）与 `long_press`（`:500-576`）结构逐项同构，`tap`/`long_press`/`text`/`scroll` 内均嵌套二层 `anyOf({ref}\|{x,y})`（`:436-473`、`:513-550`、`:590-627`、`:751-788`）。[schema_test.go:25-162](../../../../internal/mcp/schema_test.go#L25-L162) 锁定 `Instructions` 分段和示例；[server_test.go:422-428](../../../../internal/mcp/server_test.go#L422-L428) 断言 `act` 描述与 `reference` 描述字面短语；[discovery_test.go:18-308](../../../../internal/mcp/discovery_test.go#L18-L308) 锁内容摘要、无 CJK/数组 `type`/`const` 与形状/解码对照；[schema_slimming_test.go:13-86](../../../../internal/mcp/schema_slimming_test.go#L13-L86) 锁去描述结构摘要。 |
| `result v4` 文本投影、测试解码与探针解析 | [internal/mcp/result_text.go:366-619](../../../../internal/mcp/result_text.go#L366-L619) 按固定顺序渲染 `result v4` 至 `end result`；`warnings` 在 `:489-499`、`image` 在 `:504-509`（`crop` 在 `:891-901`，`:923-927` 在 `image.error` 退回 `json v1` 时仍返回 `true`）、`watch`/`act_watch` 在 `:513-527`（`:1646-1721`）、`wait` 在 `:570-575`（`:1604-1633`）、`error` 在 `:594-599`、`recovery` 在 `:602-607`、未知字段 `json v1` 兜底在 `:610-615`。测试校验入口 [result_text_test.go:180-583,1743-1772](../../../../internal/mcp/result_text_test.go#L1743-L1772) 当前未追踪分段 rank 且将 `json v1` 合并入 `root`。独立探针 [scripts/mcp-probe/result_v4.go:45-177,248-702](../../../../scripts/mcp-probe/result_v4.go#L45-L177) 按 `rank 1..25` 单调解码，但**缺少顶层 `watch ` 解码分支**（仅解析 `act_watch `，standalone `watch` 会落入 `:699` 报 `text_result_item_invalid`），且 `:687-697` 的 `json v1 ` 分支未调用 `p.enter(...)` 且会写入 `p.object`。`diagnostic v1`（[result_text.go:2495-2547](../../../../internal/mcp/result_text.go#L2495-L2547)）仅用于 `structured` 模式 `isError=true`，已输出 `error.message`。另 [snap_test.go:299](../../../../internal/mcp/snap_test.go#L299) 及探针 4 个结果测试文件（`result_modes_test.go:905`、`warnings_test.go:10-95`、`snap_result_test.go:14-40`、`result_query_test.go:224,252-253`）硬编码了无 `note` 的 `result v4` 夹具。 |
| 引擎低频 `error.message` 构造点（含同类核查） | 逐点实查：`end_refused_borrowed` 在 [end.go:149-153](../../../../internal/engine/end.go#L149-L153)；`queue_full`/`queue_timeout` 共用 [read_queue.go:74-76](../../../../internal/engine/read_queue.go#L74-L76) 泛句 `"设备读取队列繁忙"`；`snap` 严格拒绝在 [snap_strict.go:11-13,48-50](../../../../internal/engine/snap_strict.go#L11-L13)；`stale_screen` 分布在 [snap.go:350-352](../../../../internal/engine/snap.go#L350-L352)、[capture.go:585,1285,1499](../../../../internal/engine/capture.go#L1499)、[act.go:868-870](../../../../internal/engine/act.go#L868-L870)、[gesture.go:80-82](../../../../internal/engine/gesture.go#L80-L82)；`act` 前台变化在 [act.go:2338-2350](../../../../internal/engine/act.go#L2338-L2350) 与 [gesture.go:588-596](../../../../internal/engine/gesture.go#L588-L596)；`act` 目标变化统一经 [act_target_shared.go:79-85](../../../../internal/engine/act_target_shared.go#L79-L85) `targetChangedError`（覆盖 `act.go:1149,2289`、`gesture.go:109-117`、`scroll.go:1102..1234`）以及 [tap_scope.go:193-195](../../../../internal/engine/tap_scope.go#L193-L195) `tapTargetChanged`；触摸/滚动/手势阻塞在 [tap_scope.go:201-207,2070-2090](../../../../internal/engine/tap_scope.go#L2070-L2090)、[scroll.go:966-976](../../../../internal/engine/scroll.go#L966-L976) 与 [gesture.go:102-107](../../../../internal/engine/gesture.go#L102-L107)；`inspect` 超限/淘汰在 [inspect.go:83-85,325-328](../../../../internal/engine/inspect.go#L325-L328)（`snap(node=...)` 同类淘汰在 [snap_region.go:44,56](../../../../internal/engine/snap_region.go#L44-L56)）；`focus_unconfirmed` 与 `text_submit_not_executed` 分布在 [act.go:2686-2689,2785-2788](../../../../internal/engine/act.go#L2785-L2788)、[text_submit.go:661-671](../../../../internal/engine/text_submit.go#L661-L671)、[text_partial.go:167-171,200-204,347-350](../../../../internal/engine/text_partial.go#L167-L171) 及退休冻结 [retirement.go:318-327](../../../../internal/engine/retirement.go#L318-L327)；`app` 借入/已知播放拒绝在 [app_close.go:58-60](../../../../internal/engine/app_close.go#L58-L60) 与 [app_kill.go:425-427](../../../../internal/engine/app_kill.go#L425-L427)（`:423` 未知播放态无 `retry_parameter`，保持不可放行语义）。`internal/engine` 单测均断言 `Code`/`Details`/`Outcome`，未硬锁上述中文句式。 |
| 探针目录守卫与宿主投影 | [scripts/mcp-probe/catalog.go:104-126](../../../../scripts/mcp-probe/catalog.go#L104-L126) `indexActBranches` 硬要求 `len(anyOf)==8` 且每支 `len(type.enum)==1`；`:246-259` 硬要求 `tap/long_press/text/scroll` 目标内嵌 `anyOf`（2 支）；`:155-172` 锁定 `snap.region` 结构及 6 个短语。`eval` 侧 [test_discovery_projection.py:73-158](../../../../eval/tests/test_discovery_projection.py#L73-L158) 用锁定 `Inspect AI 0.3.295` `ToolParams` 验证 33 处丢键、字段旁提示和 8 支 `act` 枚举顺序。 |
| 可选 Skill 与测试 | [skills/mobile-use/SKILL.md](../../../../skills/mobile-use/SKILL.md) 当前 `21,745 B`（LF），八节正文大量复述 MCP 工具签名、delta 教程与像素公式；[skill_test.go:27-235](../../../../internal/mcp/skill_test.go#L27-L235) 检查 YAML 头、14 工具覆盖、禁词、JSON 示例可解码与分段摘要。 |

### 1.3 为什么直觉会出错

1. **“合并 14 个工具或拍平 `act.operation` 能省最多字节”**：实测 5 个低频工具（`shell`/`watch`/`keepalive`/`notify`/`diagnose`）纯结构合计仅 `1,224 B`，4 个会话工具合计仅 `683 B`；合并几乎省不下字节，还会破坏 `readOnlyHint` 与只读/变更边界。把 `act.operation` 彻底拍平虽可多省 ~3 KB，但会使 `scroll`/`pinch` 的 `direction`/`amount` 枚举撞车，且在本次不跑真模型对照的情况下，重踩 `0.70` 扁平 `act` 引发 58 次拒绝的旧坑（一次 422 重试就会倒赔数倍 token）。
2. **“用 JSON Schema `$defs` / `$ref` 复用结构就能把 Schema 减半”**：许多模型路由和宿主工具转换器要么拒绝 `$ref`，要么在送进模型前原地展开，属于只缩小 Go 侧字节数、不减少真实模型 token 的假优化。
3. **“把运行时提示作为新字段放进 HTTP `protocol.Result` JSON”**：提示语是面向模型阅读的投影辅助，不是设备事实或执行事实；放进 `protocol.Result` 会违反事实分层（`AGENTS.md` 第 8 条）并迫使递增 `contract_version`，扩大 HTTP/客户端/控制 App 变更面。
4. **“照搬 0.48.0 直接大删文字即可，或删光所有 JPEG 坐标换算提示只靠 `note crop_map`”**：`0.48.0`（`15.3 KB`）缺少运行时按需指引，演进到 `0.70.0` 时产生了 3 次严重违规与 58 次拒绝；而整屏截图（`snap({})`、`observe/act/wait_for(image=true)`）同样按最长边 1024 缩小且不带 `crop`，因此整屏缩放与“勿重复旋转”的 1 句原则必须留守 `ServerInstructions`，具体半开 `crop` 像素中心公式再由 `note crop_map` 按需交付。

## 2. 目标与非目标

### 目标

1. **MCP 发现负载腰斩以上**：在不牺牲核心单步能力、14 工具边界和 `0.71`–`0.96` 验证过的高危安全红线的前提下，按随案四份参考稿将 MCP 发现总计从 `60,718 B` 降至 `30,105 B`（Go SDK 口径，`−50.4%`），`Instructions` 降至 `5,321 B`（`−67.3%`），`Descriptions` 降至 `7,313 B`（`−51.0%`），`Schemas` 降至 `16,493 B`（`−41.9%`，`ToolParams` 投影 `15,254 B`）。
2. **局部结构无损微整**：合并 `act.operation` 中完全同构的 `tap` 与 `long_press` 分支（8 → 7 支），并将 `tap`/`long_press`/`text`/`scroll` 的 `{ref}|{x,y}` 二层嵌套 `anyOf` 拍平为单层封闭对象 `{ref?, x?, y?}`（`minProperties: 1`），消除全目录唯一双层 `anyOf` 嵌套，同时保持全部 `not`/`if`/`then`/`minItems`/`maxItems`/`uniqueItems` 关键字与合法请求集合不变。
3. **2B 运行时按需提示落地**：
   - 升级引擎 15 组低频拒绝/阶段错误（含同类核查落点）的既有 `error.message` 为受控、可操作短句（HTTP 与 MCP 全模式共享）；
   - 在 MCP `result v4` 文本投影层新增确定性、封闭集衍生 `note <kind> "<text>"` 行（最多 3 条、95% 正常调用 0 条），覆盖 9 类非错低频信号（`crop` 精确换算公式、分镜坐标禁忌、前缀与读回警告、焦点冲突、触摸警告归属、`phase=queued`、`wait` 超时两分支），并在独立探针补齐顶层 `watch ` 解析与严格的 `note` 顺序/一致性 oracle，保持 `text`/`structured` 底层事实完全等价。
4. **可选 Skill 同步瘦身（S1）**：将 [skills/mobile-use/SKILL.md](../../../../skills/mobile-use/SKILL.md) 从 `21,745 B` 精简为 `4,808 B`（`−77.9%`）单文件反例速查卡，保留 YAML 头、14 工具覆盖、首屏恢复表与合法 JSON 示例。

### 非目标

- 不改变 `/api/*` 请求/响应 JSON 字段结构、严格解码接纳集合、HTTP 状态码、错误码、`error.details` 白名单、`outcome`/`isError` 判定、`recovery` 规划、控制同步协议或 `contract_version`（维持 `72`）。
- 不增删或合并 14 个工具，不改变注册顺序与 5 个 `annotations.readOnlyHint`，不把 `act.operation` 拍平，不新增批量操作原语或 SDK。
- 不在 `structured` 模式的非错结果中新增 `note` 文本块，不向 `protocol.Result` 或 `protocol.Warning` 新增 JSON 字段，不向日志写入提示正文或用户内容。
- 不运行现成 `eval` 真模型前后 A/B 对照批次，不改动外部 MCP 宿主配置或用户本地 Skill 副本。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | 维持 `60.7 KB` 发现 + `21.7 KB` Skill | 零开发成本 | 每轮持续缴纳 ~1.5–2 万 token 静态上下文税，注意力稀释且为后续演进留不下余量 |
| R2 仅压缩发现文案与 Skill | 不改 Schema 结构、不改引擎错误文案、不加 `note` | 改动集中在 `schema.go` 与 `SKILL.md` | 只能压到 ~38–42 KB；若硬删低频规则会失去处置依据，重演 `0.70` 违规 |
| R3 杠杆 1 + 2A + 轻杠杆 3 + S1 | 仅升级引擎 `error.message`，不加 `result v4` `note`，无错信号以短句留在单工具描述 | 不改 `result v4` 语法与探针解析器 | `crop` 公式、前缀警告、分镜与超时细节仍须静态常驻或被压得过于简略，触发时缺少贴脸指令 |
| **R4 杠杆 1 + 2B + 轻杠杆 3 + S1（选定）** | 压缩发现与 Schema 散文；`act` 合 `tap/long_press` 并拍平 `{ref,x,y}`；引擎升级低频 `error.message` + `result v4` 增加封闭集衍生 `note` 行；Skill 压成 4.8 KB 单文件速查卡 | 同步更新 `result_text.go`、引擎文案、探针目录与 `result_v4` 解析（含补齐 `watch ` 行解码）、`eval` 投影测试及 `docs/` | 仅 `structured` 模式的非错调用看不到 `note`（但 `error.message`、整屏缩放静态 1 句提示与原始 `warnings`/`crop`/`wait` 仍完整可读）；无真模型对照，需靠严格单测、反例与 `ToolParams` 投影守门 |
| R5 激进改结构/契约 | 拍平 `act.operation`、合并会话/读工具，或在 HTTP JSON 新增 `notes` 并升 `contract_version=73` | 破坏性契约与工具面大改 | `scroll`/`pinch` 枚举撞车诱发 422 重试；丢失 `readOnlyHint`；污染事实分层 |

**选定 R4**（用户已明确确认杠杆 1、2B、轻量杠杆 3、S1、不跑真模型 `eval` 对照、默认三项发布交付及目录式提案）。与 R3 相比，R4 在不升 `contract_version` 的前提下把全部 9 类非错低频信号的处置提示搬到了触发瞬间，既把静态总计砍掉超过一半，又借助近因位置让模型在真正遇到 `crop`/警告/超时/排队时直接看到完整操作边界。

## 4. 判据

### 4.1 发现目录与随案参考稿一致性

随案四份参考稿为本次发现内容与 Skill 的确认基准（实现时统一为 UTF-8、LF、无 BOM，产品运行时与持续测试不读取提案目录）：

1. **顺序与标记不变**：14 工具源顺序固定为 `start, status, observe, snap, wait_for, act, inspect, keepalive, end, app, notify, shell, diagnose, watch`；仅 `status, inspect, diagnose, snap, watch` 公布 `annotations.readOnlyHint=true`；两种握手入口（`server/discover` 与兼容 `initialize`）返回同一份 `ServerInstructions()`。
2. **风格与安全守卫**：全发现面与 `SKILL.md` 零 CJK/全角字符（`unicode.Han`、`U+3000–U+303F`、`U+FF00–U+FFEF`），零隐藏结果词（`quality`/`观察质量`）与退役契约词；全部 14 份 Schema 根对象封闭且无根 `description`，全目录无数组型 `type`、无 `const`。
3. **跨附件摘要基线**：
   - 发现包 `{instructions, tools}`（按 `eval` 规范 `json.dumps(sort_keys=True, separators=(",", ":"))` 默认 ASCII 转义）UTF-8 SHA-256 为 `d9ad253cd5510d0a834ff5066d2241bdae1724736f722d0dd7771a6fb31bc17c`；
   - `SKILL.md`（LF 含末尾换行）UTF-8 SHA-256 为 `c005bcb83c8837c416d7cb2956d65a88bb97ba2bc1c41b0197098cb1ad722339`。
4. **示例可解码**：`app` 描述首两例、`wait_for` 描述例、`status` 描述例与 `SKILL.md` 全部 JSON 示例必须原样通过对应 `prepareCall` 与 `protocol.Decode*`。

### 4.2 轻量杠杆 3：`act` Schema 结构判据

仅 `act` 一项工具的去描述结构变化，其余 13 项工具递归去除 `description` 后与基线 `1e784be` 逐字节结构一致（`app` 仍保持 9 根属性扁平、仅 `$.properties.query` 顶层允许 `anyOf`；`snap.region` 保持二支 `anyOf`）：

1. **`act.properties.operation.anyOf` 固定 7 个封闭对象**，顺序与 `properties.type.enum` 依次为：`["tap","long_press"]`、`["text"]`、`["swipe"]`、`["scroll"]`、`["key"]`、`["double_tap"]`、`["pinch"]`。除首支 `len(enum)==2` 外其余 6 支 `len(enum)==1`，合计覆盖且不重复覆盖全部 8 种动作。
2. **单层选择器对象**：`tap/long_press` 的 `target`、`text` 的 `target` 与 `scroll` 的 `container` 统一为单层封闭对象：
   `{"type":"object","minProperties":1,"properties":{"ref":{"type":"string","minLength":1,"maxLength":64},"x":{"type":"integer","minimum":0},"y":{"type":"integer","minimum":0}},"additionalProperties":false}`。
   - **形状与解码边界**：`{"ref":"n1"}` 与 `{"x":1,"y":2}` 两层均接受；`{}` 与未知键两层均拒绝；`{"ref":"n1","x":1,"y":2}`（无 `bubble`）、半坐标 `{"x":1}` 及半坐标带 `bubble`（`{"type":"tap","target":{"x":1},"bubble":false}`，因半坐标未同时满足 `required:["x","y"]`）为显式登记的 `(shape=true, admit=false)`——均由 `0.98.0` 的 `protocol.DecodeAct` 分别返回 `conflicting_fields` / `missing_field` 受控诊断拒绝，不消费 `O`。`{"type":"tap","target":{"x":0,"y":1},"bubble":false}`、`long_press` 同类组合及 `{"type":"tap","target":{"ref":"n1","x":1,"y":2},"bubble":false}` 在两层均拒绝（`(shape=false, admit=false)`）。
   - `double_tap`/`pinch` 的 `target` 与 `swipe` 的 `from`/`to` 保持纯坐标封闭对象 `{x, y}`（`required:["x","y"]`），继续在 Schema 层拒绝 `ref`。
3. **既有约束关键字全保留**：`act` 根 `not`、`tap/long_press` 分支 `not`、`text` 分支 `if`/`then`（`enum:[true]`）、`key` 分支 `not` 与 `modifiers` 的 `minItems/maxItems/uniqueItems`、`act.wait_for` 的 `if`/`then`/`not` 以及 `inspect`/`wait_for`/`snap`/`app` 的全部既有约束关键字均原样保留。

### 4.3 杠杆 2B-1：引擎低频受控 `error.message` 判据（15 组，含同类落点）

只更新既有 `APIError.Message` 的受控中文模板，不新增/删除任何 `error.code`、`error.details` 键、`HTTPStatus`、`Outcome`、`Recovery` 或日志字段；所有模板均为静态白名单句式，永不插值用户输入、树文本、包名原文或凭据：

| # | 错误码与场景 | 基线落点（含同类核查） | 拟更新的受控 `error.message`（精简可操作句） |
| ---: | --- | --- | --- |
| 1 | `end_refused_borrowed` | `end.go:149-150` | 会话仍活动，仍有主屏借入任务未归还；请用最新 ready O 逐个 `app.handoff` 归还 `details.task_ids` 后重试 `end`；仅在用户明确授权移除全部借入任务时才传 `allow_borrowed=true` |
| 2 | `device_busy` (`queue_full`) | `read_queue.go:74-75` | 只读排队已满（最多 6 项，本项未入队，无 `blocking_operation_id`）；请待在途工作完成后重试 |
| 3 | `device_busy` (`queue_timeout`) | `read_queue.go:74-75` | 只读排队等待 45 秒超时（无 `blocking_operation_id`）；请查 `status` 或 `diagnose.schedule` 后重试 |
| 4 | `text_target_uncertain` (`focus_unconfirmed`) | `act.go:2785-2787`、`text_partial.go:348`、`retirement.go:322-323` | 聚焦点击已派发但未确认焦点，未写入文字；若已返回新 ready O 请直接读新页，否则按 `recovery` 核验现场 |
| 5 | `action_uncertain` (`focus_unconfirmed`) | `act.go:2686-2688` | 聚焦点击已派发但结果超时未确认，未写入文字；请查 `status(P)` 或按 `recovery` 核验现场，勿盲目重写 |
| 6 | `text_submit_not_executed` (`stage=verify`) | `text_submit.go:668-670` | 文字已写入、提交未执行（读回核验未通过）；若已返回新 O 请先读新页（否则 `observe` 刷新）核对可见全文与目标，勿删前缀或盲目重写，确认无误且授权仍在后再单独补交 |
| 7 | `text_submit_not_executed` (`stage=submit` / 预算冻结) | `text_submit.go:661-663`、`text_partial.go:168-170,201-203`、`retirement.go:319-320` | 文字已写入、提交未执行（提交目标或上下文未确认）；若已返回新 O 请先读新页（否则按 `recovery` 刷新）核对全文与按钮，仅确认未提交且授权仍在时单独补交，勿重写文字 |
| 8 | `snap` `target_changed` | `snap_strict.go:11-13` | 截图目标已变化且未返回新 O；请先 `observe` 刷新并重新定位，勿沿用旧 ref 或用普通截图代替定位 |
| 9 | `snap` `foreground_changed` | `snap_strict.go:48-50` | 截图目标的前台或任务已变化且未返回新 O；请先 `observe` 辨认当前窗口与弹窗，勿跨任务沿用旧目标 |
| 10 | `stale_screen`（`snap`/`capture`/`act`/`gesture`） | `snap.go:350-352`、`capture.go:585,1285,1499`、`act.go:868-870`、`gesture.go:80-82` | 保留原有前缀（`目标屏幕代次/身份或几何已变化` 及动作侧 `，本次未派发`），末尾统一追加 `；请先 observe 刷新页面并重新定位` |
| 11 | `act` `target_changed`（`tap`/`text`/`scroll`/`gesture`） | `act_target_shared.go:79-85`（统一 `targetChangedError` 覆盖 `act.go:1149,2289`、`gesture.go:109-117`、`scroll.go:1102..1234`）与 `tap_scope.go:193-195` | 保留各处精确主因前半句，在 `targetChangedError` 与 `tapTargetChanged` 末尾统一追加 `；若已返回新 O 请先读新页，否则 observe 刷新后重新定位`（去重不重复拼接） |
| 12 | `act` `foreground_changed` | `act.go:2338-2350`、`gesture.go:588-596` | 保留“前台窗口/任务已变化，本次未派发”，统一追加 `；若已返回新 O 请先读新页辨认弹窗或任务，否则 observe 刷新，勿跨窗追点` |
| 13 | `no_safe_point` / `no_safe_trajectory`（阻塞） | `tap_scope.go:201-207,2070-2090`、`scroll.go:966-971`、`gesture.go:102-107` | 保留既有主因前半句，末尾统一追加 `；请先 inspect、清除遮挡或滚动，勿直接用坐标硬穿遮挡` |
| 14 | `inspection_too_large` / `content_unavailable` | `inspect.go:84,326`、`snap_region.go:44,56` | 超限：`所需内容超过补看预算；请改用 ref 或更窄的 target 缩小范围`；淘汰（`inspect` 与 `snap(node=...)` 同类）：保留原前半句并追加 `；重新 observe 只能获取当前新屏，无法复原历史页面` |
| 15 | `close_refused_borrowed` / `kill_refused_playback`（已知播放态） | `app_close.go:58-60`、`app_kill.go:425-427`（不含 `:423` 未知播放态） | 保留原句并明确仅在用户明确授权时才传 `allow_borrowed=true` / `allow_stop_playback=true` |

### 4.4 杠杆 2B-2：`result v4` 确定性衍生 `note` 行判据

1. **文法、解析与严格位置边界**：
   - 行格式：`note <kind> "<单行 JSON 字符串>"`，位于所有正文行、块、顶部 `recovery`（rank `25`）与任意 `json v1` 兜底行**之后**、`end result` **之前**（独立尾段 rank `26`），每条独占一行；
   - `<kind>` 必须属于下表 9 值闭集；双引号文本负载为纯可打印英文 ASCII 单行受控常量，编码使用 `quoteResult`，测试解码器与探针解码器均按严格单行 JSON 字符串解析（`isTreeJSONString` + `decodeJSONValue`，与 `decodeErrorLine` 一致），永不嵌入树、正文、包名或凭据；
   - **尾段硬边界**：在 `internal/mcp/result_text_test.go`（`decodeResultTextV4`）与 `scripts/mcp-probe/result_v4.go`（`decodeLine`）中，**一旦出现首条 `note ` 行，后续只允许继续出现 `note ` 行直到 `end result`**；若在 `note ` 之后出现任何非 `note` 正文行、块或 `json v1` 兜底行（例如把 `note` 放到 `recovery` 或 `json v1` 之前），必须立即报错拒绝。
2. **封闭触发规则与固定优先级（至多 3 条，同 `kind` 最多 1 条）**：
   只基于本次**通过规范渲染（未退回 `json v1` 兜底）**的字段状态推导（`image` 报错检测除外：按 `renderImageV4` 行为，规范 `image.error` 行与 `json v1 path="/image/error"` 均视为存在 `image.error`，从而抑制 `crop_map`/`contact_sheet`）：

   | 顺序 | `kind` | 精确触发条件（仅规范渲染事实） | 受控英文提示文本 |
   | ---: | --- | --- | --- |
   | 1 | `crop_map` | 规范渲染的顶层 `image` 存在、无 `image.error`（含 `/image/error` 兜底）、含有效 `width`/`height` 且含有效 `crop` | `map image pixel (x,y) to screen: (floor(l+(x+0.5)*(r-l)/W), floor(t+(y+0.5)*(b-t)/H)); do not rotate; input needs a ready O` |
   | 2 | `contact_sheet` | 规范渲染的顶层 `image` 存在、无 `image.error`（含 `/image/error` 兜底），且（存在规范渲染的顶层 `watch` 行，或存在规范渲染的 `act_watch` 行且 `status=complete`） | `contact sheet frames are tiled and scaled separately; never use sheet coordinates as screen coordinates` |
   | 3 | `text_prefix` | 规范渲染的 `warnings` 中存在 `code=text_readback_mismatch` 且 `reason=suspected_decorated_prefix` | `readback equals pre-write hint plus requested text; prefix may be real; never strip or blindly rewrite; verify visible text on latest O or strict snap before any authorized submit` |
   | 4 | `text_readback` | 规范渲染的 `warnings` 中存在 `code=text_readback_unavailable`，或存在 `code=text_readback_mismatch` 且 `reason != suspected_decorated_prefix` | `write accepted without exact readback confirmation; verify the field on latest O or strict snap before submitting; never rewrite blindly` |
   | 5 | `text_focus_conflict` | 规范渲染的 `warnings` 中存在 `code=text_focus_conflict` | `another editable field also reported focus; verify the intended field on latest O before submitting` |
   | 6 | `touch_warning` | 规范渲染的 `warnings` 中存在 `ambiguous_point`、`overlapped_point` 或 `overlapped_trajectory` | `warning refs belong to the request O, not the new O; verify which control responded on the new O` |
   | 7 | `queued` | 头行含规范 `state=running` 且 `phase=queued`（即 `operation_state=running` 且 `phase=queued`） | `still waiting in the read FIFO (6 items, 45s); device capture has not started yet` |
   | 8 | `wait_timeout_met` | 规范渲染的 `wait` 行满足 `trigger=timeout` 且 `condition=met` | `target condition is met on this frame despite timeout (e.g. stability pending); check the tree before repeating` |
   | 9 | `wait_timeout` | 规范渲染的 `wait` 行满足 `trigger=timeout` 且 `condition != met`（含 `unmet`/`unknown` 及省略 `condition` 的纯稳定超时或终帧失败） | `wait timed out without cancelling any executed action; read the returned frame or recover a missing observation before waiting again` |

3. **前置补齐与事实等价守卫**：
   - **探针补齐顶层 `watch ` 解码**：`scripts/mcp-probe/result_v4.go` 在 rank `12` 补齐 `case strings.HasPrefix(line, "watch "):`（`decodeWatch`，镜像 `internal/mcp/result_text.go:1646-1721` 校验 `fps`/`frames`/`dropped`/`grid`/`elapsed`/`offsets`），使独立 `watch` 响应与 `note contact_sheet` 在探针中完整可验。
   - **规范标记驱动的独立 Oracle**：`internal/mcp/result_text_test.go` 与 `scripts/mcp-probe/result_v4.go` 均**只根据规范行解码阶段记录的布尔标记**（绝不从 `json v1` 填充进 `root`/`p.object` 的值反推，仅 `hasImageError` 同时识别规范 `image.error` 与 `json v1 path="/image/error"`）独立计算期望 `note` 列表，并与实际解析出的 `note` 列表逐项精确比对（缺漏、多余、错序、未知 `kind` 或正文不符均失败）；`note` 行不向 `parser.object` 写虚拟 JSON 键，保证 `text` 与 `structured` 底层事实 100% 等价。
   - **模式边界**：`note` 仅输出于 MCP `result v4`（`text` 与 `both` 模式），不进入 HTTP `/api/*` JSON、不进入 `structuredContent`、不进入 `diagnostic v1`、不进入事件日志。同时命中 >3 条时按上表顺序截断取前 3 条。

### 4.5 宿主投影与可选 Skill（S1）判据

- 锁定 `Inspect AI 0.3.295` 的 `ToolParams` 投影后，预期丢键集合由原 33 处变为精确 **35 处**（合并 `tap`/`long_press` 少 1 处 `not`，三处单层 `{ref,x,y}` 增 3 处 `minProperties`），且全部 35 处被剥离约束（含新增的 3 处 `target`/`container` `minProperties`）的紧邻字段 `description` 均保留可读提示并受 `test_field_hints_survive_projection` 断言保护。
- `skills/mobile-use/SKILL.md`（S1）保持单文件、英文、YAML 头含 `name: mobile-use` 与 `Android`/`screenshot`/`node`/`region`、覆盖全部 14 工具名、包含合法可解码 JSON 示例、首屏恢复表覆盖 8 类高频故障、LF 体积 `<= 6,000 B`（随案实测 `4,808 B`）。

## 5. 算法

```text
启动与发现（无运行时 I/O）
  server/discover 或兼容 initialize -> 返回单一英文 ServerInstructions()（5,321 B）
  tools/list -> 14 工具 V5 描述 + V2 Schema（act 为 7 支 anyOf + 单层 {ref,x,y}）+ 5 个 readOnlyHint

单次工具调用与 2B 运行时按需提示
  tools/call -> prepareCall -> protocol.Decode*（0.98.0 受控参数诊断，未过即拒，不消费 O）
             -> client -> engine 执行 -> 产生权威 Result（含丰富后的 15 组低频 error.message）
             -> MCP 投影：
                - structured 模式：输出无损 Result JSON（无 note）；isError=true 时附 diagnostic v1（含 error.message）
                - text / both 模式：encodeResultText 渲染 result v4（rank 1..25 + json v1 兜底）
                  并只为规范渲染成功的段落记录 noteFacts（imageError 同步计入 /image/error 兜底）
                  -> deriveResultV4Notes(noteFacts)：纯函数按 §4.4 表序 1..9 收集命中项，去重并取前 3 条
                  -> 在所有正文行/块/json v1 之后、end result 之前，以 rank 26 输出 `note <kind> "<text>"`
                  -> 输出 `end result`

独立解码与等价校验（单测 + 探针）
  逐行解码 result v4：
    - 规范行更新 canonicalNoteFacts；json v1 行不写入 canonicalNoteFacts（仅 path=="/image/error" 置 hasImageError=true）
    - 一旦遇到首条 `note ` 行，置 seenNote=true；此后任何非 `note ` 行（含 json v1、块、recovery）直接失败
    - 解析 `note <kind> "<text>"`：严格单行 JSON 字符串、已知 kind、顺序严格递增、无重复、总数 <= 3
  到 `end result` 时：
    - expected := deriveExpectedNotes(canonicalNoteFacts)（最多 3 条）
    - 断言 parsedNotes 与 expected 逐项完全一致；parser.object 不含任何 note 虚拟键
```

- **失败、取消、重放与兜底行为**：
  - 任意字段因非法或未知结构退回 `json v1` 兜底时，不置对应规范标记，不从半残字段推测或输出 `note`；
  - 取消（`call_cancelled`）或传输错误走既有错误与恢复投影，不伪造 `crop_map`/`contact_sheet`；
  - `status(P)` 与重复 `P` 重放无图摘要时无顶层 `image`，自动不触发 `crop_map`/`contact_sheet`；排队中 `status(P)` 触发 `queued`；终态重放若含 `warnings` 或 `wait` 超时则输出与首次响应完全一致的 `note`；
  - 永远以 `end result` 结尾，不改变任何工作位锁、超时预算、STOP 撤权顺序或 `isError` 判定。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/mcp/schema.go](../../../../internal/mcp/schema.go) | 按随案 `server-instructions.md`、`tool-descriptions.md`、`tool-schemas.json` 更新 `callerGuide`、共用 `queryProperties`/`waitProperties` 与 14 工具定义；保持源注册顺序与 `readOnlyHint` 不变。 |
| [internal/mcp/result_text.go](../../../../internal/mcp/result_text.go) | 在 `encodeResultText` 中记录规范渲染标记 `resultV4NoteFacts`（`hasImageError` 覆盖规范 `image.error` 与 `/image/error` 兜底）并新增纯函数 `deriveResultV4Notes`，在 `json v1` 之后、`end result` 之前输出至多 3 条 `note <kind> "<text>"`。不修改 `v4ResultFields`、`v4OmittedResultFields` 或 `diagnostic v1`。 |
| [internal/engine/{end,read_queue,snap,snap_strict,snap_region,act,act_target_shared,capture,gesture,tap_scope,scroll,inspect,text_submit,text_partial,retirement,app_close,app_kill}.go](../../../../internal/engine/) | 按 §4.3 更新 15 组低频拒绝/阶段错误的既有 `error.message` 受控短句（利用 `targetChangedError` 共享构造点覆盖全部重验 `target_changed` 分支，`queueBusy(reason)` 区分 `queue_full`/`queue_timeout`）。不改 `Code`/`Details`/`Outcome`/`Recovery`。 |
| [skills/mobile-use/SKILL.md](../../../../skills/mobile-use/SKILL.md) | 按随案 `SKILL.md` 替换为 `4,808 B` S1 单文件反例速查卡。 |
| [internal/mcp/schema_test.go](../../../../internal/mcp/schema_test.go)、[discovery_test.go](../../../../internal/mcp/discovery_test.go)、[schema_slimming_test.go](../../../../internal/mcp/schema_slimming_test.go)、[server_test.go](../../../../internal/mcp/server_test.go)、[catalog_test.go](../../../../internal/mcp/catalog_test.go)、[skill_test.go](../../../../internal/mcp/skill_test.go)、[snap_test.go](../../../../internal/mcp/snap_test.go)、[result_parity_test.go](../../../../internal/mcp/result_parity_test.go)、[result_text_test.go](../../../../internal/mcp/result_text_test.go)、[result_text_v4_test.go](../../../../internal/mcp/result_text_v4_test.go) | 迁移发现内容/结构/指纹/Skill 断言至 V5/V2/S1；更新 `snap_test.go:299` 裁剪行尾断言；`discovery_test.go` 覆盖 `{ref,x,y}`、`{x}` 与 `{x}`+`bubble` 的 `(shape=true, admit=false)`；`result_text_test.go` 增加 `seenNote` 尾段硬边界与规范标记 `note` oracle；`result_text_v4_test.go` 覆盖 9 类触发、0 条常规、重放、截断与 `json v1` 兜底反向用例。 |
| [internal/engine/*_test.go](../../../../internal/engine/) | 为 §4.3 全部 15 组低频错误新增/补充受控 `error.message` 断言（验证新指引文案到达、不含隐私内容且不改变既有 `Code`/`Details`/`Outcome`）。 |
| [scripts/mcp-probe/catalog.go](../../../../scripts/mcp-probe/catalog.go)、[checks.go](../../../../scripts/mcp-probe/checks.go)、[result_v4.go](../../../../scripts/mcp-probe/result_v4.go)、[catalog_test.go](../../../../scripts/mcp-probe/catalog_test.go)、[probe_test.go](../../../../scripts/mcp-probe/probe_test.go)、[result_modes_test.go](../../../../scripts/mcp-probe/result_modes_test.go)、[warnings_test.go](../../../../scripts/mcp-probe/warnings_test.go)、[snap_result_test.go](../../../../scripts/mcp-probe/snap_result_test.go)、[result_query_test.go](../../../../scripts/mcp-probe/result_query_test.go) | `indexActBranches` 适配 7 支（`tap`/`long_press` 共享二值枚举分支）；`checkActSchemas` 适配单层 `{ref,x,y}` 与破坏反例；`result_v4.go` 补齐 rank 12 顶层 `watch ` 解码（`decodeWatch`）并新增 rank 26 `note` 尾段硬边界、严格 JSON 字符串解析与规范标记 oracle；同步更新 4 份 `result v4` 文本夹具测试与 `probe_test.go`。 |
| [eval/tests/test_discovery_projection.py](../../../../eval/tests/test_discovery_projection.py) | 更新预期 35 处 `ToolParams` 丢键集合、7 支 `act` 枚举顺序，为 3 处新增 `minProperties`（`tap/long_press.target`、`text.target`、`scroll.container`）补齐字段旁提示断言，验证开关 Skill 离线投递。 |
| [release/versions.json](../../../../release/versions.json) 及 `scripts/generate-version.ps1` 生成物 | 单一版本源更新发行号与 `android_version_code`（`contract_version` 维持 `72`），脚本生成 Go/Java/XML 常量。 |
| §6.5 所列 `docs/` | 同步工具目录指纹、发行号、`act` 7 分支与单层选择器、`result v4` 衍生 `note` 行规范、发现说明（含 `docs/mcp.md:37`）与 Skill 体积边界。 |

### 6.2 配置与取值

- 不新增运行开关、环境变量、CLI 参数或请求字段。
- 版本建议：基线 `0.98.0 / 72 / 104`，本次拟发 **`0.99.0` / 共同 `contract_version=72`（不变）/ `android_version_code=105`**；`source_commit` 填实施版本冻结前实际提交短 hash（若基线前进则顺延）。
- 发现体积继续以 `TestDiscoveryFootprint` 实测报告并锁内容/结构双基线，不设硬字节上限；`SKILL.md` 单测增加 `<= 6,000 B` 防回弹上限与内容摘要。
- `result v4` 衍生 `note` 上限固定为单响应至多 `3` 条，按 §4.4 表序确定性选取。

### 6.3 日志与可观测性

不新增日志事件键、遥测或持久化状态。`error.message` 与 `result v4` `note` 均为静态受控短句，不写日志、不进账本，绝不包含树文本、输入正文、命令、截图或凭据。测试与探针只记录体积字节数、摘要、目录指纹、枚举与通过状态。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威与严格接入（第 1、6 条） | `protocol.Decode*` 与 `internal/engine` 接纳/执行逻辑不变；单层 `{ref,x,y}` 放宽的仅是 Schema 静态提示，服务端依然严格拒绝混传或半坐标并返回 `0.98.0` 精准诊断。 |
| STOP、单向 O、短锁与 FIFO（第 2–5 条） | 零锁变动、零调度变动、零新设备 I/O；`error.message` 与 `note` 均为内存纯文本格式化。 |
| 三态、事实分层与消息边界（第 7、8、14 条） | `note` 仅在 MCP 文本投影层衍生，不污染 `protocol.Result` 事实分层；`notify` 正文不接触 `error.message` 或 `note`。 |
| 日志、单一版本源、文档审计与发布交付（第 10、13、15、19、24、26 条） | 单一版本源生成；涉及 `docs/` 在实现提交前须经独立只读文档审计至 clean；全量测试与默认三项实机交付由主代理亲自执行。 |

### 6.5 契约与文档影响

- **共同 HTTP 契约**：不改变（`contract_version=72`）。
- **需同步的正式文档**：
  - [docs/mcp.md](../../../../docs/mcp.md)：§2 同步第 37 行发现说明（移除旧版“Instructions 含四类 `snap` 示例与完整 `crop` 公式”表述，改为“Instructions 保留整屏缩放原则、局部 `crop` 公式由 `result v4` `note` 按需交付”；区分发现目录字节诊断无硬上限与 `SKILL.md <= 6,000 B` 回归上限），更新 `act` 7 分支（`tap`/`long_press` 合并）与单层 `{ref,x,y}` 说明；§3.1/§3.2 增补 `result v4` 尾段 rank 26 衍生 `note <kind> "<text>"` 9 类闭集、上限 3 条与模式边界（仅 `text`/`both`）。
  - [docs/integration.md](../../../../docs/integration.md)：§2.1 同步 `act` 分支、发现目录刷新、`note` 行读法与精简 Skill 说明。
  - [docs/release.md](../../../../docs/release.md)：同步 `0.99.0 / 72 / 105`、`source_commit` 与新 14 工具目录指纹。
  - [docs/architecture.md](../../../../docs/architecture.md)、[docs/benchmark.md](../../../../docs/benchmark.md)、[docs/control-protocol.md](../../../../docs/control-protocol.md)、[docs/interface.md](../../../../docs/interface.md)、[docs/runbook.md](../../../../docs/runbook.md)：仅同步受影响的发行号/示例与低频错误说明（保持与代码一致，不写过程性措辞）。

## 7. 预期效果与能力边界

### 7.1 能治什么

- 每轮常驻上下文大幅减负：MCP 发现总计从 `60,718 B` 降至 `30,105 B`（Go SDK 口径，`−50.4%`），挂可选 Skill 总计从 `82,463 B` 降至 `34,913 B`（`−57.7%`），直接服务移动端高频单步循环的每轮 token 成本与注意力集中度。
- 消除全目录唯一的 `anyOf` 嵌套 `anyOf` 结构，降低宿主 Schema 转换器的兼容风险。
- 在 95% 常规步骤零额外响应开销的前提下，当模型真正撞上低频错误（借入拒绝、排队满/超时、聚焦未确认、半成提交、严格截图失效、阻塞）或低频非错信号（局部 `crop` 精确换算、分镜坐标禁忌、疑似装饰前缀、写后读回警告、焦点冲突、触摸警告、排队中、等待超时）时，在响应现场直接获得精确可执行的下一步指引。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 无法定量证明真模型通过率、拒绝率或真实账单变化 | 按用户确认本轮不运行 `eval` 真模型前后对照；字节降幅与静态/投影验证不能替代真模型行为测量。 |
| 仅使用 `structured` 模式的宿主在非错调用中收不到 `note` 行 | `note` 仅属于 MCP `result v4` 文本投影层；`structured` 宿主仍可读取 `error.message`（含错误时 `diagnostic v1`）、`ServerInstructions` 中的整屏缩放原则以及完整的原始 `warnings`/`crop`/`wait`/`phase` 事实。 |
| 宿主侧缓存旧目录、自行重复拼接 `Instructions` 或额外裁剪 Schema 字段 | 宿主传输组装与缓存刷新不受手机服务端控制，升级后需由用户重连宿主并刷新目录/本地 Skill 副本。 |
| 移动端单步往返次数本身（如多屏滚动查找或跨页多步任务） | 本提案聚焦单步上下文减负与运行时按需提示，不新增批量操作或条件滚动工具。 |
| 模型仍可能忽略提示而重复提交、误用坐标或误读页面 | 静态指引与运行时 `note`/`error.message` 均为提示，防误触硬底线仍由引擎重验、借入保护与 STOP 承担。 |

### 7.3 成本

| 对比项 | 0.98.0 基线 | 本提案实测参考稿 | 净变化 |
| --- | ---: | ---: | ---: |
| `Instructions` | 16,269 B | **5,321 B** | **−10,948 B（−67.3%）** |
| 14 工具 `Descriptions` | 14,927 B | **7,313 B** | **−7,614 B（−51.0%）** |
| 14 工具 `Schemas`（紧凑） | 28,392 B | **16,493 B** | **−11,899 B（−41.9%）** |
| `act` 单项（Desc + Schema） | 17,372 B | **9,390 B** | **−7,982 B（−45.9%）** |
| **MCP 发现总计（Go SDK，含 HTML 转义）** | **60,718 B** | **30,105 B** | **−30,613 B（−50.4%）** |
| 可选 `SKILL.md`（LF） | 21,745 B | **4,808 B** | **−16,937 B（−77.9%）** |
| **挂 Skill 合计（Go SDK）** | **82,463 B** | **34,913 B** | **−47,550 B（−57.7%）** |

（注：Go `encoding/json` 对 `<`/`>` 做 `\u003c`/`\u003e` 转义，故 Go SDK 口径比未转义紧凑 JSON `30,095 B` 多 `10 B`。）

- **运行时成本**：常规成功调用零新增字节、零额外设备 I/O、零额外锁竞争、零新日志。仅命中 §4.4 的 9 类低频信号时，在 `result v4` 末尾多 1–3 行约 `90–200 B` 英文 `note`；命中 §4.3 低频错误时 `error.message` 增加约 `30–90 B` 中文短句。
- **工程成本**：一次性同步 `internal/mcp`、`internal/engine`、`scripts/mcp-probe`、`eval/tests`、`skills/mobile-use/SKILL.md`、`docs/`、版本生成物及默认三项发布验收。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望与反向对照 |
| --- | --- |
| 发现目录、风格与体积 | `TestDiscoveryFootprint` 实测并记录逐项与总计字节；`TestDiscoveryContent`、`TestDiscoveryCatalogStyleGuards`、`TestServerInstructionsDiscovery`、`TestServerInstructionsCompatibilityInitialize` 全绿（无 CJK、无隐藏词/退役词、无数组 `type`/无 `const`、双握手一致）。 |
| 结构基线与反向对照 | `TestDiscoverySchemaStructureBaseline` 锁新结构摘要（13 工具不变，仅 `act` 为 7 分支 + 单层 `{ref,x,y}`）。反向对照：删去 `long_press`、放宽 `double_tap` 接受 `ref`、给 `{ref,x,y}` 漏写 `additionalProperties:false` 或破坏 `snap.region`/`app.query` 均必须使结构或探针用例失败。 |
| 形状与解码对照 | `TestPublishedSchemas` 覆盖 14 工具及 `act` 7 分支，显式校验 `{"ref":"n1","x":1,"y":2}`、`{"x":1}` 及 `{"type":"tap","target":{"x":1},"bubble":false}` 为 `(shape=true, admit=false)`，`{"type":"tap","target":{"x":0,"y":1},"bubble":false}`、`{"type":"tap","target":{"ref":"n1","x":1,"y":2},"bubble":false}` 与 `{"type":"tap","target":{}}` 为 `(shape=false, admit=false)`；`TestAppDescriptionExamples` 与示例解码用例通过。 |
| `result v4` 衍生 `note` 与反向对照 | 逐一覆盖全部 9 类 `note` 触发、常规调用 0 条、重放无图不触发 `crop_map`/`contact_sheet`、命中 >3 条按表序截断至 3 条、字段退回 `json v1`（含 `/wait`、`/warnings`、`/watch`、`/image` 兜底及 `/image/error` 兜底抑制 `crop_map`）的行为、`structured` 模式不写 `note`、`assertResultTextParity` 与探针 `decodeResultText` 均通过。**反向对照**：人为删去任意一条应出 `note`、多塞一条无关 `note`、颠倒 `note` 顺序、把 `note` 放到 `recovery` 之前或在 `note` 之后追加 `json v1` 行，两处解码器均必须失败。 |
| 引擎低频 `error.message` 回归 | 覆盖 §4.3 全部 15 组错误（含 `queue_full` vs `queue_timeout`、`stage=verify` vs `stage=submit`/冻结无新 O、`targetChangedError` 共享路径、`stale_screen`、`snap_region` 与 `snap_strict`），校验受控短句内容、既有 `Code`/`Details`/`Outcome` 不变及零隐私泄露。 |
| Skill 与离线宿主投影 | `TestMobileUseSkillSync` 与 `TestMobileUseSkillCounterexamples` 验证 `SKILL.md` `<= 6,000 B`、14 工具、恢复表、JSON 示例可解码与反例拦截；`eval/.venv/Scripts/python.exe -m pytest -q eval/tests` 全绿，验证锁定 `Inspect AI 0.3.295` `ToolParams` 35 处丢键白名单、全部字段旁提示存活（含 3 处新增 `minProperties`）及开关 Skill 投递。 |
| 探针包单测 | `scripts/mcp-probe` 覆盖 7 支 `act` 校验、单层 `{ref,x,y}` 破坏反例、顶层 `watch ` 行解析与 `result_v4` 全部 9 类 `note` 正反解析，并同步更新 4 份既有 `result v4` 文本测试夹具。 |

代码与文档收敛后，由主代理亲自集中执行全量验证（不委派 subagent）：
- `./scripts/generate-version.ps1 -Check`
- `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`
- `pwsh -NoProfile -File scripts/test-nonengine.ps1`
- `pwsh -NoProfile -File scripts/test-engine.ps1`
- `pwsh -NoProfile -File android-control/test.ps1`
- `eval/.venv/Scripts/python.exe -m pytest -q eval/tests`

### 8.2 实机/系统级（默认三项交付）

由主代理按 `AGENTS.md` 第 19、24、26 条亲自执行，核对目标设备序列号与对应密钥环境变量（Redmi 用 `MOBILE_USE_TEST_TOKEN_REDMI`，OnePlus 用 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，用户级优先、进程级回退；不回显、不入库，临时配置放仓库外用后删除）：

1. **同源构建与清单核验**：从同一干净实现提交执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`scripts/build-host-tools.ps1`、`scripts/build-host-tools.ps1 -VerifyOnly`，核对双清单源码提交、发行号 `0.99.0`、契约号 `72`、APK/探针 SHA-256、签名证书与新 14 工具目录指纹一致。
2. **手机单 APK 覆盖安装（保留私有数据）**：核对目标设备与签名一致后，仅用 `build/release/control.apk` 执行 `adb install -r` 同签名覆盖安装（不卸载、不清库），启动控制 App 并确认 `/health`、原接入密钥认证、虚拟屏可准入与内置 HTTP MCP 在线。
3. **Windows 探针替换与独立验证手机 HTTP MCP**：核对 `adb forward --list` 中设备服务与 HTTP MCP 双端口转发归属后，以磁盘已替换的新 `build/mcp-probe.exe` 独立进程运行 `-transport http-remote -config <仓库外临时配置路径> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both`，验证双握手入口与三协议版本（`2026-07-28` / `2025-11-25` / `2025-06-18`）、瘦身后的 `Instructions`（`5,321 B`）、14 工具描述与 7 支 `act` Schema、指纹及完整 smoke 闭环。
4. **覆盖变更行为的最小实机闭环**：经独立 MCP 客户端（`result-mode=both`）覆盖本次新增行为：
   - 核对线上 `server/discover` 与 `tools/list` 字节数及 7 支 `act` 结构；
   - 触发局部 `snap(region=...)` 验证 `result v4` 末尾输出 `note crop_map "..."` 且 `structuredContent` 不含 `note`；
   - 触发一次独立 `watch`（或 `act(watch)`）验证输出 `note contact_sheet "..."` 且探针级解码通过；
   - 触发一次短时 `wait_for` 超时验证 `note wait_timeout`（或 `wait_timeout_met`）；
   - 在受控窗口内触发至少一处 §4.3 引擎低频错误（例如打开受控页后切页，再对旧 `O` 节点调用 `snap(node=..., strict=true)` 触发 `target_changed`/`foreground_changed`，或对超预算范围调用 `inspect`），核对新受控 `error.message` 送达，并干净结束会话恢复 `can_start=true`。
5. **依赖方边界**：验证记录分开写明磁盘替换、独立探针/闭环验收与依赖方切换；外部 MCP 宿主配置、重连、目录刷新与本地 Skill 副本更新默认由用户自行处理。

### 8.3 记录

实施与验证完成后写入 `maintenance/verification/mcp-context-slimming-and-jit-hints.md`，注明是否涉及实机、实现提交 hash、构建与设备环境、脱敏命令、前后体积实测、反向对照、独立探针与最小实机闭环真实结果、以及未执行项（明确标注未执行真模型 `eval` A/B 及原因）。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 产品主线 | 守住移动端“做一步看一步”高效单步体验，暂不引入通用批量操作或独立 SDK |
| 杠杆 1–4 组合 | 杠杆 1（Schema 叶子描述压缩）+ 杠杆 2B（引擎受控 `error.message` + `result v4` 衍生 `note`）+ 轻量杠杆 3（保留 14 工具与 `act` 分支，合并 `tap`/`long_press` 并拍平 `{ref,x,y}`，保留约束关键字）+ 杠杆 4 S1（单文件 ~4.8 KB Skill 速查卡） |
| 契约与验证范围 | 不改 `/api/*` JSON 结构与 `contract_version`（维持 `72`）；不跑真模型 `eval` 对照；交付按默认三项走 |
| 提案组织 | 目录式提案，四份新发现/Skill 原文独立落盘供审阅与精确交付核对 |

### 9.2 未决

- 实施前由用户确认整份提案及随案四份参考稿原文；具体用于 §8.2 实机交付的设备（OnePlus 或 Redmi）由实施时按现场在线设备与对应测试密钥环境变量确定。无其他悬空设计项。

**草案初审处置记录**：独立只读提案审阅首轮提出 2 项阻断（探针 `result_v4.go` 缺顶层 `watch ` 解码；`note` 尾段硬边界及 `json v1` 兜底下的 oracle 隔离）、4 项重要发现（补回整屏 JPEG 缩放 1 句原则；补齐引擎 `error.message` 同类落点并移除 `openapp.go` 误引；修正 `text_submit_not_executed` 冻结无新 O 措辞；补列 `snap_test.go`、探针 4 份文本测试及 `test_discovery_projection.py` 新增 3 处 `minProperties` 断言）、3 项次要发现与 3 项细节建议，**已逐项采纳修订**并重新核对全部指标、链接与摘要，待审阅者复检收敛后呈交用户确认。

## 10. 实施顺序

1. **草案审阅与用户确认**：交由独立、只读的提案审阅 subagent 审阅及复检本目录全部五份文档，结论收敛后呈交用户确认（确认前保持“提案，未实现”，不动源码与 `docs/`）。
2. **代码与文本落地**（可按包并行）：
   - 2a：`internal/mcp/schema.go` 与 `skills/mobile-use/SKILL.md` 按随案四份参考稿落地；
   - 2b：`internal/mcp/result_text.go` 实现 `deriveResultV4Notes` 与尾段 rank 26 `note` 渲染；
   - 2c：`internal/engine` 按 §4.3 更新 15 组低频 `error.message`（共用 `targetChangedError` 与 `queueBusy`）；
   - 2d：同步迁移 `internal/mcp`、`internal/engine`、`scripts/mcp-probe`（含补齐 `watch ` 解码与 `note` oracle）与 `eval/tests` 全部单测及反向对照。
3. **版本生成与文档同步**：更新 `release/versions.json`（`0.99.0 / 72 / 105`），运行 `scripts/generate-version.ps1` 与 `-Check`，运行 `go run ./scripts/toolcatalog` 取得正式指纹，同步 §6.5 所列 `docs/`（含 `docs/mcp.md:37`）。
4. **全量测试与独立文档审计**：主代理亲自集中运行全量 Go/Android/eval 测试；提交前交由另一独立、只读文档审计 subagent 按 `AGENTS.md` 第 15 条审核全部改动 `docs/` 至 `AUDIT CLEAN`。
5. **实现提交与默认三项实机交付**：提交实现与 `docs/`（注明文档审计结论）；从同一干净提交构建双清单，完成手机单 APK 保数据覆盖安装、Windows `build/mcp-probe.exe` 替换与独立进程/最小闭环验证。
6. **提案归档**：将本目录移入 `maintenance/proposals/implemented/mcp-context-slimming-and-jit-hints/`，重写相对链接并核对断链，更新头部状态与实现提交 hash，补写 §11 与 `maintenance/verification/mcp-context-slimming-and-jit-hints.md`，单独提交归档。

## 11. 实现结果

实现提交：`1712dceaad9cb51d131d96423b9e2913a36e8c91`。实现与验证记录：[mcp-context-slimming-and-jit-hints.md](../../../verification/mcp-context-slimming-and-jit-hints.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 发现目录 V5 Instructions / V5 Descriptions / V2 Schemas 与顺序、`readOnlyHint`、风格守卫 | `internal/mcp/schema.go`（`callerGuide`、14 项 `toolDefinition` 的 `description`/`schema`）；`internal/mcp/discovery_test.go`（`TestDiscoveryContent`、`TestDiscoveryCatalogStyleGuards`、`TestPublishedSchemas`、`TestDiscoveryDropsResultV3AndObservationScreenPath` 等）、`schema_test.go`（`TestServerInstructionsAreCallerOriented`、`TestDescriptionEmbeddedJSONExamples`、`TestDiscoveryFootprint` 等） |
| 轻量杠杆 3：`act` 7 支 `anyOf`（合并 `tap`/`long_press`）与三处单层 `{ref,x,y}` 选择器，保留 `not`/`if`/`then` 等约束 | `internal/mcp/schema.go`（`act` Schema）；`internal/mcp/discovery_test.go` `TestPublishedSchemas`（含全部 `(shape=true, admit=false)` 与 `(shape=false, admit=false)` 指定样例）；`internal/mcp/schema_slimming_test.go`（其余 13 工具结构基线不变、`act` 新基线与 4 类破坏反例） |
| 探针目录守卫适配 7 支与单层选择器 | `scripts/mcp-probe/catalog.go`：`indexActBranches`（7 支、首支 `["tap","long_press"]` 顺序与双值共享映射、鸽巢去重）、新增 `checkActSelectorSchema`、`checkActSchemas`（`schemaAccepts` + `protocol.DecodeAct` 双层校验矩阵）；`scripts/mcp-probe/catalog_test.go`（`actBranchProperties` 按枚举名查找，新增 `TestActOperationSevenBranchesV2`、`TestActSelectorSingleLayerMutations`、`TestActSelectorShapeAndAdmissionMatrix`、`TestActBranchPropertiesCompatibility`） |
| 杠杆 2B-1：引擎 15 组低频受控 `error.message` | `internal/engine/`：`end.go`（借入拒绝）、`read_queue.go` `queueBusy`（`queue_full`/`queue_timeout` 分流）、`act.go`（`focusTextWithPointGuard` 两处、`actStaleScreen`、`foregroundMatches` 三处）、`text_submit.go`（`textSubmitError`、`textSubmitVerifyError`）、`text_partial.go`（默认与预算冻结、`finishTextFocusUnconfirmedTerminal`）、`retirement.go` `freezeTextLocked`、`snap_strict.go`（`snapChanged`、`snapForeground`）、`snap.go` `staleImageDisplay`、`capture.go`（`:585,1285,1499` 代次/几何消息）、`gesture.go`（`gestureStaleScreen`、`gestureNoSafeTrajectory`、`revalidateGestureTarget` 两处）、`act_target_shared.go` `targetChangedError`（`targetChangedSuffix` + `strings.HasSuffix` 去重）、`tap_scope.go`（`tapTargetChanged`、`tapNoCandidateError`、`newTapNoSafePointError` 与 `noSafeCandidateSuffix`）、`scroll.go` `newScrollNoSafeTrajectoryError`、`inspect.go`（`inspectionSource`、`inspectionTooLarge`）、`snap_region.go`（两处淘汰消息）、`app_close.go`、`app_kill.go`（仅已知播放态分支） |
| 引擎消息单测与先红后绿 | `internal/engine/error_message_slim_test.go`（新增 `TestErrorMessageSlimConstructors`、`TestErrorMessageSlimTextDefaults`、`TestErrorMessageSlimCanaryFlows`，覆盖全部 15 组、去重、隐私 canary、无反引号与 `app_kill` 未知播放态例外）及 14 份既有引擎测试文件追加精确消息断言（原有 `Code`/`Details`/`Outcome` 断言全部保留） |
| 杠杆 2B-2：`result v4` 派生 `note` 编码与 `noteFacts` | `internal/mcp/result_text.go`：`resultV4NoteFacts`、`resultV4Note`、`deriveResultV4Notes`（纯函数、表序 1..9、最多 3 条截断）、`encodeResultText`（在全部正文/块/`recovery`/未处理字段 `json v1` 之后、`end result` 之前输出 `note <kind> "<text>"`）、`renderImageV4`（新增 `facts *resultV4NoteFacts` 参数，`obs.image` 调用传 `nil`；`hasImageError` 覆盖规范 `image.error` 与 `/image/error` 兜底）、`headerToken` 返回规范标记值 |
| 测试解码器独立 oracle 与尾段硬边界 | `internal/mcp/result_text_test.go`：`canonicalResultV4NoteFacts`、`expectedCanonicalResultV4Notes`、`decodeResultV4NoteLine`、`decodeResultV4NotePayload`、`decodeResultTextV4`（循环顶部 `seenNote` 守卫、严格 `kind`/文案/顺序/数量校验、不向 `root` 写键、收尾与独立期望列表逐项精确比对）；`internal/mcp/result_text_v4_test.go` 新增 `TestResultV4DerivedNotesCropAndContactSheet`、`...Warnings`、`...QueuedAndWait`、`...TruncationAndModeBoundary`、`...FallbackSuppression`、`...DecoderRejectsTampering`；`warnings_test.go`、`snap_test.go` 迁移 |
| 探针补齐顶层 `watch ` 解码与 `note` 独立 oracle | `scripts/mcp-probe/result_v4.go`：`decodeLine` 新增 `watch ` 分支（`p.enter(12)`）与 `line == "image"` 裸行分支、`decodeWatch`（固定列序 + `protocol.ValidWatchResult` 语义终验，写入与 `act_watch` summary 一致的 8 键 map）、`canonicalNoteFacts`、`expectedResultV4Notes`、`checkResultV4Notes`、`decodeNoteLine`（`isTreeJSONString` + `decodeJSONValue` 严格解析）、`decodeResultText` 循环顶部 `seenNote` 守卫（`p.enter(26)`）；`result_modes_test.go` 新增 `TestResultV4DecodesTopLevelWatch`、`TestResultV4WatchRejectsMalformed`、`TestResultV4DecodesDerivedNotesPositive`、`TestResultV4DerivedNotesDecoderRejectsTampering`、`TestResultV4NoteOracleSuppressesImageError`，并同步 `warnings_test.go`、`snap_result_test.go`、`result_query_test.go`、`probe_test.go` 夹具与 V5 `Instructions` 短语 |
| Skill S1 单文件速查卡与离线宿主投影 | `skills/mobile-use/SKILL.md`（4,808 B LF，SHA-256 `c005bcb83c8837c416d7cb2956d65a88bb97ba2bc1c41b0197098cb1ad722339`）；`internal/mcp/skill_test.go`（`<=6,000 B` 上限、摘要、8 行恢复表、5 组反例、`prepareCall` + `protocol.Decode*` 示例解码与防空替换反例）；`eval/tests/test_discovery_projection.py`（`expected_projection_losses` 精确 35 处、4 个选择器字段 `minProperties` 剥离与紧邻提示存活、`test_model_visible_catalog` 7 支枚举、新增 `test_discovery_bundle_digest` 锁定 `d9ad253c…17c`） |
| 版本源与正式文档 | `release/versions.json`（`0.99.0` / `72` / `105` / `source_commit="aa0efad"`）与生成物 `internal/protocol/version_generated.go`、`GeneratedVersion.java`、`strings_version.xml`、`AndroidManifest.xml`；14 工具目录指纹 `d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e`（`result_parity_test.go` 与 `docs/release.md` 同步）；8 份 `docs/`（`mcp.md`、`integration.md`、`interface.md`、`release.md`、`architecture.md`、`benchmark.md`、`control-protocol.md`、`runbook.md`） |
| 审查、全量验证与默认三项发布交付 | 独立只读实现审查（`kimi-flash`）`IMPLEMENTATION_REVIEW_CLEAN`；独立只读文档审计（`deepseek-workbuddy`）首轮 3 项采纳修正后复检 `AUDIT CLEAN`（8/8 份）；主代理一次集中全量测试全绿（详见验证记录）；从干净实现提交 `1712dce` 构建双清单并 `PASS` 核验、Redmi `17efb04a` 单 APK 保数据覆盖安装、磁盘 `build/mcp-probe.exe` 替换后独立进程 `smoke` 验收 `RESULT PASS`、覆盖新增行为的线上最小闭环全部 `PASS` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案独立复审（§10.1） | **未执行（用户明确指定跳过）**。用户在实施指令后明确指示“提案审核直接越过，已经审核过了”，并已在提案送审稿确认基础上要求直接实施。符合 `process.md` §2“人可以直接指定跳过”；跳过理由写入维护提交 `aa0efad` 与实现提交 `1712dce` 的提交信息。用户额外指定的独立只读实现审查与文档审计均照常独立执行并通过。 |
| §10.4 中全量测试与独立审查/文档审计的先后次序 | **顺序微调，出口门禁不变**。提案 §10.4 表述为先集中跑全量测试、再在提交前做文档审计；实际执行为：代码与 `docs/` 收敛 → 并行执行独立只读实现审查与文档审计 → 修正收敛复检 clean → 主代理一次性集中执行全量测试脚本 → 提交实现。理由：`AGENTS.md` 第 24 条要求两份 Go 全量脚本“在代码与文档收敛后集中执行，不得反复多次重跑同一部分”，先完成两类审查可避免审查返工导致全量测试重跑；实现提交落盘前同时具备 `docs/` `AUDIT CLEAN` 与全量测试通过证据。 |
| `schema.go` 共用属性落地方式 | **实现形式不同，产物完全等价**。提案 §6.1 文字写“更新共用 `queryProperties`/`waitProperties`”，实现直接为 14 工具内嵌 `tool-schemas.json` 完整自包含 Schema 字面量（保持参考稿键顺序）并移除不再引用的 `queryProperties`/`waitProperties`/`waitDependencies` 常量。`inspect`、`wait_for`、`act.wait_for` 的 `target`/`state` 三者仍逐字节相等（`TestLiveQuerySchemaMinimum` 通过），共用提示与约束完全一致。 |
| Go SDK `tools/list` 与发现总计字节与 §7.3 参考值的差额 | **参考稿原文与哈希零偏差，SDK 封装字节实测多 `115 B`**。实测 `Instructions` `5,321 B`、`Descriptions` 合计 `7,313 B`、`Schemas` 紧凑合计 `16,493 B`、`act` 描述+Schema `9,390 B` 均与 §7.3 完全一致；`TestDiscoveryFootprint` 实测 `tools_list=24,899 B`、发现合计 `total=30,220 B`（比表内参考值 `30,105 B` 多 `115 B`），差额来自当前 `go-sdk v1.8.0` 对 5 个只读工具额外序列化 `,"idempotentHint":false`（`23 B × 5`）。§6.2 规定发现字节不设硬上限；相对基线实测 `60,718 B` 仍下降 `50.24%`（达成“腰斩以上”目标）。 |
| 探针 `p.enter` rank 细节与 `json v1` 行为 | **保持最小侵入，对齐提案 §4.4.1**。探针 `json v1` 行仍不调用 `p.enter`（§1.2 是对基线现状的描述，§4.4 未要求改变内联 `json v1` 的 rank 语义，强行加 rank 会破坏字段原位兜底）。既有 rank `1..25` 全部不变，`watch ` 用 rank `12`（与 `image`/`act_watch` 同级，`session` 为 `13`，满足发射顺序），`note` 尾段用 rank `26`（`recovery` 为 `25`）。另补齐 `line == "image"` 裸行解析以支持 `renderImageV4` 在仅有 `error` 时输出的裸 `image` 规范行。 |
| `eval` `test_model_visible_catalog` 增加 `model_visible_params` | **测试期望侧镜像宿主固定行为，Schema 与摘要不变**。V2 按参考稿使 `shell.root`、`watch.fps`、`watch.frames` 三个顶层属性不带 `description`；锁定的 Inspect AI `0.3.295` 在 `inspect_ai/tool/_mcp/_local.py:335-342` 生成工具参数时会把缺失的顶层描述回填为字段名。测试用 `model_visible_params` 仅对顶层缺失/空描述属性做同样的字段名回填后再与 mock 模型实收参数比对，保持原“`ToolParams` 投影与模型可见参数一致”判据不放宽；实现审查已逐行核实 `_local.py` 源码与影响范围仅这 3 个字段。 |
| 引擎共享消息辅助的传播范围与 #7 冻结分支的 `details.stage` | **按提案指定落点原样执行的直接结果，未暗改判据**。① `targetChangedError` 统一追加以覆盖 `act` 全部重验 `target_changed`（含 `submitFrameDisabledError`、`bubbleRelationChangedError` 等共享调用点）；`staleImageDisplay()` 除 `snap.go` 外亦被 `watch.go`、`act_watch.go`、`app.go` 等屏幕代次变化路径复用，这些同为 `stale_screen` 代次/显示变化的调用点随共享辅助一并获得 `；请先 observe 刷新页面并重新定位` 后缀（消息级一致传播，`Code`/`Details`/`Outcome` 不变）。② 提案 §4.3 #7 明确指定 `text_partial.go:201-203` 与 `retirement.go:319-320`，这两处预算冻结保留原 `details.stage`（可能为 `verify`），故预算冻结时出现 `stage=verify` 配 #7 文案的组合；已在单测精确锁定并在 `docs/interface.md:94` 如实说明。③ `tapTargetChanged()` 当前无生产调用点，仍按 #11 更新并由构造器测试锁定；非目标同码分支（`节点采集已过期`、`foreground_unknown`、`app_kill.go:423` 未知播放态、非 `focus_unconfirmed` 的“无法唯一绑定目标输入对象”/“输入已派发，但完成结果无法确认”、普通工作冲突 `device_busy`）均核实保持原句未动。 |
| 审查意见处置留痕（第 22 条） | 实现审查（`kimi-flash`）结论 `IMPLEMENTATION_REVIEW_CLEAN`，无代码修改意见；其标注“待核实”的 `TestErrorMessageSlim*` 分组归属经核实为 `G2b`（`^Test[D-I]`），并由 `scripts/test-engine.ps1` 的分组互斥/并集门禁实测通过。文档审计（`deepseek-workbuddy`）首轮 1 项重要 + 2 项次要共 3 项发现，主代理核对代码证据后**全部采纳**并完成最小修正（另顺手将同段“原句不改/不常驻”等对比措辞改为纯当前态表述），原审计者复检结论 `AUDIT CLEAN`。 |
| 真模型 `eval` 前后 A/B 对照 | **未执行**。提案非目标与 §9.1 已由用户确认不跑真模型对照；以单测、反向对照、锁定 `ToolParams` 投影测试与最小实机闭环承接验收。 |
| 外部 MCP 宿主配置、重连、目录刷新与用户本地 Skill 副本更新 | **未执行（依赖方切换由用户处理）**。按 `AGENTS.md` 第 19 条与提案 §8.2.5，本代理只完成磁盘探针替换、独立探针与独立 MCP 客户端闭环验收，外部依赖方刷新与重连由用户自行处理；验证记录已分开记录磁盘替换、独立进程验证与依赖方状态。 |
| 实机逐组触发全部错误/`note` 类型、`suite snap` 与关于页 UI 点击 | **未全部执行（最小闭环之外项）**。§8.2.4 要求的实机最小闭环覆盖项已全部实测通过（线上 7 支 `act` 与字节核对、`crop_map`、独立 `watch` 的 `contact_sheet`、`wait_for` 超时的 `wait_timeout`、一处 §4.3 引擎错误 `foreground_changed` 的双通道送达与干净结束 `can_start=true`）；其余 14 组引擎错误与其余 `note` 触发形态（如 `act_watch` 触发的 `contact_sheet`、`wait_timeout_met`、`text_prefix` 等）由单测与探针解析测试覆盖，未在真机逐组构造。`suite snap` 需单独安装合成测试 App（不在 §8.2 默认三项内），关于页 UI 版本号以 `dumpsys package`（`0.99.0`/`105`）与在用 `base.apk` SHA-256 及 `/health` 核实，未做屏幕 UI 点击。 |

---

## 附：本提案不改变的事项

- `internal/engine` 的唯一执行权威、会话与租约规则、O/P 单向消费、提交重验、单工作位与 4 类只读 FIFO（6 项、45 秒）、STOP 撤权与物理清理。
- `/api/*` 请求/响应 JSON 成员、`contract_version`（`72`）、严格 JSON 解码接纳集合、`0.98.0` 参数诊断与既有 `error.code`/`error.details`/`outcome`/`isError`/`recovery` 语义。
- 14 个工具名称、注册顺序、5 个 `annotations.readOnlyHint`、`app` 扁平根结构、`snap.region` `anyOf` 与控制同步/通知/日志/签名/私有数据边界。
- 外部 MCP 宿主配置、重连与本地 Skill 副本更新由用户自行处理的责任分工。
