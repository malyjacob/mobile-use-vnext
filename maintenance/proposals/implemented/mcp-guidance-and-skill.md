# 提案：重构 MCP 全局指引与 14 工具描述并新增英文配套 Skill（0.57.0，契约 45）

状态：已实现（实现提交 `3030b0254390cc14aaaa1e3ce73e175ce908bc61`，`2026-12-07`）。实现与验证记录：[mcp-guidance-and-skill.md](../../verification/mcp-guidance-and-skill.md)。
基线提交：`00c522bf96a0ef1916911c19db15f620ad1b3dbb`（分支 `master`，`2026-12-07`）。
适用范围：MCP 服务发布的英文 `serverInstructions`、14 个公开工具的 `description` 与入参 Schema 字段 `description`、仓库内置英文配套 Skill（`skills/mobile-use/SKILL.md`）、MCP/探针单测门禁、配套正式文档及 `0.57.0` 发布交付。
影响范围：`internal/mcp/{schema.go,schema_test.go,result_parity_test.go,skill_test.go}`、`skills/mobile-use/SKILL.md`、`scripts/mcp-probe/probe_test.go`（核对指令关键词断言）、`release/versions.json` 及 4 个生成版本文件（`internal/protocol/version_generated.go`、`android-control/app/src/main/java/com/mobileuse/vnext/GeneratedVersion.java`、`android-control/app/src/main/res/values/strings_version.xml`、`android-control/app/src/main/AndroidManifest.xml`）、`README.md`、`docs/{mcp.md,integration.md,quickstart.md,release.md,architecture.md,control-protocol.md,interface.md,runbook.md}`。
契约（`/api/*` 字段与 `contract_version`）：不改变（`/api/*` 请求/响应字段、严格 JSON 解码、入参 Schema 结构关键字、`/v1/control/sync` 协议与 `contract_version=45` 全部保持不变；仅刷新 MCP 发现文本、工具目录 SHA-256 指纹与发行号 `0.56.0 → 0.57.0`、`android_version_code 58 → 59`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[schema.go](../../../internal/mcp/schema.go)、[schema_test.go](../../../internal/mcp/schema_test.go)、[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)、[catalog_test.go](../../../internal/mcp/catalog_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[app_transfer.go](../../../internal/engine/app_transfer.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go)、[versions.json](../../../release/versions.json)）。

---

## 0. 摘要

实际使用表明，Agent 在操作 `mobile-use-vnext` 的 14 个 MCP 工具时存在 7 类高频不良姿势与踩坑（`act`+`snap` 与全量 `act(image=true)` 两极分化、`inspect` 无参查整树、`observe(full=true)` 反复滥用、用 `shell` 绕过 `app`/`act`、误把虚拟屏初始黑屏当故障、遇登录/人机验证死磕而不用 `handoff` 请主屏用户解围、未主动用 `keepalive` 致租期过期），同时现有 Schema 字段说明存在多处格式缺失与语义偏差。本提案选定**路线 A（双层互补，全英文）**：在不改 `/api/*` 契约与任何 Schema 结构的前提下，按明确的“三层总宗旨 + 4 组 14 工具唯一宗旨 + Single Home 纪律”重构 MCP `serverInstructions` 与 14 工具/字段描述（适度放宽发现字节预算），并新增仓库标准英文 Skill（`skills/mobile-use/SKILL.md`）承载端到端实战剧本与反模式清单；同时以 `0.57.0`（契约 `45`）完成 APK 覆盖安装、定向实机闭环与 Windows 探针替换验证。本提案明确**不改**任何 `/api/*` 字段、引擎逻辑、错误码、`result v4`/`tree v5` 语法、Schema 结构关键字或新增 MCP `prompts`/`resources` 协议面。

---

## 1. 问题

### 1.1 现象与代价

在当前基线（`0.56.0` / 契约 `45`）上，实跑 `go test ./internal/mcp -run TestDiscoveryByteBudget -v` 测得发现面现状：
- `instructions = 2,066 B`、`tools_list = 14,998 B`（`descriptions = 6,665 B`、`schemas = 7,289 B`）、`total = 17,064 B`；
- `tools_list` 距离硬上限 `toolsListByteBudget = 15,000 B` 仅余 **2 B**，`total` 距离 `baselineDiscoveryBytes = 17,500 B` 仅余 `436 B`。

契约 35 瘦身后，当前发现文本高度压缩为“协议机制与报错恢复速查”，缺少**任务导向的使用姿势与跨工具分工**，在实际使用中引发以下可观测痛点：

1. **图像策略两极分化**：Agent 要么频繁 `act` 后再盲跟一次 `snap`（多 1 次设备 I/O 与模型轮次），要么得知 `act` 可带图后每次 `act` 都传 `image=true`（每轮注入 JPEG，增大延迟与上下文成本）。
2. **`inspect` 无参查整树**：Agent 直接调用 `inspect({"reference": O})`，一次倾倒高达 `128 KiB` 的 `detailed` 整树进入上下文，而非传 `node` 或 `query` 局部窄化。
3. **`observe(full=true)` 反复滥用**：Agent 在 `base` 未丢失且前一步 `act`/`app`/`wait_for` 已返回有效 `O` 的情况下仍多次显式传 `full=true`，或误以为 `full=true` 比默认 delta 更“新”或更“全”。
4. **用 `shell` 绕过 `app` 与 `act`**：Agent 无视 `app` 生命周期工具，直接通过 `shell` 执行 `am start`、`monkey`、`am force-stop`、`pm list` 或 `input`（且 `shell` 默认跑在 display 0 主屏，破坏虚拟屏隔离与所有权对账）。
5. **把 `start({})` 后的虚拟屏黑屏/空白当成故障**：虚拟屏会话新建时默认无应用运行（`fg=none`、空树/黑屏），Agent 误判为显示异常并触发无意义的 `snap`/`observe(full=true)`/`diagnose` 或结束重启。
6. **遇登录、验证码、人机校验或敏感确认时死磕**：Agent 在虚拟屏上反复点击/输入受保护或人工环节，未利用 `keepalive` + `app(handoff)` + `notify` 将窗口带状态移交手机主屏请用户处理后再 `app(claim)` 取回。
7. **租期过期引发会话撤销（`session_expired`）**：Agent 忽略“只读工具与思考间隔不续租、写操作仅保底续至 `>=2 min`”的现实，在长推理、连续只读排查或等待用户操作前未主动调用 `keepalive(duration_minutes=...)`。
8. **附加高频静态误用（`422 invalid_request` / 方向反置 / 字段歧义）**：传显式 `null` 触发严格 JSON 拒绝；误用坐标 `{x,y}` 放弃 `{ref}` 的 `bubble`/重验恢复；`scroll.direction` 把 `down` 理解成“手指向下划”；`text=""` 清空未配 `auto_submit=false` 误发 ENTER；`app(open)` 错把包名填到顶层 `app` 而非 `target.app`；`app.restore_foreground` 文案与引擎实际行为语义偏差。

### 1.2 证据链

以下所有断言均已在基线 `00c522bf96a0ef1916911c19db15f620ad1b3dbb` 逐行核实：

| 痛点 / 事实 | 基线源码与测试落点 | 核实结论 |
| :--- | :--- | :--- |
| **预算触顶** | [schema_test.go:23-24](../../../internal/mcp/schema_test.go#L23-L24)、[schema_test.go:468-510](../../../internal/mcp/schema_test.go#L468-L510) | `baselineDiscoveryBytes = 17500`、`toolsListByteBudget = 15000`；实测 `instructions=2066 B`、`tools_list=14998 B`（仅剩 2 B）、`total=17064 B` |
| **全局指引缺使用姿势与虚拟屏心智** | [schema.go:33-44](../../../internal/mcp/schema.go#L33-L44) | `callerGuide` 未提及虚拟屏初始空白/黑屏（`fg=none`）正常、未区分 `app`/`act`/`shell` 边界、未建立图像按需策略（默认纯树 / 预期看图 `act(image=true)` / 事后静态 `snap` / 连续动态 `watch`）、未说明 `keepalive` 主动保活时机、未提 `handoff`+`notify`+`claim` 人机协作流、未提优先 `{ref}`、未提禁显式 `null` 与 `tree v5` 省略角色/delta 符号 |
| **`start` 缺虚拟屏初始态说明** | [schema.go:61-70](../../../internal/mcp/schema.go#L61-L70) | 仅写返回初始树、屏幕尺寸和 `O...`，未说明 `mode=virtual` 初始 `fg=none` 空屏属正常且下一步应调用 `app` |
| **`observe` / `wait_for` 缺 `full=false` 引导** | [schema.go:90-120](../../../internal/mcp/schema.go#L90-L120)、[schema.go:140-187](../../../internal/mcp/schema.go#L140-L187) | `observe` 仅写 `Use full=true if a delta base is missing`，`wait_for.full` 仅写 `Force a full tree instead of delta`，均未说明 delta 已含完整变化、服务端会自动回退 full，且 `act`/`app`/`wait_for` 已自带新 `O` |
| **`act` 图像/方向/清空/格式盲区** | [schema.go:189-334](../../../internal/mcp/schema.go#L189-L334)、[interface.md:306-313](../../../docs/interface.md#L306-L313) | `act.image` 仅写 `Attach a post-action screenshot.`（未说明按需使用、勿每次开启）；`target.ref` 与 `container.ref` 无 `description`（未注明 `"n<ref>"`）；`direction` 仅写 `Viewport scroll direction.`（未明确 `down` = 浏览下方内容 / 手势上滑）；`text` 字段描述（`schema.go:319`）仅写 `"" clears the field` 未提醒清空需 `auto_submit=false`；未强调优先 `{ref}` |
| **`inspect` 放任无参查整树且缺字段描述** | [schema.go:336-362](../../../internal/mcp/schema.go#L336-L362)、[interface.md:622-624](../../../docs/interface.md#L622-L624) | 描述仅在 `inspection_too_large` 后才提窄化，未前置“始终优先指定 `node` 或 `query`”；`node` 与 `query` 均无 `description` |
| **`keepalive` 缺调用时机说明** | [schema.go:364-385](../../../internal/mcp/schema.go#L364-L385) | 仅写覆写语义与错误码，未说明在长推理、多步只读或 `handoff`/等待用户操作前主动延长租期 |
| **`app` 缺人工交接剧本且 `restore_foreground` 文案偏差** | [schema.go:409-488](../../../internal/mcp/schema.go#L409-L488)、[app_transfer.go:778-812](../../../internal/engine/app_transfer.go#L778-L812) | `app` 未说明 `handoff` 可用于把登录/验证码/人机校验交给主屏用户；`schema.go:414,419` 虽写 `open` 用 `target.app`，但缺少“勿误填顶层 `app`”的显式警示且 `app.app` 字段描述（`schema.go:449`）未标明仅限 `list`；L472 `restore_foreground` 写作 `Best-effort restore previous foreground app.`，而 `restoreHandoffForeground` 实际逻辑是：等待后若主屏未被其他无关应用占用，则尽力将**本次交还的任务（`landed.TaskID`）**切到主屏前台 |
| **`shell` 未封堵绕过 `app`/`act` 且未说明保留 `O`** | [schema.go:506-537](../../../internal/mcp/schema.go#L506-L537)、[interface.md:688-690](../../../docs/interface.md#L688-L690) | 反而示例 `tools like input default to display 0, so pass -d <display_id>`，容易诱导 Agent 用 `shell` 绕过 `app`/`act`；未注明 `shell` 不消耗也不产出新 `O` |
| **`notify` / `status` / `diagnose` / `snap` / `watch` 差异化定位偏弱** | [schema.go:71-88,121-138,489-504,538-586](../../../internal/mcp/schema.go#L71-L88) | `notify` 未点明配合 `handoff` 请求用户协助的场景；`snap` 未对比 `act(image=true)` 与 `watch`；`diagnose` 未强调仅排障时用 |
| **结构冻结基线、指纹与发现门禁** | [schema_slimming_test.go:13-61](../../../internal/mcp/schema_slimming_test.go#L13-L61)、[catalog_test.go:27-74](../../../internal/mcp/catalog_test.go#L27-L74)、[result_parity_test.go:672-690](../../../internal/mcp/result_parity_test.go#L672-L690)、[catalog.go:59-79](../../../internal/mcp/catalog.go#L59-L79)、[checks.go:282-299](../../../scripts/mcp-probe/checks.go#L282-L299)、[probe_test.go:2086-2106](../../../scripts/mcp-probe/probe_test.go#L2086-L2106) | `TestDiscoverySchemaStructureBaseline` 剥离 `properties`/`oneOf`/`not` 下全部字段 `description` 后计算结构摘要 `4cb4cc65faf77577814fc61701de570bc046de2d402058f37b4685ba5271befa`（只改字段描述不改变该基线，且禁止根级 Schema `description`）；`catalog_test.go:27-74` 独立锁定 `ServerInstructions()` 必含 `hint=wait_for`、`change=matched_base`；`schema_test.go:92-111` 对全小写发现文本做子串禁词检查（禁用 `tier`/`quality`/`unstable`/`shifted` 等）；`CatalogFingerprint()` 唯一源码硬编码基线在 `result_parity_test.go:673` |
| **文档发行号分布与脏树门禁** | [docs/release.md:30-40](../../../docs/release.md#L30-L40)、[docs/architecture.md:330](../../../docs/architecture.md#L330)、[docs/control-protocol.md:38](../../../docs/control-protocol.md#L38)、[docs/interface.md:467](../../../docs/interface.md#L467)、[docs/runbook.md:55](../../../docs/runbook.md#L55)、[scripts/release-apk.ps1:76-80](../../../scripts/release-apk.ps1#L76-L80) | 全仓 `docs/` 共有 5 处引用当前发行号/versionCode（上述 5 文档）；`scripts/release-apk.ps1` 按 `git status --porcelain` 判脏，未跟踪文件也会阻断正式发布构建，因此提交 1 须纳入保持 `提案，未实现` 状态的本提案文件 |

### 1.3 为什么直觉会出错

1. **为什么不能“只靠在旧文案末尾补丁式追加 7 条警告”？**
   - 直接打补丁会把全局指引和工具描述变成散乱流水账，产生多处重复提醒，稀释大模型注意力；必须先确立“三层总宗旨 + 14 工具唯一宗旨 + Single Home 纪律”，先清分职责再成文。
2. **为什么不能“把所有使用姿势全移进 Skill，MCP 端保持现状不动”？**
   - 手机端直连宿主（如 RikkaHub）与大量通用 MCP 客户端不支持加载仓库 Skill；如果 MCP 端不补齐核心使用姿势，裸连用户仍会持续撞上这 7 个坑。
3. **为什么不能“把所有规则全塞进 `serverInstructions`，工具描述继续极简”？**
   - 仓库既有实测（见 [signal-precision-schema-slimming-and-diagnostics.md](signal-precision-schema-slimming-and-diagnostics.md) §1.3 #3）已证明部分 MCP 宿主会忽略或弱化 `serverInstructions` 只注入 `tools/list`。必须在关键工具描述中保留 1 句级防呆锚点。
4. **为什么不能为了“瘦身”删除 Schema 中的 `properties`/`enum`/`oneOf`/`not`？**
   - 修改入参 Schema 结构会打破 `TestDiscoverySchemaStructureBaseline` 并引入跨宿主兼容性风险；本提案定位为纯引导与说明层改造，必须严守 Schema 结构零改动。
5. **为什么 `app(handoff)` 的 `restore_foreground` 不能写成“恢复之前的前台应用”？**
   - [app_transfer.go:797-808](../../../internal/engine/app_transfer.go#L797-L808) 证实：若主屏当前已被用户切去其他无关应用（`foreground.Package != landed.Package`），`restoreHandoffForeground` 直接放弃聚焦以不打断用户；否则才尝试把**本次交还的任务（`landed.TaskID`）**拉到主屏前台。原有描述会误导 Agent 以为它是“把主屏切回旧应用”。

---

## 2. 目标与非目标

**目标**：
1. **建立清晰的“三层总宗旨 + 4 组 14 工具唯一宗旨 + Single Home”文案架构**，在英文发现文本中彻底消除流水账与机械复述。
2. **完整覆盖用户实测的 7 大核心场景 + 附加高频参数陷阱**：
   - 图像按需策略（默认纯树 / 预期需看图 `act(image=true)` 或 `wait_for(image=true)` / 事后静态 `snap` / 连续动态 `watch`）；
   - `inspect` 始终优先 `node`/`query` 窄化、避免无参查整树；
   - `observe`/`wait_for` 默认 `full=false`、仅丢失 `base` full 树时用一次 `full=true`、常规交互后不冗余调 `observe`；
   - `app`/`act` vs `shell` 严格职责禁区（禁 `am start`/`monkey`/`am force-stop`/`pm list`/`input` 绕道）且注明 `shell` 保留当前 `O`；
   - `start` 虚拟屏初始空白/黑屏（`fg=none`）正常心智与冷启动接 `app`；
   - 人机协作脱困流（登录/验证码/人机验证/支付：`keepalive` → `app(handoff)` → `notify`/告知用户 → 完成后按需 `app(claim)`）并修正 `restore_foreground` 字段描述；
   - 主动 `keepalive` 保活时机与覆写式提醒；
   - 严格 JSON 无显式 `null` / 优先 `{ref}` / `n<ref>` 格式 / `scroll.direction` 语义 / `text=""` 清空配 `auto_submit=false` / `app` 顶层 `app` 与 `target.app` 区分 / `tree v5` 省略角色与 delta 符号速查。
3. **严守零契约/零结构破坏**：`TestDiscoverySchemaStructureBaseline` 摘要保持原值 `4cb4cc65faf77577814fc61701de570bc046de2d402058f37b4685ba5271befa` 不变，`contract_version` 保持 `45` 不变。
4. **适度放宽并重新钉死发现字节预算**：`toolsListByteBudget` 放宽至 `20,000 B`、`baselineDiscoveryBytes` 放宽至 `25,000 B`（最终定稿控制在合理体量并留有少量维护余量，防止后续无序膨胀），同步更新 `TestCatalogFingerprintBaseline` 与 `schema_test.go` 关键词/禁词门禁。
5. **新增仓库标准英文配套 Skill**：创建 `skills/mobile-use/SKILL.md`（标准 YAML frontmatter `name`/`description` + 任务导向 Playbook、决策树、反模式对照表与紧凑输出读解示例），并新增 Go 单测 `internal/mcp/skill_test.go` 验证 Skill 与当前 14 工具目录及契约禁词同步不漂移。
6. **同步正式文档并通过独立只读文档审计**：更新 `README.md`、`docs/mcp.md`、`docs/integration.md`、`docs/quickstart.md`、`docs/release.md`，并同步其余 4 处发行号引用（`docs/architecture.md`、`docs/control-protocol.md`、`docs/interface.md`、`docs/runbook.md`）。
7. **完成 `0.57.0` 发布交付**：递增 `release/versions.json` 至 `0.57.0` / 契约 `45` / `android_version_code=59`，生成版本文件，构建核验手机 APK 并覆盖安装、执行定向实机闭环验证、构建替换 Windows `build/mcp-probe.exe` 并经双端口转发独立验证手机 HTTP MCP。

**非目标**：
- 不新增、重命名、拆分或合并任何 MCP 工具（保持固定 14 工具）；
- 不修改任何 `/api/*` 请求/响应字段、严格 JSON 解码器、错误码、枚举值、默认值或 Schema 结构关键字；
- 不修改 `internal/engine`、`internal/observation`、`internal/protocol`（生成版本常量除外）、`internal/android`、`android-control` 业务代码或 `third_party/uiautomator/` 制品；
- 不新增 MCP `prompts` 或 `resources` 协议能力；
- 不修改 `result v4`、`tree v5`、`inspect v3`、`shell v2` 文本格式规范；
- 不执行全量测试脚本（`scripts/test-nonengine.ps1` / `scripts/test-engine.ps1`）——用户已明确本次仅做必要的定向测试与定向实机闭环验证。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| :--- | :--- | :--- | :--- |
| **R1 什么都不做** | 维持现有 `17,064 B` 发现文本，不新增 Skill | 零改造成本 | 7 类高频踩坑持续发生：Agent 反复乱用 `act+snap`、无参 `inspect` 爆上下文、反复 `observe(full=true)`、用 `shell` 绕过 `app`、误报黑屏故障、登录死磕与租期过期 |
| **R2 路线 A：双层互补（已选定）** | 重构 MCP `serverInstructions` + 14 工具/字段英文描述（放宽预算至 `<=20 KB / <25 KB`、Schema 结构零改动）+ 新增仓库英文配套 Skill `skills/mobile-use/SKILL.md` 与同步单测，走 `0.57.0` 发布交付 | 发现底座增加约 3–6 KB（约 800–1,500 tokens，仍远低于旧基线 40 KB）；多维护一份 `SKILL.md`（由单测防漂移） | 若文案缺乏清晰宗旨可能变散乱——通过 §4 的三层总宗旨、14 工具宗旨与 Single Home 规则约束 |
| **R3 路线 B：仅优化 MCP 内置引导层** | 只改 `internal/mcp/schema.go` 与文档，不建 Skill | 无 Skill 维护项 | 受限于 `tools/list` 形态，无法给重度 Agent 宿主提供完整的端到端组合剧本、决策树与反模式对照示例 |
| **R4 路线 C：MCP 极简兜底 + 重度内容全放 Skill** | MCP 端维持紧凑只补几条底线红线，主要姿势全进 `SKILL.md` | MCP 常驻字节最小 | 手机端 RikkaHub 等无 Skill 宿主或裸连客户端仍会在部分高频场景踩坑 |

**选定理由**：用户已明确拍板 **R2（路线 A）**，全英文，并附带 `0.57.0` 发布交付。该路线兼顾无 Skill 宿主的开箱可用性与重度 Agent 宿主的按需深度指导，同时零破坏 `/api/*` 契约。

---

## 4. 判据

### 4.1 三层总宗旨与职责边界（Single Home 规则）

| 层级 | 唯一宗旨 | 准入内容 | 禁止内容 |
| :--- | :--- | :--- | :--- |
| **Layer 1：`serverInstructions`** | 建立全局心智模型与跨工具决策原则 | ① 虚拟屏/主屏会话初始态、租期与主动保活、收尾规则；<br/>② 跨工具选型法则（工具 4 组分工、`app`/`act` vs `shell` 禁区、图像按需策略、等待与局部 `inspect`、默认 `delta`、人机协作脱困流）；<br/>③ 共享语法（`O`/`P`、严格 JSON 无 `null`、树/delta/obs 信号与统一恢复口令） | 单工具完整参数表、分支枚举明细、内部实现术语 |
| **Layer 2：14 工具 `description` + 字段 `description`** | 单工具契约与现场防呆 | 统一三段节奏：**定位与适用/禁用边界 → 关键参数与默认陷阱 → 副作用与恢复出口**；仅在核心入口保留 1 句级防呆锚点（兼容忽略 `serverInstructions` 的宿主） | 整段复述 `serverInstructions`、抄写 Schema 纯类型/范围、内部实现词/废弃键 |
| **Layer 3：`skills/mobile-use/SKILL.md`** | 面向支持 Skill 宿主的任务级实战剧本 | ① 端到端任务剧本（冷启动开 App、搜索/填表、长列表滚动与视觉核验、登录/人机校验人工脱困、长任务保活与清理）；<br/>② 工具选型决策树与反模式对照表；<br/>③ 精简 `result v4` / `tree v5` 读解示例 | 抄写完整 JSON Schema 定义、内部实现算法（如 Tier 1–5 匹配或选点算法）、硬编码易变版本号或内部常量 |

### 4.2 14 个工具的分组与唯一宗旨判据

每条工具描述须严格对齐下列唯一宗旨与必含边界：

1. **会话与租期（Lifecycle & Lease）**
   - `start`：打开会话并定调初始世界观 — `{}` 开 5 分钟会话并返回首帧 `O`；明确说明虚拟屏初始空白/黑屏（`fg=none`）属正常而非故障，下一步直接 `app(find/open)` 或 `app(list, scope="primary")` + `app(claim)`；重放不重置 5 分钟租期；结束调 `end`。
   - `keepalive`：主动管理长任务与等待间隙的租期预算 — 明确在长推理、多步只读排查、跨工具调用或 `handoff`/等待用户操作前主动延长（1–120m，如 10–30m）；提醒覆写语义（勿误用默认 2m 缩短长租期）且不延长 `O` 的 60s 窗口；保留 `session_ended/session_expired` 与 `reference_has_no_session` 出口。
   - `end`：安全收尾与借入窗口守门 — 立即撤权并启动异步收尾；存在未归还 `borrowed` 任务时默认报 `end_refused_borrowed`（先 `app(handoff)` 或显式 `allow_borrowed=true`）；已派发设备命令不保证撤回。
2. **感知与等待（Observe, See, Wait, Inspect）**
   - `observe`：手动抓一帧新 UI 树并刷新 `O` — 默认 `full=false`（delta 已完整且服务端自动兜底 full，`full=true` 仅在上下文丢失 `base` full 树时用一次）；常规 `act`/`app`/`wait_for` 已自带新 `O` 无需补调；`wait_ms` 仅单次延迟，等变化用 `wait_for`，只看图用 `snap`。
   - `wait_for`：服务端单次条件/稳态等待（替代手动 `observe` 轮询） — `timeout` 1–40s（`stable=true` 至少 2s，验证可追加 ~35s）；`query`/`absent_query` 大小写不敏感、`stable=true` 需连续 3 帧稳定；默认 `full=false` 足够；即便 `trigger=timeout` 只要发布新 `O` 即成功。
   - `snap`：事后零副作用单帧静止看图 — 用于 `hint=snap`、树稀疏/无变化或事后核对静止画面；只读、不读树、不耗 `O`、不发新 `O`、不续租；若操作前已预期需看后帧画面，直接用 `act(image=true)` 省一轮；重放 `P`/`status(P)` 省略图片。
   - `watch`：短时连续分镜看动态变化 — 2–12 帧（0.5/1/2 fps，默认 1 fps、6 帧）编号分镜图，用于视频/动画/倒计时/加载过程；只读、不读树、不耗 `O`、不续租；静态单帧用 `snap`；重放 `P`/`status(P)` 省略图片。
   - `inspect`：对保留 `O` 做零设备开销的局部深度查验 — **始终优先指定 `node="n<ref>"` 或 `query="..."` 窄化**，避免无参查整树（最高 128 KiB）；用于展开 `truncated=true` 全文、看完整 `[l,t,r,b]` 或排查被拒 ref；只读、不抓新帧、不耗 `O`、不续租、`O` 过期后常仍可读；`node` 与 `query` 互斥；保留 `content_unavailable` / `inspection_too_large` 出口。
3. **执行与系统（Act, App Lifecycle, Shell）**
   - `act`：唯一 UI 交互入口（执行一步并返回新 `O`） — 优先 `{ref}`（`"n<ref>"`）而非 `{x,y}`；`image=true` 仅在预期需看后帧视觉时开启（否则默认 `false`，勿每次都开）；仅传当前 `operation.type` 分支字段，省略未用字段勿传 `null`；清晰分点覆盖 6 分支（`tap`/`long_press` 的 `bubble`；`text` 自动聚焦与默认 `auto_submit=true`/`enter_key`，清空 `""` 需 `auto_submit=false`，`submit_ref="n<ref>"` 无 ENTER 回退；`scroll` 明确 `direction` 为内容浏览方向如 `down` 看下方内容、非滚动 ref 自动解析、`no duration_ms`、`effect` 判读；`swipe`；`key` 主屏限制）；保留完整消费与恢复出口（预认领拒绝不耗 `O`、`candidates`/`target_center`/同 `O` `inspect`；`target_changed` 耗 `O` 用新 `O`；`text` `partial`/`uncertain` 勿重发）。
   - `app`：所有应用发现、启停、切换与人机窗口交接的正门 — 保留 7-kind 矩阵（每行独立）；明确所有找/开/关/强停走 `app` 勿用 `shell`；点明 `open` 只认 `target.app`（`list` 用顶层 `app`）；点明虚拟屏下 `handoff` 用于把登录/验证码/人机校验/支付等需人工介入的页面移交主屏（`restore_foreground=true` 尽力聚焦该任务而不打断用户其他前台应用），`claim` 用于借入/取回；保留主屏仅 `find`/`list`/`open`、软所有权、`open_refused_primary_foreground`、`kill` 整包强停与 `retry_parameter` 规则。
   - `shell`：受管系统级逃生舱（非 UI/非 App 生命周期） — 首句划清禁区：**禁止用 `shell` 调 `am start`/`monkey`/`am force-stop`/`pm list`/`input` 绕过 `app` 或 `act`**；仅用于文件/属性/剪贴板/非 UI 诊断；明确不消耗也不产出 `O`、不绑定虚拟屏（默认 display 0，若确有底层 `-d <display_id>` 需求须由 `observe` 核验）；保留 `non-chroot`、`timeout`（1–900s，默认 60s）、非零退出码算完成与 `shell_pending`/`device_busy` 恢复。
4. **协同与诊断（Human Notify & Diagnostics）**
   - `notify`：向手机控制 App 单向发消息（人机协作提醒） — 无需会话或引用；常用于配合 `handoff` 请用户在主屏处理登录/验证码/确认或汇报关键进度；仅保存并入队、不回报已读、pending 时勿重发。
   - `status`：零设备 I/O 实时状态核查 — `{}` 查 `can_start`、`O...` 查快照可用性、`P...` 查操作进度/摘要/清理；只读、不耗 `O`、不续租。
   - `diagnose`：有界只读故障复盘 — 仅在持续报错或排查会话异常时调用（不作常规轮询）；查当前会话或指定 `O`/`P` 的聚合错误与短时间线，永不返回树/日志/正文；`coverage=record_unavailable` 改用 `status`。

### 4.3 入参 Schema 字段 `description` 精准补齐判据（结构零变动）

仅允许增改以下字段的 `"description"`，严禁改任何 `type`/`enum`/`default`/`pattern`/`minLength`/`maxLength`/`minimum`/`maximum`/`required`/`additionalProperties`/`oneOf`/`not`：
- `observe.full` / `wait_for.full`：写明默认 `false`（delta 已完整且服务端自动兜底），仅当本地上下文丢失 `base` full 树时设 `true`；
- `observe.image` / `act.image` / `wait_for.image`：写明按需启用（仅预期需要视觉核验时设 `true`，避免每步开启）；
- `act.operation.target.ref` / `act.operation.container.ref` / `inspect.node`：补充 `"Tree node ref, e.g. \"n4\"."`；
- `act.operation.direction`：明确方向语义（e.g. `down` scrolls down to reveal lower content）；
- `act.operation.text`：补充清空（`""`）应配 `auto_submit=false`；
- `inspect.query`：补充用途说明（substring search on labels/values/hints/resources to avoid dumping the whole tree）；
- `app.app`：明确仅用于 `list` 过滤（`open` 使用 `target.app`）；
- `app.restore_foreground`：修正为与 [app_transfer.go:778-812](../../../internal/engine/app_transfer.go#L778-L812) 一致的语义（best-effort bring the handed-off task to primary foreground if no unrelated app is in front）。

### 4.4 量化预算、禁词与同步门禁判据

1. **字节预算**：
   - `toolsListByteBudget = 20000`（`len(toolsJSON) <= 20000`）；
   - `baselineDiscoveryBytes = 25000`（`len(instructions) + len(toolsJSON) < 25000`）；
   - 实际落盘文本保持克制紧凑（目标 `instructions ~3,000–4,200 B`、`tools_list ~16,500–19,000 B`、`total ~20,000–23,000 B`）。
2. **结构零漂移**：`TestDiscoverySchemaStructureBaseline` 既有摘要常量 `4cb4cc65faf77577814fc61701de570bc046de2d402058f37b4685ba5271befa` **一字节不改且必须通过**。
3. **禁词红线与既有跨文件强断言不变**：
   - 继续拦截 `TestDiscoveryOmitsObservationInternals` 的全小写子串禁词（英文文案严禁出现 `tier`/`tiered`/`quality`/`unstable`/`shifted`/`default_center`/`carrier_node` 等词，图像分级统一用 `modes`/`levels` 表达）与全部废弃字段（`allow_ancestor_fallback`、`press_enter`、`observation_id`、`result v3`、`actionable_until`、`ImageContent`、`422`）；
   - 严守双边界：`ServerInstructions()` 保留 `catalog_test.go` 与 `probe_test.go` 锁定的必备标记（`start({})`、`n<ref>`、`!tap/!text/!swipe`、`base=_72`、`hint=snap`、`hint=wait_for`、`change=matched_base`、`recovery entry=... ref=...`）；各工具 `description` 继续禁用 `base=_72`、`server instructions`、`result v4` 等词；
   - 保留 `act.operation.amount.description`（`step (~15%)` 等 4 档文本）与 `end.allow_borrowed.description`（含 `borrowed`）既有测试断言。
4. **Skill 同步门禁（`internal/mcp/skill_test.go`）**：
   - 校验 `skills/mobile-use/SKILL.md` 存在、含合法 YAML frontmatter（`name: mobile-use` 与非空 `description`）；
   - 校验文档覆盖全部 14 个现行工具名（从 `CatalogSnapshot()` 动态读取，不写死第二份名单）；
   - 校验文档覆盖 7 大核心场景关键姿势且不含废弃字段/内部实现词（`observation_id`、`press_enter`、`allow_ancestor_fallback`、`actionable_until`、`result v3`、`default_center`、`carrier_node`）；
   - 校验文档总长度受控（如 `<= 16,384 B`），避免 Skill 本身写成冗长流水账。

---

## 5. 算法

本提案不改变任何运行时执行算法、状态机、重验逻辑或协议编解码，仅涉及编译期常量文本、静态单元测试、静态 Skill 文件与发布构建流：

```text
1. 按 §4 宗旨重写 internal/mcp/schema.go（callerGuide + 14 toolCatalog 条目）
2. 运行 go test ./internal/mcp：
   ├─ TestDiscoverySchemaStructureBaseline 必须保持既有 SHA-256 通过（零结构漂移证明）
   ├─ 记录新的 CatalogFingerprint() 写入 result_parity_test.go
   └─ 验证 TestDiscoveryByteBudget 在 <=20000 / <25000 内且全部语义/禁词门禁通过
3. 编写 skills/mobile-use/SKILL.md 并通过 internal/mcp/skill_test.go（含反向对照验证）
4. 更新 release/versions.json（0.57.0 / 45 / 59）并运行 ./scripts/generate-version.ps1
5. 同步 `docs/{mcp,integration,quickstart,release,architecture,control-protocol,interface,runbook}.md` 与 `README.md`，提交独立只读文档审计直至 clean
6. 运行定向测试 → 提交实现（含保持未实现状态的提案文件以保证工作树干净）→ 构建核验 APK 与 mcp-probe.exe → 手机覆盖安装 + 定向实机闭环 + 独立探针校验
7. 归档提案并写入验证记录
```

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| :--- | :--- |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go) | 按三层宗旨与 14 工具唯一宗旨重写英文 `callerGuide`、14 工具 `description` 与 §4.3 字段 `description`；不改任何 Schema 结构关键字 |
| [internal/mcp/schema_test.go](../../../internal/mcp/schema_test.go) | 调整 `toolsListByteBudget=20000`、`baselineDiscoveryBytes=25000`；更新 `TestServerInstructionsAreCallerOriented`、`TestToolDescriptionsAreCallerOriented` 与 `TestAppDescriptionPublishesBranchMatrix` 断言以锁定新姿势与禁区，保留全部禁词测试 |
| [internal/mcp/result_parity_test.go](../../../internal/mcp/result_parity_test.go) | 更新 `TestCatalogFingerprintBaseline` 的 SHA-256 常量为新目录指纹 |
| `internal/mcp/skill_test.go`（新增） | 校验 `skills/mobile-use/SKILL.md` 的 frontmatter、14 工具全覆盖、关键姿势覆盖、禁词隔离与大小上限 |
| `skills/mobile-use/SKILL.md`（新增） | 英文 Agent Skill：任务导向 Playbook（冷启动虚拟屏、App 生命周期、图像按需策略、等待与局部 `inspect`、默认 `delta`、人机协作 `keepalive→handoff→notify→claim`、长任务保活与异常恢复、反模式速查与输出读解示例） |
| [scripts/mcp-probe/probe_test.go](../../../scripts/mcp-probe/probe_test.go) 与 [internal/mcp/catalog_test.go](../../../internal/mcp/catalog_test.go) | 核对两处发现指令断言（`start({})`、`n<ref>`、`!tap/!text/!swipe`、`base=_72`、`hint=snap`、`hint=wait_for`、`change=matched_base`、`recovery entry=... ref=...`）继续全部通过 |
| [release/versions.json](../../../release/versions.json) + 4 个生成文件 | `release_version`: `0.56.0 → 0.57.0`，`contract_version`: 保持 `45`，`android_version_code`: `58 → 59`，`source_commit`: 更新为 `00c522b`；通过 `scripts/generate-version.ps1` 生成 4 文件 |
| [docs/mcp.md](../../../docs/mcp.md)、[docs/integration.md](../../../docs/integration.md)、[docs/quickstart.md](../../../docs/quickstart.md)、[docs/release.md](../../../docs/release.md)、[docs/architecture.md](../../../docs/architecture.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[docs/interface.md](../../../docs/interface.md)、[docs/runbook.md](../../../docs/runbook.md)、[README.md](../../../README.md) | 同步发现预算数值（`20,000 B` / `25,000 B`）、在 `docs/mcp.md:48,61` 同步 `shell` 禁区与 `restore_foreground` 准确口径、说明配套 Skill `skills/mobile-use/SKILL.md` 的选用方式、同步 `docs/release.md:37` `source_commit` 为 `00c522b` 及全部正式文档中的发行号 `0.57.0` / `versionCode 59` |

### 6.2 配置与取值

- `toolsListByteBudget = 20000`（UTF-8 字节）：相对当前 `14,998 B` 放宽 `5,002 B`，容纳 14 工具防呆锚点与字段说明补全并留有维护余量；
- `baselineDiscoveryBytes = 25000`（UTF-8 字节）：容纳约 `3.5–4.5 KB` 的分层 `serverInstructions` 与 `<=20 KB` 的 `tools/list`，整体仍比契约 35 之前的 `39,926 B` 低约 40%；
- Skill 上限：`16,384 B`（按需加载，保持精炼）；
- 版本号：`release_version = "0.57.0"`、`contract_version = 45`、`android_version_code = 59`（均仅手改 `release/versions.json`）。

### 6.3 日志与可观测性

不新增或修改任何 `internal/eventlog` 事件键或日志字段；`mcp-probe` 既有的 `instructions`、`instructions_compat` 与 `tools` 检查会自动输出新 `bytes`、`source_bytes` 与 `fingerprint`。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| :--- | :--- |
| 硬约束 #1–#10（唯一权威、STOP、单向消费、提交条件化、锁短小、严格接入、三态、事实分层、恢复屏障、日志白名单） | 零影响（不动引擎/协议/日志代码） |
| 硬约束 #13（单一版本源与清单指纹） | 严格遵循：单一版本源改 `release/versions.json`，由脚本生成常量并经双清单核验 |
| 硬约束 #15（文档审计门禁） | 严格遵循：提交前由独立只读 subagent 审计所有改动 `docs/` 并取得 clean 结论 |
| `TestDiscoverySchemaStructureBaseline` | 零影响：不改任何 Schema 结构关键字，原 SHA-256 保持通过 |
| `server/discover` 与兼容 `initialize` 同源 `serverInstructions` | 零影响：仍共读 `ServerInstructions()`，由单测与 `mcp-probe` 双重验证 |

### 6.5 契约与文档影响

- **契约**：`/api/*` 与 `/v1/control/sync` 契约**不改变**（`contract_version` 保持 `45`）；MCP 工具目录指纹因描述文本升级而刷新。
- **文档**：同步更新 `docs/{mcp,integration,quickstart,release,architecture,control-protocol,interface,runbook}.md` 与 `README.md`；不向 `docs/` 写入过程性措辞或未验证结论。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 让裸连 MCP（含手机端 RikkaHub 等无 Skill 客户端）与忽略 `serverInstructions` 的宿主在开箱时即获得 7 大场景的明确姿势与防呆边界；
2. 让支持 Skill 的宿主通过按需加载 `skills/mobile-use/SKILL.md` 获得结构化端到端剧本、决策树与反模式对照，显著减少试错与无效往返；
3. 消除 `app.restore_foreground` 文案与实现不符、关键字段缺 `"n<ref>"` 格式提示等静态歧义；
4. 用三层宗旨与单测门禁防止后续迭代再次堆成流水账或发生文档/Skill 漂移。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| :--- | :--- |
| **弱推理/小参数模型仍偶发违反规则** | 提示词与描述是软引导而非硬约束；模型注意力有限时仍可能忽略局部规则（仍依赖服务端既有严格解码与 `recovery` 兜底） |
| **不支持 `serverInstructions` 且未安装 Skill 的宿主缺少跨工具全局视角** | 协议层无法强迫宿主注入 `serverInstructions`；Layer 2 仅能保留 1 句级防呆锚点，无法把完整剧本塞进每个工具描述 |
| **服务端本身的 14 工具形态与 Schema 字段体积** | 不改契约与 Schema 结构，MCP 客户端的 JSON Schema 序列化底座依然存在（约 7–8 KB），无法进一步消解 Schema 自身字段数 |
| **运行时页面偶发异常、系统动画或第三方 App 反自动化限制** | 纯说明层不改变设备执行链、重验策略或 Android 系统行为 |
| **依赖方 Agent 宿主的自动重连与 Skill 自动安装** | 宿主配置、重连刷新工具目录与安装 Skill 属于调用方环境管理，需由用户自行完成 |

### 7.3 成本

- **每轮上下文固定成本**：MCP 发现面预计由 `17,064 B` 增至约 `20,000–23,000 B`（净增约 `3–6 KB` / `~800–1,500 tokens`），由接入 MCP 的对话会话承担；相对因此避免的单次无参 `inspect`（可达 128 KiB）、多余 `observe(full=true)` 或多余 `act+snap` 往返，整体净收益明显为正。
- **Skill 成本**：`skills/mobile-use/SKILL.md` 仅在宿主命中手机操作任务时按需加载，不增加无关对话成本。
- **设备侧运行时耗时/I/O/日志**：零增加。

---

## 8. 验证计划

说明：用户已明确本次改动聚焦引导与说明层，**不执行全量测试脚本**（`scripts/test-nonengine.ps1` / `scripts/test-engine.ps1`），仅执行必要的定向测试与定向实机闭环验证。

### 8.1 单元测试（定向）

| 用例 / 命令 | 期望 |
| :--- | :--- |
| `$env:GOEXPERIMENT='jsonv2'; go test ./internal/mcp -v` | 全部通过：重点核验 `TestDiscoverySchemaStructureBaseline`（既有结构摘要不变）、`TestDiscoveryByteBudget`（`tools_list <= 20000`、`total < 25000`）、`TestServerInstructionsAreCallerOriented`、`TestToolDescriptionsAreCallerOriented`、`TestAppDescriptionPublishesBranchMatrix`、`TestDiscoveryOmitsObservationInternals`、`TestCatalogFingerprintBaseline` 与新增 `skill_test.go` |
| `$env:GOEXPERIMENT='jsonv2'; go test ./scripts/mcp-probe ./scripts/toolcatalog` | 全部通过：重点核验 `TestInstructionsCheck`、`TestCompatibilityInstructionsCheck` 与 `TestCatalogFingerprint` |
| `./scripts/generate-version.ps1 -Check` | 退出码 0，4 个生成版本文件与 `release/versions.json` 完全一致 |
| **反向对照** | ① 临时在 `skills/mobile-use/SKILL.md` 删去一个工具名或插入废弃词（如 `observation_id`），验证 `skill_test.go` 必红；② 临时改动某字段 Schema 类型或枚举，验证 `TestDiscoverySchemaStructureBaseline` 必红；③ 验证完恢复复绿 |

### 8.2 实机 / 系统级与发布交付（主代理亲测）

1. **构建与双清单核验**（在实现提交后的干净工作树执行）：
   - `./scripts/build-release.ps1` → `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - `./scripts/build-host-tools.ps1` → `./scripts/build-host-tools.ps1 -VerifyOnly`；
   - 核验两份清单的 `source_commit`、`release_version=0.57.0`、`contract_version=45` 与新的工具目录 SHA-256 指纹完全一致。
2. **手机单 APK 覆盖安装**：
   - 先确认无残留活动会话（若有则先正常 `end`）；
   - 执行 `adb install -r build/release/control.apk`（同签名覆盖安装，保留 App 私有配置、密钥、账本与消息）。
3. **Windows 探针磁盘替换与独立验证**：
   - 确认新构建的 `build/mcp-probe.exe` 落盘且与主机清单 SHA-256 一致；
   - 建立双端口转发 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882`；
   - 按 `docs/runbook.md` 口径执行 `./build/mcp-probe.exe -transport http-remote -config '<私有配置>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json`，独立验证手机端 HTTP 服务 `/health`（`release_version=0.57.0`、`contract_version=45`）、手机 HTTP MCP 发现面（`instructions`、`instructions_compat`、`tools` 14 工具逐项与双清单新指纹完全匹配），并执行定向最小实机闭环（覆盖 `status` → `start` → 观察/操作或只读查询 → `end`，验证新 APK 下 MCP 端到端正常）。
4. **责任边界**：依赖方 Agent 宿主（如 Cursor/Antigravity/RikkaHub 等）的 MCP 重连、目录刷新与 `skills/mobile-use/SKILL.md` 安装由用户自行处理，验证记录须明确区分磁盘替换、独立探针验证与依赖方切换。

### 8.3 记录

实现提交与实机验证完成后，将真实命令、产物指纹、单测结果、实机探针输出、反向对照结果及未执行项（明确记录应用户指示跳过全量测试）写入 `maintenance/verification/mcp-guidance-and-skill.md`，并按需更新 `maintenance/status.md`。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| :--- | :--- |
| 优化路线 | 路线 A：MCP 引导层重构 + 新增仓库配套 Skill（双层互补） |
| 文案语言 | 全英文（MCP `serverInstructions`、14 工具/字段描述与 `SKILL.md` 均用英文） |
| 信息架构 | 三层总宗旨 + 4 组 14 工具唯一宗旨 + Single Home 纪律（防散乱流水账） |
| 契约与 Schema 结构 | 不改 `/api/*` 契约（`contract_version` 维持 `45`），不改任何 Schema 结构关键字 |
| 发现字节预算 | 放宽至 `toolsListByteBudget=20000`、`baselineDiscoveryBytes=25000` |
| Skill 落盘路径 | `skills/mobile-use/SKILL.md` |
| 发行号与发布交付 | `0.57.0`（`contract_version=45`、`android_version_code=59`），完成 APK 覆盖安装、定向实机闭环与 Windows `build/mcp-probe.exe` 替换及独立探针验证 |
| 测试范围 | 按用户明确指示，不做全量测试，仅做必要的定向单元测试与定向实机闭环验证 |

### 9.2 未决

无悬空未决项。

---

## 10. 实施顺序

1. 按 §4 编写 `internal/mcp/schema.go`（`callerGuide` + 14 工具 `description` + 字段 `description`）；
2. 更新 `internal/mcp/schema_test.go` 与 `internal/mcp/result_parity_test.go`，跑定向单测确认 `TestDiscoverySchemaStructureBaseline` 与新预算/语义/禁词门禁全部通过；
3. 编写 `skills/mobile-use/SKILL.md` 与 `internal/mcp/skill_test.go`，跑单测并做反向对照；
4. 核对 `scripts/mcp-probe/probe_test.go` 并跑 `go test ./scripts/mcp-probe ./scripts/toolcatalog`；
5. 更新 `release/versions.json`（`0.57.0` / `45` / `59`），运行 `./scripts/generate-version.ps1` 与 `-Check`；
6. 同步 `docs/{mcp,integration,quickstart,release,architecture,control-protocol,interface,runbook}.md` 与 `README.md`（步骤 3 与步骤 6 可在步骤 2 定稿后并行起草）；
7. 发起独立只读文档审计 subagent 审核所有变更的 `docs/` 文件，修正发现项直至 clean；
8. 复跑全部定向单元测试确认全绿，执行实现提交（提交 1，含实现 + Skill + `docs/` + 保持 `提案，未实现` 状态的本提案文件，确保工作树无未跟踪文件以满足步骤 9 干净工作树门禁）；
9. 在干净工作树构建并核验手机 APK 与 Windows `build/mcp-probe.exe` 双清单；
10. 覆盖安装 `control.apk`、建立双端口转发，用新 `build/mcp-probe.exe` 完成独立 HTTP MCP 验证与定向最小实机闭环；
11. 将提案移入 `maintenance/proposals/implemented/mcp-guidance-and-skill.md`、重写相对链接并做断链检查、补写 §11，撰写 `maintenance/verification/mcp-guidance-and-skill.md`（按需更新 `maintenance/status.md`），执行归档提交（提交 2）。

---

## 11. 实现结果

实现提交：`3030b0254390cc14aaaa1e3ce73e175ce908bc61`。实现与验证记录：[mcp-guidance-and-skill.md](../../verification/mcp-guidance-and-skill.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| :--- | :--- |
| Layer 1 全局指引（`serverInstructions`）重构 | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（`callerGuide`，`4,513 B`） |
| Layer 2 14 工具描述与关键字段描述重构（结构零改动） | [internal/mcp/schema.go](../../../internal/mcp/schema.go)（`toolCatalog`，`tools/list = 19,348 B`，发现总计 `23,861 B`） |
| 发现预算、语义/禁词门禁与新目录指纹基线 | [internal/mcp/schema_test.go](../../../internal/mcp/schema_test.go)（`toolsListByteBudget=20000`、`baselineDiscoveryBytes=25000`）、[internal/mcp/result_parity_test.go](../../../internal/mcp/result_parity_test.go)（指纹 `9436cce9a6b3dd202271b237184d42b56fbb5c70ce784144e4bfbffbd9bdc42c`）、[internal/mcp/schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)（原结构基线 `4cb4cc65...` 不变且通过） |
| Layer 3 仓库英文配套 Skill 与同步防漂移单测 | [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md)（`13,394 B <= 16,384 B`）、[internal/mcp/skill_test.go](../../../internal/mcp/skill_test.go)（`TestMobileUseSkillSync`） |
| 单一版本源升级（`0.57.0` / 契约 `45` / `versionCode 59`）与生成文件 | [release/versions.json](../../../release/versions.json)、[internal/protocol/version_generated.go](../../../internal/protocol/version_generated.go)、[GeneratedVersion.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/GeneratedVersion.java)、[strings_version.xml](../../../android-control/app/src/main/res/values/strings_version.xml)、[AndroidManifest.xml](../../../android-control/app/src/main/AndroidManifest.xml) |
| 正式文档与 README 同步（独立只读文档审计 `CLEAN`） | [docs/mcp.md](../../../docs/mcp.md)、[docs/integration.md](../../../docs/integration.md)、[docs/quickstart.md](../../../docs/quickstart.md)、[docs/release.md](../../../docs/release.md)、[docs/architecture.md](../../../docs/architecture.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[docs/interface.md](../../../docs/interface.md)、[docs/runbook.md](../../../docs/runbook.md)、[README.md](../../../README.md) |
| `0.57.0` 双清单构建、手机 APK 覆盖安装与 Windows 探针替换及实机验证 | 见 [验证记录](../../verification/mcp-guidance-and-skill.md)（双清单 `PASS`、OnePlus PKR110 覆盖安装保留私有数据、独立探针 `RESULT PASS`） |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| :--- | :--- |
| 提案审阅发现项（3 Major / 5 Minor） | 全部采纳并于呈交用户确认前修订完毕，审阅复检 `CLEAN`（无拒绝项） |
| `act.operation.container.ref` 字段描述示例值 | 实施中由 `"n5"` 统一为 `"n4"` 以满足既有 `TestActScrollSchema` 对 `target` 与 `container` 选择器形态完全一致的断言，语义等价 |
| 全量测试脚本（`scripts/test-nonengine.ps1` / `scripts/test-engine.ps1`）与 `android-control/test.ps1` | 未执行：本次改动仅限 MCP 发现说明、配套 Skill、版本常量与文档，不改引擎/协议/App 业务逻辑；按用户明确指示仅运行定向单测与定向实机闭环验证 |
| 依赖方 Agent 宿主重连与 Skill 安装 | 未执行：按 AGENTS.md 第 19 条责任边界由用户自行处理 |

---

## 附：本提案不改变的事项

- 不改变 14 个公开工具的名称、数量、注册顺序与 `readOnlyHint` 注解分布；
- 不改变任何工具入参 Schema 的字段名、类型、枚举、默认值、范围、正则、`required`、`additionalProperties`、`oneOf` 或 `not`；
- 不改变 `/api/*`、`/v1/control/sync`、`/v1/control/stop` 契约与 `contract_version=45`；
- 不改变 `result v4`、`tree v5`、`inspect v3`、`shell v2` 文本格式与三种结果模式（`text`/`both`/`structured`）；
- 不改变 `internal/engine`、`internal/observation`、`internal/android`、`internal/httpapi`、`internal/store`、`internal/eventlog`、`android-control` 业务实现及 `third_party/uiautomator/` 制品；
- 不新增 MCP `prompts`/`resources`/`outputSchema`；
- 不修改现有日志白名单与安全/取消/恢复屏障机制。
