# 提案：显式 ref 优先执行，统一 tap 落点与 scroll 轨迹的静态规划和派发前重验

状态：已实现（实现提交 `e503f75f5087816f2d5f8efe77e91bb6705b4d0d`，2026-12-16）。
实现与验证记录：[ref-intent-first-tap-scroll](../../verification/ref-intent-first-tap-scroll.md)。
基线提交：`9412c0be9dc483f664a5d4cb66e46c72d7e7f8ba`（分支 `master`，`2026-12-16`）。
适用范围：`act(tap,target.ref)` 和 `act(scroll,container.ref)` 的直接目标、相关候选干跑、派发前重验及错误诊断。HTTP、客户端、手机 MCP 共用引擎语义。
影响范围：`internal/{android,device,observation,engine}`、相关测试、发布版本源与生成文件、正式文档和验证记录。按需增加独立测试夹具，不改生产 App 操作入口与固定 JAR。
契约（`/api/*` 字段与 `contract_version`）：字段、枚举、工具目录结构不变，显式 ref 的接纳、方向、行程与委托顺序改变。建议共同契约 51 → 52，发行 0.68.0 → 0.69.0，Android versionCode 71 → 72。仅实施时修改版本源。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点检查 `act.go`、`scroll.go`、`tap_scope.go`、`act_revalidation_policy.go`、`scroll_overlay.go`、层级采集与版本源。所有源码路径相对仓库根。

---

## 0. 摘要

Agent 明确指定可执行节点时，优先在该节点内找到一次可派发的物理操作。允许有限的几何不确定性，保留身份、授权和真实竞争边界。
先复用原轨迹和落点，再利用窗口、兄弟分支绘制顺序、被动命中及剩余空间重算。只有原目标方案穷尽后才检查原有委托规则。
静态、候选干跑、最新帧重验共用判据。严禁通过捕获 422 后自动调用坐标工具来放行。
保留一次物理派发。节点原生动作单独评估，不在本案引入第二条执行链。

## 1. 问题

### 1.1 现象与代价

调用方拿到带 `swipe` 或 `tap` 的 ref，可能在设备零输入时得到 `422 no_safe_trajectory / no_safe_point / unsupported_node_action`。原 O 仍有效时需选择新 P 再调用。若同类判断发生在认领后，可能得到 `409 target_changed`，原 O 已消费。仅看 `not_executed` 不能区分两者。

历史实机记录显示，网易云音乐抽屉列表向下滚动 half 被拒绝，早期推荐底层列表还曾造成关抽屉。此前修正了错误候选，保留前景列表的拒绝。见[实机记录](../../verification/act-focus-expansion-tier5-disambig-and-scroll-overlay.md#L127)及[原取舍](../implemented/act-focus-expansion-tier5-disambig-and-scroll-overlay.md#L142)。用户近期实例没有逐条归因，不能由此推算总体误拒率。

### 1.2 证据链

| 入口或事实 | 基线证据与同类核查 |
| --- | --- |
| 静态与认领 | `internal/engine/act.go:115–153,596–623` 静态失败在 admission 结束，成功才取得工作位并认领。重验与重锚另见 `act_recovery.go:80–108`，不能把轨迹问题伪装成身份丢失 |
| 节点动作与轴向 | `internal/observation/build.go:530–545,596–708` 动作取自原始能力，轴向先取子项布局再取类名。至少 2 项、最多 16 项、主跨度至少 24px、主次比至少 2。公开轴不等于系统提供了该方向的具体动作 |
| 直接滚动与换目标 | `internal/engine/scroll.go:677–723,1004–1046,1354–1407` 公开轴冲突可先换祖先再换内层，三线失败也可换内层。重验在 1850–1924 检查能力、范围和轴向，复用原段失败后重新规划 |
| 轨迹失败 | `scroll.go:264–420,535–560,764–890` 整棵公开树按滚动作用域扣除，固定中心、四分之一、四分之三。若一线全阻、另两线过短，旧归因还可能报 trajectory_blocked。候选遮罩过滤在 `scroll_overlay.go:259–407`，不等于派发检查 |
| 抽屉回归 | `scroll_overlay_test.go:132–167` 目标 [0,273,864,2214)，背景 [0,0,1080,2248)，测试要求 drawer_list 返回 trajectory_blocked。抽屉顶栏、行横滑和遮罩候选另有独立断言 |
| 方向突变 | `scroll_axis_amount_test.go:632–664` 同一 ScrollView 在新帧出现三个横排文本，当前预期 capability_changed。对照 `scroll_axis_issue42_test.go:290–318,399–421` 中真实横条的外层委托和无外层拒绝 |
| 行程 | `scroll_axis_amount_test.go:17–40` 原档位最小连续跨度 step/half/page/full 分别 266/208/128/105px。200px 段仅 page、full 通过 |
| 点击 | `tap_scope.go:514–521,562–645,980–1025,1151–1175,2388–2434` 固定点先验子树，残余点与被动多命中另验外部归属。外部同深度无动作文字也能使多命中失败，见 `act_static_tap_recovery_test.go:251–286`、`tap_static_error_test.go:160–189` |
| 点击重验与共享入口 | `act.go:1771–1860` 检查原落点、固定载体、独立身份与重新选点。`act_target_shared.go:241–267,650–671` 另有 Tier 4 遮挡与候选干跑。`act_rejection_diagnostics.go:110–167` 还会重建拒绝诊断 |
| 可利用事实 | `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java:518–540` 读取能力、绘制顺序和窗口 ID，`ShizukuHierarchyXml.java:479–489` 写 XML。`internal/android/hierarchy.go:176–213,307` 和 `internal/device/types.go:126–154,191–204` 已承接窗口，未承接 drawing-order。窗口选择可参考 `internal/engine/gesture.go:228–280` |
| 最终输入 | `internal/engine/act.go:2100,2310`、`scroll.go:1953`、`internal/android/foreground.go:264–283` 仍为指定显示上的物理输入，文本提交也共享 Tap。原生文本 issued/accepted 先例见 `third_party/uiautomator/README.md:45–87`，不能直接推及点击或滚动 |

分诊为现行规范取舍，见[接口规则](../../../docs/interface.md#L332)及[架构](../../../docs/architecture.md#L165)。基线调查在 Windows、Go 1.27.1、GOEXPERIMENT=jsonv2 下执行以下 9 个顶层测试，结果 PASS，包耗时 19.213s。通过包含对拒绝的正向断言，未证明新策略可行。提案阶段未做新实机验证。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test ./internal/engine -count=1 -v -run '^Test(ScrollOverlayOccludedCandidatesExcluded|ScrollSafeSpanFullyBlockedRejectedBeforeClaim|ScrollAmountTravelTierThresholds|ScrollRevalidateAxisConflictRejectsBeforeDispatch|ScrollDynamicSegmentConflictReplans|ActTapFullyOccludedReportsNoSafePointBlocked|ActTapAmbiguousReportsNoSafePointAmbiguous|ActTapCrossOcclusionSuggestsFirstGridPoint|ActTapCrossOcclusionOmitsExternallyOwnedSuggestion)$'
```

### 1.3 为什么直觉会出错

ref 指定逻辑目标，物理输入只携带显示和坐标。矩形相交不必然竞争，绘制更晚也不能证明一定接收触摸。公开树可能折叠包装节点，遍历顺序无法代替原始兄弟关系。只放宽静态会把部分 422 推迟到 409。仅增加采样线也救不了被背景矩形全部覆盖的抽屉。直接选择中心则可能误触独立按钮或关掉弹层。

## 2. 目标与非目标

1. 对自身已启用、有有效几何和请求动作的显式 ref，优先尝试该对象。允许改点、改线、按明确定义调整行程，不以最近的其他可执行对象替代用户目标。
2. §8 正例在静态、干跑和稳定重验中一致通过，真实竞争、撤权和歧义身份反例零派发。稳定成功路径不增加设备读取。
3. 新策略只适用于原始请求 `tap.target.ref` 自带 tap 或 `scroll.container.ref` 自带 swipe 且是有效滚动容器。bubble 的 true/false 都不影响直接 tap。候选按“下一请求直接指定该候选”计算。
4. 坐标 tap/scroll、raw swipe、long_press、text 聚焦与 submit_ref、double_tap、pinch、缺动作节点的提升、共位吸附、自动重锚后的替代对象沿用既有规则。禁止让共享函数把放宽传给这些调用方。已存在的委托仍受 §4.5 限制。
5. 不改变观察内容、ref 保号、消息、授权、结算、effect、协议投影。无 force 参数、隐式 raw swipe、自动第二次输入、设备端第二份执行权威或按应用包名开特例。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R0 保持现状 | 依赖候选引导重试 | 无开发成本，调用方多次交互 | 合法前景目标持续被背景阻塞 |
| A 只加几何搜索 | 多线、多点、缩短要求 | 多次树遍历 | 全屏背景覆盖、轴向误判、先换对象仍存在 |
| B + A（选定） | 显式意图优先，按对象关系判断竞争，统一两阶段和干跑，物理派发一次 | 新增私有证据和有界几何计算 | 自定义触摸路由仍可能误投，需反例及实机计数 |
| C 原生节点执行 | 在设备端唯一绑定后 performAction | 增加带显示、窗口、身份和派发回执的执行链 | 不能保证等价档位，失败后物理补发可能重复 |
| D 无条件中心注入 | 遇 422 直接改坐标 | 代码少 | 点击子按钮、滚动背景、绕过绑定，拒绝采用 |

C 的独立评估结论是当前仅有文本绑定先例。以后若 B+A 在身份明确时仍因物理路径无法命中而失败，另案验证真实 action list、显示和窗口绑定、唯一节点、四档等价性、STOP 与 issued/accepted/unknown。只要调用可能产生副作用就不得补发。本案验收不依赖 C。

## 4. 判据

### 4.1 适用性、身份和硬边界

设 T 为本次请求的原目标，B 为 raw bounds ∩ 公开 bounds ∩ 屏幕，采用左闭右开矩形。已知目标窗口有单矩形可触区域时再取交集。先走原有语法、O/P、root/context、禁用、能力、节点映射、有效几何检查。不得借新路径推断缺失的 ref 或恢复已有错误。损坏拓扑、过期、撤权、超时、目标身份不唯一、显示代次和前台失配按原错误退出。

新策略按请求来源显式传递，默认关闭。仅 `operation.Type`、`UseRef`、原 ref 与实际执行对象相同且未委托时开启。重验通过原计划和匹配到的 raw 身份继承，不能用新帧 ref 字符串相等判断。新计划信息仅存于本次工作，不修改 O、公共树、ref 连续性或全局缓存。

区分三种结果：可用、部分区域排除、整体禁止。区域排除后仍可搜索 B 内其他点段。覆盖全部 B 的上层窗口、明确前景遮罩或目标归属矛盾禁止换对象绕行。整域没有合法落点时按 §5 返回。没有碰到冲突时不能因为可选证据缺失新增全局拒绝。

### 4.2 窗口与同窗口重叠

按下表从上到下处理，每个点或闭线段都要检查完整相交范围。前序明确遮挡优先于后序豁免。严格路径原先成功也必须避开已证实的上层遮挡。旧有无关窗口不新增准入条件。

| 证据 | 判定 |
| --- | --- |
| 窗口列表 known、无溢出/损坏、ID 唯一且能关联 T | 检查同显示的窗口。更高层或同层其他窗口覆盖的部分扣除，明确更低层窗口中的外部节点不阻塞 T。不得用根节点顺序代替 Layer |
| 其他窗口的可触区域 | 单矩形取 Touchable，已知空区域不阻塞。非单矩形取可触包围框保守扣除，不能利用包围框内部“空洞”。无可靠区域时以有效窗口 bounds 保守处理。目标自身非单矩形不得据包围框声称已证实可触 |
| 证据缺失、重复 ID、未知异根或窗口无法关联 | 不启用跨窗豁免，已有能确定的遮挡不被清除。保留原严格方案。相同 raw 窗口根内部仍可应用不依赖层级的纯几何搜索和被动规则。不同根的竞争不得视为被动同窗重叠 |
| 同窗口不同分支 | 在 raw 树求最近公共祖先 L，只比较 L 下分别通往 T、阻塞者的两个直接孩子。二者有已知、非负、不同的 drawing-order 且属于同一已知窗口，才有先后证据。零值与缺失分开。不同父节点的叶序、XML 顺序、公开树序、ref 大小均不可比 |
| 已知前景面板、遮罩或独立交互者 | 覆盖范围扣除。不能因节点没有文字或本身不可点击就忽略整棵面板。复用 `isBackdropScrimNode`、`isSolidOverlayPanel` 的结构判断，结合分支关系。透明包装只处理实际覆盖子区。T 的祖先不得当作外部遮罩 |
| 无序且存在两个竞争滚动容器、独立按钮或有动作的覆盖分支 | 相交部分保持阻塞。允许在其外寻找点段。仅凭用户选了 ref 不能决定哪个独立控件在上 |

**先判断分支，再扣除区域**。不能先把所有实体面板当作前景。先识别异窗前后关系，再识别下述同窗背景分支，最后对剩余竞争逐区扣除。比较对象仅限实际相交的外部分支。普通按钮、文字和列表行属于 T 自己的滚动内容时不额外扣除；嵌套独立滚动作用域仍按原规则扣除。tap 不得把 T 的同视口可点击后代当作外部遮罩而跳过原有双绑定委托。

**同窗抽屉的具体豁免**。只对直接 scroll 开放。沿 T 到 L 的路径找到位于目标侧的实体面板 M（可含包装层），要求 M 是 T 的严格祖先，T 在 M 裁剪面积占比 ≥50%，M 与 T 在同一窗口。M 需满足基线实体面板判据，另有至少一块 T 外的可见文字或交互内容，如顶栏、底栏。背景侧滚动容器 S 覆盖 T 至少 85%，且 S 或其同分支滚动祖先覆盖 M 至少 85%。面积分母分别为 T、M，按屏内裁剪、int64 计算。无序形态中如窗口 ID 缺失，仅允许以同一非合成 raw 根且无矛盾 ID 作为同窗依据。

- 若目标侧兄弟绘制更晚，按背景处理 S 及其继承该背景的滚动作用域。对嵌套背景列表，应先识别背景分支根，再统一排除其内部滚动矩形，不能仅消掉第一层。独立窗口和独立前景遮挡仍单独检查。
- 绘制顺序缺失或相等时，可接受以下受限形态作为弱证据：同一非合成 raw 根、没有相反的窗口或绘制证据，L 的类名末段为 `DrawerLayout`，M 为贴左或右边且宽度小于 L 的唯一实体侧面板，沿高度覆盖 L ≥85%，背景分支有覆盖 L ≥85% 的滚动容器，T 及所选段在 M 内。L 有多个符合的侧面板、相反顺序或另一竞争层则不豁免。不得依赖具体 App、文案、资源 ID 或固定屏幕尺寸。
- 反向指定背景时，符合上述判据的前景 M 必须扣除。若 M 为 DrawerLayout 的前景侧抽屉，外露背景还可能是关闭区，对背景目标整域禁止，不能改走露出的窄条、底层候选或委托。坐标入口不接收这项放宽。
- 其他同窗重叠不因绘制顺序单独放行。该规则承认无序抽屉存在残余误判风险，必须用 §8 的正反计数验收。证据缺失和明确反证严格区分。

### 4.3 直接 scroll 的方向、搜索和行程

**方向**。保持公开 axis 输出原样。将原有类名推断与子项推断作为可复用纯函数供引擎读取，不复制规则。以请求轴为 R。

1. 公开轴匹配 R、both 或原未知轴通过现有检查，保留原行为。若公开轴冲突但类名推断支持 R，优先尝试 T。例：纵向 ScrollView 内出现横排推荐项。
2. 公开轴冲突且类名也明确支持正交轴，或无类名支持 R 且满足扁平条带条件，仍按方向不兼容处理。扁平判据沿用正交跨度 ≥2 倍请求跨度、请求跨度严格小于参照跨度 25%，参照取屏与最近非同视口滚动祖先对应跨度较大者。对仅布局冲突的独立容器，无祖先时用屏作参照。原本未知且无祖先的路径不额外加此限制。
3. 剩余只因布局冲突、无类名佐证且非条带，按弱冲突尝试 T。此规则不授予缺 swipe 的节点能力。真实横条向下仍可交兼容祖先，真实横条向右直接执行。重验按同一函数重新评估，禁用、丢失 swipe、变成强冲突仍给 capability_changed，不因仅布局翻转改判。若旧身份匹配先行失败，保留其错误优先级。
4. 只要 T 已有可用方案，不再寻找其他目标。若弱冲突下原目标没有轨迹且没有整体禁止，可走原轴失配委托顺序。重验绝不临时换容器。

**搜索**。保留旧三线的顺序、原点和同视口栈豁免。所有方案都要通过 §4.2 明确遮挡检查。先在旧三线尝试原规则原行程，再在剔除已辨明背景的三线尝试原行程，再试补充轴线原行程，最后在全部可用轴线上尝试最小行程。新策略不能挤走已成立的原方案。

- 在 B 的正交投影上收集两端、所有与 B 相交且会影响判定的阻塞矩形裁剪边界，排序去重。每两个相邻边界围成的非空带取一个整像素中心，先按带宽降序，再按距 B 中心、坐标升序。排除重复和旧三线，最多增加 8 条。每线按半开区间扣除遮挡，最长段优先，等长沿用原方向规则。必须校验整条闭线段，禁止只检查两个端点。
- 去重边界上限 128，超过则放弃补充轴线，仍评估三线和可适用的短距策略。额外带宽小于 16px 不取，不放宽原三线。只从 T 内部选点，绝不沿另一方向滑动。
- 对连续段长度 E，原 margin=max(24,floor(E/10))，U=E−2×margin。保留 step/half/page/full 百分比 15/30/60/85、最小值 32/48/48/48px、时长 500/450/400/300ms。优先原公式。所有原比例方案失败后，若 U ≥ 对应最小值，取该最小值居中一次，保留原方向、amount、时长。若 U 更小则拒绝。保持两端在 B 与安全段内，margin 是计算预算，沿用基线中点与整像素舍入。
- 例：E=200，U=152，原行程 22/45/91/129，拟执行 32/48/91/129。step 的 E=79/80、其余档的 E=95/96 分别是拒绝/可放下的边界。档位在小范围内可能同距，不能宣称真实内容滚过固定像素。原公式保留为独立函数，严禁直接全局修改 `scrollTravelForExtent`。
- 全失败时，若有正长度可用段但均不够最小行程，返回 insufficient_travel。全无可用段或存在足够段但整段校验失败，返回 trajectory_blocked。真实缺几何仍走 no_geometry，不能用遮挡伪造目标不存在。

### 4.4 直接 tap 的被动重叠

沿用原点序、残余区域和目标内部被动多命中。在原目标严格方案失败后、同视口委托之前，增加一次仅针对外部被动命中的判定。先复用固定点，再复用残余点。原严格点若被已证实的上层遮挡覆盖，应继续找点，不能直接返回原点。残余分区须纳入明确的遮挡矩形，沿用 16×16px、128 边界、8 个中心上限。

1. 点在 B 内，子树内满足原单一命中或原被动命中证明。不得穿过独立子按钮、输入、长按、context、损坏映射或截断路径。原有阻塞后代仍阻塞。
2. 检查全树命中及覆盖该点的外部交互拥有者，包含浅层祖先。对每个外部命中，从其 raw 节点向上到与 T 的最近公共祖先之前，整条独占路径必须同根且无异窗、无明确遮罩、无交互拥有者、无滚动容器、无 editable/checkable、无未知关键能力。公共祖先列表不计外部拥有者。被动文字、图片、无动作包装允许共存。不能仅检查叶节点 actions 为空。对披露不全的原始证据不启用本项豁免。
3. 只有 T 一个可接收点击的对象时允许执行。外部被动节点不得成为 carrier 或 recovered_ref。新方案绑定原 T，记录私有策略标志，不凭空绑定任意一张图片。存在另一可点击对象、多个真实拥有者或高层弹窗则避开对应区域，全部失败保持原错误。
4. 重验重新做同一判定，仍满足原有目标身份层级、独立内容、固定载体保护。若原严格方案已绑定特定载体且现已失效，不能靠本项绕过原有独立身份证据要求。Tier 4 仍需其原身份匹配，仅将遮挡检查中“外部命中一律失败”替换为上述逐路径判定。新鲜帧出现竞争时可在同一 T 重选，失败给 scope_blocked。

### 4.5 委托、干跑和错误引导

原目标有效时严格按“原目标原方案 → 原目标扩展方案 → 已有合法委托 → 原错误”执行。强方向失配直接进入旧的兼容祖先、唯一内层序列。轴兼容且原目标轨迹全败才允许旧的唯一非同视口内层。tap 仅保留既有同视口委托及双绑定验证。所有委托都不得穿透 §4.2 的整体禁止或命中已排除区域。禁止把 page_scroll 候选直接选作新对象。

干跑不递归生成候选，不读设备，不认领。按候选自身直接 ref 的模式评估同一方向、档位、遮挡和落点，不计依赖换目标才能成功的方案。候选去重、前景过滤、最多 4 个 candidates 和 3 个 blocking_refs 不变。背景过滤中涉及三线、最小行程的判断同步复用新规则，不能用旧阈值提前删去前景可执行项。已排除的背景或被动节点不列为当前阻塞者。重验失败后的诊断只引用实际交付观察中的 ref。

## 5. 算法

以下名称用于表达职责，允许按仓库习惯命名。禁止通过比较错误文案或 HTTP 码决定是否降级。

```text
admit(O, op):
    validate_existing_static_inputs(O, op)
    if !original_direct_ref_with_own_action: return legacy(op)
    facts = build_frame_facts(O.projection, T)
    if invalid(facts): return existing_error
    decision = direct_plan(facts, op, no_previous_plan)
    if decision.success: return plan(T, point_or_segment, private_flags)
    if decision.permits_existing_delegation:
        try existing bound delegation with exclusions
    return existing_static_error_with_bounded_diagnostics

direct_plan(facts, op, previous):
    exclude real conflicts, classify axis for scroll
    if prohibited or incompatible: return typed_failure
    if previous still valid under current facts and binding: keep previous
    if scroll: try original → background-aware → extra lines → minimum travel
    if tap: try existing points → residual → passive → external passive
    return first valid result or typed_failure

revalidate(work, claimed_O, plan):
    run existing display, foreground, identity, capability and scope checks
    if delegated or rebound: retain original binding checks and exclusions
    else: direct_plan(fresh_preview, op, plan) on matched T only
    on eligible transient failure: use existing bounded recovery
    check work owner, STOP, deadline and dispatch fence
    issue at most one Tap or Swipe
    preserve original receipt, effect, settlement and observation paths
```

- **时序**：O ready → 无 I/O 静态计算 → 原工作位与锁内认领 → 新鲜帧身份匹配和 Preview → 同目标复核/重算 → 原派发门 → 原结算。静态失败不占用普通工作位、不补抓帧、不消费 O。认领后的任何退出都不归还 O。
- **重验**：先验原点段。原段需落在同一新鲜可用区间、仍有对应最小预算并且全段可用，新障碍切过中间即重算。原点失效时在 T 内按原绑定限制重算。禁止在重算中发生委托、换方向或改 amount。沿用原有身份丢失重锚入口和限制，不允许几何失败触发重锚。只有已有恢复路径实际触发且最终进入派发，才按原契约携带 auto_recovery。
- **失败**：方向强失配且无合法委托沿用 unsupported_node_action/axis_mismatch 或原首个兼容容器错误；tap 用 no_safe_point 的 blocked/ambiguous/mixed；scroll 用 §4.3 的 no_safe_trajectory。认领后复用 target_changed 的 scope_blocked、trajectory_blocked、capability_changed、scroll_scope_changed 等。目标、前台、显示、层级错误保持原优先级。静态和重验各自保持原 P 回放与恢复入口。
- **预算**：原有可中断 150ms、至多第二帧的合格恢复不扩次数。新增循环在各轴线、各候选及有界遍历批次之间检查现有取消与预算。区分“可选扩展达到数量上限”与“请求超时/结构损坏”。前者只舍弃未评估的扩展，后者走原错误，禁止用部分扫描结果证明可派发。认领前无 work 时使用入口上下文和已有准入检查，不能先创建 work 来方便计算。
- **并发**：派发前撤权零输入，派发后撤权不宣称已撤回。主动作证据不全为 uncertain，即使随后观察到位移也不得补判 executed 或补发。没有内容位移可仍为 executed，保留原 effect 证据。静态计划、候选干跑和 Preview 不推进公共状态。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/device/types.go`、`internal/android/hierarchy.go` | RawNode 增加 HasDrawingOrder 与 DrawingOrder，读取现有 XML 的非负 int32 十进制，缺失/负数/溢出/非法为不可用，不污染其他能力或全局 EvidenceInvalid。0 为已知值。核查复制和测试建树 |
| `internal/observation/build.go` | 提供复用类名和布局推断的只读入口。不得改变 axis 发布值、树剪枝、身份键或 delta。用同一输入比较前后公开树 |
| 建议新增 `internal/engine/act_ref_evidence.go` | 按帧建立窗口索引、raw 父链、候选阻塞区域与豁免理由。使用既有 topology 和 source 映射，检查环、越界、截断、合成根和跨窗。返回不可变事实，禁用跨帧缓存 |
| `internal/engine/scroll.go`、可新增 `scroll_ref_plan.go` | 在 ref 分支进入原轴向委托之前调用决策。拆开“直接规划”和“委托/生成错误”。将投影、目标索引、请求、策略传入共用区间计算，复用原 provesSegment、几何与 duration。更新 revalidateScrollTarget，派发、settle、effect 继续用实际 fresh 容器和点段 |
| `internal/engine/scroll_overlay.go` | 候选过滤复用层级、遮罩与可行区间，保留原抽屉背景、前景排序、透明 HUD 与 miniPlayer 对照。不要循环调用候选生成器 |
| `internal/engine/tap_scope.go`、`act.go` | 在 planDirectTapRef 内、planCoextensiveTapChild 前增加同目标扩展。将点的遮挡校验放入搜索谓词。将原计划来源显式传到 resolveDirectTapScopeFrame，核查原点、固定载体、重选三个返回口 |
| `act_revalidation_policy.go`、`act_target_shared.go`、`act_rejection_diagnostics.go`、`act_recovery.go` | 检查 revalidatedPointOwner、chooseUnboundTapPlan、Tier 4、candidate executable 和新观察诊断。只对直接目标放宽。不要统一改低匹配层级或放宽文字、父链、身份和重新绑定 |
| 相关 `*_test.go` 与设备夹具 | 按 §8 先写正反对照。若现有夹具不能区分操作对象，增加独立的本地测试页，计数仅供测试，不引入生产控制接口 |
| `release/versions.json`、生成文件、文档 | 按 §6.5 和 §10 同步，不把提案写入正式文档 |

干跑与直接执行使用相同的纯判定，建议参数中区分 legacy、direct、candidate，candidate 只关闭递归诊断和委托。私有计划记录原目标来源、是否用了被动豁免或短距等必要事实。不要让 `selector=="ref"` 单独决定放宽，提升后的容器也可能带此 selector。旧测试直接构造零值计划应默认走旧路径。

### 6.2 配置与取值

| 项 | 取值与依据 |
| --- | --- |
| 窗口上限 | 沿用现有 64。多于上限不信任列表顺序，不截断后推断“没有遮挡” |
| 面板与覆盖 | 50% 复用实体面板多数面积，85% 复用同视口尺度。两者仅为本案几何判据，未经实机统计校准。等号计入，零面积不成立 |
| 额外搜索 | 原 3 线 + 最多 8 线，边界 128，新增带宽至少 16px。参考既有点击残余区域上限，避免按屏幕像素扫描 |
| 触摸预算 | §4.3 的原比例、最小行程、时长和边距。全部采用整数运算，先扩展到 int64 再乘除 |
| 被动证据 | 对外部独占路径核对 HasClickable、HasLongClick、HasScrollable、HasCheckable 均已知且为 false，Editable 为 false，非已知密码、非 context、无损坏/截断。合成根不作被动叶。夹具需显式构造 known false |

固定为引擎内部常量，不加配置开关、环境变量或调用方绕行参数。上限只作用于新增计算，保留旧有拓扑和时间预算。

### 6.3 日志与可观测性

沿用 act、tap plan、scroll plan、重验和派发日志的白名单事件与已有枚举。新分支证据通过单元测试检查私有计划和 fake 设备调用，实机检查夹具计数和公开结果。若现有 mode 有特定含义，不冒用 coextensive、rebind 或 transient_retry。无需新增公开策略标识。禁止输出树、命令、凭据、原始响应、输入、截图或异常正文。原始 drawing-order 不写日志、账本和公开 Node。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威 | Android 提供事实和执行输入，engine 决定目标与授权。HTTP/MCP/客户端不重试第二个动作 |
| STOP 和工作位 | 新树算法全部在状态锁外。冲突仍 busy，无队列、无新增租约、无交接延期 |
| 单向 O/P | 干跑零副作用，认领一次。相同 P 重放同结果，重验失败不恢复 O |
| 条件提交 | 新鲜帧仅 Preview，撤权、显示变化、期限失效或工作所有者改变不得发布迟到候选 |
| 事实分层 | 保持执行、观察、effect、会话和物理收尾分离，原始 Android 命令可能已发出 |
| 接入和隐私 | 无新增 nullable、JSON 字段、Node 或 delta.set 成员。日志、消息、清单无新增敏感数据 |

### 6.5 契约与文档影响

本案显式改变可观察的执行条件和小范围实际行程，选择递增共同契约以便调用方区分行为。按当前基线拟用头部版本，若已被占用，按新 HEAD 顺延并记录。仅改 `release/versions.json`，执行 `./scripts/generate-version.ps1` 与 `./scripts/generate-version.ps1 -Check`。不独立修改 MCP 文本格式版本。

同步 `docs/interface.md`、`architecture.md`、`integration.md`、`mcp.md` 的直接目标优先级、例外、方向、档位、三线扩展、被动判据、错误和重验。核对 `client.md`、`runbook.md`、`release.md`、README、工具说明及版本引用，按实际影响修改。旧“仅三线”“轴冲突必拒”“比例固定”仅保留适用范围。若工具文本变化导致目录指纹变化，重新生成并核对两端，不能手改指纹。正式文档只描述已落地部分。

## 7. 预期效果与能力边界

### 7.1 能治什么

可识别的抽屉背景覆盖、三线遗漏的侧向通道、短容器小档位、纵向容器临时横排内容、卡片外部被动文字竞争。在原目标可行时减少委托和额外 P。按 §8 逐项计数，不给未经采样的改善百分比。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 可见节点执行后页面未移动 | 可能到达边界、父控件拦截、应用忽略输入，swipe 标记不能保证方向与效果 |
| 抽屉外观相似但结构不同，两个透明面板竞争 | 没有可靠分支关系时仍可能拒绝。绘制顺序、面板比例和类别都不能完全推导触摸路由 |
| 被动文字实际有自定义触摸监听 | 无障碍能力可能不完整。允许弱证据会带来残余误投风险，计数反例失败不能以返回 executed 抵消 |
| 动画、窗口切换或新触摸层在重验后出现 | 采集与注入之间仍有时间差，不能保证原子命中 |
| 目标失效、两个同构目标无法区分、无有效空间 | 不放宽身份和真实竞争检查。小区域不同档位可同距，低于最小预算仍拒绝 |

### 7.3 成本

稳定路径新增设备 I/O、额外派发和新增日志事件目标均为 0。每帧索引空间随节点和窗口数线性增长。每个直接 scroll 最多 11 个不同正交坐标，按策略复用区间结果，禁止按像素遍历。候选干跑可能放大遍历成本，按本次帧复用索引、面板面积和关系结果，避免对每个叶重复算区域并集。以基线和新实现同夹具 benchmark 比较耗时、分配和最坏候选数，退化需给出原因，不能用放宽超时掩盖。

## 8. 验证计划

### 8.1 单元测试

先添加期望新行为的复现，保存基线失败的测试名与具体断言。不要先改实现再猜基线。每组正例检查原 ref 对应的 raw 目标、实际点段、派发次数与显示 ID；拒绝例检查阶段、原因、O、无第二次设备调用。下表编号作为验证记录索引。

| 用例 | 期望 |
| --- | --- |
| W1 私有字段 | XML 中缺失、0、正数、负数、溢出、非数字分别解码。相同树仅绘制顺序变化不改变公开树、delta、保号和动作身份 |
| W2 跨窗口 | 交换根顺序不改结论。低层全屏列表不挡上窗目标。高层、同层竞争、非矩形可触区、局部覆盖分别避让或拒绝。重复 ID、列表溢出、关联缺失不得触发低层豁免 |
| W3 同窗 | 原始兄弟顺序有效、相等、缺失、反向、不同父叶、公开包装剪掉、独立弹窗和多侧板。只在 §4.2 条件成立时豁免，反向明确证据胜过 DrawerLayout 形态 |
| S1 抽屉 | 复用 `TestScrollOverlayOccludedCandidatesExcluded/drawer_list` 原结构，补稳定重验和后观察，前景 half/down 派发一次且整段在列表，背景同请求零派发。另造拒绝保留原“不得推荐背景”的断言。顶栏候选只含前景并同步 executable |
| S2 背景与前景反例 | 真实嵌套子列表、双竞争面板、遮罩、顶栏、miniPlayer、空心 HUD、前序播放器和同视口栈。禁止将一般全屏重叠当背景。旧 `TestScrollSafeSpanFullyBlockedRejectedBeforeClaim` 保留真实全阻断反例 |
| S3 自适应搜索 | B 宽 1000，三条贯穿全高的独立阻塞条分别覆盖 x=250、500、750，保留宽侧带。旧三线失败，新段穿过剩余带。横滑交换轴。测试 15/16px、128/129 边界、最多 8 条、相同输入确定性、端点安全而中段被挡 |
| S4 行程 | 保留 `TestScrollAmountTravelTierThresholds` 对原公式的断言。新直接 ref 测 E=79/80、95/96、104/105、127/128、200、207/208、265/266；四方向、四时长、省略 page；补充线原比例优先于旧三线最小值。坐标和委托保持旧阈值 |
| S5 方向 | 将 `TestScrollRevalidateAxisConflictRejectsBeforeDispatch` 的横排文本变体改为原 ScrollView 执行，补真实失去 swipe/禁用/强方向冲突反例。覆盖 Issue #42 横条向下提升、向右直接、无外层拒绝、纵向短轮、无类名大容器和 25% 等号 |
| S6 重验 | 保留 `TestScrollDynamicSegmentConflictReplans`，加初始可用、新帧原线受阻仅补充线可用、仅短距可用、窗口层逆转、全部受阻。允许改段，禁止重验换列表。稳定时实际派发与 effect 绑定同一原目标 |
| T1 被动命中 | 在 `TestStaticTapPassiveRecoveryAndDryRun` 和 `TestActTapAmbiguousReportsNoSafePointAmbiguous` 结构上为外部被动路径补全已知 false，验证可点且 executable=true。保留原未知能力变体。基线 `act_tap_scope_test.go:48–57` 用布尔值填 HasClickable 等，false 时并不表示已知 false，不能全局改夹具造成误绿 |
| T2 真实交互 | 外部同深度按钮、浅层可点父节点包文字、长按、勾选、输入框、独立滚动、截断、异窗、遮罩、全覆盖子按钮，逐个检查避让或拒绝。只覆盖部分时应继续搜索。保留原有通过的九宫格和残余区域位置 |
| T3 重验 | 原被动外部文字保持、移走、变成独立按钮、仅原点被挡、全挡，覆盖原点/载体/无绑定重选/Tier 4。身份变弱且载体丢失不可放行。bubble=false 的直接目标可用，缺动作仍不提升 |
| X1 入口隔离 | 坐标、long_press、text 聚焦、submit_ref、委托和已重锚路径不继承新放宽。通过 HTTP 和 MCP 对同一夹具分别用独立会话或新 O/P 检查投影，不以重复 P 冒充第二入口执行 |
| X2 干跑与拒绝 | 候选真实直达结果与干跑一致。候选不认领、不发输入、不递归。静态拒绝保留 ready，允许同 O 新 P；重验失败消费 O，诊断不混用旧 ref。相同 P 回放不追加输入 |
| X3 并发与证据 | 可控暂停在静态、认领后重验、派发门前，分别触发 STOP、过期、换显示。零越权发布和派发。模拟已派发回执丢失、后观察失败和 effect 未知，验证不补发、不混淆结果。使用入口实际预算或可控时钟 |
| X4 成本 | 对大树、深包装、多候选、多条遮挡、边界溢出运行基准，记录预览次数、设备调用次数、额外轴线数与分配。损坏拓扑不挂起，不以不完整扫描放行 |

反向对照至少包含 S1、S3、S4、S5、T1 各一条先红后绿，以及 W2、T2、X3 的守卫对照。对基线已通过的保护测试，保留原断言或用等价独立夹具证明保护仍在。若结果与矩阵冲突，先查来源分派、旧规则覆盖和真实反例，不能批量翻转预期。

### 8.2 实机/系统级

**提案阶段未执行。** 实施主代理亲自执行。使用实施时有效的本机私有配置，不依赖起草时的密钥或会话。只操作受控测试页，优先在虚拟显示验证。若能安全获取同一夹具的旧版基线，在覆盖前记录对照；不能取得时明确缺少旧版实机对照，不回退安装。

1. 准备可重复的前景抽屉、背景列表、窄通道、短滚动区域、纵向横排内容和可点击卡片。允许同一测试页切换场景。夹具公开可观察的前景与背景滚动偏移、抽屉开闭、卡片与子按钮计数。每例重置初始状态，目标离边界足够远。不能依赖某个商业 App 的固定 ref。
2. 在干净实现提交执行下列构建、清单核验和安装步骤。签名、版本、source_commit、source_dirty=false、工具目录、大小及哈希均须通过。确认目标设备后使用其序列号。禁止卸载、清数据或绕过签名。打开控制 App 由其启动同包服务与手机 HTTP MCP，核对既有私有配置仍在、版本和模式正确。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
adb -s <目标序列号> install -r build/release/control.apk
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

3. 核验同提交的 Windows `build/mcp-probe.exe` 已替换，单独记录磁盘哈希。按[运行手册](../../../docs/runbook.md#6-windows-独立探针)核对端口和配置，避免覆盖已有转发。手机服务 18880、HTTP MCP 18882 分别转发至本机 18881、18883，若占用选空闲端口并同步私有配置。以下尖括号均为占位符。

```powershell
adb -s <目标序列号> forward tcp:18881 tcp:18880
adb -s <目标序列号> forward tcp:18883 tcp:18882
./build/mcp-probe.exe -transport http-remote -config '<私有探针配置路径>' `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

4. 独立探针要求 RESULT PASS。结束探针会话再跑变更行为，避免设备占用。按实际观察重新取 ref，以单个 P 执行动作，以结果和后观察/夹具计数分别判定。覆盖以下最小闭环。

| 场景 | 必须观察到的结果 |
| --- | --- |
| 抽屉前景 down/half，随后尝试背景 ref | 前景偏移沿预期改变，背景偏移不变，抽屉不关闭。背景仍公开时拒绝且两计数不变；若背景未公开，另用保留背景的受控夹具验证 |
| 三线全挡仍有侧带，短区域 step，纵向列表内横排 | 各一次独立操作。原目标沿请求方向移动，竞争对象不动，不能靠手工改坐标或换档通过 |
| 卡片与外部被动文字重叠 | 明确 tap 该卡片，卡片计数恰好加一，其他计数不变。同一 P 重读或重放不增加计数 |
| 全覆盖独立按钮、真实上层弹窗 | 指定底层目标零输入效果、计数全不变，检查错误阶段与恢复入口。部分遮挡另验原目标可避让时成功 |
| 稳定普通列表和普通按钮 | 保持原正常行为、无多余输入，结束测试会话并核对收尾 |

验收分别统计请求数、静态拒绝、重验拒绝、派发、正确目标效果、误操作、重复操作。上述可执行正例必须命中原对象，负例误操作与重复输入均为 0。只见 executed、缺少可观察计数或位移，记为缺证，不能判通过。设备离线、授权失效或夹具无法构造时记录未执行项与阻塞原因，不能用模拟测试冒充实机。结束后只移除本次创建的临时转发和临时配置。依赖 Agent 的配置与重连由用户处理。

### 8.3 记录

写入 `maintenance/verification/ref-intent-first-tap-scroll.md`。包括基线和实现提交、环境、脱敏命令、先红与回归结果、反向对照、实际耗时、正式文档审计结论、设备模式、夹具版本、逐例计数及失败项。分别记录手机覆盖、主机磁盘替换、独立进程和依赖方切换状态。不得保存密钥、原始树、截图、日志、响应正文或个人信息。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已确认的方向 | 显式 ref 优先，缺少完整几何证明但没有明确错误对象证据时允许在原目标内物理执行。先原目标后委托，保留错误引导 |
| 本稿建议的落实范围 | B+A。直接 tap 与 scroll 同步改静态、重验、干跑、诊断，版本与三项发布交付按前述范围。§4 数值和例外随整稿确认 |
| 原生动作 | 仅完成路线比较。独立执行链的开发、JAR 修改和设备端原生动作试验不在本案 |
| 流程例外 | 用户 2026-12-16 明确要求跳过本稿独立只读提案审阅。仅限提案审阅。实施时的独立只读正式文档审计、验证、确认和归档不豁免 |

### 9.2 未决

用户已在实施前确认整稿，覆盖无序侧抽屉的受限豁免、短区按最小行程执行和仅直接 ref 生效的边界。若实施中出现本案未覆盖的真实竞争，主代理在改判据前携脱敏证据返回讨论并重新确认。原生路线仅由用户另行决定是否立项，不阻塞本案。

## 10. 实施顺序

1. 获得整稿确认，核对 HEAD、工作树、版本和文件行号，确认后续只读正式文档审计安排。保留提案状态。先准备受控夹具和 §8 先红用例，记录已有拒绝与预期差异。
2. 实现私有 drawing-order 和按帧事实，先验证 W1–W3 及公开投影不变。夹具准备可与事实层工作并行。
3. 完成直接 scroll 的方向、背景排除、扩展轴线、短距、重验和干跑，按 S1–S6 验证。完成直接 tap 的被动路径、选点、重验和诊断，按 T1–T3 验证。两者共享事实和候选入口，合并时复核调用者隔离。
4. 做 X1–X4、反向对照和变更所涉回归。同步正式文档与版本生成，检查旧轴向、三线、档位、委托和动作能力表述。独立只读文档 subagent 审核所有涉及的 docs，等待结论，修正后复检，记录采纳情况。不得修改审计中的文件。
5. 代码和文档收敛后，由实施主代理亲自集中执行 `./scripts/test-nonengine.ps1` 与 `./scripts/test-engine.ps1`，等待完成，记录真实结果。不得委派、轮询或反复重跑碰结果。完成检查后先提交实现，提交说明注明文档审计结论及用户对本稿审阅的例外。实现提交前不修改提案状态。
6. 同一干净实现提交按 §8.2 构建核验并覆盖手机单 APK，保留私有数据。构建替换并核验 Windows 探针，双端口转发后独立验证手机 HTTP MCP，完成变更行为最小实机闭环。用户处理依赖方配置与重连。出现阻塞保留缺口，不虚报交付。
7. 填写 §8.3 记录，补 §11 与实现 hash，移动至 `maintenance/proposals/implemented/`，重写全部相对链接并检查。部分落地按部分实现标示，写明差异及原因。单独提交归档。

## 11. 实现结果

实现提交：`e503f75f5087816f2d5f8efe77e91bb6705b4d0d`。实现与验证记录见[同名记录](../../verification/ref-intent-first-tap-scroll.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1–4.2 帧内证据与层级 | `internal/android/hierarchy.go` 的 convert 和 `internal/device/types.go` 承接私有绘制顺序。`internal/engine/act_ref_evidence.go` 的 refFacts、windows、branches、panelAbove、passive 分类同帧冲突 |
| §4.3 滚动 | `scroll_ref_plan.go` 的 directAxis、extraAxes、planDirectScroll、refTravel 与 `scroll.go` 的 scrollSpansWithFacts、revalidateScrollTarget 共同执行，委托通过 planGuardedDelegate 隔离 |
| §4.4 点击 | `tap_scope.go` 的 bindDirectTap、planDirectTapRef、provesGuidancePointPassive 与 `act.go` 的 resolveDirectTapScopeFrame、revalidateCoextensiveChildFrame 约束原目标与委托 |
| §4.5–6 入口与诊断 | `act_target_shared.go`、`scroll_overlay.go`、`act_rejection_diagnostics.go` 同步干跑和拒绝证据。版本源生成 0.69.0/52/72，正式文档审计复检 CLEAN |
| §8、§10 交付 | 两份全量脚本通过，测试页 RefIntentActivity 在 Android 16 虚拟屏完成前后对照。手机单 APK 保数据覆盖，Windows 探针同提交替换，独立进程通过双端口验证手机 HTTP MCP |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 审阅 | 用户明确跳过提案只读审阅和独立实现审查。正式文档审计采纳 3 项，修正错误码与原因、弱轴委托优先级、双击空范围。与代码一致后复检通过 |
| 测试夹具 | 附带修正基线选择测试的纳秒精度差，原因是精确预算和发布使用两帧导致字节数不稳定。临时 overlay 先红，生产预算未改。弹窗夹具改为非模态以便同时公开底层目标 |
| 证据范围 | 未逐一穷举所有时序、嵌套深度与证据组合，按变化路径使用现有守卫、定向反例、全量回归及单机计数。X4 测局部静态规划，未测最坏峰值。具体覆盖与未测项见验证记录 §2、§4 |
| 独立能力与用户侧 | 不开发原生动作链，沿用 §3 选择。未切换依赖 Agent，按用户责任边界处理。保留原转发，未新建转发 |

---

## 附：本提案不改变的事项

- 单一执行权威、停止优先、单向 O/P、派发与回执的事实边界。
- 工具集合、请求格式、错误码集合、观察协议、固定 uiautomator 制品、App 私有数据和认证方式。
- 坐标工具授权语义、文本提交、长按、原有身份强度与独立收尾。
