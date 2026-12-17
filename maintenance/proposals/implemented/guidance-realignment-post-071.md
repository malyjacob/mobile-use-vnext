# 提案：重整 0.71.0 后的 MCP 发现指引、Schema 风格与 Skill，并修复离线评测数组查询缺陷

状态：已实现（实现提交 `3f00142f7d5fc639baa8be3490d81bfcd6cf53db`，2026-12-18）。
验证记录：[maintenance/verification/guidance-realignment-post-071.md](../../verification/guidance-realignment-post-071.md)。
基线提交：`0b651c0bf62a3c188bf6afaa195a60fd287c0ba3`（分支 `master`，`2026-12-18`）。
适用范围：手机 HTTP MCP 的 `server/discover`、兼容 `initialize`、`tools/list` 发现内容，可选英文 Skill [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)，Windows 独立探针的目录与 Schema 校验，以及主机侧离线行为评测 [eval/mobile_use_eval/scenarios.py](../../../eval/mobile_use_eval/scenarios.py)。
影响范围：`internal/mcp/`（`schema.go` 及发现/Schema/Skill/app/catalog/server 测试）、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/`（`checks.go`、`catalog.go`、`catalog_test.go`、`probe_test.go`）、`eval/mobile_use_eval/scenarios.py`、`eval/tests/test_behavior.py`、`docs/`、`release/versions.json` 及版本生成文件。
契约（`/api/*` 字段与 `contract_version`）：不改变，维持 `57`。MCP 发现说明、工具描述、`app.query` 与 `act.text` 的 Schema 写法及 14 工具目录指纹改变；严格请求解码、引擎执行语义、结果投影格式、工具集合与只读注解不变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/mcp/schema.go`、`internal/mcp/app_test.go`、`internal/mcp/discovery_test.go`、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/checks.go`、`scripts/mcp-probe/catalog.go`、`scripts/mcp-probe/probe_test.go`、`eval/mobile_use_eval/scenarios.py`、`release/versions.json`）。

---

## 0. 摘要

0.71.0 确立了“MCP 发现目录承载核心决策规则与字段语义、可选 Skill 聚焦跨工具权衡案例、Schema 保持宿主友好风格”的三层分工。此后 0.72.0–0.77.0 七个版本以局部补丁方式演进，产生了两类偏移：一是 0.74.0 只读 FIFO 排队、`diagnosis.schedule`、`app(find)` 多词数组 OR 与截断边界，以及 0.77.0 `selection_restore=uncertain` 导致整体 `outcome=uncertain` 等关键行为在部分或全部引导层缺失/失准；二是 0.75.0–0.77.0 的补丁把枚举手册照搬进 Skill 并渗入实现机制叙事，同时引入了全目录唯一的 `"type": ["string", "array"]`、原始 Unicode 空白正则 `pattern`、孤立 `"const": true` 与英文目录内的中文示例；此外，离线评测 `eval` 在 `app(find)` 传入数组 `query` 时会直接崩溃。

选定路线为统一整顿四层引导（Instructions、14 工具描述、Input Schema、Skill）回归 0.71.0 分层原则，顺带统一 Schema 方言、改用英文示例，并修复 `eval/mobile_use_eval/scenarios.py:466` 的数组查询缺陷。本提案不改变 `/api/*` 契约号、引擎业务逻辑、严格解码规则、结果投影格式、工具数量或只读注解，也不新增真模型 A/B 评测批次。

## 1. 问题

### 1.1 现象与代价

本项包含**取舍（主项：引导分层重整与 Schema 风格统一）**与**缺陷（并修：`eval` 数组查询崩溃）**：

1. **0.74.0 只读 FIFO、排队采图时机与调度诊断在发现面和 Skill 中近乎空白**。引擎已为需工作位的 `app(find)`、`app(list)`、`snap`、`watch` 提供 6 项 × 45 秒 FIFO，等待期报告 `phase=queued`，满队/超时返回不带 `blocking_operation_id` 的 `409 device_busy`（`reason=queue_full|queue_timeout`），且 `diagnose` 已输出 `diagnosis.schedule`。但现行发现说明仅指示按 `blocking_operation_id` 处理 `device_busy`，`snap`/`watch` 仍无条件宣称调用瞬间立即采图（`"the screen now"` / `"Sampling starts now"`），`diagnose` 描述完全未提 `schedule`，`SKILL.md` 也未提 `app(find)` 数组 OR 与只读排队。
2. **0.77.0 `selection_restore=uncertain` 的结果分层红线缺失且渗入实现叙事**。现行引擎规定只要出现 `selection_restore=uncertain`，即使 `write=executed, submit=not_executed`，整体 `outcome` 也是 `uncertain`（非 `partial`），且这是默认只写请求唯一输出 `text_input` 的情形。但 Instructions §9 未提只写调用和整体 `outcome=uncertain`，`act` 描述与 Skill 也未点明非 `partial`；同时 Skill §5 和 `act` 描述塞进了“Android node identity”“exact read confirms immediately”等内部实现机制说明。
3. **0.76.0 `auto_submit=false` 默认化后的残留表述与 0.72–0.73 遮挡提醒缺位**。`act` 描述与 `key.key` Schema 写 `"Do not send a second ENTER after auto_submit=true"`，遗漏“成功自动提交”前提与按钮提交；Skill §5 仍残留默认自动提交时代的草稿 `partial` 措辞；遇到 `no_safe_point`/`blocking_refs`（含滚动容器）时缺少“勿盲转坐标硬穿遮挡”的简短提醒。
4. **0.75.0 跨层复制导致 Skill 逼近硬上限**。`SKILL.md` 字节数从 0.71.0 的 `13,794 B`（LF）增至 `15,564 B`（`0.75.0` 净增 `+992 B`、`0.76.0` `+124 B`、`0.77.0` `+654 B`），距 `16,384 B` 硬上限仅剩 `820 B`；其中 `0.75.0` 在 Skill §3 插入的 `tree_change`/`visual_change` 段落（现 `SKILL.md:34-39` 共 `1,044 B`，仅第 36–37 行两条枚举定义即占 `536 B`）几乎逐字从 Instructions §8 抄入，并把 `matched_base` 改写为偏编码细节的表述。MCP 发现合计也由 `54,017 B` 增至 `56,471 B`。
5. **Schema 方言分裂与中英混排**。`app.properties.query` 引入全目录唯一的多类型数组 `"type": ["string", "array"]` 混排 `maxLength` 与 `minItems`/`maxItems`/`items`，以及含 16 个 Unicode 空白码点的 `pattern`（实测 `inspect_ai.util._json.JSONSchema` 序列化后会向模型原文吐出控制/行分隔符 `\u0085`/`\u2028`/`\u2029`/`\u3000`）；`act.text` 引入全目录唯一的 `"const": true`；`app` 描述混入全英文目录唯一的中文示例 `["微信","WeChat","com.tencent.mm"]`。
6. **缺陷：`eval` 离线评测收到合法 `app(find)` 数组查询时崩溃**。`eval/fixture/main.go` 已放行数组 `query`，但 `scenarios.py:466` 对 `query` 直接调用 `.lower()`，触发 `AttributeError` 使评测环境标为无效。

### 1.2 证据链

#### A. 发现指引、描述与 Skill 证据

| 维度 | 基线位置 | 实际内容与偏移事实 |
| --- | --- | --- |
| 0.74.0 FIFO 与错误 | [read_queue.go:70-72,161,201-210](../../../internal/engine/read_queue.go)、[schema.go:166-167,256,307,369,382,1471,1486](../../../internal/mcp/schema.go)、[SKILL.md:15,18](../../../skills/mobile-use/SKILL.md) | `queueBusy` 返回 `409 device_busy` + `details.reason=queue_full|queue_timeout` 且无 `blocking_operation_id`；入队期 `op.Phase="queued"`。Instructions §9 仅提 `blocking_operation_id`；Instructions §6 与 `snap`/`watch` 称立即采图未提排队获位后才采；`SKILL.md:15` 未提 `app(find)` 数组 OR，`SKILL.md:18` 未提只读排队。 |
| 0.74.0 `diagnosis.schedule` | [diagnose.go:14-15,123-125,219-240,382-395](../../../internal/engine/diagnose.go)、[diagnose_schedule.go:98-117](../../../internal/engine/diagnose_schedule.go)、[schema.go:1448-1452](../../../internal/mcp/schema.go) | 无参 `diagnose({})` 返回本 Agent 最近 8 条调度记录（不限当前会话起点），传 `P` 返回该项调度，超 16 KiB 时优先裁 `schedule`。`diagnose` 工具描述只列 `summary, timeline, and available error counts`，完全未提 `schedule`。 |
| 0.74.0 `app(find)` 截断与示例 | [app_query.go:124-158](../../../internal/engine/app_query.go)、[schema.go:1270](../../../internal/mcp/schema.go) | 超过 32 KiB 时截断前缀并设 `truncated=true`，`app` 描述未提示截断不能证明应用未安装；第 1270 行 `["微信","WeChat","com.tencent.mm"]` 是整份 `schema.go` 唯一中文内容。 |
| 0.75.0 / 0.75.1 树与视觉变化 | [visual_change.go:169-182](../../../internal/engine/visual_change.go)、[act.go:179](../../../internal/engine/act.go)、[capture.go:455-464,616-618](../../../internal/engine/capture.go)、[schema.go:231-236,369,405,474](../../../internal/mcp/schema.go)、[SKILL.md:34-39](../../../skills/mobile-use/SKILL.md)、[catalog_test.go:39](../../../internal/mcp/catalog_test.go)、[probe_test.go:2029-2041](../../../scripts/mcp-probe/probe_test.go)、[skill_test.go:59-61](../../../internal/mcp/skill_test.go) | `visual_change` 仅在常规树变化小、`pinch`/`double_tap` 时比较，普通树变、纯写入（`act.go:179`）、前景/几何变化（`capture.go:455-464`）、`matched_base`（`capture.go:616-618`）与无首帧虚屏（`visual_change.go:171-173`）均省略。`0.75.0` 向 `SKILL.md` 净增 `+992 B`（现 `SKILL.md:34-39` 共 `1,044 B`，第 36–37 行两条枚举定义 `536 B` 几乎逐字照搬 Instructions §8）；Instructions §8 把 `matched_base` 改为 `an empty delta matches its named full base` 且混用 `tree_change=matched_base` 写法。 |
| 0.76.0 默认不提交残留 | [requests.go:383-386,437-447](../../../internal/protocol/requests.go)、[schema.go:482,972](../../../internal/mcp/schema.go)、[SKILL.md:77,86,123](../../../skills/mobile-use/SKILL.md) | `act` 描述第 482 行、`key.key` 第 972 行与 `SKILL.md:77`（`Avoid a second submit after auto_submit=true.`）均未写“成功自动提交”前提，且第 482 行仅写 `ENTER`；`SKILL.md:86` 在 `Write executed, submit not executed` 行保留旧时代 `"For a draft..."` 语气；第 123 行 `Without submitting (auto_submit=false)` 仍像显式关闭。 |
| 0.77.0 `selection_restore` 与机制叙事 | [text_stage.go:138-140,186-195](../../../internal/engine/text_stage.go)、[docs/mcp.md:208](../../../docs/mcp.md)、[schema.go:248,489,671](../../../internal/mcp/schema.go)、[SKILL.md:79,85-86](../../../skills/mobile-use/SKILL.md) | `stage.selectionPending` 直接使 `textOverallOutcome` 返回 `uncertain`（非 `partial`），且只写请求也发布 `text_input`。Instructions §9 漏写只写与 `outcome=uncertain`；`act` 描述和 Skill 漏写“非 `partial`”并渗入 `Android node identity` / `exact read can confirm writing immediately` 内部机制描述；`act.text.target`（第 671 行）未像 `tap`/`long_press` 写明优先 `{ref}`。 |
| 0.72–0.73 触摸阻塞边界 | [docs/mcp.md:76](../../../docs/mcp.md)、[docs/interface.md:324-331](../../../docs/interface.md)、[result_parity_test.go:43-47](../../../internal/mcp/result_parity_test.go)、[schema.go:481,488](../../../internal/mcp/schema.go)、[SKILL.md:22](../../../skills/mobile-use/SKILL.md) | 缺请求动作的滚动容器/禁用控件仍可拦截触摸，`blocking_refs` 见于 `no_safe_point` 与 `no_safe_trajectory`，不能仅因 `blocking_refs` 为滚动容器就盲转坐标。现行引导未提此决策边界。 |

#### B. Schema 方言与宿主投影证据

| 位置 | 现状与影响 |
| --- | --- |
| [schema.go:1299-1311](../../../internal/mcp/schema.go)、[app_test.go:59,124-148](../../../internal/mcp/app_test.go)、[checks.go:541-543,633-653](../../../scripts/mcp-probe/checks.go)、[discovery_test.go:92-103](../../../internal/mcp/discovery_test.go) | 0.71.0 在 `app_test.go` 与探针 `checks.go` 递归禁用 `app` 整棵树的 `anyOf` 等关键字（本意是禁止根级 `kind` 矩阵），导致 0.74.0 被迫在 `app.properties.query` 使用 `"type": ["string", "array"]` 混排字符串与数组约束，并加入 16 码点 Unicode 空白 `pattern`。实测 `inspect_ai.util._json.JSONSchema.model_validate` 会丢弃 `minItems`/`maxItems` 并将原始控制/空白符（含 `\u2028`/`\u2029`/`\u3000`）原样输出到模型参数 Schema；改用属性级 `anyOf` 且去掉空白正则后，输出为纯 `anyOf: [{type:"string",maxLength:256}, {type:"array",items:{type:"string",minLength:1,maxLength:256}}]`，与 `act` 的 `anyOf` 联合及 `wait_for.query` / `inspect.query`（无空白正则，交由严格解码器拒空白）保持一致。 |
| [schema.go:735-749,1144-1156](../../../internal/mcp/schema.go)、[catalog.go:306-413](../../../scripts/mcp-probe/catalog.go)、[catalog_test.go:276,360](../../../scripts/mcp-probe/catalog_test.go)、[docs/integration.md:82](../../../docs/integration.md) | 其余 9 处单值判断均用 `"enum": [...]`（`act.operation.anyOf` 8 个动作分支 `type` + `schema.go:1151` 的 `act` 根 `not.properties.image`），仅 `act.text` 的 `then` 使用 `"const": true`。`inspect_ai` 会同时丢弃 `if`/`then`、`const` 与 `not`，因此文字约束仍须留在字段说明旁；将 `"const": true` 统一为 `"enum": [true]` 可消除全目录唯一的 `const`，同时保留比双重 `not` 更易读的 `if`/`then`。另 `catalog.go:306-413` 的 `schemaObjectAccepts` 尚未实现 `minItems`/`maxItems`/`items`/`minLength`/`maxLength`，须同步扩展以支持 `app.properties.query` 正反实例核验（保留 `const` 支路以兼容 `catalog_test.go:360` 既有夹具）。 |

#### C. 缺陷归因与同类核查（`eval` 数组查询崩溃）

- **复现路径**：在 `eval` 场景 `S07` 调用 `app` 且参数为 `{"kind":"find","query":["其他","测试应用"]}`，经 [eval/fixture/main.go:33](../../../eval/fixture/main.go) 调用真实 `protocol.DecodeApp` 校验通过，进入 [eval/mobile_use_eval/scenarios.py:466](../../../eval/mobile_use_eval/scenarios.py)。
- **根因**：`scenarios.py:466` 写 `items = APP if args.get("query", "").lower() in ("测试应用 " + APP) else ""`。当 `query` 为 `list` 时调用 `.lower()` 立即抛出 `AttributeError`，[scenarios.py:534-536](../../../eval/mobile_use_eval/scenarios.py) 置 `self.invalid = True` 并重抛异常；此外标量路径用 `"测试应用 " + APP` 拼接，跨名称与包名边界的 `"应用 org"` 也会误匹配。
- **同类核查**：已检索 `eval/` 全部 `query` 消费点（`scenarios.py:297,466,593-594`、`eval/fixture/main.go:44-66,118-128`、`mcp_client.py:496-509`、`paired.py:125`）。`wait_for` 与 `inspect` 的 `query` 契约仅接受标量字符串，且均先经过 `eval/fixture` 严格解码；仅 `scenarios.py:466` 的 `app.find` 接受数组。不存在第二处同类 `list.lower()` 崩溃。

### 1.3 为什么直觉会出错

- **“把新版本变更直接贴进 Skill 和工具描述最省事”**：结果是每版叠一层补丁，Skill 很快撞上 `16,384 B` 硬门槛，且把本该在发现目录说明的字段字典复制到 Skill，稀释了 Skill 的案例价值；同时实现细节（如节点身份算法、快路径读回）挤占了真正影响决策的红线空间（如 `selection_restore=uncertain` 导致整体 `outcome=uncertain`）。
- **“把 `app` 改成根级 `anyOf` 联合，或者把 `act.text` 改成双重 `not`”**：前者违背 0.71.0 确立的 `app` 平面根决策，会破坏只读根属性的宿主展示并混淆非生效成员容错语义；后者用 `not { required:["submit_ref"], not { ... } }` 替代 `if`/`then` 反而降低可读性，且对丢弃条件关键字的宿主并无额外收益。只将 `app.properties.query` 改为属性级 `anyOf`（保持 `app` 根和 `target` 严格扁平）并将 `act.text` 的 `const: true` 改为 `enum: [true]` 才同时兼顾可读性、一致性与宿主兼容。
- **“用 `\S` 替代 `app.query.items` 的 Unicode 空白正则”**：Go RE2（`jsonschema-go` 底层引擎）的 `\S` 只排除 ASCII 空白，不排除 `\u3000` 等全角空白；与其在 Schema 中手写 16 个原始 Unicode 码点污染模型提示，不如与 `wait_for.query`/`inspect.query` 一致，用 `minLength: 1` 挡空串、在描述中写明 `nonblank`，由 `DecodeApp` 统一做完整 Unicode 空白拒绝。

## 2. 目标与非目标

### 目标

1. **回归 0.71.0 分层原则**：MCP 发现目录（Instructions + 14 工具描述 + Input Schema）自足覆盖 0.71.0–0.77.0 的全部调用决策与输出语义；可选 Skill 专注跨工具权衡与情境表，移除照搬的字段枚举字典与内部实现叙事，将 `SKILL.md` 体积收回到 `15,000 B` 以下（远低于 `16,384 B` 上限）。
2. **补齐 0.72.0–0.77.0 引导缺口与纠偏**：准确覆盖只读 FIFO 排队（`app.find`/`app.list`/`snap`/`watch` 最多 6 项、各 45 秒）、`snap`/`watch` 获位后才采图、`phase=queued`、`queue_full`/`queue_timeout`、`diagnosis.schedule`、`app(find)` 数组 OR 与 `truncated=true` 前缀语义、`tree_change=matched_base` 业务含义与 `visual_change` 常见省略边界、`selection_restore=uncertain` 导致整体 `outcome=uncertain`（非 `partial`，且含只写请求）、`auto_submit=true` 成功前提与遮挡勿盲转坐标原则。
3. **统一英文风格与 Schema 方言**：消除发现目录中孤立的中文示例；消除全目录唯一的 `"type": ["string", "array"]`、原始 Unicode 空白正则 `pattern` 与 `"const": true`；同步迁移测试与 Windows 独立探针的专项检查。
4. **修复 `eval` 缺陷**：`scenarios.py:466` 正确支持标量与数组 OR `app(find)` 查询（且不跨名称/包名边界误匹配），以先红回归用例固定。

### 非目标

- 不改变 `/api/*` 请求/响应字段、严格解码规则、错误码、结果投影（`result v4`/`tree v5`/`inspect v3`/`shell v2`）、`contract_version`（保持 `57`）、控制同步协议或引擎行为。
- 不改变 14 个工具名称、注册顺序、`annotations.readOnlyHint` 集合、或 `app` 根对象与 `target` 的扁平设计。
- 不把窗口层、绘制顺序、兄弟顺序、Tier 1–5、像素差分公式、节点身份刷新等内部实现细节写进模型引导。
- 不新增真模型 A/B 行为评测批次，不改造 `eval` 全部 37 题矩阵，也不代用户修改外部宿主配置或本地 Skill 副本。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | 不改引导与 Schema，只修 `eval` 崩溃 | 零发现改动 | 0.74/0.77 缺口与失准继续存在；Skill 仅剩 820 B 缓冲；多类型 `type` 与原始控制符正则继续留在宿主目录 |
| R2 仅补文案，保留现行 Schema | 同步 0.74/0.77 文案并瘦身 Skill，不改 `app.query` 和 `act.text` Schema | 探针结构检查改动少 | `app.query` 仍用 `"type": ["string","array"]` 混排约束及原始 Unicode 空白正则，`act.text` 仍保留孤立 `const` |
| R3 分层重整 + Schema 方言统一 + 修 `eval`（选定） | 同步四层引导并按 0.71.0 分层去重；`app.query` 改属性级 `anyOf` 且去空白正则（`app` 根与 `target` 保持严格扁平）；`act.text` 将 `const: true` 改为 `enum: [true]` 保留 `if`/`then`；改英文示例；修 `scenarios.py:466` | 同步更新 `internal/mcp`、`scripts/mcp-probe`、`docs/` 与发布版本并完成默认三项交付 | 依赖硬编码旧 `app.query.type` 数组或旧 `const` 的第三方解析器需按新目录刷新（由探针与发布清单核验服务端一致） |
| R4 彻底重做 `app` 为根级 `anyOf` 且 `act.text` 改双重 `not` | 对 `app` 根引入 7 分支 `anyOf`，`act.text` 用双重 `not` 替换 `if`/`then` | 破坏 0.71.0 平面 `app` 结论、推高目录体积并降低 `act.text` 可读性 | 折叠根属性的宿主找不到公共字段，且会把推荐签名误读为拒绝非生效成员的新接入限制 |

**选定 R3**。用户已明确确认将发现目录与 Skill 整顿回 0.71.0 分层原则、顺带替换 `"微信"` 示例并统一 Schema 风格、纳入 `scenarios.py:466` 缺陷修复，并采用提案流程推进。若后续有真实宿主反馈对 `if`/`then` 本身报错，再单独评估移除或替换。

## 4. 判据

### 4.1 四层引导分工与内容判据

| 主题（来源版本） | Server Instructions（规则与输出语义） | Tool Descriptions（工具入口与风险） | Input Schema（参数结构与字段旁提示） | Optional Skill（跨工具权衡与情境表） |
| --- | --- | --- | --- | --- |
| 触摸阻塞（0.72–0.73） | 不展开内部层级规则 | `act`：遇到 `no_safe_point`/`no_safe_trajectory` 或 `blocking_refs`（含滚动容器或非按钮控件）时清遮挡、滚动或 `inspect`，勿盲转坐标 | 不改 | §2 补一句阻塞处理决策（覆盖 `no_safe_point`/`no_safe_trajectory`/`blocking_refs`，不出现内部层序术语） |
| `app(find)` 数组 OR 与截断（0.74） | §2 简注 `app(find)` 支持单词或数组 OR | `app`：纯英文示例 `["Mail","Email","com.example.mail"]`；补 `truncated=true` 仅返回前缀、不可断定未安装 | `app.query` 改属性级 `anyOf`（string \| array），保留 `nonblank` 与 8 KiB 说明 | §1 说明多别名可用数组 OR 一次检索 |
| 只读 FIFO 与采图时机（0.74） | §4 写清单工作位 + 四类只读（`app.find` 未命中、`app.list`、`snap`、`watch`）6 项 × 45s FIFO、其余立即 `device_busy`；§6 写清 `snap`/`watch` 获位后才采；§9 补 `queue_full`/`queue_timeout` 与 `phase=queued` | `status` 补 `phase=queued`；`app` 明确 `find` 缓存未命中与 `list` 进入只读 FIFO；`snap`/`watch` 补排队获位后才采图与 `queue_full`/`queue_timeout`（不写无条件 `"starts now"`） | `snap.reference`、`watch.reference` 同步 `"once admitted"` 采图/连拍时机 | §1 区分依赖/变更串行与四类只读可安全排队（及 `snap`/`watch` 获位后才采） |
| `diagnosis.schedule`（0.74） | 不重复细节 | `diagnose`：补 `schedule`（`{}` 返回最近 8 条跨会话调度记录，`P` 返回该项；超限时优先裁 `schedule`） | 不改 | §6 简注排查反复 `device_busy` 可看 `diagnose` 的 `schedule` |
| `tree_change` / `visual_change`（0.75–0.75.1） | §8 保留完整字段参考；统一用无前缀 `unchanged` / `detail_only` / `matched_base` 并列写法（`matched_base` 恢复“回到早先命名 full 基线、不等同于相对上个 O 未变”的业务表述；同步更新 `catalog_test.go` 与 `probe_test.go`）；简注 `visual_change` 常态省略情形（普通树变、只写文本、`matched_base`、无首帧虚屏） | `act`/`snap`/`wait_for` 保持克制，不重复整套枚举定义 | 不改 | §3 **删除照搬的枚举字典**，改为 2–3 句跨工具权衡提示并指向 MCP 指引查字段值 |
| `auto_submit=false` 默认（0.76） | §4 保持准确 | `act` 改写为 `"Do not submit again after a successful automatic submission."` | `act.key.key` 改写为 `"Avoid an extra ENTER after a successful automatic text submission."` | §5 第 77 行改写为 `"Avoid a second submit after a successful automatic submission."`；修正第 86 行 `partial` 草稿措辞；§8 改写为自然反映默认不提交 |
| `selection_restore` 与来源绑定（0.77） | §9 补：确认仅针对取证时刻；`selection_restore=uncertain`（含只写调用）使整体 `outcome=uncertain`（非 `partial`/非 `executed`）、阻塞自动提交、须保留已确认写入并检查字段与光标 | `act` 去掉 `"An exact read can confirm writing immediately"` 内部叙事；明确 `selection_restore=uncertain` 导致整体 `outcome=uncertain`（非 `partial`） | `act.text.target` 明确 `"Prefer {ref} for a known editable field"` | §5 去掉 Android node identity 与 exact read 内部叙事，保留优先 `ref`、取证时刻确认、可能短移光标；表格区分 `selection_restore=uncertain`（`outcome=uncertain`）与 `outcome=partial` |

### 4.2 Schema 风格与目录守卫判据

1. **全目录无多类型数组、无 `const`、无 CJK、无隐藏内部词**：
   - 全部 14 个工具 Schema 中，不存在数组形式的 `"type"`（如 `["string","array"]`），不存在 `"const"` 关键字；单值匹配统一使用 `"enum": [...]`。递归扫描遇到 `"properties"` 映射时须跳过属性名本身、仅递归其值子树（参照 `internal/mcp/schema_slimming_test.go:49-55`），避免把对象属性名（如 `"type"`）误判为 Schema 关键字。
   - `ServerInstructions()`、14 工具的描述与 Schema 及 `skills/mobile-use/SKILL.md` 中不含中文或全角/CJK 标点字符：判据使用 `unicode.Is(unicode.Han, r)` 及 `U+3000–U+303F`、`U+FF00–U+FFEF` 范围，不误伤既有英文排版符号（`–`/`—`/`’`/`“`/`”`/`§`），且继续排除既有内部禁词与已退役字段名。
2. **`app` 扁平边界不退化**：
   - `app` 根对象仍为固定 9 属性、`required=["kind"]`、`additionalProperties=false`，`target` 仍为 `{task_id, app}` 封闭对象。
   - 递归禁用 `allOf`/`if`/`then`/`else`/`not`/`oneOf`/`anyOf` 时，**仅精确豁免 `$.properties.query` 顶层的 `"anyOf"` 键本身**；`app` 根、`target`、其余 8 个属性、`$.properties.query` 上的其他键，以及 `query.anyOf[*]` 两个分支内部均仍严禁出现任何条件关键字。
   - `app.properties.query` 须精确为二分支 `anyOf`：分支 1 为 `{"type":"string","maxLength":256}`，分支 2 为 `{"type":"array","minItems":1,"maxItems":16,"items":{"type":"string","minLength":1,"maxLength":256}}`（不含 `pattern` 空白正则，不含多余成员）。
3. **`act.text` 约束语义等价**：
   - `if: {required:["submit_ref"]}` + `then: {required:["auto_submit"], properties:{auto_submit:{enum:[true]}}}`。
   - 对 `submit_ref` 配合 `auto_submit=true` 放行，对省略 `auto_submit` 或 `auto_submit=false` 携带 `submit_ref` 均在 Schema 与解码器两层同时拒绝；`checkActSchemas` 另显式校验 `then.properties.auto_submit` 使用 `enum:[true]` 且无 `const`。
4. **体积与基线判据**：
   - `skills/mobile-use/SKILL.md` 严格小于 `16,384 B`（且本次重整后应显著小于基线 `15,564 B`，目标 `≤ 15,000 B`）。
   - 保留 `TestDiscoveryFootprint` 字节报告，更新 `TestDiscoveryContent`、`TestDiscoverySchemaStructureBaseline`、`TestMobileUseSkillSync` 摘要基线与 `CatalogFingerprint()`。
5. **`eval` 数组查询判据**：
   - `scenarios.py:466` 对 `kind == "find"` 支持省略/`""`/`None`（全量命中）、标量 `str`（保留空格，如 `" "` 不命中，分别匹配应用名 `"测试应用"` 或包名 `APP`，不跨两者拼接边界误命中）与 `list[str]`（任一项大小写折叠命中应用名或包名；空列表 `[]` 返回未命中而非全量命中）。

## 5. 算法

本提案不改变运行时算法或执行时序，仅说明 Schema 校验、目录构建、探针验证与 `eval` 匹配逻辑：

```text
发布与目录核验（内部测试 + 独立探针）
  对全部 14 个工具：
    校验根 type="object"、additionalProperties=false、required ⊆ properties
    递归校验整棵 Schema（遇到 properties 映射时跳过属性名，仅遍历属性值子树）：
      禁止 Schema 关键字 type 为数组；禁止出现 Schema 关键字 const
      禁止隐藏内部术语与 Han / CJK 标点 / 全角字符
  对 act：
    索引 operation.anyOf 八分支；校验 text 分支 if/then 与 then.properties.auto_submit.enum==[true]（无 const）
    用 schemaAccepts 验证正反实例（含 submit_ref 缺失/false/true 组合）
  对 app：
    校验根 9 属性、kind 7 值、target 封闭 2 属性
    递归校验整棵 Schema 无条件关键字，仅豁免 $.properties.query 顶层的 "anyOf" 键本身
    校验 properties.query 恰为二分支 anyOf（string maxLength=256 | array minItems=1 maxItems=16 items string minLength=1 maxLength=256 无 pattern）
    扩展 schemaObjectAccepts 支持 minItems/maxItems/items/minLength/maxLength（字符串按 UTF-8 码点数计），
    用 schemaAccepts 验证标量、数组、空数组、空串项、超长、超项、错类型等正反实例

eval 离线场景 app(find) 匹配（scenarios.py）
  raw = args.get("query", "")
  name = "测试应用".casefold(), pkg = APP.casefold()
  若 raw 为 list：
    matched = 存在 t ∈ raw 为 str 且 (t.casefold() ∈ name 或 t.casefold() ∈ pkg)   # [] 恒为 False
  否则若 raw 为 "" 或 None：
    matched = True
  否则：
    matched = raw.casefold() ∈ name 或 raw.casefold() ∈ pkg
  返回 app find total=0|1 及对应 app_items v1 块
```

- **失败与撤销边界**：请求解码、错误码、取消包装、STOP、FIFO 排队、租约续期与 `O/P` 生命周期均由服务端既有代码承担，本提案不改变任何运行时失败分支或超时预算。
- **跨层一致性约束**：由于部分宿主（如实测的 `inspect_ai`）会丢弃 `if`/`then`、`not`、`minItems`、`maxItems`，所有依赖这些关键字的限制（`submit_ref` 需 `auto_submit=true`、`app.query` 1–16 非空白项、`act` 的 `image=true` 与 `watch` 互斥、坐标禁 `bubble`、键修饰限制）均须同时保留在紧邻字段的 `description` 中。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go) | 按 §4.1–§4.2 更新 `callerGuide`、`status`/`snap`/`act`/`app`/`diagnose`/`watch` 工具描述，以及 `act.text`、`act.key`、`app.query`、`snap`/`watch` 的 Schema 字段与说明。保持 14 工具顺序、名称与 `readOnlyHint` 不变。 |
| [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md) | 按 §4.1 重整 §1、§2、§3、§5、§6、§8：去除 §3 复制的枚举字典和 §5 实现机制叙事，补齐 0.74/0.77/0.72–0.73 决策要点与 0.76 措辞收口。 |
| [internal/mcp/app_test.go](../../../internal/mcp/app_test.go) | 调整 `requireNoConditionalApplicators`：仅豁免 `$.properties.query` 顶层 `"anyOf"` 键本身（其分支内部与 `query` 上其他键仍禁用条件关键字）；新增 `testAppQuerySchema` 精确验证 `app.properties.query` 的二分支 `anyOf`（string \| array，无 `pattern`）。 |
| [internal/mcp/discovery_test.go](../../../internal/mcp/discovery_test.go) | 更新 `TestDiscoveryContent` 摘要；新增全目录风格守卫（遍历 `properties` 时跳过属性名，禁 `"type"` 数组、禁 `"const"`、禁 `unicode.Han` 及 `U+3000–U+303F`/`U+FF00–U+FFEF`）；将 `["\t\u3000"]` 断言更新为 `(shape=true, admit=false)`，保留 `[]`/`[""]`/`["x",null]`/`[1]`/17 项/257 码点断言，并补标量 256/257 码点、标量 `" "` 及错类型 `1`/`true`/`{}` 断言。 |
| [internal/mcp/schema_test.go](../../../internal/mcp/schema_test.go)、[catalog_test.go](../../../internal/mcp/catalog_test.go)、[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)、[skill_test.go](../../../internal/mcp/skill_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[server_test.go](../../../internal/mcp/server_test.go) | 将锁死 0.75.0 重复句式的断言更新为面向语义的回归断言（覆盖 FIFO、`diagnosis.schedule`、`selection_restore=uncertain → outcome=uncertain`、无前缀 `matched_base` 业务含义、无 CJK 守卫含 `skill_test.go`、Skill 体积显著下降）；核对 `server_test.go:425-429` 对 `act` 描述的既有断言不破坏；更新结构基线、Skill 摘要与目录指纹基线。 |
| [scripts/mcp-probe/checks.go](../../../scripts/mcp-probe/checks.go)、[catalog.go](../../../scripts/mcp-probe/catalog.go)、[catalog_test.go](../../../scripts/mcp-probe/catalog_test.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go) | `checkAppSchema` 改为仅豁免 `$.properties.query` 顶层 `"anyOf"` 键，并显式校核 `app.properties.query` 的二分支 `anyOf` 与正反实例；`catalog.go` 的 `schemaObjectAccepts` 扩展支持 `minItems`/`maxItems`/`items`/`minLength`/`maxLength`（字符串按 `utf8.RuneCountInString` 计，保留 `const` 支路兼容既有夹具），`checkActSchemas` 显式校核 `then.properties.auto_submit` 为 `enum:[true]` 且无 `const`；`checkSchemas` 增加全目录（跳过 `properties` 键名）禁数组型 `type` 与禁 `const` 守卫；`catalog_test.go` 补 `schemaObjectAccepts` 扩展单测与反向破坏用例；同步 `probe_test.go:2029-2041` 的 `TestInstructionsCheck` 断言。 |
| [eval/mobile_use_eval/scenarios.py](../../../eval/mobile_use_eval/scenarios.py)、[eval/tests/test_behavior.py](../../../eval/tests/test_behavior.py) | 修复 `Scene.app` 的 `kind=="find"` 数组 OR 与分字段子串匹配（空列表 `[]` 不命中）；先写红用例覆盖数组命中、大小写包名、重复项、数组未命中、省略/空串、标量 `" "`、跨界字符串 `"应用 org"` 及经 `scene.call` 传入 `[]`/`["\t\u3000"]`/`None` 被 `fixture` 拒绝。 |
| [release/versions.json](../../../release/versions.json) 及 [generate-version.ps1](../../../scripts/generate-version.ps1) 生成物 | 版本源由 `0.77.0 / 57 / 81` 升至 `0.78.0 / 57 / 82`（保持 `contract_version=57`），冻结基线填实施前 HEAD 短 hash，运行脚本生成并 `-Check`。 |
| §6.5 所列 `docs/` | 同步版本号、14 工具目录指纹及 `app.query` `anyOf` / Schema 关键字说明。 |

### 6.2 配置与取值

- 无新增配置、环境变量、请求参数或运行时阈值。
- 发现目录继续沿用 0.71.0 确立的“无硬字节上限 + 实测体积报告 + 内容与结构双基线”；`skills/mobile-use/SKILL.md` 继续受 `16,384 B` 上限保护（本次重整后回落至 `≤ 15,000 B`）。
- 版本拟定：`release_version="0.78.0"`、`contract_version=57`（不递增，因 `/api/*` 与控制同步契约无变化）、`android_version_code=82`；若实施前基线前进则按实际版本源顺延复核。

### 6.3 日志与可观测性

不新增日志事件、响应字段或持久化状态。`TestDiscoveryFootprint` 继续输出各段实测字节；独立探针继续仅输出受控状态码、版本号、目录指纹与字节计数，不回显说明正文、树、图像或凭据。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威与严格接入（第 1、6 条） | Schema 仅作发现提示，不替代协议解码器；`app.query` 空白项校验仍由 `protocol.DecodeApp` 严格把关。 |
| O/P、FIFO 与 STOP（第 2–5 条） | 引导文案与现行引擎单工作位 + 4 类只读 FIFO（6 项、45 秒）及 STOP 撤权语义对齐，不改动锁或调度。 |
| 事实分层（第 8 条） | 显式补全 `selection_restore=uncertain` 对应整体 `outcome=uncertain`（非 `partial`），强化执行/观察/业务结果分层。 |
| 版本、文档审计与发布交付（第 13、15、19 条） | 单一版本源生成，涉及 `docs/` 走独立只读审计至 clean，主代理执行全测与默认三项交付。 |

### 6.5 契约与文档影响

- **共同契约**：不变（`contract_version=57`）。
- **需同步的正式文档**：
  - [docs/mcp.md](../../../docs/mcp.md)：§2 同步 `app.properties.query` 的属性级 `anyOf`（强调根与 `target` 仍保持扁平）与 `act.text` 的 `if`/`then` + `enum: [true]`。
  - [docs/integration.md](../../../docs/integration.md)：§2.1 第 81–82 行同步 `app` 根保持扁平仅 `query` 使用属性级 `anyOf` 及宿主可能裁剪的 Schema 关键字说明。
  - [docs/release.md](../../../docs/release.md)：同步 `0.78.0 / 57 / 82`、`source_commit` 与新 14 工具目录指纹。
  - [docs/architecture.md](../../../docs/architecture.md)、[docs/benchmark.md](../../../docs/benchmark.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[docs/interface.md](../../../docs/interface.md)、[docs/runbook.md](../../../docs/runbook.md)：仅同步发行版本值/示例 `0.78.0` 与 `versionCode 82`。

## 7. 预期效果与能力边界

### 7.1 能治什么

- 只读 MCP 发现信息的 Agent 可直接获知 0.74.0 只读 FIFO 排队、`snap`/`watch` 获位后才采图、`phase=queued`、`queue_full`/`queue_timeout`、`diagnosis.schedule`、`app(find)` 截断前缀边界，以及 0.77.0 `selection_restore=uncertain` 对应整体 `outcome=uncertain` 的处理红线。
- 加载 Skill 的 Agent 获得更精炼的跨工具权衡指南，`SKILL.md` 摆脱枚举手册复读并恢复充裕的字节余量。
- 全目录统一为单标量 `type` + `anyOf` + `enum` 风格，消除向模型吐出原始 Unicode 空白控制符的正则与英文目录内的中文示例。
- 离线行为评测 `eval` 不再因模型发送合法的数组 `app(find)` 查询而崩溃。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 宿主仍裁剪 `if`/`then`、`not`、`minItems`/`maxItems` 或缓存旧目录 | Schema 转换与刷新策略由 MCP 宿主控制；服务端只能提供规范目录并在字段说明旁重复关键限制、在服务端严格解码。 |
| 模型仍可能误判画面变化、重复提交或盲点坐标 | 文字指引不是强制护栏；本次不跑真模型 A/B，不能宣称通过率或 token 成本的量化变化。 |
| 同窗无序重叠下的物理误命中 | 0.73.0 兄弟顺序推定固有风险，引导文案只能提醒核验结果与勿盲转坐标，不能消除应用自定义触摸分发差异。 |
| `eval` 37 题矩阵未覆盖 0.74/0.75/0.77 新决策场景 | 本次仅修 `scenarios.py:466` 崩溃缺陷与回归用例，不扩写离线行为题库。 |

### 7.3 成本

- 服务端运行期零额外设备 I/O、零额外锁竞争、零额外日志与持久化。
- MCP 发现目录字节数预计与基线 `56,471 B` 持平或略增数百字节（补入 0.74/0.77 缺口并删除 0.77 内部叙事；实测字节以 `TestDiscoveryFootprint` 为准）；`SKILL.md` 预计净减约 `600–1,000 B`（从 `15,564 B` 降至 `≤ 15,000 B`）。
- 一次性的开发与发布验收成本：更新目录测试、探针校验、正式文档并走完整双清单构建与实机交付。

## 8. 验证计划

### 8.1 单元测试

先写先红用例证明问题存在，再落实现：

| 用例 | 期望 |
| --- | --- |
| 先红：`eval` 数组 `app(find)` 回归（[test_behavior.py](../../../eval/tests/test_behavior.py)） | 修改 `scenarios.py` 前，调用 `app(kind="find", query=["其他","测试应用"])` 复现 `AttributeError`（红）；修复后命中返回 `total=1`（含大小写包名如 `["OTHER","EXAMPLE.BENCH"]` 与重复项），数组未命中返回 `total=0`，省略/空串返回 `total=1`，标量 `" "` 与跨名包边界 `"应用 org"` 返回 `total=0`，直接调 `scene.app` 传 `[]` 返回 `total=0`，经 `scene.call` 传 `[]`/`["\t\u3000"]`/`None` 被 `fixture` 拒绝。 |
| 发现目录语义与风格守卫（`internal/mcp`） | 验证 Instructions、14 工具描述与 Schema 覆盖 §4.1 全部语义要点；断言全目录（跳过 `properties` 键名）无数组型 `"type"`、无 `"const"`、无 `unicode.Han` 及全角/CJK 标点、无内部禁词；`TestDiscoveryFootprint` 输出字节报告；内容摘要、结构基线与目录指纹同步更新。 |
| Schema 形状与解码对照（[discovery_test.go](../../../internal/mcp/discovery_test.go)、[app_test.go](../../../internal/mcp/app_test.go)） | `app.query` 接受标量（含 `""`、`" "`、256 码点）与 1–16 项非空字符串数组，拒绝 `[]`/`[""]`/`["x",null]`/`[1]`/17 项/数组 257 码点/标量 257 码点/错类型 `1`/`true`/`{}`，`["\t\u3000"]` 为 `(shape=true, admit=false)`；`act.text` 保持 `submit_ref` 仅配合 `auto_submit=true`；`app` 仅豁免 `$.properties.query` 顶层 `anyOf` 键，其余位置（含 `query` 上其他键和 `query.anyOf[*]` 内部）仍拒绝所有条件关键字。 |
| 探针反向对照（[catalog_test.go](../../../scripts/mcp-probe/catalog_test.go)） | 构造破坏副本：给 `app` 根加 `anyOf`、给 `app.query` 顶层加 `not` 或给 `query.anyOf[0]` 内加 `anyOf`、把 `app.query` 退回 `"type":["string","array"]`、给 `app.query.items` 加 `pattern`、把 `act.text` 的 `enum:[true]` 改回 `const:true`（经 `checkSchemas` 与 `checkActSchemas` 均应失败）、删 `act.text` 的 `if`/`then`，逐项运行专项检查均必须失败（证明去掉新守卫会漏检）。另单测 `schemaObjectAccepts` 的 `minItems`/`maxItems`/`items`/`minLength`/`maxLength` 边界。 |
| Skill 与宿主投影校验（[skill_test.go](../../../internal/mcp/skill_test.go)、`eval/tests`） | `SKILL.md` 覆盖全部 14 工具、合法 JSON 示例、无禁词与无 CJK、`len <= 15000`（且 `<= 16384`）；运行 `eval/.venv/Scripts/pytest.exe eval/tests -q` 验证全套离线测试及 `inspect_ai` 序列化通过。 |

代码与正式文档收敛后，由主代理集中执行：
- `./scripts/generate-version.ps1 -Check`
- `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`（必要时在干净导出目录避开忽略目录残留）
- `./scripts/test-nonengine.ps1`
- `./scripts/test-engine.ps1`
- `./android-control/test.ps1`（核对生成版本常量后构建/测试无回退）
- `eval/.venv/Scripts/pytest.exe eval/tests -q`

### 8.2 实机/系统级

由主代理亲自执行默认三项交付（不运行真模型 A/B）：

1. **同源构建与双清单核验**：在干净实现提交执行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；同一提交执行 `./scripts/build-host-tools.ps1` 替换 Windows 的 `build/mcp-probe.exe`，随即执行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单。确认版本 `0.78.0 / 57 / 82`、`source_dirty=false`、两端 `source_commit`、签名、SHA-256 与新 14 工具目录指纹完全一致。
2. **手机单 APK 覆盖与基础核验**：按 [AGENTS.md 第 26 条](../../../AGENTS.md) 核对目标测试手机与 `adb forward --list` 归属（不跨设备试密钥），结束旧会话后同签名执行 `adb -s <设备> install --no-incremental -r build/release/control.apk`（保留私有数据、配对与账本），启动控制 App 核对版本、Shizuku、通知、虚屏模式，确认 `/health` 返回 `0.78.0 / 57` 且 `status` 返回 `can_start=true`。
3. **Windows 新探针独立闭环**：按 [AGENTS.md 第 26 条](../../../AGENTS.md) 读取对应设备测试密钥，仅在仓库外创建临时私有探针配置（用后删除，密钥不进命令行或记录）。经 `adb forward`（`18881→18880`、`18883→18882`）用磁盘替换后的 `build/mcp-probe.exe -transport http-remote -config <临时配置> -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -result-mode <text|both|structured>` 依次验证三种结果模式，核对 `2026-07-28` 发现目录与三版本协议列表、`2025-11-25`/`2025-06-18` 兼容会话流程、14 工具描述/Schema/只读注解及最小会话闭环均为 `RESULT PASS`，并确认结束后会话释放可重新准入。
4. **交付边界**：分别记录 Windows 磁盘替换、独立进程验证与依赖方切换；依赖 Agent 的配置、重连与本地 Skill 副本更新由用户处理。

### 8.3 记录

归档时写入 `maintenance/verification/guidance-realignment-post-071.md`，注明实机范围、实现提交、构建与测试命令、先红复现结果、发现与 Skill 字节前后对照、独立文档审计结论、双清单与安装哈希、独立探针结果、未覆盖项及原因，以及提案审阅取舍记录。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 整顿范围 | 发现目录（Instructions + 14 工具描述 + Schema）与 `SKILL.md` 一并按 0.71.0 分层原则重整 |
| 示例与 Schema 风格 | `app.find` 改纯英文示例；`app.query` 改属性级 `anyOf` 且移除原始 Unicode 空白正则（保持 `app` 根与 `target` 扁平）；`act.text` 将 `const: true` 改为 `enum: [true]` 并保留 `if`/`then` |
| 配套缺陷 | 一并修复 `eval/mobile_use_eval/scenarios.py:466` 的数组 `query` 崩溃并补先红回归用例 |
| 流程与交付 | 起草提案并走独立只读提案审阅；用户已预授权审阅收敛通过后直接实施，按默认范围完成版本 `0.78.0 / 57 / 82`、正式文档审计、全测、三项实机交付、归档、远端推送与 GitHub Release 发布 |

### 9.2 未决

无独立悬项。待独立只读审阅复检收敛通过后按 §10 执行；若实施中发现需更改判据、契约或时序，先退回修订并重新确认。

## 10. 实施顺序

1. 独立只读 subagent 审阅本提案，逐项处理意见（重大修订交复检），收敛后交用户确认。
2. 用户确认后复核 `HEAD`、版本源与基线行号；先在 `eval/tests/test_behavior.py` 写出先红数组查询复现用例并验证失败，再修复 `scenarios.py:466` 转绿。
3. 可并行推进三项改动：① `internal/mcp/schema.go` 及 `internal/mcp/*_test.go`；② `skills/mobile-use/SKILL.md` 及 `skill_test.go`；③ `scripts/mcp-probe/{checks,catalog,catalog_test,probe_test}.go`。完成后跑定向测试与反向对照，核对 `inspect_ai` 序列化输出与字节报告。
4. 更新 `release/versions.json` 为 `0.78.0 / 57 / 82` 并执行 `scripts/generate-version.ps1` 与 `-Check`，同步 §6.5 所列 `docs/`。
5. 由独立只读文档审计 subagent 审核变更涉及的 `docs/`，处理发现项并复检至 clean。
6. 代码与文档收敛后，主代理集中执行 ARM64 交叉编译、`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1` 与 `eval` pytest；确认全绿后提交实现与正式文档（提交说明注明文档审计结论；此时提案仍保持 `提案，未实现`）。
7. 在干净实现提交按 §8.2 完成双清单构建核验、手机单 APK 覆盖、Windows 探针替换与双端口独立进程闭环验证。
8. 实现提交落盘并完成验证后，另行提交归档：将本提案移入 `maintenance/proposals/implemented/` 并重写相对链接，更新头部状态与实现提交 hash、补写 §11 与 `maintenance/verification/guidance-realignment-post-071.md`，按需更新 `maintenance/status.md`。

## 11. 实现结果（归档时补写）

实现提交：`3f00142f7d5fc639baa8be3490d81bfcd6cf53db`（`3f00142`）。实现与验证记录：[guidance-realignment-post-071.md](../../verification/guidance-realignment-post-071.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 四层引导回归 0.71.0 分层原则（0.72–0.77 缺口补齐与去重） | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（Server Instructions + `status`/`snap`/`act`/`app`/`diagnose`/`watch` 描述与 Schema 字段说明）；[skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)（去除复制枚举字典与内部机制叙事，体积由 `15,564 B` 降至 `13,584 B`，LF）。 |
| 纯英文示例与全目录 Schema 方言统一 | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（`app.find` 改用 `["Mail","Email","com.example.mail"]`；`app.properties.query` 改属性级二分支 `anyOf` 并移除原始 Unicode 空白正则；`act.text` 的 `then.properties.auto_submit` 由 `const: true` 改为 `enum: [true]`；`app` 根与 `target` 保持严格扁平）。 |
| `internal/mcp` 语义、风格、CJK 与基线守卫 | [internal/mcp/app_test.go](../../../internal/mcp/app_test.go)、[discovery_test.go](../../../internal/mcp/discovery_test.go)、[catalog_test.go](../../../internal/mcp/catalog_test.go)、[schema_test.go](../../../internal/mcp/schema_test.go)、[skill_test.go](../../../internal/mcp/skill_test.go)、[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)（14 工具指纹更新为 `55dafed6b0eb89d7cd6973f7ebfd24d04a377f96449e9f1837ea7ec0669ffe8c`）。 |
| Windows 独立探针方言、`app.query` 与反向对照守卫 | [scripts/mcp-probe/catalog.go](../../../scripts/mcp-probe/catalog.go)（扩展 `schemaObjectAccepts` 支持 `minLength`/`maxLength`/`minItems`/`maxItems`/`items`，`checkActSchemas` 显式核验 `enum: [true]` 且禁 `const`）、[checks.go](../../../scripts/mcp-probe/checks.go)（全目录禁数组型 `type` 与 `const`，`app` 仅精确豁免 `$.properties.query` 顶层 `anyOf` 键并实例校核 `app.query`）、[catalog_test.go](../../../scripts/mcp-probe/catalog_test.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go)。 |
| 离线评测 `eval` 数组 `app(find)` 缺陷修复（先红后绿） | [eval/mobile_use_eval/scenarios.py](../../../eval/mobile_use_eval/scenarios.py) 与 [eval/tests/test_behavior.py](../../../eval/tests/test_behavior.py)（`test_app_find_array_and_scalar_matching`）。 |
| 版本源、生成常量与正式文档同步 | [release/versions.json](../../../release/versions.json)（`0.78.0 / 57 / 82 / 0b651c0`）、`generate-version.ps1` 生成物及 8 份 `docs/`；独立只读文档审计首轮修正 `docs/interface.md:76` 及两处顺位表头后复检 `CLEAN`。 |
| 默认三项发布交付与线上验收 | 同源干净提交 `3f00142` 构建并核验双清单；OnePlus `PKR110` 同签名覆盖安装 `0.78.0 / 82`（保留私有数据）；磁盘替换 `build/mcp-probe.exe` 并经双端口转发完成 `text`/`both`/`structured` 三模式独立验证 `RESULT PASS`。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案独立审阅（4 项必须修正 + 5 项建议 + 2 项微调） | 全部采纳并经复检通过：包括 `scripts/mcp-probe/catalog.go` 扩展 `schemaObjectAccepts` 支持字符串/数组长度关键字（并保留 `const` 支路兼容既有用例）、精确收窄 `app` 豁免为 `$.properties.query` 顶层 `anyOf` 键、全目录遍历跳过 `properties` 键名、精确 CJK Unicode 范围、同步 `probe_test.go:2029-2041` 与 `checkActSchemas` 双层拦截 `const: true` 等。 |
| 正式文档审计附带顺修（`docs/interface.md:76,251,867`） | 独立只读文档审计发现 `docs/interface.md:76` 对 `error.details.dispatch` 的既有表述滞后（仍写“固定三键”，与同文档第 442 行及代码矛盾），以及第 251/867 行表头顺位略旧；已按最小修正同步并复检 `CLEAN`。不改变接口契约。 |
| 发现目录实测净增幅（`+1,601 B`） | 提案 §7.3 预估发现目录与基线 `56,471 B` 持平或略增数百字节；实际补齐 0.74.0 只读 FIFO/排队采图/`diagnosis.schedule`/`app(find)` 截断与 0.77.0 `selection_restore=uncertain` 红线后，`TestDiscoveryFootprint` 实测 `58,072 B`（`instructions=18,297 B`、`tools_list=39,775 B`），同时 `SKILL.md` 由 `15,564 B` 净减 `1,980 B` 至 `13,584 B`（低于 0.71.0 基线 `13,794 B` 及 `15,000 B` 目标）。发现目录本身无硬字节上限，完整覆盖 §4.1 全部规则。 |
| 真模型 A/B 评测与依赖方宿主切换 | 提案 §2/§8.2 明确不纳入真模型 A/B 批次；依赖 Agent 的配置、重连与本地 Skill 副本刷新按规则由用户自行处理。 |

---

## 附：本提案不改变的事项

- 设备引擎对会话、租约、工作位、FIFO 队列、O/P、输入授权、STOP 与收尾的唯一权威。
- `/api/*` 请求/响应字段、严格 JSON 解码规则、错误码、`contract_version`（保持 `57`）与控制同步协议。
- 14 个工具名称、注册顺序、`annotations.readOnlyHint` 集合与 `result v4`/`tree v5`/`inspect v3`/`shell v2` 投影格式。
- `app` 根对象与 `target` 的扁平结构及非生效成员容错规则。
- 固定 uiautomator / applist 制品、日志白名单、恢复账本格式与消息隐私边界。
