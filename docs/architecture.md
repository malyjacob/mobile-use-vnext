# 架构

本文阐述 `mobile-use-vnext` 设备服务的进程与包分层、唯一权威原则、会话与 `O/P` 生命周期、纯算法树投影与基线差分池、并发与恢复屏障、原子恢复账本以及事实分层与发布边界。

---

## 1. 进程与包分层

```mermaid
flowchart TB
    subgraph App["控制 App（com.mobileuse.vnext · 进程监督 & 虚拟屏宿主）"]
        UI["控制 UI · 预览 · 消息中心 · 独立 STOP"]
    end

    subgraph MCP["cmd/device-mcp（127.0.0.1:18882/mcp）"]
        IMCP["internal/mcp<br/>14 工具 · Schema · result v4 / tree v8 · 取消包装"]
        ICLI["internal/client<br/>强类型 HTTP 客户端 · 预分配 P"]
        MLOG["internal/eventlog<br/>有界白名单 JSONL 日志"]
        IMCP --> ICLI
        IMCP --> MLOG
    end

    subgraph SVC["cmd/device-service（127.0.0.1:18880 · flock 进程锁）"]
        HTTP["internal/httpapi<br/>认证 · 严格 JSON · /api/* & /v1/control/*"]
        ENG["internal/engine<br/>唯一业务权威（会话 / O/P / 工作位 / STOP / 恢复）"]
        OBS["internal/observation<br/>纯算法树构造 · 保号 · full/delta"]
        IMG["internal/imaging<br/>纯算法缩放 & JPEG 编码"]
        STO["internal/store<br/>账本 v5 & 消息存储（原子替换）"]
        LOG["internal/eventlog<br/>有界白名单事件日志"]
        AND["internal/android<br/>Shizuku · u2 JSON-RPC · 固定制品"]

        HTTP --> ENG
        ENG --> OBS
        ENG --> IMG
        ENG --> STO
        ENG --> LOG
        ENG --> AND
    end

    ICLI -->|HTTP + Bearer + Contract 81| HTTP
    UI <-->|/v1/control/sync & stop| HTTP
    App -.->|监督 stdin/stdout 回执| MCP
    App -.->|监督 & 桥接 Shizuku| SVC
    AND <-->|Unix Socket + 固定 u2.jar / applist.dex| Shizuku["Shizuku UserService / DisplayService<br/>UID 0 (Root) / UID 2000 (Shell)"]
```

### 依赖边界与隔离设计

- **严格单向组装**：请求链路为 `httpapi → engine →（注入的 Device 接口）android`；`engine` 不直接导入 `internal/android` 或 `internal/store`，而是通过 `cmd` 注入的小接口（`Device`、`Store`、`Projector`、`Differ`、`ImageEncoder`、`WatchEncoder`）解耦。
- **纯算法与纯数据分离**：`internal/device` 仅放原始事实类型（零 I/O、零运行状态）；`internal/observation` 与 `internal/imaging` 为纯函数包（含分镜拼图编码），不接触会话、账本与设备；`internal/treetext` 为引擎与 MCP 共用的 `tree v8` 文本编码器；`internal/android` 仅做有界设备 I/O。
- **适配层隔离**：`internal/mcp` 仅依赖 `protocol`、`treetext`、`client` 与 `eventlog`，不访问 `engine`/`android`/`store`；`server/discover` 与兼容 `initialize` 发布同一份英文 Server Instructions，`tools/list` 发布工具描述及输入 Schema。同一 `/mcp` 入口按协议与 `Mcp-Session-Id` 分流为 `2026-07-28` 无会话通道与 `2025-11-25`/`2025-06-18` 内存有会话通道，旧会话默认空闲 `2 小时` 回收且不写入账本，不承载设备会话、租约、`O/P` 或输入授权权威。
- **存储与日志分离**：`internal/store` 分别维护 `recovery-ledger.json`（只含归属与资源证据）与 `messages.json`（只含待投递消息的 `title` 与 `message`）；`device-service` 与 `device-mcp` 共用 `internal/eventlog`（有界 1024 条，仅收白名单字段，单行 JSONL），队列满丢弃计数，绝不阻塞 STOP。
- **预览内容状态**。引擎仅在虚拟屏观察提交时复用原始前台、窗口和采样区间。明确有前台应用时记录 `present`。仅当前台为 `none`、原始数据为合成单根且同屏窗口表已知为空，无溢出、畸形或冲突时确认 `empty`。证据不足或采样已满 2 秒记为 `unknown`。复用等待终帧不刷新采样时间。
- **空闲复核**。预览可见报告在 1 秒内、屏幕交互且未锁定、会话与显示有效、普通工作及其队列、预留、恢复和清理均空闲时，引擎可独立读取前台。下次起点至少晚于最近明确观察的采样起点和上次发起时刻各 2 秒。仅在连续两次明确无前台时确认空屏，两次间隔 120 ms，每读最多 150 ms，整轮最多 420 ms。稳定空屏无新源帧时暂停，重新可见或与采样区间交叠的帧需复核。普通工作、STOP、失去资格立即取消并使迟到结果失效，无需等待物理读取。复核不占普通工作位，不发布观察、不续租、不产生 P。
- **显示与输出隔离**。全屏和小窗共享[预览内容状态](control-protocol.md#预览画布的内容状态)。本地不透明画面盖住纹理与 HUD。空屏边界推进时丢弃旧输出，只有同代、晚于边界的源帧完成交换并收到对应纹理更新后才可揭开。待命视图不写虚拟屏，也不以像素、帧率或静止时长推断应用退出。
- **只读预览动作 HUD 边界**：控制 App 的 `PreviewHudView` 是叠放于虚拟屏预览 `TextureView` 同级上方的纯本地非交互透明绘制层（`onTouchEvent` 恒返回 `false`），直接订阅 `ControlApplication` 持有的 `PreviewHudTracker` 单例。该轨迹仅经 `POST /v1/control/sync` 响应顶层 `preview_hud` 下发，在编译期与 `ControlState`、`ControlView`、`UiSnapshot` 及摘要/复制路径隔离，不写入虚拟屏 `Surface`，不触碰截图、节点树或视觉变化采样。
- **进程锁与单实例**：`device-service` 启动时在固定运行目录取得 `flock` 进程锁后才加载账本与接触设备；抢锁失败以退出码 `3` 退出。

<details>
<summary>展开查看：Shizuku 传输代次、UID 分域与两阶段虚拟屏创建细节</summary>

1. **传输代次与严格 UID 锁定**：设备服务在 App 私有目录监听 Unix 套接字，校验对端 UID 与内部控制令牌，关联唯一传输代次，每次原语使用一次性数据连接。`UserService` 与 `DisplayService` 执行 UID 仅接受 `0`（Root）或 `2000`（Shell，`-1` 为未知哨兵）；每代首次通过校验的 UID 锁定，代次内漂移立即失效。准备阶段校验固定制品摘要与 u2 回环 RPC 就绪并重验授权后，记录 `android.transport.prepared`（`mode=root|shell`）才发布代次。
2. **按实际执行 UID 分域**：固定命令白名单按 UID 校验制品与 runner 路径，受管文件与目录须属主为进程自身 UID 且 `(mode & 0022) == 0`。路径明细见 [手机侧运维 §2](phone-operations.md#2-文件权限与容量)。
3. **两阶段虚拟屏创建**：Go 服务先经认证桥接发送 `prepare_display`（含 App 实例 UUID 与创建命令 UUID），App 为该次尝试独立绑定专用显示 `UserService`（独立 `tag`、`processNameSuffix`、`daemon(false)`、`version=1`），校验 UID 与当前代次一致后再投递 `create_display`。`ownerPackage` 在 UID 2000 为 `com.android.shell`，UID 0 为 `com.mobileuse.vnext`；显示名 `MobileUseAgent-<创建命令 UUID>`，flags 含 `PUBLIC`、`OWN_CONTENT_ONLY`、`DESTROY_CONTENT_ON_REMOVAL`、`TRUSTED`，优先设置 IME 隐藏；创建后仅对本次虚拟屏（`displayId>0`）反射设置 `IWindowManager.setFixedToUserRotation(id, 1)` 与 `freezeDisplayRotation(id, 0, "MobileUseVirtualDisplay")`（三参不可用时回退两参），将基准用户方向锁在 `ROTATION_0`，不修改 `display 0`，策略结果以 `display.rotation_policy` 事件（`rotation_policy_applied`/`rotation_policy_degraded`）记录且失败不阻断建屏。一次准备只被一次 CREATE 消费。
4. **失联与模式切换**：旧通道断开立即封闭派发并撤销活动/启动中的会话，原回执按各自证据结算；u2 包装进程监视启动时的 Shizuku 服务器身份，变更时主动退出释放原 UiAutomation。STOP 继续独立经 App worker 与 `/v1/control/stop` 送达。
5. **受控命令唤醒与高频只读采集**：`ShizukuUserService` 通过阻塞 `process.waitFor()` 与 `CountDownLatch` 配合有界线程池执行受管命令与管道流传输；对精确匹配的 5 条高频只读命令（`dumpsys display`、`dumpsys SurfaceFlinger --display-id`、`dumpsys activity activities`、`dumpsys activity recents`、`dumpsys window displays`），先经独立线程池与限流内部管道直读 `IBinder.dump`（保持 8 MiB 输出上限与原超时预算），仅在服务不可解析、池满拒绝或 0 字节写出前失败且仍有剩余预算时回退子进程路径。对白名单内的结构化 `input` 命令（`input -d <id> tap|swipe|keyevent|keycombination ...`），复用同一 `parseInput` 校验后经独立的 `mu04-binder-input` 有界线程池直调 `"input"` 系统服务的 `IBinder.shellCommand`：同步 `invoke` 返回与异步 `ResultReceiver` 退出码同时到达才按 POSIX 低 8 位结算；仅在服务或反射方法不可用、`/dev/null` 打开失败、线程池拒绝等确定未跨过远程调用边界的失败且仍有剩余预算时回退子进程，跨过边界后的失败、超时与中断绝不回退。`wm size`/`wm density`、`am stack list`、`cmd package resolve-activity` 与写操作 `am start -W`/`am task focus`/`am stack remove`/`am display move-stack` 复用同一已校验 argv，经 `"window"`/`"activity"`/`"package"` 服务的 `IBinder.shellCommand` 执行；只读命令在零字节写出前可回退，写操作一经跨过远程边界即按 `RESULT_UNKNOWN` 结算。`cat /proc/sys/kernel/random/boot_id` 与 4 条固定 `getprop` 在进程内直读，读取失败或空值才回退。取执行身份时的回执能力自检在同代次已验证时复用 `capability`（显式 `VerifyReceiptCapability` 仍每次重验），同代次迟到或失效的回执不提交成功。`internal/android` 的 `Capture` 并行发起按目标屏的 `GET /hierarchy?display=<id>&compressed=0&max_depth=50` 原始 UTF-8 XML 读取（无代理 HTTP/1.1 Keep-Alive 连接池）与 Shizuku 前台查询；仅当端点返回 `404`（旧包装进程）且总预算仍有余量时，用同一截止与同一端点快照回退 `dumpWindowHierarchy`，其余状态、重定向、取消与传输失败都不回退。层级读取或虚拟屏控制 UI 隔离检查失败时立即取消前台查询并返回错误，前台不可读时降级为 `unknown`。

   `ShizukuU2Main` 提供 `/ping`、`/hierarchy`、`/windows`、`/jsonrpc/0` 与 `/preview-foreground`，其中 `/hierarchy` 与 `/jsonrpc/0` 复用同一 `UiAutomation` 连接：`/hierarchy` 只序列化目标显示（SDK 30+ 先取活跃根并按其窗口归属筛选，再取该屏窗口列表；窗口列表不可用时不伪造空屏），帧内缓存 `windowId` 的显示与边界元数据以避免逐节点 `getWindow()`，帧末同时回收全部窗口对象。连接循环使用有界守护线程池与 HTTP/1.1 Keep-Alive：首请求共用 15 秒绝对读截止，已认证复用连接等待下一首字节最多 30 秒，`GET` 携带请求体即拒回 `400` 并关闭，非 200 响应一律关闭。
   预览复核使用现有认证回环端点的独立短连接 `GET /preview-foreground?display=<正整数>&until_ms=<绝对截止>`。截止采用同机开机后单调毫秒。接入与处理共容纳 8 个普通连接和 1 个预览连接，首请求认证后分流。预览不复用连接，不重试或启动 u2。专用单线程直接调用 Activity 服务的固定 `activities` Binder dump，通过管道流式筛取目标显示，上限 8 MiB。此路径不调用 UiAutomation 或串行命令，不启动备选子进程。只有完整读完、唯一目标段可判定且无已恢复活动或可见任务时才返回 `none`。有明确前台返回 `present`，超时、断开、异常或矛盾按 `unknown` 处理。物理读取尚未结束时不并发重派。
   层级 XML 为每个节点输出源自 `AccessibilityNodeInfo.isEditable()` 的 `editable` 属性。
   Go 解析层优先采信该属性，显式 `false` 或非法值均判为不可编辑，仅在属性缺席时按 `EditText` 类名后缀回退。

   同进程通过白名单代理提供 `dumpWindowHierarchy` 与文字操作，不实例化 `AutomatorServiceImpl`，不注册全局剪贴板监听。Shizuku 包装层复用同一连接，短期、有界地保留非密码可编辑节点副本，用 `AccessibilityNodeInfo.equals()` 比较来源。私有来源号仅在对应连接与显示代次内有效。写前刷新严格校验来源、窗口、包、类、焦点、启用与可见性；写后与读回使用宽松刷新，仅核同源有效非密码对象并采样 `value`、`hintMatchesText`、`focused`，不安装无障碍事件监听，不执行主动选区移动或恢复。带来源的目标直接在核验过的节点上执行一次 `ACTION_SET_TEXT`。仅从未取得来源的路径使用按 SHA-256 固定的 `u2.jar` 中 `DisplayBoundTextService` 的 `getTextOnDisplay`/`setTextOnDisplay`，两条路径互斥。
   对非空的 `setSourceText`，包装层在严格刷新和 `ACTION_SET_TEXT` 之间复用同一节点。仅显示提示时复制非空的 `getText()` 原文。获接受且写后唯一同源样本仍有效时，私有回执可在八个基础成员之外附 `textBeforeWhenShowingHint`。超过 4096 个码点、代理项不配对或采样失败均省略，禁止截断。若该字段使 UTF-8 回复超过 64 MiB，移除后只重新编码一次。`getSourceText` 保持八项，遗留路径不接收此字段。Go 按方法和回执组合严格解码。私有快照仅供当次验证，不写入观察、操作状态、账本或日志。公开树仍反映节点在观察时上报的展示值。

</details>

---

## 2. 唯一权威

`internal/engine` 的互斥状态持有会话、租约、`O/P` 接纳与关闭、输入授权、普通工作位置、收尾进度与恢复判定的**唯一权威**：

- 控制 App 拥有虚拟屏物理资源生命周期并执行服务下发的 `create_display`/`close_display`/`cancel_create`；虚拟屏只读预览（悬浮小窗与预览页）仅消费显示帧，不具备注入输入或生成命令的通道，不构成第二份权威。
- HTTP 认证通过后仍须经 `engine` 准入、认领与提交门禁；客户端持有的 `O/P` 只是不透明引用，归属由认证身份与服务端记录决定。
- **状态锁短小原则**：锁内仅执行有限内存检查与状态切换，绝不在锁内等待设备 I/O、u2 RPC、磁盘写或树算法；所有重逻辑在锁外执行，提交时重新加锁复核。

---

## 3. 会话与 O/P 生命周期

```mermaid
stateDiagram-v2
    [*] --> starting: start() 登记 P 与工作位
    starting --> active: 虚拟屏三源对齐 / 主屏绑定 + 首帧发布
    starting --> ended: 启动失败 / STOP / 丢屏
    active --> ended: end() / STOP / 租约到期 / App重建 / 失联 / 丢屏
    ended --> [*]: 转入退休记录 + 有界收尾
```

### 会话

- **租期规则**：`start` 初始化、激活与首个 `full` 观察成功发布使用 `StartLeaseDuration=30min`（`max(expires_at, now + 30min)`）；普通活动（`observe`/`snap`/`watch`/`app(list)` 准入续租一次，`act` 认领、五种 `app` 变更认领、`wait_for` 准入、成功发布新 `O`、受管 `shell` 派发后单次结案）按 `ActivityLeaseDuration=20min` 单调延长（不继承显式 `keepalive` 时长，不截短更长租期）。显式带 `O`/`P` 且定位到当前未过期活动会话的 `status`/`diagnose` 与成功 `inspect` 也按 20min 续租；无引用 `status({})`/`diagnose({})`、`app(find)`、`notify` 不续租。
- **显式 `keepalive`**：同一状态锁内校验会话仍 `active` 且未到期后直接覆盖常规 `expires_at = now + duration_minutes`（5–120 整数，省略 30 分钟，可延长也可缩短，无累计时长硬上限；受管 `shell` 运行期取常规与工作保护较大者）。
- **终结原因与只读历史**：会话仅因外部不可抗力或启动阶段失败结束（`client_end`、STOP 原因、`lease_expired`、`app_restarted`、`service_shutdown`/`service_restarted`、`device_unavailable`、`display_create_unconfirmed` 等）。新会话启动后旧会话退入有界历史；同帧 `session` 与 `cleanup` 必属同一原会话。

> **核心承诺**：除外部不可抗力（`end`、STOP、App 实例变化、设备不可达、服务退出/重启、租约到期）外，任何内部原因都不得撤销会话、不得让会话无法继续使用、不得让服务锁死到只能重启手机。（该保证约束工具级期限与内部未决事实；启动阶段失败、设备/App 不可达、账本不可写与当前能力门禁仍按契约拒绝。）

### O（观察）

- 公开状态：`ready`、`claimed`、`retired`、`expired`。
- **帧级几何权威**：采集帧携带的 `DisplayEvidence`（同帧前后两次显示读数）是该帧几何的第一权威；无冲突且身份核验一致时以证据宽高/旋转裁剪节点、编码附图并同步 `session.Display`，冲突或身份不符报 `409 stale_screen`；控制心跳与 `ProbeDisplay` 仅作辅助同步。
- 每次成功提交发布一个新 `O`（同时将上一 `ready O` 置为 `retired`，同一会话最多一个 `ready O`）；`act` 在静态检查通过并取得工作位后单向将 `O` 从 `ready` 转为 `claimed`（认领后即使未派发也不归还）；`snap`/`watch` 的只读图片提交不发布 `O`。
- 过期由每秒时钟与请求惰性检查共同触发，有效期 `min(本次采集最早读取起点 + 15min, 发布时续租后的 session.expires_at)`；保留上限 `MaxObservations=32`（当前 `O`、认领中 `O` 与基线池内基线受保护）。

### P（操作）

- 公开状态：`running → finished`；不存在返回 `409 operation_unknown`。客户端可通过 `X-Mobile-Use-Operation` 预分配（`P` + 字母/数字/`-`/`_`，总长 ≤64）；服务端缺省生成 `P<4位>_<seq>`（`O` 共用同一 4 位实例标签）。
- 同一 `P` 重复到达仅返回原操作公开视图，绝不二次派发；`status(P)`、重复 `P` 与冻结结果不带 `observation`。`recovery` 不缓存首响 `call`，而是由 `planRecovery` 在锁外根据 `e.mu` 内快照的有界事实动态投影为 `{action[, call][, message]}`。
- `status` 支持可选 `wait_ms`（`0–5000`，仅无引用自身查询与 `P` 引用允许正值）。有限等待实现位于 [status_wait.go](../internal/engine/status_wait.go)：每次状态变化在锁内关闭并替换可广播的变化通道，等待期间不持有 `e.mu`、不占普通工作位/FIFO/交付队列，也不在循环内重复续租；租期到期、心跳失鲜或交接截止等纯时间边界通过最近截止定时器唤醒重验。
- 5 种 `app` 变更的终态 `AppView` 在同一锁内定格（内存留存，服务重启不恢复；`find`/`list`/运行态/`work_deadline` 仅回 `app.kind`）。
- 记录上限 `MaxOperations=256`，已封闭 `P` 集合上限 `512`（有正面未接纳证据返 `not_executed` + `request_closed=true`；记录已淘汰只剩封闭标记时 `end(P)` 返回 `409 operation_unknown` + `outcome=uncertain` + `request_closed=true`，不误关其他会话）。
- `diagnose` 在引擎内按 Agent、会话代次与登记实例隔离。无引用优先本人当前会话，其次最近仍保留的已结束会话，最后回退到本人在册操作。登记时记录归属，首次权威终态合并计数、阶段时长与有界样本，查询时加入运行项。P 淘汰不扣减会话计数。统计只在内存中，退休记录压缩或删除时释放。
- 观察发布前在锁外比较紧凑读树节点和去重引用，提交门禁通过后才把标量摘要关联到 P 和 O。O 的来源和认领关系按登记实例检查。P 不持有观察树。每个性能流按需维护最多 8192 个不同毫秒键的不可变 AVL 树。查询在锁内取得根、标量和有限样本，锁外计算分位、排序、裁剪并编码。统计不授予执行权，不参与恢复、续租判定和设备调度。

### app（统一应用生命周期）

`app` 以单一入口统筹 `find`/`list`（查询，不消费 `O`、`find` 用 detached `P`、`list` 绑定 `reference` 原会话）与 `open`/`claim`/`handoff`/`close`/`kill`（消费当前 `ready O`，成功后发布原会话屏 full 无图后观察；主屏仅限 `find`/`list`/`open`）。

<details>
<summary>展开查看：task 归属三态、迁移保护池、close 关闭资格与 kill 校验细节</summary>

1. **归属分类（实时双屏软所有权）**：虚拟会话以全设备实时任务快照为准——私屏 `D` 上非控制 App 的 live 任务除台账中仍匹配显示代次的显式 `borrowed` 外一律为 `owned`；主屏 `0` 或其他屏上的任务一律 `shared`（原则上以主屏为准）。`borrowed` 只来自显式 `claim` 或被 `singleTask` 吸回的原主屏任务；`handoff` 后交还 `shared`。每次 `list`/`open`/`close`/`handoff`/`kill`/`claim` 前先对账：已证伪在外的台账项剪出并撤销对应包关闭资格，借入窗口不可见且无在途迁移保护时解除保护；仅清除已证伪缓存，绝不认领陌生任务。
2. **根级 `task_transfers` 迁移保护池**：`claim`/`handoff` 派发前写入 `in`/`out` 与 `prepared`/`may_dispatch`/`terminated`/`not_dispatched`/`unknown`/`released`；所有删除路径必查保护池，出站未确认或已交出任务禁止被旧清理路径按 ID 删除。旧清理须跳过已交还任务；后续显式 `claim` 仅按在途迁移与活跃待清理引用重新判定。同一 task 有在途迁移责任或仍被活跃 `CleanupPending` 引用时再 `claim` 报 `task_lifecycle_busy`；已停止的 `CleanupUnconfirmed` 退休记录不再阻塞。保护池确定性回收：`released`/`not_dispatched`/`terminated` 在无活跃待清理引用时立即删除，跨 boot 记录立即删除，`unknown` 在原会话非活跃、`CreatedAt` 非零、已满 5 分钟且无活跃待清理引用时删除；每次容量检查前与每秒 housekeeping、收尾完成、退休裁剪和恢复时执行。进程重启把 `prepared` 归一为 `not_dispatched`、`may_dispatch` 归一为 `unknown`。
   **关闭后的复用保护**。虚屏 close 逐项检查，批量部分成功时也适用。对移除成功且最近任务确认清除、冻结与派发前复核的正 root 和已知用户均一致的目标，在原会话同代授权下记录任务号、包、root、用户、屏幕和代次。按移除回执起算 10 秒，最多 16 项，重复任务号更新，满时淘汰最早项，撤权失效。记录仅限制复用，与整包 kill 资格独立。open 对有有效记录的包使用保留未知叶的完整任务快照，若首选项命中且未由前台包及任务号共同确认，或记录对应 ID 身份不全，则在认领前复读一次任务与前台。仅最终可判快照用于对账，未知叶 ID 保留供对账，具名任务用于选择及启动基线。详见[应用操作](interface.md#虚屏任务切换)。

3. **`open`/`claim`/`handoff`/`close`**：`open` 启动前以最终选定的全设备任务快照作基线并对账；复用只取目标屏同包窗口并按实时软所有权保留 `owned`/`borrowed`。无复用且主屏同 Android user 0 存在同包任务时，消费 `O` 前读取主屏前台：命中该包前台返回 `409 open_refused_primary_foreground`，前台不可确认返回 `409 foreground_unknown`，两者都不消费 `O`；主屏仅后台存在时允许尝试，启动后按三路归类：唯一新建落虚屏记 `owned`，唯一原主屏任务迁入虚屏记 `borrowed`（`reused=true`），留主屏或落他屏返回 `409 application_moved`。虚屏启动追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`（`0x18800000`），主屏保持 `0x18000000`，仅作源头减噪；部分 ROM 仍可能在 `recents` 中保留该虚屏任务，引擎以实时双屏软所有权与收尾候选对账兜底，不依赖该 flag 生效。`claim` 要求主屏 live task 精确且 root 仅单个 leaf；`handoff` 交还虚屏 D 上唯一匹配的非控制 live 任务，仍需 root 仅含单个 leaf 且无在途迁移阻挡（默认不恢复前台）；`close` 冻结至多 16 个虚屏 live 目标并独立核验 `recents`（`complete=true` 需全关闭且全确认 `recents`）。
4. **关闭资格与 `kill` 整包强停**：`close` 确认移除软 `owned` 窗口时在同一提交内建立 5 分钟关闭资格（绑定会话/显示代次、boot、Android 用户、包与安装身份；最多 64 条；`borrowed`/未确认/安装身份未知/在途迁移不建资格），未预登记的 live 窗口同样适用。`kill` 执行一次 `am force-stop --user <id> <pkg>`：`task_id` 入口需精确匹配本屏 live 软 `owned`，`app` 入口在无 live 任务时可凭有效关闭资格进入；虚屏 D 上该包全部 live 必须为软 `owned`（含 `borrowed` 报 `kill_refused_not_owned`），他屏仍有同包任务优先报 `kill_refused_task_elsewhere` 并撤销关闭资格。派发前锁外读取任务、安装身份、进程、FGS/播放与 root 状态，认领后派发前再次重验，整个调用仅派发一次 `force-stop`。

</details>

### 点击证据的生成与重验

普通观察与维护采集共用 `compressed=false, maxDepth=50`。目标层级 GET 请求 `compressed=0`，仅在原有 404 回退时把相同参数传给 RPC，沿用原期限。Java 在等待空闲前同时设置 wrapper 与固定 UiDevice，保留可取得的不重要节点。不可见节点过滤、深度和字节上限仍然生效。阅读树的精简发生在投影阶段。

窗口元数据查不到时，采集端省略 `display-id` 并标记 `window-meta-missing="true"`。仅允许窗口 ID 明确且与有绑定的连续直接父链相同的节点继承显示。该段不提供新的可写来源或推断依据。孤立根、跨窗、无效 ID 和矛盾的标记令整帧不可用。明确的主屏 0 保持有效。旧格式缺省显示值继续按原始父链解析。跨屏筛选前先记同父节点出现次序，过滤掉的子分支和断边单独标识。不能把重新挂到显示根的节点当成自然窗口根。

引擎在锁外为每次采集建立按原始索引排列的点击证明。原生 `clickable=true` 获得 `native`。没有原生正证据时，明确的标准点击动作获得 `declared`。只有原生和动作声明均为已知假，才考虑结构推断。空动作列表与读取失败有别。动作表读取保留已经见到的点击，未读全且没找到点击则为未知。无需保存动作标签或整张表。

**结构推断**只使用当前帧。窗口清单须完整，目标窗口唯一、同包、同屏且可触区域是实际取得的非空单矩形。要求局部节点启用、可见、屏幕框和原始框与裁剪结果一致，子框在父框内。到窗口根的路径须连续、证据完整且无触摸委托。候选没有自身文案、焦点、选择、保护、编辑、滚动、额外交互或冲突语义。子树最多 9 个节点，叶上方最多两层无标签、不重要的被动包装，每层有 1–3 个孩子。叶之间无正面积重叠。直接参照的根允许点击和可聚焦，后代仍须被动。按以下顺序记录首个完整证明，外部统一显示 `inferred`。

| 主规则 | 必要结构 |
| --- | --- |
| G，同组图文 | 不滚动的真实父级下，原始连续三项有两项直接点击，另一项为候选。图文类型、顺序与方向一致，宽高最大与最小之比各不超过 1.2。沿横轴或纵轴顺排或逆排，无重叠，间距至多为最短主轴边的 1/2，交轴公共部分至少为最大交轴边的 4/5。多组三元组方向冲突则放弃 G |
| R，重复列表行 | 滚动父级下三项同样连续且有两项直接点击，同行根类名非空且一致。自上而下无重叠，行宽至少为父宽的 70% 和行高的两倍，行高占屏幕短边的 6%–24%，最大与最小之比不超过 1.25。左右边各自极差至多为父宽的 5%，间距至多为最短行高的 1/3。叶依次为图文、双文或图文文，各段 1–48 码点。对应叶归一化中心的横纵极差各不超过 0.15。至少一列文字拥有三行相同且各行唯一的非占位完整资源 ID（排除短名按 ASCII 忽略大小写包含 `obfuscated` 的占位 ID） |
| I，独立图文 | 真实容器重要、图不重要、文字重要。没有邻居要求。单个图标、计数文字或重要性本身均不足以授予点击 |

G 和 I 的单元恰有一个无标签图像叶和一个 1–16 码点的文字叶。单元宽、高都在屏幕短边的 4%–28% 内，长宽比不超过 3，图宽高各占对应边至少 1/5。图文在一轴完全分离且间距至多为该边的 1/3，在另一轴的投影重合至少为较短投影的 1/2。所有边界含等号，使用净化后、截短前的文字和整数几何。

先冻结直接参照，推断结果不能再作参照。同叶候选按 G、R、I 优先级选择，同级仅保留连续祖先链上同框的最外层，否则整组放弃。不同叶组的祖孙候选或同窗等框候选相互否决。仅为存续的原始容器增加自身点击。规则不扩框，不覆盖原生布尔值。准备过程可中断，同一帧的预览、基线比较、详细树、阅读树和规划共享结果。导出的证明表不具有执行权。

可编辑、可勾选、可滚动的角色优先。带标签的点击目标为 `button`，无字的可点击容器保留 `view` 供阅读投影提升。明确的按钮类按完整类名识别，包含 Android Button、ImageButton，AppCompatButton、AppCompatImageButton，MaterialButton 与 FloatingActionButton。类名只能提供角色，不能单独提供点击。保号按有效动作集匹配，公开等级变化参与树比较，内部证明单独变化仍更新原始采集。

重验先处理授权、显示、任务、前台与采集有效性。唯一定位后核对原点击证明，覆盖原目标、祖先、共位对象、委托承接者和相关锚点。失去被动资格、等级改变或推断主规则变化时拒绝旧计划。原生点击仍成立时，声明的冗余变化不单独构成失效。同一规则仍成立时无需固定邻居编号。唯一容器重锚也必须核对证明，不以等级拆解歧义。普通点击在明确失效时不再等待重试帧。写后提交使用自己的复查额度，不能重写或重复提交。

### 触摸层级与动作资格

引擎在锁外以原始拓扑、窗口证据及公开来源映射规划触摸。异窗比较窗口层级；同窗仅在最近公共祖先分叉处比较同父兄弟绘制序，相等或缺失时按兄弟顺序推定。层序是避让启发式，不是触摸接收者证明。

ref 使用[同窗重叠四级梯队](interface.md#同窗重叠四级梯队)：L1 常规避让，L2 完全包围层静默让位，L3 永久禁区以外按局部重叠评分放行并警告，L4 未找到可接受方案时拒绝。永久禁区包括跨窗、禁用/受保护、内部交互边界、外部严格真子集小控件；滚动另保留 DrawerLayout 实体抽屉、委托准入合成遮罩、具明确绘制前景证据且支持请求轴的外部局部滚动容器及内部非同视口同轴/双向子滚动容器。bubble/共位/同视口委托仅用 L1/L2。评分、子树归属、载体绑定、被动后代透传及 Tier 4/5 二次门禁共享同级豁免。

重验保持目标身份 Tier 1–5、能力、显示与前台检查，不得升级梯队。L2/L3 检查 E 签名多重集增长（滚动正交子容器不进 E）；L3 原点/原轨迹及重选均检查相关局部遮挡签名覆盖（滚动 L3 签名另区分内外来源与绘制前景/同动作证据）。轻量签名不含文案、几何与完整祖先路径，同签名等量替换可能通过。静态 L3 不重锚；静态 L1/L2 可按既有条件零派发重锚（`container_rebind`/`text_rebind`/`scroll_rebind`，L2 重锚须满足 `enclosingSigs` 覆盖守恒与 `tier4Proven`）；其余瞬态 `target_changed` 仍可经可中断 150ms 进行第二帧瞬态复检。

### 受控滚动与原始手势

scroll 按 direction/amount 在选定容器的完整裁剪视口内计算目标行程，step/half/page/full 比例为 15%/30%/60%/85%，最小行程 32/48/48/48px，注入时长 500/450/400/300ms。仅在 `ACTION_DOWN` 起点判定遮挡并在二维可行域内选择落点：非同视口同轴/双向子滚动容器与明确绘制前景且支持请求轴的外部局部滚动容器为硬禁区，完全包围层 E、正交子滚动容器及无类名方向的未知轴嵌套扁平条带在 L2 静默让位，其余同窗局部遮挡与方向证据冲突或未知且非扁平的非同视口子滚动容器在 L3 以 `overlapped_trajectory` 警告执行。L1/L2 共同优先最大实际行程，等长优先 L1；良性区无解时才进入 L3 最小化起点风险。网格边线每轴最多 128 条，超限时退化为确定性固定采样集并在证据不足时拒绝。

坐标 scroll 先按已知窗口清单过滤，再归约最内层拥有者并在选定分支内规划。前景容器轴不兼容时可尝试其他同轴候选，全部直接拥有者轴失配时每条分支仅向上尝试首个可执行的非共享兼容祖先。跨入口共用同一轨迹规划器，容器提升、内层委托、重验原段复用和风险签名见[接口契约](interface.md#静态目标解析与-5-码-422-正交收口)。`ACTION_DOWN` 起点严守同层与更高层异窗硬禁区；按下后 `MOVE`/`UP` 允许穿过同窗或异窗障碍并离开容器与本窗可触区，终点仅要求留在目标显示的屏内。裸 `swipe` 在起点按普通坐标规则核对最高可触窗口，静态节点命中分类供后观察判稳使用，不参与跨帧派发授权。

### 坐标输入与双指手势

普通坐标 tap/long_press/text 允许同窗竞争并给出 ambiguous_point warning。重验检查显示、前台包/任务及已知窗口最高窗，不匹配同窗节点。原窗口已知、新帧未知返回 503 hierarchy_unavailable；原帧未知的兼容路径不证明窗口跨帧未变。普通坐标可指向 IME 或系统窗口。

double_tap/pinch 保留显示前后双读数、输入代次与唯一最高前台应用窗口要求，重验核对窗口 ID/类型/包/矩形、任务/Android 用户与 UID。pinch 使用屏与窗口可触区交集，按固定档位、原轴及端点复检异窗与物理范围。静态同窗阻塞按干净轴、包围层让位、局部重叠评分依次选轴。输入仍经受管链一次派发，STOP 不等待设备，也不保证撤回已派发事件。

窗口检查不能保证识别同窗切页；无 warning 不证明命中，executed 只表达派发执行事实。warning 在 engine 按原观察规划并随实际派发累计，运行期 `text_focus_conflict`、`text_readback_mismatch`、`text_readback_unavailable`、`text_enter_newline` 记录受控枚举与码点长度（`text_enter_newline` 不带长度与 `refs`）；running 查询不清内部事实，仅在已派发终态投影；`not_executed` 不输出 warning。首次响应、重复 P 与终态 status 使用同一终态快照。单次响应上限 6 条（含一条 `action_completion_unknown`）。完整格式与能力边界见[接口契约](interface.md#warnings-规划降级与运行期提示)。

八种 `act` 认领后返回 `uncertain` 时均尝试交付新的可操作 O。首响已交付有效新 O（或重放确认活动原会话已有同代/更新的有效 O）时，`recovery` 返回 `action="check"` 与受控 `message`；无新 O 且会话仍活动、无实时阻塞时，返回 `action="check"`、`call=observe({"reference":"<P>"})` 与 `message`。重复 P 或终态查询不重采。`action_completion_unknown` 提示原输入可能迟到生效，即使 `quality.state=stable` 也不能据此重复操作。判稳预算耗尽仍可交付合法帧，详见[动作契约](interface.md#6-post-apiact)。

### text 的复合输入阶段

引擎在同一 P、同一工作位内用 `textStage` 记录各原语事实。重验后按实际授权的编辑器绑定，原生来源唯一可区分同名框。已聚焦且绑定成功的 ref 跳过点击，其他路径至多安全点击一次并只读复查至多 3 次（上限 1200ms）。坐标输入须先唯一绑定覆盖授权点的安全焦点框；仅当覆盖点击点的节点已持焦却仍绑定失败时早停，同屏残留焦点不打断轮询。已绑定来源失效时停止，不切换路径重写。写入阶段同屏其他聚焦编辑框不再一票否决，记录 `text_focus_conflict` warning。

- 写入至多一次。`CandidateCount==1 && Issued && !Accepted`（控件拒写）跳过读回轮询，不判定匹配且永不进入提交，统一返回 `409 text_result_uncertain`（`stage=write`、`reason=write_rejected`、`candidate_count=1`、`outcome=uncertain`），在原会话有效且未超时时经 `ActTextWrite` 档判稳交付新 `ready O`（首次交付有效新 O 时 `recovery` 为 `check` 提示消息；无新 O 且活动会话无阻塞时 `recovery` 附 `call=observe({"reference":"<P>"})` 与提示消息；STOP 返回 `409 control_revoked` 且不附 `candidate_count`）。仅 `accepted=true` 进入写后验证：非空请求只接受全文精确吻合；清空还可在控件上报 `hintMatchesText=true` 时确认。写后刷新不要求保持焦点、启用或可见，提示态与空文本均读作空串。即时不符时按 `40ms`、`80ms`、`150ms` 退避，只读轮询至多 3 次，完整回执后总预算为 1000ms。来源零候选立即记 `node_stale`。仅遗留无来源路径保留一次写后重绑。
- 引擎对即时与轮询样本复用原始写回执。若获接受的非空写入读回值恰好等于写前提示态原文加请求全文，归类为 `suspected_decorated_prefix`。只有最终选中的不符样本决定警告。后续精确吻合仍可确认写入。前缀可能属于真实正文，因此该警告不改变原始展示值或吻合判据。
- `accepted=true` 统一结算：读回不符/不可用一律记录运行期 warning 并继续提交 `write=executed`（废除 `stage=verify` 的 `409 text_submit_not_executed` 出口）；省略 `submit` 返回 `executed` 并附后观察，携带 `submit` 继续进入提交阶段（轮询期间若原工作撤权或预算耗尽仍按 `uncertain` 终止，绝不提交）。
- 提交前安全门禁（至多派发一次，永不重放）：`submit="n..."` 依赖按钮自身新鲜帧重验（最多 2 帧 / `150ms`），不再二次读回输入框，按钮失败走 `partial`（`stage=submit`）+ 新 `ready O` + 已记录 warning。`submit="enter_key"` 去掉内容全等校验，保留同前台、输入框唯一存活且持焦、无未消退双焦点冲突门禁（遗留零候选重绑结果回写绑定状态供后续冲突复核与换行检测复用）；若验证阶段已吻合而此次读回不符/缺值则对称补记 `stage=verify` warning（不叠记第二种读回 warning）；安全门禁失败走 `partial`（`stage=submit`）+ 新 `ready O`。`enter_key` 确认 `executed` 且后观察成功时，零额外 RPC 检测同源非密码输入框是否新增单个换行符（`\n` 或 `\r\n`）；命中时保持 `outcome=executed` 并追加 `warning(code="text_enter_newline", stage="submit", reason="newline_inserted")`。确认只针对取证时刻。STOP 不等设备，已派发命令可能继续生效。
- `focus_unconfirmed`（聚焦点击已派发、写入未尝试）在原会话有效且未超时时经 `Act` 档短暂判稳交付新 `ready O`，首次交付有效新 O 时 `recovery` 为 `check` 提示消息；无新 O 且活动会话无阻塞时 `recovery` 附 `call=observe({"reference":"<P>"})` 与提示消息。STOP/撤权优先。
- 携带 `submit` 的已认领请求发布仅含 `write`/`submit` 的 `text_input`；纯写入（省略 `submit`）永远省略。控制同步投影仍由 `ShouldSubmit()` 派生 `work.auto_submit`。完整时限、证据与错误见 [接口契约 §6](interface.md#6-post-apiact)。

### 条件等待（wait_for）

`inspect`、独立 `wait_for` 和 `act.wait_for` 在 `internal/observation` 共用[精简对象查询](interface.md#精简对象与状态)。查询在锁外按精简节点前序匹配文字、角色和自身动作，再逐项判断状态。完整公开树用于补看和解释文字来源。仅在补看文字时按原规则重做精简投影，随标签提升保留逐段来源，并核对投影与留存快照一致。展开块按详细树区间去重，优先保留明确命中。索引仅在本次读取中使用。

独立 `wait_for` 独占普通工作位。`act.wait_for` 在动作的原工作位等待，沿用同一 P 和原显示绑定。请求在认领 O 前校验并编译查询。内嵌等待与 `watch` 互斥，可带顶层 `image`。仅完整动作确认为 `executed` 时，等待才接管后观察选帧，跳过普通收敛采样。纯写入的读回警告不影响已确认的执行事实。自动提交须等提交确认。重验交付、焦点未确认、`partial`、`uncertain` 与未执行分支沿用各自的观察和恢复规则，不附 `wait`。

两种入口共用[等待采样与验证](../internal/engine/wait_for.go)。预览帧不推进编号、基线或 revision。查询判断当帧页面，不追踪动作来源对象。默认目标命中即退出。`stable=true` 要求连续三帧内容摘要相同，目标只需在通过稳定门的当帧满足。采样起点至少相隔 600ms，单帧上限取 16s 和剩余窗口的较小值，最多 80 个有效样本。无目标且不要求稳定时可中断地等满指定时间，只采一次终帧。

命中即复用当帧。采样失败会打断连续计数并清除可复用候选。窗口到期或样本达到上限时记录 `timeout`，仅复用 15s 内且之后没有失败的末次有效帧，否则另取一次终帧。纯定时记录 `elapsed`。`observation.quality` 描述选中帧，首帧命中可为 `unknown/1/condition`，纯定时为 `unknown/0/not_sampled`。退出原因与终帧判定分开记录，`timeout` 也可以对应 `condition=met`。

#### 动作后等待的阶段与期限

[动作后等待](../internal/engine/act_wait.go)使用同一个可撤销的根上下文。取位后，重验、派发和确认受动作阶段期限 `2 × WorkTimeout + 10s`（默认 50s）限制。完整动作确认时刻记为 E。引擎在锁内重验原 P、工作归属、会话、显示、设备、撤权和原截止，随后将工作切换为只读。后观察上下文从同一个根上下文独立派生，与工作截止同步切换。动作阶段的旧计时器不再约束只读工作，已派发请求仍受原期限约束。

- 从 E 起按动作档补足剩余首帧间隔 D。转场档为 200ms，滚动或滑动为 500ms，纯写入和轻量编辑键为 80ms。间隔可中断，已耗满就立即开始等待。目标、纯稳定和纯定时都从等待开始时刻计算 `timeout_s` 和 `wait.elapsed_ms`，耗时统计至验证发布或失败。
- 设 N 为生效的 `timeout_s`（内嵌时默认 5 秒）。后观察工作截止为 `E + D + N + 40s`，不累加未用的动作时间。等待退出后，验证采集的截止取工作截止与退出后 35s 的较早者。默认配置下，组合工作从取位算起最长 `90.5s + N`，默认等待时上界 95.5s，最大 130.5s。
- 服务端为组合请求单独设置 `N + 110s` 的 HTTP 写期限。若设置失败，服务端在认领 O 前返回 `503 delivery_unavailable`。Go 客户端隐式超时为 `N + 150s`，仍服从显式超时与父上下文。HTTP 响应断链不撤回动作，MCP 取消沿用动作的 `end(P)` 路径。

有目标时，在锁外为 full 和每份合格差分对应的完整精简树预计算有界查询摘要。提交前在锁内按当前时间检查撤权、工作截止和验证截止，只有通过才发布一份 O，并将实际选中的编号与等待摘要一起保存在原 P。空差分也按完整快照判断。仅目标等待且成功发布 O 才记录 `observation_id` 和 `condition`。查询正文不进入 P、控制同步或日志。

验证超时不能推进编号、基线或 revision。工作仍有效时保留 `executed`，按 `post_observation_failed` 结案，只将真实的退出原因和耗时写入 `wait`。等待中途失败且尚无触发原因时省略 `wait`。结案前若撤权，记 `executed_revoked`。仅工作到期则记 `work_deadline`。两种情况下都不交付图树，终态 P 只保留发布时已提交的等待摘要。`status(P)` 和重复 P 只在终态投影该摘要。

### 只读截图（snap）

`snap` 在普通工作位读取当前帧。全屏与 `top`/`middle`/`bottom` 接受 O 或 P，节点与自由矩形只接受 O。排队至多 45 秒，期间只固定会话与显示身份。取位时重新解析引用，取得所需的不可变观察数据并按 20 分钟续租一次。取位后预算 25 秒。首次 `ProbeDisplay`（≤5 秒）对齐实时屏幕。局部 O 必须与原观察的显示 ID、代次、尺寸和旋转全部一致，P 预设按实时几何计算。局部读取每次探测都需要可靠几何。详见[坐标与错误分支](interface.md#51-post-apisnap)。

**按观察保留选区。** 构造观察候选时先索引 compact 的最终叶节点，再按完整公开树前序访问。对有完整子树的 compact 叶，直接在该子树内归集合格的可见文字和图像，子树互不重叠。总工作量随两棵树的节点数线性增长。以目标裁屏后的自身框 B 为准，候选必须与 B 有正面积相交，且各边越出 B 不超过该轴长度的十分之一（向下取整）。只为外接框发生变化的编号保存稀疏映射，将有序条目的序列化开销计入单份和总保留预算。选区随原观察提交和淘汰，不进入公开树、差分或日志。普通节点读取通过原始映射和稀疏表直接取框。详细树查询与历史差分基线选择不改变这些范围。

**严格节点。** 装饰摘要只支持普通包围盒裁剪，严格请求在采集前拒绝。其他节点只有 `node` 配合 `strict=true` 额外采集一次实时树。引擎在锁外核对前台包、任务、窗口和可见性，使用临时投影和双向唯一的 Tier 1–4 匹配，不走整页平移、重锚、重试、冒泡或输入派发。自身文字和描述逐字段比对，折叠目标同时核对被吸收内容。金额、相对时间、明确进度的数值变化须有同一条目内独立且唯一的固定文字依据。独立字段至多向上借用最近可识别条目，不能跨滚动容器、窗口根或显示根。每侧检查至多 64 个后代，必要证据不足即拒绝。新旧 B 与新旧最终框各自要求交集覆盖双方至少 95%。通过后仍用旧框。实时树不推进公开编号、观察历史、基线或输入授权。

**一次交付。** 按实时 SFID 读取一帧（≤10 秒），按整屏上限和尺寸校验 Raw 或 PNG，先按原步幅建立选区视图，再等比缩小并编码一次 JPEG。读帧和编码后各复探显示。严格节点的树、图采集起点相距不得超过 3 秒。提交前重查会话、工作位、显示代次、撤权、取消、期限和 15 秒图龄。成功首响交付顶层只读 `image`，局部图带原屏 `crop`。不发布或消耗 O。失败、重放和 `status(P)` 均无图与选区。

### 连续画面观察（watch）

`watch(reference, fps, frames)` 独占普通工作位，在单次调用内按绝对节拍采集 `2–12` 帧（`fps ∈ {0.5,1,2}`，默认 `1`/`6`）：采样前 `ProbeDisplay` 固定目标 SFID，每帧读入后立即缩入目标格并释放原始 Raw 缓冲；采样末再次核验显示身份，按实际帧数选择紧凑网格，将各格拼成一张带 `#1..#N` 角标的分镜 JPEG。工作期限为计划跨度 + `15s`（最长 37s）。

- **只读边界**：不读树、不发布或消费 `O`、不确认基线、不改 `revision`；引用通过工作位准入后按 20min 续租。成功只交付 `Result.Watch` 摘要与顶层 `image`，重复 `P` 与 `status(P)` 永不携带图片。
- **帧时间事实**：`frame_offsets_ms` 以采样起点 `t0` 为零点，按真实 `captured_at` 计算；慢帧越过下一拍时记 `dropped_frames` 并推进，不把理想节拍伪装成真实采集时间。
- **取消与提交**：STOP/撤权/取消立即中断采样循环，按 `revoked` > `cancelled` > `work_deadline` 冻结且不交付部分图片；成功提交要求有效帧 `>= 2`、结束显示核验通过、末帧年龄 `<= CaptureMaxAge` 且分镜 JPEG `<= 2 MiB`。

---

## 4. full/delta 与提交条件

常规采集 `captureAndPublish` 和等待验证 `completeWaitCapture` 遵循“锁外采集投影 → 锁内原子提交”流水线（单次 `Capture` 并行发起 u2 回环树读取与 Shizuku 前台查询；`ProbeDisplay` 与前台读取中的高频只读 `dumpsys` 优先经 `IBinder.dump` 限流直读，仅在不可用或 0 字节写出前失败且尚有余量时回退子进程）：

```mermaid
flowchart LR
    C1["1. 常规路径，可选动作后连拍"] --> C2["2. 核验逻辑屏，按需收敛采样"]
    C2 --> C3["3. 可选附图、读取或刷新树、编码"]
    W1["独立或动作后等待选帧"] --> W2["验证显示，可选附图，复用候选或终采"]
    W2 --> C4
    C3 --> C4["4. 相邻保号、历史补号与唯一 compact 投影"]
    C4 --> C5["5. 按需比较画面、多基线池候选与 tree v8 字节对比"]
    C5 --> C6{"6. 锁内原子提交门禁<br/>（epoch / work / display / STOP / 期限）"}
    C6 -->|通过| OK["原子淘汰、更新基线与连续性、发布新 O"]
    C6 -->|失效或 STOP| DROP["整份丢弃候选（零污染）"]
```

<details>
<summary>展开查看：收敛采样预算、compact 投影、6 阶段保号与图片约束</summary>

1. **收敛采样策略**：`start`、普通 `act` 后观察（含连拍后观察）与 5 种 `app` 变更后观察执行收敛采样。`act.wait_for` 进入等待后只沿用动作档的 `InitialDelay`。普通采样在连续 2 帧的节点身份链、公开树规范编码与前台/几何摘要一致时停止。`scroll`/`swipe` 还可依据下文的连续三帧位移证据停止采样。每个策略固定持有 `InitialDelay`（首帧前可中断静默延后）、`MinSamples`、`MaxSamples`、`MinDwell`、`MaxBudget`（全局上限 `maxSettleBudget = 5s`）以及可选的近空续采参数 `SparseMaxWait`、`SparsePollInterval`、`SparseMaxSamples`；`act` 按动作分流，`text` 省略 `submit` 时归入纯写入档 `ActTextWrite`（仅携带 `submit` 归入转场档 `Act`）。请求 `watch` 的 `act` 先在同一工作位完成连拍子阶段（绝对节拍、至少 2 帧、单张分镜编码；子期限为 `min(动作确认 + 计划跨度 + WatchWorkReserve, 原工作截止 − 10s)`），再进入后观察；连拍耗时直接扣减 `InitialDelay` 的剩余等待，判稳规则不变。对 `act` 路径与 `app.open`，`InitialDelay` 以动作派发确认完成时刻（`SettleAnchor`；`app.open` 在 `FocusTask`/`LaunchApp` 回执确认后写入，复合 `text` 若提交未派发产出 `outcome=partial` 则沿用写入确认时刻，`write_rejected` 交付沿用写入返回时刻）为起算基准，进入 `settleCapture` 时扣减派发后至采样起点已耗时，仅在剩余时长为正时补等，已耗满或超出则立即采集第 1 帧（未设锚点时全额等待 `InitialDelay`）；`MaxBudget` 与 `SparseMaxWait` 均从 `settleCapture` 入口起算。预算耗尽发布末帧（下述虚屏旧包强冲突除外），结果记录 `observation.quality`：

| 策略 | 覆盖路径 | `InitialDelay` | `MinSamples` | `MaxSamples` | `MinDwell` | `MaxBudget` | `SparseMaxWait` | `SparsePollInterval` | `SparseMaxSamples` | 默认 `samples` 上限（无图 / 有图） |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `Act` | `tap`/`long_press`/`double_tap`/`pinch`/`text(带 submit)`/导航与命令键（`BACK`/`HOME`/`ENTER`/`APP_SWITCH`/`ESCAPE`/`DPAD_CENTER`/`MENU`/`SEARCH`）/含 `CTRL`、`ALT` 或 `META` 的组合键与 `SHIFT` + 非编辑导航组合 | 200ms | 2 | 4 | 260ms | 3500ms | 1800ms | 350ms | 6 | `≤10` / `≤11` |
| `ActGesture` | `scroll`/`swipe` | 500ms | 2 | 4 | 175ms | 3800ms | 2100ms | 350ms | 5 | `≤9` / `≤10` |
| `ActTextWrite` | `text(省略 submit)` 与 `text` 部分结果/`write_rejected` 重采 | 80ms | 2 | 3 | 200ms | 2600ms | 1200ms | 300ms | 4 | `≤7` / `≤8` |
| `ActKeyEdit` | 编辑/光标/方向/剪贴板/字母数字单键（`DEL`/`FORWARD_DEL`/`TAB`/`DPAD_UP`/`DPAD_DOWN`/`DPAD_LEFT`/`DPAD_RIGHT`/`MOVE_HOME`/`MOVE_END`/`PAGE_UP`/`PAGE_DOWN`/`SPACE`/`COPY`/`CUT`/`PASTE`/`A`–`Z`/`0`–`9`）及仅 `SHIFT` 的上述键与 `ENTER` | 80ms | 2 | 3 | 200ms | 2600ms | 1200ms | 300ms | 4 | `≤7` / `≤8` |
| `AppAction` | `app.claim`/`app.handoff`/`app.close`/`app.kill` | 0ms | 2 | 5 | 400ms | 2000ms | 0 | 0 | 0 | `≤5` |
| `Start` | 主屏 `start` | 0ms | 2 | 4 | 300ms | 1500ms | 0 | 0 | 0 | `≤4` |
| `StartVirtual` | 虚拟屏 `start`（未启用时回退 `Start`） | 0ms | 2 | 4 | 100ms | 1500ms | 0 | 0 | 0 | `≤4` |
| `OpenApp` | `open_app`/`app.open` | 150ms | 2 | 5 | 300ms | 4500ms | 2800ms | 400ms | 7 | `≤12`（无图） |

启用策略要求 `MaxBudget <= maxSettleBudget (5s)` 且 `InitialDelay + (MinSamples-1)*MinDwell < MaxBudget`（严格小于），默认各档在名义等待下限外至少保留 `1000ms` 抓帧余量，慢帧不会跳过第 2 帧；`ActGesture` 另要求 `MaxBudget - (InitialDelay + 2*MinDwell) >= 1000ms` 以容纳第 3 帧。启用近空续采时（`SparseMaxWait > 0`），另要求 `SparseMaxSamples >= 1`、`SparseMaxWait > InitialDelay`、`SparseMaxWait + (MinSamples-1)*MinDwell < MaxBudget`，且 `ActGesture` 要求 `MaxBudget - (SparseMaxWait + 2*MinDwell) >= 1000ms`（`SparseMaxWait == 0` 时要求 `SparsePollInterval == 0` 且 `SparseMaxSamples == 0`）。`observe` 与重验交付不做采样（`unknown/0/not_sampled`）。

   **虚屏任务切换**。仅 `app.open` 和 `app.close` 后观察（含执行不确定时）在同屏同代、输入 O 与样本前台均存在、包和任务号均已知且两者各自改变时检查每帧完整预览。根无子项为空根。除根和上下文外至少一个公开节点且全部有可见原始来源、包均为旧包时，判为旧包强冲突。窗口清单已知时还要求目标屏仅一个应用窗口（type 1），其根包为空或旧包。清单缺失可仅凭节点判断，清单畸形、溢出均不作强判。空根或强冲突均不能参加判稳对，含近空耗尽出口，恢复后需连续两帧正常且摘要一致。沿用各档总预算和帧数。末帧强冲突时后观察失败，不发布 O。末帧空根按有效样本量报告质量。前台为 none 时无此限制。

   **近空树条件续采**：仅对 `app.open` 已确认执行路径与全部四档 `act`（含 `text` 部分结果回退与 `focus_unconfirmed` 交付路径）启用，通过 `phase` 封闭白名单排除 `start`/`StartVirtual`、`app.claim`/`app.handoff`/`app.close`/`app.kill`、`observe`、独立 `wait_for`、`act.wait_for` 与 `app.open` 的未确认归属分支。`compact` 树近空判据（A+B）跳过 `root`、`context`、链占位符（`IsChain()`）与离屏 `GeometryUnknown` 节点本身（继续递归其子节点），累计非空白码点数 `textRunes`（`Label`、非受保护 `Value` 与 `Hint`）与交互节点数 `interactive`（`len(Actions) > 0`），以 `tree == nil || tree.Root == nil || (textRunes < 20 && interactive < 4)` 判定近空；不采信类名、资源 ID、节点面积或业务文案关键词。前景与退化守卫：已确认执行的 `app.open` 允许首帧 `foreground.state` 为 `none` 或 `unknown` 时续采，未确认归属分支禁用近空续采；`act` 在动作后 `foreground.state == "none"` 时不续采，仅在满足“富页变近空（`!prevSparse`）”、“前台 `State`/`Package`/`TaskID` 切换”或“交互归零退化（`prevInteractive > 0 && curInteractive == 0`）”之一时进入近空期。

   单次收敛至多进入一次近空期（支持迟发进入）；近空期内不因相邻两帧全等或手势三帧位移提前结束，按 `SparsePollInterval` 续采。总有效帧硬上限 `maxTotal = MaxSamples + SparseMaxSamples`（带图刷新帧可在此基础上多 1 帧）。破空时封闭重入（`sparseExhausted=true`），重置常规帧计数 `normalSamples=1` 及手势三帧窗口，转入常规收敛并独立按 `normalSamples >= MinSamples` 判稳。到达 `SparseMaxWait`、`SparseMaxSamples`、`maxTotal` 或 `MaxBudget` 时封闭重入：若末两帧均无虚屏切换风险、全等且跨度 `>= MinDwell`（且 `samples >= MinSamples`），立即置 `stable` 收口而不空耗破空预留余量；否则置 `normalSamples=1` 转入常规收敛。带图路径读图后强制关闭近空续采（`inSparse=false`、`sparseExhausted=true`），先采集至多一次刷新帧；若未收口而继续进入 `settleUntilStable`，后续采样另受 `(now - imageAt) + gap + lastTook <= ImageMaxSpan (3s)` 护栏封顶（最终附图的树-图跨度仍由 `staleImage` 按 `ImageMaxSpan` 校验）；手势放宽开关 `allowRelax` 按 `normalSamples+1 <= MaxSamples` 与 `maxTotal` 共同判定。`observation.settle` 事件仅在当次收敛进入过近空期时附白名单键 `sparse_samples`（整数）与 `sparse_resolved`（布尔），不进入公开响应、`quality` 或账本。

   `scroll`/`swipe` 保留两帧全等快速路径，并增加连续三帧位移证据：三帧须为同一次采样、显示/前台语境一致、唯一对应同一滚动容器或同一已证明起点视口；视口内可见子树只沿请求轴做同向刚性平移，交互对象与行唯一且顺序一致，尺寸、正交轴位置和结构不变。至少三个唯一锚点的位移区间须证明近期减速（`vBC 上界 < vAB 下界`），且预测漂移 `D = vBC 上界 × 250ms + 1px` 严格小于 C 帧的连续命中、可见性和轨迹安全余量 `M`（其中 `scroll` 在 A/B 帧验证原容器于静态梯队上限内存在可行起点并随帧重建委托准入遮罩，在 C 帧优先校验仍合法的原派发起点、否则按同上限重选代表起点，再按静态梯队上限计算移动子滚动容器进入该起点的首个正碰撞距离：各梯队均查同轴子级，L1/L2 另查未知轴，仅 L1 再查正交轴）。读取耗时、时间不确定度、预算或刷新帧使证据不足时回退严格比较；`text` 与其他动作保持原判据。
2. **安全门禁与容量预算**：`CaptureMaxAge=15s`（超时报 `stale_screen`）；虚拟屏出现控制 App 报 `control_ui_on_virtual_display`；公开 full 上限 `128 KiB`，内部快照上限 `4 MiB`，留存总预算上限 `32 MiB`（超限报 `503 tree_too_large`）。
3. **标签净化与 compact 投影**：
   - 构造期剔除固定零宽/占位码点并折叠残留空行、去除首尾空白（内部非占位换行与 `input.value` 原样保留）；`act`/`inspect`/`wait_for` 按对应口径读取原始或公开值。
   - 在投影与保号之间按原始直接子序识别[装饰摘要](interface.md#装饰摘要)。成员须为公开的非上下文 `text` 原始叶，未截断且证据有效，有净化后的单段文字，无非空描述、值、提示或非占位资源。五态已知且默认，点击、长按、滚动和勾选能力均已知为假，不可编辑，无有效点击或输入来源。点击或状态证据畸形、脱离、过滤子项、已知无障碍点击、可聚焦或委托、上下文动作、缺槽、保留位提示均断段。
   - 摘要来源单独记录原始成员索引，不映射到首项。动作视图按原序展开成员的裁屏矩形和原始索引，坐标命中、子树规划、滚动轴和遮挡面积不计包围盒空隙。摘要不作为滚动内容单元，也不排除父级单元。
   - 下行截断：有动作、非 `input`、非 `context` 节点超 `250` Unicode 码点段截取前 250 码点置 `truncated=true`（被动正文、`input.value` 与被动文本提升的 `button` 均保留全文）。
   - compact 按角色交付几何。`root` 和 `scroll` 保留已知四元矩形，其他角色的已知矩形在差分前省略。未知仍为 `null`。保号、动作规划、节点截图和 `inspect` 仍可使用完整树矩形。
   - 精简顺序见[节点契约](interface.md#node)。先裁去露边细条，去掉 `input` 的重复标签，按规则截断并决定几何。递归投影子节点后，裁去可省的装饰图片、祖先复合标签覆盖的被动文字和变空的匿名包装，再按原顺序拍平匿名包装。
   - 无字可点 `view` 的孩子全为纯被动文字叶时，按原序将文字提升到 `button`。混有一个无字点击叶的封面卡片还需同时核对精简结果与完整公开子树，每个候选至多复核 32 个原节点。核对唯一动作后代、原父路径、封面下角分区和标题归属后，仅将文字并入父按钮，保留角按钮。父子各自的动作、点击等级和 ref 不变。保留角按钮的卡片是非叶，截图使用原框。
   - 结构确定后，对已有 `resource` 提取短名，在整棵 compact 树上做一次后序遍历。任一最终标签段或提示含 Unicode 字母且没有十进制数字时，省去本节点非空短名。除装饰摘要外，无动作节点可以向父级传递文字证据，任一动作都截断该分支。省略不触发重新裁剪，不影响保号和输入授权。最后一个 `/` 后短名（无 `/` 取全名）按 ASCII 忽略大小写包含 `obfuscated` 的占位 ID（如 `0_resource_name_obfuscated`），在完整树、compact、详情、公开与原始保号匹配键、历史补号、装饰折叠、重复列表行点击推断、手势收敛内容判定及动作复验/重锚/文本聚焦与写后绑定/严格截图/拒绝候选排序的资源锚点中均视同无有效资源名；原始采集字段与底层物理输入参数保留原值。其他公开的完整资源名可在 `inspect` 详情中读取，资源名不参与目标匹配。
4. **6 阶段保号连续性**：唯一匿名结构 → 6 项局部/全局内容身份 pass → 父容器投票（3A 同锚定父、3B 自底向上跨重包裹）→ 新锚点下局部恢复（支持深度上限 `8` 的透明单枝匿名壳穿透）→ 零位移 ordinal 恢复 → 单次静止几何收尾（仅限非 `editable` 无子叶与纯装饰图子树构成的交互图标容器，按「真叶 / 图标容器」分桶、四边差 ≤4px、同桶 ≥2 项严格增序配对；匹配预算 `Wmax=128×(Np+Nc+1)+65_536`）。上述匹配只参照同会话、同显示代次的上一棵发布树。历史补号结束后才为剩余节点按前序分配新号，提交门禁通过后才推进高水位与 `prev`。
   - **摘要保号**。普通六阶段和历史补号跳过摘要，上一帧的摘要编号仍禁止补给普通节点。普通匹配结束后，在剩余主预算内仅对延续的父 ref 下两侧唯一的同类型、同包、同类、同净化原文（数字用固定标识）的段保号。数量、起点与位置不参与。歧义、跨阈值或预算不足时按前序分配新号。
   - **历史来源**。以上一棵发布树的修订 r 为准，借用仍留存的 r−1、r−2（包括 delta）及更早的合格 full。只取同会话、同显示 ID 和代次、同屏幕几何且采集龄小于 180 秒的快照。投影时冻结引用，不增加留存保护。强制 full 同样可补号。
   - **一次补号**。只在主匹配已确定的直接父 ref 下查找带标签的非上下文、非输入、非受保护叶。要求前台包已知且相同、节点属于前台包、任务 ID 相同、父角色相同，叶的角色、包、类、资源、标签和有效动作等身份字段精确一致。合成根下或两侧任务 ID 都缺失时仅允许无动作 text 叶，单侧缺失时跳过该来源。交互叶还须有非占位资源 ID，父节点有标签且两侧父身份键相同。
   - **冲突与预算**。同父同键在当前或任一合格来源中重复、同键证据不足或指向不同编号、同号竞争、编号仍在上一树时均不补。主匹配预算耗尽则跳过。补号另限 `8×(Nc+1)+65_536` 次访问（当前公开树、历史树与提议反查），超限整批放弃。补回的节点不再用作本批父锚点。
5. **树与画面**。引擎在锁外展开历史链、忽略 Ref 比较紧凑树和完整树，按[观察契约](interface.md#observation-与-quality)决定是否比较画面。同前景和屏幕下，若紧凑树内容仍相同、完整树不同，`act` 标记 `detail_only`。普通节点的位置或已省略的资源名改变时可能满足该条件。角按钮移出角区则会影响文字提升，须比较实际投影结果。父按钮的标签改变或短名显隐变化都不适用极小被动文字变化的例外。提交时按最终选中的差分判定 `matched_base`，命中即丢弃画面候选。像素不参与输入授权、收敛、滚动位移或恢复，不进入 O、P、日志与账本。
   - 认领 O 后，除纯写入外，第一次显示探测成功后在实时目标或前台重验之前按工作上下文尝试采一张前帧。同帧重锚可沿用，第二次重验丢弃前帧且不重采。重验通过至派发间无采样。后帧使用常规后观察或动作等待选中的终帧，连拍分镜不参与比较。滚动效果结合最终内部观察和采样质量判断，命中条件不能证明发生位移，单个样本也不足以判定未见位移。
   - `visual_sample` 经原认证桥绑定 App 实例、显示代次、传输代次与 SFID。App 在读取前后复核真实尺寸和旋转。虚屏在 `rotation∈{0,1,2,3}` 时均优先在 GL 线程按 `DisplayRotationMatrix` 复合的纹理变换分级缩小，可信序号相同可仅回帧头。当有效渲染器在动作前明确报告当前代次尚无首帧且没有消费错误时，`auto` 返回无像素的 `NO_FRAME` 帧头。本次跳过视觉比较，省略 `visual_change`，下次动作重新判断。首帧消费出错、渲染读取失败或采用 ImageReader 时仍可降级。主屏与降级路径经 Shizuku `screenshot_thumb` 逐行分区平均。缩略图读到 EOF 后按剩余预算分段等待进程退出，每次请求最多 5 毫秒，只有退出码为零且请求仍有效才接纳。后帧只读同轨。截图轨有附图请求时，在原图读取前后各复核一次几何，只复用通过目标、尺寸和时距检查、带 16 字节头的 RGBA/RGBX 原图。12 字节头或 PNG 仍可用于附图，不能用于画面比较，符合比较条件时给出 `unknown`，不补抓。
   - 每帧最多 2 秒，GL 最多 150 毫秒。各阶段共用开机时钟截止点，工作和后帧树龄各留 250 毫秒余量，后帧读图起点与树的时距最多 3 秒。采样专用的额外 SFID 复核只允许两条固定的只读显示查询，在内部桥接 `command` 携带 `visual_until` 时与缩略采样共用单个在途、无队列的辅助执行器。串行通道不等超期 Binder 或 GPU 物理结束。原有显示探测和普通附图仍按各自期限执行。采样失败只使证据不可用，撤权、原始显示错误和提交门禁仍独立生效。

</details>

### 截图抓取与分镜编码

`snap`、`watch`、`observe(image=true)`、`wait_for(image=true)` 与 `act(image=true)` 共用一条采集链路：Android 侧以无压缩 `screencap -d <sfid>` 读取当前显示帧（`RGBA_8888`/`RGBX_8888`，`16` 字节 colorspace 头或旧 `12` 字节头），经 Shizuku 管道直传 Go；Java 读缓冲按实际字节长度交付，避免大帧二次拷贝，并把截图进程期限到期与管道读取超时区分为明确超时事实。Go 侧按 `24 MiB` 与 `16,000,000` 像素上限校验，严格匹配头部宽高、格式与字节长度，`RGBX_8888` 的 X 字节按不透明处理；PNG 字节继续兼容解码。`act(watch)` 的动作后连拍复用同一 Raw 读帧路径与分镜编码器，但只读图、不取树，采样结束才进入后观察。

缩放使用直接 `[]byte` RGBA 切片重采样（不再逐像素走 `image.Image` 接口），单次等比缩小后编码 JPEG，不放大、不旋转。单帧输出预算保持长边 `1024px`、质量 `80`、`512 KiB`；`watch` 与 `act(watch)` 分镜使用独立的 `WatchMaxLongSide=2048`、`WatchQuality=75`、`WatchMaxBytes=2 MiB`，网格、间距与角标规则见 [接口契约 §5.2](interface.md#52-post-apiwatch)。连拍编码在单个有界在途槽内执行，槽忙或子期限到期按连拍失败处理，迟到结果直接丢弃。

### 图片附加材料

`observe(image=true)` 与普通 `act(image=true)` 先确认显示身份，按运行时 SFID 读取 Raw 显示帧，再重验显示身份并取树。普通动作先收敛，读图后刷新一帧树。读图后由单个后台 goroutine 执行等比缩小与 JPEG 编码，与显示身份复核、收敛刷新和树读取并行，STOP 或取消不等待编码完成。

两种等待都在退出后按需读图。已有命中帧或可复用末帧时只重做本地投影，取图后不重读树。没有可复用帧时才执行终采。图树可能来自不同时间，两者须通过显示身份、几何和时距检查。核心树失败不发布 `O`，可交付的图片仅作 `read_only=true` 只读图。树有效而图失败仍发布 `status=partial`、`missing=["image"]` 的合法观察。`actionable_until` 取图树更早起点计算，不提供历史图片留存与补取。

### full/delta 与基线池

- **池容量与跨度**：保留同会话 origin、同目标显示 ID/代次、采集龄 `< 180s` 的 1 条当前基线（可用跨度 `1–12`）与至多 4 条备用 full（可用跨度 `1–10`）；备用 full 被选回发布 delta 后，从下一次发布起晋升为当前基线。
- **选择口径**：锁外将同一棵已定号的 compact 树分别与各份合格 full 比较，按实际 `tree v8` UTF-8 字节（块头至 `end tree` 换行）计量；仅 `10×deltaBytes < 8×candidateFullBytes` 合格，取最短 delta（平手优先当前基线，再取较新 revision）。`start`、强制 full 的 `app` 后观察、`observe(P)`、`wait_for(P)`、`full=true` 与 `act` 重验失败交付不参与全池选择。
- **基线确认。** 只有被接纳的 `observe(O)`、`wait_for(O)` 或 `act` 认领 full O 才能使该 full 入池。每份差分的 `base` 都是指定 full 的完整 O。服务端从该 full 独立校验还原结果。调用方也应从该 full 独立还原，基线不受其他差分影响。
- **生成。** `internal/observation` 按 ref 索引完成投影的两棵树。同一 ref 的自身属性改变时，把整行写入 `updates`。直接孩子序列改变时，把有序列表写入 `children`。新节点在接入位置递归定义，遇到基线节点则写 `refs`。根 ref 或同 ref 角色改变时放弃该基线。
- **列表计量。** 先以完整列举为候选。在目标列表中找到每个不能再延长的连续片段，要求片段中的每个节点原本就是该父的直接孩子，且原下标严格递增。每个片段都是 `rest` 的候选位置。把不再属于该父的原孩子按原序放入 `except`，计入 `rest - …` 行及两侧引用行的拆分成本。按规范正文 UTF-8 字节择短，同长优先完整列举，其次选择更靠前的片段。JSON 与正文共享该选择。
- **还原与提交。** `ReadApply` 从原根沿最终边构造独立副本，按[差分契约](interface.md#tree-与-delta)检查存续、单父、无环、可达和迁移。`ReadDiff` 要求还原结果与当前候选的逻辑树、规范 full JSON 逐字节编码都一致。校验或计量失败只淘汰相应基线，全部不合格则用合法 full。构造与计量均在状态锁外进行，发布前重验工作归属、会话、显示代次、撤权与期限。

---

## 5. 工作位置与并发

- **安装预留**。控制 App 的版本检查和 APK 下载由原生组件执行，与工作位、心跳、停止及消息投递分离。用户选择安装后，`internal/engine` 在同一状态锁内确认空闲并[预留安装时段](control-protocol.md#安装预留)。两处 `start` 准入检查、普通工作屏障和只读交付复检都检查该预留。缓存命中的只读请求在锁外申请交付额度时也会阻止新预留。预留期间不接纳新会话或普通工作，控制同步、状态查询与独立 STOP 仍可用。
- **单工作位与只读 FIFO**：普通工作同一时刻只有一个。需要工作位的 `app.find`、`app.list`、`snap`、`watch` 按引擎入队顺序共享六个等待位置，各自最多等待 45 秒。写操作占位时也可等待。`act` 的连拍或等待、编码与后观察共用原工作位。其余普通工作不能插队，冲突返回 `409 device_busy`。`end`、STOP、`status` 与控制同步不占普通工作位。
- **交接**：等待项不占交付槽、不续租。队首在工作位空闲后于锁外尝试预留交付额度，等待额度释放也受原截止、取消和撤权约束。重获锁后重验原请求、STOP 代次、控制实例、引用和适用的会话与显示身份，成功才取位。释放或退休脱离时唤醒队首。可信应用清单缓存命中绕过工作位，提交仍受撤权检查。
- **5 秒逻辑交接上限**：会话撤权后旧 work、UI 与 shell 进入退休记录，旧逻辑交接最多等待 5 秒（提前取得终结证据则提前释放，到期强制冻结并脱离当前工作位）。交接仅封闭逻辑派发与提交权，不保证物理调用已撤回。
- **单次输入窗口**：每次 UI 派发只有一个窗口（`may_dispatch` → `terminated`/`not_dispatched`/`unknown`），调用返回即关闭，不阻塞后续 `observe`/`act`。
- **受管 `shell` 的跨调用屏障**：受管 shell 工作位期限为 `timeout_s + 90s`（`timeout_s` 1–900s，默认 60s），屏障上限 `run.DeadlineAt + cfg.ShellConfirmTimeout + 3s`（派发时 `dispatch_at + 53s + timeout_s`，启动后收敛 `start_at + timeout_s`）；超时/到界未证实结束时以 `termination=unknown` 封闭并让位（活动会话常规租期同次补至 `max(expires_at, settle_at + 20min)`；首次结案在状态锁内取时，已达工作截止按 `work_deadline` 结算，否则用结案取锁时刻，迟到回执与时钟谁先取得锁都按同一工作截止结算；身份移入单槽孤儿位供收尾再试一次终止）。
- **工具工作上下文上限**：`start` 40s、`observe` 35s、`snap` 25s、`watch` 计划跨度 + `15s`（最长 37s）、`wait_for` `timeout_s + 40s`（41–80s，含 35s 固定验证采集预留）、普通 `act`（含连拍）与 `app` 变更 50s、`act.wait_for` 按[动作与只读后观察分阶段计时](#动作后等待的阶段与期限)、`app` 查询 30s、`shell` `timeout_s + 90s`。其他工作 `work.Deadline` 到期仅冻结该 `P`，不撤销会话。

---

## 6. STOP、end 与收尾

### 停止边界

`/v1/control/sync` 的 `stop_pending` 与独立 `POST /v1/control/stop` 均汇入 `bindStopLocked`：严格单调 `seq` 绑定停止边界并写入账本 `stop`，立即撤销未结束会话、退休 `ready O`、取消工作上下文并在锁外启动独立收尾链，不等待设备或刷盘。即使没有活动会话，新 STOP 也会使旧读取代次失效、摘除旧等待项并取消正在读取的独立 find。迟到结果不得发布或更新清单。在停止边界之后 App 成功同步一次且不再携带 `stop_pending` 前，`start` 保持拒绝（`control_revoked`）。

### end

`end(reference, allow_borrowed=false)` 解析 `O`/`P` 原会话并通过借入保护后撤权、建立唯一 `pending` 收尾记录并立即返回（重复 `end` 观测同一条链）。活跃虚拟会话仍有未交还 `borrowed` 且未显式放行时，纯内存检查返回 `409 end_refused_borrowed`（`outcome=not_executed`、会话保持 `active`、`cleanup` 省略、`details.task_ids` 与 `retry_parameter="allow_borrowed"`），不撤权、不退役 `O`、不启动收尾、不写盘；`allow_borrowed=true`、已结束会话与主屏会话正常放行，放行收尾允许异步清理移除仍在私屏、通过清理校验的借入任务。STOP、租约到期、App 实例变化、断连、丢屏与服务退出直接撤权收尾；MCP 取消包装固定传 `allow_borrowed=true`。对未接纳 `P` 返回 `request_closed=true` 与 `not_applicable`；对已无法定位 `P` 返回 `409 operation_unknown` + `outcome=uncertain` + `request_closed=true`（仅封闭该 `P` 未来接纳，不结束当前其他会话）。

### 收尾链

`cleanup` 固定五元组：`state`（`pending`/`complete`/`unconfirmed`）、`execution`、`tasks`、`recents`、`display`（`pending`/`confirmed`/`unconfirmed`/`not_applicable`）。

<details>
<summary>展开查看：12 秒三轮补偿预算、显示/任务分开结算与服务退出保护</summary>

1. **12 秒三轮预算**：自撤权起总预算 12 秒、最多三轮（轮间等待 `200ms`、`800ms`，每次设备 I/O 上限 2 秒），不因心跳、`status` 或重启刷新。
2. **分层结算边界**：
   - `execution`：UI 返回即关闭窗口；受管 shell 需证明结束或未启动才解除 `unconfirmed`，且清理沿用派发时 UID 目录域（跨 UID 切模式不跨域强杀）。迟到回执可更新原事实但不发布 `O` 或重开派发。
   - `primary` 模式：`tasks`/`recents`/`display` 恒为 `not_applicable`。
   - `display` 与 `tasks`/`recents` 分开结算：虚拟屏显示在同一传输代次取得两次明确缺席且具原 CREATE 终结证据（匹配回执、`display_lost` 或正显示 ID）即转 `confirmed`；缺少枚举能力仅使 `tasks`/`recents` 留 `unconfirmed`，不阻塞 `display`。
   - 任务补偿以原登记 ID ∪ 当前 live ID 为候选，排除 `task_transfers` 保护池后再重验 boot/App 实例/display/generation/目标 ID 才派发 `RemoveTask`，随后重读实时任务与 `recents`（无证据绝不按包名/PID 扩大范围）。首次与近派发重读发现候选任务已迁至主屏/他屏时，从候选集剥离并跳过该任务、继续清理其余窗口；已停止的 `CleanupUnconfirmed` 退休记录不再阻塞同一 ID 的新会话收尾。
3. **非阻塞原则**：`cleanup.pending`/`unconfirmed` 不影响新会话 `can_start`，同步仍投递未逾期 `close_display`/`cancel_create`（新普通工作优先取消未派发维护命令）。服务收到 `SIGINT`/`SIGTERM` 时立即撤权收尾，按 `500ms` 有界等待已接纳后台工作（给予 `750ms` 初始收尾优先权后与 `4s` 设备桥接停止在 `5.5s` 总优雅退出期限内并行），随后按 `LedgerTimeout`（`3s`）同步落盘一次账本；进程退出本身不被当作资源已释放。

</details>

---

## 7. 恢复屏障

进程取得目录 `flock` 后由 `StartRecovery` 读取账本：
- **账本损坏/不可读**：`blockedReason=ledger_corrupt`，可用性 `blocked`。
- **存在旧记录**：将旧 `session` 及未决 UI/shell/create/cleanup 转入有界退休记录（版本 3/4/5 中已发过预算的 `pending` 退休记录直接固化为 `unconfirmed`，不授予第二次补偿；先保存迁移快照再允许补偿）。按旧记录避让本次进程的 4 位 `O/P` 实例标签；跨 boot 物理清理保持只读；不恢复旧 `O/P`、主屏授权或普通派发权。
- **准入判定（`can_start`）**：仅取决于**当前**目录锁、账本可载入保存新归属、无启动中或活跃会话、无当前工作、无只读队列占用或安装预留、App 心跳新鲜且 `background_running`/`notifications_enabled`/`stop_ready` 为真、模式就绪、设备交互未锁屏、无未确认 STOP。旧 cleanup、legacy UI、退休容量或物理未确认事实绝不形成永久封锁（逻辑交接最多影响 5 秒）。

---

## 8. 账本

`internal/store` 单写者以 `临时文件 → fsync → rename → fsync 父目录`（Windows 跳过目录 fsync）原子持久化 `<state_dir>/recovery-ledger.json`（格式 `mobile-use-vnext-ledger`、写版本 `5`、读版本 `1–5`、总上限 `64 KiB`）：

- **分区预算**：base ≤ `20 KiB`；`retired` ≤ 8 项且 ≤ `24 KiB`；根级 `task_transfers` ≤ 16 项、单项 ≤ `1000 B`、数组 ≤ `16 KiB`（退休记录不得嵌入 `task_transfers`）。`retired` 超限先压缩一条未压缩且 `>21 KiB` 的退休项，仍超限再按 `complete → unconfirmed → pending`（同态先早）驱逐；被裁剪未完成清理记 `unconfirmed` 并计入 `dropped_unconfirmed`；出站 `prepared`/`may_dispatch`/`unknown` 迁移项禁止丢弃。保护池条目按第 3 节确定性回收，不因历史残留永久占满 16 槽。
- **纯归属内容**：只存实例、归属、创建意图、显示、任务登记（≤16）、已核验任务 ID（≤256）、shell runner 身份、UI 窗口状态（`may_dispatch`/`terminated`/`not_dispatched`/`unknown`）、收尾与停止边界；**绝不存请求体、节点树、图片、输入正文、命令输出或异常字符串**。
- **耐久与升级约束**：`start` 同步写 2 次（启显示助手前 + 激活后）；活动会话首次 UI 派发前同步预写 `may_dispatch` 锚点，活跃期后续正常 UI 动作在内存维护窗口状态并由活动会话快照维持同一锚点；`STOP`/`end` 先撤权并在同一状态转换内把会话转入退休记录，独立收尾在物理清理前保存该快照；`unknown` 回执同步持久化精确终态；退休会话的迟到回执同步持久化精确终态与复核义务；写失败置 `ledger_unavailable`。升级保留 v1–v4 原归属（不猜测 `borrowed`）；**写入 v5 后不支持回退到仅读 v4 的旧版本**（只能升级或前滚修复）。

---

## 9. 事实分层与日志

同一工具结果可同时承载多个独立事实层，互不改写或替代：

| 事实层 | 字段 | 语义边界 |
| --- | --- | --- |
| **动作执行** | `outcome` | `executed`/`not_executed`/`uncertain`/`partial`（`partial` 仅复合 `text` 写入确认且提交确定未派发） |
| **滚动效果** | `effect.state` | `observed`/`not_observed`/`unknown`（仅 `scroll` 与其 `P` 视图，判据见 [接口契约 §11](interface.md#11-数据对象)） |
| **观察结果** | `observation.status` | `complete`/`partial`/`failed`（后观察失败不改判主 `executed`） |
| **条件等待** | `wait.*` | 独立等待和动作后等待共用 `trigger`、`elapsed_ms`。目标等待发布观察后才附终帧判据及可用的计数和编号 |
| **连续采样** | `watch.*` | 帧率、请求/实际/掉帧数、网格、耗时与各帧相对时间；不表示像素差异或业务结果 |
| **动作后连拍** | `act_watch.*` | 状态（`complete`/`failed`/`not_started`）、摘要与错误、起止耗时；与 `outcome`、后观察和会话终态各自独立 |
| **观察质量** | `observation.quality` | `state`/`samples`/`stop_reason`（材料事实，不限制输入授权） |
| **树与画面变化** | `tree_change` / `visual_change` | 树内容与两次采样的独立结果，不推断动作成败 |
| **图片附件** | `observation.image` | 元数据与受控错误（图失败不改写树与主动作） |
| **会话与收尾** | `session.state` / `cleanup.*` | 会话生命周期与异步物理释放证据 |

**白名单事件日志**：`device-service` 与 `device-mcp` 共用 `internal/eventlog`，统一输出单行 JSONL（`schema_version: 1`）。每行前置 7 个保留头：`schema_version`、`time`、`level`、`component`（`"service"` / `"mcp"`）、可选 `instance_id`、单写协程严格递增分配的 `seq` 与 `event`，其后平铺白名单字段（业务字段无法覆写保留头，字符串按 UTF-8 码点边界截断至 128 字节，`fps` 的 `NaN`/`Inf` 编码为 `"?"`）。

- **四级关联主键**：以 `request_id`（经可选请求头 `X-Mobile-Use-Request` 跨进程透传；缺失或非法时静默替换为 `R` + 12 hex，绝不拒绝请求）、`operation_id`、`origin` 与 `observation_id` 串联 MCP 接入（含取消补发 `end`）、HTTP 路由与交付槽拒单、引擎队列与状态机、算法决策及底层 Android/Shizuku 调用。`acquireWorkBudget` 仅将 `TraceContext` 复制到 `context.Background()`，不继承 HTTP 请求取消。
- **有界轮转与非阻塞关停**：两个进程均支持可选 `-log-file`（省略写 `stderr`；App 托管下以 `0700` 目录/`0600` 文件自管理轮转）。`service.log` 单份 `2 MiB` 保留 `2` 份备份（`.1`/`.2`，总计 `≤ 6 MiB`）；`mcp.log` 单份 `1 MiB` 保留 `1` 份备份（`.1`，总计 `≤ 2 MiB`）。写盘失败按 `5s` 退避且不阻塞业务。异步队列容量 `1024`，`sendMu` 保护并发发送与关闭，`Close()` 排空上限 `200ms`，丢弃事件通过 `WARN eventlog.dropped`（`dropped` 累计与 `count` 增量）节流自报。
- **事件范围与静态防漂移**：覆盖 `mcp.*`（`mcp.start`、`mcp.tool`、`mcp.tool.cancelled`、`mcp.http.rejected`、`mcp.session.created`/`closed`、`mcp.upstream.error`）、`http.*`（`http.request`、`http.control.rejected`、`http.delivery.rejected`、`http.logs.export`）、会话与控制（`session.*` 含单次收口 `session.end`、`control.stop`、`control.app.changed`、`display.geometry_changed`、`device.*`、`recovery.*`）、调度骨架（`op.finished`、`op.replayed`、`queue.*`）、业务路口（`act.*`、`gesture.*`、`app.action`、`snap.finished`、`observation.image`、`watch.finished`、`wait.done` 等）与底层 `android.*`（含 `android.capture.done`、`android.probe_display`、`android.screenshot`、`android.launch_app`、`android.shizuku.call_failed`）。AST 静态守卫校验全仓 `cmd/` 与 `internal/` 生产代码全部日志键均在 `allowedKeys` 中。树、差异、坐标、输入值、回读值、命令输出、消息正文、分镜字节与异常文本一律禁止入志（未入白名单的键会被静默丢弃并计入 `RejectedKeys()`）。

---

## 10. 消息投递与发布边界

### 消息

`notify` 保存消息并进入有界队列（256 条 / 1 MiB，按 `utf8(title)+utf8(message)` 计），未确认项独立持久化在 `<state_dir>/messages.json`（写入格式版本 `2`，加载兼容版本 `1` 与 `2`；与恢复账本隔离，加载损坏保运行期投递并停写不破坏现场）。服务重启后按原 ID 重投，App 去重写入本地后确认释放服务队列；App 本地已读不回传。`title` 与 `message` 均绝不进入日志、错误、账本或发布清单。

### 手机端更新

控制 App 从固定 GitHub 仓库读取正式版本和发布清单。WebView 只显示原生投影的版本资料与摘要，不能直接请求网络、指定任意下载地址或安装路径。用户发起的下载由 Android 调度，进度、文件、安装记录与服务恢复账本分开保存。原生层校验包名、版本、证书和清单，系统安装会话负责暂存和最终确认。

安装前监督器暂停自动拉起。获引擎预留并确认原 `device-mcp` 和 `device-service` 依次退出后，App 才提交安装。系统安装未决时保持暂停。进程重建后，App 核对系统安装会话与本机版本，再按实际结果和后台运行意愿恢复。操作入口与权限见[关于与更新](phone-operations.md#关于与更新)。

### 发布

版本号与契约号唯一源自 [release/versions.json](../release/versions.json)（当前 `0.112.0` / 契约 `81` / versionCode `118`）。`./scripts/build-release.ps1` 与 `./scripts/build-host-tools.ps1` 在干净工作树生成清单，清单包含 `14` 工具的 `scripts/toolcatalog` 指纹，手机清单的 `mcp` 字段固定记录 SDK 版本、最新协议 `2026-07-28` 与有序 `supported_protocols=["2026-07-28","2025-11-25","2025-06-18"]`。构建后分别运行 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 和 `./scripts/build-host-tools.ps1 -VerifyOnly`，两项核验均检查源码脏状态、提交和产物，手机清单核验同时强制比对 `mcp` 字段。正式发布遵循“核验清单 → 同签名覆盖安装（保留私有数据）→ 核验 `/health` 与 `status` → 独立探针验收 → 宿主重连”，完整流程见 [发布与回退](release.md)。

## 维护采证隔离

[维护观察证据](maintenance-evidence.md)由 engine 持有唯一槽、代次和历史导出权限。XML 通过请求局部旁证返回，不挂到 Capture、普通 O、基线或操作记录；最终公开树与证据在同一发布门禁提交。哈希、编码及传输均在状态锁外，STOP 不等待它们。
