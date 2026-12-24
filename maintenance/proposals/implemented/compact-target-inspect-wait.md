# 提案：统一 inspect 与 wait_for 的精简树查询，按对象展开详情并报告等待结果

状态：已实现（实现提交 `4b164996cf290ada4591695b1890d0336e7371c9`，2026-12-25）。
实现与验证见[同名验证记录](../../verification/compact-target-inspect-wait.md)。第 0–10 节保留确认时的方案和基线行号，第 11 节记录落地结果。

基线提交：`d5b8d046de7b2ed3cfaead34c1dcc907d88f5957`（分支 `master`，2026-12-24）。
适用范围：手机 HTTP、Go 客户端和手机 HTTP MCP 的 `inspect`、`wait_for`，以及等待事实的重放、控制端提示、探针、离线评测与接入指引。
影响范围：`internal/{protocol,observation,engine,httpapi,client,mcp,eventlog}`、`android-control`、`scripts/mcp-probe`、`eval`、`skills/mobile-use`、`docs`、双语 README、版本源及生成物，文件分工见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。替换两工具的请求和结果字段、等待控制摘要及对应文本，建议共同契约 `65 → 66`，不保留旧字段别名。`inspect v5`，沿用 `result v4` 外壳及 `tree v8` 观察树。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点检查 `read.go`、`inspect.go`、`wait_for.go`、`capture.go`、协议编解码、工具目录和版本源。

---

## 0. 摘要

Agent 在精简树看到的对象，应能用同一份描述在 `inspect` 和 `wait_for` 中找到。
两者都先匹配精简树上的 `target`，再用 `state` 区分满足、不满足和证据未知。
`inspect` 展开对象的完整公开子树，说明文字来自哪里。`wait_for` 交付新观察，只列终帧的命中与未知编号。
保留稳定门、定时单次采集和现有输入保护。此次不增加按描述执行、跨帧追踪原节点或组合条件。

**阅读建议**　请求和判定见 §4，返回示例见 §5.2、§5.4。§9 区分讨论中已定的方向和本稿建议的取值。

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。现行检索按完整公开树的字段找文字，行为符合[现行契约](../../../docs/interface.md#L866)。本提案改变调用方能查什么、结果指向谁及等待何时返回。对应[交互规划第一项](../../agent-interaction-roadmap.md#L35)和[双轨的对象边界](../../dual-track-roadmap.md#L115)。

[现有合成卡片](../../../internal/observation/card_text_test.go#L20)中，精简树的 `n2 button` 显示四段标签，`n8` 是独立按钮。按现有代码推演，查“城市漫步”会得到文字叶 `n9` 和祖先编号。若还要看卡片中的独立按钮，可能再补看一次父节点。查“推荐”会得到 `n6`、`n7` 两处来源，它们实际显示在同一个 `n2` 上。该例没有测量模型调用节省量。

[历史模拟题 W03](../../verification/eval-agent-guidance.md#L24)要求“加载消失且已核验”。旧查询的两个条件任一成立即可返回，[两组各四个样本提前返回后继续核实](../../verification/eval-agent-guidance.md#L122)。删除隐式 OR 可以消除这一误读入口，仍需调用方在同一份新观察中核对复合要求。

### 1.2 证据链

| 路径 | 基线入口、数据和失败分支 |
| --- | --- |
| 两条接入路径 | HTTP 分别[解码等待并预留交付](../../../internal/httpapi/server.go#L500)、[解码补看并预留交付](../../../internal/httpapi/server.go#L566)。MCP [重建等待请求](../../../internal/mcp/server.go#L805)和[补看请求](../../../internal/mcp/server.go#L839)，经 Go 客户端 [WaitFor](../../../internal/client/client.go#L328) 和 [Inspect](../../../internal/client/client.go#L367) 发送。只改 Schema 会丢字段。 |
| 公开与精简 | [节点构造](../../../internal/observation/build.go#L484)区分输入值与状态未知，[当前采集没有独立 hint](../../../internal/observation/build.go#L533)。[精简投影](../../../internal/observation/read.go#L151)先去输入重复标签、截断、裁剪和拍平，再[提升纯文字或卡片文字](../../../internal/observation/read.go#L205)。[卡片证明](../../../internal/observation/card_text.go#L143)只覆盖封面下角等严格形态。 |
| 历史补看 | [按 O 核对归属](../../../internal/engine/inspect.go#L98)，观察缺失和内容已淘汰分开报错。[旧查询](../../../internal/engine/inspect.go#L170)对每个命中编码详细子树和路径，任一单元超限即失败。[字段遍历](../../../internal/engine/inspect.go#L282)包含 resource，未记录提升来源。 |
| 等待 | [准入与计时](../../../internal/engine/wait_for.go#L197)、[纯时间分支](../../../internal/engine/wait_for.go#L296)、[采集失败与显示探测](../../../internal/engine/wait_for.go#L320)、[连续帧与条件门](../../../internal/engine/wait_for.go#L375)及[旧 OR](../../../internal/engine/wait_for.go)（基线 L750）分开处理。[预览](../../../internal/engine/wait_for.go#L469)使用完整公开树，[稳定摘要](../../../internal/engine/wait_content.go#L48)忽略几何、编号和无动作叶文字。 |
| 发布与重放 | [旧终帧条件](../../../internal/engine/wait_for.go#L600)在发布前计算。[多基线重投影](../../../internal/engine/capture.go#L525)可[改选编号](../../../internal/engine/capture.go#L630)，最终 [O 同时持有完整树与 compact](../../../internal/engine/capture.go#L723)。[发布失败](../../../internal/engine/wait_for.go#L247)不产生终帧命中。[保存等待事实](../../../internal/engine/operations.go#L487)和[重放复制](../../../internal/engine/engine.go#L1674)均依赖旧 matched 数组。 |
| 消费端 | [等待行](../../../internal/mcp/result_text.go#L1604)、[补看文本](../../../internal/mcp/tree_text.go#L95)、[纯等待探针](../../../scripts/mcp-probe/checks.go#L1428)、[模拟匹配器](../../../eval/fixture/main.go#L118)及[控制摘要](../../../internal/engine/control_activity.go#L364)均识别旧字段或枚举。 |

### 1.3 为什么直觉会出错

按最近可点祖先猜归属会把工具栏或独立按钮算进父卡片。只在 delta 里标注会漏掉直接沿用基线的对象，[空差分也可能恢复旧页面](../../../docs/mcp.md#L319)。先按状态筛选再数对象，会把两个同名开关中恰好关闭的一个误称为唯一目标。当前动作重验还会[检查 checked 是否变化](../../../internal/engine/act_revalidation_policy.go#L306)，不能替代单帧的状态判断。

## 2. 目标与非目标

- 给定同一份完整的精简快照和同一 `target/state`，两个入口在截取输出前产生相同的目标、命中和未知集合。底层记录文字来源，完整公开节点的字段、编号、层级和矩形保持原样。
- 已有编号可直接补看，已能操作的对象不要求先查。等待结果能指向最终 O，交付 full、非空 delta 或空 delta 时含义一致。
- 不新增工具、SDK、`within`、路径、索引、通用逻辑运算、动作后断言或声明式动作。不修改卡片提升、保号、基线选择、稳定摘要、点击冒泡、重验、遮挡、输入授权或设备采集协议。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 最小改动 | 沿用完整公开树查询，只给旧 inspect 命中补祖先 | 接入改动小，仍需调用方还原精简归属 | 隐藏资源名可结束等待，卡片和文字叶的对象数仍不同 |
| **R2 选用** | 两工具共用精简对象查询。投影时可追溯文字，按工具交付详情或等待摘要 | 两端同步升级，条件采样增加内存投影 | 精简省掉的内容无法通过文字查出，需按编号或整树补看 |
| R3 直接开放跨帧选择与组合 | 同时支持按 ref 追踪、结构约束及多条件表达 | 要新定义身份漂移、否定、组合未知和错误恢复 | 将同名替代对象误认作原对象，且普通查询承担学习成本 |

R2 保留精简界面和详细对象之间的明确联系。原对象的跨帧证明留给动作后核对的独立讨论。若有必须由设备同时评估不同目标的场景，再评估显式组合。正则分支只选择文字，无法等价表达“A 出现或 B 消失”。

## 4. 判据

### 4.1 请求

下列均为拟议请求。HTTP 请求体和 MCP 工具参数同形。`reference` 选择观察或会话来源，`ref` 只在指定的历史 O 内展开节点。

```json
{"reference":"O1"}
{"reference":"O1","ref":"n3"}
{"reference":"O1","target":{"text":"城市","role":"button","action":"tap"}}
{"reference":"O1","target":{"role":"switch"},"state":{"checked":false}}
```

以上四种用于 `inspect`。以下用于 `wait_for`。

```json
{"reference":"O1","target":{"text":"城市","role":"button","action":"tap"},"until":"unique","timeout_s":8}
{"reference":"O1","target":{"role":"switch"},"state":{"checked":false},"timeout_s":5}
{"reference":"O1","target":{"text":"^(加载中|请稍候)$","match":"regex"},"until":"absent","stable":true,"timeout_s":8}
{"reference":"P1","stable":true,"timeout_s":5}
{"reference":"O1","timeout_s":3,"image":true}
```

| 工具 | 顶层字段与组合 |
| --- | --- |
| `inspect` | 必填 `reference`，只接受 O。可选 `ref` 或 `target`，互斥。仅 `target` 可带 `state`。二者都省略时读整树。`ref` 是完整公开树内的单个 `n` 加正整数十进制编号，支持仅在 detailed 中可见的节点。 |
| `wait_for` | 必填 `reference`（O 或 P）及 `timeout_s`。可选 `target`、`state`、`until`、`stable`、`full`、`image`。后三个布尔默认 false。`state` 和 `until` 均要求 `target`，有目标时 `until` 默认 `exists`。不接受节点 `ref`。 |

删除 `inspect.node/query` 及 `wait_for.query/absent_query/query_mode`，不接受别名。`app.find` 的 `query`、`snap.node` 和 `act.operation.target` 不受影响。任意层严格拒绝未知字段、重复键、大小写变体、显式 null、错误类型、尾随值和缺失必填成员。上述参数校验失败时，HTTP 返回 `422 invalid_request`，MCP [工具准入](../../../internal/mcp/server.go#L194)按[现有错误外壳](../../../docs/mcp.md#L33)给 `isError=true` 和 `invalid_request`。均在占工作位或读设备前拒绝，不能退化成整树或纯等待。请求体超限等传输层错误沿用原规则。

### 4.2 对象与文字

`target` 仅接受下列四个字段。至少提供 `text/role/action` 中一个，按同一个精简对象做 AND。所有枚举区分大小写。

| 字段 | 规则 |
| --- | --- |
| `text` | 非全空白字符串，1–256 个 Unicode 码点。逐段比较该对象自己展示的文字，任一段命中即可。 |
| `role` | 取 compact 角色 `group/text/button/input/checkbox/radio/switch/toggle/scroll/image/view`。合成根和纯 `context` 包装不作为查询目标。 |
| `action` | 单值 `tap/long_press/text/swipe`，检查节点自身动作集合。正文省略的默认动作按逻辑树恢复。不会由冒泡、代点、坐标或相邻关系补出。 |
| `match` | 仅允许与 `text` 同传。默认 `contains`，另有 `exact` 和 `regex`。不接受 `literal`。 |

文字取精简节点的每段 `label`（含从被动子项提升的段）、已公开的自身 `value` 和 `hint`。输入框去掉重复标签后，仍可按显示的值查找。只检索实际交付的字符，不把原始采集、资源名、类名、编号、角色、动作词、几何、父子路径或未显示的长标签尾部拼入文字。没有 `target.resource` 或 `target.label`。受保护内容沿用公开边界，不为匹配回查原始值。提示与值不互相推断。

字面两模式沿用[现有 Unicode 折叠](../../../internal/engine/inspect.go#L309)，对折叠后的单段做包含或相等判断。不额外改写空白，不跨段拼接。截断段按可见前缀本身判断 `exact`，不保证原文相等。正则沿用[Go RE2 准入](../../../internal/protocol/requests.go#L975)，默认 `(?i)`、逐段非锚定，允许显式锚点或取消忽略大小写。拒绝非法、最小宽度为零或编译后超过 4096 条指令的表达式。正则不做字面多码点展开。

例如 `n2 button "28" "推荐" "城市漫步"` 按 `城市` 默认命中，`exact` 下仅 `城市漫步` 等完整段命中。`推荐城市` 不命中。`推荐|城市` 的正则命中两段仍只算一个对象。旁边的无字 `n8 tap` 不继承任何一段。

### 4.3 状态与计数

`state` 为非空对象。`checked/selected/enabled/focused` 只接收布尔，`false` 必须实际传递。本稿建议另接受 `value` 字符串，0–256 码点，逐字相等，区分大小写、空白和空串。`target.match` 只作用于 `target.text`。不新增状态正则或 `protected` 选择条件。

- 比较解码后的完整节点属性。[完整节点规则](../../../internal/protocol/read_tree.go#L350)中省略的 `enabled` 为真，省略的其余四个布尔状态（含 `protected`）为假，显式 `null` 为未知。`delta` 先按指定 full 还原，不能把未更新字段读成默认值。
- `value` 仅核对输入框的公开值。非输入对象明确不满足该项，输入值缺失或受保护时未知，已知空串可以匹配。命中仅说明该字段当时如此，不证明写入完成或提示已消失。
- 多项状态同时要求。一项明确相反即不满足，否则有任一项未知就归为 unknown，全部已知相符才归为 match。无状态要求时所有目标都归为 match。明确不满足的对象不单列。
- 令 `T` 为通过 target 的对象数，`M` 为 match 数，`U` 为 unknown 数。按精简树前序、以对象 ref 去重，`M + U ≤ T`。任何输出预算只截取结果，不能截断计数、决定唯一性或改变等待结论。

### 4.4 等待真值

在一帧可读的精简树上，`exists` 和 `absent` 作用于状态筛选后的集合。`unique` 要求 `T = 1`，再核对这个对象的状态。未知不触发等待成功。

| T | M | U | exists | absent | unique |
| ---: | ---: | ---: | --- | --- | --- |
| 0 | 0 | 0 | 否 | 是 | 否 |
| 1 | 1 | 0 | 是 | 否 | 是 |
| 1 | 0 | 0 | 否 | 是 | 否 |
| 1 | 0 | 1 | 未知 | 未知 | 未知 |
| ≥2 | ≥1 | 任意合法值 | 是 | 否 | 否 |
| ≥2 | 0 | 0 | 否 | 是 | 否 |
| ≥2 | 0 | ≥1 | 未知 | 未知 | 否 |

可读要求精简树除合成根外至少有一个非 context 对象。只有空根或包装时三种结论都未知，不能触发 `absent`。采集失败也不能当作缺席。`absent + checked=true` 可以因对象全部消失而成立，不能证明原开关已关闭。两个同名开关仅一个关闭时，等待关闭的 `exists` 成立，`unique` 不成立。以上结论仅限本帧精简树可查范围。

## 5. 算法

### 5.1 共享匹配与来源

以 O 内完整的 compact 快照为查询输入。保留的 compact 已是独立快照，服务端不需要取旧响应或从 delta 倒推。详细树用于查明来源、直接 ref 展开及交付上下文。动作原始证据仍留在引擎。

```text
compile(target, state)                         // 每次调用一次，轮询帧之间共享
for n in compact.preorder():
    skip synthetic root and context
    readable = true
    continue unless role and action both pass their supplied filters
    if text specified:
        collect matching segments on n         // wait 可在首个命中处停止比字
        continue if none
    T += 1
    verdict = all_requested_state_fields(n)    // 全满足、明确不满足、未知
    if verdict is yes:     M += 1, record match
    if verdict is unknown: U += 1, record unknown
return readable, T, M, U, ordered results
```

- 在[原投影函数](../../../internal/observation/read.go#L151)增加可选的来源收集器。每段初始来源为该公开节点 ref。拍平沿用孩子的来源，截断保留来源，两个提升分支逐段同步转移标签与来源，裁掉的段不参与。不能靠文字相等或最近祖先逆向猜测。角色和动作的筛选仍以原 compact 对象为准。
- 仅 `inspect(target.text)` 在锁外从不可变完整公开树按同一投影按需重建来源，校验与该 O 的 compact 内容、ref 和顺序一致。对齐失败报受控内部错误，不交付臆测结果。普通观察、等待和历史留存不新增常驻索引。`ref` 直接查原公开树，允许展开没有精简对应项的节点。
- 有 `text` 时，`hit` 为该对象所有命中段来源的 ref，按标签、值、提示的遍历次序去重。相同文字来自两个不同节点时保留两个编号。无文字谓词或直接按 ref 时，`hit` 只列对象本身。`hit` 只解释文字或定位依据，不推导操作归属。
- `inspect` 扫描至结束再安排展开。终帧摘要完整计数，编号列表只保留有界前缀。轮询可以在结论不可再变时短路，例如找到一个明确满足即可结束 `exists` 判定，判定 `absent` 成立和 `unique` 成立须完成所需的全树核对。

### 5.2 inspect 返回

继续使用 [历史读取与成功续租](../../../internal/engine/inspect.go#L85)。锁内只拿不可变树和来源元数据。无采集、无工作位、无 P、不认领 O，不恢复输入权。过期或退休且仍保留的 O 仍可读。归属不符或找不到 O 返回 `409 observation_not_found`，内容已移除返回 `409 content_unavailable`，指定合法 ref 不在该完整树返回 `409 node_not_found`。描述式查询无命中是成功的空结果。

**结构化响应**　`inspection` 保留 `observation_id/origin/revision/captured_at/scope`。整树 `scope=tree` 沿用 `tree.view=detailed` 和 `tree.root`。其余两种 `scope=ref|target` 使用 `view=detailed` 与 `blocks`，去掉旧 `matches[].node/path`。如下展示内容字段，省略共同元数据。示例为合成数据。

```json
{
  "scope": "target", "view": "detailed",
  "matches": 1, "total": 1, "truncated": false,
  "blocks": [{
    "context": [{"relation":"parent","ref":"n2","role":"view","text":"旅行"}],
    "root": {"ref":"n3","role":"view","bounds":[20,100,500,260],"actions":["tap"],
      "children":[{"ref":"n4","role":"text","bounds":[30,110,420,200],"label":["城市漫步"]}]},
    "marks": [{"kind":"match","ref":"n3","hit":["n4"]}]
  }]
}
```

- `root` 是详细公开子树，保持源角色、已知矩形、完整标签、资源名和状态。块内 `marks` 以详细树前序列出所有应标记对象。首项一定对应块根，`kind` 取 `match/unknown`，`hit` 非空。各 mark 的 ref 在块中存在且全局唯一，其来源须在该对象的详细子树内。标记放在节点结构之外，不修改 Node、ReadNode 或 delta。
- `matches` 是交付的 match 标记数（含内嵌），`total=M`。有 `state` 时附 `target_total=T`。`U>0` 时附 `unknown`（前 20 个未知对象编号）和 `unknown_total=U`。未知列表包含已展开和未展开对象。`truncated` 必出，当任一类对象未完整展开或编号列表被截取时为真。只裁上下文时看上下文标识。`blocks=[]`、`matches=0` 和 `total=0` 均可合法出现。
- `scope=ref` 使用相同的详细块，固定 `matches=total=1`、`truncated=false`、一个根标记，`hit=[ref]`，无状态统计。按 ref 和按描述独立展开同一个对象时，取同一份原始子树和同一套上下文，差别只来自命中说明、查询产生的嵌套标记及整份交付预算。

**MCP 正文**　`inspect v5` 沿用块头的 `scope/observation/revision/captured_at/tree_scope/view` 与 `nodes/entries`，非整树加上述摘要。`nodes/entries` 只统计交付的详细定义和节点行，均不计上下文和标记。整树直接写详细树。下例查询“城市”，三处对象分两块交付，第二处直接标在第一块内。

```text
inspect v5 scope=target observation=O1 revision=1 captured_at=2026-12-24T10:00:00+08:00 tree_scope=reported_visible_with_context view=detailed matches=3 total=3 truncated=false nodes=4 entries=4

match n3 hit n3
context
  parent n2 view "旅行"
subtree
  n3 button [20,100,500,260] "城市漫步" tap
    n4 button [30,110,300,200] "城市地图" tap | match n4 hit n4

match n8 hit n9
subtree
  n8 view [20,300,500,450] tap
    n9 text [30,310,420,400] "城市夜景"
end inspect
```

未知对象使用 `unknown n7 hit n7` 或 `| unknown n7 hit n7`。多来源如 `match n2 hit n6 n7`。每块自带 `subtree`，无上下文省略 `context` 段。详细行保持每级两格缩进和显式动作。v5 新增要求是普通详细行一律写出角色，包括[此前可以省略的 view](../../../internal/mcp/tree_text.go#L258)。文本沿用现有引号与转义，标记只在字符串外识别，标签中出现 `| match`、换行或 `end inspect` 不产生新标记。结构化和正文来自同一组块。

### 5.3 上下文、去重与预算

**上下文**　从完整公开树取直接父节点摘要和前、后各至多一个同父被动文字兄弟，顺序 `parent/before/after`。不补合成根、纯 context 包装或受保护文本。父节点仅列自身 ref、角色及可选短文字，不递归。兄弟向各自方向取最近的无动作、非输入、非受保护、有自身标签的被动文字叶。可越过无字装饰叶，遇独立动作、容器或输入对象即止，不跨分组。兄弟摘要不列可操作对象。

每条摘要含 `relation/ref/role`，可选 `text` 取首个非空自身标签段，最多 48 个码点，截短附 `shortened=true`，正文写在对应摘要行末。摘要不带 value、资源名、子树或几何。上下文不参与匹配或计数。先放全部可交付块，再按块序和上述顺序加入能容纳的摘要，只要因预算丢弃摘要，块即带 `context_truncated=true`，正文写在块头 hit 编号列表之后。即使所有摘要都被裁，块头仍保留此标志。两个标志均只在真时出现。同一父节点可以在两个独立块以短摘要出现，详细定义只交付一次。

**块选择**　给完整公开树建立前序区间。精简保留节点仅有拍平或收拢的层级差异，包含关系用详细树核对。所有判断在同一份历史 O 上进行。

1. 先选无 match 祖先的 match，按树序逐个加入。选定一根就同时标出整个详细子树内的全部 match 和 unknown。内嵌项不再建块或补上下文。
2. 最多 **5 个独立块**。先把名额和预算分给 match。所有 match 已覆盖且块数仍小于 5 时，按前序尝试尚未覆盖、无 unknown 祖先的 unknown，达到 5 块即停。若候选是已有块的祖先，试放时用它替换全部被包含块。放得下就必须合并并保留所有内嵌标记，放不下则保留原块并按第 4 条停止增加。未展开的 unknown 仍参与头部编号和计数。**选完后统一按块根在完整公开树中的前序输出**，不按命中种类重排。
3. 保留[整树 128 KiB、补看 32 KiB](../../../internal/engine/engine.go#L236)。整树按 `tree` 规范 JSON 字节计，ref/target 按 `inspection` 除 `observation_id/origin/revision/captured_at` 后的完整规范 JSON 对象计，包括括号、分隔符、scope、摘要、编号、标记、上下文和各 root。预算由服务端统一计算，正文复用结果。
4. 每次试放以实际编码复核，必需摘要、标记和完整子树优先，预留被裁上下文的标志。整树、直接 ref 或首个必需独立块自身就放不下，返回 `409 inspection_too_large` 和 `limit`。已有可返回块后遇下一独立块超限，停止增加，返回已选的完整块和 `truncated=true`。不为未选中的第六块预编码整树。与旧查询“任一单元过大即整次失败”存在明确差异。禁止截断子树、漏标已展开后代或回退成精简树。
5. 去重在编码之前完成。最终核对字节和计数，不能分别对每个祖先复制整棵命中子树。若 4 个独立 match 加 3 个独立 unknown 且预算充足，交付 4 + 1 块，头部列 3 个未知编号。若 1 个块里有 8 个 match，计 8 个 match、1 个块。 若 unknown n2 含 match n3，另有独立 match n4，预算足够时先交付 n2 块（内嵌 n3），再交付 n4 块。若 n2 替换超限则保留 n3、n4 两块。

### 5.4 wait_for 返回与时间轴

| 请求 | 等待阶段 | 正常触发 |
| --- | --- | --- |
| 无 target，stable 省略或 false | 可中断地等满指定时间，不轮询，到期才采集一次 | `elapsed` |
| 无 target，stable=true | 仅计算既有稳定门 | `stable` |
| 有 target，stable 省略或 false | 任一帧满足 §4.4，可在首帧触发 | `exists/absent/unique` |
| 有 target，stable=true | 当前帧同时通过稳定门和 §4.4 | 对应的 `until` |

```text
准入完成 → 开始等待 → 冻结 trigger → 复用命中帧 / 复用末帧 / 采一次终帧
         → 按原门禁选择 full 或 delta 并发布 → 绑定终帧判断与编号 → 返回
```

1. 保留[工作准入](../../../internal/engine/operations.go#L512)、[采样参数](../../../internal/engine/engine.go#L171)和[终帧策略](../../../internal/engine/wait_for.go#L430)。`timeout_s` 为 1–40 整秒，`stable=true` 至少 2 秒。等待独占普通工作位，冲突即 busy。工作上限 `timeout_s + 40s`，终帧验证整体预留 35 秒。`elapsed_ms` 从准入完成算到最终发布或验证失败，包含等待和验证采集，不承诺精确在到期时返回。
2. 每帧只做既有采集。描述条件从 [Preview](../../../internal/observation/build.go#L197) 原树锁外生成 compact 并匹配，不分配公共编号、不推进历史。稳定仍用原摘要和采样计数，连续三帧摘要相同、采样开始至少间隔 600 ms，至少跨 1.2 秒。只需完成稳定门的**当帧**条件为真。此前的命中不锁存，不能要求连续三次命中。目标条件不满足或未知不单独打断稳定计数。
3. 采样受单帧 16 秒和剩余窗口约束。沿用失败清除复用候选、打断连续计数和连续失败后显示探测，保留显示不可用等现行错误。等待条件或稳定门到期、80 个有效样本守卫退出都为 `timeout`。继续通过 `quality` 表达稳定、采样与停止事实。纯等待沿用零轮询的 `unknown / 0 / not_sampled`，到期触发改为 `elapsed`。
4. 命中帧复用。超时取仍新鲜且未被后续失败废弃的末帧（15 秒内）或再采一次终帧。复用与新采均走同一提交门禁。P 引用或 `full=true` 强制 full。其余沿用原基线池。**最终编号从成功提交所选的 `obs.Compact` 取**，禁止用轮询临时编号或遍历 delta 的更新列表。可对不可变终帧锁外复算，不新增设备读取，不重新授权已关闭的 P。
5. 区分 `trigger`（为什么退出等待）和本稿建议的 `condition=met|unmet|unknown`（终帧单帧目标判据，不含时间稳定门）。有 target 且发布 O 才给 condition。`timeout` 后新读到目标仍是 `timeout`，可同时 `condition=met`。无可读内容的已发布 O 给 `condition=unknown`，省略集合及计数。无目标时只给触发和耗时。稳定性始终读 `observation.quality`。
6. 有目标且终帧可读时，`matches` 是前 20 个明确满足对象的 ref，空时仍给 `[]`，`total=M`。有状态时给 `target_total=T`。`U>0` 时给前 20 个 `unknown` 和 `unknown_total=U`。任一列表省略尾部才给 `truncated=true`。按终帧 compact 前序，编号只在该 O 内解释。无 `hit`、上下文、详细子树或树内标记。无 `state` 时 `T=M`。
7. 建议目标等待发布后在 `wait.observation_id` 绑定所属 O，首次响应必须与 `observation.id` 一致。`status(P)` 或重复 P 只复制已冻结的有界等待事实（含原 O 归属），不重附树、不重算、不恢复原 O 输入权。未写入事实时不得推导默认值。删除旧 `wait.matched`。无树发布且已冻结退出原因的验证失败仅保留 `trigger/elapsed_ms` 和原失败、恢复信息。只有图片失败而树已发布时仍给树上结论。准入拒绝、取消和 STOP 不编造触发或命中。

示例：两只同名开关中一只关闭，一只未知，等待唯一关闭的目标到期。`T=2` 已足以否定唯一性。正文和 JSON 表达同一等待事实。

```json
{"trigger":"timeout","elapsed_ms":5020,"observation_id":"O7","condition":"unmet","matches":["n7"],"total":1,"target_total":2,"unknown":["n9"],"unknown_total":1}
```

```text
wait trigger=timeout observation=O7 condition=unmet matches=[n7] total=1 target_total=2 unknown=[n9] unknown_total=1 elapsed_ms=5020
```

以下分别为目标消失、终帧迟到命中、定时等待。数组按空格分隔，`[]` 不省略。正文中的 `observation` 对应 `wait.observation_id`。

```text
wait trigger=absent observation=O8 condition=met matches=[] total=0 elapsed_ms=1250
wait trigger=timeout observation=O9 condition=met matches=[n4] total=1 elapsed_ms=5180
wait trigger=elapsed elapsed_ms=3021
```

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/protocol/{requests,surface,encode,responses,decode_response}.go` | 增加两工具共享的查询类型，与动作 Target 隔离。统一严格校验、正则准入、编解码和响应形状。迁移 [InspectRequest](../../../internal/protocol/surface.go#L460)、[WaitForRequest](../../../internal/protocol/requests.go#L863)、[InspectionView](../../../internal/protocol/surface.go#L1135) 和 [WaitResult](../../../internal/protocol/responses.go#L240)。保留显式 false、空串、空数组与省略的区别。 |
| `internal/observation/{read,card_text}.go` 及共享匹配文件 | 保留原投影路径，可选收集标签段来源。提供无 I/O 的单帧查询与分组统计，逐字段折叠逻辑只有一份。引擎决定采样、归属、何时停止和发布。 |
| `internal/engine/{inspect,wait_for,wait_content,capture,operations,engine}.go` | 历史 O 锁外补看，来源、区间、分块与字节计量。等待复用原稳定摘要与提交门禁，使用发布选中的快照。保存和重放时深拷贝有界切片，保留空数组。在原调用链上验证，避免为只读匹配再开工作位。 |
| `internal/httpapi/{server,delivery}.go`、`internal/client/client.go` | 维持 HTTP 严格解码、认证、原交付额度和 P 分配边界。同步请求编码、响应读取及集成测试。 |
| `internal/mcp/{schema,server,tree_text,result_text,result_projection}.go` | 两工具复用同一 target/state Schema 定义，发布时内联。避免在适配器重建时丢失嵌套字段。更新[补看校验](../../../internal/mcp/tree_text.go)（基线 L509）、等待行的[字段登记](../../../internal/mcp/result_text.go#L54)和[辅助投影](../../../internal/mcp/result_text.go#L2589)。`text/structured/both` 传达同一事实。保留缺图、诊断、取消和 isError 边界。 |
| `internal/engine/control_activity.go`、`internal/eventlog/log.go`、`android-control/.../ControlCopy.java` 及控制测试 | 同步等待动作和终态文案，处理原 [both/query/absent_query](../../../internal/engine/control_activity.go#L369)、[终态分支](../../../internal/engine/control_activity.go#L581)及 [App 文案](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java#L543)。 |
| `scripts/mcp-probe` | 同步工具清单、精确 Schema、`checks.go`、`result*.go`、`tap_confidence.go` 及 [snap_suite.go](../../../scripts/mcp-probe/snap_suite.go#L306) 的 inspect 调用。解析含空格的编号数组，核对块内嵌标记、来源和终帧归属，不止比块头。 |
| `eval/fixture/main.go`、`eval/mobile_use_eval/{scenarios,mcp_client,paired,fixtures,oracles}.py`、`eval/tests` | 模拟帧使用有 ref、文字、动作和三态的对象，复用 Go 纯匹配行为，更新请求、模拟响应、工具分支统计和离线断言。保留 W03/W07 同帧核验目标，退役旧 OR 脚本，别把分次见过当作同时满足。 |
| `android-control/test-target`、`skills/mobile-use/SKILL.md`、正式文档及版本产物 | 迁移 [scroll_trajectory_cases.py](../../../android-control/test-target/scroll_trajectory_cases.py#L240) 和 [text_redesign_cases.py](../../../android-control/test-target/text_redesign_cases.py#L286) 等旧补看调用及取根位置。仅改依赖查询契约的夹具与指引，不更改设备业务动作。 |

### 6.2 配置与取值

| 项目 | 建议取值与依据 |
| --- | --- |
| 请求和编号 | 保留[请求体上限](../../../docs/interface.md#L31)，inspect 8 KiB、wait_for 16 KiB。`reference` 沿用 [64 字节上限](../../../internal/protocol/requests.go)（基线 L1704），inspect 另限 O。节点 `ref` 按 `^n[1-9][0-9]*$`，至多 64 个 ASCII 字节。无新设备配置。 |
| 状态与文字 | 文本和 value 沿用查询 256 码点量级，输入值允许空串，布尔不得用数字替代。按 §4 同时校验 Go 直接请求、HTTP 和 MCP。复用 [角色与动作枚举](../../../internal/protocol/node.go#L14)，不增加新角色。 |
| 输出 | 5 块独立详情，内嵌不占块数。上下文至多三条、每条文字 48 码点。摘要每类编号至多 20 个。前两项限制阅读量，编号上限也约束 P 的历史事实。固定在服务端和共享协议常量中，调用方不能调大。 |
| 保留与传输 | 不增加[单快照 4 MiB / 总 32 MiB](../../../internal/engine/engine.go#L236)的常驻负担。维持 [HTTP 预留](../../../internal/httpapi/delivery.go#L17) 256 KiB，带图 1 MiB，最多两项，额度不足仍为 `503 delivery_unavailable`。 |

**取消指引篇幅限制。** 按用户要求，仓库 Skill、MCP 的 Schema、Server Instructions、各工具 Description 均不设原始或换行归一化字节数、字数、token 或合计篇幅上限。实施时删除 [skillMaxBytes=16384、skillTargetBytes=15000 与两处失败断言](../../../internal/mcp/skill_test.go#L15)及过时注释。发现信息的[字节统计](../../../internal/mcp/schema_test.go#L390)只可作诊断，不作验收门槛。保留英文风格、Skill 前置元数据、工具覆盖、Schema 结构、内容摘要、线上一致性及目录指纹校验。更新[旧 OR 文案断言](../../../internal/mcp/skill_test.go#L74)。此决定不改变参数长度、正则复杂度、传输安全或结果预算。

### 6.3 日志与可观测性

- 复用 [wait.done](../../../internal/engine/wait_for.go#L276) 和[现有字段白名单](../../../internal/eventlog/log.go#L219)，触发值只允许 `exists/absent/unique/stable/elapsed/timeout`。仅保留原有操作号、触发枚举、样本数、稳定布尔和耗时等批准字段。无新增正文日志。节点、编号列表、标签来源、匹配值、输入、正则、树、图像、原始错误和响应均不得写入日志、账本、构建清单或评测摘要。
- 匹配正文只来自获准交付的观察。错误只带受控码、字段名与合法上限，不回显参数。控制同步建议仅给 `work.action` 的目标等待枚举或 `stable/elapsed`，沿用超时与附图标志，不把自由查询词、模式或值作为短标签转发。终态 `wait_matched/wait_stable/wait_timeout` 分别保留，新增 `wait_elapsed` 表达定时等待结束。失败、撤权和停止仍优先反映失败事实。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 引擎唯一权威 | 客户端、MCP、控制 App 不重新搜索、不补编号。候选唯一不增加输入权，不证明目标无遮挡。 |
| 历史与提交 | 补看仅在成功后重验活动归属续租。等待仅准入的当前 ready full O 可确认基线，P 仍强制 full。预览不发布。等待不走四类 FIFO，不能插队。 |
| STOP 与迟到结果 | 锁内只复制不可变指针或有界摘要。投影、遍历、正则和编码在锁外。等待遍历之间检查取消，保留原会话、工作、显示代次、期限与终态重验。STOP 先撤权，不能等匹配或设备，旧候选不得提交。关闭 P 后的迟到事实不得写回。 |
| 事实分层 | 等待触发、发布状态、单帧条件、稳定质量与输入结果独立。超时仍能有新 O，成功获取 O 不代表条件成立。`inspect` 不确认基线，不恢复 ready。 |
| 数据边界 | 不改变完整 Node、delta、截图、输入保护或消息投递。场景中的未知和缺失必须保留。 |

### 6.5 契约与文档影响

这是有意的不兼容升级。按[发布规则](../../../docs/release.md#L30)，建议 `0.90.0 / 65 / 96 → 0.91.0 / 66 / 97`。只手改 [release/versions.json](../../../release/versions.json)，`source_commit` 取实施冻结基线短哈希（基线不动则 `d5b8d04`）。运行 `./scripts/generate-version.ps1` 和 `./scripts/generate-version.ps1 -Check`，提交生成的 Go、Java、XML 常量。发布清单写实际构建 HEAD。

- 不加第 15 个工具。共同契约区分 `result v4` 中等待行的新字段和控制枚举，`inspect v4 → v5`。`tree v8`、`shell v2`、MCP 传输版本及三种结果模式不变。迁移所有调用端，服务端拒绝旧契约和旧参数。目录指纹用 `GOEXPERIMENT=jsonv2` 下的 `go run ./scripts/toolcatalog` 实算，独立更新[发现内容摘要](../../../internal/mcp/discovery_test.go#L16)及结构、指引断言。
- 同步 `docs/interface.md`、`architecture.md`、`mcp.md`、`integration.md`、`client.md`、`control-protocol.md`、`benchmark.md`、`release.md`。核查 `runbook.md`、`quickstart.md`、`phone-operations.md`、`maintenance-evidence.md`、两份 README 的版本、示例、指纹和链接，按实际引用更新。历史提案和实测记录保持原有时间口径。
- 指引说明直接使用已有编号、按同一 O 补看、精简范围内的缺席、状态未知、同一终帧核对多个要求、定时等待和超时后读新 O。正文和结构化结果示例必须使用同一组编号与计数。依赖宿主升级、重连及其私有 Skill 副本刷新由用户负责。

## 7. 预期效果与能力边界

### 7.1 能治什么

标题由子节点提供时，可以一次得到父对象、文字来源和独立按钮的原结构。精确文字加自身动作可排除纯标题与“清空搜索历史”等不同文案。等待能直接给出新 O 的编号，空差分也有判断依据。状态未知时可以定向补看，避免把未知当关闭。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 同名卡片仍需 Agent 选择 | 三行上下文未必包含分组标题，未引入结构定位或排序猜测。 |
| 右上星标卡片未合并、长标签尾部查不到 | 不放宽原投影判据。完整公开信息可以整树或按 ref 补看，屏外、未加载及受保护内容仍可能不可得。 |
| 输入框看似已有值、背景按钮仍可被查到 | [提示可能作为输入文本上报](../../verification/text-write-verification-and-recovery.md#L145)。[受控遮挡反例](../../verification/act-explicit-tap-ref-priority.md#L100)说明可见文字和唯一性不能证明实际接收者。 |
| 等到同名对象无法证明原来的开关已改变 | 不跟踪原 ref，不核验跨帧业务身份。`stable` 不保证视觉静止、页面正确或业务成功。 |
| 需要 A 出现或 B 消失、多个条件同时成立 | 不保留双查询 OR，不新增通用表达式。由调用方读终帧再决定，不自动操作。 |

### 7.3 成本

不新增设备往返。等待有描述条件时每次有效预览增加一次精简投影与单帧匹配。终帧按最终编号统计一次。补看文字查询可能多做一次带来源的投影。设 N 为节点数、L 为可查字符量、P 为正则程序长度，除既有投影外，单次字面扫描按 O(N + L) 估算，正则按 O(N + L × P) 估算。查询来源和区间为请求局部内存。候选去重后只编码有限块，避免祖先与后代反复复制。具体时延、分配和文本增量待 §8 测量，不预报模型回合或 token 收益。

## 8. 验证计划

### 8.1 单元测试

以下均为实施后的验收条件。当前只有取证和设计，没有运行本提案的测试、发布构建或实机验证。

| 用例 | 期望 |
| --- | --- |
| 严格接入和强类型往返 | 旧字段、`target.ref/resource/label/within`、空对象、单独 match、无 target 的 state/until、ref 混用、P 补看、嵌套大小写/重复键/null、尾随值及错误类型拒绝。`false`、`""`、空列表、零计数可往返，非法请求无设备工作。 |
| 精简对象与来源 | 复用[卡片夹具](../../../internal/observation/card_text_test.go#L40)和[引擎夹具](../../../internal/engine/compact_presentation_test.go#L64)。标题 → n2/hit n9，重复“推荐” → n2/hit n6 n7，角按钮不继承，纯文字提升可追溯。右上角、两个独立按钮、未提升、匿名拍平、同文多处及同 ref 角色翻转各有对照。普通 compact 和 delta 编码字节不变。 |
| 文字边界 | 逐段 contains/exact/regex，Unicode 折叠和 RE2 差异、零宽、4096 指令边界、跨段、250 码点截断、合成 hint、输入值、重复标签、隐藏节点、资源名、密码。隐藏尾部不命中但直接补看可见原文。 |
| 状态真值 | §4.4 全表。真/假/未知、混合 AND、非输入值、受保护输入、空值和省略值分开。两个同名只一个满足时 unique 不触发。有 U 无 M 时 absent 不触发。空根和纯包装不能证明缺席。 |
| 历史与直接展开 | 同 O 的 ref 和单对象查询详情一致，详细树独有 ref 可读，未知 ref、归属错误和淘汰失败码正确。无新采集、无 P、不改 ready，检查续租边界。 |
| 补看分块 | 0/1/5/6 块、4+3 混合、单块 8 个后代命中、未知祖先与命中子项、上下文边界和文字内伪标记。每个详细节点只定义一次，行末标记完整，优先交付 match。核对 32/128 KiB 临界值及 ±1 字节、首块超限、后续超限和 20/21 个未知编号。 |
| 等待时序 | 显式 `timeout_s=1` 的纯等待零轮询、一次终采、elapsed，核对附图与计时。稳定用允许的 ≥2 秒及可控采样，连续三帧仅末帧满足可触发，中途满足后消失不能触发。保留失败重置、80 帧、超时新采、终帧复用、图失败与无树失败。 |
| 跨工具一致 | 以等待发布的可读 O，取同一 target/state 立即 inspect。未截断时标记集合与顺序一致。截断时核对全量数、等待列表与补看头部的各自前序前缀，按选定块核验全部内嵌标记，不要求块内 unknown 构成全树前缀。覆盖 unknown 祖先合并及超限回退、full、非空与空 delta、历史重编号、20/21 命中与未知分别截断、未知耗尽期限、稳定门未过但终帧 met。 |
| 撤权与重放 | 真实并发请求覆盖 busy、取消、STOP、失去显示代次、期限、交付不足和迟到候选。无旧工作发布和重复采集，重放携原 O 归属、无树、无新权。验证日志及控制端无请求正文。 |
| 全链路与指引 | HTTP、Go 客户端、MCP 三模式和独立探针核对字段、转义、内嵌 marks、时间与错误。旧 OR、旧 node、纯等待 timeout 断言迁移。保留 eval 的原任务意图与评分，查验 W03/W07 和同名 T01。Skill 与发现文本无大小失败门槛，其他一致性检查有效。 |
| **反向对照** | 用临时 Go overlay 分别将 unique 改为 `M=1`、让未知满足 absent、将来源替成父 ref、用预览编号代替最终编号。相应反例必须失败，恢复正式实现后通过。 |
| 性能与工作量 | 用合成多段、深层重复、近 128 KiB 和零命中树对照基线，记录每帧/次调用 ns/op、B/op、allocs/op 和结果字节。校验设备采集数、快照成本和工作期限不因来源索引扩大，不从主机耗时推断手机延迟。 |

主代理在实现阶段先跑变更路径的定向测试和反向对照。代码、文档收敛且独立文档审计 clean 后，主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`（默认全组），按改动覆盖 `./android-control/test.ps1` 与 `eval` 目录的 `.venv/Scripts/python.exe -m pytest -q` 离线测试。测试等待按工程约束执行，不以反复重跑消除失败。

### 8.2 实机/系统级

仅在用户确认、实现提交落盘后，由主代理亲自完成。建议沿用[卡片验证](../../verification/compact-tree-presentation.md#L199)的一台 OnePlus 和隔离测试靶。以实施时核实的目标设备为准，目标不明先确认。设备、测试靶或签名无法确认时记录阻塞和未执行项，不将单测替代实测。

1. **双清单和磁盘替换**。在同一干净实现提交按[发布说明](../../../docs/release.md#L46)执行以下命令。核对实际源码、版本、签名、包名、APK 载荷、大小、哈希、工具目录指纹和探针哈希。Windows 磁盘上的 `build/mcp-probe.exe` 必须已替换并通过主机清单验证。
2. **单 APK 覆盖安装**。核对设备序列号、签名与当前会话，按既有规则处理仍借入的任务。经核验后用 `adb -s $serial install -r build/release/control.apk` 覆盖安装包含手机 HTTP MCP 的控制 APK。保留私有数据和配对，禁止卸载或清库。打开 App 检查授权、版本、服务、模式与控制页面。测试靶独立于发布物，优先复用已核实的同签名靶，必要时按[隔离靶流程](../../../docs/runbook.md#L96)构建覆盖。
3. **独立进程验证**。先核对 `adb devices -l`、设备厂商与 `adb forward --list`，用 `adb -s $serial forward --no-rebind` 建本次专用的两条转发，分别指向手机 18880 和 18882。校验目标与归属后再读取该手机的 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 或 `MOBILE_USE_TEST_TOKEN_REDMI`，用户级优先、为空才读同名进程变量。密钥不入命令行、仓库、日志和记录。缺失或核查后仍 401 请用户检查变量。按[运行手册](../../../docs/runbook.md#L75)在仓库外生成私有临时配置，用已核验的新探针运行独立 HTTP MCP 验收，确认目录、发现信息、协商与会话闭环通过。结束后删除临时配置，仅移除本次建立的转发。
4. **最小行为闭环**。在同次已核实的转发有效期内，HTTP 和手机 HTTP MCP `both` 分别独立建会话、复位受控虚拟靶。用 [RefIntentActivity 的 card](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/RefIntentActivity.java#L144) 检查 `Title A` 的精简父对象、原文字来源、独立角按钮和 ref 详情；B、C 不误合并。原 O 补看不换号。以相同条件等待，核对新 O 的匹配、同 O 补看及 full/可产生的 delta，不能把另一会话的编号带过来。使用带两只同名开关的合成场景（必要时仅扩展隔离靶）验证一开一关下 exists 成立、unique 超时、absent 的正反例。核对纯时间 elapsed、稳定等待、一个受控 STOP 及 App 文案。每个正常场景 `end` 后确认会话终态与可再准入，停止场景核对撤权后零迟到发布。未知、历史基线换号等难以由真机固定产生的分支单列主机证据。记录缺失证据，不用额外操作真实业务应用填补。
5. **结果分开记**。清单通过、磁盘替换、独立探针 `RESULT PASS`、受控实机行为、依赖方实际切换分别记录。依赖 Agent 配置、私有 Skill 更新及重连由用户处理。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

转发和认证核对后再运行下列独立进程，`$privateConfig` 仅存配置路径。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

### 8.3 记录

实施后写 `maintenance/verification/compact-target-inspect-wait.md`，列出实现提交、环境、设备、实际命令、反向对照、测试与实机结果、采样与交付统计、未执行项及原因。分开写代码落地、单测和实机结论。不得保留原始树、图片、敏感输入或配置。审阅建议的取舍和理由在归档 §11.2 或验证记录中保留。

本次草案审阅意见全部采纳。HTTP 和 MCP 沿用各自的准入错误外壳，避免把工具错误误读为 HTTP 状态。名额优先级与输出顺序分离，避免未知祖先合并后颠倒已命中对象。补齐上下文裁剪标志的位置和 v5 显式角色规则，使探针可以核对正文与结构化结果。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已定 · 表达 | 不要求向后兼容。两工具共用 `target` 和独立 `state`。target 仅 `text/role/action/match`，宽松匹配自身展示文字和标签。默认包含，支持精确、正则，逐段匹配。无 resource、within、target.ref。 |
| 用户已定 · 补看 | `ref` 为 inspect 专用。按精简对象查、按完整公开树展开。match 与 hit 分开。有限上下文只带父级及前后被动文字。独立块最多 5 个，嵌套行内标记，明确命中优先，unknown 共用额度。 |
| 用户已定 · 等待 | 同一套匹配器。先定位再核对状态。exists/absent/unique 按 §4.4。独立 wait 摘要，matches 与 unknown 分开，各 20 个。无 ref 追踪、双条件 OR 或新组合参数。保留原稳定门、定时单采 elapsed，不改普通 delta。 |
| 用户已定 · 指引 | 取消仓库 Skill、MCP Schema、Instructions、工具描述的篇幅限制，具体见 §6.2。 |
| 本稿选用 · 待随提案确认 | 自身文字覆盖 compact 实际提供的 label、value、hint。不扩大到原文尾部。四个布尔状态加 value 精确相等。附加 `condition` 和 `wait.observation_id` 区分终帧、历史与退出原因。取值细节见 §4–5。 |
| 本稿选用 · 工程 | 按需重建投影来源、48 码点短上下文、首块过大拒绝和后续前缀截断、控制端仅传受控枚举、版本和单机交付按 §6–8。 |

### 9.2 未决

本稿不留实施中再定的匹配判据。§9.1 后两行由用户在授权实施前随提案确认或调整。发布前主代理按 §8.2 核验实际目标、转发归属与签名。若实施时必须改变判据、契约或时序，先修订并重新确认。

## 10. 实施顺序

1. 先由独立只读审阅者检查草案，主代理依据证据处理发现并说明取舍，重大修订复检。用户确认前保持提案状态，不改产品代码与正式文档。
2. 复核 HEAD、版本及接入消费者。先固定请求、三态表、来源映射、去重、时序与错误用例。协议与纯投影可分开开发，随后接入引擎，核对跨工具同帧一致性和 STOP。
3. 接入 HTTP、Go 客户端、MCP、控制文案和日志。同步探针、评测、测试靶调用、仓库 Skill 及发现信息，取消篇幅门槛。完成定向测试与反向对照。
4. 更新唯一版本源、生成物、工具指纹与正式文档。独立只读文档审计 clean 后由主代理集中运行两份全量脚本和相关检查。提交实现，提交说明包含取舍与审计结论，原提案仍为“提案，未实现”。
5. 从同一实现提交构建、核验两份清单，完成手机单 APK 保数据覆盖安装、Windows 探针替换、双端口独立验证和最小实机闭环。主代理记录实证与偏离，不把依赖方重连写成已完成。
6. 实现提交之后另行归档。移入 `maintenance/proposals/implemented/`，重写和验证链接，头部写实际提交，补 §11.1 与 §11.2、验证记录和必要的状态变动。未完成项标明原因，单独提交归档。

## 11. 实现结果

实现提交 `4b164996cf290ada4591695b1890d0336e7371c9`。发布 `0.91.0 / 66 / 97`，两份清单均指向此提交。测试、性能对照、覆盖安装及手机验证见[验证记录](../../verification/compact-target-inspect-wait.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4 请求与单帧真值 | [协议入口](../../../internal/protocol/query.go) 的 `DecodeInspect`、`DecodeWaitFor`、`ValidateOptions`、`ValidateQuery` 共用查询字段和限制，`ref` 独立且只供补看。[结果校验](../../../internal/protocol/query_results.go) 的 `QueryCondition` 供求值和 `WaitResult.Validate` 共用。 |
| §4–5 精简对象、文字来源和三态 | [单帧查询](../../../internal/observation/query.go) 的 `CompileQuery`、`scan`、`targetHits`、`stateKind` 对同一对象逐段匹配 label、value、hint，分别统计目标、命中与未知。[projectCompactTree](../../../internal/observation/read.go) 和 [compactCardText](../../../internal/observation/card_text.go) 在文字补看时回溯标签来源，`Query.Inspect` 先校对重建结果。 |
| §5.2–5.3 补看与限额 | [Engine.Inspect](../../../internal/engine/inspect.go) 从保留的 O 取材。`inspectionTree` 交付整树，`inspectObjects`、`inspectionCandidates`、`selectInspectionBlocks` 与 `summaries` 负责详细子树、嵌套标记、命中优先及最多 5 块和 3 条上下文。`InspectionView.ContentSize` 与 `Validate` 核对 32/128 KiB 预算和内容形状。 |
| §5.4 等待、稳定与重放 | [WaitFor、pollWaitConditions、completeWaitCapture](../../../internal/engine/wait_for.go) 保留稳定门和到期终采，支持 `exists / absent / unique / stable / elapsed / timeout`。从最终发布的完整精简快照求值，绑定 O，命中和未知各至多 20 个编号。[cloneWaitResult、setOperationWait](../../../internal/engine/operations.go) 保留零值、空列表与有界副本。 |
| §6 适配、展示与指引 | [Schema 与 ServerInstructions](../../../internal/mcp/schema.go)、[renderInspectionText、writeInspectionMark](../../../internal/mcp/tree_text.go)、[renderWaitV4](../../../internal/mcp/result_text.go) 和 [Skill](../../../skills/mobile-use/SKILL.md) 统一两工具示例及结果。取消 Skill、Schema、Instructions 和工具描述篇幅门槛，保留结构、风格与一致性检查。正式契约见 [HTTP](../../../docs/interface.md) 与 [MCP](../../../docs/mcp.md)。 |
| §6 控制和日志 | [controlWaitActivity、controlLastWorkDetail](../../../internal/engine/control_activity.go) 及 [ControlCopy.waitText](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java) 区分等待方式、成功终态与撤权失败。[encodeFields](../../../internal/eventlog/log.go) 约束触发枚举。 |
| §6–8 消费者、版本与交付 | 探针的 [checkQuerySchema](../../../scripts/mcp-probe/query_schema.go)、[decodeWait、decodeInspectionBlock](../../../scripts/mcp-probe/result_query.go) 核对契约及双模式结果。[answer](../../../eval/fixture/main.go) 复用 Go 匹配器，[wait](../../../eval/mobile_use_eval/scenarios.py) 模拟时序，迁移其余评测和隔离靶调用。[版本源](../../../release/versions.json) 生成共同常量，构建并核验控制 APK 和 Windows 探针，完成 OnePlus 双通道实测。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 文件分工 | 协议集中到 `query.go` 和 `query_results.go`。HTTP、Go 客户端既有委托路径及引擎发布函数已能传递所需内容，保留原生产入口并用集成测试核对。避免额外保存一份发布状态。 |
| 稳定等待的工作量 | 稳定门尚未打开时跳过预览匹配，仍按原方式采样和计算摘要。发布后独立判断终帧条件，保留 `timeout` 和 `condition=met` 并存的情形。判据和时序不变。 |
| 审阅取舍 | 采纳 §8.3 的三项草案意见。采纳实现审查的两项意见，统一条件与计数校验，修正离线被动文字稳定规则。采纳文档审计关于失败优先和缺树只读图的意见，核查日志时一并收紧枚举。理由与复检见验证记录。 |
| 测量和验证边界 | 大输入对照采用直接注入的合成树，超出普通 full 预算，用于主机压力比较。未知状态、历史换号和部分提交竞争由可控夹具验证，未强行在手机制造。实机只用受控场景，未运行真实业务任务或外部模型评测。 |
| 依赖方切换 | 未修改外部 Agent 私有 Skill、配置或连接。按 §8.2 由用户管理，仓库文件、手机服务和独立探针已交付。 |

## 附：本提案不改变的事项

会话和租约权威、O/P 单向消费、STOP 封闭与旧工作交接、既有动作重验和输入授权、普通观察树的投影及差分格式、设备采集与截图、消息边界、签名和配对、固定 uiautomator 制品均保持原契约。
