# 控制端协议

本页定义手机内控制 App 与设备服务之间的最小配对协议：模式、显示资源、命令回执、最低控制
视图、消息中心投递与独立 STOP。Agent 工具接口见 [接口契约](interface.md)。本协议与普通业务
契约共用一个 `contract_version`；STOP 载体独立于普通契约。MCP 的 `result v4`（`text`/`both`）、
`tree v5` 与 `inspect v3` 只描述 Agent 结果文本，不进入控制同步，也不改变 App 的工具结果处理边界。

## 1. 传输与身份

- 全部请求为 `POST`，JSON，`Authorization: Bearer <control_token>`。
- 服务只监听 `127.0.0.1`。App 从私有 `files/self-deploy/connection.json` 读取 `base_url` 与 token。
- 控制身份与 Agent 身份分离：`control_token` 只能访问 `/v1/control/*`；`agent_token`
  只能访问 `/api/*`。两者互不代替。
- 普通同步必须精确匹配 `contract_version`。不匹配返回 `409 contract_mismatch`，不解析
  普通命令、不建立准备事实。最小 STOP 不要求普通契约匹配。
- 普通同步的契约不匹配错误体带 `recovery`（`entry=update`、`reference=none`）；同步成功响应
  不是工具结果，不增加 `recovery` 成员。控制 App 不解析工具结果，只按 `contract_version`
  重建。

## 2. 心跳/控制同步

`POST /v1/control/sync`

```json
{
  "contract_version": "40",
  "app_instance_id": "0b0b8c0e-5f3d-4c1a-9b2e-7d6f1a2b3c4d",
  "app_version": "0.51.0",
  "selected_mode": "virtual",
  "mode_generation": "8f0b2e2e-1a2b-4c3d-8e9f-0a1b2c3d4e5f",
  "mode_ready": true,
  "stop_ready": true,
  "notifications_enabled": true,
  "background_running": true,
  "power_interactive": true,
  "keyguard_locked": false,
  "primary_display": {"display_id":0,"width":1080,"height":2400,"density_dpi":420,"rotation":0,"generation":"8f0b2e2e-1a2b-4c3d-8e9f-0a1b2c3d4e5f","ime_hide":false},
  "display": null,
  "command_results": [{"command_id":"3b1...","ok":true,"error_code":null,"dispatched":false}],
  "display_lost": {"create_command_id":"3b1...","display_id":12,"generation":"3b1..."},
  "message_acks": ["M12"]
}
```

字段约束：

| 字段 | 必填 | 含义 |
| --- | --- | --- |
| contract_version | 是 | 共同普通契约；必须等于 `"40"` |
| app_instance_id | 是 | 本次 App 进程实例，UUID；重建即变化 |
| app_version | 否（App 应发送） | 仅发行标识，不参与能力协商 |
| selected_mode | 是 | `virtual` 或 `primary`；App 重建默认 virtual |
| mode_generation | 是 | 用户选择代次，UUID；模式切换即变化 |
| mode_ready | 否（App 应发送） | 所选模式有效且没有待同步的本地 STOP；不表示虚拟显示已创建或权限已就绪 |
| stop_ready | 否（App 应发送） | 通知 + 前台服务等停止通道均可用 |
| notifications_enabled | 否（App 应发送） | 系统通知关闭时为 false |
| background_running | 否（App 应发送） | 前台服务仍在运行 |
| power_interactive / keyguard_locked | 否 | `true`/`false`；未知为 `null` 或省略 |
| primary_display | virtual 模式应有 | 主屏实际逻辑尺寸；出现时校验形状（无效返回 `422 invalid_request`）；`display_id` 必须为 0；virtual 模式缺失不单独阻断准入；可选 `ime_hide`（布尔） |
| display | 有自有虚拟屏时 | 本次 App 实际持有的虚拟屏；可选 `ime_hide`（布尔） |
| command_results | 否 | 对上一拍命令的回执，元素 `{command_id, ok, error_code, dispatched?}`；省略/null 按 `[]` 处理 |
| command_results[].dispatched | 否 | 仅 `create_display` 回执可有：App 能否证明未跨过 CREATE 派发边界；`false` 表示确定未派发，`true` 或省略按不确定处理 |
| display_lost | 否 | 已就绪后该次尝试显示丢失的私有事实，`{create_command_id, display_id, generation}`；App 保留至对应同步成功 |
| stop_pending | 否 | 未被服务受理的本地停止意图，形状为 `{seq, reason}`，序号为正整数；空闲心跳省略 |
| message_acks | 否 | App 已保存的消息 ID，至多 32 个；省略/null 按 `[]` 处理；未知或已释放的 ID 忽略 |

`AppSyncRequest` 没有字段 presence。上表五个“否（App 应发送）”字段缺失时，字符串按空值、
布尔按 `false` 处理；可用性通常因此为 `blocked`，但不会仅因缺字段返回 `422`。服务对必填
存在性显式校验的是 `contract_version`、`app_instance_id`、`selected_mode` 和
`mode_generation`。

`primary_display.generation` 必须等于本次同步中的 `mode_generation`。App 不得把缓存描述当作
物理存在；`display` 只表示当前 attempt，且只在系统仍报告该显示时出现。退休 attempt 不回退为
`display`；`display=null` 也不表示设备上已没有旧残留。`mode_ready` 只表达当前模式与当前控制
能力，不因 retired history 或本地 `cleanupPending()` 变假。

`display_lost` 是仅经 App→Go 私有控制同步传递的丢屏事实，不属于 `/api/*` 公开字段：App 在
该次尝试已就绪后检测到其显示丢失（DisplayManager 移除、助手 Binder 死亡等）时上报，复用既有
`app_instance_id`，`create_command_id`、`display_id`、`generation` 标识该次尝试的身份。App
保留该事实并在对应同步成功后停止上报。服务在短锁内按 App 实例、创建命令与代次匹配：命中
`starting` 会话时否决激活并终结启动，命中 `active` 会话时立即撤销并启动收尾，均不等下一次
工具调用；旧代次、旧 App 实例或不匹配的事件只记诊断。同一拍既有 STOP 又有丢屏时，保留 STOP
的终态与原因，丢屏只作为资源结算证据。`/v1/control/sync` 的严格 JSON 规则不变。

响应：

```json
{
  "contract_version": "40",
  "service_instance_id": "d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f",
  "control": {
    "revision": 42,
    "availability": {"state": "ready"},
    "session": {"origin":"P1","agent":"agent-short","mode":"virtual","state":"active",
      "started_at":"…","expires_at":"…"},
    "work": {"operation_id":"P2","kind":"act","phase":"act.dispatch","action":"text",
      "target":"搜索框","text_len":6,"auto_submit":true,"submit_target":"搜索"},
    "last_work": {"operation_id":"P1_2","kind":"act","phase":"finished","action":"tap",
      "target":"首页","target_role":"button","status":"succeeded",
      "finished_at":"2026-12-04T03:10:02Z"},
    "cleanup": null
  },
  "commands": [],
  "messages": [
    {"id":"M12","seq":12,"text":"…","created_at":"…"}
  ]
}
```

停止待同步的同步请求片段（此时 `mode_ready=false`）：

```json
{"mode_ready":false,"stop_pending":{"seq":7,"reason":"user_stop"}}
```

该次同步响应的停止确认片段：

```json
{"stop":{"seq":7,"state":"accepted"}}
```

- `service_instance_id` 是服务实例的 36 字符 UUID，App 按 UUID 严格解析；它不随 Agent 可见的
  `O`/`P` 短标签变化。
- `control.revision` 在同一 `service_instance_id` 下单调递增；只有实际控制事实变化才递增。
- `availability.state` 为 `ready` / `recovering` / `blocked`，`reason` 为受控短码。
- `session` 为 `null` 或 {origin, agent, mode, state, started_at, expires_at/ended_at, reason}。
  活动会话的 `expires_at` 是当前有效期限：受管 `shell` 运行期间取
  `max(常规租期, 工作位临时保护截止)`，结案后回落到常规租期。
- `work` 为 `null` 或当前普通工作的受控投影。固定成员为
  `operation_id`、`kind`、`phase` 与可选的 `app_kind`；`kind` 为
  `start`/`observe`/`snap`/`wait_for`/`act`/`app`/`shell`，`kind=app` 时 `app_kind` 为七种 kind
  之一（`find`/`list`/`open`/`claim`/`handoff`/`close`/`kill`）。可选语义成员：
  `action`（`act` 的 `tap`/`long_press`/`text`/`swipe`/`scroll`/`key`；`wait_for` 的
  `query`/`absent_query`/`both`/`stable`/`timeout`；`observe` 的 `capture`/`wait`；`shell` 的
  `shell`/`root`；`start` 的 `virtual`/`primary`）、`target`（≤24 rune 的非敏感短标签）、
  `target_role`（12 个 `protocol.Role` 之一）、`direction`（`up`/`down`/`left`/`right`）、
  `amount`（`step`/`half`/`page`/`full`，仅 `act(scroll)`）、`key`、`text_len`（输入 rune 数，
  显式 `0` 合法）、`auto_submit`（显式 `false` 合法）、`submit_target`（≤16 rune 的提交按钮
  短标签）、`command_len`（命令 rune 数，显式 `0` 合法）、`timeout_sec`、`count`（`app(close)`
  同包窗口数）与 `with_image`（仅 `observe`/`wait_for` 显式请求截图时为 `true`）。数值/布尔
  成员以 presence 编码，省略表示无该事实，`0`/`false` 是真实值。投影不得携带节点、输入正文、
  命令正文、受保护控件文本或原始坐标。
- `last_work` 为 `null` 或当前会话最近一次已结束普通操作的同一组字段加
  `status`/`detail`/`exit_code`/`finished_at`。`status` 为 `succeeded`/`partial`/`uncertain`/
  `cancelled`/`failed`；`detail` 为受控短码（界面效果、等待结果、受管 shell 结束方式或
  `protocol.Error.Code`）；`exit_code` 仅出现在 `shell_exited` 且显式 `0` 合法；`finished_at`
  为服务时钟。只有 `start`/`observe`/`snap`/`wait_for`/`act`/`app`/`shell` 的终结写入；
  `app(find)` 仅在当前会话 `active` 时写入（缓存命中同），`starting`/`ended` 不写；
  `status`/`inspect`/`diagnose`/`keepalive`/`notify` 不写。新会话从 `null` 起算；会话清理完成、
  `session=null` 时 `last_work` 同为 `null`。失败 `start` 抢占、`device_busy` 拒绝和
  `SessionEnded` 后到达的静态拒绝不覆写已有记录。
- `cleanup` 为 `null` 或 {state, execution, tasks, recents, display}；只表达最低摘要。
- `commands` 只包含显示生命周期命令，每拍至多一条；每个命令 ID 只投递一次；原预算内的后续清理尝试使用新 ID。
- `messages` 只包含尚未确认的 Agent 消息，按创建顺序，每拍至多 8 条且正文合计至多 32 KiB；
  必须始终是数组。未确认消息在后续同步中重发；App 收到 `message_acks` 后释放对应项。
- `stop` 只在本次请求携带了 `stop_pending` 时出现，确认服务已绑定该停止边界。

App 必须拒绝无法解析、未知 kind、缺字段或 `contract_version` 不匹配的响应；不得用默认
`idle/ready` 补齐。

### 消息投递

- 服务端有界保存 `notify` 消息（256 条 / 1 MiB 正文），未确认项跨服务重启保留在独立私有
  文件；消息正文不进入日志、错误、恢复账本或发布清单。
- App 按消息 ID 去重，写入自己的私有有界存储后在下一次同步确认；确认只表示“已保存到本机”，
  不表示已显示或已读。App 不向服务或 Agent 回报已读。
- 消息正文只用于消息中心与系统通知；控制视图、通知停止入口与日志不携带正文。

## 3. 显示命令

```json
{"id":"...","kind":"create_display","width":1080,"height":2400,"density_dpi":420}
{"id":"...","kind":"close_display","target_app_instance_id":"...","target_display_id":12,
 "target_generation":"..."}
{"id":"...","kind":"cancel_create","target_app_instance_id":"...",
 "target_create_command_id":"..."}
```

- `create_display` 的 `id` 同时是该 attempt 的 display generation；Java attempt、engine
  session、账本与关闭目标使用同一个值。Shizuku 先经私有 `prepare_display` 为该 attempt
  独立绑定显示 UserService，核验执行 UID 与当前代次一致后才投递 `create_display`。
  CREATE/VERIFY 使用带 token 的异步请求/回调，App 主线程只校验
  当前或退休 attempt，不因 Binder 永久不返回而把新 attempt 排在同一阻塞队列后面。
- App 收到 `create_display` 后由该 attempt 的显示 UserService 创建虚拟屏。Root 和 Shell
  均优先设置 IME 隐藏策略，明确拒绝时采用系统默认、读回不完整时记为未知。
  创建结果在下一次同步中报告为当前 `display`。retiring 非空不拒绝新 create；同一 create
  command 不得重复创建。
- 创建回执按派发三态判定启动结果：`command_results` 的可选 `dispatched=false` 表示 App 能
  证明未跨过 CREATE 派发边界，服务映射启动结果为 `not_executed`；`dispatched=true` 或省略按
  `uncertain` 处理并保留原会话收尾。派发前的失败（如准备失败）报 `not_executed`。
- `close_display` 只释放属于 `target_app_instance_id` + `target_display_id` +
  `target_generation` 的精确资源，可命中当前或退休 attempt；不关闭用户主屏 task。
- `cancel_create` 只按 `target_app_instance_id` + `target_create_command_id` 封闭该次创建
  尝试的本地派发与后续发布；成功只表示 App 本地处理结果，不证明已经跨派发边界的 CREATE
  被撤回。其它命令不得携带 `target_create_command_id`。
- 回执 `{command_id, ok, error_code, dispatched?}` 只确认 App 本地处理结果，不证明物理资源已释放；
  服务仍核验 `dumpsys display`/SurfaceFlinger 与 App 在同步中报告的 `display` 事实。
- 显示与任务/recents 分开结算：显示需在同一传输代次下取得两次明确缺席，并具备原 CREATE 已终结
  的证据（匹配的创建回执、匹配的 `display_lost` 事实或原会话已知正显示 ID）；缺少枚举/回收能力时
  任务与 recents 如实为 `unconfirmed`，不阻塞显示结算。
- App 不执行任意 shell、intent、键值或坐标；命令集合固定为上述三种。

## 4. 独立 STOP

`POST /v1/control/stop`

```json
{"contract_version":"40","app_instance_id":"0b0b8c0e-5f3d-4c1a-9b2e-7d6f1a2b3c4d","stop_seq":7,"reason":"user_stop"}
```

响应（最小，不含普通服务状态、消息或设备命令）：

```json
{"contract_version":"40","service_instance_id":"d0e1f2a3-b4c5-4d6e-8f90-1a2b3c4d5e6f","accepted":true,"stop_seq":7,"state":"revoked"}
```

- App 先在本地提高停止代次、拒绝旧命令/回调恢复权限，再在独立线程发起本请求；不等待
  普通心跳、设备工作、日志/账本或资源清理。
- `stop_seq` 为正整数，是 App 进程内的单调序号；重建后保留原意图。App 有待确认的停止意图、
  序号为正、前台服务有效且同一意图没有在途发送时，才发出独立 STOP。重复发送同一意图只取得同一确认。
- 服务收到后立即撤权、封闭之后的派发、取消原工作并触发独立收尾。`accepted` 只表示停止
  边界已绑定，不代表物理资源已释放。
- 服务按 `app_instance_id` 记录最高 `stop_seq` 与最低确认；旧代次不会作用于新会话。
- 该端点不使用普通 `contract_version` 校验；服务与 App 契约版本不一致时，本地停止仍可送达。

## 5. 最低控制视图文案映射

App 只能从 `control` 与本机事实构造界面，不显示 Agent step，也不自行推断任务完成。
主标题、首卡副文案、紧凑焦点行与悬浮面板副文案由同一套受控映射生成，优先级为
本地停止待同步、失鲜、可用性、会话/工作、待命。Web 首卡、紧凑焦点条与悬浮面板主视野
不出现 `控制同步已确认`、`来源 P`、原始 UTC 截止串、`agent · app ·` 机械前缀或引擎管线词；
WebView 不可用时的原生回退层与「运行详情」仍显示连接诊断（含同步握手回执）。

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
| 执行中 | 具体用户动作（如 `正在点击「搜索」`） | 操作补充（如 `输入 6 字 · 并提交`、`Shell 权限 · 42 字符 · 运行中`） | 上一步：<动作> · <结果> |
| 活动空闲 | Agent 运行中 · 等待下一步 | 无最近操作时 `会话已就绪，等待 Agent 发起操作` | 刚刚：<动作> · <结果> |
| 已结束 | Agent 会话已结束 | 受控中文结束原因 | 最后操作：<动作> · <结果> |

具体操作文案由 `action`/`target`/`target_role` 等受控字段构造：点击/长按显示
`正在点击「<target>」`、角色中文名或 `屏幕位置`；`act(text)` 只显示 `text_len` 与提交方式，
绝不显示输入正文；`act(scroll)` 显示方向与幅度（如 `正在向下翻页`）；`act(swipe)` 显示滑动
方向；`act(key)` 显示键名；`app` 的 `open`/`claim`/`handoff`/`close`/`kill` 显示应用短名或
包名，`find` 显示查询词（若有），`list` 显示读取窗口列表；`wait_for` 显示等待条件；`shell`
显示 `shell`/`root` 权限、命令 rune 数与受控相态，绝不显示命令正文。`target` 与
`submit_target` 在服务端受保护节点短路、`RoleInput.Value` 规整去重、空白折叠与 24/16 rune
截断；App 再按同一上限清洗后才渲染。原始像素坐标永远不进入控制视图。

最近操作的 `status` 映射为 `已完成`/`部分完成`/`结果待确认`/`已取消`/`未完成`；`detail` 映射为
`页面已滚动`/`未见页面滚动`/`页面已变化`/`未见变化`/`变化未确认`（滚动类）、`已匹配`/
`界面已稳定`/`等待超时`（等待类）、`正常结束`/`退出码 <N>`/`已退出`/`执行超时`/`已取消`/
`未启动`/`状态未知`（受管 shell）或受控错误码对应文案（如 `设备忙，未执行`、`会话已结束`、
`已被停止`、`权限受限`、`未找到目标应用`）；未知错误码收敛为 `操作失败`，不回显原始码。
滚动类 `detail` 与服务覆盖的 `scroll` 效果结论（`observed`/`not_observed`/`unknown`）同源。

`work.phase` 同时用于首卡副文案与「运行详情」抽屉：非 `text` 的 `act` 在 `act.revalidate`
显示“正在确认目标”、在 `act.capture` 显示“正在等待操作后界面稳定”，`shell.preparing`/
`dispatch`/`running`/`terminating` 显示“准备中/已派发/运行中/结束中”；`act(text)` 优先显示
输入参数摘要（字符数与提交方式），不再追加相态词。其余非 text 的 act 相态不增加首卡副文案。
`last_work.phase` 只用于抽屉。两者都不进入主标题。相态有裸短码（`admitted`、`read`、
`dispatch`、`capture`、`observe`、`running`、`finished`）与 `<tool>.<step>`（如
`act.revalidate`、`act.dispatch`、`act.capture`、`act.tree`、`act.project`、`act.image`、
`act.baseline`、`act.commit`、`app.open.capture`、`wait_for.poll`、`shell.preparing`、
`shell.dispatch`、`shell.running`、`shell.terminating`）。已知步骤映射为受控中文；未列出的
前缀或步骤一律显示“未知”，不回显服务原文。阶段文案不参与授权、准入或停止判定。

「运行详情」抽屉保留 `operation_id`、相态、来源、`expires_at`、连接说明与最近操作技术字段；
「复制摘要」只包含受控枚举、标签、数值与受控 ID，不包含 `target`、`submit_target`、等待查询
词、输入正文、命令正文、消息正文或凭据。

## 6. 失鲜与服务/App 重建

- App 每秒同步一次；连续 6 秒没有成功响应即判失鲜，界面进入未知，不保留缓存中的
  active 运行状态。
- 服务实例变化时，App 先使旧命令与旧回执失效，保持不可准入，等待新的恢复结果；
  不得把 `revision` 归零当作旧响应。
- App 重建默认 virtual；主屏授权不持久化，必须重新由用户确认。
- 服务重启撤销旧输入授权，不重放旧命令；App 的待同步停止意图在服务实例变化后仍保留。
  只有同一 App 实例、同一 `seq` 且被服务受理的原意图得到确认时才清除 pending；服务实例
  变化本身不作废该 pending 意图。
- 服务重启后的旧 session 转退休记录；版本 3/4/5 中已发出预算且仍为 `pending` 的旧补偿先持久化为 `unconfirmed`。
  retired/旧 cleanup 不作为 App 的模式准备或新 create 门禁，当前 descriptor 与当前能力就绪
  后可建立新 attempt。
- 会话因 `display_lost` 终结：`starting` 尚未激活的尝试被否决并终结启动，`active` 会话立即撤销
  并启动独立收尾，不等待下一次工具调用；旧代次、旧 App 实例或不匹配的丢屏事件只记诊断、不改变
  当前会话。丢屏与 STOP 同拍时保留 STOP 终态。终结后按当前 App/设备/能力与新的 P 重新建立会话。
- 服务重启后未确认的 Agent 消息按原 ID 继续投递；App 的消息与本地已读属于 App 私有数据，
  不因服务实例变化或 App 重建被清空，也不会恢复任何旧命令或主屏授权。
