# Agent 接入指南

打开控制 App 并完成 Shizuku 授权后，从「接入信息」复制地址和接入密钥。MCP 客户端使用
Streamable HTTP，直接调用设备服务的脚本使用裸 HTTP。两种入口使用同一接入密钥。
安装、健康检查和独立探针见 [运行手册](runbook.md)。

## 1. 地址与身份

| 调用位置 | Streamable HTTP MCP | 裸 HTTP |
| --- | --- | --- |
| 手机应用或 Termux | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18880/api/<tool>` |
| Windows 主机 | `http://127.0.0.1:18883/mcp` | `http://127.0.0.1:18881/api/<tool>` |

Windows 示例使用以下转发。只使用 MCP 时，建立第二条即可。独立探针需要两条转发。
多设备在线时，为 `adb` 指定目标序列号。

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
```

接入密钥作为 `Authorization: Bearer <接入密钥>`。内部控制和 Shizuku 桥接使用 App 私有令牌。
密钥轮换后从 App 获取新密钥并重新配置所有调用方，见 [手机侧运维](phone-operations.md#6-凭据与轮换)。
服务只监听回环，保持宿主配置私有，避免将端口和凭据转发到局域网或公网。

## 2. Streamable HTTP MCP

在宿主中选择 Streamable HTTP 并填地址与认证头。以下为 Windows 配置形状，手机宿主将端口改为
`18882`。具体配置字段以宿主的 HTTP MCP 支持为准。

```json
{
  "mcpServers": {
    "mobile-use-vnext": {
      "url": "http://127.0.0.1:18883/mcp",
      "headers": {"Authorization": "Bearer <接入密钥>"}
    }
  }
}
```

正式 APK 的 `allowed_origins` 为空。缺失或错误的 Bearer 返回 `401`，通过认证但带
`Origin` 的请求返回 `403`。使用原生 HTTP MCP 客户端发送请求。MCP 由控制 App 在手机上
运行，其可用性随 App 后台与 Shizuku 授权状态变化。

### 2.1 重连并确认工具目录

1. 完全退出并重启 MCP 客户端/宿主进程；
2. 执行 `server/discover` 与 `tools/list`；
3. 应看到固定 13 个工具：`start`、`status`、`observe`、`snap`、`wait_for`、`act`、`inspect`、
   `keepalive`、`end`、`app`、`notify`、`shell`、`diagnose`。`status`、`inspect`、
   `diagnose` 和 `snap` 发布 `annotations.readOnlyHint=true`。

MCP 的 `act` schema 含 `scroll` 分支（`container`/`direction`/`amount`，`amount` 为闭合四档
`step`/`half`/`page`/`full`，省略为 `page`）与 `swipe` 的可选 `duration_ms`（`scroll` 不接受
该时长，注入时长由服务端按档位固定）；`text` 分支另含 `auto_submit`（默认 `true`）与
`submit_ref`（默认 `"enter_key"`，或满足 `^n[1-9][0-9]*$` 且不超过 64 个字符的公开节点编号）。
`scroll` 的内层自动委托只用于 `container.ref` 路径，坐标 `container={x,y}` 不触发：`container.ref`
自身是有效 `role=scroll` 且轴向不兼容时，先沿公开父链回退兼容外层滚动祖先，全部试败后才允许唯一轴向
兼容的严格内层子滚动容器接管（可接纳同视口也可非同视口，不要求双向 ≥85% 同视口或面积占比门槛）；
内层也无解时，若兼容祖先进入过规划则返回其首个规划错误，否则返回 `422 unsupported_node_action`
（`reason=axis_mismatch`）。同轴容器 3 轴轨迹失败时的内层兜底仍不接受同视口子容器。非滚动包装壳
仅在“没有滚动祖先，或至少一个有几何的有效滚动祖先仅因轴向失配被跳过且没有兼容祖先进入规划”，并且没有
首层 `ancestor_invalid` 时，下探覆盖其主体（≥50%）的唯一内层滚动容器；有兼容祖先进入规划而失败时
返回该规划错误，不触发下探。缺 `swipe` 的未禁用 `role=scroll` 节点（含非滚动目标的最近滚动祖先）
向兼容滚动祖先提升，最近滚动祖先禁用或无几何的 `ancestor_invalid` 停步只适用于该非滚动/缺 `swipe`
路径。两类内层委托都在筛选阶段以遮罩/浮层过滤剔除候选；没有任何兼容祖先进入规划时，才按原入口返回
`not_scrollable`/`target_missing_action`/`ancestor_missing_action` 等 `422`。
观察质量与滚动效果的字段和投影见[接口契约](interface.md)与 [MCP 入口](mcp.md)，本页不重复滚动判据。

覆盖安装或密钥轮换后，重新连接 MCP 宿主并刷新工具目录。

MCP 服务在 `server/discover` 与兼容 `initialize` 响应中发布同一份精简英文 server instructions，
聚焦跨工具工作流（`start` 与 `O`/`P` 交接、消费与只读工具边界、`reference` 用法）、界面树/图片信号
判读要点（`obs`、`full`/`delta` `base` 还原、`change=matched_base`、`hint=snap`/`hint=wait_for`）、错误恢复与租期控制，不内嵌
完整编码图例。宿主仍建议将该说明提供给模型；同时，13 个工具描述与属性描述以面向调用方的英文自包含
核心前提、参数分流与恢复边界（`start` 简述 `O` 与 `base`，`act` 简述树行读法与 `O`/`P` 恢复），确保未注入
instructions 的宿主也可直接调用。客户端若处理文本观察，需保留所有仍可能被引用的历史完整树，并用
`base` 指向的 full 与本次 delta 逐条重建当前树（完整文本编码规则见 [MCP 入口 §3](mcp.md#3-结果投影)）。
基线池保存 1 条当前基线与至多 4 条备用 full，均要求采集龄小于 180 秒；当前基线可覆盖跨度 1–12，
其他备用 full 覆盖跨度 1–10，不能按修订数提前淘汰仍可能被引用的 full。

### 2.2 结果模式

MCP 适配器对每次工具调用提供 `both`、`text`、`structured` 三种结果模式。模式只选择表示
形式；三种模式承载同一份事实与同一张图片，不用于脱敏或截断：

| 模式 | `content` | `structuredContent` | 适用 |
| --- | --- | --- | --- |
| `both` | 紧凑 `result v4` 文本与图片 | 完整 `Result` JSON | 显式选择；同时需要两种形式 |
| `text`（默认） | 紧凑 `result v4` 文本与图片 | 不发送 | 默认模式；只读取文本通道的宿主 |
| `structured` | 图片；`isError=true` 时附最小 `diagnostic v1` 文本 | 完整 `Result` JSON | 会把结构化结果交给模型或程序的宿主 |

`text`/`both` 的文本是面向调用方的紧凑投影。文本省略整个 `observation.quality`，并把
`effect` 投影为明确态单行 `effect=observed`/`effect=not_observed`、条件省略
`effect=unknown`；同时省略 `observation.origin`、`observation.revision`、
`observation.actionable_until`、`session.agent`、`inspection.origin`、默认 JPEG
`media_type`、日期与纳秒部分。
`/api/*` 与 `both`/`structured` 的
`structuredContent` 完整无损保留 `Result` JSON，含全部审计字段、三态与空集合语义。需要
精确机器字段时使用 `structured` 或 `both`，逐项规则见 [MCP 入口](mcp.md)。

- `both` 同时发送文本与结构化两种表示，传输与上下文占用更大；宿主明确只消费一种形式时使用
  对应单向模式。
- `text` 文本以 `result v4 <ok|err> [op=<P>] [state=…] [outcome=…] [phase=…]` 开头、
  `end result` 结束；常规成功省略 `outcome=executed`，错误结果、`not_executed`、
  `uncertain`、`partial` 与带 `state=` 的重放摘要显式输出 `outcome=…`。缺少终止行表示文本
  被宿主截断，应改用 `structured` 或通过 `inspect` 的 node/query 收窄。
- `structured` 成功且无图时 `content=[]`；不接受空 content 的宿主使用 `both` 或 `text`。
  错误附带的 `diagnostic v1` 以 `diagnostic v1 is_error=true` 开头、`end diagnostic`
  结束，只用于解释，不代表完整结果。
- 模式不改变工具目录、入参 schema、认证、归属或 `/api/*` 契约；不发布 `outputSchema`。

`text` 中每次观察写成单行，`obs ` 之后首个不含 `=` 的字段是完整 `O`：

```text
obs [<O>] [status=…] [fg=…] [at=HH:MM:SS] [visual=…] [change=…] [hint=…] [screen=<W>x<H>[@<display_id>]] [rot=…] [missing=…]
```

结构化结果中该编号仍是 `observation.id`。`visual` 仅在观察带该字段时出现，取值为
`loading`/`image_heavy(<pct>%)`/`media_surface`/`sparse_tree`（判据见
[接口契约](interface.md#observation-与-quality)）；`full` 观察输出本次分类，`delta` 中
`loading` 及 `wait_for` 终帧的 `sparse_tree` 均保留，其余同态省略。`structured` 的
`observation.visual` 使用同一值。`change` 映射 `observation.tree_change`，只在 `act` 常规
成功时出现（`unchanged`/`detail_only`/`matched_base`；常规内容变化时省略，`unchanged` 不
要求本次差分为空）；`hint` 映射 `observation.hint`
（`snap`/`wait_for`）。调用方按 `hint` 分流：`hint=snap` 用同一 O 调 `snap` 核对画面（只读，
不消费也不发布 O）；`hint=wait_for` 用 `wait_for` 等条件或稳定。稀疏帧可能提示等待；
`wait_for` 终帧仍稀疏且无有效图时改为提示截图。`change=matched_base` 表示
前后树内容或公开语境有变且差分零差异命中历史基线。可见 O/P 形如
`O4821_72` 与 `P7391_12`：
`O`/`P` 后接 4 位十进制实例标签（`1000`–`9999`，无前导零）、`_` 与单调序号，与 `/api/*`
使用同一编号。`start` 首帧的会话屏 `display_id` 从 `obs` 行的
`screen=<W>x<H>@<display_id>` 读取；`snap` 的 `image` 与 `app(list)` 的 `display=` 也给出
同一编号。O 的输入期限默认约 60 秒并受会话租期截断，文本省略该字段；精确截止时间见
`structured`，过期以服务端反馈为准。

`recovery` 行写作 `recovery entry=<entry> ref=<精确 O/P|O|P|none> [input=…] [cause=…]`：
能确定性证明时 `ref=` 直接给出可抄用的真实编号，抽象词 `O`/`P` 只在无法证明安全时出现；
`structured` 中的 `recovery.reference` 仍是 `"O"`/`"P"`/`"none"`。`outcome=partial` 的首次
结果在附带有效新 ready O 时省略 `recovery`；重复 P、`status(P)` 或交付失败时，在会话仍活动
且无实时阻塞时给出 `observe(P, retired)`，撤权或实时阻塞按 `recovery` 的覆盖规则处理。

普通观察树由 `tree v5` 标识，完整块头只写 `nodes`，差分块头写 `base` 与 `changes`。普通
节点几何在 `root` 与 `scroll` 上为四元 `l,t,r,b`，其他角色为二元 `x,y` 中心点；`~` 行的
`bounds` 按同一角色规则使用 `[x,y]` 或 `[l,t,r,b]`，`hidden`/`null` 分别表示按策略省略与
未知。compact 投影还会执行固定净体（露边细条、`input` 重复标签、无标注装饰图、祖先复合标签
覆盖的被动文本叶、隐藏匿名容器扁平化、无字可点击容器的文本提升与 `resource` 短尾名），并
对有动作、非 `input`、非 `context` 节点中超过 `250` 个 Unicode 码点的 `label` 段前置截取
前 `250` 个码点、在 `resource=` 之后写 `truncated=true`；未超过的段不截断、不置位，无动作
正文与 `input.value` 保留全文，截断不追加
省略号。`base`
指向基线池中的已确认 full，要求同一会话 origin、同一目标显示 ID/代次及采集龄 `< 180s`，
池中保存 1 条当前基线与至多 4 条备用 full。当前基线可用跨度 1–12，其他备用 full 为 1–10；
备用 full 成功选回后，从下一次发布起成为当前基线。服务拿每份 full 自己的节点编号重新匹配
同一采集，再按实际 `tree v5` 普通树块计量 UTF-8 字节。只有
`10×deltaBytes < 8×candidateFullBytes` 的候选合格，取最短
delta，平手优先当前基线、再取较新 revision。指向同一个完整 base 的多条差分分别应用到该整树，
不能叠加在上一份 delta 上。`base=_72` 是文本读树简写，不能作为后续工具调用的引用。
`observe(P)` 与 `full=true` 强制 full；`inspect(base)` 在基线仍在池内时可回看。需要操作当前
观察时使用 `obs` 行的完整 O，需要看历史树时使用完整历史 O。

`inspect` 继续使用 `inspect v3` 的两格缩进、方括号矩形和显式动作词，始终交付四元
`[l,t,r,b]` 与完整未截断的 label，不输出节点级 `truncated`。`tree v5` 的默认动作、
`@` 同几何引用（矩形或中心点）与短 base 不适用于补看块。
未知或无法无损表达的字段继续在文本中使用绝对 JSON Pointer 的原值兜底；解析时按块头
`tree v5`、`inspect v3` 分派，不要混用两种语法。

选择方式：

- **进程默认**：显式 `-result-mode` >
  `MOBILE_USE_MCP_RESULT_MODE` > `text`。
  值只接受 `both`、`text`、`structured`；显式空值、前后空白、大小写变体或非法值启动失败，
  退出码为 `2`，不回退到环境变量。
- **HTTP 每请求**：`X-Mobile-Use-Result-Mode: both|text|structured` 覆盖进程默认。该头必须
  恰好一个精确值；空值、多值、逗号、前后空白与大小写变体在工具执行前返回 `400`。无此头
  时使用默认。
- 该头只在适配器内使用，不发送给设备服务，也不影响认证、会话归属或 STOP。

HTTP 宿主在原有 `Authorization` 头之外按需添加：

```json
{
  "mcpServers": {
    "mobile-use-vnext": {
      "url": "http://127.0.0.1:18883/mcp",
      "headers": {
        "Authorization": "Bearer <接入密钥>",
        "X-Mobile-Use-Result-Mode": "text"
      }
    }
  }
}
```

正式 APK 的手机适配器默认使用 `text`。客户端按请求头选择其他表示。
逐块语法、取消保留键与图片规则见 [MCP 入口](mcp.md)。

## 3. 裸 HTTP

以下 PowerShell 示例使用 Windows 转发地址。手机内调用将 `18881` 改为 `18880`。
所有工具使用 `POST /api/<tool>`，必须携带：

```text
Authorization: Bearer <接入密钥>
X-Mobile-Use-Contract: 40
Content-Type: application/json; charset=utf-8
```

```powershell
$accessToken = Read-Host "接入密钥" -MaskInput
$headers = @{
    Authorization           = "Bearer $accessToken"
    'X-Mobile-Use-Contract' = '40'
}
Invoke-RestMethod http://127.0.0.1:18881/api/status -Method Post `
  -Headers $headers -ContentType 'application/json' -Body '{}'
```

- `can_start=true` 才可开始普通工作；`/health` 正常、端口监听或进程存在都不是准入证明。
- 工作工具建议始终预分配 `X-Mobile-Use-Operation: P...`；响应丢失后可用 `status(P)` 查询
  原事实。没有 P 的服务端生成操作只能按 `status()` 恢复自身唯一活动启动 P。
- 不自动重试、不跟随重定向、不排队；同一 P 重复到达只返回原操作视图。
- `409 device_busy` 表示已有普通工作，应串行化调用，不要并发重试。

### 3.1 `app` 接入示例

`app` 必须是严格 JSON：根对象只允许 `kind` 与另外八个已声明顶层成员（共九个成员），未知字段、重复键、
大小写变体、显式 `null` 与尾随第二个 JSON 值都会被 `422 invalid_request` 拒绝，请求体上限
8 KiB。七个 kind 都接受全部已声明顶层成员，但只有该分支的生效成员进入服务端请求；冗余成员
只做类型检查后忽略。

```json
{"kind":"find","query":"设置"}
{"kind":"list","reference":"O4821_72"}
{"kind":"list","reference":"P7391_12","scope":"primary","app":"com.example.target"}
{"kind":"open","reference":"O4821_72","target":{"app":"com.example.target"}}
{"kind":"claim","reference":"O4821_72","target":{"task_id":42}}
{"kind":"handoff","reference":"O4821_72","target":{"task_id":42},"restore_foreground":true}
{"kind":"close","reference":"O4821_72","target":{"app":"com.example.target"}}
{"kind":"kill","reference":"O4821_72","target":{"task_id":42}}
{"kind":"kill","reference":"O4821_72","target":{"app":"com.example.target"}}
```

生效 `target` 的 `task_id` 与 `app` 互斥（`find`/`list` 的 `target` 不生效，只做嵌套键与类型检查）；`open` 只接受 `target.app`，`kill` 接受 `target.task_id`
或 `target.app`，`claim`/`handoff`/`close` 接受两者之一。`find`/`list` 是查询，成功或失败
都不返回 `outcome`；其余五个 kind 成功返回 `outcome=executed` 与原会话屏的一次 full 无图
观察。`find` 使用 detached P；`list` 的 P 绑定 `reference` 解析到的原会话。每次新调用都
使用自己的新 P。`kill` 按从任务清单解析并核验的 Android 用户对整个
包执行一次 `force-stop`；包入口需要全设备同包 live 任务均属本会话，或凭 `close` 留下的
关闭资格进入。`act`、`inspect` 与 `app` 的引用字段都是 `reference`；旧 `observation_id`
按未知成员拒绝。

`act` 的常见省略形式与显式关闭（假设同一示例观察包含按钮 `n2`、滚动容器 `n3`、输入框 `n5`、提交按钮 `n7`；以下各请求为独立示例）：

```json
{"reference":"O4821_72","operation":{"type":"tap","target":{"ref":"n2"}}}
{"reference":"O4821_72","operation":{"type":"text","target":{"ref":"n5"},"text":"查询"}}
{"reference":"O4821_72","operation":{"type":"tap","target":{"x":100,"y":200}}}
{"reference":"O4821_72","operation":{"type":"scroll","container":{"ref":"n3"},"direction":"down"}}
{"reference":"O4821_72","operation":{"type":"tap","target":{"ref":"n2"},"bubble":false}}
{"reference":"O4821_72","operation":{"type":"text","target":{"ref":"n5"},"text":"草稿","auto_submit":false}}
{"reference":"O4821_72","operation":{"type":"text","target":{"ref":"n5"},"text":"周杰伦","submit_ref":"n7"}}
```

ref 点按/长按默认 `bubble=true`：直接目标的固定 4 级样点只要求目标子树内单命中，子树外同级交互节点不参与；4 级全败后补 2D 残余安全区（自由块不小于 `16×16px`），残余安全区的单命中候选还要求落点无外部交互拥有者覆盖；同一目标下纯被动子节点重叠且整树同点命中均属目标自身或被动载体、无外部交互拥有者覆盖时消歧通过；同视口子容器允许带不超过 `25%` 面积的小角标委托，`bubble_colocated` 优先内层共位节点；目标可交互但缺当前动作且在 `bubble=true` 时向下委托唯一支持该动作的同视口子容器，绝不向祖先冒泡（`bubble=false` 保持原拒绝）；原目标无 `tap`/`long_press`/`text` 动作时仍在目标视觉区内尝试最近交互祖先提升，遇竞争控件止漂并自动吸附唯一局部共位按钮；`scroll` 支持同视口滚动栈直传；内层自动委托只用于 `container.ref` 路径，坐标 `container={x,y}` 不触发：轴向不兼容时先试兼容外层滚动祖先，全部试败后仍试唯一可执行的内层滚动子容器（可接纳同视口也可非同视口，不要求双向 ≥85% 同视口或面积占比门槛）；内层无解时若有兼容祖先进入规划则返回其首个规划错误，否则返回 `axis_mismatch`；同轴容器 3 轴轨迹失败时的内层兜底仍不接受同视口子容器。非滚动包装壳仅在“没有滚动祖先，或至少一个有几何的有效滚动祖先仅因轴向失配被跳过且没有兼容祖先进入规划”且无首层 `ancestor_invalid` 时，下探覆盖其主体（≥50%）的唯一内层滚动容器；有兼容祖先进入规划而失败时返回该规划错误，不触发下探。缺 `swipe` 的未禁用滚动节点（含非滚动目标的最近滚动祖先）在最近滚动祖先未禁用且有几何时向兼容祖先提升，`ancestor_invalid` 首层停步只适用于该提升路径；两类内层委托在筛选阶段排除前景遮罩/浮层遮挡；坐标目标取最内层，不可行时沿命中祖先回退或唯一可执行消歧，不进入内层委托；遇静态目标解析或规划 `422`（`invalid_target`/`unsupported_node_action`/`ambiguous_point`/`no_safe_point`/`no_safe_trajectory`）时，若 `error.details.candidates` 非空，取首个 `executable=true` 的 `ref` 用同一 O 与新 P 重试（无候选或无可执行项时按错误原因另行处理）；上述 5 码之外，`422 text_target_uncertain` 且 `stage=target`、`reason=target_not_editable` 在存在合法输入候选时同样附带既有 `candidates`，按同一方式重试，`target_protected` 不带候选。`scroll` 的静态候选已按前景上下文过滤：与请求目标不属于同一顶层窗口、被点击遮罩叶或同窗口后序实体浮层面板遮挡的容器不会出现在 `candidates` 中，全部被剔除时省略该字段且不回退被遮挡的背景页面，此时按错误原因处理而不是改试背景页；被前景浮层覆盖的容器也不会标成 `executable=true`。坐标目标不传 `bubble`。`text` 的直接 ref 目标要求 `role=input`、公开动作含 `text`、未禁用与正面积几何，不要求 `tap`；`protected` 检查只用于这种具备 `text` 的直接输入（`protected=false`），`role=input` 但缺 `text` 仍返回 `text_target_uncertain`（`stage=target`、`reason=target_not_editable`）。非输入目标可按包装壳、非交互占位子或外部共位输入定向绑定：包装壳在目标小于 50% 屏幕面积时只接受唯一 `RoleInput`，该输入不可合法聚焦时直接失败；非交互占位子取最近交互祖先，存在最近交互祖先但无法聚焦时硬停、不再尝试共位吸附；共位吸附仅适用于非交互且小于 50% 屏幕面积的目标，要求没有最近交互祖先，候选既非目标的公开祖先也非其后代、先通过共位匹配与反底板守卫，再统计所有 `RoleInput`（含受保护、禁用、缺 `text`），唯一后才校验合法与可聚焦。包装壳与共位吸附均不绕过受保护/禁用框；未命中时按上文的 `target_not_editable` 候选处理。`text` 默认 `auto_submit=true`、`submit_ref="enter_key"`，一次调用已包含必要聚焦（已聚焦 ref 走零点击快路径，未聚焦时在目标子树内规划唯一安全落点，可委托唯一合法同视口输入子框，并至多点击一次，随后至多 3 次只读复查确认获焦：首帧立即、其后 `60ms`/`120ms` 退避，窗口上限 `1200ms`，绝不重发聚焦点击）、全文写入、写后精确确认（刷新值相等即完成；否则至多 3 次只读读回，退避 `40ms`/`80ms`/`150ms`、墙钟上限 `1000ms`，几何变化时至多一次严格写后重绑定）和至多一次 ENTER，不需要先 tap 或另发 ENTER；草稿、多行、逐字段填写或清空但不提交时显式 `auto_submit=false`（此时 `submit_ref` 只做语法校验后忽略）。`submit_ref="n<ref>"` 表示写后点击该提交按钮：认领前按完整 tap 规划校验，写前灰置也接受，写后重验启用状态与安全落点，失败不补发 ENTER。复合 text 结果携带 `text_input.write/submit`；`submit=uncertain` 先观察页面，不原样重发。`write=executed` 且提交确定未派发时 `outcome=partial`、`error.code=text_submit_not_executed`
（期间 STOP 撤权为 `control_revoked`），首次结果通常附带新的 ready O；用 `obs` 行取该 O
继续，需要时再读回框值，不重放原文字。text 派发阶段失败时读取 `error.details.stage/reason/dispatch` 区分未派发、目标不唯一、读回不等与提交问题，不要解析 `message`；认领后重验的 `409 target_changed` 按统一 `phase=revalidate` 详情处理；静态准入的自动解析与委托保持静默，不写 `Result.auto_recovery`；经零派发重验自动恢复并进入派发时，该字段仅覆盖 `tap`/`long_press`/`text`/`scroll` 四种 kind；raw `swipe` 的瞬态复检不发布该字段；`original_ref`/`recovered_ref` 按[接口契约 §2](interface.md#2-结果分层与错误)条件出现（纯坐标省略），`strategy` 与 `attempts` 见该节。写入或提交仍 uncertain 且会话活动时按 `recovery entry=observe ref=<P>`（`structured` 中为 `recovery.entry`）用新 P 获取现场，而不是循环 `status(P)`。

P 的两种用法：`observe({"reference":"P7391_4"})` 的 `reference` 引用本 Agent 已有的
`P7391_4` 原操作，不是本次 `observe` 的请求体 P；本次调用仍使用自己的新 P。
`status(P7391_4)` 和重复 P 查询保存的操作事实。五种 `app` 变更的终态可返回定格 `AppView`；
查询 `find`/`list` 的旧 P 只带 `app.kind`，需要实时集合时以新 P 发起查询。重放不重新采集。

如果 `act` 静态拒绝为 `unsupported_node_action` 且 `reason=no_interactive_ancestor`，有效屏内
裁剪中心可能出现在 `error.details.target_center`。尝试坐标点按或长按时省略 `bubble`，用仍有效
的原 O 和新 P 发起独立准入；坐标本身只提供几何事实。

`diagnose({})` 在本 Agent 有未结束会话时聚焦该会话及其期间发起的无会话归属操作。
用 `diagnosis.error_counts`（文本行 `diagnosis.error_counts=`）查看整个诊断窗口的错误码计数。
要查特定历史操作或观察，传原 O/P 作为 `reference`；该查询不附汇总计数。

### 3.2 `wait_for` 条件等待示例

外层“先等几秒再 `observe`”的轮询把每一帧都变成新 O 与一次完整往返。已知界面会在数秒内就绪
时，改用一次服务端条件等待：

```json
{"reference":"O4821_72","absent_query":"加载中","timeout":15}
{"reference":"O4821_72","query":"完成","stable":true,"timeout":20}
{"reference":"O4821_72","timeout":5,"image":true}
```

```powershell
$wait = Invoke-RestMethod http://127.0.0.1:18881/api/wait_for -Method Post `
  -Headers $headers -ContentType 'application/json' `
  -Body '{"reference":"O4821_72","query":"完成","timeout":20}'
$wait.wait.trigger      # query / absent_query / stable / timeout
$wait.wait.matched      # ["query"]；没有可判定项时该成员缺失
$wait.wait.elapsed_ms   # 自准入完成到终帧发布的耗时
$newOid = $wait.observation.id
```

- `timeout` 必填、1–40 秒，`stable=true` 时至少 2。到时不是错误：只要验证采集成功，结果仍带
  新观察与 `wait.trigger=timeout`，`wait.matched` 至少包含 `timeout`；终帧若同时命中
  `query`/`absent_query`，对应项也按固定顺序列出，调用方按 `observation` 继续即可。
- 条件或稳定判据满足后服务立即返回，不跑满 `timeout`；等待期不发布中间帧，只有最终验证采集
  发布一个新 O。`query`/`absent_query` 只匹配当前公开可见树，视口外内容不参与。
- `stable=true` 要求连续 3 帧内容摘要一致（至少跨越 1.2 秒）。摘要忽略节点坐标、ref
  与无动作叶子的文本，因此倒计时或实时进度可以继续变化。页面内容条件仍可用
  `query` 或 `absent_query`，它们匹配完整公开树。
- 宿主侧工具超时必须覆盖验证采集：该阶段整体受 35 秒固定预留截止约束，带图与无图调用都按
  `timeout <= host_timeout - 35s` 预留。宿主默认 60 秒时，`timeout` 取 25 秒以内；否则宿主
  会取消本次调用。
- 取消语义：STOP 与 `end` 会释放工作位并把 `409 control_revoked` 交付给调用方；MCP 取消与
  客户端断连同样立即关闭等待并释放工作位，但由适配器（有界 `end(P)`，`call_cancelled`）或
  传输层收尾。取消不证明设备侧已撤回，也不保证本次等待产出观察。
- 等待期独占唯一普通工作位：同会话的 `observe`、`snap`、`act`、`app`、`shell` 立即返回
  `409 device_busy`。已知很慢的流程用一次较长 `timeout`，不要并发试探。

### 3.3 长命令与受管 shell 预算

受管 `shell` 接受可选 `timeout`（1–900 秒，省略 60 秒）。构建、日志抓取、安装等合法长命令
应按实际耗时显式设置，而不是把宿主整体超时放大：

```json
{"reference":"O4821_72","command":"logcat -d -t 500","timeout":120}
```

- 服务端工作位期限为 `timeout + 90s`，HTTP handler 在通过鉴权与严格解码后把本请求的写期限
  调到 `timeout + 110s`（全局 `WriteTimeout=90s` 对其它请求不变），错误写入收敛为 15 秒并复位。
- 未显式设置 `client.Config.Timeout` 的 Go 客户端与手机 HTTP MCP 对 `Shell` 使用
  `timeout + 150s`，其它工具仍为 90 秒；显式配置或更短的调用方 `ctx` 优先。宿主侧工具超时
  至少应覆盖 `timeout + 160s` 的本地余量。
- 运行中 `status`/`keepalive` 返回的 `session.expires_at` 是当前有效上限
  （`max(常规租期, 工作位临时保护截止)`）；命令结束或 `work_deadline` 结案后回落到常规租期。
- 宿主先取消但服务仍受管时，不要重发命令；用原 `P` 调 `status(P)` 查询真实结局。只有
  `termination=unknown`/`shell_result_unconfirmed` 时，下一次 `observe` 才是核验现场的入口。
- 长时间运行会继续独占唯一普通工作位；只读 `status`、`inspect`、`diagnose`、`end` 与 STOP
  不受阻。

### 3.4 `snap` 立即看当前画面

只需要确认弹窗遮挡、画布内容或页面布局时，不必为了取图先读树：

```powershell
$snap = Invoke-RestMethod http://127.0.0.1:18881/api/snap -Method Post `
  -Headers $headers -ContentType 'application/json' -Body '{"reference":"O4821_72"}'
$snap.operation_id       # 本次 P
$snap.image.width        # 输出 JPEG 像素尺寸
$snap.image.screen       # 准入时会话绑定显示的几何快照
[IO.File]::WriteAllBytes("snap.jpg", [Convert]::FromBase64String($snap.image.base64))
```

- `snap` 只读当前屏的一张图，不读树、不发布观察、不续租、不认领 O；原 O 仍按自己的
  `actionable_until` 与 `act` 实时重验使用。MCP `text` 通道把这次结果写作单行
  `image <W>x<H> read_only screen=<W>x<H>[@<display_id>] [at=<HH:MM:SS>]`，`display_id` 即当前会话屏。
- 成功结果只有 `operation_id` 与顶层 `image`；`image.base64` 是 JPEG 字节，元数据与树/图片
  附加材料同形，并固定 `read_only=true` 与 `screen`。
- 重复使用同一 P、或对 `snap` 的 P 调 `status(P)`，只返回无图操作摘要，不重读设备。
- 需要同时取新树和图时仍用 `observe(image=true)`；需要在条件满足后取图时用
  `wait_for(image=true)`。
- 失败是顶层 `error`：`display_unavailable`、`stale_screen`、`image_capture_failed`、
  `image_stale`、`control_revoked` 等；请求取消只结束本次读取，不撤销会话。

## 4. 错误与恢复映射

| 现象 | 含义 | 处理 |
| --- | --- | --- |
| `/mcp` 无 token 返回 `401` | 正常：适配器在监听且要求认证 | 带 `Authorization: Bearer <接入密钥>` |
| `/mcp` 带 token 用 GET 返回 `405` | 正常：MCP 客户端应使用 POST | 用 MCP 客户端连接，不用 GET 判断 |
| 带 token 仍 `401` | 密钥错误或已轮换 | 从 App 复制当前接入密钥，更新宿主配置并重连 |
| `403 forbidden` | 正式 APK 的来源列表为空 | 使用不带 `Origin` 的原生 HTTP MCP 客户端 |
| `400 invalid result mode` | 模式头不是单个精确的 `both`/`text`/`structured` | 去掉多值、逗号、前后空白与大小写变体；不设置则使用默认 |
| 适配器启动即退出 | 端口被占用、配置错误或二进制不匹配 | 查看控制 App 的「组件状态」和「运行详情」 |
| `409 contract_mismatch` | 普通契约版本不一致 | 整组更新服务/App/客户端，不要只升一侧 |
| `409 device_busy` | 已有普通工作 | 读 `blocking_operation_id`，串行化后重试 |
| `409 task_target_ambiguous` | `claim`/`handoff`/`close` 按包名匹配到多个任务 | 读 `details.task_ids`，用精确 `task_id` 加新 P 重试；不取第一个 |
| `409 close_refused_borrowed` | 关闭目标含借入窗口且 `allow_borrowed=false`，详情给出 `retry_parameter="allow_borrowed"` | 先 `handoff` 该窗口，或显式传 `allow_borrowed=true` 并接受销毁 |
| `409 kill_refused_playback` | 播放或前台服务已确认时详情给出 `retry_parameter="allow_stop_playback"`；状态未知时省略 | 仅已知状态的拒绝可通过显式传 `allow_stop_playback=true` 越过 |
| `409 kill_refused_*` / `409 root_unavailable` | 无本会话 owned 任务或有效关闭资格、同包任务并非全部 owned、他屏仍有同包任务、FGS/播放门禁，或 root 不可用 | 按受控原因处理，不绕过身份与播放检查；`close` 确认关闭 owned 任务后可在 5 分钟内按包请求 `kill`，同包多窗口不再单独拒绝 |
| `409 task_lifecycle_busy` | 该 task 仍有未确认的旧搬移/删除责任 | 用 `status` 与 `app.list` 核验现状；只限制该任务，稍后新 P 重试 |
| `503 app_list_unavailable` | 应用清单读取失败 | 条件恢复后用新 P 重新 `app.find`，不伪造空列表 |
| `504 app_launch_unconfirmed` | `app.open` 已派发启动但归属未确认 | 按 `recovery entry=observe`、`reference=P` 用 `observe`/`app.list` 核验（仅传输超时且未知操作结果时先用 `status(P)` 确认是否已完成）；不重放启动 |
| `409 observation_expired`/`target_changed` | O 过期或目标变化 | `target_changed` 的重验失败结果通常已带新观察：用它的 O 加新 P 重试；没有 `observation` 时再 `observe`。`reason=lineage_changed` 且结果返回 `error.details.changed_ref` 时，它指向第一个确实缺失、能唯一确定的具体公开祖先（仅平移的祖先不会被指名）；`bubble_ancestor` 的最近交互祖先变化时指向原先的交互祖先，即使它仍存在；不要据此重放旧动作 |
| `409 text_submit_not_executed` | 复合 text 写入已确认、提交确定未派发（`outcome=partial`） | 结果通常已附带新的 ready O，直接用它继续；没有新 O 时按 `recovery entry=observe` 获取现场；不要重放原文字，也不要自动补发 ENTER |
| `503 delivery_unavailable` | 慢交付额度不足 | 等待既有结果交付后再试，不排队 |
| `504 action_result_uncertain` | 输入已派发但结果未知 | `status(P)`/重新观察，不重放 |
| `409 session_not_found`/`operation_not_found` | 引用不属于当前身份或已淘汰 | 重新建立会话，不猜测旧引用 |
| `409 operation_unknown` | 原 P 已不可定位 | `status` 无法证明过去未执行；`end(P)` 会封闭其未来接纳，结果保持 `uncertain`，不得改结束当前其它会话 |
| 传输超时且持有 P | 服务事实可能已提交 | `status(P)` 查询；不重发动作 |
| 传输超时且未持有 P | 只读查询未完成，或服务已生成 P 但客户端未知 | 只读可重查；工作不重发，先用 `status()` 恢复启动 P/会话 |

独立 STOP 不受普通契约影响；`accepted=true` 只表示停止边界已绑定，物理清理仍看与该原会话
同帧的 `status.cleanup` 与 App 历史。`can_start=true` 不要求旧 cleanup 已全部 `confirmed`。

## 5. 最小示例

```powershell
$accessToken = Read-Host "接入密钥" -MaskInput
$headers = @{
    Authorization           = "Bearer $accessToken"
    'X-Mobile-Use-Contract' = '40'
}
$start = Invoke-RestMethod http://127.0.0.1:18881/api/start -Method Post `
  -Headers $headers -ContentType 'application/json' -Body '{}'
$oid = $start.observation.id
Invoke-RestMethod http://127.0.0.1:18881/api/observe -Method Post -Headers $headers `
  -ContentType 'application/json' -Body (@{ reference = $oid } | ConvertTo-Json)
Invoke-RestMethod http://127.0.0.1:18881/api/end -Method Post -Headers $headers `
  -ContentType 'application/json' -Body (@{ reference = $start.operation_id } | ConvertTo-Json)
```
