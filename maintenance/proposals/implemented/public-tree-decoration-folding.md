# 提案：在公开树折叠循环数字与重复短文本，省略混淆资源名

状态：已实现（实现提交 `e1b3701cb9e708a23d6b979da6bfb10438b2b46d`，2026-12-27）。
[实现与验证记录](../../verification/public-tree-decoration-folding.md)。
基线提交：`1834271dfe43c5824da99bb6860693732df424a8`（分支 `master`，`2026-12-27`）。
适用范围：所有 App 的完整公开树、compact、full/delta、inspect、wait_for、snap、act 静态/重验规划及动作后观察。
影响范围：`internal/observation`（build、match、history、tree、read、card_text、query、新增 decoration 及测试）、`internal/engine`（engine、capture、inspect、wait_for、snap_region、tap_scope、act_layer_ref_paths、act_revalidation_policy、point、scroll、scroll_overlay、settle_gesture、control_activity 及测试）、`cmd/device-service/main.go`、`internal/mcp` 回归、`release/versions.json` 及生成版本常量、`android-control/test-target`、`docs/`。
契约（`/api/*` 字段与 `contract_version`）：`/api/*` 请求与响应字段、严格 JSON 接入、错误码集、工具目录指纹及 `/v1/control/sync` 契约均不变，`contract_version` 沿用 `73`。推进发行版本号：`release_version` 由 `0.100.0` 升至 `0.101.0`，`android_version_code` 由 `106` 升至 `107`（仅改 `release/versions.json` 并由脚本生成常量）。行为面改变公开节点粒度、查询基数、`resource` 省略条件及摘要节点的 `snap(strict=true)` 拒绝分支。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/observation/build.go`、`match.go`、`history.go`、`read.go`、`query.go`、`internal/engine/tap_scope.go`、`snap_region.go`、`scroll.go`、`point.go` 与 `release/versions.json`）。

---

## 0. 摘要

在投影后、保号前按原始直接子序识别连续装饰段（循环数字与重复短文本），每段生成一个无动作 `text` 摘要节点，完整公开树与 compact 共用同一摘要。
水印保留一份可查询原文，数字保留固定范围文字，均附计数；在公开层省略明确的 `obfuscated` 资源占位符，保留原始资源证据与动作复验规则。
摘要以独立来源索引贯通 `observation` 与 `engine` 的 compact、查询、历史恢复、截图与动作规划边界；本次推进发行号至 `0.101.0`（`versionCode 107`，契约沿用 `73`），实机行为验证仅在探针测试 App 内完成。

## 1. 问题

### 1.1 现象与代价

用户报告金币滚轮逐位输出、小红书同文水印重复 52 次，以及无信息量的混淆资源名（`obfuscated`）。重复成员各占编号与正文，编号变化还会扩大差分甚至触发 full 回退。52 为用户报告样例，尚无本基线的实测 token 或回退率。

### 1.2 证据链

- `internal/observation/build.go:146–188` 依次执行 `PrepareTap`、`project`、`matchRefs`、逐项建树与 `populateScrollAxes`。仅改输出排版无法消除成员分号。`build.go:524–527` 与 `559–564`（`needsResourceHint`）将无标签可点击节点的原始 `ResourceID` 写入公开 `node.Resource`。
- `internal/observation/match.go:99–102`、`957–968`、`1259`、`1977` 和 `2537–2543` 使用原始资源参与身份匹配。同父同桶重复会影响唯一性，剩余两侧各一项时即使标签变化也可能走资源回退。`internal/observation/history.go:10–26`、`81–85` 的历史键也含 `matchKey`；`history.go:119–126` 遇到既不在 `Source` 又不在 `ContextSource` 的非根节点会中止历史帧遍历。不能仅据此认定某次 full 由该 ID 导致。
- `match.go:167–170`、`993–994`、`1027–1032` 另有公开资源键及组合桶；公开过滤须同步 `publicKey`，可能改变公开匹配与结构匹配资格（`match.go:673–675`）。原始键、`hasRes` 与历史原始证据照旧。`internal/engine/act_revalidation_policy.go:55`、`952–979` 独立读取原始资源做复验，禁止改写采集值。
- `internal/observation/read.go:71`、`205–208`、`216–231`、`369–386` 与 `query.go:70–79`、`167–181` 仅凭 `*protocol.Tree` 执行 compact 投影与 `inspect` 重投影校验；无显式摘要索引时无法把摘要与普通两段标签 `TextView` 区分开。
- `internal/engine/engine.go:332–343`（`Projection`）与 `cmd/device-service/main.go:357–375` 负责 `observation.Snapshot` 与引擎投影的双向转换。`tap_scope.go:404–415` 要求所有非 context 节点映射完整；`tap_scope.go:645–661`、`1593–1631`、`2527–2559`、`2924–2929`、`3082–3089`，`act_revalidation_policy.go:1759–1794`，`act_layer_ref_paths.go:120–148`，`act_ref_evidence.go:337–341`，`point.go:61`、`146`、`165`、`188`，`scroll.go:572–648`、`1535–1556`，`scroll_overlay.go:148–184`，`settle_gesture.go:147`、`1112`，`control_activity.go:219` 及 `snap_region.go:54–73` 均直接依赖公开节点或 `Source` 映射。
- `docs/interface.md:917` 要求差分严格小于相应 full 的 80%，且有根和角色限制。

### 1.3 为什么直觉会出错

- 仅在 compact 隐藏重复行仍会留下完整树成员分号、编号抖动与历史膨胀。
- 将水印原文与计数直接拼成单段字符串会破坏 `match=exact` 精确查询。
- 仅改 `ProjectCompactTree` 或仅在 `tapPublicView` 排除摘要会导致 `Query.Inspect` 重投影报错、`history.go` 中止、`collectTapScope` 报 503，以及 `bubble`/`text`/`scroll` 误把摘要代理到祖先或共位控件。
- 缩小 full 同时会收紧 80% 差分字节门槛，不能假设差分比例必然单调上升。

## 2. 目标与非目标

**目标**：
- 完整树与 compact 对每个合格装饰段只发布一个可读无动作 `text` 摘要 ref，成员不独立分号。
- 正常控件、有效资源 ID、原始点击/遮挡几何证据与既有复验策略保持不变。
- `obfuscated` 资源占位符在公开层（完整树、compact、inspect 及 `publicKey`）统一省略，无字控件不失去动作。
- 推进发行号至 `0.101.0`（`android_version_code 107`，`contract_version` 沿用 `73`），完成单 APK 覆盖安装与 Windows 探针替换验证。

**非目标**：
- 禁止包名特判、改写采集制品、修改动作复验策略、放宽输入授权、调整 80% 差分阈值、新增工具或改动 `/api/*` 字段编码与证据归档清单格式。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保留现状 | 逐个发布，不过滤占位 ID | 无新逻辑 | 重复装饰持续占用正文与 ref |
| R2 首项代替整段 | 复用首项 ref 并附计数 | 少一层来源索引 | 首项位移或消失破坏身份、几何与输入归属 |
| R3 独立摘要（选用） | 保号前建段身份，摘要来源独立索引并贯通读写与动作边界 | 需扩展跨包摘要索引与引擎隔离 | 误判会丢失逐项查询；带非混淆原始 ID 的装饰段不折叠 |
| R4 全链路抹除 ID | 清空原始 `ResourceID` | 改变匹配与动作复验 | 丢失原始冲突证据，影响既有重验安全边界 |
| R5 公开过滤（选用） | 统一公开层 `obfuscated` 判据并同步 `publicKey` | 原始键仍保留占位符 | 无法消除原始键层面的占位符碰撞 |

只有后续拿到原始 `obfuscated` 键导致误保号的实测证据并重新讨论后，才考虑调整原始键。

## 4. 判据

按以下顺序执行两级切分：先对每个原始父节点的直接子序按规则 1–2 切出最大连续合格段（要求同 `(Package, ClassName, WindowID)`），再在合格段内按规则 3（单数字）与规则 4（短文本）切分。

1. **结构与归属边界**：按原始直接子序扫描。成员须满足：同一原始父节点、相同 `Package` 与 `ClassName`、相同窗口归属（`HasWindowID` 须一致，且已知时 `WindowID` 相等）、连续、已发布的非 `context` 原始叶（`len(raw.Children) == 0`、`!raw.Truncated`、`!raw.EvidenceInvalid`），且公开角色为 `text`。任何未发布/隐藏项、包装节点、跨窗口或不合格项立即断段；禁止跨未发布包装提升后的兄弟拼接。
2. **安全与语义排除（保守阻断）**：
   - **标签**：须有 `raw.TextSet` 且净化后 `cleanReadableText(raw.Text) != ""`，且无额外非空描述（`!raw.DescSet || cleanReadableText(raw.Description) == ""`），使公开标签恰为 1 个非空段；同时无公开 `Value`/`Hint`。
   - **默认状态与无动作**：5 项公开状态须全部已知且为默认值（`HasEnabled && Enabled`、`HasFocused && !Focused`、`HasSelected && !Selected`、`HasChecked && !Checked`、`HasPassword && !Password`）；4 项能力须全部已知为假（`HasClickable && !Clickable`、`HasLongClick && !LongClickable`、`HasScrollable && !Scrollable`、`HasCheckable && !Checkable`）；且 `!raw.Editable`、`!raw.EffectiveTap()`、`raw.TextSource == ""`。
   - **采集与触摸证据**：排除 `raw.TapEvidence.MalformedClickable`、`MalformedState`、`Detached`、`FilteredChild` 任一为真，以及已知 `HasA11yClick && A11yClick`、已知 `HasFocusable && Focusable`、已知 `HasHints && Hints&(tapDelegate|tapContextAction|tapMissingSlot|tapReserved) != 0` 的节点。上述必填状态或能力缺失（`Has*` 为 `false`）不足以确认安全时，一律保留不折叠；单纯默认状态不挡折叠。
   - **原始资源（保守阻断）**：检查**原始 `raw.ResourceID`**。仅当 `!raw.ResourceSet || raw.ResourceID == ""` 或命中规则 5 的 `obfuscated` 占位规则时允许折叠；携带任何非空且非 `obfuscated` 的原始 `raw.ResourceID` 均视为有效资源，立即断段并原样保留。
3. **循环数字规则**：净化后的单标签段为单个 ASCII 数字（`'0'..'9'`）时专走数字规则。取最大连续单数字段，要求长度 ≥20；前十位按模 10 逐位 `+1` 或 `−1`（方向一致），后续每位等于前十位对应项（`d[i] == d[i-10]`），允许任意起点与尾部不足一圈。整段失败原样保留，禁止截取子串，禁止转短文本规则。
4. **重复短文本规则**：非单 ASCII 数字的合格标签按净化后逐码点完全相等取最大连续段，要求标签长度为 1–32 个 Unicode 码点且成员数 ≥8。相同业务文本也可能命中，无法仅凭文字证明其为水印。
5. **混淆资源省略**：对 `raw.ResourceID` 取最后一个 `/` 后的完整短名（无 `/` 则取全名），仅按 ASCII 忽略大小写精确匹配 `obfuscated`。完整树（`newPublicNode`）、compact、inspect 及 `publicKey`（`publicSignature`）共用同一判据同步省略，其他 ID 沿用原规则。无字可点击控件不因省略失去动作或改变 `Role`。
6. **摘要表示与投影**：
   - 摘要复用 `role="text"`，无动作、无 `TapConfidence`、`Context=false`、无 `Value`/`Hint`/`Resource`/`Axis`、无子项，5 项状态取成员共同的已知默认值（`enabled=true`，其余 `false`）。
   - `Label` 固定为两段（规范格式，非示例）：
     - 重复短文本：`[<净化后原文>, "×<N>"]`（计数前缀固定 `U+00D7` `×`，`<N>` 为十进制成员数，如 `["GJ#MR7FJ","×52"]`）；
     - 循环数字：`["数字 0-9", "×<N>"]`（连字符固定 ASCII `U+002D` `-`，计数前缀固定 `U+00D7` `×`，如 `["数字 0-9","×100"]`）。
   - 完整矩形取全部成员 `displayBounds(cap, raw)` 并集的最小包围盒；任一成员显示矩形未知（`nil`）则摘要矩形未知（`nil`）。
   - compact 沿用几何规则（已知隐藏、未知为 `null`），通过显式摘要索引保持摘要独立：不走 `compactLabelCovered` 剪枝、不走 `compactHoistsTextChildren` 上提、不走 `compactCardText` 卡片吸收、不把父节点转成 `button`，也不参与 `omitNamedResources` 的向上命名传播。
7. **查询、详情与权限边界**：两段标签均按普通标签参与 `inspect`/`wait_for`/`act.wait_for` 查询（含计数文字与范围文字）。单段水印原文精确命中一次，页面无其他命中时 `unique` 可成立；分开的两段仍为多命中。数字逐位查询不再提供，`"数字 0-9"` 与 `"×<N>"` 可被子串命中。`inspect` 返回摘要自身，不展开成员。摘要无动作、无成员代理权限，禁止冒泡、共位吸收、可编辑重定向、滚动祖先提升与被动补点。

## 5. 算法

```text
PrepareTap(带 ctx 取消) → project → 扫描各父原始直接子序，构造段表
→ 用段首槽承载独立合成单元，屏蔽其他成员的发布与分号
→ 普通保号（Stage 1–6）及历史补号（摘要全程隔离）
→ 已配对父下匹配摘要（计入 workBudget）→ 前序分配缺号
→ 完整树、populateScrollAxes（按折叠前成员几何采样）及 DecorationSource 索引
→ compact（带摘要索引）→ 现有差分与引擎条件提交
```

### 5.1 保号、历史与滚动轴

- 段首槽仅标记顺序。`publicMatchIndex` 按段表标记前后帧摘要，摘要不参加普通匹配（Stage 1–6）、父投票、序数恢复、几何兜底或历史补号。
- `history.go` 遍历历史快照时按 `DecorationSource` 显式跳过摘要节点（不视为 `Source` 损坏而中止遍历），同时保留 `prevRef`（含摘要 ref）在 `blocked` 中，防止历史补号把旧摘要 ref 分给普通叶节点。
- 普通保号与历史补号完成后，若 `workBudget` 未耗尽且 `ctx.Err() == nil`，在已配对父节点下匹配摘要：父 ref 延续且两侧同键唯一时复用摘要 ref，键为 `(摘要类型, Package, ClassName, 水印原文或固定数字标识)`，不含数量、起点或几何。其余（含预算不足、歧义或跨阈值）在前序分配新号，跨阈值不继承普通 ref。
- 成员仍留在 `Capture.Nodes`。`populateScrollAxes`（覆盖 `RoleScroll` 直接子项与 `build.go:718–720` 单层非滚动包装）在采样时将摘要展开为各成员的 `displayBounds`，避免用单个合并包围盒替代多项布局证据。

### 5.2 摘要来源索引与跨包边界

- `observation.Snapshot` 新增独立摘要来源索引（如 `DecorationSource map[string]DecorationSummary`，含成员原始索引切片 `Members []int` 与匹配键），普通 `Source`/`ContextSource` 不映射段首或成员；三者与 `Refs` 构成互不相交的完备划分。
- `engine.Projection`（`internal/engine/engine.go:332–343`）新增对应的只读 `DecorationSource`（`map[string][]int`），`cmd/device-service/main.go:357–375`（`engineProjection` / `observationSnapshot`）及测试适配器双向透传，确保历史帧、查询、截图与动作规划均持有一致索引。
- `observation` 提供带摘要索引集合的紧凑投影与检查入口（`ProjectCompactTreeWithDecorations` / `Query.InspectWithDecorations`，原 `ProjectCompactTree` / `Query.Inspect` 透传 `nil` 保持兼容）。`capture.go`、`wait_for.go`（`waitFrame` 保留摘要 ref 集合）、`snap_strict.go` 与 `inspect.go`（`inspectionSource` 保留摘要 ref 集合）统一传摘要集合，防止 `Query.Inspect` 重投影不一致。
- `passive_text.go`（`TinyPassiveTextChange`）与 `evidence.go`（证据归档成员列表）保持不变：全屏水印包围盒自然超过 5% 面积阈值，小面积滚轮计数变化沿用既有被动文本规则；`capture.json` 与 `public-tree.json` 已保留完整原始成员与摘要事实。

### 5.3 截图与输入/动作隔离

- **节点截图（`snap_region.go:46–76`）**：在 `Source`/`ContextSource` 之外单列 `DecorationSource` 分支。摘要矩形未知或与屏幕交集为空先返回 `422 invalid_target`；矩形有效时普通截图（`strict=false`）按摘要包围盒与屏幕交集裁剪（可能含成员间空隙）；`strict=true` 因无单一可复验原始来源直接返回 `422 invalid_target`，不进入 `snap_strict.go:174` 单点核验，不降级。
- **直接以摘要 ref 为输入目标**：各入口在校验 `DecorationSource` 后直接按无相应能力拒绝，绝不走代理逻辑，也不以缺失 `Source` 触发 `409 node_not_found` 或 `503`：
  - `tap` / `long_press`（`tap_scope.go:2886–2949`）：跳过 `planBubbleOrColocated`（无论 `bubble` 取值），直接返回 `422 node_unsupported`（`target_missing_action`）；
  - `text`（`tap_scope.go:3044–3096`）：跳过 `resolveEditableTextTarget`，直接返回 `422`（`target_not_editable`）；
  - `scroll`（`scroll.go:461–648`）：跳过 `scrollRoleAncestors` 与 `tryUniqueInnerScrollFallback`，直接返回 `422 node_unsupported`（`not_scrollable`）。
- **动作视图、子树规划、坐标命中与滚动遮挡**：
  - `collectTapPublicView` / `buildTapPublicView` 接收 `DecorationSource`。`checkTapSourceMapping`（`tap_scope.go:404–435`）放行 `DecorationSource` 中的摘要 ref（仍校验成员原始索引合法且不损坏普通 `Source` 映射，普通映射损坏继续拒绝）。
  - 摘要 ref 保留在 `view.byRef`（供直接目标查表并按无能力拒绝），但不以“单包围盒节点”参与碰撞与命中：在 `tapPublicView`、`resolvePointFrame`、`wholeHits`、`collectTapScope`、`resolveTapScopePoint`、`tapSubtreePointOwners` 中跳过摘要包围盒本身，按其 `DecorationSource` 成员的原始显示矩形与 `rawIndex` 参与几何与遮挡判定——从而**包围盒空隙不算命中，落在单个贴片上时沿用折叠前原始几何与遮挡证据**，且可点击容器包含摘要子节点时不再因 `!info.hasSource` 报 `503` 或被空隙阻断。
  - `point.go:146`、`165`、`188` 与 `settle_gesture.go:147`、`1112` 优先经 `view.info[node].rawIndex` 取命中节点原始索引，避免展开成员不在 `Projection.Source` 时失配；`control_activity.go:219` 兜底 `resolvePointSet` 时跳过摘要节点。
  - `scroll_overlay.go:148–184`（`isSolidOverlayPanel`）对摘要节点不累加其合并包围盒，改为累加各成员裁屏矩形，避免稀疏水印被误判为 `≥50%` 实心遮挡面板。
  - `scroll.go:1535–1556`（`scrollContentUnits`）跳过摘要节点且不向父节点置 `childUnit=true`，不误抑父容器内容单元统计。

### 5.4 错误、取消与无匹配退化

无合格段时返回原投影（仍执行 `obfuscated` 资源过滤）。扫描按批检查 `ctx.Err()`，匹配与摘要复用共享 `workBudget`；`PrepareTap` 传入取消回调。构建错误、取消、超时或 STOP 均丢弃候选，不推进编号与历史，不发布半段。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/observation/decoration.go`（新增）、`build.go`、`tree.go` | 共用 `obfuscated` 判据、两级段识别、摘要节点与包围盒构造、`DecorationSource`、`populateScrollAxes` 展开、取消检查 |
| `internal/observation/match.go`、`history.go` | 隔离摘要不入普通阶段与历史、新增预算受控的父锚定摘要复用、同步 `publicKey` 资源过滤 |
| `internal/observation/read.go`、`card_text.go`、`query.go` | 新增带摘要 ref 集合的 compact 与 `Inspect` 入口；阻断摘要被覆盖剪枝、上提、卡片吸收、转按钮与 `omitNamedResources` 向上命名 |
| `internal/engine/engine.go`、`cmd/device-service/main.go`（及测试投影适配器） | `Projection` 新增 `DecorationSource` 并双向透传 `Snapshot ↔ Projection` |
| `internal/engine/capture.go`、`inspect.go`、`wait_for.go`、`snap_strict.go`、`snap_region.go` | 透传摘要索引至 compact 与 `Inspect`；`snap_region.go` 单列摘要普通裁剪与 `strict=true` 返回 `422 invalid_target` |
| `internal/engine/tap_scope.go`、`act_layer_ref_paths.go`、`act_revalidation_policy.go`、`point.go`、`scroll.go`、`scroll_overlay.go`、`settle_gesture.go`、`control_activity.go` | 直接命中摘要 ref 的无能力拒绝（阻断冒泡/重定向/滚动提升）；动作视图与子树/遮挡/滚动统计按成员原始几何展开而非摘要包围盒 |
| `release/versions.json` 及生成脚本产物、`internal/mcp` 回归 | 推进版本 `0.101.0` / `versionCode 107` / 契约 `73`（`generate-version.ps1`）；核验 MCP 编码与工具目录指纹不变 |
| `android-control/test-target` | 新增参数可控的装饰段、有效资源负例与无字可点击 `obfuscated`/正常 ID 对照页 |

### 6.2 配置与取值

- 循环数字长度下限 `20` 对应两个完整十位周期；重复短文本数量下限 `8` 与码点上限 `32` 为保守初值。均为包内常量，通过代码评审调整，无运行开关。
- 发行号 `0.101.0`、`android_version_code 107`、`contract_version 73` 仅在 `release/versions.json` 维护，由 `./scripts/generate-version.ps1` 生成常量并经 `-Check` 校验。

### 6.3 日志与可观测性

不新增事件或日志字段。离线测试与基准仅统计节点数、ref 变化数、正文 UTF-8 字节与交付类型（`full`/`delta`），不记录树文本或截图。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威、STOP、条件提交 | 纯候选构造，锁外计算，不改 O/P 生命周期与提交门禁 |
| 授权与复验 | 不授予摘要任何输入或代理能力，不改原始 `ResourceID` 与动作复验规则 |
| 差分与还原 | 使用既有 `tree v8` 字段；计数变化通过 `updates` 更新标签，按实际字节选基线 |
| 单一版本源 | 仅手改 `release/versions.json` 并由脚本同步常量与清单 |

### 6.5 契约与文档影响

- 行为说明同步：[架构](../../../docs/architecture.md)、[接口](../../../docs/interface.md)（含 §5.1 `snap` 对摘要 `strict=true` 返回 `422 invalid_target`、资源省略、查询基数与输入限制）、[MCP](../../../docs/mcp.md)、[集成](../../../docs/integration.md)。
- 版本号同步（`0.101.0` / `versionCode 107` / 契约 `73`）：[发布与回退](../../../docs/release.md)、[架构](../../../docs/architecture.md)、[接口](../../../docs/interface.md)、[运行手册](../../../docs/runbook.md)、[控制协议](../../../docs/control-protocol.md)、[基准](../../../docs/benchmark.md)。
- 沿用 `tree v8` 与 `inspect v5` 的标签表示，无新增协议字段或解析要求。

## 7. 预期效果与能力边界

### 7.1 能治什么

合格 52 项水印段减少 51 个公开节点，100 位循环滚轮减少 99 个；稳定父下成员重排或移相可复用摘要 ref，避免逐项换号；无字可点击控件上的 `obfuscated` 占位 ID 不再污染公开树与 `publicKey`。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 分散水印、跨包装/跨窗口重复、非周期数字、带动作成员 | 不满足连续、同父或安全条件 |
| 带有非混淆原始 `raw.ResourceID` 的重复文本或循环数字 | §4.2 保守阻断策略将其视为有效语义资源并断段 |
| 原始 `obfuscated` 键干扰、父级换号、其他内容剧变仍返回 full | 原始键保留，摘要身份依赖父延续，80% 基线规则不变 |
| 无法还原单项位置与逐位顺序；真实重复短业务文本可能折叠 | 有损摘要；无法仅凭文字区分业务重复与装饰水印 |

### 7.3 成本

段扫描按节点数与标签总长度线性运行，额外内存 `O(节点数)`，全部在锁外候选构造阶段承担。无额外设备读取、网络往返或日志写入。实际耗时与分配量在实现验证记录中用基准报告。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 反向对照：52 同文水印、100 循环数字、无字可点击 `obfuscated` 按钮 | 去掉折叠/过滤逻辑时逐项发布且可见 `obfuscated`；启用后两投影各段仅 1 个摘要（`["GJ#MR7FJ","×52"]`、`["数字 0-9","×100"]`），无字按钮仍可点击且省略 `resource` |
| 边界：19/20/21 位、正逆向、错一位、恒定数字、7/8 项、32/33 码点 | 严格按 §4.3–§4.4 分界，失败整段原样保留，不截取、不降级 |
| 断段：异父、隐藏间隔、非默认状态/缺失 `Has*`、`Truncated`、额外描述、动作、保护、非混淆原始 `ResourceID` | 立即断段且保留独立语义 |
| 保号与历史：同父唯一、双段同文、计数变化、移相、跨阈值、历史帧含摘要 | 唯一段复用 ref，歧义不强配，普通与摘要不串号，历史帧跳过摘要继续恢复其余普通叶；每个合格 delta 还原等于 compact |
| 资源键：原始键、公开键、历史键、大小写 `OBFUSCATED`、`obfuscated_title`、裸 `obfuscated` | 仅精确占位符从公开树与 `publicKey` 清除，原始证据与动作复验回归通过 |
| compact 与查询：祖先标签覆盖、可点击无字父容器、`omitNamedResources` 纯字母水印、`inspect(target=...)`、`wait_for`、`act.wait_for`、`unique`、精确/子串 | 摘要不被剪枝/上提/并入卡片/误删祖先 `resource`，`Query.Inspect` 重投影一致，计数与原文均按规则命中 |
| 输入隔离：直接 `tap`/`long_press`(含 `bubble=true`)/`text`/`scroll` 摘要 ref | 一律按无相应能力直接拒绝，不冒泡、不共位吸收、不重定向输入框、不抬升祖先滚动、不报 409/503 |
| 动作视图与几何：可点击容器内含摘要、旁侧按钮在全屏水印下、点落空隙 vs 点落贴片、滚动遮挡面板、滚动内容单元、滚动轴（直子与单层包装）、普通 `Source` 损坏 | 旁侧与容器动作正常，空隙不命中且贴片沿用原几何，稀疏水印不误判实心遮挡，滚动轴结果同折叠前，普通映射损坏仍拒绝 |
| 截图与取消：摘要普通截图、严格截图、未知矩形、构建中途取消/预算耗尽 | 普通按屏内包围盒裁剪，严格或未知均 `422 invalid_target` 且无降级；取消无提交、预算耗尽放弃摘要复用 |

### 8.2 实机/系统级

未执行。行为验证全部在 `android-control/test-target` 探针测试 App 内完成，不打开业务 App。测试夹具需独立提供四组可控对照（先确认采集能完整表达夹具，缺项记未覆盖）：
- 折叠正例：无原始资源 ID（或 `id/obfuscated`）的 52→53 重复无动作 `TextView` 水印、100 位可移相与可破坏周期的循环数字 `TextView`；
- 保守阻断负例：带非混淆原始资源 ID（如 `id/fixed_label`）的 ≥8 项重复无动作 `TextView`；
- 资源省略正负对照（验证 §4.5）：两个**无标签可点击**控件，分别使用末尾为 `/obfuscated` 与正常短名的 `resource-id`；
- 交互对照：旁侧可点击按钮（含位于水印覆盖区空隙处）及含摘要子项的可点击容器。

相同夹具与操作序列对照升级前后；缺旧版实机数据时用基线提交离线重放对照，不降级。

1. 主代理核对目标设备与 `adb forward` 归属，按 `AGENTS.md` 第 26 条读取对应测试密钥。用同一干净实现提交执行 `./scripts/generate-version.ps1 -Check`、`./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`，核对提交、`0.101.0` / `versionCode 107` / 契约 `73`、签名、哈希、大小及工具目录指纹，同签名覆盖安装单个 `control.apk`（保留私有数据）并启动手机 HTTP MCP；测试夹具单独安装。
2. 运行 `./scripts/build-host-tools.ps1` 替换 Windows `build/mcp-probe.exe`，并运行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单。建立手机服务端口与 HTTP MCP 端口双转发，以新探针独立进程经 HTTP MCP 在夹具完成观察、查询、`inspect`、`snap`（普通与 `strict=true`）、切换计数/移相/破周期、点击旁侧按钮、复观测与 `end`。私有配置临时存于仓库外并用后删除。依赖方配置与重连由用户处理。
3. 验收指标：每个正例仅见 1 个摘要（`["<原文>","×52"]`、`["数字 0-9","×100"]`），原文精确命中 1 次，52→53 计数更新，固定父与其他内容时移相不换摘要 ref，破坏周期恢复逐项；非混淆资源 ID 重复段不折叠；无字可点击 `obfuscated` 控件省略 `resource` 且点击生效，正常 ID 无字可点击控件仍按原规则呈现 `resource`；摘要 `snap(strict=true)` 返回 `422 invalid_target`；旁侧按钮一次点击生效。记录同场景正文 UTF-8 字节（正例应下降）、ref 变化数与 `full` 次数/总次数；无可比基线不宣称实机降幅。完整树由离线断言与 `inspect` 详情交叉核对。

### 8.3 记录

实施时写入 `maintenance/verification/public-tree-decoration-folding.md`，列明实现提交、版本号、环境、实际命令、真实结果与缺口；分别记录磁盘替换、独立进程验证与依赖方切换，不保存原始树、截图或凭据。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户方向 | 循环数字、重复短文本保留原文与计数并可查询、覆盖完整树与 compact、暂不改动作复验与原始资源证据 |
| 非混淆原始资源策略 | 保守阻断：带非空且非 `obfuscated` 的原始 `raw.ResourceID` 即断段不折叠，写入 §7.2 能力边界 |
| 摘要标签规范 | 重复短文本 `[<原文>, "×<N>"]`（`U+00D7`），循环数字 `["数字 0-9", "×<N>"]`（ASCII `-` + `U+00D7`） |
| 版本推进 | `release_version`: `0.100.0 → 0.101.0`，`android_version_code`: `106 → 107`，`contract_version` 沿用 `73` |
| 验证边界 | 所有实机行为场景限 `android-control/test-target` 探针测试 App |

### 9.2 未决

无剩余未决项；等待用户审阅本修订稿并确认“按此实施”。

## 10. 实施顺序

1. 用户确认后，先建立基线反向对照用例与 `android-control/test-target` 夹具页面（夹具与离线样例可并行）。
2. 实现公开 `obfuscated` 资源过滤（含 `publicKey`）及单测；再实现 `decoration.go`、段识别、`DecorationSource`、保号/历史隔离与 `populateScrollAxes` 展开。
3. 贯通 `Snapshot ↔ engine.Projection`（含 `cmd/device-service/main.go`）、带摘要索引的 compact 与 `Query.Inspect`、`snap_region.go` 及全部引擎输入/动作视图/滚动遮挡消费者，逐项运行定向测试。
4. 更新 `release/versions.json`（`0.101.0` / `107` / `73`）并执行 `./scripts/generate-version.ps1` 与 `-Check`，同步 §6.5 所列 `docs/` 文件。
5. 由独立只读文档审计 subagent 审核本次 `docs/` 变更至 clean 后，主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./android-control/test.ps1` 与 `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`，提交实现。
6. 主代理从干净实现提交按 §8.2 完成双清单核验构建、手机单 APK 保数据覆盖安装、Windows `build/mcp-probe.exe` 替换与 `-VerifyOnly`、双端口转发独立探针及探针测试 App 最小闭环。依赖方重连由用户处理。
7. 补写验证记录、§11 实现结果，移动提案至 `maintenance/proposals/implemented/` 并重写相对链接，更新 `maintenance/status.md`，另提交归档。

---

## 附：本提案不改变的事项

- 采集制品（`u2.jar`/`applist.dex`）、原始 `Capture` 事实与原始 `ResourceID` 字段。
- 动作复验策略、会话与输入授权规则、80% 差分基线选择阈值。
- `/api/*` 与 `/v1/control/sync` 字段与共同契约 `73`、14 个 MCP 工具目录指纹、`passive_text.go` 与 `evidence.go` 证据归档成员结构。

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 实现提交与落点 |
| --- | --- |
| §4–5 段识别、资源过滤与滚动轴 | `a5bf68e`，`internal/observation/decoration.go` 的 `foldDecorations`、`decorationNode` 和 `placeholderResource`，`build.go` 的 `buildAgainst`、`needsResourceHint`、`scrollAxisSamples` |
| §5.1 保号 | `match.go` 的 `buildPublicMatchIndex`、`matchRefs` 与 `matchDecorations`，`history.go` 的 `recoverHistory` 排除摘要 |
| §5.2 阅读与查询 | `ProjectCompactTreeWithDecorations`、`InspectWithDecorations`、`compactCardText`，`cmd/device-service` 双向适配器与引擎观察、等待、详情、严格截图投影 |
| §5.3 输入与截图 | `internal/engine` 的 `buildDecorationView`、`checkTapSourceMapping`、`collectTapScope`、`resolveTapScopePoint`、`resolveScrollRefPlan`、`scrollContentUnits`、`isSolidOverlayPanel` 和 `resolveSnapCrop` |
| §6–8 发行与验证 | `a5bf68e` 的版本源、生成常量、正式文档、Go 测试、`DecorationActivity` 与 `mcp-probe -suite decoration`。`e1b3701` 仅修正测试夹具空隙按钮位置。双清单与最终安装来自后者。 |

### 11.2 与提案不同或未执行

| 项目 | 结论与理由 |
| --- | --- |
| 摘要证据 | 两侧均传只读成员索引，按不可变采集重建键，避免维护两份身份。几何视图在构建时展开，因此 `wholeHits`、`resolvePointFrame` 直接消费成员。公开树字段和 `tree.go` 的比较规则足够表达两段标签。 |
| §5.3 拒绝码 | 提案写作 `node_unsupported`，沿用仓库 `CodeNodeUnsupported` 的线值 `unsupported_node_action`，避免改变契约 73。拒绝原因按提案。 |
| 夹具与探针 | 旧探针没有此套件，新增独立验收入口。首版夹具中 Android 把按钮排在第 20 项后，正确断成两段。保留同场对照结果，移按钮至末行空位验证单段。未对调整后的布局单独回装旧版，避免降级，降幅只比较首版同场数据。 |
| 审计与交付 | 采纳独立文档审计 clean 结论。审计指出的旧清单来自旧构建，按流程在干净实现提交重建核验。仅测试 OnePlus 虚拟屏探针 App。按约定未切换依赖宿主。 |
