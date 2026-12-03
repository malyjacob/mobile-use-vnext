# 提案：向控制同步补充面向用户的受控操作摘要并重构首卡与悬浮栏展示

状态：已实现（实现提交 `921b9ab98e6f27a6a6737e806efdf0de083b17f5`，2026-12-04）。
实现与验证记录：[control-user-operation-display.md](../../verification/control-user-operation-display.md)（归档后文件位于 `maintenance/proposals/implemented/`，故链接比新建时多一层）。
基线提交：`7ab789b53299dc7cb3b6a55dcf5ade35b27c7df1`（分支 `master`，`2026-12-04`；当前提案起草于以该基线检出的隔离 worktree 分支 `codex/control-operation-display`）。
适用范围：`internal/engine` 设备/应用/命令操作投影、`POST /v1/control/sync` 响应中的 `control.work` 与新增 `control.last_work`、控制 App（`android-control`）主页第一张卡片（Hero Card）、三态悬浮面板（`StatusOverlay` `panel`）、常驻通知文案及「运行详情」抽屉联动。
影响范围：`internal/protocol/responses.go`、`internal/protocol/control_wire_test.go`、`internal/engine/`（`engine.go`、`control.go`、`operations.go`、`retirement.go`、`act.go`、`scroll.go`、`openapp.go`、`app.go`、`app_query.go`、`app_transfer.go`、`app_close.go`、`app_kill.go`、`wait_for.go`、`observe.go`、`snap.go`、`start.go`、`shell.go` 及对应测试）、`android-control/app/src/main/java/com/mobileuse/vnext/`（`ServiceClient.java`、`ControlService.java`、`ControlState.java`、`ControlTone.java`、`OverlayLogic.java`、`StatusOverlay.java`、`UiSnapshotCodec.java`、`UiSnapshotMapper.java`、新增纯 Java `ControlCopy.java` 与 `ControlWireRules.java`）、`android-control/web/src/`（`Home.tsx`、`RuntimeSheet.tsx`、`styles.css`、`bridge/types.ts`、`bridge/mock.ts`、`tests/App.test.tsx`）、`android-control/tests/com/mobileuse/vnext/`、`android-control/test.ps1`、`release/versions.json` 及生成版本文件、`README.md`、`docs/`（`control-protocol.md`、`interface.md`、`architecture.md`、`phone-operations.md`、`client.md`、`integration.md`、`runbook.md`、`release.md`）。
契约（`/api/*` 字段与 `contract_version`）：`/api/*` 请求/响应字段、严格接入校验、MCP 13 工具目录与 `result v4` 文本均不改变；仅扩展控制端心跳 `POST /v1/control/sync` 的 `control.work` 并新增 `control.last_work`。按 [发布规范](../../../docs/release.md#2-单一版本源) 共同契约号规则，须递增 `contract_version`、`release_version` 与 `android_version_code`。说明：**当前隔壁 `master` 任务已完成并推进至 `da0d3b8`（`15ffa7c` 已将版本更新为 `release_version="0.50.0"`、`contract_version=39`、`android_version_code=52`，并改动了 `internal/engine/scroll.go`、`act.go`、`README.md` 及 7 份重叠 `docs/`）。本次会话仅在隔离分支提交定稿提案，暂不开展代码实现，亦不操作分支合并；后续开工确定采用“先在本 worktree 合入最新 `master`（`da0d3b8`）对齐基线，再基于最新 `scroll` 效果语义和 `0.50.0`/`39`/`52` 继续递增版本号、完成实现并一次性跑通全量/文档审计/实机验证，最后合回 `master`”**（本工作树检出基线 `7ab789b` 为 `contract_version=38`；本提案落盘不修改版本源）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：[responses.go](../../../internal/protocol/responses.go)、[control.go](../../../internal/engine/control.go)、[operations.go](../../../internal/engine/operations.go)、[retirement.go](../../../internal/engine/retirement.go)、[act.go](../../../internal/engine/act.go)、[shell.go](../../../internal/engine/shell.go)、[ControlService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java)、[ControlState.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java)、[OverlayLogic.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayLogic.java)、[UiSnapshotCodec.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java)、[Home.tsx](../../../android-control/web/src/Home.tsx)）。

---

## 0. 摘要

当前控制 App 首页第一张卡片（Hero Card）与主屏悬浮面板存在双重展示失衡：一方面，`control.work` 仅传递 `{operation_id, kind, app_kind?, phase}`，所有 `act` 动作塌缩成“正在操作”，`app` 与 `wait_for` 缺乏对象语境，叠加 1 秒心跳盲区与动作结束即回落“阶段：空闲”，用户看不出 Agent 究竟在执行什么具体操作；另一方面，首卡与悬浮栏充斥 `控制同步已确认（ready）`、`来源 P...`、未格式化 UTC `expiresAt`、`agent · app ·` 与 `读取节点树`/`构造公开树`/`提交观察` 等偏实现端细节。

本提案选定**“R2：引擎补充面向用户的受控操作摘要 + 控制 App 首卡紧凑焦点与悬浮栏重构”**：仅在 `POST /v1/control/sync` 的 `control.work` 补充非敏感的动作类别与受控短目标（控件安全标签/角色、应用名/包名、按键、滚动/滑动方向幅度、等待条件词截断与受控长度），并在 `control.last_work` 保留当前会话最近一步已完成操作及结果，彻底消除 1 秒轮询盲区与思考间隙的空白；同时在控制 App 首卡采用“当前焦点 + 紧凑上一步”布局、保持 `260dp` 悬浮面板（主标题 + 1–2 行副文案）与现行悬浮球不变，将协议/管线技术明细收敛进「运行详情」抽屉。**明确不改变** `/api/*` 与 MCP 工具面，**绝不展示** `act(text)` 输入明文、`shell` 命令正文、受保护控件内容或原始屏幕坐标。

---

## 1. 问题

### 1.1 现象与代价

1. **首卡待命与活动间隙充斥偏实现端噪音**：
   - 待命态下，首页第一张卡片在主标题 `虚拟屏 · 待命` 下方展示 **`控制同步已确认（ready）`**，把内部心跳握手回执暴露为首屏副文案；
   - 会话活跃但 Agent 正在思考下一步（`work == null`）时，首卡主标题显示 `agent · 会话有效，当前无设备操作`，副文案拼出 `阶段：空闲 · 来源 P14_3 · 有效至 2026-12-04T03:08:00Z`，悬浮面板副文案显示 `虚拟屏 · 来源 P14_3`。内部操作号 `P...`、未格式化 UTC 截止时间与机械前缀 `agent` 占据主视野。
2. **执行期间只见引擎内部管线步骤，不见具体操作内容**：
   - 无论 Agent 执行点击、长按、输文字、滚动、滑动还是按返回/桌面键，首卡与悬浮面板一律显示 `agent · 正在操作` 与 `阶段：正在操作（采集中 / 读取节点树 / 构造公开树 / 提交观察）`，且 `act` 的 `revalidate` / `post_observation` 会落入 `未知`；
   - `app` 操作只显示 `app · 打开应用` / `app · 强制停止应用`，不告知操作的是哪个应用；
   - `wait_for` 只显示 `正在等待界面（等待条件）`，不知在等什么元素或界面稳定；
   - `shell` 全程停留在 `正在执行命令（已接纳）`，不反映准备、运行或结束阶段变化。
3. **短操作在 1 秒轮询间隙“隐身”**：
   - 控制端每 1 秒轮询一次同步接口，单次 `tap`/`snap`/`observe` 常在数百毫秒内完成。两次心跳之间动作即结束，`work` 回到 `null`，而 `lastObservedWorkSummary` 又仅放在「运行详情」底部抽屉，用户在首卡与悬浮栏上几乎看不到 Agent 刚刚做了什么、是否成功。

### 1.2 证据链

#### 通路一：引擎与控制同步投影通道
1. `ControlWork` 结构体仅含 `operation_id`、`kind`、`app_kind`、`phase` 四个字段（[responses.go:1445-1450](../../../internal/protocol/responses.go#L1445-L1450)）；`controlViewLocked` 从 `e.work` 构造 `ControlWork` 时未携带 `act` 子类型、目标标签、应用包名/名称、等待条件或滚动方向幅度，且未投影任何 `last_work`（[control.go:307-377](../../../internal/engine/control.go#L307-L377)）。
2. `Act` 获取工作位时只传入统一类别 `WorkAct`（[act.go:99](../../../internal/engine/act.go#L99)），`revalidate` 与 `post_observation` 仅调 `setOperationPhase`（[act.go:127,252](../../../internal/engine/act.go#L127)），未更新 `work.Phase`；只有 `captureAndPublish` 会把 `work.Phase` 推进为 `.capture`/`.baseline`/`.tree`/`.project`/`.image`/`.commit`（[capture.go:155,351,392,1114,1164,1251](../../../internal/engine/capture.go#L155)）。
3. `Shell` 仅在获取工作位时将 `work.Phase` 初始化为 `"admitted"`（[operations.go:322](../../../internal/engine/operations.go#L322)），后续 `run.Phase` 推进到 `"dispatch"`、`"running"`、`"terminating"` 时均未同步到 `work.Phase`（[shell.go:534,594,1002](../../../internal/engine/shell.go#L534)）。
4. `appOpen`、`appKill`、`appClaim`、`appHandoff`、`appClose` 已掌握目标包名（含 `appKill` 在 `target.task_id` 路径下通过 `freezeKillTarget` 解析包名）或任务列表，`e.appsCache` 已缓存应用展示名（[openapp.go:41](../../../internal/engine/openapp.go#L41)、[app_kill.go:52,149-171](../../../internal/engine/app_kill.go#L52)、[app_query.go:75-79](../../../internal/engine/app_query.go#L75-L79)、[app_transfer.go:199,559](../../../internal/engine/app_transfer.go#L199)、[app_close.go:38,248-285](../../../internal/engine/app_close.go#L38)），但均未写入 `workState` 或会话历史摘要。
5. `resolveObservedPoint` 在认领前已解析坐标唯一命中的公开节点（`pointUnique`，[point.go:121-212](../../../internal/engine/point.go#L121-L212)，具体 `case 1` 在 `L141-150`），`staticTapRefCheckWithOptions` 与 `resolveScrollPlan` 也已在认领前定位目标节点/容器（[tap_scope.go:2767-2831](../../../internal/engine/tap_scope.go#L2767-L2831)、[scroll.go:508-517,931-967](../../../internal/engine/scroll.go#L931-L967)）。

#### 通路二：控制 App 数据接收、文案映射与界面渲染通道
1. `ControlService` 每 1000ms 调度一次 `sendSync()`（[ControlService.java:147-157](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L147-L157)）；收到同步后仅把 `"控制同步已确认（" + state + "）"` 写入 `connectionDetail`（[ControlService.java:804](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L804)），把 `ControlState.historyWork(response.control.work)` 存为 `lastObservedWorkSummary`（[ControlService.java:791-793](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L791-L793)），但后者仅展示在底部「运行详情」抽屉第 95 行（[RuntimeSheet.tsx:95](../../../android-control/web/src/RuntimeSheet.tsx#L95)）。
2. `ControlState.primaryText()` 拼入 `agent`（默认 `"agent"`，[config.go:88](../../../cmd/device-service/config.go#L88)）与 `"app · "` 英文前缀及 `"会话有效，当前无设备操作"`（[ControlState.java:159-170,318-320](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L159-L170)）；`phaseLabel()` 把引擎相态直接译为 `"已接纳"`/`"采集中"`/`"读取节点树"`/`"构造公开树"`/`"提交观察"`（[ControlState.java:353-419](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L353-L419)）。
3. 首页第一张卡片 `Hero` 在 `subline` 直接拼接 `overlayProgress`、`来源 ${session.origin}`、`有效至 ${session.expiresAt}`（原始 UTC 字符串），并在为空时回退显示 `connection.detail`（[Home.tsx:52-90](../../../android-control/web/src/Home.tsx#L52-L90)）。
4. 悬浮面板 `StatusOverlay.renderPanel` 调用 `OverlayLogic.panelSubtitle`（[StatusOverlay.java:463-503](../../../android-control/app/src/main/java/com/mobileuse/vnext/StatusOverlay.java#L463-L503)），在空闲态输出 `虚拟屏 · 来源 P...`，在工作态输出 `阶段：...（读取节点树）`（[OverlayLogic.java:125-147](../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayLogic.java#L125-L147)）。

### 1.3 为什么直觉会出错

1. **只改控制 App 文案（不扩控制同步）无法解决“信息量不足”**：无论 WebView 与原生文案如何润色，只要 `control.work` 仍只有 `kind="act"` 和 `phase`，客户端就永远无法分辨点击、输入、滚动与按键，也无法知道目标控件、应用名或最近一次瞬间完成的动作结果。
2. **不能直接把节点树/输入框 `Value`/`act(text)` 正文/`shell` 命令直接透出到控制端**：按 [AGENTS.md](../../../AGENTS.md) 第 10 条与 [control-protocol.md:127](../../../docs/control-protocol.md#L127)，输入正文和命令正文可能包含密码、私聊或凭据；且 Android `EditText` 的公开 `Label` 在未设占位提示时可能直接等于已有 `Value`（[read.go:162-165](../../../internal/observation/read.go#L162-L165)），因此取控件标签时必须显式排除受保护节点及与 `Value` 相等的文本。
3. **不能仅靠把心跳改成 200ms 高频轮询或阻塞长轮询来“抓快操作”**：一方面频繁心跳与主线程状态发布增加耗电与锁竞争；另一方面即便抓取到 250ms 的瞬间，人眼也来不及阅读。把**当前正在做的操作**与**会话内刚完成的最近一步结果（`last_work`）**一同由引擎投影，才能在 1 秒心跳下稳定且不漏步地向用户交代刚刚发生了什么。
4. **不能把“正在准备/运行/已结束”的渲染判据拆成 Web 与悬浮窗两份规则**：现有 `ControlTone` 与 `UiSnapshotCodec` 保证色调和状态枚举唯一来源（[ControlTone.java:4-8](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlTone.java#L4-L8)）；新用户向文案同样必须由纯 Java 单一模块生成并同时服务首卡、悬浮面板与常驻通知。

---

## 2. 目标与非目标

### 目标

1. **G1（受控且面向用户的服务端操作投影）**：在不做任何额外设备 I/O、不阻塞 `/v1/control/sync` 短锁的前提下，为 `control.work` 补充动作子类型、非敏感短目标/角色、滚动/滑动方向幅度、按键、等待条件与受控摘要字段；同时新增 `control.last_work` 记录当前会话最近一次完成的操作及其结果，消除 1 秒轮询漏步与思考间隙的空白。
2. **G2（首卡“紧凑焦点”与全面降噪）**：重构控制 App 第一张卡片（`Hero`），剥离 `控制同步已确认（ready）`、`来源 P...`、未格式化 UTC `expiresAt`、`agent · app ·` 与 `读取节点树`/`构造公开树` 等实现术语；以“当前正在执行的具体操作（或运行中等待下一步）+ 紧凑上一步/最近一步结果”为核心视野。
3. **G3（悬浮栏紧凑升级与零漂移共享文案）**：保持悬浮面板 `260dp` 紧凑宽度、最多 2 行副文案与现行悬浮球样式不变；主标题直接展示具体动作/状态，副文案展示操作补充细节或上一步结果（待命态继续隐藏），并通过纯 Java 单一模块与首卡、常驻通知共用受控文案规则。
4. **G4（隐私安全与排障入口保留）**：严格不向控制同步或界面传递 `act(text)` 输入正文、`shell` 命令正文、受保护控件内容或原始屏幕坐标；原有技术字段（`operation_id`、`phase`、`origin`、`expires_at`、`connection.detail`）保留在 `Snapshot` 与「运行详情」底部抽屉中。

### 非目标

- **不改变**任何 `/api/*` 请求/响应字段、MCP 13 个工具描述或 `result v4` / `tree v5` / `inspect v3` / `shell v2` 文本格式。
- **不改做**长轮询或 WebSocket 推送控制同步（保持 1 秒非阻塞心跳与现行 6 秒失鲜模型）。
- **不改变**悬浮球（`ball`）和贴边把手（`edge_handle`）外观尺寸，不修改 `compactStatus()`、`ControlTone.tone()` / `pulse()` 与虚拟屏预览窗口文案。
- **不改变**首页第一张卡片为多条历史滚动时间线（已明确选定“紧凑焦点”，仅展示当前 + 最近 1 步；不新增本地持久化操作日志）。
- **不在第一张卡片或悬浮栏**回显未脱敏的 `operation.Text`、`shell` 命令、原始错误堆栈、内部路径或像素坐标。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| R1 仅改控制 App（不动引擎与同步协议） | 前端/Java 删除 `控制同步已确认`、`来源 P...`、UTC 时间与内部 `phase` 词，将现有 `lastObservedWorkSummary` 提至首卡空闲区 | 改动局限于 `android-control`，不改契约 | 服务端不传具体动作/目标/结果，`act` 仍只显示“正在操作”，快速点击仍被 1 秒心跳漏掉，治标不治本 |
| **R2（选定）引擎补受控操作摘要与 `last_work` + 首卡紧凑焦点 & 悬浮栏重构** | 1. Go 引擎扩充 `ControlWork` 并增加会话内 `last_work`；<br>2. Java 纯逻辑层 `ControlCopy` 与 `ControlWireRules` 统一生成用户向主标题/细节/上一步摘要并校验字段边界；<br>3. 首卡改紧凑焦点，悬浮面板主标题+1–2行副文案对齐；技术细节留存「运行详情」 | 需扩展 `/v1/control/sync` 响应结构、递增共同 `contract_version`，并同步更新 Go/Java/Web 测试、`README.md` 与 `docs/` | 对完全无文本/无 `content-desc` 的自绘图标或空白坐标点击，仍只能退回“点击按钮/点击屏幕位置”；隔壁 `master` 已合入 `da0d3b8`（`0.50.0` / `39` / `52`），后续实施先在本 worktree 合并对齐 `master` 再从新版本继续递增，可避免冲突与重复全量验证 |
| R3 在 R2 基础上改为事件长轮询推送 | 借 `e.appNotify`（[engine.go:912-917](../../../internal/engine/engine.go#L912-L917)）挂起 `/v1/control/sync` 即时推送 | 改变心跳周期、6 秒失鲜判定与 STOP/命令并发交互 | 毫秒级切换的动作人眼来不及阅读，反而制造标题闪烁；并发与测试风险高 |

**选择理由**：用户已明确选定 **R2**（首卡采用紧凑焦点，悬浮栏保持现行紧凑尺寸与 1–2 行副文案，悬浮球维持现状，非敏感对象直接展示，`act(text)` 与 `shell` 仅展示受控摘要不露明文）。若未来有排障需要查看多步时间线，可在不改变首卡的前提下单独在「运行详情」抽屉追加，与本提案互不冲突。

---

## 4. 判据

以下条目全部满足方可视为实现达标：

1. **受控同步投影边界与完整性**：
   - `ControlWork` 与 `ControlLastWork` 必须支持精确表达 `act` 的 6 种 `action`（`tap`/`long_press`/`text`/`swipe`/`scroll`/`key`）、`app` 的 7 种 `app_kind`、`wait_for` 的等待模式（`query`/`absent_query`/`both`/`stable`/`timeout`）、`observe`、`snap`、`start` 与 `shell`（区分 `shell`/`root`）；
   - 所有可选数值/布尔指针字段——`text_len`（`*int`）、`auto_submit`（`*bool`）、`command_len`（`*int`）、`timeout_sec`（`*int`）、`count`（`*int`）、`with_image`（`*bool`）、`exit_code`（`*int`）——均必须使用显式指针与 `MarshalJSONTo` 序列化，显式 `0` / `false` 不得被 `omitempty` 静默丢弃；
   - `ControlWork` 与 `ControlLastWork` 的**全部值字段**（含 `OperationID`、`Kind`、`AppKind`、`Phase`、`Action`、`Target`、`TargetRole`、`Direction`、`Amount`、`Key`、`SubmitTarget`、`Status`、`Detail`、`FinishedAt` 及全部可选数值/布尔字段的存在位与值）必须以可比值语义（如展开为 `hasX bool` + `xVal T`，**禁止**在 `controlComparable` 中直接比较 `*int`/`*bool` 指针地址）纳入 `controlComparable`（[control.go:297](../../../internal/engine/control.go#L297)），任一有效事实变化时 `control.revision` 严格递增；
   - `SyncApp` 全程仍不在状态锁内做设备 I/O、树算法或磁盘写入。
2. **隐私与防泄露不变式**：
   - `act(text)` 的输入正文（`operation.Text`）、`shell` 命令正文（`req.Command`）、`Protected=true` 节点的任何文本、`RoleInput` 上与 `Node.Value` 相等的 `Label` 以及原始像素坐标（`x, y` / `from, to`）**永远不得**进入 `ControlWork`、`ControlLastWork`、`UiSnapshot`、`StatusOverlay` 或日志；
   - 纯 Java 侧对来自服务的 `target` / `submit_target` 必须再经单行空白折叠、`DiagnosticTextRedactor.redact`（[DiagnosticTextRedactor.java:38](../../../android-control/app/src/main/java/com/mobileuse/vnext/DiagnosticTextRedactor.java#L38)）与 `<= 24`（`submit_target <= 16`）字符截断，并以纯文本节点（禁用 `dangerouslySetInnerHTML`）渲染；
   - 失鲜守卫保持不变：`!fresh` 时 `UiSnapshotCodec` 强制把输出的 `control.work`、`control.lastWork`、`lastWorkFocus`、`lastEndedSessionSummary`、`lastObservedWorkSummary` 一律置 `null`，绝不从缓存 `session`/`work`/`lastWork` 泄漏历史或活动操作内容；此时的 `heroSubline` 仅可依据 `statusKind` 返回固定受控失鲜提示（如 `stale` 态提示等待服务恢复同步）。
3. **快速动作捕获与会话隔离**：
   - 活动/启动会话期间任一有效工作级操作（`start`、`observe`、`snap`、`wait_for`、`act`、`app`、`shell`）无论耗时多久（含毫秒级动作及活动期内在工作槽/运行阶段的失败，不含失败 `Start` 抢占、并发 `device_busy` 拒绝、以及 `SessionEnded` 后才抵达的迟到静态拒绝），在操作终结或工作槽冻结时均原子写入当前会话的 `session.LastWork`；`status`、`inspect`、`diagnose`、`keepalive`、`notify` 均**不得**覆盖 `session.LastWork`；
   - 新会话启动时 `session.LastWork` 从 `null` 起算；旧会话清理完成后 `view.Session == null` 时，`view.LastWork` 必须同为 `null`（待命态不串入旧会话操作）。
4. **首卡“紧凑焦点”与去噪要求**：
   - 第一张卡片与悬浮面板主视野**不得**出现 `控制同步已确认`、`来源 P`（正常待命/运行/结束态）、原始 `UTC` 截止串（`expires_at`）、`"agent · app · "` 机械前缀以及 `"已接纳"` / `"采集中"` / `"读取节点树"` / `"构造公开树"` / `"提交观察"` 等引擎管线词（仅 `stopPending=true` 时允许在副文案保留停止同步 `序号 <N>` 供排障确认）；
   - 正常待命态（`standby`）下：虚拟屏首卡主标题 `虚拟屏 · 待命`，**隐藏副文案**（无 `控制同步已确认（ready）`）；主屏共享保留一行简短提示；
   - 活动会话空闲（`active_idle`）下：首卡主标题 `Agent 运行中 · 等待下一步`，紧凑焦点条展示最近 1 步及结果（若有 `last_work`）；执行中（`working`）主标题展示具体操作，副文案展示用户向参数/进展，紧凑焦点条展示上一步（若有）；
   - 「运行详情」抽屉与「复制摘要」仍保留完整技术字段供排障，且不改变 `UiSnapshotCodec.runtimeSummary` 排除自由文本原文（含 `target`/`submit_target`/`wait_for` 查询词）的不变式。
5. **悬浮栏与悬浮球边界**：
   - `StatusOverlay` 保持 `ball`（`48dp × 48dp`、`compactStatus()`）、`edge_handle`（`14dp × 60dp`）与 `panel`（`260dp` 宽、副文案 `maxLines="2"`）几何与交互不变；
   - `OverlayLogic.panelSubtitle` 对待命与核验态继续返回 `null`，对任何状态严格满足 `!subtitle.equals(title)`，且在活动/执行中仅呈现 1–2 行具体目标、受控摘要或上一步结果。
6. **纯 Java 唯一文案权威**：
   - `ControlCopy`（纯 Java，不依赖 `android.*`）为首卡 `primaryText`、`heroSubline`、`lastWorkFocus`、常驻通知及悬浮面板标题提供同一份受控映射，纳入 [android-control/test.ps1](../../../android-control/test.ps1) 纯 JVM 单测覆盖。

---

## 5. 算法

### 5.1 协议扩展形状：`ControlWork` 与 `ControlLastWork`

在 `POST /v1/control/sync` 的 `control` 对象中，`work` 扩展可选语义字段，`control` 新增可为 `null` 的 `last_work`：

```json
{
  "control": {
    "revision": 43,
    "availability": {"state": "ready"},
    "session": {"origin": "P4821_1", "agent": "agent", "mode": "virtual", "state": "active",
      "started_at": "...", "expires_at": "..."},
    "work": {
      "operation_id": "P4821_3",
      "kind": "act",
      "phase": "act.dispatch",
      "action": "text",
      "target": "搜索框",
      "text_len": 6,
      "auto_submit": true,
      "submit_target": "搜索"
    },
    "last_work": {
      "operation_id": "P4821_2",
      "kind": "act",
      "phase": "finished",
      "action": "tap",
      "target": "首页",
      "target_role": "button",
      "status": "succeeded",
      "finished_at": "2026-12-04T03:10:02Z"
    },
    "cleanup": null
  }
}
```

#### 字段字典与取值约束

| 字段 | 归属 | 类型 / 约束 | 说明 |
| --- | --- | --- | --- |
| `operation_id`, `kind`, `app_kind?`, `phase` | `work` & `last_work` | 原有受控字段 | 保留兼容；`act`/`shell`/`app` 补全中间 `phase` 推送（如 `act.revalidate`、`act.dispatch`、`shell.preparing`、`shell.running`） |
| `action` | 两者可选 | 闭合枚举 | `act`: `tap`/`long_press`/`text`/`swipe`/`scroll`/`key`；`wait_for`: `query`/`absent_query`/`both`/`stable`/`timeout`；`observe`: `capture`/`wait`；`shell`: `shell`/`root`；`start`: `virtual`/`primary` |
| `target` | 两者可选 | `<= 24` 字符单行 | 非敏感短对象名（见 §5.2 提取规则）；省略为空 |
| `target_role` | 两者可选 | `protocol.Role` | 仅在目标有对应节点（通常 `target` 为空或作补充）时写入 |
| `direction` | 两者可选 | `up`/`down`/`left`/`right` | `scroll` 取请求阅读方向；`swipe` 取 `To - From` 主轴方向 |
| `amount` | 两者可选 | `step`/`half`/`page`/`full` | 仅 `act(scroll)` |
| `key` | 两者可选 | `protocol.Keys` | 仅 `act(key)` |
| `text_len` | 两者可选 | `>= 0` 整数（`*int`） | 仅 `act(text)`，表示输入字符数（rune 数），允许为 `0` |
| `auto_submit` | 两者可选 | 布尔（`*bool`） | 仅 `act(text)` |
| `submit_target` | 两者可选 | `<= 16` 字符单行 | 仅 `act(text)` 且 `IsSubmitTap()` 时提交按钮的安全短标签 |
| `command_len` | 两者可选 | `>= 0` 整数（`*int`） | 仅 `shell`，表示 `Command` 字符数（rune 数，取自 `shell.go:476` `CommandRunes`），允许显式 `>= 0` 边界 |
| `timeout_sec` | 两者可选 | `> 0` 整数（`*int`） | `wait_for` 超时上限秒数 |
| `count` | 两者可选 | `> 0` 整数（`*int`） | `app(close)` 同包多窗口关闭个数 |
| `with_image` | 两者可选 | 布尔（`*bool`） | `observe`/`wait_for` 显式请求 `image=true` 时为 `true` |
| `status` | 仅 `last_work` 必填 | 闭合枚举 | `succeeded` / `partial` / `uncertain` / `cancelled` / `failed` |
| `detail` | 仅 `last_work` 可选 | 受控短码 | `effect_observed` / `effect_not_observed` / `effect_unknown` / `wait_matched` / `wait_stable` / `wait_timeout` / `shell_exited` / `shell_timeout` / `shell_cancelled` / `shell_not_started` / `shell_unknown` / 或 `protocol.Error.Code` |
| `exit_code` | 仅 `last_work` 可选 | 整数（`*int`） | 仅 `kind=shell` 且 `detail=shell_exited` 时出现（含 `0`） |
| `finished_at` | 仅 `last_work` 可选 | RFC3339 | 结束时间（供「运行详情」展示，不直出首卡） |

> 序列化约束：`text_len`、`auto_submit`、`command_len`、`timeout_sec`、`count`、`with_image`、`exit_code` 均使用指针并在显式 `MarshalJSONTo` 中仅当 `!= nil` 时输出，严禁对数值/布尔标量直接用 `omitempty` 导致 `0`/`false` 丢失。

### 5.2 引擎端安全提取与生命周期挂钩

1. **安全节点标签提取 `extractSafeNodeLabel(node *protocol.Node) string`**：
   - **受保护优先短路**：若 `node == nil || node.Context || (node.Protected != nil && *node.Protected)` → 立即返回 `""`，**严禁**再尝试祖先或子节点回退；
   - 若 `node.Role == protocol.RoleInput`：优先读取 `node.Hint`（折叠空白并截断至 `<= 24` runes）；仅当 `Hint` 为空时扫描 `node.Label`，若 `node.Value != nil` 须对比空白规整值（`normalizeLabelPart(part) != normalizeLabelPart(*node.Value)`），仅保留不等于 `*node.Value` 的非空条目再拼接（若 `node.Value == nil` 则保留非空条目），确保绝不因 Android 把输入正文回填进 `Text` 或首尾空白差异而泄露用户输入；
   - 其余角色：按 `node.Label` 顺序拼接非空词（以空格分隔，折叠换行/制表符），若仍为空则回退 `node.Hint`；清理空白并截断至 `<= 24` runes（超出补 `…`）；
   - **`act(tap/long_press/text)` 选择顺序**：
     - `UseRef=true`：对于 `act(text)` 先经过 `resolveEditableTextTarget`（[tap_scope.go:2835-2920](../../../internal/engine/tap_scope.go#L2835-L2920)）解析实际命中的 `tap.targetRef` 节点；若实际目标节点（`*protocol.Node` 的 `Protected != nil && *Protected`）或引用的 `tap.delegateRaw` / `tap.colocatedRaw`（`*device.RawNode` 的 `HasPassword && Password`）任一受密码保护，立即返回 `""` 而不消费外层包装容器文案；未受保护时先调用 `extractSafeNodeLabel(targetNode)`，仅当其结果为空时才检查 `tapPlan.bubbleAncestorRef` / `carrierRef`（同样调用 `extractSafeNodeLabel`），或检查直接非上下文子节点并**对每个子节点递归调用 `extractSafeNodeLabel(child)`**（防止容器内部受保护节点或 `RoleInput` 已有输入泄露）；若仍无文本，保留 `target_role = targetNode.Role`；
     - 坐标目标（`!UseRef`）：使用 `resolveObservedPoint` 的结果（[point.go:121-212](../../../internal/engine/point.go#L121-L212)），仅当唯一命中单节点（`point.state == pointUnique`）时按上述受保护短路与 `extractSafeNodeLabel` 取该公开节点的安全标签/角色；`pointNone` / `pointSet` 时保持 `target=""`、`target_role=""`（UI 显示“屏幕位置”，绝不输出像素坐标）；
   - **`act(text)` 提交目标**：若 `operation.IsSubmitTap()`，按 `planTextSubmitRef`（[text_submit.go:205-245](../../../internal/engine/text_submit.go#L205-L245)）查 `operation.EffectiveSubmitRef()` 节点并取 `extractSafeNodeLabel(submitNode)`（允许与上方一致的非受保护 `carrierRef`/`bubbleAncestorRef`/直接子节点递归回退），截断至 `<= 16` runes 写入 `submit_target`；
   - **`act(scroll)`**：显式保持 `target=""`、`target_role=""`，仅写入 `direction`（阅读方向）与 `amount`；
   - **`act(swipe)`**：计算 `dx = To.X - From.X`、`dy = To.Y - From.Y`；若 `abs(dy) >= abs(dx)`，则 `dy < 0` 记 `direction="up"`、`dy > 0` 记 `direction="down"`；否则 `dx < 0` 记 `direction="left"`、`dx > 0` 记 `direction="right"`（保持 `target=""`、`target_role=""`）；
   - **`shell`**：对入口 `req == nil` 做空指针保护（`req == nil` 时仅留 `kind="shell"` 直接进入错误处理）；否则仅填充 `action`（`"shell"` / `"root"`）与 `command_len`（来自 `shell.go:476` `CommandRunes`），严禁写入 `req.Command` 或任何命令片段；
   - **`app` 对象名称解析 `resolveControlAppTargetLocked(pkg string)`**：在 `e.mu` 内只读检查 `e.appsCache`（同 `e.app.InstanceID`），若能精确匹配 `entry.Package == pkg` 且 `entry.Name != ""`，取 `entry.Name`（截断至 `<= 24` runes）；否则回退 `pkg`（截断至 `<= 24` runes）。在 `appOpen` / `appKill`（含 `target.task_id` 路径下的 `freezeKillTarget`）/ `appClaim` / `appHandoff` / `appClose` 解析到包名后立即补充更新 `op.Activity` 与 `work.Activity` 并 `broadcastAppLocked()`。

2. **操作描述符初始化与终结写入 `session.LastWork` 时序**：
   ```text
   请求进入工具入口 (Start / Observe / Snap / WaitFor / Act / App / Shell)
     ├─ registerOperation -> 静态/参数准备阶段构建 op.Activity
     ├─ acquireWork / admitSnap（含 snap 锁内归属工作位路径）/ acquireWaitWork / acquireAppQueryWork:
     │    标记 op.EnteredWork = true；拷贝 op.Activity 到 work.Activity；设 work.Phase = "admitted"；broadcastAppLocked()
     ├─ 执行阶段：
     │    - Act: setWorkPhase("act.revalidate") -> dispatch 前 setWorkPhase("act.dispatch") -> captureAndPublish("act")
     │    - App: 解析到任务/包名后更新 Activity -> captureAndPublish("app.<kind>")
     │    - Shell: setWorkPhase("shell.preparing") -> ("shell.dispatch") -> ("shell.running") -> ("shell.terminating")
     │             完结/超时/撤销前将 shell termination & exit_code 写入 op.Activity
     │    - WaitFor: 保持 wait_for.poll -> wait_for.capture
     └─ 任一终结路径（在 e.mu 锁内，按 op.LastWorkRecorded 幂等写一次）：
          1. finishOperationLocked (含 normal/error/finishPartialTerminal/commitSnap/finishShellResult/finishAppOperation)
          2. freezeWorkLocked (work_deadline / retirement handover / freezeSnapLocked / freezeTextLocked)
          3. freezeShellDeadlineLocked / freezeShellNotDispatchedLocked
          4. appQueryClosed / appQueryCancelled
          → recordSessionLastWorkLocked(op, code, now)
   ```
   - **`recordSessionLastWorkLocked` 归属与隔离守卫**：
     - 仅处理 `op != nil` 且 `op.Kind` ∈ `{WorkStart, WorkObserve, WorkSnap, WorkWaitFor, WorkAct, appTool, WorkShell}`，且 `code != CodeDeviceBusy`、`e.session != nil`、`!op.LastWorkRecorded`；
     - **失败 `Start` 不抢占旧会话**：若 `op.Kind == WorkStart && op.SessionOrigin != op.ID`（即 `Start` 在 `start.go:106` 创建/绑定新会话前已被拒绝，仍挂着旧 `e.session.Origin`），直接返回，不得覆写旧会话的 `LastWork`；
     - **`app(find)` 独立路径**：`AppKindFind` 走 `registerDetachedOperation`（`op.SessionOrigin == ""`），且缓存命中直接调 `finishAppQuerySuccess` 而不占 `e.work`；因此对 `op.Kind == appTool && op.AppKind == protocol.AppKindFind`，当且仅当 `e.session.State == SessionActive` 时写入 `e.session.LastWork`（涵盖缓存命中与实时查询）；无会话、`SessionStarting` 或 `SessionEnded` 时均不写；
     - **其余绑定操作与 `SessionEnded` 窗口防护**：其余操作要求 `op.SessionOrigin == e.session.Origin`；若 `e.session.State == SessionEnded`，**仅当** `op.EnteredWork` 为真（该操作已在 `SessionEnded` 前进入工作槽/认领/执行）或 `op.Kind == WorkStart`（创建并拥有本会话的 `Start` 自身收尾）时才写入，彻底禁止 `SessionEnded` 之后或服务重启恢复期间抵达的迟到静态拒绝（如 `act.go:340` `CodeSessionEnded`）覆写已结束会话原本正确的 `LastWork`（或污染恢复出的空 `LastWork`）。
   - **严格全序的 `last_work.status` 判定规则（按 1 → 7 顺序首个命中即返回）**：
     1. `op.Outcome == OutcomePartial` → `"partial"`（先于 `CodeStopped`，确保部分写入后提交阶段被撤仍记 `"partial"`）；
     2. `op.Outcome == OutcomeUncertain` → `"uncertain"`（先于 `executed_revoked` 与 `CodeStopped`，确保 `finishShellUncertain`、`finishShellWorkDeadline`、派发后未知冻结及 `Start` 创建未知均记 `"uncertain"`）；
     3. `op.Kind == WorkShell && op.Activity.ShellTermination == "cancelled"` → `"cancelled"`（修正 `finishShellConfirmed` 对 `terminationCancelled` 一并写入 `OutcomeExecuted` 导致的误判）；
     4. `op.Outcome == OutcomeExecuted` → `"succeeded"`（覆盖正常完成、`post_observation_failed`、`executed_revoked` 与 `shell` 自然退出 `terminationExited`；遵守事实分层不变式，不因后观察失败改判为失败）；
     5. `code == CodeStopped` 或 `op.Phase` ∈ `{"cancelled", "revoked", "query_cancelled"}` → `"cancelled"`；
     6. 无 outcome 工具（`observe` / `snap` / `wait_for` / `app.find` / `app.list`）且 `code == ""`（即 `apiErr == nil`）且 `op.Phase == "finished"` → `"succeeded"`；
     7. 其余（`OutcomeNotExecuted` 或失败错误）→ `"failed"`。

### 5.3 控制端用户向文案映射规则（纯 Java `ControlCopy` + `OverlayLogic`）

所有分支均由单一纯 Java 类 `ControlCopy`（零 Android / `ServiceClient` / `ControlState` 依赖，严格遵循 `javac --release 8` 语法集，禁用 `var`/`switch` 表达式/`String.isBlank`/`List.of`）计算，供 `ControlState`（含 `primaryText()` 与直接委托其实现的 `overlayTitle()`）、`StatusOverlay`、`UiSnapshotCodec`、WebView 首卡与常驻通知共同消费：

> 优先级防踩踏规则：承袭既有安全优先序（[ControlState.java:141-147](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L141-L147)），**当 `stopPending == true` 时（哪怕后台已停止即 `statusKind == "inactive"`）**，首卡与悬浮栏主标题优先显示 `正在停止 Agent 操作`，副文案保留 `序号 <stopSeq> · ...` 与错误/重启后台继续同步提示，避免用户已按下停止键却误看到“后台服务未启动”而不知停止请求仍待同步；而 `statusKind` 枚举仍维持 `inactive` 以便首页保留底部「启动后台服务」入口（对应更新 `App.test.tsx:165-184` 的文案断言从 `'停止待同步'` 改为 `'正在停止 Agent 操作'` 并继续断言 `'序号 6'`）。

| 状态 (`statusKind`) | 首卡 & 悬浮栏主标题 (`primaryText` / `overlayTitle`) | 首卡副文案 (`heroSubline`) | 首卡紧凑焦点条 (`lastWorkFocus`) | 悬浮面板副文案 (`OverlayLogic.panelSubtitle`) |
| --- | --- | --- | --- | --- |
| `inactive`（`!stopPending`） | `后台服务未启动` | `点击底部「启动后台服务」后即可连接使用` | `null` | （后台未启动时无悬浮窗） |
| `inactive`（`stopPending=true`） | `正在停止 Agent 操作` | `stopError ? "序号 <seq> · " + stopError : "序号 <seq> · 后台未运行，重启后台后将继续同步停止"` | `null` | （后台未启动时无悬浮窗） |
| `stop_pending` | `正在停止 Agent 操作` | `stopError ? "序号 <seq> · " + stopError : "序号 <seq> · 正在通知服务停止并释放控制"` | `null` | `stopError ? "停止同步重试中" : "正在同步停止请求"` |
| `stale` | `服务连接中断` | `正在等待本机服务恢复同步，状态暂不可确认`（仅由状态推导，不读缓存） | `null` | `backgroundRunning ? "连接重试中 · 仍可点击停止" : "后台未运行"` |
| `recovering` | `正在恢复服务状态` | `正在核验当前屏幕与控制能力` | `null` | `null`（隐藏） |
| `blocked` | `暂时无法控制设备` | `原因：<受控中文原因>`（缺省引导看上方提示） | `null` | `原因：<受控中文原因>`（无原因则 `null`） |
| `standby` | `<虚拟屏\|主屏共享> · 待命` | 虚拟屏：`null`（隐藏）；主屏：`共享当前主屏，Agent 启动后将直接操作` | `null` | `null`（隐藏） |
| `starting` | `正在准备虚拟屏` / `正在准备主屏控制` | `正在创建独立虚拟屏并读取初始界面` / `正在连接主屏并读取初始界面` | `null` | `创建虚拟屏并初始化画面` / `连接主屏并初始化画面` |
| `working` | 具体用户动作（如 `正在点击「搜索」`、`正在向「搜索框」输入`、`正在向下翻页`、`正在按返回键`、`正在打开 微信`、`正在等待「首页」出现`、`正在执行受管命令`） | 用户向操作补充或阶段（如 `输入 6 字 · 将自动提交`、`Shell 权限 · 42 字符 · 运行中`、`最多等待 10 秒`、`正在确认目标`、`正在等待操作后界面稳定`） | 若 `last_work != null`：`上一步：<动作> · <结果>` | 若 `workDetailLine(work)` 非空则直接返回 `workDetailLine(work)`（即使主屏共享也不再加 `"主屏共享 · "` 前缀以免挤占 2 行空间）；否则若 `lastWork != null` 返回 `上一步：<动作> · <结果>`；否则若 `primaryMode` 返回 `主屏共享中`；最多 2 行且绝不等于主标题 |
| `active_idle` | `Agent 运行中 · 等待下一步` | 若 `last_work == null`：`会话已就绪，等待 Agent 发起操作`；否则 `null` | 若 `last_work != null`：`刚刚：<动作> · <结果>` | 若 `last_work != null`：`刚刚：<动作> · <结果>`；否则若 `sessionModeLabel` 非空则返回 `<sessionModeLabel>已就绪 · 暂无操作`，缺失/空白时回落 `会话有效 · 暂无操作` |
| `ended` | `Agent 会话已结束` | `<受控中文结束原因>` | 若 `last_work != null`：`最后操作：<动作> · <结果>` | `<受控中文结束原因>` |

**具体操作文案构造规则（`ControlCopy` 中闭合白名单映射，未知枚举回退通用中性词，绝不回显服务原始代码）**：

- **全 12 个 `protocol.Role` 受控中文映射表**：
  - `button` → `按钮`、`input` → `输入框`、`checkbox` → `复选框`、`radio` → `单选框`、`switch` → `开关`、`toggle` → `切换按钮`、`scroll` → `滚动区域`、`text` → `文本`、`image` → `图片`、`group` → `分组`、`view` → `控件`、`root` → `页面内容`；其余/未知/为空时回退 `屏幕位置`（点击/长按类）或 `控件`。
- **`act(tap / long_press)`**：动作前缀 `点击` / `长按` +（有 `target` → `「<target>」`；否则有 `target_role` → 角色中文名；否则 `屏幕位置`）。进行中加 `正在`。
- **`act(text)`**：当 `text_len == null` 时动作写 `向「<target>」输入` / `输入文字`（空指针保护，不拼字符数）；`text_len == 0` → `清空「<target>」` / `清空输入框`；`text_len > 0` → `向「<target>」输入` / `输入文字`；副文案/结果当 `text_len != null` 时附 `输入 <N> 字`（`0` 时为 `清空内容`）+（`auto_submit == true`：`submit_target` 非空时 `· 将点击「<submit_target>」提交` / `· 并提交`，`auto_submit == false` 时 `· 不提交`）。
- **`act(scroll)`**：方向（`up` 向上 / `down` 向下 / `left` 向左 / `right` 向右）+ 幅度（`step` 微调 / `half` 半屏滑动 / `page` 翻页 / `full` 整屏滚动），如 `正在向下翻页`、`向上微调`。
- **`act(swipe)`**：`向<上/下/左/右>滑动屏幕`（未知方向 → `滑动屏幕`）。
- **`act(key)`**：`BACK` 返回键、`HOME` 桌面键、`ENTER` 回车键、`DEL` 退格键、`TAB` Tab 键、`ESCAPE` 退出键、`DPAD_UP` 方向上键、`DPAD_DOWN` 方向下键、`APP_SWITCH` 切换最近任务 → `按<键名>`（`APP_SWITCH` 可直接作 `切换最近任务`）。
- **`app`**：`open` 打开 `<target|应用>`、`claim` 移入 `<target|应用窗口>` 至虚拟屏、`handoff` 交还 `<target|应用窗口>` 至主屏、`close` 依 `app_close.go:248-285` 单任务/单包名规则（`count > 1` 且有 `target` → `关闭 <target> 的 <count> 个窗口`；仅 `target` → `关闭 <target> 窗口`；无 `target` 且 `count > 1` → `关闭 <count> 个应用窗口`；均空 → `关闭应用窗口`）、`kill` 强停 `<target|应用>`、`find` 查找应用（带 `target` 时 `查找应用「<target>」`）、`list` 读取当前窗口列表。
- **`wait_for`**：`query` 等待「`<target>`」出现、`absent_query` 等待「`<target>`」消失、`both` 等待「`<target>`」等条件、`stable` 等待界面稳定、`timeout` 等待界面变化；进行中 `timeout_sec != null` 时副文案标明 `最多等待 <timeout_sec> 秒`。
- **`observe` / `snap` / `start` / `shell`**：`observe` 观察当前界面（`action=wait` 时 `等待后观察界面`；`with_image=true` 补 `并截图`）；`snap` 截取当前画面；`start` 初始化会话画面；`shell` 执行受管命令 / Root 命令（副文案标 `<Shell|Root> 权限` + 可选 `· <command_len> 字符` + `· <准备中|已派发|运行中|结束中>`）。
- **闭合 `last_work.status` 与 `detail` 中文映射表**：
  - `status`：`succeeded` → `已完成`、`partial` → `部分完成`、`uncertain` → `结果待确认`、`cancelled` → `已取消`、`failed` → `未完成`；
  - `detail`（优先于默认 `status` 展示或作受控结果后缀，未知错误码一律收敛至通用 `未完成` 而不透传原始码）：
    - 界面效果类：`effect_observed` → 滚动时 `页面已滚动` / 其余 `页面已变化`、`effect_not_observed` → 滚动时 `未见页面滚动` / 其余 `未见变化`、`effect_unknown` → `变化未确认`；
    - 等待类：`wait_matched` → `已匹配`、`wait_stable` → `界面已稳定`、`wait_timeout` → `等待超时`；
    - Shell 类：`shell_exited` → `exit_code == 0` 时 `正常结束` / 非零时 `退出码 <exit_code>` / 缺省 `已退出`、`shell_timeout` → `执行超时`、`shell_cancelled` → `已取消`、`shell_not_started` → `未启动`、`shell_unknown` → `状态未知`；
    - 常见白名单错误码收敛：`device_busy` → `设备忙，未执行`、`session_ended` → `会话已结束`、`stopped` → `已被停止`、`permission_denied` / `shizuku_unavailable` → `权限受限`、`app_not_found` → `未找到目标应用`；其余错误码一律显示 `操作失败`（或 `status` 对应中文）。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 / 模块 | 改动说明 |
| --- | --- |
| `internal/protocol/responses.go`、`internal/protocol/control_wire_test.go` | 扩展 `ControlWork`，新增 `ControlLastWork` 与 `ControlView.LastWork`；使用显式 `MarshalJSONTo` 确保 `text_len=0`、`auto_submit=false`、`command_len=0`、`with_image=false`、`exit_code=0` 及可选 `*int` 精确输出并保留向后兼容字段顺序；补充严格序列化/边界单测 |
| `internal/engine/engine.go`、`control.go`、`operations.go`、`retirement.go` | 在 `operationState`、`workState`、`sessionState` 新增 `EnteredWork`、`LastWorkRecorded`、有界 `controlActivity` 描述与 `session.LastWork`；在 `controlViewLocked` 与 `controlComparable`（值语义展开，禁止比较 `*int`/`*bool` 指针）同步投影 `Work` 与 `LastWork`；在所有 4 类操作终结/冻结路径调用 `recordSessionLastWorkLocked` |
| `internal/engine/act.go`、`scroll.go`、`openapp.go`、`app.go`、`app_query.go`、`app_transfer.go`、`app_close.go`、`app_kill.go`、`wait_for.go`、`observe.go`、`snap.go`、`start.go`、`shell.go` | 实现安全节点标签提取（`Protected` 优先短路、`resolveEditableTextTarget`/`planTextSubmitRef` 重定向检查、`RoleInput.Value` 规整去重与子节点递归）、方向/键位/应用名/长度填充；补全 `act.revalidate`、`act.dispatch`、`shell.preparing`/`dispatch`/`running`/`terminating` 等 `setWorkPhase` 推送并在 shell 终结前写入 `ShellTermination`/`ExitCode`；新增并更新引擎单测 |
| `android-control/app/src/main/java/com/mobileuse/vnext/ControlCopy.java`、`ControlWireRules.java`（新增纯 Java） | `ControlCopy` 集中实现 `WorkView`/`LastWorkView` 到用户向主标题、首卡副文案、紧凑焦点行与闭合白名单结果的映射、清洗截断与回退逻辑；`ControlWireRules` 集中实现 `work`/`last_work` 的严格数值/布尔校验（拒绝字符串强转、负值/越界）、闭合 `status` 枚举校验与身份相等比较；两者均零 `android.*`/`org.json.*`/`ServiceClient`/`ControlState` 依赖，兼容 `javac --release 8` |
| `android-control/app/src/main/java/com/mobileuse/vnext/ServiceClient.java`、`ControlService.java`、`ControlState.java`、`ControlTone.java`、`OverlayLogic.java`、`StatusOverlay.java` | 在 `ServiceClient` 将 `json.opt(...)` 读取到的原始值委托给 `ControlWireRules` 执行严格类型/边界/枚举校验，并更新 `ControlView.sameAs` 与 `Work`/`LastWork.identity`；`ControlService` 在 `work != null` 或 `lastWork != null` 时同步更新 `lastObservedWorkSummary`；`ControlState.primaryText()` 与 `overlayTitle()` 统一委托 `ControlCopy`（保持 `compactStatus()`、`ControlTone` 不变）；`OverlayLogic.panelSubtitle` 更新为动作补充/上一步摘要并严防重复主标题 |
| `android-control/app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java`、`UiSnapshotMapper.java` | 将 `heroSubline`、`lastWorkFocus`、`work` 语义字段与 `lastWork`（含 `statusLabel`/`detailLabel`/`summary`）编入 `UiSnapshot`，并在 `!fresh` 时把 `control.work`、`control.lastWork`、`lastWorkFocus`、`lastEndedSessionSummary`、`lastObservedWorkSummary` 强制序列化为 `null`（`heroSubline` 仅按 `statusKind` 计算）；`UiSnapshotCodec.runtimeSummary()` 仅输出受控枚举与数字，**显式禁止**将 `target`、`submit_target` 与 `wait_for` 查询词写入摘要 |
| `android-control/web/src/`（`bridge/types.ts`、`bridge/mock.ts`、`Home.tsx`、`RuntimeSheet.tsx`、`styles.css`、`tests/App.test.tsx`） | 第一张卡片 `Hero` 改造为紧凑焦点结构（移除 `控制同步已确认`、`来源 P...`、UTC `expiresAt`）；「运行详情」抽屉保留技术明细并补充 `lastWork` 摘要；更新全部预设与 Vitest 用例（含 `App.test.tsx:165-184` `stopPending` 文案对齐） |
| `android-control/tests/com/mobileuse/vnext/`、`android-control/test.ps1` | 新增 `ControlCopyTest.java` 与 `ControlWireRulesTest.java`，并将 `ControlCopy.java`、`ControlWireRules.java` 及两份测试接入 `test.ps1`；更新 `OverlayLogicTest.java` 与 `UiSnapshotCodecTest.java` |
| `release/versions.json` 及生成文件、`README.md`、`docs/` | 后续实施前先合入最新 `master`（`da0d3b8` 已含 `0.50.0`/`39`/`52`），在其基础上继续递增 `contract_version`、`release_version`、`android_version_code` 并运行 `scripts/generate-version.ps1`；同步修订 [README.md](../../../README.md) 与 `docs/control-protocol.md`、`docs/interface.md`、`docs/architecture.md`、`docs/phone-operations.md`、`docs/client.md`、`docs/integration.md`、`docs/runbook.md`、`docs/release.md` |

### 6.2 配置与取值

- 不新增运行期配置项或开关，不增加 `app` 请求参数；
- 截断长度常量固定于 Go 与纯 Java 两端：`MaxControlTargetRunes = 24`、`MaxControlSubmitTargetRunes = 16`（超越部分末尾加单字符 `"…"`），避免长按钮文案撑破 `260dp` 悬浮面板或首屏布局；
- 若某应用尚未在 `e.appsCache` 建立名称缓存，`resolveControlAppTargetLocked` 直接返回 `pkg`（截断至 24 runes），不触发额外 `AppList()` 设备 I/O。

### 6.3 日志与可观测性

- 严格遵守 [AGENTS.md](../../../AGENTS.md) 第 10 条日志白名单：`target`、`submit_target` 与 `wait_for` 查询词只留在内存态 `ControlView` 中供本地控制同步展示，**绝不写入** `eventlog`、恢复账本（`Ledger`）或发布清单；
- 控制同步中 `control.work` / `control.last_work` 的诊断与排障细节仍可在「运行详情」底部抽屉及 `UiSnapshotCodec.runtimeSummary()`（受控枚举形式）中读取。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（`AGENTS.md` #1） | 不变：全部操作描述与 `last_work` 仅由 `internal/engine` 在内存中生成与投影，App 不自行推断操作成败 |
| STOP 不等待（`AGENTS.md` #2） | 不变：`SyncApp` 与 `Stop` 保持无阻塞短锁；STOP 立即撤销会话并将被终止中的工作按规则投影或冻结 |
| 状态锁短小（`AGENTS.md` #5） | 不变：控件标签提取、方向计算在锁外静态/认领前阶段完成；锁内仅做有界字段拷贝与指纹比较 |
| 三态与省略（`AGENTS.md` #7） | 严格遵守：`text_len` / `auto_submit` / `command_len` / `timeout_sec` / `count` / `with_image` / `exit_code` 使用指针与 `MarshalJSONTo`，`0` 与 `false` 显式编码 |
| 事实分层（`AGENTS.md` #8） | 严格遵守：已执行但后观察失败或撤权时，`last_work.status` 保持 `"succeeded"`，不把已执行改判为未执行 |
| 日志白名单与消息边界（`AGENTS.md` #10、#14） | 严格遵守：不记录输入正文/命令正文/控件文本到日志或账本；不混用 `notify` 消息通道 |

### 6.5 契约与文档影响

- **共同契约号**：扩展 `/v1/control/sync` 响应中的 `control.work` 与 `control.last_work` 字段属于控制同步契约变化，按 [docs/release.md#2](../../../docs/release.md#L27-L30) 须递增共同 `contract_version`（本工作树检出基线 `38`，最新 `master` `da0d3b8` 已合入 `15ffa7c` 并升至 `39`；本次仅提交提案不合并、不改版本源，后续先在本 worktree 合并最新 `master`，再在合并后版本基础上继续顺延递增）。`/api/*` 工具面不变。
- **需同步的 `docs/` 与根说明**：
  1. [README.md](../../../README.md)（同步头部发行版本号、共同契约 `contract_version`、`android_version_code` 与 `X-Mobile-Use-Contract` 请求头示例）；
  2. [docs/control-protocol.md](../../../docs/control-protocol.md)（§2 控制同步响应示例与字段表、§5 控制视图映射表与相态文案规则）；
  3. [docs/interface.md](../../../docs/interface.md)（§8 `POST /v1/control/sync` 响应示例与字段表，同步更新 `contract_version`）；
  4. [docs/architecture.md](../../../docs/architecture.md)（同步涉及 `control.work` / `last_work` 投影说明及版本号示例）；
  5. [docs/phone-operations.md](../../../docs/phone-operations.md)（核对首页状态卡与悬浮面板用户向描述一致）；
  6. [docs/client.md](../../../docs/client.md)（同步当前共同 `contract_version` 示例）；
  7. [docs/integration.md](../../../docs/integration.md)（同步 `X-Mobile-Use-Contract` 请求头/契约号示例）；
  8. [docs/runbook.md](../../../docs/runbook.md)（同步发行版本号与 `X-Mobile-Use-Contract` 示例）；
  9. [docs/release.md](../../../docs/release.md)（同步当前发行版本号、共同 `contract_version` 与 `android_version_code` 示例）。
- 涉及 `docs/` 改动提交前须通过 [AGENTS.md](../../../AGENTS.md) 第 15 条独立只读文档审计并取得 `clean` 结论。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 待命态不再出现 `控制同步已确认（ready）` 等内部调试文案，第一张卡片干净聚焦设备模式与待命状态；
2. 活动期从“一概显示 `agent · 正在操作` + `构造公开树`”进化为具体用户向操作（如 `正在点击「发送」`、`正在向「搜索框」输入` + `输入 6 字 · 将自动提交`、`正在向下翻页`、`正在打开 微信`、`正在等待「首页」出现`、`正在按返回键`、`正在执行受管命令`）；
3. 毫秒级快动作与 LLM 思考间隙不再黑盒：通过 `control.last_work` 在首卡紧凑焦点条与悬浮面板副文案中稳定展示“刚刚完成了什么及其真实结果（已完成 / 页面已滚动 / 未见滚动 / 已超时 / 目标已变化）”；
4. 常驻通知栏复用 `primaryText()` 后一并获得清晰的用户可读操作提示；「运行详情」抽屉仍完整保留排障所需的 `P...`、相态与时间细节。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 自绘 Canvas 游戏或无文本/无 `content-desc` 图标按钮无法显示中文名称 | 无障碍树源未上报文本与描述，引擎只能给出控件角色（`按钮`/`图片`）或坐标无节点兜底（`点击屏幕位置`） |
| 无法在控制 App 里看到 `act(text)` 输入的具体内容或 `shell` 具体命令 | 属主动隐私与日志安全边界，输入正文与命令正文按规则脱敏为字符数与权限/提交方式摘要 |
| `appsCache` 尚未刷新时首次 `app(open/kill)` 仍可能显示包名而非应用显示名 | 为坚持 `/v1/control/sync` 与锁路径零额外设备 I/O，不因构造文案额外拉取整机应用清单 |
| 控制 App 主界面与悬浮面板的绝对实时性仍受限于 1 秒心跳周期 | 短于 1 秒的动作可能跨过单拍 `work != null` 窗口，由 `last_work` 保证结果与动作名不丢失，但毫秒级动作未必在界面停顿显示“进行中” |
| 第一张卡片只看得到“当前 + 最近 1 步”，看不到更早多步历史轨迹 | 本提案按选定方案保持紧凑焦点形态，不在首屏堆叠操作流水列表 |

### 7.3 成本

- **延迟与设备 I/O**：**零额外设备 I/O**。所有控件标签与包名复用已有节点树、点选/滚动静态规划及内存 `appsCache`；`extractSafeNodeLabel` 仅做 O(1) 节点字段读取与 `<= 24` 字符截断，耗时在微秒级。
- **内存与带宽**：`session.LastWork` 为单条定界结构体；`/v1/control/sync` 响应每拍在工作/会话活跃时增加约 150–400 字节 JSON，远低于控制链路 32 KiB 预算。
- **本地存储**：无额外磁盘持久化或账本写入（`session.LastWork` 仅驻留内存，随会话结束/清理完成自然清空）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `internal/protocol/control_wire_test.go` | 验证 `ControlWork` 与 `ControlLastWork` 的严格 JSON 编码与字段顺序；**显式 `0`/`false` 保留**（`text_len=0`、`auto_submit=false`、`command_len=0`、`with_image=false`、`exit_code=0` 不被省略） |
| `internal/engine` 新增控制操作投影测试 | 覆盖 `act` 六分支（`tap` ref/坐标/无文本/受保护密码框/`resolveEditableTextTarget` 包装容器套内部密码框、`long_press`、`text` 不泄明文且不读空白规整后相等的 `RoleInput.Value`、`scroll` 不填 target、`swipe`、`key`）、`app` 七分支（含 `app(find)` 缓存命中、多窗口 `app(close)`、`app(kill)` 按 `task_id` 解析包名与 `appsCache` 应用名映射）、`wait_for`、`shell`（含 `command_len`、`preparing`/`running`、自然退出/取消/超时与 `finishShellUncertain` 状态优先级）、`observe`、`snap`、`start`（含失败 `Start` 不覆写旧会话） |
| `internal/engine` 反向对照与生命周期测试 | 1. **隐私与指纹反向对照**：构造 `Protected=true`、`Protected` 包内子输入、`resolveEditableTextTarget` 外壳套密码框与 `RoleInput.Label == Value`（含换行差异）输入场景，以及含敏感关键词的 `operation.Text` / `shell.Command`，断言 `SyncApp` 响应全文绝不含这些明文；同值不同 `*int`/`*bool` 指针跨轮询不得触发 `control.revision` 误递增，但仅 `text_len`/`timeout_sec`/`command_len`/`exit_code` 变化时 `revision` 必须递增；<br>2. **快动作、并发与终态窗口对照**：20ms 完成的 `tap` 与 `app(find)` 缓存命中后 `SyncApp` 仍能看到 `last_work`；`device_busy`/`status`、既有会话下的失败 `Start`、以及 `SessionEnded` 后迟到的静态拒绝（含重启恢复后）**绝不覆写** `session.LastWork`；`freezeShellDeadlineLocked`/`freezeShellNotDispatchedLocked` 与 `appQueryClosed`/`appQueryCancelled` 正确记录 `last_work`；会话清理完成（`session=null`）后 `last_work` 归 `null`（去掉写入或守卫逻辑则断言失败） |
| `android-control/tests/.../ControlCopyTest.java`（新增纯 JVM） | 覆盖全部 10 个 `statusKind`（含 `inactive && stopPending=true`）、`Role` 全 12 值、`status`/`detail` 全枚举及 `act`/`app`/`wait_for`/`shell` 组合；验证未知枚举安全回退、空指针 `text_len=null` 保护、>24 字截断、`DiagnosticTextRedactor` 脱敏；**反向对照**：待命态 `heroSubline` 对虚拟屏必须为 `null`（不得出现 `控制同步已确认`），主视野文案不得含 `来源 P` 或 `构造公开树` |
| `ControlWireRulesTest.java`（新增纯 JVM）、`OverlayLogicTest.java`、`UiSnapshotCodecTest.java` | `ControlWireRulesTest` 校验严格数值/布尔解包拒绝 `"6"`/`"true"` 字符串强转、负数/`0` 越界与非法 `status`，以及 `Work`/`LastWork` 身份比较感知全部新字段；`OverlayLogicTest` 校验 `panelSubtitle`（含 `primaryMode` 下非空 `workDetailLine` 不加前缀、`active_idle` 无模式回落）1–2 行具体动作/上一步摘要与零标题重复；`UiSnapshotCodecTest` 校验 `!fresh` 时 `work`、`lastWork`、`lastWorkFocus` 全置 `null` 且 `UiSnapshotCodec.runtimeSummary()` **不含 `target`/`submit_target`/`wait_for` 查询词**（反向对照：失鲜保留或泄漏时断言失败） |
| `android-control/web/src/tests/App.test.tsx` & `source-guard.test.ts` | 校验首卡 `Hero` 紧凑焦点渲染（待命无 `控制同步已确认`，活动期无 `来源 P` 与 UTC 原始串，渲染具体动作与紧凑 `lastWorkFocus`；更新 `App.test.tsx:165-184` `后台已停但仍 stopPending` 用例断言 `'正在停止 Agent 操作'` 与 `'序号 6'`），「运行详情」抽屉仍含技术排查字段，源码安全守卫全绿 |

### 8.2 实机/系统级

按 [AGENTS.md](../../../AGENTS.md) 第 19、24 条及 [docs/release.md](../../../docs/release.md) 范围亲自执行（当前起草阶段尚未实施，**未执行**）：

1. **全量测试前置**：在干净工作树集中执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1` 与 `android-control/test.ps1`；
2. **正式构建与清单核验**：执行 `scripts/generate-version.ps1 -Check`、`scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`scripts/build-host-tools.ps1` 与 `scripts/build-host-tools.ps1 -VerifyOnly`；
3. **手机单 APK 覆盖安装**：`adb install -r build/release/control.apk` 保留 App 私有数据覆盖安装（含手机 HTTP MCP）；
4. **Windows 独立探针闭环**：以新构建替换的 `build/mcp-probe.exe` 经 `adb forward` 转发手机设备服务端口与手机 HTTP MCP 端口，独立运行探针验证共同契约与手机 HTTP MCP（依赖 Agent 的配置与重连由用户自行处理）；
5. **最小实机闭环（覆盖本次 UI 与控制同步变更）**：
   - 分别在虚拟屏待命态、虚拟屏活动会话执行 `app(open)`、`act(tap)`、`act(text)`、`act(scroll)`、`act(key)`、`wait_for`、`shell`、思考间隙（`work=null`）以及「停止操作」全过程抓取控制 App 首页首卡与主屏悬浮栏 `panel` / `ball`（结合 `uiautomator` 节点检查与实际画面核对）：
     - 待命态首卡不含 `控制同步已确认（ready）`；
     - 执行 `act(text)` / `shell` 时首卡与悬浮栏清晰展示目标与字符长度摘要，绝不出现输入与命令明文；
     - 操作间隙首卡稳定显示 `Agent 运行中 · 等待下一步` 与 `刚刚：<具体操作> · 已完成`；
     - 悬浮面板 `260dp` 内无溢出截断（含验证 24 字长 `target` 下单行 `overlay_title` 与右侧 3 个 `30dp` 按钮的省略截断观感及 2 行 `overlay_subtitle` 排布），悬浮球维持两字短态，`RuntimeSheet` 仍可复制摘要并查看 `P...` 与相态。

### 8.3 记录

实现并完成测试/实机闭环后，按流程先提交实现，再在归档提交中写入 `maintenance/verification/control-user-operation-display.md`（注明实现提交 hash、设备与环境、实际执行命令、磁盘替换与独立探针结果、实机闭环截图/节点验证结论与未覆盖项）。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 总体路线 | 选定 **R2**：Go 引擎补受控操作投影 + `last_work`，控制 App 重构首卡与悬浮栏 |
| 第一张卡片（Hero）形态 | **紧凑焦点**：当前正在执行的具体动作/状态 + 最近刚刚完成的 1 步及结果，不做多条滚动列表 |
| 悬浮栏（`panel`）形态 | 保持现行 `260dp` 紧凑尺寸：主标题显示当前动作/状态，副文案（1–2 行）显示具体目标或上一步结果 |
| 悬浮球（`ball`） | **维持现状**（两字短态与语义色环不变） |
| 非敏感对象与隐私红线 | 点击/长按控件短名称、角色、应用名、按键、滚动方向幅度、等待词截断直接展示；`act(text)` 输入正文与 `shell` 命令正文绝不展示明文，只展示受控摘要 |
| 无名称纯坐标操作表达 | **已定**（用户授权确定）：若坐标命中唯一非保护公开节点，显示该节点名/角色；若无唯一节点，统一显示 `点击屏幕位置` / `长按屏幕位置` / `向<方向>滑动屏幕`，不在首卡与悬浮栏暴露原始 `(x, y)` 像素坐标 |
| 英文工具名与用户称呼 | **已定**（用户授权确定）：主视图不拼 `agent` 配置串与 `app` 英文单词（仅 `stopPending=true` 时在副文案保留 `序号 <N>` 供停止同步确认）；会话运行中称作 `Agent`（如 `Agent 运行中 · 等待下一步`），应用操作直接说 `正在打开 <应用>` 等自然中文 |
| 后续分支合并与版本递增策略 | **已定**（本次仅提交提案，暂不实施亦不合并两分支）：采用**“先在 worktree 合并对齐最新 `master`，再实现、升版与一次性验证，最后合回 `master`”**路线。原因：<br>1. `master` 并行任务已稳定落地（`da0d3b8` / `15ffa7c` 已推进至 `0.50.0` / `contract_version=39` / `android_version_code=52`），且改动了 `internal/engine/scroll.go`、`act.go`、`release/versions.json`、生成版本常量、`README.md` 与 7 份共用 `docs/`；<br>2. 本提案 `last_work` 依赖最新 `scroll` 效果结论；先合并再实现可避免旧基线白解一轮冲突、二次重算版本与重跑 `AGENTS.md` #15/#19/#24 全量测试/文档审计/实机闭环；<br>3. 本分支当前仅含本提案文件，后续可低成本先合入最新 `master`，并在合并后的最新 [release/versions.json](../../../release/versions.json) 基础上继续顺序递增版本号 |

### 9.2 未决

> 设计方案、默认文案规则与实施合并顺序均已定案；因本次会话暂不开展实施且不合并两分支，仅留最终版本号增量数值于后续合并完成后、正式修改实现前确定：

| 项 | 谁来定 | 什么时候定 |
| --- | --- | --- |
| 合并后递增的目标 `contract_version`、`release_version` 与 `android_version_code` 具体数值 | 主代理读取在本 worktree 合入最新 `master` 后的 [release/versions.json](../../../release/versions.json)（已知当前 `master` 为 `0.50.0` / `39` / `52`），在其基础上继续顺延递增（如契约号 `39 → 40`、`android_version_code` `52 → 53`，禁止覆盖或回退已合入版本） | 后续先完成分支合入、正式启动实现并运行 `scripts/generate-version.ps1` 前 |

---

## 10. 实施顺序

1. **先在 worktree 合入最新 `master` 并确定顺延版本（后续启动实现时第一步；本次会话不执行合并）**：将最新 `master`（已含 `da0d3b8` / `15ffa7c`）并入本工作树 `codex/control-operation-display`，核对 `internal/engine/scroll.go`、`act.go` 最新行号与 `scroll` 效果判据语义（确保 `last_work.detail` 中的 `effect_observed`/`effect_not_observed`/`effect_unknown` 与 `15ffa7c` 后的最新 `scroll` 结论保持同一来源，不与 MCP `result v4` 分叉），确认从合并后的 [release/versions.json](../../../release/versions.json)（当前 `0.50.0` / `39` / `52`）继续顺延递增目标版本号。
2. **协议与引擎投影（可先写先红单元测试）**：更新 `internal/protocol/responses.go`（`ControlWork` / `ControlLastWork` 与 `MarshalJSONTo`），在 `internal/engine` 实现 `extractSafeNodeLabel`、`controlActivity` 填充、`setWorkPhase` 补全与 `recordSessionLastWorkLocked`，运行 `internal/protocol` 与 `internal/engine` 定向单测。
3. **控制 App 纯 Java 映射与原生客户端**：新增 `ControlCopy.java`、`ControlWireRules.java` 及 `ControlCopyTest.java`、`ControlWireRulesTest.java`，扩展 `ServiceClient.java`、`ControlState.java`、`OverlayLogic.java`、`StatusOverlay.java`、`UiSnapshotCodec.java`、`UiSnapshotMapper.java`，通过 `android-control/test.ps1 -SkipWeb` 验证。
4. **Web SPA 首卡与抽屉更新**：更新 `bridge/types.ts`、`bridge/mock.ts`、`Home.tsx`、`RuntimeSheet.tsx`、`styles.css` 与 `App.test.tsx`，完整运行 `android-control/test.ps1`。
5. **版本生成与正式文档同步**：运行 `scripts/generate-version.ps1` 更新版本常量，同步更新 [README.md](../../../README.md) 与 `docs/`（`control-protocol.md`、`interface.md`、`architecture.md`、`phone-operations.md`、`client.md`、`integration.md`、`runbook.md`、`release.md`），提交独立只读文档审计 subagent 审核并修正至 `clean`。
6. **主代理亲测全量与实机闭环**：集中执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`；构建签名 APK 与 `mcp-probe.exe`，核验清单，覆盖安装到手机并完成独立探针与控制 UI 实机闭环验证；提交实现，随后按流程 §7.1 归档提案与验证记录。

---

## 11. 实现结果（归档时补写）

实现提交：`ec88973852498a7bef44a1c1132119bdab4da1e5`（`ec88973`，主实现）、
`e8bd35e63bf26dc697402e1efdd88dcd658b39c9`（`e8bd35e`，shell runner 行尾修复）、
`921b9ab98e6f27a6a6737e806efdf0de083b17f5`（`921b9ab`，首卡去噪与操作参数摘要）。
实现与验证记录：[control-user-operation-display.md](../../verification/control-user-operation-display.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| `ControlWork`/`ControlLastWork` 字段与显式 `MarshalJSONTo` | `internal/protocol/responses.go`（`ControlWork`、`ControlLastWork`、`MarshalJSONTo`、`writeMembers`） |
| `control.work`/`control.last_work` 投影与版本指纹值语义 | `internal/engine/control.go`（`controlViewLocked`、`controlActivityComparable`、`controlLastWorkComparable`、`controlComparable`） |
| 安全短标签、应用名、wait/observe/shell 活动 | `internal/engine/control_activity.go`（`extractSafeNodeLabel`、`controlLabelForRef`/`controlLabelForPoint`、`controlActActivity`、`controlWaitActivity`、`resolveControlAppTargetLocked`） |
| act 六分支与相态 | `internal/engine/act.go`（`Act`、`controlActBaseActivity`/`controlActActivity`、`setWorkPhase("act.revalidate"/"act.dispatch")`） |
| app 七 kind 目标/窗口数 | `internal/engine/app.go`、`app_kill.go`、`app_close.go`、`app_transfer.go`（`setControlAppTarget`、`updateControlActivity`） |
| wait/observe/snap/start/shell 投影 | `internal/engine/wait_for.go`、`observe.go`、`snap.go`、`start.go`、`shell.go`（`controlWaitActivity`、`setControlActivity`、shell 相态与长度） |
| 四类终结/冻结路径 `recordSessionLastWorkLocked` 与守卫 | `internal/engine/control_activity.go`、`operations.go`、`retirement.go`、`shell.go`、`app.go`（`finishOperationLocked`、`freezeWorkLocked`、`freezeShell*`、`appQuery*`） |
| scroll detail 复用效果结论 | `internal/engine/control_activity.go`（`controlLastWorkDetail` 读 `op.Effect`，与 `15ffa7c` 后的 `scroll` 效果同源） |
| 控制 App 文案与严格解包 | `android-control/.../ControlCopy.java`、`ControlWireRules.java`、`ServiceClient.java`、`ControlService.java`、`ControlState.java`、`OverlayLogic.java`、`StatusOverlay.java` |
| 快照与摘要 | `UiSnapshotCodec.java`、`UiSnapshotMapper.java`（`heroSubline`、`lastWork`、`lastWorkFocus`、`!fresh` 清空、`runtimeSummary` 排除原文） |
| Web 首卡/抽屉 | `android-control/web/src/Home.tsx`、`RuntimeSheet.tsx`、`styles.css`、`bridge/types.ts`、`bridge/mock.ts`、`tests/App.test.tsx` |
| 测试 | `internal/protocol/control_wire_test.go`、`internal/engine/control_activity_test.go`、`internal/android/shellrunner_test.go`、`ControlCopyTest.java`、`ControlWireRulesTest.java`、`OverlayLogicTest.java`、`UiSnapshotCodecTest.java`、`App.test.tsx`、`test.ps1` |
| 版本与文档 | `release/versions.json` 及生成常量、`README.md`、8 份 `docs/` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `control.last_work` 投影范围 | 仅在 `control.session != null` 时投影；会话结束且清理完成、`session=null` 后为 `null`，与提案一致。 |
| `with_image` 发送语义 | 引擎仅在 `observe`/`wait_for` 显式请求截图时输出 `true`；显式 `false` 的线上保留由协议单测覆盖。 |
| scroll `detail` | 直接复用 `15ffa7c` 后提交的 `op.Effect`（`observed`/`not_observed`/`unknown`），未另建判据；无法提交效果（撤权/冻结/派发未知）时记 `effect_unknown`。 |
| 首卡历史噪音 | 实现中发现 `lastEndedSessionSummary` 仍显示 `agent`/时间戳；`921b9ab` 将首卡历史提示收窄为 `cleanupUnconfirmed` 的“仍有退休资源待核验”，已结束摘要只留运行详情。 |
| 参数摘要 | `lastWorkSummary` 与运行详情补充 `text_len`、提交方式与 `command_len` 的受控摘要，满足快动作间隙仍可见字符数；`runtimeSummary` 仍排除 `target`/`submit_target`/等待查询词。 |
| shell runner 行尾 | 实机探针暴露 Windows 检出 CRLF 被 `//go:embed` 原样安装；`e8bd35e` 归一化后修复，不影响提案契约。 |
| 基线前移 | 提案起草于 `7ab789b`（契约 38）；实现前已在本 worktree 合入 `master` `da0d3b8`，并从 `0.51.0`/`40`/`53` 顺延。正文中“本次会话暂不开展实现/不合并”是起草时状态，已由 `ec88973`/`e8bd35e`/`921b9ab` 的实施与本记录取代。 |
| 版本号 | 提案正文的 `0.50.0`/`39`/`52` 是起草时的 `master` 版本；最终实现与发布为 `0.51.0`/`40`/`53`，以 `release/versions.json` 为准。 |
| 未执行 | 长按与 `app(claim/handoff/close/kill)` 实机 UI 未逐项构造；由 JVM/Vitest 与引擎单测覆盖。依赖 Agent 宿主的配置/重连由用户处理。 |

---

## 附：本提案不改变的事项

- `/api/*` 全部请求/响应字段、严格 JSON 解码、错误码集合、恢复计划（`recovery`）与 MCP 13 个工具描述/输出格式（`result v4`、`tree v5`、`inspect v3`、`shell v2`）。
- 独立 `POST /v1/control/stop` 最小载体、STOP 不等待原则与本地停止序列 `stop_seq` 语义。
- `ControlService` 1 秒同步节奏、6 秒失鲜判定、`MainActivity` 原生 0ms STOP 兜底遮罩、消息中心私存及不回传已读边界。
- 悬浮球（`ball`）`48dp` 外观与两字短态 `compactStatus()`、贴边把手（`edge_handle`）`14dp × 60dp` 外观、`OverlayPalette` 语义色调及 `ControlTone.tone()`/`pulse()` 判定。
- `VirtualDisplayHost`、`VirtualDisplayPreviewOverlay` / `VirtualDisplayPreviewActivity` 虚拟屏渲染与预览开关逻辑。
