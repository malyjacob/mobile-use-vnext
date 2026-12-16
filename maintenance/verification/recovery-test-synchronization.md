# 恢复测试等待账本保存完成

不涉及实机。2026-12-17，Windows amd64，Go 1.27.1，`GOEXPERIMENT=jsonv2`。测试夹具缺陷，修复提交为本记录所在提交。

## 1. 现象与触发条件

以 `48d14be` 的引擎源码运行 `pwsh -NoProfile -File scripts/test-engine.ps1`，960 个顶层用例中 G3a 的 `TestLegacyUIRecoverySaveFailureIsCurrentCapabilityGate` 在 [ui_recovery_test.go 第 316 行](../../internal/engine/ui_recovery_test.go#L316) 失败，未读到 `ledger_unavailable`。其余 15 组通过。历史上 [另一次全量运行](mcp-multi-version-protocol-compat.md) 也观察到这个用例失败。

## 2. 先红复现

首次全量在修复前失败。另用仓库忽略目录中的 Go overlay 控制保存窗口。基于原用例，在首次模拟保存失败的 hook 入口用 `sync.Once` 关闭 entered 通道并等待 100 ms，测试在 `syncRecovery` 后先等 entered，再调用原等待函数。保留原来的失败返回及状态断言。命令中的 overlay 参数整体加引号传给 PowerShell。

```powershell
$env:GOEXPERIMENT='jsonv2'
go test '-overlay=.state/agent-guidance/release-071/overlay.json' ./internal/engine -run '^TestLegacyUIRecoverySaveFailureIsCurrentCapabilityGate$' -count=1
```

旧等待条件在 hook 返回前读取状态，overlay 第 320 行同一断言失败。受控延迟仅用于复现，未写入正式夹具。

## 3. 归因

行号按 `48d14be`。在 [control.go 第 201 行](../../internal/engine/control.go#L201)，同步请求可异步启动恢复。`driveRecovery` 第 734–749 行检查已有执行者，退出时清除 `recoveryRunning` 并广播。[retirement.go 第 501、609–612 行](../../internal/engine/retirement.go#L501) 先清空 `e.recovery`、广播并解锁，再进入同步保存。保存失败后才由 [control.go 第 992–999 行](../../internal/engine/control.go#L992) 设置 `ledgerUnsafe`。原 [recovery_test.go 第 113–117 行](../../internal/engine/recovery_test.go#L113) 过早把记录消失当成恢复调用结束。测试要求读取保存失败后的状态，不能在保存过程中判定。

## 4. 修复与结果

两个等待函数在同一把锁下同时检查 `!e.recoveryRunning`，继续利用已有广播和原时限。原业务断言及运行代码未动。上述 overlay 转绿。无 overlay 的 `go test ./internal/engine -run '^TestLegacyUIRecoverySaveFailureIsCurrentCapabilityGate$' -count=1` 通过。修正共享辅助函数后运行一次 `pwsh -NoProfile -File scripts/test-engine.ps1`，960 个顶层用例、16 个互斥组全部通过，91.8 秒。

## 5. 同类核查

同文件第 252 行的 `waitRecoveryComplete` 也单凭空记录返回，一并修正。其他用例中直接检查记录的地方用于断言保留或已退休，并非另一个等待出口。两处等待均不要求异步物理收尾完成。

## 6. 范围

只处理测试同步，未更改生产准入、账本、恢复或 STOP 时序。未做设备实验，内存夹具无法证明设备文件系统耐久性。
