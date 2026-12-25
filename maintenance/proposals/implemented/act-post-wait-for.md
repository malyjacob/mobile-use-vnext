# 提案：让 act 按 wait_for 的条件交付动作后观察

状态：已实现（实现提交 `564e8ca773e200f0e0935698f16de793380b3d0f`，2026-12-25）。
实现与验证见[同名验证记录](../../verification/act-post-wait-for.md)。第 0–10 节保留确认时的方案与基线行号，第 11 节记录落地结果。

基线提交：`4981d4a8782dc9f93123a8b35c44206048609cf3`（分支 `master`，2026-12-25）。
适用范围：手机 HTTP、Go 客户端及手机 HTTP MCP 的八种 `act`，包括重复 P、`status(P)`、动作后附图与接入指引。
影响范围：`internal/{protocol,engine,httpapi,client,mcp}`、`android-control`、`scripts/mcp-probe`、`eval`、`skills/mobile-use`、`docs`、双语 README、版本源与生成物。复用 `internal/observation` 查询器，分工见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。`act` 请求增加可选 `wait_for`，响应与留存 P 可带现有 `wait`。建议共同契约 `66 → 67`，独立 `wait_for` 的必填项与语义保持原样。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。代码前进后须重新核对，重点检查 `act.go`、`settle.go`、`wait_for.go`、`operations.go`、`capture.go`、传输期限、工具目录和版本源。

---

## 0. 摘要

点开搜索页时，Agent 可以在同一次 `act` 中要求等到指定的输入框出现。普通点击的写法和行为保持不变。
动作确认后，显式等待接管后观察的选帧，复用独立 `wait_for` 的目标、稳定和定时三种模式。
引擎在原工作位处理一次动作，最多发布一份新观察。`outcome` 回答动作是否执行，`wait` 说明等待怎样结束、终帧上能确认什么。
只核对单帧页面条件。跨帧追踪原对象、重试输入和连续操作均不在范围内。

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。见[路线图优先级三](../../agent-interaction-roadmap.md#L102)和[双轨要求](../../dual-track-roadmap.md#L207)。Agent 知道需要什么页面时，当前 `act` 仍可能交回已经判稳的加载页。若要等待输入框，就得再读一次结果、再发一次工具请求，取得第二份观察。页面未知时，第一次观察本身就有价值。

[上版实机记录](../../verification/compact-target-inspect-wait.md#L223)中，点击 Toggle 后另等 Item 1 选中，独立等待的 HTTP / MCP 耗时分别为 82 / 93 ms。这是一次额外调用的实例，不能据此认定当时必须等待，也不能把这两个数当成组合调用的提速幅度。

### 1.2 证据链

| 路径 | 基线依据与约束 |
| --- | --- |
| HTTP 与 Go | [DecodeAct](../../../internal/protocol/requests.go#L1038) 与 [Encode](../../../internal/protocol/encode.go#L219) 只传动作、引用、图和连拍。[HTTP](../../../internal/httpapi/server.go#L524) 解码后预留交付额度再调引擎。[Go Act](../../../internal/client/client.go#L242) 走普通请求期限。 |
| MCP | [prepareCall](../../../internal/mcp/server.go#L805) 对独立等待传原请求，对动作逐字段重建请求。只改 HTTP 结构会在这里丢字段。[act Schema](../../../internal/mcp/schema.go#L1163) 还限制顶层组合。 |
| 接纳与执行 | [静态规划、取位和认领](../../../internal/engine/act.go#L158) 与 [认领时确认基线](../../../internal/engine/act.go#L769) 先于派发。[执行分流](../../../internal/engine/act.go#L443) 先处理焦点未确认、uncertain、partial 与未执行，完整确认后才进入连拍和常规后观察。 |
| 两条采样路径 | [普通动作](../../../internal/engine/settle.go#L493) 可以因两帧摘要相同结束。[独立等待](../../../internal/engine/wait_for.go#L94) 自行登记 P、取位、[按条件选帧](../../../internal/engine/wait_for.go#L315)，从[最终精简快照](../../../internal/engine/wait_for.go#L185)给出编号。再次调用公开入口会遇到[工作位冲突](../../../internal/engine/operations.go#L546)。 |
| 交付与失败 | [普通附图](../../../internal/engine/capture.go#L1184) 会刷新树。[等待附图](../../../internal/engine/wait_for.go#L460) 可复用候选，但[提交](../../../internal/engine/wait_for.go#L528)没有传入动作前观察。[动作后树失败](../../../internal/engine/act.go#L505) 保留 executed，滚动还要独立判定 effect。 |
| 期限 | [工作位](../../../internal/engine/operations.go#L423) 同时设上下文和截止时间，后者传给[手势派发](../../../internal/engine/gesture.go#L723)，[时钟](../../../internal/engine/engine.go#L1095)到界冻结。[独立等待](../../../internal/engine/operations.go#L560) 另有自己的预算。 |
| 指引 | [Skill §3–4](../../../skills/mobile-use/SKILL.md#L34)、[Instructions](../../../internal/mcp/schema.go#L112) 和 [act Description](../../../internal/mcp/schema.go#L524) 引导先读动作结果再视情况等待。[示例测试](../../../internal/mcp/skill_test.go#L75) 固定只接受一个 JSON 示例。 |

### 1.3 为什么直觉会出错

- 一个旧页面也可能满足条件。点击刷新后，提示尚未出现就可能满足 `absent`。即使终帧唯一，也可能只剩另一个同名开关。[同名开关实测](../../verification/compact-target-inspect-wait.md#L218)说明状态筛选后的单一命中不能代替目标唯一。
- 命中后再跑一遍原收敛或带图刷新，提示可能已消失。直接套用独立等待的发布路径又会丢失动作前后对比。
- 同时连拍并等条件会让“命中就返回”和“拍完整段”冲突。串行也可能错过目标，或让分镜在[结案复核](../../../internal/engine/act_watch.go#L354)时超过 15 秒图龄。

## 2. 目标与非目标

- 对同一份完整精简快照、同一组条件，两种等待给出同一判据、计数与编号。在一次动作的原 P 内等待，不消费第二个 O，不交付中间页面。
- Agent 可以只给动作。明确需要终页时可带等待及单图，需要看动作开始后的过程时可选连拍。未加载 Skill 的调用方也能从 MCP 发现信息作出选择。
- 不增加工具、输入授权、自动重派、按描述执行、组合逻辑、历史事件检测或业务成功判定。不改独立等待、普通动作、`act(watch)`、输入重验或文字写后核验。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 保持分步 | 读 `act` 后按需 `wait_for` | 最少改动，保留中间决策 | 已知条件也可能多一轮，短暂目标可能错过 |
| R2 只核对普通终帧 | 原收敛结束后算一次条件 | 只多一次内存查询 | 加载页提前判稳后仍要另等 |
| R3 先收敛再轮询 | 普通观察之后追加等待 | 两段采样，若先发布还会多出 O | 第一段可能耗尽提示的显示窗口 |
| **R4 一次选帧** | 显式等待接管后观察，复用等待结果 | 需衔接工作期限、附图与动作事实 | 条件选错会等到超时，命中时页面仍可能变化 |

选 R4。未知页面保留普通 `act`，需要先看中间状态时仍可选 R1。R2 和 R3 都让原收敛决定第一次检查条件的时机。

## 4. 判据

### 4.1 请求

点击当前观察中的搜索入口，等唯一的可输入搜索框，附一张终页图。下例假设该输入框自身显示“搜索”。

```json
{
  "reference": "O1",
  "operation": {"type": "tap", "target": {"ref": "n6"}},
  "wait_for": {
    "target": {"text": "搜索", "role": "input", "action": "text"},
    "until": "unique"
  },
  "image": true
}
```

`operation.target` 仍指动作对象，`wait_for.target` 只描述动作后页面。八种操作都允许可选的顶层 `wait_for`。省略整个对象走原路径。对象只接受下表字段。

| 成员 | 规则 |
| --- | --- |
| `target`、`state` | 逐项继承[精简对象查询](../../../docs/interface.md#L869)。`target` 至少含 `text/role/action` 之一，`match` 依赖 `text`。`state` 非空且依赖 `target`，保留显式 false 与空串。无 `ref`。 |
| `until` | 仅随目标，`exists`（有目标时默认）、`absent`、`unique` 三选一。 |
| `timeout_s` | 可选整数 1–40，省略取 5。`stable=true` 时至少 2。显式 0 非法。独立 `wait_for` 仍须填写。 |
| `stable` | 布尔，默认 false。有目标时可附加稳定要求。 |
| `full` | 布尔，默认 false。true 强制本次等待交付 full，否则沿用动作的基线池。 |

顶层 `reference` 仍须为当前 ready O。单图用顶层 `image=true`。嵌套 `reference`、`image`，顶层 `full`，以及 `operation.wait_for` 均非法。`watch` 与 `wait_for` 按成员存在性互斥，`watch` 与 `image=true` 继续互斥。`watch` 搭配 `image=false` 仍合法。

请求逐层严格解码，拒绝显式 null、大小写变体、重复键、未知字段、错误类型、尾随值及非法正则。先完成形状、组合、查询校验再取位和认领。HTTP 参数错误为 `422 invalid_request`，MCP 沿用工具接入错误，Go 编码失败不发请求。均不消费 O，不触碰设备。服务端直接调用引擎也要在认领前完成校验。

### 4.2 三种模式

| `wait_for` 示例 | 怎样结束 | 正常触发值 |
| --- | --- | --- |
| `{"target":{"role":"input"}}` | 默认首次满足即选用该帧。有 `stable=true` 时只在稳定门通过的当帧检查条件 | `exists / absent / unique`，或 `timeout` |
| `{"stable":true}` | 只等内容稳定 | `stable` 或 `timeout` |
| `{"timeout_s":2}` | 只等指定时长，期间不轮询，到期采一次 | `elapsed` |

没有目标且 `stable` 为假或省略时，按纯定时处理。因此显式 `{}` 表示定时 5 秒。普通点击应省略整个成员。`full` 只影响交付，不选择模式。

沿用[三态函数](../../../internal/protocol/query_results.go#L40)。在可读的完整精简快照上，T 为状态筛选前目标数，M 为明确满足数，U 为状态未知数。任一状态明确冲突即排除该对象。空根或只有 context 时一律 `unknown`。

| 条件 | `met` | `unknown` | 其余可读情况 |
| --- | --- | --- | --- |
| `exists` | M > 0 | M = 0 且 U > 0 | `unmet` |
| `absent` | M = 0 且 U = 0 | M = 0 且 U > 0 | `unmet` |
| `unique` | T = 1 且 M = 1 | T = 1 且 U = 1 | `unmet` |

只有 `met` 能触发目标命中。稳定要求不改变终帧的三态判定。动作前的树、等待期间其他帧、图片和差分条目都不参与终帧查询。

### 4.3 结果与恢复

复用顶层 [`wait`](../../../internal/protocol/responses.go#L245)，不新增 `expect`、`act_wait` 或动作结局。上例若唯一命中，关键字段可以是下列结果。为便于阅读省略了观察树等字段。

```json
{
  "outcome": "executed",
  "wait": {"trigger":"unique","elapsed_ms":675,"observation_id":"O2","condition":"met","matches":["n12"],"total":1},
  "observation": {"id":"O2","status":"complete"}
}
```

- `trigger` 是等待退出原因，`elapsed_ms` 从等待开始算至验证发布或验证失败。`timeout` 可与 `condition=met` 共存，例如最后一帧满足目标而稳定门未过。不能将其报告为按时满足全部要求。
- 有目标且发布了 O 才给 `observation_id`、`condition`。可读时给 `matches` 和 `total`，零命中保留 `[]` 和 0。有状态要求给 `target_total`。U 非零给 `unknown` 和 `unknown_total`。两组各保留前序前 20 个，任一截断才给 `truncated=true`。无可读对象时给 `unknown` 判定并省略计数和列表。纯稳定、纯定时只给触发与耗时。
- 已确认的动作始终保留 `executed`。`wait`、`observation`、`effect`、`text_input`、警告、自动恢复与会话终态各自表达。只按新 ready O 继续输入。超时、未满足或未知均不触发自动重试。
- 留存的终态 P 与首次响应共用冻结摘要，`status(P)` 和重复 P 深拷贝该摘要，不返回树、图或新输入权。编号只指原 O。运行中不提前暴露尚未提交的等待结果。

## 5. 算法

### 5.1 引擎时序

以下时间点只用于内部设计与验证。调用方只需选择等待模式和预算。

```text
取位 A ── 重验、派发、确认 E ── 补足动作首帧间隔 ── W ── 等待 ── F ── 验证采集与发布
       原动作截止 A + 50s                            │           │
                                           W + timeout_s    最多 35s
```

```text
校验请求，编译本次查询
按 act 登记并查重 P，静态规划，取得 WorkAct，认领一次 O，重验，派发
若未请求等待或没有完整执行证据，走原对应分支
记下 executed，核对原工作、会话、显示与动作阶段截止
在同一工作位进入只读后观察，补足剩余首帧间隔
W = 等待开始时刻
按独立等待的策略选择候选，冻结真实退出原因 F
在原显示绑定下完成终帧、可选图片及动作前后比较
按最终选中的完整精简快照绑定等待摘要和 O
结算滚动等动作事实，结束原 P，释放工作位
```

1. 只在[完整动作确认](../../../internal/engine/act.go#L472)后进入等待。自动提交的文字动作以提交确认计时。写入接受但含读回警告的纯写入仍按 executed 处理，保留警告。焦点未确认、写入后未提交的 partial、重验失败交付、未执行和 uncertain 保留原有观察与恢复规则，不启动等待，不附 `wait`。
2. 复用[分档](../../../internal/engine/settle.go#L66)和[已耗时间扣减](../../../internal/engine/settle.go#L381)。从 E 起，转场档 200 ms，scroll/swipe 500 ms，纯写入和轻量编辑键 80 ms。只补剩余时间，已耗满就立即进入 W。**三个模式都从 W 独立计算 `timeout_s` 和 `wait.elapsed_ms`**。纯定时也在 W 后等足 N 秒。静默期可中断，不做原判稳采样。独立等待和连拍不加这一步。
3. [轮询](../../../internal/engine/wait_for.go#L221)使用原工作上下文和固定的会话显示快照。采样起点至少相隔 600 ms，单帧上限取 16 秒与剩余窗口的较小值，80 个有效样本封顶。`stable=true` 用[内容摘要](../../../internal/engine/wait_content.go#L27)连续三帧，忽略节点矩形、编号和无动作叶的文字、值与提示。目标只要求通过稳定门的当帧成立。默认首帧即可命中。纯定时不轮询。
4. 失败尝试中断连续计数并清除可复用候选，沿用原连续失败探屏与提前失败分流。到期或样本封顶冻结 `timeout`。仅复用 15 秒内且之后没有失败的末次有效帧，否则重新取一次终帧。命中复用当帧。定时退出冻结 `elapsed`，只做终采。`quality` 沿用 [waitQualityOf](../../../internal/engine/wait_for.go#L569)，无需凑样本。首帧命中可为 `unknown/1/condition`，纯定时为 `unknown/0/not_sampled`。
5. 终采共用[等待验证路径](../../../internal/engine/wait_for.go#L416)。传入动作的上一份观察、动作相态和 `full` 选择，返回选中的内部观察。带图时走同一次探屏、取图、目标复核、图树时距及编码检查。候选有效时不在取图后再读树。`observation.image` 属于终页，树与图可能有时间差。单图不用分镜的顶层 `image` 载体。
6. 复用 [tree_change](../../../internal/engine/capture.go#L669) 与 [visual_change](../../../internal/engine/visual_change.go#L138) 的资格、前后帧和图源复用逻辑。带图路径保留读取前后几何检查和 `postSFID/imageRequested`，不得为比对另补一次截图。用最终内部观察和等待质量做[滚动判断](../../../internal/engine/scroll.go#L2197)。无足够证据报 `unknown`，不能用命中代替位移或用单样本推断[未观察到位移](../../../internal/engine/scroll.go#L2146)。

### 5.2 期限与撤权

令 N 为生效的 `timeout_s`，D 为动作档的首帧间隔。工作截止和传输上界见 §6.2。等待超时是正常退出原因，工作截止则关闭提交权。

- 保留同一 P、工作位和撤权来源。组合路径从取位起持有可取消的根上下文，固定原传输、App、显示代次和跟踪信息。动作阶段子上下文受原截止限制，手势请求等沿用它。确认后在短锁内重验 `op` 仍运行、原工作拥有者、原会话与显示、STOP、设备及期限。只有及时确认且授权仍有效才切换至后观察阶段。新阶段只允许读取，不得重开输入派发。
- 从同一撤权根建立后观察的有界子上下文，不能派生自即将到期的动作子上下文。同步切换工作截止和实际使用的上下文，旧调用只持有自己的不可变阶段快照，禁止并发读写未受保护的字段。时钟、冻结、资源释放和[最终提交](../../../internal/engine/capture.go#L853)必须看同一有效期限。释放原工作时取消整条链。旧计时器不能结束新阶段，已到界或冻结的工作也不能复活。
- W 后给足 N 秒等待，F 后验证子期限 V 取 `min(F + 35s, 后观察工作截止)`。现有[验证上下文](../../../internal/engine/wait_for.go#L151)只传给部分步骤，[锁内发布检查](../../../internal/engine/capture.go#L855)只见工作截止。组合路径须把 V 传至候选投影、基线选择及锁内提交，在首次修改公共状态前以当时单调时间复验。已达 V 不得发布或推进编号、基线、revision。依次判定撤权、工作截止、单独验证到期。静默、等待、验证、投影和提交均可被 STOP / 撤权打断。已派发的 Android 命令不保证撤回。
- 组合调用保留 `act` 的取消归属。[裸 HTTP 的动作工作上下文](../../../internal/engine/operations.go#L448)与响应连接分离，断链后通过原 P 查证。MCP 取消沿用[有界 end(P) 与动作清理](../../../internal/mcp/server.go#L434)，取消回包不交付树、图和等待摘要，保留已知执行事实，从服务端 P 恢复。独立等待继续按其请求上下文取消。

### 5.3 提交与失败

预览不推进编号、基线或 revision。锁外构造候选，按[提交时的基线池](../../../internal/engine/capture.go#L581)选择 full 或 delta。等待摘要要绑定实际胜出的 compact，即使差分为空或历史基线换号。组合路径可在锁外为 full 及各合格 delta 候选预计算各自的有界查询结果，提交时只选择对应摘要、填 O 和耗时。无目标时跳过查询。不得持状态锁遍历树。

在[发布 O 的同一临界区](../../../internal/engine/capture.go#L720)冻结与该 O 对应的有界等待事实。动作结案前仅内部保存，终态才投影。若在发布后、结案前撤权或截止，P 保留已提交的历史摘要，不再交付失效材料或授予输入权。滚动推断的提交另验归属，未提交则未知。未能发布时只能在原 P 仍可正常结案时保存实际已经发生的退出原因和耗时。时钟与处理器争用时以首次合法提交或冻结为准，迟到结果不得覆盖。组合路径在结案锁内重新取时并复核权限，不能直接沿用[失权时返回原结果](../../../internal/engine/act_watch.go#L425)的分支。

| 分支 | 交付与恢复 |
| --- | --- |
| 未确认完整动作 | 沿用各动作原结果。即使有重验或文字恢复观察也不给 `wait`。 |
| 已发布 O 且结案时仍有效，包括等待超时 | HTTP 200，`executed`、`wait` 和新 O。图片独立失败给 `partial`、`missing=["image"]`。条件判定不受图片影响。 |
| 等待期提前失败，尚无触发原因 | 保留 `executed`，按后观察失败交付 `observation.status=failed` 和实际受控错误，不造 `timeout`，无 `wait`。 |
| 已正常退出等待，验证在期限内失败 | 保留 `executed` 和仅含 `trigger/elapsed_ms` 的 `wait`。无图给 failed，可交付只读图时给 `partial`、`missing=["tree"]`、`image.read_only=true`。 |
| 仅验证子期限 V 到期，工作仍有效 | 保留 `executed` 和 `trigger/elapsed_ms`。没有合法终帧，按 `observation.status=failed`、`missing=["tree"]` 及 [hierarchy_unavailable](../../../internal/protocol/errors.go#L224) 处理。不交付超期候选或补取材料。 |
| 上述后观察失败且工作仍有效 | 首次 HTTP 503，`post_observation_failed`，沿用 `observe(P)` 恢复。无 O 不得给编号、计数或 `condition`。 |
| 撤权先于发布 | 不发布候选、不补采、不写迟到摘要。已确认动作保留 `executed`，按 `executed_revoked` 与 `status(P)` 恢复，保留会话终态。 |
| 已发布 O，结案前撤权 | 非取消首次响应与终态 P 均保留 `executed` 和已提交的历史 `wait`。按 `executed_revoked / status(P)` 恢复，清除图树。摘要中的编号不能恢复输入权。 |
| 动作已确认、会话仍有效，仅工作截止 | 非取消首次响应与终态 P 均冻结为 `executed / work_deadline`。已发布时保留历史 `wait`，发布前不附摘要。无顶层错误或图树，HTTP 200，按 `observe(P)` 恢复。与正常的 `trigger=timeout` 分开。 |

沿用 [HTTP 状态](../../../internal/httpapi/server.go#L782)、[恢复优先级](../../../internal/engine/recovery.go#L118)及 [MCP act 规则](../../../internal/mcp/server.go#L669)。MCP 非取消结果仅在 `outcome=executed` 时 `isError=false`，包括后观察失败。取消始终为 true。会话撤权优先于仍有效会话下的工作截止。原 [act_watch 冻结特例](../../../internal/engine/retirement.go#L215)与组合等待共用已确认动作的截止处理，互不产生对方的字段。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `internal/protocol/{requests,query,encode,query_results,responses,decode_response}.go` | `ActRequest.WaitFor *ActWaitOptions`，内部 `TimeoutSeconds *int` 或等效存在性记录。共享查询解码、校验及有效值函数。复用 `WaitResult` 与 O 绑定校验，拒绝组合结果同时携带 `act_watch`。 |
| `internal/engine/{act,operations,engine,retirement,act_watch,settle}.go` | 只在显式等待时切换阶段。保留输入分支、首帧起算、滚动与文字事实。调整冻结、[P 视图](../../../internal/engine/engine.go#L1674)与迟到结果处理。 |
| `internal/engine/{wait_for,capture,visual_change,scroll}.go` | 提取接受现有工作和原会话快照的内部等待过程。共享轮询、候选选择、质量、验证与摘要构造。独立入口仍自行准入。组合入口不调用 `Engine.WaitFor`，不重新解析已认领的 O。 |
| `internal/httpapi/{server,delivery}.go`、`internal/client/client.go` | 保留现有解码与图树额度，按组合请求设置期限，验收客户端读图、失败与传输异常的 P。 |
| `internal/mcp/{schema,server,result_text,result_projection}.go`、`skills/mobile-use/SKILL.md` | 更新 §6.5 的四处英文指引。MCP 透传已解码的完整动作，复用[等待行](../../../internal/mcp/result_text.go#L569)，核对三种模式和取消包装。 |
| `internal/engine/control_activity.go`、`android-control` 的 `ControlState`、`ControlCopy` 及相关测试 | 保留 `kind=act`，等待期使用 `act.wait.poll`，验证用 `act.wait.capture`。补受控相态映射，避免显示成普通判稳。保留文字与滚动摘要优先级。 |
| `scripts/mcp-probe/{checks,query_schema,result_query,result_v4}.go` | 扩展[目录检查](../../../scripts/mcp-probe/checks.go#L475)和[结果核对](../../../scripts/mcp-probe/result_query.go#L351)，验证内嵌与独立默认值差异、单图位置、重放和正文一致性。 |
| `eval/fixture/main.go`、`eval/mobile_use_eval/{scenarios,paired,mcp_client}.py`、`eval/tests` | [夹具](../../../eval/fixture/main.go#L108)在动作生效后取得模拟帧，[场景](../../../eval/mobile_use_eval/scenarios.py#L758)等待后附图、发布一次 O。组合等待按模式统计，工具调用仍计一次。保留原评分语义。按需扩展 Android 隔离靶。 |

### 6.2 配置与取值

| 预算 | 取值与依据 |
| --- | --- |
| 动作阶段 | 取位起沿用 `2 × WorkTimeout + 10s`，默认 50 秒。无组合等待不改期限。 |
| 等待阶段 | N 由调用方按 §4.1 提供，协议层统一默认 5 秒，给一般转场及稳定采样留余量。轮询沿用 `DefaultWaitPolicy`。D 由[现有引擎策略](../../../internal/engine/settle.go#L249)决定，保留[首帧校准](device-call-latency-reduction-and-settle-anchor.md#L37)，不给调用方新增调节项。 |
| 后观察工作截止 | `E + D + N + 40s`。沿用[等待预留](../../../internal/engine/engine.go#L202)，其中[验证采集最多 35 秒](../../../internal/engine/wait_for.go#L18)，余量容纳调度与提交。当前组合工作上界 `50 + 0.5 + N + 40` 秒，默认 95.5 秒，最大 130.5 秒。按实际确认时间切换，不把未用的动作时间累加给等待。 |
| 传输 | 仅组合请求参照 [shell 的按请求写期限](../../../internal/httpapi/server.go#L682)和[客户端显式超时优先](../../../internal/client/client.go#L454)。建议服务端解码后至交付前设 `N + 110s`，比工作上界多 19.5 秒。真正写响应仍用[15 秒发送限额](../../../internal/httpapi/delivery.go#L113)。Go 隐式默认取 `N + 150s`，覆盖请求读取、工作与交付并留传输余量。尊重显式超时和更早的父上下文。HTTP 全局和其他入口期限不变。 |
| 交付 | 请求体上限仍为 64 KiB。无图 256 KiB、单图 1 MiB，仍受[两槽共 4 MiB](../../../internal/httpapi/delivery.go#L17)约束。等待不另占交付槽。 |

默认值仅在对应配置源定义。发布前用预算关系测试约束工作、传输和外层调用。若无法应用必要的 HTTP 写期限，应在派发前以受控 `503 delivery_unavailable` 结束，不带着已知不足的期限消费 O。

### 6.3 日志与可观测性

复用 `operation_id`、`wait.done` 的 `trigger/samples/stable/ms` 和已有观察质量、动作结案事件。只在原事件适用时记录，样本数等诊断信息不另设响应字段。不记录目标文字、正则、状态值、输入、树、图、原始错误或凭据，不把条件正文放进控制同步、账本、清单或 P。

控制 App 等待期间可显示“正在等待操作后的界面”，验证期间显示“正在读取操作后的界面”。核对[当前首卡](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java#L157)、[相态映射](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L381)和进度轨。沿用[动作结案摘要](../../../internal/engine/control_activity.go#L535)，不将动作完成显示为条件满足。STOP 始终可用。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威、单向消费 | 引擎一次认领、一次派发流程、一个工作位、一个 P。等待不重新续租准入、不确认中间基线、不产生第二份输入权。 |
| 短锁与提交 | 设备访问、查询、图片处理和树比较在锁外。锁内只检查归属、代次、期限并提交有限事实。STOP 后禁止迟到发布，旧工作交接上限不变。 |
| 调度 | 等待期间维持工作位，原四类只读 FIFO、排队上限与忙冲突规则不变。长等待可能使排队项先到期。 |
| 事实分层 | 文字核验、滚动位移、视觉变化、动作、等待、观察与会话结果互不替代。补看与重放均不恢复输入权。 |

### 6.5 契约与文档影响

[唯一版本源](../../../release/versions.json)建议更新为 `0.92.0 / 67 / 98`。按[发布规范](../../../docs/release.md#L30)生成 Go、Java、XML 和 Manifest，复核源码提交与工具目录指纹。保留 14 个工具、`result v4`、`tree v8`、`inspect v5` 和现有 MCP 传输协议。共同契约精确匹配。

实现时同步 `docs/interface.md` 的动作请求、观察质量、附图、等待结果与错误表，`architecture.md` 的内部时序和期限，`control-protocol.md` 的相态白名单，`client.md` 的类型与传输预算，`mcp.md`、`integration.md`、`quickstart.md` 的调用与恢复，`benchmark.md` 的模拟语义。核对 `release.md`、`runbook.md`、其余含版本或操作示例的文档及双语 README。正式文档只写实际具备的行为。

**调用指引以决策为主。** 四处继续用英文。调用方只需知道完整动作确认后才等待，`timeout_s` 管等待窗口，动作和最终采集另计。首帧间隔、策略名、起算锚点、补等公式和工作位切换仅供引擎设计与测试使用。对外不增加相关参数、结果或学习要求。以下为建议文案，实施时结合上下文替换重复段落。

| 位置 | 使用者要回答的问题 | 建议写法与核对重点 |
| --- | --- | --- |
| MCP Server Instructions | 下一次调用选什么？ | “Use a plain act to explore an unfamiliar page. If you already know what to look for after the action, include wait_for in that act. Check the returned page first. If you still need to wait, call standalone wait_for without repeating the action.” 在[工具选择](../../../internal/mcp/schema.go#L99)、结果复用和图像选择处统一口径。 |
| 工具 Description | 何时用、拿到结果后怎么办？ | `act` 说明动作确认后才等、可选单图、连拍互斥。“Check outcome for execution and wait.trigger for why waiting ended. Only target waits with a published observation include wait.condition. A timeout can still return a matching page, and a match may predate the action. Never repeat an action solely because the wait timed out.” `wait_for` 说明独立用法仍需引用与超时。同步检查 `watch`、`observe`、`snap`、`inspect` 中涉及的选择建议。 |
| MCP Schema 及字段描述 | 放在哪层、哪些字段能一起填？ | 使用[共用查询片段](../../../internal/mcp/schema.go#L285)。`wait_for` 与 `operation` 同级。“After a confirmed action, wait for the requested target. Without a target, use stable=true to wait for stable content or set timeout_s alone to delay and capture once.” 明示空对象、默认 5 秒、区间、`stable` 下限、`full` 和互斥。嵌套对象封闭，`state/until` 依赖目标。独立工具保留必填 `timeout_s`，嵌套项不复制 P 引用或强制 full 文案。 |
| 仓库 Skill | 怎样处理实际任务和误判？ | 在 §3–4 就地加入 §4.1 的搜索例及超时恢复短例，保留早期连拍示例。区分“点完等输入框”“看开头的过程”和“先看陌生页面”。提醒旧页面也会命中，`absent` 不证明经历过加载，`unique` 不证明是原开关。只在用户授权范围内继续。 |

例如 Skill 中可写 “If O2 shows the intended search box and you are authorized to type, use its ref with O2. If the wait times out, check the returned page for a prompt or an error. If it is still loading, wait on O2 without tapping Search again.” 补充没有新 O 时按恢复提示处理。避免暗示 `met` 保证操作安全或业务完成。

**四处均不设字数、字符数、字节数、token 或总篇幅门槛。** 保留英文风格、前置元数据、真实请求解析、链接、工具覆盖、内容摘要、线上发现信息一致性和目录指纹检查。示例按覆盖的场景验证，去掉“仅一个 act 示例”的数量假设。篇幅统计只作诊断。协议请求长度、正则复杂度、图片和传输预算照常约束。

## 7. 预期效果与能力边界

### 7.1 能治什么

目标明确、普通后观察仍在加载时，有机会把动作和一次独立等待合并为一次调用。等待结束时交付可继续核对的页面和同一 O 下的编号。普通点击无需猜测预期。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 刷新后仍显示旧进度 | 目标原本就在，或者加载提示还没出现。单帧不能证明发生过刷新。 |
| 同名项替换后仍唯一 | 只核对当前页面。原对象的状态无法从同名或同编号推出。 |
| 瞬时提示漏掉、稳定页仍是错误页 | 采样有间隔，内容稳定也可能伴随动画。过程证据可选 `watch`，需另作判断。 |
| 找到输入框却不能安全操作 | 匹配不检查业务意图和未来遮挡。下一次输入仍须走原授权与重验。 |

### 7.3 成本

首帧命中可只轮询一次，定时等待只取终帧。条件长时间不成立会占用工作位和交付额度，最多 80 个有效轮询样本，失败尝试受时间约束，必要时另取一次终帧。候选编号对齐增加锁外查询成本，随合格基线数有界增长。P 多保留一份有界摘要，成功时可多一条 `wait.done`。普通调用不启动这些查询，但所有读取发现信息的模型都承担新增说明的阅读成本。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 严格入口、Schema、Go 往返 | 八分支覆盖省略、`{}`、单图、三模式、`false`、空值字符串。独立省略超时拒绝，内嵌默认 5。测 0/1/2/40/41、stable+1、互斥、错层、重复键、非法正则和 null。坏请求零派发，原 O 可用。 |
| 动作与等待边界 | 普通动作与连拍路径不变。重验拒绝、焦点未确认、文字 partial、uncertain 不进入等待。纯写入带警告仍核对，自动提交只在完整确认后核对。断言派发次数、认领和 revision。 |
| 时序与期限 | 用可控时间或直接断言预算。各档补足与已耗尽、三模式从 W 起算、首帧命中不再收敛、定时无轮询、稳定三帧、失败重置、80 样本、超时复用及终采。显式合法短时限触发超时，避免改错夹具。确认前后跨原截止、旧计时器、手势请求期限、显式客户端短时限、服务写期限失败分别测试。通过可控时钟只让 V 在候选生成后、锁内提交前到期，保证动作执行与触发摘要保留、无图树，revision 和基线不动，HTTP 503 并指向 `observe(P)`。 |
| 单帧真值和编号 | 与独立等待在相同样本下对照三态、`timeout + met`、空根、状态未知、同名开关、全量计数与 20/21 截断。覆盖 full、强制 full、空与非空 delta、历史基线换号。对同一 O 用 `inspect` 核对实际编号。 |
| 图片与动作事实 | 命中后页面变化也不刷新命中树。核对图树过期、图失败有树、树失败只读图、双失败、探屏失败和显示代次变化。验证 `tree_change`、`visual_change`、`matched_base`、滚动单样本证据不足、输入警告和 `text_input`。 |
| 竞争与重放 | 静默、轮询、取图、基线选择、发布前、发布后结案前分别注入 STOP、end 或截止。发布后分别覆盖处理器和时钟先结案，核对已提交摘要、无图树、撤权与截止的不同恢复入口。原会话失效不得授权新工作。真实重叠请求检查 busy、FIFO、额度不足和释放。原 P 首次、重复与 `status` 的已提交事实一致，重放无图树，无二次派发。检查 MCP 取消和裸 HTTP 断连差别。 |
| 发现与消费 | HTTP、Go、MCP `text/structured/both`、独立探针核对请求透传、`wait` 行、恢复、HTTP 503 与 `isError` 的区别。确认 App 相态、受控日志无查询正文。Skill 示例走真实解码，未加载 Skill 时仅凭发现信息可选择普通动作、内嵌等待、独立等待和连拍。核对纯定时与纯稳定无 `condition`，检查四处调用指引均未引入内部时序。离线夹具按一次动作和最终页面计分。 |
| 反向对照 | 暂时丢掉 MCP 转发的等待对象，应被透传测试检出。改成命中后重读树，短暂目标用例应失败。将首帧间隔扣入 N 或提前放宽动作期限，预算用例应失败。逐项还原并记录。 |

### 8.2 实机/系统级

全部为实施阶段计划。本提案没有执行构建、设备操作或验证。由主代理亲自完成全量测试、部署与实机判断。

1. **同源构建和核验。** 从同一干净实现提交执行下列命令。核对手机清单、内嵌载荷、源码、共同契约、包名、签名、大小、指纹和 SHA-256。构建替换 Windows 的 `build/mcp-probe.exe` 并核验 `build/host-tools-manifest.json`，确认两份清单指向同一提交和工具目录。
2. **单 APK 覆盖安装。** 核实设备序列号、厂商、签名、会话与借入任务后，用 `adb -s $serial install -r build/release/control.apk` 覆盖安装含手机 HTTP MCP 的控制 APK。保留配对和私有数据，不卸载或清库。打开控制 App 核对版本、授权、模式与服务。必要时按[隔离靶流程](../../../docs/runbook.md#L96)另行准备同签名测试靶，隔离靶不属于发布物。
3. **独立探针。** 先查 `adb devices -l`、目标机型和 `adb forward --list`，用 `adb -s $serial forward --no-rebind` 将两个空闲主机端口分别转至目标手机的 18880、18882。复核归属后按 [AGENTS.md 第 26 条](../../../AGENTS.md#L109) 读取对应 `MOBILE_USE_TEST_TOKEN_ONEPLUS` 或 `MOBILE_USE_TEST_TOKEN_REDMI`，用户级优先，空时才读进程级。缺失或核对后仍 401 请用户检查变量，不跨机尝试或回显。按[运行手册](../../../docs/runbook.md#L75)在仓库外创建私有临时配置。用新进程执行下方探针，要求 `RESULT PASS`、线上目录、Instructions、Schema 与描述一致。密钥不进参数、日志或记录，用后删除私有配置，只清理本次创建的转发。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

完成安装、双端口转发与认证核对后，用新探针执行独立验证。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
```

4. **最小闭环。** HTTP 与手机 HTTP MCP `both` 分别从已核实的虚拟屏建会话。复用[隔离靶](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/RefIntentActivity.java#L144)，必要时增加一个点击后延迟显示输入框、可读点击计数的受控场景。按相同初态比较普通 `act`、`act` 后按需独立等待、`act.wait_for`。记录真实调用数、交付 O 数、点击数、墙钟和返回材料大小。组合路径省略 N，带顶层单图，要求一次点击、一次调用、一份新 O、`unique/met`、图可读、同 O 补看编号一致。若普通动作已直接看到目标，记录零节省，不强加第二次等待。
5. 用同一靶检查纯稳定、显式 1 秒纯定时、同名目标唯一性超时且 `executed`、非法连拍组合拒绝后原 O 仍可用。长等待中以控制 App STOP，核对及时撤权、无迟到 O、原 P 不重派。正常场景 end 后查终态和可再准入。极端时限、换号和确定性竞争留作主机证据。无设备时写明实机未执行及原因。
6. 分开记录两份清单、磁盘替换、独立进程验收、手机场景与依赖方切换。依赖 Agent 的配置、私有 Skill 更新和重连由用户处理。

### 8.3 记录

实施后写 `maintenance/verification/act-post-wait-for.md`。记录实现提交、环境、实际命令与结果、反向对照、设备和证据边界、审阅意见取舍及未执行项的原因。分别说明代码落地、主机测试、实机观测与未覆盖项。原始图片、树、个人信息、私有配置及日志不入库。

草案审阅的三项建议均采纳。为避免验证子期限被较长的工作期限覆盖，补齐锁内检查和单独到期用例。为避免撤权或截止时泄露已失效的材料，拆开发布与结案的先后顺序，保留已提交摘要。为避免误读等待结果，指引先让调用方复用当前观察，并明确 `condition` 出现的前提。实施归档时将取舍写入 §11.2 或验证记录。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已定 · 范围 | 仅页面条件，默认命中就返回，不追踪原对象。三模式共用独立等待语义。`timeout_s` 默认 5 秒。`watch` 互斥，`image` 可组合。 |
| 用户已定 · 时序 | 保留当前动作首帧延迟，排除在等待窗口之外，按阶段计算工作期限。显式等待接管后观察选帧，省略不改变行为。 |
| 用户已定 · 指引 | 调用方只需理解用法与结果。Skill、MCP Instructions、Schema 和工具 Description 清楚简洁，无篇幅限制，不暴露首帧延迟机制。 |
| 本稿选用 · 随提案确认 | 三模式统一从 W 计时，包括纯定时。`{}` 等效定时 5 秒。`full` 在内层，`image` 在外层。复用顶层 `wait`，无等待触发事实则省略。 |
| 本稿选用 · 工程 | 工作与传输期限见 §6.2，受控相态见 §6.3，候选摘要与 O 同步提交，版本及交付按 §6.5 和 §8。 |

### 9.2 未决

无留待编码时决定的产品判据。§9.1 后两行由用户在授权实施前随提案确认或调整。实施中若需改变契约、判据或时序，先修订提案并重新确认。设备与转发由主代理在部署前按 §8.2 核实。

## 10. 实施顺序

1. 独立只读审阅草案，主代理逐条说明取舍，重大修订送复检。结论收敛后交用户确认，授权前只保留提案。
2. 核对基线。固定严格协议、时序、结果和失败分支用例。协议收敛后，等待过程提取和接入指引可并行准备。接入引擎、传输、控制端、探针与离线模拟，定向测试并做反向对照。
3. 更新唯一版本源，执行 `./scripts/generate-version.ps1` 及 `-Check`。用 Go 1.27、`GOEXPERIMENT=jsonv2` 运行 `go run ./scripts/toolcatalog`，核验摘要和目录指纹。同步正式文档，另请独立只读文档审计，修正后复检至 clean。
4. 代码与文档收敛后，主代理集中执行 `./scripts/test-nonengine.ps1` 和 `./scripts/test-engine.ps1`，以及相关 `./android-control/test.ps1` 和 `eval/` 离线测试。按真实结果处理。先提交实现，注明取舍与文档审计结论，提案仍保持“提案，未实现”。
5. 按 §8.2 从该提交构建核验，手机单 APK 保数据覆盖安装、Windows 探针替换并核验，双端口转发后独立验证 HTTP MCP 及最小实机闭环。主代理如实记录各项交付与依赖方边界。
6. 实现提交落盘后另行归档。移入 `maintenance/proposals/implemented/`，修正并检查相对链接，头部写实现提交与验证链接，补 §11.1 落点、§11.2 差异及理由和审阅取舍。部分落地注明缺口。按需更新维护状态，单独提交归档。

---

## 11. 实现结果

实现提交 `564e8ca773e200f0e0935698f16de793380b3d0f`。各项验证、实机样本与交付边界见[验证记录](../../verification/act-post-wait-for.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4 请求和三模式 | [DecodeAct、ActWaitOptions](../../../internal/protocol/requests.go)、[EffectiveTimeoutSeconds、ValidateOptions](../../../internal/protocol/query.go) 与 [ActRequest.Encode](../../../internal/protocol/encode.go) 处理嵌套选项与组合校验。目标、稳定、定时共用等待判据。八类动作均可选择，默认 5 秒。 |
| §5.1 确认与选帧 | [Engine.Act](../../../internal/engine/act.go) 先校验查询，仅完整执行后进入 [enterActWait、captureActWait](../../../internal/engine/act_wait.go)。复用 [pollWaitConditions、completeWaitCapture、setWaitCondition](../../../internal/engine/wait_for.go)，同一份材料用于终帧、附图和动作变化比较。 |
| §5.2 分阶段期限 | [acquireWorkBudget、workAuthorizedLocked](../../../internal/engine/operations.go) 与 [beginUIDispatchStage](../../../internal/engine/ui_execution.go) 固定原工作、派发阶段与只读阶段。受同一根上下文撤权，等待享有完整窗口。验证子期限复核至发布。 |
| §5.3 结果与恢复 | [publishTreeAttempt](../../../internal/engine/capture.go) 选择编号，[actWaitCommit.prepare、bindLocked](../../../internal/engine/act_wait.go) 锁外计算、随 O 冻结。[commitActWatchTerminal](../../../internal/engine/act_watch.go) 和 [freezeWorkLocked](../../../internal/engine/retirement.go) 在失权时退役不可交付的 O。[operationViewLocked](../../../internal/engine/engine.go) 仅在终态投影组合等待。 |
| §6.1–2 接入与传输 | [Server.act](../../../internal/httpapi/server.go) 和 [Client.Act](../../../internal/client/client.go) 按生效秒数设置组合期限，保留显式更短的调用预算。[prepareCall、cancelledWithTrace](../../../internal/mcp/server.go) 传完整动作并处理取消。 |
| §6.3–5 指引和观测 | [ServerInstructions、工具描述与 Schema](../../../internal/mcp/schema.go)、[仓库 Skill](../../../skills/mobile-use/SKILL.md) 与[接口契约](../../../docs/interface.md#6-post-apiact) 同步。[workDetailLine](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java) 和 [phaseLabel](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java) 区分等待与验证。复用受控的 wait.done 日志。 |
| §8 测试、评测、交付 | [引擎场景](../../../internal/engine/act_wait_test.go)、[期限与竞争](../../../internal/engine/act_wait_stage_test.go)、[HTTP 路由](../../../internal/httpapi/act_wait_test.go) 和 [MCP 投影](../../../internal/mcp/act_wait_test.go) 覆盖关键边界。[checkActWaitSchema](../../../scripts/mcp-probe/query_schema.go)、[checkActWaitDelivery](../../../scripts/mcp-probe/result_query.go) 检查目录与结果。[夹具 answer](../../../eval/fixture/main.go) 和 [Scene.act、Scene.wait](../../../eval/mobile_use_eval/scenarios.py) 支持组合。按 [0.92.0 / 67 / 98](../../../release/versions.json) 同源构建，完成手机覆盖安装、Windows 探针替换和双通道实测。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 产品范围与审阅 | 三种模式、等待与图片位置、互斥、时限和一次派发均按确认方案执行。采纳提案审阅的验证截止、撤权后历史摘要及新 O 使用指引，分别防止迟到发布、误授输入权与误重试。 |
| 实现审查 | 采纳四项建议。对未交付的 O 同步退役，保留纯写入的确认时间，在取得锁后判断滚动效果能否提交。另修复两入口共用的纯稳定边界，跨截止完成的预览不能触发按时稳定。两条路径都有失败复现和回归用例，见[验证记录](../../verification/act-post-wait-for.md)。 |
| 探针与设备 | 保留原 smoke 的普通 BACK 检查，避免失去普通动作覆盖。组合用例由适配器夹具和独立双通道实机脚本完成。真机选 OnePlus 的隔离靶，极端竞态由可控时钟和阻塞点验证，未把所有八类动作与所有故障组合逐一搬到手机。 |
| 交付边界 | 未修改其他 Agent 的配置、私有 Skill 或连接，按 §8.2 由用户管理。未执行跨对象追踪、批量操作或自动重派，均在本提案范围外。 |

---

## 附：本提案不改变的事项

原输入授权、目标重验、写入与提交保护、O/P 消费规则、会话与恢复权威、STOP 及退休交接、设备采集协议、独立等待与连拍、树及差分格式、消息边界、签名和配对规则保持原契约。
