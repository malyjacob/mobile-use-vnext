# 提案：为 act(text) 的回读不符增加疑似装饰前缀诊断

状态：已实现（实现提交 `5f0b0a57f6f8e9e4c0b912fb5b2772f5de6633a9`，2026-12-25）。
主体实现提交 `ef7c4c15edbf59bc085e4f232069803773b9fd20`，最终提交修正实机验收脚本。详见[实现结果](#11-实现结果)与[验证记录](../../verification/act-text-suspected-decorated-prefix.md)。
基线提交：`17a904c9884e1e4bbe567598aa7b72796bda117e`（分支 `master`，`2026-12-25`）。
适用范围：`act(text)` 的原生来源写入与验证、首次响应、重复 P 与 `status(P)`，以及 Go 客户端、手机 HTTP MCP、Windows 探针和 Agent 操作指引。
影响范围：`android-control` 的 Shizuku 包装层和测试、`internal/{device,android,engine,protocol,httpapi,client,mcp}`、`scripts/mcp-probe`、`skills/mobile-use`、`docs/`、版本源与生成物。各文件职责见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：改变。仅扩展 `warnings[].reason` 的封闭枚举，建议共同契约 `69 → 70`。请求、错误码、执行结论、提交门槛与公开树语义保持原样。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。归档时保留 §1–10 的基线行号标签，链接跳至交付提交中对应的代码，原始行号可在基线提交复核。代码前进后须重新核对，重点检查 `ShizukuTextSources.java`、`source_text.go`、`text_submit.go`、`act.go`、`warnings.go`、MCP 指引、探针解码器及版本源。

---

## 0. 摘要

小红书搜索框在空态时已向无障碍服务报告一段文字，输入后这段文字仍出现在正文前。现有 `length_changed` 无法告诉 Agent 多出来的内容与写前空态有什么关系。
选用路线 D。引擎保留本次写入前处于提示态的原始文本。只有最终用于归因的回读值恰好等于这段文本加请求全文，才报告 `suspected_decorated_prefix`。
新原因只提示核对。纯写入保留 `executed` 与警告，自动提交仍在验证处停止并返回 `partial`。引擎不剥离前缀，也不凭这个原因派发 ENTER 或按钮点击。
Agent 可以在新观察上核对输入框和目标，按用户授权只完成缺失的搜索点击。引擎不增加设备往返。

## 1. 问题

### 1.1 现象与代价

分诊为**取舍**。[现行契约 §6](../../../docs/interface.md#L579-L588) 要求非空写入精确吻合才进入自动提交复核。小红书发生的拦截符合这一约定。问题在于同一个长度警告既可表示应用截断正文，也可表示无障碍展示值多出一段文字。调用方容易重复写入、等待一个永远不会匹配的 `state.value`，或把异常误判为可以直接提交。

2026-12-25 的现场报告（本地 `.state/oneplus-field-test-20261225-120400.md` 第 52–58 行）记录了连续的 `P3920_41` 至 `P3920_43`。只写 4 个码点时读到 8 个，随后覆盖为 6 个码点并指定按钮提交时读到 10 个，结果为 `409 text_submit_not_executed`，需另发一次点击。以下摘要足以复核问题，不依赖本地报告文件。

在 OnePlus PKR110、Android 16、控制 App 0.94.0、小红书 9.20.0 上，借入原搜索任务经手机 HTTP MCP 复现。`P9204_5` 只写得到 4/8，`P9204_7` 指定按钮得到 6/10，`P9204_10` 默认回车得到 4/8。两次自动提交均为 `stage=verify`、`dispatch.submit=not_attempted`。约 12 秒后重新观察，纯正文与带前缀的 `state.value` 分别匹配 0 和 1 个输入框。切换提交方式和延长等待都没有消除本例差异。

**覆盖写入的边界**很重要。原报告第二次写入时框里已有正文。路线 D 只使用本次写入前的提示态证据，因此即使空框首写能给出新原因，紧接着的覆盖写入仍可能得到 `length_changed`。不能把两次写入合成一次取证。

### 1.2 证据链

#### 手机直读与对照

在同一任务上用正式 MCP 写入或清空，交回主屏、结束会话并确认空闲后，用临时只读 Java 探针读取聚焦、可见、非密码的 `android.widget.EditText`。每组首次读取后刷新该节点两次，三次结果一致。各组窗口代次不同，**没有直接取得正式写入 RPC 内同一来源的前后样本**。下表为基线调查，§8 另列新实现的验收条件。

记 `D = "搜索, "`，末尾为 ASCII 逗号和一个空格。`H₁`、`H₂` 代表不同的推荐文案，均不等于 D。位置列为折叠选区的起止索引，按 UTF-16 代码单元计。

| 状态 | `getText()` | `getHintText()` | `isShowingHintText()` | 位置 |
| --- | --- | --- | --- | --- |
| 初始空框 | D | H₁ | true | -1 / -1 |
| 写入 `手冲咖啡` | D + `手冲咖啡` | H₂ | false | 4 / 4 |
| 正文自带 D | D + D + `手冲咖啡` | H₂ | false | 8 / 8 |
| 写入 `咖啡😀A` | D + `咖啡😀A` | H₂ | false | 5 / 5 |
| 清空 | D | H₂ | true | -1 / -1 |

五组 `hintMatchesText` 均为 false。写入后字符矩形的末四项均为空，表情的第二个 UTF-16 位置还出现零面积矩形。Android 的 [提示态定义](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo#isShowingHintText())说明节点当前是否在展示提示。[字符位置接口](https://developer.android.com/reference/android/view/accessibility/AccessibilityNodeInfo#EXTRA_DATA_TEXT_CHARACTER_LOCATION_KEY)允许不存在或屏外字符对应的矩形为 `null`。二者都没有承诺给出编辑缓冲区全文。

独立合成对照在该手机的临时进程内使用两个未挂窗的 `EditText`。A 仅在无障碍输出中前置 D，B 用 `InputFilter` 把 D 写入缓冲区。二者都接受同一写入，空框、写入、清空时三字段分别相同，但只有 A 的正文等于请求。另以 162 px 宽度裁剪，向两框写入同一 6 码点测试串，调整 B 的光标至 6，并让无障碍代理报告各自实际选区。两框选区均为 6/6，窗口坐标下返回的字符矩形逐项相同，真实正文仍相差 D。该对照证明判据有歧义，不能据此推断小红书内部使用了哪种实现。

#### 基线代码与同类路径

以下 Java 文件均位于 `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/`。

| 环节 | 基线位置与事实 |
| --- | --- |
| 接入与派发 | [internal/httpapi/server.go:524–559](../../../internal/httpapi/server.go#L524-L559) 将请求交给引擎。[internal/engine/act.go:2534–2598](../../../internal/engine/act.go#L2534-L2598) 先过派发门，检查回执、候选数和 `issued`，再验证写入。 |
| 原生来源 | [ShizukuTextSources.java:183–234](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L183-L237) 在同一节点副本上执行写前刷新、一次 `ACTION_SET_TEXT`、写后刷新和采样。[同文件:238–301](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L241-L286) 校验连接、显示、窗口和来源。[采样逻辑](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java#L84-L93)在提示正在显示或原始文字为 null 时将 `value` 归为空串。基线没有把写前提示态原文交给引擎。 |
| 私有传输及遗留路径 | [internal/android/text.go:208–249](../../../internal/android/text.go#L208-L249) 按 `target.Source` 选择方法。[internal/android/source_text.go:29–87](../../../internal/android/source_text.go#L32-L105) 对来源回复核对八个成员、来源与窗口，遗留方法走独立解码。无来源重绑见 [internal/engine/text_submit.go:242–325](../../../internal/engine/text_submit.go#L258-L341)。 |
| 验证与归因 | [internal/engine/text_submit.go:28–94](../../../internal/engine/text_submit.go#L29-L106) 分开处理吻合判定、细分警告与错误通用原因。[同文件:111–239](../../../internal/engine/text_submit.go#L123-L255) 即时与轮询分别分类，保留最近一次有值的不符样本，来源零候选立即结束。 |
| 两档结算与提交重验 | [internal/engine/act.go:2598–2638](../../../internal/engine/act.go#L2598-L2638) 区分确认、接受但不符、未接受且不符。回车和按钮各自再次调用 `readbackMatches`，见 [text_submit.go:728–746](../../../internal/engine/text_submit.go#L744-L762) 和 [同文件:921–934](../../../internal/engine/text_submit.go#L937-L950)。 |
| 终态与查询 | [internal/engine/act_warnings.go:83–140](../../../internal/engine/act_warnings.go#L83-L140) 只向获授权的运行操作记录警告，终态统一投影。[internal/observation/build.go:514–537](../../../internal/observation/build.go#L514-L537) 公开输入框使用原始文本，[query.go:207–215](../../../internal/observation/query.go#L207-L215) 对 `state.value` 精确比较。 |
| 结果消费 | [internal/protocol/warnings.go:72–86](../../../internal/protocol/warnings.go#L72-L86) 与 [scripts/mcp-probe/result_v4.go:2211–2234](../../../scripts/mcp-probe/result_v4.go#L2211-L2234) 各有一份封闭原因校验。[internal/client/client.go:627–671](../../../internal/client/client.go#L627-L671) 解码公共结果，结构化错误在图片解码前返回。[internal/mcp/server.go:559–564](../../../internal/mcp/server.go#L559-L564) 取独立图片载体，[同文件:666–670](../../../internal/mcp/server.go#L666-L670) 将 `partial` 视作工具错误。 |

### 1.3 为什么直觉会出错

- 用 `getHintText()` 消前缀会拿动态推荐词去匹配固定的 D。用 `TrimSpace` 又会丢掉 D 的末尾空格。
- `HasSuffix(actual, expected)` 对真实多写的内容也会成功。即便先在空态看到 D，再叠加光标与字符矩形，合成对照仍能同时满足这些条件。
- 替换公开 `value` 会把推测传播到查询、差分和后续观察。把新规则塞进 `readbackMatches` 则会改变写入确认及两种提交前复核。两处都超出诊断范围。

## 2. 目标与非目标

目标是让符合 §4 的不匹配得到可机器识别的说明，并让 Agent 知道如何核对已写入内容和未完成的提交。同一输入、同一回执及同一采样序列下，除警告原因与相关指引外，公开执行事实、提交次数、原始值和恢复路径应与基线一致。

不保证找回编辑缓冲区全文，不保证小红书一次调用完成搜索。不新增请求参数、工具、宿主开关、应用名单、剪贴板读取、输入法接管、事件监听、光标操作、字符矩形探测、主动清空校准或跨 P 的学习。此次不处理图片传输差异及现场报告的其他问题。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| A 维持现状 | 保留四种不符原因，只靠调用方核对 | 无协议变动，遇到歧义需额外判断 | 截断、改写与疑似装饰难区分，容易盲目重写 |
| B 后缀吻合即通过 | 非空请求只检查回读末尾 | 计算简单，放宽全文确认 | 真实多写的前缀也会随提交发出 |
| C 叠加证据后放行 | 再检查空态、选区和字符矩形 | 要求控件提供位置数据，额外取证与失败分支 | §1.2 的裁剪反例仍能误放行 |
| **D 只细分诊断** | 复用现有刷新和回执，区分疑似前缀，保留全文门槛 | 新增私有采样与一个公开枚举，需同步消费者，搜索仍可能多一次点击 | 可能漏报或误报疑似原因，故该原因不授予提交权 |

选择 D。若未来出现可独立验证真实正文、来源和时效的证据，再单独讨论改变提交门槛。

## 4. 判据

### 4.1 本次写入能使用的证据

用 D 表示写前候选文字，W 表示请求全文，V 表示本次验证选中的一次读回值。P 始终表示操作号。**全部条件同时满足**才报告新原因。

1. ref 或坐标已按现行规则绑定实际可编辑节点。该节点具备原生来源，写前严格刷新成功，写入与所用读回都通过原有同源、同窗、同包、连接和显示代次校验。
2. 在本次 `setSourceText` 内，严格刷新之后、派发 `ACTION_SET_TEXT` 之前，节点的 `isShowingHintText() == true`，且 `getText()` 返回完整非空的 D。D 仅取自该节点当时的快照，禁止取自 `getHintText()`、请求 O、公开树、历史 P 或别的编辑器。
3. W 非空。写入终止回执有效，`candidateCount == 1`、`issued == true`、`accepted == true`。后续只读 RPC 的 `accepted=false` 不覆盖原写入事实。
4. V 属于唯一候选且有值，写后该次采样 `isShowingHintText() == false`。按 [Java 现有归一化](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java#L84-L93)，非空 V 已蕴含该事实。保留这一前提的测试，不增设第二个写后布尔字段。
5. `V == D + W`。按原始序列严格比较，包括大小写、空白、标点、组合字符和重复前缀。不得把任意长度差、模糊包含、后缀相同、相同资源名或相同位置当作证据。

条件全部满足时，V 必然比 W 长。`expected_len`、`actual_len` 继续取 W、V 的 Unicode 码点数。只在已有不匹配分支分类，不对 V 做删除或替换。写后失焦沿用现行宽松刷新规则，焦点冲突另报，提交前的聚焦要求不变。

### 4.2 优先级与结果

先按原 `readbackMatches` 判定每个样本。只对未吻合且有值的样本使用下列优先级，首项命中即止。

| 顺序 | 原因 | 条件 |
| --- | --- | --- |
| 1 | `cleared_non_empty` | 清空请求不符 |
| 2 | `suspected_decorated_prefix` | §4.1 完整命中，包括 D 只含空白且恰好拼接的情况 |
| 3 | `whitespace_normalized` | 原 `strings.Fields` 折叠后相同 |
| 4 | `length_changed` | 码点长度不同 |
| 5 | `content_changed` | 其余不符 |

一个 P 只保留现有的最终分类。中途命中疑似前缀不会提前返回，也不锁定最终原因。下表假定原会话及工作仍有效，后观察可交付。

| 最终证据 | 纯写入 | `auto_submit=true`，含两种提交方式 |
| --- | --- | --- |
| 现行吻合条件成立 | `executed`，无回读警告 | 仅进入现行提交前复核，实际提交结论另判 |
| 接受且疑似前缀 | `executed`，新原因，无 `text_input` | `partial`，新原因，写入已执行、提交未执行 |
| 接受但其他不符或不可用 | `executed`，原警告 | `partial`，原警告，提交未执行 |
| 未接受且最终不吻合 | `uncertain`，无回读警告 | `uncertain`，无回读警告，不提交 |

若写入验证精确吻合，只有提交前复核不符，继续使用 `stage=submit` 的既有错误。该阶段不追补 `stage=verify` 警告。

## 5. 算法

### 5.1 采样与私有传输

时间轴为 `绑定 → 写前严格刷新 → 就地快照 D → 单次写入 → 写后刷新 → 即时验证 → 必要时只读轮询 → 最终结算`。只有原吻合分支可以到达提交前复核。

1. 在 [ShizukuTextSources.run](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L197-L229) 通过来源检查后、调用 `performAction` 前，仅对非空写入，读取已有非密码节点副本的提示态。清空无需该证据。仅在显示提示且原始文字非空时复制不可变字符串，不保留可变 `CharSequence`。新增读取失败时放弃 D，不改变原写入路径，不增加 `refresh()`。
2. 仅给 `setSourceText` 的私有结果增加一个可选字符串 `textBeforeWhenShowingHint`。其存在表示写前显示提示且取到完整非空原文。仅在唯一候选、已发出且获接受、写后样本有效并通过末尾来源检查时附带。写后 `value=""` 仍是有值样本，允许后续轮询使用 D。来源失效、歧义、`resetSample` 或无证据时省略，禁止空串和显式 null。
3. 保留 [ShizukuSourceRequest.java:13–24、41–51](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java#L18-L56) 的位置参数和八个基础成员。`getSourceText` 仍恰好八项，`setSourceText` 为八项或八项加上述唯一可选键。固定 JAR 两个遗留方法不接收该键。Java 只携带客观样本，不判断 W 和 V 是否吻合。
4. Go 在 `decodeTextResult` 校验方法、完整键集、类型和组合。原八项回复合法且不推测 D。拒绝未知键、重复键、大小写变体、错误类型、超限、空值及矛盾组合，例如未接受却带 D 或 `value=null` 却带 D。沿用 [RPC 重复键检查](../../../internal/android/rpc.go#L270-L297) 和 [写回执异常路径](../../../internal/android/text.go#L266-L288)，不得把损坏的回执降为普通不匹配或重发写入。
5. 在 `device.TextResult` 中用可空的私有样本字段承载 D，只存活于这次写入和验证调用。进入验证时固定原始写回执的 `Accepted` 和 D，后续读回只更新样本。不要把 D 存进来源表、`operationState`、`workState`、会话、观察基线、账本或 Agent 本地规则。

### 5.2 引擎归类

以下为对 [verifyTextWriteReadback](../../../internal/engine/text_submit.go#L123-L255) 的局部改动示意。所有权限、期限、候选数和原有重绑分支留在原位。

```text
D ← 本次有效来源写回执的可选写前文字
accepted ← 写回执的 Accepted
逐个处理即时样本和现有轮询的有效单候选样本 S
    如 readbackMatches(W, S.Value, S.HintMatchesText, accepted)
        返回现有 matched 结论，丢弃暂存的不符分类
    如 S.Value 有值
        V ← S.Value
        reason, expectedLen, actualLen ← classifyReadbackMismatch(W, V)
        如 来源有效 且 accepted 且 W 非空 且 D 存在
           且 V 与 D + W 完全相同
            reason ← suspected_decorated_prefix
        将本样本的值、原因、两项长度与候选数一起替换最近一次不符记录
按现有优先级选择最终不符或不可用结果
只在原有 warning 出口发布最终原因
```

可按 UTF-8 字节总长相等、前段等于 D、余段等于 W 分段比较，避免分配拼接副本。码点长度仍沿用 [text_submit.go:46–60](../../../internal/engine/text_submit.go#L47-L61)。`matched`、`genericReason()` 和 `text_input` 均不读取新原因来决定执行权。

### 5.3 失败、期限与交付

- 沿用 [原验证预算](../../../internal/engine/text_submit.go#L14-L16)，完整回执后 1000 ms，退避 40、80、150 ms，最多三次只读轮询。单次读取完成先判断吻合，再应用原期限规则。新分类不触发重试、额外采树或延时。
- 新的有值不符样本覆盖旧分类，包含非 nil 的空串。后续读取出错、超时、多候选或没有值时，按现有规则保留最近一次有值不符及其长度。始终没有值则按原不可用原因返回。来源零候选立即以 `node_stale` 结束，优先于旧不符，无来源只走旧重绑，永远不能合成 D。
- 写入回执未知、非法、未派发，或原工作到期、STOP、撤权时，走原阶段结算，不从截图或迟到样本补判。验证期间失权见 [text_submit.go:339–357](../../../internal/engine/text_submit.go#L355-L373)。已经进入 `partial` 交付时，撤权优先 `control_revoked`，仅工作到期保留 `partial / deadline_exceeded`，均不交付迟到观察，见 [text_partial.go:177–210](../../../internal/engine/text_partial.go#L177-L210)。
- [act.go:475–496](../../../internal/engine/act.go#L475-L496) 的部分执行提前结算。首次交付成功可带新 ready O，不进入内联等待。纯写入已执行时继续按请求处理 `wait_for`。交付失败或缺少可用 O 按 `recovery` 恢复。重复 P 和终态 `status(P)` 复用终态警告，不重读、不重写、不补交原观察。

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuTextSources,ShizukuSourceRequest,ShizukuU2Main}.java` | 复用写前节点快照、明确可选结果成员与失效清理，处理私有回复大小边界。保持固定 JAR 和请求参数不变。 |
| `internal/device/types.go`、`internal/android/source_text.go` | 为 [TextResult](../../../internal/device/types.go#L283-L295) 增加 `TextBeforeWhenShowingHint *string`，标记 `json:"-"` 防止经通用序列化外传。仅在私有解码器中按方法严格解码。`text.go` 保留现有来源路由和回执映射。 |
| `internal/engine/text_submit.go` | 在即时和轮询两处共用带证据的不符分类。保留旧分类函数作为无证据回退。`act.go`、`act_warnings.go` 和 `text_partial.go` 通过测试锁定现有行为。 |
| `internal/protocol/warnings.go`、`scripts/mcp-probe/result_v4.go` | 同步两处封闭枚举。`internal/httpapi/text_status_test.go`、`internal/client/warnings_test.go` 覆盖 409 和成功两条解码路径。 |
| `internal/mcp/schema.go`、`skills/mobile-use/SKILL.md` | 同步英文 Server Instructions、`act` Description 和仓库 Skill 的提示及恢复步骤。结果投影沿用 [result_text.go:649–670](../../../internal/mcp/result_text.go#L649-L670)，核对文本、结构化与双模式。 |
| `internal/mcp/{catalog,skill,schema,warnings,result_parity}_test.go`、`scripts/mcp-probe/{warnings,probe}_test.go` | 校验指引、双向解析与目录指纹，避免旧探针把合法警告判成无效。 |
| `android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java`、`android-control/test-target/text_redesign_cases.py` | 按需扩展隔离夹具，复用[动作次数和缓冲区长度](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java#L404-L420)及[无障碍委托](../../../android-control/test-target/app/src/main/java/com/mobileuse/probe/TextRedesignActivity.java#L453-L504)，只输出受控事实。 |
| `release/versions.json`、生成物、`docs/` | 见 §6.5。`internal/observation` 的值与查询语义只做对照，生产代码无改动计划。 |

### 6.2 配置与取值

不增加配置。建议仅为这份可选私有证据设置 **4096 个 Unicode 码点**的复制上限，与[单次请求全文上限](../../../internal/protocol/requests.go#L14)同量级。该值是本稿的资源预算，原有请求与回读长度限制不变。Java 先用 UTF-16 长度快速排除超过 8192 个代码单元的值，再有界检查码点数和代理对。超限、无效 Unicode、读取失败时整体省略，禁止截取一部分作为 D。Go 同步检查上限。

[ShizukuU2Http.java:37](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Http.java#L37) 和 [rpc.go:19–21](../../../internal/android/rpc.go#L19-L21) 的单条回复上限均为 64 MiB。在[私有响应写出前](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L443-L468)按 UTF-8 编码后长度判断。若添加可选证据才导致超限，先移除它再序列化原结果，最多回退一次，只写出一份回复，不重新执行 RPC 或 Android 动作。原回复本身超限照旧处理。

### 6.3 日志与可观测性

只扩展对调用方的警告原因。继续使用 [engine.text.verify](../../../internal/engine/text_submit.go#L375-L423) 的模式、尝试次数、耗时、结论、通用原因和候选数，以及 [op.finished 的 warning_count](../../../internal/engine/operations.go#L809)。新细分值不替代日志和错误详情里的 `readback_mismatch`，不增事件、字段或日志正文。

禁止在日志、错误、警告、诊断文本、恢复账本、发布清单及验证记录中复制写前文字、输入或读回正文、原始 RPC、树、截图、凭据或异常文本。正常公开树和用户请求的图片仍按原契约交付。测试用合成哨兵检查泄漏，失败只打印用例名和字段位置。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威与一次派发 | 设备只采事实，引擎只细分原警告。一次 P 最多一次写入，未吻合不派发提交。不归还已认领 O，不创建第二套前缀缓存。 |
| STOP、短锁与提交条件 | 字符串复制、解析和比较均在引擎状态锁外。记录警告和发布观察仍重验原工作、会话、显示代次、时限与终态。STOP 不等待采样，已派发命令不保证撤回。 |
| 严格接入与事实分层 | 未知原因仍拒绝。警告、错误详情、执行结果、后观察、会话终态与清理分别表达。禁止把疑似原因当作正文确认、提交许可或搜索成功证明。 |
| 公开树与三态 | 不改 `Node.value`、`delta.set`、`inspect` 或两种 `wait_for` 的精确值判据。仍可看到带前缀的展示值，不能从警告反推完整正文。 |

### 6.5 契约与文档影响

公共变更仅为 `code=text_readback_mismatch`、`stage=verify` 下的一个 `reason`。不新增 warning code、错误码、请求键、响应键或 `refs`。保留[最多四条、同 code 去重](../../../internal/engine/act_warnings.go#L37-L81)的规则。按原形状允许成对省略长度，实际命中新分类时引擎始终填两项非负码点数。以下为合成的 **已聚焦空框首写** 自动提交结果节选。派发详情沿用[现有错误结构](../../../internal/engine/text_stage.go#L488-L505)。

```json
{
  "outcome": "partial",
  "text_input": {"write": "executed", "submit": "not_executed"},
  "warnings": [{
    "code": "text_readback_mismatch",
    "stage": "verify",
    "reason": "suspected_decorated_prefix",
    "expected_len": 4,
    "actual_len": 8
  }],
  "error": {
    "code": "text_submit_not_executed",
    "details": {
      "stage": "verify",
      "reason": "readback_mismatch",
      "dispatch": {"focus": "not_attempted", "write": "dispatched", "submit": "not_attempted"},
      "candidate_count": 1
    }
  }
}
```

`error.details.reason` 保持通用原因。此例 HTTP 为 409，MCP `isError=true`。纯写入在后观察正常时为 HTTP 200、`executed`、同一警告，省略 `text_input`。文本模式继续按下列固定列序输出。

```text
warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8
```

**版本与兼容性。** 旧消费者的封闭校验会拒绝新值。按[发布规则](../../../docs/release.md#L28-L43)，若版本源不前进，建议 `0.94.0 → 0.95.0`、`contract_version 69 → 70`、`android_version_code 100 → 101`。实施时只手改 [release/versions.json](../../../release/versions.json)，`source_commit` 取版本冻结基线，构建清单另记实际完整提交。用 `./scripts/generate-version.ps1` 和 `-Check` 同步 Go、Java、XML 与 AndroidManifest。旧版普通 API 与控制同步不混用，最小 STOP 不增加版本检查。

保留 `result v4 / tree v8 / inspect v5 / shell v2`、14 工具和输入 Schema。`act` 的 Description 参与[工具目录指纹](../../../internal/mcp/catalog.go#L54-L75)，改文案后用 Go 1.27 和 `GOEXPERIMENT=jsonv2` 运行 `go run ./scripts/toolcatalog`，用真实结果同步 [TestCatalogFingerprintBaseline](../../../internal/mcp/result_parity_test.go#L700-L705)、发行说明及两份清单。Server Instructions 另行逐字节核对，Skill 独立更新。

**调用方指引。** 在 [schema.go:251](../../../internal/mcp/schema.go#L251-L253)、[同文件:553–554](../../../internal/mcp/schema.go#L555-L557) 与 [Skill §5](../../../skills/mobile-use/SKILL.md#L114-L133) 明确以下操作。

1. 遇到 `text_readback_mismatch`，先读 `outcome`、`text_input`、警告和最新观察。新原因只表明回读符合 §4 的拼接关系。覆盖写入仍报 `length_changed` 时也应先核对全文，不能仅凭多出四个码点猜测前缀。两种情况都不得自动修剪、重写、重按回车或假定业务成功。
2. 已知易发生此类差异的低风险搜索，可用 `act(text, auto_submit=false, image=true)`。核对可见全文、当前应用及目标按钮，用户已授权且证据充分时，以最新 ready O 的按钮 ref 单独 `act(tap)`，可在这次点击附 `wait_for` 验证结果页。不要用无前缀正文对装饰后的 `state.value` 做必达断言。
3. 若已收到 `partial`，仅在 `write=executed`、`submit=not_executed` 且没有撤权时考虑补齐用户要求的提交。优先复用新 O。MCP 错误结果可能缺少内联图片，必要时用当前 O 的 [`snap(reference=O, node=输入框, strict=true)`](../../../docs/interface.md#L219-L243) 核对。没有可用 O 先按 `recovery` 恢复。截图被裁切、目标变更、提交不确定或有其他疑点时停止补交。
4. 草稿保持未提交。发消息、发布、交易等高后果操作不得仅凭新原因或局部截图推断正文无误，应使用独立的内容与目标证据，不能确认时交用户核对。

**正式文档。** 实现阶段同步 `docs/interface.md` 的警告表和文字判据，`architecture.md` 的原生采样与结算，`mcp.md`、`integration.md`、`client.md` 的结果示例与恢复指引。复核 `release.md`、`runbook.md`、`quickstart.md`、`control-protocol.md`、`maintenance-evidence.md`、`benchmark.md` 的版本、契约头、指纹及命令。验证记录、过程决策和未决内容留在 `maintenance/`。

## 7. 预期效果与能力边界

### 7.1 能治什么

Agent 能区分“写前提示态的一整段文字仍在请求全文之前”和一般长度差异。对于可以看清全文的已授权搜索，正常流程为一次写入、一次核对后的点击，点击可带等待。避免因理解错误而重复写入或再试一种自动提交方式。

### 7.2 不能治什么

| 现象 | 原因 |
| --- | --- |
| 自动提交仍被拦截 | 当真实正文也含多余前缀时，控件仍可能满足全部条件。这些证据只够解释差异，不能确认正文。 |
| 从非空内容直接覆盖仍报旧原因 | 本次写前没有提示态原文，不查询历史、不清空再写。 |
| 只在非空时添加前缀、后缀、动态标签或格式化文本 | 缺少完整相等的写前 D，或 V 与拼接值不符。 |
| 无来源、提示标志缺失、私有快照超预算 | 缺少证据时保留原分类。控件不暴露真实缓冲区，公开值仍可能多出前缀。 |
| 同名搜索框、用户切页、写后再次改写 | 诊断只描述验证采样时刻，不承诺提交前或业务完成时的内容。 |

### 7.3 成本

每次符合条件的来源写入最多增加一份短期 D 快照及一份私有回复成员。每个可比较样本多一次有界的精确比较，最多即时一次加轮询三次。无新增设备 RPC、刷新次数、日志事件、轮询窗口或跨调用存储。原有回读不符的等待成本仍在。图片、补充 `snap` 与单独搜索点击由调用方按需承担，未测量新增耗时，不承诺减少固定往返次数。

## 8. 验证计划

本节均为实施后的验收要求。§1 的基线样本不计作新实现通过。

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| Java 采样与失效 | 写前提示态、可变 `CharSequence`、普通非空框、空串、null、提示文字与原文不同、写后失效和同帧歧义。只有完整有效样本能交付 D，写后值沿用原归一化，失效不残留。覆盖 4096/4097 码点、非配对代理项和可选字段导致回复超限时的单次序列化回退。 |
| Android RPC 解码 | 八项 set 兼容、九项 set 有效、get 仍为八项。拒绝 get/遗留带新字段，拒绝未知、重复、大小写变体、错误类型、显式 null、空串及矛盾组合。损坏的写回执为未知，不重发。 |
| 来源首写正例 | `D="搜索, "`，W 分别为 4 码点正文、自带 D 的 8 码点正文、`咖啡😀A`，警告长度依次为 4/8、8/12、4/8。覆盖 ref 和成功绑定的坐标路径。 |
| 两档与反向对照 | 同组数据跑纯写、回车、指定按钮。断言每 P 只写一次，提交按键与按钮派发均为 0，原始展示值不变。移除新分类后正例必须退回旧原因并使断言失败。将前缀当作吻合时禁止提交的断言必须失败。 |
| 严格反例 | 无 D、写前非提示态、W 为空、写后仍显示提示、后缀、错字、前缀少一个空格、不同 Unicode 序列、接受为 false、无来源、前一 P 有 D 而本次覆盖。均不得借用新原因。另测全空白 D 严格命中及不命中时的既有空白分类。 |
| 即时与轮询 | 即时疑似后精确、即时精确零轮询、即时其他后疑似、疑似后普通不符或空串、疑似后不可用、来源零候选。分别断言最后一次可用证据、长度、原预算与调用次数。精确后又在提交重验失败时，错误留在 `submit`。 |
| 权限与重放 | 用可控时钟或同步屏障触发退避期间 STOP、验证时限、工作期限、交付冻结和迟到结果。断言旧 O 不再可输入，无迟到发布或重派发。运行态不投影，终态首响、重复 P 和 `status(P)` 的警告一致。 |
| 协议与投影 | 新值限于指定 code/stage，长度成对、无 refs。未知枚举及错误形状仍拒绝。核对 HTTP 200/409、Go 强类型、MCP 三模式、`isError`、文本行序、Windows 反解析及指引。与原有焦点和规划警告合并后不得重复或超过四条。 |
| 观察与隐私 | `value`、full/delta 还原、`inspect(state.value)` 保持原样。纯写的内联等待照常执行，`partial` 无 `wait`。使用专用哨兵验证私有字段不进入公共结构，正常观察之外不得输出输入或回读正文。 |

在 [text_two_tier_test.go](../../../internal/engine/text_two_tier_test.go)、[text_verify_readback_test.go](../../../internal/engine/text_verify_readback_test.go) 与 [source_text_test.go](../../../internal/android/source_text_test.go) 的现有夹具上扩展。无 Android 运行时的 JVM 测试验证纯采样与结果组装，真实 `AccessibilityNodeInfo.refresh()` 由 §8.2 验证。定向用例与反向对照先做，收敛后集中运行 §10 的全量脚本。

### 8.2 实机/系统级

由主代理亲自执行，默认使用 OnePlus。各步骤按以下顺序验收。

**交付准备。** 在干净的实现提交上构建单 APK 和 Windows 主机探针，按[发布说明 §3–4](../../../docs/release.md#L47-L89) 核验两份清单。

```powershell
./scripts/build-release.ps1
./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json
./scripts/build-host-tools.ps1
./scripts/build-host-tools.ps1 -VerifyOnly
```

手机清单核对源码、签名、APK 字节数及摘要、版本与工具目录指纹。主机脚本构建并替换磁盘上的 `build/mcp-probe.exe`，核对 `build/host-tools-manifest.json`、实际文件摘要和大小，两端必须来自同一完整源码提交且版本、契约、目录指纹一致。核验失败停止交付，不用脏构建绕过。

**手机和独立进程。** 先核对 `adb devices -l`、目标型号和 `adb forward --list`。结束旧会话前先交还借入任务，确认无其他人在用。以 `adb -s <serial> install -r build/release/control.apk` 同签名覆盖安装含手机 HTTP MCP 的单一正式 APK，保留私有数据、配对和账本。不得卸载或清库。打开控制 App，核对 Shizuku、模式与停止入口。

按[运行手册 §4、§6](../../../docs/runbook.md#L46-L94) 对已核实的 OnePlus 建立或复用两条转发。设备服务是 `18881 → 18880`，HTTP MCP 是 `18883 → 18882`。若端口已有其他用途，另选空闲主机端口并同步私有配置，保留原有映射。复核归属后再使用密钥，Windows 优先读用户级 `MOBILE_USE_TEST_TOKEN_ONEPLUS`，为空再读同名进程变量。缺失或复核后仍 401 时请用户检查对应变量，不跨设备试钥、不要求明文、不轮换。

核对 `/health`、共同契约与认证 `status({})` 的 `can_start=true`。在仓库外创建短期私有配置，凭据不进入命令行、回显、日志或记录。在已核验的主机上运行以下命令，`$privateConfig` 仅指向该文件。

```powershell
./build/mcp-probe.exe -transport http-remote -config $privateConfig `
  -manifest build/release/manifest.json -manifest build/host-tools-manifest.json
```

要求 `RESULT PASS`，核对手机 HTTP MCP 的 14 工具、目录指纹、Server Instructions、三种协议版本支持列表和会话闭环。独立探针验证与下列业务用例分别记录。探针用毕即删除本次临时私有配置，转发保留到行为验收结束。

**行为闭环。** 通过正式引擎执行写入，不直接操纵生产 App 的编辑缓冲区。以下按独立用例准备初态，不允许在被测写入内部为识别前缀多写一次。

| 场景 | 可观察验收条件 |
| --- | --- |
| 隔离控件的两种前缀 | 用 `./scripts/build-probe.ps1 -Isolated` 单独构建测试夹具并核对测试包和签名。复现 §1.2 两个控件，分别从提示态写同一全文。满足 §4 时两者均须报新原因。断言 A 缓冲区长度为请求长度，B 多 4 个码点，两者每个 P 只写一次，回车和按钮均零提交，引擎无主动选区操作。 |
| 小红书空框首写 | 核对原任务号，虚拟模式用 `app(list, scope=primary)`、`app(claim)` 借入，核对聚焦框。已有正文时不得覆盖用户草稿。用短测试词只写并请求附图，核对 `executed`、新原因、原始展示值和屏幕正文。 |
| 空态分别测试 ENTER 和按钮 | 每个用例先恢复并确认空态，分别使用 `auto_submit=true` 省略和指定 `submit_ref`。在 §4 条件满足时，必须得到 `partial`、`text_submit_not_executed`、`verify/readback_mismatch`、新警告、`write=executed submit=not_executed`，`error.details.dispatch.submit=not_attempted`，无 `wait`。核对首响可用 O 及 `status(P)`。不得依赖错误响应附图。 |
| 非空覆盖与清空 | 用本次测试词覆盖上一次测试词。若写前不在提示态且仍多同一前缀，应为原 `length_changed`。在覆盖后的同一个 O 上用 `inspect` 分别核对带前缀展示值和纯正文，预期仅前者精确匹配目标框。随后清空，按原规则验收，无新原因。 |
| 正常输入及恢复 | 隔离控件精确匹配可正常提交一次。对疑似场景，核验新 O、目的和可见全文后，只在已授权的测试搜索或隔离按钮上补一次点击并核对效果，不重写。不得用真实发送、购买或发布做验收。 |

原始字段调查跨窗口。若新版本的小红书现场没有命中新分类，应查明是否满足同一来源的写前提示态条件，记录实际返回与缺口，不得以隔离夹具结论代替小红书结果，不放宽判据凑命中。

若已接管测试任务，无论验收成功或中途失败，都只清除本次测试输入，交还借入的原任务并核对前台。结束自己的会话后，用 `status(P)` 核对实际清理状态，另查新会话准入。最后移除本次新增的转发和残留临时配置，保留用户原有映射与配置。

### 8.3 记录

实施后写入 `maintenance/verification/act-text-suspected-decorated-prefix.md`。注明实现提交、环境、设备及应用版本、实际命令与结果、反向对照、未覆盖项及原因。分开记录基线调查、代码与单测、实机行为、手机安装、主机磁盘替换、独立进程验证、依赖方切换。依赖 Agent 配置、重连与外部 Skill 副本由用户处理，独立探针通过不能证明依赖方已切换。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已选路线 | D，仅改疑似前缀诊断与 Agent 指引。保留严格提交、原始公开值及查询语义，不加设备往返、不缓存前缀、不按包名特判。 |
| 审阅范围 | 已先讨论问题与四条路线。用户于 2026-12-25 明确要求“越过提案审核环节”，本稿跳过独立只读提案审阅，无审阅结论。该例外仅适用于本稿，不替代实施授权、独立正式文档审计或验证。 |
| 本稿选择，随稿确认 | 仅 set 增加可选写前提示态原文，写后复用非空值蕴含的事实。提议 4096 码点私有上限、§4 优先级及 §5 轮询规则。 |
| 本稿选择，随稿确认 | 拟用 `0.95.0 / 70 / 101`，更新 `act` 说明与目录指纹，按 §8 范围交付并验证。 |

### 9.2 未决

实施前由用户随提案确认或调整 §9.1 后两项。无其他留待编码时决定的产品判据。若基线版本已前进，主代理在实施前重核版本顺位和变动路径。若需改变判据、契约、时序或交付范围，先回到讨论并修订提案，经用户确认再执行。

## 10. 实施顺序

1. 按 §9.1 跳过本稿的提案审阅，交用户确认。确认实施前只保留提案。
2. 重核基线，先固定新原因与误提交反例，记录旧代码无法给出新原因的结果。私有采样和协议消费者可分别准备，随后接入引擎两处分类并验证原有失败路径。完成定向测试、反向对照和指引同步。
3. 按 §6.5 更新唯一版本源、生成并检查常量、计算目录指纹，同步正式文档。另行发起独立只读 `docs/` 审计，等结论、修正并复检至 clean。
4. 代码和文档收敛后，由主代理集中执行 `./android-control/test.ps1`、`./scripts/test-nonengine.ps1` 和 `./scripts/test-engine.ps1`。采用 Go 1.27、`GOEXPERIMENT=jsonv2`，按实际失败定位，不反复重跑碰结果。先提交实现，说明取舍、用户指定的提案审阅例外及正式文档审计结论。实现提交落盘前提案状态保持“提案，未实现”。
5. 从该实现提交构建并核验手机与主机清单，替换 Windows 的 `build/mcp-probe.exe` 并核验。按 §8.2 同签名单 APK 保数据覆盖安装，以双端口转发和新探针独立验证手机 HTTP MCP，完成最小行为闭环与任务交还。 依赖方 Agent 配置和重连由用户处理，与独立验证分开记录。
6. 另行归档。移入 `maintenance/proposals/implemented/` 并重写、检查相对链接。头部记实现提交、日期和验证记录，补 §11.1 落点与 §11.2 差异、未执行项及理由，注明本次审阅例外。部分实现标明缺口。仅在实测结论改变时更新 `maintenance/status.md`，单独提交归档。

## 11. 实现结果

实现提交为 `5f0b0a57f6f8e9e4c0b912fb5b2772f5de6633a9`，日期为 2026-12-25。用户确认路线 D、版本和采样上限。实现内容及实机结果见[同名验证记录](../../verification/act-text-suspected-decorated-prefix.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4–5 原生采样 | `ef7c4c15edbf59bc085e4f232069803773b9fd20`。[ShizukuTextSources.run](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuTextSources.java#L197-L235) 在严格刷新与动作之间取样。[ShizukuSourceRequest](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java#L60-L114) 限制 4096 个码点，校验代理对，失效时移除快照。`ShizukuU2Main` 在回复超限时最多重新编码一次。 |
| §4–6 私有解码与结算 | [decodeTextResult](../../../internal/android/source_text.go#L32-L105) 限定方法、键和组合。[TextResult](../../../internal/device/types.go#L284-L295) 禁止通用 JSON 序列化该字段。[classifyWriteMismatch](../../../internal/engine/text_submit.go#L63-L72) 仅细分警告，[verifyTextWriteReadback](../../../internal/engine/text_submit.go#L123-L203) 即时和轮询共用当次证据。吻合、复核和提交门槛不变。 |
| §6.5 契约与操作指引 | 同步[公共校验](../../../internal/protocol/warnings.go#L77)、[探针反解析](../../../scripts/mcp-probe/result_v4.go#L2221)、[Server Instructions](../../../internal/mcp/schema.go#L253)、[act 描述](../../../internal/mcp/schema.go#L556)、[仓库 Skill](../../../skills/mobile-use/SKILL.md#L120) 及正式文档。版本 `0.95.0 / 70 / 101`，工具数 14。 |
| §8 定向验证与反向对照 | [引擎用例](../../../internal/engine/text_decorated_prefix_test.go) 覆盖零提交、正文自带前缀、即时与轮询、覆盖写入、撤权、超时和隐私。原分类与放宽后缀判据的两种反向对照均被测试发现。Android、非引擎 Go 和引擎 16 组全量检查通过。 |
| §8、§10 交付 | `5f0b0a57f6f8e9e4c0b912fb5b2772f5de6633a9` 修正[隔离测试脚本](../../../android-control/test-target/text_redesign_cases.py#L466-L473) 对复合操作错误的处理。最终手机 APK 与 Windows 探针均从此提交构建。OnePlus 同签名覆盖安装、隔离控件七项检查、手机 HTTP MCP 独立验证和小红书原任务验证通过。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案审阅与文档审计 | 按用户明确要求跳过独立提案审阅。正式文档另行独立只读审计，结论 clean。主代理核对证据后采纳，审计无修正项。 |
| 额外文件与测试落点 | 为了只在编码层移除可选字段，`ShizukuHierarchyDumper.sourceRequest` 返回私有结果映射，由 `ShizukuU2Main` 包装 JSON。基线发现内容另有摘要，故同步 `discovery_test.go`。引擎专项用例放进同包新文件，沿用既有夹具。Windows 解析用例放在 `warnings_test.go`，指纹和线上指引由原探针流程验证，无需修改 `probe_test.go`。 |
| 实测期间的修正 | 首轮隔离验收中，通用脚本把 `status(P)` 携带的原操作错误误判成查询失败。仅修正脚本并重建两端，最终交付重验通过。判据、时序和版本未改。 |
| 验收边界 | 真实搜索框用于验证写入、覆盖、清空和两种拦截。成功提交及补点由隔离按钮计数，避免产生真实搜索。未操作外部 Agent 配置、重连和 Skill 副本，按约定由用户处理。 |

---

## 附：本提案不改变的事项

- 会话、租约、工作归属、输入授权、O/P 单向消费、STOP、恢复与物理收尾。
- 原生来源绑定、固定 `u2.jar`、遗留重绑路径、写入次数、精确吻合与提交前复核。
- 公开树、差分、查询、等待、图像交付、消息边界和日志白名单。
