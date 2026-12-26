# 提案：增强动态页面与瞬态控件的认领后重校验、零派发重锚与拒绝候选重定位

状态：已实现（实现提交 `68fc012d5a7d356661e92c2688731030a18537cf`，2026-12-27）。
实现与验证见[同名验证记录](../../verification/act-dynamic-revalidation-rebind-and-candidates.md)。第 0–10 节保留确认时的方案和基线行号，第 11 节记录落地结果。
基线提交：`eff099951d8ae318ad1be06485d234ef651344c9`（分支 `master`，提交日期 `2026-12-26`，撰稿日期 `2026-12-27`）。
适用范围：`act` 工具（`tap`、`long_press`、`text`、`scroll`）认领观察 `O` 后的实时重校验阶段（`phase=revalidate`）、零派发自动重锚（`container_rebind` / `text_rebind` / 新增 `scroll_rebind`）以及 `409 target_changed` 首响应交付新 `O` 后的拒绝候选重定位与排序过滤；不改变静态准入、raw `swipe`、`key`、坐标手势（`double_tap` / `pinch`）、`text` 派发后阶段（`focus` / `write` / `verify` / `submit`）、`observe` / `snap` / `wait_for` / `watch` / `app` / `shell` / `notify` / `diagnose`，也不改变 `internal/observation/match.go` 跨观察 `ref` 连续性算法与固定制品 `third_party/uiautomator/u2.jar`。
影响范围：`release/versions.json` 及版本生成脚本产物、`internal/protocol`、`internal/engine`、`internal/client`、`internal/mcp`、`scripts/mcp-probe`、`docs/{architecture,benchmark,client,control-protocol,integration,interface,maintenance-evidence,mcp,quickstart,release,runbook}.md`、`maintenance/verification/` 及发布交付物（手机单 APK 覆盖安装与 Windows `build/mcp-probe.exe` 替换）。
契约（`/api/*` 字段与 `contract_version`）：改变——① `Result.auto_recovery.strategy`（以及 `error.details.recovery_attempted`）的封闭策略集合由 3 值扩展为 4 值（新增 `"scroll_rebind"`，沿用 `original_ref` 与 `recovered_ref` 成对必填规则）；② 认领后重校验与零派发重锚的匹配/放宽语义与 `409 target_changed` 候选重定位排序过滤语义升级；不增删 `/api/*` 请求/响应字段、`error.details` 白名单键、`candidates` 6/7 字段结构、`error.details.reason` 9 值闭集、MCP 14 工具名称与工具目录指纹。通过单一版本源 [release/versions.json](../../../release/versions.json) 同步递增 `release_version`（`0.99.0` → `0.100.0`）、共同 `contract_version`（`72` → `73`）与 `android_version_code`（`105` → `106`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[internal/engine/act.go](../../../internal/engine/act.go)、[internal/engine/act_recovery.go](../../../internal/engine/act_recovery.go)、[internal/engine/act_rebind.go](../../../internal/engine/act_rebind.go)、[internal/engine/act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go)、[internal/engine/act_rejection_diagnostics.go](../../../internal/engine/act_rejection_diagnostics.go)、[internal/engine/act_target_shared.go](../../../internal/engine/act_target_shared.go)、[internal/engine/ref_overlap.go](../../../internal/engine/ref_overlap.go)、[internal/engine/ref_overlap_scroll.go](../../../internal/engine/ref_overlap_scroll.go)、[internal/engine/scroll.go](../../../internal/engine/scroll.go)、[internal/engine/scroll_ref_plan.go](../../../internal/engine/scroll_ref_plan.go)、[internal/engine/scroll_overlay.go](../../../internal/engine/scroll_overlay.go)、[internal/engine/tap_scope.go](../../../internal/engine/tap_scope.go)、[internal/protocol/responses.go](../../../internal/protocol/responses.go)、[internal/protocol/errors.go](../../../internal/protocol/errors.go)、[internal/mcp/result_text.go](../../../internal/mcp/result_text.go)、[scripts/mcp-probe/result.go](../../../scripts/mcp-probe/result.go)、[scripts/mcp-probe/result_v4.go](../../../scripts/mcp-probe/result_v4.go)）。

---

## 0. 摘要

实机报告（`.state/mobile-use-redmi-test-report-20261226-2347.md`，336 次工具调用）显示 `409 target_changed` 占全部顶层错误的 60%（9/15），集中出现在动态扫描列表（WLAN）、异步加载页面（B 站历史“批量管理”）、瞬态浮层（播放器控制栏、倒计时弹窗）、动态容器移除（贴吧横向容器）与重复模板列表（贴吧楼层“赞”）。源码核查发现两条独立根因：① 零派发重锚漏用 `resource-id`、将同节点/同子树重复文本误判为全屏模板重复、排除了静态 `L2` / `bubble_ancestor` / `coextensive_child` / `scroll`、且对含数字标签与子树副文本变动过脆；② 拒绝后 `candidates` 收集器完全忽略原目标语义、把绝对交集面积放在首位导致半屏/全屏祖先卡片霸占前排、全页兜底丢弃距原位置距离且 `readable` 排序键实为死代码。本提案按用户确认的 **R2+（S3 + N3 + M3 + T1）** 路线：在不破跨窗/抽屉/遮罩/双帧唯一/`tier4Proven`/`TapProof`/`STOP` 硬红线的前提下，补齐 `resource-id` 锚点（靠双帧唯一性自动免疫重复混淆 ID）、修复同子树重复计次、开放 `L2`/`bubble_ancestor`/`coextensive_child` 与 **`scroll_rebind`（S3 全页唯一前景同轴兜底，保持既有 `sameScrollScope` 副轴防线）**、放宽**含数字与数字骨架锚点（N3）**、取消 `container_rebind` 2/3 子树骨架重叠门禁（**M3**）、新增**父卡片作用域模板按钮重锚（T1）**，并全面重构拒绝后 `candidates` 的语义感知重定位、排序与巨型容器过滤。本提案明确不改动 `candidates` 字段结构、不放开 `L3` 与 `bubble_colocated` 重锚、不猜多候选、不重锚真正消失或语义翻转的控件。

---

## 1. 问题

### 1.1 现象与代价

根据 2026-12-26 REDMI K80（Android 16 / HyperOS 3.0，虚拟屏模式）336 次工具调用的实机测试报告，`diagnose` 累计 15 次顶层错误中 `409 target_changed` 占 **9 次**（其余 6 次分散在 5 类错误），每次失败不仅强制消耗当前 `ready O` 并交付新 `O`（含整树/差异传输与调用方二次推理），在候选质量差时还会迫使调用方额外追加 `inspect` / `snap` / `observe(full=true)`：

1. **动态刷新列表与异步加载页的假阳性 `target_missing`**：WLAN 列表扫描插入/重排期间两次点击“高级设置”均在 `phase=revalidate` 返回 `target_missing`；B 站历史记录“批量管理”首次点击报 `target_changed`，二次重试立即成功。每次无效拒绝至少多耗 150ms 瞬态等待 + 1 次设备抓帧 + 1 轮调用方往返。
2. **动态容器变化直接拒绝滚动**：贴吧横向容器 `n10180` 在滑动/刷新后失配，受控 `scroll` 仅做原容器复检即返回 `409 target_changed`，无跨容器重锚通道。
3. **`target_ambiguous` / `target_missing` 拒绝候选失真**：
   - 贴吧楼层“赞”按钮报 `reason=target_ambiguous` 时，`error.details.candidates` 被多个大面积 `overlapping` 卡片占满，无法定位实际按钮；
   - B 站播放器自动隐藏“暂停”（`n7418`）后报 `target_missing`，`candidates` 给出屏幕别处无关的小尺寸 `competing` 控件；
   - 会员购弹窗遮挡或倒计时自动关闭、WLAN 列表平移后，`candidates` 同样难以直接指向新位置上的同类控件。
4. **必须保留的正确拒绝样本**：播放器已隐藏“暂停”、会员购已关闭弹窗、贴吧评论二次点击“发表”（已提交关闭）与贴吧真正从树移除的容器属于真实目标变化，引擎不得为了降低计数而盲点；这些场景的价值在于返回干净、准确的新 `O` 与 `candidates`。

### 1.2 证据链

分诊结论：**2 处实现缺陷 + 主体属行为契约与取舍演进**（按两条独立通路逐一核对当前 `HEAD` 代码）。

#### 通路 A：认领后重校验与零派发重锚（[act.go](../../../internal/engine/act.go)、[act_recovery.go](../../../internal/engine/act_recovery.go)、[act_rebind.go](../../../internal/engine/act_rebind.go)、[act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go)、[scroll.go](../../../internal/engine/scroll.go)）

| 序号 | 代码位置 | 核实事实 |
|---|---|---|
| A1 | [act_rebind.go:80-86](../../../internal/engine/act_rebind.go#L80-L86)、[L320-L364](../../../internal/engine/act_rebind.go#L320-L364)、[L414-L422](../../../internal/engine/act_rebind.go#L414-L422) | `container_rebind` 完全未读取 `ResourceID`/`Role`/`Package`/`ClassName`；`actRebindStaticTexts` 第 417 行剔除一切含 `unicode.IsDigit` 的文本，凡唯一 `resource-id` 图标按钮或含数字文本控件（如 `"Wi-Fi 6"`、`"5G"`、`"赛博朋克2077"`、`"1080P"`）在 L82 因 `len(oldAnchors) == 0` 直接放弃（`Attempted=false`）。 |
| A2（缺陷） | [act_rebind.go:366-377](../../../internal/engine/act_rebind.go#L366-L377)、[L424-L453](../../../internal/engine/act_rebind.go#L424-L453) | `actRebindOwnTexts` 对同一非编辑节点同时输出 `Text` 与 `Description`，`actRebindUniqueTexts` 全树逐条累加 `counts[text]++`。只要单节点 `Text == Description` 或容器 `Description` 复述其子 `TextView.Text`（Android 无障碍常规写法），该唯一文本就会计次 `2` 并落入 `repeated = true`，在 [act_rebind.go:325-329](../../../internal/engine/act_rebind.go#L325-L329) 误报 `target_ambiguous`，并于 Attempt 2 经 [act.go:340-342](../../../internal/engine/act.go#L340-L342) 覆写原 `target_missing`。 |
| A3 | [act_recovery.go:80-92](../../../internal/engine/act_recovery.go#L80-L92)、[act_rebind.go:47-61](../../../internal/engine/act_rebind.go#L47-L61)、[act.go:1349](../../../internal/engine/act.go#L1349)、[ref_overlap.go:199-224](../../../internal/engine/ref_overlap.go#L199-L224) | `canRebindActTarget` 第 81 行硬性要求 `tap.relaxLevel == relaxLevelL1`（尽管 `act_rebind.go:121` 的 `scope.revalidateRelaxation(req.OrigPlan, 4)` 已校验 `L2` 的 `enclosingSigs` 覆盖守恒且 `L2` 不产生 `warnings`）；第 89 行禁止一切 `bubble_ancestor`、`coextensive_child` 与 `colocated` 进入重锚；`revalidateBubbleTapFrame` 子节点失配返回 `child_changed` 亦被第 81 行排除；`scroll` 在第 85-91 行完全未接入重锚。 |
| A4 | [act_revalidation_policy.go:1426-1483](../../../internal/engine/act_revalidation_policy.go#L1426-L1483)、[act_rebind.go:424-453,474-485](../../../internal/engine/act_rebind.go#L474-L485) | `subtreeSkeletonMatch` 强制至少 1 条不含任何 `unicode.IsDigit` 的锚点；`numericSkeleton` 仅处理 ASCII `'0'..'9'`，未覆盖全角/Unicode 数字；`actRebindSkeletonOverlap` 要求整个子树 `inter*3 >= union*2`（2/3 Jaccard），2 文本行副标题变更（`inter=1, union=3`）直接失败；重复模板按钮（如列表卡内“关注/赞”）在 `actRebindUniqueTexts` 命中 `repeated=true` 即拒，不会利用上层唯一卡片消歧。 |
| A5 | [scroll.go:1024-1226](../../../internal/engine/scroll.go#L1024-L1226)、[scroll_ref_plan.go:209-253](../../../internal/engine/scroll_ref_plan.go#L209-L253)、[scroll_overlay.go:33-91,349-415](../../../internal/engine/scroll_overlay.go#L349-L415)、[responses.go:1058-1099](../../../internal/protocol/responses.go#L1058-L1099) | `revalidateScrollTarget` 仅针对静态 `plan.container` 探测并要求 `sameScrollScope`（主轴重叠 ≥50%、副轴边距差 ≤2%），容器消失或重建失配即返回 `target_missing` / `lineage_changed`；`AutoRecoveryView.Strategy` 当前封闭 3 值为 `transient_retry` / `text_rebind` / `container_rebind`，在 [responses.go:1091](../../../internal/protocol/responses.go#L1091)、[result_text.go:825](../../../internal/mcp/result_text.go#L825) 与 [scripts/mcp-probe/result.go:59](../../../scripts/mcp-probe/result.go#L59) 三处同步校验。 |

#### 通路 B：`409 target_changed` 拒绝后候选重定位与排序（[act_rejection_diagnostics.go](../../../internal/engine/act_rejection_diagnostics.go)、[act_target_shared.go](../../../internal/engine/act_target_shared.go)、[tap_scope.go](../../../internal/engine/tap_scope.go)）

| 序号 | 代码位置 | 核实事实 |
|---|---|---|
| B1（缺陷） | [act_rejection_diagnostics.go:286,303,315-317](../../../internal/engine/act_rejection_diagnostics.go#L286-L317)、[tap_scope.go:556-576](../../../internal/engine/tap_scope.go#L556-L576) | `collectRectRejectionCandidates` 用 `readable: !anonymousPlainNode(node)` 区分具名按钮与匿名容器，但上游 `L282`/`L286` 已要求节点有动作，而 `anonymousPlainNode` 第 563 行见 `len(node.Actions) != 0` 必然返 `false`，导致所有候选 `readable` 恒为 `true`（死代码）。 |
| B2 | [act_rejection_diagnostics.go:293-322](../../../internal/engine/act_rejection_diagnostics.go#L293-L322)、[act_target_shared.go:17-18,661](../../../internal/engine/act_target_shared.go#L661) | 排序第一关键字为绝对交集面积 `a.overlap > b.overlap`：原目标是小按钮时，包住它的半屏/全屏卡片拿到 100% 满分 `overlap`，碾压哪怕偏移 1px 的真实按钮；且完全不过滤 ≥50% 屏巨型容器或包住更具体可执行子控件的祖先壳，极易占满 `maxCandidateDryRuns = 16` 与 `maxStaticCandidates = 4`。 |
| B3 | [act_rejection_diagnostics.go:70-76,256-328](../../../internal/engine/act_rejection_diagnostics.go#L70-L76) | `matched == nil`（以及非 `scroll` 下 `matched != nil && len(candidates) == 0`）仅传旧矩形 `region`，彻底丢弃原目标的文案、子树文本、`resource-id`、`role` 与面积；若旧 `region` 被无关大框占住则永远不检索全页同语义候选；若 `local` 为空走 L74 传空 `device.Rect{}`，连原中心 `distance` 也一并丢弃（L312 跳过），退化为“全屏面积最小的前 16 个任意可点节点”。 |
| B4 | [act_rejection_diagnostics.go:270-277](../../../internal/engine/act_rejection_diagnostics.go#L270-L277) | `point.behind` 层序剔除仅对坐标操作启用，`ref` 操作在弹窗/多窗口重叠时未优先排序前景窗口候选，导致前 16 个干跑名额容易被底层窗口或背景大框挤占。 |

**同类核查结论**：
- `matched != nil` 路径（[tap_scope.go:2144-2321](../../../internal/engine/tap_scope.go#L2144-L2321) `collectTapFallbackCandidates` / `collectTextFallbackCandidates`）已排除全部 `isPublicAncestor(view, node, target)`（L2173/L2269），仅显式保留最近单层 `ancestor` 关系，不存在巨型祖先淹没问题；
- `scroll` 拒绝候选已接入 `filterScrollCandidateEntries`（[act_rejection_diagnostics.go:250-252](../../../internal/engine/act_rejection_diagnostics.go#L250-L252)），遮罩与跨窗过滤完备，重构 `collectRectRejectionCandidates` 时必须保持 `isScroll` 分支保留 `isScrollContainer` + `directAxis` + `filterScrollCandidateEntries` + `area` 降序不变；
- `text_rebind` 的 A2 静态文本路径（[act_rebind.go:179-196](../../../internal/engine/act_rebind.go#L179-L196)）共享 `actRebindStaticTexts` 与 `actRebindUniqueTexts`，按同一 N3 口径同步放宽含数字静态标签，但**严格保留**“可编辑节点自身 `Text`（输入草稿值）永不作为标签锚点、且与 `Description` 碰撞必拒”的隔离语义（覆盖 [act_rebind_test.go:255-261,298](../../../internal/engine/act_rebind_test.go#L255-L261)）。

### 1.3 为什么直觉会出错

1. **为什么不能对所有 `Text == Description` 一律去重、也不能在子树唯一性里把可编辑节点的 `Text` 计入子树身份计数？**
   可编辑输入框自身的 `Text` 是已输入草稿值而非稳定控件身份；[act_rebind_test.go:298](../../../internal/engine/act_rebind_test.go#L298) 专门防止输入草稿与控件 `Description` 同串碰撞伪造唯一标签。因此同节点 `Text == Description` 去重**仅适用于非可编辑节点**，且子树唯一性必须用**排除可编辑值的子树身份计数 `subtreeIdentityOccs`** 直接比对**含可编辑值的全树总计数 `totalOccs`**（`1 != 2` 立即拦截碰撞）。
2. **为什么阶 1 遇到 `repeatedExact == true`（如双“购买”按钮）时不能继续落入阶 3（N3 骨架），但允许尝试阶 2 与阶 4（T1）？**
   卡片 1 常附带 `"3赞"` 而重复副本卡片 2 无子标签；若双 `"购买"` 按钮落入阶 3，N3 会凭 `"#赞"` 绕过重复按钮歧义误放行（击穿 [act_rebind_test.go:380](../../../internal/engine/act_rebind_test.go#L380)、[act_recovery_integration_test.go:266](../../../internal/engine/act_recovery_integration_test.go#L266) 与 [act_tap_proof_test.go:293](../../../internal/engine/act_tap_proof_test.go#L293)）。跳过阶 3 同时允许阶 2（唯一 `ResourceID`）与阶 4（T1 唯一父卡片）消歧，无果则收口为 `target_ambiguous`，两全其美。
3. **为什么 `scroll_rebind` 不应接入 `scroll_scope_changed`？**
   当原滚动容器已被 Tier 1–5 唯一匹配到同一节点、仅因副轴偏移超过 2% 触发 `sameScrollScope` 拒绝（`scroll_scope_changed`）时，若再把该节点送入跨容器 `scroll_rebind`，其会在 Stage 1/2 唯一自匹配，直接静默架空 `sameScrollScope` 副轴防线。跨容器重锚应精准聚焦容器**消失或重建失配**（`target_missing` / `lineage_changed`）。
4. **为什么不能直接给 `candidates` 增加 `label` 或 `text` 字段来帮调用方辨识？**
   [docs/interface.md:96](../../../docs/interface.md#L96) 明确规定 `candidates` 绝不含 `label`/`value`/`text`（正文一律由随错交付的新 `O` 树承载）。正确做法是在固定 6/7 字段契约内，把最可能是目标的真实可执行前景控件排进前 4 名并剔除无关巨型背景容器。

---

## 2. 目标与非目标

### 目标

1. **修复 2 处已核实缺陷**（先落先红复现用例再修绿）：修复 `actRebindUniqueTexts` 同节点/同目标子树重复文本误判，以及 `collectRectRejectionCandidates` 中 `readable` 死代码。
2. **实现 R2+（S3 + N3 + M3 + T1）高覆盖零派发重锚**：
   - `container_rebind` 增加双帧唯一 `resource-id` 与 `(Package, ResourceID, Role, Text/Desc)` 锚点（靠双帧唯一性自动免疫重复混淆 ID 如 `obfuscated`）；
   - **N3**：统一按 `unicode.IsDigit` / `unicode.IsSpace` 升级 `isDynamicNumericToken` / `numericSkeleton`，放开含真实文字的精确含数字文本锚点与全树唯一 `#` 数字骨架锚点（覆盖 `container_rebind`、`text_rebind` A2 与 Tier 4/5 `subtreeSkeletonMatch`），仍拒绝纯数字 token 单独锚定；
   - **M3**：移除 `container_rebind` 的 2/3 子树骨架重叠门槛（保留自身非动态标签不冲突、几何面积比 `[0.25, 4.0]`、水平重叠 ≥50%、非全屏兜底、`TapProof` 与 `tier4Proven` 守卫）；
   - **T1**：当 `tap`/`long_press` 重复模板按钮自身无全树唯一锚点时，通过上层非滚动、`<50%` 屏、双帧唯一的父卡片容器作用域实现卡内唯一模板按钮重锚；
   - **扩面**：开放静态 `L2`（保留 `enclosingSigs` 覆盖守恒，仍拒 `L3`）、`bubble_ancestor`（含 `child_changed`）与 `tap`/`long_press` `coextensive_child`（支持新帧同界委托下钻）的受控重锚；
   - **S3（`scroll_rebind`）**：为 `scroll(container.ref)` 在 `target_missing` / `lineage_changed` 下新增零派发三阶跨容器重锚（同源语义/资源 → 同视口几何替换 → 同窗口前景全页唯一同轴可执行容器兜底），严格注入实体遮罩硬掩码并同步接入 `AutoRecoveryView`（策略 `"scroll_rebind"`）、`mcp` 与 `mcp-probe`。
3. **重构 `409 target_changed` 拒绝后候选重定位与过滤**：对非 `scroll` 结合原目标语义（自身文本优先于子树文本 / 骨架 / `resource-id` / `role`）、IoU（坐标用 `overlap > 0`）、尺寸相似度、距原位置中心距离（全局兜底不丢距离）与前景窗口优先级排序，智能过滤 ≥50% 屏巨型容器与面积 ≥原目标 4 倍的包裹祖先壳（不误弃唯一前景大浮层），保持 `scroll` 路径原有遮罩过滤与面积降序不变。
4. **完成发布与闭环交付**：按 [AGENTS.md](../../../AGENTS.md) 第 19 条完成单一版本源升级（`0.100.0` / `contract_version=73` / `versionCode=106`）、手机单 APK 覆盖安装、最小实机闭环与 Windows `build/mcp-probe.exe` 替换及双端口转发独立探针验收。

### 非目标

1. 不修改 `candidates` 6/7 字段结构、`error.details` 白名单键集合、`reason` 9 值枚举或 MCP 14 工具入参 schema 与目录指纹；
2. 不放开静态 `L3`（含 `warnings` 与 `partialSigs`）、`bubble_colocated`、`text` `delegateRaw`、坐标 `scroll({x,y})`、raw `swipe`、`key`、`double_tap`、`pinch` 的跨节点重锚；
3. 不改变 `sameScrollScope` 对已匹配同滚动容器的副轴防线（`scroll_scope_changed` 不进 `scroll_rebind`）；
4. 不改变 `text` 写后提交（`matchKeyboardShiftedSubmitNode` 的 `actMatchTapLikeExact` 与 `dispatchText`）、`settle` 采样、`internal/observation/match.go` 跨观察 `ref` 连续性算法，或固定制品 `third_party/uiautomator/u2.jar`；
5. 不手改 Android Java 控制 App 业务源码（仅由 `scripts/generate-version.ps1` 更新生成版本文件）；
6. 绝不在多候选之间猜测派发、绝不跨窗口或穿前景遮罩/实体抽屉派发、绝不改变 `TapProof` 在唯一匹配后校验的顺序。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
|---|---|---|---|
| R1：最小修复 | 仅修 2 处 bug（同子树重复计次 + `readable` 死代码）与 Part B 拒绝候选排序过滤 | 改动最小、契约不变 | WLAN/B 站中 `L2`、唯一 `resource-id`、`bubble_ancestor`、含数字标签、重复卡片按钮与滚动换壳继续高频 `target_changed`，多耗往返 |
| R2：保守重锚（S2 + N2 + M2 + T1）+ Part B | 补 `resource-id`/`L2`/`bubble`/T1 与 Part B，但 `scroll_rebind` 限制主容器 ≥20% 屏、含数字仅精确不变、保留 Jaccard ≥1/2（单行 ≥1/3） | 风险更低、需同步 `scroll_rebind` 枚举 | 局部小滚动容器重建移位、榜单/计数主标题数字跳变、卡片副文本大换血仍会触发一次拒绝重试 |
| **R2+（S3 + N3 + M3 + T1，已选定）** | 在 R2 基础上按用户明确确认采用全档位激进放宽：**S3**（同窗前景全页唯一同轴滚动容器兜底不限面积，仅限 `target_missing`/`lineage_changed`）、**N3**（含数字与唯一 `#` 骨架锚点进入重锚与 E3）、**M3**（移除 `container_rebind` 2/3 Jaccard 门禁）、**T1**（父卡片作用域模板重锚）+ 完整 Part B 语义候选重定位与过滤 | 需新增 `"scroll_rebind"` 策略枚举、递增 `contract_version`（72→73）并同步 `protocol`/`mcp`/`mcp-probe`/docs 与 §8.1 所列既有边界单测 | 见 §7.2 明确边界：局部小横滑条滚出屏而页面别处恰剩唯一同轴横滑条时 S3 会重锚过去；单屏唯一 `"选项1"→"选项2"` 或 `"3月1日"→"3月2日"` 跳变时 N3 会跟随；同页局部展开面板复用了唯一标题且面积在 4 倍内、水平重叠 ≥50% 时 M3 可能重锚过去 |

**选择理由**：用户已明确选定 **R2+（S3 + N3 + M3 + T1）** 方向，优先最大化动态页面上的零往返自愈率，同时以三条硬底线（同窗与前景遮罩隔离、每阶段严格唯一绝不猜多候选、`TapProof` + `tier4Proven` 全树遮挡证明 + 自身非动态语义不冲突）兜底安全上限，并由 Part B 保证任何无法安全自动派发的失败都返回干净精准的新候选。

---

## 4. 判据

以下每条均为代码与单测可直接判定的确定性规约。

### 4.1 统一文本归一化与子树作用域唯一性（缺陷 A2 修复 + N3）

1. **Unicode 数字与空白一致化**（[act_revalidation_policy.go:1426-1456](../../../internal/engine/act_revalidation_policy.go#L1426-L1456)）：
   - `isDynamicNumericToken(s string) bool`：遍历 rune，`s` 非空、至少包含 1 个 `unicode.IsDigit(r)`，且每个 rune 仅能是 `unicode.IsDigit(r)`、`unicode.IsSpace(r)` 或分隔/计量符集合 `{'.', ',', ':', '+', '-', '/', '%'}`（防止 `"\t17"` / `"17\n"` 逃逸）；
   - `numericSkeleton(s string) string`：按 rune 遍历，将每段连续 `unicode.IsDigit(r)` 折叠为单个 `'#'`（如 `"360赞"` → `"#赞"`、`"Search archive ２"` → `"Search archive #"`、`"第١页"` → `"第#页"`）。
2. **节点文本采集**：
   - `actRebindNodeTexts(node *device.RawNode, includeEditorValues bool) []string`：仅当 `node.Visible && !node.Password` 时采集非全空白的 `Text`（若 `includeEditorValues || !node.Editable`）与 `Description`；**当 `!node.Editable` 且 `Text` 与 `Description` 均非空且精确相等时去重为 1 条**（修复 A2 同节点重复计次；**可编辑节点绝不去重**，维持 `text_rebind` A2 对草稿文本与描述碰撞的严格隔离）。
   - 目标身份文本 `actRebindIdentityTexts(capture, index)` 沿用 `includeEditorValues = false`（永不把可编辑字段草稿值当作身份锚点）；全树重复统计 `totalOccs` 沿用 `includeEditorValues = true`（防草稿值重复被忽视，同既有 [act_rebind.go:435](../../../internal/engine/act_rebind.go#L435)）。
3. **目标子树作用域唯一性（修复 A2 同子树重复计次，同时保住可编辑值隔离）**：
   - 设 `totalOccs(capture, keyFn)` 为全树所有可见非密码节点按 `actRebindNodeTexts(node, true)` 提取并经 `keyFn`（精确串或 `numericSkeleton`，跳过 `isDynamicNumericToken`）映射后的总出现次数表；
   - 设 `subtreeIdentityOccs(capture, rootIdx, keyFn)` 为以 `rootIdx` 为根的子树内按 `actRebindNodeTexts(node, false)`（**排除可编辑 `Text`**）提取并经 `keyFn` 映射后的身份出现次数表；
   - 一个 key `k` 在 `original` 上对目标 `T_orig` 唯一，当且仅当 **`subtreeIdentityOccs(original, oldIdx, keyFn)[k] > 0` 且 `subtreeIdentityOccs(original, oldIdx, keyFn)[k] == totalOccs(original, keyFn)[k]`**；
   - 同理，在 `fresh` 上对候选 `C` 唯一，当且仅当 **`subtreeIdentityOccs(fresh, candIdx, keyFn)[k] > 0` 且 `subtreeIdentityOccs(fresh, candIdx, keyFn)[k] == totalOccs(fresh, keyFn)[k]`**。
   - *对照核验*：① 非可编辑 `Button(text="批量管理", desc="批量管理")` 去重后 `1 == 1` 通过；② `Row(desc="高级设置") -> TextView(text="高级设置")` 为 `2 == 2` 通过；③ 可编辑 `EditText(text="Search archive", desc="Search archive")` 的 `subtreeIdentityOccs=1`、`totalOccs=2`（`1 != 2`）被严格拒绝，完整守护 [act_rebind_test.go:298](../../../internal/engine/act_rebind_test.go#L298)。
   - **精确重复检测 `repeatedExact`**：沿用 [act_rebind.go:448](../../../internal/engine/act_rebind.go#L448) 语义且与候选几何门禁解耦——对 `T_orig` 任一非动态精确身份文本 `k`，只要 `fresh` 上存在至少 1 个以身份文本（`actRebindNodeTexts(node, false)`）发出 `k` 的原始节点（若仅可编辑草稿值发出 `k` 则不计为重复，守护 [act_rebind_test.go:374](../../../internal/engine/act_rebind_test.go#L374)），且满足以下任一条即记 `repeatedExact = true`：① 在 `original` 上 `subtreeIdentityOccs(original, oldIdx, exact)[k] < totalOldOccs[k]`（双帧均重复）；② 在 `fresh` 上取以身份文本发出 `k` 的最浅原始节点 `top`（同最浅深度任取其一），满足 `subtreeIdentityOccs(fresh, top, exact)[k] < totalFreshOccs[k]`（`fresh` 上存在互不为祖孙的多次出现或草稿碰撞，且不会把单节点因几何/自身文本冲突落选的负例误标为 `target_ambiguous`）。
4. **Tier 4 / Tier 5 `subtreeSkeletonMatch`（N3）**：
   - [act_revalidation_policy.go:1458-1483](../../../internal/engine/act_revalidation_policy.go#L1458-L1483)：继续过滤 `isDynamicNumericToken(text)`，保留 `sameReadableMultiset(skeletons(oldTexts), skeletons(newTexts))` 非空全等判定，**移除原有的“必须含 0 数字精确锚点”限制**；纯数字替换（`"10"→"11"`）、业务词翻转（`"确认"→"取消"`）与列表卡标题替换（`"商品A"→"商品B"`）仍被 `sameReadableMultiset` 拒绝；`matchKeyboardShiftedSubmitNode` 的 `actMatchTapLikeExact` 保持精确多重集不变。

### 4.2 锚点优先级阶梯与流转规约

对 `container_rebind`（直接目标 / `bubble_ancestor` 子节点 / `coextensive_child` 目标 / T1 父卡片）按以下强到弱 4 阶顺序尝试匹配（**注：阶 2 与阶 4 仅用于 `container_rebind`，不用于 `text_rebind`；`text_rebind` A2 仅使用阶 1 → 阶 3**）：

- **统一流转铁律**：
  1. 任意一阶由唯一锚点筛出 **≥2 个合格候选**（真结构歧义，如直接点击下的嵌套双壳 [act_rebind_test.go:397](../../../internal/engine/act_rebind_test.go#L397)）→ **立即返回 `target_ambiguous`，绝不降阶**；
  2. 若阶 1 产生 0 条唯一精确锚点且 `repeatedExact == true`（双帧均重复或新帧重复，如多个“购买”/“赞”按钮）：置 `pendingAmbiguous = true`，**跳过阶 3（N3 骨架，防止卡片内附带 `"3赞"` 等骨架绕过重复按钮歧义）**，继续尝试阶 2（`ResourceID`）与阶 4（T1 父卡片）；若阶 2 与阶 4 均未唯一命中，则最终收口为 `target_ambiguous`；
  3. 仅当阶 1 未命中且 `!repeatedExact` 时，才按序经阶 2 → 阶 3（N3 骨架）→ 阶 4（T1 父卡片）尝试。

各阶精确定义：

1. **阶 1 — 精确文本锚点（含真实文字的含数字精确串，如 `"高级设置"`、`"Wi-Fi 6"`、`"5G"`、`"赛博朋克2077"`）**：
   - 收集 `T_orig` 中所有 `!isDynamicNumericToken(s)` 且在 `original` 上满足 §4.1(3) 子树作用域唯一的精确串集合 `exactAnchors`；
   - 候选 `C` 须通过前置几何/动作/非冲突门禁，且对至少 1 条 `k ∈ exactAnchors` 满足 `fresh` 上 §4.1(3) 子树作用域唯一。
2. **阶 2 — 双帧唯一 `ResourceID` 锚点（仅 `container_rebind`，靠双帧唯一性自动免疫重复混淆 ID 如 `obfuscated`）**：
   - 仅当 `T_orig.Package != ""` 且 `T_orig.ResourceSet && T_orig.ResourceID != ""` 时启用：
   - **2a（独立资源唯一）**：按全原始树所有节点（含不可见，与 Tier 4 E2 `countResourceAnchors` [act_revalidation_policy.go:1262-1275](../../../internal/engine/act_revalidation_policy.go#L1262-L1275) 一致）统计 `(DisplayID, Package, ResourceID)`，要求在 `original` 与 `fresh` 中均严格出现 `1` 次；候选 `C` 拥有该 `ResourceID` 且满足前置门禁，**并附加反空白占位守卫**：若原目标自身非动态文本非空（`len(oldOwn) > 0`），而候选整棵子树不含任何可见非密码非空可读文本，则拒绝 2a（防止原按钮变成同 ID 空加载壳时误点）；
   - **2b（组合资源 + 精确文本唯一）**：当 `ResourceID` 自身非全树唯一（如 `android:id/title`、通用列表项 ID）且 `T_orig` 拥有非动态自身/子树精确文本 `t` 时，在全树所有非 `context` 公开节点（含禁用节点，防禁用副本被忽略）中统计 `(DisplayID, Package, ResourceID, Role, t)`，要求双帧均严格为 `1` 次且候选满足前置门禁。
3. **阶 3 — N3 数字骨架锚点（`numericSkeleton(s)`，在 `pendingAmbiguous == true` 时跳过）**：
   - 仅当阶 1、阶 2 均 0 命中且 `!pendingAmbiguous` 时运行；
   - 收集 `T_orig` 中所有 `!isDynamicNumericToken(s)` 且含至少一个 `unicode.IsDigit` 字符（从而 `skel := numericSkeleton(s) != s`）的骨架串，要求 `skel` 在 `original` 与 `fresh` 上均满足 §4.1(3) 子树作用域唯一（例如单屏唯一 `"第3名"→"第4名"`、`"选项1"→"选项2"`；若屏上已有 2 个 `"选项#"` 则不满足唯一自动拒绝）。
4. **阶 4 — T1 父卡片作用域模板按钮重锚（仅 `container_rebind` 的直接目标与 `bubble_ancestor` 子节点，不递归用于父卡片自身，不用于 `text_rebind`）**：
   - 仅当阶 1–3 均未命中时触发；
   - 沿 `T_orig` 的原始父链向上查找最多 `maxTemplateCardDepth = 6` 层，遇 `isRawWindowRoot`、`node.Scrollable` 或面积 `≥ 50%` 屏（`rectArea64(clipped)*2 >= screenArea`）立即停止；
   - 取**最近**的满足 `Visible && SameDisplay && SamePackage && Area < 50% screen` 且具备至少 1 条阶 1 / 阶 2a / 阶 3 唯一锚点的祖先作为 `Card_orig`；
   - **卡内模板匹配谓词 `templateControlMatches(oldRaw, oldPub, candRaw, candPub)`**：
     - 必选：同 `DisplayID`、同 `Package`、同公共 `Role`；
     - **`ResourceID` 严格一致性**：若 `oldRaw` 或 `candRaw` 任一侧携带非空 `ResourceID`（`ResourceSet && ResourceID != ""`），要求双侧均非空且精确相等（禁止单边缺失静默跳过）；
     - **文本 / 无文本双分支**：
       - 若 `T_orig` 有非动态自身/子树身份文本：要求候选共享至少 1 条精确文本或 N3 骨架，且自身非动态文本不冲突；
       - 若 `T_orig` 无非动态身份文本（纯图标或纯数字计数如 `"9"`）：要求**双侧均携带相同的非空 `ResourceID`**（如混淆后的 `obfuscated` 或业务图标 ID，彻底拦截双侧空 ID 无字按钮误绑）且同 `ClassName`，且候选自身无冲突非动态文本；
   - **卡内双端唯一性**：`Card_orig` 严格后代中满足 `templateControlMatches`（及目标动作或非交互门禁）的公开节点计数必须严格为 `1`（即 `T_orig` 自身）；
   - **新帧卡片定位**：在 `fresh` 中找满足 `Visible && SameDisplay && SamePackage && !isRawWindowRoot && !Scrollable && Area < 50% screen`、`actRebindGeometry(cardOrig.Bounds, cardFresh.Bounds)` 且唯一承载 `Card_orig` 锚点的所有节点，按祖孙关系归约到**极小（最深）卡片根集合**（消除单张卡片外围透明包装壳产生的伪歧义）；极小卡片根数必须严格为 `1`（`≥2` 互不为祖孙则返 `target_ambiguous`，`0` 则无目标）；
   - **新帧卡内按钮定位**：在唯一 `Card_fresh` 的严格后代公开节点中筛选满足 `templateControlMatches`、面积比 `[0.25, 4.0]`、水平重叠 `actRebindHorizontalOverlap` 且卡内归一化中心横坐标差 `|relX(old, Card_orig) - relX(cand, Card_fresh)| <= 0.25` 的节点；数量必须严格为 `1`（`≥2` 返 `target_ambiguous`）。

### 4.3 M3、`L2`、`bubble_ancestor`、`coextensive_child` 与 `text_rebind` 门禁

1. **移除 2/3 子树骨架重叠校验（M3）与 `Attempted` 语义**：
   - 删除 [act_rebind.go:354-357](../../../internal/engine/act_rebind.go#L354-L357) 对 `actRebindSkeletonOverlap` 的硬性拦截；
   - 保留**自身非动态文本不冲突**：`oldOwn := actRebindNonDynamicTexts(actRebindNodeTexts(oldRaw, false))`、`candOwn := actRebindNonDynamicTexts(actRebindNodeTexts(candRaw, false))`；若两侧均非空，须满足 `sharesReadableOrSkeleton(oldOwn, candOwn)`，阻止 `"确认"→"取消"`、`"购买"→"Remove"` 误绑；
   - 保留几何与反全屏门禁：`!raw.Visible` 拒绝、非全屏兜底拒绝（`Intersect(screen) == screen`）、`actRebindGeometry`（面积比 `[0.25, 4.0]`、水平重叠 ≥50%）；
   - **`decision.Attempted` 判据**：对于 `container_rebind`（直接/`bubble_ancestor`/`coextensive_child`），仅当原目标拥有至少 1 条阶 1–3 候选锚点（非动态文本或非空 `ResourceID`）或存在合法 T1 父卡片时置 `Attempted = true`；纯数字/空白且无 `ResourceID` 且无合法父卡片的目标保持 `Attempted = false`（与 [act_rebind.go:82-84](../../../internal/engine/act_rebind.go#L82-L84) 及 [act_rebind_test.go:389](../../../internal/engine/act_rebind_test.go#L389) 一致）。
2. **准入放宽到静态 `L1`/`L2` 与 `scope.accept` 严格对齐（[act_recovery.go:80-92](../../../internal/engine/act_recovery.go#L80-L92)、[act_rebind.go:120-129](../../../internal/engine/act_rebind.go#L120-L129)）**：
   - 将 `tap.relaxLevel != relaxLevelL1` 放宽为 `tap.relaxLevel > relaxLevelL2`；静态 `L3` 计划仍禁止重锚；
   - 选点规划调用 `scope.bindTouch(freshView, req.OrigPlan.directRef)`（确保 `L2` `enclosingSignatures()` 与静态规划在 `orderUnknown` 掩码上完全同口径），随后调 `scope.revalidateRelaxation(req.OrigPlan, 4)` 核对 `signaturesCovered(freshEnclosing, oldEnclosing)`；
   - **收紧 `scope.accept` 防早停误拒**：在 `revalidateRelaxation` 返回后，叠加要求 `scope.tier4Proven(freshView, x, y)` 到 `scope.accept`，确保 `chooseTapPlan` 不会在 `direct=true` 时提前选中仅过 `provesGuidancePointPassive` 却不满足 `tier4Proven` 的点而错过同控件内其他合法安全点。
3. **`bubble_ancestor` 受控重锚（`tap`/`long_press`）**：
   - 准入：`kind ∈ {"tap", "long_press"}`、`originalRef != ""`、`tap.relaxLevel <= relaxLevelL2`、`tap.bubbleAncestorRaw != nil`、`reason ∈ {target_missing, lineage_changed, child_changed}`；
   - 步骤：
     1. 用 §4.2 锚点阶梯（阶 1–4 含 T1）在 `freshView` 定位唯一非交互公共子节点 `C_fresh`（要求 `!isTouchInteractive(C_fresh)`、同 `Role`、`actRebindGeometry(C_orig.Bounds, C_fresh.Bounds)`）；多候选返 `target_ambiguous`；
     2. 取 `A_fresh := nearestInteractiveAncestor(freshView, C_fresh)`，核验 `A_fresh != nil`、`freshTopology.isAncestor(ancestorIndex, childIndex)`（对照 [act.go:1432](../../../internal/engine/act.go#L1432)）、`validTapPublicTarget(A_fresh, action)`、非全屏且 `actRebindGeometry(oldAncestor.Bounds, A_fresh.Bounds)`；若此步任一不满足，**返回无目标（`nil, nil`，保留原错误归因而不改判 `scope_blocked`）**；
     3. 若 `kind == "tap"`，核对 `C_orig.TapProof() == C_freshRaw.TapProof()` 且 `oldAncestor.TapProof() == A_freshRaw.TapProof()`（不等则置 `ProofChanged = true` 立即返 `capability_changed`）；
     4. 以 `A_fresh` 构造 `tapScope`、`bindTouch(freshView, false)`、`revalidateRelaxation(req.OrigPlan, 4)`（并叠加 `tier4Proven` 至 `scope.accept`）、`chooseBubbleTapPoint(scope, freshView, A_fresh, C_fresh)` 与无条件 `scope.tier4Proven(freshView, x, y)`（选点/遮挡不通过返 `scope_blocked`）；
   - 产出：`decision.Strategy = "container_rebind"`、`decision.RecoveredRef = C_fresh.Ref`、`decision.Target = A_fresh`、`decision.Raw = A_freshRaw`、`decision.Frame.raw = A_freshRaw`。
4. **`coextensive_child` 受控重锚（仅 `tap`/`long_press`，`text` 委托仍禁止）**：
   - 准入：`kind ∈ {"tap", "long_press"}`、`originalRef != ""`、`tap.relaxLevel <= relaxLevelL2`、`tap.delegateRaw != nil`、`reason ∈ {target_missing, lineage_changed}`；
   - 步骤：
     1. `original` 侧锚点从 `req.OrigPlan.targetRaw`（父壳，完整涵盖 `delegateRaw` 子树）采集，M3 自身非动态文案不冲突检查的 `oldOwn` 取 `oldParent` 与 `oldDelegate` 自身非动态文案的并集（避免原帧父壳与委托子带不同文案时在新帧拆壳或下钻后误拒合法执行者）；候选池接纳 `freshView` 中满足以下任一条的非全屏节点 `cand`：① `validTapPublicTarget(cand, action)`；② 非 `context`/非 `RoleRoot`/非显式禁用且 `isTouchInteractive(cand)` 且存在 `findUniqueCoextensiveBlocker(parentScope, freshView, cand, screen, action, false)` 返回合法委托子节点的同界外层壳（支持 `delegateParentOtherAction` 及文本在外层/双层同文的场景）；
     2. 对通过 §4.2 锚点阶梯选出的候选集合，若存在祖孙对 `(A, B)` 满足 `isCoextensiveRect(A, B)` 则仅保留内层 `B`（仅限 `coextensive_child` 分支，**不影响普通直接点击 [act_rebind_test.go:397](../../../internal/engine/act_rebind_test.go#L397) 的嵌套歧义防线**）；归约后必须严格唯一（`≥2` 返 `target_ambiguous`）；
     3. 若唯一留存候选 `cand` 自身存在 `findUniqueCoextensiveBlocker(parentScope, freshView, cand, screen, action, false)` 返回的唯一同界委托 `B`（对照 [act.go:1618](../../../internal/engine/act.go#L1618)）：下钻至 `B`，核对 `oldDelegate.TapProof() == B_raw.TapProof()`（`tap`），按 `parentScope.bindTouch(freshView, req.OrigPlan.directRef)` + `delegateScope.bindDelegate(freshView, parentScope)` + `delegateScope.revalidateRelaxation(req.OrigPlan, 4)`（叠加 `tier4Proven`）+ `chooseTapPlan` + `delegateScope.tier4Proven` 完成证明，`RecoveredRef = B.Ref`、`Frame.raw = B_raw`；
     4. 若 `cand` 无同界阻塞委托（新帧外层已拆壳合并为单控件）：要求 `validTapPublicTarget(cand, action)`，核对 `oldDelegate.TapProof() == candRaw.TapProof()`（`tap`），走直接 `collectTapScope` + `bindTouch(freshView, false)` + `revalidateRelaxation(req.OrigPlan, 4)`（叠加 `tier4Proven`）+ `chooseTapPlan` + `tier4Proven`，`RecoveredRef = cand.Ref`、`Frame.raw = candRaw`。
5. **`text_rebind` A2 同步接入 N3**：
   - [act_rebind.go:179-196](../../../internal/engine/act_rebind.go#L179-L196)：支路 A1（稳定父 `resource-id` 锚点）保持不变；支路 A2 允许 `!isDynamicNumericToken` 的含数字描述/占位子文本（先阶 1 精确唯一，0 命中且 `!repeatedExact` 再试阶 3 N3 骨架唯一），仍严格排除可编辑节点自身 `Text`（输入值），且保持密码框禁用 A2、`freshTextTargetSafe`、`actRebindGeometry`、`L1`/`L2` 签名守恒、`tier4Proven` 与 `continuedTextSource` 守卫（[act.go:356-361](../../../internal/engine/act.go#L356-L361)）不变。

### 4.4 S3 `scroll_rebind` 跨容器滚动重锚判据

1. **准入条件 `canRebindScrollTarget(originalRef, reason string, scroll *scrollPlan) bool`**：
   - `originalRef != ""`（仅限 `container.ref` 请求，坐标 `scroll({x,y})` 不启用）
   - `scroll != nil && scroll.container != nil && scroll.relaxLevel <= relaxLevelL2`
   - **`reason ∈ {target_missing, lineage_changed}`**（明确排除 `scroll_scope_changed`，完整保留已匹配同容器的 `sameScrollScope` 副轴防线；亦排除 `capability_changed`、`trajectory_blocked`、`point_changed`、`target_ambiguous`）。
   - 通过准入且成功进入 `planScrollRebind` 即记 `Attempted = true`。
2. **硬安全前置与合法候选池 `pool`**（在 `fresh` 预览视图 `freshView` 上构建，`previewObs := &observationState{Projection: preview, Screen: fresh.Display}`）：
   - 核验 `STOP`、显示代次、`foregroundMatches`、`validateTapRawTopology` 与窗口列表完整无畸形（[scroll.go:1116-1128](../../../internal/engine/scroll.go#L1116-L1128)，含 `scroll.windowKnown && !fresh.WindowListKnown` 返 `503 hierarchy_unavailable`）；
   - 构建 `overlayCtx := newScrollOverlayContext(previewObs, freshView)`；
   - **无 `WindowID` 多窗硬拒绝**：若 `!scroll.container.HasWindowID && overlayCtx.multiWindow`，因多顶层窗口根顺序为 HashSet 桶序（[scroll_overlay.go:93-95](../../../internal/engine/scroll_overlay.go#L93-L95)）无法证明跨帧同窗，直接返回无目标不重锚；
   - 筛选满足全部 5 项的公共滚动节点 `cand`：
     1. 能力合法：`isScrollContainer(cand)`、`cand.Role == protocol.RoleScroll`、`!cand.Context`、`cand.Role != protocol.RoleRoot`、`hasAction(cand, protocol.ActionSwipe)`、`cand.Enabled == nil || *cand.Enabled`；
     2. 轴向兼容：`scroll.directRef` 时要求 `directAxis(freshView, cand, scroll.direction)`；`!scroll.directRef`（如 `scrollModeAncestorLift`）时要求 `scrollContainerAxisCompatible(freshView, cand, scroll.direction)`（防止嵌套扁平横条绕过方向约束）；
     3. **同窗口隔离**：若 `scroll.container.HasWindowID`，强制 `candRaw.HasWindowID && candRaw.WindowID == scroll.container.WindowID` 且 `scrollWindowAssociated(fresh, candRaw)`；
     4. **前景遮罩与抽屉保护**：`!isScrollCandidateOverlayOccluded(overlayCtx, nil, cand, scroll.direction, scroll.amount)`（[scroll_overlay.go:349](../../../internal/engine/scroll_overlay.go#L349)）；
     5. **实体遮罩硬掩码 + 同级轨迹与包围签名守恒**：调用 `scope := prepareScrollScope(preview, refFacts(freshView, cand, true), scroll.direction, scroll.amount, true)`（**`delegated=true`** 确保注入 [ref_overlap_scroll.go:102-109](../../../internal/engine/ref_overlap_scroll.go#L102-L109) 的 `admissionMasks(cand)`，防止局部实体抽屉/浮层穿透），要求 `scope != nil && !scope.covered && !scope.starts.Empty() && scope.enclosingOK(scroll)`，且经 `scope.search(scroll.relaxLevel, nil, false)` 求得合法新鲜轨迹（`travel >= scope.minimum`、终点在屏内、绝不自动升至 `L3`、绝不复用旧容器起止点）；
   - **同视口嵌套滚动壳归约**：在 `pool` 内，若存在合法祖孙对 `(A, B)` 满足 `isCoextensiveRect(A, B)`（例如 `SwipeRefreshLayout` 包裹同视口 `RecyclerView`），折叠保留内层 `B`（对照 [scroll.go:748-767](../../../internal/engine/scroll.go#L748-L767)），避免单列表换壳被双层壳误判为 2 候选。
3. **S3 三阶段优先级选型**（全部在归约后的合法候选池 `pool` 内执行）：
   - **Stage 1（同源资源/语义匹配）**：筛选满足以下任一条的 `pool` 成员——① `scroll.container` 具非空 `ResourceID` 且 `(DisplayID, Package, ResourceID)` 在双帧全树均唯一、候选拥有同 `ResourceID`；② 与 `scroll.container` 按 `actRebindIdentityTexts`（可见、非密码、排除可编辑输入值）提取的非动态文本共享至少 1 条精确串或 N3 骨架。
     - 若匹配数 `== 1` → 绑定成功；若 `≥ 2` → 中止并返回 `target_ambiguous`；若 `== 0` → 进 Stage 2。
   - **Stage 2（同视口几何替换）**：筛选与 `scroll.container.Bounds` 满足 `overlapRatio(oldClipped, candClipped) >= 0.50` 且面积比 `[0.25, 4.0]` 的 `pool` 成员。
     - 若匹配数 `== 1` → 绑定成功；若 `≥ 2` → 中止并返回 `target_ambiguous`；若 `== 0` → 进 Stage 3。
   - **Stage 3（S3 全页同窗唯一前景同轴容器兜底，不设面积下限）**：检查整个归约后合法池 `pool` 的数量：
     - 若 `len(pool) == 1` → 绑定到这唯一同窗未遮挡同轴可执行容器；
     - 若 `len(pool) != 1`（`0` 或 `≥ 2`）→ 返回无目标（**保留原 `target_missing` / `lineage_changed` 归因**，交由 Part B 将多个前景容器放进 `candidates`）。
4. **策略落账**：成功后写入 `AutoRecoveryView{Strategy: "scroll_rebind", OriginalRef: originalRef, RecoveredRef: cand.Ref, Attempts: attempt}`，日志事件 `act.auto_recovery` 记录 `strategy="scroll_rebind"`。

### 4.5 Part B：`409 target_changed` 拒绝候选重定位、排序与巨型容器过滤判据

适用于首响应成功交付新 `O`（`published != nil`）后 [act_rejection_diagnostics.go:70-76](../../../internal/engine/act_rejection_diagnostics.go#L70-L76) 的兜底路径（涵盖全部 `matched == nil` 及非 `scroll` 下 `matched != nil && len(candidates) == 0`，始终遵守 `node != exclude`）。**`scroll` 路径保持既有 `isScrollContainer` + `directAxis` + `filterScrollCandidateEntries` + 面积降序不变，绝不对 `scroll` 施加巨型容器过滤或面积升序。** 非 `scroll`（`tap` / `long_press` / `text`）按以下规约执行：

1. **修复 `readable` 死代码（缺陷 B1）**：新增有界辅助 `candidateHasReadableIdentity(view, node)`（最多遍历 64 个后代），当节点自身具备非空 `Label`/`Value`/`Hint`/`Resource` 或其可见非密码非可编辑原始子树含至少 1 条非空文本/描述时为 `true`，替换原 `!anonymousPlainNode(node)`。
2. **提取原目标画像 `originalProfile`**（仅当 `originalRef != ""`）：从 `original.Projection` 提取原节点的 `Role`、非空 `ResourceID`、自身非动态文本集、有界（≤64 节点）子树非动态精确文本集与 N3 骨架集、裁剪矩形 `region` 与面积 `oldArea`；坐标请求（`originalRef == ""`）保持 `oldArea = 0` 与 1×1 `region` 点位（[act_rejection_diagnostics.go:242](../../../internal/engine/act_rejection_diagnostics.go#L242)）。
3. **单次全页扫描与精确前景窗口判定**：
   - 扫描 `view.nodes` 中全部满足 `directBlockingCandidate(node, action)` 且 `node != exclude`（坐标请求继续排除 `point.behind`）的节点；
   - **前景窗口优先级 `inForegroundWindow`**（当 `!WindowListKnown` 时全体默认 `inForegroundWindow = true`，使非巨型候选直接进入主前景组 1；当 `WindowListKnown` 时按以下规则计算）：
     - 若 `!region.Empty()` 且存在覆盖 `region.Center()` 的可触窗口，取覆盖 `region.Center()` 的最高窗口层 `topLayer`：要求 **`nodeLayer >= topLayer` 且节点自身中心未被更高层异窗可触区域覆盖**，才置 `inForegroundWindow = true`（修复非全屏前景弹窗盖住 `region` 时底层 Activity 按钮被误标前景的问题）；
     - 仅当无窗口覆盖 `region.Center()`（或 `region.Empty()`）时，退化为“节点自身中心未被更高层异窗可触区域覆盖”。
   - **候选侧语义匹配档位 `semScore ∈ [0, 5]`**（仅 `originalRef != ""` 时非零，候选侧文本提取有界 ≤64 节点、可见非密码、排除可编辑值，且区分**候选自身文本命中优先于子树命中**）：
     - `5`：候选**自身**非动态文本精确命中原自身/子树精确文本，且同非空 `ResourceID` 或同 `Role`；
     - `4`：候选**自身**非动态文本精确命中，或（候选子树精确命中 **且** 同非空 `ResourceID`）；
     - `3`：候选子树非动态文本精确命中；
     - `2`：同非空 `ResourceID` 且同 `Role`（且非巨型容器），或候选自身/子树命中原 N3 骨架且同 `Role`；
     - `1`：同非空 `ResourceID` 或命中原 N3 骨架；
     - `0`：无语义命中；
   - **几何与关系指标**（`sameScreenGeometry` 且 `!region.Empty()`）：
     - `overlap := rectArea64(bounds.Intersect(region))`；
     - `iouPermille := overlap * 1000 / unionArea`（当 `oldArea > 0 && unionArea > 0`）；
     - `sizeMatch := oldArea > 0 && min(area, oldArea)*4 >= max(area, oldArea)`；
     - `distance := pointDistSq64(candCenterX, candCenterY, regionCenterX, regionCenterY)`（**即使 `overlap == 0` 仍始终保留**）；
     - `relation`：保持既有封闭值——`overlap > 0` 为 `"overlapping"`，否则为 `"competing"`。
4. **分层巨型容器与包裹祖先过滤（在 `maxCandidateDryRuns = 16` 截断前执行）**：
   - `isGiant`：`rectArea64(bounds) * 2 >= rectArea64(screen)`（覆盖 ≥50% 屏）；
   - `isOversizedAncestor`：`oldArea > 0 && rectArea64(bounds) >= oldArea * 4` 且为候选列表中任意一个满足 `!isGiant && (overlap > 0 || semScore > 0)` 节点的严格公开祖先（`isPublicAncestor`）；
   - 将排序后的候选分为 4 组并按序回退干跑（`buildActionCandidates(..., executableOnly=true)`）：
     1. **主前景组**：`inForegroundWindow && !isGiant && !isOversizedAncestor`；
     2. **前景大浮层兜底组**（仅当组 1 产出 0 个可执行候选时尝试）：`inForegroundWindow && (isGiant || isOversizedAncestor)`（确保当 ≥50% 屏前景 Sheet/弹窗盖住目标且内部无更小可执行子控件时，不会跳过该前景浮层去推荐底层角落按钮）；
     3. **其余非巨型组**（仅当组 1+2 合计 0 个可执行候选时尝试）：`!inForegroundWindow && !isGiant && !isOversizedAncestor`；
     4. **最终兜底组**（仅当前 3 组均 0 个可执行候选时尝试）：其余被过滤容器。
5. **确定性排序键**（`sort.SliceStable`，各组内部共享统一序）：
   1. `inForegroundWindow`（`true` 在前）
   2. `semScore` 降序（`5 > 4 > 3 > 2 > 1 > 0`）
   3. 当 `!region.Empty()`：若 `oldArea > 0` 按 `iouPermille` 降序；若 `oldArea == 0`（坐标请求）按 **`overlap > 0`（`true` 在前）**（防止坐标请求下不覆盖 `(x,y)` 的相邻小按钮反超覆盖 `(x,y)` 的目标按钮）
   4. 若 `oldArea > 0`：`sizeMatch`（`true` 在前）
   5. 若 `!region.Empty()`：`distance` 升序（全页同语义或消失控件场景下始终按距原目标中心由近到远）
   6. `readable`（`true` 在前）
   7. `area` 升序（更小更具体的按钮优先于外层卡片）
   8. `info.order` 升序（确定性破平）。

---

## 5. 算法

### 5.1 `Act` 认领后重校验与重锚主循环（覆盖 `tap` / `long_press` / `text` / `scroll`）

```text
Act 已认领唯一 O (ready -> claimed(P))，进入 phase=revalidate：
  for attempt in 1..2:
    if !actRevalidationAuthorized(work, op, obs):
      revalidateErr = stoppedActRevalidation(); break

    执行常规重验（scroll -> revalidateScrollTarget；tap/long_press/text -> revalidateActTarget；gesture -> revalidateGestureTarget）
    if revalidateErr == nil:
      break

    if attempt == 1 && revalidateErr.Code == CodeTargetChanged && fresh != nil:
      if operation.Type == "scroll" && canRebindScrollTarget(originalRef, reason, scroll):
        decision, rebindErr = rebindScrollTarget(work, op, obs, fresh, scroll, originalRef, reason)
        - rebindErr 为非 target_changed 终结错（STOP/display/foreground/hierarchy）-> 立即中断不进 Attempt 2
        - decision.Frame != nil -> 绑定成功，autoRecovery={scroll_rebind, origRef, recRef, attempts:1}，break 进入 dispatch
        - 否则（无匹配或 target_ambiguous）-> 若 decision.Attempted 则 attempted 追加 "scroll_rebind"，保留原瞬态错误进入 150ms 等待
      else if canRebindActTarget(operation.Type, originalRef, reason, tap):
        decision, rebindErr = rebindActTarget(...) // 覆盖 L1/L2、direct、bubble_ancestor、coextensive_child、text
        - rebindErr 为非 target_changed 终结错 -> 立即中断
        - decision.ProofChanged -> attempted 追加策略名，revalidateErr = capability_changed，立即中断不进 Attempt 2
        - decision.Frame != nil -> 绑定成功，autoRecovery={strategy, origRef, recRef, attempts:1}，break 进入 dispatch
        - 否则 -> 若 decision.Attempted 则 attempted 追加策略名，保留原瞬态错误进入 150ms 等待

    if attempt == 2 || !isTransientRevalidateError(revalidateErr) || !actRevalidationAuthorized(...):
      break
    attempted = appendRecoveryAttempt(attempted, "transient_retry")
    if !pauseInterruptible(work.Ctx, 150ms):
      break
    清空 fresh/tapFrame/frame/gestureFrame，进入 attempt == 2

  循环结束后（若仍授权且 attempt == 2）：
    - revalidateErr == nil -> autoRecovery = {transient_retry, origRef, origRef, attempts:2}
    - revalidateErr == target_changed -> 按同门禁对 fresh2 再尝试 1 次 rebindScrollTarget / rebindActTarget：
        * 若 decision.Attempted 则 attempted 追加策略名
        * 成功 -> autoRecovery = {strategy, origRef, recRef, attempts:2} -> 进入 dispatch
        * 失败 -> 若 rebindErr != nil 则覆写 revalidateErr（如明确歧义/遮挡/ProofChanged/STOP/hierarchy）

  若最终 revalidateErr != nil：
    1. 写 act.auto_recovery 日志（若 len(attempted) > 0）
    2. 交付末次合法 fresh 为新 ready O（deliverRejection）
    3. finishWithError 写入不含 candidates/blocking_refs 的纯净 op.Error（保 status(P)/重放隔离）
    4. 仅当首响应成功交付新 O 时，执行重构后的 attachActRejectionDiagnostics 注入 candidates / blocking_refs
```

### 5.2 异常、撤销、超时与预算耗尽行为

| 场景 | 永远返回的行为（禁止降级或猜点） |
|---|---|
| `STOP` / `work.Ctx` 取消 / 会话撤权 / 显示代次变化 | 在重锚前后、`Preview` 前后、每 64 步循环及 `pauseInterruptible` 内检查，永远立即返回 `409 control_revoked`（或 `work_deadline` 冻结），零派发、不交付新 `O`、不写 `op.AutoRecovery` |
| `foregroundMatches` 失败 | 立即返回 `409 foreground_changed`（或 `foreground_unknown`），不等待、不进入 Attempt 2、不重锚 |
| `WindowListMalformed` / `WindowListOverflow` / 原帧已知窗口而新帧未知 / 原始拓扑损坏 | 永远返回 `503 hierarchy_unavailable`，零派发、不交付新 `O` |
| `TapProof` 在唯一替代候选上变化（`kind == "tap"`） | 置 `decision.ProofChanged = true`，Attempt 1 即刻中止不重抓第 2 帧，返回 `409 target_changed(reason=capability_changed)` 并交付 `fresh1` |
| 任意锚点阶（由唯一锚点筛出 ≥2 合格候选）或 `pendingAmbiguous` 未被阶 2/阶 4 消歧或 T1 出现 ≥2 不可比卡片/卡内按钮 | 立即返回 `target_ambiguous`，Attempt 2 终结为 `409 target_changed(reason=target_ambiguous)` 并附 Part B 过滤排序后的 `candidates` |
| 候选重定位自身遇到 `ctx.Err() != nil` | 立即中止收集并返回空候选，不阻塞错误返回 |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
|---|---|
| [release/versions.json](../../../release/versions.json) & `scripts/generate-version.ps1` 生成文件 | `release_version` → `0.100.0`、`contract_version` → `73`、`android_version_code` → `106`，运行脚本同步生成 Go/Java/XML 常量（不手改 Java 业务源码） |
| [internal/protocol/responses.go](../../../internal/protocol/responses.go#L1052-L1100)、[errors.go](../../../internal/protocol/errors.go#L32-L35)、[auto_recovery_test.go](../../../internal/protocol/auto_recovery_test.go) | 新增常量 `AutoRecoveryScrollRebind = "scroll_rebind"`，纳入 `ValidAutoRecovery`（要求 `original_ref` 与 `recovered_ref` 成对非空），更新注释与协议单测 |
| [internal/engine/act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go#L1426-L1483) | `isDynamicNumericToken` 按 `unicode.IsDigit` + `unicode.IsSpace` 升级，`numericSkeleton` 按 `unicode.IsDigit` 升级；`subtreeSkeletonMatch` 按 N3 移除 0 数字硬限制（保持 `isDynamicNumericToken` 剔除与 `sameReadableMultiset` 全等） |
| [internal/engine/act_recovery.go](../../../internal/engine/act_recovery.go#L80-L137)、[act.go](../../../internal/engine/act.go#L278-L361) | `canRebindActTarget` 放开 `L2`、`bubble_ancestor`（含 `child_changed`）与 `tap`/`long_press` `coextensive_child`；新增 `canRebindScrollTarget`、`rebindScrollTarget` 并接入 `Act` Attempt 1 / Attempt 2 主循环 |
| [internal/engine/act_rebind.go](../../../internal/engine/act_rebind.go) | 实现：① 非可编辑同节点去重与 `subtreeIdentityOccs == totalOccs` 唯一性（修复 A2 并守住草稿隔离）；② 4 阶锚点阶梯与 `repeatedExact` 防绕过流转；③ 移除 2/3 Jaccard 门槛（M3）并保留自身文本不冲突、2a 反空占位与几何防线；④ `L2` 签名守恒、`bindTouch(freshView, req.OrigPlan.directRef)` 与 `scope.accept` 叠加 `tier4Proven`；⑤ `bubble_ancestor` 与 `coextensive_child`（含同界委托下钻）受控重锚；⑥ `text_rebind` A2 同步接入 N3 阶 1/阶 3 |
| `internal/engine/scroll_rebind.go`（拟新增，避免继续膨胀 [scroll.go](../../../internal/engine/scroll.go)） | 实现 `planScrollRebind`（S3 三阶段：同源语义/资源 → 同视口替换 → 全页唯一前景同轴容器），复用 `isScrollCandidateOverlayOccluded`、`scrollWindowAssociated`、`directAxis` / `scrollContainerAxisCompatible`、`prepareScrollScope(..., true)`（注入实体遮罩硬掩码）、同视口嵌套壳归约、`enclosingOK` 与 `scope.search` |
| [internal/engine/act_rejection_diagnostics.go](../../../internal/engine/act_rejection_diagnostics.go) | 修复 `readable` 死代码（`candidateHasReadableIdentity`）；提取 `originalProfile`；重构非 `scroll` `collectRectRejectionCandidates` 为单次全页扫描 + 前景窗口/自身优先语义/IoU（坐标 `overlap > 0`）/尺寸/距离排序 + 4 组分层巨型容器与包裹祖先过滤；保持 `scroll` 分支不变 |
| [internal/client/client_test.go](../../../internal/client/client_test.go) | 补 `scroll_rebind` 的客户端往返编解码与 `recovery_attempted` 校验测试 |
| [internal/mcp/result_text.go](../../../internal/mcp/result_text.go#L824-L831)、[result_manifest_test.go](../../../internal/mcp/result_manifest_test.go#L1503-L1556)、[result_parity_test.go](../../../internal/mcp/result_parity_test.go)、[result_text_v4_test.go](../../../internal/mcp/result_text_v4_test.go) | `renderAutoRecoveryV4` 放行 `protocol.AutoRecoveryScrollRebind`，补充 `result v4` 与 parity 清单夹具 |
| [scripts/mcp-probe/result.go](../../../scripts/mcp-probe/result.go#L54-L63)、[probe_test.go](../../../scripts/mcp-probe/probe_test.go) | 探针 `autoRecoveryStrategies` 新增 `autoRecoveryScrollRebind = "scroll_rebind"` 与单测覆盖 |
| `internal/engine/*_test.go` | 新增先红复现用例、全套单元/集成/反向对照测试，并按 §8.1 完整清单同步更新受新契约影响的既有边界用例 |
| `docs/*.md`（见 §6.5） | 同步行为契约、`scroll_rebind` 与新版本/契约号，提交前通过独立只读文档审计 |

### 6.2 配置与取值

全部阈值固定为引擎内部常量，**不新增请求参数或环境变量**：

- `maxTemplateCardDepth = 6`：T1 向上回溯父卡片的最大原始层数；
- `templateCardMaxScreenPercent = 50`：T1 父卡片与 Part B 巨型容器的半屏上限（与 `colocatedMaxScreenPercent = 50`、`scrollOverlayMinPercent = 50` 同口径）；
- `templateCardMaxRelXDelta = 0.25`：T1 卡内模板按钮归一化横坐标允许漂移上限；
- `oversizedAncestorAreaRatio = 4`：Part B 包裹祖先容器面积倍数上限（与 `actRebindGeometry` 面积比上限 `4.0` 一致）；
- 现有常量保持不变：`actRevalidateMaxAttempts = 2`、`actRevalidateRetryDelay = 150ms`、`maxStaticCandidates = 4`、`maxCandidateDryRuns = 16`、`maxBlockingRefs = 3`、`maxTier4EvidenceNodes = 64`。

### 6.3 日志与可观测性

- 完全复用 [internal/eventlog/log.go](../../../internal/eventlog/log.go#L182-L237) 既有白名单键（无需新增任何键）：事件 `"act.auto_recovery"` 的 `"strategy"` 值集自然扩展包含 `"scroll_rebind"`，继续只记录 `strategy`、`attempt`、`outcome`、`reason`、`ms`、`operation_id`、`observation_id`；
- 按 [AGENTS.md](../../../AGENTS.md) 第 10 条：**严禁将节点文本、骨架串、`resource-id`、卡片标签、任何 `ref` 或原始树写入 `eventlog`**；`recovered_ref` 与 `candidates` 仅走协议响应（其中 `candidates` 仅限首次交付新 `O` 的即时响应，绝不入 `op.Error` 或 `status(P)`）。

### 6.4 与既有不变式的关系

| 不变式 | 影响与保持方式 |
|---|---|
| 唯一权威（`internal/engine`） | 保持：全部重校验、重锚（含 `scroll_rebind`）与候选重定位都在 `internal/engine` 内执行 |
| STOP 不等待 | 保持：新增重锚均为纯内存线性扫描，循环每 64 步检查 `stopped()`，零额外等待或设备 RPC |
| 单向消费 `O` 与提交条件化 | 保持：Attempt 1/2 重锚均消费同一已认领 `O`；`op.AutoRecovery` 仅在 `commitActDispatch` 锁内重验授权后提交 |
| 状态锁短小 | 保持：全部树遍历、预览投影、轨迹搜索与候选干跑均在 `e.mu` 锁外完成 |
| 事实分层与防悬垂隔离 | 保持：未派发仍为 `not_executed`；`candidates`/`blocking_refs` 仅叠加在首响应副本上，不写入持久 `op.Error` |
| 日志白名单与消息边界 | 保持：不新增日志键，不泄露任何文本/ref/resource-id |

### 6.5 契约与文档影响

契约变化（`0.99.0 / contract 72 / versionCode 105` → `0.100.0 / contract 73 / versionCode 106`），实施阶段须同步更新以下全部正式文档（含版本号、契约号与行为条款）并在实现提交前通过 [AGENTS.md](../../../AGENTS.md) 第 15 条**独立只读文档审计**：

| 文档 | 须更新位置与内容 |
|---|---|
| [docs/interface.md](../../../docs/interface.md#L11) | L11、L28、L644、L660、L1137 同步 `0.100.0` / 契约 `73`；L100–119 增列 `scroll_rebind`、更新 `container_rebind`（`resource-id`/N3/M3/T1/`L2`/`bubble_ancestor`/`coextensive_child`）与 `text_rebind` A2 规则，**同步修订 L115**（明确主重验对普通 `tap`/`long_press` 自身文案严格比对，零派发重锚按 N3 骨架锚点放宽）；L532–560 更新 E3 `subtreeSkeletonMatch`、`scroll_rebind` 与 `candidates` 重定位排序/过滤说明 |
| [docs/integration.md](../../../docs/integration.md#L43) | L43、L176、L184、L494 同步契约 `73`；**L262–266** 同步 `scroll_rebind` 并修订 L264 既有“普通 `tap`/`long_press` 自身文案仍严格”措辞以对齐 N3 重锚语义 |
| [docs/mcp.md](../../../docs/mcp.md#L12) | L12 同步契约 `73`；L177、L267–270 补充 `auto_recovery` 的 `scroll_rebind` 策略枚举与示例 |
| [docs/architecture.md](../../../docs/architecture.md#L40) | L40（Mermaid 图中 `Contract 72` → `Contract 73`）与 L410 同步 `0.100.0` / 契约 `73` / versionCode `106` |
| [docs/runbook.md](../../../docs/runbook.md#L58) | L58、L60、L141 同步 `0.100.0` / 契约 `"73"` 与拒绝候选利用说明 |
| [docs/control-protocol.md](../../../docs/control-protocol.md#L5) | L5、L26、L38、L40、L63、L93、L210、L216 同步 `0.100.0` 与 `"73"` |
| [docs/release.md](../../../docs/release.md#L34) | L34–36、L42 同步 `0.100.0` / `73` / `106` 及契约 73 变更说明 |
| [docs/benchmark.md](../../../docs/benchmark.md#L5)、[docs/client.md](../../../docs/client.md#L23)、[docs/maintenance-evidence.md](../../../docs/maintenance-evidence.md#L4)、[docs/quickstart.md](../../../docs/quickstart.md#L140) | 同步 `0.100.0` 与契约 `73`（含 `maintenance-evidence.md` L4、L29） |

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. **动态列表重排与行项刷新**（如 WLAN 扫描插入、热搜/推荐流/历史记录动态刷新）：通过同子树去重 + `resource-id` 锚点 + `L2` + `bubble_ancestor` / `coextensive_child` + M3 取消 2/3 骨架门槛，大幅减少单次操作因重排、副标题变更或包装壳替换导致的 `target_missing` / `lineage_changed` / `child_changed`。
2. **含数字标签与动态编号控件**：`"Wi-Fi 6"`、`"5G"`、`"赛博朋克2077"`、`"1080P"` 以及单屏唯一 `"第#名"` / `"选项#"` 均可在重验 E3 与零派发重锚中自愈。
3. **重复模板列表按钮**（如多条帖子/评论卡片内的“关注”/“赞”/“回复”）：借助 T1 父卡片唯一锚点作用域安全重锚到同一张卡片内的对应按钮，不跨卡串台。
4. **动态滚动容器重建/换壳/移位**：受控 `scroll(container.ref)` 在原容器消失或祖先链变更时，可经 S3 `scroll_rebind` 在同窗未遮挡前提下自动重锚到重建或唯一剩余前景同轴容器。
5. **不可自动恢复场景的候选可用性**：当控件确实歧义或消失时，Part B 不再被无关巨型 `overlapping` 卡片霸屏，也不再把全页兜底退化为无关角落小图标，前 4 个 `candidates` 精准指向前景窗口内同语义、同尺寸、近距离的可执行控件。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
|---|---|
| 真正从树中消失的瞬态控件（B 站播放器自动隐藏的“暂停”、会员购倒计时已自动关闭的弹窗关闭按钮、贴吧提交后消失的“发表”面板） | 控件已不存在于新帧，任何重锚不得把操作穿透派发到背景控件；必须诚实拒绝并交付新 `O`（由 Part B 提供干净的当前前景候选） |
| 自身无唯一锚点且无唯一 `<50%` 屏父卡片的重复模板控件（例如直接挂在根或整屏滚动容器下的两个同名“购买”按钮，或同一卡片内存在两个同类按钮，或双侧无非空 `ResourceID` 且无非动态文本的纯匿名图标） | 缺乏唯一身份消歧依据，强制拒绝（`target_ambiguous` 或 `target_missing`），绝不按距离/面积猜点 |
| 控件自身非动态业务语义翻转（如“确认”变成“取消”、“关注”变成“已关注”）、能力丧失（变灰不可点）、原带文按钮退化为空白加载壳、或 `TapProof` 降级/换规则 | 属于目标意图或点击证据变化，必须拒绝（`target_missing` / `capability_changed`） |
| 被新出现的跨窗口弹窗、模态遮罩、`DrawerLayout` 实体抽屉或新增同窗包围层遮挡 | 触碰前景遮罩、`admissionMasks`、`enclosingSigs` 守恒与 `tier4Proven` 安全红线，必须拒绝（`scope_blocked` / `trajectory_blocked`） |
| 已匹配同滚动容器发生副轴偏移（`scroll_scope_changed`）或原帧无 `WindowID` 且新帧变为多窗口 | 为守护 `sameScrollScope` 副轴稳定与多窗 HashSet 隔离，`scroll_rebind` 明确不介入 |
| S3 / N3 / M3 激进放宽带来的已知固有权衡风险 | ① S3 下，若局部小横滑条完全滚出屏、且屏幕另一端恰好只剩**唯一**另一个同窗同轴未遮挡横滑条，会重锚至该横滑条；② N3 下，若全屏唯一 `"选项1"→"选项2"` 或 `"3月1日"→"3月2日"` 发生数字跳变且其余门禁均过，会跟随重锚；③ M3 下，若同页局部展开面板复用了原控件唯一标题且面积在 `[0.25, 4.0]`、水平重叠 ≥50%，可能重锚至该面板内可点容器 |
| 跨观察连续性 `ref` 复用（如 WLAN `n5510` 从“网络加速”变为“高级设置”）、空树/骨架树自愈、非无障碍树可见的 Toast/自定义勾选态 | 分别属于 `internal/observation/match.go`、`settle` 后观察策略与无障碍采集源问题，不在本提案治域内 |
| 静态 `L3`（含 `warnings`）、`bubble_colocated`、坐标 `scroll({x,y})`、坐标 `tap`/`long_press`/`text`、raw `swipe`、`key`、`double_tap`、`pinch` | 明确排除在跨节点重锚之外，维持各自既有重验语义 |

### 7.3 成本

- **首帧直接命中路径**：零额外耗时、零额外设备读取、零额外日志（不进入任何重锚或拒绝候选逻辑）；
- **触发零派发重锚路径（Attempt 1 命中）**：纯内存遍历（典型树 <200 节点，CPU <1–2ms），反而**省去 `150ms` 瞬态等待与第 2 次设备 `ProbeDisplay` + `Capture`**；
- **T1 / S3 扫描成本**：全部受现有 capture 节点规模与 `64` 步 `stopped()` 检查线性约束，无 $O(N^2)$ 跨帧全对扫描；
- **Part B 候选重定位成本**：仅在最终拒绝且交付新 `O` 后在锁外执行 1 次线性扫描 + 排序 + 至多 `maxCandidateDryRuns = 16` 次干跑，耗时 <2ms，无额外 I/O。

---

## 8. 验证计划

按 [AGENTS.md](../../../AGENTS.md) 第 24 条，全部全量 Go 测试（`scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`）、发布构建、实机部署与验证均由**主代理亲自执行与判定**。

### 8.1 单元测试（含先红复现、反向对照与受影响旧用例完整同步清单）

#### 新增 / 强化用例（2 处缺陷先红后绿；每项核心能力配反向对照）

| 用例族 | 验证点与先红/反向对照 |
|---|---|
| `TestActRebindIntraSubtreeDuplicateAndResourceAnchors`（先红 + 反向对照） | ① 先红复现缺陷 A2：单节点 `Text == Description` 与容器 `Desc` + 子 `TextView.Text` 同串修复前报 `target_ambiguous`、修复后成功重锚；② 守护 `text_rebind` A2 可编辑节点 `Text == Description`（`1 != 2`）继续拒绝；③ 双帧唯一 `ResourceID` 无字图标按钮成功重锚，且原带文按钮变成同 ID 空壳时被 2a 反空守卫拒绝；④ 组合 `(Package, ResourceID, Role, Text)` 在标题同文场景下唯一重锚；⑤ 重复混淆 ID（如 `obfuscated`）绝不误绑 |
| `TestActRebindN3DigitsAndM3SkeletonRelaxation`（含反向对照） | ① 含数字精确串（`"Wi-Fi 6"`、`"赛博朋克2077"`、`"Search archive ２"`）在 `container_rebind` 与 `text_rebind` A2 均成功；② 全树唯一 N3 骨架（`"第3名"→"第4名"`、`"选项1"→"选项2"`）成功重锚，全屏存在 2 个 `"选项#"` 时拒绝，且双 `"购买"` 按钮带 `"3赞"` 子标签时因 `repeatedExact` 跳过阶 3 仍报 `target_ambiguous`；③ 纯数字 `"\t17"` / `"10"→"11"` 仍拒绝；④ M3 副标题大变动（`inter=1, union=3`）成功重锚，自身业务词翻转 `"确认"→"取消"` 仍拒绝；⑤ `subtreeSkeletonMatch` 接受含数字唯一骨架且保持 `matchKeyboardShiftedSubmitNode` 严格不变 |
| `TestActRebindT1ParentCardTemplateButton`（含反向对照） | ① 列表 3 张卡片各有 `"赞"` / `"关注"` 或同混淆 `ResourceID` 图标按钮，移位重建后通过唯一父卡片（`<50%` 屏）准确重锚到原卡片内的对应按钮，绝不跨卡串台；② 原卡片消失、单卡内 2 个同类按钮、卡内横坐标偏移 >0.25、单边缺 `ResourceID`、或无字无 `ResourceID` 匿名按钮均拒绝；③ 直接挂在根下的重复按钮无父卡片仍报 `target_ambiguous` |
| `TestActRebindL2BubbleAndCoextensive`（含反向对照） | ① 静态 `L2` 在 `enclosingSigs` 覆盖守恒时成功重锚（验证 `scope.accept` 叠加 `tier4Proven` 不因被动点早停误拒），新增未知包围层时拒绝为 `scope_blocked`，静态 `L3` 仍禁止重锚；② `bubble_ancestor` 在 `child_changed`/`target_missing` 时经子锚点重锚到新最近交互祖先（含 `isAncestor`、`TapProof`、`tier4Proven`、返回子 `RecoveredRef` 且执行祖先点击），无合法祖先时保留原错不改判 `scope_blocked`；③ `coextensive_child` 覆盖新帧“外层同界壳含字+内层无字执行者”、“双层同文”、“外层异动作”与“拆壳单节点”四种形态，且不破坏普通直接点击嵌套歧义测试；④ `text` 委托与 `bubble_colocated` 仍禁止重锚 |
| `TestActScrollRebindS3`（含反向对照） | ① Stage 1 唯一资源/共享非动态文本换壳成功并返回 `auto_recovery.strategy="scroll_rebind"`、`attempts=1`；② Stage 2 同视口替换成功且自动折叠同视口嵌套滚动壳（`SwipeRefreshLayout`+`RecyclerView`）；③ Stage 3 全页唯一前景同轴容器（含小横滑条）兜底成功；④ 双清晰同轴容器保留原 `target_missing` 并交付候选不猜测；⑤ 跨窗口、无 `WindowID` 多窗、被实体抽屉/遮罩局部或整体覆盖（验证 `delegated=true` 注入 `admissionMasks`）、新增 L2 包围层、静态 L3、轴向冲突（含 `!directRef` 嵌套扁平横条）、`scroll_scope_changed` 与 STOP 全部拦截零派发；⑥ 坐标 `scroll({x,y})` 不进入 `scroll_rebind` |
| `TestActRejectionCandidateRelocationAndFiltering`（先红 + 反向对照） | ① 先红复现缺陷 B1：匿名无字可点容器修复前与具名按钮同享 `readable=true`、修复后具名按钮稳居其前；② `target_ambiguous`（贴吧“赞”）与 `target_missing`（WLAN/B 站）不再返回 ≥50% 屏巨型容器或面积 ≥4 倍的包裹祖先卡片；③ 候选自身文本命中排在 2–3× 包裹卡片子树命中之前；④ 非全屏前景弹窗盖住 `region` 时弹窗外底层按钮不误获 `inForegroundWindow=true`，且无小按钮的前景大浮层在组 2 正确兜底返回；⑤ 坐标请求覆盖 `(x,y)` 的宽按钮排在不覆盖的近邻小按钮之前；⑥ 平移出旧 `region` 且旧 `region` 有无关大框时全页同语义按钮排入首位，控件彻底消失时全页兜底仍按距原中心由近到远排序；⑦ `scroll` 拒绝路径不受 `isGiant`/面积升序影响；⑧ `status(P)` 与重复 `P` 永不泄漏 `candidates` |
| 协议 / 客户端 / MCP / 探针回归 | `internal/protocol/auto_recovery_test.go`、`internal/client/client_test.go`、`internal/mcp/{result_manifest_test,result_parity_test,result_text_v4_test}.go`、`scripts/mcp-probe/probe_test.go` 全面覆盖 `"scroll_rebind"` 合法编解码、ref 成对必填与非法形态拒绝 |

#### 受新契约影响须显式同步的既有单测完整清单

1. [internal/engine/act_rebind_test.go:24,26](../../../internal/engine/act_rebind_test.go#L24)：`"bubble ancestor"` 与 `"delegate"` 改为允许尝试，保留 `"colocated"` 与 `"text delegate"` 拒绝；
2. [internal/engine/act_rebind_test.go:301](../../../internal/engine/act_rebind_test.go#L301)：`"contains a digit"`（`"Search archive ２"`）更新为 N3 成功用例，并补 `"only numeric description"` 负例；
3. [internal/engine/act_rebind_test.go:330-364,389-393](../../../internal/engine/act_rebind_test.go#L330-L364)：`"unique editable value alone"`、`"repeated editable value alone"` 与 `"only numeric and whitespace"` 复用 `actRebindTestCards()` 时同步清空 `Nodes[2].Text`（原 `"3赞"/"4赞"`），继续纯粹验证可编辑草稿值隔离与纯数字拒绝；
4. [internal/engine/act_rebind_test.go:427](../../../internal/engine/act_rebind_test.go#L427)：`"overlap below two thirds"` 更新为 M3 成功用例，保留 `"unrelated own label"` 负例；
5. [internal/engine/ref_overlap_test.go:332-334](../../../internal/engine/ref_overlap_test.go#L332-L334)：`TestTapOverlapIdentity` 更新为断言静态 `L2` 允许重锚（守 `enclosingSigs`）、静态 `L3` 仍禁止重锚；
6. [internal/engine/act_text_revalidation_relaxation_test.go:174-199](../../../internal/engine/act_text_revalidation_relaxation_test.go#L174-L199)：`TestActTapAndLongPressKeepStrictOwnTextComparison` 中 `"Refresh (2)"→"Refresh (3)"`（带唯一 `ResourceID="refresh"`）在主重验保持严格的同时会被 N3 / 唯一 `ResourceID` 重锚恢复；同步拆分为验证主重验严格性（如业务词变化 `"Refresh"→"Cancel"` 仍拒）与验证 N3 数字计数更新经 `container_rebind` 恢复；
7. [internal/engine/act_target_proof_test.go:365](../../../internal/engine/act_target_proof_test.go#L365)：`TestTier4RejectsMovedTargetBeyondCoverage` 原借 `"Continue 5"` 含数字绕过 `container_rebind`，改为移出 50% 水平重叠（或纯数字标签）以继续隔离验证 Tier 4 的 80% 覆盖门禁（注：[act_target_proof_test.go:278](../../../internal/engine/act_target_proof_test.go#L278) 因 T1 无字分支要求非空 `ResourceID` 而自然保持通过，无需修改）；
8. [internal/engine/act_revalidation_proposal_tier_test.go:137](../../../internal/engine/act_revalidation_proposal_tier_test.go#L137)：`"no_digit_free_anchor"` 随 N3 翻转为 `true`，保留 `"numeric_replacement"` / `"business_word_change"` / `"different_list_card"` 为 `false`；
9. [internal/engine/act_proposal_point_reasons_test.go:448](../../../internal/engine/act_proposal_point_reasons_test.go#L448)：`child_changed` 放开 `bubble_ancestor` 重锚后，断言 `recovery_attempted` 为 `["container_rebind", "transient_retry"]`；
10. [internal/engine/act_recovery_integration_test.go:441-498,632-656](../../../internal/engine/act_recovery_integration_test.go#L441-L498)：`TestActRecoveryRejectedScrollFiltersCoveredCandidates`（仅 `mode="missing"` 子用例；`mode="matched"` 因 `scroll_scope_changed` 不进 `scroll_rebind` 而原样保持通过）与 `"missing scroll has page candidate outside the old bounds"` 改为 2 个清晰容器以继续验证拒绝候选的遮罩过滤与 `page_scroll` 交付，并同步 L651 的 `recovery_attempted` 为 `["scroll_rebind", "transient_retry"]`。

### 8.2 实机/系统级（按 [AGENTS.md](../../../AGENTS.md) 第 19 条默认发布交付范围）

由主代理亲自执行（无真机或设备离线时如实记录未执行并停步回报）：

1. **全量离线构建与回归**：
   - `scripts/generate-version.ps1 -Check`；
   - `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`；
   - `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` 全量通过；
   - 独立只读文档审计 subagent 对所有变更 `docs/` 给出 CLEAN 结论；
   - 提交实现代码后，在干净工作树执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 与 `scripts/build-host-tools.ps1`、`scripts/build-host-tools.ps1 -VerifyOnly`。
2. **手机单 APK 覆盖安装**：经核验清单后，对已连接测试机（核对设备与转发归属，按 [AGENTS.md](../../../AGENTS.md) 第 26 条读取对应用户级环境变量令牌，不回显不入库）同签名覆盖安装 `build/release/` 控制 APK（含手机 HTTP MCP，保留 App 私有数据），打开控制 App 验证 `/health` 返回 `0.100.0` / `contract_version="73"`。
3. **变更所涉最小实机闭环**：
   - 在动态刷新页面（如设置 WLAN 列表或含动态列表的应用）验证点击/滚动重校验闭环，实测目标正常执行或 `auto_recovery` 生效；
   - 构造至少 1 次真实 `409 target_changed`（如浮层消失或页面变化），实测返回新 `O` 与 `error.details.candidates` 无巨型半屏/全屏无关卡片占位，且 `status(P)` 不含 `candidates`；
   - 验收指标：所有正常操作 `outcome=executed`，所有真实消失场景 `outcome=not_executed` 零误点，拒绝候选全部 `executable=true` 且指向合理前景控件。
4. **Windows 主机探针替换与独立验证**：用同一源码提交构建替换 `build/mcp-probe.exe`，核验主机清单后经 `adb forward` 转发手机服务端口与手机 HTTP MCP 端口，使用临时仓库外配置（用后删除）独立运行新 `build/mcp-probe.exe` 校验手机 HTTP MCP 与契约 73 全部通过。
5. **责任边界**：依赖 Agent（如外部客户端配置与 MCP 重连）由用户处理，不计入本次发布验收前提；验证记录严格区分磁盘替换、独立进程验证与依赖方切换。

### 8.3 记录

实现并验收后写入 `maintenance/verification/act-dynamic-revalidation-rebind-and-candidates.md`，注明实现提交 hash、构建与环境、实际命令、单测/交叉编译/清单核验/实机闭环/独立探针真实结果与未覆盖项。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
|---|---|
| 总体路线与放宽档位 | **R2+（S3 + N3 + M3 + T1）**（用户讨论明确拍板） |
| `scroll_rebind` 策略名与适用入口 | 新增封闭策略 `"scroll_rebind"`，仅限 `scroll(container.ref)` 且 `reason ∈ {target_missing, lineage_changed}`（完整保留 `sameScrollScope` 副轴防线），坐标 `scroll({x,y})` 不启用 |
| `L2`、`bubble_ancestor`、`coextensive_child` 重锚 | 全部纳入；`L3`、`bubble_colocated`、`text` 委托保持排除 |
| T1 无文本控件与单边 ID 守卫 | 任一侧有非空 `ResourceID` 须双侧相等；无非动态文本的 T1 按钮须双侧同非空 `ResourceID` 与同 `ClassName` |
| Part B 巨型容器过滤口径 | 分前景/非前景 4 组回退过滤 ≥50% 屏容器与 ≥4 倍包裹祖先壳（不丢唯一前景大浮层、不影响 `scroll` 路径）；不改 `candidates` 字段结构 |
| `observation/match.go` 跨行复用 | 不并入本次，保持聚焦 `internal/engine` |
| 单一版本源递增 | `0.99.0 / 72 / 105` → `0.100.0 / 73 / 106` |

### 9.2 未决

无悬空未决项。全部范围、档位、契约策略与交付边界已关闭，待本提案经只读 subagent 复检收敛并获用户最终确认后进入实施。

---

## 10. 实施顺序

1. **缺陷先红用例**：先在 `internal/engine` 编写缺陷 A2（同节点 `Text == Description` / 同子树重复计次）与缺陷 B1（`readable` 死代码）复现测试并运行确认**先红**。
2. **版本与协议基础**：更新 [release/versions.json](../../../release/versions.json) 并运行 `scripts/generate-version.ps1`；扩展 `protocol.AutoRecoveryScrollRebind`、`ValidAutoRecovery` 及协议单测。
3. **引擎核心实现**：
   - 3a. 升级 [act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go) Unicode 数字/空白归一化与 N3 `subtreeSkeletonMatch`；
   - 3b. 重构 [act_rebind.go](../../../internal/engine/act_rebind.go)（同子树去重、4 阶锚点与 `repeatedExact` 防绕过、N3、M3、T1、`L2` + `scope.accept` 叠加 `tier4Proven`、`bubble_ancestor`、`coextensive_child`、`text_rebind` A2）与 [act_recovery.go](../../../internal/engine/act_recovery.go)；
   - 3c. 新增 `internal/engine/scroll_rebind.go`（S3，含 `delegated=true` 实体遮罩硬掩码与同视口嵌套壳归约）并接入 [act.go](../../../internal/engine/act.go) 主循环；
   - 3d. 重构 [act_rejection_diagnostics.go](../../../internal/engine/act_rejection_diagnostics.go)（修复 `readable` 死代码、前景窗口/自身优先语义/IoU/距离排序与 4 组分层巨型容器过滤）。
4. **客户端、MCP 与主机探针适配**（与步骤 3d 可并行）：同步 `internal/client`、`internal/mcp` 与 `scripts/mcp-probe` 的 `"scroll_rebind"` 支持及清单/语义测试。
5. **单元测试与反向对照**：验证步骤 1 缺陷用例由红转绿，补齐 §8.1 全部新增/反向对照用例并同步 10 处受影响既有单测。
6. **文档同步与独立只读审计**：按 §6.5 更新全部受影响 `docs/`，提交前交独立只读审计 subagent 取得 CLEAN 结论。
7. **集中全量验证与实现提交**（主代理亲测）：运行 `scripts/generate-version.ps1 -Check`、arm64 交叉编译、`scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`；全部通过后提交实现代码（提案仍保持 `提案，未实现`）。
8. **发布交付与实机验收**（主代理亲测）：在实现提交的干净工作树执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1`、`scripts/build-host-tools.ps1`（及 `-VerifyOnly`）→ 手机单 APK 覆盖安装 → 最小实机闭环 → 替换 Windows `build/mcp-probe.exe` 并经双端口转发独立探针验证。
9. **归档提交**：移动本提案至 `maintenance/proposals/implemented/`、重写相对链接并做断链检查、补齐 §11 实现结果、写入 `maintenance/verification/act-dynamic-revalidation-rebind-and-candidates.md` 并视需更新 `maintenance/status.md`，单独提交归档。

---

## 11. 实现结果

实现提交 `68fc012d5a7d356661e92c2688731030a18537cf`。发布源码版本 `0.100.0 / 73 / 106`，实现提交上的发布清单与主机工具清单均指向该提交。覆盖安装与只读实机核验、测试与审查记录见[验证记录](../../verification/act-dynamic-revalidation-rebind-and-candidates.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 版本源升级与 `scroll_rebind` 第四策略（契约 72→73） | [release/versions.json](../../../release/versions.json)（`0.100.0`/`73`/`106`）及生成文件（[version_generated.go](../../../internal/protocol/version_generated.go)、`GeneratedVersion.java`、`strings_version.xml`、`AndroidManifest.xml`）；[responses.go](../../../internal/protocol/responses.go) 的 `AutoRecoveryScrollRebind` 与 `ValidAutoRecovery`；[result_text.go](../../../internal/mcp/result_text.go) 的 `renderAutoRecoveryV4`；[result.go](../../../scripts/mcp-probe/result.go)；`client`/`mcp`/`mcp-probe` 对应单测与 fixture（`act_auto_recovery_scroll_rebind`） |
| A2 同子树去重、子树/全树计次与 `repeatedExact` | [act_rebind.go](../../../internal/engine/act_rebind.go) 的 `actRebindNodeTexts`（非可编辑 `Text==Description` 去重、可编辑值仅 `includeEditorValues=true` 计入全树）、`actRebindCensus`（`subtreeCounts`/`totalExactCounts`/`topIdentityNode`）、`actRebindRepeatedExact` |
| 4 阶锚点阶梯、`pendingAmbiguous` 与 2a/2b | [act_rebind.go](../../../internal/engine/act_rebind.go) 的 `newActRebindLadder`、`actRebindLadder.run`、`pickStage`、`reduceCoext`、`comboCounts`（2b 的 `t` 限定 `oldSubExact`）与 2a 反空白守卫 `actRebindSubtreeHasReadable` |
| N3 数字 token、骨架折叠与 E3 放宽 | [act_revalidation_policy.go](../../../internal/engine/act_revalidation_policy.go) 的 `isDynamicNumericToken`、`numericSkeleton`、`subtreeSkeletonMatch`；[act_rebind.go](../../../internal/engine/act_rebind.go) 的 `skelAnchors` 与 `actRebindTextTarget` 阶 3 |
| M3 移除 2/3 骨架门槛并保留自身文本/几何/TapProof 门禁 | [act_rebind.go](../../../internal/engine/act_rebind.go) 的 `actRebindLadder.buildPool`、`sharesReadableOrSkeleton`、`actRebindGeometry`、`actRebindNonFullScreen`；`tap` 不符置 `ProofChanged` 返 `capability_changed` |
| T1 父卡片作用域模板按钮重锚 | [act_rebind.go](../../../internal/engine/act_rebind.go) 的 `findTemplateCardOrig`、`runTemplateButton`、`templateControlMatches`、`relXWithin`、`templateTargetGate` 与常量 `maxTemplateCardDepth`/`templateCardMaxScreenPercent`/`templateCardMaxRelXDelta` |
| 静态 `L2` 准入与 `scope.accept` 叠 `tier4Proven` | [act_recovery.go](../../../internal/engine/act_recovery.go) 的 `canRebindActTarget`（`relaxLevel <= L2`）；[act_rebind.go](../../../internal/engine/act_rebind.go) 的 `proveActRebindDirect`、`withActRebindTier4Accept`、`bindTouch(freshView, req.OrigPlan.directRef)` 与 `revalidateRelaxation` |
| `bubble_ancestor` 与 `coextensive_child` 受控重锚 | [act_recovery.go](../../../internal/engine/act_recovery.go) 的 `canRebindActTarget`；[act_rebind.go](../../../internal/engine/act_rebind.go) 的 `actRebindAdmission`、`proveBubbleRebind`、`proveCoextensiveRebind`（委托下钻与拆壳两路） |
| `text_rebind` A2 接入 N3 并保留草稿/密码隔离 | [act_rebind.go](../../../internal/engine/act_rebind.go) 的 `actRebindTextTarget`（A1 不变，A2 阶 1 精确 → `!repeatedExact` 时阶 3 骨架） |
| S3 `scroll_rebind` 与 `Act` 主循环接入 | 新增 [scroll_rebind.go](../../../internal/engine/scroll_rebind.go)（`canRebindScrollTarget`、`rebindScrollTarget`、`planScrollRebind`、`validateScrollRebindWindows`）；[ref_overlap_scroll.go](../../../internal/engine/ref_overlap_scroll.go) 的 `prepareScrollScopeWithOverlay`；[act.go](../../../internal/engine/act.go) Attempt 1 与 Attempt 2 后循环分支与 `auto_recovery` 锁内提交 |
| Part B 非 `scroll` 拒绝候选语义重定位与 4 组过滤 | [act_rejection_diagnostics.go](../../../internal/engine/act_rejection_diagnostics.go) 的 `candidateHasReadableIdentity`、`buildActRejectionOriginalProfile`、`rectCandidateSemanticScore`、`newRectForegroundClassifier`/`inForeground`、`collectRectRejectionGroups`、`buildRectRejectionCandidates`；`scroll` 拆分为 `collectScrollRectRejectionCandidates`/`buildScrollRectRejectionCandidates` 保持原逻辑 |
| 新增测试族与 §8.1 既有测试同步 | 新增 [act_rebind_dynamic_test.go](../../../internal/engine/act_rebind_dynamic_test.go)、[scroll_rebind_test.go](../../../internal/engine/scroll_rebind_test.go)、[act_rejection_dynamic_test.go](../../../internal/engine/act_rejection_dynamic_test.go)；同步 `act_rebind_test.go`、`ref_overlap_test.go`、`act_revalidation_proposal_tier_test.go`、`act_proposal_point_reasons_test.go`、`act_target_proof_test.go`、`act_text_revalidation_relaxation_test.go`、`act_recovery_integration_test.go`、`action_contract_test.go` 等 |
| 正式文档同步 | `docs/` 下 `architecture.md`、`benchmark.md`、`client.md`、`control-protocol.md`、`integration.md`、`interface.md`、`maintenance-evidence.md`、`mcp.md`、`quickstart.md`、`release.md`、`runbook.md` 共 11 份 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `act_rebind_test.go:374` 夹具同步（提案 §8.1(3) 漏列） | `fresh editor value cannot carry a static container anchor` 复用 `actRebindTestCards()`，旧侧残留 `"3赞"→"4赞"` 的唯一 N3 骨架 `"#赞"` 会在阶 3 合法重锚而掩盖被测的草稿隔离断言；与 §8.1(3) 同理由在该用例 mutate 中一并清空 `old.Nodes[2].Text, fresh.Nodes[2].Text`。仅隔离测试夹具，不改判据与契约 |
| `TestTier4RejectsMovedTargetBeyondCoverage` 写法选择 | 采用 §8.1(7) 明确允许的替代写法：标签改纯数字 `"5"`、保留原几何 `{460,400,1060,600}`。主重验仍为 `lineage_changed`，且重锚无身份锚点拒绝；若采用右移按钮写法会改变主重验归因为 `target_missing` |
| `TestActBubbleFreshFrameRequiresChildAndAncestor/nearest_ancestor_changed`（提案 §8.1 漏列） | 提案 §4.3(3) 与 §8.1 第②条明确 `bubble_ancestor` 经子锚点定位后重锚到**新最近交互祖先** `nearestInteractiveAncestor(freshView, C_fresh)` 并执行祖先点击。该用例新帧插入同 `TapProof`、面积比 0.70 的新交互父容器 `wrapper` 包裹原子 `"post"`，子身份/`TapProof` 不变，按新语义 `container_rebind` 重锚成功并派发 1 次；旧期望 `target_changed/not_executed` 与 §4.3(3) 冲突，已同步为 `executed` + `auto_recovery{strategy=container_rebind, 双 ref 非空, attempts>=1}` 且恰好 1 次派发。同测试其余 9 个反向子用例保持 `target_changed/not_executed` 与零派发不变 |
| 非 `scroll` 兜底扫描次数 | 按 §4.5(3) 采用单次全页扫描 + 4 组内回退，未保留非 `scroll` 第二次空 `region` 调用；`scroll` 路径两次调用与面积降序完整保留 |
| `TestBothModeAutoRecoveryComparison` shape 补全 | [probe_test.go](../../../scripts/mcp-probe/probe_test.go) 原 `shapes` 漏列 `autoRecoveryContainerRebind`，本次补入并同步注释，使两模式 `auto_recovery` 对比覆盖全部策略形状 |
| 实现审查后两处边界精化（§4.2 极小卡片归约与 §4.3(1) `Attempted`） | ① `hasAttemptableAnchor` 取 `len(oldIdentityNonDyn)>0 \|\| oldHasRes`：`templateControlMatches` 对“无非动态身份文本且无 `ResourceID`”的目标恒为 false，即使存在合法锚点父卡片也永不可能命中 T1，故不置 `Attempted=true`，避免虚报 `container_rebind` 到 `recovery_attempted`。② 极小卡片归约前过滤为含 `templateTargetGate` 严格公开后代的容器节点：保留消除外围透明包装壳伪歧义的原意，防止面积比落在 `[0.25,4]` 内且承载卡片锚点的内部大标题节点被选作卡片根而漏掉兄弟按钮。另按审查采纳项补 64 步 `stopped()` 检查、census `subtreeCounts` 缓存复用、`prepareScrollScopeWithOverlay` 复用 `overlayCtx`、Part B `oversized` 祖先集合标记（语义不变，满足 §6.4/§7.3 成本与 STOP 约束） |
| 子代理模型与实现审查流程调整 | 用户先后指定子代理仅用 `deepseek-zenmux`（实现审查由 `deepseek-qoder` 改为 `deepseek-zenmux`、文档任务亦交给 `deepseek-zenmux`，全程子代理实际均使用 `deepseek-zenmux`）。独立只读实现审查返回 `IMPLEMENTATION_REVIEW_ISSUES`（0 阻断、1 重要、4 次要、3 建议），主代理核实后 8 条全部采纳修正并补定向回归测试。按用户明确指示（“不用向子代理说明了，也不用复审了”）未向审查者逐条回执、未做实现复审；按第 22 条在本表、实现提交 `68fc012` 提交说明与验证记录三处完整留痕 |
| 正式文档审计门禁（AGENTS.md 第 15 条） | **未执行**：11 份 `docs/` 已完成现行契约同步与作者自查，独立只读文档审计 subagent 按用户明确指示“文档审核环节略过。”豁免未跑，已在实现提交说明与本表/验证记录注明 |
| 最小实机闭环与线上独立探针会话（AGENTS.md 第 19 条第 2 项及探针线上运行） | **未执行**：按用户明确指示“后续的实机闭环也略过。”，依第 19 条“用户可明确调整当次交付范围”仅保留非场景化交付核验——发布清单与主机清单核验、Redmi 单 APK 同签名覆盖安装（保留 `firstInstallTime` 与私有数据，已装 APK SHA-256 与清单一致）、`/health` 返回 `0.100.0`/`73`、只读 `status` 在契约 `73` 返回 200 且契约 `72` 返回 `409 contract_mismatch`、MCP 转发端口 TCP 可达，以及 Windows `build/mcp-probe.exe` 磁盘替换与 `host-tools-manifest.json` 核验。未构造动态页面点击/滚动恢复场景、未构造线上 `409` 候选场景、未运行线上探针 `smoke` 会话；动态重锚与候选行为结论来自单测与定向测试，不写成实机已验证 |
| 外部 Agent MCP 配置与重连切换（AGENTS.md 第 19 条） | **未执行**（按规则 19 默认归用户处理）：依赖方宿主的 MCP 配置更新与重连由用户自行处理，不计入本次交付前提 |
| 修正后引擎全量脚本复测（AGENTS.md 第 24 条收敛后集中执行） | **部分执行**：主代理集中执行一次两份全量脚本——`scripts/test-nonengine.ps1` 通过（20 个非引擎包全部 ok）；`scripts/test-engine.ps1` 首次运行 16 组共 1,222 个顶层用例中 15 组通过，仅 G1b 的 `TestActBubbleFreshFrameRequiresChildAndAncestor/nearest_ancestor_changed` 因上述提案漏列的旧期望失败。同步该用例后按用户明确指示“后续就只做定向修复测试了，不要做全套。”未再重跑全量脚本；定向 bubble 测试族 16 个顶层用例全部通过（23.018s）。因此最终代码的全量引擎脚本整体通过未做复测，不写成全量通过结论 |
| 推送 `master`、打 `v0.100.0` 标签与发布 GitHub Release | **未执行**：按用户明确指示“推送 master 与轻量标签 v0.100.0，按 v0.99.0 样式发布 GitHub Release也不用做了。”，实现提交与归档提交均只保留在本地 `master`，未 push、未建标签、未创建 Release |
| 真模型 `eval` A/B 对照 | **未执行**：按既定范围只执行 `eval` 离线测试（85 项通过），真模型 A/B 不属于本次交付范围 |

---

## 附：本提案不改变的事项

- 不新增或修改任何 `/api/*` 请求字段、响应字段名、`error.details` 白名单键、`error.details.reason` 9 值闭集或 `candidates` 6/7 字段结构（`candidates` 仍不含 `label`/`value`/`text`）；
- 不新增或修改任何 MCP 工具名称、入参 schema、`readOnlyHint` 或 `scripts/toolcatalog` 目录指纹；
- 不改变 `internal/eventlog/log.go` 白名单键集合，不记录任何文本/骨架/`resource-id`/`ref`；
- 不改变 `internal/observation/match.go` 的跨观察 `ref` 连续性算法与 `settle` 采样策略；
- 不改变 `sameScrollScope` 对已匹配同滚动容器的副轴防线；
- 不改变 `text` 派发后阶段（`focus` / `write` / `verify` / `submit` 及 `matchKeyboardShiftedSubmitNode` 的 `actMatchTapLikeExact`）；
- 不改变静态准入规划（`phase=admission`）、raw `swipe`、`key`、坐标手势（`double_tap` / `pinch`）与坐标 `tap`/`long_press`/`text`/`scroll` 的重验语义；
- 不修改固定制品 `third_party/uiautomator/u2.jar`，不手改 Android Java 控制 App 业务源码；
- 不改变 `O` 单向消费、`P` 单次派发、`STOP` 零等待撤权、`TapProof` 唯一匹配后核验与 `status(P)` 隔离规则。
