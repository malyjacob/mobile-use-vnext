# 提案：精简树只为根节点和滚动容器交付矩形，移除普通节点中心点

状态：已实现（实现提交 `d22dd697888bcb4a2b495e237b575f3805461d2b`，2026-12-24）。
实现与验证记录见[同名验证记录](../../verification/compact-tree-container-bounds.md)。§0–10 保留确认时的方案和基线行号，落地结果见 §11。

基线提交：`d3f976d5576c95faef5f96521db06170c25057e9`（分支 `master`，`2026-12-24`）。
适用范围：所有交付 `observation.tree` 的入口，包括 HTTP、Go 客户端、手机 HTTP MCP 的正文和结构化结果，以及按同一 compact 树计算的差分。
影响范围：`internal/{observation,protocol,treetext,engine,mcp}`、HTTP 与客户端回归、`scripts/mcp-probe`、`eval` 离线场景、版本源与生成物、两份 README 和相关正式文档。文件分工见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。compact 的 `bounds` 不再允许二元数组，共同契约拟由 `63` 升至 `64`，普通树块由 `tree v6` 升至 `tree v7`。`result v4`、`inspect v4` 和请求参数不变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点为 `internal/observation/read*.go`、`internal/protocol/read_tree.go`、`internal/treetext/encode.go`、`internal/engine/capture.go`、探针解析与 `release/versions.json`。

---

## 0. 摘要

按讨论选定的 B 路线，在生成 compact 树时统一去掉普通节点中心点。点击、长按和输入仍可直接使用节点编号。
`root` 和 `scroll` 保留已知四元矩形。需要判断同名按钮的左右位置时，可在原观察上用 `inspect` 补看。
相对指定 full，普通节点只发生已知位置变化且编号、结构和其余投影均相同时，差分为空。标签、状态或顺序变化仍如实交付。
不增加开关，不改动作授权、完整树几何、截图选区或 `inspect`。

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。当前输出符合[现行节点契约](../../../docs/interface.md#L719)。用户观察到调用方经常直接使用 `ref`，每行角色和标签之间的数字增加了阅读负担。没有据此推断所有调用方的坐标使用率。

以 [MCP 文档的八节点 full](../../../docs/mcp.md#L282) 为固定样本，按 UTF-8、LF，从块头计至 `end tree` 后一个换行。仅去掉五处二元坐标及前导空格并把版本改为同长度的 `v7`，手工对照为 **321 → 281 字节**，少 40 字节。下面截取其中三行。

```text
  n3 button 84,120 "返回"
  n4 input 606,120 "搜索设置" value="" hint="输入关键词"
 n5 scroll 0,300,1080,2400 axis=y
```

```text
  n3 button "返回"
  n4 input "搜索设置" value="" hint="输入关键词"
 n5 scroll 0,300,1080,2400 axis=y
```

假设同前缀的 `O4821_72` 是基线，只有 `n3` 从 `84,120` 平移至 `104,120`。保持其余投影与 ref 不变，按[块格式](../../../internal/treetext/encode.go#L38)构造的对照为 **65 → 43 字节**。

```text
tree v6 delta base=_72 changes=1

~ n3 bounds=[104,120]
end tree
```

```text
tree v7 delta base=_72 changes=0

end tree
```

以上是样本文本的字节计数。线上节省量受节点分布、基线选择和补看次数影响，不能用样本推算 token 降幅或任务成功率。

### 1.2 证据链

| 通路 | 基线证据与影响 |
| --- | --- |
| 完整树到 compact | [build.go:551–579](../../../internal/observation/build.go#L551) 生成可见矩形和动作。[read.go:181–191](../../../internal/observation/read.go#L181) 先区分未知与隐藏，再由 [read.go:372–389](../../../internal/observation/read.go#L372) 将已交付的非容器矩形转为中心点。[旧省略规则](../../../internal/observation/read.go#L552) 还考虑最近交付祖先和 1% 面积。 |
| 树形与截图 | [read.go:202–229](../../../internal/observation/read.go#L202) 和 [295–329](../../../internal/observation/read.go#L295) 用隐藏状态判断匿名包装和被动文本。[snap.go:15–50](../../../internal/observation/snap.go#L15) 由 compact 确定折叠叶，再用完整树算选区。[严格截图重验](../../../internal/engine/snap_strict.go#L162) 也会临时投影。 |
| HTTP 与结构化结果 | [capture.go:1361–1389](../../../internal/engine/capture.go#L1361) 在普通候选与历史基线候选上调用同一投影并校验预算。[观察交付](../../../internal/engine/capture.go#L1594) 选择 full 或 delta。[完整节点编码](../../../internal/protocol/read_tree.go#L293) 省略隐藏值，[修改值编解码](../../../internal/protocol/read_tree.go#L87) 接受二元点。[MCP 三模式](../../../docs/mcp.md#L97) 共享结构化事实。 |
| 差分与还原 | [read_diff.go:154–166](../../../internal/observation/read_diff.go#L154) 比较读树几何，点变即生成 `set.bounds`。[ReadDiff](../../../internal/observation/read_diff.go#L13) 回放后核验逻辑树和规范 JSON。[ReadDelta.Validate](../../../internal/protocol/read_tree.go#L918) 不持有基线，[ReadApply](../../../internal/observation/read_diff.go#L65) 校验基线后直接返回组装结果，缺少按最终角色检查几何的步骤。 |
| 普通树正文 | [MCP 入口](../../../internal/mcp/tree_text.go#L21) 与[引擎字节选择](../../../internal/engine/capture.go#L950) 共用 `treetext`。[节点](../../../internal/treetext/encode.go#L488) 和 [set](../../../internal/treetext/encode.go#L184) 分别输出点。[首列](../../../internal/treetext/encode.go#L406) 还决定角色是否能省略。无法无损解码时走[整块 JSON 回退](../../../internal/mcp/result_text.go#L2309)。 |
| 动作后的比较 | [capture.go:498–509](../../../internal/engine/capture.go#L498) 与 [669–679](../../../internal/engine/capture.go#L669) 分别比较动作前后的 compact、完整树，再解释空差分。[两种比较](../../../internal/observation/read.go#L716) 忽略编号，分别使用投影几何与[完整矩形](../../../internal/observation/read.go#L793)。[画面比较](../../../internal/engine/visual_change.go#L169) 也读取 `compactSame`。 |
| 补看与执行 | [inspect.go:118、140、170](../../../internal/engine/inspect.go#L118) 的整树、子树、查询从原完整树分别构造详细视图。[动作契约](../../../docs/interface.md#L355) 按完整矩形和原始采集解析及重验。[滚动效果](../../../internal/engine/scroll.go#L1917) 独立使用前后帧。 |
| 外部读者 | [独立探针节点解析](../../../scripts/mcp-probe/result_text.go#L809) 与 [set 解析](../../../scripts/mcp-probe/result_text.go#L1257) 均接受点。[双通道核对](../../../scripts/mcp-probe/tree_body_consistency.go#L77) 找不到目标版本块时跳过正文比对。[离线场景](../../../eval/mobile_use_eval/scenarios.py#L265) 写入模拟中心点，[模拟补看](../../../eval/mobile_use_eval/scenarios.py#L592) 直接截取历史 compact 行。 |

### 1.3 为什么直觉会出错

只删写点的函数仍会留下点对应的 `@`、只有 `bounds` 的修改行及旧的 `changes`。例如 `n7 120,300 "详情" tap` 原本是 `view`，直接删数字会让引号成为首列，读者会把它还原成 `text`。正确的新行是 `n7 view "详情" tap`。

另一种误改是在完整树上清空矩形。这样会使已知位置看起来未知，也会影响触摸规划、折叠和补看。变更应限定在调用方读到的 compact 投影。

## 2. 目标与非目标

- 所有 compact 完整定义和差分均无二元坐标。只有 `root`、`scroll` 可以交付数值几何，所有保留节点的编号、内容、动作、等级、状态及孩子顺序沿用同一候选的原规则。
- 纯中心点变化不产生差分项。仍可从指定 full 和单份 delta 重建当前 compact 树，正文与结构化结果表达相同的树。
- 不改精简树的八步裁剪、保号、稳定采样、动作或截图语义。不增“按需展示中心点”字段，不修改 `inspect` 接口、预算或数据源。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持现状 | 继续交付所有现有点 | 无迁移成本，方位可直接读取 | 平移仍可能产生大批只含坐标的差分，普通行持续占用上下文 |
| A 仅删正文 | HTTP 和结构化结果保留点，另做文本裁剪 | 要重算差分条数、角色和祖先引用，维护两套读树规则 | 同一个 O 在正文中零差异，在结构化结果中仍有变化，正文无法还原全部 compact 几何 |
| **B 统一投影** | 生成 compact 时只交付容器矩形，差分及两种表示共用该结果 | 需要同步升级契约与解析器，部分任务多一次补看 | 仅凭同名节点的行序猜左右会选错，调用指引须明确如何补看 |

选择 B。维护同一棵可还原的 compact 树，在差分产生之前消除中心点变化。在方位确实影响选择时，按原 O 查看对应子树或查询同名目标。

## 4. 判据

### 4.1 几何与省略

这里的“普通节点”指 `role` 既非 `root` 也非 `scroll` 的节点。规则适用于 full、`add`、`replace` 的根及全部后代，按角色判断，动作列表、标签、面积、相邻位置和同名数量都不改变结果。

| 源事实 | 读树状态 | 完整定义 JSON | `tree v7` 节点行 | 相对基线发生状态或所交付数值变化时的 `set.bounds` |
| --- | --- | --- | --- | --- |
| 已知 `root` 或 `scroll` | `GeometryKnown` | `[l,t,r,b]` | `l,t,r,b`，满足下述条件可写 `@` | `[l,t,r,b]` |
| 已知普通节点 | `GeometryHidden` | 省略 `bounds` | 无几何列，无占位符 | JSON `"hidden"`，正文 `bounds=hidden` |
| 任意角色源矩形未知，包括纯上下文节点 | `GeometryUnknown` | `null` | `-` | JSON `null`，正文 `bounds=null` |
| `inspect` 的详细节点 | 沿用详细规则 | 四元矩形或 `null` | `inspect v4` 仍写 `[l,t,r,b]` 或 `-` | 不参与差分 |

- 已知普通节点从 A 框换到 B 框，前后都隐藏，`set` 中省略 `bounds`。从未知变为已知才显式设置 `hidden`，反向写 `null`。未修改、置未知、按策略隐藏仍可区分。完整节点的规范输出不写字符串 `"hidden"`。
- 已知 `scroll` 即使 `!swipe`、面积小或与祖先同框，仍有矩形。基线[角色生成](../../../internal/observation/build.go#L375)与[动作生成](../../../internal/observation/build.go#L577)通常同时得到 `scroll` 和 `swipe`，旧投影对无动作 `scroll` 还可能隐藏矩形。本稿明确按角色统一处理该边界。
- `@` 只引用当前序列化子树内最近一个交付矩形的严格祖先，四边须全等。中间隐藏或未知的节点不截断查找。普通节点不使用 `@`。`+` 和 `=` 各自重新开始，不能引用定义外的祖先。`~` 不用 `@`。保留历史链的展开规则，不恢复主动打包。
- 以新首列恢复默认角色。`n8 "网络"` 表示 `text`，带标签的 `view` 显式写角色。保留默认动作、否定词和 `tap_confidence`。引号内的 `"120,300"` 或 `"@"` 是原文，禁止按整行正则删除。
- `tree v7` 的读写及校验拒绝几何列中的二元点，普通节点不能携带矩形，容器不可策略隐藏。独立 `set` 没有角色，只能校验值形状。带基线应用时必须再按角色校验，失败拒绝整份差分，基线不变。详见 §5。

### 4.2 差分、动作与补看

| 比较对象 | 预期 |
| --- | --- |
| 指定 full 与按其保号的当前候选 | 仅普通节点已知矩形变化，ref、树形、顺序和其余 compact 字段均相同时，五块均空，保留 `base`。若交付 delta，正文 `changes=0`，不生成空 `~ n…`。仍交付新的 O。 |
| 同时有标签、动作、等级、勾选、可见节点或顺序变化 | 如实表达其余差异。容器矩形变化仍可形成 `set.bounds`。同 ref 变角色等不可表达情况淘汰该基线，按原规则另选或交付 full。 |
| 常规 `act` 认领的 O 与后观察 | 同前景同屏幕、compact 内容相同、完整树因平移而不同，按原规则为 `tree_change=detail_only`。两树内容都相同才为 `unchanged`。其余情况下命中空历史差分可为 `matched_base`。不要从 `changes=0` 推导 `tree_change`。 |
| 画面与操作证据 | compact 相同的场景增加，按[现行条件](../../../docs/interface.md#L643)可能进入 `visual_change` 比较。其预算、排除条件与比较阈值不改，不从空差分推断像素静止、执行结果或 `scroll.effect`。 |
| 原 O 和新 O 的 `inspect` | 两个 O 各保留自己的完整矩形。即使 compact 相同，查看移动后的节点也必须能读到新位置。保留期内补看不取新帧、不消费 O，仍可能因内容不可用或超额失败。 |

## 5. 算法

```text
projectCompactNodes(n, screen, ancestors)
    按原规则处理露边细条、输入去重和标签截断
    if n.Bounds == nil
        out.Bounds = UnknownBounds()
    else if n.Role == root or n.Role == scroll
        out.Bounds = KnownBounds(*n.Bounds)
    else
        out.Bounds = HiddenBounds()
    递归孩子，照旧裁剪、扁平化、提升标签和缩短资源名

对普通候选和每个合格基线各自的候选
    在锁外从完整树构建 compact，校验并按规范 JSON 核算预算
    对基线候选计算 ReadDiff，按原子最终图 ReadApply
    验证还原树的角色和几何，核对逻辑相等与规范 JSON 字节相等
    使用相同的 tree v7 编码器分别量取候选 full 与 delta
    仅保留 10 × deltaBytes < 8 × fullBytes 的候选
    依次按较短 delta、当前基线、较新 revision 排序

提交前
    在原提交门禁内重验归属、撤权、显示、图龄、期限、基线和留存
    发布选中的 compact 及对应完整投影，或按原规则发布 full
```

1. **投影。** 删除仅供二元点交付的中心计算、祖先矩形传递和 1% 省略判定。保留 [露边裁剪](../../../internal/observation/read.go#L255)、[极小文本面积](../../../internal/observation/passive_text.go#L54)和截图共享的矩形工具。已知匿名包装和无动作文本原本就隐藏，源未知仍为未知。禁止仅凭隐藏状态删除带动作、内容或非默认状态的节点。
2. **校验。** 复用角色与几何判据覆盖 full、`add` 和 `replace` 的每层定义。读树解码不再接受 `[x,y]`。`set` 的显式值只允许 `hidden`、`null` 或合法四元矩形。[ReadApply](../../../internal/observation/read_diff.go#L85) 在组装后、返回前校验完整结果，拒绝给普通节点赋矩形或给容器赋 `hidden`。不要求无状态 MCP、单条 `~` 解析器保存基线或猜测角色。点不会进入 `ReadDiff`，无需在编码末端滤行。
3. **选择。** 按[原有基线条件](../../../docs/architecture.md#L273)保留强制 full、基线可用性、平手优先级和严格 80% 门槛。计量含首尾、短 base、空行和末尾 LF。差分无法表示、编码或回放校验失败时放弃该候选，其余候选继续竞争。没有合格候选时用合法 full，不能用空 delta 掩盖异常。
4. **失败与撤销。** 普通候选构建、校验或编码失败按 [publicCandidate](../../../internal/engine/capture.go#L1361) 的层级错误路径处理。超过公开树、内部快照或留存预算时沿用 [`tree_too_large`](../../../docs/interface.md#L767)。[提交重验](../../../internal/engine/capture.go#L555)与[留存回退](../../../internal/engine/capture.go#L644)不变。STOP、终态、取消、超时或代次失效使提交权失效时不发布迟到候选。正常 v7 树须直接编码成功，既有未知内容的整块 JSON 回退不作为迁移成功的证据。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/observation/read.go](../../../internal/observation/read.go#L151)、[doc.go](../../../internal/observation/doc.go#L42)、[legacy_pack_test.go](../../../internal/observation/legacy_pack_test.go#L9) | 在单次投影内按 §4.1 落位。删除只服务旧交付规则的辅助代码和参数，历史链夹具同步适配。保留裁屏、标签祖先、裁剪和提升逻辑。 |
| [internal/protocol/read_tree.go](../../../internal/protocol/read_tree.go#L21) | 移除读树专属的 `GeometryPoint`、`ReadBounds.Point`、`PointBounds` 及相等比较、编解码分支。保留[动作坐标类型](../../../internal/protocol/requests.go#L623)。让完整树编解码及差分定义复用几何校验。注意 [ReadTree.MarshalJSONTo](../../../internal/protocol/read_tree.go#L620) 当前不自行调 `Validate`，须覆盖直接序列化路径。 |
| [internal/observation/read_diff.go](../../../internal/observation/read_diff.go#L65) | 在原子还原时落实带角色的校验。保留字段级比较与五块规划，拒绝非法目标几何时不改变原树。 |
| [internal/treetext/encode.go](../../../internal/treetext/encode.go#L18) | full、delta 同升 v7，移除点及点引用分支，复用原角色、动作推断和矩形缩写。保持 `changes` 为五块条目数之和。 |
| [internal/engine/capture.go](../../../internal/engine/capture.go#L945)、[evidence.go](../../../internal/engine/evidence.go#L290) | 共享编码器与投影自然生效。同步版本说明、预算与连续性夹具。维护导出的 `compact-tree.json` 随投影更新，原始事实和完整树不裁几何。不添加第二套比较器。 |
| [internal/mcp/tree_text.go](../../../internal/mcp/tree_text.go#L493)、[schema.go](../../../internal/mcp/schema.go#L225) | 清理对已移除读树类型的引用。英文 Server Instructions 说明仅根和滚动容器带矩形、优先用 ref、位置歧义时用原 O 补看。同步[指引断言](../../../internal/mcp/schema_test.go#L46)与[发现内容摘要](../../../internal/mcp/discovery_test.go#L15)。详细视图渲染不变。 |
| [scripts/mcp-probe/result_text.go](../../../scripts/mcp-probe/result_text.go#L39)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go#L312)、[result.go](../../../scripts/mcp-probe/result.go#L857)、[checks.go](../../../scripts/mcp-probe/checks.go#L1022)、[tree_body_consistency.go](../../../scripts/mcp-probe/tree_body_consistency.go#L137) | 一并更新分帧、节点语法、`~`、矩形引用、计数、版本报告和双通道正文核对。保留独立语法检查与[规范重编码比对](../../../scripts/mcp-probe/tree_body_consistency.go#L162)两条路径。 |
| [eval/mobile_use_eval/scenarios.py](../../../eval/mobile_use_eval/scenarios.py#L160) 及有关离线测试 | 当前模拟 full、同基线多份 delta 升 v7，去掉模拟点。按 O 保存该时刻的合成详情供模拟 `inspect` 读取，用与[坐标命中](../../../eval/mobile_use_eval/scenarios.py#L368)一致的矩形，不从删点后的文本或最新状态倒推。坐标操作、评分和任务不改。历史日志读取用例可保留旧版对照。 |

### 6.2 配置与取值

不增加请求字段、几何开关、同名特例或新工具。既有 `full=true` 只强制交付完整 compact 树，不能恢复中心点。需要普通节点矩形时调用 `inspect(reference=O, node=ref)`，同名目标也可用 `query`。使用最新有效 O 操作，不把历史补看当成续回输入权。

保留[既有预算](../../../docs/interface.md#L766)和[补看上限](../../../docs/interface.md#L801)。公开 full 按新规范 JSON 实际字节计量，仍限 128 KiB。内部单快照 4 MiB、总留存 32 MiB。详细整树 128 KiB、子树及查询 32 KiB。基线池时限、跨度、容量和比较门槛都不改。

### 6.3 日志与可观测性

沿用[基线选择与留存事件](../../../internal/engine/capture.go#L799)及原错误码。无新增日志、采集或调用方埋点。单测和探针只报告用例、版本、计数、字节数、判定或受控失败原因。原始树、差分、截图、输入、命令正文、响应和凭据不写日志或入库。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 单一权威、短锁与 STOP | 读树、差分、计量仍在锁外。无新工作位、缓存权威或 I/O 等待，STOP 不等待投影。已派发 Android 命令的物理状态不变。 |
| O/P 与条件提交 | 仍按原流程认领、撤权、重验和发布。`changes=0` 不恢复旧 O，也不触发 P 重派。[新 O 仍为 ready](../../../internal/engine/capture.go#L723)，可在自身有效期内按原准入规则用于输入。 |
| 三态与省略 | 保留未知与策略隐藏的区别。`set` 中 `false`、`0`、`""`、`[]`、`null` 不按空值过滤。字段缺席沿用指定基线。 |
| 动作及观察分层 | 目标解析、坐标手势、完整树保号、判稳、截图和滚动效果仍取各自的原证据。[错误详情 `target_center`](../../../docs/interface.md#L463)、候选矩形、图片 `crop` 与 `O.screen` 不属于本次删点范围。 |

### 6.5 契约与文档影响

按[发布规范](../../../docs/release.md#L30)，基于[版本源](../../../release/versions.json#L2)建议 `0.88.1 / 63 / 94 → 0.89.0 / 64 / 95`。`source_commit` 取实施时实际冻结基线短哈希，若沿用本文基线则为 `d3f976d`。只手改 `release/versions.json`，运行 `./scripts/generate-version.ps1` 和 `./scripts/generate-version.ps1 -Check`。发布清单另记实际构建提交全哈希。

普通 `/api/*` 和 `/v1/control/sync` 精确匹配共同契约，旧契约仍按 `409 contract_mismatch` 处理。独立 STOP 规则不变。新连接重新取得 full，解析器按 `tree v7` 分帧，不把 v6 基线混入 v7。外层 `result v4`、`inspect v4`、`shell v2` 和 MCP 传输协议不变。只调整 Server Instructions，保留 14 个工具的名称、描述和输入 schema。[目录指纹](../../../internal/mcp/catalog.go#L54)不含这段指引，预计不变。用 `GOEXPERIMENT=jsonv2` 运行 `go run ./scripts/toolcatalog` 核验，另验线上指引和发现摘要。

实施时同步 `docs/{architecture,interface,client,mcp,integration}.md` 的几何、差分、基线计量、点击等级示例和补看说明，清理 `input @` 等旧示例。核对 `docs/{release,control-protocol,maintenance-evidence,benchmark,quickstart,runbook}.md` 以及 `README.md`、`README.zh-CN.md` 的版本、请求头和树例。仓库[调用方 Skill](../../../skills/mobile-use/SKILL.md#L24)已建议用 ref 和原 O 补看，无需变更宿主配置或安装内容。正式文档只写落地后的行为，独立文档审计另行执行。

## 7. 预期效果与能力边界

### 7.1 能治什么

普通控件的角色和语义相邻。水平或垂直平移的一批普通节点不会仅因已知中心点发生变化而逐项写入 `set`。同一规则同时减少 HTTP 和 MCP 结构化结果中的二元数组。需要完整位置时仍可按 O 和 ref 定位。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 同级两个“选择”只能按左右区分 | 行序不能证明空间关系。需查看同一 O 的 `inspect(query="选择")` 或结合图像确认。 |
| `swipe`、`double_tap`、`pinch` 仍需要坐标 | 沿用[动作参数](../../../docs/interface.md#L361)。用详细矩形或图像定位，几何中心也没有安全命中保证。 |
| 滚动后仍出现长 delta 或 full | 可见集合、ref、结构、文字、滚动容器矩形都可能变化。full 同时变短，部分差分可能跨过 80% 门槛。 |
| 空差分对应不同画面 | 比较对象是固定基线上的 compact 树。动画、像素、完整几何与最近一次观察的差异仍可存在。 |
| 补看无法返回全部详情 | 原 O 可能淘汰或内容超额，沿用原错误路径。新观察不能作为旧帧位置的证明。 |

### 7.3 成本

读树投影仍为单次递归，不新增设备请求。按最终树复核几何至多再遍历一次还原结果，可并入已有校验。角色恢复可能补写 `view`，个别行节省很少。空间判断可能增加一次或多次工具往返。常规 `act` 有更多机会满足现有视觉比较条件，可能产生后采样开销。需要同步升级接入端和探针。实际延迟、差分命中率、token 消耗和任务结果无预设提升比例。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 固定样本与反向对照 | 以 §1.1 的合成 full 和仅 `n3` 位移的两帧逐字断言 v7，大小分别为 281 和 43 字节。恢复旧投影时，普通节点无坐标、空差分及字节断言必须失败。 |
| 角色和未知态 | 覆盖普通按钮、可点文字、输入、无字 view、有标签 view、group、切换控件、context、同框、小面积及 `!swipe` 的 scroll。已知普通节点无几何，未知写 `null` / `-`，双向切换正确发出 `hidden` 或 `null`。详细矩形不变。 |
| 裁剪和选区 | 验证露边叶裁剪、匿名包装、被动文字、提升按钮与资源名、动作及等级保留。复用[真实投影连续性用例](../../../internal/engine/observation_continuity_integration_test.go#L1180)核对增删和父子迁移。折叠叶的普通及严格 `snap` 仍用原选区。 |
| 编解码和反例 | full、嵌套 `+` / `=` 和 `~` 分别注入二元值均失败。普通节点矩形、越界祖先引用、普通节点引用 `@` 和容器隐藏均拒绝。无角色 `set` 先验形状，给普通节点赋四元或给容器赋 `hidden` 在有基线时拒绝，原基线不变。引号中的坐标样文字保真。 |
| 固定基线重建 | 测纯移动、移动加状态、容器变框、已知与未知转换、增删替换、孩子重排、同基线连续两份差分及角色变化回退。逐例核对 `ReadApply` 与当前 compact 的逻辑和规范字节，空差分保留基线与新 O。 |
| 引擎选择及预算 | 复用[字节门槛用例](../../../internal/engine/tree_budget_test.go#L702)，在 v7 下 799/1000 合格，800/1000 淘汰。验证强制 full、主副基线竞争、128 KiB 边界与候选失败回退。 |
| 动作、截图和补看 | 常规 `act` 纯移动同语境得到 `detail_only`，与 `unchanged`、`matched_base` 分开断言。校验有资格与排除视觉比较的分支。旧新 O 可分别补看不同矩形，`inspect` 整树、节点、查询和超额行为不变。复验 ref 输入、坐标输入及独立 `target_center`。 |
| HTTP、Go 客户端、MCP 和 Windows 探针 | 覆盖 `text`、`both`、`structured`，full 与 delta、默认动作、负动作、矩形 `@` 和空块均可解析。有效树不退到 JSON。故意篡改双通道任一方的标签，保持语法和条数合法，探针必须报告内容不一致，防止旧块头查找器静默跳过比较。核对旧契约拒绝和新指引。 |
| 离线调用方 | `eval/tests` 中行为、迁移、Oracle、报告相关用例识别 v7。模拟树无中心点，两个历史 O 的补看分别保留原标签与矩形，同名目标可按 ref 或原有坐标路径命中。 |

按改动路径先跑定向用例及反向对照。代码与文档收敛后，由主代理集中执行 `./scripts/test-nonengine.ps1` 和 `./scripts/test-engine.ps1`，遵守分组及超时规则。离线评测只执行受影响的 pytest 用例。不得用重复全跑替代失败归因。

### 8.2 实机/系统级

以下为实施计划，**尚未执行**。主代理在一台归属明确的测试手机上亲自完成。优先复用 `com.mobileuse.probe` 合成页面和虚拟屏，避免使用个人应用或真实业务数据。

1. **同源构建。** 先提交实现，在干净的同一提交按[发布步骤](../../../docs/release.md#L48)执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。用 `./scripts/build-host-tools.ps1` 替换 Windows `build/mcp-probe.exe`，再用 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验 `build/host-tools-manifest.json`。两份清单核实源码全哈希、干净状态、版本、契约、目录指纹、产物哈希和大小，另核验手机签名、包名和 APK 载荷。记录探针替换前后哈希。
2. **手机覆盖安装。** 用 `adb devices -l`、`adb forward --list` 核对设备与转发归属。结束旧活动会话，核验清单通过后执行 `adb -s $serial install -r build/release/control.apk`，同签名覆盖单 APK，含设备服务与手机 HTTP MCP，保留 App 私有数据和配对。异常时不卸载、不清库。打开控制 App，核对授权、STOP、显示模式、服务版本和会话准入。测试靶若需更新，单独用 `./scripts/build-probe.ps1 -Isolated` 构建同仓库测试 App，不计入正式交付。
3. **独立接入。** 依[运行说明](../../../docs/runbook.md#L75)用指定设备的 `adb forward` 建立主机 `18881 → 18880`、`18883 → 18882` 两条转发。先确认端口未被他用，再复核归属。按 [AGENTS.md 第 26 条](../../../AGENTS.md)只读对应设备环境变量，先 User 后 Process。缺失或核实后仍 401 时请用户检查变量，不跨机试密钥。配置只存仓库外私有临时文件。使用新探针独立进程核验在线 HTTP、MCP 初始化、Server Instructions、工具目录及两种树块。

```powershell
./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置路径>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

4. **最小行为闭环。** 独立探针完成后另开受控会话。以手机 HTTP MCP 的 `both` 模式核对同一次调用的文字与结构化结果，另以 HTTP API 验证 compact 完整节点。每次新操作使用新 P，按实际返回的 O 和基线取证。测试驱动限定已核实的虚拟屏、受控包及任务。[shell](../../../internal/engine/shell.go#L1048) 只用于切换、核对合成场景，不发布观察。不得用[强制 full 的旧辅助函数](../../../scripts/mcp-probe/snap_suite.go#L118)采集要验证的差分。

滚动页与卡片页分开会话，前者收尾后再开始后者。卡片会话从 `app(open)` 打开测试靶，确认 [ProbeActivity](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ProbeActivity.java#L27) 获得焦点且任务归属为 `owned`，用[定向广播](../../../scripts/mcp-probe/snap_suite.go#L71)发送 `open`。核实[接收器回执](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/SnapFixtureActivity.java#L43)、前台任务和 `SNAP_SCENE`，再驱动 [`base`、`move20` 与 `price`](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/SnapFixtureActivity.java#L199)。每次切换后单独读取 `report` 确认实际布局。

| 场景 | 验收 |
| --- | --- |
| 容器和普通节点 | 在测试靶的[滚动页](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java#L633)确认真实 `scroll` 和普通控件均出现。根和滚动容器可还原四边，普通节点已知位置不带几何，二元 `bounds` 和点引用均为 0。 |
| 位置变化 | 在稳定的 `base` 页面强制 full 取得 F，按标签动态定位卡片，`inspect` 核对原框。驱动 `move20` 后核对布局报告，以 `observe(reference=F, full=false)` [确认 ready full](../../../internal/engine/observe.go#L78)并请求后帧。要求 `base` 指向 F、五块为空、`changes=0`、新 O 有效。按同一 ref 补看两帧，左右边各增加 20 px，上下边不变。 |
| 真实内容变化与输入 | 保持基线 F 可用，驱动 `price` 后确认卡片回到 F 的位置。以当前 O 请求非强制观察，要求返回指向 F 的非空 delta，还原后显示新价格，无普通节点坐标更新。用最新 ready O 和动态 ref 点击一次 [`SNAP_CHILD`](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/SnapFixtureActivity.java#L121)，后观察仍满足新规则。 |

点击前后分别对 `report` 的[布局和计数](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/SnapFixtureActivity.java#L215)按 [`parseSnapLayout`](../../../scripts/mcp-probe/snap_suite.go#L38) 解析，单独断言 `before.taps == 0` 且 `after.taps == before.taps + 1`。点击后不调用[要求计数为零的 `drive("report")`](../../../scripts/mcp-probe/snap_suite.go#L89)，原截图套件继续保留零点击保护。

实机须确认单一变因，若布局抖动、保号失败、基线不符或意外交付 full，记录具体原因，不能将缺失的差分判为零差异通过。定位后用同包可控夹具隔离变量，保持验收条件不变。用例结束后 `end`、`status` 核对会话与收尾，清理本次转发和临时配置。独立进程验证与依赖方切换分开记录，依赖 Agent 的配置和重连由用户处理。

### 8.3 记录

实施后写入 `maintenance/verification/compact-tree-container-bounds.md`。开头声明实机范围，分别记录已实现、已单测、已实测内容，列出实现提交、构建工具与命令、设备环境、清单、字节与差分计数、补看位置变化、反向对照、失败及未执行原因。区分 Windows 磁盘替换、独立进程验证、依赖方切换。只保留脱敏汇总，遵守 §6.3。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已确认的方向 | 采用 B。整个 compact 视图统一去掉普通节点中心点，只保留 `root` 和 `scroll` 的矩形。`inspect` 保持不变。 |
| 直接结果 | 普通节点已知矩形间的移动不单独形成差分。仍按指定 full 还原，整树和差分共用规则。 |
| 随本稿一并确认的工程选择 | 保留显式未知，容器按角色保留已知框，矩形仍可用 `@`。采用 §6.5 的版本和 §8 的最小验证、交付安排。 |

独立审阅的三条意见均采纳。§6.4 按引擎发布逻辑明确空差分下新 O 的输入权。§8.2 将点击后的计数核验与截图套件的零点击保护分开，并按接收器的焦点条件隔离两个场景。三项均澄清既有行为，不改变产品判据，归档时记入 §11.2。

### 9.2 未决

没有另需选择的产品路线。整份提案仍待用户确认。实施负责人在动手前核对版本占用和实际冻结基线，构建时记录真实指纹。若基线前进影响契约、判据或时序，修订后重新请用户确认。

## 10. 实施顺序

1. 用户确认后，核对 HEAD 与版本，固定 §1 的字节样本、§4 的读写矩阵和 §8 的反向对照。
2. 先统一协议模型和 compact 投影，再接入差分回放及共享 v7 编码。接口确定后，MCP、Windows 探针与离线场景适配可并行。执行受影响路径的定向测试和反向对照。
3. 更新唯一版本源并生成、核验版本及目录指纹。同步已落地的正式文档与示例，由另一名独立只读子代理审计涉及的 `docs/` 文件，处理发现项并复检至 clean。主代理按 §8.1 集中运行两份测试脚本。提交实现、文档和提案原稿，写明审计结论，保持提案状态不变。
4. 在同一干净实现提交上按 §8.2 构建、核验手机单 APK 和 Windows 主机清单，完成 `build/mcp-probe.exe` 磁盘替换。核验后由主代理同签名覆盖安装含手机 HTTP MCP 的控制 APK，保留私有数据。核对双端口转发，以新探针独立验证手机 HTTP MCP，再完成最小实机闭环与收尾。
5. 实现提交落盘后按[归档流程](../../process.md)单独移入 `maintenance/proposals/implemented/`，重写并检查链接，头部写实现提交全哈希。补 §11.1 落点和 §11.2 偏差、未执行项及审阅意见取舍理由，更新同名验证记录。部分实现明确缺口，仅结论变化时更新 `maintenance/status.md`，单独提交归档。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 实现提交 `d22dd69` 的落点与结果 |
| --- | --- |
| §4.1 角色与几何 | [read.go](../../../internal/observation/read.go) 的 `ProjectCompactTree`、`projectCompactNodes` 和 `compactBounds` 仅保留根和滚动容器的已知矩形。源未知仍显式表示。完整矩形继续用于 `ProjectDetailedNode`、截图与动作。 |
| §4.2–5 完整定义和差分 | [read_tree.go](../../../internal/protocol/read_tree.go) 删除读树点类型，`ReadBounds.decodeValue`、`validateReadDefinition`、`ReadTree.MarshalJSONTo` 和 `ReadDelta.Validate` 共用矩形或角色约束。[read_diff.go](../../../internal/observation/read_diff.go) 的 `ReadApply` 校验最终树，保留字段未改、隐藏和未知的区别。 |
| §5 正文与计量 | [encode.go](../../../internal/treetext/encode.go) 的 `EncodeFull`、`EncodeDelta`、`writeSubtree` 和 `writeNodeGeometry` 统一输出 v7，矩形缩写仅引用同一份定义内最近的带框祖先。[capture.go](../../../internal/engine/capture.go) 的 `publicCandidate`、`treeTextBaselineDelta` 复用新投影与编码器。 |
| §6 接入 | [schema.go](../../../internal/mcp/schema.go) 的 `ServerInstructions` 说明 ref 和原帧补看。[tree_text.go](../../../internal/mcp/tree_text.go) 的 `validateBoundsForState` 去除点分支，保留详细渲染规则。[探针语法](../../../scripts/mcp-probe/result_text.go) 的 `analyzeTreeDeltaBody` 与[双通道检查](../../../scripts/mcp-probe/tree_body_consistency.go) 的 `checkTreeBodyAgainstStructured` 覆盖空差分和正文一致性。 |
| §6 离线调用方 | [scenarios.py](../../../eval/mobile_use_eval/scenarios.py) 的 `SceneNode.render`、`Scene.publish`、`Scene.inspect` 按 O 保存合成详情。坐标命中与补看共用 `node_bounds`。 |
| §6.5 版本与文档 | 从[唯一版本源](../../../release/versions.json)生成 `0.89.0 / 64 / 95`。同步 11 份正式文档和两份 README。工具仍为 14 个，目录指纹未变。 |
| §8 验证与交付 | [固定样本](../../../internal/engine/compact_container_test.go) 的 `TestCompactContainerBoundsBlocks` 锁定 full 281 字节及空 delta 43 字节。两份 Go 测试脚本和受影响的 25 项离线用例通过。单 APK 同签名覆盖安装与 Windows 探针替换均来自上述实现提交。OnePlus 实测滚动页、卡片位移、同基线改价、按 ref 点击和收尾通过。 |

### 11.2 与提案不同或未执行

| 事项 | 结论与理由 |
| --- | --- |
| 独立提案审阅 | 采纳三项澄清。空差分仍产生新的 ready O。按接收器焦点约束将滚动页和卡片页拆成独立会话。点击后独立解析计数，避免与截图套件的零点击保护冲突。 |
| 独立实现审查与正式文档审计 | 采纳探针拒绝空 `~` 的建议，反例证实纯文本通道原会漏判。采纳旧按钮示例、字段全集、候选基线淘汰和默认角色推断四项文档意见，分别与线格式及实现对齐。文档复检 clean。 |
| 预算和基线测试夹具 | 精确字节用例改用有效根矩形和已知默认状态。备用基线用例以三处标签变化制造较长差分，原来的三次普通位移已无可见差异。原字节门槛与留存判据均未放宽。 |
| 受控实机脚本 | 两次初查误把 compact 按钮角色或显式 `view` 套入详细文本。依据原 v4 编码规则校正临时断言，再核对同一 ref 的四边。产品代码及验收判据未改。 |
| 交付范围 | 提案内的必交项均完成。测试靶哈希一致，未重装。未执行依赖方 Agent 配置或重连，按约定由用户处理。实机范围限一台 OnePlus 和合成页面，未做第三方应用或 token 收益评估。 |

---

## 附：本提案不改变的事项

- 设备采集、触摸选点、保号和稳定性算法，完整树、详细补看与错误候选的矩形。
- 输入动作、手势坐标、屏幕尺寸、图像裁剪和坐标回投规则。
- 工具数量、工作调度、会话与租约、O/P 单向消费、STOP、恢复、日志白名单及消息边界。
