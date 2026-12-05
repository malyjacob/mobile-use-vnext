# 提案：放宽 act 文本重验身份判据并按动作分流延后收敛首帧

状态：已实现（实现提交 `a0d8a8ec281d5c11c7f0755609c161afe3140a24`，2026-12-05）。
基线提交：`915dc06bf644be7e3c9fffe55cd1f8b511a28b15`（分支 `master`，`2026-12-05`）。
适用范围：`act` 工具的零派发实时重验阶段（`phase=revalidate`，含 `text` ref/坐标与可重绑路径）以及后置观察收敛采样阶段（`act` 与 `app.claim`/`app.handoff`/`app.close`/`app.kill`）；不改变 `start`、`open_app`/`app.open`、`observe`、`snap`、`wait_for` 与 `shell`。
影响范围：`release/versions.json` 及版本生成脚本产物、`internal/engine/{act.go,act_revalidation_policy.go,act_recovery.go,act_rejection_diagnostics.go,act_target_shared.go,point.go,settle.go,capture.go,engine.go,text_partial.go}`、`internal/engine/*_test.go`、`README.md`、`docs/{interface.md,architecture.md,integration.md,mcp.md,client.md,control-protocol.md,quickstart.md,release.md,runbook.md}`、`maintenance/verification/` 与发布产物。
契约（`/api/*` 字段与 `contract_version`）：不新增或删除 `/api/*` 请求/响应字段、错误码、`error.details` 白名单键、`reason` 枚举或 MCP 13 工具 schema；由于默认重验行为、后置采样窗口与 `auto_recovery.attempts` 取值规则变化（`attempts` 从“固定 `2`”修订为允许 Attempt 1 直接重锚的“`1` 或 `2`”，既有 `protocol`/`client`/`mcp` 解码与 `result v4` 投影已原生兼容 `Attempts >= 1`），发版时按 [单一版本源](../../../release/versions.json) 同步递增 `release_version`（`0.51.0 → 0.52.0`）、共同 `contract_version`（`40 → 41`）与 `android_version_code`（`53 → 54`）。

实现与验证记录：[act-revalidation-relaxation-and-settle-timing.md](../../verification/act-revalidation-relaxation-and-settle-timing.md)。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/engine/{act.go,act_revalidation_policy.go,act_rebind.go,act_recovery.go,act_rejection_diagnostics.go,act_target_shared.go,tap_scope.go,point.go,settle.go,capture.go,engine.go,scroll.go,text_partial.go}`、`internal/android/device.go`、`internal/protocol/responses.go`、`README.md`、`docs/`）。

---

## 0. 摘要

当前 `act` 的**前置实时重验**与**后置两帧收敛采样**按两套失配的假设各自运转：前置重验的 `text` 主路径将可编辑框自身 `Text` 和不再必选的 `Clickable`/`LongClickable` 当作硬冲突，且把已到手第 1 帧可完成的纯内存重锚硬拖到睡完 `150 ms` 并重抓第 2 帧之后；后置收敛则对所有 `act` 动作（连同 `app.*`）套用同一套 `0 ms` 首帧、400ms/5 帧/2s 整屏比对，导致“转场还未起跳就抓首帧被迫多读第 3 帧”或“手势惯性期连抓 4–5 帧无效帧”。

本提案选定**双端对齐且守住安全底线的折中路线（R2）**：
1. **前置重验精准放宽与去空转**：`text` 主路径（含 ref 与坐标）放开可编辑目标自身 `Text`（不放开 `tap`/`long_press` 文案），同步放开 `text` 对 `Clickable`/`LongClickable` 的硬比较，并允许在 Attempt 1 已取得的合法 `fresh` 帧上先尝试纯内存 `rebindActTarget`（成功即以 `attempts=1` 派发，失败再保留 `150 ms` 瞬态复检与 Attempt 2 机会）。
2. **保留后置两帧对比架构，增加首帧延后并按动作分流 `SettlePolicy`**：在保持 `sampleDigestOf`、`quality` 与 `scroll` `effect=not_observed` / `visual=loading` 下游契约不变的前提下，为 `SettlePolicy` 新增可中断首帧延后 `InitialDelay`，将 `app.*` 拆回独立策略，并把 `act` 分为惯性手势型（`scroll`/`swipe`）、转场触发型（`tap`/`long_press`/`text(auto_submit=true)`/导航提交键）、纯写入型（`text(auto_submit=false)`）与轻量编辑键四档，各档 `MaxBudget` 按真机慢帧耗时留足宽余。

本提案明确**暂缓**对普通 `tap`/`long_press` 自身纯数字计数文案（如 `Refresh (2) → Refresh (3)`）及 `bubble` 子展示标签的放宽，并记录其现状矛盾与风险判据留待后续专题评估。

---

## 1. 问题

### 1.1 现象与代价

基于 `codex/act-stage-timing` 实验分支（提交 `1dcb344`–`23b07dd`）在 OnePlus PKR110（`0.51.0` / 契约 `40`、虚拟屏）上采集的真实分阶段耗时与 A/B 链路样本，当前实现存在两类可观测的无效空转与误拒摩擦：

1. **后置采样首帧时机固定为 `0 ms` + 全动作单档参数，制造大量无效取帧与等待**：
   - 计算器同页点按无图端到端中位数 `1,027.6 ms`（后置观察 `711.0 ms`，其中两次收敛取帧 `591.2 ms`、`settle_wait = 0`）；带图 `1,687.8 ms`（额外读图+复核+刷新取帧+编码共增 `657.1 ms`）。
   - 页面转场与弹窗类动作在第 1 帧抓得太早：设置“点开搜索”后第 1 帧在立即采集时经常处于过渡态，现行策略被迫等第 2、第 3 帧才稳定（首步耗时约 `1,344–1,353 ms`，其中 `settle_capture ~377–386 ms` + `settle_wait ~543–551 ms`）；关闭收敛直接单帧发布时（`~133 ms` 首帧），搜索→输入链首次直通率从 `6/6` 暴跌到 `1/6`（3 次刻意等待 `700 ms` 后再发同样被拒）。设置输入框 `long_press` 虽已按住 `700 ms`，返回后弹窗动画仍使 `4/4` 样本多跑第 3 帧（后置 `~934 ms`）。
   - 惯性手势在滑行期空转最多：`scroll(page)` 与 `swipe` 在 `Swipe` 返回后立即采首帧，首对相等率 `0/4`，被迫连续抓取 `4–5` 帧（抓帧 `683–697 ms` + 等待 `1,028–1,036 ms`，后置超 `1.7 s`），且仍有 `2/4` 因取满 5 帧退出而报 `unstable`。
   - 纯写入类 `text(auto_submit=false)` 在内部已做完聚焦验证与 `GetTextOnDisplay` 精确读回后，仍套用全量 `400 ms / 5 帧 / 2s` 整屏收敛，`2/4` 仍触发第 3 帧（后置 `~750 ms`）。
2. **前置重验把可编辑值与多余能力位当作硬冲突，且强制先白睡 `150 ms` + 重抓第 2 帧才重锚**：
   - 只要编辑器的输入文本或默认提示语在新旧帧间发生变化，主匹配第一关即判不兼容，必然先在 Attempt 1 失败 → 睡 `150 ms` → 重走 `ProbeDisplay`（`~112 ms`）+ `Capture`（`~130 ms`）抓第 2 帧 → Attempt 2 再失败一次后才进 `text_rebind`，或因缺少备用静态锚点而直接 `409 target_changed`（一次失败重试约耗 `600–654 ms`）。
   - 甚至在输入控件已经替换为满足 `text_rebind` / `container_rebind` 唯一锚点的同面板新控件时，Attempt 1 已握有完整合法 `fresh` 帧，却从不尝试纯内存重锚，硬性空转一轮 `~390 ms` 的等待与重复采集。

### 1.2 证据链

1. **节点身份、能力硬比对与拒绝诊断耦合路径**（`text` 与普通点击混用同一结构键）：
   - [sameStructureForAct](../../../internal/engine/act_revalidation_policy.go#L225-L290) 在第 259–263 行对 `Text`、`Description`、`Resource` 一律执行 `triMismatch => compatible = false`，第 274–285 行同时强校验 `Clickable`、`LongClickable`、`Scrollable`、`Checked`、`Password`、`Checkable` 与 `Enabled`；[sameNonCapabilityStructure](../../../internal/engine/act.go#L771-L806)（第 782–790 行校验 `Text`/`Description`/`Resource`/`Checked`/`Checkable`，第 794–804 行校验 `Clickable`/`LongClickable` 等能力位）、[hasCapabilityOnlyFreshNode](../../../internal/engine/act.go#L849-L895) / [probeTapTargetChangedError](../../../internal/engine/act.go#L897-L915) 及坐标路径 [pointTargetNodeCompatible](../../../internal/engine/point.go#L523-L553)（第 533 行）沿用同一严格结构判定。
   - 此外，拒绝后置诊断也直接硬编码严格匹配：[matchRejectedPublicTarget](../../../internal/engine/act_rejection_diagnostics.go#L84-L101) 第 95 行固定以零值 `tapFrameOptions{}` 复探目标，[changedStructureCandidate](../../../internal/engine/act_target_shared.go#L384-L415) 第 401 行固定调用严格 `sameStructure`。若只放宽主重验而不对齐这两处，则在可编辑框值变化叠加 `scope_blocked` 或 `lineage_changed` 时会丢失 `blocking_refs`/`candidates` 或 `changed_ref`。
   - 然而，同一包内的静态规划与写入校验早已解除 `text` 对点击能力的绑定：[framePublicTargetError](../../../internal/engine/act.go#L684-L697) 经 [isValidTextPublicTarget](../../../internal/engine/tap_scope.go#L2080-L2094) 校验 `RoleInput`、`Bounds`、`Enabled`、`Protected==false` 与 `ActionText`；[freshTextTargetSafe](../../../internal/engine/act.go#L759-L763) 校验 `Visible && Editable && HasEnabled && Enabled && HasPassword && !Password`；[dispatchText](../../../internal/engine/act.go#L1951-L1964) 在新帧已知获焦时直接跳过 focus tap；且 [actRebindTextLabels](../../../internal/engine/act_rebind.go#L372-L385)（第 373–375 行）明确注释 `// Editable Text is the field value.` 并刻意忽略可编辑节点的 `Text`。
2. **重验两轮循环、重绑定顺序与受影响既有单测**：
   - [Act](../../../internal/engine/act.go#L142-L199) 第 143–166 行对命中 [isTransientRevalidateError](../../../internal/engine/act.go#L20-L34) 的 7 类错误先等待 [actRevalidateRetryDelay](../../../internal/engine/act.go#L15)（`150 ms`）再重采第 2 帧；[rebindActTarget](../../../internal/engine/act.go#L181-L197) 被第 172 行 `else if attempt == actRevalidateMaxAttempts` 锁死在第 2 轮失败之后才执行。
   - 线协议校验 [ValidAutoRecovery](../../../internal/protocol/responses.go#L845-L862) 第 846 行已支持 `v.Attempts >= 1`，`internal/mcp` 的 `result_text_v4_test.go` 第 130 行也已覆盖 `attempts: 1` 的投影；当前把 `rebind` 写死为两轮的包括 [docs/interface.md](../../../docs/interface.md#L84-L87)、`docs/mcp.md#L203`，以及测试 [act_recovery_integration_test.go](../../../internal/engine/act_recovery_integration_test.go#L166-L174)（第 142、166–174、240–243、279、323、588、661 行，断言 `Attempts==2`、`probeCount==3`/`2` 及 `[transient_retry, *_rebind]` 顺序）与 [act_revalidate_transient_test.go](../../../internal/engine/act_revalidate_transient_test.go#L174)。
3. **后置收敛采样、下游耦合与既有测试夹具**：
   - [DefaultSettlePolicies](../../../internal/engine/settle.go#L45-L51) 仅提供 `Act`、`Start`、`OpenApp` 三项配置，且 [settlePolicy](../../../internal/engine/settle.go#L95-L111) 第 97–107 行把全部 `act` 动作及 `app.claim`/`app.handoff`/`app.close`/`app.kill` 全映射到 `e.cfg.Settle.Act`（`MinSamples: 2, MaxSamples: 5, MinDwell: 400ms, MaxBudget: 2s`）。
   - [settleCapture](../../../internal/engine/settle.go#L170-L186) 进入后无前置延迟即采第 1 帧，随后 [settleUntilStable](../../../internal/engine/settle.go#L193-L241) 第 200 行按 `gap = MinDwell - time.Since(run.frame.capture.CapturedAt)` 计算等待；而真机 [internal/android/device.go](../../../internal/android/device.go#L659-L662) 将 `CapturedAt` 记在**读取开始时刻**。当单次 `Capture` 自身耗时在真机上出现 `125–150 ms` 常规值乃至 `300–465 ms` 慢帧时，第 213 行预算预检 `time.Since(run.started) + gap + run.lastTook > policy.MaxBudget` 会按实测 `lastTook` 乘法放大，若 `MaxBudget` 没有留足富余，将直接退化成只采 1 帧（`samples=1, state=unknown, stop_reason=budget`）。
   - 下游契约强依赖两帧采样：`scroll` 的 [computeScrollEffect](../../../internal/engine/scroll.go#L2839-L2841) 规定只有 `quality.State == stable || unstable`（即 `samples >= 2`）才能成立 `effect=not_observed`；[visualLoading](../../../internal/observation/visual.go#L115-L121) 第 118–120 行用 `quality.State == unstable && StopReason != condition` 辅助判定无进度条的 `loading`。
   - `captureAndPublish`（[capture.go](../../../internal/engine/capture.go#L185-L205)）在 `policy.Enabled == true` 时先完成 `settleCapture`，再 `readImageForAcquisition`（以运行时 `SFID` 读图并复核显示），再经 [captureSettledTree](../../../internal/engine/capture.go#L1073-L1104) 读 1 帧刷新树（相等且满足 `MinSamples` 即结束，不等则在剩余 `MaxSamples`/`MaxBudget` 内继续 `settleUntilStable`）。之所以图与最终树不会越过 `ImageMaxSpan=3s`（[engine.go](../../../internal/engine/engine.go#L232)），是因为 `readImageForAcquisition` 位于 `settleCapture` 之后，且其后的刷新与剩余 `settleUntilStable` 总耗受 `MaxBudget <= 2.5s`（远低于 `3s`）封顶。
   - `text_partial.go`（[deliverTextPartialObservation](../../../internal/engine/text_partial.go#L24-L37)）在写后帧不可直接复用或 `wantImage=true` 时，当前硬编码调用 `"act"` 阶段重采，若按动作分流也应明确走“纯写入”策略；此外，`DefaultConfig` 上仅改写 `Settle.Act` 的既有测试夹具（[observation_continuity_integration_test.go](../../../internal/engine/observation_continuity_integration_test.go#L24)、[act_tap_scope_test.go](../../../internal/engine/act_tap_scope_test.go#L539)、[scroll_revalidate_test.go](../../../internal/engine/scroll_revalidate_test.go#L737)）也需随 `SettlePolicies` 分流同步校准。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“既然双帧收敛太慢，直接把普通 `act` 改成不比较的立即单帧，或者全局硬加固定 `400 ms` 单帧延迟”**。立即单帧已由真机对照证明会在点开搜索等转场链上暴跌（`6/6 → 1/6`）；全部取消两帧还会直接破坏 `scroll` 的 `effect=not_observed` 负证据与 `visual=loading` 判据；而全局统一固定延时则让不需要等的纯写入 `text` 与需要跨惯性期的 `scroll` 互相拖累。
2. **直觉陷阱 2：“因为 `Refresh (2) -> Refresh (3)` 夹具复现了文案自增误拒，就干脆对 `tap`/`long_press` 的自身 `Text` 也按数字骨架放宽”**。在 Android 控件树中，“确认支付 10 元 → 100 元”、“删除 1 项 → 5 项”与“刷新 (2) → (3)”具有完全相同的数字骨架特征；没有业务语义区分器时放宽普通点击按钮自身的 `Text` 数字骨架，将引入不可接受的误操作风险。本提案将其有意识暂缓，留存证据待后续决定。
3. **直觉陷阱 3：“按字面 `InitialDelay + (MinSamples-1)*MinDwell + 2*150ms` 把 `MaxBudget` 卡紧就能保证按时退出”**。由于 `CapturedAt` 记录的是 `Capture` **开始时间**，加上真机层级读取长尾（实测单帧可达 `465 ms`）、内核调度延迟及树摘要开销，真实经过时间恒长于字面等待。若 `MaxBudget` 卡得过紧，第 213 行预检会在慢帧后直接跳过第 2 帧，`scroll` 随即将原本“未滑出边界”的画面误退化为 `effect=unknown`。
4. **直觉陷阱 4：“只要允许 Attempt 1 跑 `rebindActTarget`，会不会像 `act-revalidation-auto-recovery-and-details` 所担忧的那样把 100ms 瞬态消失错换绑成别的控件？”**。注意 `text_rebind`（[act_rebind.go](../../../internal/engine/act_rebind.go#L149-L190)）与 `container_rebind`（[act_rebind.go](../../../internal/engine/act_rebind.go#L313-L357)）要求**全树/唯一父锚点严格唯一、且不采用动态数字文案，且仍通过完整安全区与全树 Tier-4 遮挡证明**；若原控件因短暂隐藏 100ms 而当前帧没有任何合格替代者，重锚本就会返回 `nil` 并继续按原路径进入 `150 ms` 瞬态等待与 Attempt 2；只有当**原位已确凿替换为满足唯一锚点的同语义替代控件**时，Attempt 1 重锚才会命中并省下无效的 `~390 ms` 复采。唯一的边界在于若短暂隐身期间同父下恰有另一个符合唯一条件的备用控件提前露出，可能优先触发重锚而非等待原 ref 回归；本提案在判据中限定 Attempt 1 仅在纯内存重锚成功得到合法 `tapFrame` 时才提前结案，重锚返回歧义/阻断/未命中时**不覆写 Attempt 1 的瞬态重试机会**。

---

## 2. 目标与非目标

### 本提案目标

1. **消除 `text` 动作主重验对可变值的假冲突**：让编辑器在输入值或 `Clickable`/`LongClickable` 合法翻转时直接通过 Tier 1–5 重验，不再被迫失败或拖进二次采集重锚。
2. **消除 Attempt 1 已可安全重锚时的 `150 ms` + 重抓空转**：在保持 `transient_retry` 对瞬态遮挡/消失有效的前提下，当 Attempt 1 已取得合法替代绑定时直接派发（`auto_recovery.attempts=1`）。
3. **保留后置两帧比较机制，通过 `InitialDelay` 与按动作分流的 `SettlePolicy` 减少无效采样帧数**：让转场动作与惯性手势跳过必定不等的起跳/滑行前段，让写后已确认与轻量编辑动作去掉无意义长等，同时完全保住 `scroll` `not_observed`、`visual=loading` 与 `app.*` 既有语义，并保证 `MaxBudget` 宽于理论耗时。

### 明确非目标（含暂缓项记录）

1. **暂缓普通 `tap`/`long_press` 自身数字计数文案放宽**：如 `Refresh (2) → Refresh (3)` 这类按钮自身 `Text`/`Description` 内的数字变更（与 `subtreeSkeletonMatch` 子树规则存在不一致），本提案**不修改**普通 `tap`/`long_press` 的自身 `Text`/`Description` 严格比对，保留防误点安全边界；待后续若有实际误拒统计与可接受的误受防线方案时再单独立项。
2. **暂缓 `bubble` 模式子展示节点标签放宽**：[revalidateBubbleTapFrame](../../../internal/engine/act.go#L1013-L1016) 对 `childPublic.Label` 的全等校验暂保持不变，因无独立 ID 的气泡卡片正靠子展示文案区分支项。
3. **不改动后置采样摘要算法 `sampleDigestOf`**：本提案保持 `L1/L2/L3` 两帧对比口径不变；是否需要把摘要粒度从全树 19 字段放宽至与重验结构键对齐，留待本轮收敛耗时与拒绝率效果观察后再行评估。
4. **不改变 `start`、`open_app`/`app.open`、`observe`、`snap`、`wait_for`、`shell` 与 raw `swipe` 起点规则**。
5. **不引入任何调用方请求参数（如 `settle_delay_ms`）**，所有策略由服务端固定持有。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持现行全字段 `sameStructureForAct`、Attempt 2 才重锚、全动作无 `InitialDelay` 的统一 `400ms/5帧/2s` 收敛 | 改动量为零 | `text` 编辑器改字继续误拒或绕道 600ms+；`scroll`/`swipe` 继续惯性期抓 4–5 帧（`>1.7s`）；搜索打开类转场仍常多跑第 3 帧 |
| **R2（选定）定向放宽 `text` 重验 + Attempt 1 优先纯内存重锚 + `InitialDelay` 与动作分流两帧收敛** | 1) `text` 主重验与坐标 `text` 忽略可编辑 `Text` 及 `Clickable`/`LongClickable`；<br>2) Attempt 1 失败且可重锚时先跑纯内存重锚（`attempts=1`），未命中仍走 `150ms` + Attempt 2；<br>3) `SettlePolicy` 增 `InitialDelay`，拆出 `AppAction`，`act` 分四档并保证宽 `MaxBudget` | 需同步 `README.md` 及相关 `docs/`（`attempts` 为 `1` 或 `2`、分层 `SettlePolicies` 与 `samples` 上限），递增 `contract_version`（`40→41`），调整相关既有测试 assertions/夹具 | 1) 若 `InitialDelay` 估偏小，转场仍落回 3 帧（不劣于现状）；<br>2) 若 `InitialDelay` 设过大，无动画页面平添固定等待；<br>3) 若 Attempt 1 短暂隐身期间同容器恰好露出唯一新替代框，会优先改绑而非等原节点回来 |
| **R3 取消两帧收敛改“延迟单帧” + 放宽全部 `tap` 文案数字骨架** | 取消普通 `act` 多帧比较，仅延迟后采单帧；同步放宽普通 `tap` 自身数字骨架与 `bubble` 子标签 | 破坏 `scroll` `not_observed` 与无进度条 `loading` 契约，需重构 `effect` 语义；且数字骨架放宽增加金额/数量按钮误点风险 | 慢转场若越过单点延迟直接交付过渡帧且无 2 帧纠偏；价格/次数变动按钮发生误接受 |

**选择理由**：选定 **R2**。R2 在不增加任何公开请求字段、不破坏 `scroll` 负证据与图片同刻约束的前提下，把已验证的矛盾逐一消除；R3 作为后续演进备选（仅当 R2 后实机显示无动画场景仍受“第 2 帧固定开销”主导、或统计表明普通按钮计数误拒率显著且能定义安全护栏时，再分别评估取消两帧或放宽局部数字文案）。

---

## 4. 判据

### 4.1 前置重验放宽与 Attempt 1 重锚判据

1. **进判据与不进判据的字段（`actMatchOptions` 仅对 `operation.Type == "text"` 启用）**：
   - 新增内部策略字段 `ignoreEditableText bool` 与 `ignoreTextTapCapabilities bool`（默认均为 `false`，即 `tap`/`long_press`/`scroll`/写后 `submit_ref` 保持 100% 现行严格逻辑）。
   - **当 `ignoreEditableText == true` 且目标节点满足 `oldNode.Editable && newNode.Editable`**：
     - [sameStructureForAct](../../../internal/engine/act_revalidation_policy.go#L225) 与 [sameNonCapabilityStructure](../../../internal/engine/act.go#L771) **忽略两者 `Text` 差异**（`TextSet`/`Text` 不作为不兼容依据，也不计为 `evidence`）；
     - `Description` 与 `Resource` 依然按严格 `compareOptional` 比对；
     - `Tier 4` 的 [tier4SelfEvidence](../../../internal/engine/act_revalidation_policy.go#L1239)（E1）与 `independentTargetContent` 对 `oldNode.Text == newNode.Text` **仅在两者 `Text` 确实未变且非空时才提供自身文本强证据**；若编辑器 `Text` 已变化，则目标必须依靠不变的 `Description`、全树唯一 `ResourceID`（E2）或祖先链/几何证明自身身份，**绝不把变化后的值当作强身份**。
   - **当 `ignoreTextTapCapabilities == true`（仅对 `operation.Type == "text"` 且非 `submit` 绑定，且同样限定 `oldNode.Editable && newNode.Editable`）**：
     - `sameStructureForAct` 与 `sameNonCapabilityStructure` 仅在双侧均为 `Editable` 时放开 `Clickable`、`LongClickable`（不因翻转而判为结构不兼容或 `capability_changed`；`Editable`、`Enabled`、`Password`、`Scrollable`、`Checked`、`Checkable` 仍严格比对）；**非可编辑节点（例如 `plan.carrierRaw` [act.go#L1579-L1582](../../../internal/engine/act.go#L1579-L1582)）绝对不启用此放宽**；
     - [hasCapabilityOnlyFreshNode](../../../internal/engine/act.go#L849-L895) 与 [probeTapTargetChangedError](../../../internal/engine/act.go#L897-L915) 透传同一 `actMatchOptions`，避免在 `text` 节点 `Clickable`/`Text` 与其它原因并存导致 `actProbeNone` 时误归因为 `capability_changed`；
     - 目标仍须通过后续的 [framePublicTargetError](../../../internal/engine/act.go#L684)（校验 `RoleInput`、`ActionText`、`Enabled`、`!Protected`、`Visible`、`Editable`）及 [collectTapScope](../../../internal/engine/tap_scope.go)（若需聚焦点击，仍须存在唯一安全落点与无遮挡证明）。
   - **坐标 `text` 路径一致**：[pointTargetNodeCompatible](../../../internal/engine/point.go#L523) 在 `operation.Type == "text"` 时向 `sameStructureForAct` 传递相同的 `text` 选项（仅当该命中节点双侧 `Editable == true` 时忽略自身 `Text` 与 `Clickable`/`LongClickable`，`Package`/`Class`/`Resource`/`Description`/`Editable`/`Enabled`/`!Password`/几何/坐标包含及防竞争拥有者守卫全部保留）。
   - **包装解绑与 `coextensive_child` 路径**：当 `text` 经静态 D1a“包装壳向下”或经 [resolveEditableTextTarget](../../../internal/engine/tap_scope.go#L2859) 的 `planCoextensiveTapChild` 委派产生 `plan.delegateRaw != nil` 时，走 [revalidateCoextensiveChildFrame](../../../internal/engine/act.go#L1088-L1171) 双重探测 `plan.targetRaw`（`execution=false`）与 `plan.delegateRaw`（`execution=true`）；两侧均由 `framePublicTargetError` 强制要求仍是合法 `RoleInput`，因此双侧均可安全应用同一 `text` `tapFrameOptions`，且外层祖先链继续走 `ancestorStructureKey`（不比对祖先 `Text` 与 `Clickable`）。
   - **拒绝后置诊断对齐**：[matchRejectedPublicTarget](../../../internal/engine/act_rejection_diagnostics.go#L84-L101) 对 `kind == "text"` 传递对应的 `text` `tapFrameOptions`（确保可编辑值变化但触发 `scope_blocked` 时仍保留 `blocking_refs` 与匹配 `candidates`）；[changedStructureCandidate](../../../internal/engine/act_target_shared.go#L384-L415) 与 [attachChangedRef](../../../internal/engine/act_target_shared.go#L292-L309) 透传操作对应的 `actMatchOptions`（确保 `text` 路径在 `lineage_changed` 时仍能定位 `changed_ref`）。

2. **Attempt 1 优先纯内存重锚与错误归属规则**：
   - 在 [Act](../../../internal/engine/act.go#L143-L199) 实时重验循环内：
     - 若 `attempt == 1` 主重验返回 `revalidateErr`（`CodeTargetChanged`），且满足 `canRebindActTarget(req.Operation.Type, originalRef, reason, tap)` 且 `fresh != nil`：先基于当前 `fresh` 帧尝试一次 `rebindActTarget`：
       - **若返回有效 `decision.Frame != nil`**：置 `tapFrame = decision.Frame`、**`tapFrame.rebound = true`**（保证 [dispatchText](../../../internal/engine/act.go#L1954-L1958) 对已获焦替换输入框走零点击快路径），停止重试，置 `AutoRecovery = {Strategy: decision.Strategy, Attempts: 1, OriginalRef: originalRef, RecoveredRef: decision.RecoveredRef}`，进入派发闸门 `commitActDispatch`；
       - **若 `rebindErr != nil && rebindErr.Code != protocol.CodeTargetChanged`**：表明 `rebindActTarget` 的守卫检测到 `STOP`（`CodeStopped`）、显示代次变化或前台切换（`CodeForegroundChanged`/`CodeForegroundUnknown`），立即以 `revalidateErr = rebindErr` 覆盖并 **`break` 终止循环**（绝不睡 `150 ms` 或开启 Attempt 2）；
       - **若未命中或仍为 `CodeTargetChanged`（`decision.Frame == nil` 且无非 `target_changed` 终结错）**：若 `decision.Attempted` 为真则先按顺序记入 `attempted`，**保留 Attempt 1 的原 `revalidateErr` 语义**（若原 `revalidateErr` 满足 `isTransientRevalidateError` 则继续睡 `150 ms` 复检第 2 帧；原错误不属瞬态则与现行一致立即退出）。
     - 若走到 `attempt == 2`：
       - 若 Attempt 2 主匹配通过：置 `AutoRecovery = {Strategy: "transient_retry", Attempts: 2, OriginalRef: originalRef, RecoveredRef: originalRef}`（纯坐标省略双 ref）；
       - 若 Attempt 2 主匹配仍失败且 `canRebindActTarget` 满足：在最新 `fresh2` 上再试一次 `rebindActTarget`（成功则置 `tapFrame.rebound = true` 与 `Attempts: 2`；失败且 `rebindErr != nil` 时以 `rebindErr` 覆盖 `revalidateErr`）；
       - 若 Attempt 2 最终以 `CodeStopped`/`CodeHierarchyFailed`/`CodeForegroundChanged` 等非 `CodeTargetChanged` 退出，按该终结错误返回且不构造 `phase=revalidate` 的 `recovery_attempted`；若最终以 `CodeTargetChanged` 拒绝，则 `recovery_attempted` 按实际尝试的时间顺序**去重**记录（例如 Attempt 1 尝试过重锚后又经瞬态复检为 `[<rebind_strategy>, "transient_retry"]`，仅 Attempt 1 未满足 `Attempted` 条件如 `len(oldAnchors)==0` 或非可重锚原因才不含前缀）。

### 4.2 后置 `SettlePolicy` 字段、校验与匹配判据

1. **结构体与分流口径**：`SettlePolicy` 增加 `InitialDelay time.Duration`（首帧采样前的可中断静默延后）。`SettlePolicies` 增加独立分段字段（保持与既有 `Start` / `OpenApp` / `Act` 字段兼容）：
   - `Start`、`OpenApp`、`AppAction`（专供 `app.claim`/`app.handoff`/`app.close`/`app.kill`，从 `Act` 拆出）；
   - `Act`（作为默认与过渡类 `tap`/`long_press`/`text(EffectiveAutoSubmit()==true)`/导航提交键的策略，亦保留为单测零构造 `SettlePolicies{Act: ...}` 时的兼容回退基线；**注意省略 `auto_submit` 时 `EffectiveAutoSubmit()` 默认为 `true`**，确保不误落入纯写入组）；
   - `ActGesture`（`scroll`、`swipe`）；
   - `ActTextWrite`（`text(EffectiveAutoSubmit()==false)` 与 `text_partial` 降级重采）；
   - `ActKeyEdit`（非导航编辑/方向键，如 `DEL`/`TAB`/`DPAD_UP`/`DPAD_DOWN`）。
2. **参数自洽与预算富余校验规则（`SettlePolicy.validate()`）**：
   - 启用态（`Enabled == true`）须同时满足：
     - `InitialDelay >= 0`、`MinDwell >= 0`
     - `MaxSamples >= 2`、`2 <= MinSamples <= MaxSamples`
     - `0 < MaxBudget <= maxSettleBudget`（`3s`）
     - **严格大于纯等待下限**：`InitialDelay + time.Duration(MinSamples-1)*MinDwell < MaxBudget`（严禁出现 `== MaxBudget` 或 `> MaxBudget`，因为真机抓帧与调度必然额外耗用时间，必须把预算空间留给实际抓帧）。
   - 同时由配置测试固定 `DefaultSettlePolicies()` 中每个启用策略的宽余约束：
     - `MaxBudget - (InitialDelay + time.Duration(MinSamples-1)*MinDwell) >= 1000 * time.Millisecond`（至少留 `1,000 ms` 真实抓帧与慢帧波动余量，足以在单帧偶发 `450 ms` 时仍完成至少 2 帧采样而不触发 `budget` 降级）。

---

## 5. 算法

### 5.1 前置重验主循环伪代码

```text
attempt = 1 .. 2:
  1. 检查 STOP / 会话 / 工作位授权
  2. 抓取新鲜帧 (ProbeDisplay + Capture)，校验 ForegroundMatches
  3. 执行目标重验（若 op.Type == "text"，options 启用 ignoreEditableText 与 ignoreTextTapCapabilities）：
     - 若成功 -> 退出循环，进入 commitActDispatch
  4. 若 attempt == 1 且 canRebindActTarget(op.Type, originalRef, reason, tap) && fresh != nil:
     - 在已取得的 fresh 上执行纯内存 rebindActTarget
     - 若 decision.Frame != nil:
         tapFrame = decision.Frame
         tapFrame.rebound = true
         autoRecovery = {Strategy: decision.Strategy, Attempts: 1, ...}
         退出循环，进入 commitActDispatch
     - 若 rebindErr != nil && rebindErr.Code != protocol.CodeTargetChanged:
         revalidateErr = rebindErr
         立即 break 退出循环（不等待 150ms，不进 attempt == 2）
     - 否则若 decision.Attempted:
         按顺序去重记录 attempted，保持原 revalidateErr 进入第 5 步
  5. 若 attempt == 1 && isTransientRevalidateError(revalidateErr) && 授权有效:
     - 按顺序去重记入 attempted ("transient_retry")
     - pauseInterruptible(work.Ctx, 150ms)  // 受 STOP 瞬时中断
     - 清空本轮临时帧，进入 attempt = 2
  6. 若 attempt == 2 结束:
     - 若原 match 成功 -> autoRecovery = {Strategy: "transient_retry", Attempts: 2, ...}，退出循环并进入 commitActDispatch
     - 若原 match 仍以 CodeTargetChanged 失败且 canRebindActTarget:
         在 fresh2 上再试 rebindActTarget；
         若 decision.Frame != nil -> tapFrame = decision.Frame, tapFrame.rebound = true,
           autoRecovery = {Strategy: decision.Strategy, Attempts: 2, ...}，退出循环并进入 commitActDispatch；
         若 decision.Attempted -> 按顺序去重记入 attempted；
         若 rebindErr != nil -> revalidateErr = rebindErr
循环结束且 revalidateErr != nil:
  - 非 CodeTargetChanged 直接返回终结错（不附带 recovery_attempted）；
  - CodeTargetChanged 交付末次有效帧（若已取得）并构造统一 409 details（含去重 recovery_attempted）
```

### 5.2 延后首帧两帧收敛时间轴与伪代码

以 `Capture` 实测单帧 ~`130 ms`（慢帧可达 ~`450 ms`）、`CapturedAt` 记于采集开始为例：

```text
动作派发结束 (t = 0)
  │
  ├─ [run.started = t0]
  ├─ 检查 STOP / ctx.Err() -> 若已撤权：返回 CodeStopped
  ├─ pauseInterruptible(ctx, policy.InitialDelay)   ──▶ 若 STOP/取消：立即返回 CodeStopped（零发布）
  ├─ 再次检查 STOP / ctx.Err() -> 若已撤权：返回 CodeStopped
  │
  ├─ t ≈ D0: 抓第 1 帧 frame1 (CapturedAt = t_cap1_start, took1 = T_cap1 + T_digest1)
  │           run.samples = 1
  │
  ├─ 循环 (直到收敛或停止):
  │    1. 检查 STOP / ctx.Err() -> 返回 CodeStopped
  │    2. gap = max(0, MinDwell - time.Since(frame_k.CapturedAt))
  │    3. 若 run.samples + 1 > MaxSamples -> stopReason = "max_samples"，跳出发布末帧
  │    4. 若 time.Since(run.started) + gap + run.lastTook > MaxBudget -> stopReason = "budget"，跳出发布末帧
  │    5. pauseInterruptible(ctx, gap) -> 若取消返回 CodeStopped
  │    6. 抓下一帧 frame_{k+1}：
  │         - CodeStopped -> 返回 CodeStopped
  │         - 其它读取错误 -> stopReason = "unreadable"，保留上一合法帧跳出（不计样本）
  │    7. run.samples++；若 digest 相等 && samples >= MinSamples -> stable=true, stopReason="stable"，发布后帧跳出
```

**边界与兜底行为**：
- **撤销（STOP）**：`InitialDelay` 与 `gap` 等待均通过 `pauseInterruptible` 立即响应 `ctx.Done()`，同时每次 `Capture` 前后检查 `workRevoked`，**永不等待设备回执或发布滞后 `O`**；动作若已派发，保留 `outcome=executed` + `recovery(status, P, revoked, executed_revoked)`。
- **首帧不可读**：与现行一致，直接返回错误给上层（按 `post_observation_failed` 发布）。
- **第 2+ 帧不可读**：保持上一有效帧与实际 `samples` 数，`stopReason=unreadable`。
- **预算耗尽**：发布已取得的最新帧，保留真实 `samples` 与 `stopReason=budget`。
- **带图请求（`image=true`）**：保持 `settleCapture -> readImageForAcquisition -> captureSettledTree(refresh)` 顺序不变，保证截图与刷新树时间差在 `ImageMaxSpan=3s` 内且 `refresh` 复用现有质量规则。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `release/versions.json` 及生成脚本产物 | 升至 `0.52.0` / `contract_version: 41` / `android_version_code: 54`（若确认合入发版，由 `generate-version` 生成常量） |
| `internal/engine/act_revalidation_policy.go` | `actMatchOptions` 新增 `ignoreEditableText` 与 `ignoreTextTapCapabilities`（及构造链方法）；更新 `sameStructureForAct`、`tier4SelfEvidence`、`independentTargetContent` 与 `actMatchOptionsForOperation` |
| `internal/engine/act.go` | `sameNonCapabilityStructure`、`hasCapabilityOnlyFreshNode`、`probeTapTargetChangedError` 透传选项并限定 `Editable` 双侧；`probeTapFrameNode` / `revalidateActTarget` 为 `text`（非 `submit`）传递 `text` 选项；`Act` 接入 Attempt 1 `rebindActTarget`（含 `tapFrame.rebound = true`、非 `target_changed` 立即中止与去重 `recovery_attempted`），同步更新第 1955 行注释 |
| `internal/engine/act_rejection_diagnostics.go` | `matchRejectedPublicTarget` 对 `kind == "text"` 传递对应的 `text` `tapFrameOptions`，确保 `scope_blocked` 保留 `blocking_refs` 与匹配态 `candidates` |
| `internal/engine/act_target_shared.go` | `changedStructureCandidate` 与 `attachChangedRef` 接收并透传操作对应的 `actMatchOptions`，确保 `text` 节点编辑值/能力变化叠加 `lineage_changed` 时仍能定位 `changed_ref` |
| `internal/engine/point.go` | `pointTargetNodeCompatible` 在 `operation.Type == "text"` 且节点双侧 `Editable` 时同步启用 `text` 宽松结构选项 |
| `internal/engine/settle.go` | `SettlePolicy` 增加 `InitialDelay`；`SettlePolicies` 增加 `AppAction`、`ActGesture`、`ActTextWrite`、`ActKeyEdit`；更新 `DefaultSettlePolicies`、`Validate`、`validate`、`settlePolicy`、`actSettlePolicy`（基于 `EffectiveAutoSubmit()` 分流）、`settleCapture`（`InitialDelay` 前后均查 STOP/取消） |
| `internal/engine/capture.go` | `captureAndPublish` 内部基于工作上下文解析动作对应的 `SettlePolicy`（兼容仅设置 `SettlePolicies.Act` 的单测夹具，并保持事件日志中的 `phase="act"` 不变） |
| `internal/engine/text_partial.go` | `deliverTextPartialObservation` 回落重采显式走 `ActTextWrite` 策略（并保持 `act.partial` / `act` 日志口径一致） |
| `internal/engine/*_test.go` | 新增重验放宽、诊断保留、Attempt 1 重锚、反向对照、`InitialDelay`、动作分流与预算富余校验测试；同步调整 `act_recovery_integration_test.go`、`act_revalidate_transient_test.go`、`observation_continuity_integration_test.go`、`act_tap_scope_test.go`、`scroll_revalidate_test.go` 与 `settle_test.go` 受影响夹具/断言 |
| `README.md`、`docs/` | 同步 `0.52.0 / 41 / 54` 版本基线、`auto_recovery.attempts`（`1` 或 `2`）、`text` 主重验与诊断边界、`SettlePolicies` 参数与 `act` `samples` 上限，并经独立只读文档审计 |

### 6.2 配置与取值

按 `DefaultSettlePolicies()` 设定默认配置（不暴露给 HTTP/MCP 请求），各参数取值与 `MaxBudget` 富余校验如下：

| 策略名 | 覆盖路径 | `InitialDelay` | `MinSamples` | `MaxSamples` | `MinDwell` | `MaxBudget` | 理论纯等待下限 | 预算富余 (`MaxBudget - 下限`) | 依据（实测与真机偏差） |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| **`Act`** | 默认 / `tap` / `long_press` / `text(auto_submit=true)` / 导航提交键（`BACK`/`HOME`/`ENTER`/`APP_SWITCH`/`ESCAPE`） | `120 ms` | `2` | `4` | `280 ms` | `2200 ms` | `400 ms` | **`+1800 ms`** | `120+280=400 ms` 对齐原第 2 帧起点；避开转场起跳初段减少第 3 帧，`+1.8s` 富余可容纳 `2×450 ms` 慢帧与最多 4 帧收敛 |
| **`ActGesture`** | `scroll`、`swipe` | `350 ms` | `2` | `4` | `250 ms` | `2500 ms` | `600 ms` | **`+1900 ms`** | 越过 `Swipe` 结束后惯性滑行主区间，将 4–5 帧压向 2 帧；`+1.9s` 富余稳保 `samples>=2`（护住 `scroll` `not_observed`） |
| **`ActTextWrite`** | `text(auto_submit=false)`、`text_partial` 回落 | `0 ms` | `2` | `3` | `200 ms` | `1400 ms` | `200 ms` | **`+1200 ms`** | 写入已由 `GetTextOnDisplay` 精确读回；省掉首帧等待与冗余第 4–5 帧，`+1.2s` 富余足以抗单帧 `450 ms` 慢采 |
| **`ActKeyEdit`** | 轻量编辑/方向键（`DEL`/`TAB`/`DPAD_UP`/`DPAD_DOWN`） | `0 ms` | `2` | `3` | `200 ms` | `1400 ms` | `200 ms` | **`+1200 ms`** | 局部编辑反馈极快，无需转场起跳延后与长预算 |
| **`AppAction`** | `app.claim`/`app.handoff`/`app.close`/`app.kill` | `0 ms` | `2` | `5` | `400 ms` | `2000 ms` | `400 ms` | `+1600 ms` | 保持既有行为与单测预期不变 |
| **`Start`** | `start` | `0 ms` | `2` | `4` | `300 ms` | `1500 ms` | `300 ms` | `+1200 ms` | 保持既有不变 |
| **`OpenApp`** | `open_app`/`app.open` | `0 ms` | `2` | `5` | `600 ms` | `3000 ms` | `600 ms` | `+2400 ms` | 保持既有不变 |

**兼容回退规则**：当单元测试以零值结构体直接构造仅设置 `SettlePolicies.Act` 而其余 `Act*` 子字段均为零值时（如 `quality_test.go` 与 `settle_test.go:298`），若对应动作的子策略未启用（`!Enabled`）且 `Act.Enabled == true`，`actSettlePolicy` 回退使用 `Act`。而基于 `DefaultConfig(...)`（所有默认策略均已 `Enabled=true`）并只改写 `Settle.Act` 的既有测试夹具（`observation_continuity_integration_test.go#L24`、`act_tap_scope_test.go#L539`、`scroll_revalidate_test.go#L737`）不能依赖此零值回退，需在步骤 2 中同步更新为配置对应全部分流策略字段。

### 6.3 日志与可观测性

- 复用 [eventlog/log.go](../../../internal/eventlog/log.go) 白名单既有事件与键：
  - `act.auto_recovery` 已带 `strategy`、`attempt`（`1` 或 `2`）、`outcome`、`reason`、`ms`、`operation_id`、`observation_id`；
  - `observation.settle` 已带 `operation_id`、`phase`（`act` 全部动作保持记录 `"act"`，不改写既有事件字段值）、`samples`、`stable`、`stop_reason`、`ms`；
  - `observation.quality` 已带 `operation_id`、`phase`、`state`、`samples`、`stop_reason`、`observation_id`。
- 不增加任何包含树内容、文本正文或节点引用的日志键；不将实验分支的 `act.timing` 常驻桩点带入本提案。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| **唯一权威与单向消费** | 不变：重验与后置采样均在 `O` 认领后、工作位持有期且锁外执行；失败不归还 `O`。 |
| **STOP 不等待** | 不变：`InitialDelay` 使用 `pauseInterruptible(ctx, ...)`，并在 `InitialDelay` 前后及每次采集前复查 `workRevoked`。 |
| **状态锁短小** | 不变：全部重锚、重验与收敛延时均在 `e.mu` 锁外执行；提交前在锁内校验代次与授权。 |
| **事实分层** | 不变：`auto_recovery` 与 `observation.quality` 均只记录材料/恢复过程，不改 `outcome` 与授权规则。 |
| **工作窗口约束** | 满足：`MaxBudget <= 2.5s << WorkTimeout(20s)`，且满足 `TestSettleBudgetFitsWorkWindow`（`< 1/10` 窗口）。 |
| **`image=true` 同刻约束与帧数上限** | 不变：`settleCapture` 仍位于 `readImageForAcquisition` 之前，刷新帧与截图间隔维持在 `ImageMaxSpan=3s` 内；按默认策略，普通 `act`/`scroll`/`swipe` 总 `samples` 上限收窄为无图 `<= 4` / 有图 `<= 5`，`ActTextWrite`/`ActKeyEdit` 为 `<= 3` / `<= 4`（仅单测显式配置 `MaxSamples=5` 时才达到 `5/6`）。 |

### 6.5 契约与文档影响

- **不改变 `/api/*` JSON 结构、错误码、枚举或 MCP Schema**；
- 需要同步更新版本号与正文表述的文档：
  - `README.md` 与 `docs/{interface.md,architecture.md,integration.md,mcp.md,client.md,control-protocol.md,quickstart.md,release.md,runbook.md}`：按 `0.52.0 / contract 41 / versionCode 54` 同步全部硬编码版本与契约号（含 `X-Mobile-Use-Contract: 41`）；
  - `docs/interface.md`：更新 `auto_recovery.attempts`（`1` 或 `2`，对应 Attempt 1 或 Attempt 2 纯内存重锚；`recovery_attempted` 对应去重顺序）、`text` 认领后重验忽略双侧可编辑框自身 `Text`/`Clickable`/`LongClickable` 的边界，以及 `Observation 与 Quality` 中 `act` 默认无图 `<= 4`/有图 `<= 5`（写与编辑按键 `<= 3`/`<= 4`）的 `samples` 上限；
  - `docs/architecture.md`：更新 §4 `认领后重验`（Attempt 1 优先纯内存重锚）与 `收敛采样策略`（列出 `InitialDelay` 与四档 `act` + `app.*` 策略参数）；
  - `docs/mcp.md`：第 203 行示例与语义说明同步明确 `attempts` 可为 `1` 或 `2`；
- 按 `AGENTS.md` 第 15 条，所有 `docs/` 与 `README.md` 改动须先通过独立只读文档审计后方可提交实现。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 同一可编辑输入框因输入内容变化、占位词变化或获焦前后 `Clickable`/`LongClickable` 翻转导致的重验 `409 target_changed` 误拒与二次重采空转；
2. 原位替换且在 Attempt 1 即满足 `text_rebind` / `container_rebind` 唯一安全锚点时的 `150 ms` + 第 2 帧冗余等待（省约 `~390 ms`）；
3. `scroll`/`swipe` 在惯性期、`tap`/`long_press` 在转场或弹窗展开初期过早抓第 1 帧导致的额外第 3–5 帧抓屏与等待；
4. `text(auto_submit=false)` 与轻量 `key` 在已完成写回或局部编辑后的冗余整屏长等待。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| **普通 `tap`/`long_press` 按钮自身带动态数字计数（如 `Refresh (2) -> Refresh (3)`）导致的 `target_missing`** | 本提案刻意保留普通点击自身 `Text`/`Description` 严格比对，以防止把金额/数量变更按钮当作同一无害刷新按钮而错点（已记录为暂缓扩展项）。 |
| **`bubble` 冒泡子展示节点动态文字变化（`child_changed`）** | 同上，暂未放宽 `childPublic.Label` 校验（已记录为暂缓扩展项）。 |
| **超过 `InitialDelay + MaxBudget` 的异步接口加载或长骨架屏** | 后置收敛与 `InitialDelay` 只覆盖 UI 短时转场与惯性；明确等待某内容出现或消失仍必须由调用方使用 `wait_for`。 |
| **页面角落持续秒级跳字/局部轮播导致的 `max_samples` 退出** | 本提案保持两帧全树 `sampleDigestOf` 不变，角落无关区域持续变化仍会耗尽 `MaxSamples`；不过 `MaxSamples` 收窄（3–4 帧）可降低最坏上限。 |
| **无动作单帧固定硬件探测耗时（`ProbeDisplay ~112 ms` + 单次 `Capture ~130 ms`）** | 本提案优化重验放宽与收敛节奏，不修改底层 Shizuku/`u2` 单次读取传输耗时。 |

### 7.3 成本

- **CPU/内存**：`SettlePolicy` 拆表与 `actMatchOptions` 布尔位零额外内存分配；Attempt 1 仅在主重验失败且符合 `canRebindActTarget` 时执行纯内存重锚（无新增设备 I/O）。
- **无动画同页点击延迟变化**：因 `Act` 默认组新增 `InitialDelay = 120 ms`、同时 `MinDwell` 从 `400 ms` 调至 `280 ms`（合计名义 `400 ms` 不变），在“第 1 帧自身耗时已超 `400 ms`”的场景下（如计算器偶发 `~450 ms` 首帧），总耗时会从 `~591 ms` 增加约 `~120 ms`（至 `~710 ms`）；但在常规 ~`130 ms` 首帧的同页与转场场景下，理想两帧耗时约为 `120 + 280 + 130 = ~530 ms`，与现行持平且显著消除第 3 帧（原 `~920 ms`）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `text` 主重验容忍可编辑框 `Text` 变化（ref 与坐标 `text`、含空→非空与值修改） | 一次通过 Tier 1–5（`1` 次抓屏、`AutoRecovery == nil`），反向对照：去掉 `ignoreEditableText` 后必拒或走双帧重锚 |
| `text` 变化后失去不变身份锚点（同容器两个无描述框互换或 `Editable=false`/`Enabled=false`/`Password=true`） | 仍准确拒绝为 `target_missing`/`target_ambiguous`/`capability_changed`，零派发 |
| `tap`/`long_press` 自身 `Text` 变动（含纯数字变更） | 保持拒绝 `409 target_changed`，证明未误放开普通点击文案防线 |
| `text` 主重验容忍 `Clickable`/`LongClickable` 翻转（ref 与坐标），不放开非可编辑载体 | 双侧 `Editable` 目标通过重验并在安全落点下派发，去掉 `ignoreTextTapCapabilities` 必失败；非可编辑 `carrierRaw` 的 `Clickable` 翻转及 `actProbeNone` 下的 `capability_changed` 边界保持严格 |
| `text` 拒绝后置诊断保留 | 在 `text` 值或 `Clickable` 变化后触发 `scope_blocked` 或 `lineage_changed` 时，验证 `blocking_refs`/`candidates` 与 `changed_ref` 仍正确产出 |
| Attempt 1 纯内存 `text_rebind`/`container_rebind` 命中、非 `target_changed` 中止与瞬态保留 | 唯一替代在 Attempt 1 即以 `Attempts=1` 与 `tapFrame.rebound=true` 派发（仅 `1` 次重验抓屏，已获焦替换框不发 focus tap）；`rebindActTarget` 返回 `CodeForegroundChanged` 等非 `target_changed` 错时立即中止不再等 `150ms`；第 1 帧短暂歧义/阻断而第 2 帧恢复原节点时按 `transient_retry` 成功；双轮均败时 `recovery_attempted` 按真实先后顺序去重输出；并同步更新 `act_recovery_integration_test.go` 与 `act_revalidate_transient_test.go` 断言 |
| `SettlePolicy` `InitialDelay`、分流选择、中断与宽余校验 | 1) 验证 `InitialDelay` 延迟第 1 帧且 `InitialDelay` 前后均受 `STOP` 瞬时打断；<br>2) 验证 `scroll`/`swipe`、`tap`/`long_press`/`text(EffectiveAutoSubmit()==true)`/导航键、`text(EffectiveAutoSubmit()==false)`、编辑键及 `app.*` 各自命中正确策略；<br>3) 验证 `validate()` 拒绝 `InitialDelay < 0`、`InitialDelay + (MinSamples-1)*MinDwell >= MaxBudget`（含严格 `== MaxBudget` 边界）等无富余配置，并固定 `DefaultSettlePolicies()` 均具 `>= 1000ms` 捕获富余及 `MaxBudget * 10 <= WorkWindow`；<br>4) 反向对照：`slowCapture(450ms)` 注入下 `scroll` 仍能完成 2 帧采样并正常产出 `effect=not_observed`（不会误退化成 `unknown`） |

### 8.2 实机/系统级

按 `AGENTS.md` 第 19 条与第 24 条执行发布与验收闭环（全部测试、部署与验收由主代理亲自执行）：
1. **全量构建与单元测试**：执行 `generate-version` 同步版本、`scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`（6 组全量），及 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`。
2. **清单核验与实机覆盖安装**：基于干净实现提交运行 `./scripts/build-release.ps1` 与 `./scripts/verify-manifest.ps1`，同签名 `adb install -r` 覆盖安装控制 APK（保留 App 私有数据）；同时运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly` 构建并核验替换 Windows 主机 `build/mcp-probe.exe`，经 `adb forward` 独立跑通手机 HTTP MCP 闭环（`RESULT PASS`）。
3. **最小实机闭环（OnePlus PKR110，虚拟屏，对比优化前后指标）**：
   - **重验场景**：构造“输入后文本已存在且 `text` 再次写入改字”的真机用例，验证一次直通无 `409`、无 `150ms` 重试；构造替换节点验证 `auto_recovery attempts=1`；
   - **链式转场场景**：复测设置“点开搜索 → 输入”，对比首次直通率与链路总耗时；
   - **惯性手势场景**：复测设置列表 `scroll(page)` 居中滚动（`effect=observed`）与顶端边界向上滚动（`effect=not_observed`），核验平均收敛帧数下降且边界仍稳定产出 `effect=not_observed`；
   - **纯写场景**：复测 `text(auto_submit=false)` 后观察帧数与总耗时下降；
   - **带图闭环**：复测 `act(image=true)` 完整 JPEG 交付与总耗时改善；
   - **收尾与责任边界**：会话 `end` 清理确认 `cleanup=complete`；依赖 Agent 宿主配置与重连由用户处理。

### 8.3 记录

实现与全量验证结果写入 `maintenance/verification/act-revalidation-relaxation-and-settle-timing.md`，注明源码提交、`0.52.0 / 41 / 54` 构建产物 SHA-256、主机/手机环境、完整执行命令、实机前后对照数据及未覆盖项。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 前置重验放宽边界 | 放开 `text`（ref 与坐标）对可编辑节点自身 `Text` 及 `Clickable`/`LongClickable` 的硬比较；普通 `tap`/`long_press` 数字骨架与 `bubble` 子标签暂缓，留待后续需要时另立议题 |
| Attempt 1 重锚顺序 | 先尝试 Attempt 1 纯内存 `rebindActTarget`（通过则 `attempts=1` 直接派发），未命中仍保留 `150ms` 瞬态复检与 Attempt 2 |
| 后置收敛总体架构 | 保持两帧 `sampleDigestOf` 比较机制不变，新增 `InitialDelay` 并按动作类型分流，拆出 `AppAction` |
| 预算富余原则 | `validate()` 禁零富余配置，默认各档 `MaxBudget` 在名义下限基础上至少留 `>= 1000ms` 慢帧捕获富余 |

### 9.2 未决

- **各档精确毫秒初值微调**：表 6.2 中 `Act`（`120/280ms`）、`ActGesture`（`350/250ms`）等初值已结合 `codex/act-stage-timing` 分段数据进行过宽余匹配；若后续实机验收显示某档（如 `scroll` `350ms` 惯性跨越或 `tap` `120ms` 搜索框直通率）需微调几十毫秒，由**实现主代理在 §8.2 实机闭环期间**按实测数据直接校准并同步记录在 §11.2 与验证记录中（不改变判据与策略分组结构）。

---

## 10. 实施顺序

1. **步骤 1（前置重验放宽、诊断对齐与 Attempt 1 重锚）**：修改 `act_revalidation_policy.go`、`act.go`、`act_rejection_diagnostics.go`、`act_target_shared.go`、`point.go`，并补齐重验放宽、诊断保留、Attempt 1 重锚与反向对照用例，同步调整 `act_recovery_integration_test.go` 与 `act_revalidate_transient_test.go` 断言（本步与步骤 2 逻辑正交，可独立单测验证）。
2. **步骤 2（`SettlePolicy` 延后首帧与按动作分流）**：修改 `settle.go`、`capture.go`、`engine.go`、`text_partial.go`，并补齐 `settle_test.go`、`quality_test.go`、`scroll_test.go` 回归（含慢帧 `not_observed` 防退化与预算富余测试），同步更新 `observation_continuity_integration_test.go`、`act_tap_scope_test.go` 与 `scroll_revalidate_test.go` 夹具。
3. **步骤 3（版本号与正式文档同步）**：更新 `release/versions.json` 并运行版本生成脚本；同步更新 `README.md` 及 `docs/{interface.md,architecture.md,integration.md,mcp.md,client.md,control-protocol.md,quickstart.md,release.md,runbook.md}`。
4. **步骤 4（独立文档审计与全量测试）**：提交独立只读文档审计 subagent 审核 `docs/` 与 `README.md` 并修正至 `CLEAN`；由主代理亲自执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` 全量测试。
5. **步骤 5（实现提交、发布构建、实机验收与归档）**：先提交实现代码，按 `./scripts/build-release.ps1` + `./scripts/verify-manifest.ps1` 构建并覆盖安装控制 APK、通过 `./scripts/build-host-tools.ps1` 与 `-VerifyOnly` 替换核验 `build/mcp-probe.exe`、完成手机 HTTP MCP 独立探针与 §8.2 实机对照闭环；补齐验证记录与 §11 后单独提交提案归档至 `maintenance/proposals/implemented/` 并更新 `maintenance/status.md`。

---

## 11. 实现结果（归档时补写）

实现提交：`a0d8a8ec281d5c11c7f0755609c161afe3140a24`（主实现 `eb4f9a9c9f6c18f7302f766381d6ca267cefa27b` + 实现审查低严重度项修正）。
实现与验证记录：[act-revalidation-relaxation-and-settle-timing.md](../../verification/act-revalidation-relaxation-and-settle-timing.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| `text` 主重验放宽（ref 与坐标，双侧 `Editable` 忽略自身 `Text` 与 `Clickable`/`LongClickable`） | `internal/engine/act_revalidation_policy.go`（`actMatchOptions.ignoreEditableText`/`ignoreTextTapCapabilities`、`sameStructureForAct`、`actMatchOptionsForOperation`）、`internal/engine/act.go`（`sameNonCapabilityStructure`、`hasCapabilityOnlyFreshNode`、`probeTapTargetChangedError`、`revalidateActTarget`）、`internal/engine/point.go`（`pointProof.options`、`pointTargetNodeCompatible`） |
| 拒绝后置诊断对齐（`blocking_refs`/`candidates`/`changed_ref`） | `internal/engine/act_rejection_diagnostics.go`（`matchRejectedPublicTarget`）、`internal/engine/act_target_shared.go`（`attachChangedRef`、`changedPublicAncestorRef`、`changedStructureCandidate`）、`internal/engine/scroll.go` |
| Attempt 1 优先纯内存 `text_rebind`/`container_rebind`，`attempts=1`，守卫非 `target_changed` 立即终止，`recovery_attempted` 顺序去重 | `internal/engine/act.go`（`Act` 重验循环、`tapFrame.rebound`）、`internal/engine/act_recovery.go`（`appendRecoveryAttempt`） |
| `SettlePolicy.InitialDelay` 与 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit`/`AppAction` 分流 | `internal/engine/settle.go`（结构体、`DefaultSettlePolicies`、`Validate`、`settlePolicyForWork`、`actSettlePolicy`、`settleActionForOperation`、`settleCapture`） |
| 按工作动作解析策略与 `text_partial` 显式 `ActTextWrite` | `internal/engine/capture.go`（`captureAndPublishWithSettle`）、`internal/engine/engine.go`/`operations.go`（`SettleAction`）、`internal/engine/text_partial.go` |
| 预算校验禁止零富余、默认每档 `>=1000ms` 抓帧余量 | `internal/engine/settle.go`（`validate`）、`internal/engine/settle_test.go`（默认宽余与工作窗口校验） |
| 单元测试、反向对照与夹具校准 | `internal/engine/act_text_revalidation_relaxation_test.go`、`internal/engine/settle_tiers_test.go`；同步 `act_recovery_integration_test.go`、`act_revalidate_transient_test.go`、`settle_test.go`、`observation_continuity_integration_test.go`、`act_tap_scope_test.go`、`scroll_revalidate_test.go` |
| 版本与文档 | `release/versions.json` 及生成常量 `0.52.0`/`41`/`54`；`README.md` 与 `docs/{interface,architecture,integration,mcp,client,control-protocol,quickstart,release,runbook}.md`，独立只读文档审计 `CLEAN` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `tier4SelfEvidence` / `independentTargetContent` 未改动 | 现有 `stableNonEmptyContent` 已要求两侧 `TextSet`、非空且完全相等；值变化时 E1/E2/E3 天然不会把变化后的 `Text` 当作身份证据。无需为布尔选项改写已正确的证据判据，避免扩大回归面。 |
| 实机未构造 Attempt 1 原位替换输入框 | 需要安全构造“输入框被同语义新控件替换且满足唯一锚点”的帧；实机未构造。`attempts=1`、`tapFrame.rebound`、守卫立即终止与顺序去重由集成/新增单测覆盖。 |
| 未在实机把转场/惯性滚动压到 2 帧 | 本机设置搜索仍为 3 帧、`scroll(down)` 为 4 帧（0.51 为 3/5 帧），耗时下降但未达到提案理想 2 帧。ColorOS 转场/惯性超过当前 `InitialDelay` 窗口；按 §9.2 本轮不调默认值，避免给无动画同页动作增加固定等待。 |
| 普通 `tap`/`long_press` 数字文案与 `bubble` 子标签 | 按提案第 2 节暂缓项，保持严格比对，未放宽；未做实机专项。 |
| 精确毫秒校准 | 默认参数按提案 §6.2 落地；实机数据显示不调参更稳妥，未修改 `120/280/350/250/200/200` 等默认值。 |

---

## 附：本提案不改变的事项

- `start`、`open_app`/`app.open`、`app.claim`/`app.handoff`/`app.close`/`app.kill`（仅从 `Act` 拆出独立字段 `AppAction`，保持既有默认策略参数与超时窗口不变）、`observe`、`snap`、`wait_for`、`shell` 的收敛策略与超时窗口；
- 普通 `tap` / `long_press` / `scroll` 目标自身文案对比规则与 `bubble` 子展示节点标签校验；
- `sampleDigestOf` 三层摘要定义与 `observation.quality` / `effect` 字段语义；
- `/api/*` 请求与响应字段名、错误码、`error.details` 白名单键、`reason` 枚举、MCP 13 工具 schema 与 `result v4` 格式；
- `O` 单向消费、锁内短小检查、提交前重验、`STOP` 不等待及固定 `u2.jar` / `Shizuku` 原语边界。
