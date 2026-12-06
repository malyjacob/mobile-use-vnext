# 提案：以实时双屏事实与虚拟屏软所有权治理应用生命周期及 `end` 借入保护

状态：已实现（实现提交 `1e7a6e69fcfde72adb9727b863d126ed3722a715`，实机缺陷修正 `0314da7d5852f365effb75a9bf576593e4852eda`，`2026-12-06`）。
实现与验证记录：[app-lifecycle-soft-ownership-and-primary-precedence.md](../../verification/app-lifecycle-soft-ownership-and-primary-precedence.md)。
基线提交：`34e40dd9ee93c8bcaedf1323070947fe0c499083`（分支 `master`，`2026-12-06`）。
适用范围：`POST /api/app`、`POST /api/end`、Go 客户端、MCP `app`/`end` 工具与取消包装、虚拟屏会话清理链与恢复账本生命周期管理。
影响范围：`internal/protocol`、`internal/engine`、`internal/android`、`internal/httpapi`、`internal/client`、`internal/mcp`、`internal/eventlog`、`scripts/mcp-probe`、`release/versions.json` 及版本生成产物、`docs/`、`README.md`。
契约（`/api/*` 字段与 `contract_version`）：改变。`POST /api/end` 与 MCP `end` 新增可选布尔字段 `allow_borrowed`（默认 `false`），新增 2 个 `409` 受控错误码 `end_refused_borrowed` 与 `open_refused_primary_foreground`；`POST /api/app`（`list`/`open`/`claim`/`handoff`/`close`/`kill`）与收尾链改为虚拟屏软所有权与实时双屏主屏优先语义。按 [release.md](../../../docs/release.md) 契约变更规则，`contract_version` 由 `42` 前进为 `43`（拟 `release_version` `0.53.0` → `0.54.0`、`android_version_code` `55` → `56`，实施冻结时核对未被占用）。私有账本保持格式版本 `5`（字段结构兼容，仅收敛内存对账、清理与迁移池回收策略）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`internal/engine/{app,app_query,openapp,app_transfer,app_close,app_kill,cleanup,end,retirement,recovery}.go`、`internal/android/launch.go`、`internal/protocol/{requests,encode,errors}.go`、`internal/mcp/{schema,server}.go`）。

---

## 0. 摘要

当前应用生命周期以“静态写入 `session.Tasks` 才算归属”的硬所有权模型为核心，导致两类实机必现失调：一是虚拟屏任务被用户从主屏最近任务或桌面打开（逃逸回主屏 `display=0`）后，`end` 收尾因单条任务位置不符而中止整轮清理并报 `recents_cleanup_unconfirmed`，陈旧登记落入 `retired` 进而跨会话永久阻塞 `app.claim`（`409 task_lifecycle_busy`）；二是经 `shell`（`am start --display <D>`）在虚拟屏启动的应用虽在虚拟屏前台运行，但因未写入 `session.Tasks` 而在 `list` 中显为 `shared`、被 `close`/`handoff`/`kill` 全部拒绝（`task_not_tracked`/`kill_refused_not_owned`），`end` 却又按实时屏幕将其删除。

本提案选定 **“实时双屏事实优先 + 虚拟屏软所有权 + 原则上以主屏为准”** 路线：
1. 每次 `app` 生命周期调用与收尾先以全设备实时任务快照对账，虚拟屏 `D` 上非控制 App 窗口除显式 `borrowed` 保护表外一律视为 `owned`，主屏 `0` 上任何任务一律视为 `shared`（逃逸到主屏即自动脱管，不中止收尾、不跨会话阻塞 `claim`）；同步补齐 `task_transfers` 保护池自动回收。
2. 虚拟屏 `app.open` 采用 B2 主屏前台保护：虚屏已有同包窗口优先复用（保留既有 `borrowed` 归属）；虚屏无窗口时，若主屏同 Android 用户存在同包任务且主屏当前前台为该应用（或主屏前台不可确认）则消费 `O` 前拒绝；若主屏仅后台存在则允许尝试在虚屏启动，并按双屏结果精确归类为新建 `owned`、吸回原主屏任务 `borrowed`（`reused=true`）或留在主屏 `application_moved`。
3. 虚拟屏 `LaunchApp` 追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`（`0x00800000`）作为源头减噪（主屏 `display=0` 保持原 flags）。
4. `end` 新增可选布尔参数 `allow_borrowed`（默认 `false`）：活动虚拟会话若内存仍登记未还回的 `borrowed` 任务，零设备 I/O 即刻拒绝 `409 end_refused_borrowed`（会话保持 `active`，`details` 附 `task_ids` 与 `retry_parameter="allow_borrowed"`）；租约到期、用户 `STOP`、App 重启/失联及 MCP 请求取消自动触发的 `end(P)` 直接放行收尾。

明确不做：不改主屏会话仅限 `find`/`list`/`open` 的权限边界；不将 `end` 改为自动 `MoveTask` 搬回主屏；不引入新的 Agent 工具；不修改控制 App 业务逻辑或固定 `uiautomator` 制品；不改变账本格式版本号（仍为 v5）。

---

## 1. 问题

### 1.1 现象与代价

基于手机实机复测与源码核对，当前硬所有权模型与记账本存在四类直接影响可用性的问题：

1. **虚拟屏 App 逃逸到主屏后，收尾失败并跨会话锁死 `claim`（实机已复现）**：
   - Agent 在虚拟屏 `D` 用 `app.open` 打开 App X（任务 `#T`），随后用户在主屏（最近任务或桌面图标）打开 App X，Android 将同一 `#T` 从虚拟屏 `D` 迁回主屏 `0`。
   - `app.list(session)` 已看不到 `#T`，`app.list(primary)` 显示 `#T` 为 `shared`。
   - Agent 调用 `end` 收尾，返回 `cleanup.state=unconfirmed`（`recents_cleanup_unconfirmed`），且同屏其他正常任务被连带跳过未清理。
   - 新会话中 Agent 尝试 `app.claim(#T)` 将其借回，返回 **`409 task_lifecycle_busy ("该任务仍属于既有会话归属")`**；直至重启后台或连续产生 8 条新退休记录挤出旧记录，期间始终无法 `claim`。
2. **`shell` 在虚拟屏启动的应用“看得见、管不了”，且运行期与收尾期口径矛盾（实机已复现）**：
   - Agent 在虚拟屏会话执行 `shell` 命令 `am start --display <D> ...` 启动 App Y（任务 `#T2`），虚拟屏前台已显示 App Y。
   - `app.list(session)` 将 `#T2` 标为 `shared`；Agent 尝试 `app.claim(#T2)`、`app.close(task_id=#T2)`、`app.close(app=Y)` 全部返回 `409 task_not_tracked` / `task_not_found`。
   - 但随后调用 `end`，收尾链却直接按“实时位于虚拟屏 `D`”收编并干净清除了 `#T2`（`cleanup=complete`）。
3. **主屏存在同包任务时 `app.open` 易落成 `504 app_launch_unconfirmed` 或幽灵任务，且缺乏主屏前台保护**：
   - 用户在主屏前台使用单实例（`singleTask`）应用时，虚拟屏 `app.open` 会直接派发 `am start --display D`，可能打断用户主屏界面；无论系统把 `#T` 吸进虚屏还是留在主屏，因 `#T` 已在 `preAllTasks` 的 `known` 集合中，`diffNewPackageTasks` 将其过滤，最终误报 `504 app_launch_unconfirmed` 且落成无法管理的幽灵 `shared` 任务。
   - 此外，虚屏 `app.open` 复用已存在的 `borrowed` 任务时，当前实现无条件返回 `ownership="owned"`，与真实借入身份矛盾。
4. **`task_transfers` 根级保护池只增不减，且 `end` 对未归还 `borrowed` 任务缺乏显式提醒**：
   - `e.transfers` 在 `retired` 淘汰或 `TransferUnknown` 遗留后从不回收，攒满 16 条上限后所有 `claim`/`handoff` 永久报 `409 app_capacity_exceeded`（落盘后重启仍无法自愈）。
   - Agent 调用 `end` 结束会话时，若仍有已 `claim` 的 `borrowed` 任务未 `handoff` 回主屏，系统直接静默撤权并在收尾中销毁该任务，缺乏与 `close`/`kill` 对齐的显式保护门禁。

### 1.2 证据链

| 断言 | 基线证据（`file:line`） |
| --- | --- |
| 虚拟屏 `LaunchApp` 仅用 `0x18000000`（`NEW_TASK \| MULTIPLE_TASK`），未排除最近任务，导致虚屏任务暴露在主屏 Recents | [launch.go:23](../../../internal/android/launch.go#L23)、[launch.go:80-81](../../../internal/android/launch.go#L80-L81) |
| `removeOwnedTasksIdentity` 遇到任一 `live[id] != displayID`（逃逸到主屏 `0`）直接 `return false, false, nil` 中止整轮清理，同屏其余任务一并漏清且固化 `recents_cleanup_unconfirmed` | [cleanup.go:630-636](../../../internal/engine/cleanup.go#L630-L636)、[cleanup.go:652-660](../../../internal/engine/cleanup.go#L652-L660)、[cleanup.go:307-319](../../../internal/engine/cleanup.go#L307-L319) |
| `claimGuardLocked` 调用 `taskRegisteredLocked` 扫描全部 `e.retired[*].session.Tasks`，即使旧清理已停止仍持续返回 `409 task_lifecycle_busy` | [app_transfer.go:356-394](../../../internal/engine/app_transfer.go#L356-L394) |
| `appList`、`freezeCloseTargets`、`revalidateCloseTarget`、`appHandoff`、`killOwnershipLocked` 全部依赖 `e.session.Tasks` 预登记白名单，导致 `shell` 在虚屏启动的 live 任务被判为 `shared`/`task_not_tracked`/`kill_refused_not_owned` | [app_query.go:205-232](../../../internal/engine/app_query.go#L205-L232)、[app_close.go:244-285](../../../internal/engine/app_close.go#L244-L285)、[app_close.go:355-365](../../../internal/engine/app_close.go#L355-L365)、[app_transfer.go:566-581](../../../internal/engine/app_transfer.go#L566-L581)、[app_kill.go:224-244](../../../internal/engine/app_kill.go#L224-L244) |
| 与之矛盾，`removeOwnedTasksIdentity` 在 `end` 收尾时自动将 `t.DisplayID == displayID` 的所有未受迁移保护 live 任务收编入 `owned` 并删除 | [cleanup.go:614-628](../../../internal/engine/cleanup.go#L614-L628) |
| `appOpen` 仅按 `!known[task.TaskID]` 判新任务，未检查主屏前台保护，也未识别主屏后台任务被 `singleTask` 迁入虚屏或意图留主屏的情形 | [openapp.go:62-91](../../../internal/engine/openapp.go#L62-L91)、[openapp.go:153-171](../../../internal/engine/openapp.go#L153-L171)、[openapp.go:615-651](../../../internal/engine/openapp.go#L615-L651) |
| `finishOpenVirtual` 复用分支硬编码 `Ownership: TaskOwned`，若复用的是 `borrowed` 任务会错误对外宣称 `owned` | [openapp.go:216](../../../internal/engine/openapp.go#L216)、[openapp.go:229](../../../internal/engine/openapp.go#L229)、[openapp.go:238](../../../internal/engine/openapp.go#L238)、[openapp.go:247](../../../internal/engine/openapp.go#L247) |
| `releaseTransferLocked` 在 `retiredReferencesTaskLocked` 为真时将记录留置为 `TransferReleased`，全引擎无任何回收 `e.transfers` 的清理路径，满 16 条即永久 `app_capacity_exceeded` | [app_transfer.go:131-145](../../../internal/engine/app_transfer.go#L131-L145)、[app.go:555-558](../../../internal/engine/app.go#L555-L558)、[control.go:816-822](../../../internal/engine/control.go#L816-L822) |
| `EndRequest` 仅接受 `reference`，无 `allow_borrowed` 门禁；MCP 取消包装直接调 `a.client.End(endCtx, operationID)` | [requests.go:80-83](../../../internal/protocol/requests.go#L80-L83)、[requests.go:467-487](../../../internal/protocol/requests.go#L467-L487)、[end.go:116-128](../../../internal/engine/end.go#L116-L128)、[server.go:249-254](../../../internal/mcp/server.go#L249-L254) |
| 既有单测固定了旧硬所有权与旧跨屏吸回契约，实施时须作为已批准契约迁移同步更新 | [app_lifecycle_test.go:66-70](../../../internal/engine/app_lifecycle_test.go#L66-L70)、[app_lifecycle_test.go:520-539](../../../internal/engine/app_lifecycle_test.go#L520-L539)、[openapp_test.go:324-359](../../../internal/engine/openapp_test.go#L324-L359) |
| `cleanupTaskConflictLocked` 扫描所有 `r.cleanup.State != CleanupComplete` 的退休记录，会令已停止的 `CleanupUnconfirmed` 旧会话阻塞合法 `claim` 该任务的新会话收尾 | [cleanup.go:645](../../../internal/engine/cleanup.go#L645)、[cleanup.go:671](../../../internal/engine/cleanup.go#L671)、[cleanup.go:733-751](../../../internal/engine/cleanup.go#L733-L751) |
| `appClose` 建立关闭资格硬依赖 `entry != nil && entry.Ownership == TaskOwned && entry.Proven`，且缺少对 `ControlPackage` 的显式拒绝守卫 | [app_close.go:183-196](../../../internal/engine/app_close.go#L183-L196)、[app_close.go:238-291](../../../internal/engine/app_close.go#L238-L291) |

### 1.3 为什么直觉会出错

- **“只把 `cleanup.go:635` 的 `return` 改成 `continue`，其余不动”**：不完整。`retired.session.Tasks` 仍带着逃逸任务 ID 阻塞后续 `claim`；`shell` 拉起的虚屏应用仍被 `list`/`close`/`handoff`/`kill` 拒管；`open` 撞上主屏前台或 `singleTask` 仍会抢主屏或报 `504`；`task_transfers` 16 槽泄露仍在。
- **“给 `LaunchApp` 加上 `EXCLUDE_FROM_RECENTS` 就不会再逃逸了”**：错误。部分 OEM/App 会忽略该 flag，且用户仍可从桌面图标、通知栏或外部链接在主屏拉起同包应用，源头减噪只能降低误触概率，不能替代引擎双屏状态机容错。
- **“既然以实时双屏为准，干脆把 `session.Tasks` 和 `task_transfers` 从账本里全删掉”**：错误。没有 `borrowed` 保护表，引擎无法区分“虚拟屏新建任务”和“从主屏 `claim` 或 `singleTask` 借入的用户任务”，`close`/`kill`/`end` 会误伤用户任务；没有历史 `owned` ID，recent-only 任务清理也失去精确 ID；没有在途迁移锁，无法阻止活跃清理与在途 `MoveTask` 并发打架。
- **“在 `end` 时做实时 `TaskList` 查询，甚至把 `borrowed` 任务自动 `MoveTask` 退回主屏”**：违背硬约束第 2 条（`end` 不等待设备工作或网络往返），且 `end` 隐式动主屏任务栈会引入不可预期的移动失败与前台抖动。正确做法是：`end(allow_borrowed=false)` 仅做纯内存瞬间检查、保持会话 `active` 交由 Agent 决定 `handoff` 或 `end(allow_borrowed=true)`；而 MCP 取消兜底、STOP、租约到期与系统故障直接放行撤权。
- **“对主屏 `LaunchApp` 也一起加上 `EXCLUDE_FROM_RECENTS`”**：错误。主屏打开的是用户共享窗口，隐藏主屏任务的最近任务卡片会破坏用户正常的手机使用体验；该 flag 仅适用于虚拟屏（`displayID > 0`）。
- **“把 `app.open` 在主屏存在同包任务时全部一刀切拒绝（B1）”**：会连带封死“主屏后台挂着 B 站，虚拟屏独立多开一个 B 站窗口”的合法多屏场景。采用 B2（仅保护主屏前台，主屏后台允许尝试并按三路双屏结果精确归类为 `owned`/`borrowed`/`application_moved`）既守住用户当前主屏界面，又保留多实例并发能力。

---

## 2. 目标与非目标

**目标：**

1. **虚拟屏软所有权统一口径**：虚拟会话内，`list`/`open`/`close`/`handoff`/`kill` 与 `end` 收尾共享同一套“实时双屏事实 + `borrowed` 保护表”判定规则——当前位于私有虚拟屏 `D` 的非控制 App 窗口，除显式 `borrowed` 外均为 `owned`；当前位于主屏 `0`（或非 `D` 屏）的任何任务均为 `shared`（原则上以主屏为准）。
2. **逃逸即脱管，绝不连坐与跨会话锁死**：实时扫描发现台账任务已位于主屏 `0`（或他屏）时，自动从活跃会话管理表注销并撤销对应包 `closeEligibility`；`end` 收尾跳过已逃逸任务并继续清理虚屏其余任务，不再因此报 `recents_cleanup_unconfirmed`；已停止的 `retired` 记录不再阻塞新会话 `claim`；`task_transfers` 具备确定性回收机制，不再永久写满 16 槽。
3. **`app.open` B2 主屏前台保护与三路双屏归类**：虚拟屏无复用任务时，仅当主屏同用户存在同包任务才读取主屏前台——命中主屏前台（或前台未知）在消费 `O` 前拒绝；主屏仅后台存在时允许尝试启动，按双屏结果精确落地为新建 `owned`、迁入原主屏任务 `borrowed`（`reused=true`）或留主屏 `application_moved`；虚屏复用 `borrowed` 任务时如实保留 `ownership="borrowed"`。
4. **`end` 借入保护开关与零等待边界**：`/api/end` 与 MCP `end` 新增可选布尔 `allow_borrowed`（默认 `false`），存在未还回 `borrowed` 任务时纯内存瞬间返回 `409 end_refused_borrowed`（会话保持 `active`，`details` 含 `task_ids` 与 `retry_parameter="allow_borrowed"`）；租约到期、STOP、断连/故障与 MCP 请求取消自动触发的 `end(P)` 直接放行收尾。
5. **虚拟屏启动源头减噪**：虚拟屏 `LaunchApp`（`displayID > 0`）使用 `0x18800000`（追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`），主屏保持 `0x18000000`。

**非目标：**

- 不允许主屏模式执行 `claim`/`handoff`/`close`/`kill`，不放宽控制 App 保护、单 leaf root 校验、FGS/播放与 `force-stop` 权限门禁。
- 不在 `end` 中自动调用 `MoveTask` 交还 `borrowed` 任务，也不在 `end` 请求路径引入阻塞设备 I/O。
- 不新增独立 Agent 工具，不修改控制 App Java/Web UI 业务逻辑或固定 `uiautomator` 制品。
- 不修改私有账本版本号（维持 v5），不破坏既有 v1–v5 账本向前加载。
- 不解决 Android ROM/App 忽略 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS` 或第三方 `shell` 绕过 `app.open` 隐式吸走主屏后台单实例任务的底层行为（记入 §7.2 能力边界）。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 | 结论 |
| --- | --- | --- | --- | --- |
| R0 维持现状 | 保持静态硬所有权台账与现有 `cleanup`/`end` | 零 | 逃逸即 `recents_cleanup_unconfirmed` + 跨会话 `claim` 永久 `task_lifecycle_busy`；`shell` 拉起虚屏应用完全拒管；`task_transfers` 满 16 条死锁 | 否决 |
| R1 最小补丁（仅修 `cleanup` 跳过逃逸 + 放宽 `claimGuard`） | 保留静态白名单，仅在清理与 `claim` 处做特判 | 改动小，契约号可能不变 | `shell` 虚屏应用依然在 `list` 显示 `shared` 且 `close`/`handoff`/`kill` 全拒；`open` 仍无主屏前台保护且 `singleTask` 仍落 `504` 幽灵；`end` 无借入保护 | 否决 |
| R2 B1 全主屏拒绝 + 软所有权 | 软所有权 + 主屏存在同包任意 live 任务（含后台）即拒绝 `app.open` | 中等，需推进契约 | 破坏“主屏后台挂着 B 站、虚屏独立多开第二个 B 站”的多屏并发场景（Issue #39 核心场景倒退） | 否决 |
| **R3 选定路线（软所有权 + B2 前台保护 + `end` 借入保护 + 回收闭环）** | 实时双屏软所有权 + 逃逸自动脱管 + `open` B2 前台保护与三路归类 + `end(allow_borrowed)` 纯内存门禁 + 虚屏 `EXCLUDE_FROM_RECENTS` + `task_transfers` 自动回收 | 需推进契约 `42 → 43`，同步更新 3 处旧硬所有权单测、协议/客户端/MCP/探针与文档 | 若 Agent 用 `shell` 绕过 `app.open` 将主屏后台 `singleTask` 吸进虚屏，因无启动前基线会视为 `owned`（主屏此时已无该任务，已在 §7.2 明确边界） | **选定** |
| R4 彻底无台账（全靠实时 `TaskList` 推导，删除账本 `Tasks`/`TaskTransfers`） | 移除全部任务与迁移持久化 | 账本更小 | 无法识别 `borrowed` 保护边界，`close`/`kill`/`end` 易误删借入用户任务；丢失 recent-only 历史 ID；在途 `MoveTask` 与活跃清理缺乏并发保护 | 否决 |

选择理由：R3 用最小且正交的模型重构根治了全部四类问题——运行期与收尾期回归同一套物理屏幕事实源，保护了用户主屏前台与借入任务，同时保留了多实例应用的跨屏独立使用能力与 `end` 零等待硬约束。若未来实机证明某类高频应用在主屏后台也会因 `singleTask` 被 `app.open` 频繁误吸且严重干扰用户，可再评估是否基于活动 `launchMode` 或用户策略收紧至 B1。

---

## 4. 判据

### 4.1 实时双屏软所有权与对账剪枝

1. **虚拟屏软所有权判定（`effectiveVirtualOwnershipLocked(session, task)`）**：
   - 输入：活跃虚拟屏会话 `session`（`Mode == "virtual"`）与实时全设备快照中的一条 `task`（`TaskID > 0`）。
   - 若 `task.DisplayID != session.Display.ID` 或 `task.Package == e.cfg.ControlPackage` → **`TaskShared`**（原则上以主屏为准，且控制 App 永不视作可管自有窗口）。
   - 若 `task.DisplayID == session.Display.ID`：
     - 若 `session.Tasks` 存在 `entry.TaskID == task.TaskID && entry.Ownership == TaskBorrowed && (entry.Generation == "" || entry.Generation == session.Display.Generation)` → **`TaskBorrowed`**（`OriginDisplay` 取 `entry.OriginDisplay`，缺省 `0`）。
     - 否则 → **`TaskOwned`**。
   - 主屏会话（`Mode == "primary"`）与 `app.list(scope=primary)` 永远返回 `TaskShared`，不登记用户任务。
2. **逃逸与失活缓存对账（`reconcileEscapedTasksLocked(session, display, allTasks)`）**：
   - 仅在取得完整全设备 `TaskList`（`err == nil`）后，在短锁内先重验 `e.session != nil && e.session == session && e.session.State != SessionEnded && e.session.Mode == "virtual" && e.session.Display.ID == display.ID && e.session.Display.Generation == display.Generation` 才执行；不新增任何任务，不发任何设备命令。
   - 扫描 `allTasks` 时跳过 `task.TaskID <= 0`，分别记录每个 `TaskID` 是否出现在本虚屏（`onVirtual[id]`）及是否出现在他屏（`onExternal[id]`），并收集他屏非空包集合 `externalPkgs`：
     - 若 `onExternal[entry.TaskID] && !onVirtual[entry.TaskID]`：**该任务已明确逃逸到主屏/他屏**（若异常快照中同一 `TaskID` 同时出现在本虚屏与他屏，则保持保守不剥离）→ 立即从 `session.Tasks` 移除，并撤销 `entry.Package` 的 `closeEligibility`；
     - 若 `entry.Ownership == TaskBorrowed` 且 `!onVirtual[entry.TaskID] && !onExternal[entry.TaskID]` 且 `!e.transferProtectsLocked(entry.TaskID)`：**借入窗口已彻底消失且无在途迁移保护** → 立即从 `session.Tasks` 移除（不再阻塞 `end(allow_borrowed=false)`）；
     - 若 `entry.Ownership == TaskOwned` 且 `!onVirtual[entry.TaskID] && !onExternal[entry.TaskID]`：**可能为 recent-only** → 保留其 ID 供 `end` 做 `recents` 核验（不计入 live 窗口，不阻塞任何 live 操作；在 `appOpen`/`appClaim`/`reconcileOpenVirtualTask` 写入新条且 `len(session.Tasks) >= 16` 时，调用 `evictInactiveOwnedForCapacityLocked` 按 `session.Tasks` 切片顺序从头向尾淘汰最早一条既不在 `onVirtual` 也不在 `onExternal` 中的非活跃 `TaskOwned` 条目，不依赖可能为零值的 `CreatedAt`，再判断容量拒绝）；
     - 对 `externalPkgs` 中的每个包，若当前存在对应 `closeEligibility` 则立即撤销（主屏已有该包任务时，历史关闭资格即刻失效）。
   - 若有条目被剪枝，锁外触发一次 `e.persistAsync()`（不阻塞请求路径）。
   - 只读查询 `app.list` 允许调用此剪枝函数（只清除已证伪的过期缓存，绝不认领或新增陌生任务，保持只读与零设备写操作）。

### 4.2 `app.open` B2 主屏前台保护与三路双屏归类

仅适用于虚拟屏会话（主屏会话维持原逻辑，不登记任务）：

1. **虚屏优先复用**：
   - 读取 `preAllTasks := dev.TaskList` 后先执行 `reconcileEscapedTasksLocked`，再从 `preDisplayTasks` 选出 `reuse`。
   - 若 `reuse != nil`：走 `FocusTask` → `verifyForeground`。**归属必须按 `effectiveVirtualOwnershipLocked(session, *reuse)` 判定**：若原为 `TaskBorrowed` 则结果与台账均保持 `TaskBorrowed`（绝不覆写为 `owned`）；否则为 `TaskOwned` 并记录（或刷新）到 `session.Tasks`。
2. **B2 主屏前台保护（`reuse == nil` 且未消费 `O`）**：
   - 筛选 `prePrimarySamePkg`：`preAllTasks` 中满足 `task.DisplayID == 0 && task.Package == app && task.TaskID > 0 && (!task.HasUserID || task.UserID == 0)` 的任务（与 `ResolveLauncher --user 0` 同 Android 用户对齐，避免主屏 `userId=999` 分身误挡主身），按 `TaskID` 升序排序。
   - 若 `len(prePrimarySamePkg) == 0`：跳过主屏前台读取，直接进入常规启动（零额外耗时）。
   - 若 `len(prePrimarySamePkg) > 0`：读取 `pFg, pFgErr := e.dev.Foreground(work.Ctx, 0)`：
     - 若 `pFgErr != nil || pFg.State == device.ForegroundUnknown`：消费 `O` 前拒绝 **`409 foreground_unknown`**（`outcome=not_executed`，`details.task_ids` 填 `prePrimarySamePkg` 的 ID 列表），保护无法确认的主屏现场；
     - 若 `pFg.State == device.ForegroundPresent` 且命中主屏同包同用户前台（`pFg.TaskID != nil` 时 `*pFg.TaskID` 在 `prePrimarySamePkg` 中；`pFg.TaskID == nil` 时 `pFg.Package == app`）：消费 `O` 前拒绝 **`409 open_refused_primary_foreground`**（`outcome=not_executed`，`details.task_ids` 填 `prePrimarySamePkg` 的 ID 列表），提示用户正在主屏前台使用该应用，可等切走或显式 `app.claim`；
     - 否则（主屏前台确认是其他应用或 `ForegroundNone`，即 `prePrimarySamePkg` 确在后台）：放行进入 `LaunchApp`。
3. **启动后三路双屏归类（`verifyLaunchedTask` 与 `reconcileOpenVirtualTask`）**：
   - `LaunchApp` 虚拟屏（`displayID > 0`）使用 `-f 0x18800000`（`NEW_TASK | MULTIPLE_TASK | EXCLUDE_FROM_RECENTS`）；主屏（`displayID == 0`）保持 `-f 0x18000000`。
   - 5 轮轮询（`0, 200ms, 400ms, 800ms, 1200ms`）每轮读取全设备 `TaskList`（先清空当轮候选），按优先级判定：
     - **路 1（唯一新建落地虚屏）**：`diffNewPackageTasks` 得 `len(onTarget) == 1` → 立即结束轮询，记为 **`TaskOwned`**，返回 **`executed`**（`reused=false, state_preserved=false, ownership=owned`）。（若 `len(onTarget) > 1` 仍为多任务歧义，返 `504 app_launch_unconfirmed`。）
     - **路 2（唯一原主屏后台任务迁入虚屏，`singleTask` 吸回）**：`len(onTarget) == 0` 时，检查 `prePrimarySamePkg` 中是否有任务此刻已落在 `task.DisplayID == session.Display.ID`（记为 `pulled`）：
       - 若 `len(pulled) == 1`：立即结束轮询，在引擎锁内以 **`TaskBorrowed`（`OriginDisplay = 0`）** 登记入 `session.Tasks`（校验同会话/未撤销/非迁移保护/容量），返回 **`executed`**（`task_id=pulled[0].TaskID, display_id=D, ownership=borrowed, reused=true`，`state_preserved` 比较 `pulled[0].Component` 与启动前主屏快照的 `Component`，同为 `true`、异为 `false`、任一为空为 `null`）。
       - 若 `len(pulled) > 1`：归属歧义，走 `504 app_launch_unconfirmed`。
     - **路 3（未在虚屏落点，留在主屏或落在他屏）**：
       - 若无 `onTarget` 且无 `pulled`，但 `len(elsewhere) == 1`：记候选为 `movedTask = elsewhere[0]` 继续轮询；
       - 若仍无上述三者，但 `prePrimarySamePkg` 中仍有任务留在主屏 `0`（记为 `stillPrimary`）：记候选 `stayedPrimary = stillPrimary` 继续轮询；
       - 全部轮询结束仍未落到虚屏时：
         - 优先 `movedTask != nil` → **`409 application_moved`**（`outcome=uncertain`，`app.task_id=movedTask.TaskID`，`reused=false`）；
         - 其次 `len(stayedPrimary) > 0` → **`409 application_moved`**（`outcome=uncertain`，`details.task_ids` 填留在主屏的升序 ID；若 `len(stayedPrimary) == 1` 同时填 `app.task_id=stayedPrimary[0].TaskID`；统一设 `reused=false`、`state_preserved=null`、省略 `display_id` 与 `ownership`）；
         - 其余 → `504 app_launch_unconfirmed`。
   - **后置兜底对账（`reconcileOpenVirtualTask`）**：在 `LaunchUnknown` / 轮询超时进入 `finishOpenUncertain` 并完成 `appPostObservation` 后，执行一次实时 `TaskList` 核对，同时支持路 1（唯一新建落 `D` → 条件登记 `owned`）与路 2（唯一原主屏任务迁入 `D` → 条件登记 `borrowed`、`reused=true`），均严格保持 `outcome=uncertain` 不改判（遵守硬约束第 8 条）。

### 4.3 `app.close`、`app.handoff`、`app.kill`、`app.claim` 的软所有权判据

| 分支 | 实时双屏判据（虚拟屏会话） | 与既有契约的关系 |
| --- | --- | --- |
| `list` | 剪枝逃逸缓存后，虚屏 `D` 非控制 live 任务除 `borrowed` 外全显示 `owned`；主屏 `0` 全显示 `shared` | 比原契约更一致：消除 `shell` 启动任务的伪 `shared`；仍纯只读、不认领新任务 |
| `close` | 冻结虚屏 `D` 上匹配目标的 live 任务（不再要求预登记 `session.Tasks`），若请求包名或命中的 `task_id` 为 `ControlPackage` 则明确返 `409 control_ui_on_virtual_display`（与 `open`/`claim`/`handoff`/`kill` 一致）；含 `borrowed` 且 `!allow_borrowed` 仍整体 `409 close_refused_borrowed`；每项派发前重验仍在 `D`、非控制 App 且无迁移保护（若已逃主屏则 `task_not_tracked` 不删）；确认移除 `target.ownership == TaskOwned` 窗口时（即使 `session.Tasks` 中 `entry == nil`，校验同活动会话/显示代次、`!transferProtectsLocked`、未转为 `TaskBorrowed` 且安装身份可读）建立 5 分钟 `closeEligibility` | 放开虚屏 `shell` 任务可关且关后同样建立关闭资格；控制 App、`borrowed` 与主屏保护不放松 |
| `handoff` | 虚屏 `D` 上匹配目标的唯一非控制 live 任务均可交还主屏 `0`（不再要求预登记 `session.Tasks`），保留单 leaf root 与 `reclaimGuardLocked` 检查 | 放开虚屏 `shell` 任务可交还主屏；交还后撤销 `closeEligibility` 并清台账 |
| `kill` | 先做逃逸剪枝与 `pruneTransfersLocked`；全设备 `TaskSnapshot` 完整可读；`killOwnershipLocked` 保留 `task.TaskID <= 0`、重复 `TaskID` 与 `task.Package != pkg` 合法性校验，并在命中 `elsewhere` 或任一任务 `effectiveVirtualOwnershipLocked != TaskOwned` 时均调用 `revokeCloseEligibilityLocked(e.session, pkg)`（覆盖二次重验新出现的外部任务）；保持 `kill_refused_task_elsewhere` 优先级高于 `kill_refused_not_owned`；虚屏该包全部 live 任务均须为软 `owned`（不得含 `borrowed`）；虚屏无 live 时仍凭唯一有效 5 分钟 `closeEligibility`；保留控制 App、在途迁移、FGS/播放、`ForceStopAvailable`、安装身份与单次 `force-stop` | 放开虚屏 `shell` 单屏应用可强停；主屏优先、外部资格撤销、借入与播放保护严格不变 |
| `claim` | 读取主屏 `0` 目标后，先执行当前会话逃逸剪枝与 `pruneTransfersLocked`；`claimGuardLocked` 仅拒绝 `transferBlocksReclaimLocked(taskID)` 或 `activeCleanupReferencesTaskLocked(taskID)`（仅检查 `cleanup.State == CleanupPending` 的活跃清理），不再被已停止的 `retired` 记录或陈旧逃逸缓存锁死 | 彻底修复跨会话 `task_lifecycle_busy` 锁死；在途清理/迁移并发保护不放松 |

### 4.4 收尾链（`cleanup`）逃逸跳过与 `task_transfers` 回收

1. **`removeOwnedTasksIdentity` 逐任务逃逸剥离**：
   - 对候选集 `owned`（历史 `Proven` 任务 ∪ `checkedTaskIDs` ∪ 当前虚屏 `D` live 任务）：
     - 首次读取全设备 `TaskList` 后，凡 `place, present := live[id]; present && place != displayID` 的 `id`，立即从 `owned` 删除并跳过（不调用 `RemoveTask`，不计入 `checkedTaskIDs` 残留，不中止循环）；
     - 每项派发 `RemoveTask(id)` 前的近派发重读若发现该 `id` 已迁至他屏（`t.DisplayID != displayID`），同样从 `owned` 删除并 `continue`，绝不跨屏误删，也不中止其余任务清理。
   - 若剥离已逃逸任务后 `owned` 为空且虚屏 `D` 实测无 live 任务 → 返回 `tasksOK = true, recentsOK = true, checked = nil`（上层据此置 `Tasks = confirmed, Recents = not_applicable`）；若 `owned` 非空且其余任务移除后均不在 `live` 与 `recents` → `Tasks = confirmed, Recents = confirmed`。
   - 保护池仍生效：受在途 `transferProtected(id)` 保护、且仍在本虚屏 `D` 上的任务不删除，仍保持未确认（保护进行中的跨屏迁移语义不变，与现有单测 `TestTransferPoolExcludesLiveScanAndDeletes` 一致）。
   - **同步放开已停止退休记录的任务冲突检查（`cleanupTaskConflictLocked`）**：[cleanup.go:742](../../../internal/engine/cleanup.go#L742) 将遍历退休记录的条件由 `r.cleanup.State != protocol.CleanupComplete` 收敛为 `r.cleanup != nil && r.cleanup.State == protocol.CleanupPending`，避免旧会话 `CleanupUnconfirmed` 残留的 `r.session.Tasks` 阻塞后续合法 `claim` 同一 `TaskID` 的新会话收尾；`cleanupDisplayConflictLocked` 保持现行语义不变（维持同 display ID 复用保护与 `TestRetiredDisplayReusePreventsTaskDeletion`）。
2. **`task_transfers` 确定性回收（`pruneTransfersLocked(now, currentBootID)`）**：
   - `Engine` 缓存最近一次已证实的设备 `lastBootID`（在 `Start`、`beginUIDispatch`、`transferIdentity`、`cleanupIdentity` 成功读取有效 `BootIdentity` 时更新，供锁内调用零 I/O 读取；尚无缓存时为空串，跳过跨 boot 判断）。
   - `releaseTransferLocked`（[app_transfer.go:136](../../../internal/engine/app_transfer.go#L136)）改调 `activeCleanupReferencesTaskLocked`（仅在存在活跃 `CleanupPending` 引用该 `LeafTaskID` 时暂留 `TransferReleased`，否则立即删除）。
   - `recoveryRetire` 恢复上一代进程落盘的 `e.transfers` 时，将未完成派发的 `TransferPrepared` 归一为 `TransferNotDispatched`、将不确定派发窗口的 `TransferMayDispatch` 归一为 `TransferUnknown`（保留原 `CreatedAt`），避免同 boot 重启后永久占槽。
   - 在 `finishCleanup`、`trimRetiredLocked`、`recoveryRetire`、`housekeeping`（每秒时钟）、`killOwnershipLocked` 以及 `claim`/`handoff` 容量检查前执行 `pruneTransfersLocked(now, e.lastBootID)`：
     - `TransferReleased` / `TransferNotDispatched` / `TransferTerminated`：无活跃 `CleanupPending` 引用其 `LeafTaskID` 即删除。
     - 任意旧条目若 `record.BootID != "" && currentBootID != "" && record.BootID != currentBootID`（跨手机重启，旧 TaskID 归属边界已失效）：立即删除。
     - `TransferUnknown`：若无活跃 `CleanupPending` 引用、原会话已非活跃、`!record.CreatedAt.IsZero()` 且 `now.Sub(record.CreatedAt) >= transferUnknownTTL`（固定 `5 * time.Minute`，与 `closeEligibilityTTL` 一致；零时间戳夹具不按 TTL 误删）：自动删除并记白名单事件 `transfer.pruned`。
     - 同步补齐：`appHandoff` 写入 `LedgerTransfer` 时复用 `session.InputIdentity.BootID`（为空则在消费 `O` 前调 `transferIdentity` 补读），使跨 boot 回收对入站与出站均生效。

### 4.5 `end` 借入任务保护（`allow_borrowed`）

1. **请求与严格解码**：
   - `POST /api/end` 与 MCP `end` 请求对象：
     - `reference`：必填非空 `O`/`P` 字符串（同现状）；
     - `allow_borrowed`：可选布尔，省略默认 `false`；显式 `null`、非布尔类型或未知/重复/大小写变体键一律 `422 invalid_request` 拒绝。
2. **准入判定（纯内存、零设备 I/O）**：
   - 仅当解析出的 `session` 满足 `session.State != SessionEnded && session.Mode == "virtual" && !req.AllowBorrowed` 时检查 `session.Tasks`：
     - 收集所有 `task.Ownership == TaskBorrowed` 的 `TaskID`（升序去重，记为 `borrowedIDs`）。
     - 若 `len(borrowedIDs) > 0`：
       - **不撤销会话、不退役 `O`、不启动清理、不写盘、不等待设备**；
       - 调用 `finishWithError` 后显式补齐响应投影：`TargetReference = reference`、`IncludeSession = true`、`Session = 当前 active 视图`、`Cleanup = nil`（HTTP `409`、`error.code = "end_refused_borrowed"`、`outcome = "not_executed"`、`phase = "admission"`、`Recovery = nil`）；且在 `status(P)` 与重复 `P` 重放（[end.go:190](../../../internal/engine/end.go#L190)、[engine.go:1457](../../../internal/engine/engine.go#L1457)）中，对 `Outcome == OutcomeNotExecuted && Error.Code == CodeEndBorrowed` 的记录保持 `Cleanup = nil`，不混入后续另一 `P` 结束会话产生的清理快照；
       - `error.details` 携带现有白名单字段：`{"task_ids": borrowedIDs, "retry_parameter": "allow_borrowed"}`；
       - `error.message` 明确提示：“会话仍有从主屏借入的任务未交还，请先用 app.handoff 归还，或传 allow_borrowed=true 强制结束并清理”。
   - 若 `session.State == SessionEnded`（重复 `end` 观测收尾进度）或 `session.Mode == "primary"` 或 `req.AllowBorrowed == true`：不拦截，完全按既有 `end` 语义立即撤权并返回。
   - **非 `End` 入口**：租约到期（`housekeeping`）、用户 `STOP`（`bindStopLocked`）、App 实例变更、断连、丢屏、服务退出均不走 `allow_borrowed` 门禁，直接撤权清理。
   - **MCP 取消包装**：`internal/mcp/server.go` 的 `cancelled()` 自动发出的有界 `end(P)` 必须显式传 `AllowBorrowed: true`，保证取消调用永远不被借入任务挡住。
3. **`recovery` 投影**：
   - `CodeOpenPrimaryForeground` 加入 `appRefusalCodes`（前置业务拒绝，`recovery = nil`，原 `O` 保持 `ready` 可继续操作）；
   - `CodeForegroundUnknown` 在 `app.open` 未认领前置拒绝路径沿用既有 `appPlan` 默认规则输出 `recovery(entry=retry, reference=O, input_state=effective)`（允许调用方在瞬态读取恢复后用原 `O` 重试，与 `open_refused_primary_foreground` 的 `recovery = nil` 区分）；
   - `endPlan` 对 `CodeEndBorrowed` 返回 `nil`（与 `close_refused_borrowed` 一致，由 `details.retry_parameter` 与 `task_ids` 指引下一步）。

---

## 5. 算法

### 5.1 `app.open`（虚拟屏 B2）流程

```text
appOpen(ctx, op, req):
  t0  [锁内] appStaticCheckLocked + ControlPackage 检查（未消费 O）
  t1  acquireWork(op, WorkAppAction)
  t2  preAllTasks, err := dev.TaskList(work.Ctx)
      if err != nil -> finishAppError(503 device_unavailable)
      [锁内] reconcileEscapedTasksLocked(session, preAllTasks)
      preDisplayTasks := tasksOnDisplay(preAllTasks, session.Display.ID)
      vFg, _ := dev.Foreground(work.Ctx, session.Display.ID)
      reuse := selectReusableTask(preDisplayTasks, app, session.Display.ID, vFg)

  t3  if reuse != nil:
        // 复用虚屏已有任务，不碰主屏
        [锁内] reuseOwnership := effectiveVirtualOwnershipLocked(session, *reuse)
        if reuseOwnership == TaskOwned && isNewSessionTask(session, reuse.TaskID):
            appCapacityRefusalLocked(...) // 满16时先尝试淘汰非live旧owned，仍满才拒
        [锁内] claimObservationLocked (O: ready -> claimed)
        ProbeDisplay + detachedWorkRevoked 重验
        FocusTask(reuse.TaskID) -> verifyForeground
        if ok:
            if reuseOwnership == TaskOwned -> rememberTask(session, *reuse, true)
            return finishAppExecuted(..., Ownership: reuseOwnership, Reused: true)
        else -> finishAppUncertainWork(CodeTaskFocus)

  t4  // reuse == nil：虚屏无同包窗口
      component, found, err := ResolveLauncher(work.Ctx, app)   // --user 0
      if !found -> finishAppError(409 app_not_found)
      prePrimary := primaryUserZeroTasks(preAllTasks, app)      // DisplayID==0 && (!HasUserID || UserID==0)
      if len(prePrimary) > 0:
          pFg, pFgErr := dev.Foreground(work.Ctx, 0)
          if pFgErr != nil || pFg.State == ForegroundUnknown:
              return finishAppError(409 foreground_unknown, details={task_ids: ids(prePrimary)})
          if primaryForegroundMatches(pFg, app, prePrimary):
              return finishAppError(409 open_refused_primary_foreground, details={task_ids: ids(prePrimary)})
          // 确认主屏该包在后台，放行尝试在虚屏启动

  t5  [锁内] 容量预检（满16先淘汰非live旧owned） + claimObservationLocked
      ProbeDisplay + detachedWorkRevoked 重验
      beginUIDispatch("launch") -> LaunchApp(display=D, component, flags=0x18800000) -> recordUIReceipt
      if NotDispatched -> finishOpenNotDispatched
      if LaunchRejected/NotStarted -> finishAppError(503 app_launch_failed)
      if LaunchUnknown/DispatchUnknown/err != nil:
          markDispatchUnknown -> finishOpenUncertain(reconcileOpenVirtualTask 支持路1与路2)

  t6  outcomeKind, task, extraIDs := verifyLaunchedTaskV2(work, session, app, preAllTasks, prePrimary)
      switch outcomeKind:
        case LaunchNewOnTarget:        // 路1：唯一新建落虚屏
          clearDispatchUnknown; rememberTask(session, *task, TaskOwned)
          return finishAppExecuted(Ownership=owned, Reused=false, StatePreserved=false)
        case LaunchPulledFromPrimary:  // 路2：原主屏后台唯一任务被 singleTask 吸进虚屏
          clearDispatchUnknown; rememberBorrowedTask(session, *task, origin=0)
          return finishAppExecuted(Ownership=borrowed, Reused=true, StatePreserved=cmpComponent(pre, task))
        case LaunchMovedElsewhere:     // 路3a：新建落他屏
          clearDispatchUnknown
          return finishAppUncertainWork(409 application_moved, task_id=task.TaskID)
        case LaunchStayedOnPrimary:    // 路3b：虚屏无任务，原任务留在主屏
          clearDispatchUnknown
          return finishAppUncertainWork(409 application_moved, details={task_ids: extraIDs})
        default:                       // 无确定落点或歧义
          markDispatchUnknown
          return finishOpenUncertain(504 app_launch_unconfirmed)
```

### 5.2 用户主屏干扰时间轴示意

```text
场景 1（逃逸 → end → 新会话 claim）：
t0  虚屏 D 打开 App X (#41) -> session.Tasks=[#41 owned]
t1  用户在主屏点开 X -> Android 将 #41 迁到 display=0
t2  agent 调 app.list(session) -> 实时快照见 #41@d0 -> 剪枝 #41；虚屏列表为空
t3  agent 调 end -> removeOwnedTasksIdentity 见 #41@d0（即使未先调 list）-> 剥离跳过 #41，清虚屏其余任务 -> cleanup=complete
t4  新会话 start + app.claim(#41) -> 无活跃 CleanupPending 且无在途 MoveTask -> 成功将 #41 借入新虚屏（borrowed）

场景 2（shell 启动虚屏 App → close/kill）：
t0  agent 调 shell: am start -d D com.foo/.Main -> 虚屏 D 出现 #52
t1  agent 调 app.list(session) -> 软所有权判定 #52@D 非 borrowed -> 返回 ownership=owned
t2  agent 调 app.close(#52) 或 app.kill(com.foo) -> 实时双屏确认主屏无 com.foo、虚屏全软 owned -> 成功执行

场景 3（end 借入保护）：
t0  agent claim 主屏 #61 到虚屏 D -> session.Tasks=[#61 borrowed]
t1  agent 调 end(ref)（allow_borrowed 默认 false）-> 纯内存瞬间返 409 end_refused_borrowed(task_ids=[61], retry_parameter="allow_borrowed")，会话仍 active
t2a agent 调 app.handoff(#61) 还回主屏 -> 再调 end(ref) -> 正常结束
t2b 或 agent 调 end(ref, allow_borrowed=true) -> 立即撤权并启动收尾（收尾前仍重验双屏，若 #61 此刻已被用户拉回主屏则跳过保护）
t2c 若中途发生 STOP / 租约到期 / MCP 请求取消 -> 直接撤权收尾，不拦截
```

### 5.3 撤销、超时与异常行为

- **STOP / 工作撤销**：`app.open`/`close`/`handoff`/`kill`/`claim` 撤销语义与既有不变式完全一致——未派发返 `not_executed`（`control_revoked`），已派发未确认返 `uncertain`，迟到结果不得修改新会话状态。
- **`TaskList` 不可读 / `TaskSnapshot.Complete == false`**：所有写操作与 `kill` 保持保守拒绝（`503 device_unavailable`），绝不跳过对账或猜测主屏为空；`cleanup` 读失败记 `tasks/recents = unconfirmed`（在 12s 三轮预算内重试，预算耗尽停止且不阻塞新 `start`）。
- **`app.open` B2 读主屏前台超时/失败**：因主屏已确认存在同包任务且无法证明不在前台，消费 `O` 前返 `409 foreground_unknown`（`outcome=not_executed`），原 `O` 保持可用。
- **`end` 在会话已结束或引用未知时**：沿用既有幂等/终态/未知引用路径，绝不触发 `end_refused_borrowed`。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| [internal/protocol/requests.go](../../../internal/protocol/requests.go)、[encode.go](../../../internal/protocol/encode.go) | `EndRequest` 新增 `AllowBorrowed bool`；`DecodeEnd` 严格解析可选布尔 `allow_borrowed`（拒 `null`/类型错/未知键）；`EndRequest.Encode` 条件输出 `allow_borrowed` |
| [internal/protocol/errors.go](../../../internal/protocol/errors.go) | 新增 `CodeEndBorrowed = "end_refused_borrowed"` 与 `CodeOpenPrimaryForeground = "open_refused_primary_foreground"`，均映射 HTTP `409` |
| [internal/android/launch.go](../../../internal/android/launch.go) | 区分 `launchFlagsPrimary = "0x18000000"` 与 `launchFlagsVirtual = "0x18800000"`（`displayID > 0` 追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`） |
| [internal/engine/app.go](../../../internal/engine/app.go)、[engine.go](../../../internal/engine/engine.go) | `Engine` 新增 `lastBootID` 缓存及 `housekeeping` 中的 `pruneTransfersLocked` 调用；`app.go` 新增 `effectiveVirtualOwnershipLocked`（对 `ControlPackage` 返 `TaskShared`）、`reconcileEscapedTasksLocked`（带会话/代次重验、双屏冲突保守保护与在途 `transferProtectsLocked` 守卫）、`evictInactiveOwnedForCapacityLocked`（按切片头顺序淘汰非 live 旧 `TaskOwned`）与 `activeCleanupReferencesTaskLocked` |
| [internal/engine/app_query.go](../../../internal/engine/app_query.go) | `appList` 读取全设备 `TaskList` 后执行逃逸剪枝，按 `effectiveVirtualOwnershipLocked` 投影虚拟屏任务（非控制、非 `borrowed` 一律 `owned`） |
| [internal/engine/openapp.go](../../../internal/engine/openapp.go) | `appOpen` 复用分支保留既有 `borrowed` 归属；新建分支在 `len(prePrimarySamePkg) > 0` 时增设 B2 主屏前台保护；`verifyLaunchedTask` 与 `reconcileOpenVirtualTask` 实现三路双屏归类（新建 `owned` / 吸回 `borrowed` / 留主屏 `application_moved` 且统一 `reused=false`）；新增 `rememberBorrowedTask`（含容量淘汰接入） |
| [internal/engine/app_close.go](../../../internal/engine/app_close.go) | `freezeCloseTargets` 与 `revalidateCloseTarget` 改按实时虚屏软所有权判定并显式对 `ControlPackage` 返 `409 control_ui_on_virtual_display`（放开虚屏 `shell` 任务，保留 `borrowed` 与迁移保护；已逃主屏则拒绝不删并剪枝）；第 184-187 行同步支持 `entry == nil` 的软 `owned` 窗口建立 5 分钟 `closeEligibility` |
| [internal/engine/app_transfer.go](../../../internal/engine/app_transfer.go) | `claimGuardLocked` 改查 `transferBlocksReclaimLocked` 与 `activeCleanupReferencesTaskLocked`（不再被已停止 `retired` 锁死）；`releaseTransferLocked` 改调 `activeCleanupReferencesTaskLocked`；`appClaim` 容量预检接入 `evictInactiveOwnedForCapacityLocked`；`appHandoff` 改按虚屏软所有权放行并补填 `LedgerTransfer.BootID`；新增 `pruneTransfersLocked`（带 `!CreatedAt.IsZero()` 守卫）并接入容量检查与释放路径 |
| [internal/engine/app_kill.go](../../../internal/engine/app_kill.go) | `killOwnershipLocked` 接入逃逸剪枝与 `pruneTransfersLocked`，保留无效/重复 `TaskID` 与包名校验，命中 `elsewhere` 或非软 `owned` 均撤销 `closeEligibility` 且保持 `kill_refused_task_elsewhere` 优先于 `kill_refused_not_owned` |
| [internal/engine/cleanup.go](../../../internal/engine/cleanup.go)、[retirement.go](../../../internal/engine/retirement.go) | `removeOwnedTasksIdentity` 首次与近派发重验发现逃逸至他屏任务时从 `owned` 剥离跳过并记 `cleanup.task_escaped`，继续清理其余任务；`cleanupTaskConflictLocked`（`:742`）收敛为仅检查 `r.cleanup.State == CleanupPending`；`recoveryRetire` 归一上一代 `TransferPrepared`/`TransferMayDispatch`；`finishCleanup`/`trimRetiredLocked`/`recoveryRetire` 调用 `pruneTransfersLocked` |
| [internal/engine/end.go](../../../internal/engine/end.go)、[recovery.go](../../../internal/engine/recovery.go) | 保留 `Engine.End(agent, p, reference)` 兼容包装，新增 `Engine.EndWithOptions(agent, p, req)`；活跃虚拟会话含 `borrowed` 且 `!AllowBorrowed` 时纯内存返 `409 end_refused_borrowed` 并显式填充 `IncludeSession`/`Session`/`TargetReference`/`Cleanup=nil`（重放与 `status(P)` 保持 `Cleanup=nil`）；`recovery.go` 将 `CodeOpenPrimaryForeground` 加入 `appRefusalCodes`，`endPlan` 对 `CodeEndBorrowed` 返 `nil` |
| [internal/httpapi/server.go](../../../internal/httpapi/server.go) | `end` handler 改调 `s.engine.EndWithOptions(s.cfg.AgentName, p, req)` |
| [internal/client/client.go](../../../internal/client/client.go) | 保留 `End(ctx, ref, opts...)`（默认 `allow_borrowed=false`），新增 `EndWithOptions(ctx, req, opts...)`（支持显式 `allow_borrowed`） |
| [internal/mcp/schema.go](../../../internal/mcp/schema.go)、[server.go](../../../internal/mcp/server.go)、[schema_test.go](../../../internal/mcp/schema_test.go) | `end` schema 增加 `allow_borrowed` 并精简更新 `end`/`app` 描述（守住 `15000 B` / `17500 B` 发现预算及 `schema_test.go:244-273, 327-333` 矩阵断言）；`prepareCall("end")` 透传 `AllowBorrowed`；`cancelled()` 自动 `end(P)` 显式传 `AllowBorrowed: true` |
| [internal/eventlog/log.go](../../../internal/eventlog/log.go) | 复用既有白名单键（`origin`/`display_id`/`count`/`reason`/`code`），无需新增自由文本键 |
| `scripts/mcp-probe/` | 同步工具目录指纹、契约 `43` 与 `app_suite.go`、`catalog_test.go`、`app_matrix_test.go`、`result_semantics.go`（覆盖 `end_refused_borrowed`、`allow_borrowed=true`、`open_refused_primary_foreground` 与软所有权） |
| [release/versions.json](../../../release/versions.json) 与生成脚本产物 | 推进 `contract_version` `42 → 43`、拟 `release_version` `0.53.0 → 0.54.0`、`android_version_code` `55 → 56`，运行 `./scripts/generate-version.ps1` |
| `docs/` 与 [README.md](../../../README.md) | 见 §6.5 |

### 6.2 配置与取值

| 策略 | 取值 | 依据与校验 |
| --- | --- | --- |
| 虚拟屏 `LaunchApp` flags | `0x18800000`（`NEW_TASK \| MULTIPLE_TASK \| EXCLUDE_FROM_RECENTS`） | 主屏保持 `0x18000000`，仅 `displayID > 0` 生效；内部常量，不对外暴露开关 |
| `end.allow_borrowed` 默认值 | `false` | 与 `app.close.allow_borrowed`、`app.kill.allow_stop_playback` 保持一致的安全默认；仅合法布尔，拒 `null` |
| `transferUnknownTTL` | `5 * time.Minute` | 与 `closeEligibilityTTL`（[app_eligibility.go:11](../../../internal/engine/app_eligibility.go#L11)）同量级；仅在无活跃清理且原会话已结束时触发回收；跨 boot 立即回收 |
| `session.Tasks` 上限 / `MaxAppTransfers` | 保持 `16` / `16` | 不扩大账本分区预算（仍严守 v5 `64 KiB`）；通过逃逸剪枝与转移回收消除虚假满载 |

### 6.3 日志与可观测性

- 新增白名单事件（仅使用 [eventlog/log.go](../../../internal/eventlog/log.go#L63-L108) 既有允许键，绝不写包名、任务标题、命令或原始输出）：
  - `cleanup.task_escaped`（`origin`, `display_id`, `count`）：收尾跳过已逃逸至他屏的任务数；
  - `app.tasks_reconciled`（`origin`, `display_id`, `count`）：活跃会话对账剪枝条数（仅 `count > 0` 时记录 `Info`）；
  - `transfer.pruned`（`count`, `reason`：`released`/`boot_changed`/`expired`）：迁移保护池回收计数。
- 对外结构化响应仅使用受控错误码与既有白名单 `details` 键（`task_ids`、`retry_parameter`）。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 1） | 保持；软所有权判定、对账剪枝与 `end` 门禁均由 `internal/engine` 唯一持有 |
| STOP/`end` 不等待（硬约束 2） | 保持；`end(allow_borrowed=false)` 为纯内存检查，零设备 I/O；STOP、租约到期与 MCP 取消均直接放行 |
| `O` 单向消费、`P` 不重放（硬约束 3） | 保持；`open_refused_primary_foreground` 与 `foreground_unknown` 发生在认领 `O` 之前，不消耗 `O` |
| 提交条件化与短锁（硬约束 4/5） | 保持；双屏查询与前台读取均在锁外执行，提交与剪枝在短锁内重验会话/代次 |
| 严格 JSON 接入（硬约束 6） | 保持；`end.allow_borrowed` 严格校验类型、禁止 `null`/未知键/重复键/大小写变体 |
| 事实分层（硬约束 8） | 保持；`app.open` 派发后留在主屏或回执未知绝不改判为 `not_executed` 或 `executed`；后验兜底收编不改写 `uncertain` |
| 恢复屏障与非永久封锁（硬约束 9） | 加强；消除退休任务跨会话锁死 `claim` 及 `task_transfers` 永久满载两处长期封锁 |
| 日志白名单与账本边界（硬约束 10/11） | 保持；不写包名或内容入志，账本保持 v5 `64 KiB` 上限 |

### 6.5 契约与文档影响

- **契约前进**：共同 `contract_version` `42 → 43`（`EndRequest` 新增 `allow_borrowed`，新增 `end_refused_borrowed` 与 `open_refused_primary_foreground`，`app` 归属与 `open` 行为语义变化）。
- **需同步修订的正式文档**：
  - [docs/interface.md](../../../docs/interface.md)：§2 HTTP 409 码表与错误说明、§7 `POST /api/end` 参数与 `end_refused_borrowed` 语义、§12 `POST /api/app` 软所有权、B2 主屏前台保护、三路归类与收尾逃逸口径；
  - [docs/architecture.md](../../../docs/architecture.md)：§3 `app` 折叠块（软所有权、逃逸剪枝、B2 与转移回收）、§6 `end` 借入保护与收尾逃逸跳过、§10 版本号；
  - [docs/mcp.md](../../../docs/mcp.md)：`end` 工具参数/取消语义与 `app` 归属描述、发现预算基线；
  - [docs/client.md](../../../docs/client.md)：`EndWithOptions` 与 `contract_version=43`；
  - [docs/integration.md](../../../docs/integration.md)、[docs/release.md](../../../docs/release.md)、[docs/runbook.md](../../../docs/runbook.md)、[docs/quickstart.md](../../../docs/quickstart.md)、[docs/phone-operations.md](../../../docs/phone-operations.md)、[docs/control-protocol.md](../../../docs/control-protocol.md)、[README.md](../../../README.md)：核对契约版本号与任何涉及 `app`/`end` 归属、清理或强停前置条件的表述，避免漂移。
- 实施提交前由独立只读文档审计 subagent 审核全部受改动的 `docs/` 文件（遵循硬约束第 15 条）。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

1. 用户从主屏最近任务或桌面打开虚拟屏运行中的 App 后：当前会话 `app.list` 即刻反映逃逸、`end` 跳过已逃逸任务并正常清干净同屏其余任务（`cleanup=complete`）、新会话 `app.claim` 可直接借回而不再卡在 `task_lifecycle_busy`。
2. Agent 通过 `shell`（`am start --display <D>`）在虚拟屏启动的应用，无需经过 `app.open`，即可在 `app.list` 正确显示 `owned`，并可直接被 `close`/`handoff`/`kill` 管理。
3. 用户正在主屏前台使用某 App 时，虚拟屏 `app.open` 前置拒绝保护用户不被抢屏（且不消耗 `O`）；主屏仅后台挂着该 App 时，支持多实例的应用仍可虚屏独立新开 `owned`，`singleTask` 被吸回的任务自动标 `borrowed` 受保护，留在主屏的任务明确返回 `application_moved` 而不再笼统 `504`。
4. Agent 主动 `end` 时若忘记归还 `borrowed` 任务，立刻收到带 `task_ids` 与 `retry_parameter="allow_borrowed"` 的受控提醒；STOP/到期/故障/MCP 取消不受阻塞。
5. 长期运行后 `task_transfers` 不再因历史条目累积耗尽 16 槽。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| `shell` 绕过 `app.open` 执行 `am start -d <D>` 时，若把主屏后台 `singleTask` 任务隐式吸进虚屏，引擎会按虚屏实时在场将其视为 `owned` | `shell` 是自由命令通道，引擎无启动前双屏基线可证明该 `TaskID` 原属主屏；此时主屏已无该任务，用户已确认接受此边界 |
| 部分 OEM/App 忽略 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`，或用户从桌面图标/通知栏拉起同包应用 | Android 厂商策略与系统入口不可由外部 flag 完全禁止；本提案以双屏软所有权状态机作为兜底，不依赖该 flag 百分之百生效 |
| 虚拟屏新建（带 `EXCLUDE_FROM_RECENTS`）的 `owned` 任务在被显式 `handoff` 到主屏后，退后台可能不显示在系统最近任务卡片中 | `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS` 绑定在 Task 意图上；从主屏 `claim` 而来的 `borrowed` 任务不带该 flag，交还后最近任务卡片完全正常 |
| `end(allow_borrowed=false)` 采用纯内存校验：若用户刚从最近任务拉走 `borrowed` 任务且 Agent 期间未调过任何 `app` 工具，首次 `end` 仍会按内存台账提示一次 | 为遵守 `end` 不等待设备 I/O 的硬约束（第 2 条）；Agent 调一次 `app.list` 对账或传 `allow_borrowed=true` 即可立即结束，且后台收尾前仍会实时核验双屏、绝不误删主屏任务 |
| 并发竞态：`app.open` B2 通过主屏前台检查后、到 `am start` 到达 Android 的毫秒窗口内，用户恰好切到主屏该应用 | 外部用户交互与设备命令之间存在物理时间差，无法原子冻结 Android 窗口管理器 |

### 7.3 成本

- **常规无主屏同包冲突的 `app.open`**：0 次额外设备调用、0ms 额外延迟。
- **主屏存在同包任务时的 `app.open`（B2）**：多 1 次只读 `Foreground(display=0)` 查询（同机实测通常数十至百余毫秒），由该次 `app.open` 承担。
- **`app.list`/`close`/`handoff`/`kill`/`claim`**：均复用既有单次 `TaskList`/`TaskSnapshot` 读取，仅增加微秒级内存 map 对账剪枝，零额外设备 I/O。
- **`end`**：纯内存遍历 `session.Tasks`（≤16 项），微秒级，零额外设备 I/O。
- **日志与账本**：仅在真实发生逃逸、对账剪枝或迁移回收时写 1 条白名单事件；账本大小净减（剪枝逃逸项与回收旧 `task_transfers`）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| **场景一回归（逃逸 → 对账 → `end` → 新会话 `claim` → 新会话 `end`）** | 虚屏 `owned` 任务 `#41` 逃至主屏 `0` 后：`app.list(session)` 不再含 `#41` 且剪枝缓存；同屏另有一任务 `#42` 时 `end` 跳过 `#41`、删除 `#42` 且 `cleanup=complete`；即使旧会话 1 因其他原因停在 `CleanupUnconfirmed`（仍记录 `#41`），新会话 2 `app.claim(#41)` 成功且新会话 2 `end(allow_borrowed=true)` 收尾不再被旧 `CleanupUnconfirmed` 的 `cleanupTaskConflictLocked` 阻塞（**反向对照**：回退本改动则会话 1 `end` 返回 `unconfirmed`、`#42` 未删、会话 2 `claim` 报 `task_lifecycle_busy` 或会话 2 `end` 因冲突失败） |
| **场景二回归（`shell` 虚屏启动任务全套管理与控制 App 拒绝）** | 虚屏 `D` 上未在 `session.Tasks` 登记的 live 任务 `#88`：`app.list(session)` 返回 `ownership=owned`；`app.close(#88)` 成功并建立 5 分钟 `closeEligibility`（紧随其后的 `app.kill(pkg)` 成功）；`app.handoff(#88)` 与主屏无同包时的 `app.kill(#88)` 均成功；主屏有同包时 `kill` 仍报 `kill_refused_task_elsewhere` 且同步撤销 `closeEligibility`；目标指向 `ControlPackage` 时 `app.close` 明确返 `409 control_ui_on_virtual_display` |
| **`app.open` B2 全分支矩阵** | 1) 虚屏复用既有 `borrowed` 任务保持 `ownership=borrowed`；2) 主屏前台正在用该包 → 消费 `O` 前返 `409 open_refused_primary_foreground` + `details.task_ids`，`O` 仍 `ready`、`recovery=nil`；3) 主屏有同包但 `Foreground(0)` 未知 → `409 foreground_unknown`，`O` 仍 `ready`、`recovery=retry(O,effective)`；4) 主屏仅后台挂同包（同 user 0）→ 新建返回 `owned`、`singleTask` 吸回原任务自动标 `borrowed`（`reused=true` + 比较 `state_preserved`）、留在主屏返 `409 application_moved`（`reused=false` + `details.task_ids`）；5) 主屏仅 `userId=999` 分身在前台不误挡 `user 0` 启动；6) `LaunchUnknown` 后置兜底同时覆盖新建 `owned` 与吸回 `borrowed` |
| **`end` `allow_borrowed` 全分支与严格解码** | 1) 活跃虚屏含 `borrowed` 且省略/`allow_borrowed=false` → 零 I/O 返 `409 end_refused_borrowed`（`task_ids` + `retry_parameter="allow_borrowed"`、`IncludeSession=true`、`Session=active`、`Cleanup=nil`），会话保持 `active`、`O` 仍可用；2) 随后新 `P2` 结束会话后，重放/查询原 `P1` 仍保持 `Cleanup=nil`；3) 传 `allow_borrowed=true` → 立即撤权收尾；4) 重复 `end` 已结束会话不拦截；5) STOP / 租约到期 / 断连不受阻；6) `allow_borrowed: null` / 字符串 / 未知键 → `422 invalid_request`；7) MCP 取消包装自动发出的 `end(P)` 带 `allow_borrowed=true` 并在含 `borrowed` 时成功撤权 |
| **`task_transfers` 回收与活跃清理保护对照** | `CleanupPending` 进行中时同 `TaskID` 的 `claim` 仍返 `task_lifecycle_busy`、`TransferReleased` 暂留保护；清理 `complete`/`unconfirmed` 后 `TransferReleased` 即刻回收、新 `claim` 成功；同 boot 重启后上一代 `TransferPrepared`/`TransferMayDispatch` 经 `recoveryRetire` 归一并按规则回收；跨 boot 与超 5 分钟的 `TransferUnknown`（非零 `CreatedAt`）在 `housekeeping` 与准入前自动回收，连续 20 次迁移不再触发 `app_capacity_exceeded` |
| **虚拟屏 vs 主屏 `LaunchApp` flags** | `displayID > 0` 发出 `-f 0x18800000`；`displayID == 0` 保持 `-f 0x18000000` |
| **既有硬所有权契约测试迁移** | 明确同步 [app_lifecycle_test.go:68](../../../internal/engine/app_lifecycle_test.go#L68)（未登记虚屏任务由 `shared` 迁为 `owned`）、[app_lifecycle_test.go:520-539](../../../internal/engine/app_lifecycle_test.go#L520-L539)（改为验证逃逸剪枝放行与活跃 `CleanupPending` 阻塞双重对照）、[openapp_test.go:324-359](../../../internal/engine/openapp_test.go#L324-L359)（`TestAppOpenMovedPrimaryTaskNotOwned` 按 B2 路 2 迁为 `executed` + `TaskBorrowed` + `reused=true`，并补主屏前台拒绝反向对照）、[recovery_entry_test.go](../../../internal/engine/recovery_entry_test.go)（补 `CodeOpenPrimaryForeground`、`CodeForegroundUnknown` 与 `CodeEndBorrowed`）、`internal/mcp` 发现字节预算与指纹测试 |

### 8.2 实机/系统级

由主代理亲自执行（遵循硬约束第 19、24 条）：

1. **全量 Go 测试**：先收敛代码与文档，再集中运行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`go vet ./...`、`./scripts/generate-version.ps1 -Check` 与 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`。
2. **发布构建与清单核验**：从干净提交构建正式签名单 APK（含手机设备服务与 HTTP MCP）和 Windows `build/mcp-probe.exe`，经 `./scripts/verify-manifest.ps1` 核验双清单 `PASS`。
3. **手机同签名覆盖安装**：覆盖安装控制 APK（保留 App 私有数据/密钥/消息），核验 `/health` 返回新 `release_version` 与 `contract_version=43`。
4. **最小实机闭环（覆盖本次真实变更）**：
   - 场景一（逃逸恢复闭环）：虚屏 `app.open` 打开受控应用（并顺带检查 `EXCLUDE_FROM_RECENTS` 在本机的真实表现）→ 在主屏主动拉起同一应用使其逃逸到主屏 `0` → 核对 `app.list(session)` 与 `app.list(primary)` → `end` 确认 `cleanup=complete` → 新会话 `app.claim` 成功借回；
   - 场景二（`shell` 虚屏软所有权闭环）：虚屏 `shell` 执行 `am start --display <D>` → `app.list(session)` 显示 `owned` → `app.close` 成功移除；
   - 场景三（B2 主屏前台保护与 `end` 借入保护闭环）：主屏前台打开某应用时虚屏 `app.open` 返 `409 open_refused_primary_foreground` 且原 `O` 仍可用；`claim` 借入任务后 `end`（默认）返 `409 end_refused_borrowed` 且会话仍 `active`，随后 `handoff` 还回主屏再 `end` 成功（另测一次 `end(allow_borrowed=true)` 直接结束）。
5. **Windows 独立探针验证**：经 `adb forward` 转发手机服务端口（`18880`）与 HTTP MCP 端口（`18882`），以新构建替换的 `build/mcp-probe.exe` 独立验证手机 HTTP MCP 全流程 `PASS`。依赖 Agent 宿主配置与重连由用户处理。

### 8.3 记录

实现与验证结果写入 `maintenance/verification/app-lifecycle-soft-ownership-and-primary-precedence.md`，注明实现提交 hash、构建与清单指纹、真机型号与环境、实际命令与真实输出、先红/反向对照结论，并区分磁盘替换、独立进程探针结果与依赖方切换边界。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 所有权核心模型 | 实时双屏事实优先 + 虚拟屏软所有权 + 原则上以主屏为准（2026-12-06 用户确认） |
| `app.open` 主屏冲突策略 | 采用 B2（仅主屏前台保护，主屏后台允许尝试并按三路双屏结果精确归类为 `owned`/`borrowed`/`application_moved`）（2026-12-06 用户确认） |
| `end` 借入保护 | 新增可选 `allow_borrowed`（默认 `false`），纯内存零 I/O 返回 `409 end_refused_borrowed` 并附 `task_ids` 与 `retry_parameter`；STOP/到期/故障与 MCP 取消直接放行（2026-12-06 用户确认） |
| 源头减噪 | 虚拟屏 `LaunchApp`（`displayID > 0`）追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`（`0x18800000`），主屏不变（2026-12-06 用户确认） |
| `shell` 绕过边界 | 接受 `shell am start -d <D>` 若吸回主屏后台单实例任务时按虚屏实时在场视为 `owned` 的边界并写入能力边界（2026-12-06 用户确认） |
| 发布与验证范围 | 契约 `42 → 43`，默认单 APK 覆盖安装 + 最小实机闭环 + `build/mcp-probe.exe` 独立验证（2026-12-06 用户确认） |

### 9.2 未决

无结构性未决项。实施冻结版本号前，由主代理在实机核对 `release/versions.json` 未被其他提交占用（预期 `0.54.0` / 契约 `43` / versionCode `56`）。

---

## 10. 实施顺序

1. **提案送审与确认**：将本草案交独立只读 subagent 审阅，处理发现项并收敛后呈交用户最终确认。
2. **协议、适配与客户端层（可并行于 §10.3 部分准备）**：
   - 更新 `internal/protocol`（`EndRequest.AllowBorrowed`、严格解码/编码、`CodeEndBorrowed`/`CodeOpenPrimaryForeground` 与 `409` 映射）；
   - 更新 `internal/android/launch.go`（虚屏 `0x18800000` / 主屏 `0x18000000`）与 `internal/android/launch_test.go`；
   - 更新 `internal/httpapi`、`internal/client`、`internal/mcp`（`end` schema/描述、取消兜底 `AllowBorrowed: true`、发现字节预算校验）。
3. **引擎核心实现与回归测试**：
   - 实现软所有权判定、逃逸对账剪枝、`app.open` B2 保护与三路归类、`close`/`handoff`/`kill`/`claim` 软所有权改造、`cleanup` 逐任务逃逸跳过、`task_transfers` 回收与 `end` `allow_borrowed` 门禁；
   - 补齐 §8.1 全部新增单测（含先红/反向对照）并迁移既有硬所有权契约测试。
4. **版本源、探针与正式文档同步**：
   - 更新 `release/versions.json` 并运行 `./scripts/generate-version.ps1`；
   - 同步 `scripts/mcp-probe`、全部受影响的 `docs/` 与 `README.md`；
   - 发起独立只读文档审计 subagent 审核 `docs/` 改动并修正复检至 `CLEAN`。
5. **集中全量测试与实现提交**：
   - 主代理集中运行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1`、`go vet ./...`、`./scripts/generate-version.ps1 -Check` 与 `linux/arm64` 交叉构建；
   - 提交实现（提交说明记录文档审计结论与契约变更）。
6. **发布构建、实机验证与归档提交**：
   - 从干净实现提交构建单 APK 与 `build/mcp-probe.exe`，核验双清单；
   - 覆盖安装手机并完成 §8.2 最小实机闭环与双端口转发独立探针验收；
   - 写入验证记录、更新 `maintenance/status.md`（及必要决策记入 `maintenance/decisions.md`），将本提案补写 §11 后移入 `maintenance/proposals/implemented/` 并重写相对链接，单独提交归档。

---

## 11. 实现结果

实现提交：`1e7a6e69fcfde72adb9727b863d126ed3722a715`（主实现）与 `0314da7d5852f365effb75a9bf576593e4852eda`（实机缺陷修正）。
实现与验证记录：[app-lifecycle-soft-ownership-and-primary-precedence.md](../../verification/app-lifecycle-soft-ownership-and-primary-precedence.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4.1 实时双屏软所有权与对账剪枝 | `internal/engine/app_soft.go`（`effectiveVirtualOwnershipLocked`、`reconcileEscapedTasksLocked`、`evictInactiveOwnedForCapacityLocked`、`activeCleanupReferencesTaskLocked`）；`app_query.go`、`app_close.go`、`app_kill.go`、`app_transfer.go`、`openapp.go` 全部接入 |
| §4.2 `app.open` B2 与三路归类 | `internal/engine/openapp.go`（`primaryUserZeroTasks`、`primaryForegroundMatches`、`verifyLaunchedTaskV2`、`rememberBorrowedTask`）；复用保留原 `borrowed` |
| §4.3 `close`/`handoff`/`kill`/`claim` | `app_close.go`、`app_transfer.go`、`app_kill.go` 改用软所有权；控制 App 明确拒绝；`claimGuardLocked` 仅查在途迁移与活跃 `CleanupPending` |
| §4.4 收尾逃逸跳过与迁移池回收 | `cleanup.go` 逐任务逃逸剥离与 `cleanupTaskConflictLocked` 收敛；`pruneTransfersLocked` 接入 `app_transfer.go`、`retirement.go`、`engine.go`、`cleanup.go` |
| §4.5 `end.allow_borrowed` | `internal/engine/end.go` `EndWithOptions`、纯内存拒绝与重放省略；`status.go` 同投影；`recovery.go` 新码映射 |
| 虚屏启动源头减噪 | `internal/android/launch.go` 使用 `0x18800000`；控制 App `ShizukuServiceRules.java` 白名单同步接受该 flag |
| 协议、客户端、MCP、探针与版本 | `internal/protocol`、`internal/client`、`internal/mcp`、`scripts/mcp-probe`、`release/versions.json` 与生成产物、`docs/`、`README.md` |
| §8.1 单元测试 | `internal/engine/app_soft_ownership_test.go` 等；engine 16 组 854 项、非引擎 17 包、Android JVM/Vitest |
| §8.2 实机与发布 | 覆盖安装、场景一/二/三、独立探针与实物哈希见验证记录 §3–§6 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 控制 App 命令白名单 | 提案声明不修改控制 App 业务逻辑；实机发现 `ShizukuServiceRules` 仅接受 `0x18000000`，新虚屏 flag 被 `RESULT_REJECTED` 拒绝，`app.open` 返回 503。新增 `ShizukuRulesTest` 先红用例后，白名单接受 `0x18000000`/`0x18800000` 并原样传递，其他值仍拒绝。该改动是命令边界适配，未改 App 业务、UI 或固定制品。 |
| 探针四项 `SKIP` | `-suite app-lifecycle` 的 `app_claim`、`end_refused_borrowed`、`app_soft_ownership`、`open_primary_foreground` 因该次运行无主屏受控任务而 `SKIP`（套件先做整包强停）；同一语义由主代理手工 HTTP 场景一/二/三实测覆盖，未在同一进程内用探针复跑。 |
| `EXCLUDE_FROM_RECENTS` 实机效果 | 本机 OnePlus/Android 16 的 `dumpsys activity recents` 仍列出虚屏任务；flag 已下发但 ROM 未排除。按提案 §7.2 保留双屏软所有权兜底，未追加实现。 |
| 实现细节 | `reconcileEscapedTasksLocked` 额外接收 `device.Display` 并在短锁内重验会话/显示代次；借入登记失败返回 `uncertain` 而非伪造 `owned`；`app.list(scope=primary)` 也执行只读剪枝。均不改变提案语义。 |

---

## 附：本提案不改变的事项

- `internal/engine` 唯一执行权威、单工作位置（无普通动作队列）、5 秒逻辑交接上限与 12 秒三轮收尾预算。
- `O` 单向消费、`P` 幂等重放、STOP 优先独立通道及 `end` 不等待设备工作/落盘的硬约束。
- 主屏会话仅限 `find`/`list`/`open`、控制 App 禁止上虚屏/关闭/强停、单 leaf root 搬移校验、FGS/播放门禁与单次 `am force-stop` 边界。
- 私有账本格式版本 `5`、`64 KiB` 总预算与单写者原子替换语义。
- 控制 App Java/Web 界面业务逻辑、固定 `u2.jar` / `applist.dex` 制品与白名单日志字段隐私边界。
- `act`、`observe`、`snap`、`wait_for`、`inspect`、`keepalive`、`notify`、`shell`、`diagnose` 的既有契约与行为。
