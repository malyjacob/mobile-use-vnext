# 验证记录：动态页面重校验、零派发重锚与拒绝候选（0.100.0 / 契约 73）

本记录涉及实机（Redmi `24117RK2CC`，序列号 `17efb04a`）。本次按用户明确收窄的交付范围，完成本地实现与归档提交、正式构建与双清单核验、单 APK 保数据覆盖安装与只读版本/契约核对；**最小实机闭环未执行（用户明确指示略过）**，文档审计门禁、向审查者回执与实现复审、修正后全量脚本复测、推送与 GitHub Release 也均由用户明确指示略过或取消。

## 1. 代码版本、环境与范围声明

- 实现提交：`68fc012d5a7d356661e92c2688731030a18537cf`（短 hash `68fc012`，分支 `master` 本地提交，未 push）。
- 提案原文基线提交：`5d16eb592624d6741ca92e4a9c7b8507fa927022`（短 hash `5d16eb5`）；`release/versions.json` 中 `source_commit` 按版本冻结基线约定记录 `5d16eb5`（与上一版 `v0.99.0` 记录 `aa0efad` 的约定一致），两份发布/主机清单中的 `source_commit` 均为实际构建完整 HEAD `68fc012d5a7d356661e92c2688731030a18537cf`。
- 提案跳过重复送审复审理由：提案在交付实施前已通过提案审核并经用户确认，用户初始任务明确“实现已经通过提案审核环节的提案”，在基线提交 `5d16eb5` 与本实现提交说明中均声明跳过理由；归因、先红复现、执行、测试与验证记录未跳过。
- 构建与测试主机：Windows 10（`10.0.19044`），Git Bash + PowerShell 7（`pwsh -NoProfile -ExecutionPolicy Bypass`），Go `go1.27.1`（`GOEXPERIMENT=jsonv2`），JDK `D:\Android\Jdk\17`，Android SDK `D:\Android\Sdk`（`build-tools 36.0.0`），`CGO_ENABLED=0`，目标 `linux/arm64`（手机内 Go 二进制）。
- 实机环境：Redmi `24117RK2CC`，序列号 `17efb04a`（`adb devices` 确认本次仅连接该一台设备）；覆盖安装前为 `versionName=0.99.0`、`versionCode=105`、`firstInstallTime=2026-12-03 07:59:15`，`/health` 实测为 `0.99.0`/`72`。ADB 转发两条均归属 `17efb04a`：`tcp:18881 -> tcp:18880`（手机 HTTP 服务）、`tcp:18883 -> tcp:18882`（手机 HTTP MCP）。

## 2. 缺陷先红复现、根因与同类核查

### A2（同节点 `Text == Description` 与可编辑草稿值计次错误导致重锚漏判/误判）

- 根因（基线提交 `5d16eb5`）：旧 `actRebindNodeTexts` 对非可编辑节点的 `Text` 与 `Description` 重复计数，且旧唯一性判断直接按全树总出现次数比对，导致“同节点 `Text==Description` 的按钮/容器（自身或子树）”被当成多实例重复模板，原单实例锚点失效（`actRebindTestRequest` 返回 `target_changed`）；草稿 `EditText.Text` 若作为身份文本发出还会污染静态锚点判定。
- 先红命令（定向，非全量）：`GOEXPERIMENT=jsonv2 go test ./internal/engine -run '^TestActRebindIntraSubtreeDuplicateAndResourceAnchors$' -timeout 60s`（修复前）。
- 先红真实结果（修复前）：其中 `A2 same node Text equals Description` 与 `A2 container description repeats child text` 两个用例失败，重锚返回 `reason=target_changed` 且 `Frame=nil`（期望 `container_rebind` 成功重锚）；同测试内 `guard editable Text equals Description stays isolated` 在修复前后均要求拒绝（守护可编辑值隔离）。
- 修复后同一定向命令转绿（PASS）。

### B1（拒绝候选 `readable` 键死代码与巨型/包裹容器占位）

- 根因（基线提交 `5d16eb5` `act_rejection_diagnostics.go`）：旧 `readable` 排序键使用 `!anonymousPlainNode(node)`，匿名但可点击的容器不是 plain 节点因而被标 `readable=true`，与具名按钮同为 `readable=true` 退化为顺序/面积占位；同时按绝对交集面积优先导致半屏/全屏卡片或大面积包裹祖先占据前排。
- 先红命令（定向，非全量）：`GOEXPERIMENT=jsonv2 go test ./internal/engine -run '^TestActRejectionCandidateRelocationAndFiltering$' -timeout 60s`（修复前）。
- 先红真实结果（修复前）：`B1 readable distinguishes named button from anonymous container` 失败，`groups[0]` 前两位顺序为 `(匿名容器, 具名按钮)`（raw 索引顺序 `1,2`），具名按钮未排在匿名容器前。
- 修复后同一定向命令转绿（PASS）；两组先红用例均保留在仓库（分别位于 `internal/engine/act_rebind_dynamic_test.go` 与 `internal/engine/act_rejection_dynamic_test.go`）。

### 同类核查

对 `tap`/`long_press`/`text`/`scroll` 四条认领后重校验路径与 `matched != nil` / `matched == nil` 两条拒绝诊断路径逐一核对：统一走 `canRebindActTarget`/`canRebindScrollTarget` 准入、`actRebindNodeTexts` 非动态身份文本口径、`ValidAutoRecovery` 单一有效性与 `candidates` 首响应交付边界；未发现第二份独立重锚实现或未同步的策略枚举解码点（`protocol`、`mcp`、`mcp-probe` 三处策略闭集与 `client` 测试均已同步）。

## 3. 定向测试记录（主代理与子代理分工遵守约束；子代理仅做定向测试）

以下命令均为带 `-run` 的定向测试或指定非引擎包构建/测试，子代理未运行任何全量脚本或整包引擎测试：

| 范围 | 实际命令（摘要） | 真实结果 |
| --- | --- | --- |
| 6 个 §8.1 新测试族（A2/2a/2b、N3/M3、T1、L2/bubble/coextensive、S3、Part B） | `GOEXPERIMENT=jsonv2 go test ./internal/engine -run '^(TestActRebindIntraSubtreeDuplicateAndResourceAnchors\|TestActRebindN3DigitsAndM3SkeletonRelaxation\|TestActRebindT1ParentCardTemplateButton\|TestActRebindL2BubbleAndCoextensive\|TestActScrollRebindS3\|TestActRejectionCandidateRelocationAndFiltering)$' -timeout 60s` | 全部 PASS（实现期及审查修正后均复测通过） |
| 审查修正后 15 个顶层用例定向回归（6 个新族 + `TestPlanActRebind`/`TestActRebind`/`TestTapOverlapIdentity`/N3/Tier4 覆盖/严格文案/滚动拒绝诊断/9 值矩阵） | `go test ./internal/engine -run '^(...15 个明确顶层用例正则...)$' -timeout 120s` | `ok github.com/malyjacob/mobile-use-vnext/internal/engine 19.048s` |
| 既有滚动/点击/bubble/合并/意图/图层批次（实现期） | `go test ./internal/engine -run '^(TestScroll\|TestProposalScroll\|TestTap\|TestBubble\|TestCoext\|TestIntent\|TestLayer)' -timeout 240s` | 通过（`214.9s`） |
| 既有文本/目标/提交批次（实现期） | `go test ./internal/engine -run '^(TestActText\|TestText\|TestActTarget\|TestTargetProof\|TestActProposal\|TestActPoint\|TestSubmit)'` | 通过（`158s`） |
| 同步 `nearest_ancestor_changed` 后 Bubble 定向测试族（16 个顶层用例） | `go test ./internal/engine -run '^(TestActRebindL2BubbleAndCoextensive\|TestProposalTapBubbleColocatedNetEasePreventsAncestorDrift\|TestProposalTapBubbleColocatedAntiBackdropGuards\|TestProposalTapBubbleColocatedMultiCandidateTieBreakAndAmbiguous\|TestProposalTapBubbleColocatedRevalidateChildChanged\|TestProposalTapBubbleFalseReturnsCandidates\|TestLayerRefBubbleCannotSwitchToCover\|TestStaticCoextensiveTapWithBadgeHonorsBubbleFalse\|TestActBubbleDefaultsToOneInteractiveAncestor\|TestActBubbleFreshFrameRequiresChildAndAncestor\|TestPlanBubbleOffscreenTargetOmitsTargetCenter\|TestActBubbleAncestorStaticReasons\|TestActBubbleOwnerMismatchReportsUniqueExternalOwner\|TestActBubbleNoSafePointReportsAncestorScope\|TestTextRefNoTapDoesNotBubbleToClickableAncestor\|TestPlanTextSubmitRefBubbleAncestorDisabled)$' -timeout 180s` | `ok github.com/malyjacob/mobile-use-vnext/internal/engine 23.018s` |
| 非引擎 AutoRecovery 与目录/manifest parity（`protocol`/`client`/`mcp`/`scripts/mcp-probe`，含 `TestCatalogFingerprintBaseline`） | `go test ./internal/protocol ./internal/client ./internal/mcp ./scripts/mcp-probe -run '<AutoRecovery\|Catalog\|Manifest\|Parity\|BothMode 定向正则>'`（子代理各自带 `-run` 定向执行，主代理后由全量非引擎脚本覆盖） | 定向 PASS；目录指纹 `d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e` 不变 |

注：实施期主代理曾用一条宽泛多前缀 `-run`（含 `TestWait`/`TestApp`/`TestSettle` 等真实时钟长等待用例）在 240s 超时中断，该次为非脚本、非全量的宽泛定向调用，未作为通过结论，后续不再用该方式。

## 4. 全量测试脚本执行真实结果（主代理亲自执行）

代码收敛（首轮）后由主代理后台依次集中执行一次：

1. `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-nonengine.ps1` → **exit 0（PASS）**
   - 输出首行：`non-engine packages: 20 (internal/engine excluded; run scripts/test-engine.ps1 for it)`。
   - 18 个含测试的包全部 `ok`（另 2 个包 `eval/fixture` 与 `scripts/toolcatalog` 为 `[no test files]`）：`cmd/device-mcp` (3.696s)、`cmd/device-service` (1.712s)、`internal/android` (4.042s)、`internal/android/shizuku` (0.052s)、`internal/client` (0.302s)、`internal/device` (0.038s)、`internal/eventlog` (0.666s)、`internal/httpapi` (2.262s)、`internal/imaging` (2.323s)、`internal/mcp` (1.588s)、`internal/observation` (1.055s)、`internal/process` (0.140s)、`internal/protocol` (0.123s)、`internal/store` (1.515s)、`internal/treetext` (0.050s)、`scripts/evidence-export` (0.083s)、`scripts/log-export` (0.238s)、`scripts/mcp-probe` (16.379s)。
2. `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1` → **首次 exit 1（16 组中 15 组 PASS，1 组 FAIL）**
   - 脚本首行：`engine tests: 1222 top-level names, 16 disjoint groups, up to 16 concurrent, timeout 5m`，总墙钟 `142.8s`。
   - 各组真实结果：
     - PASS：`G1a ok 105.1s tests=79`、`G1c ok 80.4s tests=72`、`G1d ok 80.8s tests=36`、`G2a ok 56.1s tests=72`、`G2b ok 139.5s tests=149`、`G3a ok 88.1s tests=82`、`G3b ok 71.1s tests=60`、`G4a ok 84.8s tests=108`、`G4b ok 90.2s tests=92`、`G5a ok 58.8s tests=46`、`G5b ok 97.2s tests=80`、`G5d ok 71.5s tests=35`、`G5e ok 76.5s tests=74`、`G6a ok 90.4s tests=64`、`G6b ok 66.1s tests=49`（15 组）。
     - FAIL：`G1b FAIL(1) 125.6s tests=124`，唯一失败子用例：
       `TestActBubbleFreshFrameRequiresChildAndAncestor/nearest_ancestor_changed`（`action_contract_test.go:335`）：实测 `Outcome: executed`、`Error: nil`、`AutoRecovery` 非空，旧用例期望 `target_changed`/`not_executed`。
   - 失败归因（非实现偏离提案，属提案漏列既有期望）：提案 §4.3(3) 与 §8.1 第②条明确要求 `bubble_ancestor` 在 `child_changed`/`lineage_changed`/`target_missing` 时经子锚点定位 `C_fresh` 后取 `nearestInteractiveAncestor(freshView, C_fresh)` 作为新交互祖先并执行祖先点击（返回子 `RecoveredRef`）。该子用例新帧在卡片 `card`（`{100,300,900,800}`）与唯一子 `"post"` 之间插入可点击 `Button` `wrapper`（`{150,350,850,750}`），`proveBubbleRebind` 核对子身份/几何/角色、`isAncestor`、`validTapPublicTarget`、面积比 `0.70∈[0.25,4]`、双侧 `TapProof`（`wrapper` 与 `card` 均为 clickable+longClickable 且 `TapProof` 相同）、`revalidateRelaxation` 签名守恒与 `tier4Proven` 后重锚成功并派发 1 次。`action_contract_test.go` 未列入提案 §8.1 的 10 处同步清单。
   - 处置：同步该子用例 `check` 为期望 `OutcomeExecuted`、`Error==nil`、`AutoRecovery.Strategy==container_rebind`、双 ref 非空、`Attempts>=1` 且 `len(h.device.taps)==1`（其余 9 个子用例仍断言 `target_changed`/`not_executed` 与 `len(h.device.taps)==0`），并更新函数注释。
   - **修正后未重跑 `test-engine.ps1`**：因用户随即明确指示“后续就只做定向修复测试了，不要做全套。”，修正后只运行上述 Bubble 定向 16 用例（`ok 23.018s`）。故最终代码的引擎全量脚本未做整体复测通过声明（首轮 15/16 组全过、唯一失败用例修正后定向通过）。同时按用户后一条指示，修正前已通过的非引擎脚本亦未重跑（修正仅改动 `internal/engine/action_contract_test.go`，不影响非引擎包）。

## 5. 构建、版本、vet 与 Android / eval 验证（均已真实执行通过）

- `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/generate-version.ps1 -Check` → `version source consistent: release=0.100.0 contract=73 android_version_code=106`（实现提交前及 `build-release.ps1` 内均执行通过）。
- `GOEXPERIMENT=jsonv2 go vet ./internal/engine ./internal/protocol ./internal/client ./internal/mcp ./scripts/mcp-probe` → 无输出通过（审查修正后亦重跑通过）。
- `GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` → 无输出通过。
- `pwsh -NoProfile -ExecutionPolicy Bypass -File android-control/test.ps1` → 全部 JVM 测试 PASS（`DisplayAttemptGateTest` 等 40+ 测试类及 `AndroidNodeAdapterTest PASS`）、脚本内 `go test ./internal/android` `ok ... 0.060s`、前端 `vitest run` `Test Files 2 passed (2)` / `Tests 115 passed (115)`。
- `cd eval && ./.venv/Scripts/python.exe -m pytest tests -q` → `85 passed in 43.19s`（离线测试全过；按既定范围未执行真模型 `eval` A/B）。

## 6. 独立只读实现审查与文档同步/审计门禁记录

### 子代理模型执行（AGENTS.md 第 23 条）

用户初始指定实现审查 `deepseek-qoder`、文档审查 `qwen-flash`、其余 `deepseek-zenmux`，随后两次明确变更：先“独立实现审查改为deepseek-zenmux”，再“文档审核也给deepseek-zenmux模型”。最终所有实际启动的子代理（非引擎测试子任务、`docs/` 同步子代理、独立只读实现审查子代理）全部只使用 `deepseek-zenmux`，未使用 `qwen-flash` 或 `deepseek-qoder`。

### `docs/` 同步子代理（`deepseek-zenmux`）

- 仅修改 11 份 `docs/*.md`（`interface.md`、`integration.md`、`mcp.md`、`architecture.md`、`runbook.md`、`control-protocol.md`、`release.md`、`benchmark.md`、`client.md`、`maintenance-evidence.md`、`quickstart.md`），同步契约 `73`、发行 `0.100.0`、`versionCode 106` 及 `scroll_rebind`、4 值策略、重锚扩面、N3/M3、Part B 候选规则；未改目录指纹、未改 `benchmark.md:247` 测试数据 `105` 与 MCP 协议日期 `2026-07-28`。
- 主代理复核：文件均为有效 UTF-8（替换字符 `U+FFFD` 计数为 0）、`docs/release.md` 的 `source_commit` `5d16eb5` 与 `release/versions.json` 版本冻结基线一致、链接结构保留。
- **独立文档审计门禁未执行**：按用户明确指示“文档审核环节略过。”，未启动第 15 条独立只读文档审计 subagent。本说明与实现提交 `68fc012` 提交说明均已注明。

### 独立只读实现审查（`deepseek-zenmux`）

- 审查范围：`git diff HEAD`（`HEAD=5d16eb5`）及 4 个当时未跟踪新文件（`scroll_rebind.go` 与 3 个测试文件），对照提案 §4/§5/§6.4/§7.2/§8.1 与 AGENTS.md 硬约束。审查者全程只读、未改文件、未跑全量脚本，自跑的 15 个引擎定向测试族及协议/客户端/MCP 定向测试均通过，`GOEXPERIMENT=jsonv2 go build ./...` 通过。
- 审查结论：`IMPLEMENTATION_REVIEW_ISSUES`（0 阻断、1 重要、4 次要、3 建议）。
- 主代理对 8 条意见逐条核实后**全部采纳**并完成代码修正与定向回归：

| 编号 | 级别 | 审查意见要点 | 采纳与落点及验证 |
| --- | --- | --- | --- |
| #1 | 重要 | 2b 遍历候选子树所有文本 `t`，未限定为 `T_orig` 的非动态自身/子树精确文本，可能借用另一同 `ResourceID`/`Role` 控件的独有文本（如“取消”）跨控件误绑 | 采纳：`act_rebind.go` `run()` 阶 2b 仅遍历 `oldExactKeys := countKeys(l.oldSubExact)`（`T_orig` 非动态身份子树精确文本），要求候选 `sub[t] > 0` 且 `comboOld[key]==1 && comboNew[key]==1`；`comboCounts` 只统计 `wanted` 键集。补反向用例 `2b never borrows another same-resource control text`（原逻辑下会误绑 `cWrong` 返回 `Frame!=nil`，修正后 `target_ambiguous` 无目标） |
| #2 | 次要 | T1 `templateControlMatches` 每候选重走原始子树取 `actRebindIdentityTexts`，多处循环缺 64 步 `stopped()` 检查，`subtreeCounts` 在锚点为空仍被求值 | 采纳：`candIdentity` 改取 `candCensus.subtreeCounts(candRawIndex, false)` 缓存键，`l.oldIdentityNonDyn` 与 `skelAnchors`/`card.skelAnchors` 改由 `countKeys(oldSubExact/subExact)` 生成；`topIdentityNode`、`actRebindSubtreeReadable`（加 `stopped` 参数）、`actRebindSubtreeHasReadable`（加 `stopped` 参数）与 `run()` 各阶循环、`reduceCoext` 内层补 64 步停止检查，取消时返回空匹配不产半截目标；`len(anchors)>0` 才计算 `subtreeCounts` |
| #3 | 次要 | Part B `smallTargets × oversized` 双循环调 `isPublicAncestor`（每次分配 map 走父链）复杂度 O(N²·depth) 且内层无停止检查 | 采纳：`act_rejection_diagnostics.go` 沿每个 `smallTarget` 的 `view.info[cur].parent` 链（带 visited 防环与 64 步停止检查）一次标记 `smallTargetAncestors` 集合，再 O(1) 判定 `sc.oversized`（严格祖先语义与 `isPublicAncestor` 一致） |
| #4 | 次要 | `scroll_rebind.go` 池内每个候选调 `prepareScrollScope(..., true)` 都会经 `newScrollOverlayContext` 重扫整树，O(P·N) | 采纳：`ref_overlap_scroll.go` 新增内部入口 `prepareScrollScopeWithOverlay`（`prepareScrollScope` 原签名委托调用，内部对 `overlay == nil` 或 `view`/`projection` 不一致做兜底重建），`planScrollRebind` 传入已建 `overlayCtx`；并在测试中对比复用 `overlayCtx` 与新建 `overlayCtx` 结果 `hard` 数量一致 |
| #5 | 次要 | 无自身/子树非动态身份文本且无 `ResourceID` 的纯匿名按钮在存在唯一父卡片时 `hasAttemptableAnchor` 返回 true（`Attempted=true`），但 `templateControlMatches` 恒不匹配 | 采纳：`hasAttemptableAnchor` 简化为 `len(l.oldIdentityNonDyn) > 0 \|\| l.oldHasRes`（此时再进 T1 分支的目标必不满足 `templateControlMatches` 任一分支，T1 不可能命中）。补 `anonymous target without ResourceID is not attempted via parent card alone`（断言 `decision == (actRebindDecision{})` 且 `apiErr == nil`） |
| #6 | 建议 | 测试覆盖小缺口：`admissionMasks` 注入被池遮挡门禁先拦截未独立证明、组 3/4 回退未测、2a 注释误导 | 采纳：新增 `delegated admissionMasks inject hard blocks beyond pool occlusion gate`（部分 scrim 覆盖候选约 53.4% 宽但右侧留宽通道，`isScrollCandidateOverlayOccluded` 为 false 而 `admissionMasks` 非空，断言每个 admission clip 在 `delegated.hard` 中恰好比 `plain.hard` 多 1 个 `hard` 项且 `prepareScrollScopeWithOverlay` 与 `prepareScrollScope(...,true)` 一致）；新增组 3（`!inForeground && !isGiant` 背景按钮在前两组空时回退成功）与组 4（`!inForeground` 巨型容器在前三组空时回退成功）测试；修正 2a 注释 |
| #7 | 建议 | 死代码 `templateCardMaxScreenPercent` 与 `actRejectionOriginalProfile.ownExact` 未使用 | 采纳：`ownExact` 字段及其初始化/赋值删除（`semScore` 的 `hitOwnExact` 按提案 §4.5 为候选自身文本对原自身/子树精确集命中，`subExact` 已含 `ownExact`，语义不变）；父卡片 50% 屏上限处改用 `rectArea64(clipped)*100 >= screenArea*templateCardMaxScreenPercent` 实际引用常量（数值与 `*2` 完全相等） |
| #8 | 建议 | T1 `innermostPublicNodes` 可能把面积比合规且带卡片锚点的内部大标题/文本节点选成“卡片根”，导致漏掉卡内兄弟按钮 | 采纳：`runTemplateButton` 在归约前用 `gateContainer`（各 `templateTargetGate` 节点的公开父链祖先集合，带已标记早停）过滤 `freshCards` 为 `eligibleCards`，再做 `innermostPublicNodes`。补 `wide inner title carrying card anchor does not hijack minimal card root`（标题面积比 0.76 且带唯一卡片锚点、按钮在标题下方非其后代：原逻辑下归约选中标题致失败，修正后准确重锚到卡 1 内按钮 raw 6） |

- **审查回执与复审留痕说明**：按用户明确指示“不用向子代理说明了，也不用复审了。”，未向实现审查 subagent 发送采纳说明（未用 `SendMessage` 唤醒），也未发起实现复审。上述 8 条采纳明细与理由在本验证记录、提案 §11.2 与实现提交 `68fc012d5a7d356661e92c2688731030a18537cf` 提交说明三处完整留痕（满足规则 22 留痕要求，回执/复审两项按用户指令省略）。

## 7. 干净实现提交上的构建产物与双清单核验

实现提交 `68fc012d5a7d356661e92c2688731030a18537cf` 落盘后工作树干净（`git status --porcelain` 为空），在该提交上执行：

| 命令 | 真实结果 |
| --- | --- |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1` | 构建成功并自动核验通过：`Control APK: ... (25152904 bytes, release=0.100.0, vc=106)`、`PASS manifest=... release=0.100.0 contract=73 vc=106 source_commit=68fc012d5a7d356661e92c2688731030a18537cf tool_catalog=14/d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e signer=85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7` |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` | `PASS`（同一行摘要，`source_commit` 等于 HEAD `68fc012…`，`source_dirty=false`） |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-host-tools.ps1` | `RESULT PASS host-tools manifest=...\build\host-tools-manifest.json release=0.100.0 contract=73 source_commit=68fc012d5a7d356661e92c2688731030a18537cf source_dirty=False probe_sha256=9fcc39c0e44d24be51ab104dd03e0bf24ea060252776e8a0d5772d99c1349834` |
| `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/build-host-tools.ps1 -VerifyOnly` | 两行 `PASS`（release manifest 与 host-tools manifest 均 PASS，工具目录指纹一致 `14/d851794a…`） |

产物精确事实：

| 文件 | 字节数 | SHA-256 | 说明 |
| --- | --- | --- | --- |
| `build/release/control.apk` | `25,152,904` | `c13dde80f27a1bf68d93224da8bafd974539d57dffdf54daea059b024a8becb7` | 正式签名 APK，`0.100.0`/`73`/`106` |
| `build/release/manifest.json` | `1,201` | `395fbf92a29b060c25ba1808caaa888fecd5e6a66719c1ff3a8723768670d69f` | `source_commit=68fc012d5a7d356661e92c2688731030a18537cf`，`source_dirty=false`，`go1.27.1`/`jsonv2`，MCP SDK `v1.8.0`（协议 `2026-07-28`，支持 `2025-11-25`/`2025-06-18`），签名证书 `85d99205f44ffafcb77dfb19cf7832183535b606752b6a5d6547ef9c948e3cb7`，目录指纹 `d851794a27b883c506a8aa25b8703eaba07251ad3fff2208d53ff84564aba84e`（14 工具） |
| `build/mcp-probe.exe` | `10,871,296` | `9fcc39c0e44d24be51ab104dd03e0bf24ea060252776e8a0d5772d99c1349834` | Windows `amd64` 探针，已替换磁盘文件（磁盘替换已验证） |
| `build/host-tools-manifest.json` | `749` | `97d77d731aa97fb4248f535838c3aa9311aa30a2684b5c646382ae645a4c28ce` | `source_commit=68fc012d5a7d356661e92c2688731030a18537cf`，`source_dirty=false` |

四者的 `source_commit` 与工具目录指纹互相一致。所有构建后 `git status --porcelain` 仍为空（工作树干净）。

**探针交付三态区分（AGENTS.md 第 19 条）**：① 磁盘替换：**已完成并验证**（`build/mcp-probe.exe` 与 `host-tools-manifest.json` 同源码构建且 `-VerifyOnly` PASS）；② 独立进程线上验证：**未执行**（最小实机闭环/线上会话验证按用户指示略过，未以探针启动线上 `start` 会话跑 `smoke`）；③ 依赖方切换（外部 Agent 的 MCP 配置更新与重连）：**未执行**（按规则由用户自行处理）。

## 8. Redmi 保数据覆盖安装与非会话只读核验（未做最小实机闭环）

执行方式：主代理亲自执行，使用 `adb -s 17efb04a` 单设备指定；HTTP 请求由临时 PowerShell `.ps1` 脚本内 `Invoke-RestMethod` 发起，令牌通过 `[Environment]::GetEnvironmentVariable('MOBILE_USE_TEST_TOKEN_REDMI','User')` 读入内存后放入请求头，**不回显、不写仓库/日志/验证记录、不作为命令行参数传递**；临时脚本用后已删除。全程未卸载、未清库。

实际输出摘要（真实）：

```text
PRE_HEALTH release=0.99.0 contract=72
--- adb install -r ---
Performing Streamed Install
Success
POST_PKG versionName=0.100.0 versionCode=106 firstInstallTime=2026-12-03 07:59:15
APK_SHA256 local=c13dde80f27a1bf68d93224da8bafd974539d57dffdf54daea059b024a8becb7 device=c13dde80f27a1bf68d93224da8bafd974539d57dffdf54daea059b024a8becb7
LAUNCHER_COMPONENT=com.mobileuse.vnext/.MainActivity
POST_HEALTH status=ok release_version=0.100.0 contract_version=73
STATUS_CONTRACT_73_OK outcome= can_start=False
STATUS_CONTRACT_72_REJECTED http=409 code=contract_mismatch
MCP_FORWARD_TCP_18883_OPEN=True
ALL_INSTALL_CHECKS_PASS
```

补充核对与状态收尾说明：

- 覆盖安装前手机正在运行旧版服务（`/health` 为 `0.99.0`/`72`）。`adb install -r` 返回 `Success` 后，`dumpsys package` 确认 `versionName=0.100.0`、`versionCode=106`，`firstInstallTime=2026-12-03 07:59:15` 与安装前逐字相同（保数据、首次安装时间保留）。
- 设备端 `pm path com.mobileuse.vnext` 对应已安装 `base.apk` 的 `sha256sum` 为 `c13dde80f27a1bf68d93224da8bafd974539d57dffdf54daea059b024a8becb7`，与本地 `build/release/control.apk` 及发布清单记录完全一致。
- 启动 `com.mobileuse.vnext/.MainActivity` 后由 App 启动手机服务，`GET /health` 返回 `status=ok`、`release_version=0.100.0`、`contract_version="73"`；原 `agent_token` 鉴权有效（未出现 `401`），`POST /api/status` 在请求头 `X-Mobile-Use-Contract: 73` 下返回 HTTP 200，在 `X-Mobile-Use-Contract: 72` 下返回 HTTP `409` 且 `error.code=contract_mismatch`。
- 首次 `status` 返回 `can_start=False` 的原因核实：安装前引擎中存在先前遗留会话，APK 覆盖更新服务重启后该会话进入收尾。立即做了一次只读复查（未调用 `start`/`end`/`stop` 干预），返回 `session.state="ended"`、`session.reason="service_restarted"`、`cleanup.state="complete"`、`can_start=true`，确认旧会话已按服务重启正常终结、收尾 complete，无遗留活动会话。
- 手机 HTTP MCP 端口经归属 `17efb04a` 的 `tcp:18883 -> tcp:18882` 转发 TCP 可达（`TcpTestSucceeded=True`）；`adb forward --list` 保持原有两条 `17efb04a` 转发未改动。
- 全程未调用 `/api/start` 创建新会话、未执行任何 `act`（零 `act` 派发）、未触碰屏幕 UI 控件；最后发送 `input keyevent 3`（HOME）使前台回到桌面 Launcher（安装前焦点亦为 Launcher）。未做动态列表点击/滚动重锚、`409` 候选过滤等最小实机闭环（用户明确指示略过）。

## 9. 结论与验证边界汇总

- **已验证**：实现与生成版本一致（`0.100.0`/`73`/`106`）、MCP 14 工具目录指纹不变（`d851794a…`）、`linux/arm64` 交叉编译与 `go vet`、A2/B1 先红后绿、6 个新测试族及审查回归用例与多批定向测试、非引擎全量脚本（20 包全过）、引擎全量首轮 15/16 组通过（1,221/1,222 顶层用例通过，唯一失败项修正后定向 Bubble 16 用例全过）、Android JVM/Vitest（115 项）与 `eval` 离线（85 项）、双清单同提交核验、Redmi 保数据覆盖安装与 `firstInstallTime`/密钥保留、`/health` `0.100.0`/`73`、契约 `73` 接纳与 `72` 拒绝（`409 contract_mismatch`）、设备已装 APK 与清单哈希一致。
- **未验证 / 未执行（均如实标注，不写作通过）**：
  - 修正 `nearest_ancestor_changed` 后的引擎全量脚本整体通过**未复测**（用户指示只做定向修复测试）；
  - 最小实机闭环（真实动态页面重锚生效、线上 `409 target_changed` 候选无巨型占位/语义排序、`status(P)` 无 `candidates` 的端到端行为）**未执行**（用户指示略过，相关结论仅来自单测与定向测试）；
  - Windows 新探针对手机 HTTP MCP 的独立线上 `smoke` 进程验证**未执行**（仅完成磁盘替换与清单核验）；
  - AGENTS.md 第 15 条独立正式文档审计**未执行**（用户指示略过）；实现审查的审查者回执与复审**未执行**（用户指示略过，采纳明细已三处留痕）；
  - 外部 Agent 的 MCP 配置与重连**未执行**（规则 19 默认由用户处理）；真模型 `eval` A/B **未执行**（既定范围外）；
  - 推送 `master`、`v0.100.0` 标签与 GitHub Release **未执行**（用户明确取消）；本地仓库当前保留实现提交 `68fc012d5a7d356661e92c2688731030a18537cf` 与紧随其后的本地归档提交，未推送远端。
