# 提案：为 wait_for 的 query/absent_query 增加正则匹配模式

状态：已实现。

基线提交：`d3d41ab8bad41fa0db7d33792e177552d181b6f8`（分支 `master`，2026-12-11）。

适用范围：HTTP `POST /api/wait_for`、Go 客户端 `Client.WaitFor` 与手机 Streamable HTTP MCP 的 `wait_for`。`inspect.query`、`app(find)` 与 `act` 目标匹配保持字面语义，不在本次范围。

影响范围：`internal/protocol`（请求结构、严格解码、编码与正则准入校验）、`internal/engine`（等待期匹配与终帧复评）、`internal/mcp`（工具 schema、描述与透传）、`internal/httpapi`（准入测试）、`eval/mobile_use_eval`（测试客户端参数）、`skills/mobile-use/SKILL.md`（调用方指引）、正式文档、`README.md`、`release/versions.json` 与生成版本常量。

契约（`/api/*` 字段与 `contract_version`）：改变。`wait_for` 新增可选 `query_mode: "literal" | "regex"`，默认 `literal`；共同契约 `49 → 50`。若并行提案 `act-double-tap-and-pinch` 先落地并占用 `50`，本次顺延为 `51`，最终以 `release/versions.json` 为准。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/protocol/requests.go`、`internal/protocol/encode.go`、`internal/engine/wait_for.go`、`internal/engine/inspect.go`、`internal/engine/control_activity.go`、`internal/mcp/schema.go`、`internal/mcp/server.go`、`release/versions.json`）。

---

## 0. 摘要

`wait_for` 的 `query`/`absent_query` 当前只支持大小写折叠后的字面子串。本提案增加可选 `query_mode: "literal" | "regex"`，默认 `literal`；`regex` 使用 Go 标准库 RE2，在同样的公开树字段与可见范围内做逐字段、非锚定搜索，隐式忽略大小写，准入时编译并拒绝非法模式、最小匹配宽度为 0 的模式与超过编译规模上限的模式。字面路径保持逐字节不变，`trigger`/`matched`/`quality`、工作位、采样策略与超时语义均不变。`inspect.query`、`app(find)`、PCRE 的 lookaround/backref、跨字段匹配不在本次范围。

## 1. 问题

### 1.1 现象与代价

- 以 `{"query":"第\\d+页"}` 调用时，服务把 `\d+` 当作普通字符；只有界面出现完全相同的 `第\d+页` 才命中，常见的 `第 3 页` 不会命中。匹配实现是 `strings.Contains(foldText(field), foldText(query))`，没有任何正则解释：[inspect.go:276-290](../../../internal/engine/inspect.go#L276-L290) · [wait_for.go:696-721](../../../internal/engine/wait_for.go#L696-L721)。
- 同类动态文案无法表达：`剩余 \d+ 秒`、`\d+%`、`\d{2}:\d{2}`、`.*:id/btn_.*` 这类 resource；`query` 与 `absent_query` 只能靠多个字面片段近似，或者退回外层轮询。
- 外层轮询的代价是每次尝试一次 HTTP 往返、一次服务端树读取和一轮 Agent 决策。同一份实测中单次无图 `observe` 的 p50 约 48–90ms，`wait_for` 一次命中约 104ms：[tool-call-latency-20261210.csv:43-54](../../../maintenance/verification/tool-call-latency-20261210.csv#L43-L54) · [:74](../../../maintenance/verification/tool-call-latency-20261210.csv#L74)。`wait_for` 本来就在服务端按 600ms 间隔采样，把条件判断留在一次调用内才是它要消除的成本。
- 没有其他工具能表达“出现任意形如 `第N页` 的文本”或“`加载中`/`加载失败` 任意一个消失”。

### 1.2 证据链

| 现行事实 | 位置 |
| --- | --- |
| 请求结构只有字面字符串与 `Has*` presence 位，没有匹配模式 | [requests.go:84-99](../../../internal/protocol/requests.go#L84-L99) |
| 解码只校验 256 码点、非全空白、`query != absent_query` | [requests.go:661-743](../../../internal/protocol/requests.go#L661-L743) |
| 匹配逐节点、逐字段（每个 `label` 段、`value`、`hint`、`resource`），大小写折叠子串 | [inspect.go:276-290](../../../internal/engine/inspect.go#L276-L290) |
| 折叠实现含 simple fold 与多字符展开（`ß→ss`、`ﬁ→fi` 等） | [inspect.go:299-338](../../../internal/engine/inspect.go#L299-L338) |
| 每帧命中与 `stable` 门禁共用同一帧 | [wait_for.go:305-324](../../../internal/engine/wait_for.go#L305-L324) |
| 终帧 `matched` 在发布帧上独立复评 | [wait_for.go:634-650](../../../internal/engine/wait_for.go#L634-L650) |
| 引擎准入补折叠等价矛盾检查 | [wait_for.go:107-109](../../../internal/engine/wait_for.go#L107-L109) |
| MCP 严格解码后重编码到设备服务，字段需贯通两层 | [server.go:679-695](../../../internal/mcp/server.go#L679-L695) |
| MCP schema 是闭集，未知成员拒绝 | [schema.go:157-203](../../../internal/mcp/schema.go#L157-L203) |
| 控制 App 的 `wait_for` 短标签携带条件原文（空白折叠、24 rune 截断） | [control_activity.go:346-369](../../../internal/engine/control_activity.go#L346-L369) |
| 原 `wait_for` 提案明确不开放正则/多选择器 | [wait-for.md:27,88](wait-for.md#L27) |
| 单帧公开树规范上限 128 KiB | [engine.go:234](../../../internal/engine/engine.go#L234) |

### 1.3 为什么直觉会出错

- **用元字符或 `/.../` 自动识别正则**：UI 文案里 `.`、`[`、`*`、`+`、`?`、`(`、`|`、`\` 很常见（`1.5x`、`[已读]`、`50%`）。自动识别会把现有字面调用静默改成另一种语义，甚至把合法文案判成语法错误。必须显式选择模式。
- **用 `foldText` 折叠正则模式**：折叠会改写转义与字符类，`\D` 会变成 `\d`，`[A-Z]` 会变成 `[a-z]`，语义被破坏。正则模式只能用 `(?i)` 表达默认忽略大小写；于是字面模式的折叠等价矛盾检查也不能套到正则模式上。
- **把整棵树或整个节点的字段拼成一个字符串再匹配**：字面模式是逐字段匹配，拼接会让模式跨越 `resource` 与 `label` 等无关内容，产生字面模式没有的命中，也让 `matched` 的语义漂移。
- **引入 PCRE 支持 lookaround/backref**：树文本来自被观察应用，属于不可信输入；回溯引擎可能把单帧读取拖出 `FrameTimeout=16s` 的预算。项目构建目标是 `CGO_ENABLED=0`，引入 C/C++ 正则库还会破坏这一约束。
- **只在 `strings.Contains` 分支上替换成正则**：会漏掉准入期编译、零宽度模式、编译规模上界、字面/正则矛盾检查的差异、每帧重复编译和错误文本泄出模式原文。

## 2. 目标与非目标

目标：

1. `wait_for` 增加可选 `query_mode`。`"regex"` 时 `query`/`absent_query` 按 Go RE2 解释；`"literal"` 或缺省时行为与现状完全一致。
2. 正则模式沿用同一公开树范围与字段集合：`reported_visible_with_context` 的每个 `label` 段、`value`、`hint`、`resource`；逐字段、非锚定搜索，默认忽略大小写。
3. 非法模式、零宽度模式与编译规模超限在设备工作前返回 `422 invalid_request`；不占工作位、不读设备。
4. 结果面不变：不新增字段，不改变 `trigger` 优先级、`matched` 顺序、`quality`、采样、期限、撤销与提交门禁。
5. 不新增控制同步通道；`wait_for` 的既有 `target` 短标签仍按现状携带条件原文（≤24 rune、空白折叠、截断）。模式原文不进入事件日志、错误正文或恢复账本；语法/零宽错误只带受控消息与 `field` 详情，编译规模超限另带 `limit`。
6. 契约、MCP schema、客户端编码、正式文档与版本源保持一致。

非目标：

1. 不把正则能力扩展到 `inspect.query`、`app(find)` 或 `act` 的目标匹配。
2. 不支持 lookaround、backreference、PCRE 扩展或 UIAutomator/XPath 选择器。
3. 不允许跨字段、跨节点或整树拼接匹配。
4. 不改变 `stable` 摘要、视觉分类、截图或设备读取路径。
5. 不改变采样策略（`MinDwell=600ms`、`StableFrames=3`、`MaxSamples=80`、`FrameTimeout=16s`）与 `wait_for` 工作期限。
6. 不新增工具，不新增结果成员，不改变 `contract_version` 之外的响应形状。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 不做 | 维持字面子串 | 零改动 | 动态文案仍靠外层轮询；无法表达交替/字符类/resource 模式 |
| R2 `query_mode` 枚举（选择） | 新增可选 `query_mode: "literal" \| "regex"`，同时作用于两个条件；RE2；默认 `literal` | 一个请求字段；同一调用不能一个字面一个正则 | 模式拼写错误在准入期拒绝；多字符大小写展开不覆盖（见 §7.2） |
| R3 每条件独立开关 | `query_regex`/`absent_query_regex` 布尔或独立字符串字段 | 多 2 个字段、互斥组合与 schema 分支；可混合字面与正则 | 字段组合更多，调用方更容易同时传两套；文档矩阵变大 |
| R4 自动识别正则 | 按元字符或 `/.../` 自动切换 | 无新字段 | 现有字面调用静默变义；文案中的元字符会被误判，破坏兼容性 |
| R5 PCRE/回溯引擎 | 支持 lookaround/backref | 额外依赖；`CGO_ENABLED=0` 约束受威胁 | 不可信树文本可触发 PCRE 式灾难性回溯，拖垮单帧预算 |
| R6 同时改 `inspect` | 复用同一模式字段 | 查询语义统一 | `inspect` 有分页、字节预算、`truncated` 与历史树结果面，测试与文档范围显著扩大 |

选择 R2。理由是它用最少的新增公开面表达显式意图，保留字面默认的完全兼容，并把模式选择限制在 `wait_for` 一个工具内。R3 的混合能力通过 `\Q...\E` 转义或正则交替即可在 R2 内表达，不值得增加两个字段与组合校验。R4/R5 的失败模式分别破坏兼容性与预算边界。R6 留作后续独立提案：`inspect` 的查询是历史只读视图，和等待的命中语义、结果预算不同，不应被本次变更顺带改变。

范围默认取 `wait_for` 单工具；该默认与 R2、以及 §4 的匹配语义一起列入 §9.2，待用户确认或修订。

## 4. 判据

### 4.1 准入判据

| 输入 | 结论 |
| --- | --- |
| 缺省 `query_mode` | 字面模式，行为与现状一致 |
| `query_mode: "literal"` | 字面模式；允许显式写出，线上 presence 保留 |
| `query_mode: "regex"` | 正则模式；`query`/`absent_query` 至少出现一个才有实际作用 |
| `query_mode` 为其他字符串、非字符串或显式 `null` | `422 invalid_request` |
| `query_mode` 出现但 `query`/`absent_query` 都省略 | 接受，不产生效果；纯 sleep/仅 `stable` 路径不受影响 |
| `query`/`absent_query` 长度/空白 | 两种模式都保持 1–256 码点且非全空白 |
| 两条件原串相等 | 两种模式都拒绝 |
| 字面模式两条件 `foldText` 相等 | 拒绝（现状） |
| 正则模式两条件折叠相等 | **不检查**：`\D` 与 `\d` 是相反条件，折叠会误判 |
| 正则语法错误 | `422 invalid_request`；受控消息与 `field` 详情，不回显模式或 Go 解析错误原文 |
| 正则最小匹配宽度为 0 | 拒绝：`.*`、`a*`、`a?`、`^`、`$`、`\b`、`a{0}`、`(?:)` 等 |
| 含零宽元素但整体最小宽度大于 0 | 接受：`^第\d+页$`、`第\s*\d+\s*页`、`.*:id/btn_.*`、`a{0}b` |
| 编译后程序超过 4096 条指令 | `422 invalid_request`；受控消息与 `field`/`limit` 详情 |
| `stable`/`full`/`image` | 不变 |

正则模式的准入校验只解析与编译表达式，不分配观察、不占工作位、不接触设备。解码层拒绝之后，引擎准入再做一次编译作为防御，非法模式返回同一受控错误。

### 4.2 匹配判据

- **范围**：与字面模式完全相同，只检索服务公布的 `reported_visible_with_context` 完整公开树；视口外与隐私抑制内容不参与。
- **字段**：每个节点的每个 `label` 段、`value`、`hint`、`resource` 分别独立测试；不拼接字段，不跨节点。`resource` 使用完整源值，与字面模式一致。
- **搜索方式**：`regexp.MatchString` 的非锚定搜索。`^`/`$` 默认锚定该字段的首尾；`(?m)` 行模式、`(?s)` 点跨行、`(?-i)` 大小写敏感均可由调用方使用。
- **大小写**：编译时统一加 `(?i)` 前缀，因此默认忽略大小写；`(?-i)` 或 `(?-i:...)` 可覆盖。
- **宽度**：表达式的最小匹配宽度必须大于 0。该判据按 `regexp/syntax` 语法树计算，不是“能否匹配空输入”的近似；因此 `\b` 单用也被拒绝。零宽元素（`^`、`$`、`\s*`、`.*`）可以出现在整体宽度大于 0 的模式里。
- **编译规模**：`syntax.Compile(parsed.Simplify())` 后的指令数必须不超过 `MaxQueryRegexProgram=4096`；该上界用于约束单帧扫描成本与保留内存，不改变匹配语义。检查发生在编译之后，因此超限模式仍会先按 Go 自身上限完整展开一次才被拒绝。
- **可读门槛**：`query` 与 `absent_query` 仍要求 `hasReadableContent`；`absent_query` 的“消失”仍要求至少一个非 `context` 内容节点，空根过渡帧不触发。
- **命中**：`query` 命中 = 任一节点的任一字段匹配；`absent_query` 命中 = 帧可读且整树无任何字段匹配。
- **终帧复评**：发布帧用同一 matcher 重新计算 `matched`；终帧来源（复用命中帧、`terminal_reuse`、`terminal_capture`）不变。

### 4.3 结果判据

- `trigger` 仍只取 `query`/`absent_query`/`stable`/`timeout`，优先级 `query > absent_query > timeout`。
- `matched` 仍按 `["query","absent_query","timeout"]` 固定顺序输出子集；正则模式不新增成员。
- `observation.quality`、`stop_reason`、`samples`、`elapsed_ms` 的算法不变。
- 模式原文不进入事件日志、错误正文或恢复账本；控制同步仅沿用既有 `target` 短标签；结果不携带命中文本。

### 4.4 不进判据

- 不做 OCR，不以截图或视觉分类替代公开树文本。
- 不推断业务状态；未命中仍只说明公开树没有匹配，不证明应用未加载或页面未变化。
- 不以正则表达式改变 `stable` 的内容摘要；摘要仍忽略 `bounds`/`ref` 与无动作叶文本。
- 不检查两个正则的语义等价或互斥；除原串相等外，只做语法、宽度与编译规模准入。

## 5. 算法

### 5.1 准入与编译

```text
decode (HTTP 或 MCP):
  query_mode 原样保存：""（省略）/ "literal" / "regex"
  校验枚举、null、原串相等
  literal: 校验长度/非空白；引擎再查 foldText 相等
  regex:   对每个出现的条件调用 CompileWaitQuery(name, pattern)

engine WaitFor:
  只做防御性 CompileWaitQuery（解码已保证正常路径合法）
  失败 -> finishObserveError(op, "admission", err)，不 acquireWaitWork
  成功 -> matcher 持有编译结果与 Has 位
```

`CompileWaitQuery` 的规则：

```text
expression = "(?i)" + pattern
parsed, err = syntax.Parse(expression, syntax.Perl)
if err != nil: return Invalid(name + " 正则语法无效").WithDetail("field", name)
if regexCanMatchEmptyWidth(parsed):
    return Invalid(name + " 正则最小匹配宽度必须大于 0").WithDetail("field", name)
prog, err = syntax.Compile(parsed.Simplify())
if err != nil: return Invalid(name + " 正则语法无效").WithDetail("field", name)
if len(prog.Inst) > MaxQueryRegexProgram:
    return Invalid(name + " 正则编译规模超过上限").WithDetail("field", name).WithDetail("limit", MaxQueryRegexProgram)
re, err = regexp.Compile(expression)   // 与 syntax.Parse/Compile 同源；仅作防御
if err != nil: return Invalid(name + " 正则语法无效").WithDetail("field", name)
return re
```

`regexCanMatchEmptyWidth` 只看语法树的结构性最小宽度（只需布尔值，避免嵌套重复计数溢出）：

```text
Literal:          len(Rune) == 0
CharClass/AnyChar/AnyCharNotNL: false
Capture:          recurse(Sub[0])
Concat:           全部 Sub 可空
Alternate:        任一分支可空
Plus:             recurse(Sub[0])
Repeat:           Min == 0 或 recurse(Sub[0])
Quest/Star/EmptyMatch/BeginLine/EndLine/BeginText/EndText/WordBoundary/NoWordBoundary: true
NoMatch:          false
```

`Concat` 采用“全部子项可空才可空”，因此 `^第\s*\d+\s*页$`、`.*:id/btn_.*`、`a{0}b` 通过；单独 `^`、`$`、`\b`、`a{0}` 或 `(?:)` 被拒绝。`Literal: len(Rune)==0` 在 Go 解析器里通常归一为 `EmptyMatch`，保留该项只作完整性，不作为主要判据。

### 5.2 匹配与轮询

```text
matcher := {regex bool, foldedQuery/foldedAbsent string,
            queryRE/absentRE *regexp.Regexp, hasQuery/hasAbsent bool}
mode := req.EffectiveQueryMode()   // "" -> literal

每帧:
  readable = hasReadableContent(frame.tree)
  queryHit = hasQuery && readable &&
             (regex ? treeMatchesRegex(frame.tree, queryRE) : treeMatchesFolded(frame.tree, foldedQuery))
  absentHit = hasAbsent && readable &&
              (regex ? !treeMatchesRegex(frame.tree, absentRE) : !treeMatchesFolded(frame.tree, foldedAbsent))
  stableHit = run.consecutive >= policy.StableFrames
  ... 退出分支与等待期完全沿用现状 ...
```

`treeMatchesRegex` 与 `nodeMatchesRegex` 复用字面模式的字段枚举顺序：先每个 `label` 段，再 `value`/`hint`/`resource`，再子节点；只把字段比较从折叠子串换成 `re.MatchString`。

### 5.3 时间轴

```text
T0 准入
  ├─ 严格解码（模式/长度/空白/原串相等/正则编译）
  ├─ 引擎矛盾检查与防御性编译
  └─ acquireWaitWork（失败路径尚未占工作位）
T1 等待期
  ├─ 每帧读取 → 投影/摘要（不变）
  ├─ query/absent 命中（matcher，内存）
  └─ stable 门禁（不变）
T2 终帧
  ├─ 复用命中帧 / terminal_reuse / terminal_capture（不变）
  ├─ waitMatched 用同一 matcher 复评
  └─ 提交门禁、发布新 O（不变）
```

失败、超时、采样守卫、STOP/end/断连与提交门禁的行为均不变。正则匹配是纯内存操作，不新增等待点，也不扩大状态锁范围。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/protocol/requests.go` | `WaitForRequest` 增加 `QueryMode string`（wire 原样：`""`/`literal`/`regex`）与常量 `QueryModeLiteral`/`QueryModeRegex`、`MaxQueryRegexProgram=4096`；`EffectiveQueryMode()` 把 `""` 解释为 `literal`；`DecodeWaitFor` 增加 presence/wire 成员、`null` 拒绝与枚举校验；新增导出的 `CompileWaitQuery(name, pattern)`（解码与引擎共用）；矛盾检查按模式拆分 |
| `internal/protocol/encode.go` | `WaitForRequest.Encode` 校验枚举；`QueryMode != ""` 时写 `query_mode`（保留显式 `literal`/`regex`），省略时不写 |
| `internal/engine/wait_for.go` | 新增 `waitMatcher` 与 `compileWaitMatcher`；准入检查改为模式相关；`pollWaitConditions`、`completeWaitCapture`、`waitMatched` 使用 matcher；不改等待循环结构 |
| `internal/engine/inspect.go` | 把 `nodeMatchesQuery` 的字段枚举抽成接受 `func(string) bool` 的内部函数，字面子串与正则共用同一字段顺序 |
| `internal/mcp/schema.go` | `wait_for` schema 增加 `query_mode` 枚举属性；更新工具描述与 `query`/`absent_query` 描述（英文、面向调用方）；保留 `TestToolDescriptionsAreCallerOriented` 现有必需片段，描述不得出现 `422` |
| `internal/mcp/server.go` | 把 `request.QueryMode` 透传给 `service.WaitFor` |
| `internal/mcp/server_test.go` | 增加 `query_mode` 透传断言（假设备服务捕获 `/api/wait_for` 请求体） |
| `internal/httpapi/wait_for_test.go` | 增加正则/模式的准入拒绝用例 |
| `internal/protocol/*_test.go` | 解码、编码、`EffectiveQueryMode`、`CompileWaitQuery`、宽度/程序规模判据与错误不回显用例 |
| `internal/engine/wait_for_test.go` | 正则命中/消失/字段/大小写/终帧/无设备读取/矛盾差异/无条件 no-op/日志白名单用例 |
| `internal/mcp/schema_test.go` | schema 属性、枚举与描述子串断言 |
| `eval/mobile_use_eval/mcp_client.py` | `wait_for()` 增加可选 `query_mode` 参数（测试客户端） |
| `release/versions.json` | `release_version`、`contract_version`、`android_version_code`、`source_commit` 按单一版本源更新 |
| `internal/protocol/version_generated.go`、`android-control/.../GeneratedVersion.java`、`strings_version.xml`、`AndroidManifest.xml` | 运行 `scripts/generate-version.ps1` 生成，不手改 |
| `docs/`、`README.md`、`skills/mobile-use/SKILL.md` | 契约、示例、版本基线同步（见 §6.5） |

### 6.2 配置与取值

| 项 | 取值 | 依据 |
| --- | --- | --- |
| `query_mode` | `literal`（默认）/`regex` | 显式选择，避免自动识别破坏现有字面调用 |
| 模式长度 | 1–256 码点（原始字符串） | 沿用 `MaxQueryRunes` |
| 正则引擎 | Go `regexp`（RE2 语法） | 线性/有界执行、纯 Go、适配 `CGO_ENABLED=0` |
| 默认大小写 | 忽略（`(?i)` 前缀） | 与字面模式现有折叠语义一致 |
| 最小匹配宽度 | `> 0` | 拒绝零宽退化条件，准入期确定 |
| 编译规模 | 指令数 `≤4096` | Go 自带约 3.3M 条指令的上界不足以保证单帧成本；本提案收紧到固定常量 |
| 编译次数 | 直连 HTTP 为解码与引擎各一次；MCP 拓扑为适配器解码、服务端解码与引擎共三次；每次内部两遍 Parse/Compile；每帧复用 | 模式 ≤256 码点、程序 ≤4096 指令；避免每帧编译 |
| 版本 | `0.66.0` / `50` / versionCode `69` | 新增 `/api/*` 请求字段必须递增共同契约（[release.md:40](../../../docs/release.md#L40)）；与并行提案冲突时顺延 |
| `source_commit` | 实现提交的父提交 | 沿用现有版本源惯例；由 `scripts/build-release.ps1` 核验干净工作树 |

### 6.3 日志与可观测性

- 不新增事件或日志键；`wait.done` 保持 `operation_id`、`trigger`、`samples`、`stable`、`ms`。
- 模式原文、命中文本、`regexp` 解析错误原文不进入 `eventlog`、错误正文或恢复账本。
- 正则错误使用受控消息（`query 正则语法无效`、`query 正则最小匹配宽度必须大于 0`、`query 正则编译规模超过上限`）；语法/零宽错误只带 `field`，规模超限另带 `limit`；错误详情不包含模式片段。
- 控制 App 的 `wait_for` 展示仍复用 `controlWaitActivity` 的 `target` 短标签（条件原文经 `normalizeControlText` 折叠空白、`clipControlText` 截断到 24 rune，[control_activity.go:346-369](../../../internal/engine/control_activity.go#L346-L369)），不新增通道；该既有行为不因正则模式改变。
- 如需观察正则模式的采用率，后续单独提案增加受控枚举键；本次不扩大日志面。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威 | 不变。匹配只由 `internal/engine` 的等待协程持有；解码层的编译只用于准入、结果丢弃，不跨层传递，HTTP/MCP/客户端不保存第二份匹配权威 |
| STOP 不等待 | 不变。编译与匹配为内存操作；等待循环的撤销检查、`pauseInterruptible` 与提交门禁不变 |
| 单向消费 | 不变。`O` 认领与 `P` 行为不受影响 |
| 提交条件化 | 不变。终帧仍用同一 matcher 在发布帧上复评，STOP 后的迟到候选仍不能发布 |
| 状态锁短小 | 不变。编译发生在工作位之外；匹配在等待协程内、不持 `e.mu`，不等待设备/磁盘/网络 |
| 严格接入 | 加强。新增字段参与未知成员、重复键、大小写变体、`null`、类型与枚举校验 |
| 三态与省略 | 不变。`QueryMode` 按 wire 原样保存（`""`/`literal`/`regex`）；`EffectiveQueryMode()` 把省略解释为 `literal`；`query`/`absent_query` 的 presence 语义不变 |
| 事实分层 | 不变。`trigger`/`matched`/`quality` 仍分别表达，正则不新增事实 |
| 恢复屏障 | 不变。等待不写账本，模式不持久化 |
| 日志白名单 | 加强。只记录既有枚举/计数，不记录模式与命中文本 |
| 消息边界 | 不适用。`notify` 不经 `wait_for` |
| 文档边界 | 提案期只改 `maintenance/`；实现后同步 `docs/` 并过文档审计 |

### 6.5 契约与文档影响

| 文件 | 更新 |
| --- | --- |
| `docs/interface.md` | `:11`/`:28` 全局契约头 `49 → 50`；`:39` 的 `null` 字段清单加入 `query_mode`；`:457` 控制同步示例与 `:473` `/health` 示例；§14（`:755` 起）增加 `query_mode` 行、正则示例、匹配/宽度/4096 指令/错误判据 |
| `docs/mcp.md` | `:12` mermaid `Contract 49`；`:50` 参数摘要增加 `query_mode`、RE2 边界与 4096 指令上限 |
| `docs/architecture.md` | `:38` mermaid `Contract 49`；`:172` 条件等待段落补充正则模式；`:337` 版本基线 `0.65.0/49/68 → 0.66.0/50/69` |
| `docs/integration.md` | `:43`、`:159`、`:167`、`:380` 契约头示例；§3.2（`:242`）增加正则示例与“显式模式、默认字面”的说明 |
| `docs/client.md` | `:23` 契约号；`:81` `WaitFor` 方法规则；`:98` 编码规则（`QueryMode` presence）；`:107` `WaitForRequest` 成员说明 |
| `docs/control-protocol.md` | `:5`、`:26`、`:38-40`、`:62`、`:88`、`:154`、`:160` 契约版本号与示例 |
| `docs/release.md` | `:34-40` 版本表与递增说明（契约 `50`、release `0.66.0`、versionCode `69`） |
| `docs/quickstart.md` | `:141` 契约号示例 |
| `docs/runbook.md` | `:56`、`:58`、`:117` 发行版本、契约号与请求头 |
| `docs/benchmark.md` | `:5` 版本基线 |
| `README.md` | `:5`/`:6` 徽章；`:59` mermaid；`:89` 契约头；`:129` 版本基线 |
| `skills/mobile-use/SKILL.md` | `:75` Waiting 条目补充 `query_mode` 的正则用法；文件有 16384 B 上限，只做最小增量 |
| `release/versions.json` | 唯一手改版本源（四个字段）；其余生成文件由 `scripts/generate-version.ps1` 产出 |

`contract_version` 变化的判据是新增 `/api/*` 请求字段（[release.md:40](../../../docs/release.md#L40)）；本次虽为可选字段且默认保持旧行为，仍按该规则递增。MCP 工具目录指纹随 schema 变化，由 `scripts/build-release.ps1`/`scripts/build-host-tools.ps1` 重新计算并写入清单，不手改。实现时以 `rg` 搜索 `0.65.0`、`"49"`、`versionCode` 补漏；以上行号以基线提交为准，代码/文档前进后重新核对。

## 7. 预期效果与能力边界

### 7.1 能治什么

- 动态页码、计数器、百分比、时间戳：`第\s*\d+\s*页`、`剩余 \d+ 秒`、`\d+%`、`\d{2}:\d{2}`。
- 多状态等待：`加载(中|失败)`、`(登录|注册)成功`。
- resource 形态：`.*:id/btn_.*`。
- 默认忽略大小写，也可用 `(?-i)` 局部关闭；`(?s)`/`(?m)` 可按需使用。
- 同一次 `wait_for` 内完成“出现/消失”的复杂条件，避免外层 `observe`/`inspect` 轮询。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| lookaround、backreference、条件分支等 PCRE 特性 | Go RE2 不支持；需要这些特性应改用别的方案，不能引入回溯引擎 |
| `straße` 与 `STRASSE`、`ﬁ` 与 `FI` 的多字符大小写展开 | RE2 的 `(?i)` 只做 Unicode simple fold，不展开多码点；字面模式仍支持这些展开，正则模式需写成显式交替或用字面模式 |
| 模式跨 `label`/`value`/`hint`/`resource` 或跨节点 | 保持逐字段匹配，不拼接无关字段 |
| 视口外、隐私抑制、Canvas/视频内部文字 | 与字面模式相同的可见范围限制；正则不引入 OCR |
| `.*`、`a*`、`\b` 这类最小宽度为 0 的模式 | 准入拒绝；零宽模式不消耗文本，`query` 会在任意含可读字段的帧上命中，`absent_query` 几乎永不满足，条件失去区分力 |
| 计数重复展开后超过 4096 条指令的模式（如 `(?:abcdefghij){500}`） | 准入拒绝；简化模式或缩小重复范围。该示例在解析期合法（外层重复 500 ≤1000），指令数约 5002 |
| `inspect.query`、`app(find)` 的正则 | 本次范围之外；需要时各自立提案 |
| 空根/过渡帧上的 `absent_query` 命中 | 最小可读证据门槛不变 |
| 业务状态或加载完成与否的推断 | 只描述公开树是否匹配，未命中不证明业务未发生 |

### 7.3 成本

- **准入**：每个出现的条件在解码与引擎各编译一次（MCP 拓扑下解码出现两次）；编译包含 `syntax.Parse`、`syntax.Compile`（用于程序规模判据）与 `regexp.Compile`。准入通过的调用受 ≤256 码点与 ≤4096 指令约束；超限模式的拒绝必须先按 Go 自身上限完整展开一次（一次性、有界），因此 4096 约束的是保留内存与通过后的单帧成本，不是拒绝路径的瞬时内存。实际耗时写入验证记录，不在提案里写未取证的毫秒数。
- **每帧**：与字面模式相同的节点/字段扫描；单帧最坏 `O(树文本量 × 编译指令数)`，指令数 ≤4096，公开树规范上限 128 KiB；不增加设备读取或 HTTP 往返。
- **内存**：每调用最多两个编译结果（仅在 `regex` 模式且对应条件存在时），程序受 4096 指令约束；无缓存、无全局状态。
- **请求体**：增加约 20–30 字节；16 KiB 上限不变。
- **代码复杂度**：新增编译/宽度/规模校验辅助函数与 matcher 分支；字面路径保持原函数，回归面小。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `TestWaitForRegexQueryHit`（反向对照：基线因未知成员返回 422） | `trigger=query`，发布新 `O`，`matched=["query"]` |
| `TestWaitForRegexAbsentQuery` | 出现时不命中，消失后命中 `absent_query` |
| `TestWaitForRegexPerFieldNoCrossField` | 模式同时覆盖两个字段的片段不命中；单字段命中 |
| `TestWaitForRegexResourceField` | `.*:id/...` 命中 `resource` |
| `TestWaitForRegexCaseInsensitiveDefault` | 大小写不同仍命中 |
| `TestWaitForRegexInlineCaseSensitive` | `(?-i)` 后大小写不同不命中 |
| `TestWaitForRegexStableGate` | 正则条件与 `stable=true` 组合仍要求连续 3 帧 |
| `TestWaitForRegexFinalFrameMatched` | 终帧复评使用同一 matcher，`matched` 与终帧一致 |
| `TestWaitForRegexInvalidPatternRejectedBeforeWork` | 422；fake 设备读取计数为 0、工作位未占用 |
| `TestWaitForRegexEmptyWidthRejected` | `.*`/`a*`/`a?`/`^`/`$`/`\b`/`a{0}`/`(?:)` 全部 422 |
| `TestWaitForRegexZeroWidthInsideAccepted` | `^第\s*\d+\s*页$`、`.*:id/btn_.*`、`a{0}b` 被接受并命中 |
| `TestWaitForRegexProgramTooLargeRejected` | `(?:abcdefghij){500}`（约 5002 指令）422 且快速返回；`(?:abcdefghij){100}`（约 1002 指令）被接受 |
| `TestWaitForRegexFoldedContradictionNotApplied` | `\D` + `\d` 被接受；只有原串相等被拒 |
| `TestWaitForQueryModeNoConditionsIsNoop` | `query_mode:"regex"` + 纯 sleep/仅 `stable` 被接受，行为不变 |
| `TestDecodeWaitForQueryModeStrict` | 未知值、`null`、非字符串全部 422；省略与显式 `literal` 均接受 |
| `TestWaitForQueryModePresenceRoundTrip` | 省略不写、显式 `literal`/`regex` 写入并往返相等 |
| `TestWaitForRequestEncodeQueryMode` | 非法枚举拒绝；`regex` 正确编码 |
| `TestMCPWaitForQueryModePassthrough` | 假设备服务收到的 `/api/wait_for` 请求体含 `"query_mode":"regex"` |
| `TestWaitForRegexDoesNotLogPattern` | 日志缓冲区包含 `trigger`/计数，不包含模式原文 |
| `TestMCPSchemaWaitForQueryMode` | schema 含枚举属性，描述包含 RE2/默认忽略大小写边界 |
| `TestWaitForLiteralBehaviorUnchanged` | 现有字面用例全量通过，折叠、矛盾检查与 `matched` 不变 |
| `TestRegexCanMatchEmptyWidth` | 语法树宽度判据的正反样例（含 `Concat` 全可空） |
| `BenchmarkWaitRegexMatch`（记录用） | 128 KiB 合成树与 4096 指令上界内的单帧匹配耗时，作为 §7.3 的实测依据 |

### 8.2 实机/系统级

按发布交付默认范围执行（用户可调整当次范围）：

1. `scripts/build-release.ps1` 生成清单，`scripts/verify-manifest.ps1` 核验；同一源码提交构建并替换 Windows 主机的 `build/mcp-probe.exe`。
2. 核验主机清单后，以同签名覆盖安装手机单 APK（保留 App 私有数据），打开控制 App，确认 `/health` 返回本次发行契约号（预期 `50`，冲突时按实际），手机 HTTP MCP 可启动。
3. 经 `adb forward` 转发手机服务端口与 HTTP MCP 端口，用新探针独立验证手机 HTTP MCP：至少覆盖 `wait_for` 的 `query_mode:"regex"` 命中、`(?-i)` 反例、`absent_query` 消失、非法模式 422（语法/零宽度/编译规模）。
4. 最小实机闭环：在一个稳定页面用正则 `query` 命中（如 `设置|Settings`），确认 `trigger=query`、`matched`、新 `O`；同页用字面 `query` 回归，确认字面行为未变。
5. 记录区分：磁盘替换、独立进程验证与依赖方切换分别记录；依赖 Agent 的配置与重连由用户处理。
6. 没有可用设备时，在验证记录中明确写“未执行”，不把单元测试或构建成功写成实机验证。

### 8.3 记录

写入 `maintenance/verification/wait-for-regex-query.md`，注明实现提交、构建命令、设备/环境、实际执行命令与真实结果。全量测试由主代理亲自执行：非引擎包使用 `scripts/test-nonengine.ps1`，引擎包使用 `scripts/test-engine.ps1`；不在实现阶段反复重跑同一部分碰结果。涉及 `docs/` 的变更在最终提交前由独立只读文档审计 subagent 审核，提交说明注明审计结论。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 范围 | 仅 `wait_for`；`inspect.query`、`app(find)` 保持字面 |
| 接口形态 | `query_mode: "literal" \| "regex"`，默认 `literal`，同时作用于两个条件 |
| 模式字段语义 | wire 原样保存 `""`/`literal`/`regex`；`EffectiveQueryMode()` 把省略解释为 `literal` |
| 引擎 | Go `regexp`（RE2 语法），纯 Go，`CGO_ENABLED=0` 可用 |
| 大小写 | 默认 `(?i)`；`(?-i)` 可覆盖 |
| 字段与范围 | 逐字段、非锚定；`label`/`value`/`hint`/`resource`；公开可见树 |
| 空宽度 | 最小匹配宽度必须大于 0（按语法树判定，`Concat` 全部子项可空才拒绝） |
| 编译规模 | `MaxQueryRegexProgram=4096` 条指令 |
| 矛盾检查 | 原串相等两种模式都拒绝；折叠相等仅字面模式 |
| 无条件模式 | `query_mode` 与两个条件都缺省时接受，不产生效果 |
| 失败时机 | 非法模式/零宽度/规模超限在设备工作前 422，不占工作位 |
| 日志 | 不记录模式原文、命中文本或解析错误原文 |
| 控制同步 | 不新增通道；既有 `target` 短标签继续携带条件原文（≤24 rune、空白折叠、截断） |
| 结果面 | 不新增字段，`trigger`/`matched`/`quality`/采样/期限不变 |
| 版本 | 契约 `49 → 50`、release `0.66.0`、versionCode `69`；并行提案冲突时顺延 |

### 9.2 未决

| 事项 | 谁定 / 何时 |
| --- | --- |
| §3 的三项默认（仅 `wait_for`、`query_mode` 枚举、兼容字面语义） | 用户；提案确认前逐项确认或修订 |
| 契约号与并行 `act-double-tap-and-pinch` 提案的先后 | 主代理实现时按 `release/versions.json` 的落地顺序决定，后落地者顺延，并记入验证记录 |
| 是否把正则扩展到 `inspect.query`/`app(find)` | 用户；本次不实施，必要时另立提案 |
| 是否在探针中增加正则专用检查 | 主代理在 §10 步骤 7 前决定并记入验证记录；若没有稳定可命中的页面文本，不加入探针，避免实机波动 |

## 10. 实施顺序

1. `internal/protocol`：`QueryMode` 字段与 `EffectiveQueryMode`、解码/编码、`CompileWaitQuery`、宽度与 4096 指令判据；先写会红的用例。
2. `internal/engine`：matcher、模式相关矛盾检查、轮询/终帧复评；补齐无设备读取、no-op 与日志白名单用例。
3. `internal/mcp`：schema、描述、透传、schema 与 passthrough 测试。
4. `internal/httpapi`、`eval/mobile_use_eval`：准入用例与测试客户端参数。
5. 文档与版本源：`docs/`、`README.md`、`skills/mobile-use/SKILL.md`、`release/versions.json`，运行 `scripts/generate-version.ps1`。
6. 主代理执行两份全量测试脚本；独立只读文档审计；修正发现项。
7. 构建、清单核验、覆盖安装、手机 HTTP MCP 与最小实机闭环；替换宿主探针并独立验证。
8. 写 `maintenance/verification/wait-for-regex-query.md`，提交实现；再按流程归档提案并补 §11。

步骤 1–2 是核心，必须先稳定；3–5 可在 1–2 的接口稳定后并行。6–8 不可跳过。

## 11. 实现结果

实现提交：`412a20de5b050fe057d1f39bb69c546f356d59eb`。实现与验证记录：
[wait-for-regex-query.md](../../verification/wait-for-regex-query.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 可选 `query_mode`（`literal`/`regex`，默认 `literal`） | `internal/protocol/requests.go` 的 `WaitForRequest.QueryMode`、`EffectiveQueryMode`；解码/编码保留省略与显式 presence |
| RE2 逐字段、非锚定、默认 `(?i)` | `internal/engine/wait_for.go` 的 `waitMatcher`；`internal/engine/inspect.go` 的共享字段枚举 |
| 零宽与 4096 指令准入 | `internal/protocol/requests.go` 的 `CompileWaitQuery`、`regexCanMatchEmptyWidth`、`MaxQueryRegexProgram` |
| 字面路径不变 | 既有 `foldText`/`treeMatchesFolded` 保留；字面与正则只在 matcher 选择处分流 |
| MCP schema/透传 | `internal/mcp/schema.go` 增加 `query_mode`；`internal/mcp/server.go` 透传 |
| 契约与版本 | `0.66.0` / 契约 `50` / versionCode `69`；`release/versions.json` 与生成常量同步 |
| 测试与文档 | 新增 protocol/engine/mcp 用例与 benchmark；`docs/`、README、Skill、MCP 目录指纹基线同步；独立实现审查与文档审计均收敛 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 三项默认（范围/接口/语义） | 用户确认：仅 `wait_for`、`query_mode` 枚举、兼容字面语义；`inspect.query` 与 `app(find)` 未扩展 |
| `(?-i)` 真机反例 | 未单独执行；中文设置页没有可稳定复现的英文大小写对，由 `TestWaitForRegexInlineCaseSensitive` 覆盖 |
| 全量测试 | 只执行一次：非引擎 `17` 包、引擎 `937` 顶层/`16` 组通过。审查后仅调整协议错误映射与 benchmark，按用户约束未重跑全量，以定向用例覆盖 |
| 探针正则检查 | 未加入探针；探针 `wait_for` 仍是纯 sleep，正则命中/拒绝由裸 HTTP 实机闭环覆盖 |
| benchmark 口径 | 拆成 `literal-prefix` 与 `no-prefix`；前者是小样本快路径（约 `9.4µs`），后者约 `1.73ms/帧`，不把任一数字当作严格最坏界 |
| 契约号顺延 | 本次使用 `50`/`69`；并行提案 `act-double-tap-and-pinch` 按用户决定排后，若其先落地需整体顺延 |


## 附：本提案不改变的事项

- 不改变 `wait_for` 的必填 `reference`/`timeout_s`、`stable` 最小 2 秒、35 秒验证采集预留与工作期限。
- 不改变 `MinDwell=600ms`、`StableFrames=3`、`MaxSamples=80`、`FrameTimeout=16s`。
- 不改变 `trigger`/`matched` 枚举、优先级与 `quality` 算法。
- 不改变公开树可见范围、可读门槛、终帧复用与提交门禁。
- 不改变 `inspect.query`、`app(find)`、`act` 的目标匹配。
- 不新增工具、不新增日志键、不新增结果成员。
- 不引入 PCRE、lookaround、backreference、OCR 或选择器语言。
- 不改变 `protocol.Fold` 与字面模式的折叠实现。
- 不新增控制同步字段或通道；既有 `target` 短标签行为不变。
