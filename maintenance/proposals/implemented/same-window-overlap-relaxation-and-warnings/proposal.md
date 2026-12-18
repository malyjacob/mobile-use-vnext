# 提案：将同窗静态重叠门禁调整为四级梯队放行、坐标逃生舱与降级警告

状态：已实现（实机验收覆盖与未通过项见 §11.2）。
实现提交：`310dcc3eb52a17defd3a2bb03ce7dbf9c22c88a9`。
基线提交：`e158b5f0cf2466e4e3d03941b71773511c4c068c`（分支 `master`，`2026-12-18`）。
适用范围：`act` 的 `tap`、`long_press`、`text`（含 `submit_ref`）、`scroll`、`double_tap`、`pinch` 的静态规划、认领后重验、结果 `warnings` 线格式、MCP 文本渲染、主机探针解析器与对应契约文档（原始 `swipe` 与 `key` 行为不变）。
影响范围：`internal/engine`、`internal/protocol`、`internal/mcp`、`internal/client`（解码透传核对）、`internal/eventlog`（增白名单枚举/计数键）、`scripts/mcp-probe`（v4 结果解析与 parity 校验）、`release/versions.json` 及 `scripts/generate-version.ps1` 生成常量（含 `android-control/` 生成版本文件，不手改 Java 业务源码）、全部引用契约号/发行号的 `docs/`（共 11 份）与 `skills/mobile-use/SKILL.md`。
契约（`/api/*` 字段与 `contract_version`）：改变——`Result` 新增可选数组字段 `warnings`（仅已派发终态且触发降级放行时出现，含封闭 `code` 枚举与可选最多 3 项原观察 `refs`）；调整同窗静态 `422 no_safe_point` / `422 ambiguous_point` / `422 no_safe_trajectory` 拒绝边界与坐标认领后重验边界；`release/versions.json` 同步递增 `contract_version`（`57` → `58`）、`release_version`（`0.80.0` → `0.81.0`）、`android_version_code`（`84` → `85`）与 `source_commit`。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/engine/act_ref_evidence.go`、`internal/engine/act_touch_layers.go`、`internal/engine/tap_scope.go`、`internal/engine/act_layer_ref_paths.go`、`internal/engine/act_target_shared.go`、`internal/engine/act.go`、`internal/engine/act_recovery.go`、`internal/engine/act_rebind.go`、`internal/engine/text_submit.go`、`internal/engine/point.go`、`internal/engine/act_point_touch_layers.go`、`internal/engine/gesture.go`、`internal/engine/gesture_touch_layers.go`、`internal/engine/scroll.go`、`internal/engine/scroll_ref_plan.go`、`internal/engine/scroll_touch_layers.go`、`internal/engine/scroll_overlay.go`、`internal/protocol/responses.go`、`internal/protocol/decode_response.go`、`internal/mcp/result_text.go`、`scripts/mcp-probe/result_v4.go`）。共识备忘录见 [README.md](README.md)。

---

## 0. 摘要

本提案解决复杂 Android 应用（典型如短视频播放页、直播页、地图/看图页）中因同窗叠层导致的高频静态 `422 no_safe_point` / `422 ambiguous_point` / `422 no_safe_trajectory` 及重验 `409 target_changed` 假阳性。选定路线为：**保留跨窗/禁用/受保护/抽屉/内部子控件与外部真子集小控件作为永久禁区 $F_{\text{hard}}$**；对 `ref` 路径实行**四级梯队**（常规干净区 → 扣除完全包围者 $E$ 静默放行 → 扣除 $F_{\text{hard}}$ 后的最小局部重叠降级放行并挂 `warning` → 未找到可接受方案时硬拒）；对所有**坐标入口（`{x, y}`）**确立视觉逃生舱语义，同窗竞争不再硬拒 `422 ambiguous_point` 而改为放行并挂 `warning`，且普通坐标与坐标手势重验收敛为**窗口级硬边界重验**（坐标 `scroll` 保留选定容器身份与同级轨迹检查）；同时移除仅针对 `orderSibling` 的脆弱特例补丁 `tap_intent*.go`。本提案不手改 Android Java 控制 App 业务源码（仅由版本脚本生成常量），不降低跨窗口遮挡防护与 `text` 聚焦后真实编辑器绑定强度。

---

## 1. 问题

### 1.1 现象与代价

在短视频、直播、地图、信息流等真实 Android 应用中，页面常在**同一应用窗口**内叠加多层非祖孙关系的交互控件：例如全屏 `LongClickable` 手势层（倍速/弹窗）、全屏 `Clickable` 手势层（暂停/双击）与右侧独立分支的点赞、评论、收藏、作者头像按钮栏。当调用方 Agent 已获取 `full` 树与截图并明确选择点赞按钮时，出现双通道同时锁死：

1. **`tap(ref=点赞)` 返回 `422 no_safe_point`**：即便按钮清晰可见且可点，全屏手势层在 `drawingOrder` 上大于按钮分支（命中 `orderDrawing`）或层级不可比时，按钮可用区域被整块扣空。`long_press(ref)`、`bubble`（点点赞数字标签）、`text(ref)` 与 `scroll(ref)` 甚至完全没有同窗让位逻辑，更易触发 `422 no_safe_point` 或 `422 no_safe_trajectory`。
2. **退回坐标 `tap({x, y})` 返回 `422 ambiguous_point`**：全屏点击层与点赞按钮互不为祖孙且均具备 `clickable`，或者全屏长按/滚动层位于前景拦截器集合中，直接被判定为多竞争目标拒绝；`double_tap({x, y})` 与 `pinch({x, y})` 同样因中心命中非同链阻塞者返回 `422 ambiguous_point`。
3. **偶发通过后仍易触发重验 `409 target_changed`**：即便静态靠旧 `orderSibling` 补充规则放行，重验时要求原点上所有竞争者的祖先路径、矩形与相对方向逐一配对，或要求坐标最深命中集合与前景分支完成二分图一一匹配；短视频页的进度条、弹幕、动画微动即导致 `409 target_changed(scope_blocked|point_changed)`，白白消耗 `ready O` 并迫使多一轮 `observe` + `act` 往返。
4. **最终逃逸到 `shell`**：当 `ref` 与 `{x, y}` 两条合法 `act` 通道均被假阳性封死时，Agent 唯一出路只剩 `shell input tap`，导致引擎原本提供的会话状态、后观察、控制摘要与操作审计边界被架空。

### 1.2 证据链

按独立通路分别取证（均基于基线提交 `e158b5f0cf2466e4e3d03941b71773511c4c068c`）。已删除的基线文件可用 `git show e158b5f0cf2466e4e3d03941b71773511c4c068c:<路径>` 查阅，以下行号均为历史证据：

1. **通路 A：`ref` 外部掩码不区分动作，且旧补充规则覆盖极窄**
   - [internal/engine/act_touch_layers.go](../../../../internal/engine/act_touch_layers.go#L45-L47)：`rawTouchBlocker` 将 `Clickable || LongClickable || Scrollable || Editable || Checkable || Password` 统一视为阻塞者。
   - [internal/engine/act_ref_evidence.go](../../../../internal/engine/act_ref_evidence.go#L228-L318)：`refFacts` 构造外部掩码时不区分请求动作；任何前景同窗 `blocker` 均写入 `f.masks` 与 `f.provenMasks`（`orderUnknown` 节点仅在 `direct` 路径随 `f.masks` 生效；`scroll=true` 时第 297–317 行跳过部分包装壳与非前景滚动容器，后者转由 `scrollSpansWithFacts` 扣除），一旦覆盖整块目标即置 `f.denied = true`（`#L29-L31`、`#L323-L331`）。
   - [internal/engine/tap_scope.go](../../../../internal/engine/tap_scope.go#L2458-L2462) 与 `internal/engine/tap_intent_ref.go#L36-L43`（基线文件，现已删除）：同窗补充规则仅对 `direct == true` 的普通 `tap(ref)` 启用，`long_press(ref)`、`bubble`、`text(ref)`、`submit_ref` 均不进入。
   - `internal/engine/tap_intent.go#L149-L170`（基线文件，现已删除）：`intentWalk.collect` 仅在 `source == orderSibling` 时将阻塞者加入 `f.yielding`；一旦竞争者具非相等绘制顺序（`orderDrawing`）或路径不可比（`orderUnknown`），直接无法让位。
   - [internal/engine/act.go](../../../../internal/engine/act.go#L1842-L1909)：`resolveDirectTapScopeFrame` 对补充计划调用 `strict.recheckIntent` 经 `intentFrame.at`（`internal/engine/tap_intent.go#L219-L280`（基线文件，现已删除））严苛核对每个 `orderSibling` 竞争者的祖先结构、精确矩形与方向，且在 `#L1900-L1909`（以及 `bubble` / `coextensive_child` / `colocated` 的 `#L1295-L1298`、`#L1462-L1469`、`#L1638-L1666`）施加 `externalOwners == 0` 与 `scope.occlusionOK` 二次门禁。

2. **通路 B：坐标 `tap` / `long_press` / `text` 前景阻塞早于动作消歧，且重验绑定全量命中集**
   - [internal/engine/act_point_touch_layers.go](../../../../internal/engine/act_point_touch_layers.go#L109-L178)：`resolveForeground` 将所有 `rawTouchBlocker` 纳入 `interceptors` 与 `branches`；若全胜前景不支持请求动作（`#L164-L167`）或任一拦截者位于拟选目标上方（`#L169-L177`），即置 `f.blocked = true`。
   - [internal/engine/point.go](../../../../internal/engine/point.go#L140-L163)：`f.blocked == true` 时仅 `tap` 尝试 `w.pointFrame`；而 `internal/engine/tap_intent_point.go#L12-L46`（基线文件，现已删除） 的 `uniqueTapAt` 要求过滤前合格点击拥有者按同链归约后**恰有一个**，全屏点击层与按钮互不为祖孙时直接返回 `nil`，最终走 `point.go#L152-L162` 报 `422 ambiguous_point`。动作过滤 `filterMatchingPointOwners` 位于 `point.go#L221`，被提前截断。
   - [internal/engine/act.go](../../../../internal/engine/act.go#L1938-L2077)：`provePointTarget` 要求新旧帧有效最深命中集长度一致并完成有界二分图最大匹配，且对背景过滤过的坐标另执行 `proveForeground`（[internal/engine/act_point_touch_layers.go](../../../../internal/engine/act_point_touch_layers.go#L183-L233)）。

3. **通路 C：坐标手势 `double_tap` / `pinch` 中心与轨迹同窗零容忍**
   - [internal/engine/gesture_touch_layers.go](../../../../internal/engine/gesture_touch_layers.go#L120-L142)：`resolveGestureCenter` 检查窗口内全部 `rawTouchBlocker`，凡覆盖中心且不在拥有者祖先链内、又未被 `layers.above(owner, i)` 证明在后方者，直接返回 `422 ambiguous_point`；非中心障碍全部写入 `pinch` 障碍列表 `obstacles`。
   - [internal/engine/gesture.go](../../../../internal/engine/gesture.go#L601-L637)：`revalidateGestureTarget` 在重验时再次运行 `resolveGestureCenter`，要求原拥有者无平移唯一匹配且通过 `gestureHitsCompatible` 二分图全量匹配（[internal/engine/gesture_touch_layers.go](../../../../internal/engine/gesture_touch_layers.go#L209-L237)）。

4. **通路 D：`scroll`（`ref` 与坐标）同样受同窗全屏前景阻塞、双层滚动扣除与多容器二分图制约**
   - [internal/engine/act_ref_evidence.go](../../../../internal/engine/act_ref_evidence.go#L252-L318)、[internal/engine/scroll.go](../../../../internal/engine/scroll.go#L349-L455) 与 [internal/engine/scroll_ref_plan.go](../../../../internal/engine/scroll_ref_plan.go#L188-L200)：`refFacts` 对同窗前景 `blocker`（`#L289-L293`）整块加入 `f.masks`；此外 `scrollSpansWithFacts`（`scroll.go#L389-L431`）还会整树遍历并扣除所有非自身、非祖先、非 `coextensive` 后代且不在 `f.background` 的其他滚动容器（含外部全屏滚动层），导致 `planScrollRoute` 报 `422 no_safe_trajectory`。同时 `act_ref_evidence.go#L129-L188`、`#L252-L267` 实现了独立的 `panelAbove`（`DrawerLayout` 侧抽屉保护）。
   - [internal/engine/scroll_touch_layers.go](../../../../internal/engine/scroll_touch_layers.go#L38-L150) 与 [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L1313-L1439)（错误构造见 `#L1763-L1768`）：坐标 `scroll({x,y})` 在同窗多滚动容器无法排出唯一前景或筛选后不唯一时返回 `422 ambiguous_point`，重验时 `checkScrollSelection` 要求对全部竞争滚动容器执行跨帧兼容性排查。

5. **通路 E：`text` 聚焦后已有独立强运行时绑定，且 `Result` 具备类似附加事实通道范式**
   - [internal/engine/text_focus_binding.go](../../../../internal/engine/text_focus_binding.go#L35-L72) 与 [internal/engine/act_point_touch_layers.go](../../../../internal/engine/act_point_touch_layers.go#L237-L250)：聚焦后通过实时 `focused` 节点、`TextSource`、`WindowID` 与前台任务核验目标编辑器，未安全聚焦绝不写入。
   - [internal/protocol/responses.go](../../../../internal/protocol/responses.go#L1158-L1175)、[internal/engine/act_recovery.go](../../../../internal/engine/act_recovery.go#L52-L62)、[internal/engine/operations.go](../../../../internal/engine/operations.go#L642) 与 [internal/mcp/result_text.go](../../../../internal/mcp/result_text.go#L462-L469)：`Result.AutoRecovery` 已确立“常规省略、仅在触发兜底时持久化附带、重复 `P` 与 `status(P)` 一致、MCP 单行渲染”的标准模式。

### 1.3 为什么直觉会出错

1. **“按动作种类直接把非同动作节点排除出遮挡集合”行不通**：
   - 在短视频场景中，全屏点击层与点赞按钮同为 `Clickable`，单纯按动作过滤仍然无法解开双 `Clickable` 冲突；反之，在卡片内部嵌着一个局部小横滑条或小长按控件时，如果完全忽略异动作遮挡，会导致点击大卡片时直接按进局部小控件而误触。
2. **“继续给 `tap_intent*.go` 增加 `orderDrawing` 豁免或启发式规则”行不通**：
   - `tap_intent*.go` 本身已超过 540 行且包含祖先路径哈希表、三方循环图检测与重验历史回查，却仍被 `orderDrawing`、双 `Clickable`、`long_press`、`double_tap`、`pinch`、`scroll` 与动态叠层重验全面击穿；继续堆特例只会放大复杂度与维护风险。
3. **“把所有同窗遮挡一刀切无视、直接点目标中心”行不通**：
   - 当目标卡片内部或边缘存在局部悬浮小按钮（例如关闭 `×`、更多 `⋮`、相邻气泡）时，完全不做优先避让与真子集小控件排除会大幅增加真实误触。
4. **“用固定总重叠层数 == 2 放行”有边界盲区**：
   - 在“全屏长按层 + 全屏点击层 + 点赞按钮”三层叠加场景中，点赞按钮每一点的重叠层数天然为 3 而非 2；且若不先排除目标内部严格真子集小控件，可能错误选中重叠数更小但实际落在内部小按钮上的区域。

---

## 2. 目标与非目标

### 目标

1. **消除典型同窗叠层假阳性**：短视频类“多层全屏手势层（点击/长按/滚动）+ 独立分支按钮栏/滚动列表”场景中，`tap(ref)`、`long_press(ref)`、`bubble`、`text(ref)`、`submit_ref` 与 `scroll(ref)` 均能在第 2 级静默放行，不触发 `422 no_safe_point` / `no_safe_trajectory`，不刷屏 `warning`。
2. **局部半压遮挡可安全降级且有明确提示**：当 `ref` 目标扣除完全包围者 $E$ 后仍被同窗局部半压遮挡 $L_{\text{partial}}$ 覆盖完时，严格避开永久禁区 $F_{\text{hard}}$（含外部严格真子集小控件 $L_{\text{inner}}$），按层序与动作能力优先序选出最小局部重叠落点/轨迹放行，并通过精简 `warnings` 告知调用方原观察中命中静态计划落点/轨迹的少数节点（最多 3 项）。
3. **确立坐标入口为可靠逃生舱**：所有坐标动作（`tap`、`long_press`、`double_tap`、`pinch`、`text({x,y})`、`scroll({x,y})`）在同窗多节点/多容器竞争时不再硬拒 `422 ambiguous_point`，改为放行并附 `warning(code="ambiguous_point")`；普通坐标与坐标手势重验收敛为窗口级硬边界检查，减少同窗命中集变化引发的 `409 point_changed`；坐标 `scroll` 保留容器身份与同级轨迹检查。
4. **保留硬安全红线与突发弹窗拦截**：跨窗口更高/同层遮挡、禁用、受保护/密码框、目标自身内部交互子控件、外部真子集小控件、`scroll` 的 `DrawerLayout` 实体侧抽屉保护、`text` 聚焦后真实编辑器唯一绑定，以及 `ref` 重验拦截静态第 1 级突发同窗弹窗与第 2 级新增结构大遮挡的能力全部保留。
5. **代码瘦身**：完整移除 `tap_intent.go`、`tap_intent_ref.go`、`tap_intent_point.go` 及其配套单测和重验耦合分支。

### 非目标

1. 不手改 Android Java 控制 App（`android-control/`）的采集、窗口枚举或事件注入业务源码（仅由版本脚本生成常规版本常量文件）。
2. 不试图从静态 Accessibility 树反推 Android 运行时 `dispatchTouchEvent` / `onTouchEvent` 或像素透明度。
3. 不改变原始 `swipe(from, to)` 与 `key` 的准入、规划与重验语义。
4. 不改变 `outcome`（`executed` / `not_executed` / `uncertain` / `partial`）的事实定义与单向消费、STOP 不等待、日志白名单等硬约束。
5. 不引入新的客户端请求开关参数（如 `force=true`），不扩大请求 schema。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 维持现状** | 保持现行全量 `rawTouchBlocker` 硬拒 + 仅 `orderSibling` 生效的 `tap_intent*.go` | 零开发成本 | 短视频等复杂 App 中 `ref` 与坐标持续双杀，高频 `422` 与 `409`，逼迫 Agent 逃逸到 `shell` |
| **R2 仅放开坐标入口 / 新增显式 `force` 参数** | 保留 `ref` 严拒默认；只解绑坐标 `ambiguous_point` 或让 Agent 撞一次 422 后带 `force` 重试 | 请求协议膨胀或默认体验割裂；`tap_intent*.go` 屎山继续留存 | Agent 默认优先用 `ref` 时每次都要先白撞一轮 422 再切坐标/重试，白耗往返与 token |
| **R3 彻底放弃同窗避让** | 同窗内不做选点避让与局部过滤，直接点击目标几何中心或放行全部坐标 | 实现最简 | 按钮边缘有局部气泡或卡片内部叠着关闭/更多小按钮时直接点中中心小控件，真实误触率飙升 |
| **R4 四级梯队 + 坐标逃生舱 + 窗口级重验 + `warnings`（选定）** | 保留底层 `touchLayers` 层序用于优先避让；`ref` 走 4 级梯队（干净区 → 扣 $E$ 静默 → 避 $F_{\text{hard}}$ 最小局部重叠 + `warning` → 硬拒）；坐标同窗竞争降级（+ `warning`），普通坐标与手势做窗口级重验、坐标滚动保留容器重验；删除 `tap_intent*.go` | 需要同步更新 `internal/engine`、`protocol`、`mcp`、`docs/` 并递增 `contract_version` | 静态已存在的无独立 Window 同窗模态弹窗/叠页若底层旧按钮仍 `visible=true` 且被误选 `ref`，第 2 级无法靠几何区分；坐标逃生舱重验不拦截同窗内突发无新 Window 遮罩 |

**选择理由**：R4 在“大幅降低假阳性、阻止逃逸到 `shell`”与“守住跨窗/抽屉/内部小控件/密码框/`text` 聚焦等真实安全红线”之间取得最佳平衡；同时借由清理 `tap_intent*.go` 降低长期维护复杂度，且不增加任何请求端参数负担。R2 不选是因为它不能解决主通道 `ref` 的首轮假阳性；R3 不选是因为它放弃了极具价值的局部避让与真子集小控件保护。

---

## 4. 判据

本节全部定义与共识备忘录 [README.md](README.md) 保持逐项一致。

### 4.1 集合与永久禁区判据（`ref` 路径）

对 `ref` 目标节点 $T$，其可用矩形定义为：
$$R_T = \text{rawBounds}(T) \cap \text{publicBounds}(T) \cap \text{screen} \cap \text{windowTouchable}(T)$$
其中单矩形本窗可触区域裁剪沿用现有 `refFacts`（`act_ref_evidence.go#L45-L50`）。

**同窗谓词 `sameWindow(T, B)`**：要求 $T$ 与 $B$ 均满足 `HasWindowID && WindowID >= 0 && !Truncated && !EvidenceInvalid` 且 `T.WindowID == B.WindowID`。当 `WindowListKnown == false` 但 `T.WindowID != B.WindowID`，或处于 `isSyntheticDisplayRoot` 多窗树中任一侧缺有效 `WindowID` 时，`sameWindow(T, B)` 为假；此类跨窗/无法证同窗的外部阻塞者一律归入永久禁区 $F_{\text{hard}}$，绝不进入 $E$ 或 $L_{\text{partial}}$。

**非 `direct` 路径对 `orderUnknown` 的兼容边界**：直接 `ref` 路径沿用 `masks` 口径（对 `orderDrawing` / `orderSibling` / `orderUnknown` 均执行下列分类）；非 `direct` 路径（`bubble_ancestor`、`bubble_colocated`、`coextensive_child`）维持既有 `provenMasks` 兼容口径（`orderUnknown` 不阻塞非 `direct` 路径，避免回归无 `HasWindowID` 旧单测），仅对 `orderDrawing` 与 `orderSibling` 明确/推定在前的外部节点应用下列分类。

对任一通过前置剔除的外部阻塞者 $B$，其完整有效矩形定义为（**绝不先与 $R_T$ 取交集**）：
$$R_B = \text{publicBounds}(B) \cap \text{screen} \cap \text{windowTouchable}(T)$$
先过滤 $R_B \cap R_T = \emptyset$ 的无关节点（`scroll` 的 `panelAbove` 抽屉逆向守卫沿用原全屏检查），再对满足 $R_B \cap R_T \neq \emptyset$ 的节点执行严格互斥分类：

1. **前置剔除**：不进入外部阻塞集合的对象为：$T$ 自身、$T$ 的祖先、$T$ 的后代、非交互被动节点（`!isTouchInteractive(n) && !isScrollContainer(n) && !rawTouchBlocker(raw)`），以及经 `touchLayers.compare(T, B)` 证明 $T$ 在前方的节点（低层异窗与同窗背景 `soft`）。
2. **永久禁区 $F_{\text{hard}}$**（任一满足即不可让位、不可穿透）：
   - **异窗窗口遮挡与跨窗未知节点**：同屏同层或更高层其他窗口的可触区域（非矩形窗按外接框保守排除，`m.owner == nil`）、`scroll_overlay.go#L333` 注入的合成遮罩，以及 `!sameWindow(T, B)` 的外部阻塞者；
   - **禁用或受保护控件**：`raw.HasEnabled && !raw.Enabled`、`explicitlyDisabledPublic(n)`、`raw.Password` 或 `n.Protected != nil && *n.Protected`；
   - **目标自身内部交互边界**：`collectTapScope` 收集的 $T$ 后代中的交互子控件矩形；
   - **外部严格真子集小控件 $L_{\text{inner}}$**：满足 `sameWindow(T, B)` 且 $R_B \subsetneq R_T$（即 $R_B \subseteq R_T$ 且 $R_B \neq R_T$）的外部阻塞者；
   - **`scroll(ref)` 专属永久禁区**：由 `panelAbove` 明确判定的 `DrawerLayout` 实体侧抽屉/遮罩面板（保留现有 `act_ref_evidence.go#L129-L188`、`#L252-L267` 判据），以及同窗内**不满足 $R_T \subseteq R_B$** 的其他独立可滚动容器和目标内部非同视口嵌套子滚动容器（保留现有 `coextensive` 同视口后代豁免 `scroll.go#L354-L377`）。
3. **完全包围者 $E$**：
   - 不属于 $F_{\text{hard}}$、满足 `sameWindow(T, B)` 的外部阻塞者 $B$，且满足 $R_T \subseteq R_B$（含严格更大与等大，不限对方的 `Clickable`/`LongClickable`/`Scrollable` 能力；在 `scroll(ref)` 中亦包含完整包围目标滚动容器 $T$ 的外部同窗非祖孙全屏滚动容器）。
   - **`bubble`、`colocated`、`coextensive_child` 与 `text` 绑定基准特例**：
     - 对 `bubble_ancestor`（子标签 $C$ 冒泡到父控件 $A$），判定 $B \in E$ 的基准矩形为**父控件可用区 $R_A$**（即要求 $R_A \subseteq R_B$），绝不以子标签局部裁剪区 $R_C \cap R_A$ 替代 $R_A$；`bubble_ancestor` 失败转 `bubble_colocated` 时，`coveredAnchor` 守卫（`tap_scope.go#L2590-L2602`）同样豁免已归入 $E$ 的包围层；
     - 对 `bubble_colocated`（`buildColocatedPlan` 与 `revalidateColocatedTapFrame`），以共位目标控件矩形 $R_B^{\text{coloc}}$ 为基准适用 L1 → L2，不进 L3；
     - 对 `planCoextensiveTapChild` 委托子容器 $C$，同样适用 L1 → L2（允许扣除同时完整包围 $C$ 与父目标 $T$ 的同窗包围者 $E$），不进 L3；
     - 对 `resolveEditableTextTarget`（`tap_scope.go#L2928-L3013`）中的定向绑定输入框聚焦尝试，接入同一 L1 → L2 → L3 规划器而非裸调 `chooseTapPlan`，兑现“直接/绑定编辑器均适用 L3”。
4. **局部半压遮挡 $L_{\text{partial}}$**：
   - 不属于 $F_{\text{hard}}$ 且不属于 $E$、满足 `sameWindow(T, B)` 的外部阻塞者 $B$（即 $R_B \cap R_T \neq \emptyset$，且既不满足 $R_T \subseteq R_B$ 也不满足 $R_B \subsetneq R_T$）。每个 $B \in L_{\text{partial}}$ 保留其层序来源 `source`（`orderDrawing` / `orderSibling` / `orderUnknown`）及是否匹配请求动作的布尔标记 `sameAction`（`tap` 看 `Clickable` 或公开含 `tap`；`long_press` 看 `LongClickable` 或公开含 `long_press`；`text`/`submit_ref` 同 `tap`；`scroll` 看 `Scrollable`）。
5. **豁免层被动后代透传规则**：
   - 在 `wholeHits`、`f.passive(hit)` 与 `tier4Proven`（`act_layer_ref_paths.go#L98-L126`、`act_ref_evidence.go#L333-L358`、`act_target_shared.go#L253-L273`）中，若一个外部被动无交互子节点 $P$ 沿父链走到与 $T$ 的最近公共祖先分叉点 `l` 期间，经过的全部交互祖先节点均属于本轮豁免集合（L1 为 `soft`；L2 为 `soft ∪ E`；L3 为 `soft ∪ E ∪ matched(L_partial)`）且不经过任何非豁免交互节点，则透传忽略 $P$；若沿途经过任一非豁免交互节点（如 $L_{\text{inner}}$ 或未获豁免的 $L_{\text{partial}}$），绝不忽略 $P$。此规则防止全屏手势容器内的渐变/占位被动子节点击穿 `bubble` L2 与 Tier 4/5 重验。

### 4.2 四级梯队与适用范围判据

| 级别 | 允许穿过的外部集合 | 必须避开的集合 | 适用入口 | 是否输出 `warning` |
| --- | --- | --- | --- | --- |
| **L1（常规干净区）** | 无（优先先试避开 `soft`，再允许穿过 `soft`） | $F_{\text{hard}} \cup E \cup L_{\text{partial}}$ | 全部 `ref` 入口 | 否 |
| **L2（扣除 $E$）** | $E$（及 `soft`） | $F_{\text{hard}} \cup L_{\text{partial}}$ | 全部 `ref` 入口（含 `tap`、`long_press`、`bubble`、`text(ref)`、`submit_ref`、`scroll(ref)`） | **否（静默放行）** |
| **L3（最小局部重叠）** | $E$ + 所选落点/轨迹实际命中的 $L_{\text{partial}}$（及 `soft`） | 全部 $F_{\text{hard}}$（含 $L_{\text{inner}}$） | 直接 `tap(ref)`、`long_press(ref)`、`text(ref)` 直接/绑定编辑器、`submit_ref`、`scroll(ref)`（**`bubble` / 共位不进 L3**） | **是**（`overlapped_point` / `overlapped_trajectory`） |
| **L4（硬拒绝）** | — | $F_{\text{hard}}$ 扣空、物理行程不足，或有界候选搜索未找到通过归属与几何检查的落点/轨迹 | 全部 `ref` 入口 | 不适用（返回 `422`） |

L4 表示按上述策略未找到可接受方案，不总是数学意义上的无解证明；固定采样退化与候选归属校验均可能留下未搜索到的可行点。L2 继续静默放行：无 warning 只表示未触发约定的警告条件，不证明目标一定收到触摸。`warnings` 是规划降级提示，不是完整风险清单，也不替代后观察对业务效果的核对。

**第 3 级字典序优选判据**（在严格扣除全部 $F_{\text{hard}}$ 后的有效区域中）：
- **点类动作（`tap` / `long_press` / `text` / `submit_ref`）**：
  在有界 2D 离散网格上使用 4 张 2D 差分前缀和数组（`hard` / `drawing` / `sameAction` / `total`，时间复杂度 $O(W\cdot H + N)$，边线去重上限沿用 `tapResidualMaxCoords = 128`，每 64 步检查 `stopped()`；边线超限时退化为固定候选点集：目标中心、非阻塞载体中心、横纵中心线等分内点 `1/6..5/6` 共 10 点与 3×3 网格点）。先剔除 `hard > 0` 的全部单元；对剩余单元找出全局最小的 $(c_{\text{drawing}}, c_{\text{sameAction}}, c_{\text{total}})$ 三元组，并在达到该最优三元组的单元集合上用最大矩形直方图合并相邻最优单元（**优先取短边 ≥ `16px` 的最大自由块，若无满足 `16px` 的块则退化到短边 ≥ `1px` 的合法块**，不丢弃窄带），按元组最小化选取最优矩形块中心点：
  $$(c_{\text{drawing}},\; c_{\text{sameAction}},\; c_{\text{total}},\; -\text{area},\; d_{\text{center}})$$
  其中：
  - $c_{\text{drawing}}$：覆盖该单元且 `source == orderDrawing` 的 $L_{\text{partial}}$ 节点数；
  - $c_{\text{sameAction}}$：覆盖该单元且具备请求动作能力的 $L_{\text{partial}}$ 节点数；
  - $c_{\text{total}}$：覆盖该单元的 $L_{\text{partial}}$ 总数；
  - $\text{area}$：合并后最优矩形块的整数面积，越大越优（固定点退化模式下视为相等）；
  - $d_{\text{center}}$：候选点到 $R_T$ 中心的整数欧氏距离平方 `(x-cx)*(x-cx) + (y-cy)*(y-cy)`，越近越优（并按 `(y, x)` 字典序打破平局以保 100% 确定性）。
  - **子树归属与载体绑定要求**：所选落点须通过 `provesSubtreeTapPoint` 或 `provesSubtreeTapPointPassive`（复用本轮豁免集合与被动后代透传规则），并按常规路径提取并记录 `carrierRef` / `carrierRaw`，确保认领后 `revalidatedPointOwner` 与静态计划口径一致；若最优候选中心未通过子树归属验证，按上述排序顺序检查后续候选块，全部失败转 L4。
- **滚动动作（`scroll(ref)`）**：
  在固定候选轴线（基础 3 轴线 + 直接 ref 至多 8 条补线）及标准比例行程/最小行程上，先扣除全部 $F_{\text{hard}}$（异窗、抽屉面板、合成遮罩、禁用/受保护、非完全包围独立滚动容器与目标内部非同视口子滚动容器；L2/L3 轮次下 `scrollSpansWithFacts` 同步豁免归入 $E$ 的外部完全包围滚动容器）得到可容纳行程的闭线段集合；若为空则转 L4 返回 `422 no_safe_trajectory`；否则对候选闭线段按与线段相交的 $L_{\text{partial}}$ 节点元组最小化优选：
  $$(c_{\text{drawing}},\; c_{\text{sameAction}},\; c_{\text{total}},\; -\text{travel},\; d_{\text{centerAxis}})$$

`orderDrawing` 沿用 `touchLayers.compare` 在最近公共祖先分叉处比较同父兄弟的口径，不直接比较任意叶节点的绘制序号；优先序是避让启发式，不是实际触摸接收者的证明。

### 4.3 坐标逃生舱判据

1. **硬边界（按既有两类坐标入口分别界定，尊重普通坐标允许点击 IME/系统弹窗的既有语义，避免破坏旧单测与契约兼容）**：
   - **全坐标共通**：屏外坐标 → `422 invalid_coordinates`；原始拓扑损坏或窗口列表溢出（`>64`）/损坏/ID 重复（`WindowListOverflow || WindowListMalformed`）→ `503 hierarchy_unavailable`。窗口覆盖矩形统一按 `w.Touchable` 非空优先、空时回退 `w.Bounds` 计算。
   - **手势坐标（`double_tap({x,y})` / `pinch({x,y})`）**：维持现行完整硬门禁——`DisplayEvidence` 前后双读数（缺失 `503 display_unavailable`，冲突或与 `O.screen` 不符 `409 stale_screen`）、`input_generation`（缺失 `503 device_unavailable`）、前台包可证（`409 foreground_unknown`）、完整窗口列表与 `selectGestureWindow`（同层多窗竞争 `422 ambiguous_point(competing_targets)`，无候选或唯一最高窗非前台应用单矩形窗口 `422 invalid_target(no_geometry)`）。
   - **普通坐标（`tap({x,y})` / `long_press({x,y})` / `text({x,y})`）与 `scroll({x,y})`**：维持既有 `inScreen` + `O.screen` + 前台状态校验；当 `WindowListKnown == true` 时拦截**同层最高窗多窗竞争**（`422 ambiguous_point(competing_targets)`），**不强行拒绝非前台应用最高窗**（允许坐标点击软键盘 IME 或系统对话框，同时记录最高窗 `ID` 供重验守卫）；当 `WindowListKnown == false`（如旧无窗口列表夹具）时不新增强制窗口门禁，保持既有放行兼容。
2. **同窗竞争降级放行（取代原同窗 `422 ambiguous_point`）**：
   - **`tap({x,y})` / `long_press({x,y})` / `text({x,y})` / `double_tap({x,y})`**：通过上述硬边界后，检查同窗内覆盖 `(x, y)` 且非已知背景的独立最内层交互分支拥有者集合 $U$；若存在同窗竞争（`|U| >= 2`，或存在前景阻塞导致原常规消歧失败），**不再拒绝**，直接放行该坐标并记录 `warning(code="ambiguous_point", refs=top3(U))`。对 `double_tap`/`pinch` 这类直接操作原始帧的路径，通过 `obs.Projection` 反查原始节点对应的公开 `Ref`，无公开 `Ref` 的原始节点跳过；全部无公开 `Ref` 时省略 `warning.refs` 仅保留 `code`。
   - **`pinch({x,y})`**：中心点按同上规则处理（存在同窗竞争时放行并记 `warning(code="ambiguous_point", refs=...)`）；可用范围取 `screen ∩ window.Touchable`（不再被偶然命中的小节点裁死）；两指闭线段强制避开同层/更高层异窗窗口且须落在可用范围内（两轴物理均放不下返回 `422 no_safe_trajectory(insufficient_travel)`，两轴均被异窗窗口挡死返回 `422 no_safe_trajectory(trajectory_blocked)`）；同窗节点则先尝试无阻塞轴，再尝试扣除**完整包围该候选轴中心与两指闭线段外接框**的同窗层 $E_{\text{axis}}$（避免带顶栏/底栏的看图或地图画布因未铺满整窗而误挂 warning），若两轴仍与同窗局部节点相交则降级选轴放行并记 `warning(code="overlapped_trajectory", refs=...)`（水平轴优先，同档不降级；若中心存在唯一前景拥有者 `owner`，以 `layers.compare(owner, B)` 优先避开 `orderDrawing` 前景再按相交总数最少选轴；无唯一拥有者时直接按两指线段相交同窗局部阻塞者总数最少选轴）。
   - **`scroll({x,y})`**：收集覆盖 `(x, y)` 的有效滚动容器集合并归约至最内层集合 $I$；若无任何容器，维持 `422 invalid_target(reason=no_scroll_container)`；若**全部**命中容器均轴向不兼容，维持 `422 unsupported_node_action(reason=axis_mismatch)`；若 `touchLayers.front` 胜出的前景容器轴向兼容且无反证（或仅唯一同轴可执行容器且无前景反证），保持既有**无 warning 静默放行**；若 `front` 胜出容器轴向不兼容（如短视频横滑 `ViewPager` 盖在竖滑 `Feed` 上方）但最内层命中集合中存在轴向兼容候选，或存在无法唯一消歧的多同窗同轴竞争容器，则对轴向兼容候选按确定序（① 裁剪面积最小；② 中心距 `(x, y)` 最近；③ 公开树遍历靠后）依次尝试，取首个通过 `scroll` 四级梯队的容器放行并记 `warning(code="ambiguous_point", refs=competingTop3)`（全部候选均落 L4 时报 `422 no_safe_trajectory`；若轨迹本身也走 L3，允许同时附第二条 `overlapped_trajectory` 警告，总 `warnings` 最多 2 条、按 `code` 去重）。

### 4.4 认领后重验判据

1. **`ref` 路径重验（`tap` / `long_press` / `text(ref)` / `submit_ref` / `scroll(ref)`）**：
   - 目标自身身份（Tier 1–5 匹配）、能力、前台包与显示几何校验不变；
   - 定义统一的**跨帧轻量结构签名**：
     $$\text{sig}(B) = (\text{WindowID},\; \text{ClassName},\; \text{ResourceSet},\; \text{ResourceID},\; \text{Clickable},\; \text{LongClickable},\; \text{Editable},\; \text{Scrollable})$$
      （刻意不纳入 `Text`、`Description` 与 `Bounds`，避免短视频进度条、字幕或动效微调引发重验误杀）。签名只用于限制豁免集合的结构增长，不证明节点身份或弹窗语义；旧层消失、新层以相同签名和数量替换时可能无法区分，不承诺识别所有同窗弹窗。
   - **禁止重验自动升级梯队**：
     - 静态 L1 计划：重验仅允许走 L1（原落点/原轨迹先验，受阻时在 L1 内重选），新帧出现任意同窗遮挡扣空即报 `409 target_changed(scope_blocked|trajectory_blocked)`；
      - 静态 L2 计划：重验允许维持 L2（扣除新帧 $E_{\text{fresh}}$ 后避开 $F_{\text{hard}} \cup L_{\text{partial}}$），不得升至 L3；同时核对 `sigMultiset(E_fresh) ⊆ sigMultiset(E_old)`（若新帧存在任一签名出现次数严格大于原帧，按新增包围层证据报 `409 target_changed`，不将该结构变化断言为已识别模态弹窗）；
      - 静态 L3 计划：重验允许维持 L3（严守 $F_{\text{hard}}$，不得穿透新出现的异窗、禁用/受保护或 $L_{\text{inner}}$），**同时核对 `sigMultiset(E_fresh) ⊆ sigMultiset(E_old)`**。原落点/原轨迹优先尝试，必要时在 L3 内重选；**无论复用原落点/原轨迹还是重选，候选实际命中的 `orderDrawing` 或 `sameAction` 局部遮挡者签名多重集，均须被原帧原落点/原轨迹按相同条件筛选得到的签名多重集覆盖**。检查失败的候选不得派发；同级搜索仍无通过候选时返回 `409 target_changed(scope_blocked|trajectory_blocked)`（`scroll` L2/L3 原轨迹 `supportsPrior` 失败后亦在限级 `planScrollRoute` 内重规划）。**重验通过后始终保留静态规划在原观察 `O` 上生成的 `warnings`，绝不引入 `Preview(fresh)` 未发布预览树的 `ref`**。
   - **全路径二次门禁对齐**：[internal/engine/act.go](../../../../internal/engine/act.go#L1900-L1909)（直接目标）以及 `revalidateBubbleTapFrame`（`#L1295-L1298`）、`revalidateCoextensiveChildFrame`（`#L1462-L1469`）、`revalidateColocatedTapFrame`（`#L1638-L1666`）和 [internal/engine/tap_scope.go](../../../../internal/engine/tap_scope.go#L1019) 等处的 `externalOwners`、`wholeHits` 与 `occlusionOK`（Tier 4/5）统一复用本轮允许穿过的豁免集合（含 §4.1 第 5 条豁免层被动后代透传规则），消除自相矛盾。
   - **重锚守卫更新**：删除 `tap_intent*.go` 后，[internal/engine/act_recovery.go](../../../../internal/engine/act_recovery.go#L81) 的 `canRebindActTarget` 将 `tap.intent != nil` 替换为 `tap.relaxLevel != relaxLevelL1`，确保既有 `text_rebind` / `container_rebind` 仅适用于静态 L1 非降级计划，不与 L2/L3 的签名和 `warnings` 错配。
2. **坐标路径重验（方案 1：普通坐标与手势检查窗口硬边界，滚动保留容器重验）**：
    - **`tap({x,y})` / `long_press({x,y})` / `text({x,y})`**：重验读取新帧后，核对① 显示几何一致（`stale_screen` / `display_unavailable`）；② 前台包与任务未变化（`foreground_changed` / `foreground_unknown`）；③ 若新帧 `WindowListOverflow || WindowListMalformed` 返回 `503 hierarchy_unavailable`；④ **原帧 `WindowListKnown == true` 时，新帧必须仍为已知，否则返回 `503 hierarchy_unavailable`、零派发**；双侧均已知时，确认点位上唯一最高窗口与原最高窗口 `ID` 一致且无同层跨窗竞争，不满足则报 `409 target_changed(point_changed)`。只有原帧本就未知时保留兼容路径：新帧也未知则按显示与前台一致性校验；新帧已知则另执行 §4.3 普通坐标窗口检查（重验时同层最高窗竞争映射为 `409 target_changed(point_changed)`），但不能据此声称已证明窗口跨帧未变。**不再对同窗节点执行最深命中集合二分图匹配或前景分支全量配对**。
   - **`text({x,y})` 聚焦后守卫显式加固**：因坐标重验不再填充 `point.freshEditor`，须加固 `focusTextPoint` / `focusTextWithPointGuard` / `bindFocusedTextAtPoint`（`act.go#L2254-L2263, L2424-L2457, L2742-L2789`）：将重验确认的 `windowID`（已知时）传入聚焦流程，即使 `editor == nil` 亦强制校验 `DisplayID`、`WindowID`（已知时）、`sameTextTaskContext`（非空任务一致）、`freshTextTargetSafe` 与全树 `conflictingTextFocus`（不限于 `TextSource != ""`），确保坐标点上真实聚焦到唯一合法编辑器且无冲突焦点才写入，否则零写入安全退出。
   - **`double_tap({x,y})` / `pinch({x,y})`**：保留显示前后双读数一致性、前台包/任务/Android 用户与 UID 校验、唯一最高窗口 ID/类型/包/矩形一致性；`pinch` 保留原轴/原档位物理范围与异窗窗口无遮挡复检；**移除 `resolveGestureCenter` 的中心节点唯一匹配与 `gestureHitsCompatible` 二分图匹配**。
   - **`scroll({x,y})`**：选中容器后与 `scroll(ref)` 共用同一容器重验与同级轨迹重验，移除 `checkScrollSelection` 的多滚动容器二分图配对。

### 4.5 `warnings` 契约判据

- 字段位置：`Result.warnings`（JSON 位于 `auto_recovery` 之后、`target_reference` 之前，可选数组；无警告时省略，不序列化为 `[]` 或 `null`；同步更新 `internal/protocol/responses.go#L1169` 字段顺序注释）。
- 严格结构与解码校验：
  - `warnings` 出现时长度必为 `1..2`，且元素 `code` 互不重复（拒绝空数组、`>2`、重复 `code`、未知字段、重复键与显式 `null`）；
  - 每个元素为 `{"code": "<enum>", "refs": ["n..."]}`：`code` 必填，封闭三值 `ambiguous_point` | `overlapped_point` | `overlapped_trajectory`；`refs` 可选，出现时长度必为 `1..3` 且元素唯一并匹配 `^n[1-9][0-9]*$`（拒绝空数组、`>3`、重复项、非法格式与显式 `null`）；
  - `refs` **明确归属本次 `act` 所引用的原观察 `O`**（不是响应中附带的新观察 `O_next`）；按“精准收窄规则”仅包含在原观察上命中静态计划选定落点/轨迹或形成竞争的前 3 项（`orderDrawing` 前景优先、同动作优先、公开遍历序打破平局）。
- 生命周期、防泄漏与复合 `text` 规则：
   - **严格门控输出时机**：对外仅在 `op.State == OperationFinished && (op.Outcome == Executed || Uncertain || Partial)` 时输出 `Result.Warnings`。运行中 `status(P)`（`OperationRunning`）只省略响应字段，**不得清空已经按物理派发累计的 `op.Warnings`，查询不改变操作事实**；全部静态拒绝不生成操作级 warning，`OutcomeNotExecuted` 终态提交时清空 `op.Warnings`，相应响应均省略；
   - **首次响应与终态投影**：现有 `act.go#L342-L354`、`operations.go#L661-L678` 等路径先调用 `newResult(op)`、后调用 `finishOperation`，不能仅给 `newResult` 增加 Finished 门控。首次响应必须在终态提交后，从同一已提交操作终态快照填充 `Result.Warnings`；覆盖正常完成与 `uncertain` / `partial` / 错误收口各路径。运行中查询由 `operationViewLocked` 只读省略字段；首次终态响应、重复 `P` 与终态 `status(P)` 均复用相同门控与副本投影规则；
  - **按真实物理派发写入**：普通动作在物理派发确认非 `DispatchNotDispatched`（或终态锁定）后记录 `op.Warnings`；`text(ref)` 推迟到 `focusTextRef` 实际发起聚焦点击且非 `DispatchNotDispatched` 时写入（命中已聚焦免点快路径时不写入）；`submit_ref` 推迟到 `dispatchSubmitTapPrimitive` 确认非 `DispatchNotDispatched` 时再合并入 `op.Warnings`（若聚焦与提交同为 `overlapped_point`，按原观察 `refs` 顺序合并去重并截断前 3 项；若提交返回 `DispatchNotDispatched` 进入 `OutcomePartial`，不合并提交 `warning`）；
   - 随操作终态持久保存在 `operationState` 中，首次终态响应、重复 `P` 与终态 `status(P)` 读到一致副本；中途是否查询过运行中状态不影响终态 warning。
- MCP 文本投影与探针同步：紧随 `auto_recovery` 之后，每条占一行：`warning code=<code>`（无 `refs`）或 `warning code=<code> refs=n1,n2`（有 `refs`）；若遇非法/未知结构则沿用现有 `renderAutoRecoveryV4` 惯例，整字段退回 `json v1 path="/warnings" value=...`，不做半渲染。主机探针 `scripts/mcp-probe/` 同步扩展 `result v4` 严格解析与 both-mode parity 校验。

---

## 5. 算法

### 5.1 `ref` 四级梯队选点伪代码

```text
func planRefTap(view, target, action, allowL3, stopped):
    facts := refFacts(view, target, scroll=false)
    if facts == nil || facts.base.Empty():
        return reject(no_geometry or hierarchy_error)

    // 1. 分类外部阻塞者（已排除自身/祖先/后代/被动节点/背景 soft）
    hardMasks, E, L_partial := classifyMasks(facts, target, action)
    // hardMasks = 内部子交互边界 ∪ 异窗窗口 ∪ 禁用/受保护 ∪ L_inner(R_B ⊂neq R_T)
    // E         = 非 hardMasks 同窗阻塞者且 R_T ⊆ R_B
    // L_partial = 其余同窗局部半压阻塞者（记录 orderDrawing、sameAction）

    // 2. L1：常规干净区（避开 hardMasks ∪ E ∪ L_partial，第一轮并避开 soft）
    if plan, ok := searchCleanPoint(scopeWith(hardMasks ∪ E ∪ L_partial, soft), stopped):
        return plan{relaxLevel: L1, warnings: nil}

    // 若常规允许 coextensive_child 委托且未进入 L2，维持既有委托优先级？
    // 顺序约定：先试 L2（保留直接操作原目标本身），L2 失败再试 coextensive_child 委托，
    // 若仍失败且 allowL3 再进入 L3（确保直接目标被全屏层包住时不误委托给无关子容器）。

    // 3. L2：扣除完全包围者 E（静默放行，无 warning）
    if len(E) > 0:
        if plan, ok := searchCleanPoint(scopeWith(hardMasks ∪ L_partial, soft ∪ E), stopped):
            return plan{relaxLevel: L2, enclosingSigs: sigMultiset(E), warnings: nil}

    if allowDelegate:
        if childPlan, ok := planCoextensiveTapChild(...):
            return childPlan

    // 4. L3：避开全部 hardMasks，用 4 张 2D 差分前缀和数组按最小局部重叠选点（放行 + warning）
    if allowL3 && len(L_partial) > 0:
        if !coveredCompletely(facts.base, hardMasks):
            // 网格边线 <= 128 用 2D 差分前缀和 + 最优三元组直方图合并（优先 >=16px，无则退化 >=1px）
            // 边线 > 128 退化为固定采样点（中心、载体中心、横纵 1/6..5/6 内点、3×3 网格）
            ranked := rankMinOverlapCandidates(facts.base, hardMasks, L_partial, maxCoords=128, stopped)
            // 按 (c_drawing, c_sameAction, c_total, -area, d_center, y, x) 顺序校验子树归属并绑定 carrier
            for best in ranked:
                if carrier, ok := proveSubtreeAndCarrier(scopeL3(best), best.x, best.y):
                    hitRefs := top3RefsAtPoint(L_partial, best.x, best.y)
                    return plan{
                        x: best.x, y: best.y,
                        carrierRef: carrier.Ref, carrierRaw: carrier.Raw,
                        relaxLevel: L3,
                        enclosingSigs: sigMultiset(E),
                        allowedPartialSigsAtPoint: sigMultiset(filterOrderDrawingOrSameAction(L_partial, best.x, best.y)),
                        warnings: [{code: "overlapped_point", refs: hitRefs}],
                    }

    // 5. L4：有界搜索未找到可接受落点，硬拒绝（返回 422 no_safe_point 及诊断）
    return reject(422, no_safe_point)
```

**`scroll(ref)` 联动补充**：
`planScrollRoute` 复用同一 `classifyMasks` 结果：L1 保持现行双层扣除（`f.masks` + `scrollSpansWithFacts`）；L2 将属于 $E$ 的外部完全包围节点（含完整包围目标滚动容器 $T$ 的外部同窗非祖孙全屏滚动容器）同时从 `f.masks` 与 `scrollSpansWithFacts` 的外部滚动容器集合中豁免，但严格保留 `panelAbove` 抽屉面板、非完全包围独立滚动容器与目标内部非同视口嵌套子滚动容器在 $F_{\text{hard}}$ 中；L3 仅对 $F_{\text{hard}}$ 执行硬扣除后，在候选闭线段集合上按 $(c_{\text{drawing}}, c_{\text{sameAction}}, c_{\text{total}}, -\text{travel}, d_{\text{centerAxis}})$ 最小化择优并附 `warning(code="overlapped_trajectory", refs=top3OnSegment)`。

### 5.2 坐标入口静态与重验时间轴

```text
Caller           Engine (static, no claim)         Engine (claimed, revalidate)        Device
  |-- act({x,y}) -->|                                    |                                |
  |                 |-- check screen/display/fg/window ->|                                |
  |                 |   (cross-window fail => 422, O ready)                               |
  |                 |-- inspect same-window U / I        |                                |
  |                 |   (competing => attach warning)    |                                |
  |                 |-- acquireWork & claim O ---------->|                                |
  |                 |                                    |-- capture fresh frame -------->|
  |                 |                                    |<-- fresh display/fg/windows ---|
  |                 |                                    |-- check display/fg/topWindow   |
  |                 |                                    |   (changed => 409, zero-disp)  |
  |                 |                                    |-- commitActDispatch ------------>|
  |                 |                                    |-- dispatch input ------------->|
  |                 |                                    |<-- receipt (executed/uncertain)|
  |                 |                                    |-- attach op.Warnings on finish |
  |<-- Result (outcome + warnings + post O) -------------|                                |
```

### 5.3 撤销、失败、超时与预算耗尽行为

1. **STOP / 撤权 / `ctx` 取消**：
   - 静态规划与重验的每个节点遍历、网格构建与线段搜索循环每 64 步检查 `stopped()`（延续现有 `i%64 == 0` 约定）。
   - 一旦触发撤销或取消，**永远返回 `stoppedActRevalidation()`**（对应 `control_revoked` / `session_ended` / `cancelled`），不返回 `422` 也不返回 `409 target_changed`，更不执行任何派发。
2. **网格边线超限（`> 128`）**：
   - L3 2D 网格去重边线数超过 `tapResidualMaxCoords = 128` 时，不 OOM 也不报错退出，立即确定性退化为固定候选点集（目标中心、非阻塞载体中心、横纵中心线等分内点 `1/6..5/6` 共 10 点与 3×3 网格点）运行同一评分函数；若全部固定点均命中 $F_{\text{hard}}$ 或未通过子树归属则转 L4 返回 `422 no_safe_point`。
3. **证据损坏或预算耗尽**：
   - 原始拓扑损坏、窗口列表溢出（`>64`）/重复/损坏、Tier 匹配预算耗尽时，**永远返回 `503 hierarchy_unavailable`**，绝不伪装成 `warning` 放行。
4. **瞬态重试**：
   - 认领后重验若命中 `409 target_changed`（如突发同窗弹窗或窗口切换），维持既有最多 2 帧、`150ms` 可中断等待重试逻辑；第 2 帧通过时 `auto_recovery` 与 `warnings` 可共存并按各自语义独立表达。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/engine/tap_intent.go`、`tap_intent_ref.go`、`tap_intent_point.go`（及专属旧单测） | **删除**旧的 `orderSibling` 同窗补充特例代码与耦合字段 |
| `internal/engine/act_ref_evidence.go` | 为每条外部掩码记录 `touchOrderSource`、是否禁用/受保护、是否抽屉保护与完整裁剪矩形，支持直接切分 $F_{\text{hard}}$、$E$、$L_{\text{partial}}$ 及轻量结构签名多重集 |
| `internal/engine/act_layer_ref_paths.go`、`internal/engine/act_target_shared.go`、`internal/engine/tap_scope.go` | 实现 L1 → L2 → L3 → L4 选点与 4 张 2D 差分前缀和最小局部重叠评分器（含子树归属与 `carrier` 绑定）；`bubble` / `colocated` / `coextensive_child` 接入 L2；`resolveEditableTextTarget` 接入 L1–L3；`wholeHits` / `passive` / `externalOwners` / `tier4Proven` 实现同级豁免与被动后代透传 |
| `internal/engine/act.go`、`internal/engine/act_recovery.go`、`internal/engine/act_rebind.go`、`internal/engine/text_submit.go`、`internal/engine/engine.go`、`internal/engine/operations.go` | 重验执行“禁升级 + L2/L3 轻量结构签名检查（均含 `E_fresh ⊆ E_old`）”；`canRebindActTarget` 改为 `tap.relaxLevel != relaxLevelL1`；坐标 `provePointTarget` 切换为窗口级硬边界重验（保留 `swipe` 及 `settle_gesture.go` 现行路径）；加固 `focusTextPoint` / `focusTextWithPointGuard` / `bindFocusedTextAtPoint` 在 `editor == nil` 时仍强制核验 `DisplayID`/`WindowID`/`sameTextTaskContext`/`conflictingTextFocus`；按真实非 `NotDispatched` 物理派发写入/合并 `op.Warnings`，`newResult`/`operationViewLocked` 强制门控仅终态 `Executed`/`Uncertain`/`Partial` 输出、`NotExecuted` 终态清空省略；running 查询不清内部累计值，首次响应在终态提交后补齐同一快照 |
| `internal/engine/point.go`、`internal/engine/act_point_touch_layers.go` | 坐标 `tap` / `long_press` / `text` 同窗竞争不再返回 `422 ambiguous_point`，改为记录 `warning(ambiguous_point, refs)` 并放行；`WindowListOverflow || WindowListMalformed` 显式返 `503 hierarchy_unavailable`，`WindowListKnown` 时保留同层跨窗竞争硬拒绝（允许点 IME/系统对话框并记最高窗 ID 供重验） |
| `internal/engine/gesture.go`、`internal/engine/gesture_touch_layers.go` | `double_tap` / `pinch` 中心点同窗竞争改为放行 + `warning(ambiguous_point)`（经 `obs.Projection` 反查公开 `Ref`，无公开映射跳过）；`pinch` 可用范围取 `screen ∩ window.Touchable`，轨迹按候选轴外接框判 $E_{\text{axis}}$ 并按 L1/L2/L3 降级挂 `warning(overlapped_trajectory)`；重验移除中心节点二分图匹配，保留显示双读数、前台/任务/UID、唯一最高窗口与 `pinch` 异窗/物理范围检查 |
| `internal/engine/scroll.go`、`internal/engine/scroll_ref_plan.go`、`internal/engine/scroll_touch_layers.go`、`internal/engine/scroll_overlay.go` | `scroll(ref)` 接入 L2（`scrollSpansWithFacts` 同步豁免属于 $E$ 的外部完全包围滚动容器，保留 `panelAbove` 抽屉、`scroll_overlay.go` 合成掩码、非完全包围独立滚动容器与目标内部非同视口嵌套子滚动容器在 $F_{\text{hard}}$）与 L3 最小局部重叠轨迹；`scroll({x,y})` 覆盖前景轴不兼容时的双轴回退与无法唯一消歧时的确定序择优（必要时顺序尝试下一候选）并挂 `warning(ambiguous_point)`；移除 `checkScrollSelection` 多容器二分图配对 |
| `internal/engine/act_rejection_diagnostics.go` | 清理 `tapIntent` 诊断分支，同步核对 `changedPointBlockingRefs` 在窗口级重验下的异窗阻塞归因，保持失败时 `blocking_refs` / `candidates` 行为一致 |
| `internal/protocol/responses.go`、`internal/protocol/decode_response.go` | 新增 `WarningView`（`Code` + `Refs`）、校验器与 `Result.Warnings` 严格 JSON 编解码（拒绝未知键、重复键、显式 `null`、非法 `code`、空或超 3 项 `refs`、空或超 2 项或重复 `code` 的 `warnings`），同步更新字段顺序注释 |
| `internal/mcp/result_text.go`、`internal/mcp/schema.go` 及 `result_text_test.go` / `result_text_v4_test.go` / `result_parity_test.go` / `result_manifest_test.go` | 紧随 `auto_recovery` 渲染 `warning code=... [refs=...]` 单行（畸形结构整字段退回 `json v1`）；同步扩展 v4 双向解码器测试与 parity/manifest 测试矩阵，更新 `act` 工具说明 |
| `scripts/mcp-probe/result.go`、`result_v4.go`、`result_semantics.go`、`probe_test.go` | 同步扩展主机探针的 `result v4` 多行 `warning` 严格解析器与 both-mode parity 校验，确保独立探针验证兼容 `warnings` |
| `internal/client/` | 核对强类型响应透传并补充 `Warnings` 单元测试 |
| `internal/eventlog/log.go` 及 `log_test.go` | 白名单增补枚举/计数字段键 `relax_level`、`warning_count`（`code` 已在白名单），绝不引入任何 `ref` 或正文键 |
| `release/versions.json` 及 `scripts/generate-version.ps1` 生成产物 | 同步递增 `contract_version`（57 → 58）、`release_version`（0.80.0 → 0.81.0）、`android_version_code`（84 → 85）与 `source_commit`，运行 `scripts/generate-version.ps1` 生成 Go/Java/XML 常量 |
| `docs/`（全部 11 份受影响文档）与 `skills/mobile-use/SKILL.md` | 4 份核心契约文档（`architecture.md`/`interface.md`/`integration.md`/`mcp.md`）同步触摸层级、四级梯队、坐标逃生舱与 `warnings` 契约，另 7 份引用版本/契约号的文档同步版本号；同步更新 `skills/mobile-use/SKILL.md` 中的降级警告与坐标兜底说明 |

### 6.2 配置与取值

- 不新增任何运行时外部配置项或请求参数。
- 固定服务端常量：
  - 网格去重边线上限：复用 `tapResidualMaxCoords = 128`；
  - 单条 `warning.refs` 上限：`3`（与现有 `blocking_refs` 上限一致）；
  - `Result.warnings` 数组上限：`2`（覆盖“坐标选容器/中心竞争 + 轨迹局部重叠”组合场景）；
  - `warning.code` 封闭枚举：`ambiguous_point`、`overlapped_point`、`overlapped_trajectory`。

### 6.3 日志与可观测性

- 严格遵守 AGENTS.md 第 10 条日志白名单：
  - 复用既有 `act.tap_plan`、`act.point`、`act.scroll_plan` 等调试事件，并在 `internal/eventlog/log.go` 白名单增补 `relax_level`（`1`/`2`/`3`）与 `warning_count`（`0`/`1`/`2`）；若仅有单条 warning（或记录首条）可复用白名单已有键 `code`（封闭 warning 枚举）。
  - **绝不将 `refs`、坐标、节点文本、包名正文写入日志**；`refs` 仅出现在响应体 `Result.warnings` 中，与 `blocking_refs` 边界一致。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 1. 唯一权威（`internal/engine`） | 不变；全部四级规划、降级判定与 `warnings` 生成仅在 `internal/engine` 完成 |
| 2. STOP 不等待 | 不变；新增网格与评分循环均按每 64 步检查 `stopped()`，撤销立即中止 |
| 3. 单向消费（`O`） | 不变；L4 硬拒绝仍在认领前发生，`O` 保持 `ready`；认领后重验失败零派发且 `O` 已消费 |
| 4. 提交条件化 | 不变；`op.Warnings` 仅在实际非 `NotDispatched` 物理派发并经授权门禁确认后随终态提交，`OperationRunning` 与 `OutcomeNotExecuted` 均不对外暴露 |
| 5. 状态锁短小 | 不变；所有树算法、网格计算与重验 I/O 均在锁外执行 |
| 6. 严格接入 | 扩展：`Result.warnings` 同样实施严格编解码校验，拒绝非法枚举、显式 `null` 与超界数组 |
| 7. 三态与省略 | 不变；无警告时省略 `warnings` 字段，绝不输出 `null` 或空数组 `[]` |
| 8. 事实分层 | 增强：执行事实（`outcome=executed`）与规划降级风险提示（`warnings`）正交分离，互不伪装 |
| 10. 日志白名单 | 不变；仅记枚举与计数，不写 `refs` 或节点内容 |
| 13. 单一版本源 | 遵循：仅修改 `release/versions.json` 并运行生成脚本更新常量 |

### 6.5 契约与文档影响

- `release/versions.json` 同步递增：`contract_version`（`57` → `58`）、`release_version`（`0.80.0` → `0.81.0`）、`android_version_code`（`84` → `85`）与 `source_commit`，由 `scripts/generate-version.ps1` 统一生成常量。
- 需同步修订的正式文档（实施阶段提交前须通过 AGENTS.md 第 15 条独立只读文档审计）：
  - **行为与契约修订（4 份）**：
    - `docs/architecture.md`：更新“触摸层级与动作资格”、“受控滚动与原始手势”、“坐标双击与双指缩放”、“tap/long_press 的子树安全落点”；
    - `docs/interface.md`：移除“普通点击的同窗补充规则”旧特例节，替换为四级梯队、坐标逃生舱与 `Result.warnings` 规范及最新静态 5 码边界；
    - `docs/integration.md`：更新重试、坐标兜底与 `warnings` 消费指引；
    - `docs/mcp.md`：更新 `act` 文本输出中 `warning` 行规格与坐标逃生舱说明。
  - **版本/契约号同步（7 份）**：`docs/benchmark.md`、`docs/client.md`、`docs/control-protocol.md`、`docs/maintenance-evidence.md`、`docs/quickstart.md`、`docs/release.md`、`docs/runbook.md`（同步最新 `contract_version` / `release_version` / `android_version_code`，杜绝文档审计版本漂移）。
  - **技能指引同步**：同步更新 `skills/mobile-use/SKILL.md` 中关于 `no_safe_point`、`ambiguous_point` 与 `warning` 的使用指引。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. **短视频/直播/信息流多层全屏手势叠层**：全屏 `Clickable` + 全屏 `LongClickable` + 全屏 `Scrollable` 与右侧交互按钮栏互为非祖孙分支（即使 `orderDrawing` 明确大于按钮），`tap(ref)`、`long_press(ref)`、`bubble`、`scroll(ref)` 均于 L2 静默放行。
2. **局部气泡/浮层半压按钮**：目标被局部控件部分盖死但未命中内部真子集小控件时，L3 按 `orderDrawing` → 同动作 → 总重叠数优先选出候选中评分最优且通过归属校验的子块放行，并给出 1–3 个相关 `warning.refs`；该评分不代表已测得误触概率。
3. **坐标逃生舱**：通过各自硬边界后，同窗竞争不再单独导致坐标动作的 `422 ambiguous_point`；普通坐标与手势不再因同窗命中集变化单独触发 `409 point_changed`。坐标滚动仍需通过选定容器与轨迹检查，其他硬拒绝仍保留；预期减少调用方因此绕道 `shell` 的情况。
4. **维护复杂度下降**：删除 `tap_intent*.go`（约 540 行复杂特例及配套重验状态），用统一的 4 级模型覆盖全部交互动作。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| **静态 `O` 中已存在的无独立 Window 同窗模态弹窗 / BottomSheet / `Fragment.add()` 叠页，且旧页按钮仍标记 `visible=true`** | 仅凭无障碍树几何关系（$R_T \subseteq R_B$）无法区分“透明全屏手势层”与“不透明同窗新页/模态蒙层”。若调用方误选被盖住的旧页 `ref`，L2 会放行并由设备将点击交给前台层；同窗内两个完全等大的同动作兄弟按钮（$R_B == R_T$）亦落入 L2 静默放行，不附 `warning`。需依赖调用方结合截图选正确 `ref` 并以后观察核对业务效果 |
| **普通坐标点击/长按/输入及坐标手势在 `O` 采集到派发之间遇到同窗切页或新弹窗/浮层** | 窗口级重验检查显示、前台包/任务，以及证据已知时的窗口边界变化；同包、同任务、同窗口内的切页和突发叠层可能全部通过，不承诺识别这些变化。原窗口证据已知而新帧丢失时拒绝；原帧本就未知的兼容路径不能证明跨帧窗口未变。坐标 `scroll` 仍额外保留选定容器身份与同级轨迹重验 |
| **旧同窗遮挡被相同轻量签名的新遮挡替换** | 签名不含文案、几何与完整祖先路径；相同签名且数量不增加的替换可能通过 L2/L3 重验，结构多重集校验不等于完整弹窗识别 |
| **有可行几何但有界候选搜索未命中** | 网格超限后的固定采样、固定候选轴线与归属证明不保证穷举所有可行点/轨迹；此时 L4 仍可返回 `422`，不声称已证明物理无解 |
| **目标完全被外部严格真子集小控件（$L_{\text{inner}}$）或自身内部子交互控件铺满** | 此类属于永久禁区 $F_{\text{hard}}$，L4 仍硬拒 `422 no_safe_point`；若调用方看图确认需要强点，需改走坐标逃生舱 |
| **Android 自定义 View 在运行时拦截并吞掉触摸事件** | 引擎仅派发坐标触摸，无法改变 App 内部 `dispatchTouchEvent` 路由逻辑；降级放行不保证业务效果必达，仍须以后观察为准 |

### 7.3 成本

- **静态规划 CPU 耗时**：L1 成功后不运行 L2/L3 搜索；掩码分类与元数据记录仍有成本。L2 复用 `refFacts` 分类结果，L3 仅在 L1/L2 均失败时运行有界 2D 网格（上限 128 边线）；全程锁外，不因该算法新增设备 I/O 或 ADB 往返。具体耗时留待实施后测量，不预先承诺亚毫秒级。
- **认领后重验耗时**：坐标路径移除二分图节点匹配，预期减少相应 CPU 工作；`ref` L2 签名多重集比对的集合处理为 $O(|E|)$，另有签名构造成本，无额外抓帧。净耗时变化尚需测量。
- **响应体与上下文 token**：L3 或坐标同窗竞争增加 1–2 行 MCP warning 文本，具体字节与 token 数取决于枚举及 refs；L1/L2 不新增 warning 字段。事件日志仅增批准的枚举/计数键。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| **短视频三层叠加（`orderDrawing` 全屏长按 + 全屏点击 + 右侧点赞按钮，含全屏层下挂深层被动装饰子节点）**：分别测 `tap(ref)`、`long_press(ref)`、`bubble`（点点赞数字标签）、`scroll(ref)` 及 Tier 4/5 重验 | 全部在 L2 静默放行（被动装饰后代正确透传），无 `warnings`；**反向对照**：关闭 L2 包围让位或被动透传后，上述用例均红（返回 `422 no_safe_point` / `no_safe_trajectory` 或 `409 scope_blocked`） |
| **局部半压 L3 优先序、窄带退化与真子集排除**：目标左半边被外部真子集小按钮 $L_{\text{inner}}$ 覆盖（重叠数 1）、中间被 `orderDrawing` 同动作局部半压覆盖、右半边被 `orderSibling` 异动作局部半压覆盖（另测仅剩 `<16px` 合法窄带场景） | 严格跳过 $L_{\text{inner}}$（即使重叠数更小），选中右半边最优单元放行、正确绑定 `carrierRaw` 并输出 `warning(code="overlapped_point", refs=[右半边局部 ref])`（不含背景与 $E$）；窄带场景退化 `>=1px` 通过 |
| **永久禁区硬拒（L4）**：异窗高层弹窗覆盖、禁用控件覆盖、受保护密码框覆盖、目标被 $L_{\text{inner}}$ 铺满、`scroll(ref)` 命中 `DrawerLayout` 侧抽屉 | 全部维持 `422 no_safe_point` / `no_safe_trajectory`，不放行、`O` 保持 `ready` |
| **`bubble` 基准防误判**：小弹窗仅覆盖子标签 $C$ 但未覆盖整个父按钮 $A$ | 不被归入 $E$，且 `bubble` 不进入 L3，维持安全避让或拒绝 |
| **坐标全动作同窗竞争降级与双轴滚动回退**：`tap`/`long_press`/`double_tap`/`pinch`/`text`/`scroll` 坐标命中同窗多交互节点/多同轴滚动容器，以及横滑 `ViewPager` 盖在竖滑 `Feed` 上方执行 `scroll({x,y}, down)` | 全部放行并输出精准 `warning(code="ambiguous_point", refs=...)`（`refs` ≤ 3；手势无公开映射时省略 `refs`）；跨窗同层竞争仍返 `422`；`text({x,y})` 聚焦后在 `editor == nil` 下仍强校验 `DisplayID`/`WindowID`/`sameTextTaskContext`/`conflictingTextFocus`，不满足时零写入退出 |
| **`ref` 重验防突发同窗弹窗**：静态 L1 计划在新帧突现同窗全屏蒙层；静态 L2/L3 计划在新帧新增原帧不存在的新结构全屏遮罩（`E_fresh ⊈ E_old`） | 均触发 `409 target_changed`，零派发；而静态 L2 老全屏层仅内部子文案/兄弟序微调时放行成功 |
| **坐标窗口级重验（方案 1）**：动态视频页同窗节点/进度条变化 vs 切前台/弹跨窗系统弹窗（双侧 `WindowListKnown`） | 同窗节点微变直接放行（不再 `409 point_changed`）；切前台或新跨窗盖住时触发 `409 foreground_changed` / `target_changed` |
| **`warnings` 生命周期、协议、复合 `text` 与探针**：JSON 严格编解码（拒绝非法枚举/超 3 ref/显式 `null`）、`OperationRunning` 与 `OutcomeNotExecuted` 零派发退回不泄漏 `warnings`、`text(ref)` 免点快路径省略聚焦 `warning`、`submit_ref` 实际派发为 L3 合并去重而 `DispatchNotDispatched`（`OutcomePartial`）省略提交 `warning`、重复 `P` 与终态 `status(P)` 重放一致、MCP 单行渲染（含 `result_text_test.go` 双向解码）及 `scripts/mcp-probe` `result v4` 与 both-mode parity、日志白名单不含 `refs` | 全部断言通过 |
| **L3 原点/原轨迹与重选的相同门禁**：分别在原点不动及重选候选上新增 `orderDrawing` 或同动作局部遮挡，使其签名多重集不能被原帧原计划覆盖 | 两类候选均不得派发；同级仍无合格候选时 `409 target_changed`；合法旧遮挡微动且覆盖关系满足时允许通过 |
| **普通坐标窗口证据四组合**：原/新帧 `WindowListKnown` 分别为 true/true、true/false、false/true、false/false | true/true 比较最高窗；true/false 返回 `503 hierarchy_unavailable` 且零派发；false/true 执行新帧窗口检查（同层竞争返回 `409 target_changed`），不声明窗口跨帧守恒；false/false 保留显示/前台兼容检查 |
| **warning 中途查询与首次响应**：复合 text 聚焦 L3 已派发后查询 running，再进入 executed/uncertain/partial 终态；覆盖现有先构造 result 后 finish 的收口 | running 响应省略但不清内部累计值；首次终态响应、重复 P、终态 status(P) warning 一致，是否中途查询不改变结果；not_executed 终态仍清空省略 |
| **能力边界**：原观察内等大同动作兄弟按钮；窗口/任务/前台均不变的普通坐标同窗切页；L2/L3 同签名且数量不增加的遮挡替换；超过网格边线预算且固定候选均不合格但仍有未采样可行点 | L2 仍静默；普通坐标不靠窗口检查识别同窗切页；签名检查不承诺识别同签名替换；固定候选耗尽仍可返回 422，记录为未找到方案而非证明物理无解 |
| **全量回归（主代理亲测）**：执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` | 全部分组通过，无旧 `tap_intent` 残留引用 |

### 8.2 实机/系统级

本变更涉及服务与协议契约升级，按 [AGENTS.md](../../../../AGENTS.md) 第 19 条默认执行三项发布交付（均由主代理亲自执行，先按第 26 条核对目标测试手机及转发归属与环境变量密钥）：

1. **构建与清单核验后单 APK 覆盖安装**：更新 `release/versions.json`（`release_version` / `contract_version` / `android_version_code` / `source_commit`）并运行 `scripts/generate-version.ps1` 生成版本常量，运行 `scripts/build-release.ps1` 构建正式签名控制 APK，运行 `scripts/verify-manifest.ps1` 核验 `build/release/manifest.json`，以同签名覆盖安装到目标测试手机（**保留 App 私有数据**，不卸载、不清库），启动控制 App 并拉起手机 HTTP MCP。
2. **变更行为最小实机闭环**：在真实 Android 复杂叠层页面（如短视频 App 播放页或具备同窗叠层的真实页面）依次验证（以目标业务状态变化为成功判据，分别记录是否放行、派发 outcome 与后观察效果，不能仅以 422 减少或 executed 作为业务成功证据）：① 直接 `tap(ref)` 点被全屏手势层覆盖的右侧交互按钮成功且无噪音 warning；② `scroll(ref)` 滑动内容流成功；③ 坐标 `tap({x,y})` / `double_tap({x,y})` 落在同窗重叠区放行且按需返回 `warning`；④ 核对实机后观察与事件日志白名单合规。
3. **Windows 主机探针替换与独立验证**：使用同一源码提交运行 `scripts/build-host-tools.ps1` 构建替换 Windows 主机的 `build/mcp-probe.exe` 与 `build/host-tools-manifest.json`，运行 `scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单后，经 `adb forward` 转发手机服务端口与 HTTP MCP 端口，以新探针独立进程验证手机 HTTP MCP（工具目录、认证、`act` 闭环及 `warnings` 投影），临时私有配置放在仓库外用后删除。依赖 Agent 的配置和重连由用户自行处理。

### 8.3 记录

实现提交落盘后，将代码提交 hash、构建与清单核验结果、单测命令及输出、磁盘替换证据、独立探针结果与实机闭环真实结果分节写入 `maintenance/verification/same-window-overlap-relaxation-and-warnings.md`（明确区分“已实现 / 已单测 / 已实测”以及“磁盘替换 / 独立进程验证 / 依赖方切换”）。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| `ref` 同窗重叠策略 | 四级梯队（L1 干净区 → L2 扣 $E$ 静默 → L3 避 $F_{\text{hard}}$ 最小局部重叠 + `warning` → L4 硬拒） |
| $E$（完全包围者）定义 | 同窗非永久禁区阻塞者且 $R_T \subseteq R_B$（含等大，不限对方动作能力）；`bubble` 以父按钮 $R_A$ 为基准 |
| $L_{\text{inner}}$（外部严格真子集小控件）处置 | 归入永久禁区 $F_{\text{hard}}$，先排除再做 L3 重叠计数 |
| `bubble` / 共位适用级数 | 仅 L1、L2，不进 L3 |
| `scroll(ref)` 抽屉与独立滚动容器 | `panelAbove` 抽屉保护与非完全包围独立滚动容器留在 $F_{\text{hard}}$ |
| L3 评分维度 | 先扣 $F_{\text{hard}}$，再按 `orderDrawing` 前景数 → 同动作竞争数 → 总局部重叠数 → 面积/距中心择优 |
| 坐标入口策略 | 全部坐标动作（含 `scroll({x,y})`、`double_tap`、`pinch`、`text({x,y})`）同窗竞争均放行 + `warning(ambiguous_point)`，跨窗/显示/前台仍硬拒 |
| 坐标认领后重验 | 普通坐标与手势按窗口级硬边界重验；原窗口证据已知而新帧未知时拒绝，原本未知的兼容路径不证明窗口未变；坐标 `scroll` 保留容器身份与同级轨迹检查，`text({x,y})` 保留聚焦后真实编辑器唯一绑定 |
| `ref` 重验限制豁免增长 | 禁止自动升级梯队；L2/L3 检查包围层签名多重集覆盖，L3 复用原点/轨迹与重选均检查相关局部遮挡签名；不保证识别同签名替换 |
| `warnings` 展示与收窄 | L2 静默不挂；仅 L3 与坐标竞争挂 `warning`，`refs` 保留静态规划落点/轨迹或竞争的前 3 项原观察引用；无 warning 不证明目标收到了触摸 |
| `tap_intent*.go` 去留 | 整块移除；保留底层 `act_touch_layers.go` 层序供优先避让与 L3 评分使用 |
| `contract_version` | `57` → `58` |

### 9.2 未决

无悬空未决项。所有核心范围、判据、重验尺度与 `warnings` 形态均已在提案前讨论并拍板；审阅收敛后待用户最终确认即可进入实施。

---

## 10. 实施顺序

1. **协议、MCP 与探针解析层**（可与步骤 2 的测试夹具准备并行）：在 `internal/protocol` 新增 `WarningView`、`Result.Warnings` 严格 JSON 编解码与校验单测；核对 `internal/client` 透传；更新 `internal/mcp/result_text.go` 的单行渲染（含畸形 `json v1` 回退）、`result_text_test.go` / `result_text_v4_test.go` / `result_parity_test.go` / `result_manifest_test.go`、`internal/mcp/schema.go` 工具描述及 `scripts/mcp-probe/` 的 v4 严格解析器与 both-mode parity 测试。
2. **核心引擎 `ref` 四级梯队与重验改造**：改造 `act_ref_evidence.go`、`act_layer_ref_paths.go`、`act_target_shared.go`、`tap_scope.go`、`scroll_ref_plan.go`、`scroll.go`、`scroll_overlay.go`、`act.go`、`act_recovery.go`、`act_rebind.go` 与 `text_submit.go`，移除 `tap_intent*.go`，落实被动后代透传、4 张 2D 差分前缀和 L3 选点与 L2/L3 签名重验，并补齐 L1–L4、反向对照与重验防突发弹窗单元测试。
3. **坐标逃生舱与窗口级重验改造**：改造 `point.go`、`act_point_touch_layers.go`、`gesture.go`、`gesture_touch_layers.go`、`scroll_touch_layers.go`、`act_rejection_diagnostics.go` 与 `act.go`，统一坐标同窗降级警告与窗口级重验（保留 `swipe` 与 `settle_gesture.go`；显式加固 `focusTextPoint` / `bindFocusedTextAtPoint` 在 `editor == nil` 下的任务/窗口/冲突焦点守卫），补齐坐标全动作单元测试。
4. **日志白名单与持久化重放联调**：在 `internal/eventlog/log.go` 增补白名单键并跑 `log_test.go`，确认 `operationState` 仅在真实物理派发且终态为 `Executed`/`Uncertain`/`Partial` 时暴露 `Warnings`（running 查询仅省略、不清内部累计值；`OutcomeNotExecuted` 终态清空并省略）；首次终态响应在提交后投影，与重复 `P`/终态 `status(P)` 一致。
5. **版本源、正式文档与技能指引同步**：同步递增 `release/versions.json`（`contract_version`、`release_version`、`android_version_code`、`source_commit`）并运行 `scripts/generate-version.ps1` 生成常量，同步修订全部 11 份受影响 `docs/`（4 份行为契约 + 7 份版本同步）与 `skills/mobile-use/SKILL.md`。
6. **全量测试与独立文档审计**：主代理集中执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`；发起独立只读文档审计 subagent 审核全部变更的 `docs/` 直至 clean。
7. **实现提交与发布交付**：提交实现与 `docs/`；执行单 APK 构建/清单核验/覆盖安装、最小实机闭环、运行 `scripts/build-host-tools.ps1` 替换 Windows `build/mcp-probe.exe` 并运行 `scripts/build-host-tools.ps1 -VerifyOnly` 核验后经双端口转发独立验证；随后归档提案至 `maintenance/proposals/implemented/` 并补写 §11 与验证记录。

---

## 11. 实现结果

实现提交：`310dcc3eb52a17defd3a2bb03ce7dbf9c22c88a9`。完整命令、先红/修复/复验与发布结果见[验证记录](../../../verification/same-window-overlap-relaxation-and-warnings.md)。本归档在实现提交、同提交构建与实机验证之后单独提交。

### 11.1 已落地

| 提案条目 | 落点与证据 |
| --- | --- |
| ref L1–L4、静默 L2、永久禁区、局部评分 | engine/ref_overlap*、tap_scope、scroll*；保留背景先剔除、同父分叉 orderDrawing、实际豁免祖先被动透传 |
| 同级重验、L3 原点/轨迹与重选签名覆盖 | act/act_rebind/act_revalidation_policy、ref_overlap_scroll；实际 Act 零派发反向用例通过 |
| 坐标窗口重验与 text 聚焦绑定 | point_window、gesture*、act；窗口证据四组合、冲突焦点立即零写入及层序循环警告覆盖 |
| warning 派发生命周期与传输 | engine/act_warnings、ui_execution、operations、retirement、text_submit；running 只省略投影，终态首次/重放一致；protocol/MCP/client/probe 严格编解码与 parity |
| 文档与版本 | 11 份正式文档、mobile-use skill；版本源 0.81.0 / contract 58 / versionCode 85，生成常量检查通过 |
| 全量验证 | 主代理非引擎 19 包通过；引擎 1080 顶层用例、16 互斥且完备分组全部通过（115.4s） |
| 发布交付 | 同实现提交正式单 APK 覆盖安装 OnePlus，保留数据；Windows 探针替换并核验；手机 HTTP MCP 独立进程 smoke RESULT PASS |
| 实机页面效果 | 快手极速版右侧评论按钮 ref 点击、坐标 tap/double_tap 打开评论面板；评论列表 scroll(ref) executed + effect=observed，截图确认列表移动 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 独立文档审核 | 用户在本次会话明确要求跳过；保留主代理一致性/链接/版本检查，不声称独立审计 clean。提案的前置独立审阅仍为此前会话给出的 clean |
| ref 旧行为先红时序 | 代理首次尝试受并行接口移除导致编译失败；主代理在本仓库 2643940 临时 detached worktree 补取同夹具旧行为反向对照，4 个动作/场景实际返回 no_safe_point。属于实施中补证，未伪称首次实施前完成 |
| 视频内容流向下 scroll(ref) | 未通过：真实页 n14/n39/n42 均公开 axis=x，向下请求为 not_executed/axis_mismatch；未改变本提案保留的轴向判据。实机滚动成功证据来自评论列表，不替代纵向视频流成功 |
| 实机 L2/L3 与 warning | 上述成功实机动作均省略 warning；首次 ref 点击 executed 但后观察未见评论面板，后续独立闭环才确认打开。无 warning 不证明命中，也不证明实际选中了 L2。未取得实机非空 warning/L3 轨迹及其 MCP 投影证据；这些部分只有单测/协议 parity 证据 |
| 实机日志 | root 日志读取请求被 root_unavailable 拒绝，未读取私有日志；当前托管 Go stderr 由监督器重定向 /dev/null，没有本轮逐事件日志证据。日志白名单仅完成源码核对与专用单测，未标为实机日志审计通过 |
| 审查取舍 | 采纳代理发现的重锚升级、滚动诊断遗漏、真实焦点冲突、坐标循环漏报、滚动祖先逃逸；主代理依据先红回归修复。新增被动透传必须实际经过豁免层，保留原非直接边界。均已向对应代理说明并在验证记录留痕；未扩展核心判据 |
| 依赖方切换 | 主机磁盘替换与独立进程验证完成；依赖 Agent 配置和重连按授权由用户处理，未代为切换 |
| 能力边界 | 同窗切页、静态同窗模态层、同签名等量替换、有界采样遗漏依旧保留，不以单测或启发式结论承诺实机命中 |

---

## 附：本提案不改变的事项

- `android-control/` Java 控制 App 业务源码（无障碍采集、AIDL、窗口枚举、事件注入时序；仅由 `scripts/generate-version.ps1` 更新生成版本常量文件）。
- 原始 `swipe(from, to)` 与 `key` 的准入、规划、重验与错误码语义。
- 会话单一权威、单普通工作位与读队列 FIFO（6 项、45 秒）、STOP 不等待、`O` 单向消费、5 秒逻辑交接与恢复屏障。
- `text` 聚焦后的真实编辑器唯一身份绑定、写入验证、自动提交与选区恢复状态机。
- `act` 请求入参 JSON Schema（不新增任何请求开关或可选字段）。
- `outcome` 枚举定义、事件日志白名单原则与 `notify` 消息边界。
