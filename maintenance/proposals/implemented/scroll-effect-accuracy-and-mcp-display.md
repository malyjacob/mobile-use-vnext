# 提案：提升受控 scroll 效果判据准确率并在 MCP 文本按需显式 effect

状态：已实现（实现提交 `15ffa7c`，`2026-12-04`）。
基线提交：`7ab789b53299dc7cb3b6a55dcf5ade35b27c7df1`（分支 `master`，`2026-12-04`）。
实现与验证记录：[scroll-effect-accuracy-and-mcp-display.md](../../verification/scroll-effect-accuracy-and-mcp-display.md)。
适用范围：`act` 的 `scroll` 分支后观察效果推断（`Result.effect`）、`scroll` 后观察 `Observation.hint` 联动、`mcp` `result v4` 文本投影与工具描述面、独立探针 `scripts/mcp-probe` 及正式文档与发布交付。
影响范围：`internal/engine/scroll.go`、`internal/engine/act.go`、`internal/engine/scroll_effect_test.go`、`internal/engine/scroll_test.go`、`internal/mcp/result_text.go`、`internal/mcp/schema.go`、`internal/mcp/result_text_test.go`、`internal/mcp/result_manifest_test.go`、`internal/mcp/result_text_v4_test.go`、`internal/mcp/result_parity_test.go`、`internal/mcp/schema_test.go`、`internal/mcp/server_test.go`、`scripts/mcp-probe/`、`release/versions.json` 与生成版本文件、`docs/`、`README.md`、`maintenance/verification/`。
契约（`/api/*` 字段与 `contract_version`）：JSON 字段集合与结构形状不改变（`Result.effect.state` 仍为 `observed`/`not_observed`/`unknown`），但 `effect` 计算语义、`scroll` 后观察 `Observation.hint` 推导、MCP `result v4` 文本显式规则与工具描述面改变；按 [发布规范](../../../docs/release.md#2-单一版本源) 实施时须递增共同 `contract_version`（基线 `38`，拟升为 `39`，实施前重新核对 [versions.json](../../../release/versions.json) 且本提案落盘不修改版本源）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[scroll.go](../../../internal/engine/scroll.go)、[act.go](../../../internal/engine/act.go)、[capture.go](../../../internal/engine/capture.go)、[settle.go](../../../internal/engine/settle.go)、[result_text.go](../../../internal/mcp/result_text.go)、[schema.go](../../../internal/mcp/schema.go)、[result_text_test.go](../../../internal/mcp/result_text_test.go)、[result_manifest_test.go](../../../internal/mcp/result_manifest_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[schema_test.go](../../../internal/mcp/schema_test.go)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go)、[result_semantics.go](../../../scripts/mcp-probe/result_semantics.go)、[result.go](../../../scripts/mcp-probe/result.go)、[catalog.go](../../../scripts/mcp-probe/catalog.go)）。

---

## 0. 摘要

调用方在使用 `act(scroll)` 后，因 MCP 默认返回精简树（无动作 `RoleText` 隐藏几何），常出现页面已滚动但精简树增量看不出位移甚至触发 `change=detail_only hint=snap` 的盲区；同时原 `Result.effect` 自 `0.27.0` 起被 MCP 文本全面隐藏，且其原有推断在大翻页换血、单节点变形、折叠标题、超界长文本与动画页面上频繁输出 `unknown` 或误报。

本提案选定**“零额外截图 I/O 重塑 `scroll` 效果判据 + MCP 文本高信噪比显式（方向 A）”**：在 `internal/engine` 利用已有 `Projection`/`RawBounds` 补齐“内容换血”“超界单/多文本位移”“容器弹性重匹配”“去单点变形否决”“请求同向位移校验”和“去无关动画阻塞 `not_observed`”；在 MCP `result v4` 文本恢复独立 `effect=observed` / `effect=not_observed` 输出，继续省略低置信的 `effect=unknown`，并在 `effect` 已明确时抑制 `scroll` 因 `tree_change` 误发的 `hint=snap`。**明确不做** `swipe` 效果推断、**不做**动作前后双截图像素对比、**不修改** `Result.effect` 的 JSON 结构或 `observation.quality` 省略规则。

---

## 1. 问题

### 1.1 现象与代价

1. **精简树隐藏纯文本几何，使真实 `scroll` 在节点树上“无感”甚至反向提示截图**：
   - 当滚动页主体为无动作纯文本（如文章长文、评论正文）且 `step`/`half` 滑动未让大量条目进出屏幕时，精简树完全不带这些文本的坐标，调用方收到一个没有坐标变更的树，甚至在 `obs` 行看到 `change=detail_only hint=snap`，误以为“没有滚”而额外发起一次 `snap` 截图往返，或反复重复滑动导致翻过头。
2. **原有 `effect` 准确率与信噪比过低，曾被迫从 MCP 文本全量隐藏**：
   - 在 [0.10.0 验证记录](../../../maintenance/verification/semantic-scroll-observation-quality.md#L151-L167) 中，Settings 5 次受控 `scroll` 取得 4 次 `unknown`（`container_changed` / `size_changed`）、0 次 `observed`；在 [0.13.0 验证记录](../../../maintenance/verification/scroll-safe-trajectory-and-viewport-effect.md#L139-L144) 中，X 首页 19 次 `scroll` 全部 `unknown`（`insufficient_anchors` / `container_changed`）。
   - 因为大量真实滚动和真实触底都落入 `unknown`，[0.27.0 提案](wait-content-stability-and-text-omit.md#L46-L47) 将 `effect` 从 MCP 文本和整个工具描述面彻底隐藏；隐藏后调用方彻底失去服务侧完整树上的滚动位移总结。

### 1.2 证据链

按独立通路逐项取证（均以基线 `7ab789b5` 为准）：

#### 通路一：精简树与观察提示对纯文本滚动的掩蔽
1. `compactHidesBounds` 对所有无动作 `RoleText`、`AnonymousPlain` 及屏占 `<1%` 节点返回 `true`（隐藏几何），非 `root`/`scroll` 节点也只交付二元中心点：[read.go:372-389](../../../internal/observation/read.go#L372-L389)、[read.go:555-571](../../../internal/observation/read.go#L555-L571)。
2. `publishTreeAttempt` 在锁外计算 `EqualCompactContent` 与 `EqualPublicTreeContent`；当纯文本行移动导致完整公开树几何变化而精简树完全相同时，`tree_change` 落入 `detail_only`，随后 `observationHint` 在无有效图片时直接产出 `hint=snap`：[capture.go:382-390](../../../internal/engine/capture.go#L382-L390)、[capture.go:509-521](../../../internal/engine/capture.go#L509-L521)、[capture.go:617-636](../../../internal/engine/capture.go#L617-L636)、[tree_change_test.go:79-94](../../../internal/engine/tree_change_test.go#L79-L94)。
3. `Act` 先调用 `captureAndPublish` 生成并固定 `public.Hint`，之后才调用 `inferScrollEffect` 计算 `effect`，二者没有联动：[act.go:270-310](../../../internal/engine/act.go#L270-L310)。

#### 通路二：原 `computeScrollEffect` 的五处结构性失准
1. **换血与低存活锚点假 `unknown`**：`matchScrollUnits` 要求内容键双侧严格唯一（[scroll.go:2139-2162](../../../internal/engine/scroll.go#L2139-L2162)），`scrollEligibleUnit` 排除所有贴边与轴向裁剪单元（[scroll.go:2217-2228](../../../internal/engine/scroll.go#L2217-L2228)），且正证据要求 `len(eligible) >= 2`（[scroll.go:2309, 2377](../../../internal/engine/scroll.go#L2309)）。翻页把旧条目滑出、新条目滑入，或仅有 1 篇长文本/少数大卡片时，一律落入 `unknown(insufficient_anchors)`；同一容器内有多个相同标签按钮（如“点赞/关注”）时因不唯一被全部丢弃。
2. **容器祖先链过脆与单点变形全局否决**：`matchScrollContainer` 要求容器及所有祖先的 `contentKey`（含 `Text` 和 `Description`）完全不变（[scroll.go:1967-2029](../../../internal/engine/scroll.go#L1967-L2029)）；此外任一匹配单元正交边变化 `>1px` 或非贴边轴向尺寸变化 `>1px` 立即直接返回 `unknown(size_changed)`（[scroll.go:2329-2335](../../../internal/engine/scroll.go#L2329-L2335)），否决其余一致移动单元。
3. **动画页阻塞 `not_observed`**：负证据强依赖 `quality.State == stable` 与 100% 唯一匹配（[scroll.go:2399-2409](../../../internal/engine/scroll.go#L2399-L2409)），而 `act` 后收敛使用含全部 `bounds` 和无动作叶子的三层摘要 `sampleDigestOf`（[settle.go:298-371](../../../internal/engine/settle.go#L298-L371)），导致播放页/直播/倒计时页面即便完全不动也常年为 `unknown(unstable_post_frame)`。
4. **超界长文本假 `not_observed`**：`scrollContentUnits` 已取出未裁剪 `raw.RawBounds`（[scroll.go:2095](../../../internal/engine/scroll.go#L2095)），但主循环位移和负证据只使用裁剪后 `rect`（[scroll.go:2336, 2387-2409](../../../internal/engine/scroll.go#L2336)），导致超视口大文本滚动后可见框不变却输出 `not_observed`（[scroll_effect_test.go:728-747](../../../internal/engine/scroll_effect_test.go#L728-L747)）。
5. **2px 阈值与不校方向**：`effectMinDisplacementPx = 2`（[scroll.go:43](../../../internal/engine/scroll.go#L43)）且四桶仅判双参照同号、不核对请求方向（[scroll.go:2355-2376](../../../internal/engine/scroll.go#L2355-L2376)），到底后的微小反弹（≥2px）也可判为 `observed`。

#### 通路三：MCP 投影、描述面与探针的现状锁定
1. `v4ResultFields` 将 `effect` 标为 `v4Omitted`、`encodeResultText` 直接吞掉 `effect` 不输出（[result_text.go:44, 142, 399-401](../../../internal/mcp/result_text.go#L44)）；`result_manifest_test.go:228-276` 断言 `effect` 不出现在 text。
2. `TestDiscoveryOmitsObservationInternals` 扫描整个 `CatalogSnapshot()` 与 `ServerInstructions()`，禁止出现 `effect`/`滚动效果`/`observed`/`not_observed`（[schema_test.go:91-115](../../../internal/mcp/schema_test.go#L91-L115)）。
3. `scripts/mcp-probe` 的 `v4Parser`、`compareResultTextToStructured`、`checkScrollEffect`、`checkEffectTextLine` 与 `containsHiddenResultTerm` 均硬编码拒绝文本出现 `effect=` 与描述面出现 `effect`（[result_v4.go:370, 1984](../../../scripts/mcp-probe/result_v4.go#L370)、[result_semantics.go:228](../../../scripts/mcp-probe/result_semantics.go#L228)、[result.go:597-629](../../../scripts/mcp-probe/result.go#L597-L629)、[checks.go:1077-1086](../../../scripts/mcp-probe/checks.go#L1077-L1086)、[catalog.go:100-108](../../../scripts/mcp-probe/catalog.go#L100-L108)）。

### 1.3 为什么直觉会出错

- **直接把旧 `effect` 放回 MCP 文本、不改算法**：只会重新把大量 `effect=unknown` 倒回模型上下文，回到 #40/#41 当初被迫隐藏的状态。
- **在精简树里放开所有 `RoleText` 的 bounds**：会让普通列表/文章页的树 token 体积暴增并破坏现有 `tree v5` / compact 裁剪与增量压缩收益，且仍无法表达跨页换血。
- **对所有 1 个单元的容器无条件用位移判 `observed` 或 `not_observed`**：若该单单元是一个 `200px` 悬浮标签，单节点微动不应代表整容器滚动；若该单单元是一个内嵌 `WebView`，它外框不动也绝不能判为 `not_observed`（内部网页内容可能已滚）。
- **用简单的“同位置矩形匹配”直接当原地刷新或 `not_observed`**：若列表每行高度完全一致、整页刚好滚过一整行的倍数，新条目会落进与旧条目一模一样的矩形框里；若不加全局存活门槛，同框匹配会把整页换血错当成原地更新并抹掉换血正证据。
- **在 `scroll` 前后增加双截图像素比对**：每次滑动多出截屏往返延迟，且容易被虚拟屏状态栏时间跳动、动图/视频背景触发假阳性，违背现行零额外设备 I/O 约束。

---

## 2. 目标与非目标

### 目标

1. **G1（高精度且高召回的 `scroll` 效果判据）**：在零额外设备采集 I/O 下，解决 `scroll` 在以下真实场景的失准与大量 `unknown` 噪音：
   - 补齐容器内内容换血（`page`/`full` 翻页导致原锚点滑出）与长文超界单/多节点 `RawBounds` 位移正证据；
   - 消除容器/祖先纯文本刷新导致的容器失配、消除孤立单个节点变形对整容器的否决；
   - 位移阈值提升至 `4px` 且要求符合请求方向，避免 `2px` 抖动与触底反向回弹误报 `observed`；
   - 消除屏外/无关无动作元素动画导致的 `not_observed` 失效（仅要求后观察收敛真实采样 `>= 2` 帧，即 `quality.State` 为 `stable` 或 `unstable`）与超界文本假 `not_observed` 盲区。
2. **G2（MCP 文本高信噪比独立显式与 `hint` 联动）**：
   - `result v4` 文本恢复独立 `effect=observed` / `effect=not_observed` 行，`effect=unknown` 在文本层条件省略（`structuredContent` 与 `/api/*` 保留完整三态）；
   - `scroll` 已得出明确 `effect`（`observed`/`not_observed`）且后观察内部视觉分类 `postObs.VisualKind == ""`（且 `public.Visual == ""`）时，抑制 `detail_only`/`unchanged` 误触发的 `hint=snap`；
   - MCP 工具描述与 `callerGuide` 补充 `effect` 含义（保持 `observation.quality` 继续隐藏）。
3. **G3（探针、文档、契约与整组交付闭环）**：同步更新 `scripts/mcp-probe`、正式 `docs/`（独立只读审计 clean）、唯一版本源并按 AGENTS.md 第 19/24 条完成发布构建与实机闭环。

### 非目标

- **不覆盖 raw `swipe`**：`swipe` 语义包含侧滑返回、拉抽屉、拖拽与切歌，不纳入 `effect` 计算与投影。
- **不新增设备截图 I/O 或请求参数**：不增加截屏对比、像素哈希或请求控制开关。
- **不改 `Result.effect` 的 JSON 结构与枚举**：保持 `{"state":"observed|not_observed|unknown"}`，不新增 `reason`/`anchors`/`coverage` 等顶层或嵌套响应成员。
- **不恢复 `observation.quality` 到 MCP 文本或工具描述面**：`quality` 仍保持仅结构化可见、`v4Omitted` 省略。
- **不改 `compact` 精简树裁剪规则、`tree v5` 语法、`act` 重验/派发/O/P/STOP 逻辑与 `status(P)` 语义**（`status(P)` 与重复 `P` 自动沿用已保存 `op.Effect` 的新文本投影，不重算）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 维持隐藏 `effect`、旧 `computeScrollEffect` 与 `detail_only hint=snap` | 零 | 纯文本滚动在精简树继续无反馈且误发 `hint=snap`；调用方长期缺反馈 |
| R2 仅放开 MCP 文本显式，不改算法 | `result_text.go` 输出旧 `effect`；仅修 `hint=snap` | 改动小，但仍需改探针/文档/契约 | 真实翻页大量报 `unknown`、动画页不出 `not_observed`、超界文本误报 `not_observed`，重演 #40/#41 噪音 |
| **R3 零截图重塑 `scroll` 判据 + 文本仅显式确定态（选定）** | `scroll.go` 补齐 `RawBounds`、弹性容器匹配、去重复换血、容忍局部变形、方向一致性与去无关动画负证据；`act.go` 抑制已确定态的纯树变化 `hint=snap`；MCP 文本输出 `effect=observed\|not_observed` 并省略 `unknown` | 改动跨越 `engine`/`mcp`/`mcp-probe`/`docs/`，须升级 `contract_version` 并整组发布验证 | 对**无障碍树完全不上报内容节点且 `RawBounds` 也不变**的自绘 Canvas/封闭 WebView，零截图下仍只得 `unknown`（由 `hint=snap` 兜底，属物理能力上限） |
| R4 动作前后双截图像素对比兜底 | 对每次 `scroll` 前后抓两张图做容器区像素比较 | 每次滚动增加截图往返与 CPU 成本；动图/时间跳动误报多；违反零额外 I/O 原则 | 静态视频/动图区域在未滚时仍可能因像素变而误判滚动 |

**选择理由**：R3 在不增加任何设备 I/O、不改变精简树紧凑性与 JSON 结构的前提下，同时解决“精简树掩蔽纯文本滚动”“旧算法假阴性/假 `not_observed` 过多”“文本输出 `unknown` 噪音”“纯文本滚动误发 `hint=snap`”四重问题。若实机证明自绘 Canvas/黑盒 WebView 占比极高且调用方不愿响应 `hint=snap`，再另行立项评估 R4。

---

## 4. 判据

`computeScrollEffect(pre, post, quality, direction, ctx, deadline)`（`pre` 为派发前最后一次重验读取的 `scrollFrame`，`post` 为后观察状态 `postObs`，`direction` 为规范化后的请求方向）按以下可判定规则计算：

### 4.1 固定服务常量与请求方向映射

| 常量/符号 | 值 | 说明 |
| --- | --- | --- |
| `effectMinAnchors` | `2` | 常规多单元共识与 `not_observed` 的最小配对单元数 |
| `effectMinDisplacementPx` | `4` | 正证据最小轴向中心位移（相对旧 `2px` 上调，过滤 1–3px 舍入与微抖） |
| `effectConsensusPercent` | `75` | 正证据分子占分母的最小整数百分比 |
| `effectNoMoveTolerancePx` | `1` | 负证据允许的静止像素容差与同位置框配对容差 |
| `effectMaxSizeDeltaPx` | `1` | 尺寸稳定与容器正交边容差 |
| `effectTurnoverMinPercent` | `40` | 双向换血占非静态重复槽位（`len(preUnits)+len(postUnits)-2*len(staticDupMatched)`）的最小整数百分比 |
| `effectCPUBudgetMS` | `100` | 纯 CPU 预算上限；超时或 `ctx` 取消即 `unknown(cpu_budget)` |

请求方向对应的**预期内容位移符号 `expectedSign`**（与 [接口 §6](../../../docs/interface.md#L700-L705) 方向定义严格一致）：
- `direction == "down"`（手指从下往上滑，内容上移）：`vertical = true`，`expectedSign = -1`（`delta < 0`）；
- `direction == "up"`（手指从上往下滑，内容下移）：`vertical = true`，`expectedSign = +1`（`delta > 0`）；
- `direction == "right"`（手指向左滑，内容左移）：`vertical = false`，`expectedSign = -1`（`delta < 0`）；
- `direction == "left"`（手指向右滑，内容右移）：`vertical = false`，`expectedSign = +1`（`delta > 0`）。

### 4.2 两级容器匹配与容器守卫

1. **第 1 级精确匹配**（沿用现行 `matchScrollContainer`）：在 `post.Projection.Capture.Nodes` 中找与 `pre` 容器具有相同完整 `contentKey`（`Package/Class/ResourceID/Text/Description`）与相同祖先 `contentKey` 链的节点；唯一命中则使用该索引；若命中 `>=2` 个，视为歧义，直接返回 `unknown(container_changed)`（不再降级到第 2 级）。
2. **第 2 级弹性匹配**（仅当第 1 级为 `0` 命中时执行）：
   - 设 `structuralKey(n) = (Package, ClassName, ResourceID)`（忽略容器与祖先链上的 `Text`/`Description`，容忍折叠顶栏标题或角标更新）。
   - 在 `post.Projection.Capture.Nodes` 中先过滤原始节点满足 `structuralKey`、祖先 `structuralKey` 链匹配且 `Scrollable && Visible` 的候选，再结合预构建/单次解析出的公开节点映射检查以下条件（避免在大量节点下重复 `O(N)` 反查 `publicNodeByRawIndex`）：
     1. 对应有效公开节点 `postPublic` 满足 `isScrollContainer(postPublic)` 且 `postPublic.Bounds != nil`；
     2. 与 `pre` 公开容器矩形满足 `sameScrollScope(preRect, postRect, preScreen, postScreen, direction)`。
   - 仅当**恰好命中 1 个**时采用该索引；否则返回 `unknown(container_changed)`。
3. **公共容器能力与正交边守卫**：双侧公共节点均为有效 `isScrollContainer`；`orthogonalScrollEdgesStable(preRect, postRect, vertical)`（正交两边差均 `<= 1px`）且 `preRect ∩ postRect` 非空；否则返回 `unknown(container_changed)`。同时记录 `containerUnchanged = rectsEqualWithin(preRect, postRect, 1)`。

### 4.3 内容单元采集与四步隔离配对

单元采集扩展 `scrollContentUnits` / `scrollContentUnit`：遍历容器公开子树中所有非 `context`、非 `root`、非 `input`、非受保护、有非空 `label` 或公开 `resource`、裁入容器后正面积的**叶子内容单元**；记录裁剪矩形 `rect`、未裁剪源矩形 `raw`（`RawBounds` 非空时取 `RawBounds`，否则回退 `Bounds`）及标记 `hasRaw = !rawNode.RawBounds.Empty()`、`contentKey`、`structKey`（`Package/ClassName/ResourceID`）、公开节点 `role` 与交互能力标记 `interactive`（`len(node.Actions) > 0` 或可点击/输入等交互语义）。轴向中心统一使用 `Top + (Bottom - Top)/2` 与 `Left + (Right - Left)/2`（避免负坐标 `RawBounds` 向零截断或溢出）。定义矩形尺寸刚性谓词 `rectRigid(a, b)` 为 `absInt(a.Width()-b.Width()) <= 1 && absInt(a.Height()-b.Height()) <= 1`，其中 `rawRigid(pre, post)` 即 `rectRigid(pre.raw, post.raw)`。若 `preUnits` 和 `postUnits` 均为空（如纯白板或封闭 WebView），后续因无证据直接落入 `unknown`。

对 `preUnits` 与 `postUnits` 按以下四步顺序配对，并**严格隔离唯一位移锚点与重复静止件**（已配对索引不再参与后续步骤）：

1. **Pass 1 唯一 `contentKey` 锚点配对（`uniqueMatched`）**：统计全量 `preUnits` 与 `postUnits` 的 `contentKey` 频次；仅当某个 `key` 在两侧均**恰好出现 1 次**时，配对存入 `uniqueMatched`（保持原 `matchScrollUnits` 唯一锚点集合不变）。
2. **Pass 2 剩余重复键同框静止配对（`staticDupMatched`）**：仅对 Pass 1 未配对的非唯一/错位重复键（如每张卡片上的 `"点赞"`/`"评论"` 图标），按 `contentKey` 分桶，选定满足 `rectsEqualWithin(pre.rect, post.rect, 1) && rectRigid(pre.rect, post.rect)` 且（双侧 `hasRaw` 时）`rectsEqualWithin(pre.raw, post.raw, 1) && rawRigid(pre, post)` 的候选。为消除 `1px` 容差非传递性导致的顺序歧义，分两轮确定性先序 1-to-1 贪心：首轮仅匹配 `0px` 完全重合框，次轮对剩余候选匹配 `<=1px` 框。配对结果存入独立的 `staticDupMatched`——**永不进入 P1 `uniqueMatched`/`eligible`**（仅用于 P2 扣除静态重复槽位及 §4.5 验证重复控件静止），从而避免等距卡片或固定重复星标稀释唯一锚点移动共识。
3. **Pass 3 孤立原地改字配对（`inPlaceUpdated`）**：设当前已确认静止/唯一配对数 `settledMatched = len(uniqueMatched) + len(staticDupMatched)`。仅当 **`settledMatched >= 3`** 且 Pass 2 后双方剩余未配对单元均**恰好为 `1` 个**（即 `remPre == 1 && remPost == 1`，保证孤立动态数占主体静止锚点 ≤1/3，彻底绝缘于翻页与等高列表槽位切换）时，若该唯一剩余对 `(pre[i], post[j])` 具有相同 `structKey`、相同 `role` 与 `interactive` 语义，且满足 `rectsEqualWithin(pre.rect, post.rect, 1) && rectRigid(pre.rect, post.rect)` 及（双侧 `hasRaw` 时）`rectsEqualWithin(pre.raw, post.raw, 1) && rawRigid(pre, post)`，则配对为 `inPlaceUpdated`（计 `inPlaceCount = 1`）。
4. **Pass 4 多集净差统计（内容换血）与剩余统计**：记录 Pass 1–3 后仍未配对的单元数量 `remAfterPre`、`remAfterPost`，并对这些剩余 `pre` 与 `post` 单元按 `contentKey` 建多重集计数 `preRem[k]`、`postRem[k]`：
   - `excessPre = Σ max(0, preRem[k] - postRem[k])`（真正从容器离开的单元数）；
   - `excessPost = Σ max(0, postRem[k] - preRem[k])`（真正新进入容器的单元数）；
   - 非静态重复总槽位 `turnoverUnits = len(preUnits) + len(postUnits) - 2*len(staticDupMatched)`。
   - 注：同 `key` 若因非重叠平移导致留在 Pass 4，多集差 `preRem[k] - postRem[k]` 仍自然抵消而不虚增 `excess`（但 `remAfterPre > 0` 会阻止 Step 7 误判 `not_observed`）；而等高翻页中碰撞于同位置的重复图标已入 `staticDupMatched` 并从 `turnoverUnits` 扣除，不会把 `100%` 卡片内容替换稀释到 `40%` 以下。

日志指标定义：`units = max(len(preUnits), len(postUnits))`；常规记录 `Anchors = len(uniqueMatched)`、`Coverage = Anchors * 100 / units`（若最终结论为 `not_observed`，则统一以 `settledAnchors = len(uniqueMatched) + len(staticDupMatched)` 记为 `Anchors` 与 `Coverage = settledAnchors * 100 / units`，使包含 `1` 唯一标签+`5` 重复按钮或纯重复静止页的日志如实反映实际静止依据）。

### 4.4 `observed` 正证据判据（路径 P1 位移 或 路径 P2 换血）

满足 P1 或 P2 任一即判 `observed`（`Reason = ""`）：

#### 路径 P1：唯一匹配单元沿请求方向一致位移（含 `RawBounds` 与单主导单元规则）
1. **全集刚性与 `maxMoveAll` 统计（兼顾 Step 7 `not_observed`）**：
   - 对 `uniqueMatched` 与 `staticDupMatched` 中每对检查 `rectRigid(pre.rect, post.rect)` 及（仅当双侧 `hasRaw`）`rawRigid(pre, post)`，任一越界则 `allUnitsRigid = false`；
   - `maxMoveAll` 取上述全部配对在 `rect` 与有效 `raw` 上的轴向中心差绝对值最大值（对 `inPlaceUpdated` 其在 Pass 3 已保证刚性与 `<=1px`）。
2. **保留原 `scrollEligibleUnit` 契约与区分 `情形 I` / `情形 II` / 真实变形**：
   对 `uniqueMatched` 中的每一对 `pair`：
   - **情形 I（保留原 `scrollEligibleUnit`）**：双侧 `!touchScrollAxisEdge`、`!axisClipped(vertical)` 且 `rectRigid(pre.rect, post.rect)`，测量框取 `(pre.rect, post.rect)`，加入 `eligible`（原 `scrollEligibleUnit` 函数专用于判定裁剪框资格，原有反向测试边界完全保留）；
   - **情形 II（独立判定 `scrollRawEligibleUnit`）**：不满足情形 I 时，若双侧 `hasRaw == true` 且 `rawRigid(pre, post)` 为真，且满足：
     - `containerUnchanged` 为真且 `pre.axisClipped(vertical) || post.axisClipped(vertical)`（至少一侧实测超越视口，确认 OS 未裁剪 `RawBounds`）；或
     - `!containerUnchanged` 且 `pre.axisClipped(vertical) && post.axisClipped(vertical)`（双侧本就越界，防止容器下沿内缩盖住静止底边节点制造假 `raw` 锚点）。
     测量框取 `(pre.raw, post.raw)`，加入 `eligible`；
   - **非边缘裁剪形变过滤**：既未入情形 I 也未入情形 II 时，取测量宽高差（双侧 `hasRaw && (pre.axisClipped || post.axisClipped)` 时取 `raw` 宽高差，否则取 `rect` 宽高差）；仅当 `orthogonalDelta > 1` 或（`!touchScrollAxisEdge(pre.rect) && !touchScrollAxisEdge(post.rect)` 且 `axisDelta > 1`）时，记 `deformedCount++`；否则（如容器边缘缩进引起的单侧贴边纯轴向裁剪）安全跳过、既不入 `eligible` 也不计 `deformedCount`。
3. **双参照 + 请求方向校验**：
   对每个 `eligible` 配对（所选框为 `preBox, postBox`）：
   - `absDelta = axisCenter(postBox) - axisCenter(preBox)`；
   - `relDelta = (axisCenter(postBox) - postOrigin) - (axisCenter(preBox) - preOrigin)`（纵向 origin 取容器 `Top`，横向取 `Left`）；
   - 仅当 `absInt(absDelta) >= 4`、`absInt(relDelta) >= 4`，且 **`sign(absDelta) == expectedSign && sign(relDelta) == expectedSign`** 时，计 `expectedMovers++`。（`sign` 为 `-1` 或 `+1`）。
4. **P1 成立条件**：
   - **多锚点共识**：`len(eligible) >= 2 && expectedMovers >= 2 && expectedMovers * 100 >= (len(eligible) + deformedCount) * 75`；
   - **或 单主导内容单元豁免**（覆盖长文单 `TextView` 独自滑动，以及短标题刚滑出视口仅剩单篇长文继续滑动的场景）：`len(uniqueMatched) == 1 && len(staticDupMatched) == 0 && inPlaceCount == 0 && deformedCount == 0 && len(eligible) == 1 && expectedMovers == 1 && (excessPre == 0 || excessPost == 0)`，且该单元满足（`pre.axisClipped(vertical) || post.axisClipped(vertical) || preRawAxisExtent * 2 >= containerAxisExtent`）。

#### 路径 P2：同一容器内的双向内容换血
若 P1 未命中，检查 `excessPre >= 1 && excessPost >= 1` 且满足以下之一：
- `excessPre >= 2 && excessPost >= 2 && turnoverUnits > 0 && (excessPre + excessPost) * 100 >= turnoverUnits * 40`（双侧至少各替换 2 个非重复单元，且双向净换血占非静态重复槽位 `>= 40%`）；
- 或 `len(uniqueMatched) == 0 && len(staticDupMatched) == 0 && inPlaceCount == 0`（容器内可见单元 100% 全部更替，覆盖仅有 1–2 个大卡片整屏换掉且无静态重复锚点的场景）。

> 为什么该条件比原判据安全且准确：必须先经过第 4.2 节的容器身份与正交边守卫，已过滤孤立计时器（Pass 3）及静态重复件冲突（Pass 2），并要求双向既有离屏又有入屏，排除单侧新增一条异步提示；当 10 个静态重复图标旁只有 1 个角标改字时，`excessPre=1 (<2)` 且 `staticDupMatched > 0` 会阻断两条 P2 分支，不会误判。

### 4.5 `not_observed` 负证据与回退 `unknown`

设 `settledAnchors = len(uniqueMatched) + len(staticDupMatched)`。当 `observed` 未成立时，仅在以下条件**全部成立**时返回 `not_observed`（`Reason = ""`）：
1. `containerBoundsUnchanged == true`（容器四边差均 `<= 1px`）；
2. `allUnitsRigid == true`（`uniqueMatched` 与 `staticDupMatched` 在 `rect` 与有效 `raw` 上宽高差均 `<= 1px`）；
3. `quality != nil && (quality.State == protocol.QualityStable || quality.State == protocol.QualityUnstable)`（即后观察收敛真实采样了 `>= 2` 帧并完成帧间比较；既消除无关播放动画导致的 `unstable` 假 `unknown`，也绝不把只采 `0` 或 `1` 帧就退出的 `QualityUnknown(not_sampled|budget|unreadable)` 误放行为 `not_observed`）；
4. `len(preUnits) >= 2 && len(postUnits) >= 2 && settledAnchors >= 2`（允许纯重复静止控件页判 `not_observed`，同时防止单个节点或单个黑盒 WebView 被误判为没动）；
5. **`remAfterPre == 0 && remAfterPost == 0`**，即 Pass 1–3 全覆盖无未配对剩余（等价于 `len(preUnits) == len(postUnits) && settledAnchors + inPlaceCount == len(preUnits)`，且必然 `excessPre == 0 && excessPost == 0`），彻底杜绝“固定标题 + 发生平移/变形的重复键按钮”绕过静止校验误报 `not_observed`；
6. `inPlaceCount <= 1 && inPlaceCount * 3 <= settledAnchors`（与 Pass 3 同一门限，至多 1 个且不超过静止锚点 1/3 的孤立计时器跳变）；
7. `maxMoveAll <= 1`（全部 `uniqueMatched` 与 `staticDupMatched` 对在 `rect` 与有效 `raw` 上轴向中心差均 `<= 1px`）。

其余情况统一返回 `unknown`，按有序诊断原因写受控日志：`container_changed` / `size_changed`（`deformedCount > 0` 或 `!allUnitsRigid`） / `incomplete_coverage`（`len(preUnits) != len(postUnits) || settledAnchors != units || inPlaceCount > 0`，即存在换血、残余未配对单元或原地改字未达到 `not_observed` 全静止条件） / `unstable_post_frame`（`quality == nil || (quality.State != stable && quality.State != unstable)`） / `insufficient_anchors`（有效匹配/候选 `< 2`） / `ambiguous_motion`（双向冲突、位移 2–3px 或反向回弹）。

### 4.6 观察级 `Observation.hint` 与 MCP `result v4` 投影规则

1. **`act.go` 联动 `Observation.hint`**：
   - 在 `Act` 常规成功并取得 `public`、`postObs` 后，正常调用 `inferScrollEffect` 并经 `commitScrollEffect` 原子提交到 `op.Effect`；
   - **当且仅当** `commitScrollEffect` 成功写入且结果为 `observed` 或 `not_observed`，且 **`postObs != nil && postObs.VisualKind == "" && public != nil && public.Visual == "" && public.Hint == protocol.HintSnap`** 时，将本次返回 `public.Hint` 清空为 `""`；
   - 保留边界：用 `postObs.VisualKind == ""` 作为主守卫可防止 **delta 帧同类 visual 去重将 `public.Visual` 置空**（[capture.go:507-508, 603-606](../../../internal/engine/capture.go#L507-L508)）后误删 `image_heavy` / `media_surface` / `sparse_tree` 页面上的 `hint=snap`。当视觉分类非空或 `effect == "unknown"`（如黑盒 WebView 且 `tree_change` 为 `unchanged`/`detail_only`）时，`hint=snap` 原样保留。`tree_change`（`unchanged`/`detail_only`/`matched_base`）客观事实完全保留不改。
2. **MCP `result v4` 文本投影（[result_text.go](../../../internal/mcp/result_text.go)）**：
   - `v4ResultFields` 中 `"effect"` 由 `v4Omitted` 改为 `v4Object`（保留 `"effect.state": v4Token`），从 `v4OmittedResultFields` 中移除 `"effect"`；
   - 在位置 1（控制标量起始，`text_input` 之前）：当顶层 `effect` 存在时置 `handled["effect"] = true`，并调用同闭合模式的 `renderEffectV4`（对齐现有 `renderTextInputV4` / `renderAutoRecoveryV4` 约定）：
     - 严格解析 `effect` 对象（闭合形状：非 `null` 对象、仅含 `state` 成员、`state` 为非空 `resultToken`）；**任一形状或 token 校验失败，整对象返回 `false` 并统一走 `json v1 path="/effect"` 无损兜底**（不拆分 `"/effect/state"`）；
     - 若 `state` 为 `"observed"` 或 `"not_observed"` → 输出单行 **`effect=observed`** 或 **`effect=not_observed`**；
     - 若 `state` 为 `"unknown"` → **文本层条件省略不输出**；
     - 若 `state` 为其他合法 token（兼容扩展）→ 输出 `effect=<state>`（不静默丢弃）；
   - `structuredContent` 与 `/api/*` 保留完整三态；`structured` 模式报错 `diagnostic v1` 保持输出 `effect.state` 不变；`status(P)` 与重复 `P` 经同一 `encodeResultText` 自动复现该规则。
3. **MCP 工具描述与引导（[schema.go](../../../internal/mcp/schema.go)）**：
   - `callerGuide` 与 `act` 的 `scroll` 分支补充精简英文说明：明确 `scroll` 在有明确结论时会返回 `effect=observed` 或 `effect=not_observed`（省略表示树无法证明，必要时结合树变化或 `hint=snap`）；
   - `TestDiscoveryOmitsObservationInternals`（[schema_test.go:97-105](../../../internal/mcp/schema_test.go#L97-L105)）、`containsHiddenResultTerm`（[catalog.go:100-108](../../../scripts/mcp-probe/catalog.go#L100-L108)）与 `TestInstructionsCheck`（[probe_test.go:2013](../../../scripts/mcp-probe/probe_test.go#L2013)）移除 `"effect"`/`"滚动效果"`/`"observed/not_observed/unknown"`/`"observed"`/`"not_observed"`，**继续保留** `"quality"`/`"观察质量"`/`"unstable"` 禁止词门禁；同步更新 `CatalogFingerprint` 常量（[result_parity_test.go:655](../../../internal/mcp/result_parity_test.go#L655)），且发现面总字节数保持在 `15,000 B` / `17,500 B` 预算内。

---

## 5. 算法

### 5.1 `computeScrollEffect` 流程

```text
1. validate pre/post/ctx/deadline -> unknown(post_observation_failed | cpu_budget)
2. matchScrollContainer(pre, post):
     exact contentKey + ancestry -> unique? use : (count>=2 -> container_changed)
     else resilient structuralKey + structuralAncestry + sameScrollScope -> unique? use : container_changed
   check preContainer/postContainer are scroll containers, orthogonalEdgesStable(<=1px), positive overlap
   containerUnchanged = rectsEqualWithin(preRect, postRect, 1)
3. collect preUnits, postUnits (leaf content units with rect, raw, hasRaw, structKey, role, interactive)
4. match units in 4 isolated passes:
     Pass 1: exact unique contentKey across all units -> uniqueMatched
     Pass 2: remaining non-unique contentKey with rect/raw <=1px & rigid (0px exact first, then <=1px) -> staticDupMatched (isolated from P1)
     Pass 3: if settledMatched>=3 && remPre==1 && remPost==1: same structKey/role/interactive & bounds<=1px & rigid -> inPlaceCount
     Pass 4: remaining multiset diff -> remAfterPre, remAfterPost, excessPre, excessPost; turnoverUnits = len(preUnits)+len(postUnits)-2*len(staticDupMatched)
   settledAnchors = len(uniqueMatched) + len(staticDupMatched)
5. evaluate P1 (displacement on uniqueMatched; allUnitsRigid & maxMoveAll track uniqueMatched U staticDupMatched):
     for pair in uniqueMatched:
       eligible? (scrollEligibleUnit -> pre.rect/post.rect OR scrollRawEligibleUnit -> pre.raw/post.raw)
       else if non-edge-clipping deformation -> deformedCount++ (edge-clip exclude does not count as deformed)
     count expectedMovers in eligible with |absDelta|>=4 && |relDelta|>=4 && sign==expectedSign(direction)
     if multi-anchor consensus (>=2 && >=75% of eligible+deformed)
        OR (len(uniqueMatched)==1 && len(staticDupMatched)==0 && inPlaceCount==0 && deformedCount==0 && len(eligible)==1 && expectedMovers==1 && (excessPre==0 || excessPost==0) && dominant RawBounds)
        -> return observed
6. evaluate P2 (turnover):
     if excessPre>=1 && excessPost>=1 && ((excessPre>=2 && excessPost>=2 && turnoverUnits>0 && (excessPre+excessPost)*100>=turnoverUnits*40)
        || (len(uniqueMatched)==0 && len(staticDupMatched)==0 && inPlaceCount==0)):
       return observed
7. evaluate negative evidence (not_observed):
     if containerUnchanged && allUnitsRigid && quality!=nil && (quality.State==stable || quality.State==unstable) &&
        len(preUnits)>=2 && len(postUnits)>=2 && settledAnchors>=2 &&
        remAfterPre==0 && remAfterPost==0 && inPlaceCount<=1 && inPlaceCount*3<=settledAnchors && maxMoveAll<=1:
       return not_observed (with Anchors = settledAnchors)
8. return unknown with prioritized diagnostic reason
```

### 5.2 `act(scroll)` 联动时序与失败边界

```text
静态 scroll 规划 (锁外) -> acquireWork -> claim O -> revalidateScrollTarget (frame)
-> dispatchScroll (一次 swipe)
   ├── not_executed -> 无 effect
   ├── uncertain -> effect=unknown (MCP text 省略, structured 保留)
   └── executed -> captureAndPublish -> public, postObs
         ├── revoked / post failed -> effect=unknown (MCP text 省略)
         └── post ok -> computeScrollEffect(frame, postObs, public.Quality, dir)
               -> commitScrollEffect(work, op, state)
                  ├── false (revoked/frozen) -> result.Effect=unknown (MCP text 省略, 不改 public.Hint)
                  └── true -> result.Effect=state
                        ├── state in {observed, not_observed} & postObs.VisualKind=="" & public.Visual=="" & public.Hint=="snap" -> public.Hint=""
                        └── else -> 保持 public.Hint
```

| 情形 | `outcome` | `effect` (JSON / `structured`) | MCP 文本 (`result v4`) | `obs.hint` |
| --- | --- | --- | --- | --- |
| 静态拒绝 / `target_changed` / `busy` | `not_executed` | 无 | 无 | 按交付规则 |
| 派发回执未知 | `uncertain` | `{"state":"unknown"}` | 省略 `effect=` | 无观察 |
| 已执行、后观察撤销或失败 | `executed` | `{"state":"unknown"}` | 省略 `effect=` | 无或按失败规则 |
| 已执行、常规或纯文本/换血/超界滚动 | `executed` | `{"state":"observed"}` | `effect=observed` | `postObs.VisualKind==""` 时抑制 `snap` |
| 已执行、容器与内容确实未动（含外部动画） | `executed` | `{"state":"not_observed"}` | `effect=not_observed` | `postObs.VisualKind==""` 时抑制 `snap` |
| 已执行、黑盒 WebView/Canvas 或模糊状态 | `executed` | `{"state":"unknown"}` | 省略 `effect=` | `unchanged`/`detail_only` 保留 `hint=snap` |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/engine/scroll.go](../../../internal/engine/scroll.go) | 扩展 `scrollContentUnit`（`structKey`、`role`、`interactive`、`hasRaw`）及 `axisCenter` 中点计算；实现 `matchScrollContainer` 两级匹配、四步隔离配对（唯一键 / 静止重复件 / 孤立原地改字 / 多集换血）、`scrollRawEligibleUnit`（保留原 `scrollEligibleUnit` 契约）、请求方向判据、非边缘变形过滤、单主导单元规则及 `stable\|unstable` 负证据。 |
| [internal/engine/act.go](../../../internal/engine/act.go) | 在 `commitScrollEffect` 成功后，当 `state` 为 `observed`/`not_observed` 且 `postObs != nil && postObs.VisualKind == "" && public != nil && public.Visual == "" && public.Hint == protocol.HintSnap` 时清除 `public.Hint`。 |
| [internal/engine/scroll_effect_test.go](../../../internal/engine/scroll_effect_test.go)、[internal/engine/scroll_test.go](../../../internal/engine/scroll_test.go) | 调整明确变更预期（`TestScrollEffectNotObservedNeedsFullCoverageAndStable`、`TestScrollEffectFixedTitlesDoNotProveNotObserved` 与 `TestScrollEffectStillNotObserved` 下的 `clipped_oversized_units` / `not_observed_needs_stability`），保持 `TestScrollEffectAxisViewportShrinksWithInternalMovers`（`484-508`）、`TestScrollEffectEqualSizeClipDriftUnknown`（`691-713`）、`TestScrollEffectInsufficientAnchors`（`444-453`）与 `TestScrollEffectInternalDeformationUnknown`（`644-654`）契约全绿，补充等距卡片、重复星标、单篇长文、`hint=snap`（含 delta 同类 visual 保留）等单测。 |
| [internal/mcp/result_text.go](../../../internal/mcp/result_text.go) | 将 `v4ResultFields["effect"]` 改为 `v4Object`，从 `v4OmittedResultFields` 移除 `"effect"`，新增 `renderEffectV4`：显式输出 `effect=observed` / `effect=not_observed`，条件省略 `unknown`，非法形态或非 token `state` 整对象走 `json v1 path="/effect"`。 |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go) | 在 `callerGuide` 与 `act` 描述中简明说明 `scroll` 的 `effect=observed` / `effect=not_observed` 与省略含义，保持字节预算与 `quality` 隐藏不变。 |
| [internal/mcp/result_text_test.go](../../../internal/mcp/result_text_test.go)、[result_manifest_test.go](../../../internal/mcp/result_manifest_test.go)、[result_text_v4_test.go](../../../internal/mcp/result_text_v4_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[schema_test.go](../../../internal/mcp/schema_test.go)、[server_test.go](../../../internal/mcp/server_test.go) | 更新 `expectedResultV4`（`result_text_test.go:1478` 仅条件省略 `effect.state == "unknown"`）、`TestResultV4QualityEffectOmissionManifest`、`TestEffectQualityModeParity` 与 `TestCatalogFingerprintBaseline`（`result_parity_test.go:169-223, 391, 655`）、`TestDiscoveryOmitsObservationInternals`（`schema_test.go:97-105`，含移除 `"observed/not_observed/unknown"`）及 `TestActScrollForwarded`，保持 `quality` 仍严格隐藏。 |
| [scripts/mcp-probe/](../../../scripts/mcp-probe/)（`result_v4.go`、`result_semantics.go`、`result.go`、`checks.go`、`catalog.go`、`result_modes_test.go`、`probe_test.go`） | 同步 `effect=` 标量解析与 `finish()`（仅拒 `effect=unknown`）及 `json v1 path="/effect"` 一致性、`both` 对比（仅 `unknown` 省略）与 `catalog` 禁止词；更新 `probe_test.go:1119`（`fakeResultText`）、`probe_test.go:2013`（`TestInstructionsCheck`）与 `result_modes_test.go`。 |
| [release/versions.json](../../../release/versions.json) 与版本生成物、`docs/`、`README.md` | 实施时递增 `contract_version` / `release_version` / `android_version_code`，运行 `scripts/generate-version.ps1`，同步文档并过独立只读审计。 |

### 6.2 配置与取值

- 不新增外部配置项或请求参数。
- 新增内部固定常量：`effectMinDisplacementPx = 4`（由 `2` 上调）、`effectTurnoverMinPercent = 40`、`effectExpectedSign` 由 `direction` 确定性映射；其余 `effectMinAnchors = 2`、`effectConsensusPercent = 75`、`effectNoMoveTolerancePx = 1`、`effectMaxSizeDeltaPx = 1`、`effectCPUBudgetMS = 100` 保持不变。

### 6.3 日志与可观测性

- 复用现有 `scroll.effect` 白名单事件（[log.go:64-87](../../../internal/eventlog/log.go#L64-L87) 与 [scroll.go:2492-2504](../../../internal/engine/scroll.go#L2492-L2504)）：`operation_id`、`state`、`anchors`、`coverage`、`dominant_axis`、`reason`；不新增日志键，不记录树节点、ref、坐标、文本或包名。
- `anchors`/`coverage` 定义：`units = max(len(preUnits), len(postUnits))`；正常记 `anchors = len(uniqueMatched)`、`coverage = anchors * 100 / units`（当最终为 `not_observed` 时统一以 `settledAnchors` 即 `len(uniqueMatched) + len(staticDupMatched)` 记入 `anchors`/`coverage`）；已决态（`observed`/`not_observed`）的 `reason` 仍为空串。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威 / 状态锁短小 | 容器匹配、单元配对与换血判定均在 `e.mu` 锁外纯 CPU 完成，只读既有 `Capture`/`Projection`，`commitScrollEffect` 仍短锁条件提交；`public.Hint` 清除仅修改本次独占返回结构。 |
| STOP 不等待 / O 单向消费 / 提交条件化 | `inferScrollEffect` 仍在 `captureAndPublish` 成功发布后、锁外受 `ctx` 与 `100ms` 预算约束执行；撤销或冻结时 `commitScrollEffect` 拒绝写入并回退 `unknown`。 |
| 严格接入 / 三态与省略 | `/api/act` 请求解码不变；`Result.effect` 仍由 `structured`/`/api/*` 完整保留三态，`unknown` 仅在 MCP 文本层按契约条件省略。 |
| 事实分层 | `outcome=executed` 仍只代表手势派发确认，不因 `effect=not_observed` 或 `unknown` 改判；`tree_change` 保持树自身变化事实，只抑制 `effect` 已决态下的冗余 `hint=snap`。 |
| 日志白名单 | 无新键，无敏感内容。 |

### 6.5 契约与文档影响

- 按 [发布规范](../../../docs/release.md#2-单一版本源)，实施时须推进 `release/versions.json` 中的 `contract_version`（基线 `38` 拟升至 `39`）、`release_version` 与 `android_version_code`，并运行 `scripts/generate-version.ps1` 同步 Go/Java/XML 常量。
- 须同步的正式文档：
  - **语义、契约与发现示例同步**：
    - [docs/interface.md](../../../docs/interface.md)：更新 `Result.effect` 判据（两级容器匹配、四步隔离配对与换血、`RawBounds` 移动与超界单主导单元、非边缘变形过滤、方向一致性、`stable|unstable` 负证据）、更新 `Observation.hint` 在 `scroll` 已决态下的抑制规则、更新现行契约号；
    - [docs/mcp.md](../../../docs/mcp.md)：更新 `result v4` 投影顺序表与省略清单（`effect=observed|not_observed` 显式投影、`effect=unknown` 文本条件省略），更新 `scroll` 后 `hint=snap` 说明，移除过时“始终省略整对象”表述；
    - [docs/architecture.md](../../../docs/architecture.md)（含 §9 事实分层表对 `effect.state` 的精确表述）、[docs/integration.md](../../../docs/integration.md)、[docs/client.md](../../../docs/client.md)：同步 `effect` 语义/投影（若有描述）与版本示例。
  - **版本示例与发布基线同步**：
    - [docs/release.md](../../../docs/release.md)、[docs/runbook.md](../../../docs/runbook.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[README.md](../../../README.md)：按实际出现位置同步 `release_version` / `contract_version` 示例与清单检查基线（目前不含 `effect` 文本投影表述，不额外凭空扩写）。
- 所有 `docs/` 变更在实现提交前须通过 AGENTS.md 第 15 条独立只读文档审计并取得 `CLEAN` 结论。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- **纯文本页面 `scroll` 在精简树下无反馈且误劝截图**：后台完整树位移可精确检出 `effect=observed` 并抑制 `detail_only` 引发的 `hint=snap`。
- **Feed 流 `page`/`full` 翻页大换血**：内容换血正证据（含等高卡片含重复图标时的净槽位计算）使存活锚点 `< 2` 的正常翻页不再大量退化为 `unknown(insufficient_anchors)`。
- **超长正文 / 折叠顶栏 / 局部气泡变形场景**：利用 `RawBounds` 修复超界单/多文本滚动（包括顶栏滑出后长文继续滑动），避免误报 `not_observed` 或 `insufficient_anchors`；容忍折叠顶栏文本变化与单个子控件变形。
- **动画页面真实触底**：不再因旋转封面、播放进度条等无关元素导致的 `quality=unstable`（且实际采样 `>= 2` 帧）而拒绝 `not_observed`；同时抵御孤立计时器与重复图标干扰。
- **触底回弹与微小抖动**：`4px` 门槛与预期方向一致性拦截到底回弹 2–3px 造成的假 `observed`。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 纯自绘 Canvas、游戏画面或未向无障碍暴露子节点且 `RawBounds` 不变的封闭 WebView | 零额外截图 I/O 下节点树前后完全无变化信号，此时诚实保留 `effect=unknown`（MCP 文本省略）并由 `obs` 保留 `hint=snap` 引导调用方主动截图核对 |
| 混合容器（`>=2` 个静止原生标签 + 无子节点白盒内嵌 `WebView`/`Canvas`）内部网页滚动 | `scrollUnitBounds` 仅收集带 `label` 或公开 `resource` 的原生叶子，会跳过无子节点 WebView/Canvas 区域；若容器同时含 `>=2` 静止原生标签，内部滑动后仍会触发 `not_observed` 并连带抑制 `hint=snap`（该树只证明公开节点未动，见 [architecture.md#L1022](../../../docs/architecture.md#L1022)） |
| 同一滚动容器内由异步骨架屏替换、榜单整批刷新或无容器变化的全替换引起的假 `observed` | 零截图 I/O 下，P2 无法区分同容器内“滑屏换血”与“异步内容双向 `>=40%` 替换” |
| 孤立 `wrap_content` 动态计时器/角标因位数增减尺寸变化 `>1px` | 宽高差超过 `1px`（如 `"9"`→`"10"`）不满足 Pass 3 与刚性门限，会保守退回 `unknown(size_changed)` 而不强行判 `not_observed` |
| `swipe` 原始手势后的移动总结 | 本提案明确限定 `scroll` 分支，`swipe` 仍不产生 `effect` |
| 滚动容器内容完全未变但内部发生跨屏无坐标同构跳转（且恰好跳回同一组文案、同一位置） | 双帧静态比较无法区分“同文案异页”与“未滚动” |
| 容器自身在跨轴左右边缘发生 `>1px` 剧烈形变，或整页直接跳转到全新页面（前容器消失） | 按设计意图属于容器变化（`container_changed`），`unknown` 属真实边界而非缺陷 |
| `scroll` 因页面自身反转布局导致实际内容与标准手势方向完全反向移动、且无明显换血 | 方向守卫会拒绝判为常规 `observed`（保留 `unknown`，需借助大换血或结合树变化判断） |

### 7.3 成本

- **设备 I/O**：**0**（不增加采集、截图或 ADB/u2 往返）。
- **CPU**：`computeScrollEffect` 仍在锁外 `100ms` 预算内运行；四步隔离配对对两帧单元切片做哈希表与桶内局部对比，主体为 `O(U_pre + U_post)` 开销。
- **MCP 上下文**：每次明确结论的 `scroll` 响应仅增加约 `15–19` 字节（`effect=observed\n` / `effect=not_observed\n`）；不确定态省略 `effect=` 为 `0` 字节；抑制冗余 `hint=snap` 减少整轮多余 `snap` 工具调用与图片 Token 消耗。

---

## 8. 验证计划

### 8.1 单元测试

在 `internal/engine/scroll_effect_test.go`、`scroll_test.go`、`internal/mcp/` 与 `scripts/mcp-probe/` 覆盖并执行反向对照：

| 用例组 | 期望与反向对照（去掉对应实现后必红） |
| --- | --- |
| 超界长文本 `RawBounds`（单/多单元、去标题续滑） | 沿请求方向移动 `>=4px` 返回 `observed`（不再报 `not_observed` 或 `insufficient_anchors`）；短标题滑出+超长正文留存（`excessPre=1, excessPost=0`）仍 `observed`；反向移动不报 `not_observed`；小尺寸 `200px` 孤立单元移动（`InsufficientAnchors`）仍保持 `unknown` |
| 双向内容换血、等距卡片重复图标与静态重复控件 | `2` 固定标题+`4` 换血条目、0 锚点全换血、以及**4 张等高卡片全换血或移过 1 张且带 12 个重复图标**均返回 `observed`；`5` 个静态“点赞”重复按钮在静止时不触发换血并判 `not_observed`；静态重复图标旁孤立 `1` 个角标翻新不触发 P2；**`2` 静态唯一标签 + `4` 个平移 `100px` 同 `contentKey` 按钮**因 Pass 3 后仍有未配对剩余，必须拒判 `not_observed` 并返回 `unknown(incomplete_coverage)` |
| 等高 RecyclerView 槽位对齐换血（防 Pass 3 误吞） | 多条新卡片恰好落入旧卡片完全相同的矩形框内时，不被 Pass 3 当成原地更新，正确触发换血返回 `observed` |
| 容器弹性匹配、边缘裁剪保护与单点变形容忍 | 折叠顶栏文字变化走弹性匹配仍判 `observed`；4 个单元里 3 个一致移动 + 1 个角标变形判 `observed`；`InternalDeformationUnknown`（2/3 `<75%`）仍保持 `unknown(size_changed)`；`AxisViewportShrinksWithInternalMovers`（`484-508`）与 `EqualSizeClipDriftUnknown`（`691-713`）含 `scrollEligibleUnit` 反向断言保持全绿 |
| 动画页、1 帧超预算拦截与孤立计时器 `not_observed` | `quality=unstable(samples=2)` 或至多 1 个且占比 `<=1/3` 静止锚点的角标原地改字下仍返回 `not_observed`；1px 对边反向抖动（`Left:+1, Right:-1`）导致 `widthDelta=2` 应识别为形变而不是静止；`quality=unknown(samples=1, budget\|unreadable)` 与 `not_sampled` 保持 `unknown`；5 个槽位原地改字不返回 `not_observed` |
| 预期方向与 `4px` 门槛 | `down` 下仅 `2px` 移动或反向 `+10px` 回弹均不报 `observed` |
| `hint=snap` 联动与 delta `VisualKind` 保护 | `detail_only` + `effect=observed` 且 `postObs.VisualKind==""` 时 `public.Hint == ""`；`detail_only` + `effect=unknown` 保留 `hint=snap`；delta 帧 `public.Visual==""` 但 `postObs.VisualKind="image_heavy"` 时保留 `hint=snap` |
| MCP 文本投影、Manifest、`result_parity` 与探针 | `effect=observed`/`not_observed` 出现在 text 与 `both` 对齐；`effect=unknown` 在 text 省略；非 `scroll` 不出 `effect`；非法结构整对象回退 `json v1 path="/effect"`；`expectedResultV4`/`TestEffectQualityModeParity`/`TestCatalogFingerprintBaseline`/`probe_test` 同步更新且 `quality` 仍被发现面与文本门禁拦截 |

全量回归在代码与文档收敛后由主代理亲自执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`（AGENTS.md 第 24 条）。

### 8.2 实机/系统级

按 AGENTS.md 第 19、24 条在实现提交干净树上由主代理完成三项默认交付与验证：

1. **构建与双清单核验**：
   - `./scripts/generate-version.ps1 -Check`；
   - `./scripts/build-release.ps1` + `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - `./scripts/build-host-tools.ps1` + `./scripts/build-host-tools.ps1 -VerifyOnly`（替换 Windows `build/mcp-probe.exe` 并核对共同版本源与工具目录指纹）。
2. **手机单 APK 覆盖安装**：以 `adb install -r build/release/control.apk` 同签名覆盖安装并核验保留 App 私有数据（不卸载、不清库），启动服务并确认手机 HTTP MCP 就绪。
3. **双入口独立探针与最小实机闭环**（经 `adb forward` 转发手机服务端口与 HTTP MCP 端口，分别验证 `text` 与 `both` 模式；依赖方 Agent 配置与重连由用户自行处理）：
   - **纯文本阅读页（`RoleText` 占主体）微调 `scroll`**：验证 MCP 文本给出 `effect=observed` 且不再误发 `hint=snap`；
   - **信息流长列表 `scroll(down, page/full)` 大换血**：验证 `effect=observed` 命中；
   - **已触底列表或带播放动画页 `scroll(down)`**：验证明确返回 `effect=not_observed`；
   - **对照边界（若测试机有封闭 WebView/纯图页）**：记录 tree 无变化时省略 `effect=` 并保留 `hint=snap`。

### 8.3 记录

实现提交并完成实机后，单独提交归档与验证记录写入 `maintenance/verification/scroll-effect-accuracy-and-mcp-display.md`，写明实现提交 hash、产物清单、磁盘替换与独立探针结果（与依赖方切换分开记录）、实机实际执行的命令与真实结果、未覆盖项及原因。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 适用分支 | 仅 `scroll`，不含 raw `swipe` |
| 方案路线 | 选定 R3（零额外截图 I/O 重塑树/RawBounds 判据 + 文本显式高信噪比态） |
| 位移阈值与方向 | 最小位移 `4px` 且必须符合请求方向（禁止 2px 抖动与触底回弹假 `observed`） |
| 换血与弹性策略 | 四步隔离配对（唯一键 / 静止重复件 / 孤立原地改字 / 多集换血）+ 非静态重复槽位换血 `>=40%`（或无存活全替换）+ 两级容器匹配 + 非边缘单点变形容忍 + 单主导长文 `RawBounds` 豁免 |
| `not_observed` 稳定性条件 | 要求 `quality.State` 为 `stable` 或 `unstable`（真实采样 `>=2` 帧）、容器与全量配对单元静止刚性且无换血（容忍 ≤1 个且 ≤1/3 静止锚点的孤立原地改字） |
| MCP 文本显示（方向 A） | 恢复独立 `effect=observed` / `effect=not_observed` 行，文本层省略 `effect=unknown`；`structured` 保持三态 |
| `hint=snap` 联动 | `effect` 为 `observed` 或 `not_observed` 且 `postObs.VisualKind == ""`（且 `public.Visual == ""`）时，抑制 `detail_only`/`unchanged` 触发的 `hint=snap` |
| `observation.quality` | 继续省略于 MCP 文本与发现面，不在本次范围内 |

### 9.2 未决

| 事项 | 谁来定 | 什么时候定 |
| --- | --- | --- |
| 共同 `contract_version`、发行号与 `android_version_code` 最终数值 | 实现 agent（按当时 `release/versions.json` 递增） | 实施修改代码与文档时核对，不预占 |
| 实机测试所选具体页面/App 样本（如 Settings / B 站 / 知乎 / 网易云） | 实现 agent（视测试机已装应用与页面条件选定并如实记录） | 实机验证阶段 |

---

## 10. 实施顺序

1. 按当时 `HEAD` 核对 [versions.json](../../../release/versions.json) 递增版本号并运行 `scripts/generate-version.ps1`。
2. 在 `internal/engine/scroll.go` 与 `internal/engine/act.go` 实现 §4.1–§4.6 判据与 `hint=snap` 联动；先红后绿补齐 `scroll_effect_test.go` 与 `scroll_test.go`（含反向对照）。
3. 在 `internal/mcp/result_text.go` 与 `internal/mcp/schema.go` 实现 `effect=` 文本投影、条件省略与发现面文案；更新 `internal/mcp/*_test.go`（步骤 2 与步骤 3 可并行推进，先于全量汇总）。
4. 同步更新 `scripts/mcp-probe/` 解析、一致性和目录检查及探针单测。
5. 同步更新 `docs/` 与 `README.md`，交由**独立只读**文档审计 subagent 审计并修正至 `CLEAN`。
6. 主代理亲自执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`、Android/Go 检查并提交实现（提交 1）。
7. 在干净提交树执行 `build-release.ps1`、`verify-manifest.ps1`、`build-host-tools.ps1`，`adb install -r` 覆盖安装手机 APK，经双端口转发运行新 `build/mcp-probe.exe` 验证手机 HTTP MCP 与实机场景。
8. 归档本提案到 `maintenance/proposals/implemented/`、重写相对链接、补 §11 与 `maintenance/verification/scroll-effect-accuracy-and-mcp-display.md`、`maintenance/status.md` 单独提交（提交 2）。

---

## 11. 实现结果（归档时补写）

实现提交：`15ffa7c3bd7aaf5cc0ac2ec2794af81a229bfa6b`。实现与验证记录：
[scroll-effect-accuracy-and-mcp-display.md](../../verification/scroll-effect-accuracy-and-mcp-display.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1 固定常量与请求方向映射 | `internal/engine/scroll.go`：`effectMinDisplacementPx=4`、`effectTurnoverMinPercent=40`、`expectedScrollSign`、`signedSign`、`boxAxisCenter` |
| §4.2 两级容器匹配与容器守卫 | `internal/engine/scroll.go`：`matchScrollContainer`、`structuralKeyOf`、`structuralChainOf`、`sameStructuralChain`、`publicNodesByRawIndex`，复用 `sameScrollScope` |
| §4.3 内容单元与四步隔离配对 | `internal/engine/scroll.go`：扩展 `scrollContentUnit`（`structKey`/`role`/`interactive`/`hasRaw`）、`scrollContentUnits`、`pairScrollContentUnits`（唯一键 / 静止重复件 / 孤立原地改字 / 多重集净差） |
| §4.4 P1 位移正证据与 P2 换血 | `internal/engine/scroll.go`：`computeScrollEffect` 中的 `scrollEligibleUnit` 情形 I、`scrollRawEligibleUnit` 情形 II、非边缘变形过滤、4px 双参照方向校验、75% 共识、单主导内容单元、双向换血与零锚点全替换 |
| §4.5 负证据与诊断原因 | `internal/engine/scroll.go`：`computeScrollEffect` 的 `not_observed` 条件与末尾 `container_changed`/`size_changed`/`incomplete_coverage`/`unstable_post_frame`/`insufficient_anchors`/`ambiguous_motion` 归因；配对热循环预算采样与匹配失败优先 `cpu_budget` |
| §4.6 观察 hint 与 MCP 投影 | `internal/engine/act.go`：明确 `effect` 且 `postObs.VisualKind==""`、`public.Visual==""`、`Hint==snap` 时清空 `hint`；`internal/mcp/result_text.go`：`v4Object` 分类、移除 omitted 表、位置 1 的 `renderEffectV4`（显式两态、unknown 省略、非法整对象兜底）；`internal/mcp/schema.go`：`callerGuide` 与 `act` 描述 |
| 探针同步 | `scripts/mcp-probe/result_v4.go` 的 `effect=` rank 1 解析与 `finish()` 仅拒 unknown；`result.go` 的 `checkScrollEffect` 文本/结构化分流；`result_semantics.go` 的双通道条件省略；`catalog.go` 禁止词收窄；对应 `probe_test.go`、`result_modes_test.go`、`catalog_test.go` |
| 测试 | `internal/engine/scroll_effect_test.go`、`scroll_test.go` 新增/调整超界 RawBounds、换血、重复件、弹性容器、变形、方向、hint 联动与预算用例；`internal/mcp/*_test.go` 与 `scripts/mcp-probe` 测试同步 |
| 版本与发布 | `release/versions.json` 升为 `0.50.0` / `39` / `52`，生成 Go/Java/XML 常量；正式文档、`README.md` 与 `maintenance/verification/scroll-effect-accuracy-and-mcp-display.md` 同步 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| P2 零锚点分支增加全替换约束 | 在 §4.4 的 `len(uniqueMatched)==0 && len(staticDupMatched)==0 && inPlaceCount==0` 之外，要求 `excessPre==remAfterPre && excessPost==remAfterPost`。提案该分支的括号说明是“100% 全部更替”，但字面布尔式允许 4 个同键控件仅平移 2px、旁边 1 个角标改字时以 20% 净换血误判 `observed`；按提案意图收紧，并补反向用例 |
| P1 单主导增加同键剩余隔离 | 在 §4.4 单主导条件上要求双侧 `excess==remAfter`，避免长单元与已平移但同键抵消的重复件共存时独自判 `observed`；短标题单侧滑出（`excessPre=1, excessPost=0`）仍成立 |
| 配对热循环预算与匹配失败归因 | 提案要求 100ms 预算与 STOP 不等待；实现让 `pairScrollContentUnits` 接收 `expired` 回调并在重复键桶扫描中每 64 次采样，预算耗尽返回 `cpu_budget`；容器匹配失败前先检查预算。属于实现硬化，不改变判据 |
| `insufficient_anchors` 计入有效候选 | 末尾归因在 `settled`/两侧单元数之外增加 `len(eligible) < effectMinAnchors`，与 §4.5 “有效匹配/候选 `< 2`” 的文字一致；补两个触边单元无候选的用例 |
| 原始坐标 int32 域校验未执行 | 独立审查建议在原始框参与判据前校验有符号 32 位域；`RawBounds` 来自本机 Android 坐标域，提案未要求新增几何准入，且没有真实设备取证。本次不扩大范围；后续出现异常几何报告再单独取证与提案 |
| 封闭 WebView/纯图页实机对照未执行 | 测试机未构造出“公开树无变化、源矩形不变”的样本；该路径由 `TestScrollEffectKeepsSnapHintWhenUnknown` 与 MCP/探针 unknown 省略用例覆盖，实机仅观察到 `change=unchanged` 且 `hint` 被抑制的 Settings 局部刷新 |
| PowerShell 5.1 构建失败 | 首次以 Windows PowerShell 5.1 执行 `build-release.ps1` 在 native `Stored` 门禁失败；改用 `pwsh` 7.6.6 重建成功，与 0.49.0 发布记录一致。未修改构建脚本 |

---

## 附：本提案不改变的事项

- `raw swipe` 的规划、重验、派发与无 `effect` 契约；
- `Result.effect` 的 JSON 形状（只有 `state`）及三态枚举 `observed`/`not_observed`/`unknown`；
- `observation.quality` 的采集策略、定义与在 MCP 文本/工具描述面中的全量隐藏；
- `observation.tree_change` 自身的客观判据与 `unchanged`/`detail_only`/`matched_base` 枚举；
- `compact` 精简树裁剪策略、`tree v5` / `inspect v3` / `shell v2` / `result v4` 块头版本与编码语法；
- `act(scroll)` 的轨迹规划、安全区间、重验门禁、单次派发窗口、O/P 单向消费与 STOP 不等待边界；
- 日志白名单边界与隐私约束。
