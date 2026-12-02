# 提案：同一单 APK 自适应 Shizuku Root/Shell 双模式与热切换

状态：已实现（实现提交 `f0c742b`、`2a970ad`，`2026-12-03`）。
实现与验证记录：[shizuku-root-and-mode-switching.md](../../verification/shizuku-root-and-mode-switching.md)。
基线提交：`ccfaea503e1294fd205f256e1662ec3651b7fb9e`（分支 `master`，`2026-12-03`）。
适用范围：`cmd/device-service`、Shizuku 设备桥接与原语（Go + Java 控制 App）、受管 `shell`（`root=false/true`）、Shizuku 虚拟屏准备与创建、控制界面`接入信息 -> 组件状态`抽屉及运行详情抽屉、受影响正式文档同步（实现提交前仅对改动文档做定向独立审计）。
影响范围：`internal/device`、`internal/android`、`internal/android/shizuku`、`internal/engine`、`internal/store`、`cmd/device-service`、`android-control/app`、`android-control/tests`、`android-control/web`、`release/versions.json`（及 `scripts/generate-version.ps1` 生成文件）、`docs/interface.md`、`docs/architecture.md`、`docs/phone-operations.md`、`docs/runbook.md`。
契约（`/api/*` 字段与 `contract_version`）：不改变字段名与 `contract_version`（维持 `37`）；仅按当前已认证 Shizuku 代次的真实权限动态放行或按现有 `409 root_unavailable` 拒绝 `POST /api/shell` 的 `root=true`，并澄清 `root=false` 的当前后端语义。

本文引用的函数名、行号、常量与默认值均以该基线提交为准；实现落地前若代码已前进，
须按当时的 `HEAD` 重新核对（重点：`internal/android/shizuku.go`、`internal/android/shell.go`、
`internal/engine/shell.go`、`android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuUserService.java`、
`android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java`）。

---

## 0. 摘要

本仓库在[07-single-apk-deployment-and-release.md](shizuku-self-deploy/07-single-apk-deployment-and-release.md) 交付了仅含 Shizuku Shell（`UID 2000`）的单 APK，而在[redmi-0.46.0-shizuku-shell-deployment-and-stop-sync-422.md](../../verification/redmi-0.46.0-shizuku-shell-deployment-and-stop-sync-422.md) 实机验证中已确认：当手机上的 Shizuku 以 Root 模式（`UID 0`）运行时，`ShizukuUserService` 会以 `UID 0` 启动并被当前代码中的多处 `UID 2000` 硬校验拒绝。同时，`/data/local/tmp/` 固定目录在 `UID 0 <-> UID 2000` 切换时存在双向文件属主锁死风险，`UID = 0` 还与现有 Java/Go 层的默认“未就绪/失败哨兵值 `0`”发生碰撞。

本提案选定**对称双 UID 信任集合 `{0, 2000}` + 按传输代次（`TransportGeneration`）绑定运行身份与能力 + 按 UID 分域 `/data/local/tmp` 路径 + 接入卡片组件抽屉实时展示模式**路线：使同一单 APK 原生兼容 Shizuku Root（`UID 0`）与 Shell（`UID 2000`）两种模式，并在不停机热切换或重启冷切换时自动撤权旧会话、按新代次重新核验权限与切换工作目录。本提案不引入外部 `su` 调用，不新增独立原生二进制降权包装器，不改变 `/api/*` 契约结构与 `contract_version`。

## 1. 问题

### 1.1 现象与代价

1. **Shizuku Root 模式启动直接被拒**：在已 root 设备上将 Shizuku 设为 Root 模式后，虽然 Shizuku 已向 `com.mobileuse.vnext` 授权，但 `device-service` 的 `prepareShizuku`（[shizuku.go](../../../cmd/device-service/shizuku.go#L74-L88)）在调用 `ExecutionIdentity` -> `VerifyReceiptCapability` 时收到 `UID = 0`，因不符合 `shizukuUID = 2000` 而返回 `availability` 错误并每 5 秒无限重试，设备永远无法就绪。
2. **即便放过 `VerifyReceiptCapability`，虚拟屏与 `shell(root=true)` 仍无法工作**：显示辅助 `ShizukuDisplayService` 构造器直接抛 `display_helper_uid_rejected`；`ShizukuDisplaySession` 拒绝 `uid != 2000`；`VirtualDisplayHost` 按 `2000` 与 `"com.android.shell"` 建屏；引擎 `Shell` 入口无条件对 `req.Root == true` 返回 `409 root_unavailable`。
3. **Root 与 Shell 来回切换时 `/data/local/tmp` 双向卡死**：先以 Shell（`UID 2000`）跑过后切换至 Root（`UID 0`），`UID 0` 会因现有目录属主为 `2000` 拒收；先以 Root（`UID 0`）跑过再切回 Shell（`UID 2000`），`UID 2000` 既过不了属主校验又无权删除 `uid=0` 建出的 `0700/0600` 文件，造成 Shell 模式永久瘫痪直到人工用 root 清目录。
4. **`UID = 0` 碰撞失败哨兵**：现有代码中多处把 `uid <= 0` 或默认初始化值 `0` 视作“未知/错误”，接入 `UID 0` 后若不改造哨兵，失败、回退或漏传字段会被静默误认成 Root（`UID 0`）。
5. **控制界面看不到当前 Shizuku 模式**：用户切换 Shizuku 模式后，[接入信息 -> 组件状态](../../../android-control/web/src/Home.tsx#L251-L270) 只显示 `Shizuku 已授权` 与 `UserService · 已连接`，无法确认当前究竟运行在 Root（`UID 0`）还是 Shell（`UID 2000`）。

### 1.2 证据链

1. **五处 `UID 2000` 硬锁定**：
   - `internal/android/shizuku.go:59-60` 定义 `shizukuUID = 2000`；`VerifyReceiptCapability`（`:549`）校验 `reply.UID != shizukuUID`；`PrepareShizukuDisplay`（`:409`）校验 `reply.UID != shizukuUID`。
   - `android-control/app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuDisplayService.java:31` 构造器硬拒绝 `Process.myUid() != Process.SHELL_UID`（尽管同文件 `:108-118` 的 `isShizukuServerCaller()` 已明确同时允许 `Process.SHELL_UID` 与 `Process.ROOT_UID`）。
   - `android-control/app/src/main/java/com/mobileuse/vnext/ShizukuDisplaySession.java:185` 硬拒绝 `uid != 2000`。
   - `android-control/app/src/main/java/com/mobileuse/vnext/AppShizukuBridge.java:340-345` 的 `displayPrepared()` 硬编码 `result.uid = 2000;`。
   - `android-control/app/src/main/java/com/mobileuse/vnext/VirtualDisplayHost.java:720-725` 硬编码 `expectedEventUid = 2000`（[RootDisplayConnection.java:43](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L43) 强校验回调来源 UID）及 `ownerPackage = "com.android.shell"`；对照独立文件 [RootDisplayConnection.java:93-95](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L93-L95) 中的历史默认 Root 构造分支使用的是 `0` 与 `"com.mobileuse.vnext"`。
2. **`UID = 0` 与“未就绪/失败默认值 `0`”的哨兵冲突**：
   - `ShizukuUserService.java:119-124` 的 `uid()` 拒绝时返回 `-1`，正常返回 `Process.myUid()`（Root 时恰为 `0`）。
   - 但 `ShizukuUserServiceSession.java:302-322` 的 `boundUid()` 写着 `if (uid > 0) return uid;` 与 `uid > 0 ? uid : 0;`，且在 `current.uid()` 失败/不可用时**回退调用 `Shizuku.getUid()` 并最终返回 `0`**——既把 `UID 0` 当失败，又会在 `UserService` 异常时从 `Shizuku.getUid()` 掩盖绑定失败。
   - `ShizukuPrimitive.java:53` 定义 `int uid;`（Java 默认值 `0`），`:387-396` 的 `uidOf()` 写 `return uid > 0 ? uid : 0;`，且 `:79-83` 的 `check_permission` 先置 `result.status = "ok"` 再读 `session.boundUid()`；`AppShizukuBridge.java:373-394` 在 `rejection(...)` 分支未赋值 `uid` 时照样向 JSON 写入 `"uid": 0`。
   - `internal/android/shizuku/bridge.go:141`（`Reply` 位于 `:136-145`）与 `:168`（`wireReply` 位于 `:163-174`）均使用值类型 `UID int`，`listener.go:832` 只校验 `wire.UID < 0`（使用标准库 `encoding/json` 解码），JSON 缺少 `"uid"` 键时也会零值为 `0`。
3. **固定路径与严格属主校验在切换模式时碰撞**：
   - `ShizukuServiceRules.java:19-32` 固定了 `U2_DIRECTORY = "/data/local/tmp/mobile-use-vnext-shizuku"`、`U2_JAR`、`APPLIST_DEX`、`SHELL_RUNNER = "/data/local/tmp/mobile-use-shell-runner.sh"`、`SHELL_ROOT = "/data/local/tmp/mobile-use-shell"`；`internal/android/shizuku.go:26-27`、`internal/android/shell.go:34-35` 与 `ShizukuU2Main.java:59-60` 对应使用上述路径。
   - `ShizukuUserService.java:845-850`、`:883-900`、`:972-975`、`:1509-1568` 与 `ShizukuU2Main.java:232-235` 均强制校验 `stat.st_uid == Process.myUid()` 且 `(stat.st_mode & 0022) == 0`。
   - `ShizukuServiceRules.java:58-92` 的 `FIXED_COMMANDS` 与 `:251-266` 的 `isAppListCommand` 同样按上述固定路径字符串做精确白名单匹配；`internal/android/shizuku.go:700-706,776` 也是单路径 `switch`/相等判断。
   - 红米 `17efb04a` 只读检查已确认当前设备上 `/data/local/tmp/mobile-use-vnext-shizuku`（`0700`）、`mobile-use-shell-runner.sh`（`0755`）、`mobile-use-shell`（`0755`）属主全为 `shell shell`；且 `ShizukuUserService.java:408-410` 写入 runner 临时前缀同样在 `/data/local/tmp/` 下。
4. **`shell(root=true)` 静态封口与 `shell_recovery` 跨模式路径**：
   - `internal/engine/shell.go:251-254` 无条件拒绝 `req.Root`；`internal/android/shell.go:155-157,292-295,474-476` 均无条件拒绝 `root == true`；`internal/engine/engine.go:269-274` 与 `internal/android/shell.go:186,296,335,403` 中 `InspectManagedShell`/`ReadManagedShellOutput` 不携带目录作用域且 `Start`/`Terminate`/`Remove` 只收 `root bool`。
   - `internal/engine/ledger.go:96-108` 的 `LedgerShell` 已有 `Dir string` 与 `Root bool`，但当前 `internal/engine/shell.go:265` 未填写 `Dir`。
   - `ShizukuUserService.java:305-386` 的 `checkForceStopPermission`（主路径 `:316-349`、反射失败回退 `:364-380`）对 `FORCE_STOP_PACKAGES` / `INTERACT_ACROSS_USERS_FULL` 按 `selfUid = Process.myUid()` 判定；`UID 0` 持有完整权限。
5. **UI 状态模型缺失模式字段**：
   - `SelfDeployStatus.java:69-83` 的 `SelfDeployStatus.Shizuku` 只有 `state`、`userService`、`bridge`；`SelfDeployUi.java:41-45`、`UiSnapshotCodec.java:221-255,520-530`、`web/src/bridge/types.ts:74-80`、`Home.tsx:259-269`、`RuntimeSheet.tsx:121-130` 均无 Shizuku 运行模式字段。
6. **既有文档漂移**：
   - `docs/interface.md:259-262,2101` 仍写 Shizuku 上的 `shell` 返回 `501 unsupported_feature`，`:2037-2038` 写 `root=false` 使用设备 shell 身份；`docs/architecture.md:54-60`、`docs/phone-operations.md:14,222,262`、`docs/runbook.md:24,272,274,549` 仍写死 `UID 2000`、单一 `/data/local/tmp/mobile-use-shell*` 或 Shizuku `shell` 返回 `501`。

### 1.3 为什么直觉会出错

1. **不能简单把 `shizukuUID = 2000` 改成 `uid == 0 || uid == 2000` 就结束**：若继续共用 `/data/local/tmp/mobile-use-*`，从 Root（`UID 0`）切回 Shell（`UID 2000`）时，Shell 进程面对 `uid=0` 的 `0700/0600` 目录与文件既不能通过 `st_uid` 校验，也无法删除或覆写，切回即死锁。
2. **不能直接去掉 `st_uid == Process.myUid()` 属主校验**：`/data/local/tmp/` 对同机任意 shell 进程和其他拥有 ADB/Shizuku 权限的程序可见；放宽属主校验会削弱本地制品（`u2.jar`、`applist.dex`、`shellrunner.sh`）与受管命令文件的防篡改边界。
3. **不能用 `0` 兼作“UID 未知/获取失败”的默认值**：Root 模式自己的 UID 就是 `0`。若 Java 不改成 `-1` 且不在写 JSON 与 Go 解码时区分“字段存在且为 `0`”与“缺席/null”，任何桥接异常、未绑定回退或被拒回执都可能伪装成 `UID 0`。
4. **不能靠 `ShizukuUserService` 调用 `/product/bin/su 2000` 去降权运行 `shell(root=false)`**：本仓库已于 `334d748e` 移除 `su` 耦合；且 Magisk / KernelSU / APatch `su` 标志不统一，实机检查系统 `toybox` 亦无 `setuidgid`。强行依赖 `su` 会重新引入不可移植根权分叉。

## 2. 目标与非目标

**目标：**
1. 同一签名控制 APK 在 Shizuku Root 模式（`UID 0`）与 Shell 模式（`UID 2000`）下均能完成桥接准备、权限/回执验证、主屏与虚拟屏会话、`u2` 操作、`app_list`、`app` 生命周期（含强停判定）及受管 `shell`。
2. 正确处理 `UID 0 <-> UID 2000` 的运行中热切换与重启冷切换：旧连接断线立即撤权旧会话、新连接代次重新核验真实 UID 与能力、`/data/local/tmp` 路径零碰撞、跨 UID 遗留 `shell` 不永久阻塞新会话。
3. `POST /api/shell` 在当前代次为 `UID 0` 时允许 `root=true` 与 `root=false` 均按 `UID 0` 执行；在 `UID 2000` 时对 `root=true` 在派发前且不消费 O 的前提下返回 `409 root_unavailable`。
4. 在控制 App 的 `接入信息 -> 组件状态` 抽屉与 `运行详情 -> 自部署与组件状态` 抽屉中清晰展示当前 Shizuku 运行模式（`Root (UID 0)` / `Shell (UID 2000)` / `未知`）。

**非目标：**
1. 不引入外部 `su` 调用，也不为 `UID 0` 下 `shell(root=false)` 新增单独的 Go 降权可执行包装器二进制（采用已对齐的 3A 方案：跟随当前 Shizuku 代次的运行身份，不额外提权）。
2. 不改动 `/api/*` 任何工具的请求/响应 JSON 字段与 `contract_version`（维持 `37`）；不在 `/api/status` 新增公开能力字段。
3. 不让 `UID 0` 代次跨目录去接管、覆写或强制删除 `UID 2000` 在 `/data/local/tmp` 的文件（反之亦然）；两条运行域完全独立。
4. 不在 `docs/` 新增支持“非 Root/Shell 以外第三方自定义 UID”的承诺。

## 3. 路线对比

| 路线 | 做法 | 代价 | 失败模式 |
| --- | --- | --- | --- |
| **R1 什么都不做** | 维持仅 `UID 2000` 检查。 | 无改动代价。 | 在 Shizuku Root 模式下完全不可用，用户必须手工切回 ADB Shell 模式。 |
| **R2 放宽属主校验或共享 `/data/local/tmp` 目录** | 仅允许 `{0, 2000}` 但继续共用同一组路径；放宽 `st_uid` 或尝试覆写。 | 看似代码改动最少。 | `0 -> 2000` 切回必死锁（`UID 2000` 无权删改 `uid=0` 的 `0700/0600` 文件）；弱化多用户公共目录下的局部防篡改边界。 |
| **R3（选定）对称双 UID `{0, 2000}` + 代次绑定 + 按 UID 分域路径 + 3A `shell` 语义** | 1) Java 哨兵改 `-1` 并在桥接 JSON 仅当 `uid >= 0` 时写出，Go `wireReply.UID` 用 `*int` 拒绝显式 `null` 并验证存在性与 `{0, 2000}`；<br>2) Go 按 `TransportGeneration` 锁定 `(uid, rootAvailable)`；<br>3) `UID 2000` 保留现有路径，`UID 0` 全部使用 `-root` 后缀独立路径；<br>4) 显示助手动传实测 UID 与对应 `ownerPackage`；<br>5) `shell` 6 个原语统一按显式 `scope` 路由，按代次能力决定 `root=true`，并按 3A 语义复用当前 Shizuku UID；<br>6) UI 组件抽屉与运行详情展示接入模式。 | 改动跨 Go（`device`/`android`/`engine`/`store`）与 Java/Web 及 4 份受影响 `docs/`，需补齐前后端测试桩。 | 唯一需要额外实机确认的是 Android 16 `DisplayManagerService` 在 `UID 0` 时对虚拟屏 `ownerPackage`（`com.mobileuse.vnext` vs `com.android.shell`）的校验态度；一旦确定即无结构性失败模式。 |

**选择理由**：R3 是唯一同时满足安全不降级（仍严格保持 `st_uid == myUid()` 与 `(mode & 0022) == 0`）、双向模式切换零残留卡死、单 APK 无额外原生降权产物、以及符合已对齐 3A 口径与 UI 展示需求的路线。

## 4. 判据

1. **受信任 UID 集合**：仅 **`{0, 2000}`**（`ROOT_UID` 与 `SHELL_UID`）被接受。`-1` 仅作未绑定/未知/失败哨兵。任何 `uid < 0` 或不在 `{0, 2000}` 内的进程、`UserService`、`DisplayService` 或桥接回执必须被判定为拒绝或不可用。
2. **字段存在性与哨兵判据**：
   - `wireReply.UID` 在 Go `internal/android/shizuku/bridge.go`（`encoding/json` 解码）采用 `*int`（`json:"uid,omitempty"`），并在 `readReply` 通过原生成员检查**严格拒绝显式 `"uid": null`**（允许在非 `status="ok"` 拒绝/未知回执里省略 `"uid"` 键）；`Reply` 保留 `UID int` 并新增 `HasUID bool`。
   - Java 侧：`ShizukuPrimitive.Result.uid` 初值 `-1`、`ShizukuUserServiceSession.boundUid()` 当未绑定/`current.uid()` 异常或非 `{0, 2000}` 时**严格返回 `-1`（禁止回退 `Shizuku.getUid()`）**、`ShizukuPrimitive.uidOf()` 失败返回 `-1`。在 `ShizukuPrimitive.execute` 中，无论 `check_permission` 还是调用 `uidOf(service)` 的后续原语，只要得到的 `uid` 不在 `{0, 2000}`，必须立即将 `result.status` 降级为 `"unknown"` 并置 `result.uid = -1`；`AppShizukuBridge.writeReply` 仅在 `result.uid >= 0` 时写出 `"uid"`（否则省略 `"uid"`）。禁止产出 `status="ok"` 却无 `"uid"` 的回执。
3. **代次单调与 UID 锁定一致性**：
   - 保持 `prepareShizuku`（[shizuku.go:442-467](../../../internal/android/shizuku.go#L442-L467)）先 `CheckShizukuPermission`（快速报无权限，不提前拉起子进程）、再 `ExecutionIdentity -> VerifyReceiptCapability` 的逻辑顺序，并在 `shizukuSession` 上通过共享的 `lockOrMatchUID(reply)` 对 **`CheckShizukuPermission`、`VerifyReceiptCapability`、`PrepareShizukuDisplay`** 三者统一强制要求 `reply.HasUID && isTrustedShizukuUID(reply.UID)`：该代次首次通过校验的合法 UID 写入并锁定 `session.uid`；此后同一 `shizukuSession` 内若出现缺 `HasUID` 或 `reply.UID != session.uid()`，立即拒绝并清除 `capability`。
   - App 侧 `SelfDeployShizuku.tick()` 仅在 `session.isBound()` 且 `session.boundUid() ∈ {0, 2000}` 时安装 `AppShizukuBridge` 并置 `SHIZUKU_READY`（若绑定到非 `{0, 2000}` 的第三方 UID 或 `-1`，保持未就绪/不建立桥接并解绑）。`AppShizukuBridge.run()` 在拨号 `connect()`/`handshake()` 之前必须先确认 `expectedUid = session.boundUid() ∈ {0, 2000}`；每次执行原语前核对当前 `session.boundUid()` 与可用时的 `Shizuku.getUid()` 均等于 `expectedUid`，一旦偏离立即关闭桥接（触发 Go 代次重连）。
   - `SelfDeployShizuku` 发布的 `Shizuku.mode` 在 `state == "ready" && userService && (boundUid ∈ {0, 2000})` 时为 `"root"`/`"shell"`，其余情形（未发布、停服、等待授权、断线、非法 UID）统一为 `"unknown"`。`Home.tsx` 面板的 `allHealthy` 要求 `deploy.shizuku.mode === 'root' || deploy.shizuku.mode === 'shell'`，并给 `mode === 'unknown'` 明确状态文案（不落入 `'组件启动中'`）。
4. **虚拟屏准备与创建一致性**：
   - `ShizukuDisplaySession` 初值及 `discard()` 均重置 `remoteUid = -1`，绑定阶段接受 `uid == 0 || uid == 2000`。
   - `DisplayPreparation.prepareDisplay` 返回绑定 `uid`（失败返回 `-1`）；`AppShizukuBridge.startPrepareDisplay` 若 `uid != expectedUid` 则向 Go 回复 `"rejected"` 并立即调用 `discardPreparedDisplay(createCommandId)` 清除会话，防止跨 UID 会话滞留在 `preparedDisplays`；仅当 `uid == expectedUid` 时调用 `displayPrepared(uid)`。
   - `DisplayHelperProvider.takePreparedDisplay` 返回 `(IBinder endpoint, int uid)` 值对象；`VirtualDisplayHost.Attempt` 用实传 `uid` 设置 `expectedEventUid` 并映射 `ownerPackage`（`2000 -> "com.android.shell"`，`0 -> "com.mobileuse.vnext"`，详见 §9.2 实机复核）。
5. **路径与白名单分域判据**：
   - `UID 2000` 使用：`/data/local/tmp/mobile-use-vnext-shizuku`（`u2.jar`、`applist.dex`、`u2-tmp`）、`/data/local/tmp/mobile-use-shell-runner.sh`（临时前缀 `/data/local/tmp/.mobile-use-shell-runner.sh.tmp.`）、`/data/local/tmp/mobile-use-shell`。
   - `UID 0` 使用：`/data/local/tmp/mobile-use-vnext-shizuku-root`（`u2.jar`、`applist.dex`、`u2-tmp`）、`/data/local/tmp/mobile-use-shell-runner-root.sh`（临时前缀 `/data/local/tmp/.mobile-use-shell-runner-root.sh.tmp.`）、`/data/local/tmp/mobile-use-shell-root`。
   - `ShizukuUserService` 与 `ShizukuU2Main` 按 `Process.myUid()` 各自唯一锁定对应分域路径与对应 `sha256sum`/`applist` 白名单，且维持 `stat.st_uid == Process.myUid()` 与 `(stat.st_mode & 0022) == 0`。
   - Go 侧仅当 `ctx` 关联了已锁定 `uid == 0` 的 `shizukuSession` 且路径字段仍为默认 `UID 2000` 路径时切换为 `-root` 默认路径；无代次测试上下文（如 `applist_test.go`/`artifact_test.go`）保留测试注入的 `d.remoteAppListPath`/`d.remoteJarPath`。
6. **`POST /api/shell` 准入与跨 UID 收尾判据**：
   - 依据已确认的 **3A** 语义：只有当前绑定就绪传输代次的 `e.deviceRootAvailable == true`（`uid == 0`）时，才允许 `req.Root == true`；否则在占工作位与消费 O 之前拒收 `409 root_unavailable`。
   - `shellState.Dir` 与持久化 `LedgerShell.Dir` 使用闭集枚举 `"shell"` / `"root"`（历史账本缺省 `""` 等效 `"shell"`）保存创建该次运行时的设备端工作区口径（在 `UID 0` 下即便 `req.Root == false`，`Dir` 也必须记为 `"root"`！）。
   - `engine.Device` 与 `android.Device` 全部 6 个 `ManagedShell` 方法统一传递显式 `scope string`；当 `scope` 对应的 UID（`"root" -> 0`，`"shell"/"" -> 2000`）与当前 `shizukuSession` 锁定 UID 不一致时，适配器直接拒收并返回可用性错误，不假报终止/已删；引擎依据既有时间边界（`shellBarrierLimit`）与退休清理预算收敛为 `execution=unconfirmed`/`unknown`，不阻塞后续新会话 `can_start`。

## 5. 算法

### 5.1 连接准备与能力发布时序

```text
App (SelfDeployShizuku)                    Go (cmd/device-service + internal/android + engine)
  | 1. Shizuku binder up + permission=ok
  | 2. bindUserService -> UserService(uid ∈ {0,2000})
  | 3. 核验 boundUid ∈ {0,2000} -> 安装 AppShizukuBridge(expectedUid=boundUid)
  |---- AF_UNIX Control Handshake (MU04C) --------->| 4. listener Accept -> BindShizukuChannel(gen)
  |                                                 | 5. prepareShizuku(gen):
  |<--- Request kind="check_permission" ------------|    5a. CheckShizukuPermission
  |---- Reply status="ok", uid ∈ {0,2000} --------->|        -> lockOrMatchUID(uid) 首次锁定 session.uid
  |<--- Request kind="verify" ----------------------|    5b. ExecutionIdentity -> VerifyReceiptCapability
  | 6. 核对 boundUid == expectedUid == Shizuku.uid  |        -> 验证 HasUID && UID == session.uid (禁漂移)
  |---- Reply status="ok", uid==session.uid, 0, 7 ->|        -> 锁定 capability=true & rootAvailable=(uid==0)
  |<--- 后续 sha256sum / push_u2 / start_u2 -------|    5c. Identity + EnsureU2 (按 session.uid 选默认路径)
  | 7. uid==0 走 *-root 路径，uid==2000 走原路径    |    5d. CheckShizukuPermission 复核
  |                                                 | 8. SetDeviceGenerationReadyWithCapabilities(gen, rootAvail, done)
  | 9. UI 发布 Shizuku(state=ready, mode=root|shell)| 9. RetryRecovery / 正常接纳 START / SHELL
```

### 5.2 运行中热切换与边界行为（超时、失败、取消、断线）

```text
[状态: UID 2000 会话运行中]
   |-- 用户在 Shizuku App 停服切换至 Root 并启动 shizuku_server -->
   1. shizuku_server 退出 -> App 收到 onBindingDied / binderLost -> closeBridge & clearDisplaySessions & unbind
   2. Go channel EOF -> serveShizukuChannel 收到 <-channel.Done() -> cancel(bound)
   3. eng.HandleDeviceDisconnected(gen):
        - 立即撤权当前 session (reason="device_unavailable")，重置 deviceRootAvailable=false
        - 取消在途 work，启动独立收尾（cleanup；若存在未确认 shell，保持 execution=unconfirmed）
        - UI 组件状态模式立即回归 `未知`
   4. 若断连时正等待已派发无回执的原语（verify/prepare_display/command/shell）：
        - 按既有 delivered 三态报 unknown / uncertain，绝不凭新连接重试或改判
   <-- 新 shizuku_server(UID 0) 启动，App 自动授权探测并绑定新 UserService(UID 0) -->
   5. boundUid()==0 通过门禁 -> 新 AppShizukuBridge(expectedUid=0) -> Go 新 Generation = gen+1
   6. prepareShizuku(gen+1) 校验 CheckPermission & VerifyReceiptCapability -> 锁定 uid=0 & rootAvailable=true
   7. EnsureU2 在 /data/local/tmp/mobile-use-vnext-shizuku-root 下核验/推送（不碰 UID 2000 目录）
   8. SetDeviceGenerationReadyWithCapabilities(gen+1, true, done) -> UI 抽屉刷新为 `接入模式 · Root (UID 0)`
   9. 若仍有前次退休记录未结案：cleanup.go 的 waitForRetiredShellTransport 被新代次 gen+1 唤醒；
      resolveRetiredExecution 对跨 UID 旧 shell 目录拒绝探测并在既有 CleanupTimeout（12 秒、最多 3 轮）
      内收敛为 execution=unconfirmed，不影响新会话 can_start 与最多 5 秒的 retirementHandover 逻辑交接
```

### 5.3 `POST /api/shell` 准入与派发时序（保持既有错误优先级）

```go
// 1. 基础会话准入（不碰 work，不消费 O，保持现有 TestOrdinaryAdmission* 与 TestShellBusy* 优先级）
session, admissionErr := e.shellAdmissionLocked(agent, req.Reference)
if admissionErr != nil {
    return e.finishWithError(op, "admission", admissionErr), nil
}

// 2. 派发前快速权限检查（保持未连接下 Busy/Root 现有可预测行为）
e.mu.Lock()
rootAvailPre := e.deviceRootAvailable
e.mu.Unlock()
if req.Root && !rootAvailPre {
    return e.finishWithError(op, "admission",
        protocol.NewError(409, protocol.CodeRootUnavailable, "未取得 root 权限")), nil
}

// 3. 占位 ordinary work（internal/engine/operations.go:266；其内 ordinaryBarrierLocked 优先判账本/e.shell/e.work）
work, busy := e.acquireWork(op, WorkShell)
if busy != nil {
    return e.finishWithError(op, "admission", busy), nil
}
defer e.releaseWork(work)

// 4. 锁内精确重验：先会话授权 -> 再设备连接 -> 再实时 root 能力，最后冻结 run.Dir
e.mu.Lock()
if !e.workAuthorizedLocked(work, time.Now()) || e.session == nil || e.session.Epoch != session.Epoch {
    e.mu.Unlock()
    return e.finishWithError(op, "admission",
        protocol.NewError(409, protocol.CodeStopped, "命令未派发：原会话已撤销")), nil
}
if !e.deviceReady || e.deviceDisconnectedLocked() {
    e.mu.Unlock()
    return e.finishWithError(op, "admission",
        protocol.NewError(503, protocol.CodeDeviceUnavailable, "设备未就绪")), nil
}
if req.Root && !e.deviceRootAvailable {
    e.mu.Unlock()
    return e.finishWithError(op, "admission",
        protocol.NewError(409, protocol.CodeRootUnavailable, "未取得 root 权限")), nil
}
dirScope := shellDirScope(e.deviceRootAvailable) // UID 0 -> "root", UID 2000 -> "shell"
// 构造 run := &shellState{ ..., Dir: dirScope, Root: req.Root } 并记 e.shell = run
e.mu.Unlock()

// 5. 先 persistSync(LedgerShell{..., Dir: dirScope}) 再派发 PrepareManagedShell(prepareCtx, run.RunnerID, commandBytes, run.Dir)
// 6. StartManagedShell(startCtx, run.RunnerID, run.Dir, e.cfg.ShellTimeout)
```

- 上述顺序同时保障了：（a）`e.shell`/`e.work` 在途时仍按既有契约先报 `device_busy`（不破坏 `ordinary_admission_test.go:75-82` 与 `shell_test.go:502-530`）；（b）空闲且非 root 时在占工作位前立即返回 `409 root_unavailable`（保留 `shell_test.go:475-499`）；（c）`persistSync` 在 `PrepareManagedShell` 之前已经写入持久化 `Dir` 归属（保留 `shell_test.go:583-625`）。

## 6. 实现方案

### 6.1 接口与文件

| 模块 / 文件 | 改动内容 |
| --- | --- |
| `internal/device`（`types.go`） | 定义常量 `ShellScopeShell = "shell"`、`ShellScopeRoot = "root"` 供 `android` / `engine` / `store` 共用。 |
| `internal/android/shizuku/bridge.go`、`listener.go`、`bridge_test.go`、`framing_06_test.go` | `wireReply.UID` 改为 `*int`（`json:"uid,omitempty"`）；`Reply` 新增 `HasUID bool` 与 `UID int`。`readReply`（`encoding/json`）在解码 `wireReply` 前先以 `map[string]json.RawMessage` 检查若存在 `"uid"` 键则禁止其值为 `"null"`（严格接入拒绝未声明 nullable 的 `null`）；仅当 `wire.UID != nil` 时校验 `>= 0` 并设 `HasUID=true, UID=*wire.UID`。更新 `bridge_test.go:286,353`、`framing_06_test.go:250` 同步测试桩。 |
| `internal/android/shizuku.go`、`applist.go`、`shizuku_test.go`、`display_generation_test.go`、`fixtures_test.go`、`lifecycle_test.go` | 1) 去除单值 `shizukuUID = 2000`；新增 `isTrustedShizukuUID(uid)` 仅接受 `{0, 2000}`。<br>2) `shizukuSession` 新增 `mu` 保护的 `hasUID bool`、`uid int`（初值 `-1`），通过 `lockOrMatchUID(reply)` 在 `CheckShizukuPermission`、`VerifyReceiptCapability`、`PrepareShizukuDisplay` 中要求 `reply.HasUID && isTrustedShizukuUID(reply.UID)` 并锁定单代次唯一 UID（不允许同代次 drift）。<br>3) 新增 `RootAvailable(ctx context.Context) bool`（依据 `session` 已锁定 `uid == 0` 返回）。<br>4) 新增 `remoteJarPathFor(ctx)` / `remoteAppListPathFor(ctx)` / `shellPathsFor(ctx, scope)`：仅当 `ctx` 带有 `uid == 0` 的 `shizukuSession` 且设备字段等于默认 `2000` 路径时切换 `-root` 默认路径；无代次测试 `ctx` 回退使用 `d.remoteAppListPath` / `d.remoteJarPath`（兼容 `applist_test.go:24-30` 与 `artifact_test.go:138-185`）。<br>5) `shizukuArtifactTransport.PushFile` 与 `shizukuU2Launcher.Start` 支持 `-root` 默认路径及按 UID 校验；`ensureShizukuU2` 使用 `remoteJarPathFor(ctx)`。<br>6) 同步更新 `shizuku_test.go`（`:51,145,198,254,313,364,428,492,617,678,957-1139`）、`display_generation_test.go`（`:121-133`）、`fixtures_test.go`（`:367,372`）、`lifecycle_test.go`（`:109`）补全 `HasUID: true` 并新增 Root 路径、UID 漂移与缺失 UID 用例。 |
| `internal/android/shell.go`、`shell_test.go` | 1) 全部 6 个原语统一固定签名为 `PrepareManagedShell(ctx, runID, command, scope)`、`StartManagedShell(ctx, runID, scope, deadline)`、`InspectManagedShell(ctx, runID, scope)`、`ReadManagedShellOutput(ctx, runID, scope)`、`TerminateManagedShell(ctx, runID, scope, reason)`、`RemoveManagedShell(ctx, runID, scope)`，移除无条件 `CodeRootDenied` 硬拒。<br>2) 统一在入口校验 `shellScopeUID(scope)`（`"root" -> 0`，`"shell"/"" -> 2000`）与 `session` 已锁定 UID 一致；跨 UID 直接拒绝并返回可用性错误。<br>3) `EnsureShellRunner(ctx, scope)` 与 `shellRunDir(runID, scope)` 按 `scope` 路由到标准或 `-root` 路径；同步更新 `internal/android/shell.go:186,296,335,403`（`InspectManagedShell`/`waitShellGone`/`finishTermination`/`shellRunIdentityAlive`）全部传递 `scope`。 |
| `internal/engine/engine.go`、`device_connection.go`、`shell.go`、`shell_recovery.go`、`retirement.go`、`cmd/device-service/shizuku.go` | 1) `engine.Device` 接口的 6 个 `ManagedShell` 方法同步采用显式 `scope string`；不强制给 `engine.Device` 加方法。<br>2) `Engine` 新增 `deviceRootAvailable bool` 与 `SetDeviceGenerationReadyWithCapabilities(gen, rootAvailable, done)`（保留 `SetDeviceGenerationReady(gen, done)` 为 `rootAvailable=false` 测试包装，兼容现有 9 处测试调用点）；`HandleDeviceDisconnected` 重置 `deviceRootAvailable=false`；`cmd/device-service/shizuku.go:48` 传入 `dev.RootAvailable(bound)`。<br>3) `Engine.Shell` 按 §5.3 算法放行/拒收 `req.Root` 并记录 `run.Dir`；`shell_recovery.go` 与 `retirement.go`（`resolveRetiredExecution`、`:691,707,725`）向 6 个原语传入 `run.Dir`（历史空 `""` 等效 `"shell"`）。<br>4) 同步更新 `fake_shell_test.go:58-156`、`shell_recovery_test.go:203-215`、`ordinary_admission_test.go:175-178`、`shell_test.go` 假设备签名。 |
| `internal/store/ledger.go`、`ledger_test.go` | 在 `validateEvidence` 增加 `record.Shell.Dir` 白名单校验：仅允许 `""`、`"shell"`、`"root"`（因 `validateRetiredRecord` `:368` 已递归调用 `validateEvidence`，自动覆盖 `Retired` 中的嵌套 `Shell`）；保持 `ledgerVersionV5` 不变；补充正/反单测。 |
| `android-control/.../shizuku/ShizukuServiceRules.java`、`ShizukuRulesTest.java` | 新增 `*_ROOT` 路径常量、按 UID 映射方法及 `FIXED_COMMANDS` / `isAppListCommand` 对两套固定路径与 `ResolveFixedCommand(cmd, uid)` 分域支持；更新并扩展 `ShizukuRulesTest.java` 验证不跨 UID 放行。 |
| `android-control/.../shizuku/ShizukuUserService.java`、`ShizukuU2Main.java`、`ShizukuDisplayService.java` | 1) `ShizukuUserService` 构造器强制校验 `Process.myUid() == 0 \|\| Process.myUid() == 2000`；所有路径（`U2_DIRECTORY`、`U2_JAR`、`APPLIST_DEX`、`SHELL_RUNNER`、`:409` runner 临时前缀、`SHELL_ROOT`、`runAppList`、`FIXED_COMMANDS` 查询）统一改读本实例在构造期按 `Process.myUid()` 锁定的分域常量。<br>2) `ShizukuU2Main` 按 `Process.myUid()` 选择 `U2_DIRECTORY` / `TMP_DIRECTORY`（非 `{0, 2000}` 拒绝）。<br>3) `ShizukuDisplayService.java:31` 放宽为允许 `Process.SHELL_UID` 与 `Process.ROOT_UID`（与 `:108-118` 对齐）。 |
| `android-control/.../ShizukuUserServiceSession.java`、`ShizukuPrimitive.java`、`AppShizukuBridge.java`、`ShizukuDisplaySession.java`、`SelfDeployShizuku.java`、`DisplayHelperProvider.java`、`ControlService.java`、`VirtualDisplayHost.java` | 1) `ShizukuUserServiceSession.boundUid()` 仅当 `acquire() != null` 且 `current.uid() ∈ {0, 2000}` 时返回 UID，其余一律返回 **`-1`（移除回退 `Shizuku.getUid()`）**；另设 `serverUid()` 供可选一致核对。<br>2) `ShizukuPrimitive`：`Result.uid = -1`、`uidOf()` 仅认 `{0, 2000}` 否则 `-1`；`check_permission` 与其余原语若拿到的 `uid < 0` 必须把 `result.status = "unknown"` 与 `result.uid = -1`。<br>3) `AppShizukuBridge`：`run()` 前校验 `expectedUid = session.boundUid() ∈ {0, 2000}`；执行前校验不漂移（偏离即闭桥）；`startPrepareDisplay` 若绑定 UID != `expectedUid` 则回复 `"rejected"` 并调 `discardPreparedDisplay(createCommandId)`；`writeReply` 仅在 `result.uid >= 0` 时写入 `"uid"`。<br>4) `ShizukuDisplaySession` 初值与 `discard()` 置 `remoteUid = -1`，绑定接受 `{0, 2000}`；`DisplayHelperProvider` 返回 `(IBinder endpoint, int uid)` 值对象；`VirtualDisplayHost.Attempt` 用实传 `uid` 设 `expectedEventUid` 并选 `ownerPackage`（`2000 -> "com.android.shell"`，`0 -> "com.mobileuse.vnext"`）。 |
| `android-control/.../SelfDeployStatus.java`、`SelfDeployUi.java`、`UiSnapshotCodec.java`、`UiSnapshotMapper.java`、`UiSnapshotCodecTest.java` | 1) `SelfDeployStatus.Shizuku` 新增 `mode` 字段与静态工厂常量（`root`/`shell`/`unknown`），保留 3 参兼容构造器默认 `"unknown"`，并更新 `SelfDeployShizuku.status()` 在 `state==SHIZUKU_READY && userServiceBound` 且 UID 为 `0`/`2000` 时填入对应模式、否则 `"unknown"`。<br>2) `SelfDeployUi` 保持 `summary()` 原有单行摘要文案不变（不破坏现有测试）；新增 `shizukuMode(raw)` 与 `shizukuModeLabel(mode)`（`Root (UID 0)` / `Shell (UID 2000)` / `未知`）；`UiSnapshotCodec` 在 `shizuku` 对象增加 `"mode"` 与 `"modeLabel"`；`UiSnapshotMapper` 在 `!state.backgroundRunning` 时沿用 `unpublished()` 强行脱敏为 `"unknown"`。<br>3) 更新 `UiSnapshotCodecTest.java:284-375` 同步新 JSON 成员并加测 `root`/`shell`/`hostile` 模式过滤。 |
| `android-control/web/src/bridge/types.ts`、`mock.ts`、`Home.tsx`、`RuntimeSheet.tsx`、`App.test.tsx` | 1) `SelfDeploy.shizuku` TS 类型加 `mode` 与 `modeLabel`。<br>2) `Home.tsx` 在`接入信息 -> 组件状态`抽屉（`classifyDeployLayers`）增加第 6 个 chip `shizukuMode`：未发布灰（`接入模式 · 未知`）、`root`/`shell` 绿（`接入模式 · Root (UID 0)` / `接入模式 · Shell (UID 2000)`）、已授权但 `unknown` 琥珀；`allHealthy` 要求 `mode === 'root' \|\| mode === 'shell'`，`firstAbnormalSummary` 补充 `mode === 'unknown'` 返回 `'Shizuku 接入模式未知'`。<br>3) `RuntimeSheet.tsx` 在`自部署与组件状态`分组增加`接入模式`行；更新 `mock.ts` 与 `App.test.tsx`。 |
| `release/versions.json`、`docs/interface.md`、`docs/architecture.md`、`docs/phone-operations.md`、`docs/runbook.md` | 实施阶段更新 `release_version` 为 `"0.47.0"`、`android_version_code` 为 `49`（`contract_version` 维持 `37`）并执行 `scripts/generate-version.ps1`；同步更新上述 4 份正式 `docs/` 并按第 15 条做定向独立审计。 |

### 6.2 配置与取值

- **无新增环境变量或用户输入配置项**：Shizuku 接入模式完全由系统实际拉起的 `ShizukuUserService` / `ShizukuDisplayService` 的 `Process.myUid()` 决定，不提供“伪装模式”配置项。
- **固定受控枚举与路径常量**：
  - 信任 UID 集合：`{0, 2000}`；失败哨兵：`-1`。
  - 模式枚举：`root`、`shell`、`unknown`。
  - `shell` 工作区作用域枚举：`""`（仅兼容读入旧账本，等效 `"shell"`）、`"shell"`、`"root"`。
  - `/data/local/tmp` 路径与白名单全部继续锁定在 Java `ShizukuServiceRules` 与 Go `internal/android` 静态常量中，不接受动态拼接路径。

### 6.3 日志与可观测性

- **EventLog 白名单**：遵守工程约束第 10 条，**严禁**记录任何命令正文、路径字符串或异常原文。核查 `internal/eventlog/log.go:63-108` 的 `allowedKeys` 后，本方案**直接复用既有已批准键 `"mode"`**（不再新增 `"uid"` 键）：
  - `android.transport.prepared` 附加 `eventlog.Str("mode", shizukuModeName(uid))`（仅输出 `"root"` 或 `"shell"` 闭集枚举）。
  - App 本地日志 `SelfDeployLog` 仅记录受控事件码（如 `uid_changed`、`display_uid_rejected`、`untrusted_uid`）。
- **UI 抽屉展示**（直接响应用户需求）：
  - `接入信息 -> 组件状态` 抽屉展示独立标签：`接入模式 · Root (UID 0)` / `接入模式 · Shell (UID 2000)` / `接入模式 · 未知`；
  - `运行详情 -> 自部署与组件状态` 分组同步展示 `接入模式` 行。

### 6.4 与既有不变式的关系

| 不变式 | 影响与保持方式 |
| --- | --- |
| 1. 唯一权威 | 会话与 `root_unavailable` 判定仍完全归 `internal/engine`；App 只汇报代次连接与本地绑定 UID，不自行接纳会话或绕过 Go 门禁。 |
| 2. STOP 不等待 | 断连、用户停止仍立即撤权与解除派发，模式切换断桥与普通停止走同一即时撤权通道。 |
| 3. 单向消费 | `shell(root=true)` 在 `UID 2000` 时仍于工作位前/认领 O 前拒绝，`O` 保持 `ready`。 |
| 4. 提交条件化 | 代次发布与工作执行前重验 `TransportGeneration`，禁止旧 UID 代次与新 UID 代次混交提交。 |
| 5/9. 短锁、恢复屏障与 5 秒交接 | 锁内只读内存中的 `e.deviceRootAvailable` 布尔值；跨 UID 遗留 `shell` 不跨权删杀，退休清理在既有 `CleanupTimeout`（12 秒、最多 3 轮）内转 `execution=unconfirmed` 结案，不影响最多 5 秒的 `retirementHandover` 逻辑交接与新会话准入。 |
| 6/7. 严格接入与三态 | `wireReply.UID` 使用 `*int` 区分字段缺失与合法零值 `0`，且严格拒绝显式 `"uid": null`，防止 `UID 0` 引起字段省略或 null 误判。 |
| 10. 日志白名单 | 仅复用既有批准 `"mode"` 键记录 `"root"`/`"shell"` 枚举，不写入 UID/路径/异常文本。 |
| 13. 单一版本源 | 仅修改 `release/versions.json` 并运行 `scripts/generate-version.ps1`；交付必须走 `scripts/verify-manifest.ps1`。 |

### 6.5 契约与文档影响

- `/api/*` 与 `/v1/control/*` 线格式**不新增字段**，`contract_version` 维持 `37`。
- 随实现提交一并更新且仅对这 **4 份实际改动文档**执行 AGENTS.md 第 15 条定向独立只读文档审计：
  - [docs/interface.md](../../../docs/interface.md)：修订 `POST /api/shell`（`:2037-2038`：`root=false` 复用当前受管 Shizuku 默认运行身份，不强制降权；`root=true` 要求 Root 代次否则返回 `409 root_unavailable`，不自动提权）以及 `:259-262,2101` 的 §13 能力表过时 `501` 描述。
  - [docs/architecture.md](../../../docs/architecture.md)：更新 `:54-60` 的 Shizuku UserService 与显示助手描述，反映 `{0, 2000}` 双 UID、分域工作路径及 `ownerPackage` 按 UID 对齐机制。
  - [docs/phone-operations.md](../../../docs/phone-operations.md)：更新 `:14`、`222`、`262` 中的 `UID 2000`、`com.android.shell` 单一描述、受管 shell 双分域目录与 `unsupported_feature` 过时项。
  - [docs/runbook.md](../../../docs/runbook.md)：更新 `:24`、`272`、`274`、`549` 中的双分域临时资源路径、双 UID `{0, 2000}` 显示准备说明及 Shizuku `shell` 能力表述。

## 7. 预期效果与能力边界

### 7.1 能治什么

1. Shizuku 切换至 Root（`UID 0`）后，同一单 APK 无需重装即可完成准备、主屏/虚拟屏创建与预览、`u2` 操作、`app_list`、`app` 生命周期（含强停能力检查）与 `shell(root=true/false)`。
2. 在不卸载、不清 App 私有数据、不人工清理 `/data/local/tmp` 的前提下，支持在 Shizuku App 内将后端从 Shell（`UID 2000`）切至 Root（`UID 0`），以及从 Root（`UID 0`）切回 Shell（`UID 2000`）。
3. 切回 Shell 模式后，`shell(root=true)` 自动恢复为派发前拒绝 `409 root_unavailable`。
4. 手机控制界面`接入信息 -> 组件状态`抽屉与`运行详情`实时可见当前 Shizuku 处于 `Root (UID 0)` 还是 `Shell (UID 2000)`。

### 7.2 不能治什么（必须写）

| 现象 | 原因 |
| --- | --- |
| Root 模式下调用 `shell(root=false)` 仍以 `UID 0` 执行 | 按已确认的 3A 方案：`root=false` 表示“不要求 root、复用当前 Shizuku 进程身份”；系统无通用 `setuidgid` 且故意不依赖各家 `su` 参数，亦未新增额外原生降权包装器。 |
| 运行中切换 Shizuku 模式不会无感续接当前会话 | Shizuku 切换模式会重启 `shizuku_server`，底层控制信道必然断开；按唯一权威与代次隔离原则，进行中的会话必须撤权结束并清理，需在新模式下重新 `start`。 |
| 跨模式切换后，新模式不会跨权限去强杀/删除另一 UID 遗留的未完成 `shell` 后台命令 | 维持按 UID 隔离与禁止 `su` 边界：`UID 2000` 无权强杀 `UID 0` 进程或删除 `-root` 目录；反之亦然。遗留项在既有 `CleanupTimeout`（12 秒、最多 3 轮）内转为 `execution=unconfirmed` 结案，避免假报终止或长期卡住新会话。 |
| 非 `{0, 2000}` 的第三方定制 Shizuku UID 仍被拒绝 | 本提案只将可信系统权限边界由 `{2000}` 扩展至 `{0, 2000}`，不会对任意 UID 放开信任。 |

### 7.3 成本

- **单次运行期零额外 RTT**：能力核验复用既有的连接建立期 `verify` 往返；准入期只在内存读布尔标志。
- **磁盘空间一次额外副本（约 3.3 MiB）**：首次在 Root（`UID 0`）下运行会向 `/data/local/tmp/mobile-use-vnext-shizuku-root/` 写入 `u2.jar` 与 `applist.dex`；同时保留 Shell 分域文件以便随时无损切换。
- **开发构建体积与测试集维护**：无新增原生进程制品，仅随双模式增加 Go、Java 与前端单测。

## 8. 验证计划

### 8.1 单元测试

| 模块与用例方向 | 期望与反向对照 |
| --- | --- |
| `internal/android/shizuku`：缺失 `"uid"`、`"uid": null`、`uid=-1`、`uid=0`、`uid=2000` | `uid=0` 与 `uid=2000` 解码且 `HasUID=true`；**反向对照：缺失 `"uid"` 返回 `HasUID=false`（禁止零值为 Root `0`），显式 `"uid": null` 与负数直接按协议错误拒收**。 |
| `internal/android` (`shizuku_test.go`、`shell_test.go`、`applist_test.go`、`artifact_test.go`) | 1) `CheckShizukuPermission`、`VerifyReceiptCapability`、`PrepareShizukuDisplay` 接受 `{0,2000}` 并锁定单代次 UID，拒绝 `2001`、缺 `HasUID` 及同代次 UID 漂移；<br>2) `ensureShizukuU2`/`AppList`/`EnsureShellRunner`/`ManagedShell` 对 `0` 选 `-root` 路径、对 `2000` 选标准路径，跨 `scope` 调用直接拒收；<br>3) 无代次测试 `ctx` 回退兼容既有 `remoteAppListPath`/`remoteJarPath`。 |
| `internal/engine` (`shell_test.go`、`shell_recovery_test.go`) | 1) `RootAvailable=true` 时放行 `shell(root=true)` 与 `shell(root=false)` 并在 `shellState.Dir` 记录 `"root"`；<br>2) **反向对照**：`RootAvailable=false`（或断连）时派发 `shell(root=true)` 返回 `409 root_unavailable`，`Prepare/Start` 调用次数为 `0` 且原 `O` 维持 `ready`；在途 `device_busy` 仍优先于非就绪拒绝；<br>3) 跨 UID（`Dir="root"` 而当前 `UID=2000`，或反之）恢复与退休清理由既有预算收敛至 `execution=unconfirmed`/`ShellUnknown`，不永久卡死 `can_start`。 |
| `internal/store` (`ledger_test.go`) | `LedgerShell.Dir` 为 `""`/`"shell"`/`"root"` 可通过保存加载校验（含嵌套 `Retired`）；非法 `Dir` 值拒绝解码。 |
| `android-control` JVM 单测 (`ShizukuRulesTest`、`UiSnapshotCodecTest`) | 覆盖 `ShizukuServiceRules` 按 UID `{0,2000}` 路径及命令白名单隔离；`ShizukuPrimitive` / `AppShizukuBridge` 的 `-1` 哨兵、`uid=0` 保留、`uid<0 -> status="unknown"`、缺省 `uid` 省略及 `expectedUid` 漂移断桥；`ShizukuDisplayService` 与 `ShizukuDisplaySession` 对 `{0,2000}` 放行与对 `2001`/`-1` 拒绝；`SelfDeployUi` / `UiSnapshotCodec` 的 `mode`/`modeLabel` 白名单输出与原有单行 `summary()` 不回退。 |
| `android-control/web` Vitest 单测 (`App.test.tsx`) | 验证`接入信息 -> 组件状态`抽屉正确渲染`接入模式 · Root (UID 0)` / `Shell (UID 2000)` / `未知` 及配色、`mode === 'unknown'` 摘要、**反向对照：`!published`（后台停服/未同步）时强行屏蔽为 `mode="unknown"` / `接入模式 · 未知`**，并验证`运行详情`与 `source-guard`。 |
| 仓库全量 Go 测试（主代理亲测） | 代码与文档收敛后集中运行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1` 全绿。 |

### 8.2 实机/系统级

测试机：已连接 Redmi `24117RK2CC`（序列号 `17efb04a`，Android 16 / API 36，Magisk root，Shizuku `13.6.0`）。

1. **构建与单 APK 同签名覆盖安装**：
   - 使用 `scripts/build-release.ps1` 从同一源码提交构建发布产物并用 `scripts/verify-manifest.ps1` 核验 `build/release/manifest.json`（包含 APK、内嵌 Go 双服务、固定制品及工具目录指纹）；
   - 通过 `adb -s 17efb04a install -r` 同签名覆盖安装 `control.apk`，验证保留 App 私有数据（不卸载、不清库）。
2. **Windows 主机探针同步替换与独立验证**：
   - 从同一源码提交构建替换 `build/mcp-probe.exe`（核验主机清单后，通过 `adb forward` 转发手机服务端口 `18880` 与手机 HTTP MCP 端口 `18882` 独立拉起验证，不越权改动外部调用方客户端配置）。
3. **最小实机闭环（覆盖三种场景）**：
   - **场景 A（Shell 模式 `UID 2000` 基线回归）**：UI 抽屉显示`接入模式 · Shell (UID 2000)` -> 主屏/虚拟屏 `start` + 预览 + `observe` + `shell(root=false)` 返回 `uid=2000` -> `shell(root=true)` 返回 `409 root_unavailable` -> `end`。
   - **场景 B（热切换至 Root 模式 `UID 0` 全链路）**：在 Shizuku App 停服并改以 Root 启动（不重装控制 APK、不清 `/data/local/tmp`）-> 确认旧进行中会话立即按 `device_unavailable` 撤权 -> 新代次上线后 UI 抽屉自动刷新为`接入模式 · Root (UID 0)` -> 主屏与虚拟屏 `start` + 预览 + 定向输入 + `observe`/`snap` + `app` 列表/启动/强停判定 -> `shell(root=true)` 成功且返回 `uid=0`，`shell(root=false)` 正常执行 -> `/data/local/tmp/mobile-use-vnext-shizuku-root` 与 `-root` shell 文件均由 `root:root` 持有 -> 触发手机通知栏 STOP 收尾 -> 经 `build/mcp-probe.exe` 独立验证手机 HTTP MCP。
   - **场景 C（从 Root `UID 0` 热切回 Shell `UID 2000`）**：将 Shizuku 停服切回 ADB Shell 模式（不手动删任何 `/data/local/tmp` 文件）-> UI 抽屉自动刷新回`接入模式 · Shell (UID 2000)` -> `/data/local/tmp/mobile-use-vnext-shizuku` 正常使用无碰撞 -> `start` + `observe` + `shell(root=false)` 正常，`shell(root=true)` 重新被 `409 root_unavailable` 拦截。

### 8.3 记录

实现提交后，另行编写验证记录写入 `maintenance/verification/shizuku-root-and-mode-switching.md`，明确区分磁盘覆盖替换、独立探针验证、已实现/已单测/已实测及各自证据边界与未覆盖项；若涉及依赖 Agent 切换与重连，仅记录由用户侧处理。

## 9. 已定与未决

### 9.1 已定

| 事项 | 结论 |
| --- | --- |
| 信任身份边界 | 仅允许 `{0, 2000}`；失败哨兵改为 `-1`；Go `wireReply.UID` 用 `*int` 强制区分缺席、显式 `null` 与 `0`。 |
| 路径分域策略 | `UID 2000` 保留现有 `/data/local/tmp/mobile-use-*` 路径；`UID 0` 使用 `-root` 后缀独立路径；两侧各自维持 `st_uid == myUid()`。 |
| `UID 0` 下 `shell(root=false)` 语义 | 采用 3A：复用当前已授权 Shizuku 运行身份（`UID 0`），不调外部 `su` 也不打包降权二进制。 |
| UI 展示位置与形态 | 在控制 App `接入信息 -> 组件状态` 抽屉与 `运行详情 -> 自部署与组件状态` 分组展示 `接入模式`（`Root (UID 0)` / `Shell (UID 2000)` / `未知`）。 |
| API 契约版本 | `/api/*` 与 `/v1/control/*` 字段不变，`contract_version` 维持 `37`。 |
| 交付范围 | 遵循默认发布交付：单 APK 同签名覆盖安装 + 红米实机闭环（含双模式切换与手机 HTTP MCP）+ 同步构建替换 `build/mcp-probe.exe`。 |

### 9.2 未决

- **UID 0 虚拟屏 `ownerPackage` 的 Android 16 系统兼容性**：按本仓历史根权实现（[RootDisplayConnection.java:94-95](../../../android-control/app/src/main/java/com/mobileuse/vnext/RootDisplayConnection.java#L94-L95)），UID 0 下默认拟传 `"com.mobileuse.vnext"`（UID 2000 维持 `"com.android.shell"`）。由主代理在**实施阶段的红米实机闭环验证**中直接判定：若 Android 16 `DisplayManagerService` 对 UID 0 要求其他系统包名（如 `"com.android.shell"` 或 `"android"`），当场以实机 `createVirtualDisplay` 结果修正包名映射，并同步写明原因于提案 §11.2。

## 10. 实施顺序

1. **阶段 1（Go 通信与能力识别）**：修改 `internal/android/shizuku` 桥接 `UID *int`（拒绝显式 `null`）/ `HasUID`，修订 `internal/android` 信任 UID `{0,2000}`、按代次锁定唯一 UID、`RootAvailable(ctx)`、按 UID 分域路径（保留无代次测试回退）及 6 个显式 `scope` `ManagedShell` 原语（可与阶段 2 并行）。
2. **阶段 2（Android Shizuku 与显示辅助层）**：同步修改 `ShizukuServiceRules`、`ShizukuUserService`、`ShizukuU2Main`、`ShizukuDisplayService`、`ShizukuUserServiceSession`（去回退严格 `-1`）、`ShizukuPrimitive`（`uid < 0 -> unknown`）、`AppShizukuBridge`、`ShizukuDisplaySession`、`SelfDeployShizuku`、`DisplayHelperProvider`、`ControlService`、`VirtualDisplayHost`（可与阶段 1 并行）。
3. **阶段 3（Engine 与持久化收尾对齐）**：修改 `internal/engine`（`Device` 显式 `scope` 接口、`SetDeviceGenerationReadyWithCapabilities`、`Shell` 实时准入、写入并传递 `Dir` 作用域、跨 UID 恢复收敛）、`internal/store/ledger.go` 的 `Dir` 白名单、及 `cmd/device-service/shizuku.go`。
4. **阶段 4（Control UI 接入信息组件抽屉与详情）**：修改 `SelfDeployStatus`、`SelfDeployUi`、`UiSnapshotCodec`、`UiSnapshotMapper`、`web/src` 抽屉 chip 与行展示及前后端对应单测。
5. **阶段 5（局部与全量验证 + 定向文档审计）**：先补齐 Go/JVM/Web 单测并跑通交叉编译，同步更新 `docs/interface.md`、`docs/architecture.md`、`docs/phone-operations.md`、`docs/runbook.md` 这 4 份文档并交付**独立只读文档审计 subagent** 仅针对此 4 份文档审核通过（clean）；随后由主代理集中执行 `scripts/test-nonengine.ps1` 与 `scripts/test-engine.ps1`。
6. **阶段 6（版本生成、打包核验与红米双模式实机交付）**：更新 `release/versions.json` 与执行 `scripts/generate-version.ps1` -> 构建并核验 `build/release/manifest.json` -> 同签名覆盖安装 `control.apk` -> 构建替换 `build/mcp-probe.exe` -> 完成红米 Shell / Root / 热切换 / 手机 HTTP MCP 实机闭环（含复核 §9.2 `ownerPackage`）-> 提交实现与文档 -> 第二次提交归档本提案与验证记录。

## 11. 实现结果

实现提交：`f0c742b`（双 UID、分域路径、shell 准入、UI 接入模式）与
`2a970ad`（模式切换遗留 U2 包装进程的代次看门狗）。实现与验证记录：
[shizuku-root-and-mode-switching.md](../../verification/shizuku-root-and-mode-switching.md)。

### 11.1 已落地

| 提案条目 | 落点 |
| --- | --- |
| 桥接 UID 存在性、显式 `null` 拒绝与 `HasUID` | `internal/android/shizuku/bridge.go`、`internal/android/shizuku/listener.go` |
| 可信 UID `{0,2000}`、代次锁定与漂移拒绝、`RootAvailable` | `internal/android/shizuku.go`（`lockOrMatchUID`、`lockedUID`、`RootAvailable`） |
| 按 UID 分域的制品、applist 与 runner/运行目录 | `internal/android/shizuku.go`（`remoteJarPathFor`、`remoteAppListPathFor`）、`internal/android/shell.go`（`shellPathsForScope`、`shellRunDir`）、`ShizukuServiceRules.java` |
| 6 个受管 shell 原语显式 `scope` 与跨 UID 拒收 | `internal/android/shell.go`、`internal/engine/engine.go` 的 `Device` 接口 |
| `shell(root=true)` 按代次能力准入、`Dir` 冻结与持久化 | `internal/engine/shell.go`、`internal/engine/device_connection.go`、`cmd/device-service/shizuku.go`、`internal/store/ledger.go` |
| 断连重置能力、跨 UID 旧链按预算收口 | `internal/engine/device_connection.go`、`internal/engine/shell_recovery.go`、`internal/engine/retirement.go` |
| Java UserService/DisplayService 双 UID、`-1` 哨兵、回执 `uid` 省略规则 | `ShizukuUserService.java`、`ShizukuU2Main.java`、`ShizukuDisplayService.java`、`ShizukuUserServiceSession.java`、`ShizukuPrimitive.java`、`AppShizukuBridge.java` |
| 虚拟屏按实际 UID 设置 `ownerPackage` 与回调 UID | `ShizukuDisplaySession.java`、`DisplayHelperProvider.java`、`ControlService.java`、`VirtualDisplayHost.java` |
| 接入模式状态与 UI 抽屉/详情行 | `SelfDeployStatus.java`、`SelfDeployUi.java`、`UiSnapshotCodec.java`、`web/src/Home.tsx`、`RuntimeSheet.tsx`、`bridge/types.ts`、`mock.ts` |
| 发行与正式文档 | `release/versions.json`（0.47.0 / 37 / 49）、`docs/interface.md`、`docs/architecture.md`、`docs/phone-operations.md`、`docs/runbook.md` |

### 11.2 与提案不同或未执行

| 项 | 结论与理由 |
| --- | --- |
| UID 0 虚拟屏 `ownerPackage` | 实机 Android 16 接受 `com.mobileuse.vnext`；Root 模式 `start`/`observe`/`snap` 通过，无需改为系统包名。 |
| 新增 U2 代次看门狗（提案未列） | 实机发现 Shizuku 服务器重启会把旧 UserService 孤儿化，其 U2 持有 UiAutomation 并阻塞新代次。`ShizukuU2Main` 记录 `shizuku_server` PID，服务器变化后自动退出；提交 `2a970ad`。不改变桥接协议与跨 UID 边界。 |
| `root=true` 与 `device_busy` 的措辞 | 实现保持“会话准入后、占工作位前”的快速能力检查；文档按实现修正为不声称忙碌优先，判据未改。 |
| 删除两个既有失败用例 | `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh` 与 `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay` 在基线 `ccfaea5` 已失败，按用户要求删除；源码与复现证据见验证记录 §9。不属于提案功能缺口。 |
| 真实强停与设备重启复启 | 未执行真实 `app kill` 派发与设备重启后的 Shizuku 复启；Root 模式已覆盖 `app find/list`、13 工具探针与强停权限判定路径。 |
| 旧 UserService 孤儿进程 | 服务器重启后旧 UserService 可能以孤儿形式残留；其 U2 已退出，不影响新代次。按设计不跨 UID 强杀进程。 |

---

## 附：本提案不改变的事项

- 不恢复独立 `backend=adb` 或历史 `su` 执行后端；Shizuku 仍是唯一设备后端。
- 不改变 `/api/*` 与 `/v1/control/*` JSON 字段、错误码目录与 `contract_version=37`。
- 不改变 `STOP` 不等待原则、`O` 单向消费规则、以及无确定证据时的 `uncertain`/`unknown` 保守定性规则。
- 不放宽 `/data/local/tmp/` 制品和命令行目录的 `st_uid == Process.myUid()` 与 `(st_mode & 0022) == 0` 本地安全约束。
- 不把原始设备截图、界面树、Shell 命令正文与输出写入事件日志或恢复账本。
