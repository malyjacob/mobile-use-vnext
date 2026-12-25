# 提案：虚拟屏无前台应用时，全屏和小窗显示统一的待命画面

状态：已实现（实现提交 `60c1b5ea88df57e27dc524cb2fdedecdf30c259d`，2026-12-25）。
实现与验证见[验证记录](../../verification/virtual-preview-standby.md)。第 0–10 节保留确认时的方案及基线行号，第 11 节记录两次实现提交、实测结果和差异。

基线提交：`c1195acfb904bfeae5db89b73818f8e06de26aca`（分支 `master`，`2026-12-25`）。
适用范围：控制 App 的虚拟屏只读全屏预览与悬浮小窗，含首次启动、返回空屏、应用自行退出及重新出画。
影响范围：`internal/{engine,device,android,protocol}`、控制同步入口测试、`android-control/` 原生预览、Shizuku 进程内的 u2 包装层、测试靶、版本生成物和正式文档。文件见 §6.1。
契约（`/api/*` 字段与 `contract_version`）：工具业务字段不变。扩展 `/v1/control/sync`，共同契约拟由 `67` 递增至 `68`，普通客户端须配套升级。独立 STOP 不变。

本文引用的函数名、行号、常量与默认值均以该基线提交为准。实现落地前若代码已前进，须按当时的 `HEAD` 重新核对，重点看观察提交、普通工作准入、控制同步、u2 连接、渲染器与版本源。

---

## 0. 摘要

虚拟屏刚创建或最后一个应用离开后，用户应能分辨“屏幕就绪，当前没有应用”和“预览出了问题”。
全屏和小窗共用一层不透明的原生待命画面，沿用现有停止入口。
采用用户确认的 B + C3。正常操作复用引擎已提交的观察。只在用户看着预览、设备空闲且缺少新观察时低频复核，应用自行退出后以 2～3 秒内恢复为目标。
普通工作随到随抢占。保留虚拟屏原始像素和空树语义，调用方无需额外操作。

## 1. 问题

### 1.1 现象与代价

用户报告两个现象。启动后预览显示黑框，用户无法判断虚拟屏是否正常。应用全部退出后，预览可能一直保留最后一个应用的界面，造成应用仍在前台的错觉，也让旧内容继续可见。

按体验与契约取舍分诊。现行规范允许刚创建的空虚拟屏只有一个根节点，未定义已创建但无应用时用户看到什么，也没有规定自行退出后的恢复时间。本稿依据用户反馈和静态取证，尚无本次实机复现或耗时结论。实施先复现并保留回归用例。

### 1.2 证据链

以下 Java 路径相对 [控制 App 源码](../../../android-control/app/src/main/java/com/mobileuse/vnext/)。行号指向基线。

| 路径 | 证据及边界 |
| --- | --- |
| 调用方 | [运行手册](../../../docs/runbook.md#L34) 和 [MCP 指引](../../../internal/mcp/schema.go#L55) 允许 `fg=none`。采集端[合成单个根并拒绝控制 UI 混入](../../../internal/android/device.go#L784)，前台不可读时保留 unknown。 |
| 全屏 | [VirtualDisplayPreviewActivity.java:158–199](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java#L158) 按显示描述是否存在切换画布、关闭提示和 STOP。[第 242 行](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewActivity.java#L242) 使用黑底。复用关闭提示会错误隐藏停止入口。 |
| 小窗 | [PreviewLogic.java:59–74](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewLogic.java#L59) 管准入与互斥。[小窗绑定不透明画布](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java#L195)并[设置黑底](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayPreviewOverlay.java#L294)，未按前台应用切换。 |
| 两端共用的帧 | [消费](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L381)后才推进序号。[绘制](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L438)在零帧时跳过，按代次、序号与旋转判重，换输出可重绘缓存。若最后一窗退出后没有新清空帧，旧图可留在输出端。具体设备是否停止送帧须实测。[ImageReader 降级](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L203)也不能按有效预览处理。 |
| B 的来源 | [start 首观察](../../../internal/engine/start.go#L267)、[act 含等待](../../../internal/engine/act.go#L516)、[应用变更后观察及失败](../../../internal/engine/app.go#L364)共用观察发布链。[提交检查](../../../internal/engine/capture.go#L565)后[绑定前台、代次并替换当前观察](../../../internal/engine/capture.go#L746)。[等待可复用旧终帧](../../../internal/engine/wait_for.go#L370)，提交时间不代表采样时间。 |
| 控制同步 | [App 在本地计算可见性](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L712)，[请求](../../../internal/protocol/responses.go#L1590)未上报该事实。[响应](../../../internal/engine/control.go#L177)有独立动作轨迹，没有预览内容状态。活跃可见时[周期为 250 ms，其余为 1000 ms](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewSyncCadence.java#L8)，[同一时间最多一拍](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L743)。 |
| C3 的阻塞风险 | [Foreground](../../../internal/android/foreground.go#L17) 使用至少 10 秒的设备预算，虚屏读取活动列表。[普通命令下传预算](../../../internal/android/shizuku.go#L788)与[串行通道](../../../internal/android/shizuku/listener.go#L540)、[App 单执行线程](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L129)相连，[队列满会拒绝](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L262)。取消 Go 等待不能保证 Android 已结束读取。 |

### 1.3 为什么直觉会出错

- 黑色可能来自受保护的内容，静止可能是正常阅读。返回键也可能只关闭对话框或回到另一个应用。仅看像素、停帧、动作类型、任务数或节点数都不能宣布空屏。
- [目标屏窗口枚举](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L190)可保留无可读根的窗口。[现有短查询](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L363)会清缓存、枚举所有显示、读根取包名。每拍照搬它，会把预览负担带到自动化路径。
- 如果只等收到“有应用”通知之后才开始等帧，应用唯一的静态首帧可能已经到达。反过来，窗口重绑成功不能证明画面是新的。

## 2. 目标与非目标

1. 已创建的虚拟屏从首次可见绘制起就能解释当前状态。首次空屏与再次回空使用同一画面。回空时同一绘制周期遮住旧帧和旧轨迹，重新打开应用时不闪回旧图。
2. 正常返回、关闭、交还后，满足 §4.3 的新鲜空屏观察走 B，无需等 C3。后观察失败、窗口仍在或证据过旧，交给后续观察或 C3 复核。无新操作时自行退出走 C3，在 §8.2 条件下从最后一个应用离开到看见待命标题不超过 3 秒，允许更快。
3. 保持正常操作的响应。普通路径零新增设备往返、零等待探测退出、零由探测引发的 busy 或插队。实机对照见 §8.2。
4. 无新增用户设置、控制权限或调用方参数。不向虚拟屏安装桌面、启动占位 Activity 或合成截图。不改主屏共享、任务清理、输入授权、树、截图、连拍和画面变化比较。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| 保持现状 / A | 维持黑底，或仅在首帧前显示图案 | 最小 | 同一代次退出后仍会显示旧图 |
| B | 投影已提交观察中的前台和窗口事实 | 改控制同步与两个视图，无额外采集 | 应用自行退出后可能长期没有下一次观察 |
| B + C1 | 订阅窗口增删再确认 | 需与固定制品的监听器共存，处理重连和事件合并 | 覆盖回调会干扰自动化，漏事件仍会残留 |
| B + C2 | 监听系统任务栈再复核 | 隐藏接口、权限与厂商兼容成本 | 部分回调缺少显示 ID，主屏变化也会触发 |
| **B + C3** | 已有观察优先，空闲时约每 2 秒只查前台，疑似空屏再确认 | 有少量额外系统读取，需隔离执行资源 | 设备忙、读取失败或长期没有可用同步时会延后 |

采用 B + C3。用户接受空闲时 2～3 秒的恢复时间。C1 的冲突可从 [UiDevice 初始化](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L51)、固定 `third_party/uiautomator/u2.jar!classes2.dex` 的 `QueryController.<init>`（代码项 `0x10074`，PC `0x27`）和 [Android 的单监听器赋值](https://android.googlesource.com/platform/frameworks/base/+/master/core/java/android/app/UiAutomation.java#505)核对。C2 见 [ITaskStackListener](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/core/java/android/app/ITaskStackListener.aidl#35) 和[注册权限](https://android.googlesource.com/platform/frameworks/base/+/master/services/core/java/com/android/server/wm/ActivityTaskManagerService.java#3141)。本次不改固定制品。若 C3 无法满足性能或恢复目标，回到讨论，不自行切换路线。

## 4. 判据

### 4.1 用户看到什么

![已选的浅色全屏、深色全屏和悬浮小窗待命设计](virtual-preview-standby/preview/standby.png)

上图为讨论时生成并获认可的设计示意，非设备截图。只取画布内的构图、色彩与层次。沿用当前真实尺寸、旋转、外框、状态标题、读写隔离和按钮，图中显示 ID、分辨率和状态均为示例。

| 条件（从上往下优先） | 全屏 | 小窗 |
| --- | --- | --- |
| 本地 STOP、终态、显示释放、切到主屏 | 当场封住旧图，沿用停止、关闭与返回流程 | 按原规则收起 |
| 失鲜、明确无 GPU 预览、输出失败或等待有效画面超时 | 预览暂不可用 / 暂时无法获取虚拟屏画面 | 预览异常，按现行失鲜规则应关闭时关闭 |
| 新建显示、首次核实中或有应用但仍在等合格帧 | 正在准备虚拟屏 | 准备中 |
| 确认无前台应用 | **虚拟屏已就绪** / 应用打开后，画面会自动显示 | **等待应用** |
| 有应用且当前输出已收到合格帧 | 应用实况与新轨迹 | 同左 |

“准备中”在已激活、需要出画且连续可见时最多保持 3 秒。无新事实的重复心跳不重置时限。恢复后自动退出异常提示。已确认的空屏可以无限期静置。新建或未决时从第一帧就有不透明背景，不能先露黑底。已创建且会话有效时，待命、准备或预览异常均保留原停止入口与启用规则。

### 4.2 视觉和动作

- 复用 [OverlayPalette](../../../android-control/app/src/main/java/com/mobileuse/vnext/OverlayPalette.java#L36) 的浅深主题。浅灰白或深灰蓝不透明底，低对比静态点阵，中央淡蓝光晕。垂直居中放蓝色手机线框、内嵌 `>_`、等宽 `Mobile Use`、半粗标题和次要说明。文案使用原生字符串资源，随字体缩放。无输入框、加载转圈或可点击提示。
- 全屏建议图标高 60 dp，品牌 13 sp，标题 20 sp，说明 13 sp。小窗仅保留图标和短文案，按[现有最小尺寸](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewLogic.java#L13)适配 96 dp 窄窗和 64 dp 高横窗，横向不足时优先文字，避开缩放柄。待命文字按用户持机方向正读。
- 只在待命可见且交互亮屏时让下划线做约 2.5 秒一周期的透明度呼吸。系统关闭动效时静态显示。点阵和光晕只随尺寸或主题重建，避免每帧分配、整屏重绘或驱动控制同步。
- 待命层位于 TextureView 和 HUD 上方、缩放提示和手柄下方，不吃触摸。回空先完全盖住内容，再淡入图文。出画确认后用约 180 ms 淡出待命层。中途回空、STOP 或换代立即取消过渡并封盖。应用画面之间直接切换。

### 4.3 引擎只判断预览内容

| 来源 | 有应用 `present` | 无应用 `empty` | 证据不足 `unknown` |
| --- | --- | --- | --- |
| B | 同会话、同屏的新提交观察有明确 `foreground.state=present` | `none` 且同帧为合成单根、目标屏窗口表已知且为空，无溢出、畸形或显示冲突 | 无明确前台、矛盾证据、过旧或未完成核实 |
| C3 | 一次可完整解析的目标屏前台为 present | 同一探测连续两次明确 none，中间未被抢占、撤权或更新覆盖 | 读取失败、证据冲突、第二次无法确认 |

B 只消费正式提交的那一帧，使用[原始窗口标志](../../../internal/device/types.go#L157)与采样时刻。两秒以上的旧帧不能当作刚确认，未提交候选、回放、仅有动作成功或后观察失败都不能提供新证据。C3 只证明前台活动，不能据此删除任务或推断 Android 已停止进程。

一次疑似空屏只留在探测内部。复核变为 present 就保留实况。明确 unknown 不生成空屏边界，不撤下已有遮罩，已正常出画的同代窗口在同步仍新鲜时继续播放，等下个有效事实。首次进入或重开预览无有效证据时先准备，超时按 §4.1。采集失败不伪造空屏。

## 5. 算法

### 5.1 B 优先，C3 只在空闲时读取

引擎持有一个会话内、仅内存的预览快照，内容为显示身份、状态、采样时间、递增序号、上次空屏边界和下次可查时间。单独保存至多一个可撤销的探测身份及取消句柄。所有权在引擎，App 只提供可见性与帧到达事实，渲染本地视图。

```text
正式观察提交成功（B）
  在锁外从选中原始帧提取有限事实，锁内与 O 一起通过原提交检查
  撤销较旧探测的提交权，记录这次观察的采样时刻
  若事实新鲜则按 §4.3 投影，否则标记待复核
  下次普通探测不早于采样起点 + 2s，不改变原工具回复

同步 / 释放普通工作 / 到达检查时刻
  短锁内核对可见性、显示、会话及空闲门，未到期只保留一个定时唤醒
  已确认 empty 且没有待复核帧或重新进入信号 → 停表
  正在忙 → 不排队，不累积欠下的次数，释放后重新评估
  可查 → 冻结身份、观察序号、代次与截止，立即记下本轮起点，交给单个异步任务

探测（C3）
  每次读前在锁内验证同一身份仍可派发，锁外读一次指定虚拟屏
  第一读为 none → 可取消地等 120ms → 重验 → 最多再读一次
  读完在锁内重验同一身份、原会话、显示、链路、序号、所有门与截止
  失效 → 丢弃，不能清掉新任务的身份
  有效 → 仅更新预览快照，不把下次检查推迟到本轮完成后再等 2s
  同步拍只取快照，不等读取、不创建 O/P、不续租
```

空闲门同时要求：

- 当前 App 实例、服务实例、模式代次、传输代次、会话和虚拟屏 ID / generation / 几何一致，授权及租期有效，无停止、显示丢失、失鲜、退出、恢复或清理占用。当前同步明确报告预览可见、亮屏且未锁定。可见报告超过 1 秒未更新就暂停 C3，恢复时按重新进入处理。原控制失鲜期限不变。
- `e.work == nil`、[普通屏障](../../../internal/engine/ordinary_admission.go#L18)放行、`maintenanceOwner == nil`、[读队列和直接交付预留](../../../internal/engine/read_queue.go#L24)均为空。没有另一轮未释放的探测。已提交观察足够新时跳过本轮。
- 同代次下次最早检查时间取“上次 C3 发起时刻 + 2 秒”和“最近新鲜明确 B 的采样起点 + 2 秒”的较晚者，未发生者忽略。被抢占、切换窗口、反复收起或失败都不清除发起时刻。120 ms 后的复核属于同一轮。每轮最多两读，无并发补发。
- 首次可见、恢复可见或亮屏后重新核实。App 在真正收起、熄屏、失鲜或代次失效时结束本次可见期。恢复时换一个可见起点，即使中间没有发出隐藏拍也可识别。全屏和小窗直接交接、旋转重绑可延续连续可见期。既有明确事实过期或早于本次可见期时不准用旧 present 揭盖，按上面的限速等待一次新 B 或 C3。已空屏后，后续正常观察仍走 B，新帧唤醒见 §5.3。停帧本身不触发空屏判断。

**抢占点。** 在[常规工作安装](../../../internal/engine/operations.go#L481)、[另一工作入口](../../../internal/engine/operations.go#L588)、[应用查询](../../../internal/engine/app.go#L594)、[截图读取](../../../internal/engine/snap.go#L180)、[预留或入列](../../../internal/engine/read_queue.go#L198)、[清理接管](../../../internal/engine/cleanup.go#L195)之前，同一短锁内撤销探测身份并发出取消。覆盖新旧会话交接、[会话撤权](../../../internal/engine/engine.go#L1218)、传输断开、模式或显示变化、STOP 及服务关闭。撤销只做内存失效与非阻塞通知，关闭连接与等待返回都在锁外。先抢占再恢复空闲也不能接纳旧结果。探测不设置 `e.work`、`maintenanceOwner`、读排队票或交付预留，不影响后续工作准入。

```text
正常退出    动作 → 满足 §4.3 的新鲜空屏观察 → 下一次有效同步 → 盖住画布
自行退出    最近一读 ── 最多约 2s ── 读① ≤150ms → 120ms → 读② ≤150ms
            → 下一次有效同步（常规快拍 250ms）→ 立即遮盖并淡入标题
发生抢占    读①或②在途 → 普通工作到达并立即取得原有优先权 → 迟到结果丢弃
```

在连续可见、无抢占、读和同步健康的条件下，最不利相位按 2,000 + 150 + 120 + 150 + 250 = 2,670 ms 估算，另留 330 ms 给调度、传输和显示。2 秒用单调定时器从起点计，不依赖秒级维护循环取整。250 ms 是调度节拍，不能当作同步完成上限。确认失败或耗尽预算返回 unknown，按下一周期重试，不在当前拍重试。失去资格直接取消。

### 5.2 隔离 C3 与普通操作

复用现有“按显示核对 Activity 前台”的事实口径。正常 `Foreground`、完整树与截图保持原路径。C3 拟在现有 [u2 包装进程](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L121)内增加一次性私有读入口，借用其已认证回环连接能力，避开 App 的串行命令线程。不启动第二个 UiAutomation，不为预览启动、重启或续活 u2。

1. 由 `internal/android` 实现独立的预览前台读取能力。使用[绑定原传输代次的端点](../../../internal/android/rpc.go#L185)，仅允许本机既有 bearer 认证的 `GET /preview-foreground?display=<正整数>&until_ms=<同机绝对截止>`。两键各一次，拒绝主屏、空值、未知键、非规范数字、越界或过期截止及请求体。无自选命令、参数、文件或包名。拒绝重定向、代理、跨代重连、自动重试和普通通道降级。
2. 预览短连接每次用完关闭。独立 Go 客户端最多一个在途。当前 [u2 上限为 8](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L65)，[接入在读请求前取槽](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L385)。接入与处理总容量各预留额外 1 个，首请求认证后按 **8 普通 + 1 预览** 限流，普通长连接只走普通路由，预览不复用连接。分流后无可用名额即放弃，不占普通名额等候。探测阻塞期间，原 8 个连接仍须各自完成请求和回复。
3. 仅固定读取 [activity 服务的 activities](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L387)。使用独立、无排队的 Binder 执行线程及有界管道，接收端并发排空，按已有 8 MiB 上限流式筛取目标显示，不保留整份输出。单次 150 ms 覆盖连接、读取和回复，Java 再以本机剩余时间钳位。超时或对端断开关闭管道，已进入系统的调用可能继续。物理线程退出前不得并发重派。无子进程回退，不访问 UiAutomation、节点根或文字缓存。
4. 私有响应仅允许 200 与 ASCII 单值 `present`、`none`、`unknown`，最多 7 字节。其余状态、格式或异常在设备适配层均折为 unknown。按 [Go 前台解析](../../../internal/android/dumpsys.go#L177)制作两端共享的合成样例，目标屏存在已恢复活动或可见任务即判 present。仅在调用正常完成、管道完整到 EOF、目标段唯一且无这些记录时允许 none。服务缺失、截断、权限错误、矛盾记录、可见任务或活动无法解析都返回 unknown。预览采用更保守的判空，工具前台语义不改。

### 5.3 避免旧图闪回，也接住静态首帧

使用同机单调时间。[Go 已有 CLOCK_BOOTTIME](../../../internal/android/boottime_linux.go#L7)，App 使用 `elapsedRealtime()`。分开记录两个时刻。

1. `sampled_at_ms` 是判断新鲜度的采样起点 S。B 在 [Capture 启动](../../../internal/android/device.go#L752)时取 S，收齐该帧前台与窗口证据后取 E，二者只保留在内部候选中，不改变[原始 CapturedAt](../../../internal/android/device.go#L819)。C3 取决定结果的那次读取从 Go 发起到完整读回的区间 [S,E]，确认空屏时取第二读。等待终帧复用沿用原值。提交、重发和重绘均不刷新 S 或 E。
2. `empty_at_ms` 是拒绝旧图的边界。每次新确认 empty 取该次 E，随后 present 或 unknown 仍带上最后边界。即使终端漏过 empty 那一拍，也能看到边界前移。未取得可信的单调时刻时只报 unknown，不用墙钟替代。

**跨读到帧。** 引擎记住同代上报的最新源帧时刻 F。一次明确空屏只核销 F < S 的信号。若 F ≥ S（包括读取中和读完后才到的帧），即使跨拍迟报也保留一次待复核，空屏停表不能吞掉它。按 §5.1 的间隔等下一次 B 或 C3。明确 present 后按下方出画条件处理，明确 empty 且新 S > F 才能按旧帧去重并停表。unknown、失败或抢占保留待复核，恢复空闲后继续。仅保留最新一帧的时间，不积累事件队列。

- GL 线程在成功消费源帧时记录该代次最新的序号与单调时刻。旋转、缓存重画、输出切换、重复同步都不能伪造新源帧。没有空屏历史时只要求本代次已成功消费。否则必须 F > 最后边界。若唯一帧落在 [S,E] 内，虽可触发复核，仍无法证明其像素新旧。复核为 present 后保持遮盖，等合格帧，3 秒仍无帧转可恢复的预览异常，不能永远留在“等待应用”。
- 首次出画、恢复、重绑或从待命揭盖时，App 在实际揭盖前复验 `0 ≤ 当前时间 − sampled_at_ms < 2000` 且 S 不早于本次可见起点。超龄同序号只能保持遮盖，等待更新。连续可见的已出画窗口不因每两秒经过门限就重新遮盖。已确认 empty 且无新信号的连续待命也不反复进入准备态。
- 首次绑定、换代、收到新空屏边界时，先给当前画布加盖。丢弃先前输出资格。给每次绑定独立标识，必要时在盖下换新 TextureView，禁止旧输出缓冲满足新一轮揭盖条件。只替换预览输出，原虚拟屏 Surface 和输入帧序号保持不变。重复的同一边界不重新绑定。
- 当 present 与合格源帧都具备时，允许重画符合条件的缓存帧，静态应用无需再动一次。只在[当前输出成功交换](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L459)且对应 TextureView 实际更新后揭盖。两个信号用同一输出标识和帧资格配对，先后均可。只在等待揭盖时发一次通知，不逐帧向主线程投递。旧纹理的迟到回调一律丢弃。正常连续出画沿用原有限帧。
- 回空时清除当前会话此前的 [HUD 环](../../../internal/engine/preview_hud.go#L35)，App 同一轮先清活动轨迹再处理新快照，保留[同实例去重记录](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewHudTracker.java#L146)。同一代次若错过 empty 那一拍，也按边界变化清空。遮盖下不积攒随后重播的旧轨迹。
- 本地 STOP、命令代次失效或显示消失时同步取消揭盖资格和所有动画，不等帧或网络。预览收起时移除输出监听，停动画。重新进入先核对 §5.1 的新鲜度。监控层始终不改 [视觉采样](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayRenderer.java#L396)。

## 6. 实现方案

### 6.1 接口与文件

| 文件（Java 类相对 §1.2 的目录） | 改动 |
| --- | --- |
| `internal/protocol/{requests,responses}.go`、`internal/httpapi` 相关用例 | [双阶段严格解码](../../../internal/protocol/requests.go#L1642)和[手写响应编码](../../../internal/protocol/responses.go#L1944)同步增加 §6.5 的字段及反例 |
| `internal/engine/{capture,control,engine,preview_hud}.go`，新增 `preview_content.go` | B 提交、专用快照、低频定时与取消、同拍 HUD 清理 |
| `internal/engine/{operations,app,snap,read_queue,cleanup,retirement,device_connection}.go` | 公共抢占钩子覆盖 §5.1 的取位、预留、清理、失联及交接，相关测试覆盖每个入口 |
| `internal/device`、`internal/android/{device,rpc,boottime_*,preview_foreground}.go` | 只读能力、内部采样区间、共享单调时间、专属短连接、取消和代次校验，Windows 测试注入时钟 |
| `shizuku/ShizukuU2Main.java`、`shizuku/ShizukuU2Http.java`、新增私有前台读取类 | 鉴权、并发隔离、限时固定查询、合成解析样例，保留原普通路径 |
| `ServiceClient`、`ControlService`、`ControlApplication`、新增预览状态跟踪器 | 冻结请求事实、校验响应、管理本地可见性与失效。与 `ControlState`、通知、Web 快照和复制摘要隔离 |
| `VirtualDisplayRenderer`、`VirtualDisplayHost`、`VirtualDisplayPreviewActivity`、`VirtualDisplayPreviewOverlay`、`PreviewHudTracker`、新增原生待命视图与纯 Java 判据 | 两端共用帧边界、输出确认、降级和动效。修改 `res/layout/{activity_virtual_display_preview,overlay_preview}.xml`、字符串和矢量资源 |
| 对应 Go/JVM 测试、`android-control/test.ps1` 与 `test-target`、`release/versions.json`、生成物、§6.5 的文档 | 加入定时自退与静态页的隔离靶场景，测试代码不入正式 APK |

### 6.2 配置与取值

| 值 | 依据与约束 |
| --- | --- |
| 2 秒基础周期，120 ms 确认间隔，每读 150 ms，整轮 420 ms | 为 3 秒目标留出同步与绘制余量。第二读只用剩余时间。全部为内部上限，无请求参数。租期或撤权先到则提前结束 |
| 可见报告 1 秒，已激活准备提示 3 秒 | 允许短时同步波动。仅管预览，不缩短[现有 6 秒控制新鲜度](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlState.java#L12) |
| 一个在途、无积压、无轮内补发 | 隔离常规操作，避免探测拖尾叠加。未进入探测的同步只做有限内存检查 |
| 2.5 秒呼吸、180 ms 淡出 | 采用用户认可的设计。关闭系统动画时直接切换 |

### 6.3 日志与可观测性

不新增生产日志、常驻通知、账本字段或用户可复制的诊断字段。探测失败不伪装成工具失败。用测试时钟、桩计数、测试构建的内存计数及隔离靶对照测量起止、取消和迟到丢弃。只记录聚合次数、耗时、模式、状态和判定。禁止写出活动列表、窗口内容、节点树、图片、凭据、原始响应及异常字符串。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 引擎唯一权威、单向消费 | 预览状态只有显示用途。不会创建、认领、退役 O，生成 P，调整租期、任务归属、前台重验或输入权限 |
| 单普通工作、FIFO 和短锁 | C3 是可抢占的后台只读采样。锁内只校验、替换有限状态和发取消通知，设备读、解析、等待与 UI 绘制都在锁外。无普通工作位和交付配额 |
| STOP 与提交 | 先撤提交权再异步清理，迟到候选无效。已派发的 Android 读取可能晚归，不等待、不承诺撤回，不延长退休交接 |
| 观察与画面隔离 | 待命层只在主屏预览画布上合成，不影响截图、树、动作结果和 `visual_change`。预览失败不改变会话或控制可用性 |

### 6.5 契约与文档影响

仅扩展 `POST /v1/control/sync` 的预览投影，示例只列新增字段。

```json
{"preview_visible_since_ms":807000,"preview_frame_ms":812360}
```

```json
{"preview_content":{"display_id":7,"display_generation":"84be1e84-eccd-4ee0-8e52-49757cea447b","seq":9,"state":"present","sampled_at_ms":812400,"empty_at_ms":810230}}
```

- 请求：`preview_visible_since_ms` 为当前连续可见期起点，可见且有虚拟屏描述时每拍发送，缺省按不可见。`preview_frame_ms` 为同代最近一次成功消费的源帧时间，仅在携带可见起点且已有帧时发送，可早于本次可见期。缺省表示没有新帧证据。两者均为正 int64。错型、显式 null、重复、错拼、大小写变体或缺少配对起点与虚拟屏描述时拒绝该请求。未来时刻、过时代次不得唤醒探测。首次创建尚未有匹配显示的拍不启动 C3。
- 响应：仅对匹配当前有效虚拟屏、可见且未撤权的请求返回顶层 `preview_content`，其余省略。对象六键均必填，拒绝未知键、错型、null、非法枚举。显示 ID 为正 int32，代次为当前创建 UUID。`seq` 为同一显示代次内从 1 起的正 int64，每次接纳新事实递增，重复传输原样返回。`state` 仅 `unknown|empty|present`。`sampled_at_ms`、`empty_at_ms` 为非负 int64，前者为 0 只能是 unknown，后者为 0 仅表示未确认过空屏。初始快照为 unknown、序号 1、两个时间均为 0。empty 要求 0 < S ≤ E。时间均为同机开机后单调毫秒，拒绝小数和溢出，未来时刻禁止揭盖。
- App 先验[发送时的命令代次](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L825)、服务实例、显示 ID、代次、可见生命周期和当前控制新鲜度。与 [HUD 相同](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L1125)，相同 `control.revision` 可接纳更高预览序号，较低 revision、较旧序号或倒退边界不能更新画面。相同序号只可重用完全一致的状态。失配、换实例握手或应有却缺失时不给揭盖资格。不得因该字段变化单独推进 `control.revision`。
- 私有 u2 读见 §5.2。无新增对外端口或工具。`/api/*` 业务字段、MCP 工具数、说明、Schema、指纹与文本格式不变。遵照[发布规则](../../../docs/release.md#L30)，拟从[唯一版本源](../../../release/versions.json)的 `0.92.0 / 67 / 98` 升为 `0.93.0 / 68 / 99`。普通契约精确匹配，旧版普通请求按原规则拒绝，独立 `/v1/control/stop` 继续跨版本生效。
- 实施时同步 `docs/control-protocol.md`、`interface.md`、`architecture.md`、`phone-operations.md`、`quickstart.md`、`runbook.md`、`release.md`，并逐一核对 `client.md`、`integration.md`、`benchmark.md`、`mcp.md`、`maintenance-evidence.md` 的现行版本和示例。仅改实际受影响处，历史记录不批量替换。调用方仍按真实空屏理解 `fg=none`。

## 7. 预期效果与能力边界

### 7.1 能治什么

用户在第一帧前就能看到准备提示。虚拟屏确认空闲后，两种窗口显示统一的待命画面。最后一个应用经正常操作离开后跟随 B 恢复。应用自行退出且没有后续工具请求时由 C3 补上。已知旧缓存和旧轨迹不能借旋转、重绑或切换窗口重新出现。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| 前台应用确实显示黑色、受保护内容，或应用自身卡住 | 正常前台不会仅因像素颜色或静止时长被替换 |
| 崩溃后仍有前台活动、系统残留窗口、厂商列表缺项 | B 遇到 `fg=none` 但有窗口时不判空。稍后 C3 两次明确 none 只能说明没有前台 Activity，仍可能遮住独立的非 Activity 窗口。无法解析的记录仍为 unknown |
| 长动作、排队、清理、失联或设备读超时，恢复可能超过 3 秒 | C3 主动让出资源。连续同步、设备可读与空闲是延迟目标的前提。不能为赶时间覆盖真实画面 |
| 两次观察之间极短的退出又重开，或 Android 在空屏后迟交旧像素 | 引擎和 GL 之间没有逐像素的应用身份证明。时间边界拦住已消费的旧帧，无法保证识别系统后来重新提交的相同像素。唯一静态帧与空屏取样重叠时可以复核前台，但无法安全复用该帧。确认 present 后仍缺合格帧时显示可恢复的异常提示 |
| 预览关闭期间自行退出 | 无人观看时不持续检测。重新进入先盖住过期缓存再核实 |

### 7.3 成本

- B 在已有提交上增加常数次内存判断。C3 不增加主动作链、首观察或后观察的设备读数，不在绘制路径读回像素。仍有极短锁竞争、控制报文增量及 Android 系统服务的资源竞争，不能承诺物理开销为零。
- 连续可见、无新操作且始终有应用时，2 秒周期约 30 次读取/分钟，30 分钟约 900 次。仅第一读为 none 才有第二读。每轮最多两次。静置空屏没有新源帧、收起、熄屏、停止或持续工作时，目标为零次新派发。可见性变化从引擎收到相应事实起生效，App 本地立即停止动画。
- [历史 OnePlus 底层 activity 读取](device-call-latency-reduction-and-settle-anchor.md#L47)中位数 3.23 ms。[历史 Redmi 整次观察](../../verification/display-scoped-hierarchy-sync-wake-and-binder-commands.md#L106)空屏 67.3 / 73.4 ms，设置页 169.9～302.4 ms。设备和口径不同，不能据此推算本方案延迟、CPU 或耗电。真实成本见实施后的 §8 记录。

## 8. 验证计划

### 8.1 单元测试

当前未执行。实施先写基线可失败的场景，记录预览首帧前无占位、已出画后最后一窗退出且不再送帧时旧图保留。若原机不复现，分开报告确定性模拟和实机观察，不把假设写成原因。

| 用例 | 期望 |
| --- | --- |
| 严格同步、同 revision 和握手 | 可见性缺省、无帧、省略内容、两种序号、重复与倒序、实例切换均符合 §6.5。拒绝错型、null、未知或重复键、大小写变体、非法组合与尾随值。旧契约普通请求失败，独立 STOP 成功 |
| B 的正反样例 | 启动、普通返回、关闭、交还和观察更新正确。多窗口、黑色静止前台、空根但窗口仍在、过旧终帧、候选取消、后观察失败或 P 回放不得误报 empty。工作、O/P、租期、控制 revision 和视觉采样不因预览变化 |
| C3 可控时钟 | 2 秒前零查，到期只查一次。none 后 120 ms 复核，第二次 present / unknown 不能确认空屏。联合验证 B 有窗口但前台 none、后续 C3 两次明确 none 的 §7.2 边界。真实入口下传短读和总期限。超时、发起后反复抢占、恢复、去重与无追补均覆盖 |
| 并发与反向对照 | 人为卡住每一次读。普通请求、四类 FIFO 读取、直接预留、清理与 STOP 分别真实重叠。旧读尚未返回即可取得普通位置或完成撤权，等待顺序、额度、交付不变。回空后放行旧读不能提交。临时拿掉身份重验，迟到用例必须变红，再还原 |
| 私有读取与隔离 | 认证、主屏拒绝、参数边界、非 200、重定向、截断、厂商异常记录、溢出、双端截止、断连、卡 Binder 单实例、无重试/子进程回退。卡住专用读取时并发使用 8 条普通连接，在解除阻塞前逐条收发成功。核对正常输入通道零新增调用 |
| 时序反例 | 隐藏期间退出、重开时旧 present 同序号、慢响应超过 2 秒或漏掉隐藏拍，均不得揭开旧缓存。B 和 C3 分别覆盖 F 在 [S,E] 内、等于 E、E 后但早于心跳。前两者保留复核，失败不丢信号，确认有应用仍无合格帧转异常。后者能凭唯一合格帧出画 |
| JVM 展示与交付 | 首屏、重复 empty、空→开跨过心跳、已交换未上屏、迟到回调、旋转、全屏小窗互切、HUD 重发、关动画、失鲜、换代和降级。连续播放跨过 2 秒不闪烁。去掉空屏边界后旧缓存用例必须失败 |

### 8.2 实机/系统级

本稿没有运行设备、构建、测试或发布。实施由主代理亲自完成，选择一台已核对身份的测试机。执行顺序和判定如下。

1. **同机基线。** 在变更前记录源码、已装版本、设备、模式、方向、亮度、动画设置、温度及预览窗口类型。用同一隔离靶、同一路由与相同操作序列记录现象、正常耗时和失败数。若已装版本不对应基线，先核对并明确实际对照版本，不进行卸载降级。需要自退场景时使用 `./scripts/build-probe.ps1 -Isolated` 的测试靶，单独核对测试包，不能混入正式交付。
2. **核验与覆盖。** 从干净的实现提交执行 `./scripts/build-release.ps1`、`./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`。核验源码、版本、签名、载荷、APK 哈希、大小及工具目录。比对设备包名和证书，再 `adb -s $serial install -r build/release/control.apk`，保留私有数据、配对和预览偏好。启动控制 App，核实手机 HTTP MCP、版本、原配对可用与安装后哈希。签名不符则停止部署并记录。
3. **主机与独立通道。** 从同一提交运行 `./scripts/build-host-tools.ps1` 替换 Windows 的 `build/mcp-probe.exe`，再运行 `./scripts/build-host-tools.ps1 -VerifyOnly`。比对双清单的源码、共同契约和目录指纹。按[运行手册](../../../docs/runbook.md#L46)核对设备和 `adb forward --list`，使用 `adb -s $serial forward --no-rebind` 分别转发本机可用端口到手机 `18880`、`18882`，复查归属。按 [AGENTS.md 第 26 条](../../../AGENTS.md)取对应设备环境变量，用户级优先。私有配置仅存仓库外，用后删除。密钥不进命令行、日志或记录。缺失或核对后仍为 401 时请用户检查相应变量。

   ```powershell
   ./build/mcp-probe.exe -transport http-remote -config $privateConfig -manifest build/release/manifest.json -manifest build/host-tools-manifest.json -suite smoke -result-mode both
   ```

   以新进程验证手机 HTTP MCP、目录与工具调用。分别记录磁盘替换、独立进程结果、依赖方状态。依赖 Agent 配置与重连由用户处理。
4. **实际行为。** 通过手机服务或 HTTP MCP 启动虚拟屏，检查小窗及全屏从准备到待命，无黑框，调用方仍见真实空屏。打开静态页、打开第二个应用、返回前一个、退出最后一个、再开静态页。对照浅深主题、窄窗、横竖转换、两种输出互切，旧图和旧 HUD 重现次数为 0。验证收起再打开、停止、失联恢复、受控黑色前台，验证截图和节点没有待命层，停止按钮可用。
5. **无人操作时自退。** 靶应用稳定显示后定时结束最后一个 Activity。期间不发 `observe`、`status` 或其他工具请求。用设备本地可核对的同一时间轴标记退出与首次看见待命标题，区分靶的退出请求和窗口实际消失。可用退出请求至标题的较长区间保守验收。小窗、全屏分别至少 3 次，覆盖一次紧随探测后的退出。连续可见且空闲、链路健康的每次 ≤3,000 ms。记录全部样本及异常原因，不删慢样本。延迟期间的抢占另列。
6. **响应对照。** 基线和候选保持预览可见及同一静态靶场景。各预热 3 次后分别取 20 次 `observe(full)` 和 20 次可重复的同页 `act`，从主机发请求到完整收包，统计中位数、最近秩 p95、错误数。候选正常路径不得新增 busy、失败或设备往返。拟以中位数增量不超过 `max(5 ms, 基线的 3%)`、p95 增量不超过 `max(15 ms, 基线的 5%)` 作为实机波动警戒线。超线即暂停通过结论并排查，不能以反复重跑代替归因。
7. **确认实际重叠。** 连续调用可能完全没有 C3，另作两次独立对照。用同源码隔离测试构建的可控延迟和单调时间标记或系统跟踪，证明至少一次普通请求、一次 STOP 各满足“C3 已派发 → 请求到达 → 取得普通工作位或完成撤权 → 物理读取退出”。记录各时间点、响应耗时、结果和迟到提交数。不得因 C3 等待、拒绝或产生迟到提交。未证明重叠须记未验证，不能用到期附近的普通调用替代。测试开关不进入正式包。
8. **开销核查。** 对比预览可见静态应用、稳定空屏无新帧、隐藏及连续操作各 60 秒的探测派发数和进程 CPU 时间，记录可取得的掉帧信息。用同源码测试计数或系统跟踪取证，明确与发行包验证的区别。静态应用正常单读每分钟约 30 次，资格关闭后零新派发。无可靠功耗数据则明确不作续航结论。

### 8.3 记录

实施提交后写 `maintenance/verification/virtual-preview-standby.md`，注明真实源码提交、环境、命令、基线、重复次数、时序、反向对照、性能分布、双清单、设备与三项交付、审阅取舍、未执行项与原因。只留脱敏数字和结论。设计图只作设计参考，实机原始画面和日志不入库。

首轮独立审阅意见均采纳，归档时同步写入 §11.2。序号不能证明新鲜度，故补采样起点和连续可见期。空屏读取与静态首帧可能交错，故分开定义复核和揭盖条件。连续调用可能抑制 C3，故单列真实抢占、原连接收发及起点限速对照。同时明确 B 的适用条件、非 Activity 窗口限制及依赖方边界。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 用户已定 · 视觉 | 采用 §4 的浅深主题、点阵、手机内 `>_` 与轻微动效，首次与再次回空一致，小窗精简，停止入口保留 |
| 用户已定 · 行为 | B + C3。应用自行退出且 AI 无新操作时也要恢复，空闲时允许 2～3 秒。正常操作性能与响应优先 |
| 本稿建议 · 随提案确认 | §4 的证据组合、§5 的独立私有读与帧时间边界、§6.2 的预算、§6.5 的协议和版本、§8 的采样与警戒线。均属工程选择，不是实测成绩 |

### 9.2 未决

无留待编码时自行选择的产品路线。§9.1 最后一项由用户在实施授权前确认或调整。若基线版本已前进、真机不支持隔离读取，或需改变契约、判据、时序或交付范围，主代理先说明证据并修订提案，交用户重新确认。具体测试机及可用转发端口由主代理在部署前核实。

## 10. 实施顺序

1. 草案先交独立只读审阅。主代理处理意见并向审阅者说明取舍，重大修订复检。审阅收敛后交用户确认。确认前只保留提案和设计图。
2. 授权后核对基线和现行契约，先做 §8 的基线对照及旧帧复现。在受控靶验证独立读取可行、只读且不阻塞普通工作。若失败，不能悄悄改成共用串行命令或整树轮询。
3. 固定同步样例与时钟。可并行准备 B 提交与 C3 抢占、私有前台读取、App 待命视图及输出确认。合并后做定向测试、反向对照和相关回归，闭合失败与撤权路径。
4. 仅手改 `release/versions.json`，写入版本冻结基线，执行 `./scripts/generate-version.ps1` 及 `-Check`。Go 1.27、`GOEXPERIMENT=jsonv2` 下核验 `go run ./scripts/toolcatalog`，核对工具目录指纹不变。同步正式文档，另请独立只读文档审计，修正并复检至 clean。
5. 代码与文档收敛后，由主代理集中执行 `./scripts/test-nonengine.ps1`、`./scripts/test-engine.ps1` 和相关 `./android-control/test.ps1`。先提交实现，注明分诊、取舍及文档审计结论，提案保持“提案，未实现”。
6. 按 §8.2 从该提交核验清单、覆盖安装含 HTTP MCP 的手机单 APK、替换并核验 Windows 探针、双端口独立验证和最小实机闭环。依赖 Agent 配置与重连由用户处理。把可用结果、依赖方边界和缺口分别记实。
7. 实现提交落盘后单独归档。移动本文件及同名设计图目录至 `maintenance/proposals/implemented/`，重写并校验相对链接。归档头补实现 hash 和验证链接，补 §11.1 落点与 §11.2 差异、原因和审阅取舍。若有缺口标为部分实现，按实际验证变化决定是否更新维护状态。归档另交一次提交。

---

## 11. 实现结果

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| §4、§5、§6 | `bbb9493143e55536fb9392ac79b98a87f5c9d49a`。全屏和小窗共用原生待命层，控制同步携带可见期、帧时间和独立状态快照。引擎从提交观察取得 B 证据，C3 用可抢占定时器和独立的 u2 前台短读。见[协议](../../../docs/control-protocol.md#预览画布的内容状态)和[架构](../../../docs/architecture.md) |
| §4 画布与动作 | [PreviewStandbyView.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewStandbyView.java) 的 `show` 与 [PreviewContentTracker.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewContentTracker.java) 的 `accept`、`stage` 共用两端的状态、动效及清轨迹判据 |
| §5.1 前台证据与抢占 | [device.go](../../../internal/android/device.go) 的 `capture` 保留采样区间。[preview_content.go](../../../internal/engine/preview_content.go) 的 `previewObservation`、`commitPreviewObservationLocked`、`schedulePreviewLocked`、`preemptPreviewLocked`、`ownsPreviewLocked` 负责提交、调度、抢占与提交前复查 |
| §5.2 私有读 | [preview_foreground.go](../../../internal/android/preview_foreground.go) 的 `PreviewForeground` 与 [ShizukuU2Http.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Http.java) 的 `accept` 隔离短连接和配额。[PreviewForegroundReader.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/PreviewForegroundReader.java) 的 `read`、`drain` 只收固定查询 |
| §5.3 静态首帧 | `60c1b5ea88df57e27dc524cb2fdedecdf30c259d`。首次正式包实测发现唯一更新回调可能早于纹理时间戳。[PreviewCanvas.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/PreviewCanvas.java) 的 `onSurfaceTextureUpdated` 与 `refresh` 保留同一输出的回调证据，在下一显示帧与既有同步中复核。过期输出、缺更新、缺交换或未超过空屏边界都不揭盖 |
| §6.5 控制同步 | [requests.go](../../../internal/protocol/requests.go) 的 `DecodeAppSync` 和 [responses.go](../../../internal/protocol/responses.go) 中 `AppSyncResponse.MarshalJSONTo` 配合 [ControlService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java) 的 `sendSync` 和 `acceptSync`。同一控制 revision 可更新预览 |
| §8 交付 | 最后一次实现提交构建 `0.93.0 / 68 / 99`，OnePlus PKR110 保数据覆盖安装。Windows 探针已替换，双清单核验、独立 HTTP MCP、两种画布各 3 次定时自退、正常操作对照和隔离抢占验证见[实测记录](../../verification/virtual-preview-standby.md) |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 提案与独立审查 | 采纳首轮提案审阅意见。序号无法证明新鲜度，故区分可见期、采样起点和最后空屏边界。连续调用会压制探测，故另证真实重叠和 8 路并发。实现审查指出无星号厂商可见任务可能误报空屏、连续空屏可能反复淡入，均已修复并补反例。文审指出接口摘要漏字段，补齐后独立复检 clean |
| 文件划分 | 复用既有 HUD 环、退休撤权路径、传输端点、单调时钟和 Host 的清槽入口，未重复修改相应文件。图标用原生矢量绘制，便于单独驱动光标。旧纹理由 GL 线程异步释放，避免切窗和停止等待驱动 |
| 动效与读取资源 | 保持 2.5 秒周期，仅光标按 125 ms 步进。初版随高刷新率重绘的 CPU 成本过高。活动列表除 8 MiB 总限外再限单行 64 KiB、目标屏 4096 个任务，超限按未知处理，防止异常数据放大解析成本 |
| 实机差异与边界 | 此机旧包回空见黑框，未稳定复现旧图残留。以帧边界反向对照和实机重开核实。首次空屏采集偶见约 5 秒，关闭预览后也可见。按既定 3 秒规则显示短暂异常，随后恢复。无可靠功耗数据，不据此判断续航。未替用户切换依赖 Agent |
| 验证范围 | 全套测试在首次提交前集中执行。末次修正仅动 Java 输出判定及其 JVM 回归，针对该路径补测并重建双端、重验正式包。受控延迟与计数仅在隔离副本，未进正式构建 |

---

## 附：本提案不改变的事项

- 主屏共享、真实虚拟屏上的内容、应用栈与执行权威。
- 调用方的工具参数和结果结构、MCP 工具目录、O/P、租期与 STOP 语义。
- 既有预览开关、悬浮权限、窗口手势、旋转规则、固定 uiautomator 制品和日志白名单。
