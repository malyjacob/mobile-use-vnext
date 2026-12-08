# 提案：统一对外时间契约，延长租约和快照有效期

状态：已实现（实现提交 `2f0a80ea712ab97f96d6158887eac696347ddfbe`，2026-12-08）。  
实现与验证记录：[time-contract.md](../../verification/time-contract.md)。  
基线提交：`c2b2400383380400674b5541c223ec3f77a65838`（分支 `master`，`2026-12-08`）。  
适用范围：HTTP 和手机 MCP 的会话租约、`O` 输入期限、时间请求字段和公开时间戳，以及控制 App 的空闲时区校准。  
影响范围：`android-control`、协议、引擎、MCP、客户端、探针、评测、正式文档、Agent Skill 和发布产物。  
契约（`/api/*` 字段与 `contract_version`）：改变续租行为和 `keepalive.duration_minutes` 的默认值及范围；`shell` 与 `wait_for` 的 `timeout` 请求字段统一为 `timeout_s`；公开结构化时间戳采用手机最近一次空闲校准的 UTC 偏移。控制同步新增可选偏移成员。共同契约版本随发行递增。

行号、常量和默认值以基线为准。若 `HEAD` 前进，实施前重新核对引擎准入、发布、shell 结案及控制同步，Android 控制 App 可见性与同步，协议请求、MCP schema 与文本投影，以及 `release/versions.json`。

## 0. 摘要

`start` 建立 30 分钟租约，普通会话活动将常规租期补足至 20 分钟。`keepalive` 默认 30 分钟，接受 5–120 分钟，仍直接覆盖常规租期。`O` 的输入有效期从采集起点算 15 分钟，并受会话常规租期限制。引用当前会话 `O/P` 的查询和读屏可续租。`shell` 与 `wait_for` 用 `timeout_s` 表明请求预算以秒计。公开时间戳使用手机系统时区偏移，控制 App 前台打开且服务空闲时用现有同步每 5 分钟校准一次。

## 1. 问题

### 1.1 现象与代价

Agent 思考、回答用户或等待回复期间可能没有设备请求。现行普通租约窗口为 2 分钟，到期后会撤销会话。`O` 的输入窗口为 60 秒，已过期的 `O` 用于动作时会收到 `409 observation_expired`。若会话仍活跃，Agent 可用原会话重新 `observe`，这会多一次调用和一份观察；若租约也过期，则不能在原会话中继续。耗时和缓存影响尚无实测数据。

公开请求的 `shell.timeout`、`wait_for.timeout` 要查说明才能确认单位。公开结构化时间戳与 MCP 文本均转成 UTC，用户需要自行换算才能与手机显示时间核对。

### 1.2 证据链

- 初始化和激活分别更新启动租约，发布首个 `O` 时再次补足启动租约；普通发布与 `wait_for` 准入使用普通租约。[start.go:99](../../../internal/engine/start.go#L99) · [start.go:289](../../../internal/engine/start.go#L289) · [capture.go:585](../../../internal/engine/capture.go#L585) · [operations.go:460](../../../internal/engine/operations.go#L460)
- `act` 认领之后续租，动作前另做现场重验；过期 `O` 在静态检查或认领时拒绝。引擎时钟遇到租约到期触发撤权。[act.go:117](../../../internal/engine/act.go#L117) · [act.go:136](../../../internal/engine/act.go#L136) · [act.go:424](../../../internal/engine/act.go#L424) · [engine.go:997](../../../internal/engine/engine.go#L997)
- `O` 取树或随附图片较早的采集起点，计算截止时使用的是本次发布续租前的常规期限；历史树仍可供 `inspect` 读取。[capture.go:277](../../../internal/engine/capture.go#L277) · [capture.go:542](../../../internal/engine/capture.go#L542) · [capture.go:585](../../../internal/engine/capture.go#L585) · [inspect.go:86](../../../internal/engine/inspect.go#L86)
- 查询路径各自解析目标。`snap` 与 `watch` 共用图片准入，`app(list)` 先解析原会话再取得查询工作位，`status`、`diagnose` 与 `inspect` 不占用设备工作位。`status({})` 也是客户端 `Discover` 的状态查询。[snap.go:70](../../../internal/engine/snap.go#L70) · [watch.go:39](../../../internal/engine/watch.go#L39) · [app_query.go:162](../../../internal/engine/app_query.go#L162) · [status.go:11](../../../internal/engine/status.go#L11) · [diagnose.go:29](../../../internal/engine/diagnose.go#L29) · [inspect.go:48](../../../internal/engine/inspect.go#L48) · [client.go:422](../../../internal/client/client.go#L422)
- `keepalive` 的默认值及整数范围由协议判定，当前直接改写常规截止。`shell` 的工作位保护、结案一次性续租及工作到期脱离各有明确边界。[surface.go:154](../../../internal/protocol/surface.go#L154) · [keepalive.go:48](../../../internal/engine/keepalive.go#L48) · [operations.go:337](../../../internal/engine/operations.go#L337) · [shell.go:236](../../../internal/engine/shell.go#L236) · [shell.go:405](../../../internal/engine/shell.go#L405)
- 当前 `shell.timeout` 由共享协议解码及校验，Go 客户端编码发往 HTTP，MCP 通过工具 schema 接收再透传请求。HTTP 响应写期限与 Go 客户端预算使用同一有效秒数。字段改名须覆盖这几处才能保证每一层使用相同的请求值。[surface.go:112](../../../internal/protocol/surface.go#L112) · [surface.go:364](../../../internal/protocol/surface.go#L364) · [encode.go:817](../../../internal/protocol/encode.go#L817) · [schema.go:531](../../../internal/mcp/schema.go#L531) · [server.go:760](../../../internal/mcp/server.go#L760) · [HTTP server.go:485](../../../internal/httpapi/server.go#L485) · [client.go:387](../../../internal/client/client.go#L387)
- `wait_for.timeout` 是必填整数，MCP adapter 转发给 Go 客户端；Python 评测也从自己的工具方法构造该键。其余公开时间型请求成员是 `observe.wait_ms`、`act` 的 `swipe.duration_ms`、`keepalive.duration_minutes` 和帧率 `watch.fps`，字段名已有单位或是约定单位的帧率名称。[requests.go:420](../../../internal/protocol/requests.go#L420) · [schema.go:125](../../../internal/mcp/schema.go#L125) · [schema.go:181](../../../internal/mcp/schema.go#L181) · [schema.go:323](../../../internal/mcp/schema.go#L323) · [schema.go:396](../../../internal/mcp/schema.go#L396) · [schema.go:595](../../../internal/mcp/schema.go#L595) · [server.go:666](../../../internal/mcp/server.go#L666) · [mcp_client.py:510](../../../eval/mobile_use_eval/mcp_client.py#L510)
- 引擎时间戳用 `UTC().Format`，MCP 紧凑文本又用 `UTC()` 归一，探针也显式将比较值转成 UTC。控制 App 已有主界面可见性和控制同步节拍，控制服务前台运行与主界面打开是独立信号。[engine.go:1284](../../../internal/engine/engine.go#L1284) · [result_text.go:318](../../../internal/mcp/result_text.go#L318) · [result_semantics.go:451](../../../scripts/mcp-probe/result_semantics.go#L451) · [MainActivity.java:146](../../../android-control/app/src/main/java/com/mobileuse/vnext/MainActivity.java#L146) · [ControlApplication.java:86](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlApplication.java#L86) · [ControlService.java:501](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L501) · [control.go:16](../../../internal/engine/control.go#L16)
- `shell` 现行路径先解析原会话，通用占位按当时的当前会话挂保护，再检查是否仍为原会话。原租期在间隙到界时，临时保护可能先提高有效截止。等待设备回执时，轮询在 I/O 前检查工作截止，回执可在截止后先于时钟进入普通结案，导致普通租约已过时漏掉按工作截止补期。这两处是本次 shell 租约语义需要处理的边界，按 §8 制作可控时序用例。[shell.go:463](../../../internal/engine/shell.go#L463) · [shell.go:502](../../../internal/engine/shell.go#L502) · [operations.go:342](../../../internal/engine/operations.go#L342) · [shell.go:236](../../../internal/engine/shell.go#L236) · [shell.go:708](../../../internal/engine/shell.go#L708)

### 1.3 为什么直觉会出错

会话闲置时长、`O` 的输入窗口和设备现场新鲜度是三个独立条件。延长租约只解决会话撤权，延长 `O` 的有效期才能减少静态画面上的重复观察。延长输入窗口仍可能遇到设备变化，现有实时重验继续判断动作能否派发。

## 2. 目标与非目标

- 让新会话和普通活动分别有 30 分钟和 20 分钟的闲置预算。明确每个工具的续租时点，覆盖只读工具和观察失败前已成功准入的交互。
- 让尚未被替换、认领或退役的 `O` 有最长 15 分钟的输入窗口。沿用单向消费、实时目标重验、树和图片采集新鲜度、保留容量及工具工作时限。
- 公开请求的时长单位可由字段名读出；HTTP/MCP、调用说明和配套 Skill 一致。两个超时字段改名，执行预算、等待结果、私有配置及客户端超时覆盖规则沿用现行契约。
- 公开结果使用最近一次接受的手机时区偏移。校准只发生在主界面可见且服务空闲时，复用既有控制同步。会话和设备工作使用原有计时与撤权边界。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 只调整时长 | 设置新的租约和观察窗口，续租入口维持原样 | 改动集中，查询与探活行为沿用现行契约 | 查询期间仍会闲置到期；即使持续操作，只要全部是查询，也可能失去原会话 |
| R2 延时并扩大续租（选定） | 对成功接纳或成功读取的会话活动补足 20 分钟，保留显式续租和 shell 的特例 | 更多接口影响租期，须同步发现说明及客户端行为 | 持续用 `O/P` 查询同一活动会话会维持租约；无引用的状态查询可用于探活 |

时区校准比较两条路线。仅在控制 App 启动服务时传偏移，运行期最简单，手机改时区后需重启才会更新。所选路线在主界面可见且服务空闲时随现有控制同步上传固定偏移，运行期复用内存值，不新增轮询；手机改时区或进入夏令时后，需等下一次满足空闲与可见条件的校准。

## 4. 判据

自动续租统一为 `常规 expires_at = max(常规 expires_at, 续租时点 + 20 分钟)`。在状态锁内取当前时刻，再判定目标是调用方当前未过期的活动会话，并验证原会话归属和适用的工作状态。拒绝、未知或其他会话的引用、已关闭或重放的本次 `P`、STOP 后迟到的结果都不能造成续租。有 `P` 的工具按新接纳的 `P` 执行。查询仅在显式 `O/P` 定位到调用方当前未过期的活动会话时续租，`status(P)` 的 `P` 是查询目标。受管 `shell` 按下面的工作截止和结案规则取时。

| 入口 | 续租时点 |
| --- | --- |
| `start` | 初始化、激活及首个 `O` 成功发布使用 30 分钟，沿用原有激活和首帧边界；拒绝新建和重放均不续租 |
| `observe`、`snap`、`watch`、`app(list)` | 在引用、活跃会话、当前设备/模式与工作位准入通过后续租一次；随后采集失败或取消不回滚已经发生的续租 |
| `wait_for`、`act`、`app(open/claim/handoff/close/kill)` | `wait_for` 保留现行准入续租，`act` 保留认领续租，五种 `app` 变更在成功认领 `O` 时续租；静态拒绝或预检失败不续租 |
| 普通工作成功发布新 `O` | 发布时保留现有的再次补足租期，使用同一次锁内提交所算出的续租后常规期限截断新 `O`；已发布的旧 `O` 不回写 |
| `status`、`diagnose` | 只有显式传 `O/P` 且引用定位到当前活动会话时才续租；无引用的 `status({})`、`diagnose({})` 和借助 `status({})` 的 `Discover` 均不续租 |
| `inspect` | 历史树查询成功后重验源观察归属，只能为其所属且仍是当前活动的会话续租；树读取或响应预算失败不续租 |
| `keepalive` | 在现有锁内重设常规截止 `now + duration_minutes`，省略为 30 分钟，允许 5–120 的整数；无额外普通续租 |
| `shell` | 保留临时保护。越过派发边界且原会话仍符合结案条件时，按 `settle_at + 20 分钟` 单调补足一次，按 §5 处理 |
| `app(find)`、`notify`、`end`、STOP | `find`、`notify` 保持独立于租约；`end` 和 STOP 走撤权或既有拒绝路径 |

`O` 输入截止为 `min(本次采集最早读取起点 + 15 分钟, 发布时的常规租约截止)`。输入仍要求会话有效、`O` 可认领及现场重验通过。`keepalive` 和只读调用均不重置已有 `O` 的截止；已过期或已消费的历史 `O` 仍可被查询，能否用它定位会话按对应工具既有规则判断。

| 公开请求字段 | 判据 |
| --- | --- |
| `shell.timeout_s` | 可选整数，1–900 秒，省略 60 秒 |
| `wait_for.timeout_s` | 必填整数，1–40 秒，`stable=true` 至少 2 秒 |
| `observe.wait_ms`、`swipe.duration_ms`、`keepalive.duration_minutes`、`watch.fps` | 沿用现有已标明单位的名称和行为 |

`shell` 与 `wait_for` 的旧 `timeout` 键都按未知字段拒绝，和新键同传也拒绝。响应中的 `wait.trigger=timeout`、`wait.matched` 的 `timeout`、`shell.termination=timeout` 仍是现有结果枚举。

时区校准的资格要求控制 App 主界面可见，并且设备服务没有启动中或活跃会话、没有当前工作位或仍在阻塞准入的受管 shell，且当拍无 STOP 或关停。预览或后台通知常驻的可见性不等价于主界面打开。首次满足资格时尽快校准，后续样本按 Android 单调时钟至少相隔 5 分钟，使用既有同步的下一拍。已知忙或不可见时省略采样和附带字段，沿用常规心跳，不增补发队列或网络请求。App 在发送前按最新可见性和本地停止事实复检，服务端在状态锁内按实际闲忙决定是否接纳。两端判断分别使用各自当前事实，上一拍之后短工作已结束并恢复空闲时可以接纳。

## 5. 算法

普通准入沿用现有工作位，锁内校验原会话和本次工作仍可接纳后再使用引擎续租逻辑。`observe` 与 `app(list)` 现有的先解析再占位路径须在续租前锁内核对原会话 epoch 和工作归属；读取旧结果或实际绑定到其他会话时不能回退到给当前会话续租。`snap` 和 `watch` 在共用准入临界区续租。`inspect` 保留不可变读取材料，树算法跑在锁外，成功后带源 epoch 重新入锁；查询结果可以继续返回历史材料，即使届时会话已结束。带 `O/P` 的 `status` 按 §4 验证引用，合格时先续租再构造会话视图，使 `session.expires_at` 反映本次更新。`diagnose` 的未知引用可能返回诊断摘要，续租依据显式引用的原会话归属。两者都仅对定位到调用方当前未过期活动会话的显式引用续租。查询类沿用现有返回形状、引用和错误。

发布过程在最终重验通过后，用同一次提交的时钟计算新常规期限与 `O` 截止。采样、图片编码和候选规划期间不发布 `O` 或为候选提前续租。保留 `start` 初始化/激活/首帧、非 `start` 发布的各自补期窗口，继续用最早材料起点计算观察输入期限。观察内容丢失、容量回收、只读图片风格和 `O` 退役行为沿用现行规则。

`shell` 的时间轴如下。

```text
重验后占位 ── 同一锁内重验原会话与挂保护前的有效租约，然后保护到
             work_deadline = admitted_at + timeout_s + 90 秒（使用有效值）
             常规截止保持原值；生效截止取 max(常规截止, 临时保护)
越过派发边界 ── 仍只使用工作位保护；常规截止可被 keepalive 或其他合格调用更新
首次结案 ────── 锁内撤临时保护；仅在原会话有效且越过派发标记时补足常规截止
             撤权优先；已达工作截止按 work_deadline 结算，否则用结案取锁时刻
```

`shell.timeout_s` 以秒指定命令执行预算，取值 1–900、缺省 60。旧字段 `timeout` 按未知字段拒绝，和 `timeout_s` 同传也拒绝。既有 `+90 秒` 工作位余量、HTTP 写期限 `+110 秒`、默认 Go/MCP 客户端预算 `+150 秒` 和独立执行屏障均基于有效的命令预算。

占位前用新时刻检查 Agent、原会话代次、撤权与临时保护生效前的有效截止。占位和安装保护在同一状态锁内完成。未越过派发标记的拒绝或失败释放保护，工作本身不续租。越过标记后首次结案可补期，包含后续证实未启动或物理终止仍为 `unknown` 的路径。所有结案入口共用时间选择规则，迟到回执和时钟谁先取得状态锁都按同一个工作截止结算。该规则只修正租约结算，回执的执行和终止事实仍按既有路径处理。撤权、后续确认、孤儿收尾和重放都不能二次续租。合格的查询可独立对同一活动会话续租，且不改 `work_deadline`；`keepalive` 显式重设常规截止时，临时保护有效期仍独立取最大值。

`wait_for.timeout_s` 继续以准入时点起算，沿用既有等待、终帧采集预留、工作位期限与 `timeout` 结果枚举。

1. 控制 App 复用 `ControlApplication` 的主界面可见性事实和最新有效的服务空闲视图，使用 `SystemClock.elapsedRealtime()` 控制每个 `service_instance_id` 内的尝试间隔。首次握手或服务换实例后，先得到该实例的有效空闲视图，再在下一合格心跳送样。主线程构造候选时记录当前本地停止/可见性代次，现有发送线程在读取系统偏移并编码前通过线程安全快照复验。主界面关闭或换代、服务已知忙、视图未知或过旧、本地停止或轮换时照常发送原同步但省略 `utc_offset_minutes`。失败或样本被竞态丢弃时在同实例内仍遵守 5 分钟尝试间隔。
2. Go 服务在现有鉴权及共同版本保护下处理样本。偏移以整分钟表示，范围为 `-1080..1080`。存在位区分省略、显式 `0`（UTC）和 `null`。错误类型或显式 `null` 按严格接入拒绝整个同步请求（`422 invalid_request`）；合法整数若越界或因忙、停止、节拍不合格而被忽略，继续处理该拍的 STOP、消息确认和命令回执。状态锁内，在可能改变会话状态前记录原先闲忙，并在接纳前复验当前仍空闲、无停止且为已握手的同一控制 App。以持锁时刻的单调时间限制同一服务实例内两次接纳至少相隔 5 分钟，不依赖 App 进程是否重建。偏移只存服务内存；未校准或服务重启后回退到 UTC，直到接受新样本。过期会话收尾、独立 STOP、常驻心跳与设备工作不依赖样本。
3. 公开结果以缓存偏移建立固定时区，用 RFC 3339 表示原有绝对时刻，例如 `2026-12-08T15:30:00+08:00`，保留各字段已有精度。覆盖 `session`、`observation`、图片元数据、`inspection`、`app` 及 `diagnosis` 时间线。一次新投影使用同一偏移，冻结结果按既有回放边界保存；重新构造的实时视图使用当前缓存值。MCP 中原本紧凑的字段继续用 `HH:MM:SS`，保留结构化时间的本地钟面值；`inspection` 头部、诊断时间线等原有完整时间继续保留日期和偏移。控制 App 私有的控制投影、消息存储、恢复账本及日志保持既有时区约定。偏移只改变展示，系统绝对时间、时长运算和单调时钟继续作为到期依据。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| 引擎入口、控制同步与公开投影 | 在原权威锁内集中租约计算，补齐准入和发布；`watch` 走共用图片准入。缓存空闲时接受的偏移，统一公开时间格式 |
| `android-control` 的可见性、同步调度及请求编码 | 按现有生命周期和闲忙快照做 5 分钟采样；可选偏移随原有请求传送 |
| `internal/protocol/{requests,surface,encode,responses}.go`、`internal/mcp/{schema,server,result_text}.go`、`internal/httpapi/server.go`、`internal/client/client.go` 及相关测试 | 同步 `duration_minutes` 默认及边界；严格解码、编码、声明和透传两个 `timeout_s`；保留公开时间戳的偏移 |
| `scripts/mcp-probe`、`eval/mobile_use_eval` | 更新 `wait_for` 调用、探针的结果等价判断和评测用例 |
| `docs/`、`README.md`、`skills/mobile-use/SKILL.md` | 更新超时字段、手机时区、闲置期限、只读续租、人工等待、shell 特例、客户端发现及共同契约版本 |
| `release/versions.json` 及生成产物 | 基线目标 `0.58.0`、`contract_version=46`、Android `versionCode=60`；若基线版本前进则从当时的唯一版本源递增 |

### 6.2 配置与取值

默认策略用显式带单位的名称 `defaultStartLeaseMinutes`（30）、`defaultActivityLeaseMinutes`（20）、`defaultObservationLifetimeMinutes`（15）。在 `DefaultConfig` 中用 `time.Minute` 转换，内部 `time.Duration` 字段用 `StartLeaseDuration`、`ActivityLeaseDuration`、`ObservationLifetime`。协议使用 `DefaultKeepaliveDurationMinutes`、`MinKeepaliveDurationMinutes`、`MaxKeepaliveDurationMinutes` 作为同一套默认及边界，MCP schema 采用这些值。Go `ShellRequest` 使用 `TimeoutSeconds`、`HasTimeoutSeconds` 和 `EffectiveTimeoutSeconds`，`WaitForRequest` 的必填项使用 `TimeoutSeconds`。内部采集和工作预算维持现行单位。5 分钟校准间隔为内置策略。手机服务配置仍直接采用引擎策略。

### 6.3 日志与可观测性

沿用 `session.expires_at`、`observation.actionable_until`、既有结束原因与结构化输出；控制同步按既有机制反映有效截止。查询续租只更新租期，不生成新的普通工作记录、设备读写、落盘或日志事件。校准也不新增日志或设备调用。

### 6.4 与既有不变式的关系

| 不变式 | 处理 |
| --- | --- |
| 会话权威、STOP 和迟到提交 | 仅引擎写入原活动会话，撤权优先，结束的会话不能复活 |
| `O` 单向消费和条件化发布 | 认领和发布沿用原守卫，查询只改变会话租约，`O` 截止在首次发布确定 |
| 短锁与唯一普通工作位 | 租期更新是有界内存操作。查询续租不增加工作占位，不在锁内等待或处理树 |
| shell 事实分层与收尾 | 租约补期不改变执行结果、工作/执行屏障到期、孤儿处理或最长 5 秒逻辑交接 |
| 系统时间与任务授权 | 偏移只用于公开序列化，改时区不能延长、缩短、续活或撤销会话。STOP 不读取偏移，也不等待常规同步 |

### 6.5 契约与文档影响

更新 `docs/interface.md`、`docs/architecture.md`、`docs/client.md`、`docs/mcp.md`、`docs/integration.md`、`docs/runbook.md`、`docs/control-protocol.md` 及受共同版本影响的页面。同步 HTTP、MCP schema、工具描述、服务说明和配套 Skill 的字段名、默认与范围。将 `shell`、`wait_for` 的请求示例和预算公式更新为 `timeout_s`，包括运维手册的 `shell_pending` 条目。客户端文档列明 Go 请求成员迁移、shell 省略编码以及显式 `Config.Timeout` 和更短的传输期限优先级。现有错误码、公开响应成员及工具数量保留。更新只读工具描述以说明带引用的查询会续租，继续用既有设备输入权限、工具注解和 MCP 取消策略。迁移时原 `timeout` 键统一改为 `timeout_s`，1–4 分钟的 `keepalive` 调整为至少 5 分钟。

## 7. 预期效果与能力边界

### 7.1 能治什么

从 `start` 或一次普通设备活动后短时离开，12 分钟后返回时，仍能用本次发布且尚未消费的 `O` 进入动作重验。持续通过显式 `O/P` 查询调用方当前未过期的活动会话，也能延长会话租约。

调用方可直接从 `timeout_s` 判断秒数。成功接受偏移后，可以用 HTTP 和 MCP 输出的本地时间与手机时钟核对。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 15 分钟后，或已经被替换、认领的 `O` 不能用于新动作 | 输入授权仍按采集时间和单向消费判断；会话存活时可再 `observe` |
| 窗口内设备目标已变化 | 动作仍须通过既有现场重验 |
| 完全空闲超过当前租约、发生 STOP 或丢屏 | 既有撤权路径仍在；续租只能发生在活跃会话 |
| 改时区后，在活动会话、设备忙或 App 主界面关闭时仍显示旧偏移 | 固定偏移要等下一次既空闲又满足可见性和间隔的控制同步才更新 |

### 7.3 成本

活动会话可能更久占据唯一会话位置并保留虚拟屏及任务资源。持续使用显式 `O/P` 查询调用方当前未过期的活动会话可延长占用。新增续租本身只需有界的锁内判定和内存时间更新。空闲校准每次增加一次 Java 系统偏移读取、一个整数成员和一次内存替换，复用现有同步节拍；公开结果按缓存偏移格式化。

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| 启动、普通自动续租与显式续租 | 30/20/30 分钟；短自动窗口保留更长期限；省略、5、120 接受，1、4、121、`null`、非整数拒绝，重复 `P` 不改期限 |
| 续租入口矩阵 | 对每个新增入口构造接近到期的常规租期，验证补至 20 分钟；移除对应入口续租则断言必失败。反例覆盖无引用查询/`Discover`、`find`、`notify`、旧会话引用、拒绝、过期和重放。让带引用查询等锁跨过租约截止，验证取得锁后按新时刻拒绝续租 |
| 观察有效期及发布顺序 | 图树取较早起点，精确到 15 分钟。用控制门在 `observe` 准入续租后、发布前调用 `keepalive(5)`，让发布前后期限可区分，断言新 `O` 使用发布补期后的上限、旧 `O` 截止不变。推进受控时间验证过期、STOP/撤权及既有重验 |
| `shell` | 初次解析与占位之间到期或换会话时拒绝挂保护；有效入位只加临时保护；越过派发标记前失败无补期，越过后证实未启动仍按结案规则处理。在普通租约已过的情况下令回执跨过工作截止，覆盖回执先于时钟与反序两种情况，均断言仅按 `work_deadline` 补至 20 分钟。覆盖正常结案、超时未知、保持更长租约、查询与显式 `keepalive` 的独立作用，以及 STOP、换会话、再次确认和重放 |
| HTTP/MCP 对等 | 用本次契约版本向 `/api/shell`、`/api/wait_for` 发原始 JSON，并向 Streamable HTTP MCP 发原始 `tools/call`。分别覆盖新字段省略（shell 默认、wait_for 拒绝）、边界、`stable=true` 最小值、`null`、非整数、整数形小数、重复键、大小写变体、旧名单传与同传。无效请求在 HTTP 断言 `invalid_request` 且不登记 `P`，在 MCP 断言返回错误且未转发到设备服务。校验 Go/Python 编码、MCP 转发和预算计算，以及各自的显式短预算和原 `timeout` 结果枚举 |
| 校准节拍与资格 | JVM 使用可控单调读数，断言首次空闲拍、5 分钟边界、无提前读取、后台跳过、发送前主界面关闭或本地停止、失败无紧密重试，以及 App 存活但 Go 换实例后的 UTC 回退与首个合格样本。Go 验证起会话或占位与样本争锁、忙至提交时仍拒绝、忙已结束时可接纳、STOP、App 实例更换、重复样本。对 `null` 和错型断言整拍严格拒绝，对合法整数越界或不合格样本断言其余控制事实仍处理。另覆盖 `0` 与省略、正负及非整小时偏移 |
| 公开时间戳 | 同一可重新读取的历史时刻经 `+05:30` 和能跨日期的负偏移投影。分别断言 HTTP 和 MCP 结构化值的绝对时刻、输出偏移，MCP 紧凑文本的本地钟面值，inspection 头部和诊断时间线的完整 RFC 3339，以及探针对两种文本形状的比较。覆盖截图、`structured`/`text`/`both`、冻结回放、客户端解析和偏移校准前后的绝对截止与工作预算 |

先用两个受控时序用例在基线上证明 shell 的原会话准入和迟到结算问题，再修正路径。代码与正式文档收敛后，由主代理各运行一次 `scripts/test-nonengine.ps1` 和 `scripts/test-engine.ps1`，并运行受影响的 `android-control/test.ps1 -SkipWeb` 及评测客户端离线测试。默认时长通过受控时间或截止差值断言。

### 8.2 实机/系统级

由主代理用同一干净实现提交构建手机 APK 和 Windows `build/mcp-probe.exe`。主机构建替换磁盘探针，核验双清单后结束旧活动会话并覆盖安装手机单 APK（含手机 HTTP MCP，保留 App 私有数据）。打开控制 App 并核验基础版本后，用两条 `adb forward` 分别转发手机 HTTP 服务和 HTTP MCP，运行独立 `http-remote` 探针确认实际服务版本、工具目录指纹和会话闭环。

覆盖变更的最小实机闭环比较新 `start` 的 `session.expires_at` 与 `observation.actionable_until`。用显式 5 分钟降低常规期限，先确认无引用 `status({})` 不续租，再以已取得的 `O/P` 调新增续租入口，验证补至约 20 分钟。截止证据从被测调用本身、无引用状态查询或现有控制同步取得，避免另一个带引用的查询掩盖结果。选稳定测试界面，超过原 60 秒后以同一个 `O` 进入合法动作重验。另起测试会话，用 `keepalive(5)` 后计时，将常规剩余时间等到短 `shell` 的工作保护窗口以内，通过 HTTP MCP 显式传 `timeout_s` 启动可控命令，分别检查在位和结案期限。HTTP/MCP 验证两个工具的新参数及拒绝旧参数，完成后结束会话。

打开控制 App 主界面并在空闲时取得第一次校准，比较手机系统时区与 HTTP/MCP 返回的偏移及文本时间。用暂时改变设备时区的测试序列覆盖活跃时跨过校准节拍仍保持缓存值、主界面关闭时仍保持缓存值，以及回到主界面并空闲后下个符合 5 分钟间隔的同步更新。先记下原设备时区和自动时区设置，结束测试后恢复并核验回到原偏移。依赖 Agent 的配置与重连由用户处理。[发布与回退](../../../docs/release.md) · [运行手册](../../../docs/runbook.md#6-windows-独立探针)

### 8.3 记录

写入 `maintenance/verification/time-contract.md`，记录实现提交、构建和测试命令、设备与环境、实际结果。分别记录 Windows 探针磁盘替换、独立进程及手机 MCP 验证和依赖方切换状态。无法执行项写明证据缺口与原因。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户指定取值 | 启动 30 分钟、自动补足 20 分钟、显式续租省略 30 分钟与 5–120 整数范围、观察 15 分钟 |
| 会话工具范围 | 只有显式带 `O/P` 的会话查询可续租；`app(find)` 和 `notify` 不续租，`start`、`keepalive`、`end` 和 `shell` 按各自语义处理 |
| 请求时间字段 | `shell` 与 `wait_for` 都用 `timeout_s`，严格拒绝旧名，取值与现有执行语义保持一致 |
| 时区校准 | 运行期间静默暂停；仅主界面打开且设备服务空闲时，随既有同步每 5 分钟校准一次。用固定偏移换算公开时间戳，偏移仅存在内存缓存 |
| 工程选择 | 观察发布时间上限取同次发布续租后的期限；首次空闲可见时尽快校准，后续使用单调间隔，未取到有效偏移前使用 UTC；正式文档与 MCP 目录随共同版本更新 |

### 9.2 未决

用户在独立复审收敛后确认统一后的提案，确认后进入实现。若基线发生变化，由主代理在实现开始前重核契约版本与代码定位。

## 10. 实施顺序

1. 独立只读审阅并收敛提案后呈用户确认。用户确认后，固定基线与测试用例，沿引擎入口实现时间策略和验权。
2. 完成协议、Android 校准源、MCP、客户端及评测跟进、常量生成和相关正式文档。代码和文档收敛后主代理执行 §8.1 中的测试，并按工程约束进行独立只读正式文档审计。处理发现后将提案草案随实现提交纳入版本控制，提案头保持“提案，未实现”。
3. 按 §8.2 从同一干净实现提交构建手机 APK 和 Windows 探针，主机构建替换磁盘探针。双清单核验通过并结束旧会话后覆盖安装手机 APK，检查启动状态，再建立双端口转发，完成独立手机 HTTP MCP 与最小实机闭环。分开记录磁盘替换、独立进程验证与依赖 Agent 的切换。
4. 补验证记录和 §11，移入 `implemented/` 并重写相对链接，单独提交归档。

## 11. 实现结果

实现提交：`2f0a80ea712ab97f96d6158887eac696347ddfbe`。实现与验证记录：[time-contract.md](../../verification/time-contract.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 启动 30 分钟、普通活动 20 分钟、`O` 15 分钟 | [engine.go:211](../../../internal/engine/engine.go#L211)（默认策略）、[start.go:99](../../../internal/engine/start.go#L99)、[start.go:289](../../../internal/engine/start.go#L289)、[capture.go:548](../../../internal/engine/capture.go#L548)（发布补期与 `actionable_until`） |
| 只读与设备活动的自动续租 | [engine.go:1161](../../../internal/engine/engine.go#L1161)（`renewAdmittedActivityLocked`）、[engine.go:1178](../../../internal/engine/engine.go#L1178)（`renewCurrentSessionLocked`）、[status.go:114](../../../internal/engine/status.go#L114)、[diagnose.go:54](../../../internal/engine/diagnose.go#L54)、[inspect.go:90](../../../internal/engine/inspect.go#L90)、[app_query.go:215](../../../internal/engine/app_query.go#L215)、`snap`/`watch` 共用图片准入 |
| `keepalive` 默认 30、5–120 整数 | [requests.go](../../../internal/protocol/requests.go)（默认与边界）、[keepalive.go](../../../internal/engine/keepalive.go)、[surface.go](../../../internal/protocol/surface.go) |
| `shell` 工作保护与结案一次性补期 | [operations.go:356](../../../internal/engine/operations.go#L356)（`timeout_s + 90s`）、[shell.go:240](../../../internal/engine/shell.go#L240)（`settleShellWorkLocked`） |
| `shell`/`wait_for` 的 `timeout_s` 与旧键拒绝 | [requests.go:433](../../../internal/protocol/requests.go#L433)、[surface.go](../../../internal/protocol/surface.go)、[encode.go](../../../internal/protocol/encode.go)、[schema.go:531](../../../internal/mcp/schema.go#L531)、[server.go](../../../internal/mcp/server.go)、[client.go](../../../internal/client/client.go)、[mcp-probe](../../../scripts/mcp-probe)、[mcp_client.py](../../../eval/mobile_use_eval/mcp_client.py) |
| 控制同步可选偏移与 5 分钟空闲校准 | [UtcOffsetCalibration.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/UtcOffsetCalibration.java)、[ControlService.java:105](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L105)、[requests.go:1059](../../../internal/protocol/requests.go#L1059)、[control.go:1036](../../../internal/engine/control.go#L1036) |
| 公开时间戳偏移与 MCP 本地钟面 | [engine.go:1341](../../../internal/engine/engine.go#L1341)（`publicTimeFormatter`）、[result_text.go:319](../../../internal/mcp/result_text.go#L319) |
| 版本源、生成文件、正式文档与 Skill | [release/versions.json](../../../release/versions.json)、`internal/protocol/version_generated.go`、`android-control` 生成文件、`docs/`、`README.md`、`skills/mobile-use/SKILL.md` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 发布构建 shell | 使用 PowerShell 7.6.6。Windows PowerShell 5.1 的 .NET Framework 将 native 库写成 Deflate，被既有 `Stored` 门禁拒绝；`0.57.0` 亦以 pwsh 构建，未改打包实现。 |
| Android 编译门禁 | `android-control/test.ps1` 不编译 `ControlService`；首轮构建发现一处字段前向引用，已在实现提交内修正。扩展 JVM 编译范围不在本提案范围内。 |
| 未执行项 | 无。时间契约、发布构建、覆盖安装、独立探针、最小实机闭环与时区校准均已执行。 |

## 附：本提案不改变的事项

- `O` 单向消费、现场目标重验和历史树容量。
- 采集新鲜度、设备调用时限、受管 shell 命令预算及执行屏障、STOP 和逻辑交接上限。
- `notify` 的保存与投递边界、私有账本和诊断日志的时间格式、`wait_for` 与 `shell` 的超时结果枚举和既有结果形状。
