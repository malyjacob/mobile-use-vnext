# 引擎测试前缀分组与耗时验证

日期：2026-12-05。范围为 Windows 主机的引擎测试脚本与 Shell 测试夹具，无实机验证。基线为 `c4f792af784ad1c574cb84e3995f1a2bc28d082c`，变更提交为本记录所在提交。环境为 Windows 10 19044 x64、16 逻辑处理器、Go 1.27.1、PowerShell 7.6.6、`GOEXPERIMENT=jsonv2`。

## 1. 分诊与基线

分组耗时不均属于测试调度取舍，另有三个 Shell 测试夹具未使用预期的短超时。按用户确认的范围跳过提案。0.52.0 的 [验证记录](act-revalidation-relaxation-and-settle-timing.md#21-单测与构建检查) 有 829 个顶层用例，原六组中 `S` 组耗时 482.2 秒，`A` 组 311.3 秒。该记录仅有分组耗时，未测整轮墙钟。

## 2. 复现与归因

首轮按前缀扩成 17 组，829 项全过，总墙钟 231.0 秒，最慢 `G5c`（`Sh`）耗时 226.3 秒。逐用例计时显示 `TestShellTimeoutOutcome` 单独耗时 122.32 秒，`TestShellTimeoutCloseOutKeepsExecutionUnconfirmed` 耗时 61.17 秒，`TestInternalUncertainKeepsSessionActiveAndOrdinaryWorkUsable` 耗时 70.13 秒。第一个用例即使单独分组也会超过 100 秒。

在改夹具之前，以下命令报 `panic: test timed out after 12s`。改动后执行同一命令通过，包耗时 4.154 秒。

```powershell
$env:GOEXPERIMENT = 'jsonv2'
go test ./internal/engine -run '^TestShellTimeoutOutcome$' -count=1 -timeout 12s
```

[Engine.Shell](../../internal/engine/shell.go#L455) 从请求的 `EffectiveTimeout()` 计算预算。[协议实现](../../internal/protocol/surface.go#L125) 为省略 `timeout` 的请求返回默认 60 秒，所以夹具给 `cfg.ShellTimeout` 设毫秒值无法缩短这几个实际等待执行超时的用例。

## 3. 调整与同类核查

- [引擎脚本](../../scripts/test-engine.ps1#L11) 按固定测试前缀及测试族划分，默认并行启动全部组，保留 `-ThrottleLimit`、单组 20 分钟及覆盖、互斥检查。`-TimingReportPath` 导出顶层用例 CSV。
- 三个用例改用 [最短超时请求夹具](../../internal/engine/shell_test.go#L21)，显式传入协议允许的 1 秒，保留原有终止确认、未知结果、工作位释放和会话状态断言。查阅同类 `cfg.ShellTimeout` 设置时，另一个启动回执不明用例通过手动前移期限验证边界，未产生上述等待，未改动。产品 Shell 实现与协议默认预算保持原样。
- 首轮后按测试族拆分 `G1`，平衡 `P`、`Sc` 及 `Te`。18 组通过后将两个轻量 `S` 组并成 `G5e`。随后将原 `Sh` 组并入 `R` 组，将组数降到 16。最终 CSV 和上一轮 CSV 对照确认本次合并只移动了 `Sh` 的 42 个测试。

## 4. 验证结果

定向命令执行三项夹具用例全部通过，包耗时 17.179 秒。

```powershell
go test ./internal/engine -run '^(TestShellTimeoutOutcome|TestShellTimeoutCloseOutKeepsExecutionUnconfirmed|TestInternalUncertainKeepsSessionActiveAndOrdinaryWorkUsable)$' -count=1 -timeout 25s -v
```

各轮都用 `pwsh -NoProfile -File scripts/test-engine.ps1 -TimingReportPath <路径>` 执行，当时单组默认超时为 20 分钟。每次都在分组或夹具有实际变化后运行，829 项全过。

| 轮次 | 默认并发 | 最慢组（秒） | 整轮墙钟（秒） | 本地 CSV 路径 |
| --- | ---: | ---: | ---: | --- |
| 按前缀初拆 | 17 | 226.3 | 231.0 | `.state/engine-shard-timing-17.csv` |
| 夹具修正与再平衡 | 18 | 86.7 | 89.3 | `.state/engine-shard-timing-18.csv` |
| 首次合并轻组 | 17 | 87.1 | 89.7 | `.state/engine-shard-timing-final.csv` |
| 合并 `R` 与 `Sh` | 16 | 86.7 | 89.3 | `.state/engine-shard-timing-16.csv` |

最终每组耗时均低于 90 秒。

| 组 | 用例数 | 耗时（秒） | 组 | 用例数 | 耗时（秒） |
| --- | ---: | ---: | --- | ---: | ---: |
| G1a | 70 | 78.8 | G4a | 97 | 81.7 |
| G1b | 51 | 80.2 | G4b | 65 | 76.3 |
| G1c | 54 | 73.4 | G5a | 46 | 59.9 |
| G1d | 31 | 86.7 | G5b | 36 | 78.0 |
| G2a | 62 | 56.3 | G5d | 33 | 78.9 |
| G2b | 61 | 70.6 | G5e | 50 | 52.1 |
| G3a | 63 | 77.0 | G6a | 45 | 58.9 |
| G3b | 37 | 63.7 | G6b | 28 | 49.1 |

## 5. 覆盖与审计

在分组预检的内存副本中分别制造漏分和重叠，两种情况都在启动测试进程前被拒绝。用 `go test ./internal/engine -list '^Test'` 独立对照最终 CSV，829 个测试名各出现一次，状态均为 `PASS`。正式文档独立只读审计结论为 `CLEAN`。审计者同时指出非引擎脚本注释仍提固定六组，已采纳并修正注释。

## 6. 验证边界

未运行非引擎包测试、发布构建和手机实测。变更覆盖引擎调度和测试夹具，非引擎脚本仅调整了注释。耗时结论来自该 Windows 主机的实际运行。

## 7. 单组默认超时调至 5 分钟

16 组实测最慢组为 86.7 秒，据此将默认单组超时调为 5 分钟，保留 `-TimeoutMinutes` 覆盖。用真实 `go test -list` 的 829 个顶层测试名与临时 Go 替身执行 `pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/test-engine.ps1`，确认 16 个作业收到 `-timeout 5m`。追加 `-TimeoutMinutes 20` 后，16 个作业收到 `-timeout 20m`。传 `-TimeoutMinutes 0` 在启动作业前报错。该轮仅验证脚本参数传递，未重新运行引擎全量测试。正式文档独立只读复审结果为 `CLEAN`。
