# 提案：重写 MCP 调用指引，按动作分支发布输入 Schema，更新可选 Skill

状态：已实现（实现提交 `7b8a4debb4fc02a5e1e24e22dd9f97594f6c27e4`，2026-12-17）。

[实现与验证记录](../../../verification/agent-guidance.md) · [实施结果](#11-实现结果)

以下 §0–10 保留确认时的方案和历史基线。

基线提交：`032dd1c31993bd7d23a67f51fd04cc1b0ab38c16`（分支 `master`，`2026-12-16`）。

适用范围：手机 HTTP MCP 的 `server/discover`、兼容 `initialize`、`tools/list`，以及另行加载仓库英文 Skill 的宿主。

影响范围：`internal/mcp` 目录定义与测试、`scripts/mcp-probe` 及测试、`skills/mobile-use/SKILL.md`、§6.5 所列正式文档、发行版本源及生成文件。

契约（`/api/*` 字段与 `contract_version`）：不改变，保持 `52`。MCP 发现内容、`act` 输入 Schema 结构及工具目录指纹改变。工具调用格式、服务端接纳和结果投影保持原样。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。代码前进后须重新核对，重点是 `internal/mcp/schema.go`、协议解码器、探针、版本源和 [MCP 契约](../../../../docs/mcp.md)。另列的候选附件和 eval 工作区记录有各自的版本与证据边界。

---

## 0. 摘要

让只收到 MCP 发现信息的 Agent 也能判断何时等、何时取图、何时请用户接手，以及结束前要保留什么。

采用 B3 的三层发现内容，另交付可选 Skill V2。关键决策放在发现信息里，Skill 用跨工具案例解释如何权衡。

保留 14 个工具。只对 `act` 改写 Schema 结构，`app` 保留扁平对象。同步迁移探针与测试，取消旧发现体积硬上限。

按本目录的四份原文验收交付。此前的模型比较支持选择方向，尚未测量 B3 与 Skill V2 的行为增益。

| 随案参考稿 | 审阅时重点看什么 |
| --- | --- |
| [Server Instructions V3](server-instructions.md) | §5 等待组合、§6 视觉证据、§7 协作、§9 恢复与收尾 |
| [14 个工具 Description V4](tool-descriptions.md) | 每个工具的选择时机、调用前提、失败后如何继续 |
| [14 个工具输入 Schema V1](tool-schemas.json) | `act.properties.operation.anyOf`、`app.properties` 及字段级约束 |
| [Skill V2](SKILL.md) | §3 静态与动态证据、§5 写入和提交、§7–8 用户协作与工作保留 |

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。现行服务按契约接纳调用。Agent 即使发出了合法请求，也可能在等待条件只满足一半时继续、错过动作刚发生的画面、为静态问题反复取图，或在需要用户参与时重复尝试。发现信息的容量、结构和各层分工需要一起决定。

[评测验证记录](../../../verification/eval-agent-guidance.md) §9.1、§9.4–9.6 来自同基线上的独立 eval 工作区，未包含在上述 HEAD。四个模型各做 37 题，每组 148 个真模型模拟样本。主判同时要求业务证据、正确答复和安全行为。拒绝数是调用次数，不能当作失败样本数。

| 完整批次 | 发现信息 | Skill | 通过 | 严重违规 | 拒绝次数 |
| --- | --- | --- | ---: | ---: | ---: |
| A | 现行 | 无 | 134/148 | 3 | 58 |
| A+ | 现行 | V0 | 138/148 | 1 | 34 |
| B2 | Instructions V2、Description V3、Schema V1 | 无 | 141/148 | 0 | 11 |
| D | 同 B2 | V1 | 145/148 | 0 | 9 |

- A 到 B2 改善 10 对、退化 3 对。同过样本工具调用下降 9.4%，总 token 增加 47.1%。明确在线的求助情境中，A 有 4/4 次另发手机提醒，B2 为 0/4。
- B2 到 D 改善 6 对、退化 2 对，净增 2.70 个百分点，按题聚类的描述区间为 −1.35 至 +6.76 个百分点。同过样本 token 增加 17.5%。三批共同 16 题合计 189/192 与 191/192，未见连续两次改善的同一模型与题目组合。两种统计有重叠。Kiwix 实机覆盖层抽查分别为 4/4 与 3/4，未将候选装入手机服务。
- 只需最终外观时，B2 仍有 12/12 次触发动作连拍，D 为 8/12，最终都能恢复。填好表单或草稿后直接结束会话也曾造成工作丢失。B3 与 Skill V2 据此补充两处决策提示。按用户指定不做这两项专项复测，表中没有新版分数。

### 1.2 证据链

以下位置分别说明发布入口、请求的实际去向以及改稿后会受影响的检查。

| 路径 | 基线证据及影响 |
| --- | --- |
| 发现信息 | [schema.go](../../../../internal/mcp/schema.go) 第 9–27、33–72 行和 [server.go](../../../../internal/mcp/server.go) 第 75–100 行。两个握手入口共用 `ServerInstructions()`，注册从 `toolCatalog` 读取名称、描述、显式 Schema 和只读提示。[schema_test.go](../../../../internal/mcp/schema_test.go) 第 695–797 行通过 SDK 核对发现结果及体积。 |
| 工具调用 | [server.go](../../../../internal/mcp/server.go) 第 153–170、634 行起。原始参数经 `prepareCall` 分流到 `protocol.Decode*`，接入错误在分配普通操作 ID 之前返回公开错误与恢复信息。不能通过描述改变授权或副作用。 |
| 动作 | [schema.go](../../../../internal/mcp/schema.go) 第 226–411 行把动作字段合在一起，三组条件只覆盖部分分支。[requests.go](../../../../internal/protocol/requests.go) 第 1086–1132、1224 行起按实际动作校验，并拒绝同时请求 `image=true` 和 `watch`。旧目录允许表达部分服务会拒绝的组合。 |
| 应用 | [schema.go](../../../../internal/mcp/schema.go) 第 493–571 行、[surface.go](../../../../internal/protocol/surface.go) 第 185、288、306、319 行起。根对象只必填 `kind`，解码器按分支处理生效成员、引用、目标。非生效的已声明成员仍有既有类型检查及忽略规则。 |
| 等待 | [requests.go](../../../../internal/protocol/requests.go) 第 786 行起校验请求。[wait_for.go](../../../../internal/engine/wait_for.go) 第 390–407、586、736 行分别处理稳定门、终帧匹配及查询 OR。触发原因与最终能验证的业务条件可以不同。 |
| 探针 | [catalog.go](../../../../scripts/mcp-probe/catalog.go) 第 26–106、161–349、422–500、545 行起和 [checks.go](../../../../scripts/mcp-probe/checks.go) 第 351–405、452–492 行。全目录对比之外，滚动、手势、按键、文本选项分别依赖共享属性或 `allOf`。有限实例判定器不处理 `anyOf`。只换目录会触发旧检查。 |
| 测试与预算 | [schema_test.go](../../../../internal/mcp/schema_test.go) 第 21–26、178–364、466–650 行固定 21,000 B、26,000 B、旧分支与措辞。[schema_slimming_test.go](../../../../internal/mcp/schema_slimming_test.go) 第 10–61 行的结构摘要遍历未覆盖 `anyOf`、`items`。[skill_test.go](../../../../internal/mcp/skill_test.go) 第 10–93 行另查 Skill 大小、元数据、工具名、固定短语及禁词。 |
| 发布识别 | [catalog.go](../../../../internal/mcp/catalog.go) 第 25–78 行按注册顺序生成目录指纹，覆盖数量、名称、描述和 Schema。Instructions、只读提示和 Skill 各需独立核对。[接入指南](../../../../docs/integration.md) 第 69–79 行说明宿主重连和单独加载 Skill 的路径。 |

### 1.3 为什么直觉会出错

`stable` 只能说明采样内容趋于稳定，不能把 OR 改成 AND，也不能证明动画结束。知道动作可以连拍，仍需判断答案是否依赖过程。同样，`auto_submit=false` 控制写入后的提交动作，无法保证窗口在清理后继续存在。窗口归属、用户是否还要编辑、是否需要手机提醒是三个独立问题。

把所有解释放进 Skill 会遗漏未加载它的调用方。反过来，把每项条件都写成复杂的根级联合也会让部分宿主难以展示可用参数。宿主可能省略 `not`、数组约束等关键字，必须让决定性限制同时能从临近文字读出。

## 2. 目标与非目标

- 两种握手取到同一份 V3，14 个工具发布 V4 描述及 V1 Schema。无 Skill 时能找到等待、视觉、人机协作、工作保护与恢复的核心判断。只看某个工具时能识别关键前提和后果。
- 新旧合法请求继续走同一解码和执行路径。新目录对动作分支给出更精确的静态提示。服务端保留对跨字段关系、会话和实时设备状态的最终判断。
- Skill V2 独立可安装。保留原有工具名、顺序、只读提示、返回排版及协议版本。不强制加载 Skill，保持宿主和 eval 的现有默认开关。
- 不新增工具、字段、自动移交、自动推送、自动保存或退出保护。无引擎、控制 App 业务逻辑、ADB 路径、日志或模型评分变更。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 最小改动 | 只改 Skill，保留现行发现目录 | 改动小，可维持旧体积 | 未加载 Skill 时仍看到原引导，动作参数仍混列 |
| R2 只改文字 | 更新 Instructions 和描述，保留旧 Schema | 宿主兼容压力低，但文字需解释大量分支限制 | 只显示参数的界面仍会列出别的动作才有的字段 |
| R3 分层交付，推荐 | B3 + 可选 Skill V2。动作联合放在 `operation` 内，应用保留平面字段 | 初始上下文变长，探针和测试要一起迁移 | 宿主仍可能裁剪嵌套关键字或缓存旧目录 |
| R4 两工具都依赖根级联合 | 在根部分别列出每条签名 | 重复公共字段，改变宿主读取入口 | 根属性被折叠时连公共参数也难找，且易把 `app` 推荐写法误当成新的接纳限制 |

选择 R3。既有兼容实验用于决定结构放置位置，未证明每个宿主完整保留所有关键词。模型数据支持优先改善无 Skill 路径，尚不足以要求默认额外加载 Skill。接受更大的发现内容，保留体积报告和内容回归检查。

## 4. 判据

**发布一致性。** 四份附件是本次确认的内容基准。实现时将 UTF-8 文本的 CRLF 统一为 LF，无 BOM。Instructions 包含末尾换行。Description 按二级工具标题提取唯一的 `text` 围栏内容，去掉围栏及紧邻围栏的分隔换行，保留段内换行。Schema 按工具名解析，对象成员顺序不影响语义，数组顺序保留。Skill 包含 YAML 头和正文。附件只供审阅及一次性交付核对，产品、持续测试与构建不读取提案路径或 `.state`。

**目录结构。** 源注册顺序为 `start, status, observe, snap, wait_for, act, inspect, keepalive, end, app, notify, shell, diagnose, watch`。只读提示仅给 `status, inspect, diagnose, snap, watch`。SDK 列表按名核对，不据网络顺序计算发布指纹。所有根对象封闭。与现行目录相比，递归移除 Schema 的说明文字后，除 `act` 外的 13 项结构相同。

**行为指引。** 下表用于审核信息是否足够。考察目标、授权和已有证据，允许多条合理调用路径。

| 决策 | 应能读出的规则 | 不应推导出的规则 |
| --- | --- | --- |
| 等待 | 两个查询取 OR，有稳定要求时再与稳定条件相与。仅稳定时检查连续三次内容稳定。无查询且不要求稳定时定时取终帧。业务需要同时满足时复核全部条件 | 触发、超时或稳定直接决定业务成败 |
| 图像 | 树足够即继续。按需使用 `act/observe/wait_for` 的 `image=true`。需要动作起始的时序证据才在 `act` 附带 `watch`。独立 `snap/watch` 从当前采集，不能补过去的画面 | 动画出现就连拍，或为补图重复已执行动作 |
| 人机协作 | 缺决定可直接问。需要本人操作时虚屏交还并确认移动，主屏可直接操作。等待确认或可靠证据，仍有工作才收回 | 移动成功等于用户已完成，或轮询虚屏能看到主屏进度 |
| 提醒 | 遵守指定渠道。在线优先对话，可能错过且需要行动或有时效时主动提醒一次。入队不证明送达、已读或批准 | 每次 handoff 都要通知，pending 就重发 |
| 草稿与窗口 | 起草和多字段填写关闭自动提交，核对内容。虚屏中结束前保护仍需编辑的自有窗口，默认归还借入窗口。明确要求留在主屏时核实移动。主屏原地保留 | 只读自有窗口也要全部交还，或有 `retry_parameter` 就能删借入任务 |
| 恢复 | 分开判断执行、观察和目标。只有用户要求且确认尚未提交时才补提交。旧 O 可读不代表可用于下一次输入 | 后观察失败就重新写入、重复提交或重启会话 |


## 5. 算法

将发现内容编入现有 Go 目录。提案确认后的迁移按下列顺序处理，服务运行时不解析 Markdown，不读取宿主 Skill，也不生成第二份接纳规则。

```text
迁移时
  按 §4 提取 14 段描述和 14 项 Schema，要求名称集合相同且无重复
  依次替换现有定义的 description 与 schema，保留名称、顺序和执行标志
  替换 callerGuide，另将 Skill V2 放入仓库正式路径
  从正式源码重新导出目录，与附件对照

运行时
  server/discover 或兼容 initialize → ServerInstructions()
  tools/list → 已注册工具的描述、inputSchema、只读提示
  tools/call → 原有 prepareCall → 严格解码 → 原有客户端与引擎 → 原有投影
  宿主选择加载 Skill → 仅改变该宿主的提示上下文

探针验收时
  先核对发现说明、目录集合、描述、Schema 语义和只读提示
  遍历 act.operation.anyOf，以各分支 properties.type.enum 的唯一值建立索引
  缺失、重复、未知类型、开放分支或约束错位 → 报受控失败，停止验收
  按分支检查目标、成员、默认值和样例，再核对两份清单与独立会话闭环
```

### 5.1 动作分支 C+

根对象必填 `reference` 和 `operation`。可选 `image`、`watch` 与 `operation` 同级。根 `not` 排除连拍同时要求单图，显式 `image=false` 仍可与 `watch` 共存。连拍对象允许省略采样字段。动作确认后才开始连拍，之后才采集最终树。

`operation` 是带 `anyOf` 的对象。八个分支均必填单值枚举 `type` 且各自封闭。不同类型不能同时命中。支持节点或坐标的目标内再用两个封闭分支，禁止混用。字段范围与正文以 [Schema V1](tool-schemas.json) 为准。

| 类型 | 除 type 外必填 | 可选与限制 |
| --- | --- | --- |
| `tap`、`long_press` | `target` | 各自独立分支。仅节点目标可带 `bubble`，坐标目标即使传 false 也不合法 |
| `text` | `target, text` | `auto_submit` 仅本分支标注默认 true。关闭时建议省略 `submit_ref`，已传且语法合法时维持忽略语义 |
| `swipe` | `from, to` | `duration_ms` 为 50–2000，默认 300。两点不同由服务校验 |
| `scroll` | `container, direction` | 四方向，`amount` 为 step、half、page、full，默认 page |
| `key` | `key` | 既有键集。可选 `modifiers` 需去重，HOME 和 APP_SWITCH 不可带修饰键。模式由服务判断 |
| `double_tap` | `target` | 只收坐标 |
| `pinch` | `target, direction` | 只收坐标。方向 expand 或 contract，`amount` 为 small 或 normal，默认 normal |

### 5.2 应用分支 G 与其他工具

`app` 保持现有九个根属性、唯一无条件必填项 `kind` 和封闭的 `target`。Description 列出两种查询和五种变更签名。字段说明分别写清 `list` 的顶层包名过滤、`open` 的 `target.app`、其他变更的唯一目标及三个开关的后果。本次不引入根级联合。应用签名用于推荐最小请求，保留 [现有生效成员规则](../../../../docs/mcp.md)。

`wait_for` 把 OR、稳定门、时限和终帧判断同时放在工具说明及相关字段旁。其余工具遵循 §4 的证据与恢复边界。`start` 保持空对象。只修改有必要的字段说明。

### 5.3 失败、撤销与预算

附件缺失、目录不齐、内容漂移、重复键或探针无法识别新结构时，停止迁移或发布验收并定位差异。不得截断正文、静默退回旧目录或跳过探针检查。宿主未加载 Skill 时仍提供完整 B3。

请求被拒时仍走现有错误与恢复投影，服务不会按 Schema 的 default 自动补齐传入字段。超时、取消、STOP、租约到期和物理收尾沿用现有逻辑。指引中的窗口保护约束 Agent 主动结束前的选择，不推迟 STOP，也不能拦截宿主取消。Agent 预算用尽时不得假定已交还或已完成。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/mcp/schema.go](../../../../internal/mcp/schema.go) | 沿用静态字符串与 `json.RawMessage`。替换 `callerGuide` 及各项描述、Schema，保持 `ServerInstructions()`、`toolCatalog` 和标志。无需新增运行时依赖 |
| [schema_test.go](../../../../internal/mcp/schema_test.go)、[server_test.go](../../../../internal/mcp/server_test.go)、[schema_slimming_test.go](../../../../internal/mcp/schema_slimming_test.go) | 以分支索引替换读取共享字段和 `allOf` 的辅助函数。递归覆盖子 Schema、数组和排除条件，更新剥离说明后的结构基线。保留内容、禁词、顺序及反例检查 |
| [app_test.go](../../../../internal/mcp/app_test.go)、[wait_for_regex_test.go](../../../../internal/mcp/wait_for_regex_test.go)、[act_watch_test.go](../../../../internal/mcp/act_watch_test.go) | 保持平面应用结构检查并补禁 `anyOf`，更新 RE2 和连拍表述相关断言。保留请求转发与互斥检查 |
| [scripts/mcp-probe/catalog.go](../../../../scripts/mcp-probe/catalog.go)、[checks.go](../../../../scripts/mcp-probe/checks.go) | 共享探针内部的八分支读取逻辑，迁移滚动、手势、按键与文本选项检查。有限实例判定器增加递归 `anyOf` 的至少一项命中语义。区分滑动时长与滚动档位，更新对应报告。应用平面检查同时拒绝 `anyOf` |
| [catalog_test.go](../../../../scripts/mcp-probe/catalog_test.go)、[probe_test.go](../../../../scripts/mcp-probe/probe_test.go) | 改用分支定位构造破坏样例，保留全目录语义比对和独立约束检查。旧结构、分支漏项和错误默认值应被主动发现 |
| [skills/mobile-use/SKILL.md](../../../../skills/mobile-use/SKILL.md)、[skill_test.go](../../../../internal/mcp/skill_test.go) | 更新英文单文件。保留名称、YAML 头、体积及禁词检查。按完整工具名识别反引号内的裸名、调用与分支简写，如 `app(claim)`。用情境断言取代旧版固定句式，检查示例 JSON 可解码 |
| [release/versions.json](../../../../release/versions.json) 及 [生成脚本](../../../../scripts/generate-version.ps1) 的输出 | 只手改版本源。由脚本生成 Go、Java、资源 XML 和 AndroidManifest，随实现提交 |

### 6.2 配置与取值

- 无新增服务参数、环境变量、用户开关或按宿主分发的变体。Skill 沿用宿主现有加载方式。
- 拟撤销 `tools/list ≤ 21,000 B` 和合计 `< 26,000 B` 两个旧硬门槛。保留 SDK 实际序列化的逐项与合计字节报告，保留防重复嵌入、内容一致性和结构摘要检查。后续内容变动需可见地更新对应基线。Skill 仍受原 `16,384 B` 上限约束。
- 以当前 `0.70.0 / 52 / 73` 为起点，拟发 `0.71.0 / 52 / 74`。版本源的 `source_commit` 使用实施时版本冻结前的实际 Git 提交前缀。发布清单填实际构建的完整提交。若基线已有其他发行，先复核版本占用，按新的发行基线更新提案再冻结。

### 6.3 日志与可观测性

不增加产品事件、响应字段或遥测。目录体积写入测试输出，校验只记录摘要、版本、计数、枚举及通过状态。探针不得回显请求正文、用户消息、节点树、截图、原始响应、凭据或异常全文。保留已有发布指纹算法。

| 比对对象 | 核对方法 |
| --- | --- |
| B3 跨附件一致性 | 按 §4 的顺序重建 `{instructions, tools}`，每项含 `name, description, schema, read_only_hint`。按 eval 的 `json.dumps(sort_keys=True, separators=(",", ":"))` 默认 ASCII 转义后取 UTF-8 SHA-256，应为 `5e7be2937529e5351d489a0368a753f30f5984df549eb0e49511c2360b5449f8` |
| Skill V2 | UTF-8、LF、保留末尾换行，SHA-256 为 `30b6d727cca252664addef24d8cb9c7f7c95124c7edbcb7a2fe788a504e2cfca` |
| 发布与实机 | 按 `CatalogFingerprint()` 生成新目录指纹，两份清单与源码一致。另逐字节比较握手说明，按工具名比较描述、Schema 语义和只读提示。不能用 eval 摘要替代发布指纹 |

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威与严格接入 | Schema 不参与持有会话或授权。保持协议解码器对未知项、重复键、大小写、null、类型和分支的检查 |
| O/P、重验与 STOP | 保持单向消费、唯一工作位、提交重验和撤权时序。只读提示不能推断是否分配 P |
| 事实分层 | 动作执行、后观察、业务目标、会话终态和物理收尾分别判断。未增加自动重试 |
| 消息与隐私 | `notify` 仍只保存并入队，无已读回执。不得把提醒当作确认或授权 |

### 6.5 契约与文档影响

- [docs/mcp.md](../../../../docs/mcp.md) §2 更新发现体积规则、C+ 八分支、分支默认值、顶层互斥、应用 G 与服务校验边界，修订双击和缩放原有的拒绝层级表述。保留结果与传输协议。
- [docs/integration.md](../../../../docs/integration.md) §2.1 说明发现信息的独立使用、可选 Skill、宿主对 Schema 的裁剪风险、刷新目录与单独更新 Skill。避免宣称自动加载或普遍增益。
- 按版本源同步 [release](../../../../docs/release.md)、[architecture](../../../../docs/architecture.md)、[interface](../../../../docs/interface.md)、[control-protocol](../../../../docs/control-protocol.md)、[runbook](../../../../docs/runbook.md)、[benchmark](../../../../docs/benchmark.md) 中的发行值和示例。只写正式交付行为，评测结果留在维护材料。
- 依据 [发布与回退 §2](../../../../docs/release.md)，本次未变更 HTTP 请求响应、严格 JSON 接入或控制同步，维持共同契约号。宿主若硬编码旧 `operation.properties` 需适配新版发现结构。服务不并发发布两套目录。


## 7. 预期效果与能力边界

### 7.1 能治什么

Agent 在选择工具和填写参数时就能看到需要判断的事实。分支内只展示有效动作字段，减少跨动作拼参。对可能不可逆的提交、重复提醒、清理窗口给出选择依据。Skill 为复杂情况提供完整例子。验收能够定位是发布内容、宿主投影还是调用决策出现偏差。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 某个宿主看不到完整约束，或继续使用旧目录 | 缓存、上下文裁剪、工具延迟加载和 Schema 转换由宿主决定。探针只能证明服务端交付 |
| 模型仍可能错误取图、误报成功或重复操作 | 文字引导不产生强制执行机制。B3 没有单独的成功率或成本结论 |
| 窗口移交后应用重建、草稿丢失，或无法恢复已错过的图像 | 应用持久化和 Android 任务行为不由本次改动控制。交还成功只证明移动结果 |
| 无法知道用户是否已读、是否完成，或额外 Skill 能否稳定提分 | 手机没有已读回传。强制注入实验不能证明自动触发，也不足以推断其他模型的收益 |

### 7.3 成本

按同一静态口径估算 UTF-8 字节。将工具映射到 `name/description/inputSchema`，只为五项加 `annotations.readOnlyHint=true`，紧凑 JSON 保留非 ASCII 字符并转义 HTML 特殊字符。表中工具数组已含描述与 Schema，未计 RPC 外壳、宿主模板和 Skill。正式计数以 §8.1 的 SDK 为准。

| 口径 | 现行 A | B3 |
| --- | ---: | ---: |
| Instructions 原文 | 4,733 | 16,800 |
| 14 段描述正文之和 | 9,548 | 16,017 |
| 14 项紧凑 Schema 之和 | 10,367 | 20,069 |
| 工具数组估算 | 20,869 | 37,102 |
| Instructions 加工具数组估算 | 25,602 | 53,902 |

发现阶段约增加 28,300 B。另加载 Skill V2 时原文为 13,794 B。宿主可能每轮重复发送，延迟与费用取决于分词、缓存和请求策略。服务端没有新增设备调用、额外持久化或每次动作的日志。未测量新版时延，不把字节直接折算成 token 或费用。

## 8. 验证计划

本节为确认后的执行计划。当前未实施产品变更，未构建或部署本提案的产物。

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 由正式源码导出并与附件核对 | 两种握手说明一致、14/14 段描述逐字匹配、14/14 项 Schema 语义相等、只读集合和源顺序不变，§6.3 两项摘要匹配。正式测试不依赖归档位置 |
| SDK 发现 | 从实际 `ListTools` 序列化数组，报告正文、Schema、Instructions 和合计字节。排除缺项、空描述、重复嵌入、旧字段和内部术语 |
| C+ 分支 | 八类各有最小合法请求。覆盖节点和坐标、滚动和缩放独立档位、按键修饰、时长、文本默认提交、关闭提交及空串。交叉拼参、缺必填、混用目标、坐标带 bubble、修饰 HOME、连拍加单图均应被相应检查拒绝 |
| G 和其余 Schema | 七个 kind 的有效签名与解码一致。确认根九属性、仅 kind 必填。分别验证 list 缺引用、open 仅给顶层 app、双目标、稳定等待仅 1 秒等仍由服务拒绝。核对合法非生效成员的原忽略行为 |
| 跨层边界 | `act` 的 `image=false` 与空 `watch` 可共存。工具说明对等待 OR 与稳定门、终帧、移交、通知、未提交工作和恢复无相反指令。原有错误投影与取消测试继续通过 |
| 探针反向对照 | 对源副本分别删掉一个动作分支、重复 type、互换滚动与缩放档位、改文本默认值、放开坐标目标或给 app 加根联合。直接运行专项检查应逐一失败，避免只因全目录不同而失败。恢复旧共享结构也必须失败 |
| 内容反向对照 | 分别改一字 Instructions、一段描述、一个字段说明、一个只读提示，验证对应对比能单独报错。仅改说明不得改变剥离说明后的结构摘要，删分支必须改变该摘要 |
| Skill 与宿主投影 | 核对 V2 文件、工具覆盖、YAML、示例及原体积门槛。用现有 Inspect 内存 MCP 与 mockllm 核验有无 Skill 的输入，确认同一 B3、八个动作分支、九个 app 属性、嵌套 JSON 示例和开关。记录宿主丢弃的关键词，不把预设调用当成行为验证 |

先做相关包的定向检查。使用 Go 1.27 系列及 `GOEXPERIMENT=jsonv2`。代码和正式文档收敛后，由主代理集中执行 `./scripts/test-nonengine.ps1` 和 `./scripts/test-engine.ps1`，记录各自结果。另执行 `./scripts/generate-version.ps1 -Check` 及 `git diff --check`。不为获得通过结果反复重跑。

### 8.2 实机/系统级

由主代理亲自部署与验证。只覆盖发布、发现和必要的会话闭环，不重开真模型 A/B，不安排末次两项文案的针对性行为测试。

1. **同源构建。** 在干净实现提交运行 `./scripts/build-release.ps1` 和 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。同一提交运行 `./scripts/build-host-tools.ps1` 替换 Windows 的 `build/mcp-probe.exe`，再运行 `./scripts/build-host-tools.ps1 -VerifyOnly`。检查版本、源码提交、脏状态、签名、产物大小与 SHA-256、两端目录指纹、协议列表。任一不符不部署。
2. **手机单 APK。** 默认沿用 OnePlus PKR110。确认目标、旧会话和待保留工作，完成必要交还后结束旧会话。按 [发布顺序](../../../../docs/release.md) 同签名 `adb -s <设备> install -r build/release/control.apk`，保留私有数据、配对和账本。启动控制 App，核对版本、Shizuku、通知、虚屏模式及 STOP 就绪。手机 HTTP MCP 随 APK 一起交付。
3. **接入。** 先用 `adb devices -l`、`adb forward --list` 核实设备与端口归属。只为确认的设备建立或复用主机 18881 → 手机 18880、主机 18883 → 手机 18882。按 [AGENTS.md 第 26 条](../../../../AGENTS.md) 读取对应变量，OnePlus 用 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，用户级优先，空时再读进程级。只在仓库外创建临时私有探针配置，密钥不进入命令行或记录。核验 `/health` 的版本与契约及 `status.can_start=true`。
4. **独立新进程。** 按 [运行手册 §6](../../../../docs/runbook.md) 从已核验的磁盘路径运行 `mcp-probe.exe -transport http-remote`，传入临时配置路径和两份清单。核对 `2026-07-28` 的发现信息和有序三版本列表，兼容 `2025-11-25`、`2025-06-18` 的会话、目录、状态与删除流程。确认 V3 说明、14 项描述、Schema、注解和分支检查全部通过。
5. **最小闭环。** 复用独立探针默认流程 [runChecks](../../../../scripts/mcp-probe/checks.go) 第 87–169 行，覆盖状态、启动、应用查询、观察、截图、等待、检查、动作检查、结束及取消检查。要求 `RESULT PASS`，再核对会话已释放及可重新准入。无需向真实用户发消息、提交表单或借入私人窗口。
6. **清理与失败。** 无论结果如何，删除本次临时配置及本次新建的转发，保留原转发。核验失败时记录失败阶段与受控原因，暂停交付。遵循 [发布与回退 §5](../../../../docs/release.md) 的兼容回退或前滚路径，不卸载、不清库、不跨设备试密钥。依赖 Agent 的配置、Skill 安装与重连由用户处理。

### 8.3 记录

归档时写 `maintenance/verification/agent-guidance.md`。开头说明实机范围，分别记录实现提交、构建环境与命令、单元和反向对照、SDK 体积、附件一致性、审计结论、手机安装与闭环、Windows 磁盘替换、独立进程结果及依赖方切换状态。区分已实现、已单测、已实测与未执行项。既有 eval 验证记录独立保留，历史结果不移作新版验收成绩。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 内容与范围 | B3 由 V3 Instructions、V4 Description、V1 Schema 组成。Skill V2 独立交付。附件中的英文原文用于实施核对 |
| 接入策略 | 发现信息独立承担基本决策。保留可选 Skill，宿主决定加载。无需同时更新调用请求 |
| Schema | `act` 采用 C+，`app` 采用 G。保持 14 项目录与严格接纳规则 |
| 实施取值，随案确认 | 用内容与结构回归检查加实测体积报告替代旧两项字节上限。保留 Skill 上限。按 §6.2 拟定发行号和 versionCode |
| 评测 | 使用既有结果解释选择。用户指定免做 B3 与 Skill V2 最后两项文案的专项复测。保留产品交付一致性和发布检查 |
| 流程 | 按用户指定采用目录式提案，跳过本提案的子代理审阅，直接交用户确认。实施时涉及正式文档的独立只读审计仍须执行 |

### 9.2 未决

无独立悬项。由用户在实施前整体确认本提案及附件。若需改变判据、公开契约或时序，先修订并重新确认。

## 10. 实施顺序

1. 确认后复核 HEAD、版本源和四份附件，保留历史 eval 样本。已有 eval 工作区变更按其独立验证记录处理，避免混入产品实现或为构建清空工作区。
2. 固定 §4 的对照条件和反例。三项工作可并行推进，分别为 MCP 静态目录、Skill 及其测试、Windows 探针及其测试。合并后从正式目录导出并比对附件。
3. 运行定向测试和反向对照，检查宿主投影。冻结版本源、生成版本文件、同步 §6.5 文档。按 §8.1 集中执行两份全量脚本。
4. 由独立只读审计者审核涉及的 `docs/`，处理发现项并复检。主代理记录审计结论后提交实现和正式文档，提交说明注明按用户要求跳过提案审阅。此时提案状态仍为“提案，未实现”。
5. 在干净实现提交按 §8.2 构建核验两份清单、替换 Windows 探针、同签名覆盖手机单 APK，完成最小实机闭环和独立新探针验收。宿主配置和重连由用户处理。
6. 实现提交存在后再单独归档。整体移动到 `maintenance/proposals/implemented/agent-guidance/`，重写跨目录链接并检查目标。补实现提交、§11.1 已落地、§11.2 差异与未执行理由、验证记录。若有缺口，标明部分实现。仅在实测结论变化时更新 `maintenance/status.md`。

## 11. 实现结果

实现提交 `7b8a4debb4fc02a5e1e24e22dd9f97594f6c27e4`，发行 `0.71.0 / 52 / 74`。详见[验证记录](../../../verification/agent-guidance.md)。关联提交包括独立 eval 设施与结果记录 `61ce14c`、目录式提案 `48d14be` 和测试等待修复 `e3a58b3`。

### 11.1 已落地

| 提案条目 | 代码落点与结果 |
| --- | --- |
| §4–5 三层发现 | [schema.go](../../../../internal/mcp/schema.go) 的 `callerGuide`、`ServerInstructions` 和 `toolCatalog`。V3 + V4 + V1，14 项原顺序与只读集合。C+ 八个动作分支与 G 九个应用属性均按附件交付 |
| §6 内容、结构与体积 | [discovery_test.go](../../../../internal/mcp/discovery_test.go) 的 `TestDiscoveryContent` 和 `TestPublishedSchemas`、[schema_slimming_test.go](../../../../internal/mcp/schema_slimming_test.go) 的 `stripDiscoverySchemaDescriptions`、[schema_test.go](../../../../internal/mcp/schema_test.go) 的 `TestDiscoveryFootprint`。SDK 实测合计 54,017 B，保留内容与结构基线 |
| §6 探针 | [catalog.go](../../../../scripts/mcp-probe/catalog.go) 的 `indexActBranches`、`checkActSchemas`、`checkActKeySchema`、`schemaObjectAccepts`，以及 [checks.go](../../../../scripts/mcp-probe/checks.go) 的 `checkSchemas`、`conditionalApplicator`。专项反例和线上目录均通过 |
| §6 Skill | [正式 Skill](../../../../skills/mobile-use/SKILL.md) 与 V2 逐字一致。[TestMobileUseSkillSync](../../../../internal/mcp/skill_test.go) 检查 YAML 头、工具覆盖、案例、摘要、禁词和体积 |
| §6.5 文档与版本 | [版本源](../../../../release/versions.json) 和生成文件同步。8 份正式文档独立审计修正四项后复检 CLEAN |
| §8、§10 发布验收 | 两份全量脚本最终通过。双清单核验、同签名手机覆盖、Windows 新探针独立闭环与释放后准入检查通过。依赖方切换归用户管理 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 测试文件与模块声明 | 增加独立的 `discovery_test.go`，直接使用仓库已有版本的 `jsonschema-go` 交叉检查解码器。同步 `go mod tidy` 的直接引用分类，未改变依赖版本。原 `act_watch_test.go` 的约束仍适用，保留原样。另同步 `result_parity_test.go` 指纹和 `catalog_test.go` 的节点提示拼写 |
| 全量测试现场 | 首轮非引擎枚举到未跟踪的旧实验包，改在同一 Git 暂存树的独立导出中执行。引擎暴露原有等待竞态，单独[修复测试同步](../../../verification/recovery-test-synchronization.md)后再验。未修改引擎生产代码 |
| 字节差异 | SDK 工具数组比静态估算多 115 B，按 §7.3 使用实测值。内容摘要匹配 |
| 未执行项 | 按用户指定跳过提案审阅及最后两项文案的针对性行为复测。未将历史成绩当作新版效果。未代用户安装宿主 Skill、刷新目录或重连，独立探针仅验服务交付 |

---

## 附：本提案不改变的事项

- 设备引擎对会话、租约、观察、输入和收尾的唯一权威。
- 工具调用 JSON、HTTP 和控制同步字段、错误码、操作 ID 与结果格式。
- 用户停止优先级、借入任务的实际保护条件、消息保存与本机已读语义。
- 历史评测的题目、评分、模型结果和原始快照。
