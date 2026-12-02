# 验证：彻底移除 ADB 后端、旧 ADB/root 测试并落地引擎 6 组并行测试

- 基线提交：`04ef44cea7a68205e2f538b7ffbfc888a7c7ed3f`
- 实现提交：`334d748e0f2985abf8f615126dae2753589f78ba`
- 验证日期：2026-12-03
- 环境：Windows 10.0.19044 x64；`go1.27.1 windows/amd64`；`GOEXPERIMENT=jsonv2`
- 实机/APK：未执行。按用户当次调整的交付范围，不重编 APK、不重编 `build/mcp-probe.exe`、
  不执行实机闭环，仅完成 Go `linux/arm64` 交叉编译与本机测试。

## 1. 交叉编译

命令：

```text
GOEXPERIMENT=jsonv2 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
```

结果：退出码 `0`，无输出。

## 2. 非引擎 Go 包

实现后分别执行并通过：

```text
GOEXPERIMENT=jsonv2 go test -count=1 ./cmd/...
GOEXPERIMENT=jsonv2 go test -count=1 ./internal/android/...
```

结果：`cmd/device-mcp`、`cmd/device-service`、`internal/android`、`internal/android/shizuku`
全部 `ok`。

新增的 `scripts/test-nonengine.ps1` 未按用户当次“只测三个定向用例”的指令执行。此前一次
手工全量运行误把 `internal/engine` 纳入，引擎串行超过 600s 被终止，整次结果无效；该次运行中
其余非引擎包均各自报告 `ok`，但不作为正式验证结论。

## 3. 引擎 6 组并行

命令：

```text
powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1
```

分组完备性：`go test ./internal/engine -list '^Test'` 共 766 项顶层用例，六组互斥且并集
严格覆盖，脚本前置校验通过。

| 组 | 正则 | 用例数 | 耗时 | 结果 |
| --- | --- | ---: | ---: | --- |
| G1 | `^Test[A]` | 196 | 300.3s | ok |
| G2 | `^Test[B-I]` | 102 | 106.8s | ok |
| G3 | `^Test[J-P]` | 100 | 132.5s | 失败（见下） |
| G4 | `^Test[QRU-Z]` | 119 | 104.3s | 失败（见下） |
| G5 | `^Test[S]` | 177 | 268.3s | ok |
| G6 | `^Test[T]` | 72 | 107.6s | ok |

G3 失败项：

- `TestLateUITerminationPreservesUnknownWithoutBudgetRefresh`：基线已有失败，与提案 §1.2
  登记的完全一致。
- `TestOrdinaryAdmissionLedgerFailureBlocksWithoutDeviceIOOrClaim`：迁移回归。新契约下
  `shell(root=true)` 在准入前即返回 `root_unavailable`，不再经过账本不安全屏障；该用例的
  shell 分支改为 `root=false` 以继续验证“账本不安全时零设备 IO 的普通准入拒绝”。
- `TestPublishTextPartialCaptureRejectsOtherDisplayInstance`：迁移回归。手工构造的 work
  上下文未携带非零传输世代，且获取世代时持有引擎锁导致自锁；改为锁外生成世代上下文。

G4 失败项：

- `TestRecoveryPendingCreateCannotExpireAwayReportedDisplay`：基线已有失败，与提案 §1.2
  登记的完全一致。
- `TestWaitForStableAttemptedFailureAtDeadlineClearsConsecutive`：迁移回归。手工 work 使用
  `context.Background()`，无传输世代；改为当前世代上下文。

## 4. 三项迁移回归的定向复测

用户要求不再复跑 G3/G4 全组，只复测三个定向用例：

```text
GOEXPERIMENT=jsonv2 go test ./internal/engine \
  -run '^(TestOrdinaryAdmissionLedgerFailureBlocksWithoutDeviceIOOrClaim|TestPublishTextPartialCaptureRejectsOtherDisplayInstance|TestWaitForStableAttemptedFailureAtDeadlineClearsConsecutive)$' \
  -count=1 -timeout 2m
```

结果：`ok github.com/malyjacob/mobile-use-vnext/internal/engine 2.730s`。

因此 G3/G4 的最终组级状态未重新测量；已知剩余失败只有上述两项基线遗留失败。按用户指令，
未复跑 G3/G4 全组，也不声称两组已整体变绿。

## 5. 测试脚本拆分（提案外追加）

用户要求把“非引擎”和“引擎”测试固定拆成两份脚本，避免后续代理把引擎混入其他长超时运行：

- `scripts/test-nonengine.ps1`：`go list ./...` 后显式剔除 `internal/engine`，并断言其不出现
  在待测列表；使用单一 `-timeout` 执行全部非引擎包。
- `scripts/test-engine.ps1`：保留原 6 组并行、`-list` 完备性校验与单组 20m 超时。
- `AGENTS.md` 第 24 条、`maintenance/process.md`、`maintenance/decisions.md`（`D43`）已同步
  两份脚本的执行边界。

`scripts/test-nonengine.ps1` 已完成 PowerShell 语法解析检查，但按用户当次“只测三个定向
用例”的指令未执行其测试内容。

## 6. 与提案的差异

| 项 | 说明 |
| --- | --- |
| 非引擎全量 | 未按 `scripts/test-nonengine.ps1` 正式执行；仅 `cmd/...` 与 `internal/android/...` 正式通过。用户当次明确缩小验证范围 |
| 引擎 G3/G4 | 首轮 6 组运行后，3 项迁移回归定向修复并复测通过；按用户要求未复跑 G3/G4 全组 |
| 追加非引擎脚本 | 提案外由用户本次要求新增，并同步工程规范 |
| APK / `mcp-probe.exe` / 实机 | 未执行，符合提案 §8.2 与用户调整后的范围 |
| `docs/` | 零变更，不触发 AGENTS.md 第 15 条文档审计门禁 |

## 7. 结论

- `backend="adb"`、ADB/`su` 传输、`RootAvailable`/`KillProcess`/`StartDisplayHelper`、
  `ShizukuBackend`/`ShizukuVirtualDisplay` 双开关已从 `cmd/device-service`、`internal/android`、
  `internal/engine` 删除。
- `shell(root=true)` 仍在派发前返回 `409 root_unavailable`。
- `linux/arm64` 交叉编译通过；`cmd` 与 `internal/android` 全量测试通过；三项迁移回归定向
  复测通过；两项基线既有失败保留。
- 引擎 G1/G2/G5/G6 通过；G3/G4 未复跑全组，按用户指令不主张组级全绿。