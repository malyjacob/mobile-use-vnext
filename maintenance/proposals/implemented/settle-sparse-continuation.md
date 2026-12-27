# 提案：为 app.open 与全量 act 后置收敛增加近空树条件续采

状态：已实现（实现提交 `0a5e260b419155c819393bdd9e13a4f3cfbcbc0c`，2026-12-28）。
实现与验证记录：[近空树条件续采及 0.105.0 交付](../../verification/settle-sparse-continuation.md)。
基线提交：`091f5e66b784dc0252b4524f36bf4d90accc2897`（分支 `master`，`2026-12-28`）。
适用范围：`app(kind="open")` 的后置观察，以及全部不带 `wait_for` 的 `act` 后置观察（覆盖 `Act`、`ActGesture`、`ActTextWrite`、`ActKeyEdit` 四档，含 `text` 部分结果回退与 `focus_unconfirmed` 交付路径）；不改变 `start`/`StartVirtual`、`app.claim`/`app.handoff`/`app.close`/`app.kill`、`observe`、独立 `wait_for`、`act(wait_for=...)`、`shell` 与重验零派发交付。
影响范围：`release/versions.json` 及生成版本产物、`internal/engine/{settle.go,settle_sparse.go,capture.go,act.go,app.go,text_partial.go,engine_test.go,settle_test.go,settle_tiers_test.go,settle_start_virtual_test.go,settle_sparse_test.go,observation_continuity_integration_test.go}`、`internal/eventlog/{log.go,log_test.go}`、`docs/{architecture.md,interface.md,release.md,benchmark.md,control-protocol.md,runbook.md}` 与发布产物。
契约（`/api/*` 字段与 `contract_version`）：**不改变** `/api/*` 请求/响应字段、错误码、枚举、严格 JSON 接入规则、控制同步协议与 MCP 14 工具目录指纹；共同 `contract_version` 保持 `76`，发版时仅按 [单一版本源](../../../release/versions.json) 递增 `release_version`（`0.104.0 → 0.105.0`）、`android_version_code`（`110 → 111`）并更新 `source_commit`。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/engine/{settle.go,capture.go,act.go,openapp.go,app.go,text_partial.go}`、`internal/eventlog/log.go`、`docs/{architecture.md,interface.md,release.md}`、`release/versions.json`）。

---

## 0. 摘要

`app.open` 冷启动/复用及各类 `act` 动作触发页面跳转、异步渲染或弱网加载时，应用常短暂处于空白启动窗或极少节点的近空过渡壳。现行后置收敛仅要求相邻两帧三层摘要全等，导致两帧静态近空壳在约 `450–550 ms` 即提前判稳退出，抛弃了剩余 `1.7–2.4 s` 预算；即便树在缓慢变化，`MaxSamples=3–5` 也会在快采集链路下过早截停。调用方被迫追加一轮模型推理与 `observe(wait_ms=500)` 才能取得内容。

本提案选定**纯服务端近空感知条件续采（R2）**：在不新增任何请求参数、不改动 `/api/*` 响应结构与 `Observation`/`Quality` 字段、保持正常富内容页快路径零回退的前提下，将 `maxSettleBudget` 上限调至 `5 s` 并适度拉长 `OpenApp` 与全部四档 `Act*` 的 `MaxBudget`，在 `MaxBudget` 内划分有界近空等待窗口与破空后收敛余量。仅当采样帧命中保守的 `compact` 树近空判据（`textRunes < 20 && interactive < 4`）且通过前景/退化守卫时，暂不因两帧相同提前结束，按自适应节拍续采至内容破空（随后转入常规收敛）或近空窗口到期（若末两帧已静止则立即收口，不空烧破空余量）。明确不介入 `act(wait_for)`、独立 `wait_for`、`start` 与 `app.close`/`kill`/`claim`/`handoff`，也不在结果中新增页面分类或提示标记。

---

## 1. 问题

### 1.1 现象与代价

在真实弱网、冷启动或性能波动场景下，`app.open` 与部分 `act`（如点击进入新页、搜索提交、导航键跳转、下拉触发加载等）即使执行了默认后置收敛，仍经常交付仅含合成空根（A 类）或仅有极少顶栏/占位节点（B 类）的近空树。Agent 拿到近空树后无法规划下一步，只能额外发起一次 `observe(wait_ms=500)`，再读一次完整或差分树。

可观测代价：
1. **额外往返与模型成本**：每次漏出近空树至少增加 1 轮 LLM 推理（重送整段对话与 14 工具目录上下文）+ 1 次 `observe(wait_ms=500)` 设备往返，实际墙钟增加约 `1.5–4 s`。
2. **既有预算大量闲置**：`OpenApp` 拥有 `3000 ms` 预算、`Act` 拥有 `2200 ms` 预算，但静态近空壳在 `~450–550 ms` 即以 `quality={stable, 2, stable}` 退出，超过 `75%` 的预算根本未被使用。
3. **带图调用附带白屏**：`act(image=true)` 在 `settleCapture` 结束后读图（[capture.go](../../../internal/engine/capture.go#L259-L277)），提前判稳会连带把加载白屏拍成截图传给模型。

### 1.2 证据链

按独立通路分别核实基线源码：

1. **静态近空帧过早判稳通路（`settle.go`）**：
   - [acceptSettleFrame](../../../internal/engine/settle.go#L493-L521) 第 504 行仅比较 `next.digest == previous.digest && run.samples >= policy.MinSamples`（所有默认档 `MinSamples == 2`），不检查帧内容是否为空根或近空壳。
   - [DefaultSettlePolicies](../../../internal/engine/settle.go#L66-L102) 当前配置：`Act`（`InitialDelay=200ms, MinDwell=260ms, MaxSamples=4, MaxBudget=2200ms`）、`ActGesture`（`500ms / 175ms / 4 / 2500ms`）、`ActTextWrite`（`80ms / 200ms / 3 / 1400ms`）、`ActKeyEdit`（`80ms / 200ms / 3 / 1400ms`）、`OpenApp`（`150ms / 300ms / 5 / 3000ms`）；全局上限 [maxSettleBudget](../../../internal/engine/settle.go#L21) 为 `3s`。
   - 经 `0.56.0` 与 `0.63.0` 底层提速（`IBinder.dump` 与按屏 `/hierarchy`）后，单次抓树已降至约 `50–80 ms`，正常 2 帧静态比对在 `Act` 上仅约 `200 + 260 + 55 ≈ 515 ms`、`OpenApp` 上仅约 `150 + 300 + 55 ≈ 505 ms` 即收口。
2. **`app.open` 启动确认与锚点扣减通路（`launch.go` / `openapp.go` / `app.go`）**：
   - [LaunchApp](../../../internal/android/launch.go#L103-L104) 执行 `am start -W`，仅保证系统完成启动窗/首帧派发，不等待应用异步 inflate、WebView/跨端引擎初始化或网络回填。
   - [finishOpenVirtual](../../../internal/engine/openapp.go#L355)（L355、L402）与 [finishOpenPrimary](../../../internal/engine/openapp.go#L749)（L749、L793）在回执确认后立即写入 `work.SettleAnchor = time.Now()`，随后的 [verifyLaunchedTaskV2](../../../internal/engine/openapp.go#L487-L545) / [verifyLaunchedTask](../../../internal/engine/openapp.go#L947-L983) / [verifyForeground](../../../internal/engine/openapp.go#L915-L939) 耗时由 [settleInitialWait](../../../internal/engine/settle.go#L384-L400) 从 `OpenApp.InitialDelay (150ms)` 中扣减，导致第 1 帧往往紧贴任务落屏立即采集。
   - [appPostObservation](../../../internal/engine/app.go#L364-L379) 第 372 行以 `phase="app.open"`、`previousObs=nil` 调入 `captureAndPublish`；注意该函数同时被已确认成功的 [finishAppExecuted](../../../internal/engine/app.go#L398) 与归属失败/不确定路径 [finishAppUncertainWorkAfter](../../../internal/engine/app.go#L440)（含 `launchStayedOnPrimary`、`launchMovedElsewhere`、`verifyForeground == false` 等）调用，后者目标屏可能根本未落入任务，不应再触发 `fg=none` 空屏续采。
3. **`act` 全部四档及部分/未确认聚焦回退通路（`act.go` / `text_partial.go` / `capture.go`）**：
   - 普通 `act`（无 `wait_for`）在 [act.go](../../../internal/engine/act.go#L532-L534) 写入 `work.SettleAnchor` 并在 [act.go](../../../internal/engine/act.go#L562) 以 `phase="act"`、`previousObs=obs` 调用 `captureAndPublish`；[captureAndPublishWithSettle](../../../internal/engine/capture.go#L259-L260) 调用 `settleCapture` 时当前未传入 `previousObs`。
   - `text` 路径存在两处独立回退重采：[deliverTextPartialObservation](../../../internal/engine/text_partial.go#L35-L38)（显式使用 `ActTextWrite`）与 [finishTextFocusUnconfirmed](../../../internal/engine/text_partial.go#L324-L329)（聚焦点击可能已切页，显式使用 `Act`）。两者均刻意传入 `previousObs=nil` 以满足 [capture.go](../../../internal/engine/capture.go#L494-L504) 对 `tree_change`/`visual_change` 省略的契约约束，因此若需为这两条路径提供动作前观察作近空守卫，必须与 `tree_change`/`visual_change` 的 `previousObs` 参数分离，不得直接复用 `previousObs`。
4. **动态过渡被 `MaxSamples` 提前截停通路（`settle.go`）**：
   - [settleUntilStable](../../../internal/engine/settle.go#L458-L468) 先检 `run.samples+1 > policy.MaxSamples` 再检 `MaxBudget`。单帧 `~55 ms` 时，`Act` 4 帧在 `~1.03 s`、`OpenApp` 5 帧在 `~1.40 s` 即以 `max_samples` 退出，均不足各自 `MaxBudget` 的一半。
5. **与 `wait_for`、`ImageMaxSpan` 及历史稀疏树校准的边界（`act_wait.go` / `wait_for.go` / `capture.go`）**：
   - `act(wait_for=...)` 经 [act.go](../../../internal/engine/act.go#L559-L560) 走 [captureActWait](../../../internal/engine/act_wait.go#L40-L83)，仅借用 `policy.InitialDelay`，完全绕开 `settleCapture`；独立 `wait_for` 走 [pollWaitConditions](../../../internal/engine/wait_for.go#L220-L360)，使用独立 `WaitPolicy`（`MinDwell=600ms, StableFrames=3`，[engine.go](../../../internal/engine/engine.go#L171-L179)）。
   - 带图路径在 [captureSettledTree](../../../internal/engine/capture.go#L1193-L1223) 读图后刷新一帧并可能继续调用 `settleUntilStable`，随后由 [staleImage](../../../internal/engine/capture.go#L1538-L1547) 校验 `|tree.CapturedAt - image.CapturedAt| <= ImageMaxSpan (3s)`（[engine.go](../../../internal/engine/engine.go#L259)）。若 `Act*` 的 `MaxBudget` 超过 `3s` 而带图刷新阶段不受 `ImageMaxSpan` 约束，慢刷新可能把有效截图推成 `503 image_stale`。
   - 历史实机校准记录 [signal-precision-schema-slimming-and-diagnostics.md](signal-precision-schema-slimming-and-diagnostics.md#L33-L34) 已验证 `textRunes < 20 && interactive < 4` 可稳定覆盖真实空树/近空过渡帧（`1n/0r/0i`、`2n/0r/1i`、`2n/11r/0i`）且不误命中真实小弹窗（`12n/6i/26r`）；[tree-and-visual-change-separation.md](tree-and-visual-change-separation.md#L54-L56) 已确立不把页面分类或提示放进公开 `Observation` 的契约原则。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“直接把 `InitialDelay` / `MinDwell` 调回 600–800 ms 就能省事解决”**。无差别拉长静态等待会让所有快路径（本地即时点击、复用已热启动窗口、同页文字写入）每次都白付延迟，直接抵消 `0.52.0`/`0.56.0`/`0.63.0` 的全部提速收益；且遇到 `1.2–2.0 s` 静态空白壳时，2 帧依然会提前判稳。
2. **直觉陷阱 2：“只按 `!EqualCompactContent(prev, cur)` 做 `act` 的近空守卫”**。在本来就很简短的 1 输入框登录/重命名页（本身 `<20` 字、`<4` 交互）上执行 `act(text, auto_submit=false)` 或 `DEL` 键，输入值从 `""` 变为 `"hello"` 会令 `EqualCompactContent` 为假，却并非页面进入加载态；若以此触发续采，会把每次原地编辑拖慢 `1.2 s`。守卫必须识别“富页变近空、前景切换、或原有交互控件归零退化”。
3. **直觉陷阱 3：“破空后直接沿用原 `MaxSamples` 或共用计数器，或者近空到期后放任跑到 `MaxBudget`”**。共用 `MaxSamples` 会让近空轮询耗光帧额，导致破空瞬间刚渲染出一半内容就被 `max_samples` 踢出；反之，若在真正纯自绘/极简页上到达近空上限后不检查末两帧已静止，就会把预留给破空收敛的后 `1.4–1.7 s` 也白白烧完。
4. **直觉陷阱 4：“直接在 `Observation` 加一个 `sparse_waited` 标记提醒 Agent 别再等或去截图”**。这会实质复辟契约 54 已废除的 `visual=sparse_tree` / `hint` 语义：模型能直接从 `compact` 树看见节点数，额外标记反而会诱导模型在 4 秒慢网时过早放弃等待，或在纯自绘页上误当重试提示。
5. **直觉陷阱 5：“顺便把 `wait_for(stable=true)` 也改成近空不判稳”**。调用方可能刻意等待目标 `absent` 后落入空页，或用 `stable=true` 确认极简页不再动；破坏 `wait_for` 的显式契约比帮助更多的是反作用。

---

## 2. 目标与非目标

### 目标

1. **消除 `app.open` 与全部 `act` 动作（无 `wait_for`）在近空过渡壳上的过早判稳**：当采集帧命中保守 `compact` 树近空判据（`textRunes < 20 && interactive < 4`）且满足场景守卫时，在有界近空窗口内继续自适应采样，直到页面破空并完成常规收敛，或窗口到期诚实交付。
2. **保护快路径与纯自绘/极简页零无谓退化**：正常富内容页保持现行 `InitialDelay` / `MinDwell` 与 2 帧收敛耗时不变；在本来就是近空/纯自绘的页面内原地编辑或重复操作时，不反复触发近空等待；真正静态近空页到达 `SparseMaxWait` 后若末两帧已全等即刻收口，不空烧破空预留余量。
3. **保证破空后收敛、带图同刻与工作窗口全部不变式**：`maxSettleBudget` 调整至 `5 s`（严格 `<= 10%` 动作工作窗口），各启用档 `MaxBudget - SparseMaxWait` 均保留足够破空后常规收敛余量；带图刷新阶段关闭近空续采并严守 `ImageMaxSpan (3s)`；STOP 可瞬时中断任意等待。
4. **零对外契约扩张**：不新增请求参数、不改 `Observation`/`Quality` 响应字段与枚举、不改 `contract_version (76)` 与 MCP 14 工具目录指纹；内部 `eventlog` 仅增纯计数/布尔白名单诊断字段。

### 非目标

- **不改变 `act(wait_for=...)` 与独立 `wait_for`（含 `stable=true`）** 的任何等待与收敛语义；不给 `app.open` 新增 `wait_for` 字段。
- **不纳入 `start`、`StartVirtual`、`app.claim`、`app.handoff`、`app.close`、`app.kill`、`observe`、`shell`、重验零派发交付及 `publishTextPartialCapture` 直接复用路径**。
- **不识别带大量占位文案/交互节点的富骨架屏、业务级加载文案（如 50 字提示页）或原始 `ProgressBar` 类名特判**：本次近空标准严格限定为 A（纯空树）+ B（`compact` 树极少内容）。
- **不在 `Observation` 响应或 MCP `obs` 行新增近空/续采标记、页面分类或工具建议**。
- **不改动 `sampleDigestOf` 的 L1/L2/L3 判据、手势三帧位移算法、`scroll` `effect` 语义、`u2.jar` 或 Android 控制 App 业务逻辑**。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R0 什么都不做** | 维持现行 `SettlePolicies` 与两帧全等判稳，由调用方自行 `observe(wait_ms)` 或 `wait_for` | 零改动 | `app.open` 与探索型 `act` 仍频繁交回近空壳，反复付出整轮 LLM 推理与 `observe` 成本 |
| **R1 仅调大静态时间参数** | 拉高 `OpenApp` / `Act*` 的 `InitialDelay`、`MinDwell` 与 `MaxSamples` | 改动最小（仅数值与文档） | 无差别拖慢所有正常快路径与热复用；静态空白壳持续 `>1 s` 时 2 帧依旧提前判稳 |
| **R2（选定）纯服务端近空感知条件续采 + 拉长 `MaxBudget`** | 仅当 `compact` 树命中 A+B 近空判据且通过场景守卫时，在 `MaxBudget` 内的 `SparseMaxWait` 窗口按自适应节拍续采；破空后独立计常规帧收敛，到期且末两帧已静态则立即收口；不改对外契约 | 需在 `internal/engine` 增加 `settle_sparse.go`、拆分近空/常规计数与带图 `ImageMaxSpan` 护栏，更新文档与测试夹具；首次打开真正纯自绘/极简页会多付一次 `SparseMaxWait`（`1.2–2.8 s`） | 1) 超过 `SparseMaxWait` 的极慢冷启动/弱网（如 `5 s` 广告开屏）仍需调用方二次观察；<br>2) 首次跳入真实极简页（如 `<20` 字 `<4` 交互的全屏空列表或小页面）会付出一次 `SparseMaxWait`；<br>3) 带大量占位字/按钮的富骨架屏不命中近空阈值 |
| **R3 扩展显式 `app.open(wait_for)` 或新增响应标记** | 给 `app.open` 增加 `wait_for` 参数，或在 `Observation` 中输出近空/续采标记 | 改动 HTTP/Go/MCP 契约与目录指纹，递增 `contract_version`，与契约 54 去建议方向冲突 | 无法解决未知页面探索型默认调用；对外标记易误导模型决策 |

**选择理由**：选定 **R2**。R2 把额外等待严格隔离在“确实抓到近空过渡帧”的调用上，保住快路径、零契约扩张且与契约 54 一致。若未来实机显示“已知目标冷启动”有高频强需求，再另案评估是否补充 `app.open(wait_for)`（R3 为独立正交演进，不替代默认收敛改善）。

---

## 4. 判据

### 4.1 近空树判据（A + B，`compact` 树口径）

在 `internal/engine/settle_sparse.go` 中定义纯函数 `sparseStatsOf(tree *protocol.ReadTree) sparseStats`，输入由 `observation.ProjectCompactTreeWithDecorations(projection.Tree, projection.DecorationSource)` 产出的 `compact` 树（复用既有精简投影，不新增第二套裁剪规则）：

- **遍历规则**：跳过 `tree.Root` 自身，深度优先遍历 `tree.Root.Children`；遇 `node == nil` 跳过。
  - 若 `node.Context == true` 或 `node.IsChain()`：不计节点自身，**继续递归 `node.Children`**（`context` 节点用于承接可见后代，不可短路子树）。
  - 若 `node.Bounds.Kind == protocol.GeometryUnknown`（离屏无有效裁剪矩形）：不计节点自身，**继续递归 `node.Children`**。
  - 其余节点（`compact` 树中的有效屏内公开对象，含 `GeometryKnown` 与 `GeometryHidden`）：
    - `textRunes`：累加 `node.Label` 各段、非受保护 `node.Value`（`node.Value != nil && !(node.Protected != nil && *node.Protected)`）与 `node.Hint`（`node.Hint != nil`）中满足 `!unicode.IsSpace(r)` 的 Unicode 码点数；
    - `interactive`：若 `len(node.Actions) > 0` 则加 `1`（受保护输入框虽不计 `Value` 码点，仍正常计为 `1` 个交互控件）。
  - **早停优化与字段契约**：一旦 `textRunes >= sparseMaxTextRunes || interactive >= sparseMaxInteractive`（此时 `isSparse` 已确定为 `false`，且当 `interactive >= 1` 时 `interactive > 0` 亦已确定），可立即提前终止遍历（注：若 `textRunes >= 20` 但尚未遇交互节点且调用方仅作前帧 `prevInteractive` 统计时，只需在 `prevSparse == false` 时知晓 `!prevSparse`，无需 `prevInteractive`，因此早停对前帧与当前帧的 `sparseEligible` 判定严格等价）。**契约说明**：`sparseStats.textRunes` 与 `sparseStats.interactive` 仅在 `isSparse == true` 时保证为全树精确总计；非近空树（`isSparse == false`）因早停可能只含部分计数，调用方与单测不得对非近空树断言全量数值。
- **固定阈值常量**（不对外暴露）：
  - `sparseMaxTextRunes = 20`
  - `sparseMaxInteractive = 4`
  - **近空成立条件**：`isSparse = (tree == nil || tree.Root == nil) || (textRunes < 20 && interactive < 4)`。
    - A 类（合成空根或仅空 `context` 包装）：`textRunes == 0 && interactive == 0` → 必然 `isSparse == true`。
    - B 类（仅有顶栏返回/跳过/短标题/空容器等极少内容）：`textRunes < 20 && interactive < 4` → `isSparse == true`。
- **明确不进判据的字段**：原始类名（`ProgressBar`/`SurfaceView` 等）、资源 ID、`ref` 编号、节点像素面积与任何业务文案关键词。

### 4.2 场景触发守卫（`settleSparseGuard`）

`newSettleSparseGuard(phase string, policy SettlePolicy, prev *observationState, allowOpenSparse bool)` 必须以 `phase` 做**封闭白名单**判定（防止 `appActionSettlePolicy()` 回退至 `Act` 策略时误伤 `app.claim`/`handoff`/`close`/`kill`，并避免无基线 `act` 白做 `compact` 投影）：
- `case "open_app", "app.open"`：仅当 `allowOpenSparse && policy.SparseMaxWait > 0` 时返回 `enabled=true, requireTransition=false`；
- `case "act"`：仅当 `policy.SparseMaxWait > 0 && prev != nil && prev.Compact != nil` 时返回 `enabled=true, requireTransition=true`；
- 其余一切 `phase`（含 `start`、`app.claim`/`handoff`/`close`/`kill`、`observe` 等）：一律返回 `enabled=false`。

对任一采样帧 `frame` 判定 `eligible = sparseEligible(guard, frame)`：

1. **必须启用且近空**：`!guard.enabled || !frame.sparse` → 直接返回 `false`。
2. **`open_app` / `app.open` 已确认执行路径（`guard.requireTransition == false`）**：
   - 仅 [finishAppExecuted](../../../internal/engine/app.go#L383-L408) 传入 `allowOpenSparse=true`（虚拟屏 [finishOpenVirtual](../../../internal/engine/openapp.go#L356-L432) 与主屏 [finishOpenPrimary](../../../internal/engine/openapp.go#L750-L813) 均已确认任务落地或置前成功），此时即使首帧瞬态出现 `foreground.state == "none"` 或 `"unknown"` 亦允许空根续采；
   - [finishAppUncertainWorkAfter](../../../internal/engine/app.go#L422-L452)（`launchStayedOnPrimary`、`launchMovedElsewhere`、`verifyForeground == false`、`LaunchUnknown` 等）固定传入 `allowOpenSparse=false`，不在未确认落屏的空虚拟屏上额外空烧 `2.8 s`。
3. **`act` 全部四档路径（`guard.requireTransition == true`，含 `text_partial` 回退与 `focus_unconfirmed` 交付）**：
   - 若 `frame.capture.Foreground.State == device.ForegroundNone` → 返回 `false`（虚拟屏上操作关闭最后一个窗口退回合法空屏时不得空等）。
   - 必须满足以下**三项退化/切页条件之一**才返回 `true`：
     1. **富页变近空**：`!guard.prevSparse`（动作前非近空，动作后落入 A/B 近空壳）；
     2. **前台切换**：`!sameForeground(guard.prevForeground, frame.capture.Foreground)`（`State`、`Package` 或 `TaskID` 任一变化后落入 A/B 近空壳，覆盖从简短页跨任务/跨应用跳转）；
     3. **交互归零退化**：`guard.prevInteractive > 0 && frame.sparseInteractive == 0`（动作前近空页仍有可操作控件如“重试/跳过”，动作后退化为 0 交互空白/纯文案加载壳）。
   - **反例验证**：在极简登录/重命名页（`prevSparse=true, prevInteractive=1..3`）上执行纯写字、退格、勾选复选框后仍是同前台且 `sparseInteractive >= 1` → 返回 `false`（零额外等待）；在纯自绘/全屏视频页（`prevSparse=true, prevInteractive=0`）上同前台连续点击/滑动 → 返回 `false`（零重复等待）。

### 4.3 两阶段收敛、帧上限与 `quality` 记账判据

1. **三层摘要不变**：`sampleDigestOf`（L1 19 字段身份链 + L2 完整公开树 + L3 前台与几何）完全不变，因此“破空后收敛”仍是实时重验判据的严格超集。
2. **双计数器、`acceptSettleFrame` 与硬上限**：
   - `run.samples`：本次采集已读到的全部有效可读帧数（即公开 `quality.samples`）。
   - `run.sparseSamples`：因近空守卫而额外发起的近空续采次数（单调递增，永不重置，上限 `policy.SparseMaxSamples`）。
   - `run.normalSamples`：当前常规收敛段内的帧计数（上限 `policy.MaxSamples`）。
   - **`acceptSettleFrame` 同步计数与判稳**：每次常规采样进入 `acceptSettleFrame` 时**同步递增 `run.samples++` 与 `run.normalSamples++`**；两帧全等判稳条件改为 `next.digest == previous.digest && run.normalSamples >= policy.MinSamples`（保证破空后即使配置 `MinSamples > 2` 也独立完成足额常规帧收敛；未进入近空时 `normalSamples == samples`，与既有行为等价）。
   - **整次硬总上限**：`maxTotalSamples = policy.MaxSamples + policy.SparseMaxSamples`（`SparseMaxSamples == 0` 时退化为原 `MaxSamples`）。带图刷新（`captureSettledTree`）沿用现行规则：单次读图后刷新帧最多可使总帧数超出普通上限 1 帧。
3. **单次近空期、破空与到期收口规则**：
   - **单次收敛至多进入一次近空期**：破空后或近空期到期后一律置 `run.sparseExhausted = true` 封闭重入，既支持“F1 旧富页 → F2 空白壳”的迟发进入，又彻底杜绝阈值临界页（如 `19 字 ↔ 21 字` 交替抖动）反复重入近空、多次清零 `normalSamples` 绕过 `MaxSamples`。
   - 近空期内（`run.inSparse == true`）不因相邻两帧全等或手势三帧位移提前结束。
   - **破空**（`!sparseEligible(guard, next)`）：置 `run.inSparse = false`、`run.sparseExhausted = true`、`run.normalSamples = 1`、`run.lastPairEqual = false`；若存在 `work.GestureSettle`，将 `run.window` 重置为 `[]*sampleFrame{next}`（绝不混入近空帧做手势位移证明）。
   - **近空到期**（下一近空采样将超过 `policy.SparseMaxWait`、或 `run.sparseSamples >= policy.SparseMaxSamples`、或 `run.samples >= maxTotalSamples`、或超出 `policy.MaxBudget`）：置 `run.inSparse = false`、`run.sparseExhausted = true`。
     - 若此时已满足 `run.lastPairEqual && run.samples >= policy.MinSamples && run.lastPairSpan >= policy.MinDwell`（说明末两帧本已跨越静默窗口且完全静止）：先置 `run.normalSamples = max(1, policy.MinSamples - 1)`（确保后续若带图刷新且相等可直接通过 `normalSamples >= MinSamples`、若刷新帧变化则不遗留迟发进入前的旧 `normalSamples` 导致立刻 `max_samples`），再置 `run.stable = true, run.stopReason = QualityStopStable` **立即退出**，不空耗为破空预留的后半段 `MaxBudget`；
     - 否则（如慢设备上仅采了 1 帧，或末两帧仍在变化，或末对间隔 `< MinDwell`）：置 `run.normalSamples = 1`，无缝转入常规收敛段继续在剩余 `MaxBudget` 内判定。
   - **迟发近空进入**：若常规段中前帧未收敛（`acceptSettleFrame` 返回 `false`），而新帧满足 `!run.sparseExhausted && sparseEligible(guard, next)` 且 `run.sparseSamples < policy.SparseMaxSamples && run.samples < maxTotalSamples && time.Since(run.started) < policy.SparseMaxWait`，允许切入 `run.inSparse = true`（覆盖第 1 帧仍是旧页、第 2 帧才切进空白壳的延迟转场）；否则若条件不满足，不再进入近空期。
4. **`quality` 映射完全复用既有 `qualityOf`**（[settle.go](../../../internal/engine/settle.go#L530-L559)）：
   - `samples` 永远为真实 `run.samples`；
   - `stable=true` → `{stable, run.samples, stable}`；
   - 未收敛且 `run.samples >= 2` → `{unstable, run.samples, stopReason}`（`budget` / `max_samples` / `unreadable`）；
   - 未收敛且 `run.samples == 1` → `{unknown, 1, stopReason}`；
   - 绝不新增 `quality.state` 或 `quality.stop_reason` 枚举值。
5. **带图刷新隔离、`allowRelax` 与 `ImageMaxSpan` 护栏**：
   - `captureAndPublishWithSettle` 在读图成功（`attempt.read == true`）时将 `run.imageAt = attempt.source.CapturedAt` 写入 `run`，并在调用 [captureSettledTree](../../../internal/engine/capture.go#L1193-L1223) 前（以及 `captureSettledTree` 入口防御性）置 `run.inSparse = false`、`run.sparseExhausted = true`（不改 `captureSettledTree` 函数签名）。
   - `captureSettledTree` 中手势放宽开关（[capture.go](../../../internal/engine/capture.go#L1209-L1211)）改为按常规段与总上限共同判定：`allowRelax := work.GestureSettle != nil && run.normalSamples+1 <= policy.MaxSamples && run.samples+1 <= maxTotalSamples && !run.budgetExited && time.Since(run.started)+gestureProofBudget <= policy.MaxBudget`，避免 `ActGesture` 破空后因 `run.samples` 已达 `MaxSamples` 而误禁合法的破空后三帧放宽。
   - 常规段预算预检额外校验：`!run.imageAt.IsZero() && time.Since(run.imageAt)+gap+run.lastTook > e.cfg.ImageMaxSpan`（与 `MaxBudget` 预检对称计入 `run.lastTook`，防止定时器过冲与慢帧在贴近 `3 s` 边界时撞穿 `staleImage` 返回 `503 image_stale`）。
   - **近空标志保真（防 `sparse_resolved` 误报）**：凡 `run.sparseEntered == true` 的收敛运行，后续常规段采样与 `captureSettledTree` 刷新采样均保持 `needSparse = true` 计算 `frame.sparse`（未进近空期的 90%+ 快路径保持零额外计算），确保 `logSettle` 的 `sparse_resolved = !run.frame.sparse` 在到期转常规、慢机补第 2 帧及带图刷新等全部出口均严格准确。

---

## 5. 算法

### 5.1 伪代码

```text
settleCapture(ctx, work, session, phase, policy):  // 保留 5 参薄包装供既有单测调用
  return settleCaptureWithGuard(ctx, work, session, phase, policy, settleSparseGuard{})

settleCaptureWithGuard(ctx, work, session, phase, policy, guard):
  run = {started: now(), stopReason: "not_sampled"}
  if revoked(work) || ctx.Err() != nil -> return stopped
  waitInit = settleInitialWait(policy, work, run.started)
  if waitInit > 0 && !pauseInterruptible(ctx, waitInit) -> return stopped
  if revoked(work) || ctx.Err() != nil -> return stopped

  f1 = captureSample(ctx, work, session, phase, needSparse=guard.enabled)
  if err != nil -> return err
  run.frame = f1; run.samples = 1; run.normalSamples = 1; run.lastTook = f1.took
  if work.GestureSettle != nil: run.window = [f1]
  if sparseEligible(guard, f1):
    run.inSparse = true
    run.sparseEntered = true
    run.window = nil

  settleUntilStable(ctx, work, session, phase, policy, guard, run)
  return run

acceptSettleFrame(policy, run, next, clue, allowRelax):
  prev = run.frame
  run.samples++
  run.normalSamples++
  run.lastTook = next.took
  if clue != nil: append next to run.window (keep latest 3)
  if next.digest == prev.digest && run.normalSamples >= policy.MinSamples:
    run.frame = next; run.stable = true; run.stopReason = "stable"
    return true
  if clue != nil && allowRelax && len(run.window) == 3 &&
     since(run.started) + gestureProofBudget <= policy.MaxBudget &&
     gestureSettleProves(clue, run.window, policy):
    run.frame = next; run.stable = true; run.stopReason = "stable"
    return true
  run.frame = next; run.stable = false
  return false

settleUntilStable(ctx, work, session, phase, policy, guard, run):
  maxTotal = policy.MaxSamples + policy.SparseMaxSamples
  loop:
    if revoked(work) || ctx.Err() != nil -> return stopped

    if run.inSparse:
      gap = max(0, policy.SparsePollInterval - since(run.frame.CapturedAt))
      elapsed = since(run.started)
      canPoll = run.sparseSamples < policy.SparseMaxSamples &&
                run.samples < maxTotal &&
                elapsed + gap + run.lastTook <= policy.SparseMaxWait &&
                elapsed + gap + run.lastTook <= policy.MaxBudget
      if !canPoll:
        run.inSparse = false
        run.sparseExhausted = true
        if run.lastPairEqual && run.samples >= policy.MinSamples && run.lastPairSpan >= policy.MinDwell:
          run.normalSamples = max(1, policy.MinSamples - 1)
          run.stable = true
          run.stopReason = "stable"
          return nil
        run.normalSamples = 1
        continue  // 转入常规收敛段（例如慢机仅采 1 帧，或近空帧仍在变化）

      if !pauseInterruptible(ctx, gap) -> return stopped
      next, err = captureSample(ctx, work, session, phase, needSparse=true)
      if err != nil:
        if err.Code == stopped -> return err
        run.stopReason = "unreadable"
        return nil

      prev = run.frame
      run.samples++; run.sparseSamples++; run.lastTook = next.took
      run.lastPairEqual = (next.digest == prev.digest)
      run.lastPairSpan = next.CapturedAt - prev.CapturedAt
      run.frame = next; run.stable = false

      if !sparseEligible(guard, next):   // 破空！单次收敛封闭再次重入近空
        run.inSparse = false
        run.sparseExhausted = true
        run.normalSamples = 1
        run.lastPairEqual = false
        if work.GestureSettle != nil: run.window = [next]
      else:
        run.window = nil
      continue

    // 常规收敛段
    gap = max(0, policy.MinDwell - since(run.frame.CapturedAt))
    if run.normalSamples + 1 > policy.MaxSamples || run.samples + 1 > maxTotal:
      run.stopReason = "max_samples"
      return nil
    if since(run.started) + gap + run.lastTook > policy.MaxBudget ||
       (!run.imageAt.IsZero() && since(run.imageAt) + gap + run.lastTook > ImageMaxSpan):
      run.stopReason = "budget"
      run.budgetExited = true
      return nil
    if !pauseInterruptible(ctx, gap) -> return stopped

    // 凡已进入过近空期，均持续更新 frame.sparse 以保证 logSettle 的 sparse_resolved 精确
    needSparse = run.sparseEntered || (guard.enabled && !run.sparseExhausted)
    next, err = captureSample(ctx, work, session, phase, needSparse=needSparse)
    if err != nil:
      if err.Code == stopped -> return err
      run.stopReason = "unreadable"
      return nil

    if acceptSettleFrame(policy, run, next, work.GestureSettle, allowRelax=true):
      return nil

    // 迟发近空进入（单次收敛至多一次：例如 F1 为旧页，F2 才切换为空白过渡壳）
    if guard.enabled && !run.sparseExhausted && sparseEligible(guard, next):
      if run.sparseSamples < policy.SparseMaxSamples &&
         run.samples < maxTotal &&
         since(run.started) < policy.SparseMaxWait:
        run.inSparse = true
        run.sparseEntered = true
        run.lastPairEqual = false
        run.window = nil
      else:
        run.sparseExhausted = true
```

### 5.2 典型时间轴示意

**案例 A（冷启动 `app.open`，内容在 `t = 1200 ms` 到达）**：
```text
t=0      LaunchApp/FocusTask 回执确认 -> SettleAnchor = t0; verifyLaunchedTask (~30ms)
t=150    f1 (空根, sparse=true)        -> inSparse=true, samples=1
t=550    f2 (空根, == f1)              -> 仍在 SparseMaxWait(2800ms) 内，不提前判稳，samples=2
t=950    f3 (仅顶栏 6 字 1 交互, sparse)-> 继续按 400ms 续采，samples=3
t=1350   f4 (完整首页 80 节点, rich!)   -> 破空！inSparse=false, normalSamples=1, samples=4
t=1650   f5 (完整首页, == f4)           -> normalSamples=2 == MinSamples -> stable=true!
t=1705   发布 f5（quality={stable, 5, stable}），省去整轮模型思考 + observe(wait_ms=500)
```

**案例 B（`act` 首次进入真正纯自绘页，持续静止空树）**：
```text
t=0      tap 派发确认 -> SettleAnchor = t0
t=200    f1 (空根, prevSparse=false -> inSparse=true, samples=1)
t=550    f2 (空根, == f1, span=350ms >= 260ms, samples=2)
t=900    f3 (空根, == f2, samples=3)
t=1250   f4 (空根, == f3, samples=4)
t=1600   f5 (空根, == f4, samples=5)
t=1655   预检 f6: 1655 + 295 + 55 = 2005ms > SparseMaxWait(1800ms) -> 退出近空期
         检查 lastPairEqual(true) && samples(5>=2) && span(350ms>=260ms) -> 立即 stable 退出！
         总耗时 ~1.66s（未空烧剩余 ~1.84s 破空预留预算）；后续同页内再点击因 prevSparse && prevInteractive==0 零续采
```

### 5.3 异常、撤销、失败与预算耗尽行为

| 情形 | 必然行为（永远返回什么） |
| --- | --- |
| STOP / 会话撤权 / `ctx` 取消（发生于 `InitialDelay`、近空 `gap`、常规 `gap` 或任一采样） | 瞬时中断并返回 `409 control_revoked (CodeStopped)`，**不发布观察**；已确认动作保留 `outcome=executed` + `recovery(status, P, revoked, executed_revoked)` |
| 首帧 `f1` 采集失败 | 按既有路径返回采集错误（`post_observation_failed`），不伪造观察 |
| 近空期或常规期第 2+ 帧采集失败（非 STOP） | 保留上一有效帧，`stopReason="unreadable"`，失败读取不计入 `samples`（`samples==1` 为 `unknown`，`>=2` 为 `unstable`） |
| 近空期耗尽且末两帧已全等（且跨度 `>= MinDwell`） | 立即发布末帧，`quality={stable, samples, stable}` |
| 近空期耗尽但仅采 1 帧（极慢设备）或末两帧仍在变 | 置 `sparseExhausted=true`、`normalSamples=1`，在剩余 `MaxBudget` 内完成常规收敛或以 `budget`/`max_samples` 发布末帧 |
| 破空后内容持续抖动直至 `MaxBudget` 或 `MaxSamples` | 照常发布最新一帧，不报失败，`quality={unstable, samples, budget|max_samples}` |
| `act(image=true)` 读图后刷新帧与已收敛帧不同 | 仅在常规模式（`sparseExhausted=true`）且同时满足 `MaxBudget`、`MaxSamples` 与 `ImageMaxSpan (3s)` 内续采，到期发布最新合法帧，不破坏截图绑定 |

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/engine/settle_sparse.go`（新增） | 封装 `sparseMaxTextRunes=20`、`sparseMaxInteractive=4`、`sparseStats`、`settleSparseGuard`、`sparseStatsOf(*protocol.ReadTree)`、`newSettleSparseGuard(phase string, policy SettlePolicy, prev *observationState, allowOpenSparse bool)`（按 `phase` 封闭白名单）与 `sparseEligible(guard, frame)`（全部为包内纯函数，不改导出接口） |
| `internal/engine/settle.go` | 1) `maxSettleBudget` 由 `3s` 调为 `5s`；<br>2) `SettlePolicy` 新增 `SparseMaxWait time.Duration`、`SparsePollInterval time.Duration`、`SparseMaxSamples int`；<br>3) 更新 `DefaultSettlePolicies()` 中 `OpenApp` 及四档 `Act*` 的 `MaxBudget` 与近空配置，同步扩展 `validate()` 与 `Validate()`（含 `ActGesture` 破空后三帧余量校验）；<br>4) `sampleFrame` 增加 `sparse bool`、`sparseInteractive int`；`settleRun` 增加 `normalSamples`、`sparseSamples`、`inSparse`、`sparseEntered`、`sparseExhausted`、`lastPairEqual`、`lastPairSpan`、`imageAt`；<br>5) 保持 5 参 `settleCapture` 作为薄包装转调 `settleCaptureWithGuard`（不破坏既有单测签名）；`settleUntilStable` 接入两阶段近空续采（单次近空期、破空置 `sparseExhausted=true`、到期先置 `normalSamples` 再判断静态提前收口）与 `imageAt+gap+lastTook` 护栏；`acceptSettleFrame` 同步递增 `run.samples++` 与 `run.normalSamples++` 并以 `run.normalSamples >= policy.MinSamples` 判稳；<br>6) `logSettle` 在 `run.sparseEntered` 时附白名单键 `sparse_samples`、`sparse_resolved` |
| `internal/engine/capture.go` | `captureAndPublishWithSettle` 增内部选项或重载接收 `sparsePrev *observationState` 与 `allowOpenSparse bool`（普通 `act` 传 `obs`；`text_partial`/`focus_unconfirmed` 仅作近空守卫基线、保持 `previousObs=nil` 不发 `tree_change`/`visual_change`）；读图成功（`attempt.read == true`）写入 `run.imageAt = attempt.source.CapturedAt`；`captureSettledTree` 保持签名不变、入口强制 `run.inSparse=false, run.sparseExhausted=true`，刷新帧按 `run.sparseEntered` 保真计算 `frame.sparse`，`allowRelax` 改为 `run.normalSamples+1 <= policy.MaxSamples && run.samples+1 <= maxTotal` |
| `internal/engine/app.go` | `appPostObservation(work, op, allowSparse bool)` 仅在 `finishAppExecuted`（L398）传 `allowSparse=true`，在 `finishAppUncertainWorkAfter`（L440）传 `allowSparse=false`，避免 `app.open` 归属失败/不确定分支在空虚拟屏上空等 `2.8 s` |
| `internal/engine/act.go` 与 `internal/engine/text_partial.go` | `finishPartialText` / `deliverTextPartialObservation` 与 `finishTextFocusUnconfirmed` 透传已认领的 `obs` 作为近空守卫基线（保持 `previousObs=nil` 与既有 `tree_change`/`visual_change` 省略语义；原有 4 参 `deliverTextPartialObservation` 保留薄包装转调或同步调整 `settle_tiers_test.go:242`） |
| `internal/eventlog/log.go` 与 `log_test.go` | `allowedKeys` 新增 `"sparse_samples"`（int）与 `"sparse_resolved"`（bool）两个白名单诊断键并补充单测（与 `settle.go` 发出代码同步骤落地以通过 `TestRepoWhitelistClean` 僵尸键门禁） |
| `internal/engine/*_test.go` | 新增 `settle_sparse_test.go` 覆盖 §8.1 全部用例与反向对照；更新 `settle_test.go`（`maxSettleBudget` 校验边界、`TestDefaultSettlePoliciesLeaveCaptureMargin` 增破空余量断言）、`settle_tiers_test.go`（适配 `deliverTextPartialObservation` 或保留兼容校验）、`settle_start_virtual_test.go`（`OpenApp` 新默认值）、`observation_continuity_integration_test.go`（`continuationHarness` 清零 `Sparse*` 计时），以及调整 `engine_test.go:391` 中 `fakeDevice.captureLocked` 的 `CheckBox` 文案使其非空白码点 `>= 20`（保持 `0/1/2/3` 节点索引与 `"OK"` 按钮不变，避免 ~25 处普通 `app.open` 业务单测误触近空等待；近空单测在 `settle_sparse_test.go` 独立构造专用夹具） |
| `release/versions.json` 及生成产物 | 仅递增 `release_version`（`0.104.0 → 0.105.0`）、`android_version_code`（`110 → 111`）与 `source_commit`，**保持 `contract_version: 76` 不变**，运行 `./scripts/generate-version.ps1` 并用 `-Check` 校验 |
| `docs/{architecture.md,interface.md,release.md,benchmark.md,control-protocol.md,runbook.md}` | 同步 `0.105.0` / `versionCode 111`、收敛策略表（`MaxBudget`、`SparseMaxWait`、`SparsePollInterval`、`SparseMaxSamples`、近空判定与守卫规则）、`docs/interface.md` §`Observation 与 Quality` 中各档默认 `samples` 上限说明；提交前经独立只读文档审计至 `CLEAN` |

### 6.2 配置与取值

所有参数均为服务端固定策略（`engine.Config.Settle`），不暴露任何调用方请求字段：

| 策略 | 覆盖路径 | `InitialDelay` | `MinSamples` | `MaxSamples` | `MinDwell` | `MaxBudget` | `SparseMaxWait` | `SparsePollInterval` | `SparseMaxSamples` | 破空后余量 (`MaxBudget - SparseMaxWait`) | 默认 `samples` 硬上限（无图 / 有图刷新） |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| **`OpenApp`** | `open_app`/`app.open` | `150ms` | `2` | `5` | `300ms` | **`4500ms`**（原 `3000ms`） | **`2800ms`** | **`400ms`** | **`7`** | `1700ms`（净抓帧余量 `1400ms`） | `≤ 12`（无图） |
| **`Act`** | `tap`/`long_press`/`double_tap`/`pinch`/`text(auto_submit=true)`/导航与命令键/组合键 | `200ms` | `2` | `4` | `260ms` | **`3500ms`**（原 `2200ms`） | **`1800ms`** | **`350ms`** | **`6`** | `1700ms`（净抓帧余量 `1440ms`） | `≤ 10` / `≤ 11` |
| **`ActGesture`** | `scroll`/`swipe` | `500ms` | `2` | `4` | `175ms` | **`3800ms`**（原 `2500ms`） | **`2100ms`** | **`350ms`** | **`5`** | `1700ms`（三帧净余量 `1350ms`） | `≤ 9` / `≤ 10` |
| **`ActTextWrite`** | `text(auto_submit 省略或 false)`、`text` 部分结果回退 | `80ms` | `2` | `3` | `200ms` | **`2600ms`**（原 `1400ms`） | **`1200ms`** | **`300ms`** | **`4`** | `1400ms`（净抓帧余量 `1200ms`） | `≤ 7` / `≤ 8` |
| **`ActKeyEdit`** | 编辑/光标/方向/剪贴板/字母数字单键及 `SHIFT` 组合 | `80ms` | `2` | `3` | `200ms` | **`2600ms`**（原 `1400ms`） | **`1200ms`** | **`300ms`** | **`4`** | `1400ms`（净抓帧余量 `1200ms`） | `≤ 7` / `≤ 8` |
| `AppAction` | `app.claim`/`app.handoff`/`app.close`/`app.kill` | `0ms` | `2` | `5` | `400ms` | `2000ms` | `0` | `0` | `0` | — | `≤ 5` |
| `Start` | 主屏 `start` | `0ms` | `2` | `4` | `300ms` | `1500ms` | `0` | `0` | `0` | — | `≤ 4` |
| `StartVirtual` | 虚拟屏 `start` | `0ms` | `2` | `4` | `100ms` | `1500ms` | `0` | `0` | `0` | — | `≤ 4` |

**取值依据与静态校验规则**（进程启动时 `SettlePolicies.Validate()` 拒绝非法配置）：
- 全部启用档 `MaxBudget <= maxSettleBudget (5s)`，严格 `<=` 动作工作窗口（`50 s`）的 `10%`；
- `SparseMaxWait` 均按“现行 ~0.5 s 之后再提供约 `1.1–2.6 s` 破空窗口”设定，并在 `MaxBudget - SparseMaxWait` 留足 `>= 1.4 s`（扣除 `MinDwell` 后净抓帧余量 `>= 1.0 s`，`ActGesture` 扣除 `2×MinDwell` 后净余量 `>= 1.0 s`）；
- `SparseMaxSamples` 按 `ceil((SparseMaxWait - InitialDelay) / SparsePollInterval)` 略留余量设定，防止快机上帧上限早于 `SparseMaxWait` 触发；
- `validate()` 新增硬校验：
  - `SparseMaxWait >= 0`、`SparsePollInterval >= 0`、`SparseMaxSamples >= 0`；
  - `SparseMaxWait == 0` 时要求 `SparsePollInterval == 0 && SparseMaxSamples == 0`；
  - `SparseMaxWait > 0` 时要求 `SparseMaxSamples >= 1`、`SparseMaxWait > InitialDelay`、`SparseMaxWait + (MinSamples-1)*MinDwell < MaxBudget`；
  - `ActGesture` 启用近空时另要求 `MaxBudget - (SparseMaxWait + 2*MinDwell) >= 1s`；
- 兼容单测零值构造：在单元测试构造未填 `Sparse*` 字段的 `SettlePolicy` 时，三项均为 `0`，保持 100% 既有单测语义。

### 6.3 日志与可观测性

- 复用 `observation.settle`（Debug 级，[settle.go](../../../internal/engine/settle.go#L699-L710)）既有 6 键（`operation_id`、`phase`、`samples`、`stable`、`stop_reason`、`ms`）。
- 仅在本次收敛**实际进入过近空期**（`run.sparseEntered == true`）时追加两项白名单键：
  - `sparse_samples`（`int`）：近空续采读取帧数；
  - `sparse_resolved`（`bool`）：最终发布的帧是否已脱离近空（`!run.frame.sparse`）。
- **事实边界**：上述两键只进内部白名单 JSONL 日志，绝不进入 `/api/*` 响应、MCP 文本或账本，绝不记录任何节点文字、包名或坐标。未触发近空期的 90%+ 常规调用日志字节零增长。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 1） | 不变：全部近空判定与续采循环位于 `internal/engine`，不新增设备通路 |
| STOP 不等待（硬约束 2） | 保持：`pauseInterruptible` 与每次采样前后均检查 `workRevoked`/`ctx.Err()`，STOP 立即返回 `CodeStopped` 且零发布 |
| 单向消费与条件提交（硬约束 3/4） | 不变：采样期间仅调用只读 `Preview`，绝不推进 `Builder` 连续性或提前提交；最终仍走单一 `publishTreeAttempt` 提交门禁 |
| 状态锁短小（硬约束 5） | 不变：全部采样、精简投影、统计与等待均在 `e.mu` 锁外执行 |
| 事实分层（硬约束 8） | 保持：`outcome`、`quality`、`tree_change`、`visual_change`、`effect` 各表其职；不将近空状态伪造为 `unstable` 或动作失败 |
| 日志白名单（硬约束 10） | 保持：仅增 `sparse_samples`（int）与 `sparse_resolved`（bool）两个白名单键 |
| 单一版本源（硬约束 13） | 保持：仅改 `release/versions.json` 并脚本生成常量，校验双清单 |
| 工作窗口与 `ImageMaxSpan` | 保持：全部 `MaxBudget <= 5s`（`<= 10%` 动作窗口）；带图刷新段关闭近空并显式受 `ImageMaxSpan (3s)` 封顶；`actionable_until` 从最终帧 `CapturedAt` 起算 |

### 6.5 契约与文档影响

- **契约零破坏**：不改变 `/api/*` 请求/响应结构、错误码、枚举或 MCP 14 工具目录（`contract_version` 保持 `76`，工具目录指纹保持 `c188d9ab79cf7c2a58006f2f7402e109ae7dc103bbf72b943767dc325e886ce4`）。
- **需同步修订的正式文档**：
  - `docs/architecture.md`：更新 §4 收敛采样策略正文与策略表（新增 `MaxBudget`、`SparseMaxWait`、`SparsePollInterval`、`SparseMaxSamples`、近空判据与守卫规则、带图刷新护栏）及版本基线 `0.105.0` / `versionCode 111`；
  - `docs/interface.md`：更新 `Observation 与 Quality` 中 `samples` 的各档默认上限说明及 `/health` 示例中的 `release_version`；
  - `docs/{release.md,benchmark.md,control-protocol.md,runbook.md}`：同步 `release_version: 0.105.0`、`android_version_code: 111` 与 `docs/release.md` 表格中的 `source_commit`（`contract_version` 仍为 `76`）。
- 涉及 `docs/` 的实现提交前须通过 AGENTS.md 第 15 条独立只读文档审计至 `CLEAN`。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. `app.open` 冷启动或窗口重建后，应用在 `0.5–2.8 s` 内停留在空白启动窗、闪屏空壳、空 `WebView` 或仅含顶栏返回键的近空树后才回填内容；
2. 各类 `act`（`tap`、`long_press`、`double_tap`、`pinch`、`text`、`key`、`scroll`、`swipe` 及 `focus_unconfirmed` 误跳页）触发的新页切换、搜索提交或异步网络加载，在 `0.5–2.1 s` 内先落入 A/B 近空壳随后渲染出真实内容；
3. 上述场景同时请求 `act(image=true)` 时，截图改为在内容破空并稳定后拍摄，避免向模型发送加载白屏图；
4. 过渡期间缓慢多步变化的近空帧不再因原 `MaxSamples=3–5` 提前退出而浪费剩余 `MaxBudget`。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| **超过 `SparseMaxWait` 的长冷启动 / 开屏广告 / 极慢弱网**（如 `app.open` 超过 `2.8 s`、`act` 超过 `1.8–2.1 s` 仍为空） | 为防止把正常调用拖成十几秒假死，服务端必须有界退出；此类慢加载仍须由调用方按需用 `wait_for` 或 `observe(wait_ms)` 接力 |
| **富占位骨架屏或文字丰富的加载页**（`textRunes >= 20` 或 `interactive >= 4`，如带完整底栏 + 顶栏 + 多张占位卡片） | 仅靠无障碍树结构无法将“占位骨架”与“真实简洁页”可靠区分；需要业务目标条件时应使用 `act(wait_for)` 或 `wait_for` |
| **无动作触发的页面自发刷新或延迟弹窗** | 后置收敛只覆盖本次动作之后的有界窗口，无法预知收敛结束之后才发生的异步变化 |
| **首次跳入真实纯自绘页（Canvas 游戏、相机预览、全屏无控件视频）或极简空白列表页** | 首次进入（富页→近空或 `app.open`）会付出一次 `SparseMaxWait` 上限延迟后才返回（但末两帧静止会提前收口，且后续同页内操作不再重复触发） |
| **应用永不向 Android Accessibility 暴露节点的自定义引擎界面** | 树本身永远为空，服务端续采无法“等出”不存在的无障碍节点，须由调用方结合 `snap` 读图 |

### 7.3 成本

- **正常富内容页（90%+ 调用）**：额外墙钟 `0 ms`、额外设备读取 `0` 次、额外日志 `0` 字节；每帧仅多一次对 `compact` 树的内存投影与早停统计（微秒级 CPU）。
- **命中近空并破空的调用**：省去整轮 LLM 推理与一次 `observe(wait_ms=500)`；设备端多做 `1–7` 次纯树采集（不额外读图），墙钟视页面实际渲染时刻增加 `0.35–2.8 s`。
- **首次进入真正纯自绘/极简页**：单次调用增加约 `1.2–2.8 s`（到 `SparseMaxWait` 即收口，不耗满 `MaxBudget`）与 `4–7` 次纯树采集；同页后续原地操作零增量。

---

## 8. 验证计划

### 8.1 单元测试（`internal/engine`、`internal/eventlog`）

| 用例 | 期望 |
| --- | --- |
| `TestSparseStatsOfCompactTree` | 空根（A）、仅 `context` 包装、`context` 含可见子孙、离屏 `GeometryUnknown`、受保护 `input`（不计 `Value` 码点但计 `interactive=1`）、空白符不计码点，以及边界值 `19 字/3 交互` 命中、`20 字` 或 `4 交互` 不命中 |
| `TestSettleOpenAppSparseBreaksOutAndConverges`（**反向对照**） | `app.open` 序列 `[空根, 空根, 空根, 富页, 富页]`：启用近空续采时等待至富页并 2 帧收敛返回富页（`stable=true, samples=5`）；**去掉近空续采（`SparseMaxWait=0`）时在第 2 帧空根即提前判稳，用例必红** |
| `TestSettleActAllTiersSparseContinuation` | 覆盖全部 4 档 `Act`、`ActGesture`、`ActTextWrite`、`ActKeyEdit`（含 `text_partial` 回退与 `focus_unconfirmed`）：从富页跳入 `[近空, 近空, 富页, 富页]` 均能破空后收敛返回富页，且不改变 `text_partial`/`focus_unconfirmed` 省略 `tree_change`/`visual_change` 契约 |
| `TestSettleActDelayedSparseEntry` | 序列 `[旧富页, 空壳, 空壳, 新富页, 新富页]`：第 2 帧迟发进入近空期、第 4 帧破空、第 5 帧收敛 |
| `TestSettleActSparseTransitionGuard` | 1) 原极简页写字/点按（`prevSparse=true, fg 未变, curInteractive>=1`）不触发续采，2 帧即出；2) 纯自绘页反复点按（`prevInteractive==0, curInteractive==0`）不触发续采；3) 原有交互控件归零（`prevInteractive>0 -> 0`）触发续采；4) 跨包/跨任务落入近空触发续采；5) 动作后回到 `fg=none` 合法空屏不触发续采 |
| `TestSettleSparseExpiryEarlyExitWhenStatic` | 持续静态空页到达 `SparseMaxWait` 后，因末两帧已全等且跨度 `>= MinDwell`，立即以 `stable/stable` 退出，总耗时显著低于 `MaxBudget`（不空烧破空余量） |
| `TestSettleSparseExpiryContinuesWhenSlowSingleFrameOrChanging` | 1) 慢机仅采 1 帧即超 `SparseMaxWait` 时不以 `samples=1` 提前放弃，转入常规段完成第 2 帧；2) 到期时末两帧仍在变化则转入常规段直至收敛或 `MaxBudget` |
| `TestSettleSparseBreakoutResetsNormalSamplesAndGestureWindow` | 近空期采满 `SparseMaxSamples-1` 帧后破空，常规段仍享有完整 `MaxSamples` 帧完成多帧动画收敛（并验证 `MinSamples > 2` 时破空段仍需完整 `MinSamples` 帧才判稳）；破空后再次出现近空帧不会重入近空期（`19 字 ↔ 21 字` 临界抖动受 `MaxSamples` 封顶）；`ActGesture` 破空后仅用破空后连续三帧做位移证明，不混入近空帧且带图刷新 `allowRelax` 按 `normalSamples` 判定 |
| `TestSettleSparseStopInterruptsImmediately` | 近空 `SparsePollInterval` 睡眠期间收到 `STOP`/`End`，瞬时返回 `CodeStopped`、零后续抓树、零观察发布 |
| `TestSettleSparseImagePathReadsAfterBreakoutAndHonorsImageMaxSpan` | `act(image=true)` 在破空并收敛后才调 `CaptureImage`；读图后刷新帧即使变为近空也绝不重入近空期；迟发近空后静态提前收口再遇变化刷新帧仍有正常常规帧额；慢刷新受 `imageAt + gap + lastTook <= ImageMaxSpan (3s)` 护栏截断不触发 `image_stale` |
| `TestSettleSparseNotAppliedToExcludedPaths` | `Start`、`StartVirtual`、`AppAction`（含 `AppAction` 零值回退至 `Act` 策略时的 `claim`/`handoff`/`close`/`kill`）、`app.open` 的 `uncertain` 归属失败分支（`launchStayedOnPrimary`、`launchMovedElsewhere`、`verifyForeground==false`）、`observe`、`wait_for(stable=true)`、`act(wait_for=...)` 均不触发近空续采 |
| `TestSettlePolicyValidationAndDefaults` | `maxSettleBudget=5s` 上限校验（`5s` 合法、`6s` 拒绝）；非法 `Sparse*` 组合拒绝；`DefaultSettlePolicies()` 各启用档破空后净余量 `>= 1s`（`ActGesture` 三帧净余量 `>= 1s`）且 `<= 10%` 工作窗口 |
| `TestSettleSparseEventLogWhitelist` | 正常页 `observation.settle` 不含 `sparse_*` 键；进入近空期时在破空成功（`sparse_resolved=true`）、到期静态收口（`sparse_resolved=false`）、到期转常规仍空根（`sparse_resolved=false`）及静态空根叠加 `image=true` 刷新仍空根（`sparse_resolved=false`）全部路径上均准确记录 `sparse_samples` 与 `sparse_resolved`，且日志不含任何正文 |

（按 [AGENTS.md](../../../AGENTS.md) 第 25 条，所有计时/到期/护栏单测均采用短时限测试策略或 `testing/synctest` 可控时钟，避免拖慢 `scripts/test-engine.ps1` `G5e` 分组与真实定时器抖动。）

全量回归由主代理在代码与文档收敛后集中执行：`./scripts/generate-version.ps1 -Check`、`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`、`go vet ./...`、`./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`./android-control/test.ps1`。

### 8.2 实机/系统级与发布交付（默认三项范围）

按 [AGENTS.md](../../../AGENTS.md) 第 19 条与第 26 条执行完整三项发布交付（依赖 Agent 的配置与重连由用户处理，独立于发布验收；如无真机连接或用户调整范围则如实标明未执行与原因）：

1. **产物构建与手机覆盖安装**：
   - 在干净已提交工作树执行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`；
   - 同签名覆盖安装 `build/release/control.apk`（保留 App 私有数据），启动控制 App 并确认 `/health` 返回 `release_version="0.105.0"`、`contract_version="76"` 及 `status` 正常。
2. **最小实机闭环（覆盖变更行为）**：
   - **冷启动 / 近空破空验证**：在虚拟屏执行 `app.open` 打开典型联网/重初始化应用，检查返回首份观察是否直接获得非空内容页，并从导出白名单日志核对 `observation.settle` 的 `samples`、`sparse_samples`、`sparse_resolved`、`ms`；
   - **动作跳转与带图验证**：执行跳转型 `act`（含无图与 `image=true`），核对不返回加载白屏且不触发 `image_stale`；
   - **快路径无回退对照**：对本地已就绪页（如系统设置内同页点击与文字写入）核对仍以 `samples=2`、`sparse_samples` 缺席、无额外延迟收敛；
   - **防误伤与 `wait_for` 独立性对照**：确认虚拟屏 `start` 空屏快速返回、`act(wait_for=...)` 与独立 `wait_for` 行为不变。
3. **Windows 独立探针替换与验证**：
   - 同一源码提交执行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly`，替换 `build/mcp-probe.exe`；
   - 核对目标手机与双端口 `adb forward` 归属后，读取对应测试密钥环境变量生成仓库外临时配置（用后删除），使用新探针独立验证手机 HTTP MCP 全套 smoke（目录指纹、版本与三协议兼容、核心工具闭环）。

### 8.3 记录

实现并验收完成后，在归档提交中写入 `maintenance/verification/settle-sparse-continuation.md`，分别记录已实现、已单测、已实测，以及磁盘替换、独立探针验证与依赖方切换边界。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 近空定义范围 | A（纯空树）+ B（`compact` 树 `textRunes < 20 && interactive < 4`，跳过 `root`/`context`/离屏未知几何） |
| 适用动作范围 | `app.open` + 全部 4 档 `act`（`Act`、`ActGesture`、`ActTextWrite`、`ActKeyEdit`，含 `text_partial` 回退与 `focus_unconfirmed`） |
| 排除路径 | `start`/`StartVirtual`、`app.claim`/`handoff`/`close`/`kill`、`observe`、独立 `wait_for`、`act(wait_for=...)`、`shell`、重验零派发交付 |
| 预算与参数方案 | `maxSettleBudget` 提至 `5s`；近空续采严格收在各档拉长后的 `MaxBudget` 内，拆分为 `SparseMaxWait` + 破空后余量；具体数值按 §6.2 落地 |
| `quality` 与对外标记 | 保持既有 `Quality` 三字段与枚举不变（`samples` 如实计总有效帧）；**不新增对外结果标记**，仅在 `eventlog` 记录白名单键 `sparse_samples`/`sparse_resolved` |
| 契约版本策略 | `contract_version` 保持 `76`，工具目录指纹不变；仅递增 `release_version`（`0.105.0`）与 `android_version_code`（`111`） |

### 9.2 未决

无（本提案确认前所有设计、范围、阈值与发布边界均已关闭；实机落地后若白名单日志显示某档 `SparseMaxWait` 或 `SparsePollInterval` 需二次校准，按常规策略调参另行处理，不构成当前悬空项）。

---

## 10. 实施顺序

1. **近空判定纯函数**：
   - 新增 `internal/engine/settle_sparse.go` 实现 `sparseStatsOf`、`newSettleSparseGuard`（`phase` 封闭白名单）与 `sparseEligible`，并补充纯函数单测 `TestSparseStatsOfCompactTree`。
2. **先红复现与反向对照用例**：
   - 在 `internal/engine/settle_sparse_test.go` 编写 `app.open` 与 `act` 近空壳过早判稳复现用例，确认修改实现前用例稳定变红。
3. **引擎两阶段收敛、调用点与日志白名单同步落地**：
   - 同步修改 `internal/eventlog/log.go`（注册 `sparse_samples`、`sparse_resolved` 及补 `log_test.go`）与 `internal/engine/{settle.go,capture.go,app.go,act.go,text_partial.go}`（避免单改 `log.go` 触发 `TestRepoWhitelistClean` 僵尸键门禁），接入近空续采、策略校验与带图 `ImageMaxSpan` 护栏；
   - 补齐 §8.1 全部单测并同步受影响的默认策略与夹具测试，验证复现用例由红转绿且 `internal/eventlog` 与 `internal/engine` 定向测试全绿。
4. **版本源与正式文档同步**：
   - 修改 `release/versions.json`（`0.105.0 / 76 / 111`）并运行 `./scripts/generate-version.ps1`；
   - 同步修订 `docs/{architecture.md,interface.md,release.md,benchmark.md,control-protocol.md,runbook.md}`。
5. **主代理全量验证与独立只读文档审计**：
   - 集中执行 `generate-version -Check`、`linux/arm64` 构建、`go vet`、`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`；
   - 发起独立只读文档审计 subagent 审核本次涉及的 `docs/`，收敛至 `CLEAN`。
6. **实现提交**：
   - 提交代码、生成产物与正式文档（此时本提案保持 `提案，未实现`）。
7. **发布交付三件套（基于干净实现提交）**：
   - 构建并核验 `build/release/manifest.json`，同签名覆盖安装 `control.apk`（保留私有数据）；
   - 执行 §8.2 最小实机闭环并采集白名单日志证据；
   - 构建并核验 `build/host-tools-manifest.json`，替换 Windows `build/mcp-probe.exe` 并经双端口转发独立验证手机 HTTP MCP（依赖 Agent 重连由用户处理）。
8. **提案归档提交**：
   - 将本提案移入 `maintenance/proposals/implemented/`，重写相对链接并检查无断链，补写头部实现 hash 与 §11，写入 `maintenance/verification/settle-sparse-continuation.md` 并视实机结果更新 `maintenance/status.md`，独立提交。

---

## 11. 实现结果

实现提交：`0a5e260b419155c819393bdd9e13a4f3cfbcbc0c`。实现与验证记录：[近空树条件续采及 0.105.0 交付](../../verification/settle-sparse-continuation.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1–§4.2 近空判据与守卫 | 新增 `internal/engine/settle_sparse.go`，实现 `sparseMaxTextRunes=20`、`sparseMaxInteractive=4`、`sparseStatsOf`、`newSettleSparseGuard`（`phase` 封闭白名单）与 `sparseEligible` |
| §4.3、§5、§6.1–§6.2 两阶段收敛与预算表 | `internal/engine/settle.go` 将 `maxSettleBudget` 调至 `5s`，更新 `OpenApp` 及全部 4 档 `Act*` 默认预算与 `Sparse*` 配置及 `validate()`/`Validate()` 硬校验；保留 5 参 `settleCapture` 薄包装；落地 `acceptSettleFrame` 双计数判稳、单次近空期封闭重入、到期静态提前收口、`imageAt+gap+lastTook > ImageMaxSpan` 护栏与 `run.sparseEntered` 驱动的 `needSparse` 保真 |
| §6.1 调用点分离与带图护栏 | `internal/engine/capture.go` 新增 `captureAndPublishWithOptions` 分离 `previousObs` 与 `sparsePrev`/`allowOpenSparse`、读图后写入 `run.imageAt` 并在 `captureSettledTree` 入口强制封闭近空且按双上限判定 `allowRelax`；`internal/engine/app.go` 仅 `finishAppExecuted` 传 `allowSparse=true`、`finishAppUncertainWorkAfter` 传 `false`；`internal/engine/act.go` 与 `text_partial.go` 向 `text_partial` 回退与 `focus_unconfirmed` 透传动作前 `obs` 作近空守卫基线同时保持 `previousObs=nil` |
| §6.3 白名单日志 | `internal/eventlog/{log.go,log_test.go}` 与 `internal/engine/settle.go` 同步落地 `sparse_samples`（int）与 `sparse_resolved`（bool），通过 `TestRepoWhitelistClean` |
| §6.5、§8.1 版本、正式文档与全量回归 | `release/versions.json` 更新至 `0.105.0` / 契约 `76` / `versionCode 111` / `source_commit 091f5e6` 并生成常量；同步 6 份正式文档经独立只读审计修正 3 处后 `CLEAN`；新增 `internal/engine/settle_sparse_test.go`（先红后绿）并适配既有策略与夹具测试，全量测试全绿 |
| §8.2 发布交付三件套 | 同提交 `0a5e260` 构建并核验双清单，OnePlus PKR110 保数据同签名覆盖安装，实机闭环及白名单日志核验与 Windows 新 `build/mcp-probe.exe` 独立 HTTP MCP 验证全部通过 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `internal/engine/settle_tiers_test.go` | 未修改：在 `text_partial.go` 保留了原 4 参 `deliverTextPartialObservation` 薄包装并新增内部 `deliverTextPartialObservationWithPrev`，既有调用完全兼容 |
| 提案审阅与正式文档审计处置 | 提案初审 13 项（B1–B2、M1–M4、m1–m4、S1–S3）全部采纳并于二轮复检收敛为 `CLEAN`；正式文档审计在 `docs/architecture.md:272-274` 指出遗漏 `IsChain()`、首张刷新帧与后续 `settleUntilStable` 的 `ImageMaxSpan` 时机区分及 `maxTotal` 变量名 3 项偏差，全部采纳修正后复检 `CLEAN` |
| 实机覆盖边界 | OnePlus PKR110 实机实测了冷启动 `app.open` 两例真实近空续采破空（`com.oppo.store` 与 `com.coloros.alarmclock` 均在白名单日志记录 `sparse_samples` 与 `sparse_resolved=true` 并直接返回完整内容树）、快路径对照、`act(image=true)` 无 `image_stale`、`start` 与 `wait_for`/`act(wait_for)` 排除路径及独立探针验收；`act` 触发近空破空、`focus_unconfirmed`、`text_partial` 回退、近空到期静态收口、STOP 瞬时中断与慢刷新撞 `ImageMaxSpan` 护栏由 Go 单元测试覆盖，未在真机人工构造故障注入 |
| 依赖方切换 | 按 AGENTS.md 第 19 条，外部 Agent 宿主的配置与重连由用户自行处理（契约保持 `76`、目录指纹未变） |

---

## 附：本提案不改变的事项

- `O` 的公开状态机（`ready`/`claimed`/`retired`/`expired`）与单向消费语义、`P` 的幂等重放语义。
- 单一普通工作位与只读 FIFO 队列规则（仅 `app.find`/`app.list`/`snap`/`watch` 可排队）。
- `act` 的认领前静态规划、认领后 Tier 1–5 重验、零派发重锚、`warnings`、`outcome` 三/四态与 `scroll` `effect` 语义。
- `act(wait_for=...)` 与独立 `wait_for` 的查询语法、三态条件、`WaitPolicy` 与终帧复用规则。
- `Observation` 的公开字段集合、`tree v8` / `result v4` 语法、`tree_change` / `visual_change` 口径、多基线池 `(12, 10, 5) @ 80%` 与 6 阶段保号。
- `contract_version`（保持 `76`）、MCP 14 工具目录与 SHA-256 指纹、控制同步协议、独立 STOP 与固定制品 `u2.jar`/`applist.dex`。
