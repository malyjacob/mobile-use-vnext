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
        IMCP["internal/mcp<br/>14 工具 · Schema · result v4 / tree v5 · 取消包装"]
        ICLI["internal/client<br/>强类型 HTTP 客户端 · 预分配 P"]
        IMCP --> ICLI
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

    ICLI -->|HTTP + Bearer + Contract 57| HTTP
    UI <-->|/v1/control/sync & stop| HTTP
    App -.->|监督 stdin/stdout 回执| MCP
    App -.->|监督 & 桥接 Shizuku| SVC
    AND <-->|Unix Socket + 固定 u2.jar / applist.dex| Shizuku["Shizuku UserService / DisplayService<br/>UID 0 (Root) / UID 2000 (Shell)"]
```

### 依赖边界与隔离设计

- **严格单向组装**：请求链路为 `httpapi → engine →（注入的 Device 接口）android`；`engine` 不直接导入 `internal/android` 或 `internal/store`，而是通过 `cmd` 注入的小接口（`Device`、`Store`、`Projector`、`Differ`、`ImageEncoder`、`WatchEncoder`）解耦。
- **纯算法与纯数据分离**：`internal/device` 仅放原始事实类型（零 I/O、零运行状态）；`internal/observation` 与 `internal/imaging` 为纯函数包（含分镜拼图编码），不接触会话、账本与设备；`internal/treetext` 为引擎与 MCP 共用的 `tree v5` 文本编码器；`internal/android` 仅做有界设备 I/O。
- **适配层隔离**：`internal/mcp` 仅依赖 `protocol` 与 `client`，不访问 `engine`/`android`/`store`；`server/discover` 与兼容 `initialize` 发布同一份英文 Server Instructions，`tools/list` 发布工具描述及输入 Schema。同一 `/mcp` 入口按协议与 `Mcp-Session-Id` 分流为 `2026-07-28` 无会话通道与 `2025-11-25`/`2025-06-18` 内存有会话通道，旧会话默认空闲 `2 小时` 回收且不写入账本，不承载设备会话、租约、`O/P` 或输入授权权威。
- **存储与日志分离**：`internal/store` 分别维护 `recovery-ledger.json`（只含归属与资源证据）与 `messages.json`（只含待投递消息正文）；`internal/eventlog` 有界 1024 条且仅收白名单字段，队列满丢弃计数，绝不阻塞 STOP。
- **进程锁与单实例**：`device-service` 启动时在固定运行目录取得 `flock` 进程锁后才加载账本与接触设备；抢锁失败以退出码 `3` 退出。

<details>
<summary>展开查看：Shizuku 传输代次、UID 分域与两阶段虚拟屏创建细节</summary>

1. **传输代次与严格 UID 锁定**：设备服务在 App 私有目录监听 Unix 套接字，校验对端 UID 与内部控制令牌，关联唯一传输代次，每次原语使用一次性数据连接。`UserService` 与 `DisplayService` 执行 UID 仅接受 `0`（Root）或 `2000`（Shell，`-1` 为未知哨兵）；每代首次通过校验的 UID 锁定，代次内漂移立即失效。准备阶段校验固定制品摘要与 u2 回环 RPC 就绪并重验授权后，记录 `android.transport.prepared`（`mode=root|shell`）才发布代次。
2. **按实际执行 UID 分域**：固定命令白名单按 UID 校验制品与 runner 路径，受管文件与目录须属主为进程自身 UID 且 `(mode & 0022) == 0`。路径明细见 [手机侧运维 §2](phone-operations.md#2-文件权限与容量)。
3. **两阶段虚拟屏创建**：Go 服务先经认证桥接发送 `prepare_display`（含 App 实例 UUID 与创建命令 UUID），App 为该次尝试独立绑定专用显示 `UserService`（独立 `tag`、`processNameSuffix`、`daemon(false)`、`version=1`），校验 UID 与当前代次一致后再投递 `create_display`。`ownerPackage` 在 UID 2000 为 `com.android.shell`，UID 0 为 `com.mobileuse.vnext`；显示名 `MobileUseAgent-<创建命令 UUID>`，flags 含 `PUBLIC`、`OWN_CONTENT_ONLY`、`DESTROY_CONTENT_ON_REMOVAL`、`TRUSTED`，优先设置 IME 隐藏。一次准备只被一次 CREATE 消费。
4. **失联与模式切换**：旧通道断开立即封闭派发并撤销活动/启动中的会话，原回执按各自证据结算；u2 包装进程监视启动时的 Shizuku 服务器身份，变更时主动退出释放原 UiAutomation。STOP 继续独立经 App worker 与 `/v1/control/stop` 送达。
5. **受控命令唤醒与高频只读采集**：`ShizukuUserService` 通过阻塞 `process.waitFor()` 与 `CountDownLatch` 配合有界线程池执行受管命令与管道流传输；对精确匹配的 5 条高频只读命令（`dumpsys display`、`dumpsys SurfaceFlinger --display-id`、`dumpsys activity activities`、`dumpsys activity recents`、`dumpsys window displays`），先经独立线程池与限流内部管道直读 `IBinder.dump`（保持 8 MiB 输出上限与原超时预算），仅在服务不可解析、池满拒绝或 0 字节写出前失败且仍有剩余预算时回退子进程路径。对白名单内的结构化 `input` 命令（`input -d <id> tap|swipe|keyevent|keycombination ...`），复用同一 `parseInput` 校验后经独立的 `mu04-binder-input` 有界线程池直调 `"input"` 系统服务的 `IBinder.shellCommand`：同步 `invoke` 返回与异步 `ResultReceiver` 退出码同时到达才按 POSIX 低 8 位结算；仅在服务或反射方法不可用、`/dev/null` 打开失败、线程池拒绝等确定未跨过远程调用边界的失败且仍有剩余预算时回退子进程，跨过边界后的失败、超时与中断绝不回退。`wm size`/`wm density`、`am stack list`、`cmd package resolve-activity` 与写操作 `am start -W`/`am task focus`/`am stack remove`/`am display move-stack` 复用同一已校验 argv，经 `"window"`/`"activity"`/`"package"` 服务的 `IBinder.shellCommand` 执行；只读命令在零字节写出前可回退，写操作一经跨过远程边界即按 `RESULT_UNKNOWN` 结算。`cat /proc/sys/kernel/random/boot_id` 与 4 条固定 `getprop` 在进程内直读，读取失败或空值才回退。取执行身份时的回执能力自检在同代次已验证时复用 `capability`（显式 `VerifyReceiptCapability` 仍每次重验），同代次迟到或失效的回执不提交成功。`internal/android` 的 `Capture` 并行发起按目标屏的 `GET /hierarchy?display=<id>&compressed=1&max_depth=50` 原始 UTF-8 XML 读取（无代理 HTTP/1.1 Keep-Alive 连接池）与 Shizuku 前台查询；仅当端点返回 `404`（旧包装进程）且总预算仍有余量时，用同一截止与同一端点快照回退 `dumpWindowHierarchy`，其余状态、重定向、取消与传输失败都不回退。层级读取或虚拟屏控制 UI 隔离检查失败时立即取消前台查询并返回错误，前台不可读时降级为 `unknown`。

   `ShizukuU2Main` 提供 `/ping`、`/hierarchy` 与 `/jsonrpc/0`，其中 `/hierarchy` 与 `/jsonrpc/0` 复用同一 `UiAutomation` 连接：`/hierarchy` 只序列化目标显示（SDK 30+ 先取活跃根并按其窗口归属筛选，再取该屏窗口列表；窗口列表不可用时不伪造空屏），帧内缓存 `windowId` 的显示与边界元数据以避免逐节点 `getWindow()`，帧末同时回收全部窗口对象。连接循环使用有界守护线程池与 HTTP/1.1 Keep-Alive：首请求共用 15 秒绝对读截止，已认证复用连接等待下一首字节最多 30 秒，`GET` 携带请求体即拒回 `400` 并关闭，非 200 响应一律关闭。
   层级 XML 为每个节点输出源自 `AccessibilityNodeInfo.isEditable()` 的 `editable` 属性。
   Go 解析层优先采信该属性，显式 `false` 或非法值均判为不可编辑，仅在属性缺席时按 `EditText` 类名后缀回退。
   同进程通过白名单代理提供 `dumpWindowHierarchy` 与文字操作，不实例化 `AutomatorServiceImpl`，不注册全局剪贴板监听。Shizuku 包装层复用同一连接，短期、有界地保留非密码可编辑节点副本，用 `AccessibilityNodeInfo.equals()` 比较来源。私有来源号仅在对应连接与显示代次内有效。带来源的目标在原窗口刷新并核验，直接在核验过的节点上执行一次 `ACTION_SET_TEXT`。仅从未取得来源的路径使用按 SHA-256 固定的 `u2.jar` 中 `DisplayBoundTextService` 的 `getTextOnDisplay`/`setTextOnDisplay`，两条路径互斥。
   Java 按窗口、来源、设备单调时间和监听序号关联写入后的文字、选区及内容变化，向引擎提供匹配、冲突与缺失事实。来源号、节点副本和事件载荷不进入普通公共 O、树、差异或日志。显式开启的[维护证据导出](maintenance-evidence.md)可在私有 XML 与 Capture 文件中保留来源号，节点副本和事件载荷不写文件。公开 ref 保号规则独立，观察不回填请求文字。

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
- 每次成功提交发布一个新 `O`（同时将上一 `ready O` 置为 `retired`，同一会话最多一个 `ready O`）；`act` 在静态检查通过并取得工作位后单向将 `O` 从 `ready` 转为 `claimed`（认领后即使未派发也不归还）；`snap`/`watch` 的只读图片提交不发布 `O`。
- 过期由每秒时钟与请求惰性检查共同触发，有效期 `min(本次采集最早读取起点 + 15min, 发布时续租后的 session.expires_at)`；保留上限 `MaxObservations=32`（当前 `O`、认领中 `O` 与基线池内基线受保护）。

### P（操作）

- 公开状态：`running → finished`；不存在返回 `409 operation_unknown`。客户端可通过 `X-Mobile-Use-Operation` 预分配（`P` + 字母/数字/`-`/`_`，总长 ≤64）；服务端缺省生成 `P<4位>_<seq>`（`O` 共用同一 4 位实例标签）。
- 同一 `P` 重复到达仅返回原操作公开视图，绝不二次派发；`status(P)`、重复 `P` 与冻结结果不带 `observation`（原操作交付过观察时 `recovery` 退化为 `observe`/`P`）。
- 5 种 `app` 变更的终态 `AppView` 在同一锁内定格（内存留存，服务重启不恢复；`find`/`list`/运行态/`work_deadline` 仅回 `app.kind`）。
- 记录上限 `MaxOperations=256`，已封闭 `P` 集合上限 `512`（有正面未接纳证据返 `not_executed` + `request_closed=true`；记录已淘汰只剩封闭标记时 `end(P)` 返回 `409 operation_unknown` + `outcome=uncertain` + `request_closed=true`，不误关其他会话）。
- 无参 `diagnose` 过滤本 Agent 未结束会话及其起点起的无归属操作，按 `(phase, code)` 去重问题并按完整窗口聚合 `error_counts`。

### app（统一应用生命周期）

`app` 以单一入口统筹 `find`/`list`（查询，不消费 `O`、`find` 用 detached `P`、`list` 绑定 `reference` 原会话）与 `open`/`claim`/`handoff`/`close`/`kill`（消费当前 `ready O`，成功后发布原会话屏 full 无图后观察；主屏仅限 `find`/`list`/`open`）。

<details>
<summary>展开查看：task 归属三态、迁移保护池、close 关闭资格与 kill 校验细节</summary>

1. **归属分类（实时双屏软所有权）**：虚拟会话以全设备实时任务快照为准——私屏 `D` 上非控制 App 的 live 任务除台账中仍匹配显示代次的显式 `borrowed` 外一律为 `owned`；主屏 `0` 或其他屏上的任务一律 `shared`（原则上以主屏为准）。`borrowed` 只来自显式 `claim` 或被 `singleTask` 吸回的原主屏任务；`handoff` 后交还 `shared`。每次 `list`/`open`/`close`/`handoff`/`kill`/`claim` 前先对账：已证伪在外的台账项剪出并撤销对应包关闭资格，借入窗口不可见且无在途迁移保护时解除保护；仅清除已证伪缓存，绝不认领陌生任务。
2. **根级 `task_transfers` 迁移保护池**：`claim`/`handoff` 派发前写入 `in`/`out` 与 `prepared`/`may_dispatch`/`terminated`/`not_dispatched`/`unknown`/`released`；所有删除路径必查保护池，出站未确认或已交出任务禁止被旧清理路径按 ID 删除。旧清理须跳过已交还任务；后续显式 `claim` 仅按在途迁移与活跃待清理引用重新判定。同一 task 有在途迁移责任或仍被活跃 `CleanupPending` 引用时再 `claim` 报 `task_lifecycle_busy`；已停止的 `CleanupUnconfirmed` 退休记录不再阻塞。保护池确定性回收：`released`/`not_dispatched`/`terminated` 在无活跃待清理引用时立即删除，跨 boot 记录立即删除，`unknown` 在原会话非活跃、`CreatedAt` 非零、已满 5 分钟且无活跃待清理引用时删除；每次容量检查前与每秒 housekeeping、收尾完成、退休裁剪和恢复时执行。进程重启把 `prepared` 归一为 `not_dispatched`、`may_dispatch` 归一为 `unknown`。
3. **`open`/`claim`/`handoff`/`close`**：`open` 启动前采集全设备任务快照作基线并先对账；复用只取目标屏同包窗口并按实时软所有权保留 `owned`/`borrowed`。无复用且主屏同 Android user 0 存在同包任务时，消费 `O` 前读取主屏前台：命中该包前台返回 `409 open_refused_primary_foreground`，前台不可确认返回 `409 foreground_unknown`，两者都不消费 `O`；主屏仅后台存在时允许尝试，启动后按三路归类：唯一新建落虚屏记 `owned`，唯一原主屏任务迁入虚屏记 `borrowed`（`reused=true`），留主屏或落他屏返回 `409 application_moved`。虚屏启动追加 `FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS`（`0x18800000`），主屏保持 `0x18000000`，仅作源头减噪；部分 ROM 仍可能在 `recents` 中保留该虚屏任务，引擎以实时双屏软所有权与收尾候选对账兜底，不依赖该 flag 生效。`claim` 要求主屏 live task 精确且 root 仅单个 leaf；`handoff` 交还虚屏 D 上唯一匹配的非控制 live 任务，仍需 root 仅含单个 leaf 且无在途迁移阻挡（默认不恢复前台）；`close` 冻结至多 16 个虚屏 live 目标并独立核验 `recents`（`complete=true` 需全关闭且全确认 `recents`）。
4. **关闭资格与 `kill` 整包强停**：`close` 确认移除软 `owned` 窗口时在同一提交内建立 5 分钟关闭资格（绑定会话/显示代次、boot、Android 用户、包与安装身份；最多 64 条；`borrowed`/未确认/安装身份未知/在途迁移不建资格），未预登记的 live 窗口同样适用。`kill` 执行一次 `am force-stop --user <id> <pkg>`：`task_id` 入口需精确匹配本屏 live 软 `owned`，`app` 入口在无 live 任务时可凭有效关闭资格进入；虚屏 D 上该包全部 live 必须为软 `owned`（含 `borrowed` 报 `kill_refused_not_owned`），他屏仍有同包任务优先报 `kill_refused_task_elsewhere` 并撤销关闭资格。派发前锁外读取任务、安装身份、进程、FGS/播放与 root 状态，认领后派发前再次重验，整个调用仅派发一次 `force-stop`。

</details>

### 触摸层级与动作资格

引擎用单帧原始采集、窗口索引与父子拓扑建立[触摸目标与遮挡](interface.md#触摸目标与遮挡)关系。公开树通过来源映射关联原始节点，双击和缩放直接使用原始帧。异窗比较可关联的窗口层级。同窗在有效原始分叉处先比较两个直接孩子的绘制顺序，相等或缺失时按父节点的 `Children` 顺序推定后者在前。拓扑校验按孩子顺序生成进入序号，仅在这两个兄弟之间使用该序号。固定点从各深度的独立拥有者中提名候选，逐一比较所有竞争方。常规规划没有全胜者时保留全体命中。每帧独立计算先后关系，不参与公开保号。

普通 `tap` 在常规规划拒绝时可按[同窗点击补充规则](interface.md#普通点击的同窗补充规则)重新判断。直接 `ref` 优先于仅凭兄弟顺序推定在前的合格竞争者，坐标在层级过滤前将合格点击拥有者按同链取最内层，恰有一个时才允许纯滚动或长按对象让位。引擎在本次操作内保留原观察的覆盖区域、竞争者身份和相对顺序，派发前与新帧独立比较。触摸仍按坐标分发，错误选择背景可能触发前景。

动作资格与触摸阻塞分别判断。选点或选段时优先避开可排除的交互背景，第二轮才允许与该背景相交。临时排除区不参与最终阻塞归因。明确或推定前景的阻塞检查覆盖静态规划、候选干跑、派发前重验及同一对象内重选。坐标消歧依赖前景证据时，重验须匹配同窗同一对象和有效命中。坐标输入仅在原帧或重验帧实际过滤背景时，才在聚焦后额外核实任务、窗口与编辑器身份。

### 受控滚动与原始手势

`act(scroll)` 由服务依据 `direction`/`amount`（`step`/`half`/`page`/`full`：可用跨度 `15%/30%/60%/85%`，最小行程 `32/48/48/48px`，注入时长 `500/450/400/300ms`）在所选容器内居中规划轨迹，直接 ref 采用[原目标优先规则](interface.md#显式-ref-的直接执行)；`act(swipe)` 维持起点最深命中集合证明的原始手势。

<details>
<summary>展开查看：滚动 axis 投影、容器提升与内层委托、3 轴线规划及遮罩过滤</summary>

1. **`axis` 投影**：构造期按子项单轴排布（非 `context` 正面积直接子项、最多展开一层、采样前 16 项、主轴跨度 ≥24px、主轴位移与跨度 ≥ 交轴 2 倍、≥ 半数相邻项交轴重叠）或类名强特征（`HorizontalScrollView`、`NestedScrollView`/`ListView`/`AbsListView`、`ScrollView`、`ViewPager` 等）投影 `x`/`y`（双向或证据不足省略）。
2. **轴向兼容与容器选择器分支**：
   - 坐标与委托在 `axis` 与请求轴冲突时不兼容。直接 ref 优先保留类名支持请求轴或仅布局冲突且不扁平的容器；未知时若处于非同视口外层滚动祖先内且为极端扁平条带（正交边 ≥2 倍请求边且请求轴跨度 <25% 参照跨度）判为不兼容。
   - `container.ref` 四路分流：① 有效且轴向兼容 → 直接规划（原目标全部轨迹失败可查唯一非同视口内层兜底）；② 有效但轴向不兼容 → 先沿父链尝试兼容外层祖先，均败后尝试唯一轴向兼容内层子滚动容器（可同视口或非同视口，经遮罩过滤）；③ `role=scroll` 缺 `swipe` → 向上兼容祖先提升（仅最近祖先禁用/无几何时停在 `ancestor_invalid`）；④ 非滚动节点 → 优先沿链向上找兼容滚动祖先（最近祖先缺 `swipe` 不阻止提升），仅当“无滚动祖先或有效祖先均仅因轴失配被跳过且无兼容祖先进入规划”且无 `ancestor_invalid` 时，下探覆盖主体 ≥50% 的唯一内层滚动容器。
   - 公开轴冲突但允许原目标先试时，若直接规划失败且无整体遮挡，按轴失配顺序先试兼容祖先，再试允许同视口的唯一兼容内层。均失败时优先返回首个兼容祖先的规划错误，其次返回原目标轨迹错误。整体遮挡禁止换对象。
   - 坐标 `container={x,y}` 先排除可证的背景容器，再归约命中点至最内层 `I`，单一不兼容/受阻时沿命中祖先回退，多个互不为祖先时，全部轴向不兼容返回 `422 unsupported_node_action`（`axis_mismatch`）。其余要求唯一轴向兼容且可执行的对象，且无前景反证，否则返回 `422 ambiguous_point`；坐标入口不触发内层委托。
3. **3 轴线与阻塞扣除**：按 `50% → 25% → 75%` 探测正交轴线，豁免自身、`raw` 外层祖先及双向同视口（宽与高交集各 ≥85%）后代滚动栈，扣除其余独立滚动作用域与前景遮挡，在最长安全区间正中对称展开轨迹。直接 ref 在三线失败后可按遮挡边界补至多 8 条线；所有比例方案都失败时，若可用跨度足够，取对应最小行程。重验优先检查原整段，再在原容器内重算。
   - 直接目标以同帧窗口 ID 和 Layer 排除同层或更高层覆盖。绘制顺序只在同窗最近公共祖先的两个直接子分支间比较。直接滚动时明确绘制顺序优先，符合条件的抽屉形态优先于兄弟顺序推定。抽屉形态判据另要求实体面板内目标占比 ≥50%、另有目标外内容，背景滚动区域覆盖目标与面板各 ≥85%。依靠形态豁免时只接受唯一贴边、宽度较窄且覆盖父级高度 ≥85% 的 DrawerLayout 侧面板，背景列表还须覆盖父级 ≥85%。静态候选 `candidates` 与两类内层委托仅在有原目标且顶层窗口可比较时剔除跨顶层窗口的容器。同窗结合遮罩类型、与原目标的关系、覆盖面积及剩余轨迹过滤，保留仍满足安全规划的候选（全部剔除时省略 `candidates`，绝不回退被遮挡背景页），保留项按公共祖先深度降序与 `executable=true` 优先截取前 4 项。
4. **坐标命中证明**：坐标 `tap`/`long_press`/`text` 与 raw `swipe` 在过滤前后均检查最深命中上限，对按上述层级规则过滤后的有效集合使用有界二分图最大匹配（Kuhn 增广路，顶点数上限 64）。除同窗补充计划外，`tap`/`long_press` 严格集合证明失败时可在原点不变前提下尝试唯一交互拥有者守恒（禁用 Tier 5 平移找回，支持 E3 含数字骨架守恒）；raw `swipe` 仅证明起点源结构与防新遮挡（不比较无动作被动叶文案），永不返回 `ambiguous_point`。

</details>

### 坐标双击与双指缩放

`act(double_tap)` 与 `act(pinch)` 以当前 `O.screen` 原始像素为目标，在认领前用原观察的私有证据完成静态规划，认领后用新帧重证同一计划，再经一次受管输入派发整段手势。

- **证据**：按屏采集在帧前后各取一次 `IDisplayManager.getDisplayInfo(displayId)`，记录逻辑 ID、系统唯一标识、名称、逻辑宽高与旋转；同时保留有界窗口列表（`window_id`、类型、层级、可触区域外接矩形与单一矩形标记、可访问根节点的应用包，最多 `64` 项）及节点在通用序列化裁剪前的屏幕范围与窗口 ID。读数缺失返回 `503 display_unavailable`，读数不一致或与 `O.screen` 冲突返回 `409 stale_screen`；窗口列表缺失、溢出、重复、归属不可关联或任一具几何源节点被深度预算截断返回 `503 hierarchy_unavailable`。
- **静态规划**：选唯一最高且覆盖中心的前台应用窗口（同层竞争 `422 ambiguous_point`，无候选或非前台应用窗口 `422 invalid_target`），在选中窗口排除按上述层级规则位于唯一前景之后的命中，再归约唯一交互中心拥有者（无拥有者时窗口承接画布，最深命中超过 `64` 个、多拥有者或未获背景豁免且在拥有者及其同窗祖先链之外的交互对象覆盖中心按 `ambiguous_point` 拒绝）。`pinch` 的可用范围为屏、窗口可触区域与拥有者裁剪矩形的交集；半距 `near = max(32px, floor(min(screen.width, screen.height)/10))`，`small` 远端 `floor(3×near/2)`、`normal` 远端 `2×near`；水平轴优先、同档不降级，中心与两指闭线段须落在范围内并避开拥有者及其同窗祖先链以外未获背景豁免的交互对象及同层/更高层窗口。两轴均放不下返回 `422 no_safe_trajectory(insufficient_travel)`，至少一轴放得下但均受阻返回 `trajectory_blocked`。静态拒绝不认领 `O`。
- **认领与重验**：静态成功后取得工作位并将 `O` 单向 `ready→claimed`。新帧须复现同一显示身份与几何，并唯一证得前台包/任务/Android 用户与包 UID，同时重证窗口 ID/类型/包/矩形与中心归属（窗口承接保持无拥有者；节点承接使用原绑定并在关闭平移匹配下唯一命中，使用层级过滤时另查有效命中集合）；`pinch` 另复检原轴、端点与档位。失败分别返回 `503 display_unavailable`、`503 hierarchy_unavailable`、`409 stale_screen`、`409 foreground_changed`/`foreground_unknown` 或 `409 target_changed(point_changed|trajectory_blocked)`；`point_changed`/`trajectory_blocked` 可在 `150ms` 可中断等待后复检一帧，至多两帧，不重锚、不改轴、不降档。认领后即使重验以零派发结束，`O` 也已消费。
- **派发与回执**：一项手势只派发一次。引擎在接纳时冻结 App 的 `input_generation`，缺失时坐标手势在静态准入返回 `503 device_unavailable`；桥核对 App 实例、当前模式、显示代次、该输入代次与无待确认本地 STOP 后才转交 AIDL。UserService 在每项事件前比对实时显示身份，在每个 `DOWN`/`POINTER_DOWN` 前重查唯一最高期望窗口，并检查绝对期限与取消信号；双击计划持触 `40ms`（允许 `40–80ms`）、间隔 `80ms`（允许 `80–120ms`）、四事件至多 `280ms` 且第二次 `DOWN` 早于设备双击时限；`pinch` 第二指在首指按下后 `40ms` 内落下，`15` 个 `MOVE` 每 `20ms` 一步，`POINTER_UP`/`UP` 在双触点阶段起算 `360ms` 内完成。取消路径不补发合成 `UP`/`CANCEL`。
- **结果与账本**：设备回执为完成时 `executed`，确定未派发时 `not_executed`，可能跨首事件边界但未完成时 `uncertain`（HTTP `504`）。持久账本对 `double_tap` 沿用触摸类别 `tap`、对 `pinch` 沿用 `swipe`；语义动作、方向与档位记录在控制摘要与操作记录。后观察、附图与 `act(watch)` 独立投影，已确认执行不因后观察失败改判。

### tap/long_press 的子树安全落点

目标自身已含请求动作时按直接目标三段定位；不含 `tap`/`long_press`/`text` 且有效 `bubble=true` 时依次尝试视觉区锚定提升（`bubble_ancestor`）与局部共位吸附（`bubble_colocated`）；自身可交互但缺本次动作且 `bubble=true` 时仅向下委托唯一同视口子容器（绝不向祖先冒泡）。

<details>
<summary>展开查看：三段选点、bubble 双绑定、静态 5 码收口、Tier 1–5 重验与 150ms 瞬态复检</summary>

1. **直接目标三段选点**：每轮按同一层级判据排除相应阻塞后执行。Pass 1 固定 4 级（中心 → 非阻塞载体中心 → 中心线最长安全区间 → 3×3 网格，要求目标子树内唯一最深命中，直接 tap 另排除明确外部交互覆盖）；Pass 2 2D 残余安全区（自由块 ≥16×16px、离散边界 ≤128、最多 8 个中心，单命中且无外部交互拥有者覆盖）；Pass 3 被动多命中（整树同点命中皆属目标或非阻塞被动载体且无外部拥有者覆盖，直接 tap 还允许同根外部独占路径已知被动）。常规选点全败后若阻塞边界仅存在唯一双向同视口（≥85%）、无额外 >25% 阻塞者的子容器则 `coextensive_child` 双绑定委托。直接 `tap` 的同窗补充计划仅在常规规划失败后尝试，不再委托。
2. **`bubble_ancestor` 与 `bubble_colocated`**：前者在 `cClip = rect(C) ∩ scopeA.base` 优先找安全点（遇竞争交互控件止漂；无竞争且 `cClip` 非空时才补测 A 整域），失败转入后者（收集满足局部共位与反底板守卫的 `B`，先局部后整域，按 `containsCenter && inChild` 子集做最内层归约）。
3. **非直接输入定向绑定**：针对非 `RoleInput` 按三步硬停顺序查找唯一合法输入框：包装壳向下（`<50%` 屏）→ 占位子向上（非交互目标最近交互祖先）→ 外部共位吸附（非交互、`<50%` 屏、无交互祖先）。均不绕过受保护/禁用框，未命中返回 `422 text_target_uncertain`（`stage=target`、`reason=target_not_editable`，有合法输入框候选时附 `candidates`；直接框 `protected != false` 直接报 `target_protected` 无候选）。
4. **静态 5 码正交收口**：除参数校验、`node_not_found`/`node_disabled` 与 `text_target_uncertain` 外，静态拒绝收口为 `invalid_target`、`unsupported_node_action`、`ambiguous_point`、`no_safe_point`、`no_safe_trajectory`（至多 4 项 `candidates` + 至多 3 项 `blocking_refs`，静默语义不写 `auto_recovery`）。
5. **认领后 Tier 1–5 重验与瞬态复检**：
   - 祖先链剔除多窗口合成显示根；Tier 1–3 双向唯一（Tier 3 去除可证透明层并要求非根强锚点）；Tier 2/3 对无自有文本的非叶点击/输入目标出现歧义时直接进入 Tier 5；否则先走 Tier 4（紧几何 ≥80% + E1/E2/E3 含数字骨架守恒）再到 Tier 5（同水平带 + L1/L2 + 强证据 + `bubble_colocated` 双节点纵向共同位移校验）。Tier 4/5 点击/输入落点另须通过全树遮挡证明，直接 tap 可使用同一被动路径判据。同窗补充计划仅在原点排除复核通过的竞争者，不参与重锚。替代点须通过常规判据，新帧该点存在推定竞争时另查原观察同一坐标的竞争关系。
   - `text` 的认领后主重验（ref 与坐标路径）在目标新旧节点双侧均为 `Editable` 时忽略自身 `Text`（字段值）与 `Clickable`/`LongClickable`（聚焦/输入法相关）的翻转；`Description`、`Resource`、`Editable`、`Enabled`、`Password`、`Scrollable`、`Checked`/`Checkable`、祖先链、几何与安全落点仍严格。写后 `submit_ref` 执行绑定、普通 `tap`/`long_press` 自身文案（含数字计数）与 `bubble` 子标签不适用该放宽。
   - 首帧命中 `target_missing`/`lineage_changed` 且静态计划可重锚时，先基于该合法首帧做一次纯内存 `text_rebind`/`container_rebind`；命中即以 `attempts=1` 进入派发并置 `tapFrame.rebound`，未命中保留瞬态复检机会。重锚守卫（STOP、显示代次、前台切换）返回非 `target_changed` 终结错误时立即结束，不等待复检。
   - 其余首帧瞬态归因（`target_missing`/`lineage_changed`/`child_changed`/`scope_blocked`/`scroll_scope_changed`/`trajectory_blocked`/`point_changed`）经可中断 `150ms` 等待复检第 2 帧；第 2 帧通过或重锚成功进入派发时发布 `Result.auto_recovery`（`transient_retry`/`text_rebind`/`container_rebind`，`attempts` 为 `1` 或 `2`）；重验失败交付新观察或返回统一 `phase=revalidate` 的 `409 target_changed`（含可选 `changed_ref`，`recovery_attempted` 按实际尝试顺序去重）。`key` 无 `ref` 目标且派发不读取新帧，其前置重验只探测目标显示与前台归属（虚拟屏额外拒绝控制 App 成为前台），正常路径零层级读取；仅 `foreground_changed` 在剩余预算内补抓一帧作为交付证据，`foreground_unknown` 不补抓。

</details>

### text 的复合输入阶段

引擎在同一 P、同一工作位内用 `textStage` 记录各原语事实。重验后按实际授权的编辑器绑定，原生来源唯一可区分同名框。已聚焦且绑定成功的 ref 跳过点击，其他路径至多安全点击一次并只读复查至多 3 次（上限 1200ms）。坐标输入须先唯一绑定覆盖授权点的安全焦点框。已绑定来源失效时停止，不切换路径重写。

- 写入至多一次。获接受且即时精确读回无冲突时立即确认，否则按需退避读回、核对同源事件。写入验证受完整回执后 1000ms 与原工作期限双重限制。自动提交前独立复核原框、全文和上下文，ENTER 与按钮共用判据，不互相回退。确认只针对取证时刻。
- 被动证据不足时，写入验证和提交复核共享一次主动选区探测。移动与恢复各是独立输入，分别由引擎重验授权和派发，Java 不自行连发。等待与设备 I/O 在锁外，提交事实前重验原会话、工作拥有者、显示代次、期限和撤权。STOP 不等恢复或监听释放，不补恢复，已派发命令可能继续生效。

- `auto_submit=true` 的已认领请求发布 `text_input`。写入已确认、提交确定未派发且无选区恢复异常时为 `partial`，活动会话首次交付成功附新 `ready O`，重复 P、`status(P)` 或冻结结果按 `observe(P, retired)` 及实时阻塞规则投影。
- 光标可能已移动且恢复未确认时，整体为 `uncertain`，保留写入事实并禁止提交。仅此时只写请求也附 `text_input`。完整时限、证据与错误见 [接口契约 §6](interface.md#6-post-apiact)。

### 条件等待（wait_for）

`wait_for` 独占普通工作位等待 `query`、`absent_query` 或 `stable=true`（连续 3 帧内容摘要一致，最小采样间隔 `MinDwell=600ms`，至少跨越 1.2s，`MaxSamples=80`，`FrameTimeout=16s`），退出冻结 `wait.trigger` 后通过同一提交门禁复用命中帧、新鲜终帧（`CaptureMaxAge=15s`）或采集一次终帧发布 1 个新 `O`。`query`/`absent_query` 默认是字面折叠子串；可选 `query_mode=regex` 时按 Go RE2 在同样的公开字段上逐字段、非锚定匹配（默认 `(?i)`，编译期拒绝零宽与超过 4096 条指令的模式），字面路径不变。`wait.matched` 仅评估最终发布帧上的单帧条件（`query`/`absent_query`/`timeout`）。

### 只读截图（snap）

`snap` 独占普通工作位执行一次 `ProbeDisplay`（≤5s）→ 按实时 SFID 读取无压缩 Raw 显示帧（≤10s，PNG 字节兼容）→ 再探 SFID 校验 → 编码 → 提交，排队最多 45 秒，取位后工作预算 25 秒（来源 `CaptureMaxAge=15s`）。成功仅交付顶层 `image`（`read_only=true`），不读树、不发布或消耗 `O`；引用通过工作位准入后按 20min 续租。重放与 `status(P)` 仅回无图操作摘要。

### 连续画面观察（watch）

`watch(reference, fps, frames)` 独占普通工作位，在单次调用内按绝对节拍采集 `2–12` 帧（`fps ∈ {0.5,1,2}`，默认 `1`/`6`）：采样前 `ProbeDisplay` 固定目标 SFID，每帧读入后立即缩入目标格并释放原始 Raw 缓冲；采样末再次核验显示身份，按实际帧数选择紧凑网格，将各格拼成一张带 `#1..#N` 角标的分镜 JPEG。工作期限为计划跨度 + `15s`（最长 37s）。

- **只读边界**：不读树、不发布或消费 `O`、不确认基线、不改 `revision`；引用通过工作位准入后按 20min 续租。成功只交付 `Result.Watch` 摘要与顶层 `image`，重复 `P` 与 `status(P)` 永不携带图片。
- **帧时间事实**：`frame_offsets_ms` 以采样起点 `t0` 为零点，按真实 `captured_at` 计算；慢帧越过下一拍时记 `dropped_frames` 并推进，不把理想节拍伪装成真实采集时间。
- **取消与提交**：STOP/撤权/取消立即中断采样循环，按 `revoked` > `cancelled` > `work_deadline` 冻结且不交付部分图片；成功提交要求有效帧 `>= 2`、结束显示核验通过、末帧年龄 `<= CaptureMaxAge` 且分镜 JPEG `<= 2 MiB`。

---

## 4. full/delta 与提交条件

一次标准采集 `captureAndPublish` 遵循“锁外采集投影 → 锁内原子提交”流水线（单次 `Capture` 并行发起 u2 回环树读取与 Shizuku 前台查询；`ProbeDisplay` 与前台读取中的高频只读 `dumpsys` 优先经 `IBinder.dump` 限流直读，仅在不可用或 0 字节写出前失败且尚有余量时回退子进程）：

```mermaid
flowchart LR
    C1["1. ProbeDisplay 确认逻辑屏"] --> C2["2. 动作后连拍（act(watch)，可选）→ 收敛采样（start/act/app）或单次 Capture"]
    C2 --> C3["3. 可选源图抓取 + 树读取 + 单次 JPEG 编码"]
    C3 --> C4["4. 公开树构造、保号与 compact 裁剪投影"]
    C4 --> C5["5. 按需比较画面、多基线池候选与 tree v5 字节对比"]
    C5 --> C6{"6. 锁内原子提交门禁<br/>（epoch / work / display / STOP / 期限）"}
    C6 -->|通过| OK["原子淘汰、更新基线与连续性、发布新 O"]
    C6 -->|失效或 STOP| DROP["整份丢弃候选（零污染）"]
```

<details>
<summary>展开查看：收敛采样预算、compact 净化与 8 步裁剪、6 阶段保号与图片约束</summary>

1. **收敛采样策略**：仅 `start`、`act` 后观察与 5 种 `app` 变更后观察执行收敛采样（连续 2 帧节点身份链、公开树规范编码与前台/几何摘要一致即停；`scroll`/`swipe` 另见下文的连续三帧位移证据路径）。每个策略固定持有 `InitialDelay`（首帧前可中断静默延后）、`MinSamples`、`MaxSamples`、`MinDwell` 与 `MaxBudget`；`act` 按动作分流，`text` 的 `auto_submit` 省略时按有效 `false` 归入纯写入档 `ActTextWrite`（仅显式 `auto_submit=true` 归入转场档 `Act`）。请求 `watch` 的 `act` 先在同一工作位完成连拍子阶段（绝对节拍、至少 2 帧、单张分镜编码；子期限为 `min(动作确认 + 计划跨度 + WatchWorkReserve, 原工作截止 − 10s)`），再进入后观察；连拍耗时直接扣减 `InitialDelay` 的剩余等待，判稳规则不变。对 `act` 路径与 `app.open`，`InitialDelay` 以动作派发确认完成时刻（`SettleAnchor`；`app.open` 在 `FocusTask`/`LaunchApp` 回执确认后写入，复合 `text` 若提交未派发产出 `outcome=partial` 则沿用写入确认时刻）为起算基准，进入 `settleCapture` 时扣减派发后至采样起点已耗时，仅在剩余时长为正时补等，已耗满或超出则立即采集第 1 帧（未设锚点时全额等待 `InitialDelay`）；`MaxBudget` 仍从 `settleCapture` 入口起算。预算耗尽照常发布末帧，结果记录 `observation.quality`：

| 策略 | 覆盖路径 | `InitialDelay` | `MinSamples` | `MaxSamples` | `MinDwell` | `MaxBudget` |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| `Act` | `tap`/`long_press`/`double_tap`/`pinch`/`text(auto_submit=true)`/导航与命令键（`BACK`/`HOME`/`ENTER`/`APP_SWITCH`/`ESCAPE`/`DPAD_CENTER`/`MENU`/`SEARCH`）/含 `CTRL`、`ALT` 或 `META` 的组合键与 `SHIFT` + 非编辑导航组合 | 200ms | 2 | 4 | 260ms | 2200ms |
| `ActGesture` | `scroll`/`swipe` | 500ms | 2 | 4 | 175ms | 2500ms |
| `ActTextWrite` | `text(auto_submit 省略或 false)` 与 `text` 部分结果重采 | 80ms | 2 | 3 | 200ms | 1400ms |
| `ActKeyEdit` | 编辑/光标/方向/剪贴板/字母数字单键（`DEL`/`FORWARD_DEL`/`TAB`/`DPAD_UP`/`DPAD_DOWN`/`DPAD_LEFT`/`DPAD_RIGHT`/`MOVE_HOME`/`MOVE_END`/`PAGE_UP`/`PAGE_DOWN`/`SPACE`/`COPY`/`CUT`/`PASTE`/`A`–`Z`/`0`–`9`）及仅 `SHIFT` 的上述键与 `ENTER` | 80ms | 2 | 3 | 200ms | 1400ms |
| `AppAction` | `app.claim`/`app.handoff`/`app.close`/`app.kill` | 0ms | 2 | 5 | 400ms | 2000ms |
| `Start` | 主屏 `start` | 0ms | 2 | 4 | 300ms | 1500ms |
| `StartVirtual` | 虚拟屏 `start`（未启用时回退 `Start`） | 0ms | 2 | 4 | 100ms | 1500ms |
| `OpenApp` | `open_app`/`app.open` | 150ms | 2 | 5 | 300ms | 3000ms |

启用策略要求 `InitialDelay + (MinSamples-1)*MinDwell < MaxBudget`（严格小于），默认各档在名义等待下限外至少保留 `1000ms` 抓帧余量，慢帧不会跳过第 2 帧；`ActGesture` 另要求 `MaxBudget - (InitialDelay + 2*MinDwell) >= 1000ms` 以容纳第 3 帧。`observe` 与重验交付不做采样（`unknown/0/not_sampled`）。
   `scroll`/`swipe` 保留两帧全等快速路径，并增加连续三帧位移证据：三帧须为同一次采样、显示/前台语境一致、唯一对应同一滚动容器或同一已证明起点视口；视口内可见子树只沿请求轴做同向刚性平移，交互对象与行唯一且顺序一致，尺寸、正交轴位置和结构不变。至少三个唯一锚点的位移区间须证明近期减速（`vBC 上界 < vAB 下界`），且预测漂移 `D = vBC 上界 × 250ms + 1px` 严格小于 C 帧的连续命中、可见性和轨迹安全余量 `M`。读取耗时、时间不确定度、预算或刷新帧使证据不足时回退严格比较；`text` 与其他动作保持原判据。
2. **安全门禁与容量预算**：`CaptureMaxAge=15s`（超时报 `stale_screen`）；虚拟屏出现控制 App 报 `control_ui_on_virtual_display`；公开 full 上限 `128 KiB`，内部快照上限 `4 MiB`，留存总预算上限 `32 MiB`（超限报 `503 tree_too_large`）。
3. **标签净化与 compact 投影**：
   - 构造期剔除固定零宽/占位码点并折叠残留空行、去除首尾空白（内部非占位换行与 `input.value` 原样保留）；`act`/`inspect`/`wait_for` 按对应口径读取原始或公开值。
   - 下行截断：有动作、非 `input`、非 `context` 节点超 `250` Unicode 码点段截取前 250 码点置 `truncated=true`（被动正文、`input.value` 与被动文本提升的 `button` 均保留全文）。
   - 几何策略：`root`/`scroll` 保留四元矩形，`actions` 非空保留二元中心点，匿名普通节点与无动作 `text` 省略几何，与最近交付祖先同矩形或裁剪面积 `<1%` 屏幕面积省略几何。
   - 8 步压缩顺序：露边细条（≤4px）→ `input` 重复标签去重 → 无标注非交互 `image` 全裁 → 祖先复合标签覆盖的被动文本叶裁剪 → 变空匿名容器清理 → 隐藏匿名容器扁平化（按裁剪后全部孩子原顺序透传）→ 无字可点击 `view` 提升为 `button` → `resource` 短尾名提取。
4. **6 阶段保号连续性**：唯一匿名结构 → 6 项局部/全局内容身份 pass → 父容器投票（3A 同锚定父、3B 自底向上跨重包裹）→ 新锚点下局部恢复（支持深度上限 `8` 的透明单枝匿名壳穿透）→ 零位移 ordinal 恢复 → 单次静止几何收尾（仅限非 `editable` 无子叶与纯装饰图子树构成的交互图标容器，按「真叶 / 图标容器」分桶、四边差 ≤4px、同桶 ≥2 项严格增序配对；匹配预算 `Wmax=128×(Np+Nc+1)+65_536`）。提交门禁通过后才推进高水位与 `prev`。
5. **树与画面**。引擎在锁外展开历史链、忽略 Ref 比较紧凑树和完整树，按[观察契约](interface.md#observation-与-quality)决定是否比较画面。提交时按最终选中的差分判定 `matched_base`，命中即丢弃画面候选。像素不参与输入授权、收敛、滚动位移或恢复，不进入 O、P、日志与账本。
   - 认领 O 后，除纯写入外，第一次显示探测成功后在实时目标或前台重验之前按工作上下文尝试采一张前帧。同帧重锚可沿用，第二次重验丢弃前帧且不重采。重验通过至派发间无采样。后帧使用常规后观察，连拍分镜不参与比较。
   - `visual_sample` 经原认证桥绑定 App 实例、显示代次、传输代次与 SFID。App 在读取前后复核真实尺寸和旋转。未旋转的虚屏优先在 GL 线程按纹理变换分级缩小，可信序号相同可仅回帧头。当有效渲染器在动作前明确报告当前代次尚无首帧且没有消费错误时，`auto` 返回无像素的 `NO_FRAME` 帧头。本次跳过视觉比较，省略 `visual_change`，下次动作重新判断。首帧消费出错、渲染读取失败或采用 ImageReader 时仍可降级。主屏、旋转屏与降级路径经 Shizuku `screenshot_thumb` 逐行分区平均。缩略图读到 EOF 后按剩余预算分段等待进程退出，每次请求最多 5 毫秒，只有退出码为零且请求仍有效才接纳。后帧只读同轨。截图轨有附图请求时，在原图读取前后各复核一次几何，只复用通过目标、尺寸和时距检查、带 16 字节头的 RGBA/RGBX 原图。12 字节头或 PNG 仍可用于附图，不能用于画面比较，符合比较条件时给出 `unknown`，不补抓。
   - 每帧最多 2 秒，GL 最多 150 毫秒。各阶段共用开机时钟截止点，工作和后帧树龄各留 250 毫秒余量，后帧读图起点与树的时距最多 3 秒。采样专用的额外 SFID 复核只允许两条固定的只读显示查询，在内部桥接 `command` 携带 `visual_until` 时与缩略采样共用单个在途、无队列的辅助执行器。串行通道不等超期 Binder 或 GPU 物理结束。原有显示探测和普通附图仍按各自期限执行。采样失败只使证据不可用，撤权、原始显示错误和提交门禁仍独立生效。

</details>

### 截图抓取与分镜编码

`snap`、`watch`、`observe(image=true)`、`wait_for(image=true)` 与 `act(image=true)` 共用一条采集链路：Android 侧以无压缩 `screencap -d <sfid>` 读取当前显示帧（`RGBA_8888`/`RGBX_8888`，`16` 字节 colorspace 头或旧 `12` 字节头），经 Shizuku 管道直传 Go；Java 读缓冲按实际字节长度交付，避免大帧二次拷贝，并把截图进程期限到期与管道读取超时区分为明确超时事实。Go 侧按 `24 MiB` 与 `16,000,000` 像素上限校验，严格匹配头部宽高、格式与字节长度，`RGBX_8888` 的 X 字节按不透明处理；PNG 字节继续兼容解码。`act(watch)` 的动作后连拍复用同一 Raw 读帧路径与分镜编码器，但只读图、不取树，采样结束才进入后观察。

缩放使用直接 `[]byte` RGBA 切片重采样（不再逐像素走 `image.Image` 接口），单次等比缩小后编码 JPEG，不放大、不旋转。单帧输出预算保持长边 `1024px`、质量 `80`、`512 KiB`；`watch` 与 `act(watch)` 分镜使用独立的 `WatchMaxLongSide=2048`、`WatchQuality=75`、`WatchMaxBytes=2 MiB`，网格、间距与角标规则见 [接口契约 §5.2](interface.md#52-post-apiwatch)。连拍编码在单个有界在途槽内执行，槽忙或子期限到期按连拍失败处理，迟到结果直接丢弃。

### 图片附加材料

`observe(image=true)` 与 `act(image=true)` 在同一采集流程内先确认显示身份、按运行时 SFID 读取上述 Raw 显示帧、再重验显示身份后取树，并做单次等比缩小与 JPEG 编码；编码在读图返回后由单个后台 goroutine 执行，与显示身份复核、收敛刷新和树读取并行聚合，STOP 或取消不等待编码完成（`act` 先做收敛采样再读图并刷新一帧树）。核心树失败不发布 `O`（图片成功仅给 `read_only=true` 只读图）；树有效而图失败发 `status=partial`、`missing=["image"]` 的合法 `O`。`actionable_until` 取图树更早起点计算；不提供历史图片留存与补取。

### full/delta 与基线池

- **池容量与跨度**：保留同会话 origin、同目标显示 ID/代次、采集龄 `< 180s` 的 1 条当前基线（可用跨度 `1–12`）与至多 4 条备用 full（可用跨度 `1–10`）；备用 full 被选回发布 delta 后，从下一次发布起晋升为当前基线。
- **选择口径**：锁外以每份合格 full 各自节点编号重匹配当前采集，按实际 `tree v5` UTF-8 字节（块头至 `end tree` 换行）计量；仅 `10×deltaBytes < 8×candidateFullBytes` 合格，取最短 delta（平手优先当前基线，再取较新 revision）。`start`、强制 full 的 `app` 后观察、`observe(P)`、`wait_for(P)`、`full=true` 与 `act` 重验失败交付不参与全池选择。
- **基线唯一确认入口**：仅被接纳的 `observe(O)`、`wait_for(O)` 或 `act` 认领 `full O` 会将该 `full` 纳入基线池；delta 五块（`set`/`add`/`remove`/`children`/`replace`）作为原子最终图声明校验单父、无环、可达与跨父迁移一致性。

---

## 5. 工作位置与并发

- **单工作位与只读 FIFO**：普通工作同一时刻只有一个。需要工作位的 `app.find`、`app.list`、`snap`、`watch` 按引擎入队顺序共享六个等待位置，各自最多等待 45 秒。写操作占位时也可等待。`act(watch)` 的连拍、编码与后观察共用原工作位。其余普通工作不能插队，冲突返回 `409 device_busy`。`end`、STOP、`status` 与控制同步不占普通工作位。
- **交接**：等待项不占交付槽、不续租。队首在工作位空闲后于锁外尝试预留交付额度，等待额度释放也受原截止、取消和撤权约束。重获锁后重验原请求、STOP 代次、控制实例、引用和适用的会话与显示身份，成功才取位。释放或退休脱离时唤醒队首。可信应用清单缓存命中绕过工作位，提交仍受撤权检查。
- **5 秒逻辑交接上限**：会话撤权后旧 work、UI 与 shell 进入退休记录，旧逻辑交接最多等待 5 秒（提前取得终结证据则提前释放，到期强制冻结并脱离当前工作位）。交接仅封闭逻辑派发与提交权，不保证物理调用已撤回。
- **单次输入窗口**：每次 UI 派发只有一个窗口（`may_dispatch` → `terminated`/`not_dispatched`/`unknown`），调用返回即关闭，不阻塞后续 `observe`/`act`。
- **受管 `shell` 唯一跨调用屏障**：受管 shell 工作位期限为 `timeout_s + 90s`（`timeout_s` 1–900s，默认 60s），屏障上限 `run.DeadlineAt + cfg.ShellConfirmTimeout + 3s`（派发时 `dispatch_at + 53s + timeout_s`，启动后收敛 `start_at + timeout_s`）；超时/到界未证实结束时以 `termination=unknown` 封闭并让位（活动会话常规租期同次补至 `max(expires_at, settle_at + 20min)`；首次结案在状态锁内取时，已达工作截止按 `work_deadline` 结算，否则用结案取锁时刻，迟到回执与时钟谁先取得锁都按同一工作截止结算；身份移入单槽孤儿位供收尾再试一次终止）。
- **工具工作上下文上限**：`start` 40s、`observe` 35s、`snap` 25s、`watch` 计划跨度 + `15s`（最长 37s）、`wait_for` `timeout_s + 40s`（41–80s，含 35s 固定验证采集预留）、`act`/`app` 变更约 50s（`act(watch)` 的连拍子期限不改变总工作期限）、`app` 查询 30s、`shell` `timeout_s + 90s`。其他工作 `work.Deadline` 到期仅冻结该 `P`，不撤销会话。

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
- **准入判定（`can_start`）**：仅取决于**当前**目录锁、账本可载入保存新归属、无活动会话与当前工作、App 心跳新鲜且 `background_running`/`notifications_enabled`/`stop_ready` 为真、模式就绪、设备交互未锁屏、无未确认 STOP。旧 cleanup、legacy UI、退休容量或物理未确认事实绝不形成永久封锁（逻辑交接最多影响 5 秒）。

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
| **动作执行** | `outcome` | `executed`/`not_executed`/`uncertain`/`partial`（`partial` 仅复合 `text` 写入确认且提交确定未派发且无选区恢复异常） |
| **滚动效果** | `effect.state` | `observed`/`not_observed`/`unknown`（仅 `scroll` 与其 `P` 视图，判据见 [接口契约 §11](interface.md#11-数据对象)） |
| **观察结果** | `observation.status` | `complete`/`partial`/`failed`（后观察失败不改判主 `executed`） |
| **条件等待** | `wait.*` | `trigger`/`matched`/`elapsed_ms`（不保证返回后页面不再变化） |
| **连续采样** | `watch.*` | 帧率、请求/实际/掉帧数、网格、耗时与各帧相对时间；不表示像素差异或业务结果 |
| **动作后连拍** | `act_watch.*` | 状态（`complete`/`failed`/`not_started`）、摘要与错误、起止耗时；与 `outcome`、后观察和会话终态各自独立 |
| **观察质量** | `observation.quality` | `state`/`samples`/`stop_reason`（材料事实，不限制输入授权） |
| **树与画面变化** | `tree_change` / `visual_change` | 树内容与两次采样的独立结果，不推断动作成败 |
| **图片附件** | `observation.image` | 元数据与受控错误（图失败不改写树与主动作） |
| **会话与收尾** | `session.state` / `cleanup.*` | 会话生命周期与异步物理释放证据 |

**白名单事件日志**：`internal/eventlog` 仅记录白名单枚举、ID、布尔、计数与耗时（单行截断），涵盖 `ui.window_closed`、`scroll.*`、`act.target`/`act.point`、`act.watch`（连拍状态、帧计数、`elapsed_ms`、`capture_start_after_action_ms`、`capture_to_observation_ms` 与错误码）、`android.gesture.done`（`kind`、`display_id`、`state`、`ms`）、`baseline_pool`、`engine.text.focus`/`verify`、`watch.finished` 等事件；除通用操作 ID、工具与相态字段外，`watch.finished` 只记录 `fps`、`requested_frames`/`captured_frames`/`dropped_frames`、`elapsed_ms` 与输出 `width`/`height`/`bytes`，网格 `cols`/`rows` 与各帧时间戳仅存在于 `WatchResult`。树、差异、坐标、输入值、回读值、命令输出、消息正文、分镜字节与异常文本一律禁止入志（未入白名单的键会被静默丢弃）。

---

## 10. 消息投递与发布边界

### 消息

`notify` 保存消息并进入有界队列（256 条 / 1 MiB 正文），未确认项独立持久化在 `<state_dir>/messages.json`（与恢复账本隔离；加载损坏保运行期投递并停写不破坏现场）。服务重启后按原 ID 重投，App 去重写入本地后确认释放服务队列；App 本地已读不回传。消息正文绝不进入日志、错误、账本或发布清单。

### 发布

版本号与契约号唯一源自 [release/versions.json](../release/versions.json)（当前 `0.80.0` / 契约 `57` / versionCode `84`）。`./scripts/build-release.ps1` 与 `./scripts/build-host-tools.ps1` 在干净工作树生成清单，清单包含 `14` 工具的 `scripts/toolcatalog` 指纹，手机清单的 `mcp` 字段固定记录 SDK 版本、最新协议 `2026-07-28` 与有序 `supported_protocols=["2026-07-28","2025-11-25","2025-06-18"]`。构建后分别运行 `./scripts/verify-manifest.ps1 -Manifest build/release/manifest.json` 和 `./scripts/build-host-tools.ps1 -VerifyOnly`，两项核验均检查源码脏状态、提交和产物，手机清单核验同时强制比对 `mcp` 字段。正式发布遵循“核验清单 → 同签名覆盖安装（保留私有数据）→ 核验 `/health` 与 `status` → 独立探针验收 → 宿主重连”，完整流程见 [发布与回退](release.md)。

## 维护采证隔离

[维护观察证据](maintenance-evidence.md)由 engine 持有唯一槽、代次和历史导出权限。XML 通过请求局部旁证返回，不挂到 Capture、普通 O、基线或操作记录；最终公开树与证据在同一发布门禁提交。哈希、编码及传输均在状态锁外，STOP 不等待它们。
