# MCP 入口

`cmd/device-mcp` 在手机回环 `127.0.0.1:18882/mcp` 提供 **Streamable HTTP** 服务，由控制 App 随正式 APK 一并安装并监督运行。工具注册、JSON Schema、严格参数接入与结果投影由 `internal/mcp` 承担；适配器仅通过 [Go 客户端](client.md) 调用设备服务 `/api/<tool>`，会话与操作权威仍由设备引擎唯一持有。

> - **新手零基础配置 MCP**（手机端 RikkaHub / 电脑端提示词）见 **[零基础安装与接入教程](quickstart.md)**；
> - **宿主集成配置、结果模式切换与错误映射**见 **[Agent 接入指南](integration.md)**。

```mermaid
flowchart LR
    Host["MCP 宿主<br/>(RikkaHub / Cursor / Antigravity / Claude)"] -->|POST /mcp + Bearer + 可选 Result-Mode| Adapter["cmd/device-mcp (127.0.0.1:18882)"]
    Adapter -->|strict decode + P 预分配| Client["internal/client"]
    Client -->|POST /api/tool + Contract 81| Service["device-service (127.0.0.1:18880)"]
    Adapter -.->|文本投影| Text["result v4 + tree v8 / inspect v5 / shell v2 + ImageContent"]
    Adapter -.->|结构化投影| Struct["structuredContent (无损 Result JSON) + ImageContent"]
```

---

## 1. 协议与进程边界

- **MCP 协议版本**：服务端支持集合为 `2026-07-28`、`2025-11-25`、`2025-06-18`，由 `server/discover` 返回完整有序列表。支持 `2026-07-28` 的客户端经 `server/discover` 协商后使用无会话通道；`2025-11-25` 与 `2025-06-18` 客户端经 `initialize` 原样协商这两个旧版本，并在同一 `/mcp` 入口使用内存有会话通道。`initialize` 请求其他版本（含 `2025-03-26`、`2024-11-05`、`2026-07-28`）时服务端回退应答 `2025-11-25`，由不兼容的客户端按生命周期规范自行断开。`2025-03-26` 及更早版本（含双端点 HTTP+SSE 传输）不受支持；携带 `< 2026-07-28` 且不属于两个旧版本的 `MCP-Protocol-Version` 请求头返回 `400` 并列出支持版本。三条通道均禁用 JSON-RPC 批处理。
- **固定 14 个工具**：`start`、`status`、`observe`、`snap`、`wait_for`、`act`、`inspect`、`keepalive`、`end`、`app`、`notify`、`shell`、`diagnose`、`watch`（与 [接口契约](interface.md) 同名同义；不注册 `/health`、旧别名或认证初始化工具）。
- **工具目录指纹**：由 `scripts/toolcatalog` 计算注册顺序、工具数、名称、描述与入参 Schema 的 canonical SHA-256，并记录于发布清单与主机工具清单。独立探针按工具名逐项核对 `tools/list` 描述、Schema、`annotations.readOnlyHint`，逐字节比对 `server/discover` 返回的 `server instructions`，核对支持版本列表，并分别验证 `2025-11-25` 与 `2025-06-18` 的完整有会话 HTTP 流程（会话 ID、版本头、工具目录、`status` 调用、`DELETE -> 204` 与会话复用 `404`）。
- **进程 I/O 与凭据隔离**：`stdout` 只交付绑定监听后的单条启动就绪回执，启动/配置错误走 `stderr`，事件日志默认写 `stderr`（App 托管时经 `-log-file` 写入私有轮转文件）；适配器绑定单一可信 Agent 的服务凭据，该凭据不进入工具参数、日志或响应正文。

---

## 2. 工具 Schema 与严格接入

### 全局接入规则

- 每个工具均以显式 JSON Schema 发布：`type=object`、`properties`、`required` 与 `additionalProperties=false`。
- 入参在进入客户端前由 `internal/protocol` 严格解码器校验：未知成员、重复键、大小写变体、尾随第二个 JSON 值、类型混用与未声明 `null` 均直接返回 `IsError=true` 与 `invalid_request`，不产生设备调用。
- 对已进入工具处理器并返回 `invalid_request` 的参数拒绝，`text` / `both` 在错误行显示中文修正提示，并在 `error.details` 显示主因与可确定的字段路径；`structured` / `both` 的结果 JSON 保留同一错误。MCP 本地预校验失败先于分配 P；已通过预校验的工作工具如在上游 HTTP 体积门禁被拒，返回结果可带本地 P，服务端尚未登记该次工作。[参数诊断字段和枚举](interface.md#工具参数诊断)
- **请求引用统一为 `reference`**：`act` 与 `app` 五个变更 kind 需当前 ready `O`；`inspect` 需保留中历史 `O`；`app.list` 支持 ready `O` 或活动原会话 `P`（`act` 与 `inspect` 的 Schema 要求以 `O` 开头）。`end` 另有可选布尔 `allow_borrowed`（默认 `false`）：活跃虚拟会话仍有未交还借入任务时默认返回 `409 end_refused_borrowed`，`details` 携带 `task_ids` 与 `retry_parameter="allow_borrowed"`。
- **显式 `end` 的收尾等待**：仅当首次调用成功且 `outcome=executed`、`cleanup.state=pending` 时，MCP 用本次 `end` 的 `operation_id` 查询 `status(P)`（不传 `wait_ms`）。首次回执后最多等待 5 秒，含查询耗时。查询前从 100 毫秒开始逐次加倍等待，单次间隔上限 1 秒。仅更新原回执的 `cleanup` 和 `recovery`（同步复制当次有效的 `recovery`，不遗留过期 `pending` 指引），收尾不再是 `pending` 即返回。查询失败、响应不匹配或预算耗尽时交付最后可信结果，仍为 `pending` 时可继续查询该 `P`。调用取消按取消规则处理。直接 HTTP `/api/end` 和取消时自动补发的 `end` 均不做上述轮询。
- **只读注解**。`app.find` 缓存未命中、`app.list`、`snap` 与 `watch` 可在引擎工作位前按 FIFO 等待（共 6 项，各 45 秒）。MCP 不聚合结果。仅 `status`、`inspect`、`diagnose`、`snap` 与 `watch` 发布 `annotations.readOnlyHint=true`。前三者无本次 `P`，`snap` 与 `watch` 仍预分配 `P` 并占工作位。
- **发现内容**。英文 Server Instructions 从当前证据、用户授权与窗口保护出发，说明会话与模式、O/P/ref 权利、紧凑树与 `tree v8 delta` 读法、证据选择、动作核验与恢复、用户协作与结束边界，并给出整屏 JPEG 可能按最长边缩小、JPEG 坐标须换算回 `O.screen` 且勿重复旋转的原则。调用方可直接复用充分的证据，无需固定调用顺序；Instructions 不含 `snap` JSON 示例与局部 `crop` 完整换算公式，局部 `crop` 精确换算公式由 `result v4` 尾段 `note crop_map` 在规范局部图交付时按需给出（见 [3.1](#31-result-v4-外壳投影顺序与省略清单)）。各工具的 Description 说明该工具的核心用法、正例与相邻工具分流。输入 Schema 给出字段、互斥与依赖，字段旁的提示保留宿主转换时可能丢失的限制；低频异常处置由运行时 `error.message` 与 `result v4` `note` 行承接。宿主可另外加载含首屏恢复表与高危跨工具反例的单文件 [英文 Skill](../skills/mobile-use/SKILL.md)。[目录测试](../internal/mcp/schema_test.go) 报告 SDK 序列化的工具数组与说明正文的 UTF-8 字节数，合计不含 RPC 外壳或 Skill。Schema、Server Instructions 与各工具 Description 按正文与结构校验，其字节统计只作诊断、不设篇幅上限；`SKILL.md` 按正文、恢复表、反例与可解码示例校验，并设 UTF-8 LF 体积 `≤ 6,000` 字节的回归上限（由 [skill_test.go](../internal/mcp/skill_test.go) 断言）。
- **指引维护**。每条规则按调用方的决策确定主要说明位置、遗漏风险、宿主可能裁剪的部分及一个反例。长例只保留一处。涉及授权、不可逆后果、投影丢失和不同入口默认值的提示，可在调用点重复。
- **校验边界**。Schema 的 `default` 说明省略时的行为。客户端应省略无关参数，避免为所有分支统一填充默认值。跨字段条件、当前授权、会话模式和设备状态仍由服务判断。

### 各工具核心 Schema 要点

带显式 `O`/`P` 的只读工具（`status`/`inspect`/`diagnose`/`snap`/`watch`/`app list`）在该引用仍定位到本 Agent 当前未过期活动会话时续租至 20 分钟：`snap`/`watch`/`app list` 在通过工作位准入后续租，`inspect` 仅在树读取成功后重验归属再续租，`status`/`diagnose` 在按引用定位到该会话后续租；准入被拒、`inspect` 读取失败或引用未定位到当前活动会话时不续租。取得工作位后的截图失败不回退续租。`status({})`/`diagnose({})`、`app find` 与 `notify` 不续租。`keepalive` 省略或显式覆盖常规租期不影响 `O` 的 15 分钟输入窗口。

- **`status`**：可选 `reference`（`O…`/`P…`，≤64 字节；省略时查询自身就绪状态 `can_start`）与可选整数 `wait_ms`（`0–5000`，默认 `0`；省略或 `0` 立即返回）。`O` 引用仅允许省略或 `0`，传正数 `wait_ms` 由严格解码器返回 `invalid_request`；自身状态建议 `3000`、`P` 建议 `5000`，适配器原样透传至服务端，不在客户端循环模拟。显式 `O`/`P` 定位到当前活动会话时仅在入口续租一次。详细等待与终态投影规则见 [接口契约 §4](interface.md#4-post-apistatus)。
- **`act`** 的封闭根对象必填 `reference` 和 `kind`，动作参数与可选的 `image`、`watch`、`wait_for` 同级。按 [八种动作](interface.md#kind-八分支规范) 选择必填和可选参数。Schema 用一份属性表描述各动作，`direction` 和 `amount` 枚举各取并集，`amount` 无全局默认值。服务端在认领前拒绝缺参、跨动作字段和不适用的枚举，即使调用方通过 Schema 校验也可能收到 `invalid_request`。
  - `target` 为单层封闭对象，至少有一个成员，只声明 `ref`（1–64 字符）、`x` 和 `y`（非负整数）。服务端要求引用和完整坐标二选一。对于 `scroll`，`target` 指向要滚动的容器或其内部元素/坐标（而非待滚动查找的终点元素）。根 `not` 排除带完整坐标的 `target` 与 `bubble` 或 `assume_action` 并存。双击与缩放只接受坐标，服务端拒绝引用。`swipe` 的 `from` 和 `to` 在 Schema 中均要求完整坐标。
  - `scroll`：`target`（`ref` 或坐标 `{x,y}`）+ `direction`（`up`/`down`/`left`/`right`）+ 可选 `amount`（闭合四档 `step`/`half`/`page`/`full`，在完整裁剪视口内按二维 ACTION_DOWN 起点规划，可用跨度 15%/30%/60%/85%，注入时长固定 500/450/400/300ms，最小行程 32/48/48/48px，省略为 `page`；不接受 `duration_ms`）；
  - `swipe`：`from`/`to` + 可选 `duration_ms`（50–2000，默认 300）；
  - `tap`/`long_press`：ref 目标支持 `bubble`（默认 `true`）与 `assume_action`（默认 `false`）。仅在有独立证据时假定目标自身支持缺失动作，直接规划并保留安全检查。坐标禁止携带这两个字段；
  - `text`：使用单一可选字符串字段 `submit`（省略为只写；允许 `"enter_key"` 或 `^n[1-9][0-9]*$` ≤64 字符，无默认值；已废除 `auto_submit`、`submit_ref` 与 `press_enter` 均按未知字段返回 `422 invalid_request`）；`"enter_key"` 仅适用于单行回车提交框，多行编辑框应传发送/发布按钮 ref 或省略 `submit`；
  - `key`：`key` 为 59 键固定枚举（导航/编辑/光标/剪贴板/`A`–`Z`/`0`–`9`），可选 `modifiers` 数组（`CTRL`/`ALT`/`SHIFT`/`META`，1–4 项、无重复、无 Schema 默认值）；`HOME`/`APP_SWITCH` 仅主屏且不接受修饰键，含 `META` 的组合仅主屏。
  - `double_tap`：动作参数为 `kind` 与 `target:{x,y}`（`O.screen` 像素、非负整数）。同一像素完成两次接触；服务端拒绝节点引用及其他动作专用字段。
  - `pinch`：动作参数为 `kind`、`target:{x,y}`（两触点固定中点）、必填 `direction`（`expand`/`contract`）与可选 `amount`（`small`/`normal`，省略 `normal`）；服务端拒绝节点引用及其他动作专用字段。触点沿固定中点对称张开或收拢，应用决定实际缩放比例。
  - 知道要找的终页时，八种动作都可在顶层传 `wait_for`。完整执行确认后按 [动作契约](interface.md#6-post-apiact) 选择后观察。内层只接受 `target/state/until/timeout_s/stable/full`，与独立等待共用三种模式。超时默认 5 秒，范围 1–40，要求稳定时至少 2 秒。空对象表示定时 5 秒。顶层 `image=true` 可附终页图，`watch` 与 `wait_for` 同传会在认领前被拒绝。
  - 可选顶层 `watch={fps,frames}`：动作确认后、后观察树之前按独立连拍子阶段采样，成功时在同一次响应中交付一张分镜 JPEG（`ImageContent`）与最终 `O`，并用 `act_watch` 报告 `complete`/`failed`/`not_started`；根对象通过 `not` 声明与 `image=true` 互斥，严格解码在认领前拒绝该组合。MCP 返回 `isError=true` 和 `invalid_request`，直接调用 HTTP API 时返回 `422 invalid_request`。`image=false` 可与 `watch` 同传。八种动作均可携带。
- **`snap`**：必填 `reference`（`O…`/`P…`，≤64 字节，拒绝自引用本次 `P`）。省略选择器读取全屏。`properties.region.anyOf` 依次列出 `top`/`middle`/`bottom` 字符串和四整数数组 `[left,top,right,bottom)`（右下边界不含）。两支类型互斥，故此处与 `oneOf` 接纳集合相同。仅 `O` 可传矩形或改用 `node`。`node` 与 `region` 互斥。显式 `strict` 即使为 `false` 也要求 `node`，默认 `false`，开启时装饰摘要返回 `422 invalid_target`，其他有效目标读图前重验一次，仍截原位置。遇 `target_changed`、`stale_screen` 或 `foreground_changed`，先重新观察、核对前台与目标。截图失败不交付替代 `O`。不消费 `O`，取位后按 20min 续租。见[截图规则与坐标回投](interface.md#51-post-apisnap)。
- **`watch`**：必填 `reference`（`O…`/`P…`，≤64；拒绝自引用本次 `P`），可选 `fps`（闭合 `0.5`/`1`/`2`，默认 `1`）与 `frames`（整数 `2–12`，默认 `6`）。在单次调用内按绝对节拍连续采样，成功返回一张带 `#1..#N` 角标的分镜 JPEG（长边 ≤`2048px`、≤`2 MiB`）与 `watch` 摘要，共 1 个 `ImageContent`；不读树、不消费 `O`；引用通过准入后按 20min 续租。动作刚发生后的短暂画面优先用 `act(watch=…)`，采样从动作确认开始而不是等下一次工具调用。
- **`wait_for`** 必填活动会话的 `reference`（O 或 P）和整数 `timeout_s`（1–40 秒）。可选 `target`、`state`、`until`、`stable`、`full`、`image`。后三个布尔默认 `false`。`stable=true` 要求至少 2 秒。只有带 `target` 时才能传 `until`，取 `exists`（默认）、`absent` 或 `unique`。不接受节点编号。终帧验证预留 35 秒，宿主需按 `timeout_s <= host_timeout - 35s` 留出余量。
- **`keepalive`**：可选整数 `duration_minutes`（5–120，省略按 30 分钟），直接覆盖当前活动会话常规租期（可延长也可缩短；适配器如实透传，不改写成单调续租）。
- **`shell`**：可选监管 `timeout_s`（1–900s，省略 60s；旧 `timeout` 键按未知字段拒绝），适配器自动继承客户端 `timeout_s + 150s` 超时预算；不消耗也不产出新 `O`。用于系统诊断、文件或属性等非 UI 场景（应用生命周期与常规交互应使用 `app` 与 `act`；Android 不支持 `cmd clipboard` shell 命令，UI 复制粘贴请走 `act` 的 `key`）。受管命令不绑定会话屏，默认作用于 display 0；确需显式定向显示时须传 `-d <display_id>`（从 `obs`、`snap` 或 `app(list)` 读取）并通过 `observe` 核验。
- **`notify`**：必填 `title`（1–128 码点，非全空白）与 `message`（1–4096 码点，非全空白），无默认值，拒绝旧键 `text` 与其他未知字段；不要求会话、不续租、不写 `last_work`。成功返回 `outcome=executed`、`saved=true`、`notification.state="queued"`（文本投影为 `notify id=M… saved=true state=queued`），表示已保存并入队等待单向异步同步，无需轮询 `status(P)` 或重发；`title` 与 `message` 均不写入日志、错误、账本或发布清单。
- **`inspect`** 必填 `reference`（保留中的 O）。可用顶层 `ref`（`^n[1-9][0-9]*$`，最多 64 个 ASCII 字节）直接补看，也可用 `target` 查找精简对象。两者互斥，均省略时返回整棵详细树。只有 `target` 可附 `state`。

### 精简对象查询共用的目标和状态

`inspect`、`wait_for` 和 `act.wait_for` 的输入 Schema 都内联同一对封闭对象。条件默认值在字段描述中给出，宿主无需补齐 `match` 或 `until`。`target` 和 `state` 是同级字段。它们描述页面条件，`act.target` 和 `app.target` 各自使用本工具的字段。

| 字段 | 含义 |
| --- | --- |
| `target.text` | 非全空白的 1–256 个 Unicode 码点。逐段查精简节点展示的标签（含提升文字）、值和提示，任一段命中即可。排除资源名、隐藏文字和截断尾部。 |
| `target.role` | 精简树的 `group/text/button/input/checkbox/radio/switch/toggle/scroll/image/view` 之一。合成根和纯 `context` 包装不参与目标查询。 |
| `target.action` | 要求对象自身具备 `tap/long_press/text/swipe` 中指定的一项，含正文省略的默认动作。 |
| `target.match` | 仅随 `text` 使用。`contains`（默认包含）与 `exact`（整段相等）按 Unicode 折叠大小写。`regex` 用 Go RE2 逐段匹配，默认非锚定且忽略大小写。拒绝最小宽度为零或编译后超过 4096 条指令的模式。 |
| `state` | 仅随 `target` 使用。可选布尔 `checked/selected/enabled/focused` 和字符串 `value`（0–256 码点）。值按原样精确核对，空串有效。非输入节点不满足值要求，输入值缺失或受保护时未知。 |

`target` 至少给出 `text/role/action` 之一，所有条件都在同一对象上成立才计入目标。`state` 至少给一项，任一项明确相反即排除，否则有未知项归入 `unknown`，其余归入 `match`。无状态要求时全部目标均命中。多段文字命中同一对象只计一次。各查询入口均拒绝 `query`、`absent_query`、`query_mode` 和 `node`。`app.find` 的 `query`、`snap` 的 `node` 仍适用。

### `app` 七分支扁平矩阵

`app` 根 Schema 固定为扁平封闭对象（`properties={kind,query,reference,scope,app,target,restore_foreground,allow_borrowed,allow_stop_playback}`、`required=["kind"]`、`additionalProperties=false`），嵌套 `target` 为 `{task_id,app}`（`additionalProperties=false`）；在 `app` 内仅 `properties.query` 使用属性级二分支 `anyOf`（标量字符串或 1–16 项非空字符串数组，空白项由服务端严格解码拒绝），其余成员与根/目标对象均保持扁平无条件关键字。字段说明和工具描述按七个 kind 列出建议发送的成员。建议字段集与实际接纳集合有别。服务对下表的**生效成员**做分支语义校验。非 `find` 不接受数组型 `query`，未生效的声明成员仍须通过类型检查。即使 `target` 不生效，服务仍严格检查其嵌套键与类型，并拒绝显式 `null`。

| `kind` | 必填（除 `kind`） | 生效成员 | 消费 ready `O` | 关键补充规则 |
| --- | --- | --- | --- | --- |
| `find` | 无 | `query` | 否 | 字符串或 1–16 个非空且非全空白字符串，名称或包名子串 OR，数组按包去重（32 KiB 前缀 + `total`/`truncated`），detached `P` |
| `list` | `reference`（ready `O` 或活动原会话 `P`） | `scope`、`app` | 否 | 缺 `reference` 返回 `422 invalid_request`（`details.field="reference"`）；虚拟会话私屏非控制 live 任务除显式 `borrowed` 外均为 `owned`，主屏任务为 `shared` |
| `open` | `reference`（ready `O`）、`target.app` | 无 | 是 | 虚屏近期关闭任务复核冲突可返回 `task_lifecycle_busy`，保留 O，按 `status(P)` 核验。仅以 `target.app` 指定打开目标，顶层 `app` 不生效，不能替代 `target.app`。主屏同包前台保护返回 `409 open_refused_primary_foreground` 或 `409 foreground_unknown`，两者都不消费 `O`；复用保留原 `borrowed`，新建 `owned`，被 `singleTask` 吸回 `borrowed`（`reused=true`），留主屏 `application_moved` |
| `claim` | `reference`（ready `O`）、`target` | 无 | 是 | `target.task_id` 或 `target.app` 二选一；目标须在主屏且 root 仅含单个 leaf；`task_lifecycle_busy` 由在途迁移或活跃 `CleanupPending` 引用触发 |
| `handoff` | `reference`（ready `O`）、`target` | `restore_foreground` | 是 | `restore_foreground` 省略为 `false`（`true` 时若主屏未被其他无关应用占用则尽力将本次交还任务切到主屏前台）；虚屏 D 上唯一匹配的非控制 live 任务可交还，仍需 root 仅含单个 leaf 且无在途迁移阻挡 |
| `close` | `reference`（ready `O`）、`target` | `allow_borrowed` | 是 | 虚屏 D 上匹配的非控制 live 任务可关闭（不要求预登记）；控制 App 报 `control_ui_on_virtual_display`；`close_refused_borrowed` 附 `retry_parameter="allow_borrowed"` |
| `kill` | `reference`（ready `O`）、`target.task_id` 或 `target.app` | `allow_stop_playback` | 是 | 虚屏 D 上该包全部 live 必须为软 `owned`（含 `borrowed` 报 `kill_refused_not_owned`）；他屏同包优先 `kill_refused_task_elsewhere`；已知播放/FGS 拒绝带 `retry_parameter="allow_stop_playback"` |

<details>
<summary>展开查看：act（tap / scroll / text / 坐标手势）静态解析、5 码 422 收口与 kill 投影规则细节</summary>

[触摸目标与遮挡](interface.md#触摸目标与遮挡)与[同窗重叠四级梯队](interface.md#同窗重叠四级梯队)由 engine 统一规划。ref 优先常规避让，完全包围层在 L2 静默让位，局部重叠 L3 放行并警告；bubble 与共位仅用 L1/L2。scroll 仅在 `ACTION_DOWN` 起点判定遮挡并在二维可行域选点，`MOVE`/`UP` 允许穿过遮挡且终点仅需在屏内；L1 与 L2（含完全包围层 E、正交子滚动容器及未知轴嵌套扁平条带）共同最大化实际行程（等长优先 L1），良性区均达不到最低行程时才进入 L3 并附 `overlapped_trajectory`；具明确绘制前景且支持请求轴的外部局部滚动容器、非同视口同轴/双向子滚动容器、委托准入合成遮罩、跨窗、禁用/受保护、内部交互边界、外部小控件与 DrawerLayout 实体抽屉仍为永久禁区。重验不升级梯队，L2/L3 检查包围层 E 签名增长（正交子滚动不进 E），L3 原点段与重选均检查相关局部签名覆盖（scroll 区分内外来源与绘制/同动作证据，原段复用受新跨度超额容差约束）。静态 L1/L2 可按条件零派发重锚（`container_rebind`/`text_rebind`/`scroll_rebind`），静态 L3 不重锚。

普通坐标同窗竞争放行并警告，认领后只核对显示、前台/任务和窗口硬边界；原窗口已知而新帧未知返回 hierarchy_unavailable。坐标 scroll 保留选定容器身份与同级轨迹。double_tap/pinch 保留显示双读数、UID 与唯一最高前台应用窗口要求；pinch 范围为屏与窗口可触区，固定档位先避让、再包围层让位、最后局部评分选轴。裸 `swipe` 只在起点应用普通坐标的窗口规则，同窗节点变化不阻止派发，也不产生竞争警告。最高可触窗口同层竞争时，静态返回 `ambiguous_point`，重验返回 `target_changed`（`reason=point_changed`）。精确错误与容器选择规则以[act 契约](interface.md#6-post-apiact)为准。

`warning` 提示规划降级或运行期 text 取证事实，不改 outcome/isError；无 warning 不证明触摸命中。其 refs 属于请求的原观察，不能用来索引响应中新观察。L2 静默，同窗模态层与透明手势层、同签名等量替换及坐标同窗切页仍有不可辨别边界；按后观察核对业务效果。

1. **`text` 复合流程与失败细节**：
   - 直接合法输入框需 `role=input`、含 `text`、未禁用、`protected=false` 与正面积几何（`protected != false` 报 `target_protected` 无候选；`role=input` 缺 `text` 报 `target_not_editable`）；包装壳/占位子/共位输入按三步硬停顺序定向绑定（不绕过密码/禁用/受保护框）。
   - 原生来源唯一时可区分重复资源名，仅已聚焦且绑定成功的 ref 跳过点击。`CandidateCount==1 && Issued && !Accepted`（控件拒写）跳过读回轮询、永不进入提交，返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`），原会话有效且未超时时经 `ActTextWrite` 档判稳交付新 `ready O`（首次交付成功给消息型 `check` 核验字段，无新 `O`/重放/`status(P)` 且无阻塞时推荐 `observe({"reference":"P…"})`，STOP 返回 `409 control_revoked` 且不附 `candidate_count`）。写入获接受且即时读回吻合时立即确认；清空还可在获接受且控件上报 `hintMatchesText=true` 时确认；写后宽松刷新不要求保持焦点/启用/可见。确认仅针对取证时刻。写入阶段同屏其他聚焦编辑框不再一票否决，改记 `text_focus_conflict` warning。
   - `accepted=true` 遇读回不符/不可用一律记录 `text_readback_mismatch`（带 `stage=verify`、`reason`、`expected_len`/`actual_len`）或 `text_readback_unavailable`（`reason=node_stale|readback_timeout|readback_failed`）warning 后继续：省略 `submit` 时返回 `outcome=executed` 并附后观察；携带 `submit` 时继续进入提交阶段（无 `stage=verify` 的 `409 text_submit_not_executed` 出口）。
   - 已认领且携带 `submit` 时发布仅含 `write` 与 `submit` 两字段的 `text_input`。`submit="n..."` 依赖按钮自身新鲜重验（不再二次读回输入框），失败返回 `outcome=partial`（`409 text_submit_not_executed`、`stage=submit`）；`submit="enter_key"` 去掉内容全等校验，保留同前台、输入框存活持焦与无双焦点冲突门禁（遗留零候选重绑回写绑定状态，验证阶段已吻合而预提交读回不符/缺值时对称补记 `stage=verify` warning），门禁失败返回 `outcome=partial`（`stage=submit`）。`partial` 首次成功交付带新 ready `O` 且返回消息型 `check`，重复 `P`/冻结/交付失败且活动会话无阻塞时推荐 `observe({"reference":"P…"})`。
   - `submit="enter_key"` 在 `outcome=executed` 且后观察成功时，零额外 RPC 检测同源非密码输入框是否新增单个换行符（`\n` 或 `\r\n`）；命中时保持 `outcome=executed` 并追加 `warning(code="text_enter_newline", stage="submit", reason="newline_inserted")`（无长度、无 `refs`）。
   - `text_readback_mismatch` 的 `suspected_decorated_prefix` 表明本次写前提示态显示的文字完整出现在请求全文之前。该前缀可能属于真实正文。覆盖写入仍可能报 `length_changed`。遇到读回警告、`text_enter_newline` 或 `partial`，先读 `text_input`、警告与新观察，错误结果不保证附图，必要时用 `snap` 严格核对节点。核清全文、目标、提交状态和授权后只补确定未派发的提交点击（不要重复按回车或重写文字）。提交不明时先核对首响新 `O` 和页面回执，无新 `O` 时遵循 `recovery`，传输漏收时用原 `P` 查 `status(P)`，有重复风险时停止。草稿保持未提交。
   - `focus_unconfirmed`（聚焦点击已派发、写入未尝试）：聚焦回执已终止但绑定失败返回 `409 text_target_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`），在原会话有效且未超时时经短暂判稳交付新 `ready O`，首次响应附 `observation` 并给消息型 `check`；聚焦回执未知或报错返回 `504 action_result_uncertain`（`stage=focus`、`reason=focus_unconfirmed`、`outcome=uncertain`），按回执分档判稳并尝试交付。两类分支交付失败、重放或 `status(P)` 不附 `observation`，活动会话无阻塞时推荐 `observe({"reference":"P…"})`（否则消息型 `check`）；STOP/撤权优先返回 `409 control_revoked`。
   - 阶段错误的 `error.details` 含 `stage`、`reason`、`dispatch`（固定 `focus`/`write`/`submit` 三键）及可选 `candidate_count`。文本模式写作 `error.details=<紧凑 JSON>`。详见 [接口契约 §6](interface.md#6-post-apiact)。
2. **`kill` 结果边界**：按核验 Android 用户执行一次 `am force-stop --user <id> <pkg>`，按固定顺序投影 `package`、`android_user_id`、`source_task_id`、`target_task_ids`、`display_id`、`remaining_task_ids`、`target_pids`、`killed_pids`、`remaining_pids`、`restarted`、`package_state`（`stopped_at_check`/`still_present`/`unknown`），保留缺席、显式 `null` 与 `[]` 差异，不为展示额外扫描设备。

八种 `act` 认领后返回 `uncertain` 时均尝试交付新的可操作 `O`。请求 `image=true` 且首响成功交付带图的新 `O` 时，即使 `isError=true` 也附图片内容块。先读首响中的观察，无新 `O` 时遵循 `recovery`（活动会话无阻塞时通常推荐 `observe({"reference":"P…"})`）。重复 `P` 或终态查询不重采。`action_completion_unknown` 提示原输入可能迟到生效，即使 `quality.state=stable` 也不能据此重复操作。判稳预算耗尽仍可交付合法帧，详见[动作契约](interface.md#6-post-apiact)。

</details>

---

## 3. 结果投影

三种结果模式共享同一确定性 `(canonical A, CallToolResult.IsError, ImageContent)`，模式仅决定表示形式：

| 模式 | `content` | `structuredContent` |
| --- | --- | --- |
| **`text`（默认）** | 紧凑 `result v4` 文本与图片 | 不发送 |
| **`both`** | 紧凑 `result v4` 文本与图片 | 完整无损 `Result` JSON（无 base64） |
| **`structured`** | 图片（成功无图时 `[]`）；`isError=true` 时附最小 `diagnostic v1` | 完整无损 `Result` JSON（无 base64） |

- **文本 vs 结构化分工**：`text`/`both` 中的 `result v4` 为上下文效率做紧凑投影，省略 `observation.quality`/`origin`/`revision`/`actionable_until`、`session.agent`、`inspection.origin`、默认 `image/jpeg` 与紧凑行内时间戳的日期/纳秒部分（`inspection` 头部与 `timeline` 保留完整 RFC 3339），并将 `effect` 三态投影为单行 `effect=observed`、`effect=not_observed` 或 `effect=unknown`。`/api/*` 与 `structuredContent` 100% 保留全部审计字段与三态；base64 仅存在于 HTTP `observation.image.base64`/`image.base64` 与 MCP `ImageContent.data`。
- **`structured` 错误辅助（`diagnostic v1`）**：以 `diagnostic v1 is_error=true` 开头、`end diagnostic` 结束，摘要操作号、状态、outcome、phase、恢复等解释字段。`wait` 仅列 `trigger` 和 `elapsed_ms`。不展开 `app` 列表，保留 `watch` 的非图像摘要字段。

每条 warning 在 auto_recovery 之后独占一行，固定键序为 `code` → `stage` → `reason` → `expected_len` → `actual_len` → `refs`：
`warning code=<code> [stage=<stage>] [reason=<reason>] [expected_len=<n> actual_len=<m>] [refs=n1,n2]`
code 为 `action_assumed` / `ambiguous_point` / `overlapped_point` / `overlapped_trajectory` / `text_focus_conflict` / `text_readback_mismatch` / `text_readback_unavailable` / `text_enter_newline`，最多五条且 code 不重复，每条 refs 最多三个，`action_assumed` 必须仅列原目标；各 code 的字段约束见 [接口契约 §2](interface.md#2-结果分层与错误)。非法或未知结构整字段退回 `json v1 path="/warnings" value=...`，不半渲染。三模式共享同一 warning 事实，running 不输出，终态首次响应与重放一致。

以下示例中，请求和写前提示态原文各有 4 个码点。读回值符合[疑似前缀的全部条件](interface.md#6-post-apiact)，文本模式输出一行警告。

```text
warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8
```

若该次请求携带 `submit` 且提交阶段安全门禁通过，写入与提交均继续完成并返回 `outcome=executed`（`isError=false`），仅附带该警告及对应 `note text_prefix`。若 `submit="enter_key"` 且后观察检测到单换行插入，同样保持 `outcome=executed`，并输出 `warning code=text_enter_newline stage=submit reason=newline_inserted` 与 `note text_enter_newline`。

### `isError` 判定口径

`isError` 表达“本次工具调用是否达成请求”，**不改写已确认的执行事实**：

| 事实 | `isError` |
| --- | --- |
| 主动作 `executed`，仅后观察/图片/清理独立失败（含 `shell` 自然非零退出码） | `false` |
| `act` 带 `wait_for`，动作 `executed`，等待超时或后观察失败（含 HTTP 503） | `false`，分别检查 `wait` 和 `observation` |
| `act` 请求了 `watch`：主动作 `executed`，`act_watch=failed` 或最终树失败 | `false`（动作事实优先；分镜与树各自报告） |
| 主动作 `not_executed` / `uncertain` / `partial`（复合 `text` 写入已确认、提交确定未派发） | `true` |
| `observe` / `wait_for` 发布出合法核心 `O`（含仅缺图或 `wait_for` 到期未命中） | `false` |
| `observe` / `wait_for` 无合法核心 `O`（含仅有只读图、验证失败或准入错误） | `true` |
| `snap` 完整交付顶层图片与 `ImageContent` | `false`（失败、重复 `P` 无图摘要、取消为 `true`） |
| `watch` 完整交付分镜图与 `watch` 摘要 | `false`（失败、重复 `P` 无图摘要、取消为 `true`） |
| `status` 正常返回查询事实（含 `request_closed` 或 `query_cancelled` 无错摘要） | `false` |
| `status` / `end` 返回 `operation_unknown` | `true` |
| `diagnose` 证据不足或覆盖有限 | `false` |
| `inspect` 内容不可用或协议/准入错误 | `true` |
| `start` 已建会话但首观察失败 | `false`（主操作 `executed`） |
| `app` 查询（`find`/`list`）完整或无错摘要 / 5 种变更 `outcome=executed` | `false`（查询或变更本身取消均 `true`） |
| 任意 MCP 调用被取消（含原结果已确认 `executed`） | `true`（保留原事实） |

### 3.1 `result v4` 外壳、投影顺序与省略清单

`text`/`both` 文本统一使用 `\n`（无 `\r`、无多余空行），以头行开始、`end result` 结束：

```text
result v4 <ok|err> [op=<P>] [state=<operation_state>] [outcome=<outcome>] [phase=<phase>]
...
end result
```

- 文本头的 `op`、`state` 分别对应结构化的 `operation_id`、`operation_state`。排队时 `status(P)` 的文本头为 `state=running phase=queued`，对应结构化的 `operation_state=running` 与 `phase=queued`，表示仍在等工作位。
- `outcome=` 仅在 `ok`、`executed` 且头行无 `state=` 时省略；错误、`not_executed`、`uncertain`、`partial` 与带 `state=` 重放摘要均显式输出。
- `O`/`P` 形态为 `O4821_85` / `P7391_12`（4 位 `1000`–`9999` 实例标签 + `_` + 序号）。

#### 固定成员输出顺序

1. 动作与状态控制标量：`effect=<observed|not_observed|unknown>`、`text_input write=… submit=…`（仅两字段）、`target_reference=`、`request_closed=<true|false>`（永不省略）、`blocking_operation_id=`、`can_start=`、`blocking_code=`、`start_operation_id=`、`observation_state=`、`input_state=`、`auto_recovery strategy=<transient_retry|text_rebind|container_rebind|scroll_rebind> [original_ref=…] [recovered_ref=…] attempts=…`、紧随其后的 `warning code=… [stage=…] [reason=…] [expected_len=… actual_len=…] [refs=n1,n2]`；
2. `notify` 聚合行与错误子行；
3. 顶层 `image` 行与错误子行；
4. `watch` 摘要行（成功的首响紧随图片；重复 `P`/`status(P)` 只带摘要）；`act_watch` 行（`complete` 首响紧随分镜图；`failed` 另带 `act_watch.error` 子行；重复 `P`/`status(P)` 只带对象摘要）；
5. `session` 行；
6. `obs` 行、`obs.image`/`obs.error` 子行与普通树块；
7. `inspection` 补看块；
8. `app` 行与 `app_items v1`、`app_tasks v1` 块；
9. `shell v2` 块；
10. `wait` 行；
11. `diagnosis` 首行、分组行与可选的 `performance v1`、`stages v1`、`slowest v1`、`events v1`、`timeline v2` 块；
12. `cleanup` 行与错误子行；
13. `error` 行；
14. `recovery` 行；
15. 其余未登记成员按 `json v1` 兜底（各字段解析失败时的内联 `json v1` 行也可出现在上述对应段落原位）；
16. 派生 `note` 尾段（0–3 行，独立尾段 rank `26`）：位于所有正文行、块、`recovery` 与全部 `json v1` 兜底行之后、`end result` 之前。

#### 显式省略清单

| `Result` 路径 | 文本处理 | 理由与条件 |
| --- | --- | --- |
| `outcome` | 省略 | 仅 `ok`、`executed` 且无 `state=` 时 |
| `observation.status` | 省略 | 仅 `complete`；`partial`/`failed` 显式 |
| `observation.origin` | 始终省略 | 恒等于 `start` 时的 `session.origin` |
| `observation.revision` | 始终省略 | 内部递增版本 |
| `observation.actionable_until` | 始终省略 | 由服务端裁定，精确值见 `structured` |
| `observation.quality` | 始终省略整对象 | 审计数据保留在 `structuredContent` |
| `effect` | 存在即显式 | 三态均输出；形状非法按 `json v1` 兜底 |
| `observation.screen` | 条件省略 | 仅当顶层 `session` 非空或无树时输出（`rotation != 0` 恒输出 `rot=<1\|2\|3>`） |
| `image.media_type` / `observation.image.media_type` | 省略 | 仅 `image/jpeg`；非 JPEG 写 `media=<type>` |
| `session.agent` | 始终省略 | 单一固定 Agent 名 |
| `inspection.origin` | 始终省略 | 补看块头已带 `observation=<O>` |
| 紧凑行内时间戳（`image`/`session`/`obs`/`app`） | 截断为结构化值自带的本地钟面 `HH:MM:SS` | 结构化值已含手机 UTC 偏移；秒级时序足够；非 RFC3339 原样保留或走 `json v1`；`inspection` 头部与 `timeline` 保留完整 RFC 3339（含偏移） |

<details>
<summary>展开查看：词法规则、双引号转义与 json v1 兜底规范</summary>

- **无引号 token**：须非空且不含 `<= U+0020`、`=`、`"`、`\`、`U+007F` 或非 ASCII 字符；非法值回退为 `json v1 path="<绝对 RFC 6901 Pointer>" value=<紧凑 JSON>`（`~`→`~0`，`/`→`~1`）。
- **双引号文本负载**：`error`、`diagnosis.summary`、`app_items` 名称与 `note` 文本使用严格单行 JSON 字符串，转义 `\n`/`\r`/`"`/`\` 与控制字符；`note` 文本恒为纯可打印英文 ASCII 受控常量。
- **块分帧规则**：块前恰 1 个空行，相邻块间恰 1 个空行，块后接行无多余空行。compact 树头不带计数。`inspect v5` 保留节点和条目计数，查询另有匹配数。`events` 与 `output_bytes` 分别用于时间线和命令输出。

</details>

#### `result v4` 派生 `note` 行（尾段 rank `26`）

- **文法与尾段硬边界**：每行形如 `note <kind> "<单行 JSON 字符串>"`（`note` 与 `<kind>` 之间、`<kind>` 与引号之间各恰 1 个空格），每条独占一行。`<kind>` 只能取下表的 10 个值之一，双引号内为严格单行 JSON 字符串且解码后必须逐字等于该 `<kind>` 的受控文本常量。一旦某次解析遇到首条 `note ` 行，直到 `end result` 之前只允许继续出现合法 `note ` 行：其后出现空行、块、正文行、`recovery` 或任何 `json v1` 行均非法。解析方还必须拒绝未知 `kind`、重复 `kind`、表序非严格递增、超过 3 条、文案与 `<kind>` 不符，以及相对规范事实缺漏或多余的 `note`。
- **触发事实来源与去重截断**：只根据本次**通过规范渲染（未退回 `json v1` 兜底）**的字段状态推导；唯一例外是 `image.error` 存在性标记——规范 `image.error` 行与 `json v1 path="/image/error"`（路径精确等于 `/image/error`，不含 `/observation/image/error` 或 `/image/error/details`）均置位，用于抑制 `crop_map`/`contact_sheet`。整字段退回 `json v1` 时不置对应规范标记（例如 `/warnings`、`/image`、`/watch`、`/act_watch`、`/wait` 或头行 `phase`/`operation_state` 兜底，以及 `obs.image` 内嵌字段），也不从 `json v1` 值反推。同一 `kind` 最多 1 条；同时命中超过 3 条时按下表顺序截断取前 3 条。常规无信号响应输出 0 条（`end result` 前无 `note` 行）。
- **模式边界与事实等价**：`note` 只在 MCP `result v4`（`text` 与 `both` 模式）输出，不进入 HTTP `/api/*` JSON、`structuredContent`、`structured` 模式的非错文本（`structured` 非错不附文本块）、`diagnostic v1` 或事件日志/账本；`note` 行也不向文本解码对象写入虚拟 JSON 键，同一响应的文本投影与结构化 `Result` 底层事实保持等价。终态重放与 `status(P)` 若只含冻结摘要而无顶层 `image`/`watch`/`act_watch` 图段，按其实际规范渲染段重新判定（无图摘要不触发 `crop_map`/`contact_sheet`；排队中 `status(P)` 的规范头行 `state=running phase=queued` 触发 `queued`）。

| 表序 | `<kind>` | 精确触发条件（规范渲染事实） | 受控英文提示文本（引号内原文） |
| ---: | --- | --- | --- |
| 1 | `crop_map` | 规范顶层 `image` 存在、无 `image.error`（含 `/image/error` 兜底）、含 `width>0`/`height>0` 的 `WxH` 段且含有效 `crop=[l,t,r,b]` 段 | `map image pixel (x,y) to screen: (floor(l+(x+0.5)*(r-l)/W), floor(t+(y+0.5)*(b-t)/H)); do not rotate; input needs a ready O` |
| 2 | `contact_sheet` | 规范顶层 `image` 存在、无 `image.error`（含 `/image/error` 兜底），且存在规范顶层 `watch ` 行或 `status=complete` 的规范 `act_watch ` 行 | `contact sheet frames are tiled and scaled separately; never use sheet coordinates as screen coordinates` |
| 3 | `text_enter_newline` | 规范 `warning ` 段（整体 `warnings` 通过校验未兜底）中存在 `code=text_enter_newline` | `ENTER inserted a newline in the editor instead of submitting; check the latest O and tap the send/publish button rather than repeating ENTER` |
| 4 | `text_prefix` | 规范 `warning ` 段（整体 `warnings` 通过校验未兜底）中存在 `code=text_readback_mismatch` 且 `reason=suspected_decorated_prefix` | `readback equals pre-write hint plus requested text; prefix may be real; never strip or blindly rewrite; verify visible text and submission state on latest O or strict snap before acting again` |
| 5 | `text_readback` | 规范 `warning ` 段中存在 `code=text_readback_unavailable`，或存在 `code=text_readback_mismatch` 且 `reason != suspected_decorated_prefix` | `write accepted without exact readback confirmation; verify the field and submission state on latest O or strict snap before acting again; never rewrite blindly` |
| 6 | `text_focus_conflict` | 规范 `warning ` 段中存在 `code=text_focus_conflict` | `another editable field also reported focus; verify the intended field on latest O before submitting` |
| 7 | `touch_warning` | 含 `action_assumed`，与其他触摸警告并存也只出这一条提示 | `action assumed; warning refs belong to the request O, not the new O; verify which control responded before retrying` |
| 7 | `touch_warning` | 不含 `action_assumed` 且规范 `warning ` 段中存在 `code` 为 `ambiguous_point`、`overlapped_point` 或 `overlapped_trajectory` | `warning refs belong to the request O, not the new O; verify which control responded on the new O` |
| 8 | `queued` | 规范头行含 `state=running` 且含 `phase=queued`（两者均规范拼入头行、未走 `headerFallbacks`） | `still waiting in the read FIFO (6 items, 45s); device capture has not started yet` |
| 9 | `wait_timeout_met` | 规范 `wait ` 行含 `trigger=timeout` 且含 `condition=met` | `target condition is met on this frame despite timeout (e.g. stability pending); check the tree before repeating` |
| 10 | `wait_timeout` | 规范 `wait ` 行含 `trigger=timeout` 且 `condition` 不是 `met`（含 `unmet`/`unknown` 及省略 `condition=` 的终帧失败或纯稳定超时） | `wait timed out without cancelling any executed action; read the returned frame or recover a missing observation before waiting again` |

`crop_map` 文本中的 `l,t,r,b` 取自规范 `crop=[l,t,r,b]`（`O.screen` 原屏像素半开边界），`W`/`H` 为该行 `image` 的 JPEG 像素宽和高（如 `1024x683` 中的 `1024`、`683`），`(x,y)` 是 JPEG 图内像素坐标；`x+0.5` 取像素中心后乘缩放比再向下取整映射回原屏，不旋转图片。

### 3.2 对象行

- **观察行 `obs`**：首个不含 `=` 的字段即为完整 `O`：
  ```text
  obs [<O>] [status=<partial|failed|…>] [fg=<前景>] [at=HH:MM:SS] [tree_change=…] [visual_change=…] [screen=<W>x<H>[@<display_id>]] [rot=<1|2|3>] [missing=<a,b>]
  ```
  - `fg`：`<package>#<task_id>` / `<package>` / `#<task_id>` / `present` / `none` / `unknown(<reason>)`；
  - `tree_change` 可取 `unchanged`、`detail_only` 或 `matched_base`。空差分相对于指定 full 基线。
  - `visual_change` 可取 `unchanged`、`minor`、`major` 或 `unknown`。前三级描述采样差异，末项表示比较不可靠。省略时没有比较结论，例如虚屏渲染器明确报告尚无首帧时。`act` 完整执行并交付后观察树时（含 `act.wait_for` 选中的终帧），按[观察契约](interface.md#observation-与-quality)输出这两个可选字段。
  - 动画会干扰比较，任何等级都不能单独作为重复输入的依据。调用方按视觉细节需求选择 `snap`，按预期内容选择 `wait_for`。文本头仍为 `result v4`，解析器须按当前契约识别观察列与等待行。节点行的 `hint` 仍表示控件提示文字。
- `focus_unconfirmed` 首次响应可附新 `ready O` 并给消息型 `check`；重放与 `status(P)` 不附 `observation`，活动会话无阻塞时输出 `recovery check observe({"reference":"<P>"}) "Check which field has focus before entering text."`。
- **`text_input` 与 `partial` 示例**：
  ```text
  result v4 err op=P7391_14 outcome=partial
  text_input write=executed submit=not_executed
  obs O4821_77 fg=com.android.settings at=22:05:13

  tree v8 full

  n1 root 0,0,1080,2400
   n2 input "搜索" value="周杰伦" hint="输入关键词"
   n3 button "搜索"
  end tree
  error text_submit_not_executed "文字已写入、提交未执行（提交目标或上下文未确认）；若已返回新 O 请先读新页（否则按 recovery 刷新）核对全文与按钮，仅确认未提交且授权仍在时单独补交，勿重写文字"
  error.details={"stage":"submit","reason":"submit_target_unconfirmed","dispatch":{"focus":"not_attempted","write":"dispatched","submit":"not_attempted"}}
  end result
  ```
- **`auto_recovery` 示例**（`transient_retry`/`text_rebind`/`container_rebind`/`scroll_rebind`；`recovered_ref` 仅用于诊断本次恢复，纯坐标省略 ref；`attempts` 为 `1` 或 `2`，`1` 表示第 1 帧已直接重锚）：
  ```text
  auto_recovery strategy=text_rebind original_ref=n7 recovered_ref=n19 attempts=1
  auto_recovery strategy=scroll_rebind original_ref=n3 recovered_ref=n8 attempts=1
  ```
- **`snap` 的图像投影**。例如 `{"reference":"O1"}` 读取整屏，`{"reference":"O1","region":[600,100,1800,900]}` 获取局部。`text` 交付 `result v4` 文本，`structured` 交付元数据，`both` 同时交付，三种模式都另附且只附一份 JPEG `ImageContent`。以下为两次独立响应的 `image` 行和对应结构化字段示例（第二行含 `crop` 且无 `image.error` 时，完整 `result v4` 尾段还会在该行之后的末尾 `end result` 前输出表序 1 的 `note crop_map` 行）。

  ```text
  image 461x1024 read_only screen=1080x2400@115 at=09:08:12
  image 1024x683 read_only screen=2400x1080@115 rot=1 crop=[600,100,1800,900] at=09:08:13
  ```

  ```json
  {"operation_id":"P1","image":{"width":461,"height":1024,"media_type":"image/jpeg","read_only":true,"screen":{"width":1080,"height":2400,"display_id":115,"rotation":0},"captured_at":"2026-11-18T09:08:12Z"}}
  ```

  ```json
  {"operation_id":"P2","image":{"width":1024,"height":683,"media_type":"image/jpeg","read_only":true,"screen":{"width":2400,"height":1080,"display_id":115,"rotation":1},"crop":[600,100,1800,900],"captured_at":"2026-11-18T09:08:13Z"}}
  ```

  `crop` 仅用于局部 `snap`，位于可选 `rot` 之后、`at` 之前，四整数之间无空格。按选区宽高和 JPEG 尺寸分轴换算，再加左上角偏移，不重复旋转。`screen` 始终为整屏。失败、取消和无图摘要不附 `image` 行、`crop` 或图片块，`snap` 的 `isError` 为 `true`。

- **核心单行模板**：
  - `notify [id=…] [saved=…] [state=…]` / `notify.error …`（成功时 `state=queued`）
  - `image [<W>x<H>] [read_only] [media=…] [screen=<W>x<H>[@<id>]] [rot=…] [crop=[l,t,r,b]] [at=HH:MM:SS]`（单帧图长边上限 `1024`，如 `1080×2400` → `461×1024`；`watch` 分镜长边上限 `2048`；均只缩小不放大）
  - `session <state> mode=<mode> origin=<origin> [started=…] [expires=…] [ended=…] [reason=…]`
  - `wait trigger=<trigger> [observation=<O> condition=<met|unmet|unknown>] [matches=[…] total=<M>] [target_total=<T>] [unknown=[…] unknown_total=<U>] [truncated=true] elapsed_ms=<ms>`
  - `watch fps=<fps> frames=<captured>/<requested> dropped=<n> grid=<cols>x<rows> elapsed=<ms>ms offsets=<o0>,…ms`
  - `act_watch status=<complete|failed|not_started> [start_after=<ms>ms] [to_tree=<ms>ms] [fps=… frames=<captured>/<requested> dropped=<n> grid=<cols>x<rows> elapsed=<ms>ms offsets=<…>ms]` / `act_watch.error <code> "<message>"`
  - `cleanup <state> [exec=…] [tasks=…] [recents=…] [display=…]` / `cleanup.error …`
  - `error <code> "<message>"` / `error.details=<紧凑 JSON>`
  - `recovery <action>[ <tool>(<compact-json-args>)][ <json-quoted-message>]`
- **`app` 行与列表块**：
  - 单行头：`app <kind> [pkg=…] [task=…] [user=…] [src_task=…] [target_tasks=…] [src_display=…] [display=…] [remaining_tasks=…] [ownership=…] [reused=…] [state_preserved=…] [fg_restore=…] [complete=…] [target_pids=…] [killed_pids=…] [remaining_pids=…] [restarted=…] [package_state=…] [total=…] [truncated=…] [fg=…] [at=…]`（`state_preserved` 仅在 `open`/`claim`/`handoff` 输出的可空布尔：新建为 `false`，证据不足或结果未确认为 `null`；`true` 仅表示同任务前后任务记录组件未变——同屏复用另核所在显示 ID、`claim`/`handoff` 另核包名——不保证任务内页面或顶层 Activity 未重置；`open`/`claim` 请以随附后观察核对实际界面，`handoff` 随附的为原虚拟屏后观察）
  - `app_items v1 kind=find|list count=<n> ... end app_items`
  - `app_tasks v1 count=<n> ... end app_tasks`
- **诊断**使用 `diagnosis summary="…" coverage=… truncated=… [events_limited=true] [arithmetic_limited=true] [op=…] [outcome=…]`。首行 `op` 对应 `operation`。分组行使用 `diagnosis.<组名> key=value`，`operation_info` 写为 `diagnosis.operation`，观察的 `id` 写为 `O`，`warnings` 逐条写为 `diagnosis.warning`。计数映射、`issues`、`historical_issues`、`schedule`、`timing_ms` 使用 `diagnosis.<组名>=紧凑 JSON`。结构化与文本共享同一份[诊断结果](interface.md#post-apidiagnose)。
- 块头依次为 `performance v1 unit=ms`、`stages v1 unit=ms`、`slowest v1 entries=N`、`events v1 entries=N`、`timeline v2 events=N`，行前缀为 `perf`、`stage`、`slow`、`event`、`event`，以 `end <块名>` 结束。时间线逐行使用紧凑 JSON，保留完整时间戳。来源、慢操作与代表事件用 `op` 表示 `operation_id`，分支另列 `action`。代表事件把 `kind` 与 `code` 合为一项，例如 `wait=timeout`。

#### 等待终帧与重放

独立等待和动作后等待使用同一行 `wait`。先读 `outcome` 判断动作，再读 `trigger` 和实际页面。页面可能原先就满足条件。若已返回的观察仍显示加载中，可基于它单独等待，避免再次点击。没有新 O 时遵循 `recovery`。动作确认前或等待提前失败且无触发原因时不附 `wait`。发布后结案前撤权或工作截止时，只保留已提交的历史摘要。

`trigger` 记录结束原因。目标等待达到判据时取 `exists/absent/unique`。单独等稳定取 `stable`。既无目标也不要求稳定时，延时后只采一次，取 `elapsed`。条件或稳定门到期、达到采样保护上限时取 `timeout`。`elapsed_ms` 从等待开始计到发布或验证失败，包含终帧采集时间。独立等待在工作准入完成时开始。动作后等待单独计时，`timeout_s` 只约束等待窗口。

- 有目标且成功发布 O 时，正文的 `observation` 对应 `wait.observation_id`。首次交付观察时与 `observation.id` 一致。`condition` 只判断终帧的目标条件，独立于稳定门和退出原因。因此可以同时出现 `trigger=timeout` 和 `condition=met`。稳定性见结构化 `observation.quality`。
- 针对可读的完整精简快照，`matches` 是明确满足的编号，零个也写 `[]`。`total` 是命中总数。有 `state` 时附筛选前的 `target_total`。有未知项才附 `unknown` 和 `unknown_total`。两份列表各按前序取前 20 个，文本用空格分隔，任一超出才附 `truncated=true`。编号属于终帧 O，空差分也适用，树行不带标记。
- 只有合成根或纯包装的树，目标判断为 `unknown`，省略列表和计数。无目标或验证失败未发布 O 时，若已有退出原因，`wait` 只给 `trigger` 和 `elapsed_ms`。`status(P)` 或重复 P 只重放冻结的摘要，不附旧树、不恢复输入权。

例如，`until="unique"` 要求只有一个目标且满足状态。两个同名开关中一个已关，另一个状态未知，判定不唯一。以下为同一份 `wait` 的正文和结构化结果。

```text
wait trigger=timeout observation=O4821_78 condition=unmet matches=[n7] total=1 target_total=2 unknown=[n9] unknown_total=1 elapsed_ms=5020
```

```json
{"trigger":"timeout","observation_id":"O4821_78","condition":"unmet","matches":["n7"],"total":1,"target_total":2,"unknown":["n9"],"unknown_total":1,"elapsed_ms":5020}
```

上例规范 `wait` 行满足 `trigger=timeout` 且 `condition=unmet`（`!= met`），完整 `result v4` 尾段因此在 `end result` 前附带表序 10 的 `note wait_timeout` 行；若同行 `condition=met` 则附带表序 9 的 `note wait_timeout_met` 行。

#### `recovery` 规范行

`recovery` 在 `result v4` 中与 `structuredContent.recovery` 保持 1:1 无损等价，文本投影层不做任何引用猜测、改写或回退。各段之间以单个 ASCII 空格分隔；`action` 必填，`call` 与 `message` 按需各自整段省略。`call` 写作 `<tool>(<单行紧凑 JSON 对象>)`，`arguments` 按固定键序 `kind`、`reference`、`scope`、`wait_ms` 输出（跳过缺席项）；`message` 为严格 JSON 双引号字符串（1–192 字节单行可打印 ASCII 受控常量）。非法、缺失、空对象、`null` 或未知结构的 `recovery` 整字段回退为 `json v1 path="/recovery" value=...`。完整动作与调用子集约束见 [接口契约 §2](interface.md#recovery-成员与语义)。

```text
recovery retry
recovery revise "Choose a node from the referenced observation."
recovery check status({})
recovery check status({"reference":"P123","wait_ms":5000})
recovery check observe({"reference":"P123"}) "Check the current screen without repeating the action."
recovery check app({"kind":"list","reference":"P123","scope":"session"})
recovery check "Verify the previous effect before attempting it again."
recovery user "Ask the user to unlock the device."
recovery stop
```

### 3.3 树块

普通观察只用两种块头，`tree v8 full` 和 `tree v8 delta base=<完整 O>`。块头后留一个空行，每深入一级缩进一个 ASCII 空格。最后一行后直接写 `end tree` 并换行。差分与[结构化结果](interface.md#tree-与-delta)使用相同的声明，正文编码只需要当前结果，不读取历史观察。

以下是三次独立响应。先保留 `O4821_72` 这份 full。

```text
result v4 ok op=P7391_12
obs O4821_72 fg=com.example.music#177 at=22:05:11

tree v8 full

n1 root 0,0,1080,2400
 n10 group "歌单"
  n11 button "晨跑"
  n12 button "阅读"
  n13 button "旅行"
  n14 button "睡前"
  n15 button "通勤"
  n16 button "午后"
  n17 button "运动"
end tree
end result
```

`O4821_73` 选中“晨跑”，把“阅读”移到新增的“特别关注”组，并移除“旅行”。

```text
result v4 ok op=P7391_13
obs O4821_73 fg=com.example.music#177 at=22:05:12

tree v8 delta base=O4821_72

updates
 n11 button "晨跑" selected=true

children n10
 rest - n12 n13
 n20 group "特别关注"
  refs n12
  n21 button "学习"
end tree
end result
```

`n10` 的孩子依次为 `n11 n14 n15 n16 n17 n20`。`n20` 的孩子依次为 `n12 n21`。下面的空差分仍然引用 `O4821_72`，因此“晨跑”恢复未选中，“阅读”和“旅行”恢复原位，“特别关注”及“学习”消失。

```text
result v4 ok op=P7391_14
obs O4821_74 fg=com.example.music#177 at=22:05:14 tree_change=matched_base

tree v8 delta base=O4821_72

end tree
end result
```

#### 按指定 full 读差分

- 顶格先写至多一个非空 `updates` 块，再按父 ref 数值递增写 `children` 块，块间恰有一个空行。没有声明的块省略。全部省略时，树头与 `end tree` 之间恰好一个空行。
- `updates` 下每行缩进一格，按 ref 数值严格递增。每行给出一个已有节点的完整自身属性，不能嵌套孩子。未列节点沿用自身字段。父节点可同时出现在 `updates` 和 `children` 中。
- `children n10` 下面按最终次序列出直接孩子，每个已有父至多一块。没有该块时沿用原序列。清空写 `children n10 []`，下面不能再挂任何行。裸块头无效。
- 列表中的普通行定义新节点，可在其下缩进一格定义新孩子或引用已有节点。`refs n12 n13` 在当前位置依次接入两个基线节点。单项也写 `refs`，相邻引用合写。每个新 ref 只在接入位置定义一次。
- 已有父列表可写一次 `rest`，在该位置按原顺序展开剩余的基线直接孩子。先看完整个同层列表，排除所有同层 `refs` 点名的原孩子，包括写在 `rest` 之后的。`rest - n12 n13` 再排除原孩子 `n12` 和 `n13`。嵌套在新父下的 `refs` 不会替外层排除，故示例需要显式排除 `n12`。
- 没有 `rest` 就只保留所列孩子。新父内部禁止 `rest`。`refs` 和 `rest` 都不能有孩子。读完全部声明才从原根检查最终归属。排除只解除原父子关系，重新接入的旧节点仍可使用自己的更新与孩子。
- 每份差分都独立还原到 `base` 指定的原始 compact full。缺失该 full 时用有效引用请求 `observe(full=true)`。输入只用当前可用的 ready O。选择规则见[基线池](architecture.md#fulldelta-与基线池)。
- 空差分表示当前 compact 与该 full 相同。普通节点只改变已知位置，或仅改变已被省略的资源名时也可能收到空差分。`act` 的 `tree_change` 另行比较动作前后内容与语境，不能从空差分推导 `unchanged`。

#### 核心读树规则

[装饰摘要](interface.md#装饰摘要)沿用 `tree v8` 的两段标签，例如 `n4 "数字 0-9" "×100"`。查询按段匹配，每个摘要只计一个对象，`inspect v5` 不展开成员。摘要无动作，不支持冒泡或严格节点截图。短名含 `obfuscated`（ASCII 忽略大小写，如 `0_resource_name_obfuscated`）的资源占位名在完整公开树和详情中也省略。

- 每个普通节点行依次写 `n<ref> [<role>] [<l,t,r,b>|@|-] "label"… value="…" hint="…" 动作词 等级 标志`。首列若为未加引号的角色词，优先按显式角色解析，包括 `text`。省略角色时，以引号字符串开头推知 `text`，其余情况推知 `view`。引号中的 `"rest"` 或 `"refs"` 都是文字。
- `button` 默认 `tap`，`input` 默认 `text`，`scroll` 默认 `swipe`。没有该动作时在动作列末尾写 `!tap`、`!text` 或 `!swipe`。省略的默认动作按 `tap → long_press → text → swipe` 的次序插回，已显式给出的动作不重复插入。
- 先恢复动作，再读 `tap_confidence`。完整树、更新行和新增行都遵循相同默认值。有 `tap` 且未写等级即 `native`，无 `tap` 就没有等级。其他等级在动作词和否定词后写 `tap_confidence=declared` 或 `tap_confidence=inferred`。例如 `n7 button "收藏" tap_confidence=inferred enabled=false`。若更新为 `n7 button "收藏"`，它就恢复原生点击和启用状态。`n7 button "收藏" !tap` 表示无点击。详细节点须显式写 `tap`。
- 仅 `root` 和 `scroll` 写已知矩形 `l,t,r,b`。与同一定义内最近一个有矩形的严格祖先四边全等时写 `@`。每个更新行和每棵顶层新增子树独立起算，不能从基线、指令行、另一行或 `refs` 借框。其他角色位置已知时省略几何列。任意角色位置未知时写 `-`。例如 `n7 view "详情" tap` 显式给出角色，`n7 - "详情"` 的默认角色也是 `view`。
- **完整性检查。** 核对版本、字段和块序、缩进及结束标记。缺少 `end tree`、`end inspect` 或 `end result` 时不要据此操作。可使用 `structured` 或收窄 `inspect` 范围。仅有结束标记不能发现中间缺行，`both` 模式可从结构化结果重新编码并核对整个树块。

<details>
<summary>展开查看状态、标签和卡片的读法</summary>

1. 标志顺序为 `enabled=false|null`、`focused`/`selected`/`protected` 的 `true|null`、`checked=true|null`、`axis=x|y|both`、`resource="…"`、`truncated=true`、`context`。省略 `enabled` 即已知为真，省略其他四个状态即已知为假。更新行未写 `resource` 就没有短名。
2. 有动作的非输入、非上下文节点，超过 250 个 Unicode 码点的标签段截取前 250 个码点，置 `truncated=true`。被动正文、`input.value` 和从被动文字提升的标签保留全文。历史 full 的 `chain [n2 n3]` 可展开，差分只使用普通节点。
3. 纯文字孩子可按序并入父按钮。满足[封面卡片条件](interface.md#node)时，卡片有自己的标签，角按钮仍是独立目标。例如 `n7 button "本周精选" "城市漫步"` 下缩进一格的 `n9 tap` 仍需单独定位。父标题不能说明子按钮的功能。
4. 自身或被动分支中有含 Unicode 字母且不含十进制数字的标签段或提示时，可省去非空资源短名。文字不会越过独立动作节点向上传递。需要原结构、位置或完整资源名时，在同一 O 上用 `inspect`。

</details>

#### 详细补看块 `inspect v5`

整树 `scope=tree` 在 `tree.view` 声明 `detailed`，正文直接从根开始。`scope=ref` 与 `scope=target` 在 `inspection.view` 声明 `detailed`，由 `blocks` 交付完整公开子树。普通节点一律写明角色、矩形 `[l,t,r,b]` 或未知 `-`、完整标签和显式动作，每级缩进两格。没有 `@`、默认动作省略或节点级 `truncated`。`nodes` 和 `entries` 仅统计详细节点数和定义行数。

例如，按 `{"reference":"O4821_79","target":{"text":"城市"}}` 查到两个精简对象。父对象 `n3` 自带标题，子对象 `n4` 显示从 `n5` 提升的文字。两者共享一个展开块。以下两段分别展示正文和对应的 `inspection`。

```text
inspect v5 scope=target observation=O4821_79 revision=8 captured_at=2026-12-24T10:00:00+08:00 tree_scope=reported_visible_with_context view=detailed matches=2 total=2 truncated=false nodes=3 entries=3

match n3 hit n3
context
  parent n2 group "旅行"
subtree
  n3 button [20,100,500,260] "城市漫步" tap
    n4 view [30,110,300,200] tap | match n4 hit n5
      n5 text [40,120,290,190] "城市地图"
end inspect
```

```json
{
  "observation_id":"O4821_79","origin":"P7391_12","revision":8,"captured_at":"2026-12-24T10:00:00+08:00",
  "scope":"target","view":"detailed","matches":2,"total":2,"truncated":false,
  "blocks":[{
    "context":[{"relation":"parent","ref":"n2","role":"group","text":"旅行"}],
    "root":{"ref":"n3","role":"button","bounds":[20,100,500,260],"label":["城市漫步"],"actions":["tap"],
      "children":[{"ref":"n4","role":"view","bounds":[30,110,300,200],"actions":["tap"],
        "children":[{"ref":"n5","role":"text","bounds":[40,120,290,190],"label":["城市地图"]}]}]},
    "marks":[{"kind":"match","ref":"n3","hit":["n3"]},{"kind":"match","ref":"n4","hit":["n5"]}]
  }]
}
```

- 头部 `matches` 为实际交付的命中标记数，含内嵌项。`total` 为全部命中数。之后按序写可选 `target_total`、`unknown=[…] unknown_total=…`，以及必填 `truncated`、`nodes`、`entries`。未知列表包含已展开与未展开项，按前序限 20 个。缺少任一命中或未知的展开、或列表截短时 `truncated=true`。无命中也无未知时 `blocks=[]`，块头空行后直接写 `end inspect`。
- 每块首行为 `match <ref> hit <ref> …` 或 `unknown <ref> hit <ref> …`，后代标记写在本行末尾的 ` | ` 后。只在 JSON 字符串之外识别分隔符。`hit` 按命中文字的来源去重，直接按 `ref` 或未给文字时只列自身。块间留一个空行。`ref` 只给一个根标记。
- 可选 `context` 按 `parent/before/after` 排列，至多各一条。父级仅给自身摘要，两侧只取同父被动文字叶。每条可带最多 48 码点的标签，截短时行末写 `shortened=true`。预算裁掉摘要时，块头 `hit` 编号后写 `context_truncated=true`，即使全部摘要被裁也保留。上下文不计入命中数。`subtree` 必出，根行缩进两格。
- 整树按规范 JSON 的 `tree` 计 128 KiB。`ref/target` 按 `inspection` 去掉 `observation_id/origin/revision/captured_at` 后计 32 KiB。最多 5 个独立块，先给明确命中分配名额，再尝试未知项，最终按详细树前序交付。嵌套对象无需另占块。整树、直接编号或首个必需块超限时返回 `inspection_too_large`。已有可交付块时遇超限，保留已选块并报告截断，不裁开子树。

### 3.4 shell 与 timeline 块

```text
shell v2 termination=exited exit_code=0 truncated=false output_bytes=11
alpha
beta
end shell

timeline v2 events=1
event {"at":"2026-11-10T03:00:00Z","phase":"session","code":"active"}
end timeline
```

- `shell v2` 头行按 `termination`、`exit_code`、`truncated`、`output_bytes`（可选 `output_encoding=json`）顺序输出。`output_bytes` 为 `null`（未取到）或 `0`（已知空）时无正文；正整数时紧跟恰好 `output_bytes` 字节原始输出（含控制字符/C1/`Cf`/`\r`/`U+2028`/`U+2029` 时改用 `output_encoding=json` 单行严格 JSON 字符串）。可选后跟 `output_error <canonical JSON>`。
- `act.wait_for` 的生效秒数为 N，服务写期限 N + 110 秒，适配器默认请求期限 N + 150 秒。宿主需为动作、等待和终帧采集留出时间。
- `shell` 可选 `timeout_s`（1–900s，省略 60s），调用方应留足工作位 `timeout_s + 90s`、HTTP 写期限 `timeout_s + 110s` 与适配器等待 `timeout_s + 150s` 余量。

---

## 4. Streamable HTTP

- **端口与入口**：手机本机监听 `http://127.0.0.1:18882/mcp`（Windows 转发及宿主配置见 [Agent 接入指南](integration.md)）。同一入口依次执行认证、Origin、结果模式、协议头、协议混用与请求体门禁，再按协议与 `Mcp-Session-Id` 分流。三条协议通道均禁用 JSON-RPC 批处理：在通过前置门禁与 `1 MiB` 限制前提下，无会话 ID 或已知旧会话的 JSON 数组请求返回 `400`；显式旧版本头配不存在会话 ID 的批处理由会话查表返回 `404`。
- **版本分流与会话**：无 `Mcp-Session-Id` 且 `MCP-Protocol-Version >= 2026-07-28`（或省略版本头的单条非 `initialize` JSON-RPC）走无会话通道，仅接受 `POST`；无会话 ID 的 `GET`/`DELETE`（省略版本头或 `>= 2026-07-28`）返回 `405`。旧版客户端 `initialize` 创建内存协议会话并在响应头返回 `Mcp-Session-Id`；后续请求应携带同一会话 ID 与对应 `MCP-Protocol-Version`（`2025-11-25` 或 `2025-06-18`，服务端对省略版本头的旧会话单条请求仍按有会话通道处理）。缺会话 ID 的旧版非初始化请求（含 `GET`/`DELETE`）返回 `400`，未知、过期或已删除会话返回 `404`。旧会话支持 `GET` 独立 SSE 流与 `DELETE` 结束（`204`），默认空闲 `2 小时` 回收；会话仅存于适配器内存，进程重启或处理器重建即失效，不写入账本，也不承载设备会话、租约、`O/P` 或输入授权。
- **协议混用与请求体上限**：携带非空 `Mcp-Session-Id` 且同时携带 `MCP-Protocol-Version >= 2026-07-28` 的任意请求（含普通调用、无 `_meta` 通知、`server/discover`、`GET` 与 `DELETE`）在入口直接返回 `400`；已有旧会话正文携带 `_meta["io.modelcontextprotocol/protocolVersion"] >= 2026-07-28` 时返回 `400` JSON-RPC 错误。请求体上限为 `1 MiB`；在通过认证、Origin、结果模式、协议头与混用门禁后，经前置窥视、无会话通道与已存在旧会话路径的超限请求返回 `413`（显式旧版本头配不存在会话 ID 时先由会话查表返回 `404`）。
- **认证与安全**：强制 `Authorization: Bearer <接入密钥>`（缺失/错误返回 `401`）；携带 `Origin` 头时与 `allowed_origins` 精确比对，正式 APK `allowed_origins` 为空，带 `Origin` 一律 `403`。
- **结果模式选择**：进程默认按 `-result-mode` > `MOBILE_USE_MCP_RESULT_MODE` > `text`（正式 APK 默认 `text`，非法值退出码 `2`）；单请求可带 `X-Mobile-Use-Result-Mode: both|text|structured`（多值、空白、大小写变体执行前报 `400`）。
- **SSE 断开与停机**：MCP `2026-07-28` 单次 POST 即完整请求生命周期；客户端关闭 SSE 流会取消服务请求上下文（按第 5 节收尾），SSE 断开不代表设备动作已撤回。旧版有会话通道的取消由同一会话的 `notifications/cancelled` 触发，仅断开 `POST` 连接而不发取消通知不视为取消。设备适配器收到退出信号时并发关闭内存协议会话，并在 `2s` HTTP 停机预算超时后强制关闭连接以保证进程按时退出；这不代表被中断的设备工作已完成收尾。

---

## 5. 取消、P 与漏收边界

| 工具类别 | 取消时行为 | 取消结果特征 |
| --- | --- | --- |
| **普通工作类**（`start`/`observe`/`wait_for`/`act`/`keepalive`/`end`/`app(open/claim/handoff/close/kill)`/`shell`） | 停等结果 + 锁外有界 `end(P)`（5s 上限） | `isError=true`；保留已知服务事实或 `call_cancelled`；不声称已撤回设备动作；`wait_for` 立即释放工作位。`act(watch=…)` 取消时同时清除最终树、分镜图、`act_watch` 元数据与独立 `ImageContent` 来源，客户端从 `P` 恢复。自动 `end(P)` 固定携带 `allow_borrowed=true`，保证取消永不被借入保护挡住 |
| **`app(find/list)`** | 仅停等，**不发 `end(P)`** | 保留预分配 `P` 与 `app.kind`；`mcp.cancellation="查询已取消；未发起 end"` |
| **`snap`** | 仅停等，**不发 `end(P)`** | 强制返回 `call_cancelled` 并丢弃已取图片（原会话继续有效） |
| **`watch`** | 仅停等，**不发 `end(P)`** | 强制返回 `call_cancelled` 并丢弃已采帧与分镜图（原会话继续有效） |
| **无 `P` 只读类**（`status`/`inspect`/`diagnose`） | 仅中断读取，不发 `end` | 未取到服务结果时省略 `operation_id` 与 `recovery` |

`act` 取消回包保留已知执行事实，省略图树与 `wait`。可用原 P 查证服务端留存的结局。所有取消结果一律 `isError=true`，并在 `error.details` 注入保留键 `mcp.cancelled=true` 与 `mcp.cancellation`（`/api/*` 永不产生 `mcp.*`）。

- **独立操作编号与有会话旧版**：取消包装对工作工具发起的自动 `end` 使用独立操作编号 `P_end`（`P_end != P_work`），请求体引用原 `P_work` 并携带 `allow_borrowed=true`，不复用原工作编号。`2025-11-25` 与 `2025-06-18` 会话中的 `notifications/cancelled` 仅取消同一 `Mcp-Session-Id` 内对应 JSON-RPC 请求 ID 的在途 handler，不跨会话影响相同请求 ID 的其他会话；取消包装保留已知服务事实或返回 `operation_unknown`/`uncertain`/`call_cancelled`，只读工具不发 `end`。`2026-07-28` 的流断开取消语义保持不变。

**取消与漏收 `recovery` 投影规则**：
1. `app(find/list)` 取消总是省略 `recovery`；无 `P` 只读工具（`status`/`inspect`/`diagnose`）未取得可信服务结果时省略 `recovery`。
2. 原服务响应或自动 `end` 回执给出明确用户 STOP 证据（如非已知非 STOP 原因的 `control_revoked` 或 `user_stop`/`mode_switch` 会话原因）时输出 `recovery stop`；适配器因取消自行补发 `end` 本身不推定为用户 STOP。
3. 取消剥离了图片、`O`、`wait`、分镜或确认会话已撤权时，丢弃依赖原现场的 `recovery`：`snap`/`watch` 取得原服务结果仅损失图片时省略；`act` 已确认 `executed` 且无错误及后观察失败时省略；`not_executed` 仅在原建议不依赖现场且会话未撤权时保留；其余需要核验且请求已发出或可能发出、持有合法具体 `P` 时输出 `recovery check status({"reference":"<P>"}) "Check the operation before repeating it."`（仅指向原 `P`，不可指向补发 `end` 的 `P`）。
4. 未受剥离影响的可信服务结果保留其业务 `recovery`；无可信结果且错误码属 `call_cancelled`、`transport_unavailable`、`invalid_response`、`response_too_large` 时，仅在请求已发出或可能发出（`MayHaveSent`）、持有合法具体 `P` 且非 `status`/`inspect`/`diagnose` 时输出 `recovery check status({"reference":"<P>"}) "Check the operation before repeating it."`；发送前本地拒绝、未分配 `P` 或无 `MayHaveSent` 证据时省略 `recovery`。

**漏收恢复两段论**：
1. 服务到 MCP 适配器结果丢失：带 `P` 工具在请求已发出或可能发出时返回含 `P` 的 `transport_unavailable`/`invalid_response`/`response_too_large` 及 `check status({"reference":"<P>"})`，宿主随后用 `status(P)` 恢复事实；
2. MCP 到宿主结果彻底丢失且宿主无 `P`：需通过已持有的 `O`/`P` 或 `status({})` 恢复原会话（不得使用 MCP 请求 ID 作恢复编号）。

---

## 6. 配置与运行

- 控制 App 在 `files/self-deploy/mcp-config.json` 中自动维护适配配置（`service.base_url="http://127.0.0.1:18880"`、`http.listen="127.0.0.1:18882"`、`allowed_origins=[]`），密钥管理与轮换见 [手机侧运维](phone-operations.md)。
- 宿主工具超时必须覆盖服务端 35 秒验证采集预留（`timeout_s <= host_timeout - 35s`）。
- Windows 独立探针校验目录、说明与闭环命令见 [运行手册 §6](runbook.md#6-windows-独立探针)。
