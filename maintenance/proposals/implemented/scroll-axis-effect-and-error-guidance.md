# 提案：收紧 scroll 轴向推断、在 MCP 文本显式输出 effect=unknown 并补全无滚动容器提示

状态：已实现（实现提交 f3ac9eeef854f8a44ea12a5959cc2849d274c5c2，2026-12-31）。
[实现与验证记录](../../verification/scroll-axis-effect-and-error-guidance.md)
基线提交：`e8bed5b853f0299216ef901fb14d341ac61c2a4a`（分支 `master`，`2026-12-31`）。
适用范围：`observation` 公开树构建中的 `scroll` 容器轴向投影（`Node.axis`）、`engine` 静态滚动目标拒绝文案（`invalid_target(no_scroll_container)` 与 `unsupported_node_action(not_scrollable)`）、MCP `result v4` 文本层的 `effect` 投影与 `act` 工具描述面、独立探针 `scripts/mcp-probe`、验证用探针应用 `com.mobileuse.probe` 及正式文档与发布交付。
影响范围：`internal/observation/build.go`、`internal/observation/scroll_axis_test.go`、`internal/engine/scroll.go`、`internal/engine/scroll_touch_layers.go`、`internal/engine/error_message_slim_test.go`、`internal/engine/scroll_test.go`、`internal/engine/scroll_overlay_test.go`、`internal/engine/scroll_axis_amount_test.go`、`internal/mcp/result_text.go`、`internal/mcp/schema.go`、`internal/mcp/discovery_test.go`、`internal/mcp/result_text_test.go`、`internal/mcp/result_text_v4_test.go`、`internal/mcp/result_manifest_test.go`、`internal/mcp/result_parity_test.go`、`scripts/mcp-probe/result_v4.go`、`scripts/mcp-probe/result_semantics.go`、`scripts/mcp-probe/result.go`、`scripts/mcp-probe/result_modes_test.go`、`scripts/mcp-probe/probe_test.go`、`android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java`、`release/versions.json` 及生成版本文件、`docs/`、`maintenance/verification/`（不触及 `eval/`）。
契约（`/api/*` 字段与 `contract_version`）：**不改变 `/api/*` 与 `/v1/control/sync` JSON 线格式及 `contract_version`（保持 `80`）**；但改变 `Node.axis` 服务端投影判据（含 `ScrollClassAxis` 与固定单轴级对齐）、两处静态 `error.message` 受控模板、MCP `result v4` 文本层 `effect=unknown` 显式规则与 `act` 工具描述（导致 14 工具目录指纹 `CatalogFingerprint` 与 `TestDiscoveryContent` 摘要变化），且旧版 `scripts/mcp-probe` 硬拒绝 `effect=unknown`。按 [发布规范](../../../docs/release.md#2-单一版本源) 实施时递增 `release_version`（`0.110.0` → `0.111.0`）与 `android_version_code`（`116` → `117`）、更新 `source_commit`，保持 `contract_version=80`，并以双清单校验 `CatalogFingerprint` 与同提交构建的 `build/mcp-probe.exe` 保证双端对齐（实施前重新核对 [versions.json](../../../release/versions.json)，本提案落盘不修改版本源）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[build.go](../../../internal/observation/build.go)、[scroll_axis_test.go](../../../internal/observation/scroll_axis_test.go)、[scroll.go](../../../internal/engine/scroll.go)、[scroll_ref_plan.go](../../../internal/engine/scroll_ref_plan.go)、[ref_overlap_scroll.go](../../../internal/engine/ref_overlap_scroll.go)、[scroll_touch_layers.go](../../../internal/engine/scroll_touch_layers.go)、[scroll_overlay.go](../../../internal/engine/scroll_overlay.go)、[act_target_shared.go](../../../internal/engine/act_target_shared.go)、[error_message_slim_test.go](../../../internal/engine/error_message_slim_test.go)、[scroll_axis_amount_test.go](../../../internal/engine/scroll_axis_amount_test.go)、[result_text.go](../../../internal/mcp/result_text.go)、[schema.go](../../../internal/mcp/schema.go)、[discovery_test.go](../../../internal/mcp/discovery_test.go)、[result_text_test.go](../../../internal/mcp/result_text_test.go)、[result_text_v4_test.go](../../../internal/mcp/result_text_v4_test.go)、[result_manifest_test.go](../../../internal/mcp/result_manifest_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[result_v4.go](../../../scripts/mcp-probe/result_v4.go)、[result_semantics.go](../../../scripts/mcp-probe/result_semantics.go)、[result.go](../../../scripts/mcp-probe/result.go)、[result_modes_test.go](../../../scripts/mcp-probe/result_modes_test.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go)）。

---

## 0. 摘要

OnePlus 虚拟屏实机测试暴露出四项 `scroll` 相关可用性问题：① `effect=unknown` 在 MCP 文本层被条件省略，导致约四成已执行滚动缺失 `effect=` 行；② 嵌套容器错滚外层时因容器平移且相对位移为 0 落入 `effect=unknown` 并在文本层静默消失；③ `scroll` 容器 `axis` 在双列瀑布流、混合横纵布局与 `ViewPager` 单页结构下出现方向反判与跨帧 `x ↔ y` 跳变；④ 无 `scroll` 节点页面的 `no_scroll_container` 拒绝文案缺少 `swipe` 备选指引。

本提案选定**不升级 `/api/*` 契约号的最小收口组合（1B + 2A + 3B + 4B）**：在 `internal/observation` 以“固定单轴原生类优先 + 交轴全量公共相交 + 主轴基本单调 + 双项容器几何一致 + 禁止 `ViewPager` 解包单页壳”保守收紧 `populateScrollAxes`（宁缺毋滥，不输出错轴），并令 `ScrollClassAxis` 对齐固定单轴级以消除 `engine` 对竖向 `ViewPager2` 的误判；在 `internal/mcp` 与 `scripts/mcp-probe` 取消 `effect=unknown` 文本层条件省略，统一显式输出 `effect=observed|not_observed|unknown`；在 `internal/engine` 按全页原始滚动容器存在性与未遮挡可执行候选（`executable=true`）分级输出 `no_scroll_container` 与非装饰 `not_scrollable` 的静态受控 `error.message`（无滚动容器提示改用 `swipe`，存在可执行候选提示改用 `details.candidates`，其余——全被前景遮罩拦截或仅剩不可执行/正交候选——保持保守原句，既不鼓励盲滑也不误导指向不可执行容器）。**明确不修改** `/api/*` JSON 结构、**不新增**外层错滚协议字段或 `warning` 码、**不改动** `computeScrollEffect` 双参照判据与 `observation.quality` 隐藏规则；实机闭环在受控探针应用 `com.mobileuse.probe` 上完成。

---

## 1. 问题

### 1.1 现象与代价

基于 OnePlus 实机测试报告（虚拟屏 `1264x2780`，230 次 MCP 调用，含 13 次 `act.scroll`）中 `scroll` 相关的四个条目：

1. **MCP 文本层高频缺失 `effect=` 字段**：12 次已执行 `scroll` 中至少 5 次（`P3439_251`、`P3439_269`、`P3439_320`、`P3439_387`、`P3439_414`，约 42%）因 `effect.state == "unknown"` 在文本层被完全省略。调用方在同一会话中时而看到 `effect=observed`/`effect=not_observed`，时而整行消失，难以即时区分“引擎判定证据不足”与“字段未产生”，且与同信封显式输出 `visual_change=unknown`、`app.package_state=unknown` 的口径不一致。
2. **嵌套容器物理滚中外层时缺乏明确信号（`P3439_251`）**：对嵌在外层 `n612` 内的子滚动容器 `n618`（`35,490,1229,1309`）请求 `scroll(direction="down", amount="step")` 后，外层 `n612` 实际滚动 `-143px`，带动 `n618` 自身由 `y=490` 移至 `347`、其兄弟 `n566` 由 `1526` 移至 `1383`，`n618` 内部相对位移为 `0`。引擎正确判定 `effect=unknown`（拒绝把外层平移谎报为内层 `observed`），但文本层将 `effect=unknown` 隐藏后，调用方只看到无 `effect=` 行与增量坐标变化。
3. **`scroll` 容器 `axis` 反判与跨帧跳变**：双列竖向瀑布流容器（如小红书首页 `n16`）在相邻帧之间出现 `axis=x`（`O8467_184`）→ `axis=y`（`O8467_185`）→ `axis=x`（`O8467_202` `n434`）跳变；另一含纵向帖子列表的容器（`n5515`）亦报 `axis=x`。错误 `axis` 不仅误导调用方读树，还在坐标滚动、子项提升和认领后重验阶段引发错误拒绝（`422 axis_mismatch` 或 `409 target_changed(capability_changed)`）。
4. **无 `scroll` 节点页面的拒绝文案缺乏备选操作指引（`P3439_238`）**：在整棵无障碍树完全没有 `role=scroll` 节点的页面（如小红书笔记详情、贴吧首页与帖子详情）上发起 `act.scroll({x,y})` 返回 `422 invalid_target`（`reason=no_scroll_container`，`scope=point`），`message` 仅为 `"该坐标不落在可滚动容器内"`，未区分“整页未上报任何滚动容器”与“坐标未命中页内其他滚动容器”，也未提示在确认页面可滑时可改用 `swipe`。

### 1.2 证据链

按四条独立通路逐项取证（均以基线 `e8bed5b8` 为准）：

#### 通路一：`effect=unknown` 的协议、投影与探针锁定
1. `protocol.Effect` 在 [responses.go:535-562](../../../internal/protocol/responses.go#L535-L562) 与 [decode_response.go:451-469](../../../internal/protocol/decode_response.go#L451-L469) 固定为单成员封闭对象 `{"state":"observed|not_observed|unknown"}`；[act.go:657, 674, 688-708](../../../internal/engine/act.go#L657) 覆盖 `OutcomeExecuted`，[act_uncertain.go:94](../../../internal/engine/act_uncertain.go#L94) 覆盖 `OutcomeUncertain`，[engine.go:1706-1713](../../../internal/engine/engine.go#L1706-L1713) 覆盖 `status(P)` 与重复 `P` 回放，均写入完整三态。
2. [result_text.go:520-529](../../../internal/mcp/result_text.go#L520-L529) 调用 `renderEffectV4`（[result_text.go:754-770](../../../internal/mcp/result_text.go#L754-L770)），第 766–768 行特判 `if state == protocol.EffectUnknown { return "", true }` 吞掉 `effect=` 行；[schema.go:368](../../../internal/mcp/schema.go#L368) 写作 `Compare edge items with effect (missing = unknown).`；[mcp.md:129, 182, 209](../../../docs/mcp.md#L129) 与 [integration.md:153](../../../docs/integration.md#L153) 记录该条件省略规则。
3. 单测解码器 [result_text_test.go:681-684](../../../internal/mcp/result_text_test.go#L681-L684) 本身按任意 token 解析 `effect=`，但比对 oracle [result_text_test.go:2039-2043](../../../internal/mcp/result_text_test.go#L2039-L2043)、[result_text_v4_test.go:287-288](../../../internal/mcp/result_text_v4_test.go#L287-L288)、[result_manifest_test.go:304-311](../../../internal/mcp/result_manifest_test.go#L304-L311) 与 [result_parity_test.go:186, 240-241](../../../internal/mcp/result_parity_test.go#L186) 断言 `unknown` 缺席；`act` 描述变更同时影响 [result_parity_test.go:710](../../../internal/mcp/result_parity_test.go#L710)（`TestCatalogFingerprintBaseline`）与 [discovery_test.go:19-29](../../../internal/mcp/discovery_test.go#L19-L29)（`TestDiscoveryContent`，锁定 `ServerInstructions() + CatalogSnapshot()` 摘要）。
4. `scripts/mcp-probe` 硬拒绝文本层出现 `effect=unknown`：[result_v4.go:776-778](../../../scripts/mcp-probe/result_v4.go#L776-L778) 与 [result_v4.go:2143-2147](../../../scripts/mcp-probe/result_v4.go#L2143-L2147) 报 `text_result_effect_unknown_present`；[result_semantics.go:235-252](../../../scripts/mcp-probe/result_semantics.go#L235-L252) 在 `both` 模式下要求 `unknown` 缺席否则报 `both_mode_effect_mismatch`；[result.go:653-667](../../../scripts/mcp-probe/result.go#L653-L667) 在 `textOnly` 模式容许 `effect` 缺席且将 `unknown` 判为 `text_effect_state_invalid`（放行未来合法 token 如 `"moved"`）；[probe_test.go:1158-1163, 3268-3272](../../../scripts/mcp-probe/probe_test.go#L3268-L3272) 在伪文本生成与 `both` 验收中跳过 `unknown` 行。

#### 通路二：嵌套容器物理错滚外层与 `computeScrollEffect`
1. `resolveScrollRefPlan`（[scroll.go:495-531](../../../internal/engine/scroll.go#L495-L531)）对显式 `role=scroll` 目标调用 `directAxis`（[scroll_ref_plan.go:10-45](../../../internal/engine/scroll_ref_plan.go#L10-L45)）：对通用类（`ScrollClassAxis == ""`）且非扁平条带（`cross < 2*span || span*4 >= ref`）的容器（如 `1194×819` 的 `n618`），即使公开 `axis=x` 或 `axis=""` 仍返回 `true` 并按 `scroll_direct` 规划；若物理触摸落入 Android 后由外层滚动容器消费，`n618` 自身随外层刚性平移。
2. `computeScrollEffect`（[scroll.go:1915-2184](../../../internal/engine/scroll.go#L1915-L2184)）仅匹配规划容器 `frame.containerIndex`：容器 `Top` 移动后 `containerUnchanged` 为 `false`（[scroll.go:1972](../../../internal/engine/scroll.go#L1972)）；双参照校验（[scroll.go:2074-2095](../../../internal/engine/scroll.go#L2074-L2095)）要求屏幕位移 `absolute` 与容器相对位移 `relative` 同时满足 `>= 4px` 且同向，内部相对位移为 `0` 时不判 `observed`（由 [scroll_effect_test.go:556-564](../../../internal/engine/scroll_effect_test.go#L556-L564) `content_follows_container` 显式锁定）；负证据（[scroll.go:2149](../../../internal/engine/scroll.go#L2149)）要求 `containerUnchanged == true` 亦不成立；最终走 [scroll.go:2168-2169](../../../internal/engine/scroll.go#L2168-L2169) 返回 `unknown`（日志 `reason=container_changed`）。

#### 通路三：`populateScrollAxes` 与 `inferScrollAxisFromChildren` 的四处判据缺陷
1. **双列/多列网格命中 `AxisX` 公式**（[build.go:666-671, 749-785](../../../internal/observation/build.go#L666-L671)）：`scrollAxisMinItems = 2`。
   - 2 张并排卡片（如竖向双列瀑布流首行 `(16,280,624,1300)` 与 `(640,280,1248,1200)` 位于 `1264×2340` 竖长容器内）：`spanX=624 >= 2*spanY(50)`、`sumDX=624 >= 2*sumDY(50)`、`overlapY=1 (100% >= 50%)` → 直接输出 `axis=x`。
   - 2 行 × 2 列（4 张）卡片（行 1 左右中心 `(320,440)`、`(944,440)`，行 2 左右中心 `(320,740)`、`(944,740)`，或第 2 行被底边裁剪使 `spanY <= spanX/2`）：`spanX=624 >= 2*spanY(300)`、`sumDX=1872 >= 2*sumDY(300)`、`overlapY=2/3 >= 50%` → 同样输出 `axis=x`！现有测试 [scroll_axis_test.go:156-167](../../../internal/observation/scroll_axis_test.go#L156-L167) 仅覆盖正方形 400×400 网格（`spanX == spanY`），未覆盖扁卡片或底边裁短的二维网格。
   - 顶部横排子项 + 下方竖排列表（前 16 项内横向对占主导）同样因未校验交轴不分离与主轴单调而误判 `axis=x`。
2. **子布局无条件覆盖强单轴原生类名**（[build.go:693-697](../../../internal/observation/build.go#L693-L697)）：`populateScrollAxes` 先调用 `inferScrollAxisFromChildren`，非空即覆盖 `inferScrollAxisFromClass`（[scroll_axis_test.go:128-140](../../../internal/observation/scroll_axis_test.go#L128-L140) 甚至要求给 `HorizontalScrollView` 标 `AxisY`）。导致原生单轴 `NestedScrollView`/`ScrollView`/`ListView` 在仅露出双列首行时被覆写为 `axis=x`，而原生横向 `ViewPager` v1 也可被单页内竖排控件覆写为 `axis=y`。
3. **单子项包装解包误伤 `ViewPager` / `ViewPager2` 且 `ScrollClassAxis` 未区分 `ViewPager2`**（[build.go:701-725, 739-741](../../../internal/observation/build.go#L701-L741)）：`if len(items) == 1 && items[0].Role != protocol.RoleScroll` 不区分普通内容壳与分页器的当前页根容器，当 `ViewPager`/`ViewPager2` 挂载单个非滚动页面根且页内子项竖排时被反判为 `axis=y`，下一帧解包失败又跳回类名 `axis=x`。同时，`observation.ScrollClassAxis` 的全部 3 处调用均在 `internal/engine`（[scroll_ref_plan.go:30-36](../../../internal/engine/scroll_ref_plan.go#L30-L36)、[ref_overlap_scroll.go:72-84](../../../internal/engine/ref_overlap_scroll.go#L72-L84)、[ref_overlap_scroll.go:122-127](../../../internal/engine/ref_overlap_scroll.go#L122-L127)），且均将其作为“物理固定单轴”覆写或否决子项推断的 `n.Axis`；若 `ScrollClassAxis` 继续对支持竖向的 `ViewPager2` 返回 `AxisX`，会与竖向 `ViewPager2` 的公开 `AxisY` 冲突，并误阻断单页竖向 `ViewPager2` 的直接 `ref` 竖滑。
4. **底层事实与下游连锁**：[types.go:125-126](../../../internal/device/types.go#L125-L126) 与 [tap_evidence.go:57](../../../internal/android/tap_evidence.go#L57) 仅采集布尔 `scrollable`。错误或跳变的 `node.Axis` 直接进入 [scroll.go:308-313](../../../internal/engine/scroll.go#L308-L313)（坐标与子项提升报 `422 axis_mismatch`）、[scroll.go:1187-1197](../../../internal/engine/scroll.go#L1187-L1197)（跨帧翻转导致重验报 `409 target_changed(capability_changed)`）、[settle_gesture.go:449-453](../../../internal/engine/settle_gesture.go#L449-L453)（三帧判稳失效）与 [ref_overlap_scroll.go:70-87](../../../internal/engine/ref_overlap_scroll.go#L70-L87)（子滚动分级错归为正交让位）。

#### 通路四：`no_scroll_container` 与同类 `not_scrollable` 的静态拒绝文案与遮罩/可执行性边界
1. 坐标入口 [scroll_touch_layers.go:171-175](../../../internal/engine/scroll_touch_layers.go#L171-L175) 在 `len(s.owners) == 0` 时调用 `newScrollInvalidTargetError(staticReasonNoScrollContainer, tapStaticScopePoint, "", "")`（[scroll.go:919-920](../../../internal/engine/scroll.go#L919-L920)，固定文案 `"该坐标不落在可滚动容器内"`），随后以 `collectPageScrollCandidates`（[act_target_shared.go:640-682](../../../internal/engine/act_target_shared.go#L640-L682)）+ `buildFilteredScrollCandidates`（[scroll_overlay.go:486-512](../../../internal/engine/scroll_overlay.go#L486-L512)）附加候选。
2. **同类核查**：`ref` 入口 [scroll.go:576-588](../../../internal/engine/scroll.go#L576-L588) 在无滚动祖先且无唯一内层兜底时调用 `newScrollUnsupportedError(reason, ...)`，仅当 `reason == staticReasonNotScrollable`（[scroll.go:944-945](../../../internal/engine/scroll.go#L944-L945)，固定文案 `"目标节点及其祖先中不存在可滚动容器"`；不包含 `targetMissingSwipe` 的 `target_missing_action` 分支）属于本次同类入口，同样执行 `collectPageScrollCandidates` + `buildFilteredScrollCandidates`；装饰摘要直拒位于 [scroll.go:472-474](../../../internal/engine/scroll.go#L472-L474)，不收集全页候选。
3. **关键安全与可执行性区分**：
   - `collectPageScrollCandidates` 返回整页全部可见、启用的 `role=scroll` 容器（`entries`），而 `buildFilteredScrollCandidates` 仅剔除被前景遮罩挡住的候选，并调用 `buildStaticCandidates`（`executableOnly=false`，[act_target_shared.go:513-599](../../../internal/engine/act_target_shared.go#L513-L599)）按 `executable` 稳定降序生成至多 4 个候选，**不会剔除 `executable=false` 的正交或受阻容器**。
   - 因此：① 仅当 `len(entries) == 0` 才证明整页确实无 `role=scroll` 节点，可提示改用 `swipe`；② 仅当 `candidates` 中存在至少一个 `executable=true` 项（按降序即 `candidates[0]["executable"] == true`）才引导改用 `details.candidates`，避免在“顶部横轮播 + 下方不可滚正文”页面把竖滑调用方误导去滚 `executable=false` 的横向轮播；③ 当 `len(entries) > 0` 但无 `executable=true` 候选（含全被前景遮罩挡住 `len(candidates) == 0` 以及仅有正交/受阻 `executable=false` 候选）时，保持原保守文案且不提示盲滑 `swipe`。

### 1.3 为什么直觉会出错

- **把 `computeScrollEffect` 放宽为“只要容器平移就判 `observed`”**：会直接破坏 [scroll_effect_test.go:556-564](../../../internal/engine/scroll_effect_test.go#L556-L564) 的双参照防线，把吸顶栏折叠或外层错滚谎报为目标内层滚动成功，误导调用方继续对错误容器发力。
- **在 `axis` 推断里加入跨帧状态粘性（记忆上一帧 `axis`）**：违背 `populateScrollAxes`（[build.go:676](../../../internal/observation/build.go#L676)）“同一采集确定性投影、不依赖历史帧”的无状态设计；若首帧误判，粘性会把错误锁死到整个会话。
- **把 `ViewPager2` 也归入强制固定横向类名**：`androidx.viewpager2.widget.ViewPager2` 支持 `ORIENTATION_VERTICAL`（如竖向全屏翻页流），仅 `ViewPager`（v1）与 `HorizontalScrollView` 是物理固定横向类；对 `ViewPager2` 正确做法是禁止解包单个页面壳、保留多页直接子项判断、单页回退类名默认 `x`。
- **只看 `len(candidates) == 0` 就提示“改用 `swipe`”**：当页面被全屏遮罩/弹窗盖住时，前景过滤也会使 `candidates` 为空（[scroll_overlay_test.go](../../../internal/engine/scroll_overlay_test.go)）；必须以过滤前 `len(entries) == 0` 作为“页面未上报可滚动容器”的唯一充分条件。
- **直接对无 `scroll` 容器页面把 `act.scroll` 静默降级为裸 `swipe`**：会绕开显式裸滑动语义与静态拒绝不消费 `O` 的安全边界，在不可滑页面引发误返回或误拖拽。

---

## 2. 目标与非目标

### 目标

1. **G1（保守、确定、无跨帧跳变的 `scroll` 轴向投影）**：在纯 Go 零额外设备 I/O 下，消除双列/多列瀑布流与混合布局误标 `axis=x`、强单轴原生容器被子项反杀、以及 `ViewPager`/`ViewPager2` 解包单页壳导致的轴向反转与跨帧跳变；令 `ScrollClassAxis` 对齐固定单轴级，消除 `engine` 对竖向 `ViewPager2` 的冲突；证据不足时稳定省略 `axis`（未知）。
2. **G2（MCP 文本层完整三态 `effect` 投影）**：`result v4` 文本层对合法闭合 `effect` 对象统一输出 `effect=observed` / `effect=not_observed` / `effect=unknown`（不再条件省略 `unknown`）；同步更新 `act` 工具描述、MCP 单测（含 `TestDiscoveryContent` 与 `CatalogFingerprint`）与 `scripts/mcp-probe`，保持 `observation.quality` 继续严格隐藏。
3. **G3（按遮罩、容器与可执行性事实分级的静态拒绝提示）**：对坐标 `no_scroll_container` 与非装饰 `ref` 的 `not_scrollable`（不含 `target_missing_action`），在 `len(entries) == 0` 时提示当前页面未上报可滚动容器、确认可滑可改用 `swipe`；在存在 `executable=true` 的未遮挡候选时提示改用 `details.candidates`；在 `len(entries) > 0` 但无 `executable=true` 候选（全被前景遮罩拦截或仅剩正交/受阻不可执行候选）时保持原保守文案。不改变任何 `code`、`details` 键、`HTTPStatus`、`outcome` 或 `recovery`。
4. **G4（文档、探针与发布闭环）**：同步更新正式 `docs/`（通过独立只读文档审计 clean）、更新 `release/versions.json`（递增 `release_version` 与 `android_version_code`、更新 `source_commit`，保持 `contract_version=80`）、更新 `CatalogFingerprint`，并按 AGENTS.md 第 19、24、26 条完成手机单 APK 覆盖安装、探针应用 `com.mobileuse.probe` 最小实机闭环及 Windows `build/mcp-probe.exe` 替换与独立验收。

### 非目标

- **不改变 `/api/*` 与 `/v1/control/sync` JSON 线格式或 `contract_version`**：不向 `Result.effect` 新增 `reason`/`container_ref`/`outer_ref` 等成员，不新增 `warning` code 或 `result v4` 派生 `note`。
- **不改动 `computeScrollEffect` 的位移/换血/双参照判据，不修改 `directAxis` 与重叠分类的控制流逻辑**（`engine` 仅经 `observation.ScrollClassAxis` 对齐固定单轴级自然消除对竖向 `ViewPager2` 的误覆写）。
- **不改动 Android 采集层、Shizuku UserService 或固定制品 `third_party/uiautomator`**（不新增 `ACTION_SCROLL_*` / `CollectionInfo` XML 属性）。
- **不改动 `observation.quality` 在 MCP 文本与描述面的严格隐藏规则**。
- **不改动装饰摘要直拒 `not_scrollable`（[scroll.go:472-474](../../../internal/engine/scroll.go#L472-L474)）与 `targetMissingSwipe`（`target_missing_action`，[scroll.go:578-579](../../../internal/engine/scroll.go#L578-L579)）的既有文案与行为**。
- **不触及 `eval/` 离线评测集**（`eval/tests/test_discovery_projection.py:143` 的历史摘要基线已滞后于 `6bf2dc1`/`e8bed5b`，留待独立 `eval` 同步任务处理）。
- **不依赖第三方生产 App（小红书、贴吧、DeepSeek 等）或个人数据作为实机验收前提**；实机闭环统一在受控探针应用 `com.mobileuse.probe` 上执行。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持现有 `axis` 公式、`effect=unknown` 隐藏与原有拒绝文案 | 零 | 双列瀑布流继续误标 `axis=x` 并跨帧跳变触发重验 `capability_changed`；~42% 滚动缺 `effect=` 行；无 `scroll` 页面无 `swipe` 指引 |
| **R2（选定）不改契约的最小收口（1B + 2A + 3B + 4B）** | `observation` 收紧 `populateScrollAxes`（固定单轴类优先 + 交轴全量相交 + 主轴单调 + 双项几何一致 + 禁 `ViewPager` 解包单页壳），并令 `ScrollClassAxis` 对齐固定单轴级；`mcp`/`mcp-probe` 显式输出 `effect=unknown`；`engine` 按 `entries` 与 `executable=true` 候选分级 `no_scroll_container` 与非装饰 `not_scrollable` 受控文案；保持 `contract_version=80`、递增发行号与 `versionCode` | 改动跨 `observation`/`engine`/`mcp`/`mcp-probe`/`docs/`；`CatalogFingerprint` 与 `TestDiscoveryContent` 变化；旧版 `mcp-probe` 拒收 `effect=unknown`，须同版替换探针；少量仅 2 个子项的通用 `RecyclerView` 在正交形态下退回省略 `axis`（未知） | 同轴嵌套由 Android `NestedScrolling` 物理转交外层滚动时，仅显式给 `effect=unknown`（需结合随附 `tree v8 delta` 坐标变化判断），不单独点名外层容器 `ref`；本身确为 `ViewPager` 包裹无 `scrollable` 竖列表的页面仍如实输出 `axis=x` |
| **R3 升契约版（含外层错滚结构化反馈 2B，契约 80→81）** | 在 R2 基础上扩展 `Result.effect`（增 `outer_ref`/`reason`）或新增 `scroll_outer_moved` `warning` + `note`，并在 `computeScrollEffect` 命中 `container_changed` 时向上重扫滚动祖先 | **必须递增 `contract_version`（80→81）**，改 `protocol`/`engine`/`mcp`/`diagnose`/`mcp-probe`/`docs/`，增加祖先对比复杂度与新枚举维护负担 | 外层非滚动容器（如 `AppBarLayout` 折叠）或外层同样 `container_changed` 时仍退回普通 `unknown`；为低频嵌套边界抬升全线契约成本过高 |
| **R4 跨层改造 Android 采集滚动方向动作位（3C）** | 修改 `third_party/uiautomator` / Java 侧导出 `ACTION_SCROLL_UP/DOWN/LEFT/RIGHT` 与 `CollectionInfo` | 触及固定制品与多端同步构建，风险和周期远超纯 Go 方案 | 自定义 View / WebView 常不填充细粒度方向动作位，仍离不开 Go 侧几何兜底 |

**选择理由**：R2 以最小侵入面解决全部四个实测痛点中的可安全无契约收口部分：消除错轴与跨帧跳变、让 `effect` 在文本层三态透明、在真正无滚动容器页面给出安全 `swipe` 指引且不误伤前景遮罩场景。**R3 暂时不选的触发条件**：若 R2 落地后，实机或基准评测证明“同轴嵌套由 Android `NestedScrolling` 转交外层且调用方无法从 `effect=unknown` + `tree v8 delta` 识别”的失误频发，再单独立项升级 `contract_version` 实施 R3。

---

## 4. 判据

### 4.1 `populateScrollAxes` 与 `inferScrollAxisFromChildren` 判据（[build.go](../../../internal/observation/build.go)）

仅对 `node != nil && !node.Context && node.Role == protocol.RoleScroll && node.Bounds != nil` 生效（与现行入口条件一致），按以下确定性优先级计算 `node.Axis`：

1. **第一级：固定单轴原生类名优先（`inferFixedScrollAxisFromClass(class)`）**
   按顺序匹配，命中即确定，**不再被子项布局覆盖**：
   - `strings.Contains(class, "HorizontalScrollView")` → `AxisX`；
   - `(strings.Contains(class, "NestedScrollView") || strings.Contains(class, "ListView") || strings.Contains(class, "AbsListView") || strings.Contains(class, "ScrollView")) && !strings.Contains(class, "Horizontal")` → `AxisY`（统一排除第三方 `HorizontalListView` 等带 `Horizontal` 的自定义子类）；
   - `strings.Contains(class, "ViewPager") && strings.Contains(class, "Vertical")` → `AxisY`；
   - `strings.Contains(class, "ViewPager") && !strings.Contains(class, "ViewPager2")` → `AxisX`（`ViewPager` v1 物理仅横滑）。
   - **导出辅助 `ScrollClassAxis(class)` 对齐第一级**：直接委托 `inferFixedScrollAxisFromClass(class)`（仅物理固定单轴类返回非空，非 Vertical `ViewPager2` 返回 `""`）。这同时消除 `internal/engine` 三处调用点对竖向 `ViewPager2` 的冲突：① 多页竖向 `ViewPager2`（`n.Axis=AxisY`）在 `classifyScrollChild`（[ref_overlap_scroll.go:72-79](../../../internal/engine/ref_overlap_scroll.go#L72-L79)）归类为 `scrollChildOrtho` 而非误判 `scrollChildUnknown`，且在 `prepareScrollScopeWithOverlay`（[ref_overlap_scroll.go:122-127](../../../internal/engine/ref_overlap_scroll.go#L122-L127)）不再误作横向硬遮挡；② 单页竖向 `ViewPager2`（第三级默认 `n.Axis=AxisX`）在 `directAxis`（[scroll_ref_plan.go:30-44](../../../internal/engine/scroll_ref_plan.go#L30-L44)）不再因硬类名 `hint=AxisX` 拒绝直接 `ref` 竖滑，而是走与通用容器一致的直接 `ref` 几何放行；③ 横向 `ViewPager2`（`n.Axis=AxisX`）在坐标/子项提升与重叠判定中仍继续通过已发布的 `n.Axis=AxisX` 正常工作。

2. **第二级：收紧后的子项单轴布局推断（`inferScrollAxisFromChildren(node, class, cap, decorations)`）**
   仅对未命中第一级的滚动容器（如 `RecyclerView`、`ViewPager2`、`WebView`、自定义 `ViewGroup`）执行：
   - **采样与单壳解包**：从 `node.Children` 收集非 `context`、正面积的直接子项（装饰摘要展开原成员矩形，保留现行 `scrollAxisSamples`）。仅当 `len(items) == 1 && items[0].Role != protocol.RoleScroll && !strings.Contains(class, "ViewPager")` 时，解包一层取 `items[0].Children`（覆盖 `RecyclerView`/`CustomScroll > FrameLayout > items`，同时禁止 `ViewPager2` 解包单个页面根）。
   - **样本数门槛**：`len(items) < 2` 返回 `""`；`len(items) > 16` 截断取前 16 项。
   - **精确整数几何统计**（单趟无分配遍历 `items[0..n-1]`）：
     - 各中心 `cx = (Left+Right)/2`、`cy = (Top+Bottom)/2`；累计主轴步长和 `sumDX = Σ|cx_k - cx_{k-1}|`、`sumDY = Σ|cy_k - cy_{k-1}|`；中心跨度 `spanX = maxCX - minCX`、`spanY = maxCY - minCY`；
     - 交轴全量公共交集统计：`maxLeft = max(Left_i)`、`minRight = min(Right_i)`、`maxTop = max(Top_i)`、`minBottom = min(Bottom_i)`。由一维 Helly 定理，`maxTop < minBottom` 当且仅当全部采样项在 Y 轴两两相交（无任何两项上下分离成两行）；`maxLeft < minRight` 当且仅当全部采样项在 X 轴两两相交（无任何两项左右分离成两列）。
   - **判定 `AxisX`**（全部同时成立）：
     1. `spanX >= 24`、`sumDX >= 2*sumDY`、`spanX >= 2*spanY`（保留既有主轴主导门槛）；
     2. `maxTop < minBottom`（全量采样项交轴共同相交，蕴含所有相邻对 Y 重叠，排除多行网格与横纵混合列表）；
     3. `4*sumDX <= 5*spanX`（主轴基本单调，允许 ≤25% 微小抖动，彻底排除跨行折返）；
     4. 若 `len(items) == 2`，要求 `node.Bounds.Width() >= node.Bounds.Height()`（防止竖长双列瀑布流仅见首行 2 张卡时误报 `AxisX`）。
   - **判定 `AxisY`**（严格对称，全部同时成立）：
     1. `spanY >= 24`、`sumDY >= 2*sumDX`、`spanY >= 2*spanX`；
     2. `maxLeft < minRight`（全量采样项在 X 轴两两相交，排除多列并排网格）；
     3. `4*sumDY <= 5*spanY`（主轴基本单调，排除跨列折返）；
     4. 若 `len(items) == 2`，要求 `node.Bounds.Height() >= node.Bounds.Width()`。
   - **不进判据的字段**：不使用节点文案、资源名、`RawBounds` 或历史帧状态，确保仅凭当前公开矩形确定性计算。

3. **第三级：非固定类名默认回退（`inferScrollAxisFromClass(class)`）**
   第二级返回 `""` 时，调用 `inferScrollAxisFromClass(class)`（内部先委托 `inferFixedScrollAxisFromClass(class)`，其余仅对含 `ViewPager` 的 `ViewPager2` 回退默认 `AxisX`）；仍为空则保持 `""`（树中省略 `axis`，引擎按未知轴处理，保留嵌套扁平条带 C 守卫）。

**与既有契约和重验的关系**：该判据比原公式严格更保守（高精确率、宁缺毋滥）。对双列瀑布流与混合列表不再输出错误 `axis=x`，消除坐标/子项 `axis_mismatch` 误拒与重验 `capability_changed` 误拒；对单列竖向列表、单行横向列表及原生固定单轴类保持完整识别。

### 4.2 MCP `result v4` 文本 `effect` 与工具描述判据（[result_text.go](../../../internal/mcp/result_text.go)、[schema.go](../../../internal/mcp/schema.go)、`scripts/mcp-probe`）

1. **`renderEffectV4(raw)`**：对合法闭合单成员对象 `{"state":"<non-empty resultToken>"}`（禁止显式 `null`、重复键、额外成员、非字符串或非 token 值），**不再省略 `unknown`**，统一渲染为单行 `effect=<state>`（`effect=observed`、`effect=not_observed`、`effect=unknown` 及未来合法 token）；非法形态维持整字段 `json v1 path="/effect"` 兜底。
2. **工具描述面**：[schema.go:368](../../../internal/mcp/schema.go#L368) 由
   `Compare edge items with effect (missing = unknown).`
   更新为
   `Compare edge items with effect (observed, not_observed, or unknown).`
   保持 `act` Schema 结构摘要（[schema_slimming_test.go](../../../internal/mcp/schema_slimming_test.go)）与 `ServerInstructions()` 完全不变，同步刷新 `CatalogFingerprint`（[result_parity_test.go:710](../../../internal/mcp/result_parity_test.go#L710)）与 `TestDiscoveryContent`（[discovery_test.go:25](../../../internal/mcp/discovery_test.go#L25)）基线常量。
3. **探针与三模式一致性（解码前向兼容与契约三态校验分层）**：
   - `scripts/mcp-probe/result_v4.go`（语法解码层）：`decodeEffect`（[L771-780](../../../scripts/mcp-probe/result_v4.go#L771-L780)）与 `finish()`（[L2143-2147](../../../scripts/mcp-probe/result_v4.go#L2143-L2147)）移除 `text_result_effect_unknown_present` 拒绝分支，保持前向兼容接受任意 `resultToken`（含 `observed`/`not_observed`/`unknown` 及未来合法 token 如 `future_state`）以及合法 `json v1 path="/effect"` 兜底；仍严格保留 `observation.quality` 拒绝门禁（`text_result_obs_quality_present`）。
   - `scripts/mcp-probe/result_semantics.go`（`both` 模式一致性层）：`compareResultTextToStructured`（[L235-252](../../../scripts/mcp-probe/result_semantics.go#L235-L252)）不再删除 `structured` 中的 `unknown`；顶层 `effect` 存在性不一致（如 `structured` 有 `unknown` 而 `text` 省略）报 `both_mode_effect_mismatch`，两侧均存在但值不一致（如 `text=observed` vs `structured=unknown`）由后续深比较报 `both_mode_object_mismatch`。
   - `scripts/mcp-probe/result.go`（契约语义校验层）：`checkScrollEffect`（[L653-686](../../../scripts/mcp-probe/result.go#L653-L686)）在 `textOnly` 模式下按封闭三态对齐 `structured`——`scroll == false` 且存在 `effect` 报 `effect_on_non_scroll`；`scroll == true` 且缺少 `effect` 报 `scroll_effect_missing`；存在但形态非法（非对象、缺 `state`、空串或非 `resultToken`）报 `text_effect_state_invalid`；形态合法但 `state` 不在闭集 `effectStates`（`observed`/`not_observed`/`unknown`，如 `"moved"`）报 `scroll_effect_state_invalid`（与 `structured` 路径 [L682-683](../../../scripts/mcp-probe/result.go#L682-L683) 一致）。
   - `scripts/mcp-probe/probe_test.go`：`writeFakeEffect`（[L1158-1163](../../../scripts/mcp-probe/probe_test.go#L1158-L1163)）对 `effectUnknown` 输出 `effect=unknown\n`；`checkScrollActResult`（[L3268-3272](../../../scripts/mcp-probe/probe_test.go#L3268-L3272)）在 `both` 模式下对全部三态（含 `effectUnknown`）校验 `textEffectLine`。

### 4.3 无滚动容器静态拒绝受控文案判据（[scroll.go](../../../internal/engine/scroll.go)、[scroll_touch_layers.go](../../../internal/engine/scroll_touch_layers.go)）

仅适用于两处静态拒绝路径（不改 `HTTPStatus=422`、`code`、`details` 键、`outcome=not_executed`、`recovery(retry, O, effective)`；不插值任何节点/页面文本；[scroll.go:576-588](../../../internal/engine/scroll.go#L576-L588) 严格以 `reason == staticReasonNotScrollable` 守卫，绝不影响 `targetMissingSwipe` 的 `target_missing_action` 原句）：

| 触发路径 | 过滤前全页滚动容器 `entries` | 过滤后未遮挡候选 `candidates` 的可执行性 | 受控 `error.message` 模板 |
| --- | --- | --- | --- |
| 坐标 `invalid_target` (`reason=no_scroll_container`) | `len(entries) == 0` | 无候选 | `该坐标不落在可滚动容器内，当前页面未上报可滚动容器；若确认页面可滑，可改用 swipe` |
| 坐标 `invalid_target` (`reason=no_scroll_container`) | `len(entries) > 0` | 存在至少 1 个 `executable=true` 候选 | `该坐标不落在可滚动容器内；请改用 details.candidates 中的滚动容器` |
| 坐标 `invalid_target` (`reason=no_scroll_container`) | `len(entries) > 0` | 无 `executable=true` 候选（全被前景遮罩拦截 `len(candidates)==0`，或仅含正交/受阻 `executable=false` 候选） | `该坐标不落在可滚动容器内` |
| 非装饰 `ref` `unsupported_node_action` (`reason=not_scrollable`) | `len(entries) == 0` | 无候选 | `目标节点及其祖先中不存在可滚动容器，当前页面未上报可滚动容器；若确认页面可滑，可改用 swipe` |
| 非装饰 `ref` `unsupported_node_action` (`reason=not_scrollable`) | `len(entries) > 0` | 存在至少 1 个 `executable=true` 候选 | `目标节点及其祖先中不存在可滚动容器；请改用 details.candidates 中的滚动容器` |
| 非装饰 `ref` `unsupported_node_action` (`reason=not_scrollable`) | `len(entries) > 0` | 无 `executable=true` 候选（全被前景遮罩拦截 `len(candidates)==0`，或仅含正交/受阻 `executable=false` 候选） | `目标节点及其祖先中不存在可滚动容器` |
| 装饰摘要 `ref` `unsupported_node_action` (`reason=not_scrollable`) | 不收集 | 无候选 | `目标节点及其祖先中不存在可滚动容器`（保持不变） |

---

## 5. 算法

### 5.1 `populateScrollAxes` 与 `inferScrollAxisFromChildren` 伪代码

```text
func inferFixedScrollAxisFromClass(class) Axis:
  switch:
    case contains(class, "HorizontalScrollView"):
      return AxisX
    case (contains(class, "NestedScrollView") || contains(class, "ListView") ||
          contains(class, "AbsListView") || contains(class, "ScrollView")) &&
         !contains(class, "Horizontal"):
      return AxisY
    case contains(class, "ViewPager") && contains(class, "Vertical"):
      return AxisY
    case contains(class, "ViewPager") && !contains(class, "ViewPager2"):
      return AxisX
  return ""

func ScrollClassAxis(class) Axis:
  return inferFixedScrollAxisFromClass(class)

func inferScrollAxisFromClass(class) Axis:
  if fixed := inferFixedScrollAxisFromClass(class); fixed != "":
    return fixed
  if contains(class, "ViewPager"):
    return AxisX
  return ""

func populateScrollAxes(cap, public, order, decorations):
  for rawIdx in order:
    node = public[rawIdx]
    if node == nil || node.Context || node.Role != RoleScroll || node.Bounds == nil:
      continue
    class = cap.Nodes[rawIdx].ClassName
    if fixed := inferFixedScrollAxisFromClass(class); fixed != "":
      node.Axis = fixed
      continue
    if axis := inferScrollAxisFromChildren(node, class, cap, decorations); axis != "":
      node.Axis = axis
      continue
    node.Axis = inferScrollAxisFromClass(class)

func inferScrollAxisFromChildren(node, class, cap, decorations) Axis:
  if node == nil || node.Bounds == nil:
    return ""
  items = scrollAxisSamples(node.Children, cap, decorations)
  if len(items) == 1 && items[0].Role != RoleScroll && !strings.Contains(class, "ViewPager"):
    items = scrollAxisSamples(items[0].Children, cap, decorations)
  if len(items) < 2:
    return ""
  if len(items) > 16:
    items = items[:16]

  first = items[0].Bounds
  prevX, prevY = centerX(first), centerY(first)
  minX, maxX, minY, maxY = prevX, prevX, prevY, prevY
  maxLeft, minRight = int64(first.Left), int64(first.Right)
  maxTop, minBottom = int64(first.Top), int64(first.Bottom)
  sumDX, sumDY = int64(0), int64(0)
  for item in items[1:]:
    cur = item.Bounds
    curX, curY = centerX(cur), centerY(cur)
    sumDX += abs(curX - prevX)
    sumDY += abs(curY - prevY)
    minX, maxX = min(minX, curX), max(maxX, curX)
    minY, maxY = min(minY, curY), max(maxY, curY)
    maxLeft, minRight = max(maxLeft, int64(cur.Left)), min(minRight, int64(cur.Right))
    maxTop, minBottom = max(maxTop, int64(cur.Top)), min(minBottom, int64(cur.Bottom))
    prevX, prevY = curX, curY

  spanX, spanY = maxX - minX, maxY - minY
  singleRowY = maxTop < minBottom
  singleColX = maxLeft < minRight
  w, h = int64(node.Bounds.Width()), int64(node.Bounds.Height())

  if spanX >= 24 && sumDX >= 2*sumDY && spanX >= 2*spanY &&
     singleRowY && 4*sumDX <= 5*spanX && (len(items) > 2 || w >= h):
    return AxisX
  if spanY >= 24 && sumDY >= 2*sumDX && spanY >= 2*spanX &&
     singleColX && 4*sumDY <= 5*spanY && (len(items) > 2 || h >= w):
    return AxisY
  return ""
```

### 5.2 静态无滚动容器拒绝路径与时序边界

```text
act.scroll 静态解析（持有工作位前、无设备 I/O、不认领 O）:
  hasExec(candidates) := len(candidates) > 0 && candidates[0]["executable"] == true
                         // buildActionCandidates 已按 executable=true 稳定降序排列
  ├─ 坐标入口 len(s.owners) == 0:
  │    entries = collectPageScrollCandidates(obs, v, "")
  │    candidates = buildFilteredScrollCandidates(obs, v, op, nil, entries)
  │    if v.planningCancelled() -> 返回 stoppedActRevalidation()（与现行外层一致）
  │    msg = scrollNoContainerMessage(base="该坐标不落在可滚动容器内",
  │            noPagePrefix="该坐标不落在可滚动容器内，当前页面未上报可滚动容器",
  │            len(entries) == 0, hasExec(candidates))
  │    返回 422 invalid_target(reason=no_scroll_container, scope=point[, candidates])
  └─ ref 入口 len(ancestors) == 0 且非装饰摘要、无内层兜底:
       entries = collectPageScrollCandidates(obs, view, target.Ref)
       candidates = buildFilteredScrollCandidates(obs, view, operation, target, entries)
       if view.planningCancelled() -> 返回 stoppedActRevalidation()
       if reason == staticReasonNotScrollable:  // 不影响 targetMissingSwipe -> target_missing_action
         msg = scrollNoContainerMessage(base="目标节点及其祖先中不存在可滚动容器",
                 noPagePrefix="目标节点及其祖先中不存在可滚动容器，当前页面未上报可滚动容器",
                 len(entries) == 0, hasExec(candidates))
       返回 422 unsupported_node_action(reason, scope=target, scope_ref=ref[, candidates])
```

- **撤销 / 失败 / 超时行为**：
  - `populateScrollAxes` 在锁外纯内存中运行，耗时为 $O(\text{scroll 容器数} \times 16)$，沿用 [build.go:228-230](../../../internal/observation/build.go#L228-L230) 的 `ctx.Err()` 取消检查，永远只返回 `AxisX`/`AxisY`/`""` 之一；
  - `renderEffectV4` 为纯内存无状态格式化，合法闭合对象永远返回 `"effect=" + state, true`，非法形态永远返回 `"", false` 并走 `json v1 path="/effect"` 兜底；
  - `scrollNoContainerMessage` 为纯内存静态查表，绝不改变 `O` 状态（保持 `ready`）、绝不触发设备 I/O；若规划期间收到取消/STOP，外层 [scroll.go:455-457](../../../internal/engine/scroll.go#L455-L457) 照常返回 `control_revoked`。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/observation/build.go](../../../internal/observation/build.go) | 新增 `inferFixedScrollAxisFromClass`（含 `NestedScrollView`/`ListView`/`AbsListView`/`ScrollView` 统一排除 `Horizontal`）；`ScrollClassAxis` 委托 `inferFixedScrollAxisFromClass`；`inferScrollAxisFromClass` 在第一级未命中时仅对 `ViewPager2` 回退 `AxisX`；调整 `populateScrollAxes` 为“固定单轴类 → 子项布局 → 类名回退”；更新 `inferScrollAxisFromChildren` 增加 `class` 参数、禁止 `ViewPager` 单壳解包、加入交轴全量公共相交（`maxTop < minBottom` / `maxLeft < minRight`）、主轴单调（`4*sumMain <= 5*spanMain`）及双项容器宽高比守卫。 |
| [internal/observation/scroll_axis_test.go](../../../internal/observation/scroll_axis_test.go) | 将原 `child layout overrides class name` 更新为验证固定原生单轴类不被子项布局覆盖（含 `HorizontalScrollView`、`NestedScrollView`、`ViewPager` v1），新增 `HorizontalListView` 与 `ScrollClassAxis` 断言（`ViewPager` v1→`AxisX`、`ViewPager2`→`""`、`VerticalViewPager2`→`AxisY`），补充 `ViewPager2` 单页不解包/多页竖排可判 `y`、2×2 扁卡片网格、底边裁短双列瀑布流、3 卡交错瀑布流、竖长容器 2 张并排卡、横排头栏+竖排列表，以及 `singleRowY` 与 `4*sumDX <= 5*spanX` 各自独立的反向对照用例。 |
| [internal/engine/scroll.go](../../../internal/engine/scroll.go)、[internal/engine/scroll_touch_layers.go](../../../internal/engine/scroll_touch_layers.go) | 新增共享静态模板辅助函数 `scrollNoContainerMessage` 与 `hasExecutableCandidate`；在 [scroll_touch_layers.go:171-175](../../../internal/engine/scroll_touch_layers.go#L171-L175) 与 [scroll.go:576-588](../../../internal/engine/scroll.go#L576-L588)（显式守卫 `reason == staticReasonNotScrollable`，不触及 `targetMissingSwipe` / `target_missing_action`）按 `len(entries) == 0` 与是否存在 `executable=true` 候选设置分级受控 `error.message`（保留 [scroll.go:472-474](../../../internal/engine/scroll.go#L472-L474) 装饰摘要原句不变）。 |
| [internal/engine/error_message_slim_test.go](../../../internal/engine/error_message_slim_test.go)、[internal/engine/scroll_test.go](../../../internal/engine/scroll_test.go)、[internal/engine/scroll_overlay_test.go](../../../internal/engine/scroll_overlay_test.go)、[internal/engine/scroll_axis_amount_test.go](../../../internal/engine/scroll_axis_amount_test.go) | 新增受控模板金丝雀测试，覆盖无滚动容器页面（提示 `swipe`）、存在未遮挡 `executable=true` 候选（提示 `details.candidates`）、仅含正交/受阻 `executable=false` 候选（保守原句、不含 `swipe` 且不误导 `details.candidates`）、全被前景遮罩拦截（保守原句、不含 `swipe`）、装饰摘要直拒与 `target_missing_action`（保持原句）分支；在 `scroll_axis_amount_test.go` 保持 `TestScrollRevalidateLayoutOnlyConflictKeepsContainer` 绿灯的同时，补齐多页竖向 `ViewPager2` 的 `directAxis`/`classifyScrollChild`/`prepareScrollScopeWithOverlay`、单页 `ViewPager2` 直接 `ref` 竖滑以及通用 `RecyclerView` 重验布局冲突用例。 |
| [internal/mcp/result_text.go](../../../internal/mcp/result_text.go) | 更新 `renderEffectV4`（[result_text.go:754-770](../../../internal/mcp/result_text.go#L754-L770)）及注释，移除 `EffectUnknown` 省略特判，统一输出 `effect=<state>`。 |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go) | 更新 [schema.go:368](../../../internal/mcp/schema.go#L368) `act` 描述的 `scroll` 行，将 `(missing = unknown)` 改为 `(observed, not_observed, or unknown)`。 |
| [internal/mcp/discovery_test.go](../../../internal/mcp/discovery_test.go)、[result_text_test.go](../../../internal/mcp/result_text_test.go)、[result_text_v4_test.go](../../../internal/mcp/result_text_v4_test.go)、[result_manifest_test.go](../../../internal/mcp/result_manifest_test.go)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go) | 移除 `expectedResultV4`（[result_text_test.go:2039-2043](../../../internal/mcp/result_text_test.go#L2039-L2043)）中删除 `unknown` 的逻辑；更新 `TestResultV4QualityEffectOmissionBoundaries`、`TestResultV4QualityEffectOmissionManifest`、`TestEffectQualityModeParity` 断言 `effect=unknown` 显式输出（同时保持 `quality` 严格隐藏）；同步刷新 `TestCatalogFingerprintBaseline`（[result_parity_test.go:710](../../../internal/mcp/result_parity_test.go#L710)）与 `TestDiscoveryContent`（[discovery_test.go:25](../../../internal/mcp/discovery_test.go#L25)）基线常量（本次不触及 `eval/tests/test_discovery_projection.py`）。 |
| [scripts/mcp-probe/result_v4.go](../../../scripts/mcp-probe/result_v4.go)、[result_semantics.go](../../../scripts/mcp-probe/result_semantics.go)、[result.go](../../../scripts/mcp-probe/result.go)、[result_modes_test.go](../../../scripts/mcp-probe/result_modes_test.go)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go) | `result_v4.go` 移除 `text_result_effect_unknown_present`（保持解码器前向兼容任意 `resultToken`）；`result_semantics.go` 改为严格存在性（`both_mode_effect_mismatch`）与值（`both_mode_object_mismatch`）校验；`result.go` `checkScrollEffect` 在 `textOnly` 下缺 `effect` 报 `scroll_effect_missing`、形态非法报 `text_effect_state_invalid`、非三态 token 报 `scroll_effect_state_invalid`；同步更新 `probe_test.go:1158-1163, 3268-3272`（`writeFakeEffect` 与 `checkScrollActResult`）及 `result_modes_test.go:313, 334, 344, 456-464, 636-652, 671-712`（保持 `quality` 拒收门禁与 `decodeEffect` 未来 token 解码测试不变）。 |
| [android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ObservationFixtureActivity.java) | 为独立验证探针应用 `com.mobileuse.probe` 新增一个受控 `scroll` 轴向与效果验证场景（仅用于 `./scripts/build-probe.ps1 -Isolated`，绝不进入正式发行 APK）。因 [build-probe.ps1:87-90](../../../scripts/build-probe.ps1#L87-L90) 仅链接 `android.jar`（无 AndroidX），通用类双列网格通过 `ScrollView` 子类覆写 `getAccessibilityClassName()`（参照 [ScrollTrajectoryActivity.java:101-103](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/ScrollTrajectoryActivity.java#L101-L103)）且单子容器使用平铺 `GridLayout` 或显式定位 `FrameLayout`（不使用按行嵌套的 `LinearLayout`）；同时覆盖固定单轴 `ScrollView`/`HorizontalScrollView`、可稳定触发 `effect=unknown` 的结构以及遮罩覆盖滚动容器场景。 |
| [release/versions.json](../../../release/versions.json) 及生成版本文件 | 递增 `release_version`（`0.110.0` → `0.111.0`）与 `android_version_code`（`116` → `117`）、更新 `source_commit` 为实现前基线提交前缀，保持 `contract_version=80`；执行 `./scripts/generate-version.ps1`。 |
| [docs/](../../../docs/)（详见 §6.5） | 同步文档并经独立只读文档审计 subagent 取得 clean 结论。 |

### 6.2 配置与取值

- 不新增任何外部配置项、命令行参数或请求字段。
- `internal/observation/build.go` 固定服务常量：
  - 沿用 `scrollAxisMinItems = 2`、`scrollAxisMaxSamples = 16`、`scrollAxisMinSpan = 24`、`scrollAxisDominance = 2`；
  - 新增主轴单调比例上限 `5/4`（精确整数 `4*sumMain <= 5*spanMain`）：单调序列严格为 `1.0`，允许 ≤25% 的小幅局部抖动，而任意双列换行折返的比值 `>= 2.0`，留出充足安全裕度。

### 6.3 日志与可观测性

- 复用全部既有白名单日志事件（`scroll.plan`、`scroll.revalidate`、`scroll.effect`），不新增事件名或日志字段；`scroll.effect` 继续记录 `operation_id`/`state`/`anchors`/`coverage`/`dominant_axis`/`reason`，不输出任何树正文、坐标、ref 或包名。
- `error.message` 仍由受控静态中文模板组成，绝不拼接请求参数或节点文案，由 `error_message_slim_test.go` 金丝雀断言守卫。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威 / 状态锁短小 | 全部新增计算均在锁外纯内存完成（`populateScrollAxes` 为单趟 $O(16)$ 整数运算，`renderEffectV4` 为单成员格式化，静态拒绝文案复用既有 `entries`/`candidates` 列表），不持锁、不增 I/O。 |
| STOP 不等待 / 单向消费 / 提交条件化 | 静态拒绝继续保持不认领 `O`；`scroll` 派发与后观察提交链不变；`effect` 提交门禁不变。 |
| 严格接入 / 三态与省略 | `/api/*` 请求与响应 JSON 线格式零变更；`result v4` 文本层移除 `effect=unknown` 条件省略后，`effect` 在三模式下完全同构。 |
| 事实分层 | 不把外层平移改判为内层 `observed`，不把无滚动容器强转为裸 `swipe`，执行/观察/效果/拒绝仍严格分层。 |
| 日志白名单 / 单一版本源 | 无新增日志字段、无隐私文本泄漏；版本统一在 `release/versions.json` 维护并由脚本生成。 |
| 文档边界 / 文档审计门禁 | 实现阶段同步更新 `docs/` 并走独立只读审计 subagent，归档与验证记录留在 `maintenance/`。 |

### 6.5 契约与文档影响

- `/api/*` 与 `/v1/control/sync` JSON 契约不变（`contract_version` 保持 `80`）。
- 须同步修订的正式文档：
  - [docs/interface.md](../../../docs/interface.md)：更新 §2 静态受控 `error.message` 清单（[L94](../../../docs/interface.md#L94)，补入 `no_scroll_container` 与非装饰 `not_scrollable` 分级模板）、§10 `/health` 发行号示例（[L719](../../../docs/interface.md#L719)）与 §11 `Node` 轴向字段表及投影规则（[L836](../../../docs/interface.md#L836)、[L852](../../../docs/interface.md#L852)，写入固定单轴类优先、交轴全量公共相交、主轴单调、双项几何一致与禁 `ViewPager` 单壳解包）；
  - [docs/mcp.md](../../../docs/mcp.md)：更新 §3 文本与结构化分工（[L129](../../../docs/mcp.md#L129)）、§3.1 固定输出顺序（[L182](../../../docs/mcp.md#L182)，改为 `effect=<observed|not_observed|unknown>`）与省略清单（[L209](../../../docs/mcp.md#L209)，移除 `effect` 条件省略行）；
  - [docs/integration.md](../../../docs/integration.md)：更新 §result-mode 文本省略说明（[L153](../../../docs/integration.md#L153)，移除 `effect=unknown` 条件省略表述）；
  - [docs/release.md](../../../docs/release.md)：更新 §2 单一版本源表（[L34-L37](../../../docs/release.md#L34-L37)）与 14 工具目录指纹（[L41](../../../docs/release.md#L41)）；
  - [docs/architecture.md](../../../docs/architecture.md#L428)、[docs/benchmark.md](../../../docs/benchmark.md#L5)、[docs/control-protocol.md](../../../docs/control-protocol.md#L40)、[docs/runbook.md](../../../docs/runbook.md#L58)：同步发行版本号（`0.111.0` / `versionCode 117`）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 双列/多列竖向网格或瀑布流（无论可见 2 卡、3 卡交错、4 卡 2×2 还是底边裁短），以及“顶部横栏 + 下方竖列”的混合滚动容器，不再被误判为 `axis=x`，也不再跨帧在 `axis=x` 与 `axis=y` 间跳变，从而消除因此引发的 `422 axis_mismatch` 与重验 `409 target_changed(capability_changed)`。
2. 原生固定单轴容器（`HorizontalScrollView`、`ScrollView`、`NestedScrollView`、`ListView`、`AbsListView`、`ViewPager` v1）不再被内部子项反杀轴向；`ViewPager2` 单页场景不再因解包页面根布局而在 `x ↔ y` 间抖动，多页竖向 `ViewPager2` 在 `engine` 重叠与直接规划中不再与 `ScrollClassAxis` 冲突。
3. 每次 `executed`/`uncertain` 的 `act.scroll` 在 MCP `text`/`both` 文本层稳定输出 `effect=observed`、`effect=not_observed` 或 `effect=unknown`，消除“缺失 `effect=` 行”的歧义，与 `structured` 及 `visual_change=unknown` 语义对齐。
4. 在确实无 `role=scroll` 节点的页面（如自定义容器、未报 `scrollable` 的详情页/首页）上调用 `act.scroll`（坐标或 `ref`），错误消息明确提示可确认后改用 `swipe`；页内有未遮挡 `executable=true` 滚动容器时直接指引 `details.candidates`；全被前景遮罩遮挡或仅余正交/受阻 `executable=false` 候选时克制保持原句，既不误导穿透也不误导指向不可执行容器。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 同轴嵌套容器（竖滚嵌竖滚）因内层触底触发 Android `NestedScrolling` 实际滚了外层时，不单独点名外层容器 `ref` | 本提案不改 `/api/*` JSON 结构、不新增外层祖先重扫字段；该情形返回显式 `effect=unknown`，调用方需结合同响应 `tree v8 delta` 中容器自身 `bounds` 移动判断外层发生了滚动 |
| 横向 `ViewPager` 内部嵌套了一个未上报 `scrollable=true` 的竖向列表时，外层仍报 `axis=x` | 外层 `ViewPager` 物理上确为横向翻页容器，如实投影其轴向；竖向列表缺失 `scrollable` 属 App 无障碍树上游事实，需按 `swipe` 或针对内层处理 |
| 竖向全屏 `ViewPager2` 在单屏仅挂载 1 个可见页面时，树中仍投影 `axis=x` | 禁止单页解包且单页无多页子项证据，第三级按类名默认回退 `AxisX`；但因 `ScrollClassAxis` 对 `ViewPager2` 返回 `""`，显式 `act.scroll(ref, down)` 仍可经 `directAxis` 正常执行（坐标/子项提升仍以公开 `axis=x` 为准） |
| 通用多列网格若当前仅露出首行 ≥3 列且尚未见到第 2 行，仍可能投影 `axis=x` | `len >= 3` 时不触发双项容器宽高比守卫，单帧内 3+ 项纯横排几何与单行横向列表不可区分；一旦第 2 行进入视口，交轴全量公共相交与单调守卫立即将其清回未知 |
| 仅有 2 个可见卡片、且容器自身恰呈横向扁宽形态（`Width >= Height`）的局部双列竖向列表仍可能判 `axis=x` | 无 Android `ACTION_SCROLL_*` / `CollectionInfo` 事实时，宽容器内仅 2 个横排项与 2 项横向轮播在单帧公开几何上不可区分；若超过 2 项形成第 2 行，则由交轴不共交与单调守卫立即拦截 |
| 仅有 2 个可见卡片、且容器呈竖长形态（`Height > Width`）的通用类横向轮播，以及含独立左右偏移窄项（如未包满宽行的聊天气泡）的通用竖向 `RecyclerView`，会退回省略 `axis`（未知） | 宁缺毋滥的保守代价；未知 `axis` 在现行引擎下完全可正常执行该方向的 `scroll`（仅对嵌套极端扁平条带触发 C 守卫） |
| 页面顶部含横向 `HorizontalScrollView`、下方正文未上报 `scrollable` 时，对正文发起竖向 `act.scroll` 仍返回基础保守文案（不附 `swipe` 提示） | 页面存在可见 `role=scroll`（`len(entries) > 0`）且候选全为 `executable=false`；保守不提示 `swipe` 以避免在阻塞容器或遮罩附近诱导盲滑，同时也不误导调用方去滚不可执行的横向候选（`details.candidates` 仍如实列出 `executable=false`） |
| 无法仅靠本提案让无 `scroll` 节点页面支持 `act.scroll` | 受控 `scroll` 以 Android `scrollable` 节点为作用域前提；未上报 `scrollable` 的自定义页面仍需调用方确认后使用 `swipe` |
| 未同步升级的旧版 `mcp-probe.exe` 或硬编码拒收 `effect=unknown` 的外部 `result v4` 严格解析器将报错 | 文本层取消 `effect=unknown` 省略必然破坏“禁止出现 `effect=unknown`”的旧解析断言，须随同版发布替换探针 |

### 7.3 成本

- **CPU 与内存**：`populateScrollAxes` 仅在既有 `≤16` 次循环中增加 4 次 `int64` `min/max` 比较与 2 次整数乘法，零堆分配，单帧额外耗时 `< 1µs`；`renderEffectV4` 减少一次字符串比较；静态拒绝复用已有 `entries`/`candidates` 长度，零额外计算。
- **设备 I/O**：零额外抓树、零额外截图、零额外 RPC。
- **上下文 token 成本**：仅在 `scroll` 返回 `effect=unknown` 时在 MCP 文本层增加 15 字节（`effect=unknown\n`）；`act` 工具描述增加约 18 字节（`(missing = unknown)` → `(observed, not_observed, or unknown)`）。
- **日志量**：零新增日志条数与字段。

---

## 8. 验证计划

全量测试、实机部署与验证均由主代理亲自执行（AGENTS.md 第 24 条），严格区分“已实现 / 已单测 / 已实测”。

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `internal/observation/scroll_axis_test.go` — 2×2 扁卡片竖向网格（`spanX >= 2*spanY`）、底边裁短双列瀑布流、3 卡交错瀑布流、顶部横栏+竖排列表 | 均返回 `""`（未知），绝不误判 `AxisX`；**独立反向对照**：① X 单调但跨行分离 3 项（`[0,0,300,100]`、`[600,0,900,100]`、`[600,120,900,220]`，`sumDX == spanX`）去掉 `singleRowY` 必红；② 4px 阴影重叠折返 2×2 网格（满足 `singleRowY`）去掉 `4*sumDX <= 5*spanX` 必红 |
| `internal/observation/scroll_axis_test.go` — 竖长容器（`1264×2340`）内仅 2 张并排卡片 vs 扁宽容器（`1080×400`）内 2 张并排卡片；及竖长容器（`1080×2000`）内 2 项竖排列表 | 前者返回 `""`（未知），后二者分别保持 `AxisX` 与 `AxisY`；**反向对照**：去掉 `len==2` 宽高比守卫后竖长双卡必红 |
| `internal/observation/scroll_axis_test.go` — 固定单轴原生类（`NestedScrollView` 含 2 并排子项、`HorizontalScrollView` 含 3 竖排子项、`ViewPager` v1 含单页竖排子项）、`HorizontalListView` 与 `ViewPager2`（单页竖排不解包→`AxisX`；直接多页竖排→`AxisY`）及 `ScrollClassAxis` 断言 | 固定单轴类保持物理轴向不被子项覆写；`HorizontalListView` 不被硬锁 `AxisY` 而可按子项判 `AxisX`；`ViewPager2` 单页保持 `AxisX` 且跨帧不跳变，多页竖排正确输出 `AxisY`；`ScrollClassAxis("...ViewPager2") == ""` |
| `internal/engine/scroll_axis_amount_test.go` — 多页竖向 `ViewPager2` 的 `directAxis`/`classifyScrollChild`/`prepareScrollScopeWithOverlay`、单页 `ViewPager2` 直接 `ref` 竖滑，以及通用 `RecyclerView` 重验布局冲突 | 竖向 `ViewPager2` 在横向外滚中归为 `scrollChildOrtho` 且不作横向硬遮挡；单页 `ViewPager2` 显式 `ref` 竖滑放行；通用 `RecyclerView` 重验布局冲突仍走 `directAxis` 保留容器；既有 `TestScrollRevalidateLayoutOnlyConflictKeepsContainer` 保持绿灯 |
| `internal/engine/error_message_slim_test.go` & `scroll_test.go` & `scroll_overlay_test.go` — `no_scroll_container` 与 `not_scrollable` 全部六类情形（全页无滚动容器 / 存在未遮挡 `executable=true` 候选 / 仅含正交或受阻 `executable=false` 候选 / 全被前景遮罩挡住 / 装饰摘要直拒 / `targetMissingSwipe` 的 `target_missing_action`） | 精确匹配 §4.3 受控模板；金丝雀文案不泄漏；仅含 `executable=false`、全被遮罩、装饰摘要与 `target_missing_action` 绝不含 `swipe` 且不误导 `details.candidates`；`code`/`details`/`recovery` 与 `O` 保持 `ready` 不变 |
| `internal/mcp/discovery_test.go` & `result_text_v4_test.go` & `result_manifest_test.go` & `result_parity_test.go` — `effect` 三态（`observed`/`not_observed`/`unknown`）在 `text`/`both`/`structured` 三模式下的编解码与一致性 | `text`/`both` 均显式输出 `effect=unknown` 且与 `structured` 逐字段一致；`observation.quality` 仍严格省略；非法 `effect` 仍整对象走 `json v1 path="/effect"`；`TestDiscoveryContent`、`TestCatalogFingerprintBaseline` 与 `TestDiscoverySchemaStructureBaseline` 全绿 |
| `scripts/mcp-probe`（`result_modes_test.go`、`probe_test.go`）— `decodeEffect` 前向兼容（含 `unknown` 与 `future_state`）、`both` 模式防省略（缺 `effect=unknown` 报 `both_mode_effect_mismatch`、值冲突如 `observed` vs `unknown` 报 `both_mode_object_mismatch`）、`textOnly` 闭集校验（缺 `effect` 报 `scroll_effect_missing`、形态非法报 `text_effect_state_invalid`、非三态 token 如 `"moved"` 报 `scroll_effect_state_invalid`）与 `quality` 仍拒收 | 全部通过；**反向对照**：若 `text` 省略 `unknown`，`both` 与 `textOnly` 校验必红 |
| 全量回归：`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./scripts/generate-version.ps1 -Check`、跨平台 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | 全部通过 |

### 8.2 实机/系统级（探针应用 `com.mobileuse.probe` + 双清单发布闭环）

按 AGENTS.md 第 19、24、26 条完成三项默认发布交付，并统一在受控探针应用 `com.mobileuse.probe`（独立构建安装，不进入正式发行包）上完成最小实机闭环：

1. **构建与双清单核验**：
   - 在干净已提交工作树执行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 同一源码提交执行 `./scripts/build-host-tools.ps1` 替换磁盘 `build/mcp-probe.exe`，并执行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验 `build/host-tools-manifest.json`（确认 `source_commit`、`release_version=0.111.0`、`contract_version=80`、新 `CatalogFingerprint` 两端一致）。
2. **手机单 APK 覆盖安装与探针应用安装**：
   - 结束旧会话后，按同签名 `adb -s <serial> install -r build/release/control.apk` 覆盖安装（保留 App 私有配置、密钥、账本与消息）；核验控制 App 启动、`/health`（`0.111.0` / 契约 `80`）与 `status({})`（`can_start=true`）；
   - 执行 `./scripts/build-probe.ps1 -Isolated` 并 `adb -s <serial> install --no-incremental -r android-control/build-probe/test-target/probe.apk` 安装受控探针应用。
3. **独立探针验收与 `com.mobileuse.probe` 最小实机闭环**（按 AGENTS.md 第 26 条先核对目标设备序列号与 `adb forward` 18880/18882 端口归属，经用户环境变量读取对应设备测试密钥 `MOBILE_USE_TEST_TOKEN_ONEPLUS` / `MOBILE_USE_TEST_TOKEN_REDMI` 写入仓库外临时配置，绝不回显或持久化密钥，用后删除临时配置与转发）：
   - 运行新替换的 `./build/mcp-probe.exe -transport http-remote -config '<临时配置>' -manifest build/release/manifest.json -manifest build/host-tools-manifest.json` 分别覆盖 `-result-mode both` 与 `-result-mode text`，验证线上工具目录、新 `CatalogFingerprint`、`server/discover`、三协议版本与基础会话闭环（均 `RESULT PASS`）；
   - 在虚拟屏会话中对 `com.mobileuse.probe` 逐项验证本次变更路径（记录文本与结构化双模式结果）：
     - **轴向场景**（`ObservationFixtureActivity` 受控场景）：双列网格（2 卡与 4 卡）在 `tree v8` 中省略 `axis`（不报 `axis=x`）且多次观测/滚动后不跳变；固定 `ScrollView`/`HorizontalScrollView` 保持 `axis=y`/`axis=x`；
     - **`effect` 三态显式场景**（`ObservationFixtureActivity` + `ScrollTrajectoryActivity`）：分别触发 `observed`、`not_observed` 与 `unknown`（如无内容锚点滚动容器或嵌套容器随外层平移），验证 `text` 与 `both` 模式下均显式输出 `effect=observed` / `effect=not_observed` / `effect=unknown` 且与 `structuredContent` 一致；
     - **无滚动容器提示场景**：在 `ProbeActivity`（纯 `LinearLayout`、无 `scroll` 节点）分别以坐标与 `ref` 调用 `act.scroll`，验证返回 `422 invalid_target(no_scroll_container)` 与 `422 unsupported_node_action(not_scrollable)`，均携带 `swipe` 引导文案且 `O` 保持 `ready`；在含未遮挡同轴可执行滚动容器但坐标未命中的页面验证返回 `details.candidates` 引导；在滚动容器全被前景遮罩挡住或仅有正交不可执行滚动容器的受控场景验证保持原保守文案、不含 `swipe`；
   - 结束会话并确认 `cleanup complete` 与无遗留测试任务。
4. **责任边界**：验证记录分别注明磁盘产物替换、独立探针验收与实机闭环结果；依赖方 Agent 宿主的重连与工具目录刷新由用户自行处理。

### 8.3 记录

归档时写入 `maintenance/verification/scroll-axis-effect-and-error-guidance.md`，注明实现提交、环境、实际执行命令、真实结果、磁盘替换与独立探针/探针应用实机证据，以及任何未覆盖项与原因。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 范围组合 | 一轮收口 `1B + 2A + 3B + 4B`（显式 `effect=unknown` + 保守收紧 `axis` + 分级 `no_scroll_container`/`not_scrollable` 文案；暂不新增外层错滚协议字段） |
| 契约号与版本源 | 保持 `contract_version=80` 不变；实施时递增 `release_version`（`0.110.0` → `0.111.0`）与 `android_version_code`（`116` → `117`）、更新 `source_commit`，刷新 `CatalogFingerprint` 与 `TestDiscoveryContent` 并同步替换 `mcp-probe.exe` |
| 固定单轴类与 `ViewPager2` 区分 | `HorizontalScrollView`、非横向 `ScrollView`/`NestedScrollView`/`ListView`/`AbsListView`、`ViewPager` v1 与 `VerticalViewPager*` 走固定类名优先，且 `ScrollClassAxis` 对齐该级；`ViewPager2` 禁止解包单个页面壳、允许直接多页子项判轴、无证据回退 `AxisX` |
| 静态拒绝遮罩与可执行性安全边界 | 以过滤前 `collectPageScrollCandidates` 是否为空判断“整页无滚动容器（提示 `swipe`）”；以过滤后是否存在 `executable=true` 候选判断“提示改用 `details.candidates`”；其余（全被前景遮罩拦截或仅余正交/受阻 `executable=false` 候选）保持原保守句 |
| 实机验证目标 | 统一采用独立受控探针应用 `com.mobileuse.probe`（`./scripts/build-probe.ps1 -Isolated`），不依赖第三方生产 App |

### 9.2 未决

无悬空未决项。

---

## 10. 实施顺序

1. **步骤 1（`internal/observation`，可与步骤 2、3 并行）**：实现 `inferFixedScrollAxisFromClass` / `ScrollClassAxis` / `inferScrollAxisFromClass` / `populateScrollAxes` / `inferScrollAxisFromChildren` 规则，更新并扩充 `scroll_axis_test.go`（含 `HorizontalListView` 与独立反向对照），运行 `go test ./internal/observation/...`。
2. **步骤 2（`internal/engine`，可与步骤 1、3 并行）**：在 `scroll.go` 与 `scroll_touch_layers.go` 落地 `scrollNoContainerMessage` + `hasExecutableCandidate` 分级受控文案（守卫 `reason == staticReasonNotScrollable`），补齐 `error_message_slim_test.go` / `scroll_test.go` / `scroll_overlay_test.go` 六类分支与 `scroll_axis_amount_test.go` 的 `ViewPager2`/通用 `RecyclerView` 用例，运行定向单测验证。
3. **步骤 3（`internal/mcp` + `scripts/mcp-probe`，可与步骤 1、2 并行）**：修改 `renderEffectV4` 与 `schema.go:368`，同步更新 `internal/mcp/*_test.go`（含 `discovery_test.go` 与 `CatalogFingerprint` 基线）及 `scripts/mcp-probe` 编解码与测试，运行 `go test ./internal/mcp/... ./scripts/mcp-probe/...`。
4. **步骤 4（探针应用夹具）**：在 `android-control/test-target/.../ObservationFixtureActivity.java` 补充最小受控实机验证场景（纯 `android.jar` 写法），用 `./scripts/build-probe.ps1 -Isolated` 确认独立探针 APK 编译通过。
5. **步骤 5（版本源与文档同步）**：更新 `release/versions.json`（`0.111.0` / `contract_version=80` / `versionCode=117` / `source_commit`），运行 `./scripts/generate-version.ps1` 与 `-Check`；同步 §6.5 所列全部 `docs/` 文件。
6. **步骤 6（全量测试与独立文档审计）**：主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、ARM64 交叉编译及 JVM 测试（若涉 `android-control` 控制 App 则补跑 `./android-control/test.ps1 -SkipWeb`）；发起独立只读文档审计 subagent 审核全部变更 `docs/` 并取得 clean 结论后，提交实现（提交 1）。
7. **步骤 7（发布构建、实机闭环与归档）**：基于实现提交执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1`、`./scripts/build-host-tools.ps1` 与 `-VerifyOnly`；覆盖安装手机 APK、安装 `probe.apk`、以新 `build/mcp-probe.exe` 独立验证并通过 `com.mobileuse.probe` 完成 §8.2 实机闭环；最后按 `process.md` §7 移动提案至 `maintenance/proposals/implemented/`、重写相对链接、补写 §11 与 `maintenance/verification/scroll-axis-effect-and-error-guidance.md` 并单独提交归档（提交 2）。

---

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 实现提交 f3ac9ee 的落点 |
| --- | --- |
| 固定类优先、分页器与保守几何 | internal/observation/build.go 的 populateScrollAxes、inferFixedScrollAxisFromClass、inferScrollAxisFromChildren 和 ScrollClassAxis。直接引用与重叠规划沿用既有入口。 |
| 显式三态 | internal/mcp/result_text.go 的 renderEffectV4 和 schema.go 的 act 描述。scripts/mcp-probe 中 decodeEffect、compareResultTextToStructured 和 checkScrollEffect 分别承担语法、两侧一致性和契约检查。 |
| 分级拒绝 | internal/engine/scroll.go 的 scrollNoContainerMessage、scroll_touch_layers.go 的坐标入口和 scroll.go 的引用入口共用过滤前后事实。 |
| 实机与发布 | ObservationFixtureActivity.renderAxisFixture 增加五个场景。版本源、生成文件和 8 份正式文档同步，双清单核验、OnePlus 覆盖安装、Windows 探针替换与独立验收通过。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 函数和用例组织 | 直接在消息函数内扫描最多四个候选，复用已有基础句。测试随遮罩、缺能力、装饰摘要等既有夹具放置，减少重复搭建。 |
| 实机取样 | 以无锚点容器触发 unknown，以正交候选验证保守提示。外层平移和全遮罩由单测覆盖。未对第三方应用做实机推断，未测微秒耗时与分配。 |
| 审计与环境 | 采纳独立只读审计 clean 结论，正式文档与版本及行为一致。复用已有转发以免中断依赖方，未切换 Agent。 |

---

## 附：本提案不改变的事项

- `/api/*` 与 `/v1/control/sync` 的请求/响应 JSON 字段、枚举、错误码、HTTP 状态码、`recovery` 规则与 `contract_version=80`；
- `computeScrollEffect` 的两级容器匹配、四步隔离配对、双参照位移/换血/负证据判据及 `scroll.effect` 白名单日志键；
- `directAxis`、`scrollContainerAxisCompatible`、四级重叠梯队、坐标手势与 `scroll_rebind` 的规划/重验控制流逻辑（仅经 `observation.ScrollClassAxis` 对齐固定单轴级消除竖向 `ViewPager2` 冲突）；
- `observation.quality` 在 MCP `result v4` 文本与工具描述面的严格隐藏与探针拒收门禁；
- `act` 的输入 JSON Schema 结构（无描述摘要与 `TestDiscoverySchemaStructureBaseline` 不变）、`ServerInstructions()` 正文及 `eval/` 离线评测集；
- 装饰摘要直接 `scroll` 返回 `not_scrollable` 与 `targetMissingSwipe` 返回 `target_missing_action` 的原句与行为；
- Android 控制 App 核心业务、Shizuku UserService、恢复账本 v5 与固定制品 `third_party/uiautomator`。
