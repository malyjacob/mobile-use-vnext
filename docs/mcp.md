# MCP 入口

`cmd/device-mcp` 在手机回环 `127.0.0.1:18882/mcp` 提供 **Streamable HTTP** 服务，由控制 App 随正式 APK 一并安装并监督运行。工具注册、JSON Schema、严格参数接入与结果投影由 `internal/mcp` 承担；适配器仅通过 [Go 客户端](client.md) 调用设备服务 `/api/<tool>`，会话与操作权威仍由设备引擎唯一持有。

> - **新手零基础配置 MCP**（手机端 RikkaHub / 电脑端提示词）见 **[零基础安装与接入教程](quickstart.md)**；
> - **宿主集成配置、结果模式切换与错误映射**见 **[Agent 接入指南](integration.md)**。

```mermaid
flowchart LR
    Host["MCP 宿主<br/>(RikkaHub / Cursor / Antigravity / Claude)"] -->|POST /mcp + Bearer + 可选 Result-Mode| Adapter["cmd/device-mcp (127.0.0.1:18882)"]
    Adapter -->|strict decode + P 预分配| Client["internal/client"]
    Client -->|POST /api/tool + Contract 57| Service["device-service (127.0.0.1:18880)"]
    Adapter -.->|文本投影| Text["result v4 + tree v5 / inspect v3 / shell v2 + ImageContent"]
    Adapter -.->|结构化投影| Struct["structuredContent (无损 Result JSON) + ImageContent"]
```

---

## 1. 协议与进程边界

- **MCP 协议版本**：服务端支持集合为 `2026-07-28`、`2025-11-25`、`2025-06-18`，由 `server/discover` 返回完整有序列表。支持 `2026-07-28` 的客户端经 `server/discover` 协商后使用无会话通道；`2025-11-25` 与 `2025-06-18` 客户端经 `initialize` 原样协商这两个旧版本，并在同一 `/mcp` 入口使用内存有会话通道。`initialize` 请求其他版本（含 `2025-03-26`、`2024-11-05`、`2026-07-28`）时服务端回退应答 `2025-11-25`，由不兼容的客户端按生命周期规范自行断开。`2025-03-26` 及更早版本（含双端点 HTTP+SSE 传输）不受支持；携带 `< 2026-07-28` 且不属于两个旧版本的 `MCP-Protocol-Version` 请求头返回 `400` 并列出支持版本。三条通道均禁用 JSON-RPC 批处理。
- **固定 14 个工具**：`start`、`status`、`observe`、`snap`、`wait_for`、`act`、`inspect`、`keepalive`、`end`、`app`、`notify`、`shell`、`diagnose`、`watch`（与 [接口契约](interface.md) 同名同义；不注册 `/health`、旧别名或认证初始化工具）。
- **工具目录指纹**：由 `scripts/toolcatalog` 计算注册顺序、工具数、名称、描述与入参 Schema 的 canonical SHA-256，并记录于发布清单与主机工具清单。独立探针按工具名逐项核对 `tools/list` 描述、Schema、`annotations.readOnlyHint`，逐字节比对 `server/discover` 返回的 `server instructions`，核对支持版本列表，并分别验证 `2025-11-25` 与 `2025-06-18` 的完整有会话 HTTP 流程（会话 ID、版本头、工具目录、`status` 调用、`DELETE -> 204` 与会话复用 `404`）。
- **进程 I/O 与凭据隔离**：`stdout` 只交付绑定监听后的单条启动就绪回执，诊断输出走 `stderr`；适配器绑定单一可信 Agent 的服务凭据，该凭据不进入工具参数、日志或响应正文。

---

## 2. 工具 Schema 与严格接入

### 全局接入规则

- 每个工具均以显式 JSON Schema 发布：`type=object`、`properties`、`required` 与 `additionalProperties=false`。
- 入参在进入客户端前由 `internal/protocol` 严格解码器校验：未知成员、重复键、大小写变体、尾随第二个 JSON 值、类型混用与未声明 `null` 均直接返回 `IsError=true` 与 `invalid_request`，不产生设备调用。
- **请求引用统一为 `reference`**（旧 `observation_id` 已废除）：`act` 与 `app` 五个变更 kind 需当前 ready `O`；`inspect` 需保留中历史 `O`；`app.list` 支持 ready `O` 或活动原会话 `P`（`act` 与 `inspect` 的 Schema 要求以 `O` 开头）。`end` 另有可选布尔 `allow_borrowed`（默认 `false`）：活跃虚拟会话仍有未交还借入任务时默认返回 `409 end_refused_borrowed`，`details` 携带 `task_ids` 与 `retry_parameter="allow_borrowed"`。
- **只读注解**。`app.find` 缓存未命中、`app.list`、`snap` 与 `watch` 可在引擎工作位前按 FIFO 等待（共 6 项，各 45 秒）。MCP 不聚合结果。仅 `status`、`inspect`、`diagnose`、`snap` 与 `watch` 发布 `annotations.readOnlyHint=true`。前三者无本次 `P`，`snap` 与 `watch` 仍预分配 `P` 并占工作位。
- **发现内容**。英文 Server Instructions 说明会话、工具选择、证据、用户协作与恢复。各工具的 Description 给出适用条件与主要风险，输入 Schema 描述字段和分支。宿主可另外加载 [英文 Skill](../skills/mobile-use/SKILL.md)。[目录测试](../internal/mcp/schema_test.go) 报告 SDK 序列化的工具数组与说明正文的 UTF-8 字节数，合计不含 RPC 外壳或 Skill。发现内容按正文和结构校验，测试不设固定字节上限。
- **校验边界**。Schema 的 `default` 说明省略时的行为。客户端应省略无关参数，避免为所有分支统一填充默认值。跨字段条件、当前授权、会话模式和设备状态仍由服务判断。

### 各工具核心 Schema 要点

带显式 `O`/`P` 的只读工具（`status`/`inspect`/`diagnose`/`snap`/`watch`/`app list`）在该引用仍定位到本 Agent 当前未过期活动会话时续租至 20 分钟：`snap`/`watch`/`app list` 在通过工作位准入后续租，`inspect` 仅在树读取成功后重验归属再续租，`status`/`diagnose` 在按引用定位到该会话后续租；准入被拒、读取失败或引用未定位到当前活动会话均不续租。`status({})`/`diagnose({})`、`app find` 与 `notify` 不续租。`keepalive` 省略或显式覆盖常规租期不影响 `O` 的 15 分钟输入窗口。

- **`act`** 的根对象必填 `reference` 与 `operation`，可选 `image` 与 `watch`。读取 `properties.operation.anyOf` 中的八个封闭对象，按各自的 `properties.type.enum` 单值选择动作。每个分支分别声明必填项、允许字段和默认值。节点和坐标都适用时，目标内的 `anyOf` 区分 `{ref}` 和 `{x,y}`，两种写法不可混用。
  - `scroll`：`container`（`ref` 或坐标 `{x,y}`）+ `direction`（`up`/`down`/`left`/`right`）+ 可选 `amount`（闭合四档 `step`/`half`/`page`/`full`，可用跨度 15%/30%/60%/85%，注入时长固定 500/450/400/300ms，最小行程 32/48/48/48px，省略为 `page`；不接受 `duration_ms`）；
  - `swipe`：`from`/`to` + 可选 `duration_ms`（50–2000，默认 300）；
  - `tap`/`long_press`：ref 目标支持 presence-aware `bubble`（默认 `true`，坐标目标禁止携带）；
  - `text`：支持 presence-aware `auto_submit`（默认 `false`）与 `submit_ref`（仅在 `auto_submit=true` 时允许，Schema 通过 `if`/`then` 与 `enum: [true]` 声明该条件，服务端在认领前严格拒绝省略或 `auto_submit=false` 时携带 `submit_ref`；`auto_submit=true` 时省略按 `"enter_key"` 或指定 `^n[1-9][0-9]*$` ≤64 字符；已废除 `press_enter`）；
  - `key`：`key` 为 59 键固定枚举（导航/编辑/光标/剪贴板/`A`–`Z`/`0`–`9`），可选 `modifiers` 数组（`CTRL`/`ALT`/`SHIFT`/`META`，1–4 项、无重复、无 Schema 默认值）；`HOME`/`APP_SWITCH` 仅主屏且不接受修饰键，含 `META` 的组合仅主屏。
  - `double_tap`：有效成员为 `type` 与 `target:{x,y}`（`O.screen` 像素、非负整数）。同一像素完成两次接触；该分支的 Schema 排除节点引用及所有其他动作专用字段。
  - `pinch`：有效成员为 `type`、`target:{x,y}`（两触点固定中点）、必填 `direction`（`expand`/`contract`）与可选 `amount`（`small`/`normal`，省略 `normal`）；该分支的 Schema 排除节点引用及其他动作专用字段。触点沿固定中点对称张开或收拢，应用决定实际缩放比例。
  - 可选顶层 `watch={fps,frames}`：动作确认后、后观察树之前按独立连拍子阶段采样，成功时在同一次响应中交付一张分镜 JPEG（`ImageContent`）与最终 `O`，并用 `act_watch` 报告 `complete`/`failed`/`not_started`；根对象通过 `not` 声明与 `image=true` 互斥，严格解码在认领前拒绝该组合。MCP 返回 `isError=true` 和 `invalid_request`，直接调用 HTTP API 时返回 `422 invalid_request`。`image=false` 可与 `watch` 同传。八种动作均可携带。
- **`snap`**：仅必填 `reference`（`O…`/`P…`，≤64；拒绝自引用本次 `P`）；只读单图、不消费 `O`；引用通过准入后按 20min 续租，成功交付顶层 `image` + 1 个 `ImageContent`。
- **`watch`**：必填 `reference`（`O…`/`P…`，≤64；拒绝自引用本次 `P`），可选 `fps`（闭合 `0.5`/`1`/`2`，默认 `1`）与 `frames`（整数 `2–12`，默认 `6`）。在单次调用内按绝对节拍连续采样，成功返回一张带 `#1..#N` 角标的分镜 JPEG（长边 ≤`2048px`、≤`2 MiB`）与 `watch` 摘要，共 1 个 `ImageContent`；不读树、不消费 `O`；引用通过准入后按 20min 续租。动作刚发生后的短暂画面优先用 `act(watch=…)`，采样从动作确认开始而不是等下一次工具调用。
- **`wait_for`**：必填 `reference` 与 `timeout_s`（1–40s，`stable=true` 时 ≥2s；旧 `timeout` 键按未知字段拒绝），可选 `query`/`absent_query`（1–256 码点，非全空白，不可字面相同；字面模式另不可折叠相同）、`query_mode`（`literal`/`regex`，默认 `literal`）、`stable`、`full`、`image`。`regex` 使用 Go RE2：逐字段、非锚定、默认忽略大小写，拒绝零宽与超过 4096 条编译指令的模式。验证采集整体固定预留 35 秒，宿主工具超时按 `timeout_s <= host_timeout - 35s` 留出余量。
- **`keepalive`**：可选整数 `duration_minutes`（5–120，省略按 30 分钟），直接覆盖当前活动会话常规租期（可延长也可缩短；适配器如实透传，不改写成单调续租）。
- **`shell`**：可选监管 `timeout_s`（1–900s，省略 60s；旧 `timeout` 键按未知字段拒绝），适配器自动继承客户端 `timeout_s + 150s` 超时预算；不消耗也不产出新 `O`。用于系统诊断、文件或属性等非 UI 场景（应用生命周期与常规交互应使用 `app` 与 `act`；Android 不支持 `cmd clipboard` shell 命令，UI 复制粘贴请走 `act` 的 `key`）。受管命令不绑定会话屏，默认作用于 display 0；确需显式定向显示时须传 `-d <display_id>`（从 `obs`、`snap` 或 `app(list)` 读取）并通过 `observe` 核验。
- **`inspect`**：`query` 声明 1–256 Unicode 码点；`node` 与 `query` 互斥。

### `app` 七分支扁平矩阵

`app` 根 Schema 固定为扁平封闭对象（`properties={kind,query,reference,scope,app,target,restore_foreground,allow_borrowed,allow_stop_playback}`、`required=["kind"]`、`additionalProperties=false`），嵌套 `target` 为 `{task_id,app}`（`additionalProperties=false`）；全工具仅 `properties.query` 使用属性级二分支 `anyOf`（标量字符串或 1–16 项非空字符串数组，空白项由服务端严格解码拒绝），其余成员与根/目标对象均保持扁平无条件关键字。字段说明和工具描述按七个 kind 列出建议发送的成员。七个 kind 都可携带已声明的顶层成员，服务只对下表的**生效成员**做分支语义校验。其余成员通过类型检查后忽略。即使 `target` 不生效，服务仍严格检查其嵌套键与类型，并拒绝显式 `null`。

| `kind` | 必填（除 `kind`） | 生效成员 | 消费 ready `O` | 关键补充规则 |
| --- | --- | --- | --- | --- |
| `find` | 无 | `query` | 否 | 字符串或 1–16 个非空且非全空白字符串，名称或包名子串 OR，数组按包去重（32 KiB 前缀 + `total`/`truncated`），detached `P` |
| `list` | `reference`（ready `O` 或活动原会话 `P`） | `scope`、`app` | 否 | 缺 `reference` 返回 `422 invalid_request`（`details.field="reference"`）；虚拟会话私屏非控制 live 任务除显式 `borrowed` 外均为 `owned`，主屏任务为 `shared` |
| `open` | `reference`（ready `O`）、`target.app` | 无 | 是 | 仅以 `target.app` 指定打开目标，顶层 `app` 不生效，不能替代 `target.app`。主屏同包前台保护返回 `409 open_refused_primary_foreground` 或 `409 foreground_unknown`，两者都不消费 `O`；复用保留原 `borrowed`，新建 `owned`，被 `singleTask` 吸回 `borrowed`（`reused=true`），留主屏 `application_moved` |
| `claim` | `reference`（ready `O`）、`target` | 无 | 是 | `target.task_id` 或 `target.app` 二选一；目标须在主屏且 root 仅含单个 leaf；`task_lifecycle_busy` 由在途迁移或活跃 `CleanupPending` 引用触发 |
| `handoff` | `reference`（ready `O`）、`target` | `restore_foreground` | 是 | `restore_foreground` 省略为 `false`（`true` 时若主屏未被其他无关应用占用则尽力将本次交还任务切到主屏前台）；虚屏 D 上唯一匹配的非控制 live 任务可交还，仍需 root 仅含单个 leaf 且无在途迁移阻挡 |
| `close` | `reference`（ready `O`）、`target` | `allow_borrowed` | 是 | 虚屏 D 上匹配的非控制 live 任务可关闭（不要求预登记）；控制 App 报 `control_ui_on_virtual_display`；`close_refused_borrowed` 附 `retry_parameter="allow_borrowed"` |
| `kill` | `reference`（ready `O`）、`target.task_id` 或 `target.app` | `allow_stop_playback` | 是 | 虚屏 D 上该包全部 live 必须为软 `owned`（含 `borrowed` 报 `kill_refused_not_owned`）；他屏同包优先 `kill_refused_task_elsewhere`；已知播放/FGS 拒绝带 `retry_parameter="allow_stop_playback"` |

<details>
<summary>展开查看：act（tap / scroll / text / 坐标手势）静态解析、5 码 422 收口与 kill 投影规则细节</summary>

[触摸目标与遮挡](interface.md#触摸目标与遮挡)适用于七类触摸动作。服务优先比较窗口层级和同窗原始兄弟绘制顺序。同窗有效分叉的绘制顺序相等或缺失时，按原始兄弟排列推定后者在前，即使两者都能承接该动作。推定可能与实际触摸分发不符，存在误命中风险。可选点段优先使用独占区域。固定坐标保持原点，常规规划只有逐一比较得到唯一前景才排除后方命中。其他对象缺少请求动作仍可能截获触摸。`executable` 表示候选的规划结果。遇到拒绝时结合当前观察、作用域和候选重新选择，不能仅凭阻塞者是滚动容器就认定穿透安全。

[显式 ref 的直接执行](interface.md#显式-ref-的直接执行)优先在自带动作的原对象内重选。直接 tap 优先避开交互遮挡并允许已知被动文字重叠。常规规划拒绝时，普通点击可按[同窗补充规则](interface.md#普通点击的同窗补充规则)优先采用自带点击能力的显式 ref，另一方也能点击时同样适用。仅凭兄弟排列推定在前的对象才可能让位。指定背景按钮可能触发前景。派发前重新核对原点竞争者，新增、翻向或失证不能沿用原判断。直接 scroll 对布局推断的方向冲突结合类名和条带形态判断，三条基础线失败后可补至多八条线，比例行程不足时在可用跨度内按原档最小行程执行。滚动坐标与委托不使用补线或最小行程兜底。

1. **`tap`/`long_press` 静态规划与重验**：
   - 目标自身已有请求动作时走直接三段选点（4 级子树单命中 → 2D 残余安全区单命中且无外部拥有者 → 被动多命中无外部拥有者），全败可向下委托唯一双向同视口（≥85%）且其他阻塞者面积 ≤25% 的点击子容器。
   - 目标无 `tap`/`long_press`/`text` 且有效 `bubble=true` 时，先找最近 touch-interactive 祖先 `A`（在交集区内优先找单命中→残余单命中→被动多命中，无竞争才补测整域；失败转步 B），再吸附局部共位与反底板守卫目标 `B`（`bubble_colocated`；按 `containsCenter && inChild` 子集最内层归约）。目标自身可交互但缺本次动作且 `bubble=true` 时，只向下委托唯一同视口子容器，未命中报 `422 unsupported_node_action`（`reason=target_has_other_action`），绝不向祖先冒泡。
   - 静态规划双绑定原节点与执行节点；认领后重验失配报 `409 target_changed`（零派发；`bubble=false` 禁用冒泡与共位吸附，坐标目标禁用 `bubble`）。静态自动解析与委托不写 `Result.auto_recovery`。
2. **`scroll` 容器与坐标证明**：
   - `container.ref` 轴向不兼容时先回退兼容外层滚动祖先，再试唯一轴向兼容内层子滚动容器（不要求同视口或面积门槛；经遮罩/浮层过滤）；缺 `swipe` 的未禁用 `role=scroll` 向兼容祖先提升（仅最近祖先禁用/无几何停在 `ancestor_invalid`）；非滚动 `ref` 先向上提升，向上无兼容计划且无 `ancestor_invalid` 时下探覆盖主体 ≥50% 的唯一内层容器。同轴原目标轨迹均失败的内层兜底仍不接受同视口子容器。
   - 坐标 `tap`/`long_press`/`text` 过滤前或过滤后的最深命中 >64 直接报 `422 ambiguous_point`；明确前景仍阻塞。普通坐标点击受阻时，层级过滤前的合格点击拥有者按同链取最内层后恰有一个，才允许同窗推定在前的纯滚动或长按对象让位，且须严格复核同窗锚点和原点有效集合。其余场景沿用前景阻塞规则，剩余多个拥有者按请求动作筛选后最内层归约需恰 1 个。raw `swipe` 永不报 `ambiguous_point`。
3. **静态 5 码正交收口与 `changed_ref`**：
   - 静态目标/规划拒绝统一收口为 `invalid_target`、`unsupported_node_action`、`ambiguous_point`、`no_safe_point`、`no_safe_trajectory`（至多 4 项 `candidates` + 至多 3 项 `blocking_refs`；`422 text_target_uncertain` 在 `stage=target, reason=target_not_editable` 有合法输入框候选时同样附 `candidates`；`no_interactive_ancestor` 有屏内裁剪几何时可带 `target_center: [x, y]`）。
   - `409 target_changed (reason=lineage_changed)` 在能唯一定位首个缺失公共祖先（不含合成显示根与 `root`；`bubble_ancestor` 指向原交互祖先）时可附 `error.details.changed_ref`（纯坐标点击/输入与 raw `swipe` 不带）。
4. **坐标手势（`double_tap`/`pinch`）静态规划与重验**：
   - 坐标属于 `O.screen` 原始像素网格；屏外坐标 `422 invalid_coordinates`，显示读数缺失 `503 display_unavailable`，读数冲突或与 `O.screen` 不符 `409 stale_screen`，窗口证据缺失/超过 64/重复/归属不可关联 `503 hierarchy_unavailable`，前台包不可证 `409 foreground_unknown`，App 未报告 `input_generation` `503 device_unavailable`。
   - 唯一最高窗口须为前台包的矩形应用窗口（否则 `422 invalid_target, reason=no_geometry`；同层竞争 `422 ambiguous_point, reason=competing_targets`）；中心按过滤后的有效最深命中归约唯一交互拥有者，无拥有者时由窗口承接画布（但须证据完整），多个竞争拥有者、最深命中超过 64 个或未获背景豁免且在拥有者及其同窗祖先链之外的交互对象覆盖中心按 `ambiguous_point` 拒绝，证据缺失或被截断按 `503 hierarchy_unavailable` 拒绝。
   - `pinch` 固定中点、水平轴优先、同一档位不降级；两轴都放不下固定行程 `422 no_safe_trajectory, reason=insufficient_travel`，至少一轴放得下但均受阻 `422 no_safe_trajectory, reason=trajectory_blocked`；两指闭线段与中心须在屏、窗口可触区域及拥有者裁剪矩形交集内并避开障碍。
   - 静态拒绝不消费 `O`；认领后重验显示/前台/窗口/中心（`503`/`409` 或 `409 target_changed, reason=point_changed`），`pinch` 另复检原轴、端点与档位（`409 target_changed, reason=trajectory_blocked`）；瞬态失败至多经 `150ms` 等待复检一帧，不重锚、不改轴、不降档；`O` 在认领后即消费。
5. **`text` 复合流程与失败细节**：
   - 直接合法输入框需 `role=input`、含 `text`、未禁用、`protected=false` 与正面积几何（`protected != false` 报 `target_protected` 无候选；`role=input` 缺 `text` 报 `target_not_editable`）；包装壳/占位子/共位输入按三步硬停顺序定向绑定（不绕过密码/禁用/受保护框）。
   - 原生来源唯一时可区分重复资源名，仅已聚焦且绑定成功的 ref 跳过点击。一次全文写入获接受、即时精确读回且无冲突即可确认，否则按需读回并核对同源事件。确认仅针对取证时刻。自动提交前独立复核原框、全文和上下文，至多发一次 ENTER 或点击一次重验通过的按钮。
   - 被动证据不足时，写入验证与提交复核共用一次光标移动和恢复机会，可能影响滚动或输入法。光标可能已移动且恢复未确认时禁止提交，整体为 `uncertain`，通常报 `409 text_result_uncertain`、`reason=selection_restore_unconfirmed`，终止错误优先。
   - 已认领且 `auto_submit=true` 时发布 `text_input`。仅恢复未确认时额外带 `selection_restore=uncertain`，此时只写请求也发布该对象，保留写入事实且 `submit=not_executed`。无恢复异常时，写入确认且自动提交确定未派发为 `partial`（`409 text_submit_not_executed`，首次成功交付可带新 ready O，重复或冻结投影 `observe(P, retired)`）。
   - 阶段错误的 `error.details` 含 `stage`、`reason`、`dispatch` 及可选 `candidate_count`，其中 `dispatch` 可额外带 `move`、`restore`。文本模式写作 `error.details=<紧凑 JSON>`。详见 [接口契约 §6](interface.md#6-post-apiact)。
6. **`kill` 结果边界**：按核验 Android 用户执行一次 `am force-stop --user <id> <pkg>`，按固定顺序投影 `package`、`android_user_id`、`source_task_id`、`target_task_ids`、`display_id`、`remaining_task_ids`、`target_pids`、`killed_pids`、`remaining_pids`、`restarted`、`package_state`（`stopped_at_check`/`still_present`/`unknown`），保留缺席、显式 `null` 与 `[]` 差异，不为展示额外扫描设备。

</details>

---

## 3. 结果投影

三种结果模式共享同一确定性 `(canonical A, CallToolResult.IsError, ImageContent)`，模式仅决定表示形式：

| 模式 | `content` | `structuredContent` |
| --- | --- | --- |
| **`text`（默认）** | 紧凑 `result v4` 文本与图片 | 不发送 |
| **`both`** | 紧凑 `result v4` 文本与图片 | 完整无损 `Result` JSON（无 base64） |
| **`structured`** | 图片（成功无图时 `[]`）；`isError=true` 时附最小 `diagnostic v1` | 完整无损 `Result` JSON（无 base64） |

- **文本 vs 结构化分工**：`text`/`both` 中的 `result v4` 为上下文效率做紧凑投影，省略 `observation.quality`/`origin`/`revision`/`actionable_until`、`session.agent`、`inspection.origin`、默认 `image/jpeg` 与紧凑行内时间戳的日期/纳秒部分（`inspection` 头部与 `timeline` 保留完整 RFC 3339），并将 `effect` 明确态投影为单行 `effect=observed`/`not_observed`（条件省略 `effect=unknown`）。`/api/*` 与 `structuredContent` 100% 保留全部审计字段与三态；base64 仅存在于 HTTP `observation.image.base64`/`image.base64` 与 MCP `ImageContent.data`。
- **`structured` 错误辅助（`diagnostic v1`）**：以 `diagnostic v1 is_error=true` 开头、`end diagnostic` 结束，仅摘要操作号、状态、outcome、phase、恢复与等待耗时等解释字段（不展开 `app` 列表、不包含 `wait.matched`；`watch` 的非图像摘要字段保留）。

### `isError` 判定口径

`isError` 表达“本次工具调用是否达成请求”，**不改写已确认的执行事实**：

| 事实 | `isError` |
| --- | --- |
| 主动作 `executed`，仅后观察/图片/清理独立失败（含 `shell` 自然非零退出码） | `false` |
| `act` 请求了 `watch`：主动作 `executed`，`act_watch=failed` 或最终树失败 | `false`（动作事实优先；分镜与树各自报告） |
| 主动作 `not_executed` / `uncertain` / `partial`（复合 `text` 写入已确认、提交确定未派发且无选区恢复异常） | `true` |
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

- `outcome=` 仅在 `ok`、`executed` 且头行无 `state=` 时省略；错误、`not_executed`、`uncertain`、`partial` 与带 `state=` 重放摘要均显式输出。
- `O`/`P` 形态为 `O4821_85` / `P7391_12`（4 位 `1000`–`9999` 实例标签 + `_` + 序号）。

#### 固定成员输出顺序

1. 动作与状态控制标量：`effect=<observed|not_observed>`（`unknown` 条件省略）、`text_input write=… submit=… [selection_restore=uncertain]`、`target_reference=`、`request_closed=<true|false>`（永不省略）、`blocking_operation_id=`、`can_start=`、`blocking_code=`、`start_operation_id=`、`observation_state=`、`input_state=`、`auto_recovery strategy=… [original_ref=…] [recovered_ref=…] attempts=…`；
2. `notify` 聚合行与错误子行；
3. 顶层 `image` 行与错误子行；
4. `watch` 摘要行（成功的首响紧随图片；重复 `P`/`status(P)` 只带摘要）；`act_watch` 行（`complete` 首响紧随分镜图；`failed` 另带 `act_watch.error` 子行；重复 `P`/`status(P)` 只带对象摘要）；
5. `session` 行；
6. `obs` 行、`obs.image`/`obs.error` 子行与普通树块；
7. `inspection` 补看块；
8. `app` 行与 `app_items v1`、`app_tasks v1` 块；
9. `shell v2` 块；
10. `wait` 行；
11. `diagnosis` 行、`diagnosis.issues`/可选 `diagnosis.schedule`/`diagnosis.error_counts`/`diagnosis.timing_ms` 行与 `timeline v1` 块；
12. `cleanup` 行与错误子行；
13. `error` 行；
14. `recovery` 行；
15. 其余未登记成员按 `json v1` 兜底。

#### 显式省略清单

| `Result` 路径 | 文本处理 | 理由与条件 |
| --- | --- | --- |
| `outcome` | 省略 | 仅 `ok`、`executed` 且无 `state=` 时 |
| `observation.status` | 省略 | 仅 `complete`；`partial`/`failed` 显式 |
| `observation.origin` | 始终省略 | 恒等于 `start` 时的 `session.origin` |
| `observation.revision` | 始终省略 | 内部递增版本 |
| `observation.actionable_until` | 始终省略 | 由服务端裁定，精确值见 `structured` |
| `observation.quality` | 始终省略整对象 | 审计数据保留在 `structuredContent` |
| `effect` | 条件显式 | `observed`/`not_observed` 输出；`unknown` 省略；形状非法按 `json v1` 兜底 |
| `observation.screen` | 条件省略 | 仅当顶层 `session` 非空或无树时输出（`rotation != 0` 恒输出 `rot=<1\|2\|3>`） |
| `image.media_type` / `observation.image.media_type` | 省略 | 仅 `image/jpeg`；非 JPEG 写 `media=<type>` |
| `session.agent` | 始终省略 | 单一固定 Agent 名 |
| `inspection.origin` | 始终省略 | 补看块头已带 `observation=<O>` |
| 紧凑行内时间戳（`image`/`session`/`obs`/`app`） | 截断为结构化值自带的本地钟面 `HH:MM:SS` | 结构化值已含手机 UTC 偏移；秒级时序足够；非 RFC3339 原样保留或走 `json v1`；`inspection` 头部与 `timeline` 保留完整 RFC 3339（含偏移） |

<details>
<summary>展开查看：词法规则、双引号转义与 json v1 兜底规范</summary>

- **无引号 token**：须非空且不含 `<= U+0020`、`=`、`"`、`\`、`U+007F` 或非 ASCII 字符；非法值回退为 `json v1 path="<绝对 RFC 6901 Pointer>" value=<紧凑 JSON>`（`~`→`~0`，`/`→`~1`）。
- **双引号文本负载**：`error`、`diagnosis.summary` 与 `app_items` 名称使用严格单行 JSON 字符串，转义 `\n`/`\r`/`"`/`\` 与控制字符。
- **块分帧规则**：块前恰 1 个空行，相邻块间恰 1 个空行，块后接行无多余空行。`nodes`/`changes`/`events`/`output_bytes` 仅作派生计数。

</details>

### 3.2 对象行

- **观察行 `obs`**：首个不含 `=` 的字段即为完整 `O`：
  ```text
  obs [<O>] [status=<partial|failed|…>] [fg=<前景>] [at=HH:MM:SS] [tree_change=…] [visual_change=…] [screen=<W>x<H>[@<display_id>]] [rot=<1|2|3>] [missing=<a,b>]
  ```
  - `fg`：`<package>#<task_id>` / `<package>` / `#<task_id>` / `present` / `none` / `unknown(<reason>)`；
  - `tree_change` 可取 `unchanged`、`detail_only` 或 `matched_base`。空差分相对于指定 full 基线。
  - `visual_change` 可取 `unchanged`、`minor`、`major` 或 `unknown`。前三级描述采样差异，末项表示比较不可靠。省略时没有比较结论，例如虚屏渲染器明确报告尚无首帧时。仅 `act` 常规成功交付树时按[观察契约](interface.md#observation-与-quality)输出这两个可选字段。
  - 动画会干扰比较，任何等级都不能单独作为重复输入的依据。调用方按视觉细节需求选择 `snap`，按预期内容选择 `wait_for`。文本头仍为 `result v4`，解析器须按契约 57 识别观察列。节点行的 `hint` 仍表示控件提示文字。
- 光标恢复未确认且写入已确认时，阶段行是 `text_input write=executed submit=not_executed selection_restore=uncertain`，整体为 `uncertain`。不能仅凭前两个字段推断 `partial`。
- **`text_input` 与 `partial` 示例**：
  ```text
  result v4 err op=P7391_14 outcome=partial
  text_input write=executed submit=not_executed
  obs O4821_77 fg=com.android.settings at=22:05:13

  tree v5 full nodes=3

  n1 root 0,0,1080,2400
   n2 input 540,120 "搜索" value="周杰伦" hint="输入关键词"
   n3 button 990,120 "搜索"
  end tree
  error text_submit_not_executed "文字已写入，但提交未执行"
  error.details={"stage":"submit","reason":"submit_target_unconfirmed","dispatch":{"focus":"not_attempted","write":"dispatched","submit":"not_attempted"}}
  end result
  ```
- **`auto_recovery` 示例**（`transient_retry`/`text_rebind`/`container_rebind`；`recovered_ref` 仅用于诊断本次恢复，纯坐标省略 ref；`attempts` 为 `1` 或 `2`，`1` 表示第 1 帧已直接重锚）：
  ```text
  auto_recovery strategy=text_rebind original_ref=n7 recovered_ref=n19 attempts=1
  ```
- **核心单行模板**：
  - `notify [id=…] [saved=…] [state=…]` / `notify.error …`
  - `image [<W>x<H>] [read_only] [media=…] [screen=<W>x<H>[@<id>]] [rot=…] [at=HH:MM:SS]`（单帧图长边上限 `1024`，如 `1080×2400` → `461×1024`；`watch` 分镜长边上限 `2048`；均只缩小不放大）
  - `session <state> mode=<mode> origin=<origin> [started=…] [expires=…] [ended=…] [reason=…]`
  - `wait trigger=<trigger> [matched=<a,b>] elapsed=<ms>ms`
  - `watch fps=<fps> frames=<captured>/<requested> dropped=<n> grid=<cols>x<rows> elapsed=<ms>ms offsets=<o0>,…ms`
  - `act_watch status=<complete|failed|not_started> [start_after=<ms>ms] [to_tree=<ms>ms] [fps=… frames=<captured>/<requested> dropped=<n> grid=<cols>x<rows> elapsed=<ms>ms offsets=<…>ms]` / `act_watch.error <code> "<message>"`
  - `cleanup <state> [exec=…] [tasks=…] [recents=…] [display=…]` / `cleanup.error …`
  - `error <code> "<message>"` / `error.details=<紧凑 JSON>`
  - `recovery entry=<entry> ref=<精确 O/P|O|P|none> [input=…] [cause=…]`
- **`app` 行与列表块**：
  - 单行头：`app <kind> [pkg=…] [task=…] [user=…] [src_task=…] [target_tasks=…] [src_display=…] [display=…] [remaining_tasks=…] [ownership=…] [reused=…] [state_preserved=…] [fg_restore=…] [complete=…] [target_pids=…] [killed_pids=…] [remaining_pids=…] [restarted=…] [package_state=…] [total=…] [truncated=…] [fg=…] [at=…]`
  - `app_items v1 kind=find|list count=<n> ... end app_items`
  - `app_tasks v1 count=<n> ... end app_tasks`
- **`diagnosis` 行**：`diagnosis summary="…" coverage=… truncated=… [op=…] [outcome=…]` 接 `diagnosis.issues=` / 可选 `diagnosis.schedule=` / `diagnosis.error_counts=` / `diagnosis.timing_ms=` 及可选 `timeline v1`。

<details>
<summary>展开查看：recovery 行 ref= 确定性解析顺序与 4 条安全红线</summary>

`structured`/`both` 的 `recovery.reference` 仍保持 `"O"`/`"P"`/`"none"`；文本投影层在单次调用内按以下规则解析精确 `ref=`，无法证明安全时严格回退为抽象词 `O`/`P`/`none`：

1. `reference=none` → `none`；
2. `entry=retry` & `reference=O` → 结果携带的合法 `O` → 请求引用合法 `O` → 抽象词 `O`；
3. `entry=status|end` & `reference=O` → `target_reference` → 请求引用 → 抽象词 `O`；
4. `entry=status` & `reference=P`：
   - `device_busy` 取 `blocking_operation_id`（无则回退 `P`，**红线 1**）；
   - `reference_has_no_session`/`operation_unknown`/`operation_not_found`/缺 bool 的 `request_closed` 取 `target_reference` → 请求引用 → `P`；
   - 本次 `operation_id` 合法且满足 `outcome=uncertain|partial`、`operation_state=running`、`phase=executed_revoked`、`request_closed=true`、`cause` 属 `running|executed_revoked|cleanup_pending`、错误码属 `call_cancelled|transport_unavailable|invalid_response|task_lifecycle_busy|text_submit_not_executed` 或 `cleanup.state=pending|unconfirmed` 时取本次 `operation_id`；
   - 依次取 `start_operation_id` → `session.origin` → `target_reference` → 回退 `P`（**红线 4**）。
5. `entry=observe` & `reference=P`：`partial`/`text_submit_not_executed` 优先取本次 `operation_id`；否则取 `session.origin` → 合法请求引用 → 满足特定采集/观察/不确定条件的本次 `operation_id` → 回退 `P`（**红线 2**）；
6. `entry=end` & `reference=P`：依序取 `error.details.start_operation_id` → `session.origin` → `start_operation_id` → 请求引用 → 回退 `P`（**红线 3**）。

四条安全红线保证：跨 Agent 忙时无 `blocking_operation_id` 不填自身 `op`；`observation_not_found`/`no_ready_observation`/`content_unavailable` 不填自身 `op`；无 `session` 的 `session_ended`/`session_expired`/`control_revoked` 对 `end/P` 不填 `op`；准入被拒的 `start` 不填自身 `op`。

</details>

### 3.3 树块

**`tree v5 full` 示例**：

```text
result v4 ok op=P7391_12
obs O4821_72 fg=com.android.settings#177 at=22:05:11

tree v5 full nodes=8

n1 root 0,0,1080,2400
 n2 button 540,120 "设置"
  n3 button 84,120 "返回"
  n4 input 606,120 "搜索设置" value="" hint="输入关键词"
 n5 scroll 0,300,1080,2400 axis=y
  n6 switch 966,360 "启用" tap checked=true
  n8 "网络"
 n9 group 540,2100 "详情"
end tree
end result
```

**`tree v5 delta` 示例**（按 `set (~)` → `add (+)` → `remove (-)` → `children` → `replace (=)` 顺序；零差异保留 `base` 与 `changes=0`）：

```text
result v4 ok op=P7391_13
obs O4821_76 fg=com.android.settings#177 at=22:05:12

tree v5 delta base=_72 changes=6

~ n4 label=["无线设置"]
~ n5 bounds=[0,300,1080,1800]
+ n11 button "返回上页" !tap
 n12 "网络"
- n8
children n1 = [n2 n5 n11 n9]
= n9 group 540,2100 "详情"
 n10 input @ "备注" value="" hint="输入备注"
end tree
end result
```

#### 核心读树规则

- **行结构**：`缩进 n<ref> [<role>] [<x,y>|<l,t,r,b>|@] "label"… value="…" hint="…" 动作词 标志`。
  - 默认角色推断：首项为引号字符串默认 `text`，首项为几何/`value=`/`hint=`/普通动作/标志/行尾默认 `view`。
  - 默认动作：`button` 默认 `tap`、`input` 默认 `text`、`scroll` 默认 `swipe`；缺失默认动作时末尾写 `!tap` / `!text` / `!swipe`；其余严格源序 `tap → long_press → text → swipe` 插回恢复。
  - 几何：`root`/`scroll` 写 `l,t,r,b`，其他写 `x,y` 中心点，缺失写 `-`，与最近有几何严格祖先同型且数值全等写 `@`（按策略省略则无该列）。
- **delta 锚点 `base=`**：指向基线池中同会话同显示 `<180s` 的已确认 full（当前基线跨度 1–12，备用 full 1–10，选最省字节且 `<80%` full 者）。同前缀写短写 `_<序号>`（仅用于读树，不可作为工具入参）；必须按 `base` 独立应用，不可叠加到上一份 delta。
- **详细补看块 `inspect v3`**：固定 `view=detailed`、两格缩进、方括号 `[l,t,r,b]`、显式动作词、完整未截断原文（节点不输出 `truncated`），不使用默认动作、`@` 或短 base；服务整树上限 128 KiB、`subtree`/`query` 上限 32 KiB。
- **完整性守卫**：MCP 文本不设省略上限；缺少 `end tree`/`end inspect`/`end result` 表示宿主截断，请改用 `structured` 或窄化 `inspect`。

<details>
<summary>展开查看：标志顺序、axis 投影与 compact 节点/标签还原细则</summary>

1. **标志顺序**：`enabled=false|null`、`focused`/`selected`/`protected` 的 `true|null`、`checked=true|null`、`axis=x|y|both`、`resource="…"`、`truncated=true`、`context`。`truncated=true` 只在 compact 有动作非 `input`/`context` 节点 `label` 段超 `250` Unicode 码点时置位（被动正文、`input.value` 与由被动文本提升的 `button` 保留全文）。
2. **`axis` 投影**：按类名强特征与子项单轴排布（最多采样前 16 项、主轴跨度 ≥24px、主轴位移与跨度 ≥ 交轴 2 倍、≥ 半数相邻项交轴重叠，子项优先）判为 `x`/`y`。
3. **compact 裁剪策略**：依序执行露边细条裁剪、`input` 标签去重、无标注非交互 `image` 全裁、祖先复合标签覆盖的被动文本叶裁剪、变空匿名容器清理、隐藏匿名容器扁平化（按裁剪后全部孩子原顺序透传）、无字可点击 `view` 提升为 `button` 与 `resource` 语义短尾名提取（详见 [接口契约 #node](interface.md#node)）。
4. **`~` 行细节**：字段依 `label`/`actions`/`bounds`/`enabled`/`focused`/`selected`/`checked`/`value`/`hint`/`protected`/`axis`/`resource`/`truncated` 顺序，显式保留 `false`/`""`/`[]`/`null`（`bounds=hidden` 表示按策略不交付）。历史链 `[n2 n3]` 与 `chain [...]` 读取仍兼容展开。

</details>

### 3.4 shell 与 timeline 块

```text
shell v2 termination=exited exit_code=0 truncated=false output_bytes=11
alpha
beta
end shell

timeline v1 events=1
event {"at":"2026-11-10T03:00:00Z","phase":"session","code":"active"}
end timeline
```

- `shell v2` 头行按 `termination`、`exit_code`、`truncated`、`output_bytes`（可选 `output_encoding=json`）顺序输出。`output_bytes` 为 `null`（未取到）或 `0`（已知空）时无正文；正整数时紧跟恰好 `output_bytes` 字节原始输出（含控制字符/C1/`Cf`/`\r`/`U+2028`/`U+2029` 时改用 `output_encoding=json` 单行严格 JSON 字符串）。可选后跟 `output_error <canonical JSON>`。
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

所有取消结果一律 `isError=true`，并在 `error.details` 注入保留键 `mcp.cancelled=true` 与 `mcp.cancellation`（`/api/*` 永不产生 `mcp.*`）。

- **独立操作编号与有会话旧版**：取消包装对工作工具发起的自动 `end` 使用独立操作编号 `P_end`（`P_end != P_work`），请求体引用原 `P_work` 并携带 `allow_borrowed=true`，不复用原工作编号。`2025-11-25` 与 `2025-06-18` 会话中的 `notifications/cancelled` 仅取消同一 `Mcp-Session-Id` 内对应 JSON-RPC 请求 ID 的在途 handler，不跨会话影响相同请求 ID 的其他会话；取消包装保留已知服务事实或返回 `operation_unknown`/`uncertain`/`call_cancelled`，只读工具不发 `end`。`2026-07-28` 的流断开取消语义保持不变。

**漏收恢复两段论**：
1. 服务到 MCP 适配器结果丢失：带 `P` 工具返回含 `P` 的结构化 `transport_unavailable`，宿主随后用 `status(P)` 恢复事实；
2. MCP 到宿主结果彻底丢失且宿主无 `P`：需通过已持有的 `O`/`P` 或 `status()` 恢复原会话（不得使用 MCP 请求 ID 作恢复编号）。

---

## 6. 配置与运行

- 控制 App 在 `files/self-deploy/mcp-config.json` 中自动维护适配配置（`service.base_url="http://127.0.0.1:18880"`、`http.listen="127.0.0.1:18882"`、`allowed_origins=[]`），密钥管理与轮换见 [手机侧运维](phone-operations.md)。
- 宿主工具超时必须覆盖服务端 35 秒验证采集预留（`timeout_s <= host_timeout - 35s`）。
- Windows 独立探针校验目录、说明与闭环命令见 [运行手册 §6](runbook.md#6-windows-独立探针)。
