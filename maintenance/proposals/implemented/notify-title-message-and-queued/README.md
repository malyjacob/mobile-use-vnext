# 提案：将 `notify` 入参改为必填 `title` 与 `message`、返回状态改为 `queued` 并同步 Zinc 界面展示

状态：已实现（实现提交 `706d56e`，2026-12-26）。  
[实现与验证记录](../../../verification/notify-title-message-and-queued.md)。  
基线提交：`f627e3602de2d044225a6b4fed7d80042aeacc89`（分支 `master`，`2026-12-26`）。  
适用范围：`notify` 工具的 HTTP/MCP 接入、引擎消息队列与持久化、`/v1/control/sync` 消息投递、控制 App 的本地存储与四个消息展示面（顶部横幅、系统通知、消息中心列表/详情、首页消息入口卡片），以及对应的 MCP 指引、文档、测试与评测桩。  
影响范围：`internal/protocol/`、`internal/engine/`、`internal/store/`、`internal/client/`、`internal/httpapi/`、`internal/mcp/`、`scripts/mcp-probe/`、`android-control/`（Java + XML + Web React/CSS + 单测）、`release/versions.json` 及版本生成文件、`docs/`、`skills/mobile-use/SKILL.md`、`eval/`。  
契约（`/api/*` 字段与 `contract_version`）：**改变**。`POST /api/notify` 入参由 `{text}` 改为必填 `{title, message}`（移除 `text`）；成功响应 `notification.state` 由 `"pending"` 改为 `"queued"`；`/v1/control/sync` 响应 `messages[]` 项由 `{id, seq, text, created_at}` 改为 `{id, seq, title, message, created_at}`；`contract_version` 由 `70` 升至 `71`（`release_version` `0.96.0 → 0.97.0`，`android_version_code` `102 → 103`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/protocol/surface.go`、`internal/protocol/responses.go`、`internal/engine/notify.go`、`internal/engine/messagebox.go`、`internal/store/messages.go`、`internal/mcp/schema.go`、`android-control/.../ControlService.java`、`MessageList.java`、`MessageStore.java`、`MessageBannerOverlay.java`、`ControlBridge.java`、`android-control/web/src/{Messages,Home}.tsx`、`release/versions.json`）。

---

## 0. 摘要

[打开已确认的静态 HTML 预览](preview/index.html)（离线打开，严格沿用既有 Zinc Token，覆盖浅色/深色/跟随系统、长短消息、v1 无标题兼容与 8 秒横幅演示）。

本提案解决 `notify` 在实际 Agent 使用中的两项高频摩擦：① Agent 受通用通知 API 先验影响，频繁误传 `title`/`body` 等参数而触发 `invalid_request`；② `notify` 成功返回 `saved=true state=pending` 容易被误读为“尚未发送完成”，诱发 Agent 去轮询 `status(P)` 或重复调用 `notify`。

选定路线：将 `notify` 入参正式改为必填 `title`（1–128 码点，非全空白）与 `message`（1–4096 码点，非全空白）、无默认值、移除旧 `text`；将成功返回的 `notification.state` 由 `"pending"` 改为 `"queued"`；服务端与 App 的 `messages.json` 升级写入 `version: 2` 且加载时向下兼容 `version: 1` 历史数据；控制 App 四个消息展示面按确认的 Zinc 预览同步展示标题与正文。本提案**不改动** `invalidDecode` 的入参报错指引机制（留待后续专门的入参报错优化），不引入别名兼容，也不新增已读/送达回执通道。

---

## 1. 问题

### 1.1 现象与代价

1. **先验冲突导致高频 `invalid_request`**：调用方在调用名为 `notify` 的工具时，普遍习惯传结构化的标题+正文参数（如 `title`+`body` 或 `title`+`message`）。现行契约仅接受单键 `text` 且开启严格未知键拒绝，导致 Agent 首轮调用即返回 `422 invalid_request`，至少多耗费 1–2 轮工具调用试错，并在手机通知栏/弹窗中丢失消息主题摘要能力。
2. **`state=pending` 诱发多余轮询与重复提醒**：本系统内 `cleanup pending`、`shell_pending` 等处的 `pending` 均表示“后台尚未完成、可轮询 `status(P)` 等待终态”；而 `notify` 返回 `notify id=M1 saved=true state=pending` 实为终态，后续不会更新该 `P` 的送达进度。Agent 看到 `state=pending` 后易误以为未发送成功，进而额外调用 `status(P)`（只返回 `state=finished outcome=executed phase=saved` 且不含送达进度）或重复调用 `notify` 导致用户手机收到重复弹窗与重复通知。

### 1.2 证据链

| 路径 | 基线事实 |
| --- | --- |
| `internal/protocol/surface.go:114-117,384-404` | `NotifyRequest` 仅含 `Text`；`DecodeNotify` 仅接收非空、非 `null`、≤ `MaxTextRunes`（4096）的 `text`，经 `decodeStrict` 拒绝一切未知键（如 `title`/`message`/`body`）。 |
| `internal/protocol/encode.go:935-951`、`internal/client/client.go:432-445` | `NotifyRequest.Encode()` 仅编码 `{"text": ...}`，`Client.Notify` 发送至 `POST /api/notify`。 |
| `internal/protocol/requests.go:14,1611-1633` | `MaxTextRunes = 4096`；`decodeStrict` 启用 `json.RejectUnknownMembers(true)`，`invalidDecode` 返回固定受控文案 `"请求参数不符合工具契约"`（本提案不修改）。 |
| `internal/engine/notify.go:21-57` | `Engine.NotifyCtx` 是全引擎唯一构造 `NotificationView` 的位置，成功路径恒定返回 `Outcome=executed`、`Saved=true`、`Notification={State:"pending"}`，并调用 `finishOperation(op, OutcomeExecuted, "saved", nil)` 直接终结该 `P`。 |
| `internal/engine/messagebox.go:18-56,130-232,267-276` | `MessageVersion = 1`，`StoredMessage` 仅存 `id`/`seq`/`text`/`created_at`；`validateMessageBox` 校验 `box.Version == MessageVersion` 与 `stored.Text`；总预算 256 条 / 1 MiB，每拍投递 8 条 / 32 KiB。 |
| `internal/store/messages.go:56-63,76-85` | `Messages.Load()` 以 `RejectUnknownMembers(true)` 解码 `engine.MessageBox` 并强校验 `box.Version == engine.MessageVersion`，且 `Messages.Save()` 固定写入当前 `MessageVersion`；若直接升版不兼容 v1，覆盖安装时将报错停写。 |
| `internal/protocol/responses.go:1582-1587` | 控制同步 `AppMessage` 仅含 `id`/`seq`/`text`/`created_at`。 |
| `internal/mcp/schema.go:53,134,1308-1326` | `notify` Schema 仅声明必填 `text`；描述写 `Send text alone.` 与 `saved=true with state=pending confirms queuing only.`；`server instructions` 写 `Pending means queued.`。 |
| `internal/mcp/result_text.go:756-829` | `renderNotifyV4` 按 `notify [id=…] [saved=…] [state=…]` 渲染聚合行，直接透传 `notification.state` token，无需改变 `result v4` 语法。 |
| `android-control/.../ServiceClient.java:415-444` | 强校验 `messages[]` 中 `id`/`seq`/`text`/`created_at` 非空，字段缺失或形状错误拒绝整份同步响应。 |
| `android-control/.../MessageList.java:16-89,181-207`、`MessageStore.java:29-92,146-160` | `MessageStore.VERSION = 1`，硬校验 `version == 1` 与非空 `text`，加载失败会记 `MESSAGE_STORE_LOAD_FAILED` 并按空列表继续运行（会丢失覆盖安装前的历史消息）。 |
| `android-control/.../ControlService.java:74,988-1052` | 系统通知 `setContentTitle` 固定取 `R.string.message_notification_title`（`"Agent 消息"`），正文取 `oneLineSnippet(message.text, 200)`。 |
| `android-control/.../overlay_message_banner.xml:1-34`、`MessageBannerOverlay.java:111-192` | 横幅顶行水平并排 `[图标] [banner_title: "Agent 消息"] [banner_brand: "Mobile Use"]`，中间为 `banner_summary`（最多 4 行）；若直接将长 `title` 放入原 `banner_title` 会挤压 `Mobile Use` 或被截成半行。 |
| `android-control/.../ControlBridge.java:23,202-264` | 列表推送 `snippet`（120 码点），详情推送 `text`，复制剪贴板仅复制 `item.text`。 |
| `android-control/web/src/Messages.tsx:28-103`、`Home.tsx:653-666`、`styles.css:824-840`、`bridge/{types,mock}.ts` | 列表卡片仅两层（元信息 + 摘要）；详情仅元数据 + 纯正文；首页卡片仅单行 `{时间} · {snippet}`。 |
| `eval/mobile_use_eval/scenarios.py:245,710-720`、`eval/tests/test_{behavior,decisions,paired,transfer}.py` | 离线桩与测试构造 `notify` 传入 `{"text": ...}` 并返回 `notify saved=true state=pending`。 |

### 1.3 为什么直觉会出错

1. **直接兼容 `title`/`body`/`text` 多种别名**：违背硬约束 6（严格接入、单一规范字段名、禁止别名），会导致 `title`+`text`+`message` 混传边界复杂、Schema 模糊，与本仓库 `shell` 废除 `timeout` 统一为 `timeout_s` 的一致性原则冲突。
2. **把 `notification.state` 改成 `"sent"` 或 `"delivered"`**：违背硬约束 8（事实分层）与硬约束 14（消息边界）。`notify` 返回时消息尚未经 `/v1/control/sync` 拉取到 App，更未确认系统通知弹出或用户已读；唯有 `"queued"` 准确表达“本调用已成功将消息保存并入队，等待后台异步单向同步”。
3. **仅修改 `MessageVersion = 2` 而不做 v1 加载兼容**：按硬约束 13 与 19，手机端发布采用同签名覆盖安装并保留 App 私有数据。不兼容 v1 会导致升级后服务端未确认消息文件被判 `message_store_corrupt` 停写，且 App 消息中心所有既有历史消息被清空。
4. **允许 `title` 缺省或为空字符串进入新请求**：让 Agent 省略 `title` 会削弱结构化标题收益且引入隐式默认值。强制 `title` 与 `message` 双必填、无默认值，仅在**持久化迁移与同步线上对 v1 历史旧记录**允许 `title=""` 并在 UI 回落 `"Agent 消息"`，既保证新契约纯净，又实现无损升级。
5. **在现有 `overlay_message_banner.xml` 的 `banner_title` 原位直接替换自定义 `title`**：原顶行由 `banner_title` 与 `banner_brand`（`Mobile Use`）水平并排且右侧预留 `32dp` 给关闭按钮，长标题会挤压品牌标或仅剩半行被截断；拆为「固定来源栏 → 独立标题行（≤2 行）→ 正文摘要（≤3 行）」才稳定可读。

---

## 2. 目标与非目标

### 目标
1. `notify` 公开入参统一为两个必填、无默认值的字符串字段：`title`（非空且非全空白，1–128 码点）与 `message`（非空且非全空白，1–4096 码点）；旧键 `text` 按未知字段拒绝。
2. `notify` 成功响应的 `notification.state` 统一为 `"queued"`（JSON 与 MCP `result v4` 文本 `notify id=M… saved=true state=queued` 一致），配合清晰指引消除“误以为未发成功而轮询 `status(P)` 或重发”的行为。
3. 服务端与 App 私有消息文件升级写入 `version: 2`（含 `title` 与 `message`），且加载时无损兼容 `version: 1` 旧记录，覆盖安装不丢在途与历史消息。
4. 控制 App 四个消息展示面（顶部横幅、系统通知、消息中心列表/详情、首页两行分层入口卡片）在保持既有 Zinc 设计语言下完整呈现标题与正文，并对 v1 无标题历史记录优雅回落。
5. 完整同步文档、MCP 工具目录指纹、单测、离线 `eval` 用例，并按默认发布范围完成单 APK 构建覆盖安装、最小实机闭环与 Windows 探针替换验证。

### 非目标
- **不修改** `invalidDecode` 及各工具的 `invalid_request` 通用报错提示机制（按用户明确要求留待后续专题优化）。
- **不接受** `text`、`body` 等旧键或别名；不给 `title` 或 `message` 设置默认值。
- **不新增** App 送达回执、显示回执、已读上报或 `status(P)` 的消息送达进度查询（遵守硬约束 14）。
- **不修改** `result v4` 语法格式、会话/租约/工作位/STOP 语义、固定制品 `u2.jar` 或其余 13 个工具的入参 Schema。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 保持 `{text}` 与 `state=pending` | 零改动 | Agent 持续误传 `title`/`body` 报 `invalid_request`，且持续因 `state=pending` 轮询 `status(P)` 或重发。 |
| **R2 维持单键 `text` + 仅改 `state=queued` 与描述** | 不改入参字段，只增强描述说明仅传 `text`，并将 `pending` 改为 `queued` | 改动较小，不改 Android UI 与存储 | 与模型“通知含标题+正文”的强先验持续对抗；手机端通知栏/横幅/消息列表始终缺乏可扫读的主题标题。 |
| **R3 必填 `title` + `message` + `state=queued` + v1 兼容 + Zinc 界面适配（选定）** | 契约升版至 71，`notify` 改必填 `title`+`message`、状态改 `queued`，存储支持 v1→v2 无损读取，四处 Zinc UI 同步展示标题与正文 | 跨 Go + 控制同步 + Android Java/XML/Web + `eval` + 文档，需同步发版覆盖安装 | 仅旧客户端或未刷新工具目录的调用方若继续传 `text` 会被 `422 invalid_request` 拒绝（属预期契约切换，发版后由新 MCP 工具目录与 `contract_version=71` 保障对齐）。 |

**选择理由**：用户已明确确认选定 R3，并确认了 [preview/index.html](preview/index.html) 的 Zinc 视觉方案与首页两行分层入口卡片。`invalid_request` 报错指引优化属于全工具通用议题，留待后续独立推进。

---

## 4. 判据

### 4.1 `notify` 入参接入判据
- 仅接受顶层键集合 `{"title", "message"}`，拒绝未知键（含旧键 `text`、`body`）、重复键、大小写变体、尾随 JSON 值、显式 `null` 与非字符串类型（沿用 `decodeStrict` + `invalidDecode`，不改变 `invalidDecode` 文案）。
- `title`：必填，非空、非全空白（`strings.TrimSpace(title) != ""`），Unicode 码点数 `1 ≤ runeCount ≤ 128`（新增常量 `protocol.MaxNotifyTitleRunes = 128`）。超长返回 `422 invalid_request` 并附 `details.limit = 128`（沿用既有白名单键 `limit`）。
- `message`：必填，非空、非全空白（`strings.TrimSpace(message) != ""`），Unicode 码点数 `1 ≤ runeCount ≤ 4096`（复用 `protocol.MaxTextRunes = 4096`）。超长返回 `422 invalid_request` 并附 `details.limit = 4096`。
- `POST /api/notify` 请求体字节上限维持 `16 KiB`（全中文 BMP 3 字节字符下 `128 + 4096` 码点约 `12.4 KiB`，仍在预算内；若含大量 4 字节补充平面字符或 JSON 转义触及 `16 KiB` 外层字节上限，由 `internal/httpapi/server.go` 的 `readBodyCtx` 返回 `422 invalid_request`）。
- `Engine.NotifyCtx` 入口同步执行相同的非空、非全空白与码点上限校验（防 Go 进程内直调绕过 HTTP 解码）。
- `title` 与 `message` 的原文保留（不做服务端静默改写/裁剪）；两字段均严禁写入任何日志、错误正文、恢复账本或发布清单。

### 4.2 `notify` 响应与重放判据
- 首次成功入队返回：`operation_id`、`outcome="executed"`、`message_id="M<seq>"`、`saved=true`、`notification={"state":"queued"}`。
- MCP `text`/`both` 模式投影为：
  ```text
  result v4 ok op=P…
  notify id=M… saved=true state=queued
  end result
  ```
- 重复 `P` 保持幂等：仅首次调用保存并入队一条消息，后续同 `P` 重放 `operation_state="finished"`、`outcome="executed"`，不重复入队。
- `notify` 仍不要求会话、不续租、不附 `session`/`cleanup`、不写 `last_work`，独立于控制 App 在线或通知开关状态。

### 4.3 存储与控制同步兼容判据
- **服务端 `messages.json`**：
  - 写入格式升级为 `version: 2`，每条记录为 `{id, seq, title, message, created_at}`。
  - `store.Messages.Load()` 按顶层 `version` 分派加载：接受 `version: 1`（严格解出 `{id, seq, text, created_at}`，迁移为 `Title: ""`、`Message: text`，并将返回给 `engine` 的 `MessageBox.Version` 归一化为 `MessageVersion (2)`）与 `version: 2`（严格解出 `{id, seq, title, message, created_at}`，禁止 `text` 键）。
  - `validateMessageBox` 校验：`box.Version == MessageVersion (2)`、`id` 合法唯一、`seq ∈ [1, next_seq]`、`created_at` 非零、`Message != ""` 且 `≤ 4096` 码点（不以 `TrimSpace` 否定旧 v1 可能残留的纯空白 `text`）、`Title` 满足 `Title == "" || (strings.TrimSpace(Title) != "" && runeCount(Title) <= 128)`；总条数 `≤ 256`，总 UTF-8 字节数 `sum(len(Title) + len(Message)) ≤ 1 MiB`。
  - 淘汰与投递预算均按 `len(Title) + len(Message)` UTF-8 字节计数（队列上限 256 条 / 1 MiB，每拍投递上限 8 条 / 32 KiB）。
- **`/v1/control/sync` 响应 `messages[]`**：
  - 契约 `71` 下每项固定为 `{id, seq, title, message, created_at}`。
  - `ServiceClient.message()` 要求 `id`/`seq`/`created_at` 合法、`message` 为非空 JSON 字符串、`title` 为非 `null` JSON 字符串（允许 `""` 以承接服务侧尚未确认的 v1 迁移消息，非空时亦要求类型严格为字符串，须使用 `opt(key) instanceof String` 或纯 Java 严格解码器校验，禁止 `org.json.JSONObject.getString()` 隐式强转数字/布尔/`null`）；任意字段缺失或类型非法拒绝整份同步响应。
- **App `files/messages.json`**：
  - 写入格式升级为 `VERSION = 2`，每条记录为 `{id, seq, title, message, created_at, read, received_at}`。
  - 将 v1/v2 文件编解码与字段校验抽离至纯 Java 类 `MessageStoreCodec`（复用既有纯 Java `UpdateJson.java` 与 `SelfDeployConfigDocument.quote`，不依赖 `android.*` 与 `org.json`，可直接纳入 `android-control/test.ps1` 纯 JVM 单测）。
  - `MessageStore.load()` 经 `MessageStoreCodec` 接受 `version == 1`（严格读取非空字符串 `text` 映射为 `title = ""`、`message = text`）与 `version == 2`（严格读取字符串 `title` 与非空字符串 `message`，拒绝 v2 条目夹带旧键 `text` 及非字符串类型）；校验 `sum(utf8(title) + utf8(message)) ≤ 1 MiB`。
  - `MessageList` 内存合并、去重与淘汰按 `utf8Length(title) + utf8Length(message)` 计入 `MAX_TEXT_BYTES`（1 MiB）；单条超限直接忽略，同 ID 保留首次记录且已读不回退。

### 4.4 控制 App 四处 Zinc 界面呈现判据（对齐 [preview/index.html](preview/index.html)）
统一标题规整与回落辅助：`displayTitle = oneLineSnippet(title, 128)`，若非空则使用之，否则（仅可能来自 v1 历史无标题记录）在需要标题占位处回落 `R.string.message_notification_title`（`"Agent 消息"`）。

| 展示面 | 新消息（有 `title`） | v1 历史消息（`title == ""`） | 样式与交互约束 |
| --- | --- | --- | --- |
| **主屏顶部消息弹窗** | 来源栏固定 `[图标] Mobile Use`；中间依次为加粗 `title`（最多 2 行省略）+ `message` 折叠摘要（最多 3 行省略）；底行 `查看全文 ›` | 来源栏不变；标题位回落 `"Agent 消息"`；正文位显示 `message` 折叠摘要 | 沿用 `OverlayPalette` 浅/深 Zinc 令牌；来源栏右侧保留关闭按钮安全区不被长标题挤压；8 秒倒计时、点击进详情、×/上滑收起与避让逻辑不变 |
| **Android 系统通知** | `setContentTitle(oneLine(title, 128))`；`setContentText` / `BigTextStyle` 显示 `oneLine(message, 200)` | `setContentTitle("Agent 消息")`；正文同左 | 频道 ID、点击 Intent、私有可见性与静默跳过无权限逻辑不变 |
| **消息中心列表（`/messages`）** | 独立 `.card.message-row` 卡片（未读带 `--blue-border` 与蓝点）：元信息行 → 加粗 `.message-title`（≤2 行省略）→ 次色 `.message-snippet`（`message` 120 码点单行摘要，≤2 行省略） | 标题位显示 `"Agent 消息"`，摘要位显示原消息摘要 | 保持既有 Zinc 卡片、筛选分段与弹窗总开关；已读/未读视觉层级清晰 |
| **消息详情页（`/messages/:id`）** | 元数据卡片下方的正文卡片顶部展示 `.detail-title`（带 `1px solid var(--border)` 底线），下方 `.detail-body` 展示 `message` 原文（保留换行） | 隐藏 `.detail-title`，仅展示正文卡片（不生造假标题） | 「复制全文」：有标题时复制 `title + "\n\n" + message` 并提示 `"已复制标题与正文"`，无标题时仅复制 `message` 并提示 `"已复制消息全文"`，均附 `EXTRA_IS_SENSITIVE` |
| **首页消息入口卡片（`/`）** | 两行分层：首行左侧加粗单行截断 `title` + 右侧右对齐 `shortTime`；次行次色单行截断 `message` 摘要 | 仅展示首行 `snippet`（单行截断）+ 右侧右对齐 `shortTime`，不重复写 `"Agent 消息"` | 沿用 `.card.message-entry` 与未读蓝胶囊徽标；保留 `total === 0`（`"暂时没有 Agent 消息"`）空态与 `!latest`（`"正在读取消息摘要…"`）加载态 |

---

## 5. 算法

### 5.1 `notify` 写入、同步与 v1 迁移流

```text
POST /api/notify {title, message}
  ├─ protocol.DecodeNotify(body)
  │    ├─ decodeStrict(body, &presence, &wire)  // 拒未知键(含 text/body)、重复键、非对象
  │    ├─ 校验 title 非缺失/非 null/非全空白/1..128 码点
  │    └─ 校验 message 非缺失/非 null/非全空白/1..4096 码点
  ├─ Engine.NotifyCtx(ctx, agent, P, req)
  │    ├─ registerDetachedOperationCtx(ctx, P, agent, "notify")
  │    │    └─ duplicate != nil → 返回既有终态视图，不重复保存
  │    ├─ 二次防御校验 title/message 非全空白及码点上限
  │    ├─ storeMessage(title, message, now)
  │    │    ├─ 分配 M<++nextMessage>
  │    │    ├─ messageBytes += len(title) + len(message)
  │    │    └─ 超 256 条或 1 MiB 时从队首淘汰并扣减 len(old.Title)+len(old.Message)
  │    ├─ persistMessages()  // 状态锁外同步串行原子写 version=2
  │    ├─ finishOperation(op, "executed", "saved", nil)
  │    ├─ eventlog: notify.saved(operation_id, count, bytes)  // 绝不含 title/message
  │    └─ 返回 {operation_id, outcome:"executed", message_id, saved:true, notification:{state:"queued"}}

服务启动 loadMessages():
  ├─ 读取 <state_dir>/messages.json
  ├─ version == 1 → 严格解码 legacyMessageBoxV1，将 text 迁入 Message、Title 置 ""，并归一化 Version = MessageVersion (2)
  ├─ version == 2 → 严格解码 MessageBox v2（禁含 text 字段）
  └─ validateMessageBox() → 要求 Version==2、Title=="" 或非全空白 ≤128 码点、Message!="" 且 ≤4096 码点

控制同步 /v1/control/sync (contract_version=71):
  ├─ deliveryMessagesLocked() 按 8 条 / 32 KiB（len(title)+len(message)）切批输出 AppMessage
  ├─ App ServiceClient.message() 解析 {id, seq, title, message, created_at}（允许 title==""）
  ├─ App MessageList.merge() 按 id 去重、按 utf8(title)+utf8(message) 计预算合并
  ├─ App MessageStore.persist() 原子写入 version=2
  └─ 持久化成功且仍在列表中 → 登记 message_acks + 触发 notifyMessage(item) + banner.offer(item.id)
```

### 5.2 失败与边界行为
- **校验失败（缺字段、未知键 `text`/`body`、显式 `null`、纯空白、超长）**：在入队前返回 `422 invalid_request`（MCP 为 `isError=true`），不消费或创建消息记录。
- **v1 文件损坏或含未知键**：服务端按既有语义停写 `messageStore`（记 `message.store_disabled`）并保留运行期内存队列；App 记 `MESSAGE_STORE_LOAD_FAILED` 并以空列表运行，不阻断控制同步或 STOP。
- **App `messages.json` 写盘失败**：延续既有 `MessageBannerLogic.flush` 策略，不登记 ACK、不触发通知和横幅，待后续同步重试。
- **MCP 调用取消**：`notify` 无会话，取消时按既有适配器行为不发送 `end`，保留已有服务结果或返回 `call_cancelled`（`recovery: status(P)`）。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `release/versions.json` + 版本生成文件（`scripts/generate-version.ps1`） | `release_version` `0.96.0 → 0.97.0`、`contract_version` `70 → 71`、`android_version_code` `102 → 103`，重新生成 Go/Java/XML 版本常量。 |
| `internal/protocol/requests.go`、`surface.go`、`encode.go`、`responses.go` | 新增 `MaxNotifyTitleRunes = 128`；`NotifyRequest` 改为 `{Title, Message string}`；更新 `DecodeNotify`（必填非全空白 + 长度检查，保留 `invalidDecode` 不变）与 `NotifyRequest.Encode()`（与 `DecodeNotify` 对齐校验非全空白与码点上限）；`AppMessage` 改为 `{ID, Seq, Title, Message, CreatedAt}`。 |
| `internal/engine/notify.go`、`messagebox.go` | `NotifyCtx` 校验并传入 `req.Title, req.Message`，返回 `NotificationView{State: "queued"}`；`MessageVersion = 2`、`LegacyMessageVersion = 1`，`messageState`/`StoredMessage` 改为 `Title`+`Message`，字节预算与投递预算按 `len(Title)+len(Message)` 计算，`validateMessageBox` 要求 `Version == 2`、允许迁移记录 `Title == ""`（非空时拒纯空白且 ≤128 码点）、`Message != ""` 且 ≤4096 码点。 |
| `internal/store/messages.go` | `Load()` 按顶层 `version` 分派严格解码 `v1`（`text` → `Title:""`, `Message:text`，并归一化 `Version = engine.MessageVersion`）与 `v2`（`title`+`message`，禁含 `text`），`Save()` 始终写 `version: 2`。 |
| `internal/mcp/schema.go`、`server.go` | 更新 `notify` Schema 为必填 `title`（`minLength:1, maxLength:128`）与 `message`（`minLength:1, maxLength:4096`）、无 `default`、`additionalProperties:false`；更新 `notify` description 与 `callerGuide` 中的 `state=queued` / `title`+`message` 说明；`server.go` 透传 `Title`/`Message`。 |
| `internal/httpapi/admission_test.go`、`internal/client/client_test.go`、`internal/protocol/*_test.go`、`internal/engine/*_test.go`、`internal/store/messages_test.go`、`internal/mcp/{schema_test,schema_slimming_test,discovery_test,skill_test,server_test,result_recovery_test,result_text_v4_test}.go`、`scripts/mcp-probe/result_modes_test.go` | 同步所有 `notify` / `AppMessage` / `messages.json` 测试用例，以及 `schema_slimming_test.go`（`notify` 基线哈希）、`discovery_test.go`（`TestDiscoveryContent` 摘要）、`skill_test.go`（`SKILL.md` 摘要与 `queued` 断言/反例）、`schema_test.go`（description 断言与反例）、`result_recovery_test.go`；补齐 v1 兼容、空白拒绝、超长拒绝、`state=queued` 与反向对照用例。 |
| `android-control/.../ServiceClient.java`、`ControlService.java`、`MessageList.java`、`MessageStore.java`、新增 `MessageStoreCodec.java` | 新增纯 Java `MessageStoreCodec`（复用 `UpdateJson.java` 与 `SelfDeployConfigDocument.quote`）负责 `messages.json` v1/v2 严格编解码及同步消息字段规则校验；`ServiceClient.message()` 改解 `title`+`message` 并以 `opt(key) instanceof String` 严格校型；`MessageList.Item` 增 `title`+`message` 并更新字节计数；`MessageStore` 经 `MessageStoreCodec` 写 `version=2`、读兼容 `version=1`；`ControlService.notifyMessage` 用 `title`（空回落 `"Agent 消息"`）作通知标题、`message` 作通知正文。 |
| `android-control/.../overlay_message_banner.xml`、`MessageBannerOverlay.java`、`strings.xml` | 按确认的 Zinc 预览调整横幅布局（来源栏 `[图标] Mobile Use` → 标题行 ≤2 行 → 摘要行 ≤3 行 → `查看全文 ›`）；`MessageBannerOverlay` 绑定 `title`（空回落 `"Agent 消息"`）与 `message` 摘要，着色调整为 `banner_title` 用 `colors.primaryText`、`banner_summary` 改用 `colors.secondaryText`、`banner_brand` 用 `colors.mutedText`。 |
| `android-control/.../ControlBridge.java`、`android-control/web/src/{Messages.tsx,Home.tsx,styles.css,bridge/types.ts,bridge/mock.ts,tests/App.test.tsx}` | 桥接在列表项增加 `title`、详情增加 `title` 与 `message`（移除旧 `text`）；复制全文有标题时拼 `title + "\n\n" + message` 并提示 `"已复制标题与正文"`（无标题提示 `"已复制消息全文"`，同步 `bridge/mock.ts`）；Web UI 按预览落地列表三层、详情标题栏、首页两行分层入口卡片（保留空态/加载态与时间右对齐），更新并跑通 Vitest + 重新构建内置 Web 静态资源。 |
| `android-control/test.ps1`、`android-control/tests/.../{MessageListTest,MessageBannerLogicTest}.java`、新增 `MessageStoreCodecTest.java` | 更新消息构造，在 `android-control/test.ps1` 注册并运行 `MessageStoreCodecTest`，在纯 JVM 环境下覆盖 `title+message` 字节预算、v1/v2 编解码兼容、v2 拒绝 `text` 键与非字符串类型、同步消息字段校验及空 `title` 回落。 |
| `eval/mobile_use_eval/scenarios.py`、`eval/tests/test_{behavior,decisions,paired,transfer}.py` | 同步离线桩与测试的 `notify` 参数 `{title, message}` 与返回 `state=queued`；`scenarios.py` 对 `notify` 断言按 `args["title"] + "\n" + args["message"]` 统一检查（且要求两键均存在）。 |
| `docs/{interface,mcp,control-protocol,architecture,phone-operations,runbook,release,client,integration,quickstart,maintenance-evidence,benchmark}.md`、`skills/mobile-use/SKILL.md` | 同步契约 `71` / 发行号 `0.97.0` / `versionCode 103` / 新工具目录指纹、`notify` 入参/出参、同步字段、存储边界与 App 展示说明。 |

### 6.2 配置与取值

| 参数 / 常量 | 值 | 依据与校验 |
| --- | --- | --- |
| `protocol.MaxNotifyTitleRunes` | `128` 码点 | 足以容纳完整中文/英文主题句，同时匹配系统通知单行与横幅两行截断宽度，不挤占 16 KiB 请求预算；不可由调用方覆盖。 |
| `protocol.MaxTextRunes`（用于 `message`） | `4096` 码点 | 沿用既有正文上限。 |
| 服务端与 App 消息队列上限 | `256` 条 / `1 MiB` | 沿用既有上限，字节口径统一为 `utf8(title) + utf8(message)`。 |
| 控制同步单批上限 | `8` 条 / `32 KiB` | 沿用既有上限，字节口径统一为 `utf8(title) + utf8(message)`。 |
| Android 通知截断上限 | 标题 `128` 码点 / 正文 `200` 码点 | 与 `MAX_NOTIFICATION_CODE_POINTS` 保持一致。 |
| Android 列表摘要截断上限 | `120` 码点 | 沿用 `SNIPPET_CODE_POINTS = 120`。 |
| 消息文件格式版本 | 写 `version: 2`，读兼容 `1` 与 `2` | 保护覆盖安装后的在途队列与 App 历史消息。 |

### 6.3 日志与可观测性

- 复用既有白名单事件 `notify.saved`（`operation_id`、`count`、`bytes`，其中 `bytes` 现为全部队列消息的 `title + message` UTF-8 字节总和），`message.store_disabled` / `message.store_failed` / `message.store_recovered` 保持不变。
- `DiagnosticLog` 仍只记录 `MESSAGE_STORE_LOAD_FAILED` 受控码。
- **硬约束重申**：`title` 与 `message` 均视为用户消息内容，绝不写入 `eventlog`、`DiagnosticLog`、错误消息、`error.details`、恢复账本或发布清单。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 硬约束 1（唯一权威） | 不变；`notify` 仍由 `internal/engine` 唯一入队与持久化。 |
| 硬约束 2（STOP 不等待） | 不变；`notify` 与消息存储独立于会话和 STOP 链路。 |
| 硬约束 6（严格接入） | 保持；`title` 与 `message` 均必填、无默认值、无别名，旧 `text` 被 `decodeStrict` 严格拒绝。 |
| 硬约束 8（事实分层） | 加强；`state="queued"` 比 `"pending"` 更准确地表达“已入队、未证实送达/已读且无需轮询”。 |
| 硬约束 10 & 14（日志与消息边界） | 保持并覆盖新字段：`title` 与 `message` 均只走控制同步与 App 私有存储，不进入日志/错误/账本/清单，不上报已读。 |
| 硬约束 13（单一版本源） | 遵守；仅在 `release/versions.json` 升版 `0.97.0 / 71 / 103`，由脚本同步常量并核验发布清单。 |

### 6.5 契约与文档影响

- **契约变化**：`contract_version` `70 → 71`，工具目录指纹随之更新（`notify` Schema 与描述变更，其余 13 工具 Schema 结构不变）。
- **需同步的正式文档**（实现提交前须通过独立只读文档审计）：
  - `docs/interface.md`（§12 `POST /api/notify` 入参示例、校验边界与 `state="queued"`，及契约号说明）；
  - `docs/mcp.md`（契约 `71`、`notify` 规则与文本投影说明）；
  - `docs/control-protocol.md`（`messages[]` 示例与字段说明、四个展示面含标题说明）；
  - `docs/architecture.md`（消息字节预算与 `title`/`message` 边界表述）；
  - `docs/phone-operations.md`、`docs/runbook.md`（`messages.json` 版本/兼容及 `notify` 语义说明）；
  - `docs/release.md`（发行号 `0.97.0`、契约 `71`、`versionCode 103` 与新 `scripts/toolcatalog` 指纹）；
  - `docs/client.md`、`docs/integration.md`、`docs/quickstart.md`、`docs/maintenance-evidence.md`、`docs/benchmark.md`（同步契约号 `70 → 71` 及 `benchmark.md` 发行版本号 `0.96.0 → 0.97.0`）；
  - `skills/mobile-use/SKILL.md`（将 `pending` 同步为 `queued` 并明确 `title`+`message`）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么
1. **顺应 Agent 调用直觉**：`notify(title, message)` 贴合模型对通知工具的自然预期，显著降低首次调用误传 `title` 触发 `invalid_request` 的概率。
2. **消除 `state=pending` 引起的轮询与重发**：返回 `notify id=M… saved=true state=queued` 明确传达入队已结束，避免 Agent 误查 `status(P)` 或二次补发重复消息。
3. **提升手机端可读性**：系统通知、顶部弹窗、首页入口卡片与消息中心均可一眼扫读主题标题，且覆盖安装平滑保留历史 v1 消息。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 极少数模型仍传 `body` 替代 `message` 或传旧字段 `text` 时，报错信息仍较笼统 | 本提案按约定不修改 `invalidDecode` 的全局报错细节（仍返回 `"请求参数不符合工具契约"`）；具体字段级报错提示留待后续专题优化。 |
| 无法向 Agent 确认手机是否已亮屏弹窗、系统通知是否被拦截或用户是否已读 | 受硬约束 14（消息边界）约束，控制 App 不回传显示或已读状态，`state=queued` 仍只代表服务端已入队。 |
| 历史 v1 迁移消息没有真实自定义标题 | 旧存储中只保存了单段 `text`，升级后只能保留 `title=""` 并在弹窗/通知/列表位回落 `"Agent 消息"`，无法凭空拆分旧正文作为标题。 |
| 未重启或未刷新工具目录的外部 Agent 宿主继续按旧 Schema 传 `text` | 宿主侧工具目录缓存与重连属宿主生命周期，由用户按发布责任边界自行刷新/重连。 |

### 7.3 成本
- **运行期**：每次 `notify` 仅增加一次 `title` 字符串空白/码点校验（微秒级），单条消息增加最多 128 码点存储与同步传输，受原有 `16 KiB` 请求上限、`32 KiB` 每拍同步上限与 `1 MiB` 总队列上限严格约束。
- **发现体积**：MCP `notify` Schema 增加一个 `title` 属性（约 +180 字节 UTF-8），工具总数仍为 14，无额外网络往返。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `protocol`: `DecodeNotify` 合法 `{title, message}`、缺 `title`、缺 `message`、空串、纯空白（`"   \n\t"`）、显式 `null`、旧键 `text`、额外键 `body`、`title` 128/129 码点、`message` 4096/4097 码点 | 合法通过；所有非法与边界超限均返回 `422 invalid_request`，超长携带对应 `details.limit`。 |
| `protocol`: `NotifyRequest.Encode()` 与 `DecodeNotify` 往返 | 编码含 `title` 与 `message` 且无损往返。 |
| `engine`: `Notify` 成功路径、重复 `P` 幂等、纯空白/超长拒绝、独立于 App 状态、日志绝不含 `title` 或 `message` 原文 | 成功返回 `outcome=executed`、`saved=true`、`notification.state="queued"`；重复 `P` 仅存 1 条；日志白名单校验通过。 |
| `engine` & `store`: v1 `messages.json` 升级加载 + v2 写回 + 重启再加载 + 字节/条数淘汰（含 `len(title)+len(message)`） | v1 旧文件加载成功且 `Title=""`/`Message=oldText`，随后新消息以 `version: 2` 写回，重启后 v1 迁移项与 v2 新项均完整恢复；v2 文件中夹带 `text` 键被拒绝。 |
| **反向对照 1（状态值）**：若将引擎返回值改回 `state="pending"` | `engine`、`mcp`、`eval` 新增断言必须失败。 |
| **反向对照 2（v1 兼容）**：若去掉 `store.Messages.Load` 或纯 Java `MessageStoreCodec.decode` 的 `version == 1` 分支 | 加载真实 v1 样本文件的 Go 与 JVM 单测必须失败。 |
| **反向对照 3（旧键拒绝）**：若 `DecodeNotify` 仍接纳 `text` 键 | 传 `{"text":"hi"}` 或 `{"title":"t","message":"m","text":"x"}` 的单测必须失败。 |
| `mcp`: `schema_test.go`、`schema_slimming_test.go`、`discovery_test.go`、`server_test.go`、`result_recovery_test.go`、`result_text_v4_test.go`、`skill_test.go` | `notify` Schema 含必填 `title`/`message`、无 `default`；其余 13 工具 Schema 哈希未漂移；`result v4` 渲染 `notify id=M… saved=true state=queued`；description、发现摘要与 Skill 同步通过。 |
| `android-control` 纯 JVM 单测（`android-control/test.ps1`）：`MessageListTest`、`MessageBannerLogicTest`、`MessageStoreCodecTest` | 验证 `title+message` 合并、字节预算含 `title`、v1/v2 存储编解码迁移、v2 拒绝 `text` 与非字符串类型、同步消息校验及空 `title` 回落。 |
| `android-control/web` Vitest（`App.test.tsx`） | 列表三层渲染（含 v1 回落 `"Agent 消息"`）、详情有标题展示与无标题隐藏、首页两行分层卡片渲染与点击交互全部通过。 |
| `eval` 离线测试（`pytest`） | 同步后的 `notify(title, message)` 与 `state=queued` 离线用例全部通过。 |
| 全量 Go 回归（主代理亲自执行） | `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` 全部通过；`GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` 通过。 |

### 8.2 实机/系统级（按默认发布交付范围，主代理亲自执行）

1. **构建与清单核验**：在干净实现提交上运行 `scripts/build-release.ps1` 构建签名 APK，并用 `scripts/verify-manifest.ps1` 核验 `build/release/manifest.json`（版本号 `0.97.0`、契约 `71`、`versionCode 103`、SHA-256、签名证书与新工具目录指纹）。
2. **手机单 APK 覆盖安装**：确认目标测试机及 ADB 转发归属，使用同签名覆盖安装（保留 App 私有数据，不卸载、不清库），启动控制 App 并确认 `/health` 返回 `0.97.0` / 契约 `71`，同时调用 `POST /api/status {}` 核对服务状态与账本就绪。
3. **最小实机闭环**：
   - 使用按规则读取的对应设备测试密钥，经手机 HTTP API / HTTP MCP 调用 `notify`：
     - 传旧参数 `{"text":"legacy"}` → 返回 `422 invalid_request`；
     - 传合法 `{"title":"实机验证标题","message":"实机验证正文"}` → 返回 `outcome=executed`、`saved=true`、`notification.state="queued"`（MCP 文本为 `notify id=M… saved=true state=queued`）；
   - 核实控制 App 收到同步并确认（服务端队列释放），并确认手机端顶部弹窗/系统通知/消息中心/首页卡片正常展示新标题与正文，且覆盖安装前若已有旧消息记录未丢失。
4. **Windows 探针替换与独立验证**：同一源码提交运行 `./scripts/build-host-tools.ps1` 构建并替换 Windows 主机 `build/mcp-probe.exe`，运行 `./scripts/build-host-tools.ps1 -VerifyOnly` 核验主机清单后，以新探针经 `adb forward` 转发手机服务端口（18880）与 HTTP MCP 端口（18882）独立验证手机 HTTP MCP（目录指纹、14 工具 Schema 与基本闭环 `PASS`）。
5. **责任边界**：外部依赖 Agent 宿主（如 IDE / RikkaHub）的 MCP 重连与工具目录刷新由用户自行处理，独立于本次发布验收；测试结束后删除仓库外临时探针配置。

### 8.3 记录
实施与验证完成后写入 `maintenance/verification/notify-title-message-and-queued.md`，分栏记录已实现、已单测与已实测结果，区分磁盘替换、独立探针验证与依赖方切换边界。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| `notify` 入参设计 | 必填 `title`（1–128 码点，非全空白）与 `message`（1–4096 码点，非全空白），无默认值；移除旧 `text`。 |
| 入参报错指引 | 保持 `invalidDecode` 现状不动，留待后续专门优化。 |
| `notify` 返回状态 | `notification.state` 由 `"pending"` 改为 `"queued"`；保留 `message_id` 与 `saved=true`。 |
| 存量消息兼容 | 服务端与 App `messages.json` 写 `version: 2`，加载向下兼容 `version: 1`；v1 历史记录 `title=""`，展示层回落 `"Agent 消息"`（详情页不生造标题）。 |
| 控制 App 四处界面方案 | 采纳 [preview/index.html](preview/index.html) 的 Zinc 设计（弹窗分层、系统通知用 `title`、消息列表三层/详情顶标题、首页两行分层卡片）。 |
| 契约与发布范围 | 升版至 `0.97.0` / 契约 `71` / `versionCode 103`；执行默认三项交付（单 APK 覆盖安装、最小实机闭环、Windows `mcp-probe.exe` 替换与独立验证）。 |

### 9.2 未决

无未决项。

---

## 10. 实施顺序

1. **版本源与协议层**：更新 `release/versions.json`（`0.97.0 / 71 / 103`）并执行版本生成脚本；修改 `internal/protocol`（`NotifyRequest`、`DecodeNotify`、`Encode`、`AppMessage`、`MaxNotifyTitleRunes`）与 `internal/store/messages.go`（v1/v2 加载与 v2 写入）。
2. **引擎、客户端与 MCP 层**（可与步骤 3 部分并行）：修改 `internal/engine/{notify,messagebox}.go`、`internal/mcp/{schema,server}.go` 及全部 Go 单测与 `scripts/mcp-probe` 测试；更新 `eval/` 离线桩与测试。
3. **Android 原生与 Web 控制界面**（可与步骤 2 并行）：新增 `MessageStoreCodec.java` 与 `MessageStoreCodecTest.java` 并注册至 `android-control/test.ps1`，修改 `ServiceClient.java`、`ControlService.java`、`MessageList.java`、`MessageStore.java`、`MessageBannerOverlay.java`、`ControlBridge.java`、`overlay_message_banner.xml`、`strings.xml` 与 `android-control/web/src/`，跑通纯 JVM 单测（`android-control/test.ps1`）、Vitest 并重新构建内置 Web 资源。
4. **文档同步与独立文档审计**：同步更新 `docs/` 与 `skills/mobile-use/SKILL.md`，交独立只读文档审计 subagent 审核至 `CLEAN`。
5. **集中回归与交叉编译（主代理亲自执行）**：执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`eval` 离线测试、`generate-version -Check` 与 `linux/arm64` 交叉编译。
6. **实现提交**：提交实现与 `docs/`（提交说明注明文档审计结论）。
7. **发布构建、实机覆盖安装与独立探针验证（主代理亲自执行）**：从干净实现提交执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1`、同签名覆盖安装、`/health` 与 `POST /api/status {}` 核验、最小实机闭环、运行 `./scripts/build-host-tools.ps1` 与 `./scripts/build-host-tools.ps1 -VerifyOnly` 替换并核验 Windows `build/mcp-probe.exe` 后经双端口转发完成独立验证。
8. **归档提交**：移动本提案目录至 `maintenance/proposals/implemented/notify-title-message-and-queued/`、重写相对链接并核验无断链、补写 §11 与 `maintenance/verification/notify-title-message-and-queued.md`、更新 `maintenance/status.md` 后单独提交。

---

## 11. 实现结果

实现提交：`706d56e`。实现与验证记录：[notify-title-message-and-queued.md](../../../verification/notify-title-message-and-queued.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 单一版本源升版（`0.97.0 / 71 / 103`） | `release/versions.json`、`internal/protocol/version_generated.go`、`GeneratedVersion.java`、`strings_version.xml`、`AndroidManifest.xml` |
| `notify` 必填 `title`（1–128 码点，非全空白）与 `message`（1–4096 码点，非全空白），废除 `text`，保持 `invalidDecode` 不变 | `internal/protocol/{requests,surface,encode}.go`、`internal/engine/notify.go`、`internal/mcp/{schema,server}.go` |
| 成功响应 `notification.state="queued"`（JSON 与 `result v4` 一致） | `internal/engine/notify.go`、`internal/mcp/schema.go`、`skills/mobile-use/SKILL.md` |
| 服务端 `messages.json` v2 写入 + v1 无损兼容加载（含 Version 归一化）与 `title+message` 字节预算；控制同步 `AppMessage` 升至 `{id,seq,title,message,created_at}` | `internal/protocol/responses.go`、`internal/engine/messagebox.go`、`internal/store/messages.go` |
| Android 纯 Java `MessageStoreCodec`（v1/v2 编解码、严格校型、v2 拒 `text` 与同步消息校验）及纯 JVM 单测接入 | `android-control/.../{UpdateJson,MessageStoreCodec,MessageStore,MessageList,ServiceClient}.java`、`android-control/tests/.../{MessageStoreCodecTest,MessageListTest,MessageBannerLogicTest}.java`、`android-control/test.ps1` |
| 控制 App 四处 Zinc 展示面（分层顶部横幅、系统通知用 `title`、消息中心三层列表/详情顶标题与复制提示、首页两行分层入口卡片）及 v1 无标题回落 | `android-control/.../{ControlService,MessageBannerOverlay,ControlBridge}.java`、`overlay_message_banner.xml`、`android-control/web/src/{Messages.tsx,Home.tsx,styles.css,bridge/types.ts,bridge/mock.ts,tests/App.test.tsx}` |
| `eval` 离线桩与测试、全部 12 份正式 `docs/`（含 `docs/release.md` 新工具目录指纹 `7d6648e6…`） | `eval/mobile_use_eval/scenarios.py`、`eval/tests/test_{behavior,decisions,paired,transfer}.py`、`docs/{interface,mcp,control-protocol,architecture,phone-operations,runbook,release,client,integration,quickstart,maintenance-evidence,benchmark}.md` |
| 独立审阅、独立文档审计、全量回归与 OnePlus 实机/探针发布闭环 | 提案独立只读审阅复检 `CLEAN`；12 份 `docs/` 独立只读审计 `CLEAN`；双清单核验、OnePlus PKR110 保数据覆盖安装、HTTP/MCP `notify` 闭环及 Windows `build/mcp-probe.exe` 独立验证 `RESULT PASS` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案独立审阅 7 项发现（2 阻断 + 4 建议 + 1 组细节） | 全部采纳并在实现前修订入提案（抽离纯 Java `MessageStoreCodec`、补齐 6 份 `docs/`、修正 16 KiB UTF-8 算术说明、明确 v1 版本归一化与严格校型、微调预览与横幅摘要色），复检 `CLEAN`。 |
| 独立文档审计 2 条非阻塞润色参考（`docs/runbook.md:148-149` 既有措辞） | 未修改；文档审计已直接判定 `CLEAN`，且该两处为历史既有描述而非本次变更引入，避免为非阻塞措辞扩大改动并触发二次审计。 |
| 手机端物理屏幕肉眼/截屏核验四处 UI 展示与非 root 私有目录 `files/messages.json` 落盘直读 | 未执行；OnePlus PKR110 为非 root 设备无法经 `adb` 直读 App 私有目录，且本次实机闭环聚焦保数据覆盖安装、HTTP/MCP `notify` 新旧入参/契约边界、`state=queued` 响应与独立 `mcp-probe` 全量冒烟；v1/v2 存储编解码与 Zinc UI 渲染由 `MessageStoreCodecTest`、`MessageListTest`、Vitest 115 项（含 v1 回落、详情、复制与首页卡片用例）及 Go 单元/反向对照测试覆盖。 |
| 外部依赖 Agent 宿主配置更新、工具目录刷新与重连 | 未执行；按 `AGENTS.md` 第 19 条由用户自行处理，独立于本次发布验收。 |

---

## 附：本提案不改变的事项

- `invalidDecode` 及所有工具的 `invalid_request` 通用报错提示格式与文案；
- 除 `notify` 外的其余 13 个 MCP 工具的入参 Schema、描述与行为；
- `notify` 的无会话定位、不续租、不写 `last_work`、重复 `P` 幂等语义及单向无已读上报边界；
- `result v4` 文本外壳与 `notify [id=…] [saved=…] [state=…]` 语法规则；
- 恢复账本 `recovery-ledger.json` 格式、STOP 流程、虚拟屏/主屏会话与清理语义；
- 固定制品 `third_party/uiautomator/` 与 Shizuku 自部署通道；
- 控制 App 消息弹窗的 8 秒倒计时、上滑/关闭手势、避让策略与本机开关偏好语义。
