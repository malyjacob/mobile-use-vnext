# Agent 接入指南

本指南面向 **AI Agent 开发者、MCP 宿主集成者与自动化脚本编写者**，说明如何接入 `mobile-use-vnext` 的 **Streamable HTTP MCP** 与 **裸 HTTP REST API**、理解 `O/P` 一次性授权流、配置结果模式并处理错误恢复。

> **非编程用户 / 零基础快速体验？** 请直接阅读 **[零基础安装与接入教程](quickstart.md)**（包含 Shizuku 安装渠道与视频、手机端 RikkaHub 直连及电脑端复制即用的 AI 自动配置提示词）。
> 安装、健康检查与独立探针验收见 **[运行手册](runbook.md)**；主机侧全虚拟屏 Agent 量化评测见 **[E2E 基准评测](benchmark.md)**。

---

## 快速概览：典型会话闭环

打开「Mobile Use 控制」App 并完成 Shizuku 授权后，从首页「接入信息」复制地址与 **接入密钥**。两种入口共用同一份接入密钥，内部控制同步与 Shizuku 桥接则使用 App 私有令牌。

```mermaid
sequenceDiagram
    participant C as Agent / MCP 宿主
    participant S as device-service / device-mcp
    C->>S: 1. status({}) — 确认 can_start=true
    C->>S: 2. start({}) — 获取会话与首个 full 观察 O1
    loop 交互循环（act 认领当前 ready O 后单向消费）
        C->>S: 3. act(reference=O1, ...) / watch / wait_for / observe / snap
        S-->>C: 按工具和执行结果交付观察或图片，使用实际返回的 ready O
    end
    C->>S: 4. end(reference=P_or_O) — 撤权并启动异步收尾
```

---

## 1. 地址与身份

| 调用位置 | Streamable HTTP MCP（推荐） | 裸 HTTP REST API |
| --- | --- | --- |
| **手机应用或 Termux（回环直连）** | `http://127.0.0.1:18882/mcp` | `http://127.0.0.1:18880/api/<tool>` |
| **Windows 主机（ADB 转发）** | `http://127.0.0.1:18883/mcp` | `http://127.0.0.1:18881/api/<tool>` |

Windows 端口转发命令（仅用 MCP 时建立第二条即可；独立探针需要两条全部建立；多设备在线时加 `-s <设备序列号>`）：

```powershell
adb forward tcp:18881 tcp:18880
adb forward tcp:18883 tcp:18882
```

- **认证头**：两个入口均使用 `Authorization: Bearer <接入密钥>`；裸 HTTP 工具请求还必须携带 `X-Mobile-Use-Contract: 81`。
- **密钥轮换**：轮换后旧密钥立即失效，须从控制 App 复制新密钥并重新配置所有调用方，详见 [手机侧运维](phone-operations.md#6-凭据与轮换)。
- **回环隔离**：服务仅监听 `127.0.0.1`，请保持宿主配置私有，不要将端口或凭据暴露到局域网或公网。

---

## 2. Streamable HTTP MCP

在 MCP 宿主中选择 **Streamable HTTP**，填入地址与认证头（以下为 Windows 转发配置，手机端将端口改为 `18882`；具体 JSON 字段名以宿主规范为准）：

```json
{
  "mcpServers": {
    "mobile-use-vnext": {
      "url": "http://127.0.0.1:18883/mcp",
      "headers": {
        "Authorization": "Bearer <接入密钥>"
      }
    }
  }
}
```

- **Origin 门禁**：正式 APK 的 `allowed_origins` 为空。缺失或错误的 Bearer 返回 `401`；通过认证但携带浏览器 `Origin` 头的请求返回 `403`。请使用原生 HTTP MCP 客户端。
- **生命周期**：MCP 进程由控制 App 在手机本机托管运行，其可用性随 App 后台状态与 Shizuku 授权状态变化。

### 2.1 重连与工具目录确认

服务在 `http://127.0.0.1:18882/mcp`（转发 `18883/mcp`）同时支持 MCP `2026-07-28`、`2025-11-25` 与 `2025-06-18`，接入方无需移除或改写 `MCP-Protocol-Version` 请求头。支持现代协议的客户端经 `server/discover` 协商 `2026-07-28` 并使用无会话通道；`2025-11-25` 与 `2025-06-18` 客户端经 `initialize` 原样协商对应版本并沿用响应返回的 `Mcp-Session-Id`，后续请求在 `DELETE` 前持续携带同一会话 ID 与版本头。`2025-03-26` 及更早版本不受支持。

覆盖安装或轮换接入密钥后，请重新连接 MCP 宿主并刷新工具目录：

1. 完全退出并重启 MCP 客户端或宿主进程；
2. 新版客户端触发 `server/discover` 与 `tools/list`；旧版客户端重新执行 `initialize`（接受服务端返回的两个旧协议之一）并继续使用该会话的 `Mcp-Session-Id` 发起 `tools/list`；
3. 确认存在固定 **14 个工具**：`start`、`status`、`observe`、`snap`、`wait_for`、`act`、`inspect`、`keepalive`、`end`、`app`、`notify`、`shell`、`diagnose`、`watch`（其中 `status`、`inspect`、`diagnose`、`snap`、`watch` 发布 `annotations.readOnlyHint=true`）。

MCP 服务在 `server/discover` 与兼容 `initialize` 响应中发布同一份英文 Server Instructions。将其与 `tools/list` 返回的 14 个工具描述和输入 Schema 一起提供给 Agent，即可获得会话、等待、按需取图、用户协作、窗口保护与恢复指引。工具目录指纹覆盖工具数量、顺序、名称、描述与输入 Schema。核对 Server Instructions 中的 `updates`、`children`、`refs`、`rest` 差分读法与整屏 JPEG 缩放回投 `O.screen`、勿重复旋转原则；Instructions 不含 `snap` JSON 示例，局部 `crop` 精确换算公式由 `result v4` 尾段 `note crop_map` 按需交付。指纹不覆盖 Server Instructions 和只读注解。即使共同契约号相同，覆盖安装后也须刷新发现内容。

- 宿主应保留嵌套 Schema。`inspect`、`wait_for` 与 `act.wait_for` 共用 `target` 和 `state`，保留 `if`/`then` 等组合规则。仅在有文字时使用 `target.match`，仅在有目标时使用 `state` 和 `wait_for.until`。`act` 在根对象用 `kind` 指定一个动作，按动作填写同级参数，服务端拒绝跨动作字段。`tap`/`long_press`/`text`/`scroll` 的 `target` 为单层封闭对象 `{ref?, x?, y?}`（`minProperties:1`、`additionalProperties:false`），Schema 层不内嵌 `anyOf`；混传 `ref` 与坐标或未给全 `{x,y}` 由服务端严格解码拒绝。`scroll` 的 `target` 指向被滚动的容器或其内部元素/坐标（拒绝旧键 `container`）。`double_tap`/`pinch` 的 `target` 与 `swipe` 的 `from`/`to` 为纯坐标 `{x,y}`。`image`、`watch` 与 `wait_for` 都与 `kind` 同级。嵌套 `wait_for` 允许省略 `timeout_s`，独立工具必须填写。`app` 保留九个扁平根属性与扁平 `target`，仅 `properties.query` 使用属性级 `anyOf`（标量字符串或字符串数组），按工具描述选择对应签名。细节见 [MCP 工具契约](mcp.md)。
- `snap.properties.region.anyOf` 的两支分别为分带字符串和四整数矩形。检查宿主投影后两支是否可见，并保留字段说明中的长度、半开边界及引用限制。部分宿主转换工具参数时会忽略 `minProperties`、`not`、`if`/`then`、`minItems`、`maxItems` 或 `uniqueItems` 等约束（全目录统一采用单标量 `type` 与 `enum`，不使用数组型 `type` 或 `const`）；`ToolParams` 类投影也会剥离上述选择器与 `target` 的 `minProperties` 及分支 `not`/`if`/`then`，字段旁 `description` 保留 `{ref}`/`{x,y}` 写法、`never mix`、`bubble` 与 `assume_action` 仅限 ref 等提示。如宿主只展示类型，请同时提供每个工具的完整描述，检查模型实际收到的动作分支和参数。服务端仍严格校验请求。
- 支持 Agent Skill 的宿主可将 [英文 Skill](../skills/mobile-use/SKILL.md) 安装为 `mobile-use`：单文件手册（UTF-8 LF 不超过 `6,000` 字节）包含首屏 8 类高频故障恢复表、5 组高危跨工具反例与合法 JSON 示例。未加载 Skill 时，三层 MCP 发现内容也提供调用与恢复规则。刷新工具目录时需单独更新本地 Skill 副本。加载策略由宿主决定。对照方法见 [E2E 基准评测](benchmark.md)。

切换共同契约时清除旧协议基线，重新取得 full。文本和结构化结果都按 `base` 的完整 O 独立重建当前树。保留仍可能被引用的同契约原始 full，缺失时用有效引用请求 `observe(full=true)`。

<details>
<summary>展开查看：act（scroll / text / 坐标手势）与基线池的 MCP 关键行为边界</summary>

- **`act` schema 要点**：
  - `scroll` 分支包含 `target`/`direction`/`amount`（闭合四档 `step`/`half`/`page`/`full`，省略为 `page`，不接受 `duration_ms`，注入时长由服务端按档位固定）；`swipe` 分支包含可选 `duration_ms`。
  - `text` 分支使用单一可选字符串字段 `submit`（省略为只写；允许 `"enter_key"` 或 `^n[1-9][0-9]*$` 且 ≤64 字符，无默认值；已废除的 `auto_submit`、`submit_ref` 与 `press_enter` 均按未知字段返回 `422 invalid_request`）。
  - `double_tap` 只接受 `target:{x,y}`；`pinch` 接受 `target:{x,y}`、`direction`（`expand`/`contract`）与可选 `amount`（`small`/`normal`，默认 `normal`）。坐标按 `O.screen` 像素解释。共享的 `target` 属性允许引用，服务端在认领前拒绝这两种动作上的引用和跨动作参数。
优先使用 ref 的[四级梯队](interface.md#同窗重叠四级梯队)。L2 完全包围层静默让位，L3 局部重叠放行时带 warnings。warnings 提示规划降级或运行期 text 取证事实，outcome 是执行事实，两者都不保证业务成功；应核对后观察。warning.refs 属于请求原 O，不属于响应新 O。必要时可结合截图使用坐标逃生入口，同窗竞争不会单独硬拒，但显示、前台与跨窗检查仍生效。

- **`scroll` 容器解析、起点规划与内层自动委托**：
  - 选定容器后，全部入口（直接 `ref`、子项提升、轴向回退、唯一内层委托与坐标）共用同一二维 `ACTION_DOWN` 起点规划器：按容器完整裁剪视口计算目标行程，仅在起点检查遮挡，`MOVE`/`UP` 允许经过同窗或异窗障碍且终点只需留在屏内；L1 与 L2（完全包围层 E、正交子滚动容器及未知轴嵌套扁平条带）共同最大化实际行程（等长优先 L1），良性区无解时才进入 L3 并附 `overlapped_trajectory`。
  - 自动内层委托仅用于 `scroll` 的 `target.ref` 路径，坐标 `target={x,y}` 不触发。
  - `target.ref` 为有效 `role=scroll` 但轴向不兼容时，先沿公开父链回退兼容外层滚动祖先，全部试败后才允许唯一轴向兼容的严格内层子滚动容器接管（不要求双向 ≥85% 同视口或面积占比门槛）；均无解时返回兼容祖先的首个规划错误或 `422 unsupported_node_action`（`reason=axis_mismatch`）。同轴原目标在 L3 合法时不提前委托，无可用起点且未被整体硬覆盖时的内层兜底仍不接受同视口子容器。显式目标或进入规划的兼容祖先被外部硬层整体覆盖时截断该分支回退。
  - 非滚动包装壳仅在“没有滚动祖先，或至少一个有几何的有效滚动祖先仅因轴向失配被跳过且无兼容祖先进入规划”且无首层 `ancestor_invalid` 时，下探覆盖主体（≥50%）的唯一内层滚动容器；缺 `swipe` 的未禁用 `role=scroll` 节点（含非滚动目标的最近滚动祖先）向兼容祖先提升（`ancestor_invalid` 首层停步只适用于该提升路径）。各类内层委托（同轴兜底、轴失配委托与包装壳下探）在筛选阶段经遮罩/浮层过滤，并在最终选点、重验与判稳中按帧重建准入遮罩；无兼容祖先进入规划时按原入口返回 `not_scrollable` / `target_missing_action` / `ancestor_missing_action` 等 `422`。
- **多基线池**：保存 1 条当前基线（跨度 1–12）与至多 4 条备用 full（跨度 1–10），要求同会话、同目标显示及代次，且采集龄 `< 180s`。仅考虑 `tree v8` 正文严格小于对应 full 的 80% 的差分，选取 UTF-8 字节最少的一份。备用 full 选回后从下一次发布起成为当前基线。不能按修订数提前淘汰仍可能被引用的 full。
- 完整判据与树编码见 [接口契约](interface.md) 与 [MCP 入口](mcp.md)。

</details>

### 2.2 结果模式（`text` / `both` / `structured`）

MCP 适配器提供三种结果表示模式，三者基于同一结果和图片，文本投影按规则省略部分字段，模式不用于脱敏或截断、不改变入参 Schema、也不发布 `outputSchema`：

| 模式 | `content` | `structuredContent` | 适用场景 |
| --- | --- | --- | --- |
| **`text`（默认）** | 紧凑 `result v4` 文本与图片 | 不发送 | 只读取文本通道的宿主（正式 APK 默认） |
| **`both`** | 紧凑 `result v4` 文本与图片 | 完整 `Result` JSON | 显式选择；同时需要两种形式（上下文占用更大） |
| **`structured`** | 图片；`isError=true` 时附最小 `diagnostic v1` 文本 | 完整 `Result` JSON | 会把结构化 JSON 交给模型或程序的宿主 |

- **`error.message` 与 `note` 读法**：低频错误（借入/播放拒绝、只读排队满或超时、聚焦未确认、半成提交、截图/重验失效、遮挡阻塞、补看超限或淘汰）的处置指引由引擎写入既有 `error.message`，三种模式均可读到（`text`/`both` 在 `error` 行，`structured` 在 `structuredContent.error.message` 及 `diagnostic v1`，`both` 两者兼有）。9 类低频非错信号（局部 `crop` 换算公式、分镜坐标禁忌、文字读回/焦点警告、触摸警告归属、`phase=queued`、`wait` 超时两分支）由 `result v4` 尾段 `note <kind> "<英文单行提示>"` 按需给出（0–3 条，紧邻 `end result` 之前），仅在 `text`/`both` 的文本块中出现。`note` 不写入 `structuredContent`，也不改变 HTTP `/api/*` JSON；同一响应的 `text` 与 `structured` 底层事实完全等价。

#### 如何切换模式

- **进程默认优先级**：命令行 `-result-mode` > 环境变量 `MOBILE_USE_MCP_RESULT_MODE` > `text`（仅接受精确小写 `both`/`text`/`structured`，非法值退出码 `2`）。
- **单请求覆盖**：通过 HTTP 请求头 `X-Mobile-Use-Result-Mode: both|text|structured` 覆盖（必须恰好一个精确值；空值、多值、逗号、前后空白或大小写变体在执行前返回 `400`；该头仅作用于适配器，不透传给设备服务）。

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

#### 核心文本格式速读（`result v4` 与 `obs` 行）

- **外层信封**：以 `result v4 <ok|err> [op=<P>] [state=…] [outcome=…] [phase=…]` 开头、以 `end result` 结尾。常规成功省略 `outcome=executed`；若缺少 `end result`（或 `structured` 错误缺少 `end diagnostic`），说明输出被宿主截断，应改用 `structured` 或通过 `inspect` 的 `ref`/`target` 收窄。
- **单行观察摘要 `obs`**：首个不含 `=` 的字段即为完整观察编号 `O`（如 `O4821_72`），屏幕编号可从 `screen=<W>x<H>@<display_id>` 读取：
  ```text
  obs [<O>] [status=…] [fg=…] [at=HH:MM:SS] [tree_change=…] [visual_change=…] [screen=<W>x<H>[@<display_id>]] [rot=…] [missing=…]
  ```
- **解读变化**。例如 `obs O7 tree_change=unchanged visual_change=major` 表示树内容相同、两次画面差异较大。视频播放也可能产生这一组合。`tree_change=matched_base` 表示动作前后的内容或语境发生变化，当前 compact 恰好回到指定的历史 full。
  - `visual_change` 省略时没有比较结论，`unknown` 表示样本不可靠。`unchanged` 也可能漏掉细小文字或折线。不要单凭任一变化信号重复输入。
  - 缺少决定所需的画面细节时用 `snap`。预期内容尚未出现时用 `wait_for` 等待明确条件。树稀疏或稳定都不足以证明页面就绪。
- **等待行 `wait`** 在独立等待和动作后等待中含义相同。例如 `wait trigger=unique observation=O4821_73 condition=met matches=[n12] total=1 elapsed_ms=675` 表示终页中只有一个符合目标描述的对象，编号 `n12` 属于 `O4821_73`。动作执行情况另看 `outcome`。
- **恢复引导行 `recovery`**：写作 `recovery <action> [<tool>(<arguments JSON>)] ["<message>"]`（`action` 为 `retry`/`revise`/`check`/`user`/`stop`；仅 `check` 可带封闭的 `status`/`observe`/`snap`/`app` 调用，`arguments` 按 `kind`、`reference`、`scope`、`wait_ms` 固定键序输出紧凑单行 JSON，`message` 为 JSON 双引号字符串；`structured` 中为 `{action[, call][, message]}`）。独立探针按原始 JSON 严格校验 `recovery`、`checkStatusSchema` 校验 `status` 的可选 `reference` 与 `wait_ms`（`0–5000`），并在 `both` 模式下比对文本与结构化 `recovery` 的精确相等性。

<details>
<summary>展开查看：text 模式省略清单、compact 树语法（tree v8 / inspect v5）与基线重建细则</summary>

1. **text 投影省略项**：省略整个 `observation.quality`、`observation.origin`、`observation.revision`、`observation.actionable_until`、`session.agent`、`inspection.origin`、默认 JPEG `media_type`、紧凑行内时间戳的日期与纳秒部分（`inspection` 头部与 `timeline` 保留完整 RFC 3339）；`effect` 存在时显式输出 `effect=observed`、`effect=not_observed` 或 `effect=unknown`。需要全部无损审计字段时请用 `structured` 或 `both`（`structured` 成功无图时 `content=[]`）。
2. **`O`/`P` 编号与输入期限**：形如 `O4821_72` 与 `P7391_12`（`O`/`P` + 4 位 `1000`–`9999` 实例标签 + `_` + 单调序号）。`O` 输入期限默认约 15 分钟并受发布时续租后的会话租期截断，精确时间见 `structured`。
3. **`outcome=partial` 恢复**：首次交付有效新 `ready O`（或重放确认活动原会话已有同代/更新有效 `O`）时返回 `action="check"` 与提示消息；无有效新 `O` 且会话活动、无实时阻塞时，返回 `action="check"`、`call=observe({"reference":"<P>"})` 与提示消息。
4. **`tree v8` 与 compact 投影**
   - 读 `tree v8 full` 或 `tree v8 delta base=O4821_72`，两种头都没有计数。头后留一个空行，每层缩进一个空格。检查 `end tree` 和 `end result`。`both` 模式还可对照结构化结果核对中间是否缺行。
   - `updates` 的每一行都给出节点完整自身属性，孩子另行处理。已有父的 `children n10` 给出最终顺序，`children n10 []` 清空，未列父沿用原列表。普通行定义新节点，`refs n12` 接入旧节点，也可接在新父下。
   - `rest` 按原序插入该父剩余的原直接孩子，跳过同层所有 `refs` 点名的孩子，包括写在它后面的。`rest - n12 n13` 还要排除 `n12 n13`。没有 `rest` 就只保留所列孩子。读完所有块再决定哪些节点消失。
   - 在[歌单示例](mcp.md#33-树块)中，`n12` 换到 `n20` 下，`n13` 消失。另一份同样指向 `O4821_72` 的空差分把两项都恢复到原位。差分只描述它与指定 full 之间的关系。输入仍使用最新 ready O。
   - 普通行中 `button` 默认 `tap`、`input` 默认 `text`、`scroll` 默认 `swipe`，对应的否定词取消默认动作。恢复动作后再读 `tap_confidence`。有点击且未写等级即 `native`，无点击就没有等级。`declared` 表示应用声明，`inferred` 表示布局推断。各行都使用完整节点默认值。点击后检查业务状态再决定是否重试。
   - 仅 `root` 和 `scroll` 写已知矩形 `l,t,r,b`。`@` 复用同一定义内最近一个有矩形的严格祖先。位置未知用 `-`。封面卡片和角按钮可以各自点击，父标题不能说明无字子按钮的功能。自身或被动分支有合格的标签或提示时，非空资源短名可能省略。需要完整公开层级、资源名和位置时，用同一 O 调用 `inspect`。短名含 `obfuscated`（ASCII 忽略大小写，如 `0_resource_name_obfuscated`）的资源占位名在详情中也省略。
5. **`inspect v5` 补看语法。** 每级缩进两格，明确给出角色、动作、方括号矩形 `[l,t,r,b]` 或未知 `-` 和完整标签。`nodes`、`entries` 只计详细节点与定义行。`ref/target` 按独立块展开，首行 `match n2 hit n9` 表示对象 `n2` 命中，文字来自 `n9`。内嵌命中在相应节点行末标出，`matches` 计入这些标记。见[补看正文和结构化示例](mcp.md#详细补看块-inspect-v5)。
6. 完整投影细节与取消保留键见 **[MCP 入口 §3](mcp.md#3-结果投影)**。

</details>

---

## 3. 裸 HTTP REST API

以下 PowerShell 示例使用 Windows 转发端口 `18881`；手机本机调用请改为 `18880`。所有工具均为 `POST /api/<tool>`，必须携带：

```text
Authorization: Bearer <接入密钥>
X-Mobile-Use-Contract: 81
Content-Type: application/json; charset=utf-8
```

```powershell
$accessToken = Read-Host "接入密钥" -MaskInput
$headers = @{
    Authorization           = "Bearer $accessToken"
    'X-Mobile-Use-Contract' = '81'
}
Invoke-RestMethod http://127.0.0.1:18881/api/status -Method Post `
  -Headers $headers -ContentType 'application/json' -Body '{}'
```

**调用黄金法则**：
- 只有 `status` 返回 `can_start=true` 才可发起 `start`（`/health` 正常、端口监听或进程存活均不代表可准入）。
- 工作工具建议通过请求头 `X-Mobile-Use-Operation: P...` 预分配操作编号；响应丢失时用 `status(P)` 查询原事实（无 `P` 的 `start` 可用 `status()` 找回自身活动启动 `P`）。
- 客户端不自动重试、不跟随重定向。服务端对需工作位的 find、list、snap、watch 提供六项、每项 45 秒的 FIFO；同一 `P` 重复到达只返回原操作视图；遇到 `409 device_busy` 应串行化等待后再试。

### 3.1 `app` 与 `act` 常用调用及引用规则

#### `app` 严格 JSON 示例

`app` 根对象仅允许 `kind` 与八个已声明顶层成员（共九个，请求体上限 8 KiB）；未知字段、重复键、大小写变体、显式 `null` 与尾随 JSON 值一律返回 `422 invalid_request`。七个 kind 都接受全部已声明顶层成员，仅生效成员进入服务端处理（其余经类型检查后忽略）：

```json
{"kind":"find","query":"设置"}
{"kind":"find","query":["设置","Settings"]}
{"kind":"list","reference":"O4821_72"}
{"kind":"list","reference":"P7391_12","scope":"primary","app":"com.example.target"}
{"kind":"open","reference":"O4821_72","target":{"app":"com.example.target"}}
{"kind":"claim","reference":"O4821_72","target":{"task_id":42}}
{"kind":"handoff","reference":"O4821_72","target":{"task_id":42},"restore_foreground":true}
{"kind":"close","reference":"O4821_72","target":{"app":"com.example.target"}}
{"kind":"kill","reference":"O4821_72","target":{"task_id":42}}
{"kind":"kill","reference":"O4821_72","target":{"app":"com.example.target"}}
```

- 生效 `target` 中 `task_id` 与 `app` 互斥：`open` 仅用 `target.app`，`kill` 接受 `task_id` 或 `app`，`claim`/`handoff`/`close` 接受两者之一；`find`/`list` 的 `target` 不生效（仅做嵌套键与类型检查）。
- `find`/`list` 为查询（无 `outcome`；`find` 用 detached `P`，`list` 绑定 `reference` 所属会话）；其余五个 kind 成功返回 `outcome=executed` 与原会话屏 full 无图观察。虚拟会话私屏上非控制 live 任务除显式 `borrowed` 外均显示 `owned`，主屏任务显示 `shared`；`close`/`handoff`/`kill` 不要求任务先由 `open`/`claim` 登记。
- `open` 在无虚屏复用且主屏（Android user 0）存在同包任务时保护主屏前台：命中时返回 `409 open_refused_primary_foreground`，无法确认时返回 `409 foreground_unknown`，两者都不消费 `O`。主屏仅后台存在时允许尝试，结果可能是新建 `owned`、被 `singleTask` 吸回的 `borrowed`（`reused=true`）或留在主屏的 `409 application_moved`。`open`/`claim`/`handoff` 的 `state_preserved` 为可空布尔（新建 `false`、证据不足或结果未确认 `null`），`true` 仅说明复用/迁移前后同任务的任务记录组件未变（同屏复用另核所在显示 ID、`claim`/`handoff` 同核包名），不保证应用未重置任务内页面或顶层 Activity；`open`/`claim` 实际界面以随附后观察为准，`handoff` 随附的是原虚拟屏后观察（不含已交还至主屏的目标界面）。
- `kill` 按核验后的 Android 用户执行整包 `force-stop`：虚屏 D 上该包全部 live 任务须为软 `owned`（含 `borrowed` 即拒绝）；他屏仍有同包任务优先 `kill_refused_task_elsewhere`；无 live 任务时可凭 `close` 留下的 5 分钟关闭资格按包入口进入。
- 结束会话前若仍有任何未交还的 `borrowed` 任务（包括 `claim` 借入与被 `singleTask` 吸回的原主屏任务），默认 `end` 返回 `409 end_refused_borrowed`（会话保持 `active`，`details.task_ids` + `retry_parameter="allow_borrowed"`）：先用 `handoff` 归还后以新 `P` 重调默认 `end`，或显式传 `allow_borrowed=true` 并以新 `P` 调用（放行收尾允许异步清理移除仍在私屏、通过清理校验的借入任务）。
- 请求引用字段统一为 `reference`（旧 `observation_id` 已废除）。

#### `act` 常用省略与显式开关示例

以下示例对应观察树含按钮 `n2`、滚动容器 `n3`、输入框 `n5`、提交按钮 `n7`（每条独立）：

```json
{"reference":"O4821_72","kind":"tap","target":{"ref":"n2"}}
{"reference":"O4821_72","kind":"text","target":{"ref":"n5"},"text":"草稿"}
{"reference":"O4821_72","kind":"tap","target":{"x":100,"y":200}}
{"reference":"O4821_72","kind":"scroll","target":{"ref":"n3"},"direction":"down"}
{"reference":"O4821_72","kind":"tap","target":{"ref":"n2"},"bubble":false}
{"reference":"O4821_72","kind":"text","target":{"ref":"n5"},"text":"查询","submit":"enter_key"}
{"reference":"O4821_72","kind":"text","target":{"ref":"n5"},"text":"周杰伦","submit":"n7"}
{"reference":"O4821_72","kind":"double_tap","target":{"x":540,"y":1200}}
{"reference":"O4821_72","kind":"pinch","target":{"x":540,"y":1200},"direction":"expand","amount":"small"}
```

- **坐标手势**：`double_tap` 只在 `target:{x,y}` 完成两次接触；`pinch` 以 `target` 为两触点固定中点，`direction` 取 `expand`（张开）或 `contract`（收拢），`amount` 取 `small`/`normal`（省略 `normal`）。坐标是 `O.screen` 原始像素，不是 JPEG 像素；用图取点时按 §3.4 从 JPEG 回投到原屏。一次调用消费一个 `O` 并只派发一项手势；应用决定实际缩放比例，效果请用返回的 `O`、`snap` 或 `wait_for` 核验。
- **智能定位与重试**：遇到静态 `422` 拒绝且 `error.details.candidates` 非空时，先根据行、父节点、附近文案和前后台关系确认候选符合原意，再用其 `executable=true` 的 `ref` 和**同一个 O + 新 P** 重试。重叠按钮可能都可执行，不能按列表顺序盲选。实际接收者由设备决定，点击后应核对业务效果；`422 unsupported_node_action`（`reason=no_interactive_ancestor`）若给出 `error.details.target_center`，可用原 O + 新 P 发起坐标点击（不传 `bubble`）。坐标手势的静态 `422`（`invalid_coordinates`/`invalid_target`/`ambiguous_point`/`no_safe_trajectory`）同样保留 `O`，可换坐标或显式换档后用新 `P` 重试。
- **文字输入**。默认只写（省略 `submit`），适用于填表、草稿、清空及高后果内容先写后核，无需先 `tap`。仅对一次已授权提交显式传 `submit`：可见按钮编号 `"n..."`（无回车回退），或仅限单行回车提交框的 `"enter_key"`（多行编辑框按回车通常会插入换行，应传发送/发布按钮 ref 或先省略 `submit`）。
- **先看整体结果，再看阶段**。纯写入省略 `text_input`。控件拒写（`accepted=false`）跳过轮询并返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`），原会话有效且未超时时直接交付新 `ready O` 并附 `recovery` `check` 提示消息（无新 `O` 且会话无阻塞时附 `call=observe({"reference":"<P>"})`；可改用 `key` 或界面按钮，勿盲目重复写入）。`accepted=true` 遇读回不符/不可用一律记录 `text_readback_*` warning 并继续提交（`submit="n..."` 依赖按钮自身新鲜重验，`submit="enter_key"` 保留同前台与输入框存活/持焦/无冲突门禁）；提交前安全门禁失败返回 `partial`（`409 text_submit_not_executed`、`stage=submit`、`text_input={write:executed,submit:not_executed}`），优先使用返回的新 ready O 与 warning 核对现场，只补缺失的提交，勿重放文字。`submit="enter_key"` 后观察检测到单换行插入时保持 `executed` 并附 `text_enter_newline` warning，应核对新 `O` 后改点发送/发布按钮而非重复回车。`focus_unconfirmed`（聚焦点击已派发、未写入）同样可能直接返回新页面 `ready O` 并附 `check` 提示消息；无新 `O` 且会话活动无阻塞时按 `recovery` 中的 `observe({"reference":"<P>"})` 核验现场。
- **核对有额外前缀的搜索框**。`text_readback_mismatch` 的 `reason=suspected_decorated_prefix` 表示同一次写前提示态的原文恰好出现在请求全文前。真实正文也可能包含前缀。非空覆盖还可能只报 `length_changed`。不要按长度猜测、删除前缀或盲目重写；先在最新 `O` 或严格 `snap` 上核对可见文本与提交状态。`inspect` 和两种 `wait_for` 中的 `state.value` 都精确比较公开展示值。
- 对高后果或需要提前核对文字的场景，先省略 `submit` 写入并在 `act` 顶层请求 `image=true`。若得到 `partial` 或 `write_rejected` 且缺少图片，用新 O 的 `snap` 加输入框 `node` 和 `strict=true` 核对，缺少可用 O 则先遵循 `recovery`。确认可见全文、应用和按钮，且提交确定未发生后，才用当前按钮 ref 单独 `act(tap)` 并核对结果。文字被裁切、目标改变或提交不明时停止。消息、发布和交易等还需要独立的内容和目标证据。
- **`P` 的两种引用用法 & `diagnose`**：`observe({"reference":"P7391_4"})` 的 `reference` 指向已有原操作以强制 full，本次请求仍需新 `P`；`status(P7391_4)` 与重发同 `P` 只读已保存事实（5 种 `app` 变更可回放定格 `AppView`，查询类重放仅带 `app.kind`）。`diagnose({})` 默认聚焦本 Agent 未结束会话窗口与 `error_counts`，无活动会话时优先选取仍可定位的本人最近结束会话（`last_session`），无可用会话对象时才汇总本人的保留记录（`own_records`）。历史收尾提示单列在 `historical_issues`，仅主组溢出或字节预算裁剪触发无参截断。传 `reference` 查特定记录时省略汇总计数和历史组。

八种 `act` 认领后返回 `uncertain` 时均尝试交付新的可操作 O。首响已交付有效新 O（或重放确认活动原会话已有同代/更新有效 O）时，`recovery` 返回 `check` 提示消息；无新 O 且会话活动、无实时阻塞时，返回 `check` 与 `observe({"reference":"<P>"})` 调用。重复 P 或终态查询不重采。`action_completion_unknown` 提示原输入可能迟到生效，即使 `quality.state=stable` 也不能据此重复操作。判稳预算耗尽仍可交付合法帧，详见[动作契约](interface.md#6-post-apiact)。

<details>
<summary>展开查看：tap / scroll / text / 坐标手势静态目标解析、候选过滤与重验详情</summary>

1. **ref `tap` / `long_press`（默认 `bubble=true`）**：
   - 直接目标按[四级梯队](interface.md#同窗重叠四级梯队)规划，各级归属检查复用同级豁免集合。L1/L2 内使用子树候选、2D 残余安全区与被动多命中定位；允许的同视口子容器委托仍保留独立身份检查，直接目标 L3 按局部重叠评分选点。
   - 优先使用已有动作和正常冒泡。仅当截图或上下文独立表明目标自身响应此手势时才用 `{"reference":"O1","kind":"tap","target":{"ref":"n42"},"assume_action":true}`。目标缺动作时直接规划，保留安全检查和正常直接路径委托。拒绝本身或文案匹配不足以开启。看到 `action_assumed` 后核验响应对象和业务效果，不盲目重试。
   - 未开启假定时，目标自身无 `tap`/`long_press`/`text` 且 `bubble=true` 时，先在视觉区尝试最近交互祖先提升（遇竞争控件止漂），不可行再吸附唯一局部共位控件 `bubble_colocated`（优先内层共位）；目标可交互但缺本次动作且 `bubble=true` 时只向下委托唯一同视口子容器、绝不向祖先冒泡。坐标目标不传 `bubble` 或 `assume_action`。
2. **`scroll` 容器解析、二维起点规划与遮罩过滤**：
   - `target.ref` 支持同视口滚动栈直传；原容器 L3 可行时不提前委托，轴向不兼容时先沿父链回退兼容外层滚动祖先，均败后尝试唯一轴向兼容内层滚动容器（同视口/非同视口均可，无面积门槛），均无解则返回首个兼容祖先规划错误或 `422 unsupported_node_action`（`reason=axis_mismatch`）；同轴原目标无可用起点时的内层兜底仍不接受同视口子容器。被外部硬层整体覆盖的目标或兼容祖先截断本分支回退。
   - 非滚动包装壳仅在“无滚动祖先，或至少一个有几何的有效滚动祖先仅因轴失配被跳过且无兼容祖先进入规划”且无首层 `ancestor_invalid` 时，下探覆盖主体（≥50%）的唯一内层滚动容器；缺 `swipe` 的未禁用 `role=scroll` 节点（含非滚动目标的最近滚动祖先）向兼容祖先提升（`ancestor_invalid` 首层停步仅适用于该祖先提升路径，不适用于有效滚动目标的轴失配回退）。
   - 坐标 `target={x,y}` 先执行已知窗口过滤（同层最高窗竞争报 `422 ambiguous_point`，局部高层窗挡住选择点报 `422 no_safe_trajectory(trajectory_blocked, scope=point)`，清单损坏/溢出或命中无法关联报 `503 hierarchy_unavailable`），再归约最内层拥有者；直接兼容为空时每条分支仅尝试首个可执行的非共享兼容祖先。唯一前景兼容者（或无已证前景且仅单个直接兼容候选成功）静默选用，其余多分支按面积、中心距离与遍历序择优，并在多可行候选、走入非共享祖先回退或已证前景非胜出者时附 `ambiguous_point`（不触发内层委托）；多候选全败使用 `scope=point` 且省略 `scope_ref`。选定后与 `ref` 共用二维起点规划、容器身份与同级轨迹重验。
   - `scroll` 静态 `candidates` 与各类内层委托（同轴兜底、轴失配委托与包装壳下探）在筛选阶段结合 `want != nil` 快路径、有效区 50% 独立遮挡门槛及同预算遮罩前后反事实比较剔除被挡容器；全部被剔除时省略 `candidates`，绝不回退被遮挡背景页。实际内层委托另按帧重建独立背景遮罩与非交互实体面板准入遮罩。
3. **`text(ref)` 定向绑定、聚焦与读回**：
   - 直接合法输入框要求 `role=input`、含 `text`、未禁用、正面积几何且 `protected=false`（不要求 `tap`；`protected` 仅用于此类直接输入，`role=input` 缺 `text` 仍报 `target_not_editable`）。
   - 非输入目标按三步硬停顺序定向绑定：包装壳（`<50%` 屏且恰 1 个后代 `RoleInput`）→ 占位子（非交互目标取最近交互祖先，存在交互祖先但不可聚焦即硬停）→ 外部共位吸附（非交互、`<50%` 屏且无交互祖先，统计全树满足共位与反底板守卫的唯一 `RoleInput`）；三步均不绕过受保护或禁用框。未命中报 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`，有合法输入框候选时附 `candidates`；`target_protected` 不附）。
   - 同窗同任务内，重复资源名可由唯一 Android 原生来源区分。已聚焦且绑定成功的 ref 免点击，否则最多安全点击一次并只读复查至多 3 次。来源失效或冲突时重新观察，不自动改用坐标。
   - 控件拒写（`accepted=false`）跳过读回轮询，返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`）并在活动会话下经 `ActTextWrite` 档判稳交付新 `ready O`。写入获接受且即时读回吻合时立即确认；清空还可在获接受且控件上报 `hintMatchesText=true` 时确认。写后刷新不要求保持焦点/启用/可见，提示态或 `getText()==null` 时读回值归为空串。`accepted=true` 遇读回不符/不可用按封闭原因记录 `text_readback_mismatch`/`text_readback_unavailable` warning 后继续进入提交阶段（无 `stage=verify` 拒提交出口）。写前写后均不再使用反射事件监听或主动挪光标探测，确认仅针对取证时刻，应用仍可能改写。写入阶段同屏其他聚焦编辑框不再阻断，附 `text_focus_conflict` warning；`submit="enter_key"` 在派发前复核同前台、输入框存活持焦与焦点冲突，`submit="n..."` 按钮提交不受输入焦点冲突影响。
   - `submit="n..."` 认领前按不含直接 ref 被动扩展的 `tap` 规划器校验（写前灰置亦接受），写后仅重验按钮启用、遮挡与落点（不再二次读回输入框），失败不补发 ENTER。`submit="enter_key"` 去掉内容全等校验，来源路径要求存活且持焦，遗留无来源路径在零候选时保留一次写后重绑；后观察检测到单换行插入时保持 `executed` 并附 `text_enter_newline` warning。详见 [接口契约 §6](interface.md#6-post-apiact)。
4. **阶段错误与 `auto_recovery`**：
   - `text` 派发失败读取 `error.details.stage`/`reason`/`dispatch`（不要解析 `message`）；`tap`/`long_press`/`text`/`scroll`/`swipe`/`double_tap`/`pinch` 的认领后重验 `409 target_changed` 统一使用 `{reason[, blocking_refs][, candidates]}`（不含 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`；`blocking_refs`/`candidates` 仅在 `tap`/`long_press`/`text`/`scroll` 首次成功交付新 `O` 时附带）。
   - 裸 `swipe` 按原起终点派发。起点最高可触窗口同层竞争时，静态 `422 ambiguous_point` 保留 O，可改选起点。重验时换窗或出现最高层竞争返回 `409 target_changed`（`reason=point_changed`），原窗口清单已知而新帧未知返回 `503 hierarchy_unavailable`，均消费 O。同窗切页或自绘浮层可能改变手势接收对象，需要绑定滚动容器时使用 `scroll(target.ref)`。
   - 静态解析与委托不写 `Result.auto_recovery`；零派发重验自动恢复并进入派发时，仅 `tap`/`long_press`/`text`/`scroll` 携带 `Result.auto_recovery`（raw `swipe` 与坐标手势不携带；纯坐标省略 `original_ref`/`recovered_ref`）；`strategy` 封闭为 `transient_retry`/`text_rebind`/`container_rebind`/`scroll_rebind`，`attempts` 为 `1` 或 `2`，`1` 表示第 1 帧已直接重锚。`text` 主重验在双侧可编辑时容忍输入值与 `Clickable`/`LongClickable` 翻转；普通 `tap`/`long_press` 的 Tier 1–5 主重验对自身文案仍严格，主重验失配后的零派发 `container_rebind` 按 N3 数字骨架与 M3 规则可跟随数字计数跳变（如 `"Refresh (2)"`→`"Refresh (3)"`），业务词翻转（如 `"确认"`→`"取消"`）仍拒绝。写入或提交仍 `uncertain` 且无新 O、会话活动且无实时阻塞时，按 `recovery` 返回的 `check observe({"reference":"<P>"})` 用新 P 核验现场，不要循环 `status(P)`。
5. **坐标手势（`double_tap`/`pinch`）**：
   - 静态规划只读原 `O`：屏外坐标 `422 invalid_coordinates`；显示读数缺失 `503 display_unavailable`，读数冲突或与 `O.screen` 不符 `409 stale_screen`；窗口证据不可用 `503 hierarchy_unavailable`；唯一最高窗口不是前台应用的矩形窗口 `422 invalid_target`（`reason=no_geometry`），同层竞争 `422 ambiguous_point`（`reason=competing_targets`）；同窗中心竞争改为放行并附 ambiguous_point warning。
   - `pinch` 在屏与窗口可触区内依次避让、完全包围让位、局部重叠评分，评分平局时水平轴优先，同一档位不降级；两轴都放不下固定行程 `422 no_safe_trajectory`（`reason=insufficient_travel`），至少一轴放得下但均受异窗阻挡为 `reason=trajectory_blocked`。静态拒绝保留 `O`；认领后重验失败消费 `O`，显示/前台/窗口失败给 `503`/`409` 或 `409 target_changed`（`reason=point_changed`），`pinch` 轨迹失败给 `409 target_changed`（`reason=trajectory_blocked`），瞬态失败至多经 `150ms` 等待复检一帧且不重锚、不改轴、不降档。

</details>

### 3.2 `wait_for` 条件等待

已知动作后要等什么，可在 `act` 中指定 `wait_for`。页面已经在变化时，直接调用独立 `wait_for`。两种等待都在新采样的精简树上检查目标，也都能和 `inspect` 共用 `target` 和 `state`。示例编号请换成实际返回的编号。

#### 先用同一份描述定位

重复文字和循环数字可显示为[装饰摘要](interface.md#装饰摘要)。例如对 `["GJ#MR7FJ","×52"]` 精确查询 `GJ#MR7FJ` 时，这一段只贡献一个命中。`unique` 表示精简对象唯一，不证明屏幕上只有一处原文。需要操作时请另选带相应动作的控件。

如果已有清楚的编号，可直接在当前 ready O 上操作。要核对完整标签、位置或卡片与子按钮的关系，可在原 O 上调用 `POST /api/inspect`。以下各行是独立请求。

```json
{"reference":"O4821_72","ref":"n2"}
{"reference":"O4821_72","target":{"text":"城市漫步","match":"exact","role":"button","action":"tap"}}
{"reference":"O4821_72","target":{"role":"switch"},"state":{"checked":false}}
{"reference":"O4821_72"}
```

- `ref` 可指向同一份完整公开树中的任意节点，包括只在详细视图出现的节点。它与 `target` 互斥。两个都省略时返回整棵详细树。补看不采集、不占工作位，不产生新的 O 或 P，也不恢复输入权。
- `target` 至少给出 `text/role/action` 之一，所有字段约束同一个精简对象。`action` 检查自身能力。文字在各段展示标签、值和提示中独立匹配，包含提升到该对象的文字，不搜索资源名、隐藏内容或截断尾部。比如 `n2 button "28" "推荐" "城市漫步"` 用 `exact` 查“城市漫步”即可命中 `n2`。只查“城市”可省略 `match`，默认 `contains`。还可用 `regex`，详见[匹配规则](mcp.md#精简对象查询共用的目标和状态)。
- `state` 放在 `target` 同级，可用 `checked/selected/enabled/focused` 布尔或 `value` 精确字符串。保留 `false` 和空串。任一状态明确不符就排除，剩余对象中证据不足的列入 `unknown`。
- 定向补看的 `inspection.blocks` 最多包含 5 个独立块。每块的 `root` 保持完整公开结构，`marks` 说明对象与文字来源，`context` 可提供父级和两侧被动文字摘要。`matches` 计数包含内嵌标记，`total` 为全量命中数。遇到 `truncated=true` 时可进一步按编号查看，包括 `unknown` 内的编号。空结果为成功的 `blocks=[]`。

#### 点击搜索并等待输入框

假设当前 ready O 中的 `n6` 是搜索入口，预期页面有且只有一个自身显示“搜索”的可输入框。向 `POST /api/act` 发送以下请求，末尾的 `image=true` 可选。

```json
{
  "reference": "O4821_72",
  "kind": "tap", "target": {"ref": "n6"},
  "wait_for": {
    "target": {"text": "搜索", "role": "input", "action": "text"},
    "until": "unique"
  },
  "image": true
}
```

- `target` 指向要点击的对象，`wait_for.target` 描述要等的页面条件。完整动作确认后才等待。目标默认首次满足即返回，匹配项可能在点击前就存在。查询不追踪原节点。
- 八种动作都可用 `wait_for`，其中只接受 `target`、`state`、`until`、`timeout_s`、`stable` 和 `full`。省略 `timeout_s` 取 5 秒。`{"stable":true}` 只等稳定，`{}` 等 5 秒后采集一次。普通动作省略整个 `wait_for`。`full=true` 强制返回完整树，否则沿用动作的基线选择。单图在 `observation.image` 中。需要看转场过程时改用 `watch`，不能同时指定 `wait_for`。
- 看 `outcome` 确认执行事实，再读 `wait` 和 `observation`。若超时后新 O 仍显示加载，可用该 O 独立等待，勿仅因超时再次点击。若后观察失败，首次 HTTP 503 仍保留 `executed`，按 `recovery` 使用 `observe(P)`。若返回 `executed / work_deadline`，用 `observe(P)` 恢复，勿将其当作 `wait.trigger=timeout`。MCP 非取消结果中 `executed` 仍对应 `isError=false`。若没有收到 HTTP 响应，用原 P 查询 `status(P)`。
- 设生效的 `timeout_s` 为 N 秒。动作和最终采集另计，服务端写期限为 N + 110 秒，实际发送限 15 秒。Go 客户端与手机 MCP 默认给这次调用 N + 150 秒，宿主总时限须另留传输余量。

#### 独立等待与终帧核对

下列 `POST /api/wait_for` 请求各自独立，必须提供 `reference` 和 `timeout_s`。依次示范等待加载提示消失、完成信号和页面稳定、页码出现、唯一同名开关关闭、单独稳定，最后一项定时采集一次并附图。

```json
{"reference":"O4821_72","target":{"text":"加载中"},"until":"absent","timeout_s":15}
{"reference":"O4821_72","target":{"text":"完成"},"stable":true,"timeout_s":20}
{"reference":"O4821_72","target":{"text":"第\\d+页","match":"regex"},"timeout_s":15}
{"reference":"O4821_72","target":{"text":"同步","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5}
{"reference":"P7391_12","stable":true,"timeout_s":5}
{"reference":"O4821_72","timeout_s":5,"image":true}
```

下面用 PowerShell 在等待发布的新 O 上补看同一个目标。`inspect` 不带 `until` 或时限。

```powershell
$target = @{ text = '同步'; role = 'switch' }
$state = @{ checked = $false }
$body = @{ reference = 'O4821_72'; target = $target; state = $state; until = 'unique'; timeout_s = 5 }
$wait = Invoke-RestMethod http://127.0.0.1:18881/api/wait_for -Method Post `
  -Headers $headers -ContentType 'application/json; charset=utf-8' `
  -Body ($body | ConvertTo-Json -Depth 4)
$wait.wait.trigger
$wait.wait.condition
$wait.wait.matches
$wait.wait.unknown
$newOid = $wait.observation.id
if ($newOid -and $wait.wait.observation_id -eq $newOid) {
    $lookup = @{ reference = $newOid; target = $target; state = $state }
    $detail = Invoke-RestMethod http://127.0.0.1:18881/api/inspect -Method Post `
      -Headers $headers -ContentType 'application/json; charset=utf-8' `
      -Body ($lookup | ConvertTo-Json -Depth 4)
    $detail.inspection.blocks
}
```

以下规则适用于两种等待。

- `until` 只能与 `target` 同传。`exists`（默认）要求至少一个明确命中。`absent` 要求精简树可读、无命中且无未知。`unique` 先要求筛状态之前只有一个目标，再核对状态。两个同名开关里只有一个关闭时，等待关闭的 `exists` 成立，`unique` 不成立。等待开启状态消失也可能因开关本身消失而成立。只有空根或包装的树不能证明缺席。
- 一次等待检查一份目标描述。若必须同时满足“加载消失”和“已核验出现”，先等其中一项，再在同一个终帧核对两项。没有跨帧追踪节点编号的保证。
- `stable=true` 要求连续 3 帧内容摘要相同，至少跨越 1.2 秒。摘要忽略坐标、编号与无动作叶子文本。目标只需在通过稳定门的当帧成立。无目标且无需稳定时，等满指定时间后只采一次，`trigger=elapsed`。
- `wait.trigger` 说明等待为何结束。`wait.condition` 只表示终帧的 `met/unmet/unknown`，独立于稳定门。即使 `trigger=timeout`，也可能拿到新 O 和 `condition=met`。无目标或没有发布 O 时省略条件和列表。`elapsed_ms` 从等待开始计到发布或验证失败，排除之前的动作耗时。
- 当目标终帧可读时，`wait.matches` 和可选 `wait.unknown` 各列前 20 个编号，超过时附 `truncated=true`。命中数看 `total`，有状态时看目标数 `target_total`，有未知时看 `unknown_total`。编号始终属于 `wait.observation_id`，即使树是空差分。根据 `base` 还原精简快照再读目标。独立等待引用 P 或任一等待使用 `full=true` 时强制交付 full。`status(P)` 重放原等待摘要时不带树，也不更新输入权。
- `timeout_s` 为 1–40 的整数，`stable=true` 时至少 2 秒。独立等待必须显式填写，宿主还应为终帧验证预留 35 秒和传输时间。
- 等待占用普通工作位，只有 `app.find`、`app.list`、`snap` 和 `watch` 可按 FIFO 排队。STOP 或通过借入保护的 `end` 会中断等待。独立等待随请求取消。裸 HTTP 断连不会撤回动作或取消它的后续等待。MCP 取消 `act` 沿用动作收尾规则，取消响应不交付等待摘要或图树。

### 3.3 长命令与受管 `shell` 预算

`shell` 接受可选 `timeout_s`（1–900 秒，省略默认 60 秒；旧 `timeout` 键按未知字段拒绝）。构建、日志抓取等长命令应显式设好预算：

```json
{"reference":"O4821_72","command":"logcat -d -t 500","timeout_s":120}
```

- **各层超时对齐**。服务端 `shell` 工作期限为 `timeout_s + 90s`。与 `act.wait_for` 一样，单请求 HTTP 写期限为 `timeout_s + 110s`，实际发送限 15 秒。未显式设 `client.Config.Timeout` 时，Go 客户端与手机 MCP 采用 `timeout_s + 150s`，宿主可按 `timeout_s + 160s` 规划总时限。其他工具仍用 90 秒的默认请求期限。
- **租期与恢复**：运行期间 `session.expires_at` 取 `max(常规租期, 工作位临时保护截止)`；越过派发标记后的首次结案解除临时保护，并按 `settle_at + 20min` 一次性、单调补足常规租期（`settle_at` 不晚于工作截止，已有更长租期不缩短）。宿主先取消但服务仍受管时用原 `P` 调 `status(P)` 查真实结局；仅当 `termination=unknown` / `shell_result_unconfirmed` 时用下一次 `observe` 核验现场。`status`/`inspect`/`diagnose`/`end`/STOP 在命令运行期间始终畅通。

### 3.4 `snap` 查看全屏与局部细节

只需要图像时，用新的操作 ID 发送 `snap`。例如要确认某个商品的价格仍在原位置，使用该次观察中的节点编号并打开严格重验。示例沿用 §3 的请求头，每次调用须换用新的 `X-Mobile-Use-Operation`。

```powershell
$snap = Invoke-RestMethod http://127.0.0.1:18881/api/snap -Method Post `
  -Headers $headers -ContentType 'application/json' `
  -Body '{"reference":"O4821_72","node":"n20","strict":true}'
$snap.operation_id
$snap.image.screen    # 完整显示几何
$snap.image.crop      # 局部图的原屏边界
$snap.image.width     # JPEG 宽度
$jpeg = [Convert]::FromBase64String($snap.image.base64)
```

- 整屏用 `{"reference":"O4821_72"}`。节点默认读取原观察所在位置的实时画面，折叠节点可能包含近旁被吸收的标签。`inspect` 里的详细编号也可直接传给 `node`。装饰摘要可截包围盒（含空隙），严格请求返回 `422 invalid_target`。其他节点只有 `strict=true` 再读一次树，核对身份和双向 95% 覆盖率。严格重验不追踪新位置。
- 已知原屏矩形时用 `{"reference":"O4821_72","region":[120,360,960,1080]}`。要看上、中、下区域时传 `"top"`、`"middle"`、`"bottom"`，均覆盖全宽和约 40% 屏高。全屏与预设也可用当前会话的 `P`。`node` 与 `region` 互斥。
- 成功首响只交付顶层 `image` 和本次 `operation_id`。整屏图省略 `crop`。局部图如 `"crop":[120,360,960,1080]`，对应 840×720 JPEG。两种 MCP 文本行示例如下。

```text
image 461x1024 read_only screen=1080x2400@115 at=09:08:12
image 840x720 read_only screen=1080x2400@115 crop=[120,360,960,1080] at=09:08:13
```

回投时按 `crop` 的实际宽、高除以各自的 JPEG 尺寸，乘以图中位置，再加左、上偏移。整屏图按整个 `screen` 计算。上例局部图的几何中心 (420,360) 对应原屏 (540,720)。像素索引按中心换算，详见[接口契约 §5.1](interface.md#51-post-apisnap)。

读图取位后按 20 分钟续租，不发布或消费 `O`。后续输入仍须使用同屏的有效 ready `O`。`invalid_coordinates` 时核对原屏边界。`stale_screen` 或 `target_changed` 时重新观察并选取。取消只终止本次读取，失败、重复 `P` 或 `status(P)` 均无图。需要公开树和图时用 `observe(image=true)`，需要条件就绪时用 `wait_for(image=true)`。

### 3.5 `watch` 连续观察动态画面

需要看视频、动画、加载过程等连续画面时，用一次 `watch` 代替连发 `snap`：

```powershell
$watch = Invoke-RestMethod http://127.0.0.1:18881/api/watch -Method Post `
  -Headers $headers -ContentType 'application/json' `
  -Body '{"reference":"O4821_72","fps":1,"frames":6}'
$watch.watch.frame_offsets_ms   # 各帧相对采样起点的毫秒偏移
$watch.watch.captured_frames    # 实际采集帧数（成功时 >= 2）
[IO.File]::WriteAllBytes("watch.jpg", [Convert]::FromBase64String($watch.image.base64))
```

- **参数**：`reference` 必填（`O` 或 `P`）；`fps` 为闭合集合 `0.5`/`1`/`2`（默认 `1`），`frames` 为 `2–12` 整数（默认 `6`）；计划跨度 `(frames-1) × 节拍` 覆盖 `0.5s–22s`。
- **交付**：成功返回一张带 `#1..#N` 帧号的分镜 JPEG（长边 ≤`2048px`、≤`2 MiB`）与 `watch` 摘要；`frame_offsets_ms` 是真实采集时刻（不是理想节拍），可直接用于判断画面变化的时间关系。需要细看某一帧时暂停后用 `snap`。
- **只读边界**：不读树、不发布或消费 `O`；引用通过准入后按 20min 续租；后续 `act` 仍须使用当前有效的 ready `O`。采样期间独占普通工作位，四类只读请求可排队，其他竞争工作位的工具返回 `409 device_busy`。
- **失败与取消**：有效帧不足 2 帧或单帧读取超时返回 `503 image_capture_failed`；帧尺寸与快照不符或会话显示状态变化返回 `409 stale_screen`；首探失败或末次 SFID 核验失败返回 `503 display_unavailable`；STOP/`end`/取消立即中断循环且不交付任何图片。DRM/`FLAG_SECURE` 画面会呈黑屏，属系统安全层限制。
- **MCP**：文本模式在 `result v4` 中输出 `watch fps=… frames=<captured>/<requested> dropped=… grid=…x… elapsed=…ms offsets=…ms` 行与一张 `ImageContent`；取消 `watch` 不发 `end`。

### 3.6 `act(watch)` 动作后连拍

动作刚触发的短暂画面（视频首幕、转场、动画）用 `act` 的可选 `watch` 成员，在同一次调用里先连拍、再返回最终树：

```powershell
$act = Invoke-RestMethod http://127.0.0.1:18881/api/act -Method Post `
  -Headers $headers -ContentType 'application/json' `
  -Body '{"reference":"O4821_72","kind":"tap","target":{"ref":"n6"},"watch":{"fps":1,"frames":12}}'
$act.act_watch.status                 # complete / failed / not_started
$act.act_watch.capture_start_after_action_ms   # 动作确认到首个计划拍
$act.act_watch.capture_to_observation_ms       # 采样结束到最终树确定
[IO.File]::WriteAllBytes("storyboard.jpg", [Convert]::FromBase64String($act.image.base64))
```

- **规则**：`fps`/`frames` 与独立 `watch` 相同；`watch` 与 `wait_for`、`image=true` 分别互斥，冲突时返回 `422 invalid_request`。显式 `image=false` 可以和 `watch` 同传。连拍从完整动作确认开始，子期限不改变 `act` 总工作期限；采样结束后照常执行后观察。
- **交付分层**：`outcome`、`act_watch` 与最终 `observation` 各自表达。树失败而分镜成功时 HTTP 为 `503`，同一响应仍带分镜；分镜失败而树成功时 HTTP `200`，只多一个 `act_watch.error`。重复 `P`/`status(P)` 只回 `act_watch` 摘要，不带图片。
- **冻结**：STOP/`end` 或工作期限先到时，已接纳但未提交的连拍为 `failed`；完整动作已确认且会话仍有效、仅工作期限到期时，组合结果为 `executed`/`work_deadline`、无顶层错误与图树，`act_watch.error.code=image_capture_failed`，用 `observe(P)` 恢复。

---

## 4. 错误与恢复映射

收到工具参数 `invalid_request` 时，查看 `error.message`、`error.details.reason` 与可选的 `error.details.field`，按提示修改该处后再调用。比如 `field_case / kind` 在只传 `Kind` 时应改名为 `kind`，两种拼写并存时应保留 `kind` 并移除变体；`invalid_format / submit` 应改为 `"enter_key"` 或可见按钮编号 `"n..."`（纯文字输入则省略 `submit`），已废除的 `auto_submit` 与 `submit_ref` 会归为 `unknown_field`。一次拒绝给出一个主因，其余错误可能在修正后出现。[工具参数诊断](interface.md#工具参数诊断)

| 现象 / 错误码 | 含义 | 推荐处理 |
| --- | --- | --- |
| `/mcp` 无 token 返回 `401` | 正常：MCP 在监听且要求认证 | 携带 `Authorization: Bearer <接入密钥>` |
| `/mcp` 带 token 用 `GET`/`DELETE` 返回 `405` | 未携带 `Mcp-Session-Id` 且未携带旧版本头（省略版本头或 `>= 2026-07-28`）的 `GET`/`DELETE` 由无会话通道处理 | 使用标准 Streamable HTTP MCP 客户端，不用 GET 探活 |
| `400` 且提示 `Mcp-Session-Id header is required` | 旧版协议头下的非 `initialize` POST 缺少 `Mcp-Session-Id` | 先完成 `initialize`，后续旧版请求携带响应返回的同一会话 ID 与版本头 |
| `400` 且提示 `GET requires an Mcp-Session-Id header` 或 `DELETE requires an Mcp-Session-Id header` | 旧版协议头下的 `GET`/`DELETE` 缺少 `Mcp-Session-Id` | 先完成 `initialize`，后续旧版请求携带响应返回的同一会话 ID 与版本头 |
| `404 Not Found` (`session not found`) | 旧版会话 ID 未知、已过期、已 `DELETE`，或适配器重启/处理器重建 | 重新执行 `initialize` 获取新会话 ID，勿复用旧 ID |
| `400` 且提示 `Mcp-Session-Id is not supported for protocol version >= 2026-07-28` | 把旧版会话 ID 与 `>= 2026-07-28` 协议头混用 | 同一会话保持旧版协议头，不要让 `>= 2026-07-28` 请求携带 `Mcp-Session-Id` |
| `400 JSON-RPC batching is not supported` | 通过前置门禁与 `1 MiB` 限制后发送 JSON 数组批处理（无会话 ID、已知旧会话或省略版本头） | 每条 JSON-RPC 消息单独使用一个对象 |
| 带 token 仍返回 `401` | 密钥错误或已轮换 | 从控制 App 复制当前接入密钥，更新宿主配置并重连 |
| `403 forbidden` | 正式 APK 的 `allowed_origins` 为空 | 使用不带 `Origin` 头的原生 HTTP MCP 客户端 |
| `400 invalid result mode` | `X-Mobile-Use-Result-Mode` 值不规范 | 仅填单个小写值 `both`/`text`/`structured`，无空格/逗号/多值 |
| MCP 适配器启动即退出 | 端口被占用、配置错误或产物不匹配 | 查看控制 App 的「组件状态」和「运行详情」 |
| `409 contract_mismatch` | 普通契约版本不一致 | 整组覆盖更新服务、App 与客户端 |
| `409 device_busy` | 普通工作冲突、queue_full、queue_timeout 或控制 App 安装预留 | 查看可用的 reason 与 blocking_operation_id。安装期间连接可能断开，待服务恢复后重连并查 `status` |
| `409 task_target_ambiguous` | `claim`/`handoff` 按包名匹配多任务 | 读取 `details.task_ids`，改用精确 `task_id` 加新 `P` 重试 |
| `409 close_refused_borrowed` | 关闭目标含借入窗口且 `allow_borrowed=false` | 先 `handoff` 该窗口，或按 `details.retry_parameter="allow_borrowed"` 显式传 `true` |
| `409 end_refused_borrowed` | 会话仍有未交还的借入任务，默认 `end` 拒绝 | 先 `handoff` 归还后以新 `P` 重调默认 `end`，或传 `allow_borrowed=true` 并以新 `P` 调用。`details.task_ids` 与 `retry_parameter` 指出任务；放行收尾允许异步清理移除仍在私屏、通过清理校验的借入任务 |
| `409 open_refused_primary_foreground` | 用户正在主屏前台使用同一应用，`app.open` 准入拒绝 | 等用户切走或先显式 `claim`；`O` 未被消费 |
| `409 foreground_unknown` | 主屏同包任务存在但前台无法确认（`app.open` 特有）；`act` 与坐标手势的前台门禁也会产生同码 | `app.open` 按 `recovery` 用原 `O` 重试且 `O` 未被消费；`act` 按既有前台保护处理 |
| `422 invalid_coordinates` / `invalid_target` / `ambiguous_point` / `no_safe_trajectory` | 坐标手势静态拒绝：屏外坐标、无可证前台应用窗口、最高层跨窗竞争、两轴行程不足或被异窗阻挡 | 原 `O` 保持 ready；换坐标或显式档位后用同一 `O` + 新 `P` 重试。若伴随 `409 stale_screen`/`foreground_unknown` 或 `503 display_unavailable`/`hierarchy_unavailable`，先 `observe` 恢复现场再发起新手势 |
| `409 kill_refused_playback` | 播放/前台服务运行中或未知 | 仅当 `details.retry_parameter="allow_stop_playback"` 出现时可显式传 `true` 越过；未知状态不可越过 |
| `409 kill_refused_*` / `root_unavailable` | 虚屏含非软 owned/借入任务、他屏同包任务或缺少 root | 按受控原因处理，不绕过归属门禁（`close` 后 5 分钟内可凭关闭资格按包 `kill`） |
| `409 task_lifecycle_busy` | 该 task 仍有在途迁移、活跃 `CleanupPending` 引用，或虚屏 `open` 复核近期关闭的任务仍有冲突（最多 10 秒） | 用 `status` 与 `app.list` 核验；迁移与清理保护仅限相应任务。虚屏 `open` 复读后，关闭记录对应的任务身份仍不全时暂缓该包的打开请求。稍后用新 `P` 重试。已停止的退休记录不再阻塞 |
| `503 app_list_unavailable` | 应用清单读取失败 | 条件恢复后用新 `P` 重试 `app.find` |
| `504 app_launch_unconfirmed` | `app.open` 已派发但归属未确认 | 按 `recovery` 用新 `P` 调 `observe`/`app.list` 核验（传输超时先查 `status(P)`），不重放启动 |
| `409 inspection_too_large` | 整树超过 128 KiB 或首个完整展开块连同必要字段超过 32 KiB | 按 `details.limit` 核对预算，换用更具体的 `target` 或子节点 `ref` |
| `409 node_not_found` / `content_unavailable` | 补看编号不在对应 O 内，或历史树内容已淘汰 | 核对编号和 O 的配对。历史内容丢失时，活动会话可用 `observe` 获取当前状态 |
| `409 observation_expired` / `target_changed` | `O` 过期或目标变化 | `target_changed` 若附带新 `observation`，直接用新 `O` + 新 `P` 重试；否则重新 `observe`。7 种空间动作的 `details` 统一为 `{reason[, blocking_refs][, candidates]}`（不含 `phase`/`kind`/`original_ref`/`changed_ref`/`recovery_attempted`）；`details.blocking_refs` 与瘦身 `details.candidates`（`{ref, relation, executable[, tap_confidence]}`）仅随 `tap`/`long_press`/`text`/`scroll` 首次成功交付新 `O` 的响应出现：`scroll` 候选保持遮罩/跨窗过滤与面积降序，非 `scroll` 候选按原目标语义、前景窗口、尺寸与距离排序并分层过滤 ≥50% 屏巨型容器与 ≥4 倍包裹祖先，核对 `executable=true` 后使用新 `O` + 新 `P` 重试。 |
| `409 text_result_uncertain` | 控件拒绝写入、回执未知/畸形或工作期限到期 | 核对 `text_input.write`（若有）与现场，禁止自动提交；`reason=write_rejected`（`stage=write`、`candidate_count=1`）优先使用返回的新 `ready O`（无新 `O` 且会话无阻塞时按 `recovery` 中的 `observe({"reference":"<P>"})` 核验）并视情况改用 `key` 或界面按钮，其余按 `reason`（`receipt_unknown`/`rpc_result_invalid`/`deadline_exceeded`）与 `recovery` 处理 |
| `409 text_target_uncertain`（`focus`/`focus_unconfirmed`） | 聚焦点击已派发但未绑定、未写入；首次交付新 `ready O` 时 `recovery` 为 `check` 提示消息 | 优先使用返回的新 `O`；无新 `O` 且会话无阻塞时按 `recovery` 中的 `observe({"reference":"<P>"})` 重新观察 |
| `409 text_submit_not_executed` | `text` 写入已确认、提交确定未派发（`outcome=partial`，`stage=submit` 提交前安全复核或按钮重验拦截） | 直接使用结果附带的新 ready `O` 与 warning 继续（无新 `O` 时按 `recovery` 调 `observe`）；不重放原文字或盲目补 submit |
| `503 delivery_unavailable` | 交付额度不足，或 `act.wait_for` 在动作派发前无法设置写期限 | 额度不足时等待已有传输完成。写期限设置失败时检查 HTTP 服务是否支持按请求设置期限，原 O 未被认领 |
| `503 image_capture_failed` | `watch` 有效帧不足 2 帧、单帧读取超时，或 `snap`/带图采集读图失败 | 确认屏幕未熄灭且未受 DRM 保护；降低 `fps` 或 `frames` 后用新 `P` 重试 |
| `409 stale_screen` | 帧尺寸与快照不符，或会话显示 ID、代次、尺寸或旋转变化；坐标手势的采前/采后读数冲突或与 `O.screen` 不符 | 重新 `observe` 取新 `O` 后用新 `P` 重试 |
| `503 display_unavailable` | 无法探得目标 SFID，首尾 SFID 不一致，或坐标手势缺少显示读数 | 确认会话显示可用后用新 `P` 重试；手势需先恢复可读显示证据 |
| `503 hierarchy_unavailable` | 层级、坐标手势的窗口证据不可用，或等待后的验证超时 | 已执行的动作按 `recovery` 用 `observe(P)` 恢复。派发前拒绝时，先核对当前页面再决定是否重试 |
| `503 image_stale` | 末帧超出 15s 时效 | 用新 `P` 重试 |
| `504 action_result_uncertain` | 输入已派发但结果未知 | 先读返回的新 O，否则按 `recovery` 核验现场，不重放动作 |
| `409 session_not_found` / `operation_not_found` | 引用不属于当前身份或已淘汰 | 重新建立会话 |
| `409 operation_unknown` | 原 `P` 已不可定位 | `status` 无法证明未执行；`end(P)` 封闭该 `P` 未来接纳（结果 `uncertain`），不结束其他会话 |
| 传输超时且持有 `P` | 服务事实可能已提交 | 调 `status(P)` 查询，勿重发动作 |
| 传输超时且未持有 `P` | 只读查询中断，或服务已生成 `P` 但未送达 | 只读可重查；写/启动类先调 `status()` 恢复启动 `P`/会话，勿重发 |

> 独立 STOP 不受普通契约校验限制；`accepted=true` 仅表示停止边界已绑定，物理清理进度查看同原会话的 `status.cleanup` 与 App 历史。`can_start=true` 不要求旧会话 `cleanup` 已全部 `confirmed`。

---

## 5. 最小 PowerShell 调用示例

```powershell
$accessToken = Read-Host "接入密钥" -MaskInput
$headers = @{
    Authorization           = "Bearer $accessToken"
    'X-Mobile-Use-Contract' = '81'
}
$start = Invoke-RestMethod http://127.0.0.1:18881/api/start -Method Post `
  -Headers $headers -ContentType 'application/json' -Body '{}'
$oid = $start.observation.id
Invoke-RestMethod http://127.0.0.1:18881/api/observe -Method Post -Headers $headers `
  -ContentType 'application/json' -Body (@{ reference = $oid } | ConvertTo-Json)
Invoke-RestMethod http://127.0.0.1:18881/api/end -Method Post -Headers $headers `
  -ContentType 'application/json' -Body (@{ reference = $start.operation_id } | ConvertTo-Json)
```

## 维护诊断接入

需要原始观察材料时，使用显式开启的[维护 HTTP 证据入口](maintenance-evidence.md)。它复用现有 Agent 认证，但另校验维护版本、服务实例和采证代次；不新增 MCP 工具。原 O 的历史证据导出不授予当前设备输入权。
