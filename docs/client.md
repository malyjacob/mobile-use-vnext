# Go 客户端

`internal/client` 是设备服务的强类型 Go HTTP 客户端。手机端 MCP 适配器与 Windows 探针均通过它调用 `/api/<tool>`；该包不导入 `internal/engine`、`internal/android` 或存储层，也不保存第二份会话、观察或操作权威。

> 服务端 HTTP 字段细节见 **[接口契约](interface.md)**；接入环境与端口转发见 **[Agent 接入指南](integration.md)**。

---

## 1. 构造与发现

`AgentToken` 使用控制 App「接入信息」中的接入密钥。以下示例使用 Windows 转发地址（手机本机直接访问 `http://127.0.0.1:18880`）：

```go
c, err := client.New(client.Config{
    BaseURL:    "http://127.0.0.1:18881",
    AgentToken: agentToken,
    // HTTPClient 和 Timeout 可选。默认 90s，Shell 与带 WaitFor 的 Act 见 §3。
})
instance, err := c.Discover(ctx)
```

- **`Discover(ctx)`**：仅发起两次只读请求 —— `GET /health`（获取服务实例、契约版本与发行版本）与 `POST /api/status {}`（获取 `can_start`、`blocking_code`、本 Agent 的 `session`、`start_operation_id` 与 `cleanup`），不生成 `P`、不续租、不建会话。
- **动作编码**：Go 调用方使用 `ActRequest.Operation`。编码器把 `Operation.Type` 写入顶层 `kind`，其余动作参数与 `reference` 同级，保留目标、连拍与等待对象。
- **契约与准入**：当前共同契约为 `"81"`（不等时返回 `contract_mismatch`，客户端不自动刷新版本或重发）。端口可达或 `/health` 正常均不等于 `can_start=true`。

<details>
<summary>展开查看：客户端观察树、基线池与 ReadApply 还原规则</summary>

- compact 与 `detailed` 共用完整节点的布尔默认与未知值规则，信封不携带 `defaults`。仅 `root` 和 `scroll` 在 compact 交付已知四元矩形。其他角色已知时省略 `bounds`，补看 `inspect` 可取得四元矩形。两种视图的位置未知都写 `null`。
- `protocol.ReadDelta` 的 `Base` 指向完整 O。`Updates` 中的每个 `*protocol.ReadNode` 替换已有节点的全部自身属性，不能带孩子。未写 `Selected` 恢复已知 `false`，未写 `Enabled` 恢复已知 `true`。有 `tap` 且省略等级时解码为 `protocol.TapNative`，无 `tap` 时无等级。`TapDeclared` 表示应用声明，`TapInferred` 表示结构推断。错误详情的 `candidates` 瘦身为 `{ref, relation, executable[, tap_confidence]}`（不含 `role`/`actions`/`bounds`），可选 `tap_confidence` 仅保留 `declared` 或 `inferred`（显式 `"native"` 在解码时归一化移除）。
- `Children` 为父 ref 到 `[]protocol.ReadChild` 的映射。缺键沿用，非 nil 空切片清空。列表项用 `Node` 和可选的 `Children` 就地定义新节点，或用 `Refs` 接入基线节点。已有父可以用一个 `Rest` 继承原来剩余的直接孩子，跳过本层所有 `Refs` 以及 `Except` 指定的原孩子。无 `Rest` 时只保留所列孩子。
- 在调用 `observation.ReadApply(full, delta)` 前，由保存观察 ID 的调用方按 `delta.Base` 找到同契约、同会话、同目标显示及代次的原始 compact full。`ReadTree` 自身没有 O，不能只凭节点编号判断基线。历史 full 中的折叠链会展开，差分不接受链定义。缺少指定 full 或还原失败时，用有效引用请求 `observe(full=true)`。保留所有仍可能被引用的 full，避免用还原结果覆盖它们。
- 在[歌单示例](interface.md#tree-与-delta)中，`O4821_73` 将 `n12` 从 `n10` 移到新父 `n20` 下。若之后收到指向 `O4821_72` 的空差分，直接取该 full，`n12` 仍在 `n10` 下，`n11` 恢复未选中。输入使用最新 ready O。
- 卡片文字可能并入父按钮，独立角按钮保留自己的 ref。资源短名可能因自身或被动分支中的有效文字而省略。独立动作会截断向上的文字传递。需要原始位置、标签或完整资源名时，用同一 O 调用 `Inspect`。
- 服务端保留 1 条当前基线（跨度 1–12）和至多 4 条备用 full（跨度 1–10），要求同会话 origin、同目标显示 ID/代次且采集龄 `< 180s`。备用 full 选回后从下一次发布起成为当前基线。服务按实际 `tree v8` UTF-8 字节选最短合格差分（严格小于对应 full 的 80%），平手优先当前基线，再取较新 revision。`observe(P)`、`wait_for(P)` 与 `full=true` 强制 full。

</details>

---

## 2. 操作编号 `P`

会改变设备/会话、发布新观察或占用普通工作位的图片读取在发送前生成 `P`：

| 工具 | `P` 行为 |
| --- | --- |
| `start`、`observe`、`snap`、`watch`、`wait_for`、`act`、`keepalive`、`end`、`app`、`notify`、`shell` | 发送前生成并写入 `X-Mobile-Use-Operation` 请求头 |
| `status`、`inspect`、`diagnose` | 不生成、不发送该请求头 |

- **`NewOperationID()`**：首次调用随机生成 4 位无前导零前缀（1000–9999）并在进程内固定，其后原子递增（如 `P7391_12`）；熵源读取失败直接报错。可用 `client.WithOperationID` 传入预分配 `P`（非法编号发送前拒绝）。
- **应用发现**：`AppRequest{Kind: AppKindFind, QueryTerms: []string{"微信","WeChat"}}` 按 OR 匹配并去重。数组与标量 Query、HasQuery 互斥。四类设备只读调用可在服务端等待至多 45 秒，仍受客户端总期限约束。
- **幂等与传输异常**：每条逻辑调用最多发一次 HTTP 请求（`Discover` 固定两次），客户端不排队、不自动重试、不跟重定向；同 `P` 重复到达只回原操作视图。业务传输失败返回结构化 `*client.Error`（`Transport=true` 且保留 `OperationID`），应调用 `Status(ctx, p)` 查询原事实，勿直接重发。
- **`operation_unknown` 与 `End(P)`**：`Status(ctx, p)` 返回 `409 operation_unknown` 仅说明服务当前无法定位该 `P`，不证明未执行；`End(ctx, p)` 对未知 `P` 仍封闭其未来接纳（`request_closed=true`、`outcome=uncertain`、`phase=reference_unknown`），不得误用来结束当前其他会话。
- **借入保护**：`End` 默认 `allow_borrowed=false`；活动虚拟会话仍有未交还 `borrowed` 任务时返回 `end_refused_borrowed`（`Result.Error.Details` 携带 `task_ids` 与 `retry_parameter="allow_borrowed"`，会话仍 `active`）。先 `App` 的 `handoff` 归还后以**新 `P`** 重调默认 `end`，或改用 `EndWithOptions(ctx, &protocol.EndRequest{Reference: …, AllowBorrowed: true})` 并以**新 `P`** 调用；放行收尾允许异步清理移除仍在私屏、通过清理校验的借入任务。
- **取消边界**：取消 Go `ctx` 只中断客户端读取/交付，不会自动调用 `end`，也不代表设备动作已撤回；MCP 层的取消语义见 [MCP 入口](mcp.md)。

---

## 3. 方法与结果

每个工具方法均返回 `*client.Response` 与 `error`：

```go
type Response struct {
    HTTPStatus  int
    OperationID string
    Result      *protocol.Result
    Image       *client.Image
}
```

### 结果分层要点

- `DiagnoseRequest{Detail:true}` 请求详细诊断。指定引用时同时设置 `Reference` 和 `HasRef:true`。用 `Result.Diagnosis.Coverage` 判定范围，`Window` 为会话或保留记录汇总，`Record` 为单条 P/O 事实，记录不可用时两者均为空。两种结构在线上均直接展开到 `diagnosis`。历史收尾提示在 `HistoricalIssues`，当前问题在 `Issues`。样本正常轮转不触发 `Truncated`。
- **`Result` 原样保留**：包含 `outcome`（`executed`/`not_executed`/`uncertain`/`partial`）、`phase`、`session`、`observation`、`inspection`、`app`、`shell`、`wait`、`watch`、`act_watch`、`notification`、`diagnosis`、`cleanup`、`error`、`recovery` 与条件性 `Result.auto_recovery`（`act` 零派发重验恢复进入派发时出现，规则见 [接口契约 §2](interface.md#2-结果分层与错误)）。`recovery` 为 `{action[, call][, message]}`（`action` 为 `retry`/`revise`/`check`/`user`/`stop`；`call` 仅限 `check` 且仅含受控的 `status`/`observe`/`snap`/`app` 组合；`message` 为 1–192 字节受控英文单行常量），顶层 `input_state` 仅保留在 `status(O)` 上。客户端不改写主事实：`observation.status=failed` 的 503 仍是带完整 `Result` 的正常结构化响应。
- **失败结果携带观察/上下文**：`act` 认领后在派发前失败且交付新帧时，`not_executed` 携带新 `observation` 与 `recovery(action="revise", message=...)`（无新 `O` 且原会话活动时附 `call=observe({"reference":"<P>"})`）；复合 `text` 的 `outcome=partial`（写入已确认、提交确定未派发）在首次交付有效新 `ready O` 或重放确认当前已有同代/更新有效 `O` 时返回 `recovery(action="check", message=...)`，否则在活动无阻塞会话下返回 `recovery(action="check", call=observe({"reference":"<P>"}), message=...)`。错误响应上的 `observation` 与 `text_input` 客户端均完整解码保留。
- **核对疑似前缀与换行警告**。`Response.Result.Warnings`（最多 6 条）可包含 `Code="text_readback_mismatch"`、`Stage="verify"`、`Reason="suspected_decorated_prefix"` 与两项码点长度（写前提示态原文加请求全文），或 `Code="text_enter_newline"`、`Stage="submit"`、`Reason="newline_inserted"`（`submit="enter_key"` 后观察检测到单换行插入，无长度与 `refs`）。`accepted=true` 时的读回不符/不可用不再阻断提交；控件拒写返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`），并在活动会话下可能附带新 `ready O`。`uncertain` 首响交付带图的新 O 时，客户端同时返回结构化错误与 `Response.Image`，详见 §5。核对新观察，必要时用 `Snap` 补充画面。不得据此警告修剪正文或自动重发。
- **动态与严格解码**：`effect`、`observation.quality`、`observation.tree_change`、`observation.visual_change`、`wait`、`watch`、`act_watch`、`DiagnosisView.ErrorCounts` 与 `AppView`（含 `kill` 三态/空数组）均由 `internal/protocol` 严格解码器透明读取，显式非法 `null`、空键或枚举越界按 `invalid_response` 拒绝；请求由 `internal/protocol` 的 `Encode` 严格构造。

八种 `act` 认领后返回 `uncertain` 时均尝试交付新的可操作 O。首响已交付有效新 O（或重放确认活动原会话已有同代/更新的有效 O）时，`recovery` 返回 `action="check"` 与提示消息；无新 O 且会话活动、无实时阻塞时，返回 `action="check"`、`call=observe({"reference":"<P>"})` 与提示消息。重复 P 或终态查询不重采。`action_completion_unknown` 提示原输入可能迟到生效，即使 `quality.state=stable` 也不能据此重复操作。判稳预算耗尽仍可交付合法帧，详见[动作契约](interface.md#6-post-apiact)。

### Go 客户端方法全览

| 方法 | 请求参数 | 生成 `P` | 关键规则速览 |
| --- | --- | --- | --- |
| `Start` | 无 | 是 | 启动会话并取首个 full 观察 |
| `Status` | `reference`（`""` 表无引用） | 否 | 即时只读查准入、`O` 或 `P`（5 种 `app` 变更可返回定格 `AppView`），内部委托 `StatusWithRequest` |
| `StatusWithRequest` | `*protocol.StatusRequest` | 否 | 完整请求透传（含可选 `wait_ms` `0–5000`；`O` 引用仅允许省略或 `0`），单次 HTTP 请求、不在客户端轮询 |
| `Observe` | `*protocol.ObserveRequest` | 是 | 支持 `full` / `image` / `wait_ms` |
| `Snap` | `*protocol.SnapRequest` | 是 | 单张只读图，仅严格节点重验读树，不发 `O` |
| `Watch` | `*protocol.WatchRequest` | 是 | `fps` 0.5/1/2（默认 1）、`frames` 2–12（默认 6）；单次返回分镜 JPEG 与 `watch` 摘要，成功必须同时具备 `Watch` 与 `Image` |
| `WaitFor` | `*protocol.WaitForRequest` | 是 | 必填 `Reference` 与 `TimeoutSeconds` 1–40（`Stable=true` 时至少 2）。独立等待默认客户端期限为 90 秒 |
| `Act` | `*protocol.ActRequest` | 是 | 8 类动作都可选 `WaitFor`（等待页面条件）或 `Watch`（连拍）。只使用当前 ready O 和一个操作编号 P |
| `End` | `reference` | 是 | 默认借入保护后撤权并启动独立收尾 |
| `EndWithOptions` | `*protocol.EndRequest` | 是 | 同上，可显式传 `allow_borrowed=true` 强制结束仍有借入任务的会话 |
| `Inspect` | `*protocol.InspectRequest` | 否 | `detailed` 视图，完整未截断原文与四元矩形 |
| `Keepalive` | `reference` | 是 | 显式重设为 30 分钟 |
| `KeepaliveWithDuration` | `reference`, `durationMinutes` | 是 | 显式重设（5–120，可延长或缩短），发送前拒非法值 |
| `App` | `*protocol.AppRequest` | 是 | 按 `Kind` 仅编码该分支生效成员；`find` detached，`list` 绑定原会话 |
| `Notify` | `*protocol.NotifyRequest` | 是 | 保存消息入队 |
| `Shell` | `*protocol.ShellRequest` | 是 | 可选 `TimeoutSeconds` 1–900s；未显式设 `Config.Timeout` 时自动采用 `TimeoutSeconds + 150s` 预算 |
| `Diagnose` | `*protocol.DiagnoseRequest` | 否 | 有界窗口问题、耗时、时间线与可选 `error_counts` |

### 动作后等待

已知点击后应出现什么时，将 `WaitFor` 放在 `Operation` 同级。下例假设 `n6` 是当前观察中的搜索入口，要等的输入框自身显示“搜索”。

```go
resp, err := c.Act(ctx, &protocol.ActRequest{
    Reference: "O4821_72",
    Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n6"}},
    WaitFor: &protocol.ActWaitOptions{
        Target: &protocol.QueryTarget{Text: "搜索", Role: protocol.RoleInput, Action: protocol.ActionText},
        Until:  protocol.WaitTriggerUnique,
    },
    Image: true,
})
```

- 省略 `WaitFor` 和 `Watch` 时走普通后观察。指定 `WaitFor` 时，完整动作确认后才开始等待。`Target`、`State`、`Until`、`Stable` 和 `Full` 与独立等待同义。有目标时默认首次满足 `exists` 即返回，`Stable=true` 附加稳定要求。无目标时可只等稳定，也可只等时长。`&protocol.ActWaitOptions{}` 会定时等待 5 秒。
- `TimeoutSeconds *int` 省略时由 `EffectiveTimeoutSeconds()` 取 5，指定时用 `new(2)` 等写法。合法范围同独立等待，`new(0)` 非法。单图使用外层 `Image=true`。`Watch` 与 `WaitFor`、`Image=true` 分别互斥，冲突时客户端拒绝发送。
- 收到结果后，用 `resp.Result.Outcome` 确认动作执行情况。若 `resp.Result.Wait` 非空，`Trigger` 给出等待退出原因。只有指定目标且发布了 O 才有 `Condition`。超时仍可能得到满足目标的新 O。不要因超时重发动作。若后观察失败，HTTP 503 仍可带 `executed` 和等待摘要，按 `Recovery` 恢复。传输中断时用原 P 查询 `Status`。

`TimeoutSeconds` 只计等待，动作与最终采集另计。设生效值为 N 秒，带 `WaitFor` 的 `Act` 使用 N + 110 秒的服务端写期限，实际发送限 15 秒。Go 客户端与手机 MCP 的默认请求期限为 N + 150 秒。显式 `Config.Timeout > 0` 覆盖默认值，较短的 `ctx` 或 `HTTPClient.Timeout` 仍优先。

<details>
<summary>展开查看：各方法参数编码、校验与响应解码细节</summary>

1. **观察投影与补看**：`Result.Observation.Tree` 随服务 [裁剪策略](interface.md#node) 交付 compact 树（匿名包装扁平化、有动作非 `input`/`context` 节点超 `250` Unicode 码点 `label` 段截断置 `truncated=true`，被动正文与 `input.value` 保留全文）；`Client.Inspect` 返回 `view=detailed`、四元矩形与完整原文（节点不写 `truncated`；`target` 和 `ref` 的详情预算使用顶层 `truncated`）。诊断中缺席于 compact 的节点可用原 `O` + ref 调用 `Inspect`。
2. **`observation.*` 严密性**：`effect` 出现时 `state` 必填；`quality` 出现时 `state`/`samples`/`stop_reason` 均必填（`samples=0` 合法）；`tree_change`、`visual_change` 显式 `null`、空串、枚举越界、无树携带变化或 `matched_base` 同时携带画面变化，均按 `invalid_response` 拒绝。观察本层的 `visual` 与 `hint` 即使为 `null` 也拒绝，其他未知响应成员保持前向兼容。详见 [观察契约](interface.md#observation-与-quality)。
3. **`WaitFor` 与 `Inspect`** 共用 `Target *protocol.QueryTarget` 和 `State *protocol.QueryState`。省略条件用 nil，`Checked: new(false)` 和 `Value: new("")` 表示明确要求。补看原观察可单传 `InspectRequest.Ref`，或只传 `Reference` 读整树。查看 `Inspection.Blocks[i].Root` 与同块 `Marks`。等待使用 `Until`，仅定时或仅稳定时省略目标和 `Until`。`WaitResult.Matches` 为 nil 时没有可报告的编号集合，空切片表示可读但没有明确命中。请按 `ObservationID` 解释编号，按 `Condition` 核对终帧，`Trigger` 只说明退出原因。详情见[查询](interface.md#精简对象与状态)和[等待](interface.md#14-post-apiwait_for)。
4. **`Watch`**：`WatchRequest` 使用 `HasFPS`/`HasFrames` 存在位区分省略与零值，发送前拒非 `{0.5,1,2}` 的 `fps` 与 `2–12` 外的 `frames`；服务端按 `fps`/`frames` 默认 `1`/`6` 采样。成功响应必须同时携带 `watch` 与顶层 `image`，客户端解码后清空 base64；重复 `P` 与 `status(P)` 只回 `watch` 摘要。
5. **`Shell`** 省略 `TimeoutSeconds` 时不写入 `timeout_s`，服务端按 60 秒处理，显式仅接受 1–900。未设 `Config.Timeout` 时使用 `TimeoutSeconds + 150s`，覆盖服务端 `timeout_s + 90s` 与写期限 `timeout_s + 110s`。显式超时和父上下文的优先级同上。
6. **`Act`**：可选 `Watch` 使用 presence-aware 的 `fps`/`frames`，与 `WaitFor`、`Image=true` 分别互斥（发送前拒绝）；仅编码所选分支成员：`scroll`（`target`/`direction`/`amount`）与 `swipe`（`from`/`to`/`duration_ms`）互斥；`scroll.amount` 仅限 `step`/`half`/`page`/`full`（省略 `page`，不接受 `duration_ms`）；`swipe.duration_ms=0` 表示省略（默认 300），1–49 或 >2000 拒绝。`key` 分支只接受固定 59 键白名单；`Modifiers` 仅用于 `key`（省略为无修饰，非 nil 空切片、重复、未知值与 `HOME`/`APP_SWITCH` 组合拒绝），编码时按 `CTRL`→`ALT`→`SHIFT`→`META` 规范顺序写出。`bubble` 和 `assume_action` 仅限 ref `tap`/`long_press`。同时设置 `Operation.HasAssumeAction=true` 和 `Operation.AssumeAction=true` 可为单次请求假定目标自身具备缺失动作。检查 `Result.Warnings` 中的 `action_assumed` 并核验实际效果。单一可选 `submit`（`Operation.Submit`/`HasSubmit`，取 `"enter_key"` 或 `^n[1-9][0-9]*$` ≤64 字符；省略为只写）仅限 `text`，非 `text` 动作携带时在发送前拒绝；已废除 `auto_submit`、`submit_ref` 与 `press_enter` 均拒绝。`double_tap` 只编码 `target`（非负整数 `{x,y}`），`pinch` 编码 `target`、`Direction`（`expand`/`contract`）与 `Amount`（`small`/`normal`，省略按 `normal` 写出）；二者均拒绝 `ref` 目标与跨分支成员，`pinch` 缺 `direction` 或档位非法在发送前失败。`Result.text_input`（仅 `write`/`submit` 两字段）、扩展 `Result.warnings`（最多 6 条，含 `stage`/`reason`/`expected_len`/`actual_len` 与 `text_enter_newline` 等 text 运行期 warning）与 `text` 派发错误详情（`dispatch` 固定 `focus`/`write`/`submit`、`stage`/`reason`/`candidate_count`）及 `409 target_changed`（7 种空间动作统一为 `{reason[, blocking_refs][, candidates]}`，不含 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`）均原样解码。[显式 ref 的直接执行](interface.md#显式-ref-的直接执行)优先在自带动作的原对象内重选：直接 tap 排除交互遮挡并允许已知被动文字重叠；直接 scroll 在完整裁剪视口内按二维 `ACTION_DOWN` 起点可行域规划，L1/L2 共同优先最大实际行程（等长优先 L1），方向证据冲突或未知且非扁平的非同视口子滚动容器进入 L3 风险层，每轴网格边线超过 128 条时改用确定性采样，`directAxis` 例外仅限显式直接 ref，其余起点规划与最短行程规则由坐标、祖先提升、轴回退和内层委托共用。
7. **`App`**：七分支仅编码生效成员，非生效字段忽略；`open` 仅接受 `target.app`，`kill` 接受 `target.task_id` 或 `target.app`，`claim`/`handoff`/`close` 二选一。`open`/`claim`/`handoff` 的 `state_preserved` 为任务快照与任务记录组件级可空布尔（新建为 `false`、证据不足或结果未确认为 `null`），`true` 不保证任务内页面或顶层 Activity 未重置；`open`/`claim` 实际界面以随附后观察为准（`handoff` 随附的是原虚拟屏后观察）。`kill` 的 `AppView` 按固定顺序编码各任务/PID 数组、`restarted`（`null` 表示进程读未知）与 `package_state`（`stopped_at_check`/`still_present`/`unknown`），保留缺席与 `[]` 差异。`error.details.retry_parameter` / `target_center` 条件见 [接口契约](interface.md)。
8. **`Keepalive`**：`KeepaliveWithDuration` 拒 `<5` 或 `>120`；覆盖截止时间，不继承也不自动归一化；重放不再次更新时间。

</details>

**请求成员**：`ShellRequest` 使用 `TimeoutSeconds`/`HasTimeoutSeconds`/`EffectiveTimeoutSeconds()`，`WaitForRequest` 使用 `TimeoutSeconds` 与 `EffectiveUntil()`，线上键分别为 `timeout_s` 与 `until`。`keepalive` 省略 `duration_minutes` 时按 30 分钟，合法范围 5–120。

---

## 4. 错误

```go
type Error struct {
    OperationID string
    Code        string
    Message     string
    HTTPStatus  int
    Transport   bool
    MayHaveSent bool
    Result      *protocol.Result
}
```

| `Code` | 含义与处理方式 |
| --- | --- |
| 服务稳定错误码（如 `session_ended`、`operation_unknown`、`device_busy`、`invalid_request` 等） | 服务已返回结构化 `Result`，保留完整阶段事实与可能的 `request_closed` |
| `text_result_uncertain` | 写入被控件拒绝或结果缺证。`reason` 为 `write_rejected`（`stage=write`、`candidate_count=1`，活会话下首次响应可能交付新 `ready O`，此时 `recovery` 返回 `check` 提示消息；无新 `O` 且会话无阻塞时附 `call=observe({"reference":"<P>"})`）、`receipt_unknown` / `rpc_result_invalid` / `deadline_exceeded` 等，整体 `uncertain`；纯写入省略 `text_input`，携带 `submit` 保留实际阶段快照（如 `(uncertain,not_executed)` 或 `(executed,uncertain)`）。终止错误优先。 |
| `text_submit_not_executed` | 复合 `text` 的 `outcome=partial`：写入已确认、提交确定未派发（`stage=submit` 提交前安全复核拦截或按钮失效/禁用/遮挡）；`Result` 可能带新 ready `O`、`text_input` 与受控 `warnings` |
| `end_refused_borrowed` | 默认 `end` 被未交还借入任务拒绝；`Result.Session.State=active`、`Cleanup` 省略；按 `details.retry_parameter` 归还或显式 `allow_borrowed=true` |
| `transport_unavailable` | 未取得服务响应（拨号、写入、读取、超时、取消），`Transport=true` 且保留 `OperationID`；仅在构建请求失败或进入传输前已取消时 `MayHaveSent=false`，其余为 `true` |
| `invalid_response` | 响应 JSON 无法解析、形状/枚举不符或图片载体无效（`/api/*` 调用中 `MayHaveSent=true`） |
| `response_too_large` | 响应体超过 `8 MiB` 上限（`/api/*` 调用中 `MayHaveSent=true`） |

> `Error()` 只返回稳定 `Code`/`Message`/HTTP 状态，**不包含** URL、令牌、请求体或原始异常文本；请根据 `Code` 与 `Result` 决策恢复入口。

---

## 5. 图片

- **观察附图（`observe`、`wait_for` 或 `act` 搭配 `image=true`）** 在 `Result.Error == nil` 或 `act` 的 `outcome=uncertain` 首响交付新 O，且附图成功时，客户端解码一次 `observation.image.base64` 至 `Response.Image`（`Data` 为 JPEG 字节、`MediaType="image/jpeg"`，元数据来自 `observation.image`），随后**清空 `Base64` 载体**。若返回结构化错误，请先按 §3 核对 `Response.Result`，仅上述 `uncertain` 交付允许结构化错误与 `Response.Image` 同时返回，调用方应同时检查二者。`act.wait_for` 的单图属于等待结束时的观察。
  - 核心树有效而图片失败：`observation.status=partial`、`missing=["image"]`、`image.error.code` 为 `image_capture_failed`/`image_encode_failed`/`image_too_large`/`image_stale`。
  - 图片成功而核心树失败：无新 `O`，`image.read_only=true`，不可作为输入依据。客户端不缓存图片，不提供历史图片补取。
- **只读截图（`Client.Snap`）** 通过 `POST /api/snap` 取当前帧。以下请求分别示范全屏、严格节点、原屏矩形与预设。`Node` 与 `Region` 互斥。只有 `Node` 允许 `Strict`，`nil` 与 `new(false)` 都按原位置直接取图。严格模式重验一次，失败不跟随目标移动。节点或矩形使用保留的 O，预设和全屏也可用当前会话 P。

  ```go
  requests := []*protocol.SnapRequest{
      {Reference: "O1"},
      {Reference: "O1", Node: new("n20"), Strict: new(true)},
      {Reference: "O1", Region: &protocol.SnapRegion{Rect: &protocol.Bounds{Left: 120, Top: 360, Right: 960, Bottom: 1080}}},
      {Reference: "P1", Region: &protocol.SnapRegion{Preset: "middle"}},
  }
  ```

  首响 `Response.Image.Data` 是 JPEG 字节，`Result.Image.Base64` 已清空。`Response.Image.Crop` 和 `Result.Image.Crop` 均为原屏选区，全屏为 `nil`。例如 1080×2400 整屏图为 461×1024，上例矩形图为 840×720，左上对应原屏 (120,360)。按[图像回投规则](interface.md#51-post-apisnap)分别换算两轴并加上原点。读图不产生输入授权。

  客户端核对 `captured_at`、`read_only=true`、`media_type="image/jpeg"`、`screen`、选区、长边与 JPEG 实际尺寸。局部图缺少 `crop`、矩形或预设与请求不符、全屏或其他图片带 `crop`、图与错误或观察同框，均按 `invalid_response` 拒绝。重复 `P`、`status(P)` 和失败结果无图。`stale_screen` 或 `target_changed` 后可重新观察再选取目标。
- **连续观察（`Client.Watch`）**：发送 `POST /api/watch`（`reference` 与可选 `fps`/`frames`）。成功首响必须同时具备合法的 `Result.Watch` 摘要与顶层 `image`（分镜 JPEG，长边 ≤`2048px`）；客户端解码至 `Response.Image` 后清空 `Result.Image.Base64`，摘要保留 `fps`/`requested_frames`/`captured_frames`/`dropped_frames`/`cols`/`rows`/`elapsed_ms`/`frame_offsets_ms`。只有图片而无 `Watch` 摘要按 `invalid_response` 拒绝；只有 `Watch` 的重复 `P`/`status(P)` 冻结摘要与失败结果均不伪造图片。
- **动作后连拍（`Client.Act` 且 `watch`）**：请求编码拒绝 `watch` 与 `wait_for` 或 `image=true` 同发。首次成功响应的顶层 `image` 仅与 `outcome=executed`、`act_watch.status=complete` 同框（可同时携带 `observation`，含 `status=failed` 的 503 树失败）；客户端解码至 `Response.Image` 后清空载体。`act_watch=failed` 或 `not_started`、顶层 `error` 与图片同框，或 `act_watch` 缺失均按 `invalid_response` 拒绝；重复 `P`/`status(P)` 只回 `act_watch` 摘要，不带图片。
