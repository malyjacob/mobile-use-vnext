# 提案：按屏层级抓取、按键轻重验、并行图像编码、控制同步唤醒与系统命令直调

状态：已实现（实现提交 `dbb1998045ea78f0e8802c634b7e70a8a5440ee4`，2026-12-09）。
实现与验证记录：`../../../maintenance/verification/display-scoped-hierarchy-sync-wake-and-binder-commands.md`（[链接](../../../maintenance/verification/display-scoped-hierarchy-sync-wake-and-binder-commands.md)）。
基线提交：`d2e3fd1b77335962794586a75ff0b568f0eeb768`（分支 `master`，`2026-12-09`）。
适用范围：全部经由层级抓取（`start`、`observe`、`act`、`app`、`wait_for`）、`act(key)` 前置重验、带图观察（`observe(image=true)`、`act(image=true)`）、虚拟屏 `start` 控制同步与 `wm`/`am`/`cmd package`/`getprop`/`boot_id`/`dumpsys activity recents` 路径的工具调用；不改变外层 `/api/*` 请求响应字段、错误码、14 工具目录、账本 v5 结构及 `snap`/`watch`/`shell`/`inspect`/`status`/`keepalive`/`notify`/`end` 的核心语义。
影响范围：`release/versions.json` 及版本生成脚本产物、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/{ShizukuHierarchyDumper.java,ShizukuHierarchyXml.java,ShizukuU2Main.java,ShizukuServiceRules.java,ShizukuBinderCommandRunner.java,ShizukuUserService.java}`、`android-control/app/src/main/java/com/mobileuse/vnext/{ControlApplication.java,ControlService.java,AppShizukuBridge.java,SelfDeployShizuku.java,DisplaySyncWakeScheduler.java}`、`android-control/app/src/test/java/com/mobileuse/vnext/...`、`android-control/test.ps1`、`internal/android/{rpc.go,device.go,execution.go,shizuku.go,rpc_test.go,transport_test.go,shizuku_test.go}`、`internal/engine/{act.go,capture.go,openapp.go,settle.go,start.go}` 及对应单测、`README.md`、`docs/{architecture.md,interface.md,control-protocol.md,release.md,runbook.md,benchmark.md}`、`maintenance/verification/` 与发布产物。
契约（`/api/*` 字段与 `contract_version`）：不改变 `/api/*` 请求/响应字段、错误码、`error.details` 键、14 工具目录、控制同步 JSON 字段或账本 v5 结构；因调整默认 `SettlePolicies`（新增虚拟屏 `StartVirtual` 档位并校准 `OpenApp` 默认值与 `SettleAnchor`），沿用 0.56.0 先例，在 [单一版本源](../../../release/versions.json) 同步递增共同 `contract_version`（`47 → 48`）、`release_version`（`0.62.0 → 0.63.0`）与 `android_version_code`（`64 → 65`）。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，须按当时的 `HEAD` 重新核对（重点：`ShizukuHierarchyDumper.java`、`ShizukuHierarchyXml.java`、`ShizukuU2Main.java`、`ShizukuServiceRules.java`、`ShizukuUserService.java`、`ControlService.java`、`AppShizukuBridge.java`、`SelfDeployShizuku.java`、`internal/android/{rpc.go,device.go,execution.go,shizuku.go}`、`internal/engine/{act.go,capture.go,openapp.go,settle.go,start.go}`）。

---

## 0. 摘要

0.56.0 与 0.62.0 已将输入派发压至 `~2.5–3.3 ms`、活跃期 UI 账本写盘压至 `0 ms`、外层 HTTP/MCP 转发压至 `~3–9 ms`，但在 Redmi `24117RK2CC`（Android 16）实机摸底表明，高频热路径与启动/开应用仍存在六类结构性时间损耗：（1）层级抓树全屏无差别遍历且对每个节点执行 `node.getWindow()` Binder IPC，并经 JSON-RPC 转义大 XML，导致空虚拟屏 `observe(full)` 也要 `131.7 ms`、设置页达 `369.7 ms`；（2）`act(key)` 前置重验仅用 `ProbeDisplay + Foreground`，却每次白抓一整帧树；（3）带图观察在读完原图后串行等待核验与刷新树，最后才做 `~33 ms` 纯 CPU 编码；（4）`start`（稳态 `2.64–3.04 s`）受 `ControlService` 1 秒固定轮询及完成回执不即时回推拖累，白等两拍 `~1.0–1.5 s`；（5）`wm`/`am`/`cmd package`/`dumpsys activity recents`/`boot_id`/`getprop` 与每次 `start` 重复 `VerifyReceiptCapability` 仍大量 fork 子进程（单次 `30–57 ms`）；（6）虚拟屏空屏 `start` 强跑 `300 ms` 静默，且 `app.open` 未对齐 `SettleAnchor`、`InitialDelay=0, MinDwell=600ms` 易撞入场帧导致 3–4 帧反弹（`1.97–2.38 s`）。

本提案选定 **R3（热路径 1A/1B/1C + 启动/应用生命周期 2A/2B/2C 合并交付）**：不改 `/api/*` 与控制同步协议字段、不改固定制品 `u2.jar`、不破坏 STOP/单车道/防重放/事实分层不变式，一次性消除上述跨层固定损耗；**明确不做** `boxResampleSource` 多线程并发（真机已证伪）、`/system/bin/screencap` 底层替换、`/v1/control/sync` 服务端长轮询、以及批量/连击动作协议。

---

## 1. 问题

### 1.1 现象与代价

2026-12-09 在真机 Redmi `24117RK2CC`（Android 16 / SDK 36，Override `1080×2400`，`0.62.0` / 契约 `47`，虚拟屏模式）上进行端到端与底层分段实测，结果如下：

1. **端到端 `/api/*` 墙钟基线（虚拟屏）**：
   - `start`（4 轮）：首轮冷启 `7747.9 ms`（`quality=unknown/samples=1/budget`），稳态第 2–4 轮 `2644.4 / 2766.0 / 3036.9 ms`（`p50=2766.0 ms`，`samples=2, stable`）；`end` `p50=6.2 ms`。
   - `observe(full)`：**空虚拟屏（0 个窗口）`p50=131.7 ms`**（`min=113.4, max=165.4`）；轻页 `com.mobileuse.probe` `p50=216.8 ms`；重页 `com.android.settings` `p50=369.7 ms`（`max=486.1`）。
   - `act(key DPAD_RIGHT)`：空虚拟屏 `p50=564.0 ms`；`probe` `p50=646.5 ms`；**设置页 `p50=1099.5 ms`**（`3 × ~370 ms`，前重验 1 帧 + 后置 2 帧）。
   - 带图链路：`snap` 空屏 `p50=386.1 ms` / 设置页 `p50=457.0 ms`（裸 `/system/bin/screencap -d <sfid>` 占 `247–276 ms`）；`observe(image=true)` 空屏 `p50=519.3 ms` / 设置页 `p50=761.4 ms`；`act(key DPAD_RIGHT, image=true)` 设置页 `p50=1917.4 ms`。
   - `app.open`：`com.android.settings` 冷启 `1973.8 ms`（`samples=2`）、复用 `1259.4 ms`（`samples=2`）；`com.mobileuse.probe` 冷启 **`2384.1 ms`（`samples=4`，撞入场帧反弹）**、复用 `1087.5 ms`（`samples=2`）。
2. **底层微基准（同机 UID 2000 / arm64，`n=10`）**：
   - `/system/bin/am`（非 `instrument`）与 `/system/bin/wm` 均为 2 行 shell 脚本（`cmd activity "$@"` / `cmd window "$@"`），每次触发 `sh` + `cmd` 双进程启动：
     - `wm size`：子进程 `p50=57.31 ms` vs `IBinder.shellCommand("window", "size")` **`0.94 ms`**（**61×**，50 B SHA-256 一致）；
     - `wm density`：子进程 `p50=48.69 ms` vs `IBinder.shellCommand("window", "density")` **`1.35 ms`**（**36×**，44 B SHA-256 一致）；
     - `am stack list`：子进程 `p50=50.85 ms` vs `IBinder.shellCommand("activity", "stack", "list")` **`2.63 ms`**（**19×**，4939 B SHA-256 一致）；
     - `cmd package resolve-activity`：子进程 `p50=32.37 ms` vs `IBinder.shellCommand("package", ...)` **`2.12 ms`**（**15×**，110 B SHA-256 一致）；
     - `dumpsys activity recents`：子进程 `p50=31.16 ms` vs `IBinder.dump("activity", "recents")` **`2.68 ms`**（**12×**，12511 B SHA-256 一致）；
     - `cat /proc/sys/kernel/random/boot_id`：子进程 `p50=21.66 ms` vs Java `Files.readAllBytes` **`0.10 ms`**（**217×**，37 B SHA-256 一致）；
     - `getprop ro.serialno`：子进程 `21–48 ms`（`n=5`）；`sh -c 'exit 0'`：`p50=16.92 ms`（`VerifyReceiptCapability` 每次 `start` 串行 2 次 ≈ `34 ms`）。
   - Go arm64 图像编码（`1080×2400 → 461×1024`，`q=80`，`n=10`）：
     - `boxResample` 1 线程 `p50=12.63 ms`、**2 线程 `21.89 ms`（变慢）**、**4 线程 `13.08 ms`（无收益）**、8 线程 `5.55 ms`；
     - `jpeg.Encode` `p50=20.59 ms`；`base64.Encode` `0.21 ms`；编码总计 `~33.4 ms`。

### 1.2 证据链

1. **1A 层级抓取全屏遍历、每节点 `getWindow()` 与短连接线程开销**：
   - [ShizukuHierarchyDumper.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L96-L134)：`dumpWindowHierarchy` 无 `targetDisplayId` 参数，每次既调 `automation.getRootInActiveWindow()`，又遍历 `automation.getWindowsOnAllDisplays()` 全部屏幕，将主屏、scrcpy 屏与虚拟屏所有窗口全部转成 XML。
   - [ShizukuHierarchyDumper.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java#L200-L215)：`AndroidNodeAdapter.attributes` 对树上**每个节点**执行 `node.getWindow()`、`window.getDisplayId()`、`window.getBoundsInScreen(rect)` 与 `window.recycle()`，未复用已知窗口元数据。
   - [internal/android/device.go](../../../internal/android/device.go#L619-L628) 与 [internal/android/hierarchy.go](../../../internal/android/hierarchy.go#L84-L120)：Go 经 JSON-RPC 取回大 XML 字符串（含 Jackson JSON 转义与 Go JSON 解码），全量 XML 解析为 `xmlElement` 后再按 `targetDisplay` 丢弃全部非目标屏节点。
   - [ShizukuU2Main.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L407-L421) 与 [L643-L653](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java#L643-L653)：HTTP 服务端每次 `accept()` 新建一条 `Thread("mu04-http-client")`，单次响应写死 `Connection: close` 并立即关闭 socket，使 0.56.0 在 Go 侧保留的 `http.Transport` Keep-Alive 连接池无法真正复用连接。
2. **1B `act(key)` 前置重验冗余抓树**：
   - [internal/engine/act.go](../../../internal/engine/act.go#L513-L525) 与 [L772-L793](../../../internal/engine/act.go#L772-L793)：`key` 操作的 `point == nil`、`operation.Target == nil`；`revalidateActTarget` 经 `captureForActRevalidation`（[L610-L642](../../../internal/engine/act.go#L610-L642)）完整跑完 `ProbeDisplay` + `e.dev.Capture`（全量 `dumpWindowHierarchy`），实际只检查了 `foregroundMatches(obs.Foreground, capture.Foreground)`（L780）即返回 `capture, nil, 0, nil`；[dispatchAct](../../../internal/engine/act.go#L1958-L2015) 派发 `key` 亦不读取 `fresh` 节点树。
3. **1C 带图链路编码与核验/刷新树串行**：
   - [internal/engine/capture.go](../../../internal/engine/capture.go#L208-L250) 与 [L1238-L1283](../../../internal/engine/capture.go#L1238-L1283)：`readImageForAcquisition` 先串行执行 `readImage` + `verifyImageTarget`，再串行执行 `captureSettledTree`/`captureTree`，直到 L244 才调用纯 CPU 的 `e.encodeImage(attempt, session)`。
4. **2A `start` 控制同步双拍空等与 `waitDisplayExists` 固定步长**：
   - [ControlService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L156-L167)：`tick` 固定每 `1000 ms` 调度一次 `sendSync()`。
   - [internal/engine/start.go](../../../internal/engine/start.go#L168-L185) 与 [L330-L378](../../../internal/engine/start.go#L330-L378)：`start` 调用 `PrepareShizukuDisplay` 经 [AppShizukuBridge.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L349-L388) 与 [SelfDeployShizuku.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/SelfDeployShizuku.java#L199-L242) 在控制 App 进程内准备 helper 后将 `command.Ready = true`，但未唤醒 `ControlService` 立即拉取，平均白等 `~500 ms`（最坏 `1000 ms`）。
   - [ControlService.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L1003-L1020) 与 [L956-L959](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L956-L959)：`finishDisplayCommand` 写完 `pendingResults` 后只调 `publishState()`；`execute` 同步异常写完 `pendingResults` 并记日志后交回 `finishSync`（[L618-L627](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L618-L627)）发 `publishState()`；两处均**不触发即时 `sendSync()`**，导致 `waitForDisplay` 再白等第二拍 `~500–1000 ms`。
   - [internal/engine/capture.go](../../../internal/engine/capture.go#L29-L52)：`waitDisplayExists` 首次未命中后固定休眠 `150 ms`。
5. **2B 系统命令子进程与 `start` 重复能力自检**：
   - [ShizukuServiceRules.java](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L82-L103)、[L380-L394](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L380-L394)、[L546-L603](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java#L546-L603)：`wm size`/`wm density`、`am stack list`、`cmd package resolve-activity`、`am start -W`/`am task focus`/`am stack remove`/`am display move-stack`、`dumpsys activity recents`、`cat /proc/sys/kernel/random/boot_id` 与 4 条固定 `getprop` 全部落入 [ShizukuUserService.java#L258](../../../android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java#L258) 的 `runProcess`。
   - [internal/android/execution.go](../../../internal/android/execution.go#L22-L28) 与 [internal/android/shizuku.go](../../../internal/android/shizuku.go#L653-L683)：`ExecutionIdentity` 每次 `start` 都无条件调用 `VerifyReceiptCapability`，即使当前 Shizuku 代次 `session.capability()` 已为 `true`（`Prepare` 时已验证；`RunReceipted` 遇 `DispatchUnknown`/`shizukuStatusUnknown` 以及 `readExecutionToken` 遇非终止/非零退出/格式非法均会清零当前代次 `capability`）。
6. **2C `Start`（虚拟屏）与 `OpenApp` 默认收敛策略**：
   - [internal/engine/settle.go](../../../internal/engine/settle.go#L88-L89)：`Start` 统一采用 `MinDwell: 300ms`，新建空虚拟屏无任务窗口仍需空等 300 ms；`OpenApp` 采用 `InitialDelay: 0, MinDwell: 600ms`，且 [internal/engine/openapp.go](../../../internal/engine/openapp.go#L339)、[L379](../../../internal/engine/openapp.go#L379)、[L729](../../../internal/engine/openapp.go#L729)、[L766](../../../internal/engine/openapp.go#L766) 在派发确认后均未写入 `work.SettleAnchor`，导致 `am start -W` 返回后立即抓第 1 帧易撞入场动画，随后再按 `600 ms` 步长补抓 2–3 帧。

### 1.3 为什么直觉会出错

1. **直觉陷阱 1：“给 `boxResampleSource` 开 2–4 个 goroutine 多核并发缩图一定更快”**。
   真机 arm64 实测证伪：`1080×2400 → 461×1024` 单线程仅 `12.63 ms`，2 线程因大小核调度与缓存争用反而退化至 **`21.89 ms`**，4 线程 `13.08 ms` 零收益；8 线程仅省 `7 ms` 却唤醒全核。真正零风险的收益是将整段 `~33 ms` `encodeImage` 放到后台与 `verifyImageTarget` + 刷新树并行重叠。
2. **直觉陷阱 2：“在 Go 侧把 `ProbeDisplay` 两条 `dumpsys` 并行发出就能减半探针耗时”**。
   核对 [AppShizukuBridge.java#L91-L99](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L91-L99) 与 [internal/android/shizuku/listener.go#L400](../../../internal/android/shizuku/listener.go#L400)：Shizuku 桥严格单车道串行，两条 Shizuku 命令并行只会在桥口排队，且两条 `IBinder.dump` 合计已仅 `~6–10 ms`，毫无并行收益。
3. **直觉陷阱 3：“把 `/v1/control/sync` 改成 1 秒服务端长轮询即可消除 `start` 空等”**。
   危险：`ControlService` 是单槽 `syncInFlight`（[ControlService.java#L513](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L513)）且按响应时刻刷新 `lastSyncElapsedMs`；服务端挂住 1 秒会阻塞期间产生的 `displayLost` 与 `finishDisplayCommand` 上报并扰动 `STALE_AFTER_MS` 失鲜判断。复用同进程已有的 `PrepareShizukuDisplay` 唤醒 + 完成即时回推可零协议风险实现同等即时性。
4. **直觉陷阱 4：“在 `AppShizukuBridge` 刚调用完 `prepareDisplay` 就立刻触发 `ControlService.sendSync()`”**。
   竞态隐患：若在 `writeReply`（[AppShizukuBridge.java#L379](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L379)、[L436-L481](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L436-L481)）将 `prepare_display` 的 `ok` 回复写回并 `flush()` 给 Go 之前就唤醒 `ControlService`，同步请求必然早于 Go 置位 `command.Ready = true`，导致空跑一拍。必须在 `writeReply` 完成并返回之后再触发唤醒，并配以有界的极短跟拍（`25 ms / 75 ms`）兜底调度时序差；同时 `finishSync` 必须等响应命令全部处理完再清 `syncInFlight` 并排空 `syncRequested`，`onDisplayLost` 须通过 `main.post` 延后到 `VirtualDisplayHost.retire()` 完成之后再发同步。
5. **直觉陷阱 5：“`IBinder.shellCommand` 只要扩展到 `am` 就能和 `dumpsys` 一样在失败时统一回退 `runProcess`”**。
   危险：`am start -W`、`am task focus`、`am stack remove`、`am display move-stack` 是**有副作用的写操作**；一旦跨过 `shellCommand.invoke(...)` 边界进入远程执行，哪怕 `stdout` 仍是 0 字节，也**绝不能回退**子进程，否则可能二次启动/二次删任务；只有明确标记 `mutating == false` 的只读命令才允许在 `0` 字节写出前异常回退。
6. **直觉陷阱 6：“`ShizukuHierarchyDumper` 只取目标屏后不用回收其他屏的 `AccessibilityWindowInfo`”**。
   资源泄漏：`UiAutomation.getWindowsOnAllDisplays()` 一次性分配了所有屏幕的 `AccessibilityWindowInfo` 实例；即使只遍历 `displays.get(targetDisplayId)` 的树，仍必须在 `finally` 遍历并 `recycle()` 整个 `SparseArray` 的全部窗口对象。

---

## 2. 目标与非目标

### 目标

1. **1A 按屏层级抓取与 `ShizukuU2Main` 复用**：
   - `ShizukuHierarchyDumper` 增加帧内 `windowId` 元数据缓存，消除每节点 `node.getWindow()`；
   - `ShizukuU2Main` 新增受控 `GET /hierarchy` 按 `targetDisplayId` 抓取并直出原始 UTF-8 XML（保留 `/jsonrpc/0` 完全兼容），并切换为有界守护线程池 + HTTP/1.1 Keep-Alive；
   - Go 侧 `Device.Capture` 优先走 `/hierarchy`，仅在 `404` 时透明回退 `/jsonrpc/0` 兼容既有测试桩。
2. **1B `act(key)` 前置轻重验**：
   - 仅对 `operation.Type == "key"` 改为默认只跑 `ProbeDisplay + Foreground`（加虚拟屏前台包隔离检查），正常路径 `0` 次 `dumpWindowHierarchy`；仅当前台不匹配需交付拒绝证据时才补抓一帧 `Capture`。
3. **1C 带图链路编码与 I/O 并行**：
   - `observe(image=true)` 与 `act(image=true)` 读完原图后由纯 CPU 后台 goroutine 执行 `encodeImage`，与 `verifyImageTarget` 和刷新树并行；STOP/早退绝不阻塞等待编码完成，无数据竞争。
4. **2A `start` 控制同步即时唤醒与回推**：
   - `ControlService` 增加防重入合并位 `syncRequested`，在 `finishDisplayCommand`、`execute` 同步异常与 `onDisplayLost` 时立刻回推同步；
   - `AppShizukuBridge` 在 `prepare_display` 写完 `ok` 回复后通过同进程回调触发 `ControlService` 唤醒同步（带 `[25ms, 75ms]` 有界跟拍）；
   - `waitDisplayExists` 轮询改为 `[40ms, 80ms, 150ms]` 渐进步长。
5. **2B `ShizukuUserService` 进程内直调扩展与同代次自检复用**：
   - 新增带 stdout/stderr 有界管道的 `BinderShellCommand` 执行器，覆盖只读 `wm size`/`wm density`/`am stack list`/`cmd package resolve-activity`（0 字节前可回退）与写操作 `am start -W`/`am task focus`/`am stack remove`/`am display move-stack`（严格仅未跨远程边界前可回退）；
   - `dumpsys activity recents` 并入 `BinderDump`；`cat /proc/sys/kernel/random/boot_id` 进程内有界直读；4 条固定 `getprop` 经 `SystemProperties.get` 非空直读（空值或异常回退 `runProcess`）；
   - `ExecutionIdentity` 在当前 Shizuku 代次已验证（`session.capability() == true`）时跳过重复 `VerifyReceiptCapability`，保持显式 `VerifyReceiptCapability` 语义不变且 `unknown`/异常仍强制重验。
6. **2C `Start`（虚拟屏）与 `OpenApp` 收敛校准**：
   - 新增 `SettlePolicies.StartVirtual` 默认 `{MinSamples: 2, MaxSamples: 4, MinDwell: 100ms, MaxBudget: 1500ms}`（主屏 `Start` 维持 `300ms`，未配置 `StartVirtual` 时回退 `Start`）；
   - `app.open` 在 `LaunchApp`/`FocusTask` 完成点写入 `work.SettleAnchor`，`OpenApp` 默认校准为 `{MinSamples: 2, MaxSamples: 5, InitialDelay: 150ms, MinDwell: 300ms, MaxBudget: 3000ms}`；
   - 同步递增版本三元组（`0.62.0 → 0.63.0`、`contract_version 47 → 48`、`android_version_code 64 → 65`）。

### 非目标

1. **不做 `boxResampleSource` 多线程并发**（真机 arm64 已证伪）。
2. **不替换 `/system/bin/screencap -d <sfid>` 抓帧底层**（不引入虚拟屏 `ImageReader`/渲染管线截帧替代 `screencap`）。
3. **不修改 `third_party/uiautomator/u2.jar` 固定制品**，也不修改 `ShizukuHierarchyDumper` 中的 `waitForIdle()` 调用。
4. **不修改 `/v1/control/sync` HTTP 请求/响应 JSON 结构、不做服务端长轮询**，不修改 STOP 独立通道。
5. **不修改 AF_UNIX 桥协议（`MU04C`/`MU04D`）的单车道模型**与 `IShizukuUserService.aidl` 接口签名。
6. **不修改 `SetTextOnDisplay` 前的 `CheckShizukuPermission` 安全校验**，不放宽 `tap`/`long_press`/`text`/`swipe`/`scroll` 的完整树重验，不引入批量/连击动作协议。

---

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 保持现行全屏抓树、每节点 `getWindow()`、`act(key)` 全量抓树、串行编码、1s 固定同步、`am`/`wm` 子进程与旧 `Start`/`OpenApp` 参数 | 零改动 | 空虚拟屏 `observe` 持续 `~132 ms`、设置页 `act(key)` 持续 `~1.1 s`、`start` 持续 `~2.8 s`、`app.open` 持续 `~1.1–2.4 s` |
| **R2 仅做零契约风险子集（1A + 1C + 2A + 2B 只读）** | 不改 `act(key)` 重验、不把写操作 `am` 纳入 `IBinder.shellCommand`、不改 `StartVirtual`/`OpenApp` 默认收敛参数（`contract_version` 维持 `47`） | 改动较小、不升契约版本 | 设置页 `act(key)` 仍多抓 1 帧（多 `~80–150 ms`）；`app.open` 冷启/复用仍被 `InitialDelay=0, MinDwell=600ms` 拖住 `400–800 ms`；虚拟屏 `start` 空屏仍多等 `200 ms`；后续还需二次发版升契约 |
| **R3（选定）1A/1B/1C + 2A/2B/2C 合并交付** | 在零改动 `/api/*` 字段与控制同步协议前提下，一次完成按屏抓树 + `getWindow` 缓存 + Keep-Alive、`act(key)` 轻重验、并行编码、控制同步唤醒回推、只读/受控写 `IBinder.shellCommand` 扩展、`ExecutionIdentity` 同代次复用，以及 `StartVirtual`/`OpenApp` 收敛校准 | 跨 Go 引擎、Android 适配层与控制 App 多文件同步改动；共同 `contract_version` 升至 `48`（一次覆盖安装即可同步）；需补齐管道/回退/竞态/唤醒/收敛单测 | 1) 个别 ROM 拒绝某服务的 `IBinder.shellCommand` 或 `SystemProperties` 时：只读双流零写入前、写操作确定未入远端事务的本地前拒自动回退 `runProcess`（退回现行速度，不报错）；写操作进入远端事务后的异常严格按 `RESULT_UNKNOWN` 结算不回退；<br>2) `act(key)` 派发前不扫节点树，仅靠 `Foreground` 拦虚拟屏控制端前台（非前台悬浮层延后至后置观察拦截）；<br>3) `OpenApp` `InitialDelay: 150ms / MinDwell: 300ms` 为逻辑推导值，对极慢动态加载页仍依赖 `MaxSamples=5 / MaxBudget=3s` 兜底；<br>4) Keep-Alive 连接遇服务端空闲回收产生偶发 `EOF`，由 Go `http.Transport` 按标准语义透明重连；本机已认证慢读端可能占住连接槽直至对端关闭（见 §4.1 明确取舍） |

**选择理由**：选定 **R3**。真机数据已证明 1A–1C 与 2A–2C 各自占据可观且不重叠的时间块（合计可将 `start` 从 `~2.8 s` 压至亚秒级、`app.open` 从 `~1.1–2.4 s` 压半、重页 `act(key)` 压半、带图观察隐藏编码耗时）。R2 留下的 `act(key)` 重验与 `OpenApp`/`StartVirtual` 尾巴过大且会导致再次升契约与重复发版测试，合并一次交付性价比最高。至于 `screencap` 底层替换与批量动作协议，待本轮落地后结合新的端到端实测再决定是否另案评估。

---

## 4. 判据

### 4.1 1A：按屏层级抓取、帧内窗口缓存与 `ShizukuU2Main` Keep-Alive

1. **帧内 `windowId` 缓存与按屏窗口筛选（`ShizukuHierarchyDumper` / `ShizukuHierarchyXml`）**：
   - 新增内部不可变元数据 `WindowMeta(int displayId, int[] windowBounds)`；每次调用 `dumpWindowHierarchyForDisplay(boolean compressed, int maxDepth, Integer targetDisplayId)` 仅在调用栈内创建局部 `SparseArray<WindowMeta> windowCache`（绝不跨帧缓存，避免窗口移动/缩放陈旧）；
   - **统一顺序、活跃根归属与缺失判据（SDK ≥ 30 且 `targetDisplayId != null`）**：
     - 先调用 `displays = automation.getWindowsOnAllDisplays()`；**若 `displays == null`，直接抛出 `IllegalStateException("windows unavailable")`（绝不伪造成合法空屏）**；仅当 `displays != null` 而 `displays.get(targetDisplayId)` 为 `null` 或空且无归属目标屏的活跃根时，才合法输出空 `<hierarchy rotation="..."></hierarchy>`（由 Go 合成空屏根）；
     - 保持既有根顺序（先活跃根、后窗口列表，经 `LinkedHashSet` 去重）：
       1. 取 `AccessibilityNodeInfo active = automation.getRootInActiveWindow()`；若 `active != null`，在独立的 `try/finally` 内检查其 `AccessibilityWindowInfo w = active.getWindow()`（读取失败则 `finally` 立即 `active.recycle()` 且回收 `w`）：
          - 当 `targetDisplayId == 0`：若 `w == null || w.getDisplayId() == 0`，缓存其 `WindowMeta`（当 `w != null && active.getWindowId() != -1`）并 `addRoot(roots, active)`（去重失败由 `addRoot` 回收）；否则 `active.recycle()`；
          - 当 `targetDisplayId > 0`：仅当 `w != null && w.getDisplayId() == targetDisplayId` 时缓存并 `addRoot(roots, active)`；否则（含 `w == null` 或属于主屏/其他屏）立即 `active.recycle()`，绝不把归属不明或主屏活跃根混入虚拟屏；
       2. 取 `displays.get(targetDisplayId)`：对其中每个非空 `window`，缓存 `(window.getId() -> WindowMeta(window.getDisplayId(), bounds))` 并调用 `addRoot(roots, window.getRoot())`；
     - **双层 `finally` 回收**：内层 `finally` 必须回收 `displays` 内全部 `i = 0 .. displays.size()-1` 的所有窗口对象；外层 `finally` 回收 `roots` 中全部已收集根节点；
   - `AndroidNodeAdapter.attributes(node)` 读取 `int wid = node.getWindowId()`：若 `wid != -1` 且命中 `windowCache`，直接使用缓存的 `displayId` 与 `windowBounds`（不调用 `node.getWindow()`）；未命中时回退 `node.getWindow()` 读取，并在 `wid != -1 && window != null` 时回填 `windowCache`（始终在 `finally` 回收 `window`）；
   - 既有无 `targetDisplayId` 的 `dumpWindowHierarchy(compressed, maxDepth)`（供 `/jsonrpc/0` 兼容路径调用）继续采集全屏，并同样享受帧内 `windowCache` 加速。
2. **受控原始 XML 端点 `GET /hierarchy`（`ShizukuU2Main` + `internal/android`）**：
   - `ShizukuU2Main` 受理 `GET /hierarchy?display=<id>&compressed=<0|1>&max_depth=<n>`：
     - 与 `/ping`、`/jsonrpc/0` 共用同一常量时间 `Bearer` 认证；未认证返回 `401` 并关闭连接；
     - 严格消息封帧（对 `GET /ping` 与 `GET /hierarchy` 共同适用）：拒绝携带 `Transfer-Encoding` 或非零 `Content-Length` 的 `GET` 请求（返回 `400 Bad Request` 并 `Connection: close`，防止未消费请求体污染同一连接下一轮解析）；
     - 严格参数校验（纯 Java 规则方法，可由 JVM 单测覆盖）：仅允许 `display`、`compressed`、`max_depth` 三个查询键，禁止未知键、重复键、缺失键、空值或非十进制字符；范围固定为 `display ∈ [0, 999999]`、`compressed ∈ {0, 1}`、`max_depth ∈ [1, 50]`；不合法返回 `400 Bad Request` 并关闭连接；非 `GET` 返回 `405`；
     - 成功返回 `200 OK`，`Content-Type: application/xml; charset=utf-8`，响应体为原始 UTF-8 XML 字节（超过 `MAX_RESPONSE_BYTES = 64 MiB` 拒绝并返回 `500`）；
     - 失败返回 `500 Internal Server Error`，`Content-Type: application/json`，响应体为 `{"error":{"code":-32001,"message":"<category>"}}`，`<category>` 严格复用现行闭集分类器（`UiAutomation not connected`、`DeadObjectException`、`DeadSystemRuntimeException`、`StackOverflowError`、`NoSuchMethodException`、`UiObjectNotFoundException`、`internal_error`），不泄露异常正文。
   - **Go 侧客户端（`internal/android/rpc.go` & `device.go`）**：
     - 新增 `d.fetchHierarchy(ctx, displayID, compressed, maxDepth, timeout) ([]byte, error)`：在入口**无条件套一次 `ctx, cancel := context.WithTimeout(ctx, timeout)`**（自动收敛为 `min(父截止, now + timeout)`，即使父 `work.Ctx` 截止更长也绝不越过单次抓树预算）并**一次性快照代次与端点** `target, err := d.rpcTarget(ctx)`；使用同一 `withShortTransport`（禁代理、禁重定向）向 `GET /hierarchy?display=<id>&compressed=<0|1>&max_depth=<n>` 发起请求并受 `maxRPCResponse` 上限约束；
     - **唯一应用层兼容回退**：当原端点直接返回 `404 Not Found` 且 `ctx.Err() == nil`（尚余总预算）时，使用**同一已收紧截止的 `ctx` 与同一 `target` 快照**调用 `d.rpcWith(ctx, d.client, target, "dumpWindowHierarchy", []any{compressed, maxDepth}, remaining)`（兼容既有只挂 `/jsonrpc/0` 的 `httptest` 桩）；
     - 收到 `200 OK` 时直接返回原始 XML 字节给 `parseHierarchy`；收到 `500` 时解析受控 `error.message` 复用 `classifyRPCError`；重定向（`3xx`）、`401`/`405`/坏响应或网络/超时/取消一律不触发兼容回退，直接返回受控错误；
     - **传输层重连语义说明**：应用层绝不重试（仅 `404` 兼容回退）；底层 Go `http.Transport` 在复用一条失效 Keep-Alive 连接且确认**未向连接写出请求或未收到响应前的标准重试条件下**（包括幂等 `GET` 与 `bytes.Reader` 可重建请求体的零字节写入前断连）可按 Go 标准库语义透明重建连接，不会重放可能已送达服务端的写操作。
3. **`ShizukuU2Main` 有界线程池与 HTTP/1.1 Keep-Alive**：
   - `Acceptor` 使用有界守护线程池 `HTTP_POOL`（`core=2, max=MAX_CONNECTIONS(8), keepAlive=30s, SynchronousQueue`），仍由 `Semaphore(MAX_CONNECTIONS)` 限流；提交失败立即释放许可并关闭 socket；
   - 同一连接循环处理请求（严格区分**首请求**与**已认证复用请求**）：
     - 连接刚建立的**首请求**从接入时刻起共用单一绝对读截止 `firstDeadline = elapsedRealtime() + SOCKET_TIMEOUT_MS(15_000)`（覆盖首字节、请求行、请求头与请求体，不会先等 15 秒再另给 15 秒）；
     - 仅在至少完成过一次已认证 `200 OK` 进入复用态后，读取下一轮首字节前才使用 `KEEP_ALIVE_IDLE_TIMEOUT_MS = 30_000 ms` 空闲超时（读首字节遇 EOF 或 `SocketTimeoutException` 视为正常空闲关闭直接退出循环）；读到下一轮首字节后，再为本轮余下读取建立独立的 `SOCKET_TIMEOUT_MS(15_000)` 读截止；
     - **服务端写阶段边界（明确取舍）**：Java `Socket.setSoTimeout` 仅约束读阶段、不约束写阻塞；本端点仅绑定 `127.0.0.1` 且只服务本机持 `Bearer` 的受控 Go 客户端，不额外引入异步写超时看门狗，响应体积受 `MAX_RESPONSE_BYTES` 约束，任一写 `IOException` 立即关闭 socket；本机已认证慢读端可能占住连接槽直至对端读完或断开，作为明确接受的轻量实现边界留痕；
     - 仅当协议为 `HTTP/1.1`、请求头 `connection` 不含 `close`（不区分大小写）、本请求已认证且响应状态为 `200 OK` 时，输出 `Connection: keep-alive` 并继续循环；其余全部输出 `Connection: close` 后退出；`finally` 始终释放 `Semaphore` 许可并关闭 socket。

### 4.2 1B：`act(key)` 前置轻重验

1. **唯一适用分支与已确认的工程取舍**：`revalidateActTarget` 中仅当 `operation != nil && operation.Type == "key"`（静态准入已保证 `point == nil && operation.Target == nil`）走轻重验 `revalidateKeyTarget(work, obs)`；其余 5 类 `act` 动作（`tap`/`long_press`/`text`/`swipe`/`scroll`）逻辑 0 改动。
   - **虚拟屏隔离取舍说明（用户已明确确认）**：控制 App 的全部 Activity 均通过 `PrimaryDisplayUi.options()` 固定在主屏、`app.open` 禁止在虚拟屏打开控制 App、悬浮窗均绑定主屏 display 0；虚拟屏 `act(key)` 派发前通过 `Foreground` 拦截控制 App 成为虚拟屏前台，且后置观察仍执行完整节点级 `control_ui_on_virtual_display` 隔离校验。仅放弃“虚拟屏非前台控制 App 节点在按键派发前被节点树拦截”这一极端理论场景，以换取虚拟屏 `act(key)` 稳定省去一整帧抓树（重页面实测 `~370 ms`）。
2. **轻重验门禁与拒绝证据交付**：
   - 检查 `workRevoked(work)` / `work.Ctx.Err()` 与 `session := e.sessionForWork(work)`；
   - `ProbeDisplay(probeCtx, displayTarget(session.Display))`（5s 上限，派生自 `work.Ctx`）；不可用返回 `503 display_unavailable`；
   - `fg, err := e.dev.Foreground(work.Ctx, session.Display.ID)`；出错降级 `unknownForeground("foreground_unreadable")`；复检撤权；
   - 若 `session.Display.ID != 0 && fg.State == device.ForegroundPresent && fg.Package == e.cfg.ControlPackage`，返回 `409 control_ui_on_virtual_display`；
   - 调用既有 `foregroundMatches(obs.Foreground, fg)`：
     - 返回 `nil` → 通过，直接返回 `(nil, nil, 0, nil)`，进入 `commitActDispatch` 与 `dispatchAct`（**派发前 `0` 次 `dumpWindowHierarchy`**）；
     - 返回非 `nil` → 仅当 `deliverableRejection(fgErr.Code)` 为真（即 `CodeForegroundChanged`；`CodeForegroundUnknown` 不在可交付白名单中，绝不白抓树）且尚未撤权时，使用 `work.Ctx` 剩余预算执行一次最佳努力 `freshCap, capErr := e.dev.Capture(work.Ctx, session.Display)`；
       - 若补抓期间发生撤权（`workRevoked` 或 `work.Ctx.Err() != nil`）：按 `stoppedActRevalidation()` 结算；
       - 若补抓成功：将 `&freshCap` 作为 `fresh` 交给 `finishActRevalidation` → `deliverRejection` 走既有交付门禁（合法空屏有合成根可交付，不可用/投影失败由既有门禁跳过交付并保留原 `foreground_changed` 与既有恢复投影）；
       - 若补抓超时或失败（非撤权）：传 `fresh = nil`，保留原 `foreground_changed` 与既有恢复投影。

### 4.3 1C：带图链路 `encodeImage` 与核验/刷新树并行

1. **触发点、条件核验、条件汇聚与 STOP 门禁**（[internal/engine/capture.go](../../../internal/engine/capture.go#L208-L250)）：
   - 声明局部 `var encodeCh <-chan imageEncodeOutcome`（初始为 `nil`，代表无后台编码任务）；
   - 当 `wantImage == true`：先执行 `attempt = e.readImage(ctx, work, phase, probe.SFID)`；
     - 读图返回后立即复检撤权（`e.workRevoked(work) || ctx.Err() != nil`）：若已撤权直接返回 `CodeStopped`；
     - **仅当 `attempt.read` 为真时**（与现行 [capture.go#L1241](../../../internal/engine/capture.go#L1241) 完全一致；若读图失败或编码器缺失，`attempt.read == false`，跳过表面复核继续核心树流程以保留 `partial` 观察交付能力）：
       1. 若 `attempt.err == nil && e.imaging != nil`：在调用 `verifyImageTarget` 之前按值快照 `source := attempt.source`、`display := session.Display`、`maxLong := e.cfg.ImageMaxLongSide`、`quality := e.cfg.ImageQuality`、`maxBytes := e.cfg.MaxImageBytes`，创建缓冲为 1 的 channel `ch := make(chan imageEncodeOutcome, 1)`、`encodeCh = ch`，启动单个后台 goroutine 执行 `e.imaging.Encode(...)` 并将结果写入 `ch`；
       2. 主 goroutine 执行 `targetOK := e.verifyImageTarget(ctx, displayTarget(session.Display), probe.SFID)`；
       3. 复核返回后**无论成败**先复检撤权（`e.workRevoked(work) || ctx.Err() != nil`）：若已撤权，**不等待 `encodeCh`**，直接返回 `CodeStopped`（`act` 调用方仍按既有逻辑保留已确认的 `OutcomeExecuted`）；
       4. 若 `!targetOK`：丢弃 `attempt`（**不等待 `encodeCh`**）并按现行返回 `503 display_unavailable` + `failedObservation`；
   - 主 goroutine 继续执行 `captureSettledTree` 或 `captureTree`；
     - 无论 `captureSettledTree`/`captureTree` 返回什么错误（注意普通 `captureTree` 遇取消会映射为 `CodeHierarchyFailed`），在汇聚 `encodeCh` 前统一复检 `e.workRevoked(work) || ctx.Err() != nil || (coreErr != nil && coreErr.Code == protocol.CodeStopped)`：一旦撤权或取消，**不等待 `encodeCh`**，直接返回 `CodeStopped`；
   - **条件汇聚辅助 `awaitImageEncode(ctx, work, encodeCh, attempt)`**：
     - 若 `encodeCh == nil`：直接返回 `true`（无图请求、读图失败或编码器缺失分支零阻塞，后续沿用既有空结果/失败占位逻辑）；
     - 若 `encodeCh != nil`：执行
       ```go
       select {
       case res := <-encodeCh:
           if e.workRevoked(work) || ctx.Err() != nil {
               return false
           }
           applyImageEncodeOutcome(attempt, res) // 保持空结果/错误码映射与现行 encodeImageForDisplay 一致
           return true
       case <-ctx.Done():
           return false
       }
       ```
     - 返回 `false` 时直接返回 `CodeStopped`（不发布、不等待后台编码）；返回 `true` 后，无论 `tree == nil`（返回只读图）还是 `tree != nil`，均严格沿用现行空编码结果检查、`staleImage`、最早素材源时间 `base` 与 `publishTreeAttempt` 单点提交。
2. **竞态与内存不变式**：后台编码 goroutine 只读取不可变 `source.Data` 与值拷贝配置，不碰 `Engine` 锁、不碰 `attempt`、不碰 `session`、不写日志，缓冲为 1 的 channel 保证早退时后台 goroutine 写完自然退出不泄漏，`go test -race` 零竞态。

### 4.4 2A：`start` 控制同步即时唤醒回推与 `waitDisplayExists` 渐进轮询

1. **`ControlService` 完整占用期、跨代安全释放、即时回推与防重入合并**：
   - 主线程新增状态 `private boolean syncRequested;`、请求身份序号 `private long activeSyncId;` 与方法 `requestImmediateSync()`：
     - 若 `destroyed || !foreground` 或 `supervisor != null && !supervisor.configReady()`：忽略；
     - 若 `syncInFlight`：置 `syncRequested = true` 返回；
     - 否则发起 `sendSync()`（递增并记录本次 `syncId = ++activeSyncId`）。
   - **跨代安全的槽位释放与 `finishSync` 完整占用期**：
     - 在 [ControlService.java#L591-L628](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L591-L628) 的 `finishSync(syncId, requestEpoch, ...)` 中，保持 `syncInFlight = true` 直至全部响应处理、`execute(command)` 循环与 `publishState()` 完成；在 `finally` 中**只要 `syncId == activeSyncId` 就无条件置 `syncInFlight = false`**（不受 `requestEpoch != commandEpoch` 或 STOP 换代影响，绝不卡死同步槽！）；随后若 `syncRequested && !destroyed && foreground`，清零 `syncRequested = false` 并调用 `sendSync()`；
     - 在 [ControlService.java#L802](../../../android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java#L802) 的 `networkFailure(syncId, requestEpoch, ...)` 中，同样**先按 `syncId == activeSyncId` 无条件释放 `syncInFlight = false`**（确保 `requestStop()` 递增 `commandEpoch` 后旧在途同步超时/失败绝不会永久占槽！）；仅当 `requestEpoch == commandEpoch` 时才更新连接错误视图、清零 `syncRequested = false`（退回 1 秒 `tick` 防止失败风暴）并通知唤醒调度器 `onSyncFailed(requestEpoch)`；若 `requestEpoch != commandEpoch`（旧代次请求失败而当前新代次已有 `syncRequested == true`），则在新代次正常清零并补发 `sendSync()`；在 `stopForeground`/`onDestroy` 中清零 `syncRequested`；
   - 触发点：
     1. `finishDisplayCommand`（写入 `pendingResults` 并 `publishState()` 后）→ `requestImmediateSync()`；
     2. `execute` 同步异常写完 `pendingResults` 后 → `requestImmediateSync()`（此时正处于 `finishSync` 内 `syncInFlight == true`，安全合并为 `syncRequested = true`，等本拍全部命令处理完后统一补发一拍）；
     3. `onDisplayLost`（由于 [VirtualDisplayHost.java#L540-L547](../../../android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java#L540-L547) 先回调 `reportLoss` 再执行 `retire` 清 `current`）→ 写入 `pendingDisplayLost` 后经 `main.post(this::requestImmediateSync)` 排到下一消息帧发同步，确保 `displays.descriptor()` 已反映退休后的最新状态。
2. **`PrepareShizukuDisplay` 完成后的同进程唤醒（`DisplaySyncWakeScheduler` 纯 Java 状态机）**：
   - 新增零 `android.*` 依赖的纯 Java 调度状态机 `DisplaySyncWakeScheduler`（由 `android-control/test.ps1` 直接单测），固定跟拍延迟表 `{25L, 75L}`（最多 1 次立即触发 + 2 次跟拍）：
     - 内部维护 `long wakeGen`（单调递增代次）与活跃 `String wakeCommandId`；每次调度延迟跟拍任务都绑定 `(wakeCommandId, wakeGen, commandEpoch)` 并由调度器显式取消旧回调；
     - **首次入队准入校验（防止旧 `prepared` 通知跨代重挂）**：`SelfDeployShizuku` 暴露只读检查 `hasPreparedDisplay(String createCommandId, long prepEpoch)`（同时核对 `displayEpoch == prepEpoch && preparedDisplays.containsKey(createCommandId)`）；`AppShizukuBridge` 在 `writeReply` 成功 flush 后携带 `(createCommand, prepEpoch)` 经 `main.post` 投递到 `ControlService` 主线程；主线程在调用 `onPrepared(...)` **之前**必须全部满足：`!destroyed && foreground && !stopPending && provider != null && provider.hasPreparedDisplay(createCommand, prepEpoch)`，否则直接丢弃旧通知（不发即时同步、不建跟拍档）；
     - `onPrepared(commandId, epoch)`：递增 `wakeGen`、取消旧延迟任务、记录 `wakeCommandId = commandId` / `wakeEpoch = epoch` / `step = 0`，立即触发 `requestImmediateSync()`；
     - 延迟任务到点执行时再次校验 `active && wakeGen == tokenGen && commandEpoch == tokenEpoch && !stopPending && foreground && !destroyed` 才触发 `requestImmediateSync()`；
     - `onSyncCompleted(epoch, deliveredCommandIds, executedCommandIds, instanceChanged, stopPending)`：仅处理匹配当前 `wakeEpoch` 的响应；若 `instanceChanged || stopPending` 或 `wakeCommandId` 已出现在本次响应命令或已执行集合中，递增 `wakeGen` 主动取消待定跟拍并清空 `wakeCommandId`；否则若 `step < 2`，按 `delays[step++]` 调度下一次跟拍；耗尽后清空 `wakeCommandId`，交回常规 1 秒 `tick`；
     - **主动失效入口**：`onStopRequested()`、`onInstanceChanged()`、`onSyncFailed(epoch)`、`onForegroundStopped()`、`onDestroy()` 均递增 `wakeGen`、取消已排队延迟任务并清空 `wakeCommandId`；
   - **触发边界**：[AppShizukuBridge.java#L379-L381](../../../android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java#L379-L381) 的 `startPrepareDisplay` 必须在 `writeReply(output, result, linkGeneration, requestId)`（内部末尾已 `flush()`）成功返回且 `uid == expectedUid` 之后，才调用 `displayPreparation.notifyDisplayPrepared(createCommand, prepEpoch)`；`writeReply` 抛异常或 `discardPreparedDisplay` 绝不触发唤醒。独立 `stopWorker` 与 `sendStop()` 派发顺序完全不变。
3. **`waitDisplayExists` 渐进短步轮询**（[internal/engine/capture.go#L29-L52](../../../internal/engine/capture.go#L29-L52)）：
   - 将固定 `150 ms` 改为渐进序列 `[]time.Duration{40 * time.Millisecond, 80 * time.Millisecond, 150 * time.Millisecond}`（第 3 次及以后保持 `150 ms`），总超时与 `ctx.Done()` 中断行为不变。

### 4.5 2B：`ShizukuUserService` 进程内直调扩展与同代次自检复用

1. **严格白名单（纯 Java `ShizukuServiceRules`，直接由已校验 `argv` 派生，零漂移）**：
   - **`BinderDumpSpec` 扩展**：新增 `"dumpsys activity recents"` → `new BinderDumpSpec("activity", "recents")`；
   - **`BinderShellSpec`（不可变类：`serviceName`, `args()`, `boolean mutating`）**：新增 `resolveBinderShellSpec(String command)`：
     - **直接复用 `parseCommand(command, 2000)` 已校验产出的规范 `argv`**，仅在首元素与子命令精确命中以下 8 项时剥离首元素构造 `BinderShellSpec`，保证与进程路径白名单 100% 同源无漂移：
       - 只读（`mutating = false`）：`"/system/bin/wm"` 的 `size` / `density` → `("window", argv[1..])`；`"/system/bin/am"` 的 `stack list` → `("activity", argv[1..])`；`"/system/bin/cmd"` 的 `package resolve-activity ...` → `("package", argv[2..])`；
       - 写操作（`mutating = true`）：`"/system/bin/am"` 的 `start -W ...`、`task focus <id>`、`stack remove <id>`、`display move-stack <root> <d>` → `("activity", argv[1..])`；
       - 其余全部返回 `null`。
   - **固定属性与 `boot_id` 白名单**：
     - `isBootIdCommand(command)`：仅精确匹配 `"cat /proc/sys/kernel/random/boot_id"`；
     - `resolveSystemPropertyName(command)`：仅精确匹配 4 条固定 `getprop`（`ro.product.model`、`ro.build.version.release`、`ro.build.version.sdk`、`ro.serialno`）。
2. **`BinderShellCommand` 统一单锁结算器、绝对截止、管道所有权与严格分层回退判据**：
   - 纯 Java 单锁状态机 `ShizukuBinderCommandRunner`（沿用 `ShizukuBinderInputRunner` 的单一 `stateLock` + `beginInvoke(deadline)` + `normalizeShellExitCode` 模式，由 `android-control/test.ps1` 直接单测），**同时汇聚 `invoke`、`ResultReceiver` 与双流 drain 完成/溢出事件**，彻底消除多处顺序等待与跨流漏唤醒：
     - `onInvokeReturned()` / `onPreDispatchFailed()` / `onCallFailed()` / `onResultCode(code)`（同 `BinderInputRunner`）；
     - `onStdoutDone(failed, overflow, writeAttempted)` / `onStderrDone(failed, overflow, writeAttempted)` / `onOverflow()`：在锁内更新双流完成标志、溢出标志、失败标志、写入尝试标志与**到达时间戳**并 `stateLock.notifyAll()`；
     - 终态判定在同一个 `synchronized (stateLock)` 的 `awaitTerminal(deadline, mutating)` 循环内一次性完成（与 `ShizukuBinderInputRunner` 一致维护 `boolean canceled`，超时或中断立即在锁内封闭 `beginInvoke` 准入，防止未起步的 worker 迟到调用 `invoke`）：
       1. `overflow`（任一流溢出，即使另一条流仍在读！）→ 置 `canceled = true`，立即唤醒返回 `OUTCOME_OVERFLOW`（最高优先）；
       2. `callFailed && mutating` → 立即唤醒返回 `OUTCOME_CALL_FAILED`（写操作绝不回退，无需再等双流）；
       3. `invokeReturned && hasResultCode && stdoutDone && stderrDone` → 校验所有必要事实的到达时刻均 `<= deadline`：若均按时到达且 `!stdoutFailed && !stderrFailed` 返回 `OUTCOME_COMPLETED`，若任一流失败返回 `OUTCOME_CALL_FAILED`，若迟到返回 `OUTCOME_TIMED_OUT`；
       4. `preDispatchFailed && stdoutDone && stderrDone` → 仅当 `!stdoutFailed && !stderrFailed && !stdoutWriteAttempted && !stderrWriteAttempted && !overflow && clock.now() < deadline` 返回 `OUTCOME_PRE_DISPATCH_FAILED`（允许回退）；否则返回 `OUTCOME_CALL_FAILED`；
       5. `callFailed && !mutating && stdoutDone && stderrDone` → 仅当 `!stdoutFailed && !stderrFailed && !stdoutWriteAttempted && !stderrWriteAttempted && !overflow && clock.now() < deadline` 返回 `OUTCOME_READONLY_FALLBACK`；否则返回 `OUTCOME_CALL_FAILED`；
       6. `remaining = deadline - clock.now() <= 0` → 置 `canceled = true`，返回 `OUTCOME_TIMED_OUT`（绝不接受迟到 EOF，总耗时严格不越过 `deadline`）；
       7. `stateLock.wait(remaining)` 捕获 `InterruptedException` → **先在 `stateLock` 内置 `canceled = true` 封闭 `beginInvoke`**，再调用 `Thread.currentThread().interrupt()` 恢复中断标志并返回 `OUTCOME_INTERRUPTED`（调用方映射为 `RESULT_UNKNOWN`，绝不回退）；
   - 独立有界守护线程池 `BINDER_CMD_POOL`（`core=0, max=4, keepAlive=30s, SynchronousQueue`, `mu04-binder-cmd`），与 `IO_POOL`、`BINDER_DUMP_POOL`、`BINDER_INPUT_POOL` 隔离；
   - **`ByteCountingDrain` 增加 `volatile boolean writeAttempted` 标志**：在每次调用 `output.write(...)` **之前**置位 `writeAttempted = true`，结束或溢出时直接回调 `runner`；
   - **统一所有权与中途失败清理表（每个 PFD 仅有一个唯一关闭方，清理等待均受剩余 `deadline` 约束）**：
     - 建管/准备阶段：`devNullPfd`、`outPipe[0..1]`、`errPipe[0..1]` 任一步失败，立即关闭已创建的内部 PFD，外部 `stdoutPfd`/`stderrPfd` 保持打开并返回 `FALLBACK_TO_PROCESS`；
     - 提交 `outDrain` / `errDrain` 到 `IO_POOL`：若任一 `IO_POOL.execute` 抛 `RejectedExecutionException`，关闭全部内部 PFD（若 `outDrain` 已提交则在 `Math.min(500L, Math.max(0L, deadline - now))` 内等待其退出）并关闭外部 PFD 返回 `RESULT_UNKNOWN`（不回退同样依赖 `IO_POOL` 的 `runProcess`）；
     - 提交 `BinderShellTask` 到 `BINDER_CMD_POOL`：若抛 `RejectedExecutionException`，立即关闭 `devNullPfd`、`outPipe[1]`、`errPipe[1]`、`outPipe[0]`、`errPipe[0]`，在 `Math.min(500L, Math.max(0L, deadline - now))` 内等待双 drain 退出；仅当剩余预算 `> 0` 且双流未尝试写入外部 PFD 时保持外部 PFD 打开返回 `FALLBACK_TO_PROCESS`，否则关闭外部 PFD 返回 `RESULT_UNKNOWN`；
     - 一经 `BINDER_CMD_POOL.execute(task)` 成功：`devNullPfd`、`outPipe[1]`、`errPipe[1]` 移交 `BinderShellTask` 唯一拥有并在其 `finally` 关闭（向双 drain 发出 EOF），主线程仅拥有 `outPipe[0]`、`errPipe[0]` 并在 `finally` 关闭；外部 `stdoutPfd`/`stderrPfd` 由主线程 `keepExternalPfds` 守卫统一托管；
   - **直调向回退交接的统一剩余预算闸口**：`run("command", ...)` 中 `tryReadBootId`、`tryReadSystemProperty`、`tryRunBinderDump`、`tryRunBinderInput`、`tryRunBinderShellCommand` 任一返回 `FALLBACK_TO_PROCESS` 时，均在**交接给 `runProcess` 前**经同一个剩余预算检查 `long remaining = deadline - SystemClock.elapsedRealtime(); if (remaining <= 0) { closeQuietly(stdout, stderr); return RESULT_UNKNOWN; } timeoutMs = (int) remaining;`（交接时预算已耗尽则直接返回 `RESULT_UNKNOWN` 不进入 `runProcess`，尚有余量则以 `(int) remaining` 透传给 `runProcess`）；
   - **进程内 `boot_id` 与 `SystemProperties` 回退**：
     - `boot_id`：先有界读入 `/proc/sys/kernel/random/boot_id` 原始字节（`1..128 B`）到内存；读取异常/为空/超限时**尚未触碰外部 PFD**，直接返回 `FALLBACK_TO_PROCESS`；一旦校验通过开始向 `stdoutPfd` 写出，若写出抛 `IOException` 则关闭外部 PFD 按 `RESULT_UNKNOWN` 结算（绝不回退）；
     - `SystemProperties`：在 `long id = Binder.clearCallingIdentity(); try { ... } finally { Binder.restoreCallingIdentity(id); }` 下反射调 `android.os.SystemProperties.get(prop, "")`；仅当返回非空且 UTF-8 字节数 `<= 1024` 且不含 `\0`/`\n`/`\r` 时再向 `stdoutPfd` 写入 `(val + "\n")` 返回 `0`（写入异常按 `RESULT_UNKNOWN` 结算）；反射失败/返回空串/值不合法时未触碰外部 PFD，返回 `FALLBACK_TO_PROCESS`。
3. **`ExecutionIdentity` 同代次复用 `capability`（保留可信 UID 门禁、全路径统一递增 `capEpoch` 与明确未验证返回）**（[internal/android/execution.go](../../../internal/android/execution.go#L22-L28) & [internal/android/shizuku.go](../../../internal/android/shizuku.go#L190-L220)、[L653-L683](../../../internal/android/shizuku.go#L653-L683)）：
   - 在 `shizukuSession` 内新增单调 `capEpoch uint64`（受 `s.mu` 保护）与私有辅助 `s.invalidateCapabilityLocked()`（统一执行 `s.verified = false; s.capEpoch++`）；**所有失效与 UID 拒绝路径——包括 `setCapability(false)` 以及 `lockOrMatchUID` 中 UID 缺失、UID 不受信、UID 漂移三条拒绝分支（[shizuku.go#L190-L220](../../../internal/android/shizuku.go#L190-L220)）——一律调用 `s.invalidateCapabilityLocked()`**；
   - `VerifyReceiptCapability` 在发起 `KindVerify` 前读取当前 `session` 与 `startEpoch`；收到回复后严格按既有顺序校验：
     1. `reply.Status == shizukuStatusOK`；
     2. **保持既有可信 UID 门禁 `session.lockOrMatchUID(reply) == nil`**（缺失、不受信或漂移直接递增 `capEpoch` 清位并返回原错误，绝不跳过 UID 校验）；
     3. `reply.ExitZero != nil && *reply.ExitZero == 0 && reply.ExitSeven != nil && *reply.ExitSeven == 7`；
     4. 在 `s.mu` 锁内校验 `d.sessionIsCurrent(session) && s.capEpoch == startEpoch`：匹配才置 `s.verified = true` 返回 `nil`；不匹配（期间发生过失效、UID 拒绝或代次切换）绝不置位，且明确返回受控未验证错误 `newErr(CodeAvailability, "the Shizuku receipt capability is unverified", nil)`；
   - **明确清位规则**：仅对属于对应 `session` 代次的回执模糊事件清零 `capability`（`RunReceipted` 遇 `DispatchUnknown` 或 `shizukuStatusUnknown`、`readExecutionToken` 遇非 `DispatchTerminated` / 非零退出 / 畸形 token、`lockOrMatchUID` 遇 UID 漂移；普通未派发取消 `DispatchNotDispatched` 与只读 `RunShell` 失败不伪造回执失效）；
   - 新增可选接口 `type receiptCapabilityEnsurer interface { EnsureReceiptCapability(context.Context) error }`（`shizukuExecutor` 实现之：若当前代次 `session.capability() == true` 直接返回 `nil`，否则委派 `VerifyReceiptCapability(ctx)`）；`ExecutionIdentity` 对 `d.executor()` 做类型断言，命中则调 `EnsureReceiptCapability(ctx)`，未实现（如既有自定义测试桩）则透明退回既有 `VerifyReceiptCapability(ctx)`；显式 `VerifyReceiptCapability(ctx)` 行为 100% 不变（每次发 `KindVerify`）。

### 4.6 2C：`StartVirtual` 与 `OpenApp` 收敛策略校准

1. **`SettlePolicies` 扩展与默认值**（[internal/engine/settle.go](../../../internal/engine/settle.go#L41-L91)）：
   - `SettlePolicies` 新增 `StartVirtual SettlePolicy` 字段；
   - `DefaultSettlePolicies()`：
     - `Start`（主屏）：保持 `{Enabled: true, MinSamples: 2, MaxSamples: 4, MinDwell: 300ms, MaxBudget: 1500ms}`；
     - `StartVirtual`（虚拟屏）：`{Enabled: true, MinSamples: 2, MaxSamples: 4, MinDwell: 100ms, MaxBudget: 1500ms}`；
     - `OpenApp`：`{Enabled: true, MinSamples: 2, MaxSamples: 5, InitialDelay: 150ms, MinDwell: 300ms, MaxBudget: 3000ms}`；
     - `Act` / `ActGesture` / `ActTextWrite` / `ActKeyEdit` / `AppAction` 保持 0.56.0 现行默认值完全不变。
   - `Validate()` 同步用通用 `policy.validate()` 校验 `settle.start_virtual`（注：额外强制 `>= 1000ms` 余量校验在现行代码 [settle.go#L111-L117](../../../internal/engine/settle.go#L111-L117) 仅针对 `ActGesture`；`StartVirtual` 余量 `1400ms` 与 `OpenApp` 余量 `2550ms` 亦均远高于 `1000ms` 设计余量）；
   - 分流逻辑：在 [capture.go#L168-L194](../../../internal/engine/capture.go#L168-L194) 的 `captureAndPublishWithSettle` 中，根据已取得的不可变会话快照 `session.Mode` 解析启动策略——当 `phase == "start"` 且 `session != nil && session.Mode == "virtual"` 且 `e.cfg.Settle.StartVirtual.Enabled` 时选用 `StartVirtual`，否则（主屏或未配置 `StartVirtual` 零值）选用 `e.cfg.Settle.Start`（兼容单测只构造 `SettlePolicies{Start: ...}`）。
2. **`app.open` 对齐 `SettleAnchor`**（[internal/engine/openapp.go](../../../internal/engine/openapp.go)）：
   - 在四处动作派发获得成功回执后、进入实时核验前记录 `work.SettleAnchor = time.Now()`：
     1. `finishOpenVirtual` 复用分支：`FocusTask`（L339）确认 `focusErr == nil && receipt == DispatchTerminated` 后、进入 `verifyForeground` 前；
     2. `finishOpenVirtual` 启动分支：`LaunchApp`（L379）确认 `LaunchAccepted` 后、进入 `verifyLaunchedTaskV2` 前；
     3. `finishOpenPrimary` 复用分支：`FocusTask`（L729）确认 `focusErr == nil && receipt == DispatchTerminated` 后、进入 `verifyForeground` 前；
     4. `finishOpenPrimary` 启动分支：`LaunchApp`（L766）确认 `LaunchAccepted` 后、进入 `verifyLaunchedTask` 前；
   - 随后 `verifyLaunchedTaskV2` / `verifyLaunchedTask` / `verifyForeground` / `reuseStatePreserved` / `ProbeDisplay` 所耗时间经既有 `settleInitialWait`（[settle.go#L353-L369](../../../internal/engine/settle.go#L353-L369)）自动从 `OpenApp.InitialDelay (150ms)` 中扣减；耗满则不补睡立即抓第 1 帧，极快复用则补足余下静默等待避开切换动画。

---

## 5. 算法

### 5.1 1A 按屏抓取与 Keep-Alive 流程

```text
Go Device.Capture(ctx, display):
  started = now()
  并发启动 goroutine: d.Foreground(fgCtx, display.ID) -> fgCh
  主 goroutine:
    xmlBytes, err = d.fetchHierarchy(ctx, display.ID, true, maxHierarchyDepth, d.captureTimeout())
      -> 入口无条件 ctx, cancel = context.WithTimeout(ctx, timeout) 收敛为 min(父截止, now + timeout)
      -> 一次性快照 target = d.rpcTarget(ctx)
      -> GET /hierarchy?display=<id>&compressed=1&max_depth=50 (带 Bearer，复用 Keep-Alive Transport，禁重定向)
      -> 若 HTTP 404 且 ctx.Err() == nil:
           用同一 ctx 与同一 target 快照回退 d.rpcWith(ctx, d.client, target, "dumpWindowHierarchy", ...)
      -> 若 HTTP 500: 解析受控 JSON error.message -> classifyRPCError (绝不回退)
      -> 若 3xx/401/405/坏响应/网络/超时/取消: 立即 fgCancel() 并返回原错误 (绝不回退)
    parseHierarchy(xmlBytes, display.ID, display.Width, display.Height)
    隔离检查 (display.ID != 0 && containsPackage(controlPackage)) -> 失败则 fgCancel() 返回错误
    汇聚 <-fgCh -> 构造 device.Capture{CapturedAt: started}

Java ShizukuU2Main.handle(socket):
  authenticatedReused = false
  while true:
    if !authenticatedReused:
      // 首请求从接入起共用单一 15s 绝对读截止（覆盖首字节与整条请求）
      requestDeadline = elapsedRealtime() + 15_000
      firstByte = readFirstByteWithDeadline(requestDeadline) // EOF/Timeout -> 退出关闭
    else:
      // 已认证复用连接先等至多 30s 空闲，读到首字节后再为本轮建立新的 15s 读截止
      socket.setSoTimeout(30_000)
      firstByte = readFirstByteOrEOF()                       // EOF/SocketTimeoutException -> 静默退出
      requestDeadline = elapsedRealtime() + 15_000
    用 requestDeadline 约束本轮余下请求行 + 请求头 + 请求体读取，并常量时间校验 Bearer
    keepAlive = (proto == "HTTP/1.1") && !headerHasClose(headers.get("connection"))
    路由:
      - GET /ping 或 GET /hierarchy:
          若存在 Transfer-Encoding 或 Content-Length != 0 -> 400 Bad Request, keepAlive = false
      - GET /ping -> 200 "pong"
      - GET /hierarchy?display=D&compressed=C&max_depth=M -> 严格校验参数
          -> xml = hierarchyDumper.dumpWindowHierarchyForDisplay(C, M, D)
          -> 200 application/xml; charset=utf-8 (原始 UTF-8 字节)
          -> 异常 -> 500 application/json {"error":{"code":-32001,"message":category}}, keepAlive = false
      - POST /jsonrpc/0 -> 原有 JSON-RPC 处理不变
      - 其它 -> 400/401/404/405, keepAlive = false
    若 status != 200: keepAlive = false
    写出 Connection: (keepAlive ? "keep-alive" : "close") + Content-Length + body + flush
    if !keepAlive: break
    authenticatedReused = true
  finally: slots.release(); closeQuietly(socket)

Java ShizukuHierarchyDumper.dumpWindowHierarchyForDisplay(compressed, maxDepth, targetDisplayId):
  windowCache = new SparseArray<WindowMeta>()
  roots = new LinkedHashSet<AccessibilityNodeInfo>()
  try:
    if SDK >= 30 && targetDisplayId != null:
      displays = automation.getWindowsOnAllDisplays()
      if displays == null:
        throw new IllegalStateException("windows unavailable")
      try:
        // 1) 先活跃根（保持与原实现一致的根顺序），严格按目标屏归属筛选并在异常/拒收/去重时回收
        active = automation.getRootInActiveWindow()
        if active != null:
          accepted = false
          w = null
          try:
            w = active.getWindow()
            belongs = (targetDisplayId == 0) ? (w == null || w.getDisplayId() == 0)
                                             : (w != null && w.getDisplayId() == targetDisplayId)
            if belongs:
              if w != null && active.getWindowId() != -1:
                windowCache.put(active.getWindowId(), WindowMeta(w.getDisplayId(), w.bounds))
              addRoot(roots, active)                 // 去重失败时由 addRoot 立即 recycle
              accepted = true
          finally:
            if w != null: w.recycle()
            if !accepted: active.recycle()
        // 2) 再收集目标屏窗口列表并缓存 WindowMeta
        list = displays.get(targetDisplayId)
        对 list 中每个 window:
          windowCache.put(window.getId(), WindowMeta(window.getDisplayId(), window.bounds))
          addRoot(roots, window.getRoot())
      finally:
        回收 displays 中全部屏幕的所有 AccessibilityWindowInfo
    return ShizukuHierarchyXml.dumpHierarchy(rotation, width, height, maxDepth, roots, adapterWith(windowCache))
  finally:
    回收 roots 中全部节点
```

### 5.2 1B `act(key)` 轻重验与 1C 并行编码时间轴

```text
1B act(key) 重验:
  revalidateKeyTarget(work, obs):
    检查撤权 / sessionForWork
    ProbeDisplay(5s) -> 不可用返回 503 display_unavailable
    fg = e.dev.Foreground(work.Ctx, session.Display.ID)   // 约 4-6 ms，派发前 0 次 dumpWindowHierarchy
    检查撤权
    if display.ID != 0 && fg.State == Present && fg.Package == ControlPackage:
      return 409 control_ui_on_virtual_display
    err = foregroundMatches(obs.Foreground, fg)
    if err == nil:
      return nil, nil, 0, nil                             // 直接派发 key (约 3 ms)
    // 仅对可交付拒绝码 (foreground_changed) 最佳努力补抓一帧供 deliverRejection 交付证据；
    // foreground_unknown 不在可交付白名单中，不白抓树。
    if deliverableRejection(err.Code) && !workRevoked(work) && work.Ctx.Err() == nil:
      cap, capErr = e.dev.Capture(work.Ctx, session.Display)
      if workRevoked(work) || work.Ctx.Err() != nil:
        return nil, nil, 0, stoppedActRevalidation()
      if capErr == nil:
        return &cap, nil, 0, err
    return nil, nil, 0, err

1C 带图观察 (observe/act image=true):
  var encodeCh <-chan imageEncodeOutcome // 默认 nil（无图/读图失败/无编码器时无生产者）
  if wantImage:
    attempt = readImage(sfid) -> raw source (约 250-350 ms)
    if workRevoked(work) || ctx.Err() != nil: return CodeStopped
    if attempt.read:                     // 严格仅读图成功时才启动编码与复核表面；读图失败保留 partial 树能力
      if attempt.err == nil && e.imaging != nil:
        启动单 goroutine -> imaging.Encode(sourceCopy, displayCopy, policy) -> encodeCh(buf=1)
      targetOK = verifyImageTarget(ProbeDisplay, ~8 ms)
      if workRevoked(work) || ctx.Err() != nil: return CodeStopped（无论成败均复检，不等待 encodeCh）
      if !targetOK:
        丢弃 attempt 并返回 503 display_unavailable（不等待 encodeCh）
  执行 captureSettledTree / captureTree
  if workRevoked(work) || ctx.Err() != nil || (coreErr != nil && coreErr.Code == CodeStopped):
    return CodeStopped（不等待 encodeCh；captureTree 取消映射的 CodeHierarchyFailed 亦被此门禁拦截）
  if encodeCh != nil:
    select:
      case res := <-encodeCh:
        if workRevoked(work) || ctx.Err() != nil: return CodeStopped
        applyImageEncodeOutcome(attempt, res)
      case <-ctx.Done():
        return CodeStopped
  沿既有路径执行空编码检查 / staleImage / base 最早源时间 / publishTreeAttempt 单点提交
```

### 5.3 2A `start` 控制同步即时唤醒与回推时间轴

```text
Go start(virtual):                       ControlService / AppShizukuBridge:
  PrepareShizukuDisplay(cmdId)  ──────▶  prepareDisplay(cmdId) 绑定 ShizukuDisplaySession (记录 prepEpoch)
                                ◀──────  writeReply(status="ok") + flush()
  command.Ready = true                   └─(writeReply 成功后) main.post -> onDisplayPrepared(cmdId, prepEpoch)
  waitForDisplay(work, session)               └─ 主线程验 !destroyed && foreground && !stopPending
                                                   && provider.hasPreparedDisplay(cmdId, prepEpoch)
                                              └─ DisplaySyncWakeScheduler(wakeGen++): 立即 requestImmediateSync()
                                ◀──────  POST /v1/control/sync (第 0 拍；若早 1ms 未带回，带代次跟拍 25ms/75ms)
  下发 create_display           ──────▶  finishSync(持 syncInFlight 直至 execute + publishState 结束，finally 按 syncId 释槽)
                                           └─ VirtualDisplayHost.create(cmdId)
                                                └─ 创建完成 -> finishDisplayCommand(...)
                                                     └─ pendingResults.put(...) -> requestImmediateSync()
                                ◀──────  POST /v1/control/sync (立即上报回执 + display)
  waitForDisplay 瞬间唤醒
  waitDisplayExists (40/80/150ms 步进)
  StartVirtual settle (MinDwell=100ms, 2 帧按屏抓树)
  -> 返回首观察（稳态预计从 ~2.8s 降至 ~0.5-0.8s）
```

### 5.4 2B `ShizukuUserService.run("command", ...)` 路由与 `BinderShellCommand` 流程

```text
run("command", arg, timeoutMs, stdoutPfd, stderrPfd):
  1. 既有 isAppListCommand / proc_stat 分支不变
  2. argv = ShizukuServiceRules.parseCommand(arg, serviceUid); null -> RESULT_REJECTED
  3. deadline = elapsedRealtime() + timeoutMs
  4. rc = FALLBACK_TO_PROCESS
     if isBootIdCommand(arg):
       rc = tryReadBootId(stdoutPfd, stderrPfd)            // 写前失败回退；写中失败 RESULT_UNKNOWN
     else if prop := resolveSystemPropertyName(arg); prop != null:
       rc = tryReadSystemProperty(prop, stdoutPfd, stderrPfd) // 写前空/异常回退；写中失败 RESULT_UNKNOWN
     else if dumpSpec := resolveBinderDumpSpec(arg); dumpSpec != null:  // 含 dumpsys activity recents
       rc = tryRunBinderDump(dumpSpec, deadline, stdoutPfd, stderrPfd)
     else if inputSpec := resolveBinderInputSpec(arg); inputSpec != null:
       rc = tryRunBinderInput(inputSpec, deadline, stdoutPfd, stderrPfd)
     else if shellSpec := resolveBinderShellSpec(arg); shellSpec != null:
       rc = tryRunBinderShellCommand(shellSpec, deadline, stdoutPfd, stderrPfd)
     if rc != FALLBACK_TO_PROCESS:
       return rc
  5. // 直调向回退交接的统一剩余预算闸口（交接时预算耗尽则直接结束不进入 runProcess）
     remaining = deadline - elapsedRealtime()
     if remaining <= 0:
       closeQuietly(stdoutPfd); closeQuietly(stderrPfd)
       return RESULT_UNKNOWN
     return runProcess(new ProcessBuilder(argv), (int) remaining, stdoutPfd, stderrPfd, ...)
```

---

## 6. 实现方案

### 6.1 接口与文件

| 文件 | 改动 |
| --- | --- |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java` | 新增 `WindowMeta` 帧内 `SparseArray` 缓存与 `dumpWindowHierarchyForDisplay(compressed, maxDepth, targetDisplayId)`；按屏收集窗口并在 `finally` 回收全屏窗口；`AndroidNodeAdapter` 查缓存后回退 `node.getWindow()` |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java` | 新增受控查询参数解析与校验规则（供纯 JVM 单测）；抽取受控错误分类器供 `/jsonrpc/0` 与 `/hierarchy` 共用 |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Main.java` | 注册 `GET /hierarchy` 原始 XML 端点；`Acceptor` 切为有界守护线程池 + HTTP/1.1 Keep-Alive 循环（空闲 30s + 单请求 15s 截止） |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java` | `BinderDumpSpec` 补入 `dumpsys activity recents`；新增 `BinderShellSpec` / `resolveBinderShellSpec`、`isBootIdCommand`、`resolveSystemPropertyName` |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuBinderCommandRunner.java` | 新增纯 Java 单锁状态机（同构 `ShizukuBinderInputRunner`，支持 `beginInvoke`、`onOverflow`、`awaitTerminal`、退出码归一化） |
| `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java` | 新增 `BINDER_CMD_POOL`、`tryRunBinderShellCommand`、`BinderShellTask`、`tryReadBootId`、`tryReadSystemProperty`，接入 `run("command", ...)` |
| `android-control/app/src/main/java/com/mobileuse/vnext/DisplaySyncWakeScheduler.java` | 新增纯 Java 唤醒与有界跟拍状态机（`[25ms, 75ms]`，含完成/失败/撤权/换实例取消） |
| `android-control/app/src/main/java/com/mobileuse/vnext/{ControlApplication.java,ControlService.java,AppShizukuBridge.java,SelfDeployShizuku.java}` | `ControlService` 补 `syncRequested` 合并位与即时回推；`AppShizukuBridge` 在 `prepare_display` 回复 flush 后通知 `ControlService` 触发 `DisplaySyncWakeScheduler` |
| `internal/android/{rpc.go,device.go}` | 新增 `fetchHierarchy` 走 `GET /hierarchy`（仅 `404` 回退 `/jsonrpc/0`），`Capture` 切入 `fetchHierarchy` |
| `internal/android/{execution.go,shizuku.go}` | 新增 `EnsureReceiptCapability` 同代次复用已验证 `capability`，`ExecutionIdentity` 改调它；保留 `VerifyReceiptCapability` 显式校验 |
| `internal/engine/act.go` | `revalidateActTarget` 为 `operation.Type == "key"` 接入 `revalidateKeyTarget`（`ProbeDisplay + Foreground`，失配时补抓证据） |
| `internal/engine/capture.go` | `captureAndPublishWithSettle` 在 `wantImage` 读图后启动纯 CPU 后台 `encodeImage` 与 `verifyImageTarget`/抓树并行；`waitDisplayExists` 改渐进步长 `[40ms, 80ms, 150ms]` |
| `internal/engine/{settle.go,openapp.go}` | 新增 `SettlePolicies.StartVirtual`（默认 `MinDwell: 100ms`，未配置回退 `Start`）；`OpenApp` 校准为 `InitialDelay: 150ms, MinDwell: 300ms`；`openapp.go` 4 处派发点记录 `work.SettleAnchor` |
| `release/versions.json` 及生成文件 | 递增 `release_version` `0.62.0 → 0.63.0`、`contract_version` `47 → 48`、`android_version_code` `64 → 65` |
| `android-control/app/src/test/...`、`android-control/test.ps1`、`internal/android/*_test.go`、`internal/engine/*_test.go` | 补齐全部单测与反向对照用例 |
| `README.md`、`docs/{architecture.md,interface.md,control-protocol.md,release.md,runbook.md,benchmark.md}` | 同步层级抓取端点、按键轻重验、并行编码、控制同步唤醒、系统命令直调与 `StartVirtual`/`OpenApp` 策略表述 |

### 6.2 配置与取值

- **全部为服务/组件内部固定策略，不暴露给调用方请求字段**：
  - `ShizukuU2Main`：`MAX_CONNECTIONS = 8`、`KEEP_ALIVE_IDLE_TIMEOUT_MS = 30_000`、`SOCKET_TIMEOUT_MS = 15_000`、`MAX_RESPONSE_BYTES = 64 MiB`；
  - `DisplaySyncWakeScheduler`：跟拍延迟 `{25, 75}` ms（两次跟拍延时合计 `100 ms`，最多两次，各自从上一拍同步完成回调起算）；
  - `waitDisplayExists`：轮询步进 `{40, 80, 150}` ms；
  - `ShizukuUserService`：`BINDER_CMD_POOL` `core=0, max=4, keepAlive=30s, SynchronousQueue`；`boot_id` 读取上限 `128 B`；`SystemProperties` 值上限 `1024 B`；
  - `SettlePolicies.StartVirtual`：`MinSamples: 2, MaxSamples: 4, MinDwell: 100ms, MaxBudget: 1500ms`（满足通用 `policy.validate()`：`100ms < 1500ms`，选值余量 `1400ms`）；
  - `SettlePolicies.OpenApp`：`MinSamples: 2, MaxSamples: 5, InitialDelay: 150ms, MinDwell: 300ms, MaxBudget: 3000ms`（满足通用 `policy.validate()`：`450ms < 3000ms`，选值余量 `2550ms`）。

### 6.3 日志与可观测性

- 不新增敏感日志字段，严格遵守日志白名单（硬约束 10）：不记录节点树 XML、属性值、`boot_id`、`serialno`、命令参数原文或响应正文；
- 复用既有事件：`android.capture.done`（可见单帧抓树 `ms` 降幅）、`observation.settle`、`observation.quality`、`control.command_delivered`、`control.create_result`。

### 6.4 与既有不变式的关系

| 不变式 | 影响 |
| --- | --- |
| 唯一权威（硬约束 1） | 无改变：控制端仍只上报本地事实与执行服务端下发命令；`ShizukuU2Main` 与 `ShizukuUserService` 无会话权威 |
| STOP 不等待（硬约束 2） | 无退化：并行 `encodeImage` 在 STOP 时不等待 `encodeCh` 直接返回 `CodeStopped`；`ControlService` 的 `stopWorker` 仍独立于 `syncWorker` 与 `DisplaySyncWakeScheduler`；`waitDisplayExists`、`InitialDelay` 与 `BinderShellCommand` 均绑定上下文/截止 |
| 单向消费与提交条件化（硬约束 3/4） | 无改变：观察认领、单点提交、显示代次与 `CaptureMaxAge`/`ImageMaxSpan` 校验全部保持 |
| 状态锁短小与单车道（硬约束 5） | 无改变：Shizuku 桥保持单车道；`encodeImage`、`fetchHierarchy`、重验与唤醒均在锁外执行 |
| 严格接入与三态省略（硬约束 6/7） | 无改变：`/api/*` 字段与 JSON 解码零变更；`/hierarchy` 采用严格查询参数白名单 |
| 事实分层与防写重放（硬约束 8） | 加强：写操作 `BinderShellSpec(mutating=true)` 一经进入 `invoke` 绝不回退子进程；`act(key)` 不降级事实分层 |
| 恢复屏障与日志白名单（硬约束 9/10） | 无改变：不接触账本格式；`boot_id`/`serialno`/XML 均不进日志或错误 |
| 单一版本源（硬约束 13） | 遵守：只在 `release/versions.json` 递增三元组并由 `scripts/generate-version.ps1` 生成常量 |

### 6.5 契约与文档影响

- `/api/*` 与 `/v1/control/sync` JSON 结构、错误码、14 工具目录均**不改变**；
- 因调整默认 `SettlePolicies`（新增 `StartVirtual` 并校准 `OpenApp`），共同 `contract_version` 递增至 `48`（发行 `0.63.0`，`android_version_code` `65`）；
- 需同步更新 `README.md` 与 `docs/{architecture.md,interface.md,control-protocol.md,release.md,runbook.md,benchmark.md}`，并在提交前通过硬约束第 15 条独立只读文档审计。

---

## 7. 预期效果与能力边界

### 7.1 能治什么

- **层级抓取（1A）**：消除空屏/轻页的跨屏白扫（空虚拟屏 `~132 ms → ~15–30 ms`）与重页每节点 `node.getWindow()` IPC（设置页单帧预计从 `~370 ms` 显著压低），并将每次 `act` 的 3–5 帧收益成倍放大；
- **`act(key)`（1B）**：正常路径前重验从 1 帧全量抓树降至 0 帧抓树（`~5 ms` 前台核对），搭配 1A 预计把设置页 `act(key)` 从 `~1100 ms` 压半；
- **带图观察（1C）**：将 `~33 ms` 缩图+JPEG 编码从 `observe(image=true)` / `act(image=true)` 关键路径上隐藏；
- **`start`（2A + 2B + 2C）**：消除 ~1.0–1.5 s 控制同步双拍空等、~195 ms 子进程与重复自检、以及 ~200 ms 空屏静默，稳态虚拟屏 `start` 预计从 `~2.77 s` 降至 `~0.5–0.9 s`；
- **`app.open`（2B + 2C + 1A）**：消除 `~150–190 ms` `am`/`cmd package` fork 税与 `OpenApp` 撞转场反弹，复用预计从 `~1.1–1.3 s` 降至 `~0.4–0.6 s`，冷启预计从 `~2.0–2.4 s` 降至 `~0.9–1.3 s`。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| `snap` / `watch` 的核心抓帧耗时（`~250 ms`） | 裸 `/system/bin/screencap -d <sfid>` 本身占 `~247–276 ms`，本提案不替换 `screencap` 底层 |
| `act` 后置 `settle` 固定静默下界（`Act` `200+260 ms`、`ActGesture` `500+175 ms`） | 本提案不修改 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit` 收敛参数，也不引入无收敛快速模式 |
| 重页面自身在目标屏内的 `AccessibilityNodeInfo` 遍历与子进程渲染耗时 | 1A 消除跨屏和 `getWindow()` 后，目标屏自身的 Android 无障碍节点树遍历仍取决于目标 App 节点数与主线程响应速度 |
| Agent 连续多步短动作（如连按多键/计算器连点）的跨步 LLM RTT 与逐次重验/收敛 | 需批量/连击协议，属非目标 |
| 首次冷启进程或冷启重型 App 本身的初始化耗时 | 取决于系统拉起 `u2` 进程、虚拟屏 Surface 分配及目标 App 冷启动速度 |

### 7.3 成本

- **内存**：`ShizukuHierarchyDumper` 帧内 `SparseArray<WindowMeta>` 仅几百字节，帧末即弃；`ShizukuU2Main` 最多保留 8 条空闲 loopback socket（30s 超时回收）；`ShizukuUserService` 新增最多 4 条守护线程 `BINDER_CMD_POOL`（30s 空闲回收）；
- **CPU**：带图观察中若 `verifyImageTarget` 失败或 STOP 取消，已启动的单次 `encodeImage` 会额外消耗 ~33 ms 后台 CPU 后自然丢弃（极小概率错误路径）；
- **隔离边界微调**：`act(key)` 派发前仅通过 `Foreground` 拦截虚拟屏控制端前台，不再额外扫描非前台隐藏节点（后置观察仍全量扫描）。

---

## 8. 验证计划

### 8.1 单元测试

| 用例 | 期望 |
| --- | --- |
| **1A JVM**：`ShizukuHierarchyXmlTest` 查询参数校验（合法/缺失/重复/未知键/越界）与错误分类闭集；帧内 `windowCache` 命中次数断言（200 节点仅查窗口元 1 次而非 200 次，未命中回退并缓存）；按屏根筛选（多屏、重复根、活跃根归属不明/抛错/去重回收、`displays == null` 报错不伪造空屏）；纯 Java 生产连接循环验证首请求单一 15s 截止、部分首行、带正文 `GET` 拒回 `400`、已认证复用 30s 空闲与跨请求截止重置、错误后关闭与正常 Keep-Alive 复用 | 全部合法与非法边界通过；**反向对照**：去掉缓存时 `getWindow()` 调用次数等于节点数断言必失败 |
| **1A Go**：`internal/android/rpc_test.go` 验证 `Capture` 优先走 `GET /hierarchy?display=<id>&compressed=1&max_depth=50`、直读原始 XML、`404` 沿 `min(父截止, captureTimeout)` 总预算与同一端点快照回退 `/jsonrpc/0`（含较长父截止 + 临近抓树截止才返回 `404` 场景）、`500` 受控分类映射，以及重定向/`401`/`405`/坏响应/取消均不触发回退 | 全通过；**反向对照**：去掉 `GET /hierarchy` 优先路径时断言命中 `/hierarchy` 必失败 |
| **1B Go**：`internal/engine/act_key_test.go` 按派发前后分段计数，验证 `act(key)` **派发前重验阶段 `Capture` 调用次数为 `0`**（仅 `ProbeDisplay + Foreground`，后置观察照常抓树）；虚拟屏 `Foreground.Package == ControlPackage` 拒回 `control_ui_on_virtual_display`；`foreground_changed` 时补抓 `Capture` 交付拒绝证据（含合法空屏与不可用帧/超时保留原拒绝及既有恢复投影、补抓期间撤权按 stopped 结算）；`foreground_unknown` 不补抓；`tap`/`long_press`/`text`/`swipe`/`scroll` 仍必走各自完整重验入口 | 全通过；**反向对照**：去掉 `revalidateKeyTarget` 时 `act(key)` 派发前抓树计数 `== 0` 必失败 |
| **1C Go**：`internal/engine/visual_test.go` 使用可控同步桩验证 `encodeImage` 与 `verifyImageTarget`/刷新树**真实并发重叠**（阻塞编码直至进入抓树，证明未串行）；验证**调用已进入 `encodeCh` 汇聚等待后触发 STOP** 立即返回 `CodeStopped`、验证 `verifyImageTarget` 失败及普通 `captureTree` 取消早退不挂住、覆盖无生产者分支（无图/读图失败/编码器缺失，并断言读图失败时**省略第二次 `ProbeDisplay`** 且仍交付带图像错误的 `partial` 观察）、验证树失败仍正常等待并交付只读图且已确认 `act` 的 `OutcomeExecuted` 保留 | 全通过（含并发安全验证）；**反向对照**：串行实现会在“编码等抓树先开始”的屏障用例中超时失败 |
| **2A JVM**：`DisplaySyncWakeSchedulerTest` 验证 `onPrepared` 准入校验（已 flush 并入队 → 原 preparation 被清理 → 消费旧通知不建档不发同步）、首拍未到按 `25ms/75ms` 最多跟拍 2 次、带 `(commandId, wakeGen, commandEpoch)` 代次校验、在命令已下发/已执行/换实例/STOP/失活/销毁/失败时主动失效取消旧跟拍；验证 `syncInFlight` 覆盖完整 `finishSync` 后按 `syncId` 释放并排空 `syncRequested`；验证“同步在途 → STOP 换代 → 旧请求失败 → 释放同步槽且下一拍可发送，同时独立 STOP 请求照常派发” | 全通过；**反向对照**：去掉 `syncRequested`、按 `syncId` 释槽或 `onPrepared` 准入校验时用例必失败 |
| **2A Go**：`internal/engine` 验证 `waitDisplayExists` 渐进步长 `[40ms, 80ms, 150ms]` 与 `ctx` 取消即退 | 全通过 |
| **2B JVM & Go**：`ShizukuRulesTest` 与 `ShizukuBinderCommandRunnerTest` 覆盖 8 条 `BinderShellSpec`（由已校验 `argv` 派生）与 `mutating` 标记、`dumpsys activity recents` 并入 `BinderDumpSpec`、`boot_id` 与 4 条 `getprop` 白名单；覆盖单锁 `BinderCommandRunner` 的统一绝对截止与事实到达时刻校验（拒绝迟到 EOF）、`beginInvoke` 截止门禁、**中断发生在 `beginInvoke` 前封闭派发使远端调用次数为 `0` 且恢复中断标志**、双事实早/晚到达、“一条流仍等 EOF 另一条先溢出”立即返回 `RESULT_OVERFLOW`、drain I/O 失败判 `RESULT_UNKNOWN`、`writeAttempted` 防首次写失败误回退、只读双管零写入回退 vs 写操作 `CALL_FAILED`（含事务内 `InvocationTargetException`）回退计数为 `0`、建管/池拒绝清理受剩余预算限制、直调回退交接时预算耗尽不进入 `runProcess` 与 POSIX 退出码归一化；Go 侧 `launch_test.go` 钉住 `am start -W` 非零退出（`LaunchRejected`）与 `exit=0` 加 `Status: timeout`（`LaunchUnknown`）映射 | 全通过；**反向对照**：允许写操作 `CALL_FAILED` 回退、允许迟到 EOF、中断未封闭 `beginInvoke` 或已触发 `writeAttempted` 仍回退时测试必失败 |
| **2B Go**：`internal/android/shizuku_test.go` 保留既有坏/缺失/不受信 UID 拒绝测试，并验证 `ExecutionIdentity` 同代次第二次调用 `KindVerify` 计数不变（复用）；遇 `RunReceipted` `unknown` / `InvalidateReceiptCapability` / `lockOrMatchUID`（缺失、不受信、漂移）后强制重验；新代次首次必验；旧代次迟到失效不影响新代次；同代次迟到校验结果遇 `capEpoch` 变化（含 UID 失效交错）不提交且返回受控未验证错误；未实现 `EnsureReceiptCapability` 的测试桩透明退回 `VerifyReceiptCapability` | 全通过；**反向对照**：每次都重发 `KindVerify`、跳过 `lockOrMatchUID` 或 UID 拒绝未递增 `capEpoch` 时用例必失败 |
| **2C Go**：`internal/engine/settle_test.go` 与 `app_lifecycle_test.go` 验证 `StartVirtual` 默认 `MinDwell=100ms`、主屏 `Start` 保持 `300ms`、按首观察会话快照 `Mode` 分流且零值回退 `Start`；验证 `OpenApp` 默认 `InitialDelay=150ms, MinDwell=300ms`、`Validate()` 通过、以及 `app.open` 四处派发确认点均记录 `SettleAnchor` 扣除核验耗时 | 全通过；**反向对照**：去掉 `SettleAnchor` 或 `StartVirtual` 分流时用例必失败 |

### 8.2 实机/系统级

按 [AGENTS.md](../../../AGENTS.md) 第 19 条与第 24 条，由主代理亲自完成三项发布交付与最小实机闭环（Redmi `24117RK2CC`，Android 16，虚拟屏）：
1. **干净树构建与双清单核验**：在实现提交落盘且 `git status --short` 干净后，执行 `scripts/build-release.ps1`、`scripts/verify-manifest.ps1 -Manifest build/release/manifest.json`、`scripts/build-host-tools.ps1`、`scripts/build-host-tools.ps1 -VerifyOnly`、`scripts/generate-version.ps1 -Check` 全部 `PASS`；
2. **手机单 APK 覆盖安装**：`adb install -r build/release/control.apk`，核验 `versionName=0.63.0`、`versionCode=65`、`/health` 返回 `contract_version=48`、`firstInstallTime` 不变、App 私有数据与原凭据保留；
3. **变更最小实机闭环、写命令语义核验与同口径耗时记录**（不设绝对毫秒卡点，如实记录对照 0.62.0 基线）：
   - 3–4 轮 `start` + `end`（验证虚拟屏唤醒与 `StartVirtual`）；
   - 空虚拟屏、`probe`、`com.android.settings` 的 `observe(full)`、`observe(image=true)`、`snap`、`act(key DPAD_RIGHT)`、`act(key, image=true)`、`act(tap)`、`act(text)`、`act(scroll)`；
   - 写命令语义闭环：`app.open(settings)` 与 `app.open(probe)` 冷启（核验 `Status: ok` → `LaunchAccepted` 与任务归属）与复用（核验 `am task focus` 置前与 `reused=true`）、`app.close`（核验 `am stack remove` 任务与 recents 清理）；若主屏存在受控可移栈测试任务，一并验证 `app.claim`/`app.handoff`（`am display move-stack`），否则在验证记录中写明前置条件与是否执行；
   - 差分取证：内核 `sched_process_exec` 追踪确认命中直调样本的 `start` + `app.open` + `app.close` 过程中 `/system/bin/wm`、`/system/bin/am`、`/system/bin/cmd` 的 exec 次数为 `0`（阳性对照走 `/api/shell`）；若样本发生合法本地前拒回退，另行记录直调与回退归因；
4. **Windows 主机探针替换与独立验证**：按 [docs/runbook.md](../../../docs/runbook.md#L73) 经双 `adb forward`（服务端口 + HTTP MCP 端口），以同源构建替换的 `./build/mcp-probe.exe -transport http-remote -config <临时配置> -result-mode text -manifest build/release/manifest.json -manifest build/host-tools-manifest.json` 独立验证并取得 `RESULT PASS`；
5. **责任边界**：依赖 Agent 宿主的配置与重连由用户处理，记录严格区分磁盘产物替换、独立探针验证与依赖方切换。

### 8.3 记录

写入 `maintenance/verification/display-scoped-hierarchy-sync-wake-and-binder-commands.md`，注明实现提交、构建与清单哈希、主机/设备环境、全量测试脚本（`scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`）与实机命令和真实结果。

---

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 提案合并方式 | 第一部分（1A/1B/1C）与第二部分（2A/2B/2C）合并为一份提案一次性交付 |
| `boxResampleSource` 多线程 | 不做（真机 arm64 2–4 核实测反退化，单线程仅 `12.63 ms` 并由 1C 隐藏） |
| `ShizukuU2Main` 抓树协议 | 新增 `GET /hierarchy` 按屏直出原始 XML，保留 `/jsonrpc/0` 兼容；Go 侧仅 `404` 回退 `/jsonrpc/0`；服务端补齐有界线程池 + HTTP/1.1 Keep-Alive |
| `act(key)` 重验边界 | 仅 `key` 走 `ProbeDisplay + Foreground`（加虚拟屏前台包检查），失配时补抓树交付拒绝证据 |
| `start` 控制同步唤醒 | 不做服务端长轮询；采用 `ControlService` `syncRequested` 即时回推 + `PrepareShizukuDisplay` 回复 flush 后唤醒与 `[25ms, 75ms]` 有界跟拍 |
| `ShizukuUserService` 直调范围 | `BinderShellSpec` 覆盖 4 条只读 + 4 条写 `am`/`wm`/`cmd package`（写禁跨边界回退，只读 0 字节前回退）；`dumpsys activity recents` 并入 `BinderDump`；`boot_id` 与 4 条 `getprop` 进程内直读（失败/空值回退） |
| `ExecutionIdentity` 自检 | 同代次 `session.capability() == true` 时复用，显式 `VerifyReceiptCapability` 语义不变 |
| 默认收敛与版本号 | 新增 `StartVirtual(MinDwell=100ms)`、`OpenApp(InitialDelay=150ms, MinDwell=300ms)` + `SettleAnchor`；版本递增 `0.63.0 / contract 48 / vc 65` |

### 9.2 未决

无。所有范围、取值、回退边界与契约版本号均已在讨论与真机摸底后关闭。

---

## 10. 实施顺序

1. **步骤 1（可与步骤 2/3 并行）：1A Java 层级采集与 Keep-Alive + Go `fetchHierarchy`**
   - 实现 `ShizukuHierarchyDumper` 帧内 `windowCache` 与按屏采集、`ShizukuHierarchyXml` 参数校验与错误分类、`ShizukuU2Main` `GET /hierarchy` + 有界线程池 + Keep-Alive，以及 `internal/android/{rpc.go,device.go}`；补齐 JVM 与 Go 定向单测。
2. **步骤 2（可与步骤 1/3 并行）：2B `ShizukuUserService` 进程内直调扩展与 `ExecutionIdentity` 复用**
   - 实现 `ShizukuServiceRules` 白名单、`ShizukuBinderCommandRunner`、`ShizukuUserService` 管道执行器与 `boot_id`/`SystemProperties` 直读，及 `internal/android/{execution.go,shizuku.go}`；补齐 JVM 与 Go 定向单测。
3. **步骤 3（可与步骤 1/2 并行）：2A 控制同步即时回推与唤醒**
   - 实现 `DisplaySyncWakeScheduler`、`ControlService` `syncRequested` 与即时回推、`AppShizukuBridge`/`SelfDeployShizuku`/`ControlApplication` flush 后唤醒，以及 `capture.go` `waitDisplayExists` 渐进步长；补齐 JVM 与 Go 定向单测。
4. **步骤 4：1B `act(key)` 轻重验 + 1C 并行 `encodeImage` + 2C `StartVirtual`/`OpenApp` 收敛与 `SettleAnchor`**
   - 修改 `internal/engine/{act.go,capture.go,openapp.go,settle.go}`，补齐定向单测与反向对照用例。
5. **步骤 5：版本源递增与正式文档同步**
   - 更新 `release/versions.json`（`0.63.0 / 48 / 65`）并运行 `scripts/generate-version.ps1`；同步更新 `README.md` 与 `docs/*.md`。
6. **步骤 6：代码收敛、全量测试与独立文档审计**
   - 交独立只读审查者审阅实现；按第 15 条交独立只读文档审计者审计 `docs/` 至 `CLEAN`；
   - 由主代理集中运行 `scripts/test-nonengine.ps1`、`scripts/test-engine.ps1`、`android-control/test.ps1`、`go vet ./...`、`linux/arm64` 交叉编译、`scripts/generate-version.ps1 -Check` 与 `git diff --check`。
7. **步骤 7：实现提交（保持干净树）→ 构建发版 → 实机闭环 → 归档提交**
   - 将全部代码、测试、文档与仍处于 `提案，未实现` 状态的本提案文件一并纳入实现提交，确保工作树完全干净（满足 `build-release.ps1` / `build-host-tools.ps1` 干净树门禁）；从同一实现提交构建并核验手机 APK 与 Windows `build/mcp-probe.exe` 双清单；覆盖安装真机并完成最小实机闭环、exec 差分取证与双 `-manifest` 独立探针验证；写入验证记录并将本提案移入 `maintenance/proposals/implemented/` 补写 §11 后提交归档。

---

## 11. 实现结果（归档时补写）

实现提交：`dbb1998045ea78f0e8802c634b7e70a8a5440ee4`。实现与验证记录：[display-scoped-hierarchy-sync-wake-and-binder-commands](../../../maintenance/verification/display-scoped-hierarchy-sync-wake-and-binder-commands.md)

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 1A 按屏层级抓取 | `ShizukuHierarchyDumper.dumpWindowHierarchyForDisplay` 按目标屏筛选活跃根与窗口列表、帧内 `WindowMetaCache`、双层 `finally` 回收；`ShizukuHierarchyXml.WindowMeta/WindowMetaCache/lookupWindow` 与严格查询参数/错误分类；`ShizukuU2Http` 纯 Java 连接循环 + `ShizukuU2Main` `GET /hierarchy`、有界守护线程池、HTTP/1.1 Keep-Alive；`internal/android/rpc.go fetchHierarchy`、`device.go Capture` 优先原始端点并仅 404 回退。 |
| 1B `act(key)` 轻重验 | `internal/engine/act.go revalidateActTarget` 对 `key` 分流到 `revalidateKeyTarget`：显示探测 + 前台核对（虚拟屏控制 App 前台拒绝），正常路径 0 次抓树；仅 `foreground_changed` 补抓一帧证据。 |
| 1C 并行编码 | `internal/engine/capture.go imageEncodeOutcome/awaitImageEncode`；`captureAndPublishWithSettle` 读图后启动单个后台编码，与 `verifyImageTarget`、收敛/树读取并行；STOP/取消不等待。 |
| 2A 控制同步唤醒 | `DisplaySyncWakeScheduler`（25/75ms 有界跟拍、代次/控制代次/命令身份、取消与失效）；`ControlService` `syncRequested`、`activeSyncId` 跨代释槽、命令完成/取消/显示丢失即时回推、`onPrepared` 注册代次准入；`AppShizukuBridge` 在 `writeReply` flush 后通知，`SelfDeployShizuku` 提供 `hasPreparedDisplay/preparedDisplayEpoch`；`waitDisplayExists` 40/80/150ms。 |
| 2B 进程内直调 | `ShizukuServiceRules` 8 条 `BinderShellSpec`（4 只读/4 写）、`dumpsys activity recents`、`boot_id`/4 条 `getprop` 白名单；`ShizukuBinderCommandRunner` 单锁终态；`ShizukuUserService` `BINDER_CMD_POOL`、`tryRunBinderShellCommand`、`tryReadBootId`、`tryReadSystemProperty` 与统一剩余预算闸口；`internal/android` `EnsureReceiptCapability`、`capEpoch`、失效路径统一递增。 |
| 2C 收敛校准 | `SettlePolicies.StartVirtual`、`OpenApp` 150ms/300ms 默认与 `Validate`；`settlePolicyForSession` 按会话模式分流；`openapp.go` 四处派发确认点写 `SettleAnchor`。 |
| 版本与文档 | `release/versions.json` 0.63.0/48/65 与生成常量；README 与 `docs/{architecture,interface,control-protocol,release,runbook,benchmark,client,quickstart,integration,mcp}.md` 同步；两份清单与独立探针 PASS。 |
| 测试/发布 | 新增 JVM 与 Go 定向用例与反向对照；`test-nonengine`/`test-engine`/`android-control`/`go vet`/`linux-arm64` 全过；手机覆盖安装、tracefs 差分与 Windows 探针见验证记录。 |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| 帧内缓存容器 | 由提案的 `SparseArray<WindowMeta>` 改为纯 Java `WindowMetaCache`（`HashMap`），以便宿主机 JVM 单测证明单帧命中；仍是帧内局部、帧末即弃，语义不变。 |
| 唤醒调度代次 | `onPrepared` 调度纪元使用控制 `commandEpoch`，`prepEpoch` 只用于 `hasPreparedDisplay` 准入；使同步响应可按控制代次匹配，旧代次失败不清除新唤醒。 |
| HTTP 首请求截止 | 在 `accept()` 记录绝对截止并传入连接循环，避免慢调度 worker 重获 15 秒；测试覆盖 5 秒迟到只得 10 秒。 |
| 原始 XML 严格性 | 额外拒绝第二个顶层元素与根外非空白文本（提案仅要求异根）；返回受控 `hierarchy_failed`，不合成空屏。 |
| 跟拍排程 | 25/75ms 跟拍由成功同步完成回调排程；新跟拍取消旧回调，耗尽即失效；旧代次失败仅在确有合并请求时补发。 |
| `app.claim`/`app.handoff` 实机 | 未执行：本次会话主屏无受控可移栈任务；JVM 白名单/runner 与 `am display move-stack` 路径单测覆盖，`app.open`/`app.close` 的写命令已实机闭环。 |
| ROM 本地前拒回退 | 未触发：本次所有直调均成功；只读零写入前回退与写操作不回退由 runner 单测覆盖。 |

---

## 附：本提案不改变的事项

- `/api/*` 全部 14 个工具的请求/响应 JSON 字段、错误码、`error.details` 键与工具目录结构；
- `/v1/control/sync` 与 `/v1/control/stop` 的 HTTP 路径、JSON 字段与独立停止通道；
- 恢复账本格式版本 v5 及 0.62.0 会话级 UI 账本锚点语义；
- 固定制品 `third_party/uiautomator/u2.jar` 与 `ShizukuHierarchyDumper` 中的 `waitForIdle()` 调用；
- AF_UNIX 桥协议（`MU04C`/`MU04D`）的单车道串行模型与 `IShizukuUserService.aidl` 接口签名；
- `tap`、`long_press`、`text`、`swipe`、`scroll` 的完整前置重验逻辑、`SetTextOnDisplay` 前的 `CheckShizukuPermission` 校验，以及 `Act`/`ActGesture`/`ActTextWrite`/`ActKeyEdit`/`AppAction` 默认收敛参数；
- `internal/imaging` 的 `boxResampleSource` 单线程算法、`ImageMaxLongSide`/`ImageQuality`/`MaxImageBytes`/`ImageMaxSpan` 预算与 `/system/bin/screencap -d <sfid>` 抓帧底层；
- `internal/eventlog` 日志白名单边界与 `notify` 消息边界。
