# 接口契约

本页定义 `/api/<tool>` 与控制端 HTTP 端点的完整请求字段、响应形状、状态码、错误码与数据对象规范。所有定义均以 `internal/protocol`、`internal/httpapi` 与 `internal/engine` 为准；控制 App 侧状态同步细节另见 **[控制端协议](control-protocol.md)**，MCP 文本/结构化投影见 **[MCP 入口](mcp.md)**。

> 本页 JSON 示例仅说明字段形状与层级；示例中的尺寸、坐标、包名、编号与时间均为示意。未列出字段一律不发送、不接受。

### 快速导航

| 类别 | 端点 / 章节 | 说明 |
| --- | --- | --- |
| **全局规则** | [§1 接入约定](#1-接入约定) · [§2 结果分层与错误](#2-结果分层与错误) | 方法、认证、契约头 `81`、严格 JSON、结果对象与 HTTP 错误映射 |
| **会话控制** | [§3 `start`](#3-post-apistart) · [§4 `status`](#4-post-apistatus) · [§12 `keepalive`](#post-apikeepalive) · [§7 `end`](#7-post-apiend) | 会话创建、只读查询、租期显式覆盖与独立撤权收尾 |
| **观察与等待** | [§5 `observe`](#5-post-apiobserve) · [§5.1 `snap`](#51-post-apisnap) · [§5.2 `watch`](#52-post-apiwatch) · [§14 `wait_for`](#14-post-apiwait_for) · [§12 `inspect`](#post-apiinspect) | 观察树与附图、只读单图、连续分镜采样、服务端条件等待与历史补看 |
| **交互与系统** | [§6 `act`](#6-post-apiact) · [§12 `app`](#post-apiapp) · [§12 `shell`](#post-apishell) | 界面操作（8 种动作）、应用生命周期（7 种 kind）与受管命令 |
| **消息与诊断** | [§12 `notify`](#post-apinotify) · [§12 `diagnose`](#post-apidiagnose) | 消息投递入队与当前窗口白名单诊断 |
| **控制与健康** | [§8 `sync`](#8-post-v1controlsync) · [§9 `stop`](#9-post-v1controlstop) · [§10 `health`](#10-get-health) | App 心跳、独立 STOP 与无认证进程探活 |
| **数据模型** | [§11 数据对象](#11-数据对象) · [§13 端点与能力边界](#13-端点与能力边界) | `Screen`、`Observation`、`Quality`、`Effect`、`Node`、`Tree/Delta`、`Image`、`Cleanup` |

---

## 1. 接入约定

| 项 | 契约规则 |
| --- | --- |
| **HTTP 方法** | 全部业务端点只接受 `POST`（除 `GET /health`）；其他方法返回 `405`，错误码 `invalid_request` |
| **身份认证** | `/api/*` 用 `agent_token`；`/v1/control/*` 用 `control_token`；`Authorization: Bearer <token>` |
| **身份隔离** | `agent_token` 不能访问 `/v1/control/*`，`control_token` 不能访问 `/api/*`；越权返回 `401 unauthorized` |
| **共同契约** | `/api/*` 必须带 `X-Mobile-Use-Contract: 81`（精确相等）；缺失或不等返回 `409 contract_mismatch` |
| **预分配 `P`** | `/api/*` 可带 `X-Mobile-Use-Operation: P…`；缺省由服务端分配；`status` 不使用该头 |
| **追踪头** | `/api/*` 可带 `X-Mobile-Use-Request`（匹配 `^[A-Za-z0-9_-]{1,64}$`）用于日志跨进程关联；缺失或非法时静默替换为新生成 ID，绝不拒绝请求 |
| **请求体上限** | 必须为单个 JSON 对象：`start`/`status`/`end`/`wait_for` `16 KiB`；`observe`/`shell`/`sync` `32 KiB`；`snap`/`watch`/`inspect`/`keepalive`/`diagnose`/`app`/`stop` `8 KiB`；`act` `64 KiB`；`notify` `16 KiB` |
| **响应头** | `Content-Type: application/json; charset=utf-8`，`Cache-Control: no-store` |
| **公开时间戳** | RFC 3339 绝对时刻按手机最近一次空闲校准的 UTC 偏移渲染（例如 `2026-12-08T15:30:00+08:00`）；未校准或服务重启后回退 UTC。偏移只影响展示，到期、时长与单调时钟判断不读取它。控制同步投影、消息存储、恢复账本与日志保持 UTC |
| **健康检查** | `GET /health` 无认证，见 [§10](#10-get-health) |

### 严格 JSON 接入（`/api/*` 与 `/v1/control/sync|stop` 一致）

基于 `encoding/json/v2` 与显式存在性检查，以下情况均以 `422 invalid_request` 拒绝：
- 未知成员、重复成员名、大小写变体、尾随第二个 JSON 值、类型混用；
- 必填字段缺失，或未声明 nullable 的字段传入显式 `null`（例如 `status.reference`、`observe` 的 `full`/`image`/`wait_ms`、`snap` 的 `reference`/`node`/`strict`/`region`、`watch` 的 `reference`/`fps`/`frames`、`wait_for` 的 `target`/`state`/`until`/`stable`/`full`/`image`、`act` 的 `image`/`watch`/`wait_for`/`submit`/`modifiers`、`text`/`key` 的值等）；
- 请求体为空、仅含空白或非 JSON 对象。

控制同步的契约号是上述规则的例外。`/v1/control/sync` 请求通过解码后，`contract_version` 缺失、为 `null` 或与服务不匹配时，优先返回 `409 contract_mismatch`。

### 工具参数诊断

14 个 `/api/<tool>` 入口在工具请求体接入时返回 HTTP `422 invalid_request` 的响应遵循以下诊断约定。`error.details.reason` 给出一个受控主因，`error.message` 说明可采取的修正；有明确位置时，`error.details.field` 从工具参数根开始，使用规范字段名、点号与从 0 开始的数组下标，例如 `watch.frames`、`wait_for.target.text`、`query[1]`。已知的限制和允许集合可同时出现在 details 中。

| reason | 修正依据 |
| --- | --- |
| `invalid_json`、`expected_object`、`trailing_value`、`body_too_large` | 发送单个完整 JSON 对象，按提示检查语法、根类型、多余内容或编码后的字节数。 |
| `unknown_field`、`field_case`、`duplicate_field` | 使用已声明的字段和精确大小写，同名键仅保留一次。陌生键定位到最近的已知父对象，根对象省略 field。 |
| `missing_field`、`null_not_allowed`、`wrong_type` | 补必填字段、替换显式 null 或修正 JSON 类型。 |
| `invalid_enum`、`out_of_range`、`invalid_format`、`empty_value`、`invalid_length`、`duplicate_item` | 按当前分支调整枚举、范围与单位、格式、非空要求、长度或重复项。 |
| `field_not_allowed`、`conflicting_fields`、`requires_field_value` | 移除跨分支字段，按意图选定互斥项，或满足字段依赖。对等冲突定位到共同父对象。 |
| `invalid_regex`、`regex_empty_match`、`regex_too_complex` | 修正 RE2 语法、要求至少消费一个字符，或降低编译规模。 |

例如，`act` 传 `watch.frames="6"` 时返回 `wrong_type`、`field="watch.frames"`，提示传 2–12 的整数。独立调用 `watch` 时路径为 `frames`。多错请求先处理体积和阻断解析的字节流问题。对可解析对象，先辨认 `app` 或 `act` 的 `kind`，随后考虑字段名、分支适用性、缺失、null、类型、值域和组合。数组项数不合规时诊断数组本身，项数合规后才逐项比较。相同优先级按规范路径、数组下标选择；仅调整可解析对象的键序且原错误码相同时，主因一致。已有专用错误码沿用各自契约。

参数诊断使用声明字段与受控说明，省略未知键原文、输入值、命令和正则正文。HTTP 方法、鉴权、读取故障、控制端点以及后续引擎错误按各自入口解释。

### 编号与自动观察点

- **不透明编号 `O` / `P`**：引用长度 `1–64`，首字符须为 `O` 或 `P`（客户端预分配 `P` 至少 2 个字符，服务按原值登记）。服务端生成形如 `O<4位>_<seq>` / `P<4位>_<seq>`（4 位无前导零实例标签 + 单调序号；`service_instance_id` 始终为完整 36 字符 UUID）。调用方不得解析编号数值，也不得跨服务实例复用。
- **收敛采样点**：`start` 首观察、未指定 `wait_for` 的 `act` 后观察与 `app` 五个变更 kind 后观察在树收敛（连续两帧内容身份、公开树与前台/显示语境一致）或该阶段预算耗尽时（[虚屏任务切换](#虚屏任务切换)的旧包强冲突除外）发布 `O` 并记录 `observation.quality`（普通 `act(image=true)` 另加一次刷新读，预算见 [架构 §4](architecture.md)）。`scroll`/`swipe` 另有连续三帧位移证据路径，满足唯一视口、同轴刚性平移、近期减速与连续几何余量时可在第 3 帧判稳；证据不足回退严格比较。
- **无收敛采样点**：`observe`（由调用方传 `wait_ms`/`full`）、`snap`（单张只读图，仅严格节点截图额外读取一次树）、`watch`（只读连续采样不取树）、独立 `wait_for` 和 `act.wait_for`（质量来自等待，见 §14）、`shell`（不发布观察）及 `act` 重验失败交付观察点（直接复用最后一次重验读取帧并发布新 `ready O`，质量固定 `unknown`/`0`/`not_sampled`）。

---

## 2. 结果分层与错误

> **会话非内部锁死保证**：除外部不可抗力（`end`、STOP、App 实例变化、设备不可达、服务退出/重启、租约到期）外，任何内部原因都不得撤销会话、不得让会话无法继续使用、不得让服务锁死到只能重启手机。（该保证约束工具级期限与内部未决事实；启动阶段失败、设备/App 不可达、账本不可写与当前能力门禁仍按各自错误码拒绝。）

工具响应为 `Result` 对象，成员仅在本次存在对应事实时输出，固定序列化顺序为：

```text
operation_id, operation_state, outcome, phase, effect, text_input, auto_recovery, warnings, target_reference,
request_closed, blocking_operation_id, can_start, blocking_code, start_operation_id,
observation_state, input_state, message_id, saved, image, session, observation, inspection,
app, shell, wait, watch, act_watch, notification, diagnosis, cleanup, error, recovery
```

**分层互不替代**：`outcome`（动作执行）、`effect`（受控滚动位移）、`text_input`（`text` 的写入与提交阶段）、`auto_recovery`（零派发重验自愈）、`wait`（独立等待或动作后等待的结局）、`watch`（独立连续采样摘要）、`act_watch`（`act` 内动作后连拍的状态/摘要/错误）、`image`（`snap`/`watch`/`act(watch)` 顶层图）、`observation.status`/`quality`/`tree_change`/`visual_change`（观察事实）、`session.state`（会话）、`cleanup.*`（物理收尾）。

```json
{"operation_id":"P2","outcome":"not_executed",
 "error":{"code":"session_ended","message":"原会话已结束"},
 "recovery":{"action":"check","call":{"tool":"status","arguments":{}}}}
```

### `error` 与 `details` 白名单

- `code` 稳定，`message` 为受控中文短句（调用方仅依赖 `code` 与 `details` 枚举；阅读 `message` 可取得当前失败的处置指引）。
  - 低频拒绝与阶段错误的 `message` 使用静态白名单模板，不插值用户输入、树正文、包名或凭据，且不改变对应 `code`、`details` 键、`HTTPStatus` 或 `outcome`：覆盖 `end_refused_borrowed`、`close_refused_borrowed` 与已知播放态 `kill_refused_playback`（明确仅在用户明确授权时才传对应 `allow_*` 参数；`kill_refused_playback` 未知播放态分支不含该提示）、`device_busy` 的 `queue_full` 与 `queue_timeout`（区分未入队与 45 秒排队超时）、`text_target_uncertain` 与 `action_result_uncertain` 的 `focus_unconfirmed` 两种错误码、`text_result_uncertain` 的 `write_rejected`（`stage=write`）、`text_submit_not_executed` 的 `stage=submit` 提交未确认或活会话工作预算冻结入口（保留原 `details.stage`）、`snap` 严格截图的 `target_changed`/`foreground_changed`（不含 `foreground_unknown`）、`stale_screen` 的屏幕代次或身份/几何变化前缀（动作侧含 `，本次未派发`；节点采集超龄分支不含 `请先 observe 刷新页面并重新定位` 后缀）、`act` 重验 `target_changed` 与 `foreground_changed`、阻塞类 `no_safe_point`/`no_safe_trajectory`、`inspection_too_large`（提示改用 `ref` 或更窄 `target`）与 `content_unavailable` 淘汰分支（末尾附 `；重新 observe 只能获取当前新屏，无法复原历史页面`）。HTTP `/api/*`、MCP 文本 `error` 行与 `structured` 错误 `diagnostic v1` 均承载同一 `error.message`。
  - 滚动坐标未命中（`no_scroll_container`）的基础消息为“该坐标不落在可滚动容器内”，非装饰节点无滚动祖先且内层兜底不成立（`not_scrollable`）为“目标节点及其祖先中不存在可滚动容器”。全页候选在遮罩过滤前为空时追加“，当前页面未上报可滚动容器；若确认页面可滑，可改用 swipe”。过滤后有 `executable=true` 候选时追加“；请改用 details.candidates 中的滚动容器”。原有候选全被遮挡或均不可执行时只返回基础消息。装饰摘要直拒与 `target_missing_action` 不追加指引。
- `/api/*` 的 `error.details` 仅允许以下白名单键：`limit`、`budget`、`limit_ms`、`limit_s`、`app_code`、`field`、`task_ids`、`allowed_kinds`、`allowed_scopes`、`blocking_operation_id`、`start_operation_id`、`reason`、`target_actions`、`ancestor_ref`、`ancestor_actions`、`scope`、`scope_ref`、`candidates`、`blocking_refs`、`stage`、`dispatch`、`candidate_count`、`target_center`、`retry_parameter`。
  - `candidates`：至多 4 项对象数组，必有 `{ref, relation, executable}`，可选 `tap_confidence`（仅 `declared` 或 `inferred`；显式 `"native"` 在解码时归一化移除，不含 `role`/`actions`/`bounds`/`label`/`value`/`text`）；
  - `dispatch`：固定含 `{focus, write, submit}` 三键的字符串对象；`target_center` 为 `[x, y]` 非负整数数组；
  - 可选键无事实时省略（不写 `null` 或 `""`），已声明必出动作数组为空时输出 `[]`；`mcp.*` 为 [MCP 适配器](mcp.md) 保留命名空间，服务端 `/api/*` 永不输出。

### `auto_recovery` 成员与规则

仅在 `act`（覆盖 `tap`/`long_press`/`text`/`scroll`，raw `swipe` 与坐标手势 `double_tap`/`pinch` 不发布）经**认领后零派发重验自动恢复并最终进入派发**时携带（首次结果与仍保留的 P 视图、`status(P)` 一致输出，位置固定在 `text_input` 之后、`target_reference` 之前）：

| 成员 | 取值与含义 |
| --- | --- |
| `strategy` | 封闭 4 值：`transient_retry`（第 1 帧瞬态失配经可中断 `150ms` 等待后第 2 帧原绑定通过） / `text_rebind`（`text` ref 在第 1 或第 2 帧按唯一稳定非占位父 `resource-id`、全树唯一非动态描述/占位子文本或 N3 数字骨架重锚） / `container_rebind`（`tap`/`long_press` 的直接目标、`bubble_ancestor` 子节点或 `coextensive_child` 静态 L1/L2 ref 在第 1 或第 2 帧按 4 阶锚点阶梯与 M3 规则重锚） / `scroll_rebind`（`scroll(target.ref)` 静态 L1/L2 在 `target_missing`/`lineage_changed` 下按三阶跨容器选型重锚到同窗前景同轴滚动容器） |
| `original_ref` | 请求的原始 `ref`（`target.ref`）；纯坐标请求省略 |
| `recovered_ref` | `transient_retry` 等于 `original_ref`；`rebind` 为第 1 或第 2 帧公共 `ref`（仅诊断本次恢复，非后续引用；`bubble_ancestor` 为子节点 ref，点击在最近交互祖先执行）；纯坐标请求省略 |
| `attempts` | 整数，`1` 或 `2`：`1` 表示第 1 帧已取得合法替代绑定并直接重锚（省去 `150ms` 瞬态等待与第 2 帧采集），`2` 表示经第 2 帧瞬态复检或重锚恢复 |

<details>
<summary>展开查看：text_rebind / container_rebind / scroll_rebind 锚点统计与 auto_recovery 边界条件</summary>

- **主重验严格性**：`text` 的认领后主重验（ref 与坐标路径）在**新旧节点双侧均为 `Editable`**时忽略可编辑节点自身 `Text`（字段值）以及 `Clickable`/`LongClickable`（聚焦/输入法相关能力位）的翻转；`Description`、`Resource`、`Editable`、`Enabled`、`Password`、`Scrollable`、`Checked`/`Checkable`、祖先链与几何仍严格比对，变化后的 `Text` 不作为身份证据。主重验（Tier 1–5）对普通 `tap`/`long_press` 自身文案（含数字计数）仍严格比对；主重验失配后的零派发 `container_rebind` 可按 N3 数字骨架锚点与 M3 规则跟随数字计数跳变（如 `"Refresh (2)"`→`"Refresh (3)"`），业务词翻转（如 `"确认"`→`"取消"`、`"Refresh"`→`"Cancel"`）仍拒绝。
- **`text_rebind`**：准入即记 `Attempted=true`。支路 A1（稳定非占位父 `resource-id`，排除[资源名](#node)定义的混淆占位 ID）要求原观察该父容器下原本只有请求这一个输入（旧父唯一性按原始 raw `Editable` 与公共正面积 `role=input` 节点并集统计；多栏则父锚不合格，退回 A2），且第 1 或第 2 帧该父下仅有唯一可用输入；支路 A2（全树静态文本）不把可编辑输入框自身 `Text`（已输入值）当静态锚点，仅采信 `Description` 或不可编辑占位子文本，允许 `!isDynamicNumericToken` 的含数字描述/占位标签（先阶 1 精确唯一，0 命中且 `!repeatedExact` 再试阶 3 N3 骨架唯一），密码框禁用 A2，仍保留 `freshTextTargetSafe`、`actRebindGeometry`、L1/L2 签名覆盖守恒、`tier4Proven` 与 `continuedTextSource` 守卫。
- **文本身份统计**：非可编辑节点 `Text` 与 `Description` 均非空且精确相等时去重为 1 条；可编辑节点自身 `Text` 是草稿值，不作身份锚点，也不与 `Description` 去重。目标子树身份计数（排除可编辑 `Text`）须等于全树总计数（含可编辑 `Text`）才视为子树作用域唯一。
- **`container_rebind` 适用面与尝试判据**：`tap`/`long_press` 的静态 L1/L2 直接 `ref` 目标、`bubble_ancestor` 子节点（`reason` 为 `target_missing`/`lineage_changed`/`child_changed`）与 `tap`/`long_press` 的 `coextensive_child`（`reason` 限 `target_missing`/`lineage_changed`）；静态 L3、`bubble_colocated` 与 `text` 委托禁止重锚。容器重锚仅当原目标有非动态身份文本或非空且非占位的 `ResourceID`（且带包名）时记 `Attempted=true`；纯数字/空白且无有效 `ResourceID` 的目标（即使存在合法 T1 父卡片）不记为尝试（`coextensive_child` 不启用 T1 父卡片）。
- **4 阶锚点阶梯**（任一阶由唯一锚点筛出 ≥2 个合格候选立即返回 `target_ambiguous`，不降阶）：
  1. **阶 1 非动态精确文本**：非纯数字 token 的精确串（如 `"高级设置"`、`"Wi-Fi 6"`、`"5G"`、`"赛博朋克2077"`）可作为锚点，要求原目标子树作用域唯一（`subtreeIdentityOccs == totalOccs`）且候选在新帧同口径子树唯一。
  2. **阶 2 双帧唯一 `ResourceID`**（仅 `container_rebind`，仅原目标带非空包名与非占位 `ResourceID` 时启用）：2a 按全原始树所有节点（含不可见）统计有效 `(DisplayID, Package, ResourceID)`，要求双帧均严格出现 1 次，并附加反空白占位守卫（原目标自身非动态文本非空而候选整棵子树无可见非密码可读文本时拒绝）；2b 当该 `ResourceID` 不唯一时，在非 `context` 公开节点（含禁用节点）中统计有效 `(DisplayID, Package, ResourceID, Role, t)`（`t` 为非动态子树精确文本），要求双帧严格唯一。
  3. **阶 3 N3 数字骨架**（仅在阶 1、阶 2 均 0 命中且 `!repeatedExact` 时运行）：`numericSkeleton` 将连续 `unicode.IsDigit` 数字折叠为 `#`；骨架来自非纯数字身份文本（含 `unicode.IsDigit` 字符），要求双帧子树作用域唯一。
  4. **阶 4 T1 父卡片作用域**（仅 `container_rebind` 的直接目标与 `bubble_ancestor` 子节点，不递归用于父卡片自身，不用于 `text_rebind`；仅当前 3 阶均未命中时触发）：沿原父链向上最多 6 层，遇窗口根、可滚动节点或 `≥50%` 屏面积即停；取最近满足可见、同显示、同包、`<50%` 屏且带双帧唯一定位锚点（阶 1 精确文本、阶 2a 唯一非占位 `ResourceID` 或阶 3 N3 骨架）的祖先作为父卡片。卡内模板按钮匹配 `templateControlMatches` 要求同显示/包/`Role`、任一侧有非占位 `ResourceID` 时双侧精确相等、有非动态身份文本时共享精确或 N3 骨架且自身非动态文本不冲突、无非动态身份文本（纯图标或纯数字计数）时双侧同非占位 `ResourceID` 与同 `ClassName` 且候选自身无非动态文本；原卡片严格后代内命中须唯一且为原目标，新帧卡片按极小卡片根归约后须唯一，新帧卡内按钮须满足面积比 `[0.25, 4.0]`、水平重叠与卡内归一化中心横坐标差 `≤0.25` 且严格唯一。
- **`repeatedExact` 防绕过**：任一非动态身份精确文本在原帧或新帧全树重复（如双 `"购买"` 按钮）时，若阶 1 为 0 命中且 `repeatedExact=true`，跳过阶 3（防止附带 `"3赞"` 子标签的骨架绕过重复按钮歧义），仍尝试阶 2 与阶 4；均未唯一命中时收口为 `target_ambiguous`。
- **M3 门禁**：取消 2/3 子树骨架重叠门槛；保留自身非动态文本不冲突（`sharesReadableOrSkeleton`，阻止 `"确认"`→`"取消"` 等业务词翻转误绑）、不可见节点拒绝、非全屏兜底拒绝、面积比 `[0.25, 4.0]`、相对较小跨度水平重叠 `≥50%`、`TapProof`（`tap` 改变即 `capability_changed`）与全树遮挡证明 `tier4Proven`。
- **静态 L2 重锚**：选点规划调用 `bindTouch(freshView, OrigPlan.directRef)`，核对 `revalidateRelaxation(OrigPlan, 4)` 的 `enclosingSigs` 覆盖守恒，并把 `tier4Proven` 叠加到 `scope.accept`；静态 `L3` 仍禁止重锚。
- **`bubble_ancestor`**：用锚点阶梯定位唯一非交互新公共子节点，取最近交互祖先，核验祖先关系、`validTapPublicTarget`、非窗口根、非全屏、几何与 `TapProof`（`tap`）；无合法祖先时返回无目标并保留原错误归因（不改判 `scope_blocked`）；成功时 `recovered_ref` 为子节点 ref，点击在最近交互祖先执行，落点经 `chooseBubbleTapPoint` 与无条件 `tier4Proven` 证明。
- **`coextensive_child`**（仅 `tap`/`long_press`）：候选为合法直接目标，或非 `context`/非 `RoleRoot`/非显式禁用且 `isTouchInteractive` 并存在唯一同界阻塞委托的节点；同界祖孙对归约到最内层后须严格唯一；若唯一候选存在唯一同界委托则下钻至该子节点（父作用域 `bindTouch(OrigPlan.directRef)` + 子作用域 `bindDelegate` + `revalidateRelaxation(OrigPlan, 4)` + `tier4Proven`），否则按拆壳单节点走直接绑定；`TapProof`、`tier4Proven` 与 `scope_blocked` 门禁同直接重锚。
- **`scroll_rebind`**：仅限 `scroll(target.ref)`、`scroll.relaxLevel <= L2` 且 `reason` 为 `target_missing`/`lineage_changed`；`scroll_scope_changed`、`capability_changed`、`trajectory_blocked`、`point_changed`、`target_ambiguous` 与坐标 `scroll({x,y})`、静态 L3 均不进入（完整保留 `sameScrollScope` 副轴防线）。准入后须通过 STOP/显示代次/前台/窗口清单与拓扑校验（原帧已知窗口而新帧未知返回 `503 hierarchy_unavailable`）；无 `WindowID` 且多顶层窗口时不重锚，原滚动容器带 `WindowID` 时强制候选同窗，候选均须 `scrollWindowAssociated`；候选须为启用、可执行 `swipe` 的公开 `role=scroll` 容器，轴兼容（直接 ref 用 `directAxis`，否则 `scrollContainerAxisCompatible`），经前景遮罩过滤（`isScrollCandidateOverlayOccluded`）、`prepareScrollScope(..., delegated=true)` 注入实体遮罩硬掩码与 `admissionMasks`、`enclosingOK` 守恒，并经 `scope.search` 求得合法新鲜轨迹（`travel >= minimum`、终点在屏内、不升至 L3、不复用旧起止点）。同视口 `coextensive` 嵌套滚动壳归约到内层。选型三阶段：Stage 1 双帧唯一非占位 `ResourceID` 或共享非动态精确文本/N3 骨架 → Stage 2 同视口 `overlapRatio >= 0.50` 且面积比 `[0.25, 4.0]` 替换 → Stage 3 归约后前景同轴候选池兜底（不限面积）。Stage 1/2 命中 ≥2 返回 `target_ambiguous`，Stage 3 仅 `len(pool)==1` 时绑定、否则保留原 `target_missing`/`lineage_changed` 归因；成功时写入 `auto_recovery`（`strategy="scroll_rebind"`、`original_ref`、`recovered_ref`、`attempts`）。已知固有权衡：全页只剩唯一另一个同轴容器时 Stage 3 会重锚过去；局部小横滑条滚出屏幕而别处恰剩唯一同轴容器时同理。
- `auto_recovery` 仅标记恢复路径，不改变 `outcome`、`error` 或后观察分层。

</details>

### `warnings` 规划降级与运行期提示

`warnings` 位于 `auto_recovery` 之后；无警告时省略。出现时为 1–6 项数组，元素 `code` 不重复，只允许九个封闭 code：`action_assumed`、`ambiguous_point`、`overlapped_point`、`overlapped_trajectory`、`text_focus_conflict`、`text_readback_mismatch`、`text_readback_unavailable`、`text_enter_newline`、`action_completion_unknown`。受控字段为 `stage`、`reason`、非负整数 `expected_len`/`actual_len`（码点长度）与 `refs`（1–3 个互异且符合 `^n[1-9][0-9]*$` 的请求原观察节点编号），按 code 封闭约束：

| `code` | `stage` | `reason` | `expected_len` / `actual_len` | `refs` |
| --- | --- | --- | --- | --- |
| `action_assumed` | 必须省略 | 必须省略 | 必须省略 | 必填，仅请求 O 的原目标 ref |
| `ambiguous_point` / `overlapped_point` / `overlapped_trajectory` | 必须省略 | 必须省略 | 必须省略 | 可选，1–3 个去重编号 |
| `text_focus_conflict` | 必填 `focus` | 必填 `multiple_focused_editors` | 必须省略 | 可选，1–3 个去重原 `O` 编号 |
| `text_readback_mismatch` | 必填 `verify` | 必填 `cleared_non_empty` / `suspected_decorated_prefix` / `whitespace_normalized` / `length_changed` / `content_changed` | 可选，成对出现或同时省略，均非负 | 必须省略 |
| `text_readback_unavailable` | 必填 `verify` | 必填 `node_stale` / `readback_timeout` / `readback_failed` | 必须省略 | 必须省略 |
| `action_completion_unknown` | 必须省略 | 必须省略 | 必须省略 | 必须省略 |
| `text_enter_newline` | 必填 `submit` | 必填 `newline_inserted` | 必须省略 | 必须省略 |

未知键、重复键、显式 `null`、空字符串、空数组 `refs: []`、越界数量及非法枚举均拒绝。仅已派发的 `executed` / `uncertain` / `partial` 终态输出；running 查询只省略响应字段，不清除内部派发事实，`not_executed` 终态清空。首次响应在终态提交后投影，与重复 P、终态 `status(P)` 一致。规划 warning 与运行期 text warning 合并去重，单次最多 6 条（至多 2 条规划 warning + 3 条运行期 text warning + 1 条 `action_completion_unknown`，第六条仅用于该风险提示），同 code 保留最多 3 个 refs。`text_focus_conflict` 的 refs 只有在冲突编辑框逐个唯一映射回请求 `O` 时输出，无法唯一映射时省略 refs；绝不填入新帧编号。`text_readback_mismatch`/`text_readback_unavailable` 仅在写入获接受（`accepted=true`）而读到不符/不可用读回时输出，`text_enter_newline` 仅在 `submit="enter_key"` 且后观察确认同源非密码输入框新增单个换行符时输出，三者均不包含任何输入或回读正文。

`refs` 属于请求引用的原观察 O，不属于响应的新观察，也不来自重验预览树。无公开 ref 映射时只保留 code。warning 与 outcome 独立，无 warning 不证明目标收到触摸。

### `recovery` 成员与语义

`recovery` 是单个 `Result` 顶层唯一的可选“后续操作建议”投影。无推荐动作时整个 `recovery` 对象省略；省略不能推导为成功、未执行或允许重放。`diagnose` 业务结果始终省略 `recovery`。禁止 `null`、空对象、未知键、重复键、大小写变体与尾随 JSON 值。`recovery` 只改变建议，不修改 HTTP 状态、MCP `isError`、执行证据、`outcome`、`cleanup` 或输入权。顶层 `Result.input_state`（`status(O)` 返回的 `effective`/`expired`/`revoked`/`claimed`/`retired`）独立表达观察输入资格，不属于 `recovery`。

规范成员顺序为 `action`、`call`、`message`（读入不依赖键序）：

| `action` | `call` | `message` | 调用者的第一步 |
| --- | --- | --- | --- |
| `retry` | 禁止 | 禁止 | 原样重试当前工具，需 `P` 时生成新 `P`（协议保留解码校验；服务端生产路径不生成 `retry`） |
| `revise` | 禁止 | 必填 | 重新选择目标、范围或参数 |
| `check` | 可选 | 无 `call` 时必填 | 核验已有材料，或调用 `call` 给出的只读信息工具 |
| `user` | 禁止 | 必填 | 需要人工解决具体阻塞，说明所需操作 |
| `stop` | 禁止 | 可选 | 停止当前设备操作流程（服务端输出省略 `message`），不要求用户恢复授权 |

```json
{"recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":"P123","wait_ms":5000}},"message":"Check the operation before repeating it."}}
```

- **`call` 封闭子集**：恰好包含 `tool` 与 `arguments`（完整对象，规范键序 `kind`、`reference`、`scope`、`wait_ms`，跳过缺席项）。引用必须为具体合法 ID（`P…` 或 `O…`，长度 `2–64`，禁止裸 `P`/`O`、占位符、`null`、额外键或跨工具成员）。只读 `call` 仍可能续租或替换 `O`，服务端不会自动执行。

| `tool` | 允许的 `arguments` | 约束与用途 |
| --- | --- | --- |
| `status` | `{}` / `{"wait_ms":3000}` / `{"reference":"P…"}` / `{"reference":"P…","wait_ms":5000}` | 自身就绪、等暂态阻塞变化、查操作或等运行中/收尾 `pending` 变化（`wait_ms` 仅允许固定值 `3000`/`5000`） |
| `observe` | `{"reference":"P…"}` | 同一活动会话可解析 `P`，强制 `full`（不带 `image`、`wait_ms`） |
| `snap` | `{"reference":"O…|P…"}` | 保留的本会话 `O` 或可解析 `P`，仅全屏（不带 `node`、`strict`、`region`）；图像能力确认不可用时不发出 |
| `app` | `{"kind":"find"}` / `{"kind":"list","reference":"P…","scope":"session"|"primary"}` | `find` 仅用于明确应用发现且不回显 `query`；`list` 不加包名 |

- **`message` 约束**：1–192 字节单行可打印 ASCII（`0x20..0x7e`），禁止首尾空白、换行、插值、用户正文、命令、消息正文、凭据、异常文本或动态 ID。
- **决策优先级**：
  1. 接入层错误先处理：`contract_mismatch` 附 `user`（`"Ask the user to update the client and service to matching contract versions."`）；`delivery_unavailable` 附 `check` 文案（`"Allow the current response to finish before requesting more data."`）；其余接入层错误省略 `recovery`。
  2. `diagnose` 始终省略；`inspect` 的业务错误返回带非 200 HTTP 状态的完整 `Result` 与不含 `call` 的 `recovery`（不消费 `O`，不受无关会话 STOP 影响）。
  3. 对当前操作已证实用户 STOP、主动模式切换撤权或无法安全区分的 `control_revoked` 输出 `stop`（无 `message`）；正常显式 `end` 成功例外（仅 `cleanup.pending` 时附 `check status({"reference":"P…","wait_ms":5000})`，否则省略）。
  4. `status(P)`、重复 `P` 与冻结终态均按当前有界事实动态重算，不复用首响 `call` 或瞬时 `candidates`/`blocking_refs`。
  5. 主事实核验优先于观察缺失，缺树优先于缺图；`snap`/`watch` 遇全屏或无归因源帧失败时省略 `recovery`，不回环到 `observe`/`watch`。`act` 与变更类 `app` 认领前准入失效（`observation_expired`/`observation_retired`/`no_ready_observation`）优先推荐 `observe({"reference":"P…"})`，缺少合法入口时回退 `status({})`（在 `status` 查询自身内改为 `check` 文案，防止 `S -> S` 或 `P(x) -> P(x)` 循环）。

### HTTP 状态映射

| HTTP | 错误码与触发场景 |
| --- | --- |
| **200** | 成功（含 `end`/`status` 同帧 `cleanup=pending`/`unconfirmed`） |
| **401** | `unauthorized` |
| **409** | `contract_mismatch`、`device_busy`、`session_*`、`reference_has_no_session`、`operation_*`、`observation_*`、`node_not_found`、`node_disabled`、`stale_screen`（显示身份/几何与观察、图片或手势计划冲突）、`target_changed`（含坐标手势 `point_changed`/`trajectory_blocked`）、`foreground_changed`、`foreground_unknown`、`control_revoked`、`request_closed`、`control_unavailable`、`stop_unavailable`、`mode_not_selected`、`device_locked`、`device_not_interactive`、`recovering`、`no_ready_observation`、`display_unavailable`（`start` 准入时主屏不可用）、`text_target_uncertain`、`text_result_uncertain`、`text_submit_not_executed`、`control_ui_on_virtual_display`、`app_not_found`、`application_moved`、`task_focus_unavailable`、`task_remove_unconfirmed`、`content_unavailable`、`inspection_too_large`、`root_unavailable`、`window_action_not_supported_on_primary_display`、`task_not_found`、`task_not_tracked`、`task_target_ambiguous`、`task_root_shared`、`task_move_unconfirmed`、`close_refused_borrowed`、`end_refused_borrowed`、`open_refused_primary_foreground`、`kill_refused_*`、`kill_unconfirmed`、`app_capacity_exceeded`、`task_lifecycle_busy` |
| **422** | `invalid_request`、`invalid_coordinates`、`ambiguous_point`、`unsupported_key`、`unsupported_node_action`、`invalid_target`、`no_safe_point`、`no_safe_trajectory`、`text_too_long`、`reference_invalid`；认领前 `text` 静态拒绝 `text_target_uncertain`（首次、`status(P)` 与重复 `P` 一致）；`app` 非法 kind/成员/`target`/显式 `null` |
| **503** | `device_unavailable`（含坐标手势缺少 `input_generation`）、`display_create_failed`、`display_unavailable`（显示探测、绑定或手势显示读数缺失）、`hierarchy_unavailable`（层级或手势窗口证据不可用）、`tree_too_large`、`app_launch_failed`、`app_list_unavailable`、`shell_start_failed`、`delivery_unavailable`、`image_capture_failed`、`image_encode_failed`、`image_too_large`、`image_stale`；以及 `observation.status=failed`，或 `observation.status=partial` 且无新 `O` 的只读图片结果。`act(watch)` 的树失败而分镜成功同样为 `503`，响应仍携带分镜与 `act_watch` |
| **504** | `action_result_uncertain`、`app_launch_unconfirmed`（仅 `app.open`）、`shell_result_unconfirmed` |
| **500** | 接入层自身 `internal_error`（工具结果中的 500 改写为 409） |

> 接入层错误（认证、方法、契约、JSON）直接返回 `{"error":{…}}`，不带 `operation_id`（仅 `contract_mismatch` 附 `recovery={"action":"user",…}`，`delivery_unavailable` 附 `recovery={"action":"check",…}`，其余接入层错误省略 `recovery`）。

---

## 3. `POST /api/start`

请求体必须为空对象 `{}`（任何成员均拒绝）。目标屏幕与模式由控制 App 上报的 `selected_mode`（`virtual`/`primary`）决定。

```json
{
  "operation_id": "P1",
  "outcome": "executed",
  "session": {"origin":"P1","state":"active","mode":"virtual","agent":"local-agent","started_at":"…","expires_at":"…"},
  "observation": {"status":"complete","id":"O1","origin":"P1","revision":1,"captured_at":"…","actionable_until":"…",
    "quality":{"state":"stable","samples":2,"stop_reason":"stable"},
    "screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},
    "foreground":{"state":"present","package":"com.example.probe","task_id":12},
    "tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",
      "root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}}
}
```

- **首帧与租期**：首个观察固定 `full` 并做收敛采样（最多 4 帧）。`start` 初始化、激活与首观察成功发布均按 `max(expires_at, now + 30min)` 更新（首观察失败不额外续租，不回滚期间显式 `keepalive`）。
- **部分/失败分支**：
  - 会话已建但首观察失败：HTTP `503`，`outcome=executed`，`observation.status=failed`、`missing=["tree"]`，`recovery` 推荐 `observe({"reference":"P…"})`（`tree_too_large` 时在图像能力可用前提下改推荐 `snap` 并附检查提示；`control_ui_on_virtual_display` 为 `user`；若首观察失败导致会话结束则返回 `status({})` 或 `user`）。
  - 准入拒绝（仅由当前能力与权威冲突触发，绝不因旧会话未确认清理产生 `cleanup_pending`/`cleanup_unconfirmed` 拒绝）：`409`/`503`，`outcome=not_executed`（`session_exists`、`device_busy`、`control_unavailable`、`stop_unavailable`、`mode_not_selected`、`device_locked`、`device_not_interactive`、`control_revoked`、`display_unavailable`、`device_unavailable`、`ledger_unavailable`）。
  - 虚拟屏创建失败/未确认：`503`（`display_create_failed`/`display_unavailable`），App 证明未跨 CREATE 边界（`dispatched=false` 或准备失败）为 `not_executed`，否则为 `uncertain` 并附 `session(ended)` 与 `cleanup`。
- **Shizuku 双模式**：Root（UID 0）与 Shell（UID 2000）均支持 `primary` 与 `virtual`；通道断开或切换模式时自动结束原会话（`session.reason=device_unavailable`），新代次就绪后用新 `P` 重建。

---

## 4. `POST /api/status`

控制 App 取得[安装预留](control-protocol.md#安装预留)后，在服务退出或预留解除前，`status({})` 返回 `can_start=false`、`blocking_code=device_busy`。`start` 和普通工作准入返回 `409 device_busy`，预留本身没有 `blocking_operation_id`。

请求体为 `{}`、`{"reference":"O1"}`、`{"reference":"P1"}`，或为自身/操作查询附带可选 `wait_ms`（如 `{"wait_ms":3000}`、`{"reference":"P1","wait_ms":5000}`）。`reference` 不可为 `null`/空串/非法编号；不占用工作位、不进入 FIFO 队列、不消耗 `X-Mobile-Use-Operation`；显式 `O`/`P` 定位到本 Agent 当前未过期活动会话时仅在入口按 20min 续租一次，`{}` 不续租；仅查询时将已过期 `ready O` 惰性标记为 `expired`。

- **可选 `wait_ms` 约束**：仅接受 JSON 十进制整数字面量 `0–5000`（省略或 `0` 立即返回；拒绝 `null`、负数、`>5000`、`1.0`、`1e3`、字符串、布尔、前导零、`-0`、重复键、大小写变体与额外成员）。`O` 引用仅允许省略或 `0`，传正数 `wait_ms` 返回 `422 invalid_request`。建议值：自身 `3000`，`P` `5000`。
- **有限等待语义**：单一墙钟截止取 `wait_ms` 与调用上下文较早者，预算耗尽按当前事实正常返回（不制造 timeout 错误）；取消或断连立即退出并返回 `409 request_closed`（不结束被查询 `P`）；经内部变化广播与单调 STOP 序号即时唤醒，STOP 命中时立即返回 `recovery.action="stop"`；等待不占工作位、不反复续租；带正数 `wait_ms` 返回时禁止再推荐带等待的 `status` 调用，即时查询禁止 `S -> S` 或 `P(x) -> P(x)` 循环。

1. **自身准入状态（`{}` / `{"wait_ms":n}`）**：必出 `can_start`（`false` 时必带 `blocking_code`，旧 `cleanup` 与退休容量不阻断准入）。存在本 Agent 活动或最近退休会话时带 `session`、`start_operation_id` 与同归属 `cleanup`。旧退休会话的 STOP 历史不覆盖 `can_start=true`。
   - **等待退出条件**：仅等待可恢复暂态阻塞（`device_busy`、`shell_pending`、`recovering`、`recovery_pending`、`control_sync_pending`、无永久故障的 `device_unavailable`、正在推进的 `ledger_unavailable`）；当 `can_start`、阻塞码、阻塞工作/拥有者、会话代次、App 实例或模式代次变化，或发生 STOP 时立即退出（普通心跳推进不触发退出）。
   - **`recovery`**：可准入或自身会话是唯一阻塞时省略；他人会话为 `check` 文案；用户 STOP 为 `stop`。上述暂态在即时查询返回 `status({"wait_ms":3000})`；正等待返回后若仍处 `device_busy`/`shell_pending`/`recovering`/`recovery_pending`/推进中 `ledger_unavailable` 则改给 `check` 文案；`control_sync_pending` 与无初始化证据的 `device_unavailable` 仅在同一暂态**连续等待至少 `3000ms` 且预算耗尽**时升级为 `user`，否则（含 `wait_ms < 3000` 或提前遇到状态变化）返回 `check` 文案；锁屏、未唤醒、未选模式、STOP 不可用、控制端失联、账本损坏、无推进证据的 `ledger_unavailable` 与明确授权故障直接返回 `user`。
2. **观察状态（`reference=O`）**：返回 `observation_state`（`ready`/`claimed`/`retired`/`expired`）、`target_reference`、独立顶层 `input_state`（`effective`/`expired`/`revoked`/`claimed`/`retired`）与 `session`。未知 `O` 返回 `status({})` 与 `check` 文案；所属会话确认用户 STOP 时无论 `input_state` 均返回 `stop`。非 STOP 场景：`effective` 省略 `recovery`；活动会话下的 `expired`/`retired` 推荐 `observe({"reference":"P…"})`；`claimed` 有可核验且运行中的认领 `P` 时推荐 `status({"reference":"P…","wait_ms":5000})`，否则给消息型 `check`；已结束会话下的 `expired`/`retired` 与 `revoked` 共用结束态规则——存在关联 `cleanup.pending` 时推荐 `status({"reference":"P…","wait_ms":5000})`，`client_end` 省略，其余返回 `status({})`。
3. **操作状态（`reference=P` / `{"reference":"P","wait_ms":n}`）**：单阶段等待——入口为 `running` 时只等到离开 `running`（仅 `phase` 变化不退出）；入口已 `finished` 且同归属 `cleanup.pending` 时只等收尾离开 `pending`（一次请求不连等两阶段）；其余情况立即返回。`P` 绑定原登记记录，淘汰后不换绑。`scroll` 视图保留 `effect`；`watch` 成功视图回放摘要但永不携带 `image`；`end` 或收尾未完会话附同归属 `cleanup`；被 `end_refused_borrowed` 拒绝的原 `P` 始终省略 `cleanup`。`recovery` 基于当前事实动态投影（不复用首响 `call`）：
   - 查询目标 `P` 本身无法解析（`409 operation_unknown`/`operation_not_found`，含淘汰且无未接纳证明）→ `check` 文案（用户 STOP 仍为 `stop`）；
   - `request_closed=true` 且有正面未接纳证据 → 省略（用户 STOP 仍为 `stop`；`session=null`）；
   - `running`（含 `queued`）→ `status({"reference":"P…","wait_ms":5000})`，正等待返回后仍运行改为 `check` 文案；
   - `end_refused_borrowed` → 按 `end` 规则返回 `user`（省略 `cleanup`）；
   - 已结束且关联 `cleanup.pending` → `status({"reference":"P…","wait_ms":5000})`，正等待返回后改为 `check` 文案（用户 STOP 除正常显式 `end` 外仍为 `stop`）；
   - 原会话结束、切换或无法证实归属 → 正常完成省略，`uncertain`/`partial` 给 `check` 文案，用户 STOP 为 `stop`（错误结果继续按原工具规则处理，收尾 `unconfirmed` 本身不触发查询）；
   - 原结果仍有错误、未核实效果、警告、未恢复的观察缺失、连拍失败或未完成应用操作 → 按原工具规则代入当前事实重算（不带首响 `candidates`/`blocking_refs`，禁止 `retry`，若结果为带等待的 `status` 且请求带正数 `wait_ms` 则改为 `check` 文案）；
   - 正常完成且属应交付 `O` 的操作（`start`/`observe`/`wait_for`/`act`/`app` 五个变更分支）、原会话活动、当前无有效 `O` 且无在途工作/认领 → `observe({"reference":"P…"})`；
   - 其他正常完成或有效 `O` 已存在 → 省略。

---

## 5. `POST /api/observe`

```json
{"reference":"O1","full":false,"image":false,"wait_ms":0}
```

| 字段 | 必填 | 类型 / 范围 | 说明 |
| --- | --- | --- | --- |
| `reference` | 是 | `O…`/`P…`，≤64 | 所属会话须为当前活动会话且归本 Agent（`observe(P)` 强制 full；`observe` 允许传 `claimed`/`expired` 的 O，但仅 `ready` 的 full 会确认为基线） |
| `full` | 否 | 布尔，默认 `false` | `true` 强制本次输出 full |
| `image` | 否 | 布尔，默认 `false` | `true` 附加本次同采集 JPEG 图片 |
| `wait_ms` | 否 | 整数 `0–10000`，默认 `0` | 采集前等待毫秒数（期间撤权报 `409 control_revoked`） |

- **多基线池输出**：若 `reference` 是 `ready` full 候选则先确认入池。基线池保留同会话同显示且采集龄 `< 180s` 的 1 条当前基线（跨度 1–12）与至多 4 条备用 full（跨度 1–10），按 `tree v8` UTF-8 字节取最短且满足 `10×deltaBytes < 8×candidateFullBytes` 的差分（备用候选选回后下次起晋升当前基线）。
- **`reference=P` 用法**：`observe({"reference":"P9"})` 引用已有原操作以强制 full，本次请求仍需分配或传入新 `P`（把 `P9` 当请求头 `P` 只会重放原视图）。
- **无收敛采样**：`observe` 与重验失败交付的观察质量固定为 `unknown/0/not_sampled`（质量是材料事实，不阻碍后续 `act`）。
- **常见错误**：`409 session_ended`/`observation_not_found`/`request_closed`/`operation_unknown`/`reference_has_no_session`/`control_revoked`；采集失败报 `503`（`observation.status=failed`、`missing=["tree"]`、`hierarchy_unavailable`/`display_unavailable`/`tree_too_large`/`stale_screen`/`control_ui_on_virtual_display`）。

### 图片

`observe(image=true)` 先读源图再取树。普通 `act` 先完成收敛采样再读图并刷新一帧树。独立等待与 `act.wait_for` 有可复用候选时保留该帧，取图后不刷新树。图片是只读附加材料，不参与树、delta 或历史留存：

- **底层抓帧**：`snap`、`watch` 与所有带图采集共用无压缩 `screencap` 路径，直接读取显示帧的 Raw RGBA/RGBX 字节，由服务端直接切片缩放后编码 JPEG；PNG 字节继续兼容解码。单帧源图上限 `24 MiB`、`16,000,000` 像素，且必须与目标显示宽高精确相等。

- **树有效 + 图有效**：`status=complete`，带 `observation.image` 元数据（`captured_at`/`width`/`height`/`media_type=image/jpeg`）与 HTTP 载体 `base64`。
- **树有效 + 图失败/过旧**：仍发布有效 `O`，`status=partial`、`missing=["image"]`、`image.error.code` 为 `image_capture_failed`/`image_encode_failed`/`image_too_large`/`image_stale`（`image_stale` 或确认采集失败在首响交付新 `O` 时 `recovery` 推荐 `snap({"reference":"<新 O>"})`；输出预算触发的 `image_too_large` 推荐 `revise`；`image_encode_failed` 或重放无新 `O` 时省略）。
- **图有效 + 树失败**：不发布 `O`，`status=partial`、`missing=["tree"]`，`image.read_only=true` + 同屏 `screen`（不可用于输入）。
- **固定编码预算**：`actionable_until` 取图树更早起点 + 15 分钟（受发布时续租后的会话租期截断）；单次等比缩小不放大，输出长边上限 `1024px`、JPEG 质量 80、输出上限 `512 KiB`。连续观察动态画面请改用 [`watch`](#52-post-apiwatch) 的分镜图。

---

## 5.1 `POST /api/snap`

在取得工作位后读取当前画面的一张 JPEG。必填 `reference` 为保留的 `O` 或同一活动会话的 `P`（最多 64 字节），本次另用新 `P`。非 ready 的保留 `O` 也可读。`P` 只定位会话，不回放旧图或选取该操作生成的 `O`。以下各行是独立请求。

| 目标 | 请求示例 | 引用 | 实时读树次数 |
| --- | --- | --- | --- |
| 全屏 | `{"reference":"O1"}` | O / P | 0 |
| 原节点位置 | `{"reference":"O1","node":"n20"}` | O | 0 |
| 严格核对普通节点 | `{"reference":"O1","node":"n20","strict":true}` | O | 1 |
| 自由矩形 | `{"reference":"O1","region":[120,360,960,1080]}` | O | 0 |
| 预设分区 | `{"reference":"P1","region":"middle"}` | O / P | 0 |

`node` 匹配 `^n[1-9][0-9]*$`，与 `region` 互斥。仅有 `node` 时可带布尔 `strict`，默认 `false`。无节点时显式 `false` 也非法。`region` 只接受小写预设或四个 JSON 整数，拒绝浮点数、指数、字符串数字、溢出和 `null`。沿用 §1 严格接入及 `8 KiB` 体积上限。

**装饰摘要截图。** 对[装饰摘要](#装饰摘要)，默认按所有成员屏内矩形的最小包围盒截图，可能包含空隙。任一成员矩形未知或选区无效时返回 `422 invalid_target`。摘要没有单一原始来源，`strict=true` 同样返回 `422 invalid_target`，不采实时树、不降级。

**原屏坐标。** `S=[0,0,W,H]` 含显示的系统栏，左上为原点，向右、下为正。`[l,t,r,b]` 左上含、右下不含。自由矩形要求 `0 ≤ l < r ≤ W` 且 `0 ≤ t < b ≤ H`，不裁边。预设占满视觉宽度，沿当前高度取以下区间，每次请求只读一帧。

| `region` | y 区间 | 1080×2400 | 2400×1080 |
| --- | --- | --- | --- |
| `top` | `[0,ceil(4H/10))` | `[0,960)` | `[0,432)` |
| `middle` | `[floor(3H/10),ceil(7H/10))` | `[720,1680)` | `[324,756)` |
| `bottom` | `[floor(6H/10),H)` | `[1440,2400)` | `[648,1080)` |

局部 `O` 请求绑定原观察的显示 ID、代次、宽高与旋转，包括同尺寸的 180° 转屏。全屏与 `P` 预设按取位后实时探测的屏幕读取。遮挡、键盘、弹层等画面内容会随像素一起交付。

**节点选区。** 按原 `O` 的完整公开树找编号，自身矩形与 S 的正面积交集为 B。禁用或无点击动作也可读。原生叶、仍保留子项的 compact 节点和只在 detailed 中出现的节点均取 B。只有在 compact 中折叠为叶的目标可以扩大。被吸收的可见文字、描述或图像须裁屏后与 B 有正面积相交，且整体落在 B 每边向外最多扩展本轴尺寸 10%（向下取整）的范围内。取 B 与这些候选的外接框，越限候选整项跳过，不连锁扩展、不加留白。`inspect` 不改变选区。仅剩 1×1 也可取图，空框或纯上下文节点不借用父子框。

**严格重验。** 默认只读取旧位置的当前像素，内容可能变化。`strict=true` 在读图前额外采一次实时树，核对前台、任务、窗口和可见性。通过双向唯一的 Tier 1–4 匹配核对包、类、编辑与保护属性及资源 ID，允许状态变化。新旧 B 与新旧最终选区分别要求交集同时覆盖双方各至少 95%。通过后仍截原选区。无平移追踪、动作资格检查、重试或降级。实时树与读图起点之差至多 3 秒，不计原 `O` 的年龄。两次采集不保证原子性。

自身文字和描述逐字段比较，折叠目标还检查被吸收的可读内容。只在同一条目有独立、唯一且不变的业务文字或描述、字段一一对应、其余受检内容一致时，允许以下完整字段的数值变化。数字只用 ASCII，前缀、空格、符号与单位须相同。

- `¥` 或 `￥` 紧跟整数金额，可带一至两位小数。
- 非负整数紧跟 `秒前`、`分钟前` 或 `小时前`。
- `下载中`、`上传中` 或 `进度` 后接零或一个空格和 0–100 的整数百分比。

裸数字、型号、订单号、规格、拆开的标签和值不放宽。通用按钮名、资源 ID、字段自身不足以证明条目身份。每侧至多检查 64 个后代，必要证据缺失、歧义或截断时拒绝。详见[截图架构](architecture.md#只读截图snap)。

**首次成功响应。** 整屏图省略 `crop`。局部图即使覆盖整屏，也返回实际原屏整数矩形。`screen` 始终描述完整显示，`width`/`height` 是输出 JPEG 尺寸。

```json
{"operation_id":"P2","image":{"captured_at":"2026-11-18T00:00:00Z",
 "width":461,"height":1024,"media_type":"image/jpeg","read_only":true,
 "screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},"base64":"…"}}
```

```json
{"operation_id":"P7291_3","image":{"captured_at":"2026-11-18T00:00:01Z",
 "width":840,"height":720,"media_type":"image/jpeg","read_only":true,
 "screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},
 "crop":[120,360,960,1080],"base64":"…"}}
```

JPEG 为 `w×h` 时，边界点 `(u,v)` 回投为 `(l+u×(r-l)/w, t+v×(b-t)/h)`。取像素索引用 `(u+0.5,v+0.5)`，向下取整并限于 `[l,r-1]×[t,b-1]`。框选左上向下、右下向上取整。全屏以 S 代入，无需再旋转。读图不发布、认领或消费 `O`，不确认基线、产生 `outcome` 或授予输入权。交互仍需核对同屏且有效的 ready `O`。

**调度与结案。** FIFO 最多等 45 秒，取得工作位后续租一次至 20 分钟，工作预算 25 秒。探测显示（≤5 秒），按需重验，读整帧（≤10 秒），读后与编码后各复探一次。校验整帧后先裁再缩，长边最多 1024 像素，只编码一次 JPEG（质量 80，≤512 KiB）。提交前重查归属、几何和 15 秒图龄。常规相态为 `snap.capture`/`snap.image`/`snap.commit`。失败、取消、重复 `P` 与 `status(P)` 均无图片或选区。

| 条件 | 结果 |
| --- | --- |
| 非法字段、类型、组合、引用种类或数组表示 | `422 invalid_request`，接入拒绝，不排队 |
| 自引用本次 P、会话失效、队满或等待超时 | `admission`，沿用 `409 operation_unknown`/`session_expired`/`device_busy` 等接纳错误 |
| O 不存在、归属不符或淘汰 | `409 observation_not_found` |
| 原树不可用、原 ref 缺失 | 分别为 `409 content_unavailable`、`409 node_not_found` |
| 原节点无有效 B、自由矩形为空或越界 | 分别为 `422 invalid_target`、`422 invalid_coordinates` |
| 显示代次、尺寸、旋转冲突或源图尺寸与整屏不符 | `409 stale_screen` |
| 探测不可读、局部图缺少实时几何或前后 SFID 不同 | 截图阶段为 `503 display_unavailable` |
| 严格重验前台改变、无法确认 | `409 foreground_changed`、`409 foreground_unknown` |
| 新目标缺失、换窗、位置、身份或内容不符 | `409 target_changed` |
| 实时树读取失败、必要窗口资料损坏或匹配预算耗尽 | `503 hierarchy_unavailable` |
| 读图失败、编码失败、超限、图龄或间隔超限 | `503 image_capture_failed`/`image_encode_failed`/`image_too_large`/`image_stale` |

已有终态优先，成功提交为 `finished`，即使响应丢失也不重放图片。提交前依次判定撤权（含 STOP、撤销原会话的 `end`、租期失效，`revoked / 409 control_revoked`）、请求取消（`cancelled`，服务端无错误，MCP 为 `call_cancelled`）、工作截止（`work_deadline / 503 image_capture_failed`），其余工作错误为 `failed`。连续画面使用 [`watch`](#52-post-apiwatch)，需要同时获取公开树时用 `observe(image=true)`。

---

## 5.2 `POST /api/watch`

```json
{"reference":"O1"}
{"reference":"O1","fps":2,"frames":8}
```

在活动会话绑定的屏幕上按绝对节拍连续采样 `2–12` 帧，返回带帧号的单张分镜 JPEG，实际采集偏移由 `watch.frame_offsets_ms` 给出（请求体上限 8 KiB）。`reference` 可为保留中的 `O` 或会话 `P`，拒绝本次 `P` 自引用 `409 operation_unknown`。不读树、不发布或消费 `O`、不确认基线、不生成 `outcome`；引用通过工作位准入后按 20min 续租。`act` 的可选 `watch` 成员复用本节全部采样、掉拍、单帧超时、图像预算与分镜提交规则；区别是采样从动作确认开始，并在同一响应中继续交付后观察树（见 [§6](#6-post-apiact)），最终树仍按原显示绑定门禁发布。

| 字段 | 必填 | 类型 / 范围 | 说明 |
| --- | --- | --- | --- |
| `reference` | 是 | `O…`/`P…`，≤64 | 所属会话须为当前活动会话且归本 Agent |
| `fps` | 否 | 闭合数值集合 `{0.5, 1, 2}`，默认 `1` | 采样节拍 `2000`/`1000`/`500` ms |
| `frames` | 否 | 整数 `2–12`，默认 `6` | 计划采样帧数；计划跨度 `(frames-1) × 节拍` 自动落在 `0.5s–22s` |

显式 `null`、字符串、布尔、非有限数、小数 `frames`、集合外 `fps`、未知键、重复键、大小写变体与尾随 JSON 值一律 `422 invalid_request`。

```json
{"operation_id":"P4821_3",
 "image":{"captured_at":"2026-11-18T00:00:05Z","width":1388,"height":2048,
  "media_type":"image/jpeg","read_only":true,
  "screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},"base64":"…"},
 "watch":{"fps":1,"requested_frames":6,"captured_frames":6,"dropped_frames":0,
  "cols":3,"rows":2,"elapsed_ms":5210,"frame_offsets_ms":[0,1001,2002,3001,4002,5003]}}
```

| `watch` 成员（位于 `wait` 后、`act_watch` 前） | 规则 |
| --- | --- |
| `fps` / `requested_frames` | 本次采用的帧率与请求帧数 |
| `captured_frames` | 实际采集并通过几何校验、参与拼图的帧数（成功时 `>= 2`） |
| `dropped_frames` | 计划节拍中因掉拍、跳过或单帧快速读取/解码失败而未计入的帧数 |
| `cols` / `rows` | 最终分镜网格 |
| `elapsed_ms` | 自进入 `watch` 执行（含采样前目标屏探测）至提交前的毫秒耗时 |
| `frame_offsets_ms` | 各实际帧 `captured_at` 相对采样起点 `t0` 的毫秒偏移，按采集顺序非递减输出；首帧掉拍时如实大于 `0` |

### 采样与提交

- **节拍与内存**：采样前执行一次 `ProbeDisplay` 取得目标 SFID；每拍目标时刻固定为 `t0 + k × 节拍`，慢帧已越过下一拍时记掉拍并推进，避免后续节拍连环失真。每帧读入后立即按目标格尺寸降采样并释放原始 Raw 缓冲，峰值内存只保留 1 张源图与已采集格图。
- **单帧失败**：单帧读取超时或桥接超时立即中止循环并返回 `503 image_capture_failed`，不向单工作线程的桥接继续灌入后续帧；快速返回的非超时读取/解码错误只累加 `dropped_frames` 并进入下一拍。
- **成功提交**：实际采集帧数 `>= 2`、采样结束后须再次读到与起点相同的 SFID、分镜 JPEG `<= 2 MiB`；锁内再重验会话活跃、显示 ID/代次/宽高/旋转未变、无 STOP/取消/工作超时，且末帧年龄 `<= CaptureMaxAge=15s`。
- **失败与不交付**：帧数不足或单帧超时 `503 image_capture_failed`；帧尺寸与快照不符或会话显示状态变化 `409 stale_screen`；首探失败或末次 SFID 核验失败 `503 display_unavailable`；末帧超龄 `503 image_stale`；拼图超限 `503 image_too_large`，其他编码错误 `503 image_encode_failed`。STOP、会话撤销、请求取消与工作期限按 `revoked` > `cancelled` > `work_deadline` 终止（撤销为 `409 control_revoked`，工作期限为 `503 image_capture_failed`），绝不返回部分图片。
- **期限**：工作期限为计划跨度 + `15s`（最长 `22s + 15s = 37s`），单帧工作上下文上限 `5s`；仍安全落在 90 秒 HTTP 写期限与客户端默认超时内。
- **交付额度**：取位前预留 `3 MiB`（全局 `4 MiB`、最多 2 槽），等待和拒绝规则见[只读工作排队](#只读工作排队)。
- **重放**：仅首次成功响应交付顶层 `image`；重复 `P` 与 `status(P)` 只回 `watch` 摘要（失败只回 `error`），永不携带 `image`。

### 分镜图规格

- **网格与尺寸**：最终画布长边严格 `<= 2048px`，格间距 `4px`。对实际帧数 `K` 在全部满足 `cols × rows >= K` 的紧凑网格中选使等比缩放系数最大的方案；平手优先空位更少者，再优先列数更多者（偏横向阅读流）。
- **实际帧数变化**：`K < requested_frames` 时按 `K` 重算网格；目标格不小于已采格时直接用已采尺寸紧凑拼图（不放大、不留多余黑边），目标格更小时对已采格再做一次等比下采样，保证画布不超限。
- **帧序与标注**：按行优先（左到右、上到下）填入，每格左上角用纯 Go 5×7 像素位图（2× 放大）在深色底条上绘制高对比白色编号 `#1..#N`；帧内容相同也保留其采集记录。
- **编码预算**：单次 JPEG 编码，质量 `75`，输出上限 `2 MiB`；`image.captured_at` 取实际最后一帧时间，`read_only=true`，`screen` 为会话屏几何。

### 能力边界

- DRM/`FLAG_SECURE` 受保护画面由系统安全层挡住，Raw 路径同样读不到内容；`watch` 不采集音频、不做语音转写。
- 采样帧率上限为 `2 fps`，两拍之间的瞬态可能落在采样窗口之外。
- `16` 字节头的 Raw 帧最多容纳 `6,291,452` 像素，超过时触发 `24 MiB` 源图上限；12 帧塞入 `2048px` 后单格可辨识度低于单帧 `snap`，需要细看某一帧时应暂停后用 `snap`。
- `watch` 独占设备唯一普通工作位，采样期间允许只读工作排队，其他需要工作位的工具立即 `409 device_busy`。

---

## 6. `POST /api/act`

```json
{"reference":"O1","kind":"tap","target":{"ref":"n6"},"watch":{"fps":1,"frames":12}}
```

顶层必填 `reference`（当前 ready `O`）与 `kind`（动作名），按下表在顶层传动作参数，不接受 `operation` 或 `type`，可选布尔 `image`（默认 `false`）与可选对象 `watch` 或 `wait_for`。目标解析、规划、重验与候选 `bounds` 全程采用**完整内部公开树四元矩形与原始采集**。

**按终页条件等待**

```json
{"reference":"O1","kind":"tap","target":{"ref":"n6"},"wait_for":{"target":{"text":"搜索","role":"input","action":"text"},"until":"unique"},"image":true}
```

八种动作均可携带顶层 `wait_for`。上例点击 n6，动作完整确认后等待唯一的搜索输入框，并附一张终页图。省略 `wait_for` 保持普通后观察。指定时由等待选出后观察，整个调用沿用一个 P，最多交付一个新 O。

- 对象只接受 [§14](#14-post-apiwait_for) 的 `target`、`state`、`until`、`timeout_s`、`stable`、`full`。沿用相同的查询、稳定门与终帧规则。`timeout_s` 为 1–40 的整数，省略取 5，`stable=true` 时至少 2。独立工具仍须填写超时。
- 有目标时默认首次满足即选帧，可叠加 `stable=true`。无目标时，`{"stable":true}` 只等稳定，`{"timeout_s":2}` 定时两秒后采一次，`{}` 定时五秒。`state`、`until` 依赖 `target`。`full=true` 强制交付全树，否则按动作基线选择。
- `target` 指动作对象，`wait_for.target` 只匹配页面，不接受编号。条件可能原已成立，`absent` 不证明发生过加载，`unique` 不追踪原对象。附图用顶层 `image=true`，图在 `observation.image`。嵌套 `reference`、`image`，顶层 `full`，以及同时提供 `watch` 与 `wait_for` 均在认领前返回 `422 invalid_request`。
- 动作完整确认后才等。纯写入确认并带读回警告时继续等待，自动提交要求提交也确认。重验拒绝、焦点未确认、部分执行及执行不确定等情况沿用各自的观察和恢复规则，不返回 `wait`。
- 顶层 `wait` 复用 §14 的触发与终帧摘要。超时仍可交付 O，甚至同时有 `condition=met`。先查看新观察，仍在加载时可用新 O 单独等待。不得仅凭超时重做动作。前后变化、滚动效果和文字阶段分别报告。
- `timeout_s` 只约束等待窗口。动作执行和终帧验证另计。设生效秒数为 N，HTTP 交付前的写期限为 N + 110 秒，发送上限 15 秒。无法设置必要的写期限时，派发前返回 `503 delivery_unavailable`。连接中断可用原 P 查询，不会主动撤回动作。

| 已确认动作的等待结果 | 首次 HTTP 结果与恢复 |
| --- | --- |
| 已发布且结案仍有效 | 200，保留 `executed` 和 `wait`。只缺图为 `partial`，不影响条件。 |
| 等待提前失败或验证失败 | 503，保留 `executed`，`recovery` 按观察缺失规则推荐 `observe({"reference":"P…"})`（有只读图或图像失败等按对应规则投影）。尚未触发时无 `wait`，已触发时只含 `trigger/elapsed_ms`。无树为 `failed`，有可用只读图为 `partial`。仅验证到期报 `hierarchy_unavailable`，无图树。 |
| 结案前撤权或工作截止 | 动作保持 `executed`，不交付图树。撤权按原因处理（用户 STOP 为 `stop`，设备/显示丢失推荐 `status({})`，其他已执行撤权省略），会话仍有效而仅工作截止时 HTTP 200、无顶层错误，推荐 `observe({"reference":"P…"})`。只保留随 `O` 提交的历史等待摘要。 |

重复 P 与 `status(P)` 只重放已结案的摘要，编号属于当时的 O，不交付图树或恢复输入权。

**观看动作后的过程**

`watch` 只接受 `fps`（闭合 `0.5`/`1`/`2`，默认 `1`）与 `frames`（整数 `2–12`，默认 `6`），显式 `null`、未知键、类型混用与集合外值返回 `422 invalid_request`；`watch` 与 `image=true` 同时请求在认领 `O` 之前返回 `422 invalid_request`。八种动作均可携带。动作确认后在同一工作位按独立子阶段采样，成功时首次响应在顶层 `image` 交付一张只读分镜（规格与独立 `watch` 相同），并在 `act_watch` 报告连拍事实，随后照常执行后观察树。

### `kind` 八分支规范

| `kind` | 允许成员 | 核心约束与默认规则 |
| --- | --- | --- |
| `tap` | `target` + 可选 `bubble`、`assume_action` | `target` 为 `{"ref":"n6"}` 或 `{"x":1,"y":2}`；两个布尔选项仅限 ref，`bubble` 默认 `true`，`assume_action` 默认 `false`，坐标连显式 `false` 也拒绝 |
| `long_press` | `target` + 可选 `bubble`、`assume_action` | 同上 |
| `text` | `target` + `text` + 可选 `submit` | `text` 必填字符串（可 `""`，≤4096 码点）；`submit` 省略为只写（永远省略 `text_input`）；携带时须为非空字符串（1–64 字符，无默认值），精确匹配 `^(enter_key|n[1-9][0-9]*)$`（拒绝显式 `null`、非字符串、大小写变体、前后空白与前导零）；`"enter_key"` 仅适用于单行回车提交框；已废除 `auto_submit`、`submit_ref` 与 `press_enter` 均按未知成员返回 `422 invalid_request` |
| `swipe` | `from` + `to` + 可选 `duration_ms` | 坐标对象（起点≠终点，不接 `ref`）；`duration_ms` 为 `50–2000` 整数（省略 `300`） |
| `scroll` | `target` + `direction` + 可选 `amount` | `target` 为 `ref` 或 `{x,y}`（指向滚动容器或其内部元素/坐标，拒绝旧键 `container`）；`direction` 为 `up`/`down`/`left`/`right`；`amount` 为 `step`/`half`/`page`/`full`（省略 `page`，不接 `duration_ms`） |
| `key` | `key` + 可选 `modifiers` | `key` 为 59 键封闭白名单（精确大写短名，见下）；`modifiers` 为 `CTRL`/`ALT`/`SHIFT`/`META` 的非空、无重复、≤4 项数组，校验后按 `CTRL`→`ALT`→`SHIFT`→`META` 归一化；`HOME`/`APP_SWITCH` 仅主屏 `display_id==0` 且不接受修饰键；含 `META` 的组合仅主屏可用 |
| `double_tap` | `target` | `target` 恰为 `{"x","y"}` 非负整数屏幕像素；同一像素完成两次接触。不接 `ref`、`bubble`、`duration_ms`、`from`/`to`、`key`/`modifiers`、`text`、`submit` 或 `direction`/`amount` |
| `pinch` | `target` + `direction` + 可选 `amount` | `target` 为两触点固定中点（`{"x","y"}` 非负整数屏幕像素）；`direction` 为 `expand`/`contract`（触点间距增大/减小）；`amount` 为 `small`/`normal`（省略 `normal`）。不接 `ref`、`bubble`、`duration_ms`、`from`/`to`、`key`/`modifiers`、`text`、`submit` |

`key` 白名单分组：导航/系统 `BACK`、`HOME`、`APP_SWITCH`、`ESCAPE`、`ENTER`；编辑/方向 `DEL`、`TAB`、`DPAD_UP`、`DPAD_DOWN`、`DPAD_LEFT`、`DPAD_RIGHT`、`DPAD_CENTER`、`FORWARD_DEL`、`MOVE_HOME`、`MOVE_END`、`PAGE_UP`、`PAGE_DOWN`、`SPACE`、`MENU`、`SEARCH`；剪贴板 `COPY`、`CUT`、`PASTE`；字母 `A`–`Z`；数字 `0`–`9`。不接受 `KEYCODE_` 前缀、数字码别名或标点/`F1`–`F12`/音量/媒体/电源等设备控制键。省略 `modifiers` 表示无修饰单键；显式 `null`、空数组、超 4 项、非字符串元素、重复项与跨分支携带返回 `422 invalid_request`，未知键名或未知修饰键返回 `422 unsupported_key`。单键与组合键都以一次受控 `input -d <display_id> keyevent/keycombination KEYCODE_*` 派发；控制同步仅发布脱敏后的受控摘要（见 [控制端协议](control-protocol.md)）。

> `target`/`from`/`to` 中 `ref` 与 `{x,y}` 互斥（坐标 ≥0 整数）。`kind` 只接受上表八个值，未列出的类型、跨分支成员与显式 `null`（未声明 nullable 时）均返回 `422 invalid_request`；分支成员严格互斥。已废除的 `container`、`allow_ancestor_fallback`、`auto_submit`、`submit_ref`、`press_enter` 与 `observation_id` 均按未知成员拒绝。

### `scroll` 方向与手势映射

| `direction` | 请求轴 | 阅读内容 | 注入滑动方向 | 档位 `amount`（跨度 / 最小行程 / 固定注入时长） |
| --- | --- | --- | --- | --- |
| `down` | `y` | 更靠后的内容 | 容器下部 → 上部 | `step`：15% / ≥32px / 500ms |
| `up` | `y` | 更靠前的内容 | 容器上部 → 下部 | `half`：30% / ≥48px / 450ms |
| `right` | `x` | 更靠右的内容 | 容器右部 → 左部 | `page`（默认）：60% / ≥48px / 400ms |
| `left` | `x` | 更靠左的内容 | 容器左部 → 右部 | `full`：85% / ≥48px / 300ms |

### 触摸目标与遮挡

触摸层级用于规划避让与归因；动作资格与阻塞分别判断。缺少请求动作的对象仍可能截获触摸。ref 按下述四级梯队处理同窗重叠，坐标遵循窗口硬边界，裸 `swipe` 以起点确定窗口。

- **异窗**在同一显示、窗口记录完整且可关联时，排除严格低层窗口内的对象。窗口列表溢出、损坏、ID 重复或关联失败时不推断跨窗先后。各入口的窗口可触范围、最高窗口与同层遮挡检查仍有效。
- **同窗**只比较原始树最近公共祖先下，分别通往两个独立对象的直接孩子。两条路径直到公共祖先都要有一致有效的窗口 ID，无截断、损坏或上下文冲突。两侧绘制顺序均已知、非负且不等时，值大的一侧在前。零是有效值。绘制值相等或任一侧缺失时，在路径有效的前提下，按原始父节点的孩子排列顺序推定后者在前。即使两者支持相同动作也适用。合成根、公开树序、深度、焦点、ref 数值、不同父节点的叶序都不能证明先后。祖先与后代沿用各自的绑定和交互边界。
- **可选点段**先避开交互背景，再按下述四级梯队处理包围层和局部遮挡。内部交互边界、跨窗与其他永久禁区不能让位。
- **固定坐标**不移动。同窗独立最内层拥有者竞争形成 warning，不再以节点集合唯一性作为硬准入。原始滑动仅证明起点，滚动坐标用于选择容器。
- **误命中风险**：原始排列可能与实际触摸分发顺序不同。推定可能导致误点、误提交或拒绝可用目标。派发前在新帧独立重算，仍须满足身份和命中条件。推定不保证设备将事件交给指定对象。
- **派发前**按入口执行下述同级 ref 重验或坐标窗口重验。坐标 text 聚焦后始终要求唯一安全编辑器、同任务与已知窗口守卫，不以是否过滤过背景为开关。

### 同窗重叠四级梯队

ref 规划依次采用 L1 常规避让、L2 完全包围者 E 静默让位、L3 严守永久禁区后最小局部重叠放行、L4 未找到可接受方案时拒绝。直接 tap/long_press、text 直接或绑定编辑器聚焦、`submit="n..."` 与 scroll 可进入 L3；bubble、共位及同视口子容器委托仅使用 L1/L2。先试原目标 L2，再考虑允许的委托，最后尝试原目标 L3。

目标有效矩形 R 为原始与公开矩形、屏幕、本窗可触区域的交集。外部阻塞者 B 的完整矩形先裁屏幕及本窗可触区，不先裁到 R。自身、祖先、后代、无交互被动节点及已证背景不作为外部竞争；内部交互后代另行阻塞。目标与阻塞者均须具有有效相同 WindowID，且路径无截断或证据损坏，才能同窗让位。

- 永久禁区：异窗同层/更高层窗口、无法证明同窗的阻塞者、禁用/受保护/密码对象、内部交互边界、严格包含于 R 且不等大的外部小控件。scroll 另保留 DrawerLayout 实体侧抽屉（整块保护背后目标）、内层委托的准入合成遮罩、具明确绘制前景证据（`orderDrawing`）且公开轴或类名支持请求轴的外部局部滚动容器，以及内部非同视口同轴/双向子滚动容器。
- E：不属于永久禁区且完整包含 R（可等大）的外部同窗阻塞者，不限动作能力。bubble 以父按钮整个有效区判断，不能只按子标签判断。scroll 的非同视口正交子滚动容器与无类名方向的未知轴嵌套扁平条带在 L2 静默让位，但不计入 E 签名集合。
- 局部遮挡：其余与 R 相交的同窗阻塞者；对 scroll 另含内部方向证据冲突（公开轴相反但类名支持请求轴）或未知且非扁平的非同视口子滚动容器。L3 先排除全部永久禁区，再按绘制前景数量、同动作竞争数量、总重叠数量排序；点优先大区域及靠近中心；scroll 仅在 `ACTION_DOWN` 起点判定遮挡，先由 L1 与 L2 共同最大化实际行程（等长优先 L1），良性区均达不到最低行程时才进入 L3，最小化起点风险三元组并选最长行程。绘制序只比较最近公共祖先分叉处的同父兄弟。

L1 优先避开背景 soft，再允许与背景重叠（scroll 中同行程优先避开已证背景，但不为避让背景缩短可达行程）；L2 不生成 warning；L3 分别生成 `overlapped_point` / `overlapped_trajectory`（scroll 仅列实际覆盖静态起点的风险节点，按绘制前景、同动作、公开遍历序升序去重取前 3，不计中段和终点擦过的节点）。豁免层下的被动后代仅在到分叉点的全部交互祖先均获当前规划级别豁免时透传。点须通过子树归属与载体绑定，scroll 须在几何可行起手区内满足最低行程；有界网格（每轴至多 128 条去重边线）超限退化为确定性采样集，L4 不保证数学上无解。

ref 重验不得升级静态梯队。L2/L3 的新帧 E 签名多重集须被原帧覆盖；L3 无论复用原点/原轨迹还是重选，实际命中的绘制前景或同动作局部遮挡签名多重集都须被原计划对应集合覆盖。通用签名含窗口、类名、资源存在性与资源 ID、点击/长按/编辑/滚动能力，不含文案、几何或完整祖先链。scroll 的 L3 签名额外包含内外来源（内部未知子级 vs 外部局部遮挡）、绘制前景位与同动作位，重选前按原子单元过滤超额签名再合并；原段复用还要求原起点仍在新帧几何可行域且满足梯队与签名、终点仍在屏内、轴向与档位不变且原行程 `d` 满足 `D_min ≤ d ≤ D_f + max(8, floor(D_f/50))`（`D_f` 为新帧目标行程），超额或起点失效时在同容器按原梯队上限重选。窗口清单已知时，进入规划与重验的滚动容器必须有有效 `WindowID` 且在本帧清单唯一命中，缺失或无法关联返回 `503 hierarchy_unavailable`；原清单已知而新帧未知亦返回 `503 hierarchy_unavailable`，有效关联且已证换窗返回 `409 target_changed(point_changed)`。残余区域及 Tier 4/5 二次门禁共享同级豁免。静态 L3 不参与重锚；静态 L2 可在 `container_rebind` 中按 `enclosingSigs` 覆盖守恒与 `tier4Proven` 重锚。

同签名等量替换、同窗静态模态层与透明手势层可能无法区分；等大同动作兄弟也可在 L2 静默放行。调用方须结合截图与后观察核对业务效果。

### 普通坐标的窗口级重验

坐标 tap/long_press/text 守屏幕、显示、前台及窗口硬边界；同窗竞争放行并产生 `ambiguous_point` warning。同层最高窗口竞争仍静态拒绝 `422 ambiguous_point`，普通坐标允许最高窗口为 IME 或系统对话框。可触区域优先 Touchable，空时回退 Bounds。窗口溢出、损坏、重复 ID 或拓扑损坏返回 `503 hierarchy_unavailable`。

认领后保持原点，核对显示和前台包/任务。原窗口列表已知而新帧未知返回 `503 hierarchy_unavailable`、零派发；双侧已知时最高窗 ID 与存在性须一致且无同层竞争，否则 `409 target_changed(point_changed)`。原帧未知时，新帧已知则检查新帧竞争，新帧也未知则保留显示/前台兼容检查；这些兼容路径不证明窗口跨帧未变。不再匹配同窗节点集合，不能保证识别同包同任务同窗口切页。

坐标 text 聚焦后仍须在目标显示、已确认窗口（已知时）和同一非空任务内，唯一绑定覆盖坐标的非禁用、非密码合法焦点编辑器；绑定失败零写入退出，同屏存在其他冲突焦点编辑器时记 `text_focus_conflict` 警告（携带 `submit="enter_key"` 时在派发 `ENTER` 前复核冲突已消除）。坐标 scroll 仍绑定选定容器并执行身份及同级轨迹重验。

### 显式 ref 的直接执行

目标自带请求动作时优先在原对象内选点或规划轨迹，再考虑该入口允许的委托。点击候选的 `executable` 表示以该 ref 独立请求能否形成合法计划，包含允许的同视口子容器委托。滚动候选按原容器直接规划。该字段不保证设备已停止动画或业务效果符合预期。重验通过身份、显示、能力和范围检查后，优先保留仍合法的原点段，受阻时仅在原绑定允许的范围内重选。单纯重选不写 `auto_recovery`。

- **可用区域**取原始、公开与屏内矩形的交集。窗口证据完整且可关联时再与本窗单矩形可触区相交，排除更高层或同层其他窗口可触范围，忽略已知低层窗口。非矩形外窗按包围框保守排除。未知窗口顺序不能证明背景。
- **直接点击**按四级梯队扣除禁区并选择落点；被动后代透传必须检查整条交互祖先路径的同级豁免，不可仅凭叶节点无动作就穿透其他交互边界。
- **直接滚动**遇到公开方向冲突时，类名支持请求轴，或类名无方向且目标不是扁平条带，仍先尝试原容器。扁平条带指正交跨度至少为请求跨度两倍，且请求跨度小于屏幕和最近非同视口滚动祖先对应跨度较大值的 25%。只有布局冲突且无祖先时以屏幕为参照。类名也指向正交轴时保留方向失配处理。
- **抽屉与背景**适用上述通用层级判据。直接滚动还可依据唯一 DrawerLayout 实体侧面板与背景覆盖关系，在绘制顺序缺失或相等时识别背景。明确绘制顺序优先，符合条件的侧面板保护优先于兄弟排列推定。打开侧抽屉时不能通过露出的背景区域操作被遮挡的主列表。
- **行程与二维起点规划**：对选定容器的完整可用矩形 `R_T`，沿请求轴跨度 `L_T ≥ 240` 时有效跨度 `usable = L_T - 2×floor(L_T/10)`，否则 `usable = floor(L_T×80/100)`，目标行程 `D_target = max(D_min, floor(usable×pct/100))`（`step/half/page/full` 对应 15%/30%/60%/85%、最低行程 32/48/48/48px、固定时长 500/450/400/300ms）。几何可行起手区 `R_geom` 为 `R_T` 中沿手指移动方向距屏边至少 `D_min` 的子矩形；实际行程取 `D_target` 与起点到对应屏边有效距离的较小值，`MOVE`/`UP` 允许经过同窗或异窗遮挡并越出容器与本窗可触区，终点仅要求落在目标显示的屏内。搜索在 `R_geom` 上以全部相关障碍边线构建有界二维网格（每轴至多 128 条去重边线，超限改用 `R_geom` 与屏边安全内区上的确定性采样集）：先由 L1 与 L2 共同最大化实际行程（等长优先 L1），良性区无解时才进入 L3 按起点风险三元组 `(drawing, sameAction, total)` 升序与最长行程排序；同分同行程依次按 L1 避开背景 `soft`、起点落入屏边安全内区（`32dp` 换算，无密度回退 `shortSide/20`，先取下限 `24px` 再以 `shortSide/6` 封顶；软偏好永不硬拒）、终点留在 `R_T` 内、安全块短边 ≥16px、闭线段相交障碍数更少、安全块面积更大、贴近理想居中对称点及 `(start.Y, start.X)` 升序消歧。直接 ref、子项提升、轴向回退、唯一内层委托与坐标选定容器共用同一规划器与最短行程规则（`directAxis` 轴冲突例外仅限显式直接 ref）。外部硬掩码并集覆盖整个非空 `R_T` 时优先报 `trajectory_blocked` 并截断本分支回退；其余情形 `R_geom` 为空报 `insufficient_travel`，无可行起点报 `trajectory_blocked`。`blocking_refs` 在诊断域（`R_geom`，仅当其为空且整体外部硬覆盖早退时改用 `R_T`）扣除无主硬遮罩并集后按剩余覆盖面积降序取前 3（纯无主覆盖省略 `blocking_refs`）。

### 坐标手势（`double_tap` / `pinch`）

两种坐标手势都以当前 `O` 的 `screen` 原始像素网格定位，只接受本分支成员，未知类型、显式 `null`、空值、负数坐标、`ref` 目标与跨分支成员均返回 `422 invalid_request`。用图取点时，先确认图与观察属于同一显示，再按 [§5.1](#51-post-apisnap) 从 JPEG 分轴回投到 `crop`，全屏图按整屏回投；连拍分镜的格子与编号像素不能直接用于定位。`x`/`y` 达到或超过屏幕对应尺寸返回 `422 invalid_coordinates`。

**静态规划（只读原 `O`）。** 显示证据来自原帧采集前后两次 `IDisplayManager.getDisplayInfo(displayId)` 读数，逐项记录逻辑 ID、系统唯一标识、名称、逻辑宽高与旋转；两次读数须一致且与 `O.screen` 相符，虚拟屏名称还须绑定该创建 UUID。读数缺失返回 `503 display_unavailable`；读数齐全但不一致或与 `O.screen` 冲突返回 `409 stale_screen`。原观察须有确定的前台包，否则返回 `409 foreground_unknown`。窗口证据取自目标屏有界列表（`window_id`、类型、层级、可触区域外接矩形、区域是否为单一矩形及可访问根节点的应用包），节点归属按同帧窗口 ID 关联，节点几何使用通用序列化裁剪前的屏幕范围；无根窗口仍提供遮挡几何。列表缺失、超过 `64` 项、窗口 ID 重复或节点归属无法可靠关联返回 `503 hierarchy_unavailable`，不得截取前 `64` 项再选择。

1. **选窗口。** 在目标屏收集外接矩形覆盖中心的全部窗口并取最高层。该层有多个候选返回 `422 ambiguous_point`（`reason=competing_targets`）；没有候选，或唯一最高窗口无法证明为前台包的矩形应用窗口，返回 `422 invalid_target`（`reason=no_geometry`）；即使下层窗口符合条件也到此结束。
2. **定中心。** 同窗最内层交互拥有者竞争允许放行，记录 `ambiguous_point` warning；原始节点没有公开映射时省略 refs。窗口和拓扑证据损坏仍返回 `503 hierarchy_unavailable`。
3. **选轨迹。** 可用范围为屏与窗口可触区交集。pinch 半距固定 `near=max(32px,floor(min(width,height)/10))`，small 的 far 为 `floor(3×near/2)`，normal 为 `2×near`；expand 从 near 到 far，contract 反向。先避同窗阻塞，再让完整包围候选轴中心及两指闭线段外接框的 E 静默让位，最后按局部阻塞评分选轴并附 `overlapped_trajectory`。唯一中心拥有者存在时优先少命中绘制前景，再少命中总数；无唯一拥有者只比较总数，平局水平轴优先。同档不降级、不缩短，中心及两指闭线段须在范围内并避同层/更高层异窗。两轴均放不下报 `422 no_safe_trajectory(insufficient_travel)`，均被异窗挡住报 `trajectory_blocked`。

静态拒绝不认领 `O`（`outcome=not_executed`，`recovery` 按工具规则返回 `revise`、`check` 或 `status({})`；生产路径不生成 `retry`）。静态成功后取得工作位并将 `O` 单向 `ready→claimed`。认领前的坐标手势准入还要求该 App 实例已报告 `input_generation`，缺失返回 `503 device_unavailable`。

**认领后重验。** 双击/pinch 保留显示双读数、输入代次、前台包/任务/Android 用户与 UID、唯一最高窗口 ID/类型/包/矩形校验，不做中心节点匹配。pinch 另按原轴/档位/端点检查物理范围与异窗无遮挡，不因同窗节点变化拒绝。显示缺失/冲突分别为 `503 display_unavailable` / `409 stale_screen`，窗口证据损坏为 `503 hierarchy_unavailable`，窗口或轨迹变化为 `409 target_changed(point_changed|trajectory_blocked)`。瞬态失败可经可中断 150ms 等待再检查一帧，至多两帧；失败零派发且 O 不归还。

**执行与回执。** 一项手势只派发一次受管输入。持久账本类别对 `double_tap` 记为 `tap`、对 `pinch` 记为 `swipe`，具体语义由控制摘要的 `action` 与 `direction`/`amount` 表达。设备回执为完成时 `outcome=executed`；确定为未派发时 `outcome=not_executed`；可能已跨首事件边界但无完成证据时 `outcome=uncertain`（HTTP `504`、`action_result_uncertain`）。后观察、附图与 `act(watch)` 各自独立投影，已确认的 `executed` 不因后观察失败改判。

### 静态目标解析与 5 码 `422` 正交收口

除参数校验、`409 node_not_found`/`node_disabled` 与 `text` 自身能力/保护拒绝（`422 text_target_uncertain`）外，静态目标解析与规划拒绝不认领 `O`（`outcome=not_executed`，`recovery` 按工具规则给出 `revise`、`check` 或省略；原 `O` 已失效时改为 `observe({"reference":"P…"})` 或 `status({})`，生产路径不生成 `retry`），统一收口为以下 5 个正交 `422` 错误码：

| HTTP / 错误码 | 适用分支 | 含义 | `details.reason` 枚举 |
| --- | --- | --- | --- |
| `422 invalid_target` | `tap`/`long_press`/`text(ref)`/`text(submit)`/`scroll`/`double_tap`/`pinch` | 结构或几何上不可操作；坐标手势无前台应用窗口可证明或双击中心不在可用范围 | `root` / `context` / `no_geometry` / `no_scroll_container` |
| `422 unsupported_node_action` | `tap`/`long_press`/`text(submit)`/`scroll` | 目标有效但自身与关联对象缺能力 | `target_missing_action` / `target_has_other_action` / `not_scrollable` / `ancestor_missing_action` / `ancestor_invalid` / `axis_mismatch` / `no_interactive_ancestor` |
| `422 ambiguous_point` | 坐标触摸入口 | 已知窗口列表中点位最高层存在跨窗竞争 | `competing_targets` |
| `422 no_safe_point` | `tap`/`long_press`/`text(ref)`/`text(submit)` | 具备能力但未能证明安全落点 | `blocked` / `ambiguous` / `owner_mismatch` / `mixed` / `colocated_ambiguous` |
| `422 no_safe_trajectory` | `scroll`/`double_tap`/`pinch` | 滚动容器全部候选轨迹或 pinch 两个轴均无足够安全行程，双击可用范围为空时为 `insufficient_travel` | `trajectory_blocked` / `insufficient_travel` |

坐标手势的其余静态准入码不属于上述 5 码：屏幕外坐标返回 `422 invalid_coordinates`；显示读数缺失返回 `503 display_unavailable`，读数冲突或与 `O.screen` 不符返回 `409 stale_screen`；窗口证据缺失、超过 `64` 项、重复或归属不可关联返回 `503 hierarchy_unavailable`；前台包不可证返回 `409 foreground_unknown`；App 实例未报告 `input_generation` 返回 `503 device_unavailable`。全部静态拒绝保持 `O` 为 ready。

- **共享 `details` 字段**：必出 `reason` 与 `scope`（`target`/`ancestor`/`point`；前两者必出 `scope_ref`）；`unsupported_node_action` 必出 `target_actions`，祖先分支出 `ancestor_ref`/`ancestor_actions`；有候选时附至多 4 项 `candidates`（干跑计算 `executable`，含 `relation=child|ancestor|overlapping|competing|page_scroll`），存在阻塞/歧义来源时附至多 3 项 `blocking_refs`。
- **候选的点击等级**跟随候选本身，`executable` 仍表示本次请求的动作能否通过干跑。静态拒绝时，候选属于输入 O，随 `status(P)` 和重复 P 回放。认领后零派发时，按新 O 追加的即时候选只随首次成功交付新观察的响应返回。省略候选或等级，不能据此判定原目标支持点击。
- **`target_not_editable` 候选**：`422 text_target_uncertain` 在 `stage=target`、`reason=target_not_editable` 且存在合法候选输入框时也附同一结构的 `candidates`（不附 `blocking_refs`）；`target_protected`/`node_disabled` 与其余 text 阶段错误不带。
- **`target_center`**：仅 `422 unsupported_node_action` 且 `reason=no_interactive_ancestor`（目标具屏内正面积裁剪矩形，含 `submit="n..."`）可附 `target_center: [x, y]`；若据此发坐标点击须省略 `bubble` 并用原 `O` + 新 `P` 独立准入。

<details>
<summary>展开查看：tap/long_press 安全落点与 bubble、scroll 委托与遮罩过滤、text 定向绑定详细规则</summary>

1. **`tap`/`long_press` 直接目标与 `bubble` 规则**：
   - `assume_action=true` 仅在目标缺少请求动作时生效，包括只具备其他动作的目标。无论 `bubble` 取值，直接按自身具备该动作规划，跳过因能力缺失触发的冒泡、共位与异动作委托。以下缺能力分支仅适用于未启用假定的请求。摘要、根、上下文、几何、禁用等门禁保持有效。
   - 假定只适用于本次原目标，重验和重锚仅允许其持续缺少请求动作。保留身份、真实能力变化、证明、遮挡和落点归属检查，委托子节点须真实具备动作。观察树、候选能力和其他请求不变。原目标已有能力时按原规则执行，不能靠该选项补救重验时丢失的能力。
   - 实际依赖假定且派发后追加 `action_assumed`，重锚或委托仍指原目标。其余警告与错误详情按原路径返回。例如 n42 的 L3 静态落点被 n57 局部覆盖时，`overlapped_point` 可列 n57，`action_assumed` 列 n42。两者均不证明实际接收者。未派发不附假定警告。
   - 目标自身有请求动作或本次假定生效时（无论 `bubble`）在按上述层级规则划定的每轮可用区域内依次尝试：Pass 1（4 级子树候选中点：原/基础中心 → 承载节点中心 → 中心线最长安全区间 → 3×3 网格，要求目标子树唯一最深命中，直接 tap 还扣除外部交互覆盖）→ Pass 2（2D 残余安全区自由块 ≥`16×16px`、边界去重 ≤128、最多 8 个中心，单命中且无外部交互拥有者覆盖）→ Pass 3（被动多命中：最深命中皆属目标或非阻塞被动载体且无外部拥有者覆盖，直接 tap 也可接受上述已知被动外部路径）。常规选点全败后若阻塞边界存在唯一双向同视口（≥85%）、无额外 >25% 阻塞者的点击子容器则自动 `coextensive_child` 双绑定委托（存在额外阻塞者时落点须无外部拥有者覆盖）。各轮复用上述四级梯队，先尝试原目标 L2，再试允许的委托，最后尝试原目标 L3。
   - 目标无 `tap`/`long_press`/`text` 且 `bubble=true` 时，先做视觉锚定祖先提升 `bubble_ancestor`（在 `cClip = rect(C) ∩ scopeA.base` 局部选点，遇竞争交互控件止漂，仅无竞争且 `cClip` 非空时补测 A 整域），失败再做局部共位吸附 `bubble_colocated`（非 C 祖先的公开可点击节点，非 C 后代含中心或重合 ≥50% 且 `<50%` 屏，C 后代双向同视口或重合 ≥50% 且 `<50%` 屏；先局部后整域，折叠同视口祖先-后代后按 `containsCenter && inChild` 子集最内层归约）。
   - 目标本身可交互但缺本次动作且 `bubble=true` 时仅向下委托唯一同视口子容器，绝不向祖先冒泡；`bubble=false` 禁用 `bubble_ancestor`、`bubble_colocated` 与异动作向下委托（自身有动作仍可 `coextensive_child`）。
2. **`scroll` 容器选择、二维起点规划与前景遮罩过滤**：
   - 轴向兼容性：公开 `axis` 显式支持请求轴即兼容（豁免扁平判据）；显式冲突按不兼容处理，直接 ref 的布局冲突按上节例外处理；`axis` 未知时处于非同视口外层滚动祖先内且为极端扁平条带（正交边 ≥2× 请求边且请求轴跨度 <25% 参照跨度）判不兼容。
   - `target.ref` 四路：① 有效且兼容 → 直接规划（原容器在 L3 合法可行时不提前委托；原目标无可用起点且未被外部硬层整体覆盖时可退唯一非同视口内层兜底）；② 有效但轴不兼容 → 先沿父链向兼容祖先规划，均败后再试唯一严格内层兼容滚动容器（同视口/非同视口均可，经 `want=nil` 遮罩过滤并折叠唯一）；③ `role=scroll` 缺 `swipe` → 向上兼容祖先提升（仅最近祖先禁用/无几何停在 `ancestor_invalid`）；④ 非滚动节点 → 优先沿链向上找兼容祖先（最近祖先缺 `swipe` 继续提升），仅当“无滚动祖先或有效祖先均仅因轴失配被跳过且无兼容祖先进入规划”且无 `ancestor_invalid` 时，下探覆盖主体 ≥50% 的唯一兼容内层容器。显式滚动目标或进入规划的兼容祖先被外部硬层整体覆盖时立即以该容器真实 `ref` 截断本分支回退，不继续向外试探或附带被挡分支候选：轴向允许进入规划时（含兼容祖先）报 `trajectory_blocked`，显式滚动目标轴向不兼容（`!directAxis`）时仍报 `422 unsupported_node_action(axis_mismatch)`。
   - 公开轴冲突但允许原目标先试时，若直接规划失败且无整体遮挡，按轴失配顺序先试兼容祖先，再试允许同视口的唯一兼容内层。均失败时优先返回首个兼容祖先的规划错误，其次返回原目标轨迹错误。整体遮挡禁止换对象。
   - 坐标 `target={x,y}`：先校验屏幕边界（屏外报 `422 invalid_coordinates`）与窗口门禁（窗口溢出 >64、损坏或 ID 重复报 `503 hierarchy_unavailable`，同层最高窗竞争报 `422 ambiguous_point(competing_targets, scope=point)`）。在已知窗口清单下先按唯一最高窗及其单矩形可触区过滤命中，再重算最内层拥有者与前景：局部高层窗挡住选择点（含窗内无滚动节点）或清单已知无覆盖窗均报 `422 no_safe_trajectory(trajectory_blocked, scope=point)`，无有效最高窗命中且存在无法关联的命中报 `503 hierarchy_unavailable`，完全无几何命中报 `invalid_target(no_scroll_container)`。单一拥有者按自身及同窗兼容祖先由近及远尝试（整体硬覆盖截断分支）；多拥有者先取直接兼容者，直接兼容为空时每条分支仅向上尝试首个可执行的非共享兼容祖先（遇共享祖先即停，整体硬覆盖截断本支）。唯一前景兼容候选（或无已证前景且仅单个直接兼容候选成功）静默选用；其余多分支竞争按裁剪面积最小、中心最近、遍历靠后择优，多分支存在多个可行候选、走入非共享祖先回退，或已证唯一前景非胜出者时前置 `ambiguous_point`（只列其他分支同轴竞争者，排除所选节点及其祖孙链，空则只留 code），必要时另附 `overlapped_trajectory`。多候选全部规划失败按不同候选去重：全为 `insufficient_travel` 才报该原因否则 `trajectory_blocked`；单候选用 `scope=target` 与真实 `scope_ref`，多候选用 `scope=point` 并省略 `scope_ref`，各阻塞 ref 按最大有效贡献面积合并排序。
   - 子滚动分级与委托遮罩：遍历容器完整公开子树，先对目标与后代各取 `publicBounds ∩ screen` 判双向 ≥85% 同视口（同视口仅豁免自身并继续下钻，含 `y → x → y` 嵌套），再按公开轴、类名方向与嵌套扁平条带将非同视口子滚动分为同轴硬禁 `C_same`、正交 L2 让位 `C_ortho`、方向冲突或未知 L3 风险 `C_unknown`；非滚动子项不继承父级禁区。唯一内层委托另从当前投影按帧重建准入遮罩（符合独立背景遮罩条件的 scrim 与自身无交互、非滚动且可见内容覆盖 ≥50% 的外部实体面板），作为无主 `F_ext` 并入委托静态选点、重验、拒绝归因与判稳。
   - 静态候选与各类内层委托（同轴兜底、轴失配委托与包装壳下探）在去重干跑前按前景过滤：保留 `want != nil` 且叠加合成硬遮罩仍可直接规划的快路径；其余先判合成遮罩是否单独封死全部几何可行起点且在候选有效区 `f.base` 内覆盖 ≥50%，再从扣除非滚动控件后的同一组基础掩码重建遮罩前/后作用域并在相同网格或采样预算下做反事实比较（仅遮罩前可行且遮罩后不可行判阻断）；无来源候选仅做几何过滤。全部被剔除时省略 `candidates`，绝不回退被遮挡背景页；保留项按公共祖先深度降序与 `executable=true` 优先截取前 4 项。
3. **`text(ref)` 定向绑定、聚焦与 `submit="n..."` 校验**：
   - 直接合法输入框：`role=input`、`actions` 含 `text`、未禁用、`protected=false` 与正面积几何（不要求 `tap`；`protected != false` 仅适用于此类，直接报 `target_protected` 无候选；`role=input` 缺 `text` 报 `target_not_editable`）。
   - 非 `RoleInput` 三步硬停定向绑定：包装壳向下（`<50%` 屏、后代 `RoleInput` 计数：≥2 拒、=1 仅试它、=0 继续）→ 占位子向上（非交互目标检查最近交互祖先，不合格或聚焦失败硬停；≥50% 屏跳过上步后仍走本步）→ 外部共位吸附（非交互、`<50%` 屏、无交互祖先，统计全树非 `context`/非祖先/非后代满足共位与反底板守卫的 `RoleInput`，严格唯一后校验合法与聚焦）。直接输入框无落点报 `422 no_safe_point`（带 `blocking_refs`），定向绑定聚焦失败回落 `target_not_editable`。
   - `submit="n..."` 认领前按不含直接 ref 被动扩展的 `tap` 规划器校验（独立核对层级，豁免写前 `enabled=false`，写后重验启用与落点，不二次读回输入框）。
4. **坐标命中归约**：普通坐标遵循上述窗口级重验与同窗竞争 warning；裸 `swipe` 的 `from` 沿用上述窗口规则。同窗节点竞争不产生 warning，空白起点和超过 64 个命中的起点也必须重验窗口。最高可触窗口同层竞争时，静态拒绝 `422 ambiguous_point` 并保留 O，认领后重验拒绝 `409 target_changed`（`reason=point_changed`）并消费 O。

</details>

### 认领后重验（`409 target_changed`）与零派发交付

静态检查通过后取得唯一工作位 → `O` 单向 `ready→claimed` → 普通续期（`max(expires_at, now+20min)`）→ 锁外实时重验（至多读 2 帧：首帧 `409 target_changed` 且请求带 `ref`、静态计划可重锚时，先基于已取得的合法首帧在纯内存中尝试一次零派发重锚恢复（`tap`/`long_press`/`text` 的 `container_rebind`/`text_rebind` 与 `scroll(target.ref)` 的 `scroll_rebind`，准入与规则见 §2 `auto_recovery`）；命中即以 `attempts=1` 进入派发，未命中再经可中断 `150ms` 暂停复检第 2 帧；其余瞬态归因直接复检第 2 帧。第 2 帧通过或重锚成功按 `Result.auto_recovery` 进入派发；第 2 帧仍 `target_changed` 时按同门禁再尝试一次重锚）。重锚守卫（STOP、显示代次、前台切换）返回非 `target_changed` 终结错误时立即结束，不等待复检。全部 7 种空间动作（`tap`/`long_press`/`text`/`scroll`/`swipe`/`double_tap`/`pinch`）的 `409 target_changed` 均统一使用 `{reason[, blocking_refs][, candidates]}`（不再输出 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`）。`double_tap`/`pinch` 不使用重锚，瞬态失败时仍至多复检两帧。失败路径下每次实际进入且未通过的零派发恢复尝试按时间顺序逐条写入 `act.auto_recovery` 事件日志（不含节点 `ref`）。
- **`key` 轻重验**：`key` 没有 `ref` 目标，派发也不读取新帧；其前置重验固定只做目标显示探测与前台归属核对（虚拟屏上控制 App 成为前台即 `409 control_ui_on_virtual_display`），正常路径不读取节点树。仅 `foreground_changed` 在剩余预算内补抓一帧作为零派发交付证据；`foreground_unknown` 不补抓，仍按原拒绝码与既有恢复投影返回。`tap`/`long_press`/`text`/`swipe`/`scroll` 的完整重验不变。

| 重验 `409 target_changed` 字段 | 条件与规则（7 种空间动作统一形状） |
| --- | --- |
| `reason` | 必出，取下方 9 类封闭枚举之一；`double_tap`/`pinch` 仅输出 `point_changed`/`trajectory_blocked`，裸 `swipe` 窗口变化仅输出 `point_changed` |
| `blocking_refs` / `candidates` | 仅 `tap`/`long_press`/`text`/`scroll` 首次响应成功交付新 `ready O` 时基于新帧计算出现（坐标 `scroll` 的 `point_changed` 不扫描普通坐标 `blocking_refs`；`status(P)` 与重复 `P` 永不出现）。`blocking_refs` 至多 3 项，瘦身 `candidates` 为 `{ref, relation, executable[, tap_confidence]}`（至多 4 项），确保 `error.details` 内全部 `ref` 严格归属新交付 `O` |

**9 类封闭 `reason` 与受控 `error.message`**（固定后缀 `；请先读新 O 或按 recovery 重新定位`，首响与重放双侧一致）：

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

- **零派发观察交付**：`target_changed`、`foreground_changed` 与重验 `node_not_found` 若取得可用新帧并通过交付门禁，首次结果附带新的 `ready observation`（复用末次重验帧）并返回 `revise` 提示在新 `O` 重新定位；未交付（如 `display_unavailable`/`hierarchy_unavailable`/`foreground_unknown`）或门禁拒绝（`tree_too_large`/`stale_screen` 等）时按原会话活性推荐 `observe({"reference":"P…"})` 或 `status({})`；`control_ui_on_virtual_display` 为 `user`；确认用户 STOP 为 `stop`。

<details>
<summary>展开查看：`409 target_changed` 拒绝候选（`candidates`）重定位、排序与过滤规则</summary>

- **交付边界**：仅首次响应成功交付新 `ready O` 时基于新帧计算出现；`status(P)`、重复 `P` 与写入 `op.Error` 均不携带。候选对象为 3/4 字段结构（`{ref, relation, executable}` 与可选 `tap_confidence`：`declared`/`inferred`），绝不含 `role`/`actions`/`bounds`/`label`/`value`/`text`，`executable` 按新观察上的独立请求干跑。
- **兜底路径**：已唯一匹配原目标的路径沿用既有祖先/页面候选收集；未匹配（`matched == nil`）与非 `scroll` 下匹配但候选为空（`matched != nil && len(candidates) == 0`）时，`tap`/`long_press`/`text` 执行一次全页语义重定位扫描（始终排除 `exclude`；坐标请求按 `point.behind` 排除层后节点）。
- **`scroll` 路径**：保持 `isScrollContainer` + `directAxis` + 遮罩/跨窗过滤（`filterScrollCandidateEntries`）+ 面积降序不变；不施加巨型容器过滤或面积升序。局域内按交集面积降序、距离升序、`readable` 与面积降序；无局域命中时以空区域重试全页同轴容器。
- **非 `scroll` 原目标画像**：请求带 `target.ref` 时，从原观察提取原节点 `Role`、非空且非占位的 `ResourceID`、自身非动态文本集、有界（≤64 节点）子树非动态精确文本集与 N3 骨架集、裁剪矩形 `region` 与面积 `oldArea`；坐标请求保持 `oldArea=0` 与 1×1 `region` 点位。
- **语义档位 `semScore`（0–5，仅 `target.ref` 非空）**：`5` = 候选自身非动态文本精确命中原自身/子树精确文本且同非占位 `ResourceID` 或同 `Role`；`4` = 候选自身非动态文本精确命中，或候选子树精确命中且同非占位 `ResourceID`；`3` = 候选子树非动态文本精确命中；`2` = 同非占位 `ResourceID` 且同 `Role`（且非巨型容器），或命中 N3 骨架且同 `Role`；`1` = 同非占位 `ResourceID` 或命中 N3 骨架；`0` = 无语义命中。
- **前景窗口判定 `inForegroundWindow`**：`!WindowListKnown` 时全体为 `true`；已知时若 `region.Center()` 有窗口覆盖，取覆盖它的最高窗口层 `topLayer`，要求候选所在窗口层 `≥ topLayer` 且候选自身中心未被更高层异窗可触区域覆盖；无窗口覆盖 `region.Center()` 时退化为“候选自身中心未被更高层异窗可触区域覆盖”。窗口可触区域优先 `Touchable`，空时回退 `Bounds`。
- **`readable`**：节点自身 `Label`/`Value`/`Hint`/`Resource` 任一非空白，或有界（≤64 节点）可见非密码非可编辑原始子树含至少一条非空文本/描述（`candidateHasReadableIdentity`）。
- **关系 `relation`**：与 `region` 交集面积 `>0` 为 `overlapping`，否则为 `competing`。
- **巨型容器与包裹祖先**：`isGiant` 为裁剪矩形面积 `≥50%` 屏；`isOversizedAncestor` 为 `oldArea > 0` 且 `area >= oldArea*4`，且是某个非巨型且（`overlap > 0` 或 `semScore > 0`）候选的严格公开祖先。
- **4 组分层回退**（在至多 `16` 次干跑截断前，按序尝试直到某组产出至少 1 个 `executable=true` 候选）：① 前景非巨型非包裹祖先；② 仅组 1 无产物时的前景巨型/包裹容器；③ 仅组 1+2 无产物时的其余非巨型非包裹祖先；④ 前 3 组均无产物时的其余容器。
- **确定性排序键**（`sort.SliceStable`，组内统一）：① `inForegroundWindow`（`true` 在前）；② `semScore` 降序；③ `region` 非空时：`oldArea>0` 按 `iouPermille`（交集面积 ×1000 / 并集面积）降序，`oldArea==0`（坐标请求）按 `overlap>0` 在前；④ `oldArea>0` 时 `sizeMatch`（较小面积×4 ≥ 较大面积，`true` 在前）；⑤ `region` 非空时距原目标中心距离升序（`overlap==0` 也保留）；⑥ `readable`（`true` 在前）；⑦ `area` 升序；⑧ 公开遍历序 `order` 升序。
- **收集中断**：收集自身遇到 `ctx.Err() != nil` 时立即中止并返回空候选，不阻塞错误返回。

</details>

<details>
<summary>展开查看：Tier 1–5 双向匹配、坐标证明兜底与 E1/E2/E3 抗重建详情</summary>

1. **Tier 1–5 匹配阶梯**（祖先链遇合成显示根即终止；每 Tier 要求双向唯一，多候选一般立即拒绝，仅 Tier 2/3 对无自有文本/描述的非叶点击/输入目标出现歧义时直接跳过余下层进 Tier 5）：
   - **Tier 1**：bounds 相同 + L1 祖先链（不比祖先 bounds/Focused/Selected）；
   - **Tier 2**：L1 相同 + 微移（重叠率 ≥0.50、尺寸/中心/屏内校验）；
   - **Tier 3**：去噪后透明层 L2 祖先链（忽略非目标祖先 `Text`/`Description`/`Checked`、要求非根强锚点）+ 重叠率 ≥0.60；
   - **Tier 4**：Tier 1–3 全零候选且祖先链失配时进入；要求同显示、结构无冲突、双向面积覆盖 ≥80%、尺寸差 ≤`max(8, 较大边/5)`、中心位移 ≤`max(16, 较大边/4)`，加 E1（自身非空文案/描述等）/ E2（全树双向唯一非占位资源）/ E3（有界 64 后代子树可读文案多重集或数字骨架守恒；`subtreeSkeletonMatch` 按 Unicode `unicode.IsDigit`/`unicode.IsSpace` 判定纯数字 token，剔除纯数字 token 后比较非空骨架多重集全等，不要求存在无数字精确锚点；纯数字替换 `10→11`、业务词翻转与列表卡标题变化仍拒绝）；
   - **Tier 5**：要求同水平带（左右边差 ≤`max(8, 最大宽/50)`、宽高差 ≤`max(8, 最大边/5)`）+ L1 或去噪 L2 含强锚点 + E1/E2/E3（`scroll` 的 E3 为共享文案或同非占位资源且面积覆盖 ≥85%；`bubble_colocated` 两侧任一进 Tier 5 另校验双节点纵向共同位移 `|ΔY1−ΔY2| ≤ max(16, maxH/4)`）。Tier 4/5 点击与输入落点还须按当前绑定作用域通过全树遮挡证明，各绑定使用上述同级豁免与被动后代透传规则。
2. **坐标重验**：普通坐标按上述窗口级边界，坐标 scroll 保留选定容器身份与同级轨迹。裸 `swipe` 核对显示、前台包与任务及起点窗口，不匹配起点节点集合。同窗节点增减、换层、文案或几何变化不阻止派发。起终点须在屏内，按原坐标和有效时长派发，不重锚，不检查整段轨迹的窗口遮挡。
3. **E3 数字骨架与严格提交匹配**：`subtreeSkeletonMatch` 用 `unicode.IsDigit`/`unicode.IsSpace` 判定纯数字 token，`numericSkeleton` 将每段连续 Unicode 数字折叠为 `#`，剔除纯数字 token 后保留 `sameReadableMultiset` 非空骨架多重集全等判定，不要求存在不含数字的精确锚点；纯数字替换（如 `10`→`11`）、业务词翻转与列表卡标题替换仍拒绝。写后提交 `matchKeyboardShiftedSubmitNode` 使用 `actMatchTapLikeExact`，保持精确多重集不变。

</details>

### 复合 `text` 阶段、`text_input` 与结果分层

- **完整结果分支**：

| `outcome` | 触发条件与附带字段 |
| --- | --- |
| **`executed`** | 动作已派发且有完成证据；在写入获接受（`accepted=true`）时可附 `text_readback_mismatch` / `text_readback_unavailable` 运行期 warning；携带 `submit` 需 `write=executed` 且 `submit=executed`（`submit="enter_key"` 后观察检测到单换行插入时保持 `executed` 并附 `text_enter_newline` warning）。附后观察（`scroll` 必带 `effect`；期间撤权且属设备/显示丢失时推荐 `status({})`，用户 STOP 为 `stop`，其余无后观察的 `executed_revoked` 省略 `recovery`）。动作后等待见 §6，等待结果不改变执行事实。请求了 `watch` 时另附 `act_watch`；其连拍与后观察各自失败都不改写 `executed`。 |
| **`partial`** | **仅复合 `text` 产生**：写入已确认、提交确定未派发（`dispatch.submit` 为 `not_attempted`/`not_dispatched`），且焦点/写入无未知派发。仅在 `stage=submit` 提交前安全复核或按钮重验失败时返回 `409 text_submit_not_executed`、`text_input:{write:executed,submit:not_executed}`（保留已记录的读回 warning）；在原会话活动且交付成功时附新 `ready observation`（首响返回消息型 `check` 核验既有文本；重放/冻结/交付失败且无实时阻塞时推荐 `observe({"reference":"P…"})`，否则消息型 `check`）。撤权改返回 `control_revoked`。 |
| **`not_executed`** | 未派发（静态拒绝、重验失败、撤权等）。附 `error`、按规则投影的 `recovery`；重验交付带 `observation`；已认领且携带 `submit` 的 `text` 带初始或最后 `text_input`。 |
| **`uncertain`** | 认领后动作结果无法确认。保留 `error`、各阶段事实及 `scroll` 的 `effect=unknown`。八种动作首次响应均尝试交付新 `ready O`，成功且无实时阻塞时给消息型 `check` 核验效果（`text` 细分写入/提交/聚焦提示），无新 `O` 或重放时按下文恢复。 |

**认领后的 uncertain 后观察。** 原 O 退休。原工作仍有效且输入调用已返回时，在同一工作位采集，不重发输入，不启动连拍或条件等待。已证实结束的输入沿用常规动作判稳，聚焦失败用 `Act`，控件拒写用 `ActTextWrite`。未证实结束时附 `action_completion_unknown`，即使界面稳定，原命令仍可能迟到生效。警告与观察成功无关，终态查询及重放保留警告。

保守档从设备调用返回起算，采样起点间隔至少 200ms，末帧起点至少 800ms 且连续三帧可比、无过渡且摘要一致才标稳。临时不可读打断连续性但继续采集。近空续采和附图刷新共用 2500ms、最多 13 次尝试，均须满足同一判据。耗尽时仍交付最近合法可操作帧，保留采集时间，未稳时至少两帧报 `unstable`，不足两帧报 `unknown`。附图失败可交付带缺图说明的合法树。无合法树、工作过期或撤权不交付，禁止发布迟到帧。

无新 `O`、重复 `P` 与终态 `status(P)` 在原会话活动且无实时阻塞时推荐 `observe({"reference":"P…"})`（附核验提示），实时会话/设备/账本/忙碌条件优先；无法安全推荐观察时退回消息型 `check`。重复请求和查询不附观察。不满足认领条件的静态错误（含 `422 text_target_uncertain`）不走此路径。

- **`text_input`**：仅携带 `submit` 的已认领请求发布，固定只含 `write` 与 `submit` 两个必填字段；合法组合为 `(not_executed,not_executed)`、`(uncertain,not_executed)`、`(executed,not_executed)`、`(executed,uncertain)`、`(executed,executed)`。省略 `submit` 的纯写入请求永远省略整个对象。`selection_restore` 已废除，响应解码拒绝该成员。
- **`text` 阶段性 `error.details`**（认领前静态拒绝与派发后失败携带，重验 `409 target_changed` 不携带此组）：包含 `stage`（`target`/`focus`/`write`/`verify`/`submit`）、`reason`、`dispatch`（固定只含 `focus`、`write`、`submit` 三键，各项取 `not_attempted`/`not_dispatched`/`dispatched`/`unknown`）与可选 `candidate_count`（无可靠计数时省略，`target_not_editable` 有合法输入框候选时另附 `candidates`）。

| `stage` | `reason` | 错误码 / HTTP | 含义 |
| --- | --- | --- | --- |
| `target` | `target_not_editable` | `text_target_uncertain` / 422 | 非直接合法框且定向绑定未命中；各原语均为 `not_attempted`（有候选附 `candidates`） |
| `target` | `target_protected` | `text_target_uncertain` / 422 | 受保护输入直接拒绝（无恢复、无候选） |
| `focus` | `focus_unconfirmed` | `text_target_uncertain` / 409 或 `action_result_uncertain` / 504 | 终止回执后 `afterTap` 绑定失败用前者；回执未知或报错用后者。已终止用 `Act`，回执未知用保守档 |
| `focus` | `focus_not_sent` | `device_unavailable` / 503 | 聚焦确定未派发 |
| `write` | `no_unique_target` | `text_target_uncertain` / 409 | 写入时候选不唯一；`dispatch.write=not_dispatched` |
| `write` | `dispatch_not_sent` | `device_unavailable` / 503 | 写入确定未派发 |
| `write` | `write_rejected` | `text_result_uncertain` / 409 | `CandidateCount==1 && Issued && !Accepted`（控件拒写）；0 次读回轮询、无读回 warning、`candidate_count=1`、`outcome=uncertain`；活动会话且未超时时经 `ActTextWrite` 档判稳交付新 `ready O`（首响交付成功给消息型 `check`，无新 `O`/重放/`status(P)` 且无阻塞时推荐 `observe({"reference":"P…"})`，STOP 返回 `control_revoked` 且不附 `candidate_count`） |
| `write` | `receipt_unknown` / `rpc_result_invalid` | `text_result_uncertain` / 409 | 回执未知或畸形 |
| `verify` | `deadline_exceeded` | `text_result_uncertain` / 409 | 活会话工作预算耗尽的写后验证；`outcome=uncertain` |
| `submit` | `submit_target_unconfirmed` / `submit_context_unconfirmed` / `submit_disabled` / `submit_scope_blocked` / `submit_not_sent` | `text_submit_not_executed` / 409 | 写入已确认而提交确定未派发；整体 `partial` |
| `submit` | `submit_unconfirmed` | `action_result_uncertain` / 504 | 提交已派发但回执未知；整体 `uncertain` |
| 任一记录环节 | `authorization_revoked` / `deadline_exceeded` | `control_revoked`、`text_submit_not_executed` 或 `text_result_uncertain` / 409 | 撤权用 `control_revoked`（不附 `candidate_count`）。原会话有效而工作到期用 `deadline_exceeded`：`partial` 保留当前阶段并对应 `text_submit_not_executed`；写后验证未确认对应 `text_result_uncertain`；`focus_unconfirmed` 交付期间到期保持 `text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`）；`write_rejected` 交付期间到期保持 `text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`）；聚焦轮询期间到期返回 `text_result_uncertain`（`stage=focus`、`reason=deadline_exceeded`） |

<details>
<summary>展开查看输入框绑定、全文取证、拒写交付、读回降级提交与换行检测</summary>

1. **先绑定编辑器，再比较文字**。保留静态保护、目标子树、安全落点与认领后新帧重验。以实际授权的可编辑节点（含委托子框）为准。在同一连接代次、显示代次、前台任务、包和有效窗口内，Android 原生来源须唯一匹配，仍核对类、来源属性、可见、启用、可编辑和非密码条件。资源名重复也可凭来源区分，聚焦后同源边界可移动或缩短。来源冲突、多解、失效、换代或焦点转到其他来源时停止，不改按几何找框或改用坐标。写入阶段同屏其他 `Editable && Focused` 节点不再否决绑定；绑定成功后在该帧中检测冲突并记录 `text_focus_conflict`（`stage=focus`、`reason=multiple_focused_editors`），可按原 `O` 唯一映射附 `refs`，无法唯一映射则省略 `refs`。
2. **聚焦与 `focus_unconfirmed` 交付**。仅已聚焦且完整绑定成功的 ref 可跳过点击。其余路径最多安全点击一次，随后最多只读复查 3 次（首帧立即，后续退避 `60ms`、`120ms`，总上限 `1200ms`）。坐标输入先唯一绑定覆盖原点击点的安全焦点框；仅当覆盖该点的可编辑节点已持焦却仍绑定失败时才早停，同屏他处残留焦点不得打断轮询。写入前确认焦点仍在绑定框上。
   - 聚焦点击获得终止回执但绑定失败时返回 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`dispatch.focus=dispatched`、`write/submit=not_attempted`），不写入。在能力允许时以点击返回时刻锚定 `Act` 档判稳采集一次，成功发布当前会话的新 `ready O` 时首次响应附带该 `observation` 并给消息型 `check`；交付失败、重复 `P` 或 `status(P)` 不附带 `observation`，活动会话无阻塞时推荐 `observe({"reference":"P…"})`（否则消息型 `check`）；期间 STOP/撤权返回 `409 control_revoked`（`stage=focus`、`reason=authorization_revoked`）且不发布迟到观察。聚焦点击回执未知/报错的 `504 action_result_uncertain` 按回执分档判稳并尝试交付（回执未知时 `dispatch.focus=unknown`，已终止但命令报错时为 `dispatched`）。
3. **全文覆盖、拒写交付与轻量读回**。同一 P 最多写一次。只有唯一目标、`issued=true`、回执完整且授权仍有效才进入结果判定。
   - **控件拒写（`accepted=false`）**：`CandidateCount==1 && Issued && !Accepted` 在原生来源与遗留 `u2.jar` 路径下均跳过读回轮询（`GetTextOnDisplay` 调用次数为 `0`），绝不判为吻合、绝不进入提交。统一返回 `409 text_result_uncertain`、`outcome=uncertain`、`details={stage:"write", reason:"write_rejected", dispatch:{focus:"not_attempted"|"dispatched", write:"dispatched", submit:"not_attempted"}, candidate_count:1}`（携带 `submit` 时另附 `text_input:{write:"uncertain",submit:"not_executed"}`，纯写省略），无读回 warning。在原会话有效且未超时时以写入返回时刻锚定 `ActTextWrite` 档判稳采集一次：首次交付新 `ready O` 成功时给消息型 `check`；交付失败（含 `image=true` 失败占位观察）、重放或 `status(P)` 丢弃观察，活动会话无阻塞时推荐 `observe({"reference":"P…"})`（否则消息型 `check`）；交付期间 STOP/撤权返回 `409 control_revoked`（`stage=write`、`reason=authorization_revoked`，不附 `candidate_count`）；活会话仅工作预算耗尽时保留 `write_rejected` 与 `candidate_count=1`。
   - **写入获接受（`accepted=true`）**：Android 原生来源写前严格校验节点可刷新、非密码、同窗、同包、同类名、同来源对象、聚焦、可编辑、启用、可见及窗口和屏幕几何。写后与轮询仅校验可刷新、非密码、同窗、同包、连接与显示代次及同一来源对象，采样 `value`、`hintMatchesText`、`focused`。正在显示提示或 `getText()==null` 时，私有读回值归为空串。
   - 吻合条件为 `writeAccepted && value != nil && (*value == expected || (expected == "" && hintMatchesText))`。仅获接受的清空请求可用 `hintMatchesText` 确认清空。轮询复用写入回执的 `accepted`。非空请求始终要求全文精确相等。
   - 不符时按请求和读回全文的 Unicode 码点数给出 `expected_len` 和 `actual_len`。原因按 `cleared_non_empty`、`suspected_decorated_prefix`、`whitespace_normalized`、`length_changed`、`content_changed` 的顺序取首个命中项。
   - `suspected_decorated_prefix` 仅用于获接受的非空原生来源写入。在本次写前严格刷新后、动作派发前，节点须有 `isShowingHintText()==true` 且 `getText()` 为可完整采样的非空串 D。写后同源读回须恰好等于 D 与请求全文的拼接，此时已退出提示态。逐字保留空白、大小写、标点、组合字符及重复前缀。D 可仅含空白，不使用 `getHintText()`、长度差或后缀猜测。D 缺失、超过 4096 码点或写前已有正文时沿用其余分类。该原因只解释差异，不剥离 D，也不改变公开 `value` 或 `state.value` 查询。
   - 即时读回不吻合时按 `40ms`、`80ms`、`150ms` 退避，最多只读轮询 3 次，总预算为完整回执后 `1000ms`。每次成功读回先评估吻合，再判断预算期限。后续吻合即丢弃暂存分类。来源零候选立即以 `node_stale` 结束，优先于早先不符。仅无来源遗留路径保留一次严格写后重绑定与补读。
   - 其余情形使用最近一次有值的不符样本（含空串）及其长度，后续读回不可用不覆盖这组证据。没有可用的不符样本时，`text_readback_unavailable` 的原因取 `node_stale`、`readback_timeout`（读取超时或验证预算耗尽且原工作未撤权）或 `readback_failed`（其他 RPC 错误、多候选或唯一候选缺值）。
4. **统一结算（`accepted=true`）**。轮询期间原工作撤权或工作期限耗尽时立即以 `OutcomeUncertain`（`control_revoked` 或 `text_result_uncertain(stage=verify, reason=deadline_exceeded)`）终止，绝不进入提交。其余情形无论读回是否吻合，均提交 `write=executed`（未吻合时同时记录 `text_readback_mismatch` 或 `text_readback_unavailable` warning）：省略 `submit` 时返回 `executed` 并后观察；携带 `submit` 时继续进入提交阶段（不再存在 `stage=verify` 的 `409 text_submit_not_executed` 出口）。
5. **提交前安全门禁**。仅 `accepted=true`、携带 `submit` 且写入已确认才进入，最多派发一次，永不重放。
   - **`submit="n..."`**：保留新鲜帧采集、显示代次/几何校验、前台任务一致校验与按钮重验（最多 2 帧 / `150ms`）；不再对输入框执行二次 `GetTextOnDisplay` 读回校验。按钮重验通过即派发一次点击（不受输入焦点冲突影响）；按钮失效/禁用/被遮挡或前台变化返回 `partial`（`409 text_submit_not_executed`、`stage=submit`、原 `submit_*` 原因 + 新 `ready O` + 已记录的读回 warning），绝不补发 `ENTER`。
   - **`submit="enter_key"`**：保留前台任务核对与一次只读 `GetTextOnDisplay` 存活/持焦核对，去掉内容全等阻断。原生来源路径要求 `readErr==nil && CandidateCount==1 && focused==true`；无来源遗留路径要求 `readErr==nil && CandidateCount==1`（零候选保留一次写后重绑并回写绑定状态，具备唯一稳定锚点时允许忽略文本相等按锚点+安全焦点+兼容几何重绑，无锚点框仍保持全文唯一约束）。若聚焦帧已记录 `text_focus_conflict`，派发 `ENTER` 前另采一帧新树复核同源/重绑目标仍安全聚焦且冲突已消退；门禁失败返回 `partial`（`stage=submit`、`submit_target_unconfirmed` / `submit_context_unconfirmed` + 新 `ready O` + 已记录 warning）。若验证阶段已吻合而本次预提交读回不符或缺失（遗留路径 `Value==nil`），则对称补记 `stage=verify` 的 `text_readback_mismatch` 或 `text_readback_unavailable(reason=readback_failed)` warning（保证同一响应绝不同时出现两种读回 warning）。
6. **`enter_key` 后观察换行插入检测**。仅 `submit="enter_key"`、`outcome=executed` 且后观察成功（同显示、同前台任务）时，零额外 RPC 在后观察原始树中唯一定位本次写入的非密码输入框（原生路径按同源节点；遗留路径仅在写前写后均具唯一稳定锚点且几何兼容或竖向扩高时定位）。基线取提交前读取值（缺失且验证吻合时退回请求文本），仅当后观察值相较基线恰好插入单个 `\n`（长度差 `1`）或 `\r\n`（长度差 `2`）时判定命中：保持 `outcome=executed` 与 `text_input={write:"executed",submit:"executed"}` 不变，追加 `warning(code="text_enter_newline", stage="submit", reason="newline_inserted")`（无长度、无 `refs`）。
7. **边界**。已移除反射无障碍事件监听与主动 `ACTION_SET_SELECTION` 光标探测/恢复，`selection_restore*`、`dispatch.move`、`dispatch.restore` 均不再出现。确认仅针对取证时刻，应用可能在复核与派发之间或之后改写、截断或归一化文本；公开树仍反映无障碍展示值，不回填请求原文。STOP 不等待设备，已派发 Android 命令不保证撤回；撤权后迟到候选不得发布。

</details>
---

## 7. `POST /api/end`

```json
{"reference":"P1"}
```

```json
{"reference":"P1","allow_borrowed":true}
```

`reference` 必填（`O` 或 `P`，定位所属原会话）。`allow_borrowed` 为可选布尔，省略默认 `false`；显式 `null`、非布尔、未知键、重复键与大小写变体一律 `422 invalid_request`。默认调用通过借入保护后立即撤权并启动独立收尾（不阻塞等待设备或刷盘）；下面的响应示例是成功放行的情形：

```json
{"operation_id":"P5","outcome":"executed","target_reference":"P1",
 "session":{"origin":"P1","state":"ended","mode":"virtual","agent":"local-agent","started_at":"…","ended_at":"…","reason":"client_end"},
 "cleanup":{"state":"pending","execution":"confirmed","tasks":"pending","recents":"pending","display":"pending"},
 "recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":"P5","wait_ms":5000}}}}
```

- **借入保护**：活动虚拟会话仍有未交还的 `borrowed` 任务且 `allow_borrowed=false` 时，纯内存瞬间返回 `409 end_refused_borrowed`（`outcome=not_executed`、`phase=admission`、`session` 为当前 `active` 视图、`cleanup` 省略、`recovery` 为 `user`、`error.details.task_ids` 为升序任务 ID、`error.details.retry_parameter="allow_borrowed"`）。该拒绝不撤销会话、不退役 `O`、不启动收尾、不写盘、不等待设备，`O` 保持可用；调用方可先 `app.handoff` 归还后以**新 `P`** 重调默认 `end`，或改传 `allow_borrowed=true` 并以**新 `P`** 调用（原 `P` 只会重放拒绝）。
- **放行与清理边界**：`allow_borrowed=true`、会话已结束（重复 `end` 观测收尾进度）或主屏会话均不拦截，立即按既有语义撤权。`allow_borrowed=true` 允许异步收尾移除仍在私屏、通过清理校验的借入任务；需要保留时先 `handoff` 交还主屏。租约到期、STOP、App 实例变化、断连、丢屏、服务退出与 MCP 请求取消自动发出的 `end(P)` 均不走该门禁（取消包装固定传 `allow_borrowed=true`）。
- **重放**：被 `end_refused_borrowed` 拒绝的 `P` 在 `status(P)` 与重复 `P` 中始终不携带 `cleanup`；另一 `P` 稍后结束会话产生的收尾快照不得混入该记录。
- 重复 `end` 返回同一收尾进度，不建第二条链；已结束且无资源会话返回 `cleanup.state=complete` 并省略 `recovery`；`unconfirmed` 不再暗示继续轮询可推进（借入拒绝的原 `P` 例外，见上）。正常显式 `end` 成功不受自身触发撤权的 `stop` 覆盖。
- 对有正面未接纳证据的 `P`：`request_closed=true`、`session=null`、`cleanup` 全为 `not_applicable`、省略 `recovery`；对无法定位或无未接纳证明的 `P`：`409 operation_unknown`、`phase=reference_unknown`、`outcome=uncertain`、`request_closed=true`、`session=null`，`recovery` 为消息型 `check`（仅封闭该 `P` 未来接纳，不结束其他会话）。
- 虚拟屏显示（同一传输代次双次缺席 + CREATE 终结证据）与任务/recents 分开结算，互不阻塞。

---

## 8. `POST /v1/control/sync`

可选顶层对象 [`install`](control-protocol.md#安装预留) 只用于申请和释放安装预留。请求携带该对象时，成功响应返回同序号的 `install` 回执。更新检查和后台下载不改变普通心跳。

控制 App 自适应心跳同步接口（常规 1000ms，虚拟屏预览可见且活跃时 250ms），完整请求/响应示例及规则见 **[控制端协议 §2](control-protocol.md#2-心跳控制同步)**。核心要点：
- 必填（App 必发）：`contract_version`（必须 `"81"`）、`app_instance_id`、`selected_mode`、`mode_generation`、`input_generation`；App 应发 `app_version`/`mode_ready`/`stop_ready`/`notifications_enabled`/`background_running`，可选 `install`/`power_interactive`/`keyguard_locked`/`primary_display`/`display`/`display_lost`/`command_results`/`stop_pending`/`message_acks`/`utc_offset_minutes`（空闲校准，见控制端协议）。虚拟屏预览可见时带 `preview_visible_since_ms`，同代已有源帧时另带 `preview_frame_ms`。`input_generation` 为 App 本地输入授权代次 UUID，服务按 App 实例保存并在工作接纳时冻结；显式 `null`/空串或非 UUID 拒绝该拍，省略时该实例的坐标手势不可用（`503 device_unavailable`）。
- 响应返回 `contract_version`、`service_instance_id`、`control`（单调 `revision`、`availability`、`session`、`work`、`last_work`、`cleanup`）、`commands`（每拍 ≤1 条显示命令）、`messages`（每拍 ≤8 条 / 32 KiB 标题与正文 UTF-8 字节合计）、`preview_hud`（必填受控数组，最多 8 条虚拟屏预览画布操作轨迹，空时为 `[]`，不影响 `control.revision`）、仅在匹配有效可见虚拟屏时返回的 `preview_content` 与条件性 `stop`、`install` 确认。[预览画布的内容状态](control-protocol.md#预览画布的内容状态)与 `preview_hud` 均不改变 `/api/*` 请求、响应字段或 MCP 工具目录。

---

## 9. `POST /v1/control/stop`

最小独立 STOP 接口，**不校验普通 `contract_version`**，具体协议与确认状态（`revoked`/`recorded`/`duplicate`）见 **[控制端协议 §4](control-protocol.md#4-独立-stop)**。

---

## 10. `GET /health`

无认证探活端点，仅表明进程可应答（不代表设备就绪或准入开放）：

```json
{"status":"ok","contract_version":"81","service_instance_id":"…","release_version":"0.112.0"}
```

---

## 11. 数据对象

### Screen / Foreground

```json
"screen": {"width":1080,"height":2400,"rotation":0,"display_id":115}
"foreground": {"state":"present","package":"com.example","task_id":12}
"foreground": {"state":"unknown","reason":"display_section_missing"}
"foreground": {"state":"none"}
```

- `screen.display_id`：虚拟屏会话 `>0`，主屏会话 `0`（用于受管 `shell` 的 `input -d <display_id>`）；旧服务缺席时不可误作 `0`。
- **坐标基准**：`tap`/`long_press`/`text`/`scroll`/`swipe`/`double_tap`/`pinch` 的 `{x,y}` 均为 `O.screen` 的原始像素网格；二维坐标原点在屏幕左上角，`x` 向右、`y` 向下。用图取点时按 [§5.1](#51-post-apisnap) 从 JPEG 分轴回投到 `crop`，全屏图按整屏回投，不得直接使用连拍分镜的格子或编号像素。
- `foreground`：`present` 时 `package` 可省略、`task_id` 可 `null`；`unknown` 带 `reason`；`none` 表示无前台应用。

### Observation 与 Quality

```json
{"status":"complete","id":"O3","origin":"P1","revision":3,"captured_at":"…","actionable_until":"…",
 "quality":{"state":"unstable","samples":4,"stop_reason":"max_samples"},
 "screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},
 "foreground":{"state":"present","package":"com.example","task_id":12},
 "tree_change":"unchanged","visual_change":"major",
 "tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",
   "root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}}
```

- **固定编码顺序**：`status`、`id`、`origin`、`revision`、`captured_at`、`actionable_until`、`quality`、`screen`、`foreground`、`tree_change`、`visual_change`、`tree`、`missing`、`image`、`error`。
- **`quality`**：出现时固定 `state`（`stable`/`unstable`/`unknown`）、`samples`（有效可比帧数；`observe`/重验交付为 `0`，启用近空条件续采的默认档位上限为 `app.open` 无图 `≤12`、结束未知的 `act` 含刷新合计 ≤13、普通 `act` 无图 `≤10`/有图刷新 `≤11`、`scroll`/`swipe` 无图 `≤9`/有图刷新 `≤10`、`text(省略 submit)` 与轻量编辑键无图 `≤7`/有图刷新 `≤8`，其余默认档位为 `start` `≤4`、`app.claim`/`app.handoff`/`app.close`/`app.kill` `≤5`）、`stop_reason`（`stable`/`max_samples`/`budget`/`unreadable`/`not_sampled`/`condition`/`timeout`）。`quality` 仅材料事实，不限制后续动作授权（`complete+unstable` 与 `partial+stable` 均合法）。动作后等待与独立等待采用 §14 的质量规则。普通 `scroll`/`swipe` 的 `stable` 可由连续两帧全等或连续三帧位移证据取得；后者只在唯一视口、同轴刚性平移、近期减速与连续几何余量均成立时使用。
- **`tree_change`** 在 `act` 完整执行并发布后观察树时比较动作前后公开树与前景、屏幕语境，含 `act.wait_for` 选中的终帧。可取 `unchanged`（紧凑树与完整树均同）、`detail_only`（紧凑树同但完整树不同）、`matched_base`（内容或语境有变但差分零差异命中历史基线；不是“未生效”）。常规变化输出非空差分/full 时省略。
- **`visual_change`** 可选。仅在 `act` 完整执行并发布后观察树（含 `act.wait_for` 终帧）、前台与屏幕几何相同，且满足以下任一条件时比较画面。紧凑树相同，或仅有极小被动文本变化，或操作为 `pinch` / `double_tap`。纯写入 `text`（省略 `submit`）和最终命中 `matched_base` 的观察一律省略。若虚屏渲染器在动作前明确确认当前代次尚未消费首帧且无消费错误，也省略 `visual_change`。本次不为比较补抓截图，不影响请求的附图或连拍。请求图片失败但树有效仍可比较。
  - `unchanged` 表示样本差异未达显著阈值，`minor` 和 `major` 表示较小和较大的有效变化面积。`unknown` 表示符合比较条件但样本不可靠，省略表示没有提供比较结果。
  - 两个字段都不接受空串或 `null`，无树时均省略。观察对象本层禁止 `visual` 和 `hint`。节点行的 `hint` 只表示控件提示文字。
  - 树相对于动作认领的 O（或所选历史基线），像素取自动作附近的两个时点。播放和动画可独立造成 `major`，细线和微小变化也可能漏检。两者均不证明动作成败。

<details>
<summary>画面比较范围和分级</summary>

1. 展开历史链并忽略 Ref。极小文本变化要求紧凑树同构，仅 1–2 个非 Context、无动作的文本叶 Label 改变。按各帧自己的 Ref 唯一定位完整树叶，前后裁屏面积均须大于零且小于屏幕的 5%。文字区域照常计分。
2. 长边至多 160 像素的同源 RGB 样本须匹配显示身份、实际宽高、旋转和缩略尺寸。进入比较后，缺帧、超时、不可比或两帧各至少 99.5% 的像素三通道均不超过 2 时返回 `unknown`。同一可信渲染帧也要经过黑屏检查。
3. 每个像素取最大通道绝对差 `d`。全图 `N` 个像素，令 `R = sum(clamp(d - 10, 0, 22)) / (22 × N)`。低于 0.4% 为 `unchanged`，从 0.4% 至不足 10% 为 `minor`，达到 10% 为 `major`。

</details>

### Result 与 Effect

```json
{"operation_id":"P7","operation_state":"finished","outcome":"executed",
 "phase":"finished","effect":{"state":"observed"}}
```

`effect`（成员 `state`：`observed`/`not_observed`/`unknown`）仅出现于首次 `scroll` 及保留原操作 `P` 视图且 `outcome=executed`/`uncertain` 时（`not_executed` 永不出，记录封闭/淘汰可省）。

| `effect.state` | 语义与成立边界（仅反映公开节点与源矩形事实，不证明业务结果或像素变化） |
| --- | --- |
| **`observed`** | 至少 2 个唯一匹配内容单元沿请求轴同向位移 ≥`4px`（屏幕位移与容器相对位移同满足）、单个主导内容单元同向位移 ≥`4px`，或同一容器内发生双向内容换血（不要求质量 `stable` 或容器四边不变） |
| **`not_observed`** | 仅当容器四边差 ≤`1px`、全部唯一锚点与静止重复件尺寸刚性、质量为 `stable`/`unstable`（真实采样 ≥2 帧）、前后单元各 ≥2 个全配对无剩余、唯一锚点+静止重复件 ≥2 对、孤立原地改字 ≤1 个且 ≤静止锚点 1/3、全部配对轴向中心位移 ≤`1px` 时成立 |
| **`unknown`** | 无后树、后观察失败/撤销、容器失配、样本不足、未解释变形、换血不足或方向冲突（不代表“未移动”） |

<details>
<summary>展开查看：effect 容器条件、四步隔离配对与正/负证据数学判据</summary>

1. **容器匹配**：先按完整内容键+祖先内容键链匹配，零命中再按结构键（包/类/resource）+结构祖先链并要求请求轴重叠 ≥50%、正交边差 ≤`max(8, min/50)`（整数除法）。最终守卫：纵向左右边、横向上下边差 ≤`1px` 且有正面积交集。
2. **内容单元与四步隔离配对**：取容器子树内非 `context`/`root`/`input`/未受保护、有非空 `label`/`resource`、裁入容器正面积的叶子节点。配对顺序：① 唯一锚点（双端各现一次）；② 静止重复件（四边差 ≤`1px` 尺寸刚性，0px 优先）；③ 孤立原地改字（前两步合计 ≥3 对、双端各剩 1 个同结构同角色同交互且 `1px` 刚性）；④ 其余做多重集统计得到双向净换血。
3. **正证据详情**：
   - 可见矩形路径（宽高差 ≤`1px` 且双帧请求轴两端距视口边缘 `>1px`）或源矩形路径（双侧有 `RawBounds` 且刚性；容器不变时 ≥1 侧裁剪即可，否则双侧均须裁剪）；需 ≥2 个可测单元、≥2 个同向（`down`/`right` 为负，`up`/`left` 为正，位移 ≥`4px`）且占“可测 + 非边缘变形”比例 ≥75%。
   - 单主导单元：仅 1 个唯一锚点、无静止重复/改字/变形/双向换血、该单元同向 ≥`4px` 且满足单侧裁剪或前帧源轴长 ≥ 容器轴长一半。
   - 换血路径：双侧净换血各 ≥1 且（各 ≥2 且总换血占非静止重复槽位 >40%；或无任何唯一锚点/静止重复/改字且双端全为换血）。
4. **日志诊断原因顺序**：`container_changed`、`size_changed`、`incomplete_coverage`、`unstable_post_frame`、`insufficient_anchors`、`ambiguous_motion`。

</details>

### `act_watch` 与 `act` 连拍

请求 `watch` 的 `act` 在终态结果中新增 `act_watch`（位于 `watch` 后、`notification` 前）：

```json
{"status":"complete","capture_start_after_action_ms":120,"capture_to_observation_ms":1850,
 "summary":{"fps":1,"requested_frames":6,"captured_frames":6,"dropped_frames":0,
  "cols":3,"rows":2,"elapsed_ms":5400,"frame_offsets_ms":[0,1000,2000,3000,4000,5000]}}
{"status":"failed","capture_start_after_action_ms":95,
 "error":{"code":"image_capture_failed","message":"连续观察未取得足够画面"}}
{"status":"not_started"}
```

- `status` 为闭集 `complete`/`failed`/`not_started`；`complete` 携带与独立 `watch` 同形的 `summary`，首次有效交付同时携带顶层只读 `image`；`failed` 携带一个有界 `error`；`not_started` 由动作自身结果解释。
- `capture_start_after_action_ms` 为动作确认至首个计划拍的单调耗时；`capture_to_observation_ms` 为采样循环退出至最终树发布或树失败确定。均只在对应区间实际发生时出现。
- **采样与预算**：动作获得完整执行证据后单独接纳采样阶段（撤权若发生在确认与接纳之间，保留 `executed + not_started`）。子期限取 `min(动作确认时间 + 计划跨度 + WatchWorkReserve, 原 act 工作截止 − 10s)`，`WatchWorkReserve` 复用独立 `watch` 的默认 15s；动作默认总工作期限 50s。首帧探测与网格准备后按实际采样起点重查末拍，排不下即报告连拍失败并转后观察。至少 2 张有效帧才形成 JPEG；采样结束后照常执行后观察。
- **提交与冻结**：分镜候选形成后可在子期限之后、原工作期限之前交付；最终提交复核原会话、工作拥有者、原工作期限、撤权与末张帧图龄（`CaptureMaxAge=15s`）。显示 ID、代次与几何在首次探测、采样循环和末次 SFID 确认时复核，最终树按原显示绑定门禁发布。STOP、`end` 或原工作期限先到时，已接纳但未合法提交的连拍为 `failed`（撤权为 `control_revoked`，活动会话仅工作期限到期为 `image_capture_failed`），未接纳为 `not_started`。完整动作已确认且会话仍有效、仅原工作期限到期时，组合调用冻结为 `outcome=executed`、`phase=work_deadline`、无顶层 `error`、无图树，`act_watch.error.code=image_capture_failed`，`text_input` 一并保留；首次冻结响应、重复 `P` 与 `status(P)` 投影一致（HTTP 200），活动会话使用 `observe(P)` 恢复。
- **交付与重放**：`watch` 与 `image=true` 互斥；HTTP 组合交付预留现有分镜 `3 MiB` 加树 `256 KiB`（受 4 MiB/2 槽总限）。首次成功响应可同时携带 `outcome=executed`、最终 `observation`（含 `status=failed`）与一张分镜；重复 `P` 与 `status(P)` 只回 `act_watch` 摘要，永不携带 `image`。树失败而分镜成功时 HTTP 为 `503`（`observation.status=failed`），客户端仍从同一响应解出分镜。

### Node

```json
{"ref":"n7","role":"button",
 "label":["确定"],"actions":["tap"],"enabled":false}
```

- **构造净化**：剔除空默认普通叶；公开可读 `label` 与输入框描述锚点先剔除闭集零宽与占位码点（`U+200B`/`U+200C`/`U+200D`/`U+2060`/`U+FEFF`/`U+FFFC`）并折叠连续空行为单换行，再去除首尾空白（含 `U+00A0`/`U+0085`/`U+3000` 等 Unicode 空白；`input.value` 与内部正常空行原样保留）。非可见必要祖先保留为 `context`（五态全未知、无动作授权）。
- **节点字段编码规则**：全集为 `ref`/`chain`、`role`、`bounds`、`label`、`actions`、`tap_confidence`、`enabled`、`focused`、`selected`、`checked`、`value`、`hint`、`protected`、`axis`、`resource`、`truncated`、`context`、`children`：

| 字段 | 编码规则 |
| --- | --- |
| `ref` / `chain` | 二选一；历史 `chain` 表示 ≥2 个连续共享字段无几何 ref 的展开链 |
| `role` | 必出，12 值闭集：`root`、`group`、`text`、`button`、`input`、`checkbox`、`radio`、`switch`、`toggle`、`scroll`、`image`、`view` |
| `bounds` | compact 仅 `root` 和 `scroll` 交付已知矩形 `[l,t,r,b]`，其余角色已知时省略此字段。detailed 对所有已知矩形都交付四元数组。两种视图的未知位置均为 `null` |
| `label`/`actions`/`children` | 空时省略；`actions` 取 `tap`/`long_press`/`text`/`swipe`（`scroll` 由 `act` 容器表达） |
| `tap_confidence` | 仅适用于自身 `actions` 含 `tap` 的节点。完整节点有点击且省略时为 `native`，其余值为 `declared` 或 `inferred`。完整节点不接受 `null` |
| `enabled` | 默认 `true`；已知 `false` 显式；未知 `null` |
| `focused`/`selected`/`protected`/`checked` | 默认 `false`（已知 `false` 省略，已知 `true` 显式，未知 `null`） |
| `value`/`hint`/`resource` | 未知省略（`null` 解码为未知）；compact 按文字证据省略非空短名，detailed 保留原公开节点的完整资源名 |
| `truncated` | 非可空布尔；仅 compact 有动作非 `input`/`context` 节点 `label` 段超 `250` 码点置 `true`（`detailed`/`root`/`context` 永不为 `true`） |
| `axis` | `x`/`y`/`both`（未知省略/`null`）；由服务对非 `context` 有几何 `role=scroll` 依次按固定单轴类、子项排布、分页器默认值投影 `x`/`y`（缺席不代表双向） |
| `context` | 仅 `true` 时输出 |

#### 装饰摘要

完整公开树与 compact 对同一原始父节点下连续、同包、同类、同窗口归属的合格文字叶按段分号。隐藏或未发布的项、包装节点、窗口已知性变化和任何不合格项都断段。每段只保留一个无动作 `text`，成员没有独立 ref。相同的业务短文本也可能折叠。

- 单个 ASCII 数字连续至少 20 项，从任意起点按模 10 一直递增或递减 1，可有不完整尾圈。标签为 `["数字 0-9","×100"]`（以 100 项为例）。整段不合格时保留每一项，不截取子段或改按同文处理。
- 其余净化后完全相同的文字，长度为 1–32 个 Unicode 码点且连续至少 8 项时，保留原文与十进制计数，如 `["GJ#MR7FJ","×52"]`。
- 摘要五项状态均为已知默认值，只有 `enabled` 为真。矩形取各成员屏内矩形的最小包围盒，任一未知则未知。compact 隐藏已知矩形，未知写 `null`。摘要不因祖先同文被裁去，不参与文字提升、卡片合并或父级资源命名。
- `inspect`、`wait_for` 和 `act.wait_for` 可分别匹配两段标签。同文原文精确查询每段命中一次，分开的两段可产生两个命中。数字不再逐位可查，包含匹配仍可命中范围或计数。详情只展示摘要。
- 直接对摘要执行 `tap`、`long_press` 或 `scroll` 返回 `422 unsupported_node_action`（点击与长按为 `target_missing_action`，滚动为 `not_scrollable`）。`text` 返回 `422 text_target_uncertain`（`target_not_editable`）。不冒泡、不借用其他控件的能力。

<details>
<summary>展开查看轴向、几何、卡片文字与资源名的投影规则</summary>

**轴向与几何。** 有几何、非 `context` 的 `scroll` 优先采用固定单轴类名。含 `HorizontalScrollView` 取 `x`，含 `ScrollView` 或 `ListView` 且不含 `Horizontal` 取 `y`（包括 `NestedScrollView`、`AbsListView`）。含 `ViewPager` 且含 `Vertical` 取 `y`，其余非 `ViewPager2` 的 `ViewPager` 取 `x`。

其余容器按公开布局判轴。取前 16 个非 `context`、正面积的直接子项，装饰摘要按原成员矩形采样。只有一个非滚动子项时可展开一层包装，分页器不展开。至少两项才能判轴。主轴中心跨度须 ≥24 px，中心跨度与相邻中心绝对位移之和须分别达到交轴对应值的 2 倍。所有项在交轴上须有正长度公共交集，主轴位移之和不得超过跨度的 1.25 倍。仅两项时，横排还要求容器宽 ≥ 高，竖排要求高 ≥ 宽。证据不足时 `ViewPager2` 默认显示 `x`，此默认值不作为直接容器引用和重叠规划的固定类名约束。其他未知轴省略。`scroll` 即使没有 `swipe`、与祖先同框或面积很小，也保留已知矩形。需要普通节点的位置时，用原 O 调用 `inspect`。

**精简顺序。** 先裁去可见短边 ≤4 px 的无字默认态普通 `view` 叶（可只带点击或长按），去掉 `input` 与 `value` 重复的单段标签。对有动作、非 `input`、非 `context` 的节点，每个超过 250 个 Unicode 码点的标签段只保留前 250 个码点，置 `truncated=true`，不加省略号。被动正文、`input.value` 和下述提升的文字保留全文。

孩子按原顺序递归投影。随后裁去五项状态均为已知默认值、无标注和资源名的非上下文被动图片叶，以及被祖先标签覆盖的纯被动文字叶（检查词边界）。对位置已知且不交付几何的匿名包装，投影后变空则清除，仍有孩子则按原顺序拍平。最后依次处理文字提升、资源短名提取和整树资源名省略。省略资源名不会触发第二次裁剪或提升。

仅在 `compact` 中，整树省略资源名的同一趟遍历自底向上折叠纯 `context` 分组（无几何、五态全未知、无自身内容和动作）。按精简后剩余的直接孩子计数，零个则移除分组，一个则由该孩子原位替代并保留其 `ref`，两个及以上保留分组及孩子顺序。折叠不再次触发文字提升或卡片合并。`detailed` 保留原有层级。

**文字提升。** 无自身标签、值、提示或轴的非上下文 `view` 有 `tap`，且至少有一个剩余孩子、所有剩余孩子都是纯被动文字叶时，父节点改为 `button`，按原顺序接收标签段并清空孩子。纯被动文字叶须有标签、已知但省略的位置和五项已知默认状态，且没有动作、值、提示、资源名或轴。

另有一种封面卡片能保留独立角按钮。以下条件须同时成立。

- 卡片与角按钮原本都是非上下文 `view`，只有原生 `tap`，无标签、值、提示、资源名或轴。五态均为已知默认值。角按钮在完整公开树中就是叶，也是卡片内唯一有动作的后代，露边时被裁去的其他动作也计入。
- 以卡片为根核对至多 32 个完整节点，含卡片。其余后代仅限匿名普通包装、可裁的无字被动图片叶和纯被动文字叶。精简后直接孩子只有该按钮与 2–4 个单段非空文字叶。文字 ref、标签和深度优先顺序与原树逐项相同。
- 卡片严格位于屏内，面积至多占屏幕的四分之一。每个节点的矩形面积为正，孩子都在原直接父框内。唯一封面图与卡片上、左、右边齐平，高度至少为卡片的一半且小于卡片高度。其他图片须在封面内。
- 按钮严格位于封面内，整个框落在左下或右下角区中。角区宽高分别为封面宽高的四分之一，向下取整。前 1–3 个文字叶完全位于封面内、角区外，末项是唯一的封面外标题，其上边 ≥ 封面底边，框高 ≥ 按钮高度。文字彼此及与按钮均无正面积交集，相切允许。
- 从按钮的直接父节点向上到按钮与封面的最近公共祖先之前，每层包装都没有文字后代。缺少任一证据就保留精简后的结构。

满足条件时，卡片改为 `button`，按原序逐段接收文字，仅保留角按钮的完整定义。父子各有自己的 ref、动作和等级。卡片名称无法说明无字子按钮的功能。用同一 O 的 `inspect` 可以查看原文字叶和矩形。保留角按钮的卡片仍为非叶，`snap(node)` 使用卡片自身矩形。

**资源名。** 原始 ID 最后一个 `/` 后的完整短名（无 `/` 则取全名）按 ASCII 忽略大小写包含 `obfuscated`（如 `obfuscated`、`0_resource_name_obfuscated`、`obfuscated_title`）时视为混淆占位 ID：完整树、compact 与详情都省略 `resource`，无字控件仍保留原动作；保号（公开与原始匹配键、历史补号）、装饰折叠、重复列表行点击推断、手势收敛内容判定、拒绝候选排序及动作复验/重锚/文本聚焦与写后绑定/严格截图的资源锚点均视同无有效资源名；原始采集字段与底层物理输入参数保持原值。其他已有非空资源名按 `:` 或 `/` 分段，从右侧取首个不全是 ASCII 数字的非空段。若全为数字段则取最后一段。整树精简完毕后，自下而上检查每个节点最终交付的各段 `label` 和 `hint`。任一段含 Unicode 字母且不含 Unicode 十进制数字，该节点就省去非空短名。除装饰摘要外，无自身动作的孩子可以把这种文字证据传给父级，有任一动作的节点在处理自己的短名后截断整条分支。其他兄弟分支独立判断。`value` 不参与，缺席与显式空串保持原状。

例如 `["9.0亿","宝藏"]` 可由第二段命名，单段 `"第3集"`、`"03:42"` 或 `"28"` 都保留短名。两层可点容器中，内层的被动文字“城市漫步”只能使内层省去短名。即使纯数字文字被提升为按钮标签，父级原有的短名仍会保留。

</details>

### 点击等级与输入

完整节点的点击证据按以下优先级确定。`actions` 是 JSON 的动作依据，仅凭角色不能断定动作。

| 等级 | 证据 | 正规完整节点示例 |
| --- | --- | --- |
| `native` | 系统报告可点击，即使动作列表为空也保留 | `{"ref":"n7","role":"button","actions":["tap"]}` |
| `declared` | 没有原生正证据，应用明确声明点击动作 | `{"ref":"n8","role":"button","actions":["tap"],"tap_confidence":"declared"}` |
| `inferred` | 两项直接证据明确为假，结构满足[组合规则](architecture.md#点击证据的生成与重验) | `{"ref":"n9","role":"view","actions":["tap"],"tap_confidence":"inferred"}` |
| 不适用 | 无自身 `tap`。根与纯上下文也没有等级 | `{"ref":"n10","role":"button","label":["说明"]}` |

完整定义接受与动作一致的显式 `native`，规范输出省略它。等级只说明节点自身点击的依据，无法预测业务效果，也不替代 `enabled`、遮挡或定位检查。它不适用于长按、写入和滑动。原生父级与声明子级分别保留，命中子级时不因父级等级而上移。三档都能成为直接、冒泡、共位及同视口委托的候选，不按等级消歧。compact 将文字并入无字按钮时保留外层的 ref 与点击等级，已知矩形仍省略。详细树中的被动文字不复制父级的点击。

普通 ref 点击在认领后用新帧重新定位并核对承接节点和相关锚点。唯一匹配后若等级、推断主规则或被动资格改变，按 `409 target_changed`、`reason=capability_changed` 零派发处理。原 O 已退休。即使两帧公开值都是 `inferred`，内部依据也可能改变。重锚不能绕过这项检查。写后 `submit="n..."` 同样核对原点击依据，复查耗尽而写入已确认、提交确定未派发时走 `partial` 规则。没有自动改用无障碍动作、补点或回退到 ENTER 的路径。

### Tree 与 Delta

每份差分都以 `base` 指定的完整 O 为准。只使用同契约、同会话、同目标显示及代次的原始 compact full。保留仍可能被引用的 full，分别还原每一份差分。缺失基线时用有效引用请求 `observe(full=true)`。输入始终使用当前可用的 ready O。

下例是 `O4821_72` 的 `observation.tree`。完整树的 `scope` 固定为 `reported_visible_with_context`。观察使用 `view=compact`，`inspect` 使用 `view=detailed`。

```json
{
  "format":"full","scope":"reported_visible_with_context","view":"compact",
  "root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400],"children":[
    {"ref":"n10","role":"group","label":["歌单"],"children":[
      {"ref":"n11","role":"button","label":["晨跑"],"actions":["tap"]},
      {"ref":"n12","role":"button","label":["阅读"],"actions":["tap"]},
      {"ref":"n13","role":"button","label":["旅行"],"actions":["tap"]},
      {"ref":"n14","role":"button","label":["睡前"],"actions":["tap"]},
      {"ref":"n15","role":"button","label":["通勤"],"actions":["tap"]},
      {"ref":"n16","role":"button","label":["午后"],"actions":["tap"]},
      {"ref":"n17","role":"button","label":["运动"],"actions":["tap"]}
    ]}
  ]}
}
```

`O4821_73` 的差分与 [MCP 树块示例](mcp.md#33-树块)表达同一棵树。

```json
{
  "format":"delta","base":"O4821_72","view":"compact",
  "updates":[
    {"ref":"n11","role":"button","label":["晨跑"],"actions":["tap"],"selected":true}
  ],
  "children":{
    "n10":[
      {"rest":true,"except":["n12","n13"]},
      {"ref":"n20","role":"group","label":["特别关注"],"children":[
        {"refs":["n12"]},
        {"ref":"n21","role":"button","label":["学习"],"actions":["tap"]}
      ]}
    ]
  }
}
```

还原后 `n10` 的直接孩子依次是 `n11 n14 n15 n16 n17 n20`。其中 `n11` 已选中，`n12` 移到 `n20` 下、排在 `n21` 前，`n13` 消失。若另一次观察的差分为 `{"format":"delta","base":"O4821_72","view":"compact"}`，就直接恢复原歌单，`n11` 未选中，`n12 n13` 都在原位，`n20 n21` 不存在。

**声明规则**

| 字段 | 还原方法 |
| --- | --- |
| `format`、`base`、`view` | 必填。分别为 `"delta"`、指定 full 的完整 O 和 `"compact"`。没有变化时仅交付这三项。 |
| `updates` | 可选非空数组，按 ref 数值严格递增。每项含 `ref`、`role`，完整替换已有节点自身字段，禁止 `children` 键。未列节点沿用自身字段。 |
| `children` | 可选非空对象。键为已有父 ref，值为最终有序直接孩子数组。缺席的父沿用原序列，`[]` 清空，`null` 非法。同一父可同时更新自身字段。 |
| `{"refs":["n12"]}` | 在当前位置依次接入一个或多个非根基线节点。相邻引用合写，单项也用数组。可在新父下接入旧孩子。 |
| `{"rest":true}` | 仅在已有父的列表里使用，每父至多一次。按原顺序展开该父剩余的基线直接孩子，排除本层所有 `refs` 点名的孩子，包括写在 `rest` 后面的。 |
| `{"rest":true,"except":["n12","n13"]}` | 再排除列出的原直接孩子。`except` 非空、无重复、与本层 `refs` 不相交。嵌套列表的引用不会自动排除外层孩子。 |
| 带 `ref`、`role` 的新节点 | 就地定义一次。可选 `children` 只含新定义与 `refs`，空时省略。新 ref 不能再被更新、引用、排除或另列父块。 |

**完整行的默认值。** 更新和新增节点均按 [Node](#node) 解码，省略字段恢复完整节点默认值。未写 `selected` 表示已知 `false`，未写 `enabled` 表示已知 `true`，未知布尔状态写 `null`。JSON 只在有动作时写 `actions`。有 `tap` 且省略等级即 `native`，无 `tap` 就没有等级。普通节点省略 `bounds` 表示位置已知，未知写 `null`。省略 `resource` 表示该行无短名，显式 `""` 保留。

**校验与恢复。** 对象键顺序无语义，规范编码按 ref 数值排列父块，列表严格保持目标次序。拒绝重复键、未知字段、非法 ref、差分中的 `chain`、非可空字段的 `null`、混合指令、空引用和空顶层集合。没有 `rest` 时只保留所列孩子。读取全部声明后从原根按最终边构图，原有分支若失去入边且未接回便消失。拒绝根被引用、双父、重复接入、循环、悬空引用、不可达的声明和同 ref 角色变化。失败时整份差分无效，原 full 不变。

**编号与基线。** 服务端先按上一棵发布树保号，并可从近期观察及合格 full 恢复短暂消失的叶节点。随后才选择交付形式，各份差分使用同一套当前编号。编号延续不保证业务对象相同，也不延长旧 O 的输入权限。若某节点在指定 full 中不存在，即便前一份差分已经给出它，当前差分仍须独立定义它。

**选择与变化。** 服务端按[基线池规则](architecture.md#fulldelta-与基线池)校验并比较 `tree v8` 正文字节，差分必须严格小于对应 full 的 80%。根 ref 或同 ref 的角色发生变化时淘汰该基线，所有候选都不合格则交付 full。空差分仅表示当前 compact 与指定 full 相同。同前景同屏幕下，若普通节点只有已知位置改变，或仅原资源名改变而两帧都省略该短名，`act` 可得到 `tree_change=detail_only`。空差分不能证明画面静止或动作无效。

### Image

```json
"image": {"captured_at":"…","width":461,"height":1024,"media_type":"image/jpeg"}
"image": {"read_only":true,"captured_at":"…","width":461,"height":1024,"media_type":"image/jpeg","screen":{"width":1080,"height":2400,"rotation":0,"display_id":115}}
"image": {"error":{"code":"image_capture_failed","message":"未能取得本次截图"}}
```

`media_type` 固定 `image/jpeg`；`read_only` 仅见于无新 `O` 的只读图或 `snap`/`watch`/`act(watch)` 顶层图（附 `screen`）；仅局部 `snap` 的顶层图带 `crop`（[§5.1](#51-post-apisnap)）。HTTP 载体为 `base64`，MCP 投影至 `ImageContent`。`watch` 与 `act(watch)` 顶层图为分镜拼图（长边 ≤`2048px`、质量 `75`、上限 `2 MiB`），单帧图仍为长边 ≤`1024px`、质量 `80`、上限 `512 KiB`。

### Session / Cleanup

```json
"session": {"origin":"P1","state":"active","mode":"virtual","agent":"local-agent","started_at":"…","expires_at":"…"}
"cleanup": {"state":"complete","execution":"confirmed","tasks":"confirmed","recents":"not_applicable","display":"confirmed"}
```

- `cleanup.error` 错误码：`execution_unconfirmed`、`display_create_unconfirmed`、`task_remove_unconfirmed`、`recents_cleanup_unconfirmed`、`display_release_unconfirmed`、`cleanup_budget_exhausted`、`cleanup_identity_conflict`、`cleanup_capacity_exhausted`、`cleanup_restart_stopped`。
- `execution` 与 `outcome` 分离；`display`（双次缺席 + CREATE 终结证据）与 `tasks`/`recents` 分开结算；未确认退休事实不阻塞新会话准入。

---

## 12. 发现、应用、只读、通知与受管执行工具

### `POST /api/inspect`

```json
{"reference":"O2"}
{"reference":"O2","ref":"n3"}
{"reference":"O2","target":{"text":"城市漫步","role":"button","match":"exact"}}
{"reference":"O2","target":{"role":"switch"},"state":{"checked":false}}
```

必填 `reference` 指向保留中的历史 O。补看不采集、不占工作位、不分配 P、不认领 O、不确认基线。已认领、退休或输入过期的 O 只要仍保有内容就可读。成功读取且该 O 仍属于调用方当前活动会话时按 20 分钟续租。补看不能恢复输入权。

#### 精简对象与状态

`inspect`、[`wait_for`](#14-post-apiwait_for) 与 `act.wait_for` 共用下列规则，均查询指定观察或采样帧的完整精简快照。查询跳过合成根与纯 `context` 包装。按前序统计对象，同一编号最多算一个。

| `target` 字段 | 规则 |
| --- | --- |
| `text` | 非全空白字符串，1–256 个 Unicode 码点。逐段匹配节点显示的每个 `label`（含提升的标签）、自身公开的 `value` 和 `hint`。任一段符合即可。 |
| `role` | `group`、`text`、`button`、`input`、`checkbox`、`radio`、`switch`、`toggle`、`scroll`、`image` 或 `view`，取精简角色。 |
| `action` | `tap`、`long_press`、`text` 或 `swipe` 之一，检查自身动作集合，含正文按规则省写的默认动作。 |
| `match` | 仅与 `text` 同传。`contains`（默认）、`exact` 或 `regex`。 |

至少提供 `text`、`role`、`action` 之一。所有条件须在同一个精简对象上成立。文字不跨段拼接，不借用相邻对象、动作冒泡或未提升的后代。资源名、类名、编号、受保护内容和被截断的尾部不参与。例中 `n2 button "28" "推荐" "城市漫步"` 按 `城市` 可以包含命中，按 `城市漫步` 可以精确命中，按 `推荐城市` 无法命中。

字面匹配按 Unicode 大小写折叠后做包含或相等判断，保留空白。精确相等以显示段为准。`regex` 用 Go RE2 对单段做非锚定搜索，默认 `(?i)`，可用 `(?-i)` 和首尾锚点。分支只作用于文字。正则不做字面多码点展开，不支持环视和反向引用。非法、最小匹配宽度为零或编译后超过 4096 条指令的表达式在设备工作前返回 `422 invalid_request`。错误不回显模式。

可选 `state` 仅与 `target` 同传，至少一项。按完整节点的省略规则读取 `checked`、`selected`、`enabled`、`focused`，每项要求布尔。省略的 `enabled` 为真，其余省略为假，显式 null 为未知。`value` 要求输入对象的公开值与给定字符串（0–256 码点）逐字相等，区分空串、空白和大小写。非输入对象不满足该项，受保护或缺少公开值的输入对象在该项上未知。

先统计满足目标的对象数 T。任一状态明确相反就排除该对象，否则有未知项计入 U，余下明确满足的对象计入 M。无状态要求时 M 等于 T，U 为零。编号或展开截断不影响这些计数。各查询入口均拒绝未知字段、空 `target`、空 `state`、显式 null 和错误类型。`act.wait_for={}` 合法，表示定时五秒。

#### 详情与展开

`inspection` 含 `observation_id`、`origin`、`revision`、`captured_at` 与 `scope`。详情展示完整公开树的原角色、完整标签、公开资源名、状态和所有已知矩形。

| 请求选择 | `scope` | 内容 |
| --- | --- | --- |
| 只给 `reference` | `tree` | `tree.view=detailed` 与完整的 `tree.root` |
| `ref` | `ref` | 按完整公开树的 `^n[1-9][0-9]*$` 编号（最多 64 字节）展开单块。允许仅在详情中可见的节点。 |
| `target`，可带 `state` | `target` | 展开精简对象对应的完整公开子树。无命中且没有未知对象时成功返回空块列表。 |

`ref` 和 `target` 互斥。这两种结果都含 `view=detailed`、`blocks`、`matches`（交付的 match 标记数）、`total`（M）和 `truncated`。有状态要求时带 `target_total`（T）。U 非零时另列前 20 个 `unknown` 编号和 `unknown_total`（U），包括已展开的未知对象。未完整展开任一类对象或未知编号列表被截取时 `truncated=true`。

每块含 `root` 和按详细树前序排列的 `marks`。每个标记含 `kind=match|unknown`、`ref` 和非空 `hit` 数组。首项标记块根。`ref` 指向被查询对象，`hit` 按命中段顺序列出实际提供文字的公开节点编号，保留不同来源并去重。无文字条件或直接按编号补看时只列自身。直接按编号返回一个 match，`matches=total=1`，`truncated=false`。下例省略共同元数据。

```json
{"scope":"target","view":"detailed","matches":1,"total":1,"truncated":false,
 "blocks":[{"root":{"ref":"n3","role":"view","bounds":[20,100,500,260],"actions":["tap"],
   "children":[{"ref":"n4","role":"text","bounds":[30,110,420,200],"label":["城市漫步"]}]},
   "marks":[{"kind":"match","ref":"n3","hit":["n4"]}]}]}
```

- 最多 5 个独立块。按树序先选没有 match 祖先的 match，再用剩余名额选未覆盖的最外层 unknown。每个已选根覆盖的全部标记都随块交付。若未知祖先能在预算内替代已选后代块，合为一个块。最终按详细树前序交付，每个节点只完整定义一次。
- 可选 `context` 按 `parent`、`before`、`after` 各至多一条，只列 `relation/ref/role` 和可选的首个非空自身标签 `text`。最多 48 码点，截短带 `shortened=true`。不列合成根、纯包装和受保护文字。前后只找同父最近的无动作被动文字叶，可越过无字装饰叶，遇到独立动作、容器或输入即止。先安排完整块，再依序加入上下文，因预算舍弃摘要的块带 `context_truncated=true`。裁剪上下文不改变命中计数和顶层截断标志。
- 整树按 `tree` 规范 JSON 计，最多 128 KiB。其余按 `inspection` 去除四个来源元数据字段后的完整规范 JSON 计，最多 32 KiB。整树、直接编号或第一个必需块超限返回 `409 inspection_too_large` 和 `limit`。后续块或祖先替换超限则保留此前完整块，停止扩展并置 `truncated=true`。
- 找不到 `O` 或归属不符、内容淘汰、指定编号缺失分别返回 `409 observation_not_found`、`409 content_unavailable`、`409 node_not_found`，均以非 200 HTTP 状态返回完整 `Result` 并附不含 `call` 的 `recovery`（`observation_not_found`/`node_not_found`/`inspection_too_large` 为 `revise`，`content_unavailable` 为 `check`；不消费 `O`，不受无关会话 STOP 影响）。

### `POST /api/keepalive`

```json
{"reference":"O1","duration_minutes":30}
```

`duration_minutes` 为可选 `5–120` 整数（省略按 `30` 分钟；显式 `null`/越界/非整数拒 `422 invalid_request` 且不登记 `P`）。

- **显式覆盖语义**：校验当前会话 `active` 且未到期后，直接重设常规 `expires_at = now + duration_minutes`（**可延长也可缩短**；单次 5–120 分钟，无累计硬上限；受管 `shell` 运行期取常规与临时保护较大者）。
- **边界**：不延长 `O` 输入期限、不确认基线、不接触设备；已结束报 `session_ended`，启动中报 `reference_has_no_session`，已过期报 `session_expired`；同一 `P` 重放不重设时间。

### 只读工作排队

需要工作位的 `app.find`、`app.list`、`snap`、`watch` 可在普通工作（含写工作）后等待。引擎全局按入队顺序排六项，另有一个执行位。独立屏障、静态拒绝与工作位冲突分开处理。缓存命中直接查询。其他普通工作不排队，也不能抢位。每个 P 单独返回，响应到达顺序不保证。

- 等待期 `operation_state=running`、`phase=queued`，重复 P 不重复入队。不消费 O、不开启工作预算、不因排队续租。取得工作位后按各自规则续租和计时。list 的 P 在登记时绑定原会话，snap/watch 的 P 取位时才绑定，find 保持无会话。显式 end(P) 按 P 的绑定处理，已知无会话的等待 P 被关闭并移出队列，不能结束其他会话。断开或取消只读请求只取消本项。
- 满队或从入队起满 45 秒仍未取位，返回 `409 device_busy`，`error.details.reason` 分别为 `queue_full`、`queue_timeout`。更早的请求期限仍有效。等待交付额度计入同一截止。等待项不预占额度，直取或缓存命中无法立即预留时返回 `503 delivery_unavailable`。
- 新 STOP 同步撤销旧读取（含无会话 find），在排队、预留和提交边界重验。已撤权项不再取位或交付候选，未提交的旧读取返回 `409 control_revoked`。已经派发的物理命令不保证撤回。

### `POST /api/diagnose`

请求只允许可选的 `reference`（本人 O/P）和 `detail`（布尔，默认 false）。查询不分配 P、不占工作位、不读设备，不产生 `recovery`。仅显式引用定位到本人当前未过期活动会话时续租。诊断不返回树、图片、命令、正文或原始错误消息。

```json
{"reference":"P3439_285","detail":true}
```

`diagnosis` 必含 `summary`、`coverage`、`truncated`、`issues`（无问题时为 `[]`）。已知的零和 false 保留，不适用字段省略。计数映射省略零项。诊断中所有节点引用最长 **64 字节**。时间点使用带偏移的 RFC 3339，时长为非负整数毫秒。

| coverage | 范围 |
| --- | --- |
| `session` | 本人 starting 或 active 会话，包括登记时处于该窗口的本人无归属 P |
| `last_session` | 无活动会话时取本人仍可定位的最近结束会话，按结束时间、代次降序，经过时间止于结束 |
| `own_records` | 无可定位会话时汇总本人保留的 P，可为空 |
| `original_record` | 指定本人 P 或 O，关联事实限于原归属，不使用新会话补全 |
| `record_unavailable` | 未知、淘汰及他人引用同样返回成功查询，只有固定摘要、覆盖范围、false 截断标志和空问题数组 |

#### 会话与保留窗口

`stats.coverage` 为 `full_session`（本进程全程累计）、`partial_session`（会话统计不完整）或 `retained_records`（仅在册记录）。`session` 有归属时包含 origin、state、mode、elapsed_ms，结束时含 reason。详细模式增加 started、ended 和 `timing_ms` 中适用的 service_uptime、session_elapsed、cleanup（仅尚未完成的收尾）。`cleanup` 列出已有 state、exec、tasks、recents、display。

- `operations` 含 total、retained、finished、running、errors、uncertain、partial。total 为 finished 与 running 之和。按实际登记计 `tools`，重复调用不重复登记。errors 只计有错误的完成 P，`error_counts` 也计无错误码的 uncertain。`warning_counts` 按每 P 每码一次。主问题按可用性、当前收尾、近期不同失败排序，按 phase 与 code 去重，最多 8 项。历史收尾提示 `historical_issues` 最多 2 项。详细模式或发生淘汰时给 `retention`，含本人会话保留的 O 数和全程统计的 P 淘汰数。
- `wait` 按实际等待结果计 total、timeout，按 met、unmet、unknown 和缺失条件区分超时。超时本身不增加错误。`observation` 分 published、complete、partial 和 failed，仅发布项进入质量统计 `quality`。执行、等待、观察和收尾分别表达。
- 详细模式按适用性给出 `actions`、`app_actions`、`wait_breakdown`、`wait_ms`、`quality_stop`、`tree`、`visual`、`nodes`、`identity`、`scroll`、`text`、`auto_recovery`、`watch`、`cache`。节点数包含无引用节点，身份按相邻同显示代次紧凑树中非空 Ref 的去重集合比较，分别累计交集、新增和消失。折叠链不重复计。`queue` 统计本窗口入队、超时、拒绝和实际排队时长，默认仅在排队或拒绝时返回。
- `performance_ms` 汇总已完成 P 的 p50、p95、max。分位取向上取整的秩，每流保留 8192 种毫秒值。超限后仍统计总数、总和、最大值和已有键，标记 `metric_limited` 及 `overflow_count`。把超限样本分别置于其最小、最大位置计算秩，相同则给单值，否则给该分位的 `_lower_ms` 和 `_upper_ms`。算术溢出按 uint64 饱和，置 `arithmetic_limited` 并降级全程覆盖。
- 详细 `performance` 先 all 后工具字典序，`stages` 按 queue、revalidate、dispatch、settle、capture、projection、image、wait、watch 排列。每个阶段按 P 累计后取整，count 为有该阶段的完成 P 数，calls 为完成区段数，avg 向下取整。阶段可嵌套。`slowest` 取耗时最长 5 项，同值优先较新完成者。
- `events` 按种类、工具、分支、码、原因和条件分组，最多保留 32 组。按执行不确定或部分执行、观察失败与关键警告、操作或附加连拍失败、等待超时与观察不完整、其他警告的顺序选出默认 8 或详细 16 组，按完成顺序展示。超过组容量标记 `events_limited`，count 仅表示连续保留期间的次数。详细 `timeline` 独立列最近 8 个真实终态，含正常完成。全程按完成序号排列，保留记录回退按完成时间与 ID 排列。

详细查询的可选 `diagnosis.schedule` 按最后调度转换倒序列出本 Agent 最近至多 8 个 P，不受当前会话起点限制。指定本人 P 时只列该项，默认仅在排队或异常时列出，指定 O 不列。只保留内存操作记录，超预算先裁最旧项。每项包含 `operation_id`、`tool`、`wait_ms`。按适用性返回 find 的 `cache_hit`、入队时的 `queue_depth` 和 `enqueue_seq`、取位 `acquire_seq`、释放 `release_seq`、未取位退出 `exit_seq` 与 `exit_reason`（如 queue_full、queue_timeout、cancelled 或公开错误码）。序号仅在同一服务实例内比较，不作授权依据。

#### 指定原记录

- P 的 `operation` 为原编号，`operation_info` 给出工具、分支、状态、阶段与核实的归属。按事实返回 `outcome`、`input.claimed`、`references.input/output`、`text_input`、`scroll`、`auto_recovery`、`wait`、`watch`、`act_watch`、`warnings`、`error`。原操作错误不改变查询成功状态。默认计时有 operation、queue_wait、wait。详细模式增加会话与服务计时、适用的 session_offset、创建与完成时间、有效 `wait_plan`、等待匹配引用、各阶段 calls 和 elapsed。冻结时缺失阶段可标 `operation_info.stages_partial`。
- O 的 `observation` 给出 id、origin、revision、status，`source` 标明来源 P、工具和分支。`capture.age_ms` 表示采集年龄。详细模式增加采集时间、屏幕和生命周期时间。`lifecycle.state` 与 claimed_by 表示历史关系，输入资格查 `status(O)`。
- P 保留已交付的观察摘要。O 淘汰后按 P 仍可读，详细模式显示 `observation.retained=false`。按事实给出质量、图片缺失、树格式和变化、视觉变化。P 默认树摘要只给 tree_change。详细模式区分 delta 基线 base 与上次可比观察 previous，提供节点数、`comparison` 与 `identity`。详细时间线只列原记录和已知会话边界。
- 历史 P 的可查性按本人、编号和原登记实例核实。P 输入给 `input_retained`，认领者给 `claimed_by_retained`，来源失效时两种密度均给 `source.retained=false`。同名新登记不恢复旧关系。

诊断对象最大 16 KiB。正常滚动和淘汰不置 `truncated`，问题超限或预算删项才置位。汇总依次裁去最旧调度、最旧时间线、慢操作尾项、低优先级事件、阶段和工具性能尾项、身份与节点、详细专项组、历史提示、次要问题、警告及错误计数。P 详情先裁匹配引用组及调度，保留等待条件、总数和耗时。结构化与文本从同一份结果投影。

### `POST /api/app`

`find` 可传 `{"kind":"find","query":["微信","WeChat","com.tencent.mm"]}`。省略或空字符串返回全清单。数组长度先于去重校验，项不可为空或全空白，保留其余原文。按原大小写折叠规则在名称或包名中做字面子串 OR 匹配。按清单顺序保留每个包名的首个命中项，`total` 计截断前不同包数。不按词分组。单字符串沿用原匹配规则。只有 find 接受数组。

统一应用生命周期工具，根对象必填 `kind`（`find`/`list`/`open`/`claim`/`handoff`/`close`/`kill`，大小写敏感，请求体上限 8 KiB）。根对象与 `target`（`{task_id, app}`）均严格封闭；七个 kind 接受全部 9 个顶层成员（`kind`/`query`/`reference`/`scope`/`app`/`target`/`restore_foreground`/`allow_borrowed`/`allow_stop_playback`），但只有**生效成员**进入处理。

| `kind` | 必填（除 `kind`） | 生效成员 | 消费 `O` | 返回成员与主要规则 |
| --- | --- | --- | --- | --- |
| `find` | 无 | `query`（字符串或 1–16 项字符串数组，每项 ≤256 码点） | 否 | `items(name,package)`、`total`、`truncated`、`captured_at`（32 KiB 前缀，60s 内存缓存，detached `P`，`find` 不续租） |
| `list` | `reference`（ready `O`/活动 `P`） | `scope`(`session`/`primary`)、`app` | 否 | `display_id`、`items(task_id,package,ownership,origin_display?)`、`total`、`truncated`、`captured_at`、`foreground`（`list` 通过准入后按 20min 续租；虚拟会话私屏 D 上非控制 live 任务除显式 `borrowed` 外均为 `owned`；主屏 `0` 一律 `shared`） |
| `open` | `reference`（ready `O`）、`target.app` | 无 | 是 | `package`、`task_id`、`display_id`、`ownership`、`reused`、`state_preserved`（虚屏优先复用且保留原 `borrowed`；主屏同包前台保护拒绝早于 `O` 认领；新建 `owned` / 吸回 `borrowed` / 留主屏 `application_moved` 三路归类；主屏 `shared`） |
| `claim` | `reference`（ready `O`）、`target` | 无 | 是 | `package`、`task_id`、`source_display_id=0`、`display_id`、`ownership=borrowed`、`state_preserved`（目标须在主屏且 root 仅含单个 leaf；`task_lifecycle_busy` 由在途迁移或活跃 `CleanupPending` 引用触发；陈旧登记与已停止退休记录不阻塞） |
| `handoff` | `reference`（ready `O`）、`target` | `restore_foreground` | 是 | `package`、`task_id`、`source_display_id`、`display_id=0`、`ownership=shared`、`state_preserved`、`foreground_restore`（虚屏 D 上唯一匹配的非控制 live 任务可交还；仍需 root 仅含单个 leaf 且无在途迁移阻挡） |
| `close` | `reference`（ready `O`）、`target` | `allow_borrowed` | 是 | `display_id`、`tasks(task_id,outcome,recents_cleaned?,error?)`、`complete`（≤16 live 目标；虚屏 D 上匹配的非控制 live 任务均可关闭，不要求预登记；确认移除软 `owned` 建 5 分钟关闭资格） |
| `kill` | `reference`（ready `O`）、`target` | `allow_stop_playback` | 是 | `package`、`android_user_id`、`source_task_id?`、`target_task_ids`、`display_id`、`remaining_task_ids`、`target_pids`、`killed_pids`、`remaining_pids`、`restarted`、`package_state`（虚屏 D 上该包全部 live 任务须为软 `owned`，不得含 `borrowed`；他屏同包任务优先报 `kill_refused_task_elsewhere`） |

<details>
<summary>展开查看：app 五分支隔离校验、关闭资格、kill 整包强停与状态重放细节</summary>

#### 虚屏任务切换

- 虚屏 `open` 认领前，若同会话同显示代次有该包 10 秒内的关闭记录（最多 16 项），任务快照读取失败或不完整返回 `503 device_unavailable`。首选项匹配近期关闭的任务、包、root、用户且未经前台包及任务号共同确认，或记录对应 ID 缺少包、root 或用户时，复读一次。末轮该 ID 身份仍不全，或仍受限且无其他合格同包候选，返回 `409 task_lifecycle_busy`、`not_executed`，保留 O，按 `status(P)` 核验。任务消失时仍须经过主屏保护等启动预检。
- 虚屏 `open`、`close` 后观察同屏同代且已知前台包及任务号均切换时，[旧包强冲突与空根](architecture.md)均不能判稳。预算或帧数耗尽、后续读取失败时，最后有效帧仍有强冲突则后观察失败（`hierarchy_unavailable`），不发布新 O，保留执行事实。空根按末帧返回，单样本为 `unknown`，多样本为 `unstable`。无任务时允许正常空屏。

1. **校验与三态**：主屏仅允许 `find`/`list`/`open`（窗口操作返回 `409 window_action_not_supported_on_primary_display`）；`list` 缺 `reference` 报 `422 invalid_request`（`details.field="reference"`）。`state_preserved` 与 `restarted` 为可空布尔（证据不足或结果未确认保留显式 `null`）；其中 `state_preserved` 仅按任务快照事实判定——新建任务为 `false`，同屏复用核对同任务前后所在显示 ID 与任务记录组件（`am stack list` 任务条目的 `package/Class`，非 `topActivity`）一致，`singleTask` 吸回及 `claim`/`handoff` 跨屏迁移核对同任务前后任务记录组件一致（`claim`/`handoff` 同核包名），`true` 不保证应用未重置任务内页面或顶层 Activity（如单 Activity 应用、任务内栈变化或后台策略回到根 Tab）；`open`/`claim` 实际界面以随附后观察为准（`handoff` 随附的是原虚拟屏后观察，不含已交还至主屏的目标界面）；读取失败省略集合不伪造 `[]`。`open`/`claim`/`handoff`/`close`/`kill` 消费 `O` 提交后均附带原会话屏一次 full 无图后观察（后观察失败保留主 outcome）。
2. **虚拟屏软所有权与逃逸对账**：活动虚拟会话每次读写任务前以全设备实时任务快照对账。私屏 `D` 上非控制 App 的 live 任务除台账中仍匹配显示代次的显式 `borrowed` 外一律按 `owned` 处理；主屏 `0`（或其他屏）上的任务一律 `shared`，并在 `list`/`open`/`close`/`handoff`/`kill`/`claim` 前把已证伪的台账项剪出（撤销对应包关闭资格，不触发设备命令）。已逃逸任务不参与本会话删除，`end` 收尾跳过它并继续清理其余窗口。
3. **主屏前台保护与三路归类**：虚屏已有符合复用条件的同包窗口时优先复用并保留原归属；无复用且主屏同 Android user 0 存在同包任务时，先读主屏前台——命中该包前台返回 `409 open_refused_primary_foreground`（`details.task_ids`，不消费 `O`，`recovery` 为消息型 `check`），前台不可确认返回 `409 foreground_unknown`（不消费 `O`，`recovery` 为消息型 `check`）。主屏仅后台存在时允许尝试：唯一新建落虚屏记 `owned`；唯一原主屏任务被 `singleTask` 吸进虚屏记 `borrowed`（`reused=true`，`state_preserved` 按前后组件比较）；任务留在主屏或落他屏返回 `409 application_moved`（`reused=false`，对应 `task_id` 或 `details.task_ids`）。`open` 结果不携带 `origin_display`；`app.list` 的借入条目会以 `origin_display=0` 交付。
4. **`close` 边界与资格**：`0` live 目标报 `task_not_found`，`>16` 报 `app_capacity_exceeded`；目标或请求包名为控制 App 时明确报 `409 control_ui_on_virtual_display`；含借入窗口且 `allow_borrowed=false` 整体报 `409 close_refused_borrowed`（`retry_parameter="allow_borrowed"`）。确认移除软 `owned` 窗口时（安装身份已知、无在途迁移、未转为 `borrowed`）建立 5 分钟关闭资格（最多 64 条，绑定会话/显示代次、boot、Android 用户、包与安装身份），即使该任务从未写入 `session.Tasks`。
5. **`kill` 整包强停**：按任务清单解析并核验的 Android 用户执行一次 `am force-stop --user <id> <pkg>`。`task_id` 入口须精确匹配本屏 live 软 `owned`；`app` 入口在无 live 任务时可凭有效关闭资格进入；两种入口均要求虚屏 D 上该包全部 live 任务为软 `owned`（含 `borrowed` 即 `kill_refused_not_owned`），且他屏存在同包任务时优先 `kill_refused_task_elsewhere` 并撤销关闭资格。控制 App、在途迁移责任（`task_lifecycle_busy`）、已知/未知 FGS 或播放（`kill_refused_playback`；仅已知时附 `retry_parameter="allow_stop_playback"`）及缺失 root（`root_unavailable`）均拒绝；派发前重验任务/用户/安装身份变化则 `not_executed` 零派发。
6. **重放与错误状态**：`status(P)` 与重复 `P` 对 5 种变更回放定格 `AppView`（仅存内存），查询/`work_deadline` 仅回 `app.kind`；`app_launch_unconfirmed` 为 `504`，清单/设备读取失败为 `503`，业务拒绝为 `409`（`kill_refused_foreground`/`kill_refused_process_shared` 保留为封闭码表成员）。

</details>

### `POST /api/notify`

```json
{"title":"消息标题","message":"消息正文"}
```

无需会话。顶层仅接受必填字符串 `title`（非空且非全空白，1–128 码点）与 `message`（非空且非全空白，1–4096 码点），无默认值；旧键 `text`、`body` 等未知字段一律按 `422 invalid_request` 拒绝。超长返回 `422 invalid_request` 并附对应 `details.limit`。返回 `outcome=executed`、`message_id`、`saved=true` 与 `notification.state="queued"`（仅代表保存并入队等待控制同步异步投递，不表示已送达或已读，无需轮询 `status(P)` 或重发；已读在 App 本地维护不回报，`title` 与 `message` 均不入日志、错误、恢复账本或发布清单）。

### `POST /api/shell`

```json
{"reference":"O1","command":"id -u","root":false}
{"reference":"O1","command":"sleep 90","timeout_s":120}
```

`reference`（`O`/`P`）只定位活动会话，**不消耗 `O` 也不改变基线**；`command` 非空 ≤4096 码点且不含 NUL；`timeout_s` 可选 `1–900` 整数秒（省略 `60`；旧 `timeout` 键按未知字段拒绝）；`root=true` 要求当前就绪代次为 UID 0（否则 `409 root_unavailable`）。

> **⚠️ 显示寻址提醒**：受管命令不自动绑定会话显示屏！类似 `input` 的命令默认作用于主屏（`display 0`），驱动虚拟屏必须显式加 `-d <display_id>`（从 `observation.screen.display_id` 或 `snap` 获取），且带错 ID 仍会返回 `exit_code=0`，界面是否变化须以下一次 `act` 重验或 `observe` 判定。

```json
{"operation_id":"P12","outcome":"executed",
 "shell":{"termination":"exited","exit_code":0,"output":"…","truncated":false}}
```

| `shell` 成员 | 规则 |
| --- | --- |
| `termination` | `not_started` / `exited` / `timeout` / `cancelled` / `unknown` |
| `exit_code` | 可靠自然退出整数，否则 `null`（不伪造 `124`） |
| `output` | 有界前缀（`""` 表空输出，`null` 表未取得） |
| `truncated` | 输出是否超出 `64 KiB`（未知字节为 `null`） |
| `output_error` | 仅输出读取失败时出现 `shell_output_unavailable`（不覆盖 `outcome=executed`） |

<details>
<summary>展开查看：shell 租期临时保护、执行屏障与收尾规则</summary>

- **结果分层**：自然退出（含非零与 `exit 124`）为 `executed/exited`；监管超时且已停进程组为 `executed/timeout`；STOP/`end` 确认停止为 `cancelled`；未知开始/结束为 `uncertain/unknown`（`504 shell_result_unconfirmed`）；确认未启为 `not_executed/not_started`。
- **超时与保护**：工作位期限 `timeout_s + 90s`；取得工作位起会话有效期取 `max(常规 expires_at, 工作位截止)`，越过派发边界后同次结案按 `max(expires_at, settle_at + 20min)` 补齐常规租期一次。首次结案在状态锁内取时：撤权优先；已达工作截止按 `work_deadline` 结算，否则用结案取锁时刻；迟到回执与时钟谁先取得锁都按同一工作截止结算。执行屏障最长至 `run.DeadlineAt + ShellConfirmTimeout + 3s`（派发时 `dispatch_at + 53s + timeout_s`，启动收敛 `start_at + timeout_s`），到界未证结束以 `termination=unknown` 让位并进单槽孤儿位由收尾再试一次终止；清理沿用派发时 UID 目录域，不跨域强杀。

</details>

---

## 13. 端点与能力边界

| 端点 / 能力 | 契约归属与关键边界 |
| --- | --- |
| `start`、`status`、`observe`、`end` | 定义于 §3、§4、§5、§7 |
| `snap`、`watch`、`wait_for`、`act` | 定义于 §5.1、§5.2、§14、[§6](#6-post-apiact) |
| `app`、`keepalive`、`inspect`、`notify`、`diagnose`、`shell` | 定义于 §12 |
| Streamable HTTP MCP / Go 客户端 | 定义于 [MCP 入口](mcp.md) 与 [Go 客户端](client.md)；不改写 `/api/*` 契约 |
| `/v1/control/sync`、`/v1/control/stop`、显示命令 | 定义于 [控制端协议](control-protocol.md) |
| `selected_mode=primary` vs `virtual` | 主屏使用 `display 0`（不建虚拟屏）；Shizuku Root/Shell 均支持两者 |
| Shizuku 定向输入 | `input -d <正 ID>` 为私有桥接，仅接受 `-d 0..9999` |
| 未注册 `/api/<tool>` 路径 | Go `ServeMux` 默认纯文本 `404 page not found`；唯一无认证端点为 `GET /health` |

---

## 14. `POST /api/wait_for`

在当前会话唯一工作位等待，退出后通过原发布门禁交付一个新观察。请求体上限 16 KiB。

```json
{"reference":"O1","target":{"text":"城市漫步","action":"tap"},"until":"unique","timeout_s":8}
{"reference":"O1","target":{"role":"switch"},"state":{"checked":false},"timeout_s":5}
{"reference":"O1","target":{"text":"^(加载中|请稍候)$","match":"regex"},"until":"absent","stable":true,"timeout_s":8}
{"reference":"P1","stable":true,"timeout_s":5}
{"reference":"O1","timeout_s":3,"image":true}
```

必填 `reference`（O 或 P，最多 64 字节）与整数 `timeout_s`（1–40 秒，`stable=true` 时至少 2 秒）。可选 `stable`、`full`、`image` 均为布尔，默认 false。P 或 `full=true` 强制交付 full。`image=true` 在验证采集中附图。可选 `target` 与 `state` 见[精简对象与状态](#精简对象与状态)。`until` 仅与目标同传，每次等待只选一个判据，不接受节点编号。

### 条件与稳定判据

| `until` | 满足条件 | 未知条件 |
| --- | --- | --- |
| `exists`（有目标时默认） | M > 0 | M = 0 且 U > 0 |
| `absent` | M = 0 且 U = 0 | M = 0 且 U > 0 |
| `unique` | T = 1 且 M = 1 | T = 1 且 U = 1 |

在至少有一个非根、非 context 精简对象的帧中，表外情形为不满足。空根或纯包装时三种判据均未知。未知和采集失败都不能触发成功。两只同名开关只有一只关闭时，等待关闭的 `exists` 成立，`unique` 不成立。等待开启对象缺席也可因对象消失而成立，不能据此证明原对象已关闭。

`stable=true` 需要连续三帧内容摘要一致，采样起点至少间隔 600ms，至少跨越 1.2s。摘要忽略几何、编号和无动作叶的标签、值与提示。采样失败打断连续计数并废弃复用帧。有目标时仅要求通过稳定门的当帧同时满足目标判据。没有目标时仅等待稳定。无目标且不要求稳定时等满指定时间，期间不轮询，到期只采一次终帧，质量为 `unknown / 0 / not_sampled`。

### 结果

下例中两只同名开关有一只明确关闭，另一只状态未知。目标数已经超过一，因此唯一性明确不成立。以下只列 `wait` 对象。

```json
{"trigger":"timeout","elapsed_ms":5020,"observation_id":"O7","condition":"unmet","matches":["n7"],"total":1,"target_total":2,"unknown":["n9"],"unknown_total":1}
```

| `wait` 成员 | 规则 |
| --- | --- |
| `trigger` | 退出原因。目标满足时为 `exists`、`absent` 或 `unique`。仅稳定触发为 `stable`，定时结束为 `elapsed`。条件等待到期或达到 80 个有效样本为 `timeout`。 |
| `elapsed_ms` | 从等待开始到终帧发布或验证失败，含验证采集。独立调用在准入完成时开始，动作后等待不计动作耗时。 |
| `observation_id`、`condition` | 目标等待发布 O 时给出。编号归属该 O。`met`、`unmet`、`unknown` 表示终帧自身的判据，独立于稳定门和退出原因。 |
| `matches`、`total` | 目标等待发布可读帧时返回前 20 个明确满足的编号和总数 M。无命中仍给 `[]` 和 0。 |
| `target_total`、`unknown`、`unknown_total` | 同一可读帧有状态要求时给 T。U 非零时给前 20 个未知编号及 U。 |
| `truncated` | 任一编号列表被截取时才给 true。 |

先冻结退出原因。命中时复用当帧，超时时复用 15 秒内且此后无采集失败的末次有效帧，否则新采一次。超时后新采到满足目标的帧仍为 `trigger=timeout`，可同时有 `condition=met`。无可读对象但已发布的目标帧给 `condition=unknown`，省略列表与计数。图片失败但树发布时保留树上事实，图树跨度超限报 `image_stale`，观察为 `partial`、`missing=["image"]`。

编号按发布的完整精简快照前序排列，空差分也按该快照判断。等待结果不附文字来源或树内标记。可用同一 O 调用 `inspect` 补看。重复 P 与 `status(P)` 只重放保存的等待事实，无树、无新输入权。

### 准入、期限与撤销

- 锁内检查引用、拦截已过期会话（`409 session_expired`）、占位并单调续租 `ActivityLeaseDuration=20min`；调用前预留投递额度（无图 `256 KiB` / 带图 `1 MiB`，最多 2 槽，不足报 `503 delivery_unavailable`）。
- 等待期独占工作位（四类只读请求可排队，其余普通工作冲突报 `409 device_busy`）；工作位期限 `timeout_s + 40s`（41–80s），验证采集固定预留 `35s`（`5s` 探测 + `10s` 源图 + `5s` 复核 + `15s` 层级下限；最坏 `timeout_s + 35s = 75s < 80s` 严格受 `90s` HTTP/client 默认超时覆盖）。
- STOP/通过借入保护的 `end` 立即释放工作位并返回 `409 control_revoked`；MCP 取消与断连立即终止等待并各自收尾（被 `end_refused_borrowed` 拒绝的 `end` 不改变等待或工作位）。退出原因已冻结但验证采集未能发布树时，保留 `wait.trigger`、`elapsed_ms` 与 `recovery`，无终帧编号、判据和计数。没有可用图片时 `observation.status=failed`，有可交付只读图片时为 `partial`、`missing=["tree"]`、`image.read_only=true`。两种情况均返回 HTTP 503。

## 维护证据与日志导出端点

- **观察证据**：默认关闭的 `/maintenance/evidence` 与 `/maintenance/evidence/export` 使用独立维护版本。其请求、预算、P 重放及 STOP 后历史读取规则见[维护观察证据](maintenance-evidence.md)；普通 `/api/*` 与 MCP 字段不变。
- **白名单日志导出**：常驻只读端点 `POST /maintenance/logs/export` 独立于 14 个 `/api/*` 与 MCP 工具，使用 `agent_token`、`X-Mobile-Use-Contract: 81` 与 `X-Mobile-Use-Logs-Version: 1`（不符返回 `409 logs_version_mismatch`），请求体须为严格空对象 `{}`（上限 `1 KiB`）。未配置 `-log-file` 返回 `409 logs_unavailable`，并发导出返回 `409 logs_export_busy`。该端点不占用设备工作位、不续租、不阻断 STOP；响应为流式 Deflate ZIP（写超时 `15s`，包含固定 5 文件白名单与 `manifest.json`），主机拉取用法见 [运行手册](runbook.md#导出白名单日志)。
