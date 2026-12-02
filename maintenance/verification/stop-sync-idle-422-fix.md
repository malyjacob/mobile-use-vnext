# 验证记录：停服同步空闲 422 修复

**涉及实机**：是。修复提交 `f23e1709aee8232dde7e096833920f098b4bff2e`；用户明确要求本次会话特例跳过提案直接修复。未修改 `docs/` 与共同契约。

## 1. 现象与触发条件

控制 App 启动后即使没有停止意图，每秒控制 tick 仍会调用独立停止同步。首次安装没有 `stop_pending`/`stop_seq` 持久值时，请求体携带 `stop_seq=0`，服务端返回 `422 invalid_request`；App 的“运行详情”显示：

```text
停止同步  已同步 · seq 0
停止错误  服务请求失败：服务返回 HTTP 422。invalid_request
```

App 私有无敏感诊断文件会记录 `stop.http_error`。该现象与 Shizuku root/shell 无关，在 Shizuku 使用 shell 模式后仍存在。

## 2. 复现用例与先红

新增纯 JVM 用例 [StopSyncPolicyTest.java](../../android-control/tests/com/mobileuse/vnext/StopSyncPolicyTest.java) 和被测策略 [StopSyncPolicy.java](../../android-control/app/src/main/java/com/mobileuse/vnext/StopSyncPolicy.java)。用例把当前 `sendStop()` 的守卫条件抽成纯函数，先以基线守卫运行：

```text
./android-control/test.ps1 -SkipWeb
```

修复前实际失败：

```text
Exception in thread "main" java.lang.AssertionError: an idle heartbeat must not send stop_seq=0
    at com.mobileuse.vnext.StopSyncPolicyTest.check(StopSyncPolicyTest.java:43)
    at com.mobileuse.vnext.StopSyncPolicyTest.idleHeartbeatHasNoStopToSend(StopSyncPolicyTest.java:20)
```

退出码为 `1`；同一次运行中其余 JVM 用例均通过。该失败证明“没有停止意图时仍会发送零序号停止载体”，不是测试桩错误。

## 3. 根因

- 每秒 tick 无条件调用 `sendStop()`（`android-control/app/src/main/java/com/mobileuse/vnext/ControlService.java:153`）。
- `sendStop()` 原先只检查 `stopInFlight` 与前台状态，不要求 `stopPending`；请求序号直接取 `stopSeq`（同文件 `:666`、`:672`）。
- 首次安装没有持久化的 `stop_pending`/`stop_seq`，`stopSeq` 为 0。
- 服务端 `Engine.Stop` 明确要求 `StopSeq > 0`（`internal/engine/control.go:452`），因此返回 `422 invalid_request`；App 在 `stopFailure` 中把错误保留为 `stopError`（`ControlService.java:730`）。

## 4. 修复提交与改动边界

修复提交：`f23e1709aee8232dde7e096833920f098b4bff2e`（`fix(control-app): 空闲心跳不再发送 stop_seq=0`）。

- 新增纯策略 `StopSyncPolicy.shouldSend(stopPending, stopSeq, stopInFlight, foreground)`，只有四个条件同时成立才发送：
  - 存在本地停止意图；
  - 停止序号为正；
  - 没有同序号请求在途；
  - App 在前台。
- `ControlService.sendStop()` 改用该策略，不再自行复制守卫条件。
- 更新 `android-control/test.ps1` 的纯 JVM 源码/用例清单，加入新用例。
- 未改变服务端 `Stop` 的 `seq>0` 判据，未改变控制同步 wire 形状、共同契约或版本源；发行仍为 `0.46.0`、契约 `37`、Android `versionCode=48`。
- 未修改 `docs/`，不触发文档审计；没有提案归档，本次按用户明确的特例直接修复，理由记入提交信息。

## 5. 同类核查

- `ServiceClient.stop` 只有一个调用点（`ControlService.sendStop`），没有第二个绕过策略的停止请求发送者。
- 正常用户 STOP 与模式切换路径先调用 `requestStop()`，该路径递增 `stopSeq` 后立即调用 `sendStop()`；在修复后的策略下满足 `stopPending && stopSeq>0`，仍会派发。
- `stopDelivered` 只影响“是否复用同一序号重发”，不改变“没有停止意图就不发送”的边界；策略没有把它误当成待发送条件。
- 结论：422 的发送面收敛到“有停止意图且序号为正”的一条路径；没有发现需要同时修改服务端的第二处零序号调用。

## 6. 测试、重建与实机验证

### 6.1 测试

- 先红：`./android-control/test.ps1 -SkipWeb` 在 `StopSyncPolicyTest` 失败，退出码 `1`。
- 修复后：同一命令 15 项 JVM 用例全部通过；完整 `./android-control/test.ps1`（含 `tsc --noEmit` 与 Vitest 2 个文件、61 项）退出码 `0`。
- 本次没有 Go 代码改动，未运行全量 Go 测试。

### 6.2 重建与清单

- 从干净提交 `f23e170` 执行 `./scripts/build-release.ps1`，`source_commit=f23e170`，清单核验 `PASS`。
- `control.apk`：22,809,829 B，SHA-256 `0950290e97aa2b0a1c82d95dd191d6746e9e47aced46f4e514d83c55cc68ae72`。
- `./scripts/build-host-tools.ps1` 与 `-VerifyOnly` 均 `PASS`；主机探针 SHA-256 仍为 `2f84996a439f13376df8b397315a35b1ab9ca2a91814812e83a99702d2aa1240`。
- 修复后的发布清单与主机清单 `source_commit` 都是 `f23e170`，工具目录仍为 `13/19cb4aa389e227cda892d727a270aa118c57951d0434c282169a819c6526ebae`。

### 6.3 实机

- `adb install -r build/release/control.apk` 返回 `Success`；设备仍报告 `versionName=0.46.0`、`versionCode=48`，安装后 `base.apk` SHA-256 为 `0950290e...`，与新清单一致。
- 重启控制 App 后 `/api/status` 返回 `can_start=true`；运行详情显示：
  - `停止同步 已同步 · seq 2`
  - `停止错误 无`
  - `可用性 就绪`
- 修复前诊断文件中的 `stop.http_error` 计数为 3；修复后新进程运行并完成整套 MCP 探针后仍为 3，没有新增停止 422 事件。`seq 2` 由 App 自身在服务重启后的停止确认路径产生，不是本次单独构造的用户 STOP；本次没有另做受控真实 STOP 用例。
- 手机 HTTP MCP 全量探针再次 `RESULT PASS`：双清单、13 工具、认证/Origin、`start`/`observe`/`snap`/`wait_for`/`shell`/`inspect`/`act(BACK)`/`end`/`cancel` 全部通过。
- 原始日志与截图位于未入库的 `build/verify-redmi/`，仓库不保存原始日志、节点树或截图。

### 6.4 未执行与边界

- 未构造受控的真实用户 STOP 实机用例；只有 App 自身产生的 `seq 2` 停止确认，以及纯策略对 `stopPending && stopSeq>0` 的用例。
- 未复测手机重启后的 Shizuku 复启；Shizuku 仍须以 ADB/无线调试的 shell 模式启动，不能回到 root 模式。
- 本记录提交发生在构建之后；发布清单 `source_commit` 为 `f23e170`，`verify-manifest.ps1` 要求清单提交与当前 HEAD 严格相等，因此在记录提交后直接重跑会判失败。再次正式部署时应从当时的 HEAD 重新构建。
