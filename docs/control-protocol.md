# 控制端协议

本页定义手机内控制 App（`com.mobileuse.vnext`）与设备服务之间的最小配对协议，涵盖显示生命周期、控制状态同步、消息中心投递、独立 STOP 以及最低控制视图文案映射。

> Agent 工具接口见 **[接口契约](interface.md)**。本协议与普通业务契约共用同一个 `contract_version`（当前为 `"81"`），但独立 STOP 端点不校验普通契约版本。MCP 的 `result v4`、`tree v8` 与 `inspect v5` 只面向 Agent，不进入控制同步。

```mermaid
sequenceDiagram
    participant App as 控制 App (UI / 前台服务)
    participant Svc as device-service
    loop 自适应心跳同步 (250ms / 1000ms)
        App->>Svc: POST /v1/control/sync (mode, display, command_results, message_acks)
        Svc-->>App: control 视图 + preview_hud (≤8 条) + ≤1 条显示命令 + ≤8 条未确认消息
    end
    Note over App,Svc: 用户触发停止（不等待心跳、设备工作或落盘）
    App->>Svc: POST /v1/control/stop (独立线程，不校 contract_version)
    Svc-->>App: {accepted:true, state:"revoked|recorded|duplicate"}
```

---

## 1. 传输与身份

- **端点与传输**：全部请求均为 `POST` JSON，仅监听本机回环 `127.0.0.1`；控制 App 从私有 `files/self-deploy/connection.json` 读取 `base_url` 与令牌。
- **双身份隔离**：`control_token` 仅允许访问 `/v1/control/*`，`agent_token` 仅允许访问 `/api/*`，越权访问返回 `401 unauthorized`。
- **契约匹配**：`/v1/control/sync` 必须精确匹配 `contract_version="81"`（否则返回 `409 contract_mismatch` 并带 `recovery(action=user, message="Ask the user to update the client and service to matching contract versions.")`，同步成功不附带 `recovery`）。`/v1/control/stop` **不校验普通契约**。控制 App 不解析工具结果，只按 `contract_version` 重建。

---

## 2. 心跳/控制同步

> 同步通常每秒一拍；当预览可见、虚拟屏会话处于 `active`、屏幕交互亮屏、控制视图新鲜且无本地 `stop_pending` 时，自适应切换为 `250ms` 节拍（任一条件不满足则回落 `1000ms`）；在条件由假转真时立即重排下一次 `tick`，常驻通知仅在摘要文案变化时刷新以避免系统通知限流。此外，虚拟屏 `prepare_display` 的回复 flush 之后、显示命令完成回执、显示丢失上报时，App 会在主线程立即触发一次同步；虚拟屏 `input`/`gesture` 经 `AppShizukuBridge` 派发前后也会发起非阻塞即时唤醒，采用 `80ms` 尾沿合并节流与 `+40ms` 后置补拍（`max(now + 40ms, lastWake + 80ms)`），避免漏掉短操作收尾。设备服务在创建确认后以 `40ms`/`80ms`/`150ms` 渐进探测显示出现。上述只改变请求节奏，`/v1/control/sync` 的 JSON 字段、结构与非 200 状态语义均不变。

`POST /v1/control/sync`

```json
{
  "contract_version": "81",
  "app_instance_id": "0b0b8c0e-5f3d-4c1a-9b2e-7d6f1a2b3c4d",
  "app_version": "0.112.0",
  "selected_mode": "virtual",
  "mode_generation": "8f0b2e2e-1a2b-4c3d-8e9f-0a1b2c3d4e5f",
  "input_generation": "6f2c1a53-2fb0-4d4d-9c43-1c1d0a2a3b4c",
  "mode_ready": true,
  "stop_ready": true,
  "notifications_enabled": true,
  "background_running": true,
  "power_interactive": true,
  "keyguard_locked": false,
  "primary_display": {"display_id":0,"width":1080,"height":2400,"density_dpi":420,"rotation":0,"generation":"8f0b2e2e-1a2b-4c3d-8e9f-0a1b2c3d4e5f","ime_hide":false},
  "display": null,
  "command_results": [],
  "display_lost": {"create_command_id":"3b1...","display_id":12,"generation":"3b1..."},
  "message_acks": ["M12"],
  "utc_offset_minutes": 480
}
```

### 请求字段约束

| 字段 | 必填 | 含义与校验规则 |
| --- | --- | --- |
| `contract_version` | 是 | 共同普通契约，必须等于 `"81"` |
| `app_instance_id` | 是 | 本次 App 进程实例 UUID，重建即变化 |
| `app_version` | 否（App 应发） | 仅发行标识，不参与能力协商 |
| `selected_mode` | 是 | `virtual` 或 `primary`（App 重建默认 `virtual`） |
| `mode_generation` | 是 | 用户选择代次 UUID，模式切换即变化 |
| `input_generation` | 是（App 必发） | App 本地输入授权代次 UUID，App 在生命周期开始、用户 STOP、模式切换或服务实例更换时更新并在每拍同步报告。服务按 App 实例保存，坐标手势接纳时冻结该值；非 UUID 或显式 `null`/空串返回 `422 invalid_request`，省略时该实例的坐标手势不可用（`503 device_unavailable`） |
| `mode_ready` | 否（App 应发） | 所选模式有效且无待同步本地 STOP（不表示虚拟屏已建或权限已就绪） |
| `stop_ready` | 否（App 应发） | 通知 + 前台服务等停止通道均可用 |
| `notifications_enabled` | 否（App 应发） | 系统通知关闭时为 `false` |
| `background_running` | 否（App 应发） | 前台服务仍在运行 |
| `power_interactive` / `keyguard_locked` | 否 | `true`/`false`，未知为 `null` 或省略 |
| `primary_display` | `virtual` 模式应有 | 主屏逻辑尺寸。同步时校验描述形状和 `display_id=0`。`primary` 模式准入要求 `generation` 等于 `mode_generation`。`virtual` 模式缺失此项仍可准入。可选 `ime_hide`（布尔）。 |
| `display` | 有自有虚拟屏时 | 当前 attempt 实际持有的虚拟屏（系统仍报告该显示时才出现，退休 attempt 不回退为此项；`width`/`height` 为按 `rotation` 上报旋转后的逻辑宽高；可选 `ime_hide`） |
| `preview_visible_since_ms` | 预览可见且持有虚拟屏时 | 连续可见期起点，正 int64。要求 `selected_mode=virtual` 和有效的 `display`（正 ID、创建代次 UUID）。省略表示不可见 |
| `preview_frame_ms` | 上报可见且同代已有源帧时 | 最近一次成功消费源帧的时刻，正 int64，可早于本次可见起点。省略表示无帧证据，单独提交此字段拒绝整拍 |
| `command_results` | 否 | 上一拍命令回执 `{command_id, ok, error_code, dispatched?}`（省略/`null` 按 `[]`；`dispatched` 仅 `create_display` 可有，`false` 表确定未跨 CREATE 派发，`true`/省略按不确定） |
| `display_lost` | 否 | 已就绪后显示丢失私有事实 `{create_command_id, display_id, generation}`（不进入 `/api/*`） |
| `stop_pending` | 否 | 未被服务受理的本地停止意图 `{seq, reason}`（`seq` 为正整数；空闲心跳省略） |
| `install` | 否 | [安装预留](#安装预留)请求 `{service_instance_id, seq, action}`。省略保持预留状态，不允许显式 `null` |
| `message_acks` | 否 | App 已保存的消息 ID（至多 32 个；省略/`null` 按 `[]`；未知/已释放 ID 忽略） |
| `utc_offset_minutes` | 否 | 手机当前 UTC 偏移（整分钟，`-1080..1080`）。省略表示本拍不校准；显式 `0` 为 UTC；显式 `null` 或非整数拒绝整拍（`422 invalid_request`）。合法整数越界或不合格时静默忽略，其余控制事实照常处理 |

> 严格 JSON 规则不变。五个“否（App 应发）”字段缺失时字符串按空、布尔按 `false` 处理（可用性通常为 `blocked`，不返回 `422`）。`mode_ready` 只表达当前模式与当前控制能力，不因 retired history 或本地 `cleanupPending()` 变假。`input_generation` 由 App 每拍发送；其在线上被省略时服务按该实例不报告手势输入代次处理，而不是整拍拒绝。

**空闲时区校准**：App 仅在主界面打开、服务已知空闲且既有一拍已取得该 `service_instance_id` 的空闲视图时送样；同一服务实例内两次采样尝试至少相隔 5 分钟（Android 单调时钟），失败或被竞态丢弃同样计时。主线程记录可见性/停止代次，发送线程在读取时区并编码前复检；不合格时仍发送原同步但省略 `utc_offset_minutes`。服务在状态锁内再次确认无启动中/活跃会话、无当前工作位或阻塞准入的受管 shell、当拍无 STOP 与关停，且请求来自已握手的同一 App 实例，并按持锁时刻限制同一服务进程内的接纳间隔。偏移只存服务内存，重启后回退 UTC；它只影响公开时间戳展示，不改变到期、时长或单调时钟判断。

### 同步响应结构

```json
{
  "contract_version": "81",
  "service_instance_id": "d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f",
  "control": {
    "revision": 42,
    "availability": {"state": "ready"},
    "session": {"origin":"P1","agent":"agent-short","mode":"virtual","state":"active","started_at":"…","expires_at":"…"},
    "work": {"operation_id":"P2","kind":"act","phase":"act.dispatch","action":"text","target":"搜索框","text_len":6,"auto_submit":true,"submit_target":"搜索"},
    "last_work": {"operation_id":"P1_2","kind":"act","phase":"finished","action":"tap","target":"首页","target_role":"button","status":"succeeded","finished_at":"2026-12-04T03:10:02Z"},
    "cleanup": null
  },
  "commands": [],
  "messages": [
    {"id":"M12","seq":12,"title":"消息标题","message":"…","created_at":"…"}
  ],
  "preview_hud": []
}
```

停止待同步时的请求片段（`mode_ready=false`）与确认响应片段：

```json
{"mode_ready":false,"stop_pending":{"seq":7,"reason":"user_stop"}}
```
```json
{"stop":{"seq":7,"state":"accepted"}}
```

<details>
<summary>展开查看：响应成员字段边界、display_lost 处置与消息投递规则</summary>

1. **控制摘要字段**：
   - `service_instance_id`：36 字符 UUID（不随 `O`/`P` 短标签变化）。
   - `control.revision`：同实例内单调递增，仅实际控制事实变化才递增。
   - `availability.state`：`ready`/`recovering`/`blocked`（带受控 `reason`）。
   - `session`：`null` 或 `{origin, agent, mode, state, started_at, expires_at/ended_at, reason}`（受管 `shell` 运行期 `expires_at` 取 `max(常规租期, 工作位临时保护截止)`）。
   - `work`：`null` 或受控当前工作投影。固定成员 `operation_id`、`kind`（`start`/`observe`/`snap`/`watch`/`wait_for`/`act`/`app`/`shell`）、`phase` 与可选 `app_kind`（7 种 `app` kind）；可选成员含 `action`（`tap`/`long_press`/`text`/`swipe`/`scroll`/`key`/`double_tap`/`pinch`，独立等待取 `exists`/`absent`/`unique`/`stable`/`elapsed`）、`target`（≤24 rune 非敏感短标签）、`target_role`（12 个 `protocol.Role`）、`direction`（`scroll` 的 `up`/`down`/`left`/`right` 或 `pinch` 的 `expand`/`contract`）、`amount`（`scroll` 的 `step`/`half`/`page`/`full` 或 `pinch` 的 `small`/`normal`）、`key`（键名、`CHAR`/`DIGIT` 或 `<MOD>+...+<KEY>` 受控摘要）、`text_len`、`auto_submit`、`submit_target`（≤16 rune）、`command_len`、`timeout_sec`、`count`（`watch` 为请求帧数）、`with_image`。数值/布尔以 presence 编码，`0`/`false` 合法；投影绝不含节点、输入正文、命令正文、受保护文本或原始坐标。
   - 独立 `wait_for` 用 `action` 表达目标判据，同时要求稳定时仍写目标判据。仅等待稳定写 `stable`，纯定时写 `elapsed`。成功结束时 `detail` 按触发原因分别取 `wait_matched`、`wait_stable`、`wait_elapsed` 或 `wait_timeout`。失败、取消优先。
   - `act.wait_for` 从派发到等待和验证共用原 `operation_id`，保持 `kind=act` 和动作摘要。`target` 仍指动作对象，不传等待目标、正则或状态值。`last_work` 按动作结果结案，滚动优先表达 `effect`。`succeeded` 只说明动作执行完成，不能据此判断等待条件是否满足。
   - `last_work`：`null` 或本会话最近一次已结束普通操作加 `status`（`succeeded`/`partial`/`uncertain`/`cancelled`/`failed`）、`detail`、`exit_code`（仅 `shell_exited`）、`finished_at`。`app(find)` 的数组查询目标摘要仅显示原数组项数（`N 个关键词`）。`app(find)` 仅在 `active` 时写入；`status`/`inspect`/`diagnose`/`keepalive`/`notify` 不写；失败 `start` 抢占、`device_busy` 与 `SessionEnded` 后静态拒绝不覆写。
   - `cleanup`：`null` 或 `{state, execution, tasks, recents, display}`。
   - `commands`：每拍至多 1 条显示命令（每个 ID 仅投递一次）；`messages`：未确认消息数组（每拍至多 8 条 / 32 KiB 标题与正文 UTF-8 字节合计；每项固定 `{id, seq, title, message, created_at}`，`message` 为非空字符串，`title` 为非 `null` 字符串且允许 `""` 以承接服务端从版本 1 迁移的在途旧记录）；`stop`：仅请求含 `stop_pending` 时出现。App 须拒绝不可解析、字段类型非法或版本不匹配的响应，不得擅自用默认 `idle/ready` 补齐。
   - `preview_hud`（响应顶层**必填**受控数组，空时必须编为 `[]`，不得省略或为 `null`，最多 **8** 条）：专用于虚拟屏只读预览画布的操作轨迹投影，**不进入** `ControlView`、`ControlState`、`UiSnapshot`、首页文案、「运行详情」、「复制摘要」剪贴板、`eventlog`、`DiagnosticLog` 与 `recovery-ledger.json`，且**不影响** `control.revision`（主屏共享模式 `mode="primary"` 或非活跃会话恒为 `[]`）。STOP、会话撤权、`display_lost`、新会话启动或虚拟屏逻辑几何变化时服务端临界区内立即清空。元素采用严格白名单键集合，拒绝未知键、显式 `null` 与非整型数值：
     - **必填字段**：`id`（正整数 `>=1`）、`seq`（正整数 `>=1`）、`operation_id`（非空字符串 `1..64`）、`display_generation`（规范小写 36 字符 UUID）、`screen_width`（整数 `1..16384`）、`screen_height`（整数 `1..16384`）、`rotation`（整数 `0..3`）、`kind`（8 值闭集：`tap`/`long_press`/`double_tap`/`swipe`/`scroll`/`pinch`/`text`/`key`）、`stage`（6 值闭集：`aim`/`active`/`succeeded`/`failed`/`uncertain`/`partial`）。
     - **可选字段（仅允许省略）**：`duration_ms`（整数 `50..2000`）、`point`（2 整数数组且在 `[0,w)×[0,h)`）、`from`/`to`（仅 `swipe`/`scroll`/`pinch` 允许，成对出现，各为 2 整数数组且在屏内）、`from2`/`to2`（仅 `pinch` 允许，成对出现且要求 `from`/`to` 同在）、`target_rect`（4 整数数组且 `0<=l<r<=w && 0<=t<b<=h`）、`key`（仅 `kind=="key"` 允许且须符合封闭脱敏文法：无修饰键为 `CHAR`/`DIGIT` 或非字母非数字 `protocol.Keys` 白名单键，有修饰键按严格递增顺序拼接 `CTRL`/`ALT`/`SHIFT`/`META` + `+` + 主键，`HOME`/`APP_SWITCH` 不带修饰键，仅单修饰 `SHIFT` 不得配字母/数字，总长 `1..32`）。
     - **语义互斥**：`kind=="key"` 必带 `key` 且禁带任何空间坐标或 `duration_ms`；`kind!="key"` 禁带 `key` 且至少带 `point`、`target_rect` 或 `from+to` 之一。
2. **`display_lost` 即时撤权**：App 在已就绪尝试检测到显示丢失时上报并保留至对应同步成功。服务短锁按 App 实例、创建命令与代次匹配：命中 `starting` 否决激活，命中 `active` 立即撤销并启动收尾（不等下一次工具调用）；STOP 与丢屏同拍时保留 STOP 终态与原因。
3. **消息投递边界**：服务端有界保存 `notify` 消息（256 条 / 1 MiB，按 `utf8(title)+utf8(message)` 计），未确认项持久化于独立私有文件（写入格式版本 `2`，加载兼容版本 `1` 与 `2`）；App 按 ID 去重写入私有存储（写入格式版本 `2`，加载兼容版本 `1` 与 `2`）后在下次同步确认（确认仅释放服务队列，不代表已显示/已读，且不上报已读）。App 在四个展示面呈现标题与正文：主屏顶部短时弹窗（固定来源栏 + 标题行 ≤2 行 + 摘要行 ≤3 行 + `查看全文 ›`）、Android 系统通知（标题行 + 正文摘要）、消息中心列表与详情页（列表三层卡片；详情有标题时展示顶部标题栏并复制 `title + "\n\n" + message`，无标题时隐藏标题栏并仅复制正文）、首页两行分层入口卡片（有标题时首行标题与右对齐时间、次行摘要；无标题时单行摘要与时间）。无标题（`title == ""`）的历史记录在弹窗、系统通知与列表标题位回落 `"Agent 消息"`。`title` 与 `message` 均不写入任何日志、错误、账本或发布清单。弹窗从已保存的本机消息生成摘要，其偏好、显示与关闭状态不参与同步、授权或 STOP。

</details>

---

### 安装预留

用户选择安装后，控制 App 通过心跳请求引擎暂停新会话与普通工作。版本检查和下载不发起预留。请求与成功响应中的顶层字段示例如下。

```json
{"install":{"service_instance_id":"d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f","seq":1,"action":"prepare"}}
```

```json
{"install":{"seq":1,"state":"held"}}
```

- 请求对象的三个字段均必填。`service_instance_id` 为已握手服务实例的 36 位小写 UUID。`seq` 是当前 App 实例内按安装尝试递增的正整数，范围为 `1..9223372036854775807`，独立于停止序号。`action` 仅限 `prepare` 或 `release`。缺字段、显式 `null`、类型或范围错误、重复键、未知键和大小写变体均拒绝整拍，返回 `422 invalid_request`。
- 仅当请求携带 `install` 时，成功响应才包含同名对象，内含原 `seq` 与 `state`。App 按当前尝试、服务实例、序号和动作核对回执。`prepare` 对应 `held` 或 `refused`，`release` 对应 `released` 或 `refused`。合法请求未获准时仍返回正常同步响应。
- **申请**。引擎在状态锁内核对同一 App 与服务实例、本拍处理前后的空闲状态及会话准入条件。无启动中或活跃会话、当前工作、FIFO 等待、交付预留、阻塞准入的受管 shell、关停或 STOP 冲突时才可取得 `held`。同拍 STOP 优先。安装申请不撤销会话，不取消其他工作。
- **持有与释放**。持有者由 App 实例、服务实例和序号共同确定。持有期间只有匹配的 `release` 能解除预留，其他实例或序号的申请与释放均返回 `refused`，不推进持有者的序号。匹配的重复申请在同一 App 且无同拍 STOP 时仍返回 `held`。无持有者时，当前实例可提前释放对应或更高序号。重复释放当前序号返回 `released`。已记为拒绝或释放的序号不能靠重发申请获准，过期序号返回 `refused`。
- **并发与超时**。若会话或工作先取得位置，安装申请被拒。若预留先取得，服务仍可达时 `status({})` 返回 `can_start=false`、`blocking_code=device_busy`，`start` 和普通工作准入返回 `409 device_busy`。预留不改变 `O/P`、租期或独立 STOP。App 等待申请回执最多 5 秒，超时、取消或失去资格时放弃本次安装，迟到的 `held` 无效。若已开始停止进程，先等该次停止任务结束，再按原序号请求释放，直至收到 `released` 或确认原服务已退出。引擎不凭超时解除预留。

### 预览画布的内容状态

可见的虚拟屏预览在请求顶层报告两个同机开机后单调毫秒值。下列片段假定本拍已带匹配的虚拟屏描述。显式 `null`、小数、溢出或缺少配对字段返回 `422 invalid_request`。未来时刻和失效的显示代次不能触发后台读取。

```json
{"preview_visible_since_ms":807000,"preview_frame_ms":812360}
```

服务仅对当前会话有效、屏幕匹配、预览可见且控制条件有效的同步返回顶层 `preview_content`，其他情况省略。它与 `preview_hud` 分开传输，独立于 `control.revision`，不进入摘要、日志、账本或工具结果。

```json
{"preview_content":{"display_id":7,"display_generation":"84be1e84-eccd-4ee0-8e52-49757cea447b","seq":9,"state":"present","sampled_at_ms":812400,"empty_at_ms":810230}}
```

对象严格限定六个必填成员，不接受未知键或 `null`。整数不得用浮点数表示。

| 字段 | 约束 |
| --- | --- |
| `display_id`、`display_generation` | 正 int32 和显示创建 UUID，须与当前输出匹配 |
| `seq` | 每个显示代次从 1 起的正 int64，每次接纳事实递增。重发保持相同值和内容 |
| `state` | `unknown` 表示证据不足，`empty` 表示确认无应用，`present` 表示有应用 |
| `sampled_at_ms` | 此次证据的采样起点，非负 int64。只有 `unknown` 可以为 0 |
| `empty_at_ms` | 最近一次确认空屏的采样结束时刻，非负 int64，未确认过为 0。`empty` 时不得早于本次采样起点。随后状态变化仍保留该值 |

初始快照为 `unknown`，两时刻均为 0。App 同时核对可见期、显示代次、序号和时间。边界推进时立即遮住旧图，清除上一批轨迹。首次展示、重绑或恢复需要本可见期内、采样未满 2 秒的 `present` 和晚于空屏边界的已呈现源帧。相同序号的重发不能延长有效期。连续实况不按两秒周期反复遮盖，`unknown` 不能证明空屏或揭开遮罩。

## 3. 显示命令

App 不执行任意 shell、intent、键值或坐标；服务端下发的显示命令集合固定为以下三种：

```json
{"id":"...","kind":"create_display","width":1080,"height":2400,"density_dpi":420}
{"id":"...","kind":"close_display","target_app_instance_id":"...","target_display_id":12,"target_generation":"..."}
{"id":"...","kind":"cancel_create","target_app_instance_id":"...","target_create_command_id":"..."}
```

- **`create_display`**：`id` 即该 attempt 的 `display generation`。Shizuku 先经私有 `prepare_display` 为该 attempt 独立绑定显示 UserService 并校验执行 UID 一致后才投递 `create_display`。Root/Shell 均优先设置 IME 隐藏策略。CREATE/VERIFY 采用带 token 的异步请求/回调；`retiring` 非空不阻塞新 `create_display`，同 ID 不得重复创建。回执 `dispatched=false` 时启动映射 `not_executed`，`true`/省略映射 `uncertain`。
- **`close_display`**：仅释放精确匹配 `target_app_instance_id` + `target_display_id` + `target_generation` 的自有显示（不关闭主屏任务）。显示确认需在同一传输代次取得两次明确缺席并具备 CREATE 终结证据，不受任务/recents 枚举能力阻塞。
- **`cancel_create`**：仅按 `target_app_instance_id` + `target_create_command_id` 封闭本地创建与发布（不证明已跨派发边界的 CREATE 被撤回）。回执只证明 App 本地处理结果，物理是否释放仍由服务多源核验判定。

---

## 4. 独立 STOP

`POST /v1/control/stop`

```json
{"contract_version":"81","app_instance_id":"0b0b8c0e-5f3d-4c1a-9b2e-7d6f1a2b3c4d","stop_seq":7,"reason":"user_stop"}
```

响应（最小载体，不含普通服务状态、消息或设备命令）：

```json
{"contract_version":"81","service_instance_id":"d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f","accepted":true,"stop_seq":7,"state":"revoked"}
```

- **本地优先、不等待**：App 先在本地提升停止代次、拒绝旧命令/回调恢复授权，再于独立线程发出请求（有待确认停止意图、`stop_seq` 为正整数、前台服务有效且无同意图在途发送时触发）；不等待心跳、设备工作、日志/账本或资源清理。
- **服务端动作与响应**：服务收到后立即撤权、封闭派发、取消原工作并启动独立收尾。`accepted` 恒为 `true`（仅代表停止边界已绑定，不表示物理释放完成）；`state` 为 `revoked`（撤销活动会话）、`recorded`（无活动会话记录边界）或 `duplicate`（重复/过期 `seq`）。
- **版本解耦**：本端点不校验普通 `contract_version`，即使服务与 App 契约版本不一致仍可送达停止指令。

---

## 5. 最低控制视图文案映射

控制 App 仅从 `control` 与本机事实构建界面，不显示 Agent step，也不自行推断任务完成。主标题、首卡副文案、紧凑焦点行与悬浮面板副文案共用同一受控映射（优先级：**本地停止待同步 > 失鲜 > 可用性 > 会话/工作 > 待命**）。

> **隐私与噪音过滤**：`ControlView`（`availability`/`session`/`work`/`last_work`/`cleanup`）、`ControlState`、`UiSnapshot`、Web 首卡、紧凑焦点条、悬浮面板、「运行详情」、「复制摘要」剪贴板、`eventlog`、`DiagnosticLog` 与 `recovery-ledger.json` 均绝不含输入正文、命令正文、受保护控件文本或原始坐标（主视野亦不出现机械前缀、`来源 P` 或原始 UTC 截止串）。仅 `/v1/control/sync` 响应顶层独立的 `preview_hud` 数组承载虚拟屏只读预览画布专用的有界几何与脱敏键名，不参与上述任何文案、快照、日志或账本路径。

| 状态 | 主标题 | 首卡副文案 | 紧凑焦点行 |
| --- | --- | --- | --- |
| 后台未启动 | 后台服务未启动 | 点击底部「启动后台服务」后即可连接使用 | 无 |
| 后台未启动但有停止待同步 | 正在停止 Agent 操作 | `序号 <seq> · <停止错误>` 或 `序号 <seq> · 后台未运行，重启后台后将继续同步停止` | 无 |
| 停止待同步 | 正在停止 Agent 操作 | `序号 <seq> · <停止错误>` 或 `序号 <seq> · 正在通知服务停止并释放控制` | 无 |
| 失鲜 | 服务连接中断 | 正在等待本机服务恢复同步，状态暂不可确认 | 无 |
| 核验中 | 正在恢复服务状态 | 正在核验当前屏幕与控制能力 | 无 |
| 阻塞 | 暂时无法控制设备 | `原因：<受控中文原因>`；无法给出受控原因时提示查看上方提示 | 无 |
| 待命 | `<虚拟屏|主屏共享> · 待命` | 虚拟屏隐藏；主屏共享为 `共享当前主屏，Agent 启动后将直接操作` | 无 |
| 准备 | 正在准备虚拟屏 / 正在准备主屏控制 | 正在创建独立虚拟屏并读取初始界面 / 正在连接主屏并读取初始界面 | 无 |
| 执行中 | 具体用户动作（如 `正在点击「搜索」`、`正在连续观察画面`、`正在双击屏幕`、`正在双指缩放（张开 · 小幅）`） | 操作补充（如 `输入 6 字 · 并提交`、`Shell 权限 · 42 字符 · 运行中`、`采样 6 帧`） | 上一步：<动作> · <结果> |
| 活动空闲 | 提示 Agent 正在等待操作 | 无最近操作时 `会话已就绪，等待 Agent 发起操作` | 刚刚：<动作> · <结果> |
| 已结束 | Agent 会话已结束 | 受控中文结束原因 | 最后操作：<动作> · <结果> |

<details>
<summary>展开查看：动作文案清洗、phase 映射与「运行详情」摘要规则</summary>

1. **受控动作文案构造**：点击/长按展示 `正在点击「<target>」`、角色中文名或 `屏幕位置`；`act(text)` 只展示 `text_len` 与提交方式；`act(scroll)` 展示方向与幅度（如 `正在向下翻页`）；`act(swipe)` 展示方向；`act(double_tap)` 展示 `双击屏幕`（坐标手势没有公开目标标签）；`act(pinch)` 展示 `双指缩放` 与受控方向和幅度摘要（`张开`/`收拢`、`小幅`/`常规`，如 `双指缩放（张开 · 小幅）`）；`act(key)` 只接受受控摘要：单功能键原样传递键名（如 `DPAD_LEFT`），组合键按 `CTRL+ALT+SHIFT+META` 规范顺序拼接（如 `CTRL+C`、`SHIFT+ENTER`），单按及仅 `SHIFT` 的字母/数字键传递 `CHAR`/`DIGIT`（分别显示 `按字符键`/`按数字键`），绝不传递明文字符；`watch` 展示 `正在连续观察画面` 并以 `count` 渲染 `采样 N 帧`；`app` 展示应用短名/包名/查询词/读取窗口列表；`wait_for` 只按动作枚举展示等待类型，附超时秒数和附图标志，不传目标正文、状态值或模式；`shell` 只展示 `shell`/`root` 权限、命令 rune 数与相态。`target` 与 `submit_target` 在服务端受保护节点短路、`RoleInput.Value` 规整去重、空白折叠与 24/16 rune 截断，App 按同一上限清洗后渲染。
2. **结果与详情映射**：`last_work.status` 映射为 `已完成`/`部分完成`/`结果待确认`/`已取消`/`未完成`；`detail` 映射为滚动结论（与 `scroll` 的 `effect` 同源）、等待结论、受管 shell 结束方式或受控中文错误码（未知错误码收敛为 `操作失败`）。
3. **相态映射**。`work.phase` 识别裸短码（`admitted`、`read`、`dispatch`、`capture`、`observe`、`running`、`finished`）与带工具前缀的受控步骤。`last_work.phase` 仅用于抽屉。首卡的只读进度轨依次显示准入、派发、执行、提交。本地快照的 `phaseStage` 依次取 `admitted`、`dispatch`、`execute`、`commit`，不进入同步响应。未知阶段显示“未知”，`phaseStage=unknown` 时四段全灭。相态映射不回显未知原文，不参与授权、停止或完成判定。
   - `act.revalidate` 显示“正在确认目标”，`act.capture` 显示“正在等待操作后界面稳定”。`watch.capture`、`watch.image`、`watch.commit` 分别对应“连续采集中”“拼图编码”“提交画面”。`shell` 展示受控运行阶段。
   - `act.wait.poll` 对应“等待条件”，首卡副行显示“正在等待操作后的界面”。`act.wait.capture` 及 `act.wait.tree`、`act.wait.image`、`act.wait.project`、`act.wait.baseline` 对应“验证采集”，副行显示“正在读取操作后的界面”。这些阶段均属 `execute`。`act.wait.commit` 对应“提交观察”，进度轨进入 `commit`。文字输入优先显示字数与提交方式，滚动标题保留方向和幅度。
4. **运行详情与复制摘要**：「运行详情」保留 `operation_id`、相态、来源、`expires_at`、连接说明与最近操作技术字段；「复制摘要」仅含受控枚举、标签、数值与受控 ID，不含 `target`、`submit_target`、查询词、输入/命令/消息正文或凭据。

</details>

---

## 6. 失鲜与服务/App 重建

- **6 秒失鲜保护**：App 通常每秒同步一次（另有即时唤醒，见 §2 开头的节拍说明），连续 6 秒无成功响应判为失鲜，界面进入未知状态，绝不用缓存中的 `active` 假装正在运行。
- **服务重启 / 实例变更**：App 使旧命令与旧回执失效并等待新恢复结果（不得将 `revision` 归零当成旧响应）；服务重启撤销旧输入授权但不作废 App 的 `stop_pending`（同一 App 实例同一 `seq` 被服务受理才清除）。
- **App 重建**：默认恢复 `virtual` 模式，主屏共享不持久化，需用户重新确认。
- **服务重启旧记录与丢屏**：旧 session 转退休记录，已发过预算的 `pending` 补偿转 `unconfirmed`（不作为新 create 门禁）；`display_lost` 命中即刻否决或撤权当前尝试（不等待下一次工具调用）；未确认消息按原 ID 续投，App 消息列表与已读属 App 私有数据，跨重建保留。
