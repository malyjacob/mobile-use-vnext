# 提案：将受控滚动重构为基于 `ACTION_DOWN` 起点锚定的 2D 轨迹规划与四级阻塞分级

状态：已实现（实现提交 `4a98fa1`，探针夹具修正 `2c6b9a3`，2026-12-19）。
基线提交：`5b13876b841667d91a45f7e5768f6e0398012290`（分支 `master`，`2026-12-19`）。
实现提交：`4a98fa1`。探针夹具修正提交：`2c6b9a3`。
适用范围：`act` 的 `scroll` 分支（含直接 `container.ref`、非滚动子项祖先提升、轴向不匹配回退、唯一内层委托及坐标 `container={x, y}`）的静态容器/轨迹规划、认领后重验、`overlapped_trajectory` 警告收窄、`blocking_refs` 诊断、候选遮罩过滤与 `scroll` 三帧位移判稳。
影响范围：`internal/engine` 的滚动规划、触摸证据、重验诊断、候选过滤、判稳与测试，独立测试 App `android-control/test-target/` 及其驱动，`release/versions.json` 与脚本生成的常量，§6.5 所列正式文档。生产控制 App 不手改 Java。
契约（`/api/*` 字段与 `contract_version`）：沿用现有字段、错误码和 `warning.code`，共同契约保持 `59`。调整滚动规划与重验判据、坐标竞争、`overlapped_trajectory` 和 `blocking_refs` 归因。计划发行 `0.83.0`，Android versionCode `87`。

本文函数、行号、常量与默认值以该基线为准。实现按最终源码重新核对了 §1.2、§6、§8 与版本源。见[设计备忘录](README.md)、[前序同窗重叠提案](../same-window-overlap-relaxation-and-warnings/proposal.md)和[现行接口](../../../../docs/interface.md#L323)。实现结果与限制见 §11 和验证记录。

---

## 0. 摘要

采用 R2。选定容器后，只在 `ACTION_DOWN` 判定遮挡，按容器的完整可用跨度计算手指行程。`MOVE/UP` 可穿过同窗或异窗遮挡，终点可出容器，必须留在目标显示的屏幕内。
L1 干净区与 L2 静默让位区共同选取最长可达行程，等长优先 L1。两者均达不到最低行程时才进入 L3，最小化起点风险并提示调用方。
所有入口共用规划器。重验守住原容器、梯队上限、可触范围、当前档位和风险来源。
历史信息流仅作问题证据。所有实机行为用例在隔离探针 App `com.mobileuse.probe` 中验收，另按发布流程核验控制 APK 和 Windows 独立探针。

---

## 1. 问题

### 1.1 现象与代价

**分诊为取舍，附带现行契约偏差的修复。** [现行规则](../../../../docs/interface.md#L419)主动要求在连续区间内规划轨迹，解除该限制会改变准入、派发坐标和重验语义。坐标拒绝丢失真实原因、目标作用域带空 `scope_ref` 等偏差单独写先红用例，不能借规则调整掩盖。

历史样本来自 OnePlus PKR110、Android 16、虚拟屏 `1264×2780 @ 560dpi`。网易云音乐首页主列表 `n30` 的公开矩形为 `[0,304,1264,2591)`，高 2287px，请求 `down/page`。

| 样本 | 影响纵向中心线的区段（y，半开） | 旧最长空段 | 按旧公式复算手指行程 | 原记录的页面位移 |
| --- | --- | ---: | ---: | ---: |
| 首屏 `O6780_328` | 顶栏切入 304–322，轮播 360–976、1242–1932，播放条 2419–2591 | 487px | 234px | 199px |
| 次屏 `O6780_335` | 轮播 312–963、1190–1482、1734–2385，播放条 2419–2591 | 252px | 121px | 222px |

完整跨度的 `page` 目标为 `floor((2287−2×228)×60/100)=1098px`。仅考虑表中障碍，首屏 `y=2000→902`、次屏 `y=1650→552` 均可在 `x=632` 从干净处起手。两例只说明几何可行性，实际选点由 §4.3 决定。手指行程、列表位移和 `effect` 分开记录。

另有一次 `BACK` 后的拒绝。未纳入版本控制的本地报告 `.state/neteasemusic_scroll_no_safe_trajectory_report.md`（不入库）记载，调用 `#15` 用 `O6780_257` 返回 `422 no_safe_trajectory(trajectory_blocked)`，`blocking_refs=[n104,n106,n110]`，未列候选。`#16` 重新观察，`#17` 检查原目标，`#18` 用 `O6780_258` 裸滑 `y=1800→800` 成功。顶栏仅切入 18px，单独不足以解释整块拒绝。两次动作来自不同观察，无法还原拒绝帧的全部掩码。无主窗口覆盖是可构造的解释之一，未证实当时发生了空区域回退。

### 1.2 证据链

按独立代码通路逐项取证（均基于基线提交 `5b13876b841667d91a45f7e5768f6e0398012290`）：

1. **通路 A：整段闭线段无阻假设与碎片化行程计算**
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L441-L455)：`scrollSpansWithFacts` 将全部 `f.masks` 与非豁免滚动容器沿单一正交轴线的区间全部扣除，输出被切碎的 `space.spans`。
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L504-L538)：`provesPoint` 要求点落在 `clipped ∩ space.public ∩ screen` 且命中某条安全区间；`provesSegment` 要求**整条闭线段 `[start, end]`** 完整落入同一条连续区间。
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L575-L603)、[internal/engine/scroll.go](../../../../internal/engine/scroll.go#L631-L675) 与 [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L905-L918)：`planScrollAxes` 只取 `longestSpan`，用**该碎片区间的长度**调用 `scrollGeometryTravel` / `refTravel` 计算 `travel` 并居中展开，强制 `insideScrollRect(end, rect)`（终点必须留在碎片与容器矩形内）。
   - [internal/engine/ref_overlap_scroll.go](../../../../internal/engine/ref_overlap_scroll.go#L37-L106)：即便进入 L3，`planOverlapScroll` 仍遍历扣除全部 `F_hard` 后的碎片 `space.spans`、要求 `space.provesSegment(a, b, clipped, screen)`，并把与**整条线段**相交的 `L_partial`（`scrollSegmentHit(a, b)`，`#L10-L17`）全部计入评分、`partialSigs` 与 `overlapped_trajectory` 警告。

2. **通路 B：子级与外部滚动容器缺少方向区分**
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L349-L432)：`scrollSpansWithFacts` 遍历整棵公开树，除 `want`、祖先、`coextensive`（$\ge 85\%$ 双向重合）与背景 `f.background[scope]` 外，**所有其余 `isScrollContainer(node)` 及其全部子节点**一律追加到 `blocked`（`#L408-L410`），**从未检查 `node.Axis` 或 `scrollContainerAxisCompatible`**，在 L1/L2/L3 全程不可让位。
   - [internal/engine/act_ref_evidence.go](../../../../internal/engine/act_ref_evidence.go#L305)：`hard = hard || full != f.base && full.Intersect(f.base) == full || scroll && isScrollContainer(node) && full.Intersect(f.base) != f.base`。该行把全部外部非完全包围滚动容器（哪怕像 `n104` 仅重叠 `18px`）强制塞进 `f.hard`，永远无法进入 `f.partial`。
   - [internal/observation/build.go:645–749](../../../../internal/observation/build.go#L645-L749) 优先采用子项布局，随后才看类名。[既有测试](../../../../internal/observation/scroll_axis_test.go#L128-L140)中 `HorizontalScrollView` 可投影为 `axis=y`。[directAxis](../../../../internal/engine/scroll_ref_plan.go#L11-L47) 也专门处理显式 ref 的布局冲突。仅凭一个相反轴就判定子容器可静默让位，会漏掉类名支持请求轴的情形。

3. **通路 C：入口能力与坐标拒绝**
   - [internal/engine/scroll_ref_plan.go](../../../../internal/engine/scroll_ref_plan.go#L169-L210)：外层循环先跑完 L1 的 `minimum=false` 与 `minimum=true`，再跑 L2；且 `#L190`（`if minimum && (!direct || selector != "ref") { break }`）与 `#L198`（`if direct && selector == "ref"` 才调 `extraAxes`）限制了坐标滚动、祖先提升、轴向回退与内层委托的多轴和短段兜底能力（对应旧单测 [internal/engine/ref_overlap_test.go](../../../../internal/engine/ref_overlap_test.go#L366-L382) `TestScrollOverlapCoordinateDoesNotUseMinimumTravel`）。
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L1212-L1336)：`resolveScrollPointPlan` 存在四处缺陷：① 未像 [internal/engine/point.go](../../../../internal/engine/point.go#L150) 那样调用 [internal/engine/point_window.go](../../../../internal/engine/point_window.go#L17-L47) 的 `coordinateWindow`，遗漏了前序提案承诺的跨窗同层最高窗竞争 `422 ambiguous_point(competing_targets)` 与窗口溢出/损坏快速 `503 hierarchy_unavailable`；② `#L1239` 仅在 `len(selection.owners) == 1` 时走 `scrollRoleAncestors`，当多个非同链最内层容器全轴不兼容（如主纵列表里的横滑卡片与外部同窗全屏横滑壳重叠）时直接掉入 `#L1268` 报 `422 axis_mismatch`；③ `#L1274`、`#L1309` 传 `direct=false` 禁用补线与最小行程；④ `#L1335` 全部候选规划失败时丢弃所有失败 `reason`（`insufficient_travel` 被吞成 `trajectory_blocked`）与 `blocking_refs`，固定返回空 `scope_ref` 错误。
   - [scrollPointHits](../../../../internal/engine/scroll_touch_layers.go#L38-L82) 在收集命中后立即归约拥有者和前景。新增窗口过滤必须放在归约之前，否则被剔除的节点已参与决策。[coordinateWindow](../../../../internal/engine/point_window.go#L17-L47) 区分清单未知、已知但无覆盖窗口、唯一最高窗及同层竞争。
   - [refEvidence.windows](../../../../internal/engine/act_ref_evidence.go#L40-L65) 遇到目标缺少窗口 ID 或该 ID 不在层级表时直接返回。[newTouchLayers](../../../../internal/engine/act_touch_layers.go#L26-L42) 只验证清单本身。已知清单仅列窗口 8 而目标自报窗口 7 时，无法据此构建实际起点的异窗掩码。所有真实容器入口都要补关联校验。

4. **通路 D：诊断、重验与判稳**
   - [直接 ref 早退](../../../../internal/engine/scroll.go#L1062-L1069)按 L3 硬掩码判拒，却交给 [scrollMaskFailure](../../../../internal/engine/scroll_ref_plan.go#L142-L155) 遍历全量 `masks` 并跳过无主项。另一路 [逐线收集](../../../../internal/engine/scroll.go#L442-L452) 也把任意擦线对象列作来源。若再由 [候选过滤](../../../../internal/engine/scroll_overlay.go#L478-L503) 全部剔除，返回中同样可能没有 `candidates`。
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L1909-L1937) 与 [internal/engine/ref_overlap_scroll.go](../../../../internal/engine/ref_overlap_scroll.go#L18-L36)：重验依赖 `scrollSpansWithFacts` + `space.provesSegment` + `facts.supportsPrior` + 整段 `acceptSegment`。
   - [internal/engine/scroll_overlay.go](../../../../internal/engine/scroll_overlay.go#L330-L476)：候选过滤在 `#L330` 复用 `planDirectScroll`，但 `#L382-L450` 的 `masksBlockScrollAxes` 仍写死 3 轴线与 `scrollSpansWithFacts` 整段交集。
   - [唯一内层委托](../../../../internal/engine/scroll.go#L1424-L1434) 在布尔过滤通过后另作规划。若非交互实体面板的可交互子项只占面板一半，过滤时存在别处可行起点，不保证重新选出的点避开面板空白处。须把委托实际需要的合成硬遮罩带入选点。
   - [internal/engine/settle_gesture.go](../../../../internal/engine/settle_gesture.go#L396-L403)、[internal/engine/settle_gesture.go](../../../../internal/engine/settle_gesture.go#L826-L980)：`scroll` 三帧连续位移稳定判定中，帧 A/B 调用的 `gestureScrollAxisUsable`（`#L826-L847`）、帧 C 调用的 `gesturePathAtC`（`#L910-L937`）与 `gestureMarginAtC`/`gesturePathBlockMargin`（`#L859-L879`、`#L942-L980`）仍调用 `scrollSafeSpansAt`、`provesSegment`、`planScrollOnAxes` 并对全部 `Scrollable` 节点检查整条闭线段碰撞。 同一函数的 [无相交分支](../../../../internal/engine/settle_gesture.go#L942-L956) 返回 `(false,0,true)`，而[调用点](../../../../internal/engine/settle_gesture.go#L869-L877) 会把 0 纳入余量最小值。只换成起点参数仍会误判。
   - [internal/engine/scroll.go](../../../../internal/engine/scroll.go#L720-L740)：`scrollContainerAxisCompatible(obs, view, node, direction)` 在 `obs == nil` 时直接返回 `true`（跳过嵌套正交扁平条带守卫），重验与纯 `view` 规划路径无法直接复用。
   - [internal/engine/act_rejection_diagnostics.go](../../../../internal/engine/act_rejection_diagnostics.go#L157-L186)：`rejectedScrollBlockingRefs` 仍依赖 `scrollMaskFailure` 拼接阻塞引用。
   - [overlapSignature](../../../../internal/engine/ref_overlap.go#L17-L27) 无内外关系与绘制前景标记。[sameScrollScope](../../../../internal/engine/scroll.go#L1724-L1755) 比较原始框，单矩形本窗裁剪另在 [refEvidence.windows](../../../../internal/engine/act_ref_evidence.go#L40-L65) 完成。解除原终点限制后，必须单独处理新帧有效跨度骤减。

### 1.3 为什么直觉会出错

1. 仅豁免横向轮播仍会让中段的 FAB 或同轴列表压缩整次行程。拆开“哪里可以起手”和“手指要移动多远”可以同时解决两类切割。
2. 只在满额时跨梯队比较也会发生档位倒挂。设全屏 `1080×2000 @ 320dpi`，`down`，`y=[0,96)` 干净、`[96,960)` 为正交子轮播、`[960,2000)` 为前景硬遮挡，三者均全宽。`half` 可经 L2 滑 480px，`page` 目标 960px，实际最多 959px。若先接受 L1 次优并取内缩点，可能只滑 87px。硬遮挡下移 1px 又可滑满 960px。修订后的四档应为 `240/480/959/959px`，边界下移 1px 后为 `240/480/960/960px`。这是纯几何反例。
3. 同类名、同能力、无资源 ID 的两个列表，可能分别是内部卡片和外部前景。重验只比较旧轻量签名会把两者相互替代。
4. 坐标在局部高层窗上时，底层大列表可能仍能在别处起手。须先解决选择点的窗口归属，再在绑定的容器内找起点。

---

## 2. 目标与非目标

**目标**

- 在 §1.1 两个同构布局上，以 L1 规划完整的 1098px 手指行程。在零缝隙、非同视口正交子轮播密排时允许 L2 满额起手。
- 同一已解析容器、方向、档位、帧、准入遮罩和梯队上限产生一致的规划结果。保留各入口的容器身份选择规则。重验只在原容器内重选。
- 对干净常规列表，原居中点满足新软偏好且原档位可执行时，保留原居中对称坐标。屏边偏好改变选点、原无解或触发最短行程时，按新规则显式测试。
- 拒绝时区分几何、遮挡、轴向和证据错误。静态警告、静态诊断和认领后诊断各用所属观察的 ref。

**非目标**

- 不修改控制 App 的窗口采集与注入逻辑，不引入无障碍滚动动作、第二条输入通道、新请求参数或自动补滑。测试 APK 可新增 Java 夹具。
- 不修改 `tap`、`long_press`、`text`、`double_tap`、`pinch`、原始 `swipe`、`key` 或 `computeScrollEffect`。不改变会话、STOP、O/P、工作位或日志白名单。
- 不以第三方 App、个人账号、在线内容或一次转场复现作为验收条件。

---

## 3. 路线对比

| 路线 | 做法与代价 | 失败模式 |
| --- | --- | --- |
| R1 保留整段证明，仅豁免正交子滚动 | 改动较小，可单独修诊断 | 中间的硬遮挡仍切割行程，短滚轮仍需单独规则 |
| **R2 起点锚定，选定** | Go 引擎改规划、重验、诊断和判稳，独立测试 App 增加可计数场景 | 起手后的实际事件分发、容器是否消费和位移量无法仅凭几何保证。预算超限时可能错过窄缝 |
| R3 在 R2 上同时修改控制 App 窗口采集 | 需跨端修改和额外的全入口窗口回归 | 没有拒绝帧的完整窗口证据，可能改动与本现象无关的规则 |

选择 R2。继续沿用真实单指滑动和现有 `effect`。若以后取得窗口空区域造成错误遮挡的独立证据，再单独分诊 R3。

---

## 4. 判据

**用户指定的前提**。受控单指滚动按 `ACTION_DOWN` 锚定触摸归属。选择点的窗口门禁与真实起点的硬禁区都要检查。按下后，`MOVE/UP` 经过同窗控件、子滚动容器、异窗遮罩或越出本窗可触区均不触发硬拒、升级、警告或重验失败。终点仅有屏内硬约束。§7.2 记录平台例外，不据此恢复整段禁行。

### 4.1 几何边界、目标行程与物理屏幕边缘手势带

对任一选定滚动容器 $T$，其可用矩形沿用既有定义：
$$R_T = \text{rawBounds}(T) \cap \text{publicBounds}(T) \cap \text{screen} \cap \text{windowTouchable}(T)$$
其中单矩形本窗可触区域裁剪沿用 `refFacts`（[internal/engine/act_ref_evidence.go](../../../../internal/engine/act_ref_evidence.go#L50-L55)），$R_T$ 为空直接拒绝（对已选定、无可用几何的直接目标报 `422 invalid_target(no_geometry)`，祖先按原入口无几何规则处理）。

1. **物理屏幕边缘安全内区 $S_{\text{interior}}$（软优先避让，保护 `ACTION_DOWN`）**：
   - 设 `screen = capture.Display.Bounds()`，`shortSide = min(screen.Width(), screen.Height())`，`density = capture.Display.Density`。
   - 边缘留白像素 `edge`（纯整数运算）：
     - 若 `density > 0`：`edge = max(24, density * 32 / 160)`（即 `32dp` 向下取整，下限 `24px`；例如 `560dpi → 112px`、`440dpi → 88px`、`320dpi → 64px`）；
     - 若 `density <= 0`（无密度信息或历史夹具）：`edge = max(24, shortSide / 20)`（例如 `1080×2400 → 54px`）；
     - 统一封顶：`edge = min(edge, shortSide / 6)`，确保低分辨率测试屏不会把内区裁空。
   - 安全内区定义为半开矩形：
     $$S_{\text{interior}} = [\text{screen.Left} + \text{edge},\; \text{screen.Right} - \text{edge}) \times [\text{screen.Top} + \text{edge},\; \text{screen.Bottom} - \text{edge})$$
   - 标记 `inScreenSafe(start) = !S_interior.Empty() && S_interior.Contains(start.X, start.Y)`。**该约束永不导致硬拒绝**：若目标容器本身贴紧屏幕边缘导致安全内区无可行起点，允许退化使用 $R_T$ 内其余点。

2. **目标行程 $D_{\text{target}}$ 与最小行程 $D_{\min}$**：
   - 令容器沿请求滚动轴的完整跨度为 $L_T = R_T.\text{Height}()$（`up`/`down`）或 $L_T = R_T.\text{Width}()$（`left`/`right`）。
   - 档位比例与最小行程沿用既有常量：
     - `step`：`pct = 15`，$D_{\min} = 32$，`duration = 500ms`；
     - `half`：`pct = 30`，$D_{\min} = 48$，`duration = 450ms`；
     - `page`（默认）：`pct = 60`，$D_{\min} = 48$，`duration = 400ms`；
     - `full`：`pct = 85`，$D_{\min} = 48$，`duration = 300ms`。
   - 计算公式（纯整数）：
     - 当 $L_T \ge 240$ 时：`usable = L_T - 2 * (L_T / 10)`（与原 `scrollTravelForExtent` 像素级一致）；
     - 当 $L_T < 240$ 时：`usable = L_T * 80 / 100`；
     - $D_{\text{target}} = \max\big(D_{\min},\; \lfloor \text{usable} \times \text{pct} / 100 \rfloor\big)$。

3. **起终点边界、几何可行起手区 $R_{\text{geom}}$ 与理想居中对称起点**：
   - 起点 `start = (sx, sy)` 必须满足 `R_T.Contains(sx, sy)`（半开区间）。
   - 沿 `direction` 到 `screen` 边界（半开区间 `[Left, Right) × [Top, Bottom)`，最大有效像素为 `Right - 1` / `Bottom - 1`）的最大物理可滑距离：
     - `down`（手指上滑，`Y` 减小）：`maxDist = sy - screen.Top`；
     - `up`（手指下滑，`Y` 增大）：`maxDist = (screen.Bottom - 1) - sy`；
     - `right`（手指左滑，`X` 减小）：`maxDist = sx - screen.Left`；
     - `left`（手指右滑，`X` 增大）：`maxDist = (screen.Right - 1) - sx`。
   - **几何可行起手区 $R_{\text{geom}}$**：定义为满足 `distToScreenEdge(p, dir) >= D_min` 的全部 $R_T$ 像素子矩形（半开区间精确裁剪）：
     - `down`：`Top = max(R_T.Top, screen.Top + D_min)`；
     - `up`：`Bottom = min(R_T.Bottom, screen.Bottom - D_min)`；
     - `right`：`Left = max(R_T.Left, screen.Left + D_min)`；
     - `left`：`Right = min(R_T.Right, screen.Right - D_min)`。
   - **先算 `R_geom`，再判断外部硬覆盖**。外部硬掩码并集覆盖整个非空 `R_T` 时，保留整体遮挡优先级，报 `trajectory_blocked`，停止该目标所在分支的回退，独立分支按 §4.4 处理。诊断用 `R_geom`，仅当它为空时用 `R_T`。直接 ref 原有轴不兼容且整体遮挡的错误优先级见 §4.4。
   - 其余情形中 `R_geom` 为空报 `insufficient_travel`，非空但允许梯队无解报 `trajectory_blocked`。静态为 `422 no_safe_trajectory`，认领后轨迹不再可用按 §4.5。网格只搜索 `R_geom`，目标行程和理想点仍按 `R_T` 计算。
   - 实际可达行程 $D_{\text{avail}}(\text{start}) = \min(D_{\text{target}}, \text{maxDist})$；终点 `end` 沿该轴偏移 $D_{\text{avail}}$，**只要求 `screen.Contains(end.X, end.Y)`，允许落在 $R_T$ 之外**；同时记录 `endInContainer = R_T.Contains(end.X, end.Y)` 作为同行程优选 tiebreaker。
   - **理想居中对称起点 `(idealX, idealY)`**（纯整数，与既有 `scrollGeometryTravel` 逐像素一致）：
     - 非滚轴中心：`idealOffAxis = orthStart + (orthEnd - orthStart)/2`；
     - 滚轴中点与对称端点：`mid = axisStart + (axisEnd - axisStart)/2`、`low = mid - D_target/2`、`high = low + D_target`；`down`/`right` 取 `idealAxis = high`，`up`/`left` 取 `idealAxis = low`。

### 4.2 起点集合与方向证据

**先校验数据。** 生产静态、重验和判稳视图均先通过 [ensureTapViewTopology](../../../../internal/engine/tap_scope.go#L494-L519)。非 context 节点缺来源、越界、重复映射等按 [checkTapSourceMapping](../../../../internal/engine/tap_scope.go#L370-L425) 处理，不能用 L3 掩盖证据损坏。仅诊断路径允许无来源的几何候选参与遮罩筛选，不能由此授权派发。

**已知窗口清单必须能关联实际容器。** 先验证清单未损坏、未溢出、ID 非负且唯一。按 §4.4 过滤坐标命中后，凡进入实际规划的容器（含直接 ref、祖先、内层委托和重验匹配者），若 `WindowListKnown`，必须有 `HasWindowID` 且在本帧清单唯一命中。缺失或无法关联返回 `503 hierarchy_unavailable`，不能跳过后另选容器。仅用于诊断的候选不能关联时不据此声明可执行，判稳证据不足回退严格比较。清单未知保留兼容路径。静态已知而新帧未知及已证换窗的处理见 §4.5。

#### 外部对象

先按 [refFacts](../../../../internal/engine/act_ref_evidence.go#L214-L314) 保留本窗裁剪、异窗硬掩码、分叉层序、抽屉与背景证据。排除自身、祖先、后代、context 和无交互的外部对象。交互判据沿用 `isTouchInteractive || isScrollContainer || rawTouchBlocker`。已证背景仍为 `soft`，背景的子孙分别证明，抽屉保护优先于兄弟推定。

记 `R_B` 为外部对象公开框裁到屏幕及适用的本窗可触框，先按完整 `R_B` 判关系，再裁到 `R_T`。仅考虑有正面积交集者，依次归入下表首个匹配行。

| 集合 | 判据 | 起点处置 |
| --- | --- | --- |
| 外部硬禁区 `F_ext` | 同层或更高异窗可触区、§4.5 明确用于准入的合成遮罩、无法证明 [sameWindow](../../../../internal/engine/ref_overlap.go#L44-L52) 的外部阻塞者、禁用/受保护/密码外部对象、`panelAbove` 证明的 DrawerLayout 实体抽屉（整块保护）、`R_B` 为 `R_T` 严格真子集的外部小控件 `L_inner` | 永不允许 |
| 完全包围层 `E` | 剩余同窗对象中 `R_B` 包含整个 `R_T`，含等大与外部滚动壳 | L2 起静默让位，重验检查 E 签名 |
| 局部前景同轴滚动 `F_ext` | 剩余局部对象中，`isScrollContainer(B)`、`source == orderDrawing` 和明确支持请求轴三个条件同时成立。最后一项指公开轴支持请求方向（含 `both`）或类名支持请求轴 | 永不允许。目标没有通过其自身子树接管这个独立前景列表的依据 |
| 其余局部遮挡 `L_partial` | 剩余同窗局部对象，含正交顶栏、无明确绘制前景证据的局部滚动兄弟 | L3 可起手，附警告 |

基线 [第305行](../../../../internal/engine/act_ref_evidence.go#L305) 对非完全包围外部滚动的统一硬归类改成上述方向判据。先生成通用掩码，再由滚动专属函数按方向将符合条件的局部对象移入 `F_ext`，对同一对象只计一次。直接目标早退、坐标主容器、祖先、委托、候选、重验、诊断及判稳都使用同一份按方向分类的证据。普通点操作继续使用原分类。

#### 子滚动容器

遍历目标整个公开子树。先对目标和后代各取 `publicBounds ∩ screen`，再调用 [isCoextensiveRect](../../../../internal/engine/act_target_shared.go#L489-L503) 判定交集宽和高是否分别达到双方对应边的 85%。不能先裁到 `R_T`。同视口只豁免该节点，继续下钻。非滚动后代不继承父滚动框的禁区，越界文案也不扩大父框。

对其余 [isScrollContainer](../../../../internal/engine/scroll.go#L709-L713) 节点取 `R_C = publicBounds(C) ∩ screen ∩ R_T`。有正面积才贡献自身矩形。所有分支都继续检查子孙，包含 `y → x → y`。设 `axis` 为公开轴，`hint` 为 `observation.ScrollClassAxis(raw.ClassName)`，按下列顺序匹配。

| 证据 | 分类 | 起点处置 |
| --- | --- | --- |
| 公开轴支持请求方向或为 `both` | `C_same` | 硬禁区 |
| 公开轴相反，但类名支持请求轴 | `C_unknown`（方向冲突） | L3，不能静默放行 |
| 公开轴相反，类名也相反或无方向 | `C_ortho` | L2 起静默让位 |
| 公开轴为空，类名给出方向 | 同轴 `C_same`，正交 `C_ortho` | 分别按硬禁区、L2 处理 |
| 二者均未知，命中嵌套扁平条带判据 | `C_ortho` | L2，属于形态推断 |
| 其余未知 | `C_unknown` | L3 |

把 [scrollContainerAxisCompatible](../../../../internal/engine/scroll.go#L720-L765) 的屏幕来源统一为 `view.capture.Display.Bounds()`。未知轴且存在最近非同视口滚动祖先时，正交跨度至少为请求跨度两倍、请求跨度严格小于屏幕与该祖先请求跨度较大值的 25% 才算扁平条带。沿用非正方形屏幕的实际方向。这里的子级分类只用于起点避让，不扩散显式 `directAxis` 的选容器特权。

`F_hard = F_ext ∪ C_same`。`l3Risks` 为带来源标签的 `L_partial` 和 `C_unknown` 的合集。后者用 `R_C`、公开节点、遍历序及 `orderUnknown` 构造，`sameAction=true`。保留所有节点身份，重叠计数按节点，覆盖面积按并集。

### 4.3 四级梯队与三阶段调度

| 起点的最低等级 | 条件（从上到下优先检查硬禁区） | 静态结果 |
| --- | --- | --- |
| 禁止 | 命中 `F_hard` 或不在 `R_geom` | 排除该点 |
| L3 | 其余点命中任一 `l3Risks` | `overlapped_trajectory` |
| L2 | 其余点命中 `E` 或 `C_ortho` | 静默 |
| L1 | 其余点，含仅有 `soft` 的背景 | 静默 |

1. **阶段一，良性区。** 同时比较允许的 L1、L2 点，实际行程长者胜，等长优先 L1。L1 满额可以结束良性区搜索，须先完成同档消歧。L1 次优、避开 `soft` 的次优点均不能抢在更长的良性方案前面。
2. **阶段二，风险区。** 仅当前一阶段没有任何达到 `D_min` 的点、且 `maxLevel=L3` 时进入。按起点命中的风险三元组 `(drawing, sameAction, total)` 从小到大作字典序比较，风险相同时实际行程长者胜。`drawing` 计 `orderDrawing`，`sameAction` 计 [overlapSameAction(..., ActionSwipe)](../../../../internal/engine/ref_overlap.go#L78-L93)，`total` 计全部命中对象。每个 `C_unknown` 贡献 `(0,1,1)`。绝不为增加行程从可行的良性区进入 L3。
3. **阶段三，L4。** 允许梯队都没有可行点时拒绝。L4 表示在现行搜索预算内无可用方案。直接目标是否允许内层委托见 §4.4。

同等级、同风险且同行程的候选按以下顺序消歧。① L1 无 `soft` 命中优先。② 起点在 `S_interior` 内优先。③ 终点在 `R_T` 内优先。④ 原安全块短边至少 16px 优先。⑤ 与闭线段相交的 `F_hard`、`C_ortho` 和 `l3Risks` 矩形数较少者优先，排除恒包含起点的 `E`。⑥ 原安全块面积大者优先。⑦ 到理想起点的距离平方更小优先，再按 `(start.Y,start.X)` 升序。④至⑥按 §5.2 产生的块代表点比较，路径相交只作软偏好。不得据此拒绝、降低行程、改变梯队或纳入签名与警告。

### 4.4 跨入口统一与坐标选择

1. **跨入口统一**：一旦容器 $T$ 解析完成，以下 5 条路径**全部调用同一套 2D `ACTION_DOWN` 起点规划器与四级梯队**，取消补线与最短行程的入口差异：
   - 直接 `scroll(container={ref: T})`（`scroll_direct` / `scroll_coextensive`）；
   - 非滚动子项祖先提升（`scroll_ancestor_lift`）；
   - 轴向不匹配向上回退（`scroll_axis_fallback`）；
   - 唯一内层兼容滚动容器委托（`scroll_inner_fallback`）；
   - 坐标 `scroll(container={x, y})`（`scroll_point_innermost` / `scroll_point_fallback` / `scroll_point_disambiguated`）。
   - `directAxis`（显式直接 `ref` 在布局轴向冲突时结合类名与非扁平形态先试原容器）维持既有适用边界，不向坐标或非直接入口扩散。
2. **ref 绑定顺序**。沿用 [现行四路解析](../../../../docs/interface.md#L421-L422)。显式滚动目标被外部硬层整体覆盖时禁止越过该目标回退或收集候选，显式 ref 原方向不兼容且 `directAxis` 不允许时保留 `axis_mismatch`，其余报 `no_safe_trajectory(trajectory_blocked)`。外部未盖死且目标兼容时，原容器先完整尝试 L1/L2 与 L3，失败才按原条件尝试唯一兼容非同视口内层。被 `C_same` 封死可触发委托或候选，`C_unknown` 有合法 L3 点时不提前委托。布局冲突特试、轴向回退、最近祖先失效、包装壳下探的 50% 与候选顺序保持 [既有入口](../../../../internal/engine/scroll.go#L1070-L1210)。
   - **祖先回退以分支为界。** 非滚动子项提升、缺动作提升和轴失配回退中，逐个检查进入规划的兼容祖先。若某个祖先被外部硬层整体覆盖，立即以它的真实 ref 返回 `422 no_safe_trajectory(trajectory_blocked, scope=target)`，优先于先前普通轨迹失败。不得继续尝试更外层、下探内层或建议被挡分支的替代目标。未进入规划的轴失配祖先按原规则跳过。普通轨迹失败仍可继续，既有最近祖先无效的拒绝不变。
   - **内层委托。** 每个备选子容器独立检查。外部整体硬覆盖使该备选不可执行，不能通过它再向上回退。其余候选独立参与唯一性判断。无可委托者保留原入口的错误优先级。
3. **坐标的窗口门禁**。先校验 `inScreen`，屏外报 `422 invalid_coordinates`。在有效视图上调用 `coordinateWindow`，溢出（超过 64 窗）、损坏或重复 ID 报 `503 hierarchy_unavailable`，最高层同点多窗报 `422 ambiguous_point(competing_targets, scope=point)`。收集实际包含选择点且可滚动的命中，先过滤窗口，再从有效命中重算 `hasInner/owners/front`。不复用过滤前的归约结果。
   - 完全无命中报 `422 invalid_target(no_scroll_container)`，保留页面候选过滤。清单未知沿用兼容路径，不能据此推定谁在前。
   - 清单已知、有几何命中却无覆盖窗口，或已知唯一最高窗但所有可信命中均属其他窗口，报 `422 no_safe_trajectory(trajectory_blocked, scope=point)`。局部高层窗即使没有可滚动节点，也不能把选择点移出窗口去滚动下层列表。
   - 有唯一最高窗时，仅允许有效 `HasWindowID` 且 `WindowID==topID`、选择点在有效裁剪框中的命中及其同窗祖先。命中节点缺窗口身份或其 ID 在已知清单中查无记录时，不能用 map 零值推定低层。若无有效最高窗命中且仍有无法关联的命中，报 `503 hierarchy_unavailable`。若所有命中均可关联却在可触区裁剪后无有效最高窗命中，按选择点被挡处理。有有效最高窗命中时丢弃无法关联者。
4. **选择分支**。最内层归约先于轴筛选。单一拥有者先检查 `externalHardDenied`，硬覆盖时以该目标报拒，禁止逃逸到祖先。依次尝试兼容的自身及由近到远的兼容祖先，祖先必须 `isScrollContainer`、有效裁剪框包含选择点并符合上述窗口边界。任何实际进入规划的祖先被整体硬覆盖时均截断该分支，不再上行。
   - 多拥有者首先只取直接兼容者。仅当直接兼容集合为空时，计算至少两个拥有者共享的滚动祖先。每条分支从最内层向上走，遇共享祖先即停，分支起点或进入规划的兼容祖先被整体硬覆盖时截断本支，记录截断目标，其他分支继续。沿途使用同一祖先筛选条件，保留每个分支首个成功规划的非共享祖先。已尝试但失败的候选另记入失败集，不能因没有成功者而误报轴失配。
   - `front` 属于有效拥有者且兼容时优先尝试，成功不附竞争警告。失败不重复规划。其余多分支候选按裁剪面积升序、中心到选择点距离平方升序、公开遍历序降序择优。`refFacts==nil` 按取消或拓扑损坏处理，不能跳过错误继续选其他分支。
5. **竞争与失败**。多拥有者有多个可执行分支、偏离已证前景或经多分支祖先回退时，除已证前景直接成功外，前置 `ambiguous_point`。只列其他分支同轴竞争者，排除所选节点及其祖孙链，去重取前 3，空则只留 code。可同时附 L3 轨迹警告，最多两条且 code 互异。
   - 兼容候选一经尝试即记入结果集，包括因整体硬覆盖失败的兼容候选。若结果集非空，只按这些候选裁决。若为空且有因整体硬覆盖被截断的分支，将不同截断目标作为 `trajectory_blocked` 失败集，包含其他分支仅遇共享祖先的混合情形。两者均空才报 `422 unsupported_node_action(axis_mismatch, scope=point)`。
   - 按不同候选去重。全部失败仅在全部为 `insufficient_travel` 时报告该原因，否则为 `trajectory_blocked`。单候选用 `scope=target` 和真实 `scope_ref`。多候选用 `scope=point`，省略 `scope_ref`，同一阻塞 ref 以各候选中最大有效贡献面积参与合并排序。遵守 [details 规则](../../../../docs/interface.md#L407)。

### 4.5 重验、归因、候选与判稳

#### 认领后重验

1. 保留 [Tier 1–5、显示、前台、容器身份及作用域守卫](../../../../internal/engine/scroll.go#L1761-L1886)。坐标只用于静态绑定，不按原坐标改选。所有计划记录原清单是否已知以及可证的容器窗口 ID（坐标在已知清单中即所选最高窗）。匹配容器后先按 §4.2 校验新帧清单和容器关联。原清单已知而新帧未知，或已知清单中缺少有效关联，均报 `503 hierarchy_unavailable`。关联有效且已证容器换窗报 `409 target_changed(point_changed)`。两帧清单均未知时保留[原节点窗口守卫](../../../../internal/engine/scroll.go#L1816-L1818)。沿用直接 ref 与其余路径的方向重验边界，按新帧可触区和硬遮挡校验实际起点。
2. 用 `Preview(fresh)` 独立重建 §4.1–4.2 全部事实，含按方向划分的外部局部层和内部风险。`maxLevel` 取静态计划等级，可选更低风险点，不得升级、跨容器或重锚。静态 L2/L3 先要求外部 `E_fresh` 的签名多重集被 `E_old` 覆盖。`C_ortho` 不进 E，内部轮播刷新不凭数量否决。新增未获覆盖的外部 E 即使原计划只因正交轮播进入 L2 也须拒绝该帧。
3. **滚动专属 L3 签名**。仅收集命中起点且 `drawing || sameAction` 的风险节点，沿用 [轻量签名](../../../../internal/engine/ref_overlap.go#L17-L42)，另加 `(origin, drawing, sameAction)`。`origin` 为 `internal_unknown` 或 `external_partial`，`drawing` 指 `source == orderDrawing`，`sameAction` 用 §4.3 的谓词。按完整键逐个计数，不截前三。要求 `fresh(start) ⊆ static(originalStart)`，原点复用、重选、超限采样都生效。内部与外部不得相互抵扣，绘制前景增强也不能借旧签名通过。两个布尔位均用等值匹配，因此证据减弱但仍入签名时也可能保守拒绝。更低梯队点没有 L3 命中。通用 tap/text 签名不变。
4. **原段复用**。起点在新 `R_geom` 内，终点在屏幕内，轴、方向和档位不变，起点符合等级及签名。设原段轴向长度 `d`，新目标行程 `D_f`，仅当 `D_min ≤ d ≤ D_f + max(8, floor(D_f/50))` 才可复用。8px/2% 是本方案容忍微调的工程取值，仅约束旧段超额，不扩大新规划的上限。已合法的原短段不因新帧空间变大而自动延长。终点不要求留在新容器或本窗内。
5. **同容器重选**。原段失效时用新 `R_T`、新 `D_f` 和原等级上限重新规划。例：原全屏 2400px 的 `page` 为 `1776→624`，只把可触区改为 `y=[1600,2400)`，原起点仍合法，但 1152px 超过新上限 `384+8`，必须重选，无遮挡时滑 384px。E 签名整体不通过时不能靠重选绕开。原容器无解报 `409 target_changed(trajectory_blocked)`，瞬态复检按 §5.4。
6. **输出归属**。成功派发后保留原 O 的静态警告。仅静态 L3 生成 `overlapped_trajectory`，`refs` 取实际覆盖静态起点的 `l3Risks`，按绘制前景优先、同动作优先、公开遍历序升序去重取 3。中段和终点擦过的节点不计。重选不能把未发布预览 ref 写入结果。首次终态、重复 P 与 `status(P)` 的现有门禁不变。

#### 拒绝诊断

- 先确定真实失败原因。几何不足无阻塞引用。早退仅查外部硬覆盖，常规失败取 `F_hard`，`maxLevel≤L2` 另加 `l3Risks`，`maxLevel=L1` 再加 `E ∪ C_ortho`。E 签名先行失败只查超额键对应的 E。L3 重选失败只补入在可起手点上造成签名超额的风险节点，不能凭一个布尔值把所有风险对象都算作原因。
- 以 `G=R_geom` 为诊断域，仅当该域为空且整体外部硬覆盖早退时才改用 `R_T`。令 `U` 为无主硬遮罩在 G 上的并集。`G \ U` 为空时省略 `blocking_refs`。有主项按其在 `G \ U` 内的有效覆盖面积降序、公开遍历序升序排序。仅为签名超额归因的项还要限定在其实际被拒区域。相同超额键无法区分个体时按该键涉及的对象归因，不断言识别了具体新增节点。排除零贡献项，去重取前 3。该排序表达覆盖贡献，不声称每个节点单独移除即能恢复。
- `blockingScrollNodes` 从有效阻塞滚动节点另行收集，不受提示前三项限制，供 [collectNoSafeTrajectoryCandidates](../../../../internal/engine/scroll.go#L1528-L1600) 使用。候选仍独立过滤、干跑、去重，最多 4 项。静态 `422` 引用原 O。认领后 `409` 只在 [首次结果实际发布的新观察](../../../../internal/engine/act_rejection_diagnostics.go#L12-L83) 上重新匹配所选容器，按拒绝时的原等级和签名重算。无已发布映射时不造 ref，不写回操作历史。

#### 遮罩过滤和三帧位移判稳

- **诊断过滤。** [scroll_overlay.go:330–450](../../../../internal/engine/scroll_overlay.go#L330-L450) 保留 `want != nil` 且可直接规划时叠加合成硬遮罩的成功快路径。其余先查合成遮罩单独使所有几何可行起点被封且并集面积至少占候选裁剪框 50% 的独立条件。再从扣除非滚动 UI 控件后的同一组基础掩码分别重建 `proofBefore` 和加入合成遮罩的 `proofAfter`，仅 `proofBefore && !proofAfter` 证明新增遮罩造成阻断。两次沿用相同搜索域和采样点。不能只改 `facts.masks` 而复用旧的 `hard/enclosing/partial`。无来源候选只做可证明的几何过滤。保留实体面板包含原目标等现有独立过滤条件。
- **实际委托。** 保留 [两类内层委托](../../../../internal/engine/scroll.go#L1390-L1435) 原有的 `want=nil` 严格候选过滤。保留来源，区分两种用途。过滤比较中临时硬化的矩形只为筛选候选。实际委托另取其中符合 [独立背景遮罩条件](../../../../internal/engine/scroll_overlay.go#L296-L309) 的 scrim，以及[实体面板](../../../../internal/engine/scroll_overlay.go#L347-L373)中自身无交互、非滚动且由可见内容覆盖至少一半的外部面板。按原前后关系排除已证背景。两者的有效矩形并入委托起点的无主 `F_ext`。一般交互兄弟仍按 §4.2 判定，不把全部 `E`、`L_partial` 重新硬化。显式选定和祖先提升不套用委托过滤。
- **遮罩随帧重建。** 计划保存是否使用内层委托的标记，不缓存旧矩形。静态最终选点、重验复用与重选、拒绝归因及 A/B/C 判稳都按该标记从当前投影重建准入遮罩。重验不重新筛选或改选容器。仅候选过滤、前后比较和干跑使用各自的临时遮罩。通过布尔过滤本身不能授权派发。
- [settle_gesture.go:396–407](../../../../internal/engine/settle_gesture.go#L396-L407) 的 `scrollFrame` 带静态 `relaxLevel` 和委托标记。A/B 的 `gestureScrollAxisUsable` 各自证明原容器在等级上限内存在可行起点。C 的 `gesturePathAtC` 优先验证实际派发段，否则在同容器同上限取一个代表段。判稳只评估观察几何，不重新授予输入权，也不把静态签名当成新一次动作的授权。
- [gestureMarginAtC](../../../../internal/engine/settle_gesture.go#L853-L905) 根据 C 帧公开映射和 §4.2 分类，按**静态等级上限**对移动子滚动使用 `gesturePathBlockMargin(..., path.start, path.start)`。所有等级计算 `C_same`，L1/L2 另算 `C_unknown`，仅 L1 再算 `C_ortho`。同视口自身跳过，孙级独立检查。正交条带将进入 L1 起点时会压缩余量，仅经过中段且不会进入起点则不会。调用处先处理 `!ok` 或 `blocked`，两者都回退严格比较。`(false,0,true)` 表示未来无碰撞，保持原余量不变。仅将正数 `first` 纳入最小值。缺失必要映射、证据矛盾、超预算等回退严格比较。保留其他交互落点、可见性、同轴刚性位移和减速守卫，原始 `swipe` 路径不变。

### 4.6 与前序提案的衔接

下表仅替代[前序提案](../same-window-overlap-relaxation-and-warnings/proposal.md)中 `scroll` 的相应部分。

| 条目 | 原边界 | 本提案 |
| --- | --- | --- |
| §4.1 外部滚动 | 非完全包围一律硬阻断 | 保留真子集与明确绘制前景同轴局部滚动等硬禁区，其余局部进 L3 |
| §4.1 子滚动 | 非同视口一律硬阻断 | 按方向证据分级并逐层下钻 |
| §4.2、§5.1 轨迹 | 整段同一区间，碎片决定行程 | 起点约束、全容器定档、屏内终点 |
| §5.1 入口和顺序 | 直接 ref 有补线和最小行程特权 | 统一规划，L1/L2 先比行程 |
| §4.3 坐标 | 多分支全轴失配未覆盖分支祖先 | 先过滤窗口，回退限非共享祖先，区分失败原因 |
| §4.4 重验 | 整段签名和区间复用 | 起点签名区分内外及证据，新跨度限制旧段超额 |

---

## 5. 算法

### 5.1 同一帧的入口与重验

```text
prepare(view, T, dir, amount, delegated, extraMasks):
    checkCancelledAndTopology(view)
    requireAssociatedWindowIfKnown(view, T)        // 坐标先过滤，真实入口不可跳过损坏证据
    f := refFacts(view, T, scroll=true)             // nil 区分取消与证据损坏
    R := f.base
    if R.empty: return noGeometry
    D, minimum := targetTravel(R, dir, amount)
    G := feasibleStartRect(R, screen, dir, minimum)
    hard := admissionMasks(view, T, delegated)      // 每帧重建。非委托返回空集
    ext := classifyExternal(f, hard ∪ extraMasks, dir)
    covered := coversByUnion(ext.hard, R)
    children := collectChildScrollClasses(view, T, R, dir)
    return {R, D, minimum, G, ext, covered, children, delegated, dir, amount, screen, stopped}

plan(scope, maxLevel, prior=nil):
    if prior != nil and maxLevel >= L2 and !coveredE(scope.ext.E, prior.enclosingSigs):
        return changedByEnclosing
    if scope.covered:
        return honestFailure(externalOnly, G if nonempty else R)
    if G.empty: return insufficientTravel
    if prior != nil and supportsPriorStart(scope, prior): return reuse(prior.start, prior.end)
    grid := partitionOrSample(scope)                // 同一候选域供全部等级使用
    benign := bestRepresentative(grid, levels <= min(maxLevel, L2), rankBenign)
    if benign != nil: return bind(scope, benign)
    if maxLevel == L3:
        if prior != nil: rejectExcessBeforeMerging(grid, prior.partialSigs)
        risky := bestRepresentative(grid, level == L3, rankRisk)
        if risky != nil: return bind(scope, risky)
    return honestFailure(maxLevel, G, grid.rejectedKeysAndRegions)

static(selection, scope):
    applyEntryGuards(selection, scope)              // §4.4，含禁止跨整体硬覆盖回退
    result := plan(scope, L3)
    if success:
        stampOriginal(result, scope)               // 原 O、等级、E、起点风险签名与警告
        return result
    return allowedFallbackOrFailure(result)          // 只在该入口允许时另选容器

revalidate(prior, fresh):
    T := matchAndCheckOriginalBinding(prior, fresh) // §4.5，含清单降级与换窗的错误顺序
    scope := prepare(fresh.view, T, prior.dir, prior.amount, prior.delegated, nil)
    if scope == noGeometry: return targetChanged(trajectory_blocked)
    segment := plan(scope, prior.relaxLevel, prior)
    if noPlan(segment): return targetChanged(trajectory_blocked)
    return freshFrame(T, segment, prior.relaxLevel, prior.delegated) // 保留原警告与重试依据
```

伪代码中 `R/G/D` 均指当前 `scope` 的值，`prior` 始终指原静态计划，`maxLevel` 是上限。实际派发路径的 `extraMasks` 为空。候选筛选对照可临时传入额外掩码。`bind` 保留委托标记、窗口证据、容器原始索引、选择方式、入口模式、方向、档位和正交坐标。`supportsPriorStart` 逐项执行 §4.5，不能省略超额或风险检查。候选只在当前投影视图内复用，跨帧不沿用原始索引。取消、证据错误和预算错误沿调用栈直接返回，不能流入 `allowedFallbackOrFailure`。

### 5.2 有界 2D 搜索

1. 在 `G` 上收集裁剪后非空的 `F_hard`、`E ∪ C_ortho`、`l3Risks`、`soft` 及 G 本身的 x/y 边线。每轴最多 `tapResidualMaxCoords=128` 条去重边线。未超限时，原子单元最多 `127×127` 个。所有风险边线在合并之前都必须存在，不能基于相同分数推断相同身份。
2. 用二维差分和前缀和得到硬覆盖、L2 让位、背景、绘制前景、同动作和总风险计数。每个单元取左上角代表它的命中集。硬覆盖先排除，其余按 §4.3 确定最低等级。良性区按 `(level, L1是否命中soft)` 合并。L3 按相同风险三元组合并。用 [等分直方图](../../../../internal/engine/ref_overlap_score.go#L104-L216) 的栈枚举矩形，宽高使用实际边线坐标差，允许候选块彼此重叠，不能遗漏单个未阻塞单元。
3. **L3 重选先过滤再合并**。只对硬区外的 L3 单元检查 `acceptStart`。按 §4.5 的完整签名键分组。静态额度为 0 的键可直接合并标记其矩形覆盖，当前组总数不超过额度则跳过，否则用一个可复用的计数网格标出该键在各单元的超额。每批累积拒绝位，诊断按需要重算超额键及其区域，不保存每格一份完整签名表。通过过滤的同分单元才可合并。选中代表点再精确复核，任何不一致均不得派发。
4. **边线超限**时不用半张网格。对 `G` 及非空的 `G ∩ S_interior` 各取中心、夹入该区的理想点、正交轴 1/4、1/2、3/4 与运动轴 1/8 至 7/8 以及最远可起手边线的笛卡尔积。分位数为 `lo+floor(length×fraction)`，最远边线为 `down/right` 的 `hi−1` 或 `up/left` 的 `lo`。另取每区最远边线上的理想正交坐标（夹入该区）。去重后每点精确检查全部掩码、来源、等级和签名，按 1×1 块参加相同排序。全体等级使用同一采样点集。遮罩前后对比以两侧边线并集决定精确网格或共同采样。采样失败不证明不存在其他点。

**块内选点**。对每个原安全块 B，分别考察 `B ∩ S_interior` 和 B，空则跳过。先固定最大行程，仍有选择时再争取终点留在容器和远离边界。用整数和半开矩形，方向对称。以下以 `down` 为例。

```text
representative(B, sub):
    d := min(D, sub.Bottom - 1 - screen.Top)
    if d < minimum: skip
    Y := [max(sub.Top, screen.Top + d), sub.Bottom - 1]    // 闭区间
    if intersection(Y, [R.Top + d, +∞)) nonempty:
        Y := that intersection
    padY := min(16, sub.Height / 4)
    I := [sub.Top + padY, sub.Bottom - 1 - padY]
    if intersection(Y, I) nonempty: Y := intersection(Y, I)
    sy := clamp(idealAxis, Y)
    padX := min(16, sub.Width / 4)
    sx := clamp(idealOffAxis, [sub.Left + padX, sub.Right - 1 - padX])
    return candidate((sx, sy), (sx, sy - d), d, B)
```

当 `d < D` 时 Y 只有最远一行，不能为内缩垫片牺牲行程。`up` 使用 `screen.Bottom−1−sub.Top`，可选起点上界为 `screen.Bottom−1−d`，容器内终点要求 `sy ≤ R.Bottom−1−d`。`right/left` 分别转置 `down/up`。在未超限网格上，块内最高行程必有代表点。面积、短边按 B，安全内区与终点偏好按实际坐标，路径相交仅在前序项相同时计算。面积、距离平方和百分比乘法用 64 位。

例如 `[0,0,1080,2400)` 的 `down/page`，`D=1152`，`G=[0,48,1080,2400)`，普通干净页返回 `(540,1776)→(540,624)`。居中的 20px 高容器若上方空间足够，则可滑 48px，终点必然越出容器。

### 5.3 时间轴

```text
原 O ready → 静态入口校验、选容器、分级规划
    ├─ 静态错误 → 不认领、不派发，O 保持 ready（会话仍有效时）
    └─ 成功 → 取得工作位，O → claimed(P)
          → 抓新帧 → 身份、显示、窗口、能力、范围校验
          → 新帧风险分类 → E 门禁 → 复用原段或限级重选
          ├─ 瞬态失败 → 可中断等待 → 最多再取一帧，仍与原计划比较
          ├─ 最终失败 → 零派发，O 不归还，按既有门禁交付拒绝观察
          └─ 通过 → 重验派发权 → 一次 Swipe → 回执、后观察、effect 与终态提交
```

### 5.4 取消、失败与预算

- 所有新增长循环（含树扫描、归约、面积、签名计数、直方图、采样、比较与路径计数）每 64 步至少检查一次取消，在阶段转换和返回成功前再检查。静态沿用请求取消及认领前权限门禁，认领后使用工作上下文与撤权检查。停止时中止搜索并交回既有 `stoppedActRevalidation()` 和外层终态映射，不能合成遮挡错误。STOP 不等待计算或设备返回，已经派发的 Android 命令不承诺撤回。
- 真实入口拓扑损坏、已知窗口清单损坏、溢出、ID 非法、重复、实际目标与已知清单无法关联或 Tier 证据预算耗尽按 `503 hierarchy_unavailable` 失败。工作期限和抓帧失败沿用既有错误，不补发。网格上限只触发确定性采样，判稳证明不足只回退严格比较。
- 按 [isTransientRevalidateError](../../../../internal/engine/act.go#L18-L33) 复检，含 `trajectory_blocked` 和 `point_changed`。首帧该错误不派发，允许可中断等待 150ms 后复检一次，最多两帧。持续失败才最终报 `409`，非瞬态错误直接结束。复检不重新认领。

---

## 6. 实现方案

### 6.1 接口与文件

表中 Go 文件均位于 [internal/engine/](../../../../internal/engine/)，新增函数名仅用于说明职责。

| 文件 | 实施内容 |
| --- | --- |
| [act_ref_evidence.go](../../../../internal/engine/act_ref_evidence.go)、[ref_overlap.go](../../../../internal/engine/ref_overlap.go) | 保留原始完整框、属主、背景、绘制序和分叉证据。滚动局部层改按方向分类。滚动专属键包装既有轻量签名，保留点操作原判据 |
| [ref_overlap_scroll.go](../../../../internal/engine/ref_overlap_scroll.go)、[scroll_ref_plan.go](../../../../internal/engine/scroll_ref_plan.go) | `prepare`、`collectChildScrollClasses`、几何与目标行程、起点搜索、`honestFailure`、签名盖章、`supportsPriorStart` 和限级重选。以 `planScrollRoute` 统一入口。替换 `extraAxes/refTravel/supportsPrior/acceptSegment` 的滚动用途 |
| [scroll.go](../../../../internal/engine/scroll.go)、[scroll_touch_layers.go](../../../../internal/engine/scroll_touch_layers.go) | 改造纯 view 轴向判据、窗口过滤与最内层归约、祖先回退、竞争与拒绝聚合。`newScrollNoSafeTrajectoryError` 按 scope 输出，更新旧“三条轴线”错误文案。`scrollPlan` 保存必要证据，`scrollFrame` 传等级与委托标记。迁移完所有调用和测试后清理失活的整段助手、`scrollBackgroundNode` 和 `behind`，保留 effect、原始手势及共用计算仍需的函数 |
| [scroll_overlay.go](../../../../internal/engine/scroll_overlay.go)、[act_rejection_diagnostics.go](../../../../internal/engine/act_rejection_diagnostics.go) | 按当前投影重建委托准入遮罩，另以同一候选域比较遮罩前后的可行性，拒绝用实际交付帧及原等级归因 |
| [settle_gesture.go](../../../../internal/engine/settle_gesture.go) | `gestureScrollAxisUsable`、`gesturePathAtC`、`gestureMarginAtC` 和预测余量按 §4.5 处理 |
| `internal/engine/*_test.go` | §8.1 合成帧、属性、端到端引擎夹具、反向对照及基准。新增顶层名称使用现有分组前缀，如 `TestScroll` |
| [探针 App](../../../../android-control/test-target/app/src/main/AndroidManifest.xml) | 拟注册 `.ScrollTrajectoryActivity`，源码放在 `android-control/test-target/app/src/main/java/com/mobileuse/probe/`，复用原生 SDK 构建与隔离签名。仅测试目标增加 Java。按需在测试包 `res/values/` 增加稳定 ID |
| [探针驱动目录](../../../../android-control/test-target/) | 拟新增 `scroll_trajectory_cases.py`，封闭场景列表、准备、观察、单次 act、独立读数和断言。与旧驱动互不改变入口。不得在驱动重写引擎规划器来代替接收证据 |
| [版本源](../../../../release/versions.json)与正式文档 | 按 §6.5 同步。测试 APK 不装入控制 APK，不写入两份发布清单 |

### 6.2 配置与取值

无新运行时开关。档位、时长与最小行程来自 [scroll.go:15–37](../../../../internal/engine/scroll.go#L15-L37)。240px 为旧最小边距 24px 与跨度十分之一的交界。32dp 及无密度回退是屏边偏好，16px 垫片与大块门槛只用于代表点和消歧。旧段超额容差为 `max(8, D_f/50)`，沿用小像素下限与百分比相结合的方式，须覆盖临界值。网格边线上限取 [tapResidualMaxCoords](../../../../internal/engine/tap_scope.go#L20)，警告最多 2 条、每条 refs 与 blocking_refs 各最多 3 项。

### 6.3 日志与可观测性

- 严格遵守 [AGENTS.md](../../../../AGENTS.md) 第 10 条日志白名单，**不新增白名单键**：
  - 复用 `scroll.plan`（`operation_id`、`direction`、`amount`、`relax_level`、`warning_count`、`container_role`、`start_edge`、`end_edge`、`mode`）；
  - 复用 `scroll.revalidate`（`operation_id`、`container_proven`、`start_scope_proven`、`end_scope_proven`、`proven`、`quality`、`reason`；其中 `start_scope_proven` 对应新帧起点合法性，`end_scope_proven` 对应新帧终点在 `screen` 内）；
  - 绝不向日志写入坐标、`refs`、节点文本或类名。

[现有事件](../../../../internal/engine/scroll.go#L2927-L2965)的 `start_edge/end_edge` 表示运动方向端，不能推导手指实际坐标或行程。测试 App 只在本场景内存中持有触摸与滚动计数，受限查询返回封闭数值和布尔。原始触点、节点树、截图、设备命令正文、请求与响应原文、异常正文及密钥不写日志或验证记录。验证记录可列脱敏构建与复现指令和汇总指标。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 1. 唯一权威（`internal/engine`） | 不变；全部滚动规划、分级、重验与诊断仅在 `internal/engine` 完成 |
| 2. STOP 不等待 | 不变；新增循环每 64 步检查 `stopped()` |
| 3. 单向消费（`O`） | 不变；静态 L4 拒绝仍在认领前发生，`O` 保持 `ready`；认领后重验失败零派发且 `O` 已消费 |
| 4. 提交条件化 | 不变；`warnings` 仅在真实物理派发并经终态提交门禁后暴露 |
| 5. 状态锁短小 | 不变；全部树扫描、2D 网格计算与重验 I/O 均在锁外执行 |
| 6. 严格接入 | 不变；不改变任何 `/api/*` 请求/响应字段与 JSON 校验规则 |
| 8. 事实分层 | 增强：`outcome=executed`、`effect`、规划降级 `warnings` 与诚实 `blocking_refs` 各自正交表达 |
| 10. 日志白名单 | 不变；完全复用既有白名单事件与键，零新增正文/坐标/ref 泄漏面 |
| 13. 单一版本源 | 遵循：仅修改 `release/versions.json` 并运行 `scripts/generate-version.ps1` |

### 6.5 契约与文档影响

- 请求和响应字段、严格 JSON、错误码集合、警告枚举及控制同步契约不变。`scope=point` 省略 `scope_ref` 修正既有字段使用。按 [发行规范](../../../../docs/release.md#L32-L42)，`contract_version=59`，`release_version` 从 `0.82.0` 升至 `0.83.0`，`android_version_code` 从 `86` 升至 `87`。`source_commit` 写版本冻结基线，构建清单写实际实现提交完整 HEAD。
- 实施时更新 [architecture](../../../../docs/architecture.md)、[interface](../../../../docs/interface.md)、[client](../../../../docs/client.md)、[mcp](../../../../docs/mcp.md#L76-L80)、[integration](../../../../docs/integration.md) 的滚动方向与行程、永久禁区、统一规划、坐标绑定、委托、重验、拒绝诊断、警告及判稳。明确 `scroll` 的专属规则与点击委托的差异。同步上述文档和 [benchmark](../../../../docs/benchmark.md)、[control-protocol](../../../../docs/control-protocol.md)、[release](../../../../docs/release.md)、[runbook](../../../../docs/runbook.md) 内实际引用的发行号、版本码与冻结基线。
- 提案阶段不改 `docs/`。实施后由独立只读文档审计 subagent 核对本次涉及的正式文档、链接、代码、版本与脚本，按 [AGENTS.md](../../../../AGENTS.md) 第 15 条修订复检。提案审阅不能替代正式文档审计。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- 解决整段切割造成的行程缩水。两屏同构列表原有 487px、252px 空隙都可承载一次满额 1098px 手指行程。密排正交子列表可通过 L2，多个相邻同轴子列表仍不能成为外层的起点。
- 补齐坐标、祖先和委托入口的最短行程与起点搜索，允许短控件在屏内向外完成手势。坐标选窗先于归约，拒绝时不再合成空目标 ref。
- 区分静态风险、重验新增风险与实际遮挡贡献。没有可归因的有主节点时省略 `blocking_refs`。

### 7.2 不能治什么

| 边界 | 后果 |
| --- | --- |
| 触摸归属是本方案的规划前提 | 常规命中链可支持起点模型。父视图仍能选择拦截，子视图可合法请求禁止拦截，可能发生未滚动、内层消费、取消或其他业务响应。参见 [ViewGroup 触摸分发](https://developer.android.com/develop/ui/views/touch-and-input/gestures/viewgroup)和 [ViewParent 的请求契约](https://developer.android.com/reference/android/view/ViewParent#requestDisallowInterceptTouchEvent(boolean)) |
| 异窗和系统手势 | [Android 16 InputDispatcher](https://android.googlesource.com/platform/frameworks/native/+/refs/heads/android16-release/services/inputflinger/dispatcher/InputDispatcher.cpp#2653) 存在单指 MOVE 的 slippery 窗口切换路径，[WindowFact](../../../../internal/device/types.go#L212-L227) 不报告该属性。屏边偏好也无法预测全部[系统手势](https://developer.android.com/develop/ui/views/touch-and-input/gestures/gesturenav)。按用户选择仍只对起点做遮挡硬校验 |
| 轴向推断、同视口和同窗包围层 | 布局、类名和形态不能证明真实消费轴。同窗叠页可能与透明代理层等大，同来源同签名等量替换仍可能通过。`E` 静默让位及 L3 都有误命中风险 |
| 短容器与手势识别 | 最低行程会让档位合并。例如 80px 高的目标为 `32/48/48/54px`，20px 高为 `32/48/48/48px`。时长仍分档。定制控件可拒绝外部抬手。贴顶的 20px 目标请求 `down` 没有几何可行点 |
| 历史瞬态窗与预算 | 真实高层窗覆盖仍会硬拒。此提案不修正窗口空区域采集。超限采样可能漏窄缝，不能把 `trajectory_blocked` 解读为数学无解 |
| 执行与业务效果 | 手指行程不等于内容位移。触摸阈值、惯性、滚动边界和条目重排均可能改变结果。[effect](../../../../docs/interface.md#L622-L628) 由既有公开证据推断，不能单独证明哪一层收到了触摸 |

### 7.3 成本

沿用原有设备读取和复检次数。静态获得 `refFacts` 仍有全视图、拓扑、层序与覆盖计算。重验即使复用原段也要重建当前帧外部与子级事实。设当前容器有 M 个掩码、G 个原子单元、K 个确需计数的超额签名组。基础网格与直方图约 `O(M+G)`，按键复用网格最坏增加 `O(K×G)` 时间，网格及索引空间 `O(G+M)`。路径软偏好若在 B 个候选上逐一扫描，另需 `O(B×M)`。多候选、祖先扫描、并集面积、最终诊断、判稳与重验分开计费。超过边线预算退化为固定点数乘掩码数。实施前不作性能持平承诺，按 §8.1 比较耗时、分配与取消响应。

---

## 8. 验证计划

### 8.1 单元测试

先用基线可调用的入口构造失败用例，记录命令、实际失败断言和对应 §1.2 源码位置。新增内部帮助函数的测试在函数可编译后补齐。编译失败、夹具走错分支或仅修改旧期望不算先红。下表中的数值均为应满足的判据。

| 用例 | 断言与反向对照 |
| --- | --- |
| 双屏同构 | §1.1 两个布局均在 L1 达 1098px，无警告。恢复最长碎片定档会得到 234/121px。加入只扫过中段的同轴框、跨窗条带与悬浮按钮，起点不受阻时仍可满额 |
| 调度跳变 | §1.3 的 `960/961` 成对夹具断言四档精确结果。交换 L1 和 L2 次优方案的比较顺序、优先内缩或在 L1 的 `soft` 首轮提前接受短段都应出现反例。相同行程优先 L1，有良性解不进 L3 |
| 属性与镜像 | 对小屏可穷举夹具枚举每个起点，独立比较最低风险、可达行程与梯队，覆盖左、右、上、下。相同可行域、风险、入口且无采样降级时，档位行程非递减。旋转/镜像后行程、等级与风险一致，奇偶中心和最后坐标平局按指定取整单独断言。单列 `step` 与其他档位最低行程不同、跨风险等级及超限场景 |
| 同视口与嵌套 | 等大小子框自身豁免。用多个各不足 85% 的正交子框拼满验证 L2。对 `y→x→y` 让孙级覆盖部分起点，或以一块非同视口孙级覆盖上部、其余用外部硬遮挡封住。外层无解时允许唯一可行内层委托，多个则给候选。移除递归下钻后必须失败 |
| 轴向冲突与 L3 | `axis=x`、类名 `ScrollView`，请求纵向，归 `C_unknown`。泛型单内容非扁平子列表同样归 L3。均使用明确非同视口矩形与硬遮挡拼满起手区，验证静态警告、原目标优先于委托。未知扁平条带在静态和无 obs 的重验 view 中均属 `C_ortho` |
| 外部局部滚动 | 测试同轴、双向、未知和正交，分别与 `orderDrawing/orderSibling/orderUnknown` 交叉。局部明确绘制前景且支持请求轴时硬禁，其他局部可进 L3。将两个越出目标不同边的同窗局部层拼满，与单个等大 E、严格真子集硬层对照。跨窗、抽屉和禁用保护优先 |
| 短容器和边界 | 居中高度 `20/80/100` 的四档手指行程分别为 `32/48/48/48`、`32/48/48/54`、`32/48/48/68`。20px 必有 `end ∉ R_T` 且在屏内，恢复旧终点限制必红。贴顶 20px 向下返回 `insufficient_travel`。另测 `D_min−1/D_min`、239/240、半开区间边像素、`560dpi→112px`、密度缺失和贴边无内区退化 |
| 阻塞归因 | 目标 `[0,0,1080,2000)` 向下 page，硬层覆盖 `[30,2000)` 只留 30px，报 `trajectory_blocked` 并指向硬层。无主层覆盖 `[48,2000)`、有主层覆盖 `[0,48)` 时整体早退仍省略 refs。再测纯无主覆盖与顶栏、部分无主扣除后面积排序、超额键实际贡献、前三与候选独立、全覆盖时禁止祖先逃逸 |
| 跨入口 | 给直接 ref、子项提升、轴回退、唯一委托和坐标在无额外委托遮罩时构造同一可用容器，比较实际派发段和时长。保护 `directAxis` 限定与原入口身份门禁。坐标单分支沿祖先链跳过禁用、缺 `swipe` 及裁剪后不命中者。非滚动子项按 ref 提升时，[最近滚动祖先禁用或无几何](../../../../internal/engine/scroll.go#L1147-L1156)仍报 `ancestor_invalid`。另让非滚动项的最近兼容祖先被外部整体硬覆盖、更外层可滑，确认停止在前者并指定真实 ref。轴回退和坐标单支做相同对照 |
| 坐标窗口 | 窗口溢出/损坏/重复 ID、未知清单、已知但没有覆盖窗、命中节点无法关联窗口、最高窗同层竞争、局部高层空窗以及高低层混合命中。先过滤再归约。静态已知而重验未知报 503，容器已证换窗报 409，均零派发。对直接 ref、提升、内层委托和重验另测已知清单仅含窗口 8 而容器属 7 或缺 ID。预期 503，不能回退。另测已知变未知、两侧均未知、两侧均有有效关联但 ID 变化 |
| 坐标多分支 | **专设合成布局**：两条最内层 x 轴分支都覆盖 `(500,500)`，仅一条拥有非共享 y 轴祖先，再上方为共享滚动祖先。验证不提名共享者、同支外壳不进竞争 refs。一支因整体硬覆盖截断、另一支仅有共享祖先时，以截断目标报 `trajectory_blocked`。两支均截断时用 `scope=point`。另测多分支均有候选却全部规划失败、单/多候选 scope、原因混合、无 refs 的竞争警告及与轨迹警告同时出现。历史 `n34` 从 y=360 开始，`n104` 在 y=322 结束，不拿这对不相交节点验证竞争 |
| 旧段复用 | 保留 [10px 几何微调](../../../../internal/engine/scroll_revalidate_test.go#L61-L87) 原段。按 §4.5 验证 1152→384px 及容差恰等/多 1px。只改变终点下方的遮挡不触发重选。起点新增硬层时重选，禁止换容器和越级 |
| 重验风险 | 静态 L2 仅因正交子列表，刷新可通过，新增外部 E 持续两帧则拒绝。静态 L3 内部泛型列表换外部局部兄弟（`orderSibling`，除 `origin` 外旧签名、`drawing=false` 和 `sameAction=true` 完全相同）、同一外部来源绘制前景增强、同键计数超额、超额第 4 项、相同来源合法替换分别测。左右同分异签名时用小硬层封住原点强制重选，左侧仍有合法区域，右侧签名未授权。取消逐格过滤或来源位必红 |
| 拒绝交付与重试 | 首帧变化次帧恢复仅派发一次，连续两帧失败为零派发。验证 `422` 未认领、`409` 已消费、发布新 O 才带新阻塞 ref。原警告在已派发终态、重复 P 和 status 一致，拒绝时不泄漏预览 ref |
| 遮罩与判稳 | 验证 `want != nil` 快路径、独立 ≥50% 阻断、`proofBefore && !proofAfter` 和无来源诊断。A/B/C 逐级覆盖：同轴移入各等级起点均压缩余量，未知轴影响 L1/L2，正交仅影响 L1。只经过中段且远离起点、正交投影不相交都保留初始余量，朝起点移动的在首个碰撞像素收窄余量，已有碰撞时回退。映射缺失时回退严格比较 |
| 委托遮罩 | 2400px 全屏纵列表是唯一可委托内层，理想起点 `y=1776`。前景非交互兄弟面板占全宽 `[1600,2000)`，按钮仅占 `[1800,2000)`，满足面板覆盖门槛。验证静态最终起点在面板外。再从无面板 O 开始，新帧增加该面板，必须在面板外重选。只做布尔过滤或复用原遮罩应失败。普通 E 和局部兄弟按 §4.2 对照，不扩大为一律硬拒 |
| 边线与取消 | 128/129 条边线临界、相同几何重复规划、采样点被硬层或新签名拦截、漏窄缝如实拒绝。树扫描、计数、重选、候选和判稳期间取消，分别检查不再认领、零派发或回退，保持 STOP 先撤权 |

**既有测试迁移索引**。按原用例的保护对象拆分断言。与新模型无关的覆盖（尤其是身份、派发次数、静态拒绝、抽屉、effect、原始手势）不得删除或统一放宽。

- ① 跨入口统一替代：`ref_overlap_test.go:366`（`TestScrollOverlapCoordinateDoesNotUseMinimumTravel`）
- ② `C_unknown` L3 放行替代：`act_proposal_scroll_coord_test.go:263-297`（`TestProposalScrollDirectContainerUniqueInnerFallback` 改用同轴子容器验证内层委托，另单测 `C_unknown` L3）、`act_target_resolution_proposal_test.go:555-609`、`scroll_test.go:719-741`
- ③ 越界非滚动子控件不继承阻塞区：`scroll_test.go:797-827`（`TestScrollSafeSpanInheritsNonCrossingParentScope`）
- ④ 短容器与新跨度公式：`scroll_test.go:375-411`、`scroll_axis_amount_test.go:17-67,425`、`scroll_axis_issue42_test.go:332,609,682`、`scroll_touch_layers_test.go:342-350`、`scroll_effect_test.go:15-93`、`act_ref_intent_test.go:141-214`
- ⑤ 整段无阻/固定 3 轴线/正交阻塞旧断言：`scroll_touch_layers_test.go:81-83,109,152,154,246,308`、`scroll_revalidate_test.go:139-311`、`scroll_test.go:326-355,586-870,968,1072-1146`、`act_target_resolution_proposal_test.go:530-553,641-671`、`act_proposal_scroll_coord_test.go:337-367,409-488`、`scroll_axis_amount_test.go:280-348,445-466,499-534`、`scroll_axis_issue42_test.go:317,469,547,599`、`act_static_scroll_recovery_test.go:242,258-303`、`act_revalidation_benchmark_test.go:390`、`settle_gesture_test.go:348-360`（保留正交中段对照，再加同轴起点和分等级预测用例）
- [ref_overlap_test.go:288–317](../../../../internal/engine/ref_overlap_test.go#L288-L317) 改用起点门禁并保留原签名重选、超额拒绝。检查所有旧辅助函数调用和基准，不能只更新本表所列行。

**基准和回归**。对干净列表、双屏、密排、近 128 条边线、超限、多分支全败和 L3 大量同签名/异签名重选分别记录 `ns/op`、`B/op`、`allocs/op`。可复用 [BenchmarkRefIntentAxes](../../../../internal/engine/act_ref_intent_test.go#L163-L181) 及 [原重验基准](../../../../internal/engine/act_revalidation_benchmark_test.go#L390)。相同机器和夹具比较基线与实现，注明分组和取消响应。出现明显退化先定位，不通过重复跑分筛选结果。全量测试见 §10。

### 8.2 实机/系统级

**范围与责任。** 所有滚动行为、正反向对照、动态重验和 HTTP MCP 滚动用例只在 OnePlus 虚拟屏上的独立探针 App `com.mobileuse.probe` 运行。不启动或操作第三方业务 App，不要求登录、联网内容或重现历史应用页面。测试场景均由本仓库提供。控制 APK 覆盖安装、服务健康检查、双清单与 Windows 独立进程验收仍须执行。由主代理亲自部署、运行和判定。以下为计划，尚未执行。

#### 8.2.1 探针夹具和证据

- 在测试包新增 `ScrollTrajectoryActivity`，参考 [RefIntentActivity 的列表与抽屉](../../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/RefIntentActivity.java#L37-L94)、[LayerActivity 分层触摸计数](../../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/LayerActivity.java#L231-L248)、[AchievementActivity 受限广播](../../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/AchievementActivity.java#L45-L69) 和 [现有场景驱动](../../../../android-control/test-target/achievement_cases.py#L44-L119)。不依赖额外 AndroidX 库。抽屉按仓库原生夹具构造实体侧面板、独立标题和可滚列表，报告相应无障碍类名。通用列表可在指定场景报告泛型类名，几何与手势仍来自真实 View 和系统分发。
- 使用原生滚动控件、可滚动内容和可识别的固定合成项。主列表留足滚动余量。布局就绪后冻结初始状态，初始滚动位置作为基线。计数器不做可访问树中的悬浮控件。观察事件时调用父类原分发，禁止为通过测试强制消费、主动转发触摸、回写成功标志或调用程序滚动模拟被测动作。
- 以场景编号、实例代次和显示 ID 关联读数。只接受持有 `android.permission.DUMP` 的调用方发来的定向广播，限读取数值事实及触发预置布局变化。只有当前实例回应，销毁后注销。动态变化只改布局，不向 UI 注入动作，不调用引擎。读数缺失、代次不符、初始化未完成或投影不满足预期时记为夹具失败，不计行为通过。
- 在窗口分发入口统计独立手势序列的 DOWN/MOVE/UP/CANCEL、轴向净行程、正交偏移及起终点是否在初始视口、指定遮挡或安全区内。用显示坐标系内相邻采样点（含历史点）的线段对照初始障碍矩形，统计起终点分居两侧且穿过内部的布尔值，不能仅凭两个端点都在外面推断穿越。另统计是否命中指定边界像素。每个相关容器独立统计收到的 DOWN/CANCEL、滚动偏移变化和最大偏移，按钮、遮挡层、背景及独立弹窗分别计数。父子相继收到同一次 DOWN 只算一个窗口手势。窗口级 CANCEL 与父容器拦截引起的子级 CANCEL 分开。触点只在测试进程内存当次计算，不持久化原始坐标或事件流。
- 驱动拟用 `python android-control/test-target/scroll_trajectory_cases.py` 执行完整矩阵。先检查 `status.can_start` 与控制 App 选定的模式，`start` 后核对 `session.mode=virtual` 并从实际观察取得显示 ID。通过引擎 `shell` 在该显示启动指定探针场景。每例独立重建并等 `ready`，核对前台包、显示、零计数、布局和滚动余量。`observe(full=true)` 后用同一 O 的 `inspect` 检查目标唯一性、公开矩形、轴向、动作、层级与可见障碍。按本次证据取 ref 或坐标，不硬编码节点编号。动态例取得 O 后经测试广播变更、确认新代次就绪，保留原 O，中间不做新的 `observe` 或消费 O 的调用。
- 每个子例只用一次正式 `act(scroll)`，新 P，禁用裸滑补救、`adb input` 和自动重试动作。保存脱敏结果，待滚动停止或有界读数预算耗尽，再查询独立计数。正常与异常出口均以原 start 归属 `end`，不结束其他会话。独立读数可经核对过的 ADB 定向广播取得，不作为输入通道。MCP 子例从 `start` 到 `end` 使用同一手机 HTTP MCP 身份和 `tools/call`。逐请求设置 [X-Mobile-Use-Result-Mode: structured](../../../../docs/mcp.md#L342)，用 `structuredContent` 及实际操作号核对 `status(P)`，不混用 REST 会话或二次派发。

#### 8.2.2 行为矩阵与验收

基准显示 `1264×2780 @ 560dpi`。双屏和密排均按物理像素独立摆放。探针读取所在显示的 `DisplayMetrics.densityDpi` 和窗口尺寸，结合根视图的屏幕位置、可见范围与系统栏偏移还原显示坐标。使用常规矩形可触窗口，贴顶及 1px 边界例要求布局和公开框从显示 `y=0` 开始。布局或观测不符判夹具失败。普通 `Screen` 和 `Node` 不提供完整的窗口可触区与密度，不能据它们反推引擎实际采集的 `WindowFact`。本窗裁剪由 §8.1 注入可控窗口证据单独验证。

`dense`、`nested`、`unknown`、`reselect` 及其变体沿用 `R_T=[0,304,1264,2591)` 和 `down/page`。基准尺寸不符时不能套用 1098px 断言。另做等比适配须单列实测几何、公式期望与覆盖缺口。

**公共通过条件**

- 成功例要求 `outcome=executed`、`observation.status=complete`、警告符合预期且 refs 属于原 O。窗口恰有一次 DOWN 和 UP、有 MOVE、无窗口级 CANCEL。方向正确，实测轴向手指行程与目标差 ≤1px，正交漂移 ≤1px。目标有同向真实位移，非目标偏移全程不变，无额外点击、弹窗或背景误操作。同链子容器可以收到 DOWN 和 CANCEL。下表的 1px 对照另有严格要求。
- 拒绝例均要求 `outcome=not_executed`、无执行警告、所有受监视窗口零 DOWN、滚动和点击增量为零。静态 `422` 核对 [reason、scope 和 scope_ref](../../../../docs/interface.md#L407)。`wheel_edge` 和 `drawer` 用 `scope=target` 与原目标 ref，坐标窗用 `scope=point`。
- 动态持续拒绝核对 [409 target_changed](../../../../docs/interface.md#L439-L445) 的 `error.details`，要求 `phase=revalidate`、`kind=scroll`、`reason=trajectory_blocked`、`original_ref` 为请求的容器、`recovery_attempted` 包含 `transient_retry`。不要求 `scope`。仅首次成功交付新 O 时可引用新帧阻塞 ref，重验次数与零派发另由 §8.1 计数证明。

| 探针场景 | 构造与操作 | 验收重点 |
| --- | --- | --- |
| `feed_a`、`feed_b` | `R_T=[0,304,1264,2591)`，分别采用 §1.1 两组 y 区段、全宽横向列表和底部按钮，顶栏 `x=[158,1106)`、`y=[140,322)`。分别在新场景对外层 ref 执行 `down/page` | 均从干净区起手，实测 1098px，无警告，主列表同向净位移至少 549px，`effect.state=observed`。549px 是可控长列表的验收下限，不推广为调用方保证 |
| `dense`、`dense_point` | 多个非同视口横向子列表无缝铺满纵列表，分别以主列表 ref 和一张横卡内坐标请求 `down/page`，只有一条最内层拥有者链 | 起点在横向列表中，1098px，无警告。外层移动至少 549px，横向偏移为零，`effect.state=observed`。记录子级是否收到 CANCEL |
| `amount_960`、`amount_961` | 对照 §1.3，在基准显示上放置 `[0,0,1080,2000)` 的纵列表，顶端保留 96px，正交段接到底部硬层。四档各从复位页请求一次 | 两组分别为 `240/480/959/959`、`240/480/960/960px`。只改变硬层上边界 1px 及相接的正交段下边界。`page/full` 须分别命中最后合法起点 `y=959/960`，在 `y=0` 抬起，两组实测行程相差 1px，以显示像素取整，不套用公共 ±1px 容差。精度不足记为该项未验证，精确边界另由单测证明 |
| `wheel`、`wheel_edge` | 居中且明确纵轴的 20px 高可滚条请求 `down/page`。同尺寸条带移到屏幕顶部后独立再测 | 居中页 48px，DOWN 在条内、UP 在条外且屏内。贴顶页 `422 no_safe_trajectory(insufficient_travel)`，不要求短条产生足够的 effect 锚点 |
| `nested` | 纵向主列表内放全宽 `y=[1000,1600)` 的横向列表，再内嵌覆盖 `x=632, y=[1150,1450)` 的纵向孙列表。保留 `y=1996` 的干净起手区 | 1098px，DOWN 不落在孙级，穿越孙级初始矩形的读数为真，只有外层滚动 |
| `unknown`、`risk_swap` | 全宽 `y=[304,1904)` 为非扁平、投影无轴的泛型子滚动，内容只有一个可见叶子。`[1904,2591)` 用同窗外部硬层封住。静态例直接请求。动态例取 O 后换为同窗、同类、同能力、同资源状态的外部局部兄弟 `y=[264,1904)`，覆盖全部剩余起点。保留目标标识、布局与轴 | 静态例以正交物理子列表承载手势，外层移动，1098px，`overlapped_trajectory` 只列原内部风险。替换例持续两帧 `409 target_changed(trajectory_blocked)`，零派发，不得因轴失配或身份丢失提前失败。仅验换层组合，来源位的独立作用见单测 |
| `reselect`、`new_cover` | 分别在干净页和密排页取 O。前者用同窗全宽局部硬层 `y=[1800,2200)` 挡住原起点 `y=1996`，后者新增独立全屏同窗交互层。保持目标身份和帧间状态 | 前者同容器在该带外另选干净起点并滑满 1098px，后者原 L2 的 E 集合增长，两帧后 `409 target_changed(trajectory_blocked)`。均无额外动作 |
| `drawer` | 探针实体抽屉打开，尝试指定背后纵列表 ref | `422 no_safe_trajectory(trajectory_blocked)`，露出的背景区域也不允许起手 |
| `window_point`、`window_pass` | 同包独立非模态可触窗口，内无滚动节点。横跨 `y=[1000,1160)`，下层为 §1.1 尺寸的干净纵列表。分别在窗口内以坐标选容器、以底层 ref 请求 `down/page` | 坐标例 `422 no_safe_trajectory(trajectory_blocked, scope=point)`，省略 `scope_ref`。ref 例从窗外起手，穿越该带的读数为真，1098px，高层窗口零 DOWN。仅证明该探针窗口行为 |
| `mcp_dense_point`、`mcp_unknown` | 分别用手机 HTTP MCP 重做密排坐标与 L3 子例，每例重新初始化 | 物理断言同对应场景，核对首次结果与 `status(P)` 的 outcome、effect 及警告。不得假定 HTTP MCP 与 REST 会话共享调用方身份 |

所有成功例都分列 `effect.state`。除明确要求 `observed` 的长列表外，`unknown` 时记录观察状态、可得的物理证据及未能判定的项。[公开 Effect](../../../../internal/protocol/responses.go#L550-L570) 只有 `state`，内部原因不可得时如实标注，不能写成效果推断通过。若出现 `not_observed` 与可证明的同向位移矛盾，或轨迹完整却由错误容器滚动，需分诊并记录，不能以 `executed` 代替闭环。梯队、精确签名、非法清单与合成损坏证据主要由 §8.1 证明，不从无警告反推 L1/L2。

#### 8.2.3 部署、独立探针与清理

1. **先构建并核验双端产物。** 主代理从同一干净实现提交执行 `./scripts/build-release.ps1` 和 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。运行 `./scripts/build-host-tools.ps1` 替换 Windows 的 `build/mcp-probe.exe` 与 `build/host-tools-manifest.json`，再用 `./scripts/build-host-tools.ps1 -VerifyOnly` 核对磁盘文件。比对双清单源码、版本、工具目录指纹与手机 `0.83.0 / 59 / 87`。另运行 `./scripts/build-probe.ps1 -Isolated`，核对 `android-control/build-probe/test-target/probe.apk` 的包名、签名连续性、大小及 SHA-256。测试 APK 独立于正式单 APK 交付。
2. **核实设备和会话。** 按 [AGENTS.md](../../../../AGENTS.md) 第 26 条，安装前先查 `adb devices -l`、`adb forward --list` 和目标归属，指定序列号建立或复用 `18881→18880`、`18883→18882`，认证调用和独立探针前复核。OnePlus 仅读 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，Windows 先读用户级变量，空时回退进程变量。不得回显密钥、用明文命令行传递或写入仓库、日志、验证记录。缺失或核对后仍 401 时请用户检查对应变量，不跨机试钥、不轮换。暂停新会话，按[发行规范](../../../../docs/release.md#L84-L88)结束本次受控的旧会话，有借入任务先按归属交还。不擅自结束其他会话，不能确认已结束时不覆盖。
3. **覆盖安装。** 先用 `adb -s <serial> install --no-incremental -r android-control/build-probe/test-target/probe.apk` 安装测试夹具。若做新旧对照，使用同一夹具哈希、同屏和同一驱动，在升级前取得可比基线，再结束该会话并确认无活动会话。旧环境不可用则注明缺失。通过前述核验后用 `adb -s <serial> install -r build/release/control.apk` 同签名覆盖正式控制 APK，保留 App 私有数据和配对。失败保留现场，不降级、不卸载、不清库。启动控制 App 和手机 HTTP MCP，核对授权、虚拟模式、`/health` 发行号与契约、认证 `status.can_start`。
4. **独立验证。** 按[运行手册](../../../../docs/runbook.md#L87-L94)通过双端口转发运行下列已核验的 Windows 独立进程。此项验证手机 HTTP MCP 和会话，不充当滚动实测。确认其会话已结束，再执行 §8.2.2 的探针 App 矩阵。私有配置限仓库外临时文件，成功失败均清理并结束所属会话，只移除本次创建的转发。依赖 Agent 的配置和重连由用户处理。

```powershell
./build/mcp-probe.exe -transport http-remote -config '<仓库外私有配置路径>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

### 8.3 记录

归档时写 `maintenance/verification/scroll-start-anchored-trajectory-and-tiers.md`。注明实现提交、设备与环境、实际执行的构建与复现指令（去除敏感值及设备命令正文）、先红和反向对照、基准与两份全量结果、探针 APK 哈希、控制 APK 清单与覆盖结果。逐场景分列前置条件、请求档位、期望/实测手指行程、容器位移、非目标响应、错误/警告、outcome、effect、后观察与未覆盖项。分开记录主机磁盘替换、独立进程 `RESULT PASS` 与依赖方切换。禁止把合成推演写成实测、把探针行为外推为第三方应用已通过。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 拟实施边界 |
| --- | --- |
| 用户明确保留 | `ACTION_DOWN` 起点锚定，包括跨窗遮挡。`MOVE/UP` 不作硬遮挡判断，终点只需在屏内 |
| 用户指定验收 | 全部实机行为场景只用隔离探针 App。保留三项发布交付，主代理亲测 |
| R2 范围 | 生产逻辑限 Go 引擎。新 Java 夹具只在测试包，正式控制 App 仅生成版本常量 |
| 行程与分级 | 按 `R_T` 计算。L1/L2 共同最大化行程，等长优先 L1。无良性解才进 L3，风险优先。无解 L4 |
| 风险与身份 | 同视口仅豁免自身。方向冲突子级进 L3。局部外部绘制前景且明确同轴仍硬禁。坐标先过滤窗口，再限分支回退 |
| 重验与归因 | 风险键含来源与证据，旧段超额容差取 `max(8,D_f/50)`。按可行域扣无主覆盖计算贡献。判稳按等级计算起点余量 |
| 线协议与发布 | 计划 `0.83.0 / contract_version 59 / versionCode 87`，不新增开关或线字段 |

### 9.2 未决

两项用户指定边界按上表执行。其余判据为本修订稿的具体选取，随完整方案交用户确认。提案通过审阅不等于实施授权，确认前不改生产实现、测试 App、版本或正式文档。

---

## 10. 实施顺序

1. 用户确认后，复核 HEAD 和版本。主代理先补基线可运行的失败复现并记录根因和同类路径。几何、坐标及重验用例可分组准备。
2. 实现按方向的外部证据、子级分类、可行域、统一搜索与归因。同步迁移直接入口和单元断言，验证 1px 边界、同级排序、硬禁区与取消。
3. 接入其余入口、窗口筛选、重验、遮罩过滤、拒绝交付及判稳。完成反向对照和性能基准。测试 App 及驱动可与步骤 2–3 独立开发，按 §8.2 确定试验读数，实际部署由主代理承担。
4. 修改 `release/versions.json`，运行 `./scripts/generate-version.ps1` 和 `-Check`。仅同步源码已具备的正式文档，独立只读文档审计并修正复检，审计中不改送审文件。
5. 代码和文档收敛后主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`，核对非引擎全部包和引擎全部分组，不为碰结果重复跑。验证通过后先提交实现、测试夹具、版本与正式文档，尚未跟踪的两份确认稿也随实现提交入库，状态仍为“提案，未实现”。提交说明记审计结论与审阅取舍。
6. 确认 `git status --porcelain` 为空，从该实现提交按 §8.2.3 构建手机控制 APK、替换 Windows 主机探针并核验双清单，另构建测试 APK。核实归属并结束活动会话，同签名覆盖安装。先验独立进程与手机 HTTP MCP，再完成仅限探针 App 的实机闭环。按 §8.3 记录实际覆盖，失败先分诊。
7. 按[流程 §7](../../../process.md#L181)将两份文件一并移至 `maintenance/proposals/implemented/scroll-start-anchored-trajectory-and-tiers/`，改写链接并复查。补实现 hash、§11 与验证记录，在 §11.2 或验证记录中保留审阅取舍，缺口写明理由，单独提交归档。

---

## 11. 实现结果

实现提交：`4a98fa1`。探针夹具修正提交：`2c6b9a3`。实现与验证记录：[滚动起点锚定轨迹与四级分级验证记录](../../../verification/scroll-start-anchored-trajectory-and-tiers.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| `§4` 起点锚定、二维可行域与四级阻塞分级 | `internal/engine` 滚动规划与候选归因，按 `ACTION_DOWN` 选择起点，统一 ref、祖先提升、轴向回退、内层委托和坐标入口 |
| `§4.4–§4.6` 风险签名、重验与判稳 | `internal/engine` 风险来源和证据重验、同容器重选、局部遮罩过滤及三帧位移判稳 |
| `§5` 协议与版本 | 正式文档、版本源和生成常量同步为 `0.83.0 / 59 / 87` |
| `§8.1` 单元验证 | 引擎 1108 个顶层测试和非引擎 19 个包通过，详见验证记录 |
| `§8.2` 实机探针 | `ScrollTrajectoryActivity` 与 `scroll_trajectory_cases.py` 覆盖 16 个物理场景和 2 个 MCP 场景，全部在 `com.mobileuse.probe` 中完成 |
| `§8.2.3` 发布交付 | 正式控制 APK、Windows `mcp-probe.exe`、独立探针 APK 构建并核验，控制 APK 已同签名覆盖安装且保留私有数据 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 跨窗触摸前提 | 按用户确认保留。`ACTION_DOWN` 选定接收窗口后，MOVE/UP 不增加硬遮挡门禁，窗口穿越由 `window_pass` 探针读数证明 |
| 实机范围 | 按用户确认全部使用 `com.mobileuse.probe`。未把探针结果外推为第三方 App、其他 ROM 或自定义事件分发结论 |
| 方向与档位 | 实机矩阵主要执行 `down/page`，另有 `amount_960` 和 `amount_961` 的 1px 对照。`up`、`left`、`right` 和第三方页面未作实机结论，精确规划边界由单测覆盖 |
| 文档审查 | 用户明确要求跳过本次正式文档审查门禁，故未启动独立 docs 审计。该决定已在实现提交和验证记录中保留 |
| 探针夹具修正 | 实现提交后补充 `2c6b9a3`，修正横向内容测量、窗口点位、MCP 会话启动和场景隔离。生产引擎语义未因这些修正改变 |

---

## 附：本提案不改变的事项

- `android-control/app/` 生产控制 App 业务源码（无障碍树采集、`getRegionInScreen` 窗口枚举、AIDL 与事件注入逻辑；仅由 `scripts/generate-version.ps1` 更新生成版本常量）。
- `/api/*` 请求与响应 JSON Schema、错误码集合、`warning.code` 枚举（`ambiguous_point` / `overlapped_point` / `overlapped_trajectory`）与共同 `contract_version`（保持 `59`）。
- `tap`、`long_press`、`text`（含聚焦绑定、写入核验与 `submit_ref`）、`double_tap`、`pinch`、原始 `swipe(from, to)` 与 `key` 的全部静态规划、重验与派发语义。
- `computeScrollEffect` 的滚动效果推断判据与 `scroll` 注入时长档位（`500/450/400/300ms`）。
- 会话唯一权威、单普通工作位与读队列 FIFO（6 项、45 秒）、STOP 不等待、`O` 单向消费、5 秒逻辑交接、恢复屏障、日志白名单原则与 `notify` 消息边界。
