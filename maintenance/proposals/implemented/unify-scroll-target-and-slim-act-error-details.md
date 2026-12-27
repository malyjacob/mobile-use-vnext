# 提案：统一 act.scroll 目标参数为 target，收紧 target_changed 详情并瘦身候选对象

状态：已实现（实现提交 `7209582e3d65ff1a103d9224acd97727496ed930`，2026-12-28）。
实现与验证记录：[unify-scroll-target-and-slim-act-error-details.md](../../verification/unify-scroll-target-and-slim-act-error-details.md)。
基线提交：`fc086c441a7e9c1b60dffd1c95611b388d90a249`（分支 `master`，`2026-12-28`）。
适用范围：HTTP `POST /api/act`、MCP `act`、Go 客户端、探针与 `eval` 调用方的 `scroll` 请求；`act` 全动作 `409 target_changed` 的 `error.details`、`error.message` 与重验恢复日志；`act` 静态 `422` 与动态 `409` 共用的 `error.details.candidates` 对象。
影响范围：`internal/{protocol,engine,mcp,client}` 及测试、`internal/httpapi/app_test.go`、`scripts/mcp-probe`、`eval/tests`、`android-control/test-target` 测试脚本、`release/versions.json` 与版本生成文件、正式文档 `docs/{interface,mcp,integration,client,runbook,architecture,release,control-protocol,quickstart,benchmark,maintenance-evidence}.md` 及发布交付物。不改动 Android 控制 App 业务代码与 Web 界面（仅由 `scripts/generate-version.ps1` 同步 3 份版本生成文件）、固定 `uiautomator` 制品、`internal/httpapi` 生产代码、`internal/eventlog` 白名单与 `skills/mobile-use/SKILL.md`。
契约（`/api/*` 字段与 `contract_version`）：改变。`act(kind=scroll)` 删除 `container` 改用 `target`（不双读、不留别名）；`409 target_changed` 的 `error.details` 移除 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`，统一收敛为 `reason` + 可选新帧 `blocking_refs`/`candidates`；`error.details.candidates` 移除 `role`/`actions`/`bounds`，收紧为 `{ref, relation, executable[, tap_confidence]}`；共同契约拟由 `76` 升至 `77`（发行号 `0.105.0 → 0.106.0`，Android `versionCode 111 → 112`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/protocol/{requests,encode,errors,tap_confidence,argument_diagnostics,argument_rules}.go`、`internal/engine/{act,act_recovery,act_rejection_diagnostics,act_target_shared,scroll,gesture,tap_scope,preview_hud}.go`、`internal/mcp/schema.go`、`scripts/mcp-probe/{catalog,checks,tap_confidence}.go`、`release/versions.json`）。

---

## 0. 摘要

分诊为公开契约取舍。经讨论已就三项联动变更达成共识并在一次契约升级（`76 → 77`）内交付：
1. 将 `act(kind=scroll)` 的请求参数由 `container` 统一为 `target`（同步收拢 Go 内部 `Operation.Container` 至 `Operation.Target`），消除扁平 `act` Schema 中的重复目标定义与跨分支记错摩擦；
2. 收紧并统一 `act` 全部空间动作的 `409 target_changed` `error.details` 与 `error.message`：移除重复与旧帧污染键（`phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`），使 `error.details` 内全部 `ref` 严格归属新交付 `O`，按 9 类封闭 `reason` 统一可控错误文案，并补齐失败恢复策略逐条写入既有 `act.auto_recovery` 事件日志；
3. 将静态 `422` 与动态 `409` 共用的 `error.details.candidates` 瘦身为 `{ref, relation, executable[, tap_confidence]}`，剔除与树正文重复的 `role`/`actions`/`bounds`。

本案不改动滚动规划/重验/自动恢复算法、不改动 `Result.auto_recovery` 顶层字段、不改动 `snap(strict=true)` 响应、不扩充 `eventlog` 白名单（不向日志写 `ref`），也不保留 `container` 或旧 `candidates` 字段的兼容双读。

---

## 1. 问题

### 1.1 现象与代价

1. **`act.scroll` 孤立使用 `container` 引发扁平 Schema 冗余与跨分支误用**：
   - `act` 在契约 74（[flatten-act-request.md](flatten-act-request.md)）拍平为单一属性表后，8 个动作中 `tap`/`long_press`/`text`/`double_tap`/`pinch` 共 5 个使用 `target`，唯独 `scroll` 使用 `container`，且两者的 JSON Schema 结构与字段描述逐字重复。
   - 引擎早在后续演进中支持了非滚动子节点向上提升、包装壳下探与轴向回退，当初契约 10 用 `container` 强制“只能传 `role=scroll`”的硬前提已松绑。调用方在 `scroll` 上按惯性传 `target` 虽在认领前静态拒绝（不消费 `O`），但每次 `422 invalid_request`（`field_not_allowed`）均消耗一整轮模型推理与 MCP 往返。
2. **`409 target_changed` 的 `error.details` 新旧 `O` 引用混杂、冗余键多且跨动作割裂**：
   - 一次典型的 `tap` 重验拒绝在 MCP `text` 模式下产出单行 `error.details=` 达 463 字节（132 `o200k_base` token）：同一 JSON 对象中同时混合了已退役旧 `O` 的 `original_ref`/`changed_ref` 与刚交付新 `O` 的 `blocking_refs`/`candidates`，没有任何字段前缀或标记区分归属帧。
   - `phase="revalidate"` 与顶层 `Result.Phase`（`result v4` 头行 `phase=revalidate`）重复；`kind`/`original_ref` 纯属请求回声；`recovery_attempted` 暴露内部策略史（在 `tap` 失败时甚至出现 `container_rebind` 术语）；且 `swipe`/`double_tap`/`pinch` 只给 `reason`，与 `tap`/`long_press`/`text`/`scroll` 的 8 键大对象形状分裂。
   - `tap`/`long_press`/`text` 的 9 类不同 `reason`（如 `scope_blocked` 被遮挡、`capability_changed` 不可操作、`target_ambiguous` 多解歧义）全部共用一句笼统的 `"目标元素已变化，本次未派发；若已返回新 O 请先读新页，否则 observe 刷新后重新定位"`，与 `scroll`（5 套）和 `double_tap`/`pinch`（2 套）的细化文案风格不一。
   - 此外，`act` 重验失败时的 `act.auto_recovery` 日志当前只记录 `attempted[len(attempted)-1]`，当第 1 帧重锚失败并继续进入第 2 帧 `transient_retry` 仍失败时，第 1 次失败策略未写入日志。
3. **`error.details.candidates` 与紧邻的公开树高度重复**：
   - 每项候选固定输出 6–7 键（`ref`/`role`/`actions`/`bounds`/`relation`/`executable` 及可选 `tap_confidence`），4 项静态 `422` 详情达 561 字节（167 `o200k_base` token）。
   - 无论静态 `422`（调用方持有原 `O`）还是动态 `409`（响应紧邻附带新 `O` 的 `tree v8`），`role` 与 `actions` 均已在树中给出，`executable=true` 已直接证明候选支持当前请求动作，而像素 `bounds` 正是紧凑树刻意省略的噪音。

### 1.2 证据链

#### 通路一：`act.scroll` 的 `container` 与 `target` 重复链
- 协议结构体与解码：[requests.go:372-388](../../../internal/protocol/requests.go#L372-L388) 将 `Operation.Container` 定义为与 `Operation.Target` 完全相同的 `*Target`；[requests.go:1188](../../../internal/protocol/requests.go#L1188) 与 [requests.go:1341-1371](../../../internal/protocol/requests.go#L1341-L1371) 在 `scroll` 分支读取 `raw.Container` 并拒绝 `raw.Target`；[encode.go:421-462,563-595](../../../internal/protocol/encode.go#L421-L462) 单独维护 `validateContainer` 并写出 `"container"`（注意 `writeTargetOrPoint` 本身不校验空 `ref` 或负坐标，[encode_test.go:467,478](../../../internal/protocol/encode_test.go#L467) 反向依赖 `validateContainer`）。
- 参数诊断：[argument_diagnostics.go:52,65](../../../internal/protocol/argument_diagnostics.go#L52) 与 [argument_rules.go:32](../../../internal/protocol/argument_rules.go#L32) 将 `container` 列为 `act` 独立属性及 `scroll` 必填成员。
- MCP 目录与探针：[schema.go:578-598](../../../internal/mcp/schema.go#L578-L598) 的 `target` 与 [schema.go:668-688](../../../internal/mcp/schema.go#L668-L688) 的 `container` 定义与描述完全一致；[scripts/mcp-probe/catalog.go:152,175,218-225](../../../scripts/mcp-probe/catalog.go#L152) 与 [checks.go:431-433](../../../scripts/mcp-probe/checks.go#L431-L433) 及 [eval/tests/test_discovery_projection.py:91,133,144](../../../eval/tests/test_discovery_projection.py#L91) 锁死 `container` 及目录摘要。
- 引擎实际语义：[scroll.go:419-454,532-650](../../../internal/engine/scroll.go#L419-L454) 在入口检查 `operation.Container == nil` 与 `operation.Target != nil`，随后即对非滚动子节点执行祖先提升与内层下探，并对横向/轴向冲突执行父链回退与唯一内层委托；`act.go:735`、`act_recovery.go:18-27`、`act_rejection_diagnostics.go:242-246`、`preview_hud.go:451-536` 为仅存的 4 处其他 `.Container` 生产读取点；同时 [act_rejection_diagnostics.go:53-56](../../../internal/engine/act_rejection_diagnostics.go#L53-L56) 以 `operation.Target != nil` 门控坐标 `point_changed` 的跨窗阻塞扫描，收拢 `Operation.Container` 后须显式守卫避免改变坐标 `scroll` 的既有行为。

#### 通路二：`409 target_changed` 详情、文案与恢复日志链
- 详情注入割裂：[act_recovery.go:29-35,156-165](../../../internal/engine/act_recovery.go#L29-L35) 仅对 `tap`/`long_press`/`text`/`scroll` 附加 `phase="revalidate"`、`kind`、`original_ref`（旧 `O`）与 `recovery_attempted`；`swipe`（[act.go:2193-2195](../../../internal/engine/act.go#L2193-L2195)）与 `double_tap`/`pinch`（[gesture.go:109-117](../../../internal/engine/gesture.go#L109-L117)）只产出 `reason`；`snap(strict=true)`（[snap_strict.go:11-13](../../../internal/engine/snap_strict.go#L11-L13)）无 `details`。全仓核查确认除 `act_recovery.go:158-160` 外，无任何其他错误生产方写入 `details.phase`/`details.kind`/`details.original_ref`。
- 新旧 `ref` 混杂：[act_target_shared.go:241-248,314-398](../../../internal/engine/act_target_shared.go#L241-L248) 在 `lineage_changed` 时向 `error.details` 写入旧 `O` 的 `changed_ref`（由 [act.go:1353,1471,1474](../../../internal/engine/act.go#L1353) 与 [scroll.go:1106](../../../internal/engine/scroll.go#L1106) 调用）；[act_rejection_diagnostics.go:15-88](../../../internal/engine/act_rejection_diagnostics.go#L15-L88) 又在首响交付新 `O` 后向同一个 `resultErr.Details` 写入新 `O` 的 `candidates` 与 `blocking_refs`。
- 错误文案不齐与死代码：[act.go:1187-1191](../../../internal/engine/act.go#L1187-L1191) 让 `tap`/`long_press`/`text` 全部 9 类原因共用 `targetChangedMessage = "目标元素已变化，本次未派发"`；[scroll.go:1105-1238](../../../internal/engine/scroll.go#L1105-L1238) 与 [gesture.go:109-117](../../../internal/engine/gesture.go#L109-L117) 各自维护分散文案；[tap_scope.go:198-200](../../../internal/engine/tap_scope.go#L198-L200) 的 `tapTargetChanged()` 与 [act_target_shared.go:48](../../../internal/engine/act_target_shared.go#L48) 的 `staticReasonCompetingScrollContainers` 已无生产调用。
- 日志覆盖缺口与白名单边界：[act.go:406-425](../../../internal/engine/act.go#L406-L425) 在失败退出时只写一条 `act.auto_recovery`，且 `strategy` 仅取 `attempted[len(attempted)-1]`，丢失第 1 帧已尝试的重锚策略；同时 [eventlog/log.go:233-237](../../../internal/eventlog/log.go#L233-L237) 与 [eventlog/log_test.go:228](../../../internal/eventlog/log_test.go#L228) 明确禁止任何 `ref`/`changed_ref` 进入事件日志（日志仅记 `act.target` 的 `reason="lineage_changed"` 与 `act.auto_recovery` 的 `strategy`/`attempt`/`outcome`/`reason`）。

#### 通路三：`candidates` 生产与校验链
- 单一生产点：[act_target_shared.go:637-729](../../../internal/engine/act_target_shared.go#L637-L729) 的 `buildActionCandidates` 同时服务全部静态 `422`（[tap_scope.go](../../../internal/engine/tap_scope.go)、[scroll.go](../../../internal/engine/scroll.go)、[scroll_overlay.go](../../../internal/engine/scroll_overlay.go)、[scroll_touch_layers.go](../../../internal/engine/scroll_touch_layers.go)）与动态 `409`（[act_rejection_diagnostics.go:43,50,256,556](../../../internal/engine/act_rejection_diagnostics.go#L43)），固定写入 `ref`/`role`/`actions`/`bounds`/`relation`/`executable` 及可选 `tap_confidence`。
- 两处校验点：[decode_response.go:154-159](../../../internal/protocol/decode_response.go#L154-L159) 调用 [tap_confidence.go:148-197](../../../internal/protocol/tap_confidence.go#L148-L197) 的 `validateCandidateDetails`，严格校验上述 6/7 键并借助 `actions`/`role` 核验 `tap_confidence`；[scripts/mcp-probe/tap_confidence.go:12-53](../../../scripts/mcp-probe/tap_confidence.go#L12-L53) 复用同一树节点闭包检查 `details["candidates"]`，同样依赖 `actions` 存在。

### 1.3 为什么直觉会出错

- **“同时保留 `container` 和 `target` 作为别名，避免破坏性升级”**：违背本仓库“不双读、不留别名”的严格接入契约；且在扁平 `act` Schema 下保留 `container` 无法消除顶层重复定义，还会引入两者同时传入的歧义分支。
- **“把 `changed_ref` 也挪进 `eventlog`”**：直接违反工程约束第 10 条及 [eventlog/log.go:235](../../../internal/eventlog/log.go#L235) 硬禁令——节点 `ref` 绝不允许写入事件日志。日志里保留 `act.target` 的 `reason=lineage_changed` 与 `act.auto_recovery` 的每步策略即可，不必也不得把旧 `ref` 写进日志。
- **“只删 `candidates` 里的 `bounds`/`role`/`actions`，忘记改 `tap_confidence` 校验器”**：`validateCandidateDetails` 与探针 `checkTapConfidence` 当前都要求 `candidates` 带 `actions`/`role`/`bounds` 来反推 `tap_confidence` 合法性；不联动更新会导致所有客户端解码与探针直接报 `invalid_response` / `invalid_tap_confidence`。
- **“在 `target_changed` 的 `error.message` 里按当次是否交付了新 `O` 写死‘已返回新 O’”**：`finishWithError` 会把 `apiErr.Public()` 持久化到 `op.Error` 供 `status(P)` 与重复 `P` 重放，而重放响应永远不附带 `observation`；若消息写死“已返回新 O”，`status(P)` 重放时就会与事实矛盾。消息必须保持首响与重放双侧皆真。
- **“把 `no_scroll_container`、`container_rebind` 或日志 `container_proven` 一并改名”**：这些名称表达的是 UI 滚动容器/点击容器的领域语义，并非请求参数名，改名不仅扩大无关契约破坏面，还会降低语义清晰度（例如 `no_scroll_target` 反而不如 `no_scroll_container` 准确）。

---

## 2. 目标与非目标

### 目标
1. **统一 `act.scroll` 目标参数**：HTTP `/api/act`、MCP `act`、Go `protocol.Operation` 与探针/`eval`/夹具全部改用 `target`，移除 `container`（拒绝旧键、无别名）；在工具描述中明确 `scroll.target` 指向要滚动的容器或其内部元素/坐标，避免“scroll to target”误解。
2. **清理并统一 `act` `409 target_changed`**：
   - `error.details` 删除 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`，7 种空间 `act` 动作统一使用 `{reason[, blocking_refs][, candidates]}`，保证响应中所有 `ref` 均严格属于新交付 `O`；
   - 9 类封闭 `reason` 经统一受控文案表生成准确、简洁、首响/重放一致的 `error.message`；
   - 重验失败时将本次尝试过的每一项恢复策略完整记录到 `act.auto_recovery` 事件日志（复用现有白名单键，零新增键、零 `ref`）；
   - 清理死代码 `tapTargetChanged()` 与 `staticReasonCompetingScrollContainers`。
3. **统一瘦身 `error.details.candidates`**：静态 `422` 与动态 `409` 均只输出 `{ref, relation, executable[, tap_confidence]}`（`relation` 保持 5 值封闭集），同步更新协议解码校验、探针与正式文档。
4. **整组交付**：契约升至 `77`（发行 `0.106.0`、Android `versionCode 112`），完成全量测试、文档审计、手机单 APK 保数据覆盖安装、最小实机闭环及 Windows `build/mcp-probe.exe` 同源替换与双端口独立验证。

### 非目标
- 不保留 `container` 请求键、`changed_ref`/`recovery_attempted` 详情键或旧 `candidates` 字段（`role`/`actions`/`bounds`）的双读兼容。
- 不改动 `Result.auto_recovery` 顶层结构（成功恢复时的 `strategy`/`original_ref`/`recovered_ref`/`attempts` 原样保留）。
- 不改动 `snap(strict=true)` 的 `409 target_changed` 行为与文案（其非 `act` 重验且不交付新 `O`）。
- 不改动 `no_scroll_container`、`container_rebind`、`container_changed`、`container_role`/`container_proven`、静态 `422` 其余字段（`scope`/`scope_ref`/`target_actions`/`ancestor_ref`/`ancestor_actions`/`target_center`）及 `text` 阶段错误组（`stage`/`reason`/`dispatch`/`candidate_count`）。
- 不改动滚动规划、轴向兼容、遮挡判定、重验 Tier 1–5、重锚策略、`result v4` 文本外壳文法、Android 控制 App 或固定 `u2.jar`。
- 不向 `eventlog` 添加任何 `ref` 或新增白名单键。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 什么都不做 | 保留 `scroll.container`、8 键 `target_changed` 与 7 键 `candidates` | 零改动 | 扁平 `act` 持续存在 `target`/`container` 重复与误传；`target_changed` 持续混杂新旧 `O` ref 且单行膨胀；失败重锚首步仍缺日志 |
| R2 仅改对外 `scroll.container → target` | 保留 Go `Operation.Container`，不动 `target_changed` 与 `candidates` | 仍要升一次破坏性契约与走完整发版；代码内长期留存两套命名 | 很快还要为清理 `target_changed`/`candidates` 再升一次契约，重复承担发布与客户端刷新成本 |
| **R3 一次契约升级内三项联动收口（选定）** | `scroll.container → target`（含 Go `Operation` 收拢）+ `target_changed` 详情/文案/日志统一 + `candidates` 瘦身 | 一次契约切换（`76 → 77`）；约 12 个生产文件与对应单测/探针/文档迁移；候选解码层不再在对象内部交叉校验 `tap_confidence` 与 `actions`/`role` | 需所有调用方刷新工具目录并同步客户端/探针；依赖旧 `candidates.bounds` 或 `details.recovery_attempted` 的历史脚本需同步改写 |

**选择理由**：三项均属于 `act` 公开契约收口且共享同一轮破坏性升级与发布窗口。用户已明确确认采纳 R3（B+C 联动，且 `recovery_attempted` 走日志、移除 `changed_ref`）。合并交付既摊薄发版成本，又使 Go 内部与公开契约彻底对齐。

---

## 4. 判据

### 4.1 `act.scroll` 目标参数契约
1. 顶层请求仅接受 `reference`、`kind: "scroll"`、`target`、`direction`，以及可选的 `amount`、`image`、`watch`、`wait_for`。
2. `target` 沿用既有 `target` 规则（`{ref}` 或 `{x,y}` 二选一封闭对象：MCP Schema 约束 `ref` 为 1–64 字节，`parseTarget` 拒绝空串与负坐标，禁止混传与显式 `null`）。
3. 携带 `container`（无论何值，含 `null`）均在认领前返回 `422 invalid_request`（`details.reason="unknown_field"`）；携带 `bubble`、`assume_action`、`from`、`to`、`key`、`modifiers`、`text`、`duration_ms`、`auto_submit`、`submit_ref` 均返回 `422 invalid_request`（`details.reason="field_not_allowed"`），原 `O` 保持 `ready`。
4. Go `protocol.Operation` 删除 `Container` 字段，所有 6 个单目标动作（`tap`/`long_press`/`text`/`scroll`/`double_tap`/`pinch`）统一读写 `Operation.Target`。
5. MCP `act` `inputSchema` 删除 `properties.container`；在工具 `description`、`properties.kind.description` 与 `properties.target.description` 中明示 `scroll` 的 `target` 指代滚动容器或其内部节点/坐标（而非要滚动寻找到的终点元素）：
   - `act` 描述：`scroll: target ({ref} of scroll container or item inside it, or {x,y}), content direction to reveal, optional amount (default page). Compare edge items with effect (missing = unknown).`
   - `kind.description`：`... scroll: target (scroll container, item inside it, or x,y) and direction, optional amount. ...`
   - `target.description`：`{ref} (preferred) or {x,y}; never mix. For scroll, targets the container or an item inside it (not a destination to reveal).`

### 4.2 `act` `409 target_changed` 详情、文案与日志判据
1. **统一 `error.details` 封闭集合**（覆盖 `tap`/`long_press`/`text`/`scroll`/`swipe`/`double_tap`/`pinch` 全部 7 种空间动作）：
   - 必出 `reason`：取既有 9 值封闭枚举（`child_changed`、`target_missing`、`target_ambiguous`、`lineage_changed`、`capability_changed`、`scroll_scope_changed`、`trajectory_blocked`、`scope_blocked`、`point_changed`）。
   - 可选 `blocking_refs`（最多 3 个公开 `ref`）与 `candidates`（最多 4 个瘦身候选对象）：仅在 `tap`/`long_press`/`text`/`scroll` 的**首次响应且成功交付新 `ready O`** 时基于新 `O` 计算附加，绝不写入持久化 `op.Error`，`status(P)` 与重复 `P` 永不携带。坐标 `scroll` 在 `point_changed` 时保持既有行为，不进入普通坐标的 `changedPointBlockingRefs`（[act_rejection_diagnostics.go:53](../../../internal/engine/act_rejection_diagnostics.go#L53) 显式加 `&& operation.Type != "scroll"`）。
   - **彻底移除键**：`phase`、`kind`、`original_ref`、`changed_ref`、`recovery_attempted` 均不再写入任何 `error.details`，并从 [errors.go](../../../internal/protocol/errors.go#L15) 与 [docs/interface.md](../../../docs/interface.md#L95) 白名单中删除。由此保证 `409 target_changed` `error.details` 内出现的全部 `ref` 严格归属新交付 `O`。
2. **统一受控 `error.message` 表**（固定后缀 `targetChangedSuffix = "；请先读新 O 或按 recovery 重新定位"`，首响与重放双侧皆真，不含 Markdown 反引号或用户内容）：

| `reason` | 受控 `error.message` |
| --- | --- |
| `target_missing` | `目标在最新界面已不存在，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `target_ambiguous` | `最新界面存在多个匹配目标，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `lineage_changed` | `目标所在结构已变化，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `child_changed` | `目标内部子元素已变化，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `capability_changed` | `目标已不可执行该操作，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `scope_blocked` | `目标在最新界面被遮挡，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `scroll_scope_changed` | `滚动容器区域已变化，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `trajectory_blocked` | `最新界面无安全手势轨迹，本次未派发；请先读新 O 或按 recovery 重新定位` |
| `point_changed` | `目标点所在窗口或归属已变化，本次未派发；请先读新 O 或按 recovery 重新定位` |

   - 内部哨兵 `submitFrameDisabledError()`（[act_target_shared.go:112](../../../internal/engine/act_target_shared.go#L112)）仅在 `text_submit.go:1000` 内部映射为 `409 text_submit_not_executed`，永不作为公开 `CodeTargetChanged` 暴露；其继续携带内部 `reason="submit_disabled"` 与默认可控文案。
3. **重验恢复日志完整化（仅失败路径逐条落盘）**：
   - 重验期间在内存切片中按时间顺序暂存每一步**实际已进入且未通过**的零派发恢复尝试记录（含 `strategy`/`attempt`/`outcome`/`reason`；重锚步骤严格以 `decision.Attempted` 为准且 `strategy` 非空，守卫早退导致 `Attempted == false` 时不记录、`scroll_rebind` 固定使用 `scroll_rebind`）：
     - 若后续某步成功恢复进入派发（`revalidateErr == nil`），仅维持既有单条 `Debug` + `outcome="proven"` 的 `act.auto_recovery` 日志，不刷写此前的中间失败记录（保持成功恢复路径日志数量与 `act_revalidate_transient_test.go:165` 口径一致）；
     - 若最终以错误退出（`revalidateErr != nil`，含 `pauseInterruptible` 中断与 `act.go:399-404` 的 `continuedTextSource` 后置拒绝），按暂存顺序逐条写入 `act.auto_recovery`（`Warn`，字段限定既有白名单 `strategy`/`attempt`/`outcome`/`reason`/`ms`/`operation_id`/`observation_id`）；每条的 `reason` 优先取该步自身返回错的 `reason`（`rebindErr` 或 `revalidateErr`），缺失时回退到触发该步的原 `reason`。
   - `lineage_changed` 的归因仍由既有 `act.target` 事件记录 `reason="lineage_changed"`；严守日志白名单，不记录任何 `ref`。
4. **死代码清理**：删除 [tap_scope.go:198-200](../../../internal/engine/tap_scope.go#L198-L200) 的 `tapTargetChanged()` 与 [act_target_shared.go:48](../../../internal/engine/act_target_shared.go#L48) 的 `staticReasonCompetingScrollContainers`，删除 `attachChangedRef`、`changedPublicAncestorRef`、`changedStructureCandidate`、`maxChangedRefAncestors` 及 `bubbleRelationChangedError` 中的 `changed_ref` 写入（`bubbleRelationChangedError` 直接收口为 `targetChangedByReason(targetChangedReasonLineageChanged)`）。

### 4.3 `error.details.candidates` 瘦身与校验判据
1. **统一结构**（同时适用静态 `422` 与动态 `409`，最多 4 项）：
   - 必填：`ref`（`ValidPublicRef` 合法公开节点号）、`relation`（封闭 5 值：`child`/`ancestor`/`overlapping`/`competing`/`page_scroll`）、`executable`（布尔，代表按本次请求动作的干跑结果）。
   - 可选：`tap_confidence`（仅 `declared` 或 `inferred`；`native` 与非 `tap` 节点省略；引擎生产侧只在节点自身 `TapConfidence` 为 `TapDeclared`/`TapInferred` 时写入）。
   - 禁止出现 `role`、`actions`、`bounds` 或任何其他未声明键（`label`/`value`/`text` 继续严禁出现）。
2. **协议解码校验**（[tap_confidence.go:148-197](../../../internal/protocol/tap_confidence.go#L148-L197) `validateCandidateDetails`）：
   - 拒绝长度 `> 4`、非对象项、非上述 4 键的任意成员（含旧 `role`/`actions`/`bounds`）、非法 `ref`（空或非 `ValidPublicRef`）、非法 `relation`（不在 5 值封闭集内）、非布尔 `executable`。
   - `tap_confidence` 存在时须为合法 `TapConfidence` 字符串（拒绝 `null`/非串/未知值）；显式 `"native"` 在解码时归一化删除，与 `Node`/`ReadNode` 口径一致。
3. **探针校验**（[scripts/mcp-probe/tap_confidence.go](../../../scripts/mcp-probe/tap_confidence.go)）：
   - 树节点（`obs.tree`）与补看（`inspection`）保持原有对 `actions`/`role`/`context`/`chain` 的 `tap_confidence` 交叉校验；
   - `error.details.candidates` 改走独立的候选校验函数：当 `"candidates"` 键存在时，拒绝非数组（含 `null`）与长度 `> 4`，逐项核验 4 键闭集、`ValidPublicRef`、`relation` 5 值、`executable` 布尔及可选 `tap_confidence ∈ {"declared","inferred"}`。

---

## 5. 算法

### 5.1 请求接入与编码流

```text
HTTP / MCP JSON
  → DecodeAct (strict jsontext + RejectUnknownMembers)
     ├─ 出现 container → 422 invalid_request (unknown_field, O 保持 ready)
     ├─ kind=scroll 缺少 target 或带 bubble/assume_action/from/to/key/text/duration_ms/auto_submit/submit_ref
     │    → 422 invalid_request (missing_field / field_not_allowed, O 保持 ready)
     └─ kind=scroll 且 target 合法 ({ref} 或 {x,y})
          → Operation{Type:"scroll", Target: target, Direction: dir, Amount: amt}
  → ValidateEffectiveDefaults (scroll 拒绝 bubble/assume_action/auto_submit/submit_ref/modifiers)
  → Engine.Act → resolveScrollPlan(obs, operation.Target) → 原有静态规划/认领/重验/派发
```

### 5.2 重验失败、逐策略日志与交付流

```text
failedAttempts := []recoveryAttemptLog{}  // 仅当最终 revalidateErr != nil 时按序落盘
Attempt 1: revalidate(obs, op)
  ├─ 通过 → commitActDispatch → dispatch
  └─ 409 target_changed(r1):
       ├─ 若可首帧重锚 (scroll_rebind / container_rebind / text_rebind):
       │    尝试内存重锚 → (decision, rebindErr)
       │    ├─ rebindErr == nil && decision.Frame != nil:
       │    │    revalidateErr = nil; autoRecovery = {strategy, attempts: 1, ...} → 跳出循环
       │    ├─ rebindErr != nil && rebindErr.Code != target_changed (STOP/display/foreground/hierarchy):
       │    │    revalidateErr = rebindErr
       │    │    若 decision.Attempted && strategy != "":
       │    │      append(failedAttempts, {strategy, attempt:1, outcome:"failed", reason: errReason(rebindErr, r1)})
       │    │    跳出循环
       │    └─ 其余 (未命中或仍 target_changed，含 ProofChanged):
       │         若 decision.Attempted && strategy != "":
       │           append(failedAttempts, {strategy, attempt:1, outcome:"rejected", reason: errReason(rebindErr, r1)})
       │         若 ProofChanged: revalidateErr = rebindErr → 跳出循环
       ├─ 若可瞬态重试且仍获授权:
       │    if !pauseInterruptible(150ms):
       │      append(failedAttempts, {strategy:"transient_retry", attempt:1, outcome:"failed", reason: r1}) → 跳出循环
       │    Attempt 2: revalidate(obs, op)
       │    ├─ 通过 → commitActDispatch(auto_recovery{transient_retry, attempts:2}) + log Debug(proven) → dispatch
       │    └─ 失败 (err2):
       │         outcome2 = "rejected" if err2.Code==target_changed else "failed"
       │         append(failedAttempts, {strategy:"transient_retry", attempt:2, outcome:outcome2, reason: errReason(err2, r1)})
       │         若 err2.Code == target_changed && hasActRevalidationDetails(kind) && 可重锚:
       │           尝试 Attempt 2 内存重锚 → (decision2, rebindErr2)
       │           ├─ rebindErr2 == nil && decision2.Frame != nil:
       │           │    revalidateErr = nil; autoRecovery = {strategy2, attempts:2, ...}
       │           └─ 失败:
       │                若 decision2.Attempted && strategy2 != "":
       │                  o = "rejected" if (rebindErr2==nil || rebindErr2.Code==target_changed) else "failed"
       │                  append(failedAttempts, {strategy2, attempt:2, outcome:o, reason: errReason(rebindErr2, errReason(err2, r1))})
       │                若 rebindErr2 != nil: revalidateErr = rebindErr2
       ├─ 后置 text 来源复核 (act.go:399-404):
       │    若 revalidateErr == nil && kind=="text" && tapFrame.rebound && continuedTextSource 失败:
       │      prevAttempts := autoRecovery.Attempts; autoRecovery = nil
       │      revalidateErr = targetChangedByReason("capability_changed")
       │      append(failedAttempts, {strategy:"text_rebind", attempt:prevAttempts, outcome:"rejected", reason:"capability_changed"})
       └─ 最终 revalidateErr != nil:
            按序为 failedAttempts 中每条记录写 act.auto_recovery Warn 日志 (仅白名单键，零 ref)
            进入 finishActRevalidation:
              ├─ 权限复核失效 → 替换为 stoppedActRevalidation()
              ├─ apiErr.Details 仅保留 reason (不注入 phase/kind/original_ref/changed_ref/recovery_attempted)
              ├─ 尝试 deliverRejection → 得到 public O & publishedObs
              ├─ finishWithError(op, "revalidate", apiErr)  // op.Error 持久化只含 {reason}
              └─ 若 apiErr.Code==target_changed && hasActRevalidationDetails(kind) && public!=nil && publishedObs!=nil:
                   attachActRejectionDiagnostics(result.Error, ...)  // 仅修改首响副本，附加新帧 blocking_refs & 瘦身 candidates
```

### 5.3 撤销、超时、预算耗尽与重放边界
- **STOP / 撤权 / 截止到期**：沿用既有 `actRevalidationAuthorized` 与 `work.Ctx.Err()` 守卫，任何时刻撤权均立即返回 `409 control_revoked`（不附新 `O`、不跑候选收集）。
- **交付失败（如 `tree_too_large`/`stale_screen`）**：`public == nil`，跳过 `attachActRejectionDiagnostics`，`error.details` 仅含 `reason`，`recovery` 按既有规则投影 `observe(P, retired)`。
- **候选收集预算耗尽或取消**：`ctx.Err() != nil` 立即中止并省略 `candidates`/`blocking_refs`，不阻断错误返回。
- **`status(P)` 与重复 `P` 重放**：读取持久化的 `op.Error`（仅含 `reason` 与受控 `message`），不附带 `observation`、`candidates` 或 `blocking_refs`，与首响的 `message` 保持一致且不矛盾。

---

## 6. 实现方案

### 6.1 接口与文件

| 模块 / 文件 | 改动内容 |
| --- | --- |
| `internal/protocol/requests.go` | 删除 `Operation.Container` 与 `rawOperation.Container`；`parseOperation` 的 `scroll` 分支解析 `raw.Target` 到 `op.Target` 并显式拒绝 `HasAssumeAction`/其他外分支键；清理 `ValidateEffectiveDefaults` 与 `hasForeignGestureMembers` 中的 `o.Container` 引用 |
| `internal/protocol/encode.go` | `scroll` 分支检查并编码 `op.Target` 为 `"target"`；将 `validateContainer` 重命名为 `validateScrollTarget` 以继续在编码期拒绝空 `ref` 与负坐标；清理其他分支对 `op.Container` 的判空 |
| `internal/protocol/argument_diagnostics.go`、`argument_rules.go` | `argumentMembers["act"]` 移除 `"container"`；`actionMembers["scroll"]` 改为 `{"target","direction","amount"}`；`required` 移除 `"container"` |
| `internal/protocol/errors.go` | 更新白名单注释：移除 `phase`、`kind`、`original_ref`、`changed_ref`、`recovery_attempted`；更新 `candidates` 为 3–4 键说明 |
| `internal/protocol/tap_confidence.go` | 收紧 `validateCandidateDetails` 为封闭 4 键（`ref`/`relation`/`executable`/`tap_confidence`），校验 `ValidPublicRef`、5 值 `relation` 枚举与合法 `tap_confidence`（显式 `native` 归一化移除） |
| `internal/engine/act_target_shared.go` | 新增统一 `targetChangedByReason(reason)` 与受控文案表，收紧 `targetChangedSuffix`；移除 `staticReasonCompetingScrollContainers`、`attachChangedRef`、`changedPublicAncestorRef`、`changedStructureCandidate`、`maxChangedRefAncestors`；简化 `bubbleRelationChangedError`；更新 `buildActionCandidates` 输出 `{ref, relation, executable[, tap_confidence]}` |
| `internal/engine/act_recovery.go` | `actOriginalRef` 直接读 `operation.Target`；保留 `hasActRevalidationDetails(kind)` 用于 `auto_recovery` 与首响诊断门控；`finishActRevalidation` 移除 `phase`/`kind`/`original_ref`/`recovery_attempted` 注入 |
| `internal/engine/act.go`、`scroll.go`、`gesture.go`、`tap_scope.go`、`act_rejection_diagnostics.go`、`preview_hud.go`（及经薄辅助函数受益的 `act_rebind.go`/`scroll_rebind.go`/`point.go`/`point_window.go`/`act_point_touch_layers.go`） | `operation.Container` 全部收拢为 `operation.Target`（`scroll.go:422` 去掉 `operation.Target != nil` 异分支判错，`act_rejection_diagnostics.go:53` 增加 `&& operation.Type != "scroll"` 保持坐标 `scroll` 既有诊断边界）；`tapTargetChangedReason`/`targetChangedAtPoint` 与 `scroll.go`/`gesture.go` 统一委托 `targetChangedByReason`；删 `tapTargetChanged()` 与 `attachChangedRef` 调用；`act.go` 按 §5.2 暂存并在失败路径逐条落盘 `act.auto_recovery` 日志 |
| `internal/mcp/schema.go` | 删除 `act` Schema 的 `properties.container`；按 §4.1 更新 `act`、`kind` 与 `target` 描述 |
| `scripts/mcp-probe/{catalog,checks,tap_confidence}.go` | 移除 `container` Schema 校验与 `"container=declared"` 报告，在 `catalog.go` 与 `checks.go:508,536` 新增 `scroll` 拒绝废弃 `"container"` 断言；拆分 `checkTapConfidence` 中的 `details["candidates"]` 独立校验（含非数组/`null` 与 `len <= 4` 校验） |
| `eval/tests/test_discovery_projection.py`、`android-control/test-target/{scroll_trajectory_cases,achievement_cases}.py` | `test_discovery_projection.py:91,133,144` 移除 `container` 投影项、改 `scroll` 目标键为 `target` 并更新目录摘要；两个 `test-target` 历史脚本仅同步将 `"container"` 改为 `"target"` 并移除 `scroll_trajectory_cases.py:299-313` 中对 `phase`/`kind`/`original_ref`/`recovery_attempted` 的旧断言（不扩大范围重写其历史嵌套 `operation` 协议） |
| 协议/引擎/HTTP/MCP/客户端/探针单元测试 | 迁移约 9 个 `protocol`（含 `errors_test.go:319-364` 移除废弃键与合成 `"nearby"` 关系）、6 个 `mcp`（含修正 `result_manifest_test.go:1593` `"sibling"` 关系及 `schema_slimming_test.go:21,84` 基线摘要）、31+ 个 `engine`、1 个 `httpapi`（`internal/httpapi/app_test.go`）、1 个 `client`（含修正 `client_test.go:2961` `"sibling"` 关系）、3 个 `mcp-probe` 测试夹具与断言，补充反向对照用例 |
| `release/versions.json` 及版本生成脚本 | 手改 `release_version: "0.106.0"`、`contract_version: 77`、`android_version_code: 112`，运行 `scripts/generate-version.ps1` 与清单核验脚本 |

### 6.2 配置与取值
- 不新增任何配置项、开关或环境变量。
- `candidates` 上限维持 `4`、`blocking_refs` 上限维持 `3`、`relation` 维持封闭 5 值（`child`/`ancestor`/`overlapping`/`competing`/`page_scroll`），`target_changed` 的 `reason` 维持封闭 9 值。
- 版本源按基线顺延：`release_version` `0.105.0 → 0.106.0`、`contract_version` `76 → 77`、`android_version_code` `111 → 112`（仅实施阶段手改 [release/versions.json](../../../release/versions.json)）。

### 6.3 日志与可观测性
- **复用既有事件与白名单，零新增键**：
  - `act.auto_recovery`：使用已有白名单键 `strategy`/`attempt`/`outcome`/`reason`/`ms`/`operation_id`/`observation_id`。调整后在重验失败路径下，第 1 帧重锚失败、第 2 帧瞬态复检失败与第 2 帧重锚失败分别产出独立日志事件（单次 `act` 至多 3 条），彻底替代原 `error.details.recovery_attempted`。
  - `act.target`：保持原有 `outcome="rejected"`、`attempt`、`reason` 记录（含 `lineage_changed`）。
- **只进日志、不进响应的事实**：重验失败时的中间恢复策略尝试序列仅记录于 `act.auto_recovery` 日志，不再写入 `error.details`。
- **绝对不进日志的事实**：严守工程约束第 10 条，任何 `ref`（含旧 `changed_ref`、`original_ref`、`blocking_refs`、候选 `ref`）、节点文本与树内容均不写入日志。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威、STOP 不等待、单向消费 | 无新增状态；`scroll` 携带 `container` 在认领前静态拒绝，不消费 `O`；重验仍保持零派发与撤权优先 |
| 条件提交、状态锁短小 | 不改变锁边界、派发门禁或提交重验；删除 `changedPublicAncestorRef` 反而减少了 `lineage_changed` 失败路径的纯 CPU 祖先遍历 |
| 严格接入、三态与省略 | 继续严格拒绝未知键（含废弃 `container`）、重复键、显式 `null` 与串参；`candidates` 解码同样封闭拒绝废弃字段 |
| 事实分层 | `outcome`、`observation`、`recovery`、`auto_recovery` 与 `error` 边界更清晰：`error.details` 不再回声 `Result.Phase` 或混入旧帧 `ref` |
| 日志白名单、单一版本源 | 零新增日志键、零 `ref` 入日志；版本号仅改 `release/versions.json` |

### 6.5 契约与文档影响
- **破坏性升级（`contract_version 76 → 77`）**，不双读。
- 需同步更新以下全部 11 份正式文档（`scripts/generate-version.ps1` 仅更新代码与 Android 版本生成文件，不修改 `docs/`），并在提交前经独立只读文档审计（工程约束第 15 条）：
  - [docs/interface.md](../../../docs/interface.md)：§2 错误白名单与 `candidates` 说明、§6 `kind` 八分支表、`scroll` 路径说明、`409 target_changed` 详情表与候选规则；
  - [docs/mcp.md](../../../docs/mcp.md)：§2 `act` 核心 Schema 要点（合并 `target`、删除 `container`）、契约版本号；
  - [docs/integration.md](../../../docs/integration.md)：`act` Schema 说明、`scroll` 示例与委托说明、`409 target_changed` 处置表；
  - [docs/client.md](../../../docs/client.md)：`candidates` 规则与 `Act` 编码/`409 target_changed` 解码说明；
  - [docs/runbook.md](../../../docs/runbook.md)：`409 target_changed` 排障表（移除 `original_ref`/`recovery_attempted`/`changed_ref` 引用，指向 `act.auto_recovery` 日志）；
  - [docs/architecture.md](../../../docs/architecture.md)、[docs/release.md](../../../docs/release.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[docs/quickstart.md](../../../docs/quickstart.md)、[docs/benchmark.md](../../../docs/benchmark.md)、[docs/maintenance-evidence.md](../../../docs/maintenance-evidence.md)：同步契约号 `77`、发行号 `0.106.0`、Android `versionCode 112` 及契约 77 变更摘要。
- [skills/mobile-use/SKILL.md](../../../skills/mobile-use/SKILL.md) 经核对未出现 `container` 或被删 `error.details` 键，无需改动。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

基于基线提交 `fc086c441a7e9c1b60dffd1c95611b388d90a249`，使用仓库 `eval/.venv` 的 Python 与 `tiktoken` 对 3 组离线样本（按键排序、紧凑 UTF-8 JSON）实测对照如下：

| 样本 | 基线字节 | 候选字节 | 字节差 | `o200k_base`（旧 → 新） | `cl100k_base`（旧 → 新） |
| --- | ---: | ---: | ---: | ---: | ---: |
| `act` `inputSchema`（含更新后 `kind`/`target` 描述） | 6479 | 6335 | −144（−2.2%） | 1642 → 1599（−43，−2.6%） | 1578 → 1539（−39，−2.5%） |
| 全部 14 个工具 `inputSchema` 合计 | 15182 | 15038 | −144（−0.9%） | 3781 → 3738（−43） | 3624 → 3585（−39） |
| `act` `description` + `inputSchema` 合并（`description` 增补说明 +36B / +8 tok） | 8251 | 8143 | −108（−1.3%） | 2036 → 2001（−35，−1.7%） | 1972 → 1941（−31，−1.6%） |
| `409 target_changed` `error.details`（`lineage_changed` + 1 阻塞 + 2 候选） | 463 | 207 | −256（−55.3%） | 132 → 56（−76，−57.6%） | 124 → 51（−73，−58.9%） |
| 静态 `422` `error.details`（`no_safe_point` + 1 阻塞 + 4 候选） | 561 | 321 | −240（−42.8%） | 167 → 87（−80，−47.9%） | 156 → 80（−76，−48.7%） |

- 消除 `act` 顶层唯一不对称的目标参数 `container`，并明确说明 `scroll.target` 指向被滚动区域而非待查找终点。
- 彻底消除 `409 target_changed` 中新旧 `O` `ref` 混杂与 5 个冗余/内部键，7 种 `act` 空间动作返回完全一致的 `error.details` 结构与按 `reason` 区分的准确文案。
- 重验多步失败时，每一步尝试过的恢复策略均可在 `act.auto_recovery` 日志中完整追溯。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 模型把 `scroll.target` 误解为“滚动到某目标元素” | 字段名改为 `target` 后语义提示弱于 `container`；需依靠 `act`/`kind`/`target` 的英文描述约束，无法在 JSON Schema 层强制区分语义意图 |
| 仅凭 `error.details.candidates` 单独反推 `tap_confidence` 与 `actions`/`role` 的一致性 | 移除 `role`/`actions`/`bounds` 后，客户端/探针解码 `candidates` 只能校验 `tap_confidence` 值域与 4 键闭集，不再在候选对象内部独立交叉验证 `actions` 含 `tap`；该不变式由引擎生产侧与树正文共同保证 |
| 外部调用方不读 `tree` 而只靠 `error.details.candidates` 拿像素坐标或控件角色 | 瘦身后 `candidates` 刻意依赖已有的观察树提供上下文（`label`/`role`/`actions`），静态/动态错误本身不再重复携带整套节点属性 |
| `status(P)` 重放时看到被删去的 `changed_ref` 或旧 `O` 祖先号 | `changed_ref` 已删除且受日志白名单约束不写入 `eventlog`；若需分析结构变化，须结合现场抓树或复现单测 |
| 减少 `target_changed` 本身的发生率 | 本案不修改 Tier 1–5 匹配阶梯、遮挡判定或重锚准入阈值，仅改善契约一致性、报错信噪比与日志完整度 |

### 7.3 成本
- **迁移成本**：一次性破坏性升级，调用方（含宿主 MCP 连接、探针与测试脚本）须刷新工具目录并将 `scroll.container` 改为 `scroll.target`；不读取已移除的 `error.details` 字段与旧候选键。
- **运行成本**：零额外设备 I/O、零额外网络往返；删除 `changedPublicAncestorRef` 在 `lineage_changed` 路径减少一次纯 CPU 祖先链遍历；重验失败时 `act.auto_recovery` 日志从最多 1 条增至最多 3 条有界 JSONL 行（总增量可忽略）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `scroll` 正例（`target:{ref}`、`target:{x,y}`、四档 `amount`、编码再解码） | 正确解为 `Operation{Type:"scroll", Target: ...}`；顶层无 `container`；反向对照：用旧 `{"kind":"scroll","container":{"ref":"n1"},"direction":"down"}` 解码必须返回 `422 invalid_request`（`reason="unknown_field"`），原 `O` 保持 `ready` |
| `scroll` 串参（`target` + `bubble`/`assume_action`/`from`/`to`/`duration_ms`/`auto_submit`）与 `tap` 携带 `container` | 全部在认领前返回 `422 invalid_request`，零派发 |
| `409 target_changed` 全 9 类 `reason` 与全 7 种空间 `act` 动作 | `error.details` 均只含 `reason`（+ 首响交付新 `O` 时可选 `blocking_refs`/`candidates`），严禁出现 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`；`error.message` 逐项命中 §4.2 受控文案表且无重复后缀；`status(P)` 与重复 `P` 省略 `candidates`/`blocking_refs` 且 `message` 不变 |
| `act.auto_recovery` 逐策略失败日志（Attempt 1 重锚失败 → Attempt 2 `transient_retry` 失败 → Attempt 2 重锚失败；以及守卫早退、`pauseInterruptible` 中断、后置 `continuedTextSource` 拒绝、Attempt 2 最终成功恢复） | 最终失败时按序落盘每条 `Attempted == true` 的 `act.auto_recovery`（`Warn`，仅白名单键、非空 `strategy`、零 `ref`）；守卫早退不写空 `strategy`；Attempt 2 成功恢复仍仅写 1 条 `Debug(proven)`；反向对照：确认多步失败不再只落最后一条策略 |
| `candidates` 生产、编码与解码校验（静态 `422` 与动态 `409`） | 仅产出 `{ref, relation, executable[, tap_confidence]}`；反向对照：解码含 `role`/`actions`/`bounds`、非法 `relation`（如 `"sibling"`）、非法 `ref` 或非法 `tap_confidence` 的候选必须拒绝，显式 `tap_confidence="native"` 归一化移除 |
| `snap(strict=true)` `409 target_changed` | 保持原文案与无 `details`，未受 `act` 改动波及 |
| MCP 目录、探针与 `eval` 离线测试 | 14 工具顺序与其余 13 份 Schema 不变；`act` Schema 不含 `container`、字节数与 token 数低于基线；探针 `checkActSchemas`/`checkTapConfidence` 与 `eval` `pytest` 全部通过 |

全量测试由主代理在代码与文档收敛后亲自执行两份脚本（`scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`）及探针、`eval` 离线测试。

### 8.2 实机/系统级

当前处于提案阶段，**尚未执行**。实施阶段由主代理按默认发布交付范围亲自完成：
1. **清单构建与手机覆盖安装**：按同一实现提交构建正式签名控制 APK（含手机 HTTP MCP）与 `build/release/manifest.json`，运行 `scripts/verify-manifest.ps1` 核验产物、契约号 `77`、签名与工具目录指纹后，同签名覆盖安装到测试机并保留 App 私有数据，打开控制 App 启动服务与 HTTP MCP。
2. **Windows 探针替换与独立进程验证**：同一源码提交构建替换 Windows 主机 `build/mcp-probe.exe`，核验主机清单；核对目标设备与 `adb forward` 双端口归属（服务端口与 HTTP MCP 端口），按工程约束第 26 条读取对应用户级优先测试密钥（仓外临时配置，用后删除、不回显），以新探针独立进程验证手机 HTTP MCP（`tools/list` 逐字节比对、`contract_version=77`、目录指纹、`act` Schema 不含 `container` 且离线复算字节/token 低于基线）。
3. **最小实机闭环**：在受控页面 `start` 取得 `O` 后，依次验证：
   - 发送废弃 `{"kind":"scroll","container":{"ref":...},"direction":"down"}` 被静态拒绝（`422 invalid_request`、`unknown_field`），且同一 `O` 未被消费；
   - 使用同一 `O` 发送新 `{"kind":"scroll","target":{"ref":...},"direction":"down"}` 成功执行并交付新 `O`；
   - 触发一次静态 `422`（带 `candidates`）或受控 `409 target_changed`，核验 `candidates` 仅含瘦身 3–4 键，且 `target_changed` `error.details` 不含 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`；
   - 正常 `end` 结束会话。
4. **责任边界**：依赖 Agent 的配置、重连与外部环境切换默认由用户处理，独立于本次发布验收。

### 8.3 记录
写入 `maintenance/verification/unify-scroll-target-and-slim-act-error-details.md`，注明实现提交、构建与环境、实际执行命令、单测与实机真实结果、清单核验、磁盘替换、独立进程验证、依赖方切换边界及任何未执行项原因。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 范围与选型 | 选定 R3：在一次契约升级（`76 → 77`）内同时完成 `act.scroll` `container → target`、`409 target_changed` 详情/文案/日志统一、`candidates` 瘦身 |
| `recovery_attempted` 与 `changed_ref` 处置 | 从 `error.details` 移除；`recovery_attempted` 改为逐策略完整写入 `act.auto_recovery` 事件日志；`changed_ref` 受日志白名单硬约束不写入日志，保留 `act.target` 的 `reason=lineage_changed` |
| `Operation.Container` 内部收拢 | 一并收拢至 `Operation.Target`，不在 Go 内部保留双字段 |
| `candidates` 瘦身结构 | 收紧为 `{ref, relation, executable[, tap_confidence]}`，同时适用于静态 `422` 与动态 `409` |
| `snap(strict=true)` 边界 | 保持原行为与文案不变 |

### 9.2 未决
- **用户确认整案**（负责人：用户；时间点：实施开始前）：确认本提案（重点复核 Go 内部 `Operation.Container` 一并收拢、`target_changed` 9 句受控文案、`candidates` 去掉 `role`/`actions`/`bounds` 及 `changed_ref` 不入日志的合规边界）。待独立只读审阅收敛并经用户明确确认后，方可进入实现阶段。

---

## 10. 实施顺序

1. **协议与参数诊断**（`internal/protocol`）：先写反向对照用例，再改 `requests.go`/`encode.go`/`argument_diagnostics.go`/`argument_rules.go`/`errors.go`/`tap_confidence.go` 及协议单测。
2. **引擎收拢与日志**（`internal/engine`）：将 `Operation.Container` 全部迁至 `Operation.Target`，落地 `targetChangedByReason`、`finishActRevalidation` 精简、逐策略 `act.auto_recovery` 日志、瘦身 `buildActionCandidates` 与死代码清理，迁移受影响引擎测试与客户端测试。
3. **MCP 目录、探针与外围脚本**（可与步骤 2 后半段并行）：更新 `internal/mcp/schema.go` 及测试、`scripts/mcp-probe`、`eval/tests` 与 `android-control/test-target` 测试脚本。
4. **版本源与正式文档**：更新 `release/versions.json`（`0.106.0 / 77 / 112`）并运行生成脚本，同步 §6.5 所列全部 `docs/` 文件。
5. **独立只读文档审计 + 主代理全量测试**：由独立只读 subagent 审计本次涉及的所有 `docs/` 至 clean；主代理亲自集中运行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、探针单测与 `eval` 离线测试。通过后先提交实现（提交 1）。
6. **实机发布与双入口验证**：主代理按同一实现提交构建手机 APK 与 Windows `build/mcp-probe.exe`，核验双清单，完成手机保数据覆盖安装、探针替换、双端口转发独立 HTTP MCP 验收与 §8.2 最小实机闭环。
7. **归档提交**：撰写验证记录，将本提案移至 `maintenance/proposals/implemented/`、重写相对链接、补写 §11 与头部实现提交 hash，按需更新 `maintenance/status.md`，单独提交归档（提交 2）。

---

## 11. 实现结果

实现提交：`7209582e3d65ff1a103d9224acd97727496ed930`。用户已在实施前确认 R3（B+C 联动与默认发布交付范围）。§0–10 保留提案时点与基线，实际测试与实机验收见[实现与验证记录](../../verification/unify-scroll-target-and-slim-act-error-details.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1 `act.scroll` 统一为 `target` 与 Go `Operation` 收拢 | `internal/protocol/{requests,encode,argument_diagnostics,argument_rules}.go`（删除 `Operation.Container`/`rawOperation.Container`，`validateContainer → validateScrollTarget`）、`internal/engine/{act,act_recovery,act_rejection_diagnostics,preview_hud,scroll}.go`（`scroll.go:422` 去掉 `operation.Target != nil`，`act_rejection_diagnostics.go:53` 加 `&& operation.Type != "scroll"`）及协议/引擎/客户端/HTTP 测试迁移 |
| §4.2 `409 target_changed` 详情、文案统一、死代码清理与多步失败日志 | `internal/protocol/errors.go`（更新 24 键白名单）、`internal/engine/act_target_shared.go`（`targetChangedByReason` 与 9 类受控文案表、删除 `changed_ref` 归因函数与 `staticReasonCompetingScrollContainers`）、`internal/engine/tap_scope.go`（删除 `tapTargetChanged()`）、`internal/engine/act_recovery.go`（移除 `phase`/`kind`/`original_ref`/`recovery_attempted` 注入）、`internal/engine/act.go`（`failedAttempts []recoveryAttemptLog` 失败路径按序暂存落盘 `act.auto_recovery` `Warn`）、`internal/engine/{scroll,gesture}.go` 与 `internal/engine/act_contract77_test.go` |
| §4.3 `error.details.candidates` 瘦身与解码/探针校验 | `internal/engine/act_target_shared.go`（`buildActionCandidates` 输出 `{ref, relation, executable[, tap_confidence]}`）、`internal/protocol/tap_confidence.go`（`validateCandidateDetails` 封闭 4 键 + `ValidPublicRef` + 5 值 `relation` + `tap_confidence` 校验）、`scripts/mcp-probe/tap_confidence.go`（拆分 `checkCandidateDetails`）及 `internal/httpapi/app_test.go` / `internal/client/client_test.go` / `internal/mcp/result_manifest_test.go` 夹具迁移 |
| §4.1 / §6.1 / §6.5 MCP 目录、探针、`eval`、版本与 11 份正式文档 | `internal/mcp/schema.go`（删除 `properties.container`、更新 `act`/`kind`/`target` 描述，14 工具目录指纹 `1f76fa2ed10eea34800205e5366a0cf03a9105a78d3dca8071ee5f981444dc28`）、`scripts/mcp-probe/{catalog,checks}.go`、`eval/tests/test_discovery_projection.py`、`android-control/test-target/{scroll_trajectory_cases,achievement_cases}.py`、`release/versions.json`（`0.106.0 / 77 / 112 / fc086c4`）与 4 份生成文件、`docs/{interface,mcp,integration,client,runbook,architecture,release,control-protocol,quickstart,benchmark,maintenance-evidence}.md` |
| §8 / §10 全量验证、文档审计与发布交付 | 独立只读文档审计（Gemini Helium High）复检 `CLEAN`；主代理全量 `test-nonengine`（20 包）、`test-engine`（1,252 顶层用例/16 组）、`eval` pytest（85 项）、`go vet`、`linux/arm64` 构建全过；双清单 `PASS`；OnePlus PKR110 保数据覆盖安装、`build/mcp-probe.exe` 同源替换与独立验收 `RESULT PASS`、OnePlus 最小实机闭环与线上目录字节/token 复算通过 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案独立审阅与文档审计取舍 | 提案初审全部 10 项发现（含 B1 失败路径暂存日志模型、I1 `act_rejection_diagnostics.go:53` 坐标 `scroll` 保护、I2 `validateScrollTarget`、I3 `httpapi/app_test.go` 等夹具、I4 全量 11 份 `docs/`）及文档审计 3 项发现（`integration.md:184,498` 旧契约头、`interface.md:128` 歧义反引号）均已采纳收敛。 |
| 实机人工制造 `409 target_changed` 竞态 | 未执行：不在真机人工注入跨帧竞态；9 类受控文案、5 个已移除键缺失、重放一致性、多步失败 `act.auto_recovery` 日志与 `snap(strict=true)` 隔离均由 `internal/engine` 与 `internal/protocol` 单元测试验证，实机闭环已覆盖废弃 `container` 拒绝保 `O`、新 `target` HTTP/MCP 滚动与静态 `422` 瘦身 `candidates`。 |
| `android-control/test.ps1` 单独重跑 | 未执行：本次未改动 Android 控制 App 业务代码或 Web 界面（仅版本生成脚本同步 3 份版本常量文件），且已通过 `scripts/build-release.ps1` 完整编译打包、双清单核验与 OnePlus 真机安装运行。 |
| 依赖 Agent 宿主切换 | 按约定由用户处理，未修改外部 Agent MCP 配置、重连或仓外 Skill 副本。 |

---

## 附：本提案不改变的事项

- `act` 其余 7 种动作的请求字段名（`tap`/`long_press`/`text`/`swipe`/`key`/`double_tap`/`pinch`）。
- 滚动规划、轴向兼容判定、父链回退、内层委托、遮挡四级梯队、重验 Tier 1–5 阶梯、零派发重锚规则及 `Result.auto_recovery` 成功顶层字段。
- UI 领域术语与既有非参数名标识：`422 invalid_target` 的 `reason="no_scroll_container"`、`auto_recovery.strategy="container_rebind"`、`effect` 日志原因 `container_changed` 与事件日志键 `container_role`/`container_proven`。
- 静态 `422` 错误的其余 `error.details` 键（`reason`/`scope`/`scope_ref`/`target_actions`/`ancestor_ref`/`ancestor_actions`/`blocking_refs`/`target_center`）与 `text` 阶段错误组（`stage`/`reason`/`dispatch`/`candidate_count`）。
- `snap(strict=true)` 的 `409 target_changed` 行为与文案。
- `result v4` 文本外壳文法与 `note` 触发规则。
- `internal/eventlog` 允许键白名单（不新增键、不记录任何 `ref`）。
- Android 控制 App 业务代码与 Web 界面（仅由 `scripts/generate-version.ps1` 同步 3 份版本生成文件）、固定 `uiautomator` JAR 制品、`internal/httpapi` 生产代码（仅同步 `internal/httpapi/app_test.go` 候选夹具与断言）与 `skills/mobile-use/SKILL.md`。
