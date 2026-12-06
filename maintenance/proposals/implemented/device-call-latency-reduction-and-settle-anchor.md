# 提案：消除 Shizuku 子进程轮询、直读高频系统服务并对齐收敛首帧起算基准

状态：已实现（实现提交 `7a06af31199bf876a36583fb4b11f273c7e20752`，2026-12-07）。
实现与验证记录：[device-call-latency-reduction-and-settle-anchor.md](../../verification/device-call-latency-reduction-and-settle-anchor.md)。
基线提交：`e64b666310d09a9d7f4df710b95f0c0e3cfeaa23`（分支 `master`，`2026-12-06`）。
适用范围：全部经由 Shizuku 桥执行设备命令或抓帧的工具（`start`、`observe`、`snap`、`watch`、`act`、`app`、`wait_for`、`shell`、后台恢复/清理），以及 `act` 动作（含 `text` 部分结果回落）的后置收敛采样首帧等待；不改变外层 MCP/HTTP 传输协议、不改变 `inspect` / `status` / `keepalive` / `notify` / `end` 语义。
影响范围：`release/versions.json` 及版本生成脚本产物、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuUserService.java,ShizukuServiceRules.java}`、`android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java`、`android-control/app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuRulesTest.java`、`internal/android/{device.go,rpc.go,transport_test.go,rpc_test.go}`、`internal/engine/{act.go,capture.go,engine.go,settle.go,text_partial.go,settle_test.go,settle_tiers_test.go,observation_continuity_integration_test.go}`、`README.md`、`docs/`、`maintenance/verification/` 与发布产物。
契约（`/api/*` 字段与 `contract_version`）：不新增或删除 `/api/*` 请求/响应字段、错误码、`error.details` 键或 14 工具目录；因默认 `SettlePolicies` 首帧等待起算基准与各档默认毫秒值发生语义校准，发版时按 [单一版本源](../../../release/versions.json) 同步递增 `release_version`（`0.55.0 → 0.56.0`）、共同 `contract_version`（`44 → 45`）与 `android_version_code`（`57 → 58`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuUserService.java,ShizukuServiceRules.java}`、`android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java`、`internal/android/{device.go,rpc.go}`、`internal/engine/{act.go,capture.go,engine.go,settle.go,text_partial.go}`、`docs/architecture.md`）。

---

## 0. 摘要

实机全链路分段排查表明，外层 MCP/HTTP 转发链路仅占 `3–9 ms`（< 1%），真正拖慢工具调用的是设备内层链路的三处结构性损耗：（1）`ShizukuUserService.runProcess` 调用 `process.waitFor(50L, MILLISECONDS)` 触发 Android `Process.waitFor` 默认 51 ms 轮询死睡，把所有短命令（`dumpsys`/`input`/`am`/`getprop`）与 `screencap` 向上量化到 51 ms 整数倍；（2）高频只读 `dumpsys` 每次均 `fork/exec`，`Capture` 中两条独立通道（u2 HTTP 抓树与 Shizuku 前台查询）完全串行，且 `rpc.go` 每次调用均克隆 `http.Transport` 丢弃 Keep-Alive 连接池；（3）`SettlePolicy.InitialDelay` 在 `ProbeDisplay` 之后起算，隐式吃掉了旧实现 `112 ms` 的探针耗时，导致底层提速后转场类 `act` 提前撞入动画多抓一整帧。

本提案选定 **R2（R1 底层去轮询与复用 + R2-a `IBinder.dump` 直读高频只读 `dumpsys` 含安全回退 + R2-b `Capture` 并行前台读取 + 对齐 `InitialDelay` 到派发完成时刻并逻辑调参）**：在零改动外层契约、保留全部安全/重验/收敛不变式的前提下，消除底层固定量化税与串行等待，同时切断底层探针耗时对收敛首帧时点的耦合。本提案明确**不纳入** `IInputManager` 反射注入，**不修改**任何重验判据或 `sampleDigestOf`，且实施阶段**不反复靠实机跑分调参**。

---

## 1. 问题

### 1.1 现象与代价

在 OnePlus PKR110（Android 16，Shizuku Shell UID 2000，虚拟屏，系统动画 `1.0` 默认开启）上基于实验分支 `exp/latency-baseline-r1-r2`（提交 `8e6a33d`、`96077b8`、`d4c207c`）采集的 0.55 分段基线与 A/B 对照数据显示：

1. **外层链路极短，损耗集中在设备内层**：经 ADB 转发访问手机 HTTP MCP (`/mcp`, `text` 模式)，`status` 端到端中位数 `3.4 ms`、`end` `4.0 ms`；`act` 无图调用外层转发差值仅 `3.3–5.7 ms`，带图调用 `7.0–8.6 ms`。
2. **每条 Shizuku 子进程被 51 ms 步长量化**：
   - 直接运行 `dumpsys display` 实测约 `12.6 ms`、`dumpsys SurfaceFlinger --display-id` 约 `8.7 ms`，但经 Shizuku 桥执行一次 `ProbeDisplay`（串行执行该两条命令）稳定耗时 **`111.95 ms`**（`logical 55.69 ms + sf 55.98 ms`，`n=87`），其中 Java 侧 `runProcess` 的 `wait_us` 中位数精确落在 `51.18–51.20 ms`（`min 51.11 ms`）。
   - `dumpsys activity activities`（`n=126`）`wait_us` 中位数 `51.16 ms`（`min 51.11 ms, max 51.61 ms`），使单帧 `Capture` 的 `Foreground` 耗时高达 `61.86 ms`，超过 `dumpWindowHierarchy` 本身（`52.88 ms`）。
   - `input tap`/`keyevent`（`n=20`）`wait_us` 中位数 `51.17 ms`；`screencap` raw（`n=11`）`wait_us` 跳变在 `153.85 ms`（`3×51.3`）与 `205.97 ms`（`4×51.5`）两档；能力自检 `verify`（2 条 `sh -c exit`）耗时 `109.52 ms`。
   - 受此放大，单次 `observe(full)` 需 `236.2 ms`、`snap` 需 `433.1 ms`、`observe(image=true)` 需 `610.1 ms`、同页点按 `act` 需 `970.7 ms`。
3. **高频只读 `dumpsys` 重复 fork、独立通道串行与 Keep-Alive 丢失**：
   - 一次无图 `act` 执行 2 次 `ProbeDisplay`（4 条 `dumpsys`）与 3–5 帧 `Capture`（每帧先等完 u2 HTTP `dumpWindowHierarchy`，再经 Shizuku 串行跑 `Foreground`）；带图 `act` 多 1 次 `ProbeDisplay`（读图复核）与 1 帧刷新 `Capture`。
   - 每次 `d.rpc()` 均克隆新的 `http.Transport`，丢弃 loopback TCP Keep-Alive 复用。
4. **底层提速触发收敛“首帧提前反弹”**：
   - 在仅做底层加速（`post_probe` 从 `110.7 ms` 降至 `10–30 ms`）但保持 `InitialDelay` 在 `ProbeDisplay` 之后起算的对照中，`mcp_tap_search` 与 `mcp_key_back` 的 `reval + dispatch + post_probe` 合计缩短 `~250–290 ms`，但因第 1 帧比基线早 `~90–100 ms` 进入转场动画且每帧变快拉长了帧间补睡，导致 3 帧变为 4 帧，`settle` 从 `~800 ms` 反弹至 `~1020 ms`，几乎抵消了底层收益。

### 1.2 证据链

1. **`ShizukuUserService.runProcess` 50 ms 轮询与短命线程**：
   - [ShizukuUserService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L631-L667)：第 632、637 行每次调用新建两条 `Thread`（`mu04-stdout`/`mu04-stderr`）；第 658 行调用 `process.waitFor(Math.min(remaining, 50L), TimeUnit.MILLISECONDS)`。Android/OpenJDK `java.lang.Process.waitFor(long, TimeUnit)` 默认实现在首次 `exitValue()` 抛 `IllegalThreadStateException` 后执行 `Thread.sleep(Math.min(remMs + 1, 100))`，导致每次启动短命进程至少睡眠 51 ms。
   - [ShizukuPrimitive.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java#L483-L486) 与 [ShizukuPrimitive.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ShizukuPrimitive.java#L566-L570)：每次 `executeWithPipes` 均新建 2 条 `shizuku-stream` 线程。
2. **高频只读 `dumpsys` 走子进程与已有 `ServiceManager` 模式**：
   - [ShizukuUserService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L168-L175)：4 条高频只读命令（`dumpsys display`、`dumpsys SurfaceFlinger --display-id`、`dumpsys activity activities`、`dumpsys window displays`）全部走 `new ProcessBuilder(argv)` 启动 `/system/bin/dumpsys`；但同一文件 [ShizukuUserService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L328-L335) 的 `checkForceStopPermission` 已采用 `Binder.clearCallingIdentity()` + `android.os.ServiceManager.getService(...)` 模式。
   - 实验分支 `r2.probe` 在 Android 16 OnePlus PKR110（UID 2000）上实测：`IBinder.dump` 四项服务全部 `status=ok`，中位数耗时 `SurfaceFlinger` `0.24 ms`（与 fork 148 B SHA-256 一致）、`window` `1.39 ms`、`activity` `3.23 ms`、`display` `5.07 ms`。
3. **`Capture` 串行执行与 `rpc.go` 丢弃连接池**：
   - [internal/android/device.go](../../../internal/android/device.go#L604-L645)：`Capture` 先经 u2 HTTP 完成 `d.rpc(ctx, "dumpWindowHierarchy", ...)` 并解析 XML，之后才经 Shizuku 桥调用 `d.Foreground(ctx, display.ID)`（[internal/android/foreground.go](../../../internal/android/foreground.go#L45-L60)，虚拟屏 1 条 `dumpsys`，主屏串行 2 条 `dumpsys`）。两条通道互不占用对方连接。
   - [internal/android/rpc.go](../../../internal/android/rpc.go#L125) 与 [internal/android/rpc.go](../../../internal/android/rpc.go#L167-L191)：`withShortTransport` 每次调用对 `*http.Transport` 执行 `base.Clone()`，尽管 [internal/android/shizuku.go](../../../internal/android/shizuku.go#L294-L305) 已在构造时为 `d.client` 固定了 `Proxy: nil`、`DisableCompression: true` 的专用 Transport。
   - 实验分支实测 u2 `getConfigurator()` 返回 `waitForIdleTimeout=0`、`waitForSelectorTimeout=0`、`keyInjectionDelay=0`，排除了 u2 内部 `waitForIdle` 阻塞。
4. **`InitialDelay` 与 `ProbeDisplay` 耦合**：
   - [internal/engine/act.go](../../../internal/engine/act.go#L305-L325) 在动作派发确认 `OutcomeExecuted` 后调用 `e.captureAndPublish(...)`；[internal/engine/capture.go](../../../internal/engine/capture.go#L173-L201) 先阻塞执行 `e.dev.ProbeDisplay(...)`，再调用 `e.settleCapture(...)`；[internal/engine/settle.go](../../../internal/engine/settle.go#L333-L340) 在 `settleCapture` 入口从零开始 `pauseInterruptible(ctx, policy.InitialDelay)`，使首帧相对派发完成的真实等待等于 `T(post_probe) + InitialDelay`。
   - [internal/engine/text_partial.go](../../../internal/engine/text_partial.go#L35-L38) 的 `deliverTextPartialObservation` 回退路径同样进入 `captureAndPublishWithSettle`。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“耗时慢是因为 MCP → HTTP → Engine 多跳转发链路长”**。实测外层转发链路仅 `3.3–8.6 ms`（< 1%），改协议或合并进程收益极小；真正的链路膨胀发生在引擎到 Android 系统的子进程轮询与串行探针上。
2. **直觉陷阱 2：“在 `ShizukuUserService` 直接把调用方的 `stdout` PFD 传给 `binder.dump()` 最省事”**。直接透传会导致两个隐患：（a）无法强制执行 `STDOUT_LIMIT`（8 MiB）溢出中断；（b）若 `binder.dump` 在中途失败或超时，无法区分已写字节与干净回退，且可能无限阻塞 Binder 线程。必须经内部管道配合有界流控与超时保护，且仅在 0 字节写入前失败时回退 `runProcess`。
3. **直觉陷阱 3：“直接用反射调 `IInputManager.injectInputEvent` 干掉 `/system/bin/input` 进程，一劳永逸”**。尽管在 Android 16 OnePlus PKR110 上反射接口可查到，但消除 51 ms 轮询后 `input` 单次已降至 `19.5 ms`，继续换反射最多再抠 `~10–15 ms`，却要自研 tap/swipe/long_press/keyevent 全部事件序列、时间戳与多版本/厂商 ROM hidden API 兼容逻辑，风险远大于收益。
4. **直觉陷阱 4：“只要底层变快，所有 `act` 都会等比例变快，不用管 `settle`”**。实测已证伪：因为旧 `InitialDelay` 是在 `112 ms` 的 `post_probe` 之后起算，底层提速反而使首帧提早 `~100 ms` 落入动画起跳段，触发多抓一帧（增加一个完整 `MinDwell`），把底层省下的时间吃回去。必须把 `InitialDelay` 的起算锚点对齐到派发完成时刻并据此逻辑校准默认值。

---

## 2. 目标与非目标

### 目标

1. **消除 Shizuku 子进程 51 ms 轮询量化与无谓线程创建**：`ShizukuUserService.runProcess` 使用阻塞 `process.waitFor()` 配合事件唤醒（退出或 overflow 均零轮询即时响应），并复用有界 I/O 线程池（`ShizukuUserService` 与 `ShizukuPrimitive`）。
2. **恢复 u2 loopback HTTP Keep-Alive 复用**：`internal/android/rpc.go` 在 `client.Transport` 已满足无代理约束时直接复用原 `*http.Transport`，不再逐次 `Clone()`。
3. **对 4 条高频只读 `dumpsys` 启用受控 `IBinder.dump` 快路径**：精确白名单覆盖 `dumpsys display`、`dumpsys SurfaceFlinger --display-id`、`dumpsys activity activities`、`dumpsys window displays`，保持有界 `STDOUT_LIMIT` 溢出检测与 `timeoutMs` 超时语义，在 0 字节写出前失败/不可用时透明回退 `runProcess`。
4. **在 `Capture()` 中并行执行 `dumpWindowHierarchy` 与 `Foreground`**：缩短单帧 `Capture` 墙钟耗时，严格保持 `CapturedAt`、控制 UI 隔离短路、上下文取消清理与 `Foreground` 失败降级为 `unknown` 的既有不变式。
5. **将 `SettlePolicy.InitialDelay` 对齐到动作派发完成时刻并逻辑校准默认值**：解除 `post_probe` 耗时波动对首帧采样时点的耦合，依据 R1+R2 实现逻辑一次给定合理默认值，不在实施中反复靠实机跑分调参。

### 非目标

1. **不引入 `IInputManager` 反射注入**：`tap`/`long_press`/`swipe`/`key` 继续使用 `/system/bin/input -d <display_id>`。
2. **不改动 AF_UNIX 桥单次数据连接协议（`MU04C`/`MU04D`）或单车道 `lane` 模型**：实测桥鉴权与建连单次仅约 `0.2–4 ms`，非当前主要瓶颈，且改长连接复用会大幅增加代次关闭与断连判责复杂度。
3. **不改动 `u2.jar` 固定制品**：u2 侧 `waitForIdleTimeout` 已证实为 `0`，不重编或补丁 `u2.jar`。
4. **不改动重验策略、手势三帧位移算法、`sampleDigestOf`、`ImageMaxSpan` 或带图刷新树机制**：`observe`/`snap`/`watch`/`act` 对外字段、错误码与质量定义全部不变。
5. **不在实机验证中设置必须过关的绝对毫秒基准门槛**：实机验证聚焦正确性闭环、回退安全与真实耗时记录，不以特定毫秒数做卡点或反复调参。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 仅做零风险底层去轮询与复用** | 修复 `runProcess` 的 `waitFor(50L)`、复用线程池、修复 `rpc.go` Keep-Alive；不碰 `IBinder.dump`、`Capture` 并行或 `InitialDelay` | 改动最小，不改 `contract_version` 与 `SettlePolicies` | `ProbeDisplay` 仍需 `~28 ms`、`Capture` 仍串行多扛 `~21 ms` `Foreground`；转场 `act` 因 `post_probe` 变快触发 3→4 帧反弹，收益被吞噬 |
| **R2（选定）R1 + `IBinder.dump` 受控直读 + `Capture` 并行前台 + `InitialDelay` 派发锚点对齐与逻辑调参** | 在 R1 基础上：4 条只读 `dumpsys` 经内部管道直读 `IBinder.dump`（0 字节前失败回退 `runProcess`）；`Capture` 并行抓树与前台；`InitialDelay` 以动作派发完成时刻为锚点，按逻辑一次校准 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit` 默认值 | 同步改动 Java 端与 Go 端；需同步 `docs/architecture.md` 等并递增版本三元组（`0.56.0/45/58`）；需补齐管道溢出/超时/回退与并发取消单测 | 1) 个别 ROM 拒绝 `IBinder.dump` 时自动回退 `runProcess`（仅退回 R1 速度，不报错）；<br>2) `IBinder.dump` 极端卡死时受限于 Binder 线程不能被 Java 强杀，需靠关闭管道读端 + 有界线程池兜底；<br>3) `InitialDelay` 为逻辑推导值，在不同动画速度设备上可能偏紧或偏松，但绝不破坏 `MaxBudget` 宽余与安全判据 |
| **R3 激进全链路重构（含 `IInputManager` 反射、AF_UNIX 长连接复用与取消收敛/刷新树）** | 在 R2 基础上替换 `/system/bin/input`、重构桥协议、放宽收敛与带图刷新契约 | 高兼容风险与契约破坏，需大面积重写测试与文档 | 跨 Android 版本输入注入失效；带图刷新移除破坏图文同刻约束；取消两帧破坏 `scroll not_observed` 与 `loading` 语义 |

**选择理由**：选定 **R2**。实机实验已证明 R1 消除主要量化税、R2-a 与 R2-b 在 Android 16 上稳定可行且再省去高频 `ProbeDisplay` 与 `Foreground` 串行开销，同时选 B 方案顺手解耦 `InitialDelay` 起算基准可消除转场类动作的“提速反弹”。R3 中的 `IInputManager` 反射收益仅 `~10–15 ms` 而风险过高，明确暂缓；仅当未来出现明确高频短手势瓶颈且能证明跨版本稳定时再另案评估。

---

## 4. 判据

### 4.1 `ShizukuUserService.runProcess` 零轮询唤醒判据

1. **退出、失败与溢出均由单一唤醒原语 `CountDownLatch` 驱动**：
   - 启动子进程后，向采用 `SynchronousQueue`（容量 0 直交队列）的有界 `IO_POOL` 提交 `stdoutDrain`、（可选）`stderrDrain` 与阻塞调用无参 `process.waitFor()` 的 `waiter` 任务；
   - `waiter` 正常等到 `process.waitFor()` 返回后置位 `volatile boolean processExited = true` 并调用 `wakeLatch.countDown()`；若 `process.waitFor()` 抛出 `InterruptedException` 或其它 `Throwable`，置位 `volatile boolean waitFailed = true`（不遗留线程中断位）并调用 `wakeLatch.countDown()`；
   - `StreamDrain` 自带 `CountDownLatch done` 用于有界完成等待（不依赖 `Future.cancel(true)`，避免把带中断标记的线程归还线程池）；在写入超限（`total + read > limit`）时置位 `overflow = true` 并立即调用 `wakeLatch.countDown()`；
   - 主线程在循环中依次检查 `overflow`、`waitFailed`、`processExited`、`remaining <= 0`，仅在均未触发时调用 `wakeLatch.await(remaining, TimeUnit.MILLISECONDS)`，彻底消除 50 ms 轮询且杜绝 `waiter` 异常导致的忙等；若主线程捕获 `InterruptedException`，恢复中断位、销毁进程并返回 `RESULT_UNKNOWN`。
2. **线程池拒绝与结果优先级**：
   - 若 `IO_POOL.execute(...)` 抛出 `RejectedExecutionException`，立即销毁已启动进程、取消并回收已提交的 drain、关闭全部流与子进程句柄，返回 `RESULT_UNKNOWN (-2)`，绝不把运行时异常越过 Binder 边界；`ShizukuPrimitive.executeWithPipes` 对 `STREAM_POOL` 拒绝同样捕获 `RejectedExecutionException`，关闭双管道并置 `outcome.error = true`（映射为 `status="unknown"`）；
   - `overflow` 优先于退出码与超时，立即 `destroyProcess(process)` 并返回 `RESULT_OVERFLOW (-3)`；
   - `waitFailed` 立即 `destroyProcess(process)` 并返回 `RESULT_UNKNOWN (-2)`；
   - `remaining <= 0` 且未退出时，立即 `destroyProcess(process)` 并返回调用方指定的 `timeoutResult`（普通命令 `RESULT_UNKNOWN (-2)`，截图 `SCREENSHOT_TIMEOUT_RESULT (-4)`）；
   - 退出后通过 `StreamDrain.awaitDone(2000L)` 等待 drain 结束，并**优先复检 `overflow`**（防止收尾窗口内的溢出被误判为 `RESULT_UNKNOWN`），任一 drain 未结束或失败返回 `RESULT_UNKNOWN`，否则返回合法退出码 `[0, 255]`。
3. **防资源泄漏**：`finally` 始终强制销毁残留进程、取消 drain、关闭全部流与子进程句柄，并在有界时间内回收 drain 任务；池任务退出前不残留线程中断位。

### 4.2 `IBinder.dump` 受控直读与回退判据

1. **严格白名单（定义于纯 Java `ShizukuServiceRules`）**：仅精确匹配以下 4 条命令返回 `BinderDumpSpec(serviceName, args)`，其余一律返回 `null`（直走 `runProcess`）：
   - `"dumpsys display"` → `("display", [])`
   - `"dumpsys SurfaceFlinger --display-id"` → `("SurfaceFlinger", ["--display-id"])`
   - `"dumpsys activity activities"` → `("activity", ["activities"])`
   - `"dumpsys window displays"` → `("window", ["displays"])`
2. **单所有权管道与干净回退门槛（绝不拼接半截输出）**：
   - 记录总截止时刻 `deadline = SystemClock.elapsedRealtime() + timeoutMs`；
   - 在触碰调用方 `stdout`/`stderr` PFD 前先通过 `ServiceManager.getService(serviceName)` 解析 `IBinder`；反射异常或返回 `null` 时，原封不动交回 `runProcess`（传入扣减后的 `remainingMs`）。
   - 创建内部匿名管道 `ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe()`（`pipe[0]` 读端归 `tryRunBinderDump` 拥有；`pipe[1]` 写端一旦提交给 `BINDER_DUMP_POOL` 即移交该任务唯一拥有）：
     - `ByteCountingDrain` 内部使用不接管 FD 所有权的 `FileInputStream(pipe[0].getFileDescriptor())` 与 `FileOutputStream(stdoutPfd.getFileDescriptor())`，限流拷贝至 `stdoutPfd`（上限 `STDOUT_LIMIT` 8 MiB），记录 `bytesWritten`，触发溢出时置 `overflow = true` 并 `wakeLatch.countDown()`，结束时 `done.countDown()`；
     - 先向 `IO_POOL` 提交 `ByteCountingDrain`：若 `IO_POOL` 抛出 `RejectedExecutionException`，关闭 `pipe[0]`、`pipe[1]` 及外部 `stdoutPfd`/`stderrPfd` 并直接返回 `RESULT_UNKNOWN`（不回退到同样依赖 `IO_POOL` 的 `runProcess`）；
     - 再向 `BINDER_DUMP_POOL` 提交 dump 任务（在 `Binder.clearCallingIdentity()` 下执行 `binder.dump(pipe[1].getFileDescriptor(), spec.args)`，**在任务 `finally` 中立即 `closeQuietly(pipe[1])`** 以向 `ByteCountingDrain` 发出 EOF，随后置位 `dumpCompleted`/`dumpFailed` 并 `wakeLatch.countDown()`）：若 `BINDER_DUMP_POOL` 抛出 `RejectedExecutionException`，立即关闭 `pipe[1]` 与 `pipe[0]`、等待 `drain` 退出（0 字节），在不关闭外部 PFD 的前提下以剩余预算 `remainingMs` 回退 `runProcess`。
   - 主线程等待 `wakeLatch` 直至 `overflow`、`dumpCompleted`、`dumpFailed` 或 `remaining <= 0`：
     - 捕获 `InterruptedException` 时恢复中断位，关闭 `pipe[0]` 与外部 PFD（不并发关闭 `pipe[1]`），直接返回 `RESULT_UNKNOWN`（不可回退）；
     - 若 `overflow` → 关闭 `pipe[0]`（触发对端 `EPIPE`）、关闭外部 PFD，返回 `RESULT_OVERFLOW`；
     - 若超时（`remaining <= 0`）→ 关闭 `pipe[0]`、关闭外部 PFD，返回 `RESULT_UNKNOWN`；
     - 若 dump 任务已返回 → 等待 `drain.awaitDone(Math.min(2000L, ...))`：
       1. **优先检查 `drain.overflow`** → 关闭 `pipe[0]` 与外部 PFD，返回 `RESULT_OVERFLOW`；
       2. 若 `!dumpFailed && drainFinished && !drain.failed` → 关闭 `pipe[0]` 与外部 PFD，返回 `0`；
       3. 若 `dumpFailed && drainFinished && !drain.failed && drain.bytesWritten == 0 && !drain.overflow` 且 `remainingMs = deadline - elapsedRealtime() > 0` → 仅关闭 `pipe[0]`（外部 `stdoutPfd`/`stderrPfd` 保持打开且 0 字节），以 `remainingMs` 回退执行 `runProcess(new ProcessBuilder(argv), ...)`；
       4. 其余情况（已写出字节后出错、`drain` 未完成/失败、或预算耗尽）→ 关闭 `pipe[0]` 与外部 PFD，返回 `RESULT_UNKNOWN`。
   - **静默拒权说明**：若部分系统服务（如 `ActivityManagerService`）在拒绝 dump 权限时向管道写出 `"Permission Denial: ..."` 文本后正常返回而非抛 `SecurityException`，该行为与 `/system/bin/dumpsys` 完全等价，属正常透传而不触发 0 字节异常回退。
3. **防线程池耗尽**：`BINDER_DUMP_POOL` 与 `IO_POOL` 隔离，采用容量 0 直交队列（`SynchronousQueue`）、最多 4 条守护线程与默认 `AbortPolicy`，满载即刻拒绝并走 0 字节回退 `runProcess`，避免偶发卡死的系统服务 dump 耗尽普通命令线程池。

### 4.3 `rpc.go` Keep-Alive 复用与 `Capture` 并行读取判据

1. **`withShortTransport` 连接池保留**：
   - 当传入 `client.Transport` 为 `*http.Transport` 且 `base.Proxy == nil` 时，直接复用 `base`（不 `Clone()`），仅浅拷贝 `http.Client` 结构体设置 `Timeout` 与 `CheckRedirect`；
   - 当 `client.Transport == nil` 或 `base.Proxy != nil` 时，保持现有去代理克隆防御逻辑；
   - 每次请求仍受 `ctx` deadline 与 `cloned.Timeout` 双重约束。
2. **`Capture()` 并行 `dumpWindowHierarchy` 与 `Foreground`**：
   - 在参数校验通过后，先检查 `if ctx == nil { return device.Capture{}, errContextEnded }`（防止 `context.WithCancel(nil)` panic），记下共同起点 `started := time.Now()`；
   - 派生 `fgCtx, fgCancel := context.WithCancel(ctx)`（函数退出 `defer fgCancel()`），启动单 goroutine 调用 `d.Foreground(fgCtx, display.ID)` 并向缓冲为 1 的 channel 回传 `(foreground, err)`；
   - 主 goroutine 照常执行 `d.rpc(ctx, "dumpWindowHierarchy", ...)`、`parseHierarchy`、空屏/多窗拼装与虚拟屏 `containsPackage(nodes, d.controlPackage)` 隔离检查；
   - 若上述任一步失败，立即调用 `fgCancel()` 并直接返回原错误（不阻塞等待慢 `Foreground`；`shizuku.Channel` 在 `ctx` 取消时会立即关闭数据 socket 结束该次请求；单测中若桩实现共享非并发安全状态或断言日志，须通过同步桩或取消信号确认并发 `Foreground` 退出后再断言，保证 `go test -race` 清洁）；
   - 若层级读取与隔离检查成功，等待 `<-fgCh` 取得前台证据（`fgErr != nil` 时与现行完全一致，降级为 `unknownForeground("foreground_unreadable")`）；
   - `capture.CapturedAt` 仍固定为共同起点 `started`。

### 4.4 `InitialDelay` 派发锚点对齐与默认参数判据

1. **锚点定义与落点分工**：
   - 在 `workState` 增加非持久化运行字段 `SettleAnchor time.Time`（零值表示未设置）；
   - `commitTextWrite`（[act.go#L2139](../../../internal/engine/act.go#L2139) 附近写入确认后）记录 `work.SettleAnchor = time.Now()`；
   - `Act` 在动作派发确认 `OutcomeExecuted` 后（[act.go#L305-L307](../../../internal/engine/act.go#L305-L307)）写入/覆盖 `work.SettleAnchor = time.Now()`，随后进入 `captureAndPublish`（因此 `text(auto_submit=true)` 完整成功时以提交完成为锚点；若落入 `OutcomePartial` 并走 `deliverTextPartialObservation` 回退 [text_partial.go#L35-L38](../../../internal/engine/text_partial.go#L35-L38)，则沿用 `commitTextWrite` 写入的写完成锚点，自动扣除 `dispatchTextSubmit*` 中已消耗的时间；若 `SettleAnchor.IsZero()` 则回退 `run.started`）；
   - `start`、`open_app`/`app.*` 的 `InitialDelay == 0`，其 `SettleAnchor` 保持零值。
2. **剩余等待与预算会计**：
   - 进入 `settleCapture` 时记 `run.started = time.Now()`；
   - 若 `policy.InitialDelay > 0`：
     - 当 `work != nil && !work.SettleAnchor.IsZero()` 时，`anchor = work.SettleAnchor`；否则回退 `anchor = run.started`（兼容未设置锚点或 `work == nil` 的直接单测调用）；
     - 实际需补等的静默时长为 `waitInit = policy.InitialDelay - run.started.Sub(anchor)`；
     - 若 `waitInit > 0`，执行 `pauseInterruptible(ctx, waitInit)`（受 STOP/取消瞬时中断）；若 `waitInit <= 0`（例如 `post_probe` 已耗满或超过 `InitialDelay`），不再额外等待，立即抓第 1 帧。
   - **预算不变式**：`MaxBudget` 仍从 `run.started` 起算。由于任意时刻 `0 <= waitInit <= policy.InitialDelay`，静态校验 `InitialDelay + (MinSamples-1)*MinDwell < MaxBudget` 与 `>= 1000 ms` 抓帧余量约束严格比实际更保守，永不因锚点对齐导致预算倒挂。
3. **逻辑校准后的默认 `SettlePolicies`**（与既有 `validate()` 及 `TestDefaultSettlePoliciesLeaveCaptureMargin` 全部自洽）：
   - 推导原则：旧实现隐式包含 `~112 ms` 的 `post_probe` 延迟；锚点对齐派发完成时刻后，结合 R1+R2 单帧 `Capture ≈ 58 ms`，将各 `act` 档 `InitialDelay` 设为合理的绝对“派发后首帧等待”：
     - `Act`：`InitialDelay: 200ms`（原 `120ms` + 隐式 `112ms ≈ 232ms`，略收紧避免同页点击多等），`MinDwell: 260ms`（原 `280ms`），`MinSamples: 2, MaxSamples: 4, MaxBudget: 2200ms`（余量 `2200 - 460 = 1740ms >= 1000ms`）。
     - `ActGesture`：`InitialDelay: 500ms`（原 `425ms` + 隐式 `112ms ≈ 537ms`，尽量保持 0.53 三帧位移校准窗口），`MinDwell: 175ms`，`MinSamples: 2, MaxSamples: 4, MaxBudget: 2500ms`（三帧余量 `2500 - (500 + 350) = 1650ms >= 1000ms`）。
     - `ActTextWrite`：`InitialDelay: 80ms`（原 `0ms` + 隐式 `112ms`，避免写后仅 10 ms 抓首帧撞上搜索结果/输入框刷新），`MinDwell: 200ms`，`MinSamples: 2, MaxSamples: 3, MaxBudget: 1400ms`（余量 `1400 - 280 = 1120ms >= 1000ms`）。
     - `ActKeyEdit`：`InitialDelay: 80ms`，`MinDwell: 200ms`，`MinSamples: 2, MaxSamples: 3, MaxBudget: 1400ms`（余量 `1120ms >= 1000ms`）。
     - `AppAction`、`Start`、`OpenApp`：保持现行参数完全不变。

---

## 5. 算法

### 5.1 `ShizukuUserService` 零轮询进程等待与 `IBinder.dump` 快路径

```text
run("command", arg, timeoutMs, stdoutPfd, stderrPfd):
  deadline = elapsedRealtime() + timeoutMs
  if spec := ShizukuServiceRules.resolveBinderDumpSpec(arg); spec != null:
    rc = tryRunBinderDump(spec, deadline, stdoutPfd, stderrPfd)
    if rc != FALLBACK_TO_PROCESS:
      return rc
    // FALLBACK_TO_PROCESS 仅在 0 字节写入外部 stdoutPfd 且外部 PFD 未关闭时返回
    remaining = deadline - elapsedRealtime()
    if remaining <= 0:
      closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
      return RESULT_UNKNOWN
    timeoutMs = (int) remaining
  argv = ShizukuServiceRules.parseCommand(arg, serviceUid)
  return runProcess(new ProcessBuilder(argv), timeoutMs, stdoutPfd, stderrPfd, ...)

tryRunBinderDump(spec, deadline, stdoutPfd, stderrPfd):
  binder = ServiceManager.getService(spec.serviceName)  // 在 clearCallingIdentity 下
  if binder == null 或 反射失败:
    return FALLBACK_TO_PROCESS
  pipe = ParcelFileDescriptor.createPipe()  // pipe[0] 读端归本函数拥有；pipe[1] 写端移交 dump 任务唯一拥有
  drain = new ByteCountingDrain(pipe[0].fd, stdoutPfd.fd, STDOUT_LIMIT, wakeLatch) // 不接管 PFD 关闭
  try:
    IO_POOL.execute(drain)
  catch RejectedExecutionException:
    closeQuietly(pipe[0]); closeQuietly(pipe[1]); closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
    return RESULT_UNKNOWN
  try:
    BINDER_DUMP_POOL.execute(() -> {
      try {
        clearCallingIdentity -> binder.dump(pipe[1].fd, spec.args) -> restoreCallingIdentity
        dumpCompleted = true
      } catch Throwable {
        dumpFailed = true
      } finally {
        closeQuietly(pipe[1])   // 必须立即关闭写端以触发 drain EOF；主流程绝不并发关闭 pipe[1]
        wakeLatch.countDown()
      }
    })
  catch RejectedExecutionException:
    closeQuietly(pipe[1]); closeQuietly(pipe[0]); drain.awaitDone(500ms)
    return FALLBACK_TO_PROCESS  // 0 字节未写，外部 PFD 保持打开

  循环等待 wakeLatch 直至 overflow / dumpCompleted / dumpFailed / remaining <= 0:
    - 捕获 InterruptedException -> 恢复中断位，closeQuietly(pipe[0])，关闭外部 PFD -> return RESULT_UNKNOWN
    - 若 drain.overflow -> closeQuietly(pipe[0])（触发对端 EPIPE），关闭外部 PFD -> return RESULT_OVERFLOW
    - 若 dumpCompleted || dumpFailed -> break
    - remaining = deadline - elapsedRealtime()
    - 若 remaining <= 0 -> closeQuietly(pipe[0])，关闭外部 PFD -> return RESULT_UNKNOWN
    - wakeLatch.await(remaining, MILLISECONDS)

  drainFinished = drain.awaitDone(2000ms)
  if drain.overflow:  // 收尾窗口内发生的溢出仍优先判 RESULT_OVERFLOW
    closeQuietly(pipe[0]); closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
    return RESULT_OVERFLOW
  if !dumpFailed && drainFinished && !drain.failed:
    closeQuietly(pipe[0]); closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
    return 0
  if dumpFailed && drainFinished && !drain.failed && drain.bytesWritten == 0 && (deadline - elapsedRealtime()) > 0:
    closeQuietly(pipe[0])  // 保持外部 PFD 打开且 0 字节，安全回退 runProcess
    return FALLBACK_TO_PROCESS
  closeQuietly(pipe[0]); closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
  return RESULT_UNKNOWN

runProcess(builder, timeoutMs, stdoutPfd, stderrPfd, ...):
  process = builder.start()
  wakeLatch = new CountDownLatch(1)
  try:
    IO_POOL.execute(stdoutDrain)   // overflow 时 countDown，结束时 done.countDown()
    if !discardStderr: IO_POOL.execute(stderrDrain)
    IO_POOL.execute(waiter)        // process.waitFor() -> exited=true; catch -> waitFailed=true; finally countDown()
  catch RejectedExecutionException:
    destroyProcess; cancel drains; close all -> return RESULT_UNKNOWN
  循环直到退出/失败/溢出/超时:
    if overflow   -> destroyProcess -> return RESULT_OVERFLOW
    if waitFailed -> destroyProcess -> return RESULT_UNKNOWN
    if exited     -> break
    remaining = deadline - elapsedRealtime()
    if remaining <= 0 -> destroyProcess -> return timeoutResult
    wakeLatch.await(remaining, MILLISECONDS) // 捕获 InterruptedException -> 恢复中断位、destroyProcess -> return RESULT_UNKNOWN
  等待 stdoutDrain.awaitDone(2000ms) 与 stderrDrain.awaitDone(2000ms)
  if overflow -> return RESULT_OVERFLOW
  if !drainsDone || drainFailed -> return RESULT_UNKNOWN
  返回合法 exitCode 或 RESULT_UNKNOWN
```

### 5.2 `Capture()` 并行与 `settleCapture` 派发锚点时间轴

```text
动作派发结束 (t = 0):
  work.SettleAnchor = now()
  │
  ├─ ProbeDisplay (经 IBinder.dump 约 10ms)
  │
  ├─ settleCapture 进入 (t = t_probe, run.started = now()):
  │    检查 STOP / ctx -> 若撤权：返回 CodeStopped
  │    waitInit = policy.InitialDelay - (run.started - work.SettleAnchor)
  │    if waitInit > 0:
  │      pauseInterruptible(ctx, waitInit)  ──▶ STOP 立即返回 CodeStopped（零发布）
  │    检查 STOP / ctx -> 若撤权：返回 CodeStopped
  │
  ├─ t ≈ max(t_probe, InitialDelay): 抓第 1 帧 Capture:
  │    ├─ goroutine A: d.rpc("dumpWindowHierarchy") + parseHierarchy + control_ui 隔离校验
  │    └─ goroutine B: d.Foreground(fgCtx, display.ID)  // 与 A 并行；A 失败立即 fgCancel()
  │    汇聚 A + B -> frame1 (CapturedAt = t_cap1_start)
  │
  └─ settleUntilStable: 沿用现行 MinDwell / MaxSamples / MaxBudget / 手势三帧证明逻辑
```

异常与边界明确行为：
- **STOP / 会话撤权**：`waitInit`、`ProbeDisplay`、并行 `Capture` 的 `rpc` 与 `Foreground` 均绑定 `work.Ctx`，收到 STOP 立即取消且返回 `CodeStopped`（零发布）。
- **`post_probe` 偶发慢长尾（例如 220 ms > `InitialDelay` 200 ms）**：`waitInit` 为负，归零不补睡，直接开始第 1 帧采样，避免雪上加霜。
- **单测直接调用 `settleCapture` 未设置 `SettleAnchor`**：回退以 `run.started` 为锚点，全额等待 `policy.InitialDelay`，既有 `InitialDelay` 定向单测语义不变。

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/.../shizuku/ShizukuServiceRules.java` | 新增只读白名单 `BinderDumpSpec` 与 `resolveBinderDumpSpec(String)`（精确匹配 4 条高频只读 `dumpsys` 命令） |
| `android-control/.../shizuku/ShizukuUserService.java` | 1) 新增有界 `IO_POOL` 与 `BINDER_DUMP_POOL`；2) `runProcess` 改无参阻塞 `waitFor()` + `CountDownLatch` 零轮询唤醒（含 overflow 立即唤醒）；3) 新增 `tryRunBinderDump` 内部管道限流直读与 0 字节前失败回退 `runProcess` |
| `android-control/.../ShizukuPrimitive.java` | 将每次新建 `shizuku-stream` 线程改为复用有界守护线程池，避免频繁创建销毁线程 |
| `android-control/.../shizuku/ShizukuRulesTest.java` | 补充 `resolveBinderDumpSpec` 白名单正例、未知 `dumpsys` 拒绝、参数变体拒绝等 JVM 单测 |
| `internal/android/rpc.go` | `withShortTransport` 在 `client.Transport` 已是无代理 `*http.Transport` 时直接复用原实例以保持 loopback Keep-Alive |
| `internal/android/device.go` | `Capture()` 中并行发起 `d.Foreground(fgCtx, display.ID)` 与 `d.rpc("dumpWindowHierarchy", ...)`；层级或隔离失败时立即取消 `fgCtx` |
| `internal/android/rpc_test.go` / `transport_test.go` | 新增 Transport 复用（Keep-Alive 连接复用）与 `Capture` 并行、`ctx==nil` 防护、失败取消短路、前台失败降级单测 |
| `internal/engine/engine.go` | `workState` 新增非持久化 `SettleAnchor time.Time` 字段 |
| `internal/engine/act.go` / `text_partial.go` | `commitTextWrite` 写入确认后记录 `work.SettleAnchor`，`Act` 在 `OutcomeExecuted` 后覆盖写入 `work.SettleAnchor`（`OutcomePartial` 沿用写确认锚点） |
| `internal/engine/settle.go` | `settleCapture`（防御 `work != nil`）按 `work.SettleAnchor` 计算剩余 `InitialDelay`；更新 `DefaultSettlePolicies()` 中 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit` 默认值 |
| `internal/engine/settle_test.go` / `settle_tiers_test.go` / `observation_continuity_integration_test.go` | 同步默认策略断言与 `continuationHarness` 夹具（补清零 `ActTextWrite.InitialDelay` 与 `ActKeyEdit.InitialDelay`），新增锚点扣减（含 `post_probe` 已耗完时零额外等待、未设锚点/`work==nil` 回退、STOP 中断）及反向对照用例 |
| `release/versions.json` 及生成产物 | 递增版本三元组 `0.55.0 → 0.56.0`、`44 → 45`、`57 → 58` 并运行 `scripts/generate-version.ps1` |
| `docs/architecture.md` 及版本相关 `docs/`、`README.md` | 同步收敛策略表、派发锚点说明、采集/桥接实现表述与版本/契约号 |

### 6.2 配置与取值

| 策略 | `InitialDelay` | `MinSamples` | `MaxSamples` | `MinDwell` | `MaxBudget` | 抓帧余量 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `Act` | **200ms**（原 120ms） | 2 | 4 | **260ms**（原 280ms） | 2200ms | 1740ms |
| `ActGesture` | **500ms**（原 425ms） | 2 | 4 | 175ms | 2500ms | 1650ms（3 帧） |
| `ActTextWrite` | **80ms**（原 0ms） | 2 | 3 | 200ms | 1400ms | 1120ms |
| `ActKeyEdit` | **80ms**（原 0ms） | 2 | 3 | 200ms | 1400ms | 1120ms |
| `AppAction` | 0ms（不变） | 2 | 5 | 400ms | 2000ms | 1600ms |
| `Start` | 0ms（不变） | 2 | 4 | 300ms | 1500ms | 1200ms |
| `OpenApp` | 0ms（不变） | 2 | 5 | 600ms | 3000ms | 2400ms |

- 所有参数由服务端固定持有，不暴露调用方请求字段；仍通过 `SettlePolicies.Validate()` 与单测 `>= 1000ms` 余量校验。
- Java 侧线程池参数（**三者均强制使用容量 0 的 `SynchronousQueue` + 默认 `AbortPolicy`**，确保 `corePoolSize = 0` 下立即创建线程且满载快速拒绝不死锁）：
  - `ShizukuUserService.IO_POOL`：核心 0、最大 16、空闲回收 30s 的守护线程池（`SynchronousQueue`；拒绝时由 `runProcess`/`tryRunBinderDump` 捕获 `RejectedExecutionException` 并清理返回 `RESULT_UNKNOWN`）；
  - `ShizukuUserService.BINDER_DUMP_POOL`：核心 0、最大 4、空闲回收 30s 的守护线程池（`SynchronousQueue`；拒绝时触发 0 字节回退 `runProcess`，防止偶发卡死 dump 耗尽普通命令线程）；
  - `ShizukuPrimitive.STREAM_POOL`：核心 0、最大 8、空闲回收 30s 的守护线程池（`SynchronousQueue`；拒绝时由 `executeWithPipes` 捕获 `RejectedExecutionException`、关闭双管道并置 `outcome.error = true`）。

### 6.3 日志与可观测性

- **不新增正式日志白名单键**，也不把实验分支的 `latency.exp.*` / `MobileUseLatencyExp` 埋点带入正式构建。
- 现有 `android.capture.done`、`android.foreground.read`、`android.input.done` 与 `settle` 既有日志自动反映提速后的真实毫秒数，无额外日志体积或敏感内容风险。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 1） | 无影响；Android 侧仍只做无状态有界 I/O |
| STOP 不等待（硬约束 2） | 保持并改善：`waitInit` 可中断；`Capture` 并行 `fgCtx` 随 `work.Ctx` 立即取消；`runProcess` 超时/退出唤醒无 50 ms 滞后 |
| 单向消费与条件提交（硬约束 3/4） | 无影响；不触碰 O/P 状态机与提交门禁 |
| 状态锁短小（硬约束 5） | 无影响；所有并发 I/O 与 `SettleAnchor` 等待均在 `e.mu` 外执行 |
| 日志白名单（硬约束 10） | 严格保持；实验打点不入正式源码 |
| 隔离安全（虚拟屏禁控制 UI） | 保持：`Capture` 仍执行 `containsPackage(nodes, d.controlPackage)`，命中立即取消 `fgCtx` 并拒绝发布 |
| 单一版本源（硬约束 13） | 仅修改 `release/versions.json` 并脚本生成全仓常量，核验双清单 |

### 6.5 契约与文档影响

- `/api/*` 与 MCP 14 工具目录（字段、schema、错误码、目录指纹）**零结构变化**。
- 因 `SettlePolicies` 默认值与 `InitialDelay` 起算基准变化，同步更新：
  - `docs/architecture.md`（含第 38 行顶部 Mermaid 图中的 `Contract 44 → 45`、收敛策略表、派发锚点说明与 `Capture` 并行/只读采集表述）；
  - `README.md` 及 `docs/{interface,client,mcp,control-protocol,quickstart,integration,release,runbook}.md` 中涉及版本号 `0.56.0` 与契约号 `45` 的位置；
  - 最终提交前执行第 15 条独立只读文档审计门禁至 `CLEAN`。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- **全工具底层量化税彻底消除**：消除每条 Shizuku 子进程固定 `~51 ms` 轮询尾延迟，`verify`/`observe`/`snap`/`act`/`app`/`start`/`wait_for` 全面受益。
- **高频只读探针与前台查询大幅缩减**：`ProbeDisplay` 与 `Foreground` 避开重复 fork `/system/bin/dumpsys`，且单帧 `Capture` 隐藏 `Foreground` 延迟。
- **收敛首帧与底层探针速度解耦**：消除“底层提速反致转场多抓 1 帧”的反弹效应，同时在 `post_probe` 偶发变慢时不叠加冗余等待。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| `screencap` raw 抓帧本底耗时（约 `135–150 ms`） | 受设备 SurfaceFlinger 帧拷贝与 14 MB RGBA 传输物理带宽限制，不在本提案范围 |
| `dumpWindowHierarchy` 单帧本底耗时（约 `50–55 ms`） | 来自 Android Accessibility 服务遍历与 XML 序列化；本提案不动 `u2.jar` |
| 惯性手势与长页面动画的物理耗时 | `scroll`/`swipe` 滑行物理时间与系统动画时长不可通过传输提速消除，仍受收敛保护约束 |
| `input` 命令残余约 `15–20 ms` 耗时 | 本提案明确暂缓 `IInputManager` 反射注入，保留 `/system/bin/input` 稳定性 |
| 个别厂商 ROM 若禁止 Shell UID 调 `IBinder.dump` | 会自动回退 `runProcess`（仅损失 R2-a 约 `10–18 ms`/次增益，仍保留 R1 全部收益） |

### 7.3 成本

- **内存与线程**：`ShizukuUserService` 与 `ShizukuPrimitive` 常驻空载 0 线程（空闲 30s 回收），活跃期复用少量守护线程（减少频繁创建销毁带来的 GC/调度抖动）；`Capture` 每次额外起 1 个轻量 Go goroutine 并在返回前取消/汇合。
- **额外读取/日志**：零额外设备读取，零额外正式日志。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| `ShizukuRulesTest`：`resolveBinderDumpSpec` 精确匹配 4 条白名单命令，拒绝 `dumpsys activity recents`、多余参数与未知命令 | 4 条命中且 `(service, args)` 精确；其余一律 `null` |
| `internal/android` Keep-Alive 复用单测（`httptest` 统计 TCP 连接数） | 连续多次 `rpcWith` 复用同一连接（连接数 `== 1`）；反向对照：恢复 `base.Clone()` 后连接数变为 `N`，用例必红 |
| `internal/android` `Capture` 并行与短路单测 | `rpc` 与 `Foreground` 并发重叠（用同步屏障证明并行，串行实现必死锁/失败作为反向对照）；`ctx == nil` 返回 `errContextEnded` 不 panic；`rpc` 失败或命中 `controlPackage` 时 `Foreground` 收到取消且立即返回（并在测试同步收口后通过 `-race`）；`Foreground` 失败仍降级为 `unknown` |
| `internal/engine` `SettleAnchor` 扣减单测 | `SettleAnchor` 距今已过 `X` 时仅补等 `InitialDelay - X`；已超 `InitialDelay` 时零额外等待；`SettleAnchor` 为零时全额等待；STOP 仍瞬时中断；反向对照：忽略 `SettleAnchor` 时多等 `X`，用例必红 |
| `internal/engine` `DefaultSettlePolicies` 校验与余量测试 | 全部 7 档通过 `Validate()` 且保留 `>= 1000 ms` 抓帧余量；`ActGesture` 满足 3 帧余量约束 |
| 全量 Go 与 Android 回归 | `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、`go vet ./...`、`linux/arm64` 交叉构建、`scripts/generate-version.ps1 -Check` 全部通过 |

### 8.2 实机/系统级（含发布交付默认范围）

按 `AGENTS.md` 第 19 条完成发布三项默认交付与最小实机闭环（**不设必须过关的耗时门槛，不在实现阶段反复调参**）：

1. **手机单 APK 覆盖安装**：从干净实现提交以 `pwsh` 7 执行 `scripts/build-release.ps1` 与 `scripts/verify-manifest.ps1`，`adb install -r build/release/control.apk` 覆盖安装并确认保留 App 私有数据（原接入密钥与控制同步可用、`/health` 返回 `0.56.0`/`45`、手机 HTTP MCP 正常启动）。
2. **覆盖变更行为的最小实机闭环**：在 OnePlus PKR110 虚拟屏上完成 `start` → `app.open` → `observe`（无图/带图）→ `snap` → `act`（`tap`/`text(auto_submit=false)`/`key DEL`/`key BACK`/`scroll`/`tap+image`）→ `end` 清理至 `can_start=true`，核验无异常退化并如实记录实际墙钟耗时与 `quality` 事实。
3. **Windows 主机探针构建替换与独立验证**：同一源码提交运行 `scripts/build-host-tools.ps1` 与 `-VerifyOnly` 替换 `build/mcp-probe.exe`，经 `adb forward tcp:18881 tcp:18880` 与 `adb forward tcp:18883 tcp:18882` 独立执行 `build/mcp-probe.exe -transport http-remote` 验证手机 HTTP MCP 全流程 `RESULT PASS`。依赖 Agent 宿主的配置与重连留由用户处理。

### 8.3 记录

写入 `maintenance/verification/device-call-latency-reduction-and-settle-anchor.md`，注明实现提交、环境、构建命令、双清单指纹、磁盘替换/独立进程验证/依赖方切换区分与实测真实结果。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| R1 底层去轮询、线程池复用、u2 Keep-Alive | 纳入 |
| R2-a 4 条高频只读 `dumpsys` 走 `IBinder.dump`（含限流与 0 字节前失败回退） | 纳入 |
| R2-b `Capture` 并行执行 `dumpWindowHierarchy` 与 `Foreground` | 纳入 |
| R2-c `IInputManager` 反射注入 | 暂缓，不纳入 |
| 收敛首帧锚点与调参方式 | 对齐动作派发完成时刻并逻辑一次设定默认值；实施阶段不反复实机调参、不设实机耗时过关门槛 |
| 版本三元组 | `0.56.0` / 共同契约 `45` / Android `versionCode=58` |

### 9.2 未决

无阻断性未决项（待用户确认本提案后即可进入实施）。

---

## 10. 实施顺序

1. **Java 侧白名单与 `ShizukuUserService` / `ShizukuPrimitive` 改造**（可与步骤 2 并行）：更新 `ShizukuServiceRules`、`ShizukuUserService`、`ShizukuPrimitive` 并补齐 `ShizukuRulesTest`；运行 `android-control/test.ps1`。
2. **Go `internal/android` 改造**（可与步骤 1 并行）：更新 `rpc.go` Keep-Alive 复用与 `device.go` 并行 `Capture`，补齐单测与反向对照。
3. **Go `internal/engine` 收敛锚点与默认参数更新**：更新 `engine.go`、`act.go`、`text_partial.go`、`settle.go` 与定向单测。
4. **版本源与正式文档同步**：更新 `release/versions.json` 运行 `scripts/generate-version.ps1`，同步 `docs/` 与 `README.md`。
5. **集中全量验证与文档审计**：主代理亲自执行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、`go vet` 与 `linux/arm64` 交叉编译；交独立只读文档审计 subagent 审阅至 `CLEAN`。
6. **提交实现、构建发布交付与实机闭环**：提交实现代码，构建并核验手机 APK 与主机探针清单，完成手机覆盖安装、最小实机闭环与独立探针验证。
7. **归档提案与验证记录**：补写验证记录与提案 §11，将提案移入 `maintenance/proposals/implemented/` 并重写相对链接后提交归档。

---

## 11. 实现结果

实现提交：`7a06af31199bf876a36583fb4b11f273c7e20752`。实现与验证记录：[device-call-latency-reduction-and-settle-anchor.md](../../verification/device-call-latency-reduction-and-settle-anchor.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 4 条高频只读 `dumpsys` 精确白名单 | `android-control/.../shizuku/ShizukuServiceRules.java`（`BinderDumpSpec`、`resolveBinderDumpSpec`）与 `ShizukuRulesTest.java` |
| `runProcess` 阻塞 `waitFor()` + `CountDownLatch` 零轮询与有界 `SynchronousQueue` 线程池 | `android-control/.../shizuku/ShizukuUserService.java`（`IO_POOL`、`BINDER_DUMP_POOL`、`ProcessWaiter`、`StreamDrain`） |
| `tryRunBinderDump` 单所有权内部管限流直读与 0 字节前剩余预算回退 | `android-control/.../shizuku/ShizukuUserService.java`（`tryRunBinderDump`、`ByteCountingDrain`、`BinderDumpTask`） |
| `ShizukuPrimitive` 守护线程池化与 `RejectedExecutionException` 防护 | `android-control/.../ShizukuPrimitive.java`（`STREAM_POOL`、`executeWithPipes`） |
| `withShortTransport` 复用无代理 `*http.Transport` 保持 Keep-Alive | `internal/android/rpc.go`、`internal/android/rpc_test.go` |
| `Capture()` `ctx == nil` 防护、并发 `Foreground` 与取消短路 | `internal/android/device.go`、`internal/android/transport_test.go` |
| `workState.SettleAnchor` 派发锚点对齐与 4 档 `act` 默认值逻辑校准 | `internal/engine/{engine.go,act.go,settle.go,settle_test.go,settle_tiers_test.go,observation_continuity_integration_test.go}` |
| 版本源 `0.56.0` / 契约 `45` / `versionCode=58` 与正式文档同步 | `release/versions.json`、生成常量、`README.md` 与 `docs/*.md`（独立只读文档审计 `CLEAN`） |
| 发布三项默认交付（APK 覆盖安装、最小实机闭环、Windows 探针独立验证） | `build/release/control.apk`、`build/mcp-probe.exe`、双清单 `PASS`、OnePlus PKR110 实测与探针 `RESULT PASS` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| `internal/engine/text_partial.go` 改动 | 无需改动：`commitTextWrite` 在 `internal/engine/act.go` 写确认后即锚定 `work.SettleAnchor`，`OutcomePartial` 进入 `deliverTextPartialObservation` 自动沿用该锚点，已由 `TestSettleAnchorPartialKeepsWriteAnchor` 实测覆盖 |
| `go test -race` | 本机 Windows 环境未安装 `gcc`（CGO 不可用），未能在本机运行 `-race`；代码经独立只读审查确认并发取消与测试收口安全，标准全量测试（引擎 866 项、非引擎 17 包、Android 18 JVM + 75 Web）均通过 |
| 极端 `IBinder.dump` 卡死/满载回退真机注入 | 未在真机人工构造系统服务卡死或 ROM 拒权；相关逻辑由白名单单测与独立代码审查核验 |

---

## 附：本提案不改变的事项

- 不改变 `/api/*` 请求/响应字段、错误码、`error.details` 键与 MCP 14 工具目录结构；
- 不改变 `IInputManager` / `/system/bin/input` 输入注入路径；
- 不改变 AF_UNIX 桥 `MU04C`/`MU04D` 帧协议、单次数据连接与代次鉴权语义；
- 不改变 `u2.jar` 固定制品与其 SHA-256；
- 不改变 `act` 前置重验策略、Attempt 1 重锚、手势三帧位移算法、`sampleDigestOf`、`ImageMaxSpan` 与带图刷新树机制；
- 不改变 `AppAction`、`Start`、`OpenApp` 的收敛参数，也不改变 `observe`/`snap`/`watch`/`shell` 的无收敛语义；
- 不把实验分支的异步打点埋点带入正式日志或正式构建。
