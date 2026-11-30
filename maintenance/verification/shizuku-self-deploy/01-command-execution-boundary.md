# Shizuku 专题 01：Android 短命令执行边界

日期：2026-12-01。实现提交：`ffd0095`（`refactor(android): 抽出短命令执行边界（契约 37 不变）`）。
提案：[01-command-execution-boundary.md](../../proposals/implemented/shizuku-self-deploy/01-command-execution-boundary.md)（已实现）。
改前基线提交：`8b46b45`；提案修订提交：`ab93fdc`。依赖：无（可与 03 并行）。

## 1. 范围与授权

用户 2026-12-01 确认按修订稿开工，并调整当次范围：**只做定向测试，不执行全量 `go test ./...`**；实机探针 APK 用后卸载。
该偏离已写入实现提交说明。

提案在开工后送独立、只读 subagent 审阅，共四轮，最终 CLEAN。关闭的阻断项：
漏掉第三条短命令路径 `runShellScript`（`shell.go:74`，带 stdin）；能力失效归属与用例矛盾；
检查层次与顺序未定；探针 APK 实为 `scripts/build-probe.ps1` 生成的非入库产物；
`VerifyReceiptCapability` 四个自清分支未真正取证；`shellV2` 初值为 false 导致 `==false` 断言空转。

分诊：取舍类（边界抽出位置与失效归属），按提案与审阅收敛结果执行；未涉及规范变更。

## 2. 单元与集成

环境：Windows 主机、Go 1.27.1、`GOEXPERIMENT=jsonv2`、`CGO_ENABLED=0`；stub adb 为测试二进制自身的重放（`fake_test.go`），不接触硬件。

| 命令 | 真实结果 |
| --- | --- |
| `go build ./...` | 通过 |
| `go test ./internal/android -count=1 -timeout 300s` | 通过，11.7s；新增四组用例在内，`TestLiveADBReceiptBoundary` 默认跳过 |
| `go test ./internal/engine -run '^(TestAppKillUnconfirmedReceiptStaysHonest\|TestAppKillEmptyOriginalProcessesDispatchesOnce\|TestAppKillFinalReadUnknownKeepsCommandFact\|TestShell)' -count=1 -timeout 600s` | 通过，38.9s |

新增用例首次运行的两处红是用例期望错误，按代码事实修正，不是实现缺陷：

- `ForceStopPackage` 的命令经 `shellQuote` 后是 `am force-stop --user 0 'com.example.app'`；
- `features-transport` 走 `d.run` 的传输诊断分支，错误码是 `CodeTransport`，不是 `CodeAvailability`；能力同样被清。

反向对照（先红、复原后绿）：

1. 临时把 `adbExecutor.RunReceipted` 的“已启动后失败”分支改为 `return result, device.DispatchTerminated, nil`；
2. `go test ./internal/android -run 'TestInputReceiptSeparatesRemoteExitFromTransport|TestForceStopPackageTransportFailureIsUnknown|TestInputCancellationIsUnknownAndNotRetried|TestExecutorStartedFailureInvalidatesCapability' -count=1 -v` 得到 4 条失败
   （`receipt=2` 即 `DispatchTerminated`，错误码被改写成 `CodeExitCode` 或消失）；
3. 复原后 `go test ./internal/android -count=1` 通过，11.7s。

## 3. 实机

设备：无 root `OnePlus PKR110`（Android 16 / API 36，ADB shell UID 2000，SELinux `Enforcing`）。
按 `adb devices -l` 以 `model:PKR110` 选中唯一在线目标；串号与 `boot_id` 原值按仓库约束不入库。
执行前手机已唤醒、未锁屏（`mWakefulness=Awake`、`isKeyguardShowing=false`）。

准备与收尾：

1. `./scripts/build-probe.ps1` → `android-control/build-probe/probe.apk`，SHA-256
   `75522e66db2f820fbd91bece45a51f60d952d9a58c7631e284ea7ada9067b661`；
2. `adb install -r` 返回 `Success`，`pm path --user 0 com.mobileuse.probe` 列出安装路径。
   ColorOS 随后弹出安装提示，属安装后提示而非等待确认；弹窗关闭后前台为桌面；
3. 用例执行后 `adb uninstall com.mobileuse.probe` 返回 `Success`，`pm path` 为空，
   无残留进程与任务，前台为桌面。

实机命令与结果：

```text
MOBILE_USE_LIVE_ADB_SERIAL=<serial> MOBILE_USE_LIVE_ADB_PATH=D:\platform-tools\adb.exe \
  go test ./internal/android -run '^TestLiveADBReceiptBoundary$' -count=1 -v -timeout 300s
```

| 步骤 | 回执与事实 |
| --- | --- |
| `ExecutionIdentity` | 1 次 `VerifyReceiptCapability` + 2 次身份回执，均 `terminated`，身份被接受，能力已确认 |
| `LaunchApp(0, com.mobileuse.probe/.ProbeActivity)` | 回执 `terminated`；`LaunchAccepted`/`LaunchUnknown` 均可接受，任务以 `TaskSnapshot` 出现为准 |
| `FocusTask` | `terminated`，无错误 |
| `Tap(0, 632, 2641)` | `terminated` 且 `err == nil`（适配器把确认的非零退出转成 `CodeExitCode`，故零错误即零退出） |
| `RemoveTask` | `terminated`；任务列表在 770ms 后不再出现（用例上界 3 秒） |
| `ForceStopPackage("com.mobileuse.probe", 0)` | `terminated`，`HasExitCode=true`，退出码 `0` |

首次运行的失败与处理：用例在“移除后任务仍在”处失败。现场核对 `am stack list` 与
`dumpsys activity recents` 已无该任务、前台已回桌面，说明 ROM 异步完成任务移除，而不是删除失败；
用例改为 3 秒内有界轮询后通过，判据仍是“任务列表不再出现”。

## 4. 证据边界

- 未执行全量 `go test ./...`（用户调整当次范围）。adapter 接口与引擎 fake 未变，引擎侧只跑了强停、kill 与受管 shell 的相关子集。
- 无 root 机不覆盖 `KillProcess`（需 `su`）与受管强停链路（虚拟屏 root helper 与引擎 `RootAvailable` 门）；两条留 04、06 在各自通道处理。
- Windows 主机与 stub adb 不构成手机重启、断电、真实传输中断或文件系统耐久证据；断连、取消和非零远端退出矩阵只由可控测试覆盖。
- 实机点击点只看回执与任务列表，未做 UI 观察；该坐标落在探针页面末尾空白区，无点击处理器。
- 未改 `docs/`、`scripts/`、`release/versions.json`；契约 37、发行 0.44.0、`versionCode` 46 不变。因此本次不触发文档审计门禁。

## 5. 交接

- 接口签名与失效归属见提案 §5；`Device.exec` 可在测试中替换（`internal/android/executor_test.go` 的 `recordingExecutor`）。
- 04 可直接实现第二个 `shortCommandExecutor`；`VerifyReceiptCapability` 独立于 `RunReceipted`，Shizuku 后端无需 ADB 的 `shell_v2` 状态。
- `runShellScript`（带 stdin 的受管 shell）与 `ReadManagedShellOutput`、`CaptureImage` 不在本阶段范围，留 02、05、06。
- 只引用本记录中“已实测”的项：方向一致、真实回执与真机闭环；不要把 stub 结论写成手机实测。